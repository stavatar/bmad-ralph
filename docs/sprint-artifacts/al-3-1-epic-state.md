# Story AL-3.1: Epic State

Status: ready-for-dev

## Story

As a система,
I want сохранять и восстанавливать состояние выполнения эпиков,
so that при crash/перезапуске продолжать с текущего эпика без потери прогресса.

## Acceptance Criteria

**Given** `plan/state.go` содержит:
```go
type EpicState struct {
    Version    int      `json:"version"`
    CurrentEpic string  `json:"current_epic"`
    Wave       int      `json:"wave"`
    Completed  []string `json:"completed"`
    Status     string   `json:"status"`
}

func LoadState(path string) (*EpicState, error)
func SaveState(path string, state *EpicState) error
func ScanEpicProgress(dir string, epicIDs []string) (currentEpic string, completed []string, err error)
```

**AC-1:** `SaveState` записывает JSON через `writeAtomic` (temp file + rename) (FR32)

**AC-2:** `LoadState` на валидном JSON возвращает `*EpicState` (FR33)

**AC-3:** `LoadState` на corrupted JSON возвращает `ErrCorruptedState` (FR35)

**AC-4:** `LoadState` на несуществующем файле возвращает `os.ErrNotExist` (не custom error)

**AC-5:** `ScanEpicProgress` итерирует по epicIDs, читает `sprint-tasks-{id}.md`, проверяет все задачи `[x]`. Первый незавершённый = `currentEpic` (FR35 fallback)

**AC-6:** `ScanEpicProgress` при отсутствии per-epic файла считает epic незавершённым

**AC-7:** `SaveState`/`LoadState` round-trip: save -> load -> fields match

**AC-8:** JSON format: `json.MarshalIndent(state, "", "  ")` для readability

**AC-9:** `version: 1` в JSON -- forward-compatibility

**And** sentinel error в `state.go`:
```go
var ErrCorruptedState = errors.New("epic state file corrupted")
```

**And** error wrapping: `"plan: state: ..."`

**And** `state_test.go` содержит:
- `TestSaveState_LoadState_RoundTrip`
- `TestLoadState_CorruptedJSON`
- `TestLoadState_FileNotExist`
- `TestScanEpicProgress_MixedCompletion` -- 3 epics, 1 done, 1 partial, 1 missing file
- `TestScanEpicProgress_AllComplete`

**And** `go test -race ./plan/... -count=1` проходит

## Tasks / Subtasks

- [ ] Task 1: Создать `plan/state.go` с EpicState struct, sentinel error и функциями (AC: all)
  - [ ] 1.1 Определить `type EpicState struct` с полями Version, CurrentEpic, Wave, Completed, Status и JSON tags
  - [ ] 1.2 Определить sentinel error: `var ErrCorruptedState = errors.New("epic state file corrupted")`
  - [ ] 1.3 Реализовать `func SaveState(path string, state *EpicState) error`
    - [ ] 1.3.1 Сериализация через `json.MarshalIndent(state, "", "  ")` (AC-8)
    - [ ] 1.3.2 Запись через `writeAtomic(path, data)` из `plan/plan.go` (same package) (AC-1)
    - [ ] 1.3.3 Error wrapping: `fmt.Errorf("plan: state: save: %w", err)`
  - [ ] 1.4 Реализовать `func LoadState(path string) (*EpicState, error)`
    - [ ] 1.4.1 `os.ReadFile(path)` -- при `os.ErrNotExist` возвращать unwrapped `os.ErrNotExist` (AC-4)
    - [ ] 1.4.2 `json.Unmarshal` -- при ошибке возвращать `ErrCorruptedState` wrapped (AC-3)
    - [ ] 1.4.3 Distinguish `os.IsNotExist` от других file errors (permission, is-a-directory) -- другие errors wrappen как `"plan: state: load: %w"` (code-quality-patterns rule)
    - [ ] 1.4.4 Error wrapping: `fmt.Errorf("plan: state: load: %w", err)`
  - [ ] 1.5 Реализовать `func ScanEpicProgress(dir string, epicIDs []string) (currentEpic string, completed []string, err error)`
    - [ ] 1.5.1 Итерация по epicIDs в порядке переданного slice
    - [ ] 1.5.2 Для каждого epic: читать `filepath.Join(dir, "sprint-tasks-"+id+".md")` через `os.ReadFile`
    - [ ] 1.5.3 При `os.ErrNotExist` -- считать epic незавершённым (AC-6)
    - [ ] 1.5.4 При других file errors -- вернуть error с wrapping `"plan: state: scan: %w"`
    - [ ] 1.5.5 Проверка всех задач `[x]`: использовать `config.TaskOpen` ("- [ ]") -- если найдена хотя бы одна открытая задача, epic незавершён
    - [ ] 1.5.6 Первый незавершённый epic = `currentEpic`, все предыдущие = `completed`
    - [ ] 1.5.7 Если все epic завершены: `currentEpic = ""`, `completed = epicIDs`
- [ ] Task 2: Создать `plan/state_test.go` с table-driven тестами (AC: all)
  - [ ] 2.1 `TestSaveState_LoadState_RoundTrip` -- save -> load -> deep equal всех полей (AC-7, AC-9)
  - [ ] 2.2 `TestLoadState_CorruptedJSON` -- невалидный JSON -> `errors.Is(err, ErrCorruptedState)` (AC-3)
  - [ ] 2.3 `TestLoadState_FileNotExist` -- несуществующий path -> `errors.Is(err, os.ErrNotExist)` (AC-4)
  - [ ] 2.4 `TestLoadState_FileReadError` -- file-as-directory -> error != ErrCorruptedState, != os.ErrNotExist (code-quality rule: test non-NotExist errors)
  - [ ] 2.5 `TestScanEpicProgress_MixedCompletion` -- 3 epics: 1 all [x], 1 partial (has [ ]), 1 missing file -> currentEpic = partial, completed = [first] (AC-5, AC-6)
  - [ ] 2.6 `TestScanEpicProgress_AllComplete` -- all epics have all [x] -> currentEpic = "", completed = all (AC-5)
  - [ ] 2.7 `TestScanEpicProgress_EmptyList` -- empty epicIDs -> currentEpic = "", completed = nil
  - [ ] 2.8 `TestSaveState_WriteAtomicVerify` -- verify JSON format: indented, contains `"version": 1` (AC-8, AC-9)
  - [ ] 2.9 All error tests: verify `strings.Contains(err.Error(), "plan: state:")` (error message content)
  - [ ] 2.10 `go test -race ./plan/... -count=1` проходит

## Dev Notes

### EpicState JSON Schema (AD-8)

```json
{
  "version": 1,
  "current_epic": "user-api",
  "wave": 2,
  "completed": ["auth-system"],
  "status": "in_progress"
}
```

- `version: 1` -- forward-compatibility для Growth (zero cost сейчас)
- `completed` array -- для skip logic при повторном запуске
- `status` -- `"in_progress"` / `"completed"`
- Записывается через `writeAtomic` (temp file + rename)
- При corruption/отсутствии: warning в stderr, fallback через `ScanEpicProgress`

### writeAtomic -- доступ из same package

`writeAtomic()` определён в `plan/plan.go` как unexported function. Доступен из `state.go` (same package `plan`). НЕ нужно дублировать или реэкспортировать.

```go
// в plan/plan.go уже есть:
func writeAtomic(path string, data []byte) error {
    dir := filepath.Dir(path)
    f, err := os.CreateTemp(dir, ".ralph-plan-*")
    // ... temp file + rename pattern
}
```

### ScanEpicProgress -- Fallback Scan

Используется как fallback при corrupted/отсутствующем `epic-state.json`. Итерация по epicIDs в wave order, чтение `sprint-tasks-{id}.md`, проверка всех задач `[x]`. Первый незавершённый = `currentEpic`.

```go
func ScanEpicProgress(dir string, epicIDs []string) (currentEpic string, completed []string, err error)
```

**Алгоритм:**
1. Для каждого epicID из slice:
   - Прочитать `sprint-tasks-{id}.md`
   - Если файл не существует -> epic незавершён
   - Если файл содержит хотя бы одну `"- [ ]"` (config.TaskOpen) -> epic незавершён
   - Иначе -> epic завершён
2. Первый незавершённый = `currentEpic`
3. Все до него = `completed`

### Error Wrapping

Prefix: `"plan: state: ..."` -- по конвенции проекта `"pkg: sub-scope: %w"`

```go
fmt.Errorf("plan: state: save: %w", err)     // SaveState errors
fmt.Errorf("plan: state: load: %w", err)      // LoadState general errors
fmt.Errorf("plan: state: load: %w", ErrCorruptedState)  // corrupted JSON
fmt.Errorf("plan: state: scan: %w", err)      // ScanEpicProgress errors
```

### LoadState -- os.ErrNotExist vs corrupted vs other errors

Три пути ошибок в LoadState:
1. **File not exist:** `errors.Is(err, os.ErrNotExist)` -- возвращать напрямую (orchestrator создаст fresh state)
2. **Corrupted JSON:** `json.Unmarshal` fails -- wrap с `ErrCorruptedState` (orchestrator вызовет ScanEpicProgress)
3. **Other file errors:** permission denied, is-a-directory -- wrap с `"plan: state: load:"`

Правило из code-quality-patterns: "Silent error swallowing: `os.ReadFile` errors should distinguish `os.IsNotExist` (expected) from other errors (permission, is-a-directory) -- don't return zero-value for all errors"

### Sentinel Error -- размещение

Sentinel `ErrCorruptedState` определяется в файле-владельце (`state.go`), не в `config/errors.go`. Проект размещает sentinels в файле логического scope (SRP). Проверить: нет дубликатов в `config/errors.go`.

### JSON Patterns

Первый JSON файл в проекте (все остальные -- YAML):
- `encoding/json` из stdlib
- `json.MarshalIndent(state, "", "  ")` для readability (AC-8)
- `json.Unmarshal` для parsing (не `json.NewDecoder` -- файл читается целиком через `os.ReadFile`)
- Нет новых зависимостей

### Testing Conventions

- **Naming:** `TestSaveState_LoadState_RoundTrip`, `TestLoadState_CorruptedJSON` и т.д.
- **Assertions:** Go stdlib, `if got != want { t.Errorf }`, без testify
- **Isolation:** `t.TempDir()` для каждого теста
- **Error tests:** `errors.Is(err, ErrCorruptedState)` -- не type assertions
- **Error message:** `strings.Contains(err.Error(), "plan: state:")` -- verify wrapping
- **Race:** `go test -race ./plan/... -count=1`
- **Round-trip:** save -> load -> compare ALL fields (не только counts)
- **Platform:** file-as-directory для non-NotExist error test (WSL/NTFS совместимо)

### ScanEpicProgress -- тестовые fixtures

Тест `TestScanEpicProgress_MixedCompletion` создаёт temp dir с файлами:
```
sprint-tasks-epic-1.md:  "- [x] Task 1\n- [x] Task 2"    -> done
sprint-tasks-epic-2.md:  "- [x] Task 1\n- [ ] Task 2"    -> partial (currentEpic)
(sprint-tasks-epic-3.md не существует)                      -> missing (незавершён)
```

Результат: `currentEpic = "epic-2"`, `completed = ["epic-1"]`

### filepath.Join для путей

Использовать `filepath.Join(dir, "sprint-tasks-"+id+".md")` для конструкции путей. НЕ string concatenation -- mixed separators на Windows/WSL (code-quality rule).

### Project Structure Notes

- `plan/state.go` -- новый файл в существующем пакете `plan/`
- Package `plan` уже содержит: `plan.go`, `merge.go`, `size.go`, `prompts/`
- `plan/` имеет доступ к `writeAtomic()` из `plan.go` (same package)
- Go module: `github.com/bmad-ralph/bmad-ralph`
- Imports: `encoding/json`, `errors`, `fmt`, `os`, `path/filepath`, `strings` + `github.com/bmad-ralph/bmad-ralph/config` (для `config.TaskOpen`)
- 0 новых внешних зависимостей

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ использовать `os.WriteFile` напрямую -- только через `writeAtomic()` (project invariant)
- НЕ использовать `os.Exit` в `plan/` -- только return error
- НЕ использовать `json.NewDecoder` с `os.Open` -- файлы маленькие, `os.ReadFile` + `json.Unmarshal`
- НЕ добавлять зависимость на `runner/` или другие пакеты кроме `config`
- НЕ дублировать sentinel в `config/errors.go` -- sentinel живёт в `state.go`
- НЕ возвращать zero-value при всех file errors -- различать NotExist vs corrupted vs other
- НЕ использовать string concatenation для путей -- только `filepath.Join`

### References

- [Source: docs/epics-alignment.md#Story 3.1: Epic State] -- AC, FR mapping
- [Source: docs/architecture-alignment.md#AD-8: epic-state.json Schema] -- JSON schema, fallback scan
- [Source: docs/architecture-alignment.md#Implementation Patterns] -- error wrapping, sentinel placement, writeAtomic
- [Source: docs/architecture-alignment.md#JSON Patterns] -- encoding/json conventions
- [Source: docs/project-context.md#Error Handling] -- wrapping conventions
- [Source: docs/project-context.md#Testing] -- table-driven, assertions, isolation
- [Source: docs/project-context.md#File I/O] -- os.ReadFile, writeAtomic
- [Source: .claude/rules/code-quality-patterns.md] -- silent error swallowing, filepath.Join

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
