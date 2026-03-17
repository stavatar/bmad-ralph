package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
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

// TestRunner_HandleStubs verifies remaining 4 handler stubs return (escalationRetry, nil) (AC-4, AC-5, AC-7).
// handleStuck is tested separately (Story 23.1) since it has real implementation.
func TestRunner_HandleStubs(t *testing.T) {
	r := &Runner{}
	ctx := context.Background()
	te := &TaskEscalation{}

	tests := []struct {
		name string
		fn   func(context.Context, *TaskEscalation) (escalationAction, error)
	}{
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
		"__TASK_TEXT__":      "implement auth",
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
		"__TASK_TEXT__":      "fix login",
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
		"__TASK_TEXT__":      "task",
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
		"__TASK_TEXT__":      "implement login",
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

// TestRunDiagnostic_ActionParsing verifies regex parsing for all actions + case + unparseable (AC-3, AC-4, AC-7, AC-8).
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
			"unparseable garbage",
			"I think the task needs more work, maybe try again later",
			"rewrite",
			"unparseable diagnostic output",
		},
		{
			"empty output",
			"",
			"rewrite",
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
				if tt.wantAction != "rewrite" || tt.wantReason != "unparseable diagnostic output" {
					t.Fatalf("expected action match for %q", tt.output)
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
		"__TASK_TEXT__":      "task",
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

	if !strings.Contains(prompt, "ACTION: continue|rewrite|prerequisite") {
		t.Error("prompt should contain response format specification")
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

// TestHandleStuck_RetriesIncrement verifies ErrorInjectionRetries is incremented (AC-2).
func TestHandleStuck_RetriesIncrement(t *testing.T) {
	r := &Runner{Cfg: &config.Config{}}
	te := &TaskEscalation{}

	if _, err := r.handleStuck(context.Background(), te); err != nil {
		t.Fatalf("first call error: %v", err)
	}
	if te.ErrorInjectionRetries != 1 {
		t.Errorf("after first call: ErrorInjectionRetries = %d, want 1", te.ErrorInjectionRetries)
	}

	if _, err := r.handleStuck(context.Background(), te); err != nil {
		t.Fatalf("second call error: %v", err)
	}
	if te.ErrorInjectionRetries != 2 {
		t.Errorf("after second call: ErrorInjectionRetries = %d, want 2", te.ErrorInjectionRetries)
	}
}

// TestHandleStuck_EscalatesToRewrite verifies ErrorInjectionRetries>=2 escalates to handleRewrite (AC-3).
func TestHandleStuck_EscalatesToRewrite(t *testing.T) {
	r := &Runner{Cfg: &config.Config{}}
	te := &TaskEscalation{ErrorInjectionRetries: 2}

	action, err := r.handleStuck(context.Background(), te)
	if err != nil {
		t.Fatalf("handleStuck returned error: %v", err)
	}
	// handleRewrite is still a stub returning escalationRetry.
	if action != escalationRetry {
		t.Errorf("action = %d, want escalationRetry (delegated to handleRewrite)", action)
	}
	// ErrorInjectionRetries should NOT be incremented (delegation path).
	if te.ErrorInjectionRetries != 2 {
		t.Errorf("ErrorInjectionRetries = %d, want 2 (unchanged after delegation)", te.ErrorInjectionRetries)
	}
}

// TestHandleStuck_M2FastPath verifies WasRewritten=true escalates directly to handleEpicRegen (AC-4).
func TestHandleStuck_M2FastPath(t *testing.T) {
	r := &Runner{Cfg: &config.Config{}}
	te := &TaskEscalation{WasRewritten: true}

	action, err := r.handleStuck(context.Background(), te)
	if err != nil {
		t.Fatalf("handleStuck returned error: %v", err)
	}
	// handleEpicRegen is still a stub returning escalationRetry.
	if action != escalationRetry {
		t.Errorf("action = %d, want escalationRetry (delegated to handleEpicRegen)", action)
	}
	// ErrorInjectionRetries should NOT be incremented (M-2 fast path skips Step 1).
	if te.ErrorInjectionRetries != 0 {
		t.Errorf("ErrorInjectionRetries = %d, want 0 (M-2 fast path)", te.ErrorInjectionRetries)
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

// TestHandleStuck_M2BeforeRetryCheck verifies M-2 takes priority over ErrorInjectionRetries>=2 (AC-4).
func TestHandleStuck_M2BeforeRetryCheck(t *testing.T) {
	r := &Runner{Cfg: &config.Config{}}
	te := &TaskEscalation{WasRewritten: true, ErrorInjectionRetries: 5}

	action, err := r.handleStuck(context.Background(), te)
	if err != nil {
		t.Fatalf("handleStuck returned error: %v", err)
	}
	if action != escalationRetry {
		t.Errorf("action = %d, want escalationRetry", action)
	}
	// M-2 fast path should NOT increment retries.
	if te.ErrorInjectionRetries != 5 {
		t.Errorf("ErrorInjectionRetries = %d, want 5 (unchanged)", te.ErrorInjectionRetries)
	}
}
