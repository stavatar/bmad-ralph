# Story v3-2.3: Patch prompts + functions

Status: done

## Story

As a developer,
I want incremental patch prompts for fixing specific review issues,
so that the system patches targeted problems instead of regenerating the entire plan.

## Acceptance Criteria

**AC-3.3.1:** Patch prompts содержат контракт патча (5 правил)

**Given** `plan/prompts/patch-epic-plan.md` prompt template
**When** rendered
**Then** contains patch contract with 5 rules:
  1. CAN add new epics or tasks mentioned in ISSUES
  2. CAN change/fix items explicitly mentioned in ISSUES
  3. SHOULD NOT delete or rewrite items not mentioned in ISSUES
  4. CANNOT change epic/task IDs without explicit request in ISSUES
  5. Count invariant: number of epics/tasks after patch >= before patch

**Given** `plan/prompts/patch-tasks.md` prompt template
**When** rendered
**Then** contains the same 5-rule patch contract (adapted for tasks)

**AC-3.3.2:** Golden file тесты для обоих промптов

**Given** GenerateEpicPlanPatchPrompt called with test issues, content, and stack
**When** output compared to golden file
**Then** matches `plan/testdata/TestPatchPrompt_EpicPlan.golden`

**Given** GenerateTasksPatchPrompt called with test issues, content, epicID, and stack
**When** output compared to golden file
**Then** matches `plan/testdata/TestPatchPrompt_Tasks.golden`

**AC-3.3.3:** Промпты используют StackHints если доступны

**Given** stack="go"
**When** GenerateEpicPlanPatchPrompt or GenerateTasksPatchPrompt called
**Then** output contains Go-specific hints from StackHints

**Given** stack=""
**When** same functions called
**Then** output uses generic examples (no stack-specific content)

**AC-3.3.4:** Two-stage assembly (template -> strings.Replace)

**Given** patch prompt templates with `{{.Field}}` and `__PLACEHOLDER__` markers
**When** Generate*PatchPrompt functions execute
**Then** Stage 1 renders text/template for structural logic (StackHints conditionals)
**And** Stage 2 applies strings.Replace for user content (__ISSUES__, __CONTENT__, __EPIC_ID__)
**And** unreplacedPlaceholderRe validation passes (no leftover __PLACEHOLDER__ patterns)

## Tasks / Subtasks

- [ ] Task 1: Создать `plan/prompts/patch-epic-plan.md` (AC: 3.3.1, 3.3.3)
  - [ ] 1.1 Создать промпт-шаблон с ролью: "You are a plan patcher. Your job is to fix specific issues in an epic plan"
  - [ ] 1.2 Секция "Patch Contract" с 5 правилами:
    - Rule 1: CAN add new epics mentioned in ISSUES
    - Rule 2: CAN change/fix items explicitly mentioned in ISSUES
    - Rule 3: SHOULD NOT delete or rewrite items not mentioned in ISSUES
    - Rule 4: CANNOT change epic IDs without explicit request
    - Rule 5: Number of epics after patch >= before patch
  - [ ] 1.3 Секция "Current Epic Plan": `__CONTENT__` placeholder
  - [ ] 1.4 Секция "Issues to Fix": `__ISSUES__` placeholder
  - [ ] 1.5 StackHints conditional: `{{if .StackHints}}` block для stack-specific guidance
  - [ ] 1.6 Response Format: "Output ONLY the patched epic_plan.md content"
- [ ] Task 2: Создать `plan/prompts/patch-tasks.md` (AC: 3.3.1, 3.3.3)
  - [ ] 2.1 Создать промпт-шаблон с ролью: "You are a plan patcher. Your job is to fix specific issues in a task plan"
  - [ ] 2.2 Секция "Patch Contract" с 5 правилами (адаптировано для задач):
    - Rule 1: CAN add new tasks mentioned in ISSUES
    - Rule 2: CAN change/fix tasks explicitly mentioned in ISSUES
    - Rule 3: SHOULD NOT delete or rewrite tasks not mentioned in ISSUES
    - Rule 4: CANNOT change task ordering/numbering without explicit request
    - Rule 5: Number of tasks after patch >= before patch
  - [ ] 2.3 Секция "Epic Context": `__EPIC_ID__` placeholder
  - [ ] 2.4 Секция "Current Tasks Plan": `__CONTENT__` placeholder
  - [ ] 2.5 Секция "Issues to Fix": `__ISSUES__` placeholder
  - [ ] 2.6 StackHints conditional: `{{if .StackHints}}` block
  - [ ] 2.7 Response Format: "Output ONLY the patched sprint-tasks.md content"
- [ ] Task 3: Создать `plan/patch.go` — функции генерации промптов (AC: 3.3.2, 3.3.3, 3.3.4)
  - [ ] 3.1 Добавить `//go:embed prompts/patch-epic-plan.md` + `//go:embed prompts/patch-tasks.md` в `plan/prompt.go`
  - [ ] 3.2 Добавить accessor: `PatchEpicPlanPrompt() string`, `PatchTasksPrompt() string`
  - [ ] 3.3 Создать `plan/patch.go` с `GenerateEpicPlanPatchPrompt(issues, originalPlan, stack string) (string, error)`
  - [ ] 3.4 Создать `GenerateTasksPatchPrompt(issues, originalTasks, epicID, stack string) (string, error)`
  - [ ] 3.5 Two-stage assembly в каждой функции:
    - Stage 1: `template.New().Option("missingkey=error").Parse(patchPrompt)` с data struct (`StackHints`)
    - Stage 2: `strings.ReplaceAll` для `__ISSUES__`, `__CONTENT__`, `__EPIC_ID__`
  - [ ] 3.6 Post-assembly validation: `unreplacedPlaceholderRe` check (reuse из prompt.go)
  - [ ] 3.7 Error wrapping: `fmt.Errorf("plan: patch epic-plan prompt: %w", err)` / `fmt.Errorf("plan: patch tasks prompt: %w", err)`
- [ ] Task 4: Создать `plan/patch_test.go` — тесты (AC: 3.3.1, 3.3.2, 3.3.3, 3.3.4)
  - [ ] 4.1 `TestPatchPrompt_EpicPlan` — вызвать GenerateEpicPlanPatchPrompt с тестовыми данными:
    - Assert: содержит issues text
    - Assert: содержит original plan content
    - Assert: содержит patch contract keywords ("CAN add", "SHOULD NOT delete", "CANNOT change")
    - Assert: содержит "epic" / "epics" (scope-specific)
    - Assert: НЕ содержит unreplaced `__ISSUES__` / `__CONTENT__`
    - Golden file comparison
  - [ ] 4.2 `TestPatchPrompt_Tasks` — вызвать GenerateTasksPatchPrompt:
    - Assert: содержит issues text, original content, epicID
    - Assert: содержит patch contract keywords
    - Assert: содержит "task" / "tasks" (scope-specific)
    - Assert: НЕ содержит unreplaced `__ISSUES__` / `__CONTENT__` / `__EPIC_ID__`
    - Golden file comparison
  - [ ] 4.3 `TestPatchPrompt_EpicPlan_WithStack` — stack="go":
    - Assert: содержит Go-specific hints
  - [ ] 4.4 `TestPatchPrompt_EpicPlan_NoStack` — stack="":
    - Assert: НЕ содержит Go-specific hints
  - [ ] 4.5 `TestPatchPrompt_Tasks_WithStack` — аналогично с stack="go"
  - [ ] 4.6 `TestPatchPrompt_Tasks_NoStack` — аналогично с stack=""
  - [ ] 4.7 `TestGenerateEpicPlanPatchPrompt_EmptyIssues` — issues="" → error или empty section (определить поведение)
  - [ ] 4.8 `TestGenerateTasksPatchPrompt_EmptyEpicID` — epicID="" → промпт без epic context section
- [ ] Task 5: Финальная проверка
  - [ ] 5.1 `go test ./plan/... -count=1` проходит
  - [ ] 5.2 `go test -race ./plan/... -count=1` проходит
  - [ ] 5.3 `go test ./plan/... -count=1 -update` для создания golden files
  - [ ] 5.4 Все pre-existing тесты проходят без изменений

## Dev Notes

### Архитектурный контекст

Эта стори создаёт **промпты и функции генерации промптов** для инкрементального патча планов. Сами промпты не вызываются в этой стори — подключение к runPhase() происходит в Story 2.4 (Wire patch).

**Два промпта:**
1. `patch-epic-plan.md` — для патча Phase 1 epic plan (YAML frontmatter + markdown body)
2. `patch-tasks.md` — для патча Phase 2 per-epic tasks (sprint-tasks.md format)

### Patch Contract (5 правил)

Контракт патча — ключевое ограничение для LLM. Без него LLM может переписать весь план:

1. **CAN add** — новые элементы, упомянутые в ISSUES
2. **CAN change/fix** — элементы, явно упомянутые в ISSUES
3. **SHOULD NOT delete/rewrite** — элементы, не упомянутые в ISSUES
4. **CANNOT change IDs** — без явного требования (epic IDs, task numbering)
5. **Count invariant** — количество после патча >= до патча

Правила 3 и 5 предотвращают "catastrophic patch" (LLM удаляет всё и пишет заново).

### Signature Mismatch: PatchFn vs GenerateTasksPatchPrompt

`phaseOpts.PatchFn` имеет сигнатуру `func(issues, content, stack string) (string, error)` — 3 строковых параметра.

`GenerateTasksPatchPrompt` имеет 4 параметра: `(issues, originalTasks, epicID, stack string)`.

Это ожидаемо и решается в **Story 2.4 (Wire patch)** через closure:
```go
PatchFn: func(issues, content, stack string) (string, error) {
    return GenerateTasksPatchPrompt(issues, content, epicID, stack)
},
```

В этой стори просто создаём функции с правильными сигнатурами.

### Two-stage Assembly (паттерн из prompt.go)

Все Generate* functions в prompt.go используют один паттерн:

**Stage 1** — `text/template` для структурной логики:
- `{{if .StackHints}}` conditional blocks
- Цикл `{{range}}` (не нужен для patch — нет input documents)

**Stage 2** — `strings.ReplaceAll` для пользовательского контента:
- `__CONTENT__` → originalPlan/originalTasks
- `__ISSUES__` → review issues text
- `__EPIC_ID__` → epicID (только для tasks patch)

**Post-assembly** — `unreplacedPlaceholderRe` check (reuse `var unreplacedPlaceholderRe` из prompt.go).

Зачем two-stage: template injection guard. User content может содержать `{{}}` — Stage 2 inject после template processing.

### Embed и accessor паттерн

В `plan/prompt.go` уже есть:
```go
//go:embed prompts/review.md
var reviewPrompt string

func ReviewPrompt() string { return reviewPrompt }
```

Добавить аналогично:
```go
//go:embed prompts/patch-epic-plan.md
var patchEpicPlanPrompt string

//go:embed prompts/patch-tasks.md
var patchTasksPrompt string

func PatchEpicPlanPrompt() string { return patchEpicPlanPrompt }
func PatchTasksPrompt() string { return patchTasksPrompt }
```

### StackHints в patch промптах

Patch промпты проще review промптов — не нужен ReviewExample. Используем только `{{if .StackHints}}` conditional для общих stack-specific подсказок:
- Формат файловых путей (Go: `package/file.go`, TS: `src/module/file.ts`)
- Модуль-система (`packages` / `modules`)

Template data struct для patch: только `StackHints *StackHints` (reuse из prompt.go).

### Файловая структура patch.go

```go
package plan

// GenerateEpicPlanPatchPrompt assembles the epic-plan patch prompt.
// Stage 1: text/template renders structure (StackHints conditional).
// Stage 2: strings.Replace injects issues and content.
func GenerateEpicPlanPatchPrompt(issues, originalPlan, stack string) (string, error) {
    data := struct{ StackHints *StackHints }{
        StackHints: LookupStackHints(stack),
    }
    replacements := map[string]string{
        "__ISSUES__":  issues,
        "__CONTENT__": originalPlan,
    }
    // Stage 1 + Stage 2 + validation (same pattern as GeneratePrompt)
}

// GenerateTasksPatchPrompt assembles the tasks patch prompt.
// Stage 1: text/template renders structure (StackHints conditional).
// Stage 2: strings.Replace injects issues, content, and epicID.
func GenerateTasksPatchPrompt(issues, originalTasks, epicID, stack string) (string, error) {
    // Similar pattern, adds __EPIC_ID__ replacement
}
```

### Golden Files

Новые golden files (создаются через `-update`):
- `plan/testdata/TestPatchPrompt_EpicPlan.golden`
- `plan/testdata/TestPatchPrompt_Tasks.golden`

Существующие golden files НЕ затронуты (промпты генерации и ревью не меняются).

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ вызывать patch промпты из runPhase — это Story 2.4
- НЕ менять существующие промпты (plan.md, review.md, epic-review.md)
- НЕ менять phaseOpts.PatchFn signature — она уже определена в Story 2.1
- НЕ менять config — нет новых config fields
- НЕ добавлять новые зависимости
- НЕ дублировать two-stage assembly логику — extract helper если повторяется >2 раз (DRY threshold)
- НЕ использовать `os.Exit` в plan/
- НЕ создавать circular dependencies

### Project Structure Notes

- `plan/prompts/patch-epic-plan.md` — НОВЫЙ файл: промпт для патча epic plan
- `plan/prompts/patch-tasks.md` — НОВЫЙ файл: промпт для патча tasks
- `plan/patch.go` — НОВЫЙ файл: GenerateEpicPlanPatchPrompt + GenerateTasksPatchPrompt
- `plan/prompt.go` — СУЩЕСТВУЮЩИЙ файл: добавить embed vars + accessor functions
- `plan/patch_test.go` — НОВЫЙ файл: тесты для patch prompt functions
- `plan/testdata/TestPatchPrompt_EpicPlan.golden` — НОВЫЙ файл (created by -update)
- `plan/testdata/TestPatchPrompt_Tasks.golden` — НОВЫЙ файл (created by -update)
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей

### References

- [Source: docs/epics-planner-v3.md#Story 2.3: Patch prompts + functions] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 3.3] -- AC-3.3.1..AC-3.3.4
- [Source: docs/prd-planner-v3.md#FR14] -- Incremental patch requirement
- [Source: plan/prompt.go] -- existing prompt assembly pattern (two-stage, embed, StackHints)
- [Source: plan/prompt.go:GeneratePrompt] -- reference implementation of two-stage assembly (строка 73)
- [Source: plan/prompt.go:unreplacedPlaceholderRe] -- post-assembly validation regex (строка 44)
- [Source: plan/stack.go:StackHints] -- StackHints struct definition (строка 5)
- [Source: plan/stack.go:LookupStackHints] -- stack-to-hints lookup (строка 36)
- [Source: plan/plan.go:phaseOpts.PatchFn] -- PatchFn signature: func(string, string, string) (string, error) (строка 91)
- [Source: plan/plan.go:runReviewLoop] -- where PatchFn is called (строка 235)

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-opus-4-6

### Debug Log References

### Completion Notes List

- AC-3.3.1: Both prompts contain 5-rule patch contract (CAN add, CAN change/fix, SHOULD NOT delete, CANNOT change IDs, Count invariant)
- AC-3.3.2: Golden files created: TestPatchPrompt_EpicPlan.golden, TestPatchPrompt_Tasks.golden
- AC-3.3.3: StackHints conditional renders Go-specific guidance when stack="go", omitted when stack=""
- AC-3.3.4: Two-stage assembly: Stage 1 text/template for StackHints, Stage 2 strings.ReplaceAll for __CONTENT__/__ISSUES__/__EPIC_ID__, unreplacedPlaceholderRe validation
- 8 tests total: 2 golden+contract, 4 stack with/without, 2 edge cases (empty issues, empty epicID)
- 3 pre-existing test failures (severity tag filtering) unchanged

### File List

- plan/prompts/patch-epic-plan.md — NEW: epic plan patch prompt template with 5-rule contract
- plan/prompts/patch-tasks.md — NEW: tasks patch prompt template with 5-rule contract
- plan/patch.go — NEW: GenerateEpicPlanPatchPrompt + GenerateTasksPatchPrompt
- plan/prompt.go — added embed vars + accessor functions for patch prompts
- plan/patch_test.go — NEW: 8 tests for patch prompt generation
- plan/testdata/TestPatchPrompt_EpicPlan.golden — NEW: golden file
- plan/testdata/TestPatchPrompt_Tasks.golden — NEW: golden file
- docs/sprint-artifacts/v3-2-3-patch-prompts.md — status → review
- docs/sprint-artifacts/sprint-status.yaml — v3-2-3 → review
