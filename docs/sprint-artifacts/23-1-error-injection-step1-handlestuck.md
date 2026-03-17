# Story 23.1: Error Injection — Step 1 + handleStuck

Status: review

## Story

As a ralph operator,
I want verify_command errors injected into the execute prompt when a task is stuck,
So that Claude gets objective error feedback and can fix the problem (Step 1).

## Acceptance Criteria

**AC-1:** Given STUCK trigger fired (consecutiveNoCommit >= threshold), `errorInjectionRetries < 2`, when `handleStuck()` is called, then `RunVerifyCommand` runs, output is injected into `appendSysPrompt` with prefix `"[KNOWN ERRORS from verify_command:]"`.

**AC-2:** `errorInjectionRetries++`, `consecutiveNoCommit` resets to 0, return `escalationRetry`.

**AC-3:** Given `errorInjectionRetries >= 2`, when `handleStuck()` is called, then escalate to Step 2 via `handleRewrite()`.

**AC-4:** Given M-2: `taskEsc.WasRewritten == true`, when `handleStuck()` is called again (repeated stuck), then immediately escalate to `handleEpicRegen()` (Step 3), skipping Steps 1-2.

**AC-5:** Given `VerifyCommand` is empty, when Step 1 triggered, then 2 retries with generic feedback (without error injection), or immediately Step 2 (configurable).

**AC-6:** Tests: mock verify_command -> appendSysPrompt contains output, retry count, M-2 fast path.

## Tasks / Subtasks

- [ ] Task 1: Implement `handleStuck` on Runner (AC: #1, #2, #3, #4, #5)
  - [ ] 1.1 Replace stub in runner/escalation.go with full implementation
  - [ ] 1.2 M-2 check first: if `taskEsc.WasRewritten` -> call `r.handleEpicRegen(ctx, taskEsc)`, return result
  - [ ] 1.3 If `taskEsc.ErrorInjectionRetries >= 2` -> call `r.handleRewrite(ctx, taskEsc)`, return result
  - [ ] 1.4 Call `RunVerifyCommand(ctx, r.Cfg)` to get verify output
  - [ ] 1.5 If verify output non-empty: build injection string `"[KNOWN ERRORS from verify_command:]\n" + verifyOutput`
  - [ ] 1.6 If VerifyCommand empty: use generic feedback string
  - [ ] 1.7 Store injection in a field accessible to next session.Execute call (e.g., `r.nextAppendSysPrompt`)
  - [ ] 1.8 `taskEsc.ErrorInjectionRetries++`
  - [ ] 1.9 Reset `consecutiveNoCommit = 0` (passed by pointer or returned as side effect)
  - [ ] 1.10 Return `escalationRetry, nil`
- [ ] Task 2: Wire handleStuck into execute loop (AC: #1)
  - [ ] 2.1 In runner.go stuck detection block (~line 1284), after threshold check
  - [ ] 2.2 Replace or augment existing InjectFeedback with `handleStuck` call
  - [ ] 2.3 Use returned `escalationAction` to decide next step (retry, skip, etc.)
  - [ ] 2.4 Pass `r.lastVerifyOutput` (from Story 22.5) or call RunVerifyCommand inside handleStuck
- [ ] Task 3: Add `nextAppendSysPrompt` mechanism (AC: #1)
  - [ ] 3.1 Add field to Runner or use session Options.AppendSystemPrompt for next iteration
  - [ ] 3.2 Before each session.Execute call, check and consume the pending injection
  - [ ] 3.3 Clear after use (one-shot injection per retry)
- [ ] Task 4: Write tests (AC: #6)
  - [ ] 4.1 `TestHandleStuck_InjectsVerifyOutput`: mock RunVerifyCommand -> appendSysPrompt contains "[KNOWN ERRORS from verify_command:]"
  - [ ] 4.2 `TestHandleStuck_RetriesIncrement`: first call -> ErrorInjectionRetries=1, second -> =2
  - [ ] 4.3 `TestHandleStuck_EscalatesToRewrite`: ErrorInjectionRetries>=2 -> handleRewrite called (tracking counter)
  - [ ] 4.4 `TestHandleStuck_M2FastPath`: WasRewritten=true -> handleEpicRegen called directly
  - [ ] 4.5 `TestHandleStuck_ResetsConsecutiveNoCommit`: verify counter reset to 0
  - [ ] 4.6 `TestHandleStuck_EmptyVerifyCommand`: no verify command -> generic feedback used
  - [ ] 4.7 Integration: full stuck -> inject -> retry cycle with mock session

## Dev Notes

### Architecture & Design Context

**handleStuck is the STUCK trigger entry point** — the first handler called when dirty files don't change for N iterations. It implements Step 1 of the escalation ladder: inject verify_command errors into the next prompt.

**Error injection mechanism:** The verify_command output (test failures, compilation errors) is prepended to Claude's system prompt via `Options.AppendSystemPrompt`. This gives Claude concrete, objective error information instead of the vague "no commit detected" feedback.

**Escalation within handleStuck:**
```
handleStuck called:
  if WasRewritten -> handleEpicRegen (M-2 fast path to Step 3)
  if ErrorInjectionRetries >= 2 -> handleRewrite (Step 2)
  else -> inject errors, retry (Step 1)
```

**M-2 fast path:** If the task was already rewritten (Step 2 was done) and it's stuck AGAIN, Steps 1-2 already failed. Skip directly to Step 3 (epic regen). This prevents wasting time on a task that was already rewritten and still fails.

**AppendSystemPrompt delivery:** `session.Options.AppendSystemPrompt` is a `*string` field. When non-nil, it's passed as `--append-system-prompt` to Claude CLI. The injected errors appear AFTER the main prompt, giving Claude the error context for the next attempt.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/escalation.go` | Replace handleStuck stub with full implementation | Uses RunVerifyCommand, delegates to handleRewrite/handleEpicRegen |
| `runner/runner.go` | Wire handleStuck into stuck detection block (~line 1284) | Replace/augment InjectFeedback |
| `runner/runner.go` | Add nextAppendSysPrompt mechanism | One-shot injection for next session |
| `runner/escalation_test.go` | Add 7 test scenarios | Mock RunVerifyCommand, tracking handleRewrite/handleEpicRegen |

### Project Structure Notes

- handleStuck is a method on `*Runner` (access to Cfg, Metrics, lastVerifyOutput)
- `Options.AppendSystemPrompt` is `*string` — use `&injectionText` to set
- handleRewrite and handleEpicRegen are still stubs at this point (Story 22.7) — handleStuck calls them, they return `escalationRetry, nil`
- consecutiveNoCommit reset: handleStuck returns a signal or the caller resets after the call

### Critical Patterns

- **M-2 check FIRST:** WasRewritten check must be the first thing in handleStuck. If rewrite already happened, don't waste another error injection attempt.
- **One-shot injection:** The appendSysPrompt injection is consumed on the next session.Execute call and cleared. It doesn't persist across multiple retries.
- **Error injection prefix:** `"[KNOWN ERRORS from verify_command:]"` — recognizable prefix for Claude to distinguish from normal prompt content.
- **Generic feedback on empty VerifyCommand:** When no verify command configured, use something like "Task is stuck — no commit in N attempts. Try a fundamentally different approach."
- **Call count tracking in tests:** Use atomic counters for handleRewrite and handleEpicRegen call tracking to verify escalation paths.

### References

- [Source: docs/epics-escalation-ladder.md#Story 23.1] — Full AC and technical notes
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#Step 1] — Error injection ($0)
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#M-2] — WasRewritten fast path
- [Source: runner/runner.go:1284-1295] — Current stuck detection block (integration point)
- [Source: runner/escalation.go] — handleStuck stub (Story 22.7), RunVerifyCommand (Story 22.5)
- [Source: session/session.go:53] — AppendSystemPrompt field (*string)
- [Source: runner/runner.go:769-786] — Runner struct fields

## Dev Agent Record

### Context Reference
- Story 23.1: Error Injection Step 1 + handleStuck

### Agent Model Used
- claude-opus-4-6

### Debug Log References
- N/A

### Completion Notes List
- Task 1: Replaced handleStuck stub in escalation.go with full implementation — M-2 fast path, retry escalation to rewrite at >=2, error injection via verify_command or generic feedback
- Task 2: Wired handleStuck into runner.go stuck detection block — replaced InjectFeedback with handleStuck call, added stuckThisIteration flag for skip-resume guard
- Task 3: Added nextAppendSysPrompt field to Runner + one-shot injection consumption before session.Execute
- Task 4: 6 unit tests in escalation_test.go — InjectsVerifyOutput, RetriesIncrement, EscalatesToRewrite, M2FastPath, EmptyVerifyCommand, M2BeforeRetryCheck
- Updated 7 existing stuck integration tests to verify --append-system-prompt args instead of tasks file content

### File List
- `runner/escalation.go` — handleStuck full implementation (AC-1 through AC-5)
- `runner/runner.go` — nextAppendSysPrompt field, one-shot injection, handleStuck wiring, stuckThisIteration flag, updated skip-resume guard
- `runner/escalation_test.go` — 6 unit tests for handleStuck
- `runner/runner_test.go` — updated 7 stuck integration tests for Story 23.1 behavior
