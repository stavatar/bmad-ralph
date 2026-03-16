# Story AL-2.1: Worker Pool with SessionFunc Injection

Status: ready-for-dev

## Story

As a система,
I want запускать параллельные Claude-сессии через worker pool с функциональной инъекцией,
so that Phase 2 двухфазного планирования генерирует per-epic task файлы одновременно, сокращая время выполнения.

## Acceptance Criteria

**Given** `plan/pool.go` содержит типы и функцию:

```go
type SessionFunc func(ctx context.Context, epicID string, prompt string) ([]byte, error)

type EpicTask struct {
    ID         string
    Prompt     string
    OutputPath string
}

type Result struct {
    EpicID string
    Output []byte
    Err    error
}

func RunPool(ctx context.Context, tasks []EpicTask, fn SessionFunc, maxWorkers int) ([]Result, error)
```

**AC-1:** `RunPool` с 5 задачами и `maxWorkers=3` запускает не более 3 горутин одновременно (FR18).
- Семафор: `make(chan struct{}, maxWorkers)` — buffered channel.

**AC-2:** `RunPool` возвращает `[]Result` для всех задач — и успешных, и неудачных (FR19).
- Каждый `Result` содержит `EpicID` из `EpicTask.ID`.
- Ошибки отдельных задач НЕ прерывают выполнение остальных — ошибка записывается в `Result.Err`.

**AC-3:** При cancel context все горутины завершаются, `RunPool` возвращает partial results + context error (FR20).
- `RunPool` возвращает `[]Result` (partial — сколько успели собрать) и error (context error).
- Каждая горутина проверяет `ctx.Done()` перед запуском и при ошибке от `fn`.

**AC-4:** `RunPool` с пустым `[]EpicTask` возвращает `[]Result{}`, nil.
- Нет горутин, нет ожидания.

**AC-5:** Каждая горутина получает свою копию prompt data — no shared mutable state (NFR14).
- Итерационная переменная не шарится: передавать `task` как аргумент горутины или копировать в цикле.

**AC-6:** Результаты собираются через channel, не shared slice (NFR15).
- `results := make(chan Result, len(tasks))` — buffered channel.
- Collector goroutine или loop после `wg.Wait()` читает из channel.

**And** `sync.WaitGroup` для goroutine lifecycle.

**And** error wrapping: `"plan: pool: ..."` для любых ошибок, возвращаемых самим `RunPool` (не ошибки `SessionFunc` — те записываются в `Result.Err` as-is).

**And** `pool_test.go` содержит:
- `TestRunPool_AllSuccess` — 3 tasks, all succeed, verify len(results)==3, all Err==nil
- `TestRunPool_PartialFailure` — 1 of 3 fails, verify results contain error for failed task, success for others
- `TestRunPool_ContextCancel` — cancel mid-execution, verify partial results + context error
- `TestRunPool_EmptyTasks` — empty input, verify empty result
- `TestRunPool_MaxWorkersSaturation` — verify concurrency limit via atomic counter + time coordination

**And** mock helpers в `pool_test.go`:
- `successFunc` — всегда возвращает `[]byte("ok")`
- `failFunc` — всегда возвращает `fmt.Errorf("mock fail")`
- `slowFunc(d time.Duration) SessionFunc` — controllable delay для concurrency behavior testing

**And** `go test -race ./plan/... -count=1` проходит.

## Tasks / Subtasks

- [ ] Task 1: Create `plan/pool.go` with types and `RunPool` function (AC: 1-6)
  - [ ] Define `SessionFunc`, `EpicTask`, `Result` types
  - [ ] Implement `RunPool` with semaphore (`make(chan struct{}, maxWorkers)`)
  - [ ] Implement `sync.WaitGroup` for goroutine lifecycle
  - [ ] Implement channel-based result collection (`make(chan Result, len(tasks))`)
  - [ ] Handle empty tasks early return (AC-4)
  - [ ] Handle context cancellation: check `ctx.Done()` before semaphore acquire and wrap fn calls (AC-3)
  - [ ] Ensure loop variable safety — pass task as goroutine arg (AC-5)
  - [ ] Error wrapping with `"plan: pool: ..."` prefix for pool-level errors
- [ ] Task 2: Create `plan/pool_test.go` with all test scenarios (AC: all)
  - [ ] Implement `successFunc`, `failFunc`, `slowFunc` mock helpers
  - [ ] `TestRunPool_AllSuccess` — 3 tasks succeed, verify all results
  - [ ] `TestRunPool_PartialFailure` — mixed success/failure
  - [ ] `TestRunPool_ContextCancel` — cancel during execution
  - [ ] `TestRunPool_EmptyTasks` — edge case
  - [ ] `TestRunPool_MaxWorkersSaturation` — verify max concurrency via atomic counter
- [ ] Task 3: Run `go test -race ./plan/... -count=1` and verify pass

## Dev Notes

### Architecture & Design Decisions

- **AD-9:** Функциональная инъекция `SessionFunc` — не interface. KISS для единственного use case. Тестируется через mock functions.
- **AD-2:** Internal channel collection, external `[]Result`. Caller не знает про concurrency internals.
- `maxWorkers` — параметр (не hardcode). Caller передаёт exported `MaxConcurrency = 3` (определяется в Story AL-2.3).
- Pool НЕ логирует (Enforcement #10) — возвращает `[]Result`, `cmd/ralph/` обрабатывает.
- Pool НЕ пишет файлы — caller решает что делать с `Result.Output`.

### Implementation Pattern

```go
func RunPool(ctx context.Context, tasks []EpicTask, fn SessionFunc, maxWorkers int) ([]Result, error) {
    if len(tasks) == 0 {
        return []Result{}, nil
    }

    sem := make(chan struct{}, maxWorkers)
    resultCh := make(chan Result, len(tasks))
    var wg sync.WaitGroup

    for _, task := range tasks {
        wg.Add(1)
        go func(t EpicTask) {
            defer wg.Done()
            // Check context before acquiring semaphore
            select {
            case <-ctx.Done():
                resultCh <- Result{EpicID: t.ID, Err: ctx.Err()}
                return
            case sem <- struct{}{}:
            }
            defer func() { <-sem }()

            output, err := fn(ctx, t.ID, t.Prompt)
            resultCh <- Result{EpicID: t.ID, Output: output, Err: err}
        }(task)
    }

    // Close channel after all goroutines complete
    go func() {
        wg.Wait()
        close(resultCh)
    }()

    results := make([]Result, 0, len(tasks))
    for r := range resultCh {
        results = append(results, r)
    }

    // Check if context was cancelled
    if ctx.Err() != nil {
        return results, fmt.Errorf("plan: pool: %w", ctx.Err())
    }
    return results, nil
}
```

### Concurrency Safety Rules

1. **No shared mutable state:** каждая горутина получает `t EpicTask` как аргумент (копия).
2. **Channel collection only:** `resultCh` — buffered, размер = len(tasks), никаких shared slices.
3. **Semaphore pattern:** `sem <- struct{}{}` блокирует, `<-sem` в defer освобождает.
4. **Context check:** перед acquire семафора — `select` с `ctx.Done()`.
5. **WaitGroup + close(resultCh):** гарантирует что `range resultCh` завершится.
6. **`go test -race`:** обязателен (NFR10).

### Error Handling Strategy

- **fn returns error:** записывается в `Result.Err` — pool продолжает работу. Caller решает что делать.
- **ctx cancelled:** горутины проверяют `ctx.Done()` и записывают `ctx.Err()` в `Result.Err`. `RunPool` возвращает partial results + `fmt.Errorf("plan: pool: %w", ctx.Err())`.
- **Pool-level error wrapping:** только `"plan: pool: ..."` — для ошибок самого pool (context cancellation). Ошибки fn не перезаворачиваются.

### Test Strategy

**Mock helpers:**
```go
func successFunc(_ context.Context, _ string, _ string) ([]byte, error) {
    return []byte("ok"), nil
}

func failFunc(_ context.Context, _ string, _ string) ([]byte, error) {
    return nil, fmt.Errorf("mock fail")
}

func slowFunc(d time.Duration) SessionFunc {
    return func(ctx context.Context, _ string, _ string) ([]byte, error) {
        select {
        case <-ctx.Done():
            return nil, ctx.Err()
        case <-time.After(d):
            return []byte("slow ok"), nil
        }
    }
}
```

**MaxWorkersSaturation test:** использовать `sync/atomic` counter для отслеживания текущего числа горутин:
```go
var running int64
fn := func(ctx context.Context, _ string, _ string) ([]byte, error) {
    cur := atomic.AddInt64(&running, 1)
    defer atomic.AddInt64(&running, -1)
    if cur > int64(maxWorkers) {
        return nil, fmt.Errorf("concurrency limit exceeded: %d > %d", cur, maxWorkers)
    }
    time.Sleep(50 * time.Millisecond) // hold slot
    return []byte("ok"), nil
}
```

**Polling loops:** `time.Sleep(time.Millisecond)` в busy-wait (project rule из `.claude/rules/test-mocks-infra.md`).

### Project Structure Notes

- Новый файл `plan/pool.go` — в существующем пакете `plan/`
- Новый файл `plan/pool_test.go`
- Нет новых зависимостей — только `context`, `fmt`, `sync` из stdlib
- Dependency direction: `plan/` не импортирует `runner/`, `bridge/`, `cmd/ralph/`
- `writeAtomic()` из `plan/plan.go` доступен (same package), но pool его НЕ вызывает — pool возвращает данные, caller пишет
- `MaxConcurrency = 3` определяется в Story AL-2.3 в `plan/plan.go`, здесь НЕ создаётся

### Existing Code Awareness

- `plan/plan.go` уже содержит: `Run()`, `GeneratePrompt()`, `GenerateReviewPrompt()`, `writeAtomic()`, types `PlanInput`, `PlanOpts`, `templateData`
- `plan/merge.go` — `MergeInto()` pure function
- `plan/size.go` — `CheckSize()` pure function
- Паттерн project: все функции в `plan/` — pure или stateless. Pool следует этому паттерну.
- Error wrapping convention в package: `"plan: <sub-scope>: ..."` — для pool это `"plan: pool: ..."`

### Anti-Patterns to Avoid

- НЕ использовать shared slice для сбора результатов — только channel
- НЕ использовать `sync.Mutex` для Result slice — channel проще и безопаснее
- НЕ логировать внутри pool — Enforcement #10
- НЕ читать/писать файлы в pool — caller решает
- НЕ hardcode maxWorkers — принимать как параметр
- НЕ перезаворачивать ошибки от `fn` — записывать as-is в `Result.Err`
- НЕ использовать `context.TODO()` — принимать ctx от caller
- НЕ забыть `go test -race` — concurrency code требует race detector

### References

- [Source: docs/architecture-alignment.md#AD-9] — Worker Pool Signature
- [Source: docs/architecture-alignment.md#AD-2] — Internal channel collection
- [Source: docs/epics-alignment.md#Story 2.1] — Worker Pool AC и технические заметки
- [Source: docs/architecture-alignment.md#Concurrent Code Patterns] — SessionFunc contract
- [Source: docs/architecture-alignment.md#Enforcement] — #7 (context), #10 (no logging)
- [Source: docs/project-context.md#Anti-Patterns] — запрещённые паттерны
- [Source: .claude/rules/test-mocks-infra.md] — polling loops с time.Sleep(time.Millisecond)

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
