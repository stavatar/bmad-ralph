package runner

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bmad-ralph/bmad-ralph/config"
	"github.com/bmad-ralph/bmad-ralph/session"
)

//go:embed prompts/regen-epic.md
var regenEpicTemplate string

//go:embed prompts/rewrite.md
var rewriteTemplate string

//go:embed prompts/diagnostic.md
var diagnosticTemplate string

// actionRE matches "ACTION: continue|rewrite|prerequisite" (case-insensitive).
var actionRE = regexp.MustCompile(`(?i)ACTION:\s*(continue|rewrite|prerequisite)`)

// reasonRE matches "REASON: explanation" (case-insensitive, greedy to end of line).
var reasonRE = regexp.MustCompile(`(?i)REASON:\s*(.+)`)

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

// RewriteParams holds parameters for task rewriting.
type RewriteParams struct {
	TaskText     string // original task text
	VerifyOutput string // verify command output (optional)
	Learnings    string // accumulated learnings (optional)
	FileTree     string // project file tree (optional)
}

// RewriteTask rewrites a stuck task using Haiku for corrected file paths and approaches.
// Backs up the original task to .ralph/task-originals/{sha256[:12]}.md before calling session.
// Returns the rewritten task text (trimmed).
func RewriteTask(ctx context.Context, cfg *config.Config, params RewriteParams) (string, error) {
	// Backup original task before rewrite.
	backupDir := filepath.Join(cfg.ProjectRoot, ".ralph", "task-originals")
	if err := os.MkdirAll(backupDir, 0755); err != nil {
		return "", fmt.Errorf("runner: rewrite task: create backup dir: %w", err)
	}
	hash := sha256.Sum256([]byte(params.TaskText))
	hashStr := hex.EncodeToString(hash[:6]) // 12 hex chars
	backupPath := filepath.Join(backupDir, hashStr+".md")
	if err := os.WriteFile(backupPath, []byte(params.TaskText), 0644); err != nil {
		return "", fmt.Errorf("runner: rewrite task: write backup: %w", err)
	}

	td := config.TemplateData{
		HasVerifyOutput: params.VerifyOutput != "",
		HasLearnings:    params.Learnings != "",
		HasFileTree:     params.FileTree != "",
	}

	replacements := map[string]string{
		"__TASK_TEXT__": params.TaskText,
	}
	if params.VerifyOutput != "" {
		replacements["__VERIFY_OUTPUT__"] = params.VerifyOutput
	}
	if params.FileTree != "" {
		replacements["__FILE_TREE__"] = params.FileTree
	}
	if params.Learnings != "" {
		replacements["__LEARNINGS__"] = params.Learnings
	}

	prompt, promptErr := config.AssemblePrompt(rewriteTemplate, td, replacements)
	if promptErr != nil {
		return "", fmt.Errorf("runner: rewrite task: assemble prompt: %w", promptErr)
	}

	opts := session.Options{
		Command:                    cfg.ClaudeCommand,
		Dir:                        cfg.ProjectRoot,
		Prompt:                     prompt,
		MaxTurns:                   3,
		Model:                      cfg.RewriteModel,
		OutputJSON:                 true,
		DangerouslySkipPermissions: true,
	}

	raw, execErr := session.Execute(ctx, opts)
	if execErr != nil {
		return "", fmt.Errorf("runner: rewrite task: %w", execErr)
	}

	result, parseErr := session.ParseResult(raw, 0)
	if parseErr != nil {
		return "", fmt.Errorf("runner: rewrite task: parse result: %w", parseErr)
	}

	return strings.TrimSpace(result.Output), nil
}

// DiagnosticParams holds parameters for the Haiku diagnostic session.
type DiagnosticParams struct {
	TaskText     string // task description
	VerifyOutput string // verify command output (optional)
	Learnings    string // accumulated learnings (optional)
	FileTree     string // project file tree (optional)
	DirtyFiles   string // uncommitted file list (optional)
}

// RunDiagnostic runs a Haiku diagnostic session to determine the best recovery action.
// Returns DiagnosticResult with Action ("continue", "rewrite", or "prerequisite") and Reason.
// On unparseable response, defaults to Action="rewrite" (conservative fallback).
func RunDiagnostic(ctx context.Context, cfg *config.Config, params DiagnosticParams) (*DiagnosticResult, error) {
	td := config.TemplateData{
		HasVerifyOutput: params.VerifyOutput != "",
		HasLearnings:    params.Learnings != "",
		HasFileTree:     params.FileTree != "",
		HasDirtyFiles:   params.DirtyFiles != "",
	}

	replacements := map[string]string{
		"__TASK_TEXT__": params.TaskText,
	}
	if params.VerifyOutput != "" {
		replacements["__VERIFY_OUTPUT__"] = params.VerifyOutput
	}
	if params.FileTree != "" {
		replacements["__FILE_TREE__"] = params.FileTree
	}
	if params.Learnings != "" {
		replacements["__LEARNINGS__"] = params.Learnings
	}
	if params.DirtyFiles != "" {
		replacements["__DIRTY_FILES__"] = params.DirtyFiles
	}

	prompt, promptErr := config.AssemblePrompt(diagnosticTemplate, td, replacements)
	if promptErr != nil {
		return nil, fmt.Errorf("runner: run diagnostic: assemble prompt: %w", promptErr)
	}

	opts := session.Options{
		Command:                    cfg.ClaudeCommand,
		Dir:                        cfg.ProjectRoot,
		Prompt:                     prompt,
		MaxTurns:                   2,
		Model:                      cfg.DiagnosticModel,
		OutputJSON:                 true,
		DangerouslySkipPermissions: true,
		AllowedTools:               "Read Glob Grep",
	}

	raw, execErr := session.Execute(ctx, opts)
	if execErr != nil {
		return nil, fmt.Errorf("runner: run diagnostic: %w", execErr)
	}

	result, parseErr := session.ParseResult(raw, 0)
	if parseErr != nil {
		return nil, fmt.Errorf("runner: run diagnostic: parse result: %w", parseErr)
	}

	output := result.Output

	// Parse action from response.
	actionMatch := actionRE.FindStringSubmatch(output)
	if actionMatch == nil {
		return &DiagnosticResult{
			Action: "rewrite",
			Reason: "unparseable diagnostic output",
		}, nil
	}

	action := strings.ToLower(actionMatch[1])
	reason := "no reason provided"
	if reasonMatch := reasonRE.FindStringSubmatch(output); reasonMatch != nil {
		reason = strings.TrimSpace(reasonMatch[1])
	}

	return &DiagnosticResult{Action: action, Reason: reason}, nil
}

// handleStuck processes a stuck task (no progress detected).
// Escalation order: M-2 fast path → Step 2 (rewrite) → Step 1 (error injection).
// Step 1 injects verify_command errors into nextAppendSysPrompt for the next session.
// When VerifyCommand is empty, uses generic "task is stuck" feedback.
// Increments ErrorInjectionRetries and signals the caller to reset consecutiveNoCommit.
func (r *Runner) handleStuck(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
	// M-2 fast path: task was already rewritten and is stuck again → skip Steps 1-2.
	if taskEsc.WasRewritten {
		return r.handleEpicRegen(ctx, taskEsc)
	}

	// Step 2: error injection retries exhausted → escalate to rewrite.
	if taskEsc.ErrorInjectionRetries >= 2 {
		return r.handleRewrite(ctx, taskEsc)
	}

	// Step 1: inject verify_command errors (or generic feedback).
	var injection string
	if r.Cfg.VerifyCommand != "" {
		verifyOutput, verifyErr := RunVerifyCommand(ctx, r.Cfg)
		if verifyErr != nil {
			r.logger().Warn("verify command error during stuck handling", "error", verifyErr.Error())
		}
		if verifyOutput != "" {
			injection = "[KNOWN ERRORS from verify_command:]\n" + verifyOutput
		}
	}
	if injection == "" {
		injection = fmt.Sprintf("Task is stuck — no commit in recent attempts. Try a fundamentally different approach.")
	}

	r.nextAppendSysPrompt = injection
	taskEsc.ErrorInjectionRetries++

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
