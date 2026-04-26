package plan

import (
	"fmt"
	"testing"
)

// TestValidateEpicPlan_ValidPlan verifies that a correct plan with 3 epics,
// dependencies, and markdown sections returns an empty ValidationError slice (AC-1.1.1).
func TestValidateEpicPlan_ValidPlan(t *testing.T) {
	content := []byte(`---
epics:
  - id: auth
    title: Authentication
    depends_on: []
  - id: api
    title: API Layer
    depends_on: [auth]
  - id: ui
    title: User Interface
    depends_on: [api]
---

## auth: Authentication

Auth implementation details.

## api: API Layer

API implementation details.

## ui: User Interface

UI implementation details.
`)
	errs := ValidateEpicPlan(content)
	if len(errs) != 0 {
		t.Fatalf("ValidateEpicPlan() returned %d errors, want 0: %+v", len(errs), errs)
	}
}

// TestValidateEpicPlan_SingleEpicNoDeps verifies a single epic with no
// dependencies is valid.
func TestValidateEpicPlan_SingleEpicNoDeps(t *testing.T) {
	content := []byte(`---
epics:
  - id: core
    title: Core Feature
    depends_on: []
---

## core: Core Feature

Core implementation.
`)
	errs := ValidateEpicPlan(content)
	if len(errs) != 0 {
		t.Fatalf("ValidateEpicPlan() returned %d errors, want 0: %+v", len(errs), errs)
	}
}

// TestValidateEpicPlan_Checks is a table-driven test covering each of the 9 checks (AC-1.1.2).
// Each case provides content with exactly one structural violation.
func TestValidateEpicPlan_Checks(t *testing.T) {
	tests := []struct {
		name      string
		content   []byte
		wantField string
		wantFatal bool
	}{
		{
			name:      "check 1 yaml_parse invalid YAML",
			content:   []byte(`{not valid yaml: [`),
			wantField: "yaml_parse",
			wantFatal: true,
		},
		{
			name: "check 2 id_format invalid characters",
			content: []byte(`---
epics:
  - id: "UPPER_CASE"
    title: Bad ID
    depends_on: []
---

## UPPER_CASE: Bad ID

Details.
`),
			wantField: "id_format",
			wantFatal: true,
		},
		{
			name: "check 3 id_unique duplicate IDs",
			content: []byte(`---
epics:
  - id: auth
    title: Authentication
    depends_on: []
  - id: auth
    title: Auth Again
    depends_on: []
---

## auth: Authentication

Details.
`),
			wantField: "id_unique",
			wantFatal: true,
		},
		{
			name: "check 4 dep_ref unknown dependency",
			content: []byte(`---
epics:
  - id: api
    title: API Layer
    depends_on: [nonexistent]
---

## api: API Layer

Details.
`),
			wantField: "dep_ref",
			wantFatal: true,
		},
		{
			name: "check 5 dag_cycle circular dependency",
			content: []byte(`---
epics:
  - id: alpha
    title: Alpha
    depends_on: [beta]
  - id: beta
    title: Beta
    depends_on: [alpha]
---

## alpha: Alpha

Details.

## beta: Beta

Details.
`),
			wantField: "dag_cycle",
			wantFatal: true,
		},
		{
			name: "check 6 markdown_section missing section",
			content: []byte(`---
epics:
  - id: auth
    title: Authentication
    depends_on: []
  - id: api
    title: API Layer
    depends_on: [auth]
---

## auth: Authentication

Auth details.
`),
			wantField: "markdown_section",
			wantFatal: true,
		},
		{
			name:      "check 7 epic_count zero epics",
			content:   []byte(`epics: []`),
			wantField: "epic_count",
			wantFatal: true,
		},
		{
			name: "check 8 interface_consistency placeholder passes",
			content: []byte(`---
epics:
  - id: infra
    title: Infrastructure
    depends_on: []
  - id: service
    title: Service
    depends_on: [infra]
---

## infra: Infrastructure

Provides database interface.

## service: Service

Uses database interface from infra.
`),
			wantField: "", // placeholder — no error expected
			wantFatal: false,
		},
		{
			name: "check 9 shared_files_overlap same wave conflict",
			content: []byte(`---
epics:
  - id: epic-a
    title: Epic A
    depends_on: []
    shared_files: [config.yaml]
  - id: epic-b
    title: Epic B
    depends_on: []
    shared_files: [config.yaml]
---

## epic-a: Epic A

Details.

## epic-b: Epic B

Details.
`),
			wantField: "shared_files_overlap",
			wantFatal: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errs := ValidateEpicPlan(tt.content)

			// Check 8 placeholder: expect no errors.
			if tt.wantField == "" {
				if len(errs) != 0 {
					t.Fatalf("expected no errors, got %d: %+v", len(errs), errs)
				}
				return
			}

			if len(errs) == 0 {
				t.Fatalf("expected at least 1 ValidationError with Field=%q, got none", tt.wantField)
			}

			// Find the matching error (there may be multiple).
			found := false
			for _, e := range errs {
				if e.Field == tt.wantField {
					found = true
					// AC-1.1.3: Fatal value matches.
					if e.Fatal != tt.wantFatal {
						t.Errorf("Field=%q: Fatal = %v, want %v", e.Field, e.Fatal, tt.wantFatal)
					}
					// AC-1.1.4: Fix is non-empty.
					if e.Fix == "" {
						t.Errorf("Field=%q: Fix must be non-empty", e.Field)
					}
					// Message is non-empty.
					if e.Message == "" {
						t.Errorf("Field=%q: Message must be non-empty", e.Field)
					}
					break
				}
			}
			if !found {
				t.Errorf("no ValidationError with Field=%q found in %+v", tt.wantField, errs)
			}
		})
	}
}

// TestValidateEpicPlan_EpicCountTooMany verifies that 21 epics triggers epic_count error.
func TestValidateEpicPlan_EpicCountTooMany(t *testing.T) {
	// Build YAML with 21 epics and corresponding markdown sections.
	yaml := "---\nepics:\n"
	md := ""
	for i := 1; i <= 21; i++ {
		id := fmt.Sprintf("epic-%d", i)
		yaml += fmt.Sprintf("  - id: %s\n    title: Epic %d\n    depends_on: []\n", id, i)
		md += fmt.Sprintf("\n## %s: Epic %d\n\nDetails.\n", id, i)
	}
	content := []byte(yaml + "---\n" + md)

	errs := ValidateEpicPlan(content)
	found := false
	for _, e := range errs {
		if e.Field == "epic_count" {
			found = true
			if !e.Fatal {
				t.Errorf("epic_count error should be Fatal=true")
			}
			if e.Fix == "" {
				t.Errorf("epic_count error Fix must be non-empty")
			}
		}
	}
	if !found {
		t.Fatalf("expected epic_count error for 21 epics, got: %+v", errs)
	}
}

// TestValidateEpicPlan_Determinism verifies that 10 repeated calls with
// the same input produce identical results (AC-1.1.5).
func TestValidateEpicPlan_Determinism(t *testing.T) {
	content := []byte(`---
epics:
  - id: auth
    title: Authentication
    depends_on: []
  - id: api
    title: API Layer
    depends_on: [auth]
---

## auth: Authentication

Auth details.

## api: API Layer

API details.
`)

	baseline := ValidateEpicPlan(content)
	for i := 1; i < 10; i++ {
		result := ValidateEpicPlan(content)
		if len(result) != len(baseline) {
			t.Fatalf("run %d: got %d errors, baseline has %d", i, len(result), len(baseline))
		}
		for j := range result {
			if result[j] != baseline[j] {
				t.Errorf("run %d, error %d: got %+v, baseline %+v", i, j, result[j], baseline[j])
			}
		}
	}
}

// TestHasFatalErrors verifies the hasFatalErrors helper.
func TestHasFatalErrors(t *testing.T) {
	tests := []struct {
		name string
		errs []ValidationError
		want bool
	}{
		{
			name: "nil slice",
			errs: nil,
			want: false,
		},
		{
			name: "empty slice",
			errs: []ValidationError{},
			want: false,
		},
		{
			name: "only warnings",
			errs: []ValidationError{
				{Field: "shared_files_overlap", Fatal: false},
			},
			want: false,
		},
		{
			name: "one fatal",
			errs: []ValidationError{
				{Field: "yaml_parse", Fatal: true},
			},
			want: true,
		},
		{
			name: "mixed fatal and warning",
			errs: []ValidationError{
				{Field: "shared_files_overlap", Fatal: false},
				{Field: "dag_cycle", Fatal: true},
			},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := hasFatalErrors(tt.errs)
			if got != tt.want {
				t.Errorf("hasFatalErrors() = %v, want %v", got, tt.want)
			}
		})
	}
}

// --- ValidateTasksPlan tests ---

// TestValidateTasksPlan_ValidTasks verifies that correct tasks content
// with source fields and matching inputFiles returns an empty slice (AC-1.2.1).
func TestValidateTasksPlan_ValidTasks(t *testing.T) {
	content := []byte(`## Story 1.1: Authentication

- [ ] [SETUP] Create database schema
  source: prd.md#FR3
- [ ] Implement login endpoint
  source: prd.md#FR1
- [ ] Add JWT validation
  source: architecture.md#Security
`)
	inputFiles := []string{"prd.md", "architecture.md"}

	errs := ValidateTasksPlan(content, inputFiles)
	if len(errs) != 0 {
		t.Fatalf("ValidateTasksPlan() returned %d errors, want 0: %+v", len(errs), errs)
	}
}

// TestValidateTasksPlan_Checks is a table-driven test covering each of the 6 checks (AC-1.2.2).
func TestValidateTasksPlan_Checks(t *testing.T) {
	tests := []struct {
		name       string
		content    []byte
		inputFiles []string
		wantField  string
		wantFatal  bool
	}{
		{
			name:       "check 1 task_parse no open tasks",
			content:    []byte("## Story\n\n- [x] Done task\n  source: prd.md#FR1\n"),
			inputFiles: []string{"prd.md"},
			wantField:  "task_parse",
			wantFatal:  true,
		},
		{
			name:       "check 2 source_ref missing source",
			content:    []byte("- [ ] Implement login endpoint\n\n- [ ] Add tests\n  source: prd.md#FR2\n"),
			inputFiles: []string{"prd.md"},
			wantField:  "source_ref",
			wantFatal:  true,
		},
		{
			name:       "check 3 source_valid unknown file",
			content:    []byte("- [ ] Implement login\n  source: nonexistent.md#FR1\n"),
			inputFiles: []string{"prd.md"},
			wantField:  "source_valid",
			wantFatal:  true,
		},
		{
			name:       "check 4 file_limit too many files",
			content:    []byte("- [ ] Update config.go, handler.go, service.go, repo.go, and model.go\n  source: prd.md#FR1\n"),
			inputFiles: []string{"prd.md"},
			wantField:  "file_limit",
			wantFatal:  false,
		},
		{
			name: "check 5 setup_order violated",
			content: []byte(`- [ ] Implement feature
  source: prd.md#FR1
- [ ] [SETUP] Create migration
  source: prd.md#FR2
`),
			inputFiles: []string{"prd.md"},
			wantField:  "setup_order",
			wantFatal:  false,
		},
		{
			name: "check 6 duplicate_task similar descriptions",
			content: []byte(`- [ ] Implement user login endpoint for authentication
  source: prd.md#FR1
- [ ] Implement user login endpoint for authentication flow
  source: prd.md#FR2
`),
			inputFiles: []string{"prd.md"},
			wantField:  "duplicate_task",
			wantFatal:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errs := ValidateTasksPlan(tt.content, tt.inputFiles)

			if len(errs) == 0 {
				t.Fatalf("expected at least 1 ValidationError with Field=%q, got none", tt.wantField)
			}

			found := false
			for _, e := range errs {
				if e.Field == tt.wantField {
					found = true
					if e.Fatal != tt.wantFatal {
						t.Errorf("Field=%q: Fatal = %v, want %v", e.Field, e.Fatal, tt.wantFatal)
					}
					if e.Fix == "" {
						t.Errorf("Field=%q: Fix must be non-empty", e.Field)
					}
					if e.Message == "" {
						t.Errorf("Field=%q: Message must be non-empty", e.Field)
					}
					break
				}
			}
			if !found {
				t.Errorf("no ValidationError with Field=%q found in %+v", tt.wantField, errs)
			}
		})
	}
}

// TestValidateTasksPlan_MarkerInMiddleIsNotTask verifies that a task marker
// appearing in the middle of a description line (not at the start) is NOT
// counted as a task. This guards against the former Contains-based detection
// that would produce false positives for text like "avoid - [ ] pattern".
func TestValidateTasksPlan_MarkerInMiddleIsNotTask(t *testing.T) {
	// The only line containing "- [ ]" is embedded in the description text, not
	// at the beginning of the line. ValidateTasksPlan must report task_parse
	// (no open tasks found) rather than treating the embedded marker as a task.
	content := []byte("Do not write tasks like this - [ ] embedded in prose\n")
	errs := ValidateTasksPlan(content, nil)
	if len(errs) == 0 {
		t.Fatal("ValidateTasksPlan(): expected task_parse error for marker embedded in prose, got none")
	}
	found := false
	for _, e := range errs {
		if e.Field == "task_parse" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected task_parse error, got: %+v", errs)
	}
}

// TestValidateTasksPlan_Determinism verifies 10 repeated calls produce identical results (AC-1.2.4).
func TestValidateTasksPlan_Determinism(t *testing.T) {
	content := []byte(`- [ ] Implement login
  source: prd.md#FR1
- [ ] Add tests
  source: prd.md#FR2
`)
	inputFiles := []string{"prd.md"}

	baseline := ValidateTasksPlan(content, inputFiles)
	for i := 1; i < 10; i++ {
		result := ValidateTasksPlan(content, inputFiles)
		if len(result) != len(baseline) {
			t.Fatalf("run %d: got %d errors, baseline has %d", i, len(result), len(baseline))
		}
		for j := range result {
			if result[j] != baseline[j] {
				t.Errorf("run %d, error %d: got %+v, baseline %+v", i, j, result[j], baseline[j])
			}
		}
	}
}

// TestJaccardSimilarity verifies the Jaccard similarity helper.
func TestJaccardSimilarity(t *testing.T) {
	tests := []struct {
		name string
		a, b string
		want float64
	}{
		{"identical", "hello world", "hello world", 1.0},
		{"empty both", "", "", 0.0},
		{"disjoint", "hello world", "foo bar", 0.0},
		{"partial overlap", "implement user login", "implement user registration", 0.5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := jaccardSimilarity(tt.a, tt.b)
			if got < tt.want-0.01 || got > tt.want+0.01 {
				t.Errorf("jaccardSimilarity(%q, %q) = %f, want ~%f", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

// --- Story v3-5.1: IsLegacyFormat ---

// TestIsLegacyFormat_TableDriven covers V1, V2/V3, empty, and edge cases (AC-7.1.1, 7.1.2).
func TestIsLegacyFormat_TableDriven(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    bool
	}{
		{
			name:    "empty content",
			content: "",
			want:    true,
		},
		{
			name:    "V1 plain markdown tasks",
			content: "# Sprint Tasks\n\n- [ ] Build core module\n- [ ] Add auth\n- [x] Setup CI\n",
			want:    true,
		},
		{
			name:    "V2 with epic-plan YAML",
			content: "---\nepics:\n  - id: \"core\"\n    title: \"Core\"\n    depends_on: []\n    shared_files: []\n---\n\n## core: Core\n\nBuild core.\n",
			want:    false,
		},
		{
			name:    "V3 full plan",
			content: "---\nepics:\n  - id: \"core\"\n    title: \"Core module\"\n    depends_on: []\n    shared_files: []\n  - id: \"auth\"\n    title: \"Auth\"\n    depends_on: [\"core\"]\n    shared_files: []\n---\n\n## core: Core module\n\nBuild base types.\n\n## auth: Auth\n\nAuth on top of core.\n",
			want:    false,
		},
		{
			name:    "YAML frontmatter without epics field",
			content: "---\ntitle: My Plan\nauthor: test\n---\n\n# Tasks\n- [ ] Do stuff\n",
			want:    true,
		},
		{
			name:    "no closing YAML delimiter",
			content: "---\nepics:\n  - id: foo\n\n# Tasks\n",
			want:    true,
		},
		{
			name:    "whitespace only",
			content: "   \n\n  ",
			want:    true,
		},
		{
			name:    "epics line with trailing content",
			content: "---\nepics: []\n---\n\nEmpty plan.\n",
			want:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := IsLegacyFormat([]byte(tt.content))
			if got != tt.want {
				t.Errorf("IsLegacyFormat() = %v, want %v", got, tt.want)
			}
		})
	}
}
