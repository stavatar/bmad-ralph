# Story 22.7: escalationAction Type + TaskEscalation Struct + Handler Signatures

Status: done

## Story

As a ralph developer,
I want the escalation type system and handler signatures defined,
So that all subsequent stories have a stable API contract to implement against.

## Acceptance Criteria

**AC-1:** Given new file runner/escalation.go, when defining types, then `escalationAction` is an unexported enum type with constants: `escalationRetry`, `escalationRewrite`, `escalationEpicRegen`, `escalationSkip`.

**AC-2:** `TaskEscalation` struct with fields: ErrorInjectionRetries int, WasRewritten bool, DiagnosticDone bool, DiagnosticContinueCount int, BlockerReason string, OriginalTaskBackup string.

**AC-3:** `DiagnosticResult` struct: Action string, Reason string.

**AC-4:** Handler method signatures on Runner: handleStuck, handleExhausted, handleSpinning, handleRewrite, handleEpicRegen — all return `(escalationAction, error)`.

**AC-5:** Stub implementations (return escalationRetry, nil) for all handlers.

**AC-6:** `var taskEsc TaskEscalation` is initialized before execute loop in runner.go.

**AC-7:** Tests: TaskEscalation zero value, escalationAction constants, stubs compile without panic.

## Tasks / Subtasks

- [ ] Task 1: Define `escalationAction` type and constants (AC: #1)
  - [ ] 1.1 In runner/escalation.go: `type escalationAction int` (unexported)
  - [ ] 1.2 Define iota constants: `escalationRetry`, `escalationRewrite`, `escalationEpicRegen`, `escalationSkip`
  - [ ] 1.3 All constants must be distinct non-zero (use `iota + 1` or explicit values)
- [ ] Task 2: Define `TaskEscalation` struct (AC: #2)
  - [ ] 2.1 Exported struct in runner/escalation.go with all 6 fields
  - [ ] 2.2 All fields have sensible zero values (int=0, bool=false, string="")
- [ ] Task 3: Define `DiagnosticResult` struct (AC: #3)
  - [ ] 3.1 Exported struct with Action and Reason string fields
- [ ] Task 4: Add handler method stubs on Runner (AC: #4, #5)
  - [ ] 4.1 `func (r *Runner) handleStuck(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error)` — return escalationRetry, nil
  - [ ] 4.2 `func (r *Runner) handleExhausted(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error)` — return escalationRetry, nil
  - [ ] 4.3 `func (r *Runner) handleSpinning(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error)` — return escalationRetry, nil
  - [ ] 4.4 `func (r *Runner) handleRewrite(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error)` — return escalationRetry, nil
  - [ ] 4.5 `func (r *Runner) handleEpicRegen(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error)` — return escalationRetry, nil
- [ ] Task 5: Wire `taskEsc` variable in runner.go (AC: #6)
  - [ ] 5.1 Add `var taskEsc TaskEscalation` before task execute loop (~line 971)
  - [ ] 5.2 Reset taskEsc per task (each task starts with fresh escalation state)
- [ ] Task 6: Write tests (AC: #7)
  - [ ] 6.1 `TestEscalationAction_Constants`: all 4 constants are distinct and non-zero (table-driven)
  - [ ] 6.2 `TestTaskEscalation_ZeroValue`: verify all fields are zero values
  - [ ] 6.3 `TestDiagnosticResult_ZeroValue`: verify Action="" and Reason=""
  - [ ] 6.4 `TestRunner_HandleStuck_Stub`: call stub, verify returns (escalationRetry, nil)
  - [ ] 6.5 `TestRunner_HandleExhausted_Stub`: same pattern
  - [ ] 6.6 All 5 stubs compile and return without panic

## Dev Notes

### Architecture & Design Context

**This story establishes the type contract** for the entire escalation ladder. All Stories 23.x and 24.x depend on these types and signatures. Stubs allow parallel development — dependent stories can be created and even partially implemented before handlers are real.

**escalationAction is unexported:** The enum values are internal to the runner package. External packages don't need to know about escalation actions — they're consumed only by the execute loop's switch statement.

**TaskEscalation is exported:** It needs to be accessible for testing and may be included in metrics in future stories. Per-task lifecycle: created fresh at the start of each task, mutated during execute loop, discarded at task completion.

**Handler methods on Runner:** All handlers are methods on `*Runner` because they need access to:
- `r.Cfg` — configuration (VerifyCommand, DiagnosticModel, etc.)
- `r.TasksFile` — path to sprint-tasks.md (for ReplaceTask in Step 2)
- `r.Metrics` — metrics collector
- `r.Git` — git client (for file tree in diagnostic)

**Relationship to Story 22.6 (ParseBlocker):** Story 22.6 creates `runner/escalation.go` with ParseBlocker. This story EXTENDS that file with types and handler stubs. If Story 22.6 is done first, add to existing file. If not, create file with both ParseBlocker and escalation types.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/escalation.go` | Add/extend: escalationAction type, TaskEscalation struct, DiagnosticResult struct, 5 handler stubs | Extend if ParseBlocker already present |
| `runner/runner.go` | Add `var taskEsc TaskEscalation` before execute loop (~line 971) | Per-task initialization |
| `runner/escalation_test.go` | Add/extend: 6 test scenarios | Table-driven for constants |

### Project Structure Notes

- `escalationAction` follows Go convention for unexported enum types — lowercase type name, lowercase constants
- `TaskEscalation` and `DiagnosticResult` are exported (capital first letter) for cross-package testing
- Handler signatures take `context.Context` as first param (project standard for all functions that may do I/O)
- Handler signatures take `*TaskEscalation` (pointer for mutation — handlers modify WasRewritten, DiagnosticDone, etc.)

### Critical Patterns

- **Distinct non-zero constants:** Use `iota + 1` so zero value (0) is invalid/unset — catches uninitialized variables
- **Per-task reset:** `taskEsc = TaskEscalation{}` at the start of each task in the execute loop — escalation state must not leak between tasks
- **Stub return value:** All stubs return `escalationRetry` (the safest default — "try again"). This means if a handler is accidentally called before implementation, it retries instead of crashing.
- **Runner field access in stubs:** Even though stubs don't use Runner fields, the method receiver is important for the signature contract

### References

- [Source: docs/epics-escalation-ladder.md#Story 22.7] — Full AC and technical notes
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#escalationAction enum] — All handler functions return one type
- [Source: runner/runner.go:971+] — Task loop start (taskEsc initialization point)
- [Source: runner/runner.go] — Runner struct definition (method receiver)
- [Source: docs/project-context.md#Naming Conventions] — Sentinel errors, test naming

## Dev Agent Record

### Context Reference

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
