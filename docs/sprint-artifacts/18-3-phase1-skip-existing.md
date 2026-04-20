# Story 18.3: Phase 1 skip при существующем epic_plan.md

Status: done

## Story

As a разработчик,
I want пропускать Phase 1 если `epic_plan.md` уже существует,
So that повторный `ralph plan` не перегенерирует эпики, а сразу переходит к Phase 2.

## Acceptance Criteria

1. **Файл `{PlanOutputDir}/epic_plan.md` существует** → Phase 1 пропускается:
   - Сообщение в stderr: `"epic_plan.md exists, skipping Phase 1"`
   - Существующий файл загружается через `os.ReadFile`
   - Парсится через `ParseEpicPlan()`
   - Валидируется через `ValidateEpicPlan()`
   - При валидном файле → переход к Phase 2

2. **Существующий файл невалиден** (ParseEpicPlan или ValidateEpicPlan error):
   - Ошибка `"plan: existing epic_plan invalid: ..."` с wrapped inner error
   - Phase 2 НЕ запускается
   - Для перегенерации — удалить файл вручную

3. **Файл `{PlanOutputDir}/epic_plan.md` НЕ существует** → Phase 1 запускается нормально (без изменений существующего flow)

4. **`--force-phase1` = Post-MVP** — не реализуется в этой story. Только документировать в коде: `// TODO(post-mvp): --force-phase1 flag`

5. **Проверка через `os.Stat(epicPlanPath)`**: `err == nil` = файл существует, `os.IsNotExist(err)` = не существует, другие ошибки = wrap and return

6. **Тесты в `plan/orchestrator_test.go`** (MOD):
   - Skip: файл существует и валиден → Phase 1 не вызывается, Phase 2 вызывается
   - Invalid existing: файл существует но невалиден → ошибка, Phase 2 не вызывается
   - No file: файл не существует → Phase 1 запускается нормально
   - Read error: файл существует но os.ReadFile fails → wrapped error

7. **`go test ./plan/... -count=1` проходит**

## Tasks / Subtasks

- [x] Task 1: Добавить Phase 1 skip логику в `RunTwoPhase` (AC: #1, #2, #3, #4, #5)
  - [x] В начале RunTwoPhase: `os.Stat(epicPlanPath)`
  - [x] `err == nil`: log skip message, ReadFile → ParseEpicPlan → ValidateEpicPlan → Phase 2
  - [x] `errors.Is(err, os.ErrNotExist)`: continue to Phase 1 (existing flow)
  - [x] Other error: `fmt.Errorf("plan: stat epic_plan: %w", err)`
  - [x] Invalid existing: `fmt.Errorf("plan: existing epic_plan invalid: %w", err)`
  - [x] Comment: `// TODO(post-mvp): --force-phase1 flag`

- [x] Task 2: Добавить тесты (AC: #6, #7)
  - [x] Обновить `plan/orchestrator_test.go`
  - [x] Test skip: создать valid epic_plan.md в tmpdir → RunTwoPhase → verify Phase 1 session NOT called
  - [x] Test invalid existing: создать invalid file → RunTwoPhase → verify error message
  - [x] Test no file: empty dir → RunTwoPhase → verify Phase 1 session called
  - [x] Test read error: use file-as-directory trick for ReadFile failure

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** P5.13 (Phase 1 skip), FR5
- **Файл:** `plan/orchestrator.go` (MOD) — добавить skip логику в начало RunTwoPhase
- **os.ReadFile в plan/**: допустимо здесь — это чтение собственного output файла (epic_plan.md), не внешних input документов. Invariant "plan/ never reads input files" относится к PlanInput.Content (cmd/ layer заполняет)

### Расположение skip логики

Skip проверка — первое действие в RunTwoPhase, до dir bootstrap и Phase 1 generate:

```go
func RunTwoPhase(ctx context.Context, cfg *config.Config, opts PlanOpts) error {
    epicPlanPath := filepath.Join(cfg.PlanOutputDir, "epic_plan.md")

    // FR5: skip Phase 1 if epic_plan.md exists
    if _, err := os.Stat(epicPlanPath); err == nil {
        // skip Phase 1, load existing
        ...
        return runPhase2AndReview(ctx, cfg, plan)
    } else if !os.IsNotExist(err) {
        return fmt.Errorf("plan: stat epic_plan: %w", err)
    }

    // Phase 1: normal flow
    ...
}
```

### Валидация обязательна для существующего файла

Существующий epic_plan.md мог быть:
- Отредактирован вручную (broken YAML)
- Сгенерирован старой версией (missing fields)
- Повреждён (truncated write)

Поэтому ParseEpicPlan + ValidateEpicPlan обязательны даже при skip.

### Review #1 НЕ запускается при skip

При существующем файле LLM-ревью не нужно — файл уже прошёл ревью при генерации. Только Go-валидатор (детерминированный, <1 сек).

### Prerequisites

- Story 18-1: `RunTwoPhase`, `orchestrator.go`
- Story 17-3: `ParseEpicPlan`
- Story 17-4: `ValidateEpicPlan`

### References

- [Source: docs/epics-plan-improvement.md#Story 2.3] — полные AC
- [Source: docs/architecture-plan-improvement.md#5.13] — Phase 1 skip
