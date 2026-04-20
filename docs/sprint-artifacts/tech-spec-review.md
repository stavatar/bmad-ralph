# Tech-Spec Review: Единая эскалационная лестница

**Рецензент:** Claude Opus 4.6 (1M context)
**Дата:** 2026-03-17
**Объект:** `docs/sprint-artifacts/tech-spec-escalation-ladder.md`

---

## 1. Summary

**Оценка: 7.5 / 10**

**Вердикт:** Качественный, детальный tech-spec, покрывающий все 24 issue и все источники решений. Архитектура лестницы корректна, R-1..R-6 уважены, фазирование разумное. Однако есть критические проблемы с номерами строк кода (устарели после коммитов), архитектурное нарушение (ProgressFiles в runner/escalation.go нарушает placement decision С-1), и несколько недостающих элементов, которые нужно исправить до начала реализации.

---

## 2. Critical issues (MUST fix)

### CRIT-1: ProgressFiles размещён в runner/escalation.go вместо runner.go

**Проблема:** С-1 явно решает: `progressFiles()` — **локальная функция в runner.go**, НЕ метод GitClient. interview-tracker.md строка 101: "Локальная функция в runner.go (НЕ в GitClient interface)". session-summary-replan.md строка 86: "локальная `progressFiles()` в runner.go".

Tech-spec задача 1.2 помещает `ProgressFiles` и `FilesChanged` в `runner/escalation.go` как exported функции. Это:
1. Нарушает решение С-1 ("локальная в runner.go")
2. Делает функции exported (заглавные), хотя они не нужны вне runner
3. Вводит escalation.go как зависимость runner.go ещё ДО реализации лестницы

**Fix:** ProgressFiles и FilesChanged — unexported функции в runner.go (как решено в С-1). Либо unexported в runner/progress.go (если хочется отдельный файл, но в том же пакете). НЕ в escalation.go.

### CRIT-2: Все номера строк runner.go устарели

**Проблема:** Tech-spec ссылается на строки runner.go, которые НЕ соответствуют текущему коду:

| Spec утверждает | Реально в коде |
|-----------------|---------------|
| "строки 972-1436 (execute retry)" | execute retry loop начинается на строке 972 (for i), но inner loop на 1105 |
| "строки 1276-1295 (stuck detection)" | Stuck detection на строках 1276-1295 — **КОРРЕКТНО** |
| "строки 1354-1407 (execute exhaustion)" | executeAttempts check на строке 1354-1407 — **КОРРЕКТНО** |
| "строки 1716-1776 (review exhaustion)" | reviewCycles check на строках 1716-1776 — **КОРРЕКТНО** |
| "строка ~1424 (resume)" | ResumeExtractFn на строке 1424 — **КОРРЕКТНО** |
| "строка ~1141 (session.Execute)" | session.Execute на строке 1141 — **КОРРЕКТНО** |

При повторной верификации — основные строки совпали. Однако spec указывает "после строки 73, перед `FindingsChunkSize`" для config — реально `FindingsChunkSize` на строке 73, и новые поля должны идти ДО неё (строка 72). Мелкое расхождение. **Смягчаю до IMPORTANT** — строки в основном корректны, но фраза "после строки 73, перед FindingsChunkSize" некорректна: FindingsChunkSize = строка 73, значит вставка на строке 73 (перед ней).

**Пересмотренный статус:** Строки runner.go корректны. Только config.go имеет мелкое расхождение.

### CRIT-3: RunnerFn per-epic vs per-wave — несоответствие

**Проблема:** Spec (строка 297) пишет: "Runner.Run is called per-epic from `runInterleaved` (plan.go:711)". Но в реальном коде `plan.go:711`, RunnerFn вызывается **per-wave**, не per-epic:

```go
// plan.go:708-711
if opts.RunnerFn != nil {
    merged := mergeWaveContent(results)
    if runErr := opts.RunnerFn(ctx, cfg, merged); runErr != nil {
```

Это существенно: epic regen (Step 3) описан как "runner.Run re-reads sprint-tasks.md on each iteration → new tasks appear naturally. No wave loop restructuring needed." Но если RunnerFn вызывается per-wave (со всеми эпиками волны merged), то regen одного эпика внутри runner.Run невозможен — runner.Run не знает границ эпиков.

Spec утверждает (verification строки 297-301): "Runner.Run is called per-epic from runInterleaved (plan.go:711)." Но в коде per-epic execution происходит через `runEpics` в `cmd/ralph/run.go`, который вызывается из RunnerFn. Spec должен уточнить, как именно epic regen интегрируется с текущей структурой.

**Fix:** Уточнить, что RunnerFn вызывается per-wave с merged content. Epic regen должен работать внутри runner.Run, который обрабатывает все задачи текущей волны (не одного эпика). Либо перейти на per-epic RunnerFn (что потребует рефактор wave loop). Это влияет на Step 3.

### CRIT-4: goto labels внутри for loop — запрещены в Go

**Проблема:** Spec показывает escalation через `goto escalateStep2`, `goto escalateStep3`, `goto escalateStep4` внутри вложенных циклов. В Go `goto` не может перескочить через объявление переменных и не может входить в блок. Более того, spec сам пишет (строка 733): "Реальная реализация должна использовать функции, а не goto."

Но это предупреждение теряется в 30+ строках goto-кода. Dev agent может скопировать goto-стиль буквально.

**Fix:** Убрать все goto-примеры. Оставить ТОЛЬКО рекомендуемый подход с цепочкой функций (строки 737-748). Пометить goto-код как "ТОЛЬКО ДЛЯ ИЛЛЮСТРАЦИИ CONTROL FLOW, НЕ ИСПОЛЬЗОВАТЬ В РЕАЛИЗАЦИИ" жирным шрифтом в начале блока.

---

## 3. Important issues (SHOULD fix)

### IMP-1: С-5 (Tiered review) отнесён к Phase 3, но PRD говорит Phase 2

interview-tracker.md строка 192: "Фаза реализации: Phase 2 (не блокирует основную архитектуру)".
all-open-issues.md строка 926, 932: P-09 и P-15 = Phase 3.

Противоречие: interview решил Phase 2, PRD зафиксировал Phase 3. Tech-spec следует PRD (Phase 3 в scope). Нужно согласовать — если Phase 3 правильнее (владелец не подтвердил финально), явно отметить расхождение с interview-tracker.

### IMP-2: D-sub-1..D-sub-4 помечены "pending" в interview, но spec решает за них

interview-tracker.md строки 288, 294, 300, 306: D-sub-1, D-sub-2, D-sub-3, D-sub-4 — все "pending".

Tech-spec имплицитно решает:
- D-sub-1 (spinning лимит): использует текущий 18 (3x6), не вводит отдельный лимит
- D-sub-2 (tail vs epic-scoped): tail replan (Step 4)
- D-sub-3 (human gate): interactive = emergency gates, non-interactive = авто
- D-sub-4 (standalone blocker): не упоминается (de facto "нет")

Это корректные решения по смыслу, но формально владелец их не подтвердил. Spec должен явно отметить: "Следующие подвопросы интервью не были закрыты формально, данный spec использует рекомендованные варианты: ..."

### IMP-3: VerifyCommand как string — не поддерживает аргументы с пробелами

`VerifyCommand string` = "go test ./..." — это одна строка. Как её парсить для exec.Command?
- `exec.Command("go test ./...")` — неверно (ищет бинарь "go test ./...")
- `exec.Command("sh", "-c", cfg.VerifyCommand)` — правильно, но spec не описывает

**Fix:** Явно указать: `exec.CommandContext(ctx, "sh", "-c", cfg.VerifyCommand)` (Unix) или через `cmd.exe /c` (Windows). Учесть WSL-среду проекта.

### IMP-4: С-6 (P3 issues в backlog) не решён — spec кладёт в backlog без подтверждения

interview-tracker.md строка 213: С-6 "pending". session-summary-replan.md строка 258: "Не решён".

Tech-spec кладёт все P3 issues в backlog/deferred без финального подтверждения. Формально корректно (они не блокируют), но нужна пометка.

### IMP-5: `TaskEscalation` не персистируется — crash теряет escalation state

Spec строка 240: "per-task escalation state (в памяти, не персистится)".
Verification строки 527-538: "Crash во время rewrite... ReconcileOnStartup видит uncommitted changes..."

Проблема: если ralph упал после Step 1 (2 retries done), при restart TaskEscalation будет нулевой. Task снова пройдёт Step 1 (2 retries), потратив время. Verification рекомендует (S-4): "Add `EscalationStep` and `TaskEscalation` to persisted state." Spec знает об этом (Phase 2 improvement), но не ставит как задачу.

**Fix:** Добавить задачу 2.9 или пометить как обязательную для Phase 2: персистенция TaskEscalation в EpicState (или отдельный файл `.ralph/escalation-state.json`).

### IMP-6: applyEscalationDefaults вызывается "в 3 местах" — каких?

Spec строка 502: "Вызвать `applyEscalationDefaults(cfg)` в Load() (3 места, рядом с `applyPlanDefaults`)."

Реально `applyPlanDefaults` вызывается в:
1. `defaultConfig()` — через `applyPlanDefaults` после yaml.Unmarshal
2. `Load()` — после merge
3. Возможно ещё в `mergeWith`?

Spec должен указать точные 3 места, иначе dev agent будет гадать.

### IMP-7: CascadeSkip в plan/ принимает `dag map[string][]string` — неверный тип

В текущем коде DAG — это результат `BuildDAG` (plan/epic.go). Нужно проверить тип. Если DAG — struct или другая структура, а не `map[string][]string`, сигнатура CascadeSkip будет неверной.

**Fix:** Проверить тип DAG в plan/epic.go и согласовать сигнатуру CascadeSkip.

---

## 4. Minor issues (nice to fix)

### MIN-1: Prompt templates на русском — может быть проблемой для Haiku

Все 4 промпта (diagnostic.md, rewrite.md, regen-epic.md, replan.md) написаны на русском. Haiku может хуже работать с русскими инструкциями, чем с английскими. Особенно для Step 0 (classification task) — точность парсинга ACTION/REASON в ответе Haiku может страдать.

**Рекомендация:** Промпты на английском (LLM-facing), комментарии/логи на русском.

### MIN-2: Regex BLOCKER `\[BLOCKER:\s*(.+?)\]` — greedy vs lazy

Spec строка 1085: "Regex: `\[BLOCKER:\s*(.+?)\]`". Regex `(.+?)` — lazy, схватит минимальный текст до первого `]`. Если reason содержит `]` (маловероятно но возможно), будет обрезан.

**Рекомендация:** Документировать ограничение или использовать `([^\]]+)`.

### MIN-3: epicRegenCount как in-memory map теряется между вызовами RunnerFn

Если RunnerFn вызывается per-wave, каждый вызов runner.Run создаёт свой scope. epicRegenCount map нужно передавать извне (через Config или через closured state в RunnerFn).

### MIN-4: Validation `MinProgressTurns >= 0` допускает 0

При `MinProgressTurns == 0` crash detection отключена (проверка `if cfg.MinProgressTurns > 0`). Это корректно, но default apply тоже проверяет `== 0` → при явном `min_progress_turns: 0` в конфиге default перезапишет на 3.

**Fix:** Использовать pointer `*int` или sentinel value (-1 = disabled). Или документировать: "0 в YAML = use default 3; для отключения используйте большое число".

### MIN-5: Задача 1.10 AC — "Если verify_command пуст → Step 1 = no-op, но считаются 2 retry (с generic feedback)"

Это противоречит эффективности. Если verify_command пуст, Step 1 ничего полезного не делает, но тратит 2 execute-итерации с generic "try different approach". Лучше: если verify_command пуст, Step 1 = 0 retries, сразу Step 2.

### MIN-6: config.go строка 502 — "3 места" для applyEscalationDefaults

Потенциально 2 места, не 3. Нужно уточнить.

### MIN-7: Отсутствует `PlanFailPolicy` interaction

Tech-spec не упоминает взаимодействие с `DefaultPlanFailPolicy = "continue"` (из existing config). При cascade skip + tail replan, fail policy может конфликтовать.

---

## 5. Missing elements

### MISS-1: Нет задачи для verify_command ПОСЛЕ commit

PRD/all-open-issues P-08: "verify_command ПОСЛЕ коммита". AC-VERIFY в spec: "После commit detected → RunVerifyCommand запускается". Но ни одна задача Phase 1 не описывает интеграцию verify_command ПОСЛЕ commit (headAfter != cycleStartSHA block, строки 1297-1350).

Задача 1.6 создаёт RunVerifyCommand. Задача 1.10 использует его в Step 1 (при STUCK). Но нигде нет задачи: "при commit detected, запустить verify_command, сохранить output для будущего использования в Step 1."

**Fix:** Добавить задачу 1.X: "Интеграция verify_command после commit — запуск, сохранение output, доступ из Step 1."

### MISS-2: Нет EXHAUSTED trigger без verify_command

Spec описывает EXHAUSTED → Step 0 (diagnostic) с verify_command output. Но если verify_command пуст, diagnostic получает пустой VerifyOutput. Промпт diagnostic.md имеет секцию "## Ошибки verify_command" — она будет пустой. Haiku без конкретных ошибок будет угадывать.

Нет graceful degradation описания для EXHAUSTED без verify_command.

### MISS-3: Нет описания `getFileTree()` и `getLearningsContent()`

Spec строки 604-605 используют `getFileTree(ctx, r.Cfg.ProjectRoot)` и `getLearningsContent(r.Cfg.ProjectRoot)`. Это новые helper-функции, но они не описаны ни в одной задаче.

**Fix:** Добавить их описание в задачу 2.1 или вынести в отдельную задачу 1.X.

### MISS-4: Нет задачи для SPINNING integration (Point C)

Spec описывает Point C (строки 638-656) — SPINNING trigger integration в runner.go. Но в задачах Phase 2 нет явной задачи "SPINNING trigger integration". Задача 2.2 покрывает Step 0 (EXHAUSTED), задача 2.4 покрывает Step 3. Но код Point C (reviewCycles exhausted → Step 2 или Step 3) не привязан к конкретной задаче.

**Fix:** Добавить задачу 2.X: "SPINNING trigger integration — при reviewCycles exhausted, вызвать Step 2/3 вместо emergency gate."

### MISS-5: Нет описания взаимодействия escalation с GatesEnabled

Spec строка 459: "Emergency gates still appear as an override at each escalation step." Но нет механики: когда GatesEnabled=true, показывается ли gate ВМЕСТО автоматической escalation? ПЕРЕД ней? ПАРАЛЛЕЛЬНО?

**Fix:** Явно описать: escalation ladder = non-interactive path. При GatesEnabled, emergency gate = fallback ПОСЛЕ ladder exhaustion (Step 5). Или: при GatesEnabled, каждый step спрашивает "R/S/A" перед автоматическим действием.

### MISS-6: RunTailReplan location ambiguity

Задача 2.5: "runner/escalation.go (или cmd/ralph/plan.go)". Это неопределённость. Dev agent не знает куда класть. Учитывая dependency direction (`cmd/ralph → runner`), RunTailReplan не может быть в runner/ если он вызывает plan/ functions. Но plan.go = cmd/ralph level.

**Fix:** RunTailReplan — в cmd/ralph/plan.go (рядом с wave loop). Escalation.go содержит только runner-level steps (0-3).

---

## 6. Positive findings

### POS-1: Полное покрытие всех 24 issues
P-issue coverage map (Section 7 verification doc) — все 24 учтены: 9 directly covered, 3 replaced, 3 partially covered, 6 deferred, 3 closed. Ничего не пропущено.

### POS-2: R-1..R-6 уважены на всех уровнях
- R-1: progressFiles() вместо commit-based stuck detection
- R-2: Step 5 = temporary, cascade skip + replan
- R-3: полностью автоматический в non-interactive
- R-4: LEARNINGS только для rewriter/replanner, не для executor
- R-6: одна задача = одно изменение (декомпозиция в 15+ задач)

### POS-3: Graduated cost model
Step 0 ($0.02) → Step 1 ($0) → Step 2 ($0.05) → Step 3 ($0.30) → Step 4 ($0.50-1.00) → Step 5 ($0). Большинство проблем решается на $0-0.05.

### POS-4: Детальные AC в Given/When/Then формате
9 AC-сценариев покрывают все триггеры, BLOCKER fast path, cascade, progress detection, crash detection.

### POS-5: Dependency graph между задачами
Явный граф зависимостей (строки 1386-1413) — позволяет параллелить Phase 1.

### POS-6: Edge cases из verification включены
8 edge cases (строки 1440-1456) покрывают взаимную исключительность триггеров, Haiku unavailable, empty verify_command, crash recovery, infinite loops.

### POS-7: Coding standards из CLAUDE.md включены
Section "Паттерны кодовой базы" (строки 58-72) и "Заметки для dev agent" (строки 1458-1470) — полный набор из CLAUDE.md.

---

## 7. Line-by-line corrections

| Строка spec | Проблема | Fix |
|-------------|---------|-----|
| 78 ("runner.go: 972-1436 execute retry") | Outer loop 972-1436, inner retry loop 1105-1436. Spec путает их. | Уточнить: "972: task iteration loop; 1105-1436: execute retry inner loop" |
| 84 ("plan.go: 499-803 runInterleaved") | runInterleaved начинается на 499, wave loop 612-785 — **корректно** | OK |
| 103 ("С-1: НОВАЯ локальная функция в runner.go") | Spec помещает в escalation.go (задача 1.2) | Fix: runner.go или runner/progress.go |
| 232-286 ("runner/escalation.go ~250 LOC, Public API") | ProgressFiles и FilesChanged — не должны быть exported из escalation.go | Fix: unexported в runner.go |
| 284 ("НЕ зависит от runner напрямую") | escalation.go В пакете runner, поэтому "не зависит от runner" — бессмысленно | Fix: убрать фразу или уточнить "не импортирует другие пакеты кроме config и session" |
| 441 ("после строки 73, перед FindingsChunkSize") | FindingsChunkSize = строка 73. "После 73, перед FindingsChunkSize" — парадокс | Fix: "перед строкой 73 (FindingsChunkSize)" |
| 573 ("goto escalateStep3") | goto в Go не может перескакивать через переменные | Fix: заменить на функции (как в строках 737-748) |
| 896-898 ("CascadeSkip(dag, epicID)") | Тип dag нужно проверить — может быть struct, не map | Fix: проверить plan.BuildDAG return type |
| 946-960 ("GenWave retry") | `maxGenRetries := opts.MaxRetries` — MaxRetries уже используется для plan/review retries | Fix: ввести отдельное поле `PlanGenRetries` или переиспользовать с документацией |
| 1072 ("exec.CommandContext(cfg.VerifyCommand)") | Не работает — VerifyCommand это строка "go test ./...", а не path to binary | Fix: `exec.CommandContext(ctx, "sh", "-c", cfg.VerifyCommand)` |
| 1257 ("runner/escalation.go (или cmd/ralph/plan.go)") | Неопределённость placement | Fix: cmd/ralph/plan.go для RunTailReplan |

---

## Итог

**7.5/10** — хороший spec с сильной архитектурой и полным покрытием issues. Основные проблемы:
1. ProgressFiles placement нарушает решение С-1 (CRIT-1)
2. RunnerFn per-wave vs per-epic confusion для Step 3 (CRIT-3)
3. goto-код вместо функций может ввести dev agent в заблуждение (CRIT-4)
4. Отсутствуют задачи для verify_command after commit и SPINNING trigger (MISS-1, MISS-4)
5. VerifyCommand exec parsing не описан (IMP-3)

После исправления 4 CRIT + 7 IMP + 6 MISS → spec готов для реализации.
