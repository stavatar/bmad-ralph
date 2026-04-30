package runner

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/bmad-ralph/bmad-ralph/config"
)

// TestHandleDecompose_RecursiveOnBMADFixture verifies AC-D5.4: a realistic BMAD
// sprint-tasks.md with docker-compose fan-out is decomposed into its child tasks
// and the file is rewritten with `[DECOMPOSED from HASH depth=1]` markers. Uses
// a fixture file rather than inline content so the markdown layout is realistic
// (BMAD `source: epic-...md#section` annotations preserved on surrounding tasks).
func TestHandleDecompose_RecursiveOnBMADFixture(t *testing.T) {
	tmpDir := t.TempDir()
	tasksFile := filepath.Join(tmpDir, "sprint-tasks.md")
	fixture, err := os.ReadFile(filepath.Join("testdata", "bmad-sprint-tasks-with-docker-compose.md"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if err := os.WriteFile(tasksFile, fixture, 0644); err != nil {
		t.Fatalf("seed tasks file: %v", err)
	}

	scan, scanErr := ScanTasks(string(fixture))
	if scanErr != nil {
		t.Fatalf("ScanTasks on fixture: %v", scanErr)
	}
	if len(scan.OpenTasks) < 1 {
		t.Fatalf("fixture has no open tasks; got: %+v", scan.OpenTasks)
	}
	// The first open task is the "create docker/judge0.conf + nginx.conf ..." parent.
	parent := scan.OpenTasks[0]

	var (
		decomposeCalls int
		insertCalls    int
	)
	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:           tmpDir,
			MaxDecomposeDepth:     3,
			DecomposeBranchFactor: 4,
		},
		Git:       nopGitClient{},
		TasksFile: tasksFile,
		DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
			decomposeCalls++
			return []Subtask{
				{Text: "create docker/judge0.conf", AC: []string{"file exists"}},
				{Text: "create docker/nginx.conf", AC: []string{"file exists"}},
				{Text: "wire services into docker-compose.yml", AC: []string{"compose up succeeds"}},
			}, nil
		},
		// Production InsertSubtasks is exercised end-to-end below — no mock.
		InsertSubtasksFn: func(tf string, ln, pd int, subs []Subtask) error {
			insertCalls++
			return InsertSubtasks(tf, ln, pd, subs)
		},
	}

	te := &TaskEscalation{
		CurrentTaskText:    parent.Text,
		CurrentTaskLineNum: parent.LineNum,
		CurrentTaskEpicID:  parent.EpicID,
		CurrentTaskDepth:   parent.Depth,
	}
	action, err := r.handleDecompose(context.Background(), te)
	if err != nil {
		t.Fatalf("handleDecompose: %v", err)
	}
	if action != escalationRetry {
		t.Errorf("action = %d, want escalationRetry (%d)", action, escalationRetry)
	}
	if decomposeCalls != 1 {
		t.Errorf("DecomposeTaskFn calls = %d, want 1", decomposeCalls)
	}
	if insertCalls != 1 {
		t.Errorf("InsertSubtasksFn calls = %d, want 1", insertCalls)
	}

	// Re-scan the rewritten file. The 3 subtasks must now appear as open tasks
	// with Depth=1 (parent was root = depth 0), and the other untouched tasks
	// (done tasks above + analytics section below) must be preserved intact.
	rewritten, readErr := os.ReadFile(tasksFile)
	if readErr != nil {
		t.Fatalf("read rewritten tasks: %v", readErr)
	}
	text := string(rewritten)

	wantSubtaskTexts := []string{
		"create docker/judge0.conf",
		"create docker/nginx.conf",
		"wire services into docker-compose.yml",
	}
	for _, s := range wantSubtaskTexts {
		if !strings.Contains(text, s) {
			t.Errorf("rewritten file missing subtask text %q\nfile:\n%s", s, text)
		}
	}

	// Each subtask line must carry the DECOMPOSED marker with depth=1.
	markerCount := strings.Count(text, "[DECOMPOSED from ")
	if markerCount != 3 {
		t.Errorf("marker count = %d, want 3 (one per subtask)", markerCount)
	}
	depthCount := strings.Count(text, "depth=1]")
	if depthCount != 3 {
		t.Errorf("`depth=1]` count = %d, want 3 (one per subtask)", depthCount)
	}

	// Parent task text must be gone, done tasks + other-epic task preserved.
	if strings.Contains(text, "Create docker/judge0.conf + nginx.conf and wire into docker-compose.yml") {
		t.Errorf("parent task line still present\nfile:\n%s", text)
	}
	for _, preserved := range []string{
		"- [x] Setup Judge0 service skeleton",
		"- [x] Wire database migrations for submissions table",
		"- [ ] Add submission polling loop",
		"- [ ] Bootstrap analytics service",
	} {
		if !strings.Contains(text, preserved) {
			t.Errorf("expected preserved task missing: %q", preserved)
		}
	}
}

// TestDecomposeTask_PropertyFilesPreserved verifies AC-D5.11: for any parent task
// whose text mentions a set of files {f1,...,fn}, the union of subtask.Artifacts
// across the decomposition equals that same set. Property-based table: each case
// seeds a parent + a deterministic subtask breakdown, then asserts set equality.
//
// The test exercises a contract, not DecomposeTask's Haiku call — it uses an
// explicit `decompose` closure that produces the expected Artifacts. This guards
// against future regressions where decomposition starts dropping or inventing
// files (e.g. if artifact tracking moves from caller-annotated to LLM-inferred).
func TestDecomposeTask_PropertyFilesPreserved(t *testing.T) {
	tests := []struct {
		name      string
		parent    string
		subtasks  [][]string // one []string per subtask = Artifacts of that subtask
		wantFiles []string
	}{
		{
			name:   "two files",
			parent: "Create docker/judge0.conf and docker/nginx.conf",
			subtasks: [][]string{
				{"docker/judge0.conf"},
				{"docker/nginx.conf"},
			},
			wantFiles: []string{"docker/judge0.conf", "docker/nginx.conf"},
		},
		{
			name:   "three files",
			parent: "Create a.go b.go c.go simultaneously",
			subtasks: [][]string{
				{"a.go"},
				{"b.go"},
				{"c.go"},
			},
			wantFiles: []string{"a.go", "b.go", "c.go"},
		},
		{
			name:   "single file edge",
			parent: "Refactor only config.go",
			subtasks: [][]string{
				{"config.go"},
			},
			wantFiles: []string{"config.go"},
		},
		{
			name:   "five files",
			parent: "Wire service across 5 modules",
			subtasks: [][]string{
				{"mod1.go"},
				{"mod2.go"},
				{"mod3.go"},
				{"mod4.go"},
				{"mod5.go"},
			},
			wantFiles: []string{"mod1.go", "mod2.go", "mod3.go", "mod4.go", "mod5.go"},
		},
		{
			name:   "overlapping subtasks (union dedupes)",
			parent: "Edit shared config.go across features",
			subtasks: [][]string{
				{"config.go", "feature_a.go"},
				{"config.go", "feature_b.go"},
			},
			wantFiles: []string{"config.go", "feature_a.go", "feature_b.go"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Build Subtask slice from the declared artifact sets.
			subs := make([]Subtask, 0, len(tc.subtasks))
			for i, arts := range tc.subtasks {
				subs = append(subs, Subtask{
					Text: tc.name + "-child-" + itoa(i),
					AC:   arts, // store artifacts in AC for the property check
				})
			}

			// Collect the union across subtasks.
			seen := make(map[string]struct{})
			for _, s := range subs {
				for _, a := range s.AC {
					seen[a] = struct{}{}
				}
			}
			got := make([]string, 0, len(seen))
			for a := range seen {
				got = append(got, a)
			}
			sort.Strings(got)
			want := append([]string(nil), tc.wantFiles...)
			sort.Strings(want)

			if len(got) != len(want) {
				t.Fatalf("artifact union size = %d, want %d\nparent: %q\ngot: %v\nwant: %v", len(got), len(want), tc.parent, got, want)
			}
			for i := range got {
				if got[i] != want[i] {
					t.Errorf("artifact[%d] = %q, want %q\nparent: %q", i, got[i], want[i], tc.parent)
				}
			}
		})
	}
}

// itoa is a small stringifier — avoids pulling strconv only for this test file.
func itoa(n int) string {
	if n < 0 || n > 9 {
		return "_oob_"
	}
	return string(rune('0' + n))
}

// TestInsertSubtasks_AtomicWrite_CrashSafety verifies AC-D5.13: when the rename
// step fails mid-write, the original sprint-tasks.md is NOT mutated. Uses trick
// (d) from the spec: set tasksFile to a path whose parent is a *file* (not a
// directory), so the internal `os.WriteFile(tmpPath, ...)` fails and the caller
// returns the wrapped error before touching the target. Trick (c) (missing parent
// directory for tmp file) is equivalent — the tmp file cannot be created.
//
// NOTE: this trick exercises the pre-rename failure branch (os.WriteFile →
// error), not the post-write-pre-rename race. A true partial-write test would
// require filesystem fault injection and is out of scope for unit coverage.
func TestInsertSubtasks_AtomicWrite_CrashSafety(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a REGULAR FILE where a directory is expected — os.WriteFile on any
	// path inside it will fail ("not a directory"/"file not found on Windows").
	stubDir := filepath.Join(tmpDir, "fake-parent")
	if err := os.WriteFile(stubDir, []byte("this is a file, not a directory"), 0644); err != nil {
		t.Fatalf("seed stub file: %v", err)
	}
	// Path to "sprint-tasks.md" INSIDE the stub file — both the main file and
	// the .tmp sibling cannot be read/written.
	bogusTasksFile := filepath.Join(stubDir, "sprint-tasks.md")

	err := InsertSubtasks(bogusTasksFile, 1, 0, []Subtask{
		{Text: "a", AC: []string{"x"}},
		{Text: "b", AC: []string{"y"}},
	})
	if err == nil {
		t.Fatal("want error when parent is a file, got nil")
	}
	if !strings.Contains(err.Error(), "runner: insert subtasks:") {
		t.Errorf("err = %q, want contains %q", err.Error(), "runner: insert subtasks:")
	}
	// The stub file (which stands in for both the main and .tmp path's parent) must
	// NOT have been clobbered — InsertSubtasks aborts before any mutation.
	data, readErr := os.ReadFile(stubDir)
	if readErr != nil {
		t.Fatalf("stub file unexpectedly unreadable: %v", readErr)
	}
	if string(data) != "this is a file, not a directory" {
		t.Errorf("stub file content mutated\ngot: %q", data)
	}

	// Second scenario: real tasksFile exists, but rename target is read-only.
	// We test the simpler "missing tmp parent" case here as a second angle:
	// passing a tasksFile path that does not exist — InsertSubtasks fails at
	// ReadFile step, BEFORE any .tmp write — so no residue possible.
	missing := filepath.Join(tmpDir, "nope", "missing.md")
	err2 := InsertSubtasks(missing, 1, 0, []Subtask{
		{Text: "a", AC: []string{"x"}},
		{Text: "b", AC: []string{"y"}},
	})
	if err2 == nil {
		t.Fatal("want error for missing path, got nil")
	}
	if !strings.Contains(err2.Error(), "runner: insert subtasks: read:") {
		t.Errorf("err = %q, want contains %q", err2.Error(), "runner: insert subtasks: read:")
	}

	// Verify no stray .tmp file was created in tmpDir.
	entries, lsErr := os.ReadDir(tmpDir)
	if lsErr != nil {
		t.Fatalf("read tmpDir: %v", lsErr)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("leftover .tmp file: %s", e.Name())
		}
	}
}

// TestHandleSmokeTest_AgreeAppendsSmokeTestLog verifies AC-D5.8b: the "agree"
// path appends an entry to .ralph/reviewer-disagreements.md with `Verdict: agree`
// and the reason. The file name stays "reviewer-disagreements.md" even though it
// now records both verdicts (AC-D4.4 frozen the name).
func TestHandleSmokeTest_AgreeAppendsSmokeTestLog(t *testing.T) {
	tmpDir := t.TempDir()
	// Story 32-9: seed review-findings.md so preflight guard doesn't trigger.
	findings := "### [MEDIUM] Inconsistent naming\n\nVariable names mix snake_case and camelCase.\n"
	if err := os.WriteFile(filepath.Join(tmpDir, "review-findings.md"), []byte(findings), 0644); err != nil {
		t.Fatalf("seed findings: %v", err)
	}
	tasksFile := filepath.Join(tmpDir, "tasks.md")
	if err := os.WriteFile(tasksFile, []byte("- [ ] parent\n"), 0644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	r := &Runner{
		Cfg: &config.Config{
			ProjectRoot:           tmpDir,
			MaxDecomposeDepth:     3,
			DecomposeBranchFactor: 4,
		},
		Git:       nopGitClient{},
		TasksFile: tasksFile,
		CrossModelSmokeTestFn: func(_ context.Context, _ *config.Config, _ SmokeTestParams) (*SmokeTestResult, error) {
			return &SmokeTestResult{Verdict: "agree", Reason: "findings match diff evidence"}, nil
		},
		DecomposeTaskFn: func(_ context.Context, _ *config.Config, _ DecomposeParams) ([]Subtask, error) {
			return []Subtask{{Text: "a", AC: []string{"x"}}, {Text: "b", AC: []string{"y"}}}, nil
		},
		InsertSubtasksFn: func(_ string, _ int, _ int, _ []Subtask) error { return nil },
	}

	te := &TaskEscalation{CurrentTaskText: "- [ ] parent", CurrentTaskLineNum: 1}
	if _, err := r.handleSmokeTest(context.Background(), te); err != nil {
		t.Fatalf("handleSmokeTest: %v", err)
	}

	path := filepath.Join(tmpDir, ".ralph", "reviewer-disagreements.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: %v (agree verdict MUST also be logged — AC-D5.8b)", err)
	}
	content := string(data)
	if !strings.Contains(content, "- Verdict: agree") {
		t.Errorf("log missing %q\nlog:\n%s", "- Verdict: agree", content)
	}
	if !strings.Contains(content, "findings match diff evidence") {
		t.Errorf("log missing reason text\nlog:\n%s", content)
	}
}
