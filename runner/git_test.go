package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bmad-ralph/bmad-ralph/config"
)

// runGit executes a git command in dir with deterministic author/committer env vars.
// Returns trimmed stdout. Calls t.Fatalf on failure.
func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test",
		"GIT_AUTHOR_EMAIL=test@test.com",
		"GIT_COMMITTER_NAME=test",
		"GIT_COMMITTER_EMAIL=test@test.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// initGitRepo creates a temporary git repo with an initial commit.
func initGitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not in PATH")
	}
	dir := t.TempDir()
	runGit(t, dir, "init")
	runGit(t, dir, "config", "user.email", "test@test.com")
	runGit(t, dir, "config", "user.name", "test")

	// Create initial commit
	readme := filepath.Join(dir, "README.md")
	if err := os.WriteFile(readme, []byte("init\n"), 0644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, dir, "add", "README.md")
	runGit(t, dir, "commit", "-m", "initial commit")

	return dir
}

func TestExecGitClient_HealthCheck_CleanRepo(t *testing.T) {
	dir := initGitRepo(t)
	client := &ExecGitClient{Dir: dir}

	err := client.HealthCheck(context.Background())
	if err != nil {
		t.Fatalf("HealthCheck on clean repo: want nil, got %v", err)
	}
}

func TestExecGitClient_HealthCheck_DirtyTree(t *testing.T) {
	dir := initGitRepo(t)

	// Create uncommitted file
	if err := os.WriteFile(filepath.Join(dir, "dirty.txt"), []byte("dirty\n"), 0644); err != nil {
		t.Fatalf("write dirty file: %v", err)
	}

	client := &ExecGitClient{Dir: dir}
	err := client.HealthCheck(context.Background())
	if err == nil {
		t.Fatal("HealthCheck on dirty tree: want error, got nil")
	}
	if !errors.Is(err, ErrDirtyTree) {
		t.Errorf("errors.Is(err, ErrDirtyTree): want true, got false; err = %v", err)
	}
	if !strings.Contains(err.Error(), "dirty") {
		t.Errorf("error message: want 'dirty', got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "runner: git health check:") {
		t.Errorf("error prefix: want 'runner: git health check:', got %q", err.Error())
	}
}

func TestExecGitClient_HealthCheck_DetachedHead(t *testing.T) {
	dir := initGitRepo(t)

	// Create second commit
	if err := os.WriteFile(filepath.Join(dir, "second.txt"), []byte("second\n"), 0644); err != nil {
		t.Fatalf("write second file: %v", err)
	}
	runGit(t, dir, "add", "second.txt")
	runGit(t, dir, "commit", "-m", "second commit")

	// Get first commit SHA and checkout to detach HEAD
	firstSHA := runGit(t, dir, "rev-parse", "HEAD~1")
	runGit(t, dir, "checkout", firstSHA)

	client := &ExecGitClient{Dir: dir}
	err := client.HealthCheck(context.Background())
	if err == nil {
		t.Fatal("HealthCheck on detached HEAD: want error, got nil")
	}
	if !errors.Is(err, ErrDetachedHead) {
		t.Errorf("errors.Is(err, ErrDetachedHead): want true, got false; err = %v", err)
	}
	if !strings.Contains(err.Error(), "detached") {
		t.Errorf("error message: want 'detached', got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "runner: git health check:") {
		t.Errorf("error prefix: want 'runner: git health check:', got %q", err.Error())
	}
}

func TestExecGitClient_HealthCheck_MergeInProgress(t *testing.T) {
	dir := initGitRepo(t)

	// Get actual default branch name (may be "master" or "main")
	defaultBranch := runGit(t, dir, "rev-parse", "--abbrev-ref", "HEAD")

	// Create conflicting branches
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("main content\n"), 0644); err != nil {
		t.Fatalf("write main README: %v", err)
	}
	runGit(t, dir, "add", "README.md")
	runGit(t, dir, "commit", "-m", "main change")

	// Create and switch to feature branch
	runGit(t, dir, "checkout", "-b", "feature")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("feature content\n"), 0644); err != nil {
		t.Fatalf("write feature README: %v", err)
	}
	runGit(t, dir, "add", "README.md")
	runGit(t, dir, "commit", "-m", "feature change")

	// Go back to default branch and make conflicting change
	runGit(t, dir, "checkout", defaultBranch)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("conflicting main\n"), 0644); err != nil {
		t.Fatalf("write conflicting README: %v", err)
	}
	runGit(t, dir, "add", "README.md")
	runGit(t, dir, "commit", "-m", "conflicting main change")

	// Attempt merge — should fail with conflict
	mergeCmd := exec.Command("git", "merge", "feature")
	mergeCmd.Dir = dir
	mergeCmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test",
		"GIT_AUTHOR_EMAIL=test@test.com",
		"GIT_COMMITTER_NAME=test",
		"GIT_COMMITTER_EMAIL=test@test.com",
	)
	mergeOut, mergeErr := mergeCmd.CombinedOutput()
	if mergeErr == nil {
		t.Skipf("merge did not produce conflict (auto-merged); output: %s", mergeOut)
	}

	client := &ExecGitClient{Dir: dir}
	err := client.HealthCheck(context.Background())
	if err == nil {
		t.Fatal("HealthCheck during merge: want error, got nil")
	}
	if !errors.Is(err, ErrMergeInProgress) {
		t.Errorf("errors.Is(err, ErrMergeInProgress): want true, got false; err = %v", err)
	}
	if !strings.Contains(err.Error(), "merge") {
		t.Errorf("error message: want 'merge', got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "runner: git health check:") {
		t.Errorf("error prefix: want 'runner: git health check:', got %q", err.Error())
	}
}

func TestExecGitClient_HealthCheck_RebaseInProgress(t *testing.T) {
	dir := initGitRepo(t)

	// Create rebase-merge indicator directly in .git dir to simulate rebase state.
	// This avoids fragile real-rebase setup while exercising the rebase-merge code path.
	gitDir := filepath.Join(dir, ".git", "rebase-merge")
	if err := os.MkdirAll(gitDir, 0755); err != nil {
		t.Fatalf("create rebase-merge dir: %v", err)
	}

	client := &ExecGitClient{Dir: dir}
	err := client.HealthCheck(context.Background())
	if err == nil {
		t.Fatal("HealthCheck during rebase: want error, got nil")
	}
	if !errors.Is(err, ErrMergeInProgress) {
		t.Errorf("errors.Is(err, ErrMergeInProgress): want true, got false; err = %v", err)
	}
	if !strings.Contains(err.Error(), "merge or rebase") {
		t.Errorf("error message: want 'merge or rebase', got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "runner: git health check:") {
		t.Errorf("error prefix: want 'runner: git health check:', got %q", err.Error())
	}
}

func TestExecGitClient_HeadCommit_Success(t *testing.T) {
	dir := initGitRepo(t)

	// Get expected SHA via runGit helper
	expectedSHA := runGit(t, dir, "rev-parse", "HEAD")

	client := &ExecGitClient{Dir: dir}
	sha, err := client.HeadCommit(context.Background())
	if err != nil {
		t.Fatalf("HeadCommit: unexpected error: %v", err)
	}
	if sha != expectedSHA {
		t.Errorf("HeadCommit SHA: got %q, want %q", sha, expectedSHA)
	}
	// Verify no trailing newline
	if strings.ContainsAny(sha, "\n\r ") {
		t.Errorf("HeadCommit SHA contains whitespace: %q", sha)
	}
	// Verify full 40-char hex SHA
	if len(sha) != 40 {
		t.Errorf("HeadCommit SHA length: got %d, want 40", len(sha))
	}
}

func TestExecGitClient_HeadCommit_NotARepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not in PATH")
	}
	dir := t.TempDir() // No git init

	client := &ExecGitClient{Dir: dir}
	sha, err := client.HeadCommit(context.Background())
	if err == nil {
		t.Fatal("HeadCommit on non-repo: want error, got nil")
	}
	if sha != "" {
		t.Errorf("HeadCommit SHA on error: want empty, got %q", sha)
	}
	if !strings.Contains(err.Error(), "runner: git head commit:") {
		t.Errorf("error prefix: want 'runner: git head commit:', got %q", err.Error())
	}
}

func TestExecGitClient_HealthCheck_NotARepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not in PATH")
	}
	dir := t.TempDir() // No git init

	client := &ExecGitClient{Dir: dir}
	err := client.HealthCheck(context.Background())
	if err == nil {
		t.Fatal("HealthCheck on non-repo: want error, got nil")
	}
	if !strings.Contains(err.Error(), "runner: git health check:") {
		t.Errorf("error prefix: want 'runner: git health check:', got %q", err.Error())
	}
}

func TestExecGitClient_HealthCheck_ContextCanceled(t *testing.T) {
	dir := initGitRepo(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	client := &ExecGitClient{Dir: dir}
	err := client.HealthCheck(ctx)
	if err == nil {
		t.Fatal("HealthCheck with canceled context: want error, got nil")
	}
	if !strings.Contains(err.Error(), "runner: git health check:") {
		t.Errorf("error prefix: want 'runner: git health check:', got %q", err.Error())
	}
}

func TestExecGitClient_RestoreClean_DirtyRepo(t *testing.T) {
	dir := initGitRepo(t)

	// Modify an existing tracked file (README.md from initGitRepo)
	readmePath := filepath.Join(dir, "README.md")
	if err := os.WriteFile(readmePath, []byte("dirty modification\n"), 0644); err != nil {
		t.Fatalf("write dirty README: %v", err)
	}

	client := &ExecGitClient{Dir: dir}
	err := client.RestoreClean(context.Background())
	if err != nil {
		t.Fatalf("RestoreClean on dirty repo: want nil, got %v", err)
	}

	// Verify file is restored to committed content (TrimSpace for CRLF portability)
	content, readErr := os.ReadFile(readmePath)
	if readErr != nil {
		t.Fatalf("read README after RestoreClean: %v", readErr)
	}
	if strings.TrimSpace(string(content)) != "init" {
		t.Errorf("README content after RestoreClean: got %q, want %q", strings.TrimSpace(string(content)), "init")
	}

	// Verify HealthCheck now returns nil
	if hcErr := client.HealthCheck(context.Background()); hcErr != nil {
		t.Errorf("HealthCheck after RestoreClean: want nil, got %v", hcErr)
	}
}

func TestExecGitClient_RestoreClean_CleanRepo(t *testing.T) {
	dir := initGitRepo(t)

	client := &ExecGitClient{Dir: dir}
	err := client.RestoreClean(context.Background())
	if err != nil {
		t.Fatalf("RestoreClean on clean repo: want nil, got %v", err)
	}
}

func TestExecGitClient_RestoreClean_NotARepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not in PATH")
	}
	dir := t.TempDir() // No git init

	client := &ExecGitClient{Dir: dir}
	err := client.RestoreClean(context.Background())
	if err == nil {
		t.Fatal("RestoreClean on non-repo: want error, got nil")
	}
	if !strings.Contains(err.Error(), "runner: git restore clean:") {
		t.Errorf("error prefix: want 'runner: git restore clean:', got %q", err.Error())
	}
}

func TestExecGitClient_HeadCommit_EmptyRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not in PATH")
	}
	dir := t.TempDir()

	// git init but no commits
	runGit(t, dir, "init")

	client := &ExecGitClient{Dir: dir}
	sha, err := client.HeadCommit(context.Background())
	if err == nil {
		t.Fatal("HeadCommit on empty repo: want error, got nil")
	}
	if sha != "" {
		t.Errorf("HeadCommit SHA on error: want empty, got %q", sha)
	}
	if !strings.Contains(err.Error(), "runner: git head commit:") {
		t.Errorf("error prefix: want 'runner: git head commit:', got %q", err.Error())
	}
}

// TestExecGitClient_LogOneline_Success verifies LogOneline returns commit lines from a real repo (AC#3).
func TestExecGitClient_LogOneline_Success(t *testing.T) {
	dir := initGitRepo(t)

	// Create a second commit so we have 2 commits total
	if err := os.WriteFile(filepath.Join(dir, "second.txt"), []byte("second\n"), 0644); err != nil {
		t.Fatalf("write second file: %v", err)
	}
	runGit(t, dir, "add", "second.txt")
	runGit(t, dir, "commit", "-m", "add second file")

	client := &ExecGitClient{Dir: dir}
	lines, err := client.LogOneline(context.Background(), 2)
	if err != nil {
		t.Fatalf("LogOneline: unexpected error: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("LogOneline: got %d lines, want 2", len(lines))
	}
	// Each line should contain abbreviated hash + subject
	if !strings.Contains(lines[0], "add second file") {
		t.Errorf("lines[0] = %q, want containing 'add second file'", lines[0])
	}
	if !strings.Contains(lines[1], "initial commit") {
		t.Errorf("lines[1] = %q, want containing 'initial commit'", lines[1])
	}
}

// TestExecGitClient_LogOneline_BodyIncluded verifies that [task:hash] markers from the
// commit body (not just subject) are discoverable via LogOneline (for PreFlightCheck).
func TestExecGitClient_LogOneline_BodyIncluded(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not in PATH")
	}
	dir := initGitRepo(t)

	// Commit with [task:abc123] in the body (not subject).
	if err := os.WriteFile(filepath.Join(dir, "task.txt"), []byte("work\n"), 0644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	runGit(t, dir, "add", "task.txt")
	runGit(t, dir, "commit", "-m", "feat: do the work\n\n[task:abc123]")

	client := &ExecGitClient{Dir: dir}
	lines, err := client.LogOneline(context.Background(), 5)
	if err != nil {
		t.Fatalf("LogOneline: %v", err)
	}
	found := false
	for _, line := range lines {
		if strings.Contains(line, "[task:abc123]") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("LogOneline: [task:abc123] from commit body not found in any line; lines: %v", lines)
	}
}

// TestExecGitClient_LogOneline_NotARepo verifies error wrapping on non-repo directory (AC#3).
func TestExecGitClient_LogOneline_NotARepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not in PATH")
	}
	dir := t.TempDir() // No git init

	client := &ExecGitClient{Dir: dir}
	lines, err := client.LogOneline(context.Background(), 5)
	if err == nil {
		t.Fatal("LogOneline on non-repo: want error, got nil")
	}
	if lines != nil {
		t.Errorf("LogOneline lines on error: want nil, got %v", lines)
	}
	if !strings.Contains(err.Error(), "runner: git log oneline:") {
		t.Errorf("error prefix: want 'runner: git log oneline:', got %q", err.Error())
	}
}

// TestExecGitClient_DiffStats_HappyPath verifies diff stats for a commit with known changes.
func TestExecGitClient_DiffStats_HappyPath(t *testing.T) {
	dir := initGitRepo(t)
	client := &ExecGitClient{Dir: dir}
	ctx := context.Background()

	// Get SHA before changes
	before, err := client.HeadCommit(ctx)
	if err != nil {
		t.Fatalf("HeadCommit before: %v", err)
	}

	// Create files in two directories
	subDir := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "lib.go"), []byte("package pkg\n"), 0644); err != nil {
		t.Fatalf("write lib.go: %v", err)
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-m", "add files")

	after, err := client.HeadCommit(ctx)
	if err != nil {
		t.Fatalf("HeadCommit after: %v", err)
	}

	stats, err := client.DiffStats(ctx, before, after)
	if err != nil {
		t.Fatalf("DiffStats: %v", err)
	}
	if stats.FilesChanged != 2 {
		t.Errorf("FilesChanged = %d, want 2", stats.FilesChanged)
	}
	if stats.Insertions < 3 {
		t.Errorf("Insertions = %d, want >= 3", stats.Insertions)
	}
	if stats.Deletions != 0 {
		t.Errorf("Deletions = %d, want 0", stats.Deletions)
	}
	if len(stats.Packages) != 2 {
		t.Fatalf("Packages len = %d, want 2", len(stats.Packages))
	}
	// Packages should be sorted: "." and "pkg"
	if stats.Packages[0] != "." {
		t.Errorf("Packages[0] = %q, want %q", stats.Packages[0], ".")
	}
	if stats.Packages[1] != "pkg" {
		t.Errorf("Packages[1] = %q, want %q", stats.Packages[1], "pkg")
	}
}

// TestExecGitClient_DiffStats_IdenticalSHAs verifies early return for same before/after (AC3).
func TestExecGitClient_DiffStats_IdenticalSHAs(t *testing.T) {
	dir := initGitRepo(t)
	client := &ExecGitClient{Dir: dir}
	ctx := context.Background()

	sha, err := client.HeadCommit(ctx)
	if err != nil {
		t.Fatalf("HeadCommit: %v", err)
	}

	stats, err := client.DiffStats(ctx, sha, sha)
	if err != nil {
		t.Fatalf("DiffStats identical: %v", err)
	}
	if stats.FilesChanged != 0 {
		t.Errorf("FilesChanged = %d, want 0", stats.FilesChanged)
	}
	if stats.Insertions != 0 {
		t.Errorf("Insertions = %d, want 0", stats.Insertions)
	}
	if stats.Deletions != 0 {
		t.Errorf("Deletions = %d, want 0", stats.Deletions)
	}
	if len(stats.Packages) != 0 {
		t.Errorf("Packages = %v, want empty", stats.Packages)
	}
}

// TestExecGitClient_DiffStats_EmptyParams verifies error for empty before/after (AC4).
func TestExecGitClient_DiffStats_EmptyParams(t *testing.T) {
	dir := initGitRepo(t)
	client := &ExecGitClient{Dir: dir}
	ctx := context.Background()

	cases := []struct {
		name          string
		before, after string
	}{
		{"empty before", "", "abc123"},
		{"empty after", "abc123", ""},
		{"both empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.DiffStats(ctx, tc.before, tc.after)
			if err == nil {
				t.Fatal("DiffStats: expected error for empty params, got nil")
			}
			if !strings.Contains(err.Error(), "runner: diff stats:") {
				t.Errorf("error = %q, want containing %q", err.Error(), "runner: diff stats:")
			}
			if !strings.Contains(err.Error(), "non-empty") {
				t.Errorf("error = %q, want containing %q", err.Error(), "non-empty")
			}
		})
	}
}

// TestExecGitClient_DiffStats_InvalidSHA verifies error wrapping for invalid SHA (AC4).
func TestExecGitClient_DiffStats_InvalidSHA(t *testing.T) {
	dir := initGitRepo(t)
	client := &ExecGitClient{Dir: dir}
	ctx := context.Background()

	_, err := client.DiffStats(ctx, "invalid_sha_1", "invalid_sha_2")
	if err == nil {
		t.Fatal("DiffStats: expected error for invalid SHA, got nil")
	}
	if !strings.Contains(err.Error(), "runner: diff stats:") {
		t.Errorf("error = %q, want containing %q", err.Error(), "runner: diff stats:")
	}
}

// TestExecGitClient_DiffStats_DeletionsAndModifications verifies stats for modified/deleted files.
func TestExecGitClient_DiffStats_DeletionsAndModifications(t *testing.T) {
	dir := initGitRepo(t)
	client := &ExecGitClient{Dir: dir}
	ctx := context.Background()

	before, err := client.HeadCommit(ctx)
	if err != nil {
		t.Fatalf("HeadCommit before: %v", err)
	}

	// Modify README.md (1 deletion, 1 insertion for the change)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("updated\nline two\n"), 0644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-m", "modify readme")

	after, err := client.HeadCommit(ctx)
	if err != nil {
		t.Fatalf("HeadCommit after: %v", err)
	}

	stats, err := client.DiffStats(ctx, before, after)
	if err != nil {
		t.Fatalf("DiffStats: %v", err)
	}
	if stats.FilesChanged != 1 {
		t.Errorf("FilesChanged = %d, want 1", stats.FilesChanged)
	}
	if stats.Insertions < 1 {
		t.Errorf("Insertions = %d, want >= 1", stats.Insertions)
	}
	if stats.Deletions < 1 {
		t.Errorf("Deletions = %d, want >= 1", stats.Deletions)
	}
	if len(stats.Packages) != 1 || stats.Packages[0] != "." {
		t.Errorf("Packages = %v, want [\".\"]", stats.Packages)
	}
}

// TestExecGitClient_DiffStats_BinaryFile verifies binary files counted as changed but 0 insertions/deletions.
func TestExecGitClient_DiffStats_BinaryFile(t *testing.T) {
	dir := initGitRepo(t)
	client := &ExecGitClient{Dir: dir}
	ctx := context.Background()

	before, err := client.HeadCommit(ctx)
	if err != nil {
		t.Fatalf("HeadCommit before: %v", err)
	}

	// Create a binary file (random bytes that git detects as binary)
	binData := []byte{0x00, 0x01, 0x02, 0xFF, 0xFE, 0xFD, 0x89, 0x50, 0x4E, 0x47}
	if err := os.WriteFile(filepath.Join(dir, "image.png"), binData, 0644); err != nil {
		t.Fatalf("write binary: %v", err)
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-m", "add binary")

	after, err := client.HeadCommit(ctx)
	if err != nil {
		t.Fatalf("HeadCommit after: %v", err)
	}

	stats, err := client.DiffStats(ctx, before, after)
	if err != nil {
		t.Fatalf("DiffStats: %v", err)
	}
	if stats.FilesChanged != 1 {
		t.Errorf("FilesChanged = %d, want 1", stats.FilesChanged)
	}
	if stats.Insertions != 0 {
		t.Errorf("Insertions = %d, want 0 (binary)", stats.Insertions)
	}
	if stats.Deletions != 0 {
		t.Errorf("Deletions = %d, want 0 (binary)", stats.Deletions)
	}
	if len(stats.Packages) != 1 || stats.Packages[0] != "." {
		t.Errorf("Packages = %v, want [\".\"]", stats.Packages)
	}
}

// --- Story 29-4 (E-1b): git stash/pop tests ---

// TestExecGitClient_Stash_DirtyWorktree_CreatesStash verifies that Stash on a
// dirty worktree creates a stash entry and clears the worktree (AC-8 #1).
func TestExecGitClient_Stash_DirtyWorktree_CreatesStash(t *testing.T) {
	dir := initGitRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "draft.js"), []byte("partial\n"), 0o644); err != nil {
		t.Fatalf("write draft.js: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("modified\n"), 0o644); err != nil {
		t.Fatalf("modify README: %v", err)
	}

	client := &ExecGitClient{Dir: dir}
	ref, err := client.Stash(context.Background(), "test stash")
	if err != nil {
		t.Fatalf("Stash: %v", err)
	}
	if ref != "stash@{0}" {
		t.Errorf("ref = %q, want %q", ref, "stash@{0}")
	}
	if list := runGit(t, dir, "stash", "list"); !strings.Contains(list, "test stash") {
		t.Errorf("stash list missing 'test stash': %q", list)
	}
	if status := runGit(t, dir, "status", "--porcelain"); status != "" {
		t.Errorf("worktree should be clean after stash, got: %q", status)
	}
}

// TestExecGitClient_Stash_CleanWorktree_NoOp verifies that Stash on a clean
// worktree returns ("", nil) without creating a stash entry (AC-8 #2).
func TestExecGitClient_Stash_CleanWorktree_NoOp(t *testing.T) {
	dir := initGitRepo(t)
	client := &ExecGitClient{Dir: dir}
	ref, err := client.Stash(context.Background(), "test")
	if err != nil {
		t.Fatalf("Stash: %v", err)
	}
	if ref != "" {
		t.Errorf("ref = %q, want \"\" (no-op on clean worktree)", ref)
	}
	if list := runGit(t, dir, "stash", "list"); list != "" {
		t.Errorf("stash list should be empty after no-op, got: %q", list)
	}
}

// TestExecGitClient_StashPop_RestoresWorktree verifies that StashPop restores
// previously stashed changes (AC-8 #3).
func TestExecGitClient_StashPop_RestoresWorktree(t *testing.T) {
	dir := initGitRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("changed\n"), 0o644); err != nil {
		t.Fatalf("modify README: %v", err)
	}
	client := &ExecGitClient{Dir: dir}
	ref, err := client.Stash(context.Background(), "test stash")
	if err != nil {
		t.Fatalf("Stash: %v", err)
	}
	if status := runGit(t, dir, "status", "--porcelain"); status != "" {
		t.Fatalf("worktree should be clean after stash, got: %q", status)
	}

	if err := client.StashPop(context.Background(), ref); err != nil {
		t.Fatalf("StashPop: %v", err)
	}
	data, readErr := os.ReadFile(filepath.Join(dir, "README.md"))
	if readErr != nil {
		t.Fatalf("read README: %v", readErr)
	}
	// Tolerate CRLF on Windows — git auto-converts LF on checkout under default
	// core.autocrlf settings (`.claude/rules/wsl-ntfs.md`).
	got := strings.ReplaceAll(string(data), "\r\n", "\n")
	if got != "changed\n" {
		t.Errorf("README content = %q, want %q", got, "changed\n")
	}
	if list := runGit(t, dir, "stash", "list"); list != "" {
		t.Errorf("stash list should be empty after pop, got: %q", list)
	}
}

// TestExecGitClient_StashPop_Conflict_ReturnsSentinel verifies that a 3-way
// merge conflict during pop returns config.ErrStashPopConflict (AC-8 #4 — main
// regression test for sentinel-based control flow).
//
// Setup creates a true 3-way conflict: commit Z, stash modification A,
// commit B over Z, then pop A onto B — git produces "CONFLICT" / "Merge conflict"
// markers that StashPop detects.
func TestExecGitClient_StashPop_Conflict_ReturnsSentinel(t *testing.T) {
	dir := initGitRepo(t)
	target := filepath.Join(dir, "conflict.txt")

	// Initial commit Z (tracked file).
	if err := os.WriteFile(target, []byte("Z\n"), 0o644); err != nil {
		t.Fatalf("write Z: %v", err)
	}
	runGit(t, dir, "add", "conflict.txt")
	runGit(t, dir, "commit", "-m", "Z")

	// Modify to A and stash.
	if err := os.WriteFile(target, []byte("A\n"), 0o644); err != nil {
		t.Fatalf("write A: %v", err)
	}
	client := &ExecGitClient{Dir: dir}
	ref, err := client.Stash(context.Background(), "stash A")
	if err != nil {
		t.Fatalf("Stash: %v", err)
	}

	// Commit B over Z (different change to same line) → 3-way conflict on pop.
	if err := os.WriteFile(target, []byte("B\n"), 0o644); err != nil {
		t.Fatalf("write B: %v", err)
	}
	runGit(t, dir, "add", "conflict.txt")
	runGit(t, dir, "commit", "-m", "B")

	popErr := client.StashPop(context.Background(), ref)
	if popErr == nil {
		t.Fatal("StashPop: want error on conflict, got nil")
	}
	if !errors.Is(popErr, config.ErrStashPopConflict) {
		t.Errorf("error %v, want errors.Is(config.ErrStashPopConflict)", popErr)
	}
	if !strings.Contains(popErr.Error(), "git stash pop") {
		t.Errorf("error %q missing 'git stash pop' prefix", popErr.Error())
	}
}

// TestExecGitClient_StashPop_EmptyRef_NoOp verifies that StashPop with empty
// ref is a no-op without invoking git (AC-8 #5).
func TestExecGitClient_StashPop_EmptyRef_NoOp(t *testing.T) {
	dir := initGitRepo(t)
	client := &ExecGitClient{Dir: dir}
	if err := client.StashPop(context.Background(), ""); err != nil {
		t.Errorf("StashPop(empty ref): want nil, got %v", err)
	}
	if list := runGit(t, dir, "stash", "list"); list != "" {
		t.Errorf("stash list should be empty: %q", list)
	}
}

// TestGitClient_LogForTask_ReturnsTaggedCommits covers Story 31-2 AC-24:
// LogForTask returns up to N most-recent commit subjects whose message contains
// the [task:HASH] tag, newest first. The test creates 3 tagged commits + 1
// unrelated commit and verifies (a) only tagged commits are returned, (b) order
// is newest-first, (c) N=2 truncates to last 2, (d) empty grep yields []string{}.
func TestGitClient_LogForTask_ReturnsTaggedCommits(t *testing.T) {
	dir := initGitRepo(t)
	hash := TaskHash("test task")

	// Three commits with the task tag, in chronological order (1 oldest, 3 newest).
	// Each commit modifies a distinct file so git accepts non-empty diffs.
	for i, msg := range []string{"first attempt", "second attempt", "third attempt"} {
		path := filepath.Join(dir, fmt.Sprintf("file%d.txt", i+1))
		if err := os.WriteFile(path, []byte(msg+"\n"), 0644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		runGit(t, dir, "add", "-A")
		runGit(t, dir, "commit", "-m", fmt.Sprintf("[task:%s] %s", hash, msg))
	}

	// Unrelated commit — must NOT show up in results.
	otherPath := filepath.Join(dir, "other.txt")
	if err := os.WriteFile(otherPath, []byte("unrelated\n"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", "unrelated commit")

	client := &ExecGitClient{Dir: dir}

	// N=5 — all 3 tagged commits, newest first.
	got, err := client.LogForTask(context.Background(), hash, 5)
	if err != nil {
		t.Fatalf("LogForTask(N=5): %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("LogForTask returned %d commits, want 3 (got: %v)", len(got), got)
	}
	if !strings.Contains(got[0], "third attempt") {
		t.Errorf("got[0] = %q, want newest 'third attempt'", got[0])
	}
	if !strings.Contains(got[2], "first attempt") {
		t.Errorf("got[2] = %q, want oldest 'first attempt'", got[2])
	}
	for _, msg := range got {
		if !strings.Contains(msg, fmt.Sprintf("[task:%s]", hash)) {
			t.Errorf("returned message missing [task:%s] tag: %q", hash, msg)
		}
		if strings.Contains(msg, "unrelated") {
			t.Errorf("unrelated commit leaked into results: %q", msg)
		}
	}

	// N=2 — truncates to 2 newest tagged.
	gotTrunc, err := client.LogForTask(context.Background(), hash, 2)
	if err != nil {
		t.Fatalf("LogForTask(N=2): %v", err)
	}
	if len(gotTrunc) != 2 {
		t.Errorf("LogForTask(N=2) returned %d, want 2", len(gotTrunc))
	}

	// Unknown hash → graceful empty slice (NOT error).
	gotEmpty, err := client.LogForTask(context.Background(), "deadbe", 5)
	if err != nil {
		t.Fatalf("LogForTask(unknown hash): %v", err)
	}
	if len(gotEmpty) != 0 {
		t.Errorf("LogForTask(unknown hash) returned %d, want 0 (got: %v)", len(gotEmpty), gotEmpty)
	}
}

// TestGitClient_AutoCommit_LogForTask_RoundTrip covers Story 31-2 AC-24.5:
// commits written by AutoCommit are reliably found by LogForTask — gating-test
// for the [task:HASH] tag-format consistency between the two methods.
func TestGitClient_AutoCommit_LogForTask_RoundTrip(t *testing.T) {
	dir := initGitRepo(t)
	hash := TaskHash("round trip task")

	// Stage a change so AutoCommit has something to commit.
	if err := os.WriteFile(filepath.Join(dir, "rt.txt"), []byte("rt\n"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	runGit(t, dir, "add", "rt.txt")
	// AutoCommit calls `git add -u` (already-tracked) then commit. We pre-add the
	// new file so it's tracked by the time AutoCommit runs.
	runGit(t, dir, "commit", "-m", "track rt.txt")
	if err := os.WriteFile(filepath.Join(dir, "rt.txt"), []byte("rt-update\n"), 0644); err != nil {
		t.Fatalf("WriteFile update: %v", err)
	}

	client := &ExecGitClient{Dir: dir}
	if err := client.AutoCommit(context.Background(), hash); err != nil {
		t.Fatalf("AutoCommit: %v", err)
	}

	got, err := client.LogForTask(context.Background(), hash, 5)
	if err != nil {
		t.Fatalf("LogForTask: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("round-trip returned %d commits, want 1 (got: %v)", len(got), got)
	}
	if !strings.Contains(got[0], fmt.Sprintf("[task:%s]", hash)) {
		t.Errorf("round-trip message missing [task:%s] tag: %q", hash, got[0])
	}
}
