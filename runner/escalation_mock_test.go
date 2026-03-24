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

// TestGenerateEnvFixTask_SkipReviewAppended verifies [skip-review] is appended when LLM omits it (AC-4).
func TestGenerateEnvFixTask_SkipReviewAppended(t *testing.T) {
	scenario := testutil.Scenario{
		Name: "env-fix-no-skip-review",
		Steps: []testutil.ScenarioStep{
			{Type: "execute", ExitCode: 0, SessionID: "envfix-001", OutputText: "Install pnpm using npm install -g pnpm."},
		},
	}
	testutil.SetupMockClaude(t, scenario)

	cfg := &config.Config{
		ClaudeCommand: os.Args[0],
		ProjectRoot:   t.TempDir(),
		RegenModel:    "test-model",
	}
	issue := runner.EnvIssue{Category: "missing_tool", Detail: "pnpm missing", FixCmd: "npm install -g pnpm"}

	result, err := runner.GenerateEnvFixTask(context.Background(), cfg, issue, "build app")
	if err != nil {
		t.Fatalf("GenerateEnvFixTask: %v", err)
	}
	if !strings.Contains(result, "[skip-review]") {
		t.Error("result should contain [skip-review] after auto-append")
	}
}

// TestGenerateEnvFixTask_SkipReviewAlreadyPresent verifies [skip-review] is not duplicated (AC-4).
func TestGenerateEnvFixTask_SkipReviewAlreadyPresent(t *testing.T) {
	scenario := testutil.Scenario{
		Name: "env-fix-has-skip-review",
		Steps: []testutil.ScenarioStep{
			{Type: "execute", ExitCode: 0, SessionID: "envfix-002", OutputText: "Install pnpm. [skip-review]"},
		},
	}
	testutil.SetupMockClaude(t, scenario)

	cfg := &config.Config{
		ClaudeCommand: os.Args[0],
		ProjectRoot:   t.TempDir(),
		RegenModel:    "test-model",
	}
	issue := runner.EnvIssue{Category: "missing_tool", Detail: "pnpm missing", FixCmd: "npm install -g pnpm"}

	result, err := runner.GenerateEnvFixTask(context.Background(), cfg, issue, "build app")
	if err != nil {
		t.Fatalf("GenerateEnvFixTask: %v", err)
	}
	count := strings.Count(result, "[skip-review]")
	if count != 1 {
		t.Errorf("[skip-review] count = %d, want 1", count)
	}
}

// TestGenerateEnvFixTask_LLMFailure verifies error wrapping when session.Execute fails (AC-7).
func TestGenerateEnvFixTask_LLMFailure(t *testing.T) {
	scenario := testutil.Scenario{
		Name: "env-fix-llm-failure",
		Steps: []testutil.ScenarioStep{
			{Type: "execute", ExitCode: 1, SessionID: "envfix-003", IsError: true, OutputText: "API rate limit exceeded"},
		},
	}
	testutil.SetupMockClaude(t, scenario)

	cfg := &config.Config{
		ClaudeCommand: os.Args[0],
		ProjectRoot:   t.TempDir(),
		RegenModel:    "test-model",
	}
	issue := runner.EnvIssue{Category: "missing_tool", Detail: "pnpm missing", FixCmd: "npm install -g pnpm"}

	_, err := runner.GenerateEnvFixTask(context.Background(), cfg, issue, "build app")
	if err == nil {
		t.Fatal("expected error for LLM failure, got nil")
	}
	if !strings.Contains(err.Error(), "runner: gen env fix:") {
		t.Errorf("error = %q, want to contain %q", err.Error(), "runner: gen env fix:")
	}
}
