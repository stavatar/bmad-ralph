# Story 23.3: ReplaceTask + Step 2 Integration

Status: review

## Story

As a ralph operator,
I want a rewritten task to replace the original in sprint-tasks.md,
So that the next execute iteration picks up the corrected task.

## Acceptance Criteria

**AC-1:** Given RewriteTask returned new task text, when `ReplaceTask(tasksFile, oldText, newText)` is called, then it finds `- [ ] <oldText>` in the file and replaces with `- [ ] [REWRITTEN] <newText>`.

**AC-2:** When the old task text is not found in the file, then return error `"runner: replace task: task not found in file"`.

**AC-3:** `[REWRITTEN]` prefix: ScanTasks processes it as a normal open task (prefix does not interfere with `TaskOpenRegex`).

**AC-4:** Tests: verify replacement in file, verify error on missing task, verify `[REWRITTEN]` prefix is scannable.

## Tasks / Subtasks

- [ ] Task 1: Implement `ReplaceTask` function in runner/scan.go (AC: #1, #2)
  - [ ] 1.1 Function signature: `ReplaceTask(tasksFile, oldText, newText string) error`
  - [ ] 1.2 Read file content with `os.ReadFile(tasksFile)`
  - [ ] 1.3 Build search pattern: `"- [ ] " + oldText` (the original task line prefix)
  - [ ] 1.4 Build replacement: `"- [ ] [REWRITTEN] " + newText`
  - [ ] 1.5 Use `strings.Replace(content, searchPattern, replacement, 1)` — first match only
  - [ ] 1.6 Compare result with original: if equal, task not found -> return `fmt.Errorf("runner: replace task: task not found in file")`
  - [ ] 1.7 Write updated content back with `os.WriteFile(tasksFile, []byte(updated), 0644)`
  - [ ] 1.8 Error wrapping: `fmt.Errorf("runner: replace task: read: %w", err)` for read errors, `fmt.Errorf("runner: replace task: write: %w", err)` for write errors
- [ ] Task 2: Verify ScanTasks compatibility with [REWRITTEN] prefix (AC: #3)
  - [ ] 2.1 `config.TaskOpenRegex` matches `^\s*- \[ \]` — the `[REWRITTEN]` text comes after the checkbox, so regex matches
  - [ ] 2.2 No code changes needed in ScanTasks — verify with test only
  - [ ] 2.3 TaskEntry.Text will contain the full line including `[REWRITTEN]` prefix
- [ ] Task 3: Write tests (AC: #4)
  - [ ] 3.1 `TestReplaceTask_Success`: file with 3 tasks, replace middle one -> file contains `[REWRITTEN] new text`, other tasks unchanged
  - [ ] 3.2 `TestReplaceTask_NotFound`: file without matching task -> error contains "task not found in file"
  - [ ] 3.3 `TestReplaceTask_FirstMatchOnly`: file with duplicate task text -> only first occurrence replaced
  - [ ] 3.4 `TestReplaceTask_RewrittenScannable`: write file with `[REWRITTEN]` task, call ScanTasks -> task appears in OpenTasks
  - [ ] 3.5 `TestReplaceTask_PreservesFile`: replace task, read entire file -> all non-replaced lines identical
  - [ ] 3.6 `TestReplaceTask_ReadError`: non-existent file path -> error contains "read"
  - [ ] 3.7 `TestReplaceTask_WriteError`: read-only directory or file-as-directory -> error contains "write"
  - [ ] 3.8 Table-driven: combine success/not-found/first-match scenarios into single table

## Dev Notes

### Architecture & Design Context

**ReplaceTask is a file-level operation** — it reads sprint-tasks.md, finds the old task line, replaces it with the rewritten version (prefixed with `[REWRITTEN]`), and writes back. This is the "persistence" step of the rewrite flow: RewriteTask (Story 23.2) generates the new text, ReplaceTask writes it to disk.

**Why `[REWRITTEN]` prefix:** Marks rewritten tasks for observability — operators can see which tasks were auto-rewritten by scanning the file. The prefix appears AFTER the `- [ ] ` checkbox, so `config.TaskOpenRegex` (`^\s*- \[ \]`) still matches it as an open task. ScanTasks requires no changes.

**String replacement strategy:** Uses `strings.Replace` with `count=1` to replace only the first occurrence. The search string is the full `"- [ ] " + oldText` pattern (including checkbox) to avoid false matches within task descriptions or other content.

**"Not found" detection:** Compare the result of `strings.Replace` with the original content. If identical, the search string was not present in the file. This avoids scanning twice.

**Integration with Step 2 flow:**
```
handleRewrite (Story 23.4):
  1. Call RewriteTask(ctx, cfg, params) -> newText (Story 23.2)
  2. Call ReplaceTask(tasksFile, oldText, newText) -> file updated (THIS STORY)
  3. Set taskEsc.WasRewritten = true
  4. Return escalationRewrite
```

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/scan.go` | Add `ReplaceTask` function | File read/write + string replacement |
| `runner/scan_test.go` | Add 7+ test scenarios | t.TempDir() for file operations |

### Project Structure Notes

- `runner/scan.go` already contains `ScanTasks` — ReplaceTask is a companion function operating on the same file format
- `config.TaskOpenRegex = regexp.MustCompile(`^\s*- \[ \]`)` — matches any line starting with `- [ ]` regardless of content after checkbox
- ReplaceTask operates on raw file content (string level), not on `ScanResult` structs
- Error wrapping: `fmt.Errorf("runner: replace task: %w", err)` — follows project `pkg: op: %w` pattern
- No sentinel error needed — the "not found" error is a formatted string, not a reusable sentinel

### Critical Patterns

- **Search pattern includes checkbox:** Search for `"- [ ] " + oldText`, not bare `oldText`. This prevents replacing text that appears in headers, comments, or other tasks' descriptions.
- **Replacement includes checkbox:** Replace with `"- [ ] [REWRITTEN] " + newText`. The entire line from checkbox onward is replaced.
- **First match only:** `strings.Replace(content, search, replacement, 1)`. If the same task text appears multiple times (unlikely but possible), only the first is replaced.
- **No regex for replacement:** Simple string matching is sufficient and avoids regex escaping issues with special characters in task text.
- **File atomicity:** Single `os.WriteFile` call. No need for `writeAtomic` pattern here — sprint-tasks.md is not read concurrently during ralph execution.
- **oldText is the task TEXT, not the full line:** The caller passes just the task description (e.g., "Implement feature X"), not the `"- [ ] "` prefix. ReplaceTask prepends the prefix for searching.

### Edge Cases

- **Task with special characters:** Task text may contain regex-special chars (brackets, dots). Using `strings.Replace` (not regex) avoids escaping issues.
- **Indented tasks:** `TaskOpenRegex` allows leading whitespace (`^\s*`). But `strings.Replace` with literal `"- [ ] "` won't match `"  - [ ] "`. The search pattern must account for the exact indentation of the original task line. NOTE: Current ScanTasks returns full line in `TaskEntry.Text` — the caller should extract the task text portion after `- [ ] ` for matching. Or ReplaceTask should search for just the oldText substring.
- **CRLF line endings:** On Windows/NTFS, files may have CRLF. `strings.Replace` works on raw bytes — if oldText was extracted from the same file, line endings match.

### References

- [Source: docs/epics-escalation-ladder.md#Story 23.3] — Full AC and technical notes
- [Source: runner/scan.go:41-70] — ScanTasks function (companion function)
- [Source: config/constants.go:27] — TaskOpenRegex definition (`^\s*- \[ \]`)
- [Source: docs/sprint-artifacts/23-2-haiku-rewrite-prompt-rewritetask.md] — RewriteTask (prerequisite, provides newText)
- [Source: runner/scan.go:10-15] — TaskEntry struct (Text field contains full line)

## Dev Agent Record

### Context Reference
- Story 23.3: ReplaceTask + Step 2 Integration

### Agent Model Used
- claude-opus-4-6

### Debug Log References
- N/A

### Completion Notes List
- Task 1: Implemented ReplaceTask in runner/scan.go — reads file, replaces first "- [ ] oldText" with "- [ ] [REWRITTEN] newText", writes back
- Task 2: Verified ScanTasks compatibility — [REWRITTEN] prefix comes after "- [ ] " checkbox, regex matches normally
- Task 3: 7 tests — table-driven (success/not-found/first-match), FirstMatchPreservesSecond, PreservesFile, RewrittenScannable, ReadError, WriteError (skipped: WSL/NTFS portability)

### File List
- `runner/scan.go` — ReplaceTask function (AC-1, AC-2)
- `runner/scan_test.go` — 7 test functions for Story 23.3 (AC-3, AC-4)
