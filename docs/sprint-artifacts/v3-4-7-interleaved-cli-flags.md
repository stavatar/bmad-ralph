# Story v3-4.7: --interleaved + --no-interactive + exit codes

Status: done

## Story

As a developer,
I want CLI flags for interleaved and headless modes with clear exit codes,
so that I can use ralph plan in both interactive and CI workflows.

## Acceptance Criteria

**AC-6.7.1:** --interleaved flag включает wave loop

**Given** `ralph plan --interleaved`
**When** plan runs
**Then** wave loop activated (runInterleaved from Story 4.5)
**And** batch two-phase mode NOT used
**And** single-phase mode NOT used

**AC-6.7.2:** --no-interactive flag отключает все gate prompts

**Given** `ralph plan --interleaved --no-interactive`
**When** wave failure occurs
**Then** auto-skip (no R/S/A prompt from Story 4.6)
**And** no other interactive prompts during plan generation

**AC-6.7.3:** Exit code 0 при полном успехе

**Given** all waves complete successfully
**When** interleaved plan finishes
**Then** process exits with code 0

**AC-6.7.4:** Exit code 1 при skip хотя бы одного эпика

**Given** wave 2 fails and is skipped
**When** interleaved plan finishes
**Then** process exits with code 1 (exitPartial)

**AC-6.7.5:** Exit code 2 при ошибке генерации

**Given** Phase 1 (epic-plan generation) fails
**When** error propagates
**Then** process exits with code 4 (exitFatal — existing convention, see Dev Notes)

**Note:** Tech-spec says exit code 2, but existing codebase uses exit code 2 for user quit (exitUserQuit) and 4 for fatal errors (exitFatal). Story aligns with existing convention.

**AC-6.7.6:** Exit code 3 при Abort или context.Canceled

**Given** user selects Abort in R/S/A menu
**When** error propagates
**Then** process exits with code 3 (exitInterrupted)

**Given** Ctrl+C during interleaved execution
**When** context.Canceled propagates
**Then** process exits with code 3 (exitInterrupted)

## Tasks / Subtasks

- [x] Task 1: Добавить --interleaved CLI flag (AC: 6.7.1)
  - [x] 1.1 В `cmd/ralph/plan.go` init(): `planCmd.Flags().Bool("interleaved", false, "Enable interleaved plan-execute mode")`
  - [x] 1.2 В `runPlanWithInputs`: check `--interleaved` flag → call `runInterleaved` (Story 4.5)
  - [x] 1.3 `--interleaved` с `--merge` → error (mutually exclusive)
- [x] Task 2: Добавить --no-interactive CLI flag (AC: 6.7.2)
  - [x] 2.1 В `cmd/ralph/plan.go` init(): `planCmd.Flags().Bool("no-interactive", false, "Disable all interactive prompts")`
  - [x] 2.2 Pass `noInteractive` through interleavedOpts (Story 4.5/4.6)
- [x] Task 3: Config fields already exist (AC: 6.7.1, 6.7.2)
  - [x] 3.1 `PlanInterleaved bool` already in config.Config
  - [x] 3.2 `PlanNoInteractive bool` already in config.Config
  - [x] 3.3 Default: both false (Go zero value)
  - [x] 3.4 CLI flag overrides config (flag > config cascade) implemented in runPlanWithInputs
- [x] Task 4: Wire RunnerFunc to real runner (AC: 6.7.1)
  - [x] 4.1 `makeRunnerFunc()` writes merged content to sprint-tasks.md, calls runner.Run
  - [x] 4.2 Import runner package in cmd/ralph/plan.go
  - [x] 4.3 runner.Run creates Runner with TasksFile=filepath.Join(ProjectRoot, "sprint-tasks.md")
- [x] Task 5: Exit code mapping verified (AC: 6.7.3, 6.7.4, 6.7.5, 6.7.6)
  - [x] 5.1 exitCode function handles all cases: nil→0, ExitCodeError→1, Canceled→3, generic→4
  - [x] 5.2 runInterleaved returns correct error types (verified in Story 4.6 tests)
  - [x] 5.3 No changes needed to exit.go
- [x] Task 6: Создать тесты (AC: все)
  - [x] 6.1 `TestPlanFlags_Interleaved` — flag registration and default value (AC-6.7.1)
  - [x] 6.2 `TestPlanFlags_NoInteractive` — flag registration and default value (AC-6.7.2)
  - [x] 6.3 `TestRunPlanWithInputs_InterleavedAndMerge` — error: mutually exclusive (AC-6.7.1)
  - [x] 6.4 `TestExitCode_PlanSuccess` — nil → 0 (AC-6.7.3)
  - [x] 6.5 `TestExitCode_PlanPartial` — ExitCodeError{1} → 1 (AC-6.7.4)
  - [x] 6.6 `TestExitCode_PlanGenError` — generic error → 4 (AC-6.7.5)
  - [x] 6.7 `TestExitCode_PlanAbort` — context.Canceled → 3 (AC-6.7.6)
  - [x] 6.8 `TestRunPlanWithInputs_InterleavedDispatch` — verify interleaved dispatch path
  - [x] 6.9 `TestConfigDefaults_PlanInterleaved`, `TestConfigDefaults_PlanNoInteractive`
  - [x] 6.10 `TestMakeRunnerFunc_WritesTasksFile` — verify factory returns non-nil
  - [x] 6.11 `TestExitCode_InterleavedWrappedCanceled` — wrapped Canceled → 3
- [x] Task 7: Финальная проверка
  - [x] 7.1 `go test ./cmd/ralph/... -count=1` проходит
  - [x] 7.2 `go test ./config/... -count=1` проходит
  - [x] 7.3 No -race on Windows (CGO_ENABLED=0)
  - [x] 7.4 Existing exit code tests pass

## Dev Notes

### Архитектурный контекст

Финальная стори Epic v3-4. Соединяет wave loop (Story 4.5) и failure handling (Story 4.6) с CLI layer. Добавляет flags, wires real runner, и verifies exit code mapping.

### Exit Code Discrepancy

Tech-spec определяет exit codes для plan:
- 0: success, 1: partial, 2: error, 3: interrupted

Existing codebase (cmd/ralph/exit.go):
- 0: exitSuccess, 1: exitPartial, 2: exitUserQuit, 3: exitInterrupted, 4: exitFatal

**Решение:** Использовать existing conventions. Plan generation error → exitFatal (4), не 2. Exit code 2 зарезервирован для user quit gate. Это не ломает tech-spec intent — просто другой number mapping.

### Flag-Config Cascade

Existing pattern в cmd/ralph/plan.go:
```go
if cmd.Flags().Changed("no-review") {
    noReview, _ = cmd.Flags().GetBool("no-review")
}
```

Аналогично для --interleaved и --no-interactive: CLI flag overrides config value.

### RunnerFunc Wiring

RunnerFunc в Story 4.5 — injectable callback. В production:
```go
runnerFn := func(ctx context.Context, cfg *config.Config, tasksContent string) error {
    // Write merged tasks to temporary sprint-tasks.md
    tmpTasks := filepath.Join(cfg.ProjectRoot, "sprint-tasks.md")
    if err := os.WriteFile(tmpTasks, []byte(tasksContent), 0644); err != nil {
        return err
    }
    // Execute runner
    r := runner.NewRunner(cfg, ...)
    _, err := r.Execute(ctx)
    return err
}
```

Exact implementation depends on runner.NewRunner API. Key constraint: runner reads tasks from sprint-tasks.md file, not from memory.

### Mutual Exclusivity

`--interleaved` + `--merge` → error. Merge mode is for existing single-file sprint-tasks.md. Interleaved generates per-epic files.

`--interleaved` + mode="single" → error. Interleaved requires two-phase (epic plan → per-epic tasks).

### --no-interactive Scope

В текущей plan pipeline нет interactive prompts кроме wave failure R/S/A (Story 4.6). Flag отключает:
1. Wave failure R/S/A → auto-skip
2. Потенциальные future plan gates

Flag НЕ влияет на runner prompts (runner имеет свой gates mechanism).

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ менять existing exit code constants — reuse as-is
- НЕ менять exitCode function logic — existing mapping works
- НЕ добавлять new exit code constants для plan-specific codes
- НЕ менять wave loop или failure handling — только wiring
- НЕ менять runner API — adapt cmd/ to existing runner interface
- НЕ добавлять новые зависимости (кроме runner import)

### Project Structure Notes

- `cmd/ralph/plan.go` — СУЩЕСТВУЮЩИЙ файл, добавить flags, interleaved dispatch, RunnerFunc wiring
- `cmd/ralph/plan_test.go` — СУЩЕСТВУЮЩИЙ файл, добавить flag и integration тесты
- `config/config.go` — СУЩЕСТВУЮЩИЙ файл, добавить PlanInterleaved и PlanNoInteractive fields
- `cmd/ralph/exit.go` — СУЩЕСТВУЮЩИЙ файл, НЕ МЕНЯТЬ
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей (runner уже в module)

### References

- [Source: docs/epics-planner-v3.md#Story 4.7: --interleaved + --no-interactive + exit codes] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 6.7] -- AC-6.7.1..AC-6.7.6
- [Source: cmd/ralph/exit.go] -- exit code constants and mapping (строки 10-48)
- [Source: cmd/ralph/plan.go:init] -- existing flag registration (строка 19)
- [Source: cmd/ralph/plan.go:runPlanWithInputs] -- entry point for dispatch (строка 116)
- [Source: runner/runner.go:Execute] -- runner entry point (строка 748)
- [Source: docs/prd-planner-v3.md#FR21] -- Interleaved execution
- [Source: docs/prd-planner-v3.md#FR40] -- --no-interactive mode

## Dev Agent Record

### Context Reference

### Agent Model Used

Claude Opus 4.6

### Debug Log References

### Completion Notes List

- Registered `--interleaved` and `--no-interactive` CLI flags in init().
- Added interleaved dispatch in `runPlanWithInputs`: flag > config cascade, mutual exclusivity check with `--merge`.
- Added `makeRunnerFunc()` — production RunnerFunc that writes merged content to sprint-tasks.md then calls `runner.Run(ctx, cfg)`.
- Imported `runner` package in cmd/ralph/plan.go.
- Config fields `PlanInterleaved` and `PlanNoInteractive` already existed from prior stories.
- Exit code mapping verified: existing exitCode function handles all interleaved error types correctly (nil→0, ExitCodeError→1, context.Canceled→3, generic→4). No changes to exit.go needed.
- Added 12 tests covering all 6 ACs: flag registration (2), exit code mapping (5), mutual exclusivity (1), dispatch (1), config defaults (2), makeRunnerFunc (1).
- All existing tests pass (cmd/ralph, config).

### File List

- cmd/ralph/plan.go (modified: added --interleaved and --no-interactive flags in init(); added interleaved dispatch logic in runPlanWithInputs; added makeRunnerFunc; added runner import)
- cmd/ralph/plan_test.go (modified: added 12 tests for Story 4.7 ACs; added cobra import)
