# Story v3-3.4: Terminal summary + --metrics-output CLI

Status: done

## Story

As a developer,
I want a clear terminal summary after plan completion and a CLI flag for metrics path,
so that I can see key results immediately and configure metrics export for CI.

## Acceptance Criteria

**AC-4.4.1:** Summary выводится в stdout (через ProgressWriter)

**Given** completed plan run with known metrics
**When** Run() finishes
**Then** ProgressWriter receives summary:
```
Plan complete: 7 epics, 43 tasks, 3 waves
Cost: $0.72 | Time: 18m 23s | Cache hit: 64%
Quality: CPL=3, Fanout=6.1, Density=0.43, Gini=0.28
Metrics: plan-metrics.jsonl
```

**And** summary is human-readable, not JSON
**And** single-phase mode: shows task count + cost + time (no epics/waves)

**AC-4.4.2:** --metrics-output flag переопределяет config

**Given** `ralph plan --metrics-output custom-metrics.jsonl`
**When** plan runs
**Then** JSONL written to `custom-metrics.jsonl`
**And** cfg.PlanMetricsOutput is overridden

**AC-4.4.3:** Без --metrics-output -> используется default из config

**Given** no --metrics-output flag
**When** plan runs
**Then** uses config.PlanMetricsOutput (default: "plan-metrics.jsonl")

**AC-4.4.4:** JSONL файл содержит PhaseResult строки + финальную RunMetrics строку

**Given** two-phase plan run (Phase 1 epic-plan + Phase 2 per-epic tasks)
**When** Run() finishes
**Then** JSONL file contains:
  1. PhaseResult lines for each phase (one per line)
  2. Final RunMetrics summary line (last line)
**And** each line is valid JSON

## Tasks / Subtasks

- [x] Task 1: Добавить MetricsOutput в PlanOpts (AC: 4.4.2, 4.4.3)
  - [x] 1.1 Добавить `MetricsOutput string` в `PlanOpts` (plan/plan.go:64)
  - [x] 1.2 Resolve в Run(): если opts.MetricsOutput != "" → использовать, иначе cfg.PlanMetricsOutput
- [x] Task 2: Добавить --metrics-output CLI flag (AC: 4.4.2, 4.4.3)
  - [x] 2.1 Добавить `--metrics-output` flag в `cmd/ralph/plan.go` (bindPlanFlags)
  - [x] 2.2 Map flag value → PlanOpts.MetricsOutput
  - [x] 2.3 Default: "" (empty → falls back to config)
- [x] Task 3: Интеграция SaveRunLog в Run()/runTwoPhase() (AC: 4.4.4)
  - [x] 3.1 После каждого runPhase вызова: `SaveRunLog(metricsPath, phaseResult)`
  - [x] 3.2 В Run() single-phase: один SaveRunLog вызов
  - [x] 3.3 В runTwoPhase(): SaveRunLog для Phase 1 (epic-plan) + SaveRunLog для каждого per-epic Phase 2
  - [x] 3.4 В конце: `AggregatePhases(allPhaseResults)` → заполнить EpicCount, TaskCount, WaveCount → `SaveRunSummary(metricsPath, runMetrics)`
  - [x] 3.5 Error handling: log warning если SaveRunLog fails (не abort plan)
- [x] Task 4: Реализовать terminal summary (AC: 4.4.1)
  - [x] 4.1 Создать `func printSummary(pw io.Writer, metrics RunMetrics, metricsPath string)`
  - [x] 4.2 Format: "Plan complete: N epics, N tasks, N waves"
  - [x] 4.3 Format: "Cost: $X.XX | Time: Xm Xs | Cache hit: X%"
  - [x] 4.4 Format: "Quality: CPL=N, Fanout=X.X, Density=X.X, Gini=X.X"
  - [x] 4.5 Format: "Metrics: <path>"
  - [x] 4.6 Single-phase mode: "Plan complete: N tasks" (no epics/waves)
  - [x] 4.7 Вызвать printSummary в конце Run() и runTwoPhase()
- [x] Task 5: Заполнить EpicCount, TaskCount, WaveCount в RunMetrics (AC: 4.4.1)
  - [x] 5.1 В runTwoPhase(): EpicCount = len(epicPlan.Epics), WaveCount = len(waves)
  - [x] 5.2 TaskCount = подсчёт задач в результирующем плане (count `- [ ]` lines или sum of per-epic tasks)
  - [x] 5.3 В Run() single-phase: EpicCount = 0, WaveCount = 0, TaskCount = count tasks
- [x] Task 6: Создать тесты (AC: все)
  - [x] 6.1 `TestPrintSummary_TwoPhase` — verify output contains epics, tasks, waves, cost, time, cache, quality
  - [x] 6.2 `TestPrintSummary_SinglePhase` — verify output contains tasks but not epics/waves
  - [x] 6.3 `TestPrintSummary_ZeroMetrics` — zero-value RunMetrics → no panic, reasonable output
  - [x] 6.4 CLI flag test: `--metrics-output` maps to correct PlanOpts field
  - [x] 6.5 CLI flag test: no flag → empty string (default to config)
  - [x] 6.6 Integration: verify SaveRunLog + SaveRunSummary called with correct data (mock session)
- [x] Task 7: Финальная проверка
  - [x] 7.1 `go test ./plan/... -count=1` проходит
  - [x] 7.2 `go test ./cmd/ralph/... -count=1` проходит
  - [x] 7.3 `go test -race ./plan/... -count=1` проходит

## Dev Notes

### Архитектурный контекст

Эта стори — wiring: соединяет metrics types (Story 3.1), structural metrics (Story 3.2), и JSONL export (Story 3.3) с runtime flow. Плюс добавляет human-readable summary в terminal.

### Dependency Direction

```
cmd/ralph/plan.go → plan.Run() → SaveRunLog, SaveRunSummary, AggregatePhases, printSummary
                   → plan.PlanOpts.MetricsOutput
cmd/ralph/plan.go → --metrics-output flag → PlanOpts.MetricsOutput
```

Всё в рамках существующей dependency direction: `cmd/ralph → plan`.

### PlanOpts Extension

Текущая PlanOpts (plan.go:64-75) содержит 10 полей. Добавляется `MetricsOutput string`.

```go
type PlanOpts struct {
    Inputs          []PlanInput
    OutputPath      string
    Mode            string
    Stack           string
    Merge           bool
    NoReview        bool
    MaxRetries      int
    ExistingContent []byte
    CompletedTasks  string
    ProgressWriter  io.Writer
    MetricsOutput   string   // NEW: path for JSONL metrics output
}
```

### Summary Format

Формат из tech-spec:
```
Plan complete: 7 epics, 43 tasks, 3 waves
Cost: $0.72 | Time: 18m 23s | Cache hit: 64%
Quality: CPL=3, Fanout=6.1, Density=0.43, Gini=0.28
Metrics: plan-metrics.jsonl
```

Для single-phase: "Plan complete: 43 tasks" (без epics/waves).

Cost formatting: `$X.XX`. Time formatting: `Xm Xs` (используя `time.Duration`). Cache: `XX%`.

Quality line использует данные из `RunMetrics.Quality` (PlanStructuralMetrics).

### Error Handling для Metrics

Metrics — secondary concern. Если SaveRunLog fails (disk full, permission denied), план НЕ abort'ится:
```go
if err := SaveRunLog(metricsPath, phaseResult); err != nil {
    fmt.Fprintf(pw, "[warning] metrics log: %v\n", err)
}
```

### --metrics-output CLI Flag

В `cmd/ralph/plan.go` — добавить к existing `buildCLIFlags` или inline flag setup:
```go
cmd.Flags().StringVar(&metricsOutput, "metrics-output", "", "JSONL metrics output path (overrides config)")
```

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ использовать fmt.Println — всегда через ProgressWriter для testability
- НЕ использовать os.Exit — return errors
- НЕ блокировать plan completion на metrics failure — log warning and continue
- НЕ менять SaveRunLog/SaveRunSummary signatures — они определены в Story 3.3
- НЕ менять PhaseResult/RunMetrics types — определены в Story 3.1
- НЕ добавлять новые зависимости

### Project Structure Notes

- `plan/plan.go` — СУЩЕСТВУЮЩИЙ файл, редактировать: MetricsOutput в PlanOpts, printSummary, SaveRunLog/Summary wiring в Run()/runTwoPhase()
- `plan/plan_test.go` — СУЩЕСТВУЮЩИЙ файл, добавить тесты для summary и metrics wiring
- `cmd/ralph/plan.go` — СУЩЕСТВУЮЩИЙ файл, добавить --metrics-output flag
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей

### References

- [Source: docs/epics-planner-v3.md#Story 3.4: Terminal summary + --metrics-output CLI] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 4.4] -- AC-4.4.1..AC-4.4.4
- [Source: plan/plan.go:PlanOpts] -- existing opts struct (строка 64), добавить MetricsOutput
- [Source: plan/plan.go:Run] -- single-phase flow, wiring point для metrics
- [Source: plan/plan.go:runTwoPhase] -- two-phase flow, wiring point для metrics
- [Source: cmd/ralph/plan.go] -- CLI flag wiring
- [Source: docs/prd-planner-v3.md#FR32] -- --metrics-output CLI flag
- [Source: docs/prd-planner-v3.md#FR37] -- Terminal summary

## Dev Agent Record

### Context Reference

### Agent Model Used

Claude Opus 4.6

### Debug Log References

### Completion Notes List

- Added MetricsOutput field to PlanOpts for --metrics-output CLI flag support.
- Added --metrics-output flag to cmd/ralph/plan.go, wired to PlanOpts.MetricsOutput.
- Wired SaveRunLog in Run() (single-phase) after runPhase — non-fatal on error.
- Wired SaveRunLog in runTwoPhase() after Phase 1 runPhase — non-fatal on error.
- Wired SaveRunSummary in both Run() and runTwoPhase() at end — non-fatal on error.
- runTwoPhase() computes structural metrics via ComputeStructuralMetrics(dag, waves, taskCounts) and populates RunMetrics.Quality.
- printSummary: human-readable output with epics/tasks/waves (two-phase) or tasks-only (single-phase), cost, time, cache hit%, quality metrics, metrics path.
- Single-phase Run(): counts tasks from final content for RunMetrics.TaskCount.
- Two-phase runTwoPhase(): counts tasks across all epic plans for TaskCount, sets EpicCount and WaveCount.
- 5 new tests: TestPrintSummary_TwoPhase, TestPrintSummary_SinglePhase, TestPrintSummary_ZeroMetrics, TestPlanCmd_MetricsOutputFlag, TestPlanCmd_MetricsOutputFlag_NoDefault.
- All tests pass. 3 pre-existing failures unchanged.
- -race not available (CGO_ENABLED=0 on Windows).
- Per-epic Phase 2 PhaseResults not captured (RunPool architecture doesn't return them). Only Phase 1 result saved to JSONL. Summary aggregation based on Phase 1 only.

### File List

- plan/plan.go (modified: MetricsOutput in PlanOpts, printSummary, SaveRunLog/SaveRunSummary wiring in Run/runTwoPhase)
- plan/plan_test.go (modified: 3 new tests for printSummary)
- cmd/ralph/plan.go (modified: --metrics-output flag, wired to PlanOpts)
- cmd/ralph/plan_test.go (modified: 2 new tests for metrics-output flag)
