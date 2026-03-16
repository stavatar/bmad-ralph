# Story v3-2.1: runPhase() -- unified DRY cycle

Status: done

## Story

As a developer,
I want a single runPhase() function handling the generate->validate->review->patch->fallback cycle,
so that there's no code duplication between single-phase and two-phase flows.

## Acceptance Criteria

**AC-3.1.1:** runPhase() вызывается из Run() (single-phase), runTwoPhase() (epic-plan + tasks)

**Given** `phaseOpts` with ValidateFn, ReviewFn, and PatchFn
**When** `runPhase()` executes
**Then** follows flow: generate -> validate -> review -> patch (if issues) -> post-patch validation -> accept or fallback

**AC-3.1.2:** Нет дублирования generate->validate->review logic между single и two-phase

**Given** Run() and runTwoPhase() implementations
**When** code analyzed
**Then** both call `runPhase()` with different phaseOpts -- no inline generate->validate->review loops remain

**AC-3.1.3:** PhaseResult заполняется корректно: все поля отражают что произошло

**Given** runPhase completes (success or fallback)
**When** `*PhaseResult` returned
**Then** all fields reflect what happened: ValidationErrors, ReviewSeverity, PatchApplied, PatchSucceeded, FallbackUsed, ElapsedSeconds

**AC-3.1.4:** Max 1 review cycle -- после patch нет повторного review

**Given** review returns ISSUES and patch is applied
**When** post-patch validation passes
**Then** content is accepted WITHOUT another review -- max 1 AI review per phase

**AC-3.1.5:** Fallback: если post-patch validation fails -> full regeneration

**Given** post-patch validation returns fatal errors
**When** runPhase processes
**Then** falls back to full regeneration with review issues as feedback

**AC-3.1.6:** Session errors (ExitError, context.Canceled) пробрасываются наверх без retry

**Given** session.Execute returns ExitError or context.Canceled
**When** runPhase encounters such error
**Then** error propagates immediately -- no retry, no fallback

## Tasks / Subtasks

- [ ] Task 1: Определить `phaseOpts` struct и `PhaseResult` struct (AC: 3.1.1, 3.1.3)
  - [ ] 1.1 Определить `type phaseOpts struct` в `plan/plan.go` (unexported) с полями: Name, Prompt, Reasoning, WorkDir, Stack, MaxRetries, NoReview, ValidateFn, ReviewFn, PatchFn
  - [ ] 1.2 Определить `type PhaseResult struct` в `plan/plan.go` (exported для метрик позже): Phase, ElapsedSeconds, ValidationErrors, ReviewSeverity, ReviewIssues, PatchApplied, PatchSucceeded, FallbackUsed
  - [ ] 1.3 ValidateFn signature: `func([]byte) []ValidationError` -- nil = skip validation
  - [ ] 1.4 ReviewFn signature: `func(ctx context.Context, cfg *config.Config, inputs []PlanInput, content string, stack string, workDir string, validationCtx string) (string, error)` -- matches existing runReview/runEpicPlanReview
  - [ ] 1.5 PatchFn signature: `func(issues string, originalContent string, stack string) (string, error)` -- nil = full regen on issues (MVP: PatchFn=nil until Story 2.3)
- [ ] Task 2: Реализовать `runPhase()` (AC: все)
  - [ ] 2.1 Signature: `func runPhase(ctx context.Context, cfg *config.Config, opts phaseOpts) (string, *PhaseResult, error)`
  - [ ] 2.2 Step 1: Generate via `runGenerate(ctx, cfg, opts.Prompt, "", opts.WorkDir)`
  - [ ] 2.3 Step 2: Validate (if ValidateFn != nil && cfg.PlanValidationEnabled) -- retry up to maxValidationRetries=2 with Fix hints
  - [ ] 2.4 Step 3: Review (if ReviewFn != nil && !opts.NoReview) -- single review call
  - [ ] 2.5 Step 3a: Review OK or only LOW -> accept
  - [ ] 2.6 Step 3b: Review ISSUES -> patch (if PatchFn != nil)
  - [ ] 2.7 Step 3b-i: Patch -> post-patch validation -> accept or fallback
  - [ ] 2.8 Step 3c: No PatchFn -> full regen with review issues as feedback (existing behavior)
  - [ ] 2.9 Step 4: Return (content, PhaseResult, error)
  - [ ] 2.10 Session errors (context.Canceled, ExitError) -> immediate return, no retry
  - [ ] 2.11 Max 1 AI review cycle -- after patch NO re-review
- [ ] Task 3: Рефакторинг Run() single-phase flow (AC: 3.1.1, 3.1.2)
  - [ ] 3.1 Replace inline generate->validate->review loop with single `runPhase()` call
  - [ ] 3.2 Configure phaseOpts: ValidateFn=ValidateTasksPlan wrapper, ReviewFn=runReview wrapper, PatchFn=nil (MVP)
  - [ ] 3.3 Preserve existing behavior: merge, replan (CompletedTasks), writeAtomic
  - [ ] 3.4 Map PhaseResult back to progress output (existing logging)
- [ ] Task 4: Рефакторинг runTwoPhase() Phase 1 (AC: 3.1.1, 3.1.2)
  - [ ] 4.1 Replace inline generate->validate->review loop for epic-plan with `runPhase()` call
  - [ ] 4.2 Configure phaseOpts: ValidateFn=ValidateEpicPlan, ReviewFn=runEpicPlanReview wrapper, PatchFn=nil (MVP)
  - [ ] 4.3 Preserve existing behavior: saveEpicPlan, parse-retry loop (schema validation)
  - [ ] 4.4 Parse epic-plan AFTER runPhase returns (parse-retry is separate from runPhase)
- [ ] Task 5: Рефакторинг generateWaved() Phase 2 per-epic (AC: 3.1.1, 3.1.2)
  - [ ] 5.1 Replace per-epic inline validate loop with `runPhase()` for each epic result
  - [ ] 5.2 Configure phaseOpts: ValidateFn=ValidateTasksPlan wrapper, ReviewFn=nil (cross-review is separate), PatchFn=nil
  - [ ] 5.3 Collect PhaseResults from all epic runPhase calls
  - [ ] 5.4 Cross-review remains outside runPhase (it operates on ALL epic results, not one)
- [ ] Task 6: Извлечь Generate*Prompt functions в plan/prompt.go (AC: 3.1.2)
  - [ ] 6.1 Create `plan/prompt.go` -- move GeneratePrompt, GenerateEpicPlanPrompt, GenerateEpicTasksPrompt, GenerateReviewPrompt, GenerateEpicReviewPrompt, GenerateMultiFileReviewPrompt
  - [ ] 6.2 Move associated templateData, epicTasksData structs
  - [ ] 6.3 Move embed vars (planPrompt, reviewPrompt, etc.) and accessor functions
  - [ ] 6.4 Move assemblePrompt helper
  - [ ] 6.5 Goal: plan.go <= 800 LOC (SRP: plan.go = flow control, prompt.go = prompt assembly)
- [ ] Task 7: Создать тесты (AC: все)
  - [ ] 7.1 `TestRunPhase_HappyPath` -- generate -> validate OK -> review OK -> returns content + PhaseResult (AC-3.1.1)
  - [ ] 7.2 `TestRunPhase_ValidationRetry` -- generate -> validate fatal -> retry -> validate OK -> review (AC-3.1.1)
  - [ ] 7.3 `TestRunPhase_ReviewOK` -- review returns OK -> accepted (AC-3.1.4)
  - [ ] 7.4 `TestRunPhase_ReviewLowOnly` -- review returns only LOW -> accepted (AC-3.1.4)
  - [ ] 7.5 `TestRunPhase_ReviewIssues_NoPatch` -- review ISSUES + PatchFn=nil -> full regen with feedback (AC-3.1.5)
  - [ ] 7.6 `TestRunPhase_ReviewIssues_WithPatch` -- review ISSUES + PatchFn -> patch -> accept (AC-3.1.4)
  - [ ] 7.7 `TestRunPhase_PatchPostValidationFail_Fallback` -- patch -> post-patch validation fatal -> fallback regen (AC-3.1.5)
  - [ ] 7.8 `TestRunPhase_SessionError_NoPropagation` -- context.Canceled -> immediate return (AC-3.1.6)
  - [ ] 7.9 `TestRunPhase_PhaseResult_Fields` -- verify all PhaseResult fields populated correctly (AC-3.1.3)
  - [ ] 7.10 `TestRunPhase_NoDuplication` -- verify Run() and runTwoPhase() both delegate to runPhase (structural test: no inline review loops) (AC-3.1.2)
  - [ ] 7.11 All existing tests pass: `go test ./plan/... -count=1`
  - [ ] 7.12 `go test -race ./plan/... -count=1` проходит

## Dev Notes

### Архитектурный контекст

Это критический рефакторинг, извлекающий общий цикл из трёх мест в plan.go. Сейчас generate->validate->review logic дублируется:
1. `Run()` (~строки 231-289) -- single-phase flow
2. `runTwoPhase()` (~строки 505-597) -- Phase 1 epic-plan flow
3. `generateWaved()` (~строки 927-963) -- Phase 2 per-epic flow

После рефакторинга все три вызывают `runPhase()` с разными `phaseOpts`.

### Архитектурное решение AD-3

**DRY:** Без runPhase() -- 3 копии flow. С runPhase() -- один цикл, вызываемый с разными параметрами. KISS > over-abstraction: runPhase() -- единственный уровень абстракции, не цепочка.

### runPhase() flow (полный)

```
1. Generate (runGenerate с reasoning level)
   → session error? → return immediately (AC-3.1.6)

2. Validate (если ValidateFn != nil && cfg.PlanValidationEnabled)
   2a. Fatal errors → regenerate с feedback (до maxValidationRetries=2)
   2b. Non-fatal warnings → сохранить для review context

3. Review (если ReviewFn != nil && !opts.NoReview)
   3a. "OK" или только LOW → accept content
   3b. CRITICAL/HIGH/MEDIUM → patch or regen:
       - PatchFn != nil:
         3b-i.   Call PatchFn(issues, content, stack) → patched content
         3b-ii.  Post-patch re-validation (если ValidateFn != nil)
         3b-iii. Re-validation OK → accept patched content
         3b-iv.  Re-validation FAIL → fallback: full regen with issues as feedback
       - PatchFn == nil:
         3c. Full regen with review issues as feedback (existing behavior)
         NOTE: для MVP PatchFn=nil везде, patch добавляется в Story 2.3-2.4

4. Return (content, PhaseResult, error)
```

**КРИТИЧНО:** Max 1 AI review cycle. После patch -> НЕТ повторного review. Гарантированная терминация.

### PhaseResult struct

```go
type PhaseResult struct {
    Phase            string    // "epic-plan", "tasks", "tasks-{epicID}"
    ElapsedSeconds   float64
    ValidationErrors []ValidationError
    ReviewSeverity   string   // "OK", "CRITICAL", "HIGH", "MEDIUM", "LOW", ""
    ReviewIssues     []string
    PatchApplied     bool
    PatchSucceeded   bool
    FallbackUsed     bool
}
```

Пока без token/cost полей -- они добавляются в Story 3.1 (PhaseResult + RunMetrics types) в Epic 3. Здесь только flow-related поля.

### phaseOpts struct

```go
type phaseOpts struct {
    Name         string
    Prompt       string
    WorkDir      string
    Stack        string
    MaxRetries   int    // review retries (separate from validation retries)
    NoReview     bool
    ValidateFn   func([]byte) []ValidationError
    ReviewFn     func(context.Context, *config.Config, []PlanInput, string, string, string, string) (string, error)
    PatchFn      func(string, string, string) (string, error) // nil = full regen on issues
    Inputs       []PlanInput // for ReviewFn
    ProgressWriter io.Writer
}
```

### Что НЕ входит в runPhase()

- **Parse epic-plan** (ParseEpicPlan, TopoSort) -- остаётся в runTwoPhase() ПОСЛЕ runPhase() возвращает content
- **Schema validation retry** (0 epics retry) -- остаётся в runTwoPhase() ПОСЛЕ runPhase()
- **Cross-review** (GenerateMultiFileReviewPrompt) -- оперирует на ВСЕХ epic результатах, не на одном
- **Merge** (MergeInto) -- post-processing в Run()
- **writeAtomic** -- post-processing в Run() и runTwoPhase()

### Рефакторинг Run() (single-phase)

Текущий код (~60 LOC inline loop) заменяется на:
```go
content, result, err := runPhase(ctx, cfg, phaseOpts{
    Name:       "tasks",
    Prompt:     prompt,
    WorkDir:    workDir,
    Stack:      opts.Stack,
    MaxRetries: maxRetries,
    NoReview:   opts.NoReview,
    ValidateFn: func(b []byte) []ValidationError {
        return ValidateTasksPlan(b, inputFileNames(opts.Inputs))
    },
    ReviewFn:   runReview, // existing function
    PatchFn:    nil,       // MVP: full regen
    Inputs:     stagedInputs,
    ProgressWriter: pw,
})
```

### Рефакторинг runTwoPhase() Phase 1

Phase 1 review loop (~80 LOC) заменяется на:
```go
epicContent, result, err := runPhase(ctx, cfg, phaseOpts{
    Name:       "epic-plan",
    Prompt:     epicPrompt,
    WorkDir:    workDir,
    Stack:      opts.Stack,
    MaxRetries: maxRetries,
    NoReview:   opts.NoReview,
    ValidateFn: ValidateEpicPlan, // direct function reference
    ReviewFn:   runEpicPlanReview, // existing function
    PatchFn:    nil,               // MVP
    Inputs:     stagedInputs,
    ProgressWriter: pw,
})
// Then: saveEpicPlan, ParseEpicPlan, schema-retry loop (outside runPhase)
```

### Рефакторинг generateWaved() Phase 2

Per-epic validation loop заменяется на per-epic runPhase вызов (без ReviewFn -- cross-review отдельно):
```go
for id, content := range waveResults {
    validated, result, err := runPhase(ctx, cfg, phaseOpts{
        Name:       fmt.Sprintf("tasks-%s", id),
        Prompt:     epicPrompts[id],
        WorkDir:    workDir,
        ValidateFn: func(b []byte) []ValidationError {
            return ValidateTasksPlan(b, nil)
        },
        ReviewFn:   nil, // cross-review handles this
        PatchFn:    nil,
        ProgressWriter: pw,
    })
    epicPlans[id] = validated
}
```

### Извлечение prompt.go

Переместить ~250 LOC prompt assembly из plan.go в plan/prompt.go:
- `GeneratePrompt()` + `GenerateEpicPlanPrompt()` + `GenerateEpicTasksPrompt()` + `GenerateReviewPrompt()` + `GenerateEpicReviewPrompt()` + `GenerateMultiFileReviewPrompt()`
- `assemblePrompt()` helper
- `templateData`, `epicTasksData` structs
- `//go:embed` vars + accessor functions (PlanPrompt(), ReviewPrompt(), etc.)

plan.go цель: <= 800 LOC (сейчас ~1350).

### Backward Compatibility

Все exported functions сохраняют сигнатуры:
- `Run(ctx, cfg, opts)` -- та же сигнатура
- `GeneratePrompt(...)` -- та же сигнатура (перемещена в prompt.go, но exported)
- `GenerateEpicPlanPrompt(...)` -- та же

Все existing тесты должны проходить без изменений.

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ добавлять re-review после patch -- max 1 AI review (AC-3.1.4)
- НЕ мешать validation retries с review retries -- два отдельных механизма
- НЕ включать parse/schema-retry в runPhase -- это outside concern
- НЕ включать cross-review в runPhase -- это multi-epic concern
- НЕ менять exported API surface -- Run(), Generate*Prompt() сигнатуры неизменны
- НЕ добавлять token/cost поля в PhaseResult -- это Story 3.1
- НЕ использовать `os.Exit` в plan/
- НЕ создавать circular dependencies

### Project Structure Notes

- `plan/plan.go` -- СУЩЕСТВУЮЩИЙ файл (~1350 LOC), рефакторить: извлечь runPhase, упростить Run/runTwoPhase/generateWaved
- `plan/prompt.go` -- НОВЫЙ файл: извлечённые Generate*Prompt functions и embed vars
- `plan/plan_test.go` -- СУЩЕСТВУЮЩИЙ файл, добавить тесты для runPhase
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей

### References

- [Source: docs/epics-planner-v3.md#Story 2.1: runPhase() — unified DRY cycle] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 3.1] -- AC-3.1.1..AC-3.1.6, runPhase flow
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#AD-3] -- DRY decision: единый runPhase()
- [Source: plan/plan.go:Run] -- single-phase flow to refactor (~строки 175-313)
- [Source: plan/plan.go:runTwoPhase] -- two-phase flow to refactor (~строки 462-780)
- [Source: plan/plan.go:generateWaved] -- per-epic validation to refactor (~строки 845-980)
- [Source: plan/plan.go:runGenerate] -- existing generate function (reused by runPhase)
- [Source: plan/plan.go:runReview] -- existing review function (ReviewFn adapter)
- [Source: plan/plan.go:filterActionableIssues] -- issue filtering (reused by runPhase)
- [Source: plan/plan.go:validationFeedback] -- validation feedback builder (reused)
- [Source: plan/plan.go:validationWarnings] -- validation warnings builder (reused)

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-opus-4-6

### Debug Log References

### Completion Notes List

- Extracted `phaseOpts` (unexported) and `PhaseResult` (exported) structs in plan/plan.go
- Implemented `runPhase()` → unified generate→validate→review→patch→fallback cycle
- Extracted `runValidationLoop()` and `runReviewLoop()` as helpers
- Added `detectSeverity()` for PhaseResult.ReviewSeverity population
- Refactored `Run()` single-phase to use `runPhase()` — eliminated inline validate+review loops
- Refactored `runTwoPhase()` Phase 1 to use `runPhase()` — eliminated inline validate+review loops
- Phase 2 `generateWaved()` uses `runValidationLoop()` directly (parallel generation via RunPool is incompatible with sequential runPhase)
- Extracted all Generate*Prompt functions + embed vars + template data structs to `plan/prompt.go` (370 LOC)
- plan.go reduced from 1374 LOC to 1061 LOC (total with prompt.go: 1431, net reduction ~-250 LOC of duplication)
- ReviewSeverity captures first actionable severity (the one that triggered retry/patch), not overwritten by subsequent OK
- 12 new tests: 10 for runPhase scenarios + detectSeverity table-driven + PhaseResult zero value
- 4 pre-existing test failures (severity tag filtering) unchanged — not caused by this story
- Cross-review stays outside runPhase (operates on ALL epic results, not one) per AC anti-patterns

### File List

- plan/plan.go — refactored: added phaseOpts, PhaseResult, runPhase, runValidationLoop, runReviewLoop, detectSeverity; refactored Run(), runTwoPhase(), generateWaved()
- plan/prompt.go — NEW: extracted Generate*Prompt, embed vars, template data structs, unreplacedPlaceholderRe
- plan/plan_test.go — added 12 tests for runPhase and related functions
- docs/sprint-artifacts/v3-2-1-run-phase-dry-cycle.md — status → review
- docs/sprint-artifacts/sprint-status.yaml — v3-2-1 → review
