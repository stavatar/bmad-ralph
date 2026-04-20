# Story 26.2: JSONL error pattern registry + detector

Status: done

## Story

As a ralph runner,
I want to detect environment issues from Claude session JSONL logs,
So that I can identify env problems even when executor doesn't signal them explicitly.

## Acceptance Criteria

**AC-1:** `EnvPattern` struct contains: `Pattern *regexp.Regexp`, `Category string`, `FixTemplate string`.

**AC-2:** `DefaultEnvPatterns` is a `[]EnvPattern` including at minimum: `command not found`, `Cannot find module`, `ECONNREFUSED`, `not generated`, `node_modules.*not found`.

**AC-3:** `DetectEnvIssues(jsonlPath string) ([]EnvIssue, error)` parses the JSONL file, matches `tool_result` entries with `is_error: true` against DefaultEnvPatterns, and returns detected issues.

**AC-4:** `EnvIssue` struct contains: `Category string`, `Detail string` (matched text snippet), `FixCmd string` (from FixTemplate), `Count int` (how many times this category was seen).

**AC-5:** Deduplication: the same error category occurring 5 times results in 1 EnvIssue with Count=5.

**AC-6:** Given JSONL file contains no env errors (or no tool_result errors at all), when `DetectEnvIssues` is called, then it returns an empty slice and nil error.

**AC-7:** Given JSONL file does not exist or is unreadable, when `DetectEnvIssues` is called, then it returns nil slice and a wrapped error.

**AC-8:** Tests: each pattern from DefaultEnvPatterns matched individually, no match, multiple different errors, dedup count, file not found error, malformed JSONL lines (skipped silently).

## Tasks / Subtasks

- [x] Task 1: Create `runner/env_detect.go` with types (AC: #1, #4)
  - [x]1.1 Define `EnvPattern` struct: `Pattern *regexp.Regexp`, `Category string`, `FixTemplate string`
  - [x]1.2 Define `EnvIssue` struct: `Category string`, `Detail string`, `FixCmd string`, `Count int`
- [x] Task 2: Define `DefaultEnvPatterns` registry (AC: #2)
  - [x]2.1 Package-level `var DefaultEnvPatterns = []EnvPattern{...}`
  - [x]2.2 Patterns: `command not found` (category: "missing_tool"), `Cannot find module` (category: "missing_module"), `ECONNREFUSED` (category: "service_down"), `not generated` (category: "codegen_missing"), `node_modules.*not found` (category: "missing_deps")
  - [x]2.3 FixTemplate for each: suggested fix command template (e.g., "npm install" for missing_deps)
- [x] Task 3: Implement JSONL parsing helper (AC: #3, #7)
  - [x]3.1 Open file, scan line by line with `bufio.Scanner`
  - [x]3.2 Parse each line as JSON: `{"sessionId": "...", "message": {"role": "...", "content": [...]}}`
  - [x]3.3 For each message, iterate `content` array looking for `type: "tool_result"` with `is_error: true`
  - [x]3.4 Extract error text from `content` field (may be string or nested object)
  - [x]3.5 Skip malformed lines (log nothing — JSONL files may have partial writes)
  - [x]3.6 File not found → return wrapped error
- [x] Task 4: Implement `DetectEnvIssues` with pattern matching and dedup (AC: #3, #5, #6)
  - [x]4.1 Collect all error texts from JSONL
  - [x]4.2 For each error text, match against each pattern in `DefaultEnvPatterns`
  - [x]4.3 Dedup by category: `map[string]*EnvIssue` — increment Count on repeat matches
  - [x]4.4 `Detail` = first matched error text snippet for that category
  - [x]4.5 `FixCmd` = pattern's `FixTemplate`
  - [x]4.6 Return slice of unique EnvIssues
- [x] Task 5: Write tests (AC: #8)
  - [x]5.1 `TestDetectEnvIssues_CommandNotFound`: JSONL with `bash: pnpm: command not found` → category "missing_tool"
  - [x]5.2 `TestDetectEnvIssues_CannotFindModule`: JSONL with `Cannot find module 'dotenv'` → category "missing_module"
  - [x]5.3 `TestDetectEnvIssues_ECONNREFUSED`: JSONL with `ECONNREFUSED 127.0.0.1:5432` → category "service_down"
  - [x]5.4 `TestDetectEnvIssues_NotGenerated`: JSONL with `prisma client not generated` → category "codegen_missing"
  - [x]5.5 `TestDetectEnvIssues_NodeModulesNotFound`: JSONL with `node_modules/react not found` → category "missing_deps"
  - [x]5.6 `TestDetectEnvIssues_NoMatch`: JSONL with only non-env errors → empty slice
  - [x]5.7 `TestDetectEnvIssues_Dedup`: same error 5 times → 1 issue with Count=5
  - [x]5.8 `TestDetectEnvIssues_MultipleDifferent`: two different env errors → 2 EnvIssues
  - [x]5.9 `TestDetectEnvIssues_FileNotFound`: non-existent path → error
  - [x]5.10 `TestDetectEnvIssues_MalformedJSONL`: mix of valid and invalid lines → valid errors matched, invalid skipped
  - [x]5.11 `TestDetectEnvIssues_EmptyFile`: empty JSONL → empty slice, nil error
  - [x]5.12 Helper: `writeTestJSONL(t, dir, lines)` — creates temp JSONL file from line structs

## Dev Notes

### Architecture & Design Context

**New file `runner/env_detect.go`** — this is the only story in Epic 26 that creates a new file. It houses all JSONL detection logic, keeping it separate from the signal-based parsing in `escalation.go`. This separation makes sense because JSONL detection is file-I/O based while signal parsing is pure string matching.

**JSONL structure:** Claude Code writes session transcripts as newline-delimited JSON. Each line is an object with `sessionId` and `message`. The `message.content` is an array where each element has a `type` field. We only care about `type: "tool_result"` entries where `is_error` is true — these contain error output from tool invocations (Bash commands, file operations, etc.).

**JSONL parsing approach:** Use `json.RawMessage` for flexible content parsing since the JSONL schema is not formally versioned. Parse only what we need:
```go
type jsonlLine struct {
    Message struct {
        Content []json.RawMessage `json:"content"`
    } `json:"message"`
}

type contentBlock struct {
    Type    string `json:"type"`
    IsError bool   `json:"is_error"`
    Content string `json:"content"` // may also be nested
}
```

**Deduplication strategy:** Use `map[string]*EnvIssue` keyed by `Category`. First match creates the entry with `Count=1`, subsequent matches increment `Count`. `Detail` captures the first matched error text — subsequent matches might have different text but same category.

**FixTemplate is a hint, not a command:** The `FixTemplate` in `EnvPattern` provides a suggested fix command (e.g., "npm install" for missing_deps). In Story 26.4, the LLM will use this as context when generating the actual fix-task. The template is NOT executed directly.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/env_detect.go` | Create new file | EnvPattern, EnvIssue, DefaultEnvPatterns, DetectEnvIssues |
| `runner/env_detect_test.go` | Create new file | 12 test scenarios + helper |

### Project Structure Notes

- Package: `runner` (not a sub-package — flat structure in runner/)
- Dependencies: `encoding/json`, `bufio`, `os`, `regexp`, `fmt` — no new external deps
- Error wrapping: `fmt.Errorf("runner: detect env: %w", err)` for file I/O errors
- JSONL path construction is NOT in this story — Story 26.7 constructs the path from session ID + project root

### Critical Patterns

- **Registry extensibility:** Adding a new env pattern = adding one line to `DefaultEnvPatterns`. No code changes needed for new patterns.
- **Graceful JSONL handling:** Malformed lines are silently skipped (no error, no log). JSONL files may have partial writes from crashes.
- **No content[].content nesting:** The `content` field in `tool_result` blocks can be either a string or an array of objects. For MVP, handle the string case and skip complex nested content.
- **bufio.Scanner default buffer:** Default 64KB buffer should be sufficient for JSONL lines. If lines are longer, `Scanner.Buffer()` can increase the limit, but this is unlikely for tool_result content.
- **Test JSONL fixtures:** Create JSONL content as Go string literals in tests (not external fixture files) — keeps tests self-contained and avoids fixture management overhead.

### References

- [Source: docs/epics-env-auto-recovery.md#Story 26.2] — Full AC and context
- [Source: docs/sprint-artifacts/tech-spec-env-auto-recovery.md#Story 26.2] — Tech-spec AC details
- [Source: docs/sprint-artifacts/tech-spec-env-auto-recovery.md#Session JSONL] — JSONL format and path construction
- [Source: runner/escalation.go:37-49] — blockerRE pattern (regex style reference)
- [Source: runner/scan.go:42-71] — ScanTasks (file parsing pattern reference)
