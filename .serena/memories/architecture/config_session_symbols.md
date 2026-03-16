# Config & Session Package — Key Symbols

## config/
- `Config` struct — all configuration (YAML parsing, CLI overrides, defaults)
- `Validate()` — config validation (PlanMode enum, required fields)
- `Load()` — load from file with defaults fallback chain
- `constants.go` — regex patterns, limits, default values
- `errors.go` — ConfigError, custom error types
- `format.go` — output formatting utilities
- `pricing.go` — Claude model pricing data
- `prompt.go` — runner prompt embeddings via go:embed
- `defaults.yaml` — embedded default configuration

## session/
- `Session` struct — Claude CLI wrapper
- `Run()` — execute Claude session (os/exec + stdin delivery)
- `ParseResult()` — parse JSON output from Claude
- `SessionResult` — parsed session output (text, usage, metrics)
- `SessionMetrics` — token usage, cost, cache stats
- `Options` — session options (MaxTurns, AppendSystemPrompt, ReasoningLevel, etc.)

## Plan-specific config fields
- `PlanMode` — "bmad" | "single" | "auto"
- `PlanStack` — technology stack for prompt examples
- `PlanKnowledgeBridgeEnabled` — enable knowledge bridge in interleaved mode
- `PlanInterleaved` — enable interleaved plan+execute
- `PlanNoInteractive` — disable interactive prompts
