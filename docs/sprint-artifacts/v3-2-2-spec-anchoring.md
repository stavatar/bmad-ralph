# Story v3-2.2: Spec anchoring + MaxRetries=1

Status: done

## Story

As a developer,
I want AI review to check plan against input documents (PRD, architecture),
so that review doesn't drift into feedback loops from previous review cycles.

## Acceptance Criteria

**AC-3.2.1:** Review prompt содержит spec anchoring инструкцию

**Given** review prompt template (`plan/prompts/review.md`)
**When** rendered
**Then** contains explicit "against input documents" / spec anchoring instruction directing the reviewer to evaluate against the original PRD/architecture, NOT against previous feedback

**Given** epic review prompt template (`plan/prompts/epic-review.md`)
**When** rendered
**Then** contains the same spec anchoring instruction

**AC-3.2.2:** Review prompt НЕ содержит placeholder для previous issues

**Given** review prompt template
**When** rendered
**Then** does NOT contain any placeholder or section for injecting previous review issues into the reviewer prompt (e.g., no `__PREVIOUS_ISSUES__`, no "Previous Review Feedback" section)

**AC-3.2.3:** DefaultPlanMaxRetries = 1

**Given** `config.DefaultPlanMaxRetries`
**When** checked
**Then** equals 1

**Given** empty `.ralph.yaml`
**When** `config.Load()` runs
**Then** `cfg.PlanMaxRetries == 1`

**AC-3.2.4:** Golden files обновлены

**Given** review prompt changes from AC-3.2.1
**When** golden file tests run with `-update`
**Then** golden files regenerated to match updated prompts
**And** `go test ./plan/... -count=1` passes with updated golden files

## Tasks / Subtasks

- [ ] Task 1: Добавить spec anchoring инструкцию в `plan/prompts/review.md` (AC: 3.2.1, 3.2.2)
  - [ ] 1.1 Добавить явную инструкцию spec anchoring в секцию Review Checklist или перед ней: "Evaluate the plan against the INPUT DOCUMENTS above (PRD, architecture, tech-spec). Do NOT evaluate against previous review feedback or issues from prior cycles — review from scratch against the source specifications"
  - [ ] 1.2 Убедиться, что в промпте НЕТ placeholder для previous issues (сейчас нет — проверить отсутствие)
  - [ ] 1.3 Инструкция должна быть до Review Checklist, чтобы задавать рамку для всех проверок
- [ ] Task 2: Добавить spec anchoring инструкцию в `plan/prompts/epic-review.md` (AC: 3.2.1, 3.2.2)
  - [ ] 2.1 Добавить аналогичную инструкцию spec anchoring перед Review Checklist
  - [ ] 2.2 Убедиться, что в промпте НЕТ placeholder для previous issues (сейчас нет — проверить отсутствие)
- [ ] Task 3: Проверить DefaultPlanMaxRetries = 1 (AC: 3.2.3)
  - [ ] 3.1 Проверить, что `config.DefaultPlanMaxRetries = 1` уже установлен (Story 1.4 уже реализовала это)
  - [ ] 3.2 Проверить, что `TestDefaultPlanMaxRetries_Value` уже существует и проходит
  - [ ] 3.3 Проверить, что `runReviewLoop` fallback `maxRetries = 3` (строка 197 plan.go) — допустим: это защита от MaxRetries<=0, не конфликт с DefaultPlanMaxRetries=1, т.к. cfg.PlanMaxRetries=1 передаётся через phaseOpts
- [ ] Task 4: Обновить golden files (AC: 3.2.4)
  - [ ] 4.1 Запустить `go test ./plan/... -count=1 -update` для обновления golden files
  - [ ] 4.2 Проверить, что `TestPlanPrompt_Review` golden file теперь содержит spec anchoring инструкцию
  - [ ] 4.3 Если golden file `TestPlanPrompt_Review.golden` ещё не существует — тест создаст его при `-update`
  - [ ] 4.4 Проверить, что `TestPrompt_EpicPlan.golden` не затронут (другой промпт)
- [ ] Task 5: Добавить тест-ассерты на spec anchoring (AC: 3.2.1, 3.2.2)
  - [ ] 5.1 В `TestPlanPrompt_Review` добавить ассерт: `strings.Contains(got, "against")` и discriminating co-keyword типа "input documents" или "source specifications"
  - [ ] 5.2 В `TestPlanPrompt_Review` добавить negative ассерт: НЕ содержит `__PREVIOUS_ISSUES__` и `Previous Review`
  - [ ] 5.3 Создать `TestPrompt_EpicReview` (если не существует) с аналогичными ассертами на spec anchoring
  - [ ] 5.4 Negative ассерт в epic review: НЕ содержит placeholder для previous issues
- [ ] Task 6: Финальная проверка
  - [ ] 6.1 `go test ./plan/... -count=1` проходит
  - [ ] 6.2 `go test -race ./plan/... -count=1` проходит
  - [ ] 6.3 Все pre-existing тесты проходят без изменений

## Dev Notes

### Архитектурный контекст

Это стори про prompt engineering + config validation. Основная задача — добавить явную инструкцию spec anchoring в review промпты, чтобы AI-ревьюер проверял план против ИСХОДНЫХ документов (PRD, архитектура), а не против прошлого feedback.

**Почему spec anchoring важен (FR13):** Без spec anchoring ревьюер может "дрейфовать" — каждый цикл review→regen→review фокусируется на замечаниях прошлого цикла, а не на исходных требованиях. С max 1 review cycle (DefaultPlanMaxRetries=1) это менее критично, но инструкция всё равно нужна для качества ревью.

### Текущее состояние промптов

**`plan/prompts/review.md`** (111 строк):
- Строка 1: "You are a sprint plan reviewer"
- Строки 3-16: Input Documents (template loop с typed headers)
- Строка 18: "Read ALL input documents listed above BEFORE starting the review"
- Строки 20-33: Generated Plan (с multifile условием)
- Строки 35-56: Review Checklist (8 пунктов single / 11 пунктов multifile)
- Строки 58-84: ISSUES Format Examples
- Строки 86-110: Response Format (OK / ISSUES)

**`plan/prompts/epic-review.md`** (63 строки):
- Аналогичная структура: Input Documents → Generated Epic Plan → Review Checklist (11 пунктов) → Response Format

**Ни один промпт не содержит:**
- Placeholder для previous issues (`__PREVIOUS_ISSUES__`, `__FEEDBACK__` и т.д.)
- Секцию "Previous Review Feedback"
- Ссылки на прошлые циклы ревью

AC-3.2.2 УЖЕ выполнен — нет placeholder для previous issues. Нужно только проверить и добавить тест-ассерт на отсутствие.

### Куда добавить spec anchoring инструкцию

Рекомендуемое место: ПЕРЕД секцией `## Review Checklist`, после секции Generated Plan. Инструкция должна быть **директивной**, не информационной:

```markdown
## Spec Anchoring

IMPORTANT: Evaluate the plan against the INPUT DOCUMENTS above — the original PRD, architecture, and tech-spec. Do NOT rely on previous review feedback or issues from prior cycles. Every review must be an independent assessment against the source specifications.
```

Альтернативно: можно добавить как пункт 0 в Review Checklist. Но отдельная секция более заметна для LLM.

### DefaultPlanMaxRetries = 1

Уже реализован в Story 1.4:
- `config/config.go:101`: `DefaultPlanMaxRetries = 1`
- `config/config.go:122`: `if cfg.PlanMaxRetries == 0 { cfg.PlanMaxRetries = DefaultPlanMaxRetries }`
- `config/config_test.go:1761`: `TestDefaultPlanMaxRetries_Value` ассертит `== 1`

**Важный нюанс:** `runReviewLoop` (plan.go:196-198) имеет fallback `maxRetries = 3` для случая `MaxRetries <= 0`. Это НЕ конфликт — cfg.PlanMaxRetries=1 передаётся через phaseOpts.MaxRetries, fallback = 3 срабатывает только если кто-то передаст 0 или отрицательное значение напрямую. Fallback НЕ нужно менять на 1 — это защитный default.

### Golden files

Сейчас `plan/testdata/TestPlanPrompt_Review.golden` НЕ существует. Он будет создан при первом запуске `go test ./plan/... -count=1 -update`. Этот файл будет отражать обновлённый промпт со spec anchoring.

Существующие golden files:
- `TestPlanPrompt_Generate.golden` — generation prompt, НЕ затронут
- `TestPrompt_EpicPlan.golden` — epic plan generation, НЕ затронут
- `TestPrompt_EpicTasks.golden` — epic tasks generation, НЕ затронут

### Тестирование

**Существующие тесты:**
- `TestPlanPrompt_Review` (plan_test.go:678) — проверяет typed headers, input content, checklist items, response format + golden file
- `TestPrompt_Review_WithGoStack` / `TestPrompt_Review_NoStack` (stack_test.go:154) — проверяют stack hints

**Новые ассерты (в Task 5):**
- Spec anchoring presence: `strings.Contains(got, "against")` + discriminating keyword (e.g., "input documents" или "source specifications")
- Negative: `!strings.Contains(got, "__PREVIOUS_ISSUES__")` и `!strings.Contains(got, "Previous Review")`
- Аналогичные ассерты для epic review prompt

**Паттерн из `.claude/rules/test-assertions-prompt.md`:**
- Используем discriminating co-keywords: "against" слишком общее, нужен co-keyword "input documents" или "source specifications"
- Negative ассерты используют precise phrases, не generic single words

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ добавлять секцию для previous issues в промпт — это прямое нарушение AC-3.2.2
- НЕ менять `DefaultPlanMaxRetries` — уже 1, не трогать
- НЕ менять `runReviewLoop` fallback (3) — это защитный default, не связан с DefaultPlanMaxRetries
- НЕ менять промпты генерации (plan.md, epic-plan.md, epic-tasks.md) — scope только review промпты
- НЕ добавлять новые зависимости
- НЕ менять сигнатуры exported functions
- НЕ добавлять token/cost поля — это Story 3.1

### Project Structure Notes

- `plan/prompts/review.md` — СУЩЕСТВУЮЩИЙ файл, редактировать: добавить spec anchoring секцию
- `plan/prompts/epic-review.md` — СУЩЕСТВУЮЩИЙ файл, редактировать: добавить spec anchoring секцию
- `plan/plan_test.go` — СУЩЕСТВУЮЩИЙ файл, добавить ассерты на spec anchoring
- `plan/testdata/TestPlanPrompt_Review.golden` — НОВЫЙ файл, создаётся через `-update`
- config/config.go — НЕ трогать (DefaultPlanMaxRetries уже = 1)
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей

### References

- [Source: docs/epics-planner-v3.md#Story 2.2: Spec anchoring + MaxRetries=1] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 3.2] -- AC-3.2.1..AC-3.2.4
- [Source: docs/prd-planner-v3.md#FR13] -- Spec anchoring requirement
- [Source: plan/prompts/review.md] -- review prompt template (111 строк, целевой файл)
- [Source: plan/prompts/epic-review.md] -- epic review prompt template (63 строки, целевой файл)
- [Source: plan/plan.go:runReviewLoop] -- review loop (строки 191-284), MaxRetries fallback
- [Source: plan/prompt.go:GenerateReviewPrompt] -- review prompt generator (строка 178)
- [Source: plan/prompt.go:GenerateEpicReviewPrompt] -- epic review prompt generator (строка 133)
- [Source: plan/plan_test.go:TestPlanPrompt_Review] -- existing review prompt test (строка 678)
- [Source: config/config.go:DefaultPlanMaxRetries] -- уже = 1 (строка 101)

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-opus-4-6

### Debug Log References

### Completion Notes List

- AC-3.2.1: Added "## Spec Anchoring" section to both review.md and epic-review.md before Review Checklist
- AC-3.2.2: Verified no placeholder for previous issues exists; added negative test asserts
- AC-3.2.3: Verified DefaultPlanMaxRetries=1 already in config/config.go with existing test
- AC-3.2.4: Golden file TestPlanPrompt_Review regenerated with spec anchoring content
- Added 5 spec anchoring asserts to TestPlanPrompt_Review (presence + absence)
- Added 5 spec anchoring asserts to TestPrompt_EpicReview (presence + absence)
- 3 pre-existing test failures (severity tag filtering) unchanged

### File List

- plan/prompts/review.md — added Spec Anchoring section before Review Checklist
- plan/prompts/epic-review.md — added Spec Anchoring section before Review Checklist
- plan/plan_test.go — added spec anchoring and negative asserts to TestPlanPrompt_Review and TestPrompt_EpicReview
- plan/testdata/TestPlanPrompt_Review — golden file regenerated with spec anchoring
- docs/sprint-artifacts/v3-2-2-spec-anchoring.md — status → review
- docs/sprint-artifacts/sprint-status.yaml — v3-2-2 → review
