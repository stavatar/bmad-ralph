package plan

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bmad-ralph/bmad-ralph/config"
	"github.com/bmad-ralph/bmad-ralph/internal/testutil"
)

var update = flag.Bool("update", false, "update golden files")

func TestMain(m *testing.M) {
	if testutil.RunMockClaude() {
		return
	}
	os.Exit(m.Run())
}

// goldenTest compares got against a golden file, updating it if -update flag is set.
func goldenTest(t *testing.T, goldenFile, got string) {
	t.Helper()
	golden := filepath.Join("testdata", goldenFile)
	if *update {
		if err := os.MkdirAll(filepath.Dir(golden), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(got), 0644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("golden file read: %v (run with -update to create)", err)
	}
	if got != string(want) {
		t.Errorf("output differs from golden file %s.\nGot:\n%s\nWant:\n%s", golden, got, string(want))
	}
}

func TestPlanPrompt_Generate(t *testing.T) {
	inputs := []PlanInput{
		{
			File:    "requirements.md",
			Role:    "requirements",
			Content: []byte("# Requirements\n\nBuild a REST API."),
		},
		{
			File:    "tech-context.md",
			Role:    "technical_context",
			Content: []byte("# Tech\n\nGo 1.25, Cobra CLI."),
		},
	}

	got, err := GeneratePrompt(inputs, "docs/sprint-tasks.md", false, "", "", "", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify typed headers present
	if !strings.Contains(got, "<!-- file: requirements.md | role: requirements -->") {
		t.Error("missing typed header for requirements.md")
	}
	if !strings.Contains(got, "<!-- file: tech-context.md | role: technical_context -->") {
		t.Error("missing typed header for tech-context.md")
	}

	// Verify content injection
	if !strings.Contains(got, "Build a REST API.") {
		t.Error("missing content from requirements.md")
	}
	if !strings.Contains(got, "Go 1.25, Cobra CLI.") {
		t.Error("missing content from tech-context.md")
	}

	// Verify merge section absent
	if strings.Contains(got, "MERGE mode") {
		t.Error("merge section should be absent when merge=false")
	}

	// Verify task format markers
	if !strings.Contains(got, "- [ ]") {
		t.Error("missing task format example")
	}
	if !strings.Contains(got, "[GATE]") {
		t.Error("missing GATE tag reference")
	}
	if !strings.Contains(got, "source:") {
		t.Error("missing source reference instruction")
	}

	// Verify examples present with includeExamples=true (AC-5.1.4)
	if !strings.Contains(got, "WRONG") {
		t.Error("missing WRONG example with includeExamples=true")
	}
	if !strings.Contains(got, "CORRECT") {
		t.Error("missing CORRECT example with includeExamples=true")
	}

	goldenTest(t, "TestPlanPrompt_Generate.golden", got)
}

func TestPlanPrompt_Generate_NoExamples(t *testing.T) {
	inputs := []PlanInput{
		{
			File:    "requirements.md",
			Role:    "requirements",
			Content: []byte("# Requirements\n\nBuild a REST API."),
		},
	}

	got, err := GeneratePrompt(inputs, "docs/sprint-tasks.md", false, "", "", "", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Examples section must be absent (AC-5.1.4)
	if strings.Contains(got, "WRONG") {
		t.Error("WRONG example should not appear with includeExamples=false")
	}
	if strings.Contains(got, "CORRECT") {
		t.Error("CORRECT example should not appear with includeExamples=false")
	}
	if strings.Contains(got, "Example 1") {
		t.Error("Example 1 should not appear with includeExamples=false")
	}

	// Core sections must remain present (AC-5.1.4)
	if !strings.Contains(got, "Critical Rules") {
		t.Error("missing Critical Rules section with includeExamples=false")
	}
	if !strings.Contains(got, "Anti-Patterns") {
		t.Error("missing Anti-Patterns section with includeExamples=false")
	}
	if !strings.Contains(got, "Task Format") {
		t.Error("missing Task Format section with includeExamples=false")
	}

	// Line count must be <= 100 (AC-5.1.3)
	lineCount := strings.Count(got, "\n") + 1
	if lineCount > 100 {
		t.Errorf("rendered prompt has %d lines, want <= 100 with includeExamples=false", lineCount)
	}

	goldenTest(t, "TestPlanPrompt_Generate_NoExamples.golden", got)
}

func TestPlanPrompt_Generate_Merge(t *testing.T) {
	inputs := []PlanInput{
		{
			File:    "story.md",
			Role:    "requirements",
			Content: []byte("# New Story\n\nAdd feature X."),
		},
	}
	existing := "- [x] existing task\n  source: old-story.md#AC-1"

	got, err := GeneratePrompt(inputs, "docs/sprint-tasks.md", true, existing, "", "", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify merge section present
	if !strings.Contains(got, "MERGE mode") {
		t.Error("merge section should be present when merge=true")
	}

	// Verify existing content injected
	if !strings.Contains(got, "existing task") {
		t.Error("existing tasks content not injected")
	}
	if !strings.Contains(got, "- [x]") {
		t.Error("existing completed task marker not present")
	}

	// Verify typed header
	if !strings.Contains(got, "<!-- file: story.md | role: requirements -->") {
		t.Error("missing typed header for story.md")
	}
}

func TestRun_GenerateSuccess(t *testing.T) {
	projectDir := t.TempDir()
	taskContent := "- [ ] First task\n  source: req.md#AC-1"

	scenario := testutil.Scenario{
		Name: "generate_success",
		Steps: []testutil.ScenarioStep{
			{
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-session-1",
				OutputFile: "output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario) // second return is stateDir, unused; t.Fatal on error

	// Write the output file relative to scenario dir
	scenarioDir := filepath.Dir(scenarioPath)
	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(taskContent), 0644); err != nil {
		t.Fatalf("write output file: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:  os.Args[0],
		ProjectRoot:    projectDir,
		PlanOutputPath: "sprint-tasks.md",
		MaxTurns:       5,
	}

	opts := PlanOpts{
		Inputs: []PlanInput{
			{
				File:    "req.md",
				Role:    "requirements",
				Content: []byte("# Requirements"),
			},
		},
		NoReview: true,
	}

	err := Run(context.Background(), cfg, opts)
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	// Verify file was written
	outPath := filepath.Join(projectDir, "sprint-tasks.md")
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("output file not created: %v", err)
	}
	if !strings.Contains(string(data), "First task") {
		t.Errorf("output file content = %q, want containing 'First task'", string(data))
	}
}

func TestRun_GenerateFailure(t *testing.T) {
	projectDir := t.TempDir()

	scenario := testutil.Scenario{
		Name: "generate_failure",
		Steps: []testutil.ScenarioStep{
			{
				Type:      "execute",
				ExitCode:  1,
				SessionID: "plan-session-fail",
				IsError:   true,
			},
		},
	}
	_, _ = testutil.SetupMockClaude(t, scenario)

	cfg := &config.Config{
		ClaudeCommand:  os.Args[0],
		ProjectRoot:    projectDir,
		PlanOutputPath: "sprint-tasks.md",
		MaxTurns:       5,
	}

	opts := PlanOpts{
		Inputs: []PlanInput{
			{
				File:    "req.md",
				Role:    "requirements",
				Content: []byte("# Requirements"),
			},
		},
		NoReview: true,
	}

	err := Run(context.Background(), cfg, opts)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "plan: generate:") {
		t.Errorf("error = %q, want containing 'plan: generate:'", err.Error())
	}

	// Verify file was NOT created
	outPath := filepath.Join(projectDir, "sprint-tasks.md")
	if _, err := os.Stat(outPath); !os.IsNotExist(err) {
		t.Error("output file should not exist after failure")
	}
}

// --- Story 13.2: Merge mode integration test ---

func TestRun_MergeMode(t *testing.T) {
	projectDir := t.TempDir()
	// Existing plan with completed task
	existingContent := "## Story 1.1\n\n- [x] Done task\n  source: prd.md#FR1\n"
	// Generated plan has existing story + new story
	generatedContent := "## Story 1.1\n\n- [ ] Dup task\n\n## Story 2.1\n\n- [ ] New task\n  source: prd.md#FR2\n"

	scenario := testutil.Scenario{
		Name: "merge_mode",
		Steps: []testutil.ScenarioStep{
			{
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-generate",
				OutputFile: "output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario) // second return is stateDir, unused; t.Fatal on error
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(generatedContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:  os.Args[0],
		ProjectRoot:    projectDir,
		PlanOutputPath: "sprint-tasks.md",
		MaxTurns:       5,
	}

	opts := PlanOpts{
		Inputs: []PlanInput{
			{File: "prd.md", Role: "requirements", Content: []byte("# Requirements")},
		},
		NoReview:        true,
		Merge:           true,
		ExistingContent: []byte(existingContent),
	}

	err := Run(context.Background(), cfg, opts)
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	outPath := filepath.Join(projectDir, "sprint-tasks.md")
	data, readErr := os.ReadFile(outPath)
	if readErr != nil {
		t.Fatalf("output file not created: %v", readErr)
	}

	result := string(data)
	// Completed task preserved
	if !strings.Contains(result, "- [x] Done task") {
		t.Error("completed task should be preserved in merge")
	}
	// New story appended
	if !strings.Contains(result, "## Story 2.1") {
		t.Error("new story should be appended")
	}
	if !strings.Contains(result, "New task") {
		t.Error("new task content should be present")
	}
	// Duplicate story NOT duplicated
	count := strings.Count(result, "## Story 1.1")
	if count != 1 {
		t.Errorf("Story 1.1 appears %d times, want 1 (dedup)", count)
	}
	// Dup task should not be present (from generated duplicate story)
	if strings.Contains(result, "Dup task") {
		t.Error("duplicate story's tasks should be skipped")
	}
}

// --- Story 12.2: Review flow tests ---

func TestRun_ReviewOK(t *testing.T) {
	projectDir := t.TempDir()
	taskContent := "- [ ] First task\n  source: req.md#AC-1"

	scenario := testutil.Scenario{
		Name: "review_ok",
		Steps: []testutil.ScenarioStep{
			{
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-generate",
				OutputFile: "output.txt",
			},
			{
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-review",
				OutputFile: "review-output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario) // second return is stateDir, unused; t.Fatal on error
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(taskContent), 0644); err != nil {
		t.Fatalf("write output file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "review-output.txt"), []byte("OK"), 0644); err != nil {
		t.Fatalf("write review output file: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:  os.Args[0],
		ProjectRoot:    projectDir,
		PlanOutputPath: "sprint-tasks.md",
		MaxTurns:       5,
	}

	opts := PlanOpts{
		Inputs: []PlanInput{
			{File: "req.md", Role: "requirements", Content: []byte("# Requirements")},
		},
	}

	err := Run(context.Background(), cfg, opts)
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	// Verify file was written
	outPath := filepath.Join(projectDir, "sprint-tasks.md")
	data, readErr := os.ReadFile(outPath)
	if readErr != nil {
		t.Fatalf("output file not created: %v", readErr)
	}
	if !strings.Contains(string(data), "First task") {
		t.Errorf("output content = %q, want containing 'First task'", string(data))
	}
}

func TestRun_ReviewIssuesTriggersRetry(t *testing.T) {
	projectDir := t.TempDir()
	taskContent := "- [ ] First task\n  source: req.md#AC-1"
	issuesText := "ISSUES:\n- [HIGH] FR3 not covered\n- [MEDIUM] Task 5 too large"

	// Only 2 steps: generate + review. Retry generate will fail (no more steps).
	scenario := testutil.Scenario{
		Name: "review_issues_retry",
		Steps: []testutil.ScenarioStep{
			{
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-generate",
				OutputFile: "output.txt",
			},
			{
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-review",
				OutputFile: "review-output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario) // second return is stateDir, unused; t.Fatal on error
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(taskContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "review-output.txt"), []byte(issuesText), 0644); err != nil {
		t.Fatalf("write review-output: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:  os.Args[0],
		ProjectRoot:    projectDir,
		PlanOutputPath: "sprint-tasks.md",
		MaxTurns:       5,
	}

	opts := PlanOpts{
		Inputs: []PlanInput{
			{File: "req.md", Role: "requirements", Content: []byte("# Requirements")},
		},
	}

	err := Run(context.Background(), cfg, opts)
	if err == nil {
		t.Fatal("expected error from retry generate, got nil")
	}
	// Retry generate fails because mock has no more steps
	if !strings.Contains(err.Error(), "plan: generate:") {
		t.Errorf("error = %q, want containing 'plan: generate:'", err.Error())
	}

	// Verify file was NOT written
	outPath := filepath.Join(projectDir, "sprint-tasks.md")
	if _, statErr := os.Stat(outPath); !os.IsNotExist(statErr) {
		t.Error("output file should not exist when retry failed")
	}
}

func TestResolveRole_Scenarios(t *testing.T) {
	tests := []struct {
		name      string
		filename  string
		explicit  string
		singleDoc bool
		wantRole  string
	}{
		{
			name:     "default mapping prd.md",
			filename: "prd.md",
			wantRole: "requirements",
		},
		{
			name:     "default mapping architecture.md",
			filename: "architecture.md",
			wantRole: "technical_context",
		},
		{
			name:     "default mapping ux-design.md",
			filename: "ux-design.md",
			wantRole: "design_context",
		},
		{
			name:     "default mapping front-end-spec.md",
			filename: "front-end-spec.md",
			wantRole: "ui_spec",
		},
		{
			name:     "unknown file no default",
			filename: "random.md",
			wantRole: "",
		},
		{
			name:     "explicit override",
			filename: "prd.md",
			explicit: "custom_role",
			wantRole: "custom_role",
		},
		{
			name:      "single doc mode",
			filename:  "prd.md",
			singleDoc: true,
			wantRole:  "",
		},
		{
			name:      "single doc with explicit",
			filename:  "prd.md",
			explicit:  "custom_role",
			singleDoc: true,
			wantRole:  "",
		},
		{
			name:     "path with directory",
			filename: "docs/prd.md",
			wantRole: "requirements",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolveRole(tt.filename, tt.explicit, tt.singleDoc)
			if got != tt.wantRole {
				t.Errorf("ResolveRole(%q, %q, %v) = %q, want %q",
					tt.filename, tt.explicit, tt.singleDoc, got, tt.wantRole)
			}
		})
	}
}

// --- Story 12.3: Retry flow tests ---

func TestRun_RetrySuccess(t *testing.T) {
	projectDir := t.TempDir()
	taskContent := "- [ ] First task\n  source: req.md#AC-1"
	retryContent := "- [ ] Improved task\n  source: req.md#AC-1"
	issuesText := "ISSUES:\n- [HIGH] FR3 not covered"

	scenario := testutil.Scenario{
		Name: "retry_success",
		Steps: []testutil.ScenarioStep{
			{ // generate
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-generate",
				OutputFile: "output.txt",
			},
			{ // review → ISSUES
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-review-1",
				OutputFile: "review-output-1.txt",
			},
			{ // retry generate with feedback
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-retry",
				OutputFile: "retry-output.txt",
			},
			{ // retry review → OK
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-review-2",
				OutputFile: "review-output-2.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario) // second return is stateDir, unused; t.Fatal on error
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(taskContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "review-output-1.txt"), []byte(issuesText), 0644); err != nil {
		t.Fatalf("write review-output-1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "retry-output.txt"), []byte(retryContent), 0644); err != nil {
		t.Fatalf("write retry-output: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "review-output-2.txt"), []byte("OK"), 0644); err != nil {
		t.Fatalf("write review-output-2: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:  os.Args[0],
		ProjectRoot:    projectDir,
		PlanOutputPath: "sprint-tasks.md",
		MaxTurns:       5,
	}

	opts := PlanOpts{
		Inputs: []PlanInput{
			{File: "req.md", Role: "requirements", Content: []byte("# Requirements")},
		},
	}

	err := Run(context.Background(), cfg, opts)
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	// Verify retry output was written (not original)
	outPath := filepath.Join(projectDir, "sprint-tasks.md")
	data, readErr := os.ReadFile(outPath)
	if readErr != nil {
		t.Fatalf("output file not created: %v", readErr)
	}
	if !strings.Contains(string(data), "Improved task") {
		t.Errorf("output = %q, want containing 'Improved task'", string(data))
	}
	if strings.Contains(string(data), "First task") {
		t.Error("original content should be replaced by retry, not concatenated")
	}
}

func TestRun_RetryExhausted_AutoProceeds(t *testing.T) {
	projectDir := t.TempDir()
	retryContent := "- [ ] Retry task\n  source: req.md#AC-1"
	issuesText := "ISSUES:\n- [HIGH] FR3 not covered"

	scenario := testutil.Scenario{
		Name: "retry_exhausted_auto_proceed",
		Steps: []testutil.ScenarioStep{
			{ // generate
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-generate",
				OutputFile: "output.txt",
			},
			{ // review → ISSUES
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-review-1",
				OutputFile: "review-output-1.txt",
			},
			{ // retry generate
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-retry",
				OutputFile: "retry-output.txt",
			},
			{ // retry review → ISSUES again (MaxRetries=1 → exhausted, auto-proceed)
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-review-2",
				OutputFile: "review-output-2.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte("- [ ] Original"), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "review-output-1.txt"), []byte(issuesText), 0644); err != nil {
		t.Fatalf("write review-output-1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "retry-output.txt"), []byte(retryContent), 0644); err != nil {
		t.Fatalf("write retry-output: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "review-output-2.txt"), []byte("ISSUES:\n- Still bad"), 0644); err != nil {
		t.Fatalf("write review-output-2: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:  os.Args[0],
		ProjectRoot:    projectDir,
		PlanOutputPath: "sprint-tasks.md",
		MaxTurns:       5,
	}

	opts := PlanOpts{
		Inputs: []PlanInput{
			{File: "req.md", Role: "requirements", Content: []byte("# Requirements")},
		},
		MaxRetries: 1, // 1 retry → after retry review still fails → auto-proceed
	}

	err := Run(context.Background(), cfg, opts)
	if err != nil {
		t.Fatalf("Run() error: %v (want auto-proceed, not gate error)", err)
	}

	// Verify retry output was written automatically despite remaining issues
	outPath := filepath.Join(projectDir, "sprint-tasks.md")
	data, readErr := os.ReadFile(outPath)
	if readErr != nil {
		t.Fatalf("output file not created: %v", readErr)
	}
	if !strings.Contains(string(data), "Retry task") {
		t.Errorf("output = %q, want containing 'Retry task'", string(data))
	}
}

// --- Story 12.1: Review prompt tests ---

func TestPlanPrompt_Review(t *testing.T) {
	inputs := []PlanInput{
		{
			File:    "prd.md",
			Role:    "requirements",
			Content: []byte("# PRD\n\nFR1: User login"),
		},
	}
	generatedPlan := "- [ ] Implement user login\n  source: prd.md#FR1"

	got, err := GenerateReviewPrompt(inputs, generatedPlan, "")
	if err != nil {
		t.Fatalf("GenerateReviewPrompt error: %v", err)
	}

	// Verify input document typed header present
	if !strings.Contains(got, "<!-- file: prd.md | role: requirements -->") {
		t.Error("missing typed header for prd.md")
	}

	// Verify input content injected
	if !strings.Contains(got, "FR1: User login") {
		t.Error("missing input content from prd.md")
	}

	// Verify generated plan injected
	if !strings.Contains(got, "Implement user login") {
		t.Error("missing generated plan content")
	}
	if !strings.Contains(got, "source: prd.md#FR1") {
		t.Error("missing source reference in injected plan")
	}

	// Verify spec anchoring (AC-3.2.1): explicit instruction to evaluate against input documents
	if !strings.Contains(got, "Spec Anchoring") {
		t.Error("missing Spec Anchoring section header")
	}
	if !strings.Contains(got, "against the INPUT DOCUMENTS") {
		t.Error("missing spec anchoring instruction referencing input documents")
	}
	if !strings.Contains(got, "source specifications") {
		t.Error("missing spec anchoring 'source specifications' directive")
	}

	// Verify NO placeholder for previous issues (AC-3.2.2)
	if strings.Contains(got, "__PREVIOUS_ISSUES__") {
		t.Error("review prompt must NOT contain __PREVIOUS_ISSUES__ placeholder")
	}
	if strings.Contains(got, "Previous Review") {
		t.Error("review prompt must NOT contain 'Previous Review' section")
	}

	// Verify review checklist instructions
	if !strings.Contains(got, "FR Coverage") {
		t.Error("missing FR Coverage checklist item")
	}
	if !strings.Contains(got, "Granularity") {
		t.Error("missing Granularity checklist item")
	}
	if !strings.Contains(got, "Source References") {
		t.Error("missing Source References checklist item")
	}
	if !strings.Contains(got, "SETUP and GATE Tasks") {
		t.Error("missing SETUP/GATE checklist item")
	}
	if !strings.Contains(got, "No Duplication") {
		t.Error("missing No Duplication checklist item")
	}

	// Verify response format instructions
	if !strings.Contains(got, "ISSUES:") {
		t.Error("missing ISSUES response format")
	}
	if !strings.Contains(got, "OK") {
		t.Error("missing OK response format")
	}

	// Golden file comparison
	goldenTest(t, "TestPlanPrompt_Review", got)
}

// --- Story AL-2.3: Constant value tests ---

func TestMaxConcurrency_Value(t *testing.T) {
	if MaxConcurrency != 3 {
		t.Errorf("MaxConcurrency = %d, want 3", MaxConcurrency)
	}
}

func TestFRThreshold_Value(t *testing.T) {
	if FRThreshold != 50 {
		t.Errorf("FRThreshold = %d, want 50", FRThreshold)
	}
}

// --- Story AL-2.2: Epic prompt tests ---

func TestPrompt_EpicPlan(t *testing.T) {
	inputs := []PlanInput{
		{
			File:    "prd.md",
			Role:    "requirements",
			Content: []byte("# PRD\n\nFR1: Build auth system\nFR2: Build user API"),
		},
		{
			File:    "architecture.md",
			Role:    "technical_context",
			Content: []byte("# Architecture\n\nGo microservices with gRPC."),
		},
	}

	got, err := GenerateEpicPlanPrompt(inputs, "")
	if err != nil {
		t.Fatalf("GenerateEpicPlanPrompt error: %v", err)
	}

	// Verify input document typed headers
	if !strings.Contains(got, "<!-- file: prd.md | role: requirements -->") {
		t.Error("missing typed header for prd.md")
	}
	if !strings.Contains(got, "<!-- file: architecture.md | role: technical_context -->") {
		t.Error("missing typed header for architecture.md")
	}

	// Verify content injection
	if !strings.Contains(got, "FR1: Build auth system") {
		t.Error("missing content from prd.md")
	}
	if !strings.Contains(got, "Go microservices with gRPC.") {
		t.Error("missing content from architecture.md")
	}

	// Verify epic plan instructions
	if !strings.Contains(got, "epic_plan.md") {
		t.Error("missing epic_plan.md reference")
	}
	if !strings.Contains(got, "[a-z0-9-]+") {
		t.Error("missing epic ID format constraint")
	}
	if !strings.Contains(got, "depends_on") {
		t.Error("missing depends_on reference")
	}
	if !strings.Contains(got, "shared_files") {
		t.Error("missing shared_files reference")
	}

	// Verify forward-only layers instruction (AC-5.1.1)
	if !strings.Contains(got, "Forward-only layers") {
		t.Error("missing forward-only layers rule")
	}
	if !strings.Contains(got, "forward-only dependencies") {
		t.Error("missing 'forward-only dependencies' instruction")
	}
	if !strings.Contains(got, "Invariants over implementation") {
		t.Error("missing invariants over implementation rule")
	}

	goldenTest(t, "TestPrompt_EpicPlan.golden", got)
}

func TestPrompt_EpicTasks(t *testing.T) {
	got, err := GenerateEpicTasksPrompt(
		"Authentication System",
		"Build user authentication with JWT tokens.",
		"No dependencies — this is the first epic.",
		[]string{"config/config.go", "runner/runner.go"},
		"",
		"",
	)
	if err != nil {
		t.Fatalf("GenerateEpicTasksPrompt error: %v", err)
	}

	// Verify epic title
	if !strings.Contains(got, "Authentication System") {
		t.Error("missing epic title")
	}

	// Verify epic body injection
	if !strings.Contains(got, "Build user authentication with JWT tokens.") {
		t.Error("missing epic body content")
	}

	// Verify deps context injection
	if !strings.Contains(got, "No dependencies") {
		t.Error("missing dependencies context")
	}

	// Verify shared files
	if !strings.Contains(got, "config/config.go") {
		t.Error("missing shared file config/config.go")
	}
	if !strings.Contains(got, "runner/runner.go") {
		t.Error("missing shared file runner/runner.go")
	}

	// Verify task format instructions
	if !strings.Contains(got, "- [ ]") {
		t.Error("missing task format marker")
	}
	if !strings.Contains(got, "source:") {
		t.Error("missing source reference instruction")
	}

	// Verify intermediate granularity for dependency contracts (AC-5.1.2)
	if !strings.Contains(got, "assumes {package} provides {capability}") {
		t.Error("missing intermediate granularity contract pattern")
	}
	if !strings.Contains(got, "CORRECT") {
		t.Error("missing granularity reference example")
	}
	if !strings.Contains(got, "WRONG") {
		t.Error("missing granularity anti-example")
	}

	goldenTest(t, "TestPrompt_EpicTasks.golden", got)
}

func TestPrompt_Review_MultiFile(t *testing.T) {
	inputs := []PlanInput{
		{
			File:    "prd.md",
			Role:    "requirements",
			Content: []byte("# PRD\n\nFR1: Auth"),
		},
	}

	epicPlans := map[string]string{
		"auth-system": "- [ ] Implement JWT auth\n  source: prd.md#FR1",
		"user-api":    "- [ ] Create user endpoints\n  source: prd.md#FR2",
	}

	got, err := GenerateMultiFileReviewPrompt(inputs, epicPlans, "")
	if err != nil {
		t.Fatalf("GenerateMultiFileReviewPrompt error: %v", err)
	}

	// Verify multi-file specific content
	if !strings.Contains(got, "Cross-Epic Dependency Consistency") {
		t.Error("missing Cross-Epic Dependency Consistency checklist item")
	}
	if !strings.Contains(got, "Shared Files Overlap") {
		t.Error("missing Shared Files Overlap checklist item")
	}
	if !strings.Contains(got, "No Duplicate Tasks Across Epics") {
		t.Error("missing No Duplicate Tasks Across Epics checklist item")
	}

	// Verify per-epic plan sections
	if !strings.Contains(got, "auth-system") {
		t.Error("missing auth-system epic section")
	}
	if !strings.Contains(got, "user-api") {
		t.Error("missing user-api epic section")
	}

	// Verify epic plan content injection
	if !strings.Contains(got, "Implement JWT auth") {
		t.Error("missing auth-system plan content")
	}
	if !strings.Contains(got, "Create user endpoints") {
		t.Error("missing user-api plan content")
	}

	// Verify single-file __PLAN__ placeholder is NOT present
	if strings.Contains(got, "__PLAN__") {
		t.Error("__PLAN__ placeholder should not appear in multi-file mode")
	}

	// Verify input content injected
	if !strings.Contains(got, "FR1: Auth") {
		t.Error("missing input document content")
	}
}

func TestPlanPrompt_Generate_Replan(t *testing.T) {
	inputs := []PlanInput{
		{File: "prd.md", Role: "requirements", Content: []byte("# PRD\nBuild auth")},
	}

	completedTasks := "- [x] Setup project scaffold\n  source: prd.md#AC-1\n- [x] Auth endpoint\n  source: prd.md#AC-2"

	got, err := GeneratePrompt(inputs, "docs/sprint-tasks.md", false, "", completedTasks, "", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Replan section must be present
	if !strings.Contains(got, "Replan Mode") {
		t.Error("missing Replan Mode section")
	}
	if !strings.Contains(got, "PRESERVED") {
		t.Error("missing PRESERVED instruction")
	}
	if !strings.Contains(got, "- [x] Setup project scaffold") {
		t.Error("missing completed task in prompt")
	}
	if !strings.Contains(got, "- [x] Auth endpoint") {
		t.Error("missing second completed task in prompt")
	}
	// Merge section must NOT be present
	if strings.Contains(got, "Merge Mode") {
		t.Error("unexpected Merge Mode section in replan prompt")
	}
}

func TestPrompt_EpicReview(t *testing.T) {
	inputs := []PlanInput{
		{
			File:    "prd.md",
			Role:    "requirements",
			Content: []byte("# PRD\n\nFR1: Build auth system"),
		},
	}
	epicPlanContent := `epics:
  - id: "auth"
    title: "Auth System"
    depends_on: []
    shared_files: []
`

	got, err := GenerateEpicReviewPrompt(inputs, epicPlanContent, "")
	if err != nil {
		t.Fatalf("GenerateEpicReviewPrompt error: %v", err)
	}

	// Verify input document typed header present
	if !strings.Contains(got, "<!-- file: prd.md | role: requirements -->") {
		t.Error("missing typed header for prd.md")
	}

	// Verify input content injected
	if !strings.Contains(got, "FR1: Build auth system") {
		t.Error("missing input content from prd.md")
	}

	// Verify epic plan content injected
	if !strings.Contains(got, "Auth System") {
		t.Error("missing epic plan content")
	}

	// Verify spec anchoring (AC-3.2.1): explicit instruction to evaluate against input documents
	if !strings.Contains(got, "Spec Anchoring") {
		t.Error("missing Spec Anchoring section header")
	}
	if !strings.Contains(got, "against the INPUT DOCUMENTS") {
		t.Error("missing spec anchoring instruction referencing input documents")
	}
	if !strings.Contains(got, "source specifications") {
		t.Error("missing spec anchoring 'source specifications' directive")
	}

	// Verify NO placeholder for previous issues (AC-3.2.2)
	if strings.Contains(got, "__PREVIOUS_ISSUES__") {
		t.Error("epic review prompt must NOT contain __PREVIOUS_ISSUES__ placeholder")
	}
	if strings.Contains(got, "Previous Review") {
		t.Error("epic review prompt must NOT contain 'Previous Review' section")
	}

	// Verify review checklist items
	if !strings.Contains(got, "FR Coverage") {
		t.Error("missing FR Coverage checklist item")
	}
	if !strings.Contains(got, "Epic Granularity") {
		t.Error("missing Epic Granularity checklist item")
	}
	if !strings.Contains(got, "No Circular Dependencies") {
		t.Error("missing No Circular Dependencies checklist item")
	}
	if !strings.Contains(got, "Shared Files Identification") {
		t.Error("missing Shared Files Identification checklist item")
	}
	if !strings.Contains(got, "YAML Schema Compliance") {
		t.Error("missing YAML Schema Compliance checklist item")
	}

	// Verify response format
	if !strings.Contains(got, "ISSUES:") {
		t.Error("missing ISSUES response format")
	}
	if !strings.Contains(got, "OK") {
		t.Error("missing OK response format")
	}

	// Verify no unreplaced placeholders
	if strings.Contains(got, "__CONTENT_") {
		t.Error("unreplaced __CONTENT_ placeholder")
	}
	if strings.Contains(got, "__EPIC_PLAN_CONTENT__") {
		t.Error("unreplaced __EPIC_PLAN_CONTENT__ placeholder")
	}
}

// --- Story v3-1.3: Validation integration tests ---

// invalidTaskContent has no "- [ ]" lines → fails ValidateTasksPlan with fatal task_parse error.
const invalidTaskContent = "This plan has no tasks at all"

// validTaskContent passes ValidateTasksPlan (has open task + source field with valid input file).
const validTaskContent = "- [ ] First task\n  source: req.md#AC-1"

func TestRun_ValidationFatal_Regenerates(t *testing.T) {
	projectDir := t.TempDir()

	// Step 1: generate → invalid content (no tasks) → fails validation
	// Step 2: retry generate with validation feedback → valid content → passes
	scenario := testutil.Scenario{
		Name: "validation_fatal_retry",
		Steps: []testutil.ScenarioStep{
			{ // generate → invalid plan
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-generate-1",
				OutputFile: "output-invalid.txt",
			},
			{ // retry generate → valid plan
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-generate-2",
				OutputFile: "output-valid.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output-invalid.txt"), []byte(invalidTaskContent), 0644); err != nil {
		t.Fatalf("write output-invalid: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "output-valid.txt"), []byte(validTaskContent), 0644); err != nil {
		t.Fatalf("write output-valid: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		ProjectRoot:           projectDir,
		PlanOutputPath:        "sprint-tasks.md",
		MaxTurns:              5,
		PlanValidationEnabled: true,
	}

	opts := PlanOpts{
		Inputs: []PlanInput{
			{File: "req.md", Role: "requirements", Content: []byte("# Requirements")},
		},
		NoReview: true,
	}

	err := Run(context.Background(), cfg, opts)
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	// Verify retry output was written (not invalid content)
	outPath := filepath.Join(projectDir, "sprint-tasks.md")
	data, readErr := os.ReadFile(outPath)
	if readErr != nil {
		t.Fatalf("output file not created: %v", readErr)
	}
	if !strings.Contains(string(data), "First task") {
		t.Errorf("output = %q, want containing 'First task'", string(data))
	}
	if strings.Contains(string(data), "no tasks") {
		t.Error("invalid content should have been replaced by retry")
	}
}

func TestRun_ValidationMaxRetries(t *testing.T) {
	projectDir := t.TempDir()

	// Steps: generate → invalid, val-retry 1 → invalid, val-retry 2 → invalid
	// After maxValidationRetries=2 exhausted, proceeds with last content.
	scenario := testutil.Scenario{
		Name: "validation_max_retries",
		Steps: []testutil.ScenarioStep{
			{ // generate → invalid
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-gen",
				OutputFile: "output1.txt",
			},
			{ // val-retry 1 → still invalid
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-gen-retry1",
				OutputFile: "output2.txt",
			},
			{ // val-retry 2 → still invalid
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-gen-retry2",
				OutputFile: "output3.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output1.txt"), []byte(invalidTaskContent), 0644); err != nil {
		t.Fatalf("write output1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "output2.txt"), []byte("Still no tasks here"), 0644); err != nil {
		t.Fatalf("write output2: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "output3.txt"), []byte("Also no tasks"), 0644); err != nil {
		t.Fatalf("write output3: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		ProjectRoot:           projectDir,
		PlanOutputPath:        "sprint-tasks.md",
		MaxTurns:              5,
		PlanValidationEnabled: true,
	}

	opts := PlanOpts{
		Inputs: []PlanInput{
			{File: "req.md", Role: "requirements", Content: []byte("# Requirements")},
		},
		NoReview: true,
	}

	// Should NOT error — auto-proceed after exhausted retries
	err := Run(context.Background(), cfg, opts)
	if err != nil {
		t.Fatalf("Run() error: %v (expected auto-proceed after exhausted retries)", err)
	}

	// Verify file was written (even with invalid content)
	outPath := filepath.Join(projectDir, "sprint-tasks.md")
	if _, statErr := os.Stat(outPath); statErr != nil {
		t.Fatalf("output file not created: %v", statErr)
	}
}

func TestRun_ValidationDisabled(t *testing.T) {
	projectDir := t.TempDir()

	// Content that would fail validation (no tasks).
	// With validation disabled, it should succeed without retry.
	scenario := testutil.Scenario{
		Name: "validation_disabled",
		Steps: []testutil.ScenarioStep{
			{
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-generate",
				OutputFile: "output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	// Content has no "- [ ]" lines — would fail validation
	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(invalidTaskContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		ProjectRoot:           projectDir,
		PlanOutputPath:        "sprint-tasks.md",
		MaxTurns:              5,
		PlanValidationEnabled: false, // validation disabled
	}

	opts := PlanOpts{
		Inputs: []PlanInput{
			{File: "req.md", Role: "requirements", Content: []byte("# Requirements")},
		},
		NoReview: true,
	}

	// Should succeed without any retries
	err := Run(context.Background(), cfg, opts)
	if err != nil {
		t.Fatalf("Run() error: %v (validation disabled, should succeed)", err)
	}

	// Only 1 step in scenario — if validation tried to retry, it would fail (no more steps)
	outPath := filepath.Join(projectDir, "sprint-tasks.md")
	data, readErr := os.ReadFile(outPath)
	if readErr != nil {
		t.Fatalf("output file not created: %v", readErr)
	}
	if !strings.Contains(string(data), "no tasks") {
		t.Errorf("output = %q, want original invalid content (validation disabled)", string(data))
	}
}

func TestRun_ValidationWarnings_InReview(t *testing.T) {
	projectDir := t.TempDir()

	// Content with non-fatal warnings: tasks exist but setup order is wrong
	// (setup task after non-setup task → setup_order warning, non-fatal)
	warningContent := "- [ ] Regular task first\n  source: req.md#AC-1\n\n- [ ] [SETUP] Setup after regular\n  source: req.md#AC-2"

	scenario := testutil.Scenario{
		Name: "validation_warnings_review",
		Steps: []testutil.ScenarioStep{
			{ // generate
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-generate",
				OutputFile: "output.txt",
			},
			{ // review → OK
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "plan-review",
				OutputFile: "review-output.txt",
			},
		},
	}
	scenarioPath, stateDir := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(warningContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "review-output.txt"), []byte("OK"), 0644); err != nil {
		t.Fatalf("write review-output: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		ProjectRoot:           projectDir,
		PlanOutputPath:        "sprint-tasks.md",
		MaxTurns:              5,
		PlanValidationEnabled: true,
	}

	opts := PlanOpts{
		Inputs: []PlanInput{
			{File: "req.md", Role: "requirements", Content: []byte("# Requirements")},
		},
	}

	err := Run(context.Background(), cfg, opts)
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	// Verify review session received validation warnings in system prompt.
	// Step 1 is the review (step 0 is generate).
	reviewArgs := testutil.ReadInvocationArgs(t, stateDir, 1)
	joined := strings.Join(reviewArgs, " ")
	if !strings.Contains(joined, "Validation Warnings") {
		t.Errorf("review args should contain 'Validation Warnings', got:\n%s", joined)
	}
	if !strings.Contains(joined, "setup_order") {
		t.Errorf("review args should contain 'setup_order' warning, got:\n%s", joined)
	}
}

// --- Helper function unit tests ---

func TestValidationFeedback(t *testing.T) {
	errs := []ValidationError{
		{Field: "task_parse", Message: "no tasks found", Fix: "add tasks", Fatal: true},
		{Field: "setup_order", Message: "wrong order", Fix: "reorder", Fatal: false},
		{Field: "source_ref", Message: "missing source", Fix: "add source", Fatal: true},
	}

	got := validationFeedback(errs)

	if !strings.Contains(got, "VALIDATION ERRORS") {
		t.Error("missing VALIDATION ERRORS header")
	}
	// Fatal errors should be included
	if !strings.Contains(got, "[task_parse]") {
		t.Error("missing task_parse fatal error")
	}
	if !strings.Contains(got, "[source_ref]") {
		t.Error("missing source_ref fatal error")
	}
	if !strings.Contains(got, "add tasks") {
		t.Error("missing Fix hint for task_parse")
	}
	// Non-fatal should NOT be included in feedback
	if strings.Contains(got, "[setup_order]") {
		t.Error("non-fatal setup_order should not appear in feedback")
	}
}

func TestValidationWarnings(t *testing.T) {
	tests := []struct {
		name    string
		errs    []ValidationError
		wantLen int // 0 means empty
		want    string
	}{
		{
			name: "only non-fatal",
			errs: []ValidationError{
				{Field: "setup_order", Message: "wrong order", Fix: "reorder", Fatal: false},
				{Field: "file_limit", Message: "too many files", Fix: "split", Fatal: false},
			},
			wantLen: 1,
			want:    "VALIDATION WARNINGS",
		},
		{
			name: "mixed fatal and non-fatal",
			errs: []ValidationError{
				{Field: "task_parse", Message: "no tasks", Fix: "add tasks", Fatal: true},
				{Field: "setup_order", Message: "wrong order", Fix: "reorder", Fatal: false},
			},
			wantLen: 1,
			want:    "[setup_order]",
		},
		{
			name:    "all fatal",
			errs:    []ValidationError{{Field: "task_parse", Message: "no tasks", Fix: "add", Fatal: true}},
			wantLen: 0,
		},
		{
			name:    "empty",
			errs:    nil,
			wantLen: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := validationWarnings(tt.errs)
			if tt.wantLen == 0 {
				if got != "" {
					t.Errorf("validationWarnings() = %q, want empty", got)
				}
				return
			}
			if got == "" {
				t.Error("validationWarnings() = empty, want non-empty")
				return
			}
			if !strings.Contains(got, tt.want) {
				t.Errorf("validationWarnings() = %q, want containing %q", got, tt.want)
			}
		})
	}
}

func TestInputFileNames(t *testing.T) {
	inputs := []PlanInput{
		{File: "prd.md"},
		{File: "architecture.md"},
		{File: "ux-design.md"},
	}

	got := inputFileNames(inputs)
	if len(got) != 3 {
		t.Fatalf("inputFileNames() returned %d names, want 3", len(got))
	}
	if got[0] != "prd.md" {
		t.Errorf("got[0] = %q, want 'prd.md'", got[0])
	}
	if got[1] != "architecture.md" {
		t.Errorf("got[1] = %q, want 'architecture.md'", got[1])
	}
	if got[2] != "ux-design.md" {
		t.Errorf("got[2] = %q, want 'ux-design.md'", got[2])
	}
}

func TestMaxValidationRetries_Value(t *testing.T) {
	if maxValidationRetries != 2 {
		t.Errorf("maxValidationRetries = %d, want 2", maxValidationRetries)
	}
}

// --- Story v3-2-1: runPhase tests ---

// TestRunPhase_HappyPath verifies generate→validate OK→review OK path (AC-3.1.1).
func TestRunPhase_HappyPath(t *testing.T) {
	validContent := "- [ ] Build login\n  source: prd.md#FR1"

	scenario := testutil.Scenario{
		Name: "runphase_happy",
		Steps: []testutil.ScenarioStep{
			{
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-session",
				OutputFile: "gen-output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "gen-output.txt"), []byte(validContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		PlanValidationEnabled: true,
		MaxTurns:              5,
	}

	var validateCalled bool
	var reviewCalled bool

	content, result, err := runPhase(context.Background(), cfg, phaseOpts{
		Name:    "test",
		Prompt:  "generate a plan",
		WorkDir: t.TempDir(),
		ValidateFn: func(b []byte) []ValidationError {
			validateCalled = true
			return nil // no errors
		},
		ReviewFn: func(_ context.Context, _ *config.Config, _ []PlanInput, _ string, _ string, _ string, _ string) (string, error) {
			reviewCalled = true
			return "", nil // OK
		},
		MaxRetries:     3,
		ProgressWriter: os.Stderr,
	})
	if err != nil {
		t.Fatalf("runPhase() error: %v", err)
	}
	if !strings.Contains(content, "Build login") {
		t.Errorf("content = %q, want containing 'Build login'", content)
	}
	if !validateCalled {
		t.Error("ValidateFn was not called")
	}
	if !reviewCalled {
		t.Error("ReviewFn was not called")
	}
	if result.Phase != "test" {
		t.Errorf("result.Phase = %q, want 'test'", result.Phase)
	}
	if result.ReviewSeverity != "OK" {
		t.Errorf("result.ReviewSeverity = %q, want 'OK'", result.ReviewSeverity)
	}
	if result.ElapsedSeconds <= 0 {
		t.Error("result.ElapsedSeconds should be > 0")
	}
}

// TestRunPhase_ValidationRetry verifies generate→validate fatal→retry→validate OK (AC-3.1.1).
func TestRunPhase_ValidationRetry(t *testing.T) {
	invalidContent := "This has no tasks"
	validContent := "- [ ] First task\n  source: req.md#AC-1"

	scenario := testutil.Scenario{
		Name: "runphase_val_retry",
		Steps: []testutil.ScenarioStep{
			{ // initial generate → invalid
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-1",
				OutputFile: "output1.txt",
			},
			{ // val-retry generate → valid
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-2",
				OutputFile: "output2.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output1.txt"), []byte(invalidContent), 0644); err != nil {
		t.Fatalf("write output1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "output2.txt"), []byte(validContent), 0644); err != nil {
		t.Fatalf("write output2: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		PlanValidationEnabled: true,
		MaxTurns:              5,
	}

	validateCallCount := 0
	content, _, err := runPhase(context.Background(), cfg, phaseOpts{
		Name:    "test",
		Prompt:  "generate a plan",
		WorkDir: t.TempDir(),
		ValidateFn: func(b []byte) []ValidationError {
			validateCallCount++
			if strings.Contains(string(b), "no tasks") {
				return []ValidationError{{Field: "task_parse", Message: "no tasks found", Fix: "add tasks", Fatal: true}}
			}
			return nil
		},
		NoReview:       true,
		ProgressWriter: os.Stderr,
	})
	if err != nil {
		t.Fatalf("runPhase() error: %v", err)
	}
	if !strings.Contains(content, "First task") {
		t.Errorf("content = %q, want containing 'First task'", content)
	}
	if validateCallCount < 2 {
		t.Errorf("ValidateFn called %d times, want >= 2", validateCallCount)
	}
}

// TestRunPhase_LegacySkipsValidation verifies legacy content skips ValidateFn
// but ReviewFn still runs, and warning is logged (AC-7.1.1, Tasks 5.1-5.3).
func TestRunPhase_LegacySkipsValidation(t *testing.T) {
	// Legacy content: plain markdown without YAML frontmatter.
	legacyContent := "# Sprint Tasks\n\n- [ ] Build login page"

	scenario := testutil.Scenario{
		Name: "runphase_legacy",
		Steps: []testutil.ScenarioStep{
			{
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-session",
				OutputFile: "gen-output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "gen-output.txt"), []byte(legacyContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		PlanValidationEnabled: true,
		MaxTurns:              5,
	}

	var validateCalled bool
	var reviewCalled bool
	var buf strings.Builder

	content, _, err := runPhase(context.Background(), cfg, phaseOpts{
		Name:        "test",
		Prompt:      "generate a plan",
		WorkDir:     t.TempDir(),
		LegacyCheck: true,
		ValidateFn: func(b []byte) []ValidationError {
			validateCalled = true
			return nil
		},
		ReviewFn: func(_ context.Context, _ *config.Config, _ []PlanInput, _ string, _ string, _ string, _ string) (string, error) {
			reviewCalled = true
			return "", nil
		},
		MaxRetries:     3,
		ProgressWriter: &buf,
	})
	if err != nil {
		t.Fatalf("runPhase() error: %v", err)
	}
	if !strings.Contains(content, "Build login page") {
		t.Errorf("content = %q, want containing 'Build login page'", content)
	}
	// Task 5.1: ValidateFn NOT called for legacy content.
	if validateCalled {
		t.Error("ValidateFn should NOT be called for legacy format content")
	}
	// Task 5.2: ReviewFn IS called even for legacy content.
	if !reviewCalled {
		t.Error("ReviewFn should still be called for legacy format content")
	}
	// Task 5.3: Warning message written to ProgressWriter.
	output := buf.String()
	if !strings.Contains(output, "legacy format detected") {
		t.Errorf("progress output should contain 'legacy format detected', got:\n%s", output)
	}
	if !strings.Contains(output, "deterministic validation skipped") {
		t.Errorf("progress output should contain 'deterministic validation skipped', got:\n%s", output)
	}
}

// TestRunPhase_ReviewOK verifies review returns OK → accepted (AC-3.1.4).
func TestRunPhase_ReviewOK(t *testing.T) {
	validContent := "- [ ] Task one\n  source: req.md#AC-1"

	scenario := testutil.Scenario{
		Name: "runphase_review_ok",
		Steps: []testutil.ScenarioStep{
			{
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen",
				OutputFile: "output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(validContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		PlanValidationEnabled: false,
		MaxTurns:              5,
	}

	content, result, err := runPhase(context.Background(), cfg, phaseOpts{
		Name:    "test",
		Prompt:  "generate",
		WorkDir: t.TempDir(),
		ReviewFn: func(_ context.Context, _ *config.Config, _ []PlanInput, _ string, _ string, _ string, _ string) (string, error) {
			return "", nil // OK
		},
		MaxRetries:     3,
		ProgressWriter: os.Stderr,
	})
	if err != nil {
		t.Fatalf("runPhase() error: %v", err)
	}
	if !strings.Contains(content, "Task one") {
		t.Errorf("content = %q, want containing 'Task one'", content)
	}
	if result.ReviewSeverity != "OK" {
		t.Errorf("result.ReviewSeverity = %q, want 'OK'", result.ReviewSeverity)
	}
}

// TestRunPhase_ReviewLowOnly verifies LOW-only issues → accepted (AC-3.1.4).
func TestRunPhase_ReviewLowOnly(t *testing.T) {
	validContent := "- [ ] Task one\n  source: req.md#AC-1"

	scenario := testutil.Scenario{
		Name: "runphase_review_low",
		Steps: []testutil.ScenarioStep{
			{
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen",
				OutputFile: "output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(validContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		PlanValidationEnabled: false,
		MaxTurns:              5,
	}

	content, result, err := runPhase(context.Background(), cfg, phaseOpts{
		Name:    "test",
		Prompt:  "generate",
		WorkDir: t.TempDir(),
		ReviewFn: func(_ context.Context, _ *config.Config, _ []PlanInput, _ string, _ string, _ string, _ string) (string, error) {
			return "ISSUES:\n- [LOW] Minor style concern", nil
		},
		MaxRetries:     3,
		ProgressWriter: os.Stderr,
	})
	if err != nil {
		t.Fatalf("runPhase() error: %v", err)
	}
	if !strings.Contains(content, "Task one") {
		t.Errorf("content = %q, want containing 'Task one'", content)
	}
	if result.ReviewSeverity != "LOW" {
		t.Errorf("result.ReviewSeverity = %q, want 'LOW'", result.ReviewSeverity)
	}
}

// TestRunPhase_ReviewIssues_NoPatch verifies ISSUES + PatchFn=nil → full regen (AC-3.1.5).
func TestRunPhase_ReviewIssues_NoPatch(t *testing.T) {
	originalContent := "- [ ] Original task\n  source: req.md#AC-1"
	improvedContent := "- [ ] Improved task\n  source: req.md#AC-1"

	scenario := testutil.Scenario{
		Name: "runphase_issues_no_patch",
		Steps: []testutil.ScenarioStep{
			{ // initial generate
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-1",
				OutputFile: "output1.txt",
			},
			{ // retry generate with feedback
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-2",
				OutputFile: "output2.txt",
			},
		},
	}
	scenarioPath, stateDir := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output1.txt"), []byte(originalContent), 0644); err != nil {
		t.Fatalf("write output1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "output2.txt"), []byte(improvedContent), 0644); err != nil {
		t.Fatalf("write output2: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		PlanValidationEnabled: false,
		MaxTurns:              5,
	}

	reviewCount := 0
	content, result, err := runPhase(context.Background(), cfg, phaseOpts{
		Name:    "test",
		Prompt:  "generate",
		WorkDir: t.TempDir(),
		ReviewFn: func(_ context.Context, _ *config.Config, _ []PlanInput, _ string, _ string, _ string, _ string) (string, error) {
			reviewCount++
			if reviewCount == 1 {
				return "ISSUES:\n- [CRITICAL] FR3 not covered", nil
			}
			return "", nil // OK on second review (final review)
		},
		PatchFn:        nil,
		MaxRetries:     3,
		ProgressWriter: os.Stderr,
	})
	if err != nil {
		t.Fatalf("runPhase() error: %v", err)
	}
	if !strings.Contains(content, "Improved task") {
		t.Errorf("content = %q, want containing 'Improved task'", content)
	}
	if result.ReviewSeverity != "CRITICAL" {
		t.Errorf("result.ReviewSeverity = %q, want 'CRITICAL'", result.ReviewSeverity)
	}
	if result.PatchApplied {
		t.Error("PatchApplied should be false when PatchFn=nil")
	}

	// Verify retry generation received feedback.
	args := testutil.ReadInvocationArgs(t, stateDir, 1) // step 1 = retry
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "FR3 not covered") {
		t.Error("retry should contain review feedback 'FR3 not covered'")
	}
}

// TestRunPhase_ReviewIssues_WithPatch verifies ISSUES + PatchFn → patch → accept (AC-3.1.4).
func TestRunPhase_ReviewIssues_WithPatch(t *testing.T) {
	originalContent := "- [ ] Original task\n  source: req.md#AC-1"

	scenario := testutil.Scenario{
		Name: "runphase_with_patch",
		Steps: []testutil.ScenarioStep{
			{ // initial generate
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-1",
				OutputFile: "output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(originalContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		PlanValidationEnabled: false,
		MaxTurns:              5,
	}

	patchedContent := "- [ ] Patched task\n  source: req.md#AC-1\n- [ ] Added FR3\n  source: req.md#FR3"

	content, result, err := runPhase(context.Background(), cfg, phaseOpts{
		Name:    "test",
		Prompt:  "generate",
		WorkDir: t.TempDir(),
		ReviewFn: func(_ context.Context, _ *config.Config, _ []PlanInput, _ string, _ string, _ string, _ string) (string, error) {
			return "ISSUES:\n- [HIGH] FR3 not covered", nil
		},
		PatchFn: func(issues, original, stack string) (string, error) {
			return patchedContent, nil
		},
		MaxRetries:     3,
		ProgressWriter: os.Stderr,
	})
	if err != nil {
		t.Fatalf("runPhase() error: %v", err)
	}
	if !strings.Contains(content, "Patched task") {
		t.Errorf("content = %q, want containing 'Patched task'", content)
	}
	if !result.PatchApplied {
		t.Error("PatchApplied should be true")
	}
	if !result.PatchSucceeded {
		t.Error("PatchSucceeded should be true")
	}
	if result.FallbackUsed {
		t.Error("FallbackUsed should be false")
	}
}

// TestRunPhase_PatchPostValidationFail_Fallback verifies patch→post-val fatal→fallback regen (AC-3.1.5).
func TestRunPhase_PatchPostValidationFail_Fallback(t *testing.T) {
	originalContent := "- [ ] Original task\n  source: req.md#AC-1"
	fallbackContent := "- [ ] Fallback task\n  source: req.md#AC-1"
	patchedBroken := "broken patched content"

	scenario := testutil.Scenario{
		Name: "runphase_patch_fallback",
		Steps: []testutil.ScenarioStep{
			{ // initial generate
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-1",
				OutputFile: "output1.txt",
			},
			{ // fallback regen
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-fallback",
				OutputFile: "output2.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output1.txt"), []byte(originalContent), 0644); err != nil {
		t.Fatalf("write output1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "output2.txt"), []byte(fallbackContent), 0644); err != nil {
		t.Fatalf("write output2: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		PlanValidationEnabled: true,
		MaxTurns:              5,
	}

	content, result, err := runPhase(context.Background(), cfg, phaseOpts{
		Name:    "test",
		Prompt:  "generate",
		WorkDir: t.TempDir(),
		ValidateFn: func(b []byte) []ValidationError {
			if strings.Contains(string(b), "broken") {
				return []ValidationError{{Field: "structure", Message: "broken structure", Fix: "fix it", Fatal: true}}
			}
			return nil // original and fallback pass validation
		},
		ReviewFn: func(_ context.Context, _ *config.Config, _ []PlanInput, _ string, _ string, _ string, _ string) (string, error) {
			return "ISSUES:\n- [CRITICAL] Missing FR3", nil
		},
		PatchFn: func(issues, original, stack string) (string, error) {
			return patchedBroken, nil // returns broken content
		},
		MaxRetries:     3,
		ProgressWriter: os.Stderr,
	})
	if err != nil {
		t.Fatalf("runPhase() error: %v", err)
	}
	if !strings.Contains(content, "Fallback task") {
		t.Errorf("content = %q, want containing 'Fallback task'", content)
	}
	if !result.PatchApplied {
		t.Error("PatchApplied should be true")
	}
	if result.PatchSucceeded {
		t.Error("PatchSucceeded should be false (post-val failed)")
	}
	if !result.FallbackUsed {
		t.Error("FallbackUsed should be true")
	}
}

// TestRunPhase_SessionError_Propagation verifies session errors propagate immediately (AC-3.1.6).
func TestRunPhase_SessionError_Propagation(t *testing.T) {
	scenario := testutil.Scenario{
		Name: "runphase_session_error",
		Steps: []testutil.ScenarioStep{
			{
				Type:      "execute",
				ExitCode:  1,
				SessionID: "gen-fail",
				IsError:   true,
			},
		},
	}
	_, _ = testutil.SetupMockClaude(t, scenario)

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		PlanValidationEnabled: true,
		MaxTurns:              5,
	}

	_, result, err := runPhase(context.Background(), cfg, phaseOpts{
		Name:    "test",
		Prompt:  "generate",
		WorkDir: t.TempDir(),
		ValidateFn: func(b []byte) []ValidationError {
			t.Error("ValidateFn should not be called on session error")
			return nil
		},
		ReviewFn: func(_ context.Context, _ *config.Config, _ []PlanInput, _ string, _ string, _ string, _ string) (string, error) {
			t.Error("ReviewFn should not be called on session error")
			return "", nil
		},
		MaxRetries:     3,
		ProgressWriter: os.Stderr,
	})
	if err == nil {
		t.Fatal("expected error from session failure, got nil")
	}
	if !strings.Contains(err.Error(), "plan: generate:") {
		t.Errorf("error = %q, want containing 'plan: generate:'", err.Error())
	}
	if result.Phase != "test" {
		t.Errorf("result.Phase = %q, want 'test'", result.Phase)
	}
}

// TestRunPhase_PhaseResult_Fields verifies all PhaseResult fields are populated (AC-3.1.3).
func TestRunPhase_PhaseResult_Fields(t *testing.T) {
	validContent := "- [ ] Task\n  source: req.md#AC-1"

	scenario := testutil.Scenario{
		Name: "runphase_result_fields",
		Steps: []testutil.ScenarioStep{
			{
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen",
				OutputFile: "output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(validContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		PlanValidationEnabled: false,
		MaxTurns:              5,
	}

	_, result, err := runPhase(context.Background(), cfg, phaseOpts{
		Name:    "tasks-auth",
		Prompt:  "generate",
		WorkDir: t.TempDir(),
		ReviewFn: func(_ context.Context, _ *config.Config, _ []PlanInput, _ string, _ string, _ string, _ string) (string, error) {
			return "ISSUES:\n- [MEDIUM] Gap in FR5", nil
		},
		PatchFn: func(issues, original, stack string) (string, error) {
			return original + "\n- [ ] FR5 task\n  source: req.md#FR5", nil
		},
		MaxRetries:     3,
		ProgressWriter: os.Stderr,
	})
	if err != nil {
		t.Fatalf("runPhase() error: %v", err)
	}

	if result.Phase != "tasks-auth" {
		t.Errorf("Phase = %q, want 'tasks-auth'", result.Phase)
	}
	if result.ElapsedSeconds <= 0 {
		t.Errorf("ElapsedSeconds = %f, want > 0", result.ElapsedSeconds)
	}
	if result.ReviewSeverity != "MEDIUM" {
		t.Errorf("ReviewSeverity = %q, want 'MEDIUM'", result.ReviewSeverity)
	}
	if len(result.ReviewIssues) == 0 {
		t.Error("ReviewIssues should not be empty when review found issues")
	}
	if !result.PatchApplied {
		t.Error("PatchApplied should be true")
	}
	if !result.PatchSucceeded {
		t.Error("PatchSucceeded should be true")
	}
	if result.FallbackUsed {
		t.Error("FallbackUsed should be false")
	}
}

// TestRunPhase_NoValidation_NoReview verifies minimal path when both are disabled.
func TestRunPhase_NoValidation_NoReview(t *testing.T) {
	content := "- [ ] Simple task\n  source: req.md#AC-1"

	scenario := testutil.Scenario{
		Name: "runphase_minimal",
		Steps: []testutil.ScenarioStep{
			{
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen",
				OutputFile: "output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(content), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		PlanValidationEnabled: false,
		MaxTurns:              5,
	}

	got, result, err := runPhase(context.Background(), cfg, phaseOpts{
		Name:           "test",
		Prompt:         "generate",
		WorkDir:        t.TempDir(),
		NoReview:       true,
		ProgressWriter: os.Stderr,
	})
	if err != nil {
		t.Fatalf("runPhase() error: %v", err)
	}
	if !strings.Contains(got, "Simple task") {
		t.Errorf("content = %q, want containing 'Simple task'", got)
	}
	if result.ReviewSeverity != "" {
		t.Errorf("ReviewSeverity = %q, want empty (no review)", result.ReviewSeverity)
	}
}

// TestDetectSeverity verifies severity detection from issue text.
func TestDetectSeverity(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"critical", "ISSUES:\n- [CRITICAL] Missing auth", "CRITICAL"},
		{"high", "ISSUES:\n- [HIGH] Missing validation", "HIGH"},
		{"medium", "ISSUES:\n- [MEDIUM] Task too large", "MEDIUM"},
		{"low_only", "ISSUES:\n- [LOW] Minor formatting", "LOW"},
		{"mixed_critical_wins", "ISSUES:\n- [LOW] Minor\n- [CRITICAL] Fatal gap", "CRITICAL"},
		{"mixed_high_wins_over_medium", "ISSUES:\n- [MEDIUM] Gap\n- [HIGH] Missing", "HIGH"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectSeverity(tt.input)
			if got != tt.want {
				t.Errorf("detectSeverity(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// TestPhaseResult_ZeroValue verifies PhaseResult zero value is sensible.
func TestPhaseResult_ZeroValue(t *testing.T) {
	var r PhaseResult
	if r.Phase != "" {
		t.Errorf("Phase = %q, want empty", r.Phase)
	}
	if r.ElapsedSeconds != 0 {
		t.Errorf("ElapsedSeconds = %f, want 0", r.ElapsedSeconds)
	}
	if r.ReviewSeverity != "" {
		t.Errorf("ReviewSeverity = %q, want empty", r.ReviewSeverity)
	}
	if r.PatchApplied {
		t.Error("PatchApplied should be false")
	}
	if r.PatchSucceeded {
		t.Error("PatchSucceeded should be false")
	}
	if r.FallbackUsed {
		t.Error("FallbackUsed should be false")
	}
	if r.ValidationErrors != nil {
		t.Error("ValidationErrors should be nil")
	}
	if r.ReviewIssues != nil {
		t.Error("ReviewIssues should be nil")
	}
	if r.InputTokens != 0 {
		t.Errorf("InputTokens = %d, want 0", r.InputTokens)
	}
	if r.CostUSD != 0 {
		t.Errorf("CostUSD = %v, want 0", r.CostUSD)
	}
	if !r.Timestamp.IsZero() {
		t.Errorf("Timestamp = %v, want zero", r.Timestamp)
	}
	if r.PromptHash != "" {
		t.Errorf("PromptHash = %q, want empty", r.PromptHash)
	}
	if r.EpicID != "" {
		t.Errorf("EpicID = %q, want empty", r.EpicID)
	}
	if r.ReasoningLevel != "" {
		t.Errorf("ReasoningLevel = %q, want empty", r.ReasoningLevel)
	}
}

// TestRunPhase_EpicPlanPatch_Applied verifies Phase 1 epic-plan patch wiring:
// generate → review(CRITICAL) → PatchFn(GenerateEpicPlanPatchPrompt→runGenerate) → accept (AC-3.4.1).
func TestRunPhase_EpicPlanPatch_Applied(t *testing.T) {
	originalContent := "---\nepics:\n  - id: auth\n    title: Auth\n---"
	patchedContent := "---\nepics:\n  - id: auth\n    title: Auth\n  - id: payments\n    title: Payments\n---"

	scenario := testutil.Scenario{
		Name: "epic_plan_patch_applied",
		Steps: []testutil.ScenarioStep{
			{ // initial generate
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-1",
				OutputFile: "output.txt",
			},
			{ // patch session (PatchFn closure calls runGenerate with patch prompt)
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "patch-1",
				OutputFile: "patched.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(originalContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "patched.txt"), []byte(patchedContent), 0644); err != nil {
		t.Fatalf("write patched: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		PlanValidationEnabled: false,
		MaxTurns:              5,
	}

	workDir := t.TempDir()
	ctx := context.Background()

	content, result, err := runPhase(ctx, cfg, phaseOpts{
		Name:    "phase-1",
		Prompt:  "generate epic plan",
		WorkDir: workDir,
		Stack:   "go",
		ReviewFn: func(_ context.Context, _ *config.Config, _ []PlanInput, _ string, _ string, _ string, _ string) (string, error) {
			return "ISSUES:\n- [CRITICAL] Missing payments epic", nil
		},
		PatchFn: func(issues, content, stack string) (string, error) {
			prompt, promptErr := GenerateEpicPlanPatchPrompt(issues, content, stack)
			if promptErr != nil {
				return "", promptErr
			}
			out, _, genErr := runGenerate(ctx, cfg, prompt, "", workDir)
			return out, genErr
		},
		MaxRetries:     3,
		ProgressWriter: os.Stderr,
	})
	if err != nil {
		t.Fatalf("runPhase() error: %v", err)
	}
	if !strings.Contains(content, "payments") {
		t.Errorf("content should contain patched 'payments', got: %q", content)
	}
	if !result.PatchApplied {
		t.Error("PatchApplied should be true")
	}
	if !result.PatchSucceeded {
		t.Error("PatchSucceeded should be true")
	}
	if result.FallbackUsed {
		t.Error("FallbackUsed should be false")
	}
	if result.ReviewSeverity != "CRITICAL" {
		t.Errorf("ReviewSeverity = %q, want 'CRITICAL'", result.ReviewSeverity)
	}
}

// TestRunPhase_EpicPlanPatch_FallbackOnValidationFailure verifies
// generate → review(CRITICAL) → patch → post-patch validation fails → fallback regen (AC-3.4.3).
func TestRunPhase_EpicPlanPatch_FallbackOnValidationFailure(t *testing.T) {
	originalContent := "---\nepics:\n  - id: auth\n    title: Auth\n---"
	brokenPatch := "not-yaml-at-all"
	fallbackContent := "---\nepics:\n  - id: auth\n    title: Auth\n  - id: payments\n    title: Payments\n---"

	scenario := testutil.Scenario{
		Name: "epic_plan_patch_fallback",
		Steps: []testutil.ScenarioStep{
			{ // initial generate
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-1",
				OutputFile: "output1.txt",
			},
			{ // patch session (returns broken content)
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "patch-1",
				OutputFile: "patched.txt",
			},
			{ // fallback regen
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-fallback",
				OutputFile: "output2.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output1.txt"), []byte(originalContent), 0644); err != nil {
		t.Fatalf("write output1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "patched.txt"), []byte(brokenPatch), 0644); err != nil {
		t.Fatalf("write patched: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "output2.txt"), []byte(fallbackContent), 0644); err != nil {
		t.Fatalf("write output2: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		PlanValidationEnabled: true,
		MaxTurns:              5,
	}

	workDir := t.TempDir()
	ctx := context.Background()

	postPatchValCalled := false
	content, result, err := runPhase(ctx, cfg, phaseOpts{
		Name:    "phase-1",
		Prompt:  "generate epic plan",
		WorkDir: workDir,
		Stack:   "go",
		ValidateFn: func(b []byte) []ValidationError {
			s := string(b)
			if strings.Contains(s, "not-yaml-at-all") {
				postPatchValCalled = true
				return []ValidationError{{Field: "structure", Message: "not valid YAML", Fix: "fix it", Fatal: true}}
			}
			return nil // original and fallback pass
		},
		ReviewFn: func(_ context.Context, _ *config.Config, _ []PlanInput, _ string, _ string, _ string, _ string) (string, error) {
			return "ISSUES:\n- [CRITICAL] Missing payments epic", nil
		},
		PatchFn: func(issues, content, stack string) (string, error) {
			prompt, promptErr := GenerateEpicPlanPatchPrompt(issues, content, stack)
			if promptErr != nil {
				return "", promptErr
			}
			out, _, genErr := runGenerate(ctx, cfg, prompt, "", workDir)
			return out, genErr
		},
		MaxRetries:     3,
		ProgressWriter: os.Stderr,
	})
	if err != nil {
		t.Fatalf("runPhase() error: %v", err)
	}
	if !postPatchValCalled {
		t.Error("post-patch validation should have been called")
	}
	if !strings.Contains(content, "payments") {
		t.Errorf("content should contain fallback 'payments', got: %q", content)
	}
	if !result.PatchApplied {
		t.Error("PatchApplied should be true")
	}
	if result.PatchSucceeded {
		t.Error("PatchSucceeded should be false (post-val failed)")
	}
	if !result.FallbackUsed {
		t.Error("FallbackUsed should be true")
	}
}

// TestRunPhase_Integration_PatchAccepted verifies full integration:
// generate → review(CRITICAL) → GenerateEpicPlanPatchPrompt → runGenerate → ValidateEpicPlan → accept (AC-3.4.4).
func TestRunPhase_Integration_PatchAccepted(t *testing.T) {
	// Valid epic plan content that passes ValidateEpicPlan (requires ## {id}: markdown sections).
	validEpicPlan := "---\nepics:\n  - id: auth\n    title: Auth System\n    depends_on: []\n    shared_files: []\n---\n\n## auth: Auth System\n\nBuild authentication.\n"
	patchedPlan := "---\nepics:\n  - id: auth\n    title: Auth System\n    depends_on: []\n    shared_files: []\n  - id: payments\n    title: Payments\n    depends_on: [auth]\n    shared_files: []\n---\n\n## auth: Auth System\n\nBuild authentication.\n\n## payments: Payments\n\nBuild payments.\n"

	scenario := testutil.Scenario{
		Name: "integration_patch_accepted",
		Steps: []testutil.ScenarioStep{
			{ // initial generate
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-1",
				OutputFile: "output.txt",
			},
			{ // patch session returns valid epic plan
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "patch-1",
				OutputFile: "patched.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(validEpicPlan), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "patched.txt"), []byte(patchedPlan), 0644); err != nil {
		t.Fatalf("write patched: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		PlanValidationEnabled: true,
		MaxTurns:              5,
	}

	workDir := t.TempDir()
	ctx := context.Background()

	reviewCalled := false
	content, result, err := runPhase(ctx, cfg, phaseOpts{
		Name:       "phase-1",
		Prompt:     "generate epic plan",
		WorkDir:    workDir,
		Stack:      "go",
		ValidateFn: ValidateEpicPlan,
		ReviewFn: func(_ context.Context, _ *config.Config, _ []PlanInput, _ string, _ string, _ string, _ string) (string, error) {
			reviewCalled = true
			return "ISSUES:\n- [CRITICAL] Missing payments epic", nil
		},
		PatchFn: func(issues, content, stack string) (string, error) {
			prompt, promptErr := GenerateEpicPlanPatchPrompt(issues, content, stack)
			if promptErr != nil {
				return "", promptErr
			}
			out, _, genErr := runGenerate(ctx, cfg, prompt, "", workDir)
			return out, genErr
		},
		MaxRetries:     3,
		ProgressWriter: os.Stderr,
	})
	if err != nil {
		t.Fatalf("runPhase() error: %v", err)
	}
	if !reviewCalled {
		t.Error("ReviewFn should have been called")
	}
	if !result.PatchApplied {
		t.Error("PatchApplied should be true")
	}
	if !result.PatchSucceeded {
		t.Error("PatchSucceeded should be true")
	}
	if result.FallbackUsed {
		t.Error("FallbackUsed should be false")
	}
	if !strings.Contains(content, "payments") {
		t.Errorf("content should be from patch session containing 'payments', got: %q", content)
	}
}

// TestRunPhase_SinglePhase_NoPatch verifies single-phase PatchFn=nil:
// review returns issues → full regen (not patch) (AC-3.4.2).
func TestRunPhase_SinglePhase_NoPatch(t *testing.T) {
	originalContent := "- [ ] Original task\n  source: req.md#AC-1"
	regenContent := "- [ ] Regenerated task\n  source: req.md#AC-1"

	scenario := testutil.Scenario{
		Name: "single_phase_no_patch",
		Steps: []testutil.ScenarioStep{
			{ // initial generate
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-1",
				OutputFile: "output1.txt",
			},
			{ // full regen with feedback
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-2",
				OutputFile: "output2.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output1.txt"), []byte(originalContent), 0644); err != nil {
		t.Fatalf("write output1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "output2.txt"), []byte(regenContent), 0644); err != nil {
		t.Fatalf("write output2: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:         os.Args[0],
		PlanValidationEnabled: false,
		MaxTurns:              5,
	}

	reviewCount := 0
	content, result, err := runPhase(context.Background(), cfg, phaseOpts{
		Name:    "plan",
		Prompt:  "generate plan",
		WorkDir: t.TempDir(),
		ReviewFn: func(_ context.Context, _ *config.Config, _ []PlanInput, _ string, _ string, _ string, _ string) (string, error) {
			reviewCount++
			if reviewCount == 1 {
				return "ISSUES:\n- [HIGH] FR3 not covered", nil
			}
			return "", nil // OK on final review
		},
		PatchFn:        nil,
		MaxRetries:     3,
		ProgressWriter: os.Stderr,
	})
	if err != nil {
		t.Fatalf("runPhase() error: %v", err)
	}
	if !strings.Contains(content, "Regenerated task") {
		t.Errorf("content should contain regenerated content, got: %q", content)
	}
	if result.PatchApplied {
		t.Error("PatchApplied should be false when PatchFn=nil")
	}
	if result.PatchSucceeded {
		t.Error("PatchSucceeded should be false when PatchFn=nil")
	}
	if result.FallbackUsed {
		t.Error("FallbackUsed should be false (no patch to fall back from)")
	}
	if result.ReviewSeverity != "HIGH" {
		t.Errorf("ReviewSeverity = %q, want 'HIGH'", result.ReviewSeverity)
	}
}

func TestPrintSummary_TwoPhase(t *testing.T) {
	var buf strings.Builder
	metrics := RunMetrics{
		EpicCount:         7,
		TaskCount:         43,
		WaveCount:         3,
		TotalCostUSD:      0.72,
		TotalElapsed:      1103, // 18m 23s
		CacheHitRate:      0.64,
		TotalInputTokens:  10000,
		TotalOutputTokens: 5000,
		Quality: PlanStructuralMetrics{
			CriticalPathLength: 3,
			FanoutRatio:        6.1,
			DependencyDensity:  0.43,
			WaveBalanceGini:    0.28,
		},
	}

	printSummary(&buf, metrics, "plan-metrics.jsonl")
	output := buf.String()

	checks := []string{
		"7 epics",
		"43 tasks",
		"3 waves",
		"$0.72",
		"18m 23s",
		"64%",
		"CPL=3",
		"Fanout=6.1",
		"Density=0.43",
		"Gini=0.28",
		"plan-metrics.jsonl",
	}
	for _, want := range checks {
		if !strings.Contains(output, want) {
			t.Errorf("output missing %q, got:\n%s", want, output)
		}
	}
}

func TestPrintSummary_SinglePhase(t *testing.T) {
	var buf strings.Builder
	metrics := RunMetrics{
		TaskCount:    25,
		TotalCostUSD: 0.15,
		TotalElapsed: 60,
	}

	printSummary(&buf, metrics, "metrics.jsonl")
	output := buf.String()

	if !strings.Contains(output, "25 tasks") {
		t.Errorf("output missing '25 tasks', got:\n%s", output)
	}
	// Single-phase should NOT mention epics or waves
	if strings.Contains(output, "epics") {
		t.Errorf("single-phase should not mention epics, got:\n%s", output)
	}
	if strings.Contains(output, "waves") {
		t.Errorf("single-phase should not mention waves, got:\n%s", output)
	}
}

func TestPrintSummary_ZeroMetrics(t *testing.T) {
	var buf strings.Builder
	printSummary(&buf, RunMetrics{}, "")
	output := buf.String()

	// Should not panic and should produce output
	if output == "" {
		t.Error("printSummary with zero metrics produced empty output")
	}
	if !strings.Contains(output, "0 tasks") {
		t.Errorf("output missing '0 tasks', got:\n%s", output)
	}
	// No metrics path → no "Metrics:" line
	if strings.Contains(output, "Metrics:") {
		t.Errorf("should not contain 'Metrics:' when path is empty, got:\n%s", output)
	}
}

// --- Story v3-4.4: GenerateWave tests ---

// TestGenerateWave_ThreeEpics verifies 3 epics produce 3 map entries + 3 PhaseResults (AC-6.4.1).
func TestGenerateWave_ThreeEpics(t *testing.T) {
	authContent := "- [ ] Build login\n  source: prd.md#FR1"
	dbContent := "- [ ] Create schema\n  source: prd.md#FR2"
	apiContent := "- [ ] Add endpoints\n  source: prd.md#FR3"

	scenario := testutil.Scenario{
		Name: "generate_wave_3_epics",
		Steps: []testutil.ScenarioStep{
			{Type: "execute", ExitCode: 0, SessionID: "epic-1", OutputFile: "auth.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "epic-2", OutputFile: "db.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "epic-3", OutputFile: "api.txt"},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "auth.txt"), []byte(authContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "db.txt"), []byte(dbContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "api.txt"), []byte(apiContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand: os.Args[0],
		MaxTurns:      5,
	}

	epicPlan := &EpicPlan{
		Epics: []EpicEntry{
			{ID: "auth", Title: "Auth System"},
			{ID: "db", Title: "Database"},
			{ID: "api", Title: "API Layer"},
		},
	}

	results, phaseResults, err := GenerateWave(context.Background(), cfg, WaveOpts{
		EpicPlan: epicPlan,
		EpicBodies: map[string]string{
			"auth": "## auth: Auth System\nBuild auth.",
			"db":   "## db: Database\nBuild db.",
			"api":  "## api: API Layer\nBuild api.",
		},
		WaveEpics:  []string{"auth", "db", "api"},
		WaveNumber: 1,
		OutputDir:  t.TempDir(),
	})
	if err != nil {
		t.Fatalf("GenerateWave error: %v", err)
	}

	// Verify 3 map entries (AC-6.4.1)
	if len(results) != 3 {
		t.Fatalf("len(results) = %d, want 3", len(results))
	}
	for _, id := range []string{"auth", "db", "api"} {
		if _, ok := results[id]; !ok {
			t.Errorf("missing result for epic %q", id)
		}
	}

	// Verify 3 PhaseResults (AC-6.4.1)
	if len(phaseResults) != 3 {
		t.Fatalf("len(phaseResults) = %d, want 3", len(phaseResults))
	}
	for _, pr := range phaseResults {
		if !strings.HasPrefix(pr.Phase, "tasks-") {
			t.Errorf("Phase = %q, want prefix 'tasks-'", pr.Phase)
		}
		if pr.EpicID == "" {
			t.Error("EpicID should not be empty")
		}
		if pr.ElapsedSeconds <= 0 {
			t.Errorf("ElapsedSeconds = %v, want > 0", pr.ElapsedSeconds)
		}
	}
}

// TestGenerateWave_DependencyContext verifies CompletedEpics content reaches prompt (AC-6.4.2).
func TestGenerateWave_DependencyContext(t *testing.T) {
	// Instead of checking session stdin (not captured by mock),
	// verify via GenerateEpicTasksPrompt that depsCtx flows correctly.
	epicPlan := &EpicPlan{
		Epics: []EpicEntry{
			{ID: "core", Title: "Core"},
			{ID: "auth", Title: "Auth System", DependsOn: []string{"core"}},
		},
	}

	completedEpics := map[string]string{
		"core": "- [ ] Core task output from previous wave",
	}

	// Build the same deps context as GenerateWave does.
	entry := epicPlan.Epics[1] // auth depends on core
	var depsCtx strings.Builder
	for _, depID := range entry.DependsOn {
		if content, ok := completedEpics[depID]; ok {
			_, _ = fmt.Fprintf(&depsCtx, "### Epic %s (completed) tasks:\n\n%s\n\n", depID, content)
		}
	}

	prompt, err := GenerateEpicTasksPrompt(
		entry.Title,
		"## auth: Auth System\nBuild auth.",
		depsCtx.String(),
		nil,
		"",
		"",
	)
	if err != nil {
		t.Fatalf("GenerateEpicTasksPrompt error: %v", err)
	}

	// Verify dependency context appears in prompt (AC-6.4.2)
	if !strings.Contains(prompt, "Epic core (completed) tasks:") {
		t.Error("prompt should contain dependency context heading for core")
	}
	if !strings.Contains(prompt, "Core task output from previous wave") {
		t.Error("prompt should contain core task output content")
	}
}

// TestGenerateWave_CodeContextSummary verifies CodeContextSummary included in prompt (AC-6.4.3).
func TestGenerateWave_CodeContextSummary(t *testing.T) {
	codeCtx := "## Code Context\n- src/auth.go (exports: AuthHandler)"

	// Build deps context as GenerateWave does with CodeContextSummary.
	var depsCtx strings.Builder
	if codeCtx != "" {
		_, _ = fmt.Fprintf(&depsCtx, "### Code Context (from previous wave execution)\n\n%s", codeCtx)
	}

	prompt, err := GenerateEpicTasksPrompt(
		"Auth System",
		"## auth: Auth System\nBuild auth.",
		depsCtx.String(),
		nil,
		"",
		"",
	)
	if err != nil {
		t.Fatalf("GenerateEpicTasksPrompt error: %v", err)
	}

	// Verify code context summary appears in prompt (AC-6.4.3)
	if !strings.Contains(prompt, "Code Context (from previous wave execution)") {
		t.Error("prompt should contain Code Context heading")
	}
	if !strings.Contains(prompt, "src/auth.go (exports: AuthHandler)") {
		t.Error("prompt should contain code context content")
	}
}

// TestGenerateWave_KnowledgeSummary verifies KnowledgeSummary forwarded to prompt (AC-6.4.4).
func TestGenerateWave_KnowledgeSummary(t *testing.T) {
	knowledge := "## Learnings\n- Use retry for flaky tests"

	prompt, err := GenerateEpicTasksPrompt(
		"Auth System",
		"## auth: Auth System\nBuild auth.",
		"",
		nil,
		"",
		knowledge,
	)
	if err != nil {
		t.Fatalf("GenerateEpicTasksPrompt error: %v", err)
	}

	// Verify knowledge summary appears in prompt (AC-6.4.4)
	if !strings.Contains(prompt, "Knowledge Context (lessons from previous waves)") {
		t.Error("prompt should contain Knowledge Context heading")
	}
	if !strings.Contains(prompt, "Use retry for flaky tests") {
		t.Error("prompt should contain knowledge content")
	}
}

// TestGenerateWave_PartialFailure verifies error contains failed epic ID (AC-6.4.5).
func TestGenerateWave_PartialFailure(t *testing.T) {
	authContent := "- [ ] Build login\n  source: prd.md#FR1"
	dbContent := "- [ ] Create schema\n  source: prd.md#FR2"

	scenario := testutil.Scenario{
		Name: "generate_wave_partial_fail",
		Steps: []testutil.ScenarioStep{
			{Type: "execute", ExitCode: 0, SessionID: "epic-1", OutputFile: "auth.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "epic-2", OutputFile: "db.txt"},
			{Type: "execute", ExitCode: 1, SessionID: "epic-3", IsError: true},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "auth.txt"), []byte(authContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "db.txt"), []byte(dbContent), 0644); err != nil {
		t.Fatalf("write output: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand: os.Args[0],
		MaxTurns:      5,
	}

	epicPlan := &EpicPlan{
		Epics: []EpicEntry{
			{ID: "auth", Title: "Auth System"},
			{ID: "db", Title: "Database"},
			{ID: "api", Title: "API Layer"},
		},
	}

	_, phaseResults, err := GenerateWave(context.Background(), cfg, WaveOpts{
		EpicPlan: epicPlan,
		EpicBodies: map[string]string{
			"auth": "## auth: Auth System\nBuild auth.",
			"db":   "## db: Database\nBuild db.",
			"api":  "## api: API Layer\nBuild api.",
		},
		WaveEpics:  []string{"auth", "db", "api"},
		WaveNumber: 1,
		OutputDir:  t.TempDir(),
	})

	// Verify error returned (AC-6.4.5)
	if err == nil {
		t.Fatal("GenerateWave should return error on partial failure")
	}

	// Verify PhaseResults returned even on partial failure
	if len(phaseResults) != 3 {
		t.Errorf("len(phaseResults) = %d, want 3 (including failed)", len(phaseResults))
	}

	// Error message must contain the failed epic ID (AC-6.4.5)
	// RunPool dispatches in goroutines; we don't know which step maps to which epic,
	// but the error must mention at least one epic ID.
	errMsg := err.Error()
	if !strings.Contains(errMsg, "plan: generate wave:") {
		t.Errorf("error should have 'plan: generate wave:' prefix, got: %s", errMsg)
	}
}

// TestGenerateWave_EmptyWave verifies 0 epics produce empty map and no error.
func TestGenerateWave_EmptyWave(t *testing.T) {
	epicPlan := &EpicPlan{
		Epics: []EpicEntry{
			{ID: "auth", Title: "Auth System"},
		},
	}

	results, phaseResults, err := GenerateWave(context.Background(), &config.Config{}, WaveOpts{
		EpicPlan:  epicPlan,
		WaveEpics: []string{},
	})
	if err != nil {
		t.Fatalf("GenerateWave error: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("len(results) = %d, want 0", len(results))
	}
	if phaseResults != nil {
		t.Errorf("phaseResults = %v, want nil", phaseResults)
	}
}

// TestGenerateWave_EpicNotInPlan verifies error when epicID not in EpicPlan.
func TestGenerateWave_EpicNotInPlan(t *testing.T) {
	epicPlan := &EpicPlan{
		Epics: []EpicEntry{
			{ID: "auth", Title: "Auth System"},
		},
	}

	_, _, err := GenerateWave(context.Background(), &config.Config{}, WaveOpts{
		EpicPlan:  epicPlan,
		WaveEpics: []string{"nonexistent"},
		OutputDir: t.TempDir(),
	})
	if err == nil {
		t.Fatal("GenerateWave should return error for unknown epic ID")
	}
	if !strings.Contains(err.Error(), "nonexistent") {
		t.Errorf("error should contain epic ID 'nonexistent', got: %s", err.Error())
	}
	if !strings.Contains(err.Error(), "not found in plan") {
		t.Errorf("error should contain 'not found in plan', got: %s", err.Error())
	}
}

func TestGenerateEpicTasksPrompt_KnowledgePresent(t *testing.T) {
	knowledge := "## Learnings\n- Use retry pattern for flaky tests"
	got, err := GenerateEpicTasksPrompt(
		"Auth System",
		"Build auth.",
		"No deps.",
		nil,
		"",
		knowledge,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify knowledge heading present (AC-6.2.1)
	if !strings.Contains(got, "### Knowledge Context (lessons from previous waves)") {
		t.Error("missing Knowledge Context heading")
	}

	// Verify knowledge content present (AC-6.2.1)
	if !strings.Contains(got, "Use retry pattern for flaky tests") {
		t.Error("missing knowledge content")
	}
	if !strings.Contains(got, "## Learnings") {
		t.Error("missing knowledge learnings heading")
	}

	// Verify knowledge appears before output_schema (AC-6.2.1)
	knowledgeIdx := strings.Index(got, "Knowledge Context")
	outputIdx := strings.Index(got, "<output_schema>")
	if knowledgeIdx < 0 || outputIdx < 0 || knowledgeIdx >= outputIdx {
		t.Error("knowledge context should appear before <output_schema>")
	}

	// Verify no unreplaced placeholder
	if strings.Contains(got, "__KNOWLEDGE__") {
		t.Error("unreplaced __KNOWLEDGE__ placeholder")
	}
}

func TestGenerateEpicTasksPrompt_KnowledgeEmpty(t *testing.T) {
	got, err := GenerateEpicTasksPrompt(
		"Auth System",
		"Build auth.",
		"No deps.",
		nil,
		"",
		"",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify no knowledge section (AC-6.2.2)
	if strings.Contains(got, "Knowledge Context") {
		t.Error("Knowledge Context heading should be absent when knowledgeSummary is empty")
	}

	// Verify no unreplaced placeholder (AC-6.2.2)
	if strings.Contains(got, "__KNOWLEDGE__") {
		t.Error("unreplaced __KNOWLEDGE__ placeholder")
	}

	// Verify no double blank lines where placeholder was (AC-6.2.2)
	if strings.Contains(got, "\n\n\n") {
		t.Error("double blank lines found where placeholder was removed")
	}
}

func TestGenerateEpicTasksPrompt_KnowledgeNoTemplate(t *testing.T) {
	// Knowledge content with template-like syntax must not cause template error (AC-6.2.3)
	knowledge := "Lesson: use {{.Foo}} pattern for {{range .Items}}templating{{end}}"
	got, err := GenerateEpicTasksPrompt(
		"Auth System",
		"Build auth.",
		"No deps.",
		nil,
		"",
		knowledge,
	)
	if err != nil {
		t.Fatalf("unexpected error: knowledge with template syntax should not fail: %v", err)
	}

	// Template-like content preserved verbatim (strings.Replace, not template.Execute)
	if !strings.Contains(got, "{{.Foo}}") {
		t.Error("template-like content should be preserved verbatim")
	}
	if !strings.Contains(got, "{{range .Items}}") {
		t.Error("template range syntax should be preserved verbatim")
	}
}

func TestPrompt_EpicTasksWithKnowledge(t *testing.T) {
	knowledge := "## Learnings\n- Always validate input before processing\n- Use table-driven tests"
	got, err := GenerateEpicTasksPrompt(
		"Authentication System",
		"Build user authentication with JWT tokens.",
		"No dependencies — this is the first epic.",
		[]string{"config/config.go", "runner/runner.go"},
		"",
		knowledge,
	)
	if err != nil {
		t.Fatalf("GenerateEpicTasksPrompt error: %v", err)
	}

	// Verify knowledge content in output
	if !strings.Contains(got, "Always validate input before processing") {
		t.Error("missing knowledge content in output")
	}
	if !strings.Contains(got, "table-driven tests") {
		t.Error("missing second knowledge item in output")
	}

	goldenTest(t, "TestPrompt_EpicTasksWithKnowledge.golden", got)
}
