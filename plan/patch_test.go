package plan

import (
	"strings"
	"testing"
)

func TestPatchPrompt_EpicPlan(t *testing.T) {
	issues := "- [CRITICAL] Missing epic for user authentication (FR1)"
	originalPlan := `epics:
  - id: "api"
    title: "API Gateway"
    depends_on: []
    shared_files: []

## api: API Gateway

Build the API gateway layer.`

	got, err := GenerateEpicPlanPatchPrompt(issues, originalPlan, "")
	if err != nil {
		t.Fatalf("GenerateEpicPlanPatchPrompt error: %v", err)
	}

	// Verify issues text injected
	if !strings.Contains(got, "Missing epic for user authentication") {
		t.Error("missing issues text in output")
	}

	// Verify original plan content injected
	if !strings.Contains(got, "API Gateway") {
		t.Error("missing original plan content in output")
	}

	// Verify patch contract keywords (AC-3.3.1)
	if !strings.Contains(got, "CAN add") {
		t.Error("missing patch contract rule: CAN add")
	}
	if !strings.Contains(got, "CAN change/fix") {
		t.Error("missing patch contract rule: CAN change/fix")
	}
	if !strings.Contains(got, "SHOULD NOT") {
		t.Error("missing patch contract rule: SHOULD NOT")
	}
	if !strings.Contains(got, "CANNOT") {
		t.Error("missing patch contract rule: CANNOT")
	}
	if !strings.Contains(got, "Count invariant") {
		t.Error("missing patch contract rule: Count invariant")
	}

	// Verify scope-specific terms (epic plan, not tasks)
	if !strings.Contains(got, "epic plan") {
		t.Error("missing scope-specific 'epic plan' term")
	}
	if !strings.Contains(got, "epics") {
		t.Error("missing scope-specific 'epics' term in contract")
	}

	// Verify NO unreplaced placeholders (AC-3.3.4)
	if strings.Contains(got, "__ISSUES__") {
		t.Error("unreplaced __ISSUES__ placeholder")
	}
	if strings.Contains(got, "__CONTENT__") {
		t.Error("unreplaced __CONTENT__ placeholder")
	}

	// Verify response format instruction
	if !strings.Contains(got, "epic_plan.md") {
		t.Error("missing epic_plan.md reference in response format")
	}

	// Golden file comparison
	goldenTest(t, "TestPatchPrompt_EpicPlan.golden", got)
}

func TestPatchPrompt_Tasks(t *testing.T) {
	issues := "- [HIGH] Task 3 bundles config + CLI wiring; split into two tasks"
	originalTasks := `- [ ] Task 1: Add config field
  source: prd.md#FR1
- [ ] Task 2: Wire CLI flag
  source: prd.md#FR2
- [ ] Task 3: Implement config loading and wire CLI flag
  source: prd.md#FR3`
	epicID := "auth-system"

	got, err := GenerateTasksPatchPrompt(issues, originalTasks, epicID, "")
	if err != nil {
		t.Fatalf("GenerateTasksPatchPrompt error: %v", err)
	}

	// Verify issues text injected
	if !strings.Contains(got, "Task 3 bundles config") {
		t.Error("missing issues text in output")
	}

	// Verify original content injected
	if !strings.Contains(got, "Add config field") {
		t.Error("missing original tasks content in output")
	}

	// Verify epicID injected
	if !strings.Contains(got, "auth-system") {
		t.Error("missing epic ID in output")
	}

	// Verify patch contract keywords (AC-3.3.1)
	if !strings.Contains(got, "CAN add") {
		t.Error("missing patch contract rule: CAN add")
	}
	if !strings.Contains(got, "CAN change/fix") {
		t.Error("missing patch contract rule: CAN change/fix")
	}
	if !strings.Contains(got, "SHOULD NOT") {
		t.Error("missing patch contract rule: SHOULD NOT")
	}
	if !strings.Contains(got, "CANNOT") {
		t.Error("missing patch contract rule: CANNOT")
	}
	if !strings.Contains(got, "Count invariant") {
		t.Error("missing patch contract rule: Count invariant")
	}

	// Verify scope-specific terms (tasks, not epics)
	if !strings.Contains(got, "task plan") {
		t.Error("missing scope-specific 'task plan' term")
	}
	if !strings.Contains(got, "tasks") {
		t.Error("missing scope-specific 'tasks' term in contract")
	}

	// Verify NO unreplaced placeholders (AC-3.3.4)
	if strings.Contains(got, "__ISSUES__") {
		t.Error("unreplaced __ISSUES__ placeholder")
	}
	if strings.Contains(got, "__CONTENT__") {
		t.Error("unreplaced __CONTENT__ placeholder")
	}
	if strings.Contains(got, "__EPIC_ID__") {
		t.Error("unreplaced __EPIC_ID__ placeholder")
	}

	// Verify response format instruction
	if !strings.Contains(got, "sprint-tasks.md") {
		t.Error("missing sprint-tasks.md reference in response format")
	}

	// Golden file comparison
	goldenTest(t, "TestPatchPrompt_Tasks.golden", got)
}

func TestPatchPrompt_EpicPlan_WithStack(t *testing.T) {
	got, err := GenerateEpicPlanPatchPrompt(
		"- [MEDIUM] Missing shared_files for config",
		"epics:\n  - id: core\n    title: Core",
		"go",
	)
	if err != nil {
		t.Fatalf("GenerateEpicPlanPatchPrompt error: %v", err)
	}

	// Go-specific hints should be present (AC-3.3.3)
	if !strings.Contains(got, "packages") {
		t.Error("missing Go module term 'packages'")
	}
	if !strings.Contains(got, "Stack Guidance") {
		t.Error("missing Stack Guidance section")
	}
}

func TestPatchPrompt_EpicPlan_NoStack(t *testing.T) {
	got, err := GenerateEpicPlanPatchPrompt(
		"- [MEDIUM] Missing shared_files for config",
		"epics:\n  - id: core\n    title: Core",
		"",
	)
	if err != nil {
		t.Fatalf("GenerateEpicPlanPatchPrompt error: %v", err)
	}

	// No stack-specific content (AC-3.3.3)
	if strings.Contains(got, "Stack Guidance") {
		t.Error("Stack Guidance should not appear without stack")
	}
	if strings.Contains(got, "packages") {
		t.Error("Go-specific 'packages' should not appear without stack")
	}
}

func TestPatchPrompt_Tasks_WithStack(t *testing.T) {
	got, err := GenerateTasksPatchPrompt(
		"- [HIGH] Task needs splitting",
		"- [ ] Task 1\n  source: prd.md#FR1",
		"auth",
		"go",
	)
	if err != nil {
		t.Fatalf("GenerateTasksPatchPrompt error: %v", err)
	}

	// Go-specific hints should be present (AC-3.3.3)
	if !strings.Contains(got, "packages") {
		t.Error("missing Go module term 'packages'")
	}
	if !strings.Contains(got, "Stack Guidance") {
		t.Error("missing Stack Guidance section")
	}
}

func TestPatchPrompt_Tasks_NoStack(t *testing.T) {
	got, err := GenerateTasksPatchPrompt(
		"- [HIGH] Task needs splitting",
		"- [ ] Task 1\n  source: prd.md#FR1",
		"auth",
		"",
	)
	if err != nil {
		t.Fatalf("GenerateTasksPatchPrompt error: %v", err)
	}

	// No stack-specific content (AC-3.3.3)
	if strings.Contains(got, "Stack Guidance") {
		t.Error("Stack Guidance should not appear without stack")
	}
	if strings.Contains(got, "packages") {
		t.Error("Go-specific 'packages' should not appear without stack")
	}
}

func TestGenerateEpicPlanPatchPrompt_EmptyIssues(t *testing.T) {
	got, err := GenerateEpicPlanPatchPrompt(
		"",
		"epics:\n  - id: core\n    title: Core",
		"",
	)
	if err != nil {
		t.Fatalf("GenerateEpicPlanPatchPrompt error: %v", err)
	}

	// Empty issues should still produce valid prompt (issues section is empty but present)
	if !strings.Contains(got, "Patch Contract") {
		t.Error("missing Patch Contract section with empty issues")
	}
	if strings.Contains(got, "__ISSUES__") {
		t.Error("unreplaced __ISSUES__ placeholder with empty issues")
	}
}

func TestGenerateTasksPatchPrompt_EmptyEpicID(t *testing.T) {
	got, err := GenerateTasksPatchPrompt(
		"- [HIGH] Task issue",
		"- [ ] Task 1\n  source: prd.md#FR1",
		"",
		"",
	)
	if err != nil {
		t.Fatalf("GenerateTasksPatchPrompt error: %v", err)
	}

	// Empty epicID should still produce valid prompt
	if !strings.Contains(got, "Patch Contract") {
		t.Error("missing Patch Contract section with empty epicID")
	}
	if strings.Contains(got, "__EPIC_ID__") {
		t.Error("unreplaced __EPIC_ID__ placeholder with empty epicID")
	}
}
