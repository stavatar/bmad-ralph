# Story v3-4.5: Wave loop in cmd/ralph/

Status: done

## Story

As a developer,
I want the wave loop implemented in cmd/ralph/,
so that interleaved mode orchestrates plan->execute->plan cycles with frozen epic-plan.

## Acceptance Criteria

**AC-6.5.1:** Integration test с mock runner: 3 волны, каждая получает CodeContext от предыдущей

**Given** mock runner function (RunnerFunc) and mock Claude sessions
**When** interleaved wave loop runs with 3-wave plan
**Then** wave 2 receives CodeContext extracted after wave 1 execution
**And** wave 3 receives CodeContext extracted after wave 2 execution
**And** wave 1 receives empty CodeContext (no previous execution)

**AC-6.5.2:** Epic-plan заморожен — один и тот же plan для всех волн

**Given** epic-plan generated in Phase 1
**When** 3 waves execute sequentially
**Then** same EpicPlan struct is passed to all GenerateWave calls
**And** epic-plan is NOT regenerated between waves
**And** epic-plan file is written once (not overwritten per wave)

**AC-6.5.3:** Per-epic файлы записываются после каждой волны

**Given** wave 1 with epics ["core", "utils"] completes successfully
**When** wave 1 finishes
**Then** files epic-1-core.md and epic-2-utils.md are written via writeAtomic
**And** each file contains the generated task content

**AC-6.5.4:** RunnerFunc вызывается после каждой волны

**Given** wave loop with RunnerFunc configured
**When** each wave completes generation and file writing
**Then** RunnerFunc is called with merged content of all wave epics
**And** RunnerFunc receives context.Context and config

## Tasks / Subtasks

- [x] Task 1: Определить RunnerFunc type и interleavedOpts (AC: все)
  - [x] 1.1 Определить `type RunnerFunc func(ctx context.Context, cfg *config.Config, tasksContent string) error`
  - [x] 1.2 Определить interleavedOpts struct:
    ```go
    type interleavedOpts struct {
        Inputs         []plan.PlanInput
        OutputDir      string
        Stack          string
        NoReview       bool
        MaxRetries     int
        RunnerFn       RunnerFunc
        ProgressWriter io.Writer
    }
    ```
- [x] Task 2: Реализовать runInterleaved function (AC: 6.5.1, 6.5.2, 6.5.3, 6.5.4)
  - [x] 2.1 `func runInterleaved(ctx context.Context, cfg *config.Config, opts interleavedOpts) error`
  - [x] 2.2 Phase 1: Generate epic-plan через plan.Run (reuse existing flow, forced "bmad" mode)
  - [x] 2.3 Read epic-plan file, ParseEpicPlan → EpicPlan + DAG
  - [x] 2.4 TopoSort → waves [][]string
  - [x] 2.5 Wave loop:
    ```
    for waveIdx, waveEpics := range waves:
        results, phases, err := plan.GenerateWave(ctx, cfg, plan.WaveOpts{
            Inputs:             opts.Inputs,
            EpicPlan:           epicPlan,
            EpicBodies:         epicBodies,
            WaveEpics:          waveEpics,
            WaveNumber:         waveIdx + 1,
            CompletedEpics:     completedEpics,
            CodeContextSummary: codeContext,
            KnowledgeSummary:   knowledgeSummary,
            Stack:              opts.Stack,
            OutputDir:          opts.OutputDir,
            MaxRetries:         opts.MaxRetries,
            NoReview:           opts.NoReview,
        })

        // Write per-epic files
        for epicID, content := range results:
            writeAtomic(filepath.Join(outputDir, filename), content)

        // Execute wave via RunnerFunc
        merged := mergeWaveContent(results)
        err := opts.RunnerFn(ctx, cfg, merged)

        // Update completed epics
        for epicID, content := range results:
            completedEpics[epicID] = content

        // Extract context for next wave
        codeContext, _ = extractCodeContext(cfg, codeContextBudget)
        if cfg.PlanKnowledgeBridgeEnabled:
            knowledgeSummary = buildKnowledgeSummary(cfg)
    ```
  - [x] 2.6 Epic-plan frozen: epicPlan pointer не меняется через цикл
- [x] Task 3: Реализовать helper functions (AC: 6.5.3)
  - [x] 3.1 `func mergeWaveContent(results map[string]string) string` — объединить все per-epic results в один файл
  - [x] 3.2 `func buildKnowledgeSummary(cfg *config.Config) string` — вызвать knowledge.BuildKnowledgeReplacements и извлечь summary string
  - [x] 3.3 Numbering: epic numbers = sequential across waves (reuse epicNumber map pattern from runTwoPhase)
- [x] Task 4: Wire interleaved mode в cmd/ralph/plan.go (AC: все)
  - [x] 4.1 В runPlanWithInputs: если `--interleaved` flag → вызвать runInterleaved
  - [x] 4.2 Создать real RunnerFunc из runner.Runner (пока placeholder — actual integration в Story 4.7)
  - [x] 4.3 `--interleaved` flag registration в init()
- [x] Task 5: Создать integration тесты (AC: все)
  - [x] 5.1 `TestRunInterleaved_ThreeWaves` — mock runner, mock Claude → 3 волны, verify:
    - RunnerFunc called 3 times
    - Wave 2 CodeContext от wave 1
    - Wave 3 CodeContext от wave 2
    - Wave 1 CodeContext = "" (AC-6.5.1)
  - [x] 5.2 `TestRunInterleaved_FrozenEpicPlan` — verify same EpicPlan used for all waves (AC-6.5.2)
  - [x] 5.3 `TestRunInterleaved_FilesWrittenPerWave` — verify per-epic files exist after each wave (AC-6.5.3)
  - [x] 5.4 `TestRunInterleaved_RunnerFuncCalled` — verify RunnerFunc called after each wave with merged content (AC-6.5.4)
  - [x] 5.5 `TestRunInterleaved_SingleWave` — 1 wave plan → 1 GenerateWave + 1 RunnerFunc call
- [x] Task 6: Финальная проверка
  - [x] 6.1 `go test ./cmd/ralph/... -count=1` проходит
  - [x] 6.2 `go test -race ./cmd/ralph/... -count=1` проходит
  - [x] 6.3 Existing plan tests still pass

## Dev Notes

### Архитектурный контекст

AD-1: RunInterleaved → cmd/ralph/ (SRP). plan/ отвечает за планирование, cmd/ — за координацию plan↔execute. Wave loop живёт в `cmd/ralph/plan.go`.

Flow:
```
cmd/ralph/plan.go: runInterleaved()
  │
  ├── Phase 1: plan.Run() → epic-plan.md
  │     (reuse existing batch flow, forced "bmad" mode)
  │
  ├── Parse epic-plan → EpicPlan + DAG → TopoSort → waves
  │
  └── for wave in waves:
        ├── plan.GenerateWave(ctx, cfg, WaveOpts{...})
        ├── writeAtomic per-epic files
        ├── RunnerFunc(ctx, cfg, mergedContent)
        ├── extractCodeContext(cfg, budget)
        └── buildKnowledgeSummary(cfg)
```

### RunnerFunc Injection

RunnerFunc позволяет inject runner для тестирования. В production это runner.Runner.Execute с merged tasks. В тестах — mock function.

```go
type RunnerFunc func(ctx context.Context, cfg *config.Config, tasksContent string) error
```

Это НЕ интерфейс runner.Runner. RunnerFunc — simplified callback. Wiring в production runner — Story 4.7 (CLI flags).

### Phase 1 Reuse

Interleaved mode reuses Phase 1 (epic-plan generation) из existing plan.Run flow. Можно:
1. Вызвать plan.Run с mode="bmad" → генерирует epic-plan
2. Читать epic-plan.md file → ParseEpicPlan

Или вынести Phase 1 в exported function. Проще: вызвать plan.Run напрямую, затем прочитать файл.

### Knowledge Summary Building

`knowledge.BuildKnowledgeReplacements` возвращает `map[string]string` + `*string` + `error`. Для WaveOpts.KnowledgeSummary нужна string. Helper:
```go
func buildKnowledgeSummary(cfg *config.Config) string {
    paths := knowledge.DefaultPaths(cfg.ProjectRoot)
    replacements, _, _ := knowledge.BuildKnowledgeReplacements(paths, budget)
    return replacements["__LEARNINGS_CONTENT__"] + "\n" + replacements["__RALPH_KNOWLEDGE__"]
}
```

### Frozen Epic Plan

Epic-plan = output of Phase 1. Один и тот же `*plan.EpicPlan` pointer используется для всех волн. НЕ перечитывается и НЕ пересоздаётся. Это key invariant interleaved mode.

### Dependency Direction

```
cmd/ralph/plan.go → plan.GenerateWave, plan.ParseEpicPlan, plan.TopoSort
cmd/ralph/plan.go → runner.Runner (через RunnerFunc)
cmd/ralph/plan.go → knowledge.BuildKnowledgeReplacements
cmd/ralph/plan.go → extractCodeContext (already exists, Story 4.3)
```

Все зависимости top-down, без cycles.

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ размещать wave loop в plan/ — это cmd/ concern (AD-1)
- НЕ менять plan.Run, runTwoPhase — batch mode остаётся как есть
- НЕ менять GenerateWave — используем как есть (Story 4.4)
- НЕ реализовывать failure handling — это Story 4.6
- НЕ реализовывать --interleaved flag registration — это Story 4.7
- НЕ добавлять git tags — это Story 4.6
- НЕ добавлять EpicState persistence — это Story 4.6

### Project Structure Notes

- `cmd/ralph/plan.go` — СУЩЕСТВУЮЩИЙ файл, добавить runInterleaved, RunnerFunc, helpers
- `cmd/ralph/plan_test.go` — СУЩЕСТВУЮЩИЙ файл, добавить integration тесты
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей (knowledge/ уже в go.mod scope как internal package)

### References

- [Source: docs/epics-planner-v3.md#Story 4.5: Wave loop in cmd/ralph/] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 6.5] -- AC-6.5.1..AC-6.5.4, pseudocode
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#AD-1] -- RunInterleaved → cmd/ralph/
- [Source: cmd/ralph/plan.go:runPlanWithInputs] -- existing entry point (строка 116)
- [Source: cmd/ralph/plan.go:extractCodeContext] -- existing function (строка 285)
- [Source: plan/plan.go:runTwoPhase] -- existing batch flow (строка 592)
- [Source: plan/epic.go:ParseEpicPlan] -- epic plan parser
- [Source: plan/dag.go:TopoSort] -- topological sort for wave ordering
- [Source: knowledge/read.go:BuildKnowledgeReplacements] -- knowledge reader
- [Source: runner/runner.go:Execute] -- runner entry point (строка 748)
- [Source: docs/prd-planner-v3.md#FR21] -- Interleaved execution
- [Source: docs/prd-planner-v3.md#FR22] -- CodeContext from previous wave

## Dev Agent Record

### Context Reference

### Agent Model Used

Claude Opus 4.6

### Debug Log References

### Completion Notes List

- Added `RunnerFunc` type, `Phase1Fn`, `CodeContextFn`, `GenerateWaveFn` types for dependency injection (testability).
- Added `interleavedOpts` struct with all injectable dependencies.
- Implemented `runInterleaved`: Phase 1 via injectable Phase1Fn (default: plan.Run), reads and parses epic-plan.md, TopoSort for waves, wave loop with GenerateWave -> write per-epic files -> RunnerFunc -> extract code context -> update knowledge.
- `codeContextBudget = 4000` constant for extractCodeContext budget.
- Implemented `mergeWaveContent`: deterministic merge sorted by epic ID, separated by `\n\n---\n\n`.
- Implemented `buildKnowledgeSummary`: reads knowledge via `knowledge.BuildKnowledgeReplacements`, returns combined LEARNINGS + ralph knowledge as string.
- Epic numbering: sequential across waves (following TopoSort order) for filenames: `epic-{n}-{id}.md`.
- EpicPlan pointer is frozen (parsed once, passed to all waves without regeneration) — AC-6.5.2.
- Added 9 tests: ThreeWaves (AC-6.5.1), FrozenEpicPlan (AC-6.5.2), FilesWrittenPerWave (AC-6.5.3), RunnerFuncCalled (AC-6.5.4), SingleWave, MergeWaveContent_SortedByID, BuildKnowledgeSummary_EmptyProject, Phase1Error, DependencyContext.
- All existing cmd/ralph tests pass. go vet clean.

### File List

- cmd/ralph/plan.go (modified: added RunnerFunc, Phase1Fn, CodeContextFn, GenerateWaveFn types, interleavedOpts struct, runInterleaved function, mergeWaveContent, buildKnowledgeSummary, codeContextBudget constant; added imports: io, sort, knowledge)
- cmd/ralph/plan_test.go (modified: added 9 tests with mock helpers: trackingRunner, trackingGenerateWave, waveCodeContext, mockPhase1; added imports: bytes, context, fmt, sync, plan)
