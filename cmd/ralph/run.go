package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bmad-ralph/bmad-ralph/config"
	"github.com/bmad-ralph/bmad-ralph/plan"
	"github.com/bmad-ralph/bmad-ralph/runner"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
)

var runCmd = &cobra.Command{
	Use:   "run [file...]",
	Short: "Plan + execute sprint tasks (interleaved mode)",
	Long: `Run generates a sprint plan from input documents, then executes each
wave of tasks via the execute → review loop.

Without arguments, autodiscovers BMad files in docs/ directory.
Use --no-plan to skip planning and execute sprint-tasks.md directly.`,
	Args: cobra.ArbitraryArgs,
	RunE: runRun,
}

func init() {
	runCmd.Flags().Int("max-turns", 0, "Max turns per Claude session (0 = use config/default)")
	runCmd.Flags().Bool("gates", false, "Enable human gates")
	runCmd.Flags().Int("every", 0, "Checkpoint gate every N tasks (0 = off)")
	runCmd.Flags().String("model", "", "Override Claude model for execute")
	runCmd.Flags().Bool("always-extract", false, "Extract knowledge after every execute")
	runCmd.Flags().Bool("serena-sync", false, "Enable Serena memory sync after run")
	runCmd.Flags().Bool("epics", false, "Execute epics in wave order from epic_plan.md")
	runCmd.Flags().Bool("no-plan", false, "Skip planning phase, execute sprint-tasks.md directly")
	runCmd.Flags().String("stack", "", "Technology stack for planning (go, typescript, python, java, rust)")
	runCmd.Flags().Bool("no-review", false, "Skip AI review of generated plan")
	runCmd.Flags().Bool("no-interactive", false, "Disable interactive prompts during planning")
	runCmd.Flags().Int("max-waves", 0, "Stop after N planning waves (0 = all)")
}
func runRun(cmd *cobra.Command, args []string) error {
	flags := buildCLIFlags(cmd)
	cfg, err := config.Load(flags)
	if err != nil {
		return fmt.Errorf("ralph: load config: %w", err)
	}

	// Epic orchestration mode.
	if epics, _ := cmd.Flags().GetBool("epics"); epics {
		return runEpics(cmd, cfg)
	}

	// --no-plan: legacy pure-execution mode (no planning step).
	if noPlan, _ := cmd.Flags().GetBool("no-plan"); noPlan {
		cfg.RunID = generateRunID()
		metrics, runErr := runner.Run(cmd.Context(), cfg)
		if metrics != nil {
			writeRunReport(cfg, metrics)
			fmt.Fprintln(cmd.OutOrStdout(), formatSummary(metrics, cfg))
		}
		return runErr
	}

	// Default: interleaved plan+execute mode.
	inputs, singleDoc, err := discoverInputs(cfg, args)
	if err != nil {
		return err
	}
	if len(inputs) == 0 {
		return fmt.Errorf("ralph: run: no input files found")
	}
	for i := range inputs {
		inputs[i].Role = plan.ResolveRole(inputs[i].File, inputs[i].Role, singleDoc)
	}

	outputPath := resolveOutputPath(cmd, cfg)
	stack := resolveStack(cmd, cfg)
	noReview := resolveNoReview(cmd)

	noInteractive := cfg.PlanNoInteractive
	if cmd.Flags().Changed("no-interactive") {
		noInteractive, _ = cmd.Flags().GetBool("no-interactive")
	}

	maxWaves := cfg.PlanMaxWaves
	if cmd.Flags().Changed("max-waves") {
		maxWaves, _ = cmd.Flags().GetInt("max-waves")
	}

	return runInterleaved(cmd.Context(), cfg, interleavedOpts{
		Inputs:        inputs,
		OutputDir:     filepath.Dir(outputPath),
		Stack:         stack,
		NoReview:      noReview,
		NoInteractive: noInteractive,
		MaxRetries:    cfg.PlanMaxRetries,
		MaxWaves:      maxWaves,
		RunnerFn:      makeRunnerFunc(),
	})
}

// writeRunReport writes the JSON run report to logDir. Errors are non-fatal (AC6).
func writeRunReport(cfg *config.Config, m *runner.RunMetrics) {
	jsonBytes, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "WARNING: failed to marshal run report: %v\n", err)
		return
	}
	dir := filepath.Join(cfg.ProjectRoot, cfg.LogDir)
	if err := os.MkdirAll(dir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "WARNING: failed to create log directory: %v\n", err)
		return
	}
	path := filepath.Join(dir, fmt.Sprintf("ralph-run-%s.json", cfg.RunID))
	if err := os.WriteFile(path, jsonBytes, 0644); err != nil {
		fmt.Fprintf(os.Stderr, "WARNING: failed to write run report: %v\n", err)
	}
}

// formatSummary returns a 4-5 line text summary of the run for stdout (AC3, AC4).
// Line 4 (Serena sync) is present only when SerenaSync metrics are populated.
func formatSummary(m *runner.RunMetrics, cfg *config.Config) string {
	totalTasks := m.TasksCompleted + m.TasksFailed + m.TasksSkipped
	dur := time.Duration(m.DurationMs) * time.Millisecond
	minutes := int(dur.Minutes())
	seconds := int(dur.Seconds()) % 60

	// Line 1: task counts
	green := color.New(color.FgGreen).SprintFunc()
	line1 := green(fmt.Sprintf("Run complete: %d tasks (%d completed, %d skipped, %d failed)",
		totalTasks, m.TasksCompleted, m.TasksSkipped, m.TasksFailed))
	// Line 2: duration, cost, tokens
	var costStr, tokenStr string
	if m.CostUSD == 0 && m.InputTokens == 0 {
		costStr = "N/A"
		tokenStr = "N/A"
	} else {
		costStr = fmt.Sprintf("$%.2f", m.CostUSD)
		tokenStr = fmt.Sprintf("%s in / %s out", formatTokens(m.InputTokens), formatTokens(m.OutputTokens))
	}
	line2 := fmt.Sprintf("Duration: %dm %ds | Cost: %s | Tokens: %s", minutes, seconds, costStr, tokenStr)

	// Line 3: reviews
	var reviewCycles, totalFindings int
	var high, medium, low int
	for _, t := range m.Tasks {
		if len(t.Findings) > 0 || t.Gate != nil {
			reviewCycles++
			if len(t.Findings) > 0 {
				for _, f := range t.Findings {
					totalFindings++
					switch strings.ToUpper(f.Severity) {
					case "HIGH", "CRITICAL":
						high++
					case "MEDIUM":
						medium++
					default:
						low++
					}
				}
			}
		}
	}
	line3 := fmt.Sprintf("Reviews: %d cycles, %d findings (%dh/%dm/%dl)", reviewCycles, totalFindings, high, medium, low)

	// Line 4: context window metrics (FR90)
	contextText := fmt.Sprintf("Context: max %.1f%% fill, %d compactions", m.MaxContextFillPct, m.TotalCompactions)
	yellow := color.New(color.FgYellow).SprintFunc()
	red := color.New(color.FgRed).SprintFunc()
	if m.MaxContextFillPct > float64(cfg.ContextCriticalPct) {
		contextText += " [!]"
		contextText = red(contextText)
	} else if m.TotalCompactions > 0 {
		contextText += " [!]"
		contextText = yellow(contextText)
	}
	line4 := contextText

	// Line 5 (conditional): Serena sync
	var syncLine string
	if m.SerenaSync != nil {
		sm := m.SerenaSync
		syncLine = fmt.Sprintf("\nSerena sync: %s ($%.2f, %ds)", sm.Status, sm.CostUSD, sm.DurationMs/1000)
	}

	// Line 6: report path
	reportPath := filepath.Join(cfg.LogDir, fmt.Sprintf("ralph-run-%s.json", cfg.RunID))
	line6 := fmt.Sprintf("Report: %s", reportPath)
	return fmt.Sprintf("%s\n%s\n%s\n%s%s\n%s", line1, line2, line3, line4, syncLine, line6)
}

// formatTokens formats a token count for display: exact for <1000, "XK" for thousands, "X.XM" for millions.
func formatTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1000:
		k := float64(n) / 1000
		if k == float64(int(k)) && k >= 10 {
			return fmt.Sprintf("%dK", int(k))
		}
		return fmt.Sprintf("%.1fK", k)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// generateRunID returns a UUID v4 string (xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx).
// Uses crypto/rand for secure random bytes.
func generateRunID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])      // crypto/rand.Read always returns len(p), nil on supported platforms
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant 10
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// runEpics orchestrates epic execution in wave order from epic_plan.md.
// It reads the epic plan, topologically sorts dependencies, recovers state,
// and executes each epic sequentially via runner.Run.
func runEpics(cmd *cobra.Command, cfg *config.Config) error {
	ctx := cmd.Context()

	// Read epic_plan.md.
	epicPlanPath := filepath.Join(cfg.ProjectRoot, "docs", "epic_plan.md")
	content, err := os.ReadFile(epicPlanPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &config.ExitCodeError{Code: exitFatal, Message: "ralph: run epics: epic_plan.md not found: run `ralph plan` first"}
		}
		return fmt.Errorf("ralph: run epics: read epic plan: %w", err)
	}

	_, dag, err := plan.ParseEpicPlan(content)
	if err != nil {
		return fmt.Errorf("ralph: run epics: parse epic plan: %w", err)
	}

	waves, err := plan.TopoSort(dag)
	if err != nil {
		return fmt.Errorf("ralph: run epics: toposort: %w", err)
	}

	// Collect all epic IDs in wave order for scan fallback.
	var allEpicIDs []string
	for _, wave := range waves {
		allEpicIDs = append(allEpicIDs, wave...)
	}

	// State recovery.
	statePath := filepath.Join(cfg.ProjectRoot, "docs", "epic-state.json")
	state, err := plan.LoadState(statePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			state = &plan.EpicState{Version: 1, Status: "in_progress"}
		} else if errors.Is(err, plan.ErrCorruptedState) {
			fmt.Fprintf(os.Stderr, "WARNING: corrupted epic state, scanning progress...\n")
			currentEpic, completed, scanErr := plan.ScanEpicProgress(cfg.ProjectRoot, allEpicIDs)
			if scanErr != nil {
				return fmt.Errorf("ralph: run epics: scan progress: %w", scanErr)
			}
			state = &plan.EpicState{
				Version:     1,
				CurrentEpic: currentEpic,
				Completed:   completed,
				Status:      "in_progress",
			}
		} else {
			return fmt.Errorf("ralph: run epics: load state: %w", err)
		}
	}

	// Execute epics in wave order.
	for waveIdx, wave := range waves {
		for _, epicID := range wave {
			if isEpicCompleted(epicID, state, cfg.ProjectRoot) {
				continue
			}

			// Copy sprint-tasks-{epicID}.md -> sprint-tasks.md (AC-4).
			perEpicPath := filepath.Join(cfg.ProjectRoot, fmt.Sprintf("sprint-tasks-%s.md", epicID))
			tasksPath := filepath.Join(cfg.ProjectRoot, "sprint-tasks.md")

			data, readErr := os.ReadFile(perEpicPath)
			if readErr != nil {
				return fmt.Errorf("ralph: run epics: read per-epic tasks %q: %w", epicID, readErr)
			}
			if writeErr := os.WriteFile(tasksPath, data, 0644); writeErr != nil {
				return fmt.Errorf("ralph: run epics: write sprint-tasks: %w", writeErr)
			}

			// Generate new RunID per epic (AC-10).
			cfg.RunID = generateRunID()

			// Track which epic is executing for crash recovery.
			state.CurrentEpic = epicID
			if saveErr := plan.SaveState(statePath, state); saveErr != nil {
				return fmt.Errorf("ralph: run epics: save state: %w", saveErr)
			}

			// Execute the epic via runner.Run (AC-6).
			metrics, runErr := runner.Run(ctx, cfg)
			if metrics != nil {
				writeRunReport(cfg, metrics)
				fmt.Fprintln(cmd.OutOrStdout(), formatSummary(metrics, cfg))
			}
			if runErr != nil {
				return fmt.Errorf("ralph: run epics: epic %q: %w", epicID, runErr)
			}

			// Copy sprint-tasks.md -> sprint-tasks-{epicID}.md (AC-5).
			updatedData, readErr := os.ReadFile(tasksPath)
			if readErr != nil {
				return fmt.Errorf("ralph: run epics: read updated tasks: %w", readErr)
			}
			if writeErr := os.WriteFile(perEpicPath, updatedData, 0644); writeErr != nil {
				return fmt.Errorf("ralph: run epics: write per-epic tasks: %w", writeErr)
			}

			// Update and save state (AC-5).
			state.Completed = append(state.Completed, epicID)
			state.Wave = waveIdx + 1
			state.CurrentEpic = ""
			if saveErr := plan.SaveState(statePath, state); saveErr != nil {
				return fmt.Errorf("ralph: run epics: save state: %w", saveErr)
			}

			// Cleanup review-findings.md (AC-5).
			findingsPath := filepath.Join(cfg.ProjectRoot, "review-findings.md")
			if rmErr := os.Remove(findingsPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				return fmt.Errorf("ralph: run epics: remove findings: %w", rmErr)
			}
		}
	}

	state.Status = "completed"
	if saveErr := plan.SaveState(statePath, state); saveErr != nil {
		return fmt.Errorf("ralph: run epics: save final state: %w", saveErr)
	}

	return nil
}

// isEpicCompleted checks if an epic is already completed based on state or file content.
func isEpicCompleted(epicID string, state *plan.EpicState, projectRoot string) bool {
	for _, c := range state.Completed {
		if c == epicID {
			return true
		}
	}
	// Fallback: check per-epic file.
	data, err := os.ReadFile(filepath.Join(projectRoot, fmt.Sprintf("sprint-tasks-%s.md", epicID)))
	if err != nil {
		return false
	}
	return !strings.Contains(string(data), config.TaskOpen)
}

// buildCLIFlags converts Cobra flag values to config.CLIFlags.
// Only flags explicitly set by the user are populated (pointer non-nil).
func buildCLIFlags(cmd *cobra.Command) config.CLIFlags {
	var flags config.CLIFlags
	if cmd.Flags().Changed("max-turns") {
		v, _ := cmd.Flags().GetInt("max-turns")
		flags.MaxTurns = &v
	}
	if cmd.Flags().Changed("gates") {
		v, _ := cmd.Flags().GetBool("gates")
		flags.GatesEnabled = &v
	}
	if cmd.Flags().Changed("every") {
		v, _ := cmd.Flags().GetInt("every")
		flags.GatesCheckpoint = &v
	}
	if cmd.Flags().Changed("model") {
		v, _ := cmd.Flags().GetString("model")
		flags.ModelExecute = &v
	}
	if cmd.Flags().Changed("always-extract") {
		v, _ := cmd.Flags().GetBool("always-extract")
		flags.AlwaysExtract = &v
	}
	if cmd.Flags().Changed("serena-sync") {
		v, _ := cmd.Flags().GetBool("serena-sync")
		flags.SerenaSyncEnabled = &v
	}
	return flags
}
