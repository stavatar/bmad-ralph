package plan

import (
	"strings"
	"testing"
)

func TestLookupStackHints_KnownStacks(t *testing.T) {
	tests := []struct {
		stack        string
		wantName     string
		wantModule   string
	}{
		{stack: "go", wantName: "go", wantModule: "packages"},
		{stack: "typescript", wantName: "typescript", wantModule: "modules"},
		{stack: "python", wantName: "python", wantModule: "modules"},
		{stack: "java", wantName: "java", wantModule: "packages"},
		{stack: "rust", wantName: "rust", wantModule: "crates"},
	}

	for _, tt := range tests {
		t.Run(tt.stack, func(t *testing.T) {
			hints := LookupStackHints(tt.stack)
			if hints == nil {
				t.Fatalf("LookupStackHints(%q) = nil, want non-nil", tt.stack)
			}
			if hints.Name != tt.wantName {
				t.Errorf("Name = %q, want %q", hints.Name, tt.wantName)
			}
			if hints.ModuleTerm != tt.wantModule {
				t.Errorf("ModuleTerm = %q, want %q", hints.ModuleTerm, tt.wantModule)
			}
		})
	}
}

func TestLookupStackHints_EmptyString(t *testing.T) {
	hints := LookupStackHints("")
	if hints != nil {
		t.Errorf("LookupStackHints(\"\") = %+v, want nil", hints)
	}
}

func TestLookupStackHints_UnknownStack(t *testing.T) {
	hints := LookupStackHints("cobol")
	if hints != nil {
		t.Errorf("LookupStackHints(\"cobol\") = %+v, want nil", hints)
	}
}

func TestStackHints_RequiredFields(t *testing.T) {
	stacks := []string{"go", "typescript", "python", "java", "rust"}

	for _, stack := range stacks {
		t.Run(stack, func(t *testing.T) {
			hints := LookupStackHints(stack)
			if hints == nil {
				t.Fatalf("LookupStackHints(%q) = nil", stack)
			}
			if hints.Name == "" {
				t.Error("Name is empty")
			}
			if hints.ModuleTerm == "" {
				t.Error("ModuleTerm is empty")
			}
			if hints.ContractExample == "" {
				t.Error("ContractExample is empty")
			}
			if hints.ContractTemplate == "" {
				t.Error("ContractTemplate is empty")
			}
			if hints.ExamplesSection == "" {
				t.Error("ExamplesSection is empty")
			}
			if hints.ReviewExample == "" {
				t.Error("ReviewExample is empty")
			}
		})
	}
}

func TestStackMarkers_Order(t *testing.T) {
	if len(StackMarkers) == 0 {
		t.Fatal("StackMarkers is empty")
	}

	// go.mod should be first
	if StackMarkers[0].File != "go.mod" {
		t.Errorf("first marker = %q, want \"go.mod\"", StackMarkers[0].File)
	}

	// Verify all markers have non-empty fields
	for i, m := range StackMarkers {
		if m.File == "" {
			t.Errorf("StackMarkers[%d].File is empty", i)
		}
		if m.Stack == "" {
			t.Errorf("StackMarkers[%d].Stack is empty", i)
		}
	}
}

func TestPrompt_Plan_WithGoStack(t *testing.T) {
	inputs := []PlanInput{
		{File: "prd.md", Role: "requirements", Content: []byte("# PRD\nBuild something")},
	}

	got, err := GeneratePrompt(inputs, "docs/sprint-tasks.md", false, "", "", "go", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Go-specific content should be present
	if !strings.Contains(got, "packages") {
		t.Error("missing Go module term 'packages'")
	}
	if !strings.Contains(got, "config/config.go") {
		t.Error("missing Go-specific file path in examples")
	}
	if !strings.Contains(got, "func X(a T)") {
		t.Error("missing Go-specific contract example")
	}

	// Generic fallback should NOT be present
	if strings.Contains(got, "modules/packages") {
		t.Error("generic 'modules/packages' should not appear with Go stack")
	}
}

func TestPrompt_Plan_NoStack(t *testing.T) {
	inputs := []PlanInput{
		{File: "prd.md", Role: "requirements", Content: []byte("# PRD\nBuild something")},
	}

	got, err := GeneratePrompt(inputs, "docs/sprint-tasks.md", false, "", "", "", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Generic content should be present
	if !strings.Contains(got, "modules/packages") {
		t.Error("missing generic 'modules/packages' term")
	}
	if !strings.Contains(got, "FunctionOrClassName") {
		t.Error("missing generic contract template")
	}

	// Go-specific content should NOT be present
	if strings.Contains(got, "config/config.go") {
		t.Error("Go-specific path should not appear without stack")
	}
}

func TestPrompt_Review_WithGoStack(t *testing.T) {
	inputs := []PlanInput{
		{File: "prd.md", Role: "requirements", Content: []byte("# PRD\nFR1: Auth")},
	}

	got, err := GenerateReviewPrompt(inputs, "- [ ] Task\n  source: prd.md#FR1", "go")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Go-specific review example
	if !strings.Contains(got, "config/config.go") {
		t.Error("missing Go-specific file in review example")
	}
	if !strings.Contains(got, "package boundary") {
		t.Error("missing Go-specific 'package boundary' in review")
	}
}

func TestPrompt_Review_NoStack(t *testing.T) {
	inputs := []PlanInput{
		{File: "prd.md", Role: "requirements", Content: []byte("# PRD\nFR1: Auth")},
	}

	got, err := GenerateReviewPrompt(inputs, "- [ ] Task\n  source: prd.md#FR1", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Generic review example
	if !strings.Contains(got, "module boundary") {
		t.Error("missing generic 'module boundary' in review")
	}
}

func TestPrompt_EpicTasks_WithTypeScriptStack(t *testing.T) {
	got, err := GenerateEpicTasksPrompt(
		"Auth System",
		"Build auth.",
		"No deps.",
		[]string{"src/config.ts"},
		"typescript",
		"",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(got, "modules") {
		t.Error("missing TypeScript module term")
	}
	// epic-tasks.md uses intermediate granularity (AC-5.1.2), not stack-specific contract examples
	if !strings.Contains(got, "assumes {package} provides {capability}") {
		t.Error("missing intermediate granularity contract pattern")
	}
}
