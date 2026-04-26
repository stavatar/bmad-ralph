package runner_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/bmad-ralph/bmad-ralph/config"
	"github.com/bmad-ralph/bmad-ralph/internal/testutil"
	"github.com/bmad-ralph/bmad-ralph/runner"
)

// smokeMockCfg returns a Config wired to the mock Claude test binary (os.Args[0])
// with a recognizable ModelExecute value so TestCrossModelSmokeTest_UsesModelExecute
// can verify it was delivered to the CLI invocation.
func smokeMockCfg(t *testing.T) *config.Config {
	t.Helper()
	return &config.Config{
		ClaudeCommand: os.Args[0],
		ProjectRoot:   t.TempDir(),
		ModelExecute:  "sentinel-execute-model",
	}
}

// TestCrossModelSmokeTest_ParsesVerdict verifies AC-D4.1 response parsing: the
// VERDICT line is extracted and Verdict+Reason populated; on an unparseable
// response the function defaults to Verdict="agree" (documented safer default).
func TestCrossModelSmokeTest_ParsesVerdict(t *testing.T) {
	tests := []struct {
		name        string
		output      string
		wantVerdict string
		wantReason  string
	}{
		{
			name:        "agree",
			output:      "VERDICT: agree\nREASON: diff genuinely has the bug",
			wantVerdict: "agree",
			wantReason:  "diff genuinely has the bug",
		},
		{
			name:        "disagree",
			output:      "VERDICT: disagree\nREASON: findings cite a file not in the diff",
			wantVerdict: "disagree",
			wantReason:  "findings cite a file not in the diff",
		},
		{
			name:        "unparseable defaults to agree",
			output:      "The reviewer seems correct but I am not 100% sure.",
			wantVerdict: "agree",
			wantReason:  "unparseable smoke test output",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			scenario := testutil.Scenario{
				Name: "smoke-" + tc.name,
				Steps: []testutil.ScenarioStep{
					{Type: "execute", ExitCode: 0, SessionID: "smk-1", OutputText: tc.output},
				},
			}
			testutil.SetupMockClaude(t, scenario)
			cfg := smokeMockCfg(t)

			res, err := runner.CrossModelSmokeTest(context.Background(), cfg, runner.SmokeTestParams{
				TaskText:   "parent",
				CommitSHA:  "abc",
				DiffOutput: "diff",
			})
			if err != nil {
				t.Fatalf("CrossModelSmokeTest: %v", err)
			}
			if res.Verdict != tc.wantVerdict {
				t.Errorf("Verdict = %q, want %q", res.Verdict, tc.wantVerdict)
			}
			if res.Reason != tc.wantReason {
				t.Errorf("Reason = %q, want %q", res.Reason, tc.wantReason)
			}
		})
	}
}

// TestCrossModelSmokeTest_UsesModelExecute verifies AC-D4.1: the smoke test
// uses cfg.ModelExecute (the same Opus that wrote the code), NOT ModelDiagnostic
// (Haiku). Inspects the mock Claude invocation args for --model <sentinel>.
func TestCrossModelSmokeTest_UsesModelExecute(t *testing.T) {
	scenario := testutil.Scenario{
		Name: "smoke-model-check",
		Steps: []testutil.ScenarioStep{
			{Type: "execute", ExitCode: 0, SessionID: "smk-model", OutputText: "VERDICT: agree\nREASON: ok"},
		},
	}
	_, stateDir := testutil.SetupMockClaude(t, scenario)
	cfg := smokeMockCfg(t)
	cfg.DiagnosticModel = "unused-haiku-sentinel"

	if _, err := runner.CrossModelSmokeTest(context.Background(), cfg, runner.SmokeTestParams{TaskText: "x"}); err != nil {
		t.Fatalf("CrossModelSmokeTest: %v", err)
	}
	args := testutil.ReadInvocationArgs(t, stateDir, 0)

	// The CLI passes the model via --model <value>. Verify sentinel-execute-model is
	// present and the Haiku sentinel is not — guards against accidental swap.
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "sentinel-execute-model") {
		t.Errorf("invocation args missing ModelExecute sentinel\nargs: %v", args)
	}
	if strings.Contains(joined, "unused-haiku-sentinel") {
		t.Errorf("invocation args carry DiagnosticModel — smoke test must use ModelExecute\nargs: %v", args)
	}
}
