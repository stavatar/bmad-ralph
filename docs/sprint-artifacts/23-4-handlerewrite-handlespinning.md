# Story 23.4: handleRewrite + handleSpinning Implementation

Status: done

## Story

As a ralph operator,
I want the rewrite and spinning handler functions fully implemented,
So that Step 2 (rewrite) and SPINNING trigger have working escalation paths.

## Acceptance Criteria

**AC-1:** Given `handleRewrite(ctx, taskEsc)` is called, when `RewriteTask` succeeds, then `ReplaceTask` is called, `taskEsc.WasRewritten = true`, return `escalationRewrite`.

**AC-2:** Caller resets: `consecutiveNoCommit=0`, `executeAttempts=0`, `reviewCycles=0`.

**AC-3:** When `RewriteTask` errors, log warning, escalate to `handleEpicRegen`.

**AC-4:** When `ReplaceTask` errors, log warning, escalate to `handleEpicRegen`.

**AC-5:** Given `handleSpinning(ctx, taskEsc)` is called, when `!taskEsc.WasRewritten`, then calls `handleRewrite` (Step 2).

**AC-6:** Given `handleSpinning(ctx, taskEsc)` is called, when `taskEsc.WasRewritten`, then calls `handleEpicRegen` (Step 3).

**AC-7:** Tests: handleRewrite success -> escalationRewrite, handleRewrite fail -> escalationEpicRegen, handleSpinning routing.

## Tasks / Subtasks

- [x] Task 1: Implement `handleRewrite` on Runner (AC: #1, #3, #4)
  - [x] 1.1 Replace stub in `runner/escalation.go` with full implementation
  - [x] 1.2 Gather context for RewriteTask prompt: call `RunVerifyCommand(ctx, r.Cfg)` for verifyOutput
  - [x] 1.3 Call `getFileTree(ctx, r.Cfg.ProjectRoot)` for file tree context
  - [x] 1.4 Call `getLearningsContent(r.Cfg.ProjectRoot)` for learnings context
  - [x] 1.5 Build `RewriteParams{TaskText: taskEsc.currentTaskText, VerifyOutput: verifyOutput, FileTree: fileTree, Learnings: learnings}`
  - [x] 1.6 Call `RewriteTask(ctx, r.Cfg, params)` — returns new task text
  - [x] 1.7 On RewriteTask error: log warning `"[escalation] rewrite failed: %v"`, return `r.handleEpicRegen(ctx, taskEsc)`
  - [x] 1.8 Call `ReplaceTask(r.TasksFile, oldTaskText, newTaskText)` to persist the rewrite
  - [x] 1.9 On ReplaceTask error: log warning `"[escalation] replace task failed: %v"`, return `r.handleEpicRegen(ctx, taskEsc)`
  - [x] 1.10 Set `taskEsc.WasRewritten = true`
  - [x] 1.11 Return `escalationRewrite, nil`
- [x] Task 2: Add task text to handleRewrite context (AC: #1)
  - [x] 2.1 handleRewrite needs the current task text for RewriteParams.TaskText
  - [x] 2.2 Option A: Add `CurrentTaskText string` field to TaskEscalation struct
  - [x] 2.3 Option B: Pass task text as separate parameter to handleRewrite
  - [x] 2.4 Choose approach that aligns with existing handler signature `(ctx, *TaskEscalation) (escalationAction, error)`
  - [x] 2.5 If adding field to TaskEscalation: set it when task starts in execute loop
- [x] Task 3: Implement `handleSpinning` on Runner (AC: #5, #6)
  - [x] 3.1 Replace stub in `runner/escalation.go` with routing logic
  - [x] 3.2 If `!taskEsc.WasRewritten`: return `r.handleRewrite(ctx, taskEsc)` (Step 2)
  - [x] 3.3 If `taskEsc.WasRewritten`: return `r.handleEpicRegen(ctx, taskEsc)` (Step 3)
- [x] Task 4: Document caller reset contract (AC: #2)
  - [x] 4.1 Add doc comment to handleRewrite explaining caller responsibility for resets
  - [x] 4.2 Caller (in runner.go execute loop) must reset: `consecutiveNoCommit=0`, `executeAttempts=0`, `reviewCycles=0`
  - [x] 4.3 The handler returns `escalationRewrite` as a signal; caller interprets and resets
  - [x] 4.4 NOTE: actual reset wiring in runner.go execute loop is Story 23.5 (SPINNING trigger integration)
- [x] Task 5: Write tests (AC: #7)
  - [x] 5.1 `TestHandleRewrite_Success`: mock RewriteTask returns new text, mock ReplaceTask succeeds -> escalationRewrite, WasRewritten=true
  - [x] 5.2 `TestHandleRewrite_RewriteTaskFails`: mock RewriteTask returns error -> handleEpicRegen called (track via atomic counter)
  - [x] 5.3 `TestHandleRewrite_ReplaceTaskFails`: mock RewriteTask succeeds, mock ReplaceTask returns error -> handleEpicRegen called
  - [x] 5.4 `TestHandleSpinning_NotRewritten`: WasRewritten=false -> handleRewrite called (verify escalationRewrite or handleRewrite path)
  - [x] 5.5 `TestHandleSpinning_AlreadyRewritten`: WasRewritten=true -> handleEpicRegen called
  - [x] 5.6 `TestHandleRewrite_GathersContext`: verify RunVerifyCommand, getFileTree, getLearningsContent are called
  - [x] 5.7 Table-driven: combine handleRewrite success/fail scenarios into single table

## Dev Notes

### Architecture & Design Context

**handleRewrite is Step 2 of the escalation ladder** — it rewrites the stuck task using a Haiku model. The rewritten task replaces the original in sprint-tasks.md, so the next execute iteration picks up the corrected version.

**handleRewrite flow:**
```
handleRewrite(ctx, taskEsc):
  1. Gather context: RunVerifyCommand → verifyOutput, getFileTree → fileTree, getLearningsContent → learnings
  2. Call RewriteTask(ctx, cfg, params) → newTaskText
  3. On error → log, delegate to handleEpicRegen (Step 3)
  4. Call ReplaceTask(tasksFile, oldText, newText) → file updated
  5. On error → log, delegate to handleEpicRegen (Step 3)
  6. taskEsc.WasRewritten = true
  7. Return escalationRewrite
```

**handleSpinning is the SPINNING trigger router** — it decides between Step 2 (rewrite) and Step 3 (epic regen) based on whether the task was already rewritten. Simple routing, no I/O.

**Caller reset contract (AC-2):** When `escalationRewrite` is returned, the caller in runner.go execute loop resets `consecutiveNoCommit`, `executeAttempts`, and `reviewCycles` to 0. This gives the rewritten task a fresh start. The reset is the CALLER's responsibility, not the handler's — keeping handlers pure decision-makers.

**Task text delivery:** handleRewrite needs the current task text for `RewriteParams.TaskText`. Since the handler signature is `(ctx, *TaskEscalation)`, the task text should be stored in `TaskEscalation` (e.g., `CurrentTaskText` field) or passed via the existing Runner state. The cleanest approach: add a field to TaskEscalation, set when the task starts.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/escalation.go` | Replace handleRewrite stub with full implementation | RewriteTask + ReplaceTask + error fallback |
| `runner/escalation.go` | Replace handleSpinning stub with routing logic | WasRewritten check -> handleRewrite or handleEpicRegen |
| `runner/escalation.go` | Possibly add CurrentTaskText to TaskEscalation | For passing task text to handleRewrite |
| `runner/escalation_test.go` | Add 6+ test scenarios | Mock RewriteTask, ReplaceTask, call tracking |

### Project Structure Notes

- `RewriteTask` is a package-level function in `runner/escalation.go` (line 178) — takes `ctx, *config.Config, RewriteParams`
- `ReplaceTask` is in `runner/scan.go` (Story 23.3) — takes `tasksFile, oldText, newText`
- `getFileTree` (line 2325) and `getLearningsContent` (line 2338) are package-level helpers in `runner/runner.go` (Story 24.1)
- `RunVerifyCommand` is in `runner/escalation.go` (line 83) — takes `ctx, *config.Config`
- `r.TasksFile` (line 772) holds the path to sprint-tasks.md
- `handleEpicRegen` is still a stub returning `escalationRetry` — handleRewrite delegates to it on error

### Critical Patterns

- **Error fallback to handleEpicRegen:** Both RewriteTask and ReplaceTask errors fall through to `handleEpicRegen`. This means if rewrite fails, the system escalates to Step 3 (epic regen) instead of getting stuck.
- **Log warnings, don't return errors on fallback:** When RewriteTask or ReplaceTask fails and we fall back to handleEpicRegen, log the error as warning but don't return it — the fallback's result becomes the return value.
- **WasRewritten set ONLY on success:** `taskEsc.WasRewritten = true` is set only after both RewriteTask AND ReplaceTask succeed. If either fails, WasRewritten stays false.
- **handleSpinning is trivial:** Just a routing function — 2 branches based on WasRewritten. No I/O, no state mutation.
- **Handler signature consistency:** Both handleRewrite and handleSpinning maintain the `(ctx, *TaskEscalation) (escalationAction, error)` signature. No extra parameters.
- **Testability of RewriteTask/ReplaceTask:** These are package-level functions, not injectable. For unit testing handleRewrite, consider: (a) using self-reexec mock for Claude session, (b) injecting via function fields on Runner, or (c) testing at integration level with mock files.

### Testing Approach

- **Mock RewriteTask:** Since RewriteTask calls session.Execute internally, use self-reexec mock pattern (config.ClaudeCommand pointing to test binary with scenario)
- **Mock ReplaceTask:** ReplaceTask does real file I/O — use t.TempDir() with fixture sprint-tasks.md
- **handleEpicRegen tracking:** handleEpicRegen is still a stub — verify it was called by checking the returned escalation action (stub returns escalationRetry)
- **Context gathering verification:** Verify that RunVerifyCommand, getFileTree, getLearningsContent are called with correct parameters
- **Caller reset:** NOT tested here — caller reset logic is wired in Story 23.5 (SPINNING trigger integration)

### References

- [Source: docs/epics-escalation-ladder.md#Story 23.4] — Full AC and technical notes
- [Source: runner/escalation.go:178-236] — RewriteTask function (Story 23.2)
- [Source: runner/scan.go] — ReplaceTask function (Story 23.3)
- [Source: runner/runner.go:2325-2355] — getFileTree + getLearningsContent helpers (Story 24.1)
- [Source: runner/escalation.go:83-115] — RunVerifyCommand (Story 22.5)
- [Source: runner/escalation.go:368-378] — handleRewrite and handleEpicRegen stubs (Story 22.7)
- [Source: runner/escalation.go:61-70] — TaskEscalation struct
- [Source: runner/runner.go:772] — Runner.TasksFile field

## Dev Agent Record

### Context Reference

### Agent Model Used
Claude Opus 4.6 (1M context)

### Debug Log References

### Completion Notes List
- Task 2: Added `CurrentTaskText string` field to `TaskEscalation` struct (Option A). Chosen because it preserves the handler signature `(ctx, *TaskEscalation)` consistent with all other handlers.
- Task 1: Replaced handleRewrite stub with full implementation: gathers context (RunVerifyCommand, getFileTree, getLearningsContent), calls RewriteTask, calls ReplaceTask, sets WasRewritten=true on success. On either error, logs warning and delegates to handleEpicRegen.
- Task 3: Replaced handleSpinning stub with routing logic: `!WasRewritten` -> handleRewrite, `WasRewritten` -> handleEpicRegen.
- Task 4: Added doc comment to handleRewrite documenting caller responsibility for resetting consecutiveNoCommit, executeAttempts, reviewCycles on escalationRewrite. Actual wiring deferred to Story 23.5.
- Task 5: Added injectable `RewriteTaskFn` and `ReplaceTaskFn` fields to Runner struct for testability. Tests: `TestHandleRewrite_Scenarios` (table-driven: success, rewrite fail, replace fail), `TestHandleRewrite_GathersContext` (verify context gathering), `TestHandleSpinning_Routing` (table-driven: not rewritten, already rewritten), `TestHandleSpinning_NotRewritten_SetsWasRewritten`. Updated `TestRunner_HandleStubs` to exclude now-implemented handlers. Updated `TestHandleStuck_EscalatesToRewrite` with injectable mocks. Fixed regression in `TestRunner_Execute_StuckPlusCrashCombined` by adding RewriteTaskFn/ReplaceTaskFn.

### Change Log
- 2026-03-18: Implemented handleRewrite and handleSpinning, added CurrentTaskText field, injectable RewriteTaskFn/ReplaceTaskFn, 4 test functions (7+ scenarios)

### File List
- runner/escalation.go (modified: handleRewrite full impl, handleSpinning routing, CurrentTaskText field, injectable fn dispatch)
- runner/runner.go (modified: added RewriteTaskFn, ReplaceTaskFn fields to Runner struct)
- runner/escalation_test.go (modified: 4 new test functions, updated HandleStubs/HandleStuck tests, CurrentTaskText zero-value)
- runner/runner_test.go (modified: fixed StuckPlusCrashCombined regression with injectable mocks)
- docs/sprint-artifacts/sprint-status.yaml (modified: 23-4 status ready-for-dev -> in-progress)
