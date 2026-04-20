package plan

import (
	"bytes"
	_ "embed"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"text/template"
)

//go:embed prompts/plan.md
var planPrompt string

//go:embed prompts/review.md
var reviewPrompt string

//go:embed prompts/epic-plan.md
var epicPlanPrompt string

//go:embed prompts/epic-tasks.md
var epicTasksPrompt string

//go:embed prompts/epic-review.md
var epicReviewPrompt string

//go:embed prompts/patch-epic-plan.md
var patchEpicPlanPrompt string

//go:embed prompts/patch-tasks.md
var patchTasksPrompt string

//go:embed prompts/replan.md
var replanPrompt string

// PlanPrompt returns the embedded plan prompt template for testing.
func PlanPrompt() string { return planPrompt }

// ReviewPrompt returns the embedded review prompt template for testing.
func ReviewPrompt() string { return reviewPrompt }

// EpicPlanPrompt returns the embedded epic plan prompt template for testing.
func EpicPlanPrompt() string { return epicPlanPrompt }

// EpicTasksPrompt returns the embedded epic tasks prompt template for testing.
func EpicTasksPrompt() string { return epicTasksPrompt }

// EpicReviewPrompt returns the embedded epic review prompt template for testing.
func EpicReviewPrompt() string { return epicReviewPrompt }

// PatchEpicPlanPrompt returns the embedded patch epic plan prompt template for testing.
func PatchEpicPlanPrompt() string { return patchEpicPlanPrompt }

// PatchTasksPrompt returns the embedded patch tasks prompt template for testing.
func PatchTasksPrompt() string { return patchTasksPrompt }

// ReplanPrompt returns the embedded tail replan prompt template.
func ReplanPrompt() string { return replanPrompt }

// unreplacedPlaceholderRe matches __UPPER_CASE__ placeholder patterns left after assembly.
var unreplacedPlaceholderRe = regexp.MustCompile(`__[A-Z_0-9]+__`)

// templateData holds Stage 1 data for plan prompt template rendering.
type templateData struct {
	Inputs          []PlanInput
	OutputPath      string
	Merge           bool
	Replan          bool
	CompletedTasks  string
	MultiFile       bool
	EpicPlans       []epicPlanEntry
	StackHints      *StackHints
	IncludeExamples bool
}

// epicPlanEntry represents a single epic's plan for multi-file review.
type epicPlanEntry struct {
	EpicID string
}

// epicTasksData holds Stage 1 data for per-epic task prompt rendering.
type epicTasksData struct {
	EpicTitle   string
	SharedFiles []string
	StackHints  *StackHints
}

// GeneratePrompt assembles the plan prompt from inputs and options.
// Stage 1: text/template renders structure (typed headers, merge conditional, examples).
// Stage 2: strings.Replace injects user content safely via __CONTENT_N__ placeholders.
// When includeExamples is false, the Examples section is omitted from the rendered prompt.
func GeneratePrompt(inputs []PlanInput, outputPath string, merge bool, existing string, completedTasks string, stack string, includeExamples bool) (string, error) {
	data := templateData{
		Inputs:          inputs,
		OutputPath:      outputPath,
		Merge:           merge,
		Replan:          completedTasks != "",
		CompletedTasks:  completedTasks,
		StackHints:      LookupStackHints(stack),
		IncludeExamples: includeExamples,
	}

	// Build Stage 2 replacements: __CONTENT_N__ for each input (skip when AbsPath is set — Claude reads file itself).
	replacements := make(map[string]string, len(inputs)+2)
	for i, inp := range inputs {
		if inp.AbsPath == "" {
			key := fmt.Sprintf("__CONTENT_%d__", i)
			replacements[key] = string(inp.Content)
		}
	}
	if merge {
		replacements["__EXISTING__"] = existing
	}
	if completedTasks != "" {
		replacements["__COMPLETED_TASKS__"] = completedTasks
	}

	// Stage 1: text/template processing
	tmpl, err := template.New("plan").Option("missingkey=error").Parse(planPrompt)
	if err != nil {
		return "", fmt.Errorf("plan: generate prompt: parse: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("plan: generate prompt: execute: %w", err)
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
		return "", fmt.Errorf("plan: generate prompt: unreplaced placeholders: %v", matches)
	}

	return result, nil
}

// GenerateEpicReviewPrompt assembles the Phase 1 epic plan review prompt.
// Stage 1: text/template renders structure (input document headers).
// Stage 2: strings.Replace injects content (__CONTENT_N__) and epic plan (__EPIC_PLAN_CONTENT__).
func GenerateEpicReviewPrompt(inputs []PlanInput, epicPlanContent string, stack string) (string, error) {
	data := templateData{
		Inputs:     inputs,
		StackHints: LookupStackHints(stack),
	}

	replacements := make(map[string]string, len(inputs)+1)
	for i, inp := range inputs {
		if inp.AbsPath == "" {
			key := fmt.Sprintf("__CONTENT_%d__", i)
			replacements[key] = string(inp.Content)
		}
	}
	replacements["__EPIC_PLAN_CONTENT__"] = epicPlanContent

	tmpl, err := template.New("epic-review").Option("missingkey=error").Parse(epicReviewPrompt)
	if err != nil {
		return "", fmt.Errorf("plan: epic review prompt: parse: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("plan: epic review prompt: execute: %w", err)
	}

	result := buf.String()
	keys := make([]string, 0, len(replacements))
	for k := range replacements {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		result = strings.ReplaceAll(result, k, replacements[k])
	}

	if matches := unreplacedPlaceholderRe.FindAllString(result, -1); len(matches) > 0 {
		return "", fmt.Errorf("plan: epic review prompt: unreplaced placeholders: %v", matches)
	}

	return result, nil
}

// GenerateReviewPrompt assembles the review prompt from inputs and the generated plan.
// Stage 1: text/template renders structure (input document headers).
// Stage 2: strings.Replace injects content (__CONTENT_N__) and plan (__PLAN__).
func GenerateReviewPrompt(inputs []PlanInput, generatedPlan string, stack string) (string, error) {
	data := templateData{
		Inputs:     inputs,
		StackHints: LookupStackHints(stack),
	}

	// Build Stage 2 replacements (skip content for inputs with AbsPath — Claude reads files itself).
	replacements := make(map[string]string, len(inputs)+1)
	for i, inp := range inputs {
		if inp.AbsPath == "" {
			key := fmt.Sprintf("__CONTENT_%d__", i)
			replacements[key] = string(inp.Content)
		}
	}
	replacements["__PLAN__"] = generatedPlan

	// Stage 1: text/template processing
	tmpl, err := template.New("review").Option("missingkey=error").Parse(reviewPrompt)
	if err != nil {
		return "", fmt.Errorf("plan: review prompt: parse: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("plan: review prompt: execute: %w", err)
	}

	// Stage 2: deterministic string replacements (sorted by key)
	result := buf.String()
	keys := make([]string, 0, len(replacements))
	for k := range replacements {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		result = strings.ReplaceAll(result, k, replacements[k])
	}

	// Post-assembly validation
	if matches := unreplacedPlaceholderRe.FindAllString(result, -1); len(matches) > 0 {
		return "", fmt.Errorf("plan: review prompt: unreplaced placeholders: %v", matches)
	}

	return result, nil
}

// GenerateEpicPlanPrompt assembles the Phase 1 epic plan prompt from inputs.
// Stage 1: text/template renders structure (input document headers).
// Stage 2: strings.Replace injects user content via __CONTENT_N__ placeholders.
func GenerateEpicPlanPrompt(inputs []PlanInput, stack string) (string, error) {
	data := templateData{
		Inputs:     inputs,
		StackHints: LookupStackHints(stack),
	}

	replacements := make(map[string]string, len(inputs))
	for i, inp := range inputs {
		if inp.AbsPath == "" {
			key := fmt.Sprintf("__CONTENT_%d__", i)
			replacements[key] = string(inp.Content)
		}
	}

	tmpl, err := template.New("epic-plan").Parse(epicPlanPrompt)
	if err != nil {
		return "", fmt.Errorf("plan: epic plan prompt: parse: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("plan: epic plan prompt: execute: %w", err)
	}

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

	if matches := unreplacedPlaceholderRe.FindAllString(result, -1); len(matches) > 0 {
		return "", fmt.Errorf("plan: epic plan prompt: unreplaced placeholders: %v", matches)
	}

	return result, nil
}

// GenerateEpicTasksPrompt assembles the Phase 2 per-epic task prompt.
// Stage 1: text/template renders structure (epic title, shared files).
// Stage 2: strings.Replace injects epic body, deps context, and knowledge.
// knowledgeSummary is injected via strings.Replace (not template) to guard against
// template injection from user-generated content in LEARNINGS.md.
func GenerateEpicTasksPrompt(epicTitle, epicBody, depsContext string, sharedFiles []string, stack, knowledgeSummary string) (string, error) {
	data := epicTasksData{
		EpicTitle:   epicTitle,
		SharedFiles: sharedFiles,
		StackHints:  LookupStackHints(stack),
	}

	replacements := map[string]string{
		"__EPIC_BODY__":    epicBody,
		"__DEPS_CONTEXT__": depsContext,
	}
	if knowledgeSummary != "" {
		replacements["__KNOWLEDGE__"] = "\n### Knowledge Context (lessons from previous waves)\n\n" + knowledgeSummary
	} else {
		replacements["__KNOWLEDGE__"] = ""
	}

	tmpl, err := template.New("epic-tasks").Parse(epicTasksPrompt)
	if err != nil {
		return "", fmt.Errorf("plan: epic tasks prompt: parse: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("plan: epic tasks prompt: execute: %w", err)
	}

	result := buf.String()
	keys := make([]string, 0, len(replacements))
	for k := range replacements {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		result = strings.ReplaceAll(result, k, replacements[k])
	}

	if matches := unreplacedPlaceholderRe.FindAllString(result, -1); len(matches) > 0 {
		return "", fmt.Errorf("plan: epic tasks prompt: unreplaced placeholders: %v", matches)
	}

	return result, nil
}

// GenerateMultiFileReviewPrompt assembles a review prompt for multi-file (per-epic) plans.
// Stage 1: text/template renders structure with MultiFile=true and epic plan entries.
// Stage 2: strings.Replace injects content and per-epic plans.
func GenerateMultiFileReviewPrompt(inputs []PlanInput, epicPlans map[string]string, stack string) (string, error) {
	entries := make([]epicPlanEntry, 0, len(epicPlans))
	epicIDs := make([]string, 0, len(epicPlans))
	for id := range epicPlans {
		epicIDs = append(epicIDs, id)
	}
	sort.Strings(epicIDs)
	for _, id := range epicIDs {
		entries = append(entries, epicPlanEntry{EpicID: id})
	}

	data := templateData{
		Inputs:     inputs,
		MultiFile:  true,
		EpicPlans:  entries,
		StackHints: LookupStackHints(stack),
	}

	replacements := make(map[string]string, len(inputs)+len(epicPlans))
	for i, inp := range inputs {
		if inp.AbsPath == "" {
			key := fmt.Sprintf("__CONTENT_%d__", i)
			replacements[key] = string(inp.Content)
		}
	}
	for i, id := range epicIDs {
		key := fmt.Sprintf("__EPIC_PLAN_%d__", i)
		replacements[key] = epicPlans[id]
	}

	tmpl, err := template.New("review").Parse(reviewPrompt)
	if err != nil {
		return "", fmt.Errorf("plan: review prompt: parse: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("plan: review prompt: execute: %w", err)
	}

	result := buf.String()
	keys := make([]string, 0, len(replacements))
	for k := range replacements {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		result = strings.ReplaceAll(result, k, replacements[k])
	}

	if matches := unreplacedPlaceholderRe.FindAllString(result, -1); len(matches) > 0 {
		return "", fmt.Errorf("plan: review prompt: unreplaced placeholders: %v", matches)
	}

	return result, nil
}
