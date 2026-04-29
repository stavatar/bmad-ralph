package runner

import (
	"strings"
	"testing"
)

// --- Story 32-8: LEARNINGS parser skip section headers (Bug M-3) ---

// TestParseEntries_SkipsHeaders (AC-3) verifies that markdown section headers
// (## Tooling, ## Errors, ### Subsection) are skipped and do NOT create
// pseudo-entries with empty Category/Topic. Only lesson entries with full
// "## category: topic [citation]" structure are parsed.
func TestParseEntries_SkipsHeaders(t *testing.T) {
	t.Parallel()

	content := "## Tooling\n\n" +
		"## tooling: extract-insights misdispatched [review, foo.go:42]\nbody 1\n\n" +
		"## Errors\n\n" +
		"## errors: missing await [review, src/auth.ts:120]\nbody 2\n\n" +
		"### Subsection\n\n" +
		"## prisma: schema migration safety [review, prisma/schema.prisma:5]\nbody 3\n"

	entries := parseEntries(content)

	if len(entries) != 3 {
		t.Fatalf("entry count = %d, want 3 (section headers should be skipped)", len(entries))
	}

	if entries[0].Category != "tooling" {
		t.Errorf("entries[0].Category = %q, want \"tooling\"", entries[0].Category)
	}
	if entries[0].Topic != "extract-insights misdispatched" {
		t.Errorf("entries[0].Topic = %q, want \"extract-insights misdispatched\"", entries[0].Topic)
	}
	if entries[0].Content != "body 1" {
		t.Errorf("entries[0].Content = %q, want \"body 1\"", entries[0].Content)
	}

	if entries[1].Category != "errors" {
		t.Errorf("entries[1].Category = %q, want \"errors\"", entries[1].Category)
	}
	if entries[1].Topic != "missing await" {
		t.Errorf("entries[1].Topic = %q, want \"missing await\"", entries[1].Topic)
	}
	if entries[1].Content != "body 2" {
		t.Errorf("entries[1].Content = %q, want \"body 2\"", entries[1].Content)
	}

	if entries[2].Category != "prisma" {
		t.Errorf("entries[2].Category = %q, want \"prisma\"", entries[2].Category)
	}
	if entries[2].Topic != "schema migration safety" {
		t.Errorf("entries[2].Topic = %q, want \"schema migration safety\"", entries[2].Topic)
	}
	if entries[2].Content != "body 3" {
		t.Errorf("entries[2].Content = %q, want \"body 3\"", entries[2].Content)
	}
}

// TestParseEntries_HandlesMultipleHeaderLevels (AC-4) verifies that H1, H2, H3
// section headers are all skipped when they don't match the lesson entry pattern.
func TestParseEntries_HandlesMultipleHeaderLevels(t *testing.T) {
	t.Parallel()

	content := "# Title\n\n" +
		"## Tooling\n\n" +
		"### Subsection\n\n" +
		"## tooling: extract-insights misdispatched [review, foo.go:42]\nbody\n"

	entries := parseEntries(content)

	if len(entries) != 1 {
		t.Fatalf("entry count = %d, want 1 (all section headers skipped)", len(entries))
	}

	if entries[0].Category != "tooling" {
		t.Errorf("entries[0].Category = %q, want \"tooling\"", entries[0].Category)
	}
}

// TestParseEntries_SkipDoesNotBreakContentAccumulation (AC-4b) verifies that
// section headers in the middle of entry content close the current entry (Variant A).
func TestParseEntries_SkipDoesNotBreakContentAccumulation(t *testing.T) {
	t.Parallel()

	content := "## tooling: extract-insights misdispatched [review, foo.go:42]\nbody line 1\nbody line 2\n\n" +
		"## Subsection\n\n" +
		"body line 3 (after section header skip)\n\n" +
		"## errors: missing await [review, src/auth.ts:120]\nbody line 4\n"

	entries := parseEntries(content)

	if len(entries) != 2 {
		t.Fatalf("entry count = %d, want 2 (section header closed first entry)", len(entries))
	}

	if entries[0].Category != "tooling" {
		t.Errorf("entries[0].Category = %q, want \"tooling\"", entries[0].Category)
	}
	if entries[0].Content != "body line 1\nbody line 2" {
		t.Errorf("entries[0].Content = %q, want \"body line 1\\nbody line 2\"", entries[0].Content)
	}

	if entries[1].Category != "errors" {
		t.Errorf("entries[1].Category = %q, want \"errors\"", entries[1].Category)
	}
	if entries[1].Content != "body line 4" {
		t.Errorf("entries[1].Content = %q, want \"body line 4\"", entries[1].Content)
	}
}

// TestParseEntries_MalformedLessonHeaderNotSkipped (defensive) verifies that
// malformed lesson entries (e.g., "## tooling: foo" without citation) are NOT
// skipped by the sectionHeaderRegex guard — they have `:` so they don't match
// the pure-section-header pattern. They still reach parseHeader, which may
// produce empty fields (strict regex requires [citation]). The key invariant:
// the entry EXISTS (will be caught by G1:format gate downstream).
func TestParseEntries_MalformedLessonHeaderNotSkipped(t *testing.T) {
	t.Parallel()

	content := "## tooling: foo\nThis content is long enough for G6 validation.\n"

	entries := parseEntries(content)

	// Malformed header has `:` so sectionHeaderRegex does NOT match → not skipped.
	// parseHeader may leave Category/Topic empty (strict regex), but entry must exist
	// so G1:format gate can flag it downstream.
	if len(entries) != 1 {
		t.Fatalf("entry count = %d, want 1 (malformed entry should NOT be skipped)", len(entries))
	}

	// Entry exists and has accumulated content (includes rawHeader + body)
	if !strings.Contains(entries[0].Content, "long enough for G6") {
		t.Errorf("entries[0].Content = %q, want content accumulated from body line", entries[0].Content)
	}
}
