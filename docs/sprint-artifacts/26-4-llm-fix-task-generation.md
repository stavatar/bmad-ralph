# Story 26.4: LLM fix-task generation via replan model

Status: done

## Story

As a ralph runner,
I want to generate fix-task text through LLM (replan model),
So that fix-tasks include full context about what to install, verify, and commit.

## Acceptance Criteria

**AC-1:** `GenerateEnvFixTask(ctx context.Context, cfg *config.Config, issue EnvIssue, failedTask string) (string, error)` calls the replan model to generate a fix-task description.

**AC-2:** The prompt sent to the LLM includes: environment issue description, category, suggested fix command, and the text of the failing task for context.

**AC-3:** The generated fix-task text contains: what to install/configure, how to verify it works, what to commit.

**AC-4:** The returned task text contains `[skip-review]` marker — appended by `GenerateEnvFixTask` if LLM omits it.

**AC-5:** If the env issue came from JSONL detection (not executor signal), the prompt includes the raw error text from the JSONL for additional context.

**AC-6:** `retryEscalationCall` (5s backoff) wraps the LLM session call for model fallback on API errors.

**AC-7:** Given LLM API is unavailable, when `GenerateEnvFixTask` is called, then it returns a wrapped error after retry attempts (no panic).

**AC-8:** Tests: mock LLM returns task text, verify [skip-review] present in output, verify prompt contains issue details, verify error handling on LLM failure.

## Tasks / Subtasks

- [x] Task 1: Create env-fix prompt template (AC: #2, #3, #5)
  - [x] 1.1 Create `runner/prompts/env-fix.md` — Go template for env-fix task generation
  - [x] 1.2 Template placeholders: `__ENV_CATEGORY__`, `__ENV_DETAIL__`, `__ENV_FIX_CMD__`, `__FAILED_TASK__`
  - [x] 1.3 Optional placeholder: `__RAW_ERROR__` (present when issue from JSONL detection)
  - [x] 1.4 Prompt instructs LLM: output a single task description (what to install, verify command, commit guidance)
  - [x] 1.5 Embed template via `//go:embed prompts/env-fix.md`
- [x] Task 2: Implement `GenerateEnvFixTask` function (AC: #1, #4, #6, #7)
  - [x] 2.1 Add to `runner/escalation.go` next to existing LLM call functions (RegenEpic, RewriteTask)
  - [x] 2.2 Build replacements map from EnvIssue fields + failedTask
  - [x] 2.3 Assemble prompt via `config.AssemblePrompt`
  - [x] 2.4 Create session.Options: ClaudeCommand, Dir, Prompt, MaxTurns=5, Model=cfg.RegenModel, OutputJSON=false
  - [x] 2.5 Wrap session.Execute call in `r.retryEscalationCall` for 5s backoff
  - [x] 2.6 Parse result via `session.ParseResult`, extract Output
  - [x] 2.7 If output does not contain `[skip-review]`, append it
  - [x] 2.8 Return trimmed output
  - [x] 2.9 Error wrapping: `fmt.Errorf("runner: gen env fix: %w", err)`
- [x] Task 3: Add `RawError` field to EnvIssue for JSONL context (AC: #5)
  - [x] 3.1 Add `RawError string` field to `EnvIssue` struct in `runner/env_detect.go`
  - [x] 3.2 In `DetectEnvIssues`, populate RawError with the first matched error text
  - [x] 3.3 In prompt assembly: include `__RAW_ERROR__` only if RawError is non-empty
- [x] Task 4: Write tests (AC: #8)
  - [x] 4.1 `TestGenerateEnvFixTask_Success`: mock session returns task text → verify [skip-review] in output
  - [x] 4.2 `TestGenerateEnvFixTask_AddsSkipReview`: mock session returns text WITHOUT [skip-review] → function appends it
  - [x] 4.3 `TestGenerateEnvFixTask_PromptContainsContext`: verify assembled prompt contains env category, detail, fix cmd
  - [x] 4.4 `TestGenerateEnvFixTask_RawErrorIncluded`: when RawError set → prompt contains raw error text
  - [x] 4.5 `TestGenerateEnvFixTask_LLMFailure`: mock session returns error → wrapped error returned
  - [x] 4.6 `TestGenerateEnvFixTask_RetryOnFailure`: first call fails, retry succeeds → success returned

## Dev Notes

### Architecture & Design Context

**GenerateEnvFixTask follows the same pattern as RegenEpic and RewriteTask** — assemble prompt from template, call session.Execute with replan model, parse result. The only difference is the prompt content and the [skip-review] marker enforcement.

**Method vs function:** GenerateEnvFixTask should be a method on `*Runner` (not a standalone function) because it needs `r.retryEscalationCall` for retry logic. This matches `handleRewrite` and `handleEpicRegen` patterns.

**[skip-review] enforcement:** The LLM prompt instructs it to include `[skip-review]` in the generated task. However, LLMs are not reliable at following format instructions 100% of the time. `GenerateEnvFixTask` checks the output and appends `[skip-review]` if missing — belt-and-suspenders approach.

**RegenModel usage:** The fix-task is generated using `cfg.RegenModel` (same model used for epic regeneration and task rewriting). This is intentional — fix-tasks need to understand project context and write coherent instructions, which requires a capable model.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/prompts/env-fix.md` | Create new prompt template | Embedded via `//go:embed` |
| `runner/escalation.go` | Add GenerateEnvFixTask method + embed var | Next to RegenEpic/RewriteTask |
| `runner/env_detect.go` | Add RawError field to EnvIssue | Extend existing struct from Story 26.2 |
| `runner/escalation_test.go` | Add 6 test scenarios | Mock session via ClaudeCommand |

### Project Structure Notes

- `GenerateEnvFixTask` is a method on `*Runner` — access to `retryEscalationCall`, `logger`, etc.
- Template uses same `config.AssemblePrompt` mechanism as other escalation prompts
- `config.TemplateData` may need a `HasRawError bool` field for conditional template section
- Uses `session.Options.Model = cfg.RegenModel` — same model for all escalation LLM calls
- Error path: LLM failure → retryEscalationCall retries once → if both fail → return error to caller (Story 26.7 decides fallback)

### Critical Patterns

- **retryEscalationCall wrapping:** The session.Execute call MUST be inside `retryEscalationCall`. Direct calls without retry will fail on transient API errors (Story 24.6 pattern).
- **Output format:** `session.Execute` returns raw JSON when `OutputJSON=true`. For GenerateEnvFixTask, use `OutputJSON=false` — we want the raw text output as the task description.
- **Error wrapping consistency:** `fmt.Errorf("runner: gen env fix: %w", err)` — all error returns use same prefix.
- **MaxTurns=5:** Same as RegenEpic — the LLM only needs to write text, not execute code. 5 turns is generous.
- **DangerouslySkipPermissions=true:** Fix-task generation is a text-only session — no file modifications.
- **Test mock pattern:** Use `config.ClaudeCommand` override to point at mock binary that returns predetermined output (existing pattern in escalation_test.go).

### References

- [Source: docs/epics-env-auto-recovery.md#Story 26.4] — Full AC and context
- [Source: docs/sprint-artifacts/tech-spec-env-auto-recovery.md#Story 26.4] — Tech-spec AC details
- [Source: runner/escalation.go:141-186] — RegenEpic (LLM call pattern to follow)
- [Source: runner/escalation.go:199-269] — RewriteTask (LLM call pattern to follow)
- [Source: runner/escalation.go:381-407] — retryEscalationCall (retry wrapper)
- [Source: runner/escalation_test.go:1007-1160] — retryEscalationCall tests (test pattern)
