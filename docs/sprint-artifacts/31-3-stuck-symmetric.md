# Story 31-3: STUCK path symmetric coverage

Status: drafted (round 2 — extends existing `callDiagnosticRouter`)

> **Note про итерации.** Round 1 spec (`c7853aa`) предлагал создать **новый** helper `runDiagnosticAndRoute` параллельно с existing `callDiagnosticRouter` (`escalation.go:819`) — DRY violation, асимметричный context (STUCK не получит `RecentFindings`). Validator round 1 вернул CHANGES-REQUIRED с 2 CRITICAL + 1 HIGH + 4 MEDIUM. Round 2 переписан per Variant b: **extend existing helper** — переименовать `callDiagnosticRouter` в `runDiagnosticAndRoute`, изменить return type на `(escalationAction, error)`, добавить telemetry append + sentinel placement в params + 6-verdict switch внутри. Все 4 caller'а (handleExhausted/handleSpinning/handleFilterToZero/handleStuck) рефакторятся.

## Story

Как пользователь Ralph, у которого задача застряла без commit'а (no-commit detected, не EXHAUSTED по attempts),
я хочу чтобы STUCK путь восстановления использовал тот же diagnostic-driven mechanism что и EXHAUSTED — через **extended** existing `callDiagnosticRouter` (переименованный в `runDiagnosticAndRoute`) с фактическим контекстом (включая `RecentFindings`) и economic budget guard из Story 31-1, а не hardcoded fast-paths (`if WasRewritten { handleEpicRegen }`),
чтобы STUCK recovery имела ту же сходимость, тот же context coverage, и symmetric telemetry (`EscalationHistory` append) что и EXHAUSTED/SPINNING/FILTER_TO_ZERO ветки.

## Контекст

### Триггер story (из Epic 31 Final v3.4)

Архитектурный недостаток №4: **STUCK path игнорирует диагностику**. Существующий `handleStuck` (`runner/escalation.go:491-521`) при `WasRewritten=true` через **M-2 fast path** уходит сразу в `handleEpicRegen` без `RunDiagnostic`. После Story 31-3 STUCK ветка работает symmetrically с EXHAUSTED/SPINNING/FILTER_TO_ZERO через **общий extended helper**.

### Существующая структура HEAD `29b1ac7` (prior art)

**Текущий `callDiagnosticRouter` (`runner/escalation.go:819-848`)** — thin wrapper над `RunDiagnostic`:

```go
func (r *Runner) callDiagnosticRouter(ctx context.Context, taskEsc *TaskEscalation) (*DiagnosticResult, error) {
    verifyOutput, verifyErr := RunVerifyCommand(ctx, r.Cfg)
    if verifyErr != nil {
        r.logger().Warn("[escalation] verify command error during diagnostic router", ...)
    }
    fileTree := getFileTree(ctx, r.Cfg.ProjectRoot)
    learnings := getLearningsContent(r.Cfg.ProjectRoot)
    var dirtyFiles string
    if dirty, dErr := r.Git.DirtyFiles(ctx); dErr == nil && len(dirty) > 0 {
        dirtyFiles = strings.Join(dirty, "\n")
    }
    recentFindings := r.readRecentFindings()  // <-- Important: STUCK path должен получить тоже
    params := DiagnosticParams{
        TaskText:       taskEsc.CurrentTaskText,
        VerifyOutput:   verifyOutput,
        Learnings:      learnings,
        FileTree:       fileTree,
        DirtyFiles:     dirtyFiles,
        RecentFindings: recentFindings,
    }
    diagFn := RunDiagnostic
    if r.RunDiagnosticFn != nil { diagFn = r.RunDiagnosticFn }
    return diagFn(ctx, r.Cfg, params)
}
```

**Текущие caller'ы (3 + handleExhausted с inline дубликатом):**

1. **`handleSpinning` (`escalation.go:709-742`):**
   ```go
   diag, err := r.callDiagnosticRouter(ctx, taskEsc)
   if err != nil {
       log.Warn("[escalation] diagnostic router failed, defaulting to decompose", ...)
       return r.handleDecompose(ctx, taskEsc)
   }
   log.Info("[escalation] spinning diagnostic", "action", diag.Action, ...)
   switch diag.Action {
   case "continue":
       if taskEsc.DiagnosticContinueCount >= 1 { ... return r.handleDecompose(ctx, taskEsc) }
       taskEsc.DiagnosticContinueCount++
       return escalationRetry, nil
   case "rewrite":      return r.handleRewrite(ctx, taskEsc)
   case "prerequisite": return r.handleEpicRegen(ctx, taskEsc)
   case "decompose":    return r.handleDecompose(ctx, taskEsc)
   case "epic_regen":   return r.handleEpicRegen(ctx, taskEsc)
   case "smoke_test":   return r.handleSmokeTest(ctx, taskEsc)
   default:             return r.handleDecompose(ctx, taskEsc)
   }
   ```

2. **`handleFilterToZero` (`escalation.go:771-807`)** — особая сигнатура `(escalationAction, *DiagnosticResult, error)` потому что **caller** (Execute loop на `runner.go:2536, 2918`) использует `ftzDiag.Reason` для `EscalationHistory` append на caller side с `StepName: "FILTER_TO_ZERO" / "HIGH_FILL_PCT"`. Default case — `escalationHalt` (не `handleDecompose` как в spinning).

3. **`handleExhausted` (`escalation.go:611-682`)** — **inline дубликат** gather-context + RunDiagnostic (НЕ использует `callDiagnosticRouter`). Story 31-1 добавил economic guard в начале функции (`:614-624`), inline body не был рефакторен. **Это DRY violation замеченный validator round 1 R6** — `handleExhausted` пропускает `RecentFindings` (которые `callDiagnosticRouter` возвращает).

4. **`handleStuck` (`escalation.go:491-521`)** — **НЕ вызывает диагностику вообще.** M-2 fast path + Step 2 hardcoded + Step 1 (error injection).

**Caller-side EscalationHistory append (telemetry asymmetry pre-31-3):**
- `handleSpinning`/`handleExhausted` — **НЕ append'ят** EscalationHistory entry для diagnostic вызова.
- `handleFilterToZero` caller (`runner.go:2526-2530, 2904-2908`) — append'ит entry с `StepName: "FILTER_TO_ZERO"` / `"HIGH_FILL_PCT"`.

**Это retro Story D.4 «Asymmetric telemetry on parallel code paths»** — Story 31-3 закрывает gap by-construction через `stepName` параметр в helper'е.

### Что меняется в Story 31-3

1. **Rename + signature change** существующего `callDiagnosticRouter` → `runDiagnosticAndRoute`:
   - Add `stepName string` parameter.
   - Return type `*DiagnosticResult, error` → `(escalationAction, error)`.
   - Internal 6-verdict switch (extracted из handleSpinning).
   - Telemetry-symmetric `EscalationHistory` append с `StepName: stepName, Action: "diagnostic", Result: result.Action`.
   - Sentinel `<unknown>` placement в `params.LastDiagnosticVerdict` для `IsEscalatedTier && empty verdict`.

2. **`DiagnosticParams` struct extension (`escalation.go:339`)** — 2 новых поля:
   ```go
   LastDiagnosticVerdict string  // Story 31-3 AC-1.5: sentinel-protected; Story 31-2 will populate
   IsEscalatedTier       bool    // Story 31-3 AC-1.5: RecoveryAttempts >= 1; Story 31-4 reads
   ```

3. **`handleExhausted` rewrite** — economic guard (Story 31-1 retained) + delegate в `runDiagnosticAndRoute(ctx, taskEsc, "EXHAUSTED_DIAGNOSTIC")`. Inline gather+switch удалён (~70 строк → ~10).

4. **`handleStuck` rewrite** — economic guard + Step 1 (error injection при `ErrorInjectionRetries < 1`) + delegate в `runDiagnosticAndRoute(ctx, taskEsc, "STUCK_DIAGNOSTIC")`. Удаляются M-2 fast path + Step 2 hardcoded.

5. **`handleSpinning` rewrite** — заменить router-call+switch на `runDiagnosticAndRoute(ctx, taskEsc, "SPINNING_DIAGNOSTIC")`. Body shrinks с ~33 до ~5 строк.

6. **`handleFilterToZero` особый case:**
   - **Вариант A (preferred):** оставить отдельный helper `callDiagnosticRouter` для FTZ specifically — он возвращает `*DiagnosticResult` нужный caller'у на runner.go для `ftzDiag.Reason` в EscalationHistory append. Тогда `runDiagnosticAndRoute` — для 3 caller'ов (EXHAUSTED/STUCK/SPINNING), а FTZ продолжает использовать lighter `callDiagnosticRouter`.
   - **Вариант B:** переделать `handleFilterToZero` сигнатуру на `(escalationAction, error)` + переписать caller logic чтобы EscalationHistory append'илась в helper, не в runner.go callsite. Полный refactor 2 callsite'ов в runner.go — out of Story 31-3 scope.
   - **Drafter recommends Variant A.** FTZ EscalationHistory append с custom StepName (`"FILTER_TO_ZERO"`/`"HIGH_FILL_PCT"`) делается на caller side в runner.go и зависит от FTZ-specific verdict variable (`reason`). Story 31-3 не должен ломать существующую FTZ telemetry semantic. `callDiagnosticRouter` остаётся как backing function для FTZ, но new `runDiagnosticAndRoute` использует его внутри (либо inline gather-context).

7. **`WasRewritten` field** — остаётся (informational + setter в handleRewrite сохраняется); routing на нём убран в handleStuck.

8. **`ErrorInjectionRetries` lifecycle** preserved.

## Acceptance Criteria

### Helper rename + extension (AC-1, AC-1.5, AC-1.6)

**AC-1 (extend существующего helper):** Существующая функция `callDiagnosticRouter` (`runner/escalation.go:819-848`) переименовывается в **`runDiagnosticAndRoute`**, расширяется параметром `stepName string` и обновлённой signature `(escalationAction, error)`:

```go
// runDiagnosticAndRoute is the unified diagnostic-driven recovery router (Story 31-3).
// Replaces and extends pre-31-3 callDiagnosticRouter (escalation.go:819) which only
// gathered context and returned *DiagnosticResult — now it also performs the
// 6-verdict switch and returns the resolved escalationAction.
//
// stepName identifies the calling path for EscalationHistory telemetry — must be
// one of: "EXHAUSTED_DIAGNOSTIC", "STUCK_DIAGNOSTIC", "SPINNING_DIAGNOSTIC".
// (FILTER_TO_ZERO continues to use the FTZ-specific path because EscalationHistory
// append happens on the runner.go caller side with FTZ-specific verdict logging.)
//
// Behavior:
//  1. Gather context (verify_output, file_tree, learnings, dirty_files,
//     recent_findings) — same as pre-31-3 callDiagnosticRouter.
//  2. Compute IsEscalatedTier = (RecoveryAttempts >= 1) and apply sentinel
//     <unknown> on params.LastDiagnosticVerdict when IsEscalatedTier && empty.
//     Sentinel placement here (not in caller handlers) ensures symmetric
//     protection for ALL three calling paths (AC-1.5 / MEDIUM #1 v3.4 fix).
//  3. Call RunDiagnostic (or r.RunDiagnosticFn injected mock).
//  4. Append EscalationStep{StepName: stepName, Action: "diagnostic", Result: ...}
//     to taskEsc.EscalationHistory — telemetry-symmetric for all callers
//     (CRITICAL #3 v3.2 fix; closes retro Story D.4 «Asymmetric telemetry on
//     parallel code paths»). On RunDiagnostic error: append with Result: "error".
//  5. Switch on result.Action — same 6-verdict rubric as pre-31-3 handleSpinning
//     (continue/rewrite/prerequisite/decompose/epic_regen/smoke_test). M-1
//     invariant preserved: continue with DiagnosticContinueCount >= 1 → fall
//     through to handleDecompose.
//  6. RunDiagnostic error or unknown verdict → handleDecompose (AC-D3.3 fallback).
//
// NOTE (helper composition, NEW #6 v3.3): runDiagnosticAndRoute does NOT call
// applyRecoveryReset. Counter-increment happens in Execute loop callsite via
// applyRecoveryReset AFTER this helper's caller (handleExhausted/handleStuck/
// handleSpinning) returns the recovery action.
//
// Covered by TestRunDiagnosticAndRoute_AllSixVerdicts,
// TestRunDiagnosticAndRoute_AppendEscalationHistory_*Path,
// TestRunDiagnosticAndRoute_EmptyLastVerdict_StuckPath_AppliesSentinel.
func (r *Runner) runDiagnosticAndRoute(ctx context.Context, taskEsc *TaskEscalation, stepName string) (escalationAction, error) {
    log := r.logger()

    // Gather context (preserved from pre-31-3 callDiagnosticRouter).
    verifyOutput, verifyErr := RunVerifyCommand(ctx, r.Cfg)
    if verifyErr != nil {
        log.Warn("[escalation] verify command error during diagnostic router", "error", verifyErr.Error())
    }
    fileTree := getFileTree(ctx, r.Cfg.ProjectRoot)
    learnings := getLearningsContent(r.Cfg.ProjectRoot)

    var dirtyFiles string
    if dirty, dErr := r.Git.DirtyFiles(ctx); dErr == nil && len(dirty) > 0 {
        dirtyFiles = strings.Join(dirty, "\n")
    }

    recentFindings := r.readRecentFindings()

    // Story 31-3 AC-1.5: sentinel <unknown> for empty verdict on EscalatedTier.
    isEscalatedTier := taskEsc.RecoveryAttempts >= 1
    lastVerdict := taskEsc.LastDiagnosticVerdict
    if isEscalatedTier && lastVerdict == "" {
        lastVerdict = "<unknown>"
    }

    params := DiagnosticParams{
        TaskText:              taskEsc.CurrentTaskText,
        VerifyOutput:          verifyOutput,
        Learnings:             learnings,
        FileTree:              fileTree,
        DirtyFiles:            dirtyFiles,
        RecentFindings:        recentFindings,
        LastDiagnosticVerdict: lastVerdict,        // Story 31-3 AC-1.5
        IsEscalatedTier:       isEscalatedTier,    // Story 31-3 AC-1.5
    }

    diagFn := RunDiagnostic
    if r.RunDiagnosticFn != nil {
        diagFn = r.RunDiagnosticFn
    }
    result, diagErr := diagFn(ctx, r.Cfg, params)
    if diagErr != nil {
        // Story 31-3 (operational extension of Epic AC-15): telemetry-symmetric
        // EscalationHistory append even on error path so post-mortem analysis
        // sees that diagnostic was attempted and failed.
        taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
            StepName: stepName,
            Action:   "diagnostic",
            Result:   "error",
        })
        log.Warn("[escalation] diagnostic failed, defaulting to decompose",
            "step", stepName, "error", diagErr.Error())
        return r.handleDecompose(ctx, taskEsc)
    }

    log.Info("[escalation] diagnostic", "step", stepName, "action", result.Action, "reason", result.Reason)

    // Story 31-3 AC-11/AC-12: telemetry-symmetric append (CRITICAL #3 v3.2 fix).
    taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
        StepName: stepName,
        Action:   "diagnostic",
        Result:   result.Action,
    })

    switch result.Action {
    case "continue":
        if taskEsc.DiagnosticContinueCount >= 1 {
            log.Warn("[escalation] continue limit reached, forcing decompose", "step", stepName)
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

**`callDiagnosticRouter` функция:** существующая старая функция **остаётся для FTZ caller** (Variant A). Renaming целевой функции в `runDiagnosticAndRoute` фактически создаёт новую implementation; старый `callDiagnosticRouter` body **сохраняется** под прежним именем для use'а из `handleFilterToZero`. Это compromise — позволяет не ломать FTZ EscalationHistory caller-side append. Drafter рекомендует developer'у **зафиксировать в коде doc-comment** на `callDiagnosticRouter` что это «FTZ-specific lite version; primary path использует runDiagnosticAndRoute».

**AC-1.5 (sentinel placement в params):** В helper'е `runDiagnosticAndRoute` **до** вызова `RunDiagnostic`:
```go
isEscalatedTier := taskEsc.RecoveryAttempts >= 1
lastVerdict := taskEsc.LastDiagnosticVerdict
if isEscalatedTier && lastVerdict == "" {
    lastVerdict = "<unknown>"
}
params := DiagnosticParams{
    ...
    LastDiagnosticVerdict: lastVerdict,
    IsEscalatedTier:       isEscalatedTier,
}
```

`DiagnosticParams` struct (`escalation.go:339`) расширяется:
```go
LastDiagnosticVerdict string // Story 31-3: sentinel-protected previous verdict; Story 31-2 reads in prompt
IsEscalatedTier       bool   // Story 31-3: RecoveryAttempts >= 1; Story 31-4 reads for tier section
```

**AC-1.6:** `TestRunDiagnosticAndRoute_EmptyLastVerdict_StuckPath_AppliesSentinel` — `taskEsc.RecoveryAttempts=1, LastDiagnosticVerdict=""`, helper вызван с `stepName="STUCK_DIAGNOSTIC"`. Spy на `r.RunDiagnosticFn` capture'ит `params` argument. Verify:
- `params.LastDiagnosticVerdict == "<unknown>"`
- `params.IsEscalatedTier == true`

Symmetric assertion в EXHAUSTED path для AC coverage:
- `TestRunDiagnosticAndRoute_EmptyLastVerdict_ExhaustedPath_AppliesSentinel` — analogous, `stepName="EXHAUSTED_DIAGNOSTIC"`.
- Negative case `TestRunDiagnosticAndRoute_FirstCall_NoSentinel` — `RecoveryAttempts=0, LastDiagnosticVerdict=""` → `params.LastDiagnosticVerdict == ""`, `params.IsEscalatedTier == false`. (Symmetric coverage защищает invariant что sentinel НЕ применяется на первом call'е.)

### Caller refactoring (AC-2, AC-2.5, AC-2.6, AC-3)

**AC-2 (handleExhausted rewrite):** `runner/escalation.go:611-682` body переписан:
```go
func (r *Runner) handleExhausted(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    log := r.logger()

    // Story 31-1: economic-budget guard (RETAINED in handleExhausted).
    if r.Cfg.MaxRecoveryAttempts > 0 && taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
        log.Warn("[escalation] max recovery attempts reached, halting for human review",
            "attempts", fmt.Sprintf("%d", taskEsc.RecoveryAttempts),
            "last_verdict", taskEsc.LastDiagnosticVerdict,
        )
        return escalationHalt, nil
    }

    // Story 31-3: delegate to extended helper (DRY-fix; gains RecentFindings).
    return r.runDiagnosticAndRoute(ctx, taskEsc, "EXHAUSTED_DIAGNOSTIC")
}
```
Body shrinks с ~70 до ~12 строк. **Side effect:** EXHAUSTED path теперь получает `RecentFindings` — pre-31-3 inline body НЕ читал `review-findings.md` (это closure validator R6 «асимметрия context coverage»).

**AC-2.5 (handleSpinning rewrite):** `runner/escalation.go:709-742` body переписан:
```go
func (r *Runner) handleSpinning(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    return r.runDiagnosticAndRoute(ctx, taskEsc, "SPINNING_DIAGNOSTIC")
}
```
Body shrinks с ~33 строк до ~3. Doc-comment обновлён для отражения delegation. **Behavior preserved:** все 6 verdict cases + default → handleDecompose + continue limit M-1 invariant — все теперь в helper'е.

**AC-2.6 (handleFilterToZero unchanged signature, internal call updated):** `runner/escalation.go:771-807` `handleFilterToZero` сохраняет особую signature `(escalationAction, *DiagnosticResult, error)` — caller (`runner.go:2526, 2904`) использует `*DiagnosticResult` для FTZ-specific EscalationHistory append на caller side. **Внутри `handleFilterToZero` сохраняется вызов** старого `callDiagnosticRouter` (который остаётся как FTZ-specific helper). Story 31-3 НЕ ломает FTZ-specific telemetry pattern. Doc-comment на `handleFilterToZero` упоминает что это **намеренное** исключение из общего helper pattern.

**AC-3 (handleStuck rewrite):** `runner/escalation.go:491-521` body переписан:
```go
// handleStuck processes a stuck task (no progress detected).
// Story 31-3: STUCK path now uses diagnostic-driven recovery symmetrically with
// EXHAUSTED/SPINNING via runDiagnosticAndRoute helper. Old M-2 fast path
// (WasRewritten → handleEpicRegen) and Step 2 hardcoded escalation
// (ErrorInjectionRetries >= 2 → handleRewrite) are removed.
//
// Flow:
//  1. Economic-budget guard (symmetric с handleExhausted).
//  2. Step 1 (error injection): only on first stuck occurrence.
//  3. After Step 1: delegate to runDiagnosticAndRoute("STUCK_DIAGNOSTIC").
//
// WasRewritten field is no longer used for routing decisions; setter in
// handleRewrite (escalation.go:1293) preserved for informational logging.
func (r *Runner) handleStuck(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    log := r.logger()

    // Story 31-3: economic-budget guard (symmetric с handleExhausted Story 31-1).
    if r.Cfg.MaxRecoveryAttempts > 0 && taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
        log.Warn("[escalation] max recovery attempts reached in STUCK path, halting",
            "attempts", fmt.Sprintf("%d", taskEsc.RecoveryAttempts),
            "last_verdict", taskEsc.LastDiagnosticVerdict,
        )
        return escalationHalt, nil
    }

    // Story 31-3: Step 1 (error injection) — only on first stuck occurrence.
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

    // Story 31-3: delegate to diagnostic-driven routing (symmetric EXHAUSTED/SPINNING).
    return r.runDiagnosticAndRoute(ctx, taskEsc, "STUCK_DIAGNOSTIC")
}
```

### Удаление obsolete logic (AC-4, AC-5)

**AC-4 (M-2 fast path removed):** `runner/escalation.go:493-495` (`if taskEsc.WasRewritten { return r.handleEpicRegen(...) }`) **удалён**. Verify: `grep -c "if taskEsc.WasRewritten" runner/escalation.go` → **0**.

**AC-5 (Step 2 hardcoded removed):** `runner/escalation.go:498-500` (`if taskEsc.ErrorInjectionRetries >= 2 { return r.handleRewrite(...) }`) **удалён**. Verify: `grep -c "ErrorInjectionRetries >= 2" runner/escalation.go` → **0**.

### Field semantics preservation (AC-6, AC-7)

**AC-6 (WasRewritten doc-comment update):** `runner/escalation.go:142-160` `TaskEscalation` struct — обновить doc-comment на `WasRewritten` поле:
```go
// WasRewritten — informational flag, set after handleRewrite succeeds
// (escalation.go:1293). Preserved on the struct for EscalationHistory
// post-mortem analysis. Story 31-3: NOT used for routing — was M-2 fast-path
// trigger in handleStuck before; that fast path is removed.
WasRewritten bool `json:"was_rewritten"`
```
Setter (`escalation.go:1293`) и crash-recovery (`runner.go:1566`) сохраняются unchanged.

**AC-7 (ErrorInjectionRetries doc-comment):** `runner/escalation.go:142-160` — doc-comment расширен:
```go
// ErrorInjectionRetries — per-task accumulator of stuck-detection error
// injections. Incremented by handleStuck Step 1; NOT reset by
// applyRecoveryReset (counter persists across rewrite/epic_regen recovery
// actions, mirroring pre-Story-31-1 semantics).
ErrorInjectionRetries int `json:"error_injection_retries"`
```

### handleStuck callsite tests (AC-8, AC-9, AC-10)

**AC-8 (`TestHandleStuck_AfterErrorInjection_CallsDiagnostic`):** `taskEsc.ErrorInjectionRetries = 1, RecoveryAttempts = 0`. Mock `r.RunDiagnosticFn` returns `DiagnosticResult{Action: "rewrite"}`. После `handleStuck`:
- diagFn called exactly once (`callCount == 1`).
- Returned action == то что возвращает `r.handleRewrite` (mock injection или default behavior).
- `taskEsc.EscalationHistory` содержит entry `{StepName: "STUCK_DIAGNOSTIC", Action: "diagnostic", Result: "rewrite"}`.

**AC-9 (`TestHandleStuck_NoMoreFastPathBypass`):** `taskEsc.WasRewritten = true, ErrorInjectionRetries = 1, RecoveryAttempts = 0`. После `handleStuck`:
- `r.RunDiagnosticFn` called (counter == 1) — диагностика прошла.
- `taskEsc.EscalationHistory` содержит entry `{StepName: "STUCK_DIAGNOSTIC", ...}`.
- `WasRewritten=true` НЕ короткозамыкает на `handleEpicRegen` (старое поведение M-2 fast path удалено).

**AC-10 (`TestHandleStuck_MaxRecoveryReached_ReturnsHalt`):** `taskEsc.RecoveryAttempts = 3, r.Cfg.MaxRecoveryAttempts = 3`. После `handleStuck`:
- Returned action == `escalationHalt`.
- Mock `r.RunDiagnosticFn` НЕ вызвана (`callCount == 0`).
- `taskEsc.EscalationHistory` НЕ дополнена (guard срабатывает до helper'а).

### Helper unit tests (AC-11..AC-15)

**AC-11 (telemetry symmetry, EXHAUSTED path, CRITICAL #3 v3.2):** `TestRunDiagnosticAndRoute_AppendEscalationHistory_ExhaustedPath` — helper вызван с `stepName="EXHAUSTED_DIAGNOSTIC"`, mock RunDiagnostic returns `Action: "rewrite"`. После вызова `taskEsc.EscalationHistory` содержит ровно одну новую entry `{StepName: "EXHAUSTED_DIAGNOSTIC", Action: "diagnostic", Result: "rewrite"}`.

**AC-12 (telemetry symmetry, STUCK path):** `TestRunDiagnosticAndRoute_AppendEscalationHistory_StuckPath` — symmetric с AC-11, `stepName="STUCK_DIAGNOSTIC"`.

**AC-12.5 (telemetry symmetry, SPINNING path):** `TestRunDiagnosticAndRoute_AppendEscalationHistory_SpinningPath` — `stepName="SPINNING_DIAGNOSTIC"`. Closes telemetry asymmetry для всех **трёх** caller'ов helper'а (FTZ — отдельно, см. AC-2.6).

**AC-13 (`TestRunDiagnosticAndRoute_AllSixVerdicts`):** Табличный для 6 verdict'ов:

| Verdict | Expected behavior |
|---|---|
| `continue` (DiagnosticContinueCount=0) | counter++, return `escalationRetry` |
| `rewrite` | через `r.handleRewrite` |
| `prerequisite` | через `r.handleEpicRegen` |
| `decompose` | через `r.handleDecompose` |
| `epic_regen` | через `r.handleEpicRegen` |
| `smoke_test` | через `r.handleSmokeTest` |

Mock injection через `r.HandleRewriteFn`/etc. если существует, иначе через `testutil.SetupMockClaude`.

**AC-14 (M-1 invariant):** `TestRunDiagnosticAndRoute_ContinueLimitReached_ForcesDecompose` — `DiagnosticContinueCount = 1`, mock returns `Action: "continue"`. После helper:
- counter НЕ инкрементирован (already at limit).
- Returned action == то что возвращает `r.handleDecompose` (default `escalationRetry` после InsertSubtasks).

**AC-15 (`TestRunDiagnosticAndRoute_DiagnosticError_DefaultsDecompose`):** Mock `r.RunDiagnosticFn` returns `error`. После helper:
- Returned action — то что возвращает `r.handleDecompose`.
- `taskEsc.EscalationHistory` содержит entry `{StepName: <stepName>, Action: "diagnostic", Result: "error"}` (operational extension Story 31-3 — see Dev Notes).
- log Warn message содержит `diagnostic failed, defaulting to decompose`.

### Sentinel coverage (AC-1.6 повторно с symmetric pair)

Detailed выше в AC-1.5 / AC-1.6 секции. Тесты:
- `TestRunDiagnosticAndRoute_EmptyLastVerdict_StuckPath_AppliesSentinel` (AC-1.6 STUCK).
- `TestRunDiagnosticAndRoute_EmptyLastVerdict_ExhaustedPath_AppliesSentinel` (AC-1.6 EXHAUSTED — symmetric).
- `TestRunDiagnosticAndRoute_FirstCall_NoSentinel` (negative — `RecoveryAttempts=0` → no sentinel).

### Regression / build (AC-16..AC-18)

**AC-16 (handleExhausted regression):** Все existing `TestHandleExhausted_*` тесты PASS либо адаптированы:
- `TestHandleExhausted_Scenarios` (`escalation_test.go:2938`) — adaptation возможно нужна (now via helper; mock RunDiagnostic injection same).
- `TestHandleExhausted_NoVerifyCommand` (`:3104`) — PASS (verify_output empty path сохранён в helper).
- `TestHandleExhausted_MaxRecoveryAttemptsReached_ReturnsHalt` (`:3779`) — PASS (Story 31-1 economic guard остаётся в `handleExhausted`).
- `TestHandleExhausted_DirtyFilesPassedToParams` (`:4033`) — adaptation: now params populate'ятся в helper, не в handleExhausted body.

**AC-16.5 (handleSpinning regression):** Все existing `TestRunner_HandleSpinning_*` тесты PASS либо адаптированы:
- `TestRunner_HandleSpinning_DiagnosticRouting` (`:1537`) — adaptation: now через helper; mock injection same через `r.RunDiagnosticFn`.
- `TestRunner_HandleSpinning_DiagnosticContinue_LimitReached` (`:1658`) — PASS либо adapted (M-1 invariant теперь в helper'е).
- `TestRunner_HandleSpinning_DiagnosticErrorDefaultsToDecompose` (`:1972`) — adaptation: error path теперь через helper; behavior identical.

**AC-17 (handleStuck regression with adaptation):** Existing 6 `TestHandleStuck_*` тестов:
- `TestHandleStuck_InjectsVerifyOutput` (`:1067`) — PASS unchanged (Step 1 path сохранён).
- `TestHandleStuck_RetriesIncrement` (`:1092`) — PASS unchanged.
- `TestHandleStuck_EscalatesToRewrite` (`:1112`) — **REWRITE**: новая семантика — диагностика после Step 1; mock `r.RunDiagnosticFn` returns `Action: "rewrite"` → handler invoked through diagnostic.
- `TestHandleStuck_M2FastPath` (`:1141`) — **INVERT/DELETE**: M-2 fast path удалён. Вариант (a) удалить тест, (b) переименовать на `TestHandleStuck_NoMoreM2FastPath` с инвертированным assert (verify diag IS called when WasRewritten=true).
- `TestHandleStuck_EmptyVerifyCommand` (`:1172`) — PASS unchanged (Step 1 generic feedback).
- `TestHandleStuck_M2BeforeRetryCheck` (`:1192`) — **DELETE** (оба механизма удалены).

**AC-17.5 (handleFilterToZero regression):** All 4 existing `TestHandleFilterToZero_*` тестов в `runner/filter_to_zero_test.go` PASS **unchanged** — Story 31-3 Variant A не трогает `handleFilterToZero` body, использующий старый `callDiagnosticRouter`.

**AC-17.6 (runner.go integration regression):** `runner_test.go:9115, 9167, 9253, 9350, 9432` — 5 integration tests упоминающие `WasRewritten=true → handleEpicRegen`. Adaptation: добавить `r.RunDiagnosticFn` mock injection в setup. Конкретные patches на усмотрение developer'а.

**AC-18 (build/test green):** `go build ./...`, `go vet ./...`, `go test ./... -count=1` — все 8+ пакетов PASS.

## Tasks / Subtasks

- [ ] **T1 (read prior art):** Прочитать целиком:
  - `runner/escalation.go:339-346` — `DiagnosticParams` struct (target для extension).
  - `runner/escalation.go:486-521` — `handleStuck` body (M-2 + Step 2 + Step 1).
  - `runner/escalation.go:611-682` — `handleExhausted` body (inline дубликат gather+switch; rewrite target).
  - `runner/escalation.go:709-742` — `handleSpinning` body (caller of callDiagnosticRouter; rewrite target).
  - `runner/escalation.go:771-807` — `handleFilterToZero` body (caller of callDiagnosticRouter; **сохраняется** unchanged).
  - `runner/escalation.go:819-848` — `callDiagnosticRouter` body (rename + extend target).
  - `runner/escalation.go:142-160` — `TaskEscalation` struct (WasRewritten/ErrorInjectionRetries doc-comments).
  - `runner/escalation.go:583-589` — `applyRecoveryReset` (composition rules reference).
  - `runner/escalation.go:1293` — `WasRewritten = true` setter в handleRewrite (продолжает работать).
  - `runner/runner.go:2536, 2918` — FTZ caller'ы использующие `ftzDiag.Reason` для EscalationHistory append.
  - `runner/runner.go:9115-9432` — integration tests упоминающие `WasRewritten=true → handleEpicRegen`.

- [ ] **T2 (DiagnosticParams extension):** Расширить `runner/escalation.go:339` `DiagnosticParams` struct двумя новыми полями (`LastDiagnosticVerdict string`, `IsEscalatedTier bool`). Doc-comments на каждое поле упоминают Story 31-3 + downstream consumers (Story 31-2 reads LastDiagnosticVerdict в prompt; Story 31-4 reads IsEscalatedTier для tier section).

- [ ] **T3 (rename + extend callDiagnosticRouter → runDiagnosticAndRoute):** Реализовать новую signature `func (r *Runner) runDiagnosticAndRoute(ctx, taskEsc, stepName) (escalationAction, error)` в `runner/escalation.go` (на место `callDiagnosticRouter:819` либо рядом). Body согласно AC-1: gather context (preserved), sentinel placement (AC-1.5), RunDiagnostic call, telemetry append, 6-verdict switch. Doc-comment согласно AC-1 spec'у.

- [ ] **T4 (preserve callDiagnosticRouter for FTZ):** Существующая `callDiagnosticRouter` функция **сохраняется** под прежним именем как FTZ-specific helper (Variant A). Drafter рекомендует обновить doc-comment явно: «FTZ-specific lite version; primary diagnostic-driven path использует runDiagnosticAndRoute». Если developer выберет Variant B (полная унификация — out of recommended scope), нужен полный refactor `handleFilterToZero` + 2 callsite'а в runner.go.

- [ ] **T5 (handleExhausted rewrite):** Переписать `runner/escalation.go:611-682` `handleExhausted` body (AC-2): economic guard (Story 31-1 retained) + delegate `runDiagnosticAndRoute(ctx, taskEsc, "EXHAUSTED_DIAGNOSTIC")`. Doc-comment обновлён.

- [ ] **T6 (handleSpinning rewrite):** Переписать `runner/escalation.go:709-742` `handleSpinning` body (AC-2.5): single-line delegate `return r.runDiagnosticAndRoute(ctx, taskEsc, "SPINNING_DIAGNOSTIC")`. Doc-comment обновлён.

- [ ] **T7 (handleStuck rewrite):** Переписать `runner/escalation.go:486-521` `handleStuck` body (AC-3) — economic guard + Step 1 при `ErrorInjectionRetries < 1` + delegate `runDiagnosticAndRoute(ctx, taskEsc, "STUCK_DIAGNOSTIC")`. Удалить M-2 fast path (AC-4). Удалить Step 2 hardcoded (AC-5). Doc-comment согласно AC-3.

- [ ] **T8 (WasRewritten + ErrorInjectionRetries doc-comments):** Обновить `runner/escalation.go:142-160` doc-comments на оба поля (AC-6, AC-7). Verify setter в `handleRewrite:1293` и crash-recovery в `runner.go:1566` не трогаются.

- [ ] **T9 (helper unit tests AC-1.6, AC-11..AC-15):** Реализовать ~7 тестов:
  - `TestRunDiagnosticAndRoute_EmptyLastVerdict_StuckPath_AppliesSentinel` (AC-1.6 STUCK).
  - `TestRunDiagnosticAndRoute_EmptyLastVerdict_ExhaustedPath_AppliesSentinel` (AC-1.6 EXHAUSTED).
  - `TestRunDiagnosticAndRoute_FirstCall_NoSentinel` (AC-1.6 negative — RecoveryAttempts=0).
  - `TestRunDiagnosticAndRoute_AppendEscalationHistory_ExhaustedPath` (AC-11).
  - `TestRunDiagnosticAndRoute_AppendEscalationHistory_StuckPath` (AC-12).
  - `TestRunDiagnosticAndRoute_AppendEscalationHistory_SpinningPath` (AC-12.5).
  - `TestRunDiagnosticAndRoute_AllSixVerdicts` (AC-13, табличный).
  - `TestRunDiagnosticAndRoute_ContinueLimitReached_ForcesDecompose` (AC-14).
  - `TestRunDiagnosticAndRoute_DiagnosticError_DefaultsDecompose` (AC-15, with operational telemetry append).

- [ ] **T10 (handleStuck callsite tests AC-8..AC-10):** 3 теста:
  - `TestHandleStuck_AfterErrorInjection_CallsDiagnostic` (AC-8).
  - `TestHandleStuck_NoMoreFastPathBypass` (AC-9).
  - `TestHandleStuck_MaxRecoveryReached_ReturnsHalt` (AC-10).

- [ ] **T11 (regression existing tests AC-16, AC-16.5, AC-17, AC-17.5, AC-17.6):**
  - 4 `TestHandleExhausted_*` — adapt 2 (Scenarios, DirtyFilesPassedToParams), 2 PASS unchanged.
  - 3 `TestRunner_HandleSpinning_*` — adapt все (now via helper).
  - 6 `TestHandleStuck_*` — 3 PASS unchanged, 1 rewrite, 2 invert/delete.
  - 4 `TestHandleFilterToZero_*` PASS unchanged.
  - 5 runner_test.go integration scenarios adapt (mock RunDiagnostic injection).

- [ ] **T12 (toolchain green AC-18):** `go build/vet/test ./... -count=1` — все 8+ пакетов PASS. Финальный grep audit:
  - `grep -c "runDiagnosticAndRoute" runner/escalation.go` → **≥4** (declaration + handleExhausted + handleStuck + handleSpinning callsite).
  - `grep -c "callDiagnosticRouter" runner/escalation.go` → **≥2** (declaration + handleFilterToZero callsite — сохраняется).
  - `grep -c "EXHAUSTED_DIAGNOSTIC" runner/escalation.go` → **≥1**.
  - `grep -c "STUCK_DIAGNOSTIC" runner/escalation.go` → **≥1**.
  - `grep -c "SPINNING_DIAGNOSTIC" runner/escalation.go` → **≥1**.
  - `grep -c "if taskEsc.WasRewritten" runner/escalation.go` → **0** (M-2 fast path удалён).
  - `grep -c "ErrorInjectionRetries >= 2" runner/escalation.go` → **0** (Step 2 hardcoded удалён).
  - `grep -c "WasRewritten" runner/escalation.go` → **≥3** (struct field + handleRewrite setter + doc-comment).
  - `grep -c "LastDiagnosticVerdict" runner/escalation.go` → **≥3** (struct field + DiagnosticParams field + helper sentinel logic).
  - `grep -c "IsEscalatedTier" runner/escalation.go` → **≥2** (struct field + helper logic).

## Dev Notes

### Why extend existing `callDiagnosticRouter` instead of creating new helper

Validator round 1 R1: создание parallel `runDiagnosticAndRoute` рядом с existing `callDiagnosticRouter` нарушало бы DRY и привело к асимметрии context coverage (STUCK не получит `RecentFindings` который router читает из `review-findings.md`). Round 2 решение — extend existing:
1. **Single source of truth** для gather context.
2. **All EXHAUSTED/SPINNING/STUCK callers** automatically получают `RecentFindings` (closure validator R6).
3. **Telemetry symmetry by construction** через `stepName` parameter — невозможно забыть append на одном из 3 путей.
4. **FTZ остаётся отдельным callsite'ом** — Variant A — потому что caller-side append использует `ftzDiag.Reason` через специфическую signature `(action, *DiagnosticResult, error)`. Полная унификация FTZ — out of Story 31-3 scope (потребовала бы 2 callsite changes в runner.go).

### Sentinel placement в params, не в local var

Round 1 spec имел `_ = lastVerdict` placeholder dead variable — нарушал code-quality-patterns.md «Dead variables with misleading discard». Round 2: sentinel применяется напрямую к `params.LastDiagnosticVerdict` через extension `DiagnosticParams` struct. Это:
1. Тестируемо через spy на `RunDiagnostic` argument (AC-1.6 verify'ит params field).
2. Готово к use в Story 31-2 (prompt section render) и Story 31-4 (tier section render) без дополнительных изменений.
3. Не имеет dead variables.

Sentinel **не применяется** на первом call'е (`RecoveryAttempts=0` → `IsEscalatedTier=false`):
- 1-й исчерпание: `params.LastDiagnosticVerdict=""`, `IsEscalatedTier=false`. Story 31-2 prompt section gated by `HasPreviousVerdict` (false) → не рендерится. **Корректно.**
- 2-й исчерпание (после rewrite): `RecoveryAttempts=1`, `LastDiagnosticVerdict="rewrite"`. `IsEscalatedTier=true`, sentinel НЕ применяется (verdict непустой). **Корректно.**
- Edge case (STUCK после crash-recovery когда LastDiagnosticVerdict было потеряно): `RecoveryAttempts=1`, `LastDiagnosticVerdict=""`. `IsEscalatedTier=true`, **sentinel применяется** → `params.LastDiagnosticVerdict="<unknown>"`. **Корректно** — защита от render с empty placeholder'ом.

### Operational extension (Story 31-3, не Epic AC)

Epic AC-15 specifies «RunDiagnostic error → defaults to handleDecompose». Story 31-3 расширяет: **дополнительно append'ит** `EscalationStep{Result: "error"}` для post-mortem analysis. Это reasonable operational improvement (без append'а нельзя различить «диагностика не вызывалась» от «диагностика упала»). Зафиксировано как Story 31-3 deliberate extension; AC-15 test verify'ит и behavior, и telemetry.

### Variant A для handleFilterToZero — почему

`handleFilterToZero` сигнатура `(escalationAction, *DiagnosticResult, error)` существует потому что **caller на runner.go** делает FTZ-specific EscalationHistory append с custom StepName (`"FILTER_TO_ZERO"` или `"HIGH_FILL_PCT"`) и использует `ftzDiag.Reason` для `EscalationStep.Result` field. Если перевести FTZ на `runDiagnosticAndRoute` (`(action, error)` signature):
- Append будет happen в helper'е с StepName="FILTER_TO_ZERO_DIAGNOSTIC".
- Caller side append (на `runner.go:2526, 2904`) дублируется или удаляется.
- Существующая FTZ telemetry semantic ломается.

Variant A keeps FTZ as is + new helper для остальных 3 caller'ов = clean compromise. **Future story** может унифицировать FTZ (включить в runDiagnosticAndRoute с custom StepName) если нужно — но не в Story 31-3.

### Helper composition (NEW #6 v3.3)

`applyRecoveryReset` (Story 31-1) и `runDiagnosticAndRoute` (Story 31-3) — **non-overlapping responsibilities**:
- `runDiagnosticAndRoute(ctx, taskEsc, stepName)` — diagnostic + telemetry + verdict routing → returns action.
- `applyRecoveryReset(taskEsc, taskText, verdict, reason)` — counter increment + DiagnosticDone reset + persist.

Composition: Execute loop callsite получает action из `handleExhausted`/`handleStuck`/`handleSpinning` (которые internally вызвали runDiagnosticAndRoute) → если action ∈ {escalationRewrite, escalationEpicRegen} → callsite вызывает `applyRecoveryReset`. Helpers НЕ вызывают друг друга.

### DRY guard

`RecoveryAttempts >= MaxRecoveryAttempts` guard в **двух** функциях (`handleExhausted` Story 31-1 AC-8, `handleStuck` Story 31-3 AC-3). Дублирование 4 строк оправдано — оба entry-point handlers; pre-helper-проверка предотвращает Haiku spend.

### Order of Implementation

Per Epic spec Phase ordering:
- Phase 1 ✅ Story 31-1 (HEAD `29b1ac7`).
- Phase 2 — Story 31-3 (current).
- Phase 3 — Story 31-2 (parallel-safe с 31-3).
- Phase 4 — Story 31-4.

**Conflict с Story 31-2 на DiagnosticParams:** Story 31-3 расширяет struct 2 полями (LastDiagnosticVerdict, IsEscalatedTier). Story 31-2 расширит ещё ~5 полями (LastDiagnosticReason, RecoveryAttempts, EscalationHistory, RecentCommits + 31-2 conditional flags `HasPreviousVerdict/HasEscalationHistory/HasRecentCommits`). Параллельная разработка не конфликтует (Story 31-3 только LastDiagnosticVerdict + IsEscalatedTier — minimal hand-off, остальное Story 31-2 добавит независимо).

## Testing Plan

### Unit tests (~10 functions)

| Test name | File | Maps to AC |
|---|---|---|
| `TestRunDiagnosticAndRoute_EmptyLastVerdict_StuckPath_AppliesSentinel` | `runner/escalation_test.go` | AC-1.6 STUCK |
| `TestRunDiagnosticAndRoute_EmptyLastVerdict_ExhaustedPath_AppliesSentinel` | `runner/escalation_test.go` | AC-1.6 EXHAUSTED |
| `TestRunDiagnosticAndRoute_FirstCall_NoSentinel` | `runner/escalation_test.go` | AC-1.6 negative |
| `TestRunDiagnosticAndRoute_AppendEscalationHistory_ExhaustedPath` | `runner/escalation_test.go` | AC-11 |
| `TestRunDiagnosticAndRoute_AppendEscalationHistory_StuckPath` | `runner/escalation_test.go` | AC-12 |
| `TestRunDiagnosticAndRoute_AppendEscalationHistory_SpinningPath` | `runner/escalation_test.go` | AC-12.5 |
| `TestRunDiagnosticAndRoute_AllSixVerdicts` | `runner/escalation_test.go` | AC-13 (табличный) |
| `TestRunDiagnosticAndRoute_ContinueLimitReached_ForcesDecompose` | `runner/escalation_test.go` | AC-14 |
| `TestRunDiagnosticAndRoute_DiagnosticError_DefaultsDecompose` | `runner/escalation_test.go` | AC-15 (telemetry на error path) |
| `TestHandleStuck_AfterErrorInjection_CallsDiagnostic` | `runner/escalation_test.go` | AC-8 |
| `TestHandleStuck_NoMoreFastPathBypass` | `runner/escalation_test.go` | AC-9 |
| `TestHandleStuck_MaxRecoveryReached_ReturnsHalt` | `runner/escalation_test.go` | AC-10 |

### Regression / sanity gates

- **handleExhausted** (`escalation_test.go:2938, 3104, 3779, 4033`) — 4 tests, 2 adapt, 2 PASS.
- **handleSpinning** (`:1537, 1658, 1972`) — 3 tests, all adapt (now via helper).
- **handleStuck** (`:1067, 1092, 1112, 1141, 1172, 1192`) — 6 tests, 3 PASS, 1 rewrite, 2 invert/delete.
- **handleFilterToZero** (`runner/filter_to_zero_test.go:71-200`) — 4 tests PASS unchanged (Variant A).
- **runner_test.go integration** (`:9115, 9167, 9253, 9350, 9432`) — 5 tests adapt.
- **Total adapted/rewritten:** ~10 tests touched in regression sweep; Story 31-3 verify'ит каждый по очереди после patch'а.

### Symmetric assertions

- AC-11 / AC-12 / AC-12.5 — symmetric triplet: EXHAUSTED + STUCK + SPINNING все append'ят EscalationHistory.
- AC-1.6 STUCK / EXHAUSTED / negative (no-sentinel) — three-way symmetric coverage sentinel logic.
- AC-8 / AC-10 — symmetric pair: handleStuck с `ErrorInjectionRetries=1` calls diag (positive); `RecoveryAttempts>=3` halts before diag (negative).
- AC-9 — anti-regression: `WasRewritten=true` НЕ bypass'ит диагностику.
- AC-13 — exhaustive: все 6 verdict'ов покрыты табличным тестом.
- AC-14 / AC-15 — fallback symmetry: M-1 limit / RunDiagnostic error → оба fall through к handleDecompose (но AC-15 добавляет error-path telemetry).

### Production code claim verification

Reviewer обязан **открыть файлы** и независимо подтвердить (HEAD после patch'а):

1. `grep -n "runDiagnosticAndRoute" runner/escalation.go` → **≥4 hits** (declaration + handleExhausted + handleStuck + handleSpinning).
2. `grep -n "callDiagnosticRouter" runner/escalation.go` → **≥2 hits** (declaration сохранена + handleFilterToZero callsite сохранён).
3. `grep -n "if taskEsc.WasRewritten" runner/escalation.go` → **0** (M-2 fast path удалён).
4. `grep -n "ErrorInjectionRetries >= 2" runner/escalation.go` → **0** (Step 2 hardcoded удалён).
5. `runner/escalation.go:1293` `taskEsc.WasRewritten = true` сохранён в `handleRewrite`.
6. `handleExhausted` body после rewrite ~12 строк (economic guard + delegate).
7. `handleStuck` body после rewrite содержит economic guard + Step 1 + delegate; НЕ содержит M-2 / Step 2.
8. `handleSpinning` body после rewrite ~3-5 строк (single delegate).
9. `handleFilterToZero` body **unchanged** (Variant A — FTZ preserved).
10. `DiagnosticParams` struct содержит 2 новых поля (`LastDiagnosticVerdict string`, `IsEscalatedTier bool`).
11. EscalationHistory append в helper'е происходит **до** `switch result.Action` (telemetry даже на error path через separate append).
12. **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS.

## References

- [Source: docs/epics/epic-31-diagnostic-recovery-stories.md#Story 31-3] — canonical AC-1..AC-18.
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md] — Final v3.4 design doc.
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md#v3.2 Patch summary] — CRITICAL #3 telemetry asymmetry.
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md#v3.3 Patch summary] — NEW #2 EscalationStep field name (`Result`); helper composition.
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md#v3.4 Patch summary] — MEDIUM #1 sentinel placement.
- [Source: HEAD `29b1ac7`] — Story 31-1 final implementation.
- [Source: docs/sprint-artifacts/31-1-reset-flag-recovery-counter.md] — Story 31-1 spec (round 5 final).
- [Source: docs/sprint-artifacts/30-1-sub-agent-prompts-external-references.md] — Pattern для story-spec структуры.
- [Source: runner/escalation.go:339-346] — DiagnosticParams struct (extension target).
- [Source: runner/escalation.go:486-521] — handleStuck body (rewrite target).
- [Source: runner/escalation.go:611-682] — handleExhausted body (rewrite target).
- [Source: runner/escalation.go:709-742] — handleSpinning body (rewrite target).
- [Source: runner/escalation.go:771-807] — handleFilterToZero body (Variant A — preserved).
- [Source: runner/escalation.go:819-848] — callDiagnosticRouter body (rename + extend).
- [Source: runner/escalation.go:583-589] — applyRecoveryReset (Story 31-1; composition rules).
- [Source: runner/escalation.go:1293] — `taskEsc.WasRewritten = true` setter.
- [Source: runner/escalation_test.go:1067-1192] — 6 existing TestHandleStuck_*.
- [Source: runner/escalation_test.go:1537-1972] — 3 existing TestRunner_HandleSpinning_*.
- [Source: runner/escalation_test.go:2938-4033] — 4 existing TestHandleExhausted_*.
- [Source: runner/runner_test.go:9115-9432] — integration tests с `WasRewritten=true → handleEpicRegen`.
- [Source: .claude/rules/code-quality-patterns.md] — «Asymmetric telemetry on parallel code paths» (Story D.4); «Dead variables with misleading discard».
- [Source: .claude/rules/test-naming-structure.md] — Test<Type>_<Method>_<Scenario>.
- [Source: .claude/rules/test-assertions-base.md] — Symmetric pair assertions.
- [Source: CLAUDE.md#Architecture Rules] — Dependency direction.
- [Source: memory/feedback_atomic_commits_per_story.md] — Atomic commits + clean-checkout build verification.

### Prerequisites

- **Story 31-1 ОБЯЗАТЕЛЬНО merged** (HEAD `29b1ac7`).
- **Story 31-2 НЕ блокирует Story 31-3** — параллельная разработка разрешена.

### Downstream impact

- **Story 31-2** populate'ит `params.LastDiagnosticVerdict` actual verdict'ом (не sentinel'ом) когда `taskEsc.LastDiagnosticVerdict != ""` — AC-1.5 sentinel логика остаётся как fallback. Story 31-2 расширит DiagnosticParams ещё ~5 полями (LastDiagnosticReason, RecoveryAttempts, EscalationHistory, RecentCommits) + 31-2 conditional template flags.
- **Story 31-4** прочитает `params.IsEscalatedTier` для render `## Diagnostic Tier` секции prompt'а; helper Story 31-3 уже передаёт field готовым к use.

### Production code change estimate

| Файл | Изменения | Объём |
|---|---|---|
| `runner/escalation.go` | DiagnosticParams +2 fields; rename callDiagnosticRouter → runDiagnosticAndRoute + extend (+~80 lines net); preserve callDiagnosticRouter for FTZ; handleExhausted shrink (-60 lines); handleSpinning shrink (-30 lines); handleStuck rewrite (-30 + ~50 = +20 lines); WasRewritten/ErrorInjectionRetries doc-comments | ~+30 net |
| `runner/escalation_test.go` | +9 helper unit tests + adaptations (3 spinning, 2 exhausted, 1 stuck rewrite, 2 stuck invert/delete) | ~+250 / -60 |
| `runner/runner_test.go` | adapt 5 integration scenarios | ~+30 / -20 |

**Total estimate:** ~50 строк production net + ~270 строк tests net.
