# Story 24.3: Step 0 Integration — EXHAUSTED Trigger + handleExhausted

Status: Done

## Story

As a ralph operator,
I want the EXHAUSTED trigger to invoke Haiku diagnostic and route by result,
So that tasks with progress but no commit get intelligent recovery.

## Acceptance Criteria

**AC-1:** Given executeAttempts >= MaxIterations, dirty files changed, !taskEsc.DiagnosticDone, when EXHAUSTED trigger fires (Point B, runner.go execute attempts exhaustion block ~line 1446), then handleExhausted() is called which invokes RunDiagnostic.

**AC-2:** "continue" result -> M-1: reset executeAttempts=0, diagnosticContinueCount++, return escalationRetry. Max 1 continue per task (diagnosticContinueCount < 1). After max continues -> forced escalation to handleRewrite (Step 2).

**AC-3:** "rewrite" result -> handleRewrite() (Step 2).

**AC-4:** "prerequisite" result -> handleEpicRegen() (Step 3).

**AC-5:** Given VerifyCommand is empty, when EXHAUSTED trigger fires, then diagnostic receives empty VerifyOutput, prompt contains fallback "(verify_command not configured)", escalation ladder continues working with remaining context.

**AC-6:** Given diagnostic API fails, when RunDiagnostic returns error, then log warning, escalate to handleRewrite (Step 2) — graceful degradation.

**AC-7:** Tests: each diagnostic outcome -> correct path, M-1 continue limit, no verify_command fallback, API error -> Step 2.

## Tasks / Subtasks

- [x] Task 1: Implement handleExhausted on Runner (AC: #1, #2, #3, #4, #5, #6)
  - [x] 1.1 Replace stub in `runner/escalation.go` (line 391-393) with full implementation
  - [x] 1.2 Gather context: RunVerifyCommand, getFileTree, getLearningsContent, r.Git.DirtyFiles
  - [x] 1.3 Build DiagnosticParams from gathered context
  - [x] 1.4 Call RunDiagnostic via injectable RunDiagnosticFn
  - [x] 1.5 On RunDiagnostic error: log warning, return r.handleRewrite (graceful degradation)
  - [x] 1.6 Route by DiagnosticResult.Action: continue (M-1 limit), rewrite, prerequisite, unknown→rewrite
  - [x] 1.7 Log diagnostic result with action and reason
- [x] Task 2: Integrate EXHAUSTED trigger at Point B in runner.go (AC: #1)
  - [x] 2.1 Insert EXHAUSTED trigger BEFORE existing gate/error at executeAttempts >= MaxIterations
  - [x] 2.2 Check progress condition: `hasDirtyFiles := pfErr == nil && len(currentFiles) > 0` (note: filesChanged not usable because prevProgressSnapshot already updated by stuck detection above)
  - [x] 2.3 If `hasDirtyFiles && !taskEsc.DiagnosticDone`: call handleExhausted
  - [x] 2.4 Handle escalation result: retry→reset attempts, rewrite→reset attempts+noCommit, epicRegen→continue, halt→fall through
  - [x] 2.5 On error: return fmt.Errorf("runner: handle exhausted: %w", escErr)
  - [x] 2.6 Set DiagnosticDone=true after first successful diagnostic
  - [x] 2.7 Fall through when !hasDirtyFiles or DiagnosticDone
  - [x] 2.8 Record metrics: RecordRetry("exhausted")
- [x] Task 3: Add RunDiagnosticFn injectable field to Runner (AC: #7)
  - [x] 3.1 Added RunDiagnosticFn field to Runner struct
  - [x] 3.2 In handleExhausted: diagFn := RunDiagnostic; if r.RunDiagnosticFn != nil { diagFn = r.RunDiagnosticFn }
  - [x] 3.3 Call diagFn(ctx, r.Cfg, params)
- [x] Task 4: Pass dirty files info to handleExhausted (AC: #1)
  - [x] 4.1 handleExhausted calls r.Git.DirtyFiles(ctx) internally
  - [x] 4.2 Option A chosen — handleExhausted gathers its own context
- [x] Task 5: Write tests (AC: #7)
  - [x] 5.1-5.5, 5.8 Table-driven TestHandleExhausted_Scenarios: 6 cases (continue, M-1 limit, rewrite, prerequisite, API error, unknown action)
  - [x] 5.6 TestHandleExhausted_NoVerifyCommand: empty VerifyCommand → empty VerifyOutput
  - [x] 5.7 TestRunner_Execute_ExhaustedDiagnosticContinue: full integration with git repo + WriteFiles + diagnostic "continue" → reset → second exhaustion → error
  - [x] Additional: TestHandleExhausted_DirtyFilesPassedToParams: verify dirty files in DiagnosticParams

## Dev Notes

### Architecture & Design Context

**EXHAUSTED trigger = Point B in tech-spec.** When executeAttempts >= MaxIterations, the current code has two paths: (1) GatesEnabled -> emergency gate, (2) no gates -> return error. Story 24.3 inserts the EXHAUSTED trigger BEFORE these existing paths. The trigger only fires when: (a) dirty files actually changed (task made progress but couldn't commit), AND (b) diagnostic hasn't been done yet for this task.

**handleExhausted is Step 0 of the escalation ladder** — the cheapest action ($0.02 via Haiku). It calls RunDiagnostic (Story 24.2) to analyze why the task is stuck, then routes by the diagnostic recommendation:
- **continue** — the task is making progress, reset executeAttempts for more iterations (M-1: max 1 continue per task to prevent infinite loops)
- **rewrite** — the task approach is wrong, delegate to handleRewrite (Step 2)
- **prerequisite** — the task depends on unbuilt code, delegate to handleEpicRegen (Step 3)

**M-1 limit (max 1 continue).** DiagnosticContinueCount is tracked in TaskEscalation. When the count reaches 1, further "continue" recommendations are overridden to "rewrite" — preventing the diagnostic from infinitely resetting attempts. This is a per-task counter, not per-diagnostic-call.

**DiagnosticDone flag.** After the first diagnostic (regardless of outcome), `taskEsc.DiagnosticDone = true`. This prevents re-triggering the diagnostic on the same task if executeAttempts are exhausted again after a "continue" reset. The second exhaustion falls through to the existing emergency gate / error behavior.

**Important: DiagnosticDone vs DiagnosticContinueCount.** These serve different purposes:
- `DiagnosticDone` = "has this task ever been diagnosed?" (prevents re-triggering Point B diagnostic)
- `DiagnosticContinueCount` = "how many times has diagnostic said continue?" (M-1 limit)

After a "continue" with M-1 limit not hit, DiagnosticDone should be set to true so the NEXT exhaustion doesn't re-diagnose. The flow: first exhaustion -> diagnostic "continue" -> reset attempts -> execute more -> second exhaustion -> DiagnosticDone=true -> fall through to gate/error.

**Graceful degradation on API failure.** If RunDiagnostic fails (API timeout, parse error), the system doesn't crash — it falls back to handleRewrite (Step 2). The diagnostic is advisory; its failure shouldn't block recovery.

### Integration Point Detail

The current code at line 1446:
```go
if executeAttempts >= r.Cfg.MaxIterations {
    // NEW: EXHAUSTED trigger (before existing gate/error)
    currentFiles, pfErr := progressFiles(ctx, r.Cfg.ProjectRoot)
    dirtyChanged := pfErr == nil && filesChanged(prevProgressSnapshot, currentFiles)

    if dirtyChanged && !taskEsc.DiagnosticDone {
        action, escErr := r.handleExhausted(ctx, &taskEsc)
        if escErr != nil {
            return fmt.Errorf("runner: handle exhausted: %w", escErr)
        }
        taskEsc.DiagnosticDone = true
        if r.Metrics != nil {
            r.Metrics.RecordRetry("exhausted")
        }
        switch action {
        case escalationRetry:
            executeAttempts = 0
            continue // restart execute loop
        case escalationRewrite:
            executeAttempts = 0
            consecutiveNoCommit = 0
            continue
        case escalationEpicRegen:
            continue
        case escalationHalt:
            // fall through to existing gate/error below
        }
    }

    // EXISTING: emergency gate (if gates) or error return (if no gates)
    log.Error("execute attempts exhausted", ...)
    if r.Cfg.GatesEnabled && r.EmergencyGatePromptFn != nil {
        // ... existing gate code ...
    } else {
        return fmt.Errorf(...)
    }
}
```

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/escalation.go` | Replace handleExhausted stub (line 391-393) | RunDiagnostic + action routing + M-1 limit |
| `runner/runner.go` | Insert EXHAUSTED trigger at Point B (~line 1446) | Before existing gate/error block |
| `runner/runner.go` | Add RunDiagnosticFn field to Runner struct | Injectable for tests |
| `runner/escalation_test.go` | Add 8 test scenarios | Mock RunDiagnosticFn, table-driven |
| `runner/runner_test.go` | Add integration test for EXHAUSTED trigger | Full execute loop with mock |

### Project Structure Notes

- `RunDiagnostic` is a package-level function in `runner/escalation.go` (line 251) — Story 24.2
- `DiagnosticParams` struct (line 239) and `DiagnosticResult` struct (line 73) already defined
- `TaskEscalation.DiagnosticDone` and `DiagnosticContinueCount` fields already in struct (Story 22.7)
- `progressFiles` helper (line 2313) and `filesChanged` helper (line 2366) already exist (Story 22.3)
- `prevProgressSnapshot` is a local variable in the execute loop (line 980)
- `handleRewrite` and `handleEpicRegen` already implemented (Stories 23.4, 22.7) — used for routing
- `DirtyFiles` in runner/ — existing helper for getting uncommitted files list (from GitClient interface)
- Error wrapping: `fmt.Errorf("runner: handle exhausted: %w", err)` — consistent with handleStuck/handleSpinning

### Critical Patterns

- **Insert BEFORE existing code, don't replace:** Unlike SPINNING (Story 23.5) which replaces the gate block, EXHAUSTED inserts a new block BEFORE the existing gate/error. If the diagnostic route succeeds (continue/rewrite/prerequisite), the code `continue`s the execute loop. Only on `escalationHalt` or when diagnostic conditions aren't met does it fall through to the existing gate/error behavior.
- **DiagnosticDone = true after FIRST diagnostic:** This is critical to prevent infinite diagnostic loops. Without it: exhausted -> diagnostic "continue" -> reset attempts -> execute fails again -> exhausted -> diagnostic "continue" again -> infinite.
- **M-1 limit: diagnosticContinueCount < 1:** The limit is 1 continue, not 2. After one "continue", any subsequent "continue" recommendation is overridden to "rewrite". This prevents the diagnostic from infinitely resetting attempts.
- **Dirty files check uses existing mechanism:** `prevProgressSnapshot` and `progressFiles` are already maintained in the execute loop (Story 22.3). Don't create a new check — reuse the existing snapshot comparison.
- **RunDiagnosticFn injection pattern:** Same pattern as RewriteTaskFn and ReplaceTaskFn (Story 23.4). Default to package-level RunDiagnostic when nil.
- **handleExhausted gathers its own context:** Like handleRewrite, handleExhausted calls RunVerifyCommand, getFileTree, getLearningsContent internally. It also needs DirtyFiles — call it inside handleExhausted (not from the caller).
- **Counter reset on escalationRewrite from handleExhausted:** When diagnostic says "rewrite" -> handleRewrite succeeds -> escalationRewrite returned. Caller must reset executeAttempts AND consecutiveNoCommit (same contract as Story 23.5 SPINNING).
- **VerifyOutput empty case:** When cfg.VerifyCommand is empty, RunVerifyCommand returns ("", nil). DiagnosticParams.VerifyOutput will be empty string. The diagnostic prompt template already handles this with `{{if .HasVerifyOutput}}` conditional (Story 24.2).

### Testing Approach

- **Mock RunDiagnosticFn:** Inject via Runner.RunDiagnosticFn = func returning predetermined DiagnosticResult for each test case.
- **Mock handleRewrite/handleEpicRegen:** Already injectable via RewriteTaskFn/ReplaceTaskFn (Story 23.4). For handleEpicRegen: it's a stub returning escalationRetry — verify by checking returned action.
- **Table-driven diagnostic routing:** All 3 actions + API error + M-1 limit in one table.
- **Integration test:** Set MaxIterations=1. Mock session produces findings (no clean commit). First execute attempt -> exhaustion -> dirty files changed -> diagnostic "continue" -> reset -> second attempt -> exhaustion -> DiagnosticDone=true -> fall through to gate/error.
- **M-1 limit test:** Set DiagnosticContinueCount=1 before calling handleExhausted with "continue" result -> verify handleRewrite called instead.
- **VerifyCommand empty test:** Set cfg.VerifyCommand="" -> verify RunDiagnostic called with empty VerifyOutput.

### References

- [Source: docs/epics-escalation-ladder.md#Story 24.3] — Full AC and technical notes
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#690-716] — Point B pseudocode
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#1538-1557] — AC-EXHAUSTED + AC-EXHAUSTED-NO-VERIFY
- [Source: runner/runner.go:1446-1497] — Current execute attempts exhaustion block (insert point)
- [Source: runner/runner.go:978-980] — prevProgressSnapshot initialization
- [Source: runner/runner.go:1326-1332] — progressFiles + filesChanged usage pattern
- [Source: runner/escalation.go:391-393] — handleExhausted stub (REPLACE target)
- [Source: runner/escalation.go:239-319] — RunDiagnostic + DiagnosticParams (Story 24.2)
- [Source: runner/escalation.go:61-71] — TaskEscalation struct (DiagnosticDone, DiagnosticContinueCount)
- [Source: runner/escalation.go:411-450] — handleRewrite (fallback on diagnostic failure)
- [Source: runner/escalation.go:454-459] — handleEpicRegen stub
- [Source: docs/sprint-artifacts/24-2-haiku-diagnostic-prompt-rundiagnostic.md] — Previous story: RunDiagnostic
- [Source: docs/sprint-artifacts/23-4-handlerewrite-handlespinning.md] — handleRewrite implementation (routing target)
- [Source: runner/runner.go:2313-2370] — progressFiles + filesChanged helpers

## Dev Agent Record

### Context Reference
- Story 24.3: Step 0 Integration — EXHAUSTED Trigger + handleExhausted

### Agent Model Used
Claude Opus 4.6 (1M context)

### Debug Log References

### Completion Notes List
- Task 1: Replaced handleExhausted stub with full implementation. Gathers context (verify, file tree, learnings, dirty files), calls RunDiagnostic, routes by action (continue/rewrite/prerequisite). Unknown actions fall back to rewrite.
- Task 2: Inserted EXHAUSTED trigger at Point B (executeAttempts >= MaxIterations). Uses `len(currentFiles) > 0` instead of `filesChanged(prevProgressSnapshot, currentFiles)` because prevProgressSnapshot is already updated by stuck detection earlier in the same iteration. DiagnosticDone=true prevents re-triggering.
- Task 3: Added RunDiagnosticFn injectable field to Runner struct. Same pattern as RewriteTaskFn/ReplaceTaskFn.
- Task 4: handleExhausted calls r.Git.DirtyFiles(ctx) internally (Option A — self-contained context gathering).
- Task 5: 10 test cases total — 6 table-driven in TestHandleExhausted_Scenarios (continue, M-1 limit, rewrite, prerequisite, API error, unknown action), TestHandleExhausted_NoVerifyCommand, TestHandleExhausted_DirtyFilesPassedToParams, TestRunner_Execute_ExhaustedDiagnosticContinue (integration with real git repo).
- Regression: Removed TestRunner_HandleStubs (all handlers now fully implemented).

### Change Log
- 2026-03-18: Implemented handleExhausted (Tasks 1-4), 10 test cases, removed stubs test

### File List
- runner/escalation.go (modified: handleExhausted full implementation replacing stub)
- runner/runner.go (modified: EXHAUSTED trigger at Point B, RunDiagnosticFn field)
- runner/escalation_test.go (modified: removed HandleStubs, added 10 handleExhausted tests)
- runner/runner_test.go (modified: ExhaustedDiagnosticContinue integration test)
- docs/sprint-artifacts/24-3-step0-exhausted-trigger-handleexhausted.md (modified: status, tasks, dev record)
