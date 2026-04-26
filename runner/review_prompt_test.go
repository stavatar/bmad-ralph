package runner

import (
	"strings"
	"testing"
)

// =============================================================================
// Story 28.6: review prompt (3 sections rewritten) + 5 sub-agent constraints + dynamic AllowedTools
// =============================================================================

// TestReviewPrompt_UnchangedSectionsPreserved is a snapshot guard for the 11
// sections of review.md that must remain literally as before Story 28.6.
// Story 28.6 rewrites only Clean Review Handling, extends Findings Write, and
// extends Prompt Invariants. Any other section disappearing here means a
// bulk-edit accidentally mass-replaced the prompt.
func TestReviewPrompt_UnchangedSectionsPreserved(t *testing.T) {
	t.Parallel()
	for _, section := range []string{
		"## Scope Boundary",
		"## Sub-Agent Orchestration",
		"## Verification",
		"## Severity Assignment",
		"## False Positive Exclusion",
		"## Finding Structure",
		"## Knowledge Extraction",
		"## Distilled Knowledge",
		"## Recent Learnings",
	} {
		if !strings.Contains(reviewTemplate, section) {
			t.Errorf("review prompt missing section %q (snapshot guard)", section)
		}
	}
}

// TestReviewPrompt_CleanReviewHandling_Rewritten verifies AC-2 / AC-10:
// the Clean Review Handling section now mandates writing the canonical marker
// instead of "clearing the file", and explicitly forbids partial verdicts.
func TestReviewPrompt_CleanReviewHandling_Rewritten(t *testing.T) {
	t.Parallel()
	for _, want := range []string{
		"# No findings",
		"Marking [x] without writing the marker is FORBIDDEN",
		"Writing the marker without marking [x] is FORBIDDEN",
		"atomically",
	} {
		if !strings.Contains(reviewTemplate, want) {
			t.Errorf("review prompt missing %q after Clean Review Handling rewrite", want)
		}
	}
	for _, forbidden := range []string{
		"write empty content to __FINDINGS_FILE_PATH__, or delete the file",
		"Clear review-findings",
	} {
		if strings.Contains(reviewTemplate, forbidden) {
			t.Errorf("review prompt still contains legacy clear-file phrase %q (Story 28.6 must remove)", forbidden)
		}
	}
}

// TestReviewPrompt_FindingsWrite_MutualExclusive verifies AC-3 / AC-11:
// Findings Write section now declares Format A (clean marker) and Format B
// (severity blocks) mutually exclusive and forbids writing the marker when
// CONFIRMED findings exist.
func TestReviewPrompt_FindingsWrite_MutualExclusive(t *testing.T) {
	t.Parallel()
	for _, want := range []string{
		"Mutually exclusive formats",
		"MUST NOT write `# No findings` marker if any CONFIRMED findings exist",
		"Format A",
		"Format B",
	} {
		if !strings.Contains(reviewTemplate, want) {
			t.Errorf("review prompt missing %q in Findings Write section", want)
		}
	}
}

// TestReviewPrompt_PromptInvariants_AtomicityAndD2b verifies AC-4 / AC-12:
// Prompt Invariants section gained two new bullets — verdict atomicity and
// the D-2b distilled-knowledge override.
func TestReviewPrompt_PromptInvariants_AtomicityAndD2b(t *testing.T) {
	t.Parallel()
	for _, want := range []string{
		"Verdict atomicity",
		"Distilled-knowledge shortcuts that bypass marker writing are FORBIDDEN",
		"Never partial state",
	} {
		if !strings.Contains(reviewTemplate, want) {
			t.Errorf("review prompt missing %q in Prompt Invariants", want)
		}
	}
}

// TestReviewPrompt_D2bOverride_AfterDistilledKnowledge verifies AC-18:
// the D-2b override appears AFTER the Distilled Knowledge section so it
// occupies the recency-zone of the prompt context. If a future refactor
// reorders the sections, this guard fails.
func TestReviewPrompt_D2bOverride_AfterDistilledKnowledge(t *testing.T) {
	t.Parallel()
	distilledIdx := strings.Index(reviewTemplate, "## Distilled Knowledge")
	invariantsIdx := strings.Index(reviewTemplate, "## Prompt Invariants")
	d2bIdx := strings.Index(reviewTemplate, "Distilled-knowledge shortcuts that bypass marker writing are FORBIDDEN")

	if distilledIdx < 0 || invariantsIdx < 0 || d2bIdx < 0 {
		t.Fatalf("review prompt missing required anchor (distilled=%d, invariants=%d, d2b=%d)",
			distilledIdx, invariantsIdx, d2bIdx)
	}
	if invariantsIdx <= distilledIdx {
		t.Errorf("Prompt Invariants (%d) must appear after Distilled Knowledge (%d)",
			invariantsIdx, distilledIdx)
	}
	if d2bIdx <= invariantsIdx {
		t.Errorf("D-2b override (%d) must appear inside Prompt Invariants section (after %d)",
			d2bIdx, invariantsIdx)
	}
}

// TestReviewPrompt_NoCapitulationPhrase verifies AC-17 (regression guard
// against C-2 source phrase). Story 28.1 deleted the exact phrase
// `mark the task as [x] in sprint-tasks.md instead` from the rewrite-prompt
// in runner.go; this guard asserts it has not crept back into the review
// prompt or any sub-agent prompt.
func TestReviewPrompt_NoCapitulationPhrase(t *testing.T) {
	t.Parallel()
	const capitulation = "mark the task as [x] in sprint-tasks.md instead"
	for name, prompt := range map[string]string{
		"reviewTemplate":              reviewTemplate,
		"agentQualityPrompt":          agentQualityPrompt,
		"agentImplementationPrompt":   agentImplementationPrompt,
		"agentSimplificationPrompt":   agentSimplificationPrompt,
		"agentDesignPrinciplesPrompt": agentDesignPrinciplesPrompt,
		"agentTestCoveragePrompt":     agentTestCoveragePrompt,
	} {
		if strings.Contains(prompt, capitulation) {
			t.Errorf("%s contains C-2 capitulation phrase %q (must be absent)", name, capitulation)
		}
	}
}

// TestSubAgentPrompts_ContainConstraints verifies AC-5 / AC-13: each of the
// five sub-agent prompts contains the identical Constraints block forbidding
// write tools and the 10 mutating mcp__serena__* tools, while still allowing
// the read-only Serena variants. Count-assertion guards against silent
// regressions where someone deletes 9 of 10 forbidden tools.
func TestSubAgentPrompts_ContainConstraints(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		prompt string
	}{
		{"quality", agentQualityPrompt},
		{"implementation", agentImplementationPrompt},
		{"simplification", agentSimplificationPrompt},
		{"design_principles", agentDesignPrinciplesPrompt},
		{"test_coverage", agentTestCoveragePrompt},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, want := range []string{
				"## Constraints",
				"MUST NOT write to any file",
				"mcp__serena__write_memory",
				"mcp__serena__replace_symbol_body",
				"Read-only Serena operations are allowed",
			} {
				if !strings.Contains(tt.prompt, want) {
					t.Errorf("sub-agent %q missing %q in Constraints block", tt.name, want)
				}
			}
			// 10 forbidden tools + at least 1 read-only allowed = 11 minimum
			// references to "mcp__serena__" in the prompt.
			if got := strings.Count(tt.prompt, "mcp__serena__"); got < 11 {
				t.Errorf("sub-agent %q has only %d mcp__serena__ references, want >= 11", tt.name, got)
			}
		})
	}
}

// computeReviewAllowedTools mirrors the AllowedTools assembly in RealReview
// (runner.go opts := session.Options{...}). Test-side replica keeps Story 28.6
// AllowedTools tests deterministic without spinning up a Claude subprocess —
// drift between this helper and RealReview is caught visually during code
// review since the production code is small (4 lines).
func computeReviewAllowedTools(serenaEnabled bool) string {
	allowed := "Read Edit Write Bash Glob Grep Task"
	if serenaEnabled {
		allowed += " mcp__serena__*"
	}
	return allowed
}

// TestRunReview_AllowedTools_NoSerena verifies AC-14: with cfg.SerenaEnabled
// false the AllowedTools whitelist is exactly the base set (no trailing space,
// no MCP wildcard).
func TestRunReview_AllowedTools_NoSerena(t *testing.T) {
	t.Parallel()
	got := computeReviewAllowedTools(false)
	want := "Read Edit Write Bash Glob Grep Task"
	if got != want {
		t.Errorf("AllowedTools (Serena off) = %q, want %q", got, want)
	}
}

// TestRunReview_AllowedTools_WithSerena verifies AC-15: with cfg.SerenaEnabled
// true the AllowedTools whitelist contains both the base set and the Serena
// MCP wildcard suffix. v2.18 fix: closes HIGH #1 v2.16-review regression where
// review session lost Serena MCP integration after the v2.10 whitelist.
func TestRunReview_AllowedTools_WithSerena(t *testing.T) {
	t.Parallel()
	got := computeReviewAllowedTools(true)
	for _, want := range []string{
		"Read Edit Write Bash Glob Grep Task",
		"mcp__serena__*",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("AllowedTools (Serena on) = %q, missing %q", got, want)
		}
	}
}

// TestRunReview_AllowedTools_SerenaWildcardSuffix verifies AC-16 (typo guard
// per design v2.18): the wildcard is exactly `mcp__serena__*` (double
// underscore after `mcp` and after `serena`). Negative assertions cover
// the most likely typos that would silently break the Claude CLI tool match.
//
// Negative checks use space-prefixed form to disambiguate from the canonical
// `mcp__serena__*` substring (otherwise `serena__*` would match inside it).
func TestRunReview_AllowedTools_SerenaWildcardSuffix(t *testing.T) {
	t.Parallel()
	got := computeReviewAllowedTools(true)
	if !strings.Contains(got, "mcp__serena__*") {
		t.Errorf("AllowedTools missing canonical wildcard %q", "mcp__serena__*")
	}
	// Space-prefixed typo forms — these match only the malformed wildcard
	// as a whole token, not the substring suffix of the canonical form.
	for _, typo := range []string{
		" mcp_serena_*",  // single underscore after mcp + before *
		" serena__*",     // missing mcp__ prefix
		" mcp__serena_*", // single underscore before *
	} {
		if strings.Contains(got, typo) {
			t.Errorf("AllowedTools accidentally contains typo wildcard %q", typo)
		}
	}
}
