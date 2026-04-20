# Story 17.1: AssemblePrompt DRY-рефакторинг

Status: done

## Story

As a разработчик,
I want единый `config.AssemblePrompt(any)` pipeline для всех промптов,
So that новые промпты двухфазного режима не дублируют логику сборки.

## Acceptance Criteria

1. **Сигнатура расширена до `any`** — `config.AssemblePrompt(tmplText string, data any, replacements map[string]string) (string, error)`
   - Все существующие вызовы с `TemplateData` продолжают работать без изменений (backward compatible — `TemplateData` удовлетворяет `any`)
   - Новые вызовы с произвольными struct-типами (например, `Phase1Data`, `Phase2Data`) корректно рендерят шаблоны
   - `unreplacedPlaceholderRe` проверка работает для любого data type

2. **Существующие тесты проходят** — все тесты в `config/prompt_test.go` проходят без изменений (backward compatibility)

3. **Новые тесты с `any` data** — добавлены тесты:
   - `map[string]any` как data (missingkey=error работает для map-данных)
   - custom struct как data (не `TemplateData`)
   - `nil` как data (шаблон без полей)

4. **DRY fix #2: удалён дублированный код из `plan/plan.go`** — `GeneratePrompt()` и `GenerateReviewPrompt()` переписаны на вызов `config.AssemblePrompt()` вместо дублирования Stage 1 + Stage 2 + validation
   - Удалён дублированный `unreplacedPlaceholderRe` из `plan/plan.go`
   - Удалены imports `bytes`, `regexp`, `sort`, `text/template` из `plan/plan.go` (если больше не используются)
   - Ошибки оборачиваются с prefix `"plan: "` как раньше

5. **`go test ./config/... ./plan/... -count=1` проходит**

## Tasks / Subtasks

- [x] Task 1: Изменить сигнатуру `config.AssemblePrompt` (AC: #1)
  - [x] Параметр `data TemplateData` → `data any`
  - [x] Обновить doc comment: `data any` — accepts any struct, map, or nil
  - [x] Убедиться, что `template.Execute(&buf, data)` работает с `any` (нативно поддерживается)

- [x] Task 2: Добавить тесты для `any` data types (AC: #3)
  - [x] Table-driven тест `TestAssemblePrompt_AnyData` с кейсами: map, custom struct, nil
  - [x] Map кейс: `map[string]any{"Name": "test"}` + шаблон `{{.Name}}`
  - [x] Custom struct кейс: `struct{ Title string }{"hello"}` + шаблон `{{.Title}}`
  - [x] Nil кейс: `nil` + шаблон без полей (пустой или literal text)
  - [x] Map missingkey кейс: map без требуемого ключа → ошибка (missingkey=error)

- [x] Task 3: Переписать `plan.GeneratePrompt()` на `config.AssemblePrompt()` (AC: #4)
  - [x] Заменить inline Stage 1 + Stage 2 + validation на вызов `config.AssemblePrompt(planPrompt, data, replacements)`
  - [x] Ошибку обернуть: `fmt.Errorf("plan: generate prompt: %w", err)`

- [x] Task 4: Переписать `plan.GenerateReviewPrompt()` на `config.AssemblePrompt()` (AC: #4)
  - [x] Заменить inline Stage 1 + Stage 2 + validation на вызов `config.AssemblePrompt(reviewPrompt, data, replacements)`
  - [x] Ошибку обернуть: `fmt.Errorf("plan: review prompt: %w", err)`

- [x] Task 5: Удалить дублированный код из `plan/plan.go` (AC: #4)
  - [x] Удалить `var unreplacedPlaceholderRe` из `plan/plan.go`
  - [x] Удалить неиспользуемые imports: `bytes`, `regexp`, `sort`, `text/template`
  - [x] Убедиться, что оставшиеся imports (`context`, `embed`, `fmt`, `io`, `os`, `path/filepath`, `strings`, `time`) корректны

- [x] Task 6: Проверить все вызовы и запустить тесты (AC: #2, #5)
  - [x] `go test ./config/... -count=1` — существующие тесты проходят
  - [x] `go test ./plan/... -count=1` — plan тесты проходят
  - [x] `go test ./runner/... -count=1` — runner тесты проходят (вызывает AssemblePrompt)

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** P5.4 (DRY fix #1 — AssemblePrompt any)
- **Dependency direction:** `config` = leaf package, `plan/` зависит от `config`, не наоборот
- **Config immutability:** `config.Config` парсится один раз, не мутируется в runtime

### Технические детали

- Ключевое изменение: `text/template.New("").Parse(tmplText)` + `tmpl.Execute(buf, data)` — `data any` работает с любым типом нативно в Go
- `template.Option("missingkey=error")` — для struct data unknown fields всегда дают ошибку (Go resolution), для map data — теперь тоже (раньше без map-данных это было defense-in-depth, теперь актуально)
- Дублирование в `plan/plan.go`: `GeneratePrompt()` (строки 283-312) и `GenerateReviewPrompt()` (строки 331-358) содержат полную копию Stage 1 + Stage 2 + validation логики из `config.AssemblePrompt()`
- `plan/plan.go:34` — `unreplacedPlaceholderRe` дублирует `config/prompt.go:13`

### Callers (backward compat verification)

- `runner/runner.go:187,955,1783,1908` — вызывают `config.AssemblePrompt(tmpl, data, replacements)` с `TemplateData`
- `runner/knowledge_distill.go:827` — вызывает с `TemplateData`
- `runner/serena.go:138` — вызывает с `TemplateData`
- `plan/plan.go:284-312,332-358` — дублированная логика (будет заменена вызовом)

### Риски

- Low risk: изменение `TemplateData` → `any` — полностью backward compatible, т.к. `TemplateData` удовлетворяет `any`
- `plan/plan.go` error wrapping: текущие ошибки имеют prefix `"plan: generate prompt: parse/execute/unreplaced"`. После рефакторинга на `config.AssemblePrompt` — inner error будет `"config: assemble prompt: ..."`. Тесты plan/ нужно проверить на assertion строк ошибок

### References

- [Source: docs/epics-plan-improvement.md#Story 1.1] — полные AC
- [Source: docs/architecture-plan-improvement.md#P5.4] — DRY-рефакторинг
- [Source: config/prompt.go] — текущая AssemblePrompt
- [Source: plan/plan.go:283-358] — дублированный код

## Dev Agent Record

### Changes Made
1. **config/prompt.go**: Changed `AssemblePrompt` signature from `data TemplateData` to `data any`. Updated doc comment to document any/struct/map/nil support.
2. **config/prompt_test.go**: Added `TestAssemblePrompt_AnyData` — table-driven test with 5 cases: map data, custom struct, nil, map missing key error, TemplateData backward compat.
3. **plan/plan.go**: Replaced duplicated Stage 1 + Stage 2 + validation logic in `GeneratePrompt()` and `GenerateReviewPrompt()` with calls to `config.AssemblePrompt()`. Removed duplicated `unreplacedPlaceholderRe` variable. Removed unused imports: `bytes`, `regexp`, `sort`, `text/template`. Updated doc comments.

### Test Results
- `go test ./config/... -count=1` — PASS
- `go test ./plan/... -count=1` — PASS
- `go test ./runner/... -count=1` — PASS

### Notes
- Error wrapping preserved: `plan: generate prompt: config: assemble prompt: ...` and `plan: review prompt: config: assemble prompt: ...` — plan tests pass because they check prefix `plan: generate prompt:` / `plan: review prompt:` which still matches.
- No plan test assertions break because error wrapping uses `%w` and inner errors from `config.AssemblePrompt` contain the same diagnostic info.
