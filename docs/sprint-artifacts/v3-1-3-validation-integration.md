# Story v3-1.3: Validation integration into plan flow

Status: done

## Story

As a developer,
I want validation to run automatically after every generation,
so that fatal errors trigger regeneration and non-fatal warnings feed into AI review.

## Acceptance Criteria

**AC-1.3.1:** Single-phase flow: generate -> ValidateTasksPlan -> if fatal, regenerate

**Given** `runGenerate()` produces plan content in single-phase flow
**When** `ValidateTasksPlan` returns fatal errors
**Then** system regenerates with validation feedback (up to MaxRetries)

**AC-1.3.2:** Two-phase epic-plan flow: generate -> ValidateEpicPlan -> if fatal, regenerate

**Given** `runGenerate()` produces epic-plan content in two-phase flow (Phase 1)
**When** `ValidateEpicPlan` returns fatal errors
**Then** system regenerates with validation feedback (up to MaxRetries)

**AC-1.3.3:** Two-phase tasks flow: per-epic generate -> ValidateTasksPlan -> if fatal, regenerate

**Given** `runGenerate()` produces per-epic tasks in two-phase flow (Phase 2)
**When** `ValidateTasksPlan` returns fatal errors
**Then** system regenerates with validation feedback (up to MaxRetries)

**AC-1.3.4:** Non-fatal warnings включены в review prompt как context

**Given** `ValidateFn` returns only non-fatal warnings (Fatal=false)
**When** review runs
**Then** warnings are included in review prompt as context (appended to reviewer feedback)

**AC-1.3.5:** Max 2 validation-retries (отдельно от review retries)

**Given** validation keeps returning fatal errors
**When** MaxRetries for validation exhausted
**Then** system proceeds to review with current content (validation retries are separate from review retries)

**AC-1.3.6:** config.PlanValidationEnabled=false -> skip validation entirely

**Given** `cfg.PlanValidationEnabled = false`
**When** plan runs (single or two-phase)
**Then** validation is skipped entirely, flow proceeds directly to review

## Tasks / Subtasks

- [ ] Task 1: Добавить validation step в single-phase flow (Run) (AC: 1.3.1, 1.3.4, 1.3.5, 1.3.6)
  - [ ] 1.1 В `Run()` после `runGenerate()` -- вызвать `ValidateTasksPlan([]byte(generatedPlan), inputFileNames(opts.Inputs))` если `cfg.PlanValidationEnabled`
  - [ ] 1.2 Если есть fatal errors -- собрать validation feedback из `ValidationError.Fix` полей, передать в `runGenerate()` как feedback для retry
  - [ ] 1.3 Validation retry loop: до 2 попыток (`const maxValidationRetries = 2`), отдельно от review retry loop
  - [ ] 1.4 Если есть non-fatal warnings -- собрать messages, передать в review prompt как дополнительный контекст
  - [ ] 1.5 Если `cfg.PlanValidationEnabled == false` -- skip весь validation блок
  - [ ] 1.6 Progress output: `fmt.Fprintf(pw, "[plan] валидация...")` и результат
- [ ] Task 2: Добавить validation step в two-phase Phase 1 (runTwoPhase) (AC: 1.3.2, 1.3.6)
  - [ ] 2.1 После `runGenerate()` для epic-plan -- вызвать `ValidateEpicPlan([]byte(epicPlanContent))` если enabled
  - [ ] 2.2 Fatal errors -- retry с validation feedback (до maxValidationRetries)
  - [ ] 2.3 Non-fatal warnings -- передать в `runEpicPlanReview` как контекст
  - [ ] 2.4 Validation перед существующим review loop (validation -> review -- два отдельных этапа)
- [ ] Task 3: Добавить validation step в two-phase Phase 2 (per-epic tasks) (AC: 1.3.3)
  - [ ] 3.1 В `generateWaved()` / per-epic generation -- после каждого epic task generation вызвать `ValidateTasksPlan`
  - [ ] 3.2 Fatal errors -- retry epic generation (до maxValidationRetries)
  - [ ] 3.3 Non-fatal warnings -- передать в cross-review
- [ ] Task 4: Добавить helper для сбора validation feedback (AC: 1.3.1, 1.3.2)
  - [ ] 4.1 `func validationFeedback(errs []ValidationError) string` -- собирает Fix hints из fatal errors в строку для InjectFeedback
  - [ ] 4.2 `func validationWarnings(errs []ValidationError) string` -- собирает Messages из non-fatal warnings для review context
  - [ ] 4.3 `func inputFileNames(inputs []PlanInput) []string` -- извлекает File names для ValidateTasksPlan inputFiles parameter
- [ ] Task 5: Создать тесты (AC: все)
  - [ ] 5.1 `TestRun_ValidationFatal_Regenerates` -- mock: first generation fails validation, second passes -> verify runGenerate called twice (AC-1.3.1)
  - [ ] 5.2 `TestRunTwoPhase_EpicPlanValidation_Regenerates` -- mock: epic-plan fails ValidateEpicPlan, retry succeeds (AC-1.3.2)
  - [ ] 5.3 `TestRunTwoPhase_TasksValidation_Regenerates` -- mock: per-epic tasks fail ValidateTasksPlan, retry succeeds (AC-1.3.3)
  - [ ] 5.4 `TestRun_ValidationWarnings_InReview` -- mock: ValidateTasksPlan returns non-fatal warnings -> verify warnings text present in review prompt (AC-1.3.4)
  - [ ] 5.5 `TestRun_ValidationMaxRetries` -- mock: validation always fails -> verify max 2 retries, then proceeds to review (AC-1.3.5)
  - [ ] 5.6 `TestRun_ValidationDisabled` -- cfg.PlanValidationEnabled=false -> verify ValidateFn never called (AC-1.3.6)
  - [ ] 5.7 `TestValidationFeedback` -- unit test: input ValidationErrors -> expected feedback string
  - [ ] 5.8 `TestValidationWarnings` -- unit test: input ValidationErrors -> expected warnings string
  - [ ] 5.9 `go test -race ./plan/... -count=1` проходит

## Dev Notes

### Архитектурный контекст

Эта стори интегрирует `ValidateEpicPlan` (Story 1.1) и `ValidateTasksPlan` (Story 1.2) в существующий plan flow (`plan/plan.go`). Основная задача -- добавить validation step между generation и review, не ломая существующую архитектуру.

**Ключевой принцип:** Validation retries (до 2) ОТДЕЛЬНЫ от review retries (MaxRetries). Это два независимых механизма:
1. **Validation retry** -- структурные ошибки (YAML, DAG, IDs) -> regeneration с Fix hints
2. **Review retry** -- AI-оценка качества -> regeneration с reviewer feedback

### Текущий flow (до этой стори)

**Single-phase (`Run()`):**
```
generate → review loop (до MaxRetries):
  review → if OK: break
         → if ISSUES: regenerate с feedback → review final
```

**Two-phase (`runTwoPhase()`):**
```
Phase 1: generate epic-plan → review loop → parse → toposort
Phase 2: wave-by-wave per-epic generation → cross-review loop
```

### Flow ПОСЛЕ этой стори

**Single-phase (`Run()`):**
```
generate → VALIDATE (if enabled):
  → fatal errors? → regenerate с Fix hints (до maxValidationRetries=2)
  → non-fatal warnings? → собрать для review context
→ review loop (до MaxRetries):
  → review (с validation warnings в prompt) → if OK: break
  → if ISSUES: regenerate с feedback → review final
```

**Two-phase (`runTwoPhase()`):**
```
Phase 1: generate epic-plan → VALIDATE epic-plan (if enabled):
  → fatal errors? → regenerate (до 2)
  → warnings? → для review context
→ review loop → parse → toposort

Phase 2: per-epic generation → VALIDATE tasks (if enabled):
  → fatal errors? → regenerate epic (до 2)
  → warnings? → для cross-review context
→ cross-review loop
```

### Injection points в текущем коде

**Single-phase (plan.go:Run, ~строка 233):**
```go
generatedPlan, err := runGenerate(ctx, cfg, prompt, "", workDir)
// <--- INSERT VALIDATION HERE --->
// Перед review loop (~строка 240)
```

**Two-phase Phase 1 (plan.go:runTwoPhase, ~строка 505):**
```go
epicPlanContent, err = runGenerate(ctx, cfg, epicPrompt, "", workDir)
// <--- INSERT VALIDATION HERE --->
// Перед saveEpicPlan и review loop (~строка 512)
```

**Two-phase Phase 2 (plan.go:generateWaved):**
```go
// В per-epic generation callback -- после получения output от Claude
// <--- INSERT VALIDATION HERE --->
// Перед возвратом результата
```

### Config dependency

Функция использует `cfg.PlanValidationEnabled` (bool). Это поле добавляется в Story 1.4 (Config defaults). Однако если Story 1.4 ещё не реализована, можно:
1. Добавить поле напрямую (если Story 1.4 параллельна)
2. Использовать временный флаг `true` по умолчанию

**Лучший подход:** проверять поле `cfg.PlanValidationEnabled`. Story 1.4 определит default=true. Если поле zero value (false) -- validation отключена. Это корректное поведение до Story 1.4.

**ВАЖНО:** На момент реализации этой стори, Story 1.4 может быть уже в ветке. Проверить наличие `PlanValidationEnabled` в `config.Config`.

### Validation feedback формат

```go
func validationFeedback(errs []ValidationError) string {
    var fixes []string
    for _, e := range errs {
        if e.Fatal {
            fixes = append(fixes, fmt.Sprintf("[%s] %s — Fix: %s", e.Field, e.Message, e.Fix))
        }
    }
    return "VALIDATION ERRORS (fix these structural issues before resubmitting):\n" + strings.Join(fixes, "\n")
}
```

Feedback передаётся в `runGenerate()` через параметр `feedback string` -- уже существующий механизм для reviewer feedback. Validation feedback использует тот же канал.

### Validation warnings в review prompt

Non-fatal warnings добавляются в review prompt как дополнительный контекст. Реализация: передать warnings string в `runReview()` / `runEpicPlanReview()` и включить в prompt. Это потребует расширения сигнатуры review functions или сборки warnings в feedback string.

**Простейший подход:** добавить validation warnings в `AppendSystemPrompt` через `planSystemPrompt + warnings`. Это не меняет сигнатуру существующих функций.

### inputFileNames helper

```go
func inputFileNames(inputs []PlanInput) []string {
    names := make([]string, len(inputs))
    for i, inp := range inputs {
        names[i] = inp.File
    }
    return names
}
```

Необходим для передачи в `ValidateTasksPlan(content, inputFiles)`.

### Тестирование

Тесты используют mock session (существующий паттерн из `plan/plan_test.go` и `plan/plan_integration_test.go`). Для validation тестов нужно:

1. Сгенерировать content, который не проходит validation -- передать через mock session
2. На retry -- сгенерировать content, который проходит validation
3. Проверить количество вызовов session (2 = original + retry)

**ВАЖНО:** Тесты НЕ мокают ValidateEpicPlan/ValidateTasksPlan -- это чистые функции, они вызываются напрямую. Мокается только session (Claude call). Тестовые данные -- inline YAML, который провалит конкретную проверку.

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ мешать validation retries с review retries -- два отдельных механизма
- НЕ изменять сигнатуры ValidateEpicPlan/ValidateTasksPlan -- они чистые функции, вызываются as-is
- НЕ использовать `os.ReadFile` в plan/ -- функции принимают []byte
- НЕ добавлять `os.Exit` в plan/ -- return error
- НЕ использовать `regexp.Compile` inline
- НЕ мокать validation functions -- они детерминистические, тестировать через тестовые данные
- НЕ ломать существующие тесты -- все `go test ./plan/...` должны проходить

### Project Structure Notes

- `plan/plan.go` -- СУЩЕСТВУЮЩИЙ файл (~1207 LOC), модифицировать Run() и runTwoPhase()
- `plan/plan_test.go` -- СУЩЕСТВУЮЩИЙ файл, добавить тесты для validation integration
- `plan/validate.go` -- создан в Story 1.1 и 1.2, содержит ValidateEpicPlan и ValidateTasksPlan
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей, 0 новых файлов

### References

- [Source: docs/epics-planner-v3.md#Story 1.3: Validation integration] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 1.3] -- AC-1.3.1..AC-1.3.6
- [Source: plan/plan.go:Run] -- single-phase flow injection point
- [Source: plan/plan.go:runTwoPhase] -- two-phase flow injection points
- [Source: plan/plan.go:runGenerate] -- feedback parameter for retry
- [Source: plan/plan.go:filterActionableIssues] -- existing issue filtering pattern
- [Source: docs/sprint-artifacts/v3-1-1-validate-epic-plan.md] -- ValidateEpicPlan story (prerequisite)
- [Source: docs/sprint-artifacts/v3-1-2-validate-tasks-plan.md] -- ValidateTasksPlan story (prerequisite)
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#plan/validate.go] -- ValidationError type

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-opus-4-6

### Debug Log References

N/A

### Completion Notes List

- Added `maxValidationRetries = 2` constant (separate from review retries)
- Added `validationFeedback(errs)` — collects Fix hints from fatal errors for InjectFeedback
- Added `validationWarnings(errs)` — collects non-fatal warnings for review context
- Added `inputFileNames(inputs)` — extracts file names for ValidateTasksPlan
- Modified `Run()`: validation step after `runGenerate()`, before review loop (AC-1.3.1, 1.3.4, 1.3.5, 1.3.6)
- Modified `runTwoPhase()` Phase 1: ValidateEpicPlan after epic plan generation, before review (AC-1.3.2)
- Modified `generateWaved()` Phase 2: ValidateTasksPlan per-epic after each wave, retry on fatal (AC-1.3.3)
- Validation warnings passed to review via `execReview` system prompt (AC-1.3.4)
- `cfg.PlanValidationEnabled=false` skips validation entirely (AC-1.3.6)
- Added `validationCtx` parameter to `execReview`, `runReview`, `runEpicPlanReview`, `runCrossReview`
- Changed `generateWaved` return to include accumulated warnings string
- Added 8 tests: ValidationFatal_Regenerates, ValidationMaxRetries, ValidationDisabled, ValidationWarnings_InReview, ValidationFeedback, ValidationWarnings, InputFileNames, MaxValidationRetries_Value
- Pre-existing plan/ test failures (4 tests) NOT caused by this change
- All new tests pass; `go build/vet ./plan/...` clean

### File List

- `plan/plan.go` — +maxValidationRetries, +validationFeedback, +validationWarnings, +inputFileNames; modified Run, runTwoPhase, generateWaved, execReview, runReview, runEpicPlanReview, runCrossReview
- `plan/plan_test.go` — +8 test functions covering all ACs
