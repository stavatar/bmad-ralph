package runner

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/bmad-ralph/bmad-ralph/config"
)

// ErrReplaceLineOutOfRange is returned when ReplaceTaskByLine receives a lineNum
// outside the valid [1, len(lines)] range. Use errors.Is for detection.
var ErrReplaceLineOutOfRange = errors.New("line out of range")

// ErrReplaceNotOpenTask is returned when ReplaceTaskByLine targets a line that
// does not match config.TaskOpenRegex (e.g., a done task, header, blank line).
// This defends against off-by-one errors and sprint-tasks.md modifications
// between scan and replace. Use errors.Is for detection.
var ErrReplaceNotOpenTask = errors.New("line is not an open task")

// sourceRE matches BMAD "source: epic-N-name.md#section" annotation lines
// (case-insensitive, allows leading whitespace). Captures the source path token.
var sourceRE = regexp.MustCompile(`(?i)^\s*source:\s*(\S+)`)

// epicStemRE matches the epic filename stem at the start of a source path.
// Accepts two formats:
//   - BMAD numbered epics: `epic-9-import`, `epic-10-foo_bar`
//   - Flat plan references: `epic-plan` (Opus 4.7+ planner generates `source: epic-plan.md#section`)
//
// First char after `epic-` may be digit or letter; remainder allows alphanumeric,
// underscore, hyphen. Rejects bare `epic-` (empty tail) and non-epic paths.
var epicStemRE = regexp.MustCompile(`^(epic-[a-zA-Z0-9][a-zA-Z0-9_-]*)`)

// sourceLookaheadLines bounds how far below a task ScanTasks scans for a `source:`
// annotation. BMAD sprint-tasks.md typically puts source on the very next line,
// sometimes after 1-2 description lines. 5 is conservative; bump to 8 if needed.
const sourceLookaheadLines = 5

// TaskEntry represents a single task line from sprint-tasks.md.
type TaskEntry struct {
	LineNum int
	Text    string
	HasGate bool
	// EpicID is the epic filename stem parsed from a nearby `source:` annotation.
	// Supports two formats:
	//   - BMAD: `source: epic-9-import.md#import-service` → "epic-9-import"
	//   - Flat: `source: epic-plan.md#foundation` → "epic-plan"
	// Empty when no source found within sourceLookaheadLines below the task, or when
	// the next task/done line comes first (that source belongs to the next task).
	EpicID string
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
//
// Each TaskEntry.EpicID is populated from a nearby `source: epic-N-name.md#section`
// annotation within sourceLookaheadLines below the task (BMAD format). Scan stops
// when the next task line is reached (source belongs to that next task).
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
				EpicID:  extractEpicIDFromSource(lines, i),
			}
			result.OpenTasks = append(result.OpenTasks, entry)
		} else if config.TaskDoneRegex.MatchString(line) {
			entry := TaskEntry{
				LineNum: lineNum,
				Text:    line,
				HasGate: config.GateTagRegex.MatchString(line),
				EpicID:  extractEpicIDFromSource(lines, i),
			}
			result.DoneTasks = append(result.DoneTasks, entry)
		}
	}

	if !result.HasAnyTasks() {
		return ScanResult{}, fmt.Errorf("runner: scan tasks: %w", config.ErrNoTasks)
	}

	return result, nil
}

// extractEpicIDFromSource scans up to sourceLookaheadLines below taskIdx looking for
// a `source: epic-N-name.md#section` line and returns the epic filename stem
// (e.g. "epic-9-import"). Returns "" when:
//   - no source line is found within the lookahead window
//   - another task (open or done) appears first (that source belongs to the next task)
//   - the source path does not match the epic-N-... pattern
func extractEpicIDFromSource(lines []string, taskIdx int) string {
	end := taskIdx + 1 + sourceLookaheadLines
	if end > len(lines) {
		end = len(lines)
	}
	for i := taskIdx + 1; i < end; i++ {
		// Next task encountered → its source, not ours.
		if config.TaskOpenRegex.MatchString(lines[i]) || config.TaskDoneRegex.MatchString(lines[i]) {
			return ""
		}
		m := sourceRE.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		// Strip "#fragment" and trailing ".md".
		path := strings.SplitN(m[1], "#", 2)[0]
		path = strings.TrimSuffix(path, ".md")
		if stem := epicStemRE.FindString(path); stem != "" {
			return stem
		}
	}
	return ""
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
//
// DEPRECATED: prefer ReplaceTaskByLine — it avoids the double-prefix bug (caller
// passes full task.Text with "- [ ] " prefix, this function adds another one)
// and is robust to sprint-tasks.md modifications between scan and replace.
// Kept for crash-recovery fallback in handleRewrite when CurrentTaskLineNum == 0
// after restore from escalation-state.json (LineNum has json:"-" tag).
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

// ReplaceTaskByLine replaces the open task on line `lineNum` (1-based) in tasksFile
// with "- [ ] [REWRITTEN] <newText>", preserving the original line's indentation.
//
// Compared to ReplaceTask, this function is robust to:
//   - TypeScript/Go generics or any special characters in task text
//   - sprint-tasks.md modifications between scan and replace (executor may edit)
//   - Double-prefix bug (caller's task.Text already contains "- [ ] " prefix)
//
// Returns error on:
//   - file read/write failure (wrapped with "runner: replace task by line: read/write:")
//   - lineNum out of [1, len(lines)] range
//   - line at lineNum does not match config.TaskOpenRegex (not an open task —
//     defends against off-by-one and file modifications).
//
// newText is trimmed and internal newlines replaced with spaces (a task is a single line).
func ReplaceTaskByLine(tasksFile string, lineNum int, newText string) error {
	content, err := os.ReadFile(tasksFile)
	if err != nil {
		return fmt.Errorf("runner: replace task by line: read: %w", err)
	}

	lines := strings.Split(string(content), "\n")
	if lineNum < 1 || lineNum > len(lines) {
		return fmt.Errorf("runner: replace task by line: line %d (file has %d lines): %w", lineNum, len(lines), ErrReplaceLineOutOfRange)
	}
	idx := lineNum - 1

	if !config.TaskOpenRegex.MatchString(lines[idx]) {
		return fmt.Errorf("runner: replace task by line: line %d %q: %w", lineNum, lines[idx], ErrReplaceNotOpenTask)
	}

	trimmed := strings.TrimLeft(lines[idx], " \t")
	indent := lines[idx][:len(lines[idx])-len(trimmed)]

	// A task must be a single line. Normalize any line-ending flavor in newText
	// (LF, CRLF, CR) to spaces; a trailing \r after TrimSpace is rare but possible.
	lineEndingCollapser := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")
	normalized := lineEndingCollapser.Replace(strings.TrimSpace(newText))

	lines[idx] = indent + "- [ ] [REWRITTEN] " + normalized

	if err := os.WriteFile(tasksFile, []byte(strings.Join(lines, "\n")), 0644); err != nil {
		return fmt.Errorf("runner: replace task by line: write: %w", err)
	}

	return nil
}
