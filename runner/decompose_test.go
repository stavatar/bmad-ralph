package runner

import (
	"errors"
	"strings"
	"testing"

	"github.com/bmad-ralph/bmad-ralph/config"
)

// validCfg returns a Config with the fields DecomposeTask/ValidateDecomposition read,
// all set to valid values. Mutate returned pointer in tests for boundary cases.
func validCfg() *config.Config {
	return &config.Config{
		ClaudeCommand:         "claude",
		MaxDecomposeDepth:     config.DefaultMaxDecomposeDepth,
		DecomposeBranchFactor: config.DefaultDecomposeBranchFactor,
		DiagnosticModel:       "claude-haiku-4-5",
	}
}

// TestDecomposeTemplate_Parses — embedded decompose.md is a valid Go template (AC-D1.3).
func TestDecomposeTemplate_Parses(t *testing.T) {
	if decomposeTemplate == "" {
		t.Fatal("decomposeTemplate is empty — go:embed failed")
	}
	td := config.TemplateData{
		HasVerifyOutput:   true,
		HasLearnings:      true,
		HasFileTree:       true,
		HasRecentFindings: true,
		HasArtifacts:      true,
		Depth:             1,
	}
	replacements := map[string]string{
		"__TASK_TEXT__":       "create docker/judge0.conf",
		"__VERIFY_OUTPUT__":   "FAIL: compose up",
		"__FILE_TREE__":       "docker/",
		"__LEARNINGS__":       "always verify",
		"__RECENT_FINDINGS__": "- [HIGH] missing file",
		"__ARTIFACTS__":       "docker/judge0.conf",
	}
	if _, err := config.AssemblePrompt(decomposeTemplate, td, replacements); err != nil {
		t.Fatalf("AssemblePrompt failed: %v", err)
	}
}

// TestDecomposeTemplate_DepthSections — each depth selects exactly ONE strategy section (AC-D1.3).
func TestDecomposeTemplate_DepthSections(t *testing.T) {
	tests := []struct {
		name           string
		depth          int
		wantSubstrings []string
		notSubstrings  []string
	}{
		{
			name:           "depth 0 root strategy",
			depth:          0,
			wantSubstrings: []string{"depth=0", "most natural boundary"},
			notSubstrings:  []string{"depth 1", "depth 2", "depth 3"},
		},
		{
			name:           "depth 1 by files",
			depth:          1,
			wantSubstrings: []string{"depth=1", "by files", "one subtask per file"},
			notSubstrings:  []string{"feature-slots", "atomically"},
		},
		{
			name:           "depth 2 by feature-slots",
			depth:          2,
			wantSubstrings: []string{"depth=2", "feature-slots"},
			notSubstrings:  []string{"by files", "atomically"},
		},
		{
			name:           "depth 3 atomically",
			depth:          3,
			wantSubstrings: []string{"depth=3", "atomically"},
			notSubstrings:  []string{"by files", "feature-slots"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			td := config.TemplateData{Depth: tc.depth}
			prompt, err := config.AssemblePrompt(decomposeTemplate, td, map[string]string{
				"__TASK_TEXT__": "parent",
			})
			if err != nil {
				t.Fatalf("AssemblePrompt: %v", err)
			}
			for _, want := range tc.wantSubstrings {
				if !strings.Contains(prompt, want) {
					t.Errorf("depth=%d: prompt missing %q", tc.depth, want)
				}
			}
			for _, notWant := range tc.notSubstrings {
				if strings.Contains(prompt, notWant) {
					t.Errorf("depth=%d: prompt should not contain %q", tc.depth, notWant)
				}
			}
		})
	}
}

// TestDecomposeTemplate_OptionalSectionsOmitted — symmetric absence test: when no Has*-flags set,
// all 5 optional section headers are absent from the assembled prompt (AC-D1.2).
func TestDecomposeTemplate_OptionalSectionsOmitted(t *testing.T) {
	prompt, err := config.AssemblePrompt(decomposeTemplate, config.TemplateData{Depth: 1}, map[string]string{
		"__TASK_TEXT__": "x",
	})
	if err != nil {
		t.Fatalf("AssemblePrompt: %v", err)
	}
	notWant := []string{
		"## Recent Review Findings",
		"## Files Touched So Far",
		"## Verify Command Errors",
		"## Project File Tree",
		"## Project Learnings",
	}
	for _, h := range notWant {
		if strings.Contains(prompt, h) {
			t.Errorf("optional header %q must be absent when no Has*-flags set", h)
		}
	}
}

// TestDecomposeTemplate_StrictBlock — Strict=true adds STRICT RETRY directive, Strict=false omits it (AC-D1.5).
func TestDecomposeTemplate_StrictBlock(t *testing.T) {
	replacements := map[string]string{"__TASK_TEXT__": "x"}

	promptNormal, err := config.AssemblePrompt(decomposeTemplate, config.TemplateData{Depth: 1}, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt normal: %v", err)
	}
	if strings.Contains(promptNormal, "STRICT RETRY") {
		t.Error("Strict=false: STRICT RETRY directive must be absent")
	}

	promptStrict, err := config.AssemblePrompt(decomposeTemplate, config.TemplateData{Depth: 1, Strict: true}, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt strict: %v", err)
	}
	if !strings.Contains(promptStrict, "STRICT RETRY") {
		t.Error("Strict=true: STRICT RETRY directive must be present")
	}
	if !strings.Contains(promptStrict, "80% of parent") {
		t.Error("Strict=true: retry directive must reference the 80% invariant")
	}
}

// TestDecomposeTemplate_InvariantsListed — all 5 invariants appear in prompt (AC-D1.4).
func TestDecomposeTemplate_InvariantsListed(t *testing.T) {
	prompt, err := config.AssemblePrompt(decomposeTemplate, config.TemplateData{Depth: 1}, map[string]string{
		"__TASK_TEXT__": "x",
	})
	if err != nil {
		t.Fatalf("AssemblePrompt: %v", err)
	}
	wantPhrases := []string{
		"Branching",
		"2, 3, or 4 subtasks",
		"Scope reduction",
		"80%",
		"Single-line text",
		"No file splits",
		"Convergence",
	}
	for _, p := range wantPhrases {
		if !strings.Contains(prompt, p) {
			t.Errorf("prompt missing invariant phrase %q", p)
		}
	}
}

// TestParseSubtasks — response format parser handles headers, Text:, AC: bullets (AC-D1.1 response shape).
func TestParseSubtasks(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantCount int
		wantTexts []string
		wantAC    [][]string
		wantErr   bool
	}{
		{
			name: "two subtasks happy path",
			input: `### Subtask 1
Text: create judge0.conf
AC:
- file exists under docker/
- listens on port 2358

### Subtask 2
Text: wire into compose
AC:
- compose up succeeds
`,
			wantCount: 2,
			wantTexts: []string{"create judge0.conf", "wire into compose"},
			wantAC: [][]string{
				{"file exists under docker/", "listens on port 2358"},
				{"compose up succeeds"},
			},
		},
		{
			name: "case-insensitive headers and fields",
			input: `### SUBTASK 1
TEXT: one
AC:
- a
### Subtask 2
text: two
Ac:
- b`,
			wantCount: 2,
			wantTexts: []string{"one", "two"},
			wantAC:    [][]string{{"a"}, {"b"}},
		},
		{
			name:    "empty response",
			input:   "no subtask blocks here",
			wantErr: true,
		},
		{
			name:  "only headers no body",
			input: "### Subtask 1\n### Subtask 2\n",
			// Parser returns 2 subtasks with empty fields — validation catches
			// the emptiness. parseSubtasks itself must not fail here (AC-D1.4 says
			// ValidateDecomposition owns the single-line/non-empty invariant).
			wantCount: 2,
			wantTexts: []string{"", ""},
			wantAC:    [][]string{nil, nil},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseSubtasks(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatal("want error, got nil")
				}
				if !strings.Contains(err.Error(), "runner: parse subtasks: no subtask blocks found") {
					t.Errorf("err = %q, want contains %q", err.Error(), "runner: parse subtasks: no subtask blocks found")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != tc.wantCount {
				t.Fatalf("len=%d, want %d (got=%+v)", len(got), tc.wantCount, got)
			}
			for i, s := range got {
				if s.Text != tc.wantTexts[i] {
					t.Errorf("subtask %d Text=%q, want %q", i, s.Text, tc.wantTexts[i])
				}
				if len(s.AC) != len(tc.wantAC[i]) {
					t.Errorf("subtask %d AC count=%d, want %d", i, len(s.AC), len(tc.wantAC[i]))
					continue
				}
				for j, ac := range s.AC {
					if ac != tc.wantAC[i][j] {
						t.Errorf("subtask %d AC[%d]=%q, want %q", i, j, ac, tc.wantAC[i][j])
					}
				}
			}
		})
	}
}

// TestValidateDecomposition — all invariant branches exercised (AC-D1.4).
func TestValidateDecomposition(t *testing.T) {
	parentAC := []string{
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", // 30
		"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", // 30
		"cccccccccccccccccccccccccccccc", // 30
	} // total = 90 bytes → 80% = 72 → 5*child ≤ 4*parent → child ≤ 72

	tests := []struct {
		name          string
		cfg           *config.Config
		parentAC      []string
		subs          []Subtask
		wantErr       bool
		wantErrPhrase string
	}{
		{
			name:     "valid 2 subtasks",
			cfg:      validCfg(),
			parentAC: parentAC,
			subs: []Subtask{
				{Text: "a", AC: []string{"short ac"}},      // 8
				{Text: "b", AC: []string{"another short"}}, // 13
			},
		},
		{
			name:     "valid 4 subtasks at branch limit",
			cfg:      validCfg(),
			parentAC: parentAC,
			subs: []Subtask{
				{Text: "a", AC: []string{"x"}},
				{Text: "b", AC: []string{"y"}},
				{Text: "c", AC: []string{"z"}},
				{Text: "d", AC: []string{"w"}},
			},
		},
		{
			name:          "too few subtasks (1)",
			cfg:           validCfg(),
			parentAC:      parentAC,
			subs:          []Subtask{{Text: "a", AC: []string{"x"}}},
			wantErr:       true,
			wantErrPhrase: "branching=1",
		},
		{
			name:     "too many subtasks (5 > branchFactor=4)",
			cfg:      validCfg(),
			parentAC: parentAC,
			subs: []Subtask{
				{Text: "a", AC: []string{"x"}},
				{Text: "b", AC: []string{"x"}},
				{Text: "c", AC: []string{"x"}},
				{Text: "d", AC: []string{"x"}},
				{Text: "e", AC: []string{"x"}},
			},
			wantErr:       true,
			wantErrPhrase: "branching=5",
		},
		{
			name:     "AC sum exceeds 80% of parent",
			cfg:      validCfg(),
			parentAC: parentAC, // 90 bytes; threshold 72
			subs: []Subtask{
				{Text: "a", AC: []string{strings.Repeat("z", 40)}}, // 40
				{Text: "b", AC: []string{strings.Repeat("z", 40)}}, // 40 → total 80 > 72
			},
			wantErr:       true,
			wantErrPhrase: "80%",
		},
		{
			name:     "empty Text",
			cfg:      validCfg(),
			parentAC: parentAC,
			subs: []Subtask{
				{Text: "a", AC: []string{"x"}},
				{Text: "", AC: []string{"y"}},
			},
			wantErr:       true,
			wantErrPhrase: "empty Text",
		},
		{
			name:     "newline in Text",
			cfg:      validCfg(),
			parentAC: parentAC,
			subs: []Subtask{
				{Text: "line1\nline2", AC: []string{"x"}},
				{Text: "b", AC: []string{"y"}},
			},
			wantErr:       true,
			wantErrPhrase: "contains newline",
		},
		{
			name:     "empty parent AC accepts any",
			cfg:      validCfg(),
			parentAC: nil, // no AC declared → 80% rule cannot be enforced
			subs: []Subtask{
				{Text: "a", AC: []string{strings.Repeat("z", 999)}},
				{Text: "b", AC: []string{"y"}},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			params := DecomposeParams{ParentTaskText: "parent", ParentAC: tc.parentAC}
			err := ValidateDecomposition(tc.cfg, params, tc.subs)
			if tc.wantErr {
				if err == nil {
					t.Fatal("want error, got nil")
				}
				if !errors.Is(err, ErrInvariantViolation) {
					t.Errorf("err = %v, want errors.Is ErrInvariantViolation", err)
				}
				if !strings.Contains(err.Error(), tc.wantErrPhrase) {
					t.Errorf("err = %q, want contains %q", err.Error(), tc.wantErrPhrase)
				}
				return
			}
			if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

// TestDecomposeTask_DepthExceeded — Depth > MaxDecomposeDepth returns ErrDepthExceeded
// immediately without calling session.Execute (AC-D1.6).
func TestDecomposeTask_DepthExceeded(t *testing.T) {
	cfg := validCfg()
	cfg.MaxDecomposeDepth = 3
	params := DecomposeParams{
		ParentTaskText: "parent",
		Depth:          4, // > cfg.MaxDecomposeDepth
	}
	subs, err := DecomposeTask(t.Context(), cfg, params)
	if err == nil {
		t.Fatal("want error, got nil")
	}
	if !errors.Is(err, ErrDepthExceeded) {
		t.Errorf("err = %v, want errors.Is ErrDepthExceeded", err)
	}
	if subs != nil {
		t.Errorf("subs = %+v, want nil", subs)
	}
	// Error message must include both depth and max for diagnosis.
	if !strings.Contains(err.Error(), "depth=4") {
		t.Errorf("err = %q, want contains %q", err.Error(), "depth=4")
	}
	if !strings.Contains(err.Error(), "max=3") {
		t.Errorf("err = %q, want contains %q", err.Error(), "max=3")
	}
}

// TestTotalACLen — helper used by ValidateDecomposition.
func TestTotalACLen(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want int
	}{
		{"nil", nil, 0},
		{"empty", []string{}, 0},
		{"single", []string{"hello"}, 5},
		{"multiple", []string{"ab", "cde", "f"}, 6},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := totalACLen(tc.in)
			if got != tc.want {
				t.Errorf("totalACLen(%v) = %d, want %d", tc.in, got, tc.want)
			}
		})
	}
}

// TestFormatFindings — bullet list rendering for prompt (helper used by decomposeOnce).
func TestFormatFindings(t *testing.T) {
	tests := []struct {
		name     string
		findings []ReviewFinding
		want     string
	}{
		{
			name:     "empty",
			findings: nil,
			want:     "",
		},
		{
			name: "severity + description only",
			findings: []ReviewFinding{
				{Severity: "HIGH", Description: "missing file"},
			},
			want: "- [HIGH] missing file",
		},
		{
			name: "with file and line",
			findings: []ReviewFinding{
				{Severity: "LOW", Description: "typo", File: "x.go", Line: 42},
			},
			want: "- [LOW] typo (x.go:42)",
		},
		{
			name: "file without line",
			findings: []ReviewFinding{
				{Severity: "MEDIUM", Description: "broken", File: "y.go"},
			},
			want: "- [MEDIUM] broken (y.go)",
		},
		{
			name: "multiple findings joined",
			findings: []ReviewFinding{
				{Severity: "HIGH", Description: "one"},
				{Severity: "LOW", Description: "two"},
			},
			want: "- [HIGH] one\n- [LOW] two",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := formatFindings(tc.findings)
			if got != tc.want {
				t.Errorf("formatFindings = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestSubtask_ZeroValue — zero-value Subtask has empty fields.
func TestSubtask_ZeroValue(t *testing.T) {
	var s Subtask
	if s.Text != "" {
		t.Errorf("Text = %q, want empty", s.Text)
	}
	if s.AC != nil {
		t.Errorf("AC = %v, want nil", s.AC)
	}
}

// TestDecomposeParams_ZeroValue — zero-value DecomposeParams has expected zero fields.
func TestDecomposeParams_ZeroValue(t *testing.T) {
	var p DecomposeParams
	if p.ParentTaskText != "" {
		t.Errorf("ParentTaskText = %q, want empty", p.ParentTaskText)
	}
	if p.ParentAC != nil {
		t.Errorf("ParentAC = %v, want nil", p.ParentAC)
	}
	if p.RecentFindings != nil {
		t.Errorf("RecentFindings = %v, want nil", p.RecentFindings)
	}
	if p.Artifacts != nil {
		t.Errorf("Artifacts = %v, want nil", p.Artifacts)
	}
	if p.Depth != 0 {
		t.Errorf("Depth = %d, want 0", p.Depth)
	}
	if p.VerifyOutput != "" || p.Learnings != "" || p.FileTree != "" {
		t.Errorf("string fields not empty: %+v", p)
	}
}
