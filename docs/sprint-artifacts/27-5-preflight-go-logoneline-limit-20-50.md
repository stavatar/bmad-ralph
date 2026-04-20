# Story 27.5: `preflight.go` — LogOneline Limit 20 -> 50

Status: done

## Story

As a ralph runner developer,
I want `taskHashCommitted` to check the last 50 commits instead of 20,
So that P3 hallucination detection works correctly when the task was committed more than 20 commits ago.

## Acceptance Criteria

**AC-1:** In `runner/preflight.go`, function `taskHashCommitted` (line 101), the `LogOneline` call at line 103 is changed from `git.LogOneline(ctx, 20)` to `git.LogOneline(ctx, 50)`.

**AC-2:** In `runner/preflight.go`, function `PreFlightCheck` (line 21), the `LogOneline` call at line 50 remains `git.LogOneline(ctx, 20)` — explicitly NOT changed. Only `taskHashCommitted` changes.

**AC-3:** Test `TestTaskHashCommitted_BeyondOldLimit` added to `runner/preflight_test.go`:
- Mock git `LogOneline` returns 50 entries
- `[task:XXXX]` marker placed at position 35 (beyond old 20-entry limit)
- `taskHashCommitted(ctx, git, taskText)` returns `true`

**AC-4:** Test `TestTaskHashCommitted_Beyond50NotFound` added to `runner/preflight_test.go`:
- Mock git `LogOneline` returns 50 entries without any `[task:XXXX]` marker
- `taskHashCommitted(ctx, git, taskText)` returns `false`

**AC-5:** Existing tests `TestTaskHashCommitted_Found`, `TestTaskHashCommitted_NotFound`, `TestTaskHashCommitted_GitError`, `TestTaskHashCommitted_EmptyLog` continue to pass without modification.

**AC-6:** `PreFlightCheck` limit explicitly verified in test:
- Test `TestPreFlightCheck_LogOnelineLimit` (or assertion in existing test) verifies that `PreFlightCheck` uses `LogOneline(ctx, 20)` — guard against accidental expansion of scope.

## Tasks / Subtasks

- [x] Task 1: Change LogOneline limit in taskHashCommitted (AC: #1, #2)
  - [x] 1.1 Change line 103 in `runner/preflight.go`: `git.LogOneline(ctx, 20)` -> `git.LogOneline(ctx, 50)`
  - [x] 1.2 Verify `PreFlightCheck` at line 50 still uses `git.LogOneline(ctx, 20)` — do NOT change

- [x] Task 2: Add `TestTaskHashCommitted_BeyondOldLimit` test (AC: #3)
  - [x] 2.1 Create `stubLogGit` with 50 entries, `[task:<hash>]` at position 35
  - [x] 2.2 Call `taskHashCommitted(ctx, git, taskText)` → assert `true`
  - [x] 2.3 Use `TaskHash(taskText)` to generate the correct marker

- [x] Task 3: Add `TestTaskHashCommitted_Beyond50NotFound` test (AC: #4)
  - [x] 3.1 Create `stubLogGit` with 50 entries, no `[task:XXXX]` marker
  - [x] 3.2 Call `taskHashCommitted(ctx, git, taskText)` → assert `false`

- [x] Task 4: Add PreFlightCheck limit guard test (AC: #6)
  - [x] 4.1 Add `TestPreFlightCheck_LogOnelineLimit` with `stubLogGitWithLimit` capturing limit param
  - [x] 4.2 This is a scope boundary test — ensures only `taskHashCommitted` is changed

- [x] Task 5: Verify existing tests still pass (AC: #5)
  - [x] 5.1 Run `go test ./runner/ -run TestTaskHashCommitted` — all 4 existing tests pass
  - [x] 5.2 Run `go test ./runner/ -run TestPreFlightCheck` — existing tests pass

## Dev Notes

### Architecture & Design Context

**Minimal change:** This is a single-line code change (`20` -> `50`) plus 2-3 new test functions. No new functions, no new files, no new dependencies.

**Why 50:** P3 hallucination detection (Story 27.2) uses `taskHashCommitted` to verify the task was actually committed. With parallel development and review cycles, a task commit can be pushed beyond the 20-entry window by commits from other tasks. 50 entries provides a comfortable margin while remaining fast (git log is O(n) in entries).

**Scope boundary:** `PreFlightCheck` at line 50 also uses `LogOneline(ctx, 20)` — this call is for checking recent commit history during preflight validation, which has different requirements (it only needs recent commits to detect dirty state). Changing it would be scope creep and is explicitly NOT part of this story.

**Existing test infrastructure:** `runner/preflight_test.go` already has a `stubLogGit` helper (line 421) that wraps `nopGitClient` and overrides `LogOneline`. Reuse this pattern for new tests.

```go
// Existing pattern in preflight_test.go:
type stubLogGit struct {
    nopGitClient
    lines []string
    err   error
}

func (s stubLogGit) LogOneline(_ context.Context, _ int) ([]string, error) {
    return s.lines, s.err
}
```

**Test data generation for position 35:** Generate 50 commit lines, place `[task:<hash>]` at index 34 (0-based):
```go
taskText := "- [ ] Task for beyond-limit test"
marker := fmt.Sprintf("[task:%s]", TaskHash(taskText))
lines := make([]string, 50)
for i := range lines {
    lines[i] = fmt.Sprintf("abc%04d commit message %d", i, i)
}
lines[34] = fmt.Sprintf("def3456 implement thing %s", marker)
```

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/preflight.go` | MODIFY | Line 103: `20` -> `50` (one character change) |
| `runner/preflight_test.go` | MODIFY | Add 2-3 new test functions |

### Critical Patterns

**Do NOT change `PreFlightCheck` limit** — line 50 must stay at `LogOneline(ctx, 20)`.

**Do NOT modify `taskHashCommitted` function signature** — it's unexported, used by runner.go.

**Reuse existing `stubLogGit`** helper — don't create a new mock type.

**Test naming:** `TestTaskHashCommitted_<Scenario>` — follows existing pattern in the file.

**`go fmt` is mandatory** after edits.

### Previous Story Intelligence

**From 27.2:** P3 detection in `runner/runner.go` calls `taskHashCommitted(ctx, r.Git, taskText)` at line ~1916. This function is the consumer of the LogOneline limit change.

**From existing tests:** 4 tests already cover: found, not found, git error, empty log. New tests specifically target the extended range (position 35 out of 50).

### References

- [Source: docs/architecture-anti-hallucination.md#Section 3.3] — taskHashCommitted limit 20 -> 50
- [Source: docs/epics/epic-27-anti-hallucination-reviewer-detection-stories.md#Story 27.5] — Full AC and Gherkin scenarios
- [Source: runner/preflight.go:50] — PreFlightCheck LogOneline(ctx, 20) — DO NOT CHANGE
- [Source: runner/preflight.go:101-113] — taskHashCommitted function
- [Source: runner/preflight.go:103] — The line to change: `git.LogOneline(ctx, 20)` -> `git.LogOneline(ctx, 50)`
- [Source: runner/preflight_test.go:419-469] — Existing taskHashCommitted tests
- [Source: runner/preflight_test.go:421-430] — `stubLogGit` helper type
- [Source: runner/runner.go:~1916] — P3 condition calling `taskHashCommitted`

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

{{agent_model_name_version}}

### Debug Log References

### Completion Notes List

### File List
