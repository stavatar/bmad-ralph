# Story AL-1.2: FR Counter

Status: ready-for-dev

## Story

As a система планирования,
I want подсчитывать функциональные требования (FR) во входных документах через regex,
so that автоматически определять режим планирования (однофазный vs двухфазный) на основе порога.

## Acceptance Criteria

**Given** `plan/count.go` содержит:
```go
var frPattern = regexp.MustCompile(`(?mi)^[\s\-*]*FR[-.]?\d+`)

func CountFRs(content []byte) int {
    return len(frPattern.FindAll(content, -1))
}
```

1. **AC-1:** `CountFRs` на документе с `FR1`, `FR2`, `FR.3` возвращает 3
2. **AC-2:** `CountFRs` на документе с `INFRASTRUCTURE` (содержит "FR") возвращает 0 — `^` anchor не матчит внутри слов
3. **AC-3:** `CountFRs` на документе с `- FR1`, `* FR2`, `  FR3` (разные list markers) возвращает 3
4. **AC-4:** `CountFRs` на пустом `[]byte{}` возвращает 0
5. **AC-5:** `CountFRs` на документе с `FR-1`, `FR.2` (разные разделители) возвращает 2

**And** `regexp.MustCompile` в package scope (project convention)

**And** `count_test.go` содержит table-driven тест `TestCountFRs_Scenarios` с 5+ сценариями

**And** `go test -race ./plan/... -count=1` проходит

## Tasks / Subtasks

- [ ] Task 1: Создать `plan/count.go` (AC: #1-5)
  - [ ] 1.1: Определить `var frPattern = regexp.MustCompile(...)` в package scope
  - [ ] 1.2: Реализовать `func CountFRs(content []byte) int`
- [ ] Task 2: Создать `plan/count_test.go` (AC: #1-5)
  - [ ] 2.1: Table-driven тест `TestCountFRs_Scenarios` с минимум 5 сценариями
  - [ ] 2.2: Запустить `go test -race ./plan/... -count=1`

## Dev Notes

### Архитектурные решения

- **AD-11** из architecture-alignment.md: pure function, zero I/O
- Функция будет вызываться в `plan.Run()` на объединённом содержимом всех inputs при `mode == "auto"` (реализуется в Story 2.3)
- Константа `FRThreshold = 50` определяется в Story 2.3 (plan flow), НЕ в этой story

### Regex паттерн

```
(?mi)^[\s\-*]*FR[-.]?\d+
```

Флаги:
- `(?m)` — multiline: `^` матчит начало каждой строки
- `(?i)` — case-insensitive (на всякий случай, хотя FR обычно в верхнем регистре)

Компоненты:
- `^` — начало строки (защита от false positive на словах типа INFRASTRUCTURE)
- `[\s\-*]*` — опциональные пробелы, дефисы, звёздочки (list markers: `- FR1`, `* FR2`, `  FR3`)
- `FR` — литерал
- `[-.]?` — опциональный разделитель (дефис или точка): `FR1`, `FR-1`, `FR.1`
- `\d+` — номер требования

### Ключевые project conventions

- `regexp.MustCompile` ТОЛЬКО в package scope — НИКОГДА inline compile
- Error wrapping prefix для `plan/count.go`: `"plan: count:"` — но CountFRs не возвращает errors (pure function)
- Файл: `plan/count.go` — отдельный файл в существующем пакете `plan/`
- Test naming: `TestCountFRs_Scenarios` (table-driven)
- Assertions: Go stdlib `if got != want { t.Errorf }` — БЕЗ testify

### Существующий код plan/

Пакет `plan/` уже содержит:
- `plan.go` — `Run()`, `writeAtomic()`, `GeneratePrompt()`, `GenerateReviewPrompt()`
- `merge.go` — `MergeInto()`
- `size.go` — `CheckSize()`
- Паттерн: `var unreplacedPlaceholderRe = regexp.MustCompile(...)` в package scope — следовать этому же стилю

### Что НЕ входит в scope

- Константа `FRThreshold = 50` — Story 2.3
- Интеграция с `plan.Run()` — Story 2.3
- Worker pool, DAG, epic parser — другие stories Epic AL-1 и AL-2
- Никаких `os.ReadFile` внутри `plan/` — content передаётся как `[]byte` параметр

### Project Structure Notes

- Новый файл `plan/count.go` — leaf function, без зависимостей внутри пакета
- Новый файл `plan/count_test.go` — только stdlib (testing, regexp)
- Dependency direction не меняется: `plan/` не импортирует новые пакеты
- 0 новых внешних зависимостей

### Testing Patterns

- Table-driven: `[]struct{name string; input []byte; want int}` + `t.Run`
- Минимум 5 сценариев из AC:
  1. `basic_fr_formats` — FR1, FR2, FR.3 → 3
  2. `false_positive_prevention` — INFRASTRUCTURE → 0
  3. `list_markers` — `- FR1`, `* FR2`, `  FR3` → 3
  4. `empty_input` — пустой слайс → 0
  5. `separator_variants` — FR-1, FR.2 → 2
- Рекомендуемые дополнительные сценарии:
  6. `mixed_content` — FR внутри слова + FR на строке → считает только строки с началом FR
  7. `multiline_document` — реалистичный PRD с несколькими FR
  8. `case_insensitive` — `fr1`, `Fr2` → 2 (флаг `(?i)`)

### References

- [Source: docs/epics-alignment.md#Story 1.2: FR Counter]
- [Source: docs/architecture-alignment.md#AD-11: FR Counter]
- [Source: docs/prd-alignment.md#FR1]
- [Source: docs/project-context.md#String Constants]
- [Source: plan/plan.go — существующий regex pattern `unreplacedPlaceholderRe`]

## Dev Agent Record

### Context Reference

<!-- Story context from epics-alignment.md Story 1.2 + architecture-alignment.md AD-11 -->

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
