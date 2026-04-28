package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/template"
	"time"

	"github.com/fatih/color"
	"github.com/spf13/cobra"

	"github.com/bmad-ralph/bmad-ralph/config"
	"github.com/bmad-ralph/bmad-ralph/knowledge"
	"github.com/bmad-ralph/bmad-ralph/plan"
	"github.com/bmad-ralph/bmad-ralph/runner"
	"github.com/bmad-ralph/bmad-ralph/session"
)

func init() {
	planCmd.Flags().String("output", "", "Output file path (overrides config)")
	planCmd.Flags().Bool("no-review", false, "Skip AI review of generated plan")
	planCmd.Flags().Bool("merge", false, "Merge into existing sprint-tasks.md")
	planCmd.Flags().Bool("force", false, "Bypass size warning")
	planCmd.Flags().StringArray("input", nil, "Input file with optional role (file:role), repeatable")
	planCmd.Flags().String("stack", "", "Technology stack for prompt examples (go, typescript, python, java, rust)")
	planCmd.Flags().String("project", "", "Target project root directory (output files are written here)")
	planCmd.Flags().String("metrics-output", "", "JSONL metrics output path (overrides config)")
}

// bmadDefaultFiles are the well-known BMad documentation files to autodiscover.
var bmadDefaultFiles = []string{
	"prd.md",
	"architecture.md",
	"ux-design.md",
	"front-end-spec.md",
}

var planCmd = &cobra.Command{
	Use:   "plan [file...]",
	Short: "Generate sprint-tasks.md from input documents",
	Long: `Plan generates a sprint-tasks.md file from input documents using Claude.

Without arguments, autodiscovers BMad files in docs/ directory.
With arguments, uses the specified files as input.`,
	Args: cobra.ArbitraryArgs,
	RunE: runPlan,
}

// runPlan implements the plan subcommand.
func runPlan(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load(config.CLIFlags{})
	if err != nil {
		return fmt.Errorf("ralph: load config: %w", err)
	}

	// Apply --input flag: if set, override args with parsed inputs
	inputFlags, _ := cmd.Flags().GetStringArray("input")
	if len(inputFlags) > 0 {
		var flagInputs []plan.PlanInput
		for _, raw := range inputFlags {
			pi := parseInput(raw)
			data, readErr := os.ReadFile(pi.File)
			if readErr != nil {
				return fmt.Errorf("ralph: plan: read %s: %w", pi.File, readErr)
			}
			pi.Content = data
			pi.File = filepath.Base(pi.File)
			flagInputs = append(flagInputs, pi)
		}
		args = nil // suppress positional args
		// Use flagInputs directly below
		return runPlanWithInputs(cmd, cfg, flagInputs)
	}

	inputs, singleDoc, err := discoverInputs(cfg, args)
	if err != nil {
		return err
	}

	if len(inputs) == 0 {
		return fmt.Errorf("ralph: plan: no input files found")
	}

	// Resolve roles
	for i := range inputs {
		inputs[i].Role = plan.ResolveRole(inputs[i].File, inputs[i].Role, singleDoc)
	}

	return runPlanWithInputs(cmd, cfg, inputs)
}

// resolveStack determines the technology stack via three-level cascade:
// CLI flag > config file > autodetect by marker files.
func resolveStack(cmd *cobra.Command, cfg *config.Config) string {
	if cmd.Flags().Changed("stack") {
		s, _ := cmd.Flags().GetString("stack")
		return s
	}
	if cfg.PlanStack != "" {
		return cfg.PlanStack
	}
	return detectStack(cfg.ProjectRoot)
}

// detectStack autodetects the technology stack by looking for marker files in rootDir.
// Returns empty string if no known marker is found.
func detectStack(rootDir string) string {
	for _, m := range plan.StackMarkers {
		if _, err := os.Stat(filepath.Join(rootDir, m.File)); err == nil {
			return m.Stack
		}
	}
	return ""
}

// runPlanWithInputs runs the plan pipeline with resolved inputs.
func runPlanWithInputs(cmd *cobra.Command, cfg *config.Config, inputs []plan.PlanInput) error {
	// Override ProjectRoot if --project is set.
	if cmd.Flags().Changed("project") {
		projectDir, _ := cmd.Flags().GetString("project")
		absDir, absErr := filepath.Abs(projectDir)
		if absErr != nil {
			return fmt.Errorf("ralph: plan: resolve project path: %w", absErr)
		}
		cfg.ProjectRoot = absDir
	}

	force, _ := cmd.Flags().GetBool("force")
	if err := checkSizeGuard(inputs, force); err != nil {
		return err
	}

	outputPath := resolveOutputPath(cmd, cfg)
	noReview := resolveNoReview(cmd)

	merge := cfg.PlanMerge
	if cmd.Flags().Changed("merge") {
		merge, _ = cmd.Flags().GetBool("merge")
	}

	// Read existing content for merge mode (only cmd/ralph reads files, plan/ never does).
	var existingContent []byte
	if merge {
		absPath := filepath.Join(cfg.ProjectRoot, outputPath)
		data, readErr := os.ReadFile(absPath)
		if readErr != nil && !os.IsNotExist(readErr) {
			return fmt.Errorf("ralph: plan: read existing: %w", readErr)
		}
		existingContent = data
	}

	stack := resolveStack(cmd, cfg)

	var metricsOutput string
	if cmd.Flags().Changed("metrics-output") {
		metricsOutput, _ = cmd.Flags().GetString("metrics-output")
	}

	opts := plan.PlanOpts{
		Inputs:          inputs,
		OutputPath:      outputPath,
		Stack:           stack,
		Merge:           merge,
		NoReview:        noReview,
		MaxRetries:      cfg.PlanMaxRetries,
		ExistingContent: existingContent,
		MetricsOutput:   metricsOutput,
	}

	if _, err := runPlanSession(cmd, cfg, opts, "Генерация плана..."); err != nil {
		return err
	}

	// Summary: read generated file, count tasks
	absPath := filepath.Join(cfg.ProjectRoot, outputPath)
	data, err := os.ReadFile(absPath)
	if err == nil {
		content := string(data)
		taskCount := countTasks(content)
		rn := reviewNote(noReview)
		if merge {
			existingTaskCount := countTasks(string(existingContent))
			newTasks := taskCount - existingTaskCount
			if newTasks < 0 {
				newTasks = 0
			}
			color.Green("sprint-tasks.md обновлён: +%d новых задач%s | %s", newTasks, rn, absPath)
		} else {
			color.Green("sprint-tasks.md готов: %d задач%s | %s", taskCount, rn, absPath)
		}
	} else {
		color.Green("sprint-tasks.md generated successfully")
	}

	return nil
}

// countTasks returns the total number of tasks (open + done) in content.
func countTasks(content string) int {
	return strings.Count(content, config.TaskOpen) + strings.Count(content, config.TaskDone)
}

// parseInput parses a "file:role" string into a PlanInput.
// Uses last colon as separator, skipping drive letter colons on Windows
// (D:/path:role → File="D:/path", Role="role").
func parseInput(s string) plan.PlanInput {
	idx := strings.LastIndex(s, ":")
	if idx > 0 {
		role := s[idx+1:]
		// Drive letter colon is followed by / or \; roles never contain path separators.
		if !strings.ContainsAny(role, "/\\") && role != "" {
			return plan.PlanInput{File: s[:idx], Role: role}
		}
	}
	return plan.PlanInput{File: s}
}

// discoverInputs resolves input files from args or autodiscovery.
// Returns the inputs with Content populated and whether single-doc mode is active.
func discoverInputs(cfg *config.Config, args []string) ([]plan.PlanInput, bool, error) {
	var inputs []plan.PlanInput

	if len(args) > 0 {
		// Explicit files from command line
		for _, f := range args {
			data, err := os.ReadFile(f)
			if err != nil {
				return nil, false, fmt.Errorf("ralph: plan: read %s: %w", f, err)
			}
			inputs = append(inputs, plan.PlanInput{
				File:    filepath.Base(f),
				Content: data,
			})
		}
	} else if len(cfg.PlanInputs) > 0 {
		// Config-specified inputs
		for _, pi := range cfg.PlanInputs {
			absPath := filepath.Join(cfg.ProjectRoot, pi.File)
			data, err := os.ReadFile(absPath)
			if err != nil {
				if os.IsNotExist(err) {
					continue // skip missing files
				}
				return nil, false, fmt.Errorf("ralph: plan: read %s: %w", pi.File, err)
			}
			inputs = append(inputs, plan.PlanInput{
				File:    pi.File,
				Role:    pi.Role,
				Content: data,
			})
		}
	} else {
		// BMad autodiscovery
		for _, name := range bmadDefaultFiles {
			absPath := filepath.Join(cfg.ProjectRoot, "docs", name)
			data, err := os.ReadFile(absPath)
			if err != nil {
				if os.IsNotExist(err) {
					continue // skip missing files
				}
				return nil, false, fmt.Errorf("ralph: plan: read %s: %w", name, err)
			}
			inputs = append(inputs, plan.PlanInput{
				File:    name,
				Content: data,
			})
		}
	}

	// Determine single-doc mode
	singleDoc := false
	switch cfg.PlanMode {
	case "single":
		singleDoc = true
	case "bmad":
		singleDoc = false
	case "auto":
		singleDoc = len(inputs) <= 1
	}

	return inputs, singleDoc, nil
}

// exportedSymbolRe matches exported Go symbols: func, type, var, const starting with uppercase.
var exportedSymbolRe = regexp.MustCompile(`^(?:func|type|var|const)\s+([A-Z]\w*)`)

// extractCodeContext extracts code context from recent git commits.
// For Go files, it extracts exported symbols via regex.
// For non-Go files, it includes only file names.
// Output is trimmed to fit within budget characters.
// Returns empty string on git errors or empty diff (graceful degradation).
func extractCodeContext(cfg *config.Config, budget int) (string, error) {
	ctx := context.Background()
	cmd := exec.CommandContext(ctx, "git", "diff", "--name-only", "HEAD~1..HEAD")
	cmd.Dir = cfg.ProjectRoot
	// Story 32-0: stderr is captured into the buffer (truncated at
	// runner.MaxCapturedStderrSize) and then discarded — graceful degradation
	// preserved on git error (returns "" without surfacing details). Future
	// callers with logger access can reuse RunCommandCapture and emit
	// stderr_snippet at DEBUG level.
	output, _, _, err := runner.RunCommandCapture(ctx, cmd)
	if err != nil {
		// Graceful degradation: git failure is not fatal
		return "", nil
	}

	raw := strings.TrimSpace(string(output))
	if raw == "" {
		return "", nil
	}

	files := strings.Split(raw, "\n")
	var lines []string

	for _, f := range files {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}

		if strings.HasSuffix(f, ".go") {
			symbols := extractExportedSymbols(filepath.Join(cfg.ProjectRoot, f))
			if len(symbols) > 0 {
				lines = append(lines, fmt.Sprintf("- %s (exports: %s)", f, strings.Join(symbols, ", ")))
			} else {
				lines = append(lines, fmt.Sprintf("- %s", f))
			}
		} else {
			lines = append(lines, fmt.Sprintf("- %s", f))
		}
	}

	if len(lines) == 0 {
		return "", nil
	}

	header := "## Code Context from Wave\n\nCreated/modified files:\n"
	result := header + strings.Join(lines, "\n") + "\n"

	// Trim to budget by removing lines from the end
	for len(result) > budget && len(lines) > 1 {
		lines = lines[:len(lines)-1]
		result = header + strings.Join(lines, "\n") + "\n"
	}

	// If even a single line exceeds budget, truncate the string
	if len(result) > budget {
		result = result[:budget]
	}

	return result, nil
}

// RunnerFunc is a callback invoked after each wave completes generation and
// file writing. It receives the merged task content of all epics in the wave.
// In production this wraps runner.Runner.Execute; in tests it is a mock.
type RunnerFunc func(ctx context.Context, cfg *config.Config, tasksContent string) error

// Phase1Fn generates the epic-plan (Phase 1). It receives the same context
// and config used by the wave loop. Default: plan.RunEpicPlanOnly.
type Phase1Fn func(ctx context.Context, cfg *config.Config, opts plan.PlanOpts) error

// CodeContextFn extracts code context after a wave execution.
// Default: extractCodeContext.
type CodeContextFn func(cfg *config.Config, budget int) (string, error)

// GenerateWaveFn generates tasks for all epics in one wave.
// Default: plan.GenerateWave.
type GenerateWaveFn func(ctx context.Context, cfg *config.Config, opts plan.WaveOpts) (map[string]string, []plan.PhaseResult, error)

// TailReplanFn regenerates the epic plan after cascade skips.
// Returns new epic-plan bytes or error. Default: runTailReplan.
type TailReplanFn func(ctx context.Context, cfg *config.Config, epicPlanData []byte, completedEpics map[string]string, failedEpics []string, failureReasons map[string]string) ([]byte, error)

// replanTemplateData holds Stage 1 data for the replan prompt template.
type replanTemplateData struct {
	HasLearnings bool
	HasCodeState bool
}

// runTailReplan regenerates the epic plan after cascade-skipped epics.
// Calls session.Execute with cfg.RegenModel and the replan prompt.
// Returns new epic-plan bytes validated by plan.ParseEpicPlan.
func runTailReplan(ctx context.Context, cfg *config.Config, epicPlanData []byte, completedEpics map[string]string, failedEpics []string, failureReasons map[string]string) ([]byte, error) {
	// Gather learnings.
	learnings := buildKnowledgeSummary(cfg)

	// Gather code state.
	codeState, _ := extractCodeContext(cfg, codeContextBudget)

	// Build completed epics text.
	var completedBuf strings.Builder
	if len(completedEpics) == 0 {
		completedBuf.WriteString("(none)")
	} else {
		sortedIDs := make([]string, 0, len(completedEpics))
		for id := range completedEpics {
			sortedIDs = append(sortedIDs, id)
		}
		sort.Strings(sortedIDs)
		for _, id := range sortedIDs {
			fmt.Fprintf(&completedBuf, "- %s\n", id)
		}
	}

	// Build failed epics text.
	var failedBuf strings.Builder
	if len(failedEpics) == 0 {
		failedBuf.WriteString("(none)")
	} else {
		for _, id := range failedEpics {
			fmt.Fprintf(&failedBuf, "- %s\n", id)
		}
	}

	// Build failure reasons text.
	var reasonsBuf strings.Builder
	if len(failureReasons) == 0 {
		reasonsBuf.WriteString("(no details available)")
	} else {
		sortedIDs := make([]string, 0, len(failureReasons))
		for id := range failureReasons {
			sortedIDs = append(sortedIDs, id)
		}
		sort.Strings(sortedIDs)
		for _, id := range sortedIDs {
			fmt.Fprintf(&reasonsBuf, "- **%s**: %s\n", id, failureReasons[id])
		}
	}

	// Build template data (Stage 1 conditionals).
	td := replanTemplateData{
		HasLearnings: learnings != "",
		HasCodeState: codeState != "",
	}

	// Stage 1+2 via config.AssemblePrompt-like pattern.
	// We use text/template directly since replanTemplateData is not config.TemplateData.
	tmpl, tmplErr := template.New("replan").Option("missingkey=error").Parse(plan.ReplanPrompt())
	if tmplErr != nil {
		return nil, fmt.Errorf("ralph: interleaved: tail replan: parse template: %w", tmplErr)
	}

	var buf bytes.Buffer
	if execErr := tmpl.Execute(&buf, td); execErr != nil {
		return nil, fmt.Errorf("ralph: interleaved: tail replan: execute template: %w", execErr)
	}

	// Stage 2: string replacements.
	prompt := buf.String()
	replacements := map[string]string{
		"__EPIC_PLAN__":       string(epicPlanData),
		"__COMPLETED_EPICS__": completedBuf.String(),
		"__FAILED_EPICS__":    failedBuf.String(),
		"__FAILURE_REASONS__": reasonsBuf.String(),
	}
	if learnings != "" {
		replacements["__LEARNINGS__"] = learnings
	}
	if codeState != "" {
		replacements["__CODE_STATE__"] = codeState
	}

	keys := make([]string, 0, len(replacements))
	for k := range replacements {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		prompt = strings.ReplaceAll(prompt, k, replacements[k])
	}

	// Call session.Execute with RegenModel.
	opts := session.Options{
		Command:                    cfg.ClaudeCommand,
		Dir:                        cfg.ProjectRoot,
		Prompt:                     prompt,
		MaxTurns:                   5,
		Model:                      cfg.RegenModel,
		OutputJSON:                 true,
		DangerouslySkipPermissions: true,
	}

	raw, execErr := session.Execute(ctx, opts)
	if execErr != nil {
		return nil, fmt.Errorf("ralph: interleaved: tail replan: %w", execErr)
	}

	result, parseErr := session.ParseResult(raw, 0)
	if parseErr != nil {
		return nil, fmt.Errorf("ralph: interleaved: tail replan: parse result: %w", parseErr)
	}

	newData := []byte(strings.TrimSpace(result.Output))

	// Validate: must be parseable by ParseEpicPlan.
	if _, _, valErr := plan.ParseEpicPlan(newData); valErr != nil {
		return nil, fmt.Errorf("ralph: interleaved: tail replan: invalid output: %w", valErr)
	}

	return newData, nil
}

// makeRunnerFunc returns a production RunnerFunc that writes merged task content
// to sprint-tasks.md and executes the runner loop.
func makeRunnerFunc() RunnerFunc {
	return func(ctx context.Context, cfg *config.Config, tasksContent string) error {
		tasksPath := filepath.Join(cfg.ProjectRoot, cfg.PlanOutputPath)
		// Preserve [x] status from existing file on restart.
		existing, readErr := os.ReadFile(tasksPath)
		if readErr == nil && len(existing) > 0 {
			tasksContent = runner.SmartMergeStatus(string(existing), tasksContent)
		}
		if err := os.WriteFile(tasksPath, []byte(tasksContent), 0644); err != nil {
			return fmt.Errorf("ralph: interleaved: write tasks: %w", err)
		}
		_, err := runner.Run(ctx, cfg)
		return err
	}
}

// WaveFailureAction represents the user's choice when a wave fails.
type WaveFailureAction string

const (
	// ActionRetry retries the failed wave.
	ActionRetry WaveFailureAction = "retry"
	// ActionSkip skips the failed wave and proceeds to the next.
	ActionSkip WaveFailureAction = "skip"
	// ActionAbort aborts the entire interleaved run.
	ActionAbort WaveFailureAction = "abort"
)

// interleavedOpts configures the interleaved wave loop.
type interleavedOpts struct {
	Inputs         []plan.PlanInput
	OutputDir      string
	Stack          string
	NoReview       bool
	NoInteractive  bool
	MaxRetries     int
	MaxWaves       int // 0 = all waves; N = stop after N waves per run
	RunID          string
	RunnerFn       RunnerFunc
	Phase1Fn       Phase1Fn       // nil → plan.RunEpicPlanOnly
	CodeContextFn  CodeContextFn  // nil → extractCodeContext
	GenerateWaveFn GenerateWaveFn // nil → plan.GenerateWave
	ProgressWriter io.Writer
	StdinReader    io.Reader           // nil → os.Stdin
	SleepFn        func(time.Duration) // nil → time.Sleep; injectable for testable backoff (Story 25.3)
	TailReplanFn   TailReplanFn        // nil → runTailReplan; injectable for testing (Story 25.4)
}

// codeContextBudget is the character limit for extractCodeContext output.
const codeContextBudget = 4000

// promptWaveFailure displays an interactive R/S/A menu for wave failure handling.
// Returns the user's chosen action. On EOF, returns ActionAbort.
func promptWaveFailure(pw io.Writer, reader io.Reader, waveNum int, waveErr error) WaveFailureAction {
	fmt.Fprintf(pw, "[wave %d] Ошибка: %v\n[R]etry / [S]kip / [A]bort? ", waveNum, waveErr)
	// Story 32-4 audit: stdlib default 64 KB scanner buffer is sufficient
	// for the R/S/A menu — single-character user input. No Buffer expansion
	// needed (unlike runner.DetectEnvIssues which parses JSONL).
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		switch strings.ToLower(strings.TrimSpace(scanner.Text())) {
		case "r":
			return ActionRetry
		case "s":
			return ActionSkip
		case "a":
			return ActionAbort
		}
		fmt.Fprint(pw, "[R]etry / [S]kip / [A]bort? ")
	}
	return ActionAbort // EOF = abort
}

// createWaveTag creates a git tag marking a successful wave completion.
// Tag format: ralph-{runID}-wave-{N}-complete.
// Failure is non-fatal: logged as warning. Story 32-0: stderr from
// `git tag` (e.g., "fatal: tag '...' already exists") is captured via
// runner.RunCommandCapture and included in the WARN message — previously
// callers saw only `exit status 1`.
func createWaveTag(pw io.Writer, projectRoot, runID string, waveNum int) {
	tagName := fmt.Sprintf("ralph-%s-wave-%d-complete", runID, waveNum)
	cmd := exec.Command("git", "tag", tagName)
	cmd.Dir = projectRoot
	_, stderr, _, err := runner.RunCommandCapture(context.Background(), cmd)
	if err != nil {
		trimmed := strings.TrimSpace(string(stderr))
		if trimmed != "" {
			fmt.Fprintf(pw, "[wave %d] warning: git tag %q failed: %v: %s\n", waveNum, tagName, err, trimmed)
		} else {
			fmt.Fprintf(pw, "[wave %d] warning: git tag %q failed: %v\n", waveNum, tagName, err)
		}
	}
}

// interleavedStatePath returns the state file path for crash recovery.
func interleavedStatePath(projectRoot, outputDir string) string {
	return filepath.Join(projectRoot, outputDir, ".ralph-interleaved-state.json")
}

// runInterleaved orchestrates plan->execute->plan cycles with a frozen epic-plan.
// Phase 1 generates the epic-plan via plan.Run (reuse existing batch flow).
// Then TopoSort yields waves; each wave: GenerateWave -> write files -> RunnerFunc.
func runInterleaved(ctx context.Context, cfg *config.Config, opts interleavedOpts) error {
	pw := opts.ProgressWriter
	if pw == nil {
		pw = os.Stderr
	}
	stdinReader := opts.StdinReader
	if stdinReader == nil {
		stdinReader = os.Stdin
	}
	runID := opts.RunID
	if runID == "" {
		runID = generateRunID()
	}

	statePath := interleavedStatePath(cfg.ProjectRoot, opts.OutputDir)

	// Crash recovery: check for existing state.
	var resumeWave int
	existingState, stateErr := plan.LoadState(statePath)
	if stateErr == nil && existingState.Status == "in-progress" {
		resumeWave = existingState.Wave
		runID = existingState.RunID
		fmt.Fprintf(pw, "[recovery] Найдено состояние: волна %d, продолжаем с волны %d\n", existingState.Wave, resumeWave)
	} else if stateErr != nil && !errors.Is(stateErr, os.ErrNotExist) {
		return fmt.Errorf("ralph: interleaved: load state: %w", stateErr)
	}

	// Phase 1: generate epic-plan via plan.RunEpicPlanOnly (or injected Phase1Fn).
	// Skip Phase 1 if resuming from crash (epic-plan already exists).
	if resumeWave == 0 {
		phase1 := opts.Phase1Fn
		if phase1 == nil {
			phase1 = plan.RunEpicPlanOnly
		}
		planOpts := plan.PlanOpts{
			Inputs:     opts.Inputs,
			Stack:      opts.Stack,
			NoReview:   opts.NoReview,
			MaxRetries: opts.MaxRetries,
		}
		if err := phase1(ctx, cfg, planOpts); err != nil {
			return fmt.Errorf("ralph: interleaved: phase 1: %w", err)
		}
	}

	// Read and parse epic-plan.md.
	epicPlanPath := filepath.Join(cfg.ProjectRoot, "epic-plan.md")
	epicPlanData, err := os.ReadFile(epicPlanPath)
	if err != nil {
		return fmt.Errorf("ralph: interleaved: read epic plan: %w", err)
	}

	epicPlan, dag, err := plan.ParseEpicPlan(epicPlanData)
	if err != nil {
		return fmt.Errorf("ralph: interleaved: parse epic plan: %w", err)
	}

	waves, err := plan.TopoSort(dag)
	if err != nil {
		return fmt.Errorf("ralph: interleaved: toposort: %w", err)
	}

	// Extract epic bodies from the full epic-plan content.
	epicBodies := plan.ExtractEpicBodies(string(epicPlanData))

	completedEpics := make(map[string]string)
	var codeContext string
	var knowledgeSummary string

	// Build knowledge summary if bridge enabled.
	if cfg.PlanKnowledgeBridgeEnabled {
		knowledgeSummary = buildKnowledgeSummary(cfg)
	}

	// Track epic numbering across waves for filenames.
	epicNumber := make(map[string]int, len(epicPlan.Epics))
	num := 1
	for _, wave := range waves {
		for _, epicID := range wave {
			epicNumber[epicID] = num
			num++
		}
	}

	genWave := opts.GenerateWaveFn
	if genWave == nil {
		genWave = plan.GenerateWave
	}
	ccFn := opts.CodeContextFn
	if ccFn == nil {
		ccFn = extractCodeContext
	}
	sleepFn := opts.SleepFn
	if sleepFn == nil {
		sleepFn = time.Sleep
	}

	// Populate completedEpics from recovery state.
	if resumeWave > 0 && existingState != nil {
		for _, id := range existingState.Completed {
			completedEpics[id] = "(recovered)"
		}
	}

	waveResults := make(map[string]string) // epicID → "done"|"skipped"|"skipped-cascade"
	// Restore wave results from recovery state to avoid losing completed wave info.
	if resumeWave > 0 && existingState != nil && existingState.WaveResults != nil {
		for k, v := range existingState.WaveResults {
			waveResults[k] = v
		}
	}
	skippedWaves := 0
	wavesExecuted := 0                        // waves executed in this run (for MaxWaves limit)
	failureReasons := make(map[string]string) // epicID → error message (for tail replan context)

	tailReplanFn := opts.TailReplanFn
	if tailReplanFn == nil {
		tailReplanFn = runTailReplan
	}
	tailReplanDone := false

	for tailAttempt := 0; tailAttempt < cfg.TailReplanMax+1; tailAttempt++ {

		for waveIdx, waveEpics := range waves {
			waveNum := waveIdx + 1

			// Resume logic: skip only waves that fully completed ("done").
			// Waves that were "skipped" (ErrMaxRetries) or never recorded are retried.
			if waveNum <= resumeWave {
				if existingState != nil && waveFullyDone(waveEpics, existingState.WaveResults) {
					fmt.Fprintf(pw, "\n[wave-%d] === Пропуск (восстановление, завершена) ===\n", waveNum)
					continue
				}
				fmt.Fprintf(pw, "\n[wave-%d] === Повтор (была пропущена или прервана) ===\n", waveNum)
				// Fall through to re-execute this wave.
			}

			// Declare variables before goto target to avoid "jumps over declaration" error.
			var activeEpics []string
			var results map[string]string
			var cacheHit bool
			var currentPlanHash, currentCompletedHash string
			var state *plan.EpicState

			// Story 25.2 AC-4: filter out cascade-skipped epics before execution.
			// Note: "skipped" epics are retried on resume (waveFullyDone returns false).
			// Only "skipped-cascade" epics are excluded — they depend on a failed prerequisite.
			for _, epicID := range waveEpics {
				if waveResults[epicID] == "skipped-cascade" {
					fmt.Fprintf(pw, "[wave-%d] skipping %s (cascade-skipped)\n", waveNum, epicID)
				} else {
					activeEpics = append(activeEpics, epicID)
				}
			}
			if len(activeEpics) == 0 {
				fmt.Fprintf(pw, "\n[wave-%d] === Все эпики пропущены, переход к следующей волне ===\n", waveNum)
				goto waveEnd
			}

			// Save state before wave (AC-6.6.4).
			state = &plan.EpicState{
				Version:       1,
				Wave:          waveNum,
				Completed:     keysFromMap(completedEpics),
				Status:        "in-progress",
				WaveResults:   copyMap(waveResults),
				RunID:         runID,
				EpicPlanHash:  epicPlanHash(epicPlanData),
				CompletedHash: completedEpicsHash(completedEpics),
			}
			if saveErr := plan.SaveState(statePath, state); saveErr != nil {
				fmt.Fprintf(pw, "[wave-%d] warning: save state: %v\n", waveNum, saveErr)
			}

			fmt.Fprintf(pw, "\n[wave-%d] === Генерация волны %d/%d (%d эпиков) ===\n",
				waveNum, waveNum, len(waves), len(activeEpics))

			// Cache check: reuse existing epic files if epic-plan and completed epics unchanged.
			currentPlanHash = epicPlanHash(epicPlanData)
			currentCompletedHash = completedEpicsHash(completedEpics)

			cacheHit = false

			if existingState != nil &&
				existingState.EpicPlanHash == currentPlanHash &&
				existingState.CompletedHash == currentCompletedHash {
				cached, ok := loadCachedWaveTasks(cfg.ProjectRoot, opts.OutputDir, activeEpics, epicNumber)
				if ok {
					results = cached
					cacheHit = true
					fmt.Fprintf(pw, "[wave-%d] Кеш: задачи загружены из файлов (%d эпиков)\n",
						waveNum, len(results))
				}
			}

			if !cacheHit {
				// Cache miss: clean stale files for THIS wave only before regeneration.
				for _, epicID := range activeEpics {
					n := epicNumber[epicID]
					staleFile := filepath.Join(cfg.ProjectRoot, opts.OutputDir,
						fmt.Sprintf("epic-%d-%s.md", n, epicID))
					os.Remove(staleFile) // best-effort
				}

				// Story 25.3: retry genWave with exponential backoff on transient errors.
				var lastGenErr error
				maxAttempts := opts.MaxRetries + 1 // MaxRetries = additional retries beyond initial attempt
				if maxAttempts < 1 {
					maxAttempts = 1
				}
				for attempt := 0; attempt < maxAttempts; attempt++ {
					if attempt > 0 {
						backoff := time.Duration(1<<uint(attempt-1)) * time.Second
						fmt.Fprintf(pw, "[wave-%d] GenWave retry %d/%d, backoff %v\n", waveNum, attempt, opts.MaxRetries, backoff)
						sleepFn(backoff)
						if ctx.Err() != nil {
							return fmt.Errorf("ralph: interleaved: wave %d: context cancelled during retry: %w", waveNum, ctx.Err())
						}
					}
					var genErr error
					results, _, genErr = genWave(ctx, cfg, plan.WaveOpts{
						Inputs:             opts.Inputs,
						EpicPlan:           epicPlan,
						EpicBodies:         epicBodies,
						WaveEpics:          activeEpics,
						WaveNumber:         waveNum,
						CompletedEpics:     completedEpics,
						CodeContextSummary: codeContext,
						KnowledgeSummary:   knowledgeSummary,
						Stack:              opts.Stack,
						OutputDir:          opts.OutputDir,
						MaxRetries:         opts.MaxRetries,
						NoReview:           opts.NoReview,
						ProgressWriter:     pw,
					})
					if genErr == nil {
						lastGenErr = nil
						break
					}
					lastGenErr = genErr
				}
				if lastGenErr != nil {
					return fmt.Errorf("ralph: interleaved: wave %d: %w", waveNum, lastGenErr)
				}
			}

			// Write per-epic files (AC-6.5.3).
			for epicID, content := range results {
				n := epicNumber[epicID]
				filename := fmt.Sprintf("epic-%d-%s.md", n, epicID)
				absPath := filepath.Join(cfg.ProjectRoot, opts.OutputDir, filename)
				if wErr := os.MkdirAll(filepath.Dir(absPath), 0755); wErr != nil {
					return fmt.Errorf("ralph: interleaved: mkdir: %w", wErr)
				}
				if wErr := os.WriteFile(absPath, []byte(content), 0644); wErr != nil {
					return fmt.Errorf("ralph: interleaved: write %s: %w", filename, wErr)
				}
				fmt.Fprintf(pw, "[wave-%d] %s записан (%d байт)\n", waveNum, filename, len(content))
			}

			// Execute wave via RunnerFunc (AC-6.5.4).
			if opts.RunnerFn != nil {
				merged := mergeWaveContent(results)
			runnerRetry:
				if runErr := opts.RunnerFn(ctx, cfg, merged); runErr != nil {
					// Partial run: some tasks exhausted review retries but the runner
					// still exited cleanly. Mark epics as "partial" so they are retried
					// on the next run rather than silently accepted as done.
					if errors.Is(runErr, config.ErrIncompleteRun) {
						fmt.Fprintf(pw, "[wave %d] частично выполнен: некоторые задачи не прошли ревью, будут повторены\n", waveNum)
						for _, epicID := range activeEpics {
							waveResults[epicID] = "partial"
						}
						goto waveEnd
					}
					// Wave failure handling (AC-6.6.1, AC-6.6.2).
					if opts.NoInteractive {
						// Auto-skip in non-interactive mode (AC-6.6.2).
						fmt.Fprintf(pw, "[wave %d] skipped: %v\n", waveNum, runErr)
						for _, epicID := range activeEpics {
							waveResults[epicID] = "skipped"
							failureReasons[epicID] = runErr.Error()
						}
						skippedWaves++
						goto waveEnd
					}
					// Interactive R/S/A menu (AC-6.6.1).
					action := promptWaveFailure(pw, stdinReader, waveNum, runErr)
					switch action {
					case ActionRetry:
						goto runnerRetry
					case ActionSkip:
						fmt.Fprintf(pw, "[wave %d] skipped: %v\n", waveNum, runErr)
						for _, epicID := range activeEpics {
							waveResults[epicID] = "skipped"
							failureReasons[epicID] = runErr.Error()
						}
						skippedWaves++
						goto waveEnd
					case ActionAbort:
						// AC-6.6.5: abort → exit code 3 (context.Canceled).
						return fmt.Errorf("ralph: interleaved: user aborted at wave %d: %w", waveNum, context.Canceled)
					}
				}
			}

			// Mark epics as done in wave results (only active, not pre-skipped).
			for _, epicID := range activeEpics {
				waveResults[epicID] = "done"
			}

			// Update completed epics for next wave's dependency context.
			for epicID, content := range results {
				completedEpics[epicID] = content
			}

			// Create git tag after successful wave (AC-6.6.3).
			createWaveTag(pw, cfg.ProjectRoot, runID, waveNum)

		waveEnd:
			// Story 25.2 AC-1: cascade skip for each skipped epic in this wave.
			for _, epicID := range waveEpics {
				if waveResults[epicID] != "skipped" {
					continue
				}
				cascaded := plan.CascadeSkip(dag, epicID)
				for _, cID := range cascaded {
					if waveResults[cID] == "" || waveResults[cID] == "skipped-cascade" {
						waveResults[cID] = "skipped-cascade"                                   // AC-2, AC-5
						fmt.Fprintf(pw, "[cascade] skip %s because %s skipped\n", cID, epicID) // AC-3
					}
				}
			}

			// Save state after wave (AC-6.6.4).
			state = &plan.EpicState{
				Version:       1,
				Wave:          waveNum,
				Completed:     keysFromMap(completedEpics),
				Status:        "in-progress",
				WaveResults:   copyMap(waveResults),
				RunID:         runID,
				EpicPlanHash:  epicPlanHash(epicPlanData),
				CompletedHash: completedEpicsHash(completedEpics),
			}
			if saveErr := plan.SaveState(statePath, state); saveErr != nil {
				fmt.Fprintf(pw, "[wave-%d] warning: save state: %v\n", waveNum, saveErr)
			}

			// Extract code context for next wave (graceful degradation).
			codeContext, _ = ccFn(cfg, codeContextBudget)

			// Update knowledge summary for next wave.
			if cfg.PlanKnowledgeBridgeEnabled {
				knowledgeSummary = buildKnowledgeSummary(cfg)
			}

			// MaxWaves limit: stop after N waves per run, preserve state for next run.
			wavesExecuted++
			if opts.MaxWaves > 0 && wavesExecuted >= opts.MaxWaves {
				fmt.Fprintf(pw, "\n[interleaved] Лимит волн достигнут (%d/%d). Запустите снова для следующих волн.\n",
					wavesExecuted, len(waves))
				return nil // state file preserved (not deleted) — next run resumes
			}
		} // end inner wave loop

		// Story 25.4: check for cascade-skipped epics → tail replan trigger.
		hasCascadeSkip := false
		var failedEpicIDs []string
		for epicID, status := range waveResults {
			if status == "skipped-cascade" {
				hasCascadeSkip = true
			}
			if status == "skipped" {
				failedEpicIDs = append(failedEpicIDs, epicID)
			}
		}
		sort.Strings(failedEpicIDs)

		if !hasCascadeSkip || tailReplanDone || tailAttempt >= cfg.TailReplanMax {
			break // normal completion or tail replan exhausted
		}

		// Step 4: Tail replan — regenerate remaining epic plan.
		fmt.Fprintf(pw, "\n[tail-replan] Обнаружены каскадно-пропущенные эпики, перепланирование (попытка %d/%d)...\n",
			tailAttempt+1, cfg.TailReplanMax)

		newEpicPlanData, replanErr := tailReplanFn(ctx, cfg, epicPlanData, completedEpics, failedEpicIDs, failureReasons)
		if replanErr != nil {
			fmt.Fprintf(pw, "[tail-replan] ошибка: %v\n", replanErr)
			break // fall through to existing partial/success exit logic
		}

		tailReplanDone = true

		// Rebuild from new plan.
		epicPlanData = newEpicPlanData
		var parseErr error
		epicPlan, dag, parseErr = plan.ParseEpicPlan(newEpicPlanData)
		if parseErr != nil {
			fmt.Fprintf(pw, "[tail-replan] ошибка разбора нового плана: %v\n", parseErr)
			break
		}
		var topoErr error
		waves, topoErr = plan.TopoSort(dag)
		if topoErr != nil {
			fmt.Fprintf(pw, "[tail-replan] ошибка сортировки: %v\n", topoErr)
			break
		}
		epicBodies = plan.ExtractEpicBodies(string(newEpicPlanData))

		// Rebuild epicNumber from new waves.
		epicNumber = make(map[string]int, len(epicPlan.Epics))
		num := 1
		for _, wave := range waves {
			for _, epicID := range wave {
				epicNumber[epicID] = num
				num++
			}
		}

		// Remove stale cached epic files.
		stalePattern := filepath.Join(cfg.ProjectRoot, opts.OutputDir, "epic-*.md")
		staleFiles, _ := filepath.Glob(stalePattern)
		for _, sf := range staleFiles {
			os.Remove(sf) // best-effort
		}

		// Reset waveResults: keep "done" entries, remove skipped/cascade.
		for epicID, status := range waveResults {
			if status != "done" {
				delete(waveResults, epicID)
			}
		}
		// Reset failure reasons for fresh tracking.
		failureReasons = make(map[string]string)
		skippedWaves = 0
		wavesExecuted = 0
		resumeWave = 0 // new plan starts from wave 1 — don't skip waves from previous plan

		// Write new epic-plan.md to disk.
		epicPlanPath := filepath.Join(cfg.ProjectRoot, "epic-plan.md")
		if writeErr := os.WriteFile(epicPlanPath, newEpicPlanData, 0644); writeErr != nil {
			fmt.Fprintf(pw, "[tail-replan] ошибка записи: %v\n", writeErr)
			break
		}

		// Save state with new plan hash and wave 0.
		state := &plan.EpicState{
			Version:       1,
			Wave:          0,
			Completed:     keysFromMap(completedEpics),
			Status:        "in-progress",
			WaveResults:   copyMap(waveResults),
			RunID:         runID,
			EpicPlanHash:  epicPlanHash(epicPlanData),
			CompletedHash: completedEpicsHash(completedEpics),
		}
		if saveErr := plan.SaveState(statePath, state); saveErr != nil {
			fmt.Fprintf(pw, "[tail-replan] warning: save state: %v\n", saveErr)
		}

		fmt.Fprintf(pw, "[tail-replan] Новый план: %d эпиков, %d волн\n", len(epicPlan.Epics), len(waves))

	} // end outer tail replan loop

	if skippedWaves > 0 {
		// Partial success: some waves skipped (AC-6.6.2).
		// State file PRESERVED — next run can resume skipped waves.
		fmt.Fprintf(pw, "\n[interleaved] %d/%d волн завершены, %d пропущены\n",
			len(waves)-skippedWaves, len(waves), skippedWaves)
		return &config.ExitCodeError{
			Code:    exitPartial,
			Message: fmt.Sprintf("%d waves skipped", skippedWaves),
		}
	}

	// Partial completion: some tasks exhausted review retries (ErrIncompleteRun path).
	// State file is already saved with "partial" status — preserve it so the next
	// run re-executes only the incomplete waves.
	hasPartial := false
	for _, status := range waveResults {
		if status == "partial" {
			hasPartial = true
			break
		}
	}
	if hasPartial {
		fmt.Fprintf(pw, "\n[interleaved] Часть эпиков выполнена частично. Запустите снова для повторения.\n")
		return nil
	}

	// Full success: all waves done — delete state file (AC-6.6.4).
	os.Remove(statePath)

	fmt.Fprintf(pw, "\n[interleaved] Все %d волн завершены\n", len(waves))
	return nil
}

// waveFullyDone reports whether all epics in a wave completed successfully ("done").
// Returns false if any epic has a non-"done" result ("skipped", "skipped-cascade",
// "partial", unexpected, or missing). Used by resume logic to distinguish crash-recovery
// (wave fully done → skip) from partial/skipped waves (wave not done → retry).
func waveFullyDone(epicIDs []string, results map[string]string) bool {
	for _, id := range epicIDs {
		if results[id] != "done" {
			return false
		}
	}
	return true
}

// keysFromMap returns sorted keys from a string-keyed map.
func keysFromMap(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// copyMap returns a shallow copy of a string-string map.
func copyMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	c := make(map[string]string, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}

// mergeWaveContent merges per-epic task content into a single string,
// sorted by epic ID for deterministic output.
func mergeWaveContent(results map[string]string) string {
	ids := make([]string, 0, len(results))
	for id := range results {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	var parts []string
	for _, id := range ids {
		parts = append(parts, results[id])
	}
	return strings.Join(parts, "\n\n---\n\n")
}

// buildKnowledgeSummary reads knowledge files and returns a summary string
// for injection into GenerateEpicTasksPrompt via KnowledgeSummary.
func buildKnowledgeSummary(cfg *config.Config) string {
	replacements, _, err := knowledge.BuildKnowledgeReplacements(cfg.ProjectRoot, cfg, nil)
	if err != nil {
		return ""
	}

	var parts []string
	if v := replacements["__LEARNINGS_CONTENT__"]; v != "" {
		parts = append(parts, v)
	}
	if v := replacements["__RALPH_KNOWLEDGE__"]; v != "" {
		parts = append(parts, v)
	}
	return strings.Join(parts, "\n\n")
}

// extractExportedSymbols reads a Go file and returns exported symbol names.
func extractExportedSymbols(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	var symbols []string
	seen := make(map[string]bool)
	for _, line := range strings.Split(string(data), "\n") {
		matches := exportedSymbolRe.FindStringSubmatch(line)
		if len(matches) >= 2 {
			name := matches[1]
			if !seen[name] {
				seen[name] = true
				symbols = append(symbols, name)
			}
		}
	}
	return symbols
}

// epicPlanHash returns first 12 hex chars of SHA-256 of epic-plan content.
func epicPlanHash(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])[:12]
}

// completedEpicsHash returns first 12 hex chars of SHA-256 of sorted
// completed epic IDs joined by comma.
func completedEpicsHash(completed map[string]string) string {
	keys := make([]string, 0, len(completed))
	for k := range completed {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.Sum256([]byte(strings.Join(keys, ",")))
	return hex.EncodeToString(h[:])[:12]
}

// loadCachedWaveTasks checks if per-epic task files exist, are non-empty,
// and contain task markers. Returns (results, true) on full cache hit,
// (nil, false) on any miss.
func loadCachedWaveTasks(
	projectRoot, outputDir string,
	waveEpics []string,
	epicNumber map[string]int,
) (map[string]string, bool) {
	results := make(map[string]string, len(waveEpics))
	for _, epicID := range waveEpics {
		n := epicNumber[epicID]
		filename := fmt.Sprintf("epic-%d-%s.md", n, epicID)
		absPath := filepath.Join(projectRoot, outputDir, filename)
		data, err := os.ReadFile(absPath)
		if err != nil {
			return nil, false
		}
		content := string(data)
		if len(strings.TrimSpace(content)) == 0 {
			return nil, false // empty file (interrupted write)
		}
		if !strings.Contains(content, "- [ ]") && !strings.Contains(content, "- [x]") {
			return nil, false // no task markers (corrupted file)
		}
		results[epicID] = content
	}
	return results, true
}
