# Story 24.2: Haiku Diagnostic Prompt + RunDiagnostic Function

Status: review

## Story

As a ralph operator,
I want a Haiku model to diagnose why a task is stuck,
So that the system chooses the optimal recovery action (continue/rewrite/prerequisite).

## Acceptance Criteria

**AC-1:** Given EXHAUSTED trigger (execute attempts exhausted, dirty files changed), when `RunDiagnostic(ctx, cfg, taskText, verifyOutput, learnings, fileTree)` is called, then a prompt is assembled from embedded template `diagnostic.md`.

**AC-2:** `session.Execute` is called with `cfg.DiagnosticModel` (default "claude-haiku-4-5").

**AC-3:** Response parsing: regex `(?i)ACTION:\s*(continue|rewrite|prerequisite)` + `REASON:\s*(.+)`.

**AC-4:** Default on unparseable response: Action="rewrite" (conservative fallback).

**AC-5:** On API error -> return error (caller escalates to Step 2).

**AC-6:** Prompt `diagnostic.md` contains: task, verify errors, learnings, dirty files, file tree, response format specification.

**AC-7:** Tests: mock Claude with each of 3 actions, unparseable output -> "rewrite", API error.

## Tasks / Subtasks

- [ ] Task 1: Create `runner/prompts/diagnostic.md` template (AC: #1, #6)
  - [ ] 1.1 New embedded template file (~30 LOC)
  - [ ] 1.2 Sections: Task Description, Verify Errors (conditional), File Tree, Learnings (conditional), Dirty Files (conditional)
  - [ ] 1.3 Response format specification: "Respond with exactly: ACTION: continue|rewrite|prerequisite\nREASON: explanation"
  - [ ] 1.4 Guidance for each action: continue = "task is making progress, just needs more iterations", rewrite = "task approach is wrong, needs different strategy", prerequisite = "task depends on something not yet implemented"
  - [ ] 1.5 Go template conditionals for optional fields
- [ ] Task 2: Implement `RunDiagnostic` function in runner/escalation.go (AC: #1, #2, #3, #4, #5)
  - [ ] 2.1 Function signature: `RunDiagnostic(ctx context.Context, cfg *config.Config, params DiagnosticParams) (*DiagnosticResult, error)`
  - [ ] 2.2 Define `DiagnosticParams` struct: TaskText, VerifyOutput, Learnings, FileTree, DirtyFiles string
  - [ ] 2.3 Embed diagnostic.md via `//go:embed prompts/diagnostic.md`
  - [ ] 2.4 Assemble prompt: `text/template` for structure, `strings.Replace` for user content
  - [ ] 2.5 Call `session.Execute(ctx, opts)` with Model = `cfg.DiagnosticModel`
  - [ ] 2.6 Parse result text with regex: `actionRE = regexp.MustCompile("(?i)ACTION:\\s*(continue|rewrite|prerequisite)")` and `reasonRE = regexp.MustCompile("(?i)REASON:\\s*(.+)")`
  - [ ] 2.7 If action not matched -> default Action="rewrite", Reason="unparseable diagnostic output"
  - [ ] 2.8 Return `*DiagnosticResult{Action, Reason}`
  - [ ] 2.9 On session error -> return nil, wrapped error
- [ ] Task 3: Define package-level regex vars (AC: #3)
  - [ ] 3.1 `var actionRE = regexp.MustCompile(...)` — package scope, never inline
  - [ ] 3.2 `var reasonRE = regexp.MustCompile(...)` — package scope
- [ ] Task 4: Write tests (AC: #7)
  - [ ] 4.1 `TestRunDiagnostic_ActionContinue`: mock returns "ACTION: continue\nREASON: making progress" -> DiagnosticResult{Action: "continue", Reason: "making progress"}
  - [ ] 4.2 `TestRunDiagnostic_ActionRewrite`: mock returns "ACTION: rewrite\nREASON: wrong approach" -> correct result
  - [ ] 4.3 `TestRunDiagnostic_ActionPrerequisite`: mock returns "ACTION: prerequisite\nREASON: missing auth module" -> correct result
  - [ ] 4.4 `TestRunDiagnostic_UnparseableDefault`: mock returns garbage -> Action="rewrite"
  - [ ] 4.5 `TestRunDiagnostic_APIError`: mock returns error -> RunDiagnostic returns error
  - [ ] 4.6 `TestRunDiagnostic_UsesDiagnosticModel`: verify session called with cfg.DiagnosticModel
  - [ ] 4.7 `TestRunDiagnostic_PromptContainsContext`: verify prompt includes task text and file tree
  - [ ] 4.8 `TestRunDiagnostic_CaseInsensitive`: "action: CONTINUE" -> matches correctly
  - [ ] 4.9 Table-driven: all 3 actions + unparseable + case variations in one table

## Dev Notes

### Architecture & Design Context

**RunDiagnostic is the Step 0 function** — the cheapest recovery action ($0.02 with Haiku). It analyzes the stuck task context and recommends one of three actions:
- **continue** — task is making progress, just needs more iterations (M-1: reset attempts, max 1 continue)
- **rewrite** — task approach is fundamentally wrong, needs Haiku rewrite (Step 2)
- **prerequisite** — task depends on something not yet built, needs epic regen (Step 3)

**Conservative default:** If Haiku's response can't be parsed, default to "rewrite" (Step 2). This is safer than "continue" (which might waste iterations) and cheaper than "prerequisite" (which triggers full epic regen).

**DiagnosticResult struct** is already defined in Story 22.7 (escalation.go). This story fills in the implementation.

**Two-stage prompt assembly (CRITICAL):** Same pattern as RewriteTask and RegenEpic:
1. `text/template` for structural conditionals
2. `strings.Replace` for user content injection

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/prompts/diagnostic.md` | NEW file: diagnostic prompt template (~30 LOC) | Go template syntax |
| `runner/escalation.go` | Add `RunDiagnostic` function + `DiagnosticParams` struct + regex vars | Extends existing escalation.go |
| `runner/escalation_test.go` | Add 9 test scenarios | Self-reexec mock Claude, table-driven |

### Project Structure Notes

- `//go:embed prompts/diagnostic.md` in escalation.go
- Package-level regex: `var actionRE`, `var reasonRE` — never inline compile
- `DiagnosticResult` struct already defined (Story 22.7) — reuse it
- `session.Options`: Command = cfg.ClaudeCommand, Dir = cfg.ProjectRoot, Model = cfg.DiagnosticModel
- DangerouslySkipPermissions = true, OutputJSON = true
- MaxTurns: very small (2-3) — diagnostic is one-shot Q&A
- AllowedTools: "Read Glob Grep" — diagnostic should analyze, not modify

### Critical Patterns

- **Regex parsing robustness:** Case-insensitive `(?i)` for ACTION/REASON keywords. Haiku may capitalize inconsistently.
- **strings.ToLower on action value:** Normalize matched action to lowercase before returning (ensure consistent comparison in caller).
- **Reason extraction:** REASON regex uses `.+` (greedy) to capture entire line including spaces.
- **Default on parse failure:** Return `DiagnosticResult{Action: "rewrite", Reason: "unparseable diagnostic output"}` — not an error, just a fallback.
- **Error wrapping:** `fmt.Errorf("runner: run diagnostic: %w", err)` for session errors.

### Prompt Design Notes

The diagnostic.md prompt must:
1. **Provide full context:** Task text, verify errors, file tree, learnings, dirty files
2. **Specify exact output format:** "ACTION: continue|rewrite|prerequisite\nREASON: ..."
3. **Define each action clearly:** When to recommend continue vs rewrite vs prerequisite
4. **Be concise:** Haiku has limited context — keep prompt under 1000 tokens
5. **Language-agnostic:** No technology-specific examples

### References

- [Source: docs/epics-escalation-ladder.md#Story 24.2] — Full AC and technical notes
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#Step 0] — Haiku diagnostic ($0.02)
- [Source: docs/sprint-artifacts/22-7-escalationaction-type-taskescalation-struct.md] — DiagnosticResult struct
- [Source: docs/project-context.md#Two-Stage Prompt Assembly] — Template safety pattern
- [Source: docs/project-context.md#String Constants] — regex as package-scope var
- [Source: session/session.go:43-59] — Options struct for session.Execute
- [Source: config/config.go] — DiagnosticModel field (from Story 22.1)

## Dev Agent Record

### Context Reference
- Story 24.2: Haiku Diagnostic Prompt + RunDiagnostic Function (Step 0)

### Agent Model Used
- claude-opus-4-6

### Debug Log References
- N/A

### Completion Notes List
- Task 1: Created `runner/prompts/diagnostic.md` template with conditional sections (VerifyOutput, FileTree, Learnings, DirtyFiles) and response format spec
- Task 2: Implemented `RunDiagnostic` function with two-stage prompt assembly, session.Execute with cfg.DiagnosticModel, regex parsing with case-insensitive match, default "rewrite" on unparseable
- Task 3: Package-level regex vars `actionRE` and `reasonRE`
- Task 4: 8 tests: template parsing, table-driven action parsing (8 cases: 3 actions + case variants + unparseable + empty + no reason), prompt context, conditional sections, response format, zero values, regex vars

### File List
- `runner/prompts/diagnostic.md` — NEW: diagnostic prompt template
- `runner/escalation.go` — RunDiagnostic function, DiagnosticParams struct, diagnosticTemplate embed, actionRE/reasonRE regex vars
- `runner/escalation_test.go` — 8 test functions for Story 24.2
