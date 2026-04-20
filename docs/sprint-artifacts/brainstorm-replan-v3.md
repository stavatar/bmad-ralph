# Brainstorm v3: Complete Stuck Reaction + Replanning System

Date: 2026-03-17 | Analyst: Claude Opus 4.6 (1M context)
Premise: Design 4-6 COMPLETE end-to-end system variants answering the unified question:
"Task stuck -> what happens -> all the way to plan being fixed and task completed."

---

## Inviolable Rules (from owner, enforced in every variant)

- **R-1**: Multi-iteration model. 5-6 execute iterations per task = normal. No-commit = normal. Stuck = dirty files unchanged for N iterations, NOT "no commit."
- **R-2**: No permanent skip. Every task must eventually be completed. Skip = temporary until rewrite/replan.
- **R-3**: Automatic replanning. Non-interactive mode fully autonomous. Manual `ralph plan --replan` = fallback only.
- **R-4**: Claude follows TASK, not LEARNINGS. Only task rewrite or plan regeneration fixes stuck.
- **R-5**: LEARNINGS = valuable context for rewriter/replanner (who reads the codebase and formulates a new task).
- **R-6**: verify_command output = most reliable error signal.

## Accepted Foundation (implemented regardless of variant choice)

| # | Element | Lines | Purpose |
|---|---------|-------|---------|
| F-1 | Cascade skip (BFS by DAG) | ~80 | Temporarily skip dependent epics when an epic fails |
| F-2 | verify_command after commit | ~40 | Objective test signal before review |
| F-3 | GenWave retry + backoff | ~30 | Exponential backoff for wave generation failures |
| F-4 | BLOCKER marker in execute.md | ~15 | Prompt + regex `[BLOCKER: reason]` as free exit signal |
| F-5 | progressFiles() for stuck detection | ~25 | tracked + untracked file changes between iterations |
| C-1 | stuck_threshold=3 with dirty files progress check | ~25 | Default=3, local function in runner.go |
| C-2 | Skip resume extraction at stuck | ~5 | Save $0.26 per stuck iteration |
| C-4 | Crash detection via MinProgressTurns=3 | ~15 | Low-turn session != stuck attempt |

---

## Scenarios Every Variant Must Handle

| # | Scenario | Root Cause | Example |
|---|----------|------------|---------|
| S-1 | Task description outdated (API changed) | Code evolved since plan was generated | Task says `prisma.createClient()` but Prisma 7.5 uses `new PrismaClient()` |
| S-2 | Missing prerequisite not in plan | Plan underspecified, missing a step | Task says "use `validate()` from validators.go" but that function was never created |
| S-3 | Wrong approach (right goal) | Architecture decision in task is flawed | Task says "store sessions in cookies" but the auth epic built JWT tokens |
| S-4 | Multiple tasks stuck for same root cause | Systemic plan problem | 3 tasks reference `middleware/auth.go` which was never created because auth epic used a different pattern |
| S-5 | Task stuck mid-progress (was working, hit wall) | Iterative difficulty | Made progress for 3 iterations, then hit an API incompatibility on iteration 4 |

---

## Variant 1: "Immediate Escalation Ladder"

### Philosophy
React to EACH stuck task IMMEDIATELY with a graduated chain. Never accumulate stuck tasks. Never wait for wave completion. The fastest path from "stuck" to "task completed."

### Full Chain

```
ITERATION LOOP (inside runner.go Execute):
  progressFiles() check after each execute iteration
  ├── Files changed → NOT stuck, continue normally (R-1 respected)
  └── Files unchanged for C-1 iterations →

STUCK DETECTED
  │
  ├─ Step 1: BLOCKER check ($0, 0s)
  │   Parse Claude's last output for [BLOCKER: reason].
  │   If found: extract reason, use as context for Step 2.
  │   If not found: use verify_command output as context.
  │
  ├─ Step 2: Error Injection ($0, 0s) — max 2 retries
  │   Run verify_command, append output to execute prompt:
  │   "## Known Errors\nThe task description may be WRONG. These errors are real:\n{errors}"
  │   Continue execute loop with injected errors.
  │   If 2 more iterations still no progress → Step 3.
  │
  ├─ Step 3: Task Rewrite via Haiku ($0.02-0.10, 10s)
  │   Launch cheap single-turn session:
  │     Input: original task + verify errors + LEARNINGS + file tree (relevant subset)
  │     Output: rewritten task text (same intent, fixed references/approach)
  │   Replace task in sprint-tasks.md (backup original in .ralph/task-originals/).
  │   Reset consecutiveNoProgress to 0, retry execute with rewritten task.
  │   Max 1 rewrite per task. If still stuck → Step 4.
  │
  ├─ Step 4: Decision Point ($0, 0s)
  │   Analyze verify_command output:
  │   ├─ Pattern: "undefined:", "not found", "no such file" → Missing prerequisite
  │   │   → Step 4A: Task Insertion
  │   └─ No clear pattern or pattern: "wrong approach", architectural mismatch
  │       → Step 4B: Epic Replan
  │
  ├─ Step 4A: Task Insertion ($0.05-0.20, 15s)
  │   Short Claude session generates a prerequisite task.
  │   Insert into sprint-tasks.md BEFORE the stuck task.
  │   Execute prerequisite task first, then retry original.
  │   Max 1 insertion per stuck task. If prerequisite also stuck → Step 4B.
  │
  └─ Step 4B: Epic Replan ($0.20-0.50, 30-60s)
      Claude session regenerates remaining tasks of current epic.
      Context: completed tasks + failed task + verify errors + LEARNINGS + git diff.
      Write new sprint-tasks-{epicID}.md, restart runner.Run for this epic.
      Max 1 replan per epic. If replanned tasks also stuck → Cascade Skip (F-1).
      Cascade-skipped epics get "needs-replan" status, NOT permanent skip.
      At next wave boundary: batch replan all "needs-replan" epics.

AFTER WAVE COMPLETION:
  Any epics marked "needs-replan"?
  YES → Re-run Step 4B for each, then retry the wave.
  Max 1 wave-level retry. If still failing → log diagnostic, proceed.
  Total replans per run: max 3.
```

### When Each Step Triggers

| Event | Trigger | Action |
|-------|---------|--------|
| Iteration N, dirty files unchanged | N >= stuck_threshold (3) | Step 1 → Step 2 |
| 2 more iterations after error injection | 5 total no-progress iterations | Step 3 (Haiku rewrite) |
| 1 more iteration after rewrite | 6 total | Step 4 (insertion or replan) |
| Prerequisite task inserted and also stuck | Recursive stuck | Step 4B (epic replan) |
| Epic replan done, still stuck | Double failure | Cascade skip, wave-end retry |

### Context Given to Rewriter/Replanner

| Component | Step 3 (Haiku Rewrite) | Step 4A (Task Insert) | Step 4B (Epic Replan) |
|-----------|------------------------|------------------------|------------------------|
| Original task text | Yes | Yes | Yes (all remaining) |
| verify_command output | Yes | Yes | Yes |
| BLOCKER reason (if any) | Yes | Yes | Yes |
| LEARNINGS.md | Yes (last 20 entries) | No | Yes (full) |
| File tree (relevant dirs) | Yes | Yes (parent dir of missing file) | Yes (full project) |
| Completed tasks list | No | No | Yes |
| Git diff since wave start | No | No | Yes |
| JSONL transcript excerpts | No (Phase 1) | No | No |

### How Each Scenario Completes

| Scenario | Resolution Path | Total Extra Cost |
|----------|----------------|------------------|
| S-1 (API changed) | Step 2 (error inject): Claude sees "createClient not a function" → adapts | $0 |
| S-1 (API changed, Claude ignores inject) | Step 3 (Haiku rewrite): task rewritten with correct API | $0.05 |
| S-2 (missing prerequisite) | Step 4A (task insertion): prerequisite task created and executed | $0.15 |
| S-3 (wrong approach) | Step 3 (Haiku rewrite): approach changed to match reality | $0.05-0.10 |
| S-3 (fundamental architecture mismatch) | Step 4B (epic replan): remaining epic tasks regenerated | $0.30-0.50 |
| S-4 (multiple tasks, same root cause) | Step 4B: first stuck task triggers epic replan, fixing all remaining | $0.30-0.50 |
| S-5 (was working, hit wall) | Step 2: error context helps Claude overcome specific obstacle | $0 |

### Code Changes Estimate

| File | Changes | Lines |
|------|---------|-------|
| runner/runner.go | progressFiles(), stuck escalation state machine in execute loop | ~120 |
| runner/rewrite.go (new) | rewriteTaskViaHaiku(), insertPrerequisiteTask() | ~150 |
| runner/replan.go (new) | replanEpic() — launch Claude session with replan prompt | ~100 |
| runner/prompts/rewrite.md (new) | Haiku rewrite prompt | ~40 |
| runner/prompts/replan-epic.md (new) | Epic replan prompt | ~60 |
| cmd/ralph/plan.go | Wave-end needs-replan batch processing | ~60 |
| config/config.go | New fields: ReplanBudgetUSD, MaxRewritesPerTask, MaxReplansPerEpic | ~20 |
| Total production | | ~550 |
| Total tests | | ~400 |
| Calendar estimate | | 12-15 days |

### Pros / Cons

**Pros:**
- Reacts immediately to each stuck task (R-2, R-3 satisfied)
- Graduated cost: most problems solved at $0 (Steps 1-2), expensive steps rare
- No task is ever permanently skipped — worst case gets epic replan
- Full escalation within a single task lifecycle — no cross-iteration state complexity

**Cons:**
- Complex state machine inside execute loop (5 steps, decision branches)
- Haiku rewrite may hallucinate (no codebase access)
- Epic replan requires wave loop restructure if it changes task count
- 550 LOC is substantial — testing all escalation paths is hard

---

## Variant 2: "Two-Speed System" (Reactive + Proactive)

### Philosophy
Prevent most problems cheaply BEFORE execution (proactive). Handle remaining stuck tasks with a simple two-step reaction (reactive). Separation of concerns: proactive layer runs at wave boundaries, reactive layer runs inside execute loop.

### Full Chain

```
=== PROACTIVE LAYER (between waves, $0) ===

AFTER WAVE N COMPLETES, BEFORE WAVE N+1 STARTS:

  Step P-1: Reference Patching ($0, 2-5s)
    For each task in wave N+1:
      Parse task for file/function references (paths with /, backtick names).
      For each reference:
        os.Stat(file) → if NOT FOUND:
          git log --diff-filter=R -- {old_name} → find rename
          If renamed: replace old path with new path in task text
          If deleted: mark task with [STALE-REF: file.go] warning
        grep -r "func FuncName" → if NOT FOUND:
          Mark task with [STALE-REF: FuncName] warning
    Write patched tasks back to sprint-tasks-{epicID}.md.
    Log: "Patched 3 references in 2 tasks."

  Step P-2: Dependency Contract Check ($0, 2-5s)
    For each epic in wave N+1 that depends_on epic in wave N:
      Check: did the dependency epic actually complete?
      If completed: check if expected outputs exist (files from epic description).
      If not completed: mark dependent tasks with [DEP-MISSING: epicID] warning.
    Log: "Dependency check: 2/3 contracts satisfied."

  Step P-3: Knowledge Drift Flag ($0, 1s)
    Count new LEARNINGS entries since last wave.
    If > 3 new entries: scan remaining tasks for contradictions.
    Simple keyword matching: if LEARNINGS mentions "prisma 7.5" and task mentions
    "prisma.createClient" → append NOTE: "LEARNINGS indicate API change."


=== REACTIVE LAYER (inside execute loop) ===

STUCK DETECTED (progressFiles unchanged for C-1 iterations):
  │
  ├─ Level R-1: Error Injection ($0)
  │   Append verify_command + BLOCKER output to prompt. 2 retries.
  │
  └─ Level R-2: Task Rewrite + Epic Replan ($0.10-0.50)
      If R-1 exhausted:
        IF [STALE-REF] or [DEP-MISSING] warnings present on task:
          → Haiku rewrites task using warning context ($0.05)
        ELSE:
          → Epic replan for remaining tasks ($0.30-0.50)
      Max 1 rewrite + 1 replan per task.
      If both fail → cascade skip (temporary), wave-end replan batch.


=== WAVE-END REPLAN (triggered by failures) ===

AFTER WAVE N+1 EXECUTION:
  Count results: done / skipped / failed.
  IF any "needs-replan" epics:
    Batch epic replan for all marked epics.
    Re-execute wave with replanned tasks.
    Max 1 wave-level retry.
  IF >50% wave skipped:
    Interactive: R/S/A/P menu (P = full remaining plan replan).
    Non-interactive: automatic tail replan (regenerate all remaining waves).
```

### Key Insight: Proactive Layer Eliminates Most Reactive Triggers

The proactive layer (P-1, P-2, P-3) runs after every wave at $0. It catches:
- S-1 (API changed) via P-1 reference patching — task fixed before execution
- S-2 (missing prerequisite) via P-2 dependency check — flagged before execution
- S-4 (same root cause) via P-1 — all affected tasks patched in batch

The reactive layer only fires for:
- S-3 (wrong approach) — proactive can't detect semantic mismatches
- S-5 (mid-progress wall) — proactive only runs between waves
- Cases where P-1/P-2 patching was insufficient

### Context Given to Rewriter/Replanner

| Component | Haiku Rewrite (R-2) | Epic Replan (R-2) | Tail Replan (wave-end) |
|-----------|---------------------|-------------------|------------------------|
| Original task | Yes | Yes (all remaining) | All remaining epics |
| verify_command output | Yes | Yes | Yes (all failed) |
| [STALE-REF] warnings | Yes | Yes | Yes |
| [DEP-MISSING] warnings | Yes | Yes | Yes |
| LEARNINGS.md | Last 20 entries | Full | Full |
| Completed tasks | No | Yes | Yes |
| Git diff | No | Since wave start | Since run start |
| Epic summaries | No | Current epic | All completed epics |

### How Each Scenario Completes

| Scenario | Resolution Path | Extra Cost |
|----------|----------------|------------|
| S-1 (API changed) | P-1 patches reference before execute. Task runs cleanly. | $0 |
| S-2 (missing prereq) | P-2 flags [DEP-MISSING]. R-2 Haiku rewrites task to create missing piece. | $0.05 |
| S-3 (wrong approach) | R-1 error inject fails. R-2 epic replan with correct approach. | $0.30-0.50 |
| S-4 (multiple, same root cause) | P-1 patches all references in batch. No stuck tasks. | $0 |
| S-5 (mid-progress wall) | R-1 error inject + BLOCKER context. Claude adapts. | $0 |

### Code Changes Estimate

| File | Changes | Lines |
|------|---------|-------|
| cmd/ralph/plan.go | P-1 (reference patching), P-2 (dep check), P-3 (drift), wave-end replan | ~200 |
| runner/runner.go | R-1 (error inject), R-2 trigger (simplified: only 2 levels) | ~80 |
| runner/rewrite.go (new) | Haiku rewrite function | ~80 |
| runner/replan.go (new) | Epic replan function | ~100 |
| runner/reference_check.go (new) | os.Stat + git rename detection | ~80 |
| runner/prompts/rewrite.md (new) | Haiku rewrite prompt | ~40 |
| runner/prompts/replan-epic.md (new) | Epic replan prompt | ~60 |
| config/config.go | New config fields | ~20 |
| Total production | | ~660 |
| Total tests | | ~450 |
| Calendar estimate | | 15-18 days |

### Pros / Cons

**Pros:**
- Most problems prevented at $0 before they become stuck (60-70% estimated)
- Reactive layer is simple (only 2 levels: inject + rewrite/replan)
- Batch processing at wave boundaries is efficient for S-4 (same root cause)
- Clear separation: proactive code in plan.go, reactive code in runner.go

**Cons:**
- Proactive layer only runs at wave boundaries — S-5 (mid-progress wall) still needs reactive
- P-1 reference patching is language-fragile (parsing file/function references from markdown)
- Two separate code paths (proactive + reactive) to maintain
- 660 LOC is the most of all variants

---

## Variant 3: "Task-Centric Rewrite with Rollback"

### Philosophy
The task description is the only thing Claude follows (R-4). Therefore, the only meaningful action is REWRITING THE TASK. Focus all energy on producing the best possible rewritten task, with rollback if the rewrite makes things worse. No separate "replan" step — just increasingly aggressive task rewrites, up to and including replacing the task entirely.

### Full Chain

```
STUCK DETECTED (progressFiles unchanged for C-1 iterations):
  │
  ├─ Rewrite Level 0: Error Annotation ($0, 0s)
  │   Append verify_command output as a NOTE block to the task in sprint-tasks.md:
  │     "NOTE (auto-generated): verify_command reports: {errors}"
  │   This is PERSISTENT — Claude sees it on every retry (unlike append-system-prompt).
  │   2 retries with annotation. If still stuck → Level 1.
  │
  ├─ Rewrite Level 1: Haiku Surface Rewrite ($0.05, 10s)
  │   Haiku rewrites task: fix file paths, API names, function signatures.
  │   Input: task + errors + file tree.
  │   Output: rewritten task.
  │   BACKUP original to .ralph/task-originals/{hash}.md.
  │   Replace in sprint-tasks.md.
  │   1 retry. If still stuck → Level 2.
  │
  ├─ Rewrite Level 2: Opus Deep Rewrite ($0.20-0.50, 30-60s)
  │   Full Claude session (same model as execute) with READ-ONLY access.
  │   Session reads actual code to find correct API, correct types, correct paths.
  │   Rewrites task with verified code references.
  │   IMPORTANT: prompt explicitly says "DO NOT WRITE CODE. Output ONLY rewritten task."
  │   Max turns: 5. 1 attempt. If still stuck → Level 3.
  │
  ├─ Rewrite Level 3: Full Task Replacement ($0.20-0.50, 30-60s)
  │   Same model, but instead of rewriting: "This task is fundamentally wrong.
  │   Given the current code state and the task's INTENT, write a COMPLETELY NEW
  │   task description that achieves the same goal."
  │   The new task may have different AC, different approach, different files.
  │   If the replacement task also stucks → Cascade Skip (temporary).
  │
  └─ Cascade Skip → AUTOMATIC Wave-End Resolution:
      At wave end, for all cascade-skipped tasks:
        Group by epic. For each epic with 2+ skipped tasks:
          → Re-generate all remaining tasks for this epic.
        For epics with 1 skipped task:
          → Re-run Level 3 with more context (completed epic tasks as reference).

ROLLBACK MECHANISM:
  After each rewrite level, execute the rewritten task ONCE.
  If verify_command errors INCREASED compared to pre-rewrite:
    Rollback: restore original task from .ralph/task-originals/{hash}.md.
    Escalate to next level immediately (rewrite made things worse).
  If verify_command errors SAME or DECREASED:
    Continue with rewritten task.
```

### Key Insight: Everything Is a Task Rewrite

Instead of distinguishing "task rewrite" from "epic replan" from "plan regeneration," this variant treats everything as rewriting task descriptions at increasing depth:
- Level 0: Add information to existing task (cheapest)
- Level 1: Fix surface errors (API names, paths)
- Level 2: Fix deeper errors (requires reading code)
- Level 3: Replace task entirely (different approach)
- Wave-end: Bulk replace (epic-level regeneration)

This aligns perfectly with R-4: Claude follows the task. If the task is right, Claude executes correctly. All effort goes into making the task right.

### Rollback: Unique to This Variant

The rollback mechanism ensures rewrites never make things worse:

```
Before rewrite:
  verify_command → 3 errors (baseline)

After Level 1 rewrite:
  Execute once → verify_command → 5 errors
  5 > 3 → ROLLBACK, restore original, jump to Level 2

After Level 2 rewrite:
  Execute once → verify_command → 1 error
  1 < 3 → KEEP rewrite, continue execution
```

This requires verify_command to be configured (F-2). Without verify_command, no rollback — just sequential escalation.

### How Each Scenario Completes

| Scenario | Resolution Path | Extra Cost |
|----------|----------------|------------|
| S-1 (API changed) | Level 0 (annotation): Claude reads "prisma.createClient not a function" → adapts | $0 |
| S-1 (Claude ignores annotation) | Level 1 (Haiku rewrite): task says "new PrismaClient()" | $0.05 |
| S-2 (missing prereq) | Level 2 (Opus reads code, sees prereq missing, rewrites task to include creation step) | $0.30 |
| S-3 (wrong approach) | Level 3 (full replacement): new task with correct approach | $0.30-0.50 |
| S-4 (multiple, same cause) | First task → Level 2/3. Wave-end bulk regeneration for remaining. | $0.50-1.00 |
| S-5 (mid-progress wall) | Level 0 (annotation): specific error helps Claude past the wall | $0 |

### Code Changes Estimate

| File | Changes | Lines |
|------|---------|-------|
| runner/runner.go | Rewrite escalation state in execute loop, rollback logic | ~100 |
| runner/rewrite.go (new) | Level 0/1/2/3 rewrite functions, rollback | ~200 |
| runner/prompts/rewrite-haiku.md (new) | Level 1 prompt | ~30 |
| runner/prompts/rewrite-deep.md (new) | Level 2 prompt | ~50 |
| runner/prompts/rewrite-replace.md (new) | Level 3 prompt | ~50 |
| cmd/ralph/plan.go | Wave-end bulk regeneration | ~60 |
| config/config.go | ReplanBudgetUSD, MaxRewriteLevels | ~15 |
| Total production | | ~505 |
| Total tests | | ~380 |
| Calendar estimate | | 12-15 days |

### Pros / Cons

**Pros:**
- Conceptually simple: everything is a task rewrite (no separate "replan" concept)
- Rollback prevents making things worse — no other variant has this
- Opus deep rewrite (Level 2) can read actual code, most reliable rewrite
- Perfectly aligned with R-4 (Claude follows task)

**Cons:**
- Opus deep rewrite is expensive ($0.20-0.50) and risky (Claude may try to solve instead of rewrite)
- 4 rewrite levels = many iterations before giving up (could burn through budget)
- Level 3 (full replacement) may generate a task that contradicts other tasks in the epic
- No proactive prevention — all reactive

---

## Variant 4: "Minimal Viable Replan" (Phased Delivery)

### Philosophy
Start with the absolute minimum that satisfies all rules (R-1 through R-6), then add capabilities in phases. Phase 1 is the MVP — deploy in 5 days, iterate from real data.

### Full Chain — Phase 1 Only (~200 LOC, 5 days)

```
STUCK DETECTED (progressFiles unchanged for C-1 iterations):
  │
  ├─ Step 1: Error Injection ($0)
  │   Append verify_command output to execute prompt.
  │   "## Known Errors\n{verify_output}\nThe task description may be WRONG."
  │   Max 2 retries.
  │
  └─ Step 2: Task Annotation + Cascade Skip ($0)
      If Step 1 exhausted:
        Append structured NOTE to task in sprint-tasks.md:
          "NOTE: This task stuck after {N} attempts. Errors: {verify_output}"
        Skip task (temporary).
        Cascade skip dependent epics (F-1).
        Mark epic as "needs-replan" in state.

WAVE COMPLETION:
  Any "needs-replan" epics?
  YES → Log warning: "Epic {epicID} needs replan. Run: ralph plan --replan-epic {epicID}"
  Non-interactive mode:
    IF auto_replan enabled: launch epic replan session automatically.
    ELSE: skip, continue to next wave.
  Interactive mode:
    R/S/A/P menu. P launches epic replan.

EPIC REPLAN (if triggered):
  Launch Claude session with replan prompt.
  Context: epic description + completed tasks + failed tasks with notes + verify errors.
  Output: new task list for the epic.
  Replace sprint-tasks-{epicID}.md.
  Re-execute wave for this epic only.
  Max 1 replan per epic per run.
```

### Phase 2 (adds ~200 LOC, +5 days)

```
ADD to stuck detection:
  Between Step 1 and Step 2:
    Step 1.5: Haiku Task Rewrite ($0.05)
    Short LLM session rewrites the task.
    Input: task + errors + LEARNINGS + file tree.
    1 retry with rewritten task.

ADD to wave boundaries:
  Reference Patching (P-1): os.Stat check on task references before execution.
  If broken reference found → auto-patch (rename detection via git log).

ADD to epic replan:
  Task Insertion: if replan detects missing prerequisite, insert rather than regenerate.
```

### Phase 3 (adds ~150 LOC, +5 days)

```
ADD:
  Pre-execute readiness check (verify_command BEFORE execute).
  Opus deep rewrite as fallback after Haiku rewrite.
  Plan validation gate after each wave ($0 algorithmic check).
  Tail replan for >50% wave failure.
```

### Why "Minimal Viable"

Phase 1 alone satisfies all rules:
- R-1: progressFiles() respects multi-iteration (dirty files = progress)
- R-2: No permanent skip — "needs-replan" + wave-end replan
- R-3: Non-interactive auto-replan if config enabled
- R-4: Task annotation puts error info INTO the task text
- R-5: LEARNINGS fed to epic replan session
- R-6: verify_command output is the primary error signal

Phase 1 handles scenarios:
- S-1: Error injection often sufficient (Claude sees real error)
- S-2: Epic replan generates the missing prerequisite
- S-3: Epic replan with new approach
- S-4: Cascade skip + epic replan at wave end
- S-5: Error injection helps past the wall

### Code Changes Estimate (Phase 1 ONLY)

| File | Changes | Lines |
|------|---------|-------|
| runner/runner.go | Error injection in execute loop, stuck annotation | ~60 |
| cmd/ralph/plan.go | Wave-end needs-replan check, epic replan trigger | ~80 |
| runner/replan.go (new) | replanEpic() session launcher | ~80 |
| runner/prompts/replan-epic.md (new) | Epic replan prompt | ~50 |
| config/config.go | AutoReplanEnabled bool, ReplanBudgetUSD | ~15 |
| Total production (Phase 1) | | ~285 |
| Total tests (Phase 1) | | ~200 |
| Calendar (Phase 1) | | 5-7 days |

### Pros / Cons

**Pros:**
- Fastest to ship (5 days for Phase 1)
- Lowest risk (Phase 1 = only error injection + annotation + existing replan)
- Each phase is independently valuable
- Real data from Phase 1 informs Phase 2 design decisions

**Cons:**
- Phase 1 alone handles maybe 50% of stuck tasks (no LLM rewrite)
- Epic replan at wave boundary = delay (not immediate like Variant 1)
- Three phases = potentially 15 days total, same as Variant 1 done all at once
- "Minimal" may feel incomplete to user

---

## Variant 5: "Signal-First Architecture"

### Philosophy
The quality of the rewrite depends entirely on the quality of the signal. Invest in collecting the BEST possible signal about WHY a task is stuck, then feed that signal to a single, well-designed rewrite step. One rewrite with great context beats five rewrites with poor context.

### Signal Collection (before any rewrite)

```
STUCK DETECTED:
  │
  ├── Signal 1: verify_command output ($0, 2s)
  │   Run project's test/build command.
  │   Parse: error messages, file:line references, undefined symbols.
  │   Structured output: {errors: [{file, line, message, symbol}]}
  │
  ├── Signal 2: BLOCKER marker ($0, 0s)
  │   Parse Claude's last output for [BLOCKER: reason].
  │   If present: structured {blocker_reason, blocker_entity}
  │
  ├── Signal 3: File diff analysis ($0, 1s)
  │   git diff --stat: what files were touched (even without commit).
  │   git diff: what changes were attempted but not committed.
  │   This shows WHAT Claude tried to do.
  │
  ├── Signal 4: LEARNINGS entries ($0, 0s)
  │   Last 10 LEARNINGS entries relevant to current task.
  │   Filter by: file names in task, package names in task, keyword overlap.
  │
  └── Signal 5: Reference validity check ($0, 2s)
      For each file/function reference in task description:
        os.Stat / grep -r check.
      Output: {valid_refs: [...], broken_refs: [...]}

COMBINED SIGNAL (StuckDiagnostic struct):
  {
    task_text: "...",
    verify_errors: [{file, line, message}],
    blocker: {reason, entity} | null,
    attempted_changes: "git diff output",
    relevant_learnings: ["...", "..."],
    broken_references: ["middleware/auth.go", "validate()"],
    valid_references: ["config/config.go", "runner.Execute()"],
    iteration_count: 5,
    cost_so_far: 1.75
  }
```

### Single Rewrite Decision

```
WITH StuckDiagnostic:
  │
  ├─ IF broken_references > 0 AND verify_errors reference those same files:
  │   DIAGNOSIS: stale references (S-1)
  │   ACTION: Algorithmic patching ($0) — find renames via git, replace in task.
  │   No LLM needed. Retry immediately.
  │
  ├─ IF verify_errors contain "undefined:" or "not found" for symbols NOT in task:
  │   DIAGNOSIS: missing prerequisite (S-2)
  │   ACTION: Task Insertion via Haiku ($0.05-0.10)
  │   Haiku generates prerequisite task using full diagnostic as input.
  │
  ├─ IF attempted_changes show Claude tried multiple approaches (3+ distinct patterns in diff):
  │   DIAGNOSIS: wrong approach (S-3)
  │   ACTION: Haiku rewrite with approach pivot ($0.05-0.10)
  │   Prompt: "Claude tried these approaches and all failed: {diff_summary}.
  │            Rewrite the task with a DIFFERENT approach."
  │
  ├─ IF attempted_changes are empty (Claude did nothing):
  │   DIAGNOSIS: task too complex or prerequisite missing
  │   ACTION: Epic replan ($0.20-0.50)
  │   Task may be impossible as described.
  │
  └─ DEFAULT (unclear diagnosis):
      ACTION: Haiku rewrite with full diagnostic context ($0.05-0.10)
      Haiku sees everything: errors, diff, learnings, broken refs.
      Best-effort rewrite.

AFTER REWRITE (any action):
  Retry task once.
  IF still stuck:
    Epic replan ($0.20-0.50) — regardless of initial diagnosis.
    Max 1 replan per epic.
    If replanned and still stuck → cascade skip (temporary).
```

### Key Insight: Diagnosis-Driven Rewrite

Instead of a fixed escalation ladder (try cheap → try expensive → try more expensive), this variant DIAGNOSES the problem first, then applies the RIGHT fix. The diagnosis uses only $0 signals — the cost is in the collection/analysis code, not in LLM calls.

This means:
- S-1 (stale reference) is ALWAYS fixed at $0 — no escalation needed
- S-2 (missing prereq) goes straight to task insertion — no wasted error injection steps
- S-3 (wrong approach) gets a rewrite that explicitly says "try different approach" — not generic
- S-4 (same root cause) — diagnosis identifies the shared broken reference, patches all tasks at once

### How Each Scenario Completes

| Scenario | Diagnosis | Action | Extra Cost |
|----------|-----------|--------|------------|
| S-1 (API changed) | broken_references > 0 | Algorithmic patching | $0 |
| S-2 (missing prereq) | undefined symbol not in task | Task insertion | $0.10 |
| S-3 (wrong approach) | 3+ approaches in diff | Approach-pivot rewrite | $0.10 |
| S-4 (same root cause) | Same broken_reference in 3 tasks | Batch patching | $0 |
| S-5 (mid-progress wall) | verify_errors + non-empty diff | Targeted rewrite with errors | $0.10 |

### Code Changes Estimate

| File | Changes | Lines |
|------|---------|-------|
| runner/diagnostic.go (new) | StuckDiagnostic struct, collectDiagnostic(), classifyStuck() | ~180 |
| runner/runner.go | Replace stuck feedback injection with diagnostic-driven rewrite | ~80 |
| runner/rewrite.go (new) | patchReferences(), rewriteViaHaiku(), insertPrerequisite() | ~120 |
| runner/replan.go (new) | replanEpic() | ~100 |
| runner/prompts/rewrite-pivot.md (new) | Approach pivot prompt | ~40 |
| runner/prompts/rewrite-generic.md (new) | Generic rewrite prompt | ~40 |
| runner/prompts/replan-epic.md (new) | Epic replan prompt | ~50 |
| cmd/ralph/plan.go | Wave-end batch operations | ~40 |
| config/config.go | Config fields | ~15 |
| Total production | | ~665 |
| Total tests | | ~500 |
| Calendar estimate | | 15-18 days |

### Pros / Cons

**Pros:**
- Right fix for the right problem — no wasted escalation steps
- Cheapest per-fix average cost (S-1 always $0, S-2/S-3 always $0.10)
- Diagnosis data is valuable for metrics and learning (even if rewrite fails)
- Batch patching for S-4 is uniquely effective

**Cons:**
- Most complex implementation (diagnosis engine + 4 action types)
- Diagnosis accuracy depends on regex/heuristic classification — may misdiagnose
- 665 LOC + 500 test lines = largest codebase change
- "Attempted changes" analysis (git diff on uncommitted work) may be noisy

---

## Variant 6: "Rewrite-or-Regen Binary" (Simplest Possible)

### Philosophy
Don't overthink it. There are exactly two problems: (1) task description is wrong, and (2) plan structure is wrong. Apply exactly one fix for each. No escalation, no diagnosis, no rollback. Two tools, one decision point.

### Full Chain

```
STUCK DETECTED (progressFiles unchanged for C-1 iterations):
  │
  ├── Collect: verify_command output + BLOCKER marker
  │
  ├── Question: Is this the FIRST stuck event for this task?
  │   │
  │   ├── YES → REWRITE
  │   │   Launch Haiku session to rewrite the task.
  │   │   Input: task + verify_command + LEARNINGS (last 10 entries) + file tree.
  │   │   Output: rewritten task text.
  │   │   Replace in sprint-tasks.md.
  │   │   Reset stuck counter. Continue execution.
  │   │   Cost: $0.05
  │   │
  │   └── NO (already rewritten once) → REGEN
  │       The task was already rewritten and still stuck.
  │       This means the problem is bigger than one task.
  │       → EPIC REGEN: regenerate ALL remaining tasks for this epic.
  │       Launch Claude session with epic description + completed tasks
  │         + failed tasks (with verify errors) + LEARNINGS.
  │       Replace sprint-tasks-{epicID}.md.
  │       Re-execute epic from the new task list.
  │       Cost: $0.20-0.50
  │       Max 1 regen per epic. If regen'd tasks also stuck → cascade skip.
  │       Cascade-skipped epics marked "needs-regen" for wave-end processing.
  │
  └── Error injection as BACKGROUND (always, regardless of rewrite/regen):
      Append verify_command output to execute prompt.
      Free context for Claude on every retry.

WAVE-END:
  Count "needs-regen" epics.
  IF any:
    Re-run epic regen for each.
    Re-execute wave for those epics.
    Max 1 wave retry.
  IF >50% wave failed even after regen:
    Log diagnostic. Mark run as "partial."
    Interactive: R/S/A/P menu.
    Non-interactive: continue to next wave (some waves may be unblocked).
```

### The Decision Is Binary

```
First stuck?  ──YES──→  REWRITE the task (cheap, fast)
              ──NO───→  REGEN the epic (expensive, thorough)
```

No diagnosis needed. No escalation levels. One bit of state: `wasRewritten bool` per task.

### How Each Scenario Completes

| Scenario | Path | Cost | Explanation |
|----------|------|------|-------------|
| S-1 (API changed) | REWRITE: Haiku fixes API reference | $0.05 | Haiku sees verify error "createClient not a function", fixes |
| S-2 (missing prereq) | REWRITE fails → REGEN: epic regen creates the missing task | $0.35 | Rewrite can't create prerequisite; regen restructures task list |
| S-3 (wrong approach) | REWRITE changes approach → success | $0.05 | Or: REWRITE fails → REGEN with full code context | $0.35 |
| S-4 (same root cause) | First task: REWRITE. If fails: REGEN catches all remaining. | $0.35 | Regen regenerates all remaining tasks considering what's broken |
| S-5 (mid-progress wall) | Error injection (always on) helps Claude past wall. No rewrite needed. | $0 | Verify output in prompt sufficient |

### Code Changes Estimate

| File | Changes | Lines |
|------|---------|-------|
| runner/runner.go | Stuck detection → rewrite/regen decision, error injection always-on | ~80 |
| runner/rewrite.go (new) | rewriteViaHaiku() — single function | ~60 |
| runner/replan.go (new) | regenEpic() — single function | ~80 |
| runner/prompts/rewrite.md (new) | Haiku rewrite prompt | ~40 |
| runner/prompts/regen-epic.md (new) | Epic regen prompt | ~50 |
| cmd/ralph/plan.go | Wave-end needs-regen processing | ~50 |
| config/config.go | Config fields | ~10 |
| Total production | | ~370 |
| Total tests | | ~250 |
| Calendar estimate | | 7-10 days |

### Pros / Cons

**Pros:**
- Simplest design: 1 decision point, 2 actions, ~370 LOC
- Easy to test: only 2 code paths (rewrite / regen)
- Easy to reason about: "Was it rewritten?" → yes/no
- Fastest to implement after Variant 4 Phase 1
- Low cognitive load for maintainer

**Cons:**
- No proactive prevention — all reactive
- No fine-grained diagnosis — may apply regen when a simple reference fix would work
- Haiku rewrite without code access may fail on complex tasks
- No rollback — if rewrite makes things worse, must go all the way to regen
- Binary decision may not be nuanced enough for S-5 (mid-progress wall)

---

## Comparison Matrix

| Criterion | V1: Escalation Ladder | V2: Two-Speed | V3: Task-Centric | V4: MVP Phased | V5: Signal-First | V6: Binary |
|-----------|----------------------|---------------|------------------|----------------|------------------|------------|
| **Total LOC** | ~550 | ~660 | ~505 | ~285 (Ph1) | ~665 | ~370 |
| **Calendar** | 12-15 days | 15-18 days | 12-15 days | 5-7 (Ph1) | 15-18 days | 7-10 days |
| **Proactive prevention** | No | Yes (P-1/2/3) | No | No (Ph1) | No | No |
| **LLM rewrite** | Haiku only | Haiku only | Haiku + Opus | None (Ph1) | Haiku only | Haiku only |
| **Rollback** | No | No | Yes | No | No | No |
| **Diagnosis** | No (escalation) | No (flag-based) | No (escalation) | No | Yes (5 signals) | No |
| **Max cost per stuck** | $0.50 | $0.50 | $0.80 | $0.50 | $0.50 | $0.35 |
| **Avg cost per stuck** | $0.10 | $0.05 | $0.15 | $0 (Ph1) | $0.08 | $0.15 |
| **Satisfies R-1** | Yes | Yes | Yes | Yes | Yes | Yes |
| **Satisfies R-2** | Yes | Yes | Yes | Yes | Yes | Yes |
| **Satisfies R-3** | Yes | Yes | Yes | Yes | Yes | Yes |
| **Satisfies R-4** | Partial | Partial | Full | Partial | Full | Partial |
| **S-1 coverage** | Good | Best | Good | Fair | Best | Good |
| **S-2 coverage** | Best | Good | Good | Fair | Best | Good |
| **S-3 coverage** | Good | Good | Best | Fair | Good | Fair |
| **S-4 coverage** | Good | Best | Fair | Fair | Best | Good |
| **S-5 coverage** | Good | Good | Good | Good | Good | Good |
| **Testability** | Hard (5 paths) | Medium | Hard (4 levels) | Easy | Hard (4 actions) | Easy |
| **Phased delivery** | No | No | No | Yes | No | No |

---

## Scenario Walk-Throughs

### Scenario S-1: Task References Obsolete API

**Setup:** Task says "Implement database connection using `prisma.createClient()` in `src/db/connection.ts`."
Code evolved: Prisma 7.5 removed `createClient()`, replaced with `new PrismaClient({ adapter: ... })`.
verify_command output: `Error: prisma.createClient is not a function at src/db/connection.ts:14:22`

| Variant | What happens | Iterations | Extra cost |
|---------|-------------|------------|------------|
| V1 | Step 2: error inject → Claude sees "not a function" → adapts → SUCCESS | 1 | $0 |
| V2 | P-1: os.Stat finds `src/db/connection.ts` exists. No broken reference. R-1: error inject → SUCCESS | 1 | $0 |
| V3 | Level 0: annotation with error → Claude adapts → SUCCESS | 1 | $0 |
| V4 | Step 1: error inject → SUCCESS | 1 | $0 |
| V5 | Diagnosis: verify error + valid file ref. Action: error inject → SUCCESS | 1 | $0 |
| V6 | Background error inject → SUCCESS. No rewrite needed. | 1 | $0 |

**All variants handle S-1 at $0.** Error injection is sufficient for API-level changes where the file exists.

### Scenario S-2: Missing Prerequisite

**Setup:** Task says "Add validation middleware using `validate()` from `src/validators/index.ts`."
The validators module was never created — it was supposed to be in a previous task that was skipped.
verify_command: `Error: Cannot find module '../validators' (MODULE_NOT_FOUND)`

| Variant | What happens | Iterations | Extra cost |
|---------|-------------|------------|------------|
| V1 | Step 2 fails (can't inject missing module). Step 3: Haiku rewrites to "create validators module". Step 4A: inserts prereq task. Prereq executes. Original retries → SUCCESS. | 4 | $0.15 |
| V2 | P-2: dependency check flags [DEP-MISSING: validators]. R-2: Haiku rewrites task to include module creation → SUCCESS. | 1 | $0.05 |
| V3 | Level 0 fails. Level 1 (Haiku): can't fix (module truly missing). Level 2 (Opus reads code): rewrites to "create validators/index.ts then add middleware" → SUCCESS. | 3 | $0.30 |
| V4 | Step 1 fails. Step 2: annotation + skip. Wave-end epic replan generates prerequisite task → SUCCESS. | Wave boundary | $0.30 |
| V5 | Diagnosis: "undefined module" not in task refs. Action: task insertion ($0.10) → SUCCESS. | 1 | $0.10 |
| V6 | REWRITE: Haiku may or may not fix (no code access). If fails → REGEN: epic generates prereq → SUCCESS. | 2-3 | $0.05-0.35 |

**V2 and V5 are fastest** (proactive detection / diagnosis). V4 is slowest (waits for wave end). V3 is most expensive.

### Scenario S-3: Wrong Approach

**Setup:** Task says "Store user sessions using HTTP cookies in `src/middleware/session.ts`."
But the auth epic built JWT tokens, not session cookies. No cookie infrastructure exists.
verify_command: all tests pass (no compilation error, but session.ts is empty).

| Variant | What happens | Iterations | Extra cost |
|---------|-------------|------------|------------|
| V1 | Step 2: no useful errors to inject (tests pass, file is empty). Step 3: Haiku may realize JWT vs cookies mismatch if LEARNINGS mention JWT. Step 4B: epic replan with completed tasks as context → sees JWT was built, generates JWT-based session tasks → SUCCESS. | 4-6 | $0.35 |
| V2 | No proactive detection (no broken refs, no missing deps). R-1: no errors. R-2: epic replan → SUCCESS. | 5+ | $0.30 |
| V3 | Level 0: no errors to annotate. Level 1: Haiku may not detect (no error signal). Level 2: Opus reads code, sees JWT, rewrites: "Store sessions using JWT tokens" → SUCCESS. | 3 | $0.30 |
| V4 | Step 1: no errors. Step 2: annotation (empty), skip. Wave-end epic replan → SUCCESS. | Wave boundary | $0.30 |
| V5 | Diagnosis: attempted_changes empty or show cookie code. No clear error. Action: Haiku rewrite with full diagnostic. If LEARNINGS mention JWT → success. Else → epic regen. | 2-3 | $0.10-0.40 |
| V6 | REWRITE: Haiku with LEARNINGS. If JWT mentioned → success. Else → REGEN → SUCCESS. | 2-3 | $0.05-0.35 |

**S-3 is the hardest scenario.** No verify errors to signal the problem. V3 (Opus reads code) is most reliable. V5 depends on LEARNINGS quality.

### Scenario S-4: Multiple Tasks, Same Root Cause

**Setup:** 3 tasks reference `middleware/auth.go` which was never created because the auth epic used a different file structure (`lib/auth/jwt.ts` instead).

| Variant | What happens | Iterations | Extra cost |
|---------|-------------|------------|------------|
| V1 | Task 1 stuck → Step 3 (rewrite) or Step 4B (epic replan). Remaining 2 tasks get fixed by replan. | 4-6 per first task | $0.35 |
| V2 | P-1: all 3 tasks have broken reference `middleware/auth.go`. Batch patching replaces with `lib/auth/jwt.ts`. All 3 tasks run cleanly. | 0 | $0 |
| V3 | Task 1: Level 1 patches reference. Task 2: Level 1 patches. Task 3: Level 1 patches. 3 separate rewrites. | 3 per task | $0.15 |
| V4 | Task 1: error inject fails, skip. Task 2: same, skip. Task 3: same, skip. Wave-end: epic regen. | Wave boundary | $0.30 |
| V5 | Task 1: diagnosis finds broken_reference → algorithmic patch ($0). Batch patches tasks 2 and 3. | 0 for tasks 2-3 | $0 |
| V6 | Task 1: REWRITE (Haiku). Task 2: REWRITE. Task 3: REWRITE. 3 separate rewrites. | Per task | $0.15 |

**V2 and V5 dominate** — batch detection and patching at $0. V4 is worst (waits for wave end, pays $0.30 for regen).

---

## Recommendations

### If "fastest to deliver" is the priority: **Variant 4 (MVP Phased)**

- 5-7 days for Phase 1 with all rules satisfied
- Real data from Phase 1 informs what Phase 2 should include
- Lowest risk: error injection + annotation are proven patterns
- Weakness: 50% stuck coverage in Phase 1, improving with each phase

### If "best stuck coverage per dollar" is the priority: **Variant 5 (Signal-First)**

- Diagnosis-driven means right fix for right problem
- S-1 and S-4 solved at $0 (algorithmic patching)
- S-2 and S-3 solved at $0.10 (targeted rewrite)
- Weakness: most complex to implement (665 LOC), diagnosis heuristics may misclassify

### If "simplest architecture" is the priority: **Variant 6 (Binary)**

- 370 LOC, 7-10 days, two code paths
- Easy to test, easy to maintain
- Binary decision: rewrite once, then regen if still stuck
- Weakness: no diagnosis means paying for regen when a cheap patch would work

### If "immediate reaction to every stuck" is the priority: **Variant 1 (Escalation Ladder)**

- Responds within the execute loop, never waits for wave boundary
- 5-step graduated escalation from $0 to $0.50
- Each step is a meaningful action
- Weakness: complex state machine (5 steps), hard to test all paths

### If "prevent before cure" is the priority: **Variant 2 (Two-Speed)**

- Proactive layer catches 60-70% of problems at $0
- S-1 and S-4 never even become stuck tasks
- Reactive layer is simple (2 levels)
- Weakness: proactive layer only runs at wave boundaries, most code overall

### Suggested Hybrid

Combine Variant 4 (phased delivery) with Variant 5 (signal collection):

**Phase 1 (5 days):** Variant 4 Phase 1 as-is: error injection + annotation + cascade skip + wave-end replan.

**Phase 2 (7 days):** Add Variant 5's diagnostic engine: `collectDiagnostic()` → `classifyStuck()` → targeted action. Replace the dumb error injection with diagnosis-driven rewrite-or-patch.

**Phase 3 (5 days):** Add Variant 2's proactive layer: reference patching at wave boundaries. By this point we have real data on which stuck types are most common.

This gives: fast delivery (Phase 1), smart reactions (Phase 2), prevention (Phase 3). Total: ~600 LOC across 17 days, with value delivered at each phase.
