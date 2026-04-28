package runner

import (
	"fmt"

	"github.com/bmad-ralph/bmad-ralph/config"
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
//
// Story 32-3: cfg + log are passed through so knowledge.BuildKnowledgeReplacements
// can apply FilterSelfReferentialLearnings to __LEARNINGS_CONTENT__ and emit a
// WARN when MaxSelfReferentialDropsBeforeWarn is exceeded. log may be nil
// (graceful skip); cfg may be nil (filter inactive — legacy behavior).
func buildKnowledgeReplacements(projectRoot string, cfg *config.Config, log *RunLogger) (map[string]string, *string, error) {
	// Pass log explicitly as the knowledge.Logger interface; explicit nil
	// when caller passed nil so the interface value isn't a non-nil
	// interface holding a nil concrete pointer (which would NOT be == nil
	// inside knowledge package).
	var klog knowledge.Logger
	if log != nil {
		klog = log
	}
	replacements, appendSys, err := knowledge.BuildKnowledgeReplacements(projectRoot, cfg, klog)
	if err != nil {
		return nil, nil, fmt.Errorf("runner: build knowledge: %w", err)
	}
	return replacements, appendSys, nil
}
