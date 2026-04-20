# Story 27.1: `findings.go` — NumberFindings + RemoveFindings

Status: done

## Story

As a ralph runner developer,
I want `NumberFindings` and `RemoveFindings` functions in a new `runner/findings.go` file,
So that the runner can number findings for P1 executor markers and precisely remove individual findings from `review-findings.md`.

## Acceptance Criteria

**AC-1:** `NumberFindings(findingsPath string) error` reads `review-findings.md`, appends `<!-- finding:N -->` (N=1,2,3...) after each `### [SEVERITY]` header line, and writes the file back. The comment is appended inline on the same line as the header.

**AC-2:** `NumberFindings` is idempotent — if the file already contains `<!-- finding:N -->` comments, strips ALL existing ones first via regexp, then re-numbers from 1. No duplicate comments after a second call.

**AC-3:** If the file has no `### [SEVERITY]` headers, `NumberFindings` returns nil and leaves the file unchanged.

**AC-4:** If `findingsPath` does not exist, `NumberFindings` returns a wrapped error (`errors.Is(err, os.ErrNotExist)` = true).

**AC-5:** `RemoveFindings(findingsPath string, ids []int) ([]ReviewFinding, error)` removes the finding sections (from one `### [SEVERITY]` to the next) that contain a `<!-- finding:N -->` comment matching any ID in `ids`, writes the result back, and returns the remaining `[]ReviewFinding`.

**AC-6:** `RemoveFindings` with a non-existent ID in `ids` leaves the file unchanged and returns the full original `[]ReviewFinding`.

**AC-7:** `RemoveFindings` with all IDs matching removes all sections → file becomes empty (or only non-finding content remains), returns nil/empty slice.

**AC-8:** If `findingsPath` does not exist, `RemoveFindings` returns `nil, error` (wrapped, `errors.Is(err, os.ErrNotExist)` = true).

**AC-9:** Tests: `TestNumberFindings_Basic`, `TestNumberFindings_Idempotent`, `TestNumberFindings_NoHeaders`, `TestNumberFindings_FileNotFound`, `TestRemoveFindings_ByID`, `TestRemoveFindings_NotFound`, `TestRemoveFindings_AllRemoved`, `TestRemoveFindings_FileNotFound`. All use `t.TempDir()`.

## Tasks / Subtasks

- [x] Task 1: Create `runner/findings.go` with package declaration and imports (AC: #1-#8)
  - [x] 1.1 Package `runner`, imports: `fmt`, `os`, `regexp`, `strconv`, `strings`
  - [x] 1.2 Define package-level regexp for stripping: `var findingNumberRe = regexp.MustCompile("<!--\\s*finding:\\d+\\s*-->")`
  - [x] 1.3 Define `findingNumberExtractRe` with capture group for extracting numeric ID

- [x] Task 2: Implement `NumberFindings` (AC: #1, #2, #3, #4)
  - [x] 2.1 Read file with `os.ReadFile(findingsPath)` → on error return `fmt.Errorf("runner: number findings: %w", err)`
  - [x] 2.2 Strip all existing `<!-- finding:N -->` comments + trim trailing spaces — ensures idempotency
  - [x] 2.3 Walk lines: for each line with `strings.HasPrefix(line, "### [")`, append ` <!-- finding:N -->`
  - [x] 2.4 Increment counter N; if N == 0 after walk → return nil (no headers found, no write)
  - [x] 2.5 Write back with `os.WriteFile(findingsPath, []byte(result), 0644)` → on error return `fmt.Errorf("runner: number findings: write: %w", err)`
  - [x] 2.6 Return nil on success

- [x] Task 3: Implement `RemoveFindings` (AC: #5, #6, #7, #8)
  - [x] 3.1 Read file with `os.ReadFile(findingsPath)` → on error return `nil, fmt.Errorf("runner: remove findings: %w", err)`
  - [x] 3.2 Build a `map[int]bool` from `ids` for O(1) lookup
  - [x] 3.3 Use `findingSeverityRe` indexes to locate section boundaries
  - [x] 3.4 Extract finding ID via `findingNumberExtractRe`; skip (remove) if in removeSet
  - [x] 3.5 Collect sections NOT in ids → remaining content
  - [x] 3.6 Parse `[]ReviewFinding` from remaining sections using `findingSeverityRe` + `findingAgentRe`; strip `<!-- finding:N -->` from Description
  - [x] 3.7 Write remaining: `os.WriteFile(findingsPath, []byte(remaining), 0644)` → on error return `nil, fmt.Errorf("runner: remove findings: write: %w", err)`
  - [x] 3.8 Return `(remainingFindings, nil)`

- [x] Task 4: Create `runner/findings_test.go` (AC: #9)
  - [x] 4.1 `TestNumberFindings_Basic`: 3 headers → finding:1, :2, :3 inline; count=3
  - [x] 4.2 `TestNumberFindings_Idempotent`: call twice → identical output, no duplicates, numbers 1–3 (not 4–6)
  - [x] 4.3 `TestNumberFindings_NoHeaders`: no headers → nil, file unchanged (byte-exact)
  - [x] 4.4 `TestNumberFindings_FileNotFound`: non-existent → errors.Is(err, os.ErrNotExist) + prefix check
  - [x] 4.5 `TestRemoveFindings_ByID`: remove ID 2 → file has :1 and :3, no :2; slice len=2; severities correct
  - [x] 4.6 `TestRemoveFindings_NotFound`: ID 5 → file unchanged (byte-exact), slice len=3
  - [x] 4.7 `TestRemoveFindings_AllRemoved`: remove 1,2,3 → no headers in file; slice nil/empty
  - [x] 4.8 `TestRemoveFindings_FileNotFound`: non-existent → nil, errors.Is(err, os.ErrNotExist) + prefix check
  - [x] 4.9 All tests use `t.TempDir()`; helpers use `t.Helper()`

## Dev Notes

### Architecture & Design Context

**New file, SRP rationale:** Architecture AD-7 specifies `runner/findings.go` as a separate file to apply SRP — finding manipulation (numbering, removal) is distinct from the review flow orchestration in `runner.go`. Same package `runner`.

**`NumberFindings` is called once per review cycle** — immediately after `r.ReviewFn(ctx, rc)` returns (Architecture AD-4, ~runner.go line 1850), before the execute session reads the file. This ensures executor sees `<!-- finding:N -->` IDs it can reference in `[FINDINGS_INVALID]` markers.

**`RemoveFindings` serves two callers:**
- P1 path (Story 27.3): called after `session.ParseResult` when `parseInvalidFindingIDs(raw.Stdout)` returns IDs (~runner.go line 1429)
- The returned `[]ReviewFinding` is assigned to `rr.Findings` in-memory so the rest of the review loop sees the updated slice

**Finding section boundaries** — a "section" is the block from one `### [SEVERITY]` header to the next (or end of file). This is how the existing review flow parses findings (runner.go:365-396). `RemoveFindings` must use the same boundary logic for consistency.

**Accessing `findingSeverityRe` and `findingAgentRe`** — both are package-level vars in `runner/runner.go`. Since `findings.go` is in the same `runner` package, it can use them directly without re-declaration.

**Do NOT re-declare** `findingSeverityRe` or `findingAgentRe` in `findings.go` — they already exist in `runner.go`. Use them directly.

**Idempotency regexp** — `findingNumberRe` strips `<!-- finding:\d+ -->` patterns. Must handle: `<!-- finding:1 -->`, `<!-- finding:12 -->`, `<!--finding:1-->` (no spaces). Use `<!--\s*finding:\d+\s*-->` to be robust.

**The `<!-- finding:N -->` comment format** must end up on the same line as the header:
```
### [MAJOR] Missing error handling <!-- finding:1 -->
```
(space before `<!--`, inline with header text)

**Error wrapping convention** for this project (CLAUDE.md):
```go
fmt.Errorf("runner: number findings: %w", err)
fmt.Errorf("runner: number findings: write: %w", err)
fmt.Errorf("runner: remove findings: %w", err)
fmt.Errorf("runner: remove findings: write: %w", err)
```

**Line detection for `### [SEVERITY]`** — use `strings.HasPrefix(line, "### [")` to avoid regex overhead in the line walk. Then append ` <!-- finding:N -->` to that line.

**Section splitting for RemoveFindings** — split on `### [SEVERITY]` boundaries:
```go
// headerRe matches start of a finding section
var headerLineRe = regexp.MustCompile(`^###\s*\[`)

sections: split content so each section starts with its header
```
Or simpler: use `findingSeverityRe.FindAllStringSubmatchIndex` on the full content (already available in package) to get section boundaries — this mirrors what `RealReview` does in runner.go:365-396.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/findings.go` | CREATE — new file | `NumberFindings` + `RemoveFindings` |
| `runner/findings_test.go` | CREATE — new test file | 8 test functions, all with `t.TempDir()` |

### Project Structure Notes

- Both functions are package-level (not methods on Runner) — same as `ReplaceTask`, `ClearFindingsFile`
- `findings.go` is in package `runner` — no new package, no new import cycle
- Uses `os.ReadFile`/`os.WriteFile` — same I/O pattern as `ReplaceTask` (runner/scan.go:126,139)
- `0644` permissions on WriteFile — consistent with `ReplaceTask` and `InsertTaskBefore`
- No new external dependencies — only stdlib (`fmt`, `os`, `regexp`, `strings`)
- Test file naming: `runner/findings_test.go` — standard `_test.go` convention, same package

### Critical Patterns

**Do NOT redeclare existing regexps** — `findingSeverityRe` and `findingAgentRe` are already in `runner.go`. Reference them directly from `findings.go` (same package).

**Idempotency must be correct** — `NumberFindings` called twice must produce identical output to once. The strip-then-renumber approach is the only safe way. Do NOT try to detect if numbering is current — always re-strip.

**Inline comment placement** — the comment goes on the SAME LINE as the header, not on a new line:
```
CORRECT:   ### [MAJOR] Error handling missing <!-- finding:1 -->
WRONG:     ### [MAJOR] Error handling missing
           <!-- finding:1 -->
```

**Empty file after RemoveFindings** — when all findings removed, write empty string or `""` to file. Do NOT delete the file — `ClearFindingsFile` handles deletion when the runner decides to clear. `RemoveFindings` only modifies content.

**Parsing agent field** — when reconstructing `[]ReviewFinding` from remaining sections, use the same two-pass approach as runner.go:369-396 for consistency. Agent is optional (omitempty) — leave empty string if not found.

**Error path: file read fails** — distinguish `os.ErrNotExist` (expected: review-findings.md not created yet) from other errors (permission, directory). Both get wrapped and returned; callers use `errors.Is` to check.

**Test assertions must verify file content** — don't just assert return value; also read the written file and check `strings.Contains` / `strings.Count` for `<!-- finding:N -->` presence/absence.

### References

- [Source: docs/epics/epic-27-anti-hallucination-reviewer-detection-stories.md#Story 27.1] — Full AC and Gherkin scenarios
- [Source: docs/architecture-anti-hallucination.md#AD-4] — NumberFindings algorithm + idempotency docstring
- [Source: docs/architecture-anti-hallucination.md#AD-5] — RemoveFindings contract and caller context
- [Source: docs/architecture-anti-hallucination.md#AD-6] — How RemoveFindings result is used (rr.Findings = remaining)
- [Source: runner/metrics.go:19-26] — `ReviewFinding` struct (Severity, Description, File, Line, Agent)
- [Source: runner/runner.go:90-95] — `findingSeverityRe` + `findingAgentRe` package-level vars (DO NOT redeclare)
- [Source: runner/runner.go:365-396] — Section parsing logic (boundary detection for section splitting)
- [Source: runner/scan.go:122-144] — `ReplaceTask` (I/O pattern to follow: ReadFile → modify → WriteFile)
- [Source: runner/runner.go:401-407] — `ClearFindingsFile` (error wrapping style: `"runner: clear findings: %w"`)

## Dev Agent Record

### Agent Model Used

claude-sonnet-4-6

### Completion Notes List

- Implemented `NumberFindings` with strip-then-renumber idempotency (trim trailing spaces after strip to avoid double-space on second call)
- `findingNumberExtractRe` added alongside `findingNumberRe` — capture group needed for `strconv.Atoi` extraction in `RemoveFindings`
- `RemoveFindings` reuses `findingSeverityRe` + `findingAgentRe` from `runner.go` (same package, no redeclaration)
- Description field in returned `[]ReviewFinding` strips `<!-- finding:N -->` comment for clean output
- All 8 AC tests pass; full `./runner/` suite green
- Code review fixes: M1 `filepath.Join` (3 occurrences), M2 `Agent`+`Description` assertions in `TestRemoveFindings_ByID`, L1 `strconv.Atoi` discard comment
- Action item (M3): write-failure paths for `NumberFindings`/`RemoveFindings` not tested — WSL write-fail test requires file-as-directory trick; AC-9 doesn't mandate these, defer to post-review decision

### File List

- `runner/findings.go` — created
- `runner/findings_test.go` — created
