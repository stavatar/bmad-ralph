# Story AL-1.1: DAG & TopoSort

Status: ready-for-dev

## Story

As a система,
I want иметь структуру DAG и алгоритм Kahn's для топологической сортировки,
so that определять волновой порядок выполнения эпиков.

## Acceptance Criteria

**Given** `plan/dag.go` содержит:
```go
type DAG struct {
    Nodes     []string
    DependsOn map[string][]string // epicID -> []prerequisite IDs
}

func TopoSort(dag DAG) ([][]string, error)
```

**AC-1:** `TopoSort` на линейном DAG (A->B->C) возвращает `[[A], [B], [C]]` (FR15)

**AC-2:** `TopoSort` на diamond DAG (A->B, A->C, B->D, C->D) возвращает `[[A], [B,C], [D]]` -- B,C в одной волне (FR17)

**AC-3:** `TopoSort` на DAG с циклом (A->B->C->A) возвращает `ErrCycleDetected` (FR16)

**AC-4:** `TopoSort` с self-loop (A->A) возвращает `ErrCycleDetected` (FR16)

**AC-5:** `TopoSort` на пустом DAG возвращает `[][]string{}`, nil

**AC-6:** `TopoSort` с unknown dependency (A->X, X не в Nodes) возвращает `ErrUnknownDependency`

**AC-7:** `TopoSort` с isolated nodes (нет зависимостей) группирует все в волну 1 (FR17)

**AC-8:** `TopoSort` с duplicate dependencies дедуплицирует silently

**And** sentinel errors определены в `dag.go`:
```go
var ErrCycleDetected    = errors.New("cycle detected in epic dependency graph")
var ErrUnknownDependency = errors.New("epic depends on unknown epic id")
```

**And** error wrapping: `fmt.Errorf("plan: toposort: %w", err)`

**And** `dag_test.go` содержит table-driven тест `TestTopoSort_Scenarios` с 8 сценариями выше

**And** `go test -race ./plan/... -count=1` проходит

## Tasks / Subtasks

- [ ] Task 1: Создать `plan/dag.go` с DAG struct и sentinel errors (AC: all)
  - [ ] 1.1 Определить `type DAG struct` с `Nodes []string` и `DependsOn map[string][]string`
  - [ ] 1.2 Определить sentinel errors: `ErrCycleDetected`, `ErrUnknownDependency`
  - [ ] 1.3 Реализовать `func TopoSort(dag DAG) ([][]string, error)` -- Kahn's algorithm
  - [ ] 1.4 Внутри TopoSort: validation -- unknown dependencies (AC-6)
  - [ ] 1.5 Внутри TopoSort: дедупликация зависимостей (AC-8)
  - [ ] 1.6 Внутри TopoSort: reverse pass для in-degree (внутри функции, не в struct)
  - [ ] 1.7 Внутри TopoSort: BFS loop с wave grouping
  - [ ] 1.8 Внутри TopoSort: cycle detection -- оставшиеся nodes после BFS = цикл (AC-3, AC-4)
  - [ ] 1.9 Error wrapping: все errors через `fmt.Errorf("plan: toposort: %w", err)`
- [ ] Task 2: Создать `plan/dag_test.go` с table-driven тестами (AC: all)
  - [ ] 2.1 Table-driven `TestTopoSort_Scenarios` с 8 сценариями из AC-1..AC-8
  - [ ] 2.2 Проверка `errors.Is` для sentinel errors (AC-3, AC-4, AC-6)
  - [ ] 2.3 Проверка `strings.Contains` для error messages (project rule)
  - [ ] 2.4 Проверка порядка волн -- sort inner slices для deterministic comparison
  - [ ] 2.5 `go test -race ./plan/... -count=1` проходит

## Dev Notes

### Algorithm: Kahn's Topological Sort (~30 строк Go)

```
1. Build in-degree map from DependsOn (reverse pass)
2. Enqueue all nodes with in-degree 0 -> wave 1
3. BFS: for each node in current wave, decrement in-degree of dependents
4. Nodes reaching in-degree 0 -> next wave
5. Repeat until queue empty
6. If processed != total nodes -> cycle detected
```

**Ключевые решения (AD-6):**
- `DependsOn` (не `Edges`) -- natural mapping из YAML `depends_on`
- Reverse pass для in-degree внутри `TopoSort()`, не в структуре данных
- Unknown dependency -> error (иначе Kahn's даст неверный порядок)
- Self-loop -> error (частный случай cycle)
- Duplicate dependencies -> deduplicate silently

### Error Wrapping

Prefix: `"plan: toposort: ..."` -- по конвенции проекта `"pkg: sub-scope: %w"`

```go
fmt.Errorf("plan: toposort: %w", ErrCycleDetected)
fmt.Errorf("plan: toposort: %w", ErrUnknownDependency)
```

### Sentinel Errors -- размещение

Sentinels определяются в файле-владельце (`dag.go`), не в `config/errors.go`. Проект размещает sentinels в файле логического scope (SRP). Проверить: нет дубликатов в `config/errors.go`.

### Testing Conventions

- **Naming:** `TestTopoSort_Scenarios` -- table-driven с subtests
- **Assertions:** Go stdlib, `if got != want { t.Errorf }`, без testify
- **Error tests:** `errors.Is(err, ErrCycleDetected)` -- не type assertions
- **Error message:** `strings.Contains(err.Error(), "plan: toposort:")` -- verify wrapping
- **Wave order:** inner slices в каждой волне сортировать перед сравнением (DAG не гарантирует порядок внутри волны)
- **Race:** `go test -race ./plan/... -count=1`

### Project Structure Notes

- `plan/dag.go` -- новый файл в существующем пакете `plan/`
- Package `plan` уже содержит: `plan.go`, `merge.go`, `size.go`, `prompts/`
- `plan/` имеет доступ к `writeAtomic()` из `plan.go` (same package) -- для данной story не нужен
- Go module: `github.com/bmad-ralph/bmad-ralph`
- Imports: только stdlib (`errors`, `fmt`, `sort`)
- 0 новых зависимостей

### Тестовые данные для table-driven

| Scenario | Nodes | DependsOn | Expected Waves | Expected Error |
|----------|-------|-----------|----------------|----------------|
| linear A->B->C | [A,B,C] | B:[A], C:[B] | [[A],[B],[C]] | nil |
| diamond | [A,B,C,D] | B:[A], C:[A], D:[B,C] | [[A],[B,C],[D]] | nil |
| cycle A->B->C->A | [A,B,C] | A:[C], B:[A], C:[B] | nil | ErrCycleDetected |
| self-loop | [A] | A:[A] | nil | ErrCycleDetected |
| empty | [] | {} | [] | nil |
| unknown dep | [A] | A:[X] | nil | ErrUnknownDependency |
| isolated nodes | [A,B,C] | {} | [[A,B,C]] | nil |
| duplicate deps | [A,B] | B:[A,A] | [[A],[B]] | nil |

### Deterministic Wave Comparison

TopoSort не гарантирует порядок внутри волны (B,C vs C,B). Тест должен сортировать каждую внутреннюю слайсу перед сравнением:

```go
for _, wave := range got {
    sort.Strings(wave)
}
```

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ экспортировать in-degree computation -- это internal detail TopoSort
- НЕ использовать `os.Exit` в `plan/` -- только return error
- НЕ добавлять методы на DAG struct -- TopoSort это standalone function (project convention: pure functions)
- НЕ использовать `map[string]bool` для visited -- Kahn's algorithm использует in-degree countdown, не DFS visited set
- НЕ добавлять зависимость на другие пакеты -- только stdlib

### References

- [Source: docs/epics-alignment.md#Story 1.1: DAG & TopoSort] -- AC, FR mapping
- [Source: docs/architecture-alignment.md#AD-6: DAG Data Structure] -- struct design decisions
- [Source: docs/architecture-alignment.md#Implementation Patterns] -- error wrapping, sentinel placement
- [Source: docs/project-context.md#Error Handling] -- wrapping conventions
- [Source: docs/project-context.md#Testing] -- table-driven, golden files, assertions

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
