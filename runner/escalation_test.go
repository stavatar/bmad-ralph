package runner

import (
	"context"
	"testing"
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
			"multiple markers greedy match",
			"[BLOCKER: first reason] then [BLOCKER: second reason]",
			"first reason] then [BLOCKER: second reason",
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
			"needs [auth] module",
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
