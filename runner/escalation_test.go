package runner

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/bmad-ralph/bmad-ralph/config"
)

// TestParseBlocker covers all parsing scenarios for the BLOCKER protocol (AC-1, AC-2, AC-5).
func TestParseBlocker(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			"valid marker",
			"Some output\n[BLOCKER: missing API endpoint]\nMore output",
			"missing API endpoint",
		},
		{
			"no marker",
			"Regular session output with no blocker signal",
			"",
		},
		{
			"multiple markers first match",
			"[BLOCKER: first reason] then [BLOCKER: second reason]",
			"first reason",
		},
		{
			"case insensitive lowercase",
			"[blocker: reason here]",
			"reason here",
		},
		{
			"case insensitive mixed",
			"[Blocker: mixed case reason]",
			"mixed case reason",
		},
		{
			"nested brackets",
			"[BLOCKER: needs [auth] module]",
			"needs [auth",
		},
		{
			"whitespace trimming",
			"[BLOCKER:   extra spaces  ]",
			"extra spaces",
		},
		{
			"cyrillic text",
			"[BLOCKER: отсутствует API эндпоинт]",
			"отсутствует API эндпоинт",
		},
		{
			"empty reason",
			"[BLOCKER: ]",
			"",
		},
		{
			"marker at start of line",
			"[BLOCKER: task needs DB migration]",
			"task needs DB migration",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseBlocker(tt.input)
			if got != tt.want {
				t.Errorf("ParseBlocker(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// TestEscalationAction_Constants verifies all 4 constants are distinct and non-zero (AC-1, AC-7).
func TestEscalationAction_Constants(t *testing.T) {
	tests := []struct {
		name  string
		value escalationAction
	}{
		{"escalationRetry", escalationRetry},
		{"escalationRewrite", escalationRewrite},
		{"escalationEpicRegen", escalationEpicRegen},
		{"escalationSkip", escalationSkip},
	}

	seen := make(map[escalationAction]string)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.value == 0 {
				t.Errorf("%s has zero value (invalid)", tt.name)
			}
			if prev, ok := seen[tt.value]; ok {
				t.Errorf("%s has same value as %s (%d)", tt.name, prev, tt.value)
			}
		})
		seen[tt.value] = tt.name
	}
}

// TestTaskEscalation_ZeroValue verifies all fields have correct zero values (AC-2, AC-7).
func TestTaskEscalation_ZeroValue(t *testing.T) {
	var te TaskEscalation
	if te.ErrorInjectionRetries != 0 {
		t.Errorf("ErrorInjectionRetries = %d, want 0", te.ErrorInjectionRetries)
	}
	if te.WasRewritten {
		t.Error("WasRewritten = true, want false")
	}
	if te.DiagnosticDone {
		t.Error("DiagnosticDone = true, want false")
	}
	if te.DiagnosticContinueCount != 0 {
		t.Errorf("DiagnosticContinueCount = %d, want 0", te.DiagnosticContinueCount)
	}
	if te.BlockerReason != "" {
		t.Errorf("BlockerReason = %q, want empty", te.BlockerReason)
	}
	if te.OriginalTaskBackup != "" {
		t.Errorf("OriginalTaskBackup = %q, want empty", te.OriginalTaskBackup)
	}
}

// TestDiagnosticResult_ZeroValue verifies zero values (AC-3, AC-7).
func TestDiagnosticResult_ZeroValue(t *testing.T) {
	var dr DiagnosticResult
	if dr.Action != "" {
		t.Errorf("Action = %q, want empty", dr.Action)
	}
	if dr.Reason != "" {
		t.Errorf("Reason = %q, want empty", dr.Reason)
	}
}

// TestRunVerifyCommand_EmptyCommand verifies no-op when VerifyCommand is empty (AC-6).
func TestRunVerifyCommand_EmptyCommand(t *testing.T) {
	cfg := &config.Config{VerifyCommand: ""}
	output, err := RunVerifyCommand(context.Background(), cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if output != "" {
		t.Errorf("output = %q, want empty", output)
	}
}

// TestRunVerifyCommand_Success verifies output is captured from a real command (AC-1).
func TestRunVerifyCommand_Success(t *testing.T) {
	cfg := &config.Config{
		VerifyCommand: "echo hello world",
		ProjectRoot:   t.TempDir(),
	}
	output, err := RunVerifyCommand(context.Background(), cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(output, "hello world") {
		t.Errorf("output = %q, want to contain 'hello world'", output)
	}
}

// TestRunVerifyCommand_CommandFails verifies output is returned even on non-zero exit (AC-1).
func TestRunVerifyCommand_CommandFails(t *testing.T) {
	cfg := &config.Config{
		VerifyCommand: "echo failure output >&2; exit 1",
		ProjectRoot:   t.TempDir(),
	}
	output, err := RunVerifyCommand(context.Background(), cfg)
	if err != nil {
		t.Fatalf("command failure should not return error when output exists, got: %v", err)
	}
	if !strings.Contains(output, "failure output") {
		t.Errorf("output = %q, want to contain 'failure output'", output)
	}
}

// TestRunVerifyCommand_Truncation verifies truncation boundary behavior (AC-2, AC-3).
func TestRunVerifyCommand_Truncation(t *testing.T) {
	tests := []struct {
		name          string
		outputLen     int
		wantTruncated bool
	}{
		{"below limit", config.DefaultVerifyOutputMax - 1, false},
		{"at limit", config.DefaultVerifyOutputMax, false},
		{"above limit", config.DefaultVerifyOutputMax + 1, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Generate exact-length output using printf
			cfg := &config.Config{
				VerifyCommand: fmt.Sprintf("printf '%%0*d' %d 0", tt.outputLen),
				ProjectRoot:   t.TempDir(),
			}
			output, err := RunVerifyCommand(context.Background(), cfg)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if tt.wantTruncated {
				if !strings.HasSuffix(output, "\n[TRUNCATED]") {
					t.Errorf("expected [TRUNCATED] marker, got tail: %q", output[len(output)-20:])
				}
				// Base output should be exactly DefaultVerifyOutputMax chars
				baseLen := len(output) - len("\n[TRUNCATED]")
				if baseLen != config.DefaultVerifyOutputMax {
					t.Errorf("truncated base length = %d, want %d", baseLen, config.DefaultVerifyOutputMax)
				}
			} else {
				if strings.Contains(output, "[TRUNCATED]") {
					t.Errorf("should not be truncated, output length = %d", len(output))
				}
			}
		})
	}
}

// TestRunVerifyCommand_CommandNotFound verifies shell-wrapped command not found still returns output (AC-1).
// sh -c wraps the error in stderr, so CombinedOutput captures it as output, not exec error.
func TestRunVerifyCommand_CommandNotFound(t *testing.T) {
	cfg := &config.Config{
		VerifyCommand: "/nonexistent/command/that/does/not/exist",
		ProjectRoot:   t.TempDir(),
	}
	output, err := RunVerifyCommand(context.Background(), cfg)
	if err != nil {
		t.Fatalf("sh -c wraps command errors, should not return exec error, got: %v", err)
	}
	if !strings.Contains(output, "not found") && !strings.Contains(output, "No such file") {
		t.Errorf("output should contain error message, got: %q", output)
	}
}

// TestRunVerifyCommand_InvalidProjectRoot verifies error when projectRoot is invalid (AC-1).
func TestRunVerifyCommand_InvalidProjectRoot(t *testing.T) {
	cfg := &config.Config{
		VerifyCommand: "echo test",
		ProjectRoot:   "/nonexistent/directory/path",
	}
	_, err := RunVerifyCommand(context.Background(), cfg)
	if err == nil {
		t.Fatal("expected error for invalid project root")
	}
	if !strings.Contains(err.Error(), "runner: verify command:") {
		t.Errorf("error should contain prefix 'runner: verify command:', got: %v", err)
	}
}

// TestRunner_HandleStubs verifies all 5 handler stubs return (escalationRetry, nil) (AC-4, AC-5, AC-7).
func TestRunner_HandleStubs(t *testing.T) {
	r := &Runner{}
	ctx := context.Background()
	te := &TaskEscalation{}

	tests := []struct {
		name string
		fn   func(context.Context, *TaskEscalation) (escalationAction, error)
	}{
		{"handleStuck", r.handleStuck},
		{"handleExhausted", r.handleExhausted},
		{"handleSpinning", r.handleSpinning},
		{"handleRewrite", r.handleRewrite},
		{"handleEpicRegen", r.handleEpicRegen},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			action, err := tt.fn(ctx, te)
			if err != nil {
				t.Fatalf("%s returned error: %v", tt.name, err)
			}
			if action != escalationRetry {
				t.Errorf("%s returned action %d, want escalationRetry (%d)", tt.name, action, escalationRetry)
			}
		})
	}
}
