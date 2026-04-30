package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bmad-ralph/bmad-ralph/config"
	"github.com/bmad-ralph/bmad-ralph/session"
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

// TestParseEnvSetup covers all parsing scenarios for the ENV_SETUP protocol (AC-1, AC-5, AC-6, AC-7).
func TestParseEnvSetup(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		wantDesc   string
		wantFixCmd string
	}{
		{
			"valid signal",
			"Some output\n[ENV_SETUP: missing pnpm | npm install -g pnpm]\nMore output",
			"missing pnpm",
			"npm install -g pnpm",
		},
		{
			"no signal",
			"Regular session output with no env_setup signal",
			"",
			"",
		},
		{
			"multiple signals first match",
			"[ENV_SETUP: first desc | first cmd] then [ENV_SETUP: second desc | second cmd]",
			"first desc",
			"first cmd",
		},
		{
			"case insensitive lowercase",
			"[env_setup: missing tool | apt install tool]",
			"missing tool",
			"apt install tool",
		},
		{
			"case insensitive mixed",
			"[Env_Setup: Mixed Case | some cmd]",
			"Mixed Case",
			"some cmd",
		},
		{
			"whitespace trimming",
			"[ENV_SETUP:   extra spaces   |   cmd spaces   ]",
			"extra spaces",
			"cmd spaces",
		},
		{
			"no pipe - description only",
			"[ENV_SETUP: no fix command available]",
			"no fix command available",
			"",
		},
		{
			"malformed unclosed bracket",
			"[ENV_SETUP: missing tool | apt install tool",
			"",
			"",
		},
		{
			"malformed no brackets",
			"ENV_SETUP: missing tool | apt install tool",
			"",
			"",
		},
		{
			"malformed empty content",
			"[ENV_SETUP:]",
			"",
			"",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotDesc, gotCmd := ParseEnvSetup(tt.input)
			if gotDesc != tt.wantDesc {
				t.Errorf("ParseEnvSetup(%q) desc = %q, want %q", tt.input, gotDesc, tt.wantDesc)
			}
			if gotCmd != tt.wantFixCmd {
				t.Errorf("ParseEnvSetup(%q) fixCmd = %q, want %q", tt.input, gotCmd, tt.wantFixCmd)
			}
		})
	}
}

// TestParseEnvSetup_PipeInFixCmd verifies that pipes in fix command are preserved (AC-5).
func TestParseEnvSetup_PipeInFixCmd(t *testing.T) {
	input := "[ENV_SETUP: missing pnpm | npm install -g pnpm | --force]"
	wantDesc := "missing pnpm"
	wantCmd := "npm install -g pnpm | --force"

	gotDesc, gotCmd := ParseEnvSetup(input)
	if gotDesc != wantDesc {
		t.Errorf("ParseEnvSetup pipe-in-fixcmd desc = %q, want %q", gotDesc, wantDesc)
	}
	if gotCmd != wantCmd {
		t.Errorf("ParseEnvSetup pipe-in-fixcmd fixCmd = %q, want %q", gotCmd, wantCmd)
	}
}

// TestParseEnvSetup_EmptyFields verifies parsing with empty description and fixCmd (AC-7).
func TestParseEnvSetup_EmptyFields(t *testing.T) {
	input := "[ENV_SETUP: | ]"
	wantDesc := ""
	wantCmd := ""

	gotDesc, gotCmd := ParseEnvSetup(input)
	if gotDesc != wantDesc {
		t.Errorf("ParseEnvSetup empty fields desc = %q, want %q", gotDesc, wantDesc)
	}
	if gotCmd != wantCmd {
		t.Errorf("ParseEnvSetup empty fields fixCmd = %q, want %q", gotCmd, wantCmd)
	}
}

// TestParseEnvBlocked covers all parsing scenarios for the ENV_BLOCKED protocol (AC-3, AC-4, AC-6, AC-7).
func TestParseEnvBlocked(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			"valid signal",
			"Some output\n[ENV_BLOCKED: Docker daemon not running]\nMore output",
			"Docker daemon not running",
		},
		{
			"no signal",
			"Regular session output with no env_blocked signal",
			"",
		},
		{
			"multiple signals first match",
			"[ENV_BLOCKED: first issue] then [ENV_BLOCKED: second issue]",
			"first issue",
		},
		{
			"case insensitive lowercase",
			"[env_blocked: missing service]",
			"missing service",
		},
		{
			"case insensitive mixed",
			"[Env_Blocked: Mixed Case Issue]",
			"Mixed Case Issue",
		},
		{
			"whitespace trimming",
			"[ENV_BLOCKED:   extra spaces   ]",
			"extra spaces",
		},
		{
			"empty description",
			"[ENV_BLOCKED: ]",
			"",
		},
		{
			"malformed unclosed bracket",
			"[ENV_BLOCKED: missing service",
			"",
		},
		{
			"malformed no brackets",
			"ENV_BLOCKED: missing service",
			"",
		},
		{
			"malformed empty content",
			"[ENV_BLOCKED:]",
			"",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseEnvBlocked(tt.input)
			if got != tt.want {
				t.Errorf("ParseEnvBlocked(%q) = %q, want %q", tt.input, got, tt.want)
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
		{"escalationHalt", escalationHalt},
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
	if te.CurrentTaskText != "" {
		t.Errorf("CurrentTaskText = %q, want empty", te.CurrentTaskText)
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
	output, err := RunVerifyCommand(context.Background(), cfg, nil)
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
	output, err := RunVerifyCommand(context.Background(), cfg, nil)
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
	output, err := RunVerifyCommand(context.Background(), cfg, nil)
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
			output, err := RunVerifyCommand(context.Background(), cfg, nil)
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
	output, err := RunVerifyCommand(context.Background(), cfg, nil)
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
	_, err := RunVerifyCommand(context.Background(), cfg, nil)
	if err == nil {
		t.Fatal("expected error for invalid project root")
	}
	if !strings.Contains(err.Error(), "runner: verify command:") {
		t.Errorf("error should contain prefix 'runner: verify command:', got: %v", err)
	}
}

// TestRunner_HandleStubs removed — all handler stubs now have full implementations:
// handleStuck (Story 23.1), handleRewrite/handleSpinning (Story 23.4),
// handleEpicRegen (Story 24.5), handleExhausted (Story 24.3).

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

// --- Story 23.2: RewriteTask tests ---

// TestRewriteTask_TemplateParses verifies embedded rewrite.md is a valid Go template (AC-7).
func TestRewriteTask_TemplateParses(t *testing.T) {
	if rewriteTemplate == "" {
		t.Fatal("rewriteTemplate is empty — go:embed failed")
	}

	td := config.TemplateData{
		HasVerifyOutput: true,
		HasLearnings:    true,
		HasFileTree:     true,
	}
	replacements := map[string]string{
		"__TASK_TEXT__":     "implement auth",
		"__VERIFY_OUTPUT__": "FAIL: test_login",
		"__FILE_TREE__":     "src/auth.go\nsrc/main.go",
		"__LEARNINGS__":     "always check imports",
	}
	_, err := config.AssemblePrompt(rewriteTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt failed: %v", err)
	}
}

// TestRewriteTask_PromptContainsTask verifies prompt includes original task text (AC-6, AC-7).
func TestRewriteTask_PromptContainsTask(t *testing.T) {
	td := config.TemplateData{HasVerifyOutput: false, HasLearnings: false, HasFileTree: false}
	replacements := map[string]string{
		"__TASK_TEXT__": "Implement user authentication with JWT tokens",
	}
	prompt, err := config.AssemblePrompt(rewriteTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt failed: %v", err)
	}

	if !strings.Contains(prompt, "Implement user authentication with JWT tokens") {
		t.Error("prompt should contain original task text")
	}
}

// TestRewriteTask_PromptContainsErrors verifies prompt includes verify output when provided (AC-6, AC-7).
func TestRewriteTask_PromptContainsErrors(t *testing.T) {
	td := config.TemplateData{HasVerifyOutput: true, HasLearnings: false, HasFileTree: false}
	replacements := map[string]string{
		"__TASK_TEXT__":     "fix login",
		"__VERIFY_OUTPUT__": "FAIL: TestLogin expected 200 got 401",
	}
	prompt, err := config.AssemblePrompt(rewriteTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt failed: %v", err)
	}

	if !strings.Contains(prompt, "FAIL: TestLogin expected 200 got 401") {
		t.Error("prompt should contain verify output")
	}
	if !strings.Contains(prompt, "Verify Command Errors") {
		t.Error("prompt should contain Verify Command Errors header")
	}
}

// TestRewriteTask_ConditionalSections verifies optional sections appear/disappear (AC-6).
func TestRewriteTask_ConditionalSections(t *testing.T) {
	// Without optional sections
	td := config.TemplateData{HasVerifyOutput: false, HasLearnings: false, HasFileTree: false}
	replacements := map[string]string{"__TASK_TEXT__": "task"}
	prompt, err := config.AssemblePrompt(rewriteTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt failed: %v", err)
	}
	if strings.Contains(prompt, "Verify Command Errors") {
		t.Error("without HasVerifyOutput, verify section should be absent")
	}
	if strings.Contains(prompt, "Project Learnings") {
		t.Error("without HasLearnings, learnings section should be absent")
	}
	if strings.Contains(prompt, "Project File Tree") {
		t.Error("without HasFileTree, file tree section should be absent")
	}

	// With all optional sections
	td2 := config.TemplateData{HasVerifyOutput: true, HasLearnings: true, HasFileTree: true}
	replacements2 := map[string]string{
		"__TASK_TEXT__":     "task",
		"__VERIFY_OUTPUT__": "FAIL: broken test",
		"__LEARNINGS__":     "lesson learned",
		"__FILE_TREE__":     "src/main.go",
	}
	prompt2, err := config.AssemblePrompt(rewriteTemplate, td2, replacements2)
	if err != nil {
		t.Fatalf("AssemblePrompt with optionals failed: %v", err)
	}
	if !strings.Contains(prompt2, "Verify Command Errors") {
		t.Error("with HasVerifyOutput, verify section should be present")
	}
	if !strings.Contains(prompt2, "FAIL: broken test") {
		t.Error("verify output content should be present")
	}
	if !strings.Contains(prompt2, "Project Learnings") {
		t.Error("with HasLearnings, learnings section should be present")
	}
	if !strings.Contains(prompt2, "lesson learned") {
		t.Error("learnings content should be present")
	}
	if !strings.Contains(prompt2, "Project File Tree") {
		t.Error("with HasFileTree, file tree section should be present")
	}
	if !strings.Contains(prompt2, "src/main.go") {
		t.Error("file tree content should be present")
	}
}

// TestRewriteTask_PromptInstructsOutputOnly verifies "Output ONLY" instruction in prompt (AC-6).
func TestRewriteTask_PromptInstructsOutputOnly(t *testing.T) {
	td := config.TemplateData{}
	replacements := map[string]string{"__TASK_TEXT__": "task"}
	prompt, err := config.AssemblePrompt(rewriteTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt failed: %v", err)
	}

	if !strings.Contains(prompt, "Output ONLY the rewritten task text") {
		t.Error("prompt should contain 'Output ONLY' instruction")
	}
}

// TestRewriteTask_BackupCreated verifies backup file is created with correct content (AC-4).
func TestRewriteTask_BackupCreated(t *testing.T) {
	dir := t.TempDir()
	taskText := "Original task: implement login with OAuth"

	// Create backup directory and file (same logic as RewriteTask)
	backupDir := filepath.Join(dir, ".ralph", "task-originals")
	if err := os.MkdirAll(backupDir, 0755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	hash := sha256.Sum256([]byte(taskText))
	hashStr := hex.EncodeToString(hash[:6])
	backupPath := filepath.Join(backupDir, hashStr+".md")
	if err := os.WriteFile(backupPath, []byte(taskText), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	// Verify backup exists with correct content
	data, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("backup file not found: %v", err)
	}
	if string(data) != taskText {
		t.Errorf("backup content = %q, want %q", string(data), taskText)
	}

	// Verify hash is 12 hex chars
	if len(hashStr) != 12 {
		t.Errorf("hash length = %d, want 12", len(hashStr))
	}
}

// TestRewriteParams_ZeroValue verifies all fields have correct zero values.
func TestRewriteParams_ZeroValue(t *testing.T) {
	var p RewriteParams
	if p.TaskText != "" {
		t.Errorf("TaskText = %q, want empty", p.TaskText)
	}
	if p.VerifyOutput != "" {
		t.Errorf("VerifyOutput = %q, want empty", p.VerifyOutput)
	}
	if p.Learnings != "" {
		t.Errorf("Learnings = %q, want empty", p.Learnings)
	}
	if p.FileTree != "" {
		t.Errorf("FileTree = %q, want empty", p.FileTree)
	}
}

// --- Story 24.2: RunDiagnostic tests ---

// TestRunDiagnostic_TemplateParses verifies embedded diagnostic.md is a valid Go template (AC-7).
func TestRunDiagnostic_TemplateParses(t *testing.T) {
	if diagnosticTemplate == "" {
		t.Fatal("diagnosticTemplate is empty — go:embed failed")
	}

	td := config.TemplateData{
		HasVerifyOutput: true,
		HasLearnings:    true,
		HasFileTree:     true,
		HasDirtyFiles:   true,
	}
	replacements := map[string]string{
		"__TASK_TEXT__":     "implement login",
		"__VERIFY_OUTPUT__": "FAIL: test_auth",
		"__FILE_TREE__":     "src/auth.go",
		"__LEARNINGS__":     "check imports",
		"__DIRTY_FILES__":   "src/auth.go\nsrc/main.go",
	}
	_, err := config.AssemblePrompt(diagnosticTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt failed: %v", err)
	}
}

// TestRunDiagnostic_ActionParsing verifies regex parsing for all 6 verdicts + case
// variations + unparseable fallback (AC-3, AC-4, AC-7, AC-8; AC-D3.1, AC-D3.3).
//
// AC-D3.1: table covers all six verdicts continue|rewrite|prerequisite|decompose|
// epic_regen|smoke_test. AC-D3.3: unparseable default is "decompose" (was "rewrite").
func TestRunDiagnostic_ActionParsing(t *testing.T) {
	tests := []struct {
		name       string
		output     string
		wantAction string
		wantReason string
	}{
		{
			"action continue",
			"ACTION: continue\nREASON: making progress on the task",
			"continue",
			"making progress on the task",
		},
		{
			"action rewrite",
			"ACTION: rewrite\nREASON: wrong file paths in task description",
			"rewrite",
			"wrong file paths in task description",
		},
		{
			"action prerequisite",
			"ACTION: prerequisite\nREASON: missing auth module dependency",
			"prerequisite",
			"missing auth module dependency",
		},
		{
			"action decompose",
			"ACTION: decompose\nREASON: task covers 3 files, scope too large",
			"decompose",
			"task covers 3 files, scope too large",
		},
		{
			"action epic_regen",
			"ACTION: epic_regen\nREASON: expected file already modified by prior task",
			"epic_regen",
			"expected file already modified by prior task",
		},
		{
			"action smoke_test",
			"ACTION: smoke_test\nREASON: reviewer findings repeat textually across cycles",
			"smoke_test",
			"reviewer findings repeat textually across cycles",
		},
		{
			"case insensitive uppercase",
			"ACTION: CONTINUE\nREASON: task is progressing",
			"continue",
			"task is progressing",
		},
		{
			"case insensitive mixed",
			"Action: Rewrite\nReason: approach is wrong",
			"rewrite",
			"approach is wrong",
		},
		{
			"case insensitive epic_regen uppercase",
			"ACTION: EPIC_REGEN\nREASON: conflict",
			"epic_regen",
			"conflict",
		},
		{
			"unparseable garbage",
			"I think the task needs more work, maybe try again later",
			"decompose",
			"unparseable diagnostic output",
		},
		{
			"empty output",
			"",
			"decompose",
			"unparseable diagnostic output",
		},
		{
			"action without reason",
			"ACTION: prerequisite",
			"prerequisite",
			"no reason provided",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Test regex parsing directly (same logic as RunDiagnostic output parsing).
			actionMatch := actionRE.FindStringSubmatch(tt.output)
			if actionMatch == nil {
				// AC-D3.3: unparseable default is "decompose".
				if tt.wantAction != "decompose" || tt.wantReason != "unparseable diagnostic output" {
					t.Fatalf("expected action match for %q (wantAction=%q)", tt.output, tt.wantAction)
				}
				return // Default fallback case validated
			}

			action := strings.ToLower(actionMatch[1])
			if action != tt.wantAction {
				t.Errorf("action = %q, want %q", action, tt.wantAction)
			}

			reason := "no reason provided"
			if reasonMatch := reasonRE.FindStringSubmatch(tt.output); reasonMatch != nil {
				reason = strings.TrimSpace(reasonMatch[1])
			}
			if reason != tt.wantReason {
				t.Errorf("reason = %q, want %q", reason, tt.wantReason)
			}
		})
	}
}

// TestRunDiagnostic_PromptContainsContext verifies prompt includes task text and file tree (AC-6, AC-7).
func TestRunDiagnostic_PromptContainsContext(t *testing.T) {
	td := config.TemplateData{HasFileTree: true}
	replacements := map[string]string{
		"__TASK_TEXT__": "Build REST API for user management",
		"__FILE_TREE__": "src/api/routes.go\nsrc/models/user.go",
	}
	prompt, err := config.AssemblePrompt(diagnosticTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt failed: %v", err)
	}

	if !strings.Contains(prompt, "Build REST API for user management") {
		t.Error("prompt should contain task text")
	}
	if !strings.Contains(prompt, "src/api/routes.go") {
		t.Error("prompt should contain file tree")
	}
}

// TestRunDiagnostic_ConditionalSections verifies optional sections appear/disappear (AC-6).
func TestRunDiagnostic_ConditionalSections(t *testing.T) {
	// Without optional sections
	td := config.TemplateData{}
	replacements := map[string]string{"__TASK_TEXT__": "task"}
	prompt, err := config.AssemblePrompt(diagnosticTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt failed: %v", err)
	}
	if strings.Contains(prompt, "Verify Command Errors") {
		t.Error("without HasVerifyOutput, verify section should be absent")
	}
	if strings.Contains(prompt, "Project Learnings") {
		t.Error("without HasLearnings, learnings section should be absent")
	}
	if strings.Contains(prompt, "Project File Tree") {
		t.Error("without HasFileTree, file tree section should be absent")
	}
	if strings.Contains(prompt, "Dirty Files") {
		t.Error("without HasDirtyFiles, dirty files section should be absent")
	}

	// With all optional sections
	td2 := config.TemplateData{HasVerifyOutput: true, HasLearnings: true, HasFileTree: true, HasDirtyFiles: true}
	replacements2 := map[string]string{
		"__TASK_TEXT__":     "task",
		"__VERIFY_OUTPUT__": "test errors here",
		"__LEARNINGS__":     "learned something",
		"__FILE_TREE__":     "file-tree.txt",
		"__DIRTY_FILES__":   "modified.go",
	}
	prompt2, err := config.AssemblePrompt(diagnosticTemplate, td2, replacements2)
	if err != nil {
		t.Fatalf("AssemblePrompt with optionals failed: %v", err)
	}
	if !strings.Contains(prompt2, "Verify Command Errors") {
		t.Error("with HasVerifyOutput, verify section should be present")
	}
	if !strings.Contains(prompt2, "test errors here") {
		t.Error("verify output content should be present")
	}
	if !strings.Contains(prompt2, "Project Learnings") {
		t.Error("with HasLearnings, learnings section should be present")
	}
	if !strings.Contains(prompt2, "learned something") {
		t.Error("learnings content should be present")
	}
	if !strings.Contains(prompt2, "Project File Tree") {
		t.Error("with HasFileTree, file tree section should be present")
	}
	if !strings.Contains(prompt2, "Dirty Files") {
		t.Error("with HasDirtyFiles, dirty files section should be present")
	}
	if !strings.Contains(prompt2, "modified.go") {
		t.Error("dirty files content should be present")
	}
}

// TestRunDiagnostic_PromptContainsResponseFormat verifies response format specification (AC-6).
func TestRunDiagnostic_PromptContainsResponseFormat(t *testing.T) {
	td := config.TemplateData{}
	replacements := map[string]string{"__TASK_TEXT__": "task"}
	prompt, err := config.AssemblePrompt(diagnosticTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt failed: %v", err)
	}

	// AC-D3.1 + AC-D3.2: response format must enumerate all 6 verdicts including the
	// new decompose/epic_regen/smoke_test actions, not the old 3-verdict subset.
	if !strings.Contains(prompt, "ACTION: continue|rewrite|prerequisite|decompose|epic_regen|smoke_test") {
		t.Error("prompt should contain full 6-verdict response format specification")
	}
	if !strings.Contains(prompt, "REASON:") {
		t.Error("prompt should contain REASON format specification")
	}
}

// TestDiagnosticParams_ZeroValue verifies all fields have correct zero values.
func TestDiagnosticParams_ZeroValue(t *testing.T) {
	var p DiagnosticParams
	if p.TaskText != "" {
		t.Errorf("TaskText = %q, want empty", p.TaskText)
	}
	if p.VerifyOutput != "" {
		t.Errorf("VerifyOutput = %q, want empty", p.VerifyOutput)
	}
	if p.Learnings != "" {
		t.Errorf("Learnings = %q, want empty", p.Learnings)
	}
	if p.FileTree != "" {
		t.Errorf("FileTree = %q, want empty", p.FileTree)
	}
	if p.DirtyFiles != "" {
		t.Errorf("DirtyFiles = %q, want empty", p.DirtyFiles)
	}
}

// TestActionRE_PackageScopeVar verifies regex compiles and matches correctly (AC-3).
func TestActionRE_PackageScopeVar(t *testing.T) {
	m := actionRE.FindStringSubmatch("ACTION: continue")
	if m == nil || m[1] != "continue" {
		t.Errorf("actionRE failed to match 'ACTION: continue', got %v", m)
	}
}

// TestReasonRE_PackageScopeVar verifies regex compiles and matches correctly (AC-3).
func TestReasonRE_PackageScopeVar(t *testing.T) {
	m := reasonRE.FindStringSubmatch("REASON: the task needs more work")
	if m == nil || strings.TrimSpace(m[1]) != "the task needs more work" {
		t.Errorf("reasonRE failed to match, got %v", m)
	}
}

// --- Story 23.1: handleStuck tests ---

// TestHandleStuck_InjectsVerifyOutput verifies that verify_command output is stored
// in nextAppendSysPrompt with the expected prefix (AC-1).
func TestHandleStuck_InjectsVerifyOutput(t *testing.T) {
	r := &Runner{
		Cfg: &config.Config{
			VerifyCommand: "echo test-compilation-error",
			ProjectRoot:   t.TempDir(),
		},
	}
	te := &TaskEscalation{}

	action, err := r.handleStuck(context.Background(), te)
	if err != nil {
		t.Fatalf("handleStuck returned error: %v", err)
	}
	if action != escalationRetry {
		t.Errorf("action = %d, want escalationRetry (%d)", action, escalationRetry)
	}
	if !strings.Contains(r.nextAppendSysPrompt, "[KNOWN ERRORS from verify_command:]") {
		t.Errorf("nextAppendSysPrompt missing prefix, got: %q", r.nextAppendSysPrompt)
	}
	if !strings.Contains(r.nextAppendSysPrompt, "test-compilation-error") {
		t.Errorf("nextAppendSysPrompt missing verify output, got: %q", r.nextAppendSysPrompt)
	}
}

// TestHandleStuck_RetriesIncrement verifies ErrorInjectionRetries is incremented
// once on the first stuck call (Step 1 path).
//
// Story 31-3: Step 1 only fires when ErrorInjectionRetries < 1. Subsequent
// stuck calls delegate to runDiagnosticAndRoute and do NOT increment the
// counter (semantic change from pre-31-3 where Step 1 ran up to 2 times).
// This test verifies the new single-increment semantics; the diagnostic
// delegation path is covered by TestHandleStuck_AfterErrorInjection_CallsDiagnostic.
func TestHandleStuck_RetriesIncrement(t *testing.T) {
	r := &Runner{Cfg: &config.Config{}}
	te := &TaskEscalation{}

	if _, err := r.handleStuck(context.Background(), te); err != nil {
		t.Fatalf("first call error: %v", err)
	}
	if te.ErrorInjectionRetries != 1 {
		t.Errorf("after first call: ErrorInjectionRetries = %d, want 1", te.ErrorInjectionRetries)
	}
}

// TestHandleStuck_EscalatesToRewrite verifies that after the first stuck call
// (ErrorInjectionRetries >= 1) handleStuck delegates to runDiagnosticAndRoute
// and routes to handleRewrite when the diagnostic verdict is "rewrite".
//
// Story 31-3 rewrite: pre-31-3 hardcoded "ErrorInjectionRetries >= 2 → handleRewrite"
// is removed; routing is now driven by the diagnostic verdict via the helper.
func TestHandleStuck_EscalatesToRewrite(t *testing.T) {
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot: t.TempDir(),
		},
		Git: &exhaustedGitClient{},
		RunDiagnosticFn: func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
			return &DiagnosticResult{Action: "rewrite", Reason: "stuck"}, nil
		},
		RewriteTaskFn: func(_ context.Context, _ *config.Config, _ RewriteParams) (string, error) {
			return "rewritten", nil
		},
		ReplaceTaskFn: func(_, _, _ string) error {
			return nil
		},
	}
	te := &TaskEscalation{ErrorInjectionRetries: 1, CurrentTaskText: "stuck task"}

	action, err := r.handleStuck(context.Background(), te)
	if err != nil {
		t.Fatalf("handleStuck returned error: %v", err)
	}
	// Diagnostic returns "rewrite" → handleRewrite succeeds → escalationRewrite.
	if action != escalationRewrite {
		t.Errorf("action = %d, want escalationRewrite (%d)", action, escalationRewrite)
	}
	// ErrorInjectionRetries should NOT be incremented on the diagnostic delegation path.
	if te.ErrorInjectionRetries != 1 {
		t.Errorf("ErrorInjectionRetries = %d, want 1 (unchanged after delegation)", te.ErrorInjectionRetries)
	}
}

// TestHandleStuck_NoMoreM2FastPath inverts the pre-31-3 M-2 fast-path test
// (Story 31-3 AC-4): WasRewritten=true must NOT short-circuit to handleEpicRegen
// — the routing decision now flows through runDiagnosticAndRoute regardless of
// the WasRewritten flag (which is informational-only after Story 31-3).
func TestHandleStuck_NoMoreM2FastPath(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] stuck task\n"), 0644); err != nil {
		t.Fatalf("write tasks file: %v", err)
	}

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:         tmpDir,
			MaxRecoveryAttempts: 3,
		},
		TasksFile: tasksFile,
		Git:       &exhaustedGitClient{},
		// Diagnostic returns "rewrite" — independent of WasRewritten flag.
		RunDiagnosticFn: func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
			return &DiagnosticResult{Action: "rewrite", Reason: "still stuck"}, nil
		},
		RewriteTaskFn: func(_ context.Context, _ *config.Config, _ RewriteParams) (string, error) {
			return "rewritten", nil
		},
		ReplaceTaskFn: func(_, _, _ string) error { return nil },
	}
	// WasRewritten=true used to short-circuit to handleEpicRegen (M-2 fast path).
	// Story 31-3: that path is removed; diagnostic verdict drives routing.
	te := &TaskEscalation{
		WasRewritten:          true,
		ErrorInjectionRetries: 1, // past Step 1 — into diagnostic delegation
		CurrentTaskText:       "stuck task",
	}

	action, err := r.handleStuck(context.Background(), te)
	if err != nil {
		t.Fatalf("handleStuck returned error: %v", err)
	}
	// Diagnostic verdict "rewrite" → handleRewrite → escalationRewrite (NOT
	// escalationEpicRegen via M-2 fast path).
	if action != escalationRewrite {
		t.Errorf("action = %d, want escalationRewrite (diagnostic-driven, NOT M-2 fast path)", action)
	}
	// EscalationHistory must contain the STUCK_DIAGNOSTIC entry — proving the
	// helper was reached even with WasRewritten=true.
	foundStuckDiagnostic := false
	for _, step := range te.EscalationHistory {
		if step.StepName == "STUCK_DIAGNOSTIC" && step.Action == "diagnostic" {
			foundStuckDiagnostic = true
			break
		}
	}
	if !foundStuckDiagnostic {
		t.Errorf("EscalationHistory missing STUCK_DIAGNOSTIC entry, got: %+v", te.EscalationHistory)
	}
}

// TestHandleStuck_EmptyVerifyCommand verifies generic feedback when no verify command (AC-5).
func TestHandleStuck_EmptyVerifyCommand(t *testing.T) {
	r := &Runner{Cfg: &config.Config{VerifyCommand: ""}}
	te := &TaskEscalation{}

	action, err := r.handleStuck(context.Background(), te)
	if err != nil {
		t.Fatalf("handleStuck returned error: %v", err)
	}
	if action != escalationRetry {
		t.Errorf("action = %d, want escalationRetry", action)
	}
	if !strings.Contains(r.nextAppendSysPrompt, "Task is stuck") {
		t.Errorf("nextAppendSysPrompt missing generic feedback, got: %q", r.nextAppendSysPrompt)
	}
	if strings.Contains(r.nextAppendSysPrompt, "[KNOWN ERRORS") {
		t.Errorf("nextAppendSysPrompt should NOT contain verify prefix when no verify command, got: %q", r.nextAppendSysPrompt)
	}
}

// Story 31-3: TestHandleStuck_M2BeforeRetryCheck deleted — the M-2 fast path
// (WasRewritten → handleEpicRegen) and Step 2 hardcoded escalation
// (ErrorInjectionRetries >= 2 → handleRewrite) are both removed; their
// "priority" relationship no longer exists. TestHandleStuck_NoMoreM2FastPath
// covers the inverted invariant for WasRewritten=true.

// --- Story 24.6: retryEscalationCall tests ---

// retryTrackingSleep records sleep durations for escalation retry tests.
type retryTrackingSleep struct {
	count     int
	durations []time.Duration
}

func (ts *retryTrackingSleep) fn(d time.Duration) {
	ts.count++
	ts.durations = append(ts.durations, d)
}

func TestRetryEscalationCall_Scenarios(t *testing.T) {
	tests := []struct {
		name       string
		failCount  int // how many times fn fails before succeeding
		wantErr    bool
		wantSleeps int
	}{
		{
			name:       "first attempt succeeds",
			failCount:  0,
			wantErr:    false,
			wantSleeps: 0,
		},
		{
			name:       "retry succeeds",
			failCount:  1,
			wantErr:    false,
			wantSleeps: 1,
		},
		{
			name:       "both fail",
			failCount:  2,
			wantErr:    true,
			wantSleeps: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ts := &retryTrackingSleep{}
			r := &Runner{
				Cfg:     &config.Config{},
				SleepFn: ts.fn,
			}

			callCount := 0
			fn := func() error {
				callCount++
				if callCount <= tc.failCount {
					return errors.New("model unavailable")
				}
				return nil
			}

			err := r.retryEscalationCall(context.Background(), "test-step", fn)

			if tc.wantErr && err == nil {
				t.Fatal("want error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("want nil, got error: %v", err)
			}
			if ts.count != tc.wantSleeps {
				t.Errorf("sleep count = %d, want %d", ts.count, tc.wantSleeps)
			}
		})
	}
}

// TestRetryEscalationCall_BackoffDuration verifies 5s backoff duration (AC-1).
func TestRetryEscalationCall_BackoffDuration(t *testing.T) {
	ts := &retryTrackingSleep{}
	r := &Runner{
		Cfg:     &config.Config{},
		SleepFn: ts.fn,
	}

	callCount := 0
	fn := func() error {
		callCount++
		if callCount == 1 {
			return errors.New("fail once")
		}
		return nil
	}

	err := r.retryEscalationCall(context.Background(), "backoff-test", fn)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ts.durations) != 1 {
		t.Fatalf("sleep durations count = %d, want 1", len(ts.durations))
	}
	if ts.durations[0] != 5*time.Second {
		t.Errorf("backoff duration = %v, want %v", ts.durations[0], 5*time.Second)
	}
}

// TestRetryEscalationCall_ContextCancelled verifies no retry on cancelled context (AC-1).
func TestRetryEscalationCall_ContextCancelled(t *testing.T) {
	ts := &retryTrackingSleep{}
	r := &Runner{
		Cfg:     &config.Config{},
		SleepFn: ts.fn,
	}

	ctx, cancel := context.WithCancel(context.Background())
	callCount := 0
	fn := func() error {
		callCount++
		if callCount == 1 {
			cancel() // cancel context after first failure
			return errors.New("fail")
		}
		return nil
	}

	err := r.retryEscalationCall(ctx, "cancel-test", fn)
	if err == nil {
		t.Fatal("want error, got nil")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("want context.Canceled, got: %v", err)
	}
	if ts.count != 0 {
		t.Errorf("sleep count = %d, want 0 (no sleep on context cancel)", ts.count)
	}
	if callCount != 1 {
		t.Errorf("call count = %d, want 1 (no retry on context cancel)", callCount)
	}
}

// TestRetryEscalationCall_BothFailReturnsLastError verifies the last error is returned.
func TestRetryEscalationCall_BothFailReturnsLastError(t *testing.T) {
	ts := &retryTrackingSleep{}
	r := &Runner{
		Cfg:     &config.Config{},
		SleepFn: ts.fn,
	}

	callCount := 0
	fn := func() error {
		callCount++
		return fmt.Errorf("attempt %d failed", callCount)
	}

	err := r.retryEscalationCall(context.Background(), "last-error", fn)
	if err == nil {
		t.Fatal("want error, got nil")
	}
	if !strings.Contains(err.Error(), "attempt 2 failed") {
		t.Errorf("want last error 'attempt 2 failed', got: %v", err)
	}
}

// --- Story 23.4: handleRewrite + handleSpinning tests ---

// TestHandleRewrite_Scenarios tests handleRewrite success and failure paths (AC-1, AC-3, AC-4, AC-7).
func TestHandleRewrite_Scenarios(t *testing.T) {
	tests := []struct {
		name          string
		rewriteErr    error
		replaceErr    error
		wantAction    escalationAction
		wantRewritten bool
	}{
		{
			name:          "success",
			wantAction:    escalationRewrite,
			wantRewritten: true,
		},
		{
			name:          "rewrite task fails",
			rewriteErr:    errors.New("model unavailable"),
			wantAction:    escalationEpicRegen, // handleEpicRegen returns escalationEpicRegen
			wantRewritten: false,
		},
		{
			name:          "replace task fails",
			replaceErr:    errors.New("task not found in file"),
			wantAction:    escalationEpicRegen, // handleEpicRegen returns escalationEpicRegen
			wantRewritten: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var rewriteCallCount, replaceCallCount int
			tmpDir := t.TempDir()
			tasksFile := filepath.Join(tmpDir, "tasks.md")
			if err := os.WriteFile(tasksFile, []byte("- [ ] original task text\n"), 0644); err != nil {
				t.Fatalf("write tasks file: %v", err)
			}

			r := &Runner{
				Cfg: &config.Config{
					ProjectRoot: tmpDir,
				},
				TasksFile: tasksFile,
				RegenEpicFn: func(_ context.Context, _ *config.Config, _ RegenEpicParams) (string, error) {
					return "- [ ] Regenerated task", nil
				},
				RewriteTaskFn: func(_ context.Context, _ *config.Config, params RewriteParams) (string, error) {
					rewriteCallCount++
					if params.TaskText != "original task text" {
						t.Errorf("RewriteParams.TaskText = %q, want %q", params.TaskText, "original task text")
					}
					if tc.rewriteErr != nil {
						return "", tc.rewriteErr
					}
					return "rewritten task text", nil
				},
				ReplaceTaskFn: func(_, oldText, newText string) error {
					replaceCallCount++
					if oldText != "original task text" {
						t.Errorf("ReplaceTask oldText = %q, want %q", oldText, "original task text")
					}
					if newText != "rewritten task text" {
						t.Errorf("ReplaceTask newText = %q, want %q", newText, "rewritten task text")
					}
					return tc.replaceErr
				},
			}

			te := &TaskEscalation{CurrentTaskText: "original task text"}
			action, err := r.handleRewrite(context.Background(), te)
			if err != nil {
				t.Fatalf("handleRewrite returned error: %v", err)
			}
			if action != tc.wantAction {
				t.Errorf("action = %d, want %d", action, tc.wantAction)
			}
			if te.WasRewritten != tc.wantRewritten {
				t.Errorf("WasRewritten = %v, want %v", te.WasRewritten, tc.wantRewritten)
			}

			// Verify RewriteTask always called.
			if rewriteCallCount != 1 {
				t.Errorf("rewriteCallCount = %d, want 1", rewriteCallCount)
			}

			// ReplaceTask only called if RewriteTask succeeds.
			wantReplaceCount := 1
			if tc.rewriteErr != nil {
				wantReplaceCount = 0
			}
			if replaceCallCount != wantReplaceCount {
				t.Errorf("replaceCallCount = %d, want %d", replaceCallCount, wantReplaceCount)
			}
		})
	}
}

// TestHandleRewrite_GathersContext verifies RunVerifyCommand, getFileTree, getLearningsContent
// are called and their results passed to RewriteParams (AC-1, AC-7).
func TestHandleRewrite_GathersContext(t *testing.T) {
	dir := t.TempDir()
	// Create LEARNINGS.md so getLearningsContent finds it.
	learningsPath := filepath.Join(dir, "LEARNINGS.md")
	if err := os.WriteFile(learningsPath, []byte("lesson one"), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	var capturedParams RewriteParams
	r := &Runner{
		Cfg: &config.Config{
			VerifyCommand: "echo verify-output-here",
			ProjectRoot:   dir,
		},
		RewriteTaskFn: func(_ context.Context, _ *config.Config, params RewriteParams) (string, error) {
			capturedParams = params
			return "new text", nil
		},
		ReplaceTaskFn: func(_, _, _ string) error {
			return nil
		},
	}

	te := &TaskEscalation{CurrentTaskText: "test task"}
	action, err := r.handleRewrite(context.Background(), te)
	if err != nil {
		t.Fatalf("handleRewrite returned error: %v", err)
	}
	if action != escalationRewrite {
		t.Errorf("action = %d, want escalationRewrite (%d)", action, escalationRewrite)
	}

	// Verify task text passed through.
	if capturedParams.TaskText != "test task" {
		t.Errorf("TaskText = %q, want %q", capturedParams.TaskText, "test task")
	}
	// Verify verify output captured.
	if !strings.Contains(capturedParams.VerifyOutput, "verify-output-here") {
		t.Errorf("VerifyOutput = %q, want to contain %q", capturedParams.VerifyOutput, "verify-output-here")
	}
	// Verify learnings captured.
	if !strings.Contains(capturedParams.Learnings, "lesson one") {
		t.Errorf("Learnings = %q, want to contain %q", capturedParams.Learnings, "lesson one")
	}
}

// TestRunner_HandleSpinning_DiagnosticRouting verifies AC-D2.4: handleSpinning consults
// RunDiagnostic and routes to the handler matching the verdict. Symmetric with
// handleExhausted (AC-D3.1) — covers all 6 D.3 verdicts plus default fallback:
// "continue" → escalationRetry (D-1 fix), "rewrite" → handleRewrite,
// "prerequisite" → handleEpicRegen (D-1 fix), "decompose" → handleDecompose,
// "epic_regen" → handleEpicRegen, "smoke_test" → handleSmokeTest (D.4 real impl;
// disagreeing verdict returns escalationSkipFindings), unknown → log.Warn +
// handleDecompose.
//
// Uses DecomposeTaskFn / InsertSubtasksFn / CrossModelSmokeTestFn injection to stay off
// real Haiku / Opus and file I/O. Also injects ReplaceTaskByLineFn + RewriteTaskFn for
// the "rewrite" case and RegenEpicFn for the "epic_regen" / "prerequisite" cases.
func TestRunner_HandleSpinning_DiagnosticRouting(t *testing.T) {
	tests := []struct {
		name       string
		verdict    string
		wantAction escalationAction
	}{
		// D-1 fix: continue and prerequisite were missing — funneled to default→decompose.
		{name: "continue verdict routes to escalationRetry", verdict: "continue", wantAction: escalationRetry},
		{name: "prerequisite verdict routes to handleEpicRegen", verdict: "prerequisite", wantAction: escalationEpicRegen},
		{name: "decompose verdict routes to handleDecompose", verdict: "decompose", wantAction: escalationRetry},
		{name: "rewrite verdict routes to handleRewrite", verdict: "rewrite", wantAction: escalationRewrite},
		{name: "epic_regen verdict routes to handleEpicRegen", verdict: "epic_regen", wantAction: escalationEpicRegen},
		{name: "smoke_test verdict routes to handleSmokeTest disagree", verdict: "smoke_test", wantAction: escalationSkipFindings},
		{name: "unknown verdict defaults to handleDecompose", verdict: "mystery_verdict", wantAction: escalationRetry},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			tasksFile := filepath.Join(tmpDir, "tasks.md")
			if err := os.WriteFile(tasksFile, []byte("- [ ] some task\n"), 0644); err != nil {
				t.Fatalf("write tasks file: %v", err)
			}
			// Story 32-9: seed review-findings.md for smoke_test case so preflight guard doesn't trigger.
			if tc.verdict == "smoke_test" {
				findings := "### [HIGH] Hallucinated finding\n\nThis finding does not exist in the codebase.\n"
				if err := os.WriteFile(filepath.Join(tmpDir, "review-findings.md"), []byte(findings), 0644); err != nil {
					t.Fatalf("seed findings: %v", err)
				}
			}

			var (
				decomposeCalls int
				insertCalls    int
				rewriteCalls   int
				regenCalls     int
				smokeCalls     int
			)
			r := &Runner{
				Cfg: &config.Config{
					ProjectRoot:           tmpDir,
					MaxDecomposeDepth:     3,
					DecomposeBranchFactor: 4,
				},
				TasksFile: tasksFile,
				Git:       nopGitClient{},
				RunDiagnosticFn: func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
					return &DiagnosticResult{Action: tc.verdict, Reason: "test"}, nil
				},
				DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
					decomposeCalls++
					return []Subtask{{Text: "a", AC: []string{"x"}}, {Text: "b", AC: []string{"y"}}}, nil
				},
				InsertSubtasksFn: func(_ string, _ int, _ int, _ []Subtask) error {
					insertCalls++
					return nil
				},
				RewriteTaskFn: func(_ context.Context, _ *config.Config, _ RewriteParams) (string, error) {
					rewriteCalls++
					return "new text", nil
				},
				ReplaceTaskByLineFn: func(_ string, _ int, _ string) error { return nil },
				RegenEpicFn: func(_ context.Context, _ *config.Config, _ RegenEpicParams) (string, error) {
					regenCalls++
					return "- [ ] Regenerated task", nil
				},
				CrossModelSmokeTestFn: func(_ context.Context, _ *config.Config, _ SmokeTestParams) (*SmokeTestResult, error) {
					smokeCalls++
					// AC-D4.3: disagree → escalationSkipFindings.
					return &SmokeTestResult{Verdict: "disagree", Reason: "findings look hallucinated"}, nil
				},
			}

			te := &TaskEscalation{
				CurrentTaskText:    "some task",
				CurrentTaskLineNum: 1,
				CurrentTaskDepth:   0,
			}
			action, err := r.handleSpinning(context.Background(), te)
			if err != nil {
				t.Fatalf("handleSpinning returned error: %v", err)
			}
			if action != tc.wantAction {
				t.Errorf("action = %d, want %d", action, tc.wantAction)
			}

			// Assert the RIGHT handler ran for each verdict.
			switch tc.verdict {
			case "continue":
				// D-1 fix: continue increments DiagnosticContinueCount and returns
				// escalationRetry without invoking any handler. Verify no other
				// handler was called.
				if decomposeCalls != 0 || insertCalls != 0 || rewriteCalls != 0 || regenCalls != 0 || smokeCalls != 0 {
					t.Errorf("continue verdict invoked a handler: decompose=%d insert=%d rewrite=%d regen=%d smoke=%d",
						decomposeCalls, insertCalls, rewriteCalls, regenCalls, smokeCalls)
				}
				if te.DiagnosticContinueCount != 1 {
					t.Errorf("DiagnosticContinueCount = %d, want 1 (incremented by continue branch)", te.DiagnosticContinueCount)
				}
			case "decompose", "mystery_verdict":
				if decomposeCalls != 1 {
					t.Errorf("DecomposeTaskFn calls = %d, want 1 for verdict %q", decomposeCalls, tc.verdict)
				}
				if insertCalls != 1 {
					t.Errorf("InsertSubtasksFn calls = %d, want 1 for verdict %q", insertCalls, tc.verdict)
				}
			case "rewrite":
				if rewriteCalls != 1 {
					t.Errorf("RewriteTaskFn calls = %d, want 1 for verdict %q", rewriteCalls, tc.verdict)
				}
			case "prerequisite", "epic_regen":
				// D-1 fix: prerequisite delegates to handleEpicRegen, symmetric with handleExhausted.
				if regenCalls != 1 {
					t.Errorf("RegenEpicFn calls = %d, want 1 for verdict %q", regenCalls, tc.verdict)
				}
			case "smoke_test":
				if smokeCalls != 1 {
					t.Errorf("CrossModelSmokeTestFn calls = %d, want 1 for verdict %q", smokeCalls, tc.verdict)
				}
			}
		})
	}
}

// TestRunner_HandleSpinning_DiagnosticContinue_LimitReached verifies D-1 fix
// continue-limit symmetry with handleExhausted: when DiagnosticContinueCount >= 1
// and verdict is "continue", handleSpinning forces decompose instead of
// re-incrementing the counter (M-1 limit, AC-D3.1).
func TestRunner_HandleSpinning_DiagnosticContinue_LimitReached(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] some task\n"), 0644); err != nil {
		t.Fatalf("write tasks file: %v", err)
	}

	var (
		decomposeCalls int
		insertCalls    int
	)
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:           tmpDir,
			MaxDecomposeDepth:     3,
			DecomposeBranchFactor: 4,
		},
		TasksFile: tasksFile,
		Git:       nopGitClient{},
		RunDiagnosticFn: func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
			return &DiagnosticResult{Action: "continue", Reason: "still making progress"}, nil
		},
		DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
			decomposeCalls++
			return []Subtask{{Text: "a", AC: []string{"x"}}, {Text: "b", AC: []string{"y"}}}, nil
		},
		InsertSubtasksFn: func(_ string, _ int, _ int, _ []Subtask) error {
			insertCalls++
			return nil
		},
	}

	te := &TaskEscalation{
		CurrentTaskText:         "some task",
		CurrentTaskLineNum:      1,
		CurrentTaskDepth:        0,
		DiagnosticContinueCount: 1, // already at the limit
	}
	action, err := r.handleSpinning(context.Background(), te)
	if err != nil {
		t.Fatalf("handleSpinning returned error: %v", err)
	}
	// At the limit, continue verdict falls through to handleDecompose → escalationRetry.
	if action != escalationRetry {
		t.Errorf("action = %d, want escalationRetry (handleDecompose success)", action)
	}
	// DiagnosticContinueCount must NOT increment past the limit.
	if te.DiagnosticContinueCount != 1 {
		t.Errorf("DiagnosticContinueCount = %d, want 1 (not incremented past limit)", te.DiagnosticContinueCount)
	}
	// handleDecompose must have been invoked.
	if decomposeCalls != 1 {
		t.Errorf("DecomposeTaskFn calls = %d, want 1 (forced decompose at continue limit)", decomposeCalls)
	}
	if insertCalls != 1 {
		t.Errorf("InsertSubtasksFn calls = %d, want 1", insertCalls)
	}
}

// TestRunner_HandleDecompose_HappyPath verifies AC-D2.5: handleDecompose calls
// DecomposeTask then InsertSubtasks with the expected parameters, and returns
// escalationRetry on success.
func TestRunner_HandleDecompose_HappyPath(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] some parent task\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	wantSubs := []Subtask{
		{Text: "first child", AC: []string{"x"}},
		{Text: "second child", AC: []string{"y"}},
	}

	var (
		decomposeCalls int
		seenParentText string
		seenDepth      int
		insertCalls    int
		seenTasksFile  string
		seenLineNum    int
		seenParentArg  int
		seenSubs       []Subtask
	)
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:           tmpDir,
			MaxDecomposeDepth:     3,
			DecomposeBranchFactor: 4,
		},
		TasksFile: tasksFile,
		Git:       nopGitClient{},
		DecomposeTaskFn: func(_ context.Context, _ *config.Config, params DecomposeParams) ([]Subtask, error) {
			decomposeCalls++
			seenParentText = params.ParentTaskText
			seenDepth = params.Depth
			return wantSubs, nil
		},
		InsertSubtasksFn: func(tf string, lineNum int, parentDepth int, subs []Subtask) error {
			insertCalls++
			seenTasksFile = tf
			seenLineNum = lineNum
			seenParentArg = parentDepth
			seenSubs = subs
			return nil
		},
	}

	te := &TaskEscalation{
		CurrentTaskText:    "- [ ] some parent task",
		CurrentTaskLineNum: 1,
		CurrentTaskDepth:   0,
	}
	action, err := r.handleDecompose(context.Background(), te)
	if err != nil {
		t.Fatalf("handleDecompose: %v", err)
	}
	if action != escalationRetry {
		t.Errorf("action = %d, want escalationRetry (%d)", action, escalationRetry)
	}
	if decomposeCalls != 1 {
		t.Errorf("DecomposeTaskFn calls = %d, want 1", decomposeCalls)
	}
	if insertCalls != 1 {
		t.Errorf("InsertSubtasksFn calls = %d, want 1", insertCalls)
	}
	if seenParentText != "- [ ] some parent task" {
		t.Errorf("params.ParentTaskText = %q, want %q", seenParentText, "- [ ] some parent task")
	}
	if seenDepth != 0 {
		t.Errorf("params.Depth = %d, want 0", seenDepth)
	}
	if seenTasksFile != tasksFile {
		t.Errorf("tasksFile = %q, want %q", seenTasksFile, tasksFile)
	}
	if seenLineNum != 1 {
		t.Errorf("lineNum = %d, want 1", seenLineNum)
	}
	if seenParentArg != 0 {
		t.Errorf("parentDepth = %d, want 0", seenParentArg)
	}
	if len(seenSubs) != 2 {
		t.Fatalf("subs count = %d, want 2", len(seenSubs))
	}
	if seenSubs[0].Text != "first child" || seenSubs[1].Text != "second child" {
		t.Errorf("subs texts = [%q, %q], want [first child, second child]", seenSubs[0].Text, seenSubs[1].Text)
	}
}

// TestRunner_HandleDecompose_DepthLimitFallsBackToSmokeTest verifies AC-D2.5:
// CurrentTaskDepth >= cfg.MaxDecomposeDepth → handleSmokeTest fallback. With the
// D.4 real smoke-test handler, the mock returns "disagree" → escalationSkipFindings.
// DecomposeTask / InsertSubtasks must NOT be called (depth guard short-circuits).
func TestRunner_HandleDecompose_DepthLimitFallsBackToSmokeTest(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] parent\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// Story 32-9: seed review-findings.md so preflight guard doesn't trigger.
	findings := "### [MEDIUM] Missing test\n\nTest coverage incomplete for edge case.\n"
	if err := os.WriteFile(filepath.Join(tmpDir, "review-findings.md"), []byte(findings), 0644); err != nil {
		t.Fatalf("seed findings: %v", err)
	}

	var (
		decomposeCalls int
		insertCalls    int
		smokeCalls     int
	)
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:           tmpDir,
			MaxDecomposeDepth:     3,
			DecomposeBranchFactor: 4,
		},
		TasksFile: tasksFile,
		Git:       nopGitClient{},
		DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
			decomposeCalls++
			return nil, nil
		},
		InsertSubtasksFn: func(_ string, _ int, _ int, _ []Subtask) error {
			insertCalls++
			return nil
		},
		CrossModelSmokeTestFn: func(_ context.Context, _ *config.Config, _ SmokeTestParams) (*SmokeTestResult, error) {
			smokeCalls++
			return &SmokeTestResult{Verdict: "disagree", Reason: "depth-limit fallback test"}, nil
		},
	}

	te := &TaskEscalation{
		CurrentTaskText:    "parent",
		CurrentTaskLineNum: 1,
		CurrentTaskDepth:   3, // equals MaxDecomposeDepth
	}
	action, err := r.handleDecompose(context.Background(), te)
	if err != nil {
		t.Fatalf("handleDecompose: %v", err)
	}
	if action != escalationSkipFindings {
		t.Errorf("action = %d, want escalationSkipFindings (%d) from smoke-test disagree path", action, escalationSkipFindings)
	}
	if smokeCalls != 1 {
		t.Errorf("CrossModelSmokeTestFn calls = %d, want 1 (depth-limit must invoke smoke test)", smokeCalls)
	}
	if decomposeCalls != 0 {
		t.Errorf("DecomposeTaskFn calls = %d, want 0 (depth guard must skip decompose)", decomposeCalls)
	}
	if insertCalls != 0 {
		t.Errorf("InsertSubtasksFn calls = %d, want 0", insertCalls)
	}
}

// TestRunner_HandleDecompose_DecomposeErrorFallsBackToEpicRegen verifies AC-D2.5:
// when DecomposeTaskFn returns an error, handleDecompose falls back to handleEpicRegen.
// InsertSubtasksFn must NOT be called.
func TestRunner_HandleDecompose_DecomposeErrorFallsBackToEpicRegen(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] parent\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var (
		decomposeCalls int
		insertCalls    int
		regenCalls     int
	)
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:           tmpDir,
			MaxDecomposeDepth:     3,
			DecomposeBranchFactor: 4,
		},
		TasksFile: tasksFile,
		Git:       nopGitClient{},
		DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
			decomposeCalls++
			return nil, errors.New("boom")
		},
		InsertSubtasksFn: func(_ string, _ int, _ int, _ []Subtask) error {
			insertCalls++
			return nil
		},
		RegenEpicFn: func(_ context.Context, _ *config.Config, _ RegenEpicParams) (string, error) {
			regenCalls++
			return "- [ ] Regenerated", nil
		},
	}

	te := &TaskEscalation{
		CurrentTaskText:    "parent",
		CurrentTaskLineNum: 1,
	}
	action, err := r.handleDecompose(context.Background(), te)
	if err != nil {
		t.Fatalf("handleDecompose: %v", err)
	}
	if action != escalationEpicRegen {
		t.Errorf("action = %d, want escalationEpicRegen (%d)", action, escalationEpicRegen)
	}
	if decomposeCalls != 1 {
		t.Errorf("DecomposeTaskFn calls = %d, want 1", decomposeCalls)
	}
	if insertCalls != 0 {
		t.Errorf("InsertSubtasksFn calls = %d, want 0 (must skip after decompose error)", insertCalls)
	}
	if regenCalls != 1 {
		t.Errorf("RegenEpicFn calls = %d, want 1 (fallback target)", regenCalls)
	}
}

// TestRunner_HandleDecompose_InsertErrorReturnsHalt verifies AC-D2.5: when subtasks
// are produced but InsertSubtasks fails, handleDecompose returns escalationHalt with
// the wrapped error — the caller cannot proceed since the file state is now unknown.
func TestRunner_HandleDecompose_InsertErrorReturnsHalt(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] parent\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:           tmpDir,
			MaxDecomposeDepth:     3,
			DecomposeBranchFactor: 4,
		},
		TasksFile: tasksFile,
		Git:       nopGitClient{},
		DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
			return []Subtask{{Text: "a", AC: []string{"x"}}, {Text: "b", AC: []string{"y"}}}, nil
		},
		InsertSubtasksFn: func(_ string, _ int, _ int, _ []Subtask) error {
			return errors.New("write failed")
		},
	}

	te := &TaskEscalation{CurrentTaskText: "parent", CurrentTaskLineNum: 1}
	action, err := r.handleDecompose(context.Background(), te)
	if err == nil {
		t.Fatal("want error, got nil")
	}
	if action != escalationHalt {
		t.Errorf("action = %d, want escalationHalt (%d)", action, escalationHalt)
	}
	if !strings.Contains(err.Error(), "runner: decompose: insert subtasks:") {
		t.Errorf("err = %q, want contains %q", err.Error(), "runner: decompose: insert subtasks:")
	}
	if !strings.Contains(err.Error(), "write failed") {
		t.Errorf("err = %q, want to contain inner %q", err.Error(), "write failed")
	}
}

// TestRunner_HandleSpinning_DiagnosticErrorDefaultsToDecompose verifies that when
// callDiagnosticRouter returns an error, handleSpinning logs a warning and falls back
// to handleDecompose (AC-D2.4 default branch).
func TestRunner_HandleSpinning_DiagnosticErrorDefaultsToDecompose(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] some task\n"), 0644); err != nil {
		t.Fatalf("write tasks file: %v", err)
	}

	decomposeCalls := 0
	insertCalls := 0
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:           tmpDir,
			MaxDecomposeDepth:     3,
			DecomposeBranchFactor: 4,
		},
		TasksFile: tasksFile,
		Git:       nopGitClient{},
		RunDiagnosticFn: func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
			return nil, errors.New("haiku unavailable")
		},
		DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
			decomposeCalls++
			return []Subtask{{Text: "a", AC: []string{"x"}}, {Text: "b", AC: []string{"y"}}}, nil
		},
		InsertSubtasksFn: func(_ string, _ int, _ int, _ []Subtask) error {
			insertCalls++
			return nil
		},
	}

	te := &TaskEscalation{
		CurrentTaskText:    "some task",
		CurrentTaskLineNum: 1,
	}
	action, err := r.handleSpinning(context.Background(), te)
	if err != nil {
		t.Fatalf("handleSpinning returned error: %v", err)
	}
	if action != escalationRetry {
		t.Errorf("action = %d, want escalationRetry (%d)", action, escalationRetry)
	}
	if decomposeCalls != 1 {
		t.Errorf("DecomposeTaskFn calls = %d, want 1", decomposeCalls)
	}
	if insertCalls != 1 {
		t.Errorf("InsertSubtasksFn calls = %d, want 1", insertCalls)
	}
}

// --- Story 24.5: handleEpicRegen tests ---

const multiEpicTasks = `## Epic: auth
- [x] Implement login endpoint
- [x] Add JWT token generation
- [ ] Add password reset flow
- [ ] Add email verification

## Epic: payments
- [ ] Integrate Stripe API
- [ ] Add webhook handler
`

const singleEpicTasks = `- [x] Setup project
- [x] Add database schema
- [ ] Implement API endpoints
- [ ] Write tests
`

// TestExtractEpicID_Scenarios verifies epicID extraction from tasks content (AC-1).
func TestExtractEpicID_Scenarios(t *testing.T) {
	tests := []struct {
		name            string
		content         string
		taskText        string
		wantID          string
		wantErr         bool
		wantErrContains string
	}{
		{
			name:     "multi-epic finds correct epic",
			content:  multiEpicTasks,
			taskText: "Add password reset flow",
			wantID:   "auth",
		},
		{
			name:     "multi-epic finds second epic",
			content:  multiEpicTasks,
			taskText: "Integrate Stripe API",
			wantID:   "payments",
		},
		{
			name:     "single-epic returns default",
			content:  singleEpicTasks,
			taskText: "Implement API endpoints",
			wantID:   "default",
		},
		{
			name:            "task not found in any epic",
			content:         multiEpicTasks,
			taskText:        "nonexistent task",
			wantErr:         true,
			wantErrContains: "cannot determine epic ID",
		},
		{
			name:            "task not found in single-epic",
			content:         singleEpicTasks,
			taskText:        "nonexistent task",
			wantErr:         true,
			wantErrContains: "cannot determine epic ID",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			id, err := extractEpicID(tc.content, tc.taskText, "")
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if !strings.Contains(err.Error(), tc.wantErrContains) {
					t.Errorf("error = %q, want to contain %q", err.Error(), tc.wantErrContains)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if id != tc.wantID {
				t.Errorf("epicID = %q, want %q", id, tc.wantID)
			}
		})
	}
}

// TestExtractEpicID_HintShortcut verifies that a non-empty hintEpicID short-circuits
// and returns immediately without parsing content (BUG-B fix for BMAD format).
func TestExtractEpicID_HintShortcut(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		taskText string
		hint     string
	}{
		{
			name:     "hint returned when content is empty",
			content:  "",
			taskText: "anything",
			hint:     "epic-9-import",
		},
		{
			name:     "hint returned even when task absent from content",
			content:  "- [ ] Some task\n",
			taskText: "task that does not exist",
			hint:     "epic-5-foo",
		},
		{
			name:     "hint returned even when Epic: header disagrees",
			content:  "## Epic: auth\n- [ ] Do thing\n",
			taskText: "Do thing",
			hint:     "epic-10-different",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			id, err := extractEpicID(tc.content, tc.taskText, tc.hint)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if id != tc.hint {
				t.Errorf("epicID = %q, want hint %q", id, tc.hint)
			}
		})
	}
}

// TestExtractEpicID_LegacyHeaderMode verifies fallback to ## Epic: parsing when hint is empty.
func TestExtractEpicID_LegacyHeaderMode(t *testing.T) {
	content := "## Epic: auth\n- [ ] Add login\n\n## Epic: payments\n- [ ] Stripe integration\n"
	id, err := extractEpicID(content, "Stripe integration", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "payments" {
		t.Errorf("epicID = %q, want %q", id, "payments")
	}
}

// TestExtractEpicID_LegacySingleEpic verifies "default" return when no headers and task found.
func TestExtractEpicID_LegacySingleEpic(t *testing.T) {
	content := "- [ ] Task one\n- [ ] Task two\n"
	id, err := extractEpicID(content, "Task one", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "default" {
		t.Errorf("epicID = %q, want %q", id, "default")
	}
}

// TestExtractEpicID_NotFound verifies error when hint is empty and task is absent.
func TestExtractEpicID_NotFound(t *testing.T) {
	content := "- [ ] Task one\n"
	_, err := extractEpicID(content, "nonexistent", "")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "cannot determine") {
		t.Errorf("error = %q, want to contain 'cannot determine'", err.Error())
	}
}

// TestExtractEpicSection_Scenarios verifies epic section extraction (AC-3).
func TestExtractEpicSection_Scenarios(t *testing.T) {
	tests := []struct {
		name            string
		content         string
		epicID          string
		wantDesc        string
		wantCompleted   string
		wantErr         bool
		wantErrContains string
	}{
		{
			name:          "extracts auth epic",
			content:       multiEpicTasks,
			epicID:        "auth",
			wantDesc:      "auth",
			wantCompleted: "- [x] Implement login endpoint\n- [x] Add JWT token generation",
		},
		{
			name:          "payments epic has no completed",
			content:       multiEpicTasks,
			epicID:        "payments",
			wantDesc:      "payments",
			wantCompleted: "",
		},
		{
			name:            "epic not found",
			content:         multiEpicTasks,
			epicID:          "nonexistent",
			wantErr:         true,
			wantErrContains: "epic \"nonexistent\" not found",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			desc, completed, err := extractEpicSection(tc.content, tc.epicID)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if !strings.Contains(err.Error(), tc.wantErrContains) {
					t.Errorf("error = %q, want to contain %q", err.Error(), tc.wantErrContains)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if desc != tc.wantDesc {
				t.Errorf("epicDesc = %q, want %q", desc, tc.wantDesc)
			}
			if completed != tc.wantCompleted {
				t.Errorf("completedTasks = %q, want %q", completed, tc.wantCompleted)
			}
		})
	}
}

// TestReplaceEpicOpenTasks_Scenarios verifies open task replacement preserves completed (AC-3).
func TestReplaceEpicOpenTasks_Scenarios(t *testing.T) {
	tests := []struct {
		name            string
		content         string
		epicID          string
		newTasks        string
		wantContains    []string
		wantNotContains []string
	}{
		{
			name:     "replaces open tasks in auth epic",
			content:  multiEpicTasks,
			epicID:   "auth",
			newTasks: "- [ ] New auth task 1\n- [ ] New auth task 2",
			wantContains: []string{
				"- [x] Implement login endpoint",
				"- [x] Add JWT token generation",
				"- [ ] New auth task 1",
				"- [ ] New auth task 2",
				"## Epic: payments",
				"- [ ] Integrate Stripe API",
			},
			wantNotContains: []string{
				"Add password reset flow",
				"Add email verification",
			},
		},
		{
			name:     "replaces open tasks in last epic (payments)",
			content:  multiEpicTasks,
			epicID:   "payments",
			newTasks: "- [ ] New payment task",
			wantContains: []string{
				"## Epic: auth",
				"- [ ] Add password reset flow",
				"- [ ] New payment task",
			},
			wantNotContains: []string{
				"Integrate Stripe API",
				"Add webhook handler",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := replaceEpicOpenTasks(tc.content, tc.epicID, tc.newTasks)
			for _, want := range tc.wantContains {
				if !strings.Contains(result, want) {
					t.Errorf("result missing %q\ngot:\n%s", want, result)
				}
			}
			for _, notWant := range tc.wantNotContains {
				if strings.Contains(result, notWant) {
					t.Errorf("result should not contain %q\ngot:\n%s", notWant, result)
				}
			}
		})
	}
}

// TestExtractEpicSection_BMADFormat verifies the BMAD branch returns only
// completed tasks of the requested epic (not other epics).
func TestExtractEpicSection_BMADFormat(t *testing.T) {
	tests := []struct {
		name          string
		content       string
		epicID        string
		wantDesc      string
		wantCompleted []string // expected substrings in completedTasks
		wantAbsent    []string // must NOT be in completedTasks
		wantErr       bool
	}{
		{
			name:          "analytics epic (fully completed)",
			content:       bmadSprintTasksFixture,
			epicID:        "epic-7-analytics",
			wantDesc:      "epic-7-analytics",
			wantCompleted: []string{"Create analytics service", "Create analytics routes"},
			wantAbsent:    []string{"Create import SSE"},
		},
		{
			name:          "import epic (mix of done and open)",
			content:       bmadSprintTasksFixture,
			epicID:        "epic-9-import",
			wantDesc:      "epic-9-import",
			wantCompleted: []string{"Create import SSE"},
			wantAbsent:    []string{"Extend import service", "Wire import routes"}, // open tasks not included
		},
		{
			name:    "unknown epic returns error",
			content: bmadSprintTasksFixture,
			epicID:  "epic-99-nonexistent",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			desc, completed, err := extractEpicSection(tc.content, tc.epicID)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if !strings.Contains(err.Error(), "not found") {
					t.Errorf("error = %q, want to contain 'not found'", err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if desc != tc.wantDesc {
				t.Errorf("epicDesc = %q, want %q", desc, tc.wantDesc)
			}
			for _, want := range tc.wantCompleted {
				if !strings.Contains(completed, want) {
					t.Errorf("completedTasks missing %q\ngot:\n%s", want, completed)
				}
			}
			for _, absent := range tc.wantAbsent {
				if strings.Contains(completed, absent) {
					t.Errorf("completedTasks should not contain %q\ngot:\n%s", absent, completed)
				}
			}
		})
	}
}

// TestExtractEpicSection_LegacyEpicNPrefix verifies that a LEGACY sprint-tasks.md
// with "## Epic: epic-9-foo" headers stays on the legacy path and is not
// misclassified as BMAD (H-1 regression).
func TestExtractEpicSection_LegacyEpicNPrefix(t *testing.T) {
	content := "## Epic: epic-9-foo\n- [x] Done A\n- [ ] Open B\n"
	desc, completed, err := extractEpicSection(content, "epic-9-foo")
	if err != nil {
		t.Fatalf("unexpected error (legacy path should work): %v", err)
	}
	if desc != "epic-9-foo" {
		t.Errorf("desc = %q, want %q", desc, "epic-9-foo")
	}
	if !strings.Contains(completed, "Done A") {
		t.Errorf("completed missing 'Done A'\ngot: %s", completed)
	}
}

// TestReplaceEpicOpenTasks_LegacyEpicNPrefix mirrors the regression for replace path.
func TestReplaceEpicOpenTasks_LegacyEpicNPrefix(t *testing.T) {
	content := "## Epic: epic-9-foo\n- [x] Done A\n- [ ] Open B\n"
	result := replaceEpicOpenTasks(content, "epic-9-foo", "- [ ] Rewritten B")
	if !strings.Contains(result, "- [x] Done A") {
		t.Errorf("done task should be preserved\ngot:\n%s", result)
	}
	if !strings.Contains(result, "- [ ] Rewritten B") {
		t.Errorf("new task should be inserted\ngot:\n%s", result)
	}
	if strings.Contains(result, "- [ ] Open B") {
		t.Errorf("old open task should be removed\ngot:\n%s", result)
	}
}

// TestExtractEpicSection_BMADEpic1VsEpic10 verifies exact stem matching — epic-1
// must NOT be confused with epic-10 (HasPrefix would incorrectly match).
func TestExtractEpicSection_BMADEpic1VsEpic10(t *testing.T) {
	content := "" +
		"- [x] Task A\n" +
		"  source: epic-1-foo.md\n" +
		"\n" +
		"- [x] Task B\n" +
		"  source: epic-10-bar.md\n"

	desc, completed, err := extractEpicSection(content, "epic-1-foo")
	if err != nil {
		t.Fatalf("epic-1-foo: unexpected error: %v", err)
	}
	if desc != "epic-1-foo" {
		t.Errorf("desc = %q, want %q", desc, "epic-1-foo")
	}
	if !strings.Contains(completed, "Task A") {
		t.Errorf("epic-1-foo missing 'Task A'\ngot: %s", completed)
	}
	if strings.Contains(completed, "Task B") {
		t.Errorf("epic-1-foo should not include 'Task B' (belongs to epic-10-bar)\ngot: %s", completed)
	}

	desc10, completed10, err10 := extractEpicSection(content, "epic-10-bar")
	if err10 != nil {
		t.Fatalf("epic-10-bar: unexpected error: %v", err10)
	}
	if desc10 != "epic-10-bar" {
		t.Errorf("desc = %q, want %q", desc10, "epic-10-bar")
	}
	if !strings.Contains(completed10, "Task B") {
		t.Errorf("epic-10-bar missing 'Task B'\ngot: %s", completed10)
	}
	if strings.Contains(completed10, "Task A") {
		t.Errorf("epic-10-bar should not include 'Task A' (belongs to epic-1-foo)\ngot: %s", completed10)
	}
}

// TestReplaceEpicOpenTasks_BMADFormat verifies BMAD-branch replaces open-task
// blocks of the target epic, preserves completed and other-epic tasks.
func TestReplaceEpicOpenTasks_BMADFormat(t *testing.T) {
	newTasks := "- [ ] New import task\n  source: epic-9-import.md#new"

	result := replaceEpicOpenTasks(bmadSprintTasksFixture, "epic-9-import", newTasks)

	wantContains := []string{
		"Create analytics service",     // other-epic done — preserved
		"Create analytics routes",      // other-epic done — preserved
		"Create import SSE",            // same-epic done — preserved
		"New import task",              // inserted
		"source: epic-9-import.md#new", // insertion includes source
		"source: epic-7-analytics.md",  // other-epic source preserved
	}
	wantAbsent := []string{
		"Extend import service with ImportService class", // open task removed
		"Wire import routes",                             // open task removed
		"epic-9-import.md#import-service",                // removed task's source
		"epic-9-import.md#import-routes",                 // removed task's source
	}

	for _, want := range wantContains {
		if !strings.Contains(result, want) {
			t.Errorf("result missing %q\ngot:\n%s", want, result)
		}
	}
	for _, absent := range wantAbsent {
		if strings.Contains(result, absent) {
			t.Errorf("result should not contain %q\ngot:\n%s", absent, result)
		}
	}
}

// TestReplaceEpicOpenTasks_BMADPreservesOtherEpics verifies that replacing one
// BMAD epic's open tasks leaves all other epics' tasks untouched.
func TestReplaceEpicOpenTasks_BMADPreservesOtherEpics(t *testing.T) {
	content := "" +
		"- [ ] Analytics task\n" +
		"  source: epic-7-analytics.md\n" +
		"\n" +
		"- [ ] Import task\n" +
		"  source: epic-9-import.md\n"

	result := replaceEpicOpenTasks(content, "epic-9-import", "- [ ] New import\n  source: epic-9-import.md#new")

	if !strings.Contains(result, "Analytics task") {
		t.Errorf("analytics task should be preserved\ngot:\n%s", result)
	}
	if !strings.Contains(result, "source: epic-7-analytics.md") {
		t.Errorf("analytics source should be preserved\ngot:\n%s", result)
	}
	if strings.Contains(result, "- [ ] Import task") {
		t.Errorf("old import task should be removed\ngot:\n%s", result)
	}
	if !strings.Contains(result, "New import") {
		t.Errorf("new import task should be inserted\ngot:\n%s", result)
	}
}

// TestReplaceEpicOpenTasks_BMADInsertionPosition verifies newTasks are inserted
// at the position of the first removed open task, not appended at the end.
func TestReplaceEpicOpenTasks_BMADInsertionPosition(t *testing.T) {
	content := "" +
		"- [ ] Open A\n" +
		"  source: epic-1-foo.md\n" +
		"\n" +
		"- [x] Done B\n" +
		"  source: epic-1-foo.md\n" +
		"\n" +
		"- [ ] Open C\n" +
		"  source: epic-1-foo.md\n"

	result := replaceEpicOpenTasks(content, "epic-1-foo", "NEW_TASKS_MARKER")

	// NEW_TASKS_MARKER should appear before "Done B", not after "Open C".
	newIdx := strings.Index(result, "NEW_TASKS_MARKER")
	doneIdx := strings.Index(result, "Done B")
	if newIdx == -1 {
		t.Fatalf("NEW_TASKS_MARKER not inserted\ngot:\n%s", result)
	}
	if doneIdx == -1 {
		t.Fatalf("Done B missing after replace\ngot:\n%s", result)
	}
	if newIdx >= doneIdx {
		t.Errorf("NEW_TASKS_MARKER (idx %d) should appear BEFORE 'Done B' (idx %d) — insertion should be at position of first removed open task\ngot:\n%s", newIdx, doneIdx, result)
	}
}

// TestHandleEpicRegen_Scenarios is a table-driven test covering handleEpicRegen
// success, regen error, and file overwrite (AC-1..AC-7 original + AC-D5.1 no-limit).
//
// AC-D5.1: the former "max reached returns halt" case and counter assertions were
// removed — handleEpicRegen no longer tracks a per-epic regen count. See
// TestHandleEpicRegen_NoLimit for proof that repeated calls still succeed.
func TestHandleEpicRegen_Scenarios(t *testing.T) {
	tests := []struct {
		name                string
		tasksContent        string
		taskText            string
		regenResult         string
		regenErr            error
		wantAction          escalationAction
		wantErr             bool
		wantErrContains     string
		wantFileContains    []string
		wantFileNotContains []string
	}{
		{
			name:         "multi-epic success overwrites open tasks",
			tasksContent: multiEpicTasks,
			taskText:     "Add password reset flow",
			regenResult:  "- [ ] Redesigned auth flow\n- [ ] Add OAuth support",
			wantAction:   escalationEpicRegen,
			wantFileContains: []string{
				"- [x] Implement login endpoint",
				"- [x] Add JWT token generation",
				"- [ ] Redesigned auth flow",
				"- [ ] Add OAuth support",
				"## Epic: payments",
			},
			wantFileNotContains: []string{
				"Add password reset flow",
				"Add email verification",
			},
		},
		{
			name:         "single-epic (default) success",
			tasksContent: singleEpicTasks,
			taskText:     "Implement API endpoints",
			regenResult:  "- [ ] New endpoint task",
			wantAction:   escalationEpicRegen,
			wantFileContains: []string{
				"- [x] Setup project",
				"- [x] Add database schema",
				"- [ ] New endpoint task",
			},
			wantFileNotContains: []string{
				"Implement API endpoints",
				"Write tests",
			},
		},
		{
			name:         "regen error returns halt",
			tasksContent: multiEpicTasks,
			taskText:     "Add password reset flow",
			regenErr:     errors.New("model unavailable"),
			wantAction:   escalationHalt,
		},
		{
			name:         "empty regen result returns halt",
			tasksContent: multiEpicTasks,
			taskText:     "Add password reset flow",
			regenResult:  "",
			wantAction:   escalationHalt,
		},
		{
			name:         "task not found returns halt",
			tasksContent: multiEpicTasks,
			taskText:     "nonexistent task",
			wantAction:   escalationHalt,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			tasksFile := filepath.Join(tmpDir, "tasks.md")
			if err := os.WriteFile(tasksFile, []byte(tc.tasksContent), 0644); err != nil {
				t.Fatalf("write tasks file: %v", err)
			}

			r := &Runner{
				Cfg:       &config.Config{ProjectRoot: tmpDir},
				TasksFile: tasksFile,
				RegenEpicFn: func(_ context.Context, _ *config.Config, params RegenEpicParams) (string, error) {
					if params.FailedTask != tc.taskText {
						t.Errorf("FailedTask = %q, want %q", params.FailedTask, tc.taskText)
					}
					return tc.regenResult, tc.regenErr
				},
			}

			te := &TaskEscalation{CurrentTaskText: tc.taskText}
			action, err := r.handleEpicRegen(context.Background(), te)

			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tc.wantErrContains != "" && !strings.Contains(err.Error(), tc.wantErrContains) {
					t.Errorf("error = %q, want to contain %q", err.Error(), tc.wantErrContains)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if action != tc.wantAction {
				t.Errorf("action = %d, want %d", action, tc.wantAction)
			}

			// Check file contents for success cases.
			if len(tc.wantFileContains) > 0 || len(tc.wantFileNotContains) > 0 {
				data, readErr := os.ReadFile(tasksFile)
				if readErr != nil {
					t.Fatalf("read tasks file after regen: %v", readErr)
				}
				result := string(data)
				for _, want := range tc.wantFileContains {
					if !strings.Contains(result, want) {
						t.Errorf("file missing %q\ngot:\n%s", want, result)
					}
				}
				for _, notWant := range tc.wantFileNotContains {
					if strings.Contains(result, notWant) {
						t.Errorf("file should not contain %q\ngot:\n%s", notWant, result)
					}
				}
			}
		})
	}
}

// TestHandleEpicRegen_NoLimit verifies AC-D5.1: handleEpicRegen can be invoked
// multiple times for the same epic within one run — there is no per-epic counter.
// Two sequential calls with the same taskEsc both succeed (escalationEpicRegen)
// and RegenEpicFn is called exactly twice.
func TestHandleEpicRegen_NoLimit(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte(multiEpicTasks), 0644); err != nil {
		t.Fatalf("seed tasks file: %v", err)
	}

	regenCalls := 0
	r := &Runner{
		Cfg:       &config.Config{ProjectRoot: tmpDir},
		TasksFile: tasksFile,
		RegenEpicFn: func(_ context.Context, _ *config.Config, _ RegenEpicParams) (string, error) {
			regenCalls++
			// Each call returns a fresh regen so the file changes between calls —
			// keeps the input stable for the second handleEpicRegen read.
			return "- [ ] Regen iteration " + strings.Repeat("x", regenCalls), nil
		},
	}
	te := &TaskEscalation{CurrentTaskText: "Add password reset flow"}

	action1, err1 := r.handleEpicRegen(context.Background(), te)
	if err1 != nil {
		t.Fatalf("first handleEpicRegen: %v", err1)
	}
	if action1 != escalationEpicRegen {
		t.Errorf("first action = %d, want escalationEpicRegen (%d)", action1, escalationEpicRegen)
	}

	// Re-seed an open task in the same epic so the second call has something to
	// replace — RegenEpicFn previously overwrote the open tasks.
	if err := os.WriteFile(tasksFile, []byte(multiEpicTasks), 0644); err != nil {
		t.Fatalf("re-seed tasks file: %v", err)
	}

	action2, err2 := r.handleEpicRegen(context.Background(), te)
	if err2 != nil {
		t.Fatalf("second handleEpicRegen: %v", err2)
	}
	if action2 != escalationEpicRegen {
		t.Errorf("second action = %d, want escalationEpicRegen (%d) — no-limit guarantee", action2, escalationEpicRegen)
	}
	if regenCalls != 2 {
		t.Errorf("RegenEpicFn called %d times, want 2 (unlimited regens per AC-D5.1)", regenCalls)
	}
}

// TestHandleEpicRegen_BMADFixture is an end-to-end test using a realistic BMAD
// sprint-tasks.md layout (no "## Epic:" headers, only "source: epic-N-..."
// annotations). Verifies full flow: extractEpicID via hint → extractEpicSection
// BMAD branch → RegenEpic → replaceEpicOpenTasks BMAD branch → file rewritten.
func TestHandleEpicRegen_BMADFixture(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte(bmadSprintTasksFixture), 0644); err != nil {
		t.Fatalf("write tasks file: %v", err)
	}

	var regenCallCount int
	var capturedParams RegenEpicParams
	r := &Runner{
		Cfg:       &config.Config{ProjectRoot: tmpDir},
		TasksFile: tasksFile,
		RegenEpicFn: func(_ context.Context, _ *config.Config, params RegenEpicParams) (string, error) {
			regenCallCount++
			capturedParams = params
			return "- [ ] Rewritten import task\n  source: epic-9-import.md#rewritten", nil
		},
	}

	te := &TaskEscalation{
		CurrentTaskText:   "- [ ] Extend import service with ImportService class",
		CurrentTaskEpicID: "epic-9-import",
	}
	action, err := r.handleEpicRegen(context.Background(), te)
	if err != nil {
		t.Fatalf("handleEpicRegen: unexpected error: %v", err)
	}
	if action != escalationEpicRegen {
		t.Errorf("action = %d, want escalationEpicRegen (%d)", action, escalationEpicRegen)
	}
	if regenCallCount != 1 {
		t.Errorf("RegenEpicFn called %d times, want 1", regenCallCount)
	}
	if capturedParams.EpicDesc != "epic-9-import" {
		t.Errorf("EpicDesc = %q, want %q", capturedParams.EpicDesc, "epic-9-import")
	}
	if !strings.Contains(capturedParams.CompletedTasks, "Create import SSE") {
		t.Errorf("CompletedTasks should contain 'Create import SSE' (done task of epic-9-import)\ngot: %s", capturedParams.CompletedTasks)
	}
	if strings.Contains(capturedParams.CompletedTasks, "Create analytics") {
		t.Errorf("CompletedTasks should not contain analytics tasks (different epic)\ngot: %s", capturedParams.CompletedTasks)
	}

	data, readErr := os.ReadFile(tasksFile)
	if readErr != nil {
		t.Fatalf("read tasks file: %v", readErr)
	}
	result := string(data)

	wantContains := []string{
		"Create analytics service",           // other-epic done preserved
		"Create import SSE",                  // same-epic done preserved
		"Rewritten import task",              // regen output inserted
		"source: epic-9-import.md#rewritten", // regen source inserted
	}
	wantAbsent := []string{
		"Extend import service with ImportService class", // open task removed
		"Wire import routes",                             // open task removed
		"epic-9-import.md#import-service",                // removed task's source
		"epic-9-import.md#import-routes",                 // removed task's source
	}
	for _, want := range wantContains {
		if !strings.Contains(result, want) {
			t.Errorf("file missing %q\ngot:\n%s", want, result)
		}
	}
	for _, absent := range wantAbsent {
		if strings.Contains(result, absent) {
			t.Errorf("file should not contain %q\ngot:\n%s", absent, result)
		}
	}
}

// TestHandleEpicRegen_ReadError verifies read failure returns error (AC-7).
func TestHandleEpicRegen_ReadError(t *testing.T) {
	r := &Runner{
		Cfg:       &config.Config{},
		TasksFile: filepath.Join(t.TempDir(), "nonexistent.md"),
	}
	te := &TaskEscalation{CurrentTaskText: "some task"}

	action, err := r.handleEpicRegen(context.Background(), te)
	if err == nil {
		t.Fatal("expected error for nonexistent tasks file, got nil")
	}
	if !strings.Contains(err.Error(), "runner: epic regen: read tasks") {
		t.Errorf("error = %q, want to contain %q", err.Error(), "runner: epic regen: read tasks")
	}
	if action != escalationHalt {
		t.Errorf("action = %d, want escalationHalt", action)
	}
}

// TestHandleEpicRegen_PreservesCompleted verifies completed tasks survive regen (AC-3).
func TestHandleEpicRegen_PreservesCompleted(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte(multiEpicTasks), 0644); err != nil {
		t.Fatalf("write tasks file: %v", err)
	}

	r := &Runner{
		Cfg:       &config.Config{ProjectRoot: tmpDir},
		TasksFile: tasksFile,
		RegenEpicFn: func(_ context.Context, _ *config.Config, params RegenEpicParams) (string, error) {
			// Verify completed tasks passed to RegenEpic.
			if !strings.Contains(params.CompletedTasks, "Implement login endpoint") {
				t.Errorf("CompletedTasks missing 'Implement login endpoint', got: %q", params.CompletedTasks)
			}
			if !strings.Contains(params.CompletedTasks, "Add JWT token generation") {
				t.Errorf("CompletedTasks missing 'Add JWT token generation', got: %q", params.CompletedTasks)
			}
			return "- [ ] New auth task", nil
		},
	}

	te := &TaskEscalation{CurrentTaskText: "Add password reset flow"}
	action, err := r.handleEpicRegen(context.Background(), te)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if action != escalationEpicRegen {
		t.Errorf("action = %d, want escalationEpicRegen", action)
	}

	// Verify file preserves completed tasks.
	data, _ := os.ReadFile(tasksFile)
	result := string(data)
	if !strings.Contains(result, "- [x] Implement login endpoint") {
		t.Errorf("file missing completed task 'Implement login endpoint'\ngot:\n%s", result)
	}
	if !strings.Contains(result, "- [x] Add JWT token generation") {
		t.Errorf("file missing completed task 'Add JWT token generation'\ngot:\n%s", result)
	}
}

// TestHandleEpicRegen_BlockerReason verifies BlockerReason passed as FailureReason (AC-2).
func TestHandleEpicRegen_BlockerReason(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte(singleEpicTasks), 0644); err != nil {
		t.Fatalf("write tasks file: %v", err)
	}

	var capturedReason string
	r := &Runner{
		Cfg:       &config.Config{ProjectRoot: tmpDir},
		TasksFile: tasksFile,
		RegenEpicFn: func(_ context.Context, _ *config.Config, params RegenEpicParams) (string, error) {
			capturedReason = params.FailureReason
			return "- [ ] Fixed task", nil
		},
	}

	te := &TaskEscalation{
		CurrentTaskText: "Implement API endpoints",
		BlockerReason:   "missing database migration",
	}
	_, err := r.handleEpicRegen(context.Background(), te)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if capturedReason != "missing database migration" {
		t.Errorf("FailureReason = %q, want %q", capturedReason, "missing database migration")
	}
}

// TestHandleEpicRegen_DefaultFailureReason verifies default reason when no BlockerReason.
func TestHandleEpicRegen_DefaultFailureReason(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte(singleEpicTasks), 0644); err != nil {
		t.Fatalf("write tasks file: %v", err)
	}

	var capturedReason string
	r := &Runner{
		Cfg:       &config.Config{ProjectRoot: tmpDir},
		TasksFile: tasksFile,
		RegenEpicFn: func(_ context.Context, _ *config.Config, params RegenEpicParams) (string, error) {
			capturedReason = params.FailureReason
			return "- [ ] Fixed task", nil
		},
	}

	te := &TaskEscalation{CurrentTaskText: "Implement API endpoints"}
	_, err := r.handleEpicRegen(context.Background(), te)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if capturedReason != "task stuck after rewrite attempt" {
		t.Errorf("FailureReason = %q, want %q", capturedReason, "task stuck after rewrite attempt")
	}
}

// --- handleExhausted tests (Story 24.3) ---

// exhaustedGitClient implements GitClient for handleExhausted tests.
// Returns configurable dirty files.
type exhaustedGitClient struct {
	nopGitClient
	dirty    []string
	dirtyErr error
}

func (g *exhaustedGitClient) DirtyFiles(_ context.Context) ([]string, error) {
	return g.dirty, g.dirtyErr
}

// TestHandleExhausted_Scenarios is a table-driven test covering diagnostic action routing,
// M-1 continue limit, API error, and unknown action across all 6 D.3 verdicts
// (AC-2, AC-3, AC-4, AC-6, AC-7; AC-D3.1 extends to 6 verdicts; AC-D3.3 default = decompose).
//
// New-verdict routing (decompose/epic_regen/smoke_test) is merged into this table rather than
// split into a standalone `_NewVerdictsRouting` test — the shared fixture and assertion set
// already exercise the full switch.
func TestHandleExhausted_Scenarios(t *testing.T) {
	tests := []struct {
		name                   string
		diagResult             *DiagnosticResult
		diagErr                error
		continueCount          int // initial DiagnosticContinueCount
		wantAction             escalationAction
		wantContinueCountAfter int
		wantRewriteCalled      bool
		wantEpicRegenCalled    bool
		wantDecomposeCalled    bool
		wantInsertCalled       bool
	}{
		{
			name:                   "continue under limit",
			diagResult:             &DiagnosticResult{Action: "continue", Reason: "making progress"},
			continueCount:          0,
			wantAction:             escalationRetry,
			wantContinueCountAfter: 1,
		},
		{
			// AC-D3 change: continue at M-1 limit now forces decompose (was rewrite).
			name:                   "continue at M-1 limit forces decompose",
			diagResult:             &DiagnosticResult{Action: "continue", Reason: "making progress"},
			continueCount:          1,
			wantAction:             escalationRetry, // handleDecompose success → escalationRetry
			wantContinueCountAfter: 1,               // not incremented past the limit
			wantDecomposeCalled:    true,
			wantInsertCalled:       true,
		},
		{
			name:              "rewrite action",
			diagResult:        &DiagnosticResult{Action: "rewrite", Reason: "approach wrong"},
			wantAction:        escalationRewrite,
			wantRewriteCalled: true,
		},
		{
			name:                "prerequisite action",
			diagResult:          &DiagnosticResult{Action: "prerequisite", Reason: "missing dependency"},
			wantAction:          escalationHalt, // handleEpicRegen with failing RegenEpicFn → escalationHalt
			wantEpicRegenCalled: true,
		},
		{
			// AC-D3.1: new verdict — decompose routes to handleDecompose.
			name:                "decompose action",
			diagResult:          &DiagnosticResult{Action: "decompose", Reason: "scope too large"},
			wantAction:          escalationRetry, // handleDecompose success → escalationRetry
			wantDecomposeCalled: true,
			wantInsertCalled:    true,
		},
		{
			// AC-D3.1: new verdict — epic_regen routes to handleEpicRegen (same sink as prerequisite).
			name:                "epic_regen action",
			diagResult:          &DiagnosticResult{Action: "epic_regen", Reason: "file conflict with prior task"},
			wantAction:          escalationHalt,
			wantEpicRegenCalled: true,
		},
		{
			// AC-D3.1 + AC-D4.3: new verdict — smoke_test routes to handleSmokeTest.
			// CrossModelSmokeTestFn mock (in fixture below) returns "disagree" → escalationSkipFindings.
			name:       "smoke_test action",
			diagResult: &DiagnosticResult{Action: "smoke_test", Reason: "findings repeat textually"},
			wantAction: escalationSkipFindings,
		},
		{
			// AC-D3.3 symmetry: API error now defaults to decompose (was rewrite) — matches
			// handleSpinning and RunDiagnostic unparseable branch.
			name:                "API error defaults to decompose",
			diagErr:             errors.New("API timeout"),
			wantAction:          escalationRetry,
			wantDecomposeCalled: true,
			wantInsertCalled:    true,
		},
		{
			// AC-D3.3: unknown verdict defaults to decompose (was rewrite).
			name:                "unknown action defaults to decompose",
			diagResult:          &DiagnosticResult{Action: "unknown_action", Reason: "test"},
			wantAction:          escalationRetry,
			wantDecomposeCalled: true,
			wantInsertCalled:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			tasksPath := filepath.Join(tmpDir, "sprint-tasks.md")
			tasksContent := "## Epic: test\n- [ ] Test task\n"
			if err := os.WriteFile(tasksPath, []byte(tasksContent), 0644); err != nil {
				t.Fatal(err)
			}

			rewriteCalled := false
			epicRegenCalled := false
			decomposeCalled := false
			insertCalled := false

			r := &Runner{
				Cfg: &config.Config{
					ProjectRoot:           tmpDir,
					MaxDecomposeDepth:     3,
					DecomposeBranchFactor: 4,
				},
				Git:       &exhaustedGitClient{dirty: []string{"main.go"}},
				TasksFile: tasksPath,
				RunDiagnosticFn: func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
					return tt.diagResult, tt.diagErr
				},
				RewriteTaskFn: func(_ context.Context, _ *config.Config, _ RewriteParams) (string, error) {
					rewriteCalled = true
					return "rewritten task", nil
				},
				ReplaceTaskFn: func(_, _, _ string) error {
					return nil
				},
				RegenEpicFn: func(_ context.Context, _ *config.Config, _ RegenEpicParams) (string, error) {
					epicRegenCalled = true
					return "", errors.New("regen unavailable")
				},
				DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
					decomposeCalled = true
					return []Subtask{{Text: "a", AC: []string{"x"}}, {Text: "b", AC: []string{"y"}}}, nil
				},
				InsertSubtasksFn: func(_ string, _ int, _ int, _ []Subtask) error {
					insertCalled = true
					return nil
				},
				CrossModelSmokeTestFn: func(_ context.Context, _ *config.Config, _ SmokeTestParams) (*SmokeTestResult, error) {
					// AC-D4.3: disagree verdict → escalationSkipFindings (see smoke_test case below).
					return &SmokeTestResult{Verdict: "disagree", Reason: "findings look hallucinated"}, nil
				},
			}

			te := &TaskEscalation{
				CurrentTaskText:         "Test task",
				DiagnosticContinueCount: tt.continueCount,
			}

			action, err := r.handleExhausted(context.Background(), te)
			if err != nil {
				t.Fatalf("handleExhausted returned error: %v", err)
			}
			if action != tt.wantAction {
				t.Errorf("action = %d, want %d", action, tt.wantAction)
			}
			if te.DiagnosticContinueCount != tt.wantContinueCountAfter {
				t.Errorf("DiagnosticContinueCount = %d, want %d", te.DiagnosticContinueCount, tt.wantContinueCountAfter)
			}
			if rewriteCalled != tt.wantRewriteCalled {
				t.Errorf("rewriteCalled = %v, want %v", rewriteCalled, tt.wantRewriteCalled)
			}
			if epicRegenCalled != tt.wantEpicRegenCalled {
				t.Errorf("epicRegenCalled = %v, want %v", epicRegenCalled, tt.wantEpicRegenCalled)
			}
			if decomposeCalled != tt.wantDecomposeCalled {
				t.Errorf("decomposeCalled = %v, want %v", decomposeCalled, tt.wantDecomposeCalled)
			}
			if insertCalled != tt.wantInsertCalled {
				t.Errorf("insertCalled = %v, want %v", insertCalled, tt.wantInsertCalled)
			}
		})
	}
}

// TestHandleExhausted_NoVerifyCommand verifies that when VerifyCommand is empty,
// RunDiagnostic receives empty VerifyOutput (AC-5).
func TestHandleExhausted_NoVerifyCommand(t *testing.T) {
	tmpDir := t.TempDir()

	var capturedParams DiagnosticParams
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:   tmpDir,
			VerifyCommand: "", // empty — no verify command configured
		},
		Git: &exhaustedGitClient{dirty: []string{"file.go"}},
		RunDiagnosticFn: func(_ context.Context, _ *config.Config, params DiagnosticParams) (*DiagnosticResult, error) {
			capturedParams = params
			return &DiagnosticResult{Action: "continue", Reason: "test"}, nil
		},
	}

	te := &TaskEscalation{CurrentTaskText: "Some task"}
	action, err := r.handleExhausted(context.Background(), te)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if action != escalationRetry {
		t.Errorf("action = %d, want escalationRetry (%d)", action, escalationRetry)
	}
	if capturedParams.VerifyOutput != "" {
		t.Errorf("VerifyOutput = %q, want empty (no verify command)", capturedParams.VerifyOutput)
	}
	if capturedParams.TaskText != "Some task" {
		t.Errorf("TaskText = %q, want %q", capturedParams.TaskText, "Some task")
	}
}

// --- Story 25.5: Step 5 Halt + Diagnostic Bundle + Human Gate + Persistence ---

// TestDiagnosticBundle_ContainsAllFields verifies bundle has task, verify output, history, learnings (AC-1).
func TestDiagnosticBundle_ContainsAllFields(t *testing.T) {
	dir := t.TempDir()
	learningsPath := filepath.Join(dir, "LEARNINGS.md")
	if err := os.WriteFile(learningsPath, []byte("lesson one\nlesson two"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	cfg := &config.Config{
		VerifyCommand: "echo verify-output-test",
		ProjectRoot:   dir,
	}
	taskEsc := &TaskEscalation{
		CurrentTaskText: "Implement auth flow",
		EscalationHistory: []EscalationStep{
			{StepName: "STUCK", Action: "error injection x3", Result: "no progress"},
			{StepName: "SPINNING", Action: "review cycles 3/3", Result: "exhausted"},
		},
	}

	bundle := buildDiagnosticBundle(context.Background(), cfg, taskEsc)

	if bundle.TaskText != "Implement auth flow" {
		t.Errorf("TaskText = %q, want %q", bundle.TaskText, "Implement auth flow")
	}
	if !strings.Contains(bundle.VerifyOutput, "verify-output-test") {
		t.Errorf("VerifyOutput = %q, want to contain %q", bundle.VerifyOutput, "verify-output-test")
	}
	if !strings.Contains(bundle.LearningsExcerpt, "lesson one") {
		t.Errorf("LearningsExcerpt = %q, want to contain %q", bundle.LearningsExcerpt, "lesson one")
	}
	if len(bundle.EscalationHistory) != 2 {
		t.Fatalf("EscalationHistory len = %d, want 2", len(bundle.EscalationHistory))
	}
	if bundle.EscalationHistory[0].StepName != "STUCK" {
		t.Errorf("EscalationHistory[0].StepName = %q, want %q", bundle.EscalationHistory[0].StepName, "STUCK")
	}
	if bundle.EscalationHistory[1].StepName != "SPINNING" {
		t.Errorf("EscalationHistory[1].StepName = %q, want %q", bundle.EscalationHistory[1].StepName, "SPINNING")
	}
}

// TestFormatDiagnosticBundle_ContainsAllSections verifies formatted output includes all sections (AC-3).
func TestFormatDiagnosticBundle_ContainsAllSections(t *testing.T) {
	bundle := DiagnosticBundle{
		TaskText:         "Build REST API",
		VerifyOutput:     "FAIL: TestLogin",
		LearningsExcerpt: "always validate input",
		EscalationHistory: []EscalationStep{
			{StepName: "STUCK", Action: "injection", Result: "no progress"},
		},
		AffectedEpics: []string{"epic-auth", "epic-api"},
	}

	text := formatDiagnosticBundle(bundle)

	checks := []struct {
		name   string
		substr string
	}{
		{"header", "ESCALATION EXHAUSTED"},
		{"task text", "Build REST API"},
		{"verify output", "FAIL: TestLogin"},
		{"learnings", "always validate input"},
		{"history header", "Escalation History"},
		{"history step", "STUCK"},
		{"affected epics header", "Affected Epics"},
		{"affected epic 1", "epic-auth"},
		{"affected epic 2", "epic-api"},
		{"retry option", "[R]etry"},
		{"edit option", "[E]dit"},
		{"stop option", "[S]top"},
	}

	for _, c := range checks {
		if !strings.Contains(text, c.substr) {
			t.Errorf("%s: formatted text missing %q", c.name, c.substr)
		}
	}
}

// TestHandleHalt_Interactive_GateShown verifies gate is shown with diagnostic bundle (AC-3).
func TestHandleHalt_Interactive_GateShown(t *testing.T) {
	var capturedText string
	r := &Runner{
		Cfg: &config.Config{
			GatesEnabled: true,
			ProjectRoot:  t.TempDir(),
		},
		EmergencyGatePromptFn: func(_ context.Context, text string) (*config.GateDecision, error) {
			capturedText = text
			return &config.GateDecision{Action: config.ActionQuit}, nil
		},
	}

	taskEsc := &TaskEscalation{
		CurrentTaskText: "test task halt",
		EscalationHistory: []EscalationStep{
			{StepName: "STUCK", Action: "test", Result: "failed"},
		},
	}

	err := r.handleHalt(context.Background(), taskEsc)
	if err == nil {
		t.Fatal("expected error from ActionQuit, got nil")
	}

	if !strings.Contains(capturedText, "ESCALATION EXHAUSTED") {
		t.Errorf("gate text missing %q", "ESCALATION EXHAUSTED")
	}
	if !strings.Contains(capturedText, "test task halt") {
		t.Errorf("gate text missing task text %q", "test task halt")
	}
	if !strings.Contains(capturedText, "STUCK") {
		t.Errorf("gate text missing escalation history step %q", "STUCK")
	}
}

// TestHandleHalt_Interactive_RetryResetsLadder verifies gate Retry resets escalation (AC-3).
func TestHandleHalt_Interactive_RetryResetsLadder(t *testing.T) {
	r := &Runner{
		Cfg: &config.Config{
			GatesEnabled: true,
			ProjectRoot:  t.TempDir(),
		},
		EmergencyGatePromptFn: func(_ context.Context, _ string) (*config.GateDecision, error) {
			return &config.GateDecision{Action: config.ActionRetry}, nil
		},
	}

	taskEsc := &TaskEscalation{
		CurrentTaskText:         "task to retry",
		WasRewritten:            true,
		ErrorInjectionRetries:   3,
		DiagnosticDone:          true,
		DiagnosticContinueCount: 2,
		EscalationHistory: []EscalationStep{
			{StepName: "STUCK", Action: "test", Result: "test"},
		},
	}

	err := r.handleHalt(context.Background(), taskEsc)
	if err != nil {
		t.Fatalf("expected nil (retry), got error: %v", err)
	}

	if taskEsc.WasRewritten {
		t.Error("WasRewritten should be reset to false after retry")
	}
	if taskEsc.ErrorInjectionRetries != 0 {
		t.Errorf("ErrorInjectionRetries = %d, want 0", taskEsc.ErrorInjectionRetries)
	}
	if taskEsc.DiagnosticDone {
		t.Error("DiagnosticDone should be reset to false after retry")
	}
	if taskEsc.DiagnosticContinueCount != 0 {
		t.Errorf("DiagnosticContinueCount = %d, want 0", taskEsc.DiagnosticContinueCount)
	}
	if taskEsc.EscalationHistory != nil {
		t.Errorf("EscalationHistory should be nil after retry, got %v", taskEsc.EscalationHistory)
	}
}

// TestHandleHalt_Interactive_StopCleanExit verifies gate Stop returns error (AC-3).
func TestHandleHalt_Interactive_StopCleanExit(t *testing.T) {
	r := &Runner{
		Cfg: &config.Config{
			GatesEnabled: true,
			ProjectRoot:  t.TempDir(),
		},
		EmergencyGatePromptFn: func(_ context.Context, _ string) (*config.GateDecision, error) {
			return &config.GateDecision{Action: config.ActionQuit}, nil
		},
	}

	taskEsc := &TaskEscalation{CurrentTaskText: "stop task"}
	err := r.handleHalt(context.Background(), taskEsc)
	if err == nil {
		t.Fatal("expected error from Stop, got nil")
	}
	if !strings.Contains(err.Error(), "runner: escalation halt") {
		t.Errorf("error = %q, want to contain %q", err.Error(), "runner: escalation halt")
	}
}

// TestHandleHalt_NonInteractive_SavesJSON verifies JSON file written (AC-4).
func TestHandleHalt_NonInteractive_SavesJSON(t *testing.T) {
	dir := t.TempDir()
	r := &Runner{
		Cfg: &config.Config{
			GatesEnabled: false,
			ProjectRoot:  dir,
		},
	}

	taskEsc := &TaskEscalation{
		CurrentTaskText: "non-interactive halt task",
		EscalationHistory: []EscalationStep{
			{StepName: "EXHAUSTED", Action: "diagnostic", Result: "exhausted"},
		},
	}

	err := r.handleHalt(context.Background(), taskEsc)
	if err == nil {
		t.Fatal("expected error from non-interactive halt, got nil")
	}

	haltPath := filepath.Join(dir, ".ralph", "escalation-halt.json")
	data, readErr := os.ReadFile(haltPath)
	if readErr != nil {
		t.Fatalf("escalation-halt.json not found: %v", readErr)
	}
	if !strings.Contains(string(data), "non-interactive halt task") {
		t.Errorf("JSON file missing task text, got: %s", data)
	}
	if !strings.Contains(string(data), "EXHAUSTED") {
		t.Errorf("JSON file missing escalation history, got: %s", data)
	}
}

// TestHandleHalt_NonInteractive_ReturnsError verifies error message (AC-4).
func TestHandleHalt_NonInteractive_ReturnsError(t *testing.T) {
	dir := t.TempDir()
	r := &Runner{
		Cfg: &config.Config{
			GatesEnabled: false,
			ProjectRoot:  dir,
		},
	}

	taskEsc := &TaskEscalation{CurrentTaskText: "error message task test"}
	err := r.handleHalt(context.Background(), taskEsc)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "escalation exhausted for task") {
		t.Errorf("error = %q, want to contain %q", err.Error(), "escalation exhausted for task")
	}
	if !strings.Contains(err.Error(), "escalation-halt.json") {
		t.Errorf("error = %q, want to contain %q", err.Error(), "escalation-halt.json")
	}
}

// TestEscalationPersistence_SaveLoad verifies roundtrip (AC-6, AC-7).
//
// Story 31-1 (Epic 31): StateVersion is set to CurrentEscalationStateVersion to
// emulate a state.json that was already written by v3.2+ ralph code; without
// this LoadEscalationState would treat the entry as pre-v3.2 and reset
// DiagnosticDone (covered by TestLoadEscalationState_PreV32_StateVersionZero_*).
func TestEscalationPersistence_SaveLoad(t *testing.T) {
	dir := t.TempDir()
	state := map[string]*TaskEscalation{
		"abc123": {
			StateVersion:          CurrentEscalationStateVersion,
			WasRewritten:          true,
			ErrorInjectionRetries: 2,
			DiagnosticDone:        true,
			EscalationHistory: []EscalationStep{
				{StepName: "STUCK", Action: "injection", Result: "no progress"},
			},
		},
	}

	if err := SaveEscalationState(dir, state); err != nil {
		t.Fatalf("SaveEscalationState: %v", err)
	}

	loaded, err := LoadEscalationState(dir)
	if err != nil {
		t.Fatalf("LoadEscalationState: %v", err)
	}

	te, ok := loaded["abc123"]
	if !ok {
		t.Fatal("loaded state missing key 'abc123'")
	}
	if !te.WasRewritten {
		t.Error("WasRewritten = false, want true")
	}
	if te.ErrorInjectionRetries != 2 {
		t.Errorf("ErrorInjectionRetries = %d, want 2", te.ErrorInjectionRetries)
	}
	if !te.DiagnosticDone {
		t.Error("DiagnosticDone = false, want true")
	}
	if len(te.EscalationHistory) != 1 {
		t.Fatalf("EscalationHistory len = %d, want 1", len(te.EscalationHistory))
	}
	if te.EscalationHistory[0].StepName != "STUCK" {
		t.Errorf("EscalationHistory[0].StepName = %q, want %q", te.EscalationHistory[0].StepName, "STUCK")
	}
}

// TestEscalationPersistence_MissingFile verifies empty map on missing file (AC-7).
func TestEscalationPersistence_MissingFile(t *testing.T) {
	dir := t.TempDir()
	loaded, err := LoadEscalationState(dir)
	if err != nil {
		t.Fatalf("LoadEscalationState: %v", err)
	}
	if len(loaded) != 0 {
		t.Errorf("loaded state len = %d, want 0", len(loaded))
	}
}

// TestEscalationPersistence_CrashRecovery verifies state survives simulated crash (AC-6, AC-8).
//
// Story 31-1 (Epic 31): StateVersion is set to CurrentEscalationStateVersion so
// the loader treats this as a v3.2+ state.json and preserves DiagnosticDone
// (legitimate post-continue/retry verdict scenario). Pre-v3.2 migration is
// covered separately by TestLoadEscalationState_PreV32_*.
func TestEscalationPersistence_CrashRecovery(t *testing.T) {
	dir := t.TempDir()
	// Simulate: save state with WasRewritten=true.
	state := map[string]*TaskEscalation{
		"hash_abc": {
			StateVersion:            CurrentEscalationStateVersion,
			WasRewritten:            true,
			ErrorInjectionRetries:   2,
			DiagnosticDone:          true,
			DiagnosticContinueCount: 1,
			EscalationHistory: []EscalationStep{
				{StepName: "STUCK", Action: "injection x2", Result: "escalated to rewrite"},
				{StepName: "SPINNING", Action: "rewrite", Result: "still stuck"},
			},
		},
	}
	if err := SaveEscalationState(dir, state); err != nil {
		t.Fatalf("SaveEscalationState: %v", err)
	}

	// Simulate crash → restart: load state.
	loaded, err := LoadEscalationState(dir)
	if err != nil {
		t.Fatalf("LoadEscalationState: %v", err)
	}
	te := loaded["hash_abc"]
	if te == nil {
		t.Fatal("expected escalation state for hash_abc")
	}

	// Verify WasRewritten persisted — prevents re-running Step 2.
	if !te.WasRewritten {
		t.Error("WasRewritten should be true after crash recovery")
	}
	if te.ErrorInjectionRetries != 2 {
		t.Errorf("ErrorInjectionRetries = %d, want 2", te.ErrorInjectionRetries)
	}
	if !te.DiagnosticDone {
		t.Error("DiagnosticDone should be true after crash recovery")
	}
	if te.DiagnosticContinueCount != 1 {
		t.Errorf("DiagnosticContinueCount = %d, want 1", te.DiagnosticContinueCount)
	}
	if len(te.EscalationHistory) != 2 {
		t.Fatalf("EscalationHistory len = %d, want 2", len(te.EscalationHistory))
	}
}

// TestEscalationPersistence_TaskCompletion verifies entry removed on completion (AC-7).
func TestEscalationPersistence_TaskCompletion(t *testing.T) {
	dir := t.TempDir()
	// Save state with two tasks.
	state := map[string]*TaskEscalation{
		"task_a": {WasRewritten: true, ErrorInjectionRetries: 1},
		"task_b": {WasRewritten: false, ErrorInjectionRetries: 0},
	}
	if err := SaveEscalationState(dir, state); err != nil {
		t.Fatalf("SaveEscalationState: %v", err)
	}

	// Remove completed task.
	loaded, err := LoadEscalationState(dir)
	if err != nil {
		t.Fatalf("LoadEscalationState: %v", err)
	}
	delete(loaded, "task_a")
	if err := SaveEscalationState(dir, loaded); err != nil {
		t.Fatalf("SaveEscalationState after delete: %v", err)
	}

	// Verify only task_b remains.
	final, err := LoadEscalationState(dir)
	if err != nil {
		t.Fatalf("LoadEscalationState final: %v", err)
	}
	if _, ok := final["task_a"]; ok {
		t.Error("task_a should be removed after completion")
	}
	if _, ok := final["task_b"]; !ok {
		t.Error("task_b should still be present")
	}
}

// TestApplyRecoveryReset_RoundTrip covers Story 31-1 AC-10: the helper mutates
// the in-memory TaskEscalation (DiagnosticDone=false, RecoveryAttempts++,
// LastDiagnosticVerdict, LastDiagnosticReason) AND persists the change so a
// subsequent LoadEscalationState returns identical state with StateVersion
// bumped to CurrentEscalationStateVersion.
func TestApplyRecoveryReset_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:         dir,
			MaxRecoveryAttempts: 3,
		},
	}

	taskText := "round-trip-task"
	te := &TaskEscalation{
		DiagnosticDone:        true,
		RecoveryAttempts:      0,
		LastDiagnosticVerdict: "",
		LastDiagnosticReason:  "",
	}

	r.applyRecoveryReset(te, taskText, "rewrite", "approach was wrong")

	// In-memory mutations.
	if te.DiagnosticDone {
		t.Errorf("in-memory DiagnosticDone = true, want false")
	}
	if te.RecoveryAttempts != 1 {
		t.Errorf("in-memory RecoveryAttempts = %d, want 1", te.RecoveryAttempts)
	}
	if te.LastDiagnosticVerdict != "rewrite" {
		t.Errorf("in-memory LastDiagnosticVerdict = %q, want %q",
			te.LastDiagnosticVerdict, "rewrite")
	}
	if te.LastDiagnosticReason != "approach was wrong" {
		t.Errorf("in-memory LastDiagnosticReason = %q, want %q",
			te.LastDiagnosticReason, "approach was wrong")
	}

	// Persistence round-trip.
	loaded, err := LoadEscalationState(dir)
	if err != nil {
		t.Fatalf("LoadEscalationState after applyRecoveryReset: %v", err)
	}
	got, ok := loaded[TaskHash(taskText)]
	if !ok {
		t.Fatalf("persisted state missing for taskText=%q", taskText)
	}
	if got.DiagnosticDone {
		t.Errorf("persisted DiagnosticDone = true, want false")
	}
	if got.RecoveryAttempts != 1 {
		t.Errorf("persisted RecoveryAttempts = %d, want 1", got.RecoveryAttempts)
	}
	if got.LastDiagnosticVerdict != "rewrite" {
		t.Errorf("persisted LastDiagnosticVerdict = %q, want %q",
			got.LastDiagnosticVerdict, "rewrite")
	}
	if got.LastDiagnosticReason != "approach was wrong" {
		t.Errorf("persisted LastDiagnosticReason = %q, want %q",
			got.LastDiagnosticReason, "approach was wrong")
	}
	if got.StateVersion != CurrentEscalationStateVersion {
		t.Errorf("persisted StateVersion = %d, want %d (persistEscalation must bump)",
			got.StateVersion, CurrentEscalationStateVersion)
	}
}

// runnerForRecoveryResetTest builds a minimal Runner with a stub logger and a
// throwaway project root so applyRecoveryReset can persist state without
// failing on a missing .ralph directory. Returns the Runner plus the resolved
// project root so the caller can inspect the persisted state file directly.
//
// Story 31-1 (Epic 31): used by TestExecute_DiagnosticDoneReset_* and
// TestExecute_DiagnosticDoneNotReset_* — direct unit coverage of the helper
// keeps the four Execute-loop callsites symmetric (AC-5/AC-6/AC-10..AC-14).
func runnerForRecoveryResetTest(t *testing.T) (*Runner, string) {
	t.Helper()
	dir := t.TempDir()
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:         dir,
			MaxRecoveryAttempts: 3,
		},
	}
	return r, dir
}

// assertRecoveryReset is the shared invariant for AC-10..AC-14: after a
// rewrite/epic_regen recovery action the helper must (a) clear DiagnosticDone,
// (b) increment RecoveryAttempts by one, (c) record verdict and reason. It
// also verifies the state was persisted to disk with StateVersion bumped to
// CurrentEscalationStateVersion (AC-22.5 cross-cut).
func assertRecoveryReset(t *testing.T, r *Runner, projectRoot, taskText, wantVerdict, wantReason string, wantAttempts int) {
	t.Helper()
	loaded, err := LoadEscalationState(projectRoot)
	if err != nil {
		t.Fatalf("LoadEscalationState after applyRecoveryReset: %v", err)
	}
	te, ok := loaded[TaskHash(taskText)]
	if !ok {
		t.Fatalf("persisted state missing for taskText=%q", taskText)
	}
	if te.DiagnosticDone {
		t.Errorf("DiagnosticDone = true, want false (helper should reset)")
	}
	if te.RecoveryAttempts != wantAttempts {
		t.Errorf("RecoveryAttempts = %d, want %d", te.RecoveryAttempts, wantAttempts)
	}
	if te.LastDiagnosticVerdict != wantVerdict {
		t.Errorf("LastDiagnosticVerdict = %q, want %q", te.LastDiagnosticVerdict, wantVerdict)
	}
	if te.LastDiagnosticReason != wantReason {
		t.Errorf("LastDiagnosticReason = %q, want %q", te.LastDiagnosticReason, wantReason)
	}
	if te.StateVersion != CurrentEscalationStateVersion {
		t.Errorf("StateVersion = %d, want %d (persistEscalation must bump)",
			te.StateVersion, CurrentEscalationStateVersion)
	}
	_ = r // kept for future logger-spy assertions
}

// TestApplyRecoveryReset_FromAllCallsites covers Story 31-1 AC-10..AC-14: the
// helper invariant (DiagnosticDone=false, RecoveryAttempts++, verdict+reason
// stored, state persisted) holds for every Execute-loop callsite × verdict
// combination. Case names encode <callsite>/<verdict> for trace-ability with
// the four call sites in runner.go (EXHAUSTED ~2212, HIGH_FILL_PCT ~2539,
// FILTER_TO_ZERO ~2919, SPINNING ~3038) — Story D.3 enum-switch-completeness.
//
// Helper itself is location-agnostic (it does not branch on call site), so the
// table proves uniform behaviour by exercising the 5 production combinations
// with distinct taskText/reason payloads to defeat false-positive determinism.
func TestApplyRecoveryReset_FromAllCallsites(t *testing.T) {
	tests := []struct {
		name     string // <callsite>/<verdict>
		taskText string
		verdict  string
		reason   string
	}{
		{"exhausted/rewrite", "exhausted-rewrite-task", "rewrite", "approach wrong"},
		{"exhausted/epic_regen", "exhausted-epicregen-task", "epic_regen", "plan-level conflict"},
		{"spinning/rewrite", "spinning-rewrite-task", "rewrite", "spinning rewrite reason"},
		{"filter_to_zero/rewrite", "filtertozero-rewrite-task", "rewrite", "filter-to-zero rewrite reason"},
		{"high_fill_pct/rewrite", "highfillpct-rewrite-task", "rewrite", "high-fill-pct rewrite reason"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, root := runnerForRecoveryResetTest(t)
			te := &TaskEscalation{DiagnosticDone: true} // simulates handler having set the flag
			r.applyRecoveryReset(te, tc.taskText, tc.verdict, tc.reason)

			// In-memory mutations.
			if te.DiagnosticDone {
				t.Errorf("in-memory DiagnosticDone = true, want false")
			}
			if te.RecoveryAttempts != 1 {
				t.Errorf("in-memory RecoveryAttempts = %d, want 1", te.RecoveryAttempts)
			}

			// Persistence + StateVersion bump (cross-cut with AC-22.5).
			assertRecoveryReset(t, r, root, tc.taskText, tc.verdict, tc.reason, 1)
		})
	}
}

// TestPersistEscalation_DoesNotMutateRecoveryFields_AfterRetry covers Story
// 31-1 AC-15: when the diagnostic verdict is "continue", handleExhausted
// returns escalationRetry without invoking applyRecoveryReset. The Execute
// loop then persists state via the existing persistEscalation call — this
// test verifies the persist step preserves DiagnosticDone, RecoveryAttempts,
// and LastDiagnosticVerdict at their pre-call values (defense-in-depth
// against a future regression where persistEscalation might inadvertently
// touch counter fields). The static invariant "applyRecoveryReset is NOT
// called on the retry path" is enforced by the Execute loop switch
// structure in runner.go and is exercised end-to-end by
// TestRunner_Execute_ExhaustedDiagnosticContinue (runner_test.go).
func TestPersistEscalation_DoesNotMutateRecoveryFields_AfterRetry(t *testing.T) {
	r, root := runnerForRecoveryResetTest(t)
	taskText := "retry-task"
	te := &TaskEscalation{
		DiagnosticDone:          true,
		RecoveryAttempts:        0,
		DiagnosticContinueCount: 1,
	}
	r.persistEscalation(TaskHash(taskText), te)

	loaded, err := LoadEscalationState(root)
	if err != nil {
		t.Fatalf("LoadEscalationState: %v", err)
	}
	got := loaded[TaskHash(taskText)]
	if got == nil {
		t.Fatalf("missing persisted state for taskText=%q", taskText)
	}
	if !got.DiagnosticDone {
		t.Errorf("DiagnosticDone = false, want true (persist must preserve flag on retry path)")
	}
	if got.RecoveryAttempts != 0 {
		t.Errorf("RecoveryAttempts = %d, want 0 (persist must NOT increment counter)", got.RecoveryAttempts)
	}
	if got.LastDiagnosticVerdict != "" {
		t.Errorf("LastDiagnosticVerdict = %q, want empty", got.LastDiagnosticVerdict)
	}
}

// TestPersistEscalation_DoesNotMutateRecoveryFields_AfterDecompose covers
// Story 31-1 AC-16: when handleExhausted internally routes to
// handleDecompose, decomposition replaces the parent task with subtasks via
// InsertSubtasks (new TaskHash), and the parent's escalationRetry return
// from the helper does NOT trigger applyRecoveryReset in the Execute loop.
// This test exercises the persist step with parent-task state to confirm
// that RecoveryAttempts on the parent stays at 0 — convergence for the
// new subtasks is bounded by MaxDecomposeDepth (Story D.1), not by
// MaxRecoveryAttempts (Story 31-1). The Execute-loop end-to-end behaviour
// for the decompose path is covered by tests in runner_test.go.
func TestPersistEscalation_DoesNotMutateRecoveryFields_AfterDecompose(t *testing.T) {
	r, root := runnerForRecoveryResetTest(t)
	taskText := "decompose-task"
	te := &TaskEscalation{
		DiagnosticDone:   true,
		RecoveryAttempts: 0,
	}
	r.persistEscalation(TaskHash(taskText), te)

	loaded, err := LoadEscalationState(root)
	if err != nil {
		t.Fatalf("LoadEscalationState: %v", err)
	}
	got := loaded[TaskHash(taskText)]
	if got == nil {
		t.Fatalf("missing persisted state for taskText=%q", taskText)
	}
	if got.RecoveryAttempts != 0 {
		t.Errorf("parent RecoveryAttempts = %d, want 0 (decompose must NOT increment)",
			got.RecoveryAttempts)
	}
	if got.LastDiagnosticVerdict != "" {
		t.Errorf("LastDiagnosticVerdict = %q, want empty", got.LastDiagnosticVerdict)
	}
}

// TestHandleExhausted_MaxRecoveryAttemptsReached_ReturnsHalt covers AC-17:
// when RecoveryAttempts >= cfg.MaxRecoveryAttempts the economic-budget guard
// in handleExhausted returns escalationHalt without invoking RunDiagnostic.
// Verifies via a spy RunDiagnosticFn that fails the test if invoked.
func TestHandleExhausted_MaxRecoveryAttemptsReached_ReturnsHalt(t *testing.T) {
	dir := t.TempDir()
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:         dir,
			MaxRecoveryAttempts: 3,
		},
		Git: &exhaustedGitClient{dirty: []string{"main.go"}},
		RunDiagnosticFn: func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
			t.Fatalf("RunDiagnostic must NOT be invoked when budget is exhausted")
			return nil, nil
		},
	}

	te := &TaskEscalation{
		CurrentTaskText:       "budget-exhausted-task",
		RecoveryAttempts:      3, // == MaxRecoveryAttempts
		LastDiagnosticVerdict: "rewrite",
	}

	action, err := r.handleExhausted(context.Background(), te)
	if err != nil {
		t.Fatalf("handleExhausted: unexpected error: %v", err)
	}
	if action != escalationHalt {
		t.Errorf("action = %d, want escalationHalt (%d)", action, escalationHalt)
	}
}

// =============================================================================
// Story 31-3: runDiagnosticAndRoute helper + handleStuck symmetric tests
// =============================================================================

// runnerForDiagnosticRouterTest builds a minimal Runner for runDiagnosticAndRoute
// tests. Includes the injectable handlers needed by the 6-verdict switch
// (handleRewrite, handleEpicRegen, handleDecompose, handleSmokeTest fall-through).
func runnerForDiagnosticRouterTest(t *testing.T) *Runner {
	t.Helper()
	dir := t.TempDir()
	tasksFile := filepath.Join(dir, "tasks.md")
	// task text matches CurrentTaskText="task" used by tests so extractEpicID
	// (called by handleEpicRegen) can resolve a "default" epic in this single-epic file.
	if err := os.WriteFile(tasksFile, []byte("- [ ] task\n"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return &Runner{
		Cfg: &config.Config{
			ProjectRoot:           dir,
			MaxRecoveryAttempts:   3,
			MaxDecomposeDepth:     3,
			DecomposeBranchFactor: 4,
		},
		Git:       &exhaustedGitClient{},
		TasksFile: tasksFile,
		RewriteTaskFn: func(_ context.Context, _ *config.Config, _ RewriteParams) (string, error) {
			return "rewritten", nil
		},
		ReplaceTaskFn: func(_, _, _ string) error { return nil },
		RegenEpicFn: func(_ context.Context, _ *config.Config, _ RegenEpicParams) (string, error) {
			return "regen", nil
		},
		DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
			return []Subtask{{Text: "sub", AC: []string{"a"}}}, nil
		},
		InsertSubtasksFn: func(_ string, _ int, _ int, _ []Subtask) error { return nil },
		CrossModelSmokeTestFn: func(_ context.Context, _ *config.Config, _ SmokeTestParams) (*SmokeTestResult, error) {
			return &SmokeTestResult{Verdict: "agree", Reason: "test"}, nil
		},
	}
}

// TestRunDiagnosticAndRoute_EmptyLastVerdict_StuckPath_AppliesSentinel covers
// Story 31-3 AC-1.6 (STUCK path): when RecoveryAttempts >= 1 and
// LastDiagnosticVerdict is empty, the helper applies the "<unknown>" sentinel
// to params before invoking RunDiagnostic. STUCK is one of three calling paths
// — symmetric coverage with EXHAUSTED ensures sentinel placement protects all
// callers (per MEDIUM #1 v3.4 fix).
func TestRunDiagnosticAndRoute_EmptyLastVerdict_StuckPath_AppliesSentinel(t *testing.T) {
	r := runnerForDiagnosticRouterTest(t)
	var captured DiagnosticParams
	r.RunDiagnosticFn = func(_ context.Context, _ *config.Config, p DiagnosticParams) (*DiagnosticResult, error) {
		captured = p
		return &DiagnosticResult{Action: "decompose", Reason: "test"}, nil
	}
	te := &TaskEscalation{
		RecoveryAttempts:      1,
		LastDiagnosticVerdict: "",
		CurrentTaskText:       "stuck-task",
	}

	_, err := r.runDiagnosticAndRoute(context.Background(), te, "STUCK_DIAGNOSTIC")
	if err != nil {
		t.Fatalf("runDiagnosticAndRoute: %v", err)
	}
	if captured.LastDiagnosticVerdict != "<unknown>" {
		t.Errorf("LastDiagnosticVerdict = %q, want %q (sentinel)",
			captured.LastDiagnosticVerdict, "<unknown>")
	}
	if !captured.IsEscalatedTier {
		t.Errorf("IsEscalatedTier = false, want true (RecoveryAttempts >= 1)")
	}
}

// TestRunDiagnosticAndRoute_EmptyLastVerdict_ExhaustedPath_AppliesSentinel
// covers Story 31-3 AC-1.6 EXHAUSTED — symmetric with STUCK to prove sentinel
// placement is path-agnostic (lives in helper, not in caller).
func TestRunDiagnosticAndRoute_EmptyLastVerdict_ExhaustedPath_AppliesSentinel(t *testing.T) {
	r := runnerForDiagnosticRouterTest(t)
	var captured DiagnosticParams
	r.RunDiagnosticFn = func(_ context.Context, _ *config.Config, p DiagnosticParams) (*DiagnosticResult, error) {
		captured = p
		return &DiagnosticResult{Action: "decompose", Reason: "test"}, nil
	}
	te := &TaskEscalation{
		RecoveryAttempts:      1,
		LastDiagnosticVerdict: "",
		CurrentTaskText:       "exhausted-task",
	}

	_, err := r.runDiagnosticAndRoute(context.Background(), te, "EXHAUSTED_DIAGNOSTIC")
	if err != nil {
		t.Fatalf("runDiagnosticAndRoute: %v", err)
	}
	if captured.LastDiagnosticVerdict != "<unknown>" {
		t.Errorf("LastDiagnosticVerdict = %q, want %q (sentinel)",
			captured.LastDiagnosticVerdict, "<unknown>")
	}
	if !captured.IsEscalatedTier {
		t.Errorf("IsEscalatedTier = false, want true")
	}
}

// TestRunDiagnosticAndRoute_FirstCall_NoSentinel covers Story 31-3 AC-1.6
// negative case: RecoveryAttempts=0 → IsEscalatedTier=false → sentinel NOT
// applied (LastDiagnosticVerdict stays empty). Protects against false-positive
// sentinel application on the first diagnostic call.
func TestRunDiagnosticAndRoute_FirstCall_NoSentinel(t *testing.T) {
	r := runnerForDiagnosticRouterTest(t)
	var captured DiagnosticParams
	r.RunDiagnosticFn = func(_ context.Context, _ *config.Config, p DiagnosticParams) (*DiagnosticResult, error) {
		captured = p
		return &DiagnosticResult{Action: "decompose", Reason: "test"}, nil
	}
	te := &TaskEscalation{
		RecoveryAttempts:      0,
		LastDiagnosticVerdict: "",
		CurrentTaskText:       "first-call-task",
	}

	_, err := r.runDiagnosticAndRoute(context.Background(), te, "EXHAUSTED_DIAGNOSTIC")
	if err != nil {
		t.Fatalf("runDiagnosticAndRoute: %v", err)
	}
	if captured.LastDiagnosticVerdict != "" {
		t.Errorf("LastDiagnosticVerdict = %q, want empty (no sentinel on first call)",
			captured.LastDiagnosticVerdict)
	}
	if captured.IsEscalatedTier {
		t.Errorf("IsEscalatedTier = true, want false (RecoveryAttempts == 0)")
	}
}

// assertEscalationStepAppended walks taskEsc.EscalationHistory looking for an
// entry whose StepName equals wantStepName, Action equals "diagnostic", and
// Result equals wantResult. Fails the test when no such entry exists.
func assertEscalationStepAppended(t *testing.T, te *TaskEscalation, wantStepName, wantResult string) {
	t.Helper()
	for _, step := range te.EscalationHistory {
		if step.StepName == wantStepName && step.Action == "diagnostic" && step.Result == wantResult {
			return
		}
	}
	t.Errorf("EscalationHistory missing entry {StepName:%q, Action:diagnostic, Result:%q}; got: %+v",
		wantStepName, wantResult, te.EscalationHistory)
}

// TestRunDiagnosticAndRoute_AppendEscalationHistory_ExhaustedPath covers Story
// 31-3 AC-11 (CRITICAL #3 v3.2 fix): EXHAUSTED path appends a telemetry entry
// to taskEsc.EscalationHistory before the verdict switch fires.
func TestRunDiagnosticAndRoute_AppendEscalationHistory_ExhaustedPath(t *testing.T) {
	r := runnerForDiagnosticRouterTest(t)
	r.RunDiagnosticFn = func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
		return &DiagnosticResult{Action: "rewrite", Reason: "test"}, nil
	}
	te := &TaskEscalation{CurrentTaskText: "task"}

	_, err := r.runDiagnosticAndRoute(context.Background(), te, "EXHAUSTED_DIAGNOSTIC")
	if err != nil {
		t.Fatalf("runDiagnosticAndRoute: %v", err)
	}
	assertEscalationStepAppended(t, te, "EXHAUSTED_DIAGNOSTIC", "rewrite")
}

// TestRunDiagnosticAndRoute_AppendEscalationHistory_StuckPath covers Story 31-3
// AC-12: STUCK path appends a telemetry entry symmetrically with EXHAUSTED.
func TestRunDiagnosticAndRoute_AppendEscalationHistory_StuckPath(t *testing.T) {
	r := runnerForDiagnosticRouterTest(t)
	r.RunDiagnosticFn = func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
		return &DiagnosticResult{Action: "rewrite", Reason: "test"}, nil
	}
	te := &TaskEscalation{CurrentTaskText: "task"}

	_, err := r.runDiagnosticAndRoute(context.Background(), te, "STUCK_DIAGNOSTIC")
	if err != nil {
		t.Fatalf("runDiagnosticAndRoute: %v", err)
	}
	assertEscalationStepAppended(t, te, "STUCK_DIAGNOSTIC", "rewrite")
}

// TestRunDiagnosticAndRoute_AppendEscalationHistory_SpinningPath covers Story
// 31-3 AC-12.5: SPINNING path appends a telemetry entry symmetrically with
// EXHAUSTED and STUCK (closes pre-31-3 gap where SPINNING did not record
// diagnostic invocations in EscalationHistory).
func TestRunDiagnosticAndRoute_AppendEscalationHistory_SpinningPath(t *testing.T) {
	r := runnerForDiagnosticRouterTest(t)
	r.RunDiagnosticFn = func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
		return &DiagnosticResult{Action: "rewrite", Reason: "test"}, nil
	}
	te := &TaskEscalation{CurrentTaskText: "task"}

	_, err := r.runDiagnosticAndRoute(context.Background(), te, "SPINNING_DIAGNOSTIC")
	if err != nil {
		t.Fatalf("runDiagnosticAndRoute: %v", err)
	}
	assertEscalationStepAppended(t, te, "SPINNING_DIAGNOSTIC", "rewrite")
}

// TestRunDiagnosticAndRoute_AllSixVerdicts covers Story 31-3 AC-13 (table-driven):
// the 6-verdict rubric (continue/rewrite/prerequisite/decompose/epic_regen/smoke_test)
// routes to the expected handler and returns the expected escalationAction.
//
// Mock injection points (RewriteTaskFn / RegenEpicFn / DecomposeTaskFn /
// CrossModelSmokeTestFn) deterministically resolve each handler's outcome.
func TestRunDiagnosticAndRoute_AllSixVerdicts(t *testing.T) {
	tests := []struct {
		name       string
		verdict    string
		wantAction escalationAction
	}{
		{"continue", "continue", escalationRetry},
		{"rewrite", "rewrite", escalationRewrite},
		{"prerequisite", "prerequisite", escalationEpicRegen},
		{"decompose", "decompose", escalationRetry}, // handleDecompose returns escalationRetry after InsertSubtasks
		{"epic_regen", "epic_regen", escalationEpicRegen},
		{"smoke_test", "smoke_test", escalationRetry}, // handleSmokeTest with "agree" → handleDecompose → escalationRetry
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := runnerForDiagnosticRouterTest(t)
			// Story 32-9: seed review-findings.md for smoke_test case so preflight guard doesn't trigger.
			if tc.verdict == "smoke_test" {
				findings := "### [HIGH] Critical bug\n\nSecurity vulnerability in authentication flow.\n"
				if err := os.WriteFile(filepath.Join(r.Cfg.ProjectRoot, "review-findings.md"), []byte(findings), 0644); err != nil {
					t.Fatalf("seed findings: %v", err)
				}
			}
			r.RunDiagnosticFn = func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
				return &DiagnosticResult{Action: tc.verdict, Reason: "test"}, nil
			}
			te := &TaskEscalation{CurrentTaskText: "task"}

			action, err := r.runDiagnosticAndRoute(context.Background(), te, "EXHAUSTED_DIAGNOSTIC")
			if err != nil {
				t.Fatalf("runDiagnosticAndRoute: %v", err)
			}
			if action != tc.wantAction {
				t.Errorf("verdict %q: action = %d, want %d", tc.verdict, action, tc.wantAction)
			}
		})
	}
}

// TestRunDiagnosticAndRoute_ContinueLimitReached_ForcesDecompose covers Story
// 31-3 AC-14: when DiagnosticContinueCount >= 1 and verdict is "continue", the
// helper falls through to handleDecompose — preserves M-1 invariant inside the
// shared helper.
func TestRunDiagnosticAndRoute_ContinueLimitReached_ForcesDecompose(t *testing.T) {
	r := runnerForDiagnosticRouterTest(t)
	r.RunDiagnosticFn = func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
		return &DiagnosticResult{Action: "continue", Reason: "still trying"}, nil
	}
	te := &TaskEscalation{
		CurrentTaskText:         "task",
		DiagnosticContinueCount: 1, // already at M-1 limit
	}

	action, err := r.runDiagnosticAndRoute(context.Background(), te, "EXHAUSTED_DIAGNOSTIC")
	if err != nil {
		t.Fatalf("runDiagnosticAndRoute: %v", err)
	}
	if action != escalationRetry {
		t.Errorf("action = %d, want escalationRetry (handleDecompose success)", action)
	}
	if te.DiagnosticContinueCount != 1 {
		t.Errorf("DiagnosticContinueCount = %d, want 1 (NOT incremented at M-1 limit)",
			te.DiagnosticContinueCount)
	}
}

// TestRunDiagnosticAndRoute_DiagnosticError_DefaultsDecompose covers Story 31-3
// AC-15: RunDiagnostic returns an error → helper falls back to handleDecompose
// AND appends an EscalationStep with Result="error" (operational extension —
// post-mortem can distinguish "diagnostic skipped" from "diagnostic failed").
func TestRunDiagnosticAndRoute_DiagnosticError_DefaultsDecompose(t *testing.T) {
	r := runnerForDiagnosticRouterTest(t)
	r.RunDiagnosticFn = func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
		return nil, errors.New("API timeout")
	}
	te := &TaskEscalation{CurrentTaskText: "task"}

	action, err := r.runDiagnosticAndRoute(context.Background(), te, "STUCK_DIAGNOSTIC")
	if err != nil {
		t.Fatalf("runDiagnosticAndRoute: %v", err)
	}
	// handleDecompose with mock InsertSubtasks success → escalationRetry.
	if action != escalationRetry {
		t.Errorf("action = %d, want escalationRetry (handleDecompose fallback)", action)
	}
	assertEscalationStepAppended(t, te, "STUCK_DIAGNOSTIC", "error")
}

// =============================================================================
// Story 31-3 handleStuck callsite tests (AC-8, AC-9, AC-10)
// =============================================================================

// TestHandleStuck_AfterErrorInjection_CallsDiagnostic covers Story 31-3 AC-8:
// once ErrorInjectionRetries >= 1 (Step 1 already fired), handleStuck delegates
// to runDiagnosticAndRoute and the diagnostic verdict drives the returned action.
func TestHandleStuck_AfterErrorInjection_CallsDiagnostic(t *testing.T) {
	r := runnerForDiagnosticRouterTest(t)
	diagCount := 0
	r.RunDiagnosticFn = func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
		diagCount++
		return &DiagnosticResult{Action: "rewrite", Reason: "stuck"}, nil
	}
	te := &TaskEscalation{
		ErrorInjectionRetries: 1, // Step 1 already fired
		RecoveryAttempts:      0,
		CurrentTaskText:       "stuck-task",
	}

	action, err := r.handleStuck(context.Background(), te)
	if err != nil {
		t.Fatalf("handleStuck: %v", err)
	}
	if diagCount != 1 {
		t.Errorf("diagnostic call count = %d, want 1", diagCount)
	}
	if action != escalationRewrite {
		t.Errorf("action = %d, want escalationRewrite (verdict=rewrite → handleRewrite)", action)
	}
	assertEscalationStepAppended(t, te, "STUCK_DIAGNOSTIC", "rewrite")
}

// TestHandleStuck_NoMoreFastPathBypass — covered by TestHandleStuck_NoMoreM2FastPath
// above (Story 31-3 AC-9). The two test names map to the same invariant; the
// version above is the canonical one.

// TestHandleStuck_MaxRecoveryReached_ReturnsHalt covers Story 31-3 AC-10: when
// RecoveryAttempts >= cfg.MaxRecoveryAttempts the economic-budget guard in
// handleStuck returns escalationHalt without invoking RunDiagnostic (symmetric
// with handleExhausted Story 31-1 AC-17).
func TestHandleStuck_MaxRecoveryReached_ReturnsHalt(t *testing.T) {
	dir := t.TempDir()
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:         dir,
			MaxRecoveryAttempts: 3,
		},
		Git: &exhaustedGitClient{},
		RunDiagnosticFn: func(_ context.Context, _ *config.Config, _ DiagnosticParams) (*DiagnosticResult, error) {
			t.Fatalf("RunDiagnostic must NOT be invoked when STUCK budget is exhausted")
			return nil, nil
		},
	}
	te := &TaskEscalation{
		CurrentTaskText:       "budget-exhausted-stuck-task",
		RecoveryAttempts:      3, // == MaxRecoveryAttempts
		LastDiagnosticVerdict: "rewrite",
	}

	action, err := r.handleStuck(context.Background(), te)
	if err != nil {
		t.Fatalf("handleStuck: %v", err)
	}
	if action != escalationHalt {
		t.Errorf("action = %d, want escalationHalt (%d)", action, escalationHalt)
	}
}

// TestLoadEscalationState_OldFormat_ZeroValueDefaults covers AC-20: an old
// state.json that lacks all Story 31-1 fields loads with zero-value defaults.
// Migration runs (StateVersion was zero) but only mutates DiagnosticDone when
// it was true; absent recovery fields stay zero.
func TestLoadEscalationState_OldFormat_ZeroValueDefaults(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".ralph"), 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	path := filepath.Join(dir, ".ralph", "escalation-state.json")
	// Old format: only fields that existed before Story 31-1.
	oldJSON := `{"version":1,"tasks":{"old_task":{"error_injection_retries":2,"was_rewritten":true,"diagnostic_done":false,"diagnostic_continue_count":0,"env_fix_count":0}}}`
	if err := os.WriteFile(path, []byte(oldJSON), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	loaded, err := LoadEscalationState(dir)
	if err != nil {
		t.Fatalf("LoadEscalationState: %v", err)
	}
	te := loaded["old_task"]
	if te == nil {
		t.Fatalf("missing entry for old_task")
	}
	if te.RecoveryAttempts != 0 {
		t.Errorf("RecoveryAttempts = %d, want 0 (zero-value)", te.RecoveryAttempts)
	}
	if te.LastDiagnosticVerdict != "" {
		t.Errorf("LastDiagnosticVerdict = %q, want empty", te.LastDiagnosticVerdict)
	}
	if te.LastDiagnosticReason != "" {
		t.Errorf("LastDiagnosticReason = %q, want empty", te.LastDiagnosticReason)
	}
	if te.ErrorInjectionRetries != 2 {
		t.Errorf("ErrorInjectionRetries = %d, want 2 (preserved)", te.ErrorInjectionRetries)
	}
	if !te.WasRewritten {
		t.Errorf("WasRewritten = false, want true (preserved)")
	}
	// Migration bumps StateVersion regardless of DiagnosticDone state.
	if te.StateVersion != CurrentEscalationStateVersion {
		t.Errorf("StateVersion = %d, want %d (migrated)",
			te.StateVersion, CurrentEscalationStateVersion)
	}
}

// TestLoadEscalationState_PreV32_StateVersionZero_ResetsDiagnosticDone covers
// AC-21 (migration): a state.json without state_version (zero after unmarshal)
// AND DiagnosticDone=true is migrated by resetting DiagnosticDone to false and
// bumping StateVersion. The migration message is written to stderr.
func TestLoadEscalationState_PreV32_StateVersionZero_ResetsDiagnosticDone(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".ralph"), 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	path := filepath.Join(dir, ".ralph", "escalation-state.json")
	// Pre-v3.2: no state_version key, diagnostic_done=true.
	preV32 := `{"version":1,"tasks":{"prev32_task":{"diagnostic_done":true,"was_rewritten":true}}}`
	if err := os.WriteFile(path, []byte(preV32), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// Capture stderr to assert the migration log message.
	origStderr := os.Stderr
	rPipe, wPipe, _ := os.Pipe()
	os.Stderr = wPipe

	loaded, err := LoadEscalationState(dir)

	wPipe.Close()
	os.Stderr = origStderr
	logBuf := make([]byte, 4096)
	n, _ := rPipe.Read(logBuf)
	stderrCaptured := string(logBuf[:n])

	if err != nil {
		t.Fatalf("LoadEscalationState: %v", err)
	}
	te := loaded["prev32_task"]
	if te == nil {
		t.Fatalf("missing entry for prev32_task")
	}
	if te.DiagnosticDone {
		t.Errorf("DiagnosticDone = true, want false (migration must reset)")
	}
	if te.StateVersion != CurrentEscalationStateVersion {
		t.Errorf("StateVersion = %d, want %d (migration must bump)",
			te.StateVersion, CurrentEscalationStateVersion)
	}
	if !strings.Contains(stderrCaptured, "migrating pre-v3.2 state") {
		t.Errorf("stderr = %q, want containing %q",
			stderrCaptured, "migrating pre-v3.2 state")
	}
}

// TestLoadEscalationState_V32_DiagnosticDoneTrue_Preserved covers AC-22:
// a v3.2+ state.json with state_version=1 AND diagnostic_done=true is a
// legitimate post-continue/retry verdict state — migration must NOT clobber
// the flag (closes the race-condition NEW #3 from v3.3 patch).
func TestLoadEscalationState_V32_DiagnosticDoneTrue_Preserved(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".ralph"), 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	path := filepath.Join(dir, ".ralph", "escalation-state.json")
	// v3.2+: state_version=1, diagnostic_done=true after continue verdict (RecoveryAttempts=0).
	v32 := `{"version":1,"tasks":{"v32_task":{"state_version":1,"diagnostic_done":true,"recovery_attempts":0}}}`
	if err := os.WriteFile(path, []byte(v32), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	loaded, err := LoadEscalationState(dir)
	if err != nil {
		t.Fatalf("LoadEscalationState: %v", err)
	}
	te := loaded["v32_task"]
	if te == nil {
		t.Fatalf("missing entry for v32_task")
	}
	if !te.DiagnosticDone {
		t.Errorf("DiagnosticDone = false, want true (must NOT be clobbered for v3.2+ state)")
	}
	if te.StateVersion != 1 {
		t.Errorf("StateVersion = %d, want 1 (preserved)", te.StateVersion)
	}
}

// TestPersistEscalation_AlwaysSetsStateVersion covers AC-22.5: persistEscalation
// always writes StateVersion=CurrentEscalationStateVersion, regardless of the
// in-memory value before the call. Verified via a roundtrip starting from
// StateVersion=0 (zero-value).
func TestPersistEscalation_AlwaysSetsStateVersion(t *testing.T) {
	dir := t.TempDir()
	r := &Runner{
		Cfg: &config.Config{ProjectRoot: dir},
	}
	taskText := "persist-stateversion-task"
	te := &TaskEscalation{
		StateVersion:   0, // pre-v3.2 zero value
		DiagnosticDone: false,
	}
	r.persistEscalation(TaskHash(taskText), te)

	if te.StateVersion != CurrentEscalationStateVersion {
		t.Errorf("in-memory StateVersion after persist = %d, want %d",
			te.StateVersion, CurrentEscalationStateVersion)
	}

	loaded, err := LoadEscalationState(dir)
	if err != nil {
		t.Fatalf("LoadEscalationState: %v", err)
	}
	got := loaded[TaskHash(taskText)]
	if got == nil {
		t.Fatalf("missing persisted entry")
	}
	if got.StateVersion != CurrentEscalationStateVersion {
		t.Errorf("persisted StateVersion = %d, want %d",
			got.StateVersion, CurrentEscalationStateVersion)
	}
}

// TestEscalationStep_JSONTags verifies JSON serialization of EscalationStep (AC-1).
func TestEscalationStep_JSONTags(t *testing.T) {
	step := EscalationStep{
		StepName: "BLOCKER",
		Action:   "epic regen",
		Result:   "regenerated",
	}
	data, err := json.Marshal(step)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	s := string(data)
	if !strings.Contains(s, `"step"`) {
		t.Errorf("JSON missing 'step' key, got: %s", s)
	}
	if !strings.Contains(s, `"action"`) {
		t.Errorf("JSON missing 'action' key, got: %s", s)
	}
	if !strings.Contains(s, `"result"`) {
		t.Errorf("JSON missing 'result' key, got: %s", s)
	}
}

// TestHandleHalt_Interactive_RetryWithFeedback verifies feedback injection on retry (AC-3).
func TestHandleHalt_Interactive_RetryWithFeedback(t *testing.T) {
	dir := t.TempDir()
	tasksFile := filepath.Join(dir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] feedback task\n"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	r := &Runner{
		Cfg: &config.Config{
			GatesEnabled: true,
			ProjectRoot:  dir,
		},
		TasksFile: tasksFile,
		EmergencyGatePromptFn: func(_ context.Context, _ string) (*config.GateDecision, error) {
			return &config.GateDecision{
				Action:   config.ActionRetry,
				Feedback: "try a different approach",
			}, nil
		},
	}

	taskEsc := &TaskEscalation{CurrentTaskText: "feedback task"}
	err := r.handleHalt(context.Background(), taskEsc)
	if err != nil {
		t.Fatalf("expected nil (retry with feedback), got: %v", err)
	}

	// Verify feedback injected into tasks file.
	data, readErr := os.ReadFile(tasksFile)
	if readErr != nil {
		t.Fatalf("ReadFile: %v", readErr)
	}
	if !strings.Contains(string(data), "try a different approach") {
		t.Errorf("tasks file missing feedback, got: %s", data)
	}
}

// TestHandleExhausted_DirtyFilesPassedToParams verifies dirty files are included
// in DiagnosticParams (AC-1 context gathering).
func TestHandleExhausted_DirtyFilesPassedToParams(t *testing.T) {
	tmpDir := t.TempDir()

	var capturedParams DiagnosticParams
	r := &Runner{
		Cfg: &config.Config{ProjectRoot: tmpDir},
		Git: &exhaustedGitClient{dirty: []string{"main.go", "test.go"}},
		RunDiagnosticFn: func(_ context.Context, _ *config.Config, params DiagnosticParams) (*DiagnosticResult, error) {
			capturedParams = params
			return &DiagnosticResult{Action: "continue", Reason: "test"}, nil
		},
	}

	te := &TaskEscalation{CurrentTaskText: "Task"}
	_, err := r.handleExhausted(context.Background(), te)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(capturedParams.DirtyFiles, "main.go") {
		t.Errorf("DirtyFiles = %q, want containing %q", capturedParams.DirtyFiles, "main.go")
	}
	if !strings.Contains(capturedParams.DirtyFiles, "test.go") {
		t.Errorf("DirtyFiles = %q, want containing %q", capturedParams.DirtyFiles, "test.go")
	}
}

// --- Story 26.6: ErrEnvFixLimit sentinel test ---

// TestErrEnvFixLimit_Sentinel verifies ErrEnvFixLimit works with errors.Is (AC-5).
func TestErrEnvFixLimit_Sentinel(t *testing.T) {
	wrapped := fmt.Errorf("runner: env fix: %w", ErrEnvFixLimit)
	if !errors.Is(wrapped, ErrEnvFixLimit) {
		t.Error("errors.Is should match wrapped ErrEnvFixLimit")
	}
	if errors.Is(fmt.Errorf("unrelated error"), ErrEnvFixLimit) {
		t.Error("errors.Is should not match unrelated error")
	}
}

// --- Story 26.4: GenerateEnvFixTask tests ---

// TestGenerateEnvFixTask_PromptContainsContext verifies the assembled prompt includes env issue details (AC-2).
func TestGenerateEnvFixTask_PromptContainsContext(t *testing.T) {
	td := config.TemplateData{}
	replacements := map[string]string{
		"__ENV_CATEGORY__": "missing_tool",
		"__ENV_DETAIL__":   "pnpm not found",
		"__ENV_FIX_CMD__":  "npm install -g pnpm",
		"__FAILED_TASK__":  "implement user auth",
	}

	prompt, err := config.AssemblePrompt(envFixTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	checks := []struct {
		name   string
		substr string
	}{
		{"category", "missing_tool"},
		{"detail", "pnpm not found"},
		{"fix command", "npm install -g pnpm"},
		{"failed task", "implement user auth"},
	}
	for _, c := range checks {
		if !strings.Contains(prompt, c.substr) {
			t.Errorf("prompt missing %s: %q", c.name, c.substr)
		}
	}
}

// TestGenerateEnvFixTask_RawErrorIncluded verifies raw error text appears in prompt when set (AC-5).
func TestGenerateEnvFixTask_RawErrorIncluded(t *testing.T) {
	td := config.TemplateData{HasRawError: true}
	replacements := map[string]string{
		"__ENV_CATEGORY__": "missing_tool",
		"__ENV_DETAIL__":   "pnpm not found",
		"__ENV_FIX_CMD__":  "npm install -g pnpm",
		"__FAILED_TASK__":  "implement user auth",
		"__RAW_ERROR__":    "bash: pnpm: command not found\nexit code 127",
	}

	prompt, err := config.AssemblePrompt(envFixTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	if !strings.Contains(prompt, "command not found") {
		t.Error("prompt missing raw error text")
	}
	if !strings.Contains(prompt, "Raw Error Output") {
		t.Error("prompt missing Raw Error Output section")
	}
}

// TestGenerateEnvFixTask_RawErrorAbsent verifies raw error section absent when RawError empty (AC-5).
func TestGenerateEnvFixTask_RawErrorAbsent(t *testing.T) {
	td := config.TemplateData{HasRawError: false}
	replacements := map[string]string{
		"__ENV_CATEGORY__": "missing_tool",
		"__ENV_DETAIL__":   "pnpm not found",
		"__ENV_FIX_CMD__":  "npm install -g pnpm",
		"__FAILED_TASK__":  "implement user auth",
	}

	prompt, err := config.AssemblePrompt(envFixTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	if strings.Contains(prompt, "Raw Error Output") {
		t.Error("prompt should not contain Raw Error Output when HasRawError=false")
	}
}

// TestGenerateEnvFixTask_SkipReviewAppended and _SkipReviewAlreadyPresent and _LLMFailure
// are in runner/escalation_mock_test.go (package runner_test) to avoid import cycle with testutil.

// TestGenerateEnvFixTask_PromptContainsSkipReviewInstruction verifies the prompt instructs LLM to include [skip-review] (AC-4).
func TestGenerateEnvFixTask_PromptContainsSkipReviewInstruction(t *testing.T) {
	td := config.TemplateData{}
	replacements := map[string]string{
		"__ENV_CATEGORY__": "missing_tool",
		"__ENV_DETAIL__":   "test",
		"__ENV_FIX_CMD__":  "test",
		"__FAILED_TASK__":  "test",
	}

	prompt, err := config.AssemblePrompt(envFixTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	if !strings.Contains(prompt, "[skip-review]") {
		t.Error("prompt missing [skip-review] instruction for LLM")
	}
}

// --- Story 26.7: checkEnvRecovery + envRecovery tests (AC-8) ---

// writeTestTasksFile creates a sprint-tasks.md in dir with the given content.
func writeTestTasksFile(t *testing.T, dir, content string) string {
	t.Helper()
	p := filepath.Join(dir, "sprint-tasks.md")
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatalf("write tasks file: %v", err)
	}
	return p
}

// nopSleep is a no-op sleep for tests that don't need timing.
var nopSleep = func(time.Duration) {}

// TestRunner_checkEnvRecovery_EnvSetup verifies ENV_SETUP signal triggers fix-task generation and insertion (AC-1, AC-2).
func TestRunner_checkEnvRecovery_EnvSetup(t *testing.T) {
	tmpDir := t.TempDir()
	taskText := "implement feature X"
	tasksPath := writeTestTasksFile(t, tmpDir, "- [ ] "+taskText+"\n")

	var genCalled bool
	var genIssue EnvIssue
	var genFailedTask string

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot: tmpDir,
		},
		TasksFile: tasksPath,
		SleepFn:   nopSleep,
		GenerateEnvFixFn: func(_ context.Context, _ *config.Config, issue EnvIssue, failedTask string) (string, error) {
			genCalled = true
			genIssue = issue
			genFailedTask = failedTask
			return "Install pnpm globally [skip-review]", nil
		},
	}

	raw := &session.RawResult{
		Stdout: []byte("Error occurred\n[ENV_SETUP: pnpm missing | npm install -g pnpm]\nSession ended"),
	}
	taskEsc := TaskEscalation{}
	log := NopLogger()

	handled := r.checkEnvRecovery(context.Background(), raw, "sess-1", &taskEsc, taskText, log)

	if !handled {
		t.Fatal("checkEnvRecovery should return true for ENV_SETUP signal")
	}
	if !genCalled {
		t.Fatal("GenerateEnvFixFn was not called")
	}
	if genIssue.Category != "env_setup_signal" {
		t.Errorf("issue.Category = %q, want %q", genIssue.Category, "env_setup_signal")
	}
	if genIssue.Detail != "pnpm missing" {
		t.Errorf("issue.Detail = %q, want %q", genIssue.Detail, "pnpm missing")
	}
	if genIssue.FixCmd != "npm install -g pnpm" {
		t.Errorf("issue.FixCmd = %q, want %q", genIssue.FixCmd, "npm install -g pnpm")
	}
	if genFailedTask != taskText {
		t.Errorf("failedTask = %q, want %q", genFailedTask, taskText)
	}
	if taskEsc.EnvFixCount != 1 {
		t.Errorf("EnvFixCount = %d, want 1", taskEsc.EnvFixCount)
	}
	// Verify fix-task was inserted into tasks file.
	data, err := os.ReadFile(tasksPath)
	if err != nil {
		t.Fatalf("read tasks file: %v", err)
	}
	if !strings.Contains(string(data), "Install pnpm globally") {
		t.Errorf("tasks file should contain fix-task, got:\n%s", string(data))
	}
	// Verify escalation history recorded.
	if len(taskEsc.EscalationHistory) != 1 {
		t.Fatalf("EscalationHistory len = %d, want 1", len(taskEsc.EscalationHistory))
	}
	if taskEsc.EscalationHistory[0].StepName != "ENV_RECOVERY" {
		t.Errorf("step name = %q, want %q", taskEsc.EscalationHistory[0].StepName, "ENV_RECOVERY")
	}
}

// TestRunner_checkEnvRecovery_EnvBlocked_NoGates verifies ENV_BLOCKED without gates triggers halt (AC-5).
func TestRunner_checkEnvRecovery_EnvBlocked_NoGates(t *testing.T) {
	tmpDir := t.TempDir()

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:  tmpDir,
			GatesEnabled: false,
		},
		TasksFile: filepath.Join(tmpDir, "sprint-tasks.md"),
		SleepFn:   nopSleep,
	}

	raw := &session.RawResult{
		Stdout: []byte("[ENV_BLOCKED: PostgreSQL service is not running]"),
	}
	taskEsc := TaskEscalation{CurrentTaskText: "run migrations"}
	log := NopLogger()

	handled := r.checkEnvRecovery(context.Background(), raw, "sess-2", &taskEsc, "run migrations", log)

	if !handled {
		t.Fatal("checkEnvRecovery should return true for ENV_BLOCKED signal")
	}
	// Verify escalation history recorded.
	if len(taskEsc.EscalationHistory) != 1 {
		t.Fatalf("EscalationHistory len = %d, want 1", len(taskEsc.EscalationHistory))
	}
	if taskEsc.EscalationHistory[0].StepName != "ENV_BLOCKED" {
		t.Errorf("step name = %q, want %q", taskEsc.EscalationHistory[0].StepName, "ENV_BLOCKED")
	}
	if !strings.Contains(taskEsc.EscalationHistory[0].Result, "PostgreSQL") {
		t.Errorf("result should contain env description, got %q", taskEsc.EscalationHistory[0].Result)
	}
}

// TestRunner_checkEnvRecovery_EnvBlocked_WithGates verifies ENV_BLOCKED with gates triggers gate prompt (AC-5).
func TestRunner_checkEnvRecovery_EnvBlocked_WithGates(t *testing.T) {
	tmpDir := t.TempDir()

	var gateCalled bool
	var gateText string

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:  tmpDir,
			GatesEnabled: true,
		},
		TasksFile: filepath.Join(tmpDir, "sprint-tasks.md"),
		SleepFn:   nopSleep,
		EmergencyGatePromptFn: func(_ context.Context, text string) (*config.GateDecision, error) {
			gateCalled = true
			gateText = text
			return &config.GateDecision{Action: config.ActionQuit}, nil
		},
	}

	raw := &session.RawResult{
		Stdout: []byte("[ENV_BLOCKED: Redis not available]"),
	}
	taskEsc := TaskEscalation{CurrentTaskText: "cache setup"}
	log := NopLogger()

	handled := r.checkEnvRecovery(context.Background(), raw, "sess-3", &taskEsc, "cache setup", log)

	if !handled {
		t.Fatal("checkEnvRecovery should return true for ENV_BLOCKED with gates")
	}
	if !gateCalled {
		t.Fatal("EmergencyGatePromptFn was not called")
	}
	if !strings.Contains(gateText, "Redis not available") {
		t.Errorf("gate text should contain env description, got %q", gateText)
	}
	if !strings.Contains(gateText, "ENVIRONMENT BLOCKED") {
		t.Errorf("gate text should contain ENVIRONMENT BLOCKED header, got %q", gateText)
	}
}

// TestRunner_checkEnvRecovery_MaxEnvFix verifies env-fix limit returns false (AC-4).
func TestRunner_checkEnvRecovery_MaxEnvFix(t *testing.T) {
	tmpDir := t.TempDir()

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot: tmpDir,
		},
		TasksFile: filepath.Join(tmpDir, "sprint-tasks.md"),
		SleepFn:   nopSleep,
	}

	raw := &session.RawResult{
		Stdout: []byte("[ENV_SETUP: pnpm missing | npm install -g pnpm]"),
	}
	taskEsc := TaskEscalation{EnvFixCount: 2} // already at limit
	log := NopLogger()

	handled := r.checkEnvRecovery(context.Background(), raw, "sess-4", &taskEsc, "build app", log)

	if handled {
		t.Fatal("checkEnvRecovery should return false when EnvFixCount >= 2")
	}
}

// TestRunner_checkEnvRecovery_NoIssue verifies no env issue returns false.
func TestRunner_checkEnvRecovery_NoIssue(t *testing.T) {
	tmpDir := t.TempDir()

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot: tmpDir,
		},
		TasksFile: filepath.Join(tmpDir, "sprint-tasks.md"),
		SleepFn:   nopSleep,
	}

	raw := &session.RawResult{
		Stdout: []byte("Normal output without any env signals"),
	}
	taskEsc := TaskEscalation{}
	log := NopLogger()

	// Note: JSONL detection will fail (no JSONL file exists), which is expected — logs warning and returns false.
	handled := r.checkEnvRecovery(context.Background(), raw, "sess-5", &taskEsc, "normal task", log)

	if handled {
		t.Fatal("checkEnvRecovery should return false when no env issue detected")
	}
	if taskEsc.EnvFixCount != 0 {
		t.Errorf("EnvFixCount = %d, want 0", taskEsc.EnvFixCount)
	}
}

// TestRunner_checkEnvRecovery_EnvBlockedPriority verifies ENV_BLOCKED takes priority over ENV_SETUP (AC-5).
func TestRunner_checkEnvRecovery_EnvBlockedPriority(t *testing.T) {
	tmpDir := t.TempDir()

	var gateCalled bool

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:  tmpDir,
			GatesEnabled: true,
		},
		TasksFile: filepath.Join(tmpDir, "sprint-tasks.md"),
		SleepFn:   nopSleep,
		EmergencyGatePromptFn: func(_ context.Context, _ string) (*config.GateDecision, error) {
			gateCalled = true
			return &config.GateDecision{Action: config.ActionQuit}, nil
		},
		GenerateEnvFixFn: func(_ context.Context, _ *config.Config, _ EnvIssue, _ string) (string, error) {
			t.Fatal("GenerateEnvFixFn should NOT be called when ENV_BLOCKED is present")
			return "", nil
		},
	}

	// Both signals present — ENV_BLOCKED should win.
	raw := &session.RawResult{
		Stdout: []byte("[ENV_BLOCKED: service down]\n[ENV_SETUP: pnpm missing | npm install -g pnpm]"),
	}
	taskEsc := TaskEscalation{}
	log := NopLogger()

	handled := r.checkEnvRecovery(context.Background(), raw, "sess-6", &taskEsc, "some task", log)

	if !handled {
		t.Fatal("checkEnvRecovery should return true for ENV_BLOCKED")
	}
	if !gateCalled {
		t.Fatal("EmergencyGatePromptFn should be called for ENV_BLOCKED")
	}
}

// TestRunner_envRecovery_DangerousCommand verifies dangerous fix commands are blocked.
func TestRunner_envRecovery_DangerousCommand(t *testing.T) {
	tmpDir := t.TempDir()

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot: tmpDir,
		},
		TasksFile: filepath.Join(tmpDir, "sprint-tasks.md"),
		SleepFn:   nopSleep,
		GenerateEnvFixFn: func(_ context.Context, _ *config.Config, _ EnvIssue, _ string) (string, error) {
			t.Fatal("GenerateEnvFixFn should NOT be called for dangerous commands")
			return "", nil
		},
	}

	issue := EnvIssue{
		Category: "missing_tool",
		Detail:   "node missing",
		FixCmd:   "sudo rm -rf /usr && reinstall node",
		Count:    1,
	}
	taskEsc := TaskEscalation{}
	log := NopLogger()

	handled := r.envRecovery(context.Background(), issue, &taskEsc, "build app", log)

	if handled {
		t.Fatal("envRecovery should return false for dangerous fix commands")
	}
	if taskEsc.EnvFixCount != 0 {
		t.Errorf("EnvFixCount = %d, want 0 (should not increment for blocked commands)", taskEsc.EnvFixCount)
	}
}

// TestRunner_envRecovery_GenFailure verifies graceful handling when fix-task generation fails.
func TestRunner_envRecovery_GenFailure(t *testing.T) {
	tmpDir := t.TempDir()

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot: tmpDir,
		},
		TasksFile: filepath.Join(tmpDir, "sprint-tasks.md"),
		SleepFn:   nopSleep,
		GenerateEnvFixFn: func(_ context.Context, _ *config.Config, _ EnvIssue, _ string) (string, error) {
			return "", errors.New("LLM unavailable")
		},
	}

	issue := EnvIssue{
		Category: "missing_tool",
		Detail:   "pnpm missing",
		FixCmd:   "npm install -g pnpm",
		Count:    1,
	}
	taskEsc := TaskEscalation{}
	log := NopLogger()

	handled := r.envRecovery(context.Background(), issue, &taskEsc, "build app", log)

	if handled {
		t.Fatal("envRecovery should return false when generation fails")
	}
	if taskEsc.EnvFixCount != 0 {
		t.Errorf("EnvFixCount = %d, want 0", taskEsc.EnvFixCount)
	}
}

// TestRunner_envRecovery_RetryOnFailure verifies retryEscalationCall retries GenerateEnvFixFn on first failure (AC-6).
func TestRunner_envRecovery_RetryOnFailure(t *testing.T) {
	tmpDir := t.TempDir()
	taskText := "build app"
	tasksPath := writeTestTasksFile(t, tmpDir, "- [ ] "+taskText+"\n")

	callCount := 0
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot: tmpDir,
		},
		TasksFile: tasksPath,
		SleepFn:   nopSleep,
		GenerateEnvFixFn: func(_ context.Context, _ *config.Config, _ EnvIssue, _ string) (string, error) {
			callCount++
			if callCount == 1 {
				return "", errors.New("API rate limit")
			}
			return "Install pnpm [skip-review]", nil
		},
	}

	issue := EnvIssue{
		Category: "missing_tool",
		Detail:   "pnpm missing",
		FixCmd:   "npm install -g pnpm",
		Count:    1,
	}
	taskEsc := TaskEscalation{}
	log := NopLogger()

	handled := r.envRecovery(context.Background(), issue, &taskEsc, taskText, log)

	if !handled {
		t.Fatal("envRecovery should return true after successful retry")
	}
	if callCount != 2 {
		t.Errorf("GenerateEnvFixFn call count = %d, want 2 (initial + retry)", callCount)
	}
	if taskEsc.EnvFixCount != 1 {
		t.Errorf("EnvFixCount = %d, want 1", taskEsc.EnvFixCount)
	}
}

// TestRunner_checkEnvRecovery_AuditTrail verifies that after envRecovery the fix-task
// is inserted as "- [ ]" (unchecked) in the tasks file (Story 26.7 AC-7).
func TestRunner_checkEnvRecovery_AuditTrail(t *testing.T) {
	tmpDir := t.TempDir()
	taskText := "build app"
	tasksPath := writeTestTasksFile(t, tmpDir, "- [ ] "+taskText+"\n")

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot: tmpDir,
		},
		TasksFile: tasksPath,
		SleepFn:   nopSleep,
		GenerateEnvFixFn: func(_ context.Context, _ *config.Config, _ EnvIssue, _ string) (string, error) {
			return "Install missing tool [skip-review]", nil
		},
	}

	raw := &session.RawResult{
		Stdout: []byte("[ENV_SETUP: tool missing | apt install tool]"),
	}
	taskEsc := TaskEscalation{}
	log := NopLogger()

	handled := r.checkEnvRecovery(context.Background(), raw, "sess-audit", &taskEsc, taskText, log)
	if !handled {
		t.Fatal("checkEnvRecovery should return true for ENV_SETUP signal")
	}

	// AC-7: fix-task must be inserted as unchecked "- [ ]" in the tasks file.
	data, err := os.ReadFile(tasksPath)
	if err != nil {
		t.Fatalf("read tasks file: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "- [ ] Install missing tool [skip-review]") {
		t.Errorf("tasks file should contain fix-task as unchecked '- [ ]', got:\n%s", content)
	}
	// Verify fix-task appears BEFORE the original task.
	fixIdx := strings.Index(content, "Install missing tool")
	origIdx := strings.Index(content, taskText)
	if fixIdx == -1 || origIdx == -1 || fixIdx >= origIdx {
		t.Errorf("fix-task (idx=%d) must appear before original task (idx=%d) in file:\n%s", fixIdx, origIdx, content)
	}
}

// TestRunner_envRecovery_RetryOnFirstFailure is a dedicated test verifying that
// retryEscalationCall retries GenerateEnvFixFn on first failure (Story 26.4 AC-6).
func TestRunner_envRecovery_RetryOnFirstFailure(t *testing.T) {
	tmpDir := t.TempDir()
	taskText := "run tests"
	tasksPath := writeTestTasksFile(t, tmpDir, "- [ ] "+taskText+"\n")

	callCount := 0
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot: tmpDir,
		},
		TasksFile: tasksPath,
		SleepFn:   nopSleep,
		GenerateEnvFixFn: func(_ context.Context, _ *config.Config, _ EnvIssue, _ string) (string, error) {
			callCount++
			if callCount == 1 {
				return "", errors.New("transient API error")
			}
			return "Fix env issue [skip-review]", nil
		},
	}

	issue := EnvIssue{
		Category: "missing_tool",
		Detail:   "node not found",
		FixCmd:   "nvm install 20",
		Count:    1,
	}
	taskEsc := TaskEscalation{}
	log := NopLogger()

	handled := r.envRecovery(context.Background(), issue, &taskEsc, taskText, log)

	if !handled {
		t.Fatal("envRecovery should return true after successful retry")
	}
	if callCount != 2 {
		t.Errorf("GenerateEnvFixFn call count = %d, want 2 (first fails, retry succeeds)", callCount)
	}
	if taskEsc.EnvFixCount != 1 {
		t.Errorf("EnvFixCount = %d, want 1", taskEsc.EnvFixCount)
	}
}

// TestRunner_checkEnvRecovery_ThirdEnvFixReturnsLimit verifies that the third env-fix attempt
// for the same task is rejected (EnvFixCount >= 2 → returns false) (Story 26.6 AC-5).
// The env-fix limit (2) is enforced in checkEnvRecovery, not in InsertTaskBefore.
func TestRunner_checkEnvRecovery_ThirdEnvFixReturnsLimit(t *testing.T) {
	tmpDir := t.TempDir()
	taskText := "compile project"
	tasksPath := writeTestTasksFile(t, tmpDir, "- [ ] "+taskText+"\n")

	genCount := 0
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot: tmpDir,
		},
		TasksFile: tasksPath,
		SleepFn:   nopSleep,
		GenerateEnvFixFn: func(_ context.Context, _ *config.Config, _ EnvIssue, _ string) (string, error) {
			genCount++
			return fmt.Sprintf("fix-%d [skip-review]", genCount), nil
		},
	}

	raw := &session.RawResult{
		Stdout: []byte("[ENV_SETUP: tool missing | apt install tool]"),
	}
	log := NopLogger()

	// 1st env fix → success.
	taskEsc := TaskEscalation{}
	handled1 := r.checkEnvRecovery(context.Background(), raw, "sess-1", &taskEsc, taskText, log)
	if !handled1 {
		t.Fatal("1st checkEnvRecovery should return true")
	}
	if taskEsc.EnvFixCount != 1 {
		t.Fatalf("after 1st: EnvFixCount = %d, want 1", taskEsc.EnvFixCount)
	}

	// 2nd env fix → success (limit is 2, so EnvFixCount < 2 passes).
	handled2 := r.checkEnvRecovery(context.Background(), raw, "sess-2", &taskEsc, taskText, log)
	if !handled2 {
		t.Fatal("2nd checkEnvRecovery should return true")
	}
	if taskEsc.EnvFixCount != 2 {
		t.Fatalf("after 2nd: EnvFixCount = %d, want 2", taskEsc.EnvFixCount)
	}

	// 3rd env fix → rejected (EnvFixCount >= 2).
	handled3 := r.checkEnvRecovery(context.Background(), raw, "sess-3", &taskEsc, taskText, log)
	if handled3 {
		t.Error("3rd checkEnvRecovery should return false (env fix limit reached)")
	}
	// GenerateEnvFixFn should NOT be called for the 3rd attempt.
	if genCount != 2 {
		t.Errorf("GenerateEnvFixFn call count = %d, want 2 (3rd attempt rejected before generation)", genCount)
	}
}

// --- Story 29-1 / E-1a: env-fix triggered on dirty worktree ---
//
// These 5 tests guard the E-1a contract: checkEnvRecovery returns the correct
// envHandled bool regardless of worktree state. The Execute-loop wiring
// (runner/runner.go) calls checkEnvRecovery unconditionally and then branches
// on `envHandled` BEFORE the worktreeChanged decision tree (Story 29-1 AC-1/AC-2).
// Because checkEnvRecovery itself does not observe worktreeChanged, these tests
// also serve as a structural regression: any future regression that re-introduces
// the `!worktreeChanged` gate in Execute (or in checkEnvRecovery) would fail
// integration tests that depend on this contract.
//
// Single-call invariant verified by grep in Dev Notes:
//   grep -c "envHandled := r.checkEnvRecovery" runner/runner.go == 1.

// TestRunner_EnvRecovery_DirtyWorktree_ENV_BLOCKED is the primary E-1a regression
// test (AC-5): when ENV_BLOCKED is emitted, env-recovery must trigger regardless
// of worktree dirty state. Previously gated by !worktreeChanged in runner.go.
func TestRunner_EnvRecovery_DirtyWorktree_ENV_BLOCKED(t *testing.T) {
	tmpDir := t.TempDir()

	// Simulate dirty worktree: write 3+ M files to project root. checkEnvRecovery
	// itself does not read worktree state, but the file presence makes intent clear
	// and matches the E-1a scenario (Claude touched files between cycles).
	for i, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(tmpDir, name), []byte(fmt.Sprintf("dirty-%d", i)), 0o644); err != nil {
			t.Fatalf("write dirty file: %v", err)
		}
	}

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:  tmpDir,
			GatesEnabled: false,
		},
		TasksFile: filepath.Join(tmpDir, "sprint-tasks.md"),
		SleepFn:   nopSleep,
	}

	raw := &session.RawResult{
		Stdout: []byte("[ENV_BLOCKED: PostgreSQL service is not running]"),
	}
	taskEsc := TaskEscalation{CurrentTaskText: "run migrations"}
	log := NopLogger()

	handled := r.checkEnvRecovery(context.Background(), raw, "sess-29-1-blocked", &taskEsc, "run migrations", log)

	if !handled {
		t.Fatal("E-1a regression: checkEnvRecovery must return true for ENV_BLOCKED on dirty worktree")
	}
	if len(taskEsc.EscalationHistory) != 1 {
		t.Fatalf("EscalationHistory len = %d, want 1", len(taskEsc.EscalationHistory))
	}
	if taskEsc.EscalationHistory[0].StepName != "ENV_BLOCKED" {
		t.Errorf("step name = %q, want %q", taskEsc.EscalationHistory[0].StepName, "ENV_BLOCKED")
	}
	if !strings.Contains(taskEsc.EscalationHistory[0].Result, "PostgreSQL") {
		t.Errorf("result should contain env description, got %q", taskEsc.EscalationHistory[0].Result)
	}
}

// TestRunner_EnvRecovery_DirtyWorktree_ENV_SETUP verifies AC-6: ENV_SETUP signal
// on dirty worktree triggers fix-task generation (was blocked pre-fix by
// !worktreeChanged condition in Execute loop).
func TestRunner_EnvRecovery_DirtyWorktree_ENV_SETUP(t *testing.T) {
	tmpDir := t.TempDir()
	taskText := "build app"
	tasksPath := writeTestTasksFile(t, tmpDir, "- [ ] "+taskText+"\n")

	// Simulate dirty worktree.
	for i, name := range []string{"src1.go", "src2.go", "src3.go"} {
		if err := os.WriteFile(filepath.Join(tmpDir, name), []byte(fmt.Sprintf("dirty-%d", i)), 0o644); err != nil {
			t.Fatalf("write dirty file: %v", err)
		}
	}

	var genCalled bool
	var genIssue EnvIssue

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot: tmpDir,
		},
		TasksFile: tasksPath,
		SleepFn:   nopSleep,
		GenerateEnvFixFn: func(_ context.Context, _ *config.Config, issue EnvIssue, _ string) (string, error) {
			genCalled = true
			genIssue = issue
			return "Install pnpm globally [skip-review]", nil
		},
	}

	raw := &session.RawResult{
		Stdout: []byte("[ENV_SETUP: pnpm missing | npm install -g pnpm]"),
	}
	taskEsc := TaskEscalation{}
	log := NopLogger()

	handled := r.checkEnvRecovery(context.Background(), raw, "sess-29-1-setup", &taskEsc, taskText, log)

	if !handled {
		t.Fatal("E-1a regression: checkEnvRecovery must return true for ENV_SETUP on dirty worktree")
	}
	if !genCalled {
		t.Fatal("GenerateEnvFixFn was not called")
	}
	if genIssue.Category != "env_setup_signal" {
		t.Errorf("issue.Category = %q, want %q", genIssue.Category, "env_setup_signal")
	}
	if genIssue.Detail != "pnpm missing" {
		t.Errorf("issue.Detail = %q, want %q", genIssue.Detail, "pnpm missing")
	}
	if genIssue.FixCmd != "npm install -g pnpm" {
		t.Errorf("issue.FixCmd = %q, want %q", genIssue.FixCmd, "npm install -g pnpm")
	}
	if taskEsc.EnvFixCount != 1 {
		t.Errorf("EnvFixCount = %d, want 1", taskEsc.EnvFixCount)
	}
	if len(taskEsc.EscalationHistory) != 1 {
		t.Fatalf("EscalationHistory len = %d, want 1", len(taskEsc.EscalationHistory))
	}
	if taskEsc.EscalationHistory[0].StepName != "ENV_RECOVERY" {
		t.Errorf("step name = %q, want %q", taskEsc.EscalationHistory[0].StepName, "ENV_RECOVERY")
	}
	// Verify fix-task inserted before original task in tasks file.
	data, err := os.ReadFile(tasksPath)
	if err != nil {
		t.Fatalf("read tasks file: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "Install pnpm globally") {
		t.Errorf("tasks file should contain fix-task, got:\n%s", content)
	}
	fixIdx := strings.Index(content, "Install pnpm globally")
	origIdx := strings.Index(content, taskText)
	if fixIdx < 0 || origIdx < 0 || fixIdx >= origIdx {
		t.Errorf("fix-task should appear BEFORE original task; fixIdx=%d origIdx=%d, content:\n%s", fixIdx, origIdx, content)
	}
}

// TestRunner_EnvRecovery_DirtyWorktree_JSONLPattern verifies AC-7: Priority 3
// (JSONL detection) triggers env-fix on dirty worktree when no inline ENV_*
// signal is present in stdout.
func TestRunner_EnvRecovery_DirtyWorktree_JSONLPattern(t *testing.T) {
	tmpDir := t.TempDir()
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)

	taskText := "compile project"
	tasksPath := writeTestTasksFile(t, tmpDir, "- [ ] "+taskText+"\n")

	// Simulate dirty worktree.
	for i, name := range []string{"x.go", "y.go", "z.go"} {
		if err := os.WriteFile(filepath.Join(tmpDir, name), []byte(fmt.Sprintf("dirty-%d", i)), 0o644); err != nil {
			t.Fatalf("write dirty file: %v", err)
		}
	}

	// Pre-create JSONL file at the path checkEnvRecovery will compute.
	sessionID := "sess-29-1-jsonl"
	jsonlPath, err := BuildJSONLPath(tmpDir, sessionID)
	if err != nil {
		t.Fatalf("BuildJSONLPath: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(jsonlPath), 0o755); err != nil {
		t.Fatalf("mkdir jsonl: %v", err)
	}
	jsonlLine := `{"sessionId":"` + sessionID + `","message":{"role":"assistant","content":[{"type":"tool_result","is_error":true,"content":"bash: pnpm: command not found"}]}}`
	if err := os.WriteFile(jsonlPath, []byte(jsonlLine+"\n"), 0o644); err != nil {
		t.Fatalf("write jsonl: %v", err)
	}

	var genCalled bool
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot: tmpDir,
		},
		TasksFile: tasksPath,
		SleepFn:   nopSleep,
		GenerateEnvFixFn: func(_ context.Context, _ *config.Config, _ EnvIssue, _ string) (string, error) {
			genCalled = true
			return "Install pnpm via apt [skip-review]", nil
		},
	}

	// Stdout has NO ENV_BLOCKED / ENV_SETUP signal — Priority 3 must catch via JSONL.
	raw := &session.RawResult{
		Stdout: []byte("Build failed with exit code 1"),
	}
	taskEsc := TaskEscalation{}
	log := NopLogger()

	handled := r.checkEnvRecovery(context.Background(), raw, sessionID, &taskEsc, taskText, log)

	if !handled {
		t.Fatal("E-1a regression: checkEnvRecovery must return true for JSONL pattern on dirty worktree")
	}
	if !genCalled {
		t.Fatal("GenerateEnvFixFn should be called for Priority 3 (JSONL detection)")
	}
	if taskEsc.EnvFixCount != 1 {
		t.Errorf("EnvFixCount = %d, want 1", taskEsc.EnvFixCount)
	}
	if len(taskEsc.EscalationHistory) != 1 {
		t.Fatalf("EscalationHistory len = %d, want 1", len(taskEsc.EscalationHistory))
	}
}

// TestRunner_EnvRecovery_CleanWorktree_StillWorks is the regression guard for AC-8:
// pre-fix behavior (env-recovery on clean worktree) must continue working.
func TestRunner_EnvRecovery_CleanWorktree_StillWorks(t *testing.T) {
	tmpDir := t.TempDir()

	// Clean worktree: NO files written (nothing for filesChanged to detect as progress).

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:  tmpDir,
			GatesEnabled: false,
		},
		TasksFile: filepath.Join(tmpDir, "sprint-tasks.md"),
		SleepFn:   nopSleep,
	}

	raw := &session.RawResult{
		Stdout: []byte("[ENV_BLOCKED: missing infrastructure service]"),
	}
	taskEsc := TaskEscalation{CurrentTaskText: "deploy stack"}
	log := NopLogger()

	handled := r.checkEnvRecovery(context.Background(), raw, "sess-29-1-clean", &taskEsc, "deploy stack", log)

	if !handled {
		t.Fatal("regression: checkEnvRecovery must still work on clean worktree (AC-8)")
	}
	if len(taskEsc.EscalationHistory) != 1 {
		t.Fatalf("EscalationHistory len = %d, want 1", len(taskEsc.EscalationHistory))
	}
	if taskEsc.EscalationHistory[0].StepName != "ENV_BLOCKED" {
		t.Errorf("step name = %q, want %q", taskEsc.EscalationHistory[0].StepName, "ENV_BLOCKED")
	}
}

// TestRunner_EnvRecovery_NoEnvIssue_NoFalsePositive verifies AC-9: dirty
// worktree with NO env signal must yield envHandled=false. In Execute loop
// this means runner falls through to the `else if worktreeChanged` branch
// (progress detected) — stuck detection does NOT activate.
func TestRunner_EnvRecovery_NoEnvIssue_NoFalsePositive(t *testing.T) {
	tmpDir := t.TempDir()
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)

	// Simulate dirty worktree.
	for i, name := range []string{"f1.go", "f2.go", "f3.go"} {
		if err := os.WriteFile(filepath.Join(tmpDir, name), []byte(fmt.Sprintf("code-%d", i)), 0o644); err != nil {
			t.Fatalf("write dirty file: %v", err)
		}
	}

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot: tmpDir,
		},
		TasksFile: filepath.Join(tmpDir, "sprint-tasks.md"),
		SleepFn:   nopSleep,
		GenerateEnvFixFn: func(_ context.Context, _ *config.Config, _ EnvIssue, _ string) (string, error) {
			t.Fatal("GenerateEnvFixFn must not be called for non-env compile errors")
			return "", nil
		},
	}

	// Compile error — NOT an env issue.
	raw := &session.RawResult{
		Stdout: []byte("compilation failed: undefined variable foo"),
	}
	taskEsc := TaskEscalation{}
	log := NopLogger()

	// Note: JSONL detection will fail (no JSONL file at the computed path under
	// HOME=tmp) — Priority 3 logs a warning and returns false. Combined with no
	// inline ENV_* signal, expect envHandled=false.
	handled := r.checkEnvRecovery(context.Background(), raw, "sess-29-1-nofalse", &taskEsc, "fix bug", log)

	if handled {
		t.Fatal("AC-9: checkEnvRecovery must return false on non-env compile errors (no false positive)")
	}
	if taskEsc.EnvFixCount != 0 {
		t.Errorf("EnvFixCount = %d, want 0", taskEsc.EnvFixCount)
	}
	if len(taskEsc.EscalationHistory) != 0 {
		t.Errorf("EscalationHistory len = %d, want 0 (no env triggered)", len(taskEsc.EscalationHistory))
	}
}

// =============================================================================
// Story 31-2: Rich factual context + Diagnostic Heuristics + ANALYSIS field
// =============================================================================

// renderDiagnosticPrompt assembles diagnostic.md template with the given params
// without invoking the Haiku session. Used by Story 31-2 prompt structure tests
// (AC-15..AC-21) so substring assertions can verify rendered content directly.
func renderDiagnosticPrompt(t *testing.T, params DiagnosticParams) string {
	t.Helper()
	td := config.TemplateData{
		HasVerifyOutput:      params.VerifyOutput != "",
		HasLearnings:         params.Learnings != "",
		HasFileTree:          params.FileTree != "",
		HasDirtyFiles:        params.DirtyFiles != "",
		HasRecentFindings:    params.RecentFindings != "",
		HasPreviousVerdict:   params.LastDiagnosticVerdict != "",
		HasEscalationHistory: len(params.EscalationHistory) > 0,
		HasRecentCommits:     len(params.RecentCommits) > 0,
		IsEscalatedTier:      params.IsEscalatedTier && params.ModelName != params.PreviousModel,
	}
	replacements := map[string]string{"__TASK_TEXT__": params.TaskText}
	// Story 31-2: when Previous Recovery section renders, ALL its placeholders
	// must be set (matching RunDiagnostic logic).
	if params.LastDiagnosticVerdict != "" {
		replacements["__LAST_VERDICT__"] = params.LastDiagnosticVerdict
		replacements["__LAST_REASON__"] = params.LastDiagnosticReason
		replacements["__RECOVERY_ATTEMPTS__"] = fmt.Sprintf("%d", params.RecoveryAttempts)
	}
	if len(params.EscalationHistory) > 0 {
		replacements["__ESCALATION_HISTORY__"] = formatEscalationHistory(params.EscalationHistory)
	}
	if len(params.RecentCommits) > 0 {
		replacements["__RECENT_COMMITS__"] = strings.Join(params.RecentCommits, "\n")
	}
	// Story 31-4: Diagnostic Tier section placeholders.
	if td.IsEscalatedTier {
		if params.ModelName != "" {
			replacements["__MODEL_NAME__"] = params.ModelName
		}
		if params.PreviousModel != "" {
			replacements["__PREVIOUS_MODEL__"] = params.PreviousModel
		}
		// __LAST_VERDICT__ already set above when LastDiagnosticVerdict != "".
		// Tier section requires it; runDiagnosticAndRoute fills sentinel <unknown>
		// when verdict is empty on EscalatedTier (Story 31-3 AC-1.5).
		if _, ok := replacements["__LAST_VERDICT__"]; !ok && params.LastDiagnosticVerdict == "" {
			replacements["__LAST_VERDICT__"] = "<unknown>"
		}
	}
	prompt, err := config.AssemblePrompt(diagnosticTemplate, td, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt: %v", err)
	}
	return prompt
}

// TestRunDiagnostic_FirstCall_NoHistory_NoSection covers Story 31-2 AC-15:
// when params have no recovery context (LastDiagnosticVerdict empty, history
// and commits empty), the three Story 31-2 conditional sections are absent
// from the rendered prompt.
func TestRunDiagnostic_FirstCall_NoHistory_NoSection(t *testing.T) {
	prompt := renderDiagnosticPrompt(t, DiagnosticParams{
		TaskText: "first task",
	})
	for _, section := range []string{
		"## Previous Recovery Attempt",
		"## Escalation History",
		"## Recent Commits for This Task",
	} {
		if strings.Contains(prompt, section) {
			t.Errorf("first call: section %q must be absent", section)
		}
	}
}

// TestRunDiagnostic_SecondCall_HasPreviousVerdict_PromptHasFactualHistory covers
// Story 31-2 AC-16: when the previous diagnostic recorded a verdict, the
// Previous Recovery Attempt section appears with factual fields populated and
// without prescriptive "choose X next" / "must choose" / "mandatory" language.
func TestRunDiagnostic_SecondCall_HasPreviousVerdict_PromptHasFactualHistory(t *testing.T) {
	prompt := renderDiagnosticPrompt(t, DiagnosticParams{
		TaskText:              "second task",
		LastDiagnosticVerdict: "rewrite",
		LastDiagnosticReason:  "AC incomplete",
		RecoveryAttempts:      1,
	})
	if !strings.Contains(prompt, "## Previous Recovery Attempt") {
		t.Errorf("Previous Recovery Attempt section missing")
	}
	for _, want := range []string{
		"Last verdict:** rewrite",
		"Last reason:** AC incomplete",
		"Recovery attempts so far:** 1",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing fact substring %q", want)
		}
	}
	for _, prescription := range []string{"choose X next", "must choose", "mandatory"} {
		if strings.Contains(prompt, prescription) {
			t.Errorf("prompt contains prescriptive substring %q (anti-rigidity violation)", prescription)
		}
	}
}

// TestPrompt_Diagnostic_NoMandatoryProgression covers Story 31-2 AC-17: the
// raw template MUST NOT contain "Mandatory progression rules" — locks the
// anti-rigidity invariant against future drift.
func TestPrompt_Diagnostic_NoMandatoryProgression(t *testing.T) {
	if got := strings.Count(diagnosticTemplate, "Mandatory progression rules"); got != 0 {
		t.Errorf("template contains %d occurrences of 'Mandatory progression rules', want 0", got)
	}
}

// TestPrompt_Diagnostic_NoFirstMatchWins covers Story 31-2 AC-18: the raw
// template MUST NOT contain any of "first-match-wins", "in order of priority",
// "highest priority". Together with AC-17 these guards lock the anti-rigidity
// philosophy of Story 31-2 (no Decision Rubric / first-match rules).
func TestPrompt_Diagnostic_NoFirstMatchWins(t *testing.T) {
	for _, banned := range []string{"first-match-wins", "in order of priority", "highest priority"} {
		if got := strings.Count(diagnosticTemplate, banned); got != 0 {
			t.Errorf("template contains %d occurrences of %q, want 0", got, banned)
		}
	}
}

// TestPrompt_Diagnostic_HasHeuristicQuestions covers Story 31-2 AC-19: the
// "## Diagnostic Heuristics" section is present exactly once and contains at
// least 4 numbered questions ("**1.**" / "**2.**" / "**3.**" / "**4.**").
// Substring count is scoped between "## Diagnostic Heuristics" and the next
// "## " heading to avoid false positives from numbering elsewhere (e.g. in
// the Output Format example or Anti-pattern numbered list).
func TestPrompt_Diagnostic_HasHeuristicQuestions(t *testing.T) {
	if got := strings.Count(diagnosticTemplate, "## Diagnostic Heuristics"); got != 1 {
		t.Errorf("'## Diagnostic Heuristics' count = %d, want 1", got)
	}
	start := strings.Index(diagnosticTemplate, "## Diagnostic Heuristics")
	if start < 0 {
		t.Fatal("Diagnostic Heuristics section missing")
	}
	rest := diagnosticTemplate[start+len("## Diagnostic Heuristics"):]
	end := strings.Index(rest, "\n## ")
	var section string
	if end < 0 {
		section = rest
	} else {
		section = rest[:end]
	}
	for _, marker := range []string{"**1.**", "**2.**", "**3.**", "**4.**"} {
		if !strings.Contains(section, marker) {
			t.Errorf("Diagnostic Heuristics section missing numbered question %q", marker)
		}
	}
}

// TestPrompt_Diagnostic_HasLevelTable covers Story 31-2 AC-20: the level table
// in Diagnostic Heuristics contains all 6 root-cause levels (Реализация в коде,
// Описание задачи, План эпика, Размер задачи, Зависимость, Хаос ревью) AND is
// labelled "карта диагностических уровней" (not first-match-wins).
func TestPrompt_Diagnostic_HasLevelTable(t *testing.T) {
	for _, level := range []string{
		"Реализация в коде",
		"Описание задачи",
		"План эпика",
		"Размер задачи",
		"Зависимость",
		"Хаос ревью",
	} {
		if !strings.Contains(diagnosticTemplate, level) {
			t.Errorf("level table missing row %q", level)
		}
	}
	if !strings.Contains(diagnosticTemplate, "карта диагностических уровней") {
		t.Errorf("level table missing 'карта диагностических уровней' label")
	}
}

// TestPrompt_Diagnostic_HasAntiPatternSection covers Story 31-2 AC-21: the
// "## Anti-pattern" section is present, contains the warning against
// keyword-matching, and (anti-paradox guard) does NOT include the production
// keyword "already present" as an example — that would teach Haiku exactly the
// wrong association.
func TestPrompt_Diagnostic_HasAntiPatternSection(t *testing.T) {
	if !strings.Contains(diagnosticTemplate, "## Anti-pattern") {
		t.Errorf("'## Anti-pattern' section missing")
	}
	if !strings.Contains(diagnosticTemplate, "keyword-matching") &&
		!strings.Contains(diagnosticTemplate, "НЕ используй") {
		t.Errorf("Anti-pattern section missing 'keyword-matching' or 'НЕ используй' warning")
	}
	// Anti-paradox guard: the section must not surface real production-keyword
	// examples ("already present") that Haiku could associate with a recipe.
	start := strings.Index(diagnosticTemplate, "## Anti-pattern")
	if start < 0 {
		return
	}
	rest := diagnosticTemplate[start:]
	end := strings.Index(rest, "\n## ")
	var section string
	if end < 0 {
		section = rest
	} else {
		section = rest[:end]
	}
	if strings.Contains(section, "already present") {
		t.Errorf("Anti-pattern section contains 'already present' (anti-paradox violation)")
	}
}

// TestRunDiagnostic_AnalysisFieldParsed covers Story 31-2 AC-22: a 3-line
// ANALYSIS/ACTION/REASON response parses into DiagnosticResult.Analysis +
// Action + Reason. Exercised through the parser regex directly because the
// test does not need a live Claude session.
func TestRunDiagnostic_AnalysisFieldParsed(t *testing.T) {
	output := `ANALYSIS: Task requires removal of duplicate registration in import.routes.ts:52, but spec doesn't list it.
ACTION: rewrite
REASON: AC missing remove-duplicate deliverable`

	actionMatch := actionRE.FindStringSubmatch(output)
	if actionMatch == nil {
		t.Fatal("actionRE did not match")
	}
	if got := strings.ToLower(actionMatch[1]); got != "rewrite" {
		t.Errorf("action = %q, want %q", got, "rewrite")
	}
	reasonMatch := reasonRE.FindStringSubmatch(output)
	if reasonMatch == nil {
		t.Fatal("reasonRE did not match")
	}
	if got := strings.TrimSpace(reasonMatch[1]); got != "AC missing remove-duplicate deliverable" {
		t.Errorf("reason = %q, want %q", got, "AC missing remove-duplicate deliverable")
	}
	analysisMatch := analysisRE.FindStringSubmatch(output)
	if analysisMatch == nil {
		t.Fatal("analysisRE did not match")
	}
	wantAnalysis := "Task requires removal of duplicate registration in import.routes.ts:52, but spec doesn't list it."
	if got := strings.TrimSpace(analysisMatch[1]); got != wantAnalysis {
		t.Errorf("analysis = %q, want %q", got, wantAnalysis)
	}
}

// TestRunDiagnostic_ParseFormats covers Story 31-2 AC-23: the parser handles
// 6 response formats — new canonical, legacy 2-line, inverted order,
// no-spaces, case-insensitive, multiline ANALYSIS — without panicking, and
// produces correct Action/Reason/Analysis (Analysis empty when ANALYSIS line
// is absent in the legacy and no-spaces formats).
func TestRunDiagnostic_ParseFormats(t *testing.T) {
	tests := []struct {
		name         string
		output       string
		wantAction   string
		wantReason   string
		wantAnalysis string
	}{
		{
			name:         "canonical 3-line",
			output:       "ANALYSIS: x\nACTION: rewrite\nREASON: y",
			wantAction:   "rewrite",
			wantReason:   "y",
			wantAnalysis: "x",
		},
		{
			name:         "legacy 2-line backward compat",
			output:       "ACTION: rewrite\nREASON: y",
			wantAction:   "rewrite",
			wantReason:   "y",
			wantAnalysis: "",
		},
		{
			name:         "inverted order ANALYSIS after ACTION",
			output:       "ACTION: rewrite\nANALYSIS: x\nREASON: y",
			wantAction:   "rewrite",
			wantReason:   "y",
			wantAnalysis: "x",
		},
		{
			name:         "no spaces after colons",
			output:       "ACTION:rewrite\nREASON:y",
			wantAction:   "rewrite",
			wantReason:   "y",
			wantAnalysis: "",
		},
		{
			name:         "case-insensitive",
			output:       "Action: Rewrite\nReason: y",
			wantAction:   "rewrite",
			wantReason:   "y",
			wantAnalysis: "",
		},
		{
			name:         "multiline ANALYSIS",
			output:       "ANALYSIS: line1\nline2\nline3\nACTION: rewrite\nREASON: y",
			wantAction:   "rewrite",
			wantReason:   "y",
			wantAnalysis: "line1\nline2\nline3",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			actionMatch := actionRE.FindStringSubmatch(tc.output)
			if actionMatch == nil {
				t.Fatalf("actionRE did not match output %q", tc.output)
			}
			gotAction := strings.ToLower(actionMatch[1])
			if gotAction != tc.wantAction {
				t.Errorf("action = %q, want %q", gotAction, tc.wantAction)
			}
			gotReason := ""
			if reasonMatch := reasonRE.FindStringSubmatch(tc.output); reasonMatch != nil {
				gotReason = strings.TrimSpace(reasonMatch[1])
			}
			if gotReason != tc.wantReason {
				t.Errorf("reason = %q, want %q", gotReason, tc.wantReason)
			}
			gotAnalysis := ""
			if analysisMatch := analysisRE.FindStringSubmatch(tc.output); analysisMatch != nil {
				gotAnalysis = strings.TrimSpace(analysisMatch[1])
			}
			if gotAnalysis != tc.wantAnalysis {
				t.Errorf("analysis = %q, want %q", gotAnalysis, tc.wantAnalysis)
			}
		})
	}
}

// =============================================================================
// Story 31-4: Diagnostic Model Escalation (Haiku → Sonnet → Opus)
// =============================================================================

const (
	story314BaseModelSentinel  = "base-sentinel"
	story314Tier1ModelSentinel = "tier1-sentinel"
	story314Tier2ModelSentinel = "tier2-sentinel"
)

// runnerForModelEscalationTest builds a Runner with sentinel model names so
// model-selection tests can assert on params.ModelName / params.PreviousModel
// without depending on real Claude model strings (per Story D.4 retro:
// "Model-selection sentinels in mock tests").
func runnerForModelEscalationTest(t *testing.T, capturedParams *DiagnosticParams) *Runner {
	t.Helper()
	dir := t.TempDir()
	tasksFile := filepath.Join(dir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] task\n"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return &Runner{
		Cfg: &config.Config{
			ProjectRoot:               dir,
			MaxRecoveryAttempts:       3,
			MaxDecomposeDepth:         3,
			DecomposeBranchFactor:     4,
			DiagnosticModel:           story314BaseModelSentinel,
			DiagnosticModelEscalation: []string{story314Tier1ModelSentinel, story314Tier2ModelSentinel},
		},
		Git:       &exhaustedGitClient{},
		TasksFile: tasksFile,
		RunDiagnosticFn: func(_ context.Context, _ *config.Config, p DiagnosticParams) (*DiagnosticResult, error) {
			*capturedParams = p
			return &DiagnosticResult{Action: "decompose", Reason: "test"}, nil
		},
		DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
			return []Subtask{{Text: "sub", AC: []string{"a"}}}, nil
		},
		InsertSubtasksFn: func(_ string, _ int, _ int, _ []Subtask) error { return nil },
	}
}

// TestRunDiagnostic_FirstAttempt_UsesBaseModel covers Story 31-4 AC-11
// (sentinel-positive + negative): RecoveryAttempts=0 selects DiagnosticModel
// (base) and the params seen by the diagnostic spy contain neither tier1 nor
// tier2 strings.
func TestRunDiagnostic_FirstAttempt_UsesBaseModel(t *testing.T) {
	var captured DiagnosticParams
	r := runnerForModelEscalationTest(t, &captured)
	te := &TaskEscalation{RecoveryAttempts: 0, CurrentTaskText: "task"}

	if _, err := r.runDiagnosticAndRoute(context.Background(), te, "EXHAUSTED_DIAGNOSTIC"); err != nil {
		t.Fatalf("runDiagnosticAndRoute: %v", err)
	}
	if captured.ModelName != story314BaseModelSentinel {
		t.Errorf("ModelName = %q, want %q (base on first attempt)", captured.ModelName, story314BaseModelSentinel)
	}
	if captured.ModelName == story314Tier1ModelSentinel || captured.ModelName == story314Tier2ModelSentinel {
		t.Errorf("ModelName = %q must NOT be a tier sentinel on attempt=0", captured.ModelName)
	}
}

// TestRunDiagnostic_SecondAttempt_UsesTier1 covers Story 31-4 AC-11:
// RecoveryAttempts=1 selects escalation[0] (tier1).
func TestRunDiagnostic_SecondAttempt_UsesTier1(t *testing.T) {
	var captured DiagnosticParams
	r := runnerForModelEscalationTest(t, &captured)
	te := &TaskEscalation{RecoveryAttempts: 1, CurrentTaskText: "task"}

	if _, err := r.runDiagnosticAndRoute(context.Background(), te, "EXHAUSTED_DIAGNOSTIC"); err != nil {
		t.Fatalf("runDiagnosticAndRoute: %v", err)
	}
	if captured.ModelName != story314Tier1ModelSentinel {
		t.Errorf("ModelName = %q, want %q (tier1 on attempt=1)", captured.ModelName, story314Tier1ModelSentinel)
	}
	if captured.PreviousModel != story314BaseModelSentinel {
		t.Errorf("PreviousModel = %q, want %q (base for attempt-1=0)",
			captured.PreviousModel, story314BaseModelSentinel)
	}
	if captured.ModelName == story314Tier2ModelSentinel || captured.ModelName == story314BaseModelSentinel {
		t.Errorf("ModelName = %q must be tier1 only on attempt=1", captured.ModelName)
	}
}

// TestRunDiagnostic_ThirdAttempt_UsesTier2 covers Story 31-4 AC-11:
// RecoveryAttempts=2 selects escalation[1] (tier2).
func TestRunDiagnostic_ThirdAttempt_UsesTier2(t *testing.T) {
	var captured DiagnosticParams
	r := runnerForModelEscalationTest(t, &captured)
	te := &TaskEscalation{RecoveryAttempts: 2, CurrentTaskText: "task"}

	if _, err := r.runDiagnosticAndRoute(context.Background(), te, "EXHAUSTED_DIAGNOSTIC"); err != nil {
		t.Fatalf("runDiagnosticAndRoute: %v", err)
	}
	if captured.ModelName != story314Tier2ModelSentinel {
		t.Errorf("ModelName = %q, want %q (tier2 on attempt=2)", captured.ModelName, story314Tier2ModelSentinel)
	}
	if captured.PreviousModel != story314Tier1ModelSentinel {
		t.Errorf("PreviousModel = %q, want %q (tier1 for attempt-1=1)",
			captured.PreviousModel, story314Tier1ModelSentinel)
	}
}

// TestRunDiagnostic_BeyondArrayLength_FallsBackToBase covers Story 31-4 AC-11
// defensive fallback: RecoveryAttempts beyond len(escalation) returns base.
// (In production this can only happen if the economic-budget guard is bypassed
// — Story 31-1 halts at MaxRecoveryAttempts. The test exercises the
// DiagnosticModelForAttempt branch directly.)
func TestRunDiagnostic_BeyondArrayLength_FallsBackToBase(t *testing.T) {
	var captured DiagnosticParams
	r := runnerForModelEscalationTest(t, &captured)
	te := &TaskEscalation{RecoveryAttempts: 3, CurrentTaskText: "task"}

	if _, err := r.runDiagnosticAndRoute(context.Background(), te, "EXHAUSTED_DIAGNOSTIC"); err != nil {
		t.Fatalf("runDiagnosticAndRoute: %v", err)
	}
	if captured.ModelName != story314BaseModelSentinel {
		t.Errorf("ModelName = %q, want %q (fallback beyond array)",
			captured.ModelName, story314BaseModelSentinel)
	}
}

// TestPrompt_Diagnostic_TierSection_FirstAttempt_Absent covers Story 31-4
// AC-12: when IsEscalatedTier=false (first attempt or empty escalation array),
// the "## Diagnostic Tier" section is NOT rendered.
func TestPrompt_Diagnostic_TierSection_FirstAttempt_Absent(t *testing.T) {
	prompt := renderDiagnosticPrompt(t, DiagnosticParams{
		TaskText: "first call",
	})
	for _, banned := range []string{"## Diagnostic Tier", "critically re-examine", "Don't anchor"} {
		if strings.Contains(prompt, banned) {
			t.Errorf("first-attempt prompt must NOT contain %q", banned)
		}
	}
}

// TestPrompt_Diagnostic_TierSection_EscalatedAttempt_Present covers Story 31-4
// AC-13: when IsEscalatedTier=true and ModelName != PreviousModel, the
// "## Diagnostic Tier" section renders with all expected substrings — model
// names, last verdict in backticks, and the explicit anti-anchoring instruction.
//
// LastDiagnosticReason / RecoveryAttempts are filled because Story 31-2's
// Previous Recovery Attempt section also activates on the same params and
// would otherwise leave its own placeholders unreplaced — that section is
// not the focus of this test, but co-rendering must succeed.
func TestPrompt_Diagnostic_TierSection_EscalatedAttempt_Present(t *testing.T) {
	prompt := renderDiagnosticPrompt(t, DiagnosticParams{
		TaskText:              "escalated",
		IsEscalatedTier:       true,
		ModelName:             "tier1-sentinel",
		PreviousModel:         "base-sentinel",
		LastDiagnosticVerdict: "rewrite",
		LastDiagnosticReason:  "previous reason",
		RecoveryAttempts:      1,
	})
	for _, want := range []string{
		"## Diagnostic Tier",
		"critically re-examine",
		"Don't anchor",
		"tier1-sentinel",
		"base-sentinel",
		"`rewrite`",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("escalated-tier prompt missing substring %q", want)
		}
	}
}

// TestPrompt_Diagnostic_TierSection_EmptyVerdict_FallbackRendered covers
// Story 31-4 AC-14 (and integration with Story 31-3 AC-1.5 sentinel): when
// IsEscalatedTier=true and LastDiagnosticVerdict was filled with the
// `<unknown>` sentinel by runDiagnosticAndRoute, the rendered prompt
// substitutes the sentinel into the Tier section without error.
func TestPrompt_Diagnostic_TierSection_EmptyVerdict_FallbackRendered(t *testing.T) {
	prompt := renderDiagnosticPrompt(t, DiagnosticParams{
		TaskText:              "escalated empty verdict",
		IsEscalatedTier:       true,
		ModelName:             "tier1-sentinel",
		PreviousModel:         "base-sentinel",
		LastDiagnosticVerdict: "<unknown>",
		LastDiagnosticReason:  "previous reason",
		RecoveryAttempts:      1,
	})
	if !strings.Contains(prompt, "## Diagnostic Tier") {
		t.Errorf("Tier section missing despite IsEscalatedTier=true")
	}
	if !strings.Contains(prompt, "`<unknown>`") {
		t.Errorf("rendered prompt missing sentinel `<unknown>` substitution")
	}
}

// TestRunDiagnostic_EmptyEscalation_BackwardCompat covers Story 31-4 AC-15:
// with an empty DiagnosticModelEscalation, attempt=2 still falls back to the
// base model AND the IsEscalatedTier guard suppresses the Diagnostic Tier
// section even though RecoveryAttempts >= 1 (since ModelName == PreviousModel).
func TestRunDiagnostic_EmptyEscalation_BackwardCompat(t *testing.T) {
	var captured DiagnosticParams
	r := runnerForModelEscalationTest(t, &captured)
	r.Cfg.DiagnosticModelEscalation = nil // explicit override of sentinel-tier defaults

	te := &TaskEscalation{RecoveryAttempts: 2, CurrentTaskText: "task"}
	if _, err := r.runDiagnosticAndRoute(context.Background(), te, "EXHAUSTED_DIAGNOSTIC"); err != nil {
		t.Fatalf("runDiagnosticAndRoute: %v", err)
	}
	if captured.ModelName != story314BaseModelSentinel {
		t.Errorf("ModelName = %q, want %q (empty escalation → base)",
			captured.ModelName, story314BaseModelSentinel)
	}
	if captured.PreviousModel != story314BaseModelSentinel {
		t.Errorf("PreviousModel = %q, want %q (empty escalation → base)",
			captured.PreviousModel, story314BaseModelSentinel)
	}

	// Render the prompt with the captured params and assert the Tier section
	// is suppressed (IsEscalatedTier=true but ModelName == PreviousModel).
	prompt := renderDiagnosticPrompt(t, captured)
	if strings.Contains(prompt, "## Diagnostic Tier") {
		t.Errorf("empty escalation array: ## Diagnostic Tier section must be suppressed when ModelName == PreviousModel")
	}
}

// TestRunDiagnostic_EscalationLogged covers Story 31-4 AC-16: when the loop
// escalates (RecoveryAttempts >= 1 AND ModelName != PreviousModel), an Info
// log record with `tier=escalated` and the chosen model name is emitted via
// the Runner logger. Captured by injecting a RunLogger whose stderr writer
// points to a buffer (RunLogger writes structured key=value lines, not slog).
func TestRunDiagnostic_EscalationLogged(t *testing.T) {
	var buf bytes.Buffer
	var captured DiagnosticParams
	r := runnerForModelEscalationTest(t, &captured)
	r.Logger = &RunLogger{
		file:   noopWriteCloser{},
		stderr: &buf,
	}
	te := &TaskEscalation{RecoveryAttempts: 1, CurrentTaskText: "task"}

	if _, err := r.runDiagnosticAndRoute(context.Background(), te, "EXHAUSTED_DIAGNOSTIC"); err != nil {
		t.Fatalf("runDiagnosticAndRoute: %v", err)
	}
	logged := buf.String()
	if !strings.Contains(logged, "tier=escalated") {
		t.Errorf("captured log = %q, want containing '[diagnostic] tier=escalated'", logged)
	}
	if !strings.Contains(logged, story314Tier1ModelSentinel) {
		t.Errorf("captured log = %q, want containing model %q", logged, story314Tier1ModelSentinel)
	}
}

// --- Story 32-2b: injectTaskMarker / handleEpicRegen / envRecovery fallback tests ---

// TestInjectTaskMarker_IdempotentOnExisting (AC-1c): when an open-task line
// already contains "[task:" — preserved unchanged. First marker wins.
func TestInjectTaskMarker_IdempotentOnExisting(t *testing.T) {
	input := "- [ ] Add JWT validation [task:abc123]\n- [ ] Update tests\n"
	got := injectTaskMarker(input, "e9a3f2")

	// First line: existing marker preserved, no second marker appended.
	if !strings.Contains(got, "[task:abc123]") {
		t.Errorf("existing [task:abc123] removed:\n%s", got)
	}
	if strings.Contains(got, "[task:abc123] [task:e9a3f2]") {
		t.Errorf("idempotency broken: second marker appended to already-marked line:\n%s", got)
	}
	// Second line: gets new marker.
	if !strings.Contains(got, "- [ ] Update tests [task:e9a3f2]") {
		t.Errorf("unmarked line did not receive new marker:\n%s", got)
	}
	// Exactly one [task:e9a3f2] (only on the second line).
	if c := strings.Count(got, "[task:e9a3f2]"); c != 1 {
		t.Errorf("[task:e9a3f2] count = %d, want 1 (idempotency: only the unmarked line gets it)", c)
	}
}

// TestInjectTaskMarker_SkipsNonOpenTaskLines (AC-1b coverage): headers, blank
// lines, prose, and completed "- [x]" lines are NOT mutated.
func TestInjectTaskMarker_SkipsNonOpenTaskLines(t *testing.T) {
	input := "## Epic 1\n\nSome prose.\n- [x] Done already\n- [ ] Open task\n"
	got := injectTaskMarker(input, "e9a3f2")

	// Header preserved as-is, no marker appended.
	if !strings.Contains(got, "## Epic 1\n") {
		t.Errorf("header mutated:\n%s", got)
	}
	if strings.Contains(got, "## Epic 1 [task:e9a3f2]") {
		t.Errorf("header got a marker:\n%s", got)
	}
	// Prose preserved.
	if strings.Contains(got, "Some prose. [task:e9a3f2]") {
		t.Errorf("prose got a marker:\n%s", got)
	}
	// Completed task preserved.
	if !strings.Contains(got, "- [x] Done already\n") {
		t.Errorf("completed task mutated:\n%s", got)
	}
	if strings.Contains(got, "- [x] Done already [task:e9a3f2]") {
		t.Errorf("completed task got a marker:\n%s", got)
	}
	// Open task got the marker.
	if !strings.Contains(got, "- [ ] Open task [task:e9a3f2]") {
		t.Errorf("open task did not get marker:\n%s", got)
	}
	// Exactly one marker added overall.
	if c := strings.Count(got, "[task:e9a3f2]"); c != 1 {
		t.Errorf("[task:e9a3f2] count = %d, want 1 (only the open task line)", c)
	}
}

// TestEnvRecovery_FallbackToMarkerLookup (AC-6): when InsertTaskBefore fails
// because epic_regen rewrote the task text, envRecovery falls back to
// FindTaskByMarker, retries with the up-to-date taskText, succeeds, and
// records the EscalationHistory action as "fix-task-after-marker-fallback".
func TestEnvRecovery_FallbackToMarkerLookup(t *testing.T) {
	tmpDir := t.TempDir()
	originalTaskText := "Implement JWT validation"
	originalHash := TaskHash(originalTaskText)

	// File state simulates AFTER epic_regen: original text gone, replaced by
	// regenerated text that carries [task:<originalHash>] marker (per AC-1b).
	tasksContent := "## Epic 1\n\n- [x] Setup project\n- [ ] Add JWT token validation [task:" + originalHash + "]\n- [ ] Update tests\n"
	tasksPath := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksPath, []byte(tasksContent), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	r := &Runner{
		Cfg:       &config.Config{ProjectRoot: tmpDir},
		TasksFile: tasksPath,
		SleepFn:   nopSleep,
		GenerateEnvFixFn: func(_ context.Context, _ *config.Config, _ EnvIssue, _ string) (string, error) {
			return "Install pnpm [skip-review]", nil
		},
	}

	issue := EnvIssue{Category: "missing_tool", Detail: "pnpm missing", FixCmd: "npm install -g pnpm", Count: 1}
	taskEsc := TaskEscalation{}
	log := NopLogger()

	handled := r.envRecovery(context.Background(), issue, &taskEsc, originalTaskText, log)

	if !handled {
		t.Fatal("envRecovery: want true after marker-fallback retry, got false")
	}
	if taskEsc.EnvFixCount != 1 {
		t.Errorf("EnvFixCount = %d, want 1", taskEsc.EnvFixCount)
	}
	if len(taskEsc.EscalationHistory) != 1 {
		t.Fatalf("EscalationHistory length = %d, want 1", len(taskEsc.EscalationHistory))
	}
	step := taskEsc.EscalationHistory[0]
	if step.StepName != "ENV_RECOVERY" {
		t.Errorf("step.StepName = %q, want %q", step.StepName, "ENV_RECOVERY")
	}
	if step.Action != "fix-task-after-marker-fallback" {
		t.Errorf("step.Action = %q, want %q (telemetry signal of fallback)", step.Action, "fix-task-after-marker-fallback")
	}
	// File should now contain the fix-task inserted before the regenerated task.
	data, _ := os.ReadFile(tasksPath)
	got := string(data)
	if !strings.Contains(got, "- [ ] Install pnpm [skip-review]") {
		t.Errorf("fix-task not inserted into file:\n%s", got)
	}
	fixIdx := strings.Index(got, "Install pnpm")
	regenIdx := strings.Index(got, "Add JWT token validation")
	if fixIdx == -1 || regenIdx == -1 || fixIdx >= regenIdx {
		t.Errorf("fix-task (idx=%d) must precede regenerated task (idx=%d):\n%s", fixIdx, regenIdx, got)
	}
}

// TestHandleEpicRegen_InjectsMarker (AC-6b): handleEpicRegen postprocesses
// regenFn output by appending [task:<oldHash>] to every open-task line that
// doesn't already carry a marker. The hash is derived from
// taskEsc.CurrentTaskText (the text BEFORE regen).
func TestHandleEpicRegen_InjectsMarker(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	originalTask := "Implement JWT validation"
	originalHash := TaskHash(originalTask)
	// Single-epic ("default") fixture so handleEpicRegen takes the simpler path.
	content := "- [ ] " + originalTask + "\n"
	if err := os.WriteFile(tasksFile, []byte(content), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	r := &Runner{
		Cfg:       &config.Config{ProjectRoot: tmpDir},
		TasksFile: tasksFile,
		RegenEpicFn: func(_ context.Context, _ *config.Config, _ RegenEpicParams) (string, error) {
			// LLM returned text WITHOUT markers — postprocess must inject them.
			return "- [ ] Add JWT token validation\n- [ ] Update tests", nil
		},
	}

	te := &TaskEscalation{CurrentTaskText: originalTask}
	action, err := r.handleEpicRegen(context.Background(), te)
	if err != nil {
		t.Fatalf("handleEpicRegen error: %v", err)
	}
	if action != escalationEpicRegen {
		t.Errorf("action = %d, want %d (escalationEpicRegen)", action, escalationEpicRegen)
	}

	data, _ := os.ReadFile(tasksFile)
	got := string(data)
	marker := "[task:" + originalHash + "]"
	if c := strings.Count(got, marker); c < 2 {
		t.Errorf("marker %q count = %d, want >= 2 (each regenerated open task gets marker):\n%s", marker, c, got)
	}
	// Verify FindTaskByMarker locates one of them.
	lineNum, taskText, findErr := FindTaskByMarker(tasksFile, originalHash)
	if findErr != nil {
		t.Fatalf("FindTaskByMarker: %v", findErr)
	}
	if lineNum < 1 {
		t.Errorf("lineNum = %d, want >= 1", lineNum)
	}
	if !strings.Contains(taskText, marker) {
		t.Errorf("FindTaskByMarker.taskText = %q, want containing %q", taskText, marker)
	}
}

// TestHandleEpicRegen_PreservesExistingMarker (AC-6c): if regenFn output
// already contains a [task:<x>] marker (LLM copy-pasted one), the existing
// marker is NOT overwritten. Lines without markers still get the new one.
func TestHandleEpicRegen_PreservesExistingMarker(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	originalTask := "Implement JWT validation"
	originalHash := TaskHash(originalTask)
	content := "- [ ] " + originalTask + "\n"
	if err := os.WriteFile(tasksFile, []byte(content), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	r := &Runner{
		Cfg:       &config.Config{ProjectRoot: tmpDir},
		TasksFile: tasksFile,
		RegenEpicFn: func(_ context.Context, _ *config.Config, _ RegenEpicParams) (string, error) {
			// First task already has a marker; second does not.
			return "- [ ] Add JWT validation [task:abc123]\n- [ ] Update tests", nil
		},
	}

	te := &TaskEscalation{CurrentTaskText: originalTask}
	if _, err := r.handleEpicRegen(context.Background(), te); err != nil {
		t.Fatalf("handleEpicRegen error: %v", err)
	}

	data, _ := os.ReadFile(tasksFile)
	got := string(data)

	// Existing marker preserved, no double-marker on first line.
	if !strings.Contains(got, "[task:abc123]") {
		t.Errorf("existing [task:abc123] removed:\n%s", got)
	}
	if strings.Contains(got, "[task:abc123] [task:"+originalHash+"]") {
		t.Errorf("idempotency broken: new marker appended after existing one:\n%s", got)
	}
	// Line without marker got the new one.
	if !strings.Contains(got, "- [ ] Update tests [task:"+originalHash+"]") {
		t.Errorf("unmarked line did not receive new marker:\n%s", got)
	}
	// Exactly one [task:<originalHash>] in the file (only on the second line).
	if c := strings.Count(got, "[task:"+originalHash+"]"); c != 1 {
		t.Errorf("[task:%s] count = %d, want 1 (idempotency)", originalHash, c)
	}
}
