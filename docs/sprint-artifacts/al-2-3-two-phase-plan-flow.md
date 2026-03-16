# Story AL-2.3: Two-Phase Plan Flow

Status: ready-for-dev

## Story

As a разработчик,
I want чтобы `ralph plan` в режиме `auto` с >50 FR автоматически переключался на двухфазный режим,
so that крупные PRD разбивались на управляемые эпики с параллельной генерацией per-epic task файлов.

## Acceptance Criteria

**Given** `plan/plan.go` расширен exported константами:

```go
const (
    MaxConcurrency = 3
    FRThreshold    = 50
)
```

**AC-1:** `plan.Run()` при `mode == "auto"` и `CountFRs(content) > FRThreshold` переключается на двухфазный режим (FR2):
- Phase 1: `session.Execute` с epic-plan prompt -> `epic_plan.md`
- `ParseEpicPlan` -> `TopoSort` -> waves
- Phase 2: `RunPool` per-epic с epic-tasks prompt -> per-epic файлы
- Review session на все per-epic файлы (FR10)

**AC-2:** `plan.Run()` при `mode == "auto"` и `CountFRs(content) <= FRThreshold` использует однофазный режим без изменений — `epic_plan.md` НЕ генерируется, worker pool НЕ запускается (FR3 regression).

**AC-3:** `plan.Run()` при `mode == "bmad"` или `mode == "single"` работает без изменений (FR4 regression).

**AC-4:** Phase 2 per-epic файлы записываются как `sprint-tasks-{epic-id}.md` через `writeAtomic` (FR9).

**AC-5:** Review session в двухфазном режиме получает все per-epic файлы на вход (FR10).

**AC-6:** `plan_integration_test.go` содержит scenario-based тесты через `config.ClaudeCommand` mock:
- `auto_above_threshold` — двухфазный flow: Phase 1 -> parse -> toposort -> Phase 2 -> review
- `auto_below_threshold` — однофазный, без `epic_plan.md` (FR3 regression)
- `bmad_mode` — без изменений (FR4 regression)
- `phase1_failure` — Phase 1 Claude error -> propagate error
- `phase2_partial_failure` — один epic fails -> results contain error

**AC-7:** Constants `MaxConcurrency` и `FRThreshold` — exported в `plan/plan.go` (Enforcement #5).

**And** `go test -race ./plan/... -count=1` проходит.

**And** Risk: high — модифицирует единственный файл с бизнес-логикой, integration test обязателен.

## Tasks / Subtasks

- [ ] Task 1: Add exported constants `MaxConcurrency` and `FRThreshold` to `plan/plan.go` (AC: 7)
  - [ ] Add `const ( MaxConcurrency = 3; FRThreshold = 50 )` block
  - [ ] Add value tests in `plan/plan_test.go` (following existing `Test<Const>_Value` pattern)
- [ ] Task 2: Add `PlanMode` field to `PlanOpts` struct (AC: 1-3)
  - [ ] Add `Mode string` field (values: "auto", "bmad", "single")
  - [ ] Document: empty or "auto" = auto-detect, "bmad"/"single" = pass-through
- [ ] Task 3: Implement two-phase detection in `Run()` (AC: 1-3)
  - [ ] Concatenate all `opts.Inputs[].Content` into single `[]byte`
  - [ ] Call `CountFRs(combined)` when `mode == "auto"` (or empty)
  - [ ] If count > `FRThreshold` -> call `runTwoPhase()`
  - [ ] If count <= `FRThreshold` -> existing single-phase flow unchanged
  - [ ] If mode is "bmad" or "single" -> existing flow unchanged (no CountFRs call)
- [ ] Task 4: Implement `runTwoPhase()` function (AC: 1, 4, 5)
  - [ ] Phase 1: generate epic_plan.md via `runGenerate()` with epic-plan prompt
  - [ ] Parse result: `ParseEpicPlan([]byte(epicPlanContent))`
  - [ ] Topological sort: `TopoSort(dag)` -> waves
  - [ ] Build `[]EpicTask` from waves (flatten, each with epic-tasks prompt)
  - [ ] Phase 2: `RunPool(ctx, tasks, sessionFn, MaxConcurrency)`
  - [ ] Write per-epic files: `writeAtomic(sprint-tasks-{epic-id}.md, result.Output)` for each successful Result
  - [ ] Check for errors in Results — if any epic failed, return aggregated error
  - [ ] Review: assemble all per-epic content, call `runReview()` variant for multi-file
- [ ] Task 5: Add epic-plan and epic-tasks prompt assembly (AC: 1, 4)
  - [ ] Embed `plan/prompts/epic-plan.md` and `plan/prompts/epic-tasks.md` (requires Story AL-2.2)
  - [ ] `GenerateEpicPlanPrompt(inputs []PlanInput) (string, error)` — Phase 1 prompt
  - [ ] `GenerateEpicTaskPrompt(epicEntry EpicEntry, deps []string, sharedFiles []string) (string, error)` — Phase 2 prompt
  - [ ] Two-stage assembly: text/template -> strings.Replace (same pattern as existing)
- [ ] Task 6: Extend review for multi-file mode (AC: 5)
  - [ ] If two-phase: concatenate all per-epic file contents with headers for reviewer
  - [ ] Review prompt uses same `runReview()` pattern but with multi-file content
- [ ] Task 7: Create `plan/plan_integration_test.go` (AC: 6)
  - [ ] `TestRun_AutoAboveThreshold` — mock Claude returns valid epic_plan YAML + per-epic content + "OK" review
  - [ ] `TestRun_AutoBelowThreshold` — 10 FRs, verify single-phase (no epic_plan.md created)
  - [ ] `TestRun_BmadMode` — mode="bmad", verify single-phase regardless of FR count
  - [ ] `TestRun_Phase1Failure` — mock Claude returns error for Phase 1, verify error propagation
  - [ ] `TestRun_Phase2PartialFailure` — mock Claude fails for 1 of 3 epics, verify error reported
- [ ] Task 8: Run `go test -race ./plan/... -count=1` and verify pass

## Dev Notes

### Architecture & Design Decisions

- **AD-4:** Data flow: `CountFRs() -> >50? -> Phase 1 (session.Execute) -> epic_plan.md -> ParseEpicPlan() -> TopoSort() -> Phase 2 (pool.Run per-epic) -> review session -> writeAtomic per-epic files`
- **AD-2:** Worker pool uses functional injection SessionFunc, internal channel collection
- **AD-5:** Orchestrator composition in `plan.Run()` for planning phase; `cmd/ralph/run.go` for execution phase (Story AL-3.2)
- **Enforcement #5:** Constants `MaxConcurrency`, `FRThreshold` exported in `plan/plan.go`
- If `plan.go` exceeds ~300 lines after modification, split two-phase logic into `plan/twophase.go` (deferred decision)

### Data Flow (Two-Phase)

```
plan.Run(ctx, cfg, opts):
  combined := concat(opts.Inputs[].Content)
  count := CountFRs(combined)

  if mode == "auto" && count > FRThreshold:
    // Phase 1: generate epic plan
    epicPlanContent := runGenerate(ctx, cfg, epicPlanPrompt, "")
    epicPlan, dag := ParseEpicPlan([]byte(epicPlanContent))
    waves := TopoSort(dag)

    // Phase 2: parallel per-epic generation
    tasks := buildEpicTasks(epicPlan, waves)
    results := RunPool(ctx, tasks, sessionFn, MaxConcurrency)

    // Write per-epic files
    for _, r := range results:
      writeAtomic("sprint-tasks-{r.EpicID}.md", r.Output)

    // Review all per-epic files
    allContent := assembleMultiFileContent(results)
    runReview(ctx, cfg, opts.Inputs, allContent)
  else:
    // existing single-phase flow (unchanged)
```

### Dependencies (CRITICAL)

This story depends on ALL of the following being implemented first:
- **AL-1.1** `plan/dag.go` — `DAG`, `TopoSort()`, `ErrCycleDetected`, `ErrUnknownDependency`
- **AL-1.2** `plan/count.go` — `CountFRs()`, `frPattern`
- **AL-1.3** `plan/epic.go` — `ParseEpicPlan()`, `EpicPlan`, `EpicEntry`
- **AL-2.1** `plan/pool.go` — `RunPool()`, `SessionFunc`, `EpicTask`, `Result`
- **AL-2.2** `plan/prompts/epic-plan.md`, `plan/prompts/epic-tasks.md` — Phase 1/2 templates

### Existing Code That Gets Modified

**`plan/plan.go`** (current ~360 lines):
- Add `const ( MaxConcurrency = 3; FRThreshold = 50 )` block
- Add `Mode string` to `PlanOpts` struct
- Modify `Run()`: add mode/threshold detection branch at top
- Add `runTwoPhase()` private function (~60-80 lines)
- Add prompt generation helpers for epic-plan and epic-tasks
- Embed `plan/prompts/epic-plan.md` and `plan/prompts/epic-tasks.md`

**`plan/plan_test.go`** (existing):
- Add constant value tests for `MaxConcurrency` and `FRThreshold`

**`plan/plan_integration_test.go`** (NEW):
- 5 scenario-based integration tests with mock Claude via `config.ClaudeCommand`

### Mock Strategy for Integration Tests

Mock Claude via `config.ClaudeCommand` — the mock binary receives prompts and returns scenario-based JSON responses. Pattern from existing `runner/runner_integration_test.go`.

**Phase 1 mock response:** Valid `epic_plan.md` YAML content:
```yaml
---
epics:
  - id: "auth"
    title: "Auth System"
    depends_on: []
    shared_files: ["config/config.go"]
  - id: "api"
    title: "API Endpoints"
    depends_on: ["auth"]
    shared_files: []
---
## auth: Auth System
Auth implementation details...

## api: API Endpoints
API implementation details...
```

**Phase 2 mock response:** Per-epic sprint-tasks content (simple markdown with tasks).

**Review mock response:** `"OK"` for happy path, `"ISSUES:\n..."` for retry scenarios.

### Error Wrapping Convention

All errors from `Run()` two-phase path use `"plan:"` prefix:
- `"plan: two-phase: phase 1: %w"` — Phase 1 session errors
- `"plan: two-phase: parse: %w"` — `ParseEpicPlan` errors
- `"plan: two-phase: toposort: %w"` — `TopoSort` errors (cycles, unknown deps)
- `"plan: two-phase: phase 2: %w"` — pool-level errors
- `"plan: two-phase: write: %w"` — per-epic file write errors
- `"plan: two-phase: review: %w"` — review session errors

### FR Coverage in This Story

| FR | Coverage | Test |
|----|----------|------|
| FR2 | AC-1: auto >50 -> two-phase | `auto_above_threshold` |
| FR3 | AC-2: auto <=50 -> single-phase | `auto_below_threshold` |
| FR4 | AC-3: bmad/single unchanged | `bmad_mode` |
| FR5 | AC-1: Phase 1 generates epic_plan.md | `auto_above_threshold` |
| FR7 | AC-1: Phase 2 parallel via RunPool | `auto_above_threshold` |
| FR9 | AC-4: per-epic files via writeAtomic | `auto_above_threshold` |
| FR10 | AC-5: review on all per-epic files | `auto_above_threshold` |

### Regression Test Strategy (FR3/FR4)

These are NOT separate test files — they are scenarios in `plan_integration_test.go`:
- **FR3:** `auto_below_threshold` creates input with ~10 FRs, verifies NO `epic_plan.md` created, NO pool invoked, single `sprint-tasks.md` written
- **FR4:** `bmad_mode` sets `Mode: "bmad"` with >50 FRs in content, verifies same single-phase behavior

### Concurrency & Race Safety

- `RunPool` handles all concurrency — `Run()` calls it sequentially
- No shared mutable state in `runTwoPhase()` — all data passed by value or via function args
- `go test -race` mandatory (NFR10)

### Project Structure Notes

- All new code in existing `plan/` package — no new packages
- Dependency direction unchanged: `plan -> session, config`
- `plan/` does NOT import `runner/`, `bridge/`, `cmd/ralph/`
- File I/O: `writeAtomic()` from `plan/plan.go` used for per-epic files (same package, accessible)
- `cmd/ralph/plan.go` reads files, populates `PlanOpts.Inputs[].Content` — `plan/` never reads files

### Anti-Patterns to Avoid

- НЕ читать файлы в `plan/` — `cmd/ralph/plan.go` заполняет `Content`
- НЕ использовать `os.WriteFile` — только `writeAtomic()`
- НЕ hardcode MaxConcurrency/FRThreshold — использовать exported constants
- НЕ логировать внутри pool или runTwoPhase — возвращать errors, `cmd/ralph/` решает вывод
- НЕ перезаворачивать ошибки от `SessionFunc` в pool — они уже в `Result.Err`
- НЕ создавать `plan -> runner` зависимость — plan не импортирует runner
- НЕ user content через `template.Execute` — только `strings.Replace` (injection guard)
- НЕ inline `regexp.Compile` — только `regexp.MustCompile` в package scope
- НЕ вызывать `os.Exit` в `plan/` — возвращать error

### Existing `plan/plan.go` API (DO NOT BREAK)

Current exported API must remain unchanged:
- `PlanPrompt() string` — embedded prompt accessor
- `ReviewPrompt() string` — embedded prompt accessor
- `PlanInput` struct — File, Role, Content fields
- `ResolveRole(filename, explicitRole string, singleDoc bool) string`
- `PlanOpts` struct — Inputs, OutputPath, Merge, NoReview, MaxRetries, ExistingContent, CompletedTasks, ProgressWriter
- `Run(ctx, cfg, opts)` — main entry point (extended, not replaced)
- `GeneratePrompt(inputs, outputPath, merge, existing, completedTasks)` — prompt assembly
- `GenerateReviewPrompt(inputs, generatedPlan)` — review prompt assembly

### References

- [Source: docs/architecture-alignment.md#AD-4] — Two-phase data flow
- [Source: docs/architecture-alignment.md#AD-2] — Worker pool functional injection
- [Source: docs/architecture-alignment.md#AD-5] — Epic execution data flow
- [Source: docs/architecture-alignment.md#Enforcement] — #5 (constants), #7 (context), #10 (no logging)
- [Source: docs/epics-alignment.md#Story 2.3] — Full AC and technical notes
- [Source: docs/epics-alignment.md#FR Coverage Matrix] — FR2-10 mapping
- [Source: docs/project-context.md#Plan Package] — plan/ invariants
- [Source: docs/project-context.md#Anti-Patterns] — forbidden patterns
- [Source: .claude/rules/code-quality-patterns.md] — error wrapping, constants, DRY
- [Source: .claude/rules/test-mocks-infra.md] — mock Claude via config.ClaudeCommand

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
