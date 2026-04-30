package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bmad-ralph/bmad-ralph/config"
)

// TestSmokeTestParams_ZeroValue verifies the zero value of SmokeTestParams has
// empty strings and nil Findings slice (AC-D4.2).
func TestSmokeTestParams_ZeroValue(t *testing.T) {
	var p SmokeTestParams
	if p.TaskText != "" {
		t.Errorf("TaskText = %q, want empty", p.TaskText)
	}
	if p.CommitSHA != "" {
		t.Errorf("CommitSHA = %q, want empty", p.CommitSHA)
	}
	if p.Findings != nil {
		t.Errorf("Findings = %v, want nil", p.Findings)
	}
	if p.DiffOutput != "" {
		t.Errorf("DiffOutput = %q, want empty", p.DiffOutput)
	}
}

// TestSmokeTestResult_ZeroValue verifies the zero value of SmokeTestResult (AC-D4.2).
func TestSmokeTestResult_ZeroValue(t *testing.T) {
	var r SmokeTestResult
	if r.Verdict != "" {
		t.Errorf("Verdict = %q, want empty", r.Verdict)
	}
	if r.Reason != "" {
		t.Errorf("Reason = %q, want empty", r.Reason)
	}
}

// TestSmokeTestPrompt_Parses verifies smoke-test.md is a valid Go template that
// renders with all required replacements (AC-D4.1).
func TestSmokeTestPrompt_Parses(t *testing.T) {
	if smokeTestTemplate == "" {
		t.Fatal("smokeTestTemplate is empty — go:embed failed")
	}
	prompt, err := config.AssemblePrompt(smokeTestTemplate, config.TemplateData{}, map[string]string{
		"__TASK_TEXT__":   "create docker/judge0.conf",
		"__COMMIT_SHA__":  "abc123def456",
		"__DIFF_OUTPUT__": "diff --git a/foo b/foo\n+added\n",
		"__FINDINGS__":    "1. [HIGH] missing file (docker/judge0.conf)",
	})
	if err != nil {
		t.Fatalf("AssemblePrompt: %v", err)
	}
	if !strings.Contains(prompt, "create docker/judge0.conf") {
		t.Error("prompt missing injected task text")
	}
	if !strings.Contains(prompt, "abc123def456") {
		t.Error("prompt missing injected commit SHA")
	}
	if !strings.Contains(prompt, "diff --git a/foo b/foo") {
		t.Error("prompt missing injected diff output")
	}
	if !strings.Contains(prompt, "[HIGH] missing file") {
		t.Error("prompt missing injected findings")
	}
}

// TestSmokeTestPrompt_ContainsAdversarialInstruction verifies mitigation of the
// confirmation-bias risk documented in the spec: the prompt MUST instruct the
// model to adopt an adversarial mindset and prefer finding bugs (AC-D4.1 risk #2).
func TestSmokeTestPrompt_ContainsAdversarialInstruction(t *testing.T) {
	prompt, err := config.AssemblePrompt(smokeTestTemplate, config.TemplateData{}, map[string]string{
		"__TASK_TEXT__":   "x",
		"__COMMIT_SHA__":  "sha",
		"__DIFF_OUTPUT__": "diff",
		"__FINDINGS__":    "(none)",
	})
	if err != nil {
		t.Fatalf("AssemblePrompt: %v", err)
	}
	if !strings.Contains(prompt, "adversarial mindset") {
		t.Error("prompt missing 'adversarial mindset' directive (confirmation-bias mitigation)")
	}
	// Keyword guard: the prompt must also say "prefer finding bugs" so the directive
	// is actionable, not a generic admonition.
	if !strings.Contains(prompt, "prefer finding bugs") {
		t.Error("prompt missing 'prefer finding bugs' directive")
	}
}

// TestSmokeTestPrompt_ContainsRequiredSections verifies the prompt carries the
// section headers for every piece of evidence the template receives (AC-D4.1).
func TestSmokeTestPrompt_ContainsRequiredSections(t *testing.T) {
	prompt, err := config.AssemblePrompt(smokeTestTemplate, config.TemplateData{}, map[string]string{
		"__TASK_TEXT__":   "x",
		"__COMMIT_SHA__":  "sha",
		"__DIFF_OUTPUT__": "diff",
		"__FINDINGS__":    "1. [HIGH] x",
	})
	if err != nil {
		t.Fatalf("AssemblePrompt: %v", err)
	}
	want := []string{
		"## Task Description",
		"## Commit Under Review",
		"### Diff",
		"## Reviewer Findings",
		"## Output Format",
		"VERDICT: agree|disagree",
	}
	for _, s := range want {
		if !strings.Contains(prompt, s) {
			t.Errorf("prompt missing required section %q", s)
		}
	}
}

// TestVerdictRegex_Matches verifies verdictRE matches both verdicts and case
// variations; mirrors TestDiagnostic_ActionRegexAllVerdicts structure.
func TestVerdictRegex_Matches(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantHit bool
	}{
		{name: "agree lowercase", input: "VERDICT: agree\nREASON: ok", want: "agree", wantHit: true},
		{name: "disagree lowercase", input: "VERDICT: disagree\nREASON: ok", want: "disagree", wantHit: true},
		{name: "AGREE uppercase", input: "VERDICT: AGREE\nREASON: ok", want: "agree", wantHit: true},
		{name: "Verdict mixed case label", input: "Verdict: DISAGREE\nReason: ok", want: "disagree", wantHit: true},
		{name: "no verdict line", input: "nothing to see here", wantHit: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := verdictRE.FindStringSubmatch(tc.input)
			if tc.wantHit {
				if m == nil {
					t.Fatalf("verdictRE failed to match %q", tc.input)
				}
				if got := strings.ToLower(m[1]); got != tc.want {
					t.Errorf("match = %q, want %q", got, tc.want)
				}
				return
			}
			if m != nil {
				t.Errorf("verdictRE matched %q unexpectedly: %v", tc.input, m)
			}
		})
	}
}

// TestFormatSmokeTestFindings verifies the bullet-list renderer for findings.
// Helper is used by CrossModelSmokeTest to fill the __FINDINGS__ replacement.
func TestFormatSmokeTestFindings(t *testing.T) {
	tests := []struct {
		name     string
		findings []ReviewFinding
		want     string
	}{
		{name: "empty", findings: nil, want: "(none)"},
		{
			name:     "severity + description",
			findings: []ReviewFinding{{Severity: "HIGH", Description: "missing file"}},
			want:     "1. [HIGH] missing file",
		},
		{
			name:     "with file+line",
			findings: []ReviewFinding{{Severity: "MEDIUM", Description: "broken test", File: "x.go", Line: 42}},
			want:     "1. [MEDIUM] broken test (x.go:42)",
		},
		{
			name:     "file without line",
			findings: []ReviewFinding{{Severity: "LOW", Description: "typo", File: "y.go"}},
			want:     "1. [LOW] typo (y.go)",
		},
		{
			name: "multiple numbered",
			findings: []ReviewFinding{
				{Severity: "HIGH", Description: "one"},
				{Severity: "LOW", Description: "two"},
			},
			want: "1. [HIGH] one\n2. [LOW] two",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := formatSmokeTestFindings(tc.findings)
			if got != tc.want {
				t.Errorf("formatSmokeTestFindings = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestFormatDisagreementEntry verifies the AC-D4.4 append-only entry layout:
// RFC3339 UTC timestamp, task hash, SHA, truncated task (≤200 chars), finding
// count, verdict, reason, trailing `---` separator.
func TestFormatDisagreementEntry(t *testing.T) {
	now := time.Date(2026, 4, 20, 14, 30, 0, 0, time.UTC)
	task := "- [ ] create docker/judge0.conf with proper config"
	sha := "abcdef1234567890"
	findings := []ReviewFinding{
		{Severity: "HIGH", Description: "missing file"},
		{Severity: "MEDIUM", Description: "wrong port"},
	}
	res := SmokeTestResult{Verdict: "disagree", Reason: "diff does not touch the file"}

	entry := formatDisagreementEntry(now, task, sha, findings, res)

	mustContain := []string{
		"2026-04-20T14:30:00Z",
		TaskHash(task),
		"- SHA: abcdef1234567890",
		"- Task: ",
		"- Findings: 2",
		"- Verdict: disagree",
		"- Reason: diff does not touch the file",
		"\n---\n",
	}
	for _, s := range mustContain {
		if !strings.Contains(entry, s) {
			t.Errorf("entry missing %q\nentry:\n%s", s, entry)
		}
	}
}

// TestFormatDisagreementEntry_TruncatesLongTask verifies task text is capped at
// 200 characters with an ellipsis, so a huge task description does not bloat
// reviewer-disagreements.md.
func TestFormatDisagreementEntry_TruncatesLongTask(t *testing.T) {
	huge := "- [ ] " + strings.Repeat("x", 500)
	entry := formatDisagreementEntry(time.Now(), huge, "sha", nil, SmokeTestResult{Verdict: "disagree", Reason: "r"})
	// Find the `- Task: ` line and check its length.
	taskLineStart := strings.Index(entry, "- Task: ")
	if taskLineStart == -1 {
		t.Fatalf("entry missing 'Task:' line: %s", entry)
	}
	taskLineEnd := strings.Index(entry[taskLineStart:], "\n")
	if taskLineEnd == -1 {
		t.Fatalf("Task line has no newline: %s", entry)
	}
	taskLine := entry[taskLineStart : taskLineStart+taskLineEnd]
	// "- Task: " (8 chars) + 200 max + "…" (3 bytes) ≤ 8+200+3 = 211.
	if len(taskLine) > 212 {
		t.Errorf("Task line too long (%d bytes): %q", len(taskLine), taskLine)
	}
	if !strings.HasSuffix(taskLine, "…") {
		t.Errorf("Task line missing truncation ellipsis: %q", taskLine)
	}
}

// TestAppendDisagreementLog_CreatesFile verifies the helper creates .ralph/ and
// reviewer-disagreements.md when neither exists, writing the entry verbatim.
func TestAppendDisagreementLog_CreatesFile(t *testing.T) {
	tmpDir := t.TempDir()
	entry := "## entry one\n- SHA: abc\n\n---\n\n"
	if err := appendDisagreementLog(tmpDir, entry); err != nil {
		t.Fatalf("appendDisagreementLog: %v", err)
	}
	path := filepath.Join(tmpDir, ".ralph", "reviewer-disagreements.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	if string(data) != entry {
		t.Errorf("log content = %q, want %q", data, entry)
	}
}

// TestAppendDisagreementLog_AppendsExisting verifies a second call adds to the
// file instead of overwriting — the log is append-only (AC-D4.4).
func TestAppendDisagreementLog_AppendsExisting(t *testing.T) {
	tmpDir := t.TempDir()
	first := "## first\n---\n"
	second := "## second\n---\n"
	if err := appendDisagreementLog(tmpDir, first); err != nil {
		t.Fatalf("first append: %v", err)
	}
	if err := appendDisagreementLog(tmpDir, second); err != nil {
		t.Fatalf("second append: %v", err)
	}
	path := filepath.Join(tmpDir, ".ralph", "reviewer-disagreements.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	got := string(data)
	if !strings.Contains(got, "## first") {
		t.Error("log missing first entry after second append — overwritten, not appended")
	}
	if !strings.Contains(got, "## second") {
		t.Error("log missing second entry")
	}
	// Order must be preserved (append, not prepend).
	if idxFirst, idxSecond := strings.Index(got, "## first"), strings.Index(got, "## second"); idxFirst > idxSecond {
		t.Errorf("append order wrong: first@%d second@%d", idxFirst, idxSecond)
	}
}

// TestHandleSmokeTest_DisagreeAcceptsTask verifies AC-D4.3: when the smoke test
// returns "disagree", handleSmokeTest returns escalationSkipFindings AND appends
// an entry to .ralph/reviewer-disagreements.md.
func TestHandleSmokeTest_DisagreeAcceptsTask(t *testing.T) {
	tmpDir := t.TempDir()
	// Story 32-9: seed review-findings.md so preflight guard doesn't trigger.
	findings := "### [HIGH] Missing error assertion\n\nThe test checks `err != nil` but never verifies message content.\n"
	if err := os.WriteFile(filepath.Join(tmpDir, "review-findings.md"), []byte(findings), 0644); err != nil {
		t.Fatalf("seed findings: %v", err)
	}

	var (
		smokeCalls     int
		decomposeCalls int
		seenParams     SmokeTestParams
	)
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:           tmpDir,
			MaxDecomposeDepth:     3,
			DecomposeBranchFactor: 4,
		},
		Git: nopGitClient{},
		CrossModelSmokeTestFn: func(_ context.Context, _ *config.Config, p SmokeTestParams) (*SmokeTestResult, error) {
			smokeCalls++
			seenParams = p
			return &SmokeTestResult{Verdict: "disagree", Reason: "findings repeat textually across cycles"}, nil
		},
		DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
			decomposeCalls++
			return []Subtask{{Text: "a", AC: []string{"x"}}, {Text: "b", AC: []string{"y"}}}, nil
		},
	}

	te := &TaskEscalation{CurrentTaskText: "- [ ] some task", CurrentTaskLineNum: 1}
	action, err := r.handleSmokeTest(context.Background(), te)
	if err != nil {
		t.Fatalf("handleSmokeTest: %v", err)
	}
	if action != escalationSkipFindings {
		t.Errorf("action = %d, want escalationSkipFindings (%d)", action, escalationSkipFindings)
	}
	if smokeCalls != 1 {
		t.Errorf("smokeCalls = %d, want 1", smokeCalls)
	}
	if decomposeCalls != 0 {
		t.Errorf("decomposeCalls = %d, want 0 (disagree must not fall back)", decomposeCalls)
	}
	// SHA passed through (nopGitClient.HeadCommit returns "abc123").
	if seenParams.CommitSHA != "abc123" {
		t.Errorf("smoke params SHA = %q, want %q", seenParams.CommitSHA, "abc123")
	}

	// AC-D4.4: entry appended to log.
	path := filepath.Join(tmpDir, ".ralph", "reviewer-disagreements.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	got := string(data)
	if !strings.Contains(got, "- Verdict: disagree") {
		t.Errorf("log missing 'Verdict: disagree'\nlog:\n%s", got)
	}
	if !strings.Contains(got, "findings repeat textually across cycles") {
		t.Errorf("log missing reason\nlog:\n%s", got)
	}
}

// TestHandleSmokeTest_AgreeFallsBackToDecompose verifies AC-D4.3: when the smoke
// test verdict is "agree", handleSmokeTest falls back to handleDecompose (findings
// are confirmed as real).
func TestHandleSmokeTest_AgreeFallsBackToDecompose(t *testing.T) {
	tmpDir := t.TempDir()
	// Story 32-9: seed review-findings.md so preflight guard doesn't trigger.
	findings := "### [MEDIUM] Stale doc comment\n\nDoc comment says \"returns nil\" but function returns ErrNoRecovery.\n"
	if err := os.WriteFile(filepath.Join(tmpDir, "review-findings.md"), []byte(findings), 0644); err != nil {
		t.Fatalf("seed findings: %v", err)
	}
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] parent\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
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
		Git:       nopGitClient{},
		TasksFile: tasksFile,
		CrossModelSmokeTestFn: func(_ context.Context, _ *config.Config, _ SmokeTestParams) (*SmokeTestResult, error) {
			return &SmokeTestResult{Verdict: "agree", Reason: "findings match diff evidence"}, nil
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

	te := &TaskEscalation{CurrentTaskText: "- [ ] parent", CurrentTaskLineNum: 1}
	action, err := r.handleSmokeTest(context.Background(), te)
	if err != nil {
		t.Fatalf("handleSmokeTest: %v", err)
	}
	if action != escalationRetry {
		t.Errorf("action = %d, want escalationRetry (%d)", action, escalationRetry)
	}
	if decomposeCalls != 1 {
		t.Errorf("decomposeCalls = %d, want 1 (agree must fall back to decompose)", decomposeCalls)
	}
	if insertCalls != 1 {
		t.Errorf("insertCalls = %d, want 1", insertCalls)
	}
}

// TestHandleSmokeTest_ErrorFallsBackToDecompose verifies AC-D4.3 graceful
// degradation: when CrossModelSmokeTestFn returns an error, handleSmokeTest
// falls back to handleDecompose (same default as handleSpinning's router error
// path and RunDiagnostic unparseable branch — AC-D3.3 symmetry).
func TestHandleSmokeTest_ErrorFallsBackToDecompose(t *testing.T) {
	tmpDir := t.TempDir()
	// Story 32-9: seed review-findings.md so preflight guard doesn't trigger.
	findings := "### [LOW] Unused test fixture\n\ntestdata/old-fixture.golden is never referenced.\n"
	if err := os.WriteFile(filepath.Join(tmpDir, "review-findings.md"), []byte(findings), 0644); err != nil {
		t.Fatalf("seed findings: %v", err)
	}
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] parent\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var decomposeCalls int
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:           tmpDir,
			MaxDecomposeDepth:     3,
			DecomposeBranchFactor: 4,
		},
		Git:       nopGitClient{},
		TasksFile: tasksFile,
		CrossModelSmokeTestFn: func(_ context.Context, _ *config.Config, _ SmokeTestParams) (*SmokeTestResult, error) {
			return nil, errors.New("smoke session unavailable")
		},
		DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
			decomposeCalls++
			return []Subtask{{Text: "a", AC: []string{"x"}}, {Text: "b", AC: []string{"y"}}}, nil
		},
		InsertSubtasksFn: func(_ string, _ int, _ int, _ []Subtask) error { return nil },
	}

	te := &TaskEscalation{CurrentTaskText: "- [ ] parent", CurrentTaskLineNum: 1}
	action, err := r.handleSmokeTest(context.Background(), te)
	if err != nil {
		t.Fatalf("handleSmokeTest: %v", err)
	}
	if action != escalationRetry {
		t.Errorf("action = %d, want escalationRetry (%d)", action, escalationRetry)
	}
	if decomposeCalls != 1 {
		t.Errorf("decomposeCalls = %d, want 1 (error must fall back to decompose)", decomposeCalls)
	}

	// On error we must NOT have appended a disagreement log entry (no verdict to record).
	path := filepath.Join(tmpDir, ".ralph", "reviewer-disagreements.md")
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("disagreement log created on smoke test error: %v", statErr)
	}
}

// TestHandleSmokeTest_UnparseableSmokeDefaultsToAgree verifies that when the
// smoke test response cannot be parsed, CrossModelSmokeTest itself defaults to
// Verdict="agree" (documented in its doc comment) — so handleSmokeTest falls
// back to handleDecompose rather than silently accepting the task.
func TestHandleSmokeTest_UnparseableSmokeDefaultsToAgree(t *testing.T) {
	tmpDir := t.TempDir()
	// Story 32-9: seed review-findings.md so preflight guard doesn't trigger.
	findings := "### [CRITICAL] SQL injection\n\nUser input passed directly to query without escaping.\n"
	if err := os.WriteFile(filepath.Join(tmpDir, "review-findings.md"), []byte(findings), 0644); err != nil {
		t.Fatalf("seed findings: %v", err)
	}
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] parent\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var decomposeCalls int
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:           tmpDir,
			MaxDecomposeDepth:     3,
			DecomposeBranchFactor: 4,
		},
		Git:       nopGitClient{},
		TasksFile: tasksFile,
		CrossModelSmokeTestFn: func(_ context.Context, _ *config.Config, _ SmokeTestParams) (*SmokeTestResult, error) {
			// Mimic what CrossModelSmokeTest returns on regex miss.
			return &SmokeTestResult{Verdict: "agree", Reason: "unparseable smoke test output"}, nil
		},
		DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
			decomposeCalls++
			return []Subtask{{Text: "a", AC: []string{"x"}}, {Text: "b", AC: []string{"y"}}}, nil
		},
		InsertSubtasksFn: func(_ string, _ int, _ int, _ []Subtask) error { return nil },
	}

	te := &TaskEscalation{CurrentTaskText: "- [ ] parent", CurrentTaskLineNum: 1}
	action, err := r.handleSmokeTest(context.Background(), te)
	if err != nil {
		t.Fatalf("handleSmokeTest: %v", err)
	}
	if action != escalationRetry {
		t.Errorf("action = %d, want escalationRetry (%d)", action, escalationRetry)
	}
	if decomposeCalls != 1 {
		t.Errorf("decomposeCalls = %d, want 1", decomposeCalls)
	}
}

// TestHandleSmokeTest_AgreeAtDepthLimitHalts verifies the recursion guard in the
// "agree" branch: when handleDecompose routes us to handleSmokeTest because of
// CurrentTaskDepth >= MaxDecomposeDepth, bouncing back on "agree" would loop
// forever (handleDecompose → handleSmokeTest → handleDecompose → ...).
// The guard must return escalationHalt instead, and must NOT invoke DecomposeTaskFn.
func TestHandleSmokeTest_AgreeAtDepthLimitHalts(t *testing.T) {
	tmpDir := t.TempDir()
	// Story 32-9: seed review-findings.md so preflight guard doesn't trigger.
	findings := "### [MEDIUM] DRY violation\n\nSame closure copied 3 times across test functions.\n"
	if err := os.WriteFile(filepath.Join(tmpDir, "review-findings.md"), []byte(findings), 0644); err != nil {
		t.Fatalf("seed findings: %v", err)
	}
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] parent\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var (
		smokeCalls     int
		decomposeCalls int
	)
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:           tmpDir,
			MaxDecomposeDepth:     3,
			DecomposeBranchFactor: 4,
		},
		Git:       nopGitClient{},
		TasksFile: tasksFile,
		CrossModelSmokeTestFn: func(_ context.Context, _ *config.Config, _ SmokeTestParams) (*SmokeTestResult, error) {
			smokeCalls++
			return &SmokeTestResult{Verdict: "agree", Reason: "findings look real at depth limit"}, nil
		},
		DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
			decomposeCalls++
			return nil, nil
		},
	}

	te := &TaskEscalation{
		CurrentTaskText:    "- [ ] parent",
		CurrentTaskLineNum: 1,
		CurrentTaskDepth:   3, // == MaxDecomposeDepth — triggers guard
	}
	action, err := r.handleSmokeTest(context.Background(), te)
	if err != nil {
		t.Fatalf("handleSmokeTest: %v", err)
	}
	if action != escalationHalt {
		t.Errorf("action = %d, want escalationHalt (%d) from recursion guard", action, escalationHalt)
	}
	if smokeCalls != 1 {
		t.Errorf("smokeCalls = %d, want 1 (guard fires AFTER smoke test runs)", smokeCalls)
	}
	if decomposeCalls != 0 {
		t.Errorf("decomposeCalls = %d, want 0 (guard must prevent handleDecompose recursion)", decomposeCalls)
	}
}

// TestHandleSmokeTest_ErrorAtDepthLimitHalts verifies the recursion guard on the
// error branch. When CrossModelSmokeTestFn returns an error at depth limit, the
// normal fallback would be handleDecompose — which would re-enter handleSmokeTest
// via the depth guard in handleDecompose and loop. The guard must return
// escalationHalt instead.
func TestHandleSmokeTest_ErrorAtDepthLimitHalts(t *testing.T) {
	tmpDir := t.TempDir()
	// Story 32-9: seed review-findings.md so preflight guard doesn't trigger.
	findings := "### [HIGH] Missing import\n\nRequired package not imported.\n"
	if err := os.WriteFile(filepath.Join(tmpDir, "review-findings.md"), []byte(findings), 0644); err != nil {
		t.Fatalf("seed findings: %v", err)
	}
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] parent\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	var (
		smokeCalls     int
		decomposeCalls int
	)
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:           tmpDir,
			MaxDecomposeDepth:     3,
			DecomposeBranchFactor: 4,
		},
		Git:       nopGitClient{},
		TasksFile: tasksFile,
		CrossModelSmokeTestFn: func(_ context.Context, _ *config.Config, _ SmokeTestParams) (*SmokeTestResult, error) {
			smokeCalls++
			return nil, errors.New("smoke test service unavailable")
		},
		DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
			decomposeCalls++
			return nil, nil
		},
	}

	te := &TaskEscalation{
		CurrentTaskText:    "- [ ] parent",
		CurrentTaskLineNum: 1,
		CurrentTaskDepth:   3, // == MaxDecomposeDepth — triggers guard
	}
	action, err := r.handleSmokeTest(context.Background(), te)
	if err != nil {
		t.Fatalf("handleSmokeTest: %v (expected graceful halt, not error)", err)
	}
	if action != escalationHalt {
		t.Errorf("action = %d, want escalationHalt (%d) from recursion guard on error path", action, escalationHalt)
	}
	if smokeCalls != 1 {
		t.Errorf("smokeCalls = %d, want 1", smokeCalls)
	}
	if decomposeCalls != 0 {
		t.Errorf("decomposeCalls = %d, want 0 (guard must prevent handleDecompose recursion on error)", decomposeCalls)
	}
}

// TestAcceptAsClean_AppendsEscalationHistory verifies the shared helper records
// symmetric EscalationHistory entries for both SPINNING and EXHAUSTED call sites
// (MEDIUM#2 fix). Table-driven so both step names pass through the same assertions.
func TestAcceptAsClean_AppendsEscalationHistory(t *testing.T) {
	tests := []struct {
		name     string
		stepName string
	}{
		{name: "spinning step", stepName: "SPINNING"},
		{name: "exhausted step", stepName: "EXHAUSTED"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			tasksFile := filepath.Join(tmpDir, "tasks.md")
			if err := os.WriteFile(tasksFile, []byte("- [ ] some parent task\n"), 0644); err != nil {
				t.Fatalf("seed: %v", err)
			}

			r := &Runner{
				Cfg:       &config.Config{ProjectRoot: tmpDir},
				Git:       nopGitClient{},
				TasksFile: tasksFile,
			}
			te := &TaskEscalation{CurrentTaskText: "- [ ] some parent task"}

			r.acceptAsClean(context.Background(), "- [ ] some parent task", tc.stepName, te, r.logger())

			if len(te.EscalationHistory) != 1 {
				t.Fatalf("EscalationHistory len = %d, want 1", len(te.EscalationHistory))
			}
			step := te.EscalationHistory[0]
			if step.StepName != tc.stepName {
				t.Errorf("StepName = %q, want %q", step.StepName, tc.stepName)
			}
			if !strings.Contains(step.Action, "smoke_test disagreed") {
				t.Errorf("Action = %q, want to contain %q", step.Action, "smoke_test disagreed")
			}
			if step.Result != "accepted" {
				t.Errorf("Result = %q, want %q", step.Result, "accepted")
			}
		})
	}
}

// TestHandleSmokeTest_EmptyFindings_AcceptsAsClean verifies AC-3: when
// parseFindingsForSmokeTest returns nil/empty (no review-findings.md or
// empty file), handleSmokeTest calls acceptAsClean and returns
// escalationSkipFindings without invoking CrossModelSmokeTestFn.
func TestHandleSmokeTest_EmptyFindings_AcceptsAsClean(t *testing.T) {
	tmpDir := t.TempDir()
	// Story 32-9: do NOT create review-findings.md — preflight guard should fire.

	var smokeCalls int
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:           tmpDir,
			MaxDecomposeDepth:     3,
			DecomposeBranchFactor: 4,
		},
		Git: nopGitClient{},
		CrossModelSmokeTestFn: func(_ context.Context, _ *config.Config, _ SmokeTestParams) (*SmokeTestResult, error) {
			smokeCalls++
			return &SmokeTestResult{Verdict: "agree", Reason: "should not be called"}, nil
		},
	}

	te := &TaskEscalation{CurrentTaskText: "- [ ] some task", CurrentTaskLineNum: 1}
	action, err := r.handleSmokeTest(context.Background(), te)
	if err != nil {
		t.Fatalf("handleSmokeTest: %v", err)
	}
	if action != escalationSkipFindings {
		t.Errorf("action = %d, want escalationSkipFindings (%d)", action, escalationSkipFindings)
	}
	if smokeCalls != 0 {
		t.Errorf("smokeCalls = %d, want 0 (preflight guard must skip smoke test)", smokeCalls)
	}
}

// TestHandleSmokeTest_EmptyFindings_EscalationHistoryEntry verifies AC-4b: when
// the preflight guard fires due to empty findings, acceptAsClean is called with
// stepName="filter-to-zero-empty-findings" and the entry is recorded in
// EscalationHistory.
func TestHandleSmokeTest_EmptyFindings_EscalationHistoryEntry(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] some parent task\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// Story 32-9: do NOT create review-findings.md — preflight guard should fire.

	r := &Runner{
		Cfg:       &config.Config{ProjectRoot: tmpDir},
		Git:       nopGitClient{},
		TasksFile: tasksFile,
	}

	te := &TaskEscalation{CurrentTaskText: "- [ ] some task"}
	action, err := r.handleSmokeTest(context.Background(), te)
	if err != nil {
		t.Fatalf("handleSmokeTest: %v", err)
	}
	if action != escalationSkipFindings {
		t.Errorf("action = %d, want escalationSkipFindings (%d)", action, escalationSkipFindings)
	}
	if len(te.EscalationHistory) < 1 {
		t.Fatalf("EscalationHistory len = %d, want >= 1", len(te.EscalationHistory))
	}
	lastIdx := len(te.EscalationHistory) - 1
	if te.EscalationHistory[lastIdx].StepName != "filter-to-zero-empty-findings" {
		t.Errorf("last EscalationHistory.StepName = %q, want %q",
			te.EscalationHistory[lastIdx].StepName, "filter-to-zero-empty-findings")
	}
}
