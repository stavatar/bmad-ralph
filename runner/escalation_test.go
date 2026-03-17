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

// TestRegenEpic_TemplateParses verifies embedded regen-epic.md is a valid Go template (AC-7).
func TestRegenEpic_TemplateParses(t *testing.T) {
	// regenEpicTemplate is package-level var populated by go:embed
	if regenEpicTemplate == "" {
		t.Fatal("regenEpicTemplate is empty — go:embed failed")
	}

	// Assemble with all conditionals enabled to exercise full template
	td := config.TemplateData{
		HasVerifyOutput: true,
		HasLearnings:    true,
	}
	replacements := map[string]string{
		"__EPIC_DESC__":       "test epic",
		"__COMPLETED_TASKS__": "- [x] task one",
		"__FAILED_TASK__":     "task two",
		"__FAILURE_REASON__":  "timeout",
		"__VERIFY_OUTPUT__":   "FAIL test_foo",
		"__LEARNINGS__":       "lesson learned",
	}
	_, err := config.AssemblePrompt(regenEpicTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt failed: %v", err)
	}
}

// TestRegenEpic_PromptContainsCompletedTasks verifies prompt includes completed tasks (AC-4, AC-7).
func TestRegenEpic_PromptContainsCompletedTasks(t *testing.T) {
	td := config.TemplateData{HasVerifyOutput: false, HasLearnings: false}
	replacements := map[string]string{
		"__EPIC_DESC__":       "Build auth module",
		"__COMPLETED_TASKS__": "- [x] Implement login endpoint",
		"__FAILED_TASK__":     "- [ ] Add OAuth support",
		"__FAILURE_REASON__":  "API timeout after 5 retries",
	}
	prompt, err := config.AssemblePrompt(regenEpicTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt failed: %v", err)
	}

	if !strings.Contains(prompt, "Implement login endpoint") {
		t.Error("prompt should contain completed tasks text")
	}
	if !strings.Contains(prompt, "Build auth module") {
		t.Error("prompt should contain epic description")
	}
}

// TestRegenEpic_PromptContainsFailureReason verifies prompt includes failure reason (AC-4, AC-7).
func TestRegenEpic_PromptContainsFailureReason(t *testing.T) {
	td := config.TemplateData{HasVerifyOutput: false, HasLearnings: false}
	replacements := map[string]string{
		"__EPIC_DESC__":       "epic",
		"__COMPLETED_TASKS__": "none",
		"__FAILED_TASK__":     "task X",
		"__FAILURE_REASON__":  "database migration failed with constraint violation",
	}
	prompt, err := config.AssemblePrompt(regenEpicTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt failed: %v", err)
	}

	if !strings.Contains(prompt, "database migration failed with constraint violation") {
		t.Error("prompt should contain failure reason")
	}
	if !strings.Contains(prompt, "task X") {
		t.Error("prompt should contain failed task")
	}
}

// TestRegenEpic_PromptInstructsDifferentApproach verifies "NOT generate identical" instruction (AC-5, AC-7).
func TestRegenEpic_PromptInstructsDifferentApproach(t *testing.T) {
	td := config.TemplateData{HasVerifyOutput: false, HasLearnings: false}
	replacements := map[string]string{
		"__EPIC_DESC__":       "epic",
		"__COMPLETED_TASKS__": "none",
		"__FAILED_TASK__":     "task",
		"__FAILURE_REASON__":  "reason",
	}
	prompt, err := config.AssemblePrompt(regenEpicTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt failed: %v", err)
	}

	if !strings.Contains(prompt, "NOT generate identical") {
		t.Error("prompt should contain instruction to not generate identical tasks")
	}
}

// TestRegenEpic_ConditionalSections verifies optional sections appear/disappear (AC-4).
func TestRegenEpic_ConditionalSections(t *testing.T) {
	// Without optional sections
	td := config.TemplateData{HasVerifyOutput: false, HasLearnings: false}
	replacements := map[string]string{
		"__EPIC_DESC__":       "epic",
		"__COMPLETED_TASKS__": "none",
		"__FAILED_TASK__":     "task",
		"__FAILURE_REASON__":  "reason",
	}
	prompt, err := config.AssemblePrompt(regenEpicTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt failed: %v", err)
	}
	if strings.Contains(prompt, "Verify Command Output") {
		t.Error("without HasVerifyOutput, verify section should be absent")
	}
	if strings.Contains(prompt, "Project Learnings") {
		t.Error("without HasLearnings, learnings section should be absent")
	}

	// With optional sections
	td2 := config.TemplateData{HasVerifyOutput: true, HasLearnings: true}
	replacements2 := map[string]string{
		"__EPIC_DESC__":       "epic",
		"__COMPLETED_TASKS__": "none",
		"__FAILED_TASK__":     "task",
		"__FAILURE_REASON__":  "reason",
		"__VERIFY_OUTPUT__":   "FAIL: test broken",
		"__LEARNINGS__":       "always check imports",
	}
	prompt2, err := config.AssemblePrompt(regenEpicTemplate, td2, replacements2)
	if err != nil {
		t.Fatalf("AssemblePrompt with optionals failed: %v", err)
	}
	if !strings.Contains(prompt2, "Verify Command Output") {
		t.Error("with HasVerifyOutput, verify section should be present")
	}
	if !strings.Contains(prompt2, "FAIL: test broken") {
		t.Error("verify output content should be present")
	}
	if !strings.Contains(prompt2, "Project Learnings") {
		t.Error("with HasLearnings, learnings section should be present")
	}
	if !strings.Contains(prompt2, "always check imports") {
		t.Error("learnings content should be present")
	}
}

// TestRegenEpicParams_ZeroValue verifies all fields have correct zero values.
func TestRegenEpicParams_ZeroValue(t *testing.T) {
	var p RegenEpicParams
	if p.EpicDesc != "" {
		t.Errorf("EpicDesc = %q, want empty", p.EpicDesc)
	}
	if p.CompletedTasks != "" {
		t.Errorf("CompletedTasks = %q, want empty", p.CompletedTasks)
	}
	if p.FailedTask != "" {
		t.Errorf("FailedTask = %q, want empty", p.FailedTask)
	}
	if p.FailureReason != "" {
		t.Errorf("FailureReason = %q, want empty", p.FailureReason)
	}
	if p.VerifyOutput != "" {
		t.Errorf("VerifyOutput = %q, want empty", p.VerifyOutput)
	}
	if p.Learnings != "" {
		t.Errorf("Learnings = %q, want empty", p.Learnings)
	}
}
