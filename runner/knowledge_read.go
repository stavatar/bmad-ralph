package runner

import (
	"fmt"

	"github.com/bmad-ralph/bmad-ralph/knowledge"
)

// ValidateLearnings performs JIT citation validation on LEARNINGS.md content.
// Delegates to knowledge.ValidateLearnings.
func ValidateLearnings(projectRoot, content string) (valid string, stale string) {
	return knowledge.ValidateLearnings(projectRoot, content)
}

// buildKnowledgeReplacements reads knowledge files and returns Stage 2 replacement map.
// Delegates to knowledge.BuildKnowledgeReplacements, re-wrapping errors with
// "runner: build knowledge:" prefix for backward compatibility.
func buildKnowledgeReplacements(projectRoot string) (map[string]string, *string, error) {
	replacements, appendSys, err := knowledge.BuildKnowledgeReplacements(projectRoot)
	if err != nil {
		return nil, nil, fmt.Errorf("runner: build knowledge: %w", err)
	}
	return replacements, appendSys, nil
}
