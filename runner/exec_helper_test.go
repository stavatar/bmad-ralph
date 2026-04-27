package runner

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// shPath returns the path to a POSIX sh binary, or "" if none is available.
// Used for tests that invoke shell pipelines; on Windows hosts without WSL/git-bash
// these tests skip with t.Skip rather than fail.
func shPath(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("sh")
	if err != nil {
		return ""
	}
	return p
}

// TestRunCommandCapture_CapturesStderrOnFailure (AC-8): a failing command's
// stderr is captured into the returned slice; WrapExecError surfaces it in the
// error message together with the op label and exit code.
func TestRunCommandCapture_CapturesStderrOnFailure(t *testing.T) {
	sh := shPath(t)
	if sh == "" {
		t.Skip("sh not available on this host")
	}
	cmd := exec.Command(sh, "-c", "echo to_stdout; echo to_stderr 1>&2; exit 1")
	stdout, stderr, dur, err := RunCommandCapture(context.Background(), cmd)

	if err == nil {
		t.Fatalf("RunCommandCapture: want error, got nil")
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("err type: want *exec.ExitError via errors.As, got %T (%v)", err, err)
	}
	if exitErr.ExitCode() != 1 {
		t.Errorf("exit code: want 1, got %d", exitErr.ExitCode())
	}
	if !strings.Contains(string(stdout), "to_stdout") {
		t.Errorf("stdout: want 'to_stdout', got %q", string(stdout))
	}
	if !strings.Contains(string(stderr), "to_stderr") {
		t.Errorf("stderr: want 'to_stderr', got %q", string(stderr))
	}
	if dur <= 0 {
		t.Errorf("duration: want > 0, got %v", dur)
	}

	wrapped := WrapExecError("test op", stderr, err)
	wrappedMsg := wrapped.Error()
	if !strings.Contains(wrappedMsg, "test op") {
		t.Errorf("WrapExecError msg: want 'test op', got %q", wrappedMsg)
	}
	if !strings.Contains(wrappedMsg, "to_stderr") {
		t.Errorf("WrapExecError msg: want 'to_stderr', got %q", wrappedMsg)
	}
	if !strings.Contains(wrappedMsg, "exit 1") {
		t.Errorf("WrapExecError msg: want 'exit 1', got %q", wrappedMsg)
	}
}

// TestRunCommandCapture_CapturesStderrOnSuccess (AC-9): a command that exits 0
// but writes to stderr still has its stderr captured (graceful — callers can
// log it as DEBUG without consulting err).
func TestRunCommandCapture_CapturesStderrOnSuccess(t *testing.T) {
	sh := shPath(t)
	if sh == "" {
		t.Skip("sh not available on this host")
	}
	cmd := exec.Command(sh, "-c", "echo to_stderr 1>&2")
	stdout, stderr, _, err := RunCommandCapture(context.Background(), cmd)
	if err != nil {
		t.Fatalf("RunCommandCapture: unexpected error: %v", err)
	}
	if !strings.Contains(string(stderr), "to_stderr") {
		t.Errorf("stderr: want 'to_stderr', got %q", string(stderr))
	}
	if len(stdout) != 0 {
		t.Errorf("stdout: want empty, got %q", string(stdout))
	}
}

// TestWrapExecError_FormatWithStderr (AC-10): when stderr is non-empty and err
// is *exec.ExitError, the format is
// "runner: <op>: exit <code>: <stderr>: <inner>", with the inner err preserved
// via errors.As for unwrap chains.
func TestWrapExecError_FormatWithStderr(t *testing.T) {
	sh := shPath(t)
	if sh == "" {
		t.Skip("sh not available on this host")
	}
	cmd := exec.Command(sh, "-c", "exit 7")
	if err := cmd.Run(); err == nil {
		t.Fatalf("setup: cmd.Run want error, got nil")
	} else {
		wrapped := WrapExecError("git stash", []byte("fatal: nothing to stash"), err)
		msg := wrapped.Error()
		if !strings.Contains(msg, "runner: git stash:") {
			t.Errorf("prefix: want 'runner: git stash:', got %q", msg)
		}
		if !strings.Contains(msg, "exit 7") {
			t.Errorf("exit segment: want 'exit 7', got %q", msg)
		}
		if !strings.Contains(msg, "fatal: nothing to stash") {
			t.Errorf("stderr segment: want 'fatal: nothing to stash', got %q", msg)
		}
		var exitErr *exec.ExitError
		if !errors.As(wrapped, &exitErr) {
			t.Errorf("errors.As(wrapped, *exec.ExitError): want true, got false")
		}
	}
}

// TestWrapExecError_FormatWithoutStderr (AC-10): when stderr is empty and err
// is a plain error (not *exec.ExitError), the format omits the "exit N:"
// segment entirely and contains no double-colon glitch.
func TestWrapExecError_FormatWithoutStderr(t *testing.T) {
	wrapped := WrapExecError("git stash", []byte{}, errors.New("inner"))
	msg := wrapped.Error()
	want := "runner: git stash: inner"
	if msg != want {
		t.Errorf("WrapExecError msg: want %q, got %q", want, msg)
	}
	// Guard against double-colon glitch.
	if strings.Contains(msg, "::") {
		t.Errorf("WrapExecError msg has double colon: %q", msg)
	}
}

// TestWrapExecError_NilError (additional sanity): nil err returns nil so callers
// can WrapExecError unconditionally on the failure path.
func TestWrapExecError_NilError(t *testing.T) {
	if got := WrapExecError("op", []byte("anything"), nil); got != nil {
		t.Errorf("WrapExecError(nil err): want nil, got %v", got)
	}
}

// TestRunCommandCapture_StderrOverflow_Truncated (AC-10b): stderr larger than
// MaxCapturedStderrSize is truncated and a marker recording the actual byte
// count is appended.
func TestRunCommandCapture_StderrOverflow_Truncated(t *testing.T) {
	sh := shPath(t)
	if sh == "" {
		t.Skip("sh not available on this host")
	}
	// Emit exactly 2 MiB to stderr then exit 1.
	const target = 2 * 1024 * 1024
	cmd := exec.Command(sh, "-c", "yes 'x' | head -c "+strconv.Itoa(target)+" 1>&2; exit 1")
	_, stderr, _, err := RunCommandCapture(context.Background(), cmd)
	if err == nil {
		t.Fatalf("RunCommandCapture: want exit error, got nil")
	}
	// Allow some slack for the marker tail.
	if len(stderr) > MaxCapturedStderrSize+128 {
		t.Errorf("stderr length: want <= %d, got %d", MaxCapturedStderrSize+128, len(stderr))
	}
	if !bytes.Contains(stderr, []byte("[stderr truncated, total ")) {
		t.Errorf("stderr: want truncation marker, got tail %q", string(stderr[max(0, len(stderr)-80):]))
	}
	re := regexp.MustCompile(`\[stderr truncated, total (\d+) bytes\]`)
	m := re.FindSubmatch(stderr)
	if m == nil {
		t.Fatalf("stderr: marker did not match regex")
	}
	totalRecorded, perr := strconv.Atoi(string(m[1]))
	if perr != nil {
		t.Fatalf("parse total: %v", perr)
	}
	if totalRecorded < target/2 {
		t.Errorf("totalRecorded: want >= %d, got %d", target/2, totalRecorded)
	}
}

// TestRunCommandCapture_NoContextCmd (AC-10d): the helper accepts cmd values
// constructed via plain exec.Command (no CommandContext) — used by
// cmd/ralph/plan.go createWaveTag and similar callsites.
func TestRunCommandCapture_NoContextCmd(t *testing.T) {
	sh := shPath(t)
	if sh == "" {
		t.Skip("sh not available on this host")
	}
	cmd := exec.Command(sh, "-c", "echo ok")
	stdout, stderr, _, err := RunCommandCapture(context.Background(), cmd)
	if err != nil {
		t.Fatalf("RunCommandCapture: unexpected error: %v", err)
	}
	if !strings.Contains(string(stdout), "ok") {
		t.Errorf("stdout: want 'ok', got %q", string(stdout))
	}
	if len(stderr) != 0 {
		t.Errorf("stderr: want empty, got %q", string(stderr))
	}
}
