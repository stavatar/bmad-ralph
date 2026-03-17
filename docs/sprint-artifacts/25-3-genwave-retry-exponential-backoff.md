# Story 25.3: GenWave Retry + Exponential Backoff

Status: review

## Story

As a ralph operator,
I want GenWave to retry on transient errors with backoff,
So that API timeouts don't kill the entire interleaved run (F-3).

## Acceptance Criteria

**AC-1:** Given genWave() is called in runInterleaved, when genWave fails (API timeout, rate limit), then retry up to `opts.MaxRetries` times (default 1 = no retry, just the initial attempt).

**AC-2:** Exponential backoff between retries: 1s, 2s, 4s...

**AC-3:** Log: "[wave-%d] GenWave retry %d/%d, backoff %v"

**AC-4:** On final fail -> return error (as before).

**AC-5:** Test: mock genWave fails 1x then succeeds -> retry works; all retries fail -> error returned.

## Tasks / Subtasks

- [ ] Task 1: Add retry loop around genWave call (AC: #1, #2, #3, #4)
  - [ ] 1.1 In `cmd/ralph/plan.go` (~line 672-690), wrap genWave call in retry loop
  - [ ] 1.2 Loop: `for attempt := 0; attempt <= opts.MaxRetries; attempt++`
  - [ ] 1.3 On success: break out of retry loop
  - [ ] 1.4 On error + more retries left: log retry info, sleep with backoff, continue
  - [ ] 1.5 On error + last attempt: return error as before
  - [ ] 1.6 Backoff formula: `time.Duration(1<<uint(attempt)) * time.Second` (1s, 2s, 4s, 8s...)
  - [ ] 1.7 Use injectable sleep function for testability (same pattern as runner)
- [ ] Task 2: Make sleep injectable for testing (AC: #5)
  - [ ] 2.1 Add `sleepFn func(time.Duration)` parameter or field accessible to retry logic
  - [ ] 2.2 Default: `time.Sleep`
  - [ ] 2.3 In tests: use `trackingSleep` that records durations without actually sleeping
- [ ] Task 3: Write tests (AC: #5)
  - [ ] 3.1 `TestGenWaveRetry_FailThenSucceed`: genWave fails 1x, succeeds 2nd -> no error, retry count verified
  - [ ] 3.2 `TestGenWaveRetry_AllFail`: MaxRetries=2, all 3 attempts fail -> error returned with correct wrapping
  - [ ] 3.3 `TestGenWaveRetry_ExponentialBackoff`: trackingSleep captures [1s, 2s, 4s] pattern
  - [ ] 3.4 `TestGenWaveRetry_MaxRetriesZero`: MaxRetries=0 -> no retry (single attempt), error on fail
  - [ ] 3.5 `TestGenWaveRetry_LogMessage`: verify log contains "[wave-N] GenWave retry X/Y"

## Dev Notes

### Architecture & Design Context

**Minimal change to existing code.** The retry loop wraps the existing `genWave()` call at line 672-690 in `cmd/ralph/plan.go`. The genWave function signature doesn't change — the retry is purely at the call site.

**MaxRetries reuse:** The existing `opts.MaxRetries` field (from PlanMaxRetries config, default 1) is reused. Default 1 means 1 retry beyond initial attempt = 2 total attempts. This is sufficient for transient API errors without adding a separate config field. Separate field = Phase 2 (Growth backlog).

**Injectable sleep pattern:** The runner package already uses injectable sleep (e.g., `trackingSleep` in test helpers). Apply the same pattern here for the plan.go retry loop. Options:
1. Pass `sleepFn` as a field on the struct/options used by runInterleaved
2. Package-level variable (simpler but less clean)
3. Wrap in a retryGenWave helper function with sleepFn parameter

**Backoff formula:** `1 << uint(attempt)` gives 1, 2, 4, 8... seconds. For attempt=0 first retry: 1s. For attempt=1 second retry: 2s. Cap at some reasonable maximum (e.g., 30s) if many retries configured.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `cmd/ralph/plan.go` | Add retry loop around genWave call (lines 672-690) | Wrap existing code, don't restructure |
| `cmd/ralph/plan_test.go` | Add 5 test scenarios for retry behavior | Mock genWave, trackingSleep |

### Project Structure Notes

- `cmd/ralph/` owns execution policy — retry logic belongs here, not in `plan/`
- Error wrapping: `fmt.Errorf("ralph: interleaved: wave %d: genWave retry exhausted: %w", waveNum, lastErr)`
- Log format consistent with existing pattern: `log.Info("wave gen retry", "wave", waveNum, "attempt", attempt, "max", opts.MaxRetries)`

### Critical Patterns

- **Context cancellation:** Check `ctx.Err()` before each retry — don't retry if context is cancelled
- **Error classification:** Ideally only retry on transient errors (timeout, rate limit), not on permanent errors (invalid config). For MVP: retry all errors (simple). Smarter classification = Growth.
- **Sleep between retries, not before first attempt:** The first genWave call has no sleep. Sleep only between retry attempts.
- **trackingSleep in tests:** Record actual durations passed to sleep, verify exponential pattern without real waiting

### References

- [Source: docs/epics-escalation-ladder.md#Story 25.3] — Full AC and technical notes
- [Source: cmd/ralph/plan.go:672-690] — Current genWave call site (wrap with retry)
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#F-3] — GenWave retry FR
- [Source: runner/test_helpers_test.go] — trackingSleep pattern (existing)
- [Source: config/config.go:60] — PlanMaxRetries field (reused for retry count)

## Dev Agent Record

### Context Reference
- Story 25.3: GenWave Retry + Exponential Backoff (F-3)

### Agent Model Used
- claude-opus-4-6

### Debug Log References
- N/A

### Completion Notes List
- Task 1: Retry loop with exponential backoff wrapping genWave call in cmd/ralph/plan.go
- Task 2: Injectable SleepFn field in interleavedOpts, defaults to time.Sleep
- Task 3: 5 tests covering all AC (fail-then-succeed, all-fail, exponential backoff durations, max-retries-zero, log messages)

### File List
- `cmd/ralph/plan.go` — retry loop, SleepFn field, sleepFn initialization
- `cmd/ralph/plan_test.go` — 5 tests, singleEpicPlanContent fixture, failNTimesGenWave/alwaysFailGenWave/trackingSleepFn helpers
