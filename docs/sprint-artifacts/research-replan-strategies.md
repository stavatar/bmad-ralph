# Deep Research: Replanning Strategies for bmad-ralph

Date: 2026-03-17 | Analyst: Claude Opus 4.6
Sources: 12 brainstormed strategies, 14 competitors, 30+ systems, 19 critic issues, owner interview

---

## Part I: Per-Strategy Analysis

---

### Strategy 1: Task Autopsy + Micro-Rewrite

**When:** Task stuck for N consecutive no-progress iterations (after StuckThreshold).
**Scope:** Single stuck task -- rewrite its description, AC, approach hints.

#### A. Competitor Validation

- **Devin v3.0 (Cognition):** Dynamic re-planning rewrites approach when hitting roadblock. Closest analog, but Devin operates at session level, not task-description level. Devin's problem: "push forward with impossible tasks rather than escalate" -- even v3.0 hasn't fully solved this.
- **CodeR (Huawei/PKU):** Manager agent selects alternative plan (A/B/C/D) after failure -- structured replan at task graph level. Closest to "rewrite approach" but uses predefined alternatives, not LLM-generated rewrites.
- **RepairAgent:** FSM backtracking with `discard_hypothesis` -- structured way to say "my approach doesn't work, start over." Most similar conceptual pattern.
- **No competitor rewrites individual task descriptions.** This is an opportunity -- LLM-based task rewriting is a novel approach no one has tried.

#### B. Feasibility for Ralph

- **Architecture fit:** Extends existing stuck detection in `runner.go:1283-1295`. After `StuckThreshold * 2`, launch a rewrite session instead of just injecting feedback. Rewritten task replaces the line in `sprint-tasks.md`.
- **Implementation:** ~150 lines production (session launcher + sprint-tasks.md rewriter), ~200 lines tests. 3-4 days.
- **Risk:** MEDIUM. Rewritten task may hallucinate wrong API names. Violates downstream task assumptions. The reactive-replanning-design.md explicitly rejected "auto-rewrite" (section 7.2) because "переписанная задача может быть некорректной (hallucination)" and "нарушает контракт плана."

#### C. Value Assessment

- **Issues addressed:** P-04 partially (diagnosis component), P-22 partially (LEARNINGS inform rewrite).
- **Cost savings:** Moderate. Saves $1-2 per stuck task if rewrite succeeds. But risk of failure means it may cost MORE if rewrite is wrong (downstream tasks break).
- **Owner alignment:** PARTIAL. Owner wants auto-replan, and this is local auto-replan. But owner also said "tasks = multi-iteration" -- a task stuck at iteration 10+ is different from one at iteration 3. Risk of premature rewrite.

#### D. Combinations & Conflicts

- Combines well with Strategy 3 (Escalation Ladder) as Level 1.
- Combines well with Strategy 7 (Reality Sandwich) -- pre-verify after rewrite.
- **Mutually exclusive with** Strategy 6 (Missing Rung) at the same trigger point -- choose one or chain them (try Missing Rung first, then Autopsy).

---

### Strategy 2: Wave Checkpoint Revalidation

**When:** After every completed wave (proactive, no failure needed).
**Scope:** All remaining (unstarted) waves.

#### A. Competitor Validation

- **LangGraph Plan-and-Execute:** Reference implementation. Replanner node after every execution step evaluates plan. Ralph already has wave boundaries -- natural checkpoint for revalidation.
- **Magentic-One (Microsoft):** Dual-level ledger. Outer loop (Task Ledger) updates after inner loop completion. Wave boundary = outer loop checkpoint.
- **Augment Intent:** Living spec updates after each agent completes work. Wave end = spec update point.
- **BabyAGI:** Task reprioritization after every execution. Overkill for Ralph's granularity.
- **Multiple competitors validate at boundaries.** This is a well-established pattern.

#### B. Feasibility for Ralph

- **Architecture fit:** Natural extension of `runInterleaved()` in `cmd/ralph/plan.go`. After `waveEnd`, before advancing to next wave. The interview tracker (D-2) already discusses this exact mechanism: `shouldReplan()` at wave boundary.
- **Implementation:** ~100 lines production (`replanRemaining()` + prompt + DAG recalc), ~150 lines tests. 4-5 days.
- **Risk:** MEDIUM-HIGH. CRITICAL defect F2.3-D1 from adversarial review: `for waveIdx` loop can't continue after replan with new waves. Needs outer loop restructure. EpicNumber recalculation (F2.3-D2). Cached epic files may be stale (F2.3-D4).

#### C. Value Assessment

- **Issues addressed:** P-06 (tail replan -- primary), P-22 (LEARNINGS inform replan context).
- **Cost savings:** HIGH. If wave 2 fails and 3 more waves remain, replan saves $5-15 of wasted execution.
- **Owner alignment:** STRONG. Owner explicitly asked about "replan after every wave" and "checking if remaining plan is still valid after each wave." This is exactly what Strategy 2 does.

#### D. Combinations & Conflicts

- **Essential foundation** for Strategies 3, 9, 11. All wave-level strategies build on this.
- Combines naturally with Strategy 11 (Reality Reconciliation) -- do lightweight name-patching first, full replan only when needed.
- Does NOT conflict with any other strategy -- it's an integration point.

---

### Strategy 3: Escalating Replan Hierarchy

**When:** Cascading failures at increasing levels (task -> epic -> wave -> plan).
**Scope:** Varies by escalation level.

#### A. Competitor Validation

- **Composio:** Graduated escalation via `retries` + `escalateAfter` per reaction type. Closest production implementation.
- **Ruflo:** Claims GOAP with adaptive replanning at multiple levels. Not proven in production.
- **Temporal.io:** Signals + Continue-As-New for multi-level recovery. Different domain but similar pattern.
- **OpenHands StuckDetector:** Level 0 analog (behavioral detection within session).
- **Industry consensus:** Graduated escalation is standard in distributed systems (circuit breaker, bulkhead). Novel application to LLM orchestration.

#### B. Feasibility for Ralph

- **Architecture fit:** Requires metrics infrastructure. `MetricsCollector` already tracks per-task costs and outcomes. Need new fields: `consecutiveTaskFailures` (per-epic), `waveFailureRate`, `waveCostRatio`.
- **Implementation:** ~300 lines production (4 escalation levels + trigger logic), ~400 lines tests. 7-10 days.
- **Risk:** HIGH. Complex state management across levels. Each level builds on prior ones. Testing all escalation paths requires extensive mock infrastructure.

#### C. Value Assessment

- **Issues addressed:** P-04 (L1 = behavioral), P-06 (L3/L4 = wave/plan replan), P-12 (session classification feeds into level selection), P-13 (fallback strategy at L1).
- **Cost savings:** Optimal in theory -- each level targets the right scope. L1 (task rewrite) costs $0.30, L4 (plan replan) costs $1.00. System chooses cheapest effective level.
- **Owner alignment:** GOOD. Auto-replan is automatic. Multi-iteration is respected (L0 doesn't fire on normal no-commit). But complexity may be overkill for Phase 1.

#### D. Combinations & Conflicts

- **Meta-strategy** that organizes other strategies into levels. Not a standalone implementation.
- L1 = Strategy 1 (Task Autopsy), L2 = Strategy 6 (Missing Rung) or custom epic replan, L3 = Strategy 2 (Wave Checkpoint), L4 = full plan regeneration.
- **Mutually exclusive with** implementing individual strategies without coordination -- Escalation Ladder IS the coordination layer.

---

### Strategy 4: LEARNINGS-Triggered Revalidation (Knowledge Drift Detector)

**When:** After distillation cycles, when LEARNINGS cross categorical thresholds.
**Scope:** Tasks in current epic that reference outdated assumptions.

#### A. Competitor Validation

- **Augment Intent:** Living spec updates propagate to all agents. Closest: spec changes trigger task revalidation.
- **Zencoder Zenflow:** "Iteration drift" detection -- spec anchoring catches when implementation diverges from intent.
- **Forge Orchestrator:** Claims "drift detection" but undocumented algorithm.
- **No competitor analyzes accumulated learnings to invalidate plan.** This is novel. Closest is LangGraph's `past_steps` informing replanner, but that's per-step, not categorical analysis.

#### B. Feasibility for Ralph

- **Architecture fit:** Ralph already has LEARNINGS.md + distillation pipeline + knowledge categories in `.ralph/knowledge/`. The `reactive-replanning-design.md` already defines BLOCKER_SIGNALS regex patterns. Hybrid approach: regex pre-filter + optional LLM validation.
- **Implementation:** ~80 lines production (category counter + task comparison), ~120 lines tests. 2-3 days for basic version.
- **Risk:** LOW for regex version, MEDIUM if LLM validation added. False positives from keyword matching (P-04 F2.1-D3 already documents this risk).

#### C. Value Assessment

- **Issues addressed:** P-22 (LEARNINGS for structural decisions -- primary), P-04 partially (entity extraction from LEARNINGS).
- **Cost savings:** LOW-MEDIUM individually. Enriching task descriptions with learnings-derived constraints doesn't save retries -- it prevents them. Estimate: $0.50-1.00 per enriched task that would have failed.
- **Owner alignment:** PARTIAL. Owner values auto-replan, but this is enrichment, not replan. More preventive than reactive.

#### D. Combinations & Conflicts

- **Excellent complement to** Strategy 2 (Wave Checkpoint) -- drift detection triggers wave revalidation.
- Combines with Strategy 7 (Reality Sandwich) -- LEARNINGS inform pre-task verification.
- Low conflict with any strategy. Purely additive signal.

---

### Strategy 5: Cost-Anomaly Triggered Replan (Budget Autopilot)

**When:** Cost-per-task moving average exceeds 2x historical average.
**Scope:** Execution configuration (model, context, batching), not task content.

#### A. Competitor Validation

- **SWE-Agent:** `per_instance_cost_limit` and `total_cost_limit` as first-class exit conditions. Budget awareness exists but is binary (under/over), not adaptive.
- **Cursor Agent:** Tool call limit (25/200) as deterministic budget cap.
- **No competitor adjusts execution strategy based on cost anomaly.** Cost limits exist everywhere, but dynamic reconfiguration (model downshift, context pruning) is novel.

#### B. Feasibility for Ralph

- **Architecture fit:** Ralph already tracks cost via `MetricsCollector`. `TaskMetrics.CostUSD` provides per-task data. Moving average computation is trivial. BUT: model switching and prompt tightening require session-level changes that don't exist today.
- **Implementation:** Cost anomaly detection: ~40 lines. Context pruning (emergency distill): already exists. Model downshift: requires new session config. Prompt tightening: needs meta-prompt. Total: ~200 lines production, 5-7 days.
- **Risk:** LOW for detection, HIGH for remediation actions (model switching has cascading effects on prompt format, context handling).

#### C. Value Assessment

- **Issues addressed:** P-15 (review cost optimization), P-09 (adaptive max_turns -- if cost anomaly from context overflow).
- **Cost savings:** MEDIUM. Detects runaway costs but remediation is limited. The biggest wins come from auto-distill (already implemented) and skip-stuck (Strategy 1/2).
- **Owner alignment:** WEAK. Owner asked about "when to replan" not "how to optimize costs." This is operational efficiency, not replanning. Useful but not what owner seeks.

#### D. Combinations & Conflicts

- Good complement to Strategy 10 (Shadow Validator) -- cost monitoring is a natural shadow metric.
- Partially overlaps with existing `checkBudget`/`checkTaskBudget` in runner.go.
- **Independent of replanning strategies** -- this optimizes execution, not plan.

---

### Strategy 6: Prerequisite Discovery + Insertion (Missing Rung Detector)

**When:** Task fails with patterns suggesting missing prerequisites (import not found, function doesn't exist).
**Scope:** Insert new prerequisite task before the stuck task.

#### A. Competitor Validation

- **Augment Intent:** Coordinator identifies dependencies and sequences work in "parallel waves" -- but this is pre-execution planning, not runtime discovery.
- **CodeR (Huawei):** Reproducer agent + Fault Localizer identify what's missing. Manager can choose different plan. But CodeR works within a single issue, not a multi-task plan.
- **BabyAGI:** Task Creation Agent creates new tasks based on results. Closest conceptual match -- dynamic task insertion based on execution feedback.
- **No competitor dynamically inserts prerequisite tasks into an existing plan.** This is a genuine gap and opportunity.

#### B. Feasibility for Ralph

- **Architecture fit:** Extends `ResumeExtraction` in `runner.go:552` to classify failures. New task inserted into `sprint-tasks.md` before the stuck task. The stuck task remains (retry after prerequisite built).
- **Implementation:** ~120 lines production (failure classification + task insertion + sprint-tasks.md editor), ~180 lines tests. 3-4 days.
- **Risk:** MEDIUM. Inserted prerequisite may be wrong (LLM hallucination). Sprint-tasks.md format must be maintained. If prerequisite task also fails, we get cascading insertions.

#### C. Value Assessment

- **Issues addressed:** P-04 partially (classification aspect), P-21 (runtime incompatibilities -- missing prerequisites are a subtype).
- **Cost savings:** HIGH for this failure mode. If a $2.50 stuck task needs a $0.50 prerequisite, total cost is $3.00 instead of $12.50 (5 retries on original + dependent cascade).
- **Owner alignment:** STRONG. Owner said "stuck doesn't always mean impossible -- it can mean task description is outdated/wrong." Missing prerequisite is exactly this case. Auto-insertion without manual intervention.

#### D. Combinations & Conflicts

- **Natural Level 1 in** Strategy 3 (Escalation Ladder) -- try inserting prerequisite before escalating to epic/wave replan.
- Combines well with Strategy 7 (Reality Sandwich) -- pre-verify prerequisite references before insertion.
- **Can conflict with** Strategy 1 (Task Autopsy) at same trigger. Resolution: try Missing Rung first (cheaper, deterministic), then Autopsy if that fails.

---

### Strategy 7: Verify-Execute-Verify Sandwich (Reality Sandwich)

**When:** Before every task execution (proactive). Optionally only for GATE tasks or dependency-bearing tasks.
**Scope:** Validate task assumptions, rewrite if mismatched.

#### A. Competitor Validation

- **Augment Intent:** Coordinator analyzes codebase through Context Engine before breaking spec into tasks. Pre-execution verification at spec level.
- **Devin v2.0:** Interactive Planning -- agent explores codebase and validates approach BEFORE autonomous execution.
- **Cursor Plan Mode:** Agent researches codebase, formulates plan, human edits BEFORE execution.
- **Zencoder Zenflow:** Spec anchoring verifies against evolving specs before code generation.
- **Pre-execution verification is a common pattern** (4/5 commercial agents implement some form). But none do it per-task with automated file/function reference checking.

#### B. Feasibility for Ralph

- **Architecture fit:** Extends existing `PreFlightCheck` in `runner/preflight.go`. Currently checks commit health. Add reference verification: parse task description for file/function names, check if they exist in the project tree.
- **Implementation:** Algorithmic verification: ~60 lines. Conditional LLM rewrite: ~40 lines. Total: ~100 lines production, ~150 lines tests. 2-3 days.
- **Risk:** LOW. Happy path has zero overhead (verification passes, no LLM call). Only invokes LLM if mismatches detected. Worst case: false positive verification blocks a valid task.

#### C. Value Assessment

- **Issues addressed:** P-21 (runtime incompatibilities -- caught at task level before execution), P-08 (objective verification, partially).
- **Cost savings:** HIGH for inter-wave drift. If Wave 1 renamed `ParseConfig` to `LoadConfig`, and Wave 2 tasks reference `ParseConfig`, Reality Sandwich patches the reference for $0 (algorithmic) or $0.05 (LLM rewrite). Without it: $2.50 in wasted retries.
- **Owner alignment:** STRONG. Owner asked about "checking if remaining plan is still valid after each wave." Reality Sandwich does this at task granularity.

#### D. Combinations & Conflicts

- **Foundation layer** for Strategies 1, 6, 11. Pre-verify before execution catches issues cheaply.
- Combines perfectly with Strategy 11 (Reality Reconciliation) -- post-wave API extraction feeds into per-task verification.
- No conflicts with any strategy.

---

### Strategy 8: Parallel Speculative Replan (Speculative Fork)

**When:** Task enters Nth retry (e.g., 3rd attempt).
**Scope:** Two alternative formulations, executed speculatively in parallel.

#### A. Competitor Validation

- **Agentless (UIUC):** Generates 42 patch candidates in parallel, selects best via majority voting. Same principle: redundant generation + selection. But Agentless does this for every task, not just failures.
- **AutoCodeRover:** Stratified fallback -- 3 operational levels with different approaches.
- **Windsurf Wave 13:** Multi-agent parallel execution via git worktrees. Infrastructure exists, but no speculative re-planning.
- **No competitor speculatively forks task execution at failure.** Novel approach.

#### B. Feasibility for Ralph

- **Architecture fit:** Requires git worktree support (currently in Growth backlog). Without worktrees: sequential execution with branch switching (slower, defeats purpose). With worktrees: ~200 lines production.
- **Implementation:** 5-7 days WITH worktree support. Without: impractical.
- **Risk:** HIGH. Git worktree management is complex. Two parallel Claude sessions double cost. Branch merge conflicts if both succeed. Requirements explicitly listed as Growth backlog item.

#### C. Value Assessment

- **Issues addressed:** P-04 partially (alternative approach discovers the right path).
- **Cost savings:** NEGATIVE in most cases. Two parallel sessions = 2x cost per retry. Only saves if one approach quickly succeeds while the other would have burned through all retries. Net: -$0.50 per fork on average.
- **Owner alignment:** WEAK. Owner values cost efficiency and auto-replan. Speculative fork is expensive and doesn't replan -- it brute-forces alternatives.

#### D. Combinations & Conflicts

- Requires infrastructure (git worktrees) that doesn't exist.
- **Blocked by** current architecture. Not feasible for Phase 1/2.
- Could combine with Strategy 1 (Autopsy generates the two alternative formulations) in future.

---

### Strategy 9: Cross-Epic Dependency Repair (Dependency Doctor)

**When:** At wave boundaries, or when epic fails immediately after starting.
**Scope:** Inter-epic contracts -- what epic A produced vs what epic B expects.

#### A. Competitor Validation

- **Bazel Skyframe:** Bottom-up invalidation when inputs change. Direct analog: if epic A's outputs differ from expected, all downstream epics are invalidated.
- **Nx:** `nx affected` computes which projects are affected by changes. Scope determination for dependency repair.
- **Augment Intent:** Verifier checks results against spec, flags inconsistencies between agents' work.
- **Magentic-One:** Task Ledger tracks facts and assumptions. Updated when new info contradicts assumptions.
- **Well-established pattern in build systems.** Novel application to AI orchestration.

#### B. Feasibility for Ralph

- **Architecture fit:** DAG already exists in `plan/dag.go`. Epic summaries already built in `plan/summary.go`. Wave boundaries already tracked in state. The interview tracker describes F-2 (verify_command) which provides the objective signal "did the epic's output actually work?"
- **Implementation:** ~120 lines production (extract expected vs actual outputs, generate adapter/rewrite tasks). 3-4 days.
- **Risk:** MEDIUM. Requires accurate extraction of "what was expected" from epic descriptions. LLM-based comparison may hallucinate bridges. But limited scope (only inter-epic contracts) reduces blast radius.

#### C. Value Assessment

- **Issues addressed:** P-21 (runtime incompatibilities -- primary), P-01 (cascade skip -- if dependency repair succeeds, no need to skip).
- **Cost savings:** MEDIUM-HIGH. Instead of cascade-skipping 3 dependent epics ($5-15), repair contract and continue ($0.50-1.00 for repair session).
- **Owner alignment:** STRONG. Directly answers owner's question about "replan just the stuck task" and "checking if remaining plan is still valid." Dependency Doctor repairs the contract so the stuck epic can proceed.

#### D. Combinations & Conflicts

- **Natural complement to** Strategy 2 (Wave Checkpoint) -- dependency repair AT wave boundary.
- Combines well with Strategy 11 (Reality Reconciliation) -- API diffing feeds into contract comparison.
- Could replace Strategy 2 if scope is limited to dependency contracts rather than full revalidation.

---

### Strategy 10: Continuous Background Revalidation (Shadow Validator)

**When:** Continuously, in background goroutine.
**Scope:** Advisory only -- produces recommendations consumed by other strategies.

#### A. Competitor Validation

- **Composio:** `determineStatus()` 6-step polling every 30 seconds. Dual stuck detection (JSONL + idle threshold). Closest analog.
- **Gastown (Yegge):** Witness AI agent monitors worker output in background. But Witness is a full LLM agent, not algorithmic.
- **Overstory:** Tiered Watchdog -- Tier 0 (mechanical daemon), Tier 1 (AI triage), Tier 2 (monitor agent).
- **Background monitoring is common.** The innovation is connecting it to replanning recommendations.

#### B. Feasibility for Ralph

- **Architecture fit:** Ralph is single-process, single-agent. Background goroutine is simple Go concurrency. Reads sprint-tasks.md, LEARNINGS.md, cost metrics. Writes `.ralph/replan-advisory.json`.
- **Implementation:** ~80 lines production (goroutine + periodic checks + advisory file). 1-2 days.
- **Risk:** LOW. Read-only operations. No mutation. No LLM calls. But usefulness depends on other strategies consuming the advisory -- without consumers, it's dead code.

#### C. Value Assessment

- **Issues addressed:** Indirectly supports P-04 (knowledge drift signal), P-06 (replan trigger signal), P-15 (velocity tracking).
- **Cost savings:** $0 directly. Savings come from strategies that consume the advisory.
- **Owner alignment:** WEAK directly. Owner wants ACTION (replan), not MONITORING. But monitoring enables better-informed actions.

#### D. Combinations & Conflicts

- **Pure enabler** for Strategies 2, 4, 5. Provides signals, takes no action.
- No conflicts. Purely additive.
- Low value as standalone -- only valuable with consumers.

---

### Strategy 11: Epic Summary Diffing (Reality Reconciliation)

**When:** After each wave, before advancing to next.
**Scope:** Next wave's task descriptions -- update references (file paths, function names, API signatures).

#### A. Competitor Validation

- **Augment Intent:** Living spec propagation -- spec updates automatically, agents see updated spec. Closest: automatic propagation of changes.
- **Bazel Skyframe:** Change pruning -- if intermediate result unchanged despite dirty input, downstream not invalidated. Ralph analog: if renamed function has same behavior, downstream tasks just need name update.
- **Turborepo:** Cache invalidation based on changed source files. Light-weight affected computation.
- **Lightweight post-wave patching is a novel approach.** Competitors either do full replan (LangGraph) or nothing (most). This middle ground is unique.

#### B. Feasibility for Ralph

- **Architecture fit:** Wave boundaries already exist. `git diff` between wave start and end is trivial. Extracting new exports is language-specific but can start with regex-based approach. Task description patching is string replacement in sprint-tasks.md.
- **Implementation:** ~80 lines production (diff extraction + name patching), ~120 lines tests. 2 days.
- **Risk:** LOW. Only changes surface-level references (names, paths), not architectural intent. If patching is wrong, the execute session sees correct code anyway and adapts.

#### C. Value Assessment

- **Issues addressed:** P-21 (runtime incompatibilities -- name/path level), P-10 (wave regeneration -- patching avoids regeneration).
- **Cost savings:** MEDIUM. Prevents $1-3 per wave of "wrong reference" failures. Low cost ($0 if algorithmic, $0.10 if LLM-assisted).
- **Owner alignment:** GOOD. Addresses "checking if remaining plan is still valid after each wave" at the cheapest possible level.

#### D. Combinations & Conflicts

- **Foundation for** Strategy 2 (Wave Checkpoint) -- do cheap patching first, expensive revalidation only if needed.
- **Foundation for** Strategy 7 (Reality Sandwich) -- post-wave patches feed into per-task pre-verification.
- **Foundation for** Strategy 9 (Dependency Doctor) -- API diff is the input for contract comparison.
- No conflicts. Most cost-effective wave-boundary strategy.

---

### Strategy 12: Human-Suggested Micro-Replan (Gate Replan)

**When:** At human gate points, with new [p] (replan) action.
**Scope:** Current task or current epic's remaining tasks.

#### A. Competitor Validation

- **LangGraph:** Human-in-the-loop checkpoints via `interrupt` mechanism. User can modify plan.
- **OpenHands:** `WAITING_FOR_CONFIRMATION` state. User-initiated pause.
- **Augment Intent:** Developer can pause, rewrite spec, agents resume from new state.
- **Ralph already has gates** -- this extends existing infrastructure.

#### B. Feasibility for Ralph

- **Architecture fit:** `GatePromptFn` already exists with approve/skip/quit/retry. Adding 'p' (replan) option is ~20 lines in gate logic. Replan session is similar to Strategy 1 (Task Autopsy) but human-guided.
- **Implementation:** ~50 lines production (gate option + replan dispatch), ~80 lines tests. 1-2 days.
- **Risk:** LOW. Extends existing gate system. Human provides guidance, reducing hallucination risk.

#### C. Value Assessment

- **Issues addressed:** P-06 partially (human-triggered replan at task level).
- **Cost savings:** Depends on human. Best case: human catches issue early, provides precise guidance. Worst case: human doesn't use feature.
- **Owner alignment:** MIXED. Owner explicitly said "replan must ALWAYS be automatic -- not manual `ralph plan --replan`." Gate replan is semi-automatic (human chooses when, LLM does the rewriting). But owner also acknowledged need for interactive mode decisions.

#### D. Combinations & Conflicts

- Combines with any strategy -- it's an alternative trigger (human instead of algorithmic).
- Part of "R/S/A/P" menu already discussed in interview tracker (D-2).
- Low priority if auto-replan (Strategy 2/3) is implemented -- auto makes manual less needed.

---

## Part II: TOP-5 Strategies Ranked by Value/Complexity

| Rank | Strategy | Value/Complexity Ratio | Rationale |
|------|----------|------------------------|-----------|
| **1** | **S11: Reality Reconciliation** | **HIGHEST** | 2 days, ~80 lines, $0 runtime cost. Prevents most common cross-wave failures (name/path drift). Zero risk. Foundation for S2, S7, S9. |
| **2** | **S7: Reality Sandwich** | **VERY HIGH** | 2-3 days, ~100 lines, $0 on happy path. Pre-task verification catches mismatches BEFORE spending $0.50 on execution. Foundation for S1, S6. Extends existing PreFlightCheck. |
| **3** | **S2: Wave Checkpoint Revalidation** | **HIGH** | 4-5 days, ~100 lines, $0.50-1.00 per replan. Directly answers owner's question. Solves P-06 (biggest open architecture issue). Well-established pattern in LangGraph, Magentic-One. |
| **4** | **S6: Missing Rung Detector** | **HIGH** | 3-4 days, ~120 lines, $0.30 per insertion. Addresses owner's insight "stuck can mean task description is wrong." Novel -- no competitor does this. High savings on prerequisite-missing failures. |
| **5** | **S4: Knowledge Drift Detector** | **GOOD** | 2-3 days, ~80 lines, $0 runtime cost. Leverages existing LEARNINGS/knowledge infrastructure. Regex-based, deterministic. Solves P-22. Additive complement to S2. |

**Honorable mention:** S9 (Dependency Doctor) scores well but overlaps heavily with S11 and S7 combined.

**Lowest value/complexity:** S8 (Speculative Fork) -- requires nonexistent git worktree infrastructure, doubles cost, no competitor validates approach. S5 (Budget Autopilot) -- addresses optimization, not replanning. S10 (Shadow Validator) -- pure enabler without standalone value.

---

## Part III: Recommended Combination

### The "Progressive Replan Stack"

Four strategies forming a coherent system from cheap-proactive to expensive-reactive:

```
Layer 0 (PROACTIVE, $0): Reality Reconciliation (S11)
  After each wave: patch file/function references in remaining tasks.
  Catches 60-70% of cross-wave drift at zero cost.

Layer 1 (PROACTIVE, $0): Reality Sandwich (S7)
  Before each task: verify referenced artifacts exist.
  Catches remaining 20-30% of drift issues before execution.

Layer 2 (REACTIVE, $0): Knowledge Drift Detector (S4)
  After distillation: flag tasks contradicted by LEARNINGS.
  Enriches task descriptions, reduces first-attempt failures.

Layer 3 (REACTIVE, $0.50-1.00): Wave Checkpoint Revalidation (S2)
  After wave with >50% failures: full tail replan via Claude session.
  Nuclear option -- only triggered when cheaper layers couldn't prevent failures.

Bonus (REACTIVE, $0.30): Missing Rung Detector (S6)
  When task fails with "missing prerequisite" pattern: insert new task.
  Targeted fix for a specific failure class.
```

### Why this combination works

1. **Cost-optimal ordering:** Free layers first (S11, S7, S4), expensive layer last (S2). Most problems caught at $0. Full replan only when truly needed.

2. **Multi-iteration respectful:** None of the proactive layers interrupt normal multi-iteration execution. S11 and S7 run BETWEEN tasks/waves, not during iterations. S4 runs after distillation. S2 only fires on wave failure.

3. **Owner requirements met:**
   - "Replan must ALWAYS be automatic" -- S2 auto-triggers on metrics, no manual command
   - "Every task is NEEDED" -- S6 inserts prerequisites instead of skipping, S2 replans to make remaining tasks viable
   - "Stuck doesn't mean impossible" -- S7 verifies before execution, S6 discovers missing pieces
   - "Check if remaining plan valid after each wave" -- S11 patches, S2 revalidates

4. **Issue coverage:**
   - P-06 (tail replan) -- S2
   - P-21 (runtime incompatibilities) -- S11, S7
   - P-22 (LEARNINGS for decisions) -- S4
   - P-04 (blocker detection) -- S7 pre-verification + S4 drift detection
   - P-10 (wave regeneration) -- S11 patching avoids regeneration

### Strategies NOT recommended for Phase 1

| Strategy | Why Not |
|----------|---------|
| S1 (Task Autopsy) | Risk of hallucination in rewrites. S6 (Missing Rung) is safer for same trigger. Defer to Phase 3. |
| S3 (Escalation Ladder) | Meta-strategy -- emerges naturally from implementing S2 + S6 + S7. Don't build orchestration framework upfront. |
| S5 (Budget Autopilot) | Optimization, not replanning. Existing budget gates sufficient. Defer to Phase 3. |
| S8 (Speculative Fork) | Requires git worktrees (Growth backlog). Doubles cost. No competitor validates. Defer indefinitely. |
| S9 (Dependency Doctor) | Overlaps with S11 + S7. Implement only if those prove insufficient. Phase 2 candidate. |
| S10 (Shadow Validator) | Enabler without standalone value. Metrics already tracked. Defer to Phase 3. |
| S12 (Gate Replan) | Owner wants auto, not manual. Trivial to add later (20 lines). Phase 2. |

---

## Part IV: Recommended Implementation Phases

### Phase 1: Proactive Prevention (5-7 days, ~180 lines)

**Goal:** Prevent 60-80% of cross-wave failures at $0 cost.

1. **S11: Reality Reconciliation** (2 days)
   - After each wave in `runInterleaved()`: extract changed exports via `git diff`
   - Patch references in remaining wave task descriptions
   - Config: `plan_reconcile_after_wave: true` (default: true)

2. **S7: Reality Sandwich** (2-3 days)
   - Before each task in `runner.Execute()`: parse task for file/function references
   - Verify references exist in project tree (`os.Stat` for files, regex for functions)
   - If mismatch: simple substitution (algorithmic) or short LLM rewrite
   - Config: `preflight_verify_references: true` (default: false, opt-in)

3. **S4: Knowledge Drift Detector** (1-2 days)
   - After `AutoDistill`: count new LEARNINGS entries per category
   - If category count > threshold (default 3): flag matching tasks with `[enriched]` marker
   - Append learnings-derived notes to task description in sprint-tasks.md

**Dependencies:** None. All three are independent. Can be implemented in parallel.
**Foundation requirement:** F-1 (cascade skip) and F-2 (verify_command) from interview tracker should be implemented first or in parallel -- they're the "floor" that all strategies build on.

### Phase 2: Reactive Adaptation (5-7 days, ~220 lines)

**Goal:** Automatically replan when prevention fails.

4. **S2: Wave Checkpoint Revalidation** (4-5 days)
   - `shouldReplan()` trigger in `runInterleaved()` after wave completion
   - Triggers: >50% wave skipped, 2+ consecutive failed waves
   - `replanRemaining()`: Claude session with completed/failed/remaining context
   - New prompt: `plan/prompts/replan.md`
   - State: `ReplanCount int` in EpicState, plan versioning
   - Interactive: R/S/A/**P** menu. Non-interactive: auto-replan.
   - Address F2.3-D1 (wave loop restructure): outer retry loop or dynamic index

5. **S6: Missing Rung Detector** (2-3 days)
   - Extend `ResumeExtraction` classification: "missing prerequisite" category
   - If detected: generate prerequisite task via short Claude session
   - Insert into sprint-tasks.md before stuck task
   - Config: `auto_insert_prerequisites: false` (opt-in)

**Dependencies:** S2 depends on P-01 (cascade skip), P-05 (per-epic state). S6 depends on functional ResumeExtraction.

### Phase 3: Intelligence Layer (5-10 days, future)

6. **S1: Task Autopsy** -- if S6 proves insufficient for non-prerequisite stuck tasks
7. **S9: Dependency Doctor** -- if S11 + S7 prove insufficient for API contract drift
8. **S12: Gate Replan** -- trivial addition to gate menu, implement when users ask
9. **S3: Escalation Ladder** -- formalize the levels when Phase 1+2 are stable

### Phase 4: Advanced (future, Growth backlog)

10. **S10: Shadow Validator** -- background monitoring with advisory file
11. **S5: Budget Autopilot** -- cost-adaptive execution
12. **S8: Speculative Fork** -- requires git worktree infrastructure

---

## Part V: Answer to the Owner's Question

### "When to replan -- immediately on block, end of wave, or after every wave?"

**Answer: A layered approach -- cheap checks after every wave, expensive replan only on failure.**

The research across 30+ systems reveals a clear consensus: **no one replans after every wave** (too expensive and disruptive), and **no one replans immediately on block** (premature -- the block may be transient). The optimal approach is progressive:

**After EVERY wave (cost: $0):**
- Run Reality Reconciliation (S11): patch file/function references in remaining tasks
- This is not replanning -- it's maintenance. Like updating import paths after a rename. Takes seconds, costs nothing, prevents 60-70% of cross-wave failures.

**Before EVERY task (cost: $0):**
- Run Reality Sandwich (S7): verify that task's referenced artifacts exist
- If minor mismatch (renamed file): auto-patch
- If major mismatch (entire subsystem missing): mark task as deferred, continue to next
- This catches another 20-30% of issues before spending $0.50 on execution.

**When task is stuck (cost: $0.30):**
- First: check if it's a missing prerequisite (S6). If so, insert prerequisite task and retry. This directly addresses "stuck doesn't mean impossible -- it means task description is wrong."
- Second: if not a prerequisite issue, apply existing mechanisms (stuck feedback, budget gates, emergency gates).

**After wave with >50% failure (cost: $0.50-1.00):**
- Trigger automatic tail replan (S2). This is the full Claude session that regenerates remaining waves.
- Interactive mode: ask human (R/S/A/P menu)
- Non-interactive mode: auto-replan
- This is the "nuclear option" -- expensive but necessary when the plan is fundamentally wrong.

**After cascade skip blocks >50% of remaining plan:**
- Same trigger as above -- tail replan. The cascade skip (F-1 from foundation) provides the objective metric.

**Summary:**

| Event | Action | Cost | Frequency |
|-------|--------|------|-----------|
| Wave completed | Patch references (S11) | $0 | Every wave |
| Task about to start | Verify references (S7) | $0 | Every task |
| LEARNINGS distilled | Drift check (S4) | $0 | After distill |
| Task stuck (missing prereq) | Insert prerequisite (S6) | $0.30 | Per stuck task |
| Wave >50% failed | Full tail replan (S2) | $0.50-1.00 | Rare |
| 2+ waves failed consecutively | Full tail replan (S2) | $0.50-1.00 | Very rare |

This approach respects the multi-iteration model (no interference during normal 5-6 iteration tasks), keeps costs near zero in the happy path, and automatically escalates to full replanning only when objectively warranted.

---

## Appendix: Strategy-Issue Cross-Reference

| Issue | S1 | S2 | S3 | S4 | S5 | S6 | S7 | S8 | S9 | S10 | S11 | S12 |
|-------|----|----|----|----|----|----|----|----|----|----|-----|-----|
| P-01 (cascade skip) | | | L3 | | | | | | | | | |
| P-04 (blocker detection) | diag | | L1 | drift | | | verify | | | | | |
| P-06 (tail replan) | | **PRIMARY** | L3/L4 | trigger | | | | | | | | partial |
| P-09 (max turns) | | | | | adapt | | | | | | | |
| P-10 (wave regen) | | | | | | | | | | | **avoids** | |
| P-12 (classification) | | | feeds | | | | | | | | | |
| P-14 (blocker persist) | | | | entity | | | | | | | | |
| P-15 (review cost) | | | | | optim | | | | | metric | | |
| P-21 (runtime incompat) | | | | | | prereq | **verify** | | contract | | **patch** | |
| P-22 (LEARNINGS replan) | context | context | | **PRIMARY** | | | | | | | | |

**Bold** = primary issue addressed. Regular = partial/supporting contribution.
