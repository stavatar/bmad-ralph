package knowledge

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bmad-ralph/bmad-ralph/config"
)

// Logger is the minimum interface BuildKnowledgeReplacements needs from its
// caller for AC-4 WARN telemetry. runner.RunLogger satisfies this interface
// (its Warn method has signature `Warn(msg string, kvs ...string)`); tests
// may pass nil. Defined locally here to avoid a runner→knowledge cycle.
//
// Story 32-3: only Warn is needed; if more methods are required later add
// them here, but keep the surface minimal so tests don't have to mock unused
// methods.
type Logger interface {
	Warn(msg string, kvs ...string)
}

// selfReferentialPathPrefixes are evergreen markers identifying ralph-internal
// LEARNINGS entries via heading prefix. Lowercased for case-insensitive match.
// Prefixes are compared against the heading line (after "## " strip), so a
// section "## ralph/plan-mode: foo [...]" lowercased becomes
// "ralph/plan-mode: foo" and matches "ralph/". The trailing "/" distinguishes
// path-style ralph-internal tags from canonical categories like "runner:" or
// "ralph:" (a colon, not slash, means it's a domain category) — Story 32-3
// Bug H-3.
var selfReferentialPathPrefixes = []string{
	"ralph/",
	"runner/",
	"ralph-internal/",
	"ralph-tooling/",
}

// learningHeaderRegex mirrors runner/knowledge_write.go:headerRegex — extracts
// category (first capture group) from "## category: topic [citation]". Kept as
// a local copy to avoid a knowledge→runner import cycle. If the canonical
// regex in runner/knowledge_write.go changes, update this mirror.
var learningHeaderRegex = regexp.MustCompile(`^##\s+(\w[\w-]*):\s+(.+?)\s+\[(.+)\]$`)

// MaxSelfReferentialDropsBeforeWarn is the threshold above which
// FilterSelfReferentialLearnings (called from BuildKnowledgeReplacements)
// emits a WARN log line — signal that the LEARNINGS petля is growing,
// prompting human review or distill cycle adjustment (Story 32-3 + 32-5
// interaction).
const MaxSelfReferentialDropsBeforeWarn = 5

// FilterSelfReferentialLearnings excludes self-referential ralph-internal
// LEARNINGS entries from injection content. An entry is "self-referential"
// when ANY of:
//
//	(a) Path-prefix evergreen: section's first heading line (lowercased,
//	    after "## " strip) starts with one of selfReferentialPathPrefixes
//	    (["ralph/", "runner/", "ralph-internal/", "ralph-tooling/"]).
//	    Catches ALL future ralph-internal tags without code change.
//	(b) Configurable list: section's category (per learningHeaderRegex first
//	    capture group) lowercase-equals one of configurableTags via
//	    strings.EqualFold (case-insensitive equality, NOT substring).
//	    Default tags via DefaultLearningSelfReferentialTags. Tag
//	    "orchestrator" matches category "Orchestrator" but does NOT match
//	    category "orchestration-helper".
//
// Behavior:
//   - Empty input → ("", 0).
//   - Sections that don't parse as headers (orphan first paragraph,
//     malformed entries) pass through unchanged — filter is conservative.
//   - Returns (filteredContent, droppedCount).
//   - Section order is preserved relative to input (filter only removes,
//     never reorders).
//
// Story 32-3 (Bug H-3): closes the self-reinforcing primacy-zone loop where
// LLM observes its own ralph-internal entries and writes more of them.
func FilterSelfReferentialLearnings(content string, configurableTags []string) (string, int) {
	if content == "" {
		return "", 0
	}
	sections := splitSections(content)
	if len(sections) == 0 {
		return "", 0
	}

	dropped := 0
	kept := make([]string, 0, len(sections))
	for _, sec := range sections {
		if isSelfReferentialSection(sec, configurableTags) {
			dropped++
			continue
		}
		kept = append(kept, sec)
	}
	return joinSections(kept), dropped
}

// isSelfReferentialSection returns true when a LEARNINGS section matches
// either branch (a) path-prefix or (b) configurable category list. Sections
// without a recognizable "## " header pass through (return false) so orphan
// first-paragraphs and malformed entries are preserved.
func isSelfReferentialSection(section string, configurableTags []string) bool {
	// Find the first "## " heading line in the section. splitSections
	// produces sections that begin with "## " for entries (non-first), or
	// arbitrary text for the orphan first paragraph.
	headerLine := ""
	for _, line := range strings.Split(section, "\n") {
		if strings.HasPrefix(line, "## ") {
			headerLine = line
			break
		}
	}
	if headerLine == "" {
		return false // orphan / malformed — preserve
	}

	// Branch (a): path-prefix on the heading line after "## " strip.
	headerBody := strings.ToLower(strings.TrimPrefix(headerLine, "## "))
	for _, prefix := range selfReferentialPathPrefixes {
		if strings.HasPrefix(headerBody, prefix) {
			return true
		}
	}

	// Branch (b): configurable category list. Parse category via mirror
	// regex; if section header doesn't match, no category to compare.
	if len(configurableTags) == 0 {
		return false
	}
	m := learningHeaderRegex.FindStringSubmatch(headerLine)
	if m == nil {
		return false
	}
	category := m[1]
	for _, tag := range configurableTags {
		if strings.EqualFold(category, tag) {
			return true
		}
	}
	return false
}

// ValidateLearnings performs JIT citation validation on LEARNINGS.md content.
// Entries with citations referencing non-existent files are classified as stale.
// Valid entries are returned in reverse order (recency-first, L3).
// Stale entries are returned separately for removal at distillation.
// Validation is os.Stat file existence check only — no line range validation (M9).
func ValidateLearnings(projectRoot, content string) (valid string, stale string) {
	if strings.TrimSpace(content) == "" {
		return "", ""
	}

	sections := splitSections(content)
	if len(sections) == 0 {
		return "", ""
	}

	var validSections []string
	var staleSections []string

	for _, sec := range sections {
		file := extractCitationFile(sec)
		if file == "" {
			// No citation found — treat as valid (no file to check)
			validSections = append(validSections, sec)
			continue
		}
		fullPath := filepath.Join(projectRoot, file)
		if _, err := os.Stat(fullPath); err != nil {
			staleSections = append(staleSections, sec)
		} else {
			validSections = append(validSections, sec)
		}
	}

	// Reverse order for recency-first injection (L3)
	for i, j := 0, len(validSections)-1; i < j; i, j = i+1, j-1 {
		validSections[i], validSections[j] = validSections[j], validSections[i]
	}

	validOut := joinSections(validSections)
	staleOut := joinSections(staleSections)

	return validOut, staleOut
}

// BuildKnowledgeReplacements reads knowledge files and returns Stage 2 replacement map.
// Returns:
//   - map with __LEARNINGS_CONTENT__ and __RALPH_KNOWLEDGE__ keys
//   - *string for --append-system-prompt content (nil if no ralph-critical.md)
//   - error on unexpected file read failures
//
// Missing files result in empty strings (no error).
//
// Story 32-3: __LEARNINGS_CONTENT__ is filtered through
// FilterSelfReferentialLearnings using cfg.LearningSelfReferentialTags. When
// more than MaxSelfReferentialDropsBeforeWarn entries are dropped, log.Warn
// is emitted (log may be nil — graceful skip).
func BuildKnowledgeReplacements(projectRoot string, cfg *config.Config, log Logger) (map[string]string, *string, error) {
	replacements := map[string]string{
		"__LEARNINGS_CONTENT__": "",
		"__RALPH_KNOWLEDGE__":   "",
	}

	// Read LEARNINGS.md → ValidateLearnings → FilterSelfReferentialLearnings → inject.
	learningsPath := filepath.Join(projectRoot, "LEARNINGS.md")
	learningsData, err := os.ReadFile(learningsPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, fmt.Errorf("read learnings: %w", err)
	}
	if err == nil {
		valid, _ := ValidateLearnings(projectRoot, string(learningsData))
		var configurableTags []string
		if cfg != nil {
			configurableTags = cfg.LearningSelfReferentialTags
		}
		filtered, dropped := FilterSelfReferentialLearnings(valid, configurableTags)
		if dropped > MaxSelfReferentialDropsBeforeWarn && log != nil {
			log.Warn("filtered self-referential learnings",
				"dropped_count", fmt.Sprintf("%d", dropped),
				"kept_section_count", fmt.Sprintf("%d", strings.Count(filtered, "\n## ")),
			)
		}
		replacements["__LEARNINGS_CONTENT__"] = filtered
	}

	// Read .ralph/rules/ralph-*.md files
	rulesDir := filepath.Join(projectRoot, ".ralph", "rules")
	pattern := filepath.Join(rulesDir, "ralph-*.md")
	matches, globErr := filepath.Glob(pattern)
	if globErr != nil {
		return nil, nil, fmt.Errorf("glob rules: %w", globErr)
	}

	var appendSystemPrompt *string
	var channelTwoContent []string

	for _, match := range matches {
		base := filepath.Base(match)
		// Exclude ralph-index.md
		if base == "ralph-index.md" {
			continue
		}

		data, readErr := os.ReadFile(match)
		if readErr != nil {
			return nil, nil, fmt.Errorf("read rule %s: %w", base, readErr)
		}
		content := string(data)

		if base == "ralph-critical.md" {
			// Channel 1: system prompt delivery
			appendSystemPrompt = &content
		} else {
			// Channel 2: user prompt delivery
			channelTwoContent = append(channelTwoContent, content)
		}
	}

	if len(channelTwoContent) > 0 {
		replacements["__RALPH_KNOWLEDGE__"] = strings.Join(channelTwoContent, "\n\n---\n\n")
	}

	return replacements, appendSystemPrompt, nil
}

// splitSections splits LEARNINGS.md content by "\n## " headers into sections.
// The first section (before any ## header) is preserved if non-empty.
func splitSections(content string) []string {
	parts := strings.Split(content, "\n## ")
	var sections []string
	for i, p := range parts {
		if i == 0 {
			// First part: content before first ## header (or starting with ##)
			trimmed := strings.TrimSpace(p)
			if trimmed != "" {
				sections = append(sections, trimmed)
			}
		} else {
			sections = append(sections, "## "+p)
		}
	}
	return sections
}

// joinSections joins sections back into a single string with single newline separator.
// Sections already carry their "## " prefix, so "\n" preserves original formatting.
func joinSections(sections []string) string {
	if len(sections) == 0 {
		return ""
	}
	return strings.Join(sections, "\n")
}

// extractCitationFile extracts file path from citation like [source, file.go:42].
func extractCitationFile(section string) string {
	// Find first line starting with "## "
	lines := strings.Split(section, "\n")
	for _, line := range lines {
		if !strings.HasPrefix(line, "## ") {
			continue
		}
		// Extract citation: text between last [ and ]
		lastOpen := strings.LastIndex(line, "[")
		lastClose := strings.LastIndex(line, "]")
		if lastOpen < 0 || lastClose <= lastOpen {
			return ""
		}
		citation := line[lastOpen+1 : lastClose]
		// Citation format: "source, file:line" — extract file part
		parts := strings.Split(citation, ",")
		if len(parts) < 2 {
			return ""
		}
		fileRef := strings.TrimSpace(parts[len(parts)-1])
		// Strip line number: "file.go:42" → "file.go"
		if colonIdx := strings.LastIndex(fileRef, ":"); colonIdx > 0 {
			fileRef = fileRef[:colonIdx]
		}
		return fileRef
	}
	return ""
}
