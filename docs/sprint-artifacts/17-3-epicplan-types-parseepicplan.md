# Story 17.3: EpicPlan/Epic типы + ParseEpicPlan

Status: done

## Story

As a разработчик,
I want парсить `epic_plan.md` с YAML frontmatter в Go-структуры,
So that Phase 2 и валидатор работают с типизированными данными.

## Acceptance Criteria

1. **`EpicPlan` struct определён в `plan/epic.go`** с полями:
   - `Epics []Epic` (`yaml:"epics"`)
   - `SharedFiles map[string]string` (`yaml:"shared_files"`) — file_path → owner_epic_id
   - `AllFRs []string` (`yaml:"all_frs"`) — полный список FR из PRD

2. **`Epic` struct определён в `plan/epic.go`** с полями:
   - `ID string` (`yaml:"id"`) — формат "epic-1", "epic-2", ...
   - `Name string` (`yaml:"name"`) — slug: "auth", "api", "config"
   - `Description string` (`yaml:"description"`) — краткое описание
   - `DependsOn []string` (`yaml:"depends_on"`) — DAG edges
   - `FRs []string` (`yaml:"frs"`) — traceability: ["FR-1", "FR-2"]

3. **`ParseEpicPlan(content []byte) (*EpicPlan, error)` парсит корректный YAML frontmatter**:
   - Файл с корректным YAML frontmatter между `---` разделителями → `*EpicPlan` с заполненными полями

4. **Edge case: пустой frontmatter** — `---\n---` → ошибка `"plan: parse: empty frontmatter"`

5. **Edge case: отсутствует закрывающий `---`** → ошибка `"plan: parse: unclosed frontmatter"`

6. **Edge case: Markdown body содержит `---` (horizontal rule)** — парсер берёт ТОЛЬКО первые два `---`, остальное игнорируется

7. **Edge case: невалидный YAML** между delimiters → ошибка с wrapped `yaml.Unmarshal` error

8. **Edge case: nil/empty content** → ошибка `"plan: parse: unclosed frontmatter"` (нет opening `---`)

9. **Тесты в `plan/epic_test.go`** — table-driven с кейсами для каждого edge case (AC: #3-#8) + happy path с полными полями

10. **`go test ./plan/... -count=1` проходит**

## Tasks / Subtasks

- [x] Task 1: Определить типы `EpicPlan` и `Epic` (AC: #1, #2)
  - [x] Создать `plan/epic.go` (NEW) с `package plan`
  - [x] `EpicPlan` struct с yaml-тегами
  - [x] `Epic` struct с yaml-тегами
  - [x] Doc comments для каждого типа и поля

- [x] Task 2: Реализовать `ParseEpicPlan` (AC: #3-#8)
  - [x] Алгоритм: найти первый `---\n`, затем второй `---\n` → extract YAML block
  - [x] НЕ `strings.SplitN` по `---` (ломается на Markdown h-rules в body)
  - [x] `yaml.Unmarshal(yamlBlock, &plan)` → `*EpicPlan`
  - [x] Error wrapping: `fmt.Errorf("plan: parse: %w", err)` для YAML ошибок
  - [x] Dedicated error messages: `"plan: parse: empty frontmatter"`, `"plan: parse: unclosed frontmatter"`

- [x] Task 3: Написать тесты (AC: #9, #10)
  - [x] Создать `plan/epic_test.go` (NEW)
  - [x] Table-driven `TestParseEpicPlan_EdgeCases`:
    - happy path: все поля, multiple epics, SharedFiles, AllFRs
    - empty frontmatter: `---\n---\n`
    - unclosed frontmatter: `---\nepics:\n` без closing `---`
    - markdown h-rule in body: `---\nepics: []\n---\n\n---\n\nSome text`
    - invalid YAML: `---\n{invalid\n---`
    - nil content
    - empty content (`[]byte{}`)
  - [x] Verify YAML tag mapping: assert all struct fields are populated from YAML

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** D2 (Data Model), P5.1 (YAML frontmatter parsing)
- **FR2:** epic_plan.md содержит эпики, DAG, shared_files
- **Файл:** `plan/epic.go` (NEW) — в существующем пакете `plan/`
- **Dependency direction:** `plan/` зависит от `config`, не наоборот. `plan/` не импортирует `runner/`, `gates/`

### Алгоритм парсинга frontmatter

Architecture P5.1 описывает: split по `---` → `["", yamlBlock, markdownBody]`. Однако наивный `strings.Split` по `"---"` ломается когда Markdown body содержит horizontal rules (`---`). Правильный подход:

1. Найти первый `---\n` (или `---\r\n`) — должен быть в начале файла (возможно с leading whitespace)
2. Найти следующий `\n---\n` после первого delimiter
3. Extract YAML block между ними
4. Всё после второго delimiter = Markdown body (игнорируется)

Алгоритм: `bytes.Index` для поиска delimiters.

### ID формат

Epic ID: `"epic-1"` (числовой суффикс, сортируемый, человекочитаемый). Валидация формата ID — в Story 17-4 (ValidateEpicPlan), не здесь.

### Связь с другими stories

- Story 17-4 использует `EpicPlan` и `Epic` из этой story для валидации DAG
- Stories из Epic 18-21 используют `ParseEpicPlan()` для загрузки epic_plan.md

### References

- [Source: docs/epics-plan-improvement.md#Story 1.3] — полные AC
- [Source: docs/architecture-plan-improvement.md#Decision 2] — Data Model
- [Source: docs/architecture-plan-improvement.md#5.1] — Парсинг YAML Frontmatter

## Dev Agent Record

### Changes Made
1. **plan/epic.go** (NEW): Defined `EpicPlan` and `Epic` structs with YAML tags. Implemented `ParseEpicPlan(content []byte) (*EpicPlan, error)` — line-by-line frontmatter delimiter search, CRLF normalization, sentinel errors for empty/unclosed frontmatter.
2. **plan/epic_test.go** (NEW): Table-driven `TestParseEpicPlan_EdgeCases` with 10 cases: happy path (all fields, 2 epics, SharedFiles, AllFRs), empty frontmatter, unclosed frontmatter, markdown h-rule in body, invalid YAML, nil content, empty content, no opening delimiter, CRLF line endings, whitespace-only frontmatter.

### Test Results
- `go test ./plan/... -count=1` — PASS (all 10 edge case tests pass)
