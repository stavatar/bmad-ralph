package runner

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/bmad-ralph/bmad-ralph/config"
	"github.com/bmad-ralph/bmad-ralph/session"
)

//go:embed prompts/decompose.md
var decomposeTemplate string

// Subtask is one child task produced by DecomposeTask.
// Text is a single-line task description (no newlines).
// AC is the list of acceptance criteria strings for the subtask.
type Subtask struct {
	Text string
	AC   []string
}

// DecomposeParams holds parameters for DecomposeTask.
// Depth is the depth of the PARENT task (0=root, ≥1=already a subtask).
// Subtasks produced by DecomposeTask inherit Depth+1.
type DecomposeParams struct {
	ParentTaskText string
	ParentAC       []string
	RecentFindings []ReviewFinding
	Artifacts      []string
	Depth          int
	VerifyOutput   string
	Learnings      string
	FileTree       string
}

// ErrInvariantViolation is returned when decomposition invariants (branching, AC length,
// single-line text) are violated. Use errors.Is for detection.
var ErrInvariantViolation = errors.New("decomposition invariants violated")

// ErrDepthExceeded is returned when DecomposeParams.Depth > cfg.MaxDecomposeDepth —
// caller must fall back to smoke test (or halt) instead of calling DecomposeTask again.
// Use errors.Is for detection.
var ErrDepthExceeded = errors.New("decomposition depth exceeded")

// subtaskHeaderRE matches "### Subtask N" headers in the model response.
var subtaskHeaderRE = regexp.MustCompile(`(?i)^###\s*Subtask\s+\d+\s*$`)

// DecomposeTask splits a stuck parent task into 2..cfg.DecomposeBranchFactor atomic subtasks.
//
// Uses cfg.DiagnosticModel (Haiku) via session.Execute. The prompt (decompose.md) selects
// a depth-specific strategy section (by files / by feature-slots / atomically) based on
// params.Depth.
//
// On the first pass, if the returned subtasks violate invariants (see ValidateDecomposition),
// DecomposeTask retries once with TemplateData.Strict=true — this injects a STRICT RETRY
// directive into the prompt instructing the model to produce fewer/shorter subtasks.
//
// Returns ErrDepthExceeded (wrapped) immediately without calling Claude when
// params.Depth > cfg.MaxDecomposeDepth — this signals the caller to fall back to
// smoke testing rather than recursing further.
//
// Errors returned:
//   - ErrDepthExceeded (wrapped): depth limit exceeded (no Haiku call).
//   - ErrInvariantViolation (wrapped): both initial and retry attempts violated invariants.
//   - Other wrapped errors: prompt assembly, session execution, or response parse failure.
func DecomposeTask(ctx context.Context, cfg *config.Config, params DecomposeParams) ([]Subtask, error) {
	if params.Depth > cfg.MaxDecomposeDepth {
		return nil, fmt.Errorf("runner: decompose task: depth=%d max=%d: %w", params.Depth, cfg.MaxDecomposeDepth, ErrDepthExceeded)
	}

	subs, err := decomposeOnce(ctx, cfg, params, false)
	if err != nil {
		return nil, err
	}
	if vErr := ValidateDecomposition(cfg, params, subs); vErr == nil {
		return subs, nil
	}

	// First attempt violated invariants — retry once with strict directive.
	subs, err = decomposeOnce(ctx, cfg, params, true)
	if err != nil {
		return nil, err
	}
	if vErr := ValidateDecomposition(cfg, params, subs); vErr != nil {
		return nil, fmt.Errorf("runner: decompose task: invariants violated after strict retry: %w", vErr)
	}
	return subs, nil
}

// decomposeOnce runs one Haiku round: assemble prompt (strict or normal), call session.Execute,
// parse the response into Subtasks. Returns raw (unvalidated) subtasks.
func decomposeOnce(ctx context.Context, cfg *config.Config, params DecomposeParams, strict bool) ([]Subtask, error) {
	td := config.TemplateData{
		HasVerifyOutput:   params.VerifyOutput != "",
		HasLearnings:      params.Learnings != "",
		HasFileTree:       params.FileTree != "",
		HasRecentFindings: len(params.RecentFindings) > 0,
		HasArtifacts:      len(params.Artifacts) > 0,
		Depth:             params.Depth,
		Strict:            strict,
	}

	replacements := map[string]string{
		"__TASK_TEXT__": params.ParentTaskText,
	}
	if td.HasVerifyOutput {
		replacements["__VERIFY_OUTPUT__"] = params.VerifyOutput
	}
	if td.HasFileTree {
		replacements["__FILE_TREE__"] = params.FileTree
	}
	if td.HasLearnings {
		replacements["__LEARNINGS__"] = params.Learnings
	}
	if td.HasRecentFindings {
		replacements["__RECENT_FINDINGS__"] = formatFindings(params.RecentFindings)
	}
	if td.HasArtifacts {
		replacements["__ARTIFACTS__"] = strings.Join(params.Artifacts, "\n")
	}

	prompt, promptErr := config.AssemblePrompt(decomposeTemplate, td, replacements)
	if promptErr != nil {
		return nil, fmt.Errorf("runner: decompose task: assemble prompt: %w", promptErr)
	}

	opts := session.Options{
		Command:                    cfg.ClaudeCommand,
		Dir:                        cfg.ProjectRoot,
		Prompt:                     prompt,
		MaxTurns:                   3,
		Model:                      cfg.DiagnosticModel,
		OutputJSON:                 true,
		DangerouslySkipPermissions: true,
		AllowedTools:               "Read Glob Grep",
	}

	raw, execErr := session.Execute(ctx, opts)
	if execErr != nil {
		return nil, fmt.Errorf("runner: decompose task: %w", execErr)
	}

	result, parseErr := session.ParseResult(raw, 0)
	if parseErr != nil {
		return nil, fmt.Errorf("runner: decompose task: parse result: %w", parseErr)
	}

	subs, err := parseSubtasks(result.Output)
	if err != nil {
		return nil, fmt.Errorf("runner: decompose task: %w", err)
	}
	return subs, nil
}

// formatFindings renders ReviewFinding slice as a bullet list for the prompt.
// Used when DecomposeParams.RecentFindings is non-empty.
func formatFindings(findings []ReviewFinding) string {
	var sb strings.Builder
	for _, f := range findings {
		sb.WriteString("- [")
		sb.WriteString(f.Severity)
		sb.WriteString("] ")
		sb.WriteString(f.Description)
		if f.File != "" {
			sb.WriteString(" (")
			sb.WriteString(f.File)
			if f.Line > 0 {
				fmt.Fprintf(&sb, ":%d", f.Line)
			}
			sb.WriteString(")")
		}
		sb.WriteString("\n")
	}
	return strings.TrimRight(sb.String(), "\n")
}

// parseSubtasks extracts Subtask blocks from the model response.
//
// Expected response format (see decompose.md Output Format section):
//
//	### Subtask 1
//	Text: <single-line task>
//	AC:
//	- <criterion>
//	- <criterion>
//
//	### Subtask 2
//	...
//
// Parsing is line-oriented and tolerant of blank lines between fields.
// Returns error when no subtask blocks are found.
func parseSubtasks(raw string) ([]Subtask, error) {
	lines := strings.Split(raw, "\n")
	var subs []Subtask
	var cur *Subtask
	inAC := false

	flush := func() {
		if cur != nil {
			subs = append(subs, *cur)
		}
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if subtaskHeaderRE.MatchString(trimmed) {
			flush()
			cur = &Subtask{}
			inAC = false
			continue
		}
		if cur == nil {
			continue
		}
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "text:") {
			cur.Text = strings.TrimSpace(trimmed[len("text:"):])
			inAC = false
			continue
		}
		if lower == "ac:" {
			inAC = true
			continue
		}
		if inAC && strings.HasPrefix(trimmed, "-") {
			item := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
			if item != "" {
				cur.AC = append(cur.AC, item)
			}
		}
	}
	flush()

	if len(subs) == 0 {
		return nil, fmt.Errorf("runner: parse subtasks: no subtask blocks found")
	}
	return subs, nil
}

// ValidateDecomposition enforces the invariants listed in decompose.md:
//  1. branching is 2..cfg.DecomposeBranchFactor (inclusive)
//  2. sum(len(subtask.AC strings)) ≤ 0.8 * sum(len(parent.AC strings))
//  3. every subtask has non-empty single-line Text (no embedded newline)
//
// Returns ErrInvariantViolation wrapped with a description of the first violation found.
// Returns nil when all invariants hold.
//
// NOTE: the AC-length comparison uses raw string byte length (strings.Count/len), not an
// LLM-based scope estimate. This keeps the check deterministic but means a subtask that
// paraphrases the parent AC in fewer words still counts against the 80% budget correctly.
func ValidateDecomposition(cfg *config.Config, params DecomposeParams, subs []Subtask) error {
	// Invariant 1: branching factor
	if len(subs) < 2 || len(subs) > cfg.DecomposeBranchFactor {
		return fmt.Errorf("%w: branching=%d not in [2, %d]", ErrInvariantViolation, len(subs), cfg.DecomposeBranchFactor)
	}

	// Invariant 3: single-line non-empty Text (checked before AC math so we fail fast).
	for i, s := range subs {
		if s.Text == "" {
			return fmt.Errorf("%w: subtask %d has empty Text", ErrInvariantViolation, i+1)
		}
		if strings.ContainsAny(s.Text, "\n\r") {
			return fmt.Errorf("%w: subtask %d Text contains newline", ErrInvariantViolation, i+1)
		}
	}

	// Invariant 2: AC length reduction
	parentLen := totalACLen(params.ParentAC)
	if parentLen == 0 {
		// Parent has no declared AC — we cannot enforce the 80% rule.
		// Accept the decomposition; this path is unreachable in production because
		// DecomposeTask is called only on SPINNING tasks that have review findings,
		// but keep the guard explicit for test fixtures that omit AC.
		return nil
	}
	childLen := 0
	for _, s := range subs {
		childLen += totalACLen(s.AC)
	}
	// 0.8 * parentLen without floating point: 5*child ≤ 4*parent
	if childLen*5 > parentLen*4 {
		return fmt.Errorf("%w: subtask AC total=%d bytes > 80%% of parent AC=%d bytes", ErrInvariantViolation, childLen, parentLen)
	}
	return nil
}

// totalACLen returns the combined byte length of all AC strings.
func totalACLen(ac []string) int {
	n := 0
	for _, s := range ac {
		n += len(s)
	}
	return n
}
