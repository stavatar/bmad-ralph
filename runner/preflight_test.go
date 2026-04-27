package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTaskHash_Variants verifies TaskHash strips prefixes and returns deterministic 6-char hex (AC#1, AC#2).
func TestTaskHash_Variants(t *testing.T) {
	t.Parallel()

	// Pre-compute expected hash for "Add validation"
	h := sha256.Sum256([]byte("Add validation"))
	expectedHash := hex.EncodeToString(h[:])[:6]

	cases := []struct {
		name     string
		input    string
		wantHash string
	}{
		{"open prefix stripped", "- [ ] Add validation", expectedHash},
		{"done prefix stripped", "- [x] Add validation", expectedHash},
		{"no prefix same hash", "Add validation", expectedHash},
		{"different text different hash", "- [ ] Delete user", ""},
		{"empty string", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := TaskHash(tc.input)
			if len(got) != 6 {
				t.Fatalf("TaskHash(%q) length = %d, want 6", tc.input, len(got))
			}
			// Verify lowercase hex
			for _, c := range got {
				if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
					t.Errorf("TaskHash(%q) = %q contains non-lowercase-hex char %q", tc.input, got, string(c))
				}
			}
			if tc.wantHash != "" && got != tc.wantHash {
				t.Errorf("TaskHash(%q) = %q, want %q", tc.input, got, tc.wantHash)
			}
		})
	}

	// AC#2: open and done prefix produce same hash
	openHash := TaskHash("- [ ] Add validation")
	doneHash := TaskHash("- [x] Add validation")
	bareHash := TaskHash("Add validation")
	if openHash != doneHash {
		t.Errorf("open hash %q != done hash %q", openHash, doneHash)
	}
	if openHash != bareHash {
		t.Errorf("open hash %q != bare hash %q", openHash, bareHash)
	}
}

// TestTaskHash_Determinism verifies same input produces same output (AC#1).
func TestTaskHash_Determinism(t *testing.T) {
	t.Parallel()
	h1 := TaskHash("- [ ] Implement login")
	h2 := TaskHash("- [ ] Implement login")
	if h1 != h2 {
		t.Errorf("non-deterministic: %q != %q", h1, h2)
	}
}

// mockLogOnelineGit implements GitClient for PreFlightCheck tests.
type mockLogOnelineGit struct {
	lines         []string
	err           error
	dirtyFiles    []string
	dirtyErr      error
	autoCommitErr error
	diffStats     *DiffStats
	diffStatsErr  error
}

func (m *mockLogOnelineGit) HealthCheck(_ context.Context) error          { return nil }
func (m *mockLogOnelineGit) HeadCommit(_ context.Context) (string, error) { return "", nil }
func (m *mockLogOnelineGit) RestoreClean(_ context.Context) error         { return nil }
func (m *mockLogOnelineGit) DiffStats(_ context.Context, _, _ string) (*DiffStats, error) {
	return m.diffStats, m.diffStatsErr
}
func (m *mockLogOnelineGit) LogOneline(_ context.Context, _ int) ([]string, error) {
	return m.lines, m.err
}
func (m *mockLogOnelineGit) DirtyFiles(_ context.Context) ([]string, error) {
	return m.dirtyFiles, m.dirtyErr
}
func (m *mockLogOnelineGit) AutoCommit(_ context.Context, _ string) error {
	return m.autoCommitErr
}
func (m *mockLogOnelineGit) EnsureTaskMarker(_ context.Context, _ string) error { return nil }
func (m *mockLogOnelineGit) Stash(_ context.Context, _ string) (string, error)  { return "", nil }
func (m *mockLogOnelineGit) StashPop(_ context.Context, _ string) error         { return nil }
func (m *mockLogOnelineGit) LogForTask(_ context.Context, _ string, _ int) ([]string, error) {
	return []string{}, nil
}

// TestPreFlightCheck_Skip verifies skip when commit found and no findings (AC#4).
func TestPreFlightCheck_Skip(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	taskText := "- [ ] Add validation"
	hash := TaskHash(taskText)
	marker := "[task:" + hash + "]"

	mock := &mockLogOnelineGit{
		lines: []string{
			"abc1234 feat: add validation " + marker,
			"def5678 fix: typo",
		},
		diffStats: &DiffStats{FilesChanged: 3}, // real commit with file changes
	}

	skip, reason := PreFlightCheck(context.Background(), mock, taskText, tmpDir)
	if !skip {
		t.Errorf("expected skip=true, got false; reason=%q", reason)
	}
	if !strings.Contains(reason, "commit found, no findings") {
		t.Errorf("reason should contain 'commit found, no findings', got %q", reason)
	}
}

// TestPreFlightCheck_ProceedWithFindings verifies proceed when commit found but findings exist (AC#5).
func TestPreFlightCheck_ProceedWithFindings(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	taskText := "- [ ] Add validation"
	hash := TaskHash(taskText)
	marker := "[task:" + hash + "]"

	// Create review-findings.md with content
	findingsPath := filepath.Join(tmpDir, "review-findings.md")
	if err := os.WriteFile(findingsPath, []byte("### Finding 1\nSome issue"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	mock := &mockLogOnelineGit{
		lines: []string{"abc1234 feat: add validation " + marker},
	}

	skip, reason := PreFlightCheck(context.Background(), mock, taskText, tmpDir)
	if skip {
		t.Errorf("expected skip=false when findings exist, got true")
	}
	if !strings.Contains(reason, "commit found but findings exist") {
		t.Errorf("reason should contain 'commit found but findings exist', got %q", reason)
	}
}

// TestPreFlightCheck_ProceedNoCommit verifies proceed when no matching commit (AC#6).
func TestPreFlightCheck_ProceedNoCommit(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	taskText := "- [ ] Add validation"

	mock := &mockLogOnelineGit{
		lines: []string{"abc1234 fix: unrelated change", "def5678 refactor: cleanup"},
	}

	skip, reason := PreFlightCheck(context.Background(), mock, taskText, tmpDir)
	if skip {
		t.Errorf("expected skip=false when no matching commit, got true")
	}
	if !strings.Contains(reason, "no matching commit") {
		t.Errorf("reason should contain 'no matching commit', got %q", reason)
	}
}

// TestPreFlightCheck_CommitFound_DirtyProjectFiles verifies proceed when project files are dirty.
func TestPreFlightCheck_CommitFound_DirtyProjectFiles(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	taskText := "- [ ] Add validation"
	hash := TaskHash(taskText)
	marker := "[task:" + hash + "]"

	mock := &mockLogOnelineGit{
		lines:      []string{"abc1234 feat: add validation " + marker},
		dirtyFiles: []string{"src/handler.go"},
	}

	skip, reason := PreFlightCheck(context.Background(), mock, taskText, tmpDir)
	if skip {
		t.Errorf("expected skip=false when project files dirty, got true")
	}
	if !strings.Contains(reason, "dirty") {
		t.Errorf("reason should contain 'dirty', got %q", reason)
	}
}

// TestPreFlightCheck_CommitFound_DirtyRalphOnly verifies skip=true when only ralph-managed files are dirty.
func TestPreFlightCheck_CommitFound_DirtyRalphOnly(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	taskText := "- [ ] Add validation"
	hash := TaskHash(taskText)
	marker := "[task:" + hash + "]"

	mock := &mockLogOnelineGit{
		lines:      []string{"abc1234 feat: add validation " + marker},
		dirtyFiles: []string{"LEARNINGS.md", ".ralph/distill-state.json", "LEARNINGS.md.bak"},
		diffStats:  &DiffStats{FilesChanged: 2}, // real commit with file changes
	}

	skip, reason := PreFlightCheck(context.Background(), mock, taskText, tmpDir)
	if !skip {
		t.Errorf("expected skip=true when only ralph files dirty, got false; reason=%q", reason)
	}
}

// TestPreFlightCheck_CommitFound_UntrackedOnly verifies skip when commit found and only untracked files exist.
func TestPreFlightCheck_CommitFound_UntrackedOnly(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	taskText := "- [ ] Add validation"
	hash := TaskHash(taskText)
	marker := "[task:" + hash + "]"

	mock := &mockLogOnelineGit{
		lines:      []string{"abc1234 feat: add validation " + marker},
		dirtyFiles: nil,                         // DirtyFiles filters out untracked, so returns nil
		diffStats:  &DiffStats{FilesChanged: 1}, // real commit with file changes
	}

	skip, reason := PreFlightCheck(context.Background(), mock, taskText, tmpDir)
	if !skip {
		t.Errorf("expected skip=true when only untracked files, got false; reason=%q", reason)
	}
	if !strings.Contains(reason, "commit found, no findings") {
		t.Errorf("reason should contain 'commit found, no findings', got %q", reason)
	}
}

// TestPreFlightCheck_CommitFound_DirtyFilesError verifies fail-safe proceed on DirtyFiles error.
func TestPreFlightCheck_CommitFound_DirtyFilesError(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	taskText := "- [ ] Add validation"
	hash := TaskHash(taskText)
	marker := "[task:" + hash + "]"

	mock := &mockLogOnelineGit{
		lines:    []string{"abc1234 feat: add validation " + marker},
		dirtyErr: errors.New("git status failed"),
	}

	skip, reason := PreFlightCheck(context.Background(), mock, taskText, tmpDir)
	if skip {
		t.Errorf("expected skip=false on DirtyFiles error (fail-safe), got true")
	}
	if !strings.Contains(reason, "dirty check failed") {
		t.Errorf("reason should contain 'dirty check failed', got %q", reason)
	}
}

// TestPreFlightCheck_DiffStatsError_StillSkips verifies fail-open: when DiffStats fails
// (e.g., initial commit with no parent), pre-flight proceeds normally and returns skip=true.
// We cannot assume the commit is empty just because we cannot compute its diff.
func TestPreFlightCheck_DiffStatsError_StillSkips(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	taskText := "- [ ] Add validation"
	hash := TaskHash(taskText)
	marker := "[task:" + hash + "]"

	mock := &mockLogOnelineGit{
		lines:        []string{"abc1234 feat: initial commit " + marker},
		diffStatsErr: errors.New("unknown revision: abc1234~1"),
	}

	skip, reason := PreFlightCheck(context.Background(), mock, taskText, tmpDir)
	if !skip {
		t.Errorf("expected skip=true on DiffStats error (fail-open), got false; reason=%q", reason)
	}
	if !strings.Contains(reason, "commit found, no findings") {
		t.Errorf("reason should contain 'commit found, no findings', got %q", reason)
	}
}

// TestPreFlightCheck_EmptyCommit_ProceedsToExecute verifies that a commit with zero
// file changes (--allow-empty marker commit) does NOT trigger pre-flight skip.
// Without this guard, review has an empty diff, never marks [x], and the loop repeats.
func TestPreFlightCheck_EmptyCommit_ProceedsToExecute(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	taskText := "- [ ] Add validation"
	hash := TaskHash(taskText)
	marker := "[task:" + hash + "]"

	mock := &mockLogOnelineGit{
		lines:     []string{"abc1234 chore: mark done — deliverables pre-exist " + marker},
		diffStats: &DiffStats{FilesChanged: 0},
	}

	skip, reason := PreFlightCheck(context.Background(), mock, taskText, tmpDir)
	if skip {
		t.Errorf("expected skip=false for empty commit (no file changes), got true")
	}
	if !strings.Contains(reason, "empty commit") {
		t.Errorf("reason should contain 'empty commit', got %q", reason)
	}
}

// TestPreFlightCheck_GitError verifies graceful proceed on git error (AC#7).
func TestPreFlightCheck_GitError(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	taskText := "- [ ] Add validation"

	mock := &mockLogOnelineGit{
		err: errors.New("git not available"),
	}

	skip, reason := PreFlightCheck(context.Background(), mock, taskText, tmpDir)
	if skip {
		t.Errorf("expected skip=false on git error, got true")
	}
	if !strings.Contains(reason, "git log error") {
		t.Errorf("reason should contain 'git log error', got %q", reason)
	}
}

// --- commitOrphanedFixes tests ---

// TestCommitOrphanedFixes_DirtyFiles verifies AutoCommit is called when dirty files exist.
func TestCommitOrphanedFixes_DirtyFiles(t *testing.T) {
	mock := &mockLogOnelineGit{
		dirtyFiles: []string{"file.go"},
	}

	// Use a wrapper mock that tracks AutoCommit calls.
	tracker := &commitTrackingGit{
		mockLogOnelineGit: mock,
	}
	log := NopLogger()

	commitOrphanedFixes(context.Background(), tracker, "abc123", log)

	if tracker.autoCommitCount != 1 {
		t.Errorf("AutoCommit call count = %d, want 1", tracker.autoCommitCount)
	}
}

// TestCommitOrphanedFixes_Clean verifies AutoCommit is NOT called when clean.
func TestCommitOrphanedFixes_Clean(t *testing.T) {
	tracker := &commitTrackingGit{
		mockLogOnelineGit: &mockLogOnelineGit{
			dirtyFiles: nil,
		},
	}
	log := NopLogger()

	commitOrphanedFixes(context.Background(), tracker, "abc123", log)

	if tracker.autoCommitCount != 0 {
		t.Errorf("AutoCommit call count = %d, want 0 (clean)", tracker.autoCommitCount)
	}
}

// TestCommitOrphanedFixes_DirtyFilesError verifies AutoCommit is NOT called on DirtyFiles error.
func TestCommitOrphanedFixes_DirtyFilesError(t *testing.T) {
	tracker := &commitTrackingGit{
		mockLogOnelineGit: &mockLogOnelineGit{
			dirtyErr: errors.New("git status failed"),
		},
	}
	log := NopLogger()

	commitOrphanedFixes(context.Background(), tracker, "abc123", log)

	if tracker.autoCommitCount != 0 {
		t.Errorf("AutoCommit call count = %d, want 0 (DirtyFiles error)", tracker.autoCommitCount)
	}
}

// commitTrackingGit wraps mockLogOnelineGit and tracks AutoCommit calls.
type commitTrackingGit struct {
	*mockLogOnelineGit
	autoCommitCount int
}

func (c *commitTrackingGit) AutoCommit(ctx context.Context, taskHash string) error {
	c.autoCommitCount++
	return c.mockLogOnelineGit.AutoCommit(ctx, taskHash)
}

// TestSmartMergeStatus_Scenarios verifies [x] preservation across merge scenarios (AC#1-#6).
func TestSmartMergeStatus_Scenarios(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		old  string
		new  string
		want string
	}{
		{
			name: "preserves done and keeps open unchanged (AC#1)",
			old:  "- [x] Add validation\n- [ ] Fix bug",
			new:  "- [ ] Add validation\n- [ ] Fix bug\n- [ ] New task",
			want: "- [x] Add validation\n- [ ] Fix bug\n- [ ] New task",
		},
		{
			name: "matches by hash (AC#2)",
			old:  "- [x] Add user validation with tests",
			new:  "- [ ] Add user validation with tests",
			want: "- [x] Add user validation with tests",
		},
		{
			name: "ignores reordering (AC#3)",
			old:  "- [x] Task A\n- [ ] Task B",
			new:  "- [ ] Task B\n- [ ] Task A",
			want: "- [ ] Task B\n- [x] Task A",
		},
		{
			name: "removed tasks silently dropped (AC#4)",
			old:  "- [x] Task A\n- [x] Task B",
			new:  "- [ ] Task A",
			want: "- [x] Task A",
		},
		{
			name: "non-task lines preserved from new (AC#5)",
			old:  "- [x] Task A",
			new:  "## Section\n\n- [ ] Task A\n\n## Another",
			want: "## Section\n\n- [x] Task A\n\n## Another",
		},
		{
			name: "empty old returns new unchanged (AC#6)",
			old:  "",
			new:  "- [ ] Task A\n- [ ] Task B",
			want: "- [ ] Task A\n- [ ] Task B",
		},
		{
			name: "both empty",
			old:  "",
			new:  "",
			want: "",
		},
		{
			name: "no done tasks in old",
			old:  "- [ ] Task A\n- [ ] Task B",
			new:  "- [ ] Task A\n- [ ] Task B",
			want: "- [ ] Task A\n- [ ] Task B",
		},
		{
			name: "multiple done tasks preserved",
			old:  "- [x] Task A\n- [x] Task B\n- [ ] Task C",
			new:  "- [ ] Task A\n- [ ] Task B\n- [ ] Task C",
			want: "- [x] Task A\n- [x] Task B\n- [ ] Task C",
		},
		{
			name: "trailing newline preserved",
			old:  "- [x] Task A\n",
			new:  "- [ ] Task A\n",
			want: "- [x] Task A\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SmartMergeStatus(tc.old, tc.new)
			if got != tc.want {
				t.Errorf("SmartMergeStatus:\n  got:  %q\n  want: %q", got, tc.want)
			}
		})
	}
}

// --- taskHashCommitted tests ---

// stubLogGit embeds nopGitClient and overrides LogOneline for taskHashCommitted tests.
type stubLogGit struct {
	nopGitClient
	lines []string
	err   error
}

func (s *stubLogGit) LogOneline(_ context.Context, _ int) ([]string, error) {
	return s.lines, s.err
}

// TestTaskHashCommitted_Found verifies that true is returned when the task-hash
// marker appears in the git log.
func TestTaskHashCommitted_Found(t *testing.T) {
	t.Parallel()
	taskText := "- [ ] Add validation"
	marker := "[task:" + TaskHash(taskText) + "]"
	git := &stubLogGit{lines: []string{"abc123 some commit " + marker}}
	if !taskHashCommitted(context.Background(), git, taskText) {
		t.Error("taskHashCommitted: want true for task hash in log, got false")
	}
}

// TestTaskHashCommitted_NotFound verifies that false is returned when no matching
// marker is in the log.
func TestTaskHashCommitted_NotFound(t *testing.T) {
	t.Parallel()
	git := &stubLogGit{lines: []string{"abc123 unrelated commit"}}
	if taskHashCommitted(context.Background(), git, "- [ ] Task one") {
		t.Error("taskHashCommitted: want false for no match, got true")
	}
}

// TestTaskHashCommitted_GitError verifies that false is returned on git error
// (best-effort: errors are not propagated).
func TestTaskHashCommitted_GitError(t *testing.T) {
	t.Parallel()
	git := &stubLogGit{err: errors.New("git log failed")}
	if taskHashCommitted(context.Background(), git, "- [ ] Task one") {
		t.Error("taskHashCommitted: want false on git error, got true")
	}
}

// TestTaskHashCommitted_EmptyLog verifies that false is returned for empty log.
func TestTaskHashCommitted_EmptyLog(t *testing.T) {
	t.Parallel()
	git := &stubLogGit{lines: []string{}}
	if taskHashCommitted(context.Background(), git, "- [ ] Task one") {
		t.Error("taskHashCommitted: want false for empty log, got true")
	}
}

// TestTaskHashCommitted_BeyondOldLimit verifies that taskHashCommitted finds a marker
// at position 35 (beyond the old 20-entry limit) in a 50-entry log (Story 27.5 AC-3).
func TestTaskHashCommitted_BeyondOldLimit(t *testing.T) {
	t.Parallel()
	taskText := "- [ ] Task for beyond-limit test"
	marker := fmt.Sprintf("[task:%s]", TaskHash(taskText))
	lines := make([]string, 50)
	for i := range lines {
		lines[i] = fmt.Sprintf("abc%04d commit message %d", i, i)
	}
	lines[34] = fmt.Sprintf("def3456 implement thing %s", marker) // position 35 (0-based index 34)
	git := &stubLogGit{lines: lines}
	if !taskHashCommitted(context.Background(), git, taskText) {
		t.Error("taskHashCommitted: want true for marker at position 35 (beyond old 20-limit), got false")
	}
}

// TestTaskHashCommitted_Beyond50NotFound verifies that false is returned for a
// 50-entry log with no matching marker (Story 27.5 AC-4).
func TestTaskHashCommitted_Beyond50NotFound(t *testing.T) {
	t.Parallel()
	lines := make([]string, 50)
	for i := range lines {
		lines[i] = fmt.Sprintf("abc%04d unrelated commit %d", i, i)
	}
	git := &stubLogGit{lines: lines}
	if taskHashCommitted(context.Background(), git, "- [ ] Task one") {
		t.Error("taskHashCommitted: want false for 50 entries with no marker, got true")
	}
}

// stubLogGitWithLimit is like stubLogGit but captures the limit parameter.
type stubLogGitWithLimit struct {
	nopGitClient
	lines         []string
	err           error
	capturedLimit int
}

func (s *stubLogGitWithLimit) LogOneline(_ context.Context, n int) ([]string, error) {
	s.capturedLimit = n
	return s.lines, s.err
}

// TestPreFlightCheck_LogOnelineLimit verifies that PreFlightCheck uses LogOneline(ctx, 20),
// NOT 50 — guard against accidental scope expansion (Story 27.5 AC-6).
func TestPreFlightCheck_LogOnelineLimit(t *testing.T) {
	t.Parallel()
	git := &stubLogGitWithLimit{lines: []string{}}
	tmpDir := t.TempDir()
	PreFlightCheck(context.Background(), git, "- [ ] Task one", tmpDir)
	if git.capturedLimit != 20 {
		t.Errorf("PreFlightCheck: LogOneline limit = %d, want 20", git.capturedLimit)
	}
}
