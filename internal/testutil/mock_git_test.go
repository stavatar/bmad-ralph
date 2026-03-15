package testutil

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/bmad-ralph/bmad-ralph/runner"
)

func TestMockGitClient_HealthCheck_Sequence(t *testing.T) {
	mock := &MockGitClient{
		HealthCheckErrors: []error{runner.ErrDirtyTree, nil},
	}

	// First call: ErrDirtyTree
	err := mock.HealthCheck(context.Background())
	if !errors.Is(err, runner.ErrDirtyTree) {
		t.Errorf("call 1: want ErrDirtyTree, got %v", err)
	}

	// Second call: nil
	err = mock.HealthCheck(context.Background())
	if err != nil {
		t.Errorf("call 2: want nil, got %v", err)
	}

	if mock.HealthCheckCount != 2 {
		t.Errorf("HealthCheckCount: got %d, want 2", mock.HealthCheckCount)
	}

	// Call beyond slice length — returns nil (healthy by default)
	err = mock.HealthCheck(context.Background())
	if err != nil {
		t.Errorf("call 3 (beyond length): want nil, got %v", err)
	}
	if mock.HealthCheckCount != 3 {
		t.Errorf("HealthCheckCount after beyond-length: got %d, want 3", mock.HealthCheckCount)
	}
}

func TestMockGitClient_HeadCommit_Sequence(t *testing.T) {
	mock := &MockGitClient{
		HeadCommits: []string{"abc", "abc", "def"},
	}

	expected := []string{"abc", "abc", "def"}
	for i, want := range expected {
		got, err := mock.HeadCommit(context.Background())
		if err != nil {
			t.Fatalf("call %d: unexpected error: %v", i+1, err)
		}
		if got != want {
			t.Errorf("call %d: got %q, want %q", i+1, got, want)
		}
	}

	if mock.HeadCommitCount != 3 {
		t.Errorf("HeadCommitCount: got %d, want 3", mock.HeadCommitCount)
	}

	// Call beyond slice length — returns last element
	got, err := mock.HeadCommit(context.Background())
	if err != nil {
		t.Fatalf("call 4: unexpected error: %v", err)
	}
	if got != "def" {
		t.Errorf("call 4 (beyond length): got %q, want %q", got, "def")
	}
}

func TestMockGitClient_HeadCommit_Error(t *testing.T) {
	commitErr := errors.New("mock head commit error")
	mock := &MockGitClient{
		HeadCommitErrors: []error{commitErr},
		HeadCommits:      []string{"abc"},
	}

	sha, err := mock.HeadCommit(context.Background())
	if err == nil {
		t.Fatal("want error, got nil")
	}
	if sha != "" {
		t.Errorf("SHA on error: got %q, want empty", sha)
	}
	if !errors.Is(err, commitErr) {
		t.Errorf("error: got %v, want %v", err, commitErr)
	}
	if mock.HeadCommitCount != 1 {
		t.Errorf("HeadCommitCount: got %d, want 1", mock.HeadCommitCount)
	}
}

func TestMockGitClient_RestoreClean_CallTracking(t *testing.T) {
	mock := &MockGitClient{}

	err := mock.RestoreClean(context.Background())
	if err != nil {
		t.Errorf("RestoreClean: want nil, got %v", err)
	}
	if mock.RestoreCleanCount != 1 {
		t.Errorf("RestoreCleanCount: got %d, want 1", mock.RestoreCleanCount)
	}
}

func TestMockGitClient_RestoreClean_Error(t *testing.T) {
	restoreErr := errors.New("mock restore error")
	mock := &MockGitClient{
		RestoreCleanError: restoreErr,
	}

	err := mock.RestoreClean(context.Background())
	if err == nil {
		t.Fatal("want error, got nil")
	}
	if !errors.Is(err, restoreErr) {
		t.Errorf("error: got %v, want %v", err, restoreErr)
	}
	if mock.RestoreCleanCount != 1 {
		t.Errorf("RestoreCleanCount: got %d, want 1", mock.RestoreCleanCount)
	}
}

func TestMockGitClient_ZeroValue(t *testing.T) {
	mock := &MockGitClient{}

	// HealthCheck returns nil
	err := mock.HealthCheck(context.Background())
	if err != nil {
		t.Errorf("HealthCheck zero value: want nil, got %v", err)
	}

	// HeadCommit returns ("", nil)
	sha, err := mock.HeadCommit(context.Background())
	if err != nil {
		t.Errorf("HeadCommit zero value: want nil error, got %v", err)
	}
	if sha != "" {
		t.Errorf("HeadCommit zero value SHA: want empty, got %q", sha)
	}

	// RestoreClean returns nil
	err = mock.RestoreClean(context.Background())
	if err != nil {
		t.Errorf("RestoreClean zero value: want nil, got %v", err)
	}

	// Verify all counts == 1
	if mock.HealthCheckCount != 1 {
		t.Errorf("HealthCheckCount: got %d, want 1", mock.HealthCheckCount)
	}
	if mock.HeadCommitCount != 1 {
		t.Errorf("HeadCommitCount: got %d, want 1", mock.HeadCommitCount)
	}
	if mock.RestoreCleanCount != 1 {
		t.Errorf("RestoreCleanCount: got %d, want 1", mock.RestoreCleanCount)
	}
}

// TestMockGitClient_LogOneline_Sequence verifies indexed return and beyond-length behavior.
func TestMockGitClient_LogOneline_Sequence(t *testing.T) {
	lines1 := []string{"abc feat: first", "def feat: second"}
	lines2 := []string{"ghi fix: third"}
	m := &MockGitClient{
		LogOnelineResponses: [][]string{lines1, lines2},
	}
	ctx := context.Background()

	// First call returns lines1
	got, err := m.LogOneline(ctx, 5)
	if err != nil {
		t.Fatalf("call 1: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("call 1: len = %d, want 2", len(got))
	}
	if got[0] != "abc feat: first" {
		t.Errorf("call 1: got[0] = %q, want %q", got[0], "abc feat: first")
	}

	// Second call returns lines2
	got, err = m.LogOneline(ctx, 5)
	if err != nil {
		t.Fatalf("call 2: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("call 2: len = %d, want 1", len(got))
	}
	if got[0] != "ghi fix: third" {
		t.Errorf("call 2: got[0] = %q, want %q", got[0], "ghi fix: third")
	}

	// Beyond-length: returns last element
	got, err = m.LogOneline(ctx, 5)
	if err != nil {
		t.Fatalf("call 3 (beyond): %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("call 3 (beyond): len = %d, want 1 (last element)", len(got))
	}
	if m.LogOnelineCount != 3 {
		t.Errorf("LogOnelineCount = %d, want 3", m.LogOnelineCount)
	}
}

// TestMockGitClient_LogOneline_Error verifies error return from indexed errors.
func TestMockGitClient_LogOneline_Error(t *testing.T) {
	m := &MockGitClient{
		LogOnelineErrors:    []error{nil, fmt.Errorf("mock log error")},
		LogOnelineResponses: [][]string{{"abc feat: first"}},
	}
	ctx := context.Background()

	// First call: no error
	got, err := m.LogOneline(ctx, 5)
	if err != nil {
		t.Fatalf("call 1: unexpected error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("call 1: len = %d, want 1", len(got))
	}

	// Second call: error
	_, err = m.LogOneline(ctx, 5)
	if err == nil {
		t.Fatal("call 2: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "mock log error") {
		t.Errorf("call 2: error = %q, want containing %q", err.Error(), "mock log error")
	}
}

// TestMockGitClient_DirtyFiles_Sequence verifies indexed return and beyond-length behavior.
func TestMockGitClient_DirtyFiles_Sequence(t *testing.T) {
	files1 := []string{"a.go", "b.go"}
	files2 := []string{"c.go"}
	m := &MockGitClient{
		DirtyFilesResults: [][]string{files1, files2},
	}
	ctx := context.Background()

	// First call returns files1
	got, err := m.DirtyFiles(ctx)
	if err != nil {
		t.Fatalf("call 1: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("call 1: len = %d, want 2", len(got))
	}
	if got[0] != "a.go" {
		t.Errorf("call 1: got[0] = %q, want %q", got[0], "a.go")
	}

	// Second call returns files2
	got, err = m.DirtyFiles(ctx)
	if err != nil {
		t.Fatalf("call 2: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("call 2: len = %d, want 1", len(got))
	}

	// Beyond-length: returns last element
	got, err = m.DirtyFiles(ctx)
	if err != nil {
		t.Fatalf("call 3 (beyond): %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("call 3 (beyond): len = %d, want 1 (last element)", len(got))
	}
	if m.DirtyFilesCount != 3 {
		t.Errorf("DirtyFilesCount = %d, want 3", m.DirtyFilesCount)
	}
}

// TestMockGitClient_DirtyFiles_Error verifies error return from indexed errors.
func TestMockGitClient_DirtyFiles_Error(t *testing.T) {
	m := &MockGitClient{
		DirtyFilesErrors:  []error{nil, fmt.Errorf("mock dirty error")},
		DirtyFilesResults: [][]string{{"a.go"}},
	}
	ctx := context.Background()

	// First call: no error
	got, err := m.DirtyFiles(ctx)
	if err != nil {
		t.Fatalf("call 1: unexpected error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("call 1: len = %d, want 1", len(got))
	}

	// Second call: error
	_, err = m.DirtyFiles(ctx)
	if err == nil {
		t.Fatal("call 2: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "mock dirty error") {
		t.Errorf("call 2: error = %q, want containing %q", err.Error(), "mock dirty error")
	}
}

// TestMockGitClient_AutoCommit_Sequence verifies indexed error return and call tracking.
func TestMockGitClient_AutoCommit_Sequence(t *testing.T) {
	m := &MockGitClient{
		AutoCommitErrors: []error{nil, fmt.Errorf("mock commit error")},
	}
	ctx := context.Background()

	// First call: no error
	err := m.AutoCommit(ctx, "abc123")
	if err != nil {
		t.Fatalf("call 1: unexpected error: %v", err)
	}
	if m.AutoCommitCount != 1 {
		t.Errorf("AutoCommitCount = %d, want 1", m.AutoCommitCount)
	}

	// Second call: error
	err = m.AutoCommit(ctx, "def456")
	if err == nil {
		t.Fatal("call 2: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "mock commit error") {
		t.Errorf("call 2: error = %q, want containing %q", err.Error(), "mock commit error")
	}

	// Beyond-length: returns nil
	err = m.AutoCommit(ctx, "ghi789")
	if err != nil {
		t.Errorf("call 3 (beyond): want nil, got %v", err)
	}
	if m.AutoCommitCount != 3 {
		t.Errorf("AutoCommitCount = %d, want 3", m.AutoCommitCount)
	}
}

// TestMockGitClient_DiffStats_Sequence verifies indexed return and beyond-length behavior.
func TestMockGitClient_DiffStats_Sequence(t *testing.T) {
	stats1 := &runner.DiffStats{FilesChanged: 3, Insertions: 10, Deletions: 2}
	stats2 := &runner.DiffStats{FilesChanged: 1, Insertions: 5, Deletions: 0}
	m := &MockGitClient{
		DiffStatsResults: []*runner.DiffStats{stats1, stats2},
	}
	ctx := context.Background()

	// First call returns stats1
	got, err := m.DiffStats(ctx, "a", "b")
	if err != nil {
		t.Fatalf("call 1: %v", err)
	}
	if got.FilesChanged != 3 {
		t.Errorf("call 1: FilesChanged = %d, want 3", got.FilesChanged)
	}

	// Second call returns stats2
	got, err = m.DiffStats(ctx, "b", "c")
	if err != nil {
		t.Fatalf("call 2: %v", err)
	}
	if got.FilesChanged != 1 {
		t.Errorf("call 2: FilesChanged = %d, want 1", got.FilesChanged)
	}

	// Beyond-length: returns last element
	got, err = m.DiffStats(ctx, "c", "d")
	if err != nil {
		t.Fatalf("call 3 (beyond): %v", err)
	}
	if got.FilesChanged != 1 {
		t.Errorf("call 3 (beyond): FilesChanged = %d, want 1 (last element)", got.FilesChanged)
	}
	if m.DiffStatsCount != 3 {
		t.Errorf("DiffStatsCount = %d, want 3", m.DiffStatsCount)
	}
}

// TestMockGitClient_DiffStats_Error verifies error return from indexed errors.
func TestMockGitClient_DiffStats_Error(t *testing.T) {
	m := &MockGitClient{
		DiffStatsErrors: []error{nil, fmt.Errorf("mock diff error")},
		DiffStatsResults: []*runner.DiffStats{
			{FilesChanged: 1},
		},
	}
	ctx := context.Background()

	// First call: no error
	got, err := m.DiffStats(ctx, "a", "b")
	if err != nil {
		t.Fatalf("call 1: unexpected error: %v", err)
	}
	if got.FilesChanged != 1 {
		t.Errorf("call 1: FilesChanged = %d, want 1", got.FilesChanged)
	}

	// Second call: error
	_, err = m.DiffStats(ctx, "b", "c")
	if err == nil {
		t.Fatal("call 2: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "mock diff error") {
		t.Errorf("call 2: error = %q, want containing %q", err.Error(), "mock diff error")
	}
}
