package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sampleSubtasks returns a fixed pair of subtasks reused across InsertSubtasks tests.
func sampleSubtasks() []Subtask {
	return []Subtask{
		{Text: "create docker/judge0.conf", AC: []string{"file exists"}},
		{Text: "wire into compose", AC: []string{"service added"}},
	}
}

// expectedHash returns the 12-hex sha256 prefix InsertSubtasks should write for the
// trimmed parent text (matching the real extractor's logic).
func expectedHash(trimmedParentText string) string {
	sum := sha256.Sum256([]byte(trimmedParentText))
	return hex.EncodeToString(sum[:6])
}

// TestInsertSubtasks_BasicReplacement verifies AC-D2.1: parent line is replaced with
// subtask lines using the DECOMPOSED marker format, and the result is written to the
// original file path.
func TestInsertSubtasks_BasicReplacement(t *testing.T) {
	dir := t.TempDir()
	tasksFile := filepath.Join(dir, "sprint-tasks.md")
	initial := "# Sprint\n\n- [ ] some parent task\n- [ ] second task\n"
	if err := os.WriteFile(tasksFile, []byte(initial), 0644); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	// Parent is on line 3. Parent trimmed-text (used for hash) is the full `- [ ] some parent task`.
	parentLine := "- [ ] some parent task"
	wantHash := expectedHash(parentLine)

	if err := InsertSubtasks(tasksFile, 3, 0, sampleSubtasks()); err != nil {
		t.Fatalf("InsertSubtasks: %v", err)
	}

	got, err := os.ReadFile(tasksFile)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	want1 := "- [ ] [DECOMPOSED from " + wantHash + " depth=1] create docker/judge0.conf"
	want2 := "- [ ] [DECOMPOSED from " + wantHash + " depth=1] wire into compose"
	if !strings.Contains(string(got), want1) {
		t.Errorf("file missing %q\ngot:\n%s", want1, got)
	}
	if !strings.Contains(string(got), want2) {
		t.Errorf("file missing %q\ngot:\n%s", want2, got)
	}
	// Original parent line must be gone.
	if strings.Contains(string(got), parentLine+"\n") {
		t.Errorf("parent line still present\ngot:\n%s", got)
	}
	// Second task (untouched) must remain.
	if !strings.Contains(string(got), "- [ ] second task") {
		t.Errorf("untouched task removed\ngot:\n%s", got)
	}
	// The .tmp file must be gone after successful rename.
	if _, err := os.Stat(tasksFile + ".tmp"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".tmp file residue: %v", err)
	}
}

// TestInsertSubtasks_PreservesIndent verifies AC-D2.1: indentation of the parent line
// (2sp / 4sp / tab) is preserved on each inserted subtask line.
func TestInsertSubtasks_PreservesIndent(t *testing.T) {
	tests := []struct {
		name   string
		indent string
	}{
		{name: "no indent", indent: ""},
		{name: "2 space indent", indent: "  "},
		{name: "4 space indent", indent: "    "},
		{name: "tab indent", indent: "\t"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tasksFile := filepath.Join(dir, "sprint-tasks.md")
			content := tc.indent + "- [ ] parent task\n"
			if err := os.WriteFile(tasksFile, []byte(content), 0644); err != nil {
				t.Fatalf("seed: %v", err)
			}

			if err := InsertSubtasks(tasksFile, 1, 0, sampleSubtasks()); err != nil {
				t.Fatalf("InsertSubtasks: %v", err)
			}
			got, err := os.ReadFile(tasksFile)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			lines := strings.Split(strings.TrimRight(string(got), "\n"), "\n")
			if len(lines) != 2 {
				t.Fatalf("line count = %d, want 2\ngot:\n%s", len(lines), got)
			}
			for i, l := range lines {
				if !strings.HasPrefix(l, tc.indent+"- [ ] [DECOMPOSED from ") {
					t.Errorf("line %d missing preserved indent %q prefix: %q", i, tc.indent, l)
				}
			}
		})
	}
}

// TestInsertSubtasks_EmptySubtasks verifies AC-D2.1: nil or empty subtasks returns
// ErrInsertEmptySubtasks without touching the file.
func TestInsertSubtasks_EmptySubtasks(t *testing.T) {
	dir := t.TempDir()
	tasksFile := filepath.Join(dir, "tasks.md")
	original := "- [ ] parent\n"
	if err := os.WriteFile(tasksFile, []byte(original), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	err := InsertSubtasks(tasksFile, 1, 0, nil)
	if err == nil {
		t.Fatal("want error for nil subtasks, got nil")
	}
	if !errors.Is(err, ErrInsertEmptySubtasks) {
		t.Errorf("err = %v, want errors.Is ErrInsertEmptySubtasks", err)
	}
	if !strings.Contains(err.Error(), "runner: insert subtasks:") {
		t.Errorf("err = %q, want contains %q", err.Error(), "runner: insert subtasks:")
	}
	// File must be untouched.
	got, rerr := os.ReadFile(tasksFile)
	if rerr != nil {
		t.Fatalf("read back: %v", rerr)
	}
	if string(got) != original {
		t.Errorf("file mutated: got %q, want %q", got, original)
	}
}

// TestInsertSubtasks_InvalidLineNum verifies AC-D2.1: out-of-range line numbers return
// ErrInsertLineOutOfRange with the expected error prefix, and don't touch the file.
func TestInsertSubtasks_InvalidLineNum(t *testing.T) {
	tests := []struct {
		name    string
		lineNum int
	}{
		{name: "zero", lineNum: 0},
		{name: "negative", lineNum: -1},
		{name: "past end", lineNum: 999},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tasksFile := filepath.Join(dir, "tasks.md")
			original := "- [ ] parent\n"
			if err := os.WriteFile(tasksFile, []byte(original), 0644); err != nil {
				t.Fatalf("seed: %v", err)
			}
			err := InsertSubtasks(tasksFile, tc.lineNum, 0, sampleSubtasks())
			if err == nil {
				t.Fatal("want error, got nil")
			}
			if !errors.Is(err, ErrInsertLineOutOfRange) {
				t.Errorf("err = %v, want errors.Is ErrInsertLineOutOfRange", err)
			}
			if !strings.Contains(err.Error(), "runner: insert subtasks:") {
				t.Errorf("err = %q, want contains %q", err.Error(), "runner: insert subtasks:")
			}
			got, rerr := os.ReadFile(tasksFile)
			if rerr != nil {
				t.Fatalf("read back: %v", rerr)
			}
			if string(got) != original {
				t.Errorf("file mutated on error: got %q, want %q", got, original)
			}
		})
	}
}

// TestInsertSubtasks_NotOpenTask verifies AC-D2.1: targeting a line that is not an
// open task returns ErrInsertNotOpenTask and does not touch the file.
func TestInsertSubtasks_NotOpenTask(t *testing.T) {
	dir := t.TempDir()
	tasksFile := filepath.Join(dir, "tasks.md")
	original := "# Sprint\n- [x] done task\n"
	if err := os.WriteFile(tasksFile, []byte(original), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Line 1 is a header, line 2 is a done task — neither is an open task.
	for _, line := range []int{1, 2} {
		err := InsertSubtasks(tasksFile, line, 0, sampleSubtasks())
		if err == nil {
			t.Fatalf("line %d: want error, got nil", line)
		}
		if !errors.Is(err, ErrInsertNotOpenTask) {
			t.Errorf("line %d: err = %v, want errors.Is ErrInsertNotOpenTask", line, err)
		}
	}
	got, rerr := os.ReadFile(tasksFile)
	if rerr != nil {
		t.Fatalf("read back: %v", rerr)
	}
	if string(got) != original {
		t.Errorf("file mutated: got %q, want %q", got, original)
	}
}

// TestInsertSubtasks_ReadError verifies AC-D2.1: a missing tasks file produces an
// error wrapped with the "read" marker before any write is attempted.
func TestInsertSubtasks_ReadError(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "does-not-exist.md")
	err := InsertSubtasks(missing, 1, 0, sampleSubtasks())
	if err == nil {
		t.Fatal("want error for missing file, got nil")
	}
	if !strings.Contains(err.Error(), "runner: insert subtasks: read:") {
		t.Errorf("err = %q, want contains %q", err.Error(), "runner: insert subtasks: read:")
	}
}

// TestInsertSubtasks_DepthsIncrement verifies AC-D2.3 / AC-D5.10: the written marker
// uses parentDepth+1 in depth=N so a subsequent ScanTasks returns TaskEntry.Depth =
// parent.Depth + 1.
func TestInsertSubtasks_DepthsIncrement(t *testing.T) {
	tests := []struct {
		name        string
		parentDepth int
		wantDepth   int
	}{
		{name: "root parent", parentDepth: 0, wantDepth: 1},
		{name: "already decomposed once", parentDepth: 1, wantDepth: 2},
		{name: "at max", parentDepth: 2, wantDepth: 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tasksFile := filepath.Join(dir, "tasks.md")
			if err := os.WriteFile(tasksFile, []byte("- [ ] parent\n"), 0644); err != nil {
				t.Fatalf("seed: %v", err)
			}

			if err := InsertSubtasks(tasksFile, 1, tc.parentDepth, sampleSubtasks()); err != nil {
				t.Fatalf("InsertSubtasks: %v", err)
			}
			got, err := os.ReadFile(tasksFile)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			depthSubstr := "depth=" + string(rune('0'+tc.wantDepth)) + "]"
			if count := strings.Count(string(got), depthSubstr); count < 2 {
				t.Errorf("want ≥2 occurrences of %q (one per subtask), got %d\nfile:\n%s", depthSubstr, count, got)
			}

			// Round-trip: ScanTasks must return the matching Depth for every subtask.
			result, scanErr := ScanTasks(string(got))
			if scanErr != nil {
				t.Fatalf("ScanTasks: %v", scanErr)
			}
			if len(result.OpenTasks) != 2 {
				t.Fatalf("open tasks = %d, want 2", len(result.OpenTasks))
			}
			for i, task := range result.OpenTasks {
				if task.Depth != tc.wantDepth {
					t.Errorf("subtask %d Depth = %d, want %d", i, task.Depth, tc.wantDepth)
				}
			}
		})
	}
}

// TestScanTasks_DecomposedMarker verifies AC-D2.3: ScanTasks parses the DECOMPOSED
// marker and populates TaskEntry.Depth accordingly. Root tasks (no marker) get Depth=0.
func TestScanTasks_DecomposedMarker(t *testing.T) {
	content := "- [ ] root task\n" +
		"- [ ] [DECOMPOSED from 0123456789ab depth=1] child of root\n" +
		"- [ ] [DECOMPOSED from 0123456789ab depth=2] grandchild\n" +
		"- [x] [DECOMPOSED from deadbeefcafe depth=1] finished child\n"
	result, err := ScanTasks(content)
	if err != nil {
		t.Fatalf("ScanTasks: %v", err)
	}
	if len(result.OpenTasks) != 3 {
		t.Fatalf("open tasks = %d, want 3", len(result.OpenTasks))
	}
	wantOpenDepths := []int{0, 1, 2}
	for i, task := range result.OpenTasks {
		if task.Depth != wantOpenDepths[i] {
			t.Errorf("open task %d: Depth = %d, want %d (line %q)", i, task.Depth, wantOpenDepths[i], task.Text)
		}
	}
	if len(result.DoneTasks) != 1 {
		t.Fatalf("done tasks = %d, want 1", len(result.DoneTasks))
	}
	if result.DoneTasks[0].Depth != 1 {
		t.Errorf("done task Depth = %d, want 1", result.DoneTasks[0].Depth)
	}
}

// TestExtractDepthFromMarker verifies edge cases for the marker parser: absence,
// malformed syntax, and boundary values.
func TestExtractDepthFromMarker(t *testing.T) {
	tests := []struct {
		name string
		line string
		want int
	}{
		{name: "no marker", line: "- [ ] plain task", want: 0},
		{name: "valid depth=1", line: "- [ ] [DECOMPOSED from 0123456789ab depth=1] text", want: 1},
		{name: "valid depth=3", line: "- [ ] [DECOMPOSED from abcdefabcdef depth=3] text", want: 3},
		{name: "hash wrong length", line: "- [ ] [DECOMPOSED from short depth=1] text", want: 0},
		{name: "missing depth", line: "- [ ] [DECOMPOSED from 0123456789ab] text", want: 0},
		{name: "uppercase hex rejected", line: "- [ ] [DECOMPOSED from 0123ABCDEF01 depth=1] text", want: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := extractDepthFromMarker(tc.line)
			if got != tc.want {
				t.Errorf("extractDepthFromMarker(%q) = %d, want %d", tc.line, got, tc.want)
			}
		})
	}
}

// TestExtractDecomposedFrom verifies the parent-hash extractor returns the 12-hex hash
// from a valid marker and "" when the marker is absent or malformed.
func TestExtractDecomposedFrom(t *testing.T) {
	tests := []struct {
		name string
		line string
		want string
	}{
		{name: "no marker", line: "- [ ] root task", want: ""},
		{name: "valid marker", line: "- [ ] [DECOMPOSED from 0123456789ab depth=1] child", want: "0123456789ab"},
		{name: "missing depth segment", line: "- [ ] [DECOMPOSED from 0123456789ab] child", want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := extractDecomposedFrom(tc.line)
			if got != tc.want {
				t.Errorf("extractDecomposedFrom(%q) = %q, want %q", tc.line, got, tc.want)
			}
		})
	}
}

// TestTaskEscalation_DepthFieldsJSONIgnored verifies AC-D2.2: CurrentTaskDepth and
// DecomposedFrom have json:"-" tags — they must round-trip to zero values through
// JSON (runtime-only fields, crash-recovery loses them).
func TestTaskEscalation_DepthFieldsJSONIgnored(t *testing.T) {
	original := TaskEscalation{
		WasRewritten:     true,
		CurrentTaskDepth: 2,
		DecomposedFrom:   "abcdef123456",
		CurrentTaskText:  "whatever",
	}
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	s := string(data)
	if strings.Contains(s, "current_task_depth") || strings.Contains(s, "CurrentTaskDepth") {
		t.Errorf("JSON contains CurrentTaskDepth field: %s", s)
	}
	if strings.Contains(s, "decomposed_from") || strings.Contains(s, "DecomposedFrom") {
		t.Errorf("JSON contains DecomposedFrom field: %s", s)
	}
	if strings.Contains(s, "abcdef123456") {
		t.Errorf("JSON contains parent hash value: %s", s)
	}

	// Round-trip: unmarshal into a fresh struct — the depth fields must be zero.
	var back TaskEscalation
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back.CurrentTaskDepth != 0 {
		t.Errorf("CurrentTaskDepth after round-trip = %d, want 0", back.CurrentTaskDepth)
	}
	if back.DecomposedFrom != "" {
		t.Errorf("DecomposedFrom after round-trip = %q, want empty", back.DecomposedFrom)
	}
	// Sanity: persisted field survived.
	if !back.WasRewritten {
		t.Errorf("WasRewritten lost through JSON round-trip")
	}
}

// TestSubtaskDepth verifies the tiny helper that computes child depth from parent depth.
func TestSubtaskDepth(t *testing.T) {
	tests := []struct {
		parent int
		want   int
	}{
		{0, 1},
		{1, 2},
		{5, 6},
	}
	for _, tc := range tests {
		if got := SubtaskDepth(tc.parent); got != tc.want {
			t.Errorf("SubtaskDepth(%d) = %d, want %d", tc.parent, got, tc.want)
		}
	}
}

// TestDecomposeHash verifies the sha256-prefix helper is deterministic and returns
// exactly 12 hex characters for different parent-text inputs.
func TestDecomposeHash(t *testing.T) {
	h1 := decomposeHash("parent one")
	h2 := decomposeHash("parent one")
	h3 := decomposeHash("parent two")
	if h1 != h2 {
		t.Errorf("determinism broken: %q != %q", h1, h2)
	}
	if h1 == h3 {
		t.Errorf("different inputs produced same hash: %q", h1)
	}
	if len(h1) != 12 {
		t.Errorf("hash len = %d, want 12", len(h1))
	}
}
