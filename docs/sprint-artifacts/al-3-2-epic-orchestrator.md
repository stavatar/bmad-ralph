# Story AL-3.2: Epic Orchestrator

Status: ready-for-dev

## Story

As a разработчик,
I want запустить `ralph run --epics` и выполнять задачи эпиков последовательно в волновом порядке,
so that зависимости между эпиками соблюдаются и каждый эпик получает минимальный контекст.

## Acceptance Criteria

**Given** `cmd/ralph/run.go` расширен новым `--epics` bool flag и orchestration loop:

**AC-1:** `ralph run --epics` -- новый bool flag в cobra, видимый в `--help` (FR21, FR22)

**AC-2:** При `--epics`:
- Читает `epic_plan.md` через `os.ReadFile` из `config.ProjectRoot`
- Вызывает `plan.ParseEpicPlan(content)` -> DAG
- Вызывает `plan.TopoSort(dag)` -> waves
- Вызывает `plan.LoadState(statePath)` -> recovery state (FR23)

**AC-3:** Выполняет эпики последовательно: wave 1 epic 1, wave 1 epic 2, ..., wave 2 epic 1, ... (FR24)

**AC-4:** Перед каждым эпиком:
- `os.ReadFile("sprint-tasks-{epic-id}.md")` -> `os.WriteFile("sprint-tasks.md", ...)` (FR25)

**AC-5:** После каждого эпика:
- `os.ReadFile("sprint-tasks.md")` -> `os.WriteFile("sprint-tasks-{epic-id}.md", ...)` (FR26)
- `plan.SaveState(statePath, updatedState)` (FR32)
- `os.Remove("review-findings.md")` -- ignore `os.ErrNotExist` (FR36)

**AC-6:** `runner.Run(ctx, cfg)` вызывается per-epic без модификации (FR27)

**AC-7:** `--epics` без `epic_plan.md` -> `ExitInputError` с сообщением "Run `ralph plan` first to generate epic_plan.md" (FR28)

**AC-8:** Завершённые эпики (все `[x]` в per-epic файле или в state.Completed) пропускаются (FR29)

**AC-9:** `--epics` + `--non-interactive` = auto-approve all gates (FR30)
- Примечание: `--non-interactive` не существует как отдельный flag; это реализуется через `cfg.GatesEnabled = false` или существующую логику runner. Уточнить: если в runner gates disabled = auto-approve, то AC-9 выполняется автоматически при `--gates=false`.

**AC-10:** Каждый `runner.Run()` вызов генерирует свой RunID -- метрики per-epic (FR31)

**AC-11:** При recovery (`LoadState` error handling):
- Если `os.ErrNotExist` -- начать с первого эпика (свежий запуск)
- Если corrupted -- `ScanEpicProgress` fallback, warning в stderr (FR33, FR35)
- Восстановить sprint-tasks.md из per-epic файла текущего эпика (FR34)

**AC-12:** Integration test мокает ТОЛЬКО Claude через `config.ClaudeCommand`, plan-functions (`ParseEpicPlan`, `TopoSort`, `LoadState`, `SaveState`) вызываются реальные

**AC-13:** Integration test сценарии:
- `two_epics_fresh_start` -- 2 эпика, wave order, sprint-tasks.md swap verified
- `recovery_from_state` -- epic-state.json с 1 completed, skip logic verified
- `missing_epic_plan` -- ExitInputError
- `corrupted_state_fallback` -- ScanEpicProgress path

**And** `go test -race ./cmd/ralph/... -count=1` проходит

## Tasks / Subtasks

- [ ] Task 1: Добавить `--epics` flag в cobra command (AC: 1)
  - [ ] 1.1 В `init()` добавить `runCmd.Flags().Bool("epics", false, "Execute epics in wave order from epic_plan.md")`
  - [ ] 1.2 В `buildCLIFlags` добавить обработку `--epics` flag -> `flags.EpicsMode = &v`
  - [ ] 1.3 Добавить `EpicsMode *bool` в `config.CLIFlags` struct (если ещё не добавлено)
  - [ ] 1.4 Добавить `EpicsMode bool` в `config.Config` struct (если ещё не добавлено)
- [ ] Task 2: Реализовать orchestration функцию `runEpics` (AC: 2-6, 8, 10, 11)
  - [ ] 2.1 Определить функцию `func runEpics(cmd *cobra.Command, cfg *config.Config) error`
  - [ ] 2.2 Читать `epic_plan.md`: `os.ReadFile(filepath.Join(cfg.ProjectRoot, "docs", "epic_plan.md"))`
  - [ ] 2.3 При `os.ErrNotExist` на `epic_plan.md` -- вернуть `&config.ExitCodeError{Code: config.ExitInputError, Err: ...}` (AC-7)
  - [ ] 2.4 `plan.ParseEpicPlan(content)` -> `epicPlan, dag, err`
  - [ ] 2.5 `plan.TopoSort(dag)` -> `waves, err`
  - [ ] 2.6 State recovery: `plan.LoadState(statePath)` с обработкой трёх путей (AC-11):
    - `os.ErrNotExist` -> fresh state
    - `plan.ErrCorruptedState` -> `plan.ScanEpicProgress` fallback + stderr warning
    - other error -> propagate
  - [ ] 2.7 Skip logic: пропустить эпики из `state.Completed` или где все задачи `[x]` (AC-8)
  - [ ] 2.8 Per-epic loop: copy sprint-tasks-{id}.md -> sprint-tasks.md (AC-4)
  - [ ] 2.9 Per-epic: `cfg.RunID = generateRunID()` перед каждым `runner.Run` (AC-10)
  - [ ] 2.10 Per-epic: `runner.Run(ctx, cfg)` (AC-6)
  - [ ] 2.11 Per-epic: copy sprint-tasks.md -> sprint-tasks-{id}.md (AC-5)
  - [ ] 2.12 Per-epic: `plan.SaveState(statePath, updatedState)` (AC-5)
  - [ ] 2.13 Per-epic: `os.Remove(filepath.Join(cfg.ProjectRoot, "review-findings.md"))` -- ignore `os.ErrNotExist` (AC-5)
  - [ ] 2.14 Sprint-tasks.md restore при recovery: если state.CurrentEpic != "" -- копировать sprint-tasks-{currentEpic}.md -> sprint-tasks.md до runner.Run (AC-11/FR34)
- [ ] Task 3: Интегрировать в `runRun` (AC: 1, 2)
  - [ ] 3.1 В `runRun` после `config.Load` проверить `cfg.EpicsMode`
  - [ ] 3.2 Если `true` -- вызвать `runEpics(cmd, cfg)` и вернуть результат
  - [ ] 3.3 Если `false` -- текущая логика без изменений
- [ ] Task 4: Создать integration тесты (AC: 12, 13)
  - [ ] 4.1 `TestRunEpics_TwoEpicsFreshStart` -- 2 epic plan, mock Claude, verify sprint-tasks swap и state file
  - [ ] 4.2 `TestRunEpics_RecoveryFromState` -- pre-existing epic-state.json с 1 completed, verify skip
  - [ ] 4.3 `TestRunEpics_MissingEpicPlan` -- no epic_plan.md -> ExitInputError
  - [ ] 4.4 `TestRunEpics_CorruptedStateFallback` -- corrupted JSON -> ScanEpicProgress path
  - [ ] 4.5 Все тесты используют `t.TempDir()`, mock Claude через `config.ClaudeCommand`, real plan functions
  - [ ] 4.6 `go test -race ./cmd/ralph/... -count=1` проходит

## Dev Notes

### Orchestrator Architecture (AD-1: Вариант D)

Orchestration loop живёт в `cmd/ralph/run.go` как composition code (~50 строк). Это composition root -- собрать компоненты, запустить. НЕ бизнес-логика.

```
cmd/ralph/run.go: if --epics:
  plan.ParseEpicPlan(content) -> plan.TopoSort(dag) -> plan.LoadState(file)
  for wave in waves:
    for epic in wave:
      if epic in completed -> skip
      copy sprint-tasks-{epic}.md -> sprint-tasks.md
      runner.Run(ctx, cfg)
      copy sprint-tasks.md -> sprint-tasks-{epic}.md
      plan.SaveState(file, ...)
      os.Remove("review-findings.md")
```

### Data Flow (AD-5)

```
1. os.ReadFile("docs/epic_plan.md")
2. plan.ParseEpicPlan(content) -> epicPlan, dag
3. plan.TopoSort(dag) -> waves [][]string
4. plan.LoadState("docs/epic-state.json") -> state (или fallback)
5. for wave := range waves:
     for _, epicID := range wave:
       if isCompleted(epicID, state) -> skip
       copy sprint-tasks-{epicID}.md -> sprint-tasks.md
       cfg.RunID = generateRunID()
       metrics, err := runner.Run(ctx, cfg)
       // handle metrics & err
       copy sprint-tasks.md -> sprint-tasks-{epicID}.md
       state.Completed = append(state.Completed, epicID)
       state.CurrentEpic = nextEpic
       state.Wave = currentWave
       plan.SaveState(statePath, state)
       os.Remove("review-findings.md") // ignore ErrNotExist
```

### File Paths (relative to cfg.ProjectRoot)

| File | Path | Operation |
|------|------|-----------|
| epic_plan.md | `docs/epic_plan.md` | Read (input) |
| epic-state.json | `docs/epic-state.json` | Read/Write (state) |
| sprint-tasks.md | `sprint-tasks.md` | Read/Write (swap) |
| sprint-tasks-{id}.md | `sprint-tasks-{id}.md` | Read/Write (per-epic) |
| review-findings.md | `review-findings.md` | Remove (cleanup) |

**Примечание:** Точные пути per-epic файлов определяются тем, где plan phase 2 записывает их. Проверить Story 2.3 при реализации -- вероятно в root проекта или в docs/.

### Copy Pattern (Enforcement #9)

```go
// Copy sprint-tasks-{epic}.md -> sprint-tasks.md
data, err := os.ReadFile(filepath.Join(cfg.ProjectRoot, fmt.Sprintf("sprint-tasks-%s.md", epicID)))
if err != nil {
    return fmt.Errorf("ralph: run epics: read per-epic tasks: %w", err)
}
if err := os.WriteFile(filepath.Join(cfg.ProjectRoot, "sprint-tasks.md"), data, 0644); err != nil {
    return fmt.Errorf("ralph: run epics: write sprint-tasks: %w", err)
}
```

НЕ atomic -- source (per-epic file) не теряется при crash. `writeAtomic` только для `epic-state.json`.

### State Recovery (AD-8, FR33-35)

Три пути при `LoadState`:

1. **`os.ErrNotExist`** -- свежий запуск. Создать initial state:
```go
state := &plan.EpicState{Version: 1, Status: "in_progress"}
```

2. **`plan.ErrCorruptedState`** -- fallback через `ScanEpicProgress`:
```go
fmt.Fprintf(os.Stderr, "WARNING: corrupted epic state, scanning progress...\n")
currentEpic, completed, err := plan.ScanEpicProgress(cfg.ProjectRoot, allEpicIDs)
state = &plan.EpicState{Version: 1, CurrentEpic: currentEpic, Completed: completed, Status: "in_progress"}
```

3. **Other errors** -- propagate:
```go
return fmt.Errorf("ralph: run epics: load state: %w", err)
```

### Skip Logic (FR29)

Epic считается завершённым если:
- `epicID` в `state.Completed` slice, ИЛИ
- per-epic файл существует и все задачи помечены `[x]` (нет `config.TaskOpen` == `"- [ ]"`)

```go
func isEpicCompleted(epicID string, state *plan.EpicState, projectRoot string) bool {
    for _, c := range state.Completed {
        if c == epicID { return true }
    }
    // Fallback: check per-epic file
    data, err := os.ReadFile(filepath.Join(projectRoot, fmt.Sprintf("sprint-tasks-%s.md", epicID)))
    if err != nil { return false }
    return !strings.Contains(string(data), config.TaskOpen)
}
```

### Error Wrapping

Prefix: `"ralph: run epics: ..."` -- по конвенции `"cmd-level-prefix: operation: %w"`.

```go
fmt.Errorf("ralph: run epics: parse epic plan: %w", err)
fmt.Errorf("ralph: run epics: toposort: %w", err)
fmt.Errorf("ralph: run epics: load state: %w", err)
fmt.Errorf("ralph: run epics: read per-epic tasks: %w", err)
fmt.Errorf("ralph: run epics: write sprint-tasks: %w", err)
```

### Exit Codes

Exit codes определяются ТОЛЬКО в `cmd/ralph/`. Для `--epics` без `epic_plan.md`:

```go
return &config.ExitCodeError{
    Code: config.ExitInputError,
    Err:  fmt.Errorf("ralph: run epics: epic_plan.md not found: run `ralph plan` first"),
}
```

### runner.Run Invocation

`runner.Run(ctx, cfg)` вызывается as-is, без модификации. Runner работает с `sprint-tasks.md` в `cfg.ProjectRoot`. Orchestrator подменяет этот файл перед запуском каждого эпика.

Возвращает `(*RunMetrics, error)` -- metrics записываются per-epic (каждый вызов с новым RunID).

### Metrics per-epic (FR31)

Перед каждым `runner.Run`:
```go
cfg.RunID = generateRunID()
```

Metrics report записывается для КАЖДОГО эпика отдельно в `writeRunReport`. Summary для каждого можно выводить inline.

### Integration Test Strategy

Mock ТОЛЬКО Claude через `config.ClaudeCommand` -- подставляет mock binary. Plan functions (`ParseEpicPlan`, `TopoSort`, `LoadState`, `SaveState`) -- реальные.

Паттерн из `runner/runner_integration_test.go`:
- `t.TempDir()` для изоляции
- Создать epic_plan.md fixture, per-epic sprint-tasks файлы
- Установить `cfg.ClaudeCommand` на mock binary
- Вызвать `runEpics` напрямую (или через cobra)
- Проверить: sprint-tasks.md содержимое, epic-state.json, порядок вызовов

### Existing run.go Structure

`run.go` содержит:
- `runCmd` cobra command
- `init()` с flag registration
- `runRun()` -- main handler
- `buildCLIFlags()` -- flag to config mapping
- `writeRunReport()` -- JSON metrics writer
- `formatSummary()` -- text summary formatter
- `formatTokens()` -- token count formatter
- `generateRunID()` -- UUID v4 generator

Orchestration code добавляется как:
1. Новый flag `--epics` в `init()`
2. Обработка в `buildCLIFlags()`
3. Branch в `runRun()`: if `cfg.EpicsMode` -> `runEpics()`
4. Новая функция `runEpics()` (~50 строк)

### Dependencies Required

Imports для orchestration:
- `github.com/bmad-ralph/bmad-ralph/plan` -- ParseEpicPlan, TopoSort, LoadState, SaveState, ScanEpicProgress, EpicState, ErrCorruptedState
- `github.com/bmad-ralph/bmad-ralph/config` -- ExitCodeError, ExitInputError, TaskOpen (для skip check)
- `github.com/bmad-ralph/bmad-ralph/runner` -- Run (уже импортирован)
- `os`, `path/filepath`, `fmt`, `errors`, `strings` -- stdlib

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ создавать отдельный пакет для orchestration (AD-1: composition root в cmd/ralph/)
- НЕ импортировать `plan/` из `runner/` или наоборот
- НЕ модифицировать `runner.Run()` signature или поведение
- НЕ использовать `writeAtomic` для copy sprint-tasks (Enforcement #9: os.ReadFile + os.WriteFile)
- НЕ использовать `os.Exit` -- только return error / ExitCodeError
- НЕ запускать горутины в orchestrator -- sequential execution (Enforcement #10)
- НЕ логировать из plan functions -- orchestrator решает вывод

### Project Structure Notes

- `cmd/ralph/run.go` -- единственный модифицируемый файл (+ run_test.go для integration tests)
- Package boundary: `cmd/ralph → runner, plan` (соответствует dependency direction)
- `plan/` functions уже существуют из Stories 1.1, 1.2, 1.3, 3.1
- `config.CLIFlags.EpicsMode` -- может потребовать добавления в `config/` (проверить при реализации)
- Если `config.CLIFlags` уже не имеет `EpicsMode` -- добавить minimal: field + wire in Load()

### References

- [Source: docs/epics-alignment.md#Story 3.2: Epic Orchestrator] -- AC, FR mapping
- [Source: docs/architecture-alignment.md#AD-1: Epic Orchestrator в cmd/ralph/run.go] -- composition root decision
- [Source: docs/architecture-alignment.md#AD-5: Data flow для epic execution] -- orchestration flow
- [Source: docs/architecture-alignment.md#AD-8: epic-state.json Schema] -- state format, recovery
- [Source: docs/architecture-alignment.md#Implementation Patterns] -- error wrapping, copy pattern, cleanup
- [Source: docs/architecture-alignment.md#Enforcement rules] -- #9 copy files, #10 no logging in pool
- [Source: docs/project-context.md#Architecture] -- dependency direction, exit codes
- [Source: docs/project-context.md#Error Handling] -- wrapping conventions
- [Source: docs/project-context.md#Testing] -- table-driven, mock Claude, t.TempDir()
- [Source: docs/sprint-artifacts/al-3-1-epic-state.md] -- previous story: EpicState, LoadState, SaveState, ScanEpicProgress
- [Source: cmd/ralph/run.go] -- existing structure, runRun, buildCLIFlags, generateRunID

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
