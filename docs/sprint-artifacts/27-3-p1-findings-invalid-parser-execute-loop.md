# Story 27.3: P1 `[FINDINGS_INVALID]` Parser in Execute Loop

Status: done

## Story

As a ralph runner developer,
I want the runner to parse `[FINDINGS_INVALID: id=N reason=...]` markers from executor stdout and remove the marked findings from review-findings.md,
So that the executor can explicitly and quickly signal false-positive reviewer findings starting from the very first review cycle.

## Acceptance Criteria

**AC-1:** Package-level regexp `findingsInvalidRe` added to `runner/runner.go`:
```go
var findingsInvalidRe = regexp.MustCompile(`\[FINDINGS_INVALID:\s*id=(\d+)[^\]]*\]`)
```
The regexp captures the finding ID from the `id=N` field. The `reason=...` field is part of the non-capturing `[^\]]*` group.

**AC-2:** `parseInvalidFindingIDs(stdout string) []int` function added to bottom of `runner/runner.go`. Algorithm:
1. `findingsInvalidRe.FindAllStringSubmatch(stdout, -1)` extracts all matches
2. Parse captured group `[1]` as int via `strconv.Atoi`
3. Deduplicate using `map[int]bool`
4. Sort ascending via `sort.Ints`
5. Return sorted `[]int` (nil/empty if no matches or all malformed)

**AC-3:** P1 integration block in the execute loop after `session.ParseResult(raw, elapsed)` (~line 1433), inserted after the BLOCKER detection block (~line 1466) and before the budget/metric checks:
```go
// Story 27.3: P1 — parse [FINDINGS_INVALID] markers from executor stdout.
invalidIDs := parseInvalidFindingIDs(string(raw.Stdout))
if len(invalidIDs) > 0 {
    findingsPath := filepath.Join(r.Cfg.ProjectRoot, "review-findings.md")
    remaining, rmErr := RemoveFindings(findingsPath, invalidIDs)
    if rmErr != nil {
        log.Warn("failed to remove invalid findings", "error", rmErr.Error())
    } else {
        for _, id := range invalidIDs {
            log.Info("finding filtered by executor",
                "event", "finding_filtered",
                "id", fmt.Sprintf("%d", id),
            )
        }
        rr.Findings = remaining
        if len(remaining) == 0 {
            log.Info("all findings filtered — task accepted as done",
                "event", "findings_all_filtered",
                "task", taskText,
                "method", "p1",
            )
        }
    }
}
```
When `rr.Findings` becomes empty after P1 filtering, the existing code at lines 1964-1975 handles the clean-state exit (`ClearFindingsFile + SkipTask + break`).

**AC-4:** `NumberFindings(findingsPath)` call added in the review loop, immediately after `r.ReviewFn(ctx, rc)` succeeds (after error handling at ~line 1874), before the executor phase starts:
```go
// Story 27.3 AC-4: Number findings for P1 executor markers (AD-4).
findingsPath := filepath.Join(r.Cfg.ProjectRoot, "review-findings.md")
if numErr := NumberFindings(findingsPath); numErr != nil {
    log.Warn("failed to number findings", "error", numErr.Error())
}
```
This ensures executor sees `<!-- finding:N -->` IDs it can reference in `[FINDINGS_INVALID]` markers.

**AC-5:** Tests in `runner/runner_test.go` (`package runner_test`):
- `TestParseInvalidFindingIDs_Basic` — `"some output\n[FINDINGS_INVALID: id=2 reason=already implemented]\nmore"` → `[]int{2}`
- `TestParseInvalidFindingIDs_Multiple` — two markers with ids 1 and 3 → `[]int{1, 3}` (sorted)
- `TestParseInvalidFindingIDs_Dedup` — same ID appearing twice → `[]int{2}` (deduplicated)
- `TestParseInvalidFindingIDs_Invalid` — `"[FINDINGS_INVALID: ]"` (no id field) → nil/empty slice, no panic
- `TestParseInvalidFindingIDs_Empty` — `""` → nil/empty, no panic

**AC-6:** `findingsInvalidRe` test (or included in one of the above) verifying the regexp correctly captures `id=N` from a valid marker and rejects malformed ones.

**AC-7:** `strconv` added to runner.go imports (if not already present — verify before adding).

## Tasks / Subtasks

- [x] Task 1: Add `findingsInvalidRe` regexp to `runner/runner.go` package-level vars (AC: #1, #7)
  - [x] 1.1 Add `var findingsInvalidRe = regexp.MustCompile(...)` near other finding-related regexps (~line 90-95 area)
  - [x] 1.2 Add `"strconv"` to imports if not present

- [x] Task 2: Implement `parseInvalidFindingIDs` function (AC: #2)
  - [x] 2.1 Add `func parseInvalidFindingIDs(stdout string) []int` at bottom of runner.go (near `hallucinationHash`)
  - [x] 2.2 FindAllStringSubmatch → strconv.Atoi → map[int]bool dedup → sort.Ints → return

- [x] Task 3: Insert P1 integration block in execute loop (AC: #3)
  - [x] 3.1 Insert P1 block after BLOCKER detection (~line 1466), before metric/budget checks (~line 1467)
  - [x] 3.2 Use `findingsPath := filepath.Join(r.Cfg.ProjectRoot, "review-findings.md")`
  - [x] 3.3 Call `RemoveFindings(findingsPath, invalidIDs)` → update `rr.Findings = remaining`
  - [x] 3.4 Log `finding_filtered` for each removed ID
  - [x] 3.5 Log `findings_all_filtered` with `method="p1"` when all findings removed
  - [x] 3.6 Verify: when `rr.Findings` becomes empty, existing lines ~1964-1975 handle clean-state exit

- [x] Task 4: Add `NumberFindings` call after ReviewFn (AC: #4)
  - [x] 4.1 After `rr, err := r.ReviewFn(ctx, rc)` error handling (after ~line 1874), add `NumberFindings(findingsPath)` call
  - [x] 4.2 Log warning on NumberFindings error (non-fatal — don't fail the review cycle)
  - [x] 4.3 Ensure `findingsPath` variable is set correctly using `filepath.Join(r.Cfg.ProjectRoot, "review-findings.md")`

- [x] Task 5: Unit tests for `parseInvalidFindingIDs` (AC: #5, #6)
  - [x] 5.1 `TestParseInvalidFindingIDs_Basic`: single marker → `[]int{2}`
  - [x] 5.2 `TestParseInvalidFindingIDs_Multiple`: two markers → sorted `[]int{1, 3}`
  - [x] 5.3 `TestParseInvalidFindingIDs_Dedup`: duplicate ID → `[]int{2}`
  - [x] 5.4 `TestParseInvalidFindingIDs_Invalid`: malformed → nil/empty
  - [x] 5.5 `TestParseInvalidFindingIDs_Empty`: empty string → nil/empty
  - [x] 5.6 All tests use `t.Errorf`/`t.Fatalf` for assertions (never `t.Logf`)

## Dev Notes

### Architecture & Design Context

**P1 lives in the EXECUTE loop** (~line 1312, inner `for`), NOT in the review loop. This is different from P3 which lives in the review loop (~line 1218, outer `for`). See Architecture AD-7 for the two-loop diagram.

**P1 algorithm (AD-5):**
1. After `session.ParseResult(raw, elapsed)` returns the executor's output
2. Parse `raw.Stdout` for `[FINDINGS_INVALID: id=N reason=...]` markers
3. If any found → call `RemoveFindings(findingsPath, invalidIDs)` to remove those sections
4. Update `rr.Findings = remaining` in-memory
5. If `remaining` is empty → existing clean-state path at lines ~1964-1975 handles the exit

**P1 exit mechanism (AD-6):** Same as P3 — `rr.Findings` becomes nil/empty, then existing code:
```go
// Lines ~1964-1975 runner.go (already exist, DO NOT modify):
_ = ClearFindingsFile(r.Cfg.ProjectRoot)
_ = SkipTask(r.TasksFile, taskDescFB)
break
```
Condition: `len(rr.Findings) == 0 && !rr.HasUnparsedContent`. After P1 filtering, `HasUnparsedContent` will be false.

**`rr` variable scope in execute loop:** The `rr` variable used in the execute loop is the `ReviewResult` from the OUTER review loop iteration. It's accessible inside the inner execute loop. When P1 modifies `rr.Findings`, the change propagates to the review loop's subsequent checks.

**NumberFindings call placement (AD-4):** Must happen AFTER `ReviewFn` returns successfully and BEFORE the execute phase reads `review-findings.md`. The call site is in the review loop, after `rr, err := r.ReviewFn(ctx, rc)` error handling completes (~line 1874).

**`findingsPath` variable:** Already used in runner.go at lines 1231-1232 for reading findings. The P1 block needs its own `findingsPath` declaration since it's in a different scope (execute loop body). The NumberFindings call also needs its own declaration in the review loop scope.

**Error handling for P1:** `RemoveFindings` errors are logged but non-fatal — the execute loop continues with the original findings. This prevents P1 bugs from breaking the core loop.

**Logging follows project conventions (Section 5 of architecture doc):**
- `finding_filtered`: logged for each removed finding (matches P3 convention)
- `findings_all_filtered`: logged when all findings filtered, with `method="p1"` (vs `method="p3"` for P3)

**`parseInvalidFindingIDs` is a pure function** — takes stdout string, returns `[]int`. No side effects. Easy to unit test.

**Regexp rationale:** `\[FINDINGS_INVALID:\s*id=(\d+)[^\]]*\]` captures the numeric ID while being tolerant of varying whitespace and any additional fields (like `reason=...`). The `[^\]]*` allows any content between `id=N` and the closing `]`.

**`consecutiveNoCommit` is NOT affected by P1 filtering** (AC-3 of the epic). P1 only modifies `rr.Findings` in-memory — it doesn't change any counters. The `consecutiveNoCommit` counter is managed by the `headChanged` detection later in the execute loop.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/runner.go` | MODIFY | Add `findingsInvalidRe`, `parseInvalidFindingIDs`, P1 block in execute loop, NumberFindings call in review loop |
| `runner/runner_test.go` | MODIFY | Add 5 `TestParseInvalidFindingIDs_*` unit tests |

### Critical Patterns

**Do NOT redeclare** `findingSeverityRe`, `findingAgentRe`, or `findingNumberRe` — already in `runner/runner.go` or `runner/findings.go`. Use directly.

**Do NOT modify the existing P3 block** (~lines 1910-1930) — that's Story 27.2, already implemented and working.

**P1 block insertion point must be AFTER BLOCKER detection** (~line 1466) — BLOCKER takes priority (if both BLOCKER and FINDINGS_INVALID are in stdout, BLOCKER escalation runs first and may set `needsRetry`). P1 should only run when no BLOCKER was detected, OR after BLOCKER handling completes.

**Test naming convention:** `TestParseInvalidFindingIDs_<Scenario>` — function name is the "Type" (it's a package-level function).

**Tests should be in `runner/runner_test.go`** (`package runner_test` — external test package). Since `parseInvalidFindingIDs` is unexported, tests must either:
- Be in `runner/findings_test.go` (`package runner` — white-box), OR
- The function must be exported as `ParseInvalidFindingIDs`

**Recommendation:** Keep `parseInvalidFindingIDs` unexported (internal implementation detail) and put tests in a file with `package runner` (e.g., `runner/findings_test.go` which already uses `package runner`). Alternative: create `runner/p1_internal_test.go` with `package runner`.

**`strconv` import:** Check if `strconv` is already imported in runner.go before adding. It may already be there from other numeric parsing.

**`go fmt` is mandatory** after all edits — the Edit tool doesn't auto-format Go code.

### Previous Story Intelligence (27.1 + 27.2)

**From 27.1 (findings.go):**
- `NumberFindings` and `RemoveFindings` are implemented and tested in `runner/findings.go`
- `findingNumberRe` and `findingNumberExtractRe` regexps are in `findings.go` — don't redeclare
- `RemoveFindings` returns `[]ReviewFinding` — use this to update `rr.Findings` in-memory
- `NumberFindings` is idempotent (strip-then-renumber) — safe to call multiple times
- Error wrapping: `"runner: number findings: %w"` / `"runner: remove findings: %w"`

**From 27.2 (P3 in review loop):**
- P3 state variables (`prevFindingsHash`, `hallucCount`) initialized at line 1215-1216
- P3 detection block at ~line 1910 (after checkTaskBudget, before rr.Clean)
- `hallucinationHash` function at line 2719
- 5 of 6 reset points implemented (reset on new commit deliberately omitted — see 27.2 Dev Notes)
- `crypto/sha256`, `encoding/hex`, `sort` already imported

**Key imports already in runner.go:** `regexp`, `sort`, `strings`, `fmt`, `os`, `path/filepath`, `crypto/sha256`, `encoding/hex`. Need to verify `strconv`.

### References

- [Source: docs/architecture-anti-hallucination.md#AD-5] — P1 parser placement and algorithm
- [Source: docs/architecture-anti-hallucination.md#AD-4] — NumberFindings call placement after ReviewFn
- [Source: docs/architecture-anti-hallucination.md#AD-6] — Exit via existing lines 1964-1975
- [Source: docs/architecture-anti-hallucination.md#AD-7] — P1 in execute-loop, P3 in review-loop (two different loops)
- [Source: docs/epics/epic-27-anti-hallucination-reviewer-detection-stories.md#Story 27.3] — Full AC and Gherkin scenarios
- [Source: runner/runner.go:1433] — `session.ParseResult(raw, elapsed)` in execute loop
- [Source: runner/runner.go:1442-1466] — BLOCKER detection block (P1 goes after this)
- [Source: runner/runner.go:1859] — `rr, err := r.ReviewFn(ctx, rc)` call
- [Source: runner/runner.go:1874] — ReviewFn error handling end (NumberFindings goes after)
- [Source: runner/runner.go:~1964-1975] — Existing clean-state exit path
- [Source: runner/findings.go] — `NumberFindings` and `RemoveFindings` functions (Story 27.1)
- [Source: runner/runner.go:2719] — `hallucinationHash` function (Story 27.2)
- [Source: runner/runner.go:90-95] — `findingSeverityRe`, `findingAgentRe` package-level regexps

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

{{agent_model_name_version}}

### Debug Log References

### Completion Notes List

### File List
