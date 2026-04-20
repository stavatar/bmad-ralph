# Story 20.2: RunReview2 + retry + auto-accept

Status: done

## Story

As a разработчик,
I want кросс-эпик LLM-ревью обнаруживало пересечения и пропуски между эпиками,
So that финальный набор задач целостный и полный.

## Acceptance Criteria

1. **`RunReview2(ctx context.Context, cfg *config.Config, plan *EpicPlan, outputDir string, maxRetries int) error`** в `plan/review2.go` (MOD — добавить к EpicSummary из Story 20-1)

2. **Промпт `review2.md` собирается** со всеми EpicSummary через `config.AssemblePrompt()`. `session.Execute()` вызывается

3. **Ответ парсится**: `PASS` или `ISSUES: epic-2: ..., epic-5: ...`
   - `PASS` → Phase 2 считается успешной, return nil
   - `ISSUES` → parse epic IDs + per-epic feedback text

4. **ISSUES + retry доступен**: ТОЛЬКО проблемные эпики перегенерируются:
   - `ISSUES: epic-2: overlapping tasks with epic-3` → epic-2 перегенерируется с feedback
   - epic-3 НЕ перегенерируется (если не упомянут в ISSUES)
   - Per-epic feedback injection: секция `## Review Feedback` добавляется в промпт Phase 2 проблемного эпика
   - После перегенерации → новый `BuildEpicSummaries()` → новый Review #2

5. **ISSUES после исчерпания retry**: auto-accept с предупреждением `"review #2: auto-accepted after N retries"`. Return nil (не ошибка)

6. **Per-epic regeneration**: вызывает `RunWave` только для проблемных эпиков (reuse pool.go из Story 19-2). Feedback передаётся через `Phase2Data.Feedback` (Story 19-3)

7. **Промпт `review2.md`** проверяет:
   - Перекрытия задач между эпиками (overlapping tasks)
   - Пропущенные FR (uncovered FRs from AllFRs)
   - Ownership-нарушения (shared_files owner mismatch)

8. **Интеграция в `runPhase2AndReview`**: после всех волн Phase 2 → вызвать `RunReview2`. Обновить `plan/orchestrator.go` (MOD)

9. **Тесты в `plan/review2_test.go`** (MOD — добавить к тестам BuildEpicSummaries):
   - PASS: mock returns "PASS" → success
   - ISSUES + retry: mock returns "ISSUES: epic-2: ..." → epic-2 regenerated with feedback → PASS
   - Auto-accept: issues after max retries → warning logged, no error
   - Parse ISSUES: multiple epics → correct epic IDs extracted
   - Session error: session.Execute fails → wrapped error

10. **`go test ./plan/... -count=1` проходит**

## Tasks / Subtasks

- [x] Task 1: Создать `plan/prompts/review2.md` (AC: #7)
  - [x]Template с EpicSummary data: task counts, FR coverage, file counts, samples
  - [x]Instructions: check overlaps, uncovered FRs, ownership violations
  - [x]Output format: PASS or ISSUES: epic-ID: description

- [x] Task 2: Реализовать ISSUES parsing (AC: #3)
  - [x]Parse `"ISSUES: epic-2: desc, epic-5: desc"` → `map[string]string{epicID: feedback}`
  - [x]Handle multiline ISSUES format
  - [x]PASS detection: same as Review #1 (`strings.HasPrefix(trimmed, "PASS")`)

- [x] Task 3: Реализовать `RunReview2` (AC: #1, #2, #4, #5, #6)
  - [x]`BuildEpicSummaries(outputDir, plan)` → summaries
  - [x]`config.AssemblePrompt(review2Prompt, data, replacements)` → prompt
  - [x]`session.Execute(ctx, opts)` → parse response
  - [x]PASS → return nil
  - [x]ISSUES → extract per-epic feedback → regenerate only affected epics via RunWave
  - [x]Retry loop: regenerate → BuildEpicSummaries → Review #2 again
  - [x]Auto-accept after maxRetries: log warning, return nil
  - [x]Error wrapping: `fmt.Errorf("plan: review2: %w", err)`

- [x] Task 4: Embed review2.md промпт
  - [x]`//go:embed prompts/review2.md`
  - [x]`var review2Prompt string`

- [x] Task 5: Интегрировать в `runPhase2AndReview` (AC: #8)
  - [x]После волновой оркестрации (все waves done) → call RunReview2
  - [x]Update `plan/orchestrator.go`

- [x] Task 6: Написать тесты (AC: #9, #10)
  - [x]ISSUES parsing tests (table-driven)
  - [x]RunReview2 flow tests with mock session
  - [x]Integration with orchestrator

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** D5 (summary-based Review #2), P5.6 (retry flow), FR13, FR14, FR15
- **Файлы:** `plan/review2.go` (MOD), `plan/prompts/review2.md` (NEW), `plan/orchestrator.go` (MOD)

### ISSUES format parsing

Ожидаемый формат от Claude:
```
ISSUES: epic-2: overlapping tasks with epic-3 in auth module
epic-5: missing FR-14 coverage for payment processing
```

Парсинг: split по `\n`, для каждой строки extract `epic-ID:` prefix → `map[string]string`.

### Per-epic regeneration flow

```
RunReview2:
  1. BuildEpicSummaries → summaries
  2. AssemblePrompt(review2.md, summaries) → prompt
  3. session.Execute → response
  4. if PASS → return nil
  5. if ISSUES → parse affected epic IDs
  6. for each affected epic:
     - set Phase2Data.Feedback = per-epic feedback text
  7. RunWave(ctx, affectedEpicIDs, runFnWithFeedback, maxWorkers, "continue")
  8. goto 1 (retry)
```

### Отличие от Review #1

| Аспект | Review #1 | Review #2 |
|--------|-----------|-----------|
| Проверяет | epic_plan.md (1 документ) | Все per-epic файлы (N документов) |
| Input | Full content | EpicSummary (compact) |
| При ISSUES | Regenerate entire Phase 1 | Regenerate ONLY affected epics |
| Feedback | InjectFeedback (session-level) | Phase2Data.Feedback (per-epic) |

### Auto-accept — одинаковый паттерн

Review #1 (Story 18-2) и Review #2 (эта story) используют одинаковый auto-accept паттерн: после maxRetries → предупреждение в stderr, proceed.

### Prerequisites

- Story 20-1: `EpicSummary`, `BuildEpicSummaries`
- Story 19-2: `RunWave` (для per-epic regeneration)
- Story 19-3: `runEpicSession`, `Phase2Data.Feedback`
- Story 19-4: `runPhase2AndReview` (интеграция)
- Story 17-1: `config.AssemblePrompt(tmpl, data any, replacements)`

### References

- [Source: docs/epics-plan-improvement.md#Story 4.2] — полные AC
- [Source: docs/architecture-plan-improvement.md#5.6] — Review #2 retry flow
- [Source: docs/architecture-plan-improvement.md#Decision 5] — Summary-based Review #2
