package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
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

// ErrInsertLineOutOfRange is returned when InsertSubtasks receives a parentLineNum
// outside the valid [1, len(lines)] range. Use errors.Is for detection.
var ErrInsertLineOutOfRange = errors.New("line out of range")

// ErrInsertNotOpenTask is returned when InsertSubtasks targets a line that does not
// match config.TaskOpenRegex (not an open task). Use errors.Is for detection.
var ErrInsertNotOpenTask = errors.New("line is not an open task")

// ErrInsertEmptySubtasks is returned when InsertSubtasks is called with a nil or
// empty subtasks slice. Use errors.Is for detection.
var ErrInsertEmptySubtasks = errors.New("subtasks slice is empty")

// ErrTaskMarkerNotFound is returned by FindTaskByMarker when no line in
// tasksFile contains the [task:<hash>] marker. Callers can detect via
// errors.Is(err, ErrTaskMarkerNotFound) to distinguish "task absent" from
// I/O failures (e.g., file unreadable). Story 32-2b.
var ErrTaskMarkerNotFound = errors.New("runner: task marker not found in file")

// decomposedMarkerRE matches the "[DECOMPOSED from <hash> depth=<N>]" marker in a task
// text. The hash is 12 hex characters (sha256 prefix). Depth is a non-negative integer.
// Captures: [1] = hash, [2] = depth.
var decomposedMarkerRE = regexp.MustCompile(`\[DECOMPOSED from ([0-9a-f]{12}) depth=(\d+)\]`)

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
	// Depth is the recursion depth of a decomposed subtask. 0 = root (no marker).
	// Parsed from the "[DECOMPOSED from HASH depth=N]" marker inserted by InsertSubtasks.
	// A subtask produced from a parent at depth N has Depth=N+1 — InsertSubtasks writes
	// `depth=<parent_depth+1>` into the marker (AC-D2.3, AC-D5.10).
	Depth int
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
				Depth:   extractDepthFromMarker(line),
			}
			result.OpenTasks = append(result.OpenTasks, entry)
		} else if config.TaskDoneRegex.MatchString(line) {
			entry := TaskEntry{
				LineNum: lineNum,
				Text:    line,
				HasGate: config.GateTagRegex.MatchString(line),
				EpicID:  extractEpicIDFromSource(lines, i),
				Depth:   extractDepthFromMarker(line),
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

// FindTaskByMarker scans tasksFile and returns the first line whose text
// contains the substring "[task:<taskHash>]". Story 32-2b: used by envRecovery
// as a fallback when InsertTaskBefore text-match fails because handleEpicRegen
// rewrote the task text between attempts. The marker is stable across regen
// because handleEpicRegen injects [task:OriginalHash] into every regenerated
// task body (see injectTaskMarker in escalation.go).
//
// Returns:
//   - lineNumber: 1-based line number in the file where the marker is found
//   - taskText:   matched line content WITHOUT "- [ ] " / "- [x] " prefix and
//     stripped of surrounding whitespace — suitable for re-passing into
//     InsertTaskBefore which adds the prefix internally (see scan.go:190-191).
//     Passing the raw line back into InsertTaskBefore would produce a doubled
//     "- [ ] - [ ] ..." search string and miss.
//   - err: ErrTaskMarkerNotFound (sentinel, wrappable via errors.Is) when no
//     line matches OR when taskHash is empty (defensive guard); other errors
//     wrap os.ReadFile failures.
//
// Search semantics: substring match via strings.Contains; first hit wins. When
// handleEpicRegen has injected the same marker into multiple regenerated lines
// (1→N split), the first occurrence is sufficient for envRecovery's
// "insert-before-any-task-in-this-group" use case.
func FindTaskByMarker(tasksFile, taskHash string) (int, string, error) {
	if taskHash == "" {
		return 0, "", fmt.Errorf("runner: find task by marker: empty hash: %w", ErrTaskMarkerNotFound)
	}

	content, err := os.ReadFile(tasksFile)
	if err != nil {
		return 0, "", fmt.Errorf("runner: find task by marker: read: %w", err)
	}

	marker := "[task:" + taskHash + "]"
	lines := strings.Split(string(content), "\n")
	for i, line := range lines {
		if !strings.Contains(line, marker) {
			continue
		}
		// Strip indent + "- [ ] " / "- [x] " prefix so callers can pass the
		// returned text into InsertTaskBefore which adds its own prefix.
		stripped := strings.TrimLeft(line, " \t")
		stripped = strings.TrimPrefix(stripped, "- [ ] ")
		stripped = strings.TrimPrefix(stripped, "- [x] ")
		return i + 1, strings.TrimRight(stripped, "\r"), nil
	}

	return 0, "", fmt.Errorf("runner: find task by marker: %s: %w", marker, ErrTaskMarkerNotFound)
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

// extractDepthFromMarker parses the `[DECOMPOSED from HASH depth=N]` marker from a task
// line and returns N. Returns 0 when the marker is absent or malformed — a root task
// (no marker) is at depth 0 by definition (AC-D2.3).
//
// The marker is written by InsertSubtasks with the child's own depth (parent.Depth+1),
// so reading it back yields the correct Depth for that subtask directly.
func extractDepthFromMarker(line string) int {
	m := decomposedMarkerRE.FindStringSubmatch(line)
	if m == nil {
		return 0
	}
	// m[2] is guaranteed numeric by the regex; ignore the edge case of overflow —
	// depth in practice is bounded by cfg.MaxDecomposeDepth ≤ 5 (config.Validate).
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return 0
	}
	return n
}

// SubtaskDepth computes the depth that InsertSubtasks writes into the marker for a
// child produced from a parent at parentDepth. Kept as a tiny helper so tests and
// handleDecompose can refer to the same rule.
func SubtaskDepth(parentDepth int) int {
	return parentDepth + 1
}

// extractDecomposedFrom parses the parent-hash portion of the `[DECOMPOSED from HASH depth=N]`
// marker and returns HASH. Returns "" when the marker is absent (root task). Used by
// the execute() loop to populate TaskEscalation.DecomposedFrom for telemetry (AC-D2.2).
func extractDecomposedFrom(line string) string {
	m := decomposedMarkerRE.FindStringSubmatch(line)
	if m == nil {
		return ""
	}
	return m[1]
}

// decomposeHash returns the 12-hex-character sha256 prefix used inside the
// `[DECOMPOSED from HASH ...]` marker. Deterministic: same parent text → same hash.
// Matches the pattern used by RewriteTask for task-originals backup filenames.
func decomposeHash(parentText string) string {
	sum := sha256.Sum256([]byte(parentText))
	return hex.EncodeToString(sum[:6]) // 12 hex characters
}

// InsertSubtasks replaces the open task on parentLineNum (1-based) in tasksFile with
// one line per subtask, preserving the parent's indentation. Each inserted line has
// the form:
//
//	<indent>- [ ] [DECOMPOSED from <sha256_hex_12> depth=<parentDepth+1>] <subtask.Text>
//
// Where <sha256_hex_12> is the first 12 hex characters of sha256(parent.Text) — the
// marker lets crash-recovery ScanTasks set TaskEntry.Depth correctly (AC-D5.10) and
// identify which subtasks descend from which parent.
//
// Atomicity (AC-D2.1): the new content is written to tasksFile+".tmp" first, then
// renamed over tasksFile. A write failure on the temp file aborts before touching
// the original. The temp file is removed on rename failure to avoid leaving residue.
//
// Errors returned (all wrapped `runner: insert subtasks: ...: %w`):
//   - ErrInsertEmptySubtasks: subtasks slice is nil/empty.
//   - ErrInsertLineOutOfRange: parentLineNum outside [1, len(lines)].
//   - ErrInsertNotOpenTask: line at parentLineNum is not an open task.
//   - Other: file I/O failures (read/write/rename).
//
// parentDepth must be the Depth of the task being replaced (0 for a root task). Each
// inserted subtask stores depth=parentDepth+1 in its marker, so a subsequent ScanTasks
// returns TaskEntry.Depth = parent.Depth + 1 for each child (AC-D5.10).
func InsertSubtasks(tasksFile string, parentLineNum int, parentDepth int, subtasks []Subtask) error {
	if len(subtasks) == 0 {
		return fmt.Errorf("runner: insert subtasks: %w", ErrInsertEmptySubtasks)
	}

	content, err := os.ReadFile(tasksFile)
	if err != nil {
		return fmt.Errorf("runner: insert subtasks: read: %w", err)
	}

	lines := strings.Split(string(content), "\n")
	if parentLineNum < 1 || parentLineNum > len(lines) {
		return fmt.Errorf("runner: insert subtasks: line %d (file has %d lines): %w", parentLineNum, len(lines), ErrInsertLineOutOfRange)
	}
	idx := parentLineNum - 1

	if !config.TaskOpenRegex.MatchString(lines[idx]) {
		return fmt.Errorf("runner: insert subtasks: line %d %q: %w", parentLineNum, lines[idx], ErrInsertNotOpenTask)
	}

	trimmed := strings.TrimLeft(lines[idx], " \t")
	indent := lines[idx][:len(lines[idx])-len(trimmed)]

	// Derive the hash from the parent text portion (after indent).
	parentText := trimmed
	hash := decomposeHash(parentText)
	childDepth := SubtaskDepth(parentDepth)

	// Normalize newlines in each subtask.Text — invariants enforced by ValidateDecomposition
	// should prevent newlines, but callers may not validate; be defensive.
	lineEndingCollapser := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")
	subtaskLines := make([]string, 0, len(subtasks))
	for _, s := range subtasks {
		text := lineEndingCollapser.Replace(strings.TrimSpace(s.Text))
		subtaskLines = append(subtaskLines, fmt.Sprintf("%s- [ ] [DECOMPOSED from %s depth=%d] %s", indent, hash, childDepth, text))
	}

	// Splice: lines[:idx] + subtaskLines + lines[idx+1:]
	updated := make([]string, 0, len(lines)-1+len(subtaskLines))
	updated = append(updated, lines[:idx]...)
	updated = append(updated, subtaskLines...)
	updated = append(updated, lines[idx+1:]...)

	// Atomic write: temp-file-then-rename. Lives in the same directory so os.Rename
	// is a single filesystem operation (MoveFileEx MOVEFILE_REPLACE_EXISTING on Windows).
	tmpPath := tasksFile + ".tmp"
	if writeErr := os.WriteFile(tmpPath, []byte(strings.Join(updated, "\n")), 0644); writeErr != nil {
		return fmt.Errorf("runner: insert subtasks: write tmp: %w", writeErr)
	}
	if renameErr := os.Rename(tmpPath, tasksFile); renameErr != nil {
		// Best effort cleanup; ignore the removal error since the rename error is
		// what the caller needs to diagnose.
		_ = os.Remove(tmpPath)
		return fmt.Errorf("runner: insert subtasks: rename: %w", renameErr)
	}
	return nil
}
