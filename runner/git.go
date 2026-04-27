package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/bmad-ralph/bmad-ralph/config"
)

// GitClient abstracts git operations for the runner.
// Consumer-side interface per naming convention (interfaces in consumer package).
type GitClient interface {
	HealthCheck(ctx context.Context) error
	HeadCommit(ctx context.Context) (string, error)
	RestoreClean(ctx context.Context) error
	DiffStats(ctx context.Context, before, after string) (*DiffStats, error)
	LogOneline(ctx context.Context, n int) ([]string, error)
	DirtyFiles(ctx context.Context) ([]string, error)
	AutoCommit(ctx context.Context, taskHash string) error
	EnsureTaskMarker(ctx context.Context, taskHash string) error
	// Story 29-4 (E-1b): stash dirty worktree before env-fix-task; pop after fix-task commit.
	Stash(ctx context.Context, message string) (stashRef string, err error)
	StashPop(ctx context.Context, stashRef string) error
	// Story 31-2 (Epic 31): list commit subjects tagged with the given task hash.
	// Returns up to N most-recent commit messages (newest first) whose subject
	// contains "[task:<taskHash>]" — same tag format used by AutoCommit and
	// EnsureTaskMarker. Empty result (no commits found) returns ([]string{}, nil),
	// not an error. Underlying git failures (repo missing, etc.) are wrapped with
	// "runner: git log for task ...: %w".
	LogForTask(ctx context.Context, taskHash string, n int) ([]string, error)
}

// Sentinel errors for git health check failures.
var (
	ErrDirtyTree       = errors.New("git: working tree is dirty")
	ErrDetachedHead    = errors.New("git: HEAD is detached")
	ErrMergeInProgress = errors.New("git: merge or rebase in progress")
)

// ExecGitClient implements GitClient (HealthCheck, HeadCommit, RestoreClean)
// by shelling out to the git binary. Dir is set to config.ProjectRoot by the caller.
//
// Story 32-0: external git invocations use RunCommandCapture so that stderr is
// preserved on failure and surfaced via WrapExecError; sentinel errors
// (ErrDirtyTree / ErrDetachedHead / ErrMergeInProgress) remain detectable via
// errors.Is because they are wrapped with %w on the sentinel itself.
type ExecGitClient struct {
	Dir string
}

// HealthCheck validates git repository health: not in merge/rebase, not detached
// HEAD, clean working tree. Checks are ordered most-specific-first so that a merge
// conflict returns ErrMergeInProgress rather than the less informative ErrDirtyTree.
func (e *ExecGitClient) HealthCheck(ctx context.Context) error {
	// Check for merge/rebase in progress (most specific — must precede dirty-tree check)
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--git-dir")
	cmd.Dir = e.Dir
	gitDirOut, stderr, _, err := RunCommandCapture(ctx, cmd)
	if err != nil {
		return WrapExecError("git health check", stderr, err)
	}
	gitDir := strings.TrimSpace(string(gitDirOut))
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(e.Dir, gitDir)
	}

	mergeIndicators := []string{
		filepath.Join(gitDir, "MERGE_HEAD"),
		filepath.Join(gitDir, "rebase-merge"),
		filepath.Join(gitDir, "rebase-apply"),
	}
	for _, indicator := range mergeIndicators {
		if _, err := os.Stat(indicator); err == nil {
			return fmt.Errorf("runner: git health check: %w", ErrMergeInProgress)
		}
	}

	// Check for detached HEAD. cmd.Run() — only exit code is meaningful, but stderr
	// is captured via RunCommandCapture so non-detached failures (permission,
	// repo broken) surface real text instead of bare exit status.
	cmd = exec.CommandContext(ctx, "git", "symbolic-ref", "-q", "HEAD")
	cmd.Dir = e.Dir
	_, stderr, _, err = RunCommandCapture(ctx, cmd)
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return fmt.Errorf("runner: git health check: %w", ErrDetachedHead)
		}
		return WrapExecError("git health check", stderr, err)
	}

	// Check for dirty working tree
	cmd = exec.CommandContext(ctx, "git", "status", "--porcelain")
	cmd.Dir = e.Dir
	output, stderr, _, err := RunCommandCapture(ctx, cmd)
	if err != nil {
		return WrapExecError("git health check", stderr, err)
	}
	if len(strings.TrimSpace(string(output))) > 0 {
		return fmt.Errorf("runner: git health check: %w", ErrDirtyTree)
	}

	return nil
}

// HeadCommit returns the full 40-char hex SHA of HEAD.
func (e *ExecGitClient) HeadCommit(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "HEAD")
	cmd.Dir = e.Dir
	output, stderr, _, err := RunCommandCapture(ctx, cmd)
	if err != nil {
		return "", WrapExecError("git head commit", stderr, err)
	}
	return strings.TrimSpace(string(output)), nil
}

// RestoreClean discards all uncommitted changes to tracked files via git checkout.
func (e *ExecGitClient) RestoreClean(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "git", "checkout", "--", ".")
	cmd.Dir = e.Dir
	_, stderr, _, err := RunCommandCapture(ctx, cmd)
	if err != nil {
		return WrapExecError("git restore clean", stderr, err)
	}
	return nil
}

// DiffStats returns file change statistics between two commits using git diff --numstat.
// Returns zero-value DiffStats when before == after (no git command executed).
// Returns error for empty inputs or git failures.
func (c *ExecGitClient) DiffStats(ctx context.Context, before, after string) (*DiffStats, error) {
	if before == "" || after == "" {
		return nil, fmt.Errorf("runner: diff stats: before and after SHAs must be non-empty")
	}
	if before == after {
		return &DiffStats{}, nil
	}

	cmd := exec.CommandContext(ctx, "git", "diff", "--numstat", before, after)
	cmd.Dir = c.Dir
	out, stderr, _, err := RunCommandCapture(ctx, cmd)
	if err != nil {
		return nil, WrapExecError("diff stats", stderr, err)
	}

	var stats DiffStats
	pkgSet := make(map[string]bool)
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for _, line := range lines {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		stats.FilesChanged++
		// Binary files show "-" for insertions/deletions in numstat
		if parts[0] != "-" {
			if ins, err := strconv.Atoi(parts[0]); err == nil {
				stats.Insertions += ins
			}
		}
		if parts[1] != "-" {
			if del, err := strconv.Atoi(parts[1]); err == nil {
				stats.Deletions += del
			}
		}
		dir := filepath.ToSlash(filepath.Dir(parts[2]))
		pkgSet[dir] = true
	}

	// Sort packages for deterministic output
	stats.Packages = make([]string, 0, len(pkgSet))
	for pkg := range pkgSet {
		stats.Packages = append(stats.Packages, pkg)
	}
	sort.Strings(stats.Packages)
	return &stats, nil
}

// DirtyFiles returns a list of dirty tracked files in the working tree.
// Untracked (??) and ignored (!!) files are excluded.
// Returns nil, nil when the working tree is clean (no dirty tracked files).
func (e *ExecGitClient) DirtyFiles(ctx context.Context) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", "status", "--porcelain")
	cmd.Dir = e.Dir
	output, stderr, _, err := RunCommandCapture(ctx, cmd)
	if err != nil {
		return nil, WrapExecError("git dirty files", stderr, err)
	}
	var dirty []string
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimRight(line, "\r\n")
		if line == "" || strings.TrimSpace(line) == "" {
			continue
		}
		// Skip untracked (??) and ignored (!!) entries.
		if strings.HasPrefix(line, "??") || strings.HasPrefix(line, "!!") {
			continue
		}
		// Extract filename: porcelain format is "XY filename" (2-char status + space + path).
		if len(line) > 3 {
			dirty = append(dirty, line[3:])
		}
	}
	return dirty, nil
}

// AutoCommit stages all tracked file changes and commits with a [task:<hash>] marker.
// Best-effort: returns error on failure but callers may log and continue.
func (e *ExecGitClient) AutoCommit(ctx context.Context, taskHash string) error {
	addCmd := exec.CommandContext(ctx, "git", "add", "-u")
	addCmd.Dir = e.Dir
	_, stderr, _, err := RunCommandCapture(ctx, addCmd)
	if err != nil {
		return WrapExecError("git auto-commit: add", stderr, err)
	}
	msg := fmt.Sprintf("[task:%s] orphaned review fixes", taskHash)
	commitCmd := exec.CommandContext(ctx, "git", "commit", "-m", msg)
	commitCmd.Dir = e.Dir
	_, stderr, _, err = RunCommandCapture(ctx, commitCmd)
	if err != nil {
		return WrapExecError("git auto-commit: commit", stderr, err)
	}
	return nil
}

// EnsureTaskMarker amends the last commit message to include [task:<hash>] if missing.
// No-op if the marker is already present. Best-effort: callers should log but not abort on error.
func (e *ExecGitClient) EnsureTaskMarker(ctx context.Context, taskHash string) error {
	marker := fmt.Sprintf("[task:%s]", taskHash)

	// Get current commit message.
	cmd := exec.CommandContext(ctx, "git", "log", "-1", "--format=%s")
	cmd.Dir = e.Dir
	out, stderr, _, err := RunCommandCapture(ctx, cmd)
	if err != nil {
		return WrapExecError("ensure task marker: read message", stderr, err)
	}
	subject := strings.TrimSpace(string(out))
	if strings.Contains(subject, marker) {
		return nil // marker already present
	}

	newSubject := subject + " " + marker
	amendCmd := exec.CommandContext(ctx, "git", "commit", "--amend", "-m", newSubject)
	amendCmd.Dir = e.Dir
	_, stderr, _, err = RunCommandCapture(ctx, amendCmd)
	if err != nil {
		return WrapExecError("ensure task marker: amend", stderr, err)
	}
	return nil
}

// LogOneline returns the last n commits as strings, one per commit.
// Each element contains the abbreviated hash plus the full commit message body
// (subject + body), separated by NUL byte across commits so multi-line bodies
// are preserved within a single element. Callers use strings.Contains to search
// for markers such as [task:<hash>] which appear in the commit body.
func (e *ExecGitClient) LogOneline(ctx context.Context, n int) ([]string, error) {
	// Use NUL as per-commit separator so multi-line bodies stay in one element.
	cmd := exec.CommandContext(ctx, "git", "log", "--format=%h %B%x00", fmt.Sprintf("-%d", n))
	cmd.Dir = e.Dir
	out, stderr, _, err := RunCommandCapture(ctx, cmd)
	if err != nil {
		return nil, WrapExecError("git log oneline", stderr, err)
	}
	if len(out) == 0 {
		return nil, nil
	}
	parts := strings.Split(string(out), "\x00")
	var lines []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			lines = append(lines, p)
		}
	}
	if len(lines) == 0 {
		return nil, nil
	}
	return lines, nil
}

// LogForTask returns up to n most-recent commit subjects whose message
// contains "[task:<taskHash>]" (Story 31-2 / Epic 31). Newest first, ordered
// by commit time as `git log` reports. Empty result is ([]string{}, nil) —
// missing history is not an error and callers (runDiagnosticAndRoute) treat
// LogForTask failures as graceful degradation, not fatal.
//
// Implementation note: --fixed-strings is essential because [ ] are
// regex-special characters. Without it, git log treats the marker as a regex
// and a typical 6-hex-char taskHash like "abcdef" would match unrelated
// substrings in commit messages. The tag format matches AutoCommit /
// EnsureTaskMarker, so commits written by those methods are reliably found.
func (e *ExecGitClient) LogForTask(ctx context.Context, taskHash string, n int) ([]string, error) {
	grep := fmt.Sprintf("[task:%s]", taskHash)
	cmd := exec.CommandContext(ctx, "git", "log",
		"--fixed-strings",
		"--grep", grep,
		"-n", fmt.Sprintf("%d", n),
		"--format=%s",
	)
	cmd.Dir = e.Dir
	out, stderr, _, err := RunCommandCapture(ctx, cmd)
	if err != nil {
		return nil, WrapExecError(fmt.Sprintf("git log for task %s", taskHash), stderr, err)
	}
	output := strings.TrimSpace(string(out))
	if output == "" {
		return []string{}, nil
	}
	return strings.Split(output, "\n"), nil
}

// Stash saves dirty worktree state to git stash with a marker message.
// Story 29-4 (E-1b): used before env-fix-task insertion to keep fix-task
// running on a clean worktree.
//
// Behavior:
//   - If `git status --porcelain` is empty (clean worktree), returns ("", nil) — no-op.
//   - Otherwise, runs `git stash push -m <message> --include-untracked`.
//   - Returns "stash@{0}" on success — a fresh stash always sits at the top of the stack.
//     Note: ralph is single-process; concurrent runs would race on this index but that
//     is out of scope here.
//   - On error, returns "" and a wrapped error.
//
// The --include-untracked flag ensures untracked files (e.g., new files Claude
// just created) are also stashed — without this they would conflict with the
// fix-task or remain in the worktree as garbage.
//
// Story 32-0: stderr from `git stash push` is captured via RunCommandCapture
// and surfaced through WrapExecError so callers see the actual git message
// (e.g., "pre-commit hook denied", "fatal: ...") instead of a bare "exit 1".
func (e *ExecGitClient) Stash(ctx context.Context, message string) (string, error) {
	statusCmd := exec.CommandContext(ctx, "git", "status", "--porcelain")
	statusCmd.Dir = e.Dir
	out, stderr, _, err := RunCommandCapture(ctx, statusCmd)
	if err != nil {
		return "", WrapExecError("git stash: status", stderr, err)
	}
	if len(strings.TrimSpace(string(out))) == 0 {
		return "", nil // clean worktree — no-op
	}

	pushCmd := exec.CommandContext(ctx, "git", "stash", "push", "-m", message, "--include-untracked")
	pushCmd.Dir = e.Dir
	_, stderr, _, err = RunCommandCapture(ctx, pushCmd)
	if err != nil {
		return "", WrapExecError("git stash: push", stderr, err)
	}

	// A fresh stash always sits at index 0 in the stash stack.
	return "stash@{0}", nil
}

// StashPop restores a stashed worktree state via `git stash pop <stashRef>`.
// Story 29-4 (E-1b): used after env-fix-task commit to restore in-flight
// changes that were stashed before the fix-task ran.
//
// Behavior:
//   - If stashRef is empty (no stash was made), returns nil — no-op.
//   - Otherwise, runs `git stash pop <stashRef>`.
//   - On merge conflict (stashed changes conflict with current worktree),
//     returns config.ErrStashPopConflict (wrapped via %w — caller halts task).
//   - On other errors, returns wrapped error.
//
// Detection of merge conflict: `git stash pop` exits non-zero with stderr
// containing "CONFLICT" or "Merge conflict" markers. Implementation detects
// via CombinedOutput substring match — robust across git versions.
//
// Story 32-0: CombinedOutput is intentionally retained here (substring match
// on combined stdout+stderr is the canonical detection pattern) — the
// RunCommandCapture migration in this story does not change this method.
func (e *ExecGitClient) StashPop(ctx context.Context, stashRef string) error {
	if stashRef == "" {
		return nil // no stash made, no-op
	}
	cmd := exec.CommandContext(ctx, "git", "stash", "pop", stashRef)
	cmd.Dir = e.Dir
	// CombinedOutput preserved — detection of CONFLICT keyword spans both
	// stdout and stderr depending on git version.
	var combinedBuf bytes.Buffer
	cmd.Stdout = &combinedBuf
	cmd.Stderr = &combinedBuf
	err := cmd.Run()
	if err == nil {
		return nil
	}
	combined := combinedBuf.String()
	if strings.Contains(combined, "CONFLICT") || strings.Contains(combined, "Merge conflict") {
		return fmt.Errorf("runner: git stash pop: %w: %s", config.ErrStashPopConflict, strings.TrimSpace(combined))
	}
	return fmt.Errorf("runner: git stash pop: %w", err)
}
