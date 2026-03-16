package plan

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// ErrInvalidEpicID is returned when an epic ID does not match the required format.
var ErrInvalidEpicID = errors.New("invalid epic id format")

// ErrDuplicateEpicID is returned when two epics share the same ID.
var ErrDuplicateEpicID = errors.New("duplicate epic id")

// epicIDPattern validates epic IDs: lowercase alphanumeric and hyphens only.
var epicIDPattern = regexp.MustCompile(`^[a-z0-9-]+$`)

// EpicPlan represents the parsed YAML structure of an epic plan document.
type EpicPlan struct {
	Epics []EpicEntry `yaml:"epics"`
}

// EpicEntry represents a single epic within the plan.
type EpicEntry struct {
	ID          string   `yaml:"id"`
	Title       string   `yaml:"title"`
	DependsOn   []string `yaml:"depends_on"`
	SharedFiles []string `yaml:"shared_files"`
}

// ParseEpicPlan parses YAML content into an EpicPlan and builds a DAG from
// the epic dependency information. It validates epic ID format and uniqueness.
func ParseEpicPlan(content []byte) (*EpicPlan, DAG, error) {
	// Strip markdown code fences (```yaml ... ```) that Claude sometimes wraps around output.
	content = stripCodeFence(content)

	// yaml.v3 #395 guard: probe with map[string]any first.
	var probe map[string]any
	if err := yaml.Unmarshal(content, &probe); err != nil {
		return nil, DAG{}, fmt.Errorf("plan: parse: %w", err)
	}

	var plan EpicPlan
	if err := yaml.Unmarshal(content, &plan); err != nil {
		return nil, DAG{}, fmt.Errorf("plan: parse: %w", err)
	}

	// Validate epic IDs and check for duplicates.
	seen := make(map[string]bool, len(plan.Epics))
	for _, e := range plan.Epics {
		if !epicIDPattern.MatchString(e.ID) {
			return nil, DAG{}, fmt.Errorf("plan: parse: %q: %w", e.ID, ErrInvalidEpicID)
		}
		if seen[e.ID] {
			return nil, DAG{}, fmt.Errorf("plan: parse: %q: %w", e.ID, ErrDuplicateEpicID)
		}
		seen[e.ID] = true
	}

	// Build DAG from parsed epics.
	dag := DAG{
		Nodes:     make([]string, 0, len(plan.Epics)),
		DependsOn: make(map[string][]string),
	}
	for _, e := range plan.Epics {
		dag.Nodes = append(dag.Nodes, e.ID)
		if len(e.DependsOn) > 0 {
			dag.DependsOn[e.ID] = e.DependsOn
		}
	}

	return &plan, dag, nil
}

// ExtractEpicBodies extracts per-epic markdown sections from the epic plan content.
// The content is expected to have YAML front matter followed by ## {id}: {title} sections.
// Returns a map from epic ID to the full markdown body (including the ## header).
func ExtractEpicBodies(content string) map[string]string {
	bodies := make(map[string]string)

	// Find the end of YAML front matter (skip --- ... ---).
	rest := content
	if strings.HasPrefix(strings.TrimSpace(rest), "---") {
		trimmed := strings.TrimSpace(rest)
		after := trimmed[3:] // skip opening ---
		endIdx := strings.Index(after, "\n---")
		if endIdx >= 0 {
			rest = after[endIdx+4:] // skip closing ---
		}
	}

	// Split by ## headers.
	sections := strings.Split(rest, "\n## ")
	for _, section := range sections {
		section = strings.TrimSpace(section)
		if section == "" {
			continue
		}

		// Extract epic ID from header line: "{id}: {title}"
		firstLine := section
		if nlIdx := strings.Index(section, "\n"); nlIdx >= 0 {
			firstLine = section[:nlIdx]
		}
		// Handle case where section starts with "## " (first section after split).
		firstLine = strings.TrimPrefix(firstLine, "## ")

		colonIdx := strings.Index(firstLine, ":")
		if colonIdx < 0 {
			continue
		}
		epicID := strings.TrimSpace(firstLine[:colonIdx])
		if !epicIDPattern.MatchString(epicID) {
			continue
		}

		bodies[epicID] = "## " + section
	}

	return bodies
}

// stripCodeFence extracts YAML content from Claude's output, handling:
// 1. Markdown code fences (```yaml ... ```)
// 2. YAML front matter (--- ... ---) with markdown body after it
// 3. Raw YAML without any wrappers
func stripCodeFence(content []byte) []byte {
	// Remove ```yaml or ``` lines first.
	lines := bytes.Split(content, []byte("\n"))
	var cleaned [][]byte
	for _, line := range lines {
		trimmed := bytes.TrimSpace(line)
		if bytes.HasPrefix(trimmed, []byte("```")) {
			continue
		}
		cleaned = append(cleaned, line)
	}
	result := bytes.TrimSpace(bytes.Join(cleaned, []byte("\n")))

	// If content has YAML front matter (--- ... ---), extract only the YAML part.
	if bytes.HasPrefix(result, []byte("---")) {
		after := result[3:] // skip opening ---
		endIdx := bytes.Index(after, []byte("\n---"))
		if endIdx >= 0 {
			return bytes.TrimSpace(after[:endIdx])
		}
		// No closing --- found, strip the opening and use everything.
		return bytes.TrimSpace(after)
	}

	return result
}
