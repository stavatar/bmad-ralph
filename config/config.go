package config

import (
	_ "embed" // Required for //go:embed directive
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed defaults.yaml
var defaultsYAML []byte

// PlanInputConfig represents a configured input file for ralph plan.
// Parsed from YAML config; runtime PlanInput (in plan/) adds Content field.
type PlanInputConfig struct {
	File string `yaml:"file"`
	Role string `yaml:"role"`
}

// Config holds all ralph configuration parameters.
// Parsed once at startup, passed by pointer, NEVER mutated at runtime.
// Exception: RunID is set once by cmd/ralph before entering the runner (pre-run initialization).
type Config struct {
	ClaudeCommand       string `yaml:"claude_command"`
	MaxTurns            int    `yaml:"max_turns"`
	MaxIterations       int    `yaml:"max_iterations"`
	MaxReviewIterations int    `yaml:"max_review_iterations"`
	GatesEnabled        bool   `yaml:"gates_enabled"`
	GatesCheckpoint     int    `yaml:"gates_checkpoint"`
	ReviewEvery         int    `yaml:"review_every"`
	ModelExecute        string `yaml:"model_execute"`
	ModelReview         string `yaml:"model_review"`
	ModelReviewLight    string `yaml:"model_review_light"`
	ReviewLightMaxFiles int    `yaml:"review_light_max_files"`
	ReviewLightMaxLines int    `yaml:"review_light_max_lines"`
	ReviewMinSeverity   string `yaml:"review_min_severity"`
	AlwaysExtract       bool   `yaml:"always_extract"`
	SerenaEnabled       bool   `yaml:"serena_enabled"`
	SerenaSyncEnabled   bool   `yaml:"serena_sync_enabled"`
	SerenaSyncMaxTurns  int    `yaml:"serena_sync_max_turns"`
	SerenaSyncTrigger   string `yaml:"serena_sync_trigger"`
	LearningsBudget     int    `yaml:"learnings_budget"`
	// Story 32-3 (Bug H-3): tags whose category exact-matches one of these is
	// excluded from __LEARNINGS_CONTENT__ injection — closes self-referential
	// primacy-zone loop where executor sees its own ralph-internal entries
	// and writes more of them. Path-prefix variants (ralph/, runner/, etc.)
	// are hardcoded in knowledge/read.go and not configurable. Default via
	// DefaultLearningSelfReferentialTags.
	LearningSelfReferentialTags []string           `yaml:"learning_self_referential_tags"`
	DistillCooldown             int                `yaml:"distill_cooldown"`
	DistillTimeout              int                `yaml:"distill_timeout"`
	StuckThreshold              int                `yaml:"stuck_threshold"`
	SimilarityWindow            int                `yaml:"similarity_window"`
	SimilarityWarn              float64            `yaml:"similarity_warn"`
	SimilarityHard              float64            `yaml:"similarity_hard"`
	BudgetMaxUSD                float64            `yaml:"budget_max_usd"`
	BudgetWarnPct               int                `yaml:"budget_warn_pct"`
	TaskBudgetMaxUSD            float64            `yaml:"task_budget_max_usd"`
	ContextWarnPct              int                `yaml:"context_warn_pct"`
	ContextCriticalPct          int                `yaml:"context_critical_pct"`
	ModelPricing                map[string]Pricing `yaml:"model_pricing"`
	PlanInputs                  []PlanInputConfig  `yaml:"plan_inputs"`
	PlanOutputPath              string             `yaml:"plan_output_path"`
	PlanMaxRetries              int                `yaml:"plan_max_retries"`
	PlanMerge                   bool               `yaml:"plan_merge"`
	PlanMode                    string             `yaml:"plan_mode"`
	PlanStack                   string             `yaml:"plan_stack"`
	PlanValidationEnabled       bool               `yaml:"plan_validation_enabled"`
	PlanReasoningGenerate       string             `yaml:"plan_reasoning_generate"`
	PlanReasoningReview         string             `yaml:"plan_reasoning_review"`
	PlanInterleaved             bool               `yaml:"plan_interleaved"`
	PlanContextBudget           int                `yaml:"plan_context_budget"`
	PlanMetricsOutput           string             `yaml:"plan_metrics_output"`
	PlanKnowledgeBridgeEnabled  bool               `yaml:"plan_knowledge_bridge_enabled"`
	PlanNoInteractive           bool               `yaml:"plan_no_interactive"`
	PlanMaxWaves                int                `yaml:"plan_max_waves"`
	VerifyCommand               string             `yaml:"verify_command"`
	MinProgressTurns            int                `yaml:"min_progress_turns"`
	DiagnosticModel             string             `yaml:"diagnostic_model"`
	// Story 31-4 (Epic 31): progressive model escalation along the recovery
	// loop. Empty array → escalation disabled (DiagnosticModelForAttempt always
	// returns DiagnosticModel — backward compat). When non-empty, escalation[i]
	// is used for recovery attempt i+1 (i.e. attempt 1 → escalation[0],
	// attempt 2 → escalation[1], ...). Validate enforces
	// len(escalation) <= MaxRecoveryAttempts and rejects empty entries.
	DiagnosticModelEscalation []string `yaml:"diagnostic_model_escalation"`
	RewriteModel              string   `yaml:"rewrite_model"`
	RegenModel                string   `yaml:"regen_model"`
	TailReplanMax             int      `yaml:"tail_replan_max"`
	EscalationBudgetUSD       float64  `yaml:"escalation_budget_usd"`
	// C-2 review-capitulation fix limits (Story 28.7). Semantics: =0 means
	// "do not perform this operation at all" (halt on first failure of the
	// corresponding kind). Negative values are rejected by Validate.
	// Implementation contract: `if count >= limit { halt }`, where count is
	// 0-initialized and incremented AFTER each failure. Stories 28.3/28.4/28.5
	// consume these fields; 28.7 only adds them as a stable foundation.
	ReviewSessionFailedRetryLimit int `yaml:"review_session_failed_retry_limit"` // default 3
	ReviewMalformedRetryLimit     int `yaml:"review_malformed_retry_limit"`      // default 2
	FormatterCallLimit            int `yaml:"formatter_call_limit"`              // default 1
	FilterToZeroEscalationLimit   int `yaml:"filter_to_zero_escalation_limit"`   // default 2
	// Story 29-5 (E-2c): Haiku-based LLM fallback for env-issues that none of
	// Priority 1 (ENV_BLOCKED) / 2 (ENV_SETUP signal) / 3 (JSONL pattern) caught.
	// Default 1 (one fallback session per task). Zero disables the feature.
	EnvFallbackCallLimit int `yaml:"env_fallback_call_limit"` // default 1

	// Story 30-3 (R-1 defense-in-depth): block clean review verdict when
	// review-session fill_pct exceeds the threshold. fill_pct is a percentage
	// (0..200), measured by EstimateMaxContextFill. Zero threshold disables
	// the feature (preserves existing tests that construct config.Config{} without
	// applying defaults). Validate enforces [0, 200] range.
	HighFillPctThreshold  float64 `yaml:"high_fill_pct_threshold"`   // default 95.0; clean blocked when fill_pct > threshold
	HighFillPctRetryLimit int     `yaml:"high_fill_pct_retry_limit"` // default 1; retries on fresh session before escalation
	FindingsChunkSize     int     `yaml:"findings_chunk_size"`
	MaxDecomposeDepth     int     `yaml:"max_decompose_depth"`
	DecomposeBranchFactor int     `yaml:"decompose_branch_factor"`
	// Story 31-1 (Epic 31): economic bound on diagnostic-driven recovery actions
	// per task. Counter (TaskEscalation.RecoveryAttempts) increments after each
	// escalationRewrite/escalationEpicRegen returned by handle*-functions.
	// At RecoveryAttempts >= MaxRecoveryAttempts handleExhausted halts without
	// invoking RunDiagnostic — convergence guarantee independent of verdict choice.
	MaxRecoveryAttempts int    `yaml:"max_recovery_attempts"` // default 3; range [1, 10]
	LogDir              string `yaml:"log_dir"`
	StoriesDir          string `yaml:"stories_dir"`
	ProjectRoot         string `yaml:"-"`
	RunID               string `yaml:"-"` // Runtime-only: UUID v4 set by cmd/ralph, not from config file
}

// CLIFlags holds command-line flag values for the three-level cascade:
// CLI flags > config file > embedded defaults.
// Pointer fields: nil = flag not set (use config/default), non-nil = explicitly set.
type CLIFlags struct {
	MaxTurns            *int
	MaxIterations       *int
	MaxReviewIterations *int
	GatesEnabled        *bool
	GatesCheckpoint     *int
	ReviewEvery         *int
	ModelExecute        *string
	ModelReview         *string
	AlwaysExtract       *bool
	SerenaSyncEnabled   *bool
}

// Exported defaults for plan-related config fields.
// Used in applyPlanDefaults() and available for consumer code assertions.
const (
	DefaultPlanValidationEnabled = true
	DefaultPlanReasoningGenerate = "xhigh"
	DefaultPlanReasoningReview   = "xhigh"
	DefaultPlanContextBudget     = 2000
	DefaultPlanMetricsOutput     = "plan-metrics.jsonl"
	DefaultPlanMaxRetries        = 1
	DefaultFindingsChunkSize     = 0 // 0 = disabled, >=2 = chunk size

	// Escalation ladder defaults.
	DefaultMinProgressTurns            = 3
	DefaultDiagnosticModel             = "claude-haiku-4-5"
	DefaultRewriteModel                = "claude-haiku-4-5"
	DefaultRegenModel                  = "claude-sonnet-4-6"
	DefaultTailReplanMax               = 1
	DefaultEscalationBudgetUSD float64 = 2.0
	DefaultVerifyOutputMax             = 2000

	// Recursive-decomposition defaults (Story D.1 / Epic: escalation-decomposition).
	DefaultMaxDecomposeDepth     = 3
	DefaultDecomposeBranchFactor = 4

	// Story 31-1 (Epic 31): economic bound on diagnostic-driven recovery actions
	// per task. After 3 actions handleExhausted halts independent of verdict choice.
	DefaultMaxRecoveryAttempts = 3
)

// DefaultLearningSelfReferentialTags lists categories considered
// self-referential by default (Story 32-3 Bug H-3). Operators may extend or
// override via cfg.LearningSelfReferentialTags in config file. Tags must NOT
// contain ':' or '/' (those are reserved for path-prefix detection in
// knowledge/read.go:selfReferentialPathPrefixes — different mechanism).
var DefaultLearningSelfReferentialTags = []string{
	"orchestrator",
	"extract-insights",
	"chore-commit",
	"needs-formatting",
}

// DefaultDiagnosticModelEscalation is the default progressive model chain for
// the recovery loop (Story 31-4 / Epic 31): Haiku → Sonnet → Opus. It is a
// `var` because Go does not allow const slice literals; consumers MUST treat
// it as read-only. applyEscalationDefaults defensive-copies it into Config to
// protect against external mutation.
var DefaultDiagnosticModelEscalation = []string{
	"claude-sonnet-4-6", // 2nd attempt (RecoveryAttempts=1)
	"claude-opus-4-7",   // 3rd attempt (RecoveryAttempts=2)
}

const (
	// C-2 review-capitulation fix limits (Story 28.7). Untyped int literals
	// (per code-quality-patterns: "Typed constant in untyped const block").
	DefaultReviewSessionFailedRetryLimit = 3 // 3 retries on review session crash without output (type 1)
	DefaultReviewMalformedRetryLimit     = 2 // 2 retries on malformed/partial-verdict review output (types 2/3)
	DefaultFormatterCallLimit            = 1 // 1 formatter session per task (Haiku reformat of malformed review-findings.md)
	DefaultFilterToZeroEscalationLimit   = 2 // 2 filter-to-zero escalations before halt
	DefaultEnvFallbackCallLimit          = 1 // Story 29-5: 1 Haiku env-fallback diagnostic per task

	// Story 30-3 (R-1) defaults. Threshold is a percentage value because the
	// EstimateMaxContextFill formula returns 0..200% (not a fraction).
	DefaultHighFillPctThreshold  float64 = 95.0
	DefaultHighFillPctRetryLimit         = 1
)

func defaultConfig() *Config {
	var cfg Config
	// Embedded defaults are compiled into the binary.
	// Parsing failure indicates corrupt defaults.yaml — programming error.
	if err := yaml.Unmarshal(defaultsYAML, &cfg); err != nil {
		panic("config: embedded defaults.yaml: " + err.Error())
	}
	return &cfg
}

// applyPlanDefaults sets default values for plan-related fields
// when they are zero value after YAML parsing.
// PlanValidationEnabled default (true) is handled via defaults.yaml, not here,
// because bool zero-value (false) cannot distinguish "user set false" from "absent".
func applyPlanDefaults(cfg *Config) {
	if cfg.PlanOutputPath == "" {
		cfg.PlanOutputPath = "docs/sprint-tasks.md"
	}
	if cfg.PlanMaxRetries == 0 {
		cfg.PlanMaxRetries = DefaultPlanMaxRetries
	}
	if cfg.PlanMode == "" {
		cfg.PlanMode = "auto"
	}
	if cfg.PlanReasoningGenerate == "" {
		cfg.PlanReasoningGenerate = DefaultPlanReasoningGenerate
	}
	if cfg.PlanReasoningReview == "" {
		cfg.PlanReasoningReview = DefaultPlanReasoningReview
	}
	if cfg.PlanContextBudget == 0 {
		cfg.PlanContextBudget = DefaultPlanContextBudget
	}
	if cfg.PlanMetricsOutput == "" {
		cfg.PlanMetricsOutput = DefaultPlanMetricsOutput
	}
}

// applyEscalationDefaults sets default values for escalation ladder fields
// when they are zero value after YAML parsing.
// VerifyCommand has no default — empty string means feature disabled.
func applyEscalationDefaults(cfg *Config) {
	if cfg.MinProgressTurns == 0 {
		cfg.MinProgressTurns = DefaultMinProgressTurns
	}
	if cfg.DiagnosticModel == "" {
		cfg.DiagnosticModel = DefaultDiagnosticModel
	}
	// Story 31-4: defensive copy of DefaultDiagnosticModelEscalation so consumer
	// mutations to cfg.DiagnosticModelEscalation cannot leak into the package-
	// level Default* slice. nil → set; non-nil (incl. user-provided empty []) →
	// preserve as-is (empty array signals "escalation disabled" — backward compat).
	if cfg.DiagnosticModelEscalation == nil {
		cfg.DiagnosticModelEscalation = append([]string(nil), DefaultDiagnosticModelEscalation...)
	}
	if cfg.RewriteModel == "" {
		cfg.RewriteModel = DefaultRewriteModel
	}
	if cfg.RegenModel == "" {
		cfg.RegenModel = DefaultRegenModel
	}
	if cfg.TailReplanMax == 0 {
		cfg.TailReplanMax = DefaultTailReplanMax
	}
	if cfg.EscalationBudgetUSD == 0 {
		cfg.EscalationBudgetUSD = DefaultEscalationBudgetUSD
	}
	if cfg.MaxDecomposeDepth == 0 {
		cfg.MaxDecomposeDepth = DefaultMaxDecomposeDepth
	}
	if cfg.DecomposeBranchFactor == 0 {
		cfg.DecomposeBranchFactor = DefaultDecomposeBranchFactor
	}
	if cfg.MaxRecoveryAttempts == 0 {
		cfg.MaxRecoveryAttempts = DefaultMaxRecoveryAttempts
	}
	// Story 32-3 (Bug H-3): defensive copy of DefaultLearningSelfReferentialTags
	// when config field is empty/nil — protects the package-level Default slice
	// from mutation by callers that modify cfg.LearningSelfReferentialTags.
	if len(cfg.LearningSelfReferentialTags) == 0 {
		cfg.LearningSelfReferentialTags = append([]string{}, DefaultLearningSelfReferentialTags...)
	}
}

// applyCLIFlags applies non-nil CLI flag values to the config, overriding
// any values set by config file or embedded defaults.
func applyCLIFlags(cfg *Config, flags CLIFlags) {
	if flags.MaxTurns != nil {
		cfg.MaxTurns = *flags.MaxTurns
	}
	if flags.MaxIterations != nil {
		cfg.MaxIterations = *flags.MaxIterations
	}
	if flags.MaxReviewIterations != nil {
		cfg.MaxReviewIterations = *flags.MaxReviewIterations
	}
	if flags.GatesEnabled != nil {
		cfg.GatesEnabled = *flags.GatesEnabled
	}
	if flags.GatesCheckpoint != nil {
		cfg.GatesCheckpoint = *flags.GatesCheckpoint
	}
	if flags.ReviewEvery != nil {
		cfg.ReviewEvery = *flags.ReviewEvery
	}
	if flags.ModelExecute != nil {
		cfg.ModelExecute = *flags.ModelExecute
	}
	if flags.ModelReview != nil {
		cfg.ModelReview = *flags.ModelReview
	}
	if flags.AlwaysExtract != nil {
		cfg.AlwaysExtract = *flags.AlwaysExtract
	}
	if flags.SerenaSyncEnabled != nil {
		cfg.SerenaSyncEnabled = *flags.SerenaSyncEnabled
	}
}

// Load reads config from .ralph/config.yaml in the auto-detected project root.
// Missing config file results in all defaults applied (no error).
// Malformed YAML returns a descriptive error.
// Unknown YAML fields are silently ignored.
func Load(flags CLIFlags) (*Config, error) {
	cfg := defaultConfig()

	root, err := detectProjectRoot()
	if err != nil {
		return nil, err
	}
	cfg.ProjectRoot = root

	configPath := filepath.Join(root, ".ralph", "config.yaml")
	data, err := os.ReadFile(configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			applyPlanDefaults(cfg)
			applyEscalationDefaults(cfg)
			applyCLIFlags(cfg, flags)
			if vErr := cfg.Validate(); vErr != nil {
				return nil, vErr
			}
			return cfg, nil
		}
		return nil, fmt.Errorf("config: read: %w", err)
	}

	// Guard against yaml.v3 zeroing struct on empty/comment-only documents
	// (GitHub issue #395). Probe with map to detect actual key-value content
	// before unmarshaling into the pre-initialized Config struct.
	var probe map[string]any
	if err := yaml.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("config: parse yaml: %w", err)
	}
	if len(probe) == 0 {
		applyPlanDefaults(cfg)
		applyEscalationDefaults(cfg)
		applyCLIFlags(cfg, flags)
		if vErr := cfg.Validate(); vErr != nil {
			return nil, vErr
		}
		return cfg, nil
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("config: parse yaml: %w", err)
	}

	applyPlanDefaults(cfg)
	applyEscalationDefaults(cfg)
	applyCLIFlags(cfg, flags)

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

// Validate checks Config field constraints and returns a descriptive error on first violation.
// SerenaSyncMaxTurns < 1 is silently corrected to 5 (not an error).
func (c *Config) Validate() error {
	if c.ClaudeCommand == "" {
		return fmt.Errorf("config: validate: claude_command must not be empty")
	}
	if c.ModelExecute == "" {
		return fmt.Errorf("config: validate: model_execute must not be empty")
	}
	if c.ModelReview == "" {
		return fmt.Errorf("config: validate: model_review must not be empty")
	}
	if c.MaxTurns <= 0 {
		return fmt.Errorf("config: validate: max_turns must be > 0, got %d", c.MaxTurns)
	}
	if c.MaxIterations <= 0 {
		return fmt.Errorf("config: validate: max_iterations must be > 0, got %d", c.MaxIterations)
	}
	if c.MaxReviewIterations <= 0 {
		return fmt.Errorf("config: validate: max_review_iterations must be > 0, got %d", c.MaxReviewIterations)
	}
	switch c.ReviewMinSeverity {
	case "", "HIGH", "MEDIUM", "LOW":
		// valid
	default:
		return fmt.Errorf("config: validate: review_min_severity must be HIGH, MEDIUM, LOW, or empty, got %q", c.ReviewMinSeverity)
	}
	if c.GatesCheckpoint < 0 {
		return fmt.Errorf("config: validate: gates_checkpoint must be >= 0, got %d", c.GatesCheckpoint)
	}
	if c.DistillCooldown < 0 {
		return fmt.Errorf("config: validate: distill_cooldown must be >= 0, got %d", c.DistillCooldown)
	}
	if c.DistillTimeout <= 0 {
		return fmt.Errorf("config: validate: distill_timeout must be > 0, got %d", c.DistillTimeout)
	}
	if c.StuckThreshold < 0 {
		return fmt.Errorf("config: validate: stuck_threshold must be >= 0, got %d", c.StuckThreshold)
	}
	if c.LearningsBudget <= 0 {
		return fmt.Errorf("config: validate: learnings_budget must be > 0, got %d", c.LearningsBudget)
	}
	// Story 32-3 (Bug H-3): tag list validation. Empty list is allowed
	// (filter falls back to path-prefix branch only), but non-empty entries
	// must be non-blank, unique (case-insensitive), and contain neither
	// ':' nor '/' (those go through hardcoded path-prefix detection).
	seenTags := make(map[string]struct{}, len(c.LearningSelfReferentialTags))
	for i, tag := range c.LearningSelfReferentialTags {
		trimmed := strings.TrimSpace(tag)
		if trimmed == "" {
			return fmt.Errorf("config: validate: learning_self_referential_tags[%d] is empty", i)
		}
		if strings.ContainsAny(trimmed, ":/") {
			return fmt.Errorf("config: validate: learning_self_referential_tags[%d] = %q must not contain ':' or '/' (use hardcoded path-prefix list for those)", i, tag)
		}
		key := strings.ToLower(trimmed)
		if _, dup := seenTags[key]; dup {
			return fmt.Errorf("config: validate: learning_self_referential_tags has duplicate entry: %q", tag)
		}
		seenTags[key] = struct{}{}
	}
	if c.BudgetMaxUSD < 0 {
		return fmt.Errorf("config: validate: budget_max_usd must be >= 0, got %.2f", c.BudgetMaxUSD)
	}
	if c.BudgetMaxUSD > 0 && (c.BudgetWarnPct < 1 || c.BudgetWarnPct > 99) {
		return fmt.Errorf("config: validate: budget_warn_pct must be 1-99, got %d", c.BudgetWarnPct)
	}
	if c.ContextWarnPct < 1 || c.ContextWarnPct > 99 {
		return fmt.Errorf("config: validate: context_warn_pct must be 1-99, got %d", c.ContextWarnPct)
	}
	if c.ContextCriticalPct < 1 || c.ContextCriticalPct > 99 {
		return fmt.Errorf("config: validate: context_critical_pct must be 1-99, got %d", c.ContextCriticalPct)
	}
	if c.ContextCriticalPct <= c.ContextWarnPct {
		return fmt.Errorf("config: validate: context_critical_pct (%d) must be > context_warn_pct (%d)", c.ContextCriticalPct, c.ContextWarnPct)
	}
	if c.TaskBudgetMaxUSD < 0 {
		return fmt.Errorf("config: validate: task_budget_max_usd must be >= 0, got %.2f", c.TaskBudgetMaxUSD)
	}
	if c.SimilarityWindow < 0 {
		return fmt.Errorf("config: validate: similarity_window must be >= 0, got %d", c.SimilarityWindow)
	}
	if c.SimilarityWindow > 0 {
		if c.SimilarityWarn <= 0.0 || c.SimilarityWarn >= 1.0 {
			return fmt.Errorf("config: validate: similarity_warn must be in (0.0, 1.0), got %f", c.SimilarityWarn)
		}
		if c.SimilarityHard <= 0.0 || c.SimilarityHard >= 1.0 {
			return fmt.Errorf("config: validate: similarity_hard must be in (0.0, 1.0), got %f", c.SimilarityHard)
		}
		if c.SimilarityWarn >= c.SimilarityHard {
			return fmt.Errorf("config: validate: similarity_warn must be less than similarity_hard")
		}
	}
	switch c.SerenaSyncTrigger {
	case "", "run", "task":
		// valid
	default:
		return fmt.Errorf("config: validate: invalid serena_sync_trigger %q (must be \"run\" or \"task\")", c.SerenaSyncTrigger)
	}
	if c.SerenaSyncMaxTurns < 1 {
		c.SerenaSyncMaxTurns = 5
	}
	switch c.PlanReasoningGenerate {
	case "", "high", "xhigh":
		// valid
	default:
		return fmt.Errorf("config: validate: plan_reasoning_generate must be \"\", \"high\", or \"xhigh\", got %q", c.PlanReasoningGenerate)
	}
	switch c.PlanReasoningReview {
	case "", "high", "xhigh":
		// valid
	default:
		return fmt.Errorf("config: validate: plan_reasoning_review must be \"\", \"high\", or \"xhigh\", got %q", c.PlanReasoningReview)
	}
	if c.PlanInterleaved && c.PlanContextBudget <= 0 {
		return fmt.Errorf("config: validate: plan_context_budget must be > 0 when plan_interleaved is true, got %d", c.PlanContextBudget)
	}
	if c.ReviewLightMaxFiles <= 0 {
		return fmt.Errorf("config: validate: review_light_max_files must be > 0, got %d", c.ReviewLightMaxFiles)
	}
	if c.ReviewLightMaxLines <= 0 {
		return fmt.Errorf("config: validate: review_light_max_lines must be > 0, got %d", c.ReviewLightMaxLines)
	}
	if c.MinProgressTurns < 0 {
		return fmt.Errorf("config: validate: min_progress_turns must be >= 0, got %d", c.MinProgressTurns)
	}
	if c.TailReplanMax < 1 {
		return fmt.Errorf("config: validate: tail_replan_max must be >= 1, got %d", c.TailReplanMax)
	}
	if c.EscalationBudgetUSD < 0 {
		return fmt.Errorf("config: validate: escalation_budget_usd must be >= 0, got %.2f", c.EscalationBudgetUSD)
	}
	if c.FindingsChunkSize == 1 {
		return fmt.Errorf("config: validate: findings_chunk_size must be 0 (disabled) or >= 2, got 1")
	}
	if c.FindingsChunkSize < 0 {
		return fmt.Errorf("config: validate: findings_chunk_size must be >= 0, got %d", c.FindingsChunkSize)
	}
	// C-2 review-capitulation fix limits (Story 28.7). Negative values rejected;
	// =0 accepted (semantically "do not perform this operation at all"); no upper
	// cap (per design v2.12 — natural limits like overall budget contain misuse).
	if c.ReviewSessionFailedRetryLimit < 0 {
		return fmt.Errorf("config: validate: review_session_failed_retry_limit must be >= 0, got %d", c.ReviewSessionFailedRetryLimit)
	}
	if c.ReviewMalformedRetryLimit < 0 {
		return fmt.Errorf("config: validate: review_malformed_retry_limit must be >= 0, got %d", c.ReviewMalformedRetryLimit)
	}
	if c.FormatterCallLimit < 0 {
		return fmt.Errorf("config: validate: formatter_call_limit must be >= 0, got %d", c.FormatterCallLimit)
	}
	if c.FilterToZeroEscalationLimit < 0 {
		return fmt.Errorf("config: validate: filter_to_zero_escalation_limit must be >= 0, got %d", c.FilterToZeroEscalationLimit)
	}
	// Story 29-5 (E-2c) limit. Zero disables the feature.
	if c.EnvFallbackCallLimit < 0 {
		return fmt.Errorf("config: validate: env_fallback_call_limit must be >= 0, got %d", c.EnvFallbackCallLimit)
	}
	// Story 30-3 (R-1) limits. Threshold range [0, 200] because
	// EstimateMaxContextFill is a percentage that may exceed 100% on edge
	// cases. Zero threshold is valid (disables R-1). RetryLimit zero is
	// valid (escalate immediately on first overflow).
	if c.HighFillPctThreshold < 0 || c.HighFillPctThreshold > 200 {
		return fmt.Errorf("config: validate: high_fill_pct_threshold must be in [0, 200], got %.2f", c.HighFillPctThreshold)
	}
	if c.HighFillPctRetryLimit < 0 {
		return fmt.Errorf("config: validate: high_fill_pct_retry_limit must be >= 0, got %d", c.HighFillPctRetryLimit)
	}
	// Decomposition depth/branching (Story D.1 AC-D1.7). Validate rejects explicit
	// out-of-range user values (< 0, > 5). Zero is treated as "not set" and survives
	// validation here — applyEscalationDefaults substitutes the default before
	// production code (Load) calls Validate, so zero can only reach Validate in
	// hand-built test Configs. Upper bound 5 mirrors the spec hardcoded limit.
	if c.MaxDecomposeDepth < 0 || c.MaxDecomposeDepth > 5 {
		return fmt.Errorf("config: validate: max_decompose_depth must be in [0, 5], got %d", c.MaxDecomposeDepth)
	}
	if c.DecomposeBranchFactor < 0 || c.DecomposeBranchFactor > 5 {
		return fmt.Errorf("config: validate: decompose_branch_factor must be in [0, 5], got %d", c.DecomposeBranchFactor)
	}
	// Story 31-1 (Epic 31): economic bound on diagnostic recovery actions per
	// task. Strict range [1, 10] per AC-20: 1 = diagnostic runs once and halts
	// on first verdict requiring action; 10 = upper bound mirroring MaxIterations
	// practical max. Production code path Load → applyEscalationDefaults
	// substitutes DefaultMaxRecoveryAttempts before Validate, so zero is rejected
	// here only via hand-built test Configs that skip applyEscalationDefaults —
	// those tests must set MaxRecoveryAttempts explicitly to a valid value (3).
	if c.MaxRecoveryAttempts < 1 || c.MaxRecoveryAttempts > 10 {
		return fmt.Errorf("config: validate: max_recovery_attempts must be in [1, 10], got %d", c.MaxRecoveryAttempts)
	}
	// Story 31-4 (Epic 31): diagnostic_model_escalation must not exceed the
	// recovery budget (each entry maps to attempt index N+1; entries past
	// MaxRecoveryAttempts can never fire because handleExhausted halts first).
	// Empty entries are rejected (TrimSpace check) — accidental "" or "   "
	// would silently fall back to base model on that tier.
	if len(c.DiagnosticModelEscalation) > c.MaxRecoveryAttempts {
		return fmt.Errorf("config: validate: diagnostic_model_escalation length (%d) exceeds max_recovery_attempts (%d)",
			len(c.DiagnosticModelEscalation), c.MaxRecoveryAttempts)
	}
	for i, model := range c.DiagnosticModelEscalation {
		if strings.TrimSpace(model) == "" {
			return fmt.Errorf("config: validate: diagnostic_model_escalation[%d] is empty", i)
		}
	}
	// Soft warn when the array covers fewer than (MaxRecoveryAttempts - 1)
	// tiers — late attempts will reuse the base model. Validate stays
	// non-fatal here; package-level slog.Default is used because Validate
	// has no Runner.logger context (mirrors Story 31-1 LoadEscalationState
	// migration log pattern).
	if len(c.DiagnosticModelEscalation) > 0 && len(c.DiagnosticModelEscalation) < c.MaxRecoveryAttempts-1 {
		slog.Default().Warn("config: validate: escalation array shorter than recovery budget — late attempts will reuse base model",
			"escalation_len", len(c.DiagnosticModelEscalation),
			"max_recovery_attempts", c.MaxRecoveryAttempts,
		)
	}
	return nil
}

// DiagnosticModelForAttempt returns the diagnostic model name to use for the
// given recovery attempt index (Story 31-4 / Epic 31). Implements progressive
// model escalation along the recovery loop:
//
//	attempt = 0 → DiagnosticModel (base model used by the first diagnostic call)
//	attempt = N → DiagnosticModelEscalation[N-1] when N-1 < len(escalation)
//	otherwise   → DiagnosticModel (defensive fallback)
//
// Negative attempt is treated as fallback (defensive — should not happen in
// production but hand-built test Configs may pass -1 to exercise the branch).
// Empty DiagnosticModelEscalation array → all attempts return DiagnosticModel
// (backward compat).
//
// Covered by TestConfig_DiagnosticModelForAttempt_Table /
// TestConfig_DiagnosticModelForAttempt_EmptyArray.
func (c *Config) DiagnosticModelForAttempt(attempt int) string {
	idx := attempt - 1
	if idx >= 0 && idx < len(c.DiagnosticModelEscalation) {
		return c.DiagnosticModelEscalation[idx]
	}
	return c.DiagnosticModel
}

// ResolvePath resolves a file through the three-level fallback chain:
//  1. Project-level: <ProjectRoot>/.ralph/<name>
//  2. Global-level: ~/.config/ralph/<name>
//  3. Embedded: provided fallback content
//
// Returns the file content, a source description ("project", "global", or "embedded"),
// and any error. If no level provides content, returns a descriptive error.
func (c *Config) ResolvePath(name string, embedded []byte) ([]byte, string, error) {
	// 1. Project-level override
	projectPath := filepath.Join(c.ProjectRoot, ".ralph", name)
	if data, err := os.ReadFile(projectPath); err == nil {
		return data, "project", nil
	}

	// 2. Global-level override
	if home, err := os.UserHomeDir(); err == nil {
		globalPath := filepath.Join(home, ".config", "ralph", name)
		if data, err := os.ReadFile(globalPath); err == nil {
			return data, "global", nil
		}
	} else {
		fmt.Fprintf(os.Stderr, "WARNING: config: resolve %q: home dir unavailable: %v\n", name, err)
	}

	// 3. Embedded fallback
	if len(embedded) > 0 {
		return embedded, "embedded", nil
	}

	return nil, "", fmt.Errorf("config: resolve %q: not found in project, global, or embedded", name)
}

func detectProjectRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("config: getwd: %w", err)
	}
	return detectProjectRootFrom(cwd), nil
}

func detectProjectRootFrom(start string) string {
	// Pass 1: Walk up looking for .ralph/ (highest priority)
	if root := walkUpFor(start, ".ralph"); root != "" {
		return root
	}
	// Pass 2: Walk up looking for .git/ (fallback)
	if root := walkUpFor(start, ".git"); root != "" {
		return root
	}
	// Pass 3: start dir as fallback (warning handled by caller)
	return start
}

func walkUpFor(start, target string) string {
	dir := start
	for {
		candidate := filepath.Join(dir, target)
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
