package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTestJSONL creates a temp JSONL file from raw line strings.
func writeTestJSONL(t *testing.T, dir string, lines []string) string {
	t.Helper()
	path := filepath.Join(dir, "test-session.jsonl")
	content := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("writeTestJSONL: %v", err)
	}
	return path
}

// toolResultErrorLine builds a JSONL line with a tool_result error containing the given text.
func toolResultErrorLine(text string) string {
	return `{"sessionId":"s1","message":{"role":"assistant","content":[{"type":"tool_result","is_error":true,"content":"` + text + `"}]}}`
}

// toolResultOKLine builds a JSONL line with a non-error tool_result.
func toolResultOKLine(text string) string {
	return `{"sessionId":"s1","message":{"role":"assistant","content":[{"type":"tool_result","is_error":false,"content":"` + text + `"}]}}`
}

func TestDetectEnvIssues_CommandNotFound(t *testing.T) {
	dir := t.TempDir()
	path := writeTestJSONL(t, dir, []string{
		toolResultErrorLine("bash: pnpm: command not found"),
	})

	issues, err := DetectEnvIssues(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 1 {
		t.Fatalf("got %d issues, want 1", len(issues))
	}
	if issues[0].Category != "missing_tool" {
		t.Errorf("category = %q, want %q", issues[0].Category, "missing_tool")
	}
	if !strings.Contains(issues[0].Detail, "command not found") {
		t.Errorf("detail = %q, want to contain %q", issues[0].Detail, "command not found")
	}
	if issues[0].Count != 1 {
		t.Errorf("count = %d, want 1", issues[0].Count)
	}
	if issues[0].FixCmd != "install the missing tool" {
		t.Errorf("fixCmd = %q, want %q", issues[0].FixCmd, "install the missing tool")
	}
	if issues[0].RawError != "bash: pnpm: command not found" {
		t.Errorf("rawError = %q, want %q", issues[0].RawError, "bash: pnpm: command not found")
	}
}

func TestDetectEnvIssues_CannotFindModule(t *testing.T) {
	dir := t.TempDir()
	path := writeTestJSONL(t, dir, []string{
		toolResultErrorLine("Error: Cannot find module 'dotenv'"),
	})

	issues, err := DetectEnvIssues(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 1 {
		t.Fatalf("got %d issues, want 1", len(issues))
	}
	if issues[0].Category != "missing_module" {
		t.Errorf("category = %q, want %q", issues[0].Category, "missing_module")
	}
}

func TestDetectEnvIssues_ECONNREFUSED(t *testing.T) {
	dir := t.TempDir()
	path := writeTestJSONL(t, dir, []string{
		toolResultErrorLine("connect ECONNREFUSED 127.0.0.1:5432"),
	})

	issues, err := DetectEnvIssues(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 1 {
		t.Fatalf("got %d issues, want 1", len(issues))
	}
	if issues[0].Category != "service_down" {
		t.Errorf("category = %q, want %q", issues[0].Category, "service_down")
	}
}

func TestDetectEnvIssues_NotGenerated(t *testing.T) {
	dir := t.TempDir()
	path := writeTestJSONL(t, dir, []string{
		toolResultErrorLine("prisma client not generated"),
	})

	issues, err := DetectEnvIssues(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 1 {
		t.Fatalf("got %d issues, want 1", len(issues))
	}
	if issues[0].Category != "codegen_missing" {
		t.Errorf("category = %q, want %q", issues[0].Category, "codegen_missing")
	}
}

func TestDetectEnvIssues_NodeModulesNotFound(t *testing.T) {
	dir := t.TempDir()
	path := writeTestJSONL(t, dir, []string{
		toolResultErrorLine("node_modules/react not found"),
	})

	issues, err := DetectEnvIssues(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 1 {
		t.Fatalf("got %d issues, want 1", len(issues))
	}
	if issues[0].Category != "missing_deps" {
		t.Errorf("category = %q, want %q", issues[0].Category, "missing_deps")
	}
}

func TestDetectEnvIssues_NoMatch(t *testing.T) {
	dir := t.TempDir()
	path := writeTestJSONL(t, dir, []string{
		toolResultErrorLine("TypeError: undefined is not a function"),
		toolResultErrorLine("assertion failed: expected 3 got 5"),
	})

	issues, err := DetectEnvIssues(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 0 {
		t.Errorf("got %d issues, want 0", len(issues))
	}
}

func TestDetectEnvIssues_Dedup(t *testing.T) {
	dir := t.TempDir()
	lines := make([]string, 5)
	for i := range lines {
		lines[i] = toolResultErrorLine("bash: kubectl: command not found")
	}
	path := writeTestJSONL(t, dir, lines)

	issues, err := DetectEnvIssues(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 1 {
		t.Fatalf("got %d issues, want 1", len(issues))
	}
	if issues[0].Count != 5 {
		t.Errorf("count = %d, want 5", issues[0].Count)
	}
}

func TestDetectEnvIssues_MultipleDifferent(t *testing.T) {
	dir := t.TempDir()
	path := writeTestJSONL(t, dir, []string{
		toolResultErrorLine("bash: docker: command not found"),
		toolResultErrorLine("connect ECONNREFUSED 127.0.0.1:3000"),
	})

	issues, err := DetectEnvIssues(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 2 {
		t.Fatalf("got %d issues, want 2", len(issues))
	}
	// Verify both categories present.
	cats := make(map[string]bool)
	for _, iss := range issues {
		cats[iss.Category] = true
	}
	if !cats["missing_tool"] {
		t.Error("missing category missing_tool")
	}
	if !cats["service_down"] {
		t.Error("missing category service_down")
	}
}

func TestDetectEnvIssues_FileNotFound(t *testing.T) {
	_, err := DetectEnvIssues("/nonexistent/path/session.jsonl")
	if err == nil {
		t.Fatal("expected error for non-existent file, got nil")
	}
	if !strings.Contains(err.Error(), "runner: detect env:") {
		t.Errorf("error = %q, want to contain %q", err.Error(), "runner: detect env:")
	}
	if !strings.Contains(err.Error(), "nonexistent") {
		t.Errorf("error = %q, want to contain inner path %q", err.Error(), "nonexistent")
	}
}

func TestDetectEnvIssues_MalformedJSONL(t *testing.T) {
	dir := t.TempDir()
	path := writeTestJSONL(t, dir, []string{
		"this is not json at all",
		"{ broken json",
		toolResultErrorLine("bash: node: command not found"),
		"",
		`{"sessionId":"s1","message":{"content":"not-an-array"}}`,
	})

	issues, err := DetectEnvIssues(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 1 {
		t.Fatalf("got %d issues, want 1", len(issues))
	}
	if issues[0].Category != "missing_tool" {
		t.Errorf("category = %q, want %q", issues[0].Category, "missing_tool")
	}
}

func TestDetectEnvIssues_EmptyFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.jsonl")
	if err := os.WriteFile(path, []byte(""), 0644); err != nil {
		t.Fatalf("write empty file: %v", err)
	}

	issues, err := DetectEnvIssues(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 0 {
		t.Errorf("got %d issues, want 0", len(issues))
	}
}

func TestDetectEnvIssues_NonErrorToolResult(t *testing.T) {
	dir := t.TempDir()
	path := writeTestJSONL(t, dir, []string{
		toolResultOKLine("bash: docker: command not found"),
	})

	issues, err := DetectEnvIssues(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(issues) != 0 {
		t.Errorf("got %d issues, want 0 (is_error=false should be ignored)", len(issues))
	}
}

// --- Story 26.8: IsDangerousCommand tests ---

// TestIsDangerousCommand_Blacklist verifies each blacklisted pattern is detected (AC-1, AC-2, AC-5).
func TestIsDangerousCommand_Blacklist(t *testing.T) {
	tests := []struct {
		name string
		cmd  string
	}{
		{"rm -rf", "rm -rf /tmp/data"},
		{"drop", "drop table users;"},
		{"--force", "npm install --force"},
		{"reset --hard", "git reset --hard HEAD"},
		{"format", "format C:"},
		{"del /f", "del /f /q temp"},
		{"sudo rm", "sudo rm -r /var/log"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !IsDangerousCommand(tt.cmd) {
				t.Errorf("IsDangerousCommand(%q) = false, want true", tt.cmd)
			}
		})
	}
}

// TestIsDangerousCommand_Safe verifies safe commands return false (AC-4, AC-5).
func TestIsDangerousCommand_Safe(t *testing.T) {
	tests := []struct {
		name string
		cmd  string
	}{
		{"npm install", "npm install pnpm"},
		{"go build", "go build ./..."},
		{"pnpm install", "pnpm install"},
		{"pip install", "pip install requests"},
		{"apt install", "apt install curl"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if IsDangerousCommand(tt.cmd) {
				t.Errorf("IsDangerousCommand(%q) = true, want false", tt.cmd)
			}
		})
	}
}

// TestIsDangerousCommand_CaseInsensitive verifies case-insensitive matching (AC-5).
func TestIsDangerousCommand_CaseInsensitive(t *testing.T) {
	if !IsDangerousCommand("RM -RF /tmp") {
		t.Error("IsDangerousCommand should match uppercase RM -RF")
	}
	if !IsDangerousCommand("SUDO RM /etc/hosts") {
		t.Error("IsDangerousCommand should match uppercase SUDO RM")
	}
}

// TestIsDangerousCommand_EdgeCases verifies word boundary protection (AC-5).
func TestIsDangerousCommand_EdgeCases(t *testing.T) {
	// "format " has trailing space — "information" should NOT match.
	if IsDangerousCommand("information") {
		t.Error("IsDangerousCommand should not match 'information' (trailing space in 'format ')")
	}
	// "drop " has trailing space — "dropdown" should NOT match.
	if IsDangerousCommand("dropdown") {
		t.Error("IsDangerousCommand should not match 'dropdown' (trailing space in 'drop ')")
	}
}

// TestIsDangerousCommand_Empty verifies empty string returns false (AC-5).
func TestIsDangerousCommand_Empty(t *testing.T) {
	if IsDangerousCommand("") {
		t.Error("IsDangerousCommand should return false for empty string")
	}
}

// --- Story 26.7: BuildJSONLPath tests (AC-6, AC-8) ---

// TestBuildJSONLPath_Formats verifies JSONL path construction with various projectRoot formats.
func TestBuildJSONLPath_Formats(t *testing.T) {
	tests := []struct {
		name        string
		projectRoot string
		sessionID   string
		wantSuffix  string // expected suffix after home dir
	}{
		{"unix path", "/home/user/project", "sess1", filepath.Join(".claude", "projects", "home-user-project", "sess1.jsonl")},
		{"windows path", `C:\Users\dev\project`, "sess2", filepath.Join(".claude", "projects", "C--Users-dev-project", "sess2.jsonl")},
		{"mixed separators", "/mnt/c/projects/app", "sess3", filepath.Join(".claude", "projects", "mnt-c-projects-app", "sess3.jsonl")},
		{"leading slashes trimmed", "//double/slash", "s4", filepath.Join(".claude", "projects", "double-slash", "s4.jsonl")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := BuildJSONLPath(tt.projectRoot, tt.sessionID)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.HasSuffix(result, tt.wantSuffix) {
				t.Errorf("BuildJSONLPath(%q, %q) = %q, want suffix %q", tt.projectRoot, tt.sessionID, result, tt.wantSuffix)
			}
		})
	}
}
