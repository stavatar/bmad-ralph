# Story 26.7: Orchestration — env detection → fix-task → retry (integration)

Status: done

## Story

As a developer using ralph,
I want ralph to automatically detect environment issues, create and execute fix-tasks, and retry the original task,
So that environment problems are resolved without manual intervention or wasted escalation attempts.

## Acceptance Criteria

**AC-1:** After execute session finishes with no_commit: if `ParseEnvSetup(output)` returns a result OR `DetectEnvIssues(jsonlPath)` finds patterns, then the env recovery path is triggered BEFORE stuck detection.

**AC-2:** Env recovery path flow: `GenerateEnvFixTask()` → `InsertTaskBefore()` → rescan tasks → execute fix-task → retry original task.

**AC-3:** Env recovery is called BEFORE stuck detection — it intercepts environment issues before the escalation ladder (handleStuck) has a chance to trigger.

**AC-4:** Max 2 env-fix per task — after 2nd unsuccessful env-fix, fallback to escalation ladder (STUCK trigger proceeds normally).

**AC-5:** `ENV_BLOCKED` signal → if `GatesEnabled`: human gate with env issue description → if `!GatesEnabled`: halt (same as escalationHalt).

**AC-6:** JSONL path for `DetectEnvIssues` is constructed from: `os.UserHomeDir()/.claude/projects/<project-path-with-dashes>/<SessionID>.jsonl` where `<project-path-with-dashes>` = `cfg.ProjectRoot` with `/`, `\`, `:` replaced by `-`.

**AC-7:** After successful env-fix task execution, sprint-tasks.md contains the fix-task as `- [x]` (audit trail — marked done by normal task completion flow).

**AC-8:** Integration tests: env-setup detected → fix task created and executed → original task retried; env-blocked → halt; max 2 env-fix → fallback to stuck; JSONL path construction.

## Tasks / Subtasks

- [x] Task 1: Implement JSONL path construction (AC: #6)
  - [x] 1.1 Add `BuildJSONLPath(projectRoot, sessionID string) (string, error)` to `runner/env_detect.go`
  - [x] 1.2 Use `os.UserHomeDir()` for home directory
  - [x] 1.3 Replace `/`, `\`, `:` with `-` in projectRoot to match Claude CLI convention
  - [x] 1.4 Construct: `homeDir/.claude/projects/<sanitized-root>/<sessionID>.jsonl`
  - [x] 1.5 Error wrapping: `fmt.Errorf("runner: build jsonl path: %w", err)` for UserHomeDir failure
- [x] Task 2: Implement env recovery check in execute loop (AC: #1, #3)
  - [x] 2.1 In `runner/runner.go`, BEFORE stuck detection block (~line 1488)
  - [x] 2.2 After no-commit detection (headAfter == cycleStartSHA, !worktreeChanged):
  - [x] 2.3 Call `ParseEnvSetup(sessionOutput)` and `ParseEnvBlocked(sessionOutput)`
  - [x] 2.4 If neither found, call `DetectEnvIssues(BuildJSONLPath(projectRoot, sessionID))`
  - [x] 2.5 If env issue found → enter env recovery path (Task 3)
  - [x] 2.6 If no env issue → continue to normal stuck detection
- [x] Task 3: Implement env recovery path (AC: #2, #4)
  - [x] 3.1 Check `taskEsc.EnvFixCount < 2` — if not, skip env recovery (fallback to stuck)
  - [x] 3.2 If ENV_SETUP signal: build EnvIssue from parsed description + fixCmd
  - [x] 3.3 If JSONL detection: use EnvIssue from DetectEnvIssues (take first)
  - [x] 3.4 Call `r.GenerateEnvFixTask(ctx, cfg, issue, taskText)` to get fix-task text
  - [x] 3.5 Call `InsertTaskBefore(tasksFile, taskText, fixTaskText)` to insert fix-task
  - [x] 3.6 Increment `taskEsc.EnvFixCount`, persist escalation state
  - [x] 3.7 Log: `"env recovery"` with `"category"`, `"fix_task"` keys
  - [x] 3.8 The fix-task will be picked up by normal task scanning on next iteration (ScanTasks)
  - [x] 3.9 Set `needsRetry = true` — re-enter the execute loop which will scan tasks and pick up fix-task first
- [x] Task 4: Implement ENV_BLOCKED handling (AC: #5)
  - [x] 4.1 If `ParseEnvBlocked` returns non-empty description:
  - [x] 4.2 If `cfg.GatesEnabled` → call `r.GatePromptFn` with env-blocked description
  - [x] 4.3 If `!cfg.GatesEnabled` → call `r.handleHalt(ctx, &taskEsc)` (same as escalation halt)
  - [x] 4.4 Log: `"env blocked"` with description
  - [x] 4.5 Add to escalation history: `EscalationStep{StepName: "ENV_BLOCKED", Action: "halt", Result: description}`
- [x] Task 5: Write integration tests (AC: #8)
  - [x] 5.1 `TestEnvRecovery_EnvSetup_FixAndRetry`: mock executor outputs ENV_SETUP → verify fix-task created, InsertTaskBefore called, retry happens
  - [x] 5.2 `TestEnvRecovery_JNSLDetection_FixAndRetry`: mock JSONL with env error → same flow
  - [x] 5.3 `TestEnvRecovery_EnvBlocked_Halt`: mock executor outputs ENV_BLOCKED → handleHalt called
  - [x] 5.4 `TestEnvRecovery_EnvBlocked_Gate`: GatesEnabled=true, ENV_BLOCKED → GatePromptFn called
  - [x] 5.5 `TestEnvRecovery_MaxEnvFix_FallbackToStuck`: EnvFixCount=2 → env recovery skipped, stuck detection fires
  - [x] 5.6 `TestBuildJSONLPath`: verify path construction with various projectRoot formats
  - [x] 5.7 `TestEnvRecovery_BeforeStuck`: verify env recovery runs BEFORE handleStuck in the code path

## Dev Notes

### Architecture & Design Context

**This is the integration story** — it wires together all pieces from Stories 26.1-26.6. The core logic goes into the execute loop in `runner/runner.go`, in the no-commit detection block.

**Insertion point is critical:** Env recovery MUST run BEFORE stuck detection (handleStuck). The current flow is:
```
no commit detected → worktreeChanged? → if not → consecutiveNoCommit++ → stuck threshold check → handleStuck
```
The new flow adds an env check BEFORE the stuck threshold check:
```
no commit detected → worktreeChanged? → if not → ENV CHECK → env found? → env recovery → needsRetry
                                                              → not found → consecutiveNoCommit++ → stuck check
```
This means `consecutiveNoCommit` is NOT incremented when an env issue is detected — env recovery is a separate path.

**Fix-task execution flow:** After `InsertTaskBefore`, the fix-task is just a normal `- [ ]` line in sprint-tasks.md. On the next iteration of the outer task loop, `ScanTasks` will pick it up as the first open task. The fix-task has `[skip-review]` marker so it executes fast (no review cycle). After fix-task completes (marked `- [x]`), the next scan picks up the original task for retry.

**JSONL detection as fallback:** The executor SHOULD signal `[ENV_SETUP]`, but LLMs are unreliable. JSONL detection provides a safety net. The priority is: executor signal first (immediate, no file I/O), JSONL detection second (requires file read, but catches silent env failures).

**ENV_BLOCKED is separate from BLOCKER:** BLOCKER = task is impossible (escalation ladder → epic regen). ENV_BLOCKED = environment needs human intervention (service down, missing secret). Different handling: BLOCKER goes through handleExhausted/handleEpicRegen, ENV_BLOCKED goes to gate/halt.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/runner.go` | Add env recovery logic in no-commit block | Before stuck detection (~line 1488) |
| `runner/env_detect.go` | Add BuildJSONLPath function | JSONL path construction |
| `runner/runner_test.go` | Add 7 integration tests | Mock sessions, verify full flow |

### Project Structure Notes

- The env recovery logic is inlined in the execute loop (not a separate method) — it's a short check + dispatch
- `sessionOutput` is available from `session.ParseResult` — the raw stdout of the execute session
- `sessionID` is available from `session.ParseResult().SessionID`
- `GatePromptFn` is a field on Runner — used for human gate prompts (existing infrastructure)
- `handleHalt` is an existing method on Runner — reused for ENV_BLOCKED without gates

### Critical Patterns

- **Env check BEFORE consecutiveNoCommit++:** If env issue detected, don't increment the no-commit counter. Env recovery is not a "stuck" scenario.
- **First signal wins:** If both ENV_SETUP and ENV_BLOCKED are present, ENV_BLOCKED takes priority (safer: human review).
- **JSONL errors are non-fatal:** If `DetectEnvIssues` fails (file not found, parse error), log warning and continue to normal stuck detection. JSONL is a best-effort fallback.
- **Fix-task text in sprint-tasks.md:** The inserted task text must be clean (no `- [ ]` prefix — InsertTaskBefore adds it).
- **Persist escalation state after env-fix:** Call `r.persistEscalation` after incrementing EnvFixCount for crash recovery.

### References

- [Source: docs/epics-env-auto-recovery.md#Story 26.7] — Full AC and context
- [Source: docs/sprint-artifacts/tech-spec-env-auto-recovery.md#Story 26.7] — Tech-spec AC details
- [Source: runner/runner.go:1462-1510] — No-commit detection block (integration point)
- [Source: runner/runner.go:1488-1509] — Stuck detection block (env check goes BEFORE this)
- [Source: runner/runner.go:581] — handleHalt (reused for ENV_BLOCKED)
- [Source: docs/sprint-artifacts/tech-spec-env-auto-recovery.md#Session JSONL] — JSONL path format
