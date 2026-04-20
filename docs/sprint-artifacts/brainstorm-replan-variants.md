# Brainstorm: Replanning Variants for bmad-ralph

Date: 2026-03-17

## Context

bmad-ralph orchestrates Claude Code sessions across a hierarchical execution model:

```
Epic Plan --> Wave 1: [epic-A, epic-B] --> Wave 2: [epic-C (depends on A)] --> Wave 3: [epic-D]
  Each epic --> sprint-tasks-{id}.md --> each task = 1-6 execute iterations (execute/review cycles)
```

Current failure handling is minimal:
- **Stuck detection** (`runner.go:1284`): consecutive no-commits >= threshold --> feedback injection ("try a different approach"), but loop continues
- **Similarity detection** (`similarity.go`): Jaccard similarity on diff packages --> warn/hard threshold, feedback or emergency gate
- **Budget gates** (`checkBudget`, `checkTaskBudget`): cost-based skip/quit/retry
- **Emergency gates** at execute/review exhaustion: human skip/quit/retry
- **`ralph replan`** (`cmd/ralph/replan.go`): regenerates sprint-tasks.md preserving [x] tasks, but fully manual invocation

No automatic replanning exists at any level. When a task is stuck, it burns budget until MaxIterations or budget cap.

---

## Strategy 1: Task Autopsy + Micro-Rewrite

**Name**: Task Autopsy

**When it triggers**: Task stuck for N consecutive no-commit iterations (currently only feedback is injected at `StuckThreshold`). Second trigger: execute exhaustion (MaxIterations reached for a single review cycle).

**What gets replanned**: Just the single stuck task -- its description, acceptance criteria, and approach hints.

**How**: LLM-based. Launch a dedicated Claude session in "analyst" mode with:
- The original task description
- The LEARNINGS.md accumulated during the stuck attempts
- The last 2-3 session transcripts (or their summaries via resume-extraction)
- The current diff state (uncommitted dirty files)
- The epic context (what was this task supposed to achieve?)

The analyst session produces a **rewritten task description** that:
1. Identifies what specific blocker caused the stuckness (test won't pass? API doesn't exist? task too vague?)
2. Rewrites the task with more precise instructions addressing the blocker
3. Optionally splits the task into 2-3 micro-tasks if it was too large

**What context the replanner receives**:
- Original task text from sprint-tasks.md
- Feedback lines injected under the task
- LEARNINGS.md content
- `git diff` (uncommitted changes)
- `git log --oneline -5` (recent commits for context)
- Epic description from epic_plan.md

**What happens to blocked work**: The original task line is replaced in sprint-tasks.md with the rewritten version (or expanded into sub-tasks). No work is dropped -- the rewritten task covers the same AC but with better guidance.

**Concrete example**: Task says "Implement DAG validation with cycle detection." Executor keeps failing because it doesn't know the DAG struct definition changed in a previous task. Autopsy session reads LEARNINGS + recent commits, discovers the API mismatch, rewrites: "Implement DAG validation using the `plan.DAG{Nodes, DependsOn}` struct from `plan/dag.go`. Use Kahn's algorithm. Must handle empty graph, self-loop, and diamond dependency. Return `ErrCycleDetected` sentinel."

---

## Strategy 2: Wave Checkpoint Revalidation

**Name**: Wave Checkpoint

**When it triggers**: Automatically after every completed wave in `runEpics` (between wave boundaries in `cmd/ralph/run.go:231`). No failure needed -- this is proactive.

**What gets replanned**: All remaining (unstarted) waves. Completed waves are untouched.

**How**: LLM-based. Launch a Claude session with the "replan-remaining" prompt:
- The original epic_plan.md
- A summary of what was actually built in completed waves (diff summary, sprint-tasks [x] items)
- LEARNINGS.md accumulated so far
- The distilled knowledge from `.ralph/knowledge/`
- Any structural metrics (from `plan.ComputeStructuralMetrics`)

The session re-evaluates remaining epics against reality: are dependencies still valid? Did the architecture evolve differently? Are any future epics now unnecessary or need different scope?

Output: Updated epic_plan.md (remaining epics only) + regenerated sprint-tasks-{id}.md for affected epics.

**What context the replanner receives**:
- Full epic_plan.md
- Completed epic summaries (from `plan.EpicState.Completed` + actual task lists)
- LEARNINGS.md
- Distilled knowledge categories
- `git log --oneline` since first wave started

**What happens to blocked work**: Future epics may be: reordered (dependency changes), merged (two small epics become one), split (one complex epic decomposes), or dropped (no longer needed given what was built). None of these are "lost" -- they are re-evaluated.

**Concrete example**: Epic plan has Wave 1: [auth, db-schema], Wave 2: [api-endpoints (depends on both)], Wave 3: [frontend]. After Wave 1 completes, the revalidation discovers that the auth implementation used JWT tokens instead of the planned session-based auth. Wave 2's api-endpoints epic assumed session cookies, so the revalidator regenerates its tasks to use JWT headers instead. Wave 3 is unchanged.

---

## Strategy 3: Escalating Replan Hierarchy

**Name**: Escalation Ladder

**When it triggers**: Cascading failure detection across levels:
- Level 0: Individual no-commit (current stuck feedback) -- no replan, just retry with hint
- Level 1: Task stuck >= `StuckThreshold * 2` attempts --> Task Autopsy (Strategy 1)
- Level 2: 2+ tasks in same epic fail/skip in sequence --> Epic Replan
- Level 3: >50% of wave tasks fail/skip --> Wave Replan
- Level 4: Cost exceeds 3x estimate for current wave --> Plan Replan

**What gets replanned**: Depends on the level reached.

**How**: Algorithmic trigger detection + LLM replanning at the appropriate scope. Each level includes all context from lower levels.

The escalation is tracked via new fields on `MetricsCollector`:
- `consecutiveTaskFailures` (per-epic)
- `waveFailureRate` (per-wave)
- `waveCostRatio` (actual/estimated)

When a threshold is crossed, the runner pauses execution and invokes the replanner at the corresponding level before continuing.

**What context the replanner receives**: Cumulative -- each level adds:
- L1: task text + LEARNINGS + dirty diff
- L2: all tasks in epic + their outcomes (pass/fail/skip) + patterns
- L3: all epics in wave + inter-epic dependencies + actual build artifacts
- L4: full epic plan + all run metrics + cost analysis

**What happens to blocked work**:
- L1: Task rewritten
- L2: Remaining tasks in epic regenerated (completed tasks preserved)
- L3: Remaining epics in wave reordered/rewritten
- L4: Entire plan regenerated (completed epics preserved)

**Concrete example**: Epic has 8 tasks. Task 3 and 4 both get stuck (L1 rewrite attempted, still stuck). L2 triggers: the epic replanner discovers tasks 3+4 assumed a monolithic service but tasks 1+2 actually built microservices. Epic gets replanned with tasks that match the microservice architecture.

---

## Strategy 4: LEARNINGS-Triggered Revalidation

**Name**: Knowledge Drift Detector

**When it triggers**: After every distillation cycle (`runner.go:917`, AutoDistill). The distill process already summarizes LEARNINGS.md -- after distillation, a lightweight "drift check" compares distilled knowledge against remaining task assumptions.

Also triggers when LEARNINGS.md crosses a categorical threshold: N new entries in a single category (e.g., 5+ entries tagged `architecture:`) suggest the project's reality has significantly diverged from the plan.

**What gets replanned**: Tasks in the current epic that reference outdated assumptions identified by the drift check.

**How**: Hybrid. Algorithmic pre-filter (regex category counts on LEARNINGS.md) + LLM validation.

The drift checker:
1. Parses distilled knowledge categories from `.ralph/knowledge/`
2. Compares against task descriptions in sprint-tasks-{currentEpic}.md
3. Flags tasks that reference patterns contradicted by recent learnings
4. For each flagged task, generates a "knowledge-aware" rewrite

**What context the replanner receives**:
- Distilled knowledge (all categories from `.ralph/knowledge/`)
- Current LEARNINGS.md (raw entries from recent sessions)
- The specific tasks flagged as potentially outdated
- Git log showing what was actually built

**What happens to blocked work**: Flagged tasks get their descriptions enriched with learnings-derived constraints. Not a full rewrite -- more like "here's what you now know that the original task didn't account for." The task text gains an `[enriched]` marker and appended notes.

**Concrete example**: LEARNINGS.md accumulates 6 entries under `testing:` that all say variants of "table-driven tests with t.Parallel() cause race conditions on shared fixtures." The drift detector notices remaining tasks say "write table-driven parallel tests for X." It rewrites those tasks to specify "sequential table-driven tests with t.TempDir() isolation."

---

## Strategy 5: Cost-Anomaly Triggered Replan

**Name**: Budget Autopilot

**When it triggers**: When the cost-per-task moving average exceeds 2x the historical average for completed tasks. Tracked via `MetricsCollector.CurrentTaskCost()` compared against average of `TaskMetrics.CostUSD` for completed tasks.

Also triggers when total run cost exceeds the estimated cost (based on task count * average cost) with >50% of tasks remaining.

**What gets replanned**: The approach, not the tasks. This strategy assumes the tasks are correct but the execution strategy is wrong (wrong model, insufficient context, prompts not specific enough).

**How**: Mostly algorithmic with LLM-assisted prompt tuning.

Actions (in order):
1. **Model downshift**: Switch remaining tasks to a cheaper model (if accuracy permits)
2. **Context pruning**: Trim LEARNINGS.md and knowledge injection to reduce token usage
3. **Task batching**: Combine multiple small remaining tasks into fewer sessions (amortize session overhead)
4. **Prompt tightening**: Run a meta-prompt that produces a more concise version of execute.md instructions
5. **Task simplification**: Flag tasks that could be simplified (LLM-assisted: "which of these ACs could be deferred?")

**What context the replanner receives**:
- Full cost breakdown per task (from RunMetrics.Tasks)
- Session token usage patterns (input vs output, cache hit rates)
- Average turns per task
- Context fill percentages

**What happens to blocked work**: Nothing is dropped. The execution environment is optimized. Some tasks may get simplified ACs (deferred to a future sprint), but the core functionality is preserved.

**Concrete example**: After 10 tasks, average cost is $0.15/task. Tasks 11-12 suddenly cost $0.80 each. Budget Autopilot detects the anomaly, discovers that LEARNINGS.md has grown to 500 lines and is being injected into every prompt (massive token overhead). It triggers an emergency distill, prunes context, and the next tasks drop back to $0.20/task.

---

## Strategy 6: Prerequisite Discovery + Insertion

**Name**: Missing Rung Detector

**When it triggers**: When a task fails with patterns suggesting missing prerequisites:
- Import/require of a module that doesn't exist
- Call to a function/type not yet implemented
- Test referencing fixtures or test helpers that don't exist
- Config field referenced but never defined

Detection is LLM-assisted: the resume-extraction session (`ResumeExtraction` in `runner.go:552`) already analyzes what went wrong. Extend it to classify failures into categories, including "missing prerequisite."

**What gets replanned**: A new task is **inserted before** the stuck task, not replacing it.

**How**: LLM-based insertion. The extraction session identifies what's missing, then a micro-planner generates a small task that creates the prerequisite.

The new task is inserted into sprint-tasks.md immediately before the stuck task, with a `[prerequisite]` marker. The stuck task is NOT skipped -- after the prerequisite is built, the original task retries.

**What context the replanner receives**:
- The stuck task description
- The resume-extraction output (what was attempted, what failed)
- The git diff (what was partially built)
- The project file tree (to verify the missing piece truly doesn't exist)

**What happens to blocked work**: The stuck task remains in the queue. A new prerequisite task is inserted before it. Execution continues from the new task, and when it completes, the original task naturally becomes the next open task.

**Concrete example**: Task says "Add rate limiting middleware to API routes." Executor tries to import `middleware.RateLimiter` which doesn't exist. Resume-extraction identifies: "attempted to use RateLimiter from middleware package, but package doesn't exist." Micro-planner inserts: "Create `middleware/ratelimit.go` with `RateLimiter` struct implementing `http.Handler` with token bucket algorithm. Tests in `middleware/ratelimit_test.go`."

---

## Strategy 7: Verify-Execute-Verify Sandwich

**Name**: Reality Sandwich

**When it triggers**: Before every task execution (proactive, not reactive). Optionally: only for tasks tagged `[GATE]` or tasks that depend on outputs from a previous task.

**What gets replanned**: The task's implicit assumptions are validated before execution starts. If validation fails, the task is rewritten before the first execute attempt.

**How**: Algorithmic verification + conditional LLM rewrite.

Before each task:
1. Parse task description for referenced files, functions, types, config fields
2. Run `verify_command` (configurable): check if referenced artifacts exist
3. If any references are broken, launch a "fixer" session that either:
   a. Rewrites the task to match current reality
   b. Flags the task as blocked (dependency not met)

This is the PreFlightCheck (`runner.go:994`) concept extended from commit-detection to full semantic validation.

**What context the replanner receives**:
- Task description
- Verification results (which references exist, which don't)
- Project file tree
- Recent git log

**What happens to blocked work**: If verification passes, execute proceeds normally (zero overhead for happy path). If verification fails:
- Minor discrepancy (renamed file/function): task rewritten automatically
- Major discrepancy (entire subsystem missing): task marked as blocked, execution moves to next task, blocked task goes to a "deferred" queue

**Concrete example**: Task says "Add pagination to `ListUsers` in `api/users.go`." PreFlight verification checks: does `api/users.go` exist? Does it contain `ListUsers`? Discovery: file is `handlers/user_handler.go` and function is `GetAllUsers`. Task gets rewritten with correct paths and names before execution even starts.

---

## Strategy 8: Parallel Speculative Replan

**Name**: Speculative Fork

**When it triggers**: When a task enters its Nth retry (configurable, e.g., 3rd attempt). Instead of just retrying the same approach, fork execution into two parallel tracks.

**What gets replanned**: The task gets TWO alternative formulations, executed speculatively in parallel.

**How**: LLM-based generation of alternative approaches + parallel execution.

On trigger:
1. Pause the main execution
2. Launch a "divergent planner" session that produces 2 alternative approaches:
   - Approach A: simplify (reduce scope, defer some ACs)
   - Approach B: decompose (split into smaller steps)
3. Execute both approaches in parallel (using git worktrees or branches)
4. Accept whichever succeeds first (commits + passes review)
5. Discard the other branch

**What context the replanner receives**:
- Original task + all retry LEARNINGS
- Dirty diff from failed attempts
- Project state

**What happens to blocked work**: The task is replaced by whichever speculative approach succeeds. If both fail, escalate to Strategy 3 (Escalation Ladder) Level 2.

**Concrete example**: Task: "Implement concurrent-safe cache with TTL eviction." Attempt 1-2: race conditions in tests. Speculative fork:
- Approach A: "Implement cache using sync.Map (simpler, no TTL)" + follow-up task for TTL
- Approach B: "Implement cache with mutex + ticker goroutine for eviction"
Both run in parallel. Approach B passes tests first. Approach A discarded.

**Note**: Requires git worktree support (currently in Growth backlog) or sequential execution with branch switching.

---

## Strategy 9: Cross-Epic Dependency Repair

**Name**: Dependency Doctor

**When it triggers**: At wave boundaries (proactive), OR when an epic fails to start because its dependency epic produced unexpected outputs.

Specifically: when `runEpics` copies `sprint-tasks-{epicID}.md` to `sprint-tasks.md` and the first task immediately fails (0 commits in first 3 attempts), this suggests the dependency chain is broken.

**What gets replanned**: The inter-epic interface -- not the epics themselves, but the contract between them.

**How**: LLM-based analysis of actual vs expected outputs.

1. For each dependency edge (epic-A -> epic-B), extract:
   - What epic-A was supposed to produce (from its description in epic_plan.md)
   - What epic-A actually produced (from completed tasks + git diff against wave start)
2. Compare actual outputs against epic-B's assumptions
3. If mismatch detected:
   - Generate "adapter" tasks that bridge the gap
   - Insert them at the start of epic-B's task list
   - OR rewrite epic-B's initial tasks to use what epic-A actually built

**What context the replanner receives**:
- epic_plan.md dependency graph
- Completed epic task lists and their outcomes
- Git diff for each completed epic (files changed, APIs added)
- Target epic's task list (assumptions about dependencies)

**What happens to blocked work**: Epic-B's task list gets prefixed with 1-3 "bridge" tasks that adapt what epic-A built to what epic-B expects. Or epic-B's existing tasks are rewritten to use epic-A's actual API.

**Concrete example**: epic_plan.md says epic-auth should produce `auth.Middleware` function. epic-api depends on epic-auth and has tasks referencing `auth.Middleware`. But epic-auth actually implemented `auth.NewHandler` (different API). Dependency Doctor generates: "Create `auth.Middleware` as a wrapper around `auth.NewHandler` returning `http.HandlerFunc`" -- inserted as task 0 of epic-api.

---

## Strategy 10: Continuous Background Revalidation

**Name**: Shadow Validator

**When it triggers**: Runs asynchronously in a background goroutine while the main execute-review loop processes tasks. Does NOT block execution.

**What gets replanned**: Nothing immediately. Produces an advisory "replan recommendation" file that is consumed by the next task's PreFlight check or the next wave boundary.

**How**: Lightweight algorithmic checks running in parallel with execution.

Background thread periodically (every 5 minutes or every N completed tasks):
1. Re-reads sprint-tasks.md and counts: completed, remaining, skipped
2. Computes velocity (tasks/hour) and estimates remaining time
3. Checks LEARNINGS.md for contradictions against remaining tasks (regex-based)
4. Checks cost trajectory vs budget
5. Writes findings to `.ralph/replan-advisory.json`:
   ```json
   {
     "urgency": "low|medium|high|critical",
     "reason": "cost_overrun|velocity_drop|knowledge_drift|dependency_mismatch",
     "affected_tasks": ["task-5", "task-8"],
     "recommendation": "replan_task|replan_epic|pause_for_review"
   }
   ```

The main loop checks this file at natural decision points (between tasks, at wave boundaries). If urgency is high/critical, it pauses and runs one of the other replan strategies.

**What context the replanner receives**: N/A -- it generates context for other strategies.

**What happens to blocked work**: Nothing directly. This is a monitoring system that triggers other strategies.

**Concrete example**: Tasks 1-5 complete in 30 minutes. Tasks 6-8 take 45 minutes each (velocity dropped 9x). Shadow Validator notices the velocity cliff and writes `urgency: critical, reason: velocity_drop`. Before task 9 starts, the main loop reads the advisory, pauses, and triggers Strategy 5 (Budget Autopilot) to diagnose why execution slowed.

---

## Strategy 11: Epic Summary Diffing (Post-Wave)

**Name**: Reality Reconciliation

**When it triggers**: After each wave completes in `runEpics`, before advancing to the next wave. Similar to Strategy 2 (Wave Checkpoint) but focused specifically on API/interface contracts.

**What gets replanned**: The task descriptions of the next wave's epics, specifically updating references to APIs, types, file paths, and interfaces that were built differently than planned.

**How**: Hybrid. Automated code analysis + LLM rewriting.

1. After wave N completes, run `git diff` between wave start and end
2. Extract all new exports: functions, types, constants (language-specific, e.g., Go uses `go doc`)
3. Compare extracted exports against references in wave N+1's task descriptions
4. For each mismatch, generate a targeted rewrite of the affected task line

This is cheaper than full replan because it only touches the surface layer (names, paths) not the architectural intent.

**What context the replanner receives**:
- `git diff` output for the completed wave
- Extracted API surface (new exports, changed signatures)
- Next wave's task descriptions
- Dependency edges between waves

**What happens to blocked work**: Task descriptions in next wave are patched with correct names/paths. The task intent is unchanged; only the concrete references are updated.

**Concrete example**: Wave 1 task said "implement `ParseConfig` in `config/config.go`" but the developer named it `LoadConfig`. Wave 2's task says "call ParseConfig from main.go" -- Reality Reconciliation patches it to "call LoadConfig from main.go" before Wave 2 starts.

---

## Strategy 12: Human-Suggested Micro-Replan

**Name**: Gate Replan

**When it triggers**: At any human gate point (`GatePromptFn` in `runner.go`), with a new action option: "replan" (alongside existing approve/skip/quit/retry).

**What gets replanned**: The current task (if triggered during task gate) or the current epic's remaining tasks (if triggered at emergency gate).

**How**: Human provides a natural-language hint, LLM generates the replan.

Gate prompt is enhanced:
```
Task "X" completed. Options:
  [a] Approve and continue
  [s] Skip task
  [q] Quit
  [r] Retry (revert and re-execute)
  [p] Replan: provide guidance for replanning
```

If human selects [p], they enter a free-text instruction (e.g., "split this into two tasks, one for backend and one for frontend"). The instruction is passed to a replan session that regenerates the affected tasks.

**What context the replanner receives**:
- Human's replan instruction
- Current task + surrounding tasks
- LEARNINGS.md
- Recent git log

**What happens to blocked work**: Current task is rewritten per human guidance. If the human said "skip and add a different task," the current task is marked done and a new task is inserted.

**Concrete example**: Human reviews a completed task at a [GATE] checkpoint. Notices the implementation is correct but misses error handling edge cases. Instead of failing the review manually, selects [p] and types: "add 3 error-handling test cases for nil input, empty string, and context cancellation." A new task is inserted after the current one.

---

## Comparison Matrix

| # | Strategy | Trigger | Scope | Automatic? | Cost | Latency |
|---|----------|---------|-------|------------|------|---------|
| 1 | Task Autopsy | Stuck threshold * 2 | Single task | Yes | 1 session | ~30s |
| 2 | Wave Checkpoint | Wave boundary | Remaining waves | Yes | 1 session | ~60s |
| 3 | Escalation Ladder | Cascading failures | Varies (task->plan) | Yes | 1-3 sessions | 30s-5min |
| 4 | Knowledge Drift | Post-distill | Flagged tasks | Yes | 0.5 sessions | ~15s |
| 5 | Budget Autopilot | Cost anomaly | Execution config | Yes | 0-1 sessions | ~10s |
| 6 | Missing Rung | Prerequisite failure | Insert new task | Yes | 1 session | ~30s |
| 7 | Reality Sandwich | Pre-task (proactive) | Single task | Yes | 0 (verify) or 1 | 5-30s |
| 8 | Speculative Fork | Nth retry | Single task (x2) | Yes | 2 parallel sessions | ~90s |
| 9 | Dependency Doctor | Wave boundary / early fail | Inter-epic contracts | Yes | 1 session | ~45s |
| 10 | Shadow Validator | Continuous background | Advisory only | Yes | 0 (algorithmic) | 0 (async) |
| 11 | Reality Reconciliation | Post-wave | Next wave task names | Yes | 0.5 sessions | ~20s |
| 12 | Gate Replan | Human gate | Current task/epic | Semi-auto | 1 session | Human-paced |

## Recommended Implementation Order

**Phase 1 (Quick wins, low risk)**:
1. **Strategy 7 (Reality Sandwich)** -- extends existing PreFlightCheck, no new architecture
2. **Strategy 1 (Task Autopsy)** -- extends existing stuck detection, natural next step
3. **Strategy 6 (Missing Rung)** -- extends existing ResumeExtraction classification

**Phase 2 (Wave-level intelligence)**:
4. **Strategy 11 (Reality Reconciliation)** -- post-wave name patching, low risk
5. **Strategy 2 (Wave Checkpoint)** -- post-wave full revalidation
6. **Strategy 9 (Dependency Doctor)** -- inter-epic contract repair

**Phase 3 (Sophisticated systems)**:
7. **Strategy 3 (Escalation Ladder)** -- requires all of Phase 1+2 as building blocks
8. **Strategy 4 (Knowledge Drift)** -- requires mature distillation system
9. **Strategy 10 (Shadow Validator)** -- background goroutine architecture

**Phase 4 (Advanced/experimental)**:
10. **Strategy 5 (Budget Autopilot)** -- cost optimization, needs more metrics history
11. **Strategy 8 (Speculative Fork)** -- requires git worktree support
12. **Strategy 12 (Gate Replan)** -- extends gate UI, human-in-loop

## Key Design Decisions for Implementation

1. **Replan session isolation**: All replan sessions must use `planSystemPrompt` (strict output-only mode) to prevent the replanner from accidentally executing code.

2. **State preservation**: Every replan strategy must preserve completed `[x]` tasks. The `extractCompletedTasks` pattern from `cmd/ralph/replan.go` is the template.

3. **Replan budget**: Replan sessions consume budget. Need a `replan_budget_max_usd` config field separate from `budget_max_usd` to prevent replan from eating the execution budget.

4. **Replan metrics**: Every replan invocation should be recorded in `RunMetrics` (new field `Replans []ReplanEvent`).

5. **Idempotency**: A replan that produces identical tasks to the original should be a no-op (diff check before writing).

6. **Rollback**: If a replan makes things worse (cost increases, success rate drops), the next level in the Escalation Ladder should consider reverting to the pre-replan state.

7. **Concurrency**: Strategies 8 (Speculative Fork) and 10 (Shadow Validator) require careful concurrency design. Shadow Validator is read-only and safe. Speculative Fork needs git worktrees (or branch isolation).
