package plan

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bmad-ralph/bmad-ralph/config"
	"github.com/bmad-ralph/bmad-ralph/internal/testutil"
)

// epicPlanYAML is a valid epic_plan.md YAML for mock Phase 1 responses.
// Does NOT have YAML frontmatter delimiters — treated as legacy by IsLegacyFormat.
const epicPlanYAML = `epics:
  - id: "auth"
    title: "Auth System"
    depends_on: []
    shared_files: ["config/config.go"]
  - id: "api"
    title: "API Endpoints"
    depends_on: ["auth"]
    shared_files: []
`

// epicPlanV3 is a valid v3 epic plan with YAML frontmatter + markdown sections.
// Passes both IsLegacyFormat (returns false) and ValidateEpicPlan (all 9 checks).
const epicPlanV3 = `---
epics:
  - id: "auth"
    title: "Auth System"
    depends_on: []
    shared_files: ["config/config.go"]
  - id: "api"
    title: "API Endpoints"
    depends_on: ["auth"]
    shared_files: []
---

## auth: Auth System

Implement authentication with JWT tokens.

## api: API Endpoints

Build REST API endpoints for user management.
`

// manyFRsContent generates content with >50 FR references to trigger two-phase mode.
func manyFRsContent() []byte {
	var b strings.Builder
	for i := 1; i <= 55; i++ {
		b.WriteString("FR")
		b.WriteString(strings.Repeat("0", 0))
		b.WriteString(string(rune('0' + i/100)))
		// Simple: just write FR1 through FR55
		b.Reset()
	}
	// Simpler approach: just list 55 FR lines.
	var lines []string
	for i := 1; i <= 55; i++ {
		lines = append(lines, "- FR"+itoa(i)+": requirement")
	}
	return []byte(strings.Join(lines, "\n"))
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return string(rune('0'+i/10)) + string(rune('0'+i%10))
}

// fewFRsContent generates content with <50 FR references for single-phase mode.
func fewFRsContent() []byte {
	var lines []string
	for i := 1; i <= 10; i++ {
		lines = append(lines, "- FR"+itoa(i)+": requirement")
	}
	return []byte(strings.Join(lines, "\n"))
}

func TestRun_AutoAboveThreshold(t *testing.T) {
	projectDir := t.TempDir()
	// Both phase-2 outputs use the same content because RunPool goroutines
	// execute in non-deterministic order, and the mock dispatches by step index.
	taskContent := "- [ ] Implement feature\n  source: prd.md#FR1"

	// Steps: Phase 1 (epic plan) + Phase 1 review + Phase 2 epic x2 + Phase 2 cross review
	scenario := testutil.Scenario{
		Name: "auto_above_threshold",
		Steps: []testutil.ScenarioStep{
			{ // Phase 1: generate epic plan
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "phase1",
				OutputFile: "epic-plan-output.txt",
			},
			{ // Phase 1 review: epic plan review → OK
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "phase1-review",
				OutputFile: "epic-review-output.txt",
			},
			{ // Phase 2: first pool call (order non-deterministic)
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "phase2-a",
				OutputFile: "tasks-a.txt",
			},
			{ // Phase 2: second pool call (order non-deterministic)
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "phase2-b",
				OutputFile: "tasks-b.txt",
			},
			{ // Phase 2 cross review → OK
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "cross-review",
				OutputFile: "cross-review-output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)
	t.Setenv("MOCK_CLAUDE_PROJECT_ROOT", projectDir)

	if err := os.WriteFile(filepath.Join(scenarioDir, "epic-plan-output.txt"), []byte(epicPlanYAML), 0644); err != nil {
		t.Fatalf("write epic plan output: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "epic-review-output.txt"), []byte("OK"), 0644); err != nil {
		t.Fatalf("write epic review output: %v", err)
	}
	// Both phase-2 outputs identical — order doesn't matter.
	if err := os.WriteFile(filepath.Join(scenarioDir, "tasks-a.txt"), []byte(taskContent), 0644); err != nil {
		t.Fatalf("write tasks-a: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "tasks-b.txt"), []byte(taskContent), 0644); err != nil {
		t.Fatalf("write tasks-b: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "cross-review-output.txt"), []byte("OK"), 0644); err != nil {
		t.Fatalf("write cross review output: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:  os.Args[0],
		ProjectRoot:    projectDir,
		PlanOutputPath: "sprint-tasks.md",
		MaxTurns:       5,
	}

	opts := PlanOpts{
		Inputs: []PlanInput{
			{File: "prd.md", Role: "requirements", Content: manyFRsContent()},
		},
		Mode: "auto",
	}

	err := Run(context.Background(), cfg, opts)
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	// Verify both per-epic files were written with task content.
	// auth has no deps → wave 0 → epic-1; api depends on auth → wave 1 → epic-2.
	for epicNum, epicID := range []string{"auth", "api"} {
		path := filepath.Join(projectDir, fmt.Sprintf("epic-%d-%s.md", epicNum+1, epicID))
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatalf("per-epic file %q not created: %v", epicID, readErr)
		}
		if !strings.Contains(string(data), "- [ ]") {
			t.Errorf("per-epic file %q missing task marker, got: %q", epicID, string(data))
		}
	}
}

func TestRun_AutoBelowThreshold(t *testing.T) {
	projectDir := t.TempDir()
	taskContent := "- [ ] Simple task\n  source: prd.md#FR1"

	scenario := testutil.Scenario{
		Name: "auto_below_threshold",
		Steps: []testutil.ScenarioStep{
			{ // Single-phase generate
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "generate",
				OutputFile: "output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(taskContent), 0644); err != nil {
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
			{File: "prd.md", Role: "requirements", Content: fewFRsContent()},
		},
		Mode:     "auto",
		NoReview: true,
	}

	err := Run(context.Background(), cfg, opts)
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	// Verify single-phase output exists.
	outPath := filepath.Join(projectDir, "sprint-tasks.md")
	data, readErr := os.ReadFile(outPath)
	if readErr != nil {
		t.Fatalf("output file not created: %v", readErr)
	}
	if !strings.Contains(string(data), "Simple task") {
		t.Errorf("output = %q, want containing 'Simple task'", string(data))
	}

	// Verify NO epic plan files were created (FR3 regression).
	epicPath := filepath.Join(projectDir, "epic-1-auth.md")
	if _, err := os.Stat(epicPath); !os.IsNotExist(err) {
		t.Error("epic plan file should NOT exist in single-phase mode")
	}
}

func TestRun_BmadMode(t *testing.T) {
	projectDir := t.TempDir()
	taskContent := "- [ ] Bmad task\n  source: prd.md#FR1"

	// bmad mode always runs two-phase regardless of FR count.
	// Steps: Phase 1 generate + Phase 1 review + Phase 2 (auth) + Phase 2 (api) + cross review.
	scenario := testutil.Scenario{
		Name: "bmad_mode",
		Steps: []testutil.ScenarioStep{
			{Type: "execute", ExitCode: 0, SessionID: "phase1", OutputFile: "epic-plan-output.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase1-review", OutputFile: "epic-review-output.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase2-a", OutputFile: "tasks-a.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase2-b", OutputFile: "tasks-b.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "cross-review", OutputFile: "cross-review-output.txt"},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)
	t.Setenv("MOCK_CLAUDE_PROJECT_ROOT", projectDir)

	if err := os.WriteFile(filepath.Join(scenarioDir, "epic-plan-output.txt"), []byte(epicPlanYAML), 0644); err != nil {
		t.Fatalf("write epic plan output: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "epic-review-output.txt"), []byte("OK"), 0644); err != nil {
		t.Fatalf("write epic review output: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "tasks-a.txt"), []byte(taskContent), 0644); err != nil {
		t.Fatalf("write tasks-a: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "tasks-b.txt"), []byte(taskContent), 0644); err != nil {
		t.Fatalf("write tasks-b: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "cross-review-output.txt"), []byte("OK"), 0644); err != nil {
		t.Fatalf("write cross review output: %v", err)
	}

	cfg := &config.Config{
		ClaudeCommand:  os.Args[0],
		ProjectRoot:    projectDir,
		PlanOutputPath: "sprint-tasks.md",
		MaxTurns:       5,
	}

	opts := PlanOpts{
		Inputs: []PlanInput{
			{File: "prd.md", Role: "requirements", Content: manyFRsContent()},
		},
		Mode: "bmad",
	}

	err := Run(context.Background(), cfg, opts)
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	// Verify two-phase output: epic-plan.md and per-epic files created.
	if _, err := os.Stat(filepath.Join(projectDir, "epic-plan.md")); err != nil {
		t.Error("epic-plan.md not created in bmad two-phase mode")
	}
	for epicNum, epicID := range []string{"auth", "api"} {
		path := filepath.Join(projectDir, fmt.Sprintf("epic-%d-%s.md", epicNum+1, epicID))
		if _, readErr := os.Stat(path); readErr != nil {
			t.Errorf("per-epic file %q not created: %v", epicID, readErr)
		}
	}
}

func TestRun_Phase1Failure(t *testing.T) {
	projectDir := t.TempDir()

	scenario := testutil.Scenario{
		Name: "phase1_failure",
		Steps: []testutil.ScenarioStep{
			{ // Phase 1 fails
				Type:      "execute",
				ExitCode:  1,
				SessionID: "phase1-fail",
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
			{File: "prd.md", Role: "requirements", Content: manyFRsContent()},
		},
		Mode: "auto",
	}

	err := Run(context.Background(), cfg, opts)
	if err == nil {
		t.Fatal("expected error from Phase 1 failure, got nil")
	}
	if !strings.Contains(err.Error(), "plan: two-phase: phase 1:") {
		t.Errorf("error = %q, want containing 'plan: two-phase: phase 1:'", err.Error())
	}
}

// --- Integration tests for Story v3-5.2 ---

// TestRun_SinglePhaseValidateReviewOK verifies single-phase generate→validate→review OK (AC-7.2.1 #1).
func TestRun_SinglePhaseValidateReviewOK(t *testing.T) {
	projectDir := t.TempDir()
	taskContent := "- [ ] Build login page\n  source: prd.md#FR1\n\n- [ ] Add tests\n  source: prd.md#FR2"

	scenario := testutil.Scenario{
		Name: "single_phase_validate_review",
		Steps: []testutil.ScenarioStep{
			{ // generate
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "generate",
				OutputFile: "output.txt",
			},
			{ // review → OK
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "review",
				OutputFile: "review-output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)

	if err := os.WriteFile(filepath.Join(scenarioDir, "output.txt"), []byte(taskContent), 0644); err != nil {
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
			{File: "prd.md", Role: "requirements", Content: fewFRsContent()},
		},
		Mode: "auto",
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
	if !strings.Contains(string(data), "Build login page") {
		t.Errorf("output = %q, want containing 'Build login page'", string(data))
	}
}

// TestRun_TwoPhaseValidateReview verifies two-phase epic-plan→validate→tasks→review (AC-7.2.1 #2).
// Phase 1 validates epicPlanV3 with ValidateEpicPlan (passes — valid YAML frontmatter + sections).
// Phase 2 validates tasks with ValidateTasksPlan(b, nil) — source_valid fails on nil inputFiles,
// triggering 2 validation retries per epic (4 extra mock steps for 2 epics).
func TestRun_TwoPhaseValidateReview(t *testing.T) {
	projectDir := t.TempDir()
	taskContent := "- [ ] Implement feature\n  source: prd.md#FR1"

	// Steps: Phase 1 gen + review + Phase 2 (auth gen + 2 retries) + (api gen + 2 retries) + cross review = 9
	scenario := testutil.Scenario{
		Name: "two_phase_validate_review",
		Steps: []testutil.ScenarioStep{
			{ // 0: Phase 1 generate
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "phase1-gen",
				OutputFile: "epic-plan-output.txt",
			},
			{ // 1: Phase 1 review → OK
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "phase1-review",
				OutputFile: "epic-review-output.txt",
			},
			{ // 2: Phase 2 auth generate (wave 0)
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "phase2-auth",
				OutputFile: "tasks-auth.txt",
			},
			{ // 3: Phase 2 auth val retry 1
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "phase2-auth-retry1",
				OutputFile: "tasks-auth.txt",
			},
			{ // 4: Phase 2 auth val retry 2 (last — gives up with warnings)
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "phase2-auth-retry2",
				OutputFile: "tasks-auth.txt",
			},
			{ // 5: Phase 2 api generate (wave 1)
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "phase2-api",
				OutputFile: "tasks-api.txt",
			},
			{ // 6: Phase 2 api val retry 1
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "phase2-api-retry1",
				OutputFile: "tasks-api.txt",
			},
			{ // 7: Phase 2 api val retry 2
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "phase2-api-retry2",
				OutputFile: "tasks-api.txt",
			},
			{ // 8: Phase 2 cross review → OK
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "cross-review",
				OutputFile: "cross-review-output.txt",
			},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)
	t.Setenv("MOCK_CLAUDE_PROJECT_ROOT", projectDir)

	if err := os.WriteFile(filepath.Join(scenarioDir, "epic-plan-output.txt"), []byte(epicPlanV3), 0644); err != nil {
		t.Fatalf("write epic plan: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "epic-review-output.txt"), []byte("OK"), 0644); err != nil {
		t.Fatalf("write epic review: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "tasks-auth.txt"), []byte(taskContent), 0644); err != nil {
		t.Fatalf("write tasks-auth: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "tasks-api.txt"), []byte(taskContent), 0644); err != nil {
		t.Fatalf("write tasks-api: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "cross-review-output.txt"), []byte("OK"), 0644); err != nil {
		t.Fatalf("write cross review: %v", err)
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
			{File: "prd.md", Role: "requirements", Content: manyFRsContent()},
		},
		Mode: "auto",
	}

	err := Run(context.Background(), cfg, opts)
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	// Verify per-epic files were written.
	for epicNum, epicID := range []string{"auth", "api"} {
		path := filepath.Join(projectDir, fmt.Sprintf("epic-%d-%s.md", epicNum+1, epicID))
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatalf("per-epic file %q not created: %v", epicID, readErr)
		}
		if !strings.Contains(string(data), "- [ ]") {
			t.Errorf("per-epic file %q missing task marker, got: %q", epicID, string(data))
		}
	}
}

// TestRun_ValidationFailureRegeneration verifies validation failure triggers regeneration (AC-7.2.1 #3).
func TestRun_ValidationFailureRegeneration(t *testing.T) {
	projectDir := t.TempDir()
	// First generate: invalid content (no source: fields → source_ref fatal error)
	invalidContent := "- [ ] Task without source"
	// Second generate: valid content with source: fields
	validContent := "- [ ] Valid task\n  source: prd.md#FR1"

	scenario := testutil.Scenario{
		Name: "validation_failure_regen",
		Steps: []testutil.ScenarioStep{
			{ // first generate → invalid
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-1",
				OutputFile: "output1.txt",
			},
			{ // validation retry generate → valid
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "gen-2",
				OutputFile: "output2.txt",
			},
			{ // review → OK
				Type:       "execute",
				ExitCode:   0,
				SessionID:  "review",
				OutputFile: "review-output.txt",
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
	if err := os.WriteFile(filepath.Join(scenarioDir, "review-output.txt"), []byte("OK"), 0644); err != nil {
		t.Fatalf("write review: %v", err)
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
			{File: "prd.md", Role: "requirements", Content: fewFRsContent()},
		},
		Mode: "auto",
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
	if !strings.Contains(string(data), "Valid task") {
		t.Errorf("output = %q, want containing 'Valid task' (regenerated content)", string(data))
	}
}

// TestRun_ReviewPatchAccept verifies review issues → patch → accept flow (AC-7.2.1 #4).
// Phase 2 validation retries consume 2 extra mock steps per epic (source_valid fails with nil inputFiles).
func TestRun_ReviewPatchAccept(t *testing.T) {
	projectDir := t.TempDir()
	taskContent := "- [ ] Implement feature\n  source: prd.md#FR1"
	patchedContent := epicPlanV3 // valid v3 content — passes ValidateEpicPlan

	// Steps: gen(0) + review-issues(1) + patch(2) + auth-gen(3) + auth-retry1(4) + auth-retry2(5) +
	//        api-gen(6) + api-retry1(7) + api-retry2(8) + cross-review(9) = 10
	scenario := testutil.Scenario{
		Name: "review_patch_accept",
		Steps: []testutil.ScenarioStep{
			{Type: "execute", ExitCode: 0, SessionID: "phase1-gen", OutputFile: "epic-plan-output.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase1-review", OutputFile: "review-issues.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "patch", OutputFile: "patch-output.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase2-auth", OutputFile: "tasks.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase2-auth-r1", OutputFile: "tasks.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase2-auth-r2", OutputFile: "tasks.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase2-api", OutputFile: "tasks.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase2-api-r1", OutputFile: "tasks.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase2-api-r2", OutputFile: "tasks.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "cross-review", OutputFile: "cross-review-output.txt"},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)
	t.Setenv("MOCK_CLAUDE_PROJECT_ROOT", projectDir)

	if err := os.WriteFile(filepath.Join(scenarioDir, "epic-plan-output.txt"), []byte(epicPlanV3), 0644); err != nil {
		t.Fatalf("write epic plan: %v", err)
	}
	reviewIssues := "ISSUES:\n- [CRITICAL] Missing payments epic"
	if err := os.WriteFile(filepath.Join(scenarioDir, "review-issues.txt"), []byte(reviewIssues), 0644); err != nil {
		t.Fatalf("write review issues: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "patch-output.txt"), []byte(patchedContent), 0644); err != nil {
		t.Fatalf("write patch output: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "tasks.txt"), []byte(taskContent), 0644); err != nil {
		t.Fatalf("write tasks: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "cross-review-output.txt"), []byte("OK"), 0644); err != nil {
		t.Fatalf("write cross review: %v", err)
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
			{File: "prd.md", Role: "requirements", Content: manyFRsContent()},
		},
		Mode: "auto",
	}

	err := Run(context.Background(), cfg, opts)
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	// Verify per-epic files were written (patch succeeded, plan continues).
	for epicNum, epicID := range []string{"auth", "api"} {
		path := filepath.Join(projectDir, fmt.Sprintf("epic-%d-%s.md", epicNum+1, epicID))
		if _, readErr := os.ReadFile(path); readErr != nil {
			t.Fatalf("per-epic file %q not created: %v", epicID, readErr)
		}
	}
}

// TestRun_PostPatchValidationFallback verifies post-patch validation fail → fallback regen (AC-7.2.1 #5).
// Phase 2 validation retries consume 2 extra mock steps per epic.
func TestRun_PostPatchValidationFallback(t *testing.T) {
	projectDir := t.TempDir()
	taskContent := "- [ ] Implement feature\n  source: prd.md#FR1"
	invalidPatch := "this is not valid yaml at all"
	fallbackContent := epicPlanV3

	// Steps: gen(0) + review-issues(1) + patch(2) + fallback(3) +
	//        auth-gen(4) + auth-r1(5) + auth-r2(6) +
	//        api-gen(7) + api-r1(8) + api-r2(9) + cross-review(10) = 11
	scenario := testutil.Scenario{
		Name: "post_patch_fallback",
		Steps: []testutil.ScenarioStep{
			{Type: "execute", ExitCode: 0, SessionID: "phase1-gen", OutputFile: "epic-plan-output.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase1-review", OutputFile: "review-issues.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "patch", OutputFile: "patch-output.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "fallback", OutputFile: "fallback-output.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase2-auth", OutputFile: "tasks.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase2-auth-r1", OutputFile: "tasks.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase2-auth-r2", OutputFile: "tasks.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase2-api", OutputFile: "tasks.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase2-api-r1", OutputFile: "tasks.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "phase2-api-r2", OutputFile: "tasks.txt"},
			{Type: "execute", ExitCode: 0, SessionID: "cross-review", OutputFile: "cross-review-output.txt"},
		},
	}
	scenarioPath, _ := testutil.SetupMockClaude(t, scenario)
	scenarioDir := filepath.Dir(scenarioPath)
	t.Setenv("MOCK_CLAUDE_PROJECT_ROOT", projectDir)

	if err := os.WriteFile(filepath.Join(scenarioDir, "epic-plan-output.txt"), []byte(epicPlanV3), 0644); err != nil {
		t.Fatalf("write epic plan: %v", err)
	}
	reviewIssues := "ISSUES:\n- [CRITICAL] Missing payments epic"
	if err := os.WriteFile(filepath.Join(scenarioDir, "review-issues.txt"), []byte(reviewIssues), 0644); err != nil {
		t.Fatalf("write review issues: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "patch-output.txt"), []byte(invalidPatch), 0644); err != nil {
		t.Fatalf("write invalid patch: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "fallback-output.txt"), []byte(fallbackContent), 0644); err != nil {
		t.Fatalf("write fallback: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "tasks.txt"), []byte(taskContent), 0644); err != nil {
		t.Fatalf("write tasks: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scenarioDir, "cross-review-output.txt"), []byte("OK"), 0644); err != nil {
		t.Fatalf("write cross review: %v", err)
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
			{File: "prd.md", Role: "requirements", Content: manyFRsContent()},
		},
		Mode: "auto",
	}

	err := Run(context.Background(), cfg, opts)
	if err != nil {
		t.Fatalf("Run() error: %v", err)
	}

	// Verify per-epic files were written (fallback succeeded, plan continues).
	for epicNum, epicID := range []string{"auth", "api"} {
		path := filepath.Join(projectDir, fmt.Sprintf("epic-%d-%s.md", epicNum+1, epicID))
		if _, readErr := os.ReadFile(path); readErr != nil {
			t.Fatalf("per-epic file %q not created after fallback: %v", epicID, readErr)
		}
	}
}

// TestStageInputFiles_NestedPath verifies that stageInputFiles creates parent
// directories for inputs with subdirectory paths (e.g. "docs/prd.md").
// Regression test for: os.WriteFile fails when parent dir doesn't exist.
func TestStageInputFiles_NestedPath(t *testing.T) {
	inputs := []PlanInput{
		{File: "docs/prd.md", Content: []byte("# PRD")},
		{File: "docs/architecture.md", Content: []byte("# Arch")},
		{File: "flat.md", Content: []byte("# Flat")},
	}
	tmpDir, staged, err := stageInputFiles(inputs)
	if err != nil {
		t.Fatalf("stageInputFiles() error: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	for _, s := range staged {
		if s.AbsPath == "" {
			t.Errorf("AbsPath not set for %q", s.File)
		}
		if _, statErr := os.Stat(s.AbsPath); statErr != nil {
			t.Errorf("staged file %q not found: %v", s.AbsPath, statErr)
		}
	}
}
