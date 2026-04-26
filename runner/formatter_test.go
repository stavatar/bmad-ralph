package runner

import (
	"strings"
	"testing"
)

// =============================================================================
// Story 28.5: formatter session (Haiku) — AllowedTools="Read Write" + prompt forbids marker
// =============================================================================

// TestFormatterPrompt_ContainsForbiddingMarker verifies AC-20: the embedded
// formatter prompt explicitly forbids writing the canonical clean marker.
// This test guards against silent regression of the prompt — the runtime
// HasCleanMarker rejection (caller side) is the second defense layer, but the
// prompt itself is the first. Both must be in place (defense-in-depth per
// design v2.4 + AC-7).
func TestFormatterPrompt_ContainsForbiddingMarker(t *testing.T) {
	t.Parallel()
	if formatterPrompt == "" {
		t.Fatal("formatterPrompt is empty — embed missing or file empty")
	}
	if !strings.Contains(formatterPrompt, "MUST NOT output") {
		t.Errorf("formatterPrompt missing 'MUST NOT output' clause")
	}
	if !strings.Contains(formatterPrompt, "# No findings") {
		t.Errorf("formatterPrompt missing '# No findings' marker reference")
	}
}

// TestFormatterPrompt_StructuralAnchors verifies the prompt contains the key
// structural anchors that the runtime expects formatter sessions to honour:
//   - "text reformatter" framing (vs reviewer/judge framing).
//   - "### [SEVERITY]" output format spec.
//   - "CANNOT_TRANSLATE" sentinel for the "no issues mentioned" fallback.
//
// Drift on any of these would silently change formatter behaviour while leaving
// run-level metrics looking fine. Document the contract here so renames in
// future stories surface in this test.
func TestFormatterPrompt_StructuralAnchors(t *testing.T) {
	t.Parallel()
	for _, anchor := range []string{
		"text reformatter",
		"### [SEVERITY]",
		"CANNOT_TRANSLATE",
		"DO NOT review code",
	} {
		if !strings.Contains(formatterPrompt, anchor) {
			t.Errorf("formatterPrompt missing anchor %q", anchor)
		}
	}
}

// TestFormatterPrompt_ForbidsTaskCheckbox verifies the prompt explicitly forbids
// the formatter from marking [x] in sprint-tasks.md — the formatter is a pure
// translator, not a verdict-maker. Mirrors the marker forbid clause; together
// they prevent the formatter from re-introducing the C-2 capitulation pattern
// from the legacy review-resume prompt that Story 28.1 deleted.
func TestFormatterPrompt_ForbidsTaskCheckbox(t *testing.T) {
	t.Parallel()
	// The exact phrase from design v2.27 — keep this test in lockstep with
	// the embedded prompt; do not relax to a substring match.
	want := "You MUST NOT decide whether issues are real or fake."
	if !strings.Contains(formatterPrompt, want) {
		t.Errorf("formatterPrompt missing verdict-forbid clause %q", want)
	}
}
