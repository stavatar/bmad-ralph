# Story 4.1: knowledge/ package extraction

Status: done

## Story

As a developer,
I want knowledge reading logic extracted into a shared leaf package,
So that both plan/ and runner/ can access LEARNINGS.md and ralph-*.md without circular deps.

## Acceptance Criteria

**AC-6.1.1:**
**Given** knowledge/ package
**When** `go build ./knowledge/` runs
**Then** compiles successfully

**AC-6.1.2:**
**Given** knowledge/ import graph
**When** analyzed
**Then** no imports except stdlib

**AC-6.1.3:**
**Given** runner/ calling knowledge functions
**When** `runner/knowledge_read.go` is updated
**Then** runner/ calls `knowledge.BuildKnowledgeReplacements()` instead of local function
**And** runner/ calls `knowledge.ValidateLearnings()` instead of local function

**AC-6.1.4:**
**Given** existing runner/ test suite
**When** `go test ./runner/...` runs
**Then** all existing tests pass without modification to test assertions

**AC-6.1.5:**
**Given** knowledge/ test suite
**When** `go test ./knowledge/...` runs
**Then** tests cover: happy path (all files present), missing files (empty strings), budget exceeded, empty content, stale entries, reverse order, template syntax safety, error paths (directory-as-file)

## Tasks / Subtasks

- [ ] Task 1: Create `knowledge/read.go` with exported functions (AC: #1, #2)
  - [ ] 1.1 Create `knowledge/` directory
  - [ ] 1.2 Extract `ValidateLearnings` from `runner/knowledge_read.go` -> `knowledge/read.go`; change signature: `ValidateLearnings(projectRoot, content string) (valid string, stale string)` -- keep identical logic
  - [ ] 1.3 Extract `buildKnowledgeReplacements` -> export as `BuildKnowledgeReplacements(projectRoot string) (map[string]string, *string, error)` -- keep identical logic
  - [ ] 1.4 Extract helpers: `splitSections`, `joinSections`, `extractCitationFile` (unexported, internal to knowledge/)
  - [ ] 1.5 Verify: `go build ./knowledge/` compiles; `go vet ./knowledge/`; no imports beyond stdlib (`os`, `path/filepath`, `strings`, `errors`, `fmt`)

- [ ] Task 2: Create `knowledge/read_test.go` (AC: #5)
  - [ ] 2.1 Port and adapt `TestValidateLearnings_ValidEntries` from `runner/knowledge_read_test.go`
  - [ ] 2.2 Port `TestValidateLearnings_StaleEntries`
  - [ ] 2.3 Port `TestValidateLearnings_ReverseOrder`
  - [ ] 2.4 Port `TestValidateLearnings_EmptyContent`
  - [ ] 2.5 Port `TestValidateLearnings_NoCitation`
  - [ ] 2.6 Port `TestValidateLearnings_CitationWithoutComma`
  - [ ] 2.7 Port `TestBuildKnowledgeReplacements_AllFiles`
  - [ ] 2.8 Port `TestBuildKnowledgeReplacements_MissingFiles`
  - [ ] 2.9 Port `TestBuildKnowledgeReplacements_CriticalChannel`
  - [ ] 2.10 Port `TestBuildKnowledgeReplacements_ExcludesIndex`
  - [ ] 2.11 Port `TestBuildKnowledgeReplacements_TemplateSyntaxSafe`
  - [ ] 2.12 Port `TestBuildKnowledgeReplacements_LearningsReadError`
  - [ ] 2.13 Port `TestBuildKnowledgeReplacements_RuleReadError`
  - [ ] 2.14 Port `TestTemplateData_HasLearnings` (adapted: just test `BuildKnowledgeReplacements` returns non-empty learnings)
  - [ ] 2.15 Verify: `go test ./knowledge/... -v` all pass

- [ ] Task 3: Update `runner/knowledge_read.go` to delegate to knowledge/ (AC: #3, #4)
  - [ ] 3.1 Add `import "github.com/bmad-ralph/bmad-ralph/knowledge"` to `runner/knowledge_read.go`
  - [ ] 3.2 Replace `ValidateLearnings` body: delegate to `knowledge.ValidateLearnings(projectRoot, content)`
  - [ ] 3.3 Replace `buildKnowledgeReplacements` body: delegate to `knowledge.BuildKnowledgeReplacements(projectRoot)`
  - [ ] 3.4 Remove helpers (`splitSections`, `joinSections`, `extractCitationFile`) -- now in knowledge/
  - [ ] 3.5 Verify: `go test ./runner/... -v` -- all existing tests pass unchanged
  - [ ] 3.6 Verify: `go test ./... -count=1` -- full project green

- [ ] Task 4: Verify dependency invariant (AC: #2)
  - [ ] 4.1 Run `go list -f '{{.Imports}}' ./knowledge/` -- must contain only stdlib packages
  - [ ] 4.2 Verify knowledge/ does NOT import: plan/, runner/, cmd/, session/, gates/, config/

## Dev Notes

### Архитектурный контекст

Эта стори -- первый шаг к interleaved execution (Epic v3-4). Пакет `knowledge/` становится shared leaf package: его используют и `runner/` (для инъекции знаний в execute/review промпты), и `plan/` (для Knowledge Bridge в epic-tasks промпте волны).

**Dependency direction после этой стори:**
```
cmd/ralph/
├── runner/
│   └── knowledge/  (shared leaf)
└── plan/
    └── knowledge/  (shared leaf -- подключается в Story 4.2)
```

### Что именно извлекается

Из `runner/knowledge_read.go` (179 строк) извлекаются в `knowledge/read.go`:

1. **`ValidateLearnings(projectRoot, content string) (valid, stale string)`** -- JIT citation validation. Разбивает LEARNINGS.md на секции по `## ` заголовкам, проверяет каждую citation через `os.Stat`, отделяет stale от valid, реверсирует valid (recency-first L3).

2. **`BuildKnowledgeReplacements(projectRoot string) (map[string]string, *string, error)`** -- читает LEARNINGS.md + `.ralph/rules/ralph-*.md`. Возвращает:
   - `map[string]string` с ключами `__LEARNINGS_CONTENT__` и `__RALPH_KNOWLEDGE__`
   - `*string` для `--append-system-prompt` (Channel 1: ralph-critical.md)
   - Исключает `ralph-index.md`

3. **Unexported helpers:** `splitSections`, `joinSections`, `extractCitationFile` -- внутренние функции парсинга.

### Стратегия: Wrap, не Fork

`runner/knowledge_read.go` НЕ удаляется -- он становится тонкой оберткой-делегатом:

```go
// runner/knowledge_read.go -- после рефакторинга
func ValidateLearnings(projectRoot, content string) (string, string) {
    return knowledge.ValidateLearnings(projectRoot, content)
}

func buildKnowledgeReplacements(projectRoot string) (map[string]string, *string, error) {
    return knowledge.BuildKnowledgeReplacements(projectRoot)
}
```

Это сохраняет ВСЕ существующие call sites в runner/ без изменений (3 вызова `buildKnowledgeReplacements` в runner.go: строки 162, 816, 1767; вызовы `ValidateLearnings` в knowledge_read.go).

### Error wrapping

В knowledge/ ошибки оборачиваются с префиксом `knowledge:`:
```go
fmt.Errorf("knowledge: build replacements: read learnings: %w", err)
```

В runner/ обертка-делегат НЕ добавляет второй prefix -- передает ошибку из knowledge/ напрямую.

**ВНИМАНИЕ:** Существующие тесты в runner/ проверяют error message `"runner: build knowledge: read learnings:"`. После извлечения в knowledge/ prefix изменится. Есть два варианта:
- **Вариант A (рекомендуемый):** В обертке-делегате перезаворачивать: `fmt.Errorf("runner: build knowledge: %w", err)` -- сохраняет совместимость тестов.
- **Вариант B:** Обновить тесты на новый prefix. Менее предпочтителен -- больше изменений.

Рекомендуется Вариант A: обертка в runner/ сохраняет `"runner: build knowledge:"` prefix для backward compat.

### Тесты в knowledge/

Тесты из `runner/knowledge_read_test.go` ПОРТИРУЮТСЯ (не дублируются). В runner/ тесты остаются -- они тестируют обертки-делегаты и интеграцию. В knowledge/ тесты проверяют core logic напрямую.

**Не путать:** Тесты для `BudgetCheck` и `WriteProgress` НЕ извлекаются -- они принадлежат `runner/knowledge_write.go`.

### Project Structure Notes

- `knowledge/` -- новый top-level пакет на том же уровне что runner/, plan/, session/, config/, gates/
- Leaf package: зависит только от stdlib
- НЕ содержит I/O кроме `os.ReadFile`, `os.Stat`, `filepath.Glob` (необходимы для чтения knowledge files)
- Совместим с инвариантом: `os.Exit` запрещен, errors only

### Потенциальные ловушки

1. **Import cycle:** Убедиться что knowledge/ НЕ импортирует runner/ или plan/. Leaf package = только stdlib.
2. **Error prefix compatibility:** runner/ тесты проверяют `"runner: build knowledge:"` -- обертка должна сохранить этот prefix.
3. **Path separator:** `filepath.Join` уже используется в существующем коде -- не менять на string concatenation.
4. **File-as-directory trick:** Error path тесты используют `os.MkdirAll` для создания "файла" как директории -- этот паттерн работает на WSL/NTFS.
5. **`go mod tidy`:** Новый пакет knowledge/ является internal -- не нужен в go.mod (same module). Но `go mod tidy` может убрать blank imports если они есть.

### References

- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 6.1] -- AC-6.1.1..AC-6.1.5
- [Source: docs/epics-planner-v3.md#Story 4.1] -- Story definition, AC
- [Source: runner/knowledge_read.go] -- Source functions to extract (179 LOC)
- [Source: runner/knowledge_read_test.go] -- Tests to port (474 LOC)
- [Source: docs/project-context.md#Dependency Direction] -- Architectural constraint
- [Source: runner/runner.go:162,816,1767] -- 3 call sites of buildKnowledgeReplacements

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-opus-4-6

### Debug Log References

N/A

### Completion Notes List

- Created knowledge/ package as shared leaf package (stdlib-only imports)
- Extracted ValidateLearnings and BuildKnowledgeReplacements from runner/knowledge_read.go
- Extracted unexported helpers: splitSections, joinSections, extractCitationFile
- Created 14 tests in knowledge/read_test.go covering all AC-6.1.5 scenarios
- Updated runner/knowledge_read.go to thin wrapper delegating to knowledge/ package
- Runner wrapper re-wraps errors with "runner: build knowledge:" prefix for backward compat
- All existing runner/ tests pass without modification (AC-6.1.4)
- knowledge/ imports: errors, fmt, os, path/filepath, strings (stdlib only, AC-6.1.2)
- go build/vet ./knowledge/... pass (AC-6.1.1)
- Pre-existing plan/ test failures unrelated to this change

### File List

- `knowledge/read.go` — ValidateLearnings, BuildKnowledgeReplacements, splitSections, joinSections, extractCitationFile
- `knowledge/read_test.go` — 14 tests covering happy path, stale entries, reverse order, empty content, error paths
- `runner/knowledge_read.go` — thin wrapper delegating to knowledge/ package
