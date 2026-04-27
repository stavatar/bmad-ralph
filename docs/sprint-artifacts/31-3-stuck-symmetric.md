# Story 31-3: STUCK path symmetric coverage

Status: drafted

## Story

Как пользователь Ralph, у которого задача застряла без commit'а (no-commit detected, не EXHAUSTED по attempts),
я хочу чтобы STUCK путь восстановления использовал тот же diagnostic-driven mechanism что и EXHAUSTED — через extracted helper `runDiagnosticAndRoute` с фактическим контекстом из Story 31-2 и economic budget guard из Story 31-1, а не hardcoded fast-paths (`if WasRewritten { handleEpicRegen }`),
чтобы STUCK recovery имела ту же сходимость и преимущества причинного анализа Haiku, что и EXHAUSTED, без архитектурной асимметрии и без silent bypass'ов диагностики.

## Контекст

### Триггер story (из Epic 31 Final v3.4)

Архитектурный недостаток №4 design doc'а: **STUCK path игнорирует диагностику**. Существующий `handleStuck` (`runner/escalation.go:491-521` в HEAD `29b1ac7`) при `WasRewritten=true` через **M-2 fast path** уходит сразу в `handleEpicRegen` без вызова `RunDiagnostic`. Если задача попала в STUCK ветку (no-commit) после `handleRewrite` — наша диагностическая memory из Story 31-1/31-2 не применяется, и сходимость не гарантирована economic budget'ом.

После Story 31-3 STUCK ветка работает симметрично с EXHAUSTED:
1. Economic budget guard (`RecoveryAttempts >= MaxRecoveryAttempts → escalationHalt`).
2. Step 1 — error injection при первом срабатывании stuck'а (existing logic, преимущественно contextual feedback).
3. После первой error-injection попытки — диагностика через extracted `runDiagnosticAndRoute` helper.

### Что уже существует в HEAD `29b1ac7` (prior art)

**`runner/escalation.go`:**

- **`runner/escalation.go:339`** — `type DiagnosticParams struct` (используется в `handleExhausted` body, расширяется в Story 31-2 — но Story 31-3 НЕ блокирована Story 31-2: helper будет работать с current minimal struct).
- **`runner/escalation.go:486-521`** — `func (r *Runner) handleStuck(ctx, taskEsc)` body:
  - Doc-comment (lines 486-490): «Escalation order: M-2 fast path → Step 2 (rewrite) → Step 1 (error injection).»
  - Line 493-495: **M-2 fast path** — `if taskEsc.WasRewritten { return r.handleEpicRegen(ctx, taskEsc) }`. **Удаляется (AC-4).**
  - Line 498-500: **Step 2 hardcoded** — `if taskEsc.ErrorInjectionRetries >= 2 { return r.handleRewrite(ctx, taskEsc) }`. **Удаляется (AC-5).**
  - Line 502-520: Step 1 — error injection logic (`r.nextAppendSysPrompt`, `taskEsc.ErrorInjectionRetries++`, return `escalationRetry, nil`). **Сохраняется** в новой архитектуре (AC-3).
- **`runner/escalation.go:583-589`** — Helper `applyRecoveryReset` (Story 31-1). **НЕ вызывается** из `handleStuck`/`runDiagnosticAndRoute` напрямую — counter-инкремент происходит в Execute loop callsite (helper composition NEW #6 v3.3).
- **`runner/escalation.go:611-682`** — `handleExhausted` body:
  - `:614-624` — economic guard (Story 31-1). **Сохраняется** в `handleExhausted` (НЕ переезжает в helper, чтобы не выполнять `RunDiagnostic` вызов до budget check'а — это критично для AC-D5.1 «no Haiku spend on exceeded budget»).
  - `:626-646` — gather context (verify_output, file_tree, learnings, dirty_files) + DiagnosticParams. **Извлекается в helper.**
  - `:648-656` — `RunDiagnostic` call + diagErr fallback на handleDecompose. **Извлекается в helper.**
  - `:658` — `log.Info` диагностика. **Извлекается в helper.**
  - `:660-681` — switch на 6 verdict'ов (continue/rewrite/prerequisite/decompose/epic_regen/smoke_test) + default → handleDecompose. **Извлекается в helper.**

**`runner/runner.go`:**

- **`runner/runner.go:1043`** — `taskEsc.WasRewritten = false` (фрагмент cleanup при task completion).
- **`runner/runner.go:1566`** — `taskEsc.WasRewritten = prev.WasRewritten` (сохранение поля при crash recovery).
- **`runner/escalation.go:1293`** — `taskEsc.WasRewritten = true` в `handleRewrite` (продолжает писаться — informational, не влияет на routing после Story 31-3).

**Existing tests (для regression):**

- **`runner/escalation_test.go:1067-1192`** — 6 tests на `handleStuck`:
  - `TestHandleStuck_InjectsVerifyOutput` (`:1067`) — Step 1 path; PASS без adaptation.
  - `TestHandleStuck_RetriesIncrement` (`:1092`) — Step 1 path; PASS без adaptation.
  - `TestHandleStuck_EscalatesToRewrite` (`:1112`) — **`ErrorInjectionRetries >= 2 → handleRewrite`**; **REQUIRES ADAPTATION** (Story 31-3 удаляет Step 2 hardcoded; новое поведение — диагностика после Step 1).
  - `TestHandleStuck_M2FastPath` (`:1141`) — **`WasRewritten=true → handleEpicRegen`**; **REQUIRES ADAPTATION** (Story 31-3 удаляет M-2 fast path; новое поведение — диагностика).
  - `TestHandleStuck_EmptyVerifyCommand` (`:1172`) — Step 1 generic feedback; PASS без adaptation.
  - `TestHandleStuck_M2BeforeRetryCheck` (`:1192`) — приоритет M-2 над Step 2; **REQUIRES DELETION** (оба механизма удаляются).
- **`runner/escalation_test.go:2938-4033`** — 4 tests на `handleExhausted`:
  - `TestHandleExhausted_Scenarios` (`:2938`) — happy path с RunDiagnostic mock; PASS без adaptation (helper extraction = pure refactoring).
  - `TestHandleExhausted_NoVerifyCommand` (`:3104`) — empty verify_command path; PASS без adaptation.
  - `TestHandleExhausted_MaxRecoveryAttemptsReached_ReturnsHalt` (`:3779`) — Story 31-1 economic guard; PASS без adaptation (guard остаётся в handleExhausted).
  - `TestHandleExhausted_DirtyFilesPassedToParams` (`:4033`) — gather context check; PASS без adaptation (logic переезжает в helper, но behavior идентичен).
- **`runner/runner_test.go:9115-9432`** — 4+ runner-level tests упоминают `WasRewritten=true → handleEpicRegen`. После Story 31-3 эти scenario вызовут диагностику (mock'и потребуют adaptation либо marked as legacy).

### Что меняется в Story 31-3

1. **Новый helper `runDiagnosticAndRoute(ctx, taskEsc, stepName)` в `runner/escalation.go`** — extract из `handleExhausted` body. Содержит: append `EscalationHistory` entry → gather context → RunDiagnostic → switch на 6 verdict'ов → default fallback.
2. **`handleExhausted` rewrite (`escalation.go:611+`)** — оставляет economic guard (Story 31-1) + delegate в `runDiagnosticAndRoute(ctx, taskEsc, "EXHAUSTED_DIAGNOSTIC")`.
3. **`handleStuck` rewrite (`escalation.go:486+`)** — economic guard (symmetric) + Step 1 (error injection) + delegate в `runDiagnosticAndRoute(ctx, taskEsc, "STUCK_DIAGNOSTIC")`.
4. **Удаляется M-2 fast path** (`escalation.go:493-495`) и **Step 2 hardcoded escalation** (`escalation.go:498-500`).
5. **Sentinel `<unknown>` placement** в helper'е до `RunDiagnostic` (для symmetric protection обоих вызовов когда `IsEscalatedTier=true && LastDiagnosticVerdict==""`).
6. **`WasRewritten` field остаётся** (для logs/persistence/tests), но routing на нём убран; doc-comment обновлён.
7. **Lifecycle `ErrorInjectionRetries` неизменен** — per-task accumulator, не сбрасывается при recovery actions.

## Acceptance Criteria

### Helper extraction (AC-1..AC-2)

**AC-1 (новый helper):** В `runner/escalation.go` (рядом с `applyRecoveryReset` или перед `handleExhausted`) добавляется приватный helper:

```go
// runDiagnosticAndRoute invokes the Haiku diagnostic and routes the result to
// the appropriate handle*-function. Story 31-3 extracts this from handleExhausted
// body so handleStuck (and any future stuck-like flow) can reuse the same
// diagnostic-with-memory mechanism with telemetry-symmetric EscalationHistory.
//
// stepName identifies the calling path for telemetry — must be one of:
//   - "EXHAUSTED_DIAGNOSTIC"  — called from handleExhausted (post-economic-guard)
//   - "STUCK_DIAGNOSTIC"      — called from handleStuck (post-Step-1 error injection)
//
// Behavior:
//  1. Sentinel `<unknown>` is set on params.LastDiagnosticVerdict when
//     IsEscalatedTier=true && taskEsc.LastDiagnosticVerdict=="" — symmetric
//     for both calling paths so prompt rendering does not crash on empty
//     placeholder. NOT applied for first-call (RecoveryAttempts==0) where
//     LastDiagnosticVerdict is legitimately empty and prompt section is gated
//     by HasPreviousVerdict (Story 31-2).
//  2. Gather context: verify_output, file_tree, learnings, dirty_files
//     (current minimal DiagnosticParams; Story 31-2 will extend).
//  3. Append EscalationHistory entry: EscalationStep{StepName: stepName,
//     Action: "diagnostic", Result: result.Action} BEFORE returning the action,
//     so post-mortem analysis sees both paths' diagnostic invocations.
//  4. RunDiagnostic call (or r.RunDiagnosticFn injected mock).
//  5. Route per result.Action — same 6-verdict switch as pre-extraction
//     handleExhausted (continue/rewrite/prerequisite/decompose/epic_regen/smoke_test).
//  6. On RunDiagnostic error or unknown verdict — default to handleDecompose
//     (existing AC-D3.3 fallback preserved).
//  7. M-1 invariant preserved: continue verdict → DiagnosticContinueCount++;
//     at limit (>=1) fall through to handleDecompose.
//
// NOTE (helper composition, NEW #6 v3.3): runDiagnosticAndRoute does NOT call
// applyRecoveryReset. Counter-increment happens in Execute loop callsite via
// applyRecoveryReset AFTER this helper returns the recovery action. The two
// helpers have non-overlapping responsibilities and never invoke each other.
//
// Covered by TestRunDiagnosticAndRoute_AllSixVerdicts,
// TestRunDiagnosticAndRoute_AppendEscalationHistory_*Path,
// TestRunDiagnosticAndRoute_EmptyLastVerdict_StuckPath_AppliesSentinel.
func (r *Runner) runDiagnosticAndRoute(ctx context.Context, taskEsc *TaskEscalation, stepName string) (escalationAction, error) {
    log := r.logger()

    // Story 31-3 AC-1.5: sentinel <unknown> placement BEFORE RunDiagnostic to
    // protect prompt rendering on EscalatedTier paths where LastDiagnosticVerdict
    // is empty (e.g. STUCK path called before any EXHAUSTED diagnostic ran).
    isEscalatedTier := taskEsc.RecoveryAttempts >= 1
    lastVerdict := taskEsc.LastDiagnosticVerdict
    if isEscalatedTier && lastVerdict == "" {
        lastVerdict = "<unknown>"
    }

    // Gather context (extracted from handleExhausted:626-646). Story 31-2 will
    // extend DiagnosticParams with EscalationHistory + RecentCommits + memory fields.
    verifyOutput, verifyErr := RunVerifyCommand(ctx, r.Cfg)
    if verifyErr != nil {
        log.Warn("[escalation] verify command error during diagnostic", "error", verifyErr.Error())
    }

    fileTree := getFileTree(ctx, r.Cfg.ProjectRoot)
    learnings := getLearningsContent(r.Cfg.ProjectRoot)

    var dirtyFiles string
    if dirty, dErr := r.Git.DirtyFiles(ctx); dErr == nil && len(dirty) > 0 {
        dirtyFiles = strings.Join(dirty, "\n")
    }

    params := DiagnosticParams{
        TaskText:     taskEsc.CurrentTaskText,
        VerifyOutput: verifyOutput,
        Learnings:    learnings,
        FileTree:     fileTree,
        DirtyFiles:   dirtyFiles,
        // Story 31-2 will populate LastDiagnosticVerdict (using lastVerdict
        // computed above), LastDiagnosticReason, RecoveryAttempts, EscalationHistory,
        // RecentCommits. The lastVerdict variable is computed here for symmetric
        // sentinel application when 31-2 lands.
    }
    _ = lastVerdict // currently unused; consumed by Story 31-2 params extension

    diagFn := RunDiagnostic
    if r.RunDiagnosticFn != nil {
        diagFn = r.RunDiagnosticFn
    }
    result, diagErr := diagFn(ctx, r.Cfg, params)
    if diagErr != nil {
        log.Warn("[escalation] diagnostic failed, defaulting to decompose",
            "step", stepName, "error", diagErr.Error())
        // Append telemetry even on error — symmetric with happy path.
        taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
            StepName: stepName,
            Action:   "diagnostic",
            Result:   "error",
        })
        return r.handleDecompose(ctx, taskEsc)
    }

    log.Info("[escalation] diagnostic", "step", stepName, "action", result.Action, "reason", result.Reason)

    // Story 31-3 AC-11/AC-12: telemetry-symmetric EscalationHistory append for
    // both EXHAUSTED_DIAGNOSTIC and STUCK_DIAGNOSTIC paths. Result holds the
    // chosen verdict; Action is fixed "diagnostic" to distinguish from
    // existing SPINNING/HIGH_FILL_PCT/FILTER_TO_ZERO entries.
    taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
        StepName: stepName,
        Action:   "diagnostic",
        Result:   result.Action,
    })

    switch result.Action {
    case "continue":
        if taskEsc.DiagnosticContinueCount >= 1 {
            log.Warn("[escalation] continue limit reached, forcing decompose",
                "step", stepName)
            return r.handleDecompose(ctx, taskEsc)
        }
        taskEsc.DiagnosticContinueCount++
        return escalationRetry, nil
    case "rewrite":
        return r.handleRewrite(ctx, taskEsc)
    case "prerequisite":
        return r.handleEpicRegen(ctx, taskEsc)
    case "decompose":
        return r.handleDecompose(ctx, taskEsc)
    case "epic_regen":
        return r.handleEpicRegen(ctx, taskEsc)
    case "smoke_test":
        return r.handleSmokeTest(ctx, taskEsc)
    default:
        log.Warn("[escalation] unknown diagnostic action, defaulting to decompose",
            "step", stepName, "action", result.Action)
        return r.handleDecompose(ctx, taskEsc)
    }
}
```

**AC-1.5 (sentinel placement, MEDIUM #1 v3.4 fix):** Sentinel `"<unknown>"` устанавливается **в helper'е, не в `handleExhausted`/`handleStuck`** — гарантирует симметрию для обоих путей вызова. Реальное использование sentinel'а — Story 31-2 (когда `params.LastDiagnosticVerdict` будет добавлен в `DiagnosticParams`); в Story 31-3 sentinel computed но stored в локальной переменной с TODO для 31-2 (`_ = lastVerdict` placeholder). Это **не code smell**, а явный Story 31-2 hand-off — drafter рекомендует developer'у оставить вычисление + комментарий, не удалять.

**AC-1.6:** `TestRunDiagnosticAndRoute_EmptyLastVerdict_StuckPath_AppliesSentinel` — `taskEsc.RecoveryAttempts=1, LastDiagnosticVerdict=""`, helper вызван с `stepName="STUCK_DIAGNOSTIC"`. Verify через subspec: `lastVerdict` локальная переменная == `"<unknown>"` (test может проверить через decorator pattern на helper или через прямой call со spy на DiagnosticParams). **Note:** AC-1.6 — пока test проверяет вычисление, не render, потому что `params.LastDiagnosticVerdict` поле появится только в Story 31-2. Drafter рекомендует тест **через spy на runDiagnostic'е** — verify что mock получил params с правильно вычисленным sentinel'ом, либо отложить полное тестирование до Story 31-2 и оставить unit test'ом на изолированный sentinel-helper. **Implementation note для developer'а:** если developer считает что AC-1.6 требует поле в DiagnosticParams — pre-emptively добавить `LastDiagnosticVerdict string` в struct (Story 31-2 всё равно добавит).

**AC-2 (handleExhausted rewrite):** `runner/escalation.go:611-682` `handleExhausted` body переписан:

```go
func (r *Runner) handleExhausted(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    log := r.logger()

    // Story 31-1: economic-budget guard. RETAINED in handleExhausted (NOT moved
    // to runDiagnosticAndRoute) — guard prevents Haiku spend when budget exhausted.
    if r.Cfg.MaxRecoveryAttempts > 0 && taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
        log.Warn("[escalation] max recovery attempts reached, halting for human review",
            "attempts", fmt.Sprintf("%d", taskEsc.RecoveryAttempts),
            "last_verdict", taskEsc.LastDiagnosticVerdict,
        )
        return escalationHalt, nil
    }

    // Story 31-3: delegate to extracted helper (DRY-fix; symmetric with handleStuck).
    return r.runDiagnosticAndRoute(ctx, taskEsc, "EXHAUSTED_DIAGNOSTIC")
}
```

Body сжимается с ~70 строк до ~10. Pure refactoring — behavior identical (verified by AC-16 regression).

### handleStuck rewrite (AC-3..AC-7)

**AC-3 (handleStuck rewrite):** `runner/escalation.go:486-521` `handleStuck` body переписан:

```go
// handleStuck processes a stuck task (no progress detected).
// Story 31-3: STUCK path now uses diagnostic-driven recovery symmetrically with
// EXHAUSTED. Old M-2 fast path (WasRewritten → handleEpicRegen) and Step 2
// hardcoded escalation (ErrorInjectionRetries >= 2 → handleRewrite) are
// removed — routing is now driven by RunDiagnostic via runDiagnosticAndRoute.
//
// Flow:
//  1. Economic-budget guard (symmetric with handleExhausted): halt if
//     RecoveryAttempts >= MaxRecoveryAttempts.
//  2. Step 1 (error injection): only on first stuck occurrence
//     (ErrorInjectionRetries < 1) — inject verify_command errors as
//     contextual feedback, increment counter, return escalationRetry.
//  3. After Step 1 has been tried: delegate to runDiagnosticAndRoute with
//     stepName="STUCK_DIAGNOSTIC" — diagnostic with memory + telemetry-symmetric
//     EscalationHistory entry.
//
// WasRewritten field is no longer used for routing decisions (was M-2 fast-path
// trigger before Story 31-3). It is still set by handleRewrite (escalation.go:1293)
// for informational logging and persistence; doc-comment on the field reflects
// this in TaskEscalation struct.
func (r *Runner) handleStuck(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    log := r.logger()

    // Story 31-3: economic-budget guard (symmetric with handleExhausted Story 31-1).
    if r.Cfg.MaxRecoveryAttempts > 0 && taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
        log.Warn("[escalation] max recovery attempts reached in STUCK path, halting",
            "attempts", fmt.Sprintf("%d", taskEsc.RecoveryAttempts),
            "last_verdict", taskEsc.LastDiagnosticVerdict,
        )
        return escalationHalt, nil
    }

    // Story 31-3: Step 1 (error injection) — only on first stuck occurrence.
    // Existing logic from pre-31-3 handleStuck:502-520, preserved verbatim.
    if taskEsc.ErrorInjectionRetries < 1 {
        var injection string
        if r.Cfg.VerifyCommand != "" {
            verifyOutput, verifyErr := RunVerifyCommand(ctx, r.Cfg)
            if verifyErr != nil {
                log.Warn("verify command error during stuck handling", "error", verifyErr.Error())
            }
            if verifyOutput != "" {
                injection = "[KNOWN ERRORS from verify_command:]\n" + verifyOutput
            }
        }
        if injection == "" {
            injection = fmt.Sprintf("Task is stuck — no commit in recent attempts. Try a fundamentally different approach.")
        }

        r.nextAppendSysPrompt = injection
        taskEsc.ErrorInjectionRetries++

        return escalationRetry, nil
    }

    // Story 31-3: after Step 1, delegate to diagnostic-driven routing.
    return r.runDiagnosticAndRoute(ctx, taskEsc, "STUCK_DIAGNOSTIC")
}
```

**AC-4 (M-2 fast path removed):** `runner/escalation.go:493-495` (`if taskEsc.WasRewritten { return r.handleEpicRegen(...) }`) **удалён** из `handleStuck` body. Verify: `grep -c "WasRewritten" runner/escalation.go` → НЕ должен содержать routing-условия (только struct field declaration + handleRewrite setter + doc-comment).

**AC-5 (Step 2 hardcoded removed):** `runner/escalation.go:498-500` (`if taskEsc.ErrorInjectionRetries >= 2 { return r.handleRewrite(...) }`) **удалён** из `handleStuck` body. Verify: `grep -c "ErrorInjectionRetries >= 2" runner/escalation.go` → 0.

**AC-6 (WasRewritten doc-comment update):** `runner/escalation.go:142-160` `TaskEscalation` struct — обновить doc-comment на `WasRewritten` поле. Текущий: `WasRewritten bool` (без явного comment). Новое:

```go
// WasRewritten — informational flag, set after handleRewrite succeeds.
// Used in EscalationHistory dump for post-mortem analysis. Story 31-3:
// no longer drives routing decisions (was M-2 fast-path trigger in
// handleStuck before).
WasRewritten bool `json:"was_rewritten"`
```

Setter (`runner/escalation.go:1293` в `handleRewrite`) **сохраняется** unchanged. Crash recovery (`runner/runner.go:1566`) и cleanup (`runner.go:1043`) **сохраняются** unchanged.

**AC-7 (ErrorInjectionRetries lifecycle):** `runner/escalation.go:142-160` `TaskEscalation.ErrorInjectionRetries` — doc-comment расширен явным указанием:

```go
// ErrorInjectionRetries — per-task accumulator of stuck-detection error
// injections. Incremented by handleStuck Step 1; NOT reset by
// applyRecoveryReset (counter persists across rewrite/epic_regen recovery
// actions, mirroring pre-Story-31-1 semantics).
ErrorInjectionRetries int `json:"error_injection_retries"`
```

`applyRecoveryReset` (Story 31-1, `escalation.go:583-589`) **не сбрасывает** `ErrorInjectionRetries` — это уже факт текущего HEAD (helper мутирует только `DiagnosticDone`, `RecoveryAttempts`, `LastDiagnosticVerdict`, `LastDiagnosticReason`).

### Тесты на handleStuck (AC-8..AC-10)

**AC-8 (`TestHandleStuck_AfterErrorInjection_CallsDiagnostic`):** `taskEsc.ErrorInjectionRetries = 1`, `WasRewritten=false`, `RecoveryAttempts=0`. Mock `r.RunDiagnosticFn` returns `DiagnosticResult{Action: "rewrite"}`. После `handleStuck(ctx, taskEsc)`:
- diagFn called exactly **once**.
- Returned action == `escalationRewrite` (через `r.handleRewrite(...)` который Story 31-3 не трогает; mock `r.HandleRewriteFn` если есть, иначе default behavior).
- `taskEsc.EscalationHistory` содержит entry `{StepName: "STUCK_DIAGNOSTIC", Action: "diagnostic", Result: "rewrite"}`.

**AC-9 (`TestHandleStuck_NoMoreFastPathBypass`):** `taskEsc.WasRewritten = true`, `ErrorInjectionRetries = 1`, `RecoveryAttempts = 0`. После `handleStuck` — диагностика вызывается (mock RunDiagnostic spy.callCount == 1), **НЕ** вызывается `handleEpicRegen` напрямую (без RunDiagnostic между). Verify через mock counter spies на `r.RunDiagnosticFn` (вызвано) и `r.HandleEpicRegenFn` (если есть injection field — не вызвано до RunDiagnostic).

**AC-10 (`TestHandleStuck_MaxRecoveryReached_ReturnsHalt`):** `taskEsc.RecoveryAttempts = 3`, `r.Cfg.MaxRecoveryAttempts = 3`. После `handleStuck`:
- Returned action == `escalationHalt`.
- Mock `r.RunDiagnosticFn` НЕ вызвана (`callCount == 0`).
- `taskEsc.EscalationHistory` НЕ дополнена (guard срабатывает до helper'а).

### Тесты на helper (AC-11..AC-15)

**AC-11 (telemetry symmetry, CRITICAL #3 v3.2):** `TestRunDiagnosticAndRoute_AppendEscalationHistory_ExhaustedPath` — helper вызван с `stepName = "EXHAUSTED_DIAGNOSTIC"`, mock RunDiagnostic returns `DiagnosticResult{Action: "rewrite", Reason: "AC incomplete"}`. После вызова `taskEsc.EscalationHistory` содержит ровно одну новую entry `{StepName: "EXHAUSTED_DIAGNOSTIC", Action: "diagnostic", Result: "rewrite"}`. `Result == result.Action` (хранит verdict, не reason).

**AC-12 (telemetry symmetry):** `TestRunDiagnosticAndRoute_AppendEscalationHistory_StuckPath` — symmetric с AC-11, но `stepName = "STUCK_DIAGNOSTIC"`. Закрывает CRITICAL #3 v3.2 «STUCK путь обходит EscalationHistory append».

**AC-13 (`TestRunDiagnosticAndRoute_AllSixVerdicts`):** Табличный тест — 6 verdict'ов:
| Verdict | Expected action | Expected handler invoked |
|---|---|---|
| `continue` (DiagnosticContinueCount=0) | `escalationRetry` | DiagnosticContinueCount++ (no handler) |
| `rewrite` | через `handleRewrite` returns `escalationRewrite` | `r.handleRewrite` |
| `prerequisite` | через `handleEpicRegen` returns `escalationEpicRegen` | `r.handleEpicRegen` |
| `decompose` | через `handleDecompose` returns `escalationRetry` (post-InsertSubtasks) | `r.handleDecompose` |
| `epic_regen` | через `handleEpicRegen` returns `escalationEpicRegen` | `r.handleEpicRegen` |
| `smoke_test` | через `handleSmokeTest` returns variable | `r.handleSmokeTest` |

Mock injection через injectable `r.HandleRewriteFn`/`r.HandleEpicRegenFn`/`r.HandleDecomposeFn`/`r.HandleSmokeTestFn` если они существуют, иначе через subprocess mocks (`testutil.SetupMockClaude`).

**AC-14 (M-1 invariant):** `TestRunDiagnosticAndRoute_ContinueLimitReached_ForcesDecompose` — `DiagnosticContinueCount = 1`, mock RunDiagnostic returns `Action: "continue"`. После helper:
- НЕ инкрементирован `DiagnosticContinueCount` (already at limit).
- Returned action == `escalationRetry` (через `handleDecompose` → `escalationRetry` after InsertSubtasks).
- `r.handleDecompose` mock вызван ровно один раз.

**AC-15 (`TestRunDiagnosticAndRoute_DiagnosticError_DefaultsDecompose`):** Mock `r.RunDiagnosticFn` returns `error`. После helper:
- Returned action — то что возвращает `r.handleDecompose` (как правило `escalationRetry`).
- `taskEsc.EscalationHistory` содержит entry `{StepName: <stepName>, Action: "diagnostic", Result: "error"}` (telemetry даже на error path — symmetric).
- log Warn message содержит `diagnostic failed, defaulting to decompose`.

### Sentinel coverage (AC-1.6 повторно — отмечено выше)

**AC-1.6 fully (consolidated с AC-1.5):** `TestRunDiagnosticAndRoute_EmptyLastVerdict_StuckPath_AppliesSentinel` — verify что local variable `lastVerdict == "<unknown>"` когда `RecoveryAttempts >= 1 && taskEsc.LastDiagnosticVerdict == ""`. Test может использовать either:
- (a) public-method spy if developer добавил `LastDiagnosticVerdict` в `DiagnosticParams` pre-emptively (Story 31-2 hand-off).
- (b) testable indirect через doc-asserted invariant (no production-visible side-effect в Story 31-3 без 31-2 fields).
**Drafter рекомендует (a)** — pre-emptive расширение DiagnosticParams не блокирует Story 31-2, упрощает тестирование sentinel'а сейчас.

### Regression / build (AC-16..AC-18)

**AC-16:** Все existing `TestHandleExhausted_*` тесты PASS без adaptation:
- `TestHandleExhausted_Scenarios` (`escalation_test.go:2938`)
- `TestHandleExhausted_NoVerifyCommand` (`:3104`)
- `TestHandleExhausted_MaxRecoveryAttemptsReached_ReturnsHalt` (`:3779`)
- `TestHandleExhausted_DirtyFilesPassedToParams` (`:4033`)

Helper extraction = pure refactoring; behavior идентичен. Если хоть один из этих тестов упал — extract не симметричный с original'ом, нужна доработка.

**AC-17 (regression with adaptation):** Existing `TestHandleStuck_*` тесты адаптированы под новое поведение:
- `TestHandleStuck_InjectsVerifyOutput` (`:1067`) — PASS unchanged (Step 1 path сохранён).
- `TestHandleStuck_RetriesIncrement` (`:1092`) — PASS unchanged.
- `TestHandleStuck_EscalatesToRewrite` (`:1112`) — **REWRITE**: старая семантика «`ErrorInjectionRetries >= 2 → handleRewrite`» удалена; новый тест `TestHandleStuck_AfterErrorInjection_CallsDiagnostic` (AC-8) покрывает новое поведение. Старый тест либо удаляется, либо переписывается на mock-driven scenario где RunDiagnostic returns `Action: "rewrite"` → handler вызывается через диагностику.
- `TestHandleStuck_M2FastPath` (`:1141`) — **REWRITE**: старая семантика «`WasRewritten=true → handleEpicRegen`» удалена; новый тест `TestHandleStuck_NoMoreFastPathBypass` (AC-9) покрывает противоположное поведение. Старый тест либо удаляется, либо инвертируется (assert `handleEpicRegen` НЕ вызвана напрямую).
- `TestHandleStuck_EmptyVerifyCommand` (`:1172`) — PASS unchanged (Step 1 generic feedback path сохранён).
- `TestHandleStuck_M2BeforeRetryCheck` (`:1192`) — **DELETE**: оба упомянутых механизма (M-2, Step 2) удалены — тест больше не имеет смысла.

**`runner_test.go` integration tests** (`:9115, 9167, 9253, 9350, 9432`) — упоминают `WasRewritten=true → handleEpicRegen`. Эти runner-level scenario потребуют **adaptation**: после Story 31-3 `WasRewritten=true` идёт через диагностику, mock'и должны добавить `r.RunDiagnosticFn` injection. Drafter оставляет detail на developer'а — конкретные patches будут зависеть от mock infrastructure.

**AC-18 (build/test green):** `go build ./...`, `go vet ./...`, `go test ./... -count=1` — все 8+ пакетов PASS.

## Tasks / Subtasks

- [ ] **T1 (read prior art):** Прочитать целиком:
  - `runner/escalation.go:486-521` — текущий `handleStuck` body (M-2 fast path, Step 2 hardcoded, Step 1 logic).
  - `runner/escalation.go:611-682` — текущий `handleExhausted` body (economic guard + gather context + RunDiagnostic + switch).
  - `runner/escalation.go:142-160` — `TaskEscalation` struct (WasRewritten field).
  - `runner/escalation.go:339-...` — `DiagnosticParams` struct (для понимания что extend в Story 31-2).
  - `runner/escalation.go:583-589` — `applyRecoveryReset` (для понимания composition rules).
  - `runner/escalation.go:1293` — `WasRewritten = true` в `handleRewrite` (продолжает работать).
  - `runner/escalation_test.go:1067-1192` — 6 existing `TestHandleStuck_*` тестов.
  - `runner/escalation_test.go:2938-4033` — 4 existing `TestHandleExhausted_*` тестов (regression target).
  - `runner/runner_test.go:9115-9432` — integration tests упоминающие `WasRewritten=true → handleEpicRegen`.

- [ ] **T2 (extract helper runDiagnosticAndRoute):** Реализовать `func (r *Runner) runDiagnosticAndRoute(ctx, taskEsc, stepName)` в `runner/escalation.go` (рядом с applyRecoveryReset, например после line 589). Полный body согласно AC-1 + AC-1.5. Doc-comment перечисляет 2 callsite stepName values + composition rules + covered tests.

- [ ] **T3 (handleExhausted rewrite):** Переписать `runner/escalation.go:611-682` `handleExhausted` body в short form (AC-2): economic guard (Story 31-1 retained) + delegate в `runDiagnosticAndRoute(ctx, taskEsc, "EXHAUSTED_DIAGNOSTIC")`. Doc-comment обновлён для отражения delegation.

- [ ] **T4 (handleStuck rewrite):** Переписать `runner/escalation.go:486-521` `handleStuck` body согласно AC-3:
  - Удалить M-2 fast path (AC-4).
  - Удалить Step 2 hardcoded (AC-5).
  - Сохранить Step 1 (error injection) для `ErrorInjectionRetries < 1`.
  - После Step 1 — delegate в `runDiagnosticAndRoute(ctx, taskEsc, "STUCK_DIAGNOSTIC")`.
  - Добавить economic guard в начале (symmetric с handleExhausted).
  - Doc-comment полностью переписать согласно AC-3 spec'у.

- [ ] **T5 (WasRewritten doc-comment):** Обновить doc-comment в `runner/escalation.go:142-160` `TaskEscalation` struct на поле `WasRewritten` (AC-6). Verify что `runner/escalation.go:1293` setter и `runner/runner.go:1566` crash recovery не трогаются.

- [ ] **T6 (ErrorInjectionRetries doc-comment):** Расширить doc-comment на поле `ErrorInjectionRetries` (AC-7). Без functional changes.

- [ ] **T7 (sentinel test):** Реализовать `TestRunDiagnosticAndRoute_EmptyLastVerdict_StuckPath_AppliesSentinel` (AC-1.6). Если developer выбирает Variant (a) — pre-emptive добавить `LastDiagnosticVerdict string` в `DiagnosticParams` (Story 31-2 hand-off).

- [ ] **T8 (helper unit tests AC-11..AC-15):** Реализовать ~5 тестов:
  - `TestRunDiagnosticAndRoute_AppendEscalationHistory_ExhaustedPath` (AC-11).
  - `TestRunDiagnosticAndRoute_AppendEscalationHistory_StuckPath` (AC-12).
  - `TestRunDiagnosticAndRoute_AllSixVerdicts` (AC-13, табличный).
  - `TestRunDiagnosticAndRoute_ContinueLimitReached_ForcesDecompose` (AC-14).
  - `TestRunDiagnosticAndRoute_DiagnosticError_DefaultsDecompose` (AC-15).

- [ ] **T9 (handleStuck callsite tests AC-8..AC-10):** Реализовать 3 теста:
  - `TestHandleStuck_AfterErrorInjection_CallsDiagnostic` (AC-8).
  - `TestHandleStuck_NoMoreFastPathBypass` (AC-9).
  - `TestHandleStuck_MaxRecoveryReached_ReturnsHalt` (AC-10).

- [ ] **T10 (regression existing tests):** Прогнать все existing `TestHandleExhausted_*` (AC-16) и `TestHandleStuck_*` (AC-17) — большинство PASS unchanged, 2-3 теста требуют adaptation/deletion:
  - `TestHandleStuck_EscalatesToRewrite` — переписать на diagnostic-driven.
  - `TestHandleStuck_M2FastPath` — инвертировать (assert NOT-bypass).
  - `TestHandleStuck_M2BeforeRetryCheck` — удалить.

- [ ] **T11 (integration regression):** Адаптировать `runner_test.go` integration scenarios (`:9115`, `:9167`, `:9253`, `:9350`, `:9432`) — добавить `r.RunDiagnosticFn` injection где `WasRewritten=true → handleEpicRegen` ожидание. Конкретные patches на усмотрение developer'а.

- [ ] **T12 (toolchain green AC-18):** `go build/vet/test ./... -count=1` — все 8+ пакетов PASS. Финальный grep audit:
  - `grep -c "runDiagnosticAndRoute" runner/escalation.go` → **≥3** (declaration + 2 callsite в handleExhausted/handleStuck).
  - `grep -c "EXHAUSTED_DIAGNOSTIC" runner/escalation.go` → **≥1** (handleExhausted call).
  - `grep -c "STUCK_DIAGNOSTIC" runner/escalation.go` → **≥1** (handleStuck call).
  - `grep -c "if taskEsc.WasRewritten" runner/escalation.go` → **0** (M-2 fast path удалён).
  - `grep -c "ErrorInjectionRetries >= 2" runner/escalation.go` → **0** (Step 2 hardcoded удалён).
  - `grep -c "WasRewritten" runner/escalation.go` → **≥3** (struct field + handleRewrite setter + doc-comment) — поле остаётся.

## Dev Notes

### Decompose semantics (CRITICAL — read first)

`escalationDecompose` **НЕ существует** как Execute-loop verdict (как и в Story 31-1). `handleDecompose` возвращает `escalationRetry` после `InsertSubtasks` — родительская задача физически заменяется subtasks (новые task hash'и). См. `runner/escalation.go:104-114` enum + `escalation.go:892` handleDecompose body. Story 31-3 не меняет эту semantic; helper `runDiagnosticAndRoute` для verdict `decompose` вызывает `r.handleDecompose` (как делал pre-extraction `handleExhausted` body).

### Helper composition (NEW #6 v3.3)

`applyRecoveryReset` (Story 31-1) и `runDiagnosticAndRoute` (Story 31-3) — **два разных helper'а с непересекающимися обязанностями**:

- `runDiagnosticAndRoute(ctx, taskEsc, stepName)` — gather context, append EscalationHistory, RunDiagnostic, switch verdict, return action.
- `applyRecoveryReset(taskEsc, taskText, verdict, reason)` — increment counter, reset DiagnosticDone, persist state.

**Composition order:** Execute loop callsite получает action из handle*-функции (которая внутри вызвала runDiagnosticAndRoute либо вернула что-то напрямую) → если action ∈ {escalationRewrite, escalationEpicRegen} → callsite вызывает applyRecoveryReset. Helper'ы НЕ вызывают друг друга. Это invariant зафиксирован в doc-comment'ах обоих helper'ов.

### Sentinel placement rationale (MEDIUM #1 v3.4)

Sentinel `<unknown>` **в helper'е** (не в `handleExhausted`/`handleStuck`) — гарантирует симметрию обоих путей вызова (`stepName="EXHAUSTED_DIAGNOSTIC"` и `"STUCK_DIAGNOSTIC"`). Если sentinel был бы только в `handleExhausted` — STUCK путь обходил бы его и render template'а на пустом placeholder'е падал. Drafter pre-emptively вычисляет `lastVerdict` локально с TODO для Story 31-2 — это hand-off, не code smell.

### Telemetry symmetry rationale (CRITICAL #3 v3.2)

Pre-Story-31-3 `handleExhausted` НЕ append'ил `EscalationHistory` entry для diagnostic вызова (только switch'и SPINNING/FILTER_TO_ZERO/HIGH_FILL_PCT делали это, см. `runner/runner.go:2526, 2904, 3059`). После Story 31-3 helper append'ит entry для **обоих** путей (EXHAUSTED + STUCK) — это:
1. Закрывает gap в post-mortem analysis (раньше нельзя было различить «было ли вызвана диагностика на EXHAUSTED vs STUCK»).
2. Соответствует retro Story D.4 «Asymmetric telemetry on parallel code paths» (`/.claude/rules/code-quality-patterns.md`): два logically-equivalent path'а должны emit same telemetry.

### DRY-фикс через helper extraction

Существующая логика в `handleExhausted` (gather context + RunDiagnostic + switch verdict + halt fallback) — это ~60 строк, которые после Story 31-3 будут переиспользованы в `handleStuck`. Без extract — разработчик копировал бы 60 строк из EXHAUSTED в STUCK, рискуя получить subtle divergence (один из switch case'ов забыли обновить, etc.). Helper extraction — pure refactoring + future-proof.

### Регрессионная защита

Existing `TestHandleExhausted_*` тесты должны проходить **без изменений** — helper extraction не должно ломать observable behavior `handleExhausted`. Если хоть один из 4 тестов упал → extract не симметричный, нужна доработка. Это защитный gate перед T9-T10.

### STUCK path forensic check

В нашем codeLearnPlatform incident'е (2026-04-27 03:09) `[escalation] diagnostic action=rewrite` без префикса spinning/filter-to-zero ⇒ это была **EXHAUSTED ветка**, не STUCK. Story 31-3 не закрывает наш incident напрямую (он покрыт Stories 31-1 + 31-2), но обеспечивает архитектурную полноту и закрывает gap для других сценариев где задача стала stuck до исчерпания attempts.

### DRY guard — два callsite не три

`RecoveryAttempts >= MaxRecoveryAttempts` guard теперь в **двух** функциях (`handleExhausted` Story 31-1 AC-8, `handleStuck` Story 31-3 AC-3). Дублирование 4 строк оправдано — два callsite, обе entry-point handlers, пред-helper-проверка предотвращает Haiku spend на исчерпанном бюджете. Если в будущем появится третий callsite — extract в helper `checkRecoveryBudget` рекомендован, **но не в скоупе Эпика 31** (преждевременное обобщение per CLAUDE.md «Don't add features beyond what the task requires»).

### Order of Implementation

Per Epic spec Phase ordering (final v3.4):
1. Phase 1 — Story 31-1 ✅ (HEAD `29b1ac7`).
2. Phase 2 — Story 31-3 (current). Параллельно с Story 31-2 разрешено (разные файлы: 31-3 → escalation.go runtime logic; 31-2 → diagnostic.md prompt + DiagnosticParams struct fields).
3. Phase 3 — Story 31-2.
4. Phase 4 — Story 31-4.

**Конфликт с Story 31-2 на DiagnosticParams struct:** Story 31-3 helper использует current minimal struct + computed-but-unused `lastVerdict` (TODO для 31-2). Story 31-2 расширит struct новыми полями (LastDiagnosticVerdict, LastDiagnosticReason, RecoveryAttempts, EscalationHistory, RecentCommits). Если Story 31-2 mergится после 31-3 — она просто дополнит params + populate'ит computed `lastVerdict` в `params.LastDiagnosticVerdict` (1-line change в helper). Если 31-3 после 31-2 — helper уже имеет field готовым к use.

## Testing Plan

### Unit tests (~9 functions)

| Test name | File | Maps to AC |
|---|---|---|
| `TestRunDiagnosticAndRoute_AppendEscalationHistory_ExhaustedPath` | `runner/escalation_test.go` | AC-11 |
| `TestRunDiagnosticAndRoute_AppendEscalationHistory_StuckPath` | `runner/escalation_test.go` | AC-12 |
| `TestRunDiagnosticAndRoute_AllSixVerdicts` | `runner/escalation_test.go` | AC-13 (табличный 6 case'ов) |
| `TestRunDiagnosticAndRoute_ContinueLimitReached_ForcesDecompose` | `runner/escalation_test.go` | AC-14 |
| `TestRunDiagnosticAndRoute_DiagnosticError_DefaultsDecompose` | `runner/escalation_test.go` | AC-15 |
| `TestRunDiagnosticAndRoute_EmptyLastVerdict_StuckPath_AppliesSentinel` | `runner/escalation_test.go` | AC-1.6 |
| `TestHandleStuck_AfterErrorInjection_CallsDiagnostic` | `runner/escalation_test.go` | AC-8 |
| `TestHandleStuck_NoMoreFastPathBypass` | `runner/escalation_test.go` | AC-9 |
| `TestHandleStuck_MaxRecoveryReached_ReturnsHalt` | `runner/escalation_test.go` | AC-10 |

### Regression / sanity gates

- `runner/escalation_test.go:2938, 3104, 3779, 4033` — **4 TestHandleExhausted_* PASS unchanged** (AC-16; pure refactoring проверка).
- `runner/escalation_test.go:1067, 1092, 1172` — **3 TestHandleStuck_* PASS unchanged** (Step 1 path сохранён).
- `runner/escalation_test.go:1112, 1141` — **2 TestHandleStuck_* REWRITE** под новую diagnostic-driven семантику.
- `runner/escalation_test.go:1192` — **TestHandleStuck_M2BeforeRetryCheck DELETE** (оба механизма удалены).
- `runner/runner_test.go:9115, 9167, 9253, 9350, 9432` — **5 integration tests ADAPT** (mock RunDiagnostic injection).

### Symmetric assertions

- AC-11 / AC-12 — symmetric pair: EXHAUSTED + STUCK paths оба append'ят EscalationHistory.
- AC-8 / AC-10 — symmetric pair: handleStuck с `ErrorInjectionRetries=1` calls diagnostic (positive); handleStuck с `RecoveryAttempts>=3` halts before diagnostic (negative).
- AC-9 — anti-regression: `WasRewritten=true` НЕ bypass'ит диагностику (опровергает старое поведение).
- AC-13 — exhaustive: все 6 verdict'ов покрыты табличным тестом.
- AC-14 / AC-15 — fallback symmetry: M-1 limit reached / RunDiagnostic error — оба fall through к handleDecompose.

### Production code claim verification (per Story D.5 + Epic 29+30 retro)

Reviewer обязан **открыть файлы** и независимо подтвердить:

1. `grep -n "runDiagnosticAndRoute" runner/escalation.go` → **≥3 hits** (declaration + handleExhausted call + handleStuck call).
2. `grep -n "if taskEsc.WasRewritten" runner/escalation.go` → **0** (M-2 fast path удалён).
3. `grep -n "ErrorInjectionRetries >= 2" runner/escalation.go` → **0** (Step 2 hardcoded удалён).
4. `runner/escalation.go:1293` `taskEsc.WasRewritten = true` присутствует в `handleRewrite` (informational setter сохранён).
5. `handleExhausted` body на `escalation.go:611+` — после rewrite ~10 строк (economic guard + delegate); НЕ содержит `RunDiagnostic` call directly.
6. `handleStuck` body на `escalation.go:486+` — после rewrite содержит economic guard + Step 1 + delegate; НЕ содержит M-2 / Step 2 hardcoded routes.
7. EscalationHistory append в helper происходит **до switch'а** на result.Action (verify через diff: append на `result.Action` valid value, чтобы `Result` field был корректен; не пустая строка от `result.Action == ""`).
8. **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS до PASS verdict (per memory rule `feedback_atomic_commits_per_story`).

## References

- [Source: docs/epics/epic-31-diagnostic-recovery-stories.md#Story 31-3] — canonical AC-1..AC-18 + Tasks T1..T11.
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md] — Final v3.4 design doc (Story 31-3 design, helper composition rules).
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md#v3.2 Patch summary] — CRITICAL #3 telemetry asymmetry (closes via stepName parameter + EscalationHistory append).
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md#v3.3 Patch summary] — NEW #2 EscalationStep field name fix (`Verdict` → `Result`); helper composition rules.
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md#v3.4 Patch summary] — MEDIUM #1 sentinel placement в helper'е.
- [Source: HEAD `29b1ac7`] — Story 31-1 final implementation (foundation для 31-3).
- [Source: docs/sprint-artifacts/31-1-reset-flag-recovery-counter.md] — Story 31-1 spec (round 5 final, validated). Reference для economic guard pattern, helper composition rules.
- [Source: docs/sprint-artifacts/30-1-sub-agent-prompts-external-references.md] — Pattern для story-spec структуры.
- [Source: runner/escalation.go:104-160] — escalationAction enum + EscalationStep struct + TaskEscalation struct.
- [Source: runner/escalation.go:486-521] — handleStuck body (M-2 fast path + Step 2 hardcoded + Step 1 logic).
- [Source: runner/escalation.go:611-682] — handleExhausted body (extract target).
- [Source: runner/escalation.go:583-589] — applyRecoveryReset (Story 31-1; для composition rules).
- [Source: runner/escalation.go:1293] — `taskEsc.WasRewritten = true` setter в handleRewrite.
- [Source: runner/escalation_test.go:1067-1192] — 6 existing TestHandleStuck_* tests.
- [Source: runner/escalation_test.go:2938-4033] — 4 existing TestHandleExhausted_* tests (regression target).
- [Source: runner/runner_test.go:9115-9432] — integration tests упоминающие `WasRewritten=true → handleEpicRegen`.
- [Source: .claude/rules/code-quality-patterns.md] — «Asymmetric telemetry on parallel code paths» (Story D.4 retro); helper composition; DRY constraints.
- [Source: .claude/rules/test-naming-structure.md] — Test<Type>_<Method>_<Scenario> convention.
- [Source: .claude/rules/test-assertions-base.md] — Symmetric pair assertions, table-driven tests, count assertions.
- [Source: CLAUDE.md#Architecture Rules] — Dependency direction, Config parsed once / passed by pointer.
- [Source: memory/feedback_atomic_commits_per_story.md] — Atomic commit per story; clean-checkout build verification.

### Prerequisites

- **Story 31-1 ОБЯЗАТЕЛЬНО merged** (HEAD `29b1ac7`) — economic guard pattern + applyRecoveryReset helper foundation.
- **Story 31-2 НЕ блокирует Story 31-3** — параллельная разработка разрешена (разные файлы: 31-3 → escalation.go runtime; 31-2 → diagnostic.md prompt + DiagnosticParams struct fields).

### Downstream impact

- **Story 31-2** populate'ит DiagnosticParams новыми полями (LastDiagnosticVerdict, LastDiagnosticReason, RecoveryAttempts, EscalationHistory, RecentCommits). Helper Story 31-3 имеет computed `lastVerdict` готов к use — Story 31-2 просто заменит `_ = lastVerdict` на `params.LastDiagnosticVerdict = lastVerdict`.
- **Story 31-4** model escalation использует helper Story 31-3 как точку injection model selection: `cfg.DiagnosticModelForAttempt(taskEsc.RecoveryAttempts)` будет вызван внутри helper'а (либо через extension в helper signature, либо через config-passed model в DiagnosticParams).

### Production code change estimate

| Файл | Изменения | Объём |
|---|---|---|
| `runner/escalation.go` | новый helper runDiagnosticAndRoute (+~80 строк) + handleExhausted shrink (-~60 строк) + handleStuck rewrite (-30 + ~50 = +20 строк net) + WasRewritten/ErrorInjectionRetries doc-comments | ~+40 net |
| `runner/escalation_test.go` | +9 новых тестов + 2-3 adaptation/rewrite + 1 deletion | ~+200 / -50 строк |
| `runner/runner_test.go` | adaptation 5 integration scenarios (mock RunDiagnostic injection) | ~+30 / -20 строк |

**Total estimate:** ~70 строк production net + ~200 строк tests net.
