package runner

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// findingsTestFile writes content to a temp file and returns its path.
func findingsTestFile(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "review-findings.md")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("findingsTestFile: write: %v", err)
	}
	return path
}

// readFindingsFile reads and returns the content of path, failing the test on error.
func readFindingsFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("readFindingsFile: %v", err)
	}
	return string(data)
}

// --- NumberFindings tests ---

func TestNumberFindings_Basic(t *testing.T) {
	content := `### [CRITICAL] Missing auth check
Some description here.

### [MAJOR] No error handling
Another description.

### [MINOR] Unused variable
Small issue.
`
	path := findingsTestFile(t, content)

	if err := NumberFindings(path); err != nil {
		t.Fatalf("NumberFindings: unexpected error: %v", err)
	}

	got := readFindingsFile(t, path)

	// Each header must have inline finding comment.
	if !strings.Contains(got, "### [CRITICAL] Missing auth check <!-- finding:1 -->") {
		t.Errorf("expected finding:1 on CRITICAL header, got:\n%s", got)
	}
	if !strings.Contains(got, "### [MAJOR] No error handling <!-- finding:2 -->") {
		t.Errorf("expected finding:2 on MAJOR header, got:\n%s", got)
	}
	if !strings.Contains(got, "### [MINOR] Unused variable <!-- finding:3 -->") {
		t.Errorf("expected finding:3 on MINOR header, got:\n%s", got)
	}

	// Exactly 3 finding comments total.
	if strings.Count(got, "<!-- finding:") != 3 {
		t.Errorf("expected 3 finding comments, got %d in:\n%s", strings.Count(got, "<!-- finding:"), got)
	}
}

func TestNumberFindings_Idempotent(t *testing.T) {
	content := `### [MAJOR] Issue one
Details.

### [MINOR] Issue two
Details.

### [CRITICAL] Issue three
Details.
`
	path := findingsTestFile(t, content)

	// First call.
	if err := NumberFindings(path); err != nil {
		t.Fatalf("first NumberFindings: %v", err)
	}
	after1 := readFindingsFile(t, path)

	// Second call.
	if err := NumberFindings(path); err != nil {
		t.Fatalf("second NumberFindings: %v", err)
	}
	after2 := readFindingsFile(t, path)

	// Results must be identical.
	if after1 != after2 {
		t.Errorf("NumberFindings not idempotent:\nafter 1st call:\n%s\nafter 2nd call:\n%s", after1, after2)
	}

	// Exactly 3 comments — no duplicates.
	if strings.Count(after2, "<!-- finding:") != 3 {
		t.Errorf("expected exactly 3 finding comments after 2nd call, got %d in:\n%s",
			strings.Count(after2, "<!-- finding:"), after2)
	}

	// Numbers must be 1, 2, 3 — not 4, 5, 6.
	if !strings.Contains(after2, "<!-- finding:1 -->") {
		t.Errorf("missing finding:1 in:\n%s", after2)
	}
	if !strings.Contains(after2, "<!-- finding:2 -->") {
		t.Errorf("missing finding:2 in:\n%s", after2)
	}
	if !strings.Contains(after2, "<!-- finding:3 -->") {
		t.Errorf("missing finding:3 in:\n%s", after2)
	}
	if strings.Contains(after2, "<!-- finding:4 -->") {
		t.Errorf("found unexpected finding:4 (duplicate numbering) in:\n%s", after2)
	}
}

func TestNumberFindings_NoHeaders(t *testing.T) {
	content := "## Regular section\n\nSome text without severity headers.\n"
	path := findingsTestFile(t, content)

	if err := NumberFindings(path); err != nil {
		t.Fatalf("NumberFindings: unexpected error: %v", err)
	}

	got := readFindingsFile(t, path)
	if got != content {
		t.Errorf("expected file unchanged, got:\n%s", got)
	}
	if strings.Contains(got, "<!-- finding:") {
		t.Errorf("expected no finding comments, got:\n%s", got)
	}
}

// TestNumberFindings_AbsentFile_NoError (Story 32-7 AC-4): an absent
// review-findings.md is a no-op success — Story 32-7 changed the contract
// from `wantErr` (legacy) to `wantNil` so callers can invoke NumberFindings
// unconditionally without pre-stat'ing the file.
func TestNumberFindings_AbsentFile_NoError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nonexistent.md")

	err := NumberFindings(path)
	if err != nil {
		t.Errorf("expected nil for absent file (Story 32-7 idempotent contract), got %v", err)
	}
}

// --- RemoveFindings tests ---

// threeNumberedFindings is a canonical 3-finding file used across RemoveFindings tests.
const threeNumberedFindings = `### [CRITICAL] Auth bypass <!-- finding:1 -->
- **Описание**: Missing authentication check.
- **Агент**: security-agent

### [MAJOR] Nil pointer dereference <!-- finding:2 -->
- **Описание**: Pointer used without nil guard.
- **Агент**: static-analyzer

### [MINOR] Unused import <!-- finding:3 -->
- **Описание**: Dead code.
- **Агент**: lint-agent
`

func TestRemoveFindings_ByID(t *testing.T) {
	path := findingsTestFile(t, threeNumberedFindings)

	remaining, err := RemoveFindings(path, []int{2})
	if err != nil {
		t.Fatalf("RemoveFindings: unexpected error: %v", err)
	}

	// Returned slice must have 2 findings.
	if len(remaining) != 2 {
		t.Errorf("expected 2 remaining findings, got %d", len(remaining))
	}

	got := readFindingsFile(t, path)

	// Finding 2 must be absent.
	if strings.Contains(got, "<!-- finding:2 -->") {
		t.Errorf("expected finding:2 removed from file, but still present:\n%s", got)
	}
	if strings.Contains(got, "Nil pointer dereference") {
		t.Errorf("expected finding 2 content removed from file, but still present:\n%s", got)
	}

	// Findings 1 and 3 must remain.
	if !strings.Contains(got, "<!-- finding:1 -->") {
		t.Errorf("expected finding:1 to remain in file:\n%s", got)
	}
	if !strings.Contains(got, "<!-- finding:3 -->") {
		t.Errorf("expected finding:3 to remain in file:\n%s", got)
	}

	// Verify returned slice severities, descriptions, and agent fields.
	if remaining[0].Severity != "CRITICAL" {
		t.Errorf("remaining[0].Severity = %q, want CRITICAL", remaining[0].Severity)
	}
	if remaining[0].Description != "Auth bypass" {
		t.Errorf("remaining[0].Description = %q, want %q", remaining[0].Description, "Auth bypass")
	}
	if remaining[0].Agent != "security-agent" {
		t.Errorf("remaining[0].Agent = %q, want %q", remaining[0].Agent, "security-agent")
	}
	if remaining[1].Severity != "MINOR" {
		t.Errorf("remaining[1].Severity = %q, want MINOR", remaining[1].Severity)
	}
	if remaining[1].Description != "Unused import" {
		t.Errorf("remaining[1].Description = %q, want %q", remaining[1].Description, "Unused import")
	}
	if remaining[1].Agent != "lint-agent" {
		t.Errorf("remaining[1].Agent = %q, want %q", remaining[1].Agent, "lint-agent")
	}
}

func TestRemoveFindings_NotFound(t *testing.T) {
	path := findingsTestFile(t, threeNumberedFindings)

	remaining, err := RemoveFindings(path, []int{5})
	if err != nil {
		t.Fatalf("RemoveFindings: unexpected error: %v", err)
	}

	// File must be unchanged.
	got := readFindingsFile(t, path)
	if got != threeNumberedFindings {
		t.Errorf("expected file unchanged, got:\n%s", got)
	}

	// All 3 findings must be returned.
	if len(remaining) != 3 {
		t.Errorf("expected 3 remaining findings, got %d", len(remaining))
	}
}

func TestRemoveFindings_AllRemoved(t *testing.T) {
	path := findingsTestFile(t, threeNumberedFindings)

	remaining, err := RemoveFindings(path, []int{1, 2, 3})
	if err != nil {
		t.Fatalf("RemoveFindings: unexpected error: %v", err)
	}

	// Returned slice must be nil or empty.
	if len(remaining) != 0 {
		t.Errorf("expected empty/nil remaining findings, got %d: %v", len(remaining), remaining)
	}

	// File must be empty (or only preamble).
	got := readFindingsFile(t, path)
	if strings.Contains(got, "### [") {
		t.Errorf("expected no severity headers after removing all, got:\n%s", got)
	}
	if strings.Contains(got, "<!-- finding:") {
		t.Errorf("expected no finding comments after removing all, got:\n%s", got)
	}
}

// TestRemoveFindings_AbsentFile_NoError (Story 32-7 AC-4): an absent
// review-findings.md is a no-op success returning (nil, nil). Symmetric with
// TestNumberFindings_AbsentFile_NoError — same contract update.
func TestRemoveFindings_AbsentFile_NoError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nonexistent.md")

	result, err := RemoveFindings(path, []int{1})
	if err != nil {
		t.Errorf("expected nil for absent file (Story 32-7 idempotent contract), got %v", err)
	}
	if result != nil {
		t.Errorf("expected nil result for absent file, got: %v", result)
	}
}

// --- hallucinationHash tests ---

func TestHallucinationHash_OrderIndependent(t *testing.T) {
	f1 := ReviewFinding{Severity: "MAJOR", Description: "Missing error handling", Agent: "quality"}
	f2 := ReviewFinding{Severity: "MINOR", Description: "Unused variable", Agent: "lint"}

	h1 := hallucinationHash([]ReviewFinding{f1, f2})
	h2 := hallucinationHash([]ReviewFinding{f2, f1})

	if h1 != h2 {
		t.Errorf("hallucinationHash not order-independent: %q vs %q", h1, h2)
	}
	if len(h1) != 16 {
		t.Errorf("expected 16 hex chars, got %d: %q", len(h1), h1)
	}
}

func TestHallucinationHash_Different(t *testing.T) {
	fa := []ReviewFinding{{Severity: "MAJOR", Description: "missing error handling", Agent: ""}}
	fb := []ReviewFinding{{Severity: "MAJOR", Description: "wrong return value", Agent: ""}}

	ha := hallucinationHash(fa)
	hb := hallucinationHash(fb)

	if ha == hb {
		t.Errorf("expected different hashes for different findings, both got %q", ha)
	}
}

func TestHallucinationHash_FileLineExcluded(t *testing.T) {
	f1 := ReviewFinding{Severity: "MAJOR", Description: "issue", Agent: "", File: "foo.go", Line: 10}
	f2 := ReviewFinding{Severity: "MAJOR", Description: "issue", Agent: "", File: "bar.go", Line: 99}

	h1 := hallucinationHash([]ReviewFinding{f1})
	h2 := hallucinationHash([]ReviewFinding{f2})

	if h1 != h2 {
		t.Errorf("File/Line must not affect hash: %q vs %q", h1, h2)
	}
}

// --- parseInvalidFindingIDs tests ---

func TestParseInvalidFindingIDs_Basic(t *testing.T) {
	input := "some output\n[FINDINGS_INVALID: id=2 reason=already implemented]\nmore"
	got := parseInvalidFindingIDs(input)
	if len(got) != 1 || got[0] != 2 {
		t.Errorf("parseInvalidFindingIDs basic = %v, want [2]", got)
	}
}

func TestParseInvalidFindingIDs_Multiple(t *testing.T) {
	input := "[FINDINGS_INVALID: id=3 reason=test passes] and [FINDINGS_INVALID: id=1 reason=already fixed]"
	got := parseInvalidFindingIDs(input)
	if len(got) != 2 || got[0] != 1 || got[1] != 3 {
		t.Errorf("parseInvalidFindingIDs multiple = %v, want [1 3]", got)
	}
}

func TestParseInvalidFindingIDs_Dedup(t *testing.T) {
	input := "[FINDINGS_INVALID: id=2 reason=first] and [FINDINGS_INVALID: id=2 reason=second]"
	got := parseInvalidFindingIDs(input)
	if len(got) != 1 || got[0] != 2 {
		t.Errorf("parseInvalidFindingIDs dedup = %v, want [2]", got)
	}
}

func TestParseInvalidFindingIDs_Invalid(t *testing.T) {
	input := "[FINDINGS_INVALID: ]"
	got := parseInvalidFindingIDs(input)
	if got != nil {
		t.Errorf("parseInvalidFindingIDs invalid = %v, want nil", got)
	}
}

func TestParseInvalidFindingIDs_Empty(t *testing.T) {
	got := parseInvalidFindingIDs("")
	if got != nil {
		t.Errorf("parseInvalidFindingIDs empty = %v, want nil", got)
	}
}

func TestFindingsInvalidRe_Captures(t *testing.T) {
	input := "[FINDINGS_INVALID: id=5 reason=error handling already present at line 47]"
	m := findingsInvalidRe.FindStringSubmatch(input)
	if m == nil {
		t.Fatal("findingsInvalidRe did not match valid marker")
	}
	if m[1] != "5" {
		t.Errorf("findingsInvalidRe capture = %q, want %q", m[1], "5")
	}
}

func TestFindingsInvalidRe_RejectsMalformed(t *testing.T) {
	// No id= field.
	input := "[FINDINGS_INVALID: reason=something]"
	m := findingsInvalidRe.FindStringSubmatch(input)
	if m != nil {
		t.Errorf("findingsInvalidRe should not match malformed marker, got: %v", m)
	}
}

// --- Story 32-7: idempotent findings file lifecycle tests ---

// TestRemoveFindings_PresentFile_Removes (AC-5): existing file with numbered
// findings still works correctly after the absent-file guard — the present
// path is unchanged.
func TestRemoveFindings_PresentFile_Removes(t *testing.T) {
	path := findingsTestFile(t, threeNumberedFindings)
	remaining, err := RemoveFindings(path, []int{2})
	if err != nil {
		t.Fatalf("RemoveFindings: unexpected error: %v", err)
	}
	if len(remaining) != 2 {
		t.Errorf("len(remaining) = %d, want 2", len(remaining))
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "<!-- finding:2 -->") {
		t.Errorf("removed finding:2 still present in file:\n%s", data)
	}
}

// TestNumberFindings_PresentFile_Numbers (AC-5): existing file without
// finding-comments gets them assigned — present path unaffected by
// Story 32-7 absent-file guard.
func TestNumberFindings_PresentFile_Numbers(t *testing.T) {
	content := "### [HIGH] First\nbody\n\n### [LOW] Second\nbody\n"
	path := findingsTestFile(t, content)
	if err := NumberFindings(path); err != nil {
		t.Fatalf("NumberFindings: unexpected error: %v", err)
	}
	data, _ := os.ReadFile(path)
	got := string(data)
	if !strings.Contains(got, "<!-- finding:1 -->") {
		t.Errorf("missing <!-- finding:1 --> after numbering:\n%s", got)
	}
	if !strings.Contains(got, "<!-- finding:2 -->") {
		t.Errorf("missing <!-- finding:2 --> after numbering:\n%s", got)
	}
}

// TestRemoveFindings_PermissionDenied_WrapsError (AC-6): real I/O failure
// (read on chmod 0000 file) still wraps with "runner: remove findings:" prefix
// — Story 32-7 absent-file guard does NOT swallow non-NotExist errors.
//
// Skipped on Windows where chmod 0 doesn't deny read for the owner.
func TestRemoveFindings_PermissionDenied_WrapsError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skipf("chmod 0 does not deny read on Windows (NTFS ACLs ignore Unix mode bits)")
	}
	path := findingsTestFile(t, threeNumberedFindings)
	if err := os.Chmod(path, 0000); err != nil {
		t.Fatalf("Chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0644) }) // restore so t.TempDir cleanup works

	_, err := RemoveFindings(path, []int{1})
	if err == nil {
		t.Fatal("RemoveFindings: want permission error, got nil")
	}
	if errors.Is(err, os.ErrNotExist) {
		t.Errorf("err must NOT be os.ErrNotExist (this is permission denied): %v", err)
	}
	if !strings.Contains(err.Error(), "runner: remove findings:") {
		t.Errorf("error missing 'runner: remove findings:' prefix: %v", err)
	}
}

// TestNumberFindings_PermissionDenied_WrapsError (AC-6): symmetric.
func TestNumberFindings_PermissionDenied_WrapsError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skipf("chmod 0 does not deny read on Windows (NTFS ACLs ignore Unix mode bits)")
	}
	path := findingsTestFile(t, "### [HIGH] First\nbody\n")
	if err := os.Chmod(path, 0000); err != nil {
		t.Fatalf("Chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0644) })

	err := NumberFindings(path)
	if err == nil {
		t.Fatal("NumberFindings: want permission error, got nil")
	}
	if errors.Is(err, os.ErrNotExist) {
		t.Errorf("err must NOT be os.ErrNotExist (this is permission denied): %v", err)
	}
	if !strings.Contains(err.Error(), "runner: number findings:") {
		t.Errorf("error missing 'runner: number findings:' prefix: %v", err)
	}
}

// TestRemoveFindings_FileIsDirectory_WrapsError (AC-6b): when findingsPath
// is a directory rather than a regular file, os.ReadFile returns a non-
// NotExist error which must surface with the "runner: remove findings:"
// wrap. Portable cross-platform (no chmod tricks needed).
func TestRemoveFindings_FileIsDirectory_WrapsError(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "review-findings.md")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	_, err := RemoveFindings(dir, []int{1})
	if err == nil {
		t.Fatal("RemoveFindings: want error for file-is-directory, got nil")
	}
	if errors.Is(err, os.ErrNotExist) {
		t.Errorf("err must NOT be os.ErrNotExist (path exists, just wrong type): %v", err)
	}
	if !strings.Contains(err.Error(), "runner: remove findings:") {
		t.Errorf("error missing 'runner: remove findings:' prefix: %v", err)
	}
}

// TestNumberFindings_FileIsDirectory_WrapsError (AC-6b): symmetric.
func TestNumberFindings_FileIsDirectory_WrapsError(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "review-findings.md")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	err := NumberFindings(dir)
	if err == nil {
		t.Fatal("NumberFindings: want error for file-is-directory, got nil")
	}
	if errors.Is(err, os.ErrNotExist) {
		t.Errorf("err must NOT be os.ErrNotExist (path exists, just wrong type): %v", err)
	}
	if !strings.Contains(err.Error(), "runner: number findings:") {
		t.Errorf("error missing 'runner: number findings:' prefix: %v", err)
	}
}
