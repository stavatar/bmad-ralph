package config

import (
	"errors"
	"fmt"
)

// Sentinel errors for control flow.
var (
	ErrNoTasks       = errors.New("no tasks found")
	ErrMaxRetries    = errors.New("max retries exceeded")
	ErrIncompleteRun = errors.New("incomplete run: some tasks exhausted review retries")
	// C-2 review-capitulation fix sentinels (Story 28.7).
	// ErrReviewFormatBroken — types 2/3 (malformed/partial verdict) retries exhausted (design v2.6/v2.11).
	// ErrFilterToZeroLimitReached — filter-to-zero escalation limit reached (design v2.17).
	ErrReviewFormatBroken       = errors.New("review format broken: malformed retry limit reached")
	ErrFilterToZeroLimitReached = errors.New("filter-to-zero escalation limit reached")
	// Story 29-4 (E-1b) — env-fix git stash/pop infrastructure.
	// ErrStashPopConflict signals that `git stash pop` failed with a merge conflict
	// when restoring the worktree state stashed before an env-fix-task. Caller
	// (runner.Execute) halts the original task — manual intervention required.
	ErrStashPopConflict = errors.New("git stash pop: merge conflict — original task halted")
)

// ExitCodeError represents a Claude CLI exit with a specific code.
// Used in cmd/ralph for exit code mapping:
//
//	0=success, 1=partial, 2=user quit, 3=interrupted, 4=fatal
type ExitCodeError struct {
	Code    int
	Message string
}

func (e *ExitCodeError) Error() string {
	return fmt.Sprintf("exit code %d: %s", e.Code, e.Message)
}

// GateDecision represents a user decision at a human gate.
// Action values: "approve", "skip", "quit", "retry".
type GateDecision struct {
	Action   string
	Feedback string
}

func (e *GateDecision) Error() string {
	return fmt.Sprintf("gate: %s", e.Action)
}
