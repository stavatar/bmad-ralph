package runner

import (
	"fmt"
	"os"
	"strings"

	"github.com/bmad-ralph/bmad-ralph/config"
)

// TaskEntry represents a single task line from sprint-tasks.md.
type TaskEntry struct {
	LineNum int
	Text    string
	HasGate bool
}

// ScanResult holds the parsed task state from sprint-tasks.md.
type ScanResult struct {
	OpenTasks []TaskEntry
	DoneTasks []TaskEntry
}

// HasOpenTasks reports whether any open tasks were found.
func (r ScanResult) HasOpenTasks() bool {
	return len(r.OpenTasks) > 0
}

// HasDoneTasks reports whether any completed tasks were found.
func (r ScanResult) HasDoneTasks() bool {
	return len(r.DoneTasks) > 0
}

// HasAnyTasks reports whether any tasks (open or done) were found.
func (r ScanResult) HasAnyTasks() bool {
	return r.HasOpenTasks() || r.HasDoneTasks()
}

// ScanTasks parses sprint-tasks.md content and returns structured task state.
// It uses config.TaskOpenRegex, config.TaskDoneRegex, and config.GateTagRegex
// for matching — no hardcoded marker strings.
func ScanTasks(content string) (ScanResult, error) {
	var result ScanResult

	lines := strings.Split(content, "\n")
	for i, line := range lines {
		lineNum := i + 1 // 1-based line numbers

		if config.TaskOpenRegex.MatchString(line) {
			entry := TaskEntry{
				LineNum: lineNum,
				Text:    line,
				HasGate: config.GateTagRegex.MatchString(line),
			}
			result.OpenTasks = append(result.OpenTasks, entry)
		} else if config.TaskDoneRegex.MatchString(line) {
			entry := TaskEntry{
				LineNum: lineNum,
				Text:    line,
				HasGate: config.GateTagRegex.MatchString(line),
			}
			result.DoneTasks = append(result.DoneTasks, entry)
		}
	}

	if !result.HasAnyTasks() {
		return ScanResult{}, fmt.Errorf("runner: scan tasks: %w", config.ErrNoTasks)
	}

	return result, nil
}

// HasSkipReview reports whether task text contains the [skip-review] marker
// indicating review should be skipped. Case-sensitive match (marker is machine-generated).
func HasSkipReview(taskText string) bool {
	return strings.Contains(taskText, skipReviewMarker)
}

// InsertTaskBefore reads tasksFile, inserts "- [ ] newTask" on the line immediately
// above the first occurrence of "- [ ] beforeTask" (or "- [x] beforeTask"), and writes
// the file back. Preserves the indentation of the target line.
// Returns error if beforeTask is not found or on file I/O failure.
func InsertTaskBefore(tasksFile, beforeTask, newTask string) error {
	content, err := os.ReadFile(tasksFile)
	if err != nil {
		return fmt.Errorf("runner: insert task: read: %w", err)
	}

	lines := strings.Split(string(content), "\n")
	searchOpen := "- [ ] " + beforeTask
	searchDone := "- [x] " + beforeTask

	insertIdx := -1
	indent := ""
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if strings.Contains(trimmed, searchOpen) || strings.Contains(trimmed, searchDone) {
			insertIdx = i
			indent = line[:len(line)-len(trimmed)]
			break
		}
	}

	if insertIdx == -1 {
		return fmt.Errorf("runner: insert task: task not found in file")
	}

	newLine := indent + "- [ ] " + newTask
	// Insert newLine before insertIdx.
	updated := make([]string, 0, len(lines)+1)
	updated = append(updated, lines[:insertIdx]...)
	updated = append(updated, newLine)
	updated = append(updated, lines[insertIdx:]...)

	if err := os.WriteFile(tasksFile, []byte(strings.Join(updated, "\n")), 0644); err != nil {
		return fmt.Errorf("runner: insert task: write: %w", err)
	}

	return nil
}

// ReplaceTask replaces an open task line in tasksFile with a rewritten version.
// Searches for "- [ ] <oldText>" and replaces first match with "- [ ] [REWRITTEN] <newText>".
// Returns error if the old task is not found or if file I/O fails.
func ReplaceTask(tasksFile, oldText, newText string) error {
	content, err := os.ReadFile(tasksFile)
	if err != nil {
		return fmt.Errorf("runner: replace task: read: %w", err)
	}

	search := "- [ ] " + oldText
	replacement := "- [ ] [REWRITTEN] " + newText
	updated := strings.Replace(string(content), search, replacement, 1)

	if updated == string(content) {
		return fmt.Errorf("runner: replace task: task not found in file")
	}

	if err := os.WriteFile(tasksFile, []byte(updated), 0644); err != nil {
		return fmt.Errorf("runner: replace task: write: %w", err)
	}

	return nil
}
