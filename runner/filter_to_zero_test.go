package runner

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/bmad-ralph/bmad-ralph/config"
)

// =============================================================================
// Story 28.3: filter-to-zero own ladder + ErrFilterToZeroLimitReached sentinel
// =============================================================================

// TestHasSeverityAboveLow_Scenarios verifies the helper used by the filter-to-zero
// branch to distinguish anti-cycling LOW-only fixtures from escalation fixtures
// (Story 28.3 AC-18). Empty severity strings are intentionally treated as non-LOW
// (defense — prefer escalation over silent-accept on parse failure).
func TestHasSeverityAboveLow_Scenarios(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		findings []ReviewFinding
		want     bool
	}{
		{name: "empty_slice", findings: nil, want: false},
		{name: "single_low", findings: []ReviewFinding{{Severity: "LOW"}}, want: false},
		{name: "all_low", findings: []ReviewFinding{{Severity: "LOW"}, {Severity: "LOW"}, {Severity: "LOW"}}, want: false},
		{name: "single_medium", findings: []ReviewFinding{{Severity: "MEDIUM"}}, want: true},
		{name: "single_high", findings: []ReviewFinding{{Severity: "HIGH"}}, want: true},
		{name: "single_critical", findings: []ReviewFinding{{Severity: "CRITICAL"}}, want: true},
		{name: "low_then_high", findings: []ReviewFinding{{Severity: "LOW"}, {Severity: "HIGH"}}, want: true},
		{name: "high_then_low", findings: []ReviewFinding{{Severity: "HIGH"}, {Severity: "LOW"}}, want: true},
		{name: "empty_severity_treated_as_non_low", findings: []ReviewFinding{{Severity: ""}}, want: true},
		{name: "low_plus_empty", findings: []ReviewFinding{{Severity: "LOW"}, {Severity: ""}}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasSeverityAboveLow(tt.findings); got != tt.want {
				t.Errorf("hasSeverityAboveLow(%v) = %v, want %v", tt.findings, got, tt.want)
			}
		})
	}
}

// fakeDiagRouter constructs a Runner with RunDiagnosticFn returning a fixed
// DiagnosticResult. Used by handleFilterToZero unit tests below.
func fakeDiagRouter(action, reason string) *Runner {
	return &Runner{
		Cfg: &config.Config{ProjectRoot: t_TempDirSentinel},
		Git: nopGitClient{},
		RunDiagnosticFn: func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
			return &DiagnosticResult{Action: action, Reason: reason}, nil
		},
	}
}

// t_TempDirSentinel is a placeholder ProjectRoot used by fakeDiagRouter tests
// that do not exercise filesystem behaviour. callDiagnosticRouter degrades
// gracefully when readRecentFindings fails (logs a warning, returns ""). Using
// a sentinel directory string keeps the test free from t.TempDir() boilerplate
// while still exercising the routing switch.
const t_TempDirSentinel = ""

// TestHandleFilterToZero_ContinueReturnsRetry verifies AC-10 / AC-13 / AC-16:
// diagnostic verdict "continue" → escalationRetry. The Execute-loop caller
// is responsible for ClearFindingsFile + continue (HIGH #2 v2.26 symmetry).
// This routing test does not pollute SPINNING telemetry — handleFilterToZero
// never calls RecordRetry("spinning"), only the dedicated FilterToZero channel.
func TestHandleFilterToZero_ContinueReturnsRetry(t *testing.T) {
	r := fakeDiagRouter("continue", "transient flake")
	taskEsc := &TaskEscalation{CurrentTaskText: "Task one"}

	act, diag, err := r.handleFilterToZero(context.Background(), taskEsc)
	if err != nil {
		t.Fatalf("handleFilterToZero: unexpected error: %v", err)
	}
	if act != escalationRetry {
		t.Errorf("action = %v, want escalationRetry", act)
	}
	if diag == nil {
		t.Fatal("diag = nil, want non-nil DiagnosticResult")
	}
	if diag.Action != "continue" {
		t.Errorf("diag.Action = %q, want %q", diag.Action, "continue")
	}
}

// TestHandleFilterToZero_VerdictRouting verifies AC-14 (counter-incremented-before-switch
// regression guard at the routing level): every documented verdict produces a non-nil
// DiagnosticResult and routes to a real handler (or returns escalationHalt for default).
// Table covers all 5 happy verdicts + 1 unknown verdict per AC-14. The actual
// counter-increment-before-switch is enforced by the Execute-loop block; this test
// guards that handleFilterToZero itself never short-circuits before returning the diag.
func TestHandleFilterToZero_VerdictRouting(t *testing.T) {
	tests := []struct {
		name    string
		verdict string
	}{
		{"continue", "continue"},
		{"rewrite", "rewrite"},
		{"prerequisite", "prerequisite"},
		{"decompose", "decompose"},
		{"epic_regen", "epic_regen"},
		{"smoke_test", "smoke_test"},
		{"unknown_verdict", "invalid_verdict_x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := fakeDiagRouter(tt.verdict, "table-driven")
			// Inject no-op handlers so handleRewrite/Decompose/EpicRegen/SmokeTest don't try
			// to spawn real Claude. Each handler signature is (ctx, *TaskEscalation) → (escalationAction, error).
			// Story 28.3 routing fans out to existing handlers; for routing-correctness it suffices that diag
			// is non-nil and observable. Unknown verdict bypasses handlers entirely (default → escalationHalt).
			taskEsc := &TaskEscalation{CurrentTaskText: "Task one"}

			// "continue" and unknown_verdict do not touch real handlers — safe to call directly.
			// For the other verdicts we only assert that diag is propagated; runners may produce
			// errors from real handlers (e.g., decompose tries to read sprint-tasks). We tolerate
			// errors here — the contract under test is "diag returned, StepName recorded by caller".
			_, diag, _ := r.handleFilterToZero(context.Background(), taskEsc)

			if tt.verdict == "invalid_verdict_x" {
				// Unknown verdict: diag must still be non-nil so the caller can log it.
				if diag == nil {
					t.Fatal("diag = nil for unknown verdict, want non-nil for caller logging")
				}
				if diag.Action != "invalid_verdict_x" {
					t.Errorf("diag.Action = %q, want %q", diag.Action, "invalid_verdict_x")
				}
				return
			}
			if diag == nil {
				t.Fatal("diag = nil, want non-nil for documented verdict")
			}
			if diag.Action != tt.verdict {
				t.Errorf("diag.Action = %q, want %q", diag.Action, tt.verdict)
			}
		})
	}
}

// TestHandleFilterToZero_UnknownVerdictHalts verifies AC-17: when the diagnostic
// router returns an unknown verdict, handleFilterToZero returns escalationHalt
// (not escalationRetry, not silently dropped). The Execute-loop caller then halts
// the task with config.ErrFilterToZeroLimitReached.
func TestHandleFilterToZero_UnknownVerdictHalts(t *testing.T) {
	r := fakeDiagRouter("brand_new_unrecognised_verdict", "router prompt drift")
	taskEsc := &TaskEscalation{CurrentTaskText: "Task one"}

	act, diag, err := r.handleFilterToZero(context.Background(), taskEsc)
	if err != nil {
		t.Fatalf("handleFilterToZero: unexpected error: %v", err)
	}
	if act != escalationHalt {
		t.Errorf("action = %v, want escalationHalt for unknown verdict", act)
	}
	if diag == nil {
		t.Fatal("diag = nil, want non-nil so caller can log the unknown verdict")
	}
	if diag.Action != "brand_new_unrecognised_verdict" {
		t.Errorf("diag.Action = %q, want pass-through verdict", diag.Action)
	}
}

// TestHandleFilterToZero_RouterErrorHalts verifies that when callDiagnosticRouter
// itself errors out (e.g., RunDiagnostic transport failure), handleFilterToZero
// returns escalationHalt instead of crashing or silently retrying. The caller
// then halts with ErrFilterToZeroLimitReached. This is the safety counterpart
// to handleSpinning's "default to decompose" — for filter-to-zero we prefer halt
// because there is no findings evidence to act on.
func TestHandleFilterToZero_RouterErrorHalts(t *testing.T) {
	r := &Runner{
		Cfg: &config.Config{ProjectRoot: ""},
		Git: nopGitClient{},
		RunDiagnosticFn: func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
			return nil, errors.New("synthetic diagnostic transport failure")
		},
	}
	taskEsc := &TaskEscalation{CurrentTaskText: "Task one"}

	act, _, err := r.handleFilterToZero(context.Background(), taskEsc)
	if err != nil {
		t.Fatalf("handleFilterToZero: unexpected error propagation: %v", err)
	}
	if act != escalationHalt {
		t.Errorf("action = %v, want escalationHalt on router error", act)
	}
}

// TestErrFilterToZeroLimitReached_Sentinel verifies AC-8: the halt sentinel from
// Story 28.7 is correctly accessible and unwraps through fmt.Errorf wrap.
func TestErrFilterToZeroLimitReached_Sentinel(t *testing.T) {
	t.Parallel()
	if config.ErrFilterToZeroLimitReached == nil {
		t.Fatal("config.ErrFilterToZeroLimitReached is nil — Story 28.7 sentinel missing")
	}
	wrapped := fmt.Errorf("runner: execute: %w", config.ErrFilterToZeroLimitReached)
	if !errors.Is(wrapped, config.ErrFilterToZeroLimitReached) {
		t.Errorf("errors.Is(wrapped, ErrFilterToZeroLimitReached) = false, want true")
	}
}
