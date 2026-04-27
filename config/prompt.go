package config

import (
	"bytes"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"text/template"
)

// unreplacedPlaceholderRe matches __UPPER_CASE__ placeholder patterns left after assembly.
var unreplacedPlaceholderRe = regexp.MustCompile(`__[A-Z_]+__`)

// TemplateData holds structured data for Stage 1 (text/template) processing.
//
// Bool fields are used in Stage 1 as template conditionals:
//
//	{{if .SerenaEnabled}}...{{end}}
//
// String fields exist for type grouping and caller convenience.
// They MUST NOT be referenced via {{.FieldName}} in templates when content
// is user-controlled — user content may contain "{{" which would crash
// text/template. Instead, callers inject string content via Stage 2
// replacements map (e.g., {"__FORMAT_CONTRACT__": actualContent}).
//
// Note: disabled {{if}} blocks leave blank lines in output. Template authors
// should use {{- if .Field -}} trim markers to avoid unwanted whitespace.
type TemplateData struct {
	// Stage 1: bool conditionals for template structure
	SerenaEnabled     bool
	GatesEnabled      bool
	HasExistingTasks  bool // merge mode
	HasFindings       bool // execute findings mode
	HasLearnings      bool // true when validated LEARNINGS.md content is non-empty
	HasCompletedTasks bool // true when completed tasks text is non-empty
	HasVerifyOutput   bool // true when verify command output is non-empty (Story 24.4)
	HasFileTree       bool // true when project file tree is non-empty (Story 23.2)
	HasDirtyFiles     bool // true when dirty files list is non-empty (Story 24.2)
	HasRawError       bool // true when raw JSONL error text is available (Story 26.4)

	// Story 9.3: progressive review conditionals (FR72-FR76)
	IncrementalDiff  bool   // true for incremental review mode (cycle 3+)
	Cycle            int    // current review cycle number (1-based)
	MinSeverityLabel string // severity label for review instructions (e.g., "HIGH")
	MaxFindings      int    // findings budget for review instructions

	// Story D.1 (recursive decomposition): depth-specific prompt strategy + retry flags.
	Depth             int  // current parent task depth (0=root, 1..MaxDecomposeDepth=child)
	Strict            bool // true on invariant-violation retry — triggers STRICT block in decompose.md
	HasRecentFindings bool // true when RecentFindings replacement is non-empty
	HasArtifacts      bool // true when Artifacts replacement is non-empty

	// Story 31-2 (Epic 31): conditional sections in diagnostic.md for the rich
	// factual context Haiku receives on second+ recovery cycles.
	HasPreviousVerdict   bool // true when params.LastDiagnosticVerdict != "" (incl. <unknown> sentinel)
	HasEscalationHistory bool // true when params.EscalationHistory has entries
	HasRecentCommits     bool // true when params.RecentCommits has entries

	// Story 31-4 (Epic 31): gate for the "## Diagnostic Tier" section. Set when
	// the recovery loop has escalated to a stronger diagnostic model AND that
	// model differs from the previous one (the inequality guard prevents
	// rendering the section with identical model names when escalation is
	// configured shorter than the recovery budget — RunDiagnostic populates
	// this field, callers do not set it directly).
	IsEscalatedTier bool

	// Stage 2: string fields for caller convenience / type grouping.
	// Injected via replacements map, NOT via {{.FieldName}} in templates.
	TaskContent          string
	LearningsContent     string
	ClaudeMdContent      string
	FindingsContent      string
	StoryContent         string // injected via __STORY_CONTENT__ replacement, NOT template
	ExistingTasksContent string // injected via __EXISTING_TASKS__ replacement, NOT template
}

// AssemblePrompt builds a prompt string using a two-stage assembly process.
//
// Stage 1: text/template processes structural placeholders ({{.Variable}},
// {{if .BoolField}}) using the provided TemplateData. This is safe because
// TemplateData is code-controlled.
//
// Stage 2: strings.Replace injects user-controlled content safely. The template
// engine does NOT re-process Stage 2 output, so user content containing "{{" or
// other template syntax remains literal text.
//
// Replacements are applied in deterministic order (sorted by key) and are flat —
// replacement values MUST NOT contain other replacement placeholders.
//
// missingkey behavior: strict mode (template.Option("missingkey=error")).
// For struct data like TemplateData, unknown fields always cause an execute
// error regardless of this option (Go's struct field resolution). The option
// adds defense-in-depth for potential future use with map-typed data, where
// missing keys would silently output "<no value>" without it.
// This is part of the frozen interface contract.
func AssemblePrompt(tmplContent string, data TemplateData, replacements map[string]string) (string, error) {
	// Stage 1: text/template processing
	tmpl, err := template.New("prompt").Option("missingkey=error").Parse(tmplContent)
	if err != nil {
		return "", fmt.Errorf("config: assemble prompt: parse: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("config: assemble prompt: execute: %w", err)
	}

	// Stage 2: deterministic string replacements (sorted by key)
	result := buf.String()
	if len(replacements) > 0 {
		keys := make([]string, 0, len(replacements))
		for k := range replacements {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			result = strings.ReplaceAll(result, k, replacements[k])
		}
	}

	// Post-assembly validation: detect unreplaced __PLACEHOLDER__ patterns.
	if matches := unreplacedPlaceholderRe.FindAllString(result, -1); len(matches) > 0 {
		return "", fmt.Errorf("config: assemble prompt: unreplaced placeholders: %v", matches)
	}

	return result, nil
}
