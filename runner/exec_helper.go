package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// MaxCapturedStderrSize bounds the stderr buffer in RunCommandCapture to 1 MB.
// Rationale: 1 MB is enough to capture the largest realistic git/pnpm/vitest
// stderr (typical: 1-50 KB; pathological pre-commit hook loops: 100-500 KB).
// Setting the bound higher (e.g., unlimited) would risk OOM on broken verify
// scripts that emit gigabytes (observed in production smoke-test 2026-04-27).
// Setting it lower (e.g., 64 KB) would silently truncate the stash error class
// that motivated this story.
const MaxCapturedStderrSize = 1 * 1024 * 1024

// DefaultStderrSnippetSize bounds DEBUG-level success-log stderr snippets at
// 4 KB. Used by callers to format short DEBUG diagnostics; not enforced by
// RunCommandCapture itself.
const DefaultStderrSnippetSize = 4 * 1024

// truncatingWriter is an io.Writer that records up to limit bytes into buf and
// counts the total bytes that callers attempted to write (incl. the dropped
// tail). Used as cmd.Stderr in RunCommandCapture so overflowing stderr does
// not exhaust process memory while preserving the size-of-dropped-tail in logs.
type truncatingWriter struct {
	buf    *bytes.Buffer
	limit  int
	total  int
	capped bool
}

func (w *truncatingWriter) Write(p []byte) (int, error) {
	w.total += len(p)
	remaining := w.limit - w.buf.Len()
	if remaining <= 0 {
		w.capped = true
		return len(p), nil
	}
	if len(p) <= remaining {
		w.buf.Write(p)
		return len(p), nil
	}
	w.buf.Write(p[:remaining])
	w.capped = true
	return len(p), nil
}

// RunCommandCapture executes cmd, capturing stdout and stderr separately into
// in-memory buffers and measuring wall-clock duration. Stderr is ALWAYS
// returned (even when err == nil) — callers pass it into WrapExecError or
// DEBUG-level logs. Duration is ALWAYS returned (zero only when cmd.Run() did
// not start) — callers log it as `duration_ms` to satisfy timing observability
// without per-callsite time.Now() bookkeeping.
//
// Stderr is truncated only when total bytes written to the pipe exceed
// MaxCapturedStderrSize (1 MB). Truncation appends a marker
// "[stderr truncated, total N bytes]" so the size of the dropped tail is
// visible in logs. Truncation never silently drops data without the marker.
//
// stdout is NOT subject to MaxCapturedStderrSize (callers parse stdout structurally).
//
// Use this helper instead of cmd.Output() / cmd.Run() for any external command
// whose stderr is diagnostic signal (git, claude CLI, sh -c verify, etc.).
// Counter-example: session/session.go:97-105 already captures stderr via
// per-call buffer and is the canonical pattern this helper generalizes.
//
// The ctx parameter is currently unused inside the helper (cmd is created with
// CommandContext by the caller), but is retained for API symmetry with
// session.Execute and to enable future telemetry (e.g., per-context tracing).
func RunCommandCapture(_ context.Context, cmd *exec.Cmd) (stdout []byte, stderr []byte, duration time.Duration, err error) {
	var stdoutBuf bytes.Buffer
	var stderrBuf bytes.Buffer
	tw := &truncatingWriter{buf: &stderrBuf, limit: MaxCapturedStderrSize}
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = tw

	start := time.Now()
	runErr := cmd.Run()
	duration = time.Since(start)

	out := stderrBuf.Bytes()
	if tw.capped {
		out = append(out, []byte(fmt.Sprintf("[stderr truncated, total %d bytes]", tw.total))...)
	}
	return stdoutBuf.Bytes(), out, duration, runErr
}

// WrapExecError standardizes external-command error wrapping. Format:
//
//	"runner: <op>: exit <code>: <stderr-trimmed>: <inner err>"
//
// When stderr is empty:
//
//	"runner: <op>: <inner err>"
//
// When err is *exec.ExitError, exitCode is taken from err.ExitCode(); otherwise
// the "exit <code>:" segment is omitted entirely. inner err is preserved via %w
// so callers' errors.Is / errors.As continue to work.
//
// The cmd parameter is intentionally NOT in the signature: cmd.Args[0] usually
// duplicates op, and passing *exec.Cmd would couple this helper to os/exec
// without benefit. Callers that need cmd.Args in the message format the op
// string explicitly (e.g., op = fmt.Sprintf("git %s", strings.Join(cmd.Args[1:], " "))).
func WrapExecError(op string, stderr []byte, err error) error {
	if err == nil {
		return nil
	}
	trimmed := strings.TrimSpace(string(stderr))
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if trimmed == "" {
			return fmt.Errorf("runner: %s: exit %d: %w", op, exitErr.ExitCode(), err)
		}
		return fmt.Errorf("runner: %s: exit %d: %s: %w", op, exitErr.ExitCode(), trimmed, err)
	}
	if trimmed == "" {
		return fmt.Errorf("runner: %s: %w", op, err)
	}
	return fmt.Errorf("runner: %s: %s: %w", op, trimmed, err)
}
