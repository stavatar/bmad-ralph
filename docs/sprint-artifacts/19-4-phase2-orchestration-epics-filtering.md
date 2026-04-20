# Story 19.4: Phase 2 оркестрация + --epics фильтрация

Status: done

## Story

As a разработчик,
I want волновую оркестрацию Phase 2 с фильтрацией по `--epics`,
So that я могу генерировать задачи для всех или выбранных эпиков.

## Acceptance Criteria

1. **`runPhase2AndReview` заменяет stub из Story 18-1** — реализация в `plan/orchestrator.go` (MOD):
   - EpicPlan с 5 эпиками в 3 волнах → волны обрабатываются последовательно: Wave 0 → барьер → Wave 1 → барьер → Wave 2
   - Внутри волны — параллельно через `RunWave` (Story 19-2)
   - `ProgressReporter` отображает прогресс каждой волны

2. **Epic filter**: `epicFilter = {"epic-1": true, "epic-3": true}` → обрабатываются ТОЛЬКО epic-1 и epic-3, остальные пропускаются

3. **Filter dependency validation**: фильтр содержит `"epic-5"`, но epic-5 зависит от `"epic-3"` которого нет в фильтре → ошибка `"plan: epic-5 depends on epic-3 which is not in filter"`. Phase 2 НЕ стартует

4. **Unknown epic in filter**: фильтр содержит несуществующий `"epic-99"` → ошибка `"plan: unknown epic ID: epic-99"`

5. **Continue policy + failure**: `failPolicy = "continue"` и одна сессия в Wave 1 failed → следующая волна НЕ стартует. Ошибка содержит все failed epic IDs

6. **Повторный `--epics 3`**: при существующем `epic-3-api.md` → файл перезаписывается атомарно. Файлы других эпиков НЕ затрагиваются

7. **Dir bootstrap**: `os.MkdirAll(outputDir, 0o755)` перед первой волной

8. **TopoWaves filtering**: при epic filter — `TopoWaves` вызывается для полного плана, затем waves фильтруются (убираются эпики не в filter). Пустые волны пропускаются

9. **runFn adapter**: `runPhase2AndReview` создаёт `runFn` closure, передающую в `RunWave`. Closure вызывает `runEpicSession` (Story 19-3)

10. **Тесты в `plan/orchestrator_test.go`** (MOD):
    - Full plan: 5 epics, 3 waves → all processed in order
    - Epic filter: filter = {epic-1, epic-3} → only 2 processed
    - Filter dep error: epic-5 depends on unfiltered epic-3 → error
    - Unknown epic filter: epic-99 → error
    - Partial failure + continue: one fails → wave stops, error contains failed IDs
    - Overwrite existing: epic-3 file exists → overwritten
    - Empty wave after filtering: wave contains only filtered-out epics → skipped

11. **`go test ./plan/... -count=1` проходит**

## Tasks / Subtasks

- [x] Task 1: Реализовать filter validation (AC: #3, #4)
  - [x] `validateEpicFilter(plan *EpicPlan, filter map[string]bool) error`
  - [x] Check all filter IDs exist in plan
  - [x] Check DependsOn: for each filtered epic, all deps must be in filter OR have existing per-epic file

- [x] Task 2: Реализовать `runPhase2AndReview` (AC: #1, #2, #5, #6, #7, #8, #9)
  - [x] Replace stub from Story 18-1
  - [x] Dir bootstrap: `os.MkdirAll`
  - [x] Validate epic filter (if non-nil)
  - [x] Call `TopoWaves(plan)` for wave ordering
  - [x] Filter waves: remove epic IDs not in filter, skip empty waves
  - [x] For each wave: `RunWave(ctx, wave, runFn, maxWorkers, failPolicy)`
  - [x] ProgressReporter: WaveStart, EpicStatus (via runFn), WaveDone
  - [x] Stop on failures: if `len(waveResult.Failed) > 0` → don't start next wave
  - [x] Aggregate errors: `errors.Join` across waves

- [x] Task 3: Create runFn adapter (AC: #9)
  - [x] Closure that captures `cfg`, `plan`, `outputDir`, `ProgressReporter`
  - [x] Calls `runEpicSession(ctx, cfg, plan, epicID, outputDir, feedback)`
  - [x] Returns `EpicResult`

- [x] Task 4: Написать тесты (AC: #10, #11)
  - [x] Update orchestrator_test.go with Phase 2 flow tests
  - [x] Mock session via config.ClaudeCommand
  - [x] Table-driven for filter validation errors
  - [x] Integration: full flow Phase 1 → Phase 2 (stub Phase 1 result)

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** P5.3 (worker pool), P5.7 (format autodetect + dir bootstrap), P5.9 (error aggregation), P5.10 (--epics filtering)
- **FR6** (parallel waves), **FR9** (--epics filter Phase 2), **FR10** (overwrite only specified), **FR18** (max_workers), **FR19** (failure policy)
- **Файл:** `plan/orchestrator.go` (MOD) — заменяет stub `runPhase2AndReview`

### Wave filtering логика

```go
waves, _ := TopoWaves(plan)
for _, wave := range waves {
    var filtered []string
    for _, id := range wave {
        if epicFilter == nil || epicFilter[id] {
            filtered = append(filtered, id)
        }
    }
    if len(filtered) == 0 { continue } // skip empty wave
    result := RunWave(ctx, filtered, runFn, maxWorkers, failPolicy)
    ...
}
```

### Filter dependency check

Для каждого filtered epic: все DependsOn должны быть в filter ИЛИ иметь уже записанные per-epic файлы (для incremental `--epics` use case). Проверка через `os.Stat(epicFilePath)`.

### Failure propagation

При failures в волне — следующая волна не стартует. Это логика orchestrator, не pool. `RunWave` возвращает `WaveResult.Failed`, orchestrator проверяет `len(Failed) > 0`.

### Review #2 stub

`runPhase2AndReview` в этой story НЕ включает Review #2 логику — она добавляется в Story 20-2. Здесь после всех волн → return nil (или return aggregated error).

### Prerequisites

- Story 18-1: `RunTwoPhase`, `orchestrator.go` (stub)
- Story 19-1: `ProgressReporter`
- Story 19-2: `RunWave`, `WaveResult`, `EpicResult`
- Story 19-3: `runEpicSession`
- Story 17-4: `TopoWaves`

### References

- [Source: docs/epics-plan-improvement.md#Story 3.4] — полные AC
- [Source: docs/architecture-plan-improvement.md#5.3] — Worker Pool + Failure Policy
- [Source: docs/architecture-plan-improvement.md#5.10] — --epics filtering
