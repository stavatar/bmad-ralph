# Story 26.3: Execute prompt — ENV_SETUP/ENV_BLOCKED mandatory protocol

Status: done

## Story

As a ralph runner,
I want the execute prompt to instruct executor about ENV_SETUP/ENV_BLOCKED signals,
So that executor reports environment issues in a parseable format instead of trying to fix them.

## Acceptance Criteria

**AC-1:** execute.md contains a section "Environment Issues" with mandatory ENV_SETUP/ENV_BLOCKED protocol instructions.

**AC-2:** Rule 6 in 999-Rules is updated: "Do NOT install dependencies or tools YOURSELF — signal [ENV_SETUP] and stop session."

**AC-3:** Prompt contains 3 examples of ENV_SETUP: missing package, tool not in PATH, codegen not run.

**AC-4:** Prompt contains 2 examples of ENV_BLOCKED: missing secret/env var, external service down.

**AC-5:** Prompt contains instruction: "After writing [ENV_SETUP] or [ENV_BLOCKED] — stop immediately. Do NOT attempt to fix the issue yourself."

**AC-6:** ENV_SETUP and BLOCKER are mutually exclusive: ENV_SETUP = environment broken but task is correct, BLOCKER = task impossible even with perfect environment. This distinction is documented in the prompt.

**AC-7:** Tests: prompt contains "Environment Issues" section, contains all 5 examples, rule 6 updated text, stop instruction present.

## Tasks / Subtasks

- [x] Task 1: Add "Environment Issues" section to execute.md (AC: #1, #3, #4, #5, #6)
  - [x] 1.1 Add section between "BLOCKER Signal" and "SCOPE BOUNDARY" sections
  - [x] 1.2 Write ENV_SETUP format: `[ENV_SETUP: description | fix_command]`
  - [x] 1.3 Write ENV_BLOCKED format: `[ENV_BLOCKED: description]`
  - [x] 1.4 Add 3 ENV_SETUP examples: missing npm package, tool not in PATH, codegen not run
  - [x] 1.5 Add 2 ENV_BLOCKED examples: missing secret/env var, external service down
  - [x] 1.6 Add stop instruction: "After writing signal — stop immediately"
  - [x] 1.7 Add distinction paragraph: ENV_SETUP vs BLOCKER (when to use each)
- [x] Task 2: Update Rule 6 in 999-Rules (AC: #2)
  - [x] 2.1 Current: "Do NOT install or add dependencies not specified in the task or project configuration."
  - [x] 2.2 New: "Do NOT install dependencies or tools YOURSELF — signal [ENV_SETUP: description | fix_command] and stop the session. The orchestrator will create a dedicated fix task."
- [x] Task 3: Write prompt tests (AC: #7)
  - [x] 3.1 `TestExecutePrompt_EnvIssuesSection`: assembled prompt contains "Environment Issues"
  - [x] 3.2 `TestExecutePrompt_EnvSetupExamples`: prompt contains all 3 ENV_SETUP examples
  - [x] 3.3 `TestExecutePrompt_EnvBlockedExamples`: prompt contains both ENV_BLOCKED examples
  - [x] 3.4 `TestExecutePrompt_Rule6Updated`: rule 6 contains "signal [ENV_SETUP]" text
  - [x] 3.5 `TestExecutePrompt_EnvStopInstruction`: prompt contains stop instruction text
  - [x] 3.6 `TestExecutePrompt_EnvVsBlockerDistinction`: prompt distinguishes ENV_SETUP from BLOCKER

## Dev Notes

### Architecture & Design Context

**Prompt modification only — no Go code changes.** This story modifies `runner/prompts/execute.md` (Go template) and adds test assertions in `runner/prompt_test.go`. No runtime behavior changes.

**Section placement:** The "Environment Issues" section goes between the existing "BLOCKER Signal" section (line ~72) and "SCOPE BOUNDARY" section (line ~84). This groups all signal protocols together: BLOCKER for task issues, ENV_SETUP/ENV_BLOCKED for environment issues.

**Rule 6 update rationale:** Current Rule 6 says "Do NOT install or add dependencies not specified in the task." This is too passive — executor still tries workarounds (npx, manual PATH tweaks) instead of signaling. The updated rule explicitly directs executor to signal [ENV_SETUP] and stop.

**ENV_SETUP vs BLOCKER distinction is critical:** Without clear guidance, executor will use BLOCKER for env issues (wrong — BLOCKER halts the run). ENV_SETUP triggers auto-recovery, BLOCKER triggers escalation. The prompt must make this difference explicit with examples.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/prompts/execute.md` | Add "Environment Issues" section + update Rule 6 | Between BLOCKER Signal and SCOPE BOUNDARY |
| `runner/prompt_test.go` | Add 6 test assertions | In existing prompt test infrastructure |

### Project Structure Notes

- execute.md is a Go `text/template` — it uses `{{- if .HasFindings}}` style conditionals
- The new "Environment Issues" section is unconditional (always present)
- Tests use `config.AssemblePrompt` to render the template, then assert substrings
- Follow existing prompt test patterns in `runner/prompt_test.go`

### Critical Patterns

- **Template trim markers:** If adding `{{- if -}}` blocks, ensure trim markers are applied correctly (test-templates-review.md).
- **Continuous bullet lists:** No blank lines between related instructions in LLM prompts (test-templates-review.md).
- **DRY in prompts:** Keep ENV_SETUP/ENV_BLOCKED format specification in ONE place, not duplicated in multiple sections.
- **Discriminating assertions:** Test assertions must use unique substrings that distinguish ENV section from BLOCKER section (test-assertions-prompt.md).
- **Absence checks use precise phrases:** Don't use single-word assertions like "environment" — use "Environment Issues" or "[ENV_SETUP:" for specificity.

### References

- [Source: docs/epics-env-auto-recovery.md#Story 26.3] — Full AC and context
- [Source: docs/sprint-artifacts/tech-spec-env-auto-recovery.md#Story 26.3] — Tech-spec AC details
- [Source: runner/prompts/execute.md:72-82] — BLOCKER Signal section (adjacent to new section)
- [Source: runner/prompts/execute.md:33] — Rule 6 (to be updated)
- [Source: runner/prompt_test.go] — Existing prompt test patterns
