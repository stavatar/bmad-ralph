# Story AL-2.2: Phase 1/2 Prompt Templates

Status: ready-for-dev

## Story

As a система,
I want иметь prompt templates для Phase 1 (epic plan generation) и Phase 2 (per-epic tasks),
so that Claude получает четкие инструкции для двухфазного режима планирования.

## Acceptance Criteria

**Given** файловая структура `plan/prompts/` расширяется новыми templates:

**AC-1:** `plan/prompts/epic-plan.md` -- Phase 1 template инструктирует Claude:
- Генерировать YAML frontmatter с `epics:` списком
- Каждый epic: `id`, `title`, `depends_on`, `shared_files`
- Epic IDs в формате `[a-z0-9-]+`
- Markdown body с описанием каждого эпика
- (FR6)

**AC-2:** `plan/prompts/epic-tasks.md` -- Phase 2 template принимает:
- Описание конкретного эпика (title, body)
- Список зависимостей (completed epics context)
- `shared_files` для данного эпика
- Инструктирует Claude генерировать `sprint-tasks-{epic-id}.md`
- (FR8)

**AC-3:** `plan/prompts/review.md` расширен для multi-file mode:
- Conditional section `{{if .MultiFile}}...{{end}}` -- reviewer получает все per-epic файлы
- Формат ответа остается `OK` / `ISSUES:\n<список>`
- (FR10)

**AC-4:** Двухэтапная assembly сохраняется: `text/template` (Stage 1) -> `strings.Replace` (Stage 2, user content).
- Phase 1: user content через `__CONTENT_N__` placeholders (как в plan.md)
- Phase 2: epic description через `__EPIC_BODY__`, dependencies через `__DEPS_CONTEXT__`
- Review multi-file: per-epic plans через `__EPIC_PLAN_N__` placeholders

**AC-5:** Golden file tests:
- `TestPrompt_EpicPlan` с golden `plan/testdata/TestPrompt_EpicPlan.golden`
- `TestPrompt_EpicTasks` с golden `plan/testdata/TestPrompt_EpicTasks.golden`
- Тесты проходят с `-update` и без

**AC-6:** Template trim markers `{{- if -}}` applied (не просто задокументированы).

**And** `go test -race ./plan/... -count=1` проходит.

## Tasks / Subtasks

- [ ] Task 1: Create `plan/prompts/epic-plan.md` -- Phase 1 prompt template (AC: 1, 4, 6)
  - [ ] YAML frontmatter instruction block: `epics:` list с `id`, `title`, `depends_on`, `shared_files`
  - [ ] Epic ID format constraint: `[a-z0-9-]+`
  - [ ] Input documents section с `{{range}}` и `__CONTENT_N__` placeholders (по образцу plan.md)
  - [ ] Markdown body generation instructions
  - [ ] Apply trim markers `{{- if -}}`
- [ ] Task 2: Create `plan/prompts/epic-tasks.md` -- Phase 2 per-epic prompt template (AC: 2, 4, 6)
  - [ ] Epic context section: title, body via `__EPIC_BODY__`
  - [ ] Dependencies context: completed epics via `__DEPS_CONTEXT__`
  - [ ] Shared files reference via template data
  - [ ] Output format instructions: `sprint-tasks-{epic-id}.md`
  - [ ] Apply trim markers `{{- if -}}`
- [ ] Task 3: Extend `plan/prompts/review.md` for multi-file mode (AC: 3, 6)
  - [ ] Add `{{- if .MultiFile}}...{{end}}` conditional section
  - [ ] Per-epic plan input via `__EPIC_PLAN_N__` placeholders
  - [ ] Preserve existing single-file review format unchanged
- [ ] Task 4: Add `GenerateEpicPlanPrompt` and `GenerateEpicTasksPrompt` functions in `plan/plan.go` (AC: 4)
  - [ ] `GenerateEpicPlanPrompt(inputs []PlanInput) (string, error)` -- Stage 1 template + Stage 2 content replace
  - [ ] `GenerateEpicTasksPrompt(epicTitle, epicBody, depsContext string, sharedFiles []string) (string, error)` -- Stage 1 template + Stage 2 content replace
  - [ ] Extend `GenerateReviewPrompt` to support `MultiFile` mode with `[]EpicResult` parameter
  - [ ] Embed new prompts via `//go:embed`
  - [ ] Export accessors: `EpicPlanPrompt()`, `EpicTasksPrompt()` for testing
- [ ] Task 5: Add golden file tests in `plan/plan_test.go` (AC: 5)
  - [ ] `TestPrompt_EpicPlan` -- render with sample inputs, compare to golden
  - [ ] `TestPrompt_EpicTasks` -- render with sample epic data, compare to golden
  - [ ] `TestPrompt_Review_MultiFile` -- render with MultiFile=true, verify conditional section
  - [ ] Use existing `goldenTest` helper and `-update` flag
- [ ] Task 6: Run `go test -race ./plan/... -count=1` and verify pass

## Dev Notes

### Architecture & Design Decisions

- **AD-10:** Phase 1 input = все документы (PRD, arch), Phase 2 input = per-epic context. Review = multi-file extension.
- **Двухэтапная assembly** (project convention):
  1. `text/template` для структурных conditionals (`{{if}}`, `{{range}}`)
  2. `strings.Replace` для user content injection (предотвращает template injection от `{{` в user файлах)
- Phase 1 prompt (`epic-plan.md`) должен инструктировать Claude генерировать YAML frontmatter формата AD-7:
  ```yaml
  ---
  epics:
    - id: "auth-system"
      title: "..."
      depends_on: []
      shared_files: ["config/config.go"]
  ---
  ```
- Phase 2 prompt (`epic-tasks.md`) инструктирует Claude генерировать task list в формате sprint-tasks.md (те же правила: `- [ ]` tasks, `source:` fields, dependency contracts).
- Review extension: `{{if .MultiFile}}` conditional -- когда reviewer получает несколько per-epic файлов, инструкции расширяются для кросс-эпик consistency checking.

### Existing Code Patterns to Follow

- **Embed pattern** (plan.go:21-31):
  ```go
  //go:embed prompts/epic-plan.md
  var epicPlanPrompt string
  func EpicPlanPrompt() string { return epicPlanPrompt }
  ```
- **GeneratePrompt pattern** (plan.go:243-295): Stage 1 parse + execute, Stage 2 sorted key replace, post-assembly unreplaced placeholder validation.
- **Golden test pattern** (plan_test.go:24-44): `goldenTest(t, "TestName.golden", got)` с `-update` flag.
- **templateData struct** (plan.go:80-86): extend или создать новый struct для epic prompts.
- **unreplacedPlaceholderRe** (plan.go:34): применять post-assembly validation на новых prompt functions.

### templateData Extensions

Для Phase 1 (epic-plan.md) можно переиспользовать существующий `templateData` (поле `Inputs` для document range). Для Phase 2 (epic-tasks.md) нужен новый struct:

```go
type epicTasksData struct {
    EpicTitle   string
    SharedFiles []string
}
```

Для review multi-file нужно расширить `templateData`:
```go
type templateData struct {
    // ... existing fields ...
    MultiFile  bool
    EpicPlans  []epicPlanEntry // for review multi-file
}
```

### Error Wrapping

Все ошибки из новых prompt functions wrappen с prefix:
- `"plan: epic plan prompt: ..."` для GenerateEpicPlanPrompt
- `"plan: epic tasks prompt: ..."` для GenerateEpicTasksPrompt
- Existing `"plan: review prompt: ..."` для расширенного review

### Prompt Content Guidelines

Phase 1 (`epic-plan.md`):
- Инструкция: "Output ONLY raw epic_plan.md content"
- YAML frontmatter schema specification inline
- Epic ID validation rules inline: `[a-z0-9-]+`, unique
- depends_on: list of prerequisite epic IDs
- shared_files: list of files modified by multiple epics (informational, best-effort)
- Markdown body: `## {epic-id}: {title}` sections с описанием

Phase 2 (`epic-tasks.md`):
- Повторяет Critical Rules из plan.md (session isolation, task granularity, dependency contracts)
- Добавляет epic-specific context: title, body, dependencies, shared_files
- Output format: sprint-tasks.md (те же `- [ ]` tasks)
- "Output ONLY raw sprint-tasks content" (без file write tools)

Review multi-file extension:
- Дополнительные checklist items: cross-epic dependency consistency, shared_files overlap, no duplicate tasks across epics

### Project Structure Notes

- Новые файлы: `plan/prompts/epic-plan.md`, `plan/prompts/epic-tasks.md`
- Модификация: `plan/prompts/review.md`, `plan/plan.go`, `plan/plan_test.go`
- Новые golden files: `plan/testdata/TestPrompt_EpicPlan.golden`, `plan/testdata/TestPrompt_EpicTasks.golden`
- Package boundary: все в `plan/`, dependency direction не изменяется

### Anti-Patterns to Avoid

- НЕ использовать `template.Execute` для user content -- только `strings.Replace` (Stage 2)
- НЕ добавлять `os.ReadFile` в `plan/` -- файлы читает только `cmd/ralph/plan.go`
- НЕ дублировать Critical Rules из plan.md -- ссылаться или встраивать идентичный текст
- НЕ забыть `unreplacedPlaceholderRe` validation на новых prompt functions
- НЕ забыть trim markers `{{- if -}}` -- plain `{{if}}` оставляет лишние newlines
- НЕ использовать `missingkey=error` без проверки -- работает только с map data, не struct (project rule)

### References

- [Source: docs/architecture-alignment.md#AD-10] -- Phase 1/2 Prompt Strategy
- [Source: docs/architecture-alignment.md#AD-7] -- epic_plan.md YAML Schema
- [Source: docs/epics-alignment.md#Story 2.2] -- Phase 1/2 Prompts AC
- [Source: docs/project-context.md#Двухэтапная Prompt Assembly] -- двухэтапная assembly convention
- [Source: plan/plan.go] -- existing prompt assembly pattern (GeneratePrompt, GenerateReviewPrompt)
- [Source: plan/prompts/plan.md] -- existing plan prompt template (reference for style)
- [Source: plan/prompts/review.md] -- existing review prompt (modify for MultiFile)
- [Source: .claude/rules/test-templates-review.md] -- Template trim markers, mutually exclusive conditionals

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
