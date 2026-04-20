package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/bmad-ralph/bmad-ralph/config"
)

// isRalphManagedFile returns true for files that ralph modifies during normal
// operation and should not block reconciliation of completed tasks.
func isRalphManagedFile(path string) bool {
	if strings.HasPrefix(path, ".ralph/") || strings.HasPrefix(path, ".ralph\\") {
		return true
	}
	base := filepath.Base(path)
	switch base {
	case "LEARNINGS.md", "LEARNINGS.md.bak", "LEARNINGS.md.bak.1",
		"review-findings.md", "sprint-tasks.md":
		return true
	}
	return false
}

// TaskHash returns the first 6 hex characters of the SHA-256 hash of the task description.
// The description is extracted by stripping "- [ ] " or "- [x] " prefix from taskText.
// Returns lowercase hex string of length 6.
func TaskHash(taskText string) string {
	desc := strings.TrimPrefix(taskText, "- [ ] ")
	desc = strings.TrimPrefix(desc, "- [x] ")
	h := sha256.Sum256([]byte(desc))
	return hex.EncodeToString(h[:])[:6]
}

// PreFlightCheck checks if a task was already completed by searching recent git log
// for a commit with [task:<hash>] marker. If found and no review-findings.md exists,
// returns skip=true. Errors are logged but not propagated (best-effort).
//
// NOTE: no RunLogger available in standalone functions — using stdlib log.
func PreFlightCheck(ctx context.Context, git GitClient, taskText, projectRoot string) (skip bool, reason string) {
	hash := TaskHash(taskText)
	marker := fmt.Sprintf("[task:%s]", hash)

	lines, err := git.LogOneline(ctx, 20)
	if err != nil {
		log.Printf("WARN: pre-flight git log failed: %v", err)
		return false, "git log error, proceeding"
	}

	found := false
	var matchedSHA string
	for _, line := range lines {
		if strings.Contains(line, marker) {
			found = true
			// Extract abbreviated SHA (first word of the log line).
			if parts := strings.SplitN(line, " ", 2); len(parts) > 0 {
				matchedSHA = parts[0]
			}
			break
		}
	}

	if !found {
		return false, fmt.Sprintf("no matching commit for %s", marker)
	}

	// Reject empty commits (--allow-empty marker commits with no file changes).
	// Pre-flight should only skip execute when real work was committed; an empty
	// commit bypasses execute but leaves review with nothing to verify — causing
	// an infinite "review session produced no output" loop.
	if matchedSHA != "" {
		// DiffStats errors (e.g., initial commit without parent, or git failure) are
		// treated as "non-empty" — fail-open: only an explicit FilesChanged==0 triggers
		// re-execute. This prevents false positives on the very first commit in a repo.
		stats, statErr := git.DiffStats(ctx, matchedSHA+"~1", matchedSHA)
		if statErr == nil && stats != nil && stats.FilesChanged == 0 {
			return false, fmt.Sprintf("commit %s has no file changes (empty commit), re-running execute", matchedSHA)
		}
	}

	// Commit found — check for pending review findings
	findingsPath := filepath.Join(projectRoot, "review-findings.md")
	info, err := os.Stat(findingsPath)
	if err == nil && info.Size() > 0 {
		return false, fmt.Sprintf("commit found but findings exist (%s)", findingsPath)
	}

	// Check for dirty working tree — but ignore ralph-managed files
	// (LEARNINGS.md, .ralph/, review-findings.md, sprint-tasks.md) which are
	// always dirty during normal operation.
	dirty, dirtyErr := git.DirtyFiles(ctx)
	if dirtyErr != nil {
		log.Printf("WARN: pre-flight dirty check failed: %v", dirtyErr)
		return false, fmt.Sprintf("commit found, dirty check failed: %v", dirtyErr)
	}
	projectDirty := 0
	for _, f := range dirty {
		if isRalphManagedFile(f) {
			continue
		}
		projectDirty++
	}
	if projectDirty > 0 {
		return false, fmt.Sprintf("commit found but working tree dirty (%d project files)", projectDirty)
	}

	return true, fmt.Sprintf("commit found, no findings (%s)", marker)
}

// taskHashCommitted reports whether a commit with [task:<hash>] marker exists
// in the recent git log for the given task text. Used to detect the
// "already committed but reviewer hallucinating" state in the runner.
// Errors from git are treated as "not found" (best-effort).
func taskHashCommitted(ctx context.Context, git GitClient, taskText string) bool {
	marker := fmt.Sprintf("[task:%s]", TaskHash(taskText))
	lines, err := git.LogOneline(ctx, 50)
	if err != nil {
		return false
	}
	for _, line := range lines {
		if strings.Contains(line, marker) {
			return true
		}
	}
	return false
}

// StripTaskFeedback removes all "  > USER FEEDBACK:" lines belonging to the task
// matching taskDesc in tasksFile. Lines are removed only within the task's
// indented block — stops at the next non-indented line.
// Best-effort: errors are returned but callers may ignore them.
func StripTaskFeedback(tasksFile, taskDesc string) error {
	content, err := os.ReadFile(tasksFile)
	if err != nil {
		return fmt.Errorf("runner: strip feedback: %w", err)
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
		return nil // task not found — nothing to strip
	}

	// Collect indices of feedback lines immediately following the task.
	var toRemove []int
	for i := taskIdx + 1; i < len(lines); i++ {
		line := lines[i]
		if len(line) == 0 {
			break // blank line ends the task block
		}
		if line[0] != ' ' && line[0] != '\t' {
			break // next task / section
		}
		if strings.Contains(line, config.FeedbackPrefix) {
			toRemove = append(toRemove, i)
		}
	}
	if len(toRemove) == 0 {
		return nil
	}

	remove := make(map[int]bool, len(toRemove))
	for _, idx := range toRemove {
		remove[idx] = true
	}
	filtered := lines[:0:0]
	for i, line := range lines {
		if !remove[i] {
			filtered = append(filtered, line)
		}
	}
	return os.WriteFile(tasksFile, []byte(strings.Join(filtered, "\n")), 0644)
}

// ReconcileOnStartup logs which open tasks already have commits in git history.
// Does NOT mark tasks [x] — that's review's job. The execute loop uses
// PreFlightCheck to skip execute and go directly to review for these tasks.
// Best-effort: errors are logged but do not abort the run.
func ReconcileOnStartup(ctx context.Context, git GitClient, tasksFile, projectRoot string) {
	content, err := os.ReadFile(tasksFile)
	if err != nil {
		return
	}
	result, err := ScanTasks(string(content))
	if err != nil {
		return
	}
	for _, task := range result.OpenTasks {
		skip, reason := PreFlightCheck(ctx, git, task.Text, projectRoot)
		if !skip {
			continue
		}
		_ = StripTaskFeedback(tasksFile, taskDescription(task.Text))
		desc := taskDescription(task.Text)
		log.Printf("INFO: reconcile: task has commit, will skip to review: %s (%s)", desc[:min(40, len(desc))], reason)
	}
}

// SmartMergeStatus preserves [x] status from oldContent when regenerating sprint-tasks.md.
// Tasks are matched by TaskHash. Non-task lines in newContent pass through unchanged.
// Only top-level tasks (non-indented) are matched; nested subtasks are not supported.
// Returns newContent unmodified if oldContent is empty.
func SmartMergeStatus(oldContent, newContent string) string {
	if oldContent == "" {
		return newContent
	}

	// Build map of done task hashes from old content.
	doneHashes := map[string]bool{}
	for _, line := range strings.Split(oldContent, "\n") {
		if strings.HasPrefix(line, config.TaskDone+" ") {
			h := TaskHash(line)
			doneHashes[h] = true
		}
	}

	// Process new content: transfer [x] where hash matches.
	var result []string
	for _, line := range strings.Split(newContent, "\n") {
		if strings.HasPrefix(line, config.TaskOpen+" ") {
			h := TaskHash(line)
			if doneHashes[h] {
				line = strings.Replace(line, config.TaskOpen, config.TaskDone, 1)
			}
		}
		result = append(result, line)
	}

	return strings.Join(result, "\n")
}
