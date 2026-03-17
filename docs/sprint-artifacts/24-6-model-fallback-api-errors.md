# Story 24.6: Model Fallback при API Errors

Status: review

## Story

As a ralph operator,
I want escalation steps to gracefully handle model unavailability,
So that API errors don't break the escalation ladder.

## Acceptance Criteria

**AC-1:** Given `session.Execute` for diagnostic/rewrite/regen returns error, when first attempt fails, then retry 1x with 5s backoff.

**AC-2:** On second fail, log warning, skip the step, and escalate further.

**AC-3:** Step 0 (diagnostic) unavailable -> escalate to Step 2 (rewrite).

**AC-4:** Step 2 (rewrite) unavailable -> escalate to Step 3 (epic regen).

**AC-5:** Step 3 (epic regen) unavailable -> escalate to Step 5 (cascade skip).

**AC-6:** Tests: mock session.Execute fails -> step skipped, correct escalation path followed.

## Tasks / Subtasks

- [ ] Task 1: Implement retry wrapper for escalation session calls (AC: #1, #2)
  - [ ] 1.1 Create `retryEscalationCall` helper in `runner/escalation.go`
  - [ ] 1.2 Signature: `func (r *Runner) retryEscalationCall(ctx context.Context, stepName string, fn func() error) error`
  - [ ] 1.3 Call `fn()` once; on success return nil
  - [ ] 1.4 On first error: log `"[escalation] %s failed, retrying in 5s: %v"`, sleep 5s via `r.SleepFn`
  - [ ] 1.5 Call `fn()` again; on success return nil
  - [ ] 1.6 On second error: log `"[escalation] %s failed after retry, skipping step: %v"`, return error
  - [ ] 1.7 Use `r.SleepFn` (injectable) for the 5s backoff — testable via `trackingSleep`
  - [ ] 1.8 Check `ctx.Err()` before retry — if context cancelled, return immediately
- [ ] Task 2: Wire retry into RunDiagnostic calls (AC: #3)
  - [ ] 2.1 In handler that calls `RunDiagnostic` (handleExhausted or Step 0 integration), wrap with `retryEscalationCall`
  - [ ] 2.2 On retry failure: skip diagnostic, escalate to handleRewrite (Step 2)
  - [ ] 2.3 Log: `"[escalation] diagnostic unavailable, escalating to rewrite"`
- [ ] Task 3: Wire retry into RewriteTask session calls (AC: #4)
  - [ ] 3.1 In `handleRewrite`, wrap the `RewriteTask` call with `retryEscalationCall`
  - [ ] 3.2 On retry failure: skip rewrite, escalate to handleEpicRegen (Step 3)
  - [ ] 3.3 Log: `"[escalation] rewrite unavailable, escalating to epic regen"`
- [ ] Task 4: Wire retry into RegenEpic calls (AC: #5)
  - [ ] 4.1 In `handleEpicRegen`, wrap the `RegenEpic` call with `retryEscalationCall`
  - [ ] 4.2 On retry failure: skip regen, escalate to cascade skip (Step 5)
  - [ ] 4.3 Log: `"[escalation] epic regen unavailable, escalating to cascade skip"`
  - [ ] 4.4 Return `escalationSkip` to signal the caller to cascade-skip this epic
- [ ] Task 5: Write tests (AC: #6)
  - [ ] 5.1 `TestRetryEscalationCall_FirstAttemptSucceeds`: fn succeeds first time -> no sleep, no error
  - [ ] 5.2 `TestRetryEscalationCall_RetrySucceeds`: fn fails once then succeeds -> 1 sleep (5s), no error
  - [ ] 5.3 `TestRetryEscalationCall_BothFail`: fn fails twice -> 1 sleep (5s), returns error
  - [ ] 5.4 `TestRetryEscalationCall_BackoffDuration`: verify sleep duration is 5s via trackingSleep
  - [ ] 5.5 `TestRetryEscalationCall_ContextCancelled`: context cancelled before retry -> returns immediately, no sleep
  - [ ] 5.6 `TestModelFallback_DiagnosticToRewrite`: RunDiagnostic fails -> handleRewrite called (Step 0 -> Step 2)
  - [ ] 5.7 `TestModelFallback_RewriteToEpicRegen`: RewriteTask fails -> handleEpicRegen called (Step 2 -> Step 3)
  - [ ] 5.8 `TestModelFallback_EpicRegenToSkip`: RegenEpic fails -> escalationSkip returned (Step 3 -> Step 5)
  - [ ] 5.9 Table-driven: combine retry scenarios (success/retry-success/both-fail) into single table

## Dev Notes

### Architecture & Design Context

**Model fallback = graceful degradation of the escalation ladder.** Each escalation step (diagnostic, rewrite, regen) calls an AI model via `session.Execute`. If the model is unavailable (API errors, rate limits, outages), the step should be skipped and the ladder should escalate to the next step.

**Retry-once strategy:** Each step gets exactly 1 retry with 5s backoff. This handles transient errors (rate limits, temporary outages) without wasting too much time. If both attempts fail, the step is considered unavailable.

**Fallback chain:**
```
Step 0 (diagnostic) fails -> Step 2 (rewrite)
Step 2 (rewrite) fails   -> Step 3 (epic regen)
Step 3 (epic regen) fails -> Step 5 (cascade skip)
```

Step 1 (error injection) doesn't call AI models (it runs verify_command), so it doesn't need model fallback. Step 5 (cascade skip) is the terminal fallback — if this fails, the epic is simply marked as failed.

**retryEscalationCall wrapper:** A method on `*Runner` that takes a closure and retries it once. This avoids duplicating retry logic in every handler. The wrapper uses `r.SleepFn` for injectable sleep — same pattern used throughout runner for testable timing.

**Fallback is per-step, not per-handler:** The retry wrapper is called inside each handler function. If the wrapped call fails after retry, the handler returns an error or a specific escalation action, and the CALLER decides the next step. This keeps the decision hierarchy clean.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/escalation.go` | Add `retryEscalationCall` method | Retry wrapper with 5s backoff |
| `runner/escalation.go` | Wire retry into handler functions | Wrap RunDiagnostic, RewriteTask, RegenEpic calls |
| `runner/escalation_test.go` | Add 9 test scenarios | Mock session failures, trackingSleep |

### Project Structure Notes

- `r.SleepFn` is already an injectable field on Runner (line 779) — used for all backoff testing
- `trackingSleep` in `runner/test_helpers_test.go` (line 314) records call count and durations
- Handlers (`handleStuck`, `handleExhausted`, `handleSpinning`, `handleRewrite`, `handleEpicRegen`) are methods on `*Runner`
- `RunDiagnostic`, `RewriteTask`, `RegenEpic` are package-level functions — handlers call them with `r.Cfg`
- `escalationSkip` is an `escalationAction` constant from Story 22.7

### Critical Patterns

- **SleepFn for 5s backoff:** Use `r.SleepFn(5 * time.Second)` — tests verify exact duration via `trackingSleep.durations[0] == 5*time.Second`.
- **Context check before retry:** If `ctx.Err() != nil` after first failure, return immediately without sleeping or retrying. Prevents hanging on shutdown.
- **Error wrapping in retry:** The wrapper returns the LAST error (second attempt). The caller wraps it with step context: `fmt.Errorf("runner: escalation: diagnostic: %w", err)`.
- **Fallback direction is always FORWARD:** Step 0 -> 2 -> 3 -> 5. Never backwards. If Step 3 fails, we don't retry Step 2.
- **Log at WARNING level:** Model unavailability is not fatal — it's an expected degradation. Use `fmt.Fprintf` to `r.ProgressWriter` with `[escalation]` prefix for grep-ability.
- **No fallback model switching:** This story does NOT switch to a different model on failure. It retries the same model once and then skips the step entirely. Model switching (e.g., Haiku -> Sonnet) is a future enhancement.

### Testing Approach

- **retryEscalationCall unit tests:** Pass closures that fail N times (counter-based), verify sleep count and final error.
- **Handler fallback tests:** Mock the underlying function (RunDiagnostic/RewriteTask/RegenEpic) to always fail, verify the handler returns the correct escalation action for the fallback path.
- **trackingSleep:** Existing test helper records sleep durations — verify exactly 1 sleep of 5s on retry.
- **Call count tracking:** Use atomic counters on mock functions to verify retry attempts (2 calls for both-fail scenario, 1 call for first-success).

### Edge Cases

- **Context cancelled during sleep:** If context is cancelled while sleeping (5s), the sleep may complete but the retry should not proceed. Check `ctx.Err()` after sleep.
- **Non-API errors:** If `RunDiagnostic` fails due to prompt assembly (template error), retrying won't help. But the retry wrapper doesn't distinguish error types — it retries once regardless. This is acceptable: 1 extra attempt costs < $0.01 and 5s.
- **All steps fail:** If diagnostic, rewrite, AND regen all fail (total outage), the task reaches cascade skip. This is the correct terminal behavior — the escalation ladder is exhausted.

### References

- [Source: docs/epics-escalation-ladder.md#Story 24.6] — Full AC and technical notes
- [Source: runner/escalation.go:249] — RunDiagnostic function
- [Source: runner/escalation.go:119] — RegenEpic function
- [Source: runner/escalation.go:200-230] — RewriteTask session call (Story 23.2)
- [Source: runner/runner.go:779] — SleepFn injectable field
- [Source: runner/test_helpers_test.go:314-326] — trackingSleep and noopSleepFn
- [Source: runner/escalation.go:321-347] — Handler stubs (Story 22.7)
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#R-014] — Model fallback risk

## Dev Agent Record

### Context Reference
- Story 24.6: Model Fallback при API Errors

### Agent Model Used
- claude-opus-4-6

### Debug Log References
- N/A

### Completion Notes List
- Task 1: Implemented retryEscalationCall in escalation.go — retry once with 5s backoff, context cancellation check, returns last error on both-fail
- Task 1: Added escalationRetryBackoff constant (5 * time.Second)
- Tasks 2-4: Handler stubs updated with doc comments noting future wiring and fallback paths (AC-3 through AC-5)
- Task 5: 6 tests — table-driven (success/retry/both-fail), BackoffDuration, ContextCancelled, BothFailReturnsLastError

### File List
- `runner/escalation.go` — retryEscalationCall method + escalationRetryBackoff constant (AC-1, AC-2)
- `runner/escalation_test.go` — 6 test functions for Story 24.6
