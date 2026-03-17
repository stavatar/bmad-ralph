package runner

import (
	"context"
	"regexp"
	"strings"
)

// blockerRE matches the BLOCKER signal in session output.
// Format: [BLOCKER: reason description] — case-insensitive, first match.
var blockerRE = regexp.MustCompile(`(?i)\[BLOCKER:\s*(.+)\]`)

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
