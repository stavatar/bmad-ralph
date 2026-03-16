# Plan Package Comprehensive Analysis (plan/)

## Overview
The `plan/` package orchestrates autonomous sprint planning via Claude sessions, with support for both single-phase and two-phase (epic-based) generation workflows. It handles plan generation, review loops with automatic retry, and per-epic task synthesis with parallel execution.

---

## File Structure & Purposes

### Core Orchestration

#### plan.go (1207 lines)
**Entry point and main orchestration.**

**Key types:**
- `PlanInput` — input document with semantic role (requirements, technical_context, etc.)
- `PlanOpts` — configuration for a plan run (inputs, mode, stack, merge/no-review flags, max retries)
- `templateData` — template context for single-phase generation
- `epicTasksData` — template context for per-epic task generation

**Key constants:**
- `MaxConcurrency = 3` — parallel workers for Phase 2
- `FRThreshold = 50` — FR count above which auto mode switches to two-phase

**Main functions:**
- `Run(ctx, cfg, opts) error` — primary entry point
  - Detects mode (auto/bmad/single)
  - Counts FRs in auto mode; if > FRThreshold, delegates to `runTwoPhase()`
  - Stages input files to clean temp dir (prevents Claude from discovering CLAUDE.md, .claude/)
  - Generates plan via `GeneratePrompt()` → `runGenerate()` session
  - Review loop (if !opts.NoReview): calls `runReview()`, filters actionable issues (CRITICAL/HIGH/MEDIUM), retries with feedback
  - Auto-accepts after MaxRetries exhausted (no gate prompt)
  - Merges (if requested) and writes atomically

- `runTwoPhase(ctx, cfg, opts, outputPath) error` — two-phase epic-based planning
  - **Phase 1:** Generates epic_plan.md → review loop → parse → toposort by dependencies
  - **Phase 2:** Wave-by-wave per-epic task generation via `generateWaved()` → cross-review → retry loop
  - Saves intermediate files (epic-plan.md, epic-N-{id}.md) for crash recovery
  - Auto-retries schema validation if Claude produces 0 epics

- `generateWaved(ctx, cfg, pw, waves, epicByID, epicBodies, epicNumber, stack, workDir, outputDir) (map[string]string, error)`
  - Executes wave-by-wave (epics in same wave run in parallel)
  - Injects dependency context from completed waves into subsequent waves
  - Calls `generateEpicTasks()` (worker pool) for each wave
  - Detects zero-task epics (indicates Claude went conversational)

- `generateEpicTasks(ctx, cfg, tasks, feedback, workDir) (map[string]string, error)` — parallel epic generation
  - Uses `RunPool()` with MaxConcurrency workers
  - Each worker calls `runGenerate()` for its epic

- `runGenerate(ctx, cfg, prompt, feedback, workDir) (string, error)` — single Claude session
  - Merges planSystemPrompt + feedback into AppendSystemPrompt
  - Runs with OutputJSON=true, DangerouslySkipPermissions=true, DisableSlashCommands=true
  - Parses session.RawResult via session.ParseResult()

- `execReview(ctx, cfg, prompt, workDir) (string, error)` — review session
  - Returns "" on OK (response starts with "OK"), else returns trimmed output

- `filterActionableIssues(issues) string` — keeps only [CRITICAL], [HIGH], [MEDIUM] from review output

**Prompt generation (2-stage assembly: template → string replacement):**
- `GeneratePrompt()` — single-phase plan prompt
- `GenerateEpicPlanPrompt()` — Phase 1 epic plan prompt
- `GenerateEpicTasksPrompt()` — Phase 2 per-epic task prompt
- `GenerateReviewPrompt()` — single-phase review prompt
- `GenerateEpicReviewPrompt()` — Phase 1 epic plan review
- `GenerateMultiFileReviewPrompt()` — Phase 2 cross-epic review

**Helper functions:**
- `stageInputFiles()` — copies inputs to clean temp dir, sets AbsPath
- `writeAtomic()` — temp file + rename (atomic write)

---

### State & Persistence

#### state.go (82 lines)
**Epic execution state for crash recovery.**

**Types:**
- `EpicState` — persisted state of epic execution (JSON)
  - `Version`, `CurrentEpic`, `Wave`, `Completed[]`, `Status`

**Functions:**
- `SaveState(path, state)` — writes EpicState as indented JSON via writeAtomic()
- `LoadState(path)` — reads & parses JSON; returns os.ErrNotExist if missing, ErrCorruptedState if invalid
- `ScanEpicProgress(dir, epicIDs)` — reads sprint-tasks-{id}.md files, determines which epics are complete (all tasks [x]), returns currentEpic and completed list

---

### DAG & Dependency Management

#### dag.go (96 lines)
**Topological sort for epic dependency ordering.**

**Types:**
- `DAG` — directed acyclic graph
  - `Nodes[]` — epic IDs
  - `DependsOn map[epicID][]preqIDs` — dependencies

**Functions:**
- `TopoSort(dag DAG) ([][]string, error)` — Kahn's algorithm with wave grouping
  - Groups nodes into waves (nodes within wave have no cross-dependencies)
  - Returns `[][]string` (waves of epic IDs)
  - Validates all dependencies reference known nodes
  - Deduplicates dependencies
  - Detects cycles → ErrCycleDetected

---

#### epic.go (157 lines)
**Epic plan parsing and extraction.**

**Types:**
- `EpicPlan` — parsed YAML structure
  - `Epics[]EpicEntry`
- `EpicEntry` — single epic
  - `ID`, `Title`, `DependsOn[]`, `SharedFiles[]`

**Functions:**
- `ParseEpicPlan(content []byte) (*EpicPlan, DAG, error)` — parses YAML
  - Strips markdown code fences (```yaml...```)
  - yaml.v3 #395 guard: probes with map[string]any first
  - Validates epic ID format ([a-z0-9-]+)
  - Checks for duplicate IDs
  - Builds DAG from dependencies
  - Returns (plan, dag, error)

- `ExtractEpicBodies(content) map[string]string` — extracts per-epic markdown sections
  - Skips YAML front matter (---...---)
  - Splits by `## {id}: {title}` headers
  - Returns map[epicID → full markdown body]

- `stripCodeFence(content []byte) []byte` — handles Claude's output wrapping
  - Removes ```yaml or ``` lines
  - Extracts YAML from front matter (---...---)
  - Returns raw YAML

**Sentinels:**
- `ErrInvalidEpicID` — epic ID format violation
- `ErrDuplicateEpicID` — duplicate epic ID

---

### Worker Pool

#### pool.go (73 lines)
**Parallel task execution with semaphore-based concurrency control.**

**Types:**
- `SessionFunc` — function signature for per-epic work
  - `func(ctx, epicID, prompt) ([]byte, error)`
- `EpicTask` — work unit
  - `ID`, `Prompt`, `OutputPath`
- `Result` — outcome
  - `EpicID`, `Output`, `Err`

**Functions:**
- `RunPool(ctx, tasks, fn, maxWorkers) ([]Result, error)` — semaphore-based concurrency
  - Uses buffered chan struct{} (size = maxWorkers) as semaphore
  - Checks context before acquiring semaphore (cancel-first)
  - Collects results via unbuffered resultCh
  - Returns partial results if context cancelled with pool error
  - Task errors don't stop other tasks

---

### FR Counting & Stack Support

#### count.go (13 lines)
**Functional requirement (FR) reference detection.**

**Functions:**
- `CountFRs(content []byte) int` — counts FR references
  - Pattern: `^[\s\-*]*FR[-.]?\d+` (case-insensitive, multiline)
  - Used to detect two-phase threshold in auto mode

#### stack.go (517 lines)
**Stack-specific hints (examples, terminology, contracts) for multi-language prompts.**

**Types:**
- `StackHints` — stack-specific prompt data
  - `Name`, `ModuleTerm`, `ContractExample`, `ContractTemplate`, `ExamplesSection`, `ReviewExample`
- `StackMarker` — file-to-stack mapping (go.mod → go, etc.)

**Functions:**
- `LookupStackHints(stack) *StackHints` — returns stack-specific hints or nil
  - Supports: go, typescript, python, java, rust
- Stack hint generators: `goHints()`, `typescriptHints()`, `pythonHints()`, `javaHints()`, `rustHints()`

**Examples:** Each stack has stack-specific WRONG vs CORRECT task examples and review issue examples (uses language/framework-specific terminology).

---

### Merge & Deduplication

#### merge.go (79 lines)
**Incremental plan merging (for replan/update scenarios).**

**Functions:**
- `MergeInto(existing, generated []byte) ([]byte, error)` — pure function
  - Extracts story headers from existing (## Story N.N)
  - Splits generated into sections
  - Deduplicates: keeps existing, appends only new stories
  - Order: existing first, then new
  - Returns merged []byte

- `splitBySections(content) []string` — splits by ## Story headers

---

### Size Checking

#### size.go (19 lines)
**Input size validation.**

**Constants:**
- `MaxInputBytes = 100_000` — warning threshold

**Functions:**
- `CheckSize(inputs) (warn, msg)` — checks total input size; warns if > 100KB

---

## Prompt Templates

All prompts use **2-stage assembly: text/template (stage 1) → strings.ReplaceAll (stage 2)**.

### plan.md
**Single-phase plan generation prompt.**

**Template context:**
- `.Inputs[]` — input documents with roles
- `.OutputPath` — where to write output
- `.Merge`, `.Replan` — mode flags
- `.CompletedTasks` — replan completed tasks
- `.StackHints` — stack-specific hints (if any)

**Key sections:**
- Input documents (with AbsPath for Claude to read OR __CONTENT_N__ placeholders)
- Critical Rules (≤3 files/task, tests with implementation, memory isolation, dependency contracts)
- Session Isolation Model (SWE-Bench baselines)
- Task Format (- [ ] with source: field, [GATE]/[SETUP] tags)
- Examples (WRONG vs CORRECT, stack-aware if StackHints present)
- Pre-Generation Analysis (think-through, don't output)
- Hydra Detection & Anti-Patterns tables
- Output format (raw sprint-tasks.md)

**Stage 2 replacements:**
- `__CONTENT_N__` → input file content (if not AbsPath)
- `__EXISTING__` → existing sprint-tasks.md (if merge mode)
- `__COMPLETED_TASKS__` → completed tasks text (if replan mode)

---

### review.md
**Plan review prompt (single-phase and multi-file modes).**

**Template context:**
- `.Inputs[]` — original input documents
- `.Plan` → `__PLAN__` (single-phase)
- `.MultiFile`, `.EpicPlans[]` → `__EPIC_PLAN_N__` (multi-file cross-review)
- `.StackHints` — stack-specific review examples

**Review checklist:**
1. FR Coverage
2. Granularity (≤3 files, ≤3 ACs, bundle detection, vagueness)
3. Source References
4. SETUP/GATE tasks
5. No Duplication
6. Task Ordering
7. Task Independence
8. Task Completeness
9-11. (Multi-file specific) Cross-epic dependency, shared files, no duplicate work

**Response format:** "OK" or "ISSUES:" with [CRITICAL]/[HIGH]/[MEDIUM]/[LOW] tags.

---

### epic-plan.md
**Phase 1: Epic plan generation prompt (two-phase mode).**

**Output schema:**
- YAML frontmatter: `---\nepics:\n  - {id, title, depends_on, shared_files}\n---`
- Markdown sections: `## {id}: {title}`

**Constraints:**
- EXACTLY one top-level YAML key: `epics:`
- No other YAML keys
- Epic ID format: `[a-z0-9-]+` (lowercase alphanumeric + hyphens)
- No ```yaml code fences
- Each section includes: functionality, files/modules, architectural decisions, boundaries

**Rules:**
- MVP-first ordering (walking skeleton first)
- Granularity: 5-15 tasks per epic (1-3 sprints)
- Minimize cross-epic dependencies
- Identify shared files
- No circular dependencies
- Self-contained epics (no "and" connecting unrelated work)

---

### epic-tasks.md
**Phase 2: Per-epic task generation prompt (two-phase mode).**

**Template context:**
- `.EpicTitle` — epic title
- `__EPIC_BODY__` — full markdown section from epic-plan.md
- `__DEPS_CONTEXT__` — completed epics' task output
- `.SharedFiles[]` — files shared with other epics
- `.StackHints` — stack-specific hints

**Output schema:**
- Raw task lines ONLY: `- [ ] description\n  source: filename#AC-ID`
- No headers, preambles, or explanations

**Rules:**
- ≤3 files per task
- Unit tests WITH implementation (never separate test tasks)
- Memory isolation (each task is a fresh Claude session)
- Self-contained descriptions (file paths, function names)
- 5-15 tasks per epic
- Order matters (foundational first)

---

### epic-review.md
**Phase 1 epic plan review prompt (two-phase mode).**

**Review checklist:**
1. MVP-First Ordering (first wave = end-to-end working version)
2. FR Coverage
3. Epic Granularity (5-15 tasks per epic)
4. No Single-Task Epics
5. Dependency Minimization
6. No Circular Dependencies
7. Shared Files Identification
8. Self-Contained Epics
9. Epic ID Format ([a-z0-9-]+)
10. YAML Schema Compliance
11. Description Quality

**Response:** "OK" or "ISSUES:" with severity tags.

---

## Flow: Run() Method

### Single-Phase (default or mode="single")
```
Run()
  ├─ AutoDetect: CountFRs() → if > 50 FRThreshold → runTwoPhase()
  ├─ stageInputFiles() → clean temp dir
  ├─ GeneratePrompt() → template + replacements
  ├─ GENERATE: runGenerate() → Claude session
  ├─ REVIEW LOOP (if !NoReview, up to MaxRetries):
  │   ├─ runReview() → execReview() → issues text
  │   ├─ filterActionableIssues() → CRITICAL/HIGH/MEDIUM only
  │   ├─ IF issues: runGenerate(prompt, issues) with feedback injected
  │   └─ IF maxRetries exhausted: final review, auto-accept (no gate)
  ├─ Prepend CompletedTasks (replan mode)
  ├─ MergeInto() (merge mode)
  └─ writeAtomic(outputPath)
```

### Two-Phase (auto mode with FR > 50, or mode="bmad")
```
runTwoPhase()
  ├─ PHASE 1: Epic Plan Generation
  │   ├─ stageInputFiles()
  │   ├─ GenerateEpicPlanPrompt()
  │   ├─ runGenerate() → epic_plan.md (YAML + markdown)
  │   ├─ saveEpicPlan() → epic-plan.md file
  │   ├─ REVIEW LOOP (if !NoReview, up to MaxRetries):
  │   │   ├─ runEpicPlanReview() → execReview()
  │   │   ├─ filterActionableIssues()
  │   │   └─ runGenerate(prompt, issues) with feedback
  │   ├─ ParseEpicPlan() → epic list + DAG
  │   ├─ TopoSort(dag) → waves (independent epics per wave)
  │   └─ ExtractEpicBodies()
  │
  ├─ PHASE 2: Wave-by-Wave Per-Epic Task Generation
  │   ├─ generateWaved() loops by wave:
  │   │   ├─ For each epic in wave:
  │   │   │   ├─ Collect dependency context from completed epics
  │   │   │   ├─ GenerateEpicTasksPrompt(epicTitle, body, depsCtx, sharedFiles)
  │   │   │   └─ Build EpicTask{ID, Prompt, OutputPath}
  │   │   ├─ generateEpicTasks() via RunPool() with MaxConcurrency=3 workers
  │   │   ├─ Detect zero-task epics (error if found)
  │   │   └─ writeAtomic() per epic immediately (crash recovery)
  │   │
  │   ├─ CROSS-REVIEW LOOP (if !NoReview, up to MaxRetries):
  │   │   ├─ runCrossReview() → execReview() on all epicPlans
  │   │   ├─ filterActionableIssues()
  │   │   ├─ fixCrossIssues() → single Claude session patches all affected epics
  │   │   └─ Parse fixed plans by === EPIC: {id} === markers
  │   │
  │   └─ writeAtomic() final versions
```

---

## System Prompt Isolation

**planSystemPrompt** (single-line to avoid Windows newline issues):
- Output ONLY structured content (YAML, markdown)
- NEVER conversational text
- Read ONLY files explicitly mentioned
- NEVER explore filesystem or read CLAUDE.md/.claude/
- NEVER run workflows/skills/subagents
- If in doubt, produce structured output — never ask for clarification

When feedback is injected for retry:
```
sysPrompt = planSystemPrompt + "\n\n## Reviewer Feedback (fix these issues)\n\n" + feedback
```

---

## Constants & Configuration

| Name | Value | Purpose |
|------|-------|---------|
| `MaxConcurrency` | 3 | Phase 2 parallel workers |
| `FRThreshold` | 50 | FR count to trigger two-phase |
| `MaxInputBytes` | 100,000 | Size warning threshold |
| `MaxRetries` | 3 (default) | Review loop retry limit |
| `maxParseRetries` | 2 | Schema validation retries |

---

## Error Handling

**Sentinel errors:**
- `ErrCycleDetected` — circular epic dependencies
- `ErrUnknownDependency` — epic depends on non-existent epic ID
- `ErrInvalidEpicID` — epic ID format violation
- `ErrDuplicateEpicID` — duplicate epic ID
- `ErrCorruptedState` — epic state JSON parse failure

**Wrapped errors pattern:** `fmt.Errorf("plan: <operation>: %w", err)`

---

## Testing Coverage

- **plan_test.go** (27.9 KB) — unit tests for prompt generation, filtering, merging
- **plan_integration_test.go** (8.4 KB) — integration tests
- **epic_test.go** (4.5 KB) — epic parsing, body extraction
- **dag_test.go** (3.0 KB) — toposort, cycle detection
- **state_test.go** (6.0 KB) — state save/load, progress scanning
- **pool_test.go** (4.6 KB) — worker pool, concurrency
- **merge_test.go** (3.4 KB) — merge deduplication
- **count_test.go** (1.3 KB) — FR counting
- **size_test.go** (1.6 KB) — size checking

---

## Key Design Insights

1. **Staged Prompt Assembly:** Template first (structure), then string replacement (content). Enables stack-aware customization.

2. **Atomic Writes:** All file writes use temp + rename to prevent partial overwrites.

3. **Stage Input Files:** Prevents Claude from discovering project context (CLAUDE.md, .claude/, BMM workflows).

4. **Auto-Accept After Retries:** No gate prompt after MaxRetries; system automatically accepts the best plan.

5. **Wave-Based Execution:** Two-phase mode generates epics in dependency waves. Within a wave, epics run in parallel (MaxConcurrency=3).

6. **Dependency Context Injection:** Each wave's completed epic tasks are injected into subsequent waves' prompts.

7. **Cross-Review Fixing:** Phase 2 cross-review issues are fixed via single-session patch (cheaper than regenerating all epics).

8. **Zero-Task Detection:** Phase 2 detects when Claude goes conversational (zero tasks) and fails fast.

9. **Memory Isolation:** Each Claude session is independent. Tasks must declare inline contracts for cross-task dependencies.

10. **Stack Awareness:** Prompts are customized per-language (go, typescript, python, java, rust) with language-specific examples and terminology.
