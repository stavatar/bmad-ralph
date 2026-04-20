# Verification: Unified Escalation Ladder (3-Trigger Design)

Date: 2026-03-17 | Architect: Claude Opus 4.6 (1M context)
Inputs: session-summary-replan, interview-tracker, final-replan-options, all-open-issues (24 P-issues), runner.go (execute loop), execute.md, config.go, defaults.yaml, 2 feedback memory files

---

## 1. Unified Ladder Analysis

### 1.1 Correctness of the 5-step ladder

The ladder is **logically sound** with one structural issue.

```
Step 0: Haiku diagnostic ($0.02)  — "continue / rewrite / add prerequisite"
Step 1: Error injection ($0)      — verify_command errors in prompt, 2 retries
Step 2: Haiku rewrite ($0.05)     — rewrite task description, reset counters
Step 3: Epic regen ($0.30)        — regenerate remaining tasks of epic, max 1
Step 4: Tail replan ($0.50-1.00)  — regenerate ALL remaining waves
Step 5: Cascade skip (temporary)  — log diagnostics for human review
```

**What works well:**

- Graduated cost: most problems resolve at $0 (Step 1) or $0.05 (Step 2). Only systemic failures reach $0.30+.
- Each step has clear max retries preventing infinite loops: Step 1 = 2 retries, Step 2 = 1 rewrite, Step 3 = 1 per epic, Step 4 = 1 per run.
- Step 5 as "last resort temporary" respects R-2 (no permanent skip).
- R-4 compliance is FULL from Step 2 onward (task is rewritten, not just annotated).

**Structural issue: Step 0 placement for EXHAUSTED trigger.**

EXHAUSTED enters at Step 0 (diagnostic), but the diagnostic output can be "continue" (meaning: give more time). This is correct for EXHAUSTED because the root cause is ambiguous -- the task might just need more iterations. However, "continue" from Step 0 has no defined behavior: does it reset max_iterations? Add more attempts within the same review cycle? This needs explicit definition.

**RECOMMENDATION:** Define "continue" from Step 0 as: reset `executeAttempts` to 0 within the current review cycle, add 1 extra review cycle if needed. Essentially "give 3 more attempts." Track a `diagnosticContinueCount` per task (max 1) to prevent infinite "continue" loops.

### 1.2 Full ladder traversal

**Can a task go through ALL steps 0 -> 1 -> 2 -> 3 -> 4 -> 5?**

Not directly -- the entry points skip steps. The full traversal depends on the trigger:

- **STUCK:** Step 1 -> 2 -> 3 -> 4 -> 5. YES, full linear traversal (5 steps).
- **SPINNING:** Step 2 -> 3 -> 4 -> 5. Four steps, skipping Step 0 and Step 1 (correct: error injection is futile after 18 iterations).
- **EXHAUSTED:** Step 0 -> (if "rewrite") -> Step 2 -> 3 -> 4 -> 5. Five steps. But Step 0 can also say "continue" (retry without escalation) or "add prerequisite" (which is a variant of Step 3).

**ISSUE:** Step 0's "add prerequisite" output bypasses Steps 1-2 and jumps to Step 3 logic. This is architecturally clean (diagnosis says "bigger problem"), but the ladder diagram implies linear progression. The document should explicitly state Step 0 can JUMP to Step 3.

### 1.3 Infinite loop prevention

| Step | Counter/Flag | Max | What happens at max |
|------|-------------|-----|---------------------|
| Step 0 | `diagnosticCount` per task | 1 | Escalate to Step 2 |
| Step 1 | `errorInjectionRetries` per task | 2 | Escalate to Step 2 |
| Step 2 | `wasRewritten` boolean per task | 1 | Escalate to Step 3 |
| Step 3 | `epicRegenCount` per epic | 1 | Escalate to Step 4 |
| Step 4 | `tailReplanCount` per run | 1 | Escalate to Step 5 |
| Step 5 | N/A | N/A | Cascade skip + log, wave continues |

**FINDING:** The counters are per different scopes (task, epic, run). This is correct: a task can be rewritten once, but a different task in the same epic can also trigger epic regen. The per-epic cap prevents regen-regen loops. The per-run tail replan cap prevents global thrashing.

**MISSING:** No explicit counter for Step 2 retry attempts after rewrite. The design says "reset counters, retry execute" -- but retry with what limits? If the rewritten task hits stuck_threshold again, does it go to Step 3 immediately, or try error injection (Step 1) first?

**RECOMMENDATION:** After Step 2 (rewrite), the task re-enters execution with fresh counters (`consecutiveNoCommit = 0`, `executeAttempts = 0`). If it triggers STUCK again, it goes directly to Step 3 (not back to Step 1 -- the rewrite already incorporated verify_command errors). Track `wasRewritten: true` to enforce this bypass.

### 1.4 State tracking requirements

New per-task state fields needed:
```go
type TaskEscalation struct {
    ErrorInjectionRetries int    // Step 1 counter
    WasRewritten          bool   // Step 2 flag
    DiagnosticDone        bool   // Step 0 flag (EXHAUSTED only)
    OriginalTaskBackup    string // path to backup before rewrite
}
```

New per-epic state field:
```go
EpicRegenCount int // Step 3 counter, in EpicState or in-memory map
```

New per-run state field:
```go
TailReplanDone bool // Step 4 flag
```

---

## 2. Trigger Analysis

### 2.1 Trigger definitions (verified against runner.go)

**STUCK:** `progressFiles()` unchanged for `stuck_threshold` (default=3) consecutive iterations. Currently, runner.go:1283-1295 tracks `consecutiveNoCommit` but only checks HEAD SHA, not dirty files. The design adds `progressFiles()` which checks tracked dirty + untracked files. This is correct and aligns with F-5/C-1.

**Code location:** runner.go:1276-1295, specifically `headAfter == cycleStartSHA` block. The new `progressFiles()` comparison replaces the current `consecutiveNoCommit++` logic.

**SPINNING:** Task survived ALL `max_review_iterations` (6) review cycles, each with `max_iterations` (3) execute attempts. Currently at runner.go:1716, `reviewCycles >= r.Cfg.MaxReviewIterations` triggers emergency gate or `reviewExhausted = true; break`.

**Code location:** runner.go:1716-1776 (review cycles exhausted block). SPINNING fires AFTER this block instead of the current behavior (skip to next task or gate prompt).

**EXHAUSTED:** All 3 execute attempts within ONE review cycle exhausted without any commit. Currently at runner.go:1356, `executeAttempts >= r.Cfg.MaxIterations`. Dirty files WERE changing (not stuck).

**Code location:** runner.go:1354-1407 (execute attempts exhausted block).

### 2.2 Mutual exclusivity analysis

**Can STUCK and EXHAUSTED fire simultaneously?**

NO, they are mutually exclusive by definition:
- STUCK requires: progressFiles() did NOT change for stuck_threshold iterations.
- EXHAUSTED requires: dirty files WERE changing (otherwise it would be STUCK).

However, there is a subtle edge case: what if dirty files changed for iterations 1-2 but not for iteration 3 (the last)? In this case, `consecutiveNoCommit` would be 1 (not >= stuck_threshold=3), so STUCK does not fire. And executeAttempts reaches max_iterations=3, so EXHAUSTED fires. This is correct -- the task showed SOME progress but didn't complete.

**Can SPINNING and STUCK overlap?**

Theoretically possible: a task goes through 18 iterations, and in the LAST few iterations files stop changing. But by definition:
- SPINNING requires: review cycles exhausted (reviewCycles >= max_review_iterations).
- STUCK requires: consecutive no-progress >= stuck_threshold within a SINGLE review cycle.

If stuck fires within a review cycle, it triggers Step 1 (error injection) BEFORE the task could reach SPINNING. So STUCK preempts SPINNING. If STUCK escalation (Steps 1-5) doesn't resolve the task, the review cycle counter continues to increment, and eventually SPINNING fires.

**FINDING:** STUCK and SPINNING CAN fire on the same task sequentially -- STUCK during early cycles, SPINNING when review cycles exhaust. This is correct behavior: the escalation ladder for STUCK (Steps 1-2) ran but failed, and the task continued cycling until SPINNING triggered.

**Priority resolution:**

| Condition | Trigger | Why |
|-----------|---------|-----|
| progressFiles unchanged, stuck_threshold reached | STUCK | Files not changing = cheap fix first |
| executeAttempts exhausted, dirty files changed | EXHAUSTED | Ambiguous -- diagnose |
| reviewCycles exhausted | SPINNING | All cycles used up = task description problem |

STUCK is checked EVERY iteration (inner loop). EXHAUSTED and SPINNING are checked at loop boundaries. Natural priority: STUCK > EXHAUSTED > SPINNING. This is correct.

### 2.3 Definitional gap: EXHAUSTED vs normal multi-iteration

**CRITICAL CONCERN:** EXHAUSTED fires when `executeAttempts >= max_iterations` (currently 3) with no commit but dirty files changed. But per R-1, a task normally takes 5-6 iterations WITHOUT commit. With max_iterations=3, EXHAUSTED fires on EVERY normal task!

**Wait -- reread runner.go:** The execute retry loop (runner.go:1105-1436) increments `executeAttempts` only on `needsRetry` (line 1355). `needsRetry` is set true when `headAfter == cycleStartSHA` (no commit, line 1296) or on exit error (line 1168). After 3 no-commit iterations, execute attempts exhaust, and the CURRENT behavior is emergency gate or fatal error.

This means the current system already treats 3 no-commit attempts as "exhausted." R-1 says 5-6 iterations are normal, but max_iterations=3 (defaults.yaml line 4) means only 3 attempts per review cycle. The actual 5-6 iterations come from multiple review cycles (6 review cycles x 3 attempts = 18 total attempts).

**So EXHAUSTED actually means:** 3 execute attempts in ONE review cycle, no commit. This is the current "execute attempts exhausted" condition. The Haiku diagnostic at Step 0 is appropriate: the task might be too big for 3 attempts, or the description might be wrong.

**VERIFIED:** EXHAUSTED definition is correct and does NOT conflict with R-1.

---

## 3. Per-Step Mechanics

### Step 0: Haiku Diagnostic ($0.02)

**Trigger:** EXHAUSTED (3/3 execute attempts, dirty files changed, no commit).
**Input to diagnostic session:**
- Task description (from sprint-tasks.md)
- verify_command output (if configured)
- LEARNINGS (last 10 entries)
- File tree (git ls-files)
- Session exit code and error messages

**Diagnostic prompt example:**
```
You are analyzing a stuck coding task. The executor attempted 3 times,
modified files, but couldn't commit. Analyze the context and recommend:

- "continue" — task needs more time, give 3 more attempts
- "rewrite" — task description is wrong/stale, rewrite needed
- "prerequisite" — missing dependency, add a prerequisite task

Task: [task description]
Errors: [verify_command output]
Recent learnings: [LEARNINGS excerpt]
Files changed: [dirty files list]
```

**Output:** Structured response parsed by ralph:
```go
type DiagnosticResult struct {
    Action string // "continue", "rewrite", "prerequisite"
    Reason string // explanation for logging
}
```

**Decision application:**
- "continue" -> reset executeAttempts, add 1 extra review cycle allowance.
- "rewrite" -> proceed to Step 2 (Haiku rewrite).
- "prerequisite" -> proceed to Step 3 variant (task insertion before current task).

**Code location:** New function `runDiagnostic()` in `runner/escalation.go`. Called from runner.go:1354-1407 (execute attempts exhausted block), BEFORE the current emergency gate logic.

**Model:** `diagnostic_model` from config (default: `claude-haiku-4-5`).

**CONCERN:** Haiku structured output parsing reliability. Haiku may return free-text instead of exact keywords.

**MITIGATION:** Parse with regex `(?i)\b(continue|rewrite|prerequisite)\b` in response. Default to "rewrite" if unparseable (conservative: task gets rewritten).

### Step 1: Error Injection ($0)

**Trigger:** STUCK (progressFiles unchanged for stuck_threshold iterations).
**Mechanics:** Run verify_command (e.g., `go test ./...`), capture stderr/stdout (truncated to 2000 chars to prevent sprint-tasks.md bloat -- addresses F3.1-D1). Inject into execute prompt via `appendSysPrompt`.

**Code location in runner.go:** After stuck detection at line 1284, BEFORE the current `InjectFeedback()` call at line 1289:

```go
// runner.go:1284-1295 — MODIFIED:
if r.Cfg.StuckThreshold > 0 && consecutiveNoCommit >= r.Cfg.StuckThreshold {
    // NEW: Step 1 — Error Injection
    if taskEscalation.ErrorInjectionRetries < 2 {
        verifyOutput := runVerifyCommand(ctx, r.Cfg)
        if verifyOutput != "" {
            appendSysPrompt = fmt.Sprintf(
                "[KNOWN ERRORS from verify_command]\n%s\n\nFix these errors first.",
                truncate(verifyOutput, 2000))
        }
        taskEscalation.ErrorInjectionRetries++
        consecutiveNoCommit = 0 // reset to give Claude a chance with new info
        continue // retry with error injection
    }
    // Step 1 exhausted, escalate to Step 2...
}
```

**Why in appendSysPrompt:** The `AppendSystemPrompt` field (session.Options, line 1081) is already wired. No new infrastructure needed. The injected text appears after the main prompt, giving it recency primacy.

**When verify_command not configured:** Step 1 is skipped (0 retries, immediate escalation to Step 2). This degrades gracefully -- `InjectFeedback` with the generic "try different approach" message is still applied (current behavior).

### Step 2: Haiku Rewrite ($0.05)

**Trigger:** Step 1 exhausted (2 retries with error injection failed), OR SPINNING detected, OR Step 0 returned "rewrite."

**Mechanics:**
1. Read original task from sprint-tasks.md.
2. Backup to `.ralph/task-originals/{task-hash}.md`.
3. Run Haiku session with rewrite prompt.
4. Replace task in sprint-tasks.md with rewritten version.
5. Reset counters: `consecutiveNoCommit = 0`, `executeAttempts = 0`, `reviewCycles = 0`.
6. Set `taskEscalation.WasRewritten = true`.
7. Re-enter execute loop.

**Rewrite prompt:**
```
Rewrite this task to fix the issues preventing completion.
Keep the SAME intent and acceptance criteria.
Fix: file paths, function names, API references, approach.

Original task:
[task text]

Known errors:
[verify_command output]

Project structure:
[git ls-files, truncated to 500 lines]

Recent learnings:
[LEARNINGS, last 10 entries]

Output ONLY the rewritten task text, no explanation.
```

**Code location:** New function `rewriteTask()` in `runner/escalation.go`. Called from the STUCK escalation path after Step 1 exhaustion.

**What happens to sprint-tasks.md:**
- Original task line: `- [ ] Task description here`
- After rewrite: `- [ ] [REWRITTEN] New task description here`
- The `[REWRITTEN]` prefix is for human traceability only; ScanTasks treats it as normal open task.
- Backup stored in `.ralph/task-originals/{task-hash}.md` for rollback (Phase 2).

**Counter reset rationale:** The rewritten task is essentially a NEW task. Old counters are irrelevant. But `taskEscalation.WasRewritten = true` ensures if this new task also stucks, it escalates to Step 3 (not back to Step 2).

**Model:** `rewrite_model` from config (default: `claude-haiku-4-5`).

### Step 3: Epic Regen ($0.30)

**Trigger:** Step 2's rewritten task ALSO fails (stuck or spinning again).

**Mechanics:**
1. Identify current epic ID from the task file path or task metadata.
2. Collect: completed tasks (marked `[x]`), failed task + error context, LEARNINGS, code state.
3. Run a Claude session (Sonnet-class) to regenerate remaining tasks for this epic.
4. Replace remaining open tasks in `sprint-tasks-{epicID}.md`.
5. Set `epicRegenCount[epicID]++`.
6. Re-enter execution with new task list.

**What about completed tasks 1-3 when task 4 fails?**
Completed tasks are PRESERVED. Only open (unchecked) tasks are regenerated. The regen session receives:
- Epic description (from epic-plan.md body)
- Completed tasks (text of `[x]` tasks as context of what's already done)
- Failed task + error context (why it failed)
- LEARNINGS
- Current code state (git ls-files + optional verify_command output)

This gives the regenerator full context to create tasks that build on existing work.

**Code location:** New function `regenEpic()` in `runner/escalation.go`. Called when `taskEscalation.WasRewritten == true` AND task still fails.

**Per-epic task files (F2.2-D1):** Currently runner.Run processes ALL open tasks in one sprint-tasks.md. For epic regen, the system needs per-epic task tracking. The interleaved runner already writes per-epic files (`epic-N-{id}.md`). Runner.Run is called per-epic from `runInterleaved` (plan.go:711). So epic regen replaces the content of `epic-N-{id}.md` and re-invokes runner.Run for that epic.

**ISSUE (F2.3-D1):** After epic regen, the `for waveIdx` loop in `runInterleaved` cannot easily restart mid-wave. However, since epic regen happens INSIDE runner.Run (which is called per-epic at plan.go:711), the wave loop doesn't need restructuring. Runner.Run re-reads sprint-tasks.md on each iteration (line 973), so new tasks from regen are picked up automatically.

**IMPORTANT CLARIFICATION:** Epic regen rewrites the sprint-tasks file that runner.Run is currently processing. Since runner.Run re-reads the file every iteration (line 973), the new tasks appear naturally. No wave loop restructuring needed for Step 3.

**Max 1 regen per epic:** `epicRegenCount` map in-memory. If task still fails after regen, escalate to Step 4.

**Model:** `regen_model` from config (default: `claude-sonnet-4-6`).

### Step 4: Tail Replan ($0.50-1.00)

**Trigger:** Epic regen (Step 3) failed for a task, AND there are remaining waves.

**When does this trigger?** After runner.Run returns for the failed epic (with error or after cascade skip), the wave loop in `runInterleaved` reaches `waveEnd`. At this point, check if any epic in this wave was cascade-skipped after full escalation. If yes AND `tailReplanDone == false`, trigger tail replan.

**Mechanics:**
1. Collect: completed epics, failed/skipped epics with reasons, LEARNINGS, code state.
2. Run a Claude session to regenerate the ENTIRE remaining epic-plan (waves after current).
3. Re-parse epic-plan, rebuild DAG, recompute waves.
4. Set `tailReplanDone = true`.
5. Continue wave loop with new wave list.

**Wave loop restructure (F2.3-D1):**
The `for waveIdx, waveEpics := range waves` loop (plan.go:612) iterates a slice. After tail replan, `waves` is rebuilt. Options:

**(a) Outer retry loop (RECOMMENDED):**
```go
for tailAttempt := 0; tailAttempt < 2; tailAttempt++ {
    for waveIdx, waveEpics := range waves {
        // ... execute wave ...
        // if cascade skip detected and tail replan needed:
        //   replan -> rebuild waves -> break inner loop
    }
    if !needsTailReplan { break }
    // Rebuild waves from new epic-plan
    waves, _ = plan.TopoSort(newDAG)
}
```

**(b) Dynamic index (simpler but riskier):**
Replace `range waves` with index-based loop. After replan, reset `waveIdx` and update `waves`. Risk: stale `epicNumber` map, stale `completedEpics`.

**RECOMMENDATION:** Option (a). Cleaner separation. The inner loop breaks on tail replan; outer loop rebuilds state and restarts.

**F2.3-D2 (epicNumber not recalculated):** MUST rebuild `epicNumber` map after tail replan. New epics from replan need sequential numbering.

**F2.3-D4 (stale cached files):** After tail replan, clear cached epic files for ALL regenerated epics. Use `os.Remove` for each new epic file path before generation.

### Step 5: Cascade Skip (Temporary)

**Trigger:** Tail replan (Step 4) already done AND task still fails. OR: the ladder is fully exhausted.

**Mechanics:**
1. Skip current task with `SkipTask()` (already exists, runner.go:1386).
2. BFS through DAG to find all transitively dependent tasks/epics.
3. Mark all as "skipped-cascade" in waveResults.
4. Log full diagnostic bundle: task description, verify_command output, LEARNINGS, escalation history.
5. Continue with remaining tasks in wave.

**R-2 compliance:** Step 5 is a TEMPORARY state. The diagnostic log enables human review. On next `ralph plan --replan` (manual) or on the next automatic tail replan (if Step 4 hasn't been used yet), cascade-skipped tasks can be regenerated.

**CONCERN:** Is Step 5 truly a "last resort"? With tailReplanDone=true per run, a second epic failure in the same run goes directly to Step 5 without another tail replan attempt. This might be too aggressive.

**MITIGATION:** Allow `tail_replan_max` (default=1) in config. Most runs won't need more than 1 tail replan. For complex projects, users can increase.

---

## 4. Configurable Models Analysis

```yaml
diagnostic_model: "claude-haiku-4-5"    # Step 0
rewrite_model: "claude-haiku-4-5"       # Step 2
regen_model: "claude-sonnet-4-6"        # Steps 3-4
```

**Analysis:**

| Step | Model | Cost/call | Justification |
|------|-------|-----------|---------------|
| 0 (diagnostic) | Haiku | $0.02 | Classification task: choose from 3 options. Haiku sufficient. |
| 2 (rewrite) | Haiku | $0.05 | Text rewriting with context. Haiku can fix references/names. |
| 3 (epic regen) | Sonnet | $0.30 | Generating multiple coordinated tasks requires planning ability. |
| 4 (tail replan) | Sonnet | $0.50-1.00 | Regenerating entire plan requires deep understanding. |

**FINDING:** Using Haiku for Step 2 (rewrite) is cost-optimal but risks quality. If the rewrite is poor, it wastes an entire execute cycle ($0.35+) before failing and escalating to Step 3. Total cost: $0.05 (bad rewrite) + $0.35 (wasted execute) = $0.40 wasted, vs $0.20 for a Sonnet rewrite that might succeed.

**RECOMMENDATION:** Default `rewrite_model: "claude-haiku-4-5"` is fine for Phase 1. Monitor rewrite success rate. If <50% of rewrites succeed, consider upgrading to Sonnet for Step 2 in Phase 2. The config already makes this a one-line change.

**Fallback if model unavailable:** If the configured model is unavailable (API error), the escalation should:
1. Log warning.
2. Skip the current step.
3. Escalate to next step.

For example, if Haiku is unavailable for Step 0 (diagnostic), skip to Step 2 (rewrite). If Haiku unavailable for Step 2, skip to Step 3 (epic regen with Sonnet). This ensures the ladder degrades gracefully.

---

## 5. Code Integration Plan

### 5.1 New files

| File | Purpose | Est. LOC |
|------|---------|----------|
| `runner/escalation.go` | Escalation ladder state machine: `runDiagnostic()`, `injectErrors()`, `rewriteTask()`, `regenEpic()` | ~250 |
| `runner/escalation_test.go` | Tests for all escalation functions | ~400 |
| `runner/verify.go` | `runVerifyCommand()`, `truncateOutput()` | ~60 |
| `runner/verify_test.go` | Tests for verify command execution | ~120 |
| `runner/prompts/diagnostic.md` | Haiku diagnostic prompt template | ~30 |
| `runner/prompts/rewrite.md` | Haiku task rewrite prompt template | ~40 |
| `runner/prompts/regen-epic.md` | Epic regeneration prompt template | ~50 |

### 5.2 Modified files

| File | Changes | Est. LOC delta |
|------|---------|---------------|
| `config/config.go` | Add `VerifyCommand`, `DiagnosticModel`, `RewriteModel`, `RegenModel`, `TailReplanMax` fields + validation | +40 |
| `config/defaults.yaml` | Add new defaults | +8 |
| `runner/runner.go` | Integrate escalation ladder into execute loop; modify stuck detection, execute exhaustion, review exhaustion blocks | +80, -20 (replace current behavior) |
| `cmd/ralph/plan.go` | Add tail replan support in `runInterleaved`; outer retry loop | +60 |
| `runner/prompts/execute.md` | Add BLOCKER Protocol section (F-4) | +15 |
| `runner/scan.go` | Parse `[BLOCKER: ...]` markers from task output | +20 |

### 5.3 Exact runner.go integration points

**Point A: Stuck detection (line 1276-1295)**
```
Current: headAfter == cycleStartSHA -> consecutiveNoCommit++ -> InjectFeedback
New:     headAfter == cycleStartSHA -> progressFiles() check -> if no progress:
           consecutiveNoCommit++ -> if >= stuck_threshold:
             escalation.HandleStuck(ctx, task, &taskEscalation) ->
               Step 1 (error injection) or Step 2 (rewrite) or Step 3 (epic regen)
```

**Point B: Execute attempts exhausted (line 1354-1407)**
```
Current: executeAttempts >= MaxIterations -> emergency gate or fatal
New:     executeAttempts >= MaxIterations -> check dirty files changed:
           if dirty files changed (EXHAUSTED): escalation.HandleExhausted()
             -> Step 0 (diagnostic) -> based on result: continue/rewrite/prerequisite
           if dirty files unchanged: already handled by stuck detection (Point A)
```

**Point C: Review cycles exhausted (line 1716-1776)**
```
Current: reviewCycles >= MaxReviewIterations -> emergency gate or skip
New:     reviewCycles >= MaxReviewIterations -> SPINNING detected:
           escalation.HandleSpinning(ctx, task, &taskEscalation) ->
             Step 2 (rewrite if not already done) or Step 3 (epic regen)
```

**Point D: Wave end in runInterleaved (plan.go:754)**
```
Current: waveEnd label -> save state -> extract code context
New:     waveEnd label -> check cascade-skipped epics ->
           if any AND !tailReplanDone: triggerTailReplan() ->
             rebuild waves, break inner loop
         -> save state -> extract code context
```

### 5.4 Interaction with existing systems

**Emergency gates (GatesEnabled):** The escalation ladder runs BEFORE emergency gate prompts. If the ladder resolves the problem, gates are never triggered. If the ladder reaches Step 5 (cascade skip), the behavior is equivalent to the current "skip" action from emergency gate. In interactive mode, the emergency gate still appears as an override at each escalation step.

**Similarity detection:** The existing similarity detector (runner.go:1320-1349) fires on repeated diffs. This is complementary to stuck detection (which fires on no diffs). Both can coexist: similarity = "Claude is doing the same thing over and over" (circular progress), stuck = "Claude is doing nothing."

**Budget checks:** Budget checks (runner.go:1181-1197, 1227-1243) fire AFTER execute sessions. Escalation steps (diagnostic, rewrite) are separate sessions with their own costs. Budget checks should also run after escalation sessions. Include escalation session costs in metrics.

**Metrics:** Each escalation step should record: step name, cost, duration, outcome (success/escalate). Add to `RunMetrics` and `TaskMetrics`.

---

## 6. Edge Cases and Mitigations

### 6.1 All tasks in epic hit Step 3 (regen) -> regen generates same tasks

**Risk:** Epic regen produces tasks identical to the originals. Step 3 fails, Step 4 (tail replan) fires.

**Mitigation:** Include explicit instruction in regen prompt: "The following tasks FAILED. Do NOT regenerate identical tasks. Change the approach, split differently, or add prerequisites." Also include verify_command errors as concrete evidence of what's wrong.

**Secondary mitigation:** After regen, compute hash of new tasks vs old tasks. If >80% similar, log warning and skip directly to Step 4 (tail replan) without wasting an execute cycle.

### 6.2 Haiku unavailable

**Mitigation:** Try configured model first. On API error (429, 503, timeout), retry once with 5s backoff. On second failure, skip the step and escalate. For Step 0: skip to Step 2. For Step 2: skip to Step 3.

**Config override:** If user sets `diagnostic_model: ""` or `rewrite_model: ""`, skip those steps entirely.

### 6.3 Cost cap per ladder per task / per epic / per run

**Current design:** No explicit cost cap per ladder traversal.

**RECOMMENDATION:** Add `escalation_budget_usd` config field (default: $2.00 per task). Sum of all escalation steps for one task must not exceed this. Typical worst case: $0.02 (diagnostic) + $0.05 (rewrite) + $0.35 (execute) + $0.30 (regen) + $0.50 (execute) = $1.22. The $2.00 cap provides headroom.

The existing `task_budget_max_usd` and `budget_max_usd` already provide global caps. The escalation budget is a tighter per-task constraint on escalation spending specifically.

### 6.4 Non-interactive mode: fully automatic

YES. The entire ladder is designed for non-interactive operation:
- Step 0: Haiku decides automatically.
- Step 1: Automatic error injection.
- Step 2: Automatic Haiku rewrite.
- Step 3: Automatic epic regen.
- Step 4: Automatic tail replan.
- Step 5: Automatic cascade skip + logging.

In interactive mode, emergency gates appear at each decision point (existing infrastructure).

### 6.5 verify_command not configured

When `verify_command` is empty (default):
- Step 1 (error injection): No errors to inject. Step is effectively a no-op. After 2 retries (with generic "try different approach" feedback), escalates to Step 2.
- Step 2 (rewrite): Haiku has less context (no concrete errors) but still has LEARNINGS and file tree.
- All other steps: Function normally without verify_command data.

**FINDING:** Without verify_command, the ladder is SIGNIFICANTLY less effective. Error injection is empty, rewrite is blind, diagnostic is guessing. The design correctly makes verify_command a foundation (F-2) -- it MUST be implemented first or in parallel.

### 6.6 BLOCKER marker in the ladder

**Current design says F-4 (BLOCKER marker) is foundation.** Where does it fit in the ladder?

When Claude writes `[BLOCKER: reason]` in output, it's a signal that the task is fundamentally impossible. This should:
1. Parse BLOCKER reason from session output (after execute session, before retry decision).
2. Skip Steps 1-2 entirely (error injection and rewrite won't help if Claude says "impossible").
3. Jump directly to Step 3 (epic regen with BLOCKER reason as context).

**Code location:** After `session.Execute()` returns at runner.go:1141, parse raw output for BLOCKER pattern. If found, set `taskEscalation.BlockerReason` and skip to Step 3.

### 6.7 Crash during escalation

If ralph crashes during Step 2 (rewrite):
- The backup in `.ralph/task-originals/{hash}.md` preserves the original.
- On restart, `ReconcileOnStartup` detects uncommitted work.
- The rewritten task is in sprint-tasks.md but may be partially processed.
- `PreFlightCheck` (runner.go:994) detects existing commit for old task hash, so the rewritten task runs fresh.

If ralph crashes during Step 3 (epic regen):
- Per-epic state is saved before regen starts.
- On restart, the epic file may be partially rewritten.
- Cache hash comparison will detect the change and re-trigger generation if needed.

**RECOMMENDATION:** Save state before each escalation step. Add `EscalationStep` field to EpicState for crash recovery.

---

## 7. P-Issue Coverage Map

| P-Issue | Ladder Step | How covered | Status |
|---------|-------------|-------------|--------|
| P-01 | Step 5 | Cascade skip (BFS through DAG) | COVERED |
| P-02 | Between Steps | BLOCKER marker in execute.md, jump to Step 3 | COVERED |
| P-03 | Foundation | GenWave retry + backoff (separate from ladder) | COVERED |
| P-04 | Steps 0-1 | Haiku diagnostic + verify_command errors replace ClassifyFailure | COVERED (simplified) |
| P-05 | N/A | Already closed (CurrentEpic fix) | CLOSED |
| P-06 | Step 4 | Tail replan = regenerate remaining waves | COVERED |
| P-07 | Growth | InjectSharedFileDeps deferred (sequential execution) | DEFERRED |
| P-08 | Step 1 | verify_command after commit, errors injected into prompt | COVERED |
| P-09 | Phase 2 | DynamicChunkSize sufficient for now | DEFERRED |
| P-10 | Implicit | Epic regen (Step 3) regenerates tasks, cache invalidated | PARTIALLY COVERED |
| P-11 | Foundation | Skip resume when stuck (C-2 confirmed) | COVERED |
| P-12 | Implicit | 3 triggers (STUCK/SPINNING/EXHAUSTED) replace 4-level classification | REPLACED |
| P-13 | Implicit | Escalation ladder replaces fallback prompt strategy | REPLACED |
| P-14 | Step 5 | Cascade skip replaces blocker persistence for interleaved | REPLACED for interleaved; standalone deferred |
| P-15 | Phase 3 | Tiered review deferred | DEFERRED |
| P-16 | Phase 3 | Review no-output monitoring | DEFERRED |
| P-17 | Growth | NDI checkpoints deferred | DEFERRED |
| P-18 | Implicit | Ladder enforces: stuck -> rewrite -> regen -> replan -> skip. Invariant: no permanent skip. | PARTIALLY COVERED |
| P-19 | Step 0 | Haiku diagnostic IS the micro-diagnostic | COVERED (promoted from P3 to core) |
| P-20 | Growth | Task output contract deferred | DEFERRED |
| P-21 | Step 1 | verify_command between waves catches runtime incompatibilities | PARTIALLY COVERED |
| P-22 | Steps 0,2,3 | LEARNINGS fed to diagnostic, rewrite, and regen prompts | COVERED |
| P-23 | N/A | Already closed | CLOSED |
| P-24 | N/A | Already closed | CLOSED |

**Summary:**
- **Directly covered:** P-01, P-02, P-03, P-04, P-06, P-08, P-11, P-19, P-22 (9 issues)
- **Replaced by better design:** P-12, P-13, P-14 (3 issues)
- **Partially covered:** P-10, P-18, P-21 (3 issues)
- **Deferred:** P-07, P-09, P-15, P-16, P-17, P-20 (6 issues)
- **Already closed:** P-05, P-23, P-24 (3 issues)

**NOT covered by any step:** None. All 24 issues are accounted for.

---

## 8. Implementation Estimate

### Phase 1: Foundation + Steps 1-2 (7-10 days, ~500 LOC production)

| Component | LOC | Days | Dependencies |
|-----------|-----|------|-------------|
| F-1: Cascade skip (BFS) in runInterleaved | 60 | 1 | None |
| F-2: verify_command config + execution | 80 | 1.5 | None |
| F-3: GenWave retry + backoff | 50 | 1 | None |
| F-4: BLOCKER marker (execute.md + parser) | 40 | 0.5 | None |
| F-5 + C-1: progressFiles() + stuck detection refactor | 50 | 1 | None |
| C-2: Skip resume on stuck | 10 | 0.25 | F-5 |
| C-4: Crash detection (MinProgressTurns) | 20 | 0.5 | None |
| Step 1: Error injection integration | 40 | 1 | F-2 |
| Step 2: Haiku rewrite + task backup | 100 | 2 | Step 1 |
| Tests for all above | ~400 | (included) | |
| **Total Phase 1** | **~450+400** | **7-10** | |

### Phase 2: Steps 0, 3-5 (7-10 days, ~400 LOC production)

| Component | LOC | Days | Dependencies |
|-----------|-----|------|-------------|
| Step 0: Haiku diagnostic | 80 | 1.5 | Phase 1 |
| Step 3: Epic regen | 120 | 3 | Phase 1 |
| Step 4: Tail replan + wave loop refactor | 100 | 3 | Step 3 |
| Step 5: Cascade skip integration | 40 | 1 | Step 4, F-1 |
| Escalation config + validation | 30 | 0.5 | None |
| Tests for all above | ~350 | (included) | |
| **Total Phase 2** | **~370+350** | **7-10** | |

### Phase 3: Polish + Tiered Review (5-7 days, ~200 LOC production)

| Component | LOC | Days |
|-----------|-----|------|
| Rollback mechanism (verify_command delta comparison) | 60 | 2 |
| Tiered review (C-5) | 80 | 2 |
| Escalation metrics + dashboard logging | 40 | 1 |
| Reference patching (proactive, between waves) | 60 | 2 |
| Tests | ~200 | (included) |
| **Total Phase 3** | **~240+200** | **5-7** |

### Grand Total

| Metric | Estimate |
|--------|----------|
| Production LOC | ~1060 |
| Test LOC | ~950 |
| Total days | 19-27 |
| New files | 7 (production) + 3 (tests) + 3 (prompts) |
| Modified files | 6 |

---

## 9. Final Verdict: APPROVED WITH CHANGES

### Verdict: The unified escalation ladder design is architecturally sound and should proceed with the following mandatory changes.

### Mandatory changes (MUST fix before implementation):

**M-1: Define "continue" semantics from Step 0.**
When Haiku diagnostic returns "continue", specify: reset executeAttempts, allow 1 additional review cycle, set `diagnosticContinueCount++`, max 1 continue per task. Without this, "continue" is undefined behavior.

**M-2: Define post-rewrite escalation path.**
After Step 2 (rewrite), if task stucks again: go directly to Step 3 (skip Step 1). Document this explicitly. The `wasRewritten` boolean controls this bypass.

**M-3: Handle BLOCKER marker as ladder shortcut.**
BLOCKER detection (F-4) should jump to Step 3 (epic regen), not follow the normal ladder. The BLOCKER reason becomes input to the regen prompt. Document this as a "fast path."

**M-4: Add verify_command output truncation.**
Step 1 injects verify_command output into prompts. Without truncation, a 50KB test output bloats sprint-tasks.md. Cap at 2000 chars with `[TRUNCATED]` suffix. Addresses F3.1-D1.

**M-5: Wave loop restructure for Step 4.**
Adopt the outer retry loop pattern for tail replan in `runInterleaved`. Rebuild `epicNumber`, clear cached files, and rebuild `completedEpics` after replan. This is the most complex change and should be implemented carefully.

### Recommended improvements (SHOULD do):

**S-1: Escalation cost budget per task.**
Add `escalation_budget_usd` config (default: $2.00). Prevents runaway spending on a single broken task.

**S-2: Model fallback on API errors.**
If configured model is unavailable, skip the current step and escalate. Don't block the ladder on transient API issues.

**S-3: Task similarity check after epic regen.**
After Step 3, compare new tasks with failed tasks. If >80% similar, skip directly to Step 4. Prevents wasting an execute cycle on identical regenerated tasks.

**S-4: Save escalation state for crash recovery.**
Add `EscalationStep` and `TaskEscalation` to persisted state. On crash recovery, resume from the last escalation step, not from scratch.

### Design strengths:

1. **R-1 through R-6 fully respected.** Multi-iteration model preserved (progressFiles, not commit-based). No permanent skip (R-2). Fully automatic (R-3). Task rewrite is primary mechanism (R-4). LEARNINGS as rewriter context (R-5). verify_command as primary signal (R-6).

2. **Cost-effective graduated escalation.** Most problems resolve at $0 (error injection) or $0.05 (Haiku rewrite). Only systemic failures reach $0.30+ territory.

3. **Three entry points into one chain** is architecturally elegant. Reduces code duplication vs three separate systems. Each trigger maps to the right starting point based on the nature of the problem.

4. **Configurable models** enable cost/quality tradeoff per project. A hobby project can use Haiku everywhere; a production project can use Sonnet for rewrites.

5. **Builds on existing infrastructure.** progressFiles() builds on DirtyFiles. Error injection uses appendSysPrompt. Cascade skip extends existing emergency gate skip. Tail replan extends existing `ralph replan` infrastructure.

### Design risks:

1. **Step 4 (tail replan) wave loop restructure** is the highest-risk change. F2.3-D1 from adversarial review identified this as CRITICAL. The outer retry loop pattern mitigates but adds complexity.

2. **Haiku reliability** for Steps 0 and 2. If Haiku produces poor diagnostics or rewrites, the ladder wastes execute cycles before escalating. Monitor carefully in Phase 1.

3. **State complexity.** Per-task, per-epic, and per-run counters across 5 steps create a large state space. Thorough testing of all state transitions is essential.

4. **sprint-tasks.md mutation.** Step 2 rewrites tasks in-place. If the rewrite is malformed, ScanTasks may fail. Always validate rewritten task format before writing.
