# Story 22.1: Escalation Config Fields + Defaults + Validation

Status: done

## Story

As a ralph operator,
I want escalation ladder configuration fields with sensible defaults,
So that the escalation system is configurable without requiring manual setup.

## Acceptance Criteria

**AC-1:** Given config.go struct Config, when adding 7 new fields (VerifyCommand, MinProgressTurns, DiagnosticModel, RewriteModel, RegenModel, TailReplanMax, EscalationBudgetUSD), then all fields have correct YAML tags and Go types.

**AC-2:** 7 exported default constants defined:
- `DefaultMinProgressTurns = 3`
- `DefaultDiagnosticModel = "claude-haiku-4-5"`
- `DefaultRewriteModel = "claude-haiku-4-5"`
- `DefaultRegenModel = "claude-sonnet-4-6"`
- `DefaultTailReplanMax = 1`
- `DefaultEscalationBudgetUSD = 2.0`
- `DefaultVerifyOutputMax = 2000`

**AC-3:** `applyEscalationDefaults()` is called in `Load()` in 3 places alongside `applyPlanDefaults` (lines ~198, ~216, ~228).

**AC-4:** `Validate()` checks:
- `MinProgressTurns >= 0`
- `TailReplanMax >= 1`
- `EscalationBudgetUSD >= 0`

**AC-5:** `defaults.yaml` contains all 6 new default values (verify_command not included — empty string = disabled).

**AC-6:** `MinProgressTurns=0` in YAML is overwritten to default 3 (documented behavior, same pattern as `SerenaSyncMaxTurns`).

## Tasks / Subtasks

- [ ] Task 1: Add 7 new Config struct fields with YAML tags (AC: #1)
  - [ ] 1.1 Add fields before line 73 (FindingsChunkSize): VerifyCommand string, MinProgressTurns int, DiagnosticModel string, RewriteModel string, RegenModel string, TailReplanMax int, EscalationBudgetUSD float64
  - [ ] 1.2 Correct YAML tags: `verify_command`, `min_progress_turns`, `diagnostic_model`, `rewrite_model`, `regen_model`, `tail_replan_max`, `escalation_budget_usd`
- [ ] Task 2: Define 7 exported default constants (AC: #2)
  - [ ] 2.1 Add constants in existing `const (...)` block near line ~98, after plan defaults
- [ ] Task 3: Implement `applyEscalationDefaults()` function (AC: #3, #6)
  - [ ] 3.1 Create function with same pattern as `applyPlanDefaults`: zero-value check → set default
  - [ ] 3.2 MinProgressTurns: if `cfg.MinProgressTurns == 0` → set to `DefaultMinProgressTurns` (same semantics as SerenaSyncMaxTurns silent correction)
  - [ ] 3.3 TailReplanMax: if `cfg.TailReplanMax == 0` → set to `DefaultTailReplanMax`
  - [ ] 3.4 DiagnosticModel: if `cfg.DiagnosticModel == ""` → set to `DefaultDiagnosticModel`
  - [ ] 3.5 RewriteModel: if `cfg.RewriteModel == ""` → set to `DefaultRewriteModel`
  - [ ] 3.6 RegenModel: if `cfg.RegenModel == ""` → set to `DefaultRegenModel`
  - [ ] 3.7 EscalationBudgetUSD: if `cfg.EscalationBudgetUSD == 0` → set to `DefaultEscalationBudgetUSD`
  - [ ] 3.8 VerifyCommand: NO default — empty string = disabled, no correction needed
- [ ] Task 4: Wire `applyEscalationDefaults(cfg)` into `Load()` (AC: #3)
  - [ ] 4.1 Call after `applyPlanDefaults(cfg)` in all 3 Load() paths: no-config-file (line ~198), empty-yaml (line ~216), normal (line ~228)
- [ ] Task 5: Add validation rules to `Validate()` (AC: #4)
  - [ ] 5.1 MinProgressTurns: `if c.MinProgressTurns < 0` → error (0 already corrected to default by applyEscalationDefaults, but negative = invalid)
  - [ ] 5.2 TailReplanMax: `if c.TailReplanMax < 1` → error
  - [ ] 5.3 EscalationBudgetUSD: `if c.EscalationBudgetUSD < 0` → error
- [ ] Task 6: Update `defaults.yaml` (AC: #5)
  - [ ] 6.1 Add 6 entries: min_progress_turns, diagnostic_model, rewrite_model, regen_model, tail_replan_max, escalation_budget_usd
- [ ] Task 7: Write tests (all ACs)
  - [ ] 7.1 Test default constant values (7 tests, table-driven `TestEscalationDefaults_Values`)
  - [ ] 7.2 Test `applyEscalationDefaults` with zero-values → defaults applied
  - [ ] 7.3 Test `applyEscalationDefaults` with explicit non-zero values → preserved
  - [ ] 7.4 Test Validate: invalid MinProgressTurns (negative) → error with message content check
  - [ ] 7.5 Test Validate: invalid TailReplanMax (0 or negative) → error
  - [ ] 7.6 Test Validate: invalid EscalationBudgetUSD (negative) → error
  - [ ] 7.7 Test Validate: valid escalation fields → no error
  - [ ] 7.8 YAML roundtrip: write config with escalation fields, Load back, verify all populated
  - [ ] 7.9 MinProgressTurns=0 overwrite: YAML with `min_progress_turns: 0` → Load returns cfg with MinProgressTurns == DefaultMinProgressTurns
  - [ ] 7.10 VerifyCommand empty: YAML without verify_command → VerifyCommand == "" (no default applied)

## Dev Notes

### Architecture & Design Context

This is a **config leaf package** story — purely additive. No cross-package changes, no new dependencies.

**Pattern to follow:** Existing `applyPlanDefaults()` in `config/config.go:122-144`. Same structure: check for zero-value, apply exported constant. The `applyEscalationDefaults` function follows the exact same pattern.

**MinProgressTurns=0 semantics:** Zero is not a valid operational value (would mean "any session is progress"). Same pattern as `SerenaSyncMaxTurns < 1` → silently corrected to 5 (line 318-320). The correction happens in `applyEscalationDefaults`, NOT in `Validate()`. Validate() catches only truly invalid states (negative values).

**EscalationBudgetUSD=0 semantics:** Zero means "no budget limit" (disabled), same pattern as `budget_max_usd: 0`. Negative = invalid.

**VerifyCommand default:** Empty string = feature disabled. No default needed — user must explicitly set their test command (`go test ./...`, `npm test`, etc.) since it's project-specific.

### File Locations

| File | Action | Lines |
|------|--------|-------|
| `config/config.go` | Add 7 struct fields before FindingsChunkSize (line 73) | 26-78 |
| `config/config.go` | Add 7 exported constants after plan defaults (line ~106) | 98-106 |
| `config/config.go` | New function `applyEscalationDefaults(cfg *Config)` | After applyPlanDefaults |
| `config/config.go` | Wire into Load() — 3 call sites | ~198, ~216, ~228 |
| `config/config.go` | Add 3 validation checks in Validate() | After FindingsChunkSize validation (line ~347) |
| `config/defaults.yaml` | Add 6 new default values | End of file |
| `config/config_test.go` | Add 10 test scenarios | New test functions |

### Project Structure Notes

- Alignment with existing pattern: constants use `Default` prefix (e.g., `DefaultPlanMaxRetries`, `DefaultFindingsChunkSize`)
- YAML tags use snake_case (e.g., `yaml:"min_progress_turns"`)
- Validation errors follow `fmt.Errorf("config: validate: ...")` pattern
- All 3 Load() paths (no config file, empty YAML, normal) must call `applyEscalationDefaults`

### Critical Patterns from Code Quality Rules

- **Magic string defaults → exported constants:** Every default value MUST be an exported constant, not an inline literal (code-quality-patterns.md)
- **Enum field validation:** String fields with finite valid values (DiagnosticModel, RewriteModel, RegenModel) — NOT validated here since model names are free-form strings. Only empty-string correction via defaults.
- **Error wrapping consistency:** All error returns in Validate() use `fmt.Errorf("config: validate: ...")` prefix
- **Test naming:** `Test<Type>_<Method>_<Scenario>` — e.g., `TestConfig_Validate_InvalidMinProgressTurns`
- **Table-driven tests:** Group related scenarios into tables with `wantErr` and `wantErrContains` fields
- **Error tests MUST verify message content** via `strings.Contains`, not bare `err != nil`

### Testing Standards

- **Framework:** Go stdlib, no testify
- **Isolation:** `t.TempDir()` for YAML file tests
- **Assertions:** `if got != want { t.Errorf(...) }` pattern
- **Error assertions:** Check both `err != nil` AND `strings.Contains(err.Error(), "expected substring")`
- **Coverage target:** config package >80%
- **No mocks needed:** config is a leaf package with no external dependencies

### References

- [Source: docs/epics-escalation-ladder.md#Story 22.1] — Full AC and technical notes
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#Контекст для разработки] — Coding patterns and conventions
- [Source: config/config.go:98-106] — Existing plan default constants pattern
- [Source: config/config.go:122-144] — Existing applyPlanDefaults() pattern
- [Source: config/config.go:240-349] — Existing Validate() pattern
- [Source: config/config.go:318-320] — SerenaSyncMaxTurns silent correction pattern (MinProgressTurns analog)
- [Source: config/defaults.yaml] — Current defaults file (36 lines)
- [Source: docs/project-context.md#Config Immutability] — Config parsed once, never mutated at runtime

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List

- `config/config.go` — 7 struct fields, 7 constants, applyEscalationDefaults(), 3 Validate() checks, 3 Load() wiring
- `config/config_test.go` — 10 new test scenarios
- `config/defaults.yaml` — 6 new default values

### Review Follow-ups (AI)

- [ ] [AI-Review][MEDIUM] M3: DefaultVerifyOutputMax constant defined but no matching Config struct field — remove constant or add field when used [config/config.go:121]
- [ ] [AI-Review][MEDIUM] M4: applyEscalationDefaults overwrites EscalationBudgetUSD=0 to 2.0, but Dev Notes say 0=disabled — add doc comment explaining semantics difference from budget_max_usd [config/config.go:181-183]
