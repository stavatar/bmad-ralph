package knowledge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bmad-ralph/bmad-ralph/config"
)

// TestValidateLearnings_ValidEntries verifies valid citations produce non-empty valid output.
func TestValidateLearnings_ValidEntries(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	// Create files that the citations reference
	if err := os.MkdirAll(filepath.Join(tmpDir, "runner"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "runner", "runner.go"), []byte("package runner"), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}

	content := "## testing: assertion-quality [review, runner/runner.go:42]\nAlways verify message content\n\n## errors: wrapping [review, runner/runner.go:10]\nUse fmt.Errorf with %%w"

	valid, stale := ValidateLearnings(tmpDir, content)

	if !strings.Contains(valid, "assertion-quality") {
		t.Errorf("valid should contain 'assertion-quality', got %q", valid)
	}
	if !strings.Contains(valid, "wrapping") {
		t.Errorf("valid should contain 'wrapping', got %q", valid)
	}
	if stale != "" {
		t.Errorf("stale should be empty, got %q", stale)
	}
}

// TestValidateLearnings_StaleEntries verifies entries with missing citation files are stale.
func TestValidateLearnings_StaleEntries(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	// Create only one of the two referenced files
	if err := os.MkdirAll(filepath.Join(tmpDir, "runner"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "runner", "runner.go"), []byte("package runner"), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}

	content := "## testing: good-entry [review, runner/runner.go:42]\nValid entry\n\n## testing: stale-entry [review, src/old_module.go:10]\nStale entry"

	valid, stale := ValidateLearnings(tmpDir, content)

	if !strings.Contains(valid, "good-entry") {
		t.Errorf("valid should contain 'good-entry', got %q", valid)
	}
	if strings.Contains(valid, "stale-entry") {
		t.Errorf("valid should NOT contain 'stale-entry', got %q", valid)
	}
	if !strings.Contains(stale, "stale-entry") {
		t.Errorf("stale should contain 'stale-entry', got %q", stale)
	}
	if strings.Contains(stale, "good-entry") {
		t.Errorf("stale should NOT contain 'good-entry', got %q", stale)
	}
}

// TestValidateLearnings_ReverseOrder verifies recency-first (L3) ordering.
func TestValidateLearnings_ReverseOrder(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(tmpDir, "runner"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "runner", "runner.go"), []byte("package runner"), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}

	// Entry A (oldest) then Entry B (newest) in file order
	content := "## testing: entry-A [review, runner/runner.go:10]\nOldest entry\n\n## testing: entry-B [review, runner/runner.go:20]\nNewest entry"

	valid, _ := ValidateLearnings(tmpDir, content)

	// After reverse: B should come before A (recency-first)
	idxB := strings.Index(valid, "entry-B")
	idxA := strings.Index(valid, "entry-A")
	if idxB < 0 || idxA < 0 {
		t.Fatalf("both entries should be in valid output, got %q", valid)
	}
	if idxB >= idxA {
		t.Errorf("entry-B (newest) should come BEFORE entry-A (oldest) in recency-first order, B at %d, A at %d", idxB, idxA)
	}
}

// TestValidateLearnings_EmptyContent verifies empty/whitespace content returns empty.
func TestValidateLearnings_EmptyContent(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	cases := []struct {
		name    string
		content string
	}{
		{"empty string", ""},
		{"whitespace only", "   \n  \n  "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			valid, stale := ValidateLearnings(tmpDir, tc.content)
			if valid != "" {
				t.Errorf("valid should be empty, got %q", valid)
			}
			if stale != "" {
				t.Errorf("stale should be empty, got %q", stale)
			}
		})
	}
}

// TestValidateLearnings_NoCitation verifies entries without citation are treated as valid.
func TestValidateLearnings_NoCitation(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(tmpDir, "runner"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "runner", "runner.go"), []byte("package runner"), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}

	// First entry has no citation, second has valid citation
	content := "## general: patterns\nGeneral pattern without file citation\n\n## testing: specific [review, runner/runner.go:10]\nSpecific with citation"

	valid, stale := ValidateLearnings(tmpDir, content)

	if !strings.Contains(valid, "General pattern without file citation") {
		t.Errorf("valid should contain no-citation entry, got %q", valid)
	}
	if !strings.Contains(valid, "Specific with citation") {
		t.Errorf("valid should contain cited entry, got %q", valid)
	}
	if stale != "" {
		t.Errorf("stale should be empty (no stale entries), got %q", stale)
	}
}

// TestValidateLearnings_CitationWithoutComma verifies extractCitationFile returns ""
// when the citation text inside [...] has no comma (len(parts) < 2).
func TestValidateLearnings_CitationWithoutComma(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	content := "## testing: topic [no-comma]\nContent for the entry goes here."

	valid, stale := ValidateLearnings(tmpDir, content)

	if !strings.Contains(valid, "Content for the entry goes here.") {
		t.Errorf("valid should contain entry, got %q", valid)
	}
	if stale != "" {
		t.Errorf("stale = %q, want empty (no-comma citation treated as no-file)", stale)
	}
}

// TestBuildKnowledgeReplacements_AllFiles verifies all knowledge channels populate correctly.
func TestBuildKnowledgeReplacements_AllFiles(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	// Create LEARNINGS.md with valid citation
	if err := os.MkdirAll(filepath.Join(tmpDir, "runner"), 0755); err != nil {
		t.Fatalf("mkdir runner: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "runner", "runner.go"), []byte("package runner"), 0644); err != nil {
		t.Fatalf("write runner.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "LEARNINGS.md"),
		[]byte("## testing: patterns [review, runner/runner.go:1]\nImportant pattern"), 0644); err != nil {
		t.Fatalf("write LEARNINGS.md: %v", err)
	}

	// Create ralph rules
	rulesDir := filepath.Join(tmpDir, ".ralph", "rules")
	if err := os.MkdirAll(rulesDir, 0755); err != nil {
		t.Fatalf("mkdir rules: %v", err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "ralph-critical.md"), []byte("Critical rule content"), 0644); err != nil {
		t.Fatalf("write ralph-critical.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "ralph-testing.md"), []byte("Testing rule content"), 0644); err != nil {
		t.Fatalf("write ralph-testing.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "ralph-misc.md"), []byte("Misc rule content"), 0644); err != nil {
		t.Fatalf("write ralph-misc.md: %v", err)
	}

	replacements, appendSys, err := BuildKnowledgeReplacements(tmpDir, &config.Config{}, nil)
	if err != nil {
		t.Fatalf("BuildKnowledgeReplacements error: %v", err)
	}

	// LEARNINGS.md content should be present
	learnings := replacements["__LEARNINGS_CONTENT__"]
	if !strings.Contains(learnings, "Important pattern") {
		t.Errorf("__LEARNINGS_CONTENT__ should contain 'Important pattern', got %q", learnings)
	}

	// Channel 1: ralph-critical.md via append-system-prompt
	if appendSys == nil {
		t.Fatal("appendSysPrompt should not be nil when ralph-critical.md exists")
	}
	if !strings.Contains(*appendSys, "Critical rule content") {
		t.Errorf("appendSysPrompt should contain 'Critical rule content', got %q", *appendSys)
	}

	// Channel 2: remaining ralph-*.md
	knowledge := replacements["__RALPH_KNOWLEDGE__"]
	if !strings.Contains(knowledge, "Testing rule content") {
		t.Errorf("__RALPH_KNOWLEDGE__ should contain 'Testing rule content', got %q", knowledge)
	}
	if !strings.Contains(knowledge, "Misc rule content") {
		t.Errorf("__RALPH_KNOWLEDGE__ should contain 'Misc rule content', got %q", knowledge)
	}
	// Channel 2 should NOT contain critical (it goes to Channel 1)
	if strings.Contains(knowledge, "Critical rule content") {
		t.Errorf("__RALPH_KNOWLEDGE__ should NOT contain 'Critical rule content'")
	}
}

// TestBuildKnowledgeReplacements_MissingFiles verifies missing files produce empty strings.
func TestBuildKnowledgeReplacements_MissingFiles(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	replacements, appendSys, err := BuildKnowledgeReplacements(tmpDir, &config.Config{}, nil)
	if err != nil {
		t.Fatalf("BuildKnowledgeReplacements error: %v", err)
	}

	if replacements["__LEARNINGS_CONTENT__"] != "" {
		t.Errorf("__LEARNINGS_CONTENT__ should be empty, got %q", replacements["__LEARNINGS_CONTENT__"])
	}
	if replacements["__RALPH_KNOWLEDGE__"] != "" {
		t.Errorf("__RALPH_KNOWLEDGE__ should be empty, got %q", replacements["__RALPH_KNOWLEDGE__"])
	}
	if appendSys != nil {
		t.Errorf("appendSysPrompt should be nil when no ralph-critical.md, got %q", *appendSys)
	}
}

// TestBuildKnowledgeReplacements_CriticalChannel verifies Channel 1 delivery.
func TestBuildKnowledgeReplacements_CriticalChannel(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	rulesDir := filepath.Join(tmpDir, ".ralph", "rules")
	if err := os.MkdirAll(rulesDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "ralph-critical.md"), []byte("High-frequency rules here"), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}

	_, appendSys, err := BuildKnowledgeReplacements(tmpDir, &config.Config{}, nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if appendSys == nil {
		t.Fatal("appendSysPrompt should not be nil")
	}
	if *appendSys != "High-frequency rules here" {
		t.Errorf("appendSysPrompt = %q, want %q", *appendSys, "High-frequency rules here")
	}
}

// TestBuildKnowledgeReplacements_ExcludesIndex verifies ralph-index.md is excluded.
func TestBuildKnowledgeReplacements_ExcludesIndex(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	rulesDir := filepath.Join(tmpDir, ".ralph", "rules")
	if err := os.MkdirAll(rulesDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "ralph-index.md"), []byte("Index should be excluded"), 0644); err != nil {
		t.Fatalf("write ralph-index.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "ralph-testing.md"), []byte("Testing content"), 0644); err != nil {
		t.Fatalf("write ralph-testing.md: %v", err)
	}

	replacements, appendSys, err := BuildKnowledgeReplacements(tmpDir, &config.Config{}, nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}

	knowledge := replacements["__RALPH_KNOWLEDGE__"]
	if strings.Contains(knowledge, "Index should be excluded") {
		t.Errorf("__RALPH_KNOWLEDGE__ should NOT contain ralph-index.md content")
	}
	if !strings.Contains(knowledge, "Testing content") {
		t.Errorf("__RALPH_KNOWLEDGE__ should contain 'Testing content', got %q", knowledge)
	}
	if appendSys != nil {
		t.Errorf("appendSysPrompt should be nil (no ralph-critical.md)")
	}
}

// TestBuildKnowledgeReplacements_TemplateSyntaxSafe verifies Go template syntax is preserved.
func TestBuildKnowledgeReplacements_TemplateSyntaxSafe(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(tmpDir, "runner"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "runner", "runner.go"), []byte("package runner"), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}
	dangerousContent := "## testing: templates [review, runner/runner.go:1]\nUse {{.Field}} and {{range .Items}}{{end}} in templates"
	if err := os.WriteFile(filepath.Join(tmpDir, "LEARNINGS.md"), []byte(dangerousContent), 0644); err != nil {
		t.Fatalf("write LEARNINGS.md: %v", err)
	}

	replacements, _, err := BuildKnowledgeReplacements(tmpDir, &config.Config{}, nil)
	if err != nil {
		t.Fatalf("BuildKnowledgeReplacements error: %v", err)
	}

	learnings := replacements["__LEARNINGS_CONTENT__"]
	if !strings.Contains(learnings, "{{.Field}}") {
		t.Errorf("template syntax should be preserved literally, got %q", learnings)
	}
	if !strings.Contains(learnings, "{{range .Items}}") {
		t.Errorf("template range syntax should be preserved literally, got %q", learnings)
	}
}

// TestBuildKnowledgeReplacements_LearningsReadError verifies error on directory-as-file.
func TestBuildKnowledgeReplacements_LearningsReadError(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	// Create LEARNINGS.md as a directory — os.ReadFile returns non-NotExist error
	if err := os.MkdirAll(filepath.Join(tmpDir, "LEARNINGS.md"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	_, _, err := BuildKnowledgeReplacements(tmpDir, &config.Config{}, nil)
	if err == nil {
		t.Fatal("expected error when LEARNINGS.md is a directory, got nil")
	}
	if !strings.Contains(err.Error(), "read learnings:") {
		t.Errorf("error should contain 'read learnings:', got %q", err.Error())
	}
}

// TestBuildKnowledgeReplacements_RuleReadError verifies error on rule directory-as-file.
func TestBuildKnowledgeReplacements_RuleReadError(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	rulesDir := filepath.Join(tmpDir, ".ralph", "rules")
	if err := os.MkdirAll(rulesDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// Create ralph-broken.md as a directory — os.ReadFile will fail
	if err := os.MkdirAll(filepath.Join(rulesDir, "ralph-broken.md"), 0755); err != nil {
		t.Fatalf("mkdir broken: %v", err)
	}

	_, _, err := BuildKnowledgeReplacements(tmpDir, &config.Config{}, nil)
	if err == nil {
		t.Fatal("expected error when ralph-broken.md is a directory, got nil")
	}
	if !strings.Contains(err.Error(), "read rule ralph-broken.md:") {
		t.Errorf("error should contain 'read rule ralph-broken.md:', got %q", err.Error())
	}
}

// TestBuildKnowledgeReplacements_HasLearnings verifies presence/absence of learnings.
func TestBuildKnowledgeReplacements_HasLearnings(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()

	// Create LEARNINGS.md with valid content
	if err := os.MkdirAll(filepath.Join(tmpDir, "runner"), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "runner", "runner.go"), []byte("package runner"), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "LEARNINGS.md"),
		[]byte("## testing: patterns [review, runner/runner.go:1]\nImportant pattern"), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}

	replacements, _, err := BuildKnowledgeReplacements(tmpDir, &config.Config{}, nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}

	hasLearnings := replacements["__LEARNINGS_CONTENT__"] != ""
	if !hasLearnings {
		t.Error("HasLearnings should be true when LEARNINGS.md has validated content")
	}

	// Without LEARNINGS.md
	emptyDir := t.TempDir()
	emptyReplacements, _, err := BuildKnowledgeReplacements(emptyDir, &config.Config{}, nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	hasLearningsEmpty := emptyReplacements["__LEARNINGS_CONTENT__"] != ""
	if hasLearningsEmpty {
		t.Error("HasLearnings should be false when no LEARNINGS.md")
	}
}

// --- Story 32-3: FilterSelfReferentialLearnings tests ---

// TestFilterSelfReferentialLearnings_ExcludesOrchestrator (AC-5): entries with
// category in configurableTags are dropped; domain entries pass through.
func TestFilterSelfReferentialLearnings_ExcludesOrchestrator(t *testing.T) {
	content := `## extract-insights: misdispatched on task:02fefe [review, foo.go:1]
body 1

## errors: Missing await in async function [review, src/auth.ts:120]
body 2

## extract-insights: orchestrator gate not wired [review, foo.go:2]
body 3

## prisma: schema migration safety [review, prisma/schema.prisma:5]
body 4

## chore-commit: empty fixation pattern [review, runner/runner.go:3]
body 5
`
	filtered, dropped := FilterSelfReferentialLearnings(content, []string{"extract-insights", "chore-commit", "needs-formatting", "orchestrator"})
	if dropped != 3 {
		t.Errorf("dropped = %d, want 3 (2 extract-insights + 1 chore-commit)", dropped)
	}
	if !strings.Contains(filtered, "errors: Missing await") {
		t.Errorf("filtered missing 'errors: Missing await':\n%s", filtered)
	}
	if !strings.Contains(filtered, "prisma: schema migration safety") {
		t.Errorf("filtered missing 'prisma: schema migration safety':\n%s", filtered)
	}
	if strings.Contains(filtered, "extract-insights") {
		t.Errorf("filtered should not contain 'extract-insights':\n%s", filtered)
	}
	if strings.Contains(filtered, "chore-commit") {
		t.Errorf("filtered should not contain 'chore-commit':\n%s", filtered)
	}
}

// TestFilterSelfReferentialLearnings_PreservesDomainEntries (AC-6): when no
// section matches either branch, output equals input modulo whitespace.
func TestFilterSelfReferentialLearnings_PreservesDomainEntries(t *testing.T) {
	content := `## errors: Missing await in async function [review, src/auth.ts:120]
body 1

## prisma: schema migration safety [review, prisma/schema.prisma:5]
body 2

## jose: JWT verification edge cases [review, src/jwt.ts:42]
body 3

## jwt: token expiry handling [review, src/jwt.ts:55]
body 4

## testing: snapshot-vs-real DB [review, tests/db.test.ts:1]
body 5
`
	filtered, dropped := FilterSelfReferentialLearnings(content, []string{"orchestrator", "extract-insights", "chore-commit", "needs-formatting"})
	if dropped != 0 {
		t.Errorf("dropped = %d, want 0 (no domain entries should match)", dropped)
	}
	// Whitespace between sections is normalized by splitSections/joinSections;
	// assert preserved by section count and presence rather than exact bytes.
	wantHeaders := []string{
		"## errors: Missing await",
		"## prisma: schema migration safety",
		"## jose: JWT verification",
		"## jwt: token expiry",
		"## testing: snapshot-vs-real DB",
	}
	for _, h := range wantHeaders {
		if !strings.Contains(filtered, h) {
			t.Errorf("filtered missing header %q:\n%s", h, filtered)
		}
	}
	if c := strings.Count(filtered, "\n## "); c+1 != len(wantHeaders) {
		t.Errorf("section count = %d, want %d", c+1, len(wantHeaders))
	}
}

// TestFilterSelfReferentialLearnings_PathPrefixCatchesFutureTags (AC-6b):
// path-prefix branch catches "ralph/", "runner/", "ralph-internal/",
// "ralph-tooling/" without configurable list. Tested with empty configurable
// list to isolate the path-prefix branch.
func TestFilterSelfReferentialLearnings_PathPrefixCatchesFutureTags(t *testing.T) {
	content := `## runner/dirty-state-recovery: ralph dirty restore behavior [review, runner/runner.go:300]
body 1

## ralph/plan-mode: bmad mode primacy ordering [review, plan/plan.go:42]
body 2

## ralph-internal/sprint-rotate: epic_regen between iterations [review, runner/escalation.go:1908]
body 3

## errors: Missing await in async function [review, src/auth.ts:120]
body 4
`
	filtered, dropped := FilterSelfReferentialLearnings(content, []string{})
	if dropped != 3 {
		t.Errorf("dropped = %d, want 3 (3 path-prefix matches)", dropped)
	}
	if strings.Contains(filtered, "runner/dirty-state-recovery") {
		t.Errorf("filtered should not contain 'runner/dirty-state-recovery':\n%s", filtered)
	}
	if strings.Contains(filtered, "ralph/plan-mode") {
		t.Errorf("filtered should not contain 'ralph/plan-mode':\n%s", filtered)
	}
	if strings.Contains(filtered, "ralph-internal/sprint-rotate") {
		t.Errorf("filtered should not contain 'ralph-internal/sprint-rotate':\n%s", filtered)
	}
	if !strings.Contains(filtered, "errors: Missing await") {
		t.Errorf("filtered missing 'errors: Missing await':\n%s", filtered)
	}
}

// TestFilterSelfReferentialLearnings_ConfigurableListExtension (AC-6c): custom
// tag (not in default) is filtered; default tags don't apply when not passed.
func TestFilterSelfReferentialLearnings_ConfigurableListExtension(t *testing.T) {
	content := `## future-internal-tag: foo [review, runner/runner.go:42]
body 1

## errors: bar [review, src/foo.ts:10]
body 2
`
	filtered, dropped := FilterSelfReferentialLearnings(content, []string{"future-internal-tag"})
	if dropped != 1 {
		t.Errorf("dropped = %d, want 1 (custom tag matched)", dropped)
	}
	if !strings.Contains(filtered, "errors: bar") {
		t.Errorf("filtered missing 'errors: bar':\n%s", filtered)
	}
	if strings.Contains(filtered, "future-internal-tag") {
		t.Errorf("filtered should not contain 'future-internal-tag':\n%s", filtered)
	}
}

// TestFilterSelfReferentialLearnings_EmptyContent (AC-6d): empty string is a
// no-op — return ("", 0) without panic.
func TestFilterSelfReferentialLearnings_EmptyContent(t *testing.T) {
	filtered, dropped := FilterSelfReferentialLearnings("", []string{"orchestrator"})
	if filtered != "" {
		t.Errorf("filtered = %q, want empty", filtered)
	}
	if dropped != 0 {
		t.Errorf("dropped = %d, want 0", dropped)
	}
}

// TestFilterSelfReferentialLearnings_OrphanFirstParagraph (AC-6e): the orphan
// first paragraph (text before any "## " header) and section-less content
// pass through unchanged — guard against over-aggressive filtering.
func TestFilterSelfReferentialLearnings_OrphanFirstParagraph(t *testing.T) {
	content := `# LEARNINGS

This is a top-of-file paragraph without ## header.

## errors: Missing await [review, src/auth.ts:120]
body
`
	filtered, dropped := FilterSelfReferentialLearnings(content, []string{"orchestrator", "extract-insights", "chore-commit", "needs-formatting"})
	if dropped != 0 {
		t.Errorf("dropped = %d, want 0 (only domain header should remain)", dropped)
	}
	if !strings.Contains(filtered, "# LEARNINGS") {
		t.Errorf("filtered missing '# LEARNINGS' (orphan paragraph dropped):\n%s", filtered)
	}
	if !strings.Contains(filtered, "top-of-file paragraph") {
		t.Errorf("filtered missing 'top-of-file paragraph':\n%s", filtered)
	}
	if !strings.Contains(filtered, "errors: Missing await") {
		t.Errorf("filtered missing 'errors: Missing await':\n%s", filtered)
	}
}

// TestFilterSelfReferentialLearnings_CaseInsensitive (AC-6f): both branches
// match case-insensitively — config tag via EqualFold, path prefix via
// ToLower(headerLine).
func TestFilterSelfReferentialLearnings_CaseInsensitive(t *testing.T) {
	content := `## EXTRACT-INSIGHTS: misdispatched [review, foo.go:1]
body 1

## Ralph/PLAN-MODE: foo [review, plan/plan.go:42]
body 2
`
	filtered, dropped := FilterSelfReferentialLearnings(content, []string{"extract-insights"})
	if dropped != 2 {
		t.Errorf("dropped = %d, want 2 (uppercase config tag + uppercase path prefix)", dropped)
	}
	if strings.TrimSpace(filtered) != "" {
		t.Errorf("filtered should be empty after both sections dropped, got:\n%s", filtered)
	}
}

// TestBuildKnowledgeReplacements_FiltersSelfReferential (AC-6j integration):
// end-to-end verification that BuildKnowledgeReplacements applies the filter
// when cfg.LearningSelfReferentialTags is populated.
func TestBuildKnowledgeReplacements_FiltersSelfReferential(t *testing.T) {
	tmpDir := t.TempDir()
	learnings := `## extract-insights: misdispatched [review, foo.go:1]
body 1

## errors: Missing await [review, ` + "src/auth.ts:120]" + `
body 2

## chore-commit: empty fixation [review, runner/runner.go:3]
body 3

## ralph/plan-mode: foo [review, plan/plan.go:42]
body 4

## prisma: migration [review, prisma/schema.prisma:5]
body 5
`
	// Create the citation files so ValidateLearnings does not flag any as stale.
	mustWrite := func(rel, body string) {
		full := filepath.Join(tmpDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(full, []byte(body), 0644); err != nil {
			t.Fatalf("WriteFile %s: %v", rel, err)
		}
	}
	mustWrite("foo.go", "package foo\n")
	mustWrite("src/auth.ts", "// auth\n")
	mustWrite("runner/runner.go", "package runner\n")
	mustWrite("plan/plan.go", "package plan\n")
	mustWrite("prisma/schema.prisma", "// schema\n")
	mustWrite("LEARNINGS.md", learnings)

	cfg := &config.Config{
		LearningSelfReferentialTags: append([]string{}, config.DefaultLearningSelfReferentialTags...),
	}
	replacements, _, err := BuildKnowledgeReplacements(tmpDir, cfg, nil)
	if err != nil {
		t.Fatalf("BuildKnowledgeReplacements error: %v", err)
	}
	got := replacements["__LEARNINGS_CONTENT__"]
	if !strings.Contains(got, "errors: Missing await") {
		t.Errorf("placeholder missing 'errors: Missing await':\n%s", got)
	}
	if !strings.Contains(got, "prisma: migration") {
		t.Errorf("placeholder missing 'prisma: migration':\n%s", got)
	}
	if strings.Contains(got, "extract-insights") {
		t.Errorf("placeholder still contains 'extract-insights':\n%s", got)
	}
	if strings.Contains(got, "chore-commit") {
		t.Errorf("placeholder still contains 'chore-commit':\n%s", got)
	}
	if strings.Contains(got, "ralph/plan-mode") {
		t.Errorf("placeholder still contains 'ralph/plan-mode':\n%s", got)
	}
}
