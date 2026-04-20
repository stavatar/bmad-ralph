# Story 25.4: Tail Replan + Wave Loop Restructure (M-5)

Status: done

## Story

As a ralph operator,
I want the system to regenerate all remaining waves when epic regen fails,
So that the plan adapts to discovered problems (Step 4, M-5).

## Acceptance Criteria

**AC-1:** Given cascade-skipped epics + !tailReplanDone + tailAttempt < TailReplanMax, when tail replan triggered, then runTailReplan is called with: epic-plan data, completed epics, failed epics, failure reasons, learnings, code state.

**AC-2:** session.Execute is called with cfg.RegenModel (default "claude-sonnet-4-6") and replan.md prompt.

**AC-3:** Output: new epic-plan markdown, parseable by ParseEpicPlan.

**AC-4:** Rebuild: waves = TopoSort(new DAG), epicNumber rebuilt, stale cached files deleted.

**AC-5:** tailReplanDone = true (max 1 per run, default TailReplanMax=1).

**AC-6:** Wave loop wrapped in outer loop: `for tailAttempt < cfg.TailReplanMax+1`.

**AC-7:** Prompt replan.md contains: current epic-plan, completed/failed epics, failure reasons, learnings, code state.

**AC-8:** Tests: mock wave failure -> trigger tail replan -> rebuild waves, tail replan fail -> break.

## Tasks / Subtasks

- [x] Task 1: Create replan.md prompt template (AC: #2, #7)
  - [x] 1.1 Create `runner/prompts/replan.md` with Go template syntax (~60 LOC)
  - [x] 1.2 Template fields: EpicPlan, CompletedEpics, FailedEpics, FailureReasons, Learnings, CodeState
  - [x] 1.3 Instructions: preserve epic-plan format (YAML frontmatter + markdown body), exclude completed epics, respect depends_on, change approach for failed epics
  - [x] 1.4 Embed via `//go:embed prompts/replan.md` in existing runner embed block (or plan/ if more appropriate for dependency direction)
- [x] Task 2: Implement runTailReplan function (AC: #1, #2, #3)
  - [x] 2.1 Add `runTailReplan(ctx, cfg, epicPlanData, completedEpics, failedEpics, failureReasons)` as unexported function in `cmd/ralph/plan.go`
  - [x] 2.2 Build prompt from replan.md template with template data struct
  - [x] 2.3 Gather learnings via existing `getLearningsContentForPlan` (or equivalent helper)
  - [x] 2.4 Gather code state via `extractCodeContext(cfg, codeContextBudget)`
  - [x] 2.5 Call `session.Execute(ctx, opts)` with Model = cfg.RegenModel, OutputJSON = true
  - [x] 2.6 Parse session output as new epic-plan bytes
  - [x] 2.7 Validate output: call `plan.ParseEpicPlan(newData)` to ensure parseability before returning
  - [x] 2.8 Error wrapping: `fmt.Errorf("ralph: interleaved: tail replan: %w", err)`
- [x] Task 3: Restructure wave loop with outer tail replan loop (AC: #4, #5, #6)
  - [x] 3.1 Add `tailReplanDone := false` and `tailAttempt := 0` before outer loop
  - [x] 3.2 Wrap existing wave loop (lines 618-847) in outer loop: `for tailAttempt < cfg.TailReplanMax+1`
  - [x] 3.3 At inner loop completion (after all waves), check if any cascade-skipped epics exist
  - [x] 3.4 If hasCascadeSkip && !tailReplanDone && tailAttempt < cfg.TailReplanMax: trigger tail replan
  - [x] 3.5 On tail replan success: rebuild epicPlan, dag, waves via ParseEpicPlan + TopoSort
  - [x] 3.6 Rebuild epicNumber map from new waves
  - [x] 3.7 Delete stale cached epic files (os.Remove for old epic-*.md in OutputDir)
  - [x] 3.8 Reset waveResults (only keep "done" entries for completedEpics)
  - [x] 3.9 Write new epic-plan.md to disk (overwrite)
  - [x] 3.10 Set tailReplanDone = true, increment tailAttempt, continue outer loop
  - [x] 3.11 On tail replan failure: log error, break outer loop (fall through to existing partial/success exit logic)
  - [x] 3.12 If no cascade-skipped epics or tailReplanDone: break outer loop (normal completion)
- [x] Task 4: Add TailReplanFn to interleavedOpts for testability (AC: #8)
  - [x] 4.1 Add `TailReplanFn func(ctx, cfg, epicPlanData, completed, failed, reasons) ([]byte, error)` field to interleavedOpts
  - [x] 4.2 Default: actual runTailReplan function
  - [x] 4.3 In tests: inject mock that returns known epic-plan content or error
- [x] Task 5: Write tests (AC: #8)
  - [x] 5.1 `TestTailReplan_WaveFailureTriggers`: mock RunnerFn fails for epic A → cascade skip → tail replan triggered → new waves generated
  - [x] 5.2 `TestTailReplan_RebuildWaves`: after replan, verify new waves from TopoSort, epicNumber rebuilt, stale files removed
  - [x] 5.3 `TestTailReplan_PreventSecondReplan`: tailReplanDone=true → no second tail replan even with new cascade skips
  - [x] 5.4 `TestTailReplan_ReplanFails`: runTailReplan returns error → break, fall through to partial exit
  - [x] 5.5 `TestTailReplan_OuterInnerLoopRestart`: after replan, inner wave loop restarts from wave 1 of new plan
  - [x] 5.6 `TestTailReplan_PromptContainsContext`: verify replan prompt includes failure context (failed epics, reasons, learnings)
  - [x] 5.7 `TestTailReplan_ParseEpicPlanOnOutput`: replan output parsed by ParseEpicPlan successfully
  - [x] 5.8 `TestTailReplan_StaleCachedFilesRemoved`: verify old epic-*.md files deleted after replan

## Dev Notes

### Architecture & Design Context

**Placement decision: runTailReplan in cmd/ralph/plan.go (NOT runner/).** Dependency direction: cmd/ralph -> plan -> session. The function needs plan.ParseEpicPlan and plan.TopoSort — placing in runner/ would create runner -> plan dependency which violates the architecture. cmd/ralph/plan.go already owns the wave loop orchestration.

**Outer loop pattern.** The existing wave loop (for waveIdx, waveEpics := range waves) becomes the inner loop. Outer loop: `for tailAttempt := 0; tailAttempt < cfg.TailReplanMax+1; tailAttempt++`. After tail replan: waves, epicPlan, dag, epicNumber are rebuilt from new epic-plan output. Inner loop restarts with fresh data.

**Tail replan trigger condition.** Check at the end of inner loop (after all waves processed): if any waveResults value is "skipped-cascade" AND !tailReplanDone AND tailAttempt < cfg.TailReplanMax. This matches the escalation ladder: Step 4 fires when Step 3 (epic regen) exhausted and cascade-skipped epics remain.

**Why max 1 per run (default).** TailReplanMax=1 means one tail replan attempt. If the replanned waves also cascade-skip, the run falls through to Step 5 (halt, Story 25.5). Multiple replans could spiral into expensive sessions without convergence.

**Prompt placement: runner/prompts/replan.md.** Despite the function being in cmd/ralph/, the prompt template lives in runner/prompts/ for consistency with other prompts (regen-epic.md, diagnostic.md, rewrite.md). It's embedded and passed to session.Execute. Alternative: embed directly in cmd/ralph/ if dependency on runner/ for embed is undesirable — but existing pattern embeds prompts in runner/prompts/.

**ACTUALLY: dependency direction concern.** cmd/ralph/plan.go does NOT import runner/. Embedding replan.md in runner/prompts/ would require importing runner to access the embed. Options:
1. Place prompt in `plan/prompts/replan.md` (plan/ already has prompts: plan.md, review.md, epic-plan.md, epic-tasks.md)
2. Embed prompt string directly in cmd/ralph/plan.go as const
3. Place in cmd/ralph/prompts/ (no existing folder)

**Recommended: plan/prompts/replan.md** — consistent with existing plan prompt files, no new package dependency.

### Wave Loop Restructure Detail

```
// BEFORE (current structure):
for waveIdx, waveEpics := range waves {
    // ... wave processing ...
waveEnd:
    // ... state save, cascade ...
}

// AFTER (with outer loop):
tailReplanDone := false
for tailAttempt := 0; tailAttempt < cfg.TailReplanMax+1; tailAttempt++ {
    needsTailReplan := false

    for waveIdx, waveEpics := range waves {
        // ... existing wave processing (unchanged) ...
    waveEnd:
        // ... existing state save, cascade (unchanged) ...
    }

    // After inner loop: check for cascade-skipped
    hasCascadeSkip := false
    for _, status := range waveResults {
        if status == "skipped-cascade" {
            hasCascadeSkip = true
            break
        }
    }
    if hasCascadeSkip && !tailReplanDone && tailAttempt < cfg.TailReplanMax {
        needsTailReplan = true
    }

    if !needsTailReplan {
        break // normal completion or exhausted
    }

    // Step 4: Tail replan
    tailReplanDone = true
    newEpicPlanData, replanErr := tailReplanFn(ctx, cfg, epicPlanData, ...)
    if replanErr != nil {
        fmt.Fprintf(pw, "[tail-replan] failed: %v\n", replanErr)
        break
    }

    // Rebuild from new plan
    epicPlanData = newEpicPlanData
    epicPlan, dag, _ = plan.ParseEpicPlan(newEpicPlanData)
    waves, _ = plan.TopoSort(dag)
    epicNumber = rebuildEpicNumber(waves)
    // Remove stale cached files
    // Reset waveResults (keep "done" for completed)
    // Write new epic-plan.md
}
```

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `plan/prompts/replan.md` | NEW — tail replan prompt template (~60 LOC) | Go template with 6 data fields |
| `cmd/ralph/plan.go` | Add runTailReplan function (~40 LOC) | Unexported, session.Execute with RegenModel |
| `cmd/ralph/plan.go` | Restructure wave loop with outer loop (~30 LOC) | Wrap existing loop, add tail replan trigger |
| `cmd/ralph/plan.go` | Add TailReplanFn field to interleavedOpts | For test injection |
| `cmd/ralph/plan_test.go` | Add 8 integration test scenarios (~150 LOC) | Mock TailReplanFn, mock RunnerFn |

### Project Structure Notes

- `cmd/ralph/` owns wave loop orchestration — tail replan trigger and rebuild belong here
- `plan/prompts/` already has 4 prompt files — replan.md is the 5th
- `plan.ParseEpicPlan` and `plan.TopoSort` are pure functions — called for rebuild after replan
- `plan.ExtractEpicBodies` must be called on new epicPlanData after replan
- `session.Execute` is called from cmd/ralph/ (same pattern as existing Phase 1)
- `interleavedOpts` already has injectable functions (Phase1Fn, GenerateWaveFn, CodeContextFn, SleepFn) — TailReplanFn follows the same pattern
- Error wrapping: `fmt.Errorf("ralph: interleaved: tail replan: %w", err)` — consistent with existing prefixes

### Critical Patterns

- **Stale file cleanup after replan:** Old epic-*.md files from previous plan may have different epic IDs. Remove ALL epic-*.md files in OutputDir (not just active ones) before writing new plan. Pattern: `filepath.Glob(filepath.Join(cfg.ProjectRoot, opts.OutputDir, "epic-*.md"))` then os.Remove each.
- **epicNumber rebuild:** After replan, epicNumber map must be rebuilt from new waves. Old epicNumber entries may reference epic IDs that no longer exist in new plan.
- **waveResults reset:** After replan, waveResults should retain "done" for completedEpics (they're still done). Remove "skipped" and "skipped-cascade" entries — the new plan may have different epic IDs.
- **epicPlanData overwrite:** Write new epic-plan.md to disk so crash recovery can load it. Use existing pattern: `os.WriteFile(epicPlanPath, newEpicPlanData, 0644)`.
- **completedEpics preservation:** Completed epics are NOT replanned — they're already done. Only remaining (skipped/cascade-skipped) epics get new plan.
- **State file update:** After replan and rebuild, save state with new epicPlanHash and reset wave to 0 for fresh start.
- **failedEpics extraction:** Build failedEpics map from waveResults: entries with "skipped" status. failureReasons: from RunnerFn error messages (need to capture these during wave execution).
- **Failure reasons capture:** Currently wave failures only set waveResults["skipped"] without storing the error. Need to capture runErr.Error() into a failureReasons map during wave execution for replan context.
- **epicBodies rebuild:** After replan, call plan.ExtractEpicBodies(string(newEpicPlanData)) to update epicBodies map.
- **resumeWave reset:** After replan, resumeWave should be 0 (start from first wave of new plan). This happens naturally since the inner loop iterates from waves[0].
- **MaxWaves interaction:** After replan, wavesExecuted counter should reset — the new plan is a fresh set of waves. Otherwise MaxWaves from previous plan carries over and may stop prematurely.

### Testing Approach

- **Mock TailReplanFn:** Returns known epic-plan YAML bytes or error. Use the same fixture format as ParseEpicPlan tests (YAML frontmatter + markdown body with epic sections).
- **Mock RunnerFn:** Fails for specific epic IDs based on wave content. Track call count and arguments.
- **Verify cascade -> replan flow:** RunnerFn fails epic A → cascade skips epic B (depends on A) → inner loop ends with cascade-skipped → tail replan triggered → new plan returned → inner loop restarts.
- **Verify rebuild:** After replan, check that waves, epicNumber, and epicBodies are rebuilt from new data (not stale).
- **State verification:** Read state file after replan, verify EpicPlanHash changed and Wave reset.
- **Stale file verification:** Create dummy epic-*.md files, trigger replan, verify they're deleted.

### References

- [Source: docs/epics-escalation-ladder.md#Story 25.4] — Full AC and technical notes
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#958-970] — runTailReplan pseudocode
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#972-1020] — Wave loop restructure pattern
- [Source: cmd/ralph/plan.go:444-460] — interleavedOpts struct (add TailReplanFn)
- [Source: cmd/ralph/plan.go:504-865] — runInterleaved function (restructure target)
- [Source: cmd/ralph/plan.go:618-847] — Wave loop (inner loop after restructure)
- [Source: cmd/ralph/plan.go:802-815] — waveEnd cascade skip logic (trigger detection point)
- [Source: plan/epic.go:37] — ParseEpicPlan (validate replan output)
- [Source: plan/dag.go:24] — TopoSort (rebuild waves from new DAG)
- [Source: plan/epic.go:82] — ExtractEpicBodies (rebuild after replan)
- [Source: plan/cascade.go:9] — CascadeSkip (existing, used in waveEnd)
- [Source: config/config.go:77-78] — RegenModel, TailReplanMax config fields (Story 22.1)
- [Source: config/config.go:118-119] — DefaultRegenModel, DefaultTailReplanMax constants
- [Source: docs/sprint-artifacts/25-2-cascade-skip-integration-wave-loop.md] — Cascade skip integration (prerequisite)
- [Source: docs/sprint-artifacts/25-3-genwave-retry-exponential-backoff.md] — GenWave retry pattern (SleepFn injection pattern)
- [Source: docs/sprint-artifacts/24-4-epic-regen-prompt-regenepic.md] — RegenEpic pattern (similar session.Execute with RegenModel)
- [Source: runner/escalation.go:120-150] — RegenEpic implementation (reference for session.Execute pattern)

## Dev Agent Record

### Context Reference
- Story 25.4: Tail Replan + Wave Loop Restructure (M-5)

### Agent Model Used

Claude Opus 4.6 (1M context)

### Debug Log References

### Completion Notes List
- Task 1: Created plan/prompts/replan.md (~55 LOC). Go template with HasLearnings/HasCodeState conditionals. Placeholders: __EPIC_PLAN__, __COMPLETED_EPICS__, __FAILED_EPICS__, __FAILURE_REASONS__, __LEARNINGS__, __CODE_STATE__. Embedded via //go:embed in plan/prompt.go with ReplanPrompt() accessor.
- Task 2: Implemented runTailReplan in cmd/ralph/plan.go (~105 LOC). Uses replanTemplateData (not config.TemplateData) for Stage 1, string replacements for Stage 2. Calls session.Execute with cfg.RegenModel, OutputJSON=true, MaxTurns=5. Validates output via plan.ParseEpicPlan before returning.
- Task 3: Restructured wave loop with outer loop `for tailAttempt < cfg.TailReplanMax+1`. After inner loop: checks waveResults for "skipped-cascade" entries. On trigger: calls tailReplanFn, rebuilds epicPlan/dag/waves/epicNumber/epicBodies, removes stale epic-*.md files, resets waveResults (keeps "done"), writes new epic-plan.md, saves state. On failure: logs error, breaks outer loop.
- Task 4: Added TailReplanFn field to interleavedOpts and TailReplanFn type alias. Default: runTailReplan.
- Task 5: 8 test scenarios. Also added failureReasons capture in wave skip paths (both NoInteractive and interactive ActionSkip).

### Change Log
- 2026-03-18: Implemented all 5 tasks, 8 test scenarios, all passing

### File List
- plan/prompts/replan.md (new: tail replan prompt template)
- plan/prompt.go (modified: added replanPrompt embed + ReplanPrompt accessor)
- cmd/ralph/plan.go (modified: TailReplanFn type, runTailReplan function, interleavedOpts.TailReplanFn field, wave loop restructure with outer tail replan loop, failureReasons capture in skip paths)
- cmd/ralph/plan_test.go (modified: 8 new test scenarios, replannedEpicPlanContent fixture)
- docs/sprint-artifacts/25-4-tail-replan-wave-loop-restructure.md (modified: status, tasks, dev record)
