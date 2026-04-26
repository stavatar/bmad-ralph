package runner_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bmad-ralph/bmad-ralph/config"
	"github.com/bmad-ralph/bmad-ralph/internal/testutil"
	"github.com/bmad-ralph/bmad-ralph/runner"
)

// assertInvocationCount checks that the mock Claude state directory contains exactly
// `want` invocation_N.json files (0..want-1). RunMockClaude writes one file per call
// (see internal/testutil/mock_claude.go). Cross-platform path construction.
func assertInvocationCount(t *testing.T, stateDir string, want int) {
	t.Helper()
	for i := 0; i < want; i++ {
		if _, err := os.Stat(filepath.Join(stateDir, fmt.Sprintf("invocation_%d.json", i))); err != nil {
			t.Errorf("invocation_%d.json missing: %v", i, err)
		}
	}
	if _, err := os.Stat(filepath.Join(stateDir, fmt.Sprintf("invocation_%d.json", want))); err == nil {
		t.Errorf("invocation_%d.json exists — mock called more than %d times", want, want)
	}
}

// decomposeMockCfg returns a Config wired to the mock Claude test binary (os.Args[0])
// with default decomposition limits. Tests mutate the returned pointer for boundary cases.
func decomposeMockCfg(t *testing.T) *config.Config {
	t.Helper()
	return &config.Config{
		ClaudeCommand:         os.Args[0],
		ProjectRoot:           t.TempDir(),
		MaxDecomposeDepth:     config.DefaultMaxDecomposeDepth,
		DecomposeBranchFactor: config.DefaultDecomposeBranchFactor,
		DiagnosticModel:       "claude-haiku-4-5",
	}
}

// validSubtasksResponse is a mock Claude response that parses into 2 valid subtasks
// whose AC sums stay under 80% of the 90-byte parent AC used by these tests.
const validSubtasksResponse = `### Subtask 1
Text: create docker/judge0.conf
AC:
- file exists
- port is 2358

### Subtask 2
Text: wire into compose
AC:
- service added
`

// invariantViolatingResponse produces 2 subtasks whose AC lengths sum to MORE than 80%
// of the 90-byte parent AC (threshold = 72 bytes; here 40+40 = 80 bytes > 72).
const invariantViolatingResponse = `### Subtask 1
Text: big one
AC:
- aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa

### Subtask 2
Text: big two
AC:
- bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
`

// parentAC90 is 90 bytes total — threshold for 80% invariant is 72 bytes.
var parentAC90 = []string{
	strings.Repeat("a", 30),
	strings.Repeat("b", 30),
	strings.Repeat("c", 30),
}

// TestDecomposeTask_HappyPath verifies the full flow: assemble prompt → session.Execute →
// ParseResult → parseSubtasks → ValidateDecomposition returns ≥2 non-empty subtasks and nil error (AC-D1.1).
func TestDecomposeTask_HappyPath(t *testing.T) {
	scenario := testutil.Scenario{
		Name: "decompose-happy",
		Steps: []testutil.ScenarioStep{
			{Type: "execute", ExitCode: 0, SessionID: "decomp-001", OutputText: validSubtasksResponse},
		},
	}
	testutil.SetupMockClaude(t, scenario)

	cfg := decomposeMockCfg(t)
	params := runner.DecomposeParams{
		ParentTaskText: "create docker/judge0.conf + nginx.conf + wire compose",
		ParentAC:       parentAC90,
		Depth:          1,
	}

	subs, err := runner.DecomposeTask(context.Background(), cfg, params)
	if err != nil {
		t.Fatalf("DecomposeTask: %v", err)
	}
	if len(subs) != 2 {
		t.Fatalf("len(subs) = %d, want 2", len(subs))
	}
	if subs[0].Text == "" {
		t.Errorf("subs[0].Text is empty")
	}
	if subs[1].Text == "" {
		t.Errorf("subs[1].Text is empty")
	}
	if subs[0].Text != "create docker/judge0.conf" {
		t.Errorf("subs[0].Text = %q, want %q", subs[0].Text, "create docker/judge0.conf")
	}
	if subs[1].Text != "wire into compose" {
		t.Errorf("subs[1].Text = %q, want %q", subs[1].Text, "wire into compose")
	}
}

// TestDecomposeTask_RetriesOnInvariantViolation verifies that when the first Haiku response
// violates the 80% AC invariant, DecomposeTask retries once with Strict=true and succeeds
// on the second call (AC-D1.5).
func TestDecomposeTask_RetriesOnInvariantViolation(t *testing.T) {
	scenario := testutil.Scenario{
		Name: "decompose-retry-success",
		Steps: []testutil.ScenarioStep{
			{Type: "execute", ExitCode: 0, SessionID: "decomp-retry-1", OutputText: invariantViolatingResponse},
			{Type: "execute", ExitCode: 0, SessionID: "decomp-retry-2", OutputText: validSubtasksResponse},
		},
	}
	_, stateDir := testutil.SetupMockClaude(t, scenario)

	cfg := decomposeMockCfg(t)
	params := runner.DecomposeParams{
		ParentTaskText: "parent",
		ParentAC:       parentAC90,
		Depth:          1,
	}

	subs, err := runner.DecomposeTask(context.Background(), cfg, params)
	if err != nil {
		t.Fatalf("DecomposeTask: %v", err)
	}
	if len(subs) != 2 {
		t.Fatalf("len(subs) = %d, want 2", len(subs))
	}

	// Exactly 2 mock invocations: initial attempt + 1 retry.
	assertInvocationCount(t, stateDir, 2)
}

// TestDecomposeTask_FailsAfterStrictRetry verifies that when both the initial and strict-retry
// Haiku responses violate invariants, DecomposeTask returns ErrInvariantViolation wrapped
// with the "strict retry" message, and the mock was called exactly twice (AC-D1.5).
func TestDecomposeTask_FailsAfterStrictRetry(t *testing.T) {
	scenario := testutil.Scenario{
		Name: "decompose-retry-both-fail",
		Steps: []testutil.ScenarioStep{
			{Type: "execute", ExitCode: 0, SessionID: "decomp-fail-1", OutputText: invariantViolatingResponse},
			{Type: "execute", ExitCode: 0, SessionID: "decomp-fail-2", OutputText: invariantViolatingResponse},
		},
	}
	_, stateDir := testutil.SetupMockClaude(t, scenario)

	cfg := decomposeMockCfg(t)
	params := runner.DecomposeParams{
		ParentTaskText: "parent",
		ParentAC:       parentAC90,
		Depth:          1,
	}

	subs, err := runner.DecomposeTask(context.Background(), cfg, params)
	if err == nil {
		t.Fatalf("want error, got nil (subs=%+v)", subs)
	}
	if !errors.Is(err, runner.ErrInvariantViolation) {
		t.Errorf("err = %v, want errors.Is ErrInvariantViolation", err)
	}
	if !strings.Contains(err.Error(), "runner: decompose task: invariants violated after strict retry") {
		t.Errorf("err = %q, want contains %q", err.Error(), "runner: decompose task: invariants violated after strict retry")
	}
	if subs != nil {
		t.Errorf("subs = %+v, want nil", subs)
	}

	// Exactly 2 mock invocations: initial attempt + strict retry, no third.
	assertInvocationCount(t, stateDir, 2)
}
