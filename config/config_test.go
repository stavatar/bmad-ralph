package config

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// intPtr returns a pointer to the given int value.
func intPtr(v int) *int { return &v }

// boolPtr returns a pointer to the given bool value.
func boolPtr(v bool) *bool { return &v }

// strPtr returns a pointer to the given string value.
func strPtr(v string) *string { return &v }

// writeConfigYAML creates .ralph/config.yaml with given content in dir.
func writeConfigYAML(t *testing.T, dir, content string) {
	t.Helper()
	ralphDir := filepath.Join(dir, ".ralph")
	if err := os.MkdirAll(ralphDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ralphDir, "config.yaml"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

// --- Task 4: Load tests ---

func TestConfig_Load_ValidFullConfig(t *testing.T) {
	dir := t.TempDir()
	yaml := `claude_command: "my-claude"
max_turns: 100
max_iterations: 5
max_review_iterations: 7
gates_enabled: true
gates_checkpoint: 3
review_every: 2
model_execute: "opus"
model_review: "sonnet"
review_min_severity: "HIGH"
always_extract: true
serena_enabled: false
serena_sync_enabled: true
serena_sync_max_turns: 10
serena_sync_trigger: "run"
learnings_budget: 500
stuck_threshold: 5
budget_max_usd: 25.0
budget_warn_pct: 70
model_pricing:
  custom-model:
    input_per_1m: 5.0
    output_per_1m: 25.0
    cache_per_1m: 0.50
log_dir: "/tmp/ralph-logs"
plan_inputs:
  - file: "docs/prd.md"
    role: "requirements"
  - file: "docs/arch.md"
    role: "technical_context"
plan_output_path: "output/tasks.md"
plan_max_retries: 3
plan_merge: true
plan_mode: "bmad"
plan_validation_enabled: false
plan_reasoning_generate: "high"
plan_reasoning_review: "high"
plan_interleaved: true
plan_context_budget: 3000
plan_metrics_output: "custom-metrics.jsonl"
plan_no_interactive: true
`
	writeConfigYAML(t, dir, yaml)
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.ClaudeCommand != "my-claude" {
		t.Errorf("ClaudeCommand = %q, want %q", cfg.ClaudeCommand, "my-claude")
	}
	if cfg.MaxTurns != 100 {
		t.Errorf("MaxTurns = %d, want 100", cfg.MaxTurns)
	}
	if cfg.MaxIterations != 5 {
		t.Errorf("MaxIterations = %d, want 5", cfg.MaxIterations)
	}
	if cfg.MaxReviewIterations != 7 {
		t.Errorf("MaxReviewIterations = %d, want 7", cfg.MaxReviewIterations)
	}
	if !cfg.GatesEnabled {
		t.Error("GatesEnabled = false, want true")
	}
	if cfg.GatesCheckpoint != 3 {
		t.Errorf("GatesCheckpoint = %d, want 3", cfg.GatesCheckpoint)
	}
	if cfg.ReviewEvery != 2 {
		t.Errorf("ReviewEvery = %d, want 2", cfg.ReviewEvery)
	}
	if cfg.ModelExecute != "opus" {
		t.Errorf("ModelExecute = %q, want %q", cfg.ModelExecute, "opus")
	}
	if cfg.ModelReview != "sonnet" {
		t.Errorf("ModelReview = %q, want %q", cfg.ModelReview, "sonnet")
	}
	if cfg.ReviewMinSeverity != "HIGH" {
		t.Errorf("ReviewMinSeverity = %q, want %q", cfg.ReviewMinSeverity, "HIGH")
	}
	if !cfg.AlwaysExtract {
		t.Error("AlwaysExtract = false, want true")
	}
	if cfg.SerenaEnabled {
		t.Error("SerenaEnabled = true, want false")
	}
	if !cfg.SerenaSyncEnabled {
		t.Error("SerenaSyncEnabled = false, want true")
	}
	if cfg.SerenaSyncMaxTurns != 10 {
		t.Errorf("SerenaSyncMaxTurns = %d, want 10", cfg.SerenaSyncMaxTurns)
	}
	if cfg.SerenaSyncTrigger != "run" {
		t.Errorf("SerenaSyncTrigger = %q, want %q", cfg.SerenaSyncTrigger, "run")
	}
	if cfg.LearningsBudget != 500 {
		t.Errorf("LearningsBudget = %d, want 500", cfg.LearningsBudget)
	}
	if cfg.StuckThreshold != 5 {
		t.Errorf("StuckThreshold = %d, want 5", cfg.StuckThreshold)
	}
	if cfg.BudgetMaxUSD != 25.0 {
		t.Errorf("BudgetMaxUSD = %f, want 25.0", cfg.BudgetMaxUSD)
	}
	if cfg.BudgetWarnPct != 70 {
		t.Errorf("BudgetWarnPct = %d, want 70", cfg.BudgetWarnPct)
	}
	if len(cfg.ModelPricing) != 1 {
		t.Fatalf("ModelPricing len = %d, want 1", len(cfg.ModelPricing))
	}
	if p, ok := cfg.ModelPricing["custom-model"]; !ok {
		t.Error("ModelPricing missing key \"custom-model\"")
	} else {
		if p.InputPer1M != 5.0 {
			t.Errorf("ModelPricing[custom-model].InputPer1M = %f, want 5.0", p.InputPer1M)
		}
		if p.OutputPer1M != 25.0 {
			t.Errorf("ModelPricing[custom-model].OutputPer1M = %f, want 25.0", p.OutputPer1M)
		}
		if p.CachePer1M != 0.50 {
			t.Errorf("ModelPricing[custom-model].CachePer1M = %f, want 0.50", p.CachePer1M)
		}
	}
	if cfg.LogDir != "/tmp/ralph-logs" {
		t.Errorf("LogDir = %q, want %q", cfg.LogDir, "/tmp/ralph-logs")
	}
	if len(cfg.PlanInputs) != 2 {
		t.Fatalf("PlanInputs len = %d, want 2", len(cfg.PlanInputs))
	}
	if cfg.PlanInputs[0].File != "docs/prd.md" {
		t.Errorf("PlanInputs[0].File = %q, want %q", cfg.PlanInputs[0].File, "docs/prd.md")
	}
	if cfg.PlanInputs[0].Role != "requirements" {
		t.Errorf("PlanInputs[0].Role = %q, want %q", cfg.PlanInputs[0].Role, "requirements")
	}
	if cfg.PlanInputs[1].File != "docs/arch.md" {
		t.Errorf("PlanInputs[1].File = %q, want %q", cfg.PlanInputs[1].File, "docs/arch.md")
	}
	if cfg.PlanInputs[1].Role != "technical_context" {
		t.Errorf("PlanInputs[1].Role = %q, want %q", cfg.PlanInputs[1].Role, "technical_context")
	}
	if cfg.PlanOutputPath != "output/tasks.md" {
		t.Errorf("PlanOutputPath = %q, want %q", cfg.PlanOutputPath, "output/tasks.md")
	}
	if cfg.PlanMaxRetries != 3 {
		t.Errorf("PlanMaxRetries = %d, want 3", cfg.PlanMaxRetries)
	}
	if !cfg.PlanMerge {
		t.Error("PlanMerge = false, want true")
	}
	if cfg.PlanMode != "bmad" {
		t.Errorf("PlanMode = %q, want %q", cfg.PlanMode, "bmad")
	}
	if cfg.PlanValidationEnabled {
		t.Error("PlanValidationEnabled = true, want false")
	}
	if cfg.PlanReasoningGenerate != "high" {
		t.Errorf("PlanReasoningGenerate = %q, want %q", cfg.PlanReasoningGenerate, "high")
	}
	if cfg.PlanReasoningReview != "high" {
		t.Errorf("PlanReasoningReview = %q, want %q", cfg.PlanReasoningReview, "high")
	}
	if !cfg.PlanInterleaved {
		t.Error("PlanInterleaved = false, want true")
	}
	if cfg.PlanContextBudget != 3000 {
		t.Errorf("PlanContextBudget = %d, want 3000", cfg.PlanContextBudget)
	}
	if cfg.PlanMetricsOutput != "custom-metrics.jsonl" {
		t.Errorf("PlanMetricsOutput = %q, want %q", cfg.PlanMetricsOutput, "custom-metrics.jsonl")
	}
	if !cfg.PlanNoInteractive {
		t.Error("PlanNoInteractive = false, want true")
	}
	if cfg.ProjectRoot != dir {
		t.Errorf("ProjectRoot = %q, want %q", cfg.ProjectRoot, dir)
	}
}

func TestConfig_Load_PartialConfig(t *testing.T) {
	tests := []struct {
		name  string
		yaml  string
		check func(t *testing.T, cfg *Config)
	}{
		{
			"only max_turns set",
			"max_turns: 100\n",
			func(t *testing.T, cfg *Config) {
				if cfg.MaxTurns != 100 {
					t.Errorf("MaxTurns = %d, want 100", cfg.MaxTurns)
				}
				if cfg.MaxIterations != 3 {
					t.Errorf("default MaxIterations = %d, want 3", cfg.MaxIterations)
				}
				if !cfg.SerenaEnabled {
					t.Error("SerenaEnabled default should be true")
				}
				if cfg.ClaudeCommand != "claude" {
					t.Errorf("ClaudeCommand default = %q, want %q", cfg.ClaudeCommand, "claude")
				}
			},
		},
		{
			"bool explicit false vs absent",
			"gates_enabled: false\n",
			func(t *testing.T, cfg *Config) {
				if cfg.GatesEnabled {
					t.Error("GatesEnabled should be false (explicitly set)")
				}
				if !cfg.SerenaEnabled {
					t.Error("SerenaEnabled default should be true (absent from YAML)")
				}
			},
		},
		{
			"several fields set",
			"claude_command: cc\nreview_every: 5\nserena_enabled: false\n",
			func(t *testing.T, cfg *Config) {
				if cfg.ClaudeCommand != "cc" {
					t.Errorf("ClaudeCommand = %q, want %q", cfg.ClaudeCommand, "cc")
				}
				if cfg.ReviewEvery != 5 {
					t.Errorf("ReviewEvery = %d, want 5", cfg.ReviewEvery)
				}
				if cfg.SerenaEnabled {
					t.Error("SerenaEnabled = true, want false")
				}
				if cfg.MaxTurns != 15 {
					t.Errorf("default MaxTurns = %d, want 15", cfg.MaxTurns)
				}
				if cfg.ReviewMinSeverity != "LOW" {
					t.Errorf("default ReviewMinSeverity = %q, want %q", cfg.ReviewMinSeverity, "LOW")
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfigYAML(t, dir, tt.yaml)
			t.Chdir(dir)
			cfg, err := Load(CLIFlags{})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			tt.check(t, cfg)
		})
	}
}

func TestConfig_Load_EmptyFile(t *testing.T) {
	dir := t.TempDir()
	writeConfigYAML(t, dir, "")
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.MaxTurns != 15 {
		t.Errorf("MaxTurns = %d, want 15 (default)", cfg.MaxTurns)
	}
	if !cfg.SerenaEnabled {
		t.Error("SerenaEnabled should be true (default)")
	}
}

func TestConfig_Load_EmptyDocumentMarker(t *testing.T) {
	dir := t.TempDir()
	writeConfigYAML(t, dir, "---\n")
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.MaxTurns != 15 {
		t.Errorf("defaults lost: MaxTurns = %d, want 15", cfg.MaxTurns)
	}
	if !cfg.SerenaEnabled {
		t.Error("defaults lost: SerenaEnabled should be true")
	}
	if cfg.LearningsBudget != 200 {
		t.Errorf("defaults lost: LearningsBudget = %d, want 200", cfg.LearningsBudget)
	}
}

func TestConfig_Load_MissingFile(t *testing.T) {
	dir := t.TempDir()
	// .ralph/ exists but no config.yaml
	if err := os.MkdirAll(filepath.Join(dir, ".ralph"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.MaxTurns != 15 {
		t.Errorf("default MaxTurns = %d, want 15", cfg.MaxTurns)
	}
	if !cfg.SerenaEnabled {
		t.Error("SerenaEnabled default should be true")
	}
}

func TestConfig_Load_MalformedYAML(t *testing.T) {
	dir := t.TempDir()
	writeConfigYAML(t, dir, "max_turns: [invalid\n  broken:\n")
	t.Chdir(dir)

	_, err := Load(CLIFlags{})
	if err == nil {
		t.Fatal("expected error for malformed YAML, got nil")
	}
	// String check justified: yaml.v3 doesn't export its syntax error type,
	// so errors.As is not possible. We verify our wrapping prefix is present.
	if !strings.Contains(err.Error(), "config: parse yaml:") {
		t.Errorf("error = %q, want containing %q", err.Error(), "config: parse yaml:")
	}
}

// TestConfig_Load_TypeMismatch covers the yaml.Unmarshal-into-cfg error path
// at config.go:130-132. The probe (map) succeeds on valid YAML, but struct
// unmarshal fails when a sequence is provided for an int field.
func TestConfig_Load_TypeMismatch(t *testing.T) {
	dir := t.TempDir()
	// Valid YAML — probe map succeeds; struct unmarshal fails ([]string into int).
	writeConfigYAML(t, dir, "max_turns: [a, b]\n")
	t.Chdir(dir)

	_, err := Load(CLIFlags{})
	if err == nil {
		t.Fatal("expected error for type mismatch, got nil")
	}
	// String check justified: yaml.v3 doesn't export type error types.
	if !strings.Contains(err.Error(), "config: parse yaml:") {
		t.Errorf("error = %q, want containing %q", err.Error(), "config: parse yaml:")
	}
}

func TestConfig_Load_UnknownFields(t *testing.T) {
	dir := t.TempDir()
	yaml := "max_turns: 77\nunknown_field: hello\nanother_unknown: 42\n"
	writeConfigYAML(t, dir, yaml)
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("unexpected error for unknown fields: %v", err)
	}
	if cfg.MaxTurns != 77 {
		t.Errorf("MaxTurns = %d, want 77", cfg.MaxTurns)
	}
}

func TestConfig_Load_DefaultsComplete(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".ralph"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.ClaudeCommand != "claude" {
		t.Errorf("ClaudeCommand = %q, want %q", cfg.ClaudeCommand, "claude")
	}
	if cfg.MaxTurns != 15 {
		t.Errorf("MaxTurns = %d, want 15", cfg.MaxTurns)
	}
	if cfg.MaxIterations != 3 {
		t.Errorf("MaxIterations = %d, want 3", cfg.MaxIterations)
	}
	if cfg.MaxReviewIterations != 6 {
		t.Errorf("MaxReviewIterations = %d, want 6", cfg.MaxReviewIterations)
	}
	if cfg.GatesEnabled {
		t.Error("GatesEnabled should default to false")
	}
	if cfg.GatesCheckpoint != 0 {
		t.Errorf("GatesCheckpoint = %d, want 0", cfg.GatesCheckpoint)
	}
	if cfg.ReviewEvery != 1 {
		t.Errorf("ReviewEvery = %d, want 1", cfg.ReviewEvery)
	}
	if cfg.ModelExecute != "claude-opus-4-6" {
		t.Errorf("ModelExecute = %q, want %q", cfg.ModelExecute, "claude-opus-4-6")
	}
	if cfg.ModelReview != "claude-sonnet-4-6" {
		t.Errorf("ModelReview = %q, want %q", cfg.ModelReview, "claude-sonnet-4-6")
	}
	if cfg.ModelReviewLight != "claude-haiku-4-5-20251001" {
		t.Errorf("ModelReviewLight = %q, want %q", cfg.ModelReviewLight, "claude-haiku-4-5-20251001")
	}
	if cfg.ReviewLightMaxFiles != 5 {
		t.Errorf("ReviewLightMaxFiles = %d, want 5", cfg.ReviewLightMaxFiles)
	}
	if cfg.ReviewLightMaxLines != 50 {
		t.Errorf("ReviewLightMaxLines = %d, want 50", cfg.ReviewLightMaxLines)
	}
	if cfg.ReviewMinSeverity != "LOW" {
		t.Errorf("ReviewMinSeverity = %q, want %q", cfg.ReviewMinSeverity, "LOW")
	}
	if cfg.AlwaysExtract {
		t.Error("AlwaysExtract should default to false")
	}
	if !cfg.SerenaEnabled {
		t.Error("SerenaEnabled should default to true")
	}
	if cfg.LearningsBudget != 200 {
		t.Errorf("LearningsBudget = %d, want 200", cfg.LearningsBudget)
	}
	if cfg.DistillCooldown != 5 {
		t.Errorf("DistillCooldown = %d, want 5", cfg.DistillCooldown)
	}
	if cfg.DistillTimeout != 600 {
		t.Errorf("DistillTimeout = %d, want 600", cfg.DistillTimeout)
	}
	if cfg.StuckThreshold != 2 {
		t.Errorf("StuckThreshold = %d, want 2", cfg.StuckThreshold)
	}
	if cfg.SimilarityWindow != 0 {
		t.Errorf("SimilarityWindow = %d, want 0", cfg.SimilarityWindow)
	}
	if cfg.SimilarityWarn != 0.85 {
		t.Errorf("SimilarityWarn = %f, want 0.85", cfg.SimilarityWarn)
	}
	if cfg.SimilarityHard != 0.95 {
		t.Errorf("SimilarityHard = %f, want 0.95", cfg.SimilarityHard)
	}
	if cfg.BudgetMaxUSD != 0 {
		t.Errorf("BudgetMaxUSD = %f, want 0", cfg.BudgetMaxUSD)
	}
	if cfg.BudgetWarnPct != 80 {
		t.Errorf("BudgetWarnPct = %d, want 80", cfg.BudgetWarnPct)
	}
	if cfg.ModelPricing != nil {
		t.Errorf("ModelPricing = %v, want nil (no default)", cfg.ModelPricing)
	}
	if cfg.LogDir != ".ralph/logs" {
		t.Errorf("LogDir = %q, want %q", cfg.LogDir, ".ralph/logs")
	}
	if cfg.StoriesDir != "docs/sprint-artifacts" {
		t.Errorf("StoriesDir = %q, want %q", cfg.StoriesDir, "docs/sprint-artifacts")
	}
	if cfg.ProjectRoot == "" {
		t.Error("ProjectRoot should not be empty")
	}
	if cfg.SerenaSyncEnabled {
		t.Error("SerenaSyncEnabled should default to false")
	}
	if cfg.SerenaSyncMaxTurns != 5 {
		t.Errorf("SerenaSyncMaxTurns = %d, want 5", cfg.SerenaSyncMaxTurns)
	}
	if cfg.SerenaSyncTrigger != "task" {
		t.Errorf("SerenaSyncTrigger = %q, want %q", cfg.SerenaSyncTrigger, "task")
	}
	if cfg.ContextWarnPct != 55 {
		t.Errorf("ContextWarnPct = %d, want 55", cfg.ContextWarnPct)
	}
	if cfg.ContextCriticalPct != 65 {
		t.Errorf("ContextCriticalPct = %d, want 65", cfg.ContextCriticalPct)
	}
}

func TestConfig_Load_StoriesDirFromFile(t *testing.T) {
	dir := t.TempDir()
	writeConfigYAML(t, dir, "stories_dir: custom/stories\n")
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.StoriesDir != "custom/stories" {
		t.Errorf("StoriesDir = %q, want %q", cfg.StoriesDir, "custom/stories")
	}
}

func TestConfig_Load_UnreadableConfig(t *testing.T) {
	dir := t.TempDir()
	ralphDir := filepath.Join(dir, ".ralph")
	if err := os.MkdirAll(ralphDir, 0755); err != nil {
		t.Fatal(err)
	}
	// config.yaml as directory triggers non-NotExist read error
	if err := os.MkdirAll(filepath.Join(ralphDir, "config.yaml"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	_, err := Load(CLIFlags{})
	if err == nil {
		t.Fatal("expected error for unreadable config, got nil")
	}
	// String check justified: os package doesn't export "is a directory" error
	// type consistently across platforms. We verify our wrapping prefix.
	if !strings.Contains(err.Error(), "config: read:") {
		t.Errorf("error = %q, want containing %q", err.Error(), "config: read:")
	}
}

func TestConfig_Load_CommentsOnlyYAML(t *testing.T) {
	dir := t.TempDir()
	writeConfigYAML(t, dir, "---\n# This config is entirely comments\n# No actual keys\n")
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.MaxTurns != 15 {
		t.Errorf("defaults lost: MaxTurns = %d, want 15", cfg.MaxTurns)
	}
	if !cfg.SerenaEnabled {
		t.Error("defaults lost: SerenaEnabled should be true")
	}
}

func TestConfig_Load_GitFallbackRoot(t *testing.T) {
	dir := t.TempDir()
	// Only .git/ exists — no .ralph/, detectProjectRoot falls back to .git
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.ProjectRoot != dir {
		t.Errorf("ProjectRoot = %q, want %q", cfg.ProjectRoot, dir)
	}
	if cfg.MaxTurns != 15 {
		t.Errorf("MaxTurns = %d, want 15 (default)", cfg.MaxTurns)
	}
}

// --- Task 5: detectProjectRootFrom tests ---

func TestConfig_DetectProjectRootFrom_RalphInCWD(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".ralph"), 0755); err != nil {
		t.Fatal(err)
	}

	got := detectProjectRootFrom(dir)
	if got != dir {
		t.Errorf("got %q, want %q", got, dir)
	}
}

func TestConfig_DetectProjectRootFrom_RalphInParent(t *testing.T) {
	parent := t.TempDir()
	child := filepath.Join(parent, "subdir")
	if err := os.MkdirAll(filepath.Join(parent, ".ralph"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(child, 0755); err != nil {
		t.Fatal(err)
	}

	got := detectProjectRootFrom(child)
	if got != parent {
		t.Errorf("got %q, want %q (parent with .ralph/)", got, parent)
	}
}

func TestConfig_DetectProjectRootFrom_GitFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0755); err != nil {
		t.Fatal(err)
	}

	got := detectProjectRootFrom(dir)
	if got != dir {
		t.Errorf("got %q, want %q", got, dir)
	}
}

func TestConfig_DetectProjectRootFrom_NeitherFound(t *testing.T) {
	dir := t.TempDir()

	got := detectProjectRootFrom(dir)
	if got != dir {
		t.Errorf("got %q, want %q (CWD fallback)", got, dir)
	}
}

func TestConfig_DetectProjectRootFrom_RalphPriority(t *testing.T) {
	// .ralph/ in grandparent, .git/ in parent -> returns grandparent
	grandparent := t.TempDir()
	parent := filepath.Join(grandparent, "sub")
	child := filepath.Join(parent, "deep")
	if err := os.MkdirAll(filepath.Join(grandparent, ".ralph"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(parent, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(child, 0755); err != nil {
		t.Fatal(err)
	}

	got := detectProjectRootFrom(child)
	if got != grandparent {
		t.Errorf("got %q, want %q (grandparent with .ralph/ takes priority)", got, grandparent)
	}
}

// --- Story 1.4: CLI override and cascade tests ---

func TestConfig_Load_CLIOverridesConfigFile(t *testing.T) {
	dir := t.TempDir()
	writeConfigYAML(t, dir, "max_turns: 75\ngates_enabled: true\nmodel_execute: sonnet\n")
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{
		MaxTurns:     intPtr(100),
		GatesEnabled: boolPtr(false),
		ModelExecute: strPtr("haiku"),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.MaxTurns != 100 {
		t.Errorf("MaxTurns = %d, want 100 (CLI override)", cfg.MaxTurns)
	}
	if cfg.GatesEnabled {
		t.Error("GatesEnabled = true, want false (CLI override)")
	}
	if cfg.ModelExecute != "haiku" {
		t.Errorf("ModelExecute = %q, want %q (CLI override)", cfg.ModelExecute, "haiku")
	}
}

func TestConfig_Load_ConfigOverridesEmbedded(t *testing.T) {
	dir := t.TempDir()
	writeConfigYAML(t, dir, "max_turns: 75\ngates_enabled: true\nmodel_execute: sonnet\n")
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.MaxTurns != 75 {
		t.Errorf("MaxTurns = %d, want 75 (config override of embedded 15)", cfg.MaxTurns)
	}
	if !cfg.GatesEnabled {
		t.Error("GatesEnabled = false, want true (config override of embedded false)")
	}
	if cfg.ModelExecute != "sonnet" {
		t.Errorf("ModelExecute = %q, want %q (config override of embedded empty)", cfg.ModelExecute, "sonnet")
	}
}

func TestConfig_Load_EmbeddedDefaultUsed(t *testing.T) {
	dir := t.TempDir()
	// .ralph/ exists but no config.yaml → all embedded defaults
	if err := os.MkdirAll(filepath.Join(dir, ".ralph"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.MaxTurns != 15 {
		t.Errorf("MaxTurns = %d, want 15 (embedded default)", cfg.MaxTurns)
	}
	if cfg.GatesEnabled {
		t.Error("GatesEnabled = true, want false (embedded default)")
	}
	if cfg.ModelExecute != "claude-opus-4-6" {
		t.Errorf("ModelExecute = %q, want %q (embedded default)", cfg.ModelExecute, "claude-opus-4-6")
	}
}

func TestConfig_Load_CascadeThreeLevels(t *testing.T) {
	tests := []struct {
		name     string
		yaml     string   // config file content ("" = no config file created)
		noConfig bool     // true = no .ralph/config.yaml at all
		flags    CLIFlags // CLI flags
		wantInt  int      // expected MaxTurns
		wantBool bool     // expected GatesEnabled
		wantStr  string   // expected ModelExecute
	}{
		// int cascade (MaxTurns: embedded=15)
		{
			name:    "int/CLI overrides config",
			yaml:    "max_turns: 75\n",
			flags:   CLIFlags{MaxTurns: intPtr(100)},
			wantInt: 100,
			wantStr: "claude-opus-4-6",
		},
		{
			name:    "int/config overrides embedded",
			yaml:    "max_turns: 75\n",
			flags:   CLIFlags{},
			wantInt: 75,
			wantStr: "claude-opus-4-6",
		},
		{
			name:     "int/embedded default used",
			noConfig: true,
			flags:    CLIFlags{},
			wantInt:  15,
			wantStr:  "claude-opus-4-6",
		},
		{
			name:     "int/CLI overrides embedded no config",
			noConfig: true,
			flags:    CLIFlags{MaxTurns: intPtr(100)},
			wantInt:  100,
			wantStr:  "claude-opus-4-6",
		},
		// bool cascade (GatesEnabled: embedded=false)
		{
			name:     "bool/CLI true overrides config false",
			yaml:     "gates_enabled: false\n",
			flags:    CLIFlags{GatesEnabled: boolPtr(true)},
			wantBool: true,
			wantInt:  15,
			wantStr:  "claude-opus-4-6",
		},
		{
			name:     "bool/CLI false overrides config true",
			yaml:     "gates_enabled: true\n",
			flags:    CLIFlags{GatesEnabled: boolPtr(false)},
			wantBool: false,
			wantInt:  15,
			wantStr:  "claude-opus-4-6",
		},
		{
			name:     "bool/config overrides embedded",
			yaml:     "gates_enabled: true\n",
			flags:    CLIFlags{},
			wantBool: true,
			wantInt:  15,
			wantStr:  "claude-opus-4-6",
		},
		{
			name:     "bool/embedded default used",
			noConfig: true,
			flags:    CLIFlags{},
			wantBool: false,
			wantInt:  15,
			wantStr:  "claude-opus-4-6",
		},
		// string cascade (ModelExecute: embedded="claude-opus-4-6")
		{
			name:    "string/CLI overrides config",
			yaml:    "model_execute: sonnet\n",
			flags:   CLIFlags{ModelExecute: strPtr("haiku")},
			wantStr: "haiku",
			wantInt: 15,
		},
		{
			name:    "string/config overrides embedded",
			yaml:    "model_execute: sonnet\n",
			flags:   CLIFlags{},
			wantStr: "sonnet",
			wantInt: 15,
		},
		{
			name:     "string/embedded default used",
			noConfig: true,
			flags:    CLIFlags{},
			wantStr:  "claude-opus-4-6",
			wantInt:  15,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.noConfig {
				if err := os.MkdirAll(filepath.Join(dir, ".ralph"), 0755); err != nil {
					t.Fatal(err)
				}
			} else {
				writeConfigYAML(t, dir, tt.yaml)
			}
			t.Chdir(dir)

			cfg, err := Load(tt.flags)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.MaxTurns != tt.wantInt {
				t.Errorf("MaxTurns = %d, want %d", cfg.MaxTurns, tt.wantInt)
			}
			if cfg.GatesEnabled != tt.wantBool {
				t.Errorf("GatesEnabled = %v, want %v", cfg.GatesEnabled, tt.wantBool)
			}
			if cfg.ModelExecute != tt.wantStr {
				t.Errorf("ModelExecute = %q, want %q", cfg.ModelExecute, tt.wantStr)
			}
		})
	}
}

func TestConfig_Load_CLIZeroOverridesNonZero(t *testing.T) {
	dir := t.TempDir()
	writeConfigYAML(t, dir, "gates_checkpoint: 5\n")
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{GatesCheckpoint: intPtr(0)})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.GatesCheckpoint != 0 {
		t.Errorf("GatesCheckpoint = %d, want 0 (CLI zero override)", cfg.GatesCheckpoint)
	}
}

func TestConfig_Load_CLIOverridesEmbeddedNoConfigFile(t *testing.T) {
	dir := t.TempDir()
	// .ralph/ exists but no config.yaml
	if err := os.MkdirAll(filepath.Join(dir, ".ralph"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{MaxTurns: intPtr(100), GatesEnabled: boolPtr(true)})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.MaxTurns != 100 {
		t.Errorf("MaxTurns = %d, want 100 (CLI overrides embedded default of 15)", cfg.MaxTurns)
	}
	if !cfg.GatesEnabled {
		t.Error("GatesEnabled = false, want true (CLI overrides embedded default of false)")
	}
}

func TestConfig_Load_CLIOverridesEmptyConfig(t *testing.T) {
	dir := t.TempDir()
	writeConfigYAML(t, dir, "---\n# empty config\n")
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{MaxTurns: intPtr(200)})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.MaxTurns != 200 {
		t.Errorf("MaxTurns = %d, want 200 (CLI override on empty config)", cfg.MaxTurns)
	}
}

func TestConfig_Load_AllCLIFlagsOverrideFullConfig(t *testing.T) {
	dir := t.TempDir()
	// Full config file with all parameters set to non-default values
	writeConfigYAML(t, dir, `claude_command: "custom-claude"
max_turns: 75
max_iterations: 5
max_review_iterations: 5
gates_enabled: true
gates_checkpoint: 3
review_every: 2
model_execute: "sonnet"
model_review: "opus"
review_min_severity: "HIGH"
always_extract: true
serena_enabled: false
serena_sync_enabled: true
serena_sync_max_turns: 10
serena_sync_trigger: "run"
learnings_budget: 500
log_dir: "/custom/logs"
`)
	t.Chdir(dir)

	// Set ALL 10 CLI flags to override config values
	cfg, err := Load(CLIFlags{
		MaxTurns:            intPtr(200),
		MaxIterations:       intPtr(10),
		MaxReviewIterations: intPtr(8),
		GatesEnabled:        boolPtr(false),
		GatesCheckpoint:     intPtr(0),
		ReviewEvery:         intPtr(5),
		ModelExecute:        strPtr("haiku"),
		ModelReview:         strPtr("haiku"),
		AlwaysExtract:       boolPtr(false),
		SerenaSyncEnabled:   boolPtr(false),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// All 10 CLI-overridable fields must reflect CLI values
	if cfg.MaxTurns != 200 {
		t.Errorf("MaxTurns = %d, want 200", cfg.MaxTurns)
	}
	if cfg.MaxIterations != 10 {
		t.Errorf("MaxIterations = %d, want 10", cfg.MaxIterations)
	}
	if cfg.MaxReviewIterations != 8 {
		t.Errorf("MaxReviewIterations = %d, want 8", cfg.MaxReviewIterations)
	}
	if cfg.GatesEnabled {
		t.Error("GatesEnabled = true, want false")
	}
	if cfg.GatesCheckpoint != 0 {
		t.Errorf("GatesCheckpoint = %d, want 0", cfg.GatesCheckpoint)
	}
	if cfg.ReviewEvery != 5 {
		t.Errorf("ReviewEvery = %d, want 5", cfg.ReviewEvery)
	}
	if cfg.ModelExecute != "haiku" {
		t.Errorf("ModelExecute = %q, want %q", cfg.ModelExecute, "haiku")
	}
	if cfg.ModelReview != "haiku" {
		t.Errorf("ModelReview = %q, want %q", cfg.ModelReview, "haiku")
	}
	if cfg.AlwaysExtract {
		t.Error("AlwaysExtract = true, want false")
	}
	if cfg.SerenaSyncEnabled {
		t.Error("SerenaSyncEnabled = true, want false (CLI override)")
	}

	// Config-only fields (no CLI flags) must retain config file values
	if cfg.ClaudeCommand != "custom-claude" {
		t.Errorf("ClaudeCommand = %q, want %q (config-only, not CLI-overridable)", cfg.ClaudeCommand, "custom-claude")
	}
	if cfg.ReviewMinSeverity != "HIGH" {
		t.Errorf("ReviewMinSeverity = %q, want %q (config-only)", cfg.ReviewMinSeverity, "HIGH")
	}
	if cfg.SerenaEnabled {
		t.Error("SerenaEnabled = true, want false (config-only, set to false in config)")
	}
	if cfg.LearningsBudget != 500 {
		t.Errorf("LearningsBudget = %d, want 500 (config-only)", cfg.LearningsBudget)
	}
	if cfg.LogDir != "/custom/logs" {
		t.Errorf("LogDir = %q, want %q (config-only)", cfg.LogDir, "/custom/logs")
	}
	if cfg.SerenaSyncMaxTurns != 10 {
		t.Errorf("SerenaSyncMaxTurns = %d, want 10 (config-only)", cfg.SerenaSyncMaxTurns)
	}
	if cfg.SerenaSyncTrigger != "run" {
		t.Errorf("SerenaSyncTrigger = %q, want %q (config-only)", cfg.SerenaSyncTrigger, "run")
	}
}

// --- Story 1.5: ResolvePath tests ---

// writeFile creates a file at the given path with the specified content,
// creating parent directories as needed.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestConfig_ResolvePath(t *testing.T) {
	embedded := []byte("embedded content")

	tests := []struct {
		name           string
		setup          func(t *testing.T, projectDir, homeDir string)
		clearHome      bool // true = clear HOME/USERPROFILE so UserHomeDir fails
		embedded       []byte
		resolveName    string
		wantContent    string
		wantSource     string
		wantErr        bool
		wantErrContain string // substring that error message must contain
	}{
		{
			name: "project level found",
			setup: func(t *testing.T, projectDir, homeDir string) {
				writeFile(t, filepath.Join(projectDir, ".ralph", "agents", "quality.md"), "project content")
			},
			resolveName: "agents/quality.md",
			wantContent: "project content",
			wantSource:  "project",
		},
		{
			name: "global level fallback",
			setup: func(t *testing.T, projectDir, homeDir string) {
				writeFile(t, filepath.Join(homeDir, ".config", "ralph", "agents", "quality.md"), "global content")
			},
			resolveName: "agents/quality.md",
			wantContent: "global content",
			wantSource:  "global",
		},
		{
			name:        "embedded fallback",
			setup:       func(t *testing.T, projectDir, homeDir string) {},
			embedded:    embedded,
			resolveName: "agents/quality.md",
			wantContent: "embedded content",
			wantSource:  "embedded",
		},
		{
			name: "project priority over global",
			setup: func(t *testing.T, projectDir, homeDir string) {
				writeFile(t, filepath.Join(projectDir, ".ralph", "agents", "quality.md"), "project wins")
				writeFile(t, filepath.Join(homeDir, ".config", "ralph", "agents", "quality.md"), "global loses")
			},
			resolveName: "agents/quality.md",
			wantContent: "project wins",
			wantSource:  "project",
		},
		{
			name:           "no file no embedded error",
			setup:          func(t *testing.T, projectDir, homeDir string) {},
			resolveName:    "agents/missing.md",
			wantErr:        true,
			wantErrContain: "config: resolve",
		},
		{
			name:           "empty embedded error",
			setup:          func(t *testing.T, projectDir, homeDir string) {},
			embedded:       []byte{},
			resolveName:    "agents/quality.md",
			wantErr:        true,
			wantErrContain: "config: resolve",
		},
		{
			name: "flat name without subdirectory",
			setup: func(t *testing.T, projectDir, homeDir string) {
				writeFile(t, filepath.Join(projectDir, ".ralph", "quality.md"), "flat content")
			},
			resolveName: "quality.md",
			wantContent: "flat content",
			wantSource:  "project",
		},
		{
			name: "UserHomeDir failure skips global uses embedded",
			setup: func(t *testing.T, projectDir, homeDir string) {
				// Global file exists but HOME/USERPROFILE cleared so UserHomeDir fails
				writeFile(t, filepath.Join(homeDir, ".config", "ralph", "agents", "quality.md"), "global content")
			},
			clearHome:   true,
			embedded:    embedded,
			resolveName: "agents/quality.md",
			wantContent: "embedded content",
			wantSource:  "embedded",
		},
		{
			name: "UserHomeDir failure no embedded error",
			setup: func(t *testing.T, projectDir, homeDir string) {
				// No project file, HOME cleared so global skipped, no embedded → error
			},
			clearHome:      true,
			resolveName:    "agents/quality.md",
			wantErr:        true,
			wantErrContain: "agents/quality.md",
		},
		{
			name: "unreadable project falls through to global",
			setup: func(t *testing.T, projectDir, homeDir string) {
				// Create project path as DIRECTORY so os.ReadFile fails with non-NotExist error
				if err := os.MkdirAll(filepath.Join(projectDir, ".ralph", "agents", "quality.md"), 0755); err != nil {
					t.Fatal(err)
				}
				writeFile(t, filepath.Join(homeDir, ".config", "ralph", "agents", "quality.md"), "global content")
			},
			resolveName: "agents/quality.md",
			wantContent: "global content",
			wantSource:  "global",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			projectDir := t.TempDir()
			homeDir := t.TempDir()

			if tt.clearHome {
				// Clear both HOME (Linux) and USERPROFILE (Windows) so
				// os.UserHomeDir() returns an error on all platforms.
				t.Setenv("HOME", "")
				t.Setenv("USERPROFILE", "")
				t.Setenv("HOMEDRIVE", "")
				t.Setenv("HOMEPATH", "")
			} else {
				// Set both HOME (Linux) and USERPROFILE (Windows) so
				// os.UserHomeDir() returns homeDir on all platforms.
				t.Setenv("HOME", homeDir)
				t.Setenv("USERPROFILE", homeDir)
			}

			tt.setup(t, projectDir, homeDir)

			cfg := &Config{ProjectRoot: projectDir}
			content, source, err := cfg.ResolvePath(tt.resolveName, tt.embedded)

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tt.wantErrContain != "" && !strings.Contains(err.Error(), tt.wantErrContain) {
					t.Errorf("error = %q, want containing %q", err.Error(), tt.wantErrContain)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if string(content) != tt.wantContent {
				t.Errorf("content = %q, want %q", string(content), tt.wantContent)
			}
			if source != tt.wantSource {
				t.Errorf("source = %q, want %q", source, tt.wantSource)
			}
		})
	}
}

func TestConfig_Validate_HappyPath(t *testing.T) {
	cfg := Config{
		ClaudeCommand:       "claude",
		ModelExecute:        "claude-opus-4-6",
		ModelReview:         "claude-sonnet-4-6",
		MaxTurns:            50,
		MaxIterations:       3,
		MaxReviewIterations: 3,
		ReviewMinSeverity:   "LOW",
		GatesCheckpoint:     0,
		DistillCooldown:     5,
		DistillTimeout:      600,
		LearningsBudget:     200,
		ContextWarnPct:      55,
		ContextCriticalPct:  65,
		ReviewLightMaxFiles: 5,
		ReviewLightMaxLines: 50,
		TailReplanMax:       1,
		MaxRecoveryAttempts: 3,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: unexpected error: %v", err)
	}
}

func TestConfig_Validate_Errors(t *testing.T) {
	valid := Config{
		ClaudeCommand:       "claude",
		ModelExecute:        "claude-opus-4-6",
		ModelReview:         "claude-sonnet-4-6",
		MaxTurns:            50,
		MaxIterations:       3,
		MaxReviewIterations: 3,
		ReviewMinSeverity:   "",
		GatesCheckpoint:     0,
		DistillCooldown:     5,
		DistillTimeout:      600,
		LearningsBudget:     200,
		ContextWarnPct:      55,
		ContextCriticalPct:  65,
		ReviewLightMaxFiles: 5,
		ReviewLightMaxLines: 50,
		TailReplanMax:       1,
		MaxRecoveryAttempts: 3,
	}

	tests := []struct {
		name        string
		mutate      func(*Config)
		errContains string
	}{
		{
			name:        "MaxTurns zero",
			mutate:      func(c *Config) { c.MaxTurns = 0 },
			errContains: "max_turns must be > 0",
		},
		{
			name:        "MaxTurns negative",
			mutate:      func(c *Config) { c.MaxTurns = -1 },
			errContains: "max_turns must be > 0",
		},
		{
			name:        "MaxIterations zero",
			mutate:      func(c *Config) { c.MaxIterations = 0 },
			errContains: "max_iterations must be > 0",
		},
		{
			name:        "MaxReviewIterations zero",
			mutate:      func(c *Config) { c.MaxReviewIterations = 0 },
			errContains: "max_review_iterations must be > 0",
		},
		{
			name:        "ReviewMinSeverity invalid",
			mutate:      func(c *Config) { c.ReviewMinSeverity = "CRITICAL" },
			errContains: "review_min_severity must be HIGH, MEDIUM, LOW, or empty",
		},
		{
			name:        "GatesCheckpoint negative",
			mutate:      func(c *Config) { c.GatesCheckpoint = -1 },
			errContains: "gates_checkpoint must be >= 0",
		},
		{
			name:        "DistillCooldown negative",
			mutate:      func(c *Config) { c.DistillCooldown = -1 },
			errContains: "distill_cooldown must be >= 0",
		},
		{
			name:        "DistillTimeout zero",
			mutate:      func(c *Config) { c.DistillTimeout = 0 },
			errContains: "distill_timeout must be > 0",
		},
		{
			name:        "LearningsBudget zero",
			mutate:      func(c *Config) { c.LearningsBudget = 0 },
			errContains: "learnings_budget must be > 0",
		},
		{
			name:        "StuckThreshold negative",
			mutate:      func(c *Config) { c.StuckThreshold = -1 },
			errContains: "stuck_threshold must be >= 0",
		},
		{
			name:        "SimilarityWindow negative",
			mutate:      func(c *Config) { c.SimilarityWindow = -1 },
			errContains: "similarity_window must be >= 0",
		},
		{
			name: "SimilarityWarn zero when enabled",
			mutate: func(c *Config) {
				c.SimilarityWindow = 3
				c.SimilarityWarn = 0.0
				c.SimilarityHard = 0.95
			},
			errContains: "similarity_warn must be in (0.0, 1.0)",
		},
		{
			name: "SimilarityWarn one when enabled",
			mutate: func(c *Config) {
				c.SimilarityWindow = 3
				c.SimilarityWarn = 1.0
				c.SimilarityHard = 0.95
			},
			errContains: "similarity_warn must be in (0.0, 1.0)",
		},
		{
			name: "SimilarityHard zero when enabled",
			mutate: func(c *Config) {
				c.SimilarityWindow = 3
				c.SimilarityWarn = 0.5
				c.SimilarityHard = 0.0
			},
			errContains: "similarity_hard must be in (0.0, 1.0)",
		},
		{
			name: "SimilarityHard one when enabled",
			mutate: func(c *Config) {
				c.SimilarityWindow = 3
				c.SimilarityWarn = 0.5
				c.SimilarityHard = 1.0
			},
			errContains: "similarity_hard must be in (0.0, 1.0)",
		},
		{
			name: "SimilarityWarn >= SimilarityHard",
			mutate: func(c *Config) {
				c.SimilarityWindow = 3
				c.SimilarityWarn = 0.95
				c.SimilarityHard = 0.85
			},
			errContains: "similarity_warn must be less than similarity_hard",
		},
		{
			name: "SimilarityWarn == SimilarityHard",
			mutate: func(c *Config) {
				c.SimilarityWindow = 3
				c.SimilarityWarn = 0.85
				c.SimilarityHard = 0.85
			},
			errContains: "similarity_warn must be less than similarity_hard",
		},
		{
			name:        "BudgetMaxUSD negative",
			mutate:      func(c *Config) { c.BudgetMaxUSD = -1.0 },
			errContains: "budget_max_usd must be >= 0",
		},
		{
			name: "BudgetWarnPct zero when budget enabled",
			mutate: func(c *Config) {
				c.BudgetMaxUSD = 10.0
				c.BudgetWarnPct = 0
			},
			errContains: "budget_warn_pct must be 1-99",
		},
		{
			name: "BudgetWarnPct 100 when budget enabled",
			mutate: func(c *Config) {
				c.BudgetMaxUSD = 10.0
				c.BudgetWarnPct = 100
			},
			errContains: "budget_warn_pct must be 1-99",
		},
		{
			name:        "ContextWarnPct zero",
			mutate:      func(c *Config) { c.ContextWarnPct = 0 },
			errContains: "context_warn_pct must be 1-99, got 0",
		},
		{
			name:        "ContextWarnPct 100",
			mutate:      func(c *Config) { c.ContextWarnPct = 100 },
			errContains: "context_warn_pct must be 1-99, got 100",
		},
		{
			name:        "ContextCriticalPct zero",
			mutate:      func(c *Config) { c.ContextCriticalPct = 0 },
			errContains: "context_critical_pct must be 1-99, got 0",
		},
		{
			name:        "ContextCriticalPct 100",
			mutate:      func(c *Config) { c.ContextCriticalPct = 100 },
			errContains: "context_critical_pct must be 1-99, got 100",
		},
		{
			name: "ContextCriticalPct less than ContextWarnPct",
			mutate: func(c *Config) {
				c.ContextWarnPct = 65
				c.ContextCriticalPct = 55
			},
			errContains: "context_critical_pct (55) must be > context_warn_pct (65)",
		},
		{
			name: "ContextCriticalPct equal to ContextWarnPct",
			mutate: func(c *Config) {
				c.ContextWarnPct = 55
				c.ContextCriticalPct = 55
			},
			errContains: "context_critical_pct (55) must be > context_warn_pct (55)",
		},
		{
			name:        "SerenaSyncTrigger invalid",
			mutate:      func(c *Config) { c.SerenaSyncTrigger = "invalid" },
			errContains: `invalid serena_sync_trigger "invalid"`,
		},
		{
			name:        "ClaudeCommand empty",
			mutate:      func(c *Config) { c.ClaudeCommand = "" },
			errContains: "claude_command must not be empty",
		},
		{
			name:        "ModelExecute empty",
			mutate:      func(c *Config) { c.ModelExecute = "" },
			errContains: "model_execute must not be empty",
		},
		{
			name:        "ModelReview empty",
			mutate:      func(c *Config) { c.ModelReview = "" },
			errContains: "model_review must not be empty",
		},
		{
			name:        "ReviewLightMaxFiles zero",
			mutate:      func(c *Config) { c.ReviewLightMaxFiles = 0 },
			errContains: "review_light_max_files must be > 0",
		},
		{
			name:        "ReviewLightMaxFiles negative",
			mutate:      func(c *Config) { c.ReviewLightMaxFiles = -1 },
			errContains: "review_light_max_files must be > 0",
		},
		{
			name:        "ReviewLightMaxLines zero",
			mutate:      func(c *Config) { c.ReviewLightMaxLines = 0 },
			errContains: "review_light_max_lines must be > 0",
		},
		{
			name:        "ReviewLightMaxLines negative",
			mutate:      func(c *Config) { c.ReviewLightMaxLines = -1 },
			errContains: "review_light_max_lines must be > 0",
		},
		{
			name:        "FindingsChunkSize one",
			mutate:      func(c *Config) { c.FindingsChunkSize = 1 },
			errContains: "findings_chunk_size must be 0 (disabled) or >= 2, got 1",
		},
		{
			name:        "FindingsChunkSize negative",
			mutate:      func(c *Config) { c.FindingsChunkSize = -1 },
			errContains: "findings_chunk_size must be >= 0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := valid // copy
			tt.mutate(&cfg)
			err := cfg.Validate()
			if err == nil {
				t.Fatal("Validate: expected error, got nil")
			}
			if !strings.Contains(err.Error(), "config: validate:") {
				t.Errorf("error = %q, want containing %q", err.Error(), "config: validate:")
			}
			if !strings.Contains(err.Error(), tt.errContains) {
				t.Errorf("error = %q, want containing %q", err.Error(), tt.errContains)
			}
		})
	}
}

// --- Story 30-3 (R-1) config tests ---

// TestConfig_Defaults_R1 verifies that defaults.yaml provides the documented
// R-1 defaults (95.0% threshold, 1 retry).
func TestConfig_Defaults_R1(t *testing.T) {
	cfg := defaultConfig()
	if cfg.HighFillPctThreshold != DefaultHighFillPctThreshold {
		t.Errorf("HighFillPctThreshold = %.2f, want %.2f", cfg.HighFillPctThreshold, DefaultHighFillPctThreshold)
	}
	if cfg.HighFillPctRetryLimit != DefaultHighFillPctRetryLimit {
		t.Errorf("HighFillPctRetryLimit = %d, want %d", cfg.HighFillPctRetryLimit, DefaultHighFillPctRetryLimit)
	}
	// Sanity: defaults are usable (constants reflect the percentage convention).
	if DefaultHighFillPctThreshold != 95.0 {
		t.Errorf("DefaultHighFillPctThreshold = %.2f, want 95.0 (percent convention per Story 30-3)", DefaultHighFillPctThreshold)
	}
	if DefaultHighFillPctRetryLimit != 1 {
		t.Errorf("DefaultHighFillPctRetryLimit = %d, want 1", DefaultHighFillPctRetryLimit)
	}
}

// TestConfig_Validate_R1Limits is a table-driven test for AC-20 covering all
// boundary cases of HighFillPctThreshold and HighFillPctRetryLimit.
func TestConfig_Validate_R1Limits(t *testing.T) {
	base := Config{
		ClaudeCommand:         "claude",
		ModelExecute:          "claude-opus-4-6",
		ModelReview:           "claude-sonnet-4-6",
		MaxTurns:              50,
		MaxIterations:         3,
		MaxReviewIterations:   3,
		ReviewMinSeverity:     "",
		GatesCheckpoint:       0,
		DistillCooldown:       5,
		DistillTimeout:        600,
		LearningsBudget:       200,
		ContextWarnPct:        55,
		ContextCriticalPct:    65,
		ReviewLightMaxFiles:   5,
		ReviewLightMaxLines:   50,
		TailReplanMax:         1,
		MaxRecoveryAttempts:   3,
		HighFillPctThreshold:  DefaultHighFillPctThreshold,
		HighFillPctRetryLimit: DefaultHighFillPctRetryLimit,
	}

	tests := []struct {
		name        string
		mutate      func(*Config)
		wantErr     bool
		errContains string
	}{
		{"valid_default", func(c *Config) {}, false, ""},
		{"threshold_zero", func(c *Config) { c.HighFillPctThreshold = 0.0 }, false, ""},
		{"threshold_at_max", func(c *Config) { c.HighFillPctThreshold = 200.0 }, false, ""},
		{"threshold_negative", func(c *Config) { c.HighFillPctThreshold = -1.0 }, true, "high_fill_pct_threshold must be in [0, 200]"},
		{"threshold_too_high", func(c *Config) { c.HighFillPctThreshold = 250.0 }, true, "high_fill_pct_threshold must be in [0, 200]"},
		{"retry_limit_zero", func(c *Config) { c.HighFillPctRetryLimit = 0 }, false, ""},
		{"retry_limit_negative", func(c *Config) { c.HighFillPctRetryLimit = -1 }, true, "high_fill_pct_retry_limit must be >= 0"},
		{"retry_limit_high", func(c *Config) { c.HighFillPctRetryLimit = 100 }, false, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := base
			tt.mutate(&cfg)
			err := cfg.Validate()
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if !strings.Contains(err.Error(), "config: validate:") {
					t.Errorf("error = %q, want prefix %q", err.Error(), "config: validate:")
				}
				if !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("error = %q, want containing %q", err.Error(), tt.errContains)
				}
			} else {
				if err != nil {
					t.Errorf("expected no error, got %v", err)
				}
			}
		})
	}
}

// --- Story 29-5 (E-2c) config tests ---

// TestConfig_Defaults_E2c verifies that defaults.yaml provides the documented
// E-2c default (1 fallback session per task).
func TestConfig_Defaults_E2c(t *testing.T) {
	cfg := defaultConfig()
	if cfg.EnvFallbackCallLimit != DefaultEnvFallbackCallLimit {
		t.Errorf("EnvFallbackCallLimit = %d, want %d", cfg.EnvFallbackCallLimit, DefaultEnvFallbackCallLimit)
	}
	if DefaultEnvFallbackCallLimit != 1 {
		t.Errorf("DefaultEnvFallbackCallLimit = %d, want 1 (Story 29-5)", DefaultEnvFallbackCallLimit)
	}
}

// TestConfig_Validate_EnvFallbackCallLimit covers all boundary cases of the
// new Story 29-5 limit.
func TestConfig_Validate_EnvFallbackCallLimit(t *testing.T) {
	base := Config{
		ClaudeCommand:         "claude",
		ModelExecute:          "claude-opus-4-6",
		ModelReview:           "claude-sonnet-4-6",
		MaxTurns:              50,
		MaxIterations:         3,
		MaxReviewIterations:   3,
		ReviewMinSeverity:     "",
		GatesCheckpoint:       0,
		DistillCooldown:       5,
		DistillTimeout:        600,
		LearningsBudget:       200,
		ContextWarnPct:        55,
		ContextCriticalPct:    65,
		ReviewLightMaxFiles:   5,
		ReviewLightMaxLines:   50,
		TailReplanMax:         1,
		MaxRecoveryAttempts:   3,
		HighFillPctThreshold:  DefaultHighFillPctThreshold,
		HighFillPctRetryLimit: DefaultHighFillPctRetryLimit,
		EnvFallbackCallLimit:  DefaultEnvFallbackCallLimit,
	}

	tests := []struct {
		name        string
		mutate      func(*Config)
		wantErr     bool
		errContains string
	}{
		{"valid_default", func(c *Config) {}, false, ""},
		{"limit_zero", func(c *Config) { c.EnvFallbackCallLimit = 0 }, false, ""},
		{"limit_high", func(c *Config) { c.EnvFallbackCallLimit = 1000 }, false, ""},
		{"limit_negative", func(c *Config) { c.EnvFallbackCallLimit = -1 }, true, "env_fallback_call_limit must be >= 0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := base
			tt.mutate(&cfg)
			err := cfg.Validate()
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("error = %q, want containing %q", err.Error(), tt.errContains)
				}
			} else {
				if err != nil {
					t.Errorf("expected no error, got %v", err)
				}
			}
		})
	}
}

func TestConfig_Validate_SimilarityDisabledSkipsThresholdValidation(t *testing.T) {
	cfg := Config{
		ClaudeCommand:       "claude",
		ModelExecute:        "claude-opus-4-6",
		ModelReview:         "claude-sonnet-4-6",
		MaxTurns:            1,
		MaxIterations:       1,
		MaxReviewIterations: 1,
		DistillTimeout:      60,
		LearningsBudget:     100,
		SimilarityWindow:    0,    // disabled
		SimilarityWarn:      0.0,  // would be invalid if enabled
		SimilarityHard:      -1.0, // would be invalid if enabled
		ContextWarnPct:      55,
		ContextCriticalPct:  65,
		ReviewLightMaxFiles: 5,
		ReviewLightMaxLines: 50,
		TailReplanMax:       1,
		MaxRecoveryAttempts: 3,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: similarity disabled should skip threshold validation, got: %v", err)
	}
}

func TestConfig_Validate_SimilarityEnabledValid(t *testing.T) {
	cfg := Config{
		ClaudeCommand:       "claude",
		ModelExecute:        "claude-opus-4-6",
		ModelReview:         "claude-sonnet-4-6",
		MaxTurns:            1,
		MaxIterations:       1,
		MaxReviewIterations: 1,
		DistillTimeout:      60,
		LearningsBudget:     100,
		SimilarityWindow:    3,
		SimilarityWarn:      0.85,
		SimilarityHard:      0.95,
		ContextWarnPct:      55,
		ContextCriticalPct:  65,
		ReviewLightMaxFiles: 5,
		ReviewLightMaxLines: 50,
		TailReplanMax:       1,
		MaxRecoveryAttempts: 3,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: valid similarity config should pass, got: %v", err)
	}
}

func TestConfig_Validate_EmptySeverity(t *testing.T) {
	cfg := Config{
		ClaudeCommand:       "claude",
		ModelExecute:        "claude-opus-4-6",
		ModelReview:         "claude-sonnet-4-6",
		MaxTurns:            1,
		MaxIterations:       1,
		MaxReviewIterations: 1,
		ReviewMinSeverity:   "",
		GatesCheckpoint:     0,
		DistillCooldown:     0,
		DistillTimeout:      60,
		LearningsBudget:     100,
		ContextWarnPct:      55,
		ContextCriticalPct:  65,
		ReviewLightMaxFiles: 5,
		ReviewLightMaxLines: 50,
		TailReplanMax:       1,
		MaxRecoveryAttempts: 3,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: empty severity should be valid, got: %v", err)
	}
}

// TestConfig_Validate_SerenaSyncTrigger covers AC#3: valid/invalid trigger values.
func TestConfig_Validate_SerenaSyncTrigger(t *testing.T) {
	base := Config{
		ClaudeCommand:       "claude",
		ModelExecute:        "claude-opus-4-6",
		ModelReview:         "claude-sonnet-4-6",
		MaxTurns:            50,
		MaxIterations:       3,
		MaxReviewIterations: 3,
		DistillCooldown:     5,
		DistillTimeout:      600,
		LearningsBudget:     200,
		ContextWarnPct:      55,
		ContextCriticalPct:  65,
		SerenaSyncMaxTurns:  5,
		ReviewLightMaxFiles: 5,
		ReviewLightMaxLines: 50,
		TailReplanMax:       1,
		MaxRecoveryAttempts: 3,
	}

	tests := []struct {
		name    string
		trigger string
		wantErr bool
		errMsg  string
	}{
		{"task valid", "task", false, ""},
		{"run valid", "run", false, ""},
		{"empty valid", "", false, ""},
		{"invalid value", "invalid", true, `config: validate: invalid serena_sync_trigger "invalid" (must be "run" or "task")`},
		{"unknown value", "hourly", true, `config: validate: invalid serena_sync_trigger "hourly" (must be "run" or "task")`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := base
			cfg.SerenaSyncTrigger = tt.trigger
			err := cfg.Validate()
			if tt.wantErr {
				if err == nil {
					t.Fatal("Validate: expected error, got nil")
				}
				if !strings.Contains(err.Error(), tt.errMsg) {
					t.Errorf("error = %q, want containing %q", err.Error(), tt.errMsg)
				}
			} else {
				if err != nil {
					t.Errorf("Validate: unexpected error: %v", err)
				}
			}
		})
	}
}

// TestConfig_Validate_SerenaSyncMaxTurns covers AC#4: max turns correction behavior.
func TestConfig_Validate_SerenaSyncMaxTurns(t *testing.T) {
	base := Config{
		ClaudeCommand:       "claude",
		ModelExecute:        "claude-opus-4-6",
		ModelReview:         "claude-sonnet-4-6",
		MaxTurns:            50,
		MaxIterations:       3,
		MaxReviewIterations: 3,
		DistillCooldown:     5,
		DistillTimeout:      600,
		LearningsBudget:     200,
		ContextWarnPct:      55,
		ContextCriticalPct:  65,
		SerenaSyncTrigger:   "task",
		ReviewLightMaxFiles: 5,
		ReviewLightMaxLines: 50,
		TailReplanMax:       1,
		MaxRecoveryAttempts: 3,
	}

	tests := []struct {
		name     string
		maxTurns int
		want     int
	}{
		{"zero corrected to 5", 0, 5},
		{"negative corrected to 5", -10, 5},
		{"one stays 1", 1, 1},
		{"five stays 5", 5, 5},
		{"hundred stays 100", 100, 100},
		{"beyond range stays 200", 200, 200},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := base
			cfg.SerenaSyncMaxTurns = tt.maxTurns
			err := cfg.Validate()
			if err != nil {
				t.Fatalf("Validate: unexpected error: %v", err)
			}
			if cfg.SerenaSyncMaxTurns != tt.want {
				t.Errorf("SerenaSyncMaxTurns = %d, want %d", cfg.SerenaSyncMaxTurns, tt.want)
			}
		})
	}
}

// TestConfig_Load_SerenaSyncFields covers AC#5: round-trip with/without serena_sync fields.
func TestConfig_Load_SerenaSyncFields(t *testing.T) {
	t.Run("all fields from YAML", func(t *testing.T) {
		dir := t.TempDir()
		writeConfigYAML(t, dir, `serena_sync_enabled: true
serena_sync_max_turns: 10
serena_sync_trigger: "run"
`)
		t.Chdir(dir)

		cfg, err := Load(CLIFlags{})
		if err != nil {
			t.Fatalf("Load: unexpected error: %v", err)
		}
		if !cfg.SerenaSyncEnabled {
			t.Error("SerenaSyncEnabled = false, want true")
		}
		if cfg.SerenaSyncMaxTurns != 10 {
			t.Errorf("SerenaSyncMaxTurns = %d, want 10", cfg.SerenaSyncMaxTurns)
		}
		if cfg.SerenaSyncTrigger != "run" {
			t.Errorf("SerenaSyncTrigger = %q, want %q", cfg.SerenaSyncTrigger, "run")
		}
	})

	t.Run("defaults when absent", func(t *testing.T) {
		dir := t.TempDir()
		writeConfigYAML(t, dir, "max_turns: 50\n")
		t.Chdir(dir)

		cfg, err := Load(CLIFlags{})
		if err != nil {
			t.Fatalf("Load: unexpected error: %v", err)
		}
		if cfg.SerenaSyncEnabled {
			t.Error("SerenaSyncEnabled = true, want false (default)")
		}
		if cfg.SerenaSyncMaxTurns != 5 {
			t.Errorf("SerenaSyncMaxTurns = %d, want 5 (default)", cfg.SerenaSyncMaxTurns)
		}
		if cfg.SerenaSyncTrigger != "task" {
			t.Errorf("SerenaSyncTrigger = %q, want %q (default)", cfg.SerenaSyncTrigger, "task")
		}
	})
}

// TestConfig_ApplyCLIFlags_SerenaSyncEnabled covers AC#2: CLI override for SerenaSyncEnabled.
func TestConfig_ApplyCLIFlags_SerenaSyncEnabled(t *testing.T) {
	tests := []struct {
		name       string
		configVal  bool
		cliVal     *bool
		wantResult bool
	}{
		{"CLI true overrides config false", false, boolPtr(true), true},
		{"CLI false overrides config true", true, boolPtr(false), false},
		{"CLI nil keeps config value", true, nil, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			yaml := "serena_sync_enabled: " + fmt.Sprintf("%t", tt.configVal) + "\n"
			writeConfigYAML(t, dir, yaml)
			t.Chdir(dir)

			cfg, err := Load(CLIFlags{SerenaSyncEnabled: tt.cliVal})
			if err != nil {
				t.Fatalf("Load: unexpected error: %v", err)
			}
			if cfg.SerenaSyncEnabled != tt.wantResult {
				t.Errorf("SerenaSyncEnabled = %v, want %v", cfg.SerenaSyncEnabled, tt.wantResult)
			}
		})
	}
}

func TestConfig_Load_PlanFieldsDefaults(t *testing.T) {
	dir := t.TempDir()
	// Config without any plan fields — defaults should apply
	writeConfigYAML(t, dir, "max_turns: 10\n")
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.PlanOutputPath != "docs/sprint-tasks.md" {
		t.Errorf("PlanOutputPath = %q, want %q", cfg.PlanOutputPath, "docs/sprint-tasks.md")
	}
	if cfg.PlanMaxRetries != 1 {
		t.Errorf("PlanMaxRetries = %d, want 1", cfg.PlanMaxRetries)
	}
	if cfg.PlanMode != "auto" {
		t.Errorf("PlanMode = %q, want %q", cfg.PlanMode, "auto")
	}
	if cfg.PlanMerge {
		t.Error("PlanMerge = true, want false")
	}
	if cfg.PlanInputs != nil {
		t.Errorf("PlanInputs = %v, want nil", cfg.PlanInputs)
	}
	if !cfg.PlanValidationEnabled {
		t.Error("PlanValidationEnabled = false, want true (default)")
	}
	if cfg.PlanReasoningGenerate != DefaultPlanReasoningGenerate {
		t.Errorf("PlanReasoningGenerate = %q, want %q", cfg.PlanReasoningGenerate, DefaultPlanReasoningGenerate)
	}
	if cfg.PlanReasoningReview != DefaultPlanReasoningReview {
		t.Errorf("PlanReasoningReview = %q, want %q", cfg.PlanReasoningReview, DefaultPlanReasoningReview)
	}
	if cfg.PlanContextBudget != DefaultPlanContextBudget {
		t.Errorf("PlanContextBudget = %d, want %d", cfg.PlanContextBudget, DefaultPlanContextBudget)
	}
	if cfg.PlanMetricsOutput != DefaultPlanMetricsOutput {
		t.Errorf("PlanMetricsOutput = %q, want %q", cfg.PlanMetricsOutput, DefaultPlanMetricsOutput)
	}
	if !cfg.PlanInterleaved {
		t.Error("PlanInterleaved = false, want true (default from defaults.yaml)")
	}
	if cfg.PlanNoInteractive {
		t.Error("PlanNoInteractive = true, want false (zero-value default)")
	}
	if !cfg.PlanKnowledgeBridgeEnabled {
		t.Error("PlanKnowledgeBridgeEnabled = false, want true (default from defaults.yaml)")
	}
}

func TestConfig_Load_PlanFieldsFromYAML(t *testing.T) {
	dir := t.TempDir()
	writeConfigYAML(t, dir, `max_turns: 10
plan_inputs:
  - file: "requirements.md"
    role: "requirements"
plan_output_path: "custom/tasks.md"
plan_max_retries: 2
plan_merge: true
plan_mode: "single"
plan_validation_enabled: false
plan_reasoning_generate: "high"
plan_reasoning_review: "high"
plan_interleaved: true
plan_context_budget: 5000
plan_metrics_output: "my-metrics.jsonl"
plan_no_interactive: true
`)
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(cfg.PlanInputs) != 1 {
		t.Fatalf("PlanInputs len = %d, want 1", len(cfg.PlanInputs))
	}
	if cfg.PlanInputs[0].File != "requirements.md" {
		t.Errorf("PlanInputs[0].File = %q, want %q", cfg.PlanInputs[0].File, "requirements.md")
	}
	if cfg.PlanInputs[0].Role != "requirements" {
		t.Errorf("PlanInputs[0].Role = %q, want %q", cfg.PlanInputs[0].Role, "requirements")
	}
	if cfg.PlanOutputPath != "custom/tasks.md" {
		t.Errorf("PlanOutputPath = %q, want %q", cfg.PlanOutputPath, "custom/tasks.md")
	}
	if cfg.PlanMaxRetries != 2 {
		t.Errorf("PlanMaxRetries = %d, want 2", cfg.PlanMaxRetries)
	}
	if !cfg.PlanMerge {
		t.Error("PlanMerge = false, want true")
	}
	if cfg.PlanMode != "single" {
		t.Errorf("PlanMode = %q, want %q", cfg.PlanMode, "single")
	}
	if cfg.PlanValidationEnabled {
		t.Error("PlanValidationEnabled = true, want false (explicitly set)")
	}
	if cfg.PlanReasoningGenerate != "high" {
		t.Errorf("PlanReasoningGenerate = %q, want %q", cfg.PlanReasoningGenerate, "high")
	}
	if cfg.PlanReasoningReview != "high" {
		t.Errorf("PlanReasoningReview = %q, want %q", cfg.PlanReasoningReview, "high")
	}
	if !cfg.PlanInterleaved {
		t.Error("PlanInterleaved = false, want true")
	}
	if cfg.PlanContextBudget != 5000 {
		t.Errorf("PlanContextBudget = %d, want 5000", cfg.PlanContextBudget)
	}
	if cfg.PlanMetricsOutput != "my-metrics.jsonl" {
		t.Errorf("PlanMetricsOutput = %q, want %q", cfg.PlanMetricsOutput, "my-metrics.jsonl")
	}
	if !cfg.PlanNoInteractive {
		t.Error("PlanNoInteractive = false, want true")
	}
}

// --- v3-1-4: Exported constant value tests ---

func TestDefaultPlanValidationEnabled_Value(t *testing.T) {
	if DefaultPlanValidationEnabled != true {
		t.Errorf("DefaultPlanValidationEnabled = %v, want true", DefaultPlanValidationEnabled)
	}
}

func TestDefaultPlanReasoningGenerate_Value(t *testing.T) {
	if DefaultPlanReasoningGenerate != "xhigh" {
		t.Errorf("DefaultPlanReasoningGenerate = %q, want %q", DefaultPlanReasoningGenerate, "xhigh")
	}
}

func TestDefaultPlanReasoningReview_Value(t *testing.T) {
	if DefaultPlanReasoningReview != "xhigh" {
		t.Errorf("DefaultPlanReasoningReview = %q, want %q", DefaultPlanReasoningReview, "xhigh")
	}
}

func TestDefaultPlanContextBudget_Value(t *testing.T) {
	if DefaultPlanContextBudget != 2000 {
		t.Errorf("DefaultPlanContextBudget = %d, want 2000", DefaultPlanContextBudget)
	}
}

func TestDefaultPlanMetricsOutput_Value(t *testing.T) {
	if DefaultPlanMetricsOutput != "plan-metrics.jsonl" {
		t.Errorf("DefaultPlanMetricsOutput = %q, want %q", DefaultPlanMetricsOutput, "plan-metrics.jsonl")
	}
}

func TestDefaultPlanMaxRetries_Value(t *testing.T) {
	if DefaultPlanMaxRetries != 1 {
		t.Errorf("DefaultPlanMaxRetries = %d, want 1", DefaultPlanMaxRetries)
	}
}

// --- v3-1-4: Validation tests ---

func TestConfig_Validate_PlanReasoningInvalid(t *testing.T) {
	tests := []struct {
		name  string
		field string
		value string
	}{
		{"generate invalid", "plan_reasoning_generate", "invalid"},
		{"generate low", "plan_reasoning_generate", "low"},
		{"generate medium", "plan_reasoning_generate", "medium"},
		{"review invalid", "plan_reasoning_review", "invalid"},
		{"review low", "plan_reasoning_review", "low"},
		{"review medium", "plan_reasoning_review", "medium"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeConfigYAML(t, dir, tt.field+": "+tt.value+"\n")
			t.Chdir(dir)

			_, err := Load(CLIFlags{})
			if err == nil {
				t.Fatalf("expected validation error for %s=%q, got nil", tt.field, tt.value)
			}
			wantMsg := "config: validate: " + tt.field + " must be"
			if !strings.Contains(err.Error(), wantMsg) {
				t.Errorf("error = %q, want containing %q", err.Error(), wantMsg)
			}
		})
	}
}

func TestConfig_Validate_PlanReasoningValid(t *testing.T) {
	tests := []struct {
		name     string
		generate string
		review   string
	}{
		{"both xhigh", "xhigh", "xhigh"},
		{"both high", "high", "high"},
		{"generate high review xhigh", "high", "xhigh"},
		{"both empty uses defaults", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			yaml := ""
			if tt.generate != "" {
				yaml += "plan_reasoning_generate: " + tt.generate + "\n"
			}
			if tt.review != "" {
				yaml += "plan_reasoning_review: " + tt.review + "\n"
			}
			writeConfigYAML(t, dir, yaml)
			t.Chdir(dir)

			_, err := Load(CLIFlags{})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestConfig_Validate_PlanContextBudgetInterleaved(t *testing.T) {
	// Test Validate() directly: PlanInterleaved=true with PlanContextBudget=0
	// (bypassing Load/applyPlanDefaults which would set default budget).
	cfg := defaultConfig()
	cfg.PlanInterleaved = true
	cfg.PlanContextBudget = 0
	cfg.PlanReasoningGenerate = "xhigh"
	cfg.PlanReasoningReview = "xhigh"

	err := cfg.Validate()
	if err == nil {
		t.Fatal("expected validation error for plan_context_budget=0 with plan_interleaved=true, got nil")
	}
	wantMsg := "config: validate: plan_context_budget must be > 0 when plan_interleaved is true"
	if !strings.Contains(err.Error(), wantMsg) {
		t.Errorf("error = %q, want containing %q", err.Error(), wantMsg)
	}
}

func TestConfig_Validate_PlanContextBudgetNonInterleaved(t *testing.T) {
	// Test Validate() directly: PlanInterleaved=false with PlanContextBudget=0 → OK.
	cfg := defaultConfig()
	cfg.PlanInterleaved = false
	cfg.PlanContextBudget = 0
	cfg.PlanReasoningGenerate = "xhigh"
	cfg.PlanReasoningReview = "xhigh"

	err := cfg.Validate()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestLoad_V1YamlBackwardCompat verifies a v1 yaml (no plan_ fields) loads with defaults (AC-7.1.3).
func TestLoad_V1YamlBackwardCompat(t *testing.T) {
	dir := t.TempDir()
	// Minimal v1 .ralph.yaml: only claude_command, no plan_ fields.
	yamlContent := "claude_command: claude\nproject_root: " + dir + "\n"
	yamlPath := filepath.Join(dir, ".ralph.yaml")
	if err := os.WriteFile(yamlPath, []byte(yamlContent), 0644); err != nil {
		t.Fatalf("write .ralph.yaml: %v", err)
	}

	// Override HOME/USERPROFILE to prevent loading user config.
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	origDir, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { os.Chdir(origDir) }) //nolint:errcheck

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("Load error: %v", err)
	}

	// Verify all v3 plan defaults are applied (AC-7.1.3).
	if cfg.PlanMaxRetries != DefaultPlanMaxRetries {
		t.Errorf("PlanMaxRetries = %d, want %d", cfg.PlanMaxRetries, DefaultPlanMaxRetries)
	}
	if cfg.PlanReasoningGenerate != DefaultPlanReasoningGenerate {
		t.Errorf("PlanReasoningGenerate = %q, want %q", cfg.PlanReasoningGenerate, DefaultPlanReasoningGenerate)
	}
	if cfg.PlanReasoningReview != DefaultPlanReasoningReview {
		t.Errorf("PlanReasoningReview = %q, want %q", cfg.PlanReasoningReview, DefaultPlanReasoningReview)
	}
	if cfg.PlanContextBudget != DefaultPlanContextBudget {
		t.Errorf("PlanContextBudget = %d, want %d", cfg.PlanContextBudget, DefaultPlanContextBudget)
	}
	if cfg.PlanMode != "auto" {
		t.Errorf("PlanMode = %q, want %q", cfg.PlanMode, "auto")
	}
}

// --- Story 22.1: Escalation Config Fields ---

// TestEscalationDefaults_Values verifies all 7 exported escalation default constants (AC-2).
func TestEscalationDefaults_Values(t *testing.T) {
	tests := []struct {
		name string
		got  any
		want any
	}{
		{"DefaultMinProgressTurns", DefaultMinProgressTurns, 3},
		{"DefaultDiagnosticModel", DefaultDiagnosticModel, "claude-haiku-4-5"},
		{"DefaultRewriteModel", DefaultRewriteModel, "claude-haiku-4-5"},
		{"DefaultRegenModel", DefaultRegenModel, "claude-sonnet-4-6"},
		{"DefaultTailReplanMax", DefaultTailReplanMax, 1},
		{"DefaultEscalationBudgetUSD", DefaultEscalationBudgetUSD, 2.0},
		{"DefaultVerifyOutputMax", DefaultVerifyOutputMax, 2000},
		{"DefaultMaxDecomposeDepth", DefaultMaxDecomposeDepth, 3},
		{"DefaultDecomposeBranchFactor", DefaultDecomposeBranchFactor, 4},
		// Story 31-1 (Epic 31): economic-budget bound on diagnostic recovery actions per task.
		{"DefaultMaxRecoveryAttempts", DefaultMaxRecoveryAttempts, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Errorf("%s = %v, want %v", tt.name, tt.got, tt.want)
			}
		})
	}
}

// TestConfig_ApplyEscalationDefaults_ZeroValues verifies zero-values get defaults applied (AC-3).
func TestConfig_ApplyEscalationDefaults_ZeroValues(t *testing.T) {
	cfg := &Config{}
	applyEscalationDefaults(cfg)

	if cfg.MinProgressTurns != DefaultMinProgressTurns {
		t.Errorf("MinProgressTurns = %d, want %d", cfg.MinProgressTurns, DefaultMinProgressTurns)
	}
	if cfg.DiagnosticModel != DefaultDiagnosticModel {
		t.Errorf("DiagnosticModel = %q, want %q", cfg.DiagnosticModel, DefaultDiagnosticModel)
	}
	if cfg.RewriteModel != DefaultRewriteModel {
		t.Errorf("RewriteModel = %q, want %q", cfg.RewriteModel, DefaultRewriteModel)
	}
	if cfg.RegenModel != DefaultRegenModel {
		t.Errorf("RegenModel = %q, want %q", cfg.RegenModel, DefaultRegenModel)
	}
	if cfg.TailReplanMax != DefaultTailReplanMax {
		t.Errorf("TailReplanMax = %d, want %d", cfg.TailReplanMax, DefaultTailReplanMax)
	}
	if cfg.EscalationBudgetUSD != DefaultEscalationBudgetUSD {
		t.Errorf("EscalationBudgetUSD = %f, want %f", cfg.EscalationBudgetUSD, DefaultEscalationBudgetUSD)
	}
	if cfg.VerifyCommand != "" {
		t.Errorf("VerifyCommand = %q, want empty string (no default)", cfg.VerifyCommand)
	}
	if cfg.MaxDecomposeDepth != DefaultMaxDecomposeDepth {
		t.Errorf("MaxDecomposeDepth = %d, want %d", cfg.MaxDecomposeDepth, DefaultMaxDecomposeDepth)
	}
	if cfg.DecomposeBranchFactor != DefaultDecomposeBranchFactor {
		t.Errorf("DecomposeBranchFactor = %d, want %d", cfg.DecomposeBranchFactor, DefaultDecomposeBranchFactor)
	}
	if cfg.MaxRecoveryAttempts != DefaultMaxRecoveryAttempts {
		t.Errorf("MaxRecoveryAttempts = %d, want %d", cfg.MaxRecoveryAttempts, DefaultMaxRecoveryAttempts)
	}
}

// TestConfig_ApplyEscalationDefaults_ExplicitValues verifies non-zero values are preserved (AC-3).
func TestConfig_ApplyEscalationDefaults_ExplicitValues(t *testing.T) {
	cfg := &Config{
		MinProgressTurns:      5,
		DiagnosticModel:       "custom-model",
		RewriteModel:          "custom-rewrite",
		RegenModel:            "custom-regen",
		TailReplanMax:         3,
		EscalationBudgetUSD:   10.0,
		VerifyCommand:         "go test ./...",
		MaxDecomposeDepth:     5,
		DecomposeBranchFactor: 2,
		MaxRecoveryAttempts:   7,
	}
	applyEscalationDefaults(cfg)

	if cfg.MinProgressTurns != 5 {
		t.Errorf("MinProgressTurns = %d, want 5 (preserved)", cfg.MinProgressTurns)
	}
	if cfg.DiagnosticModel != "custom-model" {
		t.Errorf("DiagnosticModel = %q, want %q (preserved)", cfg.DiagnosticModel, "custom-model")
	}
	if cfg.RewriteModel != "custom-rewrite" {
		t.Errorf("RewriteModel = %q, want %q (preserved)", cfg.RewriteModel, "custom-rewrite")
	}
	if cfg.RegenModel != "custom-regen" {
		t.Errorf("RegenModel = %q, want %q (preserved)", cfg.RegenModel, "custom-regen")
	}
	if cfg.TailReplanMax != 3 {
		t.Errorf("TailReplanMax = %d, want 3 (preserved)", cfg.TailReplanMax)
	}
	if cfg.EscalationBudgetUSD != 10.0 {
		t.Errorf("EscalationBudgetUSD = %f, want 10.0 (preserved)", cfg.EscalationBudgetUSD)
	}
	if cfg.VerifyCommand != "go test ./..." {
		t.Errorf("VerifyCommand = %q, want %q (preserved)", cfg.VerifyCommand, "go test ./...")
	}
	if cfg.MaxDecomposeDepth != 5 {
		t.Errorf("MaxDecomposeDepth = %d, want 5 (preserved)", cfg.MaxDecomposeDepth)
	}
	if cfg.DecomposeBranchFactor != 2 {
		t.Errorf("DecomposeBranchFactor = %d, want 2 (preserved)", cfg.DecomposeBranchFactor)
	}
	if cfg.MaxRecoveryAttempts != 7 {
		t.Errorf("MaxRecoveryAttempts = %d, want 7 (preserved)", cfg.MaxRecoveryAttempts)
	}
}

// TestConfig_Validate_DecomposeRange verifies range validation for depth and branching (Story D.1 AC-D1.7).
// Zero is accepted as "not set" (applyEscalationDefaults will substitute the default in Load);
// negative and > 5 values are rejected as explicit user errors.
func TestConfig_Validate_DecomposeRange(t *testing.T) {
	baseCfg := func() *Config {
		c := defaultConfig()
		applyPlanDefaults(c)
		applyEscalationDefaults(c)
		return c
	}

	tests := []struct {
		name          string
		mutate        func(*Config)
		wantErrSubstr string
	}{
		{
			name:   "MaxDecomposeDepth=0 accepted (deferred to applyEscalationDefaults)",
			mutate: func(c *Config) { c.MaxDecomposeDepth = 0 },
		},
		{
			name:          "MaxDecomposeDepth=-1 rejected",
			mutate:        func(c *Config) { c.MaxDecomposeDepth = -1 },
			wantErrSubstr: "max_decompose_depth must be in [0, 5]",
		},
		{
			name:          "MaxDecomposeDepth=6 rejected",
			mutate:        func(c *Config) { c.MaxDecomposeDepth = 6 },
			wantErrSubstr: "max_decompose_depth must be in [0, 5]",
		},
		{
			name:   "MaxDecomposeDepth=1 accepted (boundary)",
			mutate: func(c *Config) { c.MaxDecomposeDepth = 1 },
		},
		{
			name:   "MaxDecomposeDepth=5 accepted (boundary)",
			mutate: func(c *Config) { c.MaxDecomposeDepth = 5 },
		},
		{
			name:          "DecomposeBranchFactor=-1 rejected",
			mutate:        func(c *Config) { c.DecomposeBranchFactor = -1 },
			wantErrSubstr: "decompose_branch_factor must be in [0, 5]",
		},
		{
			name:          "DecomposeBranchFactor=6 rejected",
			mutate:        func(c *Config) { c.DecomposeBranchFactor = 6 },
			wantErrSubstr: "decompose_branch_factor must be in [0, 5]",
		},
		{
			name:   "DecomposeBranchFactor=5 accepted (boundary)",
			mutate: func(c *Config) { c.DecomposeBranchFactor = 5 },
		},
		{
			name:   "DecomposeBranchFactor=0 accepted (deferred)",
			mutate: func(c *Config) { c.DecomposeBranchFactor = 0 },
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := baseCfg()
			tc.mutate(cfg)
			err := cfg.Validate()
			if tc.wantErrSubstr == "" {
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("want error, got nil")
			}
			if !strings.Contains(err.Error(), tc.wantErrSubstr) {
				t.Errorf("err = %q, want contains %q", err.Error(), tc.wantErrSubstr)
			}
		})
	}
}

// TestConfig_Defaults_MaxRecoveryAttempts verifies the default is 3 in a freshly
// loaded config — covers Story 31-1 AC-18.
func TestConfig_Defaults_MaxRecoveryAttempts(t *testing.T) {
	cfg := defaultConfig()
	applyEscalationDefaults(cfg)
	if cfg.MaxRecoveryAttempts != DefaultMaxRecoveryAttempts {
		t.Errorf("MaxRecoveryAttempts = %d, want %d (default)",
			cfg.MaxRecoveryAttempts, DefaultMaxRecoveryAttempts)
	}
	if cfg.MaxRecoveryAttempts != 3 {
		t.Errorf("DefaultMaxRecoveryAttempts numeric value = %d, want 3",
			cfg.MaxRecoveryAttempts)
	}
}

// TestConfig_Validate_MaxRecoveryAttemptsLimits verifies strict range validation
// [1, 10] for the economic-budget bound on diagnostic recovery actions per task
// — covers Story 31-1 AC-20. Zero, negative, and > 10 values are rejected;
// applyEscalationDefaults substitutes DefaultMaxRecoveryAttempts before Validate
// runs in Load, so user-set zero never reaches Validate in production.
func TestConfig_Validate_MaxRecoveryAttemptsLimits(t *testing.T) {
	baseCfg := func() *Config {
		c := defaultConfig()
		applyPlanDefaults(c)
		applyEscalationDefaults(c)
		// Story 31-4: clear escalation array so Story 31-1 boundary tests on
		// MaxRecoveryAttempts (e.g. value=1) do not collide with the default
		// 2-element escalation array (which would fail
		// `len(escalation) <= MaxRecoveryAttempts` validation). Story 31-4
		// escalation length is verified independently by
		// TestConfig_Validate_DiagnosticModelEscalation.
		c.DiagnosticModelEscalation = nil
		return c
	}

	tests := []struct {
		name          string
		value         int
		wantErrSubstr string
	}{
		{"negative -1 rejected", -1, "max_recovery_attempts must be in [1, 10]"},
		{"zero rejected (strict lower bound)", 0, "max_recovery_attempts must be in [1, 10]"},
		{"one accepted (lower boundary)", 1, ""},
		{"three accepted (default)", 3, ""},
		{"ten accepted (upper boundary)", 10, ""},
		{"eleven rejected (above max)", 11, "max_recovery_attempts must be in [1, 10]"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := baseCfg()
			cfg.MaxRecoveryAttempts = tc.value
			err := cfg.Validate()
			if tc.wantErrSubstr == "" {
				if err != nil {
					t.Errorf("unexpected error for value=%d: %v", tc.value, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("want error for value=%d, got nil", tc.value)
			}
			if !strings.Contains(err.Error(), tc.wantErrSubstr) {
				t.Errorf("err = %q, want contains %q", err.Error(), tc.wantErrSubstr)
			}
		})
	}
}

// TestConfig_DiagnosticModelForAttempt_Table covers Story 31-4 AC-9: the
// helper picks the per-attempt model along the recovery loop, falling back
// to DiagnosticModel for attempt=0, indices beyond the array, and negative
// attempts (defensive). Sentinel strings are used so the assertion does not
// drift when production model names change.
func TestConfig_DiagnosticModelForAttempt_Table(t *testing.T) {
	const (
		baseModelSentinel  = "base-sentinel"
		tier1ModelSentinel = "tier1-sentinel"
		tier2ModelSentinel = "tier2-sentinel"
	)
	cfg := &Config{
		DiagnosticModel:           baseModelSentinel,
		DiagnosticModelEscalation: []string{tier1ModelSentinel, tier2ModelSentinel},
	}
	cases := []struct {
		name    string
		attempt int
		want    string
	}{
		{"attempt 0 → base", 0, baseModelSentinel},
		{"attempt 1 → tier1", 1, tier1ModelSentinel},
		{"attempt 2 → tier2", 2, tier2ModelSentinel},
		{"attempt 3 → fallback to base (beyond array)", 3, baseModelSentinel},
		{"attempt -1 → fallback (defensive)", -1, baseModelSentinel},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := cfg.DiagnosticModelForAttempt(tc.attempt); got != tc.want {
				t.Errorf("DiagnosticModelForAttempt(%d) = %q, want %q", tc.attempt, got, tc.want)
			}
		})
	}
}

// TestConfig_DiagnosticModelForAttempt_EmptyArray covers Story 31-4 AC-9
// negative case: empty escalation array → all attempts fall back to base
// (backward compat with pre-31-4 config files lacking the new key).
func TestConfig_DiagnosticModelForAttempt_EmptyArray(t *testing.T) {
	const baseModelSentinel = "base-sentinel"
	cfg := &Config{
		DiagnosticModel:           baseModelSentinel,
		DiagnosticModelEscalation: nil,
	}
	for _, attempt := range []int{0, 1, 2, 3} {
		if got := cfg.DiagnosticModelForAttempt(attempt); got != baseModelSentinel {
			t.Errorf("attempt=%d, got=%q, want %q (empty array → fallback)",
				attempt, got, baseModelSentinel)
		}
	}
}

// TestConfig_Validate_DiagnosticModelEscalation covers Story 31-4 AC-10:
// escalation array length must not exceed MaxRecoveryAttempts and entries
// must be non-empty (TrimSpace check rejects whitespace-only).
func TestConfig_Validate_DiagnosticModelEscalation(t *testing.T) {
	baseCfg := func() *Config {
		c := defaultConfig()
		applyPlanDefaults(c)
		applyEscalationDefaults(c)
		c.DiagnosticModelEscalation = nil
		return c
	}

	tests := []struct {
		name          string
		escalation    []string
		maxRecovery   int
		wantErrSubstr string
	}{
		{"empty array valid", nil, 3, ""},
		{"1 element valid", []string{"tier1"}, 3, ""},
		{"2 elements valid (matches Epic default)", []string{"tier1", "tier2"}, 3, ""},
		{"3 elements valid (boundary)", []string{"tier1", "tier2", "tier3"}, 3, ""},
		{"4 elements rejected (exceeds budget)", []string{"a", "b", "c", "d"}, 3,
			"diagnostic_model_escalation length (4) exceeds max_recovery_attempts (3)"},
		{"empty string at index 0 rejected", []string{"", "b"}, 3,
			"diagnostic_model_escalation[0] is empty"},
		{"whitespace-only at index 1 rejected (TrimSpace)", []string{"a", "   "}, 3,
			"diagnostic_model_escalation[1] is empty"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := baseCfg()
			cfg.MaxRecoveryAttempts = tc.maxRecovery
			cfg.DiagnosticModelEscalation = tc.escalation
			err := cfg.Validate()
			if tc.wantErrSubstr == "" {
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("want error containing %q, got nil", tc.wantErrSubstr)
			}
			if !strings.Contains(err.Error(), tc.wantErrSubstr) {
				t.Errorf("err = %q, want contains %q", err.Error(), tc.wantErrSubstr)
			}
		})
	}
}

// TestConfig_Validate_EscalationShorterThanBudget_LogsWarn covers Story 31-4
// AC-17: when the escalation array is non-empty but covers fewer than
// (MaxRecoveryAttempts - 1) tiers, Validate succeeds AND emits a warning
// via slog.Default — captured by replacing the default logger with a
// buffered handler for the duration of the test.
func TestConfig_Validate_EscalationShorterThanBudget_LogsWarn(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	cfg := defaultConfig()
	applyPlanDefaults(cfg)
	applyEscalationDefaults(cfg)
	cfg.MaxRecoveryAttempts = 3
	cfg.DiagnosticModelEscalation = []string{"tier1-only"} // length 1 < 3-1=2

	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: unexpected error: %v", err)
	}
	logged := buf.String()
	if !strings.Contains(logged, "escalation array shorter than recovery budget") {
		t.Errorf("captured log = %q, want containing 'escalation array shorter than recovery budget'", logged)
	}
}

// TestConfig_Validate_InvalidMinProgressTurns verifies negative MinProgressTurns fails (AC-4).
func TestConfig_Validate_InvalidMinProgressTurns(t *testing.T) {
	cfg := Config{
		ClaudeCommand:       "claude",
		ModelExecute:        "claude-opus-4-6",
		ModelReview:         "claude-sonnet-4-6",
		MaxTurns:            50,
		MaxIterations:       3,
		MaxReviewIterations: 3,
		DistillCooldown:     5,
		DistillTimeout:      600,
		LearningsBudget:     200,
		ContextWarnPct:      55,
		ContextCriticalPct:  65,
		ReviewLightMaxFiles: 5,
		ReviewLightMaxLines: 50,
		TailReplanMax:       1,
		MinProgressTurns:    -1,
	}
	err := cfg.Validate()
	if err == nil {
		t.Fatal("expected validation error for negative MinProgressTurns, got nil")
	}
	if !strings.Contains(err.Error(), "min_progress_turns must be >= 0") {
		t.Errorf("error = %q, want containing %q", err.Error(), "min_progress_turns must be >= 0")
	}
}

// TestConfig_Validate_InvalidTailReplanMax verifies TailReplanMax < 1 fails (AC-4).
func TestConfig_Validate_InvalidTailReplanMax(t *testing.T) {
	tests := []struct {
		name  string
		value int
	}{
		{"zero", 0},
		{"negative", -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{
				ClaudeCommand:       "claude",
				ModelExecute:        "claude-opus-4-6",
				ModelReview:         "claude-sonnet-4-6",
				MaxTurns:            50,
				MaxIterations:       3,
				MaxReviewIterations: 3,
				DistillCooldown:     5,
				DistillTimeout:      600,
				LearningsBudget:     200,
				ContextWarnPct:      55,
				ContextCriticalPct:  65,
				ReviewLightMaxFiles: 5,
				ReviewLightMaxLines: 50,
				TailReplanMax:       tt.value,
			}
			err := cfg.Validate()
			if err == nil {
				t.Fatalf("expected validation error for TailReplanMax=%d, got nil", tt.value)
			}
			if !strings.Contains(err.Error(), "tail_replan_max must be >= 1") {
				t.Errorf("error = %q, want containing %q", err.Error(), "tail_replan_max must be >= 1")
			}
		})
	}
}

// TestConfig_Validate_InvalidEscalationBudgetUSD verifies negative budget fails (AC-4).
func TestConfig_Validate_InvalidEscalationBudgetUSD(t *testing.T) {
	cfg := Config{
		ClaudeCommand:       "claude",
		ModelExecute:        "claude-opus-4-6",
		ModelReview:         "claude-sonnet-4-6",
		MaxTurns:            50,
		MaxIterations:       3,
		MaxReviewIterations: 3,
		DistillCooldown:     5,
		DistillTimeout:      600,
		LearningsBudget:     200,
		ContextWarnPct:      55,
		ContextCriticalPct:  65,
		ReviewLightMaxFiles: 5,
		ReviewLightMaxLines: 50,
		TailReplanMax:       1,
		EscalationBudgetUSD: -1.0,
	}
	err := cfg.Validate()
	if err == nil {
		t.Fatal("expected validation error for negative EscalationBudgetUSD, got nil")
	}
	if !strings.Contains(err.Error(), "escalation_budget_usd must be >= 0") {
		t.Errorf("error = %q, want containing %q", err.Error(), "escalation_budget_usd must be >= 0")
	}
}

// TestConfig_Validate_ValidEscalationFields verifies valid escalation fields pass (AC-4).
func TestConfig_Validate_ValidEscalationFields(t *testing.T) {
	cfg := Config{
		ClaudeCommand:         "claude",
		ModelExecute:          "claude-opus-4-6",
		ModelReview:           "claude-sonnet-4-6",
		MaxTurns:              50,
		MaxIterations:         3,
		MaxReviewIterations:   3,
		DistillCooldown:       5,
		DistillTimeout:        600,
		LearningsBudget:       200,
		ContextWarnPct:        55,
		ContextCriticalPct:    65,
		ReviewLightMaxFiles:   5,
		ReviewLightMaxLines:   50,
		MinProgressTurns:      3,
		TailReplanMax:         1,
		EscalationBudgetUSD:   2.0,
		MaxDecomposeDepth:     3,
		DecomposeBranchFactor: 4,
		MaxRecoveryAttempts:   3,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: unexpected error: %v", err)
	}
}

// =============================================================================
// Story 28.7: C-2 review-capitulation fix limits — Validate + Defaults round-trip
// =============================================================================

// TestConfig_Validate_C2Limits verifies the four new limits introduced in
// Story 28.7 (ReviewSessionFailedRetryLimit, ReviewMalformedRetryLimit,
// FormatterCallLimit, FilterToZeroEscalationLimit). For each field: =0 is
// accepted (semantically "do not perform this operation at all"), negative is
// rejected with substring of the YAML name in the error message, and large
// values (1000) are accepted (no upper cap per design v2.12).
func TestConfig_Validate_C2Limits(t *testing.T) {
	tests := []struct {
		name       string
		mutate     func(*Config)
		wantErr    bool
		wantSubstr string
	}{
		{"ReviewSessionFailedRetryLimit=0 accepted", func(c *Config) { c.ReviewSessionFailedRetryLimit = 0 }, false, ""},
		{"ReviewSessionFailedRetryLimit=-1 rejected", func(c *Config) { c.ReviewSessionFailedRetryLimit = -1 }, true, "review_session_failed_retry_limit"},
		{"ReviewSessionFailedRetryLimit=1000 accepted", func(c *Config) { c.ReviewSessionFailedRetryLimit = 1000 }, false, ""},
		{"ReviewMalformedRetryLimit=0 accepted", func(c *Config) { c.ReviewMalformedRetryLimit = 0 }, false, ""},
		{"ReviewMalformedRetryLimit=-1 rejected", func(c *Config) { c.ReviewMalformedRetryLimit = -1 }, true, "review_malformed_retry_limit"},
		{"ReviewMalformedRetryLimit=1000 accepted", func(c *Config) { c.ReviewMalformedRetryLimit = 1000 }, false, ""},
		{"FormatterCallLimit=0 accepted", func(c *Config) { c.FormatterCallLimit = 0 }, false, ""},
		{"FormatterCallLimit=-1 rejected", func(c *Config) { c.FormatterCallLimit = -1 }, true, "formatter_call_limit"},
		{"FormatterCallLimit=1000 accepted", func(c *Config) { c.FormatterCallLimit = 1000 }, false, ""},
		{"FilterToZeroEscalationLimit=0 accepted", func(c *Config) { c.FilterToZeroEscalationLimit = 0 }, false, ""},
		{"FilterToZeroEscalationLimit=-1 rejected", func(c *Config) { c.FilterToZeroEscalationLimit = -1 }, true, "filter_to_zero_escalation_limit"},
		{"FilterToZeroEscalationLimit=1000 accepted", func(c *Config) { c.FilterToZeroEscalationLimit = 1000 }, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := defaultConfig() // base fixture from defaults.yaml
			applyPlanDefaults(cfg) // fill plan_context_budget etc. (matches Load() flow)
			applyEscalationDefaults(cfg)
			tt.mutate(cfg)
			err := cfg.Validate()
			if tt.wantErr {
				if err == nil {
					t.Fatalf("Validate: expected error, got nil")
				}
				if !strings.Contains(err.Error(), tt.wantSubstr) {
					t.Errorf("error = %q, want containing %q", err.Error(), tt.wantSubstr)
				}
			} else {
				if err != nil {
					t.Fatalf("Validate: unexpected error: %v", err)
				}
			}
		})
	}
}

// TestConfig_Defaults_C2Limits verifies that Load() (with no .ralph/config.yaml)
// populates the four C-2 limits from defaults.yaml matching the exported
// Default* constants. Regression guard against drift between defaults.yaml and
// the Default* constants.
func TestConfig_Defaults_C2Limits(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".ralph"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("Load: unexpected error: %v", err)
	}

	if cfg.ReviewSessionFailedRetryLimit != DefaultReviewSessionFailedRetryLimit {
		t.Errorf("ReviewSessionFailedRetryLimit = %d, want DefaultReviewSessionFailedRetryLimit (%d)", cfg.ReviewSessionFailedRetryLimit, DefaultReviewSessionFailedRetryLimit)
	}
	if cfg.ReviewMalformedRetryLimit != DefaultReviewMalformedRetryLimit {
		t.Errorf("ReviewMalformedRetryLimit = %d, want DefaultReviewMalformedRetryLimit (%d)", cfg.ReviewMalformedRetryLimit, DefaultReviewMalformedRetryLimit)
	}
	if cfg.FormatterCallLimit != DefaultFormatterCallLimit {
		t.Errorf("FormatterCallLimit = %d, want DefaultFormatterCallLimit (%d)", cfg.FormatterCallLimit, DefaultFormatterCallLimit)
	}
	if cfg.FilterToZeroEscalationLimit != DefaultFilterToZeroEscalationLimit {
		t.Errorf("FilterToZeroEscalationLimit = %d, want DefaultFilterToZeroEscalationLimit (%d)", cfg.FilterToZeroEscalationLimit, DefaultFilterToZeroEscalationLimit)
	}
}

// TestConfig_Load_EscalationYAMLRoundtrip verifies YAML roundtrip for escalation fields (AC-1, AC-5).
func TestConfig_Load_EscalationYAMLRoundtrip(t *testing.T) {
	dir := t.TempDir()
	yaml := `verify_command: "npm test"
min_progress_turns: 5
diagnostic_model: "custom-diag"
rewrite_model: "custom-rewrite"
regen_model: "custom-regen"
tail_replan_max: 3
escalation_budget_usd: 5.5
`
	writeConfigYAML(t, dir, yaml)
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("Load: unexpected error: %v", err)
	}
	if cfg.VerifyCommand != "npm test" {
		t.Errorf("VerifyCommand = %q, want %q", cfg.VerifyCommand, "npm test")
	}
	if cfg.MinProgressTurns != 5 {
		t.Errorf("MinProgressTurns = %d, want 5", cfg.MinProgressTurns)
	}
	if cfg.DiagnosticModel != "custom-diag" {
		t.Errorf("DiagnosticModel = %q, want %q", cfg.DiagnosticModel, "custom-diag")
	}
	if cfg.RewriteModel != "custom-rewrite" {
		t.Errorf("RewriteModel = %q, want %q", cfg.RewriteModel, "custom-rewrite")
	}
	if cfg.RegenModel != "custom-regen" {
		t.Errorf("RegenModel = %q, want %q", cfg.RegenModel, "custom-regen")
	}
	if cfg.TailReplanMax != 3 {
		t.Errorf("TailReplanMax = %d, want 3", cfg.TailReplanMax)
	}
	if cfg.EscalationBudgetUSD != 5.5 {
		t.Errorf("EscalationBudgetUSD = %f, want 5.5", cfg.EscalationBudgetUSD)
	}
}

// TestConfig_Load_MinProgressTurnsZeroOverwrite verifies 0 is overwritten to default (AC-6).
func TestConfig_Load_MinProgressTurnsZeroOverwrite(t *testing.T) {
	dir := t.TempDir()
	writeConfigYAML(t, dir, "min_progress_turns: 0\n")
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("Load: unexpected error: %v", err)
	}
	if cfg.MinProgressTurns != DefaultMinProgressTurns {
		t.Errorf("MinProgressTurns = %d, want %d (default applied for zero)", cfg.MinProgressTurns, DefaultMinProgressTurns)
	}
}

// TestConfig_Load_VerifyCommandEmpty verifies empty verify_command has no default (AC-1).
func TestConfig_Load_VerifyCommandEmpty(t *testing.T) {
	dir := t.TempDir()
	writeConfigYAML(t, dir, "# no verify_command set\n")
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("Load: unexpected error: %v", err)
	}
	if cfg.VerifyCommand != "" {
		t.Errorf("VerifyCommand = %q, want empty string (no default)", cfg.VerifyCommand)
	}
}

// --- Story 32-3: LearningSelfReferentialTags validation tests ---

// TestConfig_Validate_LearningSelfReferentialTags_Empty (AC-6g part 1):
// blank/whitespace tag inside the slice is rejected with a positional error.
func TestConfig_Validate_LearningSelfReferentialTags_Empty(t *testing.T) {
	cfg := defaultConfig()
	applyPlanDefaults(cfg)
	applyEscalationDefaults(cfg)
	cfg.LearningSelfReferentialTags = []string{"orchestrator", "  ", "extract-insights"}
	err := cfg.Validate()
	if err == nil {
		t.Fatal("Validate: want error for empty tag entry, got nil")
	}
	if !strings.Contains(err.Error(), "learning_self_referential_tags[1] is empty") {
		t.Errorf("error = %q, want containing 'learning_self_referential_tags[1] is empty'", err.Error())
	}
}

// TestConfig_Validate_LearningSelfReferentialTags_Duplicate (AC-6g): duplicate
// entries (case-insensitive) are rejected.
func TestConfig_Validate_LearningSelfReferentialTags_Duplicate(t *testing.T) {
	cfg := defaultConfig()
	applyPlanDefaults(cfg)
	applyEscalationDefaults(cfg)
	cfg.LearningSelfReferentialTags = []string{"orchestrator", "ORCHESTRATOR"}
	err := cfg.Validate()
	if err == nil {
		t.Fatal("Validate: want error for duplicate (case-insensitive), got nil")
	}
	if !strings.Contains(err.Error(), "duplicate") {
		t.Errorf("error = %q, want containing 'duplicate'", err.Error())
	}
	if !strings.Contains(err.Error(), "ORCHESTRATOR") {
		t.Errorf("error = %q, want containing the offending tag %q", err.Error(), "ORCHESTRATOR")
	}
}

// TestConfig_Validate_LearningSelfReferentialTags_Separator (AC-6h): tags
// containing ':' or '/' are rejected (those go through hardcoded path-prefix
// list, not the configurable category branch).
func TestConfig_Validate_LearningSelfReferentialTags_Separator(t *testing.T) {
	tests := []struct {
		name string
		tag  string
	}{
		{"slash-prefix", "runner/dirty-state"},
		{"colon-suffix", "orchestrator:"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := defaultConfig()
			applyPlanDefaults(cfg)
			applyEscalationDefaults(cfg)
			cfg.LearningSelfReferentialTags = []string{tc.tag}
			err := cfg.Validate()
			if err == nil {
				t.Fatalf("Validate: want error for tag %q, got nil", tc.tag)
			}
			if !strings.Contains(err.Error(), "must not contain ':' or '/'") {
				t.Errorf("error = %q, want containing \"must not contain ':' or '/'\"", err.Error())
			}
		})
	}
}

// TestConfig_Defaults_LearningSelfReferentialTags (AC-6i): Load() applies
// DefaultLearningSelfReferentialTags when config does not specify the field.
func TestConfig_Defaults_LearningSelfReferentialTags(t *testing.T) {
	dir := t.TempDir()
	writeConfigYAML(t, dir, "# no learning_self_referential_tags set\n")
	t.Chdir(dir)

	cfg, err := Load(CLIFlags{})
	if err != nil {
		t.Fatalf("Load: unexpected error: %v", err)
	}
	got := cfg.LearningSelfReferentialTags
	if len(got) != len(DefaultLearningSelfReferentialTags) {
		t.Errorf("len(LearningSelfReferentialTags) = %d, want %d (default)", len(got), len(DefaultLearningSelfReferentialTags))
	}
	want := map[string]bool{}
	for _, tag := range DefaultLearningSelfReferentialTags {
		want[tag] = true
	}
	for _, tag := range got {
		if !want[tag] {
			t.Errorf("unexpected tag in defaults: %q", tag)
		}
	}
	for tag := range want {
		found := false
		for _, g := range got {
			if g == tag {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing default tag: %q", tag)
		}
	}
}
