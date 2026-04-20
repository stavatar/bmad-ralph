# Story 19.1: ProgressReporter

Status: done

## Story

As a разработчик,
I want видеть прогресс генерации в stderr,
So that я знаю текущую фазу, волну и статус каждого эпика.

## Acceptance Criteria

1. **`ProgressReporter` struct** в `plan/progress.go` (NEW) с `sync.Mutex` и `io.Writer` полями

2. **`NewProgressReporter(w io.Writer) *ProgressReporter`** — конструктор

3. **`PhaseStart(phase string)`** — записывает `"Phase 2 | ..."`-style сообщение

4. **`WaveStart(wave int, epics []string)`** — записывает `"Phase 2 | Wave 0 | epic-1, epic-4: starting (2 workers)"`

5. **`EpicStatus(epicID, status string, elapsed time.Duration)`** — записывает `"Phase 2 | Wave 0 | epic-1: done (23s)"`

6. **`WaveDone(wave int, succeeded, failed int)`** — записывает `"Phase 2 | Wave 0 | 2/2 succeeded"`

7. **`Failure(epicID string, exitCode int, reason string)`** — записывает `"Phase 2 | Wave 1 | epic-2: FAILED (exit 1): session timeout"`

8. **Thread-safety**: два goroutine одновременно вызывают методы → строки НЕ перемешиваются (mutex protection). Каждый метод: lock → fmt.Fprintf → unlock

9. **Failure diagnostics (FR22)**:
   - `context.DeadlineExceeded` → reason = "session timeout"
   - `exec.ExitError` → reason содержит exit code + stderr snippet

10. **Тесты в `plan/progress_test.go`**:
    - Формат вывода: каждый метод → проверка строки через `strings.Contains`
    - Thread-safety: два goroutine одновременно → все строки присутствуют, нет corrupted output
    - Failure diagnostics: timeout и exit error → корректный reason

11. **`go test ./plan/... -count=1` проходит**

## Tasks / Subtasks

- [x] Task 1: Создать `plan/progress.go` с `ProgressReporter` (AC: #1-#7)
  - [x] Struct: `mu sync.Mutex`, `writer io.Writer`, `phase string` (текущая фаза для prefix)
  - [x] `NewProgressReporter(w io.Writer) *ProgressReporter`
  - [x] `PhaseStart`: устанавливает текущую фазу, пишет сообщение
  - [x] `WaveStart`: `"%s | Wave %d | %s: starting (%d workers)\n"`
  - [x] `EpicStatus`: `"%s | Wave %d | %s: %s (%s)\n"`
  - [x] `WaveDone`: `"%s | Wave %d | %d/%d succeeded\n"`
  - [x] `Failure`: `"%s | Wave %d | %s: FAILED (exit %d): %s\n"`

- [x] Task 2: Написать тесты `plan/progress_test.go` (AC: #10, #11)
  - [x] `TestProgressReporter_FormatOutput` — table-driven: каждый метод → expected substring
  - [x] `TestProgressReporter_ThreadSafety` — два goroutine пишут одновременно в bytes.Buffer → все строки присутствуют
  - [x] `TestFailureReason_Diagnostics` — timeout reason, wrapped deadline, generic error
  - [x] `TestFailureReason_ExitError` — real exec.ExitError from failed command

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** P5.14, FR21 (прогресс в stderr), FR22 (failure diagnostics)
- **Файл:** `plan/progress.go` (NEW)
- **Thread-safety:** `sync.Mutex` защищает все записи — один lock per method call, не per line
- **Dependency direction:** `plan/` не импортирует `runner/`, `gates/`

### Формат вывода

```
Phase 1 | Generating epic_plan.md...
Phase 1 | Review #1: PASS
Phase 2 | Wave 0 | epic-1, epic-4: starting (2 workers)
Phase 2 | Wave 0 | epic-1: done (23s)
Phase 2 | Wave 0 | epic-4: done (31s)
Phase 2 | Wave 0 | 2/2 succeeded
Phase 2 | Wave 1 | epic-2: FAILED (exit 1): session timeout
Review 2 | Cross-epic check: PASS
```

### Thread-safety тест

Используем `bytes.Buffer` как writer. Два goroutine в цикле вызывают `EpicStatus`. После `sync.WaitGroup` → проверяем что `strings.Count(buf.String(), "epic-1:")` == N и `strings.Count(buf.String(), "epic-2:")` == N. Включить `time.Sleep(time.Millisecond)` в poll loop (паттерн из test-mocks-infra.md).

### Независимость от других stories

ProgressReporter не зависит от Stories 19-2/19-3/19-4 (worker pool, Phase 2). Может разрабатываться параллельно. Используется в Stories 19-2 (RunWave) и 19-4 (Phase 2 orchestration).

### References

- [Source: docs/epics-plan-improvement.md#Story 3.1] — полные AC
- [Source: docs/architecture-plan-improvement.md#5.14] — ProgressReporter

## Dev Agent Record

### Files Created
- `plan/progress.go` — ProgressReporter struct, NewProgressReporter, PhaseStart, WaveStart, EpicStatus, WaveDone, Failure, FailureReason
- `plan/progress_test.go` — 4 tests: format output (6 subtests), thread safety, failure diagnostics (3 subtests), exit error

### AC Coverage
- AC #1: ProgressReporter struct with sync.Mutex + io.Writer ✓
- AC #2: NewProgressReporter(w io.Writer) constructor ✓
- AC #3: PhaseStart writes phase-style message ✓
- AC #4: WaveStart writes epic list + worker count ✓
- AC #5: EpicStatus writes status + elapsed time ✓
- AC #6: WaveDone writes succeeded/total summary ✓
- AC #7: Failure writes FAILED + exit code + reason ✓
- AC #8: Thread-safety via mutex, tested with concurrent goroutines ✓
- AC #9: FailureReason: DeadlineExceeded → "session timeout", ExitError → exit code + stderr ✓
- AC #10: 4 test functions covering format, thread-safety, failure diagnostics ✓
- AC #11: go test ./plan/... -count=1 passes ✓

### Test Results
```
=== RUN   TestProgressReporter_FormatOutput      --- PASS (6 subtests)
=== RUN   TestProgressReporter_ThreadSafety       --- PASS
=== RUN   TestFailureReason_Diagnostics           --- PASS (3 subtests)
=== RUN   TestFailureReason_ExitError             --- PASS
ok  github.com/bmad-ralph/bmad-ralph/plan  0.243s
```
