# Story 26.1: ENV_SETUP/ENV_BLOCKED signal protocol + parser

Status: done

## Story

As a ralph runner,
I want to parse ENV_SETUP and ENV_BLOCKED signals from executor output,
So that I can detect environment issues reported by the executor.

## Acceptance Criteria

**AC-1:** Given executor output contains `[ENV_SETUP: description | fix_command]`, when `ParseEnvSetup(output)` is called, then it returns `(description, fixCmd string)` with both fields correctly parsed and trimmed.

**AC-2:** Regex `envSetupRE` parses format `[ENV_SETUP: description | fix_command]` — case-insensitive, lazy match (first occurrence).

**AC-3:** Regex `envBlockedRE` parses format `[ENV_BLOCKED: description]` — case-insensitive, lazy match (first occurrence).

**AC-4:** Given executor output contains `[ENV_BLOCKED: description]`, when `ParseEnvBlocked(output)` is called, then it returns the description string (trimmed).

**AC-5:** Pipe `|` inside description or fixCmd does not break parsing — the first `|` is used as the separator between description and fix_command.

**AC-6:** Given executor output does not contain any ENV signals, when parsers are called, then they return empty strings.

**AC-7:** Tests: valid signal, missing signal, malformed, multiple signals (take first), empty fields, pipe in fixCmd, case insensitive, whitespace trimming.

## Tasks / Subtasks

- [x] Task 1: Add `envSetupRE` regex to runner/escalation.go (AC: #2, #5)
  - [x] 1.1 Define `envSetupRE = regexp.MustCompile(...)` at package level, next to `blockerRE`
  - [x] 1.2 Pattern: `(?i)\[ENV_SETUP:\s*(.+?)\]` — single capture + SplitN at first `|` (Dev Notes alternative)
  - [x] 1.3 Note: capture group = full bracket content, split at first `|` for description/fix_command
- [x] Task 2: Add `envBlockedRE` regex to runner/escalation.go (AC: #3)
  - [x] 2.1 Define `envBlockedRE = regexp.MustCompile(...)` at package level, next to `envSetupRE`
  - [x] 2.2 Pattern: `(?i)\[ENV_BLOCKED:\s*(.+?)\]` — same style as `blockerRE`
- [x] Task 3: Implement `ParseEnvSetup` function (AC: #1, #5, #6)
  - [x] 3.1 Signature: `ParseEnvSetup(rawOutput string) (description, fixCmd string)`
  - [x] 3.2 Use `envSetupRE.FindStringSubmatch(rawOutput)` + `strings.SplitN(content, "|", 2)`
  - [x] 3.3 Return `strings.TrimSpace` on both captures
  - [x] 3.4 Return `("", "")` if no match
- [x] Task 4: Implement `ParseEnvBlocked` function (AC: #4, #6)
  - [x] 4.1 Signature: `ParseEnvBlocked(rawOutput string) string`
  - [x] 4.2 Pattern follows `ParseBlocker` exactly — `envBlockedRE.FindStringSubmatch`, return trimmed
  - [x] 4.3 Return `""` if no match
- [x] Task 5: Write tests (AC: #7)
  - [x] 5.1 `TestParseEnvSetup` table-driven: valid signal, no signal, multiple (first match), case insensitive, whitespace trimming, no pipe, malformed
  - [x] 5.2 `TestParseEnvBlocked` table-driven: valid signal, no signal, multiple (first match), case insensitive, whitespace trimming, empty, malformed
  - [x] 5.3 `TestParseEnvSetup_PipeInFixCmd`: `[ENV_SETUP: missing pnpm | npm install -g pnpm | --force]` → description="missing pnpm", fixCmd="npm install -g pnpm | --force" (everything after first pipe)
  - [x] 5.4 `TestParseEnvSetup_EmptyFields`: `[ENV_SETUP: | ]` → both empty after trim

## Dev Notes

### Architecture & Design Context

**ParseEnvSetup and ParseEnvBlocked follow the exact same pattern as ParseBlocker** (runner/escalation.go:43). The only difference is:
- ParseBlocker: one capture group (reason)
- ParseEnvBlocked: one capture group (description) — effectively identical to ParseBlocker
- ParseEnvSetup: two capture groups (description + fixCmd) separated by first `|`

**Pipe separator design:** The `|` in `[ENV_SETUP: desc | cmd]` separates description from fix command. Since fix commands can contain `|` (e.g., piped shell commands), the regex must use lazy match for description (`(.+?)`) and greedy/lazy for fixCmd such that everything between first `|` and closing `]` is the fixCmd. Alternative approach: use `strings.SplitN` on the full match with N=2 to split at first `|`.

**Regex vs SplitN trade-off:** The cleanest approach may be to use a single-capture regex for the entire bracket content (like `blockerRE`), then `strings.SplitN(content, "|", 2)` to split description and fixCmd. This avoids complex regex grouping and naturally handles pipes in fixCmd. Example:
```go
var envSetupContentRE = regexp.MustCompile(`(?i)\[ENV_SETUP:\s*(.+?)\]`)
// Then in ParseEnvSetup:
// content := match[1]
// parts := strings.SplitN(content, "|", 2)
// description = strings.TrimSpace(parts[0])
// fixCmd = strings.TrimSpace(parts[1])
```

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/escalation.go` | Add envSetupRE, envBlockedRE, ParseEnvSetup, ParseEnvBlocked | Next to blockerRE/ParseBlocker (~line 39-49) |
| `runner/escalation_test.go` | Add TestParseEnvSetup, TestParseEnvBlocked | Next to TestParseBlocker (~line 20) |

### Project Structure Notes

- Package: `runner` (internal, not exported beyond runner)
- Both functions are pure (no side effects, no I/O) — easy to test
- Follow existing naming: `ParseBlocker` → `ParseEnvSetup`, `ParseEnvBlocked`
- Doc comment style: match ParseBlocker — "extracts X from raw session output. Returns Y, or Z if not found."

### Critical Patterns

- **Regex at package level:** `regexp.MustCompile` as package-level `var` — panics at startup if regex is invalid, caught immediately.
- **Case-insensitive:** `(?i)` prefix — executor may write `[env_setup:]` or `[ENV_SETUP:]`.
- **First match only:** `FindStringSubmatch` returns first match — multiple ENV_SETUP signals take the first one (matches ParseBlocker behavior).
- **TrimSpace on captures:** Always trim captures — executor may include extra spaces.
- **Error wrapping not needed:** These are pure parsers returning empty strings on no-match, not errors (matches ParseBlocker API).

### References

- [Source: docs/epics-env-auto-recovery.md#Story 26.1] — Full AC and context
- [Source: docs/sprint-artifacts/tech-spec-env-auto-recovery.md#Story 26.1] — Tech-spec AC details
- [Source: runner/escalation.go:37-49] — blockerRE and ParseBlocker (pattern to follow)
- [Source: runner/escalation_test.go:20-60] — TestParseBlocker (test pattern to follow)
