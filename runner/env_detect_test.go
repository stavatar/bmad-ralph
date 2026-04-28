package runner

import (
	"bufio"
	"encoding/json"
	"errors"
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

// --- Story 29-3 / E-2b: 7 universal env-pattern tests ---

// TestDetectEnvIssues_UniversalPatterns is the primary E-2b table-driven test.
// Coverage: 7 categories × ≥5 stacks × 30 cases.
// Distribution: 7 missing_tool / 5 missing_module / 4 service_down /
// 6 auth_or_permission / 2 disk_full / 3 port_in_use / 3 memory_exhausted = 30.
// Stacks: Node.js, Python, Go, Rust, .NET, cloud (AWS/Docker/k8s/terraform),
// database (Postgres/Mongo).
func TestDetectEnvIssues_UniversalPatterns(t *testing.T) {
	tests := []struct {
		name         string
		errorText    string
		wantCategory string
		wantFixCmd   string
	}{
		// missing_tool (7 cases, ≥5 stacks).
		{"node-pnpm", "pnpm: command not found", "missing_tool", "install the missing tool"},
		{"cloud-aws", "aws: command not found", "missing_tool", "install the missing tool"},
		{"python-pip", "pip: command not found", "missing_tool", "install the missing tool"},
		{"rust-cargo", "cargo: command not found", "missing_tool", "install the missing tool"},
		{"k8s-kubectl", "kubectl: command not found", "missing_tool", "install the missing tool"},
		{"infra-terraform", "terraform: command not found", "missing_tool", "install the missing tool"},
		{"dotnet-cli", "dotnet: command not found", "missing_tool", "install the missing tool"},

		// missing_module (5 cases, 4 stacks).
		{"python-no-module", "ModuleNotFoundError: No module named 'foo'", "missing_module", "install missing dependency"},
		{"go-cannot-find-package", "cannot find package github.com/foo/bar in $GOPATH", "missing_module", "install missing dependency"},
		{"rust-cant-find-crate", "error[E0463]: can't find crate for X", "missing_module", "install missing dependency"},
		{"node-cannot-find-module", "Cannot find module 'X'", "missing_module", "install missing dependency"},
		{"rust-crate-not-found", "crate proc-macro2 not found", "missing_module", "install missing dependency"},

		// service_down (4 cases, 4 stacks).
		{"node-econnrefused", "ECONNREFUSED 127.0.0.1:5432", "service_down", "start required service"},
		{"mongo-connection-refused", "MongoNetworkError: connection refused", "service_down", "start required service"},
		{"postgres-connection-refused", "psql: error: connection to server at localhost refused", "service_down", "start required service"},
		{"docker-cannot-connect", "cannot connect to the Docker daemon", "service_down", "start required service"},

		// auth_or_permission (6 cases, ≥3 stacks).
		{"npm-401", "npm ERR! 401 Unauthorized", "auth_or_permission", "check credentials/permissions"},
		{"aws-access-denied", "An error occurred: Access Denied when calling the GetObject operation", "auth_or_permission", "check credentials/permissions"},
		{"ssh-publickey", "Permission denied (publickey)", "auth_or_permission", "check credentials/permissions"},
		{"node-eacces", "EACCES: permission denied, mkdir '/usr/local/lib'", "auth_or_permission", "check credentials/permissions"},
		{"http-403", "403 Forbidden", "auth_or_permission", "check credentials/permissions"},
		{"generic-auth", "authentication required", "auth_or_permission", "check credentials/permissions"},

		// disk_full (2 cases).
		{"enospc-bare", "ENOSPC: no space left on device", "disk_full", "free disk space"},
		{"enospc-write", "Error: ENOSPC: no space left on device, write", "disk_full", "free disk space"},

		// port_in_use (3 cases, 2 stacks).
		{"node-eaddrinuse", "EADDRINUSE: address already in use 0.0.0.0:8080", "port_in_use", "free the port or use different port"},
		{"go-bind-addr-in-use", "bind: address already in use", "port_in_use", "free the port or use different port"},
		{"db-port-allocated", "port 5432 is already allocated", "port_in_use", "free the port or use different port"},

		// memory_exhausted (3 cases, 2 stacks).
		{"node-heap-oom", "JavaScript heap out of memory", "memory_exhausted", "increase memory limit or close other processes"},
		{"linux-cannot-allocate", "cannot allocate memory", "memory_exhausted", "increase memory limit or close other processes"},
		{"oom-killer", "OOM killed: process exceeded memory limit", "memory_exhausted", "increase memory limit or close other processes"},
	}

	if len(tests) < 30 {
		t.Fatalf("AC-4: must have ≥30 cases, got %d", len(tests))
	}

	// Verify all 7 categories covered with ≥2 cases each (AC-4 requirement).
	categoryCount := make(map[string]int)
	for _, c := range tests {
		categoryCount[c.wantCategory]++
	}
	wantCategories := []string{"missing_tool", "missing_module", "service_down", "auth_or_permission", "disk_full", "port_in_use", "memory_exhausted"}
	for _, cat := range wantCategories {
		if categoryCount[cat] < 2 {
			t.Errorf("AC-4: category %q must have ≥2 cases, got %d", cat, categoryCount[cat])
		}
	}
	if len(categoryCount) != 7 {
		t.Errorf("AC-4: must cover exactly 7 categories, got %d (%v)", len(categoryCount), categoryCount)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeTestJSONL(t, dir, []string{toolResultErrorLine(tt.errorText)})

			issues, err := DetectEnvIssues(path)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(issues) != 1 {
				t.Fatalf("got %d issues, want 1 for errorText=%q", len(issues), tt.errorText)
			}
			if issues[0].Category != tt.wantCategory {
				t.Errorf("category = %q, want %q (errorText=%q)", issues[0].Category, tt.wantCategory, tt.errorText)
			}
			if issues[0].FixCmd != tt.wantFixCmd {
				t.Errorf("fixCmd = %q, want %q (errorText=%q)", issues[0].FixCmd, tt.wantFixCmd, tt.errorText)
			}
			if issues[0].RawError != tt.errorText {
				t.Errorf("rawError = %q, want %q", issues[0].RawError, tt.errorText)
			}
			if issues[0].Count != 1 {
				t.Errorf("count = %d, want 1", issues[0].Count)
			}
		})
	}
}

// TestDetectEnvIssues_NoFalsePositive verifies non-env errors do NOT trigger
// any pattern (AC-5). Each case is a real-world error that must be ignored
// by DefaultEnvPatterns.
func TestDetectEnvIssues_NoFalsePositive(t *testing.T) {
	tests := []struct {
		name      string
		errorText string
	}{
		{"syntax-error", "SyntaxError: unexpected token '}'"},
		{"type-error", "TypeError: cannot read property 'foo' of undefined"},
		{"test-assertion", "assertion failed: expected 5 got 3"},
		{"index-out-of-range", "index out of range [10] with length 5"},
		{"compile-error", "failed to compile: undefined symbol foo"},
	}

	if len(tests) < 5 {
		t.Fatalf("AC-5: must have ≥5 cases, got %d", len(tests))
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeTestJSONL(t, dir, []string{toolResultErrorLine(tt.errorText)})

			issues, err := DetectEnvIssues(path)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(issues) != 0 {
				t.Errorf("got %d issues, want 0 (errorText=%q matched %v)", len(issues), tt.errorText, issues)
			}
		})
	}
}

// TestDetectEnvIssues_PatternOrder guards against regression "general category
// catches before specific" by exercising error texts that contain markers from
// multiple categories. First-match-wins via for-break in DetectEnvIssues:
// the pattern at the lowest index in DefaultEnvPatterns wins.
//
// Order in DefaultEnvPatterns (from AC-1):
//
//	0: missing_tool          (requires "command not found" suffix)
//	1: missing_module        (requires "module/package/crate not found")
//	2: service_down          (network errors)
//	3: auth_or_permission    (401/403/EACCES/permission denied)
//	4: disk_full             (ENOSPC)
//	5: port_in_use           (EADDRINUSE)
//	6: memory_exhausted      (OOM)
func TestDetectEnvIssues_PatternOrder(t *testing.T) {
	tests := []struct {
		name         string
		errorText    string
		wantCategory string
		reasoning    string
	}{
		{
			name:         "eacces-not-tool",
			errorText:    "EACCES: permission denied",
			wantCategory: "auth_or_permission",
			reasoning:    "missing_tool regex requires 'command not found' suffix; EACCES has 'permission denied' instead → falls through to auth_or_permission match.",
		},
		{
			name:         "tool-wins-over-module",
			errorText:    "cargo: command not found, can't find crate for serde",
			wantCategory: "missing_tool",
			reasoning:    "missing_tool (index 0) matches 'cargo: command not found' first → for-break before missing_module (index 1) is checked.",
		},
		{
			name:         "tool-prefix-bash",
			errorText:    "bash: cargo: command not found",
			wantCategory: "missing_tool",
			reasoning:    "missing_tool regex is non-anchored: it matches the first tool name with 'command not found' suffix (here 'cargo:'). bash:-prefix does not break the regex.",
		},
		{
			name:         "auth-wins-over-memory",
			errorText:    "JavaScript heap out of memory: 401 Unauthorized",
			wantCategory: "auth_or_permission",
			reasoning:    "auth_or_permission is at index 3 in DefaultEnvPatterns, before memory_exhausted at index 6; first-match-wins via for-break in DetectEnvIssues.",
		},
		{
			name:         "service-wins-over-auth",
			errorText:    "connection refused: 403 Forbidden",
			wantCategory: "service_down",
			reasoning:    "service_down at index 2 wins over auth_or_permission at index 3 via first-match.",
		},
	}

	if len(tests) < 5 {
		t.Fatalf("AC-6: must have ≥5 cases, got %d", len(tests))
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeTestJSONL(t, dir, []string{toolResultErrorLine(tt.errorText)})

			issues, err := DetectEnvIssues(path)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(issues) != 1 {
				t.Fatalf("got %d issues, want 1 (errorText=%q, reasoning=%s)", len(issues), tt.errorText, tt.reasoning)
			}
			if issues[0].Category != tt.wantCategory {
				t.Errorf("category = %q, want %q (errorText=%q, reasoning=%s)", issues[0].Category, tt.wantCategory, tt.errorText, tt.reasoning)
			}
		})
	}
}

// TestDetectEnvIssues_NoMatch_MultiLine verifies that a multi-error JSONL
// where NO line matches any pattern returns an empty result. Complements
// _NoFalsePositive (single-error per JSONL) with multi-line coverage.
func TestDetectEnvIssues_NoMatch_MultiLine(t *testing.T) {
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

// TestDetectEnvIssues_Dedup verifies repeated identical errors collapse to
// a single issue with Count=N. Updated for Story 29-3 universal patterns:
// fixture uses "bash: kubectl: command not found" which matches missing_tool.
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
	if issues[0].Category != "missing_tool" {
		t.Errorf("category = %q, want %q", issues[0].Category, "missing_tool")
	}
	if issues[0].Count != 5 {
		t.Errorf("count = %d, want 5", issues[0].Count)
	}
}

// TestDetectEnvIssues_MultipleDifferent verifies multi-pattern flow with
// different categories. Updated for Story 29-3 universal patterns: fixtures
// use universal categories (missing_tool, service_down).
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

// --- Story 32-4 (Bug H-1): scanner buffer expansion tests ---

// buildJSONLLineWithToolResult constructs a JSONL line with a tool_result
// block whose Content equals body. Uses encoding/json to escape body
// correctly (5 MB+ payload of "x" plus a real error keyword needs proper
// JSON escaping; raw string concatenation would mis-escape if body ever
// contained quotes or backslashes).
func buildJSONLLineWithToolResult(t *testing.T, body string) string {
	t.Helper()
	type contentBlk struct {
		Type    string `json:"type"`
		IsError bool   `json:"is_error"`
		Content string `json:"content"`
	}
	type message struct {
		Role    string       `json:"role"`
		Content []contentBlk `json:"content"`
	}
	type line struct {
		SessionID string  `json:"sessionId"`
		Message   message `json:"message"`
	}
	l := line{
		SessionID: "s1",
		Message: message{
			Role: "assistant",
			Content: []contentBlk{
				{Type: "tool_result", IsError: true, Content: body},
			},
		},
	}
	out, err := json.Marshal(l)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return string(out)
}

// TestDetectEnvIssues_LargeToolResultBlock (AC-3): a JSONL line whose
// tool_result block is ~5 MB MUST be parsed end-to-end and the EADDRINUSE
// keyword embedded in the payload MUST be detected as port_in_use. Without
// the Story 32-4 scanner.Buffer(MaxJSONLLineSize) expansion this test fails
// with bufio.Scanner: token too long and DetectEnvIssues silently surfaces
// no env issues — masking the very signal it must catch.
func TestDetectEnvIssues_LargeToolResultBlock(t *testing.T) {
	dir := t.TempDir()
	padding := strings.Repeat("x", 5*1024*1024)
	body := padding + "\nEADDRINUSE: address already in use :3000"
	jsonlLine := buildJSONLLineWithToolResult(t, body)
	path := filepath.Join(dir, "large.jsonl")
	if err := os.WriteFile(path, []byte(jsonlLine+"\n"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	issues, err := DetectEnvIssues(path)
	if err != nil {
		t.Fatalf("DetectEnvIssues: unexpected error: %v", err)
	}
	if len(issues) != 1 {
		t.Fatalf("len(issues) = %d, want 1 (port_in_use); large tool_result was likely truncated by default 64 KB buffer", len(issues))
	}
	if issues[0].Category != "port_in_use" {
		t.Errorf("Category = %q, want %q", issues[0].Category, "port_in_use")
	}
}

// TestDetectEnvIssues_OversizedLine (AC-4): a JSONL line beyond
// MaxJSONLLineSize must surface a wrapped error detectable via
// errors.Is(err, bufio.ErrTooLong) — guards against silent truncation when
// hitting the 16 MB hard ceiling and against panics if the limit ever gets
// raised (or removed).
func TestDetectEnvIssues_OversizedLine(t *testing.T) {
	dir := t.TempDir()
	// Bypass JSON marshaling and write a single token longer than the limit
	// directly so the scanner cannot complete the line. Content does not
	// need to be valid JSON — DetectEnvIssues skips malformed lines, so a
	// pure-byte fixture isolates the buffer-overflow path from JSON parsing.
	oversized := strings.Repeat("x", MaxJSONLLineSize+1024)
	path := filepath.Join(dir, "oversized.jsonl")
	if err := os.WriteFile(path, []byte(oversized), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	_, err := DetectEnvIssues(path)
	if err == nil {
		t.Fatal("DetectEnvIssues: want error for line > MaxJSONLLineSize, got nil")
	}
	if !errors.Is(err, bufio.ErrTooLong) {
		t.Errorf("errors.Is(err, bufio.ErrTooLong): want true, got false; err = %v", err)
	}
	if !strings.Contains(err.Error(), "runner: detect env: read:") {
		t.Errorf("error message = %q, want prefix %q", err.Error(), "runner: detect env: read:")
	}
}
