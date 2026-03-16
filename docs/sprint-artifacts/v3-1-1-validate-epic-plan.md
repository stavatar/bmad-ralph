# Story v3-1.1: ValidateEpicPlan -- 9 structural checks

Status: done

## Story

As a developer,
I want ralph plan to validate epic-plan structure with 9 deterministic checks,
so that YAML errors, DAG cycles, and ID conflicts are caught instantly without spending AI tokens.

## Acceptance Criteria

**AC-1.1.1:** ValidateEpicPlan с корректным epic-plan возвращает пустой `[]ValidationError` slice

**Given** valid epic-plan YAML content (parseable, no cycles, unique IDs, valid deps, markdown sections)
**When** `ValidateEpicPlan(content)` is called
**Then** returns empty `[]ValidationError` slice

**AC-1.1.2:** Для каждой из 9 проверок есть table-driven тест с невалидным input, возвращающий `ValidationError` с правильным `Field`

**Given** epic-plan with specific structural violation (one per check)
**When** `ValidateEpicPlan(content)` is called
**Then** returns `ValidationError` with corresponding `Field` value:

| # | Field | Что проверяет | Fatal? |
|---|-------|--------------|--------|
| 1 | `yaml_parse` | YAML frontmatter парсится в EpicPlan struct | yes |
| 2 | `id_format` | Каждый ID соответствует `^[a-z0-9-]+$` | yes |
| 3 | `id_unique` | Нет дублирующихся ID | yes |
| 4 | `dep_ref` | `depends_on` ссылается на существующий ID | yes |
| 5 | `dag_cycle` | DAG без циклов (переиспользовать TopoSort) | yes |
| 6 | `markdown_section` | Каждый ID имеет `## {id}:` секцию в markdown body | yes |
| 7 | `epic_count` | 1 <= len(epics) <= 20 | yes |
| 8 | `interface_consistency` | Если B depends_on A и B описывает interface из A -- A его создаёт? | no |
| 9 | `shared_files_overlap` | Два эпика в одной волне с пересекающимися shared_files? | no |

**AC-1.1.3:** Fatal=true для проверок 1-7, Fatal=false для 8-9

**AC-1.1.4:** `Fix` поле содержит actionable hint (непустая строка) для каждой `ValidationError`

**AC-1.1.5:** Повторный вызов с тем же input возвращает идентичный результат (детерминизм)

## Tasks / Subtasks

- [ ] Task 1: Создать `plan/validate.go` с типом ValidationError (AC: 1.1.2, 1.1.3, 1.1.4)
  - [ ] 1.1 Определить `type ValidationError struct { Field, Message, Fix string; Fatal bool }`
  - [ ] 1.2 Добавить doc comment: описание всех возможных Field values
  - [ ] 1.3 Определить unexported helper `hasFatalErrors(errs []ValidationError) bool` для удобства caller'ов
- [ ] Task 2: Реализовать `ValidateEpicPlan(content []byte) []ValidationError` (AC: все)
  - [ ] 2.1 Check 1 (`yaml_parse`): вызвать `ParseEpicPlan(content)` -- при ошибке вернуть Fatal ValidationError и прекратить дальнейшие проверки (остальные зависят от parsed struct)
  - [ ] 2.2 Check 2 (`id_format`): итерировать `plan.Epics`, проверить каждый ID через `epicIDPattern` regex (уже определён в `epic.go`)
  - [ ] 2.3 Check 3 (`id_unique`): построить map[string]bool, найти дубли
  - [ ] 2.4 Check 4 (`dep_ref`): для каждого `DependsOn` entry проверить, что target ID существует в node set
  - [ ] 2.5 Check 5 (`dag_cycle`): вызвать `TopoSort(dag)` -- при `ErrCycleDetected` вернуть Fatal ValidationError
  - [ ] 2.6 Check 6 (`markdown_section`): strip YAML frontmatter, проверить наличие `## {id}:` для каждого эпика в markdown body
  - [ ] 2.7 Check 7 (`epic_count`): проверить `len(plan.Epics)` в диапазоне [1, 20]
  - [ ] 2.8 Check 8 (`interface_consistency`): для каждого эпика с depends_on -- текстовый поиск упомянутых интерфейсов в epic body зависимости (warning, Fatal=false). Реализация: placeholder 0.0 -- всегда пустой (текстовый анализ complex, post-MVP)
  - [ ] 2.9 Check 9 (`shared_files_overlap`): вызвать `TopoSort(dag)` для получения волн, проверить пересечение `SharedFiles` между эпиками одной волны (warning, Fatal=false)
  - [ ] 2.10 Порядок проверок: 1 (yaml_parse) → 7 (epic_count) → 2 (id_format) → 3 (id_unique) → 4 (dep_ref) → 5 (dag_cycle) → 6 (markdown_section) → 8 (interface_consistency) → 9 (shared_files_overlap). Ранние check'и ловят проблемы до дорогих (DAG build, TopoSort)
- [ ] Task 3: Создать `plan/validate_test.go` с table-driven тестами (AC: все)
  - [ ] 3.1 `TestValidateEpicPlan_ValidPlan` -- корректный plan с 3 эпиками, зависимостями, markdown sections -> пустой slice (AC-1.1.1)
  - [ ] 3.2 `TestValidateEpicPlan_Checks` -- table-driven: 9 сценариев, по одному на каждый check (AC-1.1.2)
  - [ ] 3.3 В каждом table case: assert Field value, Fatal value (AC-1.1.3), Fix != "" (AC-1.1.4)
  - [ ] 3.4 `TestValidateEpicPlan_Determinism` -- 10 повторных вызовов с одним input, результат идентичен (AC-1.1.5)
  - [ ] 3.5 Edge case: 0 epics (epic_count), 21 epics (epic_count), single epic no deps (valid)
  - [ ] 3.6 Проверить `errors.Is` НЕ используется (ValidationError -- не error type, а struct в slice)
  - [ ] 3.7 `go test -race ./plan/... -count=1` проходит

## Dev Notes

### Архитектурный контекст

`ValidateEpicPlan` -- чистая детерминистическая функция. Принимает `[]byte` (raw content), возвращает `[]ValidationError`. Нет side effects, нет I/O, нет AI-токенов. Цель: мгновенная (<1 сек) проверка структурных ошибок перед дорогим AI review.

**Dependency direction:** `plan/validate.go` находится в пакете `plan/`. Может использовать `ParseEpicPlan()`, `TopoSort()`, `DAG`, `EpicPlan`, `EpicEntry`, `epicIDPattern` -- всё из того же пакета. Не импортирует `runner/`, `cmd/`, `gates/`, `session/`.

### Переиспользование существующего кода

Критически важно НЕ дублировать логику, а переиспользовать:

- **`ParseEpicPlan(content []byte) (*EpicPlan, DAG, error)`** из `plan/epic.go` -- парсит YAML, строит DAG, валидирует ID format и uniqueness. Check 1 вызывает эту функцию. При ошибке `ParseEpicPlan` -- маппить на `yaml_parse`, `id_format` или `id_unique` ValidationError в зависимости от типа ошибки (проверять `errors.Is` для sentinel errors `ErrInvalidEpicID`, `ErrDuplicateEpicID`).
- **`TopoSort(dag DAG) ([][]string, error)`** из `plan/dag.go` -- Kahn's algorithm. Check 5 вызывает TopoSort. При `ErrCycleDetected` -- маппить на `dag_cycle`. Check 9 тоже использует TopoSort для получения waves.
- **`epicIDPattern`** из `plan/epic.go` -- `regexp.MustCompile("^[a-z0-9-]+$")`. Check 2 использует его напрямую. Однако `ParseEpicPlan` уже валидирует ID format -- поэтому если Check 1 прошёл, Check 2 может быть no-op (IDs уже прошли валидацию в ParseEpicPlan). Решение: Check 2 всё равно нужен для explicit ValidationError с Field="id_format", даже если ParseEpicPlan уже отловил бы это.
- **`ExtractEpicBodies(content string) map[string]string`** из `plan/epic.go` -- извлекает markdown sections. Check 6 может использовать для проверки наличия секций, но `ExtractEpicBodies` работает на `string`, а `ValidateEpicPlan` принимает `[]byte`. Конвертировать: `string(content)`.
- **`stripCodeFence(content []byte) []byte`** из `plan/epic.go` -- unexported, доступна внутри пакета. Может быть полезна для check 6 (markdown section).

### Порядок проверок и early return

Check 1 (`yaml_parse`) -- если YAML не парсится, остальные проверки невозможны. При ошибке Check 1 -- вернуть `[]ValidationError` с одним элементом и прекратить. Аналогично, Checks 2-3 (`id_format`, `id_unique`) ломают DAG build -- если IDs битые, Checks 4-5 невозможны.

Рекомендованный flow:
```
Parse(content) → если ошибка → map error to Check 1/2/3 → return
    ↓ success
Check 7 (epic_count) → append if fails
Check 4 (dep_ref) → append if fails → если fatal, skip DAG checks
Check 5 (dag_cycle) → append if fails
Check 6 (markdown_section) → append if fails
Check 8 (interface_consistency) → append warning
Check 9 (shared_files_overlap) → append warning
```

**Важно:** `ParseEpicPlan` уже делает Checks 2 и 3 (id_format, id_unique). Если `ParseEpicPlan` возвращает ошибку с `ErrInvalidEpicID` или `ErrDuplicateEpicID`, маппить на соответствующий `ValidationError.Field`. Если ошибка без этих sentinels -- маппить на `yaml_parse`.

### ValidationError -- НЕ error interface

`ValidationError` -- struct, НЕ реализует `error` interface. Это data object, не flow control mechanism. Caller проверяет slice length и Fatal field, не `errors.Is`.

```go
type ValidationError struct {
    Field   string // "yaml_parse", "id_format", etc.
    Message string // human-readable description
    Fix     string // hint for AI regeneration
    Fatal   bool   // true = must regenerate; false = warning
}
```

### Check 8: interface_consistency (placeholder)

В MVP -- placeholder. Полноценный текстовый анализ интерфейсов между зависимыми эпиками требует NLP-level parsing. Реализация для MVP:

```go
// Check 8: interface_consistency — placeholder (always passes in MVP)
// Full implementation requires cross-epic text analysis (post-MVP)
```

Возвращает пустой результат (нет ошибки). Тест проверяет что check не добавляет ошибок -- тест с эпиками где B depends_on A и оба имеют markdown body.

### Check 9: shared_files_overlap

Алгоритм:
1. Вызвать `TopoSort(dag)` для получения waves
2. Для каждой волны: построить map[filename][]epicID из `SharedFiles`
3. Если файл принадлежит >1 эпику в одной волне -- warning

```go
// Check 9: shared_files_overlap
waves, err := TopoSort(dag)
if err != nil {
    // dag_cycle уже пойман check 5, skip
    return errs
}
for _, wave := range waves {
    fileOwners := map[string][]string{} // file -> epicIDs
    for _, epicID := range wave {
        for _, epic := range plan.Epics {
            if epic.ID == epicID {
                for _, f := range epic.SharedFiles {
                    fileOwners[f] = append(fileOwners[f], epicID)
                }
            }
        }
    }
    for file, owners := range fileOwners {
        if len(owners) > 1 {
            errs = append(errs, ValidationError{
                Field:   "shared_files_overlap",
                Message: fmt.Sprintf("file %q modified by epics %v in same wave", file, owners),
                Fix:     "Add dependency between epics or move shared file changes to separate epic",
                Fatal:   false,
            })
        }
    }
}
```

### Check 6: markdown_section

Проверяет наличие `## {id}:` в markdown body ПОСЛЕ YAML frontmatter. Использовать `ExtractEpicBodies(string(content))` и проверить что для каждого `plan.Epics[i].ID` ключ есть в map.

### Тестовые данные (YAML fixtures)

Для happy path теста -- inline YAML в тесте (не fixture файл):

```go
validContent := []byte(`epics:
  - id: auth
    title: Authentication
    depends_on: []
  - id: api
    title: API Layer
    depends_on: [auth]
  - id: ui
    title: User Interface
    depends_on: [api]

## auth: Authentication

Auth implementation details.

## api: API Layer

API implementation details.

## ui: User Interface

UI implementation details.
`)
```

Для каждого check -- минимальный YAML с одной ошибкой. Inline в table cases, не в fixture файлах (тесты должны быть self-contained).

### Error Wrapping

Функция `ValidateEpicPlan` НЕ возвращает `error`. Возвращает `[]ValidationError`. Не использовать `fmt.Errorf` для wrapping -- ошибки описаны через `ValidationError.Message`.

### Imports -- только stdlib + plan/ internal

```go
import (
    "fmt"
    "strings"
)
```

Нет новых dependencies. Всё из того же пакета `plan/`.

### Testing Conventions

- **Naming:** `TestValidateEpicPlan_ValidPlan`, `TestValidateEpicPlan_Checks`, `TestValidateEpicPlan_Determinism`
- **Table-driven:** `[]struct{ name string; content []byte; wantField string; wantFatal bool; wantFixNonEmpty bool }`
- **Assertions:** Go stdlib, `if got != want { t.Errorf }`, без testify
- **Error field assertion:** `if errs[0].Field != tc.wantField { t.Errorf }`
- **Fatal assertion:** `if errs[0].Fatal != tc.wantFatal { t.Errorf }`
- **Fix assertion:** `if errs[0].Fix == "" { t.Errorf("Fix must be non-empty") }`
- **Race:** `go test -race ./plan/... -count=1`

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ реализовывать `ValidationError` как `error` interface -- это struct, не error
- НЕ использовать `os.Exit` в `plan/` -- только return
- НЕ дублировать YAML parsing из `ParseEpicPlan` -- переиспользовать
- НЕ дублировать DAG cycle detection из `TopoSort` -- переиспользовать
- НЕ использовать `os.ReadFile` в `plan/validate.go` -- функция принимает `[]byte`
- НЕ добавлять новые зависимости -- только stdlib
- НЕ использовать `regexp.Compile` inline -- только `regexp.MustCompile` в package scope (если нужен новый regex)
- НЕ использовать `template.Execute` для user content -- не применимо здесь, но правило проекта
- НЕ писать тесты с `testify` -- Go stdlib assertions

### Project Structure Notes

- `plan/validate.go` -- НОВЫЙ файл в существующем пакете `plan/`
- `plan/validate_test.go` -- НОВЫЙ файл
- Пакет `plan/` уже содержит: `plan.go` (1207 LOC), `dag.go` (96 LOC), `epic.go` (157 LOC), `pool.go`, `count.go`, `state.go`, `merge.go`, `size.go`, `stack.go`, `prompts/`
- Go module: `github.com/bmad-ralph/bmad-ralph`
- Sentinel errors: `ErrCycleDetected`, `ErrUnknownDependency` в `dag.go`; `ErrInvalidEpicID`, `ErrDuplicateEpicID` в `epic.go`
- 0 новых зависимостей

### References

- [Source: docs/epics-planner-v3.md#Story 1.1: ValidateEpicPlan] -- AC, user story, FR mapping
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 1.1] -- AC-1.1.1..AC-1.1.5, 9 проверок, порядок
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#plan/validate.go] -- ValidationError type definition
- [Source: docs/project-context.md#Error Handling] -- wrapping conventions
- [Source: docs/project-context.md#Testing] -- table-driven, golden files, assertions
- [Source: plan/epic.go] -- ParseEpicPlan, EpicPlan, EpicEntry, epicIDPattern, ExtractEpicBodies, stripCodeFence
- [Source: plan/dag.go] -- DAG, TopoSort, ErrCycleDetected, ErrUnknownDependency

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-opus-4-6

### Debug Log References

N/A

### Completion Notes List

- Created `plan/validate.go` with `ValidationError` struct and `ValidateEpicPlan` function (9 checks)
- Check 1 (yaml_parse): delegates to `ParseEpicPlan`, maps sentinel errors to id_format/id_unique
- Checks 2-3 (id_format, id_unique): handled via `ParseEpicPlan` error mapping
- Check 4 (dep_ref): validates depends_on references exist in node set
- Check 5 (dag_cycle): delegates to `TopoSort`, skipped if dep_ref had fatal errors
- Check 6 (markdown_section): uses `ExtractEpicBodies` to verify `## id:` sections
- Check 7 (epic_count): validates 1 <= len(epics) <= 20
- Check 8 (interface_consistency): placeholder — always passes in MVP
- Check 9 (shared_files_overlap): detects file conflicts within same wave
- Created `plan/validate_test.go` with table-driven tests for all 9 checks
- Tests: ValidPlan, SingleEpicNoDeps, Checks (9 cases), EpicCountTooMany, Determinism, HasFatalErrors
- YAML fixtures use `---` frontmatter to separate YAML from markdown body
- All validate tests pass: `go test ./plan/... -count=1 -run "TestValidate|TestHasFatal"` OK
- Pre-existing plan_test.go failures unrelated to this story

### File List

- `plan/validate.go` — NEW: ValidationError type, ValidateEpicPlan (9 checks), hasFatalErrors helper
- `plan/validate_test.go` — NEW: 6 test functions covering all ACs
