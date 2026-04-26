package plan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestSaveRunLog_CreatesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "metrics.jsonl")

	err := SaveRunLog(path, PhaseResult{Phase: "epic-plan", InputTokens: 1000})
	if err != nil {
		t.Fatalf("SaveRunLog error: %v", err)
	}

	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("ReadFile error: %v", readErr)
	}
	if len(data) == 0 {
		t.Fatal("file is empty")
	}

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Errorf("expected 1 line, got %d", len(lines))
	}
}

func TestSaveRunLog_AppendsToExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "metrics.jsonl")

	err := SaveRunLog(path, PhaseResult{Phase: "phase-1", InputTokens: 100})
	if err != nil {
		t.Fatalf("first SaveRunLog error: %v", err)
	}

	err = SaveRunLog(path, PhaseResult{Phase: "phase-2", InputTokens: 200})
	if err != nil {
		t.Fatalf("second SaveRunLog error: %v", err)
	}

	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("ReadFile error: %v", readErr)
	}

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Errorf("expected 2 lines, got %d", len(lines))
	}

	// Verify first line still has phase-1
	if !strings.Contains(lines[0], "phase-1") {
		t.Errorf("first line should contain phase-1, got: %s", lines[0])
	}
	if !strings.Contains(lines[1], "phase-2") {
		t.Errorf("second line should contain phase-2, got: %s", lines[1])
	}
}

func TestSaveRunLog_SingleLineNewline(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "metrics.jsonl")

	err := SaveRunLog(path, PhaseResult{Phase: "test"})
	if err != nil {
		t.Fatalf("SaveRunLog error: %v", err)
	}

	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("ReadFile error: %v", readErr)
	}

	// Must end with exactly one newline
	if !strings.HasSuffix(string(data), "\n") {
		t.Error("output does not end with newline")
	}

	// No array wrapper
	if strings.HasPrefix(string(data), "[") {
		t.Error("output starts with [ (array wrapper)")
	}

	// No trailing comma
	trimmed := strings.TrimSpace(string(data))
	if strings.HasSuffix(trimmed, ",") {
		t.Error("output has trailing comma")
	}

	// Exactly one line
	lines := strings.Split(trimmed, "\n")
	if len(lines) != 1 {
		t.Errorf("expected exactly 1 line, got %d", len(lines))
	}
}

func TestSaveRunLog_ValidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "metrics.jsonl")

	pr := PhaseResult{
		Phase:            "epic-plan",
		ElapsedSeconds:   10.5,
		InputTokens:      1000,
		OutputTokens:     500,
		CacheReadTokens:  200,
		CostUSD:          0.05,
		PromptHash:       "a1b2c3d4",
		ReviewSeverity:   "OK",
		Timestamp:        time.Date(2026, 3, 13, 10, 0, 0, 0, time.UTC),
		ValidationErrors: []ValidationError{{Field: "yaml", Message: "bad", Fatal: true}},
	}

	err := SaveRunLog(path, pr)
	if err != nil {
		t.Fatalf("SaveRunLog error: %v", err)
	}

	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("ReadFile error: %v", readErr)
	}

	var parsed map[string]interface{}
	if unmarshalErr := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &parsed); unmarshalErr != nil {
		t.Fatalf("json.Unmarshal error: %v", unmarshalErr)
	}
}

func TestSaveRunLog_OTelFieldNames(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "metrics.jsonl")

	err := SaveRunLog(path, PhaseResult{InputTokens: 1000, OutputTokens: 500, CacheReadTokens: 200})
	if err != nil {
		t.Fatalf("SaveRunLog error: %v", err)
	}

	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("ReadFile error: %v", readErr)
	}

	var parsed map[string]interface{}
	if unmarshalErr := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &parsed); unmarshalErr != nil {
		t.Fatalf("json.Unmarshal error: %v", unmarshalErr)
	}

	otelFields := []struct {
		key       string
		wantValue float64
	}{
		{"gen_ai.usage.input_tokens", 1000},
		{"gen_ai.usage.output_tokens", 500},
		{"gen_ai.usage.cache_read_tokens", 200},
	}

	for _, f := range otelFields {
		val, ok := parsed[f.key]
		if !ok {
			t.Errorf("missing OTel field %q", f.key)
			continue
		}
		numVal, numOK := val.(float64)
		if !numOK {
			t.Errorf("field %q is not a number: %v", f.key, val)
			continue
		}
		if numVal != f.wantValue {
			t.Errorf("field %q = %v, want %v", f.key, numVal, f.wantValue)
		}
	}
}

func TestSaveRunSummary_ValidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "metrics.jsonl")

	rm := RunMetrics{
		RunID:            "run-001",
		TotalElapsed:     120.5,
		TotalCostUSD:     0.50,
		TotalInputTokens: 10000,
	}

	err := SaveRunSummary(path, rm)
	if err != nil {
		t.Fatalf("SaveRunSummary error: %v", err)
	}

	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("ReadFile error: %v", readErr)
	}

	var parsed map[string]interface{}
	if unmarshalErr := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &parsed); unmarshalErr != nil {
		t.Fatalf("json.Unmarshal error: %v", unmarshalErr)
	}

	if parsed["run_id"] != "run-001" {
		t.Errorf("run_id = %v, want run-001", parsed["run_id"])
	}
}

func TestSaveRunSummary_AppendsAfterLogs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "metrics.jsonl")

	// Write 2 phase logs
	err := SaveRunLog(path, PhaseResult{Phase: "phase-1"})
	if err != nil {
		t.Fatalf("SaveRunLog error: %v", err)
	}
	err = SaveRunLog(path, PhaseResult{Phase: "phase-2"})
	if err != nil {
		t.Fatalf("SaveRunLog error: %v", err)
	}

	// Write summary
	err = SaveRunSummary(path, RunMetrics{RunID: "run-001"})
	if err != nil {
		t.Fatalf("SaveRunSummary error: %v", err)
	}

	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("ReadFile error: %v", readErr)
	}

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(lines))
	}

	// Verify all lines are valid JSON
	for i, line := range lines {
		var parsed map[string]interface{}
		if unmarshalErr := json.Unmarshal([]byte(line), &parsed); unmarshalErr != nil {
			t.Errorf("line %d: json.Unmarshal error: %v", i, unmarshalErr)
		}
	}

	// Last line should be summary with run_id
	if !strings.Contains(lines[2], "run_id") {
		t.Errorf("last line should contain run_id, got: %s", lines[2])
	}
}

func TestPromptHash_Determinism(t *testing.T) {
	prompt := "Generate a plan for authentication system"
	hash1 := PromptHash(prompt)
	hash2 := PromptHash(prompt)

	if hash1 != hash2 {
		t.Errorf("PromptHash not deterministic: %q != %q", hash1, hash2)
	}
}

func TestPromptHash_Length(t *testing.T) {
	tests := []string{
		"short",
		"a longer prompt with more words in it for testing purposes",
		"",
		strings.Repeat("x", 10000),
	}

	for _, input := range tests {
		hash := PromptHash(input)
		if len(hash) != 8 {
			t.Errorf("PromptHash(%q...) length = %d, want 8", input[:min(len(input), 10)], len(hash))
		}
	}
}

func TestPromptHash_HexFormat(t *testing.T) {
	hexRe := regexp.MustCompile(`^[0-9a-f]{8}$`)

	tests := []string{
		"hello world",
		"Generate authentication module",
		"",
		"日本語テスト",
	}

	for _, input := range tests {
		hash := PromptHash(input)
		if !hexRe.MatchString(hash) {
			t.Errorf("PromptHash(%q) = %q, does not match ^[0-9a-f]{8}$", input, hash)
		}
	}
}

func TestPromptHash_DifferentInputs(t *testing.T) {
	hash1 := PromptHash("input A")
	hash2 := PromptHash("input B")

	if hash1 == hash2 {
		t.Errorf("different inputs produced same hash: %q", hash1)
	}
}

func TestPromptHash_EmptyString(t *testing.T) {
	hash := PromptHash("")
	if len(hash) != 8 {
		t.Errorf("PromptHash(\"\") length = %d, want 8", len(hash))
	}

	hexRe := regexp.MustCompile(`^[0-9a-f]{8}$`)
	if !hexRe.MatchString(hash) {
		t.Errorf("PromptHash(\"\") = %q, not valid hex", hash)
	}
}

func TestSaveRunLog_ErrorOnBadPath(t *testing.T) {
	// Use a path inside a file (file-as-directory) to force an error
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0644); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}
	badPath := filepath.Join(blocker, "metrics.jsonl")

	err := SaveRunLog(badPath, PhaseResult{Phase: "test"})
	if err == nil {
		t.Fatal("expected error for bad path, got nil")
	}
	if !strings.Contains(err.Error(), "plan: save run log:") {
		t.Errorf("error should contain 'plan: save run log:', got: %v", err)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
