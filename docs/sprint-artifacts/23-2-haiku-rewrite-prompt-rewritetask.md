# Story 23.2: Haiku Rewrite Prompt + RewriteTask Function

Status: review

## Story

As a ralph operator,
I want a Haiku model to rewrite stuck tasks with corrected file paths and approaches,
So that the rewritten task has a better chance of succeeding (Step 2 — Haiku session).

## Acceptance Criteria

**AC-1:** Given a task needs rewrite (Step 2), when `RewriteTask(ctx, cfg, taskText, verifyOutput, learnings, fileTree)` is called, then a prompt is assembled from embedded template `rewrite.md` with placeholders TaskText, VerifyOutput, FileTree, Learnings.

**AC-2:** `session.Execute` is called with `cfg.RewriteModel` (default "claude-haiku-4-5").

**AC-3:** Full stdout = new task text (strip leading/trailing whitespace).

**AC-4:** Backup of original is saved to `.ralph/task-originals/{sha256[:12]}.md`.

**AC-5:** On session error -> return error (caller escalates to Step 3).

**AC-6:** Prompt `rewrite.md` contains: original task, verify errors, file tree, learnings, instruction "output ONLY the rewritten text".

**AC-7:** Tests: mock Claude with rewritten output, verify backup created, verify prompt contains task and errors.

## Tasks / Subtasks

- [ ] Task 1: Create `runner/prompts/rewrite.md` template (AC: #1, #6)
  - [ ] 1.1 New embedded template file (~40 LOC)
  - [ ] 1.2 Sections: Original Task, Verify Errors (conditional), File Tree, Learnings (conditional)
  - [ ] 1.3 Instruction: "Output ONLY the rewritten task text. No explanations, no markdown fences."
  - [ ] 1.4 Guidance: "Fix file paths, correct approach, break into smaller steps if needed"
  - [ ] 1.5 Go template conditionals: `{{if .VerifyOutput}}`, `{{if .Learnings}}`
- [ ] Task 2: Implement `RewriteTask` function in runner/escalation.go (AC: #1, #2, #3, #4, #5)
  - [ ] 2.1 Function signature: `RewriteTask(ctx context.Context, cfg *config.Config, params RewriteParams) (string, error)`
  - [ ] 2.2 Define `RewriteParams` struct: TaskText, VerifyOutput, Learnings, FileTree string
  - [ ] 2.3 Embed rewrite.md via `//go:embed prompts/rewrite.md`
  - [ ] 2.4 Assemble prompt: `text/template` for structure, `strings.Replace` for user content
  - [ ] 2.5 Create backup: `os.MkdirAll(filepath.Join(cfg.ProjectRoot, ".ralph", "task-originals"), 0755)`
  - [ ] 2.6 Compute hash: `sha256.Sum256([]byte(params.TaskText))`, use first 12 hex chars for filename
  - [ ] 2.7 Write backup: `os.WriteFile(backupPath, []byte(params.TaskText), 0644)`
  - [ ] 2.8 Call `session.Execute(ctx, opts)` with Model = `cfg.RewriteModel`
  - [ ] 2.9 Parse result, extract text, `strings.TrimSpace` the output
  - [ ] 2.10 On session error -> return wrapped error
- [ ] Task 3: Write tests (AC: #7)
  - [ ] 3.1 `TestRewriteTask_ReturnsRewrittenText`: mock Claude returns new text, verify returned trimmed
  - [ ] 3.2 `TestRewriteTask_BackupCreated`: verify `.ralph/task-originals/{hash}.md` exists with original content
  - [ ] 3.3 `TestRewriteTask_PromptContainsTask`: verify assembled prompt includes original task text
  - [ ] 3.4 `TestRewriteTask_PromptContainsErrors`: verify prompt includes verify output when provided
  - [ ] 3.5 `TestRewriteTask_UsesRewriteModel`: verify session.Execute called with cfg.RewriteModel
  - [ ] 3.6 `TestRewriteTask_SessionError`: mock returns error -> RewriteTask returns error
  - [ ] 3.7 `TestRewriteTask_TemplateParses`: verify embedded template parses without error

## Dev Notes

### Architecture & Design Context

**RewriteTask is the Step 2 recovery function** — when error injection (Step 1) fails to unblock the task, Haiku rewrites the task text with corrected file paths, different approaches, and smaller steps. This is cheap ($0.05) and fast.

**Why Haiku (not Sonnet/Opus):** Task rewriting is a focused transformation — take existing task + error context and produce a better version. Haiku is sufficient for this and keeps costs low. If rewrite also fails, Step 3 (Sonnet epic regen) provides deeper analysis.

**Backup before rewrite:** Original task text is saved to `.ralph/task-originals/{sha256[:12]}.md` before replacement. This enables:
1. Debugging — compare original vs rewritten to understand what changed
2. Rollback — if rewrite makes things worse, original is recoverable
3. Audit trail — track which tasks were rewritten

**Two-stage prompt assembly (CRITICAL):** Per project-context.md:
1. `text/template` for structural conditionals
2. `strings.Replace` for user content (task text, verify output, learnings, file tree)

User content like task text may contain `{{` which would break template.Execute.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/prompts/rewrite.md` | NEW file: rewrite prompt template (~40 LOC) | Go template syntax |
| `runner/escalation.go` | Add `RewriteTask` function + `RewriteParams` struct | Extends existing escalation.go |
| `runner/escalation_test.go` | Add 7 test scenarios | Self-reexec mock Claude |

### Project Structure Notes

- `//go:embed prompts/rewrite.md` in escalation.go
- `crypto/sha256` for hash (stdlib, no new dep)
- `encoding/hex` for hex encoding
- `session.Options`: Command = cfg.ClaudeCommand, Dir = cfg.ProjectRoot, Model = cfg.RewriteModel
- DangerouslySkipPermissions = true, OutputJSON = true
- MaxTurns: small (3-5) — rewrite is one-shot generation
- Backup dir: `.ralph/task-originals/` relative to ProjectRoot

### Critical Patterns

- **Hash truncation:** `sha256[:12]` hex chars = 6 bytes = sufficient uniqueness for task backups. Full SHA256 (64 chars) is unnecessarily long for filenames.
- **Backup BEFORE session call:** Write backup first, then call session. If session fails, backup is still available.
- **os.MkdirAll idempotent:** Safe to call every time — creates dir if not exists, no-op if exists.
- **Strip whitespace from output:** Haiku may add leading/trailing newlines. `strings.TrimSpace` normalizes.
- **Error wrapping:** `fmt.Errorf("runner: rewrite task: %w", err)` for all error paths.

### Prompt Design Notes

The rewrite.md prompt must:
1. **Show the original task clearly:** So Haiku knows what to improve
2. **Include verify errors:** Concrete test failures guide the rewrite
3. **Include file tree:** Corrects wrong file paths (common stuck reason)
4. **Include learnings:** Project-specific knowledge prevents repeated mistakes
5. **Output format strict:** "Output ONLY the rewritten task text" — no explanations, no fences
6. **Language-agnostic:** No technology-specific examples in template

### References

- [Source: docs/epics-escalation-ladder.md#Story 23.2] — Full AC and technical notes
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#Step 2] — Haiku rewrite ($0.05)
- [Source: docs/project-context.md#Two-Stage Prompt Assembly] — Template safety pattern
- [Source: session/session.go:43-59] — Options struct for session.Execute
- [Source: config/config.go] — RewriteModel field (from Story 22.1)
- [Source: runner/escalation.go] — Existing escalation functions (ParseBlocker, RunVerifyCommand)

## Dev Agent Record

### Context Reference
- Story 23.2: Haiku Rewrite Prompt + RewriteTask Function (Step 2)

### Agent Model Used
- claude-opus-4-6

### Debug Log References
- N/A

### Completion Notes List
- Task 1: Created `runner/prompts/rewrite.md` template with conditional sections (VerifyOutput, FileTree, Learnings)
- Task 2: Implemented `RewriteTask` function with backup to `.ralph/task-originals/{sha256[:12]}.md`, two-stage prompt assembly, session.Execute with cfg.RewriteModel
- Task 2: Added `HasFileTree` and `HasDirtyFiles` bool fields to `config.TemplateData`
- Task 3: 7 tests covering template parsing, prompt content, conditional sections, output instruction, backup creation, zero values

### File List
- `runner/prompts/rewrite.md` — NEW: rewrite prompt template
- `runner/escalation.go` — RewriteTask function, RewriteParams struct, rewriteTemplate embed
- `runner/escalation_test.go` — 7 test scenarios for Story 23.2
- `config/prompt.go` — HasFileTree, HasDirtyFiles added to TemplateData
