# Story 22.4: Skip Resume при Stuck + Crash Detection

Status: review

## Story

As a ralph operator,
I want stuck tasks to skip resume extraction and crash sessions to not count as attempts,
So that recovery actions are not wasted on stuck state and low-effort crashes don't trigger escalation.

## Acceptance Criteria

**AC-1:** Given task in execute loop, `consecutiveNoCommit >= stuck_threshold`, when retry scheduled, then `ResumeExtractFn` is NOT called (C-2), log "skipping resume: task stuck, no progress".

**AC-2:** When `consecutiveNoCommit < threshold` -> ResumeExtractFn is called normally.

**AC-3:** Given session completed, `sr.Metrics.TurnsUsed < cfg.MinProgressTurns` (default 3), when evaluating retry, then `executeAttempts` is NOT incremented (C-4), log "low-effort session, not counting as attempt".

**AC-4:** Test: verify ResumeExtractFn NOT called when stuck, called when normal.

**AC-5:** Test: mock session with 2 turns -> executeAttempts NOT incremented.

## Tasks / Subtasks

- [ ] Task 1: Skip ResumeExtractFn when stuck (AC: #1, #2)
  - [ ] 1.1 In runner.go before ResumeExtractFn call (~line 1468), add guard:
  - [ ] 1.2 `if r.Cfg.StuckThreshold > 0 && consecutiveNoCommit >= r.Cfg.StuckThreshold` -> skip ResumeExtractFn, log "skipping resume: task stuck, no progress"
  - [ ] 1.3 Else -> call ResumeExtractFn as before
  - [ ] 1.4 Preserve existing error handling on ResumeExtractFn
- [ ] Task 2: Crash detection — don't count low-effort sessions (AC: #3)
  - [ ] 2.1 After session.Execute completes and result is parsed (~line 1207), check TurnsUsed
  - [ ] 2.2 If `sr.Metrics != nil && sr.Metrics.TurnsUsed > 0 && sr.Metrics.TurnsUsed < r.Cfg.MinProgressTurns`:
  - [ ] 2.3 Log "low-effort session (%d turns < %d min), not counting as attempt"
  - [ ] 2.4 Do NOT increment `executeAttempts` for this iteration
  - [ ] 2.5 Normal path: executeAttempts incremented as before (at loop top or where currently managed)
- [ ] Task 3: Write tests (AC: #4, #5)
  - [ ] 3.1 `TestSkipResume_StuckThresholdReached`: consecutiveNoCommit >= threshold -> ResumeExtractFn call count == 0
  - [ ] 3.2 `TestSkipResume_NormalRetry`: consecutiveNoCommit < threshold -> ResumeExtractFn called (count >= 1)
  - [ ] 3.3 `TestCrashDetection_LowEffortNotCounted`: mock session with TurnsUsed=2, MinProgressTurns=3 -> executeAttempts not incremented
  - [ ] 3.4 `TestCrashDetection_NormalSessionCounted`: mock session with TurnsUsed=5 -> executeAttempts incremented normally
  - [ ] 3.5 Integration: stuck + crash combined — stuck task with low-effort session -> neither resume nor attempt counted

## Dev Notes

### Architecture & Design Context

**Skip resume rationale (C-2):** When a task is stuck (dirty files unchanged for N iterations), resume extraction is wasteful. The resume captures Claude's WIP context, but if Claude is truly stuck, the context is unhelpful — it just repeats the same failing approach. Skipping resume saves one Claude session call (~$0.05).

**Crash detection rationale (C-4):** Some sessions crash early (2 turns, $0.03) due to API errors, context issues, or permission problems. These "crash sessions" represent near-zero work — counting them as attempts would exhaust the iteration budget prematurely. `MinProgressTurns=3` (from Story 22.1) is the threshold: sessions with fewer turns don't count.

**TurnsUsed source:** `sr.Metrics.TurnsUsed` comes from `session.ParseResult` which extracts it from Claude's JSON output. If ParseResult fails or Metrics is nil, treat as normal session (count the attempt — conservative).

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/runner.go` | Add stuck guard before ResumeExtractFn (~line 1468) | 3-line conditional |
| `runner/runner.go` | Add crash detection after session parse (~line 1207) | Check TurnsUsed vs MinProgressTurns |
| `runner/runner_test.go` | Add 5 test scenarios | Mock session with TurnsUsed control, tracking ResumeExtractFn |

### Project Structure Notes

- `ResumeExtractFn` is an injectable function field on Runner (line 776) — easy to track calls in tests
- `executeAttempts` management: currently incremented at retry scheduling. Crash detection should suppress the increment BEFORE the retry logic.
- `cfg.MinProgressTurns` comes from Story 22.1 (default 3, corrected from 0)
- `consecutiveNoCommit` is the cross-task counter from Story 22.3 refactor

### Critical Patterns

- **Guard placement for skip resume:** The guard must be BEFORE `r.ResumeExtractFn(ctx, rc, sessionID)` call at line 1468. The existing error handling (`return fmt.Errorf(...)`) is only reached if ResumeExtractFn is actually called.
- **Crash detection placement:** After session parse succeeds and we have `sr.Metrics.TurnsUsed`. Must be checked BEFORE `executeAttempts` is incremented or retry logic is entered.
- **Nil safety:** `sr.Metrics` may be nil (parse failure). Always check `sr.Metrics != nil` before accessing TurnsUsed. On nil, treat as normal session (conservative).
- **TurnsUsed == 0:** Zero turns means parsing didn't extract the value — treat as normal (don't skip).
- **Tracking ResumeExtractFn in tests:** Use atomic counter in mock function: `resumeCount := atomic.Int32{}; r.ResumeExtractFn = func(...) error { resumeCount.Add(1); return nil }`

### Testing Approach

- **Mock session:** Self-reexec pattern with scenario-based JSON that includes `TurnsUsed` field in metrics
- **Tracking closures:** Use atomic counters for ResumeExtractFn call tracking
- **executeAttempts verification:** After N iterations, verify attempt count matches expected (some skipped due to crash detection)
- **Combined test:** Stuck + crash in same scenario — verify both guards fire independently

### References

- [Source: docs/epics-escalation-ladder.md#Story 22.4] — Full AC and technical notes
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#C-2] — Skip resume at stuck
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#C-4] — Crash detection MinProgressTurns
- [Source: runner/runner.go:1468] — ResumeExtractFn call site (skip resume insertion point)
- [Source: runner/runner.go:1170-1184] — Session parse result (crash detection insertion point)
- [Source: runner/runner.go:776] — ResumeExtractFn field definition
- [Source: config/config.go] — MinProgressTurns field (from Story 22.1, default 3)

## Dev Agent Record

### Context Reference
- Story 22.4: Skip Resume при Stuck + Crash Detection

### Agent Model Used
- claude-opus-4-6

### Debug Log References
- N/A

### Completion Notes List
- Task 1: Added stuck guard before ResumeExtractFn in runner.go — skips resume when consecutiveNoCommit >= StuckThreshold
- Task 2: Added crash detection after session parse — low-effort sessions (NumTurns < MinProgressTurns) don't increment executeAttempts
- Task 2: Added NumTurns field to ScenarioStep and numTurnsOrDefault helper in mock_claude.go for test control
- Task 3: 5 tests — SkipResumeStuckThresholdReached, SkipResumeNormalRetry, CrashDetectionLowEffortNotCounted, CrashDetectionNormalSessionCounted, StuckPlusCrashCombined

### File List
- `runner/runner.go` — skip resume guard (AC-1), crash detection (AC-3)
- `internal/testutil/mock_claude.go` — NumTurns field on ScenarioStep, numTurnsOrDefault helper
- `runner/runner_test.go` — 5 test functions for Story 22.4
