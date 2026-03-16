package plan

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"
)

// GenerateEpicPlanPatchPrompt assembles the epic-plan patch prompt.
// Stage 1: text/template renders structure (StackHints conditional).
// Stage 2: strings.Replace injects issues and content.
func GenerateEpicPlanPatchPrompt(issues, originalPlan, stack string) (string, error) {
	data := struct{ StackHints *StackHints }{
		StackHints: LookupStackHints(stack),
	}

	tmpl, err := template.New("patch-epic-plan").Option("missingkey=error").Parse(patchEpicPlanPrompt)
	if err != nil {
		return "", fmt.Errorf("plan: patch epic-plan prompt: parse: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("plan: patch epic-plan prompt: execute: %w", err)
	}

	result := buf.String()
	result = strings.ReplaceAll(result, "__CONTENT__", originalPlan)
	result = strings.ReplaceAll(result, "__ISSUES__", issues)

	if matches := unreplacedPlaceholderRe.FindAllString(result, -1); len(matches) > 0 {
		return "", fmt.Errorf("plan: patch epic-plan prompt: unreplaced placeholders: %v", matches)
	}

	return result, nil
}

// GenerateTasksPatchPrompt assembles the tasks patch prompt.
// Stage 1: text/template renders structure (StackHints conditional).
// Stage 2: strings.Replace injects issues, content, and epicID.
func GenerateTasksPatchPrompt(issues, originalTasks, epicID, stack string) (string, error) {
	data := struct{ StackHints *StackHints }{
		StackHints: LookupStackHints(stack),
	}

	tmpl, err := template.New("patch-tasks").Option("missingkey=error").Parse(patchTasksPrompt)
	if err != nil {
		return "", fmt.Errorf("plan: patch tasks prompt: parse: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("plan: patch tasks prompt: execute: %w", err)
	}

	result := buf.String()
	result = strings.ReplaceAll(result, "__CONTENT__", originalTasks)
	result = strings.ReplaceAll(result, "__ISSUES__", issues)
	result = strings.ReplaceAll(result, "__EPIC_ID__", epicID)

	if matches := unreplacedPlaceholderRe.FindAllString(result, -1); len(matches) > 0 {
		return "", fmt.Errorf("plan: patch tasks prompt: unreplaced placeholders: %v", matches)
	}

	return result, nil
}
