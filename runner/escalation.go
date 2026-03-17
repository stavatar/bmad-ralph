package runner

import (
	"context"
	_ "embed"
	"fmt"
	"os/exec"
	"regexp"
	"strings"

	"github.com/bmad-ralph/bmad-ralph/config"
	"github.com/bmad-ralph/bmad-ralph/session"
)

//go:embed prompts/regen-epic.md
var regenEpicTemplate string

// blockerRE matches the BLOCKER signal in session output.
// Format: [BLOCKER: reason description] — case-insensitive, lazy (first match).
// Note: lazy .+? stops at first ], so nested brackets in reason are truncated.
var blockerRE = regexp.MustCompile(`(?i)\[BLOCKER:\s*(.+?)\]`)

// ParseBlocker extracts the blocker reason from raw session output.
// Returns the trimmed reason string, or "" if no BLOCKER marker found.
func ParseBlocker(rawOutput string) string {
	m := blockerRE.FindStringSubmatch(rawOutput)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(m[1])
}

// escalationAction represents the outcome of an escalation handler.
// Zero value is invalid (unset) — all valid actions use iota+1.
type escalationAction int

const (
	escalationRetry    escalationAction = iota + 1 // retry current task
	escalationRewrite                              // rewrite task description
	escalationEpicRegen                            // regenerate the epic plan
	escalationSkip                                 // skip this task
)

// TaskEscalation tracks per-task escalation state throughout the execute loop.
// Created fresh at the start of each task, mutated during execution, discarded at task completion.
type TaskEscalation struct {
	ErrorInjectionRetries    int
	WasRewritten             bool
	DiagnosticDone           bool
	DiagnosticContinueCount  int
	BlockerReason            string
	OriginalTaskBackup       string
}

// DiagnosticResult holds the outcome of a Haiku diagnostic session.
type DiagnosticResult struct {
	Action string
	Reason string
}

// RunVerifyCommand executes the user-configured verify command (e.g., "go test ./...")
// and returns combined stdout+stderr output. Output is truncated to DefaultVerifyOutputMax
// characters with a "[TRUNCATED]" marker appended when truncation occurs.
// Returns ("", nil) when VerifyCommand is empty (no-op).
// On command failure (non-zero exit), output is still returned (test failures produce useful output).
// Only truly broken execution (command not found) returns an error.
func RunVerifyCommand(ctx context.Context, cfg *config.Config) (string, error) {
	if cfg.VerifyCommand == "" {
		return "", nil
	}

	cmd := exec.CommandContext(ctx, "sh", "-c", cfg.VerifyCommand)
	cmd.Dir = cfg.ProjectRoot
	out, err := cmd.CombinedOutput()
	output := string(out)

	// Command not found or exec failure with no output — propagate error.
	if err != nil && len(out) == 0 {
		return "", fmt.Errorf("runner: verify command: %w", err)
	}

	// Truncate to DefaultVerifyOutputMax characters.
	if len(output) > config.DefaultVerifyOutputMax {
		output = output[:config.DefaultVerifyOutputMax] + "\n[TRUNCATED]"
	}

	return output, nil
}

// RegenEpicParams holds parameters for epic regeneration.
type RegenEpicParams struct {
	EpicDesc       string // epic description/goal
	CompletedTasks string // completed tasks text (- [x] items)
	FailedTask     string // task that failed
	FailureReason  string // why it failed
	VerifyOutput   string // verify command output (optional)
	Learnings      string // accumulated learnings (optional)
}

// RegenEpic generates new remaining tasks for an epic after recovery failures.
// Assembles prompt from embedded regen-epic.md template and calls session.Execute
// with cfg.RegenModel. Returns the generated task list text.
func RegenEpic(ctx context.Context, cfg *config.Config, params RegenEpicParams) (string, error) {
	td := config.TemplateData{
		HasVerifyOutput: params.VerifyOutput != "",
		HasLearnings:    params.Learnings != "",
	}

	replacements := map[string]string{
		"__EPIC_DESC__":       params.EpicDesc,
		"__COMPLETED_TASKS__": params.CompletedTasks,
		"__FAILED_TASK__":     params.FailedTask,
		"__FAILURE_REASON__":  params.FailureReason,
	}
	if params.VerifyOutput != "" {
		replacements["__VERIFY_OUTPUT__"] = params.VerifyOutput
	}
	if params.Learnings != "" {
		replacements["__LEARNINGS__"] = params.Learnings
	}

	prompt, promptErr := config.AssemblePrompt(regenEpicTemplate, td, replacements)
	if promptErr != nil {
		return "", fmt.Errorf("runner: regen epic: assemble prompt: %w", promptErr)
	}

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
		return "", fmt.Errorf("runner: regen epic: %w", execErr)
	}

	result, parseErr := session.ParseResult(raw, 0)
	if parseErr != nil {
		return "", fmt.Errorf("runner: regen epic: parse result: %w", parseErr)
	}

	return strings.TrimSpace(result.Output), nil
}

// handleStuck processes a stuck task (no progress detected).
// Stub: returns escalationRetry.
func (r *Runner) handleStuck(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
	return escalationRetry, nil
}

// handleExhausted processes a task that exhausted all execute attempts.
// Stub: returns escalationRetry.
func (r *Runner) handleExhausted(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
	return escalationRetry, nil
}

// handleSpinning processes a task that is spinning (no meaningful progress despite activity).
// Stub: returns escalationRetry.
func (r *Runner) handleSpinning(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
	return escalationRetry, nil
}

// handleRewrite processes a task that needs rewriting after diagnostic.
// Stub: returns escalationRetry.
func (r *Runner) handleRewrite(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
	return escalationRetry, nil
}

// handleEpicRegen processes a task that requires epic-level regeneration.
// Stub: returns escalationRetry.
func (r *Runner) handleEpicRegen(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
	return escalationRetry, nil
}
