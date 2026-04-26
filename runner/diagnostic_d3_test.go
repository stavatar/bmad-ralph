package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bmad-ralph/bmad-ralph/config"
)

// TestDiagnosticPrompt_AvailableActionsListsNewVerdicts verifies AC-D3.1 + AC-D3.2:
// the Available Actions section lists the three new verdicts (decompose, epic_regen,
// smoke_test) alongside the original three.
func TestDiagnosticPrompt_AvailableActionsListsNewVerdicts(t *testing.T) {
	prompt, err := config.AssemblePrompt(diagnosticTemplate, config.TemplateData{}, map[string]string{
		"__TASK_TEXT__": "x",
	})
	if err != nil {
		t.Fatalf("AssemblePrompt: %v", err)
	}
	want := []string{
		"**continue**",
		"**rewrite**",
		"**prerequisite**",
		"**decompose**",
		"**epic_regen**",
		"**smoke_test**",
	}
	for _, w := range want {
		if !strings.Contains(prompt, w) {
			t.Errorf("Available Actions section missing %q", w)
		}
	}
}

// TestDiagnosticPrompt_DecisionRubric verifies AC-D3.2: the Decision Rubric section
// is present with the four spec-mandated routing rules (ambiguous→rewrite,
// oversized→decompose, conflict→epic_regen, hallucination→smoke_test).
func TestDiagnosticPrompt_DecisionRubric(t *testing.T) {
	prompt, err := config.AssemblePrompt(diagnosticTemplate, config.TemplateData{}, map[string]string{
		"__TASK_TEXT__": "x",
	})
	if err != nil {
		t.Fatalf("AssemblePrompt: %v", err)
	}
	if !strings.Contains(prompt, "## Decision Rubric") {
		t.Error("prompt missing '## Decision Rubric' header")
	}
	// Each rule must be keyed to its verdict so drift can be detected if the
	// rubric gets reordered or rewritten without touching the verdict name.
	rules := []struct {
		keyword string
		verdict string
	}{
		{keyword: "ambiguous", verdict: "rewrite"},
		{keyword: "2+ independent", verdict: "decompose"},
		{keyword: "conflict", verdict: "epic_regen"},
		{keyword: "repeat textually", verdict: "smoke_test"},
	}
	for _, r := range rules {
		if !strings.Contains(prompt, r.keyword) {
			t.Errorf("rubric missing keyword %q (for verdict %q)", r.keyword, r.verdict)
		}
		if !strings.Contains(prompt, r.verdict) {
			t.Errorf("rubric missing verdict name %q (keyword %q)", r.verdict, r.keyword)
		}
	}
}

// TestDiagnosticPrompt_DeterminismInstruction verifies the prompt carries the
// "respond deterministically" directive required for AC-D5.12 determinism guard.
func TestDiagnosticPrompt_DeterminismInstruction(t *testing.T) {
	prompt, err := config.AssemblePrompt(diagnosticTemplate, config.TemplateData{}, map[string]string{
		"__TASK_TEXT__": "x",
	})
	if err != nil {
		t.Fatalf("AssemblePrompt: %v", err)
	}
	if !strings.Contains(prompt, "Respond deterministically") {
		t.Error("prompt missing 'Respond deterministically' directive (required for AC-D5.12)")
	}
}

// TestDiagnosticPrompt_RecentFindingsSection verifies AC-D3.5: when
// HasRecentFindings is set, the prompt includes a "## Recent Review Findings"
// section with the injected content; when unset, the section is absent.
func TestDiagnosticPrompt_RecentFindingsSection(t *testing.T) {
	// Absent case
	absent, err := config.AssemblePrompt(diagnosticTemplate, config.TemplateData{}, map[string]string{
		"__TASK_TEXT__": "x",
	})
	if err != nil {
		t.Fatalf("AssemblePrompt absent: %v", err)
	}
	if strings.Contains(absent, "## Recent Review Findings") {
		t.Error("HasRecentFindings=false: section must be absent")
	}

	// Present case
	present, err := config.AssemblePrompt(diagnosticTemplate,
		config.TemplateData{HasRecentFindings: true},
		map[string]string{
			"__TASK_TEXT__":       "x",
			"__RECENT_FINDINGS__": "### [HIGH] missing file\n\n- docker/judge0.conf not found",
		})
	if err != nil {
		t.Fatalf("AssemblePrompt present: %v", err)
	}
	if !strings.Contains(present, "## Recent Review Findings") {
		t.Error("HasRecentFindings=true: section must be present")
	}
	if !strings.Contains(present, "### [HIGH] missing file") {
		t.Error("findings content not injected into prompt")
	}
}

// TestDiagnostic_ActionRegexAllVerdicts verifies AC-D3.1: the actionRE regex matches
// each of the six verdicts with a canonical REASON line. Table-driven with a
// dedicated case per verdict so a future verdict rename fails loudly at the
// regex layer, not only in prompt text.
func TestDiagnostic_ActionRegexAllVerdicts(t *testing.T) {
	tests := []struct {
		verdict string
	}{
		{"continue"},
		{"rewrite"},
		{"prerequisite"},
		{"decompose"},
		{"epic_regen"},
		{"smoke_test"},
	}
	for _, tc := range tests {
		t.Run(tc.verdict, func(t *testing.T) {
			output := "ACTION: " + tc.verdict + "\nREASON: test"
			m := actionRE.FindStringSubmatch(output)
			if m == nil {
				t.Fatalf("actionRE failed to match %q", output)
			}
			if strings.ToLower(m[1]) != tc.verdict {
				t.Errorf("matched %q, want %q", m[1], tc.verdict)
			}
		})
	}
}

// AC-D3.3 coverage NOTE: the "unparseable → decompose" default branch is exercised
// by TestRunDiagnostic_ActionParsing/{unparseable_garbage,empty_output} in
// escalation_test.go — they walk the real regex-miss path in RunDiagnostic and
// assert both Action="decompose" and Reason="unparseable diagnostic output". A
// separate literal==literal test was removed as vacuous.

// TestCallDiagnosticRouter_IncludesFindings verifies AC-D3.5: when
// <ProjectRoot>/review-findings.md exists, callDiagnosticRouter passes its trimmed
// content to RunDiagnostic via DiagnosticParams.RecentFindings.
func TestCallDiagnosticRouter_IncludesFindings(t *testing.T) {
	tmpDir := t.TempDir()
	findings := "### [HIGH] missing file\n\n- docker/judge0.conf not found\n"
	if err := os.WriteFile(filepath.Join(tmpDir, "review-findings.md"), []byte(findings), 0644); err != nil {
		t.Fatalf("seed findings: %v", err)
	}

	var seenParams DiagnosticParams
	r := &Runner{
		Cfg: &config.Config{ProjectRoot: tmpDir},
		Git: nopGitClient{},
		RunDiagnosticFn: func(_ context.Context, _ *config.Config, p DiagnosticParams) (*DiagnosticResult, error) {
			seenParams = p
			return &DiagnosticResult{Action: "decompose", Reason: "test"}, nil
		},
	}

	te := &TaskEscalation{CurrentTaskText: "task"}
	if _, err := r.callDiagnosticRouter(context.Background(), te); err != nil {
		t.Fatalf("callDiagnosticRouter: %v", err)
	}

	if seenParams.RecentFindings == "" {
		t.Fatal("RecentFindings is empty, want review-findings.md content")
	}
	if !strings.Contains(seenParams.RecentFindings, "### [HIGH] missing file") {
		t.Errorf("RecentFindings missing severity header\ngot: %q", seenParams.RecentFindings)
	}
	// Content must be trimmed (trailing newlines removed by readRecentFindings).
	if strings.HasSuffix(seenParams.RecentFindings, "\n") {
		t.Errorf("RecentFindings not trimmed, got trailing newline")
	}
}

// TestCallDiagnosticRouter_NoFindingsFile verifies AC-D3.5 graceful degradation:
// when review-findings.md is absent, RecentFindings is empty and no error is
// produced (the router decides with less evidence, not not at all).
func TestCallDiagnosticRouter_NoFindingsFile(t *testing.T) {
	tmpDir := t.TempDir() // no review-findings.md created

	var seenParams DiagnosticParams
	r := &Runner{
		Cfg: &config.Config{ProjectRoot: tmpDir},
		Git: nopGitClient{},
		RunDiagnosticFn: func(_ context.Context, _ *config.Config, p DiagnosticParams) (*DiagnosticResult, error) {
			seenParams = p
			return &DiagnosticResult{Action: "decompose", Reason: "test"}, nil
		},
	}

	te := &TaskEscalation{CurrentTaskText: "task"}
	if _, err := r.callDiagnosticRouter(context.Background(), te); err != nil {
		t.Fatalf("callDiagnosticRouter: %v", err)
	}
	if seenParams.RecentFindings != "" {
		t.Errorf("RecentFindings = %q, want empty (no findings file)", seenParams.RecentFindings)
	}
}

// TestReadRecentFindings_ReadError verifies readRecentFindings swallows non-NotExist
// errors: when the path is a directory (EISDIR/Incorrect function on Windows),
// the function logs a warning and returns "" rather than propagating the error.
// This matches the "graceful degradation" promise of the callDiagnosticRouter doc.
func TestReadRecentFindings_ReadError(t *testing.T) {
	tmpDir := t.TempDir()
	// Make review-findings.md be a directory instead of a file.
	findingsPath := filepath.Join(tmpDir, "review-findings.md")
	if err := os.Mkdir(findingsPath, 0755); err != nil {
		t.Fatalf("mkdir trap: %v", err)
	}

	r := &Runner{Cfg: &config.Config{ProjectRoot: tmpDir}}
	got := r.readRecentFindings()
	if got != "" {
		t.Errorf("readRecentFindings = %q, want empty on non-NotExist error", got)
	}
}

// TestReadRecentFindings_TrimsTrailingWhitespace verifies the content is trimmed
// so the rendered prompt section doesn't carry multiple blank lines at the end.
func TestReadRecentFindings_TrimsTrailingWhitespace(t *testing.T) {
	tmpDir := t.TempDir()
	body := "### [HIGH] x\n\n- body line\n"
	padded := "\n\n" + body + "\n\n   "
	if err := os.WriteFile(filepath.Join(tmpDir, "review-findings.md"), []byte(padded), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	r := &Runner{Cfg: &config.Config{ProjectRoot: tmpDir}}
	got := r.readRecentFindings()
	if strings.HasPrefix(got, "\n") {
		t.Errorf("leading whitespace not trimmed: %q", got)
	}
	if strings.HasSuffix(got, "\n") || strings.HasSuffix(got, " ") {
		t.Errorf("trailing whitespace not trimmed: %q", got)
	}
	// Sentinel guard: content was actually read, not silently dropped.
	if !strings.Contains(got, "### [HIGH] x") {
		t.Errorf("content missing: %q", got)
	}
}
