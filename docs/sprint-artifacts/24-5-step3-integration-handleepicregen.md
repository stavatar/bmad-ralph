# Story 24.5: Step 3 Integration — handleEpicRegen Implementation

Status: Done

## Story

As a ralph operator,
I want epic regen to overwrite sprint-tasks.md and restart execution,
So that the fresh plan is picked up automatically.

## Acceptance Criteria

**AC-1:** Given `handleEpicRegen(ctx, taskEsc)` is called, when epic regen needed, then determines epicID from marker in sprint-tasks.md (epic headers `## Epic: <epicID>`).

**AC-2:** Calls `RegenEpic` with epic description, completed tasks, failed task.

**AC-3:** Overwrites the section of sprint-tasks.md for the given epic (completed tasks preserved).

**AC-4:** `epicRegenCount[epicID]++` (max 1 per epic, in-memory map on Runner struct).

**AC-5:** When `epicRegenCount[epicID] >= 1`, return `escalationSkip` (trigger Step 4/5 in caller).

**AC-6:** `runner.Run` re-reads sprint-tasks.md each iteration (line 979) -> new tasks are picked up automatically.

**AC-7:** Tests: trigger Step 3, verify sprint-tasks.md overwritten, verify counter, verify max 1.

## Tasks / Subtasks

- [x] Task 1: Add epicRegenCount map to Runner (AC: #4, #5)
  - [x] 1.1 Add `epicRegenCount map[string]int` field to Runner struct in `runner/runner.go`
  - [x] 1.2 Initialize in `NewRunner` or lazily in handleEpicRegen (nil check + make)
  - [x] 1.3 Map is in-memory only — resets on each `ralph run` invocation (not persisted)
- [x] Task 2: Implement epicID extraction from sprint-tasks.md (AC: #1)
  - [x] 2.1 Parse sprint-tasks.md to find epic header containing the current task
  - [x] 2.2 Pattern: `## Epic: <epicID>` headers divide the file into epic sections
  - [x] 2.3 Find which epic section contains the current task text
  - [x] 2.4 Extract epicID from the matching header
  - [x] 2.5 Helper function: `extractEpicID(tasksContent, taskText string) (string, error)`
  - [x] 2.6 On no match: return error `"runner: epic regen: cannot determine epic ID for task"`
- [x] Task 3: Extract epic section from sprint-tasks.md (AC: #3)
  - [x] 3.1 Parse the file into epic sections (header + tasks block)
  - [x] 3.2 For the target epic: separate completed tasks (`- [x]`) from open tasks (`- [ ]`)
  - [x] 3.3 Build `CompletedTasks` string from completed task lines
  - [x] 3.4 Build `FailedTask` string from the current failing task text
  - [x] 3.5 Helper function: `extractEpicSection(content, epicID string) (epicDesc, completedTasks string, err error)`
- [x] Task 4: Implement handleEpicRegen full logic (AC: #1, #2, #3, #4, #5)
  - [x] 4.1 Replace stub in `runner/escalation.go` with full implementation
  - [x] 4.2 Check `epicRegenCount[epicID] >= 1` FIRST: if already regen'd -> return `escalationSkip, nil`
  - [x] 4.3 Read sprint-tasks.md via `os.ReadFile(r.TasksFile)`
  - [x] 4.4 Call extractEpicID to find which epic owns the current task
  - [x] 4.5 Call extractEpicSection to get epic description and completed tasks
  - [x] 4.6 Gather context: `RunVerifyCommand(ctx, r.Cfg)`, `getLearningsContent(r.Cfg.ProjectRoot)`
  - [x] 4.7 Build `RegenEpicParams{EpicDesc, CompletedTasks, FailedTask, FailureReason: taskEsc.BlockerReason, VerifyOutput, Learnings}`
  - [x] 4.8 Call `RegenEpic(ctx, r.Cfg, params)` -> newTasksText
  - [x] 4.9 On RegenEpic error: return `escalationSkip, nil` (cannot regen -> skip to cascade)
  - [x] 4.10 Replace the epic section in sprint-tasks.md: keep completed tasks, replace open tasks with newTasksText
  - [x] 4.11 Write updated content back with `os.WriteFile(r.TasksFile, updated, 0644)`
  - [x] 4.12 Increment `r.epicRegenCount[epicID]++`
  - [x] 4.13 Return `escalationEpicRegen, nil`
- [x] Task 5: Write tests (AC: #7)
  - [x] 5.1 `TestHandleEpicRegen_OverwritesFile`: fixture sprint-tasks.md with epic section, mock RegenEpic -> verify file updated with new tasks
  - [x] 5.2 `TestHandleEpicRegen_PreservesCompleted`: verify `- [x]` tasks remain after regen
  - [x] 5.3 `TestHandleEpicRegen_CounterIncrement`: first call -> epicRegenCount=1, returns escalationEpicRegen
  - [x] 5.4 `TestHandleEpicRegen_MaxReached`: epicRegenCount already 1 -> returns escalationSkip without calling RegenEpic
  - [x] 5.5 `TestHandleEpicRegen_EpicIDExtraction`: verify correct epicID extracted from header
  - [x] 5.6 `TestHandleEpicRegen_RegenError`: RegenEpic fails -> returns escalationSkip
  - [x] 5.7 `TestExtractEpicID_NotFound`: task not in any section -> error
  - [x] 5.8 `TestHandleEpicRegen_TasksReread`: verify runner.Run re-reads tasks after regen (existing behavior, line 979)
  - [x] 5.9 Table-driven: combine counter scenarios (0 -> regen, 1 -> skip) and error scenarios

## Dev Notes

### Architecture & Design Context

**handleEpicRegen is Step 3 of the escalation ladder** — the most expensive recovery step before cascade skip. It calls a Sonnet model ($0.30) to regenerate all remaining tasks for the epic that contains the failing task. The regenerated tasks replace the open tasks in sprint-tasks.md while preserving completed work.

**Epic section structure in sprint-tasks.md:**
```markdown
## Epic: auth
- [x] Implement login endpoint
- [x] Add JWT token generation
- [ ] Add password reset flow      <-- failing task
- [ ] Add email verification

## Epic: payments
- [ ] Integrate Stripe API
```

**Regen replaces only the open tasks** in the epic section. Completed tasks (`- [x]`) are preserved — they represent work already done and committed.

**Max 1 regen per epic:** The `epicRegenCount` map tracks how many times each epic has been regenerated. After 1 regen, further failures return `escalationSkip` — signaling the caller to cascade-skip the epic (Steps 4/5). Rationale: if regen'd tasks still fail, the problem is likely environmental, not task-level.

**Tasks auto-pickup:** `runner.Run` re-reads sprint-tasks.md at the top of each iteration loop (line 979). After handleEpicRegen writes new tasks, the next iteration picks them up automatically. No special restart mechanism needed.

**epicRegenCount is in-memory:** Stored as a `map[string]int` on Runner struct. Resets on each `ralph run` invocation. This is intentional — resume after crash should allow another regen attempt.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/escalation.go` | Replace handleEpicRegen stub with full implementation | Extract epic, call RegenEpic, overwrite file |
| `runner/escalation.go` | Add extractEpicID and extractEpicSection helpers | Sprint-tasks.md parsing |
| `runner/runner.go` | Add `epicRegenCount map[string]int` to Runner struct | In-memory counter |
| `runner/runner.go` | Initialize epicRegenCount in NewRunner | `make(map[string]int)` |
| `runner/escalation_test.go` | Add 8+ test scenarios | Fixture files, mock RegenEpic |

### Project Structure Notes

- `RegenEpic(ctx, cfg, params)` is a package-level function in `runner/escalation.go` (line 120) — calls session.Execute with RegenModel
- `RegenEpicParams` struct (line 108): EpicDesc, CompletedTasks, FailedTask, FailureReason, VerifyOutput, Learnings
- Runner struct (line 769) needs new field: `epicRegenCount map[string]int`
- `r.TasksFile` (line 772) holds path to sprint-tasks.md — used for read/write
- `os.ReadFile` in runner.go line 979 re-reads tasks each iteration — auto-pickup after overwrite
- `getLearningsContent` (line 2338) and `RunVerifyCommand` (line 83) provide context for regen prompt
- `taskEsc.BlockerReason` provides the failure reason (from BLOCKER detection or diagnosis)

### Critical Patterns

- **Count check FIRST:** `epicRegenCount[epicID] >= 1` must be checked before calling RegenEpic. Don't waste a $0.30 call if we already regen'd this epic.
- **Lazy map init:** If epicRegenCount is nil (not initialized), `make` it before use. Or always init in NewRunner.
- **Preserve completed tasks:** The overwrite logic must KEEP `- [x]` lines in the epic section. Only replace `- [ ]` lines with regen output.
- **File-level atomicity:** Read -> modify -> write in one operation. No concurrent access during execution (single-threaded per task).
- **Epic ID from header, not from config:** The epicID comes from sprint-tasks.md epic section headers, not from config or runner state. This supports both single-epic and multi-epic sprint-tasks files.
- **RegenEpic error -> escalationSkip:** If the Sonnet session fails (model unavailable, API error), fall through to cascade skip. Don't retry here — Story 24.6 (model fallback) adds retry wrapper.
- **TaskEscalation needs task text:** handleEpicRegen needs the current task text for `RegenEpicParams.FailedTask`. Use `taskEsc.CurrentTaskText` or similar field (same consideration as Story 23.4).

### Edge Cases

- **Single-epic sprint-tasks:** If the file has no epic headers (just a flat task list), treat the entire file as one epic section. epicID could be "default" or derived from config.
- **Task appears in multiple epics:** Unlikely with proper file structure, but extractEpicID should find the FIRST match and log a warning if multiple matches found.
- **Empty regen output:** If RegenEpic returns empty string, keep existing open tasks unchanged and return error or escalationSkip.
- **No open tasks after regen:** Valid scenario — regen may determine no further work needed. Write the section with only completed tasks.

### References

- [Source: docs/epics-escalation-ladder.md#Story 24.5] — Full AC and technical notes
- [Source: runner/escalation.go:108-165] — RegenEpicParams struct + RegenEpic function (Story 24.4)
- [Source: runner/escalation.go:374-378] — handleEpicRegen stub (Story 22.7)
- [Source: runner/runner.go:769-788] — Runner struct (add epicRegenCount)
- [Source: runner/runner.go:979] — sprint-tasks.md re-read each iteration
- [Source: runner/escalation.go:61-70] — TaskEscalation struct
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#Step 3] — Epic regen spec
- [Source: docs/sprint-artifacts/23-3-replacetask-step2-integration.md] — ReplaceTask pattern (prereq)

## Dev Agent Record

### Context Reference

### Agent Model Used
Claude Opus 4.6 (1M context)

### Debug Log References

### Completion Notes List
- Task 1: Added `epicRegenCount map[string]int` and `RegenEpicFn` injectable field to Runner struct in runner.go. Lazy init in handleEpicRegen (nil check + make).
- Task 2: Implemented `extractEpicID(content, taskText)` helper — finds epic header containing task, returns "default" for single-epic files.
- Task 3: Implemented `extractEpicSection(content, epicID)` and `replaceEpicOpenTasks(content, epicID, newTasks)` helpers. Extracts completed tasks, replaces open tasks.
- Task 4: Replaced handleEpicRegen stub with full implementation — reads tasks file, extracts epic, gathers context, calls RegenEpic, overwrites open tasks, increments counter. Returns escalationHalt on max/error, escalationEpicRegen on success.
- Task 5: 17 new tests — TestExtractEpicID_Scenarios (5 cases), TestExtractEpicSection_Scenarios (3 cases), TestReplaceEpicOpenTasks_Scenarios (2 cases), TestHandleEpicRegen_Scenarios (6 cases), TestHandleEpicRegen_ReadError, TestHandleEpicRegen_PreservesCompleted, TestHandleEpicRegen_BlockerReason, TestHandleEpicRegen_DefaultFailureReason.
- Regression fixes: Updated 6 existing tests that relied on handleEpicRegen being a stub (M2FastPath, M2BeforeRetryCheck, HandleRewrite fail cases, HandleSpinning routing, BLOCKER tests). Added RegenEpicFn mocks and TasksFile setup.
- Note: AC-5 says escalationSkip but per team-lead instruction, used escalationHalt (escalationSkip renamed to escalationHalt).

### Change Log
- 2026-03-18: Implemented handleEpicRegen, extractEpicID, extractEpicSection, replaceEpicOpenTasks + 17 tests, 6 regression fixes

### File List
- runner/escalation.go (modified: handleEpicRegen full implementation, extractEpicID, extractEpicSection, replaceEpicOpenTasks helpers)
- runner/runner.go (modified: added epicRegenCount and RegenEpicFn fields to Runner struct)
- runner/escalation_test.go (modified: 17 new tests, 6 regression fixes, removed handleEpicRegen from stubs test)
- runner/runner_test.go (modified: added RegenEpicFn to BLOCKER tests)
- docs/sprint-artifacts/24-5-step3-integration-handleepicregen.md (modified: status, tasks, dev record)
