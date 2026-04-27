# Эпик 31 — Diagnostic Memory & Re-invocation Design

**Status:** Final v2.0 (ready for /create-epics-and-stories)
**Author:** Степан + Claude (team-lead)
**Date:** 2026-04-27
**Prior versions:** v1.0 + critical review (3 CRITICAL + 5 HIGH closed via JSONL forensics + scope decisions)

---

## Контекст триггера

Запуск ралфа на `codeLearnPlatform` 2026-04-27 (Эпики 28+29+30 fixes). Волны 1-2 прошли штатно, 6 задач закрыто. На задаче `app.ts rewrite` (волна 2, эпик `backend-core`) ралф застрял из-за архитектурного конфликта (`FST_ERR_CTP_ALREADY_PRESENT` — pre-existing `import.routes.ts:20` уже регистрирует тот же multipart parser).

Поведение ралфа:
1. Исчерпание попыток → диагностика → вердикт `rewrite`
2. `handleRewrite` сгенерировал новый текст задачи
3. Счётчик сброшен → новый цикл → снова исчерпание
4. На втором исчерпании **диагностика не запустилась** → `runner: execute attempts exhausted (10/10)` → run завершился `status=error`
5. Каскадный пропуск всех зависимых эпиков

## Forensic анализ JSONL диагностической сессии (`88106e0e-440c-4ba9-bffe-4c7c6476f9bf.jsonl` @ 03:09)

**Полный verdict от Haiku:**

```
ACTION: rewrite
REASON: AC is incomplete — task requires removal of duplicate
        `addContentTypeParser('multipart/form-data')` from import.routes.ts:52,
        but this is not listed as a deliverable or even mentioned in the spec,
        making the task structurally unsatisfiable as written per LEARNINGS.md:354.
```

**Что Haiku уже знала:**
- ✅ Дубликат регистрации в `import.routes.ts:52` (через накопленный LEARNINGS.md)
- ✅ Спецификация не упоминает удаление дубликата
- ✅ Задача «structurally unsatisfiable as written»

**Почему всё-таки выбрала `rewrite` вместо `epic_regen`:**

В `prompts/diagnostic.md` правила в Decision Rubric идут в порядке приоритета (first-match-wins):
1. AC is incomplete → `rewrite`
2. Task covers 2+ artifacts → `decompose`
3. Conflict with other tasks → `epic_regen`

Haiku сработала по правилу 1 («AC is incomplete» — формально верно), не дойдя до правила 3 (которое было бы корректным architecturally).

**Главный инсайт:** проблема **не в недостатке контекста** у диагностики (Haiku видела всё нужное через LEARNINGS), а в **порядке правил в промпте**. Это prompt engineering, не архитектура.

---

## Найденные архитектурные недостатки

### Недостаток №1 — одноразовая диагностика (`runner.go:2198`)

```go
if hasDirtyFiles && !taskEsc.DiagnosticDone {
    exhaustAction, escErr := r.handleExhausted(ctx, &taskEsc)
    ...
    taskEsc.DiagnosticDone = true  // ← устанавливается один раз навсегда
}
```

`DiagnosticDone` устанавливается в `true` после первой диагностики и **никогда не сбрасывается**. На втором исчерпании условие ложно → диагностика не вызывается → run падает с ошибкой.

### Недостаток №2 — диагностика без памяти (`escalation.go:323-330`)

```go
type DiagnosticParams struct {
    TaskText, VerifyOutput, Learnings, FileTree, DirtyFiles, RecentFindings string
}
```

Нет полей про предыдущие вердикты этой задачи. Промпт `diagnostic.md` соответственно не содержит секции «Previous Recovery Attempts».

### Недостаток №3 — приоритет правил в Decision Rubric неправильный

Правило `rewrite` приоритетнее правила `epic_regen`. На реальном архитектурном конфликте Haiku формально-корректно выбирает `rewrite`, который не помогает.

### Недостаток №4 — STUCK path игнорирует диагностику (`escalation.go:475`)

`handleStuck` через M-2 fast-path после первого `rewrite` уходит сразу в `handleEpicRegen` без диагностики. Если задача ушла через STUCK — наша memory не помогает.

---

## Дизайн фикса (Final v2.0)

### Принцип

**Маршрутизатор-диагностика должна:**
1. Срабатывать на **каждом** исчерпании попыток (не только первом)
2. Видеть **историю** предыдущих вердиктов (через единое поле `LastDiagnosticVerdict`)
3. Иметь **корректный приоритет правил** в промпте — конфликт с существующим кодом важнее формальной неполноты AC
4. **Симметрично работать в STUCK ветке** — не только EXHAUSTED

### Story 31-1 — Reset diagnostic flag + recovery counter convergence

**Файл:** `runner/runner.go` (Execute loop), `runner/escalation.go` (TaskEscalation struct)

**Изменения в `TaskEscalation`:**

```go
type TaskEscalation struct {
    // ... existing fields ...

    // Story 31-1: единый счётчик и последний verdict для memory.
    RecoveryAttempts        int    `json:"recovery_attempts"`        // total recovery actions (rewrite/epic_regen/decompose) per task
    LastDiagnosticVerdict   string `json:"last_diagnostic_verdict"`  // "rewrite" | "epic_regen" | "decompose" | "smoke_test" | "" (no prior)
    LastDiagnosticReason    string `json:"last_diagnostic_reason"`   // exact one-line reason from prior diagnostic call
}
```

**Изменения в `runner.go:Execute` loop при exhausted ветке:**

```go
case escalationRewrite:
    executeAttempts = 0
    consecutiveNoCommit = 0
    prevFindingsHash = ""
    hallucCount = 0
    taskEsc.DiagnosticDone = false        // 31-1: следующее исчерпание снова вызовет диагностику
    taskEsc.RecoveryAttempts++             // 31-1: считаем попытки восстановления
    taskEsc.LastDiagnosticVerdict = "rewrite"
    taskEsc.LastDiagnosticReason  = result.Reason
    r.persistEscalation(TaskHash(taskText), &taskEsc)
    continue

case escalationEpicRegen:
    executeAttempts = 0
    // ... аналогично с LastDiagnosticVerdict = "epic_regen"

case escalationDecompose:
    // decompose заменяет parent на подзадачи (новый task hash → новый taskEsc, fresh state)
    // на parent'е увеличиваем счётчик для backward-trace, потом parent уходит из scope
    taskEsc.RecoveryAttempts++
    taskEsc.LastDiagnosticVerdict = "decompose"
    r.persistEscalation(TaskHash(taskText), &taskEsc)
    continue
```

**`escalationRetry` и `escalationContinue` НЕ сбрасывают флаг** — контекст не изменился, повторная диагностика бессмысленна.

**Convergence guarantee через `MaxRecoveryAttempts` config (default 3):**

```go
// config.go
const DefaultMaxRecoveryAttempts = 3
type Config struct {
    ...
    MaxRecoveryAttempts int `yaml:"max_recovery_attempts"` // default 3, see DefaultMaxRecoveryAttempts
}
```

В `handleExhausted` (`escalation.go:552`):

```go
func (r *Runner) handleExhausted(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    log := r.logger()

    // 31-1: convergence guard — если задача уже прошла max recovery attempts,
    // принудительно эмитим halt, не вызывая diagnostic.
    if taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
        log.Warn("[escalation] max recovery attempts reached, halting for human review",
            "attempts", fmt.Sprintf("%d", taskEsc.RecoveryAttempts),
            "last_verdict", taskEsc.LastDiagnosticVerdict)
        return escalationHalt, nil  // существующий escalationHalt — переиспользуем (CRITICAL #1 ревью)
    }

    // ... existing code: gather context, call RunDiagnostic, switch on verdict ...
}
```

**Acceptance criteria (Story 31-1):**

- AC-1: новые поля `RecoveryAttempts int`, `LastDiagnosticVerdict string`, `LastDiagnosticReason string` в `TaskEscalation` (с json tags)
- AC-2: новый config `MaxRecoveryAttempts int` (default `DefaultMaxRecoveryAttempts = 3`) + `Validate()` (`>=1, <=10`)
- AC-3: `defaults.yaml` содержит `max_recovery_attempts: 3`
- AC-4: `LoadEscalationState` корректно восстанавливает новые поля; для старого state.json — zero-value defaults (BackCompat)
- AC-5: Execute loop: после `escalationRewrite` — `DiagnosticDone=false`, `RecoveryAttempts++`, `LastDiagnosticVerdict="rewrite"`, persistEscalation
- AC-6: Execute loop: симметрично после `escalationEpicRegen` — `LastDiagnosticVerdict="epic_regen"`
- AC-7: Execute loop: симметрично после `escalationDecompose` — `LastDiagnosticVerdict="decompose"`
- AC-8: Execute loop: НЕ сбрасывает флаг после `escalationRetry`/`escalationContinue`
- AC-9: `handleExhausted` guard — при `RecoveryAttempts >= cfg.MaxRecoveryAttempts` → `return escalationHalt, nil` (переиспользует существующий `escalationHalt`, не создаёт новый)
- AC-10: тест `TestExecute_DiagnosticDoneReset_AfterRewrite` — после `escalationRewrite`, `taskEsc.DiagnosticDone == false`, `taskEsc.RecoveryAttempts == 1`, `LastDiagnosticVerdict == "rewrite"`
- AC-11: тест `TestExecute_DiagnosticDoneReset_AfterEpicRegen` — аналогично с `"epic_regen"`
- AC-12: тест `TestExecute_DiagnosticDoneReset_AfterDecompose` — аналогично с `"decompose"`
- AC-13: тест `TestExecute_DiagnosticDoneNotReset_AfterRetry` — после `escalationRetry`, `DiagnosticDone == true`, `RecoveryAttempts == 0`
- AC-14: тест `TestHandleExhausted_MaxRecoveryAttemptsReached_ReturnsHalt` — при `RecoveryAttempts >= 3`, диагностика не вызывается, return `escalationHalt`
- AC-15: тест `TestConfig_Defaults_MaxRecoveryAttempts` — default 3
- AC-16: тест `TestConfig_Validate_MaxRecoveryAttemptsLimits` — табличный (-1 invalid, 0 invalid, 1 valid, 3 valid, 10 valid, 11 invalid)
- AC-17: тест `TestLoadEscalationState_OldFormat_ZeroValueDefaults` — старый state.json без новых полей → `RecoveryAttempts == 0`, `LastDiagnosticVerdict == ""`
- AC-18: build/vet/test green

---

### Story 31-2 — Diagnostic prompt with previous-verdict memory

**Файл:** `runner/escalation.go` (DiagnosticParams, RunDiagnostic), `runner/prompts/diagnostic.md`

**Изменения в `DiagnosticParams`:**

```go
type DiagnosticParams struct {
    // ... existing fields ...

    // 31-2: history for second-iteration diagnostic
    LastDiagnosticVerdict string  // "rewrite" | "epic_regen" | "decompose" | "" (no prior)
    LastDiagnosticReason  string  // one-line reason from prior call
    RecoveryAttempts      int     // count from TaskEscalation
}
```

**`handleExhausted` populate'ит history:**

```go
params := DiagnosticParams{
    TaskText:              taskEsc.CurrentTaskText,
    VerifyOutput:          verifyOutput,
    Learnings:             learnings,
    FileTree:              fileTree,
    DirtyFiles:            dirtyFiles,
    RecentFindings:        recentFindings,
    LastDiagnosticVerdict: taskEsc.LastDiagnosticVerdict,
    LastDiagnosticReason:  taskEsc.LastDiagnosticReason,
    RecoveryAttempts:      taskEsc.RecoveryAttempts,
}
```

**Изменения в `prompts/diagnostic.md`:**

Добавить условную секцию (рендерится при `HasPreviousVerdict`):

```markdown
{{- if .HasPreviousVerdict }}

## Previous Recovery Attempt

Runner already tried recovery on this task once and it did NOT resolve the
issue (the task is stuck again with same/related symptoms):

- **Last verdict:** __LAST_VERDICT__
- **Last reason:** __LAST_REASON__
- **Recovery attempts so far:** __RECOVERY_ATTEMPTS__

**Mandatory progression rules (HIGHEST PRIORITY):**

- If last verdict was `rewrite` → choose `epic_regen` (the rewrite did not
  fix the underlying conflict; the issue is at the epic plan level, not the
  task description level).
- If last verdict was `epic_regen` → choose `decompose` (epic regeneration
  did not produce a workable plan; force breakdown into smaller pieces).
- If last verdict was `decompose` → choose `smoke_test` (cross-model verification
  may reveal whether findings are real before further escalation).

Do NOT repeat the previous verdict — runner has already enforced retry on it.
{{- end }}
```

**Усиление Decision Rubric (rule priority reorder + new rule):**

```markdown
## Decision Rubric

Apply these rules in order — the first matching rule wins:

0. (HIGHEST PRIORITY when "Previous Recovery Attempt" section exists) Follow
   the mandatory progression rules above. Do NOT repeat the previous verdict.

1. AC requires implementing functionality that ALREADY EXISTS in another file
   in the repo (verify_output shows `already present`, `already registered`,
   `duplicate`, `redefinition`; OR LEARNINGS / file tree show pre-existing
   implementation of the same identifier the task names) → `epic_regen`
   (the conflict is at epic plan level, not task description level).

2. The task covers 2+ independent artifacts, or findings accumulate each
   cycle (scope too large) → `decompose`.

3. Findings point to a conflict with other tasks in the epic (expected file
   already modified by a different task, ordering issue, shared-state collision)
   → `epic_regen`.

4. AC is incomplete, ambiguous, or the executor cannot understand the goal
   AND no architectural conflict found → `rewrite`.

5. Findings repeat textually (hallucination) or the reviewer contradicts
   itself → `smoke_test`.

6. Otherwise, if the task is making progress → `continue`; if stalled on a
   missing prerequisite (module/API/table that does not exist yet) →
   `prerequisite`.
```

**Ключевые изменения относительно текущего промпта:**
- Новое rule 0 — обязательная прогрессия для повторных диагностик
- Новое rule 1 — конфликт с существующим кодом приоритетнее формальной неполноты AC (закрывает root cause incident'а 03:09)
- Старое rule 1 (AC incomplete) ушло на 4 место + сужено `AND no architectural conflict found`

**Acceptance criteria (Story 31-2):**

- AC-1: `DiagnosticParams` расширен 3 новыми полями (LastDiagnosticVerdict, LastDiagnosticReason, RecoveryAttempts)
- AC-2: `TemplateData` имеет `HasPreviousVerdict bool`
- AC-3: новые placeholder'ы `__LAST_VERDICT__`, `__LAST_REASON__`, `__RECOVERY_ATTEMPTS__`
- AC-4: секция `## Previous Recovery Attempt` рендерится только при `HasPreviousVerdict=true`
- AC-5: Decision Rubric содержит новое **rule 0** (mandatory progression)
- AC-6: Decision Rubric содержит новое **rule 1** (existing implementation conflict → epic_regen)
- AC-7: Старое «AC incomplete → rewrite» правило ушло на 4 позицию + добавлено условие «AND no architectural conflict found»
- AC-8: `handleExhausted` populate'ит params полями из `taskEsc`
- AC-9: тест `TestRunDiagnostic_FirstCall_NoHistory_NoSection` — без previous verdict секция отсутствует в промпте
- AC-10: тест `TestRunDiagnostic_SecondCall_AfterRewrite_PromptHasHistory` — секция присутствует с `LAST_VERDICT=rewrite`
- AC-11: тест `TestPrompt_Diagnostic_HasMandatoryProgressionSection` — substring «Mandatory progression rules» присутствует
- AC-12: тест `TestPrompt_Diagnostic_RuleOneIsConflict` — Decision Rubric rule 1 содержит «ALREADY EXISTS» / «already present»
- AC-13: тест `TestPrompt_Diagnostic_RuleFourIsAcIncomplete` — старое «AC incomplete → rewrite» теперь rule 4 + содержит «no architectural conflict»
- AC-14: backward compat — `DiagnosticParams` со старыми полями работает (`HasPreviousVerdict=false` skip section)
- AC-15: build/vet/test green

---

### Story 31-3 — STUCK path symmetric coverage

**Файл:** `runner/runner.go` (Execute STUCK ветка), `runner/escalation.go` (handleStuck)

**Цель:** STUCK path должен иметь те же гарантии что EXHAUSTED — диагностика на каждом срабатывании, memory + recovery counter convergence.

**Текущее поведение `handleStuck` (escalation.go:475):**

```go
func (r *Runner) handleStuck(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    if taskEsc.WasRewritten {
        return r.handleEpicRegen(ctx, taskEsc)  // M-2 fast path — без диагностики!
    }
    if taskEsc.ErrorInjectionRetries >= 2 {
        return r.handleRewrite(ctx, taskEsc)  // тоже без диагностики
    }
    // Step 1: error injection (без диагностики, contextual feedback only)
}
```

**Проблема:** в STUCK ветке диагностика **никогда не вызывается** — есть только error injection (Step 1) → rewrite (Step 2 при ErrorInjectionRetries >=2) → epic_regen (M-2 fast path при WasRewritten).

**Изменение:**

Заменить хардкод-routing в `handleStuck` на вызов диагностики:

```go
func (r *Runner) handleStuck(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    log := r.logger()

    // 31-3: convergence guard
    if taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
        log.Warn("[escalation] max recovery attempts reached in STUCK, halting for human review", ...)
        return escalationHalt, nil
    }

    // 31-3: Step 1 (error injection) теперь только при первом срабатывании
    // (когда ErrorInjectionRetries < 1), чтобы дать модели один шанс с подсказкой.
    // Дальше — диагностика как в handleExhausted.
    if taskEsc.ErrorInjectionRetries < 1 {
        // existing Step 1 logic: inject verify_command errors, increment ErrorInjectionRetries
        ...
        return escalationRetry, nil
    }

    // 31-3: после первой error-injection попытки — вызываем диагностику симметрично с handleExhausted.
    return r.handleStuckDiagnostic(ctx, taskEsc)
}

// 31-3: новая функция, симметричная handleExhausted, но без double-diagnostic.
func (r *Runner) handleStuckDiagnostic(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    // gather context, call RunDiagnostic, switch on verdict — точная копия handleExhausted body
    // (либо извлечь общий helper)
}
```

**Реальная имплементация — extract helper.** Текущий `handleExhausted` (escalation.go:552-611) делает:
1. gather context (verify, learnings, file tree, dirty files)
2. call RunDiagnostic
3. switch on verdict

Это можно вынести в helper `r.runDiagnosticAndRoute(ctx, taskEsc) (escalationAction, error)`, который вызывается из обоих `handleExhausted` и `handleStuck`. DRY-фикс.

**Удаляем M-2 fast path.** Поле `WasRewritten` остаётся как информационное (для логов/тестов), но routing на нём больше не строится.

**Acceptance criteria (Story 31-3):**

- AC-1: новый helper `r.runDiagnosticAndRoute(ctx, taskEsc)` (приватный) — extract из `handleExhausted`, симметрично используется в `handleStuck`
- AC-2: `handleStuck` после Step 1 (error-injection попытки 0..0) вызывает `runDiagnosticAndRoute` (вместо хардкод-routing'а)
- AC-3: M-2 fast path (`if taskEsc.WasRewritten { return handleEpicRegen }`) удалён — routing теперь через диагностику
- AC-4: `WasRewritten` поле остаётся (для логирования/тестов) но не используется в routing'е
- AC-5: `handleStuck` имеет тот же convergence guard `RecoveryAttempts >= MaxRecoveryAttempts → escalationHalt`
- AC-6: тест `TestHandleStuck_AfterErrorInjection_CallsDiagnostic` — после ErrorInjectionRetries=1 диагностика вызывается
- AC-7: тест `TestHandleStuck_NoMoreFastPathBypass` — задача с `WasRewritten=true` идёт через диагностику, НЕ через `handleEpicRegen` напрямую
- AC-8: тест `TestHandleStuck_MaxRecoveryReached_ReturnsHalt` — convergence guard работает в STUCK ветке
- AC-9: тест `TestRunDiagnosticAndRoute_SharedLogic` — helper возвращает корректные actions для всех 6 verdict'ов (continue/rewrite/prerequisite/decompose/epic_regen/smoke_test)
- AC-10: regression — все существующие `TestHandleExhausted_*` тесты PASS (helper extracts существующую логику)
- AC-11: regression — все существующие `TestHandleStuck_*` тесты PASS (плюс адаптация под новое поведение Step 1)
- AC-12: build/vet/test green

---

## Connection между Stories

```
Story 31-1 (reset DiagnosticDone + counter) ─────┐
                                                  ├─► All work together: на 2-м/3-м исчерпании
Story 31-2 (memory + prompt rewrite)        ─────┤   диагностика срабатывает (31-1) с памятью (31-2),
                                                  │   и в STUCK ветке тоже (31-3). Convergence гарантирован
Story 31-3 (STUCK path symmetric)           ─────┘   через max 3 recovery → escalationHalt.
```

**Dependency:**
- Story 31-1 — independent foundation
- Story 31-2 — uses `LastDiagnosticVerdict`/`LastDiagnosticReason`/`RecoveryAttempts` fields из 31-1 → blocked by 31-1
- Story 31-3 — uses single-counter logic из 31-1 → blocked by 31-1; **независим** от 31-2 (extract helper не зависит от prompt changes)

**Параллельность:**
- 31-1 first
- После 31-1 merge: 31-2 и 31-3 могут идти параллельно

---

## Convergence guarantee proof

После всех 3 фиксов maximum recovery path для одной задачи:

1. **Первое исчерпание** (10 attempts, EXHAUSTED) → диагностика → V1 (any from 6 verdicts)
2. Если V1 ∈ {`rewrite`, `epic_regen`, `decompose`} → recovery action → `RecoveryAttempts=1`, reset `DiagnosticDone`
3. **Второе исчерпание** → диагностика **с памятью** видит previous=V1 → mandatory progression rule выбирает V2 ≠ V1
4. Если V2 ∈ {`rewrite`, `epic_regen`, `decompose`} → recovery action → `RecoveryAttempts=2`
5. **Третье исчерпание** → диагностика видит previous=V2, `RecoveryAttempts=2` → progression rule
6. **Четвёртое исчерпание** → guard `RecoveryAttempts >= 3` → forced `escalationHalt` (без вызова диагностики)
7. `escalationHalt` через `handleHalt` (existing code) → emergency gate / human review signal

**Wall time bound:** 4 × (10 attempts × ~30s) ≈ 20 минут per attempt cycle = ~80 минут в худшем случае на одну задачу. Acceptable production budget.

**No infinite loops:** convergence guard в `handleExhausted` И `handleStuck` (31-3) гарантирует что `RecoveryAttempts` всегда увеличивается до `MaxRecoveryAttempts` и затем halt, без зависимости от Haiku verdict'а.

**Edge case — `decompose` создаёт subtasks:** parent task получает `RecoveryAttempts++`, но дальше выходит из scope (subtasks имеют свой taskEsc с zero counters). Если subtask тоже застрянет — она пройдёт свой recovery cycle до 3 attempts независимо. Это корректно.

---

## Closed Open Questions из Critical Review

1. **STUCK path** → ✅ Story 31-3 (in scope)
2. **Single counter vs three** → ✅ единый `RecoveryAttempts` + `LastDiagnosticVerdict` (Story 31-1)
3. **Точный verdict первой диагностики (JSONL forensic)** → ✅ confirmed `rewrite` from `88106e0e-440c-4ba9-bffe-4c7c6476f9bf.jsonl` @ 03:09
4. **`escalationHalt` naming** → ✅ переиспользуем existing `escalationHalt`, не создаём новый
5. **Soft progression / VerifyOutput hash** → ❌ deferred — `MaxRecoveryAttempts=3` уже даёт три шанса; soft progression можно добавить отдельной story при реальном triggering
6. **Migration EscalationHistory → LastDiagnosticVerdict** → ❌ deferred — backward compat zero-value достаточен для MVP
7. **Wall time budget** → ✅ acceptable (~80 минут worst case, configurable через `MaxRecoveryAttempts`)

## Closed Critical Findings

- **CRITICAL #1 (escalationHalt naming)** → ✅ переиспользуем existing
- **CRITICAL #2 (convergence proof)** → ✅ closed через single-counter + guard, см. proof выше
- **CRITICAL #3 (STUCK path)** → ✅ Story 31-3

## Closed High Findings

- **HIGH #1 (false-negative grep)** → ✅ N/A, Story 31-3 переделана на prompt-only fix (rule reordering); grep helper не нужен
- **HIGH #2 (4KB false-positive)** → ✅ N/A
- **HIGH #3 (mandatory progression too rigid)** → ✅ acceptable trade-off — `MaxRecoveryAttempts=3` даёт baseline; soft progression backlog
- **HIGH #4 (mock for grep)** → ✅ N/A
- **HIGH #5 (orphaned TaskEscalation entries)** → ❌ deferred — known limitation, MVP acceptable

---

## Summary

3 stories, ~150-200 строк production-кода + ~250-350 строк тестов:

| Story | Scope | Dependencies | Estimate |
|---|---|---|---|
| **31-1** | reset flag + counters + convergence guard | — | ~1.5ч |
| **31-2** | diagnostic memory + prompt rule reordering | 31-1 | ~1.5ч |
| **31-3** | STUCK path symmetric coverage | 31-1 | ~2ч |

**Total:** ~5 часов работы команды.

**После Эпика 31** ralph сам разберётся с задачей `app.ts`:
1. Перезапуск ralph (`ralph run --no-interactive`)
2. Volna 2 эпик `backend-core` regenerated (после первого `epic_regen` verdict — Haiku увидит существующий `import.routes.ts:20` через rule 1 «existing implementation conflict»)
3. Новый план без дублирующей задачи
4. Если всё-таки conflict повторится — повторная диагностика (через 31-1+31-2) выберет `decompose`
5. Если всё-таки не помогло — `escalationHalt` через 80 минут wall time с явным human-review signal

**Ничего не правим вручную** в codeLearnPlatform — ralph справляется сам через расширенную recovery logic.

Ready for `/create-epics-and-stories` workflow.
