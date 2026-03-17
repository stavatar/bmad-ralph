package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setupGitRepo initializes a git repo in t.TempDir with an initial commit.
func setupGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init")
	// Create initial commit so HEAD exists
	readmePath := filepath.Join(dir, "README.md")
	if err := os.WriteFile(readmePath, []byte("init"), 0644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "README.md")
	runGit(t, dir, "commit", "-m", "initial")
	return dir
}

// TestProgressFiles_SortedDirtyFiles verifies dirty tracked files are returned sorted (AC-1).
func TestProgressFiles_SortedDirtyFiles(t *testing.T) {
	dir := setupGitRepo(t)

	// Create and track two files, then modify them
	for _, name := range []string{"c.txt", "a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("content"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, dir, "add", "c.txt", "a.txt", "b.txt")
	runGit(t, dir, "commit", "-m", "add files")

	// Modify them to make dirty
	for _, name := range []string{"c.txt", "a.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("modified"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	files, err := progressFiles(context.Background(), dir)
	if err != nil {
		t.Fatalf("progressFiles: unexpected error: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("got %d files, want 2: %v", len(files), files)
	}
	if files[0] != "a.txt" || files[1] != "c.txt" {
		t.Errorf("files = %v, want [a.txt c.txt] (sorted)", files)
	}
}

// TestProgressFiles_ExcludesIgnored verifies !! (ignored) files are excluded (AC-1).
func TestProgressFiles_ExcludesIgnored(t *testing.T) {
	dir := setupGitRepo(t)

	// Create .gitignore to ignore *.log
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*.log\n"), 0644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", ".gitignore")
	runGit(t, dir, "commit", "-m", "add gitignore")

	// Create an ignored file and a non-ignored file
	if err := os.WriteFile(filepath.Join(dir, "debug.log"), []byte("log"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "code.go"), []byte("package main"), 0644); err != nil {
		t.Fatal(err)
	}

	files, err := progressFiles(context.Background(), dir)
	if err != nil {
		t.Fatalf("progressFiles: unexpected error: %v", err)
	}
	for _, f := range files {
		if f == "debug.log" {
			t.Errorf("ignored file debug.log should be excluded, got: %v", files)
		}
	}
	// code.go should be present as untracked
	found := false
	for _, f := range files {
		if f == "code.go" {
			found = true
		}
	}
	if !found {
		t.Errorf("untracked code.go should be present, got: %v", files)
	}
}

// TestProgressFiles_EmptyRepo verifies clean repo returns nil (AC-1).
func TestProgressFiles_EmptyRepo(t *testing.T) {
	dir := setupGitRepo(t)

	files, err := progressFiles(context.Background(), dir)
	if err != nil {
		t.Fatalf("progressFiles: unexpected error: %v", err)
	}
	if files != nil {
		t.Errorf("clean repo should return nil, got: %v", files)
	}
}

// TestProgressFiles_UntrackedIncluded verifies untracked files are included (AC-1).
func TestProgressFiles_UntrackedIncluded(t *testing.T) {
	dir := setupGitRepo(t)

	if err := os.WriteFile(filepath.Join(dir, "new-file.txt"), []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}

	files, err := progressFiles(context.Background(), dir)
	if err != nil {
		t.Fatalf("progressFiles: unexpected error: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("got %d files, want 1: %v", len(files), files)
	}
	if files[0] != "new-file.txt" {
		t.Errorf("files[0] = %q, want %q", files[0], "new-file.txt")
	}
}

// TestFilesChanged covers all comparison scenarios for filesChanged (AC-2).
func TestFilesChanged(t *testing.T) {
	tests := []struct {
		name string
		prev []string
		curr []string
		want bool
	}{
		{"identical", []string{"a.txt", "b.txt"}, []string{"a.txt", "b.txt"}, false},
		{"different contents", []string{"a.txt", "b.txt"}, []string{"a.txt", "c.txt"}, true},
		{"nil vs empty", nil, []string{}, false},
		{"different length", []string{"a.txt"}, []string{"a.txt", "b.txt"}, true},
		{"both nil", nil, nil, false},
		{"both empty", []string{}, []string{}, false},
		{"empty vs one", []string{}, []string{"a.txt"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := filesChanged(tt.prev, tt.curr)
			if got != tt.want {
				t.Errorf("filesChanged(%v, %v) = %v, want %v", tt.prev, tt.curr, got, tt.want)
			}
		})
	}
}

// TestProgressFiles_Integration verifies the full flow: modify file between calls, filesChanged detects it (AC-4).
func TestProgressFiles_Integration(t *testing.T) {
	dir := setupGitRepo(t)

	// Create initial untracked file
	if err := os.WriteFile(filepath.Join(dir, "work.txt"), []byte("v1"), 0644); err != nil {
		t.Fatal(err)
	}

	prev, err := progressFiles(context.Background(), dir)
	if err != nil {
		t.Fatalf("progressFiles (1st call): %v", err)
	}

	// Modify the file — progressFiles output should stay the same (same file list)
	if err := os.WriteFile(filepath.Join(dir, "work.txt"), []byte("v2"), 0644); err != nil {
		t.Fatal(err)
	}
	same, err := progressFiles(context.Background(), dir)
	if err != nil {
		t.Fatalf("progressFiles (2nd call): %v", err)
	}
	if filesChanged(prev, same) {
		t.Errorf("same file set should not be detected as changed: prev=%v, same=%v", prev, same)
	}

	// Add a new file — now filesChanged should return true
	if err := os.WriteFile(filepath.Join(dir, "extra.txt"), []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	current, err := progressFiles(context.Background(), dir)
	if err != nil {
		t.Fatalf("progressFiles (3rd call): %v", err)
	}
	if !filesChanged(prev, current) {
		t.Errorf("new file added, should detect change: prev=%v, current=%v", prev, current)
	}
}

// TestGetFileTree_ReturnsFileList verifies getFileTree returns committed filenames (AC-1).
func TestGetFileTree_ReturnsFileList(t *testing.T) {
	dir := setupGitRepo(t)

	// Add a second file
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main"), 0644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "main.go")
	runGit(t, dir, "commit", "-m", "add main.go")

	got := getFileTree(context.Background(), dir)
	if got == "" {
		t.Fatal("getFileTree returned empty string for repo with files")
	}
	if !strings.Contains(got, "README.md") {
		t.Errorf("getFileTree output should contain README.md, got: %q", got)
	}
	if !strings.Contains(got, "main.go") {
		t.Errorf("getFileTree output should contain main.go, got: %q", got)
	}
}

// TestGetFileTree_ErrorReturnsEmpty verifies getFileTree returns "" on invalid path (AC-2).
func TestGetFileTree_ErrorReturnsEmpty(t *testing.T) {
	got := getFileTree(context.Background(), filepath.Join(t.TempDir(), "nonexistent"))
	if got != "" {
		t.Errorf("getFileTree on invalid path should return empty, got: %q", got)
	}
}

// TestGetFileTree_EmptyRepo verifies getFileTree returns "" for repo with no committed files (AC-1, AC-2).
func TestGetFileTree_EmptyRepo(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init")
	// git ls-files on repo with no commits returns empty
	got := getFileTree(context.Background(), dir)
	if got != "" {
		t.Errorf("getFileTree on empty repo should return empty, got: %q", got)
	}
}

// TestGetLearningsContent_ReadsFile verifies content is returned when LEARNINGS.md exists (AC-3).
func TestGetLearningsContent_ReadsFile(t *testing.T) {
	dir := t.TempDir()
	content := "## Learnings\n- lesson 1\n- lesson 2\n"
	if err := os.WriteFile(filepath.Join(dir, "LEARNINGS.md"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	got := getLearningsContent(dir)
	if got != content {
		t.Errorf("getLearningsContent = %q, want %q", got, content)
	}
}

// TestGetLearningsContent_MissingReturnsEmpty verifies "" returned when file absent (AC-4).
func TestGetLearningsContent_MissingReturnsEmpty(t *testing.T) {
	dir := t.TempDir()
	got := getLearningsContent(dir)
	if got != "" {
		t.Errorf("getLearningsContent with no file should return empty, got: %q", got)
	}
}

// TestGetLearningsContent_DirectoryInsteadOfFile verifies "" returned when LEARNINGS.md is a directory (AC-4).
func TestGetLearningsContent_DirectoryInsteadOfFile(t *testing.T) {
	dir := t.TempDir()
	learningsDir := filepath.Join(dir, "LEARNINGS.md")
	if err := os.MkdirAll(learningsDir, 0755); err != nil {
		t.Fatal(err)
	}

	got := getLearningsContent(dir)
	if got != "" {
		t.Errorf("getLearningsContent with directory should return empty, got: %q", got)
	}
}
