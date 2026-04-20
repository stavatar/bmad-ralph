# Story 24.4: Epic Regen Prompt + RegenEpic Function

Status: done

## Story

As a ralph operator,
I want the system to regenerate remaining tasks of a failed epic,
So that stuck tasks get a fresh plan with different approach (Step 3).

## Acceptance Criteria

**AC-1:** Given Step 3 triggered (wasRewritten + stuck again, or BLOCKER, or prerequisite), when `RegenEpic(ctx, cfg, epicDesc, completedTasks, failedTask, verifyOutput, learnings)` is called, then a prompt is assembled from embedded template `regen-epic.md`.

**AC-2:** `session.Execute` is called with `cfg.RegenModel` (default "claude-sonnet-4-6").

**AC-3:** Output: full markdown with `- [ ]` tasks (new tasks for the epic).

**AC-4:** Prompt contains: epic description, completed tasks, failed task, failure reason, verify errors, learnings, code state.

**AC-5:** Instruction in prompt: "Do NOT generate identical tasks, change approach, break down differently."

**AC-6:** On session error -> return error.

**AC-7:** Tests: mock Claude, verify prompt contains completed tasks and failure reason, verify output parseable.

## Tasks / Subtasks

- [ ] Task 1: Create `runner/prompts/regen-epic.md` template (AC: #4, #5)
  - [ ] 1.1 New embedded template file (~50 LOC)
  - [ ] 1.2 Sections: Epic Description, Completed Tasks, Failed Task + Reason, Verify Errors, Learnings, Code State
  - [ ] 1.3 Output format: markdown task list with `- [ ]` items
  - [ ] 1.4 Clear instruction: "Do NOT generate identical tasks — change approach, break differently, consider alternative implementations"
  - [ ] 1.5 Go template conditionals: `{{if .VerifyOutput}}`, `{{if .Learnings}}` etc.
- [ ] Task 2: Implement `RegenEpic` function in runner/escalation.go (AC: #1, #2, #3, #6)
  - [ ] 2.1 Function signature: `RegenEpic(ctx context.Context, cfg *config.Config, params RegenEpicParams) (string, error)`
  - [ ] 2.2 Define `RegenEpicParams` struct: EpicDesc, CompletedTasks, FailedTask, FailureReason, VerifyOutput, Learnings string
  - [ ] 2.3 Embed regen-epic.md via `//go:embed prompts/regen-epic.md`
  - [ ] 2.4 Assemble prompt using two-stage pipeline: `text/template` for structure, then `strings.Replace` for user content
  - [ ] 2.5 Call `session.Execute(ctx, opts)` with Model = `cfg.RegenModel`, OutputJSON = true
  - [ ] 2.6 Parse session result, extract generated task text from output
  - [ ] 2.7 On session error -> return wrapped error: `fmt.Errorf("runner: regen epic: %w", err)`
- [ ] Task 3: Write tests (AC: #7)
  - [ ] 3.1 `TestRegenEpic_PromptContainsCompletedTasks`: verify assembled prompt includes completed tasks text
  - [ ] 3.2 `TestRegenEpic_PromptContainsFailureReason`: verify prompt includes failure reason
  - [ ] 3.3 `TestRegenEpic_UsesRegenModel`: verify session.Execute called with cfg.RegenModel
  - [ ] 3.4 `TestRegenEpic_SessionError`: mock returns error -> RegenEpic returns error
  - [ ] 3.5 `TestRegenEpic_PromptInstructsDifferentApproach`: prompt contains "NOT generate identical" or equivalent
  - [ ] 3.6 `TestRegenEpic_TemplateParses`: verify embedded template is valid Go template (no parse error)

## Dev Notes

### Architecture & Design Context

**RegenEpic is the Step 3 recovery function** — when Steps 1-2 fail (error injection + task rewrite), the entire epic's remaining tasks are regenerated with a fresh approach. This is the most expensive automated recovery ($0.30 per call with Sonnet).

**Two-stage prompt assembly (CRITICAL):** Per project-context.md, prompts use:
1. `text/template` for structural conditionals (`{{if .VerifyOutput}}`)
2. `strings.Replace` for user content injection (completed tasks, learnings, verify output)

This prevents template injection from user-controlled content. NEVER pass user content through `template.Execute`.

**RegenModel = Sonnet (not Haiku):** Epic regeneration requires understanding the full epic context, completed tasks, and failure reasons. Sonnet provides better reasoning for plan-level decisions than Haiku. Configurable via `cfg.RegenModel`.

**Output format:** The generated output is a markdown task list that will replace the remaining (unfinished) tasks of the epic in sprint-tasks.md. Completed tasks (marked `- [x]`) are preserved by the caller (Story 24.5).

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/prompts/regen-epic.md` | NEW file: epic regen prompt template (~50 LOC) | Go template syntax |
| `runner/escalation.go` | Add `RegenEpic` function + `RegenEpicParams` struct | Extends existing escalation.go |
| `runner/escalation_test.go` | Add 6 test scenarios | Self-reexec mock Claude |

### Project Structure Notes

- `//go:embed prompts/regen-epic.md` in escalation.go for template embedding
- `session.Options` construction: Command = cfg.ClaudeCommand, Dir = cfg.ProjectRoot, Model = cfg.RegenModel
- DangerouslySkipPermissions = true (non-interactive regen session)
- OutputJSON = true (parse session result for structured output)
- MaxTurns: small value (e.g., 5) since regen is one-shot generation, not iterative

### Critical Patterns

- **Two-stage prompt assembly:** Template variables (`{{.EpicDesc}}`) for structure, `strings.Replace` for user content. NEVER pass user content like completed tasks or learnings through template.Execute.
- **Error wrapping:** `fmt.Errorf("runner: regen epic: %w", err)` — consistent with project pattern
- **Session result parsing:** Use `session.ParseResult(raw, elapsed)` to extract actual text output from JSON
- **No os.ReadFile in runner/escalation.go:** Prompt template is embedded. File content (learnings, verify output) is passed as parameters by the caller.

### Prompt Design Notes

The regen-epic.md prompt must:
1. **Provide full context:** Epic goal, what's done, what failed, why it failed
2. **Include verify output:** Concrete error messages help generate better tasks
3. **Include learnings:** Accumulated project knowledge prevents repeating mistakes
4. **Explicitly forbid copies:** "Do NOT regenerate identical tasks" — force different approach
5. **Require task format:** Output must be `- [ ] Task description` format (machine-parseable)
6. **Language-agnostic:** No Go/JS/Python specifics in the prompt template

### References

- [Source: docs/epics-escalation-ladder.md#Story 24.4] — Full AC and technical notes
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#Step 3] — Epic regen ($0.30)
- [Source: docs/project-context.md#Two-Stage Prompt Assembly] — Template safety pattern
- [Source: session/session.go:43-59] — Options struct for session.Execute
- [Source: runner/prompt.go] — Existing prompt assembly patterns (AssemblePrompt)
- [Source: config/config.go] — RegenModel field (from Story 22.1)

## Dev Agent Record

### Context Reference

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
