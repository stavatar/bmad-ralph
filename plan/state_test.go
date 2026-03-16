package plan

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveState_LoadState_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "epic-state.json")

	original := &EpicState{
		Version:     1,
		CurrentEpic: "user-api",
		Wave:        2,
		Completed:   []string{"auth-system"},
		Status:      "in_progress",
	}

	if err := SaveState(path, original); err != nil {
		t.Fatalf("SaveState error: %v", err)
	}

	loaded, err := LoadState(path)
	if err != nil {
		t.Fatalf("LoadState error: %v", err)
	}

	if loaded.Version != original.Version {
		t.Errorf("Version: got %d, want %d", loaded.Version, original.Version)
	}
	if loaded.CurrentEpic != original.CurrentEpic {
		t.Errorf("CurrentEpic: got %q, want %q", loaded.CurrentEpic, original.CurrentEpic)
	}
	if loaded.Wave != original.Wave {
		t.Errorf("Wave: got %d, want %d", loaded.Wave, original.Wave)
	}
	if loaded.Status != original.Status {
		t.Errorf("Status: got %q, want %q", loaded.Status, original.Status)
	}
	if len(loaded.Completed) != len(original.Completed) {
		t.Fatalf("Completed length: got %d, want %d", len(loaded.Completed), len(original.Completed))
	}
	for i, id := range loaded.Completed {
		if id != original.Completed[i] {
			t.Errorf("Completed[%d]: got %q, want %q", i, id, original.Completed[i])
		}
	}
}

func TestSaveState_WriteAtomicVerify(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "epic-state.json")

	state := &EpicState{
		Version:     1,
		CurrentEpic: "auth",
		Wave:        1,
		Completed:   []string{},
		Status:      "in_progress",
	}

	if err := SaveState(path, state); err != nil {
		t.Fatalf("SaveState error: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile error: %v", err)
	}

	// Verify indented JSON format (AC-8).
	content := string(data)
	if !strings.Contains(content, "  \"version\": 1") {
		t.Error("JSON not indented or missing version field")
	}

	// Verify valid JSON.
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("saved JSON is not valid: %v", err)
	}

	// Verify version field (AC-9).
	if v, ok := parsed["version"]; !ok {
		t.Error("missing version field in JSON")
	} else if v != float64(1) {
		t.Errorf("version = %v, want 1", v)
	}
}

func TestLoadState_CorruptedJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "epic-state.json")

	if err := os.WriteFile(path, []byte("{invalid json"), 0644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	_, err := LoadState(path)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, ErrCorruptedState) {
		t.Errorf("errors.Is: got %v, want ErrCorruptedState", err)
	}
	if !strings.Contains(err.Error(), "plan: state: load:") {
		t.Errorf("error message %q does not contain %q", err.Error(), "plan: state: load:")
	}
}

func TestLoadState_FileNotExist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nonexistent.json")

	_, err := LoadState(path)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("errors.Is: got %v, want os.ErrNotExist", err)
	}
}

func TestLoadState_FileReadError(t *testing.T) {
	dir := t.TempDir()
	// Create a directory where a file is expected (file-as-directory trick).
	path := filepath.Join(dir, "epic-state.json")
	if err := os.MkdirAll(path, 0755); err != nil {
		t.Fatalf("create dir: %v", err)
	}

	_, err := LoadState(path)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if errors.Is(err, ErrCorruptedState) {
		t.Error("should NOT be ErrCorruptedState for file read error")
	}
	if errors.Is(err, os.ErrNotExist) {
		t.Error("should NOT be os.ErrNotExist for is-a-directory error")
	}
	if !strings.Contains(err.Error(), "plan: state: load:") {
		t.Errorf("error message %q does not contain %q", err.Error(), "plan: state: load:")
	}
}

func TestScanEpicProgress_MixedCompletion(t *testing.T) {
	dir := t.TempDir()

	// epic-1: all done.
	if err := os.WriteFile(filepath.Join(dir, "sprint-tasks-epic-1.md"), []byte("- [x] Task 1\n- [x] Task 2\n"), 0644); err != nil {
		t.Fatalf("write epic-1: %v", err)
	}
	// epic-2: partial (has open task).
	if err := os.WriteFile(filepath.Join(dir, "sprint-tasks-epic-2.md"), []byte("- [x] Task 1\n- [ ] Task 2\n"), 0644); err != nil {
		t.Fatalf("write epic-2: %v", err)
	}
	// epic-3: file missing.

	epicIDs := []string{"epic-1", "epic-2", "epic-3"}
	currentEpic, completed, err := ScanEpicProgress(dir, epicIDs)
	if err != nil {
		t.Fatalf("ScanEpicProgress error: %v", err)
	}

	if currentEpic != "epic-2" {
		t.Errorf("currentEpic = %q, want %q", currentEpic, "epic-2")
	}
	if len(completed) != 1 {
		t.Fatalf("completed length: got %d, want 1", len(completed))
	}
	if completed[0] != "epic-1" {
		t.Errorf("completed[0] = %q, want %q", completed[0], "epic-1")
	}
}

func TestScanEpicProgress_AllComplete(t *testing.T) {
	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "sprint-tasks-epic-1.md"), []byte("- [x] Task 1\n"), 0644); err != nil {
		t.Fatalf("write epic-1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sprint-tasks-epic-2.md"), []byte("- [x] Task 1\n- [x] Task 2\n"), 0644); err != nil {
		t.Fatalf("write epic-2: %v", err)
	}

	epicIDs := []string{"epic-1", "epic-2"}
	currentEpic, completed, err := ScanEpicProgress(dir, epicIDs)
	if err != nil {
		t.Fatalf("ScanEpicProgress error: %v", err)
	}

	if currentEpic != "" {
		t.Errorf("currentEpic = %q, want empty", currentEpic)
	}
	if len(completed) != 2 {
		t.Fatalf("completed length: got %d, want 2", len(completed))
	}
}

func TestScanEpicProgress_EmptyList(t *testing.T) {
	dir := t.TempDir()

	currentEpic, completed, err := ScanEpicProgress(dir, []string{})
	if err != nil {
		t.Fatalf("ScanEpicProgress error: %v", err)
	}

	if currentEpic != "" {
		t.Errorf("currentEpic = %q, want empty", currentEpic)
	}
	if completed != nil {
		t.Errorf("completed = %v, want nil", completed)
	}
}
