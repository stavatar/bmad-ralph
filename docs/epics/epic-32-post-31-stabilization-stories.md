# Эпик 32 — Стабилизация после Эпика 31 (v2.1)

**Status:** drafted
**Author:** Степан
**Date:** 2026-04-27
**Версия:** v2.1 (точечные правки после второго ревью; APPROVE-WITH-CHANGES вердикт без структурной переработки)
**Priority:** HIGH
**Triggered by:** Production smoke-test 2026-04-27 на codeLearnPlatform после Эпика 31 (~2 часа, 12 фиксаций, 7 уникальных задач, чистый выход `status=ok`). Эпик 31 валидирован, но смежные подсистемы (Эпик 6 distill, Эпик 10 context observability, Эпик 27 reviewer hallucination, Эпик 29 ENV_SETUP recovery, Эпик 30 review robustness) накопили сбои и проблемы с наблюдаемостью, перечисленные ниже.

---

## User Value

После закрытия эпика 32:
- **Помощник Клод видит полные тексты ошибок от всех внешних команд** (git, pnpm, vitest, jest, claude CLI и т.д.) → точная диагностика, меньше попыток на задачу, меньше «застрявших» сессий.
- Подсистема диагностики (Эпик 31) получает богатый контекст для верных вердиктов вместо догадок.
- LEARNINGS становятся точными: помощник пишет на основании реальных ошибок, а не своих предположений.
- Восстановление окружения (Эпик 29) видит фактические причины сбоев (например, `git stash` сейчас падает с `exit status 1`, а текст ошибки потерян) → правильные действия.
- Ложноположительный `context_window=200000` для модели `claude-opus-4-7[1m]` перестаёт **блокировать чистое ревью** через `HighFillPctThreshold` (Story 30-3) — это функциональное последствие, а не только шум в логах.
- Журналы становятся тише: 193 повторов `Entry saved [needs-formatting]`, 39 упоминаний `extract-insights`, 19 пустых `(entry: : )` за 2 часа исчезают.
- Производительность ралфа на любом проекте улучшается в 2-3 раза для проблемных задач за счёт корректной диагностики.

---

## Изменения относительно плана v1

Критическое ревью v1 обнаружило шесть классов дефектов, которые исправлены в v2:

1. **Подмена корневой причины (Story 32-2 v1).** v1 утверждал «Stash не передаёт `--include-untracked`», но в `runner/git.go:338` этот флаг **уже есть** с момента Story 29-4. Реальная причина `git stash exit 1` неизвестна, потому что код использует `cmd.Output()` который теряет stderr. v2 решает это инфраструктурно через **новую задачу 32-0 (полное логирование ошибок от всех внешних команд)**, а 32-2 переформулирована как «после следующего smoke-test проанализировать реальные ошибки stash из обновлённых логов».

2. **Несуществующая подсистема (Story 32-6 v1).** v1 описывал «extract-insights orchestrator gate», но в Go-коде ралфа нет такой подсистемы. 38 упоминаний `extract-insights` — это текст внутри LEARNING-entries, который **сам Клод-исполнитель пишет** в файле уроков. То есть это **петля LLM через primacy-zone**: исполнитель видит свои старые записи в `__LEARNINGS_CONTENT__` → пишет похожие новые. v2 переформулирует задачу как фильтр самореферентных LEARNING-записей (см. Story 32-3 v2).

3. **Расхождения в подсчётах** (пересчитано grep'ом по `ralph-stderr.log`):

| Симптом | v1 спека | Реальный лог | Δ |
|---|---|---|---|
| `Entry saved [needs-formatting]` | 195 | **193** | −2 |
| `bufio.Scanner: token too long` | 12 | **11** | −1 |
| `task not found in file` | 12 | **7** | −5 (overcount) |
| `git stash: push: exit status 1` | 6 | **7** | +1 |
| `failed to remove invalid findings` | 3 | **2** | −1 |
| `extract-insights` упоминания | 38 | **39** | +1 |
| `context_window=200000` | 34 | **39** | +5 |
| `exceeds critical threshold` | 15 | **15** | 0 |
| `(entry: : )` пустые | 19 | **19** | 0 |

4. **Пересмотр уровней важности.** В v1 ревью обнаружило избыточную классификацию:

| Bug | v1 severity | v2 severity | Обоснование |
|---|---|---|---|
| C-1 (`context_window=200000`) | CRITICAL | **CRITICAL** (подтверждён) | `runner/runner.go:361-374` использует `fillPct > HighFillPctThreshold` для **block clean review** (Story 30-3) — функциональное последствие, не только шум |
| C-3 (Scanner overflow) | CRITICAL | **HIGH** | Деградация detection, не функциональный сбой; влияет только на скорость диагностики |
| H-2 (extract-insights) | HIGH | **MEDIUM** (рефрейм) | Это петля промптинга, не код-баг; решается через `InjectFeedback` фильтр |
| H-4 (`failed to remove`) | HIGH | **MEDIUM** | Только 2 случая, idempotent fix тривиален |
| H-5 (doc drift) | HIGH | **LOW** | Документация, не код |
| M-3 (low-effort sessions) | MEDIUM | **LOW** | Только 2 случая, нет признаков infinite loop |
| M-5 (empty commits WARN) | MEDIUM | **LOW** | Hygiene, defense-in-depth |
| L-2 (`last-tick.txt`) | LOW | **OUT-OF-SCOPE** | Это внешний sidecar монитор, не код ралфа |

5. **Объединение задач после consolidation:**
- 32-2 v1 разделена на 32-2a (анализ stash после 32-0) + 32-2b (поиск задачи по hash);
- 32-7 v1 + 32-11 v1 объединены (overlap по smoke_test без findings);
- 32-7 v1 + 32-14 v1 объединены (детектирование пустых фиксаций — defense-in-depth);
- 32-16 v1 → backlog (out-of-scope).

6. **Структура плана.** v1 был плоским списком 16 задач без зависимостей. v2 структурирован по фазам: фаза 0 (фундамент 32-0), фазы 1-3 по уровню важности.

После consolidation: 16 задач v1 → **11 задач v2** (включая фундаментальную 32-0).

---

## Изменения v2 → v2.1 (после второго ревью)

Второе ревью вынесло вердикт **APPROVE-WITH-CHANGES**: структура плана признана корректной, требуется 8 точечных правок без переработки. Все правки внесены в этот файл с маркерами `<!-- Правка N (v2.1) -->`.

| № | Тип | Что изменено | Затронутые задачи |
|---|---|---|---|
| 1 | Серьёзная | Расширен охват `exec.Command` + `bufio.Scanner` callsite'ов с явным чек-листом | 32-0 (AC-5, AC-6, T2-T4), 32-4 (AC-5) |
| 2 | Серьёзная | Введён верхний предел `MaxCapturedStderrSize = 1 MB` для защиты от overflow | 32-0 (AC-7, AC-8/9/10) |
| 3 | Важная | Evergreen-стратегия фильтра LEARNING: positive marker по path-префиксу + опционально config-extension | 32-3 (AC-1, AC-2) |
| 4 | Важная | Regex-fallback `\[1m\]$` / `\[200k\]$` для будущих модельных ID | 32-1 (AC-2 расширен, AC-2b добавлен) |
| 5 | Важная | Явное gating-условие для 32-2a в разделе Order of Implementation (3 пункта блокировки) | Order of Implementation, Story 32-2a |
| 6 | Мелкая | Использовать существующий `acceptAsClean` helper (Story D.4) с `stepName='filter-to-zero-empty-findings'` | 32-9 (AC-2b, AC-4b) |
| 7 | Мелкая | Понижены: 32-2a CRITICAL → HIGH placeholder (escalate post-analysis); 32-5 HIGH → MEDIUM (1 случай) | 32-2a, 32-5 |
| 8 | Мелкая | Добавлено поле `Related epics:` в каждой задаче 32-0..32-10 для retro и Knowledge Extraction Protocol | все задачи |

---

## Архитектурный контекст

**Затрагиваемые модули (для 32-0 — фундамента):**
- `runner/git.go` — 16 callsite'ов `exec.Command`, из них 14 используют `cmd.Output()` (теряют stderr)
- `runner/runner.go` — 3 callsite'а `exec.Command` для git внутри runner (через goroutine wrappers)
- `runner/escalation.go` — `RunVerifyCommand` (строка 216) уже использует `CombinedOutput` (хороший образец)
- `session/session.go:97-105` — единственное место запуска Claude CLI; уже захватывает stderr в `RawResult.Stderr` (хороший образец)
- `cmd/ralph/plan.go` — exec.Command callsite'ы для plan-флоу
- `runner/env_detect.go:134` — `bufio.NewScanner` без `scanner.Buffer()` (default 64KB)

**Существующие инварианты (не ломать):**
- Story 29-4 Stash flag `--include-untracked` остаётся (`runner/git.go:338`)
- `RawResult.Stderr` контракт session.go:97-105 — расширяем callers, не сам контракт
- `EstimateMaxContextFill` идемпотентна — пересчёт безопасен; добавляем поправку контекстного окна перед расчётом
- Эпик 31 `LastDiagnosticVerdict` / `EscalationHistory` поля — расширяем context, не структуру

---

## Структура задач

| Фаза | Задачи | Severity | Что закрывает |
|---|---|---|---|
| **Фаза 0 (фундамент)** | 32-0 | ОСНОВА | Полное логирование ошибок от всех внешних команд |
| **Фаза 1 (CRITICAL)** | 32-1 | CRITICAL | Контекстное окно для `[1m]` моделей блокирует ревью |
| **Фаза 1 (CRITICAL)** | 32-2b | CRITICAL | `task not found in file` (hash-based fallback) |
| **Фаза 1 (BLOCKED, escalate post-analysis)** | 32-2a | HIGH placeholder | `git stash exit 1` (severity → CRITICAL после stderr-классификации) <!-- Правка 7 (v2.1) --> |
| **Фаза 2 (HIGH)** | 32-3 | HIGH | Фильтр самореферентных LEARNING-записей |
| **Фаза 2 (HIGH)** | 32-4 | HIGH | Scanner buffer expansion для JSONL |
| **Фаза 3 (MEDIUM)** | 32-5 | MEDIUM | Auto-distill при OverBudget на старте <!-- Правка 7 (v2.1): HIGH → MEDIUM --> |
| **Фаза 3 (MEDIUM)** | 32-6 | MEDIUM | Дедупликация WARN'ов про needs-formatting |
| **Фаза 3 (MEDIUM)** | 32-7 | MEDIUM | Idempotent findings file lifecycle |
| **Фаза 3 (MEDIUM)** | 32-8 | MEDIUM | Skip section headers в парсере LEARNINGS |
| **Фаза 3 (MEDIUM)** | 32-9 | MEDIUM | Smoke_test pre-condition + early-exit для пустых findings |
| **Фаза 4 (LOW / backlog)** | 32-10 | LOW | Doc sync + hygiene (фиксации с files=0, source=default 0%, monitoring sidecar) |

---

## Найденные проблемы (с уточнёнными частотами)

Smoke-test длился с 15:50 UTC до 17:42 UTC, 5/8 волн (`plan_max_waves=5`), модель execute = `claude-opus-4-7[1m]`, модель review = `claude-sonnet-4-6`. Источники: `ralph-stderr.log` (627 строк), JSONL сессий, state-файлы.

### CRITICAL bugs

#### Bug C-1: `context_window=200000` для модели `claude-opus-4-7[1m]` блокирует ревью

**Severity:** CRITICAL (поднят обратно после ревью; v1 был верно классифицирован)
**Frequency:** 39 повторов `context_window=200000` + 15 ложноположительных ERROR'ов про `exceeds critical threshold`
**Root cause:**
В `runner/context.go:152-154` функция `logContextFill` ставит `source=model` если `metrics.ContextWindow > 0`. Claude Code CLI для модели `claude-opus-4-7[1m]` возвращает `modelUsage[*].contextWindow=200000` (видимо, базовое значение модели, суффикс `[1m]` обрабатывается отдельно). В результате runner считает fill относительно 200K окна, хотя модель работает с 1M окном.

**Функциональное последствие (важно — это не только шум):**
В `runner/runner.go:361-374` (R-1 guard из Story 30-3) проверяется `fillPct > HighFillPctThreshold` для **блокировки чистого ревью**:
```go
if outcome.Clean && outcome.SessionMetrics != nil && rc.Cfg.HighFillPctThreshold > 0 {
    fillPct := EstimateMaxContextFill(outcome.SessionMetrics, DefaultContextWindow)
    if fillPct > rc.Cfg.HighFillPctThreshold {
        outcome.Clean = false
        outcome.Failed = true
        outcome.HighFillPctBlocked = true
    }
}
```
Это означает: если CLI вернул `contextWindow=200000` для opus-4-7[1m], а реальный fill ≈ 17% от 1M окна, runner видит 85% от 200K окна и **переводит чистое ревью в Failed**. Это и есть функциональный bug, не только шум в логах.

**Closed by:** Story 32-1
**Verification:** Lookup-table `model_id → effective_context_window` (`claude-opus-4-7[1m] → 1000000`); 0 повторов `context_window=200000` для `[1m]` моделей в следующем smoke-test.

---

#### Bug C-2: `git stash: push: exit status 1` + `task not found in file`

**Severity:** CRITICAL
**Frequency:** 7 повторов `git stash exit 1` + 7 повторов `task not found`, на одной задаче `task:067935` растянутые на ~30 минут
**Root cause analysis (после ревью v1):**
- **Stash failure:** `runner/git.go:338` уже содержит `--include-untracked` (Story 29-4 это исправила). Реальная причина текущего сбоя **неизвестна**, потому что строка 340 использует `pushCmd.Output()` который теряет stderr. После 32-0 текст ошибки stash будет в логе следующего запуска и Story 32-2a сможет провести точный анализ.
- **Task insertion failure:** `InsertTaskBefore(r.TasksFile, taskText, fixTaskText)` ищет точное совпадение `taskText` в `sprint-tasks.md`. Когда Эпик 31 `epic_regen` отработал, файл задач **перегенерировался** с новой текстовой формулировкой. Старый `taskText` в памяти Runner'а больше не существует в файле → `task not found in file`. Это решается через **поиск задачи по hash** (Story 32-2b).

**Compounding effect:** stash fails → состояние рабочего дерева остаётся грязным → следующая сессия видит смешанное состояние → ENV_SETUP сигнал снова срабатывает → петля продолжается. 13-сессионная зависшая петля на task:067935 (per LEARNINGS).

**Closed by:** Story 32-2a (анализ после 32-0) + Story 32-2b (поиск по hash)
**Verification:** 0 повторов `task not found in file` в smoke-runs с epic-regen; для stash — после 32-0 текст реальной ошибки попадёт в лог и будет проанализирован в 32-2a.

---

### HIGH bugs

#### Bug H-1: `bufio.Scanner: token too long` ломает JSONL env-detection

**Severity:** HIGH (понижено с CRITICAL)
**Frequency:** 11 повторов из 40 execute-сессий (28%)
**Root cause:** `runner/env_detect.go:134` использует default buffer = `bufio.MaxScanTokenSize` (64KB). Claude Code JSONL пишет полную сессию одним JSONL-line per turn — после 10 turn'ов с большими tool_result блоками одна строка превышает 64KB.

**Impact (понижение severity):** При сбое detection возвращает fallback `no env issue` — это деградация скорости диагностики, не функциональный сбой (Эпик 31 EXHAUSTED diagnostic подхватывает на следующем уровне). Поэтому HIGH, не CRITICAL.

**Closed by:** Story 32-4
**Verification:** 0 повторов `bufio.Scanner: token too long` в следующем smoke-run.

---

#### Bug H-2: Auto-distill at run start fails post-restore

**Severity:** HIGH (понижено с CRITICAL)
**Frequency:** 1 случай, но triggered every run start when LEARNINGS overbudget
**Root cause:** Distill пишет компрессированный файл (444 → ?? lines), но validate видит результат уже после restore из backup. Это противоречит логированию: `Backups restored` логируется ДО `validate failed`. Гипотеза: `runner/knowledge_distill.go` имеет race — backup restore запускается до validation, либо validation работает на stale view of file.

**Impact (понижение severity):** Run continues, но LEARNINGS остаётся overbudget → cascade WARN'ов на каждой entry-save. Не функциональный сбой, но раздражающий шум.

**Closed by:** Story 32-5
**Verification:** Unit-test: distill from 444 lines must produce ≤200 lines or retry with stricter compression. Integration: 0 повторов `auto-distill at run start failed` в logs.

---

#### Bug H-3: Самореферентные LEARNING-записи (39 упоминаний `extract-insights`)

**Severity:** HIGH (рефрейм из v1 «orchestrator gate»)
**Frequency:** 39 упоминаний `extract-insights` в WARN-логах (из needs-formatting entries) — на task:067935 эта тема dispatched 15 раз подряд по словам самого исполнителя
**Root cause analysis (после ревью v1):**
v1 описывал «extract-insights orchestrator gate, который не wired». Это **подмена реальной причины**. В Go-коде ралфа подсистемы `extract-insights` **не существует**. Реальный механизм:

1. Помощник Клод-исполнитель имеет в primacy-zone `__LEARNINGS_CONTENT__` (содержимое LEARNINGS.md).
2. В этом содержимом есть записи вида `tooling: extract-insights misdispatched on task:02fefe`.
3. Помощник, видя эти записи, **сам пишет похожие новые записи** в LEARNINGS.md в текущей сессии — это и есть «39 упоминаний».
4. Каждый следующий ралф-запуск получает ещё больше таких записей в primacy-zone → петля усиливается.

То есть это **петля LLM через primacy-zone**, а не bug в Go-коде. Решение — фильтр самореферентных записей в `InjectFeedback` (или в коде, который формирует `__LEARNINGS_CONTENT__`).

**Closed by:** Story 32-3
**Verification:** ≤2 упоминания `extract-insights` в LEARNINGS.md после фильтрации; petля затухает за 1-2 ралф-запуска.

---

### MEDIUM bugs

#### Bug M-1: `Entry saved [needs-formatting]` log spam (193 повтора)

**Severity:** MEDIUM (понижено с HIGH)
**Frequency:** 193 повтора за 2 часа = ~1 повтор / 37 секунд
**Root cause:** Каждый раз когда исполнитель saves entry в LEARNINGS.md без правильного формата, runner защищает entry-marker `[needs-formatting]` и логирует WARN. Это **by-design** Эпика 6, но spam указывает что (1) distill не запускается достаточно часто, (2) исполнитель никогда не пишет в правильном формате (postpone-strategy неэффективна).
**Impact (severity):** Только шум в логах, нет функциональных последствий → MEDIUM.
**Closed by:** Story 32-6
**Verification:** ≤1 WARN per unique entry text per pre-distill window.

---

#### Bug M-2: `failed to remove invalid findings: file not found` (2 повтора)

**Severity:** MEDIUM (понижено с HIGH)
**Frequency:** 2 повтора (а не 3 как в v1)
**Root cause:** Review-fix цикл (Эпик 30) пытается вызвать `RemoveInvalidFindings(projectRoot)` после executor'ом FINDINGS_INVALID telemetry, но к тому моменту findings file уже был удалён ранее. Решение: idempotent semantics — `os.IsNotExist(err)` → return nil без error.
**Closed by:** Story 32-7
**Verification:** 0 WARN'ов `failed to remove invalid findings` в smoke-run.

---

#### Bug M-3: LEARNINGS.md rewrite triggers 19 пустых `(entry: : )` warnings

**Severity:** MEDIUM
**Frequency:** 1 эпизод = 19 cascade warnings
**Root cause:** Когда LEARNINGS.md был полностью rewritten (distillation), revalidation re-parses весь файл и **section headers** (`## Tooling`, `## Errors`) parsed как entries — `entry: : ` (пустые namespace + content).
**Closed by:** Story 32-8
**Verification:** 0 повторов `(entry: : )` после distill events.

---

#### Bug M-4: Smoke_test verdict=agree без findings → пустой decompose

**Severity:** MEDIUM
**Frequency:** 1 случай, но указывает на logical gap
**Root cause:** Diagnostic дал verdict `smoke_test`, runner запустил smoke-test с пустым findings-payload, smoke-test handler видит "no findings to evaluate" и defaults to `agree`. Это абсурдная семантика — smoke-test предназначен валидировать findings, без них он автоматически agree → decompose, что бессмысленно для already-completed task.
**Closed by:** Story 32-9
**Verification:** Когда filter-to-zero после фильтрации даёт 0 findings, runner НЕ должен dispatch smoke_test.

---

### LOW issues

- **L-1:** Doc drift `DefaultContextWindow=200000` в `docs/architecture/context-window-observability.md` vs `1000000` в коде. Closed by Story 32-10.
- **L-2:** 5 повторов `source=default fill_pct=0.0%` (review sessions без metrics). Closed by Story 32-10.
- **L-3:** 3 пустые фиксации `files=0 insertions=0 deletions=0` (chore-commit pattern для duplicate-decomposed). Closed by Story 32-10 (defense-in-depth WARN level).

### OUT-OF-SCOPE (backlog)

- **`last-tick.txt` пропадает между tick'ами** — внешний monitoring sidecar, не код ралфа. → backlog.
- **Low-effort session counter cap** (M-3 v1) — 2 случая, нет признаков infinite loop. → backlog.
- **Auto-commit pending worktree changes** (M-4 v1) — отдельная задача после стабилизации stash. → backlog.

---

## Stories

### Story 32-0: Полное логирование ошибок от всех внешних команд (фундамент эпика)

**Severity:** ОСНОВА (от неё зависят 32-2a и косвенно остальные)
**Closes:** инфраструктурно усиливает все диагностические возможности (32-2a, контекст для Эпика 31 диагностики, точность LEARNINGS, точность Эпика 29 recovery)
<!-- Правка 8 (v2.1) -->
**Related epics:** 29 (ENV_SETUP recovery), 30 (review robustness), 31 (diagnostic verdicts), session.go образец (Epic 1)

**User Story:**
Как разработчик ралфа, я хочу чтобы все внешние команды (git, pnpm, vitest, claude CLI, sh -c verify) сохраняли полный текст ошибки в лог, чтобы диагностика, помощник Клод и я могли видеть реальные причины сбоев. Сейчас 14 callsite'ов в `runner/git.go` используют `cmd.Output()` который теряет stderr — невозможно установить причину `git stash: exit status 1` без воспроизведения локально.

**Acceptance Criteria:**

- AC-1: Создать helper `runner/exec_helper.go:RunCommandCapture(ctx, cmd *exec.Cmd) (stdout []byte, stderr []byte, err error)` — обёртка над `cmd.Run()` с раздельным захватом stdout и stderr через `bytes.Buffer`. Возвращает stderr **всегда** (даже при exit=0).
- AC-2: Все 14 callsite'ов `cmd.Output()` в `runner/git.go` заменены на `RunCommandCapture` или ручной паттерн `var stderrBuf bytes.Buffer; cmd.Stderr = &stderrBuf; out, err := cmd.Output()`. Stderr попадает в обёрнутую ошибку: `fmt.Errorf("runner: git stash: push: exit %d: %s: %w", exitCode, strings.TrimSpace(stderr), err)`.
- AC-3: Helper `runner/exec_helper.go:WrapExecError(op string, cmd *exec.Cmd, stderr []byte, err error) error` — стандартизированный wrapper. Формат: `"runner: <op>: exit <code>: <stderr-trimmed>: <inner err>"`. Если stderr пустой — формат `"runner: <op>: <inner err>"`.
- AC-4: `RunVerifyCommand` (`runner/escalation.go:209`) уже использует `CombinedOutput` (хороший образец) — оставить, но добавить логирование команды + рабочей папки + длительности перед запуском (DEBUG level) и после (если err != nil — INFO level с stderr-snippet).
- AC-5: Все callsite'ы в `runner/runner.go` (3 шт.: `parentCmd` line 1634, `git status` line 3582, `git ls-files` line 3609) обновлены аналогично.
<!-- Правка 1 (v2.1) — расширение AC-5 с явным чек-листом всех callsite'ов exec.Command -->
- AC-5b: **Чек-лист всех callsite'ов `exec.Command` / `exec.CommandContext` вне `runner/git.go` и `runner/runner.go`** (явно перечислены, чтобы ни один не был пропущен):
  1. `runner/escalation.go:1265` — `exec.CommandContext(ctx, "git", "show", sha)` в `gitShow`. Уже использует `CombinedOutput()` (хороший образец), но добавить DEBUG-логирование команды + папки + длительности по аналогии с AC-4.
  2. `runner/escalation.go:RunVerifyCommand` (line ~209-216) — см. AC-4 (отдельная enrichment).
  3. `cmd/ralph/plan.go:305` — `exec.CommandContext(ctx.Background(), "git", "diff", ...)` в `extractCodeContext`. Сейчас `cmd.Output()` теряет stderr. Заменить на `RunCommandCapture` ИЛИ задокументировать в doc-comment "graceful degradation acceptable, stderr loss intentional".
  4. `cmd/ralph/plan.go:587` — `exec.Command("git", "tag", tagName)` в `createWaveTag`. Сейчас `cmd.Run()` теряет stderr. Заменить на `RunCommandCapture` чтобы WARN-сообщение содержало текст ошибки от git (например, "tag already exists").
- AC-6: `cmd/ralph/plan.go` exec.Command callsite'ы (см. AC-5b пункты 3-4) обновлены или явно задокументированы как "graceful degradation acceptable".
<!-- Правка 2 (v2.1) — верхний предел захваченного stderr -->
- AC-7: Stderr **не обрезается** при логировании ошибки на ERROR/WARN level до достижения константы `MaxCapturedStderrSize = 1 * 1024 * 1024` (1 MB). Контракт: stderr — основной диагностический сигнал, обрезание ниже 1 MB противоречит цели задачи. При превышении 1 MB — обрезать с маркером `[stderr truncated, total N bytes]`. Truncation допустим только для DEBUG-level success-логов с лимитом ~4KB. Защищает от overflow при бесконечной петле в pre-commit hook'е или плохом verify-скрипте, который выдаёт >100 MB stderr.
- AC-7b: Константа `MaxCapturedStderrSize` определена в `runner/exec_helper.go` рядом с helper-функциями, doc-comment объясняет почему именно 1 MB (баланс между диагностической полнотой и защитой от overflow).
- AC-8: Тест `TestRunCommandCapture_CapturesStderrOnFailure` — выполняет `sh -c "echo to_stdout; echo to_stderr 1>&2; exit 1"` и проверяет (1) stderr содержит "to_stderr", (2) stdout содержит "to_stdout", (3) wrapped error содержит "to_stderr".
- AC-9: Тест `TestRunCommandCapture_CapturesStderrOnSuccess` — `sh -c "echo to_stderr 1>&2"` exit=0; stderr возвращается, err=nil.
- AC-10: Тест `TestWrapExecError_FormatWithStderr` + `TestWrapExecError_FormatWithoutStderr` — формат строки.
<!-- Правка 2 (v2.1) — тест на overflow -->
- AC-10b: Тест `TestRunCommandCapture_StderrOverflow_Truncated` — выполняет команду генерирующую >2 MB stderr (например, `sh -c "yes 'x' | head -c 2097152 1>&2; exit 1"`); проверяет (1) длина захваченного stderr ≤ `MaxCapturedStderrSize`, (2) маркер `[stderr truncated, total ` присутствует, (3) указанное "total" значение ≥ 2_000_000.
- AC-11: Production verification (acceptance в retro): следующий smoke-test обнаруживает реальный текст ошибки `git stash` в логе (не просто `exit status 1`).

**Tasks:**
- T1: Создать `runner/exec_helper.go` с `RunCommandCapture`, `WrapExecError` и константой `MaxCapturedStderrSize`. Doc-comments объясняющие почему `Output()` недостаточен и почему 1 MB предел.
- T2: Аудит всех 14 callsite'ов `cmd.Output()` в `runner/git.go` — заменить с минимальным изменением сигнатур (внутри методов).
- T3: Аудит 3 callsite'ов в `runner/runner.go` (line 1634, 3582, 3609).
<!-- Правка 1 (v2.1) — T4 расширен явным чек-листом -->
- T4: Аудит `cmd/ralph/plan.go` exec.Command callsite'ов **по чек-листу AC-5b** (line 305 `extractCodeContext`, line 587 `createWaveTag`) и `runner/escalation.go:1265` (`gitShow` — добавить DEBUG-логирование без замены `CombinedOutput`).
- T5: Логирование команды + папки + длительности для verify command (`escalation.go:RunVerifyCommand`).
- T6: Тесты (6+ сценариев, включая `StderrOverflow_Truncated`).
- T7: Обновить doc-comment Stash/StashPop ссылкой на `RunCommandCapture` контракт.

**Dev Notes:**
- `session.go:97-105` уже захватывает stderr корректно — **не трогать**, использовать как образец.
- Память: 14 git вызовов × ~4KB stderr buffer = ~56KB max — пренебрежимо.
- Не превращать в interface — простой helper достаточен.

---

### Story 32-1: Поправка контекстного окна для `[1m]` моделей

**Severity:** CRITICAL
**Closes:** Bug C-1
**Depends on:** none
<!-- Правка 8 (v2.1) -->
**Related epics:** 10 (context observability), 29 (review robustness через Story 30-3 R-1 guard), 30 (HighFillPctThreshold integration)

**User Story:**
Как разработчик ралфа, я хочу чтобы для модели `claude-opus-4-7[1m]` runner использовал реальное окно 1M токенов, а не 200K возвращаемое CLI. Сейчас CLI возвращает `contextWindow=200000` (видимо, base-model значение), runner считает fill относительно 200K, попадает в `HighFillPctThreshold` (Story 30-3) и **блокирует чистое ревью**, переводя его в Failed. Это функциональный bug, не только шум в логах.

**Acceptance Criteria:**

- AC-1: Создать lookup-table `runner/context.go:KnownModelContextWindows = map[string]int{"claude-opus-4-7[1m]": 1_000_000, "claude-sonnet-4-6[1m]": 1_000_000, "claude-opus-4-7": 200_000, "claude-sonnet-4-6": 200_000, "claude-haiku-4-5": 200_000}`.
<!-- Правка 4 (v2.1) — regex-fallback для evergreen-стратегии -->
- AC-2: Новый helper `NormalizeContextWindow(modelID string, reportedCW int) (int, source string)` со следующим приоритетом lookup'а:
  1. **Точное совпадение в lookup-table:** если `modelID` в `KnownModelContextWindows` AND `reportedCW > 0` AND `reportedCW < KnownModelContextWindows[modelID]` → возвращает `KnownModelContextWindows[modelID], "model_corrected"`.
  2. **Regex-fallback для будущих моделей:** если `modelID` НЕ в lookup-table, но матчит:
     - `regexp.MustCompile(\`\[1m\]$\`)` → возвращает `1_000_000, "model_corrected_regex"` (защита от будущих `claude-opus-5-0[1m]`, `claude-sonnet-5-0[1m]` и т.п. — без regex'а они снова заблокируют чистое ревью через R-1 guard)
     - `regexp.MustCompile(\`\[200k\]$\`)` → возвращает `200_000, "model_corrected_regex"`
  3. **Passthrough:** иначе — `reportedCW, "model"` (если `reportedCW > 0`) или fallback на `DefaultContextWindow, "default"`.
- AC-2b: Тест `TestNormalizeContextWindow_RegexFallback_FutureOpus5` — `modelID="claude-opus-5-0[1m]"` (НЕ в lookup-table), `reportedCW=200000` → `(1_000_000, "model_corrected_regex")`. Защищает от регрессии C-1 при появлении новых `[1m]` моделей.
- AC-2c: Тест `TestNormalizeContextWindow_RegexFallback_Future200k` — `modelID="claude-future-model[200k]"`, `reportedCW=0` → `(200_000, "model_corrected_regex")`.
- AC-3: `logContextFill` принимает `modelID string` параметр (из `Cfg.ModelExecute` / `Cfg.ModelReview` / `Cfg.DiagnosticModel`); вызывает `NormalizeContextWindow` перед логированием.
- AC-4: `EstimateMaxContextFill` (для R-1 guard в `runner.go:362`) **тоже** использует normalized context window — иначе block-clean будет ложноположительный.
- AC-5: Все callsite'ы `logContextFill` и `EstimateMaxContextFill` (для R-1) обновлены передавать modelID.
- AC-6: Тест `TestNormalizeContextWindow_OpusOneMillion`: `modelID="claude-opus-4-7[1m]", reportedCW=200000` → `(1000000, "model_corrected")`.
- AC-7: Тест `TestNormalizeContextWindow_UnknownModel`: `modelID="claude-future-model"` → `(reportedCW, "model")` (passthrough).
- AC-8: Тест `TestKnownModelContextWindows_Coverage`: каждое значение `Cfg.ModelExecute`/`Cfg.ModelReview`/`Cfg.DiagnosticModel` defaults присутствует в таблице.
- AC-9: Тест `TestEstimateMaxContextFill_OpusOneMillion_NotBlocking` — ловит регрессию: `metrics.ContextWindow=200000, modelID="claude-opus-4-7[1m]"`, реальный fill ≈ 17% от 1M → не превышает `HighFillPctThreshold=95.0`.
- AC-10: Production verification: 0 повторов `context_window=200000` для `[1m]` моделей в смок-тесте.

**Tasks:**
- T1: Lookup-table + `NormalizeContextWindow` helper + тесты.
- T2: Обновить `logContextFill` сигнатуру (+ all callsites).
- T3: Обновить R-1 guard в `runner.go:361` использовать normalized cw.
- T4: Coverage-тест.
- T5: Регрессионный тест на R-1 (block-clean не срабатывает на корректно нормализованных значениях).

**Dev Notes:**
- Только `[1m]` варианты получают override (для других моделей CLI возвращает корректное значение).
- Source=`model_corrected` отличается от `source=model` для observability в логах — аналитики ралфа смогут отслеживать override-rate.

---

### Story 32-2a: Анализ реальных ошибок git stash (после 32-0)

<!-- Правка 7 (v2.1) — понижение severity до HIGH placeholder -->
**Severity:** HIGH (placeholder; **escalate to CRITICAL post-analysis** если stderr-классификация выявит функциональный сбой). Скелетная задача без AC по факту fix'а до получения реальных stderr — поэтому HIGH адекватнее CRITICAL пока не известна категория сбоя.
**Closes:** Bug C-2 (часть про stash)
<!-- Правка 5 (v2.1) — явное gating-условие -->
**Depends on (gating-условие, ВСЕ ТРИ обязательны):**
1. Story 32-0 merged в `main`.
2. Новый production smoke-test пробежал ≥1 раз с обновлёнными логами (после деплоя 32-0 в production runner).
3. Stderr-классификация stash failures задокументирована (хотя бы 3 типа причин из `ralph-stderr.log` следующего smoke-run'а), либо явно зафиксировано "stash failures отсутствуют после 32-0" → задача закрывается без code change.
<!-- Правка 8 (v2.1) -->
**Related epics:** 29 (ENV_SETUP recovery — текущий callsite Stash), 32-0 (фундамент логирования)
**Blocker flag:** `BLOCKED-UNTIL-32-0-DEPLOYED-AND-SMOKE-TEST-RUN`

**User Story:**
Как разработчик ралфа, я хочу провести точный анализ реальной причины `git stash: push: exit status 1` на основе stderr, который попадёт в лог после Story 32-0. Гипотезы (требуют верификации stderr): (1) stash conflict с pre-existing index changes, (2) lock file collision, (3) hook interference, (4) что-то ещё.

**Acceptance Criteria:**

- AC-1: После следующего production smoke-test (после деплоя 32-0) собрать все stderr-снимки `git stash: push: exit status 1` из `ralph-stderr.log`.
- AC-2: Классифицировать причины (минимум 1 уникальная категория) на основе stderr.
- AC-3: Написать конкретный fix в `runner/escalation.go:envRecovery` или `runner/git.go:Stash` под обнаруженную категорию (детальное AC появится после анализа).
- AC-4: Тест воспроизводящий обнаруженную категорию через filesystem-фикстуру (например, lock-файл, conflicting index entry).
- AC-5: Production verification: 0 повторов `git stash: push: exit status 1` в smoke-run после fix'а.

**Tasks (после анализа):**
- T1: grep + классификация stderr из логов.
- T2: Документация причин в `docs/analysis/2026-XX-XX-stash-failures.md`.
- T3: Конкретный fix (TBD).
- T4: Регрессионный тест.

**Dev Notes:**
- Эта задача **намеренно скелетная** до момента сбора реальных stderr. Без 32-0 анализ невозможен.
- Если stderr окажется тривиальным (например, `pre-commit hook denied`), fix может быть однострочным.

---

### Story 32-2b: Поиск задачи по hash после регенерации sprint-tasks.md

**Severity:** CRITICAL
**Closes:** Bug C-2 (часть про task not found)
**Depends on:** none
<!-- Правка 8 (v2.1) -->
**Related epics:** 29 (ENV_SETUP recovery — InsertTaskBefore callsite), 31 (epic_regen, который перегенерирует sprint-tasks.md)

**User Story:**
Как ралф, я хочу что envRecovery (Эпик 29) находил задачу в `sprint-tasks.md` даже после того как Эпик 31 epic_regen перегенерировал файл с новой формулировкой задачи, чтобы пайплайн восстановления окружения не падал молча на 7 случаях за запуск.

**Acceptance Criteria:**

- AC-1: Новый helper `runner/scan.go:FindTaskByHash(tasksFile string, taskHash string) (lineNumber int, taskText string, err error)` — сканирует файл, для каждой задачи вычисляет `TaskHash(taskText)`, возвращает совпадение по hash.
- AC-2: `runner/escalation.go:envRecovery` — при ошибке `InsertTaskBefore` с inner error содержащим `task not found in file` → fallback на `FindTaskByHash(taskHash)` → если найден, retry `InsertTaskBefore` с актуальным `taskText`.
- AC-3: Если `FindTaskByHash` тоже возвращает not-found → wrap original error с подсказкой "(task likely removed by epic_regen)".
- AC-4: Тест `TestFindTaskByHash_MatchesAfterRegeneration` — sprint-tasks.md перегенерирован между attempts (taskText изменился, но hash тот же), helper находит задачу.
- AC-5: Тест `TestFindTaskByHash_NotFound` — отсутствующий hash → wrapped error.
- AC-6: Тест `TestEnvRecovery_FallbackToHashLookup` — mock InsertTaskBefore первый раз fails, hash lookup succeeds, retry succeeds.
- AC-7: Production verification: 0 повторов `task not found in file` в smoke-run с epic-regen.

**Tasks:**
- T1: `FindTaskByHash` helper + unit-тест.
- T2: Fallback path в `envRecovery`.
- T3: Integration-тест (regen mid-recovery).
- T4: Doc-comment про hash-based fallback.

**Dev Notes:**
- Hash вычисляется через `TaskHash` (существующая функция в `runner/scan.go`).
- Эпик 29 был спроектирован до Эпика 31 epic_regen capability — несовместимость естественна.

---

### Story 32-3: Фильтр самореферентных LEARNING-записей

**Severity:** HIGH
**Closes:** Bug H-3 (рефрейм из v1 «extract-insights gate»)
**Depends on:** none
<!-- Правка 8 (v2.1) -->
**Related epics:** 6 (distill — взаимодействие с LEARNINGS lifecycle), 29 (LEARNING-петля наблюдалась в Эпике 29 retro)

**User Story:**
Как помощник Клод, я хочу не получать в primacy-zone (`__LEARNINGS_CONTENT__`) собственные старые записи о тулинге ралфа (например, `tooling: extract-insights misdispatched`, `orchestrator gate not wired`, `0220e64 chore-commit pattern`), потому что они создают петлю промптинга: я вижу свои старые наблюдения → пишу похожие новые → следующий запуск получает ещё больше → петля усиливается.

**Acceptance Criteria:**

<!-- Правка 3 (v2.1) — evergreen-стратегия фильтра -->
- AC-1: В `runner/knowledge_inject.go` (или wherever формируется `__LEARNINGS_CONTENT__`) реализовать **двухуровневый фильтр** запись-за-записью. Запись считается самореферентной если выполняется ЛЮБОЕ из двух условий:
  - **Условие (а) — positive marker по path-префиксу (evergreen):** category/path-поле записи начинается с одного из префиксов `["ralph/", "runner/", "ralph-internal/", "ralph-tooling/"]` (case-insensitive). Это **default-стратегия** — она ловит ВСЕ будущие ralph-internal теги (`dirty-state-recovery`, `plan-mode`, `sprint-rotate` и т.п.) без code change.
  - **Условие (б) — explicit configurable list:** записи с тагом, перечисленным в `cfg.LearningSelfReferentialTags` (новое поле в `config.Config`, default-значение `[]string{"orchestrator", "extract-insights", "chore-commit", "needs-formatting"}`). Сделано через config чтобы команда могла расширить список без релиза. AC-1b: добавить YAML schema validation для нового поля.
- AC-2: ~~Запись считается самореферентной если её tag/category совпадает с одним из `SelfReferentialTags` (case-insensitive substring match в первой строке записи).~~ **Заменено в v2.1** — вместо фрагильного case-insensitive substring-match-а используется comparison по path-prefix (см. AC-1 условие (а)). Substring-match сохраняется ТОЛЬКО для explicit configurable list (условие (б)) с явной нормализацией: `strings.HasPrefix(strings.ToLower(category), strings.ToLower(tag) + ":")` — match по leading префиксу с разделителем `:`, не произвольный substring.
- AC-3: Самореферентные записи **исключаются** из `__LEARNINGS_CONTENT__` placeholder при инъекции (но остаются в LEARNINGS.md — distill их обработает).
- AC-4: Опционально: WARN-логирование если фильтр обрезал >5 записей за инъекцию (сигнал что петля разрастается).
- AC-5: Тест `TestFilterSelfReferentialLearnings_ExcludesOrchestrator` — 5 записей где 3 содержат `tooling: extract-insights`, 2 предметные → фильтр возвращает 2 предметные.
- AC-6: Тест `TestFilterSelfReferentialLearnings_PreservesDomainEntries` — 5 предметных записей (jose, prisma, jwt) → все 5 возвращены без изменений.
<!-- Правка 3 (v2.1) — тесты для evergreen-стратегии -->
- AC-6b: Тест `TestFilterSelfReferentialLearnings_PathPrefixCatchesFutureTags` — записи с category `runner/dirty-state-recovery`, `ralph/plan-mode`, `ralph-internal/sprint-rotate` (НЕ в configurable list, но матчат path-prefix) → все три отфильтрованы. Защищает от регрессии H-3 при появлении новых ralph-internal тегов.
- AC-6c: Тест `TestFilterSelfReferentialLearnings_ConfigurableListExtension` — пустой default config + custom `cfg.LearningSelfReferentialTags = []string{"future-internal-tag"}` → запись `future-internal-tag: foo` отфильтрована, остальные prebuilt-prefix tags продолжают работать.
- AC-7: Production verification: ≤2 упоминания `extract-insights` в LEARNINGS.md следующего запуска (петля затухает).

**Tasks:**
- T1: Список тагов + фильтр-функция.
- T2: Интеграция в формирование `__LEARNINGS_CONTENT__`.
- T3: Тесты (3+ сценария: positive, negative, edge).
- T4: WARN если >5 отфильтровано.
- T5: Comment в код объясняющий природу петли LLM (для будущих контрибьюторов).

**Dev Notes:**
- Это **не код-баг**, а паттерн промптинга. Поэтому решение тоже на уровне промпта (фильтр primacy-zone), а не подсистемы Go.
- Альтернатива (более радикальная) — переработать distill-prompt чтобы он сам удалял ralph-internal записи. Но это отдельная история, фильтр на инъекции — минимальный fix.

---

### Story 32-4: Scanner buffer expansion для JSONL env-detection

**Severity:** HIGH
**Closes:** Bug H-1
**Depends on:** none
<!-- Правка 8 (v2.1) -->
**Related epics:** 29 (env-detection — основной потребитель JSONL parsing'а), 31 (diagnostic context консумит env-detection output)

**User Story:**
Как ралф, я хочу читать большие JSONL-line'ы (>64KB) от Claude Code CLI без сбоя `bufio.Scanner: token too long`, чтобы env-detection работал на длинных сессиях с большими tool_result блоками.

**Acceptance Criteria:**

- AC-1: `runner/env_detect.go:DetectEnvIssues` — после `bufio.NewScanner(f)` вызывает `scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)` (16MB max line).
- AC-2: Константа `MaxJSONLLineSize = 16 * 1024 * 1024` в начале файла с комментарием обоснования (почему 16MB).
- AC-3: Тест `TestDetectEnvIssues_LargeToolResultBlock` — JSONL line ~5MB с tool_result block содержащим env issue → detection succeeds.
- AC-4: Тест `TestDetectEnvIssues_OversizedLine` — JSONL line >16MB → возвращает wrapped error с inner `bufio.ErrTooLong` (graceful, не panic).
<!-- Правка 1 (v2.1) — явный чек-лист всех bufio.NewScanner callsite'ов -->
- AC-5: Audit `bufio.NewScanner` callsite'ов вне `runner/env_detect.go` (явный чек-лист, ни один не должен быть пропущен):
  1. `gates/gates.go:38` — `bufio.NewScanner(gate.Reader)` для interactive prompt input. Stdin input редко превышает 64 KB → patch **не нужен**, но добавить doc-comment объясняющий что default buffer достаточен для CLI prompt'ов.
  2. `cmd/ralph/distill.go:66` — `bufio.NewScanner(os.Stdin)` для y/N retry prompt'а. То же самое — patch не нужен, doc-comment.
  3. `cmd/ralph/plan.go:567` — `bufio.NewScanner(reader)` в `promptWaveFailure` для R/S/A menu. То же — patch не нужен, doc-comment.
  4. **Любой** будущий callsite читающий JSONL/log/file content (НЕ stdin/CLI) обязан использовать `scanner.Buffer(make([]byte, 0, 64*1024), MaxJSONLLineSize)` — задокументировать как convention в `runner/env_detect.go` doc-comment'е MaxJSONLLineSize.
- AC-5b: При появлении новых JSONL/file-reading callsite'ов — обязан использовать `MaxJSONLLineSize` константу через `scanner.Buffer(...)`. Задокументировать pattern в комментарии константы.
- AC-6: Production verification: 0 повторов `bufio.Scanner: token too long` в smoke-run.

**Tasks:**
- T1: Buffer expansion + const.
- T2: Тесты (LargeBlock + Oversized).
- T3: Audit других `bufio.NewScanner` callsite'ов **по чек-листу AC-5** (3 места: gates/gates.go, cmd/ralph/distill.go, cmd/ralph/plan.go) — добавить doc-comment'ы что default buffer достаточен для CLI input.

**Dev Notes:**
- Память: 16MB upper bound buffer per scanner instance — приемлемо, runs sequential.
- Альтернатива `bufio.Reader.ReadBytes('\n')` менее ergonomic.

---

### Story 32-5: Auto-distill at run start budget headroom + ordering audit

<!-- Правка 7 (v2.1) — понижение HIGH → MEDIUM (signal/noise rationale: 1 случай за 2 часа в smoke-test, каскад WARN'ов это шум, не функциональный сбой) -->
**Severity:** MEDIUM (понижено с HIGH в v2.1; обоснование: только 1 случай за 2-часовой smoke-run, каскад WARN'ов про needs-formatting — это шум, не функциональный сбой; понижение сохраняет signal/noise ratio для retro-аналитики)
**Closes:** Bug H-2
**Depends on:** none
<!-- Правка 8 (v2.1) -->
**Related epics:** 6 (distill core), 10 (LEARNINGS budget observability)

**User Story:**
Как ралф, я хочу что auto-distill при OverBudget на старте успешно компрессировал LEARNINGS.md ≤200 строк, чтобы после старта не было каскада 193 WARN'ов про needs-formatting.

**Acceptance Criteria:**

- AC-1: `runner/knowledge_distill.go:AutoDistill` — после первой попытки если validate fails с `criterion 1: budget exceeded`, retry с stricter compression target (80% от бюджета = 160 lines target).
- AC-2: Если 2-я попытка тоже fails — log ERROR с детальным diagnostic (current size, target, last-attempt size), но run continues.
- AC-3: Audit ordering: `Backups restored` log должен appear ПОСЛЕ `validation failed` (сейчас наоборот — confusing).
- AC-4: Validation criteria документированы в doc-comment `Validate` функции (criterion 1 = budget, criterion 2 = ?, criterion N = ?).
- AC-5: Тест `TestAutoDistill_RetryOnBudgetExceeded` — first call returns 225 lines for 200 budget → retry with 160 target → succeeds at 195 lines.
- AC-6: Тест `TestAutoDistill_TwoRetriesFail` — both calls return overbudget → ERROR logged, no panic.
- AC-7: Production verification: 0 повторов `auto-distill at run start failed` при OverBudget startup.

**Tasks:**
- T1: Retry-with-stricter-target loop.
- T2: Ordering audit (log order swap).
- T3: Validation criteria doc.
- T4: Тесты.
- T5: ERROR-level logging.

**Dev Notes:**
- Budget headroom = 80% pragma. Альтернатива bumping budget config до 250 — но это маскирует проблему.

---

### Story 32-6: Дедупликация WARN'ов про needs-formatting

**Severity:** MEDIUM
**Closes:** Bug M-1
**Depends on:** none
<!-- Правка 8 (v2.1) -->
**Related epics:** 6 (distill — событие сброса dedup-map), 28-5 (formatter session для needs-formatting), 10 (log volume reduction)

**User Story:**
Как разработчик ралфа, я хочу не видеть 193 повтора `Entry saved [needs-formatting]` за 2-часовой запуск — каждая уникальная entry должна логироваться один раз между событиями distill.

**Acceptance Criteria:**

- AC-1: `runner/knowledge_write.go` — добавить `seen map[string]struct{}` для уже-логированных entry-content hashes (SHA256 of entry text).
- AC-2: При `SaveEntry`, перед `log.Warn`, проверка `if _, ok := seen[hash]; !ok { log.Warn(...); seen[hash] = struct{}{} }`.
- AC-3: На distill event — `seen` map очищается (LEARNINGS rewrite — новая итерация).
- AC-4: Per-process state допустим — runner один на run.
- AC-5: Тест `TestSaveEntry_DedupsBySHA256` — 5 calls с same entry → только 1 WARN.
- AC-6: Тест `TestSaveEntry_DistinctEntries` — 5 calls с different entries → 5 WARN'ов.
- AC-7: Тест `TestSaveEntry_DistillResetsDedup` — после distill event, same entry снова logs WARN.
- AC-8: Production verification: ≤30 unique WARN'ов про needs-formatting за 2-часовой запуск.

**Tasks:**
- T1: Dedup map + reset hook.
- T2: Тесты.
- T3: Thread-safety (defensive sync.Mutex).

**Dev Notes:**
- Память: 200 entries × ~64 bytes hash = 13KB, negligible.

---

### Story 32-7: Idempotent findings file lifecycle

**Severity:** MEDIUM
**Closes:** Bug M-2
**Depends on:** none
<!-- Правка 8 (v2.1) -->
**Related epics:** 30 (review robustness — FINDINGS_INVALID telemetry path), 28-3 (filter-to-zero ClearFindingsFile semantics)

**User Story:**
Как ралф, я хочу что `RemoveInvalidFindings` и `NumberFindings` были idempotent — отсутствующий файл это не ошибка, а нормальное состояние (после ClearFindingsFile в early-exit или executor сам удалил).

**Acceptance Criteria:**

- AC-1: `runner/findings.go:RemoveInvalidFindings` — preflight `os.Stat(findingsPath)`; если `os.IsNotExist(err)` → return nil без error (idempotent semantics).
- AC-2: `runner/findings.go:NumberFindings` — same preflight pattern.
- AC-3: Все callsite'ы `removeInvalidFindings`/`numberFindings` обновлены: error returns теперь означают real failure (permission, IO), а не absence.
- AC-4: Тест `TestRemoveInvalidFindings_AbsentFile_NoError` — file отсутствует → nil.
- AC-5: Тест `TestRemoveInvalidFindings_PresentFile_Removes` — file present → removed, nil.
- AC-6: Тест `TestRemoveInvalidFindings_PermissionDenied` — read-only parent dir → wrapped error.
- AC-7: Production verification: 0 WARN'ов `failed to remove invalid findings ... cannot find the file specified`.

**Tasks:**
- T1: Idempotent semantics.
- T2: Тесты (3 сценария).
- T3: Audit callsite'ов.
- T4: Update doc-comments.

**Dev Notes:**
- Симметрично с `ClearFindingsFile` (которая уже idempotent).

---

### Story 32-8: LEARNINGS parser skip section headers

**Severity:** MEDIUM
**Closes:** Bug M-3
**Depends on:** none
<!-- Правка 8 (v2.1) -->
**Related epics:** 6 (distill — генерирует rewrite вызывающий re-parse), 10 (LEARNINGS lifecycle)

**User Story:**
Как ралф, я хочу что парсер LEARNINGS.md skip'ал markdown секционные заголовки (`## Tooling`, `## Errors`), а не парсил их как пустые entries `(entry: : )`.

**Acceptance Criteria:**

- AC-1: `runner/knowledge_write.go` (или wherever парсер entries lives) — функция parsing entries skips lines matching `^#{1,3}\s+\w+`.
- AC-2: Skips empty lines и list-only-bullets без content.
- AC-3: Тест `TestParseEntries_SkipsHeaders` — input `## Tooling\n\n- entry1\n\n## Errors\n\n- entry2` → возвращает 2 entries, no `(entry: : )` pseudo-entries.
- AC-4: Тест `TestParseEntries_HandlesMultipleHeaderLevels` — `# H1`, `## H2`, `### H3` все skipped.
- AC-5: Production verification: 0 повторов `(entry: : )` после distill events.

**Tasks:**
- T1: Parser fix + regex.
- T2: Тесты.
- T3: Verify ParseLearningEntries call sites.

---

### Story 32-9: Smoke_test pre-condition findings non-empty

**Severity:** MEDIUM
**Closes:** Bug M-4
**Depends on:** none
<!-- Правка 8 (v2.1) -->
**Related epics:** 31 (smoke_test verdict, диагностический router), Recursive Decomposition D.4 (`acceptAsClean` helper)

**User Story:**
Как ралф, я хочу что smoke_test handler не запускался с пустым findings-payload (текущий fallback на `agree per "when in doubt"` приводит к ложному decompose), а возвращал accept-as-clean раньше.

**Acceptance Criteria:**

- AC-1: `runner/escalation.go:handleSmokeTest` — preflight: если findings text пустой → return early-exit action (`acceptAsClean` или `escalationHalt`) без dispatching smoke_test.
- AC-2: Caller (filter-to-zero diagnostic) — если diagnostic verdict = `smoke_test` AND findings empty after filter → промежуточный fallback на `accept-as-clean` instead of dispatching smoke_test.
<!-- Правка 6 (v2.1) — symmetric telemetry через общий acceptAsClean helper -->
- AC-2b: **Использовать существующий `acceptAsClean` helper** (Story D.4, `runner/runner.go`) с параметром `stepName="filter-to-zero-empty-findings"` для симметричной telemetry. Помеченное правило из `code-quality-patterns.md`: «Asymmetric telemetry on parallel code paths — when two code paths perform the same logical operation (e.g., accept-task-as-clean from exhausted-flow vs spinning-flow vs filter-to-zero-empty-findings), BOTH must emit the same telemetry event (EscalationHistory entry, metric, log)». Без этого post-mortem analysis не сможет отличить empty-findings путь от обычного spinning accept-as-clean пути.
- AC-3: Тест `TestHandleSmokeTest_EmptyFindings_AcceptsAsClean`.
- AC-4: Тест `TestFilterToZero_EmptyFindings_BypassesSmokeTest`.
<!-- Правка 6 (v2.1) — assertion на EscalationHistory entry -->
- AC-4b: Тест `TestFilterToZero_EmptyFindings_EmitsEscalationHistoryEntry` — проверяет что после accept-as-clean через empty-findings путь, `EscalationHistory` содержит ровно одну запись с `Step == "filter-to-zero-empty-findings"` AND `Action == "accept_as_clean"` (или эквивалентный invariant в зависимости от helper signature). Защищает от регрессии симметрии telemetry.
- AC-5: Production verification: 0 повторов `smoke test verdict=agree ... no findings to evaluate`.

**Tasks:**
- T1: Preflight в handler.
- T2: Caller-side guard через общий `acceptAsClean` helper (Story D.4).
- T3: Тесты (включая EscalationHistory symmetry assertion).

**Dev Notes:**
- Это decompose-prevention, симметрично с Bug H-3 chain в v1 (теперь один общий fix).
- Не плодить параллельный путь accept-as-clean — helper из Story D.4 уже инкапсулирует EscalationHistory entry + metric + log, нужно только передать новый `stepName`.

---

### Story 32-10: Doc sync + observability hygiene (объединённая)

**Severity:** LOW
**Closes:** Bugs L-1, L-2, L-3
**Depends on:** Story 32-1 (для context-window mapping table)
<!-- Правка 8 (v2.1) -->
**Related epics:** 10 (context-window-observability docs), 30 (review robustness — fill_pct INFO logs), 28 (commit hygiene)

**User Story:**
Как контрибьютор ралфа, я хочу видеть согласованные значения констант между кодом и документацией, и не видеть бессмысленные `fill_pct=0.0% source=default` в INFO логах ревью-сессий.

**Acceptance Criteria:**

- AC-1 (L-1, doc sync): Заменить все `200000`/`200,000` references в `docs/architecture/context-window-observability.md` на `1000000`/`1,000,000` (или контекстуально на правильное значение для упомянутой модели).
- AC-2: Section "Расчёт примеров" обновлена с opus-4-7[1m] examples (1M context_window).
- AC-3: Добавить раздел "Model-context-window mapping table" со ссылкой на `KnownModelContextWindows` (из Story 32-1).
- AC-4: Sync-тест `TestDocSync_ContextWindowDefault` в `runner/context_test.go` — `strings.Contains(docContent, "DefaultContextWindow = 1000000")`.
- AC-5 (L-2, skip 0% logs): `runner/context.go:logContextFill` — когда `metrics == nil OR metrics.NumTurns == 0 OR fillPct == 0.0` → skip log entirely (не INFO).
- AC-6: Тест `TestLogContextFill_NilMetrics_SkipsLog`.
- AC-7 (L-3, empty commits WARN): `runner/runner.go:Execute` — после `commit stats` log: если `files == 0 AND insertions == 0 AND deletions == 0`, log WARN level с `reason` field.
- AC-8: `packages=""` поле omit когда `files == 0`.
- AC-9: Тест `TestCommitStats_EmptyCommit_WarnLevel`.
- AC-10: Production verification: 0 повторов `200000` в context-window-observability.md, 0 повторов `fill_pct=0.0% source=default` в INFO logs.

**Tasks:**
- T1: Doc rewrite (selective replace, не all — preserve historic-context секции).
- T2: Add mapping section ссылающийся на Story 32-1.
- T3: Sync-тест.
- T4: Skip 0% logs logic.
- T5: Empty commits WARN level.
- T6: packages field omission.
- T7: Все тесты (3+).

**Dev Notes:**
- Объединение L-1+L-2+L-3 в одну задачу — все три тривиальные, делаются за час.

---

## Order of Implementation

```
Level 0 (фундамент):
  32-0 (полное логирование)              ← независима, разблокирует 32-2a

Level 1 (CRITICAL — параллельно):
  32-1 (контекстное окно [1m])           ← независима
  32-2b (поиск задачи по hash)           ← независима
  32-2a (анализ stash, HIGH placeholder) ← BLOCKED, см. gating ниже

Level 2 (HIGH — параллельно):
  32-3 (фильтр LEARNING петли)           ← независима
  32-4 (scanner buffer)                  ← независима

Level 3 (MEDIUM — параллельно):
  32-5 (auto-distill retry, MEDIUM)
  32-6 (needs-formatting dedup)
  32-7 (findings idempotent)
  32-8 (parser skip headers)
  32-9 (smoke_test preflight)

Level 4 (LOW):
  32-10 (doc sync + hygiene)             ← зависит от 32-1
```

**Рекомендуемый порядок:** 32-0 → production smoke-test (release event) → 32-2a (анализ результатов 32-0). Параллельно идут 32-1, 32-2b, 32-3, 32-4. После них 32-5..32-9. В конце 32-10.

<!-- Правка 5 (v2.1) — явное gating-условие для Story 32-2a -->
### Gating-условие для Story 32-2a (release event, не story)

Зависимость 32-2a от «production smoke-test» — это **release event**, а не story. План должен явно указать момент когда задача может стартовать. **32-2a НЕ начинать пока ВСЕ ТРИ условия выполнены:**

1. **32-0 merged в `main`** (commit landed на основной ветке, не draft PR).
2. **Новый production smoke-test пробежал ≥1 раз** с обновлёнными логами (после деплоя 32-0 в production runner).
3. **Stderr-классификация stash failures задокументирована** — хотя бы 3 типа причин из `ralph-stderr.log` следующего smoke-run'а проанализированы и записаны в `docs/analysis/2026-XX-XX-stash-failures.md` (имя файла с датой smoke-run'а). Альтернативный исход: явно зафиксировано «stash failures отсутствуют после 32-0» → задача закрывается без code change.

**Кто и когда деплоит:** team-lead инициирует деплой 32-0 после её merge'а; production smoke-test запускается на codeLearnPlatform (стандартный smoke-проект). Затем team-lead собирает stderr-снимки и обновляет `docs/analysis/...` файл.

**Blocker tag:** задача 32-2a помечена в sprint-tracking как `BLOCKED-UNTIL-32-0-DEPLOYED-AND-SMOKE-TEST-RUN` — sprint planning пропускает её до снятия блокера.

---

## Acceptance: closing bug list

| Bug | Severity | Closed by | Verification |
|-----|----------|-----------|--------------|
| C-1 (контекстное окно `[1m]`) | CRITICAL | Story 32-1 | grep `context_window=200000` для opus-4-7[1m] = 0 |
| C-2 stash | HIGH placeholder (escalate post-analysis) | Story 32-0 + 32-2a | grep `git stash: push: exit status 1` = 0 (после анализа stderr) <!-- Правка 7 (v2.1) --> |
| C-2 task-not-found | CRITICAL | Story 32-2b | grep `task not found in file` = 0 |
| H-1 (scanner overflow) | HIGH | Story 32-4 | grep `bufio.Scanner: token too long` = 0 |
| H-2 (auto-distill fail) | MEDIUM | Story 32-5 | grep `auto-distill at run start failed` = 0 <!-- Правка 7 (v2.1): HIGH → MEDIUM --> |
| H-3 (LEARNING петля) | HIGH | Story 32-3 | ≤2 упоминания `extract-insights` в LEARNINGS |
| M-1 (needs-formatting spam) | MEDIUM | Story 32-6 | unique-entries × 1 WARN max между distill events |
| M-2 (findings file race) | MEDIUM | Story 32-7 | `failed to remove invalid findings: cannot find` = 0 |
| M-3 (parser headers) | MEDIUM | Story 32-8 | `(entry: : )` empty entries = 0 после distill |
| M-4 (smoke_test empty) | MEDIUM | Story 32-9 | smoke_test verdict=agree без findings = 0 |
| L-1 (doc drift 200K) | LOW | Story 32-10 | grep `200000` в context-window-observability.md = 0 outside historic |
| L-2 (`source=default 0%`) | LOW | Story 32-10 | `fill_pct=0.0% source=default` = 0 в INFO logs |
| L-3 (empty commits) | LOW | Story 32-10 | `files=0` логируется на WARN с reason |

---

## Production Smoke-Test Forensic Summary

**Run window:** 2026-04-27T15:50:54Z → 2026-04-27T17:42:10Z (1ч51мин)
**Outcome:** clean exit `status=ok`, 5/8 волн, 12 фиксаций, 7 уникальных задач
**Эпик 31 verdict:** SUCCESS (валидирован в продакшене)

**Эпик 32 находки v2.1 (после второго ревью):**
- 1 фундаментальная задача (32-0 — полное логирование)
- 2 CRITICAL (32-1, 32-2b)
- 1 HIGH placeholder (32-2a — escalate post-analysis после stderr-классификации) <!-- Правка 7 (v2.1) -->
- 2 HIGH (32-3, 32-4)
- 5 MEDIUM (32-5, 32-6, 32-7, 32-8, 32-9) <!-- Правка 7 (v2.1): 32-5 HIGH → MEDIUM -->
- 1 объединённая LOW (32-10)
- **3 OUT-OF-SCOPE → backlog** (`last-tick.txt`, low-effort cap, auto-commit progress)

**Самое неприятное:** task:067935 (jwt) застрял на 13 сессиях / 30 минут пока Эпик 31 не сработал — но root cause был не в Эпике 31, а в Эпике 29 (stash failed → ENV_SETUP loop) + петля LEARNINGS-промптинга через primacy-zone (39 повторов `extract-insights`). Эпик 31 сработал как **last-resort backstop**, но без Эпика 32 каждая jose-style task будет жечь 30 минут вместо 5.

**Метрика successful run БЕЗ Эпика 32:**
- 39 повторов LEARNING-петли через primacy-zone (~$2 wasted на дубликаты)
- 14 wasted ENV_SETUP fallback recoveries (stash + insert fails)
- 193 needs-formatting WARN'а (шум в логах)
- ~98% execute-сессий потенциально подвержены ложному block-clean ревью через C-1

**Метрика после закрытия Эпика 32 (ожидаемая):**
- ≤2 повторов LEARNING-петли per task
- 0 ENV_SETUP infinite-loop incidents
- ≤30 unique WARN'ов per 2-час запуск
- 100% execute-сессий правильное контекстное окно
- **Главное:** все будущие смок-тесты дадут точные тексты ошибок от внешних команд → диагностика Эпика 31 получит реальные данные → меньше попыток на задачу

---

## Out of Scope (backlog)

- **L-2 v1 — `last-tick.txt` пропадает** — внешний monitoring sidecar, не код ралфа.
- **M-3 v1 — Low-effort session counter cap** — 2 случая, нет признаков infinite loop. Возвращаем в backlog для следующего эпика наблюдаемости.
- **M-4 v1 — Auto-commit pending worktree changes when "progress detected"** — отдельная задача после стабилизации stash (зависит от 32-2a выводов).
- **JWT/JOSE specific patterns** — task:067935 экспонировала ряд testing patterns (HS256 cross-token rejection, jose ESM peer-dep), но они доменные, не runner. Распакуются на distill.
- **Reviewer model selection rationale** — sonnet-4-6 выдал finding "use jose, not node:crypto" — implementation-detail-AC vs public-API-AC nuance. Может стать отдельным retro-research для Эпика 27 расширения.
- **`migrating pre-v3.2 state` повторяется** (lines 18, 82) — для одного task, idempotent, не вредно. Возможно tier-2 cleanup.
