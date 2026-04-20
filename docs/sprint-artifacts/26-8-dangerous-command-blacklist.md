# Story 26.8: Dangerous command blacklist

Status: done

## Story

As a ralph runner,
I want to block dangerous commands from being auto-executed as env-fix,
So that destructive operations (rm -rf, drop, format) require human approval.

## Acceptance Criteria

**AC-1:** `IsDangerousCommand(cmd string) bool` returns true if the command string contains any blacklisted substring.

**AC-2:** Blacklist includes at minimum: `rm -rf`, `drop`, `--force`, `reset --hard`, `format`, `del /f`, `sudo rm`.

**AC-3:** If a fix command is dangerous: log a warning and treat the env issue as ENV_BLOCKED (no auto-fix, requires human gate or halt).

**AC-4:** Given a safe command like `npm install pnpm`, `IsDangerousCommand` returns false.

**AC-5:** Tests: each command from blacklist individually, safe commands return false, edge case — dangerous substring inside a longer word (e.g., `information` contains `format`).

## Tasks / Subtasks

- [x] Task 1: Define `DangerousCommands` blacklist (AC: #2)
  - [x] 1.1 Add `var DangerousCommands = []string{...}` to `runner/env_detect.go`
  - [x] 1.2 Include: `"rm -rf"`, `"drop "`, `"--force"`, `"reset --hard"`, `"format "`, `"del /f"`, `"sudo rm"`
  - [x] 1.3 Note: trailing space in `"drop "` and `"format "` to avoid false positives with `dropdown`, `information`
- [x] Task 2: Implement `IsDangerousCommand` function (AC: #1, #4)
  - [x] 2.1 Add to `runner/env_detect.go` next to `DefaultEnvPatterns`
  - [x] 2.2 Iterate `DangerousCommands`, use `strings.Contains(strings.ToLower(cmd), pattern)` for case-insensitive match
  - [x] 2.3 Return true on first match
  - [x] 2.4 Doc comment: "IsDangerousCommand reports whether cmd contains any blacklisted destructive command."
- [x] Task 3: Integrate into env recovery flow (AC: #3)
  - [x] 3.1 In Story 26.7 orchestration (runner.go), after GenerateEnvFixTask or after parsing ENV_SETUP fixCmd
  - [x] 3.2 If `IsDangerousCommand(fixCmd)` → log warning, treat as ENV_BLOCKED
  - [x] 3.3 Note: this integration happens in Story 26.7's code, but the check function is implemented here
- [x] Task 4: Write tests (AC: #5)
  - [x] 4.1 `TestIsDangerousCommand_Blacklist` table-driven: each pattern from DangerousCommands → true
  - [x] 4.2 `TestIsDangerousCommand_Safe` table-driven: `npm install`, `go build`, `pnpm install`, `pip install` → false
  - [x] 4.3 `TestIsDangerousCommand_CaseInsensitive`: `RM -RF /tmp` → true
  - [x] 4.4 `TestIsDangerousCommand_EdgeCases`: `information` → false (not `format` match due to trailing space), `dropdown` → false (not `drop` match due to trailing space)
  - [x] 4.5 `TestIsDangerousCommand_Empty`: empty string → false

## Dev Notes

### Architecture & Design Context

**IsDangerousCommand is a simple guard function** — no side effects, no I/O. It lives in `runner/env_detect.go` alongside the env detection logic because it's part of the same subsystem (env auto-recovery safety).

**Trailing space trick for word boundaries:** Blacklist entries like `"drop "` and `"format "` include a trailing space to avoid false positives with words like `dropdown` and `information`. This is a pragmatic approach that works for most cases without introducing regex complexity. Edge case: `"drop\n"` or `"drop\t"` won't match — acceptable for MVP.

**Integration with Story 26.7:** The `IsDangerousCommand` check is called in two places in the orchestration flow:
1. After parsing `ENV_SETUP` fix_command — check the executor-suggested command
2. After `GenerateEnvFixTask` — check the LLM-generated fix-task for dangerous commands

If dangerous: the issue is reclassified as ENV_BLOCKED and goes through the halt/gate path instead of auto-fix.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/env_detect.go` | Add DangerousCommands var + IsDangerousCommand function | Next to DefaultEnvPatterns |
| `runner/env_detect_test.go` | Add 5 test scenarios | Table-driven |

### Project Structure Notes

- `DangerousCommands` is an exported `[]string` — allows inspection in tests and potential config override in future
- `IsDangerousCommand` is a package-level function (not a method) — pure function with no dependencies
- Case-insensitive via `strings.ToLower` — commands may have varied casing

### Critical Patterns

- **KISS approach:** `strings.Contains` with a flat list. No regex, no config files, no pattern weights. Simple and auditable.
- **Word boundary via trailing space:** `"drop "` not `"drop"` to avoid matching `dropdown`. Document this in code comment.
- **False positive awareness:** `--force` will match `npm install --force` which IS dangerous for env-fix. This is intentional — `--force` flags should trigger human review.
- **No error return:** `IsDangerousCommand` returns bool, not error. Blacklist is hardcoded and cannot fail.

### References

- [Source: docs/epics-env-auto-recovery.md#Story 26.8] — Full AC and context
- [Source: docs/sprint-artifacts/tech-spec-env-auto-recovery.md#Story 26.8] — Tech-spec AC details
- [Source: runner/prompts/execute.md:29] — Rule 2: destructive commands reference
