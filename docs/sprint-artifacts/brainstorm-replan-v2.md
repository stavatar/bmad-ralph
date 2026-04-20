# Brainstorm v2: Task Rewrite & Plan Regeneration

Date: 2026-03-17 | Analyst: Claude Opus 4.6
Premise: LEARNINGS cannot fix stuck tasks. Only REWRITING THE TASK ITSELF or REGENERATING THE PLAN works.

---

## The Core Insight

Previous brainstorm (v1) operated under a false assumption: that enriching tasks with LEARNINGS context would change Claude's behavior. The owner identified the fatal flaw:

**Claude follows the TASK DESCRIPTION (AC, approach, file references), not LEARNINGS.** LEARNINGS are tips that Claude may glance at; the task description is the contract it executes. If the task says "use PrismaClient.create()" and LEARNINGS say "Prisma 7.5 removed create(), use adapter()" -- Claude will try create() because that's what the task says.

Therefore the architecture simplifies to:

```
Layer 0: Reference Patching  ($0, before task)    -- fix file/function names
Level 1: Task Rewrite        ($0.10-0.50, reactive) -- rewrite the stuck task
Level 2: Plan Regeneration   ($0.50-2.00, reactive) -- regenerate remaining plan
```

Signals ranked by reliability:
1. **verify_command output** -- concrete error messages from the real build/test system
2. **JSONL transcript** -- what Claude actually tried and what errors it encountered
3. **LEARNINGS** -- Claude's subjective notes (useful as supplementary context only)

---

## Layer 0: Reference Patching (Pre-Task, $0)

All variants share this foundation. Before executing any task, fix stale references in the task description. This is NOT a rewrite -- it's mechanical string replacement.

### How to detect stale references

**Approach A: File existence check**
Parse task description for paths matching common patterns (`src/foo/bar.go`, `handlers/user.go`, `config/schema.ts`). For each, check `os.Stat`. If missing, search for likely renamed file (same basename, different directory; or similar name in same directory via `filepath.Glob`).

**Approach B: Symbol grep**
Parse task description for function/type names in backticks or quotes. Run `grep -r "func FunctionName"` or equivalent. If not found, search for similar names (Levenshtein distance, or grep for partial match).

**Approach C: Git diff since plan generation**
At plan generation time, snapshot the file tree. Before each task, diff current tree against snapshot. For each renamed/moved file, find task descriptions referencing old path and substitute.

**Recommendation for implementation:** A + C combined. File existence is cheapest ($0, milliseconds). Git diff gives rename history (`git diff --name-status`). Symbol grep is expensive -- defer to Level 1 if file check passes but task still fails.

### When to run Layer 0

- **Before each task** -- check file references in the task about to execute
- **Before each wave** -- batch-check all tasks in the wave, more efficient for rename detection
- **Both** -- wave-level batch + per-task verification (belt and suspenders)

---

## Level 1: Task Rewrite -- The 8 Variants

---

### Variant 1: "Error Injection" -- Append error context to the NEXT execute prompt

**Mechanism:** When a task gets stuck (no progress for N iterations), don't launch a separate rewrite session. Instead, append the verify_command errors and key JSONL excerpts directly into the execute prompt as an additional section:

```
## Known Errors From Previous Attempts

The following errors occurred in previous attempts at this task.
Your task description above may contain OUTDATED references.
Trust these ACTUAL ERRORS over the task description.

verify_command output:
  Error: prisma.createClient is not a function
  at src/db/connection.ts:14:22

IMPORTANT: If the task says "use prisma.createClient" but the error says
"createClient is not a function", you MUST find the CORRECT API
(e.g., via Prisma documentation or by examining node_modules).
The task description may be WRONG. Adapt.
```

**Who rewrites:** Nobody. The task text is unchanged. Claude receives extra context that explicitly tells it "the task may be wrong, trust the errors."

**Cost:** $0 (text injection, no LLM call).

**Trigger:** After StuckThreshold iterations with no progress (dirty files unchanged).

**Loop prevention:** Maximum 2 error-injection retries. After that, escalate to Variant 2-5 (actual rewrite).

**Pros:**
- Zero cost, zero latency
- No sprint-tasks.md mutation (task remains as-is for audit trail)
- Claude sees the ACTUAL error and can reason about it
- Simplest possible implementation (~30 lines in runner.go)

**Cons:**
- Relies on Claude being smart enough to override its task description based on error context
- May not work if the task is fundamentally wrong (not just stale references)
- No guarantee Claude will "trust errors over task" despite the instruction
- verify_command must be configured and must produce useful errors

**Implementation sketch:**
```go
// In runner.go execute loop, after stuck detection:
if consecutiveNoProgress >= threshold {
    verifyOutput := runVerifyCommand(ctx, cfg)
    if verifyOutput != "" {
        appendSystemPrompt += "\n\n## Known Errors\n" + verifyOutput
    }
}
```

**When to escalate:** If error injection + 2 more iterations still produce no progress --> Level 1 actual rewrite.

---

### Variant 2: "Micro-Rewrite Session" -- Haiku rewrites the task in 1 turn

**Mechanism:** Launch a cheap, fast Claude session (Haiku-class model) with a single-turn prompt:

```
You are a task description editor. Rewrite this task to fix the errors.

ORIGINAL TASK:
{task_description}

ERRORS FROM verify_command:
{verify_output}

KEY ERRORS FROM EXECUTION LOG:
{extracted_jsonl_errors}

CURRENT FILE TREE (relevant subset):
{tree_output}

Rewrite the task. Keep the same intent and AC structure.
Fix any incorrect file paths, function names, API references.
If the approach is fundamentally wrong, change the approach.
Output ONLY the rewritten task text.
```

**Who rewrites:** Haiku-class model ($0.01-0.05 per rewrite). Single turn, no tools, no code execution.

**What information the rewriter gets:**
1. Original task text (from sprint-tasks.md)
2. verify_command output (the most reliable signal)
3. Extracted errors from JSONL transcript (grep for "Error:", "error:", "FAIL", etc.)
4. Relevant file tree (only directories mentioned in the task + immediate neighbors)

**Cost:** $0.02-0.10 per rewrite (Haiku is ~20x cheaper than Opus).

**Trigger:** After Variant 1 (error injection) fails, OR immediately when task stuck + verify_command has errors.

**Loop prevention:**
- Max 1 rewrite per task. If rewritten task also gets stuck --> Level 2.
- Diff the rewrite against original. If <5% changed --> rewrite was useless, escalate immediately.
- Store original task text in `.ralph/task-originals/{hash}.md` for rollback.

**What if rewrite makes things worse:**
- Before applying rewrite, run verify_command on current state. If rewrite doesn't fix the verify errors, discard the rewrite.
- Actually: can't verify without executing. So: apply rewrite, execute once, if still stuck --> rollback to original and escalate.

**Pros:**
- Extremely cheap ($0.05 max)
- Fast (single turn, no tools)
- Haiku is good at text editing / reformulation
- Preserves task intent while fixing concrete errors

**Cons:**
- Haiku may hallucinate wrong function names
- Single turn = no ability to explore codebase
- May not handle complex architectural mismatches

---

### Variant 3: "Task Amendment" -- Don't rewrite, just add a NOTE

**Mechanism:** Instead of rewriting the entire task, append a `NOTE:` block to the task in sprint-tasks.md:

```markdown
- [ ] Implement database connection using Prisma ORM
  AC1: PrismaClient created in src/db/connection.ts
  AC2: Connection pooling configured
  AC3: Health check endpoint /health/db returns 200

  NOTE (auto-generated, based on execution errors):
  - prisma.createClient() does NOT exist in Prisma 7.5+
  - Use: const prisma = new PrismaClient({ adapter: ... })
  - See: node_modules/@prisma/client/index.d.ts for correct API
  - Error was: "prisma.createClient is not a function" at connection.ts:14
```

**Who rewrites:** Short LLM session (Haiku) OR regex-based extraction (no LLM).

For the no-LLM version: extract error lines from verify_command output, format as bullet points, prepend with "NOTE (auto-generated):". The executor Claude session sees these notes in `__TASK_CONTENT__` and adapts.

**Cost:** $0 (regex) or $0.02 (Haiku formatting).

**Trigger:** After stuck detection with verify_command errors.

**Loop prevention:** Max 1 NOTE per task. If task with NOTE still stuck --> real rewrite (Variant 2).

**Pros:**
- Minimal mutation to sprint-tasks.md (auditable)
- Notes are additive, never destructive
- Even without LLM, raw error output is valuable context for Claude
- Preserves original task AC structure completely

**Cons:**
- Claude may still follow the original AC literally ("AC1: PrismaClient created") even with the NOTE
- Notes can accumulate and bloat the task
- Less forceful than a full rewrite -- Claude must choose to follow the note

**Key difference from Variant 1:** Variant 1 puts errors in append-system-prompt (disappears between sessions). Variant 3 puts them IN the task description (persists across all retry sessions). This means Claude sees the note on every subsequent attempt.

---

### Variant 4: "Scoped Rewrite with Code Context" -- Opus rewrites with codebase access

**Mechanism:** Launch a full Claude session (same model as execute, with tool access) but with a STRICT rewrite-only prompt. The session can Read files but MUST NOT Write/Edit. Output: rewritten task text.

```
You are a task editor. Your job is to rewrite a stuck task based on actual code state.

ORIGINAL TASK:
{task_description}

ERRORS:
{verify_output}
{jsonl_errors}

INSTRUCTIONS:
1. Read the files referenced in the task to understand current state
2. Identify what's wrong with the task description
3. Rewrite the task with correct file paths, function names, API calls
4. Keep the same intent and AC structure
5. Output the rewritten task as a single markdown block

DO NOT write any code. DO NOT modify any files. ONLY output the rewritten task.
```

**Who rewrites:** Same model as executor (Opus-class), with Read-only tool access.

**Cost:** $0.20-0.50 (1-3 turns: read files, analyze, output rewrite).

**Trigger:** After Variant 2 (Haiku rewrite) fails, OR for complex tasks where file exploration is needed.

**What the rewriter gets:**
1. Everything from Variant 2
2. Read access to the codebase (can check actual APIs, types, exports)
3. LEARNINGS.md (as supplementary context)
4. Git log of recent commits (what was built)

**Loop prevention:**
- Max 1 scoped rewrite per task
- Session limited to 5 turns max
- If rewritten task still stuck --> Level 2

**Pros:**
- Can actually verify file/function names by reading the code
- Much more reliable rewrites than Haiku (correct API names, correct paths)
- Read-only = no risk of codebase mutation

**Cons:**
- 5-10x more expensive than Haiku rewrite
- Slower (30-60 seconds)
- Risk: Claude may try to "solve" the task instead of just rewriting it
- Needs strict prompt discipline to prevent scope creep

---

### Variant 5: "Task Diff from Transcript" -- Extract the fix from JSONL

**Mechanism:** Instead of asking an LLM to rewrite the task, extract what the executor ACTUALLY TRIED from the JSONL transcript and use that to mechanically update the task.

Algorithm:
1. Parse JSONL for the stuck task's session(s)
2. Find all `tool_use` calls where Claude discovered the correct API (e.g., Read a file and found the real function name)
3. Find all error messages from `tool_result` (especially from bash/test runs)
4. Build a "correction map": `{wrong_reference: correct_reference}`
5. Apply corrections to task description via string replacement

Example: Claude ran `grep -r "createClient" node_modules/` and got no results, then ran `grep -r "PrismaClient" node_modules/` and found `class PrismaClient`. Correction map: `createClient → PrismaClient constructor`.

**Who rewrites:** Algorithmic extraction from JSONL + optional LLM for ambiguous cases.

**Cost:** $0 (regex on JSONL) + $0.02 (optional Haiku for ambiguous corrections).

**Trigger:** After stuck detection. Requires JSONL transcripts to be accessible.

**Loop prevention:** Corrections are deterministic (same JSONL = same corrections). If corrections don't change the task meaningfully --> escalate.

**Pros:**
- Uses the executor's own exploration as the signal (it already did the work!)
- Very reliable corrections (based on actual tool_result, not hallucination)
- Cheapest option that uses real code knowledge
- No additional LLM session needed for simple cases

**Cons:**
- Requires JSONL parsing infrastructure (new code)
- JSONL transcripts may be large (100KB+); need selective extraction
- Not all stuck tasks produce useful JSONL corrections (some fail without exploring)
- Complex logic to distinguish "Claude found the right answer but couldn't use it" from "Claude was completely lost"

**Implementation complexity:** MEDIUM-HIGH. JSONL parsing is new infrastructure. But the payoff is high: corrections are based on ground truth, not hallucination.

---

### Variant 6: "Pre-Execute Readiness Check" -- verify_command BEFORE execute

**Mechanism:** Before launching the execute session, run verify_command (or a lighter variant) to detect whether the task's prerequisites are met.

```go
// Before execute:
if cfg.VerifyCommand != "" {
    out, err := runVerifyCommand(ctx, cfg)
    if err != nil {
        // Analyze errors: are they related to THIS task's scope?
        if errorsMatchTask(out, taskDescription) {
            // Pre-existing errors in task's scope = task needs rewrite
            rewriteTask(ctx, taskDescription, out)
        } else {
            // Errors in other scope = proceed, not our problem
        }
    }
}
```

This is not a rewrite mechanism per se, but a TRIGGER for rewrites. It catches stale tasks BEFORE burning $0.50 on a doomed execute.

**Cost:** Cost of running verify_command (seconds, $0). Rewrite cost depends on which rewrite variant is triggered.

**Trigger:** Before EVERY task (or only for tasks that depend on completed tasks).

**Pros:**
- Catches problems before spending money on execution
- verify_command output is the most reliable signal
- Zero false positives (build errors are real)
- Complements any rewrite variant

**Cons:**
- verify_command may not exist (project must configure it)
- Pre-existing errors from earlier tasks may pollute the signal
- Some tasks CREATE the thing that verify_command tests (chicken-and-egg)
- Can't detect all problems (e.g., wrong approach, not just wrong references)

---

### Variant 7: "Rewrite via Next-Session Continuation" -- Use --resume with rewrite hint

**Mechanism:** Instead of a separate rewrite session, use Claude Code's `--resume` flag to continue the stuck session with a forced rewrite instruction:

```
STOP implementing. The task description is WRONG.

These errors prove it:
{verify_output}

Rewrite the task description to match reality:
1. Read the actual code state
2. Identify what's wrong in the original task
3. Output a corrected task description
4. DO NOT write code -- ONLY output the new task text
```

The resumed session has full context from its previous attempts (what it tried, what failed). This context would be lost in a new session.

**Who rewrites:** Same Claude session that was executing (via resume).

**Cost:** $0.10-0.30 (resume is cheaper than new session due to cached context).

**Trigger:** After stuck detection.

**Pros:**
- Claude already has context from its failed attempts
- No need to pass verify output / JSONL -- Claude saw the errors firsthand
- Resume is cheaper than new session (prompt caching)
- Natural flow: "you failed, now analyze why and rewrite the task"

**Cons:**
- Claude may resist rewriting (it was in "execute" mode, switching to "analyze" mode is jarring)
- The resumed session may try to fix the code instead of rewriting the task
- Context window may be nearly full after many failed attempts
- `--resume` requires session ID tracking (already exists in runner.go)

**Risk mitigation:** Strict prompt with "DO NOT WRITE CODE" guardrails. Add `--max-turns 3` to prevent runaway. Check output: if no task rewrite detected, discard and escalate.

---

### Variant 8: "Human-Assisted Rewrite" -- Ask the human what's wrong

**Mechanism:** At the emergency gate (task stuck), add a new action "Rewrite" that asks the human for guidance:

```
Task "Implement Prisma connection" stuck after 5 attempts.

verify_command errors:
  Error: prisma.createClient is not a function

Options:
  [s] Skip task + cascade
  [q] Quit
  [r] Retry (same task)
  [w] Rewrite: describe what needs to change
      > Use PrismaClient constructor with adapter pattern, Prisma 7.5+ API
```

The human's guidance is passed to a rewrite session (Variant 2 or 4) as additional context.

**Cost:** Human time + $0.02-0.50 (depending on rewrite variant used).

**Trigger:** At emergency gate when task stuck.

**Pros:**
- Human knows the actual intent better than any LLM
- Minimal hallucination risk (human guides the rewrite)
- Integrates naturally with existing gate system
- Human can also say "skip" if the task is genuinely impossible

**Cons:**
- Blocks on human input (breaks non-interactive mode)
- Human may not know the technical fix
- Adds friction to the workflow

**Non-interactive fallback:** In non-interactive mode, use Variant 1 or 2 instead.

---

## Level 1 Comparison Matrix

| # | Variant | Cost | Latency | Reliability | Complexity | Best for |
|---|---------|------|---------|-------------|------------|----------|
| 1 | Error Injection | $0 | 0s | LOW | ~30 lines | Stale references, simple errors |
| 2 | Haiku Rewrite | $0.02-0.10 | 5-10s | MEDIUM | ~80 lines | Moderate rewrites, wrong API names |
| 3 | Task Amendment (NOTE) | $0-0.02 | 0-5s | LOW-MEDIUM | ~50 lines | Supplementary context, non-destructive |
| 4 | Scoped Rewrite (Opus) | $0.20-0.50 | 30-60s | HIGH | ~120 lines | Complex mismatches, need code reading |
| 5 | Transcript Diff | $0-0.02 | 5s | MEDIUM-HIGH | ~200 lines | When executor found the answer but couldn't use it |
| 6 | Pre-Execute Check | $0 | 2-5s | MEDIUM | ~60 lines | Proactive detection, complements any variant |
| 7 | Resume Rewrite | $0.10-0.30 | 15-30s | MEDIUM | ~40 lines | Context-rich rewrites, leverages session history |
| 8 | Human-Assisted | $0.02-0.50 | Human | HIGHEST | ~60 lines | Interactive mode, complex architectural issues |

---

## Recommended Level 1 Escalation Chain

```
Step 0: Pre-Execute Readiness Check (Variant 6)
  verify_command before execute. If errors match task scope --> Step 1.
  Cost: $0. Always runs.

Step 1: Error Injection (Variant 1)
  Append verify errors + "task may be wrong" to execute prompt.
  Cost: $0. Up to 2 retries.

Step 2: Task Amendment (Variant 3)
  If Step 1 failed: append structured NOTE with errors to task in sprint-tasks.md.
  Cost: $0-0.02. 1 attempt.

Step 3: Haiku Micro-Rewrite (Variant 2)
  If Step 2 failed: Haiku rewrites task description.
  Cost: $0.05. 1 attempt.

Step 4: Escalate to Level 2 (Plan Regeneration)
  OR: Scoped Rewrite (Variant 4) if budget allows.
  OR: Human Rewrite (Variant 8) if interactive mode.
```

Total Level 1 budget per task: $0-0.15 before escalation to Level 2.
Maximum retries before escalation: original stuck threshold + 2 (error injection) + 1 (amendment) + 1 (Haiku rewrite) = ~8-10 total iterations.

---

## Level 2: Plan Regeneration -- The 6 Variants

---

### Variant A: "Tail Replan" -- Regenerate all remaining waves

**When to trigger:**
- Level 1 rewrite failed for a task AND 1+ more tasks in same epic
- >50% of wave tasks skipped/stuck
- 2 consecutive waves with >30% failure rate
- Manual trigger via human gate

**Scope:** ALL remaining waves (completed waves untouched).

**Context for the regenerator:**
1. Original epic-plan.md
2. Completed epics + their summaries (what was actually built)
3. verify_command output from ALL failed tasks
4. LEARNINGS.md (as supplementary, not primary signal)
5. Git diff since plan start (actual code state)
6. List of failed/skipped tasks with their error summaries

**How:**
```
You are a plan regenerator. The original plan partially failed.

COMPLETED WORK:
{completed_epics_with_summaries}

FAILED/SKIPPED TASKS:
{failed_tasks_with_verify_errors}

ORIGINAL REMAINING PLAN:
{remaining_epic_plan}

ACTUAL CODE STATE (git diff summary):
{git_diff_summary}

Regenerate the remaining epics and their tasks.
Rules:
- Do NOT regenerate completed work
- Adjust dependencies based on what was actually built
- Fix any outdated API references based on actual code
- If a failed task's intent is still needed, include it with corrected approach
- Output in the same epic-plan.md format
```

**Handling partially done tasks:**
- If task has dirty files: commit them first (ralph auto-commit), then include "continue from partial implementation" in the new task
- If task has commits but not all AC met: include as "partially completed, extend to cover remaining AC"

**Cost:** $0.50-2.00 (full plan generation session).

**Pros:**
- Clean slate for remaining work
- Can restructure dependencies based on actual outcomes
- Most comprehensive recovery

**Cons:**
- Expensive (full planning session)
- May change task ordering, breaking expectations
- Partially completed work may be wasted if new plan takes different approach
- Complex implementation (wave loop restructure, DAG recalculation)

---

### Variant B: "Epic-Scoped Replan" -- Regenerate only the current epic's remaining tasks

**When to trigger:**
- 2+ tasks in current epic stuck after Level 1 rewrite
- >50% of current epic's tasks failed

**Scope:** Only remaining tasks of the CURRENT epic. Other epics untouched.

**Difference from Variant A:** Much smaller scope. Doesn't touch the epic-plan structure, dependencies, or other epics. Only regenerates the task list for one epic.

**How:**
```
Regenerate the task list for epic "{epicID}".

EPIC DESCRIPTION (from epic-plan):
{epic_body}

COMPLETED TASKS:
{completed_tasks_from_sprint_tasks}

FAILED TASKS WITH ERRORS:
{failed_tasks_with_errors}

ACTUAL CODE STATE (files created/modified by this epic):
{git_diff_for_epic}

Generate new tasks to complete the epic's goals.
Preserve completed tasks. Replace failed tasks with corrected versions.
```

**Cost:** $0.20-0.50 (smaller scope = shorter session).

**Pros:**
- Cheaper and faster than full tail replan
- Lower risk (doesn't affect other epics)
- Can run mid-wave without restructuring the wave loop
- Fits naturally into existing flow (just replace sprint-tasks-{epicID}.md)

**Cons:**
- May not catch cross-epic dependency problems
- If the epic itself is fundamentally flawed, intra-epic replan won't help
- Still needs careful handling of completed tasks

**Implementation:** Replace the epic's sprint-tasks file and re-run `runner.Run` for that epic. No wave loop changes needed.

---

### Variant C: "Dependency-Aware Cascade Replan" -- Replan failed epic + all dependents

**When to trigger:**
- An epic is skipped (all its tasks stuck/failed)
- The epic has downstream dependents in the DAG

**Scope:** The failed epic + all transitively dependent epics.

**Difference from Variant A:** Only replans the affected subgraph, not all remaining waves. If epic-auth fails and epic-api depends on it but epic-frontend doesn't, only replan auth + api.

**How:**
1. Compute affected set: BFS from failed epic through DAG
2. For each affected epic: regenerate tasks considering what the failed epic was SUPPOSED to deliver
3. Key question: does the regenerator try to MERGE the failed epic into dependent epics? Or does it regenerate the failed epic too?

**Option C1: Regenerate failed epic + dependents separately**
- Failed epic gets new tasks (corrected approach)
- Dependent epics get tasks adjusted for the new approach

**Option C2: Merge failed epic's remaining work into the first dependent**
- If auth failed to build middleware, and api needs middleware: add "build middleware" as first task of api epic
- Eliminates the failed epic from the plan

**Cost:** $0.30-1.00 (depends on subgraph size).

**Pros:**
- Surgical: only replans what's actually affected
- Preserves unaffected epics (lower risk)
- Natural fit with DAG-based cascade skip (F-1)

**Cons:**
- More complex than full tail replan (subgraph extraction)
- Dependency analysis may miss implicit dependencies (shared files, etc.)
- Two options (C1/C2) add design complexity

---

### Variant D: "Incremental Task Insertion" -- Don't regenerate, just insert missing pieces

**When to trigger:**
- 1-2 tasks stuck, but most epic tasks succeeding
- Stuck tasks have clear "missing prerequisite" patterns

**Scope:** Insert 1-3 new tasks into the existing plan. No regeneration.

**This is the Missing Rung Detector from v1, reframed:**

Instead of regenerating anything, analyze what's missing and insert it:
1. Task 5 stuck because function `validate()` doesn't exist
2. Insert Task 4.5: "Create validate() function in validators.go"
3. Task 5 retries with the prerequisite now available

**How to detect what's missing:**
- verify_command: "undefined: validate" --> function missing
- JSONL: Claude tried to import X, got "module not found" --> module missing
- JSONL: Claude tried to call X.Y(), got "Y is not a function" --> API mismatch

**Cost:** $0.05-0.20 (short session to formulate the insertion task).

**Pros:**
- Minimal disruption to existing plan
- No regeneration risk (existing tasks unchanged)
- Natural complement to Level 1 rewrites
- Cheapest Level 2 option

**Cons:**
- Only works for "missing prerequisite" failures
- Won't fix fundamentally flawed plans
- Inserted tasks may themselves need prerequisites (turtle problem)
- Max 1 insertion level deep (if inserted task also fails --> full replan)

---

### Variant E: "Plan Validation Gate" -- Validate plan against code state, replan only if invalid

**When to trigger:**
- After each wave completes (proactive, not reactive)
- Before starting a wave that depends on a partially-failed wave

**Scope:** Validation check on remaining plan. Replan only if validation fails.

**Two-phase approach:**
1. **Validate** ($0): Algorithmic check -- do remaining tasks reference files/functions that exist? Does the dependency graph still make sense?
2. **Replan** ($0.50+): Only if validation fails, invoke actual plan regeneration (Variant A or B).

**Validation checks:**
- For each remaining task: parse file references, check `os.Stat`
- For each dependency edge: check if upstream epic's expected outputs actually exist
- For each task with API references: check if APIs exist in codebase
- Cost/velocity trajectory: are we on track or spiraling?

**Cost:** $0 for validation pass (most waves). $0.50+ only on validation failure.

**Pros:**
- Zero cost in happy path
- Prevents unnecessary replanning (if plan is still valid, don't touch it)
- Catches problems proactively (before execution fails)
- Validation results are useful diagnostic output even without replan

**Cons:**
- Validation may miss semantic problems (correct files exist but wrong behavior)
- Regex-based reference extraction is fragile
- False positives may trigger unnecessary replans

---

### Variant F: "Human-Triggered Full Replan" -- R/S/A/P menu with Replan option

**When to trigger:**
- At wave failure gate (interactive mode)
- Human selects [P] Replan

**Scope:** Human decides scope:
- [P1] Replan current epic only (Variant B)
- [P2] Replan remaining waves (Variant A)

**How:**
```
Wave 3 failed. 4/6 epics skipped due to cascade.

Options:
  [R] Retry wave
  [S] Skip wave, continue to next
  [A] Abort run
  [P] Replan remaining waves
      Choose scope:
        [1] Current epic only
        [2] All remaining waves
```

**Non-interactive fallback:**
- Auto-replan with Variant B (epic-scoped) if <30% of remaining plan affected
- Auto-replan with Variant A (tail replan) if >30% affected
- Threshold configurable: `plan_auto_replan_threshold: 0.3`

**Cost:** Depends on scope chosen.

**Pros:**
- Human makes the critical "replan vs skip vs abort" decision
- Integrates naturally with existing R/S/A gate
- Non-interactive fallback enables autonomous operation

**Cons:**
- Blocks on human in interactive mode
- Human may not make optimal decision
- Adds complexity to gate menu

---

## Level 2 Comparison Matrix

| # | Variant | Trigger | Scope | Cost | Complexity | Best for |
|---|---------|---------|-------|------|------------|----------|
| A | Tail Replan | >50% wave failed | All remaining | $0.50-2.00 | ~200 lines | Plan-level problems |
| B | Epic Replan | 2+ tasks stuck in epic | Current epic | $0.20-0.50 | ~120 lines | Epic-level problems |
| C | Cascade Replan | Epic skipped + has deps | Failed + dependents | $0.30-1.00 | ~180 lines | Dependency chain breaks |
| D | Task Insertion | Missing prerequisite | 1-3 new tasks | $0.05-0.20 | ~100 lines | Missing pieces |
| E | Validation Gate | After wave (proactive) | Validate, replan if needed | $0-0.50 | ~150 lines | Proactive prevention |
| F | Human-Triggered | At gate | Human chooses | Varies | ~60 lines | Interactive mode |

---

## Recommended Level 2 Escalation Chain

```
Trigger 1: Task stuck after Level 1 exhausted
  --> Variant D (Task Insertion) if "missing prerequisite" detected
  --> Variant B (Epic Replan) if broader epic problem

Trigger 2: >50% of wave skipped/failed
  --> Variant E (Validation Gate) first: is remaining plan still valid?
  --> If invalid: Variant A (Tail Replan) in non-interactive
  --> If invalid: Variant F (Human choice) in interactive

Trigger 3: Epic skipped with downstream dependents
  --> Variant C (Cascade Replan) for affected subgraph
  --> OR: Variant A if >50% of remaining plan affected
```

---

## Cross-Cutting Concerns

### Preventing Infinite Loops

Every rewrite/replan has a **replan counter** per entity:
- Per task: `rewrite_count` (max 2 rewrites, then skip)
- Per epic: `replan_count` (max 1 replan, then skip)
- Per run: `total_replans` (max 3, then abort or proceed as-is)

Stored in EpicState (for interleaved) or `.ralph/replan-state.json` (for standalone).

### Rollback on Worse Outcome

Before any rewrite/replan:
1. Snapshot current sprint-tasks file
2. Apply rewrite/replan
3. Execute 1 task
4. If task stuck again AND verify_command errors increased --> rollback to snapshot

For Level 2 replans: snapshot entire plan state. Rollback = restore all sprint-tasks files.

### Budget Controls

New config field: `replan_budget_max_usd` (default: 10% of `budget_max_usd`).
Replan sessions consume replan budget, not execution budget.
If replan budget exhausted --> no more replans, proceed with skip/cascade.

### Metrics

New fields in RunMetrics:
```go
type ReplanEvent struct {
    Level     int       // 0, 1, 2
    Variant   string    // "error_injection", "haiku_rewrite", "tail_replan", etc.
    TaskHash  string    // which task triggered it
    CostUSD   float64
    Success   bool      // did the rewritten/replanned task succeed?
    Timestamp time.Time
}
```

### verify_command as Foundation

verify_command is THE critical signal for all variants. Without it, we're operating blind.

**verify_command requirements:**
- Must be fast (<30 seconds)
- Must produce parseable error output
- Must be idempotent (running twice = same result)
- Must be configured per-project in `.ralph.yaml`:
  ```yaml
  verify_command: "go test ./... 2>&1 | head -50"
  # or: "npm test 2>&1 | tail -30"
  # or: "make check"
  ```

**If verify_command not configured:**
- Layer 0 (reference patching): still works (file existence checks)
- Level 1: falls back to JSONL-based error extraction (Variant 5)
- Level 2: uses task failure counts only (no error content)

---

## Implementation Priority Recommendation

### Phase 1: Minimal viable replan (3-5 days, ~150 lines)

1. **Variant 6** (Pre-Execute Readiness Check) -- file existence check before each task
2. **Variant 1** (Error Injection) -- append verify errors to execute prompt
3. **Variant 3** (Task Amendment) -- append NOTE to stuck task in sprint-tasks.md
4. **Variant F** (Human gate) -- add [P] to wave failure menu (interactive only)

All of these are low-risk, low-cost, and don't require complex infrastructure. They solve 60-70% of "stale task" problems.

### Phase 2: Automated rewrites (5-7 days, ~250 lines)

5. **Variant 2** (Haiku Micro-Rewrite) -- cheap LLM rewrite for remaining cases
6. **Variant D** (Task Insertion) -- insert missing prerequisites
7. **Variant B** (Epic Replan) -- regenerate epic tasks when multiple stuck

### Phase 3: Full replan system (7-10 days, ~300 lines)

8. **Variant E** (Validation Gate) -- proactive post-wave validation
9. **Variant A** (Tail Replan) -- full remaining plan regeneration
10. **Variant C** (Cascade Replan) -- dependency-aware subgraph replan

### Defer indefinitely

- **Variant 4** (Scoped Rewrite with Opus) -- too expensive per-task, Haiku usually sufficient
- **Variant 5** (Transcript Diff from JSONL) -- high implementation complexity, marginal benefit over Haiku rewrite
- **Variant 7** (Resume Rewrite) -- unreliable (Claude resists mode switching)

---

## The "Do-Nothing" Baseline for Comparison

Without ANY replan capability, ralph already has:
- Stuck detection + feedback injection (current)
- Emergency gates (skip/quit/retry)
- Cascade skip via DAG (Foundation F-1, pending)
- Budget gates

Expected waste per stuck task: $2-5 (MaxIterations * $0.50/execute).
Expected waste per cascade: $5-15 (all dependent tasks also burn budget).

**With Phase 1 only (Variants 1+3+6):** Expected savings of 40-60% on stuck tasks. $0 additional cost.
**With Phase 1+2 (add Variants 2+B+D):** Expected savings of 70-85%. $0.05-0.50 per replan.
**With Phase 1+2+3 (full system):** Expected savings of 85-95%. $0.50-2.00 for rare full replans.

---

## Open Questions for Owner

1. **Variant 1 vs 3:** Should error context go into append-system-prompt (disappears between sessions) or into sprint-tasks.md (persists)? Or both?

2. **Haiku availability:** Is Haiku-class model acceptable for rewrites? Or must all sessions use the same model?

3. **verify_command priority:** Should we implement verify_command (F-2 from Foundation) BEFORE the replan system? It's the most reliable signal and all variants benefit from it.

4. **JSONL access:** Should ralph read Claude Code JSONL transcripts for error extraction (Variant 5)? This creates a dependency on Claude Code's internal format.

5. **Replan budget:** Should replan have its own budget cap, or share the execution budget?

6. **Silent vs. logged:** Should rewrites be silent (just happen) or logged prominently (user sees "REWRITING TASK: ...")?
