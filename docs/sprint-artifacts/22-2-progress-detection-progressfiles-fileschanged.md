# Story 22.2: Progress Detection — progressFiles + filesChanged

Status: ready-for-dev

## Story

As a ralph operator,
I want progress detection based on dirty+untracked files,
So that the system distinguishes "working but no commit yet" from "truly stuck".

## Acceptance Criteria

**AC-1:** Given execute loop in runner.go, when headAfter == cycleStartSHA (no commit), then `progressFiles(ctx, projectRoot)` calls `git status --porcelain` and returns a sorted list of all dirty + untracked files (excluding `!!` ignored files).

**AC-2:** `filesChanged(prev, current)` compares two sorted slices and returns true if contents differ.

**AC-3:** Both functions are unexported in runner.go (NOT a GitClient method, NOT exported, per decision C-1).

**AC-4:** Test: real git repo in t.TempDir(), create file -> appears in progressFiles, modify -> filesChanged returns true.

## Tasks / Subtasks

- [ ] Task 1: Implement `progressFiles(ctx, projectRoot)` (AC: #1, #3)
  - [ ] 1.1 Add unexported function `progressFiles(ctx context.Context, projectRoot string) ([]string, error)` in runner.go
  - [ ] 1.2 Execute `exec.CommandContext(ctx, "git", "status", "--porcelain")` with `cmd.Dir = projectRoot`
  - [ ] 1.3 Parse output: include all lines EXCEPT `!!` (ignored) — include `??` (untracked), `M `, `A `, etc.
  - [ ] 1.4 Extract path from each line: `line[3:]` (2-char status + space + path)
  - [ ] 1.5 `sort.Strings` the result for stable comparison
  - [ ] 1.6 Return nil, nil for empty/clean worktree
- [ ] Task 2: Implement `filesChanged(prev, current []string)` (AC: #2, #3)
  - [ ] 2.1 Add unexported function `filesChanged(prev, current []string) bool` in runner.go
  - [ ] 2.2 Compare lengths first, then element-by-element (both already sorted)
  - [ ] 2.3 nil vs empty slice: treat as equivalent (both = no files)
- [ ] Task 3: Write tests with real git repo (AC: #4)
  - [ ] 3.1 `TestProgressFiles_SortedDirtyFiles`: real git repo, add tracked dirty files, verify sorted output
  - [ ] 3.2 `TestProgressFiles_ExcludesIgnored`: add .gitignore entry, verify `!!` files excluded
  - [ ] 3.3 `TestProgressFiles_EmptyRepo`: clean repo returns nil
  - [ ] 3.4 `TestProgressFiles_UntrackedIncluded`: create untracked file (not gitignored), verify it appears in output
  - [ ] 3.5 `TestFilesChanged_Identical`: same sorted slices -> false
  - [ ] 3.6 `TestFilesChanged_Different`: different contents -> true
  - [ ] 3.7 `TestFilesChanged_NilVsEmpty`: nil vs []string{} -> false (equivalent)
  - [ ] 3.8 `TestFilesChanged_DifferentLength`: different lengths -> true
  - [ ] 3.9 Integration: real git repo — modify file, call progressFiles twice with change in between, filesChanged returns true

## Dev Notes

### Architecture & Design Context

**Key design decision C-1:** `progressFiles` is an unexported function in runner.go, NOT a method on GitClient interface. Rationale: progress detection is runner-specific logic that uses git as implementation detail. It includes untracked files (unlike `DirtyFiles` which excludes them), making it semantically different from the GitClient contract.

**Difference from existing `DirtyFiles` (runner/git.go:170-193):**

| Aspect | DirtyFiles | progressFiles |
|--------|-----------|---------------|
| Location | git.go (GitClient method) | runner.go (unexported) |
| Untracked (??) | EXCLUDED | INCLUDED |
| Ignored (!!) | EXCLUDED | EXCLUDED |
| Sorting | Not sorted | sort.Strings |
| Purpose | Dirty state recovery | Progress detection |

**Why include untracked files:** Claude often creates new files during implementation before staging them. These new files ARE progress — if untracked files appear or change between iterations, the task is making progress even without a commit.

**`git status --porcelain` format:**
```
XY filename
```
Where XY is 2-character status code:
- `??` = untracked (INCLUDE in progressFiles)
- `!!` = ignored (EXCLUDE)
- `M ` = modified staged, ` M` = modified unstaged
- `A ` = added, `D ` = deleted, `R ` = renamed

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/runner.go` | Add `progressFiles` and `filesChanged` functions | Place near existing stuck detection code (~line 1276) or at end of file |
| `runner/runner_test.go` | Add 9 test scenarios | Real git repo tests using `t.TempDir()` |

### Project Structure Notes

- `exec.CommandContext` required (never bare `exec.Command` — project-context.md anti-pattern)
- `cmd.Dir = projectRoot` must be set explicitly
- Error wrapping: `fmt.Errorf("runner: progress files: %w", err)`
- These functions are NOT wired into the execute loop yet — that's Story 22.3 (Stuck Detection Refactor)

### Testing Standards

- **Real git repo required:** No mocks — these functions call real git. Use `t.TempDir()` + `git init` setup.
- **Helper pattern:** Extract `setupGitRepo(t, files)` helper if test setup repeats 3+ times (test-mocks-infra.md pattern)
- **Never hardcode default branch name:** Use `git rev-parse --abbrev-ref HEAD` after init (test-mocks-infra.md)
- **Table-driven for filesChanged:** All 4 comparison scenarios in one table
- **Platform note:** `t.Skipf` on WSL/NTFS for any git-specific edge cases that differ (wsl-ntfs.md)

### Critical Patterns

- **sort.Strings for stable comparison:** Both progressFiles output and filesChanged input must be sorted
- **nil vs empty slice semantics:** `filesChanged(nil, []string{})` should return false — both mean "no files"
- **Line parsing robustness:** TrimRight `\r\n` before parsing (CRLF on Windows)
- **Empty line handling:** Skip empty/whitespace-only lines from git output

### References

- [Source: docs/epics-escalation-ladder.md#Story 22.2] — Full AC and technical notes
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#С-1] — progressFiles design decision
- [Source: runner/git.go:170-193] — Existing DirtyFiles implementation (contrast pattern)
- [Source: runner/runner.go:1276-1295] — Current stuck detection (will be refactored in Story 22.3)
- [Source: docs/project-context.md#Subprocess] — exec.CommandContext requirement

## Dev Agent Record

### Context Reference

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
