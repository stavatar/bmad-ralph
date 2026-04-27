package testutil

import (
	"context"

	"github.com/bmad-ralph/bmad-ralph/runner"
)

// Compile-time interface check.
var _ runner.GitClient = (*MockGitClient)(nil)

// MockGitClient implements runner.GitClient with sequence-based responses
// and call tracking for unit tests. Zero value returns healthy/empty/nil.
type MockGitClient struct {
	HealthCheckErrors   []error             // sequence of errors to return; returns nil beyond slice length
	HeadCommits         []string            // sequence of SHAs to return
	HeadCommitErrors    []error             // sequence of errors for HeadCommit (parallel to HeadCommits)
	RestoreCleanError   error               // single error value for RestoreClean
	DiffStatsResults    []*runner.DiffStats // sequence of DiffStats to return (indexed)
	DiffStatsErrors     []error             // sequence of errors for DiffStats (indexed)
	LogOnelineResponses [][]string          // sequence of log line slices to return (indexed)
	LogOnelineErrors    []error             // sequence of errors for LogOneline (indexed)
	DirtyFilesResults   [][]string          // sequence of dirty file lists to return (indexed)
	DirtyFilesErrors    []error             // sequence of errors for DirtyFiles (indexed)
	AutoCommitErrors    []error             // sequence of errors for AutoCommit (indexed)

	HealthCheckCount  int // tracks HealthCheck calls
	HeadCommitCount   int // tracks HeadCommit calls
	RestoreCleanCount int // tracks RestoreClean calls
	DiffStatsCount    int // tracks DiffStats calls
	LogOnelineCount   int // tracks LogOneline calls
	DirtyFilesCount   int // tracks DirtyFiles calls
	AutoCommitCount   int // tracks AutoCommit calls

	// Story 29-4 (E-1b): git stash/pop infrastructure for env-fix.
	StashRefs      []string // sequence of stash refs to return
	StashErrors    []error  // sequence of errors for Stash (parallel to StashRefs)
	StashMessages  []string // tracks Stash message arguments (for assertion)
	StashCount     int      // tracks Stash calls
	StashPopErrors []error  // sequence of errors for StashPop
	StashPopRefs   []string // tracks StashPop ref arguments
	StashPopCount  int      // tracks StashPop calls

	// Story 31-2 (Epic 31): Git.LogForTask mock — sequence-of-responses pattern.
	LogForTaskResponses [][]string // sequence of commit-subject slices to return (indexed by call)
	LogForTaskErrors    []error    // sequence of errors for LogForTask (parallel to Responses)
	LogForTaskHashes    []string   // tracks taskHash argument per call (for assertions)
	LogForTaskCount     int        // tracks LogForTask calls
}

// HealthCheck returns the next error from HealthCheckErrors sequence.
// Returns nil if index exceeds slice length or slice is empty.
func (m *MockGitClient) HealthCheck(_ context.Context) error {
	idx := m.HealthCheckCount
	m.HealthCheckCount++
	if idx < len(m.HealthCheckErrors) {
		return m.HealthCheckErrors[idx]
	}
	return nil
}

// HeadCommit returns the next SHA from HeadCommits sequence.
// If HeadCommitErrors has a non-nil entry at the current index, returns ("", err).
// If index exceeds slice length, returns the last element (or "" if empty).
func (m *MockGitClient) HeadCommit(_ context.Context) (string, error) {
	idx := m.HeadCommitCount
	m.HeadCommitCount++
	if idx < len(m.HeadCommitErrors) && m.HeadCommitErrors[idx] != nil {
		return "", m.HeadCommitErrors[idx]
	}
	if len(m.HeadCommits) == 0 {
		return "", nil
	}
	if idx < len(m.HeadCommits) {
		return m.HeadCommits[idx], nil
	}
	return m.HeadCommits[len(m.HeadCommits)-1], nil
}

// RestoreClean returns RestoreCleanError (nil by default).
func (m *MockGitClient) RestoreClean(_ context.Context) error {
	m.RestoreCleanCount++
	return m.RestoreCleanError
}

// LogOneline returns the next response from LogOnelineResponses/LogOnelineErrors sequence.
// If index exceeds slice length, returns the last element (same pattern as HeadCommit).
func (m *MockGitClient) LogOneline(_ context.Context, _ int) ([]string, error) {
	idx := m.LogOnelineCount
	m.LogOnelineCount++
	if idx < len(m.LogOnelineErrors) && m.LogOnelineErrors[idx] != nil {
		return nil, m.LogOnelineErrors[idx]
	}
	if len(m.LogOnelineResponses) == 0 {
		return nil, nil
	}
	if idx < len(m.LogOnelineResponses) {
		return m.LogOnelineResponses[idx], nil
	}
	return m.LogOnelineResponses[len(m.LogOnelineResponses)-1], nil
}

// DirtyFiles returns the next result from DirtyFilesResults/DirtyFilesErrors sequence.
// If index exceeds slice length, returns the last element (same pattern as HeadCommit).
func (m *MockGitClient) DirtyFiles(_ context.Context) ([]string, error) {
	idx := m.DirtyFilesCount
	m.DirtyFilesCount++
	if idx < len(m.DirtyFilesErrors) && m.DirtyFilesErrors[idx] != nil {
		return nil, m.DirtyFilesErrors[idx]
	}
	if len(m.DirtyFilesResults) == 0 {
		return nil, nil
	}
	if idx < len(m.DirtyFilesResults) {
		return m.DirtyFilesResults[idx], nil
	}
	return m.DirtyFilesResults[len(m.DirtyFilesResults)-1], nil
}

// AutoCommit returns the next error from AutoCommitErrors sequence.
// Returns nil if index exceeds slice length or slice is empty.
func (m *MockGitClient) AutoCommit(_ context.Context, _ string) error {
	idx := m.AutoCommitCount
	m.AutoCommitCount++
	if idx < len(m.AutoCommitErrors) {
		return m.AutoCommitErrors[idx]
	}
	return nil
}

// EnsureTaskMarker is a no-op for mock — marker amend not needed in tests.
func (m *MockGitClient) EnsureTaskMarker(_ context.Context, _ string) error {
	return nil
}

// DiffStats returns the next result from DiffStatsResults/DiffStatsErrors sequence.
// If index exceeds slice length, returns the last element (same pattern as HeadCommit).
func (m *MockGitClient) DiffStats(_ context.Context, _, _ string) (*runner.DiffStats, error) {
	idx := m.DiffStatsCount
	m.DiffStatsCount++
	if idx < len(m.DiffStatsErrors) && m.DiffStatsErrors[idx] != nil {
		return nil, m.DiffStatsErrors[idx]
	}
	if len(m.DiffStatsResults) == 0 {
		return nil, nil // unconfigured: fail-open (PreFlightCheck skips empty-commit check)
	}
	if idx < len(m.DiffStatsResults) {
		return m.DiffStatsResults[idx], nil
	}
	return m.DiffStatsResults[len(m.DiffStatsResults)-1], nil
}

// Stash returns the next ref/error from sequences. Tracks call count and message.
// Story 29-4 (E-1b). Zero-value slices yield ("", nil) — clean-worktree behavior,
// which preserves backwards compat with existing tests that do not configure Stash.
func (m *MockGitClient) Stash(_ context.Context, message string) (string, error) {
	idx := m.StashCount
	m.StashCount++
	m.StashMessages = append(m.StashMessages, message)
	if idx < len(m.StashErrors) && m.StashErrors[idx] != nil {
		return "", m.StashErrors[idx]
	}
	if len(m.StashRefs) == 0 {
		return "", nil // unconfigured: clean worktree behavior
	}
	if idx < len(m.StashRefs) {
		return m.StashRefs[idx], nil
	}
	return m.StashRefs[len(m.StashRefs)-1], nil
}

// StashPop returns the next error from StashPopErrors sequence. Tracks call count and ref.
// Story 29-4 (E-1b). Empty stashRef is a no-op (mirrors ExecGitClient behavior).
func (m *MockGitClient) StashPop(_ context.Context, stashRef string) error {
	idx := m.StashPopCount
	m.StashPopCount++
	m.StashPopRefs = append(m.StashPopRefs, stashRef)
	if idx < len(m.StashPopErrors) {
		return m.StashPopErrors[idx]
	}
	return nil
}

// LogForTask returns the next response from LogForTaskResponses/LogForTaskErrors
// sequence (Story 31-2 / Epic 31). Records taskHash and call count. Zero-value
// (no Responses configured) yields ([]string{}, nil) — graceful empty so existing
// tests that don't configure this method continue to work without the diagnostic
// Recent Commits section.
func (m *MockGitClient) LogForTask(_ context.Context, taskHash string, _ int) ([]string, error) {
	idx := m.LogForTaskCount
	m.LogForTaskCount++
	m.LogForTaskHashes = append(m.LogForTaskHashes, taskHash)
	if idx < len(m.LogForTaskErrors) && m.LogForTaskErrors[idx] != nil {
		return nil, m.LogForTaskErrors[idx]
	}
	if len(m.LogForTaskResponses) == 0 {
		return []string{}, nil
	}
	if idx < len(m.LogForTaskResponses) {
		return m.LogForTaskResponses[idx], nil
	}
	return m.LogForTaskResponses[len(m.LogForTaskResponses)-1], nil
}
