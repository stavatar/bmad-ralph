package plan

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ValidationError describes a single structural issue in an epic plan.
// It is NOT an error interface — it is a data struct returned in a slice.
//
// Possible Field values:
//   - "yaml_parse"              — YAML frontmatter does not parse into EpicPlan
//   - "id_format"               — epic ID does not match ^[a-z0-9-]+$
//   - "id_unique"               — duplicate epic ID
//   - "dep_ref"                 — depends_on references a non-existent ID
//   - "dag_cycle"               — dependency graph contains a cycle
//   - "markdown_section"        — epic ID missing ## {id}: section in markdown body
//   - "epic_count"              — number of epics outside [1, 20] range
//   - "interface_consistency"   — interface contract mismatch between dependent epics (warning)
//   - "shared_files_overlap"    — same file modified by multiple epics in one wave (warning)
type ValidationError struct {
	Field   string // check identifier (see doc above)
	Message string // human-readable description
	Fix     string // actionable hint for regeneration
	Fatal   bool   // true = must regenerate; false = warning
}

// hasFatalErrors returns true if at least one ValidationError has Fatal=true.
func hasFatalErrors(errs []ValidationError) bool {
	for _, e := range errs {
		if e.Fatal {
			return true
		}
	}
	return false
}

// maxEpics is the upper bound for epic count validation.
const maxEpics = 20

// IsLegacyFormat returns true if content is a v1 legacy plan format (no YAML frontmatter
// with epics: array). V2/V3 plans have --- delimited YAML frontmatter containing
// an epics: field. Empty content is treated as legacy.
// Pure function: no I/O, no side effects.
func IsLegacyFormat(content []byte) bool {
	s := strings.TrimSpace(string(content))
	if s == "" {
		return true
	}
	// V2/V3 format: starts with --- YAML frontmatter containing "epics:" line.
	if !strings.HasPrefix(s, "---") {
		return true
	}
	// Find closing --- delimiter.
	rest := s[3:]
	endIdx := strings.Index(rest, "\n---")
	if endIdx < 0 {
		return true // no closing delimiter
	}
	yamlBlock := rest[:endIdx]
	// Check for epics: field in the YAML block.
	for _, line := range strings.Split(yamlBlock, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "epics:") {
			return false
		}
	}
	return true
}

// ValidateEpicPlan performs 9 deterministic structural checks on epic plan content.
// Returns a slice of ValidationError (empty means valid).
// Pure function: no I/O, no side effects.
func ValidateEpicPlan(content []byte) []ValidationError {
	var errs []ValidationError

	// Check 1: yaml_parse (also covers checks 2 & 3 via ParseEpicPlan).
	plan, dag, parseErr := ParseEpicPlan(content)
	if parseErr != nil {
		ve := mapParseError(parseErr)
		return []ValidationError{ve}
	}

	// Check 7: epic_count (1 <= len <= 20).
	if len(plan.Epics) == 0 {
		errs = append(errs, ValidationError{
			Field:   "epic_count",
			Message: "epic plan contains 0 epics",
			Fix:     "Add at least 1 epic to the plan",
			Fatal:   true,
		})
	} else if len(plan.Epics) > maxEpics {
		errs = append(errs, ValidationError{
			Field:   "epic_count",
			Message: fmt.Sprintf("epic plan contains %d epics (max %d)", len(plan.Epics), maxEpics),
			Fix:     fmt.Sprintf("Reduce to at most %d epics by merging related work", maxEpics),
			Fatal:   true,
		})
	}

	// Check 4: dep_ref — depends_on references existing IDs.
	nodeSet := make(map[string]bool, len(plan.Epics))
	for _, e := range plan.Epics {
		nodeSet[e.ID] = true
	}
	depRefFatal := false
	for _, e := range plan.Epics {
		for _, dep := range e.DependsOn {
			if !nodeSet[dep] {
				errs = append(errs, ValidationError{
					Field:   "dep_ref",
					Message: fmt.Sprintf("epic %q depends on unknown ID %q", e.ID, dep),
					Fix:     fmt.Sprintf("Fix depends_on: either add epic %q or remove the dependency", dep),
					Fatal:   true,
				})
				depRefFatal = true
			}
		}
	}

	// Check 5: dag_cycle — skip if dep_ref had fatal errors (DAG is invalid).
	var waves [][]string
	if !depRefFatal {
		var topoErr error
		waves, topoErr = TopoSort(dag)
		if topoErr != nil && errors.Is(topoErr, ErrCycleDetected) {
			errs = append(errs, ValidationError{
				Field:   "dag_cycle",
				Message: "dependency graph contains a cycle",
				Fix:     "Remove circular dependencies between epics",
				Fatal:   true,
			})
		}
	}

	// Check 6: markdown_section — each epic ID needs ## {id}: section in body.
	bodies := ExtractEpicBodies(string(content))
	for _, e := range plan.Epics {
		if _, ok := bodies[e.ID]; !ok {
			errs = append(errs, ValidationError{
				Field:   "markdown_section",
				Message: fmt.Sprintf("epic %q has no ## %s: section in markdown body", e.ID, e.ID),
				Fix:     fmt.Sprintf("Add a ## %s: section with implementation details", e.ID),
				Fatal:   true,
			})
		}
	}

	// Check 8: interface_consistency — placeholder (always passes in MVP).
	// Full implementation requires cross-epic text analysis (post-MVP).

	// Check 9: shared_files_overlap — files modified by multiple epics in same wave.
	if waves != nil {
		for _, wave := range waves {
			fileOwners := map[string][]string{} // file -> epicIDs
			for _, epicID := range wave {
				for _, e := range plan.Epics {
					if e.ID == epicID {
						for _, f := range e.SharedFiles {
							fileOwners[f] = append(fileOwners[f], epicID)
						}
					}
				}
			}
			for file, owners := range fileOwners {
				if len(owners) > 1 {
					errs = append(errs, ValidationError{
						Field:   "shared_files_overlap",
						Message: fmt.Sprintf("file %q modified by epics %v in same wave", file, owners),
						Fix:     "Add dependency between epics or move shared file changes to separate epic",
						Fatal:   false,
					})
				}
			}
		}
	}

	return errs
}

// mapParseError converts a ParseEpicPlan error to a ValidationError,
// mapping sentinel errors to specific Field values.
func mapParseError(err error) ValidationError {
	switch {
	case errors.Is(err, ErrInvalidEpicID):
		return ValidationError{
			Field:   "id_format",
			Message: err.Error(),
			Fix:     "Use only lowercase alphanumeric characters and hyphens in epic IDs",
			Fatal:   true,
		}
	case errors.Is(err, ErrDuplicateEpicID):
		return ValidationError{
			Field:   "id_unique",
			Message: err.Error(),
			Fix:     "Ensure each epic has a unique ID",
			Fatal:   true,
		}
	default:
		return ValidationError{
			Field:   "yaml_parse",
			Message: err.Error(),
			Fix:     "Fix YAML syntax in the epic plan frontmatter",
			Fatal:   true,
		}
	}
}

// taskOpenMarker is the inline constant for open task lines.
// plan/ does not import config/, so we define it here.
const taskOpenMarker = "- [ ]"

// fileRefPattern matches file references with extensions in task descriptions.
var fileRefPattern = regexp.MustCompile(`\S+\.\w{1,4}`)

// jaccardThreshold is the similarity threshold above which tasks are considered duplicates.
const jaccardThreshold = 0.8

// ValidateTasksPlan performs 6 deterministic structural checks on per-epic tasks content.
// inputFiles lists the valid source file names for source_valid checks.
// Returns a slice of ValidationError (empty means valid).
// Pure function: no I/O, no side effects.
func ValidateTasksPlan(content []byte, inputFiles []string) []ValidationError {
	var errs []ValidationError
	text := string(content)
	lines := strings.Split(text, "\n")

	// Check 1: task_parse — at least one open task line.
	taskIndices := findTaskIndices(lines)
	if len(taskIndices) == 0 {
		return []ValidationError{{
			Field:   "task_parse",
			Message: "no open tasks found (expected '- [ ]' lines)",
			Fix:     "Ensure each task starts with '- [ ]' followed by description",
			Fatal:   true,
		}}
	}

	// Parse task descriptions and source fields.
	type parsedTask struct {
		desc      string
		lineIdx   int
		sourceRef string // raw source: value, empty if missing
		isSetup   bool
	}
	tasks := make([]parsedTask, 0, len(taskIndices))
	for i, idx := range taskIndices {
		desc := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[idx]), taskOpenMarker))
		nextIdx := len(lines)
		if i+1 < len(taskIndices) {
			nextIdx = taskIndices[i+1]
		}
		sourceRef := ""
		for j := idx + 1; j < nextIdx; j++ {
			trimmed := strings.TrimSpace(lines[j])
			if strings.HasPrefix(trimmed, "source:") {
				sourceRef = strings.TrimSpace(strings.TrimPrefix(trimmed, "source:"))
				break
			}
		}
		tasks = append(tasks, parsedTask{
			desc:      desc,
			lineIdx:   idx,
			sourceRef: sourceRef,
			isSetup:   strings.Contains(desc, "[SETUP]"),
		})
	}

	// Build inputFiles lookup (case-insensitive).
	inputSet := make(map[string]bool, len(inputFiles))
	for _, f := range inputFiles {
		inputSet[strings.ToLower(f)] = true
	}

	// Check 2: source_ref — every task must have a source: field.
	for _, task := range tasks {
		if task.sourceRef == "" {
			errs = append(errs, ValidationError{
				Field:   "source_ref",
				Message: fmt.Sprintf("task at line %d has no source: field: %q", task.lineIdx+1, task.desc),
				Fix:     "Add a 'source: filename.md#section' line after each task",
				Fatal:   true,
			})
		}
	}

	// Check 3: source_valid — source file must be in inputFiles.
	for _, task := range tasks {
		if task.sourceRef == "" {
			continue
		}
		filename := task.sourceRef
		if idx := strings.Index(filename, "#"); idx >= 0 {
			filename = filename[:idx]
		}
		if !inputSet[strings.ToLower(filename)] {
			errs = append(errs, ValidationError{
				Field:   "source_valid",
				Message: fmt.Sprintf("task at line %d references unknown file %q", task.lineIdx+1, filename),
				Fix:     fmt.Sprintf("Use one of the input files: %v", inputFiles),
				Fatal:   true,
			})
		}
	}

	// Check 4: file_limit — task mentions <= 3 files.
	for _, task := range tasks {
		matches := fileRefPattern.FindAllString(task.desc, -1)
		if len(matches) > 3 {
			errs = append(errs, ValidationError{
				Field:   "file_limit",
				Message: fmt.Sprintf("task at line %d references %d files (max 3): %q", task.lineIdx+1, len(matches), task.desc),
				Fix:     "Split task into smaller tasks touching <= 3 files each",
				Fatal:   false,
			})
		}
	}

	// Check 5: setup_order — [SETUP] tasks must precede non-SETUP tasks.
	lastSetup := -1
	firstNonSetup := -1
	for i, task := range tasks {
		if task.isSetup {
			lastSetup = i
		} else if firstNonSetup == -1 {
			firstNonSetup = i
		}
	}
	if lastSetup >= 0 && firstNonSetup >= 0 && lastSetup > firstNonSetup {
		errs = append(errs, ValidationError{
			Field:   "setup_order",
			Message: "SETUP tasks must appear before non-SETUP tasks",
			Fix:     "Move all [SETUP] tasks to the beginning of the task list",
			Fatal:   false,
		})
	}

	// Check 6: duplicate_task — Jaccard similarity > 0.8 between task descriptions.
	for i := 0; i < len(tasks); i++ {
		for j := i + 1; j < len(tasks); j++ {
			sim := jaccardSimilarity(tasks[i].desc, tasks[j].desc)
			if sim > jaccardThreshold {
				errs = append(errs, ValidationError{
					Field:   "duplicate_task",
					Message: fmt.Sprintf("tasks at lines %d and %d are too similar (%.2f): %q / %q", tasks[i].lineIdx+1, tasks[j].lineIdx+1, sim, tasks[i].desc, tasks[j].desc),
					Fix:     "Merge duplicate tasks or differentiate their descriptions",
					Fatal:   false,
				})
			}
		}
	}

	return errs
}

// findTaskIndices returns line indices where lines start with an open task marker.
// Uses HasPrefix (not Contains) to avoid false positives from markers embedded
// in task description text (e.g. "avoid this - [ ] pattern").
func findTaskIndices(lines []string) []int {
	var indices []int
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), taskOpenMarker) {
			indices = append(indices, i)
		}
	}
	return indices
}

// jaccardSimilarity computes Jaccard index between two strings,
// tokenized by whitespace with case normalization.
func jaccardSimilarity(a, b string) float64 {
	setA := tokenize(a)
	setB := tokenize(b)
	intersection := 0
	for token := range setA {
		if setB[token] {
			intersection++
		}
	}
	union := len(setA) + len(setB) - intersection
	if union == 0 {
		return 0.0
	}
	return float64(intersection) / float64(union)
}

// tokenize splits a string into a set of lowercase whitespace-delimited tokens.
func tokenize(s string) map[string]bool {
	tokens := make(map[string]bool)
	for _, word := range strings.Fields(strings.ToLower(s)) {
		tokens[word] = true
	}
	return tokens
}
