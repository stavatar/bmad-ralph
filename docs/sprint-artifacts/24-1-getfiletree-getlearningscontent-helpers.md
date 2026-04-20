# Story 24.1: getFileTree + getLearningsContent Helper Functions

Status: done

## Story

As a ralph developer,
I want helper functions for reading project context,
So that escalation prompts have access to file tree and learnings.

## Acceptance Criteria

**AC-1:** Given `getFileTree(ctx, projectRoot)` is called, when `git ls-files` succeeds, then returns trimmed string with file listing.

**AC-2:** Given `getFileTree(ctx, projectRoot)` is called, when error occurs, then returns "" (graceful degradation).

**AC-3:** Given `getLearningsContent(projectRoot)` is called, when LEARNINGS.md exists, then returns file content as string.

**AC-4:** Given `getLearningsContent(projectRoot)` is called, when file is missing or error, then returns "" (graceful degradation).

**AC-5:** Both functions are unexported in runner.go.

**AC-6:** Tests: getFileTree in real git repo, getLearningsContent with file and without, error cases.

## Tasks / Subtasks

- [ ] Task 1: Implement `getFileTree(ctx, projectRoot)` (AC: #1, #2, #5)
  - [ ] 1.1 Add unexported function `getFileTree(ctx context.Context, projectRoot string) string` in runner.go
  - [ ] 1.2 Execute `exec.CommandContext(ctx, "git", "ls-files")` with `cmd.Dir = projectRoot`
  - [ ] 1.3 On success: return `strings.TrimSpace(string(output))`
  - [ ] 1.4 On error: return "" (graceful degradation, no error return)
- [ ] Task 2: Implement `getLearningsContent(projectRoot)` (AC: #3, #4, #5)
  - [ ] 2.1 Add unexported function `getLearningsContent(projectRoot string) string` in runner.go
  - [ ] 2.2 Read `filepath.Join(projectRoot, "LEARNINGS.md")` via `os.ReadFile`
  - [ ] 2.3 Distinguish `os.IsNotExist` (expected, return "") from other errors
  - [ ] 2.4 On other errors (permission, is-a-directory): log warning and return "" (graceful degradation)
  - [ ] 2.5 On success: return `string(data)`
- [ ] Task 3: Write tests (AC: #6)
  - [ ] 3.1 `TestGetFileTree_ReturnsFileList`: real git repo with committed files, verify output contains filenames
  - [ ] 3.2 `TestGetFileTree_ErrorReturnsEmpty`: invalid projectRoot -> returns ""
  - [ ] 3.3 `TestGetFileTree_EmptyRepo`: git init with no commits -> returns "" (empty but not error)
  - [ ] 3.4 `TestGetLearningsContent_ReadsFile`: write LEARNINGS.md to t.TempDir(), verify returns content
  - [ ] 3.5 `TestGetLearningsContent_MissingReturnsEmpty`: no LEARNINGS.md -> returns ""
  - [ ] 3.6 `TestGetLearningsContent_DirectoryInsteadOfFile`: create LEARNINGS.md as directory -> returns "" (graceful)

## Dev Notes

### Architecture & Design Context

**These are simple utility functions** for escalation prompts. Both follow the graceful degradation pattern: on error, return empty string instead of propagating error. Rationale: escalation prompts work better with partial context than with no prompt at all.

**getFileTree provides project structure context** for diagnostic and regen prompts. The file tree helps Haiku/Sonnet understand what files exist in the project, enabling better rewrite suggestions and epic regeneration.

**getLearningsContent provides accumulated project knowledge** from LEARNINGS.md. This file already exists in the project (managed by knowledge_write.go/knowledge_read.go) and contains lessons learned during development.

**No error return type:** Unlike most project functions, these return only string. Graceful degradation means callers don't need to handle errors — they just get less context in the prompt. This is intentional for escalation: we want to attempt recovery even with incomplete context.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/runner.go` | Add 2 unexported helper functions | Place near end of file or near other helpers |
| `runner/runner_test.go` | Add 6 test scenarios | Real git repo + real filesystem |

### Project Structure Notes

- `exec.CommandContext` required (never bare `exec.Command`)
- `cmd.Dir = projectRoot` must be set explicitly
- `os.ReadFile` for LEARNINGS.md — distinguish `errors.Is(err, os.ErrNotExist)` from other errors (code-quality-patterns.md: silent error swallowing)
- `filepath.Join` for path construction (never string concatenation — code-quality-patterns.md)
- These functions have NO dependency on other escalation stories — can be implemented independently

### Testing Standards

- **Real git repo for getFileTree:** `t.TempDir()` + `git init` + `git add` + `git commit` to have committed files
- **Real filesystem for getLearningsContent:** `os.WriteFile` in t.TempDir()
- **Helper pattern:** `setupGitRepo(t)` if git setup repeats (may already exist from Story 22.2 tests)
- **Platform note:** `errors.Is(err, os.ErrNotExist)` not `os.IsNotExist(err)` (project standard)
- **Directory-instead-of-file test:** Create LEARNINGS.md as directory to test is-a-directory error handling — on WSL/NTFS use `t.Skipf` if behavior differs

### Critical Patterns

- **Graceful degradation:** Return "" on all error paths. DO NOT panic, DO NOT propagate errors.
- **Error discrimination in getLearningsContent:** `os.ErrNotExist` = expected (no learnings yet). Other errors (permission denied, is-a-directory) = unexpected but still graceful. May want to log the unexpected case for debugging.
- **String trimming in getFileTree:** `strings.TrimSpace` to remove trailing newline from git output
- **No global state:** Both functions take explicit parameters (ctx/projectRoot), no package-level state

### References

- [Source: docs/epics-escalation-ladder.md#Story 24.1] — Full AC and technical notes
- [Source: runner/knowledge_read.go] — Existing LEARNINGS.md reading patterns (ValidateLearnings)
- [Source: docs/project-context.md#File I/O] — os.ReadFile pattern, ErrNotExist handling
- [Source: docs/project-context.md#Subprocess] — exec.CommandContext requirement
- [Source: .claude/rules/code-quality-patterns.md] — filepath.Join, silent error swallowing, graceful degradation

## Dev Agent Record

### Context Reference

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
