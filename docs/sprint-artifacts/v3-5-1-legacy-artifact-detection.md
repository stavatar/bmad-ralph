# Story v3-5.1: V1/v2 artifact detection

Status: done

## Story

As a developer,
I want ralph plan to detect legacy plan formats,
so that existing v1/v2 plans work without breaking after upgrade.

## Acceptance Criteria

**AC-7.1.1:** V1 sprint-tasks.md без epic-plan YAML -> validation skipped

**Given** v1 sprint-tasks.md (no epic-plan YAML frontmatter, plain markdown tasks)
**When** plan validates content
**Then** deterministic validation (ValidateEpicPlan) skipped
**And** warning logged to stderr (e.g., "legacy v1 format detected, validation skipped")
**And** AI review still works normally (reviewFn is NOT skipped)

**AC-7.1.2:** V2 plan with epic-plan YAML -> validation works normally

**Given** v2/v3 plan with epic-plan YAML frontmatter (epics: [...])
**When** plan validates content
**Then** ValidateEpicPlan runs normally
**And** all 9 deterministic checks applied as before

**AC-7.1.3:** Existing .ralph.yaml without new v3 fields -> defaults applied

**Given** .ralph.yaml created for v1/v2 (missing plan_validation_enabled, plan_reasoning_*, etc.)
**When** config loaded
**Then** applyPlanDefaults fills all missing fields with defaults
**And** plan works without errors (no nil pointer, no missing field panic)

## Tasks / Subtasks

- [x] Task 1: Implement IsLegacyFormat in plan/validate.go (AC: 7.1.1, 7.1.2)
  - [x] 1.1 Add `IsLegacyFormat(content []byte) bool` — quick check function
  - [x] 1.2 Detection logic: parse content for YAML frontmatter with `epics:` array
  - [x] 1.3 V1 format: plain markdown tasks without `---` YAML frontmatter -> return true
  - [x] 1.4 V2/V3 format: has `---` delimited YAML frontmatter with `epics:` field -> return false
  - [x] 1.5 Edge case: empty content -> return true (treated as legacy)
  - [x] 1.6 Pure function: no I/O, no side effects (matches ValidateEpicPlan pattern)
- [x] Task 2: Wire IsLegacyFormat into plan/plan.go (AC: 7.1.1)
  - [x] 2.1 In runPhase: before calling ValidateFn, check IsLegacyFormat(content)
  - [x] 2.2 If legacy: skip ValidateFn, log warning to ProgressWriter
  - [x] 2.3 Warning message format: `"[%s] legacy format detected, deterministic validation skipped\n"`
  - [x] 2.4 AI ReviewFn NOT affected — runs regardless of legacy format
  - [x] 2.5 Only affects epic-plan phase via LegacyCheck field in phaseOpts (tasks phase does not set LegacyCheck)
- [x] Task 3: Config defaults backward compatibility (AC: 7.1.3)
  - [x] 3.1 Verify applyPlanDefaults covers ALL v3-specific fields: PlanValidationEnabled, PlanReasoningGenerate, PlanReasoningReview, PlanReasoningPatch, PlanOutputPath, PlanSpecAnchoring, PlanMaxRetries, PlanMode
  - [x] 3.2 If any missing defaults found -> add them to applyPlanDefaults
  - [x] 3.3 Bool fields (PlanValidationEnabled): handled via defaults.yaml, not applyPlanDefaults (bool zero false vs user false indistinguishable)
- [x] Task 4: Tests for IsLegacyFormat (AC: 7.1.1, 7.1.2)
  - [x] 4.1 TestIsLegacyFormat_V1PlainMarkdown: plain `- [ ] task` lines without frontmatter -> true
  - [x] 4.2 TestIsLegacyFormat_V2WithYAML: content with `---\nepics:\n  - id: foo\n---` -> false
  - [x] 4.3 TestIsLegacyFormat_EmptyContent: empty byte slice -> true
  - [x] 4.4 TestIsLegacyFormat_YAMLWithoutEpics: YAML frontmatter but no `epics:` key -> true (legacy)
  - [x] 4.5 TestIsLegacyFormat_V3FullPlan: real v3 epic-plan content -> false
- [x] Task 5: Tests for legacy skip in runPhase (AC: 7.1.1)
  - [x] 5.1 Test that ValidateFn is NOT called when generated content is legacy format
  - [x] 5.2 Test that ReviewFn IS called even when content is legacy format
  - [x] 5.3 Test warning message written to ProgressWriter
- [x] Task 6: Test config backward compat (AC: 7.1.3)
  - [x] 6.1 TestLoadConfig_V1YamlNoV3Fields: .ralph.yaml without plan_* fields -> defaults applied, no error
  - [x] 6.2 Verify all DefaultPlan* constants are applied correctly

## Dev Notes

### Where IsLegacyFormat fits

`plan/validate.go` already contains `ValidateEpicPlan` and `ValidateTasksPlan`. The `IsLegacyFormat` function belongs here as a pre-validation guard — called before ValidateFn to determine if validation should run.

### Detection heuristic

V1 sprint-tasks.md: plain markdown with `- [ ]` task lines, no YAML frontmatter.
V2/V3 epic-plan: starts with `---` YAML frontmatter containing `epics:` array.

Simple check: look for `---` delimiter at start of content and `epics:` within YAML section. If absent -> legacy.

### Integration point in plan.go

In `runPhase` (line 142-149 of plan.go), the validation step is:
```go
if opts.ValidateFn != nil && cfg.PlanValidationEnabled {
    content, valWarnings, err = runValidationLoop(ctx, cfg, pw, opts, content)
```

Add IsLegacyFormat check:
```go
if opts.ValidateFn != nil && cfg.PlanValidationEnabled {
    if IsLegacyFormat([]byte(content)) {
        fmt.Fprintf(pw, "[%s] legacy format detected, deterministic validation skipped\n", opts.Name)
    } else {
        content, valWarnings, err = runValidationLoop(...)
    }
}
```

### Config backward compatibility

`applyPlanDefaults` already handles string/int fields. Bool fields use defaults.yaml because zero-value false is ambiguous. AC-7.1.3 is largely already covered by existing implementation — test verifies it.

### Out of scope

- Converting legacy formats to v3 (separate epic if needed)
- Warning about deprecated features (future story)
- Migration tooling
