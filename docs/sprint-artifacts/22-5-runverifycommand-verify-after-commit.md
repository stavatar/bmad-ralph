# Story 22.5: RunVerifyCommand + Verify After Commit

Status: done

## Story

As a ralph operator,
I want an objective verification command to run after each commit,
So that test failures are detected automatically and available for error injection (Step 1).

## Acceptance Criteria

**AC-1:** Given `config.VerifyCommand = "go test ./..."`, when commit detected (headAfter != cycleStartSHA), then `RunVerifyCommand(ctx, cfg)` runs via `exec.CommandContext(ctx, "sh", "-c", cfg.VerifyCommand)`.

**AC-2:** stdout + stderr are combined, truncated to `DefaultVerifyOutputMax` (2000) characters (M-4).

**AC-3:** When truncation occurs, `\n[TRUNCATED]` is appended.

**AC-4:** Output is saved in `r.lastVerifyOutput` (available for Step 1 error injection).

**AC-5:** Log: "verify_command output available" with length.

**AC-6:** Given `VerifyCommand == ""`, when verify check, then return `"", nil` (no-op).

**AC-7:** Tests: mock command -> truncation works, empty command -> no-op, output saved after commit.

## Tasks / Subtasks

- [ ] Task 1: Implement `RunVerifyCommand(ctx, cfg)` in runner/escalation.go (AC: #1, #2, #3, #6)
  - [ ] 1.1 Add function `RunVerifyCommand(ctx context.Context, cfg *config.Config) (string, error)` in runner/escalation.go
  - [ ] 1.2 If `cfg.VerifyCommand == ""` -> return `"", nil` (no-op)
  - [ ] 1.3 Build command: `exec.CommandContext(ctx, "sh", "-c", cfg.VerifyCommand)`
  - [ ] 1.4 Set `cmd.Dir = cfg.ProjectRoot`
  - [ ] 1.5 Capture combined stdout+stderr: `cmd.CombinedOutput()`
  - [ ] 1.6 Truncate output to `DefaultVerifyOutputMax` (2000) characters
  - [ ] 1.7 If truncated: append `"\n[TRUNCATED]"`
  - [ ] 1.8 On command error (non-zero exit): still return output (test failures produce output + error)
  - [ ] 1.9 On exec error (command not found): return wrapped error
- [ ] Task 2: Add `lastVerifyOutput` field to Runner struct (AC: #4)
  - [ ] 2.1 Add `lastVerifyOutput string` field to Runner struct (unexported)
- [ ] Task 3: Wire verify after commit in runner.go (AC: #4, #5)
  - [ ] 3.1 After commit detection (line ~1306, `else` branch where `consecutiveNoCommit = 0`)
  - [ ] 3.2 Call `RunVerifyCommand(ctx, r.Cfg)` and save to `r.lastVerifyOutput`
  - [ ] 3.3 Log: "verify_command output available" with `len(r.lastVerifyOutput)`
  - [ ] 3.4 Verify errors are NOT fatal — log warning but continue execution
  - [ ] 3.5 Place AFTER diff stats collection but BEFORE similarity detection (verify is independent)
- [ ] Task 4: Use `DefaultVerifyOutputMax` constant from Story 22.1 (AC: #2)
  - [ ] 4.1 Reference `config.DefaultVerifyOutputMax` (2000) for truncation limit
- [ ] Task 5: Write tests (AC: #7)
  - [ ] 5.1 `TestRunVerifyCommand_Success`: command returns output, verify captured correctly
  - [ ] 5.2 `TestRunVerifyCommand_Truncation`: output > 2000 chars -> truncated + `[TRUNCATED]` marker
  - [ ] 5.3 `TestRunVerifyCommand_ExactlyAtLimit`: output == 2000 chars -> no truncation
  - [ ] 5.4 `TestRunVerifyCommand_EmptyCommand`: VerifyCommand="" -> returns "", nil
  - [ ] 5.5 `TestRunVerifyCommand_CommandFails`: non-zero exit -> stderr captured in output
  - [ ] 5.6 `TestRunVerifyCommand_LastVerifyOutputStored`: after commit, r.lastVerifyOutput has content
  - [ ] 5.7 `TestRunVerifyCommand_TruncationMarker`: verify `\n[TRUNCATED]` is appended (not just truncated)
  - [ ] 5.8 Table-driven: truncation boundary tests (1999, 2000, 2001 chars)

## Dev Notes

### Architecture & Design Context

**RunVerifyCommand is the objective test signal** for the escalation ladder. Unlike Claude's subjective assessment ("tests pass"), verify_command runs actual project tests and captures real error output. This output feeds Step 1 (error injection) — giving Claude concrete error messages to fix.

**Non-fatal design:** Verify command failure does NOT stop execution. The output is captured for error injection, but the task continues normally. This is intentional — verify is an enhancement, not a gate.

**Truncation (M-4):** Verify output can be very large (full test suite output). Truncating to 2000 characters prevents prompt bloat when output is injected in Step 1. The `[TRUNCATED]` marker tells Claude the output was cut.

**Shell execution:** `sh -c` allows complex commands like `go test ./... 2>&1 | head -100`. On Windows/WSL, `sh` is available. The command string is from user config, not hardcoded.

**CombinedOutput vs separate:** We use `CombinedOutput()` to capture both stdout and stderr in order. Test frameworks often write to stderr (Go's `testing` package writes failures to stdout, but compilation errors go to stderr).

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/escalation.go` | Add `RunVerifyCommand` function | Extends existing escalation.go (after ParseBlocker from 22.6) |
| `runner/runner.go` | Add `lastVerifyOutput` field to Runner struct (line ~786) | Unexported field |
| `runner/runner.go` | Wire verify call after commit detection (line ~1306) | After diff stats, before similarity |
| `runner/escalation_test.go` | Add 8 test scenarios | Table-driven truncation tests |

### Project Structure Notes

- `exec.CommandContext` required (never bare `exec.Command`)
- `cmd.Dir = cfg.ProjectRoot` must be set explicitly
- Error wrapping: `fmt.Errorf("runner: verify command: %w", err)`
- `DefaultVerifyOutputMax` from config package (Story 22.1 constant)
- **Platform consideration:** `sh -c` works on Linux/macOS/WSL. For native Windows without WSL, `cmd /c` would be needed — out of scope (ralph targets WSL per project context)

### Critical Patterns

- **Command error != execution error:** `cmd.CombinedOutput()` returns both output AND error when command exits non-zero. We want the OUTPUT even on error (that's the whole point — test failures produce useful error messages). Only truly broken execution (command not found, permission denied) should return an error without output.
- **Truncation at character boundary:** `output[:DefaultVerifyOutputMax]` may cut a UTF-8 multi-byte character. For MVP this is acceptable — the output is informational, not parsed programmatically.
- **lastVerifyOutput lifecycle:** Set after each commit detection. Persists until next commit or task completion. Step 1 (Story 23.1) reads this field when injecting errors.
- **Empty after no-op:** When VerifyCommand is empty, lastVerifyOutput stays at its previous value. This is fine — Step 1 checks VerifyCommand emptiness separately.

### Testing Approach

- **Real shell commands in tests:** Use `echo "test output"` or write a small script to t.TempDir(). The self-reexec pattern (TestMain) is NOT needed here — we're testing shell command execution, not Claude sessions.
- **t.Skip on WSL for shell tests:** If shell behavior differs, use `t.Skipf` with documented reason.
- **Truncation boundary tests:** Test at 1999 (no truncation), 2000 (exact, no truncation), 2001 (truncated + marker). Use a script that generates exact-length output.

### References

- [Source: docs/epics-escalation-ladder.md#Story 22.5] — Full AC and technical notes
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#M-4] — Truncate verify output to 2000 chars
- [Source: runner/runner.go:769-786] — Runner struct (add lastVerifyOutput field)
- [Source: runner/runner.go:1306-1354] — Commit detection block (verify integration point)
- [Source: config/config.go:98-106] — DefaultVerifyOutputMax constant (from Story 22.1)
- [Source: docs/project-context.md#Subprocess] — exec.CommandContext requirement

## Dev Agent Record

### Context Reference

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
