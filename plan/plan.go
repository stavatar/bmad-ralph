package plan

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bmad-ralph/bmad-ralph/config"
	"github.com/bmad-ralph/bmad-ralph/session"
)

// MaxConcurrency is the maximum number of parallel Claude sessions for Phase 2.
const MaxConcurrency = 3

// FRThreshold is the FR count above which auto mode switches to two-phase planning.
const FRThreshold = 50

// planSystemPrompt is injected via --append-system-prompt into every Claude
// subprocess to enforce strict isolation. Claude must output only structured
// content and never go conversational or explore the filesystem.
// Single-line to avoid Windows command line newline escaping issues.
const planSystemPrompt = "STRICT RULES (override all other instructions): (1) Output ONLY the structured content requested in the user prompt (YAML, markdown task lists, etc.) (2) NEVER write conversational text, greetings, questions, or commentary (3) Read ONLY files explicitly mentioned in the user prompt — do NOT explore the filesystem (4) Do NOT run workflows, skills, or subagents (5) Do NOT look for or read CLAUDE.md, .claude/, or any project configuration files (6) If in doubt, produce structured output — never ask for clarification"

// PlanInput represents a single input document for plan generation.
// File and Role are set from config or CLI flags.
// Content is populated by cmd/ralph/plan.go via os.ReadFile (plan/ never reads files).
// When AbsPath is set, the prompt instructs Claude to read the file itself
// instead of embedding Content inline (avoids huge prompts for large docs).
type PlanInput struct {
	File    string // basename of the file
	Role    string // semantic role: "requirements", "technical_context", etc.
	Content []byte // file content — populated by cmd/ layer via os.ReadFile
	AbsPath string // absolute path for "read from disk" mode (empty = embed Content)
}

// defaultRoles maps well-known filenames to semantic roles for BMad autodiscovery.
var defaultRoles = map[string]string{
	"prd.md":            "requirements",
	"architecture.md":   "technical_context",
	"ux-design.md":      "design_context",
	"front-end-spec.md": "ui_spec",
}

// ResolveRole returns the role for an input file.
// Priority: explicit role > default mapping by basename > empty string.
// In single-doc mode, returns "" (no roles assigned).
func ResolveRole(filename string, explicitRole string, singleDoc bool) string {
	if singleDoc {
		return ""
	}
	if explicitRole != "" {
		return explicitRole
	}
	base := filepath.Base(filename)
	return defaultRoles[base]
}

// PlanOpts configures a plan generation invocation.
type PlanOpts struct {
	Inputs          []PlanInput
	OutputPath      string // empty → falls back to cfg.PlanOutputPath
	Mode            string // "auto" (default), "bmad", "single" — controls phase detection
	Stack           string // technology stack for prompt examples: go, typescript, python, java, rust
	Merge           bool
	NoReview        bool
	MaxRetries      int
	ExistingContent []byte    // content of existing sprint-tasks.md for merge mode; populated by cmd/ralph/plan.go
	CompletedTasks  string    // completed tasks text for replan mode (prepended to output)
	ProgressWriter  io.Writer // writer for progress output (default: os.Stderr); set in cmd/ layer
	MetricsOutput   string    // path for JSONL metrics output (empty → falls back to cfg.PlanMetricsOutput)
}

// maxValidationRetries is the maximum number of validation retry attempts.
// Validation retries are separate from review retries.
const maxValidationRetries = 2

// phaseOpts configures a single runPhase invocation.
type phaseOpts struct {
	Name           string
	Prompt         string
	WorkDir        string
	Stack          string
	MaxRetries     int // review retries (separate from validation retries)
	NoReview       bool
	LegacyCheck    bool // when true, skip validation for v1 legacy format content
	ValidateFn     func([]byte) []ValidationError
	ReviewFn       func(context.Context, *config.Config, []PlanInput, string, string, string, string) (string, error)
	PatchFn        func(string, string, string) (string, error) // nil = full regen on issues
	Inputs         []PlanInput
	ProgressWriter io.Writer
}

// PhaseResult captures what happened during a runPhase invocation.
type PhaseResult struct {
	Phase            string            `json:"phase"` // "epic-plan", "tasks", "tasks-{epicID}"
	ElapsedSeconds   float64           `json:"elapsed_seconds"`
	ValidationErrors []ValidationError `json:"validation_errors,omitempty"`
	ReviewSeverity   string            `json:"review_severity"` // "OK", "CRITICAL", "HIGH", "MEDIUM", "LOW", ""
	ReviewIssues     []string          `json:"review_issues,omitempty"`
	PatchApplied     bool              `json:"patch_applied"`
	PatchSucceeded   bool              `json:"patch_succeeded"`
	FallbackUsed     bool              `json:"fallback_used"`
	Timestamp        time.Time         `json:"timestamp"`
	InputTokens      int               `json:"input_tokens"`
	OutputTokens     int               `json:"output_tokens"`
	CacheReadTokens  int               `json:"cache_read_tokens"`
	CacheWriteTokens int               `json:"cache_write_tokens"`
	CostUSD          float64           `json:"cost_usd"`
	PromptHash       string            `json:"prompt_hash,omitempty"`
	EpicID           string            `json:"epic_id,omitempty"`
	ReasoningLevel   string            `json:"reasoning_level,omitempty"`
}

// runPhase executes the unified generate→validate→review→patch→fallback cycle.
// Returns the final content, a PhaseResult describing what happened, and any error.
// Session errors (context.Canceled, ExitError) propagate immediately without retry.
// Max 1 AI review cycle — after patch there is no re-review.
func runPhase(ctx context.Context, cfg *config.Config, opts phaseOpts) (string, *PhaseResult, error) {
	pw := opts.ProgressWriter
	if pw == nil {
		pw = os.Stderr
	}

	result := &PhaseResult{Phase: opts.Name}
	start := time.Now()
	defer func() {
		result.ElapsedSeconds = time.Since(start).Seconds()
	}()

	// Step 1: Generate.
	fmt.Fprintf(pw, "[%s] генерация...\n", opts.Name)
	genStart := time.Now()
	content, sm, err := runGenerate(ctx, cfg, opts.Prompt, "", opts.WorkDir)
	if err != nil {
		return "", result, err
	}
	result.InputTokens += sm.InputTokens
	result.OutputTokens += sm.OutputTokens
	result.CacheReadTokens += sm.CacheReadTokens
	result.CacheWriteTokens += sm.CacheCreationTokens
	result.CostUSD += sm.CostUSD
	fmt.Fprintf(pw, "[%s] генерация завершена (%s)\n", opts.Name, time.Since(genStart).Round(time.Second))

	// Step 2: Validate (if ValidateFn != nil && cfg.PlanValidationEnabled).
	var valWarnings string
	if opts.ValidateFn != nil && cfg.PlanValidationEnabled {
		if opts.LegacyCheck && IsLegacyFormat([]byte(content)) {
			fmt.Fprintf(pw, "[%s] legacy format detected, deterministic validation skipped\n", opts.Name)
		} else {
			content, valWarnings, err = runValidationLoop(ctx, cfg, pw, opts, content, result)
			if err != nil {
				return "", result, err
			}
		}
	}

	// Step 3: Review (if ReviewFn != nil && !opts.NoReview).
	if opts.ReviewFn != nil && !opts.NoReview {
		content, err = runReviewLoop(ctx, cfg, pw, opts, content, valWarnings, result)
		if err != nil {
			return "", result, err
		}
	}

	return content, result, nil
}

// runValidationLoop runs the validation retry loop within runPhase.
// Returns updated content, validation warnings for review context, and any error.
// Accumulates token/cost metrics from retries into result.
func runValidationLoop(ctx context.Context, cfg *config.Config, pw io.Writer, opts phaseOpts, content string, result *PhaseResult) (string, string, error) {
	var valWarnings string
	for valAttempt := 0; valAttempt < maxValidationRetries; valAttempt++ {
		fmt.Fprintf(pw, "[%s] валидация...\n", opts.Name)
		valErrs := opts.ValidateFn([]byte(content))
		if len(valErrs) == 0 {
			fmt.Fprintf(pw, "[%s] валидация: OK\n", opts.Name)
			return content, "", nil
		}
		valWarnings = validationWarnings(valErrs)
		if !hasFatalErrors(valErrs) {
			fmt.Fprintf(pw, "[%s] валидация: только warnings\n", opts.Name)
			return content, valWarnings, nil
		}
		fmt.Fprintf(pw, "[%s] валидация: fatal errors, retry %d/%d...\n", opts.Name, valAttempt+1, maxValidationRetries)
		feedback := validationFeedback(valErrs)
		retryContent, retrySM, retryErr := runGenerate(ctx, cfg, opts.Prompt, feedback, opts.WorkDir)
		if retryErr != nil {
			return "", "", retryErr
		}
		result.InputTokens += retrySM.InputTokens
		result.OutputTokens += retrySM.OutputTokens
		result.CacheReadTokens += retrySM.CacheReadTokens
		result.CacheWriteTokens += retrySM.CacheCreationTokens
		result.CostUSD += retrySM.CostUSD
		content = retryContent
		if valAttempt == maxValidationRetries-1 {
			// Last retry — validate one more time and collect warnings.
			finalErrs := opts.ValidateFn([]byte(content))
			if len(finalErrs) > 0 {
				valWarnings = validationWarnings(finalErrs)
				fmt.Fprintf(pw, "[%s] валидация: fatal errors сохраняются после %d retry, продолжаем\n", opts.Name, maxValidationRetries)
			} else {
				fmt.Fprintf(pw, "[%s] валидация: OK после retry\n", opts.Name)
				valWarnings = ""
			}
		}
	}
	return content, valWarnings, nil
}

// runReviewLoop runs the review→patch→fallback cycle within runPhase.
// Max 1 AI review cycle: after patch there is NO re-review (AC-3.1.4).
// Returns updated content and any error.
func runReviewLoop(ctx context.Context, cfg *config.Config, pw io.Writer, opts phaseOpts, content string, valWarnings string, result *PhaseResult) (string, error) {
	maxRetries := opts.MaxRetries
	if maxRetries <= 0 {
		maxRetries = 3
	}

	for attempt := 0; attempt < maxRetries; attempt++ {
		fmt.Fprintf(pw, "[%s] review...\n", opts.Name)
		reviewStart := time.Now()
		rawIssues, reviewErr := opts.ReviewFn(ctx, cfg, opts.Inputs, content, opts.Stack, opts.WorkDir, valWarnings)
		if reviewErr != nil {
			return "", reviewErr
		}
		fmt.Fprintf(pw, "[%s] review завершён (%s)\n", opts.Name, time.Since(reviewStart).Round(time.Second))

		if rawIssues == "" {
			fmt.Fprintf(pw, "[%s] review: OK ✓\n", opts.Name)
			// Only set OK if no previous severity was recorded (initial review was OK).
			if result.ReviewSeverity == "" {
				result.ReviewSeverity = "OK"
			}
			return content, nil
		}
		fmt.Fprintf(pw, "[%s] review: найдены проблемы:\n%s\n", opts.Name, rawIssues)

		issues := filterActionableIssues(rawIssues)
		if issues == "" {
			fmt.Fprintf(pw, "[%s] review: только LOW — принимаем план ✓\n", opts.Name)
			if result.ReviewSeverity == "" {
				result.ReviewSeverity = "LOW"
			}
			return content, nil
		}

		// Record the first actionable severity (the one that triggered retry/patch).
		if result.ReviewSeverity == "" {
			result.ReviewSeverity = detectSeverity(issues)
			result.ReviewIssues = strings.Split(issues, "\n")
		}

		// Patch path (if PatchFn != nil).
		if opts.PatchFn != nil {
			result.PatchApplied = true
			patched, patchErr := opts.PatchFn(issues, content, opts.Stack)
			if patchErr != nil {
				return "", fmt.Errorf("plan: %s: patch: %w", opts.Name, patchErr)
			}
			// Post-patch validation (if ValidateFn != nil).
			if opts.ValidateFn != nil && cfg.PlanValidationEnabled {
				postValErrs := opts.ValidateFn([]byte(patched))
				if hasFatalErrors(postValErrs) {
					// Fallback: full regen with review issues as feedback.
					fmt.Fprintf(pw, "[%s] post-patch валидация: fatal — fallback regen\n", opts.Name)
					result.PatchSucceeded = false
					result.FallbackUsed = true
					fallbackContent, fallbackSM, fallbackErr := runGenerate(ctx, cfg, opts.Prompt, issues, opts.WorkDir)
					if fallbackErr != nil {
						return "", fallbackErr
					}
					result.InputTokens += fallbackSM.InputTokens
					result.OutputTokens += fallbackSM.OutputTokens
					result.CacheReadTokens += fallbackSM.CacheReadTokens
					result.CacheWriteTokens += fallbackSM.CacheCreationTokens
					result.CostUSD += fallbackSM.CostUSD
					return fallbackContent, nil
				}
			}
			result.PatchSucceeded = true
			fmt.Fprintf(pw, "[%s] patch применён — принимаем ✓\n", opts.Name)
			return patched, nil
		}

		// No PatchFn — full regen with review issues as feedback.
		fmt.Fprintf(pw, "[%s] retry генерации с feedback (попытка %d/%d)...\n", opts.Name, attempt+1, maxRetries)
		retryStart := time.Now()
		retryContent, retrySM, retryErr := runGenerate(ctx, cfg, opts.Prompt, issues, opts.WorkDir)
		if retryErr != nil {
			return "", retryErr
		}
		result.InputTokens += retrySM.InputTokens
		result.OutputTokens += retrySM.OutputTokens
		result.CacheReadTokens += retrySM.CacheReadTokens
		result.CacheWriteTokens += retrySM.CacheCreationTokens
		result.CostUSD += retrySM.CostUSD
		content = retryContent
		fmt.Fprintf(pw, "[%s] retry завершён (%s)\n", opts.Name, time.Since(retryStart).Round(time.Second))

		if attempt == maxRetries-1 {
			// All retries done — review final result, then auto-proceed regardless.
			finalIssues, finalReviewErr := opts.ReviewFn(ctx, cfg, opts.Inputs, content, opts.Stack, opts.WorkDir, valWarnings)
			if finalReviewErr != nil {
				return "", finalReviewErr
			}
			if finalIssues != "" {
				fmt.Fprintf(pw, "[%s] review выявил проблемы после %d retry, принимаем автоматически:\n%s\n",
					opts.Name, maxRetries, finalIssues)
			}
		}
	}
	return content, nil
}

// detectSeverity returns the highest severity tag found in the issues text.
func detectSeverity(issues string) string {
	upper := strings.ToUpper(issues)
	switch {
	case strings.Contains(upper, "[CRITICAL]"):
		return "CRITICAL"
	case strings.Contains(upper, "[HIGH]"):
		return "HIGH"
	case strings.Contains(upper, "[MEDIUM]"):
		return "MEDIUM"
	default:
		return "LOW"
	}
}

// RunEpicPlanOnly runs only Phase 1 of the two-phase planner:
// generates the epic plan, runs the review loop, and writes epic-plan.md to
// filepath.Join(cfg.ProjectRoot, "epic-plan.md"). Does NOT generate per-epic tasks.
// Used as the default Phase1Fn in interleaved mode so that the wave loop
// handles Phase 2 (per-epic task generation) without redundant full-pipeline work.
func RunEpicPlanOnly(ctx context.Context, cfg *config.Config, opts PlanOpts) error {
	pw := opts.ProgressWriter
	if pw == nil {
		pw = os.Stderr
	}

	tmpDir, stagedInputs, stageErr := stageInputFiles(opts.Inputs)
	if stageErr != nil {
		return stageErr
	}
	if tmpDir != "" {
		defer os.RemoveAll(tmpDir)
	}

	workDir := tmpDir

	metricsPath := opts.MetricsOutput
	if metricsPath == "" {
		metricsPath = cfg.PlanMetricsOutput
	}

	fmt.Fprintf(pw, "\n[phase-1] === Генерация Epic Plan ===\n")
	epicPrompt, err := GenerateEpicPlanPrompt(stagedInputs, opts.Stack)
	if err != nil {
		return fmt.Errorf("plan: epic-plan: generate prompt: %w", err)
	}

	epicPlanPath := filepath.Join(cfg.ProjectRoot, "epic-plan.md")

	epicPlanContent, phase1Result, phaseErr := runPhase(ctx, cfg, phaseOpts{
		Name:        "phase-1",
		Prompt:      epicPrompt,
		WorkDir:     workDir,
		Stack:       opts.Stack,
		MaxRetries:  opts.MaxRetries,
		NoReview:    opts.NoReview,
		LegacyCheck: true,
		ValidateFn:  ValidateEpicPlan,
		ReviewFn:    runEpicPlanReview,
		PatchFn: func(issues, content, stack string) (string, error) {
			prompt, promptErr := GenerateEpicPlanPatchPrompt(issues, content, stack)
			if promptErr != nil {
				return "", promptErr
			}
			out, _, genErr := runGenerate(ctx, cfg, prompt, "", workDir)
			return out, genErr
		},
		Inputs:         stagedInputs,
		ProgressWriter: pw,
	})
	if phaseErr != nil {
		return fmt.Errorf("plan: epic-plan: %w", phaseErr)
	}

	if wErr := writeAtomic(epicPlanPath, []byte(epicPlanContent)); wErr != nil {
		return fmt.Errorf("plan: epic-plan: write: %w", wErr)
	}
	fmt.Fprintf(pw, "[phase-1] epic-plan.md сохранён (%d байт)\n", len(epicPlanContent))

	phase1Result.Timestamp = time.Now()
	if metricsPath != "" {
		if logErr := SaveRunLog(metricsPath, *phase1Result); logErr != nil {
			fmt.Fprintf(pw, "[warning] metrics log: %v\n", logErr)
		}
	}

	return nil
}

// Run generates sprint-tasks.md from input documents via a Claude session.
// If NoReview is false, a review session follows generation.
// On review OK or NoReview: writes file atomically and returns nil.
// On review ISSUES: retries generation with InjectFeedback up to MaxRetries times.
// After MaxRetries exhausted: accepts the best plan automatically (no gate prompt).
func Run(ctx context.Context, cfg *config.Config, opts PlanOpts) error {
	pw := opts.ProgressWriter
	if pw == nil {
		pw = os.Stderr
	}

	outputPath := opts.OutputPath
	if outputPath == "" {
		outputPath = cfg.PlanOutputPath
	}

	// Detect two-phase mode: "bmad" always, "auto" when FR count exceeds threshold.
	mode := opts.Mode
	if mode == "" {
		mode = "auto"
	}

	fmt.Fprintf(pw, "[plan] режим: %s | стек: %q | входных документов: %d | review: %v\n",
		mode, opts.Stack, len(opts.Inputs), !opts.NoReview)

	if mode == "bmad" {
		fmt.Fprintf(pw, "[plan] → двухфазная генерация (bmad)\n")
		return runTwoPhase(ctx, cfg, opts, outputPath)
	}

	if mode == "auto" {
		var combined []byte
		for _, inp := range opts.Inputs {
			combined = append(combined, inp.Content...)
			combined = append(combined, '\n')
		}
		frCount := CountFRs(combined)
		fmt.Fprintf(pw, "[plan] FR-ссылок: %d (порог двухфазного: >%d)\n", frCount, FRThreshold)
		if frCount > FRThreshold {
			fmt.Fprintf(pw, "[plan] → двухфазная генерация\n")
			return runTwoPhase(ctx, cfg, opts, outputPath)
		}
		fmt.Fprintf(pw, "[plan] → однофазная генерация\n")
	}

	// Use existing content from opts (populated by cmd/ralph/plan.go, never read here).
	existing := string(opts.ExistingContent)

	// Stage input files into a clean temp directory to prevent Claude from
	// discovering BMM workflow artifacts in the original project directory.
	tmpDir, stagedInputs, stageErr := stageInputFiles(opts.Inputs)
	if stageErr != nil {
		return stageErr
	}
	if tmpDir != "" {
		defer os.RemoveAll(tmpDir)
	}

	// Generate prompt with staged AbsPath references.
	prompt, err := GeneratePrompt(stagedInputs, outputPath, opts.Merge, existing, opts.CompletedTasks, opts.Stack, true)
	if err != nil {
		return fmt.Errorf("plan: generate: %w", err)
	}

	workDir := tmpDir

	// Resolve metrics output path.
	metricsPath := opts.MetricsOutput
	if metricsPath == "" {
		metricsPath = cfg.PlanMetricsOutput
	}

	// Unified generate→validate→review cycle.
	generatedPlan, phaseResult, phaseErr := runPhase(ctx, cfg, phaseOpts{
		Name:       "plan",
		Prompt:     prompt,
		WorkDir:    workDir,
		Stack:      opts.Stack,
		MaxRetries: opts.MaxRetries,
		NoReview:   opts.NoReview,
		ValidateFn: func(b []byte) []ValidationError {
			return ValidateTasksPlan(b, inputFileNames(opts.Inputs))
		},
		ReviewFn:       runReview,
		PatchFn:        nil,
		Inputs:         stagedInputs,
		ProgressWriter: pw,
	})
	if phaseErr != nil {
		return phaseErr
	}

	// Save phase metrics to JSONL (non-fatal on error).
	phaseResult.Timestamp = time.Now()
	if metricsPath != "" {
		if logErr := SaveRunLog(metricsPath, *phaseResult); logErr != nil {
			fmt.Fprintf(pw, "[warning] metrics log: %v\n", logErr)
		}
	}

	// Prepend completed tasks for replan mode (AC #1: completed [x] preserved at start)
	finalContent := []byte(generatedPlan)
	if opts.CompletedTasks != "" {
		finalContent = append([]byte(opts.CompletedTasks+"\n\n"), finalContent...)
	}

	// Merge if requested
	if opts.Merge && len(opts.ExistingContent) > 0 {
		merged, mergeErr := MergeInto(opts.ExistingContent, finalContent)
		if mergeErr != nil {
			return fmt.Errorf("plan: merge: %w", mergeErr)
		}
		finalContent = merged
	}

	// Write output atomically
	absPath := filepath.Join(cfg.ProjectRoot, outputPath)
	if err := writeAtomic(absPath, finalContent); err != nil {
		return fmt.Errorf("plan: write: %w", err)
	}

	// Build run metrics and save summary.
	taskCount := strings.Count(string(finalContent), "- [ ]") + strings.Count(string(finalContent), "- [x]")
	runMetrics := AggregatePhases([]PhaseResult{*phaseResult})
	runMetrics.TaskCount = taskCount

	if metricsPath != "" {
		if sumErr := SaveRunSummary(metricsPath, runMetrics); sumErr != nil {
			fmt.Fprintf(pw, "[warning] metrics summary: %v\n", sumErr)
		}
	}

	printSummary(pw, runMetrics, metricsPath)

	return nil
}

// stageInputFiles copies ALL input files into a clean temp directory and sets
// AbsPath to the copies. Claude runs from this directory as its working dir,
// so it can Read files without discovering any project context (CLAUDE.md,
// .claude/, BMM workflows). Content is never embedded in the prompt —
// Claude reads files itself using the Read tool.
// Returns the temp directory path (caller should defer os.RemoveAll) and the
// updated inputs slice.
func stageInputFiles(inputs []PlanInput) (string, []PlanInput, error) {
	if len(inputs) == 0 {
		return "", inputs, nil
	}

	tmpDir, err := os.MkdirTemp("", "ralph-plan-inputs-*")
	if err != nil {
		return "", nil, fmt.Errorf("plan: stage inputs: %w", err)
	}

	staged := make([]PlanInput, len(inputs))
	copy(staged, inputs)

	for i, inp := range staged {
		dst := filepath.Join(tmpDir, inp.File)
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			os.RemoveAll(tmpDir)
			return "", nil, fmt.Errorf("plan: stage inputs: mkdir %s: %w", inp.File, err)
		}
		if err := os.WriteFile(dst, inp.Content, 0644); err != nil {
			os.RemoveAll(tmpDir)
			return "", nil, fmt.Errorf("plan: stage inputs: write %s: %w", inp.File, err)
		}
		staged[i].AbsPath = dst
	}

	return tmpDir, staged, nil
}

// runGenerate calls Claude for plan generation. If feedback is non-empty,
// it is injected via InjectFeedback for retry.
// workDir is a clean temp directory containing only staged input files.
// Claude runs from this directory so it can Read files without discovering
// any project context (CLAUDE.md, .claude/, BMM workflows).
// Returns output text, session metrics (for token/cost tracking), and any error.
// SessionMetrics is zero-value when session produces no usage data.
func runGenerate(ctx context.Context, cfg *config.Config, prompt, feedback, workDir string) (string, session.SessionMetrics, error) {
	dir := workDir
	if dir == "" {
		dir = os.TempDir()
	}
	// Build system prompt: always include isolation rules, optionally add reviewer feedback.
	// Merged into a single AppendSystemPrompt to avoid duplicate --append-system-prompt flags
	// (InjectFeedback uses the same CLI flag — see session/session.go buildArgs).
	sysPrompt := planSystemPrompt
	if feedback != "" {
		sysPrompt = sysPrompt + "\n\n## Reviewer Feedback (fix these issues)\n\n" + feedback
	}
	raw, execErr := session.Execute(ctx, session.Options{
		Command:                    cfg.ClaudeCommand,
		Dir:                        dir,
		Prompt:                     prompt,
		OutputJSON:                 true,
		DangerouslySkipPermissions: true,
		DisableSlashCommands:       true,
		AppendSystemPrompt:         &sysPrompt,
	})
	if execErr != nil {
		if raw != nil && len(raw.Stderr) > 0 {
			return "", session.SessionMetrics{}, fmt.Errorf("plan: generate: %w\nstderr: %s", execErr, raw.Stderr)
		}
		return "", session.SessionMetrics{}, fmt.Errorf("plan: generate: %w", execErr)
	}

	result, err := session.ParseResult(raw, 0)
	if err != nil {
		return "", session.SessionMetrics{}, fmt.Errorf("plan: generate: parse: %w", err)
	}
	var sm session.SessionMetrics
	if result.Metrics != nil {
		sm = *result.Metrics
	}
	return result.Output, sm, nil
}

// execReview runs a Claude review session with the given prompt.
// Returns issues text (non-empty if reviewer found problems) or empty string on OK.
// workDir is a clean temp directory — Claude runs from there to avoid
// discovering any project context.
// validationCtx is optional extra context from validation warnings, appended to the system prompt.
func execReview(ctx context.Context, cfg *config.Config, prompt, workDir string, validationCtx string) (string, error) {
	dir := workDir
	if dir == "" {
		dir = os.TempDir()
	}
	sysPrompt := planSystemPrompt
	if validationCtx != "" {
		sysPrompt = sysPrompt + "\n\n## Validation Warnings (check these during review)\n\n" + validationCtx
	}
	raw, err := session.Execute(ctx, session.Options{
		Command:                    cfg.ClaudeCommand,
		Dir:                        dir,
		Prompt:                     prompt,
		OutputJSON:                 true,
		DangerouslySkipPermissions: true,
		DisableSlashCommands:       true,
		AppendSystemPrompt:         &sysPrompt,
	})
	if err != nil {
		if raw != nil && len(raw.Stderr) > 0 {
			return "", fmt.Errorf("%w\nstderr: %s", err, raw.Stderr)
		}
		return "", err
	}

	result, parseErr := session.ParseResult(raw, 0)
	if parseErr != nil {
		return "", fmt.Errorf("parse: %w", parseErr)
	}

	trimmed := strings.TrimSpace(result.Output)
	if strings.HasPrefix(trimmed, "OK") {
		return "", nil
	}
	return trimmed, nil
}

// filterActionableIssues returns only CRITICAL/HIGH/MEDIUM issues from review output.
// Returns empty string if no actionable issues remain (LOW-only = accept).
func filterActionableIssues(issues string) string {
	if issues == "" {
		return ""
	}
	var actionable []string
	for _, line := range strings.Split(issues, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || trimmed == "ISSUES:" {
			continue
		}
		upper := strings.ToUpper(trimmed)
		if strings.Contains(upper, "[CRITICAL]") || strings.Contains(upper, "[HIGH]") || strings.Contains(upper, "[MEDIUM]") {
			actionable = append(actionable, trimmed)
		}
	}
	if len(actionable) == 0 {
		return ""
	}
	return "ISSUES:\n" + strings.Join(actionable, "\n")
}

// runReview runs a clean review session for the generated plan.
// Returns issues text (non-empty if reviewer found problems) or empty string on OK.
// validationCtx is optional extra context from validation warnings, appended to the system prompt.
func runReview(ctx context.Context, cfg *config.Config, inputs []PlanInput, generatedPlan string, stack string, workDir string, validationCtx string) (string, error) {
	rp, err := GenerateReviewPrompt(inputs, generatedPlan, stack)
	if err != nil {
		return "", fmt.Errorf("plan: review: %w", err)
	}
	issues, err := execReview(ctx, cfg, rp, workDir, validationCtx)
	if err != nil {
		return "", fmt.Errorf("plan: review: %w", err)
	}
	return issues, nil
}

// runEpicPlanReview runs a review session for the Phase 1 epic plan.
// Returns issues text or empty string on OK.
// validationCtx is optional extra context from validation warnings, appended to the system prompt.
func runEpicPlanReview(ctx context.Context, cfg *config.Config, inputs []PlanInput, epicPlanContent string, stack string, workDir string, validationCtx string) (string, error) {
	rp, err := GenerateEpicReviewPrompt(inputs, epicPlanContent, stack)
	if err != nil {
		return "", fmt.Errorf("plan: two-phase: epic review: %w", err)
	}
	issues, err := execReview(ctx, cfg, rp, workDir, validationCtx)
	if err != nil {
		return "", fmt.Errorf("plan: two-phase: epic review: %w", err)
	}
	return issues, nil
}

// runCrossReview runs a cross-consistency review of all per-epic plans.
// Returns issues text or empty string on OK.
// validationCtx is optional extra context from validation warnings, appended to the system prompt.
func runCrossReview(ctx context.Context, cfg *config.Config, inputs []PlanInput, epicPlans map[string]string, stack string, workDir string, validationCtx string) (string, error) {
	rp, err := GenerateMultiFileReviewPrompt(inputs, epicPlans, stack)
	if err != nil {
		return "", fmt.Errorf("plan: two-phase: cross review: %w", err)
	}
	issues, err := execReview(ctx, cfg, rp, workDir, validationCtx)
	if err != nil {
		return "", fmt.Errorf("plan: two-phase: cross review: %w", err)
	}
	return issues, nil
}

// runTwoPhase implements the two-phase epic planning flow:
// Phase 1: generate epic_plan.md → review → retry loop → parse → toposort.
// Phase 2: parallel per-epic task generation via RunPool → cross-review → retry loop.
// Both phases have independent review loops with MaxRetries.
func runTwoPhase(ctx context.Context, cfg *config.Config, opts PlanOpts, outputPath string) error {
	pw := opts.ProgressWriter
	if pw == nil {
		pw = os.Stderr
	}

	// Stage input files into a clean temp directory.
	tmpDir, stagedInputs, stageErr := stageInputFiles(opts.Inputs)
	if stageErr != nil {
		return stageErr
	}
	if tmpDir != "" {
		defer os.RemoveAll(tmpDir)
	}

	workDir := tmpDir

	// Resolve metrics output path.
	metricsPath := opts.MetricsOutput
	if metricsPath == "" {
		metricsPath = cfg.PlanMetricsOutput
	}

	var allPhaseResults []PhaseResult

	totalStart := time.Now()

	// === Phase 1: Generate Epic Plan ===
	fmt.Fprintf(pw, "\n[phase-1] === Генерация Epic Plan ===\n")
	epicPrompt, err := GenerateEpicPlanPrompt(stagedInputs, opts.Stack)
	if err != nil {
		return fmt.Errorf("plan: two-phase: phase 1: %w", err)
	}

	epicPlanPath := filepath.Join(cfg.ProjectRoot, "epic-plan.md")

	// Unified generate→validate→review cycle for Phase 1.
	epicPlanContent, phase1Result, phaseErr := runPhase(ctx, cfg, phaseOpts{
		Name:        "phase-1",
		Prompt:      epicPrompt,
		WorkDir:     workDir,
		Stack:       opts.Stack,
		MaxRetries:  opts.MaxRetries,
		NoReview:    opts.NoReview,
		LegacyCheck: true,
		ValidateFn:  ValidateEpicPlan,
		ReviewFn:    runEpicPlanReview,
		PatchFn: func(issues, content, stack string) (string, error) {
			prompt, promptErr := GenerateEpicPlanPatchPrompt(issues, content, stack)
			if promptErr != nil {
				return "", promptErr
			}
			out, _, genErr := runGenerate(ctx, cfg, prompt, "", workDir)
			return out, genErr
		},
		Inputs:         stagedInputs,
		ProgressWriter: pw,
	})
	if phaseErr != nil {
		return fmt.Errorf("plan: two-phase: phase 1: %w", phaseErr)
	}

	// Save epic plan after phase completes.
	if wErr := writeAtomic(epicPlanPath, []byte(epicPlanContent)); wErr != nil {
		return fmt.Errorf("plan: two-phase: write epic plan: %w", wErr)
	}
	fmt.Fprintf(pw, "[phase-1] epic-plan.md сохранён (%d байт)\n", len(epicPlanContent))

	// Save Phase 1 metrics to JSONL (non-fatal on error).
	phase1Result.Timestamp = time.Now()
	allPhaseResults = append(allPhaseResults, *phase1Result)
	if metricsPath != "" {
		if logErr := SaveRunLog(metricsPath, *phase1Result); logErr != nil {
			fmt.Fprintf(pw, "[warning] metrics log: %v\n", logErr)
		}
	}

	// Parse epic plan and build DAG.
	// Validation-retry: if Claude generated wrong YAML schema (0 epics),
	// retry with explicit feedback about the expected schema.
	const maxParseRetries = 2
	var epicPlan *EpicPlan
	var dag DAG
	for parseAttempt := 0; ; parseAttempt++ {
		var parseErr error
		epicPlan, dag, parseErr = ParseEpicPlan([]byte(epicPlanContent))
		if parseErr != nil {
			return fmt.Errorf("plan: two-phase: parse: %w", parseErr)
		}
		if len(epicPlan.Epics) > 0 {
			break // valid plan
		}
		if parseAttempt >= maxParseRetries {
			return fmt.Errorf("plan: two-phase: parse: 0 epics after %d retries — Claude failed to follow the output schema", maxParseRetries)
		}
		fmt.Fprintf(pw, "[phase-1] ВНИМАНИЕ: 0 эпиков — Claude сгенерировал неправильную YAML-схему. Retry %d/%d...\n",
			parseAttempt+1, maxParseRetries)
		retryFeedback := "CRITICAL ERROR: Your output produced 0 epics. You MUST use EXACTLY this YAML schema:\n" +
			"---\nepics:\n  - id: \"example-id\"\n    title: \"Example Title\"\n    depends_on: []\n    shared_files: []\n---\n" +
			"The ONLY top-level YAML key must be `epics:`. Do NOT use keys like `type`, `project`, `author`, `status`, or anything else. " +
			"Start with `---` on the very first line."
		var retryErr error
		epicPlanContent, _, retryErr = runGenerate(ctx, cfg, epicPrompt, retryFeedback, workDir)
		if retryErr != nil {
			return fmt.Errorf("plan: two-phase: phase 1: retry %d: %w", parseAttempt+1, retryErr)
		}
		if saveErr := writeAtomic(epicPlanPath, []byte(epicPlanContent)); saveErr != nil {
			return fmt.Errorf("plan: two-phase: write epic plan: %w", saveErr)
		}
		fmt.Fprintf(pw, "[phase-1] epic-plan.md сохранён — после schema-retry %d/%d (%d байт)\n",
			parseAttempt+1, maxParseRetries, len(epicPlanContent))
	}

	// Topological sort for wave ordering.
	waves, err := TopoSort(dag)
	if err != nil {
		return fmt.Errorf("plan: two-phase: toposort: %w", err)
	}

	// Build per-epic lookup.
	epicByID := make(map[string]EpicEntry, len(epicPlan.Epics))
	for _, e := range epicPlan.Epics {
		epicByID[e.ID] = e
	}

	// Assign sequential epic numbers across waves (for output file naming).
	epicNumber := make(map[string]int, len(epicPlan.Epics))
	epicNum := 1
	for _, wave := range waves {
		for _, epicID := range wave {
			epicNumber[epicID] = epicNum
			epicNum++
		}
	}

	// Log parsed structure.
	fmt.Fprintf(pw, "[phase-1] epic plan: %d эпиков, %d волн\n", len(epicPlan.Epics), len(waves))
	for wi, wave := range waves {
		epicNames := make([]string, len(wave))
		for i, id := range wave {
			epicNames[i] = fmt.Sprintf("#%d %s", epicNumber[id], id)
		}
		fmt.Fprintf(pw, "[phase-1]   волна %d: [%s]\n", wi, strings.Join(epicNames, ", "))
	}

	// Extract per-epic markdown bodies from the epic plan content.
	epicBodies := ExtractEpicBodies(epicPlanContent)

	// === Phase 2: Wave-by-wave per-epic task generation ===
	fmt.Fprintf(pw, "\n[phase-2] === Генерация задач по эпикам (wave-by-wave) ===\n")
	epicPlans, tasksValWarnings, phase2Err := generateWaved(ctx, cfg, pw, waves, epicByID, epicBodies, epicNumber, opts.Stack, workDir, cfg.ProjectRoot)
	if phase2Err != nil {
		return fmt.Errorf("plan: two-phase: phase 2: %w", phase2Err)
	}

	// Phase 2 Review: cross-consistency of all per-epic plans.
	if !opts.NoReview {
		maxRetries := opts.MaxRetries
		if maxRetries <= 0 {
			maxRetries = 3
		}
		for attempt := 0; attempt < maxRetries; attempt++ {
			fmt.Fprintf(pw, "[phase-2] cross-review всех epic-планов...\n")
			reviewStart := time.Now()
			rawIssues, reviewErr := runCrossReview(ctx, cfg, stagedInputs, epicPlans, opts.Stack, workDir, tasksValWarnings)
			if reviewErr != nil {
				return reviewErr
			}
			fmt.Fprintf(pw, "[phase-2] cross-review завершён (%s)\n", time.Since(reviewStart).Round(time.Second))
			if rawIssues == "" {
				fmt.Fprintf(pw, "[phase-2] cross-review: OK ✓\n")
				break
			}
			fmt.Fprintf(pw, "[phase-2] cross-review: найдены проблемы:\n%s\n", rawIssues)

			issues := filterActionableIssues(rawIssues)
			if issues == "" {
				fmt.Fprintf(pw, "[phase-2] cross-review: только LOW — принимаем ✓\n")
				break
			}

			fmt.Fprintf(pw, "[phase-2] fix по замечаниям (попытка %d/%d)...\n", attempt+1, maxRetries)
			fixStart := time.Now()

			fixedPlans, fixErr := fixCrossIssues(ctx, cfg, epicPlans, issues, workDir)
			if fixErr != nil {
				return fixErr
			}
			epicPlans = fixedPlans
			fmt.Fprintf(pw, "[phase-2] fix завершён (%s)\n", time.Since(fixStart).Round(time.Second))

			if attempt == maxRetries-1 {
				finalIssues, finalErr := runCrossReview(ctx, cfg, stagedInputs, epicPlans, opts.Stack, workDir, tasksValWarnings)
				if finalErr != nil {
					return finalErr
				}
				if finalIssues != "" {
					fmt.Fprintf(pw, "[phase-2] cross-review выявил проблемы после %d retry, принимаем автоматически:\n%s\n",
						maxRetries, finalIssues)
				}
			}
		}
	}

	// Write final versions (may overwrite wave-level writes after cross-review fixes).
	fmt.Fprintf(pw, "\n[write] финальная запись %d epic-файлов...\n", len(epicPlans))
	for epicID, content := range epicPlans {
		filename := fmt.Sprintf("epic-%d-%s.md", epicNumber[epicID], epicID)
		absPath := filepath.Join(cfg.ProjectRoot, filename)
		if wErr := writeAtomic(absPath, []byte(content)); wErr != nil {
			return fmt.Errorf("plan: two-phase: write: %w", wErr)
		}
		fmt.Fprintf(pw, "[write] %s (%d байт)\n", filename, len(content))
	}

	fmt.Fprintf(pw, "\n[done] двухфазная генерация завершена (%s)\n", time.Since(totalStart).Round(time.Second))

	// Count total tasks across all epic plans.
	totalTasks := 0
	taskCounts := make(map[string]int, len(epicPlans))
	for id, content := range epicPlans {
		count := strings.Count(content, "- [ ]") + strings.Count(content, "- [x]")
		taskCounts[id] = count
		totalTasks += count
	}

	// Compute structural metrics.
	quality := ComputeStructuralMetrics(dag, waves, taskCounts)

	// Build run metrics from all phase results.
	runMetrics := AggregatePhases(allPhaseResults)
	runMetrics.EpicCount = len(epicPlan.Epics)
	runMetrics.TaskCount = totalTasks
	runMetrics.WaveCount = len(waves)
	runMetrics.Quality = quality

	// Save run summary to JSONL (non-fatal on error).
	if metricsPath != "" {
		if sumErr := SaveRunSummary(metricsPath, runMetrics); sumErr != nil {
			fmt.Fprintf(pw, "[warning] metrics summary: %v\n", sumErr)
		}
	}

	printSummary(pw, runMetrics, metricsPath)

	return nil
}

// fixCrossIssues sends all per-epic plans with cross-review issues to a single
// Claude session that patches only the problematic parts. Much cheaper than
// regenerating all epics from scratch.
func fixCrossIssues(ctx context.Context, cfg *config.Config, epicPlans map[string]string, issues string, workDir string) (map[string]string, error) {
	// Sort epic IDs for deterministic prompt and parsing.
	epicIDs := make([]string, 0, len(epicPlans))
	for id := range epicPlans {
		epicIDs = append(epicIDs, id)
	}
	sort.Strings(epicIDs)

	// Build prompt with all per-epic plans and issues.
	var prompt strings.Builder
	prompt.WriteString("You are a sprint plan fixer for an autonomous coding system.\n\n")
	prompt.WriteString("IMPORTANT: Output ONLY the fixed plans with the exact same `=== EPIC: {id} ===` markers. Do NOT add explanations, summaries, or commentary.\n\n")
	prompt.WriteString("## Current Per-Epic Task Plans\n\n")
	for _, id := range epicIDs {
		fmt.Fprintf(&prompt, "=== EPIC: %s ===\n\n%s\n\n", id, epicPlans[id])
	}
	prompt.WriteString("## Cross-Review Issues\n\n")
	prompt.WriteString(issues)
	prompt.WriteString("\n\n## Instructions\n\n")
	prompt.WriteString("Fix ONLY the issues listed above. Do NOT restructure or change tasks that are not affected by the issues.\n")
	prompt.WriteString("Output the COMPLETE fixed plans using the exact same `=== EPIC: {id} ===` markers for each epic.\n")
	prompt.WriteString("Include ALL epics in the output, even those that don't need changes.\n")

	output, _, err := runGenerate(ctx, cfg, prompt.String(), "", workDir)
	if err != nil {
		return nil, fmt.Errorf("plan: two-phase: fix cross issues: %w", err)
	}

	// Parse output by splitting on epic markers.
	fixed := make(map[string]string, len(epicPlans))
	parts := strings.Split(output, "=== EPIC: ")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		markerEnd := strings.Index(part, " ===")
		if markerEnd < 0 {
			continue
		}
		epicID := part[:markerEnd]
		content := strings.TrimSpace(part[markerEnd+4:])
		fixed[epicID] = content
	}

	// Fill in missing epics from originals (Claude sometimes omits unchanged epics).
	for _, id := range epicIDs {
		if _, ok := fixed[id]; !ok {
			fixed[id] = epicPlans[id]
		}
	}

	return fixed, nil
}

// generateWaved runs per-epic task generation wave-by-wave.
// Within each wave, epics run in parallel via RunPool.
// Results of completed waves are injected as deps context into subsequent waves.
// epicBodies maps epic ID to the full markdown section from epic-plan.md.
// Returns the per-epic plans and accumulated validation warnings for cross-review context.
func generateWaved(ctx context.Context, cfg *config.Config, pw io.Writer, waves [][]string, epicByID map[string]EpicEntry, epicBodies map[string]string, epicNumber map[string]int, stack string, workDir string, outputDir string) (map[string]string, string, error) {
	epicPlans := make(map[string]string)
	var allWarnings []string

	for wi, wave := range waves {
		epicNames := make([]string, len(wave))
		for i, id := range wave {
			epicNames[i] = fmt.Sprintf("#%d %s", epicNumber[id], id)
		}
		fmt.Fprintf(pw, "[phase-2] волна %d/%d: [%s] — запуск %d сессий параллельно...\n",
			wi+1, len(waves), strings.Join(epicNames, ", "), len(wave))
		waveStart := time.Now()

		// Build tasks for this wave with deps context from completed waves.
		var waveTasks []EpicTask
		for _, epicID := range wave {
			entry := epicByID[epicID]

			// Collect task output from dependency epics as context.
			var depsCtx strings.Builder
			var depNames []string
			for _, depID := range entry.DependsOn {
				if content, ok := epicPlans[depID]; ok {
					fmt.Fprintf(&depsCtx, "### Epic %s (completed) tasks:\n\n%s\n\n", depID, content)
					depNames = append(depNames, depID)
				}
			}

			if len(depNames) > 0 {
				fmt.Fprintf(pw, "[phase-2]   #%d %s: deps context от [%s]\n",
					epicNumber[epicID], epicID, strings.Join(depNames, ", "))
			}

			// Use full markdown body from epic plan; fall back to heading if not found.
			epicBody := epicBodies[epicID]
			if epicBody == "" {
				epicBody = fmt.Sprintf("## %s: %s\n", entry.ID, entry.Title)
			}

			prompt, promptErr := GenerateEpicTasksPrompt(
				entry.Title,
				epicBody,
				depsCtx.String(),
				entry.SharedFiles,
				stack,
				"",
			)
			if promptErr != nil {
				return nil, "", promptErr
			}
			waveTasks = append(waveTasks, EpicTask{
				ID:         epicID,
				Prompt:     prompt,
				OutputPath: fmt.Sprintf("epic-%d-%s.md", epicNumber[epicID], epicID),
			})
		}

		// Run this wave in parallel.
		waveResults, waveErr := generateEpicTasks(ctx, cfg, waveTasks, "", workDir)
		if waveErr != nil {
			return nil, "", waveErr
		}

		// Merge wave results into accumulated plans. Track epics with 0 tasks.
		var zeroTaskEpics []string
		for id, content := range waveResults {
			epicPlans[id] = content
			taskCount := strings.Count(content, "- [ ]")
			fmt.Fprintf(pw, "[phase-2]   #%d %s: %d задач сгенерировано\n",
				epicNumber[id], id, taskCount)
			if taskCount == 0 {
				zeroTaskEpics = append(zeroTaskEpics, id)
			}
		}
		if len(zeroTaskEpics) > 0 {
			return nil, "", fmt.Errorf("epic errors: %d epic(s) generated 0 tasks (Claude likely went conversational): %s",
				len(zeroTaskEpics), strings.Join(zeroTaskEpics, ", "))
		}

		// Per-epic task validation (if enabled).
		// Phase 2 validation stays inline because generation is parallel (RunPool),
		// while runPhase is sequential. Cross-review is separate and operates on ALL epics.
		if cfg.PlanValidationEnabled {
			for id, content := range waveResults {
				// Find the prompt for this epic (for regeneration on fatal errors).
				var epicPrompt string
				for _, t := range waveTasks {
					if t.ID == id {
						epicPrompt = t.Prompt
						break
					}
				}
				content, valWarnings, valErr := runValidationLoop(ctx, cfg, pw, phaseOpts{
					Name:    fmt.Sprintf("phase-2-%s", id),
					Prompt:  epicPrompt,
					WorkDir: workDir,
					ValidateFn: func(b []byte) []ValidationError {
						return ValidateTasksPlan(b, nil)
					},
					ProgressWriter: pw,
				}, content, &PhaseResult{})
				if valErr != nil {
					return nil, "", fmt.Errorf("plan: two-phase: phase 2: val epic %s: %w", id, valErr)
				}
				epicPlans[id] = content
				waveResults[id] = content
				if valWarnings != "" {
					allWarnings = append(allWarnings, fmt.Sprintf("epic %s: %s", id, valWarnings))
				}
			}
		}

		fmt.Fprintf(pw, "[phase-2] волна %d завершена (%s)\n", wi+1, time.Since(waveStart).Round(time.Second))

		// Write epic files immediately after each wave (partial results survive crashes).
		for id, content := range waveResults {
			filename := fmt.Sprintf("epic-%d-%s.md", epicNumber[id], id)
			absPath := filepath.Join(outputDir, filename)
			if wErr := writeAtomic(absPath, []byte(content)); wErr != nil {
				return nil, "", fmt.Errorf("plan: two-phase: write: %w", wErr)
			}
			fmt.Fprintf(pw, "[write] %s (%d байт)\n", filename, len(content))
		}
	}

	return epicPlans, strings.Join(allWarnings, "\n"), nil
}

// generateEpicTasks runs parallel per-epic task generation via RunPool.
// If feedback is non-empty, it is injected into each session for retry.
func generateEpicTasks(ctx context.Context, cfg *config.Config, tasks []EpicTask, feedback string, workDir string) (map[string]string, error) {
	sessionFn := func(ctx context.Context, epicID string, prompt string) ([]byte, error) {
		output, _, genErr := runGenerate(ctx, cfg, prompt, feedback, workDir)
		if genErr != nil {
			return nil, genErr
		}
		return []byte(output), nil
	}

	results, poolErr := RunPool(ctx, tasks, sessionFn, MaxConcurrency)

	epicPlans := make(map[string]string, len(results))
	var genErrors []string
	for _, r := range results {
		if r.Err != nil {
			genErrors = append(genErrors, fmt.Sprintf("epic %s: %v", r.EpicID, r.Err))
			continue
		}
		epicPlans[r.EpicID] = string(r.Output)
	}

	if poolErr != nil {
		return nil, poolErr
	}
	if len(genErrors) > 0 {
		return nil, fmt.Errorf("epic errors: %s", strings.Join(genErrors, "; "))
	}

	return epicPlans, nil
}

// WaveOpts holds structured input for GenerateWave.
type WaveOpts struct {
	Inputs             []PlanInput       `json:"inputs"`
	EpicPlan           *EpicPlan         `json:"epic_plan"`
	EpicBodies         map[string]string `json:"epic_bodies"`
	WaveEpics          []string          `json:"wave_epics"`
	WaveNumber         int               `json:"wave_number"`
	CompletedEpics     map[string]string `json:"completed_epics"`
	CodeContextSummary string            `json:"code_context_summary"`
	KnowledgeSummary   string            `json:"knowledge_summary"`
	Stack              string            `json:"stack"`
	OutputDir          string            `json:"output_dir"`
	MaxRetries         int               `json:"max_retries"`
	NoReview           bool              `json:"no_review"`
	ProgressWriter     io.Writer         `json:"-"`
}

// GenerateWave generates tasks for all epics in one wave via parallel RunPool.
// Returns per-epic task content, a PhaseResult per epic, and any error.
// Dependency context from CompletedEpics and CodeContextSummary are injected
// into each epic's prompt. KnowledgeSummary is forwarded to GenerateEpicTasksPrompt.
// This function does NOT write files or run review — those are cmd/ concerns.
func GenerateWave(ctx context.Context, cfg *config.Config, opts WaveOpts) (map[string]string, []PhaseResult, error) {
	if len(opts.WaveEpics) == 0 {
		return map[string]string{}, nil, nil
	}

	// Build epicByID lookup from EpicPlan.
	epicByID := make(map[string]EpicEntry, len(opts.EpicPlan.Epics))
	for _, e := range opts.EpicPlan.Epics {
		epicByID[e.ID] = e
	}

	// Build tasks for this wave.
	var tasks []EpicTask
	for _, epicID := range opts.WaveEpics {
		entry, ok := epicByID[epicID]
		if !ok {
			return nil, nil, fmt.Errorf("plan: generate wave: epic %q not found in plan", epicID)
		}

		// Collect dependency context from completed epics.
		var depsCtx strings.Builder
		for _, depID := range entry.DependsOn {
			if content, ok := opts.CompletedEpics[depID]; ok {
				fmt.Fprintf(&depsCtx, "### Epic %s (completed) tasks:\n\n%s\n\n", depID, content)
			}
		}

		// Append code context summary to deps context.
		if opts.CodeContextSummary != "" {
			if depsCtx.Len() > 0 {
				depsCtx.WriteString("\n")
			}
			fmt.Fprintf(&depsCtx, "### Code Context (from previous wave execution)\n\n%s", opts.CodeContextSummary)
		}

		// Use full markdown body from epic plan; fall back to heading if not found.
		epicBody := opts.EpicBodies[epicID]
		if epicBody == "" {
			epicBody = fmt.Sprintf("## %s: %s\n", entry.ID, entry.Title)
		}

		prompt, promptErr := GenerateEpicTasksPrompt(
			entry.Title,
			epicBody,
			depsCtx.String(),
			entry.SharedFiles,
			opts.Stack,
			opts.KnowledgeSummary,
		)
		if promptErr != nil {
			return nil, nil, fmt.Errorf("plan: generate wave: prompt epic %s: %w", epicID, promptErr)
		}
		tasks = append(tasks, EpicTask{
			ID:     epicID,
			Prompt: prompt,
		})
	}

	// Run wave in parallel.
	sessionFn := func(ctx context.Context, epicID string, prompt string) ([]byte, error) {
		output, _, genErr := runGenerate(ctx, cfg, prompt, "", opts.OutputDir)
		if genErr != nil {
			return nil, genErr
		}
		return []byte(output), nil
	}

	waveStart := time.Now()
	results, poolErr := RunPool(ctx, tasks, sessionFn, MaxConcurrency)

	// Collect results and build PhaseResults.
	epicPlans := make(map[string]string, len(results))
	phaseResults := make([]PhaseResult, 0, len(results))
	var genErrors []string

	for _, r := range results {
		elapsed := time.Since(waveStart).Seconds()
		pr := PhaseResult{
			Phase:          fmt.Sprintf("tasks-%s", r.EpicID),
			ElapsedSeconds: elapsed,
			Timestamp:      time.Now(),
			EpicID:         r.EpicID,
		}
		if r.Err != nil {
			genErrors = append(genErrors, fmt.Sprintf("epic %s: %v", r.EpicID, r.Err))
			phaseResults = append(phaseResults, pr)
			continue
		}
		epicPlans[r.EpicID] = string(r.Output)
		phaseResults = append(phaseResults, pr)
	}

	if poolErr != nil {
		return epicPlans, phaseResults, fmt.Errorf("plan: generate wave: %w", poolErr)
	}
	if len(genErrors) > 0 {
		return epicPlans, phaseResults, fmt.Errorf("plan: generate wave: %s", strings.Join(genErrors, "; "))
	}

	return epicPlans, phaseResults, nil
}

// validationFeedback collects Fix hints from fatal validation errors into a
// feedback string for InjectFeedback-based regeneration.
func validationFeedback(errs []ValidationError) string {
	var fixes []string
	for _, e := range errs {
		if e.Fatal {
			fixes = append(fixes, fmt.Sprintf("[%s] %s — Fix: %s", e.Field, e.Message, e.Fix))
		}
	}
	return "VALIDATION ERRORS (fix these structural issues before resubmitting):\n" + strings.Join(fixes, "\n")
}

// validationWarnings collects messages from non-fatal validation errors
// into a string for review context.
func validationWarnings(errs []ValidationError) string {
	var warnings []string
	for _, e := range errs {
		if !e.Fatal {
			warnings = append(warnings, fmt.Sprintf("[%s] %s", e.Field, e.Message))
		}
	}
	if len(warnings) == 0 {
		return ""
	}
	return "VALIDATION WARNINGS (non-fatal, for reviewer context):\n" + strings.Join(warnings, "\n")
}

// inputFileNames extracts File names from PlanInput slice for ValidateTasksPlan.
func inputFileNames(inputs []PlanInput) []string {
	names := make([]string, len(inputs))
	for i, inp := range inputs {
		names[i] = inp.File
	}
	return names
}

// writeAtomic writes data to path atomically using temp file + rename.
func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".ralph-plan-*")
	if err != nil {
		return fmt.Errorf("plan: write atomic: create temp: %w", err)
	}
	defer os.Remove(f.Name()) // cleanup on error
	if _, err := f.Write(data); err != nil {
		f.Close()
		return fmt.Errorf("plan: write atomic: write: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("plan: write atomic: close: %w", err)
	}
	return os.Rename(f.Name(), path)
}

// printSummary writes a human-readable terminal summary of the plan run.
// Two-phase mode shows epics, tasks, waves; single-phase shows only tasks.
func printSummary(pw io.Writer, metrics RunMetrics, metricsPath string) {
	if metrics.EpicCount > 0 {
		fmt.Fprintf(pw, "Plan complete: %d epics, %d tasks, %d waves\n",
			metrics.EpicCount, metrics.TaskCount, metrics.WaveCount)
	} else {
		fmt.Fprintf(pw, "Plan complete: %d tasks\n", metrics.TaskCount)
	}

	minutes := int(metrics.TotalElapsed) / 60
	seconds := int(metrics.TotalElapsed) % 60
	cachePercent := int(metrics.CacheHitRate * 100)
	fmt.Fprintf(pw, "Cost: $%.2f | Time: %dm %ds | Cache hit: %d%%\n",
		metrics.TotalCostUSD, minutes, seconds, cachePercent)

	q := metrics.Quality
	fmt.Fprintf(pw, "Quality: CPL=%d, Fanout=%.1f, Density=%.2f, Gini=%.2f\n",
		q.CriticalPathLength, q.FanoutRatio, q.DependencyDensity, q.WaveBalanceGini)

	if metricsPath != "" {
		fmt.Fprintf(pw, "Metrics: %s\n", metricsPath)
	}
}
