package runner

import (
	"bytes"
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
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bmad-ralph/bmad-ralph/config"
	"github.com/bmad-ralph/bmad-ralph/gates"
	"github.com/bmad-ralph/bmad-ralph/session"
)

// errBudgetSkip is a sentinel for budget emergency gate skip action.
// Callers use errors.Is to detect and set wasSkipped flag.
var errBudgetSkip = errors.New("budget skip")

//go:embed prompts/execute.md
var executeTemplate string

//go:embed prompts/review.md
var reviewTemplate string

//go:embed prompts/formatter.md
var formatterPrompt string // Story 28.5: Haiku-based text reformatter for malformed review-findings.md.

//go:embed prompts/env-fallback.md
var envFallbackPrompt string // Story 29-5 (E-2c): Haiku-based env-issue fallback diagnostic.

//go:embed prompts/review-retry-hint.md
var retryHintTemplate string // Story 30-2 (D-2c): retry-hint AppendSystemPrompt for review session type 1 + type 3 retries.

//go:embed prompts/agents/quality.md
var agentQualityPrompt string

//go:embed prompts/agents/implementation.md
var agentImplementationPrompt string

//go:embed prompts/agents/simplification.md
var agentSimplificationPrompt string

//go:embed prompts/agents/design-principles.md
var agentDesignPrinciplesPrompt string

//go:embed prompts/agents/test-coverage.md
var agentTestCoveragePrompt string

// resumeExtractionPrompt is the prompt passed via -p to resume-extraction sessions.
// Instructs Claude to extract failure insights and write them to LEARNINGS.md.
const resumeExtractionPrompt = `Extract failure insights from the interrupted session.

IMPORTANT: Do NOT continue implementing the task. Do NOT write or modify any source code files.
Your ONLY job is to analyze what happened and append observations to LEARNINGS.md, then stop.

Analyze: what was attempted, where the session got stuck, and any extracted insights.

Write findings as atomized facts to LEARNINGS.md using this format:

## category: topic [source, file:line]
Atomized fact content. One insight per entry.

Categories: testing, errors, architecture, performance, tooling, patterns.
Each entry must cite the specific file and line where the issue was observed.
Do NOT remove existing entries — only append new ones at the end of the file.

Once you have appended your observations to LEARNINGS.md, stop immediately.`

// ErrNoCommit indicates that a Claude session completed but HEAD did not change.
// Currently unused in production — Story 3.6 replaced direct return with boolean retry logic.
// Retained as exported sentinel for potential errors.Is detection in future stories.
var ErrNoCommit = errors.New("no commit detected")

// Story 28.4: review-session retry limits are configurable via
// cfg.ReviewSessionFailedRetryLimit (type 1: crash without output) and
// cfg.ReviewMalformedRetryLimit (types 2/3: malformed/partial verdict).
//
// headCheckRetries and headCheckDelay control the retry loop for post-session HEAD check.
// On Windows/NTFS, the git commit subprocess started by Claude may complete after the
// session process exits, causing a false "no commit" reading. Retrying up to 3 times
// with 1-second gaps catches commits that land within ~2 seconds of session exit.
const headCheckRetries = 3
const headCheckDelay = time.Second

// findingSeverityRe parses review findings with severity headers: ### [SEVERITY] Description
var findingSeverityRe = regexp.MustCompile(`(?m)^###\s*\[(\w+)\]\s*(.+)$`)

// findingAgentRe parses the agent field from a finding block: - **Агент**: <agent_name>
// Matches Russian field name as specified in the Findings Write output format section of review.md.
var findingAgentRe = regexp.MustCompile(`(?m)^\s*-\s*\*\*Агент\*\*:\s*(\S+)`)

// findingsInvalidRe matches [FINDINGS_INVALID: id=N ...] markers from executor stdout.
// Captures the numeric finding ID from the id=N field.
var findingsInvalidRe = regexp.MustCompile(`\[FINDINGS_INVALID:\s*id=(\d+)[^\]]*\]`)

// ReviewResult holds the outcome of a review step.
type ReviewResult struct {
	Clean              bool                    // true when review found no actionable findings
	Failed             bool                    // true when review produced neither [x] nor findings (session exited without output)
	HasCleanMarker     bool                    // HasCleanMarker is true when review-findings.md content (after BOM/whitespace normalization) equals exactly the canonical clean marker "# No findings".
	TaskMarkedDone     bool                    // TaskMarkedDone is true when [x] was found in tasks file for the current task. Used by Execute loop to distinguish type 3 partial verdict (cell 3, [x] without marker) from type 1 crash without output (cell 7, no [x] no marker).
	HasUnparsedContent bool                    // true when review-findings.md has content but no parseable ### [SEVERITY] headers
	Findings           []ReviewFinding         // parsed severity findings from review-findings.md
	SessionMetrics     *session.SessionMetrics // token usage from review session (nil if parse failed or ExitError)
	SessionID          string                  // SessionID is for logging/metrics only; MUST NOT be used for resume routing or any control-flow decision (review-resume removed in Story 28.1; only execute-resume via ResumeExtractFn remains).
	Model              string                  // model used for review session (for cost tracking)
	HighFillPctBlocked bool                    // Story 30-3 (R-1): true when Clean was overridden to Failed due to fill_pct > threshold. Caller uses this to differentiate type-1 retry path (regular session crash) from R-1 retry path (fresh session retry then escalation).
}

// ReviewFunc is the signature for the review step called after each successful execute.
// Production: RealReview (wired by Run). Tests inject custom implementations.
type ReviewFunc func(ctx context.Context, rc RunConfig) (ReviewResult, error)

// GatePromptFunc is the signature for the human gate prompt called after clean review
// when gates are enabled. Fires on [GATE]-tagged tasks (Story 5.2) or checkpoint tasks
// every N completions (Story 5.4). Takes taskText which may be enriched with a checkpoint
// suffix "(checkpoint every N)" — not always raw task text.
// Runner tests inject custom implementations to avoid importing the gates package.
// Production: closure over gates.Prompt (wired by Run).
type GatePromptFunc func(ctx context.Context, taskText string) (*config.GateDecision, error)

// ResumeExtractFunc is the signature for resume-extraction called before retry.
// The sessionID parameter comes from SessionResult.SessionID (empty string if not available).
// Default: closure over ResumeExtraction in Run(). Tests inject custom implementations.
type ResumeExtractFunc func(ctx context.Context, rc RunConfig, sessionID string) error

// selectReviewModel returns the light model if the diff is small enough,
// otherwise the standard review model. If isGate, hydraDetected, or highEffort
// is true, always returns the standard model to ensure thorough review.
// If diffStats is nil (e.g., first review cycle or diff stats failed),
// falls back to the standard model.
func selectReviewModel(cfg *config.Config, ds *DiffStats, isGate bool, hydraDetected bool, highEffort bool) string {
	if isGate || hydraDetected || highEffort || ds == nil || cfg.ModelReviewLight == "" {
		return cfg.ModelReview
	}
	totalLines := ds.Insertions + ds.Deletions
	if ds.FilesChanged <= cfg.ReviewLightMaxFiles && totalLines <= cfg.ReviewLightMaxLines {
		return cfg.ModelReviewLight
	}
	return cfg.ModelReview
}

// RealReview runs a review session and determines the outcome from file state.
// It reads the current task, assembles the review prompt, launches a fresh Claude
// session with the selected review model (standard or light, based on diff size,
// gate flag, and hydra escalation via selectReviewModel), then checks
// sprint-tasks.md and review-findings.md
// to compute ReviewResult. On success, populates SessionMetrics and Model for
// cost tracking (AC5). On ExitError or parse failure, these fields are nil/empty.
// Story 6.4: on non-clean review, post-validates LEARNINGS.md via snapshot-diff
// (rc.Knowledge.ValidateNewLessons). Clean review skips knowledge validation.
// Exported for integration testing (Story 4.8). Production wiring via Run().
//
// Covered by Story 4.8 integration tests (MockClaude + file side effects):
//   - CleanReview: mock session → task [x] + no findings → Clean: true
//   - FindingsFixClean: findings → fix execute → clean review
//   - MaxReviewCycles: emergency stop after max iterations
//   - MultiTaskMixed: 3 tasks with mixed clean/findings outcomes
//   - PlanGoldenFile: plan output as runner input end-to-end
//
// Covered by Story 6.4 knowledge tests:
//   - FindingsWriteLessons: ValidateNewLessons called after findings review
//   - CleanNoLessons: ValidateNewLessons NOT called on clean review
//   - SnapshotDiff: snapshot taken before session, diff after
//   - ValidateLessonsError: error propagation from ValidateNewLessons
//
// Not yet covered (future stories or manual testing):
//   - SnapshotReadError: snapshot error path (line 168) is defensive but
//     unreachable — buildKnowledgeReplacements reads same file first
//   - SessionError_ExitError: *exec.ExitError → proceed to file-state check
//   - SessionError_Fatal: non-ExitError → return wrapped error
//   - FreshSession: verify opts has no Resume field
//   - UsesSelectedReviewModel: opts.Model set via selectReviewModel (NOT ModelExecute)
func RealReview(ctx context.Context, rc RunConfig) (ReviewResult, error) {
	content, err := os.ReadFile(rc.TasksFile)
	if err != nil {
		return ReviewResult{}, fmt.Errorf("runner: review: read tasks: %w", err)
	}

	result, scanErr := ScanTasks(string(content))
	if scanErr != nil {
		return ReviewResult{}, scanErr // ScanTasks already wraps with "runner: scan tasks:" prefix
	}
	if !result.HasOpenTasks() {
		// TaskMarkedDone irrelevant — no current task in this branch.
		return ReviewResult{Clean: true}, nil
	}

	currentTaskText := result.OpenTasks[0].Text

	// Story 6.2: build knowledge for review — override __LEARNINGS_CONTENT__ to empty
	// (self-review loop prevention: review must not see LEARNINGS.md it writes to)
	reviewKnowledge, reviewAppendSys, reviewKnowledgeErr := buildKnowledgeReplacements(rc.Cfg.ProjectRoot, rc.Cfg, rc.Logger)
	if reviewKnowledgeErr != nil {
		return ReviewResult{}, fmt.Errorf("runner: review: build knowledge: %w", reviewKnowledgeErr)
	}
	// Story 30-1 (D-2a): __LEARNINGS_CONTENT__ placeholder removed from review.md;
	// the assignment below is a defensive no-op (template engine ignores missing
	// placeholders) — preserved to keep the H7 self-review-loop guard intent
	// explicit for callers who may re-introduce the placeholder.
	reviewKnowledge["__LEARNINGS_CONTENT__"] = "" // H7: no self-review of own writes (defensive — placeholder removed in 30-1)

	reviewReplacements := map[string]string{
		"__TASK_CONTENT__":       currentTaskText,
		"__SERENA_HINT__":        rc.SerenaHint,
		"__AGENT_PROMPTS__":      BuildAgentPromptsContent(rc.AgentDir),
		"__TASKS_FILE_PATH__":    rc.TasksFile,
		"__TASK_BASE_SHA__":      rc.TaskBaseSHA,
		"__FINDINGS_FILE_PATH__": filepath.Join(rc.Cfg.ProjectRoot, "review-findings.md"),
	}
	// Story 9.3: add previous findings for incremental review context.
	if rc.IncrementalDiff {
		reviewReplacements["__PREV_FINDINGS__"] = rc.PrevFindings
	}
	for k, v := range reviewKnowledge {
		reviewReplacements[k] = v
	}

	// Story 30-2 (D-2c) — Option A: merge review retry hint into reviewAppendSys
	// before opts.AppendSystemPrompt assignment. Hint flows via rc.ReviewRetryHint
	// (set by Execute loop on type 1/3 retry); empty string is no-op (first attempt).
	// This is a SEPARATE channel from r.nextAppendSysPrompt (which is execute-session-
	// scoped per runner.go ~line 1620-1623). reviewAppendSys is *string from
	// buildKnowledgeReplacements; merge handles both nil/empty and non-empty cases.
	if rc.ReviewRetryHint != "" {
		if reviewAppendSys != nil && *reviewAppendSys != "" {
			merged := *reviewAppendSys + "\n\n" + rc.ReviewRetryHint
			reviewAppendSys = &merged
		} else {
			h := rc.ReviewRetryHint
			reviewAppendSys = &h
		}
		if rc.Logger != nil {
			rc.Logger.Info("review retry hint applied",
				"hint_size", fmt.Sprintf("%d bytes", len(rc.ReviewRetryHint)),
			)
		}
	}

	// Story 9.3: build template data with progressive review fields.
	td := buildTemplateData(rc.Cfg, rc.SerenaHint, false, false)
	td.IncrementalDiff = rc.IncrementalDiff
	td.Cycle = rc.Cycle
	td.MinSeverityLabel = rc.MinSeverity.String()
	td.MaxFindings = rc.MaxFindings

	prompt, err := config.AssemblePrompt(
		reviewTemplate,
		td,
		reviewReplacements,
	)
	if err != nil {
		return ReviewResult{}, fmt.Errorf("runner: review: assemble prompt: %w", err)
	}

	// DESIGN-4: select review model based on diff size (without mutating Config)
	// GATE tasks, hydra escalation, and high-effort cycles always use standard model.
	reviewModel := selectReviewModel(rc.Cfg, rc.LastDiffStats, rc.IsGate, rc.HydraDetected, rc.HighEffort)

	// Story 28.6 / design v2.18 fix (HIGH #1 v2.16-review): AllowedTools whitelist
	// for the review session. Base set covers the tool surface the prompt instructs
	// the reviewer to use (Read/Edit/Write for findings + tasks files; Bash for
	// `git diff`/`git log` in scope-boundary verification; Glob/Grep for code
	// search; Task to dispatch the 5 sub-agents). When SerenaEnabled is true the
	// MCP wildcard (`mcp__serena__*` — exact double-underscore form) is appended
	// so Code Navigation can use Serena tools without re-issuing the v2.10
	// regression that severed Serena MCP integration.
	allowedTools := "Read Edit Write Bash Glob Grep Task"
	if rc.Cfg.SerenaEnabled {
		allowedTools += " mcp__serena__*"
	}
	opts := session.Options{
		Command:                    rc.Cfg.ClaudeCommand,
		Dir:                        rc.Cfg.ProjectRoot,
		Prompt:                     prompt,
		MaxTurns:                   rc.Cfg.MaxTurns,
		Model:                      reviewModel,
		OutputJSON:                 true,
		DangerouslySkipPermissions: true,
		AppendSystemPrompt:         reviewAppendSys,
		AllowedTools:               allowedTools,
	}
	// Story 10.6 AC6: pass environment variables from RunConfig to session.
	for k, v := range rc.Env {
		if opts.Env == nil {
			opts.Env = make(map[string]string)
		}
		opts.Env[k] = v
	}

	// Story 6.4: snapshot LEARNINGS.md before review session for post-validation diff
	learningsPath := filepath.Join(rc.Cfg.ProjectRoot, "LEARNINGS.md")
	learningsSnapshot := ""
	if snapshotData, snapErr := os.ReadFile(learningsPath); snapErr == nil {
		learningsSnapshot = string(snapshotData)
	} else if !errors.Is(snapErr, os.ErrNotExist) {
		return ReviewResult{}, fmt.Errorf("runner: review: snapshot: %w", snapErr)
	}

	start := time.Now()
	raw, execErr := session.Execute(ctx, opts)
	elapsed := time.Since(start)
	if rc.Logger != nil {
		rc.Logger.SaveSession("review", raw, raw.ExitCode, elapsed, 0, 0.0)
	}

	var reviewMetrics *session.SessionMetrics
	var resolvedModel string
	var reviewSessionID string
	if execErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(execErr, &exitErr) {
			return ReviewResult{}, fmt.Errorf("runner: review: execute: %w", execErr)
		}
		// ExitError: proceed to file-state check — review may have partially written.
		// Story 28.1: review-resume removed — do NOT extract sessionID on error path.
	} else {
		// Parse for session metrics + model (cost tracking, AC5).
		// Error intentionally ignored: review outcome is determined by file state,
		// not by session output parsing.
		if sr, parseErr := session.ParseResult(raw, elapsed); parseErr == nil {
			reviewMetrics = sr.Metrics
			resolvedModel = sr.Model
			reviewSessionID = sr.SessionID
		}
	}

	outcome, outcomeErr := DetermineReviewOutcome(rc.TasksFile, currentTaskText, rc.Cfg.ProjectRoot)
	if outcomeErr != nil {
		return ReviewResult{}, outcomeErr
	}
	outcome.SessionMetrics = reviewMetrics
	outcome.Model = resolvedModel
	outcome.SessionID = reviewSessionID

	// Story 30-3 (R-1): defense-in-depth — block Clean verdict when fill_pct
	// exceeds threshold. This catches degraded judgments on context-overflowed
	// sessions even after C-2 fix removed resume-semantics.
	//
	// Guards:
	//   1. outcome.Clean must be true (R-1 only converts Clean → Failed; never escalates Failed).
	//   2. outcome.SessionMetrics must be non-nil (no metrics → fillPct unknown → do not block).
	//   3. cfg.HighFillPctThreshold must be > 0 (zero disables R-1; preserves backwards
	//      compat with tests constructing config.Config{} without applyDefaults).
	//   4. fillPct strictly > threshold (boundary at exact threshold accepts — see AC-13).
	//
	// fillPct here is computed independently of Execute-loop's reviewFillPct
	// (runner.go logging path); the formula is idempotent (pure function over
	// SessionMetrics + ContextWindow), so duplicate compute is safe.
	if outcome.Clean && outcome.SessionMetrics != nil && rc.Cfg.HighFillPctThreshold > 0 {
		fillPct := EstimateMaxContextFill(outcome.SessionMetrics, DefaultContextWindow, rc.Cfg.ModelReview)
		if fillPct > rc.Cfg.HighFillPctThreshold {
			if rc.Logger != nil {
				rc.Logger.Warn("high fill_pct on clean verdict — blocking acceptance",
					"fill_pct", fmt.Sprintf("%.1f%%", fillPct),
					"threshold", fmt.Sprintf("%.1f%%", rc.Cfg.HighFillPctThreshold),
					"task", currentTaskText,
				)
			}
			outcome.Clean = false
			outcome.Failed = true
			outcome.HighFillPctBlocked = true
		}
	}

	// Story 6.4: post-validate lessons on non-clean review (FR28a)
	// Clean review = no findings = no lessons to validate.
	if !outcome.Clean && rc.Knowledge != nil {
		if err := rc.Knowledge.ValidateNewLessons(ctx, LessonsData{
			Source:      "review",
			Snapshot:    learningsSnapshot,
			BudgetLimit: rc.Cfg.LearningsBudget,
		}); err != nil {
			return ReviewResult{}, fmt.Errorf("runner: review: validate lessons: %w", err)
		}
	}

	return outcome, nil
}

// runFormatterSession runs a Haiku-based formatter session that translates
// malformed review-findings.md into ### [SEVERITY] blocks (Story 28.5).
//
// AllowedTools is restricted to "Read Write" — the formatter physically cannot
// execute Bash, Edit, Glob, Grep, or any MCP tool (least-privilege defense per
// design v2.4 + v2.10). The embedded prompt forbids writing the canonical
// "# No findings" marker or marking [x]; the formatter is a pure translator,
// not a verdict-maker.
//
// On success returns the new ReviewResult after re-parsing review-findings.md
// via DetermineReviewOutcome (DRY across the critical path: same parser as
// RealReview). On a non-ExitError Claude crash returns the wrapped error.
//
// Lifecycle integration (caller responsibilities):
//   - Caller increments formatterCallsForTask BEFORE calling and bounds against
//     cfg.FormatterCallLimit; this function does not enforce the limit.
//   - Caller calls RecordFormatterCall(success) after this function returns,
//     where success := newRR.HasCleanMarker == false && len(newRR.Findings) > 0.
//   - If newRR.HasCleanMarker is true (anomaly — formatter wrote the marker
//     despite the prompt forbidding it), caller MUST reject the result and
//     route to a fresh review retry. Accepting it would re-introduce the C-2
//     capitulation reproduce path through the formatter (defense-in-depth:
//     prompt-level + runtime-level).
func runFormatterSession(ctx context.Context, rc RunConfig, currentTaskText string) (ReviewResult, error) {
	opts := session.Options{
		Command:                    rc.Cfg.ClaudeCommand,
		Dir:                        rc.Cfg.ProjectRoot,
		Prompt:                     formatterPrompt,
		MaxTurns:                   rc.Cfg.MaxTurns,
		Model:                      rc.Cfg.DiagnosticModel, // Haiku reuse per AC-4 (no separate cfg.FormatterModel).
		OutputJSON:                 true,
		DangerouslySkipPermissions: true,
		AllowedTools:               "Read Write", // CRITICAL physical restriction (AC-19 — exact equality).
	}

	start := time.Now()
	raw, execErr := session.Execute(ctx, opts)
	elapsed := time.Since(start)
	if rc.Logger != nil {
		rc.Logger.SaveSession("formatter", raw, raw.ExitCode, elapsed, 0, 0.0)
	}
	if execErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(execErr, &exitErr) {
			return ReviewResult{}, fmt.Errorf("runner: formatter: execute: %w", execErr)
		}
		// ExitError: proceed to file-state check — formatter may have partially written.
	}

	// Re-parse via DetermineReviewOutcome (same parser as RealReview — DRY on critical path).
	outcome, outcomeErr := DetermineReviewOutcome(rc.TasksFile, currentTaskText, rc.Cfg.ProjectRoot)
	if outcomeErr != nil {
		return ReviewResult{}, fmt.Errorf("runner: formatter: re-parse: %w", outcomeErr)
	}
	return outcome, nil
}

// runEnvFallbackDiagnostic runs a Haiku-based diagnostic session that analyzes
// stdout/stderr from a failed execute session and decides whether the failure
// describes an environment issue. AllowedTools is restricted to "Read" — fallback
// physically cannot modify files, run Bash, or invoke MCP tools (Story 29-5 / E-2c).
//
// Returns:
//   - issue *EnvIssue when ENV_SETUP signal parsed (Category="env_setup_fallback").
//   - issue == nil when NO_ENV_ISSUE response or unparseable output (treated as
//     no-issue per defensive default — caller falls back to stuck detection).
//   - err != nil only on session crash (Claude exited non-ExitError). NO_ENV_ISSUE
//     response and parse failures return (nil, nil), not error.
//
// Story 29-5 (E-2c): Priority 4 fallback in checkEnvRecovery, called only after
// Priority 1+2+3 missed. Limit guarded by cfg.EnvFallbackCallLimit (default 1).
//
// Lifecycle integration:
//   - Caller MUST check envFallbackCallsForTask < cfg.EnvFallbackCallLimit BEFORE invocation.
//   - Caller invokes RecordEnvFallbackCall(success bool) after invocation —
//     success=true if issue != nil (env-issue detected), false otherwise.
//   - On halt path (limit reached + still no fix), caller invokes RecordEnvFallbackHalt().
func runEnvFallbackDiagnostic(ctx context.Context, rc RunConfig, stdout string, log *RunLogger) (*EnvIssue, error) {
	// Embed prompt + execute output combined into a single Prompt string.
	// session.Options has no StdinContent field; stdin delivery happens
	// automatically via maxPromptArgLen=0 (Windows .cmd shim fix).
	promptWithInput := envFallbackPrompt + "\n\n--- INPUT (stdout/stderr) ---\n\n" + stdout

	opts := session.Options{
		Command:                    rc.Cfg.ClaudeCommand,
		Dir:                        rc.Cfg.ProjectRoot,
		Prompt:                     promptWithInput,
		MaxTurns:                   rc.Cfg.MaxTurns,
		Model:                      rc.Cfg.DiagnosticModel, // Haiku
		OutputJSON:                 true,
		DangerouslySkipPermissions: true,
		AllowedTools:               "Read", // CRITICAL physical restriction (AC-4 — exact equality).
	}

	start := time.Now()
	raw, execErr := session.Execute(ctx, opts)
	elapsed := time.Since(start)
	if rc.Logger != nil {
		rc.Logger.SaveSession("env-fallback", raw, raw.ExitCode, elapsed, 0, 0.0)
	}
	if execErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(execErr, &exitErr) {
			return nil, fmt.Errorf("runner: env fallback diagnostic: %w", execErr)
		}
		// ExitError: Claude finished with non-zero exit but produced output — try to parse anyway.
	}

	// Parse session result to extract textual response.
	output := ""
	if sr, parseErr := session.ParseResult(raw, elapsed); parseErr == nil {
		output = sr.Output
	} else {
		// Parse failed — fall back to raw stdout (best-effort).
		output = string(raw.Stdout)
	}

	// Try to parse ENV_SETUP signal first.
	if desc, fixCmd := ParseEnvSetup(output); desc != "" {
		if log != nil {
			log.Info("[env-recovery] fallback diagnostic: env-issue detected",
				"detail", desc,
				"fix_cmd", fixCmd,
			)
		}
		return &EnvIssue{
			Category: "env_setup_fallback", // distinguish from "env_setup_signal" (Priority 2)
			Detail:   desc,
			FixCmd:   fixCmd,
			Count:    1,
			RawError: stdout,
		}, nil
	}

	// NO_ENV_ISSUE or unparseable — treated as no-issue (defensive default).
	if log != nil {
		log.Info("[env-recovery] fallback diagnostic: no env issue")
	}
	return nil, nil
}

// buildRetryHint constructs the retry-hint AppendSystemPrompt by substituting
// {{.Attempt}} and {{.Limit}} placeholders with current retry counter values.
// Story 30-2 (D-2c): used for type 1 (session crash) + type 3 (partial verdict)
// retry paths to give Claude an explicit format reminder. Type 2 (malformed
// free-form text) uses the formatter pipeline (Story 28.5), not retry hint.
//
// Implementation: simple strings.ReplaceAll (no text/template engine) for
// KISS — only two placeholders, no conditionals.
func buildRetryHint(attempt, limit int) string {
	if limit < 1 {
		limit = 1 // sanity floor: avoid misleading "N/0" hint when defaults are not applied
	}
	s := retryHintTemplate
	s = strings.ReplaceAll(s, "{{.Attempt}}", strconv.Itoa(attempt))
	s = strings.ReplaceAll(s, "{{.Limit}}", strconv.Itoa(limit))
	return s
}

// DetermineReviewOutcome computes ReviewResult from file state after a review session.
// Story 28.1 rewrote the order-of-checks: the canonical clean marker "# No findings"
// is recognised FIRST (before parsing severity blocks), and the Failed formula was
// fixed to `Failed = !Clean && !findingsNonEmpty` (v2.26 fix — the previous formula
// `!taskMarkedDone && !findingsNonEmpty` left cell 3 of the 4-state table silent-clean,
// which was the C-2 reproduce path).
//
// The eight cells across the [x]×content matrix (design v2.27 «Полная таблица 4 состояний»):
//
//	# | [x]  | content                | Clean | Failed | HasCleanMarker | HasUnparsed | len(Findings)
//	1 | Yes  | "# No findings"        | true  | false  | true           | false       | 0
//	2 | Yes  | "### [HIGH] ..."       | false | false  | false          | false       | >=1
//	3 | Yes  | empty/missing/ws       | false | true*  | false          | false       | 0   *v2.26 fix
//	4 | Yes  | freeform text          | false | false  | false          | true        | 0
//	5 | No   | "# No findings"        | false | true   | true           | false       | 0
//	6 | No   | "### [HIGH] ..."       | false | false  | false          | false       | >=1
//	7 | No   | empty/missing/ws       | false | true   | false          | false       | 0
//	8 | No   | freeform text          | false | false  | false          | true        | 0
//
// When findings file has parseable severity headers, parses them via findingSeverityRe
// (### [SEVERITY] Description) and agent fields via findingAgentRe (- **Агент**: <name>)
// into ReviewResult.Findings. Returns nil Findings when the marker matched (early return)
// or when content has no parseable severity headers.
// Findings without an agent field get Agent="" (backward compatible).
//
// UTF-8 BOM normalisation is applied via bytes.TrimPrefix on the raw findings bytes
// (defense-in-depth — IsMarkerClean does an analogous strings.TrimPrefix on the string
// path, design v2.23).
func DetermineReviewOutcome(tasksFile, currentTaskText, projectRoot string) (ReviewResult, error) {
	content, err := os.ReadFile(tasksFile)
	if err != nil {
		return ReviewResult{}, fmt.Errorf("runner: determine review outcome: %w", err)
	}

	desc := taskDescription(currentTaskText)
	taskMarkedDone := false
	lines := strings.Split(string(content), "\n")
	for _, line := range lines {
		if strings.Contains(line, desc) && config.TaskDoneRegex.MatchString(line) {
			taskMarkedDone = true
			break
		}
	}

	findingsPath := filepath.Join(projectRoot, "review-findings.md")
	findingsData, findingsErr := os.ReadFile(findingsPath)
	if findingsErr != nil && !errors.Is(findingsErr, os.ErrNotExist) {
		return ReviewResult{}, fmt.Errorf("runner: determine review outcome: %w", findingsErr)
	}
	// Story 28.1 / design v2.23: strip UTF-8 BOM before any downstream parsing.
	// IsMarkerClean does an analogous strings.TrimPrefix on the string path —
	// intentional defense-in-depth across []byte and string layers.
	findingsData = bytes.TrimPrefix(findingsData, []byte("\xEF\xBB\xBF"))

	// FIRST check — canonical clean marker. When the marker matches, early-return:
	// no severity-block parsing, no findings list. Cells 1 and 5 of the 4-state table.
	if IsMarkerClean(string(findingsData)) {
		return ReviewResult{
			Clean:              taskMarkedDone,  // cell 1: [x] + marker = clean
			Failed:             !taskMarkedDone, // cell 5: marker without [x] = retry
			HasCleanMarker:     true,
			TaskMarkedDone:     taskMarkedDone,
			HasUnparsedContent: false,
			Findings:           nil,
		}, nil
	}

	findingsNonEmpty := findingsErr == nil && len(strings.TrimSpace(string(findingsData))) > 0

	// Without the marker, Clean is impossible. v2.26 CRITICAL #1 fix: Failed must
	// derive from Clean, not from taskMarkedDone — otherwise cell 3 ([x] with empty
	// findings file) silently fell through to filter-to-zero LOW-only accept (C-2 reproduce).
	clean := false
	failed := !clean && !findingsNonEmpty

	// Parse severity findings when findings file has content.
	// For each finding, extract agent name from the block between ### headers.
	var findings []ReviewFinding
	if findingsNonEmpty {
		text := string(findingsData)
		// Two passes for clarity: indexes for block boundaries, matches for captured groups.
		severityIndexes := findingSeverityRe.FindAllStringSubmatchIndex(text, -1)
		severityMatches := findingSeverityRe.FindAllStringSubmatch(text, -1)
		for i, m := range severityMatches {
			// Extract the block from this ### to the next ### (or end of text).
			blockStart := severityIndexes[i][0]
			blockEnd := len(text)
			if i+1 < len(severityIndexes) {
				blockEnd = severityIndexes[i+1][0]
			}
			block := text[blockStart:blockEnd]

			f := ReviewFinding{
				Severity:    m[1],
				Description: strings.TrimSpace(m[2]),
			}
			// Parse agent field from within the finding block.
			if agentMatch := findingAgentRe.FindStringSubmatch(block); agentMatch != nil {
				f.Agent = agentMatch[1]
			}
			findings = append(findings, f)
		}
	}

	// Detect unparsed content: findings file has text but no parseable severity headers.
	hasUnparsed := findingsNonEmpty && len(findings) == 0

	return ReviewResult{
		Clean:              clean,  // always false on this path (marker would have early-returned)
		Failed:             failed, // v2.26: !Clean && !findingsNonEmpty
		HasCleanMarker:     false,
		TaskMarkedDone:     taskMarkedDone,
		HasUnparsedContent: hasUnparsed,
		Findings:           findings,
	}, nil
}

// IsMarkerClean reports whether content (after UTF-8 BOM and whitespace normalization)
// equals exactly the canonical clean marker "# No findings".
//
// BOM-stripping is duplicated here for safety against direct callsites that bypass
// DetermineReviewOutcome's normalization. This is intentional defense-in-depth, not
// duplication. strings.TrimSpace already handles CRLF/LF/CR and surrounding whitespace,
// so no extra newline normalization is needed.
func IsMarkerClean(content string) bool {
	content = strings.TrimPrefix(content, "\xEF\xBB\xBF")
	return strings.TrimSpace(content) == "# No findings"
}

// ClearFindingsFile removes review-findings.md from the project root.
// Returns nil when the file is already absent. On Windows os.Remove may fail with
// ERROR_SHARING_VIOLATION (antivirus / file indexer / PostToolUse hook holding the
// handle). In that case the function falls back to truncateFindingsFile — overwrites
// the file with zero bytes. The semantic is identical for downstream callers:
// DetermineReviewOutcome treats absent and empty findings the same way (Story 28.4
// v2.24, design v2.27).
//
// Called at task start, after clean review, before every review retry (Story 28.4
// AC-9), and when the skip-review marker bypasses review (Story 26.5).
func ClearFindingsFile(projectRoot string) error {
	path := filepath.Join(projectRoot, "review-findings.md")
	err := os.Remove(path)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	// os.Remove failed for a reason other than NotExist — likely Windows
	// ERROR_SHARING_VIOLATION. Fall back to truncate so the file becomes empty,
	// which is observationally equivalent to absent for DetermineReviewOutcome.
	if truncErr := truncateFindingsFile(path); truncErr != nil {
		return fmt.Errorf("runner: clear findings: %w", truncErr)
	}
	return nil
}

// truncateFindingsFile overwrites the given path with zero bytes. Used as the
// Windows-friendly fallback for ClearFindingsFile when os.Remove cannot delete
// the file (ERROR_SHARING_VIOLATION). Returns the underlying os.WriteFile error
// on failure so callers can wrap with their own prefix.
func truncateFindingsFile(path string) error {
	return os.WriteFile(path, []byte{}, 0644)
}

// subAgentNames lists the 5 sub-agent prompt file basenames (without `.md`)
// in the order Claude reads them in the review session. Order is stable and
// matches the historical inline injection order (quality → implementation →
// simplification → design-principles → test-coverage).
var subAgentNames = []string{
	"quality",
	"implementation",
	"simplification",
	"design-principles",
	"test-coverage",
}

// subAgentPromptByName maps a basename to the embedded prompt content.
// Used by SetupSubAgentFiles to write each prompt to disk.
var subAgentPromptByName = map[string]string{
	"quality":           agentQualityPrompt,
	"implementation":    agentImplementationPrompt,
	"simplification":    agentSimplificationPrompt,
	"design-principles": agentDesignPrinciplesPrompt,
	"test-coverage":     agentTestCoveragePrompt,
}

// BuildAgentPromptsContent returns a compact reference block listing the 5
// sub-agent prompt file paths under agentDir. Sub-agents are launched via the
// Task tool with their prompt loaded via Read from <agentDir>/<name>.md.
//
// Story 30-1 (D-2a) reduced inline ~17 KB injection to a ~1-2 KB reference
// block to avoid review-session truncation on large diffs. Sub-agent prompt
// files are deployed to .ralph/agents/ at run start by SetupSubAgentFiles.
//
// Caller MUST invoke SetupSubAgentFiles first so file paths are valid when
// Claude reads them. Pass the absolute path returned by SetupSubAgentFiles
// as the agentDir argument.
func BuildAgentPromptsContent(agentDir string) string {
	var sb strings.Builder
	for i, name := range subAgentNames {
		if i > 0 {
			sb.WriteString("\n\n")
		}
		fmt.Fprintf(&sb,
			"#### Agent %d: %s\n\nPrompt file: %s/%s.md\n(Read via Read tool, then invoke this agent via Task tool with that prompt as system instruction.)\n",
			i+1, name, agentDir, name)
	}
	return sb.String()
}

// SetupSubAgentFiles writes the 5 embedded sub-agent prompts to
// <projectRoot>/.ralph/agents/<name>.md at run start. The directory
// .ralph/agents is created if absent. Files are overwritten on every run
// (immutable from the project's perspective; ralph owns this directory).
//
// Caller (typically Run() before r.Execute) MUST invoke this before
// BuildAgentPromptsContent so file paths are valid when Claude reads them
// via the Task tool.
//
// Returns the absolute path of the agent directory (.../.ralph/agents) for
// passing to BuildAgentPromptsContent. Errors are wrapped with
// "runner: setup sub-agent files: %w" prefix.
//
// Defensive: refuses to overwrite a non-regular file (symlink, device, …)
// to mitigate the symlink-attack vector — see Edge case #5 in Story 30-1.
//
// Story 30-1 (D-2a).
func SetupSubAgentFiles(projectRoot string) (string, error) {
	absRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		return "", fmt.Errorf("runner: setup sub-agent files: abs: %w", err)
	}
	agentDir := filepath.Join(absRoot, ".ralph", "agents")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		return "", fmt.Errorf("runner: setup sub-agent files: mkdir: %w", err)
	}
	for _, name := range subAgentNames {
		path := filepath.Join(agentDir, name+".md")
		// Defensive symlink check: refuse to overwrite anything that exists
		// at the target path but is not a regular file. Prevents an attacker-
		// or accident-planted symlink from being overwritten via os.WriteFile.
		if info, lstatErr := os.Lstat(path); lstatErr == nil {
			if !info.Mode().IsRegular() {
				return "", fmt.Errorf("runner: setup sub-agent files: refusing to overwrite non-regular file %s (mode=%v)", path, info.Mode())
			}
		}
		content, ok := subAgentPromptByName[name]
		if !ok {
			return "", fmt.Errorf("runner: setup sub-agent files: missing embed for %s", name)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return "", fmt.Errorf("runner: setup sub-agent files: write %s: %w", name, err)
		}
	}
	return agentDir, nil
}

// taskDescription extracts the description from a task line, stripping the
// checkbox prefix ("- [ ] " or "- [x] ") and leading whitespace.
func taskDescription(taskLine string) string {
	trimmed := strings.TrimSpace(taskLine)
	if idx := strings.Index(trimmed, "] "); idx >= 0 {
		return strings.TrimSpace(trimmed[idx+2:])
	}
	return trimmed
}

// checkBudget checks cumulative cost against BudgetMaxUSD after each RecordSession.
// Returns nil if budget is disabled, under threshold, or user chose to continue (retry).
// Returns errBudgetSkip if user chose to skip (SkipTask already called).
// Returns other error for quit, gate errors, or hard stop (no gates).
// budgetWarned is a per-task flag; when set, warning is not repeated.
func (r *Runner) checkBudget(ctx context.Context, taskText string, budgetWarned *bool) error {
	if r.Cfg.BudgetMaxUSD <= 0 || r.Metrics == nil {
		return nil
	}
	log := r.logger()
	cumCost := r.Metrics.CumulativeCost()
	budgetMax := r.Cfg.BudgetMaxUSD
	warnAt := budgetMax * float64(r.Cfg.BudgetWarnPct) / 100

	if cumCost >= budgetMax {
		log.Error("budget exceeded",
			"cost", fmt.Sprintf("%.2f", cumCost),
			"budget", fmt.Sprintf("%.2f", budgetMax),
		)
		if r.Cfg.GatesEnabled && r.EmergencyGatePromptFn != nil {
			emergencyText := fmt.Sprintf("budget exceeded ($%.2f/$%.2f) for %q", cumCost, budgetMax, taskText)
			decision, gateErr := r.EmergencyGatePromptFn(ctx, emergencyText)
			if gateErr != nil {
				return fmt.Errorf("runner: budget gate: %w", gateErr)
			}
			if decision.Action == config.ActionQuit {
				return fmt.Errorf("runner: budget exceeded ($%.2f/$%.2f): %w", cumCost, budgetMax, decision)
			}
			if decision.Action == config.ActionSkip {
				taskDesc := taskDescription(taskText)
				commitOrphanedFixes(ctx, r.Git, TaskHash(taskText), r.logger())
				if err := SkipTask(r.TasksFile, taskDesc); err != nil {
					return err
				}
				return errBudgetSkip
			}
			// retry: continue execution despite exceeded budget
			return nil
		}
		return fmt.Errorf("runner: budget exceeded ($%.2f/$%.2f): cost limit reached", cumCost, budgetMax)
	}

	if cumCost >= warnAt && !*budgetWarned {
		*budgetWarned = true
		log.Warn("budget warning",
			"cost", fmt.Sprintf("%.2f", cumCost),
			"warn_at", fmt.Sprintf("%.2f", warnAt),
			"budget", fmt.Sprintf("%.2f", budgetMax),
		)
		taskDesc := taskDescription(taskText)
		msg := fmt.Sprintf("Budget warning: $%.2f of $%.2f (%.0f%%). Consider wrapping up.", cumCost, budgetMax, cumCost/budgetMax*100)
		if err := InjectFeedback(r.TasksFile, taskDesc, msg); err != nil {
			log.Warn("budget feedback injection failed", "error", err.Error())
		}
	}
	return nil
}

// checkTaskBudget checks current task cost against TaskBudgetMaxUSD after each RecordSession.
// Returns nil if task budget is disabled (0), under threshold, or user chose to continue (retry).
// Returns errBudgetSkip if user chose to skip or no gates available (SkipTask already called).
// Returns other error for quit or gate errors.
func (r *Runner) checkTaskBudget(ctx context.Context, taskText string) error {
	if r.Cfg.TaskBudgetMaxUSD <= 0 || r.Metrics == nil {
		return nil
	}
	taskCost := r.Metrics.CurrentTaskCost()
	taskMax := r.Cfg.TaskBudgetMaxUSD
	if taskCost < taskMax {
		return nil
	}
	log := r.logger()
	log.Error("task budget exceeded",
		"task", taskText,
		"cost", fmt.Sprintf("%.2f", taskCost),
		"task_budget", fmt.Sprintf("%.2f", taskMax),
	)
	if r.Cfg.GatesEnabled && r.EmergencyGatePromptFn != nil {
		emergencyText := fmt.Sprintf("task budget exceeded ($%.2f/$%.2f) for %q", taskCost, taskMax, taskText)
		decision, gateErr := r.EmergencyGatePromptFn(ctx, emergencyText)
		if gateErr != nil {
			return fmt.Errorf("runner: task budget gate: %w", gateErr)
		}
		if decision.Action == config.ActionQuit {
			return fmt.Errorf("runner: task budget exceeded ($%.2f/$%.2f): %w", taskCost, taskMax, decision)
		}
		if decision.Action == config.ActionSkip {
			taskDesc := taskDescription(taskText)
			commitOrphanedFixes(ctx, r.Git, TaskHash(taskText), r.logger())
			if err := SkipTask(r.TasksFile, taskDesc); err != nil {
				return err
			}
			return errBudgetSkip
		}
		// retry: continue execution despite exceeded task budget
		return nil
	}
	// No gates: auto-skip the task
	taskDesc := taskDescription(taskText)
	commitOrphanedFixes(ctx, r.Git, TaskHash(taskText), r.logger())
	if err := SkipTask(r.TasksFile, taskDesc); err != nil {
		return err
	}
	return errBudgetSkip
}

// recordGateDecision logs a structured "gate decision" event and records GateStats
// in the MetricsCollector. Called from all 4 gate locations (execute emergency,
// review emergency, normal gate, distillation gate).
func (r *Runner) recordGateDecision(action string, waitMs int64, taskText string) {
	log := r.logger()
	log.Info("gate decision",
		"step_type", "gate",
		"action", action,
		"wait_ms", fmt.Sprintf("%d", waitMs),
		"task", taskText,
	)
	if r.Metrics != nil {
		stats := GateStats{
			TotalPrompts: 1,
			TotalWaitMs:  waitMs,
			LastAction:   action,
		}
		switch action {
		case config.ActionApprove:
			stats.Approvals = 1
		case config.ActionQuit:
			stats.Rejections = 1
		case config.ActionSkip:
			stats.Skips = 1
		}
		r.Metrics.RecordGate(stats)
	}
}

// persistEscalation saves the current TaskEscalation state for crash recovery (AC-6).
// Best-effort: errors are logged but do not fail the run.
//
// Story 31-1 (Epic 31): always sets taskEsc.StateVersion = CurrentEscalationStateVersion
// before save. This guarantees that any state.json written by v3.2+ ralph code
// carries the version sentinel, and lets LoadEscalationState reliably distinguish
// pre-v3.2 entries (StateVersion == 0) from legitimate v3.2+ states with
// DiagnosticDone == true (e.g. after a verdict=continue/retry that did not reset
// the flag). Without this bump, the migration heuristic would clobber legitimate
// fresh-v3.2 states on every load.
func (r *Runner) persistEscalation(taskHash string, taskEsc *TaskEscalation) {
	log := r.logger()
	taskEsc.StateVersion = CurrentEscalationStateVersion
	stateMap, loadErr := LoadEscalationState(r.Cfg.ProjectRoot)
	if loadErr != nil {
		log.Warn("escalation state load for save failed", "error", loadErr.Error())
		stateMap = make(map[string]*TaskEscalation)
	}
	stateMap[taskHash] = taskEsc
	if saveErr := SaveEscalationState(r.Cfg.ProjectRoot, stateMap); saveErr != nil {
		log.Warn("escalation state save failed", "error", saveErr.Error())
	}
}

// removeEscalation removes a task's escalation state on completion (AC-7).
func (r *Runner) removeEscalation(taskHash string) {
	log := r.logger()
	stateMap, loadErr := LoadEscalationState(r.Cfg.ProjectRoot)
	if loadErr != nil || len(stateMap) == 0 {
		return
	}
	delete(stateMap, taskHash)
	if saveErr := SaveEscalationState(r.Cfg.ProjectRoot, stateMap); saveErr != nil {
		log.Warn("escalation state cleanup failed", "error", saveErr.Error())
	}
}

// acceptAsClean applies the smoke-test-disagreement cleanup pattern used when
// CrossModelSmokeTest verdicts "disagree" (AC-D4.3): it clears review findings,
// commits any orphaned fixes, marks the task as skipped in sprint-tasks.md, and
// appends a symmetric EscalationHistory entry tagged with `stepName` (SPINNING
// or EXHAUSTED) so telemetry is the same from either call site.
//
// All failures are logged as warnings and non-fatal — skip-task errors don't halt
// the run. Callers must still set their own flow-control flags (skipTask for
// execute retry loop, spinSkipTask for review cycle loop) before breaking.
func (r *Runner) acceptAsClean(ctx context.Context, taskText, stepName string, taskEsc *TaskEscalation, log *RunLogger) {
	_ = ClearFindingsFile(r.Cfg.ProjectRoot)
	commitOrphanedFixes(ctx, r.Git, TaskHash(taskText), log)
	if skipErr := SkipTask(r.TasksFile, taskDescription(taskText)); skipErr != nil {
		log.Warn("smoke test accepted: skip task warning", "err", skipErr.Error())
	}
	taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
		StepName: stepName,
		Action:   "smoke_test disagreed — findings treated as hallucination",
		Result:   "accepted",
	})
}

// handleHalt implements Step 5 of the escalation ladder.
// In interactive mode (GatesEnabled): shows diagnostic gate with R/E/S options.
// In non-interactive mode: saves diagnostic bundle to .ralph/escalation-halt.json and returns error.
// This method is called from all 4 escalation halt callsites (BLOCKER, STUCK, SPINNING, EXHAUSTED).
func (r *Runner) handleHalt(ctx context.Context, taskEsc *TaskEscalation) error {
	log := r.logger()
	bundle := buildDiagnosticBundle(ctx, r.Cfg, taskEsc)

	if r.Cfg.GatesEnabled && r.EmergencyGatePromptFn != nil {
		// Interactive path: show gate with diagnostic bundle.
		gateText := formatDiagnosticBundle(bundle)
		if r.Metrics != nil {
			gateText += fmt.Sprintf("\nCost so far: $%.2f\n", r.Metrics.CumulativeCost())
		}

		gateT0 := time.Now()
		decision, gateErr := r.EmergencyGatePromptFn(ctx, gateText)
		gateElapsed := time.Since(gateT0)
		if r.Metrics != nil {
			r.Metrics.RecordLatency(LatencyBreakdown{GateMs: gateElapsed.Milliseconds()})
		}
		if gateErr != nil {
			if r.Metrics != nil {
				r.Metrics.RecordError(CategorizeError(gateErr), gateErr.Error())
			}
			return fmt.Errorf("runner: escalation halt gate: %w", gateErr)
		}
		r.recordGateDecision(decision.Action, gateElapsed.Milliseconds(), taskEsc.CurrentTaskText)

		switch decision.Action {
		case config.ActionRetry:
			// Reset escalation counters for fresh start.
			taskEsc.ErrorInjectionRetries = 0
			taskEsc.WasRewritten = false
			taskEsc.DiagnosticDone = false
			taskEsc.DiagnosticContinueCount = 0
			taskEsc.EscalationHistory = nil
			if decision.Feedback != "" {
				taskDesc := taskDescription(taskEsc.CurrentTaskText)
				if err := InjectFeedback(r.TasksFile, taskDesc, decision.Feedback); err != nil {
					return err
				}
			}
			return nil // caller should retry
		case config.ActionQuit:
			return fmt.Errorf("runner: escalation halt: %w", decision)
		default:
			// ActionSkip or unknown — stop run (R-2: no skip)
			return fmt.Errorf("runner: escalation halt: stopped by user")
		}
	}

	// Non-interactive path: save diagnostic bundle to JSON file.
	haltPath := escalationHaltPath(r.Cfg.ProjectRoot)
	if mkErr := os.MkdirAll(filepath.Dir(haltPath), 0755); mkErr != nil {
		log.Warn("[escalation] cannot create .ralph dir", "error", mkErr.Error())
	}
	data, marshalErr := json.MarshalIndent(bundle, "", "  ")
	if marshalErr != nil {
		log.Warn("[escalation] cannot marshal diagnostic bundle", "error", marshalErr.Error())
	} else {
		if writeErr := os.WriteFile(haltPath, data, 0644); writeErr != nil {
			log.Warn("[escalation] cannot write escalation-halt.json", "error", writeErr.Error())
		}
	}

	taskName := taskDescription(taskEsc.CurrentTaskText)
	return fmt.Errorf("runner: escalation exhausted for task %q: see .ralph/escalation-halt.json", taskName)
}

// ResumeExtraction invokes claude --resume with -p extraction prompt to capture
// WIP progress and failure insights from an interrupted execute session.
// Returns nil when sessionID is empty (nothing to resume).
// When mc is non-nil, merges resume session metrics (tokens, cost) into the current task (BUG-11).
// After session: snapshot-diffs LEARNINGS.md and validates new entries via KnowledgeWriter.
func ResumeExtraction(ctx context.Context, cfg *config.Config, kw KnowledgeWriter, logger *RunLogger, mc *MetricsCollector, sessionID string) error {
	if sessionID == "" {
		return nil
	}

	// Snapshot LEARNINGS.md before session for post-validation diff
	learningsPath := filepath.Join(cfg.ProjectRoot, "LEARNINGS.md")
	snapshot, readErr := os.ReadFile(learningsPath)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return fmt.Errorf("runner: resume extraction: snapshot: %w", readErr)
	}

	// Story 10.6 AC7: compaction counter for resume session.
	resumeCounterPath, resumeCounterCleanup := CreateCompactCounter()
	defer resumeCounterCleanup()

	opts := session.Options{
		Command: cfg.ClaudeCommand,
		Dir:     cfg.ProjectRoot,
		Resume:  sessionID,
		Prompt:  resumeExtractionPrompt,
		// No MaxTurns for resume — extraction prompt is short and must run to natural
		// completion. Capping at cfg.MaxTurns caused resume sessions to exhaust all
		// turns trying to continue the work instead of just extracting insights.
		Model:                      cfg.ModelExecute,
		OutputJSON:                 true,
		DangerouslySkipPermissions: true,
	}
	if resumeCounterPath != "" {
		opts.Env = map[string]string{"RALPH_COMPACT_COUNTER": resumeCounterPath}
	}

	start := time.Now()
	raw, execErr := session.Execute(ctx, opts)
	elapsed := time.Since(start)
	if logger != nil {
		logger.SaveSession("resume", raw, raw.ExitCode, elapsed, 0, 0.0)
	}

	if execErr != nil {
		return fmt.Errorf("runner: resume extraction: execute: %w", execErr)
	}

	sr, parseErr := session.ParseResult(raw, elapsed)
	if parseErr != nil {
		return fmt.Errorf("runner: resume extraction: parse: %w", parseErr)
	}

	// Warn when resume session exhausted turns — prompt did not constrain work.
	if logger != nil && sr.Truncated {
		turns, cost := 0, 0.0
		if sr.Metrics != nil {
			turns = sr.Metrics.NumTurns
			cost = sr.Metrics.CostUSD
		}
		logger.Warn("resume extraction: session truncated (error_max_turns)",
			"session_id", sr.SessionID,
			"turns", fmt.Sprintf("%d", turns),
			"cost", fmt.Sprintf("$%.3f", cost),
		)
	}

	// BUG-11: merge resume session metrics into the current task
	resumeCompactions := CountCompactions(resumeCounterPath)
	resumeFillPct := EstimateMaxContextFill(sr.Metrics, DefaultContextWindow, cfg.ModelExecute)
	logContextFill(logger, sr.Metrics, resumeFillPct, "resume", cfg.ModelExecute)
	LogContextWarnings(logger, resumeFillPct, resumeCompactions, cfg.MaxTurns, cfg.ContextWarnPct, cfg.ContextCriticalPct)
	if mc != nil {
		mc.RecordSession(sr.Metrics, cfg.ModelExecute, "resume", elapsed.Milliseconds(), resumeCompactions, resumeFillPct)
	}

	if err := kw.WriteProgress(ctx, ProgressData{SessionID: sr.SessionID}); err != nil {
		return fmt.Errorf("runner: resume extraction: write progress: %w", err)
	}

	// Post-validate new LEARNINGS.md entries via snapshot-diff
	if err := kw.ValidateNewLessons(ctx, LessonsData{
		Source:      "resume-extraction",
		Snapshot:    string(snapshot),
		BudgetLimit: cfg.LearningsBudget,
	}); err != nil {
		return fmt.Errorf("runner: resume extraction: validate lessons: %w", err)
	}

	return nil
}

// InjectFeedback writes a user feedback line into tasksFile under the task
// matching taskDesc. The feedback line is indented with 2 spaces and prefixed
// with config.FeedbackPrefix. If a feedback line already exists under the task,
// it is replaced in-place (deduplication). Otherwise the new line is inserted
// after any existing indented lines under the task.
// Error wrapping: "runner: inject feedback:" prefix for all error returns.
func InjectFeedback(tasksFile, taskDesc, feedback string) error {
	content, err := os.ReadFile(tasksFile)
	if err != nil {
		return fmt.Errorf("runner: inject feedback: %w", err)
	}

	lines := strings.Split(string(content), "\n")
	taskIdx := -1
	for i, line := range lines {
		if strings.Contains(line, taskDesc) {
			taskIdx = i
			break
		}
	}
	if taskIdx < 0 {
		return fmt.Errorf("runner: inject feedback: task not found: %s", taskDesc)
	}

	feedbackLine := "  " + config.FeedbackPrefix + " " + feedback

	// Scan indented block under the task: replace existing feedback line if found.
	insertIdx := taskIdx + 1
	for insertIdx < len(lines) && len(lines[insertIdx]) > 0 && (lines[insertIdx][0] == ' ' || lines[insertIdx][0] == '\t') {
		if strings.Contains(lines[insertIdx], config.FeedbackPrefix) {
			lines[insertIdx] = feedbackLine
			return os.WriteFile(tasksFile, []byte(strings.Join(lines, "\n")), 0644)
		}
		insertIdx++
	}

	// No existing feedback line — insert at end of indented block.
	lines = append(lines[:insertIdx], append([]string{feedbackLine}, lines[insertIdx:]...)...)

	return os.WriteFile(tasksFile, []byte(strings.Join(lines, "\n")), 0644)
}

// RevertTask changes a completed task ([x]) back to open ([ ]) in tasksFile.
// The task must match taskDesc AND be marked done (config.TaskDoneRegex).
// Error wrapping: "runner: revert task:" prefix for all error returns.
func RevertTask(tasksFile, taskDesc string) error {
	content, err := os.ReadFile(tasksFile)
	if err != nil {
		return fmt.Errorf("runner: revert task: %w", err)
	}

	lines := strings.Split(string(content), "\n")
	found := false
	for i, line := range lines {
		if strings.Contains(line, taskDesc) && config.TaskDoneRegex.MatchString(line) {
			lines[i] = strings.Replace(line, config.TaskDone, config.TaskOpen, 1)
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("runner: revert task: task not found: %s", taskDesc)
	}

	return os.WriteFile(tasksFile, []byte(strings.Join(lines, "\n")), 0644)
}

// SkipTask changes an open task ([ ]) to done ([x]) in tasksFile.
// The task must match taskDesc AND be marked open (config.TaskOpenRegex).
// Error wrapping: "runner: skip task:" prefix for all error returns.
func SkipTask(tasksFile, taskDesc string) error {
	content, err := os.ReadFile(tasksFile)
	if err != nil {
		return fmt.Errorf("runner: skip task: %w", err)
	}

	lines := strings.Split(string(content), "\n")
	found := false
	for i, line := range lines {
		if strings.Contains(line, taskDesc) && config.TaskOpenRegex.MatchString(line) {
			lines[i] = strings.Replace(line, config.TaskOpen, config.TaskDone, 1)
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("runner: skip task: task not found: %s", taskDesc)
	}

	return os.WriteFile(tasksFile, []byte(strings.Join(lines, "\n")), 0644)
}

// buildTemplateData creates config.TemplateData consistently across all call sites.
// Centralizes field assignment so new template fields are added in one place.
func buildTemplateData(cfg *config.Config, serenaHint string, hasFindings, hasLearnings bool) config.TemplateData {
	return config.TemplateData{
		GatesEnabled:  cfg.GatesEnabled,
		SerenaEnabled: serenaHint != "",
		HasFindings:   hasFindings,
		HasLearnings:  hasLearnings,
	}
}

// RunConfig passes dependencies to runner functions.
type RunConfig struct {
	Cfg           *config.Config
	Git           GitClient
	TasksFile     string          // path to sprint-tasks.md
	SerenaHint    string          // Serena MCP prompt hint (empty if unavailable)
	Knowledge     KnowledgeWriter // records execution progress and validates lessons (nil = skip)
	Logger        *RunLogger      // session log writer (nil = skip session logging)
	LastDiffStats *DiffStats      // diff stats from last execute cycle (DESIGN-4: review model routing)
	IsGate        bool            // true when current task has [GATE] tag (DESIGN-4: forces standard review model)
	HydraDetected bool            // true when hydra pattern detected (DESIGN-4: escalates to standard review model)
	// Story 9.3: progressive review fields (FR72-FR76)
	Cycle           int               // current review cycle (1-based)
	MinSeverity     SeverityLevel     // minimum severity threshold for this cycle
	MaxFindings     int               // findings budget for this cycle
	IncrementalDiff bool              // true when review should use incremental diff (cycle 3+)
	HighEffort      bool              // true when extended thinking should be used (cycle 3+)
	PrevFindings    string            // previous cycle findings text for incremental review context
	Env             map[string]string // environment variables passed to review session (e.g., RALPH_COMPACT_COUNTER)
	TaskBaseSHA     string            // SHA before first commit of current task — review diffs from here
	AgentDir        string            // absolute path to deployed sub-agent prompts directory; used by BuildAgentPromptsContent (Story 30-1 / D-2a)
	ReviewRetryHint string            // Story 30-2 (D-2c): retry hint pass-through for review session type 1 + type 3 retries. Set by Execute loop before r.review(...) callsite when retryHintsInjectedForTask > 0; consumed by RealReview before assigning opts.AppendSystemPrompt. Empty string = no hint (first attempt or after consumption).
}

// Runner orchestrates the execute-review loop with injectable dependencies.
// Public API: Run() creates a Runner internally. Tests construct Runner directly.
// EmergencyGatePromptFn: called at execute/review exhaustion when gates enabled.
// Uses same GatePromptFunc type as GatePromptFn but creates Gate{Emergency: true}.
// DistillFn: called after clean review when budget check and cooldown pass (Story 6.5a).
// SerenaSyncFn: called after execute loop when sync enabled and Serena available. Nil = no sync capability.
// Logger: structured log writer; nil falls back to NopLogger (no-op, no file I/O).
type Runner struct {
	Cfg                     *config.Config
	Git                     GitClient
	TasksFile               string                                                                                            // path to sprint-tasks.md
	ReviewFn                ReviewFunc                                                                                        // called after each successful execute with commit
	GatePromptFn            GatePromptFunc                                                                                    // called after clean review on [GATE] or checkpoint tasks when gates enabled
	EmergencyGatePromptFn   GatePromptFunc                                                                                    // called at execute/review exhaustion when gates enabled (Story 5.5)
	ResumeExtractFn         ResumeExtractFunc                                                                                 // called before retry to extract session context
	DistillFn               DistillFunc                                                                                       // called after clean review when budget+cooldown checks pass (Story 6.5a)
	SerenaSyncFn            func(ctx context.Context, opts SerenaSyncOpts) (*session.SessionResult, error)                    // called after execute loop when sync enabled and Serena available
	SleepFn                 func(time.Duration)                                                                               // injectable sleep for testable backoff
	HeadCheckRetries        int                                                                                               // HEAD polling attempts after session exit (0 = default 1, set to headCheckRetries in NewRunner)
	Knowledge               KnowledgeWriter                                                                                   // records execution progress and validates lessons
	CodeIndexer             CodeIndexerDetector                                                                               // detects code indexing tools (Serena MCP)
	Logger                  *RunLogger                                                                                        // structured log writer; nil = NopLogger
	Metrics                 *MetricsCollector                                                                                 // accumulates session metrics; nil = no collection
	Similarity              *SimilarityDetector                                                                               // detects repeating diff patterns; nil = disabled (Story 7.8)
	RewriteTaskFn           func(ctx context.Context, cfg *config.Config, params RewriteParams) (string, error)               // injectable for testing; nil = RewriteTask
	ReplaceTaskFn           func(tasksFile, oldText, newText string) error                                                    // injectable for testing; nil = ReplaceTask (DEPRECATED fallback for crash-recovery)
	ReplaceTaskByLineFn     func(tasksFile string, lineNum int, newText string) error                                         // injectable for testing; nil = ReplaceTaskByLine (primary path)
	RegenEpicFn             func(ctx context.Context, cfg *config.Config, params RegenEpicParams) (string, error)             // injectable for testing; nil = RegenEpic
	RunDiagnosticFn         func(ctx context.Context, cfg *config.Config, params DiagnosticParams) (*DiagnosticResult, error) // injectable for testing; nil = RunDiagnostic
	GenerateEnvFixFn        func(ctx context.Context, cfg *config.Config, issue EnvIssue, failedTask string) (string, error)  // injectable for testing; nil = GenerateEnvFixTask
	DecomposeTaskFn         func(ctx context.Context, cfg *config.Config, params DecomposeParams) ([]Subtask, error)          // injectable for testing; nil = DecomposeTask (AC-D2.7)
	InsertSubtasksFn        func(tasksFile string, parentLineNum int, parentDepth int, subtasks []Subtask) error              // injectable for testing; nil = InsertSubtasks (AC-D2.7)
	CrossModelSmokeTestFn   func(ctx context.Context, cfg *config.Config, params SmokeTestParams) (*SmokeTestResult, error)   // injectable for testing; nil = CrossModelSmokeTest (AC-D4.5)
	lastVerifyOutput        string                                                                                            // output from last RunVerifyCommand after commit (Story 22.5)
	nextAppendSysPrompt     string                                                                                            // one-shot injection for next session.Execute (Story 23.1)
	AgentDir                string                                                                                            // absolute path to deployed sub-agent prompts directory; set by Run() via SetupSubAgentFiles (Story 30-1 / D-2a)
	envFallbackCallsForTask int                                                                                               // Story 29-5 (E-2c): per-task counter of Haiku env-fallback diagnostic invocations. Reset to 0 on every task in Execute task-loop. Bound by cfg.EnvFallbackCallLimit.
}

// logger returns the Runner's logger, falling back to NopLogger when Logger is nil.
// All Execute internals call logger() rather than accessing Logger directly so that
// tests that do not set Logger never see a nil-pointer panic.
func (r *Runner) logger() *RunLogger {
	if r.Logger == nil {
		return NopLogger()
	}
	return r.Logger
}

// Execute runs the main task loop: startup recovery, then iterate over tasks.
// Startup: recovers dirty working tree (RecoverDirtyState), non-dirty health errors abort.
// Each iteration: read tasks → scan → review cycle loop
// (read findings → assemble prompt → execute retry → review → check Clean,
// stop at MaxReviewIterations (FR24)).
// Prompt is assembled inside the review cycle loop so each execute iteration
// gets fresh findings content from review-findings.md.
// Execute retry: session.Execute → check commit → retry on no-commit or non-zero
// exit up to Cfg.MaxIterations per review cycle.
// Stuck detection (Story 7.5): tracks consecutive no-commit attempts across tasks.
// When consecutiveNoCommit >= StuckThreshold (and threshold > 0), calls handleStuck
// for escalation (Story 23.1). Counter resets to 0 after handleStuck and on successful commit.
// StuckThreshold == 0 disables detection. Stuck does NOT terminate the loop.
// At exhaustion points (execute attempts or review cycles), when GatesEnabled and
// EmergencyGatePromptFn is set, shows emergency gate instead of returning error.
// Emergency gate: quit returns wrapped GateDecision (exit code 2), skip marks task
// done via SkipTask and proceeds to next task (bypasses completedTasks increment
// and normal gate check), retry resets counter and continues.
// After clean review (not emergency skip), increments completedTasks counter and checks gate triggers:
// [GATE] tag (Story 5.2) or checkpoint every N tasks (Story 5.4, GatesCheckpoint > 0).
// When GatesEnabled and either trigger fires (OR logic) and GatePromptFn is set,
// calls GatePromptFn with enriched text (checkpoint appends "(checkpoint every N)").
// Quit returns wrapped GateDecision error (exit code 2).
// Retry decrements completedTasks, injects feedback into sprint-tasks.md, reverts
// task [x]→[ ], and continues the outer loop. Retries count toward MaxIterations.
// After gate: increments MonotonicTaskCounter in DistillState, checks budget (NearLimit)
// and cooldown (counter - lastDistill >= DistillCooldown). If both pass, calls DistillFn.
// Distillation failures are non-fatal: ErrBadFormat gets one free retry, then human gate.
// Loops up to Cfg.MaxIterations task-processing cycles in the outer loop.
// After the execute loop (before Metrics.Finish), runs Serena memory sync when
// SerenaSyncEnabled && trigger == "run" && SerenaSyncFn != nil && CodeIndexer.Available.
// Sync is best-effort: failure does not affect runErr.
// Structured progress is written to Logger (file + stderr) at every key decision point.
// Returns RunMetrics (nil on early error before collection starts) and error.
// Returns nil error when all tasks are complete. Returns error on any failure.
func (r *Runner) Execute(ctx context.Context) (*RunMetrics, error) {
	log := r.logger()
	tasksBase := filepath.Base(r.TasksFile)
	log.Info("run started", "tasks_file", tasksBase)

	// Capture initial HEAD SHA for diff summary in sync (best-effort).
	// Only call when batch sync is active to avoid consuming mock HeadCommit slots.
	var initialCommit string
	if r.Cfg.SerenaSyncEnabled && r.Cfg.SerenaSyncTrigger == "run" {
		initialCommit, _ = r.Git.HeadCommit(ctx)
	}

	runErr := r.execute(ctx)
	if runErr != nil {
		log.Error("run finished", "status", "error", "error", runErr.Error())
	} else {
		log.Info("run finished", "status", "ok")
	}

	// Serena sync: batch mode only when trigger == "run" (AC #2, #3, #4).
	if r.Cfg.SerenaSyncEnabled && r.Cfg.SerenaSyncTrigger == "run" &&
		r.SerenaSyncFn != nil && r.CodeIndexer != nil &&
		r.CodeIndexer.Available(r.Cfg.ProjectRoot) {
		r.runSerenaSync(ctx, initialCommit, "")
	} else if r.Cfg.SerenaSyncEnabled && r.Cfg.SerenaSyncTrigger == "run" &&
		(r.CodeIndexer == nil || !r.CodeIndexer.Available(r.Cfg.ProjectRoot)) {
		log.Info("serena sync skipped", "reason", "serena not available")
	}

	if r.Metrics != nil {
		rm := r.Metrics.Finish()
		return &rm, runErr
	}
	return nil, runErr
}

// execute is the internal implementation of Execute.
// Execute wraps this with run-level log lines; execute contains the actual loop.
func (r *Runner) execute(ctx context.Context) error {
	log := r.logger()

	// M7: Recover interrupted distillation BEFORE git state recovery
	if err := RecoverDistillation(r.Cfg.ProjectRoot); err != nil {
		return fmt.Errorf("runner: startup: %w", err)
	}

	// Story 10.6 AC1: ensure compact hook is installed once per run.
	// Error is non-fatal: log warning and continue.
	if hookErr := EnsureCompactHook(r.Cfg.ProjectRoot); hookErr != nil {
		log.Warn("compact hook setup failed", "error", hookErr.Error())
	}

	// Story 6.7: Serena MCP detection at startup
	serenaHint := ""
	if r.CodeIndexer != nil {
		serenaHint = DetectSerena(r.CodeIndexer, r.Cfg.ProjectRoot)
	}

	// Story 6.2: build knowledge replacements for prompt injection
	knowledgeReplacements, appendSysPrompt, knowledgeErr := buildKnowledgeReplacements(r.Cfg.ProjectRoot, r.Cfg, r.logger())
	if knowledgeErr != nil {
		return fmt.Errorf("runner: startup: %w", knowledgeErr)
	}
	hasLearnings := knowledgeReplacements["__LEARNINGS_CONTENT__"] != ""

	// Story 6.2: budget warning (M6)
	if hasLearnings {
		learningsPathForBudget := filepath.Join(r.Cfg.ProjectRoot, "LEARNINGS.md")
		budgetStatus, budgetErr := BudgetCheck(ctx, learningsPathForBudget, r.Cfg.LearningsBudget)
		if budgetErr == nil {
			log.Info("learnings budget check",
				"lines", fmt.Sprintf("%d/%d", budgetStatus.Lines, budgetStatus.Limit),
				"near_limit", fmt.Sprintf("%v", budgetStatus.NearLimit),
			)
			if budgetStatus.OverBudget {
				ratio := 0
				if budgetStatus.Limit > 0 {
					ratio = budgetStatus.Lines / budgetStatus.Limit
				}
				fmt.Fprintf(os.Stderr, "⚠ LEARNINGS.md: %d/%d lines (%dx budget). Run `ralph distill` to compress.\n",
					budgetStatus.Lines, budgetStatus.Limit, ratio)
				// Auto-distill at run start when over budget — tasks may never complete
				// (stuck loop), so the post-task distill trigger never fires. Emergency
				// distill here ensures LEARNINGS stays usable before the first task.
				// Errors are non-fatal: a ragged LEARNINGS is better than blocking the run.
				if r.DistillFn != nil {
					log.Info("auto-distill triggered at run start (over budget)",
						"lines", fmt.Sprintf("%d/%d", budgetStatus.Lines, budgetStatus.Limit),
					)
					if distillErr := AutoDistill(ctx, r.Cfg, &DistillState{}); distillErr != nil {
						// Story 32-5: ERROR/WARN routing via sentinel detection
						// + explicit caller-side restore for deterministic
						// log ordering through RunLogger timestamps.
						if errors.Is(distillErr, ErrDistillBudgetExhausted) {
							log.Error("auto-distill at run start failed: budget exhausted after retries",
								"error", distillErr.Error(),
								"current_lines", fmt.Sprintf("%d", budgetStatus.Lines),
								"budget_limit", fmt.Sprintf("%d", budgetStatus.Limit),
								"retry_target_pct", fmt.Sprintf("%d", RetryDistillTargetPct),
							)
						} else {
							log.Warn("auto-distill at run start failed, continuing",
								"error", distillErr.Error(),
							)
						}
						if restoreErr := RestoreDistillationBackups(r.Cfg.ProjectRoot); restoreErr != nil {
							log.Warn("distill backup restore failed", "error", restoreErr.Error())
						} else {
							log.Info("distill backups restored")
						}
					} else {
						// Story 32-6: AutoDistill rewrote LEARNINGS.md → previously
						// WARN'd entries no longer exist; reset dedup map so fresh
						// near-duplicates after distill emit WARN again. Type
						// assertion isolates feature to FileKnowledgeWriter — NoOp
						// / mock implementations skip naturally (they don't emit
						// WARN'ы to begin with).
						if fkw, ok := r.Knowledge.(*FileKnowledgeWriter); ok {
							fkw.ResetDedup()
						}
					}
				}
			}
		}
	}

	rc := RunConfig{
		Cfg:        r.Cfg,
		Git:        r.Git,
		TasksFile:  r.TasksFile,
		SerenaHint: serenaHint,
		Knowledge:  r.Knowledge,
		Logger:     r.Logger,
		AgentDir:   r.AgentDir,
	}

	// Story 6.1: snapshot LEARNINGS.md before task execution for post-validation diff
	learningsPath := filepath.Join(r.Cfg.ProjectRoot, "LEARNINGS.md")
	learningsSnapshot := ""
	if snapshotData, snapErr := os.ReadFile(learningsPath); snapErr == nil {
		learningsSnapshot = string(snapshotData)
	}

	// Story 6.5a: load distillation state for budget check + cooldown
	distillStatePath := filepath.Join(r.Cfg.ProjectRoot, ".ralph", "distill-state.json")
	distillState, distillLoadErr := LoadDistillState(distillStatePath)
	if distillLoadErr != nil {
		return fmt.Errorf("runner: startup: %w", distillLoadErr)
	}

	// Clear stale review-findings.md left by a previous run before starting execution.
	// Called once at Execute start — not per-task, so findings written mid-run are preserved.
	if err := ClearFindingsFile(r.Cfg.ProjectRoot); err != nil {
		return err
	}

	// Startup reconciliation: auto-mark tasks that were committed but not marked [x]
	// (e.g. ralph was killed after commit but before review, or review failed due to a bug).
	// Also strips accumulated USER FEEDBACK from reconciled tasks.
	ReconcileOnStartup(ctx, r.Git, r.TasksFile, r.Cfg.ProjectRoot)

	// completedTasks: in-memory counter for gate checkpoint logic (resets each Execute call).
	// Distinct from distillState.MonotonicTaskCounter which persists across runs for cooldown.
	completedTasks := 0
	// consecutiveNoCommit: cross-task counter for stuck detection (Story 7.5).
	// Increments on no-commit AND no worktree change (Story 22.3), resets to 0 on successful commit.
	consecutiveNoCommit := 0
	// prevProgressSnapshot: tracks dirty files for progress detection (Story 22.3).
	// nil on first iteration — any dirty files will be treated as progress.
	var prevProgressSnapshot []string
	// anyReviewExhausted: true when at least one task hit cfg.ReviewSessionFailedRetryLimit
	// or cfg.ReviewMalformedRetryLimit (Story 28.4 split counters per design v2.20).
	// Returned as ErrIncompleteRun so the wave orchestrator marks the epic as
	// "partial" rather than silently accepting it as "done".
	anyReviewExhausted := false
	taskStart := time.Now()
	for i := 0; i < r.Cfg.MaxIterations; i++ {
		content, err := os.ReadFile(r.TasksFile)
		if err != nil {
			return fmt.Errorf("runner: read tasks: %w", err)
		}

		result, scanErr := ScanTasks(string(content))
		if scanErr != nil {
			return scanErr // ScanTasks already wraps with "runner: scan tasks:" prefix
		}
		if !result.HasOpenTasks() {
			return nil // Execute() wrapper logs "run finished" on return
		}

		taskText := result.OpenTasks[0].Text
		taskStart = time.Now()
		budgetWarned := false  // Story 7.7: budget warning logged once per task
		hydraDetected := false // DESIGN-4: hydra escalation flag, reset per task (AC2)
		// Per-task escalation state (Story 22.7). CurrentTaskLineNum captured here for
		// ReplaceTaskByLine (BUG-A fix) — task.LineNum is 1-based from ScanTasks.
		// CurrentTaskEpicID captured for BMAD-format extractEpicID hint (BUG-B fix).
		taskEsc := TaskEscalation{
			CurrentTaskText:    taskText,
			CurrentTaskLineNum: result.OpenTasks[0].LineNum,
			CurrentTaskEpicID:  result.OpenTasks[0].EpicID,
			CurrentTaskDepth:   result.OpenTasks[0].Depth,
			DecomposedFrom:     extractDecomposedFrom(result.OpenTasks[0].Text),
		}

		// AC-6: recover persisted escalation state after crash.
		escStateMap, escLoadErr := LoadEscalationState(r.Cfg.ProjectRoot)
		if escLoadErr != nil {
			log.Warn("escalation state load failed", "error", escLoadErr.Error())
		} else if prev, ok := escStateMap[TaskHash(taskText)]; ok {
			taskEsc.WasRewritten = prev.WasRewritten
			taskEsc.ErrorInjectionRetries = prev.ErrorInjectionRetries
			taskEsc.DiagnosticDone = prev.DiagnosticDone
			taskEsc.DiagnosticContinueCount = prev.DiagnosticContinueCount
			taskEsc.EscalationHistory = prev.EscalationHistory
			taskEsc.EnvFixStashRef = prev.EnvFixStashRef // Story 29-4 (E-1b): restore stash ref so StashPop runs on this iteration.
			log.Info("escalation state recovered",
				"task", taskText,
				"was_rewritten", fmt.Sprintf("%v", prev.WasRewritten),
				"error_injection_retries", fmt.Sprintf("%d", prev.ErrorInjectionRetries),
			)
		}

		// Story 29-4 (E-1b): if a stash was made on a previous iteration before
		// inserting an env-fix-task, pop it now that we are back on the original
		// task. This restores the in-flight changes that were stashed before the
		// fix-task ran. Errors are handled per AC-7:
		//   - ErrStashPopConflict → halt the task (manual resolution required).
		//   - Other errors → log warning and continue (the stash may have been
		//     manually dropped between runs).
		if taskEsc.EnvFixStashRef != "" {
			popErr := r.Git.StashPop(ctx, taskEsc.EnvFixStashRef)
			if errors.Is(popErr, config.ErrStashPopConflict) {
				log.Error("env recovery stash pop conflict — original task halted",
					"ref", taskEsc.EnvFixStashRef,
					"task", taskText,
				)
				taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
					StepName: "ENV_RECOVERY", Action: "stash-pop-halt", Result: "merge conflict",
				})
				r.persistEscalation(TaskHash(taskText), &taskEsc)
				if haltErr := r.handleHalt(ctx, &taskEsc); haltErr != nil {
					return haltErr
				}
				return fmt.Errorf("runner: env-fix stash pop conflict: %w", popErr)
			}
			if popErr != nil {
				log.Warn("env recovery stash pop failed", "ref", taskEsc.EnvFixStashRef, "error", popErr.Error())
			} else {
				log.Info("env recovery worktree restored", "ref", taskEsc.EnvFixStashRef)
			}
			taskEsc.EnvFixStashRef = ""
			r.persistEscalation(TaskHash(taskText), &taskEsc)
		}

		// Pre-flight check: if a [task:<hash>] commit exists and no findings,
		// skip execute phase and go directly to review. Review will mark [x] if clean.
		preFlightSkip := false
		if skip, reason := PreFlightCheck(ctx, r.Git, taskText, r.Cfg.ProjectRoot); skip {
			log.Info("pre-flight: commit exists, skipping execute → review",
				"task", taskText,
				"reason", reason,
			)
			preFlightSkip = true
		}

		// taskBaseSHA: SHA before the first commit of this task.
		// Used by review to diff ALL commits of the task, not just HEAD~1.
		var taskBaseSHA string
		if preFlightSkip {
			// Find parent of first task commit via git log
			lines, logErr := r.Git.LogOneline(ctx, 20)
			if logErr == nil {
				marker := fmt.Sprintf("[task:%s]", TaskHash(taskText))
				for _, line := range lines {
					if strings.Contains(line, marker) {
						parts := strings.SplitN(line, " ", 2)
						if len(parts) > 0 {
							parentCmd := exec.CommandContext(ctx, "git", "rev-parse", parts[0]+"~1")
							parentCmd.Dir = r.Cfg.ProjectRoot
							// Story 32-0: graceful degradation preserved (taskBaseSHA falls
							// back to HeadCommit below); stderr is captured so DEBUG logs
							// can surface the cause if rev-parse fails unexpectedly.
							out, stderr, _, err := RunCommandCapture(ctx, parentCmd)
							if err == nil {
								taskBaseSHA = strings.TrimSpace(string(out))
							} else if r.logger() != nil && len(stderr) > 0 {
								r.logger().Debug("taskBaseSHA rev-parse failed",
									"stderr", string(stderr[:min(len(stderr), DefaultStderrSnippetSize)]))
							}
						}
						break
					}
				}
			}
			if taskBaseSHA == "" {
				taskBaseSHA, _ = r.Git.HeadCommit(ctx)
			}
		}

		if r.Metrics != nil {
			r.Metrics.StartTask(taskText)
		}
		log.Info("task started",
			"attempt", fmt.Sprintf("%d/%d", i+1, r.Cfg.MaxIterations),
			"task", taskText,
		)

		// Story 8.6: capture HEAD before task for per-task diff scope.
		// Only call when per-task sync is active to avoid consuming mock HeadCommit slots.
		var taskHeadBefore string
		if r.Cfg.SerenaSyncEnabled && r.Cfg.SerenaSyncTrigger == "task" &&
			r.SerenaSyncFn != nil && r.CodeIndexer != nil &&
			r.CodeIndexer.Available(r.Cfg.ProjectRoot) {
			taskHeadBefore, _ = r.Git.HeadCommit(ctx)
		}

		// Review cycle loop: per-task counter, resets when clean (AC3, AC4)
		reviewCycles := 0
		// Story 28.4 split counters per design v2.20 (HIGH #6 v2.16-review fix):
		//   - reviewSessionFailedCount tracks type 1 (cell 7: crash without output, no marker no [x]).
		//     Halt path: break (force-skip task), category "review_session_failed".
		//   - malformedRetryCount tracks types 2/3 (cells 3/5: partial verdict — marker XOR [x]).
		//     Halt path: return ErrReviewFormatBroken sentinel, category "review_format_broken".
		// Counters are kept disjoint (HIGH #2 v2.16-review): isPartialVerdict signal routes each
		// failure to exactly one bucket; mixing them would mask the failure class.
		reviewSessionFailedCount := 0
		malformedRetryCount := 0
		formatterCallsForTask := 0          // Story 28.5: per-task formatter session counter (Malformed pipeline, cells 4/8). Bounded by cfg.FormatterCallLimit.
		filterToZeroEscalationsForTask := 0 // Story 28.3: per-task filter-to-zero escalation counter (incremented BEFORE diag.Action switch per CRITICAL #1 v2.26)
		highFillRetriesForTask := 0         // Story 30-3 (R-1): per-task R-1 retry counter, naming v2.25 (camelCase + ForTask suffix). Disjoint from reviewSessionFailedCount (type-1) per AC-18.
		r.envFallbackCallsForTask = 0       // Story 29-5 (E-2c): reset per-task Haiku env-fallback counter (lives on Runner; counter is bound by cfg.EnvFallbackCallLimit).
		var reviewRetryHint string          // Story 30-2 (D-2c): per-task local hint variable. Set on type 1/3 retry; consumed via rc.ReviewRetryHint pass-through before each r.review(...) callsite. Defensive reset after consumption keeps it scoped to one review session.
		prevFindingsText := ""              // Story 9.3: previous cycle findings for incremental review context
		prevFindingsHash := ""              // Story 27.2: P3 hallucination detection — hash of previous cycle findings
		hallucCount := 0                    // Story 27.2: P3 consecutive identical-findings counter
		wasSkipped := false                 // Story 5.5: emergency skip exits without completedTasks++ or gate check
		reviewExhausted := false            // BUG-2: review exhaust continues to next task instead of aborting
		lastKnownSHA := ""                  // Track last HEAD SHA for FinishTask on error paths (MINOR-2)
		var lastDiffStats *DiffStats        // DESIGN-4: last execute diff stats for review model selection
		skipExecutePhase := preFlightSkip   // true when commit already exists → skip execute, go to review
		var rr ReviewResult                 // Story 27.3: declared before loop so P1 in execute phase can update rr.Findings
		for {
			cycleStart := time.Now() // MINOR-7: track full cycle duration

			// Story 9.3: compute progressive params for this cycle (FR72-FR76).
			progParams := ProgressiveParams(reviewCycles+1, r.Cfg.MaxReviewIterations)
			if r.Cfg.ReviewMinSeverity != "" {
				progParams = ApplyMinSeverityFloor(progParams, reviewCycles+1, ParseSeverity(r.Cfg.ReviewMinSeverity))
			}

			if !skipExecutePhase {
				// Read findings file: absent = empty (normal first-execute case)
				findingsContent := ""
				findingsPath := filepath.Join(r.Cfg.ProjectRoot, "review-findings.md")
				findingsData, findingsErr := os.ReadFile(findingsPath)
				if findingsErr != nil && !errors.Is(findingsErr, os.ErrNotExist) {
					return fmt.Errorf("runner: read findings: %w", findingsErr)
				}
				if findingsErr == nil {
					findingsContent = string(findingsData)
				}

				// Re-read LEARNINGS before each task so executor-written
				// entries from earlier tasks are visible to later ones.
				freshKnowledge, freshAppend, freshErr := buildKnowledgeReplacements(r.Cfg.ProjectRoot, r.Cfg, r.logger())
				if freshErr != nil {
					log.Warn("runner: refresh knowledge: using startup cache", "error", freshErr.Error())
					freshKnowledge = knowledgeReplacements
					freshAppend = appendSysPrompt
				}
				freshHasLearnings := freshKnowledge["__LEARNINGS_CONTENT__"] != ""
				// Update appendSysPrompt for this task if fresh read has new critical rules.
				if freshAppend != nil {
					appendSysPrompt = freshAppend
				}

				executeReplacements := map[string]string{
					"__FORMAT_CONTRACT__":  config.SprintTasksFormat(),
					"__FINDINGS_CONTENT__": findingsContent,
					"__SERENA_HINT__":      serenaHint,
					"__TASK_CONTENT__":     taskText,
					"__TASK_HASH__":        TaskHash(taskText),
				}
				for k, v := range freshKnowledge {
					executeReplacements[k] = v
				}

				prompt, err := config.AssemblePrompt(
					executeTemplate,
					buildTemplateData(r.Cfg, serenaHint, len(strings.TrimSpace(findingsContent)) > 0, freshHasLearnings),
					executeReplacements,
				)
				if err != nil {
					return fmt.Errorf("runner: assemble prompt: %w", err)
				}

				// Story 9.3: effort escalation via CLAUDE_CODE_EFFORT_LEVEL env (FR76).
				var execEnv map[string]string
				if progParams.HighEffort {
					execEnv = map[string]string{"CLAUDE_CODE_EFFORT_LEVEL": "high"}
				}

				opts := session.Options{
					Command:                    r.Cfg.ClaudeCommand,
					Dir:                        r.Cfg.ProjectRoot,
					Prompt:                     prompt,
					MaxTurns:                   r.Cfg.MaxTurns,
					Model:                      r.Cfg.ModelExecute,
					OutputJSON:                 true,
					DangerouslySkipPermissions: true,
					AppendSystemPrompt:         appendSysPrompt,
					Env:                        execEnv,
				}
				// Per-review-cycle retry loop: executeAttempts resets each cycle
				executeAttempts := 0
				skipTask := false // Story 5.5: set by emergency gate skip to break out of review cycle loop

				// Capture SHA once before the execute retry loop (cycle start).
				// Used for cross-attempt commit detection: if cycleStartSHA != headAfter,
				// a commit was made during this cycle even if it happened between attempts
				// (e.g. leaked session from a previous run committed after the check).
				// headBefore is initialized to cycleStartSHA so the first attempt reuses
				// the measurement without an extra HeadCommit call.
				cycleStartSHAv, cycleStartErr := r.Git.HeadCommit(ctx)
				if cycleStartErr != nil {
					if r.Metrics != nil {
						r.Metrics.RecordError(CategorizeError(cycleStartErr), cycleStartErr.Error())
					}
					return fmt.Errorf("runner: head commit cycle start: %w", cycleStartErr)
				}
				// Capture taskBaseSHA on first cycle — this is the SHA before any task commits.
				if taskBaseSHA == "" {
					taskBaseSHA = cycleStartSHAv
				}
				cycleStartSHA := cycleStartSHAv
				headBefore := cycleStartSHA // first iteration reuses cycleStart (no extra HeadCommit call)
				isFirstIteration := true    // reset to false immediately in loop body

				for {
					// Re-measure headBefore for every iteration except the very first.
					// isFirstIteration is false-d immediately, so emergency retry does NOT
					// bypass re-measurement on subsequent iterations.
					if !isFirstIteration {
						gitT0 := time.Now()
						var hErr error
						headBefore, hErr = r.Git.HeadCommit(ctx)
						if r.Metrics != nil {
							r.Metrics.RecordLatency(LatencyBreakdown{GitMs: time.Since(gitT0).Milliseconds()})
						}
						if hErr != nil {
							if r.Metrics != nil {
								r.Metrics.RecordError(CategorizeError(hErr), hErr.Error())
							}
							return fmt.Errorf("runner: head commit before: %w", hErr)
						}
					}
					isFirstIteration = false

					log.Info("execute session started",
						"task", taskText,
						"review_cycle", fmt.Sprintf("%d", reviewCycles+1),
						"execute_attempt", fmt.Sprintf("%d", executeAttempts+1),
					)

					// Story 10.6 AC3: compaction counter lifecycle per execute attempt.
					counterPath, counterCleanup := CreateCompactCounter()
					if counterPath != "" {
						if opts.Env == nil {
							opts.Env = make(map[string]string)
						}
						opts.Env["RALPH_COMPACT_COUNTER"] = counterPath
					}

					// Story 23.1: consume one-shot injection from handleStuck.
					if r.nextAppendSysPrompt != "" {
						merged := r.nextAppendSysPrompt
						if opts.AppendSystemPrompt != nil {
							merged = *opts.AppendSystemPrompt + "\n\n" + r.nextAppendSysPrompt
						}
						opts.AppendSystemPrompt = &merged
						r.nextAppendSysPrompt = "" // consumed: one-shot
					}

					start := time.Now()
					raw, execErr := session.Execute(ctx, opts)
					elapsed := time.Since(start)

					// Read compactions before cleanup.
					execCompactions := CountCompactions(counterPath)
					counterCleanup()
					if r.Logger != nil {
						r.Logger.SaveSession("execute", raw, raw.ExitCode, elapsed, execCompactions, 0.0)
					}
					if r.Metrics != nil {
						r.Metrics.RecordLatency(LatencyBreakdown{SessionMs: elapsed.Milliseconds()})
					}

					needsRetry := false
					stuckThisIteration := false // Story 23.1: tracks stuck for skip-resume (Story 22.4)
					var sessionID string
					sessionNumTurns := -1 // -1 = unknown (not parsed); 0+ = actual turns

					if execErr != nil {
						if r.Metrics != nil {
							r.Metrics.RecordError(CategorizeError(execErr), execErr.Error())
						}
						// Distinguish retryable (exit error) from fatal (binary not found, ctx cancel)
						var exitErr *exec.ExitError
						if errors.As(execErr, &exitErr) {
							log.Info("execute session finished",
								"duration", fmt.Sprintf("%ds", int(elapsed.Seconds())),
								"exit", fmt.Sprintf("%d", exitErr.ExitCode()),
							)
							needsRetry = true // AC6: non-zero exit triggers retry
							// Try to parse for sessionID and metrics despite error
							if sr, parseErr := session.ParseResult(raw, elapsed); parseErr == nil {
								sessionID = sr.SessionID
								if sr.Metrics != nil {
									sessionNumTurns = sr.Metrics.NumTurns
								}
								execFillPct := EstimateMaxContextFill(sr.Metrics, DefaultContextWindow, r.Cfg.ModelExecute)
								logContextFill(log, sr.Metrics, execFillPct, "execute", r.Cfg.ModelExecute)
								LogContextWarnings(log, execFillPct, execCompactions, r.Cfg.MaxTurns, r.Cfg.ContextWarnPct, r.Cfg.ContextCriticalPct)
								if r.Metrics != nil {
									resolved := r.Metrics.RecordSession(sr.Metrics, sr.Model, "execute", elapsed.Milliseconds(), execCompactions, execFillPct)
									if resolved != sr.Model {
										log.Warn("unknown model pricing", "model", sr.Model, "fallback", resolved)
									}
								}
							}
							// Story 7.7: budget check after execute session (error path)
							if budgetErr := r.checkBudget(ctx, taskText, &budgetWarned); budgetErr != nil {
								if errors.Is(budgetErr, errBudgetSkip) {
									skipTask = true
									wasSkipped = true
									break
								}
								return budgetErr
							}
							// DESIGN-4: per-task budget check after execute session (error path)
							if budgetErr := r.checkTaskBudget(ctx, taskText); budgetErr != nil {
								if errors.Is(budgetErr, errBudgetSkip) {
									skipTask = true
									wasSkipped = true
									break
								}
								return budgetErr
							}
						} else {
							return fmt.Errorf("runner: execute: %w", execErr)
						}
					} else {
						log.Info("execute session finished",
							"duration", fmt.Sprintf("%ds", int(elapsed.Seconds())),
							"exit", "0",
						)

						sr, parseErr := session.ParseResult(raw, elapsed)
						if parseErr != nil {
							return fmt.Errorf("runner: parse result: %w", parseErr)
						}
						sessionID = sr.SessionID
						if sr.Metrics != nil {
							sessionNumTurns = sr.Metrics.NumTurns
						}

						// BLOCKER detection (M-3 fast path): check before commit/stuck handling.
						// When Claude outputs [BLOCKER: reason], skip Steps 1-2 and escalate directly.
						if taskEsc.BlockerReason == "" { // idempotent: only trigger once per task
							if reason := ParseBlocker(string(raw.Stdout)); reason != "" {
								taskEsc.BlockerReason = reason
								log.Warn("BLOCKER detected", "task", taskText, "reason", reason)
								taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
									StepName: "BLOCKER", Action: "epic regen", Result: "blocker: " + reason,
								})
								action, blockerErr := r.handleEpicRegen(ctx, &taskEsc)
								if blockerErr != nil {
									return fmt.Errorf("runner: blocker escalation: %w", blockerErr)
								}
								r.persistEscalation(TaskHash(taskText), &taskEsc)
								if action == escalationHalt {
									if haltErr := r.handleHalt(ctx, &taskEsc); haltErr != nil {
										return haltErr
									}
								}
								if r.Metrics != nil {
									r.Metrics.RecordRetry("blocker")
								}
								needsRetry = true
							}
						}

						// Story 27.3: P1 — parse [FINDINGS_INVALID] markers from executor stdout.
						invalidIDs := parseInvalidFindingIDs(string(raw.Stdout))
						if len(invalidIDs) > 0 {
							findingsPath := filepath.Join(r.Cfg.ProjectRoot, "review-findings.md")
							remaining, rmErr := RemoveFindings(findingsPath, invalidIDs)
							if rmErr != nil {
								log.Warn("failed to remove invalid findings", "error", rmErr.Error())
							} else {
								for _, id := range invalidIDs {
									log.Info("finding filtered by executor",
										"event", "finding_filtered",
										"id", fmt.Sprintf("%d", id),
									)
								}
								rr.Findings = remaining
								if len(remaining) == 0 {
									log.Info("all findings filtered — task accepted as done",
										"event", "findings_all_filtered",
										"task", taskText,
										"method", "p1",
									)
								}
							}
						}

						execFillPct := EstimateMaxContextFill(sr.Metrics, DefaultContextWindow, r.Cfg.ModelExecute)
						logContextFill(log, sr.Metrics, execFillPct, "execute", r.Cfg.ModelExecute)
						LogContextWarnings(log, execFillPct, execCompactions, r.Cfg.MaxTurns, r.Cfg.ContextWarnPct, r.Cfg.ContextCriticalPct)
						if r.Metrics != nil {
							resolved := r.Metrics.RecordSession(sr.Metrics, sr.Model, "execute", elapsed.Milliseconds(), execCompactions, execFillPct)
							if resolved != sr.Model {
								log.Warn("unknown model pricing", "model", sr.Model, "fallback", resolved)
							}
							if sr.Metrics != nil {
								log.Info("session cost",
									"session", fmt.Sprintf("$%.3f", sr.Metrics.CostUSD),
									"task", fmt.Sprintf("$%.2f", r.Metrics.CurrentTaskCost()),
									"total", fmt.Sprintf("$%.2f", r.Metrics.CumulativeCost()),
								)
							}
						}
						// Story 7.7: budget check after execute session (success path)
						if budgetErr := r.checkBudget(ctx, taskText, &budgetWarned); budgetErr != nil {
							if errors.Is(budgetErr, errBudgetSkip) {
								skipTask = true
								wasSkipped = true
								break
							}
							return budgetErr
						}
						// DESIGN-4: per-task budget check after execute session (success path)
						if budgetErr := r.checkTaskBudget(ctx, taskText); budgetErr != nil {
							if errors.Is(budgetErr, errBudgetSkip) {
								skipTask = true
								wasSkipped = true
								break
							}
							return budgetErr
						}

						// Retry HEAD check to handle delayed commits on Windows/NTFS
						// where git commit subprocess may complete after session exit (Bug 2).
						// HeadCheckRetries==0 (default in tests) -> 1 attempt (no retry, old behavior).
						// NewRunner sets HeadCheckRetries=headCheckRetries for production retries.
						attempts := r.HeadCheckRetries
						if attempts <= 0 {
							attempts = 1
						}
						headAfter := headBefore
						for attempt := 0; attempt < attempts; attempt++ {
							if attempt > 0 {
								time.Sleep(headCheckDelay) // direct: not tracked by SleepFn (backoff)
							}
							gitT1 := time.Now()
							h, hErr := r.Git.HeadCommit(ctx)
							if r.Metrics != nil {
								r.Metrics.RecordLatency(LatencyBreakdown{GitMs: time.Since(gitT1).Milliseconds()})
							}
							if hErr != nil {
								if r.Metrics != nil {
									r.Metrics.RecordError(CategorizeError(hErr), hErr.Error())
								}
								return fmt.Errorf("runner: head commit after: %w", hErr)
							}
							headAfter = h
							if headAfter != headBefore {
								break
							}
						}
						lastKnownSHA = headAfter

						if headAfter == cycleStartSHA {
							// Story 22.3: check worktree changes before declaring stuck.
							currentFiles, pfErr := progressFiles(ctx, r.Cfg.ProjectRoot)
							if pfErr != nil {
								log.Warn("progress files check failed", "error", pfErr.Error())
							}
							worktreeChanged := pfErr == nil && filesChanged(prevProgressSnapshot, currentFiles)
							if pfErr == nil {
								prevProgressSnapshot = currentFiles
							}

							// Story 29-1 / E-1a: env recovery is checked unconditionally on
							// exit=0+no-commit, before worktreeChanged decision. Previously
							// gated by !worktreeChanged, blocking env-fix when Claude touched
							// files between cycles.
							envHandled := r.checkEnvRecovery(ctx, raw, sessionID, &taskEsc, taskText, log)

							if envHandled {
								log.Info("commit check",
									"before", cycleStartSHA,
									"after", headAfter,
									"changed", "false",
									"reason", "env recovery triggered",
								)
							} else if worktreeChanged {
								log.Info("commit check",
									"before", cycleStartSHA,
									"after", headAfter,
									"changed", "false",
									"reason", "progress detected via worktree changes",
								)
							} else {
								log.Info("commit check",
									"before", cycleStartSHA,
									"after", headAfter,
									"changed", "false",
									"reason", "no progress detected",
								)

								// If the task-hash commit already exists and executor made no new
								// changes, the reviewer is re-finding already-fixed issues
								// (hallucination loop). Accept the task as done to break the cycle.
								if taskHashCommitted(ctx, r.Git, taskText) {
									log.Warn("no_commit but task already committed — accepting as done",
										"task", taskText,
									)
									_ = ClearFindingsFile(r.Cfg.ProjectRoot)
									taskDescFB := taskDescription(taskText)
									if skipErr := SkipTask(r.TasksFile, taskDescFB); skipErr != nil {
										log.Warn("mark done warning", "err", skipErr.Error())
									}
									skipTask = true
									// wasSkipped stays false: task is genuinely done, normal completion applies.
									break
								}
								consecutiveNoCommit++
								if r.Cfg.StuckThreshold > 0 && consecutiveNoCommit >= r.Cfg.StuckThreshold {
									stuckThisIteration = true
									log.Warn("stuck detected", "task", taskText, "no_commit_count", fmt.Sprintf("%d", consecutiveNoCommit))
									// Story 23.1: delegate to handleStuck for escalation ladder.
									taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
										StepName: "STUCK", Action: fmt.Sprintf("error injection x%d", consecutiveNoCommit), Result: "no progress",
									})
									action, stuckErr := r.handleStuck(ctx, &taskEsc)
									if stuckErr != nil {
										return fmt.Errorf("runner: handle stuck: %w", stuckErr)
									}
									r.persistEscalation(TaskHash(taskText), &taskEsc)
									if action == escalationHalt {
										if haltErr := r.handleHalt(ctx, &taskEsc); haltErr != nil {
											return haltErr
										}
									}
									consecutiveNoCommit = 0 // AC-2: reset after handleStuck
									prevFindingsHash = ""   // Story 27.2: reset P3 state
									hallucCount = 0
									if r.Metrics != nil {
										r.Metrics.RecordRetry("stuck")
									}
								}
							}
							needsRetry = true // AC1: no commit
						} else {
							consecutiveNoCommit = 0
							prevProgressSnapshot = nil // reset: post-commit state differs from pre-commit
							// Deterministic: ensure [task:<hash>] marker in commit message.
							// Executor may forget the marker; amend guarantees ReconcileOnStartup works.
							if markerErr := r.Git.EnsureTaskMarker(ctx, TaskHash(taskText)); markerErr != nil {
								log.Warn("ensure task marker failed", "error", markerErr.Error())
							}
							log.Info("commit check",
								"before", cycleStartSHA,
								"after", headAfter,
								"changed", "true",
							)
							// Story 7.2: collect git diff stats after commit detection (NFR24 best-effort)
							diffStats, diffErr := r.Git.DiffStats(ctx, cycleStartSHA, headAfter)
							if diffErr != nil {
								log.Warn("diff stats failed", "error", diffErr.Error())
							} else if diffStats != nil {
								// Story 32-10 (L-3): empty commits log at WARN with reason.
								if diffStats.FilesChanged == 0 && diffStats.Insertions == 0 && diffStats.Deletions == 0 {
									log.Warn("commit stats",
										"files", fmt.Sprintf("%d", diffStats.FilesChanged),
										"insertions", fmt.Sprintf("%d", diffStats.Insertions),
										"deletions", fmt.Sprintf("%d", diffStats.Deletions),
										"reason", "empty commit detected",
									)
								} else {
									log.Info("commit stats",
										"files", fmt.Sprintf("%d", diffStats.FilesChanged),
										"insertions", fmt.Sprintf("%d", diffStats.Insertions),
										"deletions", fmt.Sprintf("%d", diffStats.Deletions),
										"packages", strings.Join(diffStats.Packages, ","),
									)
								}
								lastDiffStats = diffStats // DESIGN-4: save for review model selection
								if r.Metrics != nil {
									r.Metrics.RecordGitDiff(*diffStats)
								}
								// Story 7.8: similarity detection using Packages from DiffStats
								if r.Similarity != nil {
									r.Similarity.Push(diffStats.Packages)
									simLevel, simScore := r.Similarity.Check()
									switch simLevel {
									case "hard":
										log.Error("similarity loop detected",
											"score", fmt.Sprintf("%.2f", simScore),
											"threshold", fmt.Sprintf("%.2f", r.Cfg.SimilarityHard),
										)
										if r.Cfg.GatesEnabled && r.EmergencyGatePromptFn != nil {
											emergencyText := fmt.Sprintf("%s\nSimilarity loop detected (score: %.2f). Diffs are repeating.",
												taskText, simScore)
											decision, gateErr := r.EmergencyGatePromptFn(ctx, emergencyText)
											if gateErr != nil {
												return fmt.Errorf("runner: similarity gate: %w", gateErr)
											}
											if decision.Action == config.ActionQuit {
												return fmt.Errorf("runner: similarity gate: %w", decision)
											}
										}
									case "warn":
										log.Warn("similarity warning",
											"score", fmt.Sprintf("%.2f", simScore),
											"threshold", fmt.Sprintf("%.2f", r.Cfg.SimilarityWarn),
										)
										if feedbackErr := InjectFeedback(r.TasksFile, taskText, "Recent changes are very similar. Try a fundamentally different approach."); feedbackErr != nil {
											log.Warn("similarity feedback injection failed", "error", feedbackErr.Error())
										}
									}
								}
							}
							// Story 22.5: run verify command after commit (independent of diff stats)
							verifyOutput, verifyErr := RunVerifyCommand(ctx, r.Cfg, r.logger())
							if verifyErr != nil {
								log.Warn("verify command failed", "error", verifyErr.Error())
							} else {
								r.lastVerifyOutput = verifyOutput
								if len(verifyOutput) > 0 {
									log.Info("verify_command output available", "length", fmt.Sprintf("%d", len(verifyOutput)))
								}
							}
						}
					}

					if needsRetry {
						// Story 22.4 AC-3: crash detection — low-effort sessions don't count as attempts.
						lowEffort := sessionNumTurns > 0 && r.Cfg.MinProgressTurns > 0 &&
							sessionNumTurns < r.Cfg.MinProgressTurns
						if lowEffort {
							log.Info("low-effort session, not counting as attempt",
								"turns_used", fmt.Sprintf("%d", sessionNumTurns),
								"min_progress_turns", fmt.Sprintf("%d", r.Cfg.MinProgressTurns),
							)
						} else {
							executeAttempts++ // AC2: increment counter
						}
						if executeAttempts >= r.Cfg.MaxIterations {
							// Story 24.3: EXHAUSTED trigger (Point B) — diagnostic before gate/error.
							// Check if dirty files exist (task made progress but couldn't commit).
							// Note: prevProgressSnapshot is already updated by stuck detection above,
							// so filesChanged would always be false here. We check len > 0 instead.
							currentFiles, pfErr := progressFiles(ctx, r.Cfg.ProjectRoot)
							hasDirtyFiles := pfErr == nil && len(currentFiles) > 0
							if hasDirtyFiles && !taskEsc.DiagnosticDone {
								exhaustAction, escErr := r.handleExhausted(ctx, &taskEsc)
								if escErr != nil {
									return fmt.Errorf("runner: handle exhausted: %w", escErr)
								}
								// Story 31-1 (Epic 31): DiagnosticDone is now managed by applyRecoveryReset
								// (which clears the flag on rewrite/epic_regen). For escalationRetry the
								// flag remains in its prior state (no recovery action took place);
								// for rewrite/epic_regen the helper resets it to false so the next
								// exhaustion re-triggers diagnostic within the MaxRecoveryAttempts budget.
								// Old code (pre-31-1) set DiagnosticDone=true here to make the diagnostic
								// fire only once per task — that line is removed; convergence is now bounded
								// by RecoveryAttempts >= MaxRecoveryAttempts in handleExhausted (AC-8).
								r.persistEscalation(TaskHash(taskText), &taskEsc)
								if r.Metrics != nil {
									r.Metrics.RecordRetry("exhausted")
								}
								switch exhaustAction {
								case escalationRetry:
									executeAttempts = 0
									continue // restart execute retry loop
								case escalationRewrite:
									executeAttempts = 0
									consecutiveNoCommit = 0
									prevFindingsHash = ""
									hallucCount = 0 // Story 27.2: reset P3 state
									// Story 31-1 (Epic 31): record recovery action under economic budget.
									// reason is "" here because handleExhausted does not return it; the
									// reason will be plumbed in Story 31-3 when runDiagnosticAndRoute is
									// extracted. Until then LastDiagnosticReason stays empty in state.json.
									r.applyRecoveryReset(&taskEsc, taskText, "rewrite", "")
									continue
								case escalationEpicRegen:
									// Epic regen overwrites sprint-tasks.md — reset counters for new tasks.
									executeAttempts = 0
									consecutiveNoCommit = 0
									prevFindingsHash = ""
									hallucCount = 0 // Story 27.2: reset P3 state
									r.applyRecoveryReset(&taskEsc, taskText, "epic_regen", "")
									continue
								case escalationHalt:
									if haltErr := r.handleHalt(ctx, &taskEsc); haltErr != nil {
										return haltErr
									}
									// handleHalt returned nil = retry (gate retry)
									executeAttempts = 0
									continue
								case escalationSkipFindings:
									// D.4 AC-D4.3: smoke test disagreed with reviewer — accept the task as clean.
									// acceptAsClean handles ClearFindings+commitOrphaned+SkipTask + symmetric
									// EscalationHistory append (shared with the SPINNING case ~line 2302).
									// The skipTask guard just below breaks the execute retry loop, after which
									// the review-cycle loop also breaks on skipTask (~line 1892) and the outer
									// task loop re-reads sprint-tasks.md with the task marked `- [x]`.
									r.acceptAsClean(ctx, taskText, "EXHAUSTED", &taskEsc, log)
									skipTask = true
									wasSkipped = true
									// fallthrough to the skipTask guard below
								}
								// D.4 AC-D4.3: escalationSkipFindings set skipTask — exit execute retry loop now,
								// bypassing the "execute attempts exhausted" error-log/emergency-gate path below.
								if skipTask {
									break
								}
							}

							log.Error("execute attempts exhausted",
								"task", taskText,
								"attempts", fmt.Sprintf("%d", executeAttempts),
							)
							if r.Cfg.GatesEnabled && r.EmergencyGatePromptFn != nil {
								emergencyText := fmt.Sprintf("execute attempts exhausted (%d/%d) for %q",
									executeAttempts, r.Cfg.MaxIterations, result.OpenTasks[0].Text)
								if r.Metrics != nil {
									emergencyText += fmt.Sprintf("\nCost so far: $%.2f", r.Metrics.CumulativeCost())
								}
								gateT0 := time.Now()
								decision, gateErr := r.EmergencyGatePromptFn(ctx, emergencyText)
								gateElapsed := time.Since(gateT0)
								if r.Metrics != nil {
									r.Metrics.RecordLatency(LatencyBreakdown{GateMs: gateElapsed.Milliseconds()})
								}
								if gateErr != nil {
									if r.Metrics != nil {
										r.Metrics.RecordError(CategorizeError(gateErr), gateErr.Error())
									}
									return fmt.Errorf("runner: emergency gate: %w", gateErr)
								}
								r.recordGateDecision(decision.Action, gateElapsed.Milliseconds(), taskText)
								if decision.Action == config.ActionQuit {
									return fmt.Errorf("runner: emergency gate: %w", decision)
								}
								if decision.Action == config.ActionSkip {
									taskDesc := taskDescription(result.OpenTasks[0].Text)
									commitOrphanedFixes(ctx, r.Git, TaskHash(result.OpenTasks[0].Text), log)
									if err := SkipTask(r.TasksFile, taskDesc); err != nil {
										return err // SkipTask wraps with "runner: skip task:" prefix
									}
									skipTask = true
									wasSkipped = true
									break // exit execute retry loop
								}
								if decision.Action == config.ActionRetry {
									executeAttempts = 0
									if decision.Feedback != "" {
										taskDesc := taskDescription(result.OpenTasks[0].Text)
										if err := InjectFeedback(r.TasksFile, taskDesc, decision.Feedback); err != nil {
											return err // InjectFeedback wraps with "runner: inject feedback:" prefix
										}
									}
									continue // restart execute retry loop — skip resume/backoff
								}
							} else {
								return fmt.Errorf("runner: execute attempts exhausted (%d/%d) for %q (check logs for details): %w",
									executeAttempts, r.Cfg.MaxIterations, result.OpenTasks[0].Text, config.ErrMaxRetries)
							}
						}
						// Exponential backoff (NFR12): 1s, 2s, 4s...
						backoff := time.Duration(1<<uint(executeAttempts-1)) * time.Second

						var retryReason string
						if execErr != nil {
							retryReason = "exit_error"
						} else {
							retryReason = "no_commit"
						}
						log.Info("retry scheduled",
							"attempt", fmt.Sprintf("%d/%d", executeAttempts+1, r.Cfg.MaxIterations),
							"backoff", fmt.Sprintf("%ds", int(backoff.Seconds())),
							"reason", retryReason,
						)

						// Story 22.4 AC-1: skip resume extraction when stuck (no progress).
						// Uses stuckThisIteration flag because consecutiveNoCommit resets to 0 after handleStuck (Story 23.1).
						if stuckThisIteration {
							log.Info("skipping resume: task stuck, no progress")
						} else {
							if reErr := r.ResumeExtractFn(ctx, rc, sessionID); reErr != nil {
								return fmt.Errorf("runner: retry: resume extract: %w", reErr)
							}
						}
						if ctx.Err() != nil {
							return fmt.Errorf("runner: retry: %w", ctx.Err())
						}
						r.SleepFn(backoff)
						continue
					}

					// Success: commit detected — exit retry loop
					break
				}

				// Story 5.5: emergency skip at execute exhaustion exits review cycle loop too
				if skipTask {
					break
				}
			} // end if !skipExecutePhase
			skipExecutePhase = false // reset before review: next iteration re-evaluates based on review outcome

			// Story 26.5: skip review for [skip-review] tasks (env-fix tasks).
			if HasSkipReview(taskText) {
				log.Info("review skipped", "reason", "skip-review marker", "task", taskText)
				_ = ClearFindingsFile(r.Cfg.ProjectRoot)
				break
			}

			// DESIGN-4: pass diff stats, gate flag, and hydra state to ReviewFn via RunConfig for model routing
			// selectReviewModel is called once inside RealReview; we log the inputs here.
			rc.LastDiffStats = lastDiffStats
			rc.IsGate = result.OpenTasks[0].HasGate
			rc.HydraDetected = hydraDetected
			rc.TaskBaseSHA = taskBaseSHA
			// Story 9.3: progressive review fields (FR72-FR76)
			rc.Cycle = reviewCycles + 1
			rc.MinSeverity = progParams.MinSeverity
			rc.MaxFindings = progParams.MaxFindings
			rc.IncrementalDiff = progParams.IncrementalDiff
			rc.HighEffort = progParams.HighEffort
			rc.PrevFindings = prevFindingsText

			// Story 10.6 AC5: compaction counter for review session.
			reviewCounterPath, reviewCounterCleanup := CreateCompactCounter()
			reviewEnv := map[string]string{}
			if reviewCounterPath != "" {
				reviewEnv["RALPH_COMPACT_COUNTER"] = reviewCounterPath
			}
			rc.Env = reviewEnv

			// Story 30-2 (D-2c) — Option A: pass-through retry hint to RealReview.
			// Local variable `reviewRetryHint` was set on type 1/3 retry below;
			// rc.ReviewRetryHint is consumed inside RealReview merge logic.
			// Reset local var here so subsequent iterations don't re-inject the same hint.
			rc.ReviewRetryHint = reviewRetryHint
			reviewRetryHint = ""

			log.Info("review session started", "task", taskText, "isGate", fmt.Sprintf("%v", rc.IsGate), "hydra", fmt.Sprintf("%v", hydraDetected))
			reviewStart := time.Now()
			var reviewErr error
			rr, reviewErr = r.ReviewFn(ctx, rc)
			reviewElapsed := time.Since(reviewStart)

			// Read compactions before cleanup.
			reviewCompactions := CountCompactions(reviewCounterPath)
			reviewCounterCleanup()
			if r.Metrics != nil {
				r.Metrics.RecordLatency(LatencyBreakdown{ReviewMs: reviewElapsed.Milliseconds()})
			}
			if reviewErr != nil {
				if r.Metrics != nil {
					r.Metrics.RecordError(CategorizeError(reviewErr), reviewErr.Error())
				}
				return fmt.Errorf("runner: review: %w", reviewErr)
			}

			// Story 27.3 AC-4: Number findings for P1 executor markers (AD-4).
			findingsPath := filepath.Join(r.Cfg.ProjectRoot, "review-findings.md")
			if numErr := NumberFindings(findingsPath); numErr != nil {
				log.Warn("failed to number findings", "error", numErr.Error())
			}

			// AC5: record review session cost (tokens + model from RealReview)
			reviewFillPct := EstimateMaxContextFill(rr.SessionMetrics, DefaultContextWindow, r.Cfg.ModelReview)
			logContextFill(log, rr.SessionMetrics, reviewFillPct, "review", r.Cfg.ModelReview)
			LogContextWarnings(log, reviewFillPct, reviewCompactions, r.Cfg.MaxTurns, r.Cfg.ContextWarnPct, r.Cfg.ContextCriticalPct)
			if r.Metrics != nil && rr.SessionMetrics != nil {
				resolved := r.Metrics.RecordSession(rr.SessionMetrics, rr.Model, "review", reviewElapsed.Milliseconds(), reviewCompactions, reviewFillPct)
				if resolved != rr.Model {
					log.Warn("unknown model pricing", "model", rr.Model, "fallback", resolved)
				}
				if rr.SessionMetrics != nil {
					log.Info("session cost",
						"session", fmt.Sprintf("$%.3f", rr.SessionMetrics.CostUSD),
						"task", fmt.Sprintf("$%.2f", r.Metrics.CurrentTaskCost()),
						"total", fmt.Sprintf("$%.2f", r.Metrics.CumulativeCost()),
					)
				}
			}
			// Story 7.7: budget check after review session
			if budgetErr := r.checkBudget(ctx, taskText, &budgetWarned); budgetErr != nil {
				if errors.Is(budgetErr, errBudgetSkip) {
					wasSkipped = true
					break
				}
				return budgetErr
			}
			// DESIGN-4: per-task budget check after review session
			if budgetErr := r.checkTaskBudget(ctx, taskText); budgetErr != nil {
				if errors.Is(budgetErr, errBudgetSkip) {
					wasSkipped = true
					break
				}
				return budgetErr
			}
			// Story 27.2: P3 hallucination detection (AD-2, AD-3).
			// When identical findings are returned across 3 consecutive cycles for a committed task,
			// treat the task as clean - the reviewer is hallucinating the same issues.
			// NOTE: rr.Findings here is unfiltered (FilterBySeverity runs later at ~line 1990);
			// prevFindingsHash is updated with filtered findings at end of cycle. This asymmetry
			// is deliberate: detect repeated reviewer responses before progressive filtering
			// changes the visible set.
			if len(rr.Findings) > 0 {
				currentHash := hallucinationHash(rr.Findings)
				if currentHash == prevFindingsHash && prevFindingsHash != "" &&
					taskHashCommitted(ctx, r.Git, taskText) {
					hallucCount++
					if hallucCount >= 2 {
						log.Warn("hallucination detected: findings unchanged",
							"event", "hallucination_detected",
							"task", taskText,
							"method", "p3",
							"findings_count", fmt.Sprintf("%d", len(rr.Findings)),
							"hash", currentHash,
							"hallucinationCount", fmt.Sprintf("%d", hallucCount),
						)
						rr.Findings = nil // trigger existing clean-state exit (lines ~1964-1975)
					}
				} else {
					hallucCount = 0
				}
			}

			if rr.Clean {
				if r.Metrics != nil {
					r.Metrics.RecordFindingsCycle(0)
					r.Metrics.RecordCycleDuration(time.Since(cycleStart).Milliseconds())
				}
				log.Info("review session finished",
					"duration", fmt.Sprintf("%ds", int(reviewElapsed.Seconds())),
					"clean", "true",
				)
				_ = ClearFindingsFile(r.Cfg.ProjectRoot) // defensive: ensure file is gone even if review session didn't clear it
				// Best-effort: commit orphaned fixes left by executor that ran out of turns.
				if dirty, dErr := r.Git.DirtyFiles(ctx); dErr == nil && len(dirty) > 0 {
					log.Info("clean review with dirty files, auto-committing",
						"files", fmt.Sprintf("%d", len(dirty)),
					)
					_ = r.Git.AutoCommit(ctx, TaskHash(taskText))
				}
				break // AC4: clean review exits review cycle loop
			}

			// Story 30-3 (R-1): defense-in-depth — Clean→Failed conversion due to
			// fill_pct overflow. Retry on a fresh session up to HighFillPctRetryLimit
			// times (per task), then escalate via filter-to-zero diagnostic router
			// (Story 28.3 obvyazka) with EscalationStep StepName="HIGH_FILL_PCT".
			// Counter is disjoint from reviewSessionFailedCount (type-1) per AC-18.
			if rr.HighFillPctBlocked {
				_ = ClearFindingsFile(r.Cfg.ProjectRoot) // symmetric with type-1/type-3 cleanup
				if highFillRetriesForTask < r.Cfg.HighFillPctRetryLimit {
					highFillRetriesForTask++
					if r.Metrics != nil {
						r.Metrics.RecordHighFillPctReview(true) // retryTriggered=true
					}
					log.Warn("R-1 retry — review on fresh session due to high fill_pct",
						"attempt", fmt.Sprintf("%d/%d", highFillRetriesForTask, r.Cfg.HighFillPctRetryLimit),
						"task", taskText,
					)
					// Fresh session = default behavior post Story 28.1 (no review-resume).
					skipExecutePhase = true
					continue // back to review cycle loop
				}
				// Limit reached — escalate via filter-to-zero diagnostic router.
				if r.Metrics != nil {
					r.Metrics.RecordHighFillPctReview(false) // retryTriggered=false (escalation)
				}
				log.Error("R-1 retry limit reached — escalating",
					"attempts", fmt.Sprintf("%d", highFillRetriesForTask),
					"task", taskText,
				)
				ftzAction, ftzDiag, ftzErr := r.handleFilterToZero(ctx, &taskEsc)
				if ftzErr != nil {
					return fmt.Errorf("runner: r-1 escalation: %w", ftzErr)
				}
				r.persistEscalation(TaskHash(taskText), &taskEsc)

				verdict := ""
				reason := ""
				if ftzDiag != nil {
					verdict = ftzDiag.Action
					reason = ftzDiag.Reason
				}
				taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
					StepName: "HIGH_FILL_PCT",
					Action:   verdict,
					Result:   reason,
				})

				switch ftzAction {
				case escalationRetry:
					_ = ClearFindingsFile(r.Cfg.ProjectRoot)
					log.Info("R-1 escalation: continue, retrying review cycle",
						"task", taskText,
					)
					continue
				case escalationRewrite:
					reviewCycles = 0
					consecutiveNoCommit = 0
					prevFindingsHash = ""
					hallucCount = 0
					// Story 31-1 (Epic 31): record recovery action under economic budget.
					// `reason` is the local variable populated from ftzDiag.Reason above.
					r.applyRecoveryReset(&taskEsc, taskText, "rewrite", reason)
					continue
				case escalationEpicRegen:
					reviewCycles = 0
					consecutiveNoCommit = 0
					prevFindingsHash = ""
					hallucCount = 0
					r.applyRecoveryReset(&taskEsc, taskText, "epic_regen", reason)
					continue
				case escalationSkipFindings:
					r.acceptAsClean(ctx, taskText, "HIGH_FILL_PCT", &taskEsc, log)
					break
				case escalationHalt:
					if r.Metrics != nil {
						r.Metrics.RecordHighFillPctEscalationHalt()
						r.Metrics.RecordError("high_fill_pct_limit_reached",
							fmt.Sprintf("R-1 escalation halted on verdict %q for %q", verdict, taskText))
						r.Metrics.FinishTask("error", lastKnownSHA)
					}
					reviewExhausted = true
					anyReviewExhausted = true
					return fmt.Errorf("runner: r-1 escalation halted on verdict %q for %q: %w", verdict, taskText, config.ErrFilterToZeroLimitReached)
				}
			}

			// Story 28.4: Failed-branch routing per design v2.20.
			// `Failed` (per Story 28.1 formula `!Clean && !findingsNonEmpty`) covers cells 3, 5, 7.
			// isPartialVerdict separates partial-verdict cells 3/5 (marker XOR [x] — model produced
			// HALF of the contract) from cell 7 (no marker, no [x] — session crashed without output).
			// ClearFindingsFile is invoked symmetrically for ALL three types per v2.8 + v2.11 — ensures
			// no stale content leaks across retries.
			if rr.Failed {
				isPartialVerdict := rr.HasCleanMarker || rr.TaskMarkedDone

				_ = ClearFindingsFile(r.Cfg.ProjectRoot) // v2.8 + v2.11: clear before every retry, all types.

				if isPartialVerdict {
					// === Type 3 (cells 3 or 5): partial verdict — model produced half the contract. ===
					malformedRetryCount++
					if r.Metrics != nil {
						r.Metrics.RecordReviewMalformedRetry()
					}
					log.Warn("review verdict partial",
						"task", taskText,
						"marker", fmt.Sprintf("%v", rr.HasCleanMarker),
						"task_done", fmt.Sprintf("%v", rr.TaskMarkedDone),
						"malformed_count", fmt.Sprintf("%d/%d", malformedRetryCount, r.Cfg.ReviewMalformedRetryLimit),
					)
					if malformedRetryCount >= r.Cfg.ReviewMalformedRetryLimit {
						log.Error("review format broken: malformed retry limit reached",
							"task", taskText,
							"limit", fmt.Sprintf("%d", r.Cfg.ReviewMalformedRetryLimit),
						)
						if r.Metrics != nil {
							r.Metrics.RecordError("review_format_broken",
								fmt.Sprintf("malformed retry limit %d reached for %q",
									r.Cfg.ReviewMalformedRetryLimit, taskText))
							r.Metrics.FinishTask("error", lastKnownSHA)
						}
						reviewExhausted = true
						anyReviewExhausted = true
						return fmt.Errorf("runner: execute: %w", config.ErrReviewFormatBroken)
					}
					// Story 30-2 (D-2c) — Option A: type 3 hint setup. Hint goes via
					// rc.ReviewRetryHint to RealReview (NOT r.nextAppendSysPrompt).
					reviewRetryHint = buildRetryHint(malformedRetryCount+1, r.Cfg.ReviewMalformedRetryLimit)
					if r.Metrics != nil {
						r.Metrics.RecordRetryHintInjected()
					}
					log.Info("review retry hint injected",
						"type", "3",
						"attempt", fmt.Sprintf("%d/%d", malformedRetryCount+1, r.Cfg.ReviewMalformedRetryLimit),
						"task", taskText,
					)
				} else {
					// === Type 1 (cell 7): crash without output. ===
					reviewSessionFailedCount++
					log.Warn("review session produced no output",
						"task", taskText,
						"failed_count", fmt.Sprintf("%d/%d", reviewSessionFailedCount, r.Cfg.ReviewSessionFailedRetryLimit),
					)
					if reviewSessionFailedCount >= r.Cfg.ReviewSessionFailedRetryLimit {
						log.Error("review session failed repeatedly, skipping task",
							"task", taskText,
							"failed_count", fmt.Sprintf("%d", reviewSessionFailedCount),
						)
						if r.Metrics != nil {
							r.Metrics.RecordError("review_session_failed",
								fmt.Sprintf("review session failed to produce output %d times for %q",
									reviewSessionFailedCount, taskText))
							r.Metrics.FinishTask("error", lastKnownSHA)
						}
						reviewExhausted = true
						anyReviewExhausted = true
						break
					}
					// Story 30-2 (D-2c) — Option A: type 1 hint setup.
					reviewRetryHint = buildRetryHint(reviewSessionFailedCount+1, r.Cfg.ReviewSessionFailedRetryLimit)
					if r.Metrics != nil {
						r.Metrics.RecordRetryHintInjected()
					}
					log.Info("review retry hint injected",
						"type", "1",
						"attempt", fmt.Sprintf("%d/%d", reviewSessionFailedCount+1, r.Cfg.ReviewSessionFailedRetryLimit),
						"task", taskText,
					)
				}

				skipExecutePhase = true
				continue // retry review session, do not run another execute cycle
			}

			log.Info("review session finished",
				"duration", fmt.Sprintf("%ds", int(reviewElapsed.Seconds())),
				"clean", "false",
				"findings", fmt.Sprintf("%v", len(rr.Findings) > 0),
			)

			// Story 28.5: Malformed pipeline (cells 4/8 — HasUnparsedContent=true).
			// Formula v2.26 yields Failed=false for these cells, so they bypass the Failed
			// branch above. Try a formatter session (Haiku, AllowedTools="Read Write")
			// to translate the free-form review text into ### [SEVERITY] blocks.
			//   - SUCCESS  (formatter wrote severity blocks)         → update rr, fall through to Dirty path
			//                                                          (writeFilteredFindings ALWAYS runs per v2.19,
			//                                                          preserving Epic 9 progressive filter).
			//   - ANOMALY  (formatter wrote "# No findings" marker)  → reject, fall through to malformed retry
			//                                                          (defense-in-depth against C-2 reproduce).
			//   - CANNOT_TRANSLATE / still malformed                 → fall through to malformed retry.
			//   - CRASH    (non-ExitError)                           → fall through to malformed retry.
			//   - LIMIT REACHED (formatterCallsForTask >= limit)     → skip formatter, go straight to malformed retry.
			if rr.HasUnparsedContent {
				if formatterCallsForTask < r.Cfg.FormatterCallLimit {
					log.Warn("review malformed; running formatter session",
						"task", taskText,
						"formatter_calls", fmt.Sprintf("%d/%d", formatterCallsForTask, r.Cfg.FormatterCallLimit),
					)
					formatterCallsForTask++
					formatterResult, formatterErr := runFormatterSession(ctx, rc, taskText)
					switch {
					case formatterErr != nil:
						log.Warn("formatter session error, falling back to review retry",
							"err", formatterErr.Error(),
						)
						if r.Metrics != nil {
							r.Metrics.RecordFormatterCall(false)
						}
					case formatterResult.HasCleanMarker:
						// ANOMALY (AC-7 / AC-13 / AC-17): formatter wrote the marker despite prompt forbid.
						// Reject and route to malformed retry — never accept as clean from a formatter.
						log.Warn("formatter wrote clean marker (anomaly), rejecting and falling back to review retry",
							"task", taskText,
						)
						if r.Metrics != nil {
							r.Metrics.RecordFormatterCall(false)
						}
					case len(formatterResult.Findings) > 0:
						// SUCCESS: severity blocks parsed. Replace rr and let the existing Dirty
						// path (filter pipeline + execute) run on the reformatted findings —
						// writeFilteredFindings ALWAYS applies (v2.19 anti-pattern guard).
						log.Info("formatter session produced severity blocks",
							"task", taskText,
							"findings_count", fmt.Sprintf("%d", len(formatterResult.Findings)),
						)
						if r.Metrics != nil {
							r.Metrics.RecordFormatterCall(true)
						}
						rr = formatterResult
						rr.HasUnparsedContent = false // explicit reset — Dirty path expects parseable findings.
					default:
						// CANNOT_TRANSLATE or still-malformed: formatter failed to extract issues.
						log.Warn("formatter could not translate; falling back to review retry",
							"task", taskText,
						)
						if r.Metrics != nil {
							r.Metrics.RecordFormatterCall(false)
						}
					}
				}

				// If still HasUnparsedContent (formatter skipped at limit, crashed, anomaly, or
				// CANNOT_TRANSLATE), route through malformed retry. SUCCESS reset HasUnparsedContent
				// to false above, so this branch is skipped on success and Dirty path takes over.
				if rr.HasUnparsedContent {
					_ = ClearFindingsFile(r.Cfg.ProjectRoot) // symmetry with 28.4 Failed branch (v2.8 + v2.11).
					malformedRetryCount++
					if r.Metrics != nil {
						r.Metrics.RecordReviewMalformedRetry()
					}
					log.Warn("review malformed retry",
						"task", taskText,
						"malformed_count", fmt.Sprintf("%d/%d", malformedRetryCount, r.Cfg.ReviewMalformedRetryLimit),
					)
					if malformedRetryCount >= r.Cfg.ReviewMalformedRetryLimit {
						log.Error("review format broken: malformed retry limit reached after formatter",
							"task", taskText,
							"limit", fmt.Sprintf("%d", r.Cfg.ReviewMalformedRetryLimit),
						)
						if r.Metrics != nil {
							r.Metrics.RecordError("review_format_broken",
								fmt.Sprintf("malformed retry limit %d reached after formatter for %q",
									r.Cfg.ReviewMalformedRetryLimit, taskText))
							r.Metrics.FinishTask("error", lastKnownSHA)
						}
						reviewExhausted = true
						anyReviewExhausted = true
						return fmt.Errorf("runner: execute: %w", config.ErrReviewFormatBroken)
					}
					skipExecutePhase = true
					continue // retry review session with a fresh attempt.
				}
			}

			// Zero parsed findings without HasUnparsedContent — review session produced an
			// empty findings file but no marker (legacy edge case; cells 1/3/5/7 are handled
			// by Clean/Failed branches above). Accept as clean to avoid stalling.
			if len(rr.Findings) == 0 {
				log.Info("review returned zero parseable findings, accepting as clean",
					"task", taskText,
					"had_unparsed", fmt.Sprintf("%v", rr.HasUnparsedContent),
				)
				_ = ClearFindingsFile(r.Cfg.ProjectRoot)
				// Mark task done — review did not mark [x] itself.
				taskDescFB := taskDescription(taskText)
				if skipErr := SkipTask(r.TasksFile, taskDescFB); skipErr != nil {
					log.Warn("fallback mark done warning", "err", skipErr.Error())
				}
				break
			}

			// Story 9.2: progressive severity filtering + findings budget.
			// Apply BEFORE logging/metrics so only filtered findings are counted.
			totalFindingsBeforeChunk := len(rr.Findings)
			if len(rr.Findings) > 0 {
				// On hydra: force near-max position so CRITICAL threshold kicks in immediately,
				// preventing unlimited execute→review loops on perpetual findings.
				effectiveCycle := reviewCycles + 1
				if hydraDetected && effectiveCycle < r.Cfg.MaxReviewIterations {
					effectiveCycle = r.Cfg.MaxReviewIterations
				}
				params := ProgressiveParams(effectiveCycle, r.Cfg.MaxReviewIterations)
				if r.Cfg.ReviewMinSeverity != "" {
					params = ApplyMinSeverityFloor(params, effectiveCycle, ParseSeverity(r.Cfg.ReviewMinSeverity))
				}
				beforeCount := len(rr.Findings)
				// Story 28.3 AC-5: snapshot pre-filter findings for filter-to-zero severity check.
				// Used by hasSeverityAboveLow below to distinguish anti-cycling LOW-only branch
				// from the escalation branch (any non-LOW finding was dropped).
				beforeFilter := append([]ReviewFinding(nil), rr.Findings...)
				filtered := FilterBySeverity(rr.Findings, params.MinSeverity)
				truncated := TruncateFindings(filtered, params.MaxFindings)

				if len(truncated) < beforeCount {
					// Log filtered-out findings for traceability.
					for _, f := range rr.Findings {
						if ParseSeverity(f.Severity) < params.MinSeverity {
							log.Info("finding below threshold",
								"severity", f.Severity,
								"description", f.Description,
							)
						}
					}
					log.Info("findings filtered",
						"before", fmt.Sprintf("%d", beforeCount),
						"after", fmt.Sprintf("%d", len(truncated)),
						"min_severity", params.MinSeverity.String(),
						"max_budget", fmt.Sprintf("%d", params.MaxFindings),
					)
				}
				rr.Findings = truncated

				// Update total findings count AFTER filtering but BEFORE chunking for metrics/hydra.
				totalFindingsBeforeChunk = len(rr.Findings)

				// Chunking: write only first chunk to review-findings.md.
				// Remaining findings will be rediscovered by next review cycle (unfixed in code).
				chunkSize := DynamicChunkSize(r.Cfg.MaxTurns, r.Cfg.FindingsChunkSize)
				chunked := ChunkFindings(rr.Findings, chunkSize)
				if len(chunked) > 1 {
					log.Info("findings chunked",
						"total", fmt.Sprintf("%d", totalFindingsBeforeChunk),
						"chunk_size", fmt.Sprintf("%d", r.Cfg.FindingsChunkSize),
						"chunks", fmt.Sprintf("%d", len(chunked)),
					)
					rr.Findings = chunked[0]
				}

				// Always rewrite review-findings.md with (possibly chunked) findings.
				rewritePath := filepath.Join(r.Cfg.ProjectRoot, "review-findings.md")
				if err := writeFilteredFindings(rewritePath, rr.Findings); err != nil {
					return fmt.Errorf("runner: write filtered findings: %w", err)
				}
				// Re-number findings after rewrite so <!-- finding:N --> IDs are present
				// when executor runs — P1 FINDINGS_INVALID markers reference these IDs.
				if numErr := NumberFindings(rewritePath); numErr != nil {
					log.Warn("failed to number findings after filter", "error", numErr.Error())
				}

				// Story 28.3: filter-to-zero (Findings empty after FilterBySeverity+Truncate).
				// Two branches per design v2.27:
				//   Branch A (anti-cycling): all dropped findings were LOW — accept the task as clean,
				//     do NOT increment filterToZeroEscalationsForTask. Symmetric with the legacy behaviour.
				//   Branch B (escalation): at least one dropped finding had severity above LOW — escalate
				//     via callDiagnosticRouter on a dedicated channel ("FILTER_TO_ZERO" StepName), bound
				//     by cfg.FilterToZeroEscalationLimit, with halt via ErrFilterToZeroLimitReached.
				// CRITICAL #1 v2.26: increment happens BEFORE the verdict switch — every verdict equally
				// counts toward the limit, otherwise "continue" could loop forever.
				if len(rr.Findings) == 0 {
					if !hasSeverityAboveLow(beforeFilter) {
						// === Branch A: anti-cycling (all dropped were LOW) ===
						log.Info("review accepted: all findings were LOW",
							"task", taskText,
						)
						_ = ClearFindingsFile(r.Cfg.ProjectRoot)
						commitOrphanedFixes(ctx, r.Git, TaskHash(taskText), log)
						taskDescFilter := taskDescription(taskText)
						if skipErr := SkipTask(r.TasksFile, taskDescFilter); skipErr != nil {
							// "task not found" means executor already marked it done — fine.
							log.Warn("review accepted: skip task warning", "err", skipErr.Error())
						}
						break
					}

					// === Branch B: at least one dropped finding had severity above LOW ===
					filterToZeroEscalationsForTask++ // CRITICAL #1 v2.26: increment BEFORE limit check and BEFORE switch.

					if filterToZeroEscalationsForTask >= r.Cfg.FilterToZeroEscalationLimit {
						log.Error("filter-to-zero limit reached",
							"task", taskText,
							"limit", fmt.Sprintf("%d", r.Cfg.FilterToZeroEscalationLimit),
							"escalations", fmt.Sprintf("%d", filterToZeroEscalationsForTask),
						)
						if r.Metrics != nil {
							r.Metrics.RecordError("filter_to_zero_limit_reached",
								fmt.Sprintf("filter-to-zero escalation limit %d reached for %q",
									r.Cfg.FilterToZeroEscalationLimit, taskText))
							r.Metrics.FinishTask("error", lastKnownSHA)
						}
						reviewExhausted = true
						anyReviewExhausted = true
						return fmt.Errorf("runner: execute: %w", config.ErrFilterToZeroLimitReached)
					}

					if r.Metrics != nil {
						r.Metrics.RecordFilterToZeroEscalation()
					}
					log.Warn("filter-to-zero with non-LOW findings, escalating to diagnostic",
						"task", taskText,
						"escalations", fmt.Sprintf("%d", filterToZeroEscalationsForTask),
					)

					ftzAction, ftzDiag, ftzErr := r.handleFilterToZero(ctx, &taskEsc)
					if ftzErr != nil {
						return fmt.Errorf("runner: handle filter-to-zero: %w", ftzErr)
					}
					r.persistEscalation(TaskHash(taskText), &taskEsc)

					verdict := ""
					reason := ""
					if ftzDiag != nil {
						verdict = ftzDiag.Action
						reason = ftzDiag.Reason
					}
					taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
						StepName: "FILTER_TO_ZERO",
						Action:   verdict,
						Result:   reason,
					})

					switch ftzAction {
					case escalationRetry:
						// Diagnostic verdict was "continue" — clear findings file (HIGH #2 v2.26 symmetry
						// with Failed-branch v2.20) and retry the review cycle.
						_ = ClearFindingsFile(r.Cfg.ProjectRoot)
						log.Info("filter-to-zero diagnostic: continue, retrying review cycle",
							"task", taskText,
						)
						continue
					case escalationRewrite:
						reviewCycles = 0
						consecutiveNoCommit = 0
						prevFindingsHash = ""
						hallucCount = 0
						// Story 31-1 (Epic 31): record recovery action under economic budget.
						// `reason` is the local variable populated from ftzDiag.Reason above.
						r.applyRecoveryReset(&taskEsc, taskText, "rewrite", reason)
						continue
					case escalationEpicRegen:
						reviewCycles = 0
						consecutiveNoCommit = 0
						prevFindingsHash = ""
						hallucCount = 0
						r.applyRecoveryReset(&taskEsc, taskText, "epic_regen", reason)
						continue
					case escalationSkipFindings:
						// Smoke-test disagreed with reviewer — accept as clean (cf. handleSpinning case).
						r.acceptAsClean(ctx, taskText, "FILTER_TO_ZERO", &taskEsc, log)
						break
					case escalationHalt:
						// Unknown verdict, router error, or explicit halt verdict — halt with sentinel.
						log.Error("filter-to-zero halt", "task", taskText, "verdict", verdict)
						if r.Metrics != nil {
							r.Metrics.RecordError("filter_to_zero_limit_reached",
								fmt.Sprintf("filter-to-zero halted on verdict %q for %q", verdict, taskText))
							r.Metrics.FinishTask("error", lastKnownSHA)
						}
						reviewExhausted = true
						anyReviewExhausted = true
						return fmt.Errorf("runner: execute: %w", config.ErrFilterToZeroLimitReached)
					}
					// escalationSkipFindings fallthrough: break out of the review cycle loop.
					break
				}
			}

			// Story 7.4: log severity breakdown and record findings in metrics.
			if len(rr.Findings) > 0 {
				var critical, high, medium, low int
				for _, f := range rr.Findings {
					switch f.Severity {
					case "CRITICAL":
						critical++
					case "HIGH":
						high++
					case "MEDIUM":
						medium++
					case "LOW":
						low++
					}
				}
				log.Info("review findings",
					"total", fmt.Sprintf("%d", len(rr.Findings)),
					"critical", fmt.Sprintf("%d", critical),
					"high", fmt.Sprintf("%d", high),
					"medium", fmt.Sprintf("%d", medium),
					"low", fmt.Sprintf("%d", low),
				)
				if r.Metrics != nil {
					r.Metrics.RecordReview(rr.Findings)
					for _, f := range rr.Findings {
						r.Metrics.RecordAgentFinding(f.Agent, f.Severity)
					}
				}
			}

			// DESIGN-6: record findings count per cycle and detect hydra pattern
			// Use totalFindingsBeforeChunk so hydra detection sees REAL findings count, not chunk size.
			findingsCount := totalFindingsBeforeChunk
			if r.Metrics != nil {
				hydra := r.Metrics.RecordFindingsCycle(findingsCount)
				if hydra {
					log.Warn("hydra pattern detected: findings not decreasing",
						"task", taskText,
						"count", fmt.Sprintf("%d", findingsCount),
						"cycle", fmt.Sprintf("%d", reviewCycles+1),
					)
					// DESIGN-4: escalate to standard review model on hydra detection
					if !hydraDetected {
						hydraDetected = true
						log.Warn("hydra escalation: switching to full review model",
							"task", taskText,
						)
					}
				}
			}

			// MINOR-7: record full cycle duration
			if r.Metrics != nil {
				r.Metrics.RecordCycleDuration(time.Since(cycleStart).Milliseconds())
			}

			// Story 9.3: capture current findings text for next cycle's incremental review context.
			// Note: rr.Findings is already filtered by FilterBySeverity+TruncateFindings (line 1313).
			if len(rr.Findings) > 0 {
				var fb strings.Builder
				for _, f := range rr.Findings {
					fmt.Fprintf(&fb, "### [%s] %s\n", f.Severity, f.Description)
				}
				prevFindingsText = fb.String()
				prevFindingsHash = hallucinationHash(rr.Findings) // Story 27.2: update for next cycle
			}

			reviewCycles++
			if reviewCycles >= r.Cfg.MaxReviewIterations {
				// Story 23.5: SPINNING trigger (Point C) — escalation ladder first, gate fallback on halt.
				log.Error("SPINNING detected",
					"task", taskText,
					"cycles", fmt.Sprintf("%d", reviewCycles),
				)

				spinAction, spinErr := r.handleSpinning(ctx, &taskEsc)
				if spinErr != nil {
					return fmt.Errorf("runner: handle spinning: %w", spinErr)
				}
				r.persistEscalation(TaskHash(taskText), &taskEsc)
				if r.Metrics != nil {
					r.Metrics.RecordRetry("spinning")
				}

				spinSkipTask := false // D.4: set by escalationSkipFindings to break out of review cycle loop
				switch spinAction {
				case escalationRewrite:
					// AC-3: reset counters — give rewritten task a fresh start.
					// reviewCycles reset here; executeAttempts re-initializes each cycle iteration (line 1096).
					reviewCycles = 0
					consecutiveNoCommit = 0
					prevFindingsHash = ""
					hallucCount = 0 // Story 27.2: reset P3 state
					// Story 31-1 (Epic 31): record recovery action under economic budget. handleSpinning
					// does not return diagnostic reason — pass "" (Variant A; Story 31-3 will plumb it
					// through when runDiagnosticAndRoute is extracted).
					r.applyRecoveryReset(&taskEsc, taskText, "rewrite", "")
					continue // restart review cycle loop

				case escalationEpicRegen:
					// Epic regen overwrites sprint-tasks.md — reset counters to give new tasks a chance.
					reviewCycles = 0
					consecutiveNoCommit = 0
					prevFindingsHash = ""
					hallucCount = 0 // Story 27.2: reset P3 state
					r.applyRecoveryReset(&taskEsc, taskText, "epic_regen", "")
					continue // retry with regenerated tasks

				case escalationRetry:
					continue // retry current task

				case escalationHalt:
					taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
						StepName: "SPINNING",
						Action:   fmt.Sprintf("review cycles %d/%d", reviewCycles, r.Cfg.MaxReviewIterations),
						Result:   "exhausted",
					})
					if haltErr := r.handleHalt(ctx, &taskEsc); haltErr != nil {
						return haltErr
					}
					// handleHalt returned nil = gate retry — reset review cycles.
					reviewCycles = 0
					continue // restart review cycle loop

				case escalationSkipFindings:
					// D.4 AC-D4.3: smoke test disagreed with reviewer — accept the task as clean.
					// acceptAsClean handles ClearFindings+commitOrphaned+SkipTask + symmetric
					// EscalationHistory append (shared with the EXHAUSTED case ~line 1789).
					r.acceptAsClean(ctx, taskText, "SPINNING", &taskEsc, log)
					// break from the switch, then the spinSkipTask guard below breaks the review-cycle for-loop.
					spinSkipTask = true
				}
				if spinSkipTask {
					break // exit review cycle loop
				}
			}
		}

		// BUG-2: review exhaust already called FinishTask("error"), skip to next task.
		if reviewExhausted {
			continue
		}

		// Story 5.5: emergency skip bypasses validation, completion counter, and gate check
		if wasSkipped {
			if r.Metrics != nil {
				r.Metrics.FinishTask("skipped", "")
			}
			continue
		}

		// Story 6.1: post-validate LEARNINGS.md entries after session ends
		if r.Knowledge != nil {
			if err := r.Knowledge.ValidateNewLessons(ctx, LessonsData{
				Source:      "execute",
				Snapshot:    learningsSnapshot,
				BudgetLimit: r.Cfg.LearningsBudget,
			}); err != nil {
				return fmt.Errorf("runner: post-validate lessons: %w", err)
			}
		}
		// Update snapshot for next task iteration
		if snapshotData, snapErr := os.ReadFile(learningsPath); snapErr == nil {
			learningsSnapshot = string(snapshotData)
		}

		// AC-7: remove escalation state for completed task.
		r.removeEscalation(TaskHash(taskText))

		// Story 5.4: increment completion counter after clean review, before gate check.
		completedTasks++
		log.Info("task completed",
			"task", taskText,
			"iterations", fmt.Sprintf("%d", reviewCycles+1),
			"duration", fmt.Sprintf("%ds", int(time.Since(taskStart).Seconds())),
		)

		// Gate check: after clean review, before outer loop continues to next task.
		// Story 5.2: [GATE] tag trigger. Story 5.4: checkpoint trigger (every N tasks).
		// Combined: single prompt when both triggers fire simultaneously (AC5).
		isGateTask := result.OpenTasks[0].HasGate
		isCheckpoint := r.Cfg.GatesCheckpoint > 0 && completedTasks%r.Cfg.GatesCheckpoint == 0

		if r.Cfg.GatesEnabled && (isGateTask || isCheckpoint) && r.GatePromptFn != nil {
			gateText := result.OpenTasks[0].Text
			if isCheckpoint {
				gateText += fmt.Sprintf(" (checkpoint every %d)", r.Cfg.GatesCheckpoint)
			}
			if r.Metrics != nil {
				gateText += fmt.Sprintf("\nCost so far: $%.2f", r.Metrics.CumulativeCost())
			}

			gateT0 := time.Now()
			decision, gateErr := r.GatePromptFn(ctx, gateText)
			gateElapsed := time.Since(gateT0)
			if r.Metrics != nil {
				r.Metrics.RecordLatency(LatencyBreakdown{GateMs: gateElapsed.Milliseconds()})
			}
			if gateErr != nil {
				if r.Metrics != nil {
					r.Metrics.RecordError(CategorizeError(gateErr), gateErr.Error())
				}
				return fmt.Errorf("runner: gate: %w", gateErr)
			}
			r.recordGateDecision(decision.Action, gateElapsed.Milliseconds(), taskText)
			if decision.Action == config.ActionQuit {
				return fmt.Errorf("runner: gate: %w", decision)
			}
			if decision.Action == config.ActionRetry {
				completedTasks-- // Story 5.4 AC8: undo increment — task not truly completed
				taskDesc := taskDescription(result.OpenTasks[0].Text)
				if decision.Feedback != "" {
					if err := InjectFeedback(r.TasksFile, taskDesc, decision.Feedback); err != nil {
						return err // InjectFeedback wraps with "runner: inject feedback:" prefix
					}
				}
				if err := RevertTask(r.TasksFile, taskDesc); err != nil {
					return err // RevertTask wraps with "runner: revert task:" prefix
				}
				continue // outer for-loop: re-reads tasks, reviewCycles/executeAttempts re-initialized
			}
			// approve, skip → continue to next task (fall through)
		}

		// Story 6.5a: distillation trigger — after gate, before next iteration.
		// Increment monotonic counter (persists across runs, unlike completedTasks).
		distillState.MonotonicTaskCounter++
		if saveErr := SaveDistillState(distillStatePath, distillState); saveErr != nil {
			distillState.MonotonicTaskCounter-- // rollback on save failure
			fmt.Fprintf(os.Stderr, "WARNING: save distill state: %v\n", saveErr)
		}

		if r.DistillFn != nil {
			budgetStatus, budgetErr := BudgetCheck(ctx, learningsPath, r.Cfg.LearningsBudget)
			if budgetErr == nil && budgetStatus.NearLimit {
				cooldownMet := distillState.MonotonicTaskCounter-distillState.LastDistillTask >= r.Cfg.DistillCooldown
				if cooldownMet {
					log.Info("distillation triggered",
						"counter", fmt.Sprintf("%d", distillState.MonotonicTaskCounter),
						"cooldown", fmt.Sprintf("%d", r.Cfg.DistillCooldown),
					)
					distillT0 := time.Now()
					r.runDistillation(ctx, distillState, distillStatePath, budgetStatus)
					if r.Metrics != nil {
						r.Metrics.RecordLatency(LatencyBreakdown{DistillMs: time.Since(distillT0).Milliseconds()})
					}
				}
			}
		}

		// Story 8.6: per-task Serena sync — after distillation, before FinishTask.
		if r.Cfg.SerenaSyncEnabled && r.Cfg.SerenaSyncTrigger == "task" &&
			r.SerenaSyncFn != nil && r.CodeIndexer != nil &&
			r.CodeIndexer.Available(r.Cfg.ProjectRoot) {
			r.runSerenaSync(ctx, taskHeadBefore, taskText)
		}

		// Finalize task metrics after all phases (latency already recorded incrementally).
		if r.Metrics != nil {
			headSHA, _ := r.Git.HeadCommit(ctx) // best-effort: SHA is optional for metrics
			r.Metrics.FinishTask("completed", headSHA)
		}
	}

	// Signal partial completion when at least one task exhausted all review retries.
	// Returning nil would cause the wave orchestrator to mark the epic as fully done
	// — incorrect when some tasks were skipped due to max review failures.
	if anyReviewExhausted {
		return config.ErrIncompleteRun
	}
	return nil
}

// runDistillation calls DistillFn with failure handling (Story 6.5a).
// ErrBadFormat: ONE free retry before gate. Other errors: immediate gate.
// All failures are non-fatal: human gate or log warning, then continue.
// On success: updates LastDistillTask and saves state.
func (r *Runner) runDistillation(ctx context.Context, state *DistillState, statePath string, budget BudgetStatus) {
	err := r.DistillFn(ctx, state)

	// ErrBadFormat: one free retry (H4)
	if err != nil && errors.Is(err, ErrBadFormat) {
		err = r.DistillFn(ctx, state)
	}

	if err != nil {
		// Human gate on failure — non-fatal
		r.handleDistillFailure(ctx, err, state, statePath, budget)
		return
	}

	// Success: update state
	state.LastDistillTask = state.MonotonicTaskCounter
	if saveErr := SaveDistillState(statePath, state); saveErr != nil {
		fmt.Fprintf(os.Stderr, "WARNING: save distill state after success: %v\n", saveErr)
	}
}

// handleDistillFailure presents human gate on distillation failure.
// Gate options: skip (log + continue), retry once, retry 5 times, quit.
// All failures are non-fatal (Task 5.12): quit logs warning and continues.
func (r *Runner) handleDistillFailure(ctx context.Context, distillErr error, state *DistillState, statePath string, budget BudgetStatus) {
	if r.GatePromptFn == nil || !r.Cfg.GatesEnabled {
		fmt.Fprintf(os.Stderr, "WARNING: distillation failed: %v\n", distillErr)
		return
	}

	gateText := fmt.Sprintf("distillation failed: %v. LEARNINGS.md: %d/%d lines",
		distillErr, budget.Lines, budget.Limit)
	if r.Metrics != nil {
		gateText += fmt.Sprintf("\nCost so far: $%.2f", r.Metrics.CumulativeCost())
	}

	gateT0 := time.Now()
	decision, gateErr := r.GatePromptFn(ctx, gateText)
	gateElapsed := time.Since(gateT0)
	if gateErr != nil {
		fmt.Fprintf(os.Stderr, "WARNING: distillation gate error: %v\n", gateErr)
		return
	}
	r.recordGateDecision(decision.Action, gateElapsed.Milliseconds(), gateText)
	if decision.Action == config.ActionQuit {
		// Quit is the only fatal path — but distillation is inside the loop,
		// so we log and return (non-fatal). Caller continues to next iteration.
		fmt.Fprintf(os.Stderr, "WARNING: distillation quit requested, continuing\n")
		return
	}

	retryCount := 0
	switch decision.Action {
	case config.ActionRetry:
		retryCount = 1
	case config.ActionSkip:
		fmt.Fprintf(os.Stderr, "WARNING: distillation skipped by user\n")
		return
	default:
		// approve or unknown → treat as skip
		return
	}

	// Check feedback for retry count override: "retry 5" pattern
	if decision.Feedback == "5" {
		retryCount = 5
	}

	for i := 0; i < retryCount; i++ {
		if retryErr := r.DistillFn(ctx, state); retryErr == nil {
			state.LastDistillTask = state.MonotonicTaskCounter
			if saveErr := SaveDistillState(statePath, state); saveErr != nil {
				fmt.Fprintf(os.Stderr, "WARNING: save distill state after retry success: %v\n", saveErr)
			}
			return
		}
	}
	fmt.Fprintf(os.Stderr, "WARNING: distillation retries exhausted, continuing\n")
}

// RunOnce executes a single standalone iteration of the task loop.
// It reads the tasks file, scans for task state, assembles the prompt,
// invokes Claude via session.Execute, parses the result, and retrieves HEAD commit SHA.
// RunOnce is a standalone utility — Execute does NOT delegate to RunOnce.
func RunOnce(ctx context.Context, rc RunConfig) error {
	content, err := os.ReadFile(rc.TasksFile)
	if err != nil {
		return fmt.Errorf("runner: read tasks: %w", err)
	}

	result, scanErr := ScanTasks(string(content))
	if scanErr != nil {
		return scanErr
	}
	if !result.HasOpenTasks() {
		// All tasks completed — caller (Run loop) handles exit
		return nil
	}

	if err := rc.Git.HealthCheck(ctx); err != nil {
		return fmt.Errorf("runner: git health: %w", err)
	}

	// Story 6.2: knowledge injection for walking skeleton
	onceKnowledge, onceAppendSys, onceKnowledgeErr := buildKnowledgeReplacements(rc.Cfg.ProjectRoot, rc.Cfg, rc.Logger)
	if onceKnowledgeErr != nil {
		return fmt.Errorf("runner: build knowledge: %w", onceKnowledgeErr)
	}
	onceHasLearnings := onceKnowledge["__LEARNINGS_CONTENT__"] != ""

	taskText := result.OpenTasks[0].Text
	onceReplacements := map[string]string{
		"__FORMAT_CONTRACT__": config.SprintTasksFormat(),
		"__TASK_CONTENT__":    taskText,
		"__TASK_HASH__":       TaskHash(taskText),
	}
	for k, v := range onceKnowledge {
		onceReplacements[k] = v
	}

	prompt, err := config.AssemblePrompt(
		executeTemplate,
		buildTemplateData(rc.Cfg, "", false, onceHasLearnings),
		onceReplacements,
	)
	if err != nil {
		return fmt.Errorf("runner: assemble prompt: %w", err)
	}

	opts := session.Options{
		Command:                    rc.Cfg.ClaudeCommand,
		Dir:                        rc.Cfg.ProjectRoot,
		Prompt:                     prompt,
		MaxTurns:                   rc.Cfg.MaxTurns,
		OutputJSON:                 true,
		DangerouslySkipPermissions: true,
		AppendSystemPrompt:         onceAppendSys,
	}

	start := time.Now()
	raw, execErr := session.Execute(ctx, opts)
	elapsed := time.Since(start)
	if rc.Logger != nil {
		rc.Logger.SaveSession("once", raw, raw.ExitCode, elapsed, 0, 0.0)
	}

	if execErr != nil {
		return fmt.Errorf("runner: execute: %w", execErr)
	}

	if _, err := session.ParseResult(raw, elapsed); err != nil {
		return fmt.Errorf("runner: parse result: %w", err)
	}

	if _, err := rc.Git.HeadCommit(ctx); err != nil {
		return fmt.Errorf("runner: head commit: %w", err)
	}

	return nil
}

// commitOrphanedFixes checks for dirty tracked files and auto-commits them
// with a [task:hash] marker before the task is skipped. Best-effort: errors
// are logged but do not prevent the skip.
func commitOrphanedFixes(ctx context.Context, git GitClient, taskHash string, log *RunLogger) {
	dirty, err := git.DirtyFiles(ctx)
	if err != nil || len(dirty) == 0 {
		return
	}
	log.Info("auto-committing orphaned fixes before skip",
		"files", fmt.Sprintf("%d", len(dirty)),
		"task_hash", taskHash,
	)
	if acErr := git.AutoCommit(ctx, taskHash); acErr != nil {
		log.Warn("auto-commit orphaned fixes failed", "error", acErr.Error())
	}
}

// RecoverDirtyState checks git health and attempts recovery if dirty tree detected.
// Returns true if recovery was performed, false if repo was clean.
// Returns error only if health check fails for non-dirty reasons or recovery fails.
func RecoverDirtyState(ctx context.Context, git GitClient) (bool, error) {
	err := git.HealthCheck(ctx)
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, ErrDirtyTree) {
		return false, fmt.Errorf("runner: dirty state recovery: %w", err)
	}
	if restoreErr := git.RestoreClean(ctx); restoreErr != nil {
		return false, fmt.Errorf("runner: dirty state recovery: %w", restoreErr)
	}
	return true, nil
}

// Run is the main entry point for the execute-review loop.
// It creates a Runner with production defaults and delegates to Runner.Execute.
// Returns RunMetrics (nil on early error) and error.
// When cfg.GatesEnabled is true, wires GatePromptFn to gates.Prompt with os.Stdin/os.Stdout.
// When cfg.SimilarityWindow > 0, creates SimilarityDetector for diff loop detection.
// When cfg.SerenaEnabled is true, wires CodeIndexer to SerenaMCPDetector for detection.
// Opens a RunLogger writing to <ProjectRoot>/<LogDir>/ralph-YYYY-MM-DD.log (appended)
// and duplicating to stderr. Logger failure is non-fatal: falls back to NopLogger.
func Run(ctx context.Context, cfg *config.Config) (*RunMetrics, error) {
	var indexer CodeIndexerDetector = &NoOpCodeIndexerDetector{}
	if cfg.SerenaEnabled {
		indexer = &SerenaMCPDetector{}
	}

	var runLog *RunLogger
	if l, err := OpenRunLogger(cfg.ProjectRoot, cfg.LogDir, cfg.RunID); err == nil {
		runLog = l
		defer l.Close() //nolint:errcheck
	} else {
		fmt.Fprintf(os.Stderr, "WARNING: could not open run log: %v\n", err)
		runLog = NopLogger()
	}

	var mc *MetricsCollector
	if cfg.RunID != "" {
		pricing := config.MergePricing(config.DefaultPricing, cfg.ModelPricing)
		mc = NewMetricsCollector(cfg.RunID, pricing)
	}

	// Story 30-1 / D-2a: deploy sub-agent prompts to .ralph/agents/ at run start.
	// Failure here is non-fatal — log and continue with empty AgentDir; review
	// path will degrade gracefully (Claude's Read tool will report missing
	// agent prompt files instead of the entire run halting on a setup error).
	agentDir, agentSetupErr := SetupSubAgentFiles(cfg.ProjectRoot)
	if agentSetupErr != nil {
		runLog.Warn("setup sub-agent files failed", "error", agentSetupErr.Error())
	}

	r := &Runner{
		Cfg:              cfg,
		Git:              &ExecGitClient{Dir: cfg.ProjectRoot},
		TasksFile:        filepath.Join(cfg.ProjectRoot, cfg.PlanOutputPath),
		ReviewFn:         RealReview,
		SleepFn:          time.Sleep,
		HeadCheckRetries: headCheckRetries,
		Knowledge:        NewFileKnowledgeWriter(cfg.ProjectRoot),
		CodeIndexer:      indexer,
		Logger:           runLog,
		Metrics:          mc,
		AgentDir:         agentDir,
	}
	if cfg.SimilarityWindow > 0 {
		r.Similarity = NewSimilarityDetector(cfg.SimilarityWindow, cfg.SimilarityWarn, cfg.SimilarityHard)
	}
	if cfg.GatesEnabled {
		r.GatePromptFn = func(ctx context.Context, taskText string) (*config.GateDecision, error) {
			return gates.Prompt(ctx, gates.Gate{TaskText: taskText, Reader: os.Stdin, Writer: os.Stdout})
		}
		r.EmergencyGatePromptFn = func(ctx context.Context, taskText string) (*config.GateDecision, error) {
			return gates.Prompt(ctx, gates.Gate{TaskText: taskText, Reader: os.Stdin, Writer: os.Stdout, Emergency: true})
		}
	}
	r.ResumeExtractFn = func(_ context.Context, _ RunConfig, sid string) error {
		return ResumeExtraction(ctx, cfg, r.Knowledge, runLog, r.Metrics, sid)
	}
	r.DistillFn = func(ctx context.Context, state *DistillState) error {
		return AutoDistill(ctx, cfg, state)
	}
	r.SerenaSyncFn = func(ctx context.Context, opts SerenaSyncOpts) (*session.SessionResult, error) {
		return RealSerenaSync(ctx, cfg, opts, runLog)
	}
	return r.Execute(ctx)
}

// Deprecated: RunReview is a walking skeleton from Story 1.12.
// Production review logic uses RealReview via Run(). RunReview is retained
// to avoid breaking integration tests; may be removed in a future story.
func RunReview(ctx context.Context, rc RunConfig) error {
	prompt, err := config.AssemblePrompt(
		reviewTemplate,
		config.TemplateData{},
		map[string]string{
			"__TASK_CONTENT__":       "review stub",
			"__TASK_HASH__":          TaskHash("review stub"),
			"__RALPH_KNOWLEDGE__":    "",
			"__LEARNINGS_CONTENT__":  "",
			"__SERENA_HINT__":        "",
			"__AGENT_PROMPTS__":      BuildAgentPromptsContent(rc.AgentDir),
			"__TASKS_FILE_PATH__":    rc.TasksFile,
			"__TASK_BASE_SHA__":      rc.TaskBaseSHA,
			"__FINDINGS_FILE_PATH__": filepath.Join(rc.Cfg.ProjectRoot, "review-findings.md"),
		},
	)
	if err != nil {
		return fmt.Errorf("runner: assemble review prompt: %w", err)
	}

	opts := session.Options{
		Command:                    rc.Cfg.ClaudeCommand,
		Dir:                        rc.Cfg.ProjectRoot,
		Prompt:                     prompt,
		MaxTurns:                   rc.Cfg.MaxTurns,
		OutputJSON:                 true,
		DangerouslySkipPermissions: true,
	}

	start := time.Now()
	raw, execErr := session.Execute(ctx, opts)
	elapsed := time.Since(start)
	if rc.Logger != nil {
		rc.Logger.SaveSession("once-review", raw, raw.ExitCode, elapsed, 0, 0.0)
	}

	if execErr != nil {
		return fmt.Errorf("runner: review execute: %w", execErr)
	}

	if _, err := session.ParseResult(raw, elapsed); err != nil {
		return fmt.Errorf("runner: review parse: %w", err)
	}

	return nil
}

// progressFiles returns a sorted list of dirty and untracked file paths
// in the given project root. Ignored files (!! status) are excluded.
// Returns nil, nil for a clean worktree.
func progressFiles(ctx context.Context, projectRoot string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", "status", "--porcelain")
	cmd.Dir = projectRoot
	out, stderr, _, err := RunCommandCapture(ctx, cmd)
	if err != nil {
		return nil, WrapExecError("progress files", stderr, err)
	}

	lines := strings.Split(strings.TrimRight(string(out), "\r\n"), "\n")
	var files []string
	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		if len(line) < 4 {
			continue
		}
		// Exclude ignored files (!! prefix)
		if line[0] == '!' && line[1] == '!' {
			continue
		}
		files = append(files, line[3:])
	}
	sort.Strings(files)
	return files, nil
}

// getFileTree returns the list of tracked files in projectRoot via git ls-files.
// On any error, returns "" (graceful degradation for escalation prompts).
func getFileTree(ctx context.Context, projectRoot string) string {
	cmd := exec.CommandContext(ctx, "git", "ls-files")
	cmd.Dir = projectRoot
	// Story 32-0: graceful degradation preserved on error (returns ""), stderr
	// is captured into the buffer but discarded here; if a logger were
	// available the snippet could be surfaced. Today getFileTree is a
	// package-level helper without RunLogger access.
	out, _, _, err := RunCommandCapture(ctx, cmd)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// getLearningsContent reads LEARNINGS.md from projectRoot and returns its content.
// Returns "" if the file does not exist (expected) or on unexpected errors like
// permission denied or is-a-directory (graceful degradation with warning).
func getLearningsContent(projectRoot string) string {
	data, err := os.ReadFile(filepath.Join(projectRoot, "LEARNINGS.md"))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "WARN: runner: read learnings: %v\n", err)
		}
		return ""
	}
	return string(data)
}

// filesChanged compares two sorted file slices and returns true if contents differ.
// nil and empty slices are treated as equivalent (both mean "no files").
func filesChanged(prev, current []string) bool {
	if len(prev) != len(current) {
		return true
	}
	for i := range prev {
		if prev[i] != current[i] {
			return true
		}
	}
	return false
}

// hallucinationHash computes an order-independent 16-hex-char fingerprint of a findings slice.
// Only Severity, Description, and Agent are included; File and Line are intentionally excluded
// because a reviewer may report slightly different positions for the same logical issue.
// Story 27.2: used by P3 hallucination detection in the review loop.
func hallucinationHash(findings []ReviewFinding) string {
	keys := make([]string, len(findings))
	for i, f := range findings {
		keys[i] = f.Severity + "||" + f.Description + "||" + f.Agent
	}
	sort.Strings(keys)
	h := sha256.Sum256([]byte(strings.Join(keys, "\n")))
	return hex.EncodeToString(h[:8])
}

// parseInvalidFindingIDs extracts finding IDs from [FINDINGS_INVALID: id=N ...] markers
// in executor stdout. Returns a sorted, deduplicated slice of IDs, or nil if none found.
func parseInvalidFindingIDs(stdout string) []int {
	matches := findingsInvalidRe.FindAllStringSubmatch(stdout, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[int]bool, len(matches))
	for _, m := range matches {
		id, err := strconv.Atoi(m[1])
		if err != nil {
			continue // malformed — skip
		}
		seen[id] = true
	}
	if len(seen) == 0 {
		return nil
	}
	ids := make([]int, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	return ids
}
