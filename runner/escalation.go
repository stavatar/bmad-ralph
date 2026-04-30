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

//go:embed prompts/smoke-test.md
var smokeTestTemplate string

// actionRE matches the diagnostic-router verdict action
// "ACTION: continue|rewrite|prerequisite|decompose|epic_regen|smoke_test" (case-insensitive).
// Order matters: "prerequisite" before "rewrite" prevents partial matches on substrings.
// AC-D3.1 extends the original three verdicts with decompose/epic_regen/smoke_test.
var actionRE = regexp.MustCompile(`(?i)ACTION:\s*(continue|rewrite|prerequisite|decompose|epic_regen|smoke_test)`)

// reasonRE matches "REASON: explanation" (case-insensitive, greedy to end of line).
var reasonRE = regexp.MustCompile(`(?i)REASON:\s*(.+)`)

// analysisRE matches "ANALYSIS: ..." in the diagnostic-router response (Story 31-2).
// (?is) flags: case-insensitive (i) + DOTALL (s) so . matches \n. The capture is
// non-greedy and stops at the next ACTION:/REASON: line OR end of input — supports
// multi-line ANALYSIS while not swallowing later fields. Backward compat: when the
// response uses the old 2-line ACTION/REASON format, this regex finds no match
// and DiagnosticResult.Analysis stays empty.
var analysisRE = regexp.MustCompile(`(?is)ANALYSIS:\s*(.+?)(?:\n(?:ACTION|REASON):|$)`)

// verdictRE matches "VERDICT: agree|disagree" in the CrossModelSmokeTest response
// (AC-D4.1). Case-insensitive.
var verdictRE = regexp.MustCompile(`(?i)VERDICT:\s*(agree|disagree)`)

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
	escalationRetry        escalationAction = iota + 1 // retry current task
	escalationRewrite                                  // rewrite task description
	escalationEpicRegen                                // regenerate the epic plan
	escalationHalt                                     // halt run, call human (no skip allowed per R-2)
	escalationSkipFindings                             // D.4: smoke test disagreed with reviewer — accept task as clean (AC-D4.3)
)

// EscalationStep records what happened at each escalation ladder step.
type EscalationStep struct {
	StepName string `json:"step"`
	Action   string `json:"action"`
	Result   string `json:"result"`
}

// CurrentEscalationStateVersion is the current version of TaskEscalation
// JSON-encoding (Story 31-1). State files written by pre-v3.2 ralph code do
// not have a `state_version` field — JSON unmarshal yields zero, which
// LoadEscalationState detects as the migration trigger.
const CurrentEscalationStateVersion = 1

// ErrEnvFixLimit is returned when the env-fix count limit (2) is exceeded for a task.
var ErrEnvFixLimit = errors.New("env fix limit reached")

// TaskEscalation tracks per-task escalation state throughout the execute loop.
// Created fresh at the start of each task, mutated during execution, removed on task completion.
// Persisted to .ralph/escalation-state.json after each handler for crash recovery (Story 25.5).
// On restart, LoadEscalationState restores fields (WasRewritten, ErrorInjectionRetries, etc.).
//
// Story 31-1 (Epic 31) added StateVersion (migration sentinel) and three recovery-memory
// fields (RecoveryAttempts, LastDiagnosticVerdict, LastDiagnosticReason). RecoveryAttempts
// is incremented by applyRecoveryReset after each escalationRewrite/escalationEpicRegen
// returned by handle*-functions; handleExhausted halts on RecoveryAttempts >=
// cfg.MaxRecoveryAttempts (economic-budget convergence guarantee).
type TaskEscalation struct {
	// ErrorInjectionRetries — per-task accumulator of stuck-detection error
	// injections. Incremented by handleStuck Step 1; NOT reset by
	// applyRecoveryReset (counter persists across rewrite/epic_regen recovery
	// actions, mirroring pre-Story-31-1 semantics). Story 31-3: gate for
	// "Step 1 only on first stuck occurrence" (ErrorInjectionRetries < 1) —
	// after that, handleStuck delegates to runDiagnosticAndRoute.
	ErrorInjectionRetries int `json:"error_injection_retries"`
	// WasRewritten — informational flag, set after handleRewrite succeeds
	// (see handleRewrite in this file for the setter). Preserved on the struct
	// for EscalationHistory post-mortem analysis. Story 31-3: NOT used for
	// routing — was M-2 fast-path trigger in handleStuck before; that fast
	// path is removed.
	WasRewritten            bool             `json:"was_rewritten"`
	DiagnosticDone          bool             `json:"diagnostic_done"`
	DiagnosticContinueCount int              `json:"diagnostic_continue_count"`
	EnvFixCount             int              `json:"env_fix_count"`
	EnvFixStashRef          string           `json:"env_fix_stash_ref,omitempty"` // Story 29-4 (E-1b): stash ref ("stash@{0}") set by envRecovery before fix-task; consumed by StashPop on the next iteration of the original task. Persisted because the value must survive the fix-task iteration in between (a separate taskEsc) and crash recovery is best-effort: on restart, if the stash no longer exists (manual `git stash drop` or auto-cleanup), StashPop is a no-op-with-error and we continue gracefully.
	StateVersion            int              `json:"state_version"`               // Story 31-1: migration sentinel; 0 = pre-v3.2 (LoadEscalationState resets DiagnosticDone), 1 = v3.2+ (CurrentEscalationStateVersion). persistEscalation always sets to CurrentEscalationStateVersion before write.
	RecoveryAttempts        int              `json:"recovery_attempts"`           // Story 31-1: total recovery actions per task (incremented by applyRecoveryReset on escalationRewrite/escalationEpicRegen). handleExhausted halts at >= cfg.MaxRecoveryAttempts.
	LastDiagnosticVerdict   string           `json:"last_diagnostic_verdict"`     // Story 31-1: last verdict chosen by RunDiagnostic ("rewrite" | "epic_regen" | "decompose" | ""); fact for next diagnostic call's Previous Recovery section (Story 31-2 reads).
	LastDiagnosticReason    string           `json:"last_diagnostic_reason"`      // Story 31-1: rationale for the last verdict, for diagnostic memory (Story 31-2 reads).
	BlockerReason           string           `json:"-"`
	OriginalTaskBackup      string           `json:"-"`
	CurrentTaskText         string           `json:"-"` // current task text for RewriteParams (set when task starts)
	CurrentTaskLineNum      int              `json:"-"` // 1-based line number of task in sprint-tasks.md; used by ReplaceTaskByLine to avoid double-prefix bug. 0 after crash-recovery unmarshal → handleRewrite falls back to legacy ReplaceTask.
	CurrentTaskEpicID       string           `json:"-"` // BMAD epic filename stem parsed from nearby `source:` annotation (e.g., "epic-9-import"). Empty when not BMAD format or no source found. Used as hint in extractEpicID.
	CurrentTaskDepth        int              `json:"-"` // Decomposition depth of the current task. 0 = root task (no DECOMPOSED marker), N>0 = subtask produced by N recursive DecomposeTask calls. Derived from TaskEntry.Depth at execute() loop start. json:"-" — crash-recovery loses this; restart re-parses marker via ScanTasks (AC-D2.2).
	DecomposedFrom          string           `json:"-"` // sha256_hex_12 hash of the parent task text this task was decomposed from. Empty for root tasks. json:"-" — runtime-only telemetry, crash-recovery loses it (AC-D2.2).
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
//
// Story 31-2 (Epic 31) added Analysis: the optional ANALYSIS field that the
// new 3-line response format requires Haiku to produce BEFORE choosing ACTION.
// Backward compat: when the model emits the old 2-line ACTION/REASON response,
// Analysis is the empty string and the run proceeds with Action/Reason as before.
type DiagnosticResult struct {
	Action   string
	Reason   string
	Analysis string // Story 31-2: ANALYSIS line ("" when old 2-line format)
}

// RunVerifyCommand executes the user-configured verify command (e.g., "go test ./...")
// and returns combined stdout+stderr output. Output is truncated to DefaultVerifyOutputMax
// characters with a "[TRUNCATED]" marker appended when truncation occurs.
// Returns ("", nil) when VerifyCommand is empty (no-op).
// On command failure (non-zero exit), output is still returned (test failures produce useful output).
// Only truly broken execution (command not found) returns an error.
//
// Story 32-0: log is an optional *RunLogger (nil-safe); when present the
// function emits a DEBUG line before invocation and a DEBUG (success) or INFO
// (failure) line after, including duration_ms and a stderr_snippet bounded by
// DefaultStderrSnippetSize. CombinedOutput is intentionally retained — verify
// scripts (e.g., "go test ./...") interleave stdout/stderr and consumers
// expect the merged stream.
func RunVerifyCommand(ctx context.Context, cfg *config.Config, log *RunLogger) (string, error) {
	if cfg.VerifyCommand == "" {
		return "", nil
	}

	if log != nil {
		log.Debug("verify command starting",
			"command", cfg.VerifyCommand,
			"dir", cfg.ProjectRoot,
		)
	}

	cmd := exec.CommandContext(ctx, "sh", "-c", cfg.VerifyCommand)
	cmd.Dir = cfg.ProjectRoot
	start := time.Now()
	out, err := cmd.CombinedOutput()
	elapsed := time.Since(start)
	output := string(out)

	// Command not found or exec failure with no output — propagate error.
	if err != nil && len(out) == 0 {
		if log != nil {
			log.Info("verify command failed",
				"command", cfg.VerifyCommand,
				"duration_ms", fmt.Sprintf("%d", elapsed.Milliseconds()),
				"error", err.Error(),
			)
		}
		return "", fmt.Errorf("runner: verify command: %w", err)
	}

	// Truncate to DefaultVerifyOutputMax characters.
	if len(output) > config.DefaultVerifyOutputMax {
		output = output[:config.DefaultVerifyOutputMax] + "\n[TRUNCATED]"
	}

	if log != nil {
		if err != nil {
			snippet := output
			if len(snippet) > DefaultStderrSnippetSize {
				snippet = snippet[:DefaultStderrSnippetSize]
			}
			log.Info("verify command failed",
				"command", cfg.VerifyCommand,
				"duration_ms", fmt.Sprintf("%d", elapsed.Milliseconds()),
				"stderr_snippet", snippet,
			)
		} else {
			log.Debug("verify command finished",
				"duration_ms", fmt.Sprintf("%d", elapsed.Milliseconds()),
			)
		}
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
//
// Story 31-3 added LastDiagnosticVerdict and IsEscalatedTier — populated by
// runDiagnosticAndRoute helper before invoking RunDiagnostic. Story 31-2 will
// read LastDiagnosticVerdict in the prompt's Previous Recovery Attempt section;
// Story 31-4 will read IsEscalatedTier to render the Diagnostic Tier section.
//
// Story 31-2 added LastDiagnosticReason, RecoveryAttempts, EscalationHistory,
// RecentCommits — rich factual context for diagnostic memory across recovery
// cycles. populated by runDiagnosticAndRoute from taskEsc + Git.LogForTask.
// Read by the prompt template via the conditional "Previous Recovery Attempt",
// "Escalation History", and "Recent Commits for This Task" sections.
type DiagnosticParams struct {
	TaskText              string           // task description
	VerifyOutput          string           // verify command output (optional)
	Learnings             string           // accumulated learnings (optional)
	FileTree              string           // project file tree (optional)
	DirtyFiles            string           // uncommitted file list (optional)
	LastDiagnosticVerdict string           // Story 31-3: sentinel-protected previous verdict; Story 31-2 reads in prompt
	IsEscalatedTier       bool             // Story 31-3: RecoveryAttempts >= 1; Story 31-4 reads for tier section
	RecentFindings        string           // review-findings.md content (optional, AC-D3.5)
	LastDiagnosticReason  string           // Story 31-2: rationale for the previous verdict (Story 31-1 field)
	RecoveryAttempts      int              // Story 31-2: total recovery actions on this task (Story 31-1 field)
	EscalationHistory     []EscalationStep // Story 31-2: last <= 5 events (defensive copy + clamp)
	RecentCommits         []string         // Story 31-2: last <= 5 commit subjects with [task:hash] tag
	ModelName             string           // Story 31-4: current attempt's model (cfg.DiagnosticModelForAttempt(RecoveryAttempts)); RunDiagnostic forwards to session.Options.Model
	PreviousModel         string           // Story 31-4: prior attempt's model (cfg.DiagnosticModelForAttempt(RecoveryAttempts-1)); rendered into the Diagnostic Tier prompt section
}

// formatEscalationHistory renders a slice of EscalationStep as a multi-line
// bulleted block for the diagnostic prompt's "## Escalation History" section
// (Story 31-2). Format: "- [STEP_NAME] action=<action> result=<result>".
// Empty input produces empty output (caller's HasEscalationHistory flag should
// gate the section, but the helper is also safe on empty input).
func formatEscalationHistory(history []EscalationStep) string {
	if len(history) == 0 {
		return ""
	}
	var sb strings.Builder
	for i, step := range history {
		if i > 0 {
			sb.WriteString("\n")
		}
		fmt.Fprintf(&sb, "- [%s] action=%s result=%s", step.StepName, step.Action, step.Result)
	}
	return sb.String()
}

// RunDiagnostic runs a Haiku diagnostic session to determine the best recovery action.
// Returns DiagnosticResult with Action (one of "continue", "rewrite", "prerequisite",
// "decompose", "epic_regen", "smoke_test"), a one-line Reason, and (Story 31-2)
// an optional Analysis field parsed from the new 3-line ANALYSIS/ACTION/REASON
// response format.
//
// On unparseable response, defaults to Action="decompose" (AC-D3.3): decompose is the
// only action with a convergence guarantee, so it is the safest fallback when the
// router cannot classify the failure. Story 31-2 backward compat: responses that
// omit the ANALYSIS line still parse correctly with Analysis="".
func RunDiagnostic(ctx context.Context, cfg *config.Config, params DiagnosticParams) (*DiagnosticResult, error) {
	td := config.TemplateData{
		HasVerifyOutput:      params.VerifyOutput != "",
		HasLearnings:         params.Learnings != "",
		HasFileTree:          params.FileTree != "",
		HasDirtyFiles:        params.DirtyFiles != "",
		HasRecentFindings:    params.RecentFindings != "",
		HasPreviousVerdict:   params.LastDiagnosticVerdict != "",
		HasEscalationHistory: len(params.EscalationHistory) > 0,
		HasRecentCommits:     len(params.RecentCommits) > 0,
		// Story 31-4 (Epic 31): Diagnostic Tier section gates only when the
		// recovery loop escalated to a stronger model AND the chosen model
		// differs from the previous one — the latter guard keeps the section
		// off when escalation is configured shorter than the recovery budget
		// (both ModelName and PreviousModel fall back to cfg.DiagnosticModel).
		IsEscalatedTier: params.IsEscalatedTier && params.ModelName != params.PreviousModel,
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
	if params.RecentFindings != "" {
		replacements["__RECENT_FINDINGS__"] = params.RecentFindings
	}
	// Story 31-2: rich factual context replacements. When the Previous
	// Recovery Attempt section is rendered (HasPreviousVerdict=true),
	// ALL placeholders inside that section must be set — otherwise
	// AssemblePrompt's post-validation rejects the template with
	// "unreplaced placeholders". Empty reason / zero attempts are
	// substituted as empty strings (the section's bullet still renders,
	// just without value). Story 31-3 sentinel `<unknown>` flows through
	// the same path: HasPreviousVerdict=true, reason may still be empty.
	if params.LastDiagnosticVerdict != "" {
		replacements["__LAST_VERDICT__"] = params.LastDiagnosticVerdict
		replacements["__LAST_REASON__"] = params.LastDiagnosticReason
		replacements["__RECOVERY_ATTEMPTS__"] = fmt.Sprintf("%d", params.RecoveryAttempts)
	}
	if len(params.EscalationHistory) > 0 {
		replacements["__ESCALATION_HISTORY__"] = formatEscalationHistory(params.EscalationHistory)
	}
	if len(params.RecentCommits) > 0 {
		replacements["__RECENT_COMMITS__"] = strings.Join(params.RecentCommits, "\n")
	}
	// Story 31-4: model-escalation placeholders for the Diagnostic Tier
	// section. Gated by the same IsEscalatedTier guard used in TemplateData
	// so an empty/disabled escalation never produces unreplaced placeholders.
	if td.IsEscalatedTier {
		if params.ModelName != "" {
			replacements["__MODEL_NAME__"] = params.ModelName
		}
		if params.PreviousModel != "" {
			replacements["__PREVIOUS_MODEL__"] = params.PreviousModel
		}
		// __LAST_VERDICT__ is already set by Story 31-2 logic above when
		// LastDiagnosticVerdict is non-empty (sentinel <unknown> applied by
		// runDiagnosticAndRoute on EscalatedTier with empty verdict —
		// Story 31-3 AC-1.5).
	}

	prompt, promptErr := config.AssemblePrompt(diagnosticTemplate, td, replacements)
	if promptErr != nil {
		return nil, fmt.Errorf("runner: run diagnostic: assemble prompt: %w", promptErr)
	}

	// Story 31-4: select the per-attempt model from params (populated by
	// runDiagnosticAndRoute via cfg.DiagnosticModelForAttempt). Fallback to
	// cfg.DiagnosticModel keeps RunDiagnostic backward-compatible with legacy
	// callers that construct DiagnosticParams directly without setting
	// ModelName (e.g. older tests).
	modelName := params.ModelName
	if modelName == "" {
		modelName = cfg.DiagnosticModel
	}

	opts := session.Options{
		Command:                    cfg.ClaudeCommand,
		Dir:                        cfg.ProjectRoot,
		Prompt:                     prompt,
		MaxTurns:                   2,
		Model:                      modelName,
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
		// AC-D3.3: default fallback is "decompose" (was "rewrite" prior to D.3).
		// Rationale: decompose is the only action with a convergence guarantee —
		// the subtasks it produces are strictly smaller than the parent, so recursive
		// application terminates. Defaulting to rewrite risked ping-ponging the router
		// when its output format degraded.
		return &DiagnosticResult{
			Action: "decompose",
			Reason: "unparseable diagnostic output",
		}, nil
	}

	action := strings.ToLower(actionMatch[1])
	reason := "no reason provided"
	if reasonMatch := reasonRE.FindStringSubmatch(output); reasonMatch != nil {
		reason = strings.TrimSpace(reasonMatch[1])
	}

	// Story 31-2: optional ANALYSIS field (3-line response format). Backward compat
	// with old 2-line ACTION/REASON: when ANALYSIS line is absent, analysisRE finds
	// no match and Analysis stays empty.
	analysis := ""
	if analysisMatch := analysisRE.FindStringSubmatch(output); analysisMatch != nil {
		analysis = strings.TrimSpace(analysisMatch[1])
	}

	return &DiagnosticResult{Action: action, Reason: reason, Analysis: analysis}, nil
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
//
// Story 31-3: STUCK path now uses diagnostic-driven recovery symmetrically with
// EXHAUSTED/SPINNING via runDiagnosticAndRoute helper. The old M-2 fast path
// (WasRewritten short-circuit to handleEpicRegen) and the hardcoded Step 2
// escalation (retry-counter threshold to handleRewrite) are removed; routing
// is now driven by Haiku diagnostic verdicts within the MaxRecoveryAttempts budget.
//
// Flow:
//  1. Economic-budget guard (symmetric с handleExhausted Story 31-1).
//  2. Step 1 (error injection): only on first stuck occurrence
//     (ErrorInjectionRetries < 1) — injects verify_command output (or generic
//     feedback when VerifyCommand is empty) into nextAppendSysPrompt for the
//     next session, increments ErrorInjectionRetries, returns escalationRetry.
//  3. After Step 1 (ErrorInjectionRetries >= 1): delegate to
//     runDiagnosticAndRoute("STUCK_DIAGNOSTIC") — symmetric with EXHAUSTED/SPINNING.
//
// WasRewritten field is no longer used for routing decisions; setter in
// handleRewrite (see this file) is preserved for informational logging.
func (r *Runner) handleStuck(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
	log := r.logger()

	// Story 31-3: economic-budget guard (symmetric с handleExhausted Story 31-1).
	if r.Cfg.MaxRecoveryAttempts > 0 && taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
		log.Warn("[escalation] max recovery attempts reached in STUCK path, halting",
			"attempts", fmt.Sprintf("%d", taskEsc.RecoveryAttempts),
			"last_verdict", taskEsc.LastDiagnosticVerdict,
		)
		return escalationHalt, nil
	}

	// Story 31-3: Step 1 (error injection) — only on first stuck occurrence.
	if taskEsc.ErrorInjectionRetries < 1 {
		var injection string
		if r.Cfg.VerifyCommand != "" {
			verifyOutput, verifyErr := RunVerifyCommand(ctx, r.Cfg, r.logger())
			if verifyErr != nil {
				log.Warn("verify command error during stuck handling", "error", verifyErr.Error())
			}
			if verifyOutput != "" {
				injection = "[KNOWN ERRORS from verify_command:]\n" + verifyOutput
			}
		}
		if injection == "" {
			injection = "Task is stuck — no commit in recent attempts. Try a fundamentally different approach."
		}
		r.nextAppendSysPrompt = injection
		taskEsc.ErrorInjectionRetries++
		return escalationRetry, nil
	}

	// Story 31-3: delegate to diagnostic-driven routing (symmetric EXHAUSTED/SPINNING).
	return r.runDiagnosticAndRoute(ctx, taskEsc, "STUCK_DIAGNOSTIC")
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

// applyRecoveryReset records a successful diagnostic-driven recovery action and
// prepares the task for the next exhaustion cycle (Story 31-1 / Epic 31).
//
// Mutates taskEsc:
//   - DiagnosticDone = false (next exhaustion re-triggers RunDiagnostic with
//     factual memory of this verdict)
//   - RecoveryAttempts++ (economic-budget counter; handleExhausted halts when
//     RecoveryAttempts >= cfg.MaxRecoveryAttempts)
//   - LastDiagnosticVerdict = verdict ("rewrite" | "epic_regen")
//   - LastDiagnosticReason  = reason
//
// Then persists the state via persistEscalation (best-effort).
//
// taskText is taken as a parameter and NOT read from taskEsc.CurrentTaskText —
// CurrentTaskText is `json:"-"` and is lost after crash recovery. Every Execute
// loop callsite has taskText in scope.
//
// Called from FOUR Execute-loop callsites (all four handle*-functions that can
// return escalationRewrite/escalationEpicRegen):
//
//	EXHAUSTED       (runner.go ~line 2212)
//	HIGH_FILL_PCT   (runner.go ~line 2539)
//	FILTER_TO_ZERO  (runner.go ~line 2919)
//	SPINNING        (runner.go ~line 3038)
//
// Does NOT increment for escalationRetry (handler returned retry — task
// context unchanged, e.g. continue verdict or decompose handled internally
// where parent is replaced by subtasks; convergence for decomposition is
// bounded by MaxDecomposeDepth, not MaxRecoveryAttempts).
func (r *Runner) applyRecoveryReset(taskEsc *TaskEscalation, taskText, verdict, reason string) {
	taskEsc.DiagnosticDone = false
	taskEsc.RecoveryAttempts++
	taskEsc.LastDiagnosticVerdict = verdict
	taskEsc.LastDiagnosticReason = reason
	r.persistEscalation(TaskHash(taskText), taskEsc)
}

// handleExhausted processes a task that exhausted all execute attempts (Step 0).
// Story 31-3 refactor: economic-budget guard (Story 31-1) + delegate to the
// shared runDiagnosticAndRoute helper which performs context gathering, the
// 6-verdict switch, telemetry append, and sentinel handling. This shrinks the
// inline body from ~70 lines to ~12 and gains RecentFindings (review-findings.md)
// in the diagnostic context — pre-31-3 inline body did not read that file
// (closure of validator R6 «асимметрия context coverage»).
//
// 6-verdict rubric (continue/rewrite/prerequisite/decompose/epic_regen/smoke_test)
// and AC-D3.3 fallback to handleDecompose (RunDiagnostic error / unknown verdict)
// are now centralized in runDiagnosticAndRoute.
//
// Story 31-1 economic-budget guard remains at the top of this function: when
// RecoveryAttempts >= cfg.MaxRecoveryAttempts the function returns escalationHalt
// without invoking the helper, saving the Haiku spend after the budget is exhausted.
func (r *Runner) handleExhausted(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
	log := r.logger()

	// Story 31-1: economic-budget guard. Halts before invoking diagnostic when the
	// total recovery actions reach cfg.MaxRecoveryAttempts. NOT a verdict-selection
	// rule — a budget limit. Haiku remains free to choose any verdict (including
	// repeating one) within the budget.
	if r.Cfg.MaxRecoveryAttempts > 0 && taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
		log.Warn("[escalation] max recovery attempts reached, halting for human review",
			"attempts", fmt.Sprintf("%d", taskEsc.RecoveryAttempts),
			"last_verdict", taskEsc.LastDiagnosticVerdict,
		)
		return escalationHalt, nil
	}

	// Story 31-3: delegate to extended helper (DRY-fix; gains RecentFindings).
	return r.runDiagnosticAndRoute(ctx, taskEsc, "EXHAUSTED_DIAGNOSTIC")
}

// handleSpinning routes a spinning task (no meaningful progress despite activity)
// using diagnostic-driven routing (AC-D2.4, AC-D2.6).
//
// Story 31-3 refactor: the inline router-call + 6-verdict switch is replaced by
// a single delegation to runDiagnosticAndRoute. Behavior is preserved (same
// 6-verdict rubric continue/rewrite/prerequisite/decompose/epic_regen/smoke_test
// + default → handleDecompose + M-1 continue-limit invariant — all now centralized
// in the helper). The helper also appends an EscalationStep entry with
// StepName="SPINNING_DIAGNOSTIC" — closing the pre-31-3 telemetry asymmetry where
// SPINNING did not record diagnostic invocations in EscalationHistory.
//
// WasRewritten remains an informational struct field (no longer used for routing).
func (r *Runner) handleSpinning(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
	return r.runDiagnosticAndRoute(ctx, taskEsc, "SPINNING_DIAGNOSTIC")
}

// handleFilterToZero routes a filter-to-zero escalation (Story 28.3): the
// progressive review filter dropped every finding, but at least one of the
// dropped findings had severity above LOW (so we cannot safely accept the
// task as clean). It owns its own diagnostic-router call and EscalationHistory
// channel ("FILTER_TO_ZERO") — separate from handleSpinning ("SPINNING") to
// keep telemetry channels distinct (HIGH #4 v2.16-review) and to avoid the
// infinite-loop class of bugs that motivated the v2.17 redesign.
//
// Routing mirrors handleSpinning's enum-switch-completeness invariant:
//   - "continue":    return escalationRetry — caller (Execute loop) will
//     ClearFindingsFile and continue the review cycle.
//     NOTE: filter-to-zero does NOT impose its own per-task
//     DiagnosticContinueCount limit because the outer
//     `filterToZeroEscalationsForTask >= cfg.FilterToZeroEscalationLimit`
//     guard already bounds the loop.
//   - "rewrite":     delegate to handleRewrite.
//   - "prerequisite":delegate to handleEpicRegen (symmetric with handleSpinning).
//   - "decompose":   delegate to handleDecompose.
//   - "epic_regen":  delegate to handleEpicRegen.
//   - "smoke_test":  delegate to handleSmokeTest.
//   - default / router-error: log + return escalationHalt so the caller halts
//     with ErrFilterToZeroLimitReached (the unknown-verdict guard mandated by AC-9).
//
// EscalationStep with StepName="FILTER_TO_ZERO" is appended by the caller after
// this method returns — keeping the append at the call site mirrors the
// handleSpinning pattern (see runner.go SPINNING block) and lets the caller
// record the chosen escalationAction in the Action field.
func (r *Runner) handleFilterToZero(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, *DiagnosticResult, error) {
	log := r.logger()

	diag, err := r.callDiagnosticRouter(ctx, taskEsc)
	if err != nil {
		log.Warn("[escalation] filter-to-zero diagnostic router failed, halting", "error", err.Error())
		return escalationHalt, nil, nil
	}

	log.Info("[escalation] filter-to-zero diagnostic", "action", diag.Action, "reason", diag.Reason)

	switch diag.Action {
	case "continue":
		return escalationRetry, diag, nil
	case "rewrite":
		act, hErr := r.handleRewrite(ctx, taskEsc)
		return act, diag, hErr
	case "prerequisite":
		act, hErr := r.handleEpicRegen(ctx, taskEsc)
		return act, diag, hErr
	case "decompose":
		act, hErr := r.handleDecompose(ctx, taskEsc)
		return act, diag, hErr
	case "epic_regen":
		act, hErr := r.handleEpicRegen(ctx, taskEsc)
		return act, diag, hErr
	case "smoke_test":
		act, hErr := r.handleSmokeTest(ctx, taskEsc)
		return act, diag, hErr
	default:
		log.Warn("[escalation] unknown diagnostic verdict in filter-to-zero, halting",
			"verdict", diag.Action,
			"reason", diag.Reason,
		)
		return escalationHalt, diag, nil
	}
}

// runDiagnosticAndRoute is the unified diagnostic-driven recovery router (Story 31-3).
// Replaces and extends pre-31-3 callDiagnosticRouter (which only gathered context
// and returned *DiagnosticResult) — now it also performs the 6-verdict switch
// and returns the resolved escalationAction.
//
// stepName identifies the calling path for EscalationHistory telemetry — must be
// one of: "EXHAUSTED_DIAGNOSTIC", "STUCK_DIAGNOSTIC", "SPINNING_DIAGNOSTIC".
// (FILTER_TO_ZERO continues to use the FTZ-specific path because EscalationHistory
// append happens on the runner.go caller side with FTZ-specific verdict logging.)
//
// Behavior:
//  1. Gather context (verify_output, file_tree, learnings, dirty_files,
//     recent_findings) — same as pre-31-3 callDiagnosticRouter.
//  2. Compute IsEscalatedTier = (RecoveryAttempts >= 1) and apply sentinel
//     <unknown> on params.LastDiagnosticVerdict when IsEscalatedTier && empty.
//     Sentinel placement here (not in caller handlers) ensures symmetric
//     protection for ALL three calling paths (AC-1.5 / MEDIUM #1 v3.4 fix).
//  3. Call RunDiagnostic (or r.RunDiagnosticFn injected mock).
//  4. Append EscalationStep{StepName: stepName, Action: "diagnostic", Result: ...}
//     to taskEsc.EscalationHistory — telemetry-symmetric for all callers
//     (CRITICAL #3 v3.2 fix; closes retro Story D.4 «Asymmetric telemetry on
//     parallel code paths»). On RunDiagnostic error: append with Result: "error".
//  5. Switch on result.Action — same 6-verdict rubric as pre-31-3 handleSpinning
//     (continue/rewrite/prerequisite/decompose/epic_regen/smoke_test). M-1
//     invariant preserved: continue with DiagnosticContinueCount >= 1 → fall
//     through to handleDecompose.
//  6. RunDiagnostic error or unknown verdict → handleDecompose (AC-D3.3 fallback).
//
// NOTE (helper composition, NEW #6 v3.3): runDiagnosticAndRoute does NOT call
// applyRecoveryReset. Counter-increment happens in Execute loop callsite via
// applyRecoveryReset AFTER this helper's caller (handleExhausted/handleStuck/
// handleSpinning) returns the recovery action.
//
// Covered by TestRunDiagnosticAndRoute_AllSixVerdicts,
// TestRunDiagnosticAndRoute_AppendEscalationHistory_*Path,
// TestRunDiagnosticAndRoute_EmptyLastVerdict_*Path_AppliesSentinel.
func (r *Runner) runDiagnosticAndRoute(ctx context.Context, taskEsc *TaskEscalation, stepName string) (escalationAction, error) {
	log := r.logger()

	// Gather context (preserved from pre-31-3 callDiagnosticRouter).
	verifyOutput, verifyErr := RunVerifyCommand(ctx, r.Cfg, r.logger())
	if verifyErr != nil {
		log.Warn("[escalation] verify command error during diagnostic router", "error", verifyErr.Error())
	}
	fileTree := getFileTree(ctx, r.Cfg.ProjectRoot)
	learnings := getLearningsContent(r.Cfg.ProjectRoot)

	var dirtyFiles string
	if dirty, dErr := r.Git.DirtyFiles(ctx); dErr == nil && len(dirty) > 0 {
		dirtyFiles = strings.Join(dirty, "\n")
	}

	recentFindings := r.readRecentFindings()

	// Story 31-3 AC-1.5: sentinel <unknown> for empty verdict on EscalatedTier.
	// Sentinel placement here (not in caller handlers) ensures symmetric
	// protection across EXHAUSTED/STUCK/SPINNING paths.
	isEscalatedTier := taskEsc.RecoveryAttempts >= 1
	lastVerdict := taskEsc.LastDiagnosticVerdict
	if isEscalatedTier && lastVerdict == "" {
		lastVerdict = "<unknown>"
	}

	// Story 31-4 (Epic 31): pick the per-attempt model + the prior attempt's
	// model for the Diagnostic Tier prompt section. Both fall back to
	// cfg.DiagnosticModel when DiagnosticModelEscalation is empty / shorter
	// than the recovery budget, in which case ModelName == PreviousModel and
	// the Tier section gate (IsEscalatedTier && ModelName != PreviousModel,
	// applied in RunDiagnostic) suppresses rendering the section.
	modelName := r.Cfg.DiagnosticModelForAttempt(taskEsc.RecoveryAttempts)
	previousModel := r.Cfg.DiagnosticModelForAttempt(taskEsc.RecoveryAttempts - 1)
	if isEscalatedTier && modelName != previousModel {
		log.Info("[diagnostic] tier=escalated",
			"attempt", fmt.Sprintf("%d", taskEsc.RecoveryAttempts),
			"model", modelName,
			"previous_model", previousModel,
			"step", stepName,
		)
	}

	// Story 31-2: rich factual context populated from taskEsc + Git.LogForTask.
	// Graceful degradation on git failure — recovery memory is nice-to-have, not
	// critical for diagnostic correctness.
	recentCommits, recentErr := r.Git.LogForTask(ctx, TaskHash(taskEsc.CurrentTaskText), 5)
	if recentErr != nil {
		log.Warn("[escalation] git log for task failed during diagnostic",
			"step", stepName, "error", recentErr.Error())
		recentCommits = []string{}
	}

	// Story 31-2: clamp + defensive copy для EscalationHistory. Clamp to last 5
	// events keeps the prompt within reasonable size; defensive copy prevents
	// downstream mutations to taskEsc.EscalationHistory from racing with the
	// rendered prompt buffer.
	const maxHistoryInPrompt = 5
	historySlice := taskEsc.EscalationHistory
	if len(historySlice) > maxHistoryInPrompt {
		historySlice = historySlice[len(historySlice)-maxHistoryInPrompt:]
	}
	historyCopy := append([]EscalationStep(nil), historySlice...)

	params := DiagnosticParams{
		TaskText:              taskEsc.CurrentTaskText,
		VerifyOutput:          verifyOutput,
		Learnings:             learnings,
		FileTree:              fileTree,
		DirtyFiles:            dirtyFiles,
		RecentFindings:        recentFindings,
		LastDiagnosticVerdict: lastVerdict,
		IsEscalatedTier:       isEscalatedTier,
		// Story 31-2: rich factual context.
		LastDiagnosticReason: taskEsc.LastDiagnosticReason,
		RecoveryAttempts:     taskEsc.RecoveryAttempts,
		EscalationHistory:    historyCopy,
		RecentCommits:        recentCommits,
		// Story 31-4: progressive model escalation.
		ModelName:     modelName,
		PreviousModel: previousModel,
	}

	diagFn := RunDiagnostic
	if r.RunDiagnosticFn != nil {
		diagFn = r.RunDiagnosticFn
	}
	result, diagErr := diagFn(ctx, r.Cfg, params)
	if diagErr != nil {
		// Story 31-3 (operational extension of Epic AC-15): telemetry-symmetric
		// EscalationHistory append even on error path so post-mortem analysis
		// sees that diagnostic was attempted and failed.
		taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
			StepName: stepName,
			Action:   "diagnostic",
			Result:   "error",
		})
		log.Warn("[escalation] diagnostic failed, defaulting to decompose",
			"step", stepName, "error", diagErr.Error())
		return r.handleDecompose(ctx, taskEsc)
	}

	log.Info("[escalation] diagnostic", "step", stepName, "action", result.Action, "reason", result.Reason)

	// Story 31-3 AC-11/AC-12/AC-12.5: telemetry-symmetric append (CRITICAL #3 v3.2 fix).
	taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
		StepName: stepName,
		Action:   "diagnostic",
		Result:   result.Action,
	})

	switch result.Action {
	case "continue":
		if taskEsc.DiagnosticContinueCount >= 1 {
			log.Warn("[escalation] continue limit reached, forcing decompose", "step", stepName)
			return r.handleDecompose(ctx, taskEsc)
		}
		taskEsc.DiagnosticContinueCount++
		return escalationRetry, nil
	case "rewrite":
		return r.handleRewrite(ctx, taskEsc)
	case "prerequisite":
		return r.handleEpicRegen(ctx, taskEsc)
	case "decompose":
		return r.handleDecompose(ctx, taskEsc)
	case "epic_regen":
		return r.handleEpicRegen(ctx, taskEsc)
	case "smoke_test":
		return r.handleSmokeTest(ctx, taskEsc)
	default:
		log.Warn("[escalation] unknown diagnostic action, defaulting to decompose",
			"step", stepName, "action", result.Action)
		return r.handleDecompose(ctx, taskEsc)
	}
}

// callDiagnosticRouter is a FTZ-specific lite version of the diagnostic router
// (Story 31-3 Variant A): it gathers context and returns *DiagnosticResult so
// the FILTER_TO_ZERO / HIGH_FILL_PCT callers in runner.go can append a
// FTZ-specific EscalationStep entry on the caller side using ftzDiag.Reason.
// The primary diagnostic-driven path (EXHAUSTED/STUCK/SPINNING) uses
// runDiagnosticAndRoute which is signature-compatible with handle* — but FTZ
// retains this lite version because its caller-side EscalationHistory append
// pattern depends on the *DiagnosticResult return shape (StepName="FILTER_TO_ZERO"
// / "HIGH_FILL_PCT" with custom verdict-derived Action/Result fields not produced
// by runDiagnosticAndRoute's centralized telemetry).
//
// Review findings are read from <ProjectRoot>/review-findings.md when present —
// this gives the router the same evidence that triggered the FTZ. A missing file
// is expected and produces an empty RecentFindings (no error); other read errors
// are logged as warnings but do not abort the call (graceful degradation).
//
// Uses r.RunDiagnosticFn when set (test injection), otherwise the real RunDiagnostic.
func (r *Runner) callDiagnosticRouter(ctx context.Context, taskEsc *TaskEscalation) (*DiagnosticResult, error) {
	verifyOutput, verifyErr := RunVerifyCommand(ctx, r.Cfg, r.logger())
	if verifyErr != nil {
		r.logger().Warn("[escalation] verify command error during diagnostic router", "error", verifyErr.Error())
	}
	fileTree := getFileTree(ctx, r.Cfg.ProjectRoot)
	learnings := getLearningsContent(r.Cfg.ProjectRoot)

	var dirtyFiles string
	if dirty, dErr := r.Git.DirtyFiles(ctx); dErr == nil && len(dirty) > 0 {
		dirtyFiles = strings.Join(dirty, "\n")
	}

	recentFindings := r.readRecentFindings()

	params := DiagnosticParams{
		TaskText:       taskEsc.CurrentTaskText,
		VerifyOutput:   verifyOutput,
		Learnings:      learnings,
		FileTree:       fileTree,
		DirtyFiles:     dirtyFiles,
		RecentFindings: recentFindings,
	}

	diagFn := RunDiagnostic
	if r.RunDiagnosticFn != nil {
		diagFn = r.RunDiagnosticFn
	}
	return diagFn(ctx, r.Cfg, params)
}

// readRecentFindings returns the trimmed content of <ProjectRoot>/review-findings.md
// or "" when the file is absent. Other read errors (permission, is-a-directory) are
// logged via r.logger().Warn and degrade to "" — diagnostic routing must not fail
// because of missing evidence, it just decides with less information.
func (r *Runner) readRecentFindings() string {
	path := filepath.Join(r.Cfg.ProjectRoot, "review-findings.md")
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			r.logger().Warn("[escalation] read review-findings.md failed", "error", err.Error())
		}
		return ""
	}
	return strings.TrimSpace(string(data))
}

// handleDecompose splits the current spinning task into atomic subtasks using
// DecomposeTask + InsertSubtasks (AC-D2.5, AC-D2.7).
//
// Flow:
//  1. Depth guard: if CurrentTaskDepth >= cfg.MaxDecomposeDepth → fallback to
//     handleSmokeTest (decomposing further would exceed the convergence bound).
//  2. Gather findings/artifacts context (minimal for D.2 — D.3 will enrich with
//     findings from review-findings.md).
//  3. Call DecomposeTask (injectable via r.DecomposeTaskFn). On error → fallback to
//     handleEpicRegen.
//  4. Call InsertSubtasks (injectable via r.InsertSubtasksFn). On error → return the
//     wrapped error (subtasks were computed but couldn't be written — caller halts).
//  5. Return escalationRetry so the outer wave picks up the first new subtask.
//
// Does NOT set WasRewritten — decomposition replaces the parent line entirely with
// new child tasks, so there is no "rewritten" original to track.
func (r *Runner) handleDecompose(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
	log := r.logger()

	if taskEsc.CurrentTaskDepth >= r.Cfg.MaxDecomposeDepth {
		log.Warn("[escalation] decompose depth limit reached, falling back to smoke test",
			"depth", fmt.Sprintf("%d", taskEsc.CurrentTaskDepth),
			"max", fmt.Sprintf("%d", r.Cfg.MaxDecomposeDepth),
		)
		return r.handleSmokeTest(ctx, taskEsc)
	}

	verifyOutput, verifyErr := RunVerifyCommand(ctx, r.Cfg, r.logger())
	if verifyErr != nil {
		log.Warn("[escalation] verify command error during decompose", "error", verifyErr.Error())
	}
	fileTree := getFileTree(ctx, r.Cfg.ProjectRoot)
	learnings := getLearningsContent(r.Cfg.ProjectRoot)

	params := DecomposeParams{
		ParentTaskText: taskEsc.CurrentTaskText,
		Depth:          taskEsc.CurrentTaskDepth,
		VerifyOutput:   verifyOutput,
		Learnings:      learnings,
		FileTree:       fileTree,
	}

	decomposeFn := DecomposeTask
	if r.DecomposeTaskFn != nil {
		decomposeFn = r.DecomposeTaskFn
	}
	subs, decErr := decomposeFn(ctx, r.Cfg, params)
	if decErr != nil {
		log.Warn("[escalation] decompose failed, falling back to epic regen", "error", decErr.Error())
		return r.handleEpicRegen(ctx, taskEsc)
	}

	insertFn := InsertSubtasks
	if r.InsertSubtasksFn != nil {
		insertFn = r.InsertSubtasksFn
	}
	if insErr := insertFn(r.TasksFile, taskEsc.CurrentTaskLineNum, taskEsc.CurrentTaskDepth, subs); insErr != nil {
		return escalationHalt, fmt.Errorf("runner: decompose: insert subtasks: %w", insErr)
	}

	log.Info("[escalation] decomposed task", "parent_line", fmt.Sprintf("%d", taskEsc.CurrentTaskLineNum), "subtasks", fmt.Sprintf("%d", len(subs)), "new_depth", fmt.Sprintf("%d", taskEsc.CurrentTaskDepth+1))
	return escalationRetry, nil
}

// SmokeTestParams holds parameters for CrossModelSmokeTest (AC-D4.2).
// DiffOutput is the `git show <SHA>` output; it may be empty when gathering the diff
// fails (the smoke test still runs with empty diff and typically verdicts "agree"
// because there is no counter-evidence to clear the findings).
type SmokeTestParams struct {
	TaskText   string
	CommitSHA  string
	Findings   []ReviewFinding
	DiffOutput string
}

// SmokeTestResult is the parsed outcome of a cross-model smoke test (AC-D4.2).
// Verdict is one of "agree" or "disagree"; parsing falls back to Verdict="agree"
// when the response does not match verdictRE — the safer default (findings treated
// as real, so the caller keeps decomposing rather than silently accepting a bad task).
type SmokeTestResult struct {
	Verdict string
	Reason  string
}

// CrossModelSmokeTest invokes cfg.ModelExecute (the same Opus that wrote the code)
// to verify whether the reviewer findings against the latest commit are real or
// hallucinations (AC-D4.1). The prompt (smoke-test.md) instructs the model to adopt
// an adversarial mindset and prefer finding bugs.
//
// Returns (*SmokeTestResult, error). On unparseable response, Verdict defaults to
// "agree" with a reason noting the parse miss — this is the safer default because
// the caller falls back to handleDecompose on "agree", so findings are not silently
// accepted. Reason is "no reason provided" when the REASON: line is missing.
//
// Errors returned are wrapped `runner: smoke test: %w`.
func CrossModelSmokeTest(ctx context.Context, cfg *config.Config, params SmokeTestParams) (*SmokeTestResult, error) {
	td := config.TemplateData{}
	replacements := map[string]string{
		"__TASK_TEXT__":   params.TaskText,
		"__COMMIT_SHA__":  params.CommitSHA,
		"__DIFF_OUTPUT__": params.DiffOutput,
		"__FINDINGS__":    formatSmokeTestFindings(params.Findings),
	}

	prompt, promptErr := config.AssemblePrompt(smokeTestTemplate, td, replacements)
	if promptErr != nil {
		return nil, fmt.Errorf("runner: smoke test: assemble prompt: %w", promptErr)
	}

	opts := session.Options{
		Command:                    cfg.ClaudeCommand,
		Dir:                        cfg.ProjectRoot,
		Prompt:                     prompt,
		MaxTurns:                   3,
		Model:                      cfg.ModelExecute,
		OutputJSON:                 true,
		DangerouslySkipPermissions: true,
		AllowedTools:               "Read Glob Grep",
	}

	raw, execErr := session.Execute(ctx, opts)
	if execErr != nil {
		return nil, fmt.Errorf("runner: smoke test: %w", execErr)
	}

	result, parseErr := session.ParseResult(raw, 0)
	if parseErr != nil {
		return nil, fmt.Errorf("runner: smoke test: parse result: %w", parseErr)
	}

	output := result.Output
	verdictMatch := verdictRE.FindStringSubmatch(output)
	if verdictMatch == nil {
		// Default to "agree" — on ambiguous verdict we keep findings as real, so the
		// caller falls back to handleDecompose instead of silently accepting the task.
		return &SmokeTestResult{Verdict: "agree", Reason: "unparseable smoke test output"}, nil
	}

	verdict := strings.ToLower(verdictMatch[1])
	reason := "no reason provided"
	if rm := reasonRE.FindStringSubmatch(output); rm != nil {
		reason = strings.TrimSpace(rm[1])
	}
	return &SmokeTestResult{Verdict: verdict, Reason: reason}, nil
}

// formatSmokeTestFindings renders findings as a numbered bullet list for the prompt.
// Empty slice → "(none)". Keeps the prompt section structurally stable so the
// template never sees an empty replacement (which template rendering would treat as
// a blank block, hurting prompt legibility).
func formatSmokeTestFindings(findings []ReviewFinding) string {
	if len(findings) == 0 {
		return "(none)"
	}
	var sb strings.Builder
	for i, f := range findings {
		fmt.Fprintf(&sb, "%d. [%s] %s", i+1, f.Severity, f.Description)
		if f.File != "" {
			fmt.Fprintf(&sb, " (%s", f.File)
			if f.Line > 0 {
				fmt.Fprintf(&sb, ":%d", f.Line)
			}
			sb.WriteString(")")
		}
		sb.WriteString("\n")
	}
	return strings.TrimRight(sb.String(), "\n")
}

// gitShow returns the combined stdout+stderr of `git show <sha>` run in projectRoot,
// truncated to DefaultVerifyOutputMax bytes. Returns ("", nil) when sha is empty.
// Errors are wrapped `runner: smoke test: git show: %w`; callers typically tolerate
// an empty result rather than aborting the smoke test.
//
// Story 32-0: log is an optional *RunLogger (nil-safe); when present the
// function emits DEBUG/INFO lines symmetric with RunVerifyCommand.
// CombinedOutput is intentionally retained — `git show` interleaves diff body
// and warnings on a single stream and consumers parse the merged output.
func gitShow(ctx context.Context, projectRoot, sha string, log *RunLogger) (string, error) {
	if sha == "" {
		return "", nil
	}
	if log != nil {
		log.Debug("git show starting", "sha", sha, "dir", projectRoot)
	}
	cmd := exec.CommandContext(ctx, "git", "show", sha)
	cmd.Dir = projectRoot
	start := time.Now()
	out, err := cmd.CombinedOutput()
	elapsed := time.Since(start)
	output := string(out)
	if err != nil && len(out) == 0 {
		if log != nil {
			log.Info("git show failed",
				"sha", sha,
				"duration_ms", fmt.Sprintf("%d", elapsed.Milliseconds()),
				"error", err.Error(),
			)
		}
		return "", fmt.Errorf("runner: smoke test: git show: %w", err)
	}
	if len(output) > config.DefaultVerifyOutputMax {
		output = output[:config.DefaultVerifyOutputMax] + "\n[TRUNCATED]"
	}
	if log != nil {
		if err != nil {
			snippet := output
			if len(snippet) > DefaultStderrSnippetSize {
				snippet = snippet[:DefaultStderrSnippetSize]
			}
			log.Info("git show failed",
				"sha", sha,
				"duration_ms", fmt.Sprintf("%d", elapsed.Milliseconds()),
				"stderr_snippet", snippet,
			)
		} else {
			log.Debug("git show finished",
				"sha", sha,
				"duration_ms", fmt.Sprintf("%d", elapsed.Milliseconds()),
			)
		}
	}
	return output, nil
}

// appendDisagreementLog appends an entry to <projectRoot>/.ralph/reviewer-disagreements.md
// (AC-D4.4). Creates the .ralph directory when missing. Write failures are wrapped
// `runner: disagreement log: %w`; the caller typically treats the error as a warning
// so telemetry failure does not block task progression.
func appendDisagreementLog(projectRoot, entry string) error {
	dir := filepath.Join(projectRoot, ".ralph")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("runner: disagreement log: mkdir: %w", err)
	}
	path := filepath.Join(dir, "reviewer-disagreements.md")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("runner: disagreement log: open: %w", err)
	}
	defer f.Close()
	if _, werr := f.WriteString(entry); werr != nil {
		return fmt.Errorf("runner: disagreement log: write: %w", werr)
	}
	return nil
}

// formatDisagreementEntry renders one append-only entry (AC-D4.4) containing
// timestamp, task hash, SHA, truncated task, finding count, verdict, and reason.
// Pure function kept separate so tests can assert format deterministically.
func formatDisagreementEntry(now time.Time, taskText, sha string, findings []ReviewFinding, res SmokeTestResult) string {
	const maxTaskChars = 200
	task := taskText
	if len(task) > maxTaskChars {
		task = task[:maxTaskChars] + "…"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "## %s — %s\n", now.UTC().Format(time.RFC3339), TaskHash(taskText))
	fmt.Fprintf(&sb, "- SHA: %s\n", sha)
	fmt.Fprintf(&sb, "- Task: %s\n", task)
	fmt.Fprintf(&sb, "- Findings: %d\n", len(findings))
	fmt.Fprintf(&sb, "- Verdict: %s\n", res.Verdict)
	fmt.Fprintf(&sb, "- Reason: %s\n", res.Reason)
	sb.WriteString("\n---\n\n")
	return sb.String()
}

// handleSmokeTest verifies whether reviewer findings are real via a cross-model
// smoke test (AC-D4.3). Uses r.CrossModelSmokeTestFn when set (test injection),
// otherwise the real CrossModelSmokeTest.
//
// Preflight (Story 32-9 / Bug M-4): when parseFindingsForSmokeTest returns empty,
// the task is accepted as clean via acceptAsClean with stepName
// "filter-to-zero-empty-findings" — no point dispatching a smoke test with nothing
// to validate.
//
// Routing:
//   - "disagree": treat findings as hallucination — append an entry to
//     .ralph/reviewer-disagreements.md (best effort) and return
//     escalationSkipFindings so the caller accepts the task as clean.
//   - "agree": findings are real — fall back to handleDecompose.
//   - smoke test error: log a warning and fall back to handleDecompose
//     (graceful degradation; see also AC-D3.3 for the same default).
//
// Recursion guard (AC-D2.5 + AC-D4.3 safety invariant): handleDecompose calls
// handleSmokeTest when taskEsc.CurrentTaskDepth reaches cfg.MaxDecomposeDepth.
// On the agree/error paths, handleSmokeTest would normally fall back to
// handleDecompose — which would immediately re-enter handleSmokeTest via the
// same depth check, looping forever. To prevent this, at depth-limit those two
// paths return escalationHalt instead of calling handleDecompose. Both branches
// are covered by TestHandleSmokeTest_AgreeAtDepthLimitHalts and
// TestHandleSmokeTest_ErrorAtDepthLimitHalts.
//
// findings are read from review-findings.md via r.readRecentFindings (D.3); they
// are parsed through the existing findings severity regex for the prompt.
func (r *Runner) handleSmokeTest(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
	log := r.logger()

	// Story 32-9 (Bug M-4): preflight — if no findings to validate, accept task as
	// clean via acceptAsClean. Without this guard, an empty findings-payload causes
	// the smoke test to default to "agree" → handleDecompose, which is meaningless
	// for an already-completed task.
	findings := r.parseFindingsForSmokeTest()
	if len(findings) == 0 {
		log.Info("[escalation] smoke test skipped: no findings to validate, accepting as clean")
		r.acceptAsClean(ctx, taskEsc.CurrentTaskText, "filter-to-zero-empty-findings", taskEsc, log)
		return escalationSkipFindings, nil
	}

	sha, shaErr := r.Git.HeadCommit(ctx)
	if shaErr != nil {
		log.Warn("[escalation] smoke test: head commit failed", "error", shaErr.Error())
		sha = ""
	}

	diff, diffErr := gitShow(ctx, r.Cfg.ProjectRoot, sha, r.logger())
	if diffErr != nil {
		log.Warn("[escalation] smoke test: git show failed", "error", diffErr.Error())
		diff = ""
	}

	params := SmokeTestParams{
		TaskText:   taskEsc.CurrentTaskText,
		CommitSHA:  sha,
		Findings:   findings,
		DiffOutput: diff,
	}

	smokeFn := CrossModelSmokeTest
	if r.CrossModelSmokeTestFn != nil {
		smokeFn = r.CrossModelSmokeTestFn
	}
	result, smokeErr := smokeFn(ctx, r.Cfg, params)
	if smokeErr != nil {
		log.Warn("[escalation] smoke test failed, defaulting to decompose", "error", smokeErr.Error())
		// Recursion guard: same rationale as the "agree at depth limit" branch below.
		if taskEsc.CurrentTaskDepth >= r.Cfg.MaxDecomposeDepth {
			log.Warn("[escalation] smoke test error at depth limit, halting to avoid recursion")
			return escalationHalt, nil
		}
		return r.handleDecompose(ctx, taskEsc)
	}

	log.Info("[escalation] smoke test", "verdict", result.Verdict, "reason", result.Reason)

	entry := formatDisagreementEntry(time.Now(), taskEsc.CurrentTaskText, sha, findings, *result)
	if logErr := appendDisagreementLog(r.Cfg.ProjectRoot, entry); logErr != nil {
		log.Warn("[escalation] smoke test: disagreement log write failed", "error", logErr.Error())
	}

	if strings.ToLower(result.Verdict) == "disagree" {
		return escalationSkipFindings, nil
	}
	// "agree" (or any other verdict) — treat findings as real, fall back to decompose.
	// Recursion guard: when handleDecompose itself routed us here because of depth
	// limit (CurrentTaskDepth >= MaxDecomposeDepth), bouncing back would loop
	// forever. Halt instead — the human gate or retry logic decides what to do.
	if taskEsc.CurrentTaskDepth >= r.Cfg.MaxDecomposeDepth {
		log.Warn("[escalation] smoke test agreed at depth limit, halting to avoid recursion",
			"depth", fmt.Sprintf("%d", taskEsc.CurrentTaskDepth),
			"max", fmt.Sprintf("%d", r.Cfg.MaxDecomposeDepth),
		)
		return escalationHalt, nil
	}
	return r.handleDecompose(ctx, taskEsc)
}

// parseFindingsForSmokeTest reads <ProjectRoot>/review-findings.md and extracts
// structured ReviewFinding entries using the existing severity/agent regexes from
// determineReviewOutcome. Returns nil on missing/empty/malformed file — the smoke
// test runs with no findings in that case (the prompt shows "(none)").
func (r *Runner) parseFindingsForSmokeTest() []ReviewFinding {
	raw := r.readRecentFindings()
	if raw == "" {
		return nil
	}
	indexes := findingSeverityRe.FindAllStringSubmatchIndex(raw, -1)
	matches := findingSeverityRe.FindAllStringSubmatch(raw, -1)
	var findings []ReviewFinding
	for i, m := range matches {
		blockStart := indexes[i][0]
		blockEnd := len(raw)
		if i+1 < len(indexes) {
			blockEnd = indexes[i+1][0]
		}
		block := raw[blockStart:blockEnd]
		f := ReviewFinding{
			Severity:    m[1],
			Description: strings.TrimSpace(m[2]),
		}
		if am := findingAgentRe.FindStringSubmatch(block); am != nil {
			f.Agent = am[1]
		}
		findings = append(findings, f)
	}
	return findings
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
	verifyOutput, verifyErr := RunVerifyCommand(ctx, r.Cfg, r.logger())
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
//
// AC-D5.1: unlimited regens per epic per run. The old 1-regen-per-epic limit was
// removed alongside diagnostic-driven routing — with the D.3 router, epic_regen is
// chosen only when the diagnostic explicitly decides it is the right answer, and
// rewrite/decompose are competing alternatives (AC-D3.2). A router that always
// returned epic_regen would still converge: decompose is the default fallback
// (AC-D3.3) so even a degenerate diagnostic eventually shrinks scope.
//
// On RegenEpic error, returns escalationHalt (cannot recover).
// injectTaskMarkerOpenRE matches an open-task line "- [ ] <body>" possibly
// indented with spaces or tabs. Captures: [1]=indent, [2]=body. Story 32-2b.
var injectTaskMarkerOpenRE = regexp.MustCompile(`^([ \t]*)- \[ \] (.+)$`)

// injectTaskMarker postprocesses regen output (Story 32-2b): for every line
// matching "^[ \t]*- \[ \] (.+)$" (open-task pattern), appends " [task:<hash>]"
// UNLESS the line already contains "[task:" (idempotency — LLM may have copy-
// pasted a marker, OR retry-attempts may re-process already-marked text).
//
// Existing markers are NOT replaced — first marker wins (an LLM-injected
// marker may reference an unrelated original-hash; we don't second-guess).
// envRecovery only needs ANY marker to find the task, and an orphan marker
// degrades only one observability metric (override-rate).
//
// Lines not matching the open-task pattern (blank, headers, prose, completed
// "- [x] ...") pass through unchanged. Trailing whitespace on open-task lines
// is trimmed before the marker is appended so we don't get
// "- [ ] foo  [task:abc]" with stray spaces.
func injectTaskMarker(rawText, hash string) string {
	if hash == "" {
		return rawText
	}
	marker := " [task:" + hash + "]"
	lines := strings.Split(rawText, "\n")
	for i, line := range lines {
		// Preserve any \r in CRLF inputs by stripping it before regex match
		// and re-adding after the marker append.
		hasCR := strings.HasSuffix(line, "\r")
		probe := strings.TrimSuffix(line, "\r")
		m := injectTaskMarkerOpenRE.FindStringSubmatch(probe)
		if m == nil {
			continue
		}
		body := m[2]
		if strings.Contains(body, "[task:") {
			continue // idempotency: existing marker preserved
		}
		// Trim trailing whitespace from the body before appending the marker
		// so we don't end up with double spaces.
		body = strings.TrimRight(body, " \t")
		updated := m[1] + "- [ ] " + body + marker
		if hasCR {
			updated += "\r"
		}
		lines[i] = updated
	}
	return strings.Join(lines, "\n")
}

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
	verifyOutput, verifyErr := RunVerifyCommand(ctx, r.Cfg, r.logger())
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

	// Story 32-2b: inject [task:OldHash] marker into every regenerated open-task
	// line so envRecovery's FindTaskByMarker fallback can locate the task across
	// regen iterations even when the human-readable text changed. Idempotent —
	// lines that already contain "[task:" are preserved.
	oldHash := TaskHash(taskEsc.CurrentTaskText)
	newTasksText = injectTaskMarker(newTasksText, oldHash)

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
	// buildDiagnosticBundle is a package-level function without RunLogger access;
	// pass nil — graceful logging skip (Story 32-0).
	verifyOutput, _ := RunVerifyCommand(ctx, cfg, nil)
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
//
// Story 31-1 (Epic 31) migration: any TaskEscalation entry with StateVersion == 0
// (i.e. either pre-v3.2 state.json that lacked the field, or v3.2+ state.json
// pinned at zero — both yield zero after JSON unmarshal) is treated as pre-v3.2.
// If DiagnosticDone is true on such an entry, the loader resets it to false so
// in-flight tasks running on the upgraded binary can re-trigger the diagnostic
// on the next exhaustion (pre-v3.2 set the flag once and never cleared it).
// StateVersion is bumped to CurrentEscalationStateVersion. Migration writes a
// note to stderr per task migrated. v3.2+ entries (StateVersion >= 1) pass
// through unchanged — this protects legitimate "DiagnosticDone=true after
// continue/retry verdict" states from being clobbered.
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

	// Story 31-1: migrate pre-v3.2 entries.
	for hash, te := range sf.Tasks {
		if te == nil {
			continue
		}
		if te.StateVersion == 0 {
			if te.DiagnosticDone {
				fmt.Fprintf(os.Stderr, "migrating pre-v3.2 state — resetting DiagnosticDone for task %s\n", hash)
				te.DiagnosticDone = false
			}
			te.StateVersion = CurrentEscalationStateVersion
		}
	}

	return sf.Tasks, nil
}

// checkEnvRecovery checks for environment issues in session output or JSONL logs.
// Works for any worktree state — clean or dirty (Story 29-1 / E-1a).
// Caller MUST invoke unconditionally on exit=0+no-commit, before stuck detection
// and before worktreeChanged decision tree.
// Returns true if env recovery was triggered (caller must skip BOTH
// worktreeChanged-progress-log AND stuck-detection branches).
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
		return r.priority4EnvFallback(ctx, output, taskEsc, taskText, log)
	}
	issues, detectErr := DetectEnvIssues(jsonlPath)
	if detectErr != nil {
		log.Warn("jsonl env detection failed", "error", detectErr.Error())
		return r.priority4EnvFallback(ctx, output, taskEsc, taskText, log)
	}
	if len(issues) == 0 {
		// Story 29-5 (E-2c): Priority 4 — LLM fallback diagnostic.
		// Only reached when Priorities 1+2+3 all missed.
		return r.priority4EnvFallback(ctx, output, taskEsc, taskText, log)
	}

	if taskEsc.EnvFixCount >= 2 {
		log.Warn("env fix limit reached", "count", fmt.Sprintf("%d", taskEsc.EnvFixCount), "task", taskText)
		return false // fallback to stuck detection
	}

	return r.envRecovery(ctx, issues[0], taskEsc, taskText, log)
}

// priority4EnvFallback runs Priority 4 LLM fallback diagnostic (Story 29-5 / E-2c).
// Called only after Priorities 1+2+3 missed. Limit-guarded by
// cfg.EnvFallbackCallLimit (default 1) via r.envFallbackCallsForTask counter.
//
// Returns true when env-issue detected and fix-task inserted; false on
// limit-reached, NO_ENV_ISSUE response, parse failure, or session crash.
func (r *Runner) priority4EnvFallback(ctx context.Context, output string, taskEsc *TaskEscalation, taskText string, log *RunLogger) bool {
	// Limit check — must run BEFORE invocation.
	if r.envFallbackCallsForTask >= r.Cfg.EnvFallbackCallLimit {
		log.Info("[env-recovery] fallback call limit reached",
			"limit", fmt.Sprintf("%d", r.Cfg.EnvFallbackCallLimit),
			"task", taskText,
		)
		if r.Metrics != nil {
			r.Metrics.RecordEnvFallbackHalt()
		}
		return false // fallback to stuck detection
	}

	// Build a minimal RunConfig snapshot for runEnvFallbackDiagnostic.
	// (RunConfig.Cfg + .Logger are sufficient.)
	rc := RunConfig{
		Cfg:    r.Cfg,
		Logger: r.Logger,
	}

	issue, fbErr := runEnvFallbackDiagnostic(ctx, rc, output, log)
	r.envFallbackCallsForTask++ // counter increment regardless of result
	if r.Metrics != nil {
		r.Metrics.RecordEnvFallbackCall(issue != nil)
	}
	if fbErr != nil {
		log.Warn("[env-recovery] fallback diagnostic failed", "error", fbErr.Error(), "task", taskText)
		return false // session crash — fall back to stuck detection
	}
	if issue == nil {
		log.Info("[env-recovery] fallback: no env issue detected", "task", taskText)
		return false // NO_ENV_ISSUE response — fall back to stuck detection
	}

	// EnvFixCount limit check (existing pattern, как в Priority 2/3).
	if taskEsc.EnvFixCount >= 2 {
		log.Warn("env fix limit reached", "count", fmt.Sprintf("%d", taskEsc.EnvFixCount), "task", taskText)
		return false
	}

	return r.envRecovery(ctx, *issue, taskEsc, taskText, log)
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

	// Story 29-4 (E-1b): stash dirty worktree before env-fix-task insertion.
	// Keeps the fix-task running on a clean worktree, preventing it from merging
	// in-flight changes into the env-setup commit. Best-effort — on stash error
	// we log and continue: typical fix-task (e.g. `pnpm install`) still works.
	// nil-Git guard: existing unit tests construct Runner without a Git client,
	// expecting envRecovery's pre-Stash logic to still work. Without the guard
	// these tests would crash on nil-pointer dereference.
	if r.Git != nil {
		stashMsg := fmt.Sprintf("ralph env-fix: %s", TaskHash(taskText))
		stashRef, stashErr := r.Git.Stash(ctx, stashMsg)
		if stashErr != nil {
			log.Warn("env recovery stash failed", "error", stashErr.Error(), "task", taskText)
		} else {
			taskEsc.EnvFixStashRef = stashRef
			if stashRef != "" {
				log.Info("env recovery worktree stashed", "ref", stashRef, "msg", stashMsg)
			}
		}
	}

	if insertErr := InsertTaskBefore(r.TasksFile, taskText, fixTaskText); insertErr != nil {
		// Story 32-2b: handleEpicRegen may have rewritten taskText between
		// attempts. Fall back to locating the task by stable [task:HASH] marker.
		if strings.Contains(insertErr.Error(), "task not found in file") {
			taskHash := TaskHash(taskText)
			_, currentTaskText, findErr := FindTaskByMarker(r.TasksFile, taskHash)
			if findErr == nil {
				if retryErr := InsertTaskBefore(r.TasksFile, currentTaskText, fixTaskText); retryErr == nil {
					log.Info("env recovery: insert succeeded after marker fallback",
						"task_hash", taskHash,
						"original_text_len", fmt.Sprintf("%d", len(taskText)),
						"current_text_len", fmt.Sprintf("%d", len(currentTaskText)),
					)
					taskEsc.EnvFixCount++
					taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
						StepName: "ENV_RECOVERY", Action: "fix-task-after-marker-fallback", Result: issue.Category,
					})
					r.persistEscalation(TaskHash(taskText), taskEsc)
					log.Info("env recovery", "category", issue.Category, "fix_task", fixTaskText)
					return true
				}
			}
			// AC-3: marker lookup also failed → wrap with hint for diagnostics.
			log.Warn("env fix task insertion failed", "error",
				fmt.Errorf("%w (task likely removed by epic_regen)", insertErr).Error())
			return false
		}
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
