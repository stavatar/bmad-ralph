# Epic 31 — Diagnostic Memory & Re-invocation

**Status:** drafted
**Author:** Степан
**Date:** 2026-04-27
**Priority:** HIGH
**Triggered by:** Производственный сбой ralph на codeLearnPlatform `app.ts` task (2026-04-27 03:38:06).

---

## User Value

После закрытия эпика ралф **сам разберётся с архитектурными конфликтами** в задачах, не падая с ошибкой `execute attempts exhausted`:
- Диагностический советник (Haiku) **видит память** о предыдущих попытках восстановления и не повторяет неудачный вердикт.
- На повторных исчерпаниях диагностика **снова срабатывает** (а не бесшумно падает).
- В правилах промпта **архитектурный конфликт с существующим кодом** приоритетнее формальной неполноты AC — ралф правильно выбирает `epic_regen` вместо `rewrite` для duplicate-registration сценариев.
- STUCK-ветка имеет ту же гарантию что EXHAUSTED — диагностика и сходимость через `MaxRecoveryAttempts`.
- Сходимость гарантирована: max 3 recovery iterations + halt с явным human-review сигналом.

После Эпика 31 застрявшая задача `app.ts` на codeLearnPlatform разрешится автоматически после перезапуска (без ручных правок целевого проекта — per `feedback_no_manual_fixes`).

---

## PRD Coverage

| FR | Story | Severity | Что закрывает |
|---|---|---|---|
| FR1 | 31-1 | HIGH | Reset diagnostic flag + recovery counter convergence (foundation) |
| FR2 | 31-2 | HIGH | Diagnostic prompt with memory + rule reordering (priority fix) |
| FR3 | 31-3 | HIGH | STUCK path symmetric coverage (architectural completeness) |

**Tech-spec source:** `docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md` (Final v2.0).

---

## Architecture Context

**Затрагиваемые модули:**
- `runner/runner.go:Execute` — Execute loop EXHAUSTED ветка (~lines 2190-2300), STUCK ветка (~lines 1800)
- `runner/escalation.go` — `TaskEscalation` struct, `handleExhausted`, `handleStuck`, `DiagnosticParams`, `RunDiagnostic`
- `runner/prompts/diagnostic.md` — промпт диагностики (Decision Rubric reorder + новая memory секция)
- `config/config.go` — новый `MaxRecoveryAttempts int` field + Default constant + Validate
- `config/defaults.yaml` — новый key

**Существующие инварианты (НЕ ломать):**
- AC-D5.1: «unlimited regens per epic per run» (epic-level) — наш scope task-level, не конфликтует
- Existing `escalationHalt` константа (`escalation.go:112`) с семантикой «halt run, call human, no skip» — **переиспользуем**, не создаём дубликат
- Story D.3 «Enum switch completeness across ALL callsites» — switch на `result.Action` в `handleExhausted`/`handleSpinning`/`handleFilterToZero` синхронны
- `WasRewritten` поле остаётся (для логов/тестов), но routing на нём убран в Story 31-3

**Naming convention (v2.25):**
- Per-task fields: PascalCase (`RecoveryAttempts`, `LastDiagnosticVerdict`)
- Run-level config: PascalCase + `Max`/`Default` prefix (`MaxRecoveryAttempts`, `DefaultMaxRecoveryAttempts`)
- JSON keys: snake_case (`recovery_attempts`, `last_diagnostic_verdict`)

---

## Story Dependency Graph

```
Level 0 (foundation):
  31-1 (counter + reset)  ←── independent, прокидывает поля для 31-2 и 31-3

Level 1 (extensions):
  31-2 (memory + prompt)  ←── depends on 31-1 (uses LastDiagnosticVerdict field)
  31-3 (STUCK symmetric)  ←── depends on 31-1 (uses RecoveryAttempts), independent of 31-2
```

Stories 31-2 и 31-3 могут реализовываться параллельно после 31-1 merge.

**Параллельность с другими эпиками:** Эпик 31 не пересекается с Эпиками 28-30 по ключевым файлам, может идти после их merge'а.

---

## Stories

### Story 31-1: Reset diagnostic flag + recovery counter convergence

**Status:** drafted
**Severity:** HIGH
**Estimate:** ~1.5 часа
**Dependencies:** —

#### User Story

As a Ralph user encountering a task that exhausted retries (10/10 attempts),
I want the diagnostic-driven recovery loop to track total recovery attempts and reset the diagnostic flag after each non-trivial recovery action,
So that a second exhaustion triggers a fresh diagnostic call (with memory of prior verdict via Story 31-2), and convergence is guaranteed via `MaxRecoveryAttempts` config.

#### Acceptance Criteria

**AC-1:** Новые поля в `TaskEscalation` struct (`runner/escalation.go`):
```go
RecoveryAttempts        int    `json:"recovery_attempts"`
LastDiagnosticVerdict   string `json:"last_diagnostic_verdict"`
LastDiagnosticReason    string `json:"last_diagnostic_reason"`
```

**AC-2:** Новый config `MaxRecoveryAttempts int` в `config.Config` с `DefaultMaxRecoveryAttempts = 3`. Validate range `[1, 10]`.

**AC-3:** `config/defaults.yaml` содержит новый key `max_recovery_attempts: 3`.

**AC-4:** `LoadEscalationState` корректно восстанавливает новые поля. Старый state.json без новых полей → zero-value defaults (`RecoveryAttempts=0`, `LastDiagnosticVerdict=""`, `LastDiagnosticReason=""`).

**AC-5:** Execute loop EXHAUSTED ветка (`runner.go:~2208`) при `escalationRewrite`:
```go
case escalationRewrite:
    executeAttempts = 0
    consecutiveNoCommit = 0
    prevFindingsHash = ""
    hallucCount = 0
    taskEsc.DiagnosticDone = false        // 31-1: следующее исчерпание вызовет диагностику
    taskEsc.RecoveryAttempts++
    taskEsc.LastDiagnosticVerdict = "rewrite"
    taskEsc.LastDiagnosticReason  = result.Reason
    r.persistEscalation(TaskHash(taskText), &taskEsc)
    continue
```

**AC-6:** Execute loop симметрично после `escalationEpicRegen` — `LastDiagnosticVerdict="epic_regen"`.

**AC-7:** Execute loop симметрично после `escalationDecompose` — `LastDiagnosticVerdict="decompose"` (родительская задача получает counter increment перед split на subtasks).

**AC-8:** Execute loop **НЕ сбрасывает** флаг после `escalationRetry` / `escalationContinue` — контекст не изменился.

**AC-9:** `handleExhausted` (`escalation.go:552`) convergence guard в самом начале функции:
```go
if taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
    log.Warn("[escalation] max recovery attempts reached, halting for human review",
        "attempts", fmt.Sprintf("%d", taskEsc.RecoveryAttempts),
        "last_verdict", taskEsc.LastDiagnosticVerdict)
    return escalationHalt, nil  // переиспользуем existing escalationHalt
}
```

**AC-10:** `TestExecute_DiagnosticDoneReset_AfterRewrite` — после `escalationRewrite`: `taskEsc.DiagnosticDone == false`, `RecoveryAttempts == 1`, `LastDiagnosticVerdict == "rewrite"`.

**AC-11:** `TestExecute_DiagnosticDoneReset_AfterEpicRegen` — аналогично с `"epic_regen"`.

**AC-12:** `TestExecute_DiagnosticDoneReset_AfterDecompose` — аналогично с `"decompose"`.

**AC-13:** `TestExecute_DiagnosticDoneNotReset_AfterRetry` — после `escalationRetry`: `DiagnosticDone == true`, `RecoveryAttempts == 0`.

**AC-14:** `TestHandleExhausted_MaxRecoveryAttemptsReached_ReturnsHalt` — при `RecoveryAttempts >= 3`, `RunDiagnostic` НЕ вызывается, return `escalationHalt`.

**AC-15:** `TestConfig_Defaults_MaxRecoveryAttempts` — default 3.

**AC-16:** `TestConfig_Validate_MaxRecoveryAttemptsLimits` — табличный (-1 invalid, 0 invalid, 1 valid, 3 valid, 10 valid, 11 invalid).

**AC-17:** `TestLoadEscalationState_OldFormat_ZeroValueDefaults` — старый state.json без новых полей → корректный load с zero-value.

**AC-18:** `go build ./...`, `go vet ./...`, `go test ./... -count=1` — все 8 пакетов PASS.

#### Tasks / Subtasks

- [ ] **T1:** Прочитать существующий `TaskEscalation` struct + `LoadEscalationState`/`persistEscalation` для понимания JSON-encoding pattern.
- [ ] **T2:** Добавить 3 новых поля в `TaskEscalation`.
- [ ] **T3:** Добавить `MaxRecoveryAttempts` в `config.Config` + `DefaultMaxRecoveryAttempts` + Validate.
- [ ] **T4:** `defaults.yaml` — новый key.
- [ ] **T5:** Execute loop — изменить switch для `escalationRewrite`/`escalationEpicRegen`/`escalationDecompose` (3 case'а с counter increment + reset DiagnosticDone + persistEscalation).
- [ ] **T6:** `handleExhausted` — convergence guard в начале функции.
- [ ] **T7:** Тесты AC-10..AC-17 (~8 unit тестов).
- [ ] **T8:** `go build/vet/test` зелёные.

#### Dev Notes

**Production code change:** ~30-50 строк (config + struct field + Execute switch + handleExhausted guard).
**Tests:** ~150-200 строк (8 unit тестов).

**Связь с AC-D5.1 (existing invariant):** `RecoveryAttempts` — task-level счётчик (per `TaskEscalation`). Не конфликтует с epic-level «unlimited regens» из D.5.1 — на каждой decompose'нутой подзадаче счётчик начинается с нуля (новый task hash, fresh state).

**Реиспользование `escalationHalt`:** существующая константа (`escalation.go:112`) с handleHalt routing в `runner.go:1005` — НЕ создаём новую константу, переиспользуем семантику «halt run, call human».

---

### Story 31-2: Diagnostic memory + prompt rule reordering

**Status:** drafted
**Severity:** HIGH
**Estimate:** ~1.5 часа
**Dependencies:** Story 31-1 (uses `LastDiagnosticVerdict`/`LastDiagnosticReason`/`RecoveryAttempts` fields)

#### User Story

As a Ralph user where the first diagnostic verdict (e.g. `rewrite`) didn't resolve the architectural conflict,
I want the second diagnostic call to know about the previous verdict and be guided by mandatory progression rules to choose a different action,
And I want the Decision Rubric to prioritize «conflict with existing implementation» over «AC incomplete»,
So that ralph correctly escalates from `rewrite` → `epic_regen` → `decompose` → `escalationHalt` instead of looping the same verdict.

#### Acceptance Criteria

**AC-1:** `DiagnosticParams` расширен 3 новыми полями:
```go
LastDiagnosticVerdict string
LastDiagnosticReason  string
RecoveryAttempts      int
```

**AC-2:** `TemplateData` имеет `HasPreviousVerdict bool`.

**AC-3:** Новые placeholder'ы `__LAST_VERDICT__`, `__LAST_REASON__`, `__RECOVERY_ATTEMPTS__` в template-replacement map.

**AC-4:** В `runner/prompts/diagnostic.md` добавлена секция (рендерится только при `HasPreviousVerdict=true`):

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

**AC-5:** Decision Rubric в `diagnostic.md` переписан с новой приоритезацией:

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

**AC-6:** `handleExhausted` populate'ит params полями из `taskEsc`:
```go
params := DiagnosticParams{
    ...
    LastDiagnosticVerdict: taskEsc.LastDiagnosticVerdict,
    LastDiagnosticReason:  taskEsc.LastDiagnosticReason,
    RecoveryAttempts:      taskEsc.RecoveryAttempts,
}
```

**AC-7:** `RunDiagnostic` template-rendering обрабатывает `HasPreviousVerdict` корректно (rendering при non-empty `LastDiagnosticVerdict`).

**AC-8:** `TestRunDiagnostic_FirstCall_NoHistory_NoSection` — `params.LastDiagnosticVerdict==""` → секция «Previous Recovery Attempt» отсутствует в rendered prompt.

**AC-9:** `TestRunDiagnostic_SecondCall_AfterRewrite_PromptHasHistory` — `params.LastDiagnosticVerdict="rewrite"` + `LastDiagnosticReason="..."` → секция присутствует с правильными substitutions.

**AC-10:** `TestPrompt_Diagnostic_HasMandatoryProgressionSection` — substring `Mandatory progression rules` присутствует в template (после `{{- if .HasPreviousVerdict }}`).

**AC-11:** `TestPrompt_Diagnostic_RuleOneIsConflict` — Decision Rubric rule 1 содержит substring'и `ALREADY EXISTS` AND `already present` AND `epic_regen`.

**AC-12:** `TestPrompt_Diagnostic_RuleFourIsAcIncomplete` — старое «AC incomplete → rewrite» правило теперь rule 4 + содержит фразу `no architectural conflict found`.

**AC-13:** `TestPrompt_Diagnostic_NoFalseDuplicateRules` — НЕТ дублирования правила «conflict with other tasks in the epic» (rule 3 остаётся для intra-epic conflict; rule 1 для existing-code conflict — два разных сценария).

**AC-14:** Backward compat — `DiagnosticParams` со старыми полями (без LastDiagnosticVerdict) работает (`HasPreviousVerdict=false` skip section, остальной промпт неизменен).

**AC-15:** `go build ./...`, `go vet ./...`, `go test ./... -count=1` — все пакеты PASS.

#### Tasks / Subtasks

- [ ] **T1:** Расширить `DiagnosticParams` 3 новыми полями.
- [ ] **T2:** Расширить `TemplateData` полем `HasPreviousVerdict`.
- [ ] **T3:** Добавить новые placeholder'ы в template-replacement map в `RunDiagnostic`.
- [ ] **T4:** Прочитать существующий `prompts/diagnostic.md` (71 строк) для понимания текущего формата.
- [ ] **T5:** Переписать Decision Rubric в `diagnostic.md` (новый порядок 6 правил + новое rule 0).
- [ ] **T6:** Добавить секцию `## Previous Recovery Attempt` в шаблон.
- [ ] **T7:** В `handleExhausted` — populate'ить params полями из taskEsc после Story 31-1 fields доступны.
- [ ] **T8:** Тесты AC-8..AC-13 (~6 unit тестов).
- [ ] **T9:** `go build/vet/test` зелёные.

#### Dev Notes

**Production code change:** ~20 строк Go (DiagnosticParams + TemplateData + template-replacement map). ~50 строк markdown в diagnostic.md (новые правила + memory section).
**Tests:** ~120-150 строк (5-6 unit тестов).

**Главное archcитектурное изменение — приоритет правил:**
- Старый порядок: `rewrite > decompose > epic_regen > smoke_test > continue/prerequisite`
- Новый порядок: `mandatory progression > existing-code conflict > decompose > intra-epic conflict > rewrite > smoke_test > continue/prerequisite`

**Production verdict trace** (incident 03:09:43): Haiku написала reason «AC is incomplete — task requires removal of duplicate addContentTypeParser from import.routes.ts:52». **Это classic rule 1 trigger в новом промпте** — `verify_output` показывал `FST_ERR_CTP_ALREADY_PRESENT`, LEARNINGS упоминал дубликат → новый rule 1 («ALREADY EXISTS» / «already present») сработал бы первым → `epic_regen` вместо `rewrite`. Закрывает root cause.

---

### Story 31-3: STUCK path symmetric coverage

**Status:** drafted
**Severity:** HIGH
**Estimate:** ~2 часа
**Dependencies:** Story 31-1 (uses `RecoveryAttempts` для convergence guard); independent of Story 31-2

#### User Story

As a Ralph user where a task ends up stuck (no commit detected, not exhausted),
I want the STUCK recovery path to use the same diagnostic-with-memory mechanism as EXHAUSTED (instead of hardcoded fast-paths),
So that STUCK recovery has the same convergence guarantee and benefits from prompt rule improvements.

#### Acceptance Criteria

**AC-1:** Новый приватный helper `(r *Runner) runDiagnosticAndRoute(ctx, taskEsc) (escalationAction, error)` в `runner/escalation.go`. Содержит логику gather context + RunDiagnostic + switch на 6 verdict'ов + escalationHalt fallback.

**AC-2:** Существующий `handleExhausted` (`escalation.go:552`) переписан для использования `runDiagnosticAndRoute` (DRY-фикс — извлечение общей логики из `handleExhausted` body).

**AC-3:** `handleStuck` (`escalation.go:475`) переписан:
```go
func (r *Runner) handleStuck(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    log := r.logger()

    // 31-3: convergence guard (симметрично с handleExhausted из 31-1)
    if taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
        log.Warn("[escalation] max recovery attempts reached in STUCK path, halting", ...)
        return escalationHalt, nil
    }

    // 31-3: Step 1 (error injection) — только при первом срабатывании stuck'а.
    if taskEsc.ErrorInjectionRetries < 1 {
        // existing Step 1 logic: inject verify_command errors → escalationRetry
        ...
        return escalationRetry, nil
    }

    // 31-3: после первой error-injection попытки → диагностика (симметрично EXHAUSTED).
    return r.runDiagnosticAndRoute(ctx, taskEsc)
}
```

**AC-4:** M-2 fast path (`if taskEsc.WasRewritten { return r.handleEpicRegen(ctx, taskEsc) }`) **удалён** из `handleStuck` — routing теперь через диагностику.

**AC-5:** Step 2 hardcoded escalation (`if taskEsc.ErrorInjectionRetries >= 2 { return r.handleRewrite(ctx, taskEsc) }`) **удалён** — routing через диагностику с памятью.

**AC-6:** Поле `WasRewritten` остаётся в `TaskEscalation` (для логирования / тестов / backward compat), **НЕ используется в routing'е**. Doc-comment на поле обновлён: «Story 31-3: больше не используется в routing — оставлен для информационных логов».

**AC-7:** `TestHandleStuck_AfterErrorInjection_CallsDiagnostic` — после `ErrorInjectionRetries >= 1`, диагностика вызывается через mock `RunDiagnosticFn`.

**AC-8:** `TestHandleStuck_NoMoreFastPathBypass` — задача с `WasRewritten=true` идёт через диагностику, **НЕ через `handleEpicRegen`** напрямую (поведение M-2 fast path удалено).

**AC-9:** `TestHandleStuck_MaxRecoveryReached_ReturnsHalt` — при `RecoveryAttempts >= 3`, helper НЕ вызывается, return `escalationHalt`.

**AC-10:** `TestRunDiagnosticAndRoute_AllSixVerdicts` — табличный тест для всех 6 verdict'ов (continue/rewrite/prerequisite/decompose/epic_regen/smoke_test) — корректное routing на handle*-функции.

**AC-11:** `TestRunDiagnosticAndRoute_ContinueLimitReached_ForcesDecompose` — при `DiagnosticContinueCount >= 1` + verdict `continue` → fallback to `handleDecompose` (М-1 invariant сохранён).

**AC-12:** `TestRunDiagnosticAndRoute_DiagnosticError_DefaultsDecompose` — RunDiagnostic returned error → default to `handleDecompose` (existing fallback из `handleExhausted` сохранён в helper).

**AC-13:** Regression — все существующие `TestHandleExhausted_*` тесты PASS (helper extraction не должно ломать existing behavior).

**AC-14:** Regression — все существующие `TestHandleStuck_*` тесты PASS (с адаптацией под новое поведение Step 1 + диагностика после).

**AC-15:** `go build ./...`, `go vet ./...`, `go test ./... -count=1` — все пакеты PASS.

#### Tasks / Subtasks

- [ ] **T1:** Прочитать существующий `handleExhausted` (552-611) для понимания всей логики которую нужно extract.
- [ ] **T2:** Прочитать `handleStuck` (475-510) для понимания существующих Step 1 / fast paths.
- [ ] **T3:** Прочитать `handleSpinning` и `handleFilterToZero` для consistency check switch'ей (Story D.3 «Enum switch completeness»).
- [ ] **T4:** Создать helper `runDiagnosticAndRoute` — extract логики из `handleExhausted` body.
- [ ] **T5:** Переписать `handleExhausted` — оставить convergence guard (из 31-1) + delegate в helper.
- [ ] **T6:** Переписать `handleStuck` — convergence guard + Step 1 (error injection) + delegate в helper.
- [ ] **T7:** Удалить M-2 fast path и Step 2 hardcoded escalation в `handleStuck`.
- [ ] **T8:** Обновить doc-comment на `WasRewritten` field.
- [ ] **T9:** Тесты AC-7..AC-12 (~6 unit тестов на новое поведение).
- [ ] **T10:** Verify regression — existing TestHandleExhausted_* + TestHandleStuck_* PASS (возможно несколько тестов потребуют адаптации под новое поведение Step 1).
- [ ] **T11:** `go build/vet/test` зелёные.

#### Dev Notes

**Production code change:** ~80-100 строк (helper extraction + handleStuck rewrite + WasRewritten doc-comment update).
**Tests:** ~150-200 строк (6 новых unit тестов + adaptation existing tests).

**DRY-фикс через extract helper:** существующая логика в `handleExhausted` (gather context + RunDiagnostic + switch verdict + halt fallback) — это ~60 строк, которые сейчас дублируются концептуально с тем что нужно в `handleStuck`. Extract в `runDiagnosticAndRoute` устраняет дублирование.

**Регрессионная защита:** существующие `TestHandleExhausted_*` тесты должны проходить без изменений (helper extraction = pure refactoring внутреннего behavior'а). Если любой тест упал — extract не симметричный с original'ом, нужна доработка.

**STUCK path forensic check:** в нашем codeLearnPlatform incident'е (2026-04-27 03:09) `[escalation] diagnostic action=rewrite` без префикса spinning/filter-to-zero ⇒ это была **EXHAUSTED ветка**, не STUCK. Story 31-3 не закрывает наш incident напрямую (он покрыт Stories 31-1 + 31-2), но обеспечивает архитектурную полноту и закрывает gap для других сценариев где задача стала stuck до исчерпания attempts.

---

## Order of Implementation

**Phase 1 (Level 0):** Story 31-1 — independent foundation, ~1.5h

**Phase 2 (Level 1, параллельно):**
- Story 31-2 (memory + prompt) — ~1.5h
- Story 31-3 (STUCK symmetric) — ~2h

**Total estimate:** ~5 часов работы команды.

---

## Acceptance: Closing Bug Report Items

Эпик 31 закрывает архитектурные недостатки выявленные **через production incident** на codeLearnPlatform 2026-04-27. Это не bug из bug-report 2026-04-21, а **новый класс bug'ов** обнаруженный в production:

| Issue | Closed by |
|---|---|
| Одноразовая диагностика (`DiagnosticDone` flag never reset) | ✅ Story 31-1 |
| Диагностика без памяти о предыдущих verdict'ах | ✅ Story 31-2 |
| Decision Rubric неправильный приоритет (rewrite > epic_regen) | ✅ Story 31-2 |
| STUCK path не имеет диагностики и сходимости | ✅ Story 31-3 |
| Convergence guarantee для recovery loop | ✅ Story 31-1 (MaxRecoveryAttempts=3) |

После merge всех 3 stories → перезапуск ralph на codeLearnPlatform → застрявшая задача `app.ts` разрешится автоматически (через `epic_regen` после нового rule 1 в промпте).

---

## Final Resolution

После закрытия Эпика 31 ralph'у достаточно следующего пути для разрешения архитектурного конфликта:

1. **Первое исчерпание** (10 attempts) → диагностика → rule 1 в новом промпте триггерится на «verify_output `already present`» → verdict `epic_regen`
2. `handleEpicRegen` перегенерирует план эпика с учётом существующего `import.routes.ts:20` → новые задачи без дублирования
3. Если конфликт повторится в новом плане → второе исчерпание → диагностика **с памятью** (previous=`epic_regen`) → mandatory progression выбирает `decompose`
4. `handleDecompose` разбивает на подзадачи → каждая решается по отдельности
5. Если всё не помогло → `MaxRecoveryAttempts=3` triggers `escalationHalt` → emergency gate → human review с конкретным контекстом

**Wall time worst case:** ~80 минут per задача. Acceptable для autonomous run.

**No manual fixes** в codeLearnPlatform — соответствует `feedback_no_manual_fixes` memory rule.
