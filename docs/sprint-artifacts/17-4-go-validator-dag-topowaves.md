# Story 17.4: Go-валидатор DAG + TopoWaves

Status: done

## Story

As a разработчик,
I want детерминированную валидацию `epic_plan.md` до запуска Phase 2,
So that ошибки в DAG ловятся мгновенно без LLM-вызовов.

## Acceptance Criteria

1. **`ValidateEpicPlan(plan *EpicPlan) error`** выполняет 6 проверок:

2. **Проверка 1: Цикл в DAG** — `EpicPlan` с циклом (epic-1 → epic-2 → epic-1) → ошибка `"plan: validate: cycle in DAG"`

3. **Проверка 2: Двойной ownership shared_files** — `SharedFiles` с двумя owners для одного файла → ошибка с указанием файла и обоих owners
   - Примечание: `SharedFiles map[string]string` допускает только 1 owner по структуре (ключ→значение). Эта проверка верифицирует, что owner epic ID существует среди `Epics[].ID`

4. **Проверка 3: Пустое описание** — эпик с пустым `Description` → ошибка с указанием epic ID

5. **Проверка 4: Orphan dependency** — `DependsOn` ссылается на несуществующий epic ID → ошибка `"plan: validate: orphan dependency"` с указанием ID

6. **Проверка 5: FR coverage** — `AllFRs = ["FR1","FR2","FR3"]`, но union(epic.FRs) = ["FR1","FR2"] → ошибка с перечислением непокрытых FR: `"FR3"`

7. **Проверка 6: Нелоследовательные ID** — эпики с ID `epic-1, epic-3` (пропуск epic-2) → ошибка `"plan: validate: non-sequential IDs"`

8. **`TopoWaves(plan *EpicPlan) ([][]string, error)`** — self-contained функция:
   - Валидный EpicPlan без циклов → `[][]string` с волнами: wave[0] = независимые эпики, wave[1] = зависящие от wave[0], и т.д.
   - Эпики внутри каждой волны отсортированы по `sort.Strings` (детерминизм)
   - EpicPlan с циклом → ошибка (self-contained, без precondition)

9. **`ValidateEpicPlan` вызывает `TopoWaves` внутри себя** — проверка 1 (acyclicity) делегируется TopoWaves

10. **Test coverage для `validate.go` = 100%** — все 6 проверок + TopoWaves happy path/error имеют отдельные тест-кейсы

11. **`go test ./plan/... -count=1` проходит**

## Tasks / Subtasks

- [x] Task 1: Реализовать `TopoWaves` в `plan/validate.go` (AC: #8)
  - [x] Создать `plan/validate.go` (NEW)
  - [x] Kahn's algorithm: inDegree map + dependents map (~30 строк)
  - [x] `sort.Strings(wave)` для детерминированного порядка внутри волны
  - [x] Ошибка при цикле: `fmt.Errorf("plan: validate: cycle in DAG")`

- [x] Task 2: Реализовать `ValidateEpicPlan` (AC: #1-#7, #9)
  - [x] Проверка 1: Sequential IDs — epic-1, epic-2, ..., epic-N
  - [x] Проверка 2: Non-empty Description
  - [x] Проверка 3: Orphan deps — DependsOn references existing epic ID
  - [x] Проверка 4: SharedFiles owners — owner ID exists among Epics
  - [x] Проверка 5: FR coverage — union(epic.FRs) ⊇ AllFRs
  - [x] Проверка 6: DAG acyclicity — delegated to TopoWaves

- [x] Task 3: Написать тесты `plan/validate_test.go` (AC: #10, #11)
  - [x] `TestValidateEpicPlan_Valid` — happy path
  - [x] `TestValidateEpicPlan_CycleInDAG` — cycle epic-1 → epic-2 → epic-1
  - [x] `TestValidateEpicPlan_OrphanOwner` — SharedFiles owner не в Epics
  - [x] `TestValidateEpicPlan_EmptyDescription` — пустое Description
  - [x] `TestValidateEpicPlan_OrphanDependency` — DependsOn с несуществующим ID
  - [x] `TestValidateEpicPlan_FRCoverageGap` — AllFRs не покрыты union(FRs)
  - [x] `TestValidateEpicPlan_NonSequentialIDs` — пропуск в нумерации
  - [x] `TestTopoWaves_HappyPath` — линейный DAG и diamond DAG
  - [x] `TestTopoWaves_Cycle` — self-contained cycle detection
  - [x] `TestTopoWaves_Determinism` — порядок внутри волны = sort.Strings
  - [x] `TestTopoWaves_SingleEpic` — один эпик без зависимостей → одна волна
  - [x] `TestTopoWaves_AllIndependent` — N эпиков без зависимостей → одна волна

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** P5.2 (DAG validation + Kahn's algorithm), FR3 (sequential IDs), FR4 (Go-validator)
- **Файл:** `plan/validate.go` (NEW) — обе функции в одном файле (работают с одним графом)
- **Coverage:** 100% для validate.go — это единственный компонент с каскадным эффектом ошибки (некорректная валидация = все Phase 2 сессии наследуют дефект)
- **Dependency direction:** `plan/` зависит от `config`, не наоборот. validate.go импортирует только stdlib (`fmt`, `sort`, `strings`)

### Kahn's Algorithm (~30 строк)

```
inDegree: map[string]int       — epic_id → количество входящих рёбер
dependents: map[string][]string — epic_id → кто от него зависит

1. Инициализировать inDegree для всех эпиков (0)
2. Для каждого DependsOn: inDegree[epic]++, dependents[dep] = append(..., epic)
3. Цикл: найти все ID с inDegree==0 → wave, удалить из inDegree, уменьшить inDegree зависимых
4. Если wave пуст но inDegree не пуст → цикл
```

### TopoWaves — self-contained

`TopoWaves` возвращает ошибку при цикле без precondition "сначала вызови Validate". Это позволяет вызывать `TopoWaves` отдельно (например, в `cmd/ralph/` для runner epic scanner в Story 21-3).

### Проверка 2: SharedFiles ownership

`SharedFiles` имеет тип `map[string]string` (файл → owner_epic_id). По структуре Go map допускает только один owner на файл. Поэтому проверка 2 верифицирует не "два owners для одного файла" (невозможно в Go map), а что owner ID существует среди `Epics[].ID`. Это architectural invariant — если owner ID не соответствует реальному эпику, Phase 2 сгенерирует некорректный do-not-modify list.

### Проверка 6: Sequential IDs

Формат ID: `epic-N` где N — целое число от 1 до len(Epics). Проверка: парсить N из каждого ID, убедиться что набор = {1, 2, ..., len(Epics)} без пропусков. `strings.TrimPrefix(id, "epic-")` + `strconv.Atoi`.

### Порядок проверок

Рекомендуемый порядок в ValidateEpicPlan:
1. Sequential IDs (быстрая проверка формата)
2. Empty Description (быстрая проверка)
3. Orphan Dependencies (нужен набор valid IDs)
4. SharedFiles ownership (нужен набор valid IDs)
5. FR coverage (нужен AllFRs)
6. DAG acyclicity (вызов TopoWaves — самая дорогая проверка)

Однако конкретный порядок не специфицирован в AC — любой порядок допустим.

### Prerequisites

- Story 17-3: `EpicPlan` и `Epic` типы в `plan/epic.go`

### References

- [Source: docs/epics-plan-improvement.md#Story 1.4] — полные AC
- [Source: docs/architecture-plan-improvement.md#5.2] — DAG validation + Kahn's algorithm
- [Source: docs/architecture-plan-improvement.md#Decision 2] — EpicPlan/Epic data model

## Dev Agent Record

### Changes Made
1. **plan/validate.go** (NEW): `TopoWaves(plan *EpicPlan) ([][]string, error)` — Kahn's algorithm with sorted waves. `ValidateEpicPlan(plan *EpicPlan) error` — 6 structural checks: sequential IDs, non-empty description, orphan dependencies, SharedFiles ownership, FR coverage, DAG acyclicity.
2. **plan/validate_test.go** (NEW): 13 test cases across 7 test functions covering all validations + TopoWaves (happy path linear/diamond, cycle, determinism, single epic, all independent).

### Test Results
- `go test ./plan/... -count=1` — PASS (all tests pass)
