# Story 22.3: Stuck Detection Refactor

Status: done

## Story

As a ralph operator,
I want stuck detection based on worktree changes, not just commits,
So that tasks with active file modifications are not falsely flagged as stuck (R-1).

## Acceptance Criteria

**AC-1:** Given execute loop in runner.go, headAfter == cycleStartSHA (no commit), when dirty files CHANGED compared to previous snapshot, then `consecutiveNoCommit` is NOT incremented, log "progress detected via worktree changes".

**AC-2:** When dirty files did NOT change -> `consecutiveNoCommit++`, log "no progress detected".

**AC-3:** `prevProgressSnapshot` is initialized before execute loop.

**AC-4:** Snapshot is updated after each check (`prevProgressSnapshot = currentFiles`).

**AC-5:** Existing behavior of InjectFeedback at threshold >= stuck_threshold is preserved.

**AC-6:** Test: mock progressFiles (or real git), verify that dirty file change prevents stuck detection.

## Tasks / Subtasks

- [ ] Task 1: Add `prevProgressSnapshot` variable before execute loop (AC: #3)
  - [ ] 1.1 Add `var prevProgressSnapshot []string` before task loop (~line 971, near `consecutiveNoCommit`)
  - [ ] 1.2 Initialize with first call to `progressFiles(ctx, r.Cfg.ProjectRoot)` before loop start (or leave nil — first iteration will always show "progress" from nil->files)
- [ ] Task 2: Refactor stuck detection block (AC: #1, #2, #4, #5)
  - [ ] 2.1 In the `headAfter == cycleStartSHA` block (~line 1276), BEFORE incrementing consecutiveNoCommit:
  - [ ] 2.2 Call `currentFiles, pfErr := progressFiles(ctx, r.Cfg.ProjectRoot)`
  - [ ] 2.3 If `pfErr != nil` -> log warning, fall through to old behavior (conservative: treat as no progress)
  - [ ] 2.4 If `filesChanged(prevProgressSnapshot, currentFiles)` -> log "progress detected via worktree changes", do NOT increment consecutiveNoCommit
  - [ ] 2.5 Else -> log "no progress detected", increment consecutiveNoCommit as before
  - [ ] 2.6 Update `prevProgressSnapshot = currentFiles` regardless of change detection
  - [ ] 2.7 Preserve existing InjectFeedback + RecordRetry("stuck") logic when threshold is reached
- [ ] Task 3: Write tests (AC: #6)
  - [ ] 3.1 `TestStuckDetection_DirtyFilesChanged_NoIncrement`: mock progressFiles returns different files each call -> consecutiveNoCommit stays 0
  - [ ] 3.2 `TestStuckDetection_DirtyFilesUnchanged_Increment`: mock progressFiles returns same files -> consecutiveNoCommit increments
  - [ ] 3.3 `TestStuckDetection_EmptyToNonEmpty_IsProgress`: nil -> ["file.go"] = progress detected
  - [ ] 3.4 `TestStuckDetection_ThresholdStillFires`: unchanged files for N iterations -> stuck feedback still injected at threshold
  - [ ] 3.5 Integration: full execute loop path with mock session, verify stuck fires only when dirty files unchanged for threshold iterations

## Dev Notes

### Architecture & Design Context

**Core principle R-1:** Multi-iteration model. One task = 5-6 execute iterations is NORMAL. No-commit = NORMAL (Claude is still working). Stuck = ZERO progress (dirty files don't change) for N iterations.

**Current stuck detection (runner.go:1276-1295):** Simply checks if HEAD SHA changed. If not -> increment `consecutiveNoCommit`. This produces false positives when Claude is actively working (creating files, modifying code) but hasn't committed yet.

**Refactored flow:**
```
headAfter == cycleStartSHA (no commit):
  currentFiles = progressFiles(ctx, projectRoot)
  if filesChanged(prevProgressSnapshot, currentFiles):
    log "progress detected"  // DON'T increment
  else:
    log "no progress"
    consecutiveNoCommit++    // STILL stuck
  prevProgressSnapshot = currentFiles
```

**Conservative fallback:** If `progressFiles` fails (git error), fall through to old behavior (increment counter). Better to false-positive on stuck than to miss a genuinely stuck task.

**Dependencies:** Story 22.2 provides `progressFiles()` and `filesChanged()` functions. This story USES them in the execute loop.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/runner.go` | Add `prevProgressSnapshot` before task loop (~line 971) | Near `consecutiveNoCommit` declaration |
| `runner/runner.go` | Refactor stuck detection block (~lines 1276-1295) | Wrap with progressFiles + filesChanged check |
| `runner/runner_test.go` | Add 5 test scenarios | Integration tests with mock session |

### Project Structure Notes

- `progressFiles` and `filesChanged` are unexported functions in runner.go (from Story 22.2)
- No new imports needed — functions are in same package
- `consecutiveNoCommit` semantics change: now counts iterations WITHOUT dirty file changes (not just without commits)
- The stuck threshold check and InjectFeedback logic remain unchanged — only the INCREMENT condition changes

### Critical Patterns

- **Snapshot update ALWAYS happens:** Even if files changed (progress detected), update `prevProgressSnapshot = currentFiles`. This ensures the NEXT iteration compares against the latest state.
- **nil vs empty snapshot:** First iteration with `prevProgressSnapshot = nil` and `currentFiles = ["file.go"]` should be detected as progress (filesChanged returns true for nil vs non-empty).
- **progressFiles error handling:** Log warning and treat as "no change" (conservative). Don't let git errors silently skip stuck detection.
- **Counter reset on commit:** When `headAfter != cycleStartSHA` (commit detected), `consecutiveNoCommit = 0` stays unchanged (line 1307). Also reset `prevProgressSnapshot` to current files after commit.

### Testing Approach

- **Mock progressFiles:** Since progressFiles is unexported and calls git directly, tests need either:
  1. Real git repo in t.TempDir() (preferred for integration)
  2. Injectable function field on Runner (for unit tests of the stuck logic)
- **Mock session:** Self-reexec pattern with scenario-based responses (no commit scenario)
- **Verify counter behavior:** Track `consecutiveNoCommit` through multiple iterations, assert it increments only when dirty files unchanged

### References

- [Source: docs/epics-escalation-ladder.md#Story 22.3] — Full AC and technical notes
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#R-1] — Multi-iteration model, stuck = zero progress
- [Source: runner/runner.go:969-971] — consecutiveNoCommit declaration
- [Source: runner/runner.go:1276-1295] — Current stuck detection block (to refactor)
- [Source: runner/runner.go:1306-1307] — Commit detected -> reset counter
- [Source: docs/sprint-artifacts/22-2-progress-detection-progressfiles-fileschanged.md] — progressFiles + filesChanged functions

## Dev Agent Record

### Context Reference

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
