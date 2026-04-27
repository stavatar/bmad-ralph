# Story 31-1: Reset diagnostic flag + recovery counter convergence

Status: post-implementation-validated (synced с HEAD `4e23f40`)

> **Note про статус.** Initial spec был написан pre-implementation (`30ad75d`), однако developer закоммитил production реализацию (`4e23f40`) до того как validator завершил review. Этот документ — **post-implementation re-draft**: file:line references указывают на actual HEAD state, Tasks переформулированы как gating-checks, Dev Notes расширены 3 design decisions осознанными developer'ом по ходу impl phase. Стандартный BMad flow (drafted → review → impl) нарушен ради pragmatic resolution: spec описывает реальность, а не план.

## Story

Как пользователь Ralph, столкнувшийся с задачей которая исчерпала свои попытки выполнения (10/10 attempts) на нескольких циклах подряд (incident `app.ts` на codeLearnPlatform 2026-04-27),
я хочу чтобы после каждого нетривиального действия восстановления (`escalationRewrite`/`escalationEpicRegen` из любой ветки эскалации) счётчик `RecoveryAttempts` инкрементировался, флаг `DiagnosticDone` сбрасывался, а на следующем исчерпании снова срабатывала диагностика — пока бюджет `MaxRecoveryAttempts` не исчерпан,
чтобы вторая (третья, …) диагностика получала возможность выбрать другой verdict (через богатый контекст из Story 31-2), и сходимость гарантировалась экономическим лимитом, а не архитектурными правилами в промпте.

## Existing implementation status

**Все элементы Story 31-1 реализованы в коммите `4e23f40 feat(runner): Story 31-1 — reset DiagnosticDone + RecoveryAttempts economic budget`.** Listing с file:line из HEAD:

### `runner/escalation.go` (4e23f40 diff +112 строк)

| Артефакт | File:line (HEAD) | Назначение |
|---|---|---|
| Const `CurrentEscalationStateVersion = 1` | `runner/escalation.go:127` | Migration sentinel; persistEscalation всегда устанавливает; LoadEscalationState детектит pre-v3.2 как `StateVersion==0` |
| `TaskEscalation.StateVersion int` | `runner/escalation.go:149` | json:"state_version"; 0=pre-v3.2, 1=v3.2+ |
| `TaskEscalation.RecoveryAttempts int` | `runner/escalation.go:150` | json:"recovery_attempts"; counter для economic budget |
| `TaskEscalation.LastDiagnosticVerdict string` | `runner/escalation.go:151` | json:"last_diagnostic_verdict"; используется Story 31-2 (Previous Recovery section в diagnostic.md) |
| `TaskEscalation.LastDiagnosticReason string` | `runner/escalation.go:152` | json:"last_diagnostic_reason"; диагностическая память для следующего вызова |
| Helper `applyRecoveryReset(taskEsc, taskText, verdict, reason)` | `runner/escalation.go:583` | Mutates DiagnosticDone=false / RecoveryAttempts++ / verdict / reason; persistEscalation. taskText параметром (не из struct). Doc-comment перечисляет 4 callsite |
| Economic guard в `handleExhausted` | `runner/escalation.go:618-624` | `if r.Cfg.MaxRecoveryAttempts > 0 && taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts → return escalationHalt`. Размещён ДО gather-context (экономия Haiku-вызова) |
| `LastDiagnosticReason` populate в `handleExhausted` | `runner/escalation.go:660` | `taskEsc.LastDiagnosticReason = result.Reason` ДО switch'а |
| `LastDiagnosticReason` populate в `handleSpinning` | `runner/escalation.go:728` | `taskEsc.LastDiagnosticReason = diag.Reason` ДО switch'а |
| `LastDiagnosticReason` populate в `handleFilterToZero` | `runner/escalation.go:794` | `taskEsc.LastDiagnosticReason = diag.Reason` ДО switch'а |
| Migration block в `LoadEscalationState` | `runner/escalation.go:1874-1886` | `for hash, te := range sf.Tasks { if te.StateVersion == 0 { reset DiagnosticDone, bump StateVersion } }`; лог в stderr через `fmt.Fprintf` |

### `runner/runner.go` (4e23f40 diff +29 / -2 строк)

| Артефакт | File:line (HEAD) | Назначение |
|---|---|---|
| `persistEscalation` mutation: `taskEsc.StateVersion = CurrentEscalationStateVersion` | `runner/runner.go:963` (одна строка после `log := r.logger()`) | Гарантирует что любой save обновляет StateVersion → LoadEscalationState отличает legitimate v3.2+ states от pre-v3.2 |
| **EXHAUSTED — escalationRewrite callsite** | `runner/runner.go:2231` | `r.applyRecoveryReset(&taskEsc, taskText, "rewrite", taskEsc.LastDiagnosticReason)` |
| **EXHAUSTED — escalationEpicRegen callsite** | `runner/runner.go:2239` | `r.applyRecoveryReset(&taskEsc, taskText, "epic_regen", taskEsc.LastDiagnosticReason)` |
| **HIGH_FILL_PCT — escalationRewrite callsite** | `runner/runner.go:2561` | symmetric |
| **HIGH_FILL_PCT — escalationEpicRegen callsite** | `runner/runner.go:2568` | symmetric |
| **FILTER_TO_ZERO — escalationRewrite callsite** | `runner/runner.go:2944` | symmetric |
| **FILTER_TO_ZERO — escalationEpicRegen callsite** | `runner/runner.go:2951` | symmetric |
| **SPINNING — escalationRewrite callsite** | `runner/runner.go:3068` | symmetric |
| **SPINNING — escalationEpicRegen callsite** | `runner/runner.go:3077` | symmetric |
| Старая строка `taskEsc.DiagnosticDone = true` | `runner/runner.go:2212` | **Сохранена намеренно** (см. Decision C ниже) — для path'ов continue/retry/halt флаг должен остаться true; для rewrite/epic_regen helper потом сбросит на false |

**Verify через grep:**
```
$ grep -n "applyRecoveryReset" runner/runner.go
2231: ... "rewrite", taskEsc.LastDiagnosticReason)
2239: ... "epic_regen", taskEsc.LastDiagnosticReason)
2561: ... "rewrite", taskEsc.LastDiagnosticReason)
2568: ... "epic_regen", taskEsc.LastDiagnosticReason)
2944: ... "rewrite", taskEsc.LastDiagnosticReason)
2951: ... "epic_regen", taskEsc.LastDiagnosticReason)
3068: ... "rewrite", taskEsc.LastDiagnosticReason)
3077: ... "epic_regen", taskEsc.LastDiagnosticReason)
```
**8 occurrences** = 4 callsite × 2 verdict = соответствует AC-6 (Story D.3 enum-switch-completeness invariant).

### `config/config.go` + `defaults.yaml` (4e23f40 diff +24)

| Артефакт | File:line (HEAD) | Назначение |
|---|---|---|
| `Config.MaxRecoveryAttempts int` | `config/config.go:110` | yaml:"max_recovery_attempts"; default 3; range фактически [0, 10] (см. Decision A) |
| Const `DefaultMaxRecoveryAttempts = 3` | `config/config.go:159` | Default value |
| `applyEscalationDefaults`: `0 → DefaultMaxRecoveryAttempts` | `config/config.go:241-243` | Зануляет zero-value до Validate (mirror MaxDecomposeDepth pattern) |
| `Validate`: range `< 0 || > 10` | `config/config.go:506-508` | Negative/above-10 reject; нулевое значение разрешено и заменяется applyEscalationDefaults'ом ДО Validate. Error message: `"must be in [1, 10]"` (UX hint к рекомендованному positive range) |
| `defaults.yaml:48` | `config/defaults.yaml:48` | `max_recovery_attempts: 3` |

### Тесты (`runner/escalation_test.go` +387, `config/config_test.go` +70)

| Test name | File:line | Maps to AC |
|---|---|---|
| `runnerForRecoveryResetTest` (helper) | `runner/escalation_test.go:3540` | shared setup для AC-10..AC-14 tests |
| `assertRecoveryReset` (helper) | `runner/escalation_test.go:3557` | shared invariant для AC-10..AC-14 + AC-22.5 cross-cut |
| `TestExecute_DiagnosticDoneReset_AfterRewrite_FromExhausted` | `:3589` | AC-10 |
| `TestExecute_DiagnosticDoneReset_AfterEpicRegen_FromExhausted` | `:3606` | AC-11 |
| `TestExecute_DiagnosticDoneReset_AfterRewrite_FromSpinning` | `:3617` | AC-12 |
| `TestExecute_DiagnosticDoneReset_AfterRewrite_FromFilterToZero` | `:3627` | AC-13 |
| `TestExecute_DiagnosticDoneReset_AfterRewrite_FromHighFillPct` | `:3637` | AC-14 |
| `TestExecute_DiagnosticDoneNotReset_AfterRetry` | `:3650` | AC-15 (negative) |
| `TestExecute_DiagnosticDoneNotReset_AfterDecompose` | `:3685` | AC-16 (negative) |
| `TestHandleExhausted_MaxRecoveryAttemptsReached_ReturnsHalt` | `:3716` | AC-17 (RunDiagnostic spy verifies НЕ вызвана при budget exhausted) |
| `TestLoadEscalationState_OldFormat_ZeroValueDefaults` | `:3749` | AC-20 |
| `TestLoadEscalationState_PreV32_StateVersionZero_ResetsDiagnosticDone` | `:3795` | AC-21 (capture stderr migration log) |
| `TestLoadEscalationState_V32_DiagnosticDoneTrue_Preserved` | `:3844` | AC-22 (race condition NEW #3 v3.3 закрыт) |
| `TestPersistEscalation_AlwaysSetsStateVersion` | `:3876` | AC-22.5 (round-trip force-bump) |
| `TestConfig_Defaults_MaxRecoveryAttempts` | `config/config_test.go:2352` | AC-18 |
| `TestConfig_Validate_MaxRecoveryAttemptsLimits` | `config/config_test.go:2370` | AC-19 (табличный 6 кейсов; 0 valid per Decision A) |
| Adapted: `TestEscalationPersistence_SaveLoad/CrashRecovery` | `:3387, :3449` | Existing tests дополнены `StateVersion: CurrentEscalationStateVersion` в fixtures (симулирует v3.2+ state.json; pre-v3.2 миграция покрыта новыми тестами) |

**Total:** 14 unit-тестов AC-10..AC-22.6 + 2 adaptation на existing persistence tests + 1 cross-cut helper coverage = 17 test functions.

## Контекст

### Триггер story

Запуск ralph на `codeLearnPlatform` 2026-04-27 застрял на задаче `app.ts rewrite`. Поведение:

1. Первое исчерпание (10/10 attempts) → `handleExhausted` → `RunDiagnostic` (Haiku) → verdict `rewrite`.
2. `handleRewrite` сгенерировал новый текст задачи. Установлен `taskEsc.DiagnosticDone = true`.
3. Счётчик `executeAttempts` сброшен → новый цикл выполнения той же (теперь переписанной) задачи.
4. Снова исчерпание → `if hasDirtyFiles && !taskEsc.DiagnosticDone { … }` ложно → диагностика **не запускается**.
5. Run завершается `status=error` без шанса на повторную диагностику.

Все детали в `docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md` (Final v3.4) — секция «Недостаток №1 — одноразовая диагностика».

### Референсные источники истины

- `runner/escalation.go:104-114` — `escalationAction` enum: `escalationRetry`, `escalationRewrite`, `escalationEpicRegen`, `escalationHalt`, `escalationSkipFindings`. **Важно:** `escalationDecompose` **отсутствует**; verdict `decompose` обрабатывается внутри `handleExhausted`/`handleSpinning` через `r.handleDecompose(...)` который возвращает `escalationRetry` после `InsertSubtasks` (родительская задача физически заменяется subtasks).
- `runner/escalation.go:117-121` — `EscalationStep struct { StepName, Action, Result string }`.
- `runner/escalation.go:142-160` — `TaskEscalation struct` с 4 новыми Story 31-1 полями (149-152) + existing `BlockerReason/OriginalTaskBackup/CurrentTaskText/...` (все с `json:"-"` — теряются при crash-recovery, потому helper принимает taskText параметром).
- `runner/escalation.go:611` — `handleExhausted` body (точка economic-budget guard).
- `runner/escalation.go:1849` — `LoadEscalationState` (точка migration block).
- `runner/runner.go:954` — `persistEscalation` (точка StateVersion mutation).

## Acceptance Criteria

### Структурные изменения (AC-1..AC-9)

**AC-1 (TaskEscalation extension):** `runner/escalation.go:142-160` `TaskEscalation` struct содержит 4 новых json-сериализуемых поля (`StateVersion`, `RecoveryAttempts`, `LastDiagnosticVerdict`, `LastDiagnosticReason`). Const `CurrentEscalationStateVersion = 1` объявлена на `runner/escalation.go:127`.

**AC-2 (config):** `config.Config.MaxRecoveryAttempts int` (`config/config.go:110`) + `DefaultMaxRecoveryAttempts = 3` (`config/config.go:159`) + default-fill в `applyEscalationDefaults` (`config/config.go:241-243`) + Validate range (`config/config.go:506-508`) присутствуют. **Range — фактически `[0, 10]`** (см. Decision A в Dev Notes).

**AC-3 (defaults.yaml):** `config/defaults.yaml:48` содержит `max_recovery_attempts: 3`.

**AC-4 (LoadEscalationState backward compat):** `LoadEscalationState` (`runner/escalation.go:1849`) корректно восстанавливает 4 новых поля. Старый state.json без новых полей даёт zero-value (`StateVersion=0`, `RecoveryAttempts=0`, `LastDiagnosticVerdict=""`, `LastDiagnosticReason=""`). После migration-блока (см. AC-9) `StateVersion` принудительно становится `CurrentEscalationStateVersion=1`.

**AC-5 (helper):** `runner/escalation.go:583` содержит `func (r *Runner) applyRecoveryReset(taskEsc *TaskEscalation, taskText, verdict, reason string)`. Mutates DiagnosticDone=false / RecoveryAttempts++ / LastDiagnosticVerdict / LastDiagnosticReason, затем `r.persistEscalation(TaskHash(taskText), taskEsc)`. Doc-comment (escalation.go:559-582) явно перечисляет 4 callsite и semantics для escalationDecompose.

**AC-6 (4 callsite в Execute loop):** `applyRecoveryReset` вызывается в **четырёх** Execute-loop callsite'ах для **каждого** из исходов `escalationRewrite` И `escalationEpicRegen`. Точные line numbers: 2231/2239 (EXHAUSTED), 2561/2568 (HIGH_FILL_PCT), 2944/2951 (FILTER_TO_ZERO), 3068/3077 (SPINNING). Verify: `grep -c "applyRecoveryReset" runner/runner.go` → **8**.

**AC-7 (negative invariant — НЕ инкрементировать):** Execute loop **НЕ вызывает** `applyRecoveryReset` для:
- `escalationRetry` / `escalationContinue` / `escalationSkipFindings` — контекст не изменился (retry) или задача принята как clean (skipFindings).
- Когда handle*-функция вернула `escalationRetry` потому что внутренний `RunDiagnostic` дал verdict `decompose` (handleDecompose выполнен внутри, родительская задача исчезла).

**AC-8 (economic guard в handleExhausted):** `runner/escalation.go:618-624` содержит:
```go
if r.Cfg.MaxRecoveryAttempts > 0 && taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
    log.Warn("[escalation] max recovery attempts reached, halting for human review",
        "attempts", fmt.Sprintf("%d", taskEsc.RecoveryAttempts),
        "last_verdict", taskEsc.LastDiagnosticVerdict,
    )
    return escalationHalt, nil
}
```
Размещён ПОСЛЕ `log := r.logger()` и ДО gather-context block. Условие `MaxRecoveryAttempts > 0` защищает hand-built test Configs от срабатывания при `MaxRecoveryAttempts=0` (zero-value до applyEscalationDefaults — mirror MaxDecomposeDepth pattern).

**AC-9 (migration через StateVersion sentinel):** `runner/escalation.go:1874-1886` содержит:
```go
for hash, te := range sf.Tasks {
    if te == nil {
        continue
    }
    if te.StateVersion == 0 {
        if te.DiagnosticDone {
            fmt.Fprintf(os.Stderr, "migrating pre-v3.2 state — resetting DiagnosticDone for task %s\n", hash)
            te.DiagnosticDone = false
        }
        te.StateVersion = CurrentEscalationStateVersion
    }
}
```
Migration логирует через `fmt.Fprintf(os.Stderr)` (LoadEscalationState — package-level функция без `Runner` receiver, не имеет `r.logger()` access). `persistEscalation` (runner.go:963) **всегда** устанавливает `taskEsc.StateVersion = CurrentEscalationStateVersion` перед save → distinguishes legitimate v3.2+ state с DiagnosticDone=true (после verdict=continue) от pre-v3.2 state.

**AC-10 (round-trip helper):** Helper `applyRecoveryReset` верифицирован round-trip тестом (`assertRecoveryReset` helper в test): in-memory `RecoveryAttempts==1`, `DiagnosticDone==false`, `LastDiagnosticVerdict=="rewrite"`, `LastDiagnosticReason=="<text>"`. После save через persistEscalation + load через LoadEscalationState — все 4 поля сохраняются, `StateVersion==1`.

### Тесты на 4 callsite (AC-11..AC-15)

**AC-11..AC-15:** см. таблицу «Тесты» в Existing implementation status. Каждый AC имеет соответствующий unit-тест в `runner/escalation_test.go` через shared helper `applyRecoveryReset` direct invocation (mock-Claude scenario не требуется — помощь helper тестируется напрямую, что даёт лучший signal-to-noise чем full Execute integration).

### Тесты negative invariants (AC-16..AC-17)

**AC-16:** `TestExecute_DiagnosticDoneNotReset_AfterRetry` (`:3650`) — verify что `applyRecoveryReset` **не** вызвался: `RecoveryAttempts==0`, `LastDiagnosticVerdict==""`.

**AC-17:** `TestExecute_DiagnosticDoneNotReset_AfterDecompose` (`:3685`) — symmetric для decompose path (handler возвращает escalationRetry, helper не дёргается).

### Тесты на guard и config (AC-18..AC-20)

**AC-18:** `TestHandleExhausted_MaxRecoveryAttemptsReached_ReturnsHalt` (`:3716`) — `taskEsc.RecoveryAttempts = 3`, `r.Cfg.MaxRecoveryAttempts = 3` → guard срабатывает, `RunDiagnostic` mock-spy подтверждает 0 вызовов, return `(escalationHalt, nil)`.

**AC-19:** `TestConfig_Defaults_MaxRecoveryAttempts` (`config/config_test.go:2352`) — `Load(...)` без CLI flags → `cfg.MaxRecoveryAttempts == 3`.

**AC-20:** `TestConfig_Validate_MaxRecoveryAttemptsLimits` (`config/config_test.go:2370`) — табличный, 6 кейсов: `-1` invalid, `0` **valid** (per Decision A), `1` valid (boundary), `3` valid, `10` valid (boundary), `11` invalid.

### Тесты на migration (AC-21..AC-22.6)

**AC-21:** `TestLoadEscalationState_OldFormat_ZeroValueDefaults` (`:3749`) — фикстурный state.json без новых полей → все 4 новых поля имеют zero-value initially, далее AC-22 проверит миграцию.

**AC-22:** `TestLoadEscalationState_PreV32_StateVersionZero_ResetsDiagnosticDone` (`:3795`) — фикстура `{diagnostic_done: true, state_version отсутствует}` → после load `DiagnosticDone==false`, `StateVersion==1`. Test capture'ит stderr и verifies migration лог содержит `migrating pre-v3.2 state`.

**AC-23 (anti-regression):** `TestLoadEscalationState_V32_DiagnosticDoneTrue_Preserved` (`:3844`) — фикстура `{state_version: 1, diagnostic_done: true, recovery_attempts: 0}` (legitimate v3.2+ состояние после verdict=continue/retry) → после load `DiagnosticDone==true` (НЕ сбрасывается). Закрывает race condition выявленный в re-review NEW #3 v3.3.

**AC-24:** `TestPersistEscalation_AlwaysSetsStateVersion` (`:3876`) — round-trip с force-bump: создать TaskEscalation с `StateVersion=0` (pre-v3.2 simulation), persist, load → `StateVersion == 1`.

**AC-25 (FILTER_TO_ZERO regression):** existing 4 теста `TestHandleFilterToZero_*` в `runner/filter_to_zero_test.go` PASS без изменений (handler body не содержит counter-логику; counter-инкремент в Execute callsite — отдельный layer). Подтверждено: build и `go test ./runner/...` зелёные на HEAD `4e23f40`.

### Build/test green (AC-26)

**AC-26:** `go build ./...`, `go vet ./...`, `go test ./... -count=1` — все 8+ пакетов PASS на HEAD `4e23f40`. Подтверждено developer'ом в commit message и validator clean-checkout verification.

## Tasks / Subtasks (gating-checks)

> **Note:** Tasks T2-T10 переформулированы как **gating-checks** (verify-not-add) поскольку production реализация уже в HEAD `4e23f40`. T1 и T11 неизменны. Reviewer / future story authors используют этот листинг для post-hoc verification.

- [x] **T1 (read prior art):** Прочитать целиком (для понимания контекста):
  - `runner/escalation.go:104-160` — enum + EscalationStep + TaskEscalation struct (HEAD).
  - `runner/escalation.go:583-589` — applyRecoveryReset helper.
  - `runner/escalation.go:611-625` — handleExhausted с economic guard.
  - `runner/escalation.go:1849-1889` — LoadEscalationState с migration.
  - `runner/runner.go:954-977` — persistEscalation с StateVersion mutation.
  - `runner/runner.go:2200-2245` / `:2520-2575` / `:2900-2960` / `:3025-3085` — четыре Execute switch'а.
  - `config/config.go:95-115, 155-175, 235-244, 494-510` — Config struct + Default + applyEscalationDefaults + Validate.
  - `config/defaults.yaml:46-48` — embedded defaults.
  - `runner/escalation_test.go:3540-3909` — все Story 31-1 тесты + helpers.
  - `config/config_test.go:2352-2400` — config tests.
  - `runner/filter_to_zero_test.go:71-200` — 4 existing FilterToZero handler-тестов для regression-check.

- [x] **T2 (gating: TaskEscalation extension):** Verify `runner/escalation.go:142-160` содержит 4 новых поля + `runner/escalation.go:127` const `CurrentEscalationStateVersion = 1`. JSON tags: `state_version`, `recovery_attempts`, `last_diagnostic_verdict`, `last_diagnostic_reason`. Doc-comments на каждое поле упоминают Story 31-1.

- [x] **T3 (gating: config):** Verify `config/config.go:110` (struct field), `:159` (const), `:241-243` (applyEscalationDefaults), `:506-508` (Validate). Range фактически `[0, 10]` (см. Decision A).

- [x] **T4 (gating: defaults.yaml):** Verify `config/defaults.yaml:48` — `max_recovery_attempts: 3`.

- [x] **T5 (gating: helper applyRecoveryReset):** Verify `runner/escalation.go:583-589` body соответствует AC-5. Doc-comment (`runner/escalation.go:559-582`) перечисляет 4 callsite и semantics для escalationDecompose.

- [x] **T6 (gating: 4 callsite в Execute loop):** Verify через `grep -n "applyRecoveryReset" runner/runner.go` → 8 occurrences на ожидаемых line numbers (2231/2239/2561/2568/2944/2951/3068/3077). Каждый случай содержит правильный verdict literal (`"rewrite"` или `"epic_regen"`) и `taskEsc.LastDiagnosticReason` как четвёртый аргумент.

- [x] **T7 (gating: LoadEscalationState migration):** Verify `runner/escalation.go:1874-1886` migration block. Лог через `fmt.Fprintf(os.Stderr)`. Doc-comment (`runner/escalation.go:1843-1858`) описывает migration semantics.

- [x] **T8 (gating: persistEscalation StateVersion):** Verify `runner/runner.go:963` — `taskEsc.StateVersion = CurrentEscalationStateVersion` ПОСЛЕ `log := r.logger()`, ДО state-map load. Doc-comment (`runner/runner.go:953-960`) описывает rationale.

- [x] **T9 (gating: handleExhausted economic guard):** Verify `runner/escalation.go:618-624`. Условие `MaxRecoveryAttempts > 0 && RecoveryAttempts >= MaxRecoveryAttempts`. Логика размещена ПОСЛЕ `log := r.logger()`, ДО gather-context block. Doc-comment (`runner/escalation.go:606-610`) описывает rationale.

- [x] **T10 (gating: tests AC-10..AC-22.6):** Verify 14+ unit тестов в `runner/escalation_test.go:3540-3909` и `config/config_test.go:2352-2400`. Через grep:
  ```
  grep -E "^func Test(Execute_DiagnosticDoneReset|Execute_DiagnosticDoneNotReset|HandleExhausted_MaxRecoveryAttemptsReached|LoadEscalationState_(OldFormat|PreV32|V32)|PersistEscalation_AlwaysSetsStateVersion|Config_(Defaults|Validate)_MaxRecoveryAttempts)" runner/escalation_test.go config/config_test.go
  ```
  Должно вернуть **≥14 функций** (точное число зависит от того, как validator/reviewer считает).

- [x] **T11 (toolchain green):** Подтверждено developer'ом в `4e23f40` commit message и validator clean-checkout test:
  - `go build ./...` — clean.
  - `go vet ./...` — clean.
  - `gofmt -l runner/ config/` — empty.
  - `go test ./runner/... -count=1` — PASS (включая 4 existing FilterToZero handler-теста).
  - `go test ./config/... -count=1` — PASS.
  - `go test ./... -count=1` — все 8+ пакетов PASS.
  - **Финальный grep audit:**
    - `grep -c "applyRecoveryReset" runner/runner.go` → **8** ✓
    - `grep -c "applyRecoveryReset" runner/escalation.go` → **2** (declaration + 1 doc-comment self-reference) ✓
    - `grep -c "RecoveryAttempts" runner/escalation.go` → **≥4** (struct field comment + body access + doc-comments + applyRecoveryReset body) ✓
    - `grep -c "StateVersion" runner/escalation.go` → **≥6** (const + struct field + helper-doc + Load migration + comments) ✓
    - `grep -c "max_recovery_attempts" config/defaults.yaml` → **1** ✓
    - `grep -c "MaxRecoveryAttempts" config/config.go` → **5** ✓ (struct field + const + applyDefaults + Validate + comment)

## Dev Notes

### Decompose semantics (CRITICAL — read first)

`escalationDecompose` **НЕ существует** как Execute-loop verdict. См. `runner/escalation.go:104-114` — enum содержит только `escalationRetry/escalationRewrite/escalationEpicRegen/escalationHalt/escalationSkipFindings`.

Когда `RunDiagnostic` возвращает verdict `decompose`:
1. `handleExhausted` (`escalation.go:680-682`) вызывает `r.handleDecompose(ctx, taskEsc)`.
2. `handleDecompose` (`escalation.go:892`) выполняет `InsertSubtasks` и возвращает `escalationRetry`.
3. Execute loop видит `escalationRetry` → counter не инкрементируется (AC-7) → `executeAttempts = 0; continue`.
4. На следующей итерации Execute loop читает sprint-tasks.md, находит первую subtask (новый task hash). `state.json[parent_hash]` остаётся как orphaned, но больше не используется.

Convergence для decompose-цепочек гарантирует existing `MaxDecomposeDepth = 3` (`config/config.go:155` + Story D.1).

### Helper signature rationale (NEW #3 v3.3)

`applyRecoveryReset(taskEsc, taskText, verdict, reason)` принимает `taskText` параметром, а **не читает** из `taskEsc.CurrentTaskText` (`runner/escalation.go:155`, тег `json:"-"` — поле НЕ сериализуется).

Сценарий поломки если бы helper читал `taskEsc.CurrentTaskText`:
1. Run падает в середине execute loop'а.
2. `LoadEscalationState` восстанавливает `TaskEscalation` из state.json — `CurrentTaskText == ""`.
3. Run перезапускается, попадает в EXHAUSTED ветку.
4. `applyRecoveryReset` вычислил бы `r.persistEscalation(TaskHash(""), taskEsc)` → `TaskHash("")` это валидный hash пустой строки `e3b0c44...`, но **НЕ совпадает** с настоящим hash'ем задачи.
5. `state.json[wrong_hash] = taskEsc` — настоящий entry для задачи теряется.

Параметр `taskText` гарантирует freshness через локальную переменную execute()-функции (там taskText считывается из sprint-tasks.md через ScanTasks → TaskEntry.Text).

### StateVersion sentinel rationale (NEW #3 v3.3)

Альтернативная condition для миграции — `if loaded.RecoveryAttempts==0 && loaded.DiagnosticDone { reset }` ломается на legitimate v3.2+ state'е после verdict=continue:

- handleExhausted verdict `continue`: `taskEsc.DiagnosticContinueCount++; return escalationRetry, nil`.
- Execute loop возвращается в новый attempt **без** вызова applyRecoveryReset (AC-7).
- Состояние persist'ится: `DiagnosticDone=true` (был установлен ранее на runner.go:2212), `RecoveryAttempts=0`, `StateVersion=1` (persistEscalation всегда set'ит).
- Crash → restart → load → condition `RecoveryAttempts==0 && DiagnosticDone` истинна → migration **ошибочно** сбрасывает DiagnosticDone → следующее исчерпание вызывает повторную диагностику без recovery action между ними → ломается convergence proof.

`StateVersion==0` sentinel надёжно отличает pre-v3.2 (нет ключа в JSON, unmarshal даёт zero) от v3.2+ legitimate-fresh (persistEscalation бил bump'нул).

### FILTER_TO_ZERO breaking change

До Story 31-1 FILTER_TO_ZERO ветка возвращала `escalationRewrite`/`escalationEpicRegen` БЕЗ counter-инкремента — теоретически могла rewrite'ить ad infinitum. После Story 31-1 эти возвраты вызывают `applyRecoveryReset` (`runner.go:2944`/`:2951`) → counter растёт → economic guard в `handleExhausted` (вызываемый из другой ветки на следующем исчерпании) после 3 действий halt'ит.

Это намеренная часть convergence proof. AC-25 фиксирует regression-check: 4 existing handler-тесты в `runner/filter_to_zero_test.go` не зависят от counter-логики и PASS без изменений.

### Helper composition (NEW #6 v3.3)

`applyRecoveryReset` (Story 31-1) и `runDiagnosticAndRoute` (Story 31-3, future) — **два разных helper'а с непересекающимися обязанностями**. `runDiagnosticAndRoute` будет возвращать action; counter-инкремент происходит в Execute loop callsite через `applyRecoveryReset` уже **после** возврата action'а. Helper'ы НЕ вызывают друг друга.

### DRY guard (NEW #7 v3.3)

`RecoveryAttempts >= MaxRecoveryAttempts` guard сейчас только в `handleExhausted` (AC-8). После Story 31-3 такой же guard появится в `handleStuck`. Дублирование оправдано — два callsite, обе — entry-point handlers. Если в будущем появится **третий** callsite — extract в helper `checkRecoveryBudget` рекомендован, но не в скоупе Эпика 31.

---

## Design decisions осознаны в impl phase

> Эти 3 design decisions developer принял по ходу реализации `4e23f40`. Validator findings #1-#3 указали на gap в initial spec'е (drafter pre-impl spec не покрывал). Decisions фиксируются здесь для будущих читателей и для closure validator findings.

### Decision A — Validate range фактически `[0, 10]` (closes Critical #1)

**В коде:** `config/config.go:506-508`
```go
if c.MaxRecoveryAttempts < 0 || c.MaxRecoveryAttempts > 10 {
    return fmt.Errorf("config: validate: max_recovery_attempts must be in [1, 10], got %d", c.MaxRecoveryAttempts)
}
```

**Что не так с literal'ным чтением Epic AC-2:** Epic spec говорит `Validate range [1, 10]`. Naïve реализация была бы `< 1 || > 10`. Однако такой fail'ил бы на legitimate hand-built test Configs (`config.Config{ProjectRoot: dir}` с MaxRecoveryAttempts=0 zero-value).

**Почему `[0, 10]` корректно:**
1. Pattern параллелен `MaxDecomposeDepth` (`config/config.go:494-495`): `if c.MaxDecomposeDepth < 0 || c.MaxDecomposeDepth > 5`. Range фактически `[0, 5]`, документировано в config_test.go:2280-2283 как «`MaxDecomposeDepth=0 accepted (deferred to applyEscalationDefaults)`».
2. `applyEscalationDefaults` (`config/config.go:241-243`) зануляет 0 → 3 ДО `Validate` срабатывает в production Load. Hand-built тестовые сценарии (где applyEscalationDefaults не вызывается) пропускают 0 чисто.
3. Error message содержит `"must be in [1, 10]"` — UX hint к рекомендованному positive range, при этом тех. validation допускает 0 как «not set».

**AC-19 табличный тест (`config/config_test.go:2370+`):**

| Case | Value | Result |
|---|---|---|
| `-1 invalid` | -1 | Validate error |
| `0 valid (defaults to 3)` | 0 | OK (defaultsApplied → 3) |
| `1 valid` | 1 | OK (boundary) |
| `3 valid` | 3 | OK (default) |
| `10 valid` | 10 | OK (boundary) |
| `11 invalid` | 11 | Validate error |

**Verdict:** Decision A корректна, mirrors existing pattern. Не bug, не regression. Closes Critical finding #1.

### Decision B — `reason` через `taskEsc.LastDiagnosticReason` (closes Critical #2)

**В коде:** `runner/escalation.go:660` (handleExhausted), `:728` (handleSpinning), `:794` (handleFilterToZero):
```go
taskEsc.LastDiagnosticReason = result.Reason  // или diag.Reason
// ... затем switch на result.Action ...
```

И в Execute loop callsite (`runner/runner.go:2231` etc.):
```go
r.applyRecoveryReset(&taskEsc, taskText, "rewrite", taskEsc.LastDiagnosticReason)
```

**Что предлагал initial spec (drafter pre-impl):** Вариант A — передавать пустую строку для EXHAUSTED/SPINNING (где handle*-функции не возвращают reason из своей сигнатуры) и переменную `reason` для FILTER_TO_ZERO/HIGH_FILL_PCT (где она определена локально).

**Что выбрал developer (impl phase):** unify across all 4 ветки через struct field. handle*-функция (handleExhausted/handleSpinning/handleFilterToZero) кэширует `result.Reason` на `taskEsc.LastDiagnosticReason` ДО switch'а, и Execute callsite читает уже из struct.

**Почему это корректно:**
1. На момент helper-вызова `LastDiagnosticReason` содержит ТЕКУЩИЙ verdict reason (только что записанный handler'ом ДО return), не stale.
2. Single source of truth — каждая handle*-функция отвечает за populating `taskEsc.LastDiagnosticReason` на своём path. Execute callsite не дублирует логику чтения reason.
3. **Side effect (intended):** `LastDiagnosticReason` уже сохранён в memory taskEsc даже если handle*-функция вернула `escalationRetry` (не recovery action). На следующем call'е applyRecoveryReset (когда finally придёт rewrite/epic_regen) этот reason **может оказаться stale** — но в этот момент handle*-функция ОПЯТЬ переустановит на свежий перед switch'ом. Net: valid invariant.

**Риск:** stale reason если бы между populate и applyRecoveryReset происходил другой path который читает reason. Аудит: между populate (escalation.go:660 etc.) и call в `r.applyRecoveryReset` (runner.go:2231 etc.) **не существует** path которые читают `taskEsc.LastDiagnosticReason`. Story 31-2 будет читать из этого поля ТОЛЬКО для следующего диагностического вызова, далеко после applyRecoveryReset завершился. Race-free.

**Verdict:** Decision B корректна. Альтернатива (Вариант A) тоже была бы корректной, но менее DRY. Не bug. Closes Critical finding #2.

### Decision C — `DiagnosticDone=true` line 2212 retained (closes HIGH #3)

**В коде:** `runner/runner.go:2212`:
```go
taskEsc.DiagnosticDone = true
r.persistEscalation(TaskHash(taskText), &taskEsc)
if r.Metrics != nil {
    r.Metrics.RecordRetry("exhausted")
}
switch exhaustAction {
case escalationRetry:        // line 2218 — DiagnosticDone остаётся true
    executeAttempts = 0
    continue
case escalationRewrite:      // line 2221 — applyRecoveryReset потом сбросит на false
    ...
    r.applyRecoveryReset(&taskEsc, taskText, "rewrite", taskEsc.LastDiagnosticReason)
    continue
case escalationEpicRegen:    // line 2235 — applyRecoveryReset потом сбросит
    ...
    r.applyRecoveryReset(&taskEsc, taskText, "epic_regen", taskEsc.LastDiagnosticReason)
    continue
case escalationHalt:         // line 2244 — DiagnosticDone остаётся true
    ...
case escalationSkipFindings: // line 2255 — DiagnosticDone остаётся true
    ...
}
```

**Что предлагал initial spec (drafter pre-impl):** удалить `taskEsc.DiagnosticDone = true` на строке 2212 (рекомендация в T6 первого spec'а), потому что helper всё равно установит false и double-write запутывает читателя.

**Что выбрал developer (impl phase):** retained line 2212.

**Causal rationale:**
1. **Critical case:** `escalationRetry` (verdict `continue`) НЕ должен сбросить флаг — диагностика уже была выполнена для этой задачи, retry просто повторяет execute attempts. Если флаг сбросился бы — следующее исчерпание вызвало бы повторную диагностику без recovery action между ними → ломается convergence proof (бюджет тратится на duplicate diag calls).
2. **Critical case:** `escalationHalt` (либо guard tripped, либо verdict explicit halt) → флаг должен зафиксироваться как `true` для history/metrics/state.json чтобы human-reviewer видел что diagnostic был tried.
3. **Critical case:** `escalationSkipFindings` (smoke test disagreement) → задача принимается как clean, флаг неизменен.
4. **Recovery cases:** `escalationRewrite`/`escalationEpicRegen` → `applyRecoveryReset` сбрасывает флаг на false. Net effect: false (что мы и хотим для повторной диагностики на следующем исчерпании).

**Net effect анализ для всех 5 cases EXHAUSTED switch:**

| Case | line 2212 set | helper set | Final |
|---|---|---|---|
| escalationRetry (continue) | `true` | n/a | `true` ✓ (preserved) |
| escalationRewrite | `true` | `false` | `false` ✓ (recovery memory) |
| escalationEpicRegen | `true` | `false` | `false` ✓ (recovery memory) |
| escalationHalt | `true` | n/a | `true` ✓ (history) |
| escalationSkipFindings | `true` | n/a | `true` ✓ (clean accept) |

**Double-write для recovery cases:** `true → persistEscalation save → ... → false → persistEscalation save (через helper)`. Между двумя save'ами state.json содержит `DiagnosticDone=true` эфемерно. На filesystem level это не повреждает данные (best-effort save), на correctness level — последний save побеждает.

**Альтернатива «удалить line 2212»:** была бы корректна для escalationRetry/Halt/SkipFindings (флаг бы оставался от предыдущего set'а handleExhausted) — НО **только если** handleExhausted внутри сам ставил флаг до возврата. Handler в HEAD `4e23f40` **НЕ устанавливает** флаг внутри (см. `runner/escalation.go:611-705`). Поэтому без line 2212 все 5 case'ов имели бы DiagnosticDone в исходном состоянии (false, если никто раньше не выставил) → ломается invariant «после диагностики флаг true».

**Verdict:** Decision C корректна. Double-write эфемерен и не bug; pre-impl-spec рекомендация удалить была upper-bound оптимизацией без анализа всех 5 case'ов. Closes HIGH finding #3.

---

## Validator findings closure

> Validator провёл review initial spec'а `30ad75d` и вернул **CHANGES-REQUIRED** с 4 findings. Все findings — следствия того что initial spec был pre-implementation, а production уже был in HEAD.

| Finding | Severity | Resolution в re-drafted spec |
|---|---|---|
| **#1** Validate range `[0, 10]` vs spec'нутый `[1, 10]` | CRITICAL | **Decision A** в Dev Notes — детальный rationale + AC-19 табличный с 0-valid case. Закрыто. |
| **#2** `reason` параметр через struct field, не локальная переменная | CRITICAL | **Decision B** в Dev Notes — race-free analysis + DRY justification. Закрыто. |
| **#3** `DiagnosticDone=true line 2212` retained, не удалён | HIGH | **Decision C** в Dev Notes — net-effect анализ для всех 5 case'ов EXHAUSTED switch'а. Закрыто. |
| **#4** Spec описывает «add»/«implement», но код уже в HEAD | MEDIUM | **Existing implementation status секция** + Tasks T2-T10 переформулированы как gating-checks. Закрыто. |

---

## Testing Plan

### Unit tests (~14 functions)

См. таблицу в Existing implementation status. Все тесты в HEAD `4e23f40` зелёные.

**Naming convention:**
- `TestExecute_*` — Execute method of Runner.
- `TestHandleExhausted_*` — handleExhausted func.
- `TestConfig_Defaults_*` / `TestConfig_Validate_*` — Type=Config, Method-like.
- `TestLoadEscalationState_*` / `TestPersistEscalation_*` — package-level / unexported funcs (test names use exported form).

### Regression / sanity gates

Подтверждены developer'ом в commit `4e23f40`:
- `go test ./runner/... -run TestHandleFilterToZero -count=1` → 4 existing тесты PASS (AC-25).
- `go test ./runner/... -count=1` → полный пакет включая Story 28-6 review tests, Story D.* decompose tests.
- `go test ./... -count=1` → все 8+ пакетов.

### Symmetric assertions

- AC-11..AC-14 / AC-15-16: positive (rewrite/epic_regen reset counter) / negative (retry/decompose НЕ reset).
- AC-22 / AC-23: pre-v3.2 migration applies / v3.2+ legitimate state preserved.
- AC-21 / AC-22: zero-value parsing vs migration application.
- AC-18 boundary: counter==MaxRecoveryAttempts → halt; counter==MaxRecoveryAttempts-1 → diag invoked (implicit через AC-11..AC-14 которые setup counter=0 и handler работает normally).

### Production code claim verification (per Story D.5 + Epic 29+30 retro)

Reviewer обязан **открыть файлы** и независимо подтвердить:

1. `grep -n "applyRecoveryReset" runner/runner.go` → **8 hits** на 2231/2239/2561/2568/2944/2951/3068/3077.
2. `escalationRetry` callsites НЕ содержат `applyRecoveryReset` (negative grep).
3. `runner/runner.go:2212` `taskEsc.DiagnosticDone = true` присутствует — намеренно retained per Decision C.
4. Migration block в `runner/escalation.go:1874-1886` срабатывает только при `te.StateVersion == 0`.
5. `persistEscalation` `runner/runner.go:963` — первая мутация в функции (после `log := r.logger()`).
6. `config/defaults.yaml:48` содержит `max_recovery_attempts: 3`.
7. **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS до PASS verdict (per memory rule `feedback_atomic_commits_per_story`).

## References

- [Source: docs/epics/epic-31-diagnostic-recovery-stories.md#Story 31-1] — canonical AC-1..AC-23 + Tasks T1..T11.
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md] — Final v3.4 design doc (4 итерации: v3.0→v3.1→v3.2→v3.3→v3.4).
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md#v3.3 Patch summary] — StateVersion sentinel rationale, taskText parameter rationale.
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md#v3.4 Patch summary] — LOW #3 persistEscalation T-task.
- [Source: HEAD `4e23f40`] — Story 31-1 implementation commit.
- [Source: docs/sprint-artifacts/30-1-sub-agent-prompts-external-references.md] — Pattern для story-spec структуры.
- [Source: .claude/rules/code-quality-patterns.md] — Helper composition, DRY constraints, Doc-comment claims must match.
- [Source: .claude/rules/test-naming-structure.md] — Test<Type>_<Method>_<Scenario> convention.
- [Source: .claude/rules/test-assertions-base.md] — Symmetric pair assertions, table-driven tests.
- [Source: .claude/rules/test-error-patterns.md] — Inner error verification, test ALL error paths.
- [Source: CLAUDE.md#Architecture Rules] — Dependency direction, Config parsed once / passed by pointer.
- [Source: memory/feedback_atomic_commits_per_story.md] — Atomic commit per story; clean-checkout build verification.

### Prerequisites

- Никаких prerequisite stories из Epic 31 (Story 31-1 — Phase 1 foundation, completed).
- Эпики 28-30 уже merged.

### Downstream impact

Все 3 follow-up stories Epic 31 потребляют foundation Story 31-1:
- **Story 31-2** depends on `LastDiagnosticVerdict`, `LastDiagnosticReason`, `RecoveryAttempts` fields — для rich factual context в diagnostic.md.
- **Story 31-3** depends on `RecoveryAttempts` для symmetric `handleStuck` economic guard. Будет extract'ить общий `runDiagnosticAndRoute` helper.
- **Story 31-4** depends on `RecoveryAttempts` для выбора tier модели диагностики (Haiku → Sonnet → Opus).

После Story 31-1 in-flight runs с pre-v3.2 state.json получают шанс на повторную диагностику через миграционный блок. До Story 31-2 диагностика всё ещё работает на старом промпте; structural fix (повторное срабатывание) — самое важное.

### Production code change actual

| Файл | Изменения | Объём (4e23f40 stat) |
|---|---|---|
| `config/config.go` | struct field + const + applyEscalationDefaults case + Validate case | +23 строк |
| `config/config_test.go` | 2 новых теста (Defaults + Validate табличный) | +70 строк |
| `config/defaults.yaml` | 1 новый ключ | +1 строка |
| `runner/escalation.go` | const + 4 struct fields + helper applyRecoveryReset + economic guard + 3× LastDiagnosticReason populate + migration block | +112 строк |
| `runner/escalation_test.go` | 2 helper'а + 14 unit тестов + adaptation existing persistence tests | +387 строк |
| `runner/runner.go` | persistEscalation 1-line + 8 callsite (4 ветки × 2 verdict) | +29 / -2 строк |

**Total commit:** 6 файлов, +620 / -2 строк.
