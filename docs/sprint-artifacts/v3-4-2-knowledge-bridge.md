# Story v3-4.2: Knowledge Bridge injection

Status: done

## Story

As a developer,
I want accumulated knowledge injected into task generation prompts,
so that tasks benefit from lessons learned during previous waves.

## Acceptance Criteria

**AC-6.2.1:** Epic-tasks prompt содержит knowledge context когда KnowledgeSummary != ""

**Given** GenerateEpicTasksPrompt called with knowledgeSummary = "## Learnings\n- Use retry pattern for flaky tests"
**When** prompt rendered
**Then** output contains "## Learnings" and "Use retry pattern for flaky tests"
**And** knowledge context appears after deps context, before output_schema

**AC-6.2.2:** KnowledgeSummary = "" -> placeholder убран (пустая строка)

**Given** GenerateEpicTasksPrompt called with knowledgeSummary = ""
**When** prompt rendered
**Then** `__KNOWLEDGE__` placeholder removed (empty string in output)
**And** no double blank lines where placeholder was

**AC-6.2.3:** Knowledge injection НЕ использует template.Execute (strings.Replace)

**Given** prompt assembly code in GenerateEpicTasksPrompt
**When** KnowledgeSummary is injected
**Then** uses `strings.ReplaceAll(result, "__KNOWLEDGE__", knowledgeSummary)` in Stage 2
**And** does NOT use template.Execute for knowledge content (user content injection guard)

**AC-6.2.4:** Golden file тест с и без knowledge

**Given** GenerateEpicTasksPrompt called with non-empty knowledgeSummary
**When** output compared to golden file `testdata/TestPrompt_EpicTasksWithKnowledge.golden`
**Then** matches golden file

**Given** GenerateEpicTasksPrompt called with knowledgeSummary = ""
**When** output compared to golden file `testdata/TestPrompt_EpicTasks.golden`
**Then** matches golden file (existing test continues to pass after placeholder addition)

**AC-6.2.5:** Knowledge Bridge A/B config flag (FR45)

**Given** config field `PlanKnowledgeBridgeEnabled bool` (yaml: `plan_knowledge_bridge_enabled`)
**When** set to false
**Then** caller passes knowledgeSummary = "" (bridge disabled)
**When** set to true (default)
**Then** caller passes actual knowledge content

## Tasks / Subtasks

- [x] Task 1: Добавить `__KNOWLEDGE__` placeholder в epic-tasks.md (AC: 6.2.1, 6.2.2)
  - [x] 1.1 Добавить в `plan/prompts/epic-tasks.md` секцию knowledge context:
    ```
    ### Knowledge Context (lessons from previous waves)

    __KNOWLEDGE__
    ```
  - [x] 1.2 Разместить после `</epic_context>` и перед `<output_schema>` (знания = часть входного контекста для task generation)
  - [x] 1.3 Обернуть в conditional comment: если `__KNOWLEDGE__` заменяется на пустую строку, заголовок "Knowledge Context" тоже должен исчезнуть — использовать подход: весь блок в `__KNOWLEDGE__` placeholder (заголовок включён)
- [x] Task 2: Добавить knowledgeSummary в GenerateEpicTasksPrompt (AC: 6.2.1, 6.2.2, 6.2.3)
  - [x] 2.1 Добавить параметр `knowledgeSummary string` в `GenerateEpicTasksPrompt` (plan/prompt.go:288)
  - [x] 2.2 Добавить `"__KNOWLEDGE__": knowledgeSummary` в replacements map (Stage 2)
  - [x] 2.3 Если knowledgeSummary != "": wrap с заголовком: `"### Knowledge Context (lessons from previous waves)\n\n" + knowledgeSummary`
  - [x] 2.4 Если knowledgeSummary == "": использовать "" (placeholder удаляется полностью)
- [x] Task 3: Обновить все callers GenerateEpicTasksPrompt (AC: 6.2.1)
  - [x] 3.1 Обновить вызов в `generateWaved` (plan.go:888): добавить `""` как knowledgeSummary (пока без interleaved mode)
  - [x] 3.2 Обновить тест `TestPlanPrompt_EpicTasks` (plan_test.go:892): добавить `""` параметр
  - [x] 3.3 Обновить тест в `stack_test.go:190`: добавить `""` параметр
- [x] Task 4: Добавить config field для A/B toggle (AC: 6.2.5)
  - [x] 4.1 Добавить `PlanKnowledgeBridgeEnabled bool` в `config.Config` (yaml: `plan_knowledge_bridge_enabled`)
  - [x] 4.2 Default: true (knowledge bridge enabled by default)
  - [x] 4.3 Добавить default в `applyPlanDefaults` или defaults.yaml
  - [x] 4.4 Config field используется на caller side (cmd/ralph/plan.go) — здесь только definition
- [x] Task 5: Создать golden file тесты (AC: 6.2.4)
  - [x] 5.1 `TestPrompt_EpicTasksWithKnowledge` — GenerateEpicTasksPrompt с non-empty knowledgeSummary → golden file сравнение
  - [x] 5.2 Обновить existing golden file `testdata/TestPrompt_EpicTasks.golden` — должен проходить с новым placeholder (replaced to "")
  - [x] 5.3 Verify knowledge content appears in output when provided
  - [x] 5.4 Verify no `__KNOWLEDGE__` placeholder remains in output
- [x] Task 6: Создать unit тесты (AC: 6.2.1, 6.2.2, 6.2.3)
  - [x] 6.1 `TestGenerateEpicTasksPrompt_KnowledgePresent` — non-empty summary → output contains knowledge text
  - [x] 6.2 `TestGenerateEpicTasksPrompt_KnowledgeEmpty` — empty summary → no knowledge section, no double blank lines
  - [x] 6.3 `TestGenerateEpicTasksPrompt_KnowledgeNoTemplate` — verify knowledgeSummary с template-like content `{{.Foo}}` не вызывает template error (strings.Replace, не template.Execute)
  - [x] 6.4 Config field test: verify `PlanKnowledgeBridgeEnabled` default = true
- [x] Task 7: Финальная проверка
  - [x] 7.1 `go test ./plan/... -count=1` проходит
  - [x] 7.2 `go test ./config/... -count=1` проходит
  - [x] 7.3 `go test -race ./plan/... -count=1` проходит
  - [x] 7.4 Existing golden file tests pass (with `-update` if needed)

## Dev Notes

### Архитектурный контекст

Knowledge Bridge — механизм передачи накопленных знаний (LEARNINGS.md, ralph-*.md) в промпты генерации задач. В interleaved mode (Story 4.5) после выполнения волны N runner накапливает learnings, которые передаются в промпты волны N+1 через KnowledgeSummary.

Эта стори добавляет только "slot" для knowledge в epic-tasks prompt + API change в GenerateEpicTasksPrompt. Фактическое чтение knowledge файлов и передача в GenerateWave — Story 4.4 и 4.5.

### Two-Stage Assembly Pattern

Проект использует двухстадийную сборку промптов (AD-4):
1. **Stage 1:** `text/template` — структурные элементы (conditionals, loops, struct fields)
2. **Stage 2:** `strings.ReplaceAll` — пользовательский контент (protection от template injection)

Knowledge content — пользовательский контент (может содержать `{{}}` в LEARNINGS.md). Поэтому AC-6.2.3 требует strings.Replace, NOT template.Execute.

### Placeholder Design

Два подхода для `__KNOWLEDGE__`:
1. **Только контент:** placeholder для тела, заголовок — в template → заголовок остаётся даже при пустом knowledge
2. **Весь блок:** placeholder включает заголовок → при пустом knowledge весь блок исчезает

Рекомендация: подход 2 — в GenerateEpicTasksPrompt формировать полный блок (заголовок + контент) перед подстановкой. В epic-tasks.md: только `__KNOWLEDGE__` без заголовка.

```go
knowledgeBlock := ""
if knowledgeSummary != "" {
    knowledgeBlock = "### Knowledge Context (lessons from previous waves)\n\n" + knowledgeSummary
}
replacements["__KNOWLEDGE__"] = knowledgeBlock
```

### GenerateEpicTasksPrompt API Change

**Текущая:** `func GenerateEpicTasksPrompt(epicTitle, epicBody, depsContext string, sharedFiles []string, stack string) (string, error)`
**Новая:** `func GenerateEpicTasksPrompt(epicTitle, epicBody, depsContext string, sharedFiles []string, stack, knowledgeSummary string) (string, error)`

Добавляется 6-й параметр. Callers:
1. `generateWaved` (plan.go:888) — передаёт `""` (пока без interleaved)
2. `TestPlanPrompt_EpicTasks` (plan_test.go:892) — передаёт `""`
3. `TestStackHints_EpicTasksPrompt` (stack_test.go:190) — передаёт `""`

### Config Field: PlanKnowledgeBridgeEnabled

FR45 требует A/B measurement. Config field `plan_knowledge_bridge_enabled: true` (default) позволяет отключить bridge для сравнения.

Поле определяется в config/config.go, но используется в cmd/ralph/plan.go (caller side):
```go
if cfg.PlanKnowledgeBridgeEnabled {
    knowledgeSummary = buildKnowledgeSummary(...)
} else {
    knowledgeSummary = ""
}
```

Wiring в cmd/ — scope Story 4.5 (wave loop).

### knowledge/ Package (Story 4.1 — done)

`knowledge.BuildKnowledgeReplacements(paths, budget)` уже реализован. Возвращает map с ключами `__LEARNINGS_CONTENT__` и `__RALPH_KNOWLEDGE__`. Для plan/ контекста нужна другая функция или адаптация — KnowledgeSummary в GenerateEpicTasksPrompt принимает произвольную строку, не map.

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ использовать template.Execute для knowledge content — strings.Replace only (injection guard)
- НЕ менять knowledge/ package — он уже реализован (Story 4.1)
- НЕ добавлять knowledge reading в plan/ — plan/ получает knowledge как string parameter
- НЕ менять existing prompt structure (output_schema, constraints, etc.)
- НЕ добавлять новые зависимости
- НЕ реализовывать wave loop или knowledge reading — это Stories 4.4/4.5

### Project Structure Notes

- `plan/prompts/epic-tasks.md` — СУЩЕСТВУЮЩИЙ файл, добавить `__KNOWLEDGE__` placeholder
- `plan/prompt.go` — СУЩЕСТВУЮЩИЙ файл, добавить knowledgeSummary параметр в GenerateEpicTasksPrompt
- `plan/plan.go` — СУЩЕСТВУЮЩИЙ файл, обновить вызов GenerateEpicTasksPrompt в generateWaved
- `plan/plan_test.go` — СУЩЕСТВУЮЩИЙ файл, обновить тесты
- `plan/stack_test.go` — СУЩЕСТВУЮЩИЙ файл, обновить тест
- `config/config.go` — СУЩЕСТВУЮЩИЙ файл, добавить PlanKnowledgeBridgeEnabled field
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей

### References

- [Source: docs/epics-planner-v3.md#Story 4.2: Knowledge Bridge injection] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 6.2] -- AC-6.2.1..AC-6.2.4
- [Source: docs/prd-planner-v3.md#FR25] -- Knowledge injection into prompts
- [Source: docs/prd-planner-v3.md#FR45] -- Knowledge Bridge A/B measurement
- [Source: plan/prompts/epic-tasks.md] -- existing prompt template (80 lines)
- [Source: plan/prompt.go:GenerateEpicTasksPrompt] -- existing function (строка 288), add knowledgeSummary param
- [Source: plan/plan.go:generateWaved] -- caller of GenerateEpicTasksPrompt (строка 888)
- [Source: knowledge/read.go:BuildKnowledgeReplacements] -- existing knowledge reader (Story 4.1)

## Dev Agent Record

### Context Reference

### Agent Model Used

Claude Opus 4.6

### Debug Log References

### Completion Notes List

- Added `__KNOWLEDGE__` placeholder to `plan/prompts/epic-tasks.md` immediately after `</epic_context>`. When replaced with empty string, no double blank lines remain.
- Added `knowledgeSummary string` parameter to `GenerateEpicTasksPrompt` (6th param). When non-empty, prepends `"### Knowledge Context (lessons from previous waves)\n\n"` heading. Uses `strings.ReplaceAll` (Stage 2), NOT `template.Execute` — guards against template injection from user LEARNINGS.md content.
- Updated 3 callers: `generateWaved` (plan.go), `TestPrompt_EpicTasks` (plan_test.go), `TestPrompt_EpicTasks_WithTypeScriptStack` (stack_test.go) — all pass `""` as knowledgeSummary.
- Added `PlanKnowledgeBridgeEnabled bool` field to `config.Config` (yaml: `plan_knowledge_bridge_enabled`). Default: `true` via `defaults.yaml`.
- Created golden file `testdata/TestPrompt_EpicTasksWithKnowledge.golden` via `-update`.
- Added 4 new tests: `TestGenerateEpicTasksPrompt_KnowledgePresent` (AC-6.2.1), `TestGenerateEpicTasksPrompt_KnowledgeEmpty` (AC-6.2.2), `TestGenerateEpicTasksPrompt_KnowledgeNoTemplate` (AC-6.2.3), `TestPrompt_EpicTasksWithKnowledge` (AC-6.2.4).
- Config default test added in config_test.go: `PlanKnowledgeBridgeEnabled = true` from defaults.yaml (AC-6.2.5).
- 3 pre-existing test failures unchanged (TestRun_ReviewIssuesTriggersRetry, TestRun_RetrySuccess, TestRun_RetryExhausted_AutoProceeds — severity filtering from prior story).

### File List

- plan/prompts/epic-tasks.md (modified: added `__KNOWLEDGE__` placeholder after `</epic_context>`)
- plan/prompt.go (modified: added knowledgeSummary parameter to GenerateEpicTasksPrompt, Stage 2 replacement with heading)
- plan/plan.go (modified: updated generateWaved caller with `""` knowledgeSummary)
- plan/plan_test.go (modified: updated TestPrompt_EpicTasks caller, added 4 new tests)
- plan/stack_test.go (modified: updated TestPrompt_EpicTasks_WithTypeScriptStack caller)
- config/config.go (modified: added PlanKnowledgeBridgeEnabled field)
- config/defaults.yaml (modified: added plan_knowledge_bridge_enabled: true)
- config/config_test.go (modified: added PlanKnowledgeBridgeEnabled default assertion)
- plan/testdata/TestPrompt_EpicTasksWithKnowledge.golden (new: golden file for knowledge injection test)
