package runner

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/bmad-ralph/bmad-ralph/config"
	"github.com/bmad-ralph/bmad-ralph/session"
)

//go:embed prompts/regen-epic.md
var regenEpicTemplate string

//go:embed prompts/rewrite.md
var rewriteTemplate string

//go:embed prompts/diagnostic.md
var diagnosticTemplate string

//go:embed prompts/env-fix.md
var envFixTemplate string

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

// envSetupRE matches the ENV_SETUP signal in session output.
// Format: [ENV_SETUP: description | fix_command] — case-insensitive, lazy (first match).
// The entire bracket content is captured; description and fixCmd are split at the first "|".
var envSetupRE = regexp.MustCompile(`(?i)\[ENV_SETUP:\s*(.+?)\]`)

// envBlockedRE matches the ENV_BLOCKED signal in session output.
// Format: [ENV_BLOCKED: description] — case-insensitive, lazy (first match).
var envBlockedRE = regexp.MustCompile(`(?i)\[ENV_BLOCKED:\s*(.+?)\]`)

// ParseEnvSetup extracts the description and fix command from raw session output.
// Returns trimmed (description, fixCmd), or ("", "") if no ENV_SETUP marker found.
// The first "|" separates description from fixCmd; pipes in fixCmd are preserved.
func ParseEnvSetup(rawOutput string) (description, fixCmd string) {
	m := envSetupRE.FindStringSubmatch(rawOutput)
	if m == nil {
		return "", ""
	}
	content := m[1]
	parts := strings.SplitN(content, "|", 2)
	description = strings.TrimSpace(parts[0])
	if len(parts) == 2 {
		fixCmd = strings.TrimSpace(parts[1])
	}
	return description, fixCmd
}

// ParseEnvBlocked extracts the description from raw session output.
// Returns the trimmed description string, or "" if no ENV_BLOCKED marker found.
func ParseEnvBlocked(rawOutput string) string {
	m := envBlockedRE.FindStringSubmatch(rawOutput)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(m[1])
}

// skipReviewMarker is the marker that indicates a task should skip code review.
const skipReviewMarker = "[skip-review]"

// escalationAction represents the outcome of an escalation handler.
// Zero value is invalid (unset) — all valid actions use iota+1.
type escalationAction int

const (
	escalationRetry     escalationAction = iota + 1 // retry current task
	escalationRewrite                               // rewrite task description
	escalationEpicRegen                             // regenerate the epic plan
	escalationHalt                                  // halt run, call human (no skip allowed per R-2)
)

// EscalationStep records what happened at each escalation ladder step.
type EscalationStep struct {
	StepName string `json:"step"`
	Action   string `json:"action"`
	Result   string `json:"result"`
}

// ErrEnvFixLimit is returned when the env-fix count limit (2) is exceeded for a task.
var ErrEnvFixLimit = errors.New("env fix limit reached")

// TaskEscalation tracks per-task escalation state throughout the execute loop.
// Created fresh at the start of each task, mutated during execution, removed on task completion.
// Persisted to .ralph/escalation-state.json after each handler for crash recovery (Story 25.5).
// On restart, LoadEscalationState restores fields (WasRewritten, ErrorInjectionRetries, etc.).
type TaskEscalation struct {
	ErrorInjectionRetries   int              `json:"error_injection_retries"`
	WasRewritten            bool             `json:"was_rewritten"`
	DiagnosticDone          bool             `json:"diagnostic_done"`
	DiagnosticContinueCount int              `json:"diagnostic_continue_count"`
	EnvFixCount             int              `json:"env_fix_count"`
	BlockerReason           string           `json:"-"`
	OriginalTaskBackup      string           `json:"-"`
	CurrentTaskText         string           `json:"-"` // current task text for RewriteParams (set when task starts)
	CurrentTaskLineNum      int              `json:"-"` // 1-based line number of task in sprint-tasks.md; used by ReplaceTaskByLine to avoid double-prefix bug. 0 after crash-recovery unmarshal → handleRewrite falls back to legacy ReplaceTask.
	CurrentTaskEpicID       string           `json:"-"` // BMAD epic filename stem parsed from nearby `source:` annotation (e.g., "epic-9-import"). Empty when not BMAD format or no source found. Used as hint in extractEpicID.
	EscalationHistory       []EscalationStep `json:"escalation_history,omitempty"`
}

// DiagnosticBundle contains all context for a human to diagnose an escalation-halted task.
type DiagnosticBundle struct {
	TaskText          string           `json:"task_text"`
	VerifyOutput      string           `json:"verify_output,omitempty"`
	LearningsExcerpt  string           `json:"learnings_excerpt,omitempty"`
	EscalationHistory []EscalationStep `json:"escalation_history"`
	AffectedEpics     []string         `json:"affected_epics,omitempty"`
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

// GenerateEnvFixTask calls the replan model to generate a fix-task description for an environment issue.
// The generated task includes install/configure instructions, verification, and commit guidance.
// Appends [skip-review] marker if the LLM omits it.
// Returns the trimmed task text with [skip-review] guaranteed present.
// Note: retry with backoff is handled by the caller (envRecovery wraps this in retryEscalationCall).
func GenerateEnvFixTask(ctx context.Context, cfg *config.Config, issue EnvIssue, failedTask string) (string, error) {
	td := config.TemplateData{
		HasRawError: issue.RawError != "",
	}

	replacements := map[string]string{
		"__ENV_CATEGORY__": issue.Category,
		"__ENV_DETAIL__":   issue.Detail,
		"__ENV_FIX_CMD__":  issue.FixCmd,
		"__FAILED_TASK__":  failedTask,
	}
	if issue.RawError != "" {
		replacements["__RAW_ERROR__"] = issue.RawError
	}

	prompt, promptErr := config.AssemblePrompt(envFixTemplate, td, replacements)
	if promptErr != nil {
		return "", fmt.Errorf("runner: gen env fix: assemble prompt: %w", promptErr)
	}

	opts := session.Options{
		Command:                    cfg.ClaudeCommand,
		Dir:                        cfg.ProjectRoot,
		Prompt:                     prompt,
		MaxTurns:                   5,
		Model:                      cfg.RegenModel,
		DangerouslySkipPermissions: true,
	}

	raw, execErr := session.Execute(ctx, opts)
	if execErr != nil {
		return "", fmt.Errorf("runner: gen env fix: %w", execErr)
	}

	result, parseErr := session.ParseResult(raw, 0)
	if parseErr != nil {
		return "", fmt.Errorf("runner: gen env fix: parse result: %w", parseErr)
	}

	output := strings.TrimSpace(result.Output)
	if !strings.Contains(output, "[skip-review]") {
		output += "\n\n[skip-review]"
	}

	return output, nil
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

// escalationRetryBackoff is the delay between retry attempts for escalation calls.
const escalationRetryBackoff = 5 * time.Second

// retryEscalationCall retries fn once with escalationRetryBackoff on failure.
// Returns nil on success (first or retry). Returns the last error if both attempts fail.
// Checks ctx.Err() before retry — returns immediately if context is cancelled.
func (r *Runner) retryEscalationCall(ctx context.Context, stepName string, fn func() error) error {
	log := r.logger()

	err := fn()
	if err == nil {
		return nil
	}

	// Check context before retry.
	if ctx.Err() != nil {
		return ctx.Err()
	}

	log.Warn("escalation step failed, retrying", "step", stepName, "error", err.Error())
	r.SleepFn(escalationRetryBackoff)

	err = fn()
	if err == nil {
		return nil
	}

	log.Warn("escalation step failed after retry, skipping", "step", stepName, "error", err.Error())
	return err
}

// handleExhausted processes a task that exhausted all execute attempts (Step 0).
// Calls RunDiagnostic to determine recovery action, then routes:
//   - "continue": increment DiagnosticContinueCount, return escalationRetry (M-1: max 1 continue per task)
//   - "rewrite": delegate to handleRewrite (Step 2)
//   - "prerequisite": delegate to handleEpicRegen (Step 3)
//
// On RunDiagnostic error or M-1 limit exceeded, falls back to handleRewrite (graceful degradation).
func (r *Runner) handleExhausted(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
	log := r.logger()

	// Gather context for diagnostic prompt.
	verifyOutput, verifyErr := RunVerifyCommand(ctx, r.Cfg)
	if verifyErr != nil {
		log.Warn("[escalation] verify command error during diagnostic", "error", verifyErr.Error())
	}

	fileTree := getFileTree(ctx, r.Cfg.ProjectRoot)
	learnings := getLearningsContent(r.Cfg.ProjectRoot)

	var dirtyFiles string
	if dirty, dErr := r.Git.DirtyFiles(ctx); dErr == nil && len(dirty) > 0 {
		dirtyFiles = strings.Join(dirty, "\n")
	}

	params := DiagnosticParams{
		TaskText:     taskEsc.CurrentTaskText,
		VerifyOutput: verifyOutput,
		Learnings:    learnings,
		FileTree:     fileTree,
		DirtyFiles:   dirtyFiles,
	}

	diagFn := RunDiagnostic
	if r.RunDiagnosticFn != nil {
		diagFn = r.RunDiagnosticFn
	}
	result, diagErr := diagFn(ctx, r.Cfg, params)
	if diagErr != nil {
		log.Warn("[escalation] diagnostic failed", "error", diagErr.Error())
		return r.handleRewrite(ctx, taskEsc)
	}

	log.Info("[escalation] diagnostic", "action", result.Action, "reason", result.Reason)

	switch result.Action {
	case "continue":
		if taskEsc.DiagnosticContinueCount >= 1 {
			log.Warn("[escalation] continue limit reached, forcing rewrite")
			return r.handleRewrite(ctx, taskEsc)
		}
		taskEsc.DiagnosticContinueCount++
		return escalationRetry, nil
	case "rewrite":
		return r.handleRewrite(ctx, taskEsc)
	case "prerequisite":
		return r.handleEpicRegen(ctx, taskEsc)
	default:
		log.Warn("[escalation] unknown diagnostic action, falling back to rewrite", "action", result.Action)
		return r.handleRewrite(ctx, taskEsc)
	}
}

// handleSpinning routes a spinning task (no meaningful progress despite activity).
// If task was not yet rewritten, delegates to handleRewrite (Step 2).
// If task was already rewritten, delegates to handleEpicRegen (Step 3).
func (r *Runner) handleSpinning(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
	if !taskEsc.WasRewritten {
		return r.handleRewrite(ctx, taskEsc)
	}
	return r.handleEpicRegen(ctx, taskEsc)
}

// handleRewrite rewrites a stuck task using Haiku (Step 2 of escalation ladder).
// Gathers context (verify output, file tree, learnings), calls RewriteTask for new text,
// then replaces the task line in sprint-tasks.md. On success sets WasRewritten=true,
// returns escalationRewrite.
// Caller is responsible for resetting consecutiveNoCommit, executeAttempts, reviewCycles
// when escalationRewrite is returned (see Story 23.5).
// On RewriteTask or replace error, logs warning and escalates to handleEpicRegen.
//
// Replace strategy (BUG-A fix). Priority order (first matching wins):
//  1. r.ReplaceTaskByLineFn (mock) — tests exercising the new API.
//  2. r.ReplaceTaskFn (mock) — legacy text-based tests; kept to avoid
//     rewriting all existing test setups. Mocks ALWAYS take priority over
//     production paths so injected behavior is deterministic.
//  3. ReplaceTaskByLine — production primary when CurrentTaskLineNum > 0.
//     Robust to TypeScript generics, special chars, file modifications.
//  4. ReplaceTask — production fallback when CurrentTaskLineNum == 0
//     (after crash-recovery unmarshal: LineNum has json:"-" tag).
func (r *Runner) handleRewrite(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
	log := r.logger()

	// Gather context for rewrite prompt.
	verifyOutput, verifyErr := RunVerifyCommand(ctx, r.Cfg)
	if verifyErr != nil {
		log.Warn("[escalation] verify command error during rewrite", "error", verifyErr.Error())
	}

	fileTree := getFileTree(ctx, r.Cfg.ProjectRoot)
	learnings := getLearningsContent(r.Cfg.ProjectRoot)

	params := RewriteParams{
		TaskText:     taskEsc.CurrentTaskText,
		VerifyOutput: verifyOutput,
		FileTree:     fileTree,
		Learnings:    learnings,
	}

	rewriteFn := RewriteTask
	if r.RewriteTaskFn != nil {
		rewriteFn = r.RewriteTaskFn
	}
	newTaskText, rewriteErr := rewriteFn(ctx, r.Cfg, params)
	if rewriteErr != nil {
		log.Warn("[escalation] rewrite failed", "error", rewriteErr.Error())
		return r.handleEpicRegen(ctx, taskEsc)
	}

	// Replace strategy (in priority order):
	//   1. ReplaceTaskByLineFn mock (tests explicitly exercising the new API).
	//   2. ReplaceTaskFn mock (legacy text-based tests; also covers crash-recovery
	//      fallback when callers injected only the old mock).
	//   3. ReplaceTaskByLine (production primary) — when CurrentTaskLineNum > 0.
	//   4. ReplaceTask (production fallback) — when CurrentTaskLineNum == 0
	//      (after unmarshal from escalation-state.json: LineNum has json:"-" tag).
	var replaceErr error
	switch {
	case r.ReplaceTaskByLineFn != nil:
		// Log line=0 is legitimate (mock may be called regardless of LineNum);
		// omit the field when unset to avoid misleading "line=0" in logs.
		if taskEsc.CurrentTaskLineNum > 0 {
			log.Info("[escalation] replace by line (mock)", "line", fmt.Sprintf("%d", taskEsc.CurrentTaskLineNum))
		} else {
			log.Info("[escalation] replace by line (mock)")
		}
		replaceErr = r.ReplaceTaskByLineFn(r.TasksFile, taskEsc.CurrentTaskLineNum, newTaskText)
	case r.ReplaceTaskFn != nil:
		log.Info("[escalation] replace by text (mock)")
		replaceErr = r.ReplaceTaskFn(r.TasksFile, taskEsc.CurrentTaskText, newTaskText)
	case taskEsc.CurrentTaskLineNum > 0:
		log.Info("[escalation] replace by line", "line", fmt.Sprintf("%d", taskEsc.CurrentTaskLineNum))
		replaceErr = ReplaceTaskByLine(r.TasksFile, taskEsc.CurrentTaskLineNum, newTaskText)
	default:
		log.Info("[escalation] replace by text (fallback)", "reason", "CurrentTaskLineNum=0")
		replaceErr = ReplaceTask(r.TasksFile, taskEsc.CurrentTaskText, newTaskText)
	}
	if replaceErr != nil {
		log.Warn("[escalation] replace task failed", "error", replaceErr.Error())
		return r.handleEpicRegen(ctx, taskEsc)
	}

	taskEsc.WasRewritten = true
	return escalationRewrite, nil
}

// epicHeaderRE matches epic section headers: "## Epic: <epicID>"
var epicHeaderRE = regexp.MustCompile(`^## Epic:\s*(.+)$`)

// isBMADContent reports whether sprint-tasks.md content uses the BMAD
// source-annotation layout (no "## Epic:" headers anywhere in the file).
// This detects the format by CONTENT, not by epicID name, so a legacy file
// with headers like "## Epic: epic-9-foo" is correctly classified as legacy
// (isBMADContent returns false) even though its epicID matches "epic-N-..."
// naming.
func isBMADContent(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		if epicHeaderRE.MatchString(strings.TrimRight(line, "\r")) {
			return false
		}
	}
	return true
}

// sourceEpicMatches reports whether a `source:` annotation line points to the
// given BMAD epicID (exact stem match, so "epic-1" does NOT match "epic-10").
// Uses sourceRE from scan.go.
func sourceEpicMatches(line, epicID string) bool {
	m := sourceRE.FindStringSubmatch(line)
	if m == nil {
		return false
	}
	path := strings.SplitN(m[1], "#", 2)[0]
	path = strings.TrimSuffix(path, ".md")
	stem := epicStemRE.FindString(path)
	return stem == epicID
}

// taskOwnsBMADEpic scans up to sourceLookaheadLines below taskIdx to determine
// whether the task at taskIdx belongs to epicID (via nearby `source:` annotation).
// Mirrors extractEpicIDFromSource but with a specific epicID target.
func taskOwnsBMADEpic(lines []string, taskIdx int, epicID string) bool {
	end := taskIdx + 1 + sourceLookaheadLines
	if end > len(lines) {
		end = len(lines)
	}
	for i := taskIdx + 1; i < end; i++ {
		if config.TaskOpenRegex.MatchString(lines[i]) || config.TaskDoneRegex.MatchString(lines[i]) {
			return false
		}
		if sourceEpicMatches(lines[i], epicID) {
			return true
		}
	}
	return false
}

// extractEpicID finds which epic section contains the given task text.
//
// If hintEpicID is non-empty (provided by caller from TaskEntry.EpicID set by
// ScanTasks for BMAD format), returns it immediately without parsing content.
// This short-circuit avoids fragile text-matching (the task text in sprint-tasks.md
// may have been modified by the executor between scan and escalation).
//
// Otherwise falls back to legacy path (Story 22.x):
//   - Searches "## Epic: <epicID>" headers.
//   - Returns "default" when no headers exist and task text is present.
//   - Returns error when task text is not found in any section.
func extractEpicID(content, taskText, hintEpicID string) (string, error) {
	if hintEpicID != "" {
		return hintEpicID, nil
	}

	lines := strings.Split(content, "\n")

	// Check if any epic headers exist.
	var epicIDs []string
	for _, line := range lines {
		if m := epicHeaderRE.FindStringSubmatch(strings.TrimRight(line, "\r")); m != nil {
			epicIDs = append(epicIDs, strings.TrimSpace(m[1]))
		}
	}

	// No epic headers → single-epic file.
	if len(epicIDs) == 0 {
		if strings.Contains(content, taskText) {
			return "default", nil
		}
		return "", fmt.Errorf("runner: epic regen: cannot determine epic ID for task")
	}

	// Find which section contains the task.
	currentEpic := ""
	for _, line := range lines {
		trimmed := strings.TrimRight(line, "\r")
		if m := epicHeaderRE.FindStringSubmatch(trimmed); m != nil {
			currentEpic = strings.TrimSpace(m[1])
		}
		if currentEpic != "" && strings.Contains(line, taskText) {
			return currentEpic, nil
		}
	}

	return "", fmt.Errorf("runner: epic regen: cannot determine epic ID for task")
}

// extractEpicSection extracts the epic description and completed tasks
// for the given epicID from sprint-tasks.md content.
//
// Two formats are supported:
//   - Legacy: "## Epic: <epicID>" headers delimit epic sections (Story 22.x).
//     epicDesc = header text; completedTasks = "[x]" lines between the matching
//     header and the next header.
//   - BMAD: no headers; tasks are tagged by nearby "source: epic-N-...md#..."
//     annotations (detected via isBMADEpicID prefix "epic-"). epicDesc = epicID
//     itself; completedTasks = "[x]" lines whose own source annotation matches
//     epicID exactly (stem-level — "epic-1" does NOT match "epic-10").
//
// Returns error when no tasks are associated with epicID (legacy: no matching
// header; BMAD: neither open nor done tasks point to this epic).
//
// Format detection uses content inspection (isBMADContent) — presence/absence
// of "## Epic:" headers — not epicID name. This keeps legacy files with
// epic-N-* naming in headers on the legacy path.
func extractEpicSection(content, epicID string) (epicDesc, completedTasks string, err error) {
	if isBMADContent(content) {
		return extractEpicSectionBMAD(content, epicID)
	}
	return extractEpicSectionLegacy(content, epicID)
}

// extractEpicSectionLegacy handles the "## Epic: <name>" format (Story 22.x).
func extractEpicSectionLegacy(content, epicID string) (epicDesc, completedTasks string, err error) {
	lines := strings.Split(content, "\n")
	inEpic := false
	var completed []string

	for _, line := range lines {
		trimmed := strings.TrimRight(line, "\r")
		if m := epicHeaderRE.FindStringSubmatch(trimmed); m != nil {
			id := strings.TrimSpace(m[1])
			if id == epicID {
				inEpic = true
				epicDesc = id
				continue
			} else if inEpic {
				break // next epic section started
			}
		}
		if inEpic && strings.Contains(line, "- [x]") {
			completed = append(completed, strings.TrimRight(line, "\r"))
		}
	}

	if !inEpic {
		return "", "", fmt.Errorf("runner: epic regen: epic %q not found in tasks file", epicID)
	}

	return epicDesc, strings.Join(completed, "\n"), nil
}

// extractEpicSectionBMAD handles the BMAD source-annotation format.
// Collects completed ([x]) tasks whose nearby `source:` annotation matches epicID.
// Returns error when no tasks of the epic are present (neither open nor done).
func extractEpicSectionBMAD(content, epicID string) (epicDesc, completedTasks string, err error) {
	lines := strings.Split(content, "\n")
	var completed []string
	found := false

	for i, line := range lines {
		trimmed := strings.TrimRight(line, "\r")
		isOpen := config.TaskOpenRegex.MatchString(trimmed)
		isDone := config.TaskDoneRegex.MatchString(trimmed)
		if !isOpen && !isDone {
			continue
		}
		if !taskOwnsBMADEpic(lines, i, epicID) {
			continue
		}
		found = true
		if isDone {
			completed = append(completed, trimmed)
		}
	}

	if !found {
		return "", "", fmt.Errorf("runner: epic regen: epic %q not found in tasks file", epicID)
	}

	return epicID, strings.Join(completed, "\n"), nil
}

// replaceEpicOpenTasks replaces open tasks belonging to epicID with newTasks.
//
// Two formats are supported:
//   - Legacy: within "## Epic: <epicID>" section, keeps completed ([x]) tasks
//     and the header, replaces all open ([ ]) tasks with newTasks.
//   - BMAD: identifies open tasks via nearby `source: epic-N-...` annotations
//     (exact stem match). Each BMAD task "block" = the task line plus all
//     subsequent lines until the next task line or EOF (description + source).
//     The entire block is removed; newTasks inserted at the position of the
//     first removed block. Completed ([x]) tasks and tasks of other epics are
//     untouched.
//
// Empty newTasks means "just delete open tasks of this epic" (callers should
// normally reject empty regen output upstream).
//
// Format detection uses content inspection (isBMADContent) — consistent with
// extractEpicSection — so legacy files with "## Epic: epic-N-*" headers stay
// on the legacy path.
func replaceEpicOpenTasks(content, epicID, newTasks string) string {
	if isBMADContent(content) {
		return replaceEpicOpenTasksBMAD(content, epicID, newTasks)
	}
	return replaceEpicOpenTasksLegacy(content, epicID, newTasks)
}

// replaceEpicOpenTasksLegacy handles "## Epic: <name>" format.
func replaceEpicOpenTasksLegacy(content, epicID, newTasks string) string {
	lines := strings.Split(content, "\n")
	var result []string
	inEpic := false

	for _, line := range lines {
		trimmed := strings.TrimRight(line, "\r")
		if m := epicHeaderRE.FindStringSubmatch(trimmed); m != nil {
			id := strings.TrimSpace(m[1])
			if id == epicID {
				inEpic = true
				result = append(result, line)
				continue
			} else if inEpic {
				// Inject new tasks before the next epic header.
				if newTasks != "" {
					result = append(result, newTasks)
				}
				inEpic = false
			}
		}
		if inEpic {
			// Keep completed tasks, skip open tasks.
			if strings.Contains(line, "- [x]") {
				result = append(result, line)
			} else if strings.Contains(line, "- [ ]") {
				// Skip open tasks — they'll be replaced by newTasks.
			} else {
				result = append(result, line)
			}
		} else {
			result = append(result, line)
		}
	}

	// If epic was the last section, append new tasks at the end.
	if inEpic && newTasks != "" {
		result = append(result, newTasks)
	}

	return strings.Join(result, "\n")
}

// replaceEpicOpenTasksBMAD removes open-task blocks belonging to epicID and
// inserts newTasks at the position of the first removed block.
// A "block" is the open task line plus all following lines until the next
// task line (open or done) or EOF — this preserves description and source.
func replaceEpicOpenTasksBMAD(content, epicID, newTasks string) string {
	lines := strings.Split(content, "\n")
	remove := make([]bool, len(lines))
	insertionIdx := -1

	for i := 0; i < len(lines); i++ {
		if !config.TaskOpenRegex.MatchString(lines[i]) {
			continue
		}
		if !taskOwnsBMADEpic(lines, i, epicID) {
			continue
		}
		// Mark this block: from i to (but not including) the next task line or EOF.
		if insertionIdx == -1 {
			insertionIdx = i
		}
		remove[i] = true
		for j := i + 1; j < len(lines); j++ {
			if config.TaskOpenRegex.MatchString(lines[j]) || config.TaskDoneRegex.MatchString(lines[j]) {
				break
			}
			remove[j] = true
		}
	}

	if insertionIdx == -1 {
		// No open tasks of this epic — return content unchanged.
		return content
	}

	var result []string
	for i, line := range lines {
		if i == insertionIdx && newTasks != "" {
			result = append(result, newTasks)
		}
		if remove[i] {
			continue
		}
		result = append(result, line)
	}
	return strings.Join(result, "\n")
}

// handleEpicRegen regenerates remaining tasks for the epic containing the failing task (Step 3).
// Reads sprint-tasks.md, extracts epic section, calls RegenEpic, overwrites open tasks.
// Max 1 regen per epic per run — returns escalationHalt if already regen'd.
// On RegenEpic error, returns escalationHalt (cannot recover).
func (r *Runner) handleEpicRegen(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
	log := r.logger()

	// Read tasks file.
	data, readErr := os.ReadFile(r.TasksFile)
	if readErr != nil {
		return escalationHalt, fmt.Errorf("runner: epic regen: read tasks: %w", readErr)
	}
	content := string(data)

	// Extract epicID for the current task.
	epicID, idErr := extractEpicID(content, taskEsc.CurrentTaskText, taskEsc.CurrentTaskEpicID)
	if idErr != nil {
		log.Warn("[escalation] cannot determine epic for regen", "error", idErr.Error())
		return escalationHalt, nil
	}

	// Lazy init epicRegenCount.
	if r.epicRegenCount == nil {
		r.epicRegenCount = make(map[string]int)
	}

	// Max 1 regen per epic.
	if r.epicRegenCount[epicID] >= 1 {
		log.Warn("[escalation] epic already regen'd, halting", "epic", epicID)
		return escalationHalt, nil
	}

	// Extract epic section info.
	epicDesc, completedTasks, sectionErr := extractEpicSection(content, epicID)
	if sectionErr != nil && epicID != "default" {
		log.Warn("[escalation] epic section extraction failed", "error", sectionErr.Error())
		return escalationHalt, nil
	}
	if epicID == "default" {
		epicDesc = "project tasks"
		// extractEpicSection fails for "default" (no header) — collect completed tasks manually.
		var defaultCompleted []string
		for _, line := range strings.Split(content, "\n") {
			if strings.Contains(line, "- [x]") {
				defaultCompleted = append(defaultCompleted, strings.TrimRight(line, "\r"))
			}
		}
		completedTasks = strings.Join(defaultCompleted, "\n")
	}

	// Gather context.
	verifyOutput, verifyErr := RunVerifyCommand(ctx, r.Cfg)
	if verifyErr != nil {
		log.Warn("[escalation] verify command error during epic regen", "error", verifyErr.Error())
	}
	learnings := getLearningsContent(r.Cfg.ProjectRoot)

	failureReason := taskEsc.BlockerReason
	if failureReason == "" {
		failureReason = "task stuck after rewrite attempt"
	}

	params := RegenEpicParams{
		EpicDesc:       epicDesc,
		CompletedTasks: completedTasks,
		FailedTask:     taskEsc.CurrentTaskText,
		FailureReason:  failureReason,
		VerifyOutput:   verifyOutput,
		Learnings:      learnings,
	}

	regenFn := RegenEpic
	if r.RegenEpicFn != nil {
		regenFn = r.RegenEpicFn
	}
	newTasksText, regenErr := regenFn(ctx, r.Cfg, params)
	if regenErr != nil {
		log.Warn("[escalation] epic regen failed", "error", regenErr.Error())
		return escalationHalt, nil
	}

	if newTasksText == "" {
		log.Warn("[escalation] epic regen returned empty tasks", "epic", epicID)
		return escalationHalt, nil
	}

	// Replace open tasks in the epic section.
	if epicID == "default" {
		// Single-epic: replace all open tasks in the file.
		lines := strings.Split(content, "\n")
		var result []string
		for _, line := range lines {
			if strings.Contains(line, "- [ ]") {
				continue // skip open tasks
			}
			result = append(result, line)
		}
		result = append(result, newTasksText)
		content = strings.Join(result, "\n")
	} else {
		content = replaceEpicOpenTasks(content, epicID, newTasksText)
	}

	if writeErr := os.WriteFile(r.TasksFile, []byte(content), 0644); writeErr != nil {
		return escalationHalt, fmt.Errorf("runner: epic regen: write tasks: %w", writeErr)
	}

	r.epicRegenCount[epicID]++
	log.Info("[escalation] epic regen complete", "epic", epicID)

	return escalationEpicRegen, nil
}

// learningsExcerptMax is the max number of lines for LEARNINGS.md excerpt in diagnostic bundle.
const learningsExcerptMax = 50

// bundleTaskTextMax is the max characters for task text in diagnostic bundle.
const bundleTaskTextMax = 500

// bundleVerifyOutputMax is the max characters for verify output in diagnostic bundle.
const bundleVerifyOutputMax = 2000

// buildDiagnosticBundle assembles diagnostic context for Step 5 halt.
// affectedEpics is optional — in standalone mode (no DAG) it should be nil.
func buildDiagnosticBundle(ctx context.Context, cfg *config.Config, taskEsc *TaskEscalation) DiagnosticBundle {
	verifyOutput, _ := RunVerifyCommand(ctx, cfg)
	if len(verifyOutput) > bundleVerifyOutputMax {
		verifyOutput = verifyOutput[:bundleVerifyOutputMax] + "\n[TRUNCATED]"
	}

	learnings := getLearningsContent(cfg.ProjectRoot)
	if learnings != "" {
		lines := strings.Split(learnings, "\n")
		if len(lines) > learningsExcerptMax {
			learnings = strings.Join(lines[:learningsExcerptMax], "\n") + "\n[TRUNCATED]"
		}
	}

	taskText := taskEsc.CurrentTaskText
	if len(taskText) > bundleTaskTextMax {
		taskText = taskText[:bundleTaskTextMax] + "\n[TRUNCATED]"
	}

	return DiagnosticBundle{
		TaskText:          taskText,
		VerifyOutput:      verifyOutput,
		LearningsExcerpt:  learnings,
		EscalationHistory: taskEsc.EscalationHistory,
	}
}

// formatDiagnosticBundle formats a DiagnosticBundle as human-readable text for gate prompt.
func formatDiagnosticBundle(bundle DiagnosticBundle) string {
	var sb strings.Builder

	sb.WriteString("=== ESCALATION EXHAUSTED ===\n\n")
	sb.WriteString("Task: ")
	sb.WriteString(bundle.TaskText)
	sb.WriteString("\n")

	if bundle.VerifyOutput != "" {
		sb.WriteString("\nVerify Output:\n")
		sb.WriteString(bundle.VerifyOutput)
		sb.WriteString("\n")
	}

	if len(bundle.EscalationHistory) > 0 {
		sb.WriteString("\nEscalation History:\n")
		for _, step := range bundle.EscalationHistory {
			fmt.Fprintf(&sb, "- %s: %s → %s\n", step.StepName, step.Action, step.Result)
		}
	}

	if len(bundle.AffectedEpics) > 0 {
		sb.WriteString("\nAffected Epics (cascade):\n")
		for _, epic := range bundle.AffectedEpics {
			fmt.Fprintf(&sb, "- %s\n", epic)
		}
	}

	if bundle.LearningsExcerpt != "" {
		sb.WriteString("\nLearnings Excerpt:\n")
		sb.WriteString(bundle.LearningsExcerpt)
		sb.WriteString("\n")
	}

	sb.WriteString("\nWhat to do?\n")
	sb.WriteString("[R]etry - Reset escalation, retry from Step 1\n")
	sb.WriteString("[E]dit  - Inject feedback and retry\n")
	sb.WriteString("[S]top  - Stop run (exit code)\n")

	return sb.String()
}

// escalationStatePath returns the path to the escalation state persistence file.
func escalationStatePath(projectRoot string) string {
	return filepath.Join(projectRoot, ".ralph", "escalation-state.json")
}

// escalationHaltPath returns the path to the escalation halt diagnostic file.
func escalationHaltPath(projectRoot string) string {
	return filepath.Join(projectRoot, ".ralph", "escalation-halt.json")
}

// escalationStateFile is the JSON structure for persisted TaskEscalation state.
type escalationStateFile struct {
	Version int                        `json:"version"`
	Tasks   map[string]*TaskEscalation `json:"tasks"`
}

// SaveEscalationState persists per-task escalation state to disk.
// Creates .ralph/ directory if needed.
func SaveEscalationState(projectRoot string, state map[string]*TaskEscalation) error {
	path := escalationStatePath(projectRoot)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("runner: save escalation state: mkdir: %w", err)
	}

	sf := escalationStateFile{
		Version: 1,
		Tasks:   state,
	}
	data, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return fmt.Errorf("runner: save escalation state: marshal: %w", err)
	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("runner: save escalation state: write: %w", err)
	}
	return nil
}

// LoadEscalationState loads persisted per-task escalation state from disk.
// Returns empty map (not error) when file does not exist.
func LoadEscalationState(projectRoot string) (map[string]*TaskEscalation, error) {
	path := escalationStatePath(projectRoot)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return make(map[string]*TaskEscalation), nil
		}
		return nil, fmt.Errorf("runner: load escalation state: %w", err)
	}

	var sf escalationStateFile
	if err := json.Unmarshal(data, &sf); err != nil {
		return nil, fmt.Errorf("runner: load escalation state: unmarshal: %w", err)
	}

	if sf.Tasks == nil {
		return make(map[string]*TaskEscalation), nil
	}
	return sf.Tasks, nil
}

// checkEnvRecovery checks for environment issues in session output or JSONL logs.
// Returns true if env recovery was triggered (caller should skip stuck detection).
// Priority: ENV_BLOCKED (halt) > ENV_SETUP (fix-task) > JSONL detection (fix-task).
// Returns false if no env issue found or env-fix limit exceeded.
func (r *Runner) checkEnvRecovery(ctx context.Context, raw *session.RawResult, sessionID string, taskEsc *TaskEscalation, taskText string, log *RunLogger) bool {
	output := string(raw.Stdout)

	// Priority 1: ENV_BLOCKED → halt/gate.
	if desc := ParseEnvBlocked(output); desc != "" {
		log.Warn("env blocked", "description", desc)
		taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
			StepName: "ENV_BLOCKED", Action: "halt", Result: desc,
		})
		r.persistEscalation(TaskHash(taskText), taskEsc)

		if r.Cfg.GatesEnabled && r.EmergencyGatePromptFn != nil {
			gateText := fmt.Sprintf("=== ENVIRONMENT BLOCKED ===\n\n%s\n\nManual intervention required.", desc)
			_, gateErr := r.EmergencyGatePromptFn(ctx, gateText)
			if gateErr != nil {
				log.Warn("env blocked gate error", "error", gateErr.Error())
			}
		} else {
			if haltErr := r.handleHalt(ctx, taskEsc); haltErr != nil {
				log.Warn("env blocked halt error", "error", haltErr.Error())
			}
		}
		return true
	}

	// Priority 2: ENV_SETUP → generate fix-task.
	if desc, fixCmd := ParseEnvSetup(output); desc != "" {
		if taskEsc.EnvFixCount >= 2 {
			log.Warn("env fix limit reached", "count", fmt.Sprintf("%d", taskEsc.EnvFixCount), "task", taskText)
			return false // fallback to stuck detection
		}
		issue := EnvIssue{
			Category: "env_setup_signal",
			Detail:   desc,
			FixCmd:   fixCmd,
			Count:    1,
		}
		return r.envRecovery(ctx, issue, taskEsc, taskText, log)
	}

	// Priority 3: JSONL detection fallback.
	jsonlPath, pathErr := BuildJSONLPath(r.Cfg.ProjectRoot, sessionID)
	if pathErr != nil {
		log.Warn("jsonl path construction failed", "error", pathErr.Error())
		return false
	}
	issues, detectErr := DetectEnvIssues(jsonlPath)
	if detectErr != nil {
		log.Warn("jsonl env detection failed", "error", detectErr.Error())
		return false
	}
	if len(issues) == 0 {
		return false
	}

	if taskEsc.EnvFixCount >= 2 {
		log.Warn("env fix limit reached", "count", fmt.Sprintf("%d", taskEsc.EnvFixCount), "task", taskText)
		return false // fallback to stuck detection
	}

	return r.envRecovery(ctx, issues[0], taskEsc, taskText, log)
}

// envRecovery generates a fix-task for an environment issue and inserts it before the current task.
// Checks IsDangerousCommand on fix commands. On success, increments EnvFixCount and persists state.
// Returns true if fix-task was successfully created and inserted.
func (r *Runner) envRecovery(ctx context.Context, issue EnvIssue, taskEsc *TaskEscalation, taskText string, log *RunLogger) bool {
	// Safety check: dangerous fix commands.
	if issue.FixCmd != "" && IsDangerousCommand(issue.FixCmd) {
		log.Warn("env fix command blocked (dangerous)", "cmd", issue.FixCmd, "category", issue.Category)
		return false
	}

	genFn := GenerateEnvFixTask
	if r.GenerateEnvFixFn != nil {
		genFn = r.GenerateEnvFixFn
	}

	var fixTaskText string
	genErr := r.retryEscalationCall(ctx, "env-fix-gen", func() error {
		var err error
		fixTaskText, err = genFn(ctx, r.Cfg, issue, taskText)
		return err
	})
	if genErr != nil {
		log.Warn("env fix task generation failed", "error", genErr.Error(), "category", issue.Category)
		return false
	}

	if insertErr := InsertTaskBefore(r.TasksFile, taskText, fixTaskText); insertErr != nil {
		log.Warn("env fix task insertion failed", "error", insertErr.Error())
		return false
	}

	taskEsc.EnvFixCount++
	taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
		StepName: "ENV_RECOVERY", Action: "fix-task", Result: issue.Category,
	})
	r.persistEscalation(TaskHash(taskText), taskEsc)

	log.Info("env recovery", "category", issue.Category, "fix_task", fixTaskText)
	return true
}
