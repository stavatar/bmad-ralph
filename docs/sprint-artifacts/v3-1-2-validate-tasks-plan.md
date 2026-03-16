# Story v3-1.2: ValidateTasksPlan -- 6 structural checks

Status: done

## Story

As a developer,
I want ralph plan to validate per-epic tasks with 6 deterministic checks,
so that missing source refs, oversized tasks, and duplicate descriptions are caught before AI review.

## Acceptance Criteria

**AC-1.2.1:** ValidateTasksPlan с корректными задачами возвращает пустой `[]ValidationError` slice

**Given** valid tasks content with `- [ ]` items and `source:` fields, and matching inputFiles
**When** `ValidateTasksPlan(content, inputFiles)` is called
**Then** returns empty `[]ValidationError` slice

**AC-1.2.2:** Для каждой из 6 проверок есть table-driven тест с невалидным input, возвращающий `ValidationError` с правильным `Field`

**Given** tasks content with specific structural violation (one per check)
**When** `ValidateTasksPlan(content, inputFiles)` is called
**Then** returns `ValidationError` with corresponding `Field` value:

| # | Field | Что проверяет | Fatal? |
|---|-------|--------------|--------|
| 1 | `task_parse` | Содержит хотя бы одну строку `- [ ]` | yes |
| 2 | `source_ref` | Каждая задача имеет `source:` поле | yes |
| 3 | `source_valid` | source-файлы есть в inputFiles | yes |
| 4 | `file_limit` | Задача упоминает <= 3 файлов (regex heuristic) | no |
| 5 | `setup_order` | [SETUP] задачи идут перед обычными | no |
| 6 | `duplicate_task` | Jaccard similarity > 0.8 между описаниями задач | no |

**AC-1.2.3:** Fatal=true для проверок 1-3, Fatal=false для 4-6

**AC-1.2.4:** Детерминизм: повторный вызов с тем же input возвращает идентичный результат

## Tasks / Subtasks

- [ ] Task 1: Добавить `ValidateTasksPlan` в `plan/validate.go` (AC: 1.2.2, 1.2.3)
  - [ ] 1.1 Определить функцию `ValidateTasksPlan(content []byte, inputFiles []string) []ValidationError`
  - [ ] 1.2 Check 1 (`task_parse`): проверить наличие хотя бы одной строки, начинающейся с `- [ ]` (используя `config.TaskOpen` или inline `"- [ ]"` -- поскольку plan/ не импортирует config, использовать строковую константу inline)
  - [ ] 1.3 Check 2 (`source_ref`): для каждой задачи (строка `- [ ]`) найти соответствующую строку `source:` -- пройти строки после задачи до следующей `- [ ]` или конца
  - [ ] 1.4 Check 3 (`source_valid`): распарсить значение `source:` (формат `filename.md#section`), извлечь filename, проверить вхождение в inputFiles (case-insensitive)
  - [ ] 1.5 Check 4 (`file_limit`): regex-эвристика для подсчёта упомянутых файлов в описании задачи -- pattern `\S+\.\w{1,4}` (файлы с расширением), если > 3 -- warning
  - [ ] 1.6 Check 5 (`setup_order`): найти все `[SETUP]` задачи и обычные задачи, проверить что последний [SETUP] находится перед первой обычной задачей
  - [ ] 1.7 Check 6 (`duplicate_task`): Jaccard similarity на whitespace-tokenized описаниях задач -- если > 0.8 для любой пары -- warning
  - [ ] 1.8 Каждый check добавляет `ValidationError` с непустым `Fix` полем
- [ ] Task 2: Создать тесты в `plan/validate_test.go` (AC: все)
  - [ ] 2.1 `TestValidateTasksPlan_ValidTasks` -- корректные задачи с source полями и matching inputFiles -> пустой slice (AC-1.2.1)
  - [ ] 2.2 `TestValidateTasksPlan_Checks` -- table-driven: 6 сценариев, по одному на каждый check (AC-1.2.2)
  - [ ] 2.3 В каждом table case: assert Field value, Fatal value (AC-1.2.3), Fix != "" (AC-1.2.3)
  - [ ] 2.4 `TestValidateTasksPlan_Determinism` -- 10 повторных вызовов с одним input, результат идентичен (AC-1.2.4)
  - [ ] 2.5 Edge case: content с только `- [x]` (done tasks) и без `- [ ]` -> task_parse failure
  - [ ] 2.6 Edge case: source с несуществующим файлом -> source_valid failure
  - [ ] 2.7 Edge case: задача с 4+ файлами в описании -> file_limit warning
  - [ ] 2.8 `go test -race ./plan/... -count=1` проходит

## Dev Notes

### Архитектурный контекст

`ValidateTasksPlan` -- чистая детерминистическая функция. Принимает `[]byte` (raw tasks content) и `[]string` (список valid input file names), возвращает `[]ValidationError`. Нет side effects, нет I/O, нет AI-токенов. Цель: мгновенная (<1 сек) проверка структурных ошибок в per-epic tasks перед AI review.

**Dependency direction:** `plan/validate.go` находится в пакете `plan/`. Может использовать всё из того же пакета. НЕ импортирует `runner/`, `cmd/`, `gates/`, `session/`, `config/`.

### Связь с Story v3-1.1

Story v3-1.1 создаёт файл `plan/validate.go` и тип `ValidationError`. Эта стори ДОБАВЛЯЕТ функцию `ValidateTasksPlan` в тот же файл. `ValidationError` struct уже определён в Story v3-1.1:

```go
type ValidationError struct {
    Field   string // "task_parse", "source_ref", etc.
    Message string // human-readable description
    Fix     string // hint for AI regeneration
    Fatal   bool   // true = must regenerate; false = warning
}
```

Story v3-1.1 также определяет helper `hasFatalErrors(errs []ValidationError) bool` -- можно переиспользовать.

### Формат tasks content

Tasks content -- markdown с чеклистом задач, генерируемый Claude в ответ на промпт epic-tasks.md. Формат:

```markdown
## Story 1.1: User Authentication

- [ ] Implement login endpoint
  source: prd.md#FR1
- [ ] Add JWT token validation
  source: architecture.md#Security
- [x] Setup database schema
  source: prd.md#FR3

## Story 1.2: User Registration

- [ ] [SETUP] Create migration files
  source: prd.md#FR5
- [ ] Implement registration flow
  source: prd.md#FR5
```

Ключевые паттерны:
- `- [ ]` / `- [x]` -- task markers (аналог `config.TaskOpen` / `config.TaskDone`)
- `source:` -- на следующей строке после задачи, с отступом
- `[SETUP]` -- маркер setup-задачи в описании

**ВАЖНО:** `plan/` пакет НЕ импортирует `config/`, поэтому нельзя использовать `config.TaskOpen`. Определить константу inline: `const taskOpenMarker = "- [ ]"`.

### Check 1: task_parse

Простейшая проверка -- хотя бы одна строка с `- [ ]`. Без `- [ ]` -- content не содержит задач.

```go
if !strings.Contains(string(content), "- [ ]") {
    errs = append(errs, ValidationError{
        Field:   "task_parse",
        Message: "no open tasks found (expected '- [ ]' lines)",
        Fix:     "Ensure each task starts with '- [ ]' followed by description",
        Fatal:   true,
    })
    return errs // early return: остальные checks зависят от наличия задач
}
```

### Check 2: source_ref

Для каждой задачи (строки с `- [ ]`) найти `source:` в последующих строках (до следующей `- [ ]` или конца файла). Задача без `source:` -- ошибка.

Алгоритм:
1. Split content по `\n`
2. Найти индексы строк с `- [ ]`
3. Для каждого индекса: искать `source:` в строках до следующего `- [ ]`

### Check 3: source_valid

Парсить значение `source:` -- формат `filename.md#section` или просто `filename.md`. Извлечь filename (до `#`). Проверить что filename есть в inputFiles (case-insensitive через `strings.ToLower`).

**Паттерн из CLAUDE.md:** Case-sensitive map lookup on user-provided paths: нормализовать через `strings.ToLower` перед lookup.

### Check 4: file_limit

Regex-эвристика: в описании задачи (строка `- [ ]`) подсчитать упоминания файлов. Pattern: `\S+\.\w{1,4}` -- слово с расширением файла. Если > 3 файлов -- задача слишком крупная (warning).

**Regex объявить в package scope:** `var fileRefPattern = regexp.MustCompile(...)`. НИКОГДА inline compile.

### Check 5: setup_order

Все `[SETUP]` задачи должны идти перед обычными задачами. Алгоритм:
1. Найти индекс последней `[SETUP]` задачи
2. Найти индекс первой НЕ-`[SETUP]` задачи
3. Если lastSetup > firstNonSetup -- нарушение порядка

### Check 6: duplicate_task (Jaccard similarity)

Проект уже использует Jaccard similarity в `runner/similarity.go`. Однако plan/ не импортирует runner/. Реализовать минимальную Jaccard функцию inline в validate.go:

```go
func jaccardSimilarity(a, b string) float64 {
    setA := tokenize(a)
    setB := tokenize(b)
    intersection := 0
    for token := range setA {
        if setB[token] {
            intersection++
        }
    }
    union := len(setA) + len(setB) - intersection
    if union == 0 {
        return 0.0
    }
    return float64(intersection) / float64(union)
}

func tokenize(s string) map[string]bool {
    tokens := make(map[string]bool)
    for _, word := range strings.Fields(strings.ToLower(s)) {
        tokens[word] = true
    }
    return tokens
}
```

Порог 0.8 -- если Jaccard > 0.8 для любой пары описаний задач, добавить warning.

### Порядок проверок и early return

Check 1 (`task_parse`) -- если нет `- [ ]`, остальные checks невозможны. При ошибке Check 1 -- return сразу.

Рекомендованный flow:
```
Check 1 (task_parse) → если ошибка → return
    ↓ success
Парсинг задач: извлечь описания и source поля
Check 2 (source_ref) → append if fails
Check 3 (source_valid) → append if fails
Check 4 (file_limit) → append warning
Check 5 (setup_order) → append warning
Check 6 (duplicate_task) → append warning
```

### Тестовые данные

Inline в тестах (не fixture файлы):

```go
validContent := []byte(`## Story 1.1: Authentication

- [ ] Implement login endpoint
  source: prd.md#FR1
- [ ] Add JWT validation
  source: architecture.md#Security
`)

validInputFiles := []string{"prd.md", "architecture.md"}
```

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ импортировать `config/` из `plan/` -- dependency direction violation
- НЕ импортировать `runner/` -- даже для Jaccard. Реализовать inline
- НЕ реализовывать `ValidationError` как `error` interface -- struct, не error (уже определён в v3-1.1)
- НЕ использовать `os.ReadFile` -- функция принимает `[]byte`
- НЕ добавлять новые зависимости -- только stdlib
- НЕ использовать `regexp.Compile` inline -- только `regexp.MustCompile` в package scope
- НЕ использовать `testify` -- Go stdlib assertions
- НЕ дублировать определение `ValidationError` -- тип уже создан в Story v3-1.1

### Project Structure Notes

- `plan/validate.go` -- УЖЕ создан в Story v3-1.1. Добавить `ValidateTasksPlan` в конец файла
- `plan/validate_test.go` -- УЖЕ создан в Story v3-1.1. Добавить тесты для `ValidateTasksPlan` в тот же файл
- Пакет `plan/` содержит: `plan.go`, `dag.go`, `epic.go`, `pool.go`, `count.go`, `state.go`, `merge.go`, `size.go`, `stack.go`, `prompts/`, и (после v3-1.1) `validate.go`
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей. 0 новых файлов (добавляем в существующие)

### Testing Conventions

- **Naming:** `TestValidateTasksPlan_ValidTasks`, `TestValidateTasksPlan_Checks`, `TestValidateTasksPlan_Determinism`
- **Table-driven:** `[]struct{ name string; content []byte; inputFiles []string; wantField string; wantFatal bool }`
- **Assertions:** Go stdlib, `if got != want { t.Errorf }`, без testify
- **Race:** `go test -race ./plan/... -count=1`
- **Error field assertion:** `if errs[0].Field != tc.wantField { t.Errorf }`
- **Fatal assertion:** `if errs[0].Fatal != tc.wantFatal { t.Errorf }`
- **Fix assertion:** `if errs[0].Fix == "" { t.Errorf("Fix must be non-empty") }`
- **Determinism test:** 10 повторных вызовов, `reflect.DeepEqual` для сравнения результатов

### References

- [Source: docs/epics-planner-v3.md#Story 1.2: ValidateTasksPlan] -- AC, user story, FR mapping
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 1.2] -- AC-1.2.1..AC-1.2.4, 6 проверок
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#plan/validate.go] -- ValidationError type definition
- [Source: docs/project-context.md#Error Handling] -- wrapping conventions
- [Source: docs/project-context.md#Testing] -- table-driven, golden files, assertions
- [Source: plan/merge_test.go] -- формат tasks content с `- [ ]` и `source:` полями
- [Source: runner/similarity.go] -- Jaccard similarity pattern (reference, не import)
- [Source: docs/sprint-artifacts/v3-1-1-validate-epic-plan.md] -- companion story, создаёт ValidationError type

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-opus-4-6

### Debug Log References

N/A

### Completion Notes List

- Added ValidateTasksPlan function to plan/validate.go (6 checks)
- Check 1 (task_parse): verifies at least one `- [ ]` line, early return if missing
- Check 2 (source_ref): verifies each task has a `source:` field
- Check 3 (source_valid): verifies source file is in inputFiles (case-insensitive)
- Check 4 (file_limit): regex heuristic warns if task mentions > 3 files
- Check 5 (setup_order): verifies [SETUP] tasks precede non-SETUP tasks
- Check 6 (duplicate_task): Jaccard similarity > 0.8 between task descriptions
- Added helpers: findTaskIndices, jaccardSimilarity, tokenize, fileRefPattern regex
- Added 4 test functions: ValidTasks, Checks (6 table cases), Determinism, JaccardSimilarity
- All tests pass: go test ./plan/... -count=1 -run "TestValidate|TestHasFatal|TestJaccard" OK
- No new files (appended to existing validate.go and validate_test.go from v3-1.1)

### File List

- `plan/validate.go` — +ValidateTasksPlan, +findTaskIndices, +jaccardSimilarity, +tokenize, +fileRefPattern
- `plan/validate_test.go` — +4 test functions covering all ACs
