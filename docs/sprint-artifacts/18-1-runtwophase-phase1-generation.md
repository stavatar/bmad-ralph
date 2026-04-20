# Story 18.1: RunTwoPhase entry point + Phase 1 генерация

Status: done

## Story

As a разработчик,
I want запустить Phase 1 через `plan.RunTwoPhase()`,
So that Claude генерирует `epic_plan.md` из входных документов.

## Acceptance Criteria

1. **`RunTwoPhase(ctx context.Context, cfg *config.Config, opts PlanOpts) error`** — единственный entry point для двухфазного flow в `plan/orchestrator.go` (NEW)

2. **Phase 1 промпт собирается через `config.AssemblePrompt()`** с шаблоном `phase1.md` и данными Phase1Data struct

3. **`session.Execute(ctx, opts)` вызывается** с собранным промптом, `MaxTurns: 0` (unlimited), `OutputJSON: true`, `DangerouslySkipPermissions: true`

4. **Результат парсится через `ParseEpicPlan()`** — содержимое файла `{PlanOutputDir}/epic_plan.md` читается после сессии (Claude пишет файл через Write tool)

5. **Результат валидируется через `ValidateEpicPlan()`** — при ошибке валидатора → retry Phase 1 до `cfg.PlanMaxRetries`. Auto-accept **запрещён** для Go-валидатора (Failure Mode #3)

6. **Результат записывается атомарно** в `{PlanOutputDir}/epic_plan.md` через `writeAtomic`

7. **После валидации вызывается `runPhase2AndReview()`** — unexported stub, возвращает nil (реализуется в Epic 19)

8. **Ошибка session.Execute** оборачивается `fmt.Errorf("plan: phase1: %w", err)`

9. **Ошибка ParseEpicPlan** (невалидный YAML) → retry Phase 1 до `cfg.PlanMaxRetries`. После исчерпания — ошибка (НЕ auto-accept)

10. **Dir bootstrap**: `os.MkdirAll(cfg.PlanOutputDir, 0o755)` перед записью

11. **Промпт `phase1.md` создан** в `plan/prompts/phase1.md`: input = PRD + Architecture документы, output = YAML frontmatter с эпиками

12. **Тесты в `plan/orchestrator_test.go`**:
    - Happy path: Phase 1 генерация → parse → validate → stub Phase 2
    - Retry на валидаторе: первый вызов → невалидный YAML, retry → валидный
    - Max retries exhausted: все retry → невалидный → ошибка (не auto-accept)
    - Session error: session.Execute → ошибка → wrapped error

13. **`go test ./plan/... -count=1` проходит**

## Tasks / Subtasks

- [x] Task 1: Создать `plan/prompts/phase1.md` (AC: #11)
  - [x] Промпт для Claude: input документы (PRD, Architecture), output = epic_plan.md с YAML frontmatter
  - [x] Template conditionals для PlanOpts.Inputs (loop по файлам с ролями)
  - [x] Output format: YAML frontmatter с EpicPlan структурой (epics, shared_files, all_frs)

- [x] Task 2: Определить `Phase1Data` struct для template (AC: #2)
  - [x] Struct с полями для Phase 1 template rendering
  - [x] Используется с `config.AssemblePrompt(phase1Template, phase1Data, replacements)`

- [x] Task 3: Создать `plan/orchestrator.go` с `RunTwoPhase` (AC: #1, #3, #4, #5, #6, #7, #8, #9, #10)
  - [x] `RunTwoPhase` entry point: dir bootstrap → Phase 1 → parse → validate → retry loop → Phase 2 stub
  - [x] `runPhase1` unexported: assemble prompt → session.Execute → read file → return content
  - [x] `runPhase2AndReview` unexported stub: return nil
  - [x] Retry loop: ParseEpicPlan error OR ValidateEpicPlan error → retry до cfg.PlanMaxRetries
  - [x] Error wrapping: `"plan: phase1: ..."` prefix
  - [x] `writeAtomic` reuse из plan/plan.go (уже в пакете)

- [x] Task 4: Embed phase1.md промпт (AC: #11)
  - [x] `//go:embed prompts/phase1.md` в orchestrator.go
  - [x] `var phase1Prompt string`

- [x] Task 5: Написать тесты `plan/orchestrator_test.go` (AC: #12, #13)
  - [x] Mock session через `config.ClaudeCommand` (scenario-based)
  - [x] Happy path: mock пишет valid epic_plan.md → parse → validate → success
  - [x] Retry on validator: mock пишет invalid → retry → mock пишет valid → success
  - [x] Max retries exhausted: all retries produce invalid → error (YAML + DAG)
  - [x] Session error: mock returns error → wrapped error
  - [x] Default output dir fallback
  - [x] Phase1 prompt rendering

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** P5.13 (Phase 1 flow), D2 (EpicPlan)
- **FR1:** Phase 1 генерирует epic_plan.md
- **Файлы:** `plan/orchestrator.go` (NEW), `plan/prompts/phase1.md` (NEW)
- **Dependency direction:** `plan/` → `session`, `config`. Не импортирует `runner/`, `gates/`

### Session Execute паттерн

Аналогично `plan.runGenerate()` из plan.go:
- `session.Execute(ctx, session.Options{...})` → `session.ParseResult(raw, 0)` не нужен если Claude пишет файл
- Claude пишет epic_plan.md через Write tool → читаем `os.ReadFile(epicPlanPath)` после сессии
- Fallback на `result.Output` если файл не записан (тесты, error paths)

### Retry семантика

Два типа ошибок при retry:
1. **ParseEpicPlan error** (невалидный YAML) — retry, auto-accept запрещён
2. **ValidateEpicPlan error** (цикл в DAG, orphan deps) — retry, auto-accept запрещён

Это отличается от LLM-ревью (Story 18-2) где auto-accept разрешён.

### runPhase2AndReview stub

```go
func runPhase2AndReview(ctx context.Context, cfg *config.Config, plan *EpicPlan) error {
    return nil // TODO: реализация в Epic 19
}
```

Epic 19 (Story 19-4) заменит stub на реальную реализацию.

### Prerequisites

- Story 17-1: `config.AssemblePrompt(tmpl, data any, replacements)` — signature `any`
- Story 17-2: `cfg.PlanOutputDir`, `cfg.PlanMaxRetries` (constants + defaults + validation)
- Story 17-3: `EpicPlan`, `Epic`, `ParseEpicPlan`
- Story 17-4: `ValidateEpicPlan`, `TopoWaves`

### References

- [Source: docs/epics-plan-improvement.md#Story 2.1] — полные AC
- [Source: docs/architecture-plan-improvement.md#5.13] — Phase 1 flow
- [Source: docs/architecture-plan-improvement.md#Decision 2] — EpicPlan data model
- [Source: plan/plan.go:198-223] — runGenerate паттерн (session + file read)

## Dev Agent Record

### Files Created
- `plan/orchestrator.go` — RunTwoPhase entry point, runPhase1, runPhase2AndReview stub, Phase1Data struct
- `plan/orchestrator_test.go` — 8 tests: happy path, retry on validator, retry on parse error, max retries exhausted (YAML), max retries exhausted (DAG), session error, default output dir, prompt rendering
- `plan/prompts/phase1.md` — Phase 1 prompt template with input loop, output format, decomposition rules

### AC Coverage
- AC #1: RunTwoPhase(ctx, cfg, opts) in plan/orchestrator.go ✓
- AC #2: Phase1Data struct with Inputs + OutputPath ✓
- AC #3: session.Execute with MaxTurns:0, OutputJSON:true, DangerouslySkipPermissions:true ✓
- AC #4: ParseEpicPlan on file content after session ✓
- AC #5: ValidateEpicPlan with retry, no auto-accept ✓
- AC #6: writeAtomic for validated content ✓
- AC #7: runPhase2AndReview stub returns nil ✓
- AC #8: Error wrapping with "plan: phase1:" prefix ✓
- AC #9: ParseEpicPlan error → retry, no auto-accept ✓
- AC #10: os.MkdirAll before write ✓
- AC #11: phase1.md prompt created with go:embed ✓
- AC #12: 8 test scenarios covering all required paths ✓
- AC #13: go test ./plan/... -count=1 passes ✓

### Test Results
```
=== RUN   TestRunTwoPhase_HappyPath             --- PASS
=== RUN   TestRunTwoPhase_RetryOnValidator       --- PASS
=== RUN   TestRunTwoPhase_RetryOnParseError      --- PASS
=== RUN   TestRunTwoPhase_MaxRetriesExhausted    --- PASS
=== RUN   TestRunTwoPhase_MaxRetriesExhausted_Validator --- PASS
=== RUN   TestRunTwoPhase_SessionError           --- PASS
=== RUN   TestRunTwoPhase_DefaultOutputDir       --- PASS
=== RUN   TestPhase1Prompt_Renders               --- PASS
ok  github.com/bmad-ralph/bmad-ralph/plan  0.232s
```
