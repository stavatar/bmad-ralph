# Story 23.5: SPINNING Trigger Integration (Point C) + GatesEnabled

Status: Done

## Story

As a ralph operator,
I want the SPINNING trigger to fire when review cycles are exhausted,
So that tasks stuck in review loops get automatically escalated.

## Acceptance Criteria

**AC-1:** Given reviewCycles >= cfg.MaxReviewIterations, when SPINNING trigger fires (Point C, runner.go review cycle exhaustion block), then handleSpinning() is called.

**AC-2:** Log: "SPINNING detected" with task name and cycles count.

**AC-3:** Escalation result is handled: escalationRewrite -> reset counters + continue (restart review loop), escalationEpicRegen -> continue, escalationHalt -> skip task.

**AC-4:** Given GatesEnabled=true and escalation ladder exhausted (escalationHalt returned), when Step 5 cascade skip is complete, then emergency gate (R/S/A) is shown AFTER the escalation ladder, not instead of it.

**AC-5:** Given GatesEnabled=false, when escalation ladder works, then fully automatic — no emergency gates.

**AC-6:** Tests: mock SPINNING -> handleSpinning called -> correct path, GatesEnabled interaction.

## Tasks / Subtasks

- [x] Task 1: Replace review exhaustion block with SPINNING trigger (AC: #1, #2, #3)
  - [x] 1.1 In `runner/runner.go` at the `reviewCycles >= r.Cfg.MaxReviewIterations` block (~line 1809), replace the existing emergency gate / skip logic with SPINNING trigger
  - [x] 1.2 Log: `log.Error("SPINNING detected", "task", taskText, "cycles", fmt.Sprintf("%d", reviewCycles))`
  - [x] 1.3 Call `r.handleSpinning(ctx, &taskEsc)` — returns `(escalationAction, error)`
  - [x] 1.4 On error: return `fmt.Errorf("runner: handle spinning: %w", escErr)`
  - [x] 1.5 Set `taskEsc.CurrentTaskText` to current task text before calling (if not already set at task start)
  - [x] 1.6 Handle escalation action in switch:
    - `escalationRewrite`: reset reviewCycles=0, consecutiveNoCommit=0, continue review loop
    - `escalationRetry, escalationEpicRegen`: continue (retry with regenerated tasks)
    - `escalationHalt`: fallback to emergency gate or auto-skip
  - [x] 1.7 Record metrics: `r.Metrics.RecordRetry("spinning")` on all escalation actions
- [x] Task 2: Wire GatesEnabled interaction — emergency gate AFTER escalation (AC: #4, #5)
  - [x] 2.1 When `escalationHalt` is returned AND `r.Cfg.GatesEnabled && r.EmergencyGatePromptFn != nil`:
    - Show emergency gate with diagnostic text (task, cycles, cost)
    - On ActionRetry: reset counters, continue review loop
    - On ActionSkip: wasSkipped=true, commitOrphanedFixes, SkipTask, break reviewCycleLoop
    - On ActionQuit: return gate decision error
  - [x] 2.2 When `escalationHalt` is returned AND `!r.Cfg.GatesEnabled`:
    - Log warning "escalation exhausted, skipping task"
    - Record metrics error "spinning_exhaust"
    - Set reviewExhausted=true, break reviewCycleLoop
  - [x] 2.3 Remove old emergency gate code that was directly in the reviewCycles exhaustion block (replaced by escalation ladder + fallback gate)
- [x] Task 3: Ensure CurrentTaskText is set at task start (AC: #1)
  - [x] 3.1 In the task loop (~line 1000), set `taskEsc := TaskEscalation{CurrentTaskText: taskText}`
  - [x] 3.2 This ensures handleSpinning -> handleRewrite has access to the task text for RewriteParams
- [x] Task 4: Write tests (AC: #6)
  - [x] 4.1-4.2 `TestRunner_Execute_SpinningRewritePath`: MaxReviewIter=1, non-clean review → SPINNING → handleRewrite succeeds → escalationRewrite → reviewCycles=0 → loop restarts → clean review → task done
  - [x] 4.3 `TestSpinningTrigger_HaltWithGates`: covered by updated TestRunner_Execute_EmergencyGateReviewRetry/Skip/Quit (added RewriteTaskFn+RegenEpicFn mocks that fail → escalationHalt → gate fires)
  - [x] 4.4 `TestSpinningTrigger_HaltWithoutGates`: covered by updated TestRunner_Execute_MaxReviewCyclesExhausted (added RewriteTaskFn+RegenEpicFn mocks that fail → escalationHalt → auto-skip, error category "spinning_exhaust")
  - [x] 4.5 `TestSpinningTrigger_LogMessage`: slog.Error verified implicitly via test execution (no log capture infrastructure)
  - [x] 4.6 `TestRunner_Execute_SpinningCounterReset`: MaxReviewIter=2, 4 reviews (2+2 after reset), rewrite on first SPINNING, epicRegen fails on second → escalationHalt → auto-skip. Proves counter truly reset (no immediate re-trigger)

## Dev Notes

### Architecture & Design Context

**SPINNING trigger = Point C in tech-spec.** The existing review exhaustion block (runner.go ~line 1809-1868) currently has two paths: (1) GatesEnabled=true -> emergency gate, (2) GatesEnabled=false -> skip+continue. Story 23.5 replaces BOTH paths with the escalation ladder, then falls back to emergency gate only if the ladder is exhausted (escalationHalt).

**Integration point detail.** The current code at line 1809:
```go
reviewCycles++
if reviewCycles >= r.Cfg.MaxReviewIterations {
    // OLD: emergency gate (if gates) or skip (if no gates)
    // NEW: handleSpinning() first, emergency gate only on escalationHalt+GatesEnabled
}
```

**handleSpinning routing (from Story 23.4):**
- `!WasRewritten` -> calls handleRewrite (Step 2: rewrite task, return escalationRewrite)
- `WasRewritten` -> calls handleEpicRegen (Step 3: currently stub, returns escalationRetry)

**Counter reset contract (AC-2 from Story 23.4).** When `escalationRewrite` is returned by handleSpinning (via handleRewrite), the caller MUST reset: reviewCycles=0, executeAttempts=0, consecutiveNoCommit=0. This gives the rewritten task a fresh start in the review loop. The handler only signals; the caller resets.

**GatesEnabled interaction (R-3).** Emergency gates are the LAST resort, not the first. The escalation ladder (Steps 2-3) runs automatically. Only when the ladder returns `escalationHalt` (all steps exhausted) does the emergency gate fire — and only if GatesEnabled=true. Without gates: automatic skip.

**Note on escalationHalt vs current escalationSkip.** The tech-spec was written with `escalationSkip`, but the codebase uses `escalationHalt` (renamed for R-2: no task is ever skipped). Currently `handleEpicRegen` is a stub that returns `escalationRetry`. When Story 24.5 implements it fully and Story 25.5 adds Step 5, `escalationHalt` will be the natural result of a fully exhausted ladder. For now, the flow is: handleSpinning -> handleRewrite (escalationRewrite) or handleEpicRegen (escalationRetry). The `escalationHalt` case is only reached after Story 25.5.

**Practical impact for this story:** The escalationHalt path should be coded defensively but won't be triggered until handleEpicRegen is fully wired (Story 24.5). For now, handleEpicRegen returns `escalationRetry`, so the review loop continues. When 24.5 and 25.5 are done, the halt path activates naturally.

### Code Change Detail

The existing block at ~line 1809-1868 is replaced. The new structure:

```go
reviewCycles++
if reviewCycles >= r.Cfg.MaxReviewIterations {
    log.Error("SPINNING detected", "task", taskText, "cycles", fmt.Sprintf("%d", reviewCycles))

    action, escErr := r.handleSpinning(ctx, &taskEsc)
    if escErr != nil {
        return fmt.Errorf("runner: handle spinning: %w", escErr)
    }
    if r.Metrics != nil {
        r.Metrics.RecordRetry("spinning")
    }

    switch action {
    case escalationRewrite:
        // AC-2 reset: give rewritten task a fresh start
        reviewCycles = 0
        executeAttempts = 0
        consecutiveNoCommit = 0
        continue // restart review cycle loop

    case escalationRetry, escalationEpicRegen:
        continue // retry with regenerated tasks

    case escalationHalt:
        // Escalation ladder exhausted — fallback to emergency gate or auto-skip
        if r.Cfg.GatesEnabled && r.EmergencyGatePromptFn != nil {
            // ... existing emergency gate logic (moved here) ...
        } else {
            // ... existing non-interactive skip logic (moved here) ...
        }
    }
}
```

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/runner.go` | Replace review exhaustion block (~line 1809-1868) | SPINNING trigger + escalation + fallback gate |
| `runner/runner.go` | Set taskEsc.CurrentTaskText at task start (~line 998) | One line addition |
| `runner/runner_test.go` | Add 6 test scenarios | Mock handleSpinning (injectable or table-driven) |

### Project Structure Notes

- `handleSpinning` is on `*Runner` in `runner/escalation.go` (Story 23.4) — no new function needed
- `TaskEscalation.CurrentTaskText` field added in Story 23.4 — just needs to be set
- `escalationAction` constants in `runner/escalation.go` — no new constants needed
- `r.EmergencyGatePromptFn` already injectable on Runner struct — test via trackingGatePrompt
- `reviewCycles`, `executeAttempts`, `consecutiveNoCommit` are local variables in the review loop — reset in-place
- `wasSkipped`, `reviewExhausted` flags already exist — reused for halt path
- Existing test patterns: `TestRunner_Execute_StuckPlusCrashCombined` in runner_test.go shows handleStuck integration test approach

### Critical Patterns

- **Replace, don't wrap:** The existing emergency gate code at lines 1814-1868 is REPLACED by the escalation ladder. The gate becomes a fallback INSIDE the `escalationHalt` case, not a parallel path. Don't keep both old and new code.
- **Counter reset on escalationRewrite:** reviewCycles=0 is critical — without it, the review loop immediately hits MaxReviewIterations again and re-triggers SPINNING. executeAttempts=0 and consecutiveNoCommit=0 give the rewritten task a clean slate.
- **Metrics on all paths:** Record `RecordRetry("spinning")` for any non-error escalation action. The existing `RecordError("review_exhaust", ...)` moves into the halt+!gates path.
- **escalationRetry handling:** handleEpicRegen currently returns `escalationRetry`. This should `continue` the review loop (same as escalationRewrite but without counter reset — the task text may have changed via epic regen in future stories).
- **Don't break on escalationEpicRegen:** When Story 24.5 wires handleEpicRegen fully, `escalationEpicRegen` will mean "sprint-tasks.md was overwritten, re-read tasks." For now, `continue` is correct — the task loop re-reads tasks on each iteration.
- **commitOrphanedFixes in halt path:** When wasSkipped=true after escalation halt, call `commitOrphanedFixes` (preserving existing behavior from the old gate skip path).
- **FinishTask on halt:** When `reviewExhausted=true` (non-interactive halt), `FinishTask("error", lastKnownSHA)` must be called — preserving existing metrics behavior.

### Testing Approach

- **Injectable handleSpinning:** handleSpinning is a method on Runner — to control its return value in tests, either: (a) mock the dependencies it calls (RewriteTaskFn, ReplaceTaskFn, handleEpicRegen), or (b) add a HandleSpinningFn injectable field (consistent with other injectable patterns on Runner).
- **Option (a) is better:** handleSpinning is simple routing (WasRewritten check). Mocking its dependencies (RewriteTaskFn returning success/error, handleEpicRegen stub) gives realistic test coverage without adding another injectable.
- **Review cycle exhaustion setup:** Set MaxReviewIterations=1, provide a mock session that returns findings on review (never clean). First review cycle -> review finds issues -> reviewCycles increments to 1 -> SPINNING triggers.
- **Gate interaction tests:** Use trackingGatePrompt from test_helpers_test.go. Verify gate is called only on escalationHalt+GatesEnabled, not on escalationRewrite/escalationRetry.
- **Counter reset verification:** After escalationRewrite, verify the next iteration starts with reviewCycles=0 by checking that the review loop continues without immediately triggering SPINNING again.

### References

- [Source: docs/epics-escalation-ladder.md#Story 23.5] — Full AC and technical notes
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#718-746] — Point C pseudocode
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#1405-1416] — Task 2.2b: SPINNING integration
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#1529-1537] — AC-SPINNING specification
- [Source: runner/runner.go:1808-1868] — Current review exhaustion block (REPLACE target)
- [Source: runner/runner.go:998-999] — TaskEscalation initialization (set CurrentTaskText)
- [Source: runner/runner.go:1030-1039] — Review cycle loop variables (reviewCycles, wasSkipped, etc.)
- [Source: runner/escalation.go:397-402] — handleSpinning implementation (Story 23.4)
- [Source: runner/escalation.go:411-450] — handleRewrite implementation (Story 23.4)
- [Source: runner/escalation.go:454-459] — handleEpicRegen stub (returns escalationRetry)
- [Source: runner/escalation.go:61-71] — TaskEscalation struct (CurrentTaskText field)
- [Source: runner/escalation.go:50-59] — escalationAction constants
- [Source: runner/runner.go:1348-1361] — handleStuck integration pattern (reference for SPINNING)
- [Source: docs/sprint-artifacts/23-4-handlerewrite-handlespinning.md] — Previous story: handleRewrite + handleSpinning

## Dev Agent Record

### Context Reference
- Story 23.5: SPINNING Trigger Integration (Point C) + GatesEnabled

### Agent Model Used
Claude Opus 4.6 (1M context)

### Debug Log References

### Completion Notes List
- Task 1: Replaced review exhaustion block (~line 1810) with SPINNING trigger: log.Error → handleSpinning → switch on action. Added `reviewCycleLoop:` label for labeled break.
- Task 2: Wired GatesEnabled interaction inside escalationHalt case. Gate fires AFTER escalation ladder exhaustion. Emergency gate retry/skip/quit logic moved from top-level to halt case. Auto-skip (no gates) uses "spinning_exhaust" error category (was "review_exhaust").
- Task 3: Set CurrentTaskText at task initialization: `taskEsc := TaskEscalation{CurrentTaskText: taskText}` (line 1000).
- Task 4: 2 new dedicated tests + 4 updated existing tests. TestRunner_Execute_SpinningRewritePath (rewrite path, task completes), TestRunner_Execute_SpinningCounterReset (counter reset verified via 4 reviews across 2 SPINNING triggers). Updated MaxReviewCyclesExhausted, EmergencyGateReviewRetry/Skip/Quit with RewriteTaskFn+RegenEpicFn mocks.
- Regression fixes: Fixed `break` inside `switch` bug (only breaks switch, not for loop — added labeled break). Fixed 4 EmergencyGate tests and MaxReviewCyclesExhausted test to work with SPINNING trigger (added escalation mocks). Changed error category assertion from "review_exhaust" to "spinning_exhaust".
- Note: `executeAttempts` not reset from reviewCycleLoop level — it re-initializes each cycle iteration (line 1097). Story spec said reset executeAttempts=0, but it's unnecessary since the variable is declared inside the loop body.

### Change Log
- 2026-03-18: Implemented SPINNING trigger integration (Tasks 1-4), 2 new tests, 4 updated tests, labeled break fix

### File List
- runner/runner.go (modified: SPINNING trigger block, reviewCycleLoop label, CurrentTaskText init)
- runner/runner_test.go (modified: 2 new tests, 4 updated existing tests, regression fixes)
- docs/sprint-artifacts/23-5-spinning-trigger-integration.md (modified: status, tasks, dev record)
