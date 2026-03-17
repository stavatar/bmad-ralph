# Story 25.2: Cascade Skip Integration в Wave Loop

Status: review

## Story

As a ralph operator,
I want cascade-skipped epics to be automatically excluded from execution,
So that resources are not wasted on epics missing failed dependencies.

## Acceptance Criteria

**AC-1:** Given epic skipped in wave loop, when waveEnd block processes, then `CascadeSkip(dag, epicID)` is called for each skipped epic.

**AC-2:** For each cascaded epicID: `waveResults[cID] = "skipped-cascade"`.

**AC-3:** Log: `"[cascade] skip %s because %s skipped"` for each cascaded epic.

**AC-4:** Cascaded epics are skipped in subsequent waves (check waveResults before execution).

**AC-5:** Cascaded = temporary (R-2): status `"skipped-cascade"` in state, not `"failed"`.

**AC-6:** Test: mock RunnerFn fails epic -> dependent epics auto-skipped across waves.

## Tasks / Subtasks

- [ ] Task 1: Call CascadeSkip at waveEnd for skipped epics (AC: #1, #2, #3)
  - [ ] 1.1 In `cmd/ralph/plan.go` waveEnd block (~line 781), after state save, detect skipped epics in current wave
  - [ ] 1.2 For each epicID in waveEpics where `waveResults[epicID] == "skipped"`, call `plan.CascadeSkip(dag, epicID)`
  - [ ] 1.3 For each returned cascaded ID: set `waveResults[cID] = "skipped-cascade"`
  - [ ] 1.4 Log `fmt.Fprintf(pw, "[cascade] skip %s because %s skipped\n", cID, epicID)` for each cascaded
  - [ ] 1.5 Re-save state after cascade updates (waveResults changed)
  - [ ] 1.6 Build DAG struct from epicPlan data and pass to CascadeSkip (use existing `epicPlan.DependsOn` or construct DAG from parsed data)
- [ ] Task 2: Skip cascaded epics before execution in wave loop (AC: #4)
  - [ ] 2.1 Before RunnerFn call (~line 735), check each epicID in waveEpics against waveResults
  - [ ] 2.2 If `waveResults[epicID] == "skipped-cascade"` or `waveResults[epicID] == "skipped"`, exclude from execution
  - [ ] 2.3 Filter waveEpics to only non-skipped epics before genWave and RunnerFn calls
  - [ ] 2.4 If all epics in wave are pre-skipped, skip the entire wave (log and goto waveEnd)
  - [ ] 2.5 Log `"[wave-%d] skipping %s (cascade-skipped)\n"` for each excluded epic
- [ ] Task 3: Ensure "skipped-cascade" is temporary status (AC: #5)
  - [ ] 3.1 Verify `waveResults` stores `"skipped-cascade"` (distinct from `"failed"`)
  - [ ] 3.2 Update `waveFullyDone` to treat `"skipped-cascade"` same as `"skipped"` (wave NOT fully done)
  - [ ] 3.3 On resume, waves with `"skipped-cascade"` epics are retried (not skipped)
- [ ] Task 4: Build DAG for CascadeSkip (AC: #1)
  - [ ] 4.1 Construct `plan.DAG` from epicPlan data before wave loop starts
  - [ ] 4.2 DAG.Nodes = all epic IDs from epicPlan, DAG.DependsOn = depends_on fields from epicPlan
  - [ ] 4.3 Store DAG as local variable in runInterleaved, pass to cascade logic
- [ ] Task 5: Write tests (AC: #6)
  - [ ] 5.1 `TestCascadeIntegration_SkippedEpicCascades`: mock RunnerFn fails for epic A, epic B depends on A -> B gets "skipped-cascade" in waveResults
  - [ ] 5.2 `TestCascadeIntegration_CrossWave`: epic A in wave 1 fails -> epic C in wave 2 (depends on A) auto-skipped before execution
  - [ ] 5.3 `TestCascadeIntegration_LogFormat`: verify "[cascade] skip" log lines present with correct epic IDs
  - [ ] 5.4 `TestCascadeIntegration_IndependentNotAffected`: epic A fails, epic D (independent) in same wave 2 still executes
  - [ ] 5.5 `TestCascadeIntegration_StatusInState`: verify state file has "skipped-cascade" status, not "failed"
  - [ ] 5.6 `TestCascadeIntegration_AllWaveSkipped`: all epics in wave pre-skipped -> wave skipped entirely
  - [ ] 5.7 `TestCascadeIntegration_ResumeRetries`: wave with "skipped-cascade" -> waveFullyDone returns false -> retried on resume

## Dev Notes

### Architecture & Design Context

**CascadeSkip integration point:** The cascade logic runs in the `waveEnd` block of `runInterleaved` (`cmd/ralph/plan.go:781`). After a wave is processed and results are saved, any skipped epics trigger `plan.CascadeSkip()` to mark all transitively dependent epics as `"skipped-cascade"`.

**Two-part integration:**
1. **At waveEnd:** For each skipped epic, call `CascadeSkip(dag, epicID)` and mark dependents as `"skipped-cascade"` in `waveResults`.
2. **Before wave execution:** Filter `waveEpics` to exclude already-cascaded epics. If all epics in a wave are pre-skipped, skip the entire wave.

**Why "skipped-cascade" and not "skipped":** The two statuses serve different purposes. `"skipped"` means the wave runner failed and the operator chose to skip. `"skipped-cascade"` means the epic was automatically excluded because a prerequisite failed. This distinction is important for: (a) logging clarity, (b) future replan logic that may treat them differently, (c) R-2 requirement that cascade is temporary.

**R-2 temporary status:** `"skipped-cascade"` in `waveResults` is NOT `"failed"`. On resume, `waveFullyDone()` returns false for waves containing `"skipped-cascade"` epics, so they are retried. If the prerequisite is fixed (e.g., via replan), cascaded epics can succeed on retry.

**DAG construction:** The `plan.DAG` struct needs to be built from `epicPlan` data. `ParseEpicPlan` returns epic metadata including `depends_on` fields. Construct `DAG{Nodes: epicIDs, DependsOn: epicDepsMap}` before the wave loop.

### Wave Loop Flow with Cascade

```
for each wave:
  1. Filter waveEpics: remove "skipped"/"skipped-cascade" from waveResults
  2. If no epics left -> skip wave, goto waveEnd
  3. genWave (only non-skipped epics)
  4. RunnerFn (only non-skipped epics)
  5. On failure -> mark waveEpics as "skipped"

waveEnd:
  6. For each "skipped" epic in this wave:
     - CascadeSkip(dag, epicID) -> cascadedIDs
     - waveResults[cID] = "skipped-cascade"
     - log "[cascade] skip cID because epicID skipped"
  7. Save state (with updated waveResults)
```

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `cmd/ralph/plan.go` | Add cascade logic to waveEnd block (~line 781) | CascadeSkip call + waveResults update |
| `cmd/ralph/plan.go` | Add pre-execution filter before RunnerFn (~line 735) | Skip cascaded epics |
| `cmd/ralph/plan.go` | Build DAG from epicPlan before wave loop (~line 608) | New local variable |
| `cmd/ralph/plan.go` | Update waveFullyDone to handle "skipped-cascade" | Same as "skipped" (not done) |
| `cmd/ralph/plan_test.go` | Add 7 integration test scenarios | Mock RunnerFn, constructed epicPlan fixtures |

### Project Structure Notes

- `plan.CascadeSkip(dag, epicID)` is a pure function from Story 25.1 in `plan/cascade.go`
- `plan.DAG` struct: `Nodes []string`, `DependsOn map[string][]string`
- `waveResults map[string]string` already tracks "done"/"skipped" — adding "skipped-cascade" extends the protocol
- `waveFullyDone(epicIDs, results)` at line 836 needs to handle the new status
- `epicPlan` variable holds parsed epic plan data — extract Nodes and DependsOn from it
- `runInterleaved` is in `cmd/ralph/plan.go` — tests use `InterleavedOpts` with mock `RunnerFn`

### Critical Patterns

- **Cascade AFTER state save:** The cascade updates waveResults, so state must be re-saved after cascade. Or cascade runs before the initial waveEnd state save.
- **Filter before genWave AND RunnerFn:** Pre-skipped epics must be excluded from both generation and execution. Don't generate content for epics that won't run.
- **Multiple skipped epics in one wave:** If a wave has 3 epics and all are skipped, each needs its own CascadeSkip call. Cascaded sets may overlap — use waveResults as dedup (setting same key to same value is idempotent).
- **"skipped-cascade" in waveFullyDone:** Must return false (same as "skipped"). This ensures resume logic retries the wave.
- **DAG consistency:** The DAG used for CascadeSkip must match the same epicPlan data used for TopoSort/waves. Construct once, use for both.
- **Epic filtering must preserve results map keys:** When filtering waveEpics for execution, the results map from genWave will only contain non-skipped epics. The waveResults assignment at line 769 must only iterate over actually-executed epics.

### Testing Approach

- **Mock RunnerFn:** Returns error for specific epicIDs, nil for others. Since RunnerFn takes merged content (all wave epics), the mock needs to detect which epics are in the wave and fail conditionally.
- **Epic plan fixtures:** Construct `epicPlan` YAML with explicit `depends_on` fields to create known DAG structures.
- **Cross-wave verification:** Use 2+ wave DAG (e.g., A in wave 1, B depends_on A in wave 2). Fail A -> verify B skipped in wave 2.
- **State file verification:** Read saved state JSON after run, verify `wave_results` contains `"skipped-cascade"` entries.
- **Log verification:** Capture `ProgressWriter` output, verify `"[cascade] skip"` format strings.

### References

- [Source: docs/epics-escalation-ladder.md#Story 25.2] — Full AC and technical notes
- [Source: docs/sprint-artifacts/25-1-cascadeskip-bfs-dag.md] — CascadeSkip function (prerequisite)
- [Source: plan/dag.go:15-19] — DAG struct definition
- [Source: plan/cascade.go] — CascadeSkip function (Story 25.1)
- [Source: cmd/ralph/plan.go:608] — waveResults initialization
- [Source: cmd/ralph/plan.go:735-765] — RunnerFn execution and skip logic
- [Source: cmd/ralph/plan.go:781-795] — waveEnd block (integration point)
- [Source: cmd/ralph/plan.go:836] — waveFullyDone function
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#R-2] — Cascade = temporary, not failed

## Dev Agent Record

### Context Reference
- Story 25.2: Cascade Skip Integration в Wave Loop

### Agent Model Used
- claude-opus-4-6

### Debug Log References
- N/A

### Completion Notes List
- Task 1: CascadeSkip called at waveEnd for each "skipped" epic — cascaded IDs get "skipped-cascade" in waveResults (AC-1, AC-2, AC-3)
- Task 2: Pre-execution filter excludes "skipped-cascade" epics from activeEpics; all-skipped wave → goto waveEnd (AC-4)
- Task 3: "skipped-cascade" is distinct from "failed"; waveFullyDone returns false for it → retried on resume (AC-5)
- Task 4: DAG already constructed by ParseEpicPlan (line 556) — no additional construction needed
- Task 5: 7 integration tests covering all AC scenarios

### File List
- `cmd/ralph/plan.go` — cascade logic in waveEnd, pre-execution filter, activeEpics variable hoisting (AC-1 through AC-5)
- `cmd/ralph/plan_test.go` — 7 TestCascadeIntegration tests (AC-6)
