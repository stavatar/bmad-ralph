package runner_test

import (
	"context"
	"os"
	"testing"

	"github.com/bmad-ralph/bmad-ralph/config"
	"github.com/bmad-ralph/bmad-ralph/internal/testutil"
	"github.com/bmad-ralph/bmad-ralph/runner"
)

// TestDiagnosticRouter_Deterministic verifies AC-D5.12: three calls to
// RunDiagnostic with identical DiagnosticParams return identical Action and
// Reason. The mock Claude replays the same OutputText for every step, so any
// non-determinism would have to come from RunDiagnostic's own code (regex
// ambiguity, map iteration order, random) — the test is a drift guard.
//
// The prompt-level "Respond deterministically" directive was added in D.3
// (TestDiagnosticPrompt_DeterminismInstruction guards the prompt text).
func TestDiagnosticRouter_Deterministic(t *testing.T) {
	const deterministicOutput = "ACTION: decompose\nREASON: scope covers 3 files, split"
	scenario := testutil.Scenario{
		Name: "diagnostic-determinism",
		Steps: []testutil.ScenarioStep{
			{Type: "execute", ExitCode: 0, SessionID: "det-1", OutputText: deterministicOutput},
			{Type: "execute", ExitCode: 0, SessionID: "det-2", OutputText: deterministicOutput},
			{Type: "execute", ExitCode: 0, SessionID: "det-3", OutputText: deterministicOutput},
		},
	}
	testutil.SetupMockClaude(t, scenario)

	cfg := &config.Config{
		ClaudeCommand:   os.Args[0],
		ProjectRoot:     t.TempDir(),
		DiagnosticModel: "claude-haiku-4-5",
	}
	params := runner.DiagnosticParams{
		TaskText:     "some stuck task",
		VerifyOutput: "FAIL: test x",
		FileTree:     "src/",
	}

	results := make([]*runner.DiagnosticResult, 3)
	for i := 0; i < 3; i++ {
		res, err := runner.RunDiagnostic(context.Background(), cfg, params)
		if err != nil {
			t.Fatalf("call %d: RunDiagnostic: %v", i+1, err)
		}
		results[i] = res
	}

	// Full determinism: Action AND Reason must be stable across calls.
	if results[0].Action != results[1].Action || results[1].Action != results[2].Action {
		t.Errorf("Action drift across 3 calls: [%q, %q, %q] — want all equal",
			results[0].Action, results[1].Action, results[2].Action)
	}
	if results[0].Reason != results[1].Reason || results[1].Reason != results[2].Reason {
		t.Errorf("Reason drift across 3 calls: [%q, %q, %q] — want all equal",
			results[0].Reason, results[1].Reason, results[2].Reason)
	}
	// Sanity: the verdict actually parsed out of the deterministic output.
	if results[0].Action != "decompose" {
		t.Errorf("Action = %q, want %q (sanity check on mock output)", results[0].Action, "decompose")
	}
}
