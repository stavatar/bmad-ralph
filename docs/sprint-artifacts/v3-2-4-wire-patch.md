# Story v3-2.4: Wire patch into runPhase

Status: done

## Story

As a developer,
I want patch functions wired into the runPhase cycle,
so that review issues trigger patching with post-patch validation and fallback.

## Acceptance Criteria

**AC-3.4.1:** Epic-plan review с CRITICAL issues -> patch -> post-patch validation

**Given** runTwoPhase Phase 1 (epic-plan) with ReviewFn returning CRITICAL issues
**When** runPhase processes the review result
**Then** PatchFn = GenerateEpicPlanPatchPrompt is invoked with (issues, content, stack)
**And** patch output is passed to ValidateEpicPlan for post-patch validation
**And** if validation passes, patched content is accepted

**AC-3.4.2:** Tasks review с HIGH issues -> patch -> post-patch validation

**Given** single-phase (plan) mode with ReviewFn returning HIGH issues
**When** runPhase processes the review result
**Then** PatchFn is NOT invoked (single-phase MVP: PatchFn = nil, full regen)

**Given** runTwoPhase Phase 2 currently uses generateWaved (RunPool-based parallel), NOT runPhase for per-epic task generation
**When** per-epic tasks need patching
**Then** this is out of scope for this story — per-epic tasks do NOT go through runPhase cycle
**And** Phase 2 cross-review already has its own fixCrossIssues mechanism

**AC-3.4.3:** Post-patch validation failure -> fallback to full regeneration

**Given** epic-plan review with CRITICAL issues and PatchFn wired
**When** PatchFn returns patched content
**And** post-patch ValidateEpicPlan returns fatal validation errors
**Then** fallback to full regeneration with review issues as feedback
**And** PhaseResult.FallbackUsed = true, PhaseResult.PatchSucceeded = false

**AC-3.4.4:** Integration test: mock session returns issues -> patch -> accept

**Given** mock Claude configured with sequence: (1) generate epic plan, (2) review returns CRITICAL issues, (3) patch returns fixed content
**When** runPhase is called with PatchFn = GenerateEpicPlanPatchPrompt
**Then** PhaseResult.PatchApplied = true
**And** PhaseResult.PatchSucceeded = true
**And** final content = patched content (not regenerated)

## Tasks / Subtasks

- [x] Task 1: Wire PatchFn into runTwoPhase Phase 1 (AC: 3.4.1, 3.4.3)
  - [x] 1.1 В `runTwoPhase` (plan.go:630): установить `PatchFn` как closure в phaseOpts для Phase 1 — closure вызывает GenerateEpicPlanPatchPrompt для генерации prompt, затем runGenerate для получения patched content через Claude session
  - [x] 1.2 GenerateEpicPlanPatchPrompt signature совпадает с PatchFn type — используется внутри closure
  - [x] 1.3 Прямое присваивание НЕ подходит: PatchFn должен возвращать patched content (через Claude session), а GenerateEpicPlanPatchPrompt возвращает prompt string. Используется closure-адаптер.
- [x] Task 2: Verify single-phase PatchFn = nil (AC: 3.4.2)
  - [x] 2.1 В `Run()` single-phase (plan.go:374): `PatchFn: nil` — подтверждено
  - [x] 2.2 Тест `TestRunPhase_SinglePhase_NoPatch` подтверждает PatchFn=nil → full regen
- [x] Task 3: Verify runPhase patch→validation→fallback logic already works (AC: 3.4.1, 3.4.3)
  - [x] 3.1 runPhase содержит patch→post-patch validation→fallback logic (plan.go:234-258) — реализовано в Story 2.1
  - [x] 3.2 Post-patch ValidateEpicPlan вызывается: `opts.ValidateFn != nil && cfg.PlanValidationEnabled` (plan.go:242)
  - [x] 3.3 Fallback path: `hasFatalErrors(postValErrs)` → runGenerate с issues как feedback (plan.go:244-253)
- [x] Task 4: Создать unit тест для Phase 1 PatchFn wiring (AC: 3.4.1)
  - [x] 4.1 `TestRunPhase_EpicPlanPatch_Applied` — mock: generate OK, review returns CRITICAL, patch closure (GenerateEpicPlanPatchPrompt→runGenerate) returns fixed content → PatchApplied=true, PatchSucceeded=true
  - [x] 4.2 Использует `testutil.Scenario` с 2 steps: generate→patch(fixed)
  - [x] 4.3 Verified: final content = patched content ("payments")
- [x] Task 5: Создать unit тест для fallback path (AC: 3.4.3)
  - [x] 5.1 `TestRunPhase_EpicPlanPatch_FallbackOnValidationFailure` — mock: generate OK, patch returns broken content, post-patch validation fatal → fallback regen
  - [x] 5.2 Verified: PatchApplied=true, PatchSucceeded=false, FallbackUsed=true
  - [x] 5.3 Verified: final content = fallback content ("payments"), not patched ("not-yaml-at-all")
- [x] Task 6: Создать integration тест (AC: 3.4.4)
  - [x] 6.1 `TestRunPhase_Integration_PatchAccepted` — full runPhase call with ValidateFn=ValidateEpicPlan (real), ReviewFn=mock(CRITICAL), PatchFn=closure(GenerateEpicPlanPatchPrompt→runGenerate) with mock session
  - [x] 6.2 Verified: PatchApplied=true, PatchSucceeded=true
  - [x] 6.3 Verified: content from patch session ("payments")
- [x] Task 7: Verify single-phase nil PatchFn test (AC: 3.4.2)
  - [x] 7.1 `TestRunPhase_SinglePhase_NoPatch` — runPhase with PatchFn=nil, review returns HIGH issues → full regen
  - [x] 7.2 Verified: PatchApplied=false, PatchSucceeded=false, FallbackUsed=false
- [x] Task 8: Финальная проверка
  - [x] 8.1 `go test ./plan/... -count=1` проходит (4 новых теста pass, 3 pre-existing failures unchanged)
  - [x] 8.2 `-race` не доступен (CGO_ENABLED=0 на Windows)
  - [x] 8.3 Все pre-existing тесты проходят (cmd, config, session: OK)

## Dev Notes

### Архитектурный контекст

Эта стори — wiring: соединяет patch prompt functions (Story 2.3) с runPhase cycle (Story 2.1). Сама логика patch→validate→fallback уже реализована в runPhase (Story 2.1, plan.go:234-258). Задача этой стори — установить PatchFn в phaseOpts вызовов runPhase.

### Что уже реализовано

1. **runPhase patch logic** (Story 2.1, plan.go:234-258):
   - Если `PatchFn != nil` и review нашёл actionable issues → вызывается `PatchFn(issues, content, stack)`
   - Post-patch validation: если `ValidateFn != nil && cfg.PlanValidationEnabled` → проверяет patched content
   - Fallback: если post-patch validation fails (hasFatalErrors) → runGenerate с issues как feedback
   - PhaseResult поля: PatchApplied, PatchSucceeded, FallbackUsed — уже заполняются

2. **Patch prompt functions** (Story 2.3, plan/patch.go):
   - `GenerateEpicPlanPatchPrompt(issues, originalPlan, stack string) (string, error)` — сигнатура совпадает с PatchFn
   - `GenerateTasksPatchPrompt(issues, originalTasks, epicID, stack string) (string, error)` — 4 параметра, НЕ совпадает с PatchFn

3. **Текущий wiring** (plan.go):
   - Phase 1 (runTwoPhase:621): `PatchFn: nil` — нужно заменить на GenerateEpicPlanPatchPrompt
   - Single-phase (Run:363): `PatchFn: nil` — оставить nil (MVP)

### PatchFn Signature Match

`PatchFn func(string, string, string) (string, error)` в phaseOpts — это `func(issues, content, stack)`.

`GenerateEpicPlanPatchPrompt(issues, originalPlan, stack string) (string, error)` — сигнатура идентична. Можно присвоить напрямую:
```go
PatchFn: GenerateEpicPlanPatchPrompt,
```

### Почему per-epic tasks НЕ получают PatchFn

Per-epic tasks в Phase 2 генерируются через `generateWaved()` → `generateEpicTasks()` → `RunPool()`. Это параллельный pipeline, НЕ использующий runPhase. У per-epic tasks есть:
- Inline validation (plan.go:927+)
- Cross-review через `fixCrossIssues()` — уже реализованный fix-механизм

`GenerateTasksPatchPrompt` принимает 4 параметра (включая epicID), что не совпадает с PatchFn(3 параметра). Интеграция per-epic patch в RunPool — отдельная задача, не в scope этой стори.

### Scope ограничения

Стори фокусируется ТОЛЬКО на:
1. Wire `PatchFn: GenerateEpicPlanPatchPrompt` в Phase 1 runTwoPhase
2. Verify single-phase PatchFn = nil
3. Tests для patch→validate→fallback flow

НЕ в scope:
- Per-epic tasks patch (Phase 2 uses RunPool, not runPhase)
- Изменения в runPhase logic (уже реализовано в Story 2.1)
- Изменения в patch prompt functions (реализовано в Story 2.3)

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ менять runPhase logic — она уже работает (Story 2.1)
- НЕ менять GenerateEpicPlanPatchPrompt/GenerateTasksPatchPrompt — они уже реализованы (Story 2.3)
- НЕ добавлять PatchFn в single-phase (MVP: nil)
- НЕ пытаться wire PatchFn в generateWaved/RunPool — другой pipeline
- НЕ менять PatchFn signature в phaseOpts
- НЕ добавлять новые зависимости
- НЕ использовать `os.Exit` в plan/

### Project Structure Notes

- `plan/plan.go` — СУЩЕСТВУЮЩИЙ файл, редактировать: PatchFn wiring в runTwoPhase Phase 1 (строка 630)
- `plan/plan_test.go` — СУЩЕСТВУЮЩИЙ файл, добавить тесты
- `plan/patch.go` — СУЩЕСТВУЮЩИЙ файл, НЕ МЕНЯТЬ (Story 2.3)
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей

### References

- [Source: docs/epics-planner-v3.md#Story 2.4: Wire patch into runPhase] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 3.4] -- AC-3.4.1..AC-3.4.4
- [Source: plan/plan.go:runPhase] -- unified cycle with patch logic (строка 112)
- [Source: plan/plan.go:runReviewLoop] -- patch→validate→fallback (строки 234-258)
- [Source: plan/plan.go:runTwoPhase] -- Phase 1 phaseOpts wiring (строка 621), PatchFn: nil → wire
- [Source: plan/plan.go:Run] -- single-phase PatchFn: nil (строка 374), keep nil
- [Source: plan/patch.go:GenerateEpicPlanPatchPrompt] -- 3-param func matching PatchFn (строка 13)
- [Source: plan/patch.go:GenerateTasksPatchPrompt] -- 4-param func, NOT matching PatchFn (строка 42)
- [Source: docs/prd-planner-v3.md#FR16] -- Patch prompt requirement
- [Source: docs/prd-planner-v3.md#FR17] -- Post-patch validation requirement

## Dev Agent Record

### Context Reference

Story v3-2-4 — wiring PatchFn into runTwoPhase Phase 1

### Agent Model Used

Claude Opus 4.6

### Debug Log References

### Completion Notes List

- Wired PatchFn as closure in runTwoPhase Phase 1: closure calls GenerateEpicPlanPatchPrompt to generate patch prompt, then runGenerate to run it through Claude session. Direct assignment (PatchFn: GenerateEpicPlanPatchPrompt) would incorrectly treat the prompt string as patched content.
- Single-phase PatchFn remains nil (MVP — full regen on review issues).
- Verified runPhase patch→validate→fallback logic already works correctly from Story 2.1.
- Added 4 new tests: TestRunPhase_EpicPlanPatch_Applied, TestRunPhase_EpicPlanPatch_FallbackOnValidationFailure, TestRunPhase_Integration_PatchAccepted, TestRunPhase_SinglePhase_NoPatch.
- Integration test uses real ValidateEpicPlan with epic plan content including ## {id}: markdown sections (required by check 6: markdown_section validation).
- 3 pre-existing test failures unchanged (TestRun_ReviewIssuesTriggersRetry, TestRun_RetrySuccess, TestRun_RetryExhausted_AutoProceeds — severity filtering from prior story).

### File List

- plan/plan.go (modified: PatchFn closure wiring in runTwoPhase Phase 1, line 630)
- plan/plan_test.go (modified: added 4 tests — TestRunPhase_EpicPlanPatch_Applied, TestRunPhase_EpicPlanPatch_FallbackOnValidationFailure, TestRunPhase_Integration_PatchAccepted, TestRunPhase_SinglePhase_NoPatch)
