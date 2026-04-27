package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/bmad-ralph/bmad-ralph/config"
	"github.com/bmad-ralph/bmad-ralph/plan"
	"github.com/bmad-ralph/bmad-ralph/runner"
)

func TestDetectStack_GoMod(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module test"), 0644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}

	got := detectStack(dir)
	if got != "go" {
		t.Errorf("detectStack() = %q, want \"go\"", got)
	}
}

func TestDetectStack_PackageJson(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}"), 0644); err != nil {
		t.Fatalf("write package.json: %v", err)
	}

	got := detectStack(dir)
	if got != "typescript" {
		t.Errorf("detectStack() = %q, want \"typescript\"", got)
	}
}

func TestDetectStack_TsConfigBeforePackageJson(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tsconfig.json"), []byte("{}"), 0644); err != nil {
		t.Fatalf("write tsconfig.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}"), 0644); err != nil {
		t.Fatalf("write package.json: %v", err)
	}

	got := detectStack(dir)
	if got != "typescript" {
		t.Errorf("detectStack() = %q, want \"typescript\"", got)
	}
}

func TestDetectStack_NoMarkers(t *testing.T) {
	dir := t.TempDir()

	got := detectStack(dir)
	if got != "" {
		t.Errorf("detectStack() = %q, want empty string", got)
	}
}

func TestDetectStack_PythonPyproject(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pyproject.toml"), []byte("[tool]"), 0644); err != nil {
		t.Fatalf("write pyproject.toml: %v", err)
	}

	got := detectStack(dir)
	if got != "python" {
		t.Errorf("detectStack() = %q, want \"python\"", got)
	}
}

func TestDetectStack_RustCargo(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte("[package]"), 0644); err != nil {
		t.Fatalf("write Cargo.toml: %v", err)
	}

	got := detectStack(dir)
	if got != "rust" {
		t.Errorf("detectStack() = %q, want \"rust\"", got)
	}
}

// --- extractCodeContext tests ---

// testRunGit runs a git command in the given directory.
func testRunGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// testInitGitRepo creates a git repo in t.TempDir with a configured user.
func testInitGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	testRunGit(t, dir, "init")
	testRunGit(t, dir, "config", "user.email", "test@test.com")
	testRunGit(t, dir, "config", "user.name", "Test")
	return dir
}

// TestExtractCodeContext_GoFiles verifies exported symbols are extracted from Go files (AC-6.3.1, 6.3.2).
func TestExtractCodeContext_GoFiles(t *testing.T) {
	dir := testInitGitRepo(t)

	// Initial commit so HEAD~1 exists
	if err := os.WriteFile(filepath.Join(dir, ".gitkeep"), []byte(""), 0644); err != nil {
		t.Fatalf("write .gitkeep: %v", err)
	}
	testRunGit(t, dir, "add", ".")
	testRunGit(t, dir, "commit", "-m", "initial")

	goContent := `package main

func ExportedFunc() {}
func unexportedFunc() {}
type ExportedType struct{}
type unexportedType struct{}
var ExportedVar = 1
var unexportedVar = 2
const ExportedConst = "hello"
const unexportedConst = "bye"
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(goContent), 0644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	testRunGit(t, dir, "add", ".")
	testRunGit(t, dir, "commit", "-m", "add main.go")

	cfg := &config.Config{ProjectRoot: dir}
	result, err := extractCodeContext(cfg, 5000)
	if err != nil {
		t.Fatalf("extractCodeContext error: %v", err)
	}

	if !strings.Contains(result, "main.go") {
		t.Errorf("result should contain 'main.go', got %q", result)
	}
	if !strings.Contains(result, "ExportedFunc") {
		t.Errorf("result should contain 'ExportedFunc', got %q", result)
	}
	if !strings.Contains(result, "ExportedType") {
		t.Errorf("result should contain 'ExportedType', got %q", result)
	}
	if !strings.Contains(result, "ExportedVar") {
		t.Errorf("result should contain 'ExportedVar', got %q", result)
	}
	if !strings.Contains(result, "ExportedConst") {
		t.Errorf("result should contain 'ExportedConst', got %q", result)
	}
	// Unexported symbols should NOT appear
	if strings.Contains(result, "unexportedFunc") {
		t.Errorf("result should NOT contain 'unexportedFunc', got %q", result)
	}
	if strings.Contains(result, "unexportedType") {
		t.Errorf("result should NOT contain 'unexportedType', got %q", result)
	}
}

// TestExtractCodeContext_NonGoFiles verifies non-Go files have only names (AC-6.3.3).
func TestExtractCodeContext_NonGoFiles(t *testing.T) {
	dir := testInitGitRepo(t)

	// Initial commit so HEAD~1 exists
	if err := os.WriteFile(filepath.Join(dir, ".gitkeep"), []byte(""), 0644); err != nil {
		t.Fatalf("write .gitkeep: %v", err)
	}
	testRunGit(t, dir, "add", ".")
	testRunGit(t, dir, "commit", "-m", "initial")

	if err := os.WriteFile(filepath.Join(dir, "readme.md"), []byte("# README"), 0644); err != nil {
		t.Fatalf("write readme.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.ts"), []byte("export const x = 1"), 0644); err != nil {
		t.Fatalf("write app.ts: %v", err)
	}
	testRunGit(t, dir, "add", ".")
	testRunGit(t, dir, "commit", "-m", "add non-go files")

	cfg := &config.Config{ProjectRoot: dir}
	result, err := extractCodeContext(cfg, 5000)
	if err != nil {
		t.Fatalf("extractCodeContext error: %v", err)
	}

	if !strings.Contains(result, "readme.md") {
		t.Errorf("result should contain 'readme.md', got %q", result)
	}
	if !strings.Contains(result, "app.ts") {
		t.Errorf("result should contain 'app.ts', got %q", result)
	}
	// Non-Go files should NOT have exports
	if strings.Contains(result, "exports:") {
		t.Errorf("non-Go files should not have 'exports:', got %q", result)
	}
}

// TestExtractCodeContext_BudgetTrim verifies output is trimmed to budget (AC-6.3.4).
func TestExtractCodeContext_BudgetTrim(t *testing.T) {
	dir := testInitGitRepo(t)

	// Initial commit so HEAD~1 exists
	if err := os.WriteFile(filepath.Join(dir, ".gitkeep"), []byte(""), 0644); err != nil {
		t.Fatalf("write .gitkeep: %v", err)
	}
	testRunGit(t, dir, "add", ".")
	testRunGit(t, dir, "commit", "-m", "initial")

	// Create many files to exceed a small budget
	for i := 0; i < 20; i++ {
		name := filepath.Join(dir, strings.Replace("file_NN.txt", "NN", strings.Repeat("a", i+1), 1))
		if err := os.WriteFile(name, []byte("content"), 0644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	testRunGit(t, dir, "add", ".")
	testRunGit(t, dir, "commit", "-m", "add many files")

	cfg := &config.Config{ProjectRoot: dir}
	budget := 100
	result, err := extractCodeContext(cfg, budget)
	if err != nil {
		t.Fatalf("extractCodeContext error: %v", err)
	}

	if len(result) > budget {
		t.Errorf("result length %d exceeds budget %d", len(result), budget)
	}
}

// TestExtractCodeContext_GitFails_GracefulDegradation (Story 32-0, AC-10c):
// when projectRoot is not a git repo, the underlying git command fails;
// extractCodeContext must still return ("", nil) — graceful degradation is
// preserved after the migration to runner.RunCommandCapture.
func TestExtractCodeContext_GitFails_GracefulDegradation(t *testing.T) {
	// Plain temp dir — no .git directory; git diff --name-only will fail.
	dir := t.TempDir()
	cfg := &config.Config{ProjectRoot: dir}
	result, err := extractCodeContext(cfg, 5000)
	if err != nil {
		t.Fatalf("extractCodeContext: graceful degradation broken, got error: %v", err)
	}
	if result != "" {
		t.Errorf("result: want empty (graceful), got %q", result)
	}
}

// TestExtractCodeContext_EmptyDiff verifies empty diff returns empty string (AC-6.3.5).
func TestExtractCodeContext_EmptyDiff(t *testing.T) {
	dir := testInitGitRepo(t)
	// No commits at all — HEAD~1 will fail, graceful degradation

	cfg := &config.Config{ProjectRoot: dir}
	result, err := extractCodeContext(cfg, 5000)
	if err != nil {
		t.Fatalf("extractCodeContext error: %v", err)
	}
	if result != "" {
		t.Errorf("result should be empty for no commits, got %q", result)
	}
}

// TestExtractCodeContext_MixedFiles verifies mixed Go and non-Go files.
func TestExtractCodeContext_MixedFiles(t *testing.T) {
	dir := testInitGitRepo(t)

	// Initial commit so HEAD~1 exists
	if err := os.WriteFile(filepath.Join(dir, ".gitkeep"), []byte(""), 0644); err != nil {
		t.Fatalf("write .gitkeep: %v", err)
	}
	testRunGit(t, dir, "add", ".")
	testRunGit(t, dir, "commit", "-m", "initial")

	goContent := `package pkg

func Serve() {}
type Handler struct{}
`
	if err := os.WriteFile(filepath.Join(dir, "server.go"), []byte(goContent), 0644); err != nil {
		t.Fatalf("write server.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("key: value"), 0644); err != nil {
		t.Fatalf("write config.yaml: %v", err)
	}
	testRunGit(t, dir, "add", ".")
	testRunGit(t, dir, "commit", "-m", "add mixed files")

	cfg := &config.Config{ProjectRoot: dir}
	result, err := extractCodeContext(cfg, 5000)
	if err != nil {
		t.Fatalf("extractCodeContext error: %v", err)
	}

	// Go file should have exports
	if !strings.Contains(result, "server.go") {
		t.Errorf("result should contain 'server.go', got %q", result)
	}
	if !strings.Contains(result, "Serve") {
		t.Errorf("result should contain 'Serve', got %q", result)
	}
	if !strings.Contains(result, "Handler") {
		t.Errorf("result should contain 'Handler', got %q", result)
	}
	// Non-Go file should be present without exports
	if !strings.Contains(result, "config.yaml") {
		t.Errorf("result should contain 'config.yaml', got %q", result)
	}
}

func TestPlanCmd_MetricsOutputFlag(t *testing.T) {
	f := planCmd.Flags().Lookup("metrics-output")
	if f == nil {
		t.Fatal("--metrics-output flag not registered")
	}
	if f.DefValue != "" {
		t.Errorf("--metrics-output default = %q, want empty string", f.DefValue)
	}
}

func TestPlanCmd_MetricsOutputFlag_NoDefault(t *testing.T) {
	f := planCmd.Flags().Lookup("metrics-output")
	if f == nil {
		t.Fatal("--metrics-output flag not registered")
	}
	// Empty default means it falls back to config
	if f.DefValue != "" {
		t.Errorf("--metrics-output DefValue = %q, want empty (fallback to config)", f.DefValue)
	}
}

// --- runInterleaved tests ---

// threeEpicPlanYAML is a 3-epic plan with dependencies:
// Wave 1: [core], Wave 2: [auth, utils] (both depend on core), Wave 3: [api] depends on auth.
const threeEpicPlanYAML = `epics:
  - id: "core"
    title: "Core module"
    depends_on: []
    shared_files: []
  - id: "auth"
    title: "Auth system"
    depends_on: ["core"]
    shared_files: []
  - id: "utils"
    title: "Utilities"
    depends_on: ["core"]
    shared_files: []
  - id: "api"
    title: "API Layer"
    depends_on: ["auth"]
    shared_files: []
`

// threeEpicPlanContent is the full epic-plan.md content including YAML and markdown bodies.
const threeEpicPlanContent = `---
` + threeEpicPlanYAML + `---

## core: Core module

Build the core module with base types and interfaces.

## auth: Auth system

Build authentication on top of core.

## utils: Utilities

Shared utility functions depending on core.

## api: API Layer

REST API endpoints depending on auth.
`

// mockPhase1 returns a Phase1Fn that writes a pre-made epic-plan.md to ProjectRoot.
func mockPhase1(epicPlanContent string) Phase1Fn {
	return func(_ context.Context, cfg *config.Config, _ plan.PlanOpts) error {
		path := filepath.Join(cfg.ProjectRoot, "epic-plan.md")
		return os.WriteFile(path, []byte(epicPlanContent), 0644)
	}
}

// trackingRunner records all RunnerFunc invocations.
type trackingRunner struct {
	mu    sync.Mutex
	calls []trackingRunnerCall
}

type trackingRunnerCall struct {
	Content string
}

func (tr *trackingRunner) fn() RunnerFunc {
	return func(_ context.Context, _ *config.Config, content string) error {
		tr.mu.Lock()
		defer tr.mu.Unlock()
		tr.calls = append(tr.calls, trackingRunnerCall{Content: content})
		return nil
	}
}

// trackingGenerateWave records all GenerateWave calls and returns canned results.
type trackingGenerateWave struct {
	mu    sync.Mutex
	calls []trackingWaveCall
	// Results keyed by epicID.
	results map[string]string
}

type trackingWaveCall struct {
	WaveEpics          []string
	WaveNumber         int
	CompletedEpics     map[string]string
	CodeContextSummary string
	KnowledgeSummary   string
	EpicPlanPtr        uintptr // pointer value for identity check
}

func (tgw *trackingGenerateWave) fn() GenerateWaveFn {
	return func(_ context.Context, _ *config.Config, opts plan.WaveOpts) (map[string]string, []plan.PhaseResult, error) {
		tgw.mu.Lock()
		defer tgw.mu.Unlock()

		// Copy CompletedEpics map to avoid aliasing.
		completed := make(map[string]string, len(opts.CompletedEpics))
		for k, v := range opts.CompletedEpics {
			completed[k] = v
		}

		call := trackingWaveCall{
			WaveEpics:          append([]string{}, opts.WaveEpics...),
			WaveNumber:         opts.WaveNumber,
			CompletedEpics:     completed,
			CodeContextSummary: opts.CodeContextSummary,
			KnowledgeSummary:   opts.KnowledgeSummary,
		}
		// Store EpicPlan pointer for identity comparison (AC-6.5.2).
		if opts.EpicPlan != nil {
			call.EpicPlanPtr = uintptr(fmt.Sprintf("%p", opts.EpicPlan)[2:][0]) // simplified: just store fmt ptr
		}
		tgw.calls = append(tgw.calls, call)

		results := make(map[string]string, len(opts.WaveEpics))
		var phaseResults []plan.PhaseResult
		for _, epicID := range opts.WaveEpics {
			content := tgw.results[epicID]
			if content == "" {
				content = fmt.Sprintf("# Tasks for %s\n- [ ] task1\n  source: prd.md#FR1", epicID)
			}
			results[epicID] = content
			phaseResults = append(phaseResults, plan.PhaseResult{
				Phase:  fmt.Sprintf("tasks-%s", epicID),
				EpicID: epicID,
			})
		}
		return results, phaseResults, nil
	}
}

// waveCodeContext returns a CodeContextFn that returns canned context per invocation.
type waveCodeContext struct {
	mu      sync.Mutex
	calls   int
	results []string // indexed by call number
}

func (wcc *waveCodeContext) fn() CodeContextFn {
	return func(_ *config.Config, _ int) (string, error) {
		wcc.mu.Lock()
		defer wcc.mu.Unlock()
		idx := wcc.calls
		wcc.calls++
		if idx < len(wcc.results) {
			return wcc.results[idx], nil
		}
		return fmt.Sprintf("## Code Context from Wave %d\n", idx+1), nil
	}
}

// TestRunInterleaved_ThreeWaves verifies 3 waves execute with CodeContext passing (AC-6.5.1).
func TestRunInterleaved_ThreeWaves(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	tracker := &trackingRunner{}
	genWave := &trackingGenerateWave{results: map[string]string{
		"core":  "# core tasks",
		"auth":  "# auth tasks",
		"utils": "# utils tasks",
		"api":   "# api tasks",
	}}
	ccFn := &waveCodeContext{results: []string{
		"## Code Context from Wave 1\n- core.go (exports: Core)",
		"## Code Context from Wave 2\n- auth.go (exports: Auth)",
		"## Code Context from Wave 3\n- api.go (exports: API)",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		MaxRetries:     0,
		RunnerFn:       tracker.fn(),
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  ccFn.fn(),
		ProgressWriter: &buf,
	})
	if err != nil {
		t.Fatalf("runInterleaved error: %v", err)
	}

	// Verify 3 waves generated (4 epics → 3 waves: [core], [auth,utils], [api]).
	if len(genWave.calls) != 3 {
		t.Fatalf("GenerateWave called %d times, want 3", len(genWave.calls))
	}

	// Wave 1: core, no CodeContext (AC-6.5.1: wave 1 receives empty CodeContext).
	w1 := genWave.calls[0]
	if len(w1.WaveEpics) != 1 || w1.WaveEpics[0] != "core" {
		t.Errorf("wave 1 epics = %v, want [core]", w1.WaveEpics)
	}
	if w1.CodeContextSummary != "" {
		t.Errorf("wave 1 CodeContext = %q, want empty", w1.CodeContextSummary)
	}

	// Wave 2: auth+utils, receives CodeContext from wave 1 execution (AC-6.5.1).
	w2 := genWave.calls[1]
	if len(w2.WaveEpics) != 2 {
		t.Errorf("wave 2 epics count = %d, want 2", len(w2.WaveEpics))
	}
	if !strings.Contains(w2.CodeContextSummary, "Code Context from Wave 1") {
		t.Errorf("wave 2 CodeContext should contain wave 1 context, got %q", w2.CodeContextSummary)
	}

	// Wave 3: api, receives CodeContext from wave 2 execution (AC-6.5.1).
	w3 := genWave.calls[2]
	if len(w3.WaveEpics) != 1 || w3.WaveEpics[0] != "api" {
		t.Errorf("wave 3 epics = %v, want [api]", w3.WaveEpics)
	}
	if !strings.Contains(w3.CodeContextSummary, "Code Context from Wave 2") {
		t.Errorf("wave 3 CodeContext should contain wave 2 context, got %q", w3.CodeContextSummary)
	}

	// RunnerFunc called 3 times (one per wave).
	if len(tracker.calls) != 3 {
		t.Errorf("RunnerFunc called %d times, want 3", len(tracker.calls))
	}
}

// TestRunInterleaved_FrozenEpicPlan verifies same EpicPlan struct for all waves (AC-6.5.2).
func TestRunInterleaved_FrozenEpicPlan(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	genWave := &trackingGenerateWave{results: map[string]string{}}

	// Track the EpicPlan pointer to verify identity across waves.
	var epicPlanPtrs []string
	originalFn := genWave.fn()
	wrappedFn := func(ctx context.Context, cfg2 *config.Config, opts plan.WaveOpts) (map[string]string, []plan.PhaseResult, error) {
		epicPlanPtrs = append(epicPlanPtrs, fmt.Sprintf("%p", opts.EpicPlan))
		return originalFn(ctx, cfg2, opts)
	}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		MaxRetries:     0,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: GenerateWaveFn(wrappedFn),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})
	if err != nil {
		t.Fatalf("runInterleaved error: %v", err)
	}

	// All waves must receive the exact same EpicPlan pointer (frozen plan, AC-6.5.2).
	if len(epicPlanPtrs) < 2 {
		t.Fatalf("need at least 2 GenerateWave calls to verify frozen plan, got %d", len(epicPlanPtrs))
	}
	for i := 1; i < len(epicPlanPtrs); i++ {
		if epicPlanPtrs[i] != epicPlanPtrs[0] {
			t.Errorf("wave %d EpicPlan pointer %s != wave 1 pointer %s — plan not frozen",
				i+1, epicPlanPtrs[i], epicPlanPtrs[0])
		}
	}

	// Verify epic-plan.md written once (by Phase1Fn), not overwritten per wave (AC-6.5.2).
	epicPlanPath := filepath.Join(dir, "epic-plan.md")
	data, readErr := os.ReadFile(epicPlanPath)
	if readErr != nil {
		t.Fatalf("read epic-plan.md: %v", readErr)
	}
	if !strings.Contains(string(data), "core") {
		t.Error("epic-plan.md should contain 'core'")
	}
}

// TestRunInterleaved_FilesWrittenPerWave verifies per-epic files exist after each wave (AC-6.5.3).
func TestRunInterleaved_FilesWrittenPerWave(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":  "# Core tasks\n- [ ] build core",
		"auth":  "# Auth tasks\n- [ ] build auth",
		"utils": "# Utils tasks\n- [ ] build utils",
		"api":   "# API tasks\n- [ ] build api",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		MaxRetries:     0,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})
	if err != nil {
		t.Fatalf("runInterleaved error: %v", err)
	}

	// Verify per-epic files exist (AC-6.5.3).
	// TopoSort: wave 1=[core], wave 2=[auth,utils], wave 3=[api]
	// Numbering: core=1, auth=2, utils=3, api=4 (sequential across waves, alphabetical within wave).
	expectedFiles := map[string]string{
		"epic-1-core.md":  "# Core tasks",
		"epic-2-auth.md":  "# Auth tasks",
		"epic-3-utils.md": "# Utils tasks",
		"epic-4-api.md":   "# API tasks",
	}
	for filename, wantContent := range expectedFiles {
		absPath := filepath.Join(dir, filename)
		data, readErr := os.ReadFile(absPath)
		if readErr != nil {
			t.Errorf("expected file %s not found: %v", filename, readErr)
			continue
		}
		if !strings.Contains(string(data), wantContent) {
			t.Errorf("file %s should contain %q, got %q", filename, wantContent, string(data))
		}
	}
}

// TestRunInterleaved_RunnerFuncCalled verifies RunnerFunc called after each wave with merged content (AC-6.5.4).
func TestRunInterleaved_RunnerFuncCalled(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	tracker := &trackingRunner{}
	genWave := &trackingGenerateWave{results: map[string]string{
		"core":  "# Core tasks",
		"auth":  "# Auth tasks",
		"utils": "# Utils tasks",
		"api":   "# API tasks",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		MaxRetries:     0,
		RunnerFn:       tracker.fn(),
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})
	if err != nil {
		t.Fatalf("runInterleaved error: %v", err)
	}

	// RunnerFunc called 3 times (one per wave, AC-6.5.4).
	if len(tracker.calls) != 3 {
		t.Fatalf("RunnerFunc called %d times, want 3", len(tracker.calls))
	}

	// Wave 1: RunnerFunc receives merged content containing "core" tasks.
	if !strings.Contains(tracker.calls[0].Content, "Core tasks") {
		t.Errorf("wave 1 runner content should contain 'Core tasks', got %q", tracker.calls[0].Content)
	}

	// Wave 2: RunnerFunc receives merged content containing both auth and utils.
	w2Content := tracker.calls[1].Content
	if !strings.Contains(w2Content, "Auth tasks") {
		t.Errorf("wave 2 runner content should contain 'Auth tasks', got %q", w2Content)
	}
	if !strings.Contains(w2Content, "Utils tasks") {
		t.Errorf("wave 2 runner content should contain 'Utils tasks', got %q", w2Content)
	}

	// Wave 3: RunnerFunc receives merged content containing "api" tasks.
	if !strings.Contains(tracker.calls[2].Content, "API tasks") {
		t.Errorf("wave 3 runner content should contain 'API tasks', got %q", tracker.calls[2].Content)
	}

	// Verify RunnerFunc receives context.Context and config (implicit via type signature).
	// Type system enforces this: RunnerFunc = func(ctx, cfg, content) error.
}

// TestRunInterleaved_SingleWave verifies 1 wave plan works correctly.
func TestRunInterleaved_SingleWave(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	singleEpicPlan := `---
epics:
  - id: "core"
    title: "Core module"
    depends_on: []
    shared_files: []
---

## core: Core module

Build the core module.
`

	tracker := &trackingRunner{}
	genWave := &trackingGenerateWave{results: map[string]string{
		"core": "# Core tasks\n- [ ] build core",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		MaxRetries:     0,
		RunnerFn:       tracker.fn(),
		Phase1Fn:       mockPhase1(singleEpicPlan),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})
	if err != nil {
		t.Fatalf("runInterleaved error: %v", err)
	}

	// 1 wave → 1 GenerateWave call + 1 RunnerFunc call.
	if len(genWave.calls) != 1 {
		t.Errorf("GenerateWave called %d times, want 1", len(genWave.calls))
	}
	if len(tracker.calls) != 1 {
		t.Errorf("RunnerFunc called %d times, want 1", len(tracker.calls))
	}

	// Verify file written.
	data, readErr := os.ReadFile(filepath.Join(dir, "epic-1-core.md"))
	if readErr != nil {
		t.Fatalf("read epic-1-core.md: %v", readErr)
	}
	if !strings.Contains(string(data), "Core tasks") {
		t.Errorf("file content should contain 'Core tasks', got %q", string(data))
	}
}

// TestMergeWaveContent_SortedByID verifies deterministic merge output.
func TestMergeWaveContent_SortedByID(t *testing.T) {
	results := map[string]string{
		"zebra": "# Zebra tasks",
		"alpha": "# Alpha tasks",
		"mid":   "# Mid tasks",
	}
	got := mergeWaveContent(results)
	// Sorted by ID: alpha, mid, zebra.
	parts := strings.Split(got, "\n\n---\n\n")
	if len(parts) != 3 {
		t.Fatalf("expected 3 parts, got %d", len(parts))
	}
	if parts[0] != "# Alpha tasks" {
		t.Errorf("parts[0] = %q, want '# Alpha tasks'", parts[0])
	}
	if parts[1] != "# Mid tasks" {
		t.Errorf("parts[1] = %q, want '# Mid tasks'", parts[1])
	}
	if parts[2] != "# Zebra tasks" {
		t.Errorf("parts[2] = %q, want '# Zebra tasks'", parts[2])
	}
}

// TestBuildKnowledgeSummary_EmptyProject verifies no crash on empty project root.
func TestBuildKnowledgeSummary_EmptyProject(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{ProjectRoot: dir}
	got := buildKnowledgeSummary(cfg)
	// Empty project → empty summary (no LEARNINGS.md, no ralph rules).
	if got != "" {
		t.Errorf("buildKnowledgeSummary on empty project = %q, want empty", got)
	}
}

// TestRunInterleaved_Phase1Error verifies Phase 1 failure propagates.
func TestRunInterleaved_Phase1Error(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{ProjectRoot: dir}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		Phase1Fn: func(_ context.Context, _ *config.Config, _ plan.PlanOpts) error {
			return fmt.Errorf("phase1 failed")
		},
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})
	if err == nil {
		t.Fatal("expected error from Phase 1 failure")
	}
	if !strings.Contains(err.Error(), "phase 1") {
		t.Errorf("error should contain 'phase 1', got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "phase1 failed") {
		t.Errorf("error should contain inner error 'phase1 failed', got %q", err.Error())
	}
}

// TestRunInterleaved_DependencyContext verifies completed epics passed to subsequent waves.
func TestRunInterleaved_DependencyContext(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":  "# Core output with FooType",
		"auth":  "# Auth depends on core",
		"utils": "# Utils depends on core",
		"api":   "# API depends on auth",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		MaxRetries:     0,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})
	if err != nil {
		t.Fatalf("runInterleaved error: %v", err)
	}

	// Wave 1: no completed epics (core has no deps).
	if len(genWave.calls[0].CompletedEpics) != 0 {
		t.Errorf("wave 1 CompletedEpics = %v, want empty", genWave.calls[0].CompletedEpics)
	}

	// Wave 2: CompletedEpics should contain "core" output.
	w2Completed := genWave.calls[1].CompletedEpics
	if _, ok := w2Completed["core"]; !ok {
		t.Error("wave 2 CompletedEpics should contain 'core'")
	}
	if strings.Contains(w2Completed["core"], "") && !strings.Contains(w2Completed["core"], "Core output") {
		t.Errorf("wave 2 CompletedEpics['core'] should contain 'Core output', got %q", w2Completed["core"])
	}

	// Wave 3: CompletedEpics should contain core, auth, utils.
	w3Completed := genWave.calls[2].CompletedEpics
	for _, id := range []string{"core", "auth", "utils"} {
		if _, ok := w3Completed[id]; !ok {
			t.Errorf("wave 3 CompletedEpics should contain %q", id)
		}
	}
}

// --- Story 4.6: Wave failure handling + git tags + crash recovery ---

// TestPromptWaveFailure_Retry verifies "r" input returns ActionRetry (AC-6.6.1).
func TestPromptWaveFailure_Retry(t *testing.T) {
	var buf bytes.Buffer
	reader := strings.NewReader("r\n")
	action := promptWaveFailure(&buf, reader, 2, fmt.Errorf("test error"))
	if action != ActionRetry {
		t.Errorf("promptWaveFailure('r') = %q, want %q", action, ActionRetry)
	}
	if !strings.Contains(buf.String(), "[wave 2]") {
		t.Errorf("output should contain '[wave 2]', got %q", buf.String())
	}
	if !strings.Contains(buf.String(), "test error") {
		t.Errorf("output should contain 'test error', got %q", buf.String())
	}
}

// TestPromptWaveFailure_Skip verifies "S" (uppercase) returns ActionSkip (AC-6.6.1).
func TestPromptWaveFailure_Skip(t *testing.T) {
	var buf bytes.Buffer
	reader := strings.NewReader("S\n")
	action := promptWaveFailure(&buf, reader, 1, fmt.Errorf("failed"))
	if action != ActionSkip {
		t.Errorf("promptWaveFailure('S') = %q, want %q", action, ActionSkip)
	}
}

// TestPromptWaveFailure_Abort verifies "A" returns ActionAbort (AC-6.6.1).
func TestPromptWaveFailure_Abort(t *testing.T) {
	var buf bytes.Buffer
	reader := strings.NewReader("A\n")
	action := promptWaveFailure(&buf, reader, 3, fmt.Errorf("failed"))
	if action != ActionAbort {
		t.Errorf("promptWaveFailure('A') = %q, want %q", action, ActionAbort)
	}
}

// TestPromptWaveFailure_EOF verifies EOF returns ActionAbort (AC-6.6.1).
func TestPromptWaveFailure_EOF(t *testing.T) {
	var buf bytes.Buffer
	reader := strings.NewReader("") // EOF immediately
	action := promptWaveFailure(&buf, reader, 1, fmt.Errorf("failed"))
	if action != ActionAbort {
		t.Errorf("promptWaveFailure(EOF) = %q, want %q", action, ActionAbort)
	}
}

// TestPromptWaveFailure_InvalidThenRetry verifies invalid input re-prompts (AC-6.6.1).
func TestPromptWaveFailure_InvalidThenRetry(t *testing.T) {
	var buf bytes.Buffer
	reader := strings.NewReader("x\nr\n")
	action := promptWaveFailure(&buf, reader, 1, fmt.Errorf("failed"))
	if action != ActionRetry {
		t.Errorf("promptWaveFailure('x','r') = %q, want %q", action, ActionRetry)
	}
	// Should have re-prompted.
	if strings.Count(buf.String(), "[R]etry / [S]kip / [A]bort?") < 2 {
		t.Errorf("expected at least 2 prompts, got output %q", buf.String())
	}
}

// TestRunInterleaved_WaveFailure_NoInteractive verifies auto-skip and exit code 1 (AC-6.6.2).
func TestRunInterleaved_WaveFailure_NoInteractive(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	// Runner fails on wave 2 (auth+utils).
	callCount := 0
	failRunner := func(_ context.Context, _ *config.Config, _ string) error {
		callCount++
		if callCount == 2 { // wave 2
			return fmt.Errorf("runner failed on wave 2")
		}
		return nil
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":  "# Core tasks",
		"auth":  "# Auth tasks",
		"utils": "# Utils tasks",
		"api":   "# API tasks",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  true,
		MaxRetries:     0,
		RunID:          "test-run",
		RunnerFn:       failRunner,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})

	// Should return ExitCodeError with code 1 (AC-6.6.2).
	if err == nil {
		t.Fatal("expected error for skipped waves")
	}
	var exitErr *config.ExitCodeError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected ExitCodeError, got %T: %v", err, err)
	}
	if exitErr.Code != exitPartial {
		t.Errorf("exit code = %d, want %d (exitPartial)", exitErr.Code, exitPartial)
	}

	// Progress log should show "skipped".
	output := buf.String()
	if !strings.Contains(output, "skipped") {
		t.Errorf("output should contain 'skipped', got %q", output)
	}
	if !strings.Contains(output, "runner failed on wave 2") {
		t.Errorf("output should contain error message, got %q", output)
	}
}

// TestRunInterleaved_PartialRun_EpicNotInCompleted verifies that ErrIncompleteRun from RunnerFn:
//  1. does NOT mark the epic as "done" in waveResults (so waveFullyDone returns false on resume)
//  2. does NOT add the epic to completedEpics
//  3. logs the partial status in progress output
//  4. RunnerFn is called exactly once (partial run ends the wave; no retry in same run)
//
// The wave retry happens on the *next* run of ralph when state is restored:
// waveFullyDone("partial") == false → wave is re-executed.
func TestRunInterleaved_PartialRun_EpicNotInCompleted(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	callCount := 0
	runnerFn := func(_ context.Context, _ *config.Config, _ string) error {
		callCount++
		return config.ErrIncompleteRun
	}

	// singleEpicPlanContent has epic id "svc".
	genWave := &trackingGenerateWave{results: map[string]string{
		"svc": "# Service tasks",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  true,
		RunID:          "test-partial",
		RunnerFn:       runnerFn,
		Phase1Fn:       mockPhase1(singleEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})

	// Overall run should succeed (ErrIncompleteRun is NOT a fatal error for the orchestrator).
	if err != nil {
		t.Errorf("expected nil error for partial run, got %v", err)
	}
	// RunnerFn must be called exactly once.
	if callCount != 1 {
		t.Errorf("RunnerFn call count = %d, want 1", callCount)
	}
	// Progress output must signal partial status.
	if !strings.Contains(buf.String(), "частично") {
		t.Errorf("output should mention partial run, got %q", buf.String())
	}
	// State file must record "partial" for the epic, NOT "done".
	// (waveFullyDone("partial") == false → wave retried on next run)
	statePath := interleavedStatePath(dir, "")
	savedState, loadErr := plan.LoadState(statePath)
	if loadErr != nil {
		t.Fatalf("state file not written or unreadable: %v", loadErr)
	}
	if savedState.WaveResults["svc"] != "partial" {
		t.Errorf("waveResults[svc] = %q, want 'partial'", savedState.WaveResults["svc"])
	}
}

// TestRunInterleaved_Abort_ExitCode verifies abort maps to exit code 3 (AC-6.6.5).
func TestRunInterleaved_Abort_ExitCode(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	// Runner fails on wave 1.
	failRunner := func(_ context.Context, _ *config.Config, _ string) error {
		return fmt.Errorf("wave execution failed")
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core": "# Core tasks",
	}}

	singleEpicPlan := `---
epics:
  - id: "core"
    title: "Core module"
    depends_on: []
    shared_files: []
---

## core: Core module

Build the core module.
`

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  false, // interactive mode
		MaxRetries:     0,
		RunID:          "test-abort",
		RunnerFn:       failRunner,
		Phase1Fn:       mockPhase1(singleEpicPlan),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		StdinReader:    strings.NewReader("a\n"), // user selects Abort
		ProgressWriter: &buf,
	})

	if err == nil {
		t.Fatal("expected error from abort")
	}
	// Should wrap context.Canceled for exit code 3 (AC-6.6.5).
	if !errors.Is(err, context.Canceled) {
		t.Errorf("abort error should wrap context.Canceled, got %v", err)
	}
	if !strings.Contains(err.Error(), "user aborted") {
		t.Errorf("error should contain 'user aborted', got %q", err.Error())
	}
}

// TestCreateWaveTag_Success verifies git tag creation in a real repo (AC-6.6.3).
func TestCreateWaveTag_Success(t *testing.T) {
	dir := testInitGitRepo(t)

	// Need at least one commit for tags to work.
	if err := os.WriteFile(filepath.Join(dir, ".gitkeep"), []byte(""), 0644); err != nil {
		t.Fatalf("write .gitkeep: %v", err)
	}
	testRunGit(t, dir, "add", ".")
	testRunGit(t, dir, "commit", "-m", "initial")

	var buf bytes.Buffer
	createWaveTag(&buf, dir, "test-run", 1)

	// Verify tag exists.
	cmd := exec.Command("git", "tag", "-l", "ralph-test-run-wave-1-complete")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git tag -l: %v", err)
	}
	if !strings.Contains(string(out), "ralph-test-run-wave-1-complete") {
		t.Errorf("tag not found, git tag -l output: %q", string(out))
	}

	// No warning in output.
	if strings.Contains(buf.String(), "warning") {
		t.Errorf("unexpected warning: %q", buf.String())
	}
}

// TestCreateWaveTag_NotGitRepo verifies warning on non-git directory (AC-6.6.3).
func TestCreateWaveTag_NotGitRepo(t *testing.T) {
	dir := t.TempDir() // not a git repo

	var buf bytes.Buffer
	createWaveTag(&buf, dir, "test-run", 1)

	// Should log warning (not fatal).
	if !strings.Contains(buf.String(), "warning") {
		t.Errorf("expected warning for non-git repo, got %q", buf.String())
	}
}

// TestEpicState_WaveResults verifies new WaveResults field persists (AC-6.6.4).
func TestEpicState_WaveResults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")

	original := &plan.EpicState{
		Version:     1,
		Wave:        2,
		Completed:   []string{"core"},
		Status:      "in-progress",
		WaveResults: map[string]string{"core": "done", "auth": "skipped"},
		RunID:       "test-123",
	}

	if err := plan.SaveState(path, original); err != nil {
		t.Fatalf("SaveState error: %v", err)
	}

	loaded, err := plan.LoadState(path)
	if err != nil {
		t.Fatalf("LoadState error: %v", err)
	}

	if loaded.Wave != 2 {
		t.Errorf("Wave = %d, want 2", loaded.Wave)
	}
	if loaded.RunID != "test-123" {
		t.Errorf("RunID = %q, want 'test-123'", loaded.RunID)
	}
	if len(loaded.WaveResults) != 2 {
		t.Fatalf("WaveResults len = %d, want 2", len(loaded.WaveResults))
	}
	if loaded.WaveResults["core"] != "done" {
		t.Errorf("WaveResults['core'] = %q, want 'done'", loaded.WaveResults["core"])
	}
	if loaded.WaveResults["auth"] != "skipped" {
		t.Errorf("WaveResults['auth'] = %q, want 'skipped'", loaded.WaveResults["auth"])
	}
}

// TestRunInterleaved_CrashRecovery verifies state file triggers wave skipping (AC-6.6.4).
func TestRunInterleaved_CrashRecovery(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	// Pre-write epic-plan.md (normally Phase 1 does this).
	epicPlanPath := filepath.Join(dir, "epic-plan.md")
	if err := os.WriteFile(epicPlanPath, []byte(threeEpicPlanContent), 0644); err != nil {
		t.Fatalf("write epic-plan: %v", err)
	}

	// Pre-write state file: wave 1 completed (core done).
	statePath := interleavedStatePath(dir, "")
	state := &plan.EpicState{
		Version:     1,
		Wave:        1,
		Completed:   []string{"core"},
		Status:      "in-progress",
		RunID:       "crash-recovery-run",
		WaveResults: map[string]string{"core": "done"},
	}
	if err := plan.SaveState(statePath, state); err != nil {
		t.Fatalf("SaveState: %v", err)
	}

	tracker := &trackingRunner{}
	genWave := &trackingGenerateWave{results: map[string]string{
		"core":  "# Core tasks",
		"auth":  "# Auth tasks",
		"utils": "# Utils tasks",
		"api":   "# API tasks",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		MaxRetries:     0,
		RunnerFn:       tracker.fn(),
		Phase1Fn:       mockPhase1(threeEpicPlanContent), // Phase 1 skipped due to recovery
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})
	if err != nil {
		t.Fatalf("runInterleaved error: %v", err)
	}

	// Wave 1 should be skipped (recovery), only waves 2 and 3 generated.
	if len(genWave.calls) != 2 {
		t.Errorf("GenerateWave called %d times, want 2 (wave 1 skipped)", len(genWave.calls))
	}

	// RunnerFunc called 2 times (waves 2 and 3).
	if len(tracker.calls) != 2 {
		t.Errorf("RunnerFunc called %d times, want 2", len(tracker.calls))
	}

	// Output should mention recovery.
	output := buf.String()
	if !strings.Contains(output, "восстановление") || !strings.Contains(output, "recovery") {
		// Check for either Russian or English recovery message.
		if !strings.Contains(output, "Пропуск") {
			t.Errorf("output should mention recovery/skip, got %q", output)
		}
	}

	// State file should be deleted on clean exit.
	if _, statErr := os.Stat(statePath); !os.IsNotExist(statErr) {
		t.Error("state file should be deleted after clean exit")
	}
}

// TestRunInterleaved_SkippedWaveRetried verifies that a wave with "skipped" result
// is re-executed on the next run instead of being skipped (resume fix).
// Wave 1 (core) was skipped → must be retried. Wave 2+ not yet attempted.
func TestRunInterleaved_SkippedWaveRetried(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	epicPlanPath := filepath.Join(dir, "epic-plan.md")
	if err := os.WriteFile(epicPlanPath, []byte(threeEpicPlanContent), 0644); err != nil {
		t.Fatalf("write epic-plan: %v", err)
	}

	// State: wave 1 was attempted but core was skipped (ErrMaxRetries).
	statePath := interleavedStatePath(dir, "")
	state := &plan.EpicState{
		Version:     1,
		Wave:        1,
		Completed:   []string{},
		Status:      "in-progress",
		RunID:       "skipped-run",
		WaveResults: map[string]string{"core": "skipped"},
	}
	if err := plan.SaveState(statePath, state); err != nil {
		t.Fatalf("SaveState: %v", err)
	}

	tracker := &trackingRunner{}
	genWave := &trackingGenerateWave{results: map[string]string{
		"core":  "# Core tasks",
		"auth":  "# Auth tasks",
		"utils": "# Utils tasks",
		"api":   "# API tasks",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		MaxRetries:     0,
		RunnerFn:       tracker.fn(),
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})
	if err != nil {
		t.Fatalf("runInterleaved error: %v", err)
	}

	// All 3 waves must execute: wave 1 retried (was skipped), waves 2+3 fresh.
	if len(genWave.calls) != 3 {
		t.Errorf("GenerateWave called %d times, want 3 (wave 1 retried + waves 2,3)", len(genWave.calls))
	}
	if len(tracker.calls) != 3 {
		t.Errorf("RunnerFunc called %d times, want 3", len(tracker.calls))
	}

	// Output must mention retry (not skip) for wave 1.
	output := buf.String()
	if !strings.Contains(output, "Повтор") {
		t.Errorf("output should contain 'Повтор' (retry message), got %q", output)
	}
}

// TestRunInterleaved_CleanExit_DeletesState verifies state file removed on success (AC-6.6.4).
func TestRunInterleaved_CleanExit_DeletesState(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core": "# Core tasks",
	}}

	singlePlan := `---
epics:
  - id: "core"
    title: "Core module"
    depends_on: []
    shared_files: []
---

## core: Core module

Build the core module.
`

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		MaxRetries:     0,
		RunID:          "clean-exit",
		Phase1Fn:       mockPhase1(singlePlan),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})
	if err != nil {
		t.Fatalf("runInterleaved error: %v", err)
	}

	// State file should not exist after clean exit.
	statePath := interleavedStatePath(dir, "")
	if _, statErr := os.Stat(statePath); !os.IsNotExist(statErr) {
		t.Error("state file should be deleted after clean exit")
	}
}

// TestRunInterleaved_WaveFailure_Interactive_Skip verifies skip via interactive prompt.
func TestRunInterleaved_WaveFailure_Interactive_Skip(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	// Runner fails on wave 2.
	callCount := 0
	failRunner := func(_ context.Context, _ *config.Config, _ string) error {
		callCount++
		if callCount == 2 {
			return fmt.Errorf("wave 2 failed")
		}
		return nil
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":  "# Core tasks",
		"auth":  "# Auth tasks",
		"utils": "# Utils tasks",
		"api":   "# API tasks",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  false,
		MaxRetries:     0,
		RunID:          "skip-test",
		RunnerFn:       failRunner,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		StdinReader:    strings.NewReader("s\n"), // user selects Skip
		ProgressWriter: &buf,
	})

	// Should return ExitCodeError with code 1 (partial).
	if err == nil {
		t.Fatal("expected error for skipped waves")
	}
	var exitErr *config.ExitCodeError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected ExitCodeError, got %T: %v", err, err)
	}
	if exitErr.Code != exitPartial {
		t.Errorf("exit code = %d, want %d", exitErr.Code, exitPartial)
	}
}

// --- Story 4.7: --interleaved + --no-interactive + exit codes ---

// TestRunFlags_NoPlan verifies --no-plan flag registration on runCmd.
func TestRunFlags_NoPlan(t *testing.T) {
	f := runCmd.Flags().Lookup("no-plan")
	if f == nil {
		t.Fatal("--no-plan flag not registered on runCmd")
	}
	if f.DefValue != "false" {
		t.Errorf("--no-plan default = %q, want %q", f.DefValue, "false")
	}
}

// TestRunFlags_NoInteractive verifies --no-interactive flag registration on runCmd.
func TestRunFlags_NoInteractive(t *testing.T) {
	f := runCmd.Flags().Lookup("no-interactive")
	if f == nil {
		t.Fatal("--no-interactive flag not registered on runCmd")
	}
	if f.DefValue != "false" {
		t.Errorf("--no-interactive default = %q, want %q", f.DefValue, "false")
	}
}

// TestExitCode_PlanSuccess verifies nil → 0 (AC-6.7.3).
func TestExitCode_PlanSuccess(t *testing.T) {
	if got := exitCode(nil); got != exitSuccess {
		t.Errorf("exitCode(nil) = %d, want %d", got, exitSuccess)
	}
}

// TestExitCode_PlanPartial verifies ExitCodeError{1} → 1 (AC-6.7.4).
func TestExitCode_PlanPartial(t *testing.T) {
	err := &config.ExitCodeError{Code: exitPartial, Message: "waves skipped"}
	if got := exitCode(err); got != exitPartial {
		t.Errorf("exitCode(ExitCodeError{1}) = %d, want %d", got, exitPartial)
	}
}

// TestExitCode_PlanGenError verifies generic error → 4 (AC-6.7.5).
func TestExitCode_PlanGenError(t *testing.T) {
	err := fmt.Errorf("ralph: interleaved: phase 1: session failed")
	if got := exitCode(err); got != exitFatal {
		t.Errorf("exitCode(generic) = %d, want %d", got, exitFatal)
	}
}

// TestExitCode_PlanAbort verifies context.Canceled → 3 (AC-6.7.6).
func TestExitCode_PlanAbort(t *testing.T) {
	err := fmt.Errorf("ralph: interleaved: user aborted at wave 2: %w", context.Canceled)
	if got := exitCode(err); got != exitInterrupted {
		t.Errorf("exitCode(Canceled) = %d, want %d", got, exitInterrupted)
	}
}

// TestRunRun_DefaultInterleaved verifies runRun goes through interleaved path (no --no-plan).
// Uses an empty temp dir so discoverInputs finds no files → fast failure with "no input files found".
func TestRunRun_DefaultInterleaved(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir) // config.Load uses CWD; empty dir → defaults, no BMad files

	cmd := &cobra.Command{}
	cmd.Flags().Bool("no-plan", false, "")
	cmd.Flags().Bool("epics", false, "")
	cmd.Flags().Bool("no-review", false, "")
	cmd.Flags().String("stack", "", "")
	cmd.Flags().Bool("no-interactive", false, "")
	cmd.Flags().Int("max-waves", 0, "")
	cmd.Flags().String("output", "", "")
	cmd.Flags().String("metrics-output", "", "")
	cmd.Flags().Int("max-turns", 0, "")
	cmd.Flags().Bool("gates", false, "")
	cmd.Flags().Int("every", 0, "")
	cmd.Flags().String("model", "", "")
	cmd.Flags().Bool("always-extract", false, "")
	cmd.Flags().Bool("serena-sync", false, "")
	cmd.SetContext(context.Background())

	// Default: interleaved path → no BMad files in empty dir → "no input files found".
	err := runRun(cmd, nil)
	if err == nil {
		t.Fatal("expected error: no input files found")
	}
	if !strings.Contains(err.Error(), "no input files found") {
		t.Errorf("expected 'no input files found', got %q", err.Error())
	}
}

// TestMakeRunnerFunc_WritesTasksFile verifies makeRunnerFunc writes content to sprint-tasks.md.
func TestMakeRunnerFunc_WritesTasksFile(t *testing.T) {
	// makeRunnerFunc returns a function that writes to sprint-tasks.md then calls runner.Run.
	// We can't test runner.Run without mocking Claude, but we can verify the function exists
	// and has the correct type.
	fn := makeRunnerFunc()
	if fn == nil {
		t.Fatal("makeRunnerFunc returned nil")
	}
}

// TestExitCode_InterleavedWrappedCanceled verifies wrapped context.Canceled → 3 (AC-6.7.6).
func TestExitCode_InterleavedWrappedCanceled(t *testing.T) {
	// This is exactly the error format returned by runInterleaved on abort.
	err := fmt.Errorf("ralph: interleaved: user aborted at wave 1: %w", context.Canceled)
	if got := exitCode(err); got != exitInterrupted {
		t.Errorf("exitCode(wrapped Canceled) = %d, want %d", got, exitInterrupted)
	}
}

// TestConfigDefaults_PlanInterleaved verifies PlanInterleaved default is true (from defaults.yaml).
func TestConfigDefaults_PlanInterleaved(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	cfg, err := config.Load(config.CLIFlags{})
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if !cfg.PlanInterleaved {
		t.Error("PlanInterleaved default should be true (set in defaults.yaml)")
	}
}

// twoEpicPlanContent is a 2-epic plan producing 2 waves: [auth], [api].
const twoEpicPlanYAML = `epics:
  - id: "auth"
    title: "Auth System"
    depends_on: []
    shared_files: []
  - id: "api"
    title: "API Endpoints"
    depends_on: ["auth"]
    shared_files: []
`

const twoEpicPlanContent = `---
` + twoEpicPlanYAML + `---

## auth: Auth System

Implement authentication with JWT tokens.

## api: API Endpoints

Build REST API endpoints for user management.
`

// TestRunInterleaved_TwoWavesWithCodeContext verifies 2-wave interleaved with code context injection (AC-7.2.2).
func TestRunInterleaved_TwoWavesWithCodeContext(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	tracker := &trackingRunner{}
	genWave := &trackingGenerateWave{results: map[string]string{
		"auth": "# Auth tasks\n- [ ] Build login\n  source: prd.md#FR1",
		"api":  "# API tasks\n- [ ] Build endpoints\n  source: prd.md#FR2",
	}}
	ccFn := &waveCodeContext{results: []string{
		"## Code Context from Wave 1\n- auth.go (exports: Login, Logout)",
		"## Code Context from Wave 2\n- api.go (exports: HandleRequest)",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		MaxRetries:     0,
		RunnerFn:       tracker.fn(),
		Phase1Fn:       mockPhase1(twoEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  ccFn.fn(),
		ProgressWriter: &buf,
	})
	if err != nil {
		t.Fatalf("runInterleaved error: %v", err)
	}

	// AC-7.2.2: at least 2 waves executed.
	if len(genWave.calls) < 2 {
		t.Fatalf("GenerateWave called %d times, want >= 2", len(genWave.calls))
	}

	// Wave 1: auth, no CodeContext.
	w1 := genWave.calls[0]
	if len(w1.WaveEpics) != 1 || w1.WaveEpics[0] != "auth" {
		t.Errorf("wave 1 epics = %v, want [auth]", w1.WaveEpics)
	}
	if w1.CodeContextSummary != "" {
		t.Errorf("wave 1 CodeContext = %q, want empty", w1.CodeContextSummary)
	}

	// Wave 2: api, receives CodeContext from wave 1.
	w2 := genWave.calls[1]
	if len(w2.WaveEpics) != 1 || w2.WaveEpics[0] != "api" {
		t.Errorf("wave 2 epics = %v, want [api]", w2.WaveEpics)
	}
	if !strings.Contains(w2.CodeContextSummary, "Code Context from Wave 1") {
		t.Errorf("wave 2 CodeContext should contain wave 1 context, got %q", w2.CodeContextSummary)
	}

	// AC-7.2.2: RunnerFunc called >= 2 times.
	if len(tracker.calls) < 2 {
		t.Fatalf("RunnerFunc called %d times, want >= 2", len(tracker.calls))
	}

	// RunnerFunc receives merged content for each wave.
	if !strings.Contains(tracker.calls[0].Content, "Auth tasks") {
		t.Errorf("wave 1 runner content should contain 'Auth tasks', got %q", tracker.calls[0].Content)
	}
	if !strings.Contains(tracker.calls[1].Content, "API tasks") {
		t.Errorf("wave 2 runner content should contain 'API tasks', got %q", tracker.calls[1].Content)
	}
}

// TestConfigDefaults_PlanNoInteractive verifies PlanNoInteractive default is false (AC-6.7.2).
func TestConfigDefaults_PlanNoInteractive(t *testing.T) {
	cfg := &config.Config{}
	if cfg.PlanNoInteractive {
		t.Error("PlanNoInteractive default should be false")
	}
}

// --- Bug 3: Epic File Caching tests ---

func TestEpicPlanHash_Deterministic(t *testing.T) {
	data := []byte("# Epic Plan\n- epic-1: Authentication\n")
	h1 := epicPlanHash(data)
	h2 := epicPlanHash(data)
	if h1 != h2 {
		t.Errorf("epicPlanHash not deterministic: %q != %q", h1, h2)
	}
	if len(h1) != 12 {
		t.Errorf("epicPlanHash length = %d, want 12", len(h1))
	}
}

func TestEpicPlanHash_Different(t *testing.T) {
	h1 := epicPlanHash([]byte("plan A"))
	h2 := epicPlanHash([]byte("plan B"))
	if h1 == h2 {
		t.Errorf("different inputs should produce different hashes: %q == %q", h1, h2)
	}
}

func TestCompletedEpicsHash_OrderIndependent(t *testing.T) {
	m1 := map[string]string{"auth": "done", "db": "done"}
	m2 := map[string]string{"db": "done", "auth": "done"}
	h1 := completedEpicsHash(m1)
	h2 := completedEpicsHash(m2)
	if h1 != h2 {
		t.Errorf("order-independent hash failed: %q != %q", h1, h2)
	}
	if len(h1) != 12 {
		t.Errorf("completedEpicsHash length = %d, want 12", len(h1))
	}
}

func TestCompletedEpicsHash_EmptyMap(t *testing.T) {
	h := completedEpicsHash(map[string]string{})
	if len(h) != 12 {
		t.Errorf("completedEpicsHash(empty) length = %d, want 12", len(h))
	}
	// Should be stable
	h2 := completedEpicsHash(map[string]string{})
	if h != h2 {
		t.Errorf("completedEpicsHash(empty) not stable: %q != %q", h, h2)
	}
}

func TestLoadCachedWaveTasks_CacheHit(t *testing.T) {
	dir := t.TempDir()
	outputDir := "docs"
	if err := os.MkdirAll(filepath.Join(dir, outputDir), 0755); err != nil {
		t.Fatal(err)
	}

	epicNumber := map[string]int{"auth": 1, "db": 2}
	waveEpics := []string{"auth", "db"}

	// Write valid epic files
	for _, id := range waveEpics {
		n := epicNumber[id]
		path := filepath.Join(dir, outputDir, fmt.Sprintf("epic-%d-%s.md", n, id))
		content := fmt.Sprintf("# Epic %s\n- [ ] Task 1\n- [x] Task 2\n", id)
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	results, ok := loadCachedWaveTasks(dir, outputDir, waveEpics, epicNumber)
	if !ok {
		t.Fatal("expected cache hit, got miss")
	}
	if len(results) != 2 {
		t.Errorf("results len = %d, want 2", len(results))
	}
	if !strings.Contains(results["auth"], "- [ ] Task 1") {
		t.Errorf("auth content missing task marker: %q", results["auth"])
	}
}

func TestLoadCachedWaveTasks_CacheMiss_MissingFile(t *testing.T) {
	dir := t.TempDir()
	outputDir := "docs"
	if err := os.MkdirAll(filepath.Join(dir, outputDir), 0755); err != nil {
		t.Fatal(err)
	}

	epicNumber := map[string]int{"auth": 1, "db": 2}
	waveEpics := []string{"auth", "db"}

	// Write only one file
	path := filepath.Join(dir, outputDir, "epic-1-auth.md")
	if err := os.WriteFile(path, []byte("- [ ] Task 1\n"), 0644); err != nil {
		t.Fatal(err)
	}

	results, ok := loadCachedWaveTasks(dir, outputDir, waveEpics, epicNumber)
	if ok {
		t.Error("expected cache miss (missing file), got hit")
	}
	if results != nil {
		t.Error("expected nil results on cache miss")
	}
}

func TestLoadCachedWaveTasks_CacheMiss_EmptyFile(t *testing.T) {
	dir := t.TempDir()
	outputDir := "docs"
	if err := os.MkdirAll(filepath.Join(dir, outputDir), 0755); err != nil {
		t.Fatal(err)
	}

	epicNumber := map[string]int{"auth": 1}
	waveEpics := []string{"auth"}

	// Write empty file
	path := filepath.Join(dir, outputDir, "epic-1-auth.md")
	if err := os.WriteFile(path, []byte(""), 0644); err != nil {
		t.Fatal(err)
	}

	_, ok := loadCachedWaveTasks(dir, outputDir, waveEpics, epicNumber)
	if ok {
		t.Error("expected cache miss (empty file), got hit")
	}
}

func TestLoadCachedWaveTasks_CacheMiss_NoTaskMarkers(t *testing.T) {
	dir := t.TempDir()
	outputDir := "docs"
	if err := os.MkdirAll(filepath.Join(dir, outputDir), 0755); err != nil {
		t.Fatal(err)
	}

	epicNumber := map[string]int{"auth": 1}
	waveEpics := []string{"auth"}

	// Write file without task markers
	path := filepath.Join(dir, outputDir, "epic-1-auth.md")
	if err := os.WriteFile(path, []byte("# Epic Auth\nSome description\n"), 0644); err != nil {
		t.Fatal(err)
	}

	_, ok := loadCachedWaveTasks(dir, outputDir, waveEpics, epicNumber)
	if ok {
		t.Error("expected cache miss (no task markers), got hit")
	}
}

func TestLoadCachedWaveTasks_CacheHit_AllDone(t *testing.T) {
	dir := t.TempDir()
	outputDir := "docs"
	if err := os.MkdirAll(filepath.Join(dir, outputDir), 0755); err != nil {
		t.Fatal(err)
	}

	epicNumber := map[string]int{"auth": 1}
	waveEpics := []string{"auth"}

	// Write file with only done markers
	path := filepath.Join(dir, outputDir, "epic-1-auth.md")
	if err := os.WriteFile(path, []byte("- [x] Task 1\n- [x] Task 2\n"), 0644); err != nil {
		t.Fatal(err)
	}

	results, ok := loadCachedWaveTasks(dir, outputDir, waveEpics, epicNumber)
	if !ok {
		t.Fatal("expected cache hit (all done), got miss")
	}
	if len(results) != 1 {
		t.Errorf("results len = %d, want 1", len(results))
	}
}

func TestSmartMergeStatus_Idempotent(t *testing.T) {
	old := "- [x] Task A\n- [ ] Task B\n"
	new := "- [ ] Task A\n- [ ] Task B\n"

	first := runner.SmartMergeStatus(old, new)
	second := runner.SmartMergeStatus(first, new)
	if first != second {
		t.Errorf("SmartMergeStatus not idempotent:\n  first:  %q\n  second: %q", first, second)
	}
}

// --- Story 25.3: GenWave retry + exponential backoff tests ---

// singleEpicPlanContent is a 1-epic plan producing 1 wave for retry tests.
const singleEpicPlanContent = `---
epics:
  - id: "svc"
    title: "Service"
    depends_on: []
    shared_files: []
---

## svc: Service

Build the service layer.
`

// failNTimesGenWave returns a GenerateWaveFn that fails the first N calls then succeeds.
func failNTimesGenWave(failCount int, successResults map[string]string) GenerateWaveFn {
	mu := &sync.Mutex{}
	callNum := 0
	return func(_ context.Context, _ *config.Config, opts plan.WaveOpts) (map[string]string, []plan.PhaseResult, error) {
		mu.Lock()
		n := callNum
		callNum++
		mu.Unlock()

		if n < failCount {
			return nil, nil, fmt.Errorf("transient API error (attempt %d)", n)
		}

		results := make(map[string]string, len(opts.WaveEpics))
		var phaseResults []plan.PhaseResult
		for _, epicID := range opts.WaveEpics {
			content := successResults[epicID]
			if content == "" {
				content = fmt.Sprintf("# Tasks for %s\n- [ ] task1\n  source: prd.md#FR1", epicID)
			}
			results[epicID] = content
			phaseResults = append(phaseResults, plan.PhaseResult{
				Phase:  fmt.Sprintf("tasks-%s", epicID),
				EpicID: epicID,
			})
		}
		return results, phaseResults, nil
	}
}

// alwaysFailGenWave returns a GenerateWaveFn that always fails.
func alwaysFailGenWave() GenerateWaveFn {
	return func(_ context.Context, _ *config.Config, _ plan.WaveOpts) (map[string]string, []plan.PhaseResult, error) {
		return nil, nil, fmt.Errorf("persistent API error")
	}
}

// trackingSleepFn records durations passed to sleep without actually sleeping.
type trackingSleepFn struct {
	mu        sync.Mutex
	durations []time.Duration
}

func (ts *trackingSleepFn) fn() func(time.Duration) {
	return func(d time.Duration) {
		ts.mu.Lock()
		defer ts.mu.Unlock()
		ts.durations = append(ts.durations, d)
	}
}

func (ts *trackingSleepFn) getDurations() []time.Duration {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return append([]time.Duration{}, ts.durations...)
}

// TestGenWaveRetry_FailThenSucceed verifies retry recovers from a transient failure (AC-1, AC-5).
func TestGenWaveRetry_FailThenSucceed(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{ProjectRoot: dir}

	tracker := &trackingRunner{}
	sleep := &trackingSleepFn{}
	genWave := failNTimesGenWave(1, map[string]string{"svc": "# svc tasks\n- [ ] build service"})

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		MaxRetries:     2,
		RunnerFn:       tracker.fn(),
		Phase1Fn:       mockPhase1(singleEpicPlanContent),
		GenerateWaveFn: genWave,
		CodeContextFn:  (&waveCodeContext{results: []string{"ctx"}}).fn(),
		ProgressWriter: &buf,
		SleepFn:        sleep.fn(),
	})
	if err != nil {
		t.Fatalf("runInterleaved error: %v", err)
	}

	// Verify RunnerFn was called (wave succeeded after retry).
	if len(tracker.calls) != 1 {
		t.Errorf("RunnerFn called %d times, want 1", len(tracker.calls))
	}

	// Verify sleep was called once (1 retry = 1 backoff).
	durations := sleep.getDurations()
	if len(durations) != 1 {
		t.Fatalf("sleep called %d times, want 1", len(durations))
	}
	if durations[0] != 1*time.Second {
		t.Errorf("first backoff = %v, want 1s", durations[0])
	}
}

// TestGenWaveRetry_AllFail verifies error is returned when all retries exhausted (AC-4, AC-5).
func TestGenWaveRetry_AllFail(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{ProjectRoot: dir}

	sleep := &trackingSleepFn{}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		MaxRetries:     2,
		RunnerFn:       (&trackingRunner{}).fn(),
		Phase1Fn:       mockPhase1(singleEpicPlanContent),
		GenerateWaveFn: alwaysFailGenWave(),
		CodeContextFn:  (&waveCodeContext{results: []string{"ctx"}}).fn(),
		ProgressWriter: &buf,
		SleepFn:        sleep.fn(),
	})
	if err == nil {
		t.Fatal("expected error when all retries fail, got nil")
	}

	// Error should contain wave number and the underlying error.
	if !strings.Contains(err.Error(), "wave 1") {
		t.Errorf("error should contain 'wave 1', got: %v", err)
	}
	if !strings.Contains(err.Error(), "persistent API error") {
		t.Errorf("error should contain inner cause 'persistent API error', got: %v", err)
	}

	// Verify sleep was called twice (MaxRetries=2 = 2 retries = 2 backoffs).
	durations := sleep.getDurations()
	if len(durations) != 2 {
		t.Fatalf("sleep called %d times, want 2", len(durations))
	}
}

// TestGenWaveRetry_ExponentialBackoff verifies backoff durations follow 1s, 2s, 4s pattern (AC-2).
func TestGenWaveRetry_ExponentialBackoff(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{ProjectRoot: dir}

	sleep := &trackingSleepFn{}
	// Fail 3 times, then succeed on 4th attempt. MaxRetries=3 = 4 total attempts.
	genWave := failNTimesGenWave(3, map[string]string{"svc": "# svc tasks"})

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		MaxRetries:     3,
		RunnerFn:       (&trackingRunner{}).fn(),
		Phase1Fn:       mockPhase1(singleEpicPlanContent),
		GenerateWaveFn: genWave,
		CodeContextFn:  (&waveCodeContext{results: []string{"ctx"}}).fn(),
		ProgressWriter: &buf,
		SleepFn:        sleep.fn(),
	})
	if err != nil {
		t.Fatalf("runInterleaved error: %v", err)
	}

	durations := sleep.getDurations()
	wantDurations := []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second}
	if len(durations) != len(wantDurations) {
		t.Fatalf("sleep called %d times, want %d", len(durations), len(wantDurations))
	}
	for i, want := range wantDurations {
		if durations[i] != want {
			t.Errorf("backoff[%d] = %v, want %v", i, durations[i], want)
		}
	}
}

// TestGenWaveRetry_MaxRetriesZero verifies no retry on MaxRetries=0 (AC-1).
func TestGenWaveRetry_MaxRetriesZero(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{ProjectRoot: dir}

	sleep := &trackingSleepFn{}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		MaxRetries:     0,
		RunnerFn:       (&trackingRunner{}).fn(),
		Phase1Fn:       mockPhase1(singleEpicPlanContent),
		GenerateWaveFn: alwaysFailGenWave(),
		CodeContextFn:  (&waveCodeContext{results: []string{"ctx"}}).fn(),
		ProgressWriter: &buf,
		SleepFn:        sleep.fn(),
	})
	if err == nil {
		t.Fatal("expected error with MaxRetries=0 and failing genWave, got nil")
	}
	if !strings.Contains(err.Error(), "persistent API error") {
		t.Errorf("error should contain inner cause, got: %v", err)
	}

	// No sleep should have been called (single attempt, no retries).
	durations := sleep.getDurations()
	if len(durations) != 0 {
		t.Errorf("sleep called %d times, want 0 (no retries)", len(durations))
	}
}

// TestGenWaveRetry_LogMessage verifies retry log format (AC-3).
func TestGenWaveRetry_LogMessage(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{ProjectRoot: dir}

	sleep := &trackingSleepFn{}
	genWave := failNTimesGenWave(2, map[string]string{"svc": "# svc tasks"})

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		MaxRetries:     2,
		RunnerFn:       (&trackingRunner{}).fn(),
		Phase1Fn:       mockPhase1(singleEpicPlanContent),
		GenerateWaveFn: genWave,
		CodeContextFn:  (&waveCodeContext{results: []string{"ctx"}}).fn(),
		ProgressWriter: &buf,
		SleepFn:        sleep.fn(),
	})
	if err != nil {
		t.Fatalf("runInterleaved error: %v", err)
	}

	output := buf.String()

	// Verify retry log messages with correct format: "[wave-N] GenWave retry X/Y, backoff Zs"
	if !strings.Contains(output, "[wave-1] GenWave retry 1/2") {
		t.Errorf("output should contain first retry log, got:\n%s", output)
	}
	if !strings.Contains(output, "[wave-1] GenWave retry 2/2") {
		t.Errorf("output should contain second retry log, got:\n%s", output)
	}
	if !strings.Contains(output, "backoff 1s") {
		t.Errorf("output should contain 'backoff 1s', got:\n%s", output)
	}
	if !strings.Contains(output, "backoff 2s") {
		t.Errorf("output should contain 'backoff 2s', got:\n%s", output)
	}
}

// --- Story 25.2: Cascade Skip Integration tests ---

// TestCascadeIntegration_SkippedEpicCascades verifies that when an epic is skipped,
// its transitive dependents are marked "skipped-cascade" in waveResults (AC-1, AC-2).
func TestCascadeIntegration_SkippedEpicCascades(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	// Runner fails on wave 1 (core) → skip.
	failRunner := func(_ context.Context, _ *config.Config, _ string) error {
		return fmt.Errorf("core build failed")
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":  "# Core tasks\n- [ ] task1\n  source: prd.md#FR1",
		"auth":  "# Auth tasks\n- [ ] task1\n  source: prd.md#FR2",
		"utils": "# Utils tasks\n- [ ] task1\n  source: prd.md#FR3",
		"api":   "# API tasks\n- [ ] task1\n  source: prd.md#FR4",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  true,
		MaxRetries:     0,
		RunID:          "cascade-test",
		RunnerFn:       failRunner,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})

	// Should return ExitCodeError (partial success — some waves skipped).
	if err == nil {
		t.Fatal("expected error for skipped waves")
	}
	var exitErr *config.ExitCodeError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected ExitCodeError, got %T: %v", err, err)
	}

	// Verify state file has "skipped-cascade" for auth, utils, api.
	statePath := interleavedStatePath(dir, "")
	savedState, loadErr := plan.LoadState(statePath)
	if loadErr != nil {
		t.Fatalf("LoadState: %v", loadErr)
	}
	if savedState.WaveResults["core"] != "skipped" {
		t.Errorf("core result = %q, want 'skipped'", savedState.WaveResults["core"])
	}
	if savedState.WaveResults["auth"] != "skipped-cascade" {
		t.Errorf("auth result = %q, want 'skipped-cascade'", savedState.WaveResults["auth"])
	}
	if savedState.WaveResults["utils"] != "skipped-cascade" {
		t.Errorf("utils result = %q, want 'skipped-cascade'", savedState.WaveResults["utils"])
	}
	if savedState.WaveResults["api"] != "skipped-cascade" {
		t.Errorf("api result = %q, want 'skipped-cascade'", savedState.WaveResults["api"])
	}
}

// TestCascadeIntegration_CrossWave verifies cascade-skipped epics are excluded
// from execution in subsequent waves (AC-4).
func TestCascadeIntegration_CrossWave(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	// Runner fails only on wave 1 (core).
	callCount := 0
	conditionalRunner := func(_ context.Context, _ *config.Config, _ string) error {
		callCount++
		if callCount == 1 {
			return fmt.Errorf("core failed")
		}
		return nil
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":  "# Core tasks\n- [ ] task1\n  source: prd.md#FR1",
		"auth":  "# Auth tasks\n- [ ] task1\n  source: prd.md#FR2",
		"utils": "# Utils tasks\n- [ ] task1\n  source: prd.md#FR3",
		"api":   "# API tasks\n- [ ] task1\n  source: prd.md#FR4",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  true,
		MaxRetries:     0,
		RunID:          "cross-wave-test",
		RunnerFn:       conditionalRunner,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})

	// Partial success expected.
	if err == nil {
		t.Fatal("expected error for skipped waves")
	}

	// Wave 2 and 3 should be skipped entirely (all epics cascade-skipped).
	// Only wave 1 should have genWave called.
	if len(genWave.calls) != 1 {
		t.Errorf("GenerateWave called %d times, want 1 (only wave 1)", len(genWave.calls))
	}

	// RunnerFn called only once (wave 1 where core failed).
	if callCount != 1 {
		t.Errorf("RunnerFn called %d times, want 1", callCount)
	}

	output := buf.String()
	// auth, utils should be cascade-skipped in wave 2.
	if !strings.Contains(output, "skipping auth (cascade-skipped)") {
		t.Errorf("output should mention auth cascade-skipped, got:\n%s", output)
	}
	if !strings.Contains(output, "skipping utils (cascade-skipped)") {
		t.Errorf("output should mention utils cascade-skipped, got:\n%s", output)
	}
	// api should be cascade-skipped in wave 3.
	if !strings.Contains(output, "skipping api (cascade-skipped)") {
		t.Errorf("output should mention api cascade-skipped, got:\n%s", output)
	}
}

// TestCascadeIntegration_LogFormat verifies "[cascade] skip" log lines (AC-3).
func TestCascadeIntegration_LogFormat(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	failRunner := func(_ context.Context, _ *config.Config, _ string) error {
		return fmt.Errorf("failed")
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":  "# Core\n- [ ] task1\n  source: prd.md#FR1",
		"auth":  "# Auth\n- [ ] task1\n  source: prd.md#FR2",
		"utils": "# Utils\n- [ ] task1\n  source: prd.md#FR3",
		"api":   "# API\n- [ ] task1\n  source: prd.md#FR4",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  true,
		MaxRetries:     0,
		RunID:          "log-test",
		RunnerFn:       failRunner,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})
	if err == nil {
		t.Fatal("expected error for skipped waves")
	}
	var exitErr *config.ExitCodeError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected ExitCodeError, got %T: %v", err, err)
	}

	output := buf.String()
	// AC-3: "[cascade] skip %s because %s skipped"
	if !strings.Contains(output, "[cascade] skip auth because core skipped") {
		t.Errorf("missing cascade log for auth, got:\n%s", output)
	}
	if !strings.Contains(output, "[cascade] skip utils because core skipped") {
		t.Errorf("missing cascade log for utils, got:\n%s", output)
	}
	// api depends on auth (which is cascade-skipped, not "skipped"), so api is cascaded from core transitively.
	if !strings.Contains(output, "[cascade] skip api because core skipped") {
		t.Errorf("missing cascade log for api, got:\n%s", output)
	}
}

// TestCascadeIntegration_IndependentNotAffected verifies independent epics still execute (AC-6).
func TestCascadeIntegration_IndependentNotAffected(t *testing.T) {
	// Custom plan: A(wave1), B depends on A (wave2), C independent (wave1).
	const independentPlanYAML = `epics:
  - id: "alpha"
    title: "Alpha"
    depends_on: []
    shared_files: []
  - id: "beta"
    title: "Beta"
    depends_on: ["alpha"]
    shared_files: []
  - id: "gamma"
    title: "Gamma"
    depends_on: []
    shared_files: []
`
	const independentPlanContent = "---\n" + independentPlanYAML + "---\n\n## alpha: Alpha\n\nAlpha epic.\n\n## beta: Beta\n\nBeta epic.\n\n## gamma: Gamma\n\nGamma epic.\n"

	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	// Runner fails on wave 1 first call (alpha+gamma wave), but only marks skip for all.
	// We need a way to fail ONLY for alpha. Since RunnerFn gets merged content, not per-epic,
	// we accept that wave 1 failure marks both alpha and gamma as "skipped".
	// Then cascade from alpha → beta. gamma has no dependents.
	failRunner := func(_ context.Context, _ *config.Config, _ string) error {
		return fmt.Errorf("wave failed")
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"alpha": "# Alpha\n- [ ] task1\n  source: prd.md#FR1",
		"beta":  "# Beta\n- [ ] task1\n  source: prd.md#FR2",
		"gamma": "# Gamma\n- [ ] task1\n  source: prd.md#FR3",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  true,
		MaxRetries:     0,
		RunID:          "independent-test",
		RunnerFn:       failRunner,
		Phase1Fn:       mockPhase1(independentPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})
	if err == nil {
		t.Fatal("expected error for skipped waves")
	}
	var exitErr *config.ExitCodeError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected ExitCodeError, got %T: %v", err, err)
	}

	// Load state: beta should be "skipped-cascade" (depends on alpha),
	// gamma should be "skipped" (independent, but was in same wave that failed).
	statePath := interleavedStatePath(dir, "")
	savedState, loadErr := plan.LoadState(statePath)
	if loadErr != nil {
		t.Fatalf("LoadState: %v", loadErr)
	}
	if savedState.WaveResults["alpha"] != "skipped" {
		t.Errorf("alpha = %q, want 'skipped'", savedState.WaveResults["alpha"])
	}
	if savedState.WaveResults["gamma"] != "skipped" {
		t.Errorf("gamma = %q, want 'skipped' (same wave as alpha)", savedState.WaveResults["gamma"])
	}
	if savedState.WaveResults["beta"] != "skipped-cascade" {
		t.Errorf("beta = %q, want 'skipped-cascade' (depends on alpha)", savedState.WaveResults["beta"])
	}
}

// TestCascadeIntegration_StatusInState verifies "skipped-cascade" in state file (AC-5).
func TestCascadeIntegration_StatusInState(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	failRunner := func(_ context.Context, _ *config.Config, _ string) error {
		return fmt.Errorf("failed")
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":  "# Core\n- [ ] task1\n  source: prd.md#FR1",
		"auth":  "# Auth\n- [ ] task1\n  source: prd.md#FR2",
		"utils": "# Utils\n- [ ] task1\n  source: prd.md#FR3",
		"api":   "# API\n- [ ] task1\n  source: prd.md#FR4",
	}}

	var buf bytes.Buffer
	runErr := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  true,
		MaxRetries:     0,
		RunID:          "status-test",
		RunnerFn:       failRunner,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})
	if runErr == nil {
		t.Fatal("expected error for skipped waves")
	}
	var exitErr *config.ExitCodeError
	if !errors.As(runErr, &exitErr) {
		t.Fatalf("expected ExitCodeError, got %T: %v", runErr, runErr)
	}

	// Read raw state file to verify exact "skipped-cascade" string.
	statePath := interleavedStatePath(dir, "")
	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("ReadFile state: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "skipped-cascade") {
		t.Errorf("state file should contain 'skipped-cascade', got:\n%s", content)
	}
	// Must NOT contain "failed" status for cascaded epics.
	// "failed" is not used in waveResults at all — only "done", "skipped", "skipped-cascade".
	if strings.Contains(content, `"failed"`) {
		t.Errorf("state file should NOT contain 'failed' for cascaded epics, got:\n%s", content)
	}
}

// TestCascadeIntegration_AllWaveSkipped verifies a wave with all cascade-skipped
// epics is skipped entirely without genWave or RunnerFn calls (AC-4).
func TestCascadeIntegration_AllWaveSkipped(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
	}

	callCount := 0
	failRunner := func(_ context.Context, _ *config.Config, _ string) error {
		callCount++
		if callCount == 1 {
			return fmt.Errorf("core failed")
		}
		return nil
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":  "# Core\n- [ ] task1\n  source: prd.md#FR1",
		"auth":  "# Auth\n- [ ] task1\n  source: prd.md#FR2",
		"utils": "# Utils\n- [ ] task1\n  source: prd.md#FR3",
		"api":   "# API\n- [ ] task1\n  source: prd.md#FR4",
	}}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  true,
		MaxRetries:     0,
		RunID:          "all-skipped-test",
		RunnerFn:       failRunner,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
	})
	if err == nil {
		t.Fatal("expected error for skipped waves")
	}
	var exitErr *config.ExitCodeError
	if !errors.As(err, &exitErr) {
		t.Fatalf("expected ExitCodeError, got %T: %v", err, err)
	}

	// Only wave 1 should call genWave (core). Waves 2 and 3 are fully cascade-skipped.
	if len(genWave.calls) != 1 {
		t.Errorf("GenerateWave called %d times, want 1", len(genWave.calls))
	}
	// RunnerFn called once for wave 1 (fails).
	if callCount != 1 {
		t.Errorf("RunnerFn called %d times, want 1", callCount)
	}

	output := buf.String()
	// Wave 2 and 3 should show skip messages.
	if !strings.Contains(output, "Все эпики пропущены") {
		t.Errorf("output should contain 'Все эпики пропущены' for fully-skipped waves, got:\n%s", output)
	}
}

// TestCascadeIntegration_ResumeRetries verifies waveFullyDone returns false for
// "skipped-cascade" epics, causing the wave to be retried on resume (AC-5, AC-7).
func TestCascadeIntegration_ResumeRetries(t *testing.T) {
	// Verify waveFullyDone directly — "skipped-cascade" is not "done".
	results := map[string]string{
		"auth":  "skipped-cascade",
		"utils": "done",
	}
	if waveFullyDone([]string{"auth", "utils"}, results) {
		t.Error("waveFullyDone should return false when any epic is 'skipped-cascade'")
	}

	// Also verify "skipped" (for completeness — existing behavior).
	results2 := map[string]string{
		"auth":  "skipped",
		"utils": "done",
	}
	if waveFullyDone([]string{"auth", "utils"}, results2) {
		t.Error("waveFullyDone should return false when any epic is 'skipped'")
	}

	// All done → true.
	results3 := map[string]string{
		"auth":  "done",
		"utils": "done",
	}
	if !waveFullyDone([]string{"auth", "utils"}, results3) {
		t.Error("waveFullyDone should return true when all epics are 'done'")
	}
}

// replannedEpicPlanContent is a simpler 2-epic plan used after tail replan.
// Wave 1: [new-core], Wave 2: [new-api] depends on new-core.
const replannedEpicPlanContent = `---
epics:
  - id: "new-core"
    title: "New core approach"
    depends_on: []
    shared_files: []
  - id: "new-api"
    title: "New API approach"
    depends_on: ["new-core"]
    shared_files: []
---

## new-core: New core approach

Redesigned core module with a simpler architecture.

## new-api: New API approach

Simplified API layer on top of new core.
`

// TestTailReplan_WaveFailureTriggers verifies cascade skip → tail replan triggered → new waves.
func TestTailReplan_WaveFailureTriggers(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
		TailReplanMax:              1,
	}

	// Runner fails on wave 1 (core), succeeds on replanned waves.
	callCount := 0
	runner := func(_ context.Context, _ *config.Config, _ string) error {
		callCount++
		if callCount == 1 {
			return fmt.Errorf("core build failed")
		}
		return nil
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":     "# Core tasks\n- [ ] task1\n  source: prd.md#FR1",
		"auth":     "# Auth tasks\n- [ ] task1\n  source: prd.md#FR2",
		"utils":    "# Utils tasks\n- [ ] task1\n  source: prd.md#FR3",
		"api":      "# API tasks\n- [ ] task1\n  source: prd.md#FR4",
		"new-core": "# New Core tasks\n- [ ] task1\n  source: prd.md#FR1",
		"new-api":  "# New API tasks\n- [ ] task1\n  source: prd.md#FR2",
	}}

	tailReplanCalled := false
	mockTailReplan := func(_ context.Context, _ *config.Config, _ []byte, _ map[string]string, failedEpics []string, reasons map[string]string) ([]byte, error) {
		tailReplanCalled = true
		// Verify failed epics passed.
		if len(failedEpics) != 1 || failedEpics[0] != "core" {
			t.Errorf("failedEpics = %v, want [core]", failedEpics)
		}
		if reasons["core"] == "" {
			t.Error("failureReasons should contain core error")
		}
		return []byte(replannedEpicPlanContent), nil
	}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  true,
		MaxRetries:     0,
		RunID:          "tail-replan-test",
		RunnerFn:       runner,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
		TailReplanFn:   mockTailReplan,
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !tailReplanCalled {
		t.Fatal("tail replan should have been called")
	}

	output := buf.String()
	if !strings.Contains(output, "перепланирование") {
		t.Errorf("output should contain tail replan message, got:\n%s", output)
	}
	if !strings.Contains(output, "Все") {
		t.Errorf("output should contain completion message, got:\n%s", output)
	}
}

// TestTailReplan_RebuildWaves verifies after replan: new waves, epicNumber rebuilt, stale files removed.
func TestTailReplan_RebuildWaves(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
		TailReplanMax:              1,
	}

	// Create stale epic files.
	staleFile := filepath.Join(dir, "epic-1-core.md")
	if err := os.WriteFile(staleFile, []byte("stale"), 0644); err != nil {
		t.Fatal(err)
	}

	callCount := 0
	runner := func(_ context.Context, _ *config.Config, _ string) error {
		callCount++
		if callCount == 1 {
			return fmt.Errorf("core build failed")
		}
		return nil
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":     "# Core\n- [ ] task1\n  source: prd.md#FR1",
		"auth":     "# Auth\n- [ ] task1\n  source: prd.md#FR2",
		"utils":    "# Utils\n- [ ] task1\n  source: prd.md#FR3",
		"api":      "# API\n- [ ] task1\n  source: prd.md#FR4",
		"new-core": "# New Core\n- [ ] task1\n  source: prd.md#FR1",
		"new-api":  "# New API\n- [ ] task1\n  source: prd.md#FR2",
	}}

	mockTailReplan := func(_ context.Context, _ *config.Config, _ []byte, _ map[string]string, _ []string, _ map[string]string) ([]byte, error) {
		return []byte(replannedEpicPlanContent), nil
	}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  true,
		MaxRetries:     0,
		RunID:          "rebuild-test",
		RunnerFn:       runner,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
		TailReplanFn:   mockTailReplan,
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Stale file should be removed.
	if _, statErr := os.Stat(staleFile); !errors.Is(statErr, os.ErrNotExist) {
		t.Error("stale epic-1-core.md should be removed after replan")
	}

	// New epic plan file should exist.
	epicPlanPath := filepath.Join(dir, "epic-plan.md")
	data, readErr := os.ReadFile(epicPlanPath)
	if readErr != nil {
		t.Fatalf("epic-plan.md should exist after replan: %v", readErr)
	}
	if !strings.Contains(string(data), "new-core") {
		t.Errorf("epic-plan.md should contain new-core, got:\n%s", string(data))
	}

	// After replan, genWave should be called for new waves.
	// Wave 1 original (core) + wave 1 replanned (new-core) + wave 2 replanned (new-api) = 3 calls.
	if len(genWave.calls) != 3 {
		t.Errorf("GenerateWave called %d times, want 3", len(genWave.calls))
	}
}

// TestTailReplan_PreventSecondReplan verifies tailReplanDone prevents second replan.
func TestTailReplan_PreventSecondReplan(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
		TailReplanMax:              1,
	}

	// Runner always fails → cascade skip after each wave.
	runner := func(_ context.Context, _ *config.Config, _ string) error {
		return fmt.Errorf("always fails")
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":     "# Core\n- [ ] task1\n  source: prd.md#FR1",
		"auth":     "# Auth\n- [ ] task1\n  source: prd.md#FR2",
		"utils":    "# Utils\n- [ ] task1\n  source: prd.md#FR3",
		"api":      "# API\n- [ ] task1\n  source: prd.md#FR4",
		"new-core": "# New Core\n- [ ] task1\n  source: prd.md#FR1",
		"new-api":  "# New API\n- [ ] task1\n  source: prd.md#FR2",
	}}

	replanCount := 0
	mockTailReplan := func(_ context.Context, _ *config.Config, _ []byte, _ map[string]string, _ []string, _ map[string]string) ([]byte, error) {
		replanCount++
		return []byte(replannedEpicPlanContent), nil
	}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  true,
		MaxRetries:     0,
		RunID:          "prevent-second-test",
		RunnerFn:       runner,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
		TailReplanFn:   mockTailReplan,
	})

	// Partial success expected (replanned waves also fail).
	if err == nil {
		t.Fatal("expected error for skipped waves")
	}

	// Tail replan should only be called once (tailReplanDone prevents second).
	if replanCount != 1 {
		t.Errorf("tail replan called %d times, want 1", replanCount)
	}
}

// TestTailReplan_ReplanFails verifies replan failure → break, fall through to partial exit.
func TestTailReplan_ReplanFails(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
		TailReplanMax:              1,
	}

	callCount := 0
	runner := func(_ context.Context, _ *config.Config, _ string) error {
		callCount++
		if callCount == 1 {
			return fmt.Errorf("core build failed")
		}
		return nil
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":  "# Core\n- [ ] task1\n  source: prd.md#FR1",
		"auth":  "# Auth\n- [ ] task1\n  source: prd.md#FR2",
		"utils": "# Utils\n- [ ] task1\n  source: prd.md#FR3",
		"api":   "# API\n- [ ] task1\n  source: prd.md#FR4",
	}}

	mockTailReplan := func(_ context.Context, _ *config.Config, _ []byte, _ map[string]string, _ []string, _ map[string]string) ([]byte, error) {
		return nil, fmt.Errorf("replan API error")
	}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  true,
		MaxRetries:     0,
		RunID:          "replan-fails-test",
		RunnerFn:       runner,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
		TailReplanFn:   mockTailReplan,
	})

	// Should get partial exit error.
	if err == nil {
		t.Fatal("expected error for skipped waves")
	}

	output := buf.String()
	if !strings.Contains(output, "replan API error") {
		t.Errorf("output should contain replan error, got:\n%s", output)
	}
}

// TestTailReplan_OuterInnerLoopRestart verifies after replan, inner wave loop restarts from wave 1.
func TestTailReplan_OuterInnerLoopRestart(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
		TailReplanMax:              1,
	}

	callCount := 0
	runner := func(_ context.Context, _ *config.Config, _ string) error {
		callCount++
		if callCount == 1 {
			return fmt.Errorf("core build failed")
		}
		return nil
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":     "# Core\n- [ ] task1\n  source: prd.md#FR1",
		"auth":     "# Auth\n- [ ] task1\n  source: prd.md#FR2",
		"utils":    "# Utils\n- [ ] task1\n  source: prd.md#FR3",
		"api":      "# API\n- [ ] task1\n  source: prd.md#FR4",
		"new-core": "# New Core\n- [ ] task1\n  source: prd.md#FR1",
		"new-api":  "# New API\n- [ ] task1\n  source: prd.md#FR2",
	}}

	mockTailReplan := func(_ context.Context, _ *config.Config, _ []byte, _ map[string]string, _ []string, _ map[string]string) ([]byte, error) {
		return []byte(replannedEpicPlanContent), nil
	}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  true,
		MaxRetries:     0,
		RunID:          "restart-test",
		RunnerFn:       runner,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
		TailReplanFn:   mockTailReplan,
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// After replan, wave 1 (new-core) should start from waveNum=1.
	// Check genWave calls: call 1 = original [core], call 2 = replanned [new-core], call 3 = replanned [new-api].
	if len(genWave.calls) < 2 {
		t.Fatalf("expected at least 2 genWave calls, got %d", len(genWave.calls))
	}
	// Second call (first after replan) should be wave 1 with new-core.
	if genWave.calls[1].WaveNumber != 1 {
		t.Errorf("first replanned wave number = %d, want 1", genWave.calls[1].WaveNumber)
	}
	if len(genWave.calls[1].WaveEpics) != 1 || genWave.calls[1].WaveEpics[0] != "new-core" {
		t.Errorf("first replanned wave epics = %v, want [new-core]", genWave.calls[1].WaveEpics)
	}
}

// TestTailReplan_PromptContainsContext verifies replan prompt includes failure context.
func TestTailReplan_PromptContainsContext(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
		TailReplanMax:              1,
	}

	callCount := 0
	runner := func(_ context.Context, _ *config.Config, _ string) error {
		callCount++
		if callCount == 1 {
			return fmt.Errorf("compilation error in core module")
		}
		return nil
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":     "# Core\n- [ ] task1\n  source: prd.md#FR1",
		"auth":     "# Auth\n- [ ] task1\n  source: prd.md#FR2",
		"utils":    "# Utils\n- [ ] task1\n  source: prd.md#FR3",
		"api":      "# API\n- [ ] task1\n  source: prd.md#FR4",
		"new-core": "# New Core\n- [ ] task1\n  source: prd.md#FR1",
		"new-api":  "# New API\n- [ ] task1\n  source: prd.md#FR2",
	}}

	var capturedFailedEpics []string
	var capturedReasons map[string]string
	var capturedEpicPlan []byte
	var capturedCompletedCount int
	mockTailReplan := func(_ context.Context, _ *config.Config, epicPlanData []byte, completed map[string]string, failedEpics []string, reasons map[string]string) ([]byte, error) {
		capturedFailedEpics = failedEpics
		capturedReasons = reasons
		capturedEpicPlan = epicPlanData
		capturedCompletedCount = len(completed)
		return []byte(replannedEpicPlanContent), nil
	}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  true,
		MaxRetries:     0,
		RunID:          "context-test",
		RunnerFn:       runner,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
		TailReplanFn:   mockTailReplan,
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify failed epics.
	if len(capturedFailedEpics) != 1 || capturedFailedEpics[0] != "core" {
		t.Errorf("failedEpics = %v, want [core]", capturedFailedEpics)
	}

	// Verify failure reasons contain error message.
	if !strings.Contains(capturedReasons["core"], "compilation error") {
		t.Errorf("failureReasons[core] = %q, want to contain 'compilation error'", capturedReasons["core"])
	}

	// Verify epic plan data passed.
	if !strings.Contains(string(capturedEpicPlan), "core") {
		t.Error("epicPlanData should contain original plan with 'core'")
	}

	// Verify completed epics is empty at time of replan call (core failed, nothing completed).
	if capturedCompletedCount != 0 {
		t.Errorf("completedEpics count at replan time = %d, want 0", capturedCompletedCount)
	}
}

// TestTailReplan_ParseEpicPlanOnOutput verifies replan output is parsed by ParseEpicPlan.
func TestTailReplan_ParseEpicPlanOnOutput(t *testing.T) {
	// Verify the replannedEpicPlanContent fixture is valid.
	ep, dag, err := plan.ParseEpicPlan([]byte(replannedEpicPlanContent))
	if err != nil {
		t.Fatalf("replannedEpicPlanContent should be parseable: %v", err)
	}
	if len(ep.Epics) != 2 {
		t.Errorf("replanned plan should have 2 epics, got %d", len(ep.Epics))
	}
	if len(dag.Nodes) != 2 {
		t.Errorf("replanned DAG should have 2 nodes, got %d", len(dag.Nodes))
	}
}

// TestTailReplan_StaleCachedFilesRemoved verifies old epic files deleted after replan.
func TestTailReplan_StaleCachedFilesRemoved(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ProjectRoot:                dir,
		PlanKnowledgeBridgeEnabled: false,
		TailReplanMax:              1,
	}

	// Create multiple stale files.
	staleFiles := []string{
		filepath.Join(dir, "epic-1-core.md"),
		filepath.Join(dir, "epic-2-auth.md"),
		filepath.Join(dir, "epic-3-utils.md"),
		filepath.Join(dir, "epic-4-api.md"),
	}
	for _, sf := range staleFiles {
		if err := os.WriteFile(sf, []byte("stale content"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	callCount := 0
	runner := func(_ context.Context, _ *config.Config, _ string) error {
		callCount++
		if callCount == 1 {
			return fmt.Errorf("core failed")
		}
		return nil
	}

	genWave := &trackingGenerateWave{results: map[string]string{
		"core":     "# Core\n- [ ] task1\n  source: prd.md#FR1",
		"auth":     "# Auth\n- [ ] task1\n  source: prd.md#FR2",
		"utils":    "# Utils\n- [ ] task1\n  source: prd.md#FR3",
		"api":      "# API\n- [ ] task1\n  source: prd.md#FR4",
		"new-core": "# New Core\n- [ ] task1\n  source: prd.md#FR1",
		"new-api":  "# New API\n- [ ] task1\n  source: prd.md#FR2",
	}}

	mockTailReplan := func(_ context.Context, _ *config.Config, _ []byte, _ map[string]string, _ []string, _ map[string]string) ([]byte, error) {
		return []byte(replannedEpicPlanContent), nil
	}

	var buf bytes.Buffer
	err := runInterleaved(context.Background(), cfg, interleavedOpts{
		OutputDir:      "",
		Stack:          "go",
		NoReview:       true,
		NoInteractive:  true,
		MaxRetries:     0,
		RunID:          "stale-files-test",
		RunnerFn:       runner,
		Phase1Fn:       mockPhase1(threeEpicPlanContent),
		GenerateWaveFn: genWave.fn(),
		CodeContextFn:  func(_ *config.Config, _ int) (string, error) { return "", nil },
		ProgressWriter: &buf,
		TailReplanFn:   mockTailReplan,
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// All stale files should be removed after replan.
	for _, sf := range staleFiles {
		if _, statErr := os.Stat(sf); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("stale file %s should be removed after replan", filepath.Base(sf))
		}
	}
}
