# Story 25.5: Step 5 Halt + Diagnostic Bundle + Human Gate + TaskEscalation Persistence

Status: done

## Story

As a ralph operator,
I want the system to STOP and call for human help when all automatic recovery steps fail,
So that no task is ever skipped and I get full diagnostic information to make a decision (R-2: skip is forbidden).

## Acceptance Criteria

**AC-1:** Given escalation ladder fully exhausted (Steps 0-4 failed: epicRegenCount >= 1 + tailReplanDone), when Step 5 fires (escalationHalt returned), then a diagnostic bundle is assembled: task text, verify output, LEARNINGS excerpt, escalation history (which steps were tried, result of each).

**AC-2:** CascadeSkip BFS is called for INFORMATION ONLY: show the human a list of epics that would be affected. NOT for automatic skipping.

**AC-3:** Interactive mode (GatesEnabled=true): emergency gate displayed with diagnostic bundle: "All automatic recovery exhausted. Diagnostics: [bundle]. Affected epics: [list]. Options: [R]etry / [E]dit task / [S]top run".

**AC-4:** Non-interactive mode (GatesEnabled=false): save diagnostic bundle to `.ralph/escalation-halt.json`, stop run with exit code and message "Escalation exhausted for task: <name>. See .ralph/escalation-halt.json".

**AC-5:** `escalationHalt` action (NOT `escalationSkip`) — task is NEVER skipped.

**AC-6:** Given ralph crash during escalation, when ralph restarts, then TaskEscalation state is recovered — WasRewritten, ErrorInjectionRetries are not lost.

**AC-7:** Persistence: `.ralph/escalation-state.json` (marshal TaskEscalation per-task map).

**AC-8:** Minimum persisted: WasRewritten and ErrorInjectionRetries — prevents double Step 1 after crash.

**AC-9:** Tests: verify halt triggered (not skip!), diagnostic bundle content, gate prompt in interactive, exit in non-interactive, crash -> restart -> state recovered.

## Tasks / Subtasks

- [x] Task 1: Implement DiagnosticBundle builder (AC: #1, #2)
  - [x] 1.1 Define `DiagnosticBundle` struct in `runner/escalation.go`: TaskText, VerifyOutput, LearningsExcerpt, EscalationHistory []EscalationStep, AffectedEpics []string
  - [x] 1.2 Define `EscalationStep` struct: StepName string, Action string, Result string (e.g., {StepName: "Step 1: Error Injection", Action: "retry x2", Result: "still stuck"})
  - [x] 1.3 Add `EscalationHistory []EscalationStep` field to `TaskEscalation` struct — each handler appends its step before returning
  - [x] 1.4 Implement `buildDiagnosticBundle(ctx, cfg, taskEsc, affectedEpics) DiagnosticBundle` helper
  - [x] 1.5 Gather: RunVerifyCommand output, getLearningsContent (truncated to ~50 lines excerpt), escalation history from taskEsc
  - [x] 1.6 For affected epics: call `plan.CascadeSkip(dag, epicID)` — BUT only when DAG is available (interleaved mode). In standalone runner mode (no DAG), AffectedEpics = empty
  - [x] 1.7 Note: CascadeSkip here is READ-ONLY — do NOT modify waveResults or skip any task
- [x] Task 2: Implement Step 5 halt handler (AC: #3, #4, #5)
  - [x] 2.1 In `runner/escalation.go`, add or modify handler that returns escalationHalt — this is already the behavior of handleEpicRegen when max reached
  - [x] 2.2 The CALLER of handleEpicRegen/handleSpinning/handleStuck receives escalationHalt
  - [x] 2.3 In each callsite in runner.go that receives escalationHalt, build diagnostic bundle and invoke Step 5 logic
  - [x] 2.4 **Interactive path (GatesEnabled=true):**
    - Format diagnostic bundle as human-readable text
    - Show emergency gate prompt with R/E/S options (Retry/Edit/Stop)
    - On Retry: reset escalation counters, restart task execution
    - On Edit task: (future) allow manual task editing — for now, same as Retry with feedback injection
    - On Stop: return error to stop run cleanly
  - [x] 2.5 **Non-interactive path (GatesEnabled=false):**
    - Marshal DiagnosticBundle to JSON
    - Write to `.ralph/escalation-halt.json` in project root
    - Return error: `fmt.Errorf("runner: escalation exhausted for task %q: see .ralph/escalation-halt.json", taskName)`
  - [x] 2.6 CRITICAL: do NOT call SkipTask — task is NEVER skipped (R-2)
- [x] Task 3: Wire escalationHalt handling at all callsites (AC: #5)
  - [x] 3.1 BLOCKER handler (~line 1252): replace `_ = action // TODO` with proper escalationHalt handling (build bundle, invoke Step 5)
  - [x] 3.2 STUCK handler (~line 1356): add escalationHalt case to handleStuck result handling
  - [x] 3.3 SPINNING handler (~line 1836): replaced old SkipTask-based gate with handleHalt call
  - [x] 3.4 EXHAUSTED handler (Story 24.3 integration): add escalationHalt case
  - [x] 3.5 Each callsite: build DiagnosticBundle, then dispatch to interactive/non-interactive Step 5 logic
  - [x] 3.6 Extract common Step 5 logic into helper: `(r *Runner) handleHalt(ctx, taskEsc) error` to avoid code duplication across 4 callsites
- [x] Task 4: Implement TaskEscalation persistence (AC: #6, #7, #8)
  - [x] 4.1 Define persistence format: `map[string]*TaskEscalation` keyed by task hash (TaskHash function already exists)
  - [x] 4.2 Implement `SaveEscalationState(projectRoot string, state map[string]*TaskEscalation) error` — marshal to JSON, write to `.ralph/escalation-state.json`
  - [x] 4.3 Implement `LoadEscalationState(projectRoot string) (map[string]*TaskEscalation, error)` — read JSON, unmarshal. Missing file -> empty map (not error)
  - [x] 4.4 Persist minimum: WasRewritten, ErrorInjectionRetries, DiagnosticDone, DiagnosticContinueCount, EscalationHistory
  - [x] 4.5 Call persistEscalation after each escalation handler completes (BLOCKER, STUCK, EXHAUSTED, SPINNING)
  - [x] 4.6 Call LoadEscalationState at task start: if existing state for this task's hash -> restore TaskEscalation fields
  - [x] 4.7 On task completion (clean): removeEscalation removes entry from state map
  - [x] 4.8 Path: `filepath.Join(cfg.ProjectRoot, ".ralph", "escalation-state.json")`
  - [x] 4.9 Ensure `.ralph/` directory exists (os.MkdirAll in SaveEscalationState)
- [x] Task 5: Format diagnostic bundle for gate prompt (AC: #3)
  - [x] 5.1 Implement `formatDiagnosticBundle(bundle DiagnosticBundle) string` — human-readable text
  - [x] 5.2 Format: "Task: <text>\n\nVerify Output:\n<output>\n\nEscalation History:\n<steps>\n\nAffected Epics:\n<list>\n\nLearnings Excerpt:\n<excerpt>"
  - [x] 5.3 Gate prompt: "All automatic recovery exhausted.\n\n<formatted bundle>\n\nOptions: [R]etry / [E]dit task / [S]top run"
  - [x] 5.4 Truncate long fields (verify output: 2000 chars max, learnings: 50 lines max, task text: 500 chars max) for readability
- [x] Task 6: Write tests (AC: #9)
  - [x] 6.1 `TestDiagnosticBundle_ContainsAllFields`: build bundle -> verify task, verify output, history all present
  - [x] 6.2 `TestFormatDiagnosticBundle_ContainsAllSections`: verify formatted output includes all sections
  - [x] 6.3 `TestHandleHalt_Interactive_GateShown`: GatesEnabled=true, escalationHalt -> gate prompt shown with diagnostic bundle
  - [x] 6.4 `TestHandleHalt_Interactive_RetryResetsLadder`: gate Retry -> escalation counters reset
  - [x] 6.5 `TestHandleHalt_Interactive_StopCleanExit`: gate Stop -> error returned
  - [x] 6.6 `TestHandleHalt_NonInteractive_SavesJSON`: GatesEnabled=false -> .ralph/escalation-halt.json written
  - [x] 6.7 `TestHandleHalt_NonInteractive_ReturnsError`: error message contains task name and file path
  - [x] 6.8 `TestEscalationStep_JSONTags`: verify JSON serialization tags
  - [x] 6.9 `TestEscalationPersistence_SaveLoad`: roundtrip test — save state, load state, fields match
  - [x] 6.10 `TestEscalationPersistence_MissingFile`: no file -> empty map, no error
  - [x] 6.11 `TestEscalationPersistence_CrashRecovery`: save state -> "crash" -> load -> fields preserved
  - [x] 6.12 `TestEscalationPersistence_TaskCompletion`: complete task -> entry removed from state
  - [x] 6.13 `TestHandleHalt_Interactive_RetryWithFeedback`: retry with feedback injection verified

## Dev Notes

### Architecture & Design Context

**Step 5 = the LAST step of the escalation ladder.** When ALL automatic recovery (Steps 0-4) fails, the system STOPS and asks for human help. This is the fundamental difference from the old design where tasks could be silently skipped — R-2 mandates that no task is ever permanently skipped.

**escalationHalt is already the action returned by handleEpicRegen** when max regen reached (line 601) or regen fails (line 650). Story 25.5 wires the CALLER behavior for this action across all 4 trigger points (BLOCKER, STUCK, SPINNING, EXHAUSTED).

**DiagnosticBundle = context for the human.** Contains everything needed to understand why the task failed and make an informed decision. The CascadeSkip BFS is called for INFORMATION only — to show which downstream epics would be affected. It does NOT modify waveResults or skip anything.

**Interactive vs Non-interactive split:**
- **Interactive (GatesEnabled=true):** Human sees the diagnostic bundle + affected epics + R/E/S gate. This is similar to existing emergency gates but with much richer context.
- **Non-interactive (GatesEnabled=false):** Bundle is saved to `.ralph/escalation-halt.json` and the run stops with an error. The human can examine the file offline and decide what to do.

**TaskEscalation persistence is a crash-safety feature.** Without it, a crash during Steps 1-2 loses the escalation progress — on restart, the system re-runs Step 1 (error injection) even if it already failed twice. Persisting WasRewritten and ErrorInjectionRetries prevents this duplication.

**handleHalt helper for DRY.** All 4 callsites (BLOCKER, STUCK, SPINNING, EXHAUSTED) need the same Step 5 logic when escalationHalt is received: build diagnostic bundle -> interactive gate / non-interactive JSON. Extract into `(r *Runner) handleHalt(ctx, taskEsc, taskText) error`.

### Gate Prompt Design

```
=== ESCALATION EXHAUSTED ===

Task: <task text (truncated)>

Verify Output:
<verify command output>

Escalation History:
- Step 1 (Error Injection): 2 retries, still stuck
- Step 2 (Haiku Rewrite): task rewritten, new approach
- Step 3 (Epic Regen): epic regenerated, 1 attempt
- Step 5 (Halt): all steps exhausted

Affected Epics (cascade):
- epic-auth (depends on epic-core)
- epic-api (depends on epic-auth)

Learnings Excerpt:
<first 50 lines of LEARNINGS.md>

What to do?
[R]etry - Reset escalation, retry from Step 1
[E]dit  - Inject feedback and retry
[S]top  - Stop run (exit code)
```

### Persistence Design

```json
// .ralph/escalation-state.json
{
  "version": 1,
  "tasks": {
    "abc123def": {
      "was_rewritten": true,
      "error_injection_retries": 2,
      "diagnostic_done": true,
      "diagnostic_continue_count": 1,
      "escalation_history": [
        {"step": "Step 1", "action": "retry x2", "result": "still stuck"}
      ]
    }
  }
}
```

Key = TaskHash(taskText) — same hash function used by metrics. This allows matching across restarts even if task text position changes in the file.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/escalation.go` | Add DiagnosticBundle, EscalationStep structs | ~30 LOC |
| `runner/escalation.go` | Add EscalationHistory field to TaskEscalation | 1 line + JSON tags |
| `runner/escalation.go` | Add buildDiagnosticBundle, formatDiagnosticBundle helpers | ~40 LOC |
| `runner/escalation.go` | Add SaveEscalationState, LoadEscalationState functions | ~40 LOC |
| `runner/runner.go` | Add handleHalt method on Runner | ~50 LOC: bundle + interactive/non-interactive dispatch |
| `runner/runner.go` | Wire escalationHalt at BLOCKER callsite (~line 1252) | Replace `_ = action // TODO` |
| `runner/runner.go` | Wire escalationHalt at STUCK callsite (~line 1356) | Add halt case |
| `runner/runner.go` | Enhance escalationHalt at SPINNING callsite (~line 1836) | Add diagnostic bundle to existing gate |
| `runner/runner.go` | Wire escalationHalt at EXHAUSTED callsite (Story 24.3) | Add halt case |
| `runner/runner.go` | Add LoadEscalationState at task start, SaveEscalationState after handlers | Persistence integration |
| `runner/escalation_test.go` | Add 13 test scenarios | Unit + integration tests |

### Project Structure Notes

- `escalationHalt` constant already exists (line 58) — no new action needed
- `TaskHash` function already exists in runner/ — reuse for persistence key
- `plan.CascadeSkip(dag, epicID)` is in plan/cascade.go — runner/ doesn't import plan/. For affected epics in standalone mode: skip cascade info (empty). For interleaved mode: the wave loop in cmd/ralph/plan.go handles cascading. Runner's Step 5 provides basic diagnostic info without DAG access.
- `.ralph/` directory: check existence with os.MkdirAll before writing
- Emergency gate pattern: EmergencyGatePromptFn on Runner — already injectable, trackingGatePrompt for tests
- Exit code for non-interactive halt: use existing `config.ExitCodeError{Code: exitPartial}` or define new exit code
- `os.WriteFile` for escalation-halt.json: runner/ is allowed to write to `.ralph/` (operational files, not plan/)

### Critical Patterns

- **NEVER call SkipTask on escalationHalt:** This is the core of R-2. The task remains open. The run stops (non-interactive) or the human decides (interactive). But the task is never marked as done or skipped.
- **CascadeSkip for INFO only:** In runner/ context, we don't have DAG access. For the diagnostic bundle, provide what we know: task text, verify output, escalation history. The affected epics list is a nice-to-have for interleaved mode only.
- **handleHalt must be idempotent:** If called multiple times (e.g., BLOCKER then STUCK for same task), it should work correctly. The diagnostic bundle just reflects the latest state.

## Dev Agent Record

### Modified Files
- `runner/escalation.go` — EscalationStep, DiagnosticBundle structs; JSON tags on TaskEscalation; buildDiagnosticBundle, formatDiagnosticBundle; SaveEscalationState, LoadEscalationState; escalationStatePath, escalationHaltPath helpers
- `runner/runner.go` — handleHalt method; persistEscalation, removeEscalation helpers; SPINNING callsite replaced (old SkipTask-based gate → handleHalt); BLOCKER/STUCK/EXHAUSTED callsites wired with EscalationHistory append + handleHalt; LoadEscalationState at task start; removeEscalation at task completion; removed unused reviewCycleLoop label; fixed 3 sed artifacts (leading `t` on lines)
- `runner/escalation_test.go` — 13 new test functions for Story 25.5: DiagnosticBundle, formatDiagnosticBundle, handleHalt (interactive/non-interactive), persistence (save/load/crash recovery/task completion), EscalationStep JSON tags, retry with feedback
- `runner/runner_test.go` — Updated 6 existing tests to reflect R-2 (no skip): MaxReviewCyclesExhausted (expect error), EmergencyGateReviewRetry (new text format), EmergencyGateReviewSkip (expect error), EmergencyGateReviewQuit (new error prefix), WorktreeChangesPreventStuck (accept halt error), SpinningCounterReset (expect error)

### Test Results
- All 13 new tests PASS
- All existing runner/ tests PASS (6 updated for R-2 behavior change)
- All project tests PASS (`go test ./...`)
- **Persistence write after EVERY handler:** Not just on halt — save after every handleStuck/handleSpinning/handleExhausted so crash at any point preserves progress.
- **Persistence load at task start:** Before the review cycle loop, check if there's persisted state for this task hash. If yes, restore TaskEscalation. This makes the task "remember" its escalation progress across crashes.
- **Task completion cleanup:** When a task completes (clean review) or is halted, remove its entry from escalation-state.json. Don't accumulate stale entries.
- **EscalationHistory append in handlers:** Each handler appends an EscalationStep before returning. handleStuck: "Step 1: Error Injection, retries: N". handleRewrite: "Step 2: Rewrite". handleEpicRegen: "Step 3: Epic Regen". This gives Step 5 full context of what was tried.
- **Gate options R/E/S (not R/S/A):** Intentionally different from existing emergency gate (R/S/A = Retry/Skip/Abort). Here: Retry/Edit/Stop. No Skip option — R-2 compliance.
- **escalation-halt.json overwrite on each halt:** If multiple tasks halt, each overwrites the file with the latest bundle. Consider appending or using task-keyed filenames for multiple halts — but for MVP, overwrite is simpler.

### Testing Approach

- **DiagnosticBundle construction:** Provide mock context (task text, verify output, history) -> verify all fields present and correctly formatted.
- **handleHalt interactive test:** Inject trackingGatePrompt -> verify prompt text contains diagnostic bundle content -> verify gate options are R/E/S.
- **handleHalt non-interactive test:** Use t.TempDir() -> verify escalation-halt.json written -> unmarshal and verify content -> verify error returned with task name.
- **Persistence roundtrip:** Save state with known fields -> load -> compare. Test missing file -> empty map. Test corrupt file -> error handling.
- **Crash recovery simulation:** Save state with WasRewritten=true + ErrorInjectionRetries=2 -> create new Runner (simulating restart) -> load state -> trigger STUCK -> verify handleRewrite called (not handleStuck Step 1) due to WasRewritten=true.
- **R-2 compliance test:** Full escalation path -> verify SkipTask never called, only escalationHalt returned. Use grep on test file to ensure SkipTask not called in halt tests.
- **4-callsite table test:** Table-driven test with scenarios for BLOCKER, STUCK, SPINNING, EXHAUSTED -> all trigger handleHalt -> verify consistent behavior.

### References

- [Source: docs/epics-escalation-ladder.md#Story 25.5] — Full AC and technical notes
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#1470-1507] — Tasks 2.7 (Step 5) + 2.9 (persistence)
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#1594-1599] — AC-GATES-ESCALATION
- [Source: docs/sprint-artifacts/verification-3trigger-design.md#346-361] — Step 5 design
- [Source: runner/escalation.go:58] — escalationHalt constant (already defined)
- [Source: runner/escalation.go:61-71] — TaskEscalation struct (add EscalationHistory, JSON tags)
- [Source: runner/escalation.go:576-676] — handleEpicRegen (returns escalationHalt on max/error)
- [Source: runner/runner.go:1252] — BLOCKER callsite: `_ = action // TODO(24.5)`
- [Source: runner/runner.go:1348-1361] — STUCK callsite (handleStuck result)
- [Source: runner/runner.go:1836-1868] — SPINNING callsite (escalationHalt case with gate)
- [Source: runner/runner.go:998] — Task start (persistence load point)
- [Source: plan/cascade.go:9] — CascadeSkip (info-only for affected epics)
- [Source: runner/runner.go:2370] — TaskHash function (persistence key)
- [Source: docs/sprint-artifacts/24-5-step3-integration-handleepicregen.md] — handleEpicRegen implementation (returns escalationHalt)
- [Source: docs/sprint-artifacts/25-2-cascade-skip-integration-wave-loop.md] — CascadeSkip integration (reference)
- [Source: docs/sprint-artifacts/23-5-spinning-trigger-integration.md] — SPINNING trigger (escalationHalt wiring)
- [Source: docs/sprint-artifacts/24-3-step0-exhausted-trigger-handleexhausted.md] — EXHAUSTED trigger (escalationHalt wiring)

## Dev Agent Record

### Context Reference
- Story 25.5: Step 5 Halt + Diagnostic Bundle + Human Gate + TaskEscalation Persistence

### Agent Model Used

{{agent_model_name_version}}

### Debug Log References

### Completion Notes List

### File List
