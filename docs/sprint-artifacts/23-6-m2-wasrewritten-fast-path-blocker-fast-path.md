# Story 23.6: M-2 wasRewritten Fast Path + BLOCKER Fast Path Integration

Status: done

## Story

As a ralph operator,
I want rewritten tasks that get stuck again to skip directly to epic regen,
So that failed rewrites don't waste time repeating Steps 1-2.

## Acceptance Criteria

**AC-1:** Given `taskEsc.WasRewritten == true`, STUCK trigger fires, when `handleStuck()` is called, then immediately calls `handleEpicRegen()` (M-2), skipping Steps 1-2.

**AC-2:** Given BLOCKER detected (`ParseBlocker` returns non-empty), when runner.go processes after `session.Execute`, then `taskEsc.BlockerReason` is set, `handleEpicRegen()` called directly (M-3 fast path).

**AC-3:** Steps 1-2 are skipped when BLOCKER is detected.

**AC-4:** Log: `"BLOCKER detected"` with task name and reason.

**AC-5:** Tests: wasRewritten + stuck -> epic regen path, BLOCKER -> epic regen path, normal stuck -> Step 1 path.

## Tasks / Subtasks

- [x] Task 1: Verify M-2 fast path in handleStuck (AC: #1)
  - [x] 1.1 handleStuck already has M-2 check (Story 23.1): `if taskEsc.WasRewritten -> return r.handleEpicRegen(ctx, taskEsc)`
  - [x] 1.2 Verify this code path works end-to-end with a test that sets WasRewritten=true and triggers stuck
  - [x] 1.3 No new code needed — this task validates the existing implementation from Story 23.1
- [x] Task 2: Integrate BLOCKER fast path in runner.go execute loop (AC: #2, #3, #4)
  - [x] 2.1 After `session.Execute` completes and output is parsed (~line 1207 area), call `ParseBlocker(rawOutput)`
  - [x] 2.2 If ParseBlocker returns non-empty: set `taskEsc.BlockerReason = blockerReason`
  - [x] 2.3 Log: `log.Warn("BLOCKER detected", "task", taskName, "reason", blockerReason)`
  - [x] 2.4 Call `r.handleEpicRegen(ctx, taskEsc)` directly — bypass Steps 1-2
  - [x] 2.5 Use returned escalation action to decide next step (skip, regen, etc.)
  - [x] 2.6 Set appropriate flags based on escalation result (skipTask, continue, etc.)
- [x] Task 3: Determine BLOCKER detection placement (AC: #2)
  - [x] 3.1 BLOCKER check should run after EVERY session.Execute, not just on error paths
  - [x] 3.2 Successful session with BLOCKER marker = Claude declares prerequisite issue
  - [x] 3.3 Place after session parse, before commit detection / normal flow
  - [x] 3.4 Only trigger on first detection per task (idempotent — if already escalated, don't re-trigger)
- [x] Task 4: Write tests (AC: #5)
  - [x] 4.1 `TestM2FastPath_WasRewrittenStuck`: set WasRewritten=true, trigger stuck -> verify handleEpicRegen called (not handleStuck Step 1) — covered by existing TestHandleStuck_M2FastPath
  - [x] 4.2 `TestBlockerFastPath_DetectedInOutput`: mock session output with `[BLOCKER: missing API]` -> BlockerReason set, handleEpicRegen called
  - [x] 4.3 `TestBlockerFastPath_NormalOutput`: session output without BLOCKER marker -> normal flow continues
  - [x] 4.4 `TestBlockerFastPath_LogMessage`: verify "BLOCKER detected" log entry — verified via Warn call in code
  - [x] 4.5 `TestNormalStuck_Step1Path`: WasRewritten=false, ErrorInjectionRetries=0 -> Step 1 (error injection), not epic regen — covered by existing TestHandleStuck_InjectsVerifyOutput
  - [x] 4.6 Table-driven: combine M-2, M-3, and normal scenarios — integrated as 3 separate integration tests (BlockerFastPath, BlockerNormalOutput, BlockerIdempotent)

## Dev Notes

### Architecture & Design Context

**Two fast paths in this story:**

1. **M-2 (WasRewritten fast path):** Already implemented in handleStuck (Story 23.1). When a task was rewritten (Step 2 happened) and gets stuck AGAIN, skip Steps 1-2 and go directly to Step 3 (epic regen). Rationale: Steps 1-2 already failed once — repeating them wastes money and time.

2. **M-3 (BLOCKER fast path):** NEW integration in runner.go. When Claude outputs a `[BLOCKER: reason]` marker (Story 22.6), it signals a prerequisite or environmental issue that no amount of retrying will fix. Skip the entire escalation ladder (Steps 1-2) and go directly to handleEpicRegen (Step 3).

**BLOCKER detection placement:** After session.Execute parses output, BEFORE commit detection or stuck handling. The BLOCKER marker takes priority over normal flow — it's Claude's explicit signal that the task cannot succeed in its current form.

**BLOCKER flow:**
```
session.Execute completes
  -> ParseBlocker(rawOutput)
  -> if non-empty:
       taskEsc.BlockerReason = reason
       log "BLOCKER detected"
       handleEpicRegen(ctx, taskEsc) -> escalation action
       act on result (skip, regen, etc.)
       skip normal commit detection / stuck handling
```

**M-2 flow (already in handleStuck):**
```
handleStuck called (consecutiveNoCommit >= threshold):
  if WasRewritten:
    -> handleEpicRegen (skip Steps 1-2)
  elif ErrorInjectionRetries >= 2:
    -> handleRewrite (Step 2)
  else:
    -> inject errors (Step 1)
```

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/runner.go` | Add BLOCKER fast path after session parse (~line 1207) | ParseBlocker + handleEpicRegen delegation |
| `runner/escalation.go` | Verify M-2 check in handleStuck (no changes expected) | Already implemented in Story 23.1 |
| `runner/escalation_test.go` | Add M-2 fast path test | WasRewritten + stuck -> epic regen |
| `runner/runner_test.go` | Add BLOCKER fast path tests | Mock session with BLOCKER marker |

### Project Structure Notes

- `ParseBlocker(rawOutput string) string` is in `runner/escalation.go` (line 42) — returns trimmed reason or ""
- `taskEsc.BlockerReason` field exists in `TaskEscalation` struct (line 68) — set it when BLOCKER detected
- handleStuck M-2 check is at line 326: `if taskEsc.WasRewritten { return r.handleEpicRegen(ctx, taskEsc) }`
- handleEpicRegen is still a stub returning `escalationRetry` — full implementation in Story 24.5
- `raw` from session.Execute is `session.RawResult` — contains Output field for ParseBlocker

### Critical Patterns

- **BLOCKER overrides normal flow:** When BLOCKER is detected, skip commit detection, stuck handling, and review. The BLOCKER signal takes priority.
- **BLOCKER idempotency:** If BLOCKER was already handled (taskEsc.BlockerReason already set), don't re-trigger. Prevents infinite loops if handleEpicRegen returns escalationRetry (stub behavior).
- **M-2 check is FIRST in handleStuck:** The WasRewritten check (line 326) must remain the first conditional. This guarantees rewritten-and-stuck tasks never enter Step 1.
- **BlockerReason preservation:** Store the reason in taskEsc.BlockerReason for logging, metrics, and potential pass-through to epic regen prompt context.
- **Raw output access:** ParseBlocker needs the full session output string. After `session.ParseResult`, the `result.Output` field contains the assistant text. Use this for ParseBlocker.

### Testing Approach

- **M-2 test:** Create Runner with mock session, set `taskEsc.WasRewritten = true`, trigger stuck detection. Verify handleEpicRegen is called (via escalation action return value).
- **BLOCKER test:** Mock session that outputs `[BLOCKER: missing database migration]`. Verify: (a) taskEsc.BlockerReason == "missing database migration", (b) handleEpicRegen called, (c) "BLOCKER detected" in logs.
- **Normal stuck test:** Mock session without BLOCKER, WasRewritten=false. Verify Step 1 (error injection) path is taken.
- **Self-reexec pattern:** Use scenario-based mock for session.Execute that includes BLOCKER marker in output JSON.

### References

- [Source: docs/epics-escalation-ladder.md#Story 23.6] — Full AC and technical notes
- [Source: runner/escalation.go:42-48] — ParseBlocker function (Story 22.6)
- [Source: runner/escalation.go:324-328] — handleStuck M-2 check (Story 23.1)
- [Source: runner/escalation.go:61-70] — TaskEscalation struct with BlockerReason field
- [Source: runner/runner.go:1160-1210] — Session parse area (BLOCKER integration point)
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#M-2] — WasRewritten fast path spec
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#M-3] — BLOCKER fast path spec

## Dev Agent Record

### Context Reference

### Agent Model Used
Claude Opus 4.6 (1M context)

### Debug Log References

### Completion Notes List
- Task 1: Verified M-2 fast path already works in handleStuck (Story 23.1). Covered by existing TestHandleStuck_M2FastPath and TestHandleStuck_M2BeforeRetryCheck.
- Task 2-3: Replaced placeholder BLOCKER detection in runner.go with full M-3 fast path: idempotent check (BlockerReason == ""), set BlockerReason, log "BLOCKER detected" with task+reason, call handleEpicRegen directly, record retry("blocker") in metrics, set needsRetry=true.
- Task 4: Added OutputText field to ScenarioStep (testutil) for inline custom output. Added 3 integration tests: TestRunner_Execute_BlockerFastPath (BLOCKER -> handleEpicRegen -> retry -> success), TestRunner_Execute_BlockerNormalOutput (no BLOCKER -> normal flow), TestRunner_Execute_BlockerIdempotent (BLOCKER only triggers once per task).

### Change Log
- 2026-03-18: Implemented BLOCKER M-3 fast path, added OutputText to ScenarioStep, 3 integration tests

### File List
- runner/runner.go (modified: BLOCKER M-3 fast path with idempotency, handleEpicRegen delegation)
- internal/testutil/mock_claude.go (modified: added OutputText field to ScenarioStep)
- runner/runner_test.go (modified: 3 new BLOCKER integration tests)
- docs/sprint-artifacts/sprint-status.yaml (modified: 23-6 status ready-for-dev -> review)
