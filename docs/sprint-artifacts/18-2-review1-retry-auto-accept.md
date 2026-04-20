# Story 18.2: Review #1 + retry + auto-accept

Status: done

## Story

As a разработчик,
I want LLM-ревью проверяло семантику `epic_plan.md`,
So that бессмысленные или неполные декомпозиции ловятся до Phase 2.

## Acceptance Criteria

1. **`RunReview1(ctx context.Context, cfg *config.Config, epicPlanContent string, maxRetries int) (string, error)`** в `plan/review1.go` (NEW)
   - Возвращает `("", nil)` при PASS
   - Возвращает `(issues, nil)` при ISSUES (issues = текст проблем)
   - Возвращает `("", err)` при ошибке session.Execute

2. **Промпт `review1.md` собирается** через `config.AssemblePrompt()` с содержимым `epic_plan.md`

3. **`session.Execute()` вызывается** с собранным промптом

4. **Ответ парсится**: `PASS` или `ISSUES: ...`
   - Строка начинающаяся с `"PASS"` (case-insensitive trim) → review passed
   - Всё остальное → issues text

5. **Review #1 возвращает `PASS`** → Phase 1 считается успешной, переход к Phase 2

6. **Review #1 возвращает `ISSUES` и retry доступен** → Phase 1 перегенерируется с feedback из ISSUES
   - Весь цикл (generate → validate → review) повторяется
   - Feedback injection через `session.Options.InjectFeedback`

7. **Review #1 возвращает `ISSUES` после исчерпания retry** → auto-accept с предупреждением в stderr: `"review #1: auto-accepted after N retries"`
   - Переход к Phase 2 (НЕ ошибка)

8. **`RunReview1` вызывается из `RunTwoPhase`** после Go-валидатора (порядок: ParseEpicPlan → ValidateEpicPlan → RunReview1)

9. **Промпт `review1.md`** проверяет: осмысленность описаний, полнота декомпозиции, реалистичность DAG

10. **Тесты в `plan/review1_test.go`**:
    - PASS: mock возвращает "PASS" → success, empty issues
    - ISSUES + retry: mock возвращает "ISSUES: ..." → issues text returned
    - Auto-accept: issues after max retries → warning logged, no error
    - Session error: session.Execute fails → wrapped error
    - Parse variants: "PASS", "pass", "PASS\n", " PASS " → all treated as PASS

11. **Интеграция с RunTwoPhase** — обновить `plan/orchestrator.go`:
    - После ValidateEpicPlan success → вызвать RunReview1
    - PASS → proceed to Phase 2
    - ISSUES → retry Phase 1 generate с feedback
    - Auto-accept after max retries → proceed to Phase 2 с warning

12. **`go test ./plan/... -count=1` проходит**

## Tasks / Subtasks

- [x] Task 1: Создать `plan/prompts/review1.md` (AC: #9)
  - [x] Промпт: input = epic_plan.md content via __EPIC_PLAN__ placeholder, output = PASS или ISSUES: ...
  - [x] Проверки: Description Quality, Decomposition Completeness, DAG Realism, Shared Files, Epic Sizing
  - [x] Через `config.AssemblePrompt(review1Prompt, Review1Data{}, replacements)`

- [x] Task 2: Реализовать `RunReview1` в `plan/review1.go` (AC: #1-#4)
  - [x] Assemble prompt via `config.AssemblePrompt`
  - [x] `session.Execute(ctx, opts)` с промптом
  - [x] Parse response: case-insensitive `strings.HasPrefix(strings.ToUpper(trimmed), "PASS")` → ("", nil)
  - [x] Иначе → (trimmed output, nil)
  - [x] Session error → ("", fmt.Errorf("plan: review1: %w", err))
  - [x] Embed: `//go:embed prompts/review1.md`

- [x] Task 3: Интегрировать в RunTwoPhase (AC: #6, #7, #8, #11)
  - [x] Обновить retry loop в `orchestrator.go`:
    - Phase 1 generate → ParseEpicPlan → ValidateEpicPlan → RunReview1
    - PASS → break, proceed to Phase 2
    - ISSUES → retry Phase 1 with feedback (InjectFeedback = issues)
    - Max retries exhausted on ISSUES → auto-accept, log warning, proceed
  - [x] Порядок: Go-валидатор = hard fail (no auto-accept), LLM-ревью = soft fail (auto-accept)
  - [x] runPhase1 renamed to runPhase1WithFeedback (accepts feedback string)

- [x] Task 4: Написать тесты (AC: #10, #12)
  - [x] `plan/review1_test.go` (NEW): RunReview1 PASS (5 variants), ISSUES, SessionError, Prompt rendering
  - [x] Обновить `plan/orchestrator_test.go`: ReviewIssuesRetry, ReviewAutoAccept, ReviewSessionError
  - [x] Existing orchestrator tests updated with review mock steps

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** P5.12 (RunReview1), FR12 (LLM-ревью #1), FR15 (auto-accept partial)
- **Файлы:** `plan/review1.go` (NEW), `plan/prompts/review1.md` (NEW), `plan/orchestrator.go` (MOD)
- **Dependency direction:** `plan/` → `session`, `config`

### Отличие от Go-валидатора

| Проверка | Ошибка | Auto-accept |
|----------|--------|-------------|
| Go-валидатор (ParseEpicPlan + ValidateEpicPlan) | Hard fail | Запрещён (Failure Mode #3) |
| LLM-ревью #1 (RunReview1) | Soft fail | Разрешён с предупреждением (Failure Mode #2) |

### Retry flow в RunTwoPhase

```
for attempt := 0; attempt <= maxRetries; attempt++ {
    content = runPhase1(ctx, cfg, prompt, feedback)
    plan = ParseEpicPlan(content)     // hard fail → retry
    ValidateEpicPlan(plan)            // hard fail → retry
    issues = RunReview1(ctx, cfg, content, ...)
    if issues == "" { break }         // PASS → done
    if attempt == maxRetries {
        log warning "auto-accepted"
        break                         // soft fail → proceed
    }
    feedback = issues                 // retry with feedback
}
```

### Отличие от Review #2

Review #1 проверяет один документ (epic_plan.md) — семантика, полнота, реалистичность DAG.
Review #2 (Story 20-2) проверяет кросс-эпик consistency всех per-epic файлов.

### Паттерн из plan.runReview

Аналогичный паттерн: `plan/plan.go:227-255` — `runReview()` возвращает issues string. Та же семантика: empty = PASS, non-empty = ISSUES.

### Prerequisites

- Story 18-1: `RunTwoPhase`, `orchestrator.go`, Phase 1 generate flow
- Story 17-1: `config.AssemblePrompt(tmpl, data any, replacements)`

### References

- [Source: docs/epics-plan-improvement.md#Story 2.2] — полные AC
- [Source: docs/architecture-plan-improvement.md#5.12] — RunReview1
- [Source: plan/plan.go:227-255] — существующий runReview паттерн

## Dev Agent Record

### Files Created
- `plan/review1.go` — RunReview1, Review1Data, review1Prompt embed
- `plan/review1_test.go` — 4 test functions: PASS (5 variants), ISSUES, SessionError, Prompt rendering
- `plan/prompts/review1.md` — Review #1 prompt with 5-point checklist, PASS/ISSUES response format

### Files Modified
- `plan/orchestrator.go` — RunTwoPhase retry loop now includes RunReview1 after ValidateEpicPlan; runPhase1 renamed to runPhase1WithFeedback with InjectFeedback support; auto-accept warning on max retries
- `plan/orchestrator_test.go` — existing tests updated with review mock steps; 3 new tests: ReviewIssuesRetry, ReviewAutoAccept, ReviewSessionError

### AC Coverage
- AC #1: RunReview1 returns ("", nil) for PASS, (issues, nil) for ISSUES, ("", err) on error ✓
- AC #2: Prompt assembled via config.AssemblePrompt with __EPIC_PLAN__ replacement ✓
- AC #3: session.Execute called with MaxTurns:0, OutputJSON:true, DangerouslySkipPermissions:true ✓
- AC #4: Response parsed: case-insensitive PASS prefix check ✓
- AC #5: PASS → proceed to Phase 2 ✓
- AC #6: ISSUES + retry available → re-generate with InjectFeedback ✓
- AC #7: ISSUES after max retries → auto-accept with warning ✓
- AC #8: RunReview1 called after ValidateEpicPlan in RunTwoPhase ✓
- AC #9: review1.md checks description quality, completeness, DAG realism, shared files, sizing ✓
- AC #10: Tests cover PASS variants, ISSUES, auto-accept, session error, prompt rendering ✓
- AC #11: RunTwoPhase updated with review integration ✓
- AC #12: go test ./plan/... -count=1 passes ✓

### Test Results
```
ok  github.com/bmad-ralph/bmad-ralph/plan  0.408s
```
All 13 orchestrator tests + 4 review1 tests + existing tests = PASS
