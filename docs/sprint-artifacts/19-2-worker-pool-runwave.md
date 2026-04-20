# Story 19.2: Worker Pool (RunWave)

Status: done

## Story

As a разработчик,
I want параллельное выполнение Claude-сессий в рамках одной волны,
So that Phase 2 использует все доступные workers.

## Acceptance Criteria

1. **`RunWave(ctx context.Context, wave []string, runFn func(ctx context.Context, epicID string) EpicResult, maxWorkers int, failPolicy string) WaveResult`** в `plan/pool.go` (NEW)

2. **Параллелизм ограничен**: волна с 4 эпиками и `maxWorkers = 2` → одновременно запущено не более 2 goroutines. Все 4 эпика обработаны. Результаты собраны в `WaveResult.Results []EpicResult`

3. **`maxWorkers = 1`**: все сессии последовательно, deadlock невозможен

4. **`failPolicy = "fail-fast"`**: один эпик возвращает ошибку → `context.Cancel()` отменяет незавершённые сессии → волна завершается (все goroutines финишируют) → `WaveResult.Failed` содержит ID проблемного эпика

5. **`failPolicy = "continue"`**: один эпик возвращает ошибку → остальные сессии продолжают работу → волна завершается полностью → `WaveResult.Failed` содержит ID проблемного эпика

6. **Per-session timeout**: `context.WithTimeout` оборачивает каждый `runFn` вызов. Timeout = аргумент или через context. При timeout: `EpicResult.Error` содержит `context.DeadlineExceeded`

7. **`WaveResult` struct**:
   - `Wave int` — номер волны
   - `Results []EpicResult` — результаты всех эпиков волны
   - `Failed []string` — epic IDs с ошибками

8. **`EpicResult` struct**:
   - `EpicID string`
   - `Output string` — путь к записанному per-epic файлу
   - `Error error`
   - `Duration time.Duration`

9. **Ошибки агрегируются через `errors.Join`** (P5.9) — `WaveResult` может содержать multiple failures

10. **`runFn`** — injectable function для тестируемости (mock session.Execute)

11. **Тесты в `plan/pool_test.go`** (NEW):
    - Happy path: 4 эпика, maxWorkers=2 → all succeed
    - MaxWorkers=1: no deadlock, sequential execution
    - Fail-fast: one fails → cancel triggered → remaining get context cancellation
    - Continue: one fails → others complete → Failed contains failed ID
    - All fail: multiple failures → errors.Join
    - Timeout: mock with delay → context.DeadlineExceeded in EpicResult.Error
    - Concurrency limit: verify maxWorkers respected (e.g., via atomic counter)

12. **`go test ./plan/... -count=1` проходит**

## Tasks / Subtasks

- [ ] Task 1: Определить типы `WaveResult` и `EpicResult` (AC: #7, #8)
  - [ ] В `plan/pool.go` (NEW)
  - [ ] Doc comments для каждого типа и поля

- [ ] Task 2: Реализовать `RunWave` (AC: #1-#6, #9, #10)
  - [ ] Семафор: `sem := make(chan struct{}, maxWorkers)`
  - [ ] Results channel: `results := make(chan EpicResult, len(wave))`
  - [ ] `sync.WaitGroup` для barrier synchronization
  - [ ] Fail-fast: `ctx, cancel := context.WithCancel(parentCtx)` → cancel on first error
  - [ ] Continue: no cancel, collect all results
  - [ ] `errors.Join` для агрегации ошибок
  - [ ] `WaveResult.Failed` = epic IDs where `EpicResult.Error != nil`

- [ ] Task 3: Написать тесты `plan/pool_test.go` (AC: #11, #12)
  - [ ] Table-driven где возможно
  - [ ] Mock `runFn`: immediate success, immediate error, delayed (для timeout)
  - [ ] Concurrency limit test: atomic counter tracks max concurrent goroutines
  - [ ] MaxWorkers=1 test: verify sequential (no deadlock)
  - [ ] Include `time.Sleep(time.Millisecond)` in busy-wait patterns (паттерн из test-mocks-infra.md)

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** D3 (волновой оркестратор), P5.3 (worker pool), P5.9 (error aggregation)
- **FR6** (параллельные сессии), **FR11** (timeout), **FR18** (max_workers), **FR19** (failure policy)
- **Файл:** `plan/pool.go` (NEW) — SRP: worker pool отделён от оркестрации (P5.3)
- **Stdlib only:** `sync.WaitGroup` + channels, НЕ `errgroup` из `x/sync` (правило max 3 deps)

### Worker Pool паттерн

```go
sem := make(chan struct{}, maxWorkers)
results := make(chan EpicResult, len(wave))
var wg sync.WaitGroup

for _, epicID := range wave {
    wg.Add(1)
    sem <- struct{}{} // блокируется при заполненном буфере
    go func(id string) {
        defer wg.Done()
        defer func() { <-sem }()
        start := time.Now()
        result := runFn(ctx, id)
        result.Duration = time.Since(start)
        results <- result
    }(epicID)
}
wg.Wait()
close(results)
```

### Fail-fast vs Continue

| Policy | ctx | First error | Remaining sessions | Next wave |
|--------|-----|-------------|-------------------|-----------|
| fail-fast | WithCancel | cancel() | Get ctx.Done() | NOT started |
| continue | Parent ctx | No cancel | Complete normally | NOT started if failures |

Важно: в обоих случаях при наличии failures следующая волна НЕ стартует — это логика orchestrator (Story 19-4), не pool.

### runFn injectable

`runFn func(ctx context.Context, epicID string) EpicResult` — pool не знает о session.Execute, config, промптах. Чистая абстракция для тестируемости.

### Независимость от других stories

RunWave не зависит от Stories 19-1 (ProgressReporter), 19-3 (Phase 2 prompt). Может разрабатываться параллельно. Используется в Story 19-4 (Phase 2 orchestration).

### Prerequisites

Нет прямых зависимостей на код. Только типы `EpicResult`/`WaveResult` определяются здесь.

### References

- [Source: docs/epics-plan-improvement.md#Story 3.2] — полные AC
- [Source: docs/architecture-plan-improvement.md#5.3] — Worker Pool + Failure Policy
- [Source: docs/architecture-plan-improvement.md#Decision 3] — WaveResult/EpicResult types
