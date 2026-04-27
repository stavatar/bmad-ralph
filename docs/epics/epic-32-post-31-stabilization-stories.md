# Epic 32 — Post-Эпик-31 Stabilization

**Status:** drafted
**Author:** Степан
**Date:** 2026-04-27
**Priority:** HIGH
**Triggered by:** Production smoke-test 2026-04-27 на codeLearnPlatform после Эпика 31 (~2 часа, 12 commits, 7 unique tasks, clean exit `status=ok`). Эпик 31 валидирован, но смежные подсистемы (Эпик 6 distill, Эпик 10 context observability, Эпик 27 reviewer hallucination, Эпик 29 ENV_SETUP recovery, Эпик 30 review robustness) накопили баги и отказы, перечисленные ниже.

---

## User Value

После закрытия Эпика 32:
- Логи становятся **тихими** на штатных потоках — спам `Entry saved with [needs-formatting]` (195 instances за 2 часа), пустых `(entry: : )` (19 instances) и `extract-insights misdispatch` (38 instances) исчезает.
- Recovery-pipeline Эпика 29 перестаёт молча проваливаться при regenerated sprints (12 instances `task not found in file` + 6 `git stash exit status 1` за один запуск).
- Context observability показывает **корректное** значение `context_window` для модели `claude-opus-4-7[1m]` (сейчас 84% execute-сессий ошибочно видят 200000 вместо 1000000) и не выдаёт ложноположительные `ERROR exceeds critical threshold`.
- Auto-distill при OverBudget на старте перестаёт молча проваливаться (validation после распаковки backup не сходится — `225 > 200`).
- JSONL env-detection парсит большие tool_result-блоки (сейчас `bufio.Scanner: token too long` — 12 раз).
- Decomposed-duplicate handling перестаёт стартовать execute-сессию для task'а, у которого нет реального scope (3 chore-commit'а с files=0 за запуск).
- Findings file lifecycle становится консистентным: review-fix цикл не пытается удалить уже отсутствующий `review-findings.md` (3 instances `failed to remove invalid findings: file not found`).

---

## Найденные проблемы

Smoke-test длился с 15:50 UTC до 17:42 UTC, 5/8 wave'ов (`plan_max_waves=5`), модель execute = `claude-opus-4-7[1m]`, модель review = `claude-sonnet-4-6`. Источники: `ralph-stderr.log` (627 строк), `journal.md`, JSONL сессий, state-файлы.

### CRITICAL bugs

#### Bug C-1: `context_window=200000` для модели `claude-opus-4-7[1m]` (должно быть 1000000)

**Severity:** CRITICAL
**Frequency:** 34 из 40 execute-сессий (85%) показывают `context_window=200000 source=model`
**Source:** `ralph-stderr.log` все 15 instances `ERROR ... exceeds critical threshold` основаны на этом ошибочном значении
**Symptom:**
```
2026-04-27T15:57:30 INFO  [runner] context fill session=execute fill_pct=85.7% context_window=200000 source=model
2026-04-27T15:57:30 ERROR [runner] context fill 85.7% exceeds critical threshold — quality degradation likely, reduce max_turns (current: 10)
```
**Root cause analysis:**
В `runner/context.go:logContextFill` строка 152-154 ставит `source=model` если `metrics.ContextWindow > 0`. Claude Code CLI для модели `claude-opus-4-7[1m]` возвращает в `modelUsage[*].contextWindow=200000` (вероятно, base-model значение, а суффикс `[1m]` обрабатывается отдельно). В результате runner считает fill относительно 200K окна, хотя модель работает с 1M окном. Это даёт **ложно-критические warnings** на каждой execute-сессии (15 ERROR-логов за 2 часа), а на самом деле fill_pct ≈ 17% реального окна (85.7% × 200000 / 1000000).
**Impact:**
- 15 ложно-критических ERROR логов засоряют output, заставляют user'а думать что система деградирует
- Heuristic `reduce max_turns` рекомендация неприменима — реального переполнения нет
- В resume-сессиях (где CLI возвращает корректное `1000000` для same model — 6 instances) рассчёт корректен; асимметрия диагностируется только если знать про bug
**Proposed fix:** Story 32-1 — Model-aware context window normalization
**Verification:** Lookup table `model_id → effective_context_window` (claude-opus-4-7[1m] → 1000000), применять при `cw < expected` для известных `[1m]` моделей; тест на модели `*[1m]` подтверждает 1000000.

---

#### Bug C-2: Эпик 29 `env recovery stash failed: git stash: push: exit status 1` + `env fix task insertion failed: task not found in file`

**Severity:** CRITICAL
**Frequency:** 6 instances stash failures + 12 instances task-not-found, на одной задаче `task:067935` (jwt/index.ts) растянутые на ~30 минут
**Source:** `ralph-stderr.log:313-456` (jwt task, attempts 2-10), `runner/escalation.go:2253-2269`
**Symptom:**
```
2026-04-27T16:49:15 WARN  [runner] env recovery stash failed error="runner: git stash: push: exit status 1" task="..."
2026-04-27T16:49:15 WARN  [runner] env fix task insertion failed error="runner: insert task: task not found in file"
```
**Root cause analysis:**
- **Stash failure:** `git stash push` без `-u` фейлится если в worktree только untracked-файлы (нет tracked changes). Текущий код `escalation.go:2255 r.Git.Stash(ctx, stashMsg)` не передаёт флаг `-u`. После discovery-only сессии executor создаёт untracked `jwt/index.ts` который stash не подхватывает — exit status 1.
- **Task insertion failure:** `InsertTaskBefore(r.TasksFile, taskText, fixTaskText)` ищет точное совпадение `taskText` в `sprint-tasks.md`. Когда Эпик 31 `epic_regen` был отработан в 17:12 (line 397: `[escalation] epic regen complete`), файл задач **перегенерировался** с новой текстовой формулировкой задачи (line 535 vs line 308 — изменилась AC, добавлена явная импорт-инструкция). Старый `taskText` в памяти Runner'а больше не существует в файле → `runner: insert task: task not found in file`.
- **Compounding effect:** stash fails → workspace остаётся dirty → следующая сессия видит mixed state → ENV_SETUP signal снова срабатывает → loop продолжается. 13-session stuck-loop на task:067935 (per LEARNINGS).

**Impact:**
- Recovery-pipeline Эпика 29 полностью неработоспособен в interleaved-mode (где Эпик 31 регенерирует задачи)
- Workspace остаётся dirty между сессиями — risk of cross-task pollution
- 30 минут впустую на одной задаче, 8 повторов одного и того же 4-call discovery sequence
- Task:067935 закрылся только через `EXHAUSTED_DIAGNOSTIC` (Эпик 31 fallback)
**Proposed fix:** Story 32-2 — Эпик 29 интеграция с regenerated-task-text
**Verification:** Integration test: regenerate sprint-tasks.md mid-recovery, verify InsertTaskBefore использует hash-based lookup или re-resolution `TaskHash → current line`. Stash use `git stash push -u`. После fix: 0 instances `task not found in file` в ralph-runs с epic-regen.

---

#### Bug C-3: `bufio.Scanner: token too long` ломает JSONL env-detection (12 instances)

**Severity:** CRITICAL
**Frequency:** 12 instances из 40 execute-сессий (30%) — JSONL detection не работает на крупных tool_result блоках
**Source:** `ralph-stderr.log:107,120,137,150,178,194,467,480,557,571,583` + `runner/env_detect.go:134`
**Symptom:**
```
2026-04-27T16:24:51 WARN  [runner] jsonl env detection failed error="runner: detect env: read: bufio.Scanner: token too long"
```
**Root cause analysis:**
`env_detect.go:134 scanner := bufio.NewScanner(f)` использует default buffer = `bufio.MaxScanTokenSize` (64KB). Claude Code JSONL пишет полную сессию одним JSONL line per turn — после 10 turn'ов с большими tool_result блоками (cat файлов, ls -la, ls + grep output) одна строка превышает 64KB. Scanner возвращает `bufio.ErrTooLong`. Возвращаемая ошибка приводит к fallback в `[env-recovery] fallback diagnostic: no env issue` или `fallback call limit reached limit=1` — env detection silently деградирует.
**Impact:**
- При каждой execute-сессии с >64KB JSONL line (типично для opus-4-7[1m] с длинной историей) detection не работает
- ENV_SETUP issues (jose package missing, prisma client absent) не детектируются вовремя
- Эпик 31 falls back на EXHAUSTED diagnostic вместо ENV_RECOVERY pipeline — wastes recovery budget
**Proposed fix:** Story 32-3 — Scanner buffer expansion + bufio.Reader fallback
**Verification:** Test с искусственным JSONL line >1MB: parse без ошибки. `scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)` (16MB max). Production: 0 instances `bufio.Scanner: token too long`.

---

#### Bug C-4: Auto-distill at run start fails post-restore (`225 > 200 lines`)

**Severity:** CRITICAL
**Frequency:** 1 instance, но triggered every run start when LEARNINGS overbudget
**Source:** `ralph-stderr.log:13-17`
**Symptom:**
```
2026-04-27T15:50:54 INFO  [runner] auto-distill triggered at run start (over budget) lines=444/200
Backups restored
2026-04-27T15:55:31 WARN  [runner] auto-distill at run start failed, continuing error="runner: distill: validate: criterion 1: budget exceeded (225 > 200 lines): validation failed"
```
**Root cause analysis:**
Distill пишет компрессированный файл (444 → ?? lines), но validate видит результат **уже после restore из backup'а**. Это противоречит ожиданию: `Backups restored` логируется ДО `validate failed`. Гипотеза: `runner/knowledge_distill.go` имеет race — backup restore запускается до validation, либо validation работает на stale view of file. Либо distill реально пишет 225 lines но treshold = 200 → fail. В обоих случаях user видит сообщение "auto-distill failed, continuing" но **получает все equivalentные WARN'ы** (195 `Entry saved with [needs-formatting]` instances в течение run'а — distill не закрылся).
**Impact:**
- LEARNINGS.md остаётся overbudget → cascade WARN'ов на каждой entry-save → log spam
- Run continues but knowledge-management loop разорван
- Криптичная error: validate criterion 1 — какие ещё criteria? Где документация?
**Proposed fix:** Story 32-4 — distill validation budget headroom + ordering audit
**Verification:** Unit test: distill from 444 lines must produce ≤200 lines or retry with stricter compression. Integration: ralph run start with 444-line LEARNINGS exits the auto-distill phase with file ≤200 lines, no `validation failed` warning.

---

### HIGH bugs

#### Bug H-1: `Entry saved with [needs-formatting]` log spam (195 instances)

**Severity:** HIGH
**Frequency:** 195 instances за 2 часа = ~1 instance / 37 секунд
**Source:** `ralph-stderr.log` (распределены)
**Symptom:**
```
WARNING: Entry saved with [needs-formatting] — will be fixed at distillation (entry: tooling: extract-insights misdispatched after correct ENV_SETUP signal)
```
**Root cause analysis:**
Каждый раз когда executor saves entry в LEARNINGS.md без правильного формата `**Pattern:** ... **Problem:** ... **Solution:**`, runner защищает entry-marker `[needs-formatting]` и логирует WARN. Это **by-design** Эпика 6 (defer formatting до distillation), но spam указывает что:
1. Distill не запускается достаточно часто (counter triggered только 2 раза за 2 часа: counter=10, counter=15)
2. Executor никогда не пишет в правильном формате (=> postpone-strategy полностью неэффективна)
3. Multi-line entry markers повторяются в каждой resume-сессии (resume injects всё накопленное → executor видит duplicates → re-saves duplicates → re-warning)

**Impact:**
- 195 строк WARN'ов засоряют log, скрывают realные проблемы
- При parsing log-aggregator'ом (datadog/sentry) — alert noise
- LEARNINGS.md растёт быстрее чем distillation успевает компрессировать
**Proposed fix:** Story 32-5 — log-rate limiting + dedup для needs-formatting WARN'ов
**Verification:** В новом runs с тем же executor behavior — каждый уникальный entry text должен логироваться только 1 раз; повторы (по entry-content hash) — silent.

---

#### Bug H-2: `extract-insights misdispatch` (38 instances) — orchestrator gate not wired

**Severity:** HIGH
**Frequency:** 38 mentions of `extract-insights` в logs (из needs-formatting entries) — на task:067935 dispatched **15 раз** подряд по словам самого executor'а (line 415: `10th extract-insights dispatch on task:067935 — pattern fully saturated`)
**Source:** `ralph-stderr.log:114,127,239,245,318,403,485` etc.
**Symptom:**
```
WARNING: Entry saved with [needs-formatting] — will be fixed at distillation
  (entry: tooling: extract-insights misdispatched on already-committed task:02fefe — health-route already landed as commit 528c20f)
WARNING: Entry saved with [needs-formatting] — will be fixed at distillation
  (entry: tooling: 10th extract-insights dispatch on task:067935 — pattern fully saturated)
```
**Root cause analysis:**
Подсистема `extract-insights` (sub-agent для извлечения паттернов из сессии) dispatched на каждой execute-сессии без gate'а на (а) уже committed task, (б) ENV_SETUP-only сессии, (в) post-commit clean-tree state, (г) FINDINGS_INVALID telemetry pre-existing. Executor сам пишет в LEARNINGS что orchestrator gate не wired. Каждый misdispatch жжёт ~30s session time + ~$0.05 cost + засоряет LEARNINGS.
**Impact:**
- Wasted budget: 38 dispatches × ~30s × ~$0.05 = ~19 минут + ~$1.9 за один 2-часовой запуск
- Noise в LEARNINGS — следующая distillation проглатывает эту шумовую категорию вместо реальных insights
- На task:067935 этот pattern полностью заглушил полезный сигнал (14 LEARNING entries из 14 — все про сам orchestrator bug, ни одного про предметную область JWT)
**Proposed fix:** Story 32-6 — extract-insights dispatch gate
**Verification:** Static gate: НЕ dispatching extract-insights когда (a) `git log --grep='task:HASH'` returns commit, (b) предыдущая session emitted ENV_SETUP signal, (c) review-findings.md empty. Production: ≤2 extract-insights dispatches per task на typical 2-task workflow.

---

#### Bug H-3: Decomposed-duplicate handling запускает execute-session с empty commits

**Severity:** HIGH
**Frequency:** 3 empty commits (`files=0 insertions=0 deletions=0`) за запуск
**Source:** `ralph-stderr.log:161,539,597`
**Symptom:**
```
2026-04-27T16:30:33 INFO  [runner] commit stats files=0 insertions=0 deletions=0 packages=""
2026-04-27T17:31:27 INFO  [runner] commit stats files=0 insertions=0 deletions=0 packages=""
2026-04-27T17:37:26 INFO  [runner] commit stats files=0 insertions=0 deletions=0 packages=""
```
**Root cause analysis:**
Когда decompose создаёт subtask который дублирует уже-completed sibling, runner'у приходит signal `[BLOCKER detected ... duplicate decomposition]` (line 133), но execute-session всё равно стартует и финиширует с **chore-commit** (нулевые stats). Executor пишет о паттерне сам: line 185 `tooling: 0220e64 chore-commit pattern as terminal sentinel for duplicate-decomposed tasks`. Каждый chore-commit:
- Загрязняет git history безсмысленным entry
- Тратит execute-session-time (~30-60s)
- Пишет 2-3 LEARNING entries про сам pattern (рекурсия)

**Impact:**
- 3 пустых commit'а в feature branch — git log noise
- ~3 минут execution time + ~$0.15 cost за запуск
- Counts toward `iterations=2` for fake-completed tasks → распортит retry-budget heuristics
**Proposed fix:** Story 32-7 — early-exit для duplicate-decomposed tasks
**Verification:** Когда `BLOCKER detected ... duplicate decomposition` получен, runner маркирует task как done **до** execute-session, никаких empty commits. Production: 0 instances `files=0 insertions=0 deletions=0` для DECOMPOSED tasks.

---

#### Bug H-4: `failed to remove invalid findings: file not found` (3 instances)

**Severity:** HIGH
**Frequency:** 3 instances в одной задаче (jwt task)
**Source:** `ralph-stderr.log:465,477,542` + `runner/runner.go:1948`
**Symptom:**
```
2026-04-27T17:27:26 WARN  [runner] failed to remove invalid findings
  error="runner: remove findings: open E:\Projects\codeLearnPlatform\review-findings.md: The system cannot find the file specified."
```
**Root cause analysis:**
Review-fix цикл (Эпик 30 robustness) пытается вызвать `RemoveInvalidFindings(projectRoot)` после executor'ом FINDINGS_INVALID telemetry, но к тому моменту findings file уже был удалён ранее (либо `ClearFindingsFile` в early-exit path, либо executor сам удалил). Не fatal (возвращается WARN), но указывает на race в lifecycle файла. Также line 542 `failed to number findings ... cannot find the file specified` — review session сам не записал findings, попытка numberFindings падает.
**Impact:**
- Семантически race: ralph не знает существует ли файл при попытке открыть
- Executor успешно завершился (exit=0), но findings file отсутствует → review session deemed `failed_count=1/3` и попадает в retry-loop
- Spam WARN'ов засоряет log, скрывает реальные ошибки
**Proposed fix:** Story 32-8 — findings file lifecycle audit
**Verification:** Findings ops использует `os.Stat` checking before open; missing file = informational debug log, не WARN. Production: 0 WARN'ов про findings file when уже отсутствует.

---

#### Bug H-5: Doc drift `DefaultContextWindow = 200000` в docs vs `1000000` в code

**Severity:** HIGH (документация прямо вводит в заблуждение)
**Frequency:** 6 references в `docs/architecture/context-window-observability.md` ссылаются на 200000, но код использует 1000000
**Source:** `docs/architecture/context-window-observability.md:80,263,267,280,316,374,378,630` vs `runner/context.go:23`
**Symptom:**
```
docs/architecture/context-window-observability.md:80:
const DefaultContextWindow = 200000

runner/context.go:23:
const DefaultContextWindow = 1000000
```
**Root cause analysis:**
Когда меняли default fallback с 200K на 1M (видимо при переходе на opus-4-7[1m] models), код обновили, doc — нет. Doc ещё содержит примеры расчётов с 200K (`fill_pct = 121,329 / 200,000 × 100 = 60.7%`). Любой следующий contributor читает doc и думает что fallback 200K.
**Impact:**
- Расхождение doc vs code → onboarding noise
- Аналитики ralph (включая моих собственных monitoring tools) могут опираться на 200K как baseline
**Proposed fix:** Story 32-9 — sync context-window-observability.md с code
**Verification:** grep "200000\|200,000" в `docs/architecture/context-window-observability.md` возвращает 0 результатов (или только в historic-context секциях с `(historical)` примечанием). CI sync test: `strings.Contains(docContent, fmt.Sprintf("DefaultContextWindow = %d", code.DefaultContextWindow))`.

---

### MEDIUM bugs

#### Bug M-1: LEARNINGS.md rewrite triggers full revalidation with 19 empty `(entry: : )` warnings

**Severity:** MEDIUM
**Frequency:** 1 episode = 19 cascade warnings
**Source:** `ralph-stderr.log:248-296`
**Symptom:**
```
WARNING: LEARNINGS.md rewrite detected — full revalidation triggered
WARNING: Entry saved with [needs-formatting] — will be fixed at distillation (entry: : )
WARNING: Entry saved with [needs-formatting] — will be fixed at distillation (entry: : )
... (19 lines with (entry: : ))
WARNING: Entry saved with [needs-formatting] — will be fixed at distillation (entry: cli: MINGW pnpm+tsc+vitest+prisma)
```
**Root cause analysis:**
Когда LEARNINGS.md был полностью rewritten (видимо distillation), revalidation re-parses весь файл и **section headers** (lines like `## Tooling`, `## Errors`, etc.) parsed как entries — `entry: : ` (пустые namespace + content). Парсер category-header не распознаёт.
**Impact:**
- Каждая distillation event генерирует ~19 noise WARN'ов
- В логах создаётся впечатление массового provisioning failure
**Proposed fix:** Story 32-10 — LEARNINGS parser должен skip section headers
**Verification:** После distill no WARN'ов с `(entry: : )` пустыми полями.

---

#### Bug M-2: Filter-to-zero diagnostic agree без findings → "smoke test verdict=agree, no findings provided"

**Severity:** MEDIUM
**Frequency:** 1 instance, но указывает на logical gap
**Source:** `ralph-stderr.log:99-100`
**Symptom:**
```
2026-04-27T16:23:55 INFO  [runner] [escalation] filter-to-zero diagnostic action=smoke_test
  reason="Verify whether the commit 528c20f actually exists..."
2026-04-27T16:24:01 INFO  [runner] [escalation] smoke test verdict=agree
  reason="No reviewer findings were provided to evaluate, so there are no hallucinations to flag;
         defaulting to agree per the 'when in doubt' instruction."
```
**Root cause analysis:**
Diagnostic дал verdict `smoke_test`, runner запустил smoke-test с **пустым findings-payload**, smoke-test handler видит "no findings to evaluate" и defaults to `agree`. Это абсурдная семантика — smoke-test предназначен валидировать findings, без них он автоматически == agree, что приводит к **decompose** (line 101) — а scope decomposition бессмысленный для already-completed task.
**Impact:**
- Ложноположительный decompose → task:0d9eaf duplicate generation → Bug H-3 chain
- 30s + $0.10 wasted на smoke_test без актуальных findings
**Proposed fix:** Story 32-11 — smoke_test pre-condition: findings non-empty
**Verification:** Когда filter-to-zero после фильтрации даёт 0 findings, runner НЕ должен dispatch smoke_test (`smoke_test handler` should return error/early-exit if findings empty).

---

#### Bug M-3: `low-effort session` not counted (turns_used=2, min_progress_turns=3) silent

**Severity:** MEDIUM
**Frequency:** 2 instances
**Source:** `ralph-stderr.log:111,181`
**Symptom:**
```
2026-04-27T16:24:59 INFO  [runner] low-effort session, not counting as attempt turns_used=2 min_progress_turns=3
2026-04-27T16:34:50 INFO  [runner] low-effort session, not counting as attempt turns_used=2 min_progress_turns=3
```
**Root cause analysis:**
Если executor завершился за 2 turn'а (ниже `min_progress_turns=3`), runner НЕ counts attempt — то есть retry-counter не инкрементится. По интенту это для "executor сразу вышел потому что нечего делать", но семантика ambiguous: не учитывая, мы можем создать infinite retry loop если каждая сессия выходит за <3 turns. На log нет escape ground.
**Impact:**
- В корнер-кейсе executor может циклить indefinitely если каждая сессия short
- Не задокументировано что является guardrail'ом против infinite loop
**Proposed fix:** Story 32-12 — low-effort session counter cap
**Verification:** После N consecutive low-effort sessions (N=3), counter all-the-same инкрементится; добавить test `TestLowEffortSession_HasUpperBound`.

---

#### Bug M-4: `progress detected via worktree changes` без commit triggers retry instead of accept

**Severity:** MEDIUM
**Frequency:** 8 instances
**Source:** `ralph-stderr.log:110,180,236,326,377,387,412,457`
**Symptom:**
```
2026-04-27T16:24:59 INFO  [runner] commit check before=528c20f after=528c20f changed=false
  reason="progress detected via worktree changes"
2026-04-27T16:24:59 INFO  [runner] retry scheduled attempt=1/10 backoff=0s reason=no_commit
```
**Root cause analysis:**
Runner видит worktree changes без commit и triggers `no_commit` retry. Но в 7 из 8 cases это **post-completion** state: task already committed earlier, executor написал ещё что-то (тесты или fix), и не committed. Текущий fallback (per Bug C-2) пытается `git stash` и проваливается. Лучшее поведение: distinguish "no progress at all" vs "progress, just не committed" — в последнем case **auto-commit** worktree changes (как делается line 533: `clean review with dirty files, auto-committing files=7`).
**Impact:**
- Retry-budget burning
- Worktree changes теряются между сессиями (resume может видеть partial state)
**Proposed fix:** Story 32-13 — auto-commit pending worktree changes when "progress detected"
**Verification:** Когда `commit check ... changed=false reason="progress detected via worktree changes"` — runner вызывает forced commit с message `task:HASH worktree-finalize`, не triggers retry.

---

#### Bug M-5: `commit stats files=0 insertions=0 deletions=0 packages=""` без warning (3 instances)

**Severity:** MEDIUM
**Frequency:** 3 instances (см Bug H-3 для root cause; здесь — отсутствие warning)
**Source:** `ralph-stderr.log:161,539,597`
**Symptom:**
```
2026-04-27T16:30:33 INFO  [runner] commit stats files=0 insertions=0 deletions=0 packages=""
```
**Root cause analysis:**
Empty commits логируются на INFO без warning. Detection-gap для observability — пустой commit это аномалия (chore-pattern должен быть explicit).
**Impact:**
- Hard to spot pattern в логах без grep
- Linked to Bug H-3 — но даже после H-3 fix этот guard полезен как defense-in-depth
**Proposed fix:** Story 32-14 — WARN level + reason для empty commits
**Verification:** `commit stats files=0` логируется на WARN с reason field (`reason="duplicate-decomposed sentinel"` или `reason="unexpected-empty-commit"`).

---

### LOW issues / housekeeping

#### Bug L-1: 5 instances `source=default fill_pct=0.0%` placeholder (review sessions)

**Severity:** LOW
**Frequency:** 5 instances в review-сессиях
**Source:** `ralph-stderr.log:67,166,446,543,548`
**Symptom:**
```
2026-04-27T16:19:03 INFO  [runner] context fill session=review fill_pct=0.0% context_window=1000000 source=default
```
**Root cause analysis:**
Review session финиширует, runner логирует context-fill с `fill_pct=0.0%` и `source=default` потому что CLI не вернул metrics в JSON output (review session — short, может не содержать modelUsage). Нулевая % — бессмысленный placeholder.
**Impact:**
- Misleading info в логах
- Аналитика context-fill trends искажена низкими placeholder values
**Proposed fix:** Story 32-15 — skip context-fill log when source=default + fill=0
**Verification:** Когда `metrics == nil || metrics.NumTurns == 0`, runner НЕ логирует "context fill" line или логирует с `fill_pct=N/A`.

---

#### Bug L-2: `last-tick.txt пропадает между tick'ами` — monitoring artifact

**Severity:** LOW
**Frequency:** Между tick'ами 7 и 8 (per journal.md tick 8)
**Source:** `journal.md:101`
**Symptom:** Monitoring tool fails to find `last-tick.txt`.
**Root cause analysis:** Out of scope для самого ralph, но указывает на missing protocol для monitoring sidecar. Возможно ralph cleanup deletes тимporary monitoring files.
**Impact:** Минорный — monitoring tool re-creates.
**Proposed fix:** Story 32-16 — document monitoring sidecar contract (или пометить как backlog).

---

#### Bug L-3: Empty `packages=""` field в commit stats для chore commits

**Severity:** LOW
**Frequency:** 3 instances (linked to Bug H-3)
**Source:** `ralph-stderr.log:161,539,597`
**Root cause analysis:** Когда `files=0`, packages list пустой по дефолту, но логируется literal `packages=""`. Better: omit field или `packages=<none>`.
**Impact:** Minor log hygiene.
**Proposed fix:** Включить в Story 32-14 как secondary fix.

---

## Stories Structure

### Story 32-1: Model-aware context window normalization
**Severity:** CRITICAL
**Closes:** Bug C-1
**Depends on:** none
**AC:**
- AC-1: Создать `runner/context.go` lookup-table `KnownModelContextWindows = map[string]int{"claude-opus-4-7[1m]": 1_000_000, "claude-sonnet-4-6[1m]": 1_000_000, "claude-opus-4-7": 200_000, "claude-sonnet-4-6": 200_000, "claude-haiku-4-5": 200_000}`
- AC-2: `logContextFill` принимает `modelID string` параметр (из `Cfg.ModelExecute` / `Cfg.ModelReview` / `Cfg.DiagnosticModel`); если `metrics.ContextWindow > 0` AND `metrics.ContextWindow < KnownModelContextWindows[modelID]` → override на `KnownModelContextWindows[modelID]`, источник в логе = `model_corrected`
- AC-3: Все callsites `logContextFill` обновлены передавать modelID
- AC-4: Тест `TestLogContextFill_ModelOverride_OpusOneMillion`: задан metrics.ContextWindow=200000, modelID="claude-opus-4-7[1m]" → log содержит `context_window=1000000 source=model_corrected`
- AC-5: Тест `TestLogContextFill_ModelOverride_NoLookup`: modelID не в table → передаётся через как есть
- AC-6: Тест `TestKnownModelContextWindows_Coverage`: каждое значение `Cfg.ModelExecute` defaults и `DiagnosticModelEscalation` defaults присутствуют в KnownModelContextWindows

**Tasks:** T1 lookup-table, T2 sig-extension, T3 callsite updates, T4 unit tests, T5 integration test (mock CLI returning 200000 for opus-4-7[1m] → assert log shows 1000000)

**Dev Notes:** Сохраняется источник `source=model` для случаев когда CLI вернул корректное значение (e.g. `claude-haiku-4-5` → `200000` matches table). Только `[1m]` варианты получают override.

---

### Story 32-2: Эпик 29 ENV_SETUP integration с regenerated tasks
**Severity:** CRITICAL
**Closes:** Bug C-2 (stash + insert)
**Depends on:** none
**AC:**
- AC-1: `runner/escalation.go:envRecovery` — `r.Git.Stash(ctx, stashMsg)` заменён на `r.Git.StashIncludeUntracked(ctx, stashMsg)` (новый метод с `git stash push -u -m ...`)
- AC-2: Новый метод `Git.StashIncludeUntracked(ctx, msg) (string, error)` в `runner/git.go` использует `git stash push -u -m`
- AC-3: `InsertTaskBefore` падает с `task not found in file` → fallback path: re-resolve `taskText` через `TaskHash(taskText) → ScanTasks → find by hash → insert relative to NEW position`
- AC-4: Новый helper `findTaskByHash(tasksFile, taskHash) (lineNumber int, taskText string, err error)` в `runner/scan.go`
- AC-5: Тест `TestStashIncludeUntracked_OnlyUntrackedFiles` — git repo с untracked file, `Stash` fails, `StashIncludeUntracked` succeeds
- AC-6: Тест `TestEnvRecovery_TasksRegenerated` — sprint-tasks.md перегенерирован между attempts (taskText изменился), `envRecovery` находит task by hash, insertTaskBefore succeeds
- AC-7: Тест `TestFindTaskByHash_NotFound` — отсутствующий hash → wrapped error
- AC-8: Production verification (acceptance в retro): zero `task not found in file` warnings + zero `git stash: push: exit status 1` warnings в smoke-run

**Tasks:** T1 Git.StashIncludeUntracked impl + test, T2 findTaskByHash helper + test, T3 envRecovery integration, T4 integration test (re-gen mid-recovery), T5 update CLAUDE.md note про stash -u semantics

**Dev Notes:** Эпик 29 был спроектирован до Эпика 31 epic-regen capability — несовместимость возникла естественно. Hash-based fallback — единственный robust путь.

---

### Story 32-3: Scanner buffer expansion для JSONL env-detection
**Severity:** CRITICAL
**Closes:** Bug C-3
**Depends on:** none
**AC:**
- AC-1: `runner/env_detect.go:DetectEnvIssues` — после `bufio.NewScanner(f)` вызывает `scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)` (16MB max line)
- AC-2: Константа `MaxJSONLLineSize = 16 * 1024 * 1024` в начале файла с коментарием обоснования
- AC-3: Тест `TestDetectEnvIssues_LargeToolResultBlock` — JSONL line ~5MB с tool_result block содержащий env issue → detection succeeds (не возвращает `bufio.Scanner: token too long`)
- AC-4: Тест `TestDetectEnvIssues_OversizedLine` — JSONL line >16MB → возвращает wrapped error с inner `bufio.ErrTooLong` (graceful)
- AC-5: Тест `TestMaxJSONLLineSize_Value` — константа = 16MB
- AC-6: Production verification: zero `bufio.Scanner: token too long` warnings в smoke-run

**Tasks:** T1 buffer expansion + const, T2 tests, T3 grep другие `bufio.NewScanner` callsites в repo, применить consistent patch если нужно

**Dev Notes:** Memory cost: 16MB upper bound buffer per scanner instance — приемлемо, runs sequential. Альтернатива `bufio.Reader.ReadBytes('\n')` менее ergonomic.

---

### Story 32-4: Auto-distill at run start budget headroom + ordering audit
**Severity:** CRITICAL
**Closes:** Bug C-4
**Depends on:** none
**AC:**
- AC-1: `runner/knowledge_distill.go:AutoDistill` — после первой попытки если validate fails с `criterion 1: budget exceeded`, retry с stricter compression target (e.g. 80% of budget = 160 lines target)
- AC-2: Если 2-я попытка тоже fails — log ERROR с детальным diagnostic (current size, target, last-attempt size), но run continues
- AC-3: Audit ordering: `Backups restored` log должен appear ПОСЛЕ `validation failed` (сейчас наоборот — confusing)
- AC-4: Validation criteria документированы в doc-comment `Validate` функции (criterion 1 = budget, criterion 2 = ?, criterion N = ?)
- AC-5: Тест `TestAutoDistill_RetryOnBudgetExceeded` — first call returns 225 lines for 200 budget → retry with 160 target → succeeds at 195 lines
- AC-6: Тест `TestAutoDistill_TwoRetriesFail` — both calls return overbudget → ERROR logged, no panic
- AC-7: Production verification: zero `auto-distill at run start failed, continuing` warnings

**Tasks:** T1 retry-with-stricter-target loop, T2 ordering audit (find log lines, swap), T3 validation criteria doc, T4 tests, T5 ERROR-level logging

**Dev Notes:** Budget headroom = 80% pragma. Альтернатива — bumping budget config до 250, но это маскирует проблему.

---

### Story 32-5: Log-rate limiting / dedup для `Entry saved [needs-formatting]` warnings
**Severity:** HIGH
**Closes:** Bug H-1
**Depends on:** none
**AC:**
- AC-1: `runner/knowledge_write.go` — добавить `seen map[string]struct{}` для уже-логированных entry-content hashes (SHA256 of entry text)
- AC-2: При `SaveEntry`, перед `log.Warn`, проверка `if _, ok := seen[hash]; !ok { log.Warn(...); seen[hash] = struct{}{} }`
- AC-3: На distill event — `seen` map очищается (так как LEARNINGS rewrite — новая итерация)
- AC-4: Per-process state — допустимо, runner один на run
- AC-5: Тест `TestSaveEntry_DedupsBySHA256` — 5 calls с same entry → только 1 WARN
- AC-6: Тест `TestSaveEntry_DistinctEntries` — 5 calls с different entries → 5 WARN'ов
- AC-7: Тест `TestSaveEntry_DistillResetsDedup` — после distill event, same entry снова logs WARN
- AC-8: Production verification: ≤1 WARN per unique entry text per pre-distill window

**Tasks:** T1 dedup map + reset hook, T2 tests, T3 thread-safety (если runner concurrent — не сейчас, но добавить sync.Mutex для defensive)

**Dev Notes:** Spec choice — full content hash, не subset, чтобы избежать false dedup. Память: 200 entries × ~64 bytes hash = 13KB, negligible.

---

### Story 32-6: Extract-insights dispatch gate
**Severity:** HIGH
**Closes:** Bug H-2
**Depends on:** none
**AC:**
- AC-1: Новый helper `runner/insights_gate.go:ShouldDispatchInsights(ctx, gitClient, projectRoot, taskHash, sessionContext) (bool, string)` — bool=should-dispatch, string=skip-reason для логов
- AC-2: Skip conditions (return false): (a) `git log --grep='task:HASH'` returns ≥1 commit (task already committed), (b) предыдущая session emitted `[ENV_SETUP]` signal, (c) `review-findings.md` отсутствует или empty
- AC-3: Все callsites extract-insights dispatch вызывают `ShouldDispatchInsights` ДО dispatch; на skip — log INFO `extract-insights skipped reason=<reason>`, не dispatch
- AC-4: Тест `TestShouldDispatchInsights_AlreadyCommitted` — task hash в git log → false + reason="already committed"
- AC-5: Тест `TestShouldDispatchInsights_EnvSetupSignal` — sessionContext содержит ENV_SETUP marker → false
- AC-6: Тест `TestShouldDispatchInsights_FindingsAbsent` — no review-findings.md → false
- AC-7: Тест `TestShouldDispatchInsights_HappyPath` — все условия NOT-met → true
- AC-8: Production verification: ≤2 extract-insights dispatches per task в logs

**Tasks:** T1 helper + integration в dispatcher callsites, T2 tests (4+), T3 grep всех мест где extract-insights triggered (sub-agent dispatch), T4 update prompts если применимо

**Dev Notes:** Эта проблема described самим executor'ом 38+ раз — Tier-1 LEARNING для следующей дистилляции. Critical для anti-noise.

---

### Story 32-7: Early-exit для duplicate-decomposed tasks
**Severity:** HIGH
**Closes:** Bug H-3, Bug M-2
**Depends on:** none
**AC:**
- AC-1: `runner/runner.go:Execute` — после `BLOCKER detected ... duplicate decomposition` log line (сейчас generated на line 133), runner НЕ должен dispatch execute-session, а напрямую mark task as done с `_ = SkipTask(...)` + `acceptAsClean(taskText, "duplicate-decomposed")` helper call
- AC-2: Новый skip-reason `duplicate-decomposed` в EscalationHistory telemetry
- AC-3: Удалить chore-commit `0220e64`-style pattern из execute prompt (если он там есть как fallback)
- AC-4: Тест `TestExecute_DuplicateDecomposedTask_NoExecuteSession` — task с `[DECOMPOSED ...]` префиксом, sibling already-completed (assertion via mock git log) → execute session not called, task marked done, EscalationHistory entry "duplicate-decomposed"
- AC-5: Тест `TestExecute_DuplicateDecomposedTask_NoChoreCommit` — после fix, mock-git verifies no `git commit` calls с empty stats
- AC-6: Production verification: 0 instances `commit stats files=0 insertions=0 deletions=0` для DECOMPOSED tasks

**Tasks:** T1 BLOCKER handler in runner.go, T2 helper acceptAsClean reuse, T3 tests, T4 prompt audit (execute.md, decompose.md)

**Dev Notes:** Bug M-2 (smoke_test agree без findings) косвенно closed: smoke_test → decompose path был spawned для health.ts task (line 99-101) которая привела к Bug H-3. Early-exit ломает chain.

---

### Story 32-8: Findings file lifecycle audit
**Severity:** HIGH
**Closes:** Bug H-4
**Depends on:** none
**AC:**
- AC-1: `runner/findings.go:RemoveInvalidFindings` — preflight `os.Stat(findingsPath)`; если `os.IsNotExist(err)` → return nil без error (idempotent semantics)
- AC-2: `runner/findings.go:NumberFindings` — same preflight pattern
- AC-3: Все callsites `removeInvalidFindings`/`numberFindings` обновлены: error returns теперь означают real failure (permission, IO), а не absence
- AC-4: Тест `TestRemoveInvalidFindings_AbsentFile_NoError` — file отсутствует → nil
- AC-5: Тест `TestRemoveInvalidFindings_PresentFile_Removes` — file present → removed, nil
- AC-6: Тест `TestRemoveInvalidFindings_PermissionDenied` — read-only parent dir → wrapped error
- AC-7: Production verification: 0 WARN'ов про `failed to remove invalid findings ... cannot find the file specified`

**Tasks:** T1 idempotent semantics, T2 tests (3 scenarios), T3 audit callsites, T4 update doc-comments

**Dev Notes:** Симметрично с `ClearFindingsFile` (которая уже idempotent — see `failure_types_test.go:31`).

---

### Story 32-9: Sync `docs/architecture/context-window-observability.md` с code constants
**Severity:** HIGH
**Closes:** Bug H-5
**Depends on:** Story 32-1 (введёт KnownModelContextWindows)
**AC:**
- AC-1: Заменить все `200000` / `200,000` references в `context-window-observability.md` на `1000000` / `1,000,000` (или контекстуально на правильное значение для упомянутой модели)
- AC-2: Section "Расчёт примеров" обновлена с opus-4-7[1m] examples (1M context_window)
- AC-3: Раздел "Fallback rationale" обновлён: текущий fallback = 1M (default для new ralph runs)
- AC-4: Добавить раздел "Model-context-window mapping table" с `KnownModelContextWindows` после Story 32-1
- AC-5: Sync test `TestDocSync_ContextWindowDefault` в `runner/context_test.go` — `strings.Contains(docContent, "DefaultContextWindow = 1000000")` (или регекс)
- AC-6: Doc verification: grep `200000\|200,000` в context-window-observability.md → 0 results outside historic-context section

**Tasks:** T1 doc rewrite (selective replace, не all), T2 add mapping section, T3 sync test, T4 review для historic-context preservation

**Dev Notes:** Doc — single source of truth для onboarding; mismatch = onboarding noise + drift.

---

### Story 32-10: LEARNINGS parser skip section headers
**Severity:** MEDIUM
**Closes:** Bug M-1
**Depends on:** none
**AC:**
- AC-1: `runner/knowledge_write.go` (или wherever парсер entries lives) — функция parsing entries из LEARNINGS.md skips lines matching `^#{1,3}\s+\w+` (markdown headers)
- AC-2: Skips empty lines, list-only-bullets без content
- AC-3: Тест `TestParseEntries_SkipsHeaders` — input has `## Tooling\n\n- entry1\n\n## Errors\n\n- entry2` → returns 2 entries, no `(entry: : )` pseudo-entries
- AC-4: Тест `TestParseEntries_HandlesMultipleHeaderLevels` — `# H1`, `## H2`, `### H3` все skipped
- AC-5: Production verification: 0 instances `(entry: : )` после distill events

**Tasks:** T1 parser fix + regex, T2 tests, T3 verify ParseLearningEntries call sites

**Dev Notes:** This bug surfaced ровно во время LEARNINGS rewrite (line 248) — distill triggers full re-validate, parser sees headers as malformed entries.

---

### Story 32-11: Smoke-test pre-condition findings non-empty
**Severity:** MEDIUM
**Closes:** Bug M-2 (partial — Story 32-7 closes downstream)
**Depends on:** none
**AC:**
- AC-1: `runner/escalation.go` smoke_test handler (handleSmokeTest) — preflight: `if findings text is empty return error/early-exit("smoke_test requires non-empty findings")`
- AC-2: Caller (filter-to-zero diagnostic) — если diagnostic verdict = `smoke_test` AND findings empty after filter → промежуточный fallback на `accept-as-clean` instead of dispatching smoke_test
- AC-3: Тест `TestHandleSmokeTest_EmptyFindings_ReturnsError`
- AC-4: Тест `TestFilterToZero_EmptyFindings_AcceptsAsClean_NotSmokeTest` — фильтрация дала 0 findings → diagnostic не called с smoke_test verdict (или smoke_test verdict на empty findings → fallback)

**Tasks:** T1 preflight в handler, T2 caller-side guard, T3 tests

**Dev Notes:** Symptom in line 100: `defaulting to agree per the 'when in doubt' instruction` — текущая семантика confusing для downstream automation.

---

### Story 32-12: Low-effort session counter cap
**Severity:** MEDIUM
**Closes:** Bug M-3
**Depends on:** none
**AC:**
- AC-1: `runner/runner.go:Execute` — добавить `consecutiveLowEffortCount int`
- AC-2: При `low-effort session, not counting as attempt` инкрементить counter
- AC-3: При >= `MaxConsecutiveLowEffort = 3` — counter ENFORCES attempt increment + log WARN `low-effort session cap reached, counting as attempt`
- AC-4: Counter resets на `commit changed=true` (любая реальная sessions)
- AC-5: Тест `TestExecute_LowEffortSession_CapEnforced` — 3 consecutive low-effort sessions → 3rd gets counted, attempt counter инкрементится
- AC-6: Тест `TestExecute_LowEffortSession_ResetOnCommit` — low-effort → real-commit → low-effort → counter at 1, не 2

**Tasks:** T1 counter state in Runner / TaskEscalation, T2 cap enforcement, T3 tests, T4 const `MaxConsecutiveLowEffort = 3`

**Dev Notes:** Defense-in-depth против infinite-loop. Threshold 3 — 1 false signal forgiven, 2nd warning, 3rd cap.

---

### Story 32-13: Auto-commit pending worktree changes when "progress detected"
**Severity:** MEDIUM
**Closes:** Bug M-4
**Depends on:** Story 32-2 (зависит от stash -u semantics)
**AC:**
- AC-1: `runner/runner.go:Execute` — когда `commit check ... reason="progress detected via worktree changes"` AND task not already accepted → execute `git add -A && git commit -m "task:HASH worktree-finalize"`
- AC-2: После forced commit — re-evaluate как commit-changed=true, продолжить flow normally
- AC-3: Безопасность: `git diff --quiet` pre-check; если worktree clean — skip
- AC-4: Sentinel constant `WorktreeFinalizePrefix = "task:%s worktree-finalize"`
- AC-5: Тест `TestExecute_ProgressNoCommit_ForceCommits` — mock dirty worktree, runner вызывает forced commit
- AC-6: Тест `TestExecute_ProgressNoCommit_CleanWorktree_NoOp`
- AC-7: Production verification: 0 instances `progress detected via worktree changes` followed by `retry scheduled reason=no_commit`

**Tasks:** T1 forced commit logic, T2 sentinel const, T3 tests, T4 grep call-pattern для consistency

**Dev Notes:** Симметрично с line 533 `clean review with dirty files, auto-committing files=7` — расширяем same approach на post-execute path.

---

### Story 32-14: Empty commits detection + WARN
**Severity:** MEDIUM
**Closes:** Bug M-5, Bug L-3
**Depends on:** Story 32-7 (тот закрывает root-cause, эта — defense-in-depth)
**AC:**
- AC-1: `runner/runner.go:Execute` — после `commit stats` log: если `files == 0 AND insertions == 0 AND deletions == 0`, log WARN level с `reason` field (`reason="duplicate-decomposed-sentinel"` или `reason="empty-commit-anomaly"`)
- AC-2: `packages=""` field omit когда `files == 0`
- AC-3: Тест `TestCommitStats_EmptyCommit_WarnLevel`
- AC-4: Тест `TestCommitStats_NormalCommit_InfoLevel`
- AC-5: Production verification: ALL `files=0` lines имеют `reason=` field

**Tasks:** T1 conditional log level, T2 reason resolution, T3 packages field omission

**Dev Notes:** Этот guard surfaces incidents даже если 32-7 не покрывает edge cases (e.g. external git hook creating empty commits).

---

### Story 32-15: Skip context-fill log when source=default + fill=0
**Severity:** LOW
**Closes:** Bug L-1
**Depends on:** Story 32-1
**AC:**
- AC-1: `runner/context.go:logContextFill` — когда `metrics == nil OR metrics.NumTurns == 0 OR fillPct == 0.0` → skip log entirely OR log на DEBUG level (не INFO)
- AC-2: Альтернатива — log с `fill_pct=N/A` literal
- AC-3: Тест `TestLogContextFill_NilMetrics_SkipsLog`
- AC-4: Production verification: 0 instances `fill_pct=0.0% ... source=default` в INFO logs

**Tasks:** T1 skip/N/A logic, T2 tests

**Dev Notes:** Spec choice: skip полностью предпочтительнее чем `N/A` — short-session review без metrics не требует placeholder.

---

### Story 32-16: Document monitoring sidecar contract (or backlog)
**Severity:** LOW
**Closes:** Bug L-2 (informational)
**Depends on:** none
**AC:**
- AC-1: `docs/architecture/observability-metrics.md` (или новый file) — раздел "Monitoring Sidecar Files Contract"
- AC-2: Документировать `last-tick.txt`, `journal.md`, `ralph-stderr.log`, `ralph-stdout.log` — кто owner, lifecycle, cleanup-policy
- AC-3: Указать что `last-tick.txt` — sidecar artefact, может отсутствовать; runner cleanup НЕ удаляет
- AC-4: Альтернативно: переместить в `backlog.md` с примечанием "low-priority observability hygiene"

**Tasks:** T1 doc section ИЛИ backlog entry

**Dev Notes:** Self-contained doc story; не блокирует другие.

---

## Order of Implementation

**Phase 1 (CRITICAL — должны быть first для разблокировки smoke-runs):**
- Story 32-1 (model context window)
- Story 32-2 (Эпик 29 stash + insert)
- Story 32-3 (scanner buffer)
- Story 32-4 (auto-distill at run start)

**Phase 2 (HIGH — устраняют log noise + recovery wastes):**
- Story 32-5 (needs-formatting dedup)
- Story 32-6 (extract-insights gate)
- Story 32-7 (duplicate-decomposed early-exit)
- Story 32-8 (findings file lifecycle)
- Story 32-9 (doc sync — depends on 32-1)

**Phase 3 (MEDIUM — observability + edge cases):**
- Story 32-10 (LEARNINGS parser headers)
- Story 32-11 (smoke_test preflight)
- Story 32-12 (low-effort cap)
- Story 32-13 (force-commit progress) — depends on 32-2
- Story 32-14 (empty commits WARN) — depends on 32-7

**Phase 4 (LOW — hygiene):**
- Story 32-15 (skip 0% logs) — depends on 32-1
- Story 32-16 (sidecar doc)

---

## Acceptance: closing bug list

| Bug | Severity | Closed by | Verification |
|-----|----------|-----------|--------------|
| C-1 | CRITICAL | Story 32-1 | grep `context_window=200000` в next smoke-run = 0 для opus-4-7[1m] sessions |
| C-2 | CRITICAL | Story 32-2 | grep `task not found in file` AND `git stash: push: exit status 1` = 0 |
| C-3 | CRITICAL | Story 32-3 | grep `bufio.Scanner: token too long` = 0 |
| C-4 | CRITICAL | Story 32-4 | grep `auto-distill at run start failed` = 0 при overbudget startup |
| H-1 | HIGH | Story 32-5 | unique-entries × 1 WARN max между distill events |
| H-2 | HIGH | Story 32-6 | `extract-insights` mentions ≤2 per task в LEARNINGS |
| H-3 | HIGH | Story 32-7 | `commit stats files=0` для DECOMPOSED tasks = 0 |
| H-4 | HIGH | Story 32-8 | `failed to remove invalid findings: cannot find` = 0 |
| H-5 | HIGH | Story 32-9 | grep `200000` в context-window-observability.md = 0 outside historic |
| M-1 | MEDIUM | Story 32-10 | `(entry: : )` empty entries = 0 после distill |
| M-2 | MEDIUM | Story 32-11 (+32-7) | smoke_test verdict=agree без findings = 0 |
| M-3 | MEDIUM | Story 32-12 | low-effort consecutive runs ≤3, 4-я counts as attempt |
| M-4 | MEDIUM | Story 32-13 | progress-no-commit pattern → forced commit, no retry |
| M-5 | MEDIUM | Story 32-14 (+32-7) | empty commit WARN с reason field |
| L-1 | LOW | Story 32-15 | `fill_pct=0.0% source=default` = 0 в INFO logs |
| L-2 | LOW | Story 32-16 | doc section about sidecar artefacts published |
| L-3 | LOW | Story 32-14 | `packages=""` field omitted when files=0 |

---

## Production Smoke-Test Forensic Summary

**Run window:** 2026-04-27T15:50:54Z → 2026-04-27T17:42:10Z (1h51m)
**Outcome:** clean exit `status=ok`, 5/8 waves completed, 12 commits, 7 unique tasks
**Эпик 31 verdict:** SUCCESS (validated в production, см. journal.md tick 8)

**Эпик 32 находки (16 bugs):**
- 4 CRITICAL — взаимодействующие с recovery pipeline
- 5 HIGH — log noise + budget wastes (~$2 + 19 min wasted per run)
- 5 MEDIUM — edge cases + observability gaps
- 3 LOW — hygiene

**Самое неприятное:** task:067935 (jwt) застрял на 13 sessions / 30 минут пока Эпик 31 не сработал — но root cause был не в Эпике 31, а в Эпике 29 (stash failed → ENV_SETUP loop) + Эпик 6 (extract-insights mis-dispatched 14 раз). Эпик 31 сработал как **last-resort backstop**, но без Эпика 32 каждая jose-style task будет жечь 30 минут вместо 5.

**Метрика successful run БЕЗ Эпика 32:**
- 38 wasted extract-insights dispatches (~19 минут / ~$1.9)
- 12 wasted ENV_SETUP fallback recoveries (~6 минут)
- 195 needs-formatting log noise WARN'ов
- ~25% всех execute-сессий имели неправильный context-fill calc

**Метрика после закрытия Эпика 32 (ожидаемая):**
- ≤2 extract-insights dispatches per task
- 0 ENV_SETUP infinite-loop incidents
- ≤30 unique log WARN'ов per 2-час run
- 100% execute-сессий правильный context-fill

---

## Out of Scope (backlog)

- **JWT/JOSE specific patterns** — task:067935 экспонировала ряд testing patterns (HS256 cross-token rejection, jose ESM peer-dep), но они доменные, не runner. Распакуются на distill.
- **Reviewer model selection rationale** — sonnet-4-6 выдал finding "use jose, not node:crypto" (line 462) — implementation-detail-AC vs public-API-AC nuance. Может стать отдельным retro-research для Эпика 27 расширения.
- **plan_max_waves=5 vs 8 mismatch** — runner exited at 5/8 waves "Лимит достигнут". Это by-config (config.yaml line 12: `plan_max_waves: 5`), но wave count `8` мысленно конфликтует. Не bug, conf hygiene.
- **`migrating pre-v3.2 state` повторяется 2 раза** (lines 18, 82) — для одного task, idempotent, не вредно. Может стать tier-2 cleanup.
