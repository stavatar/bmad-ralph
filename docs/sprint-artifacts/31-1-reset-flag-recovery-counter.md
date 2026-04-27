# Story 31-1: Reset diagnostic flag + recovery counter convergence

Status: validated (synced с HEAD `29b1ac7` — final)

> **Note про статус (3 итерации pipeline'а).** Initial spec написан pre-implementation (`30ad75d`); developer закоммитил initial impl (`4e23f40`) до validator review; затем drafter сделал post-impl re-draft (`a23ff59`) фиксируя 3 расхождения как Design decisions A/B/C accepted-with-rationale; затем developer закоммитил **fix-commit `29b1ac7 fix(runner): Story 31-1 — sync с validated spec`** который **строго привёл** production код к initial spec'у. Расхождений между spec'ом и production кодом больше нет. Текущий документ — round 3 re-draft: file:line обновлены под HEAD `29b1ac7`, секция Design decisions переименована и сокращена до «rejected — fixed in 29b1ac7».

## Story

Как пользователь Ralph, столкнувшийся с задачей которая исчерпала свои попытки выполнения (10/10 attempts) на нескольких циклах подряд (incident `app.ts` на codeLearnPlatform 2026-04-27),
я хочу чтобы после каждого нетривиального действия восстановления (`escalationRewrite`/`escalationEpicRegen` из любой ветки эскалации) счётчик `RecoveryAttempts` инкрементировался, флаг `DiagnosticDone` сбрасывался, а на следующем исчерпании снова срабатывала диагностика — пока бюджет `MaxRecoveryAttempts` не исчерпан,
чтобы вторая (третья, …) диагностика получала возможность выбрать другой verdict (через богатый контекст из Story 31-2), и сходимость гарантировалась экономическим лимитом, а не архитектурными правилами в промпте.

## Existing implementation status

**Все элементы Story 31-1 реализованы в двух commit'ах:**
- `4e23f40 feat(runner): Story 31-1 — reset DiagnosticDone + RecoveryAttempts economic budget` (initial impl)
- `29b1ac7 fix(runner): Story 31-1 — sync с validated spec` (fix-commit, 6 расхождений против spec'а закрыты)

Listing с file:line из HEAD `29b1ac7`:

### `runner/escalation.go` (4e23f40 +112 строк, 29b1ac7 -15 строк = net +97)

| Артефакт | File:line (HEAD) | Назначение |
|---|---|---|
| Const `CurrentEscalationStateVersion = 1` | `runner/escalation.go:127` | Migration sentinel; persistEscalation всегда устанавливает; LoadEscalationState детектит pre-v3.2 как `StateVersion==0` |
| `TaskEscalation.StateVersion int` | `runner/escalation.go:149` | json:"state_version"; 0=pre-v3.2, 1=v3.2+ |
| `TaskEscalation.RecoveryAttempts int` | `runner/escalation.go:150` | json:"recovery_attempts"; counter для economic budget |
| `TaskEscalation.LastDiagnosticVerdict string` | `runner/escalation.go:151` | json:"last_diagnostic_verdict"; используется Story 31-2 (Previous Recovery section в diagnostic.md) |
| `TaskEscalation.LastDiagnosticReason string` | `runner/escalation.go:152` | json:"last_diagnostic_reason"; диагностическая память для следующего вызова |
| Helper `applyRecoveryReset(taskEsc, taskText, verdict, reason)` | `runner/escalation.go:583` | Mutates DiagnosticDone=false / RecoveryAttempts++ / verdict / reason; persistEscalation. taskText параметром (не из struct). Doc-comment перечисляет 4 callsite |
| Economic guard в `handleExhausted` | `runner/escalation.go:614-622` | `if r.Cfg.MaxRecoveryAttempts > 0 && taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts → return escalationHalt`. Размещён ДО gather-context (экономия Haiku-вызова). **Условие `> 0`** оставлено защитой для hand-built test Configs со zero-value (validates strict с MaxRecoveryAttempts=3 default через applyEscalationDefaults) |
| ~~`LastDiagnosticReason` populate в `handleExhausted/Spinning/FilterToZero`~~ | ~~`runner/escalation.go:660/728/794`~~ | **Удалены fix-commit'ом `29b1ac7`** — это был workaround initial impl'а; spec Variant A: reason передаётся локально в Execute callsite (см. Decision B closure ниже) |
| Migration block в `LoadEscalationState` | `runner/escalation.go:1859-1871` | `for hash, te := range sf.Tasks { if te.StateVersion == 0 { reset DiagnosticDone, bump StateVersion } }`; лог в stderr через `fmt.Fprintf` |

### `runner/runner.go` (4e23f40 +29/-2, 29b1ac7 +/- сдвиги без net change)

| Артефакт | File:line (HEAD `29b1ac7`) | Назначение |
|---|---|---|
| `persistEscalation` mutation: `taskEsc.StateVersion = CurrentEscalationStateVersion` | `runner/runner.go:963` (после `log := r.logger()`) | Гарантирует что любой save обновляет StateVersion → LoadEscalationState отличает legitimate v3.2+ states от pre-v3.2 |
| **EXHAUSTED — escalationRewrite callsite** | `runner/runner.go:2237` | `r.applyRecoveryReset(&taskEsc, taskText, "rewrite", "")` — пустая строка (Variant A; handleExhausted не возвращает reason из своей сигнатуры) |
| **EXHAUSTED — escalationEpicRegen callsite** | `runner/runner.go:2245` | `r.applyRecoveryReset(&taskEsc, taskText, "epic_regen", "")` |
| **HIGH_FILL_PCT — escalationRewrite callsite** | `runner/runner.go:2568` | `r.applyRecoveryReset(&taskEsc, taskText, "rewrite", reason)` — `reason` локальная переменная из ftzDiag.Reason |
| **HIGH_FILL_PCT — escalationEpicRegen callsite** | `runner/runner.go:2575` | symmetric, `epic_regen` |
| **FILTER_TO_ZERO — escalationRewrite callsite** | `runner/runner.go:2952` | symmetric с `reason` локальной |
| **FILTER_TO_ZERO — escalationEpicRegen callsite** | `runner/runner.go:2959` | symmetric |
| **SPINNING — escalationRewrite callsite** | `runner/runner.go:3078` | `r.applyRecoveryReset(&taskEsc, taskText, "rewrite", "")` — пустая строка (handleSpinning не возвращает reason) |
| **SPINNING — escalationEpicRegen callsite** | `runner/runner.go:3087` | symmetric, `epic_regen` |
| ~~Старая строка `taskEsc.DiagnosticDone = true`~~ | ~~`runner/runner.go:2212`~~ | **Удалена fix-commit'ом `29b1ac7`** — `applyRecoveryReset` единственный источник DiagnosticDone management; для escalationRetry/Halt/SkipFindings (где helper НЕ вызывается) флаг остаётся в исходном состоянии. Comment block 2212-2218 в HEAD объясняет rationale (см. Decision C closure ниже) |

**Verify через grep (HEAD `29b1ac7`):**
```
$ grep -n "applyRecoveryReset" runner/runner.go
2237: ... "rewrite", "")
2245: ... "epic_regen", "")
2568: ... "rewrite", reason)
2575: ... "epic_regen", reason)
2952: ... "rewrite", reason)
2959: ... "epic_regen", reason)
3078: ... "rewrite", "")
3087: ... "epic_regen", "")
```
**8 occurrences** = 4 callsite × 2 verdict = соответствует AC-6 (Story D.3 enum-switch-completeness invariant). **Reason plumbing — Variant A spec'а:** EXHAUSTED/SPINNING передают `""`, FILTER_TO_ZERO/HIGH_FILL_PCT передают локальную `reason`.

### `config/config.go` + `defaults.yaml` (4e23f40 +24, 29b1ac7 strict-bound fix)

| Артефакт | File:line (HEAD `29b1ac7`) | Назначение |
|---|---|---|
| `Config.MaxRecoveryAttempts int` | `config/config.go:110` | yaml:"max_recovery_attempts"; default 3; range strict `[1, 10]` (см. Decision A closure) |
| Const `DefaultMaxRecoveryAttempts = 3` | `config/config.go:159` | Default value |
| `applyEscalationDefaults`: `0 → DefaultMaxRecoveryAttempts` | `config/config.go:241-243` | Зануляет zero-value до Validate (production Load chain). Hand-built test Configs в config_test.go, runner_test.go, escalation_test.go обновлены добавлением `MaxRecoveryAttempts: 3` (~12 fixtures, fix-commit `29b1ac7`) |
| `Validate`: range strict `< 1 \|\| > 10` | `config/config.go:507-508` | **Strict bound** (изменено fix-commit'ом с `< 0 \|\| > 10`). Error message: `"max_recovery_attempts must be in [1, 10], got %d"`. AC-20 табличный тест корректно отрабатывает `0 invalid` |
| `defaults.yaml:47` | `config/defaults.yaml:47` | `max_recovery_attempts: 3` (переставлен fix-commit'ом с line 48 на line 47 — после `max_decompose_depth: 3` line 46, перед `decompose_branch_factor: 4` line 48) |

### Тесты (`runner/escalation_test.go` 4e23f40 +387 + 29b1ac7 +69, `config/config_test.go` +70 + adapted ~12 fixtures)

| Test name | File:line (HEAD `29b1ac7`) | Maps to AC |
|---|---|---|
| `runnerForRecoveryResetTest` (helper) | `runner/escalation_test.go:3540` | shared setup для AC-10..AC-14 tests |
| `assertRecoveryReset` (helper) | `runner/escalation_test.go:3557` | shared invariant для AC-10..AC-14 + AC-22.5 cross-cut |
| **`TestApplyRecoveryReset_RoundTrip`** | `runner/escalation_test.go` (added by `29b1ac7`) | **AC-10** — round-trip helper: in-memory mutation + persist + load = identical 4 fields + StateVersion=CurrentEscalationStateVersion |
| `TestExecute_DiagnosticDoneReset_AfterRewrite_FromExhausted` | `:3589` | AC-10/AC-11 (rewrite path) |
| `TestExecute_DiagnosticDoneReset_AfterEpicRegen_FromExhausted` | `:3606` | AC-11 (epic_regen path) |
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
| `TestConfig_Validate_MaxRecoveryAttemptsLimits` | `config/config_test.go:2370+` | AC-19 (табличный 6 кейсов; **0 invalid** per fix-commit `29b1ac7` strict bound) |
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
- `runner/escalation.go:611` — `handleExhausted` body (точка economic-budget guard на :614-622 в HEAD `29b1ac7`).
- `runner/escalation.go:1840` — `LoadEscalationState` (точка migration block на :1859-1871 в HEAD `29b1ac7`).
- `runner/runner.go:961` — `persistEscalation` declaration; mutation на :963 в HEAD `29b1ac7`.

## Acceptance Criteria

### Структурные изменения (AC-1..AC-9)

**AC-1 (TaskEscalation extension):** `runner/escalation.go:142-160` `TaskEscalation` struct содержит 4 новых json-сериализуемых поля (`StateVersion`, `RecoveryAttempts`, `LastDiagnosticVerdict`, `LastDiagnosticReason`). Const `CurrentEscalationStateVersion = 1` объявлена на `runner/escalation.go:127`.

**AC-2 (config):** `config.Config.MaxRecoveryAttempts int` (`config/config.go:110`) + `DefaultMaxRecoveryAttempts = 3` (`config/config.go:159`) + default-fill в `applyEscalationDefaults` (`config/config.go:241-243`) + Validate range strict `[1, 10]` (`config/config.go:507-508`) присутствуют (HEAD `29b1ac7` после fix-commit'а).

**AC-3 (defaults.yaml):** `config/defaults.yaml:47` содержит `max_recovery_attempts: 3` (после `max_decompose_depth: 3`, перед `decompose_branch_factor: 4`).

**AC-4 (LoadEscalationState backward compat):** `LoadEscalationState` (`runner/escalation.go:1840`) корректно восстанавливает 4 новых поля. Старый state.json без новых полей даёт zero-value (`StateVersion=0`, `RecoveryAttempts=0`, `LastDiagnosticVerdict=""`, `LastDiagnosticReason=""`). После migration-блока (см. AC-9) `StateVersion` принудительно становится `CurrentEscalationStateVersion=1`.

**AC-5 (helper):** `runner/escalation.go:583` содержит `func (r *Runner) applyRecoveryReset(taskEsc *TaskEscalation, taskText, verdict, reason string)`. Mutates DiagnosticDone=false / RecoveryAttempts++ / LastDiagnosticVerdict / LastDiagnosticReason, затем `r.persistEscalation(TaskHash(taskText), taskEsc)`. Doc-comment (escalation.go:559-582) явно перечисляет 4 callsite и semantics для escalationDecompose.

**AC-6 (4 callsite в Execute loop):** `applyRecoveryReset` вызывается в **четырёх** Execute-loop callsite'ах для **каждого** из исходов `escalationRewrite` И `escalationEpicRegen`. Точные line numbers (HEAD `29b1ac7`): **2237/2245** (EXHAUSTED), **2568/2575** (HIGH_FILL_PCT), **2952/2959** (FILTER_TO_ZERO), **3078/3087** (SPINNING). Verify: `grep -c "applyRecoveryReset" runner/runner.go` → **8**. **Reason argument:** EXHAUSTED/SPINNING передают `""`; FILTER_TO_ZERO/HIGH_FILL_PCT передают локальную `reason` (Variant A spec'а — Decision B closure ниже).

**AC-7 (negative invariant — НЕ инкрементировать):** Execute loop **НЕ вызывает** `applyRecoveryReset` для:
- `escalationRetry` / `escalationContinue` / `escalationSkipFindings` — контекст не изменился (retry) или задача принята как clean (skipFindings).
- Когда handle*-функция вернула `escalationRetry` потому что внутренний `RunDiagnostic` дал verdict `decompose` (handleDecompose выполнен внутри, родительская задача исчезла).

**AC-8 (economic guard в handleExhausted):** `runner/escalation.go:614-622` (HEAD `29b1ac7`) содержит:
```go
if r.Cfg.MaxRecoveryAttempts > 0 && taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
    log.Warn("[escalation] max recovery attempts reached, halting for human review",
        "attempts", fmt.Sprintf("%d", taskEsc.RecoveryAttempts),
        "last_verdict", taskEsc.LastDiagnosticVerdict,
    )
    return escalationHalt, nil
}
```
Размещён ПОСЛЕ `log := r.logger()` и ДО gather-context block. Условие `MaxRecoveryAttempts > 0` сохранено защитой для hand-built test Configs (Validate теперь strict `[1, 10]`, но guard сохраняет gracefulность при тестах где Validate не вызывался).

**AC-9 (migration через StateVersion sentinel):** `runner/escalation.go:1859-1871` (HEAD `29b1ac7`) содержит:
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

**AC-20:** `TestConfig_Validate_MaxRecoveryAttemptsLimits` (`config/config_test.go:2370+`) — табличный, 6 кейсов: `-1` invalid, **`0` invalid** (strict lower bound per fix-commit `29b1ac7`), `1` valid (boundary), `3` valid, `10` valid (boundary), `11` invalid. Соответствует canonical Epic spec AC-20.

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

- [x] **T6 (gating: 4 callsite в Execute loop + DiagnosticDone removal):** Verify через `grep -n "applyRecoveryReset" runner/runner.go` → 8 occurrences на ожидаемых line numbers (HEAD `29b1ac7`): 2237/2245/2568/2575/2952/2959/3078/3087. Каждый случай содержит правильный verdict literal (`"rewrite"` или `"epic_regen"`) и reason как `""` (EXHAUSTED/SPINNING) или локальный `reason` (FTZ/HFP). **Старая строка `taskEsc.DiagnosticDone = true` на runner.go:2212 удалена fix-commit'ом** (заменена comment block 2212-2218 объясняющим rationale).

- [x] **T7 (gating: LoadEscalationState migration):** Verify `runner/escalation.go:1859-1871` migration block (HEAD `29b1ac7`). Лог через `fmt.Fprintf(os.Stderr)`. Doc-comment (`runner/escalation.go:1827-1839`) описывает migration semantics.

- [x] **T8 (gating: persistEscalation StateVersion):** Verify `runner/runner.go:963` — `taskEsc.StateVersion = CurrentEscalationStateVersion` ПОСЛЕ `log := r.logger()`, ДО state-map load. Doc-comment (`runner/runner.go:953-960`) описывает rationale.

- [x] **T9 (gating: handleExhausted economic guard):** Verify `runner/escalation.go:614-622` (HEAD `29b1ac7`). Условие `MaxRecoveryAttempts > 0 && RecoveryAttempts >= MaxRecoveryAttempts`. Логика размещена ПОСЛЕ `log := r.logger()`, ДО gather-context block. Doc-comment (`runner/escalation.go:606-610`) описывает rationale.

- [x] **T10 (gating: tests AC-10..AC-22.6):** Verify 14+ unit тестов в `runner/escalation_test.go:3540-3909` и `config/config_test.go:2352-2400`. Через grep:
  ```
  grep -E "^func Test(Execute_DiagnosticDoneReset|Execute_DiagnosticDoneNotReset|HandleExhausted_MaxRecoveryAttemptsReached|LoadEscalationState_(OldFormat|PreV32|V32)|PersistEscalation_AlwaysSetsStateVersion|Config_(Defaults|Validate)_MaxRecoveryAttempts)" runner/escalation_test.go config/config_test.go
  ```
  Должно вернуть **≥14 функций** (точное число зависит от того, как validator/reviewer считает).

- [x] **T11 (toolchain green):** Подтверждено developer'ом в `4e23f40` + `29b1ac7` commit messages и validator clean-checkout test (round 2):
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

## Design decisions резолвированы в impl phase

> Initial impl `4e23f40` содержал 3 расхождения с initial spec'ом, которые drafter post-impl re-draft (`a23ff59`) зафиксировал как Decision A/B/C **accepted-with-rationale**. Затем developer закоммитил **fix-commit `29b1ac7`** который **строго привёл** код к initial spec'у. Все 3 decisions теперь — **rejected — fixed in 29b1ac7**. Strict spec compliance.

### Decision A — Validate range strict `[1, 10]` (rejected — fixed in `29b1ac7`)

**Initial impl `4e23f40`** имел `< 0 || > 10` (range фактически `[0, 10]`, mirroring `MaxDecomposeDepth` pattern). Drafter post-impl re-draft (`a23ff59`) зафиксировал это как accepted-with-rationale (defer'нутый zero handled через applyEscalationDefaults).

**Fix-commit `29b1ac7` пересмотрел и привёл к strict `< 1 || > 10`** per canonical Epic AC-20:

```go
// config/config.go:507-508 в HEAD 29b1ac7
if c.MaxRecoveryAttempts < 1 || c.MaxRecoveryAttempts > 10 {
    return fmt.Errorf("config: validate: max_recovery_attempts must be in [1, 10], got %d", c.MaxRecoveryAttempts)
}
```

**Side-effect:** ~12 hand-built test Configs в `config_test.go`, `runner_test.go`, `escalation_test.go` дополнены fix-commit'ом — добавлено `MaxRecoveryAttempts: 3` в minimal valid Config fixtures (иначе `Config{}` zero-value не проходил Validate post-fix).

**AC-20 табличный тест (`config/config_test.go:2392-2397`):**

| Case | Value | Result |
|---|---|---|
| `negative -1 rejected` | -1 | Validate error |
| `zero rejected (strict lower bound)` | 0 | **Validate error** |
| valid 1 (boundary) | 1 | OK |
| valid 3 (default) | 3 | OK |
| valid 10 (boundary) | 10 | OK |
| `eleven rejected (above max)` | 11 | Validate error |

**Verdict:** strict-bound — более жёсткое соответствие Epic AC-20. Closes Critical finding #1 **через code fix** (не через documentation).

### Decision B — `reason` plumbing Variant A (rejected — fixed in `29b1ac7`)

**Initial impl `4e23f40`** unify'ил reason через `taskEsc.LastDiagnosticReason` struct field: handle*-функция (handleExhausted/handleSpinning/handleFilterToZero) кэшировала `result.Reason` на struct ДО switch'а, и все 4 Execute callsite читали из struct. Drafter post-impl re-draft зафиксировал как accepted-with-rationale (DRY, race-free).

**Fix-commit `29b1ac7` пересмотрел и привёл к initial spec'у Variant A:**
- EXHAUSTED/SPINNING передают `""` (пустую строку): `r.applyRecoveryReset(&taskEsc, taskText, "rewrite", "")`. handleExhausted/handleSpinning не возвращают reason из своей сигнатуры; LastDiagnosticReason остаётся пустым до Story 31-3 (extract `runDiagnosticAndRoute`).
- FILTER_TO_ZERO/HIGH_FILL_PCT передают локальную `reason` переменную: `r.applyRecoveryReset(&taskEsc, taskText, "rewrite", reason)`. `reason` уже доступна в скоупе через `ftzDiag.Reason` (FTZ) или аналог HFP.
- **Удалены 3 stores `taskEsc.LastDiagnosticReason = result.Reason`** в handle*-функциях (escalation.go диф `-15` строк).

**Verdict:** Variant A — более явное покрытие AC, нет implicit struct mutation в handler. Closes Critical finding #2 **через code fix**.

### Decision C — `DiagnosticDone=true` line removal (rejected — fixed in `29b1ac7`)

**Initial impl `4e23f40`** оставил старую строку `taskEsc.DiagnosticDone = true` на `runner/runner.go:2212`. Drafter post-impl re-draft зафиксировал как accepted-with-rationale (net-effect анализ для 5 case'ов: для retry/halt/skipFindings флаг сохраняется как true для history; для rewrite/epic_regen helper сбрасывает на false).

**Fix-commit `29b1ac7` пересмотрел и удалил строку** per spec T6 + Reviewer §3. `applyRecoveryReset` теперь **единственный источник** управления флагом DiagnosticDone.

**В HEAD `29b1ac7`** (`runner/runner.go:2212-2218`) на месте удалённой строки — comment block:
```go
// Story 31-1 (Epic 31): DiagnosticDone is now managed by applyRecoveryReset
// (which clears the flag on rewrite/epic_regen). For escalationRetry the
// flag remains in its prior state (no recovery action took place);
// for rewrite/epic_regen the helper resets it to false so the next
// exhaustion re-triggers diagnostic within the MaxRecoveryAttempts budget.
// Old code (pre-31-1) set DiagnosticDone=true here to make the diagnostic
// fire only once per task — that line is removed; convergence is now bounded
// by RecoveryAttempts >= MaxRecoveryAttempts in handleExhausted (AC-8).
```

**Net-effect анализ для 5 case'ов EXHAUSTED switch (HEAD `29b1ac7`):**

| Case | initial state | helper set | Final |
|---|---|---|---|
| escalationRetry (continue) | preserved (true if prior set) | n/a | preserved ✓ |
| escalationRewrite | preserved | `false` | `false` ✓ (recovery memory: re-fire on next exhaust) |
| escalationEpicRegen | preserved | `false` | `false` ✓ |
| escalationHalt | preserved | n/a | preserved ✓ |
| escalationSkipFindings | preserved | n/a | preserved ✓ |

**Старый pre-31-1 invariant «set once permanently» сломан намеренно** (CRITICAL #4 v3.2 — без этого второе исчерпание не вызывало диагностику). Convergence теперь bounded **исключительно** через `RecoveryAttempts >= MaxRecoveryAttempts` в `handleExhausted` (AC-8). Developer прогнал `TestRunner_Execute_ExhaustedDiagnosticContinue` adapted под новое поведение (`diagnosticCount=2` вместо `1` pre-31-1) — diagnostic фактически вызывается на каждом исчерпании пока RecoveryAttempts < budget.

**Verdict:** removal — более чистая single-source-of-truth архитектура. Closes HIGH finding #3 **через code fix**.

---

## Validator findings closure

> Validator провёл review initial spec'а `30ad75d` и вернул **CHANGES-REQUIRED** с 4 findings. Round 1 (drafter `a23ff59`) закрыл их **через documentation** (Decision A/B/C accepted-with-rationale в Dev Notes). Round 2 (developer fix-commit `29b1ac7`) закрыл их **через code fix** — strict spec compliance.

| Finding | Severity | Round 1 resolution (`a23ff59`) | Round 2 resolution (`29b1ac7`) — final |
|---|---|---|---|
| **#1** Validate range `[0, 10]` vs spec'нутый `[1, 10]` | CRITICAL | Decision A accepted-with-rationale (defer'нутый zero handled через applyEscalationDefaults) | **Code fix:** Validate strict `< 1 \|\| > 10`; ~12 hand-built fixtures обновлены. Spec compliance |
| **#2** `reason` параметр через struct field, не локальная переменная | CRITICAL | Decision B accepted-with-rationale (DRY single-source-of-truth) | **Code fix:** Variant A — `""` для EXHAUSTED/SPINNING, локальная `reason` для FTZ/HFP. Удалены 3 stores `LastDiagnosticReason = result.Reason` |
| **#3** `DiagnosticDone=true line 2212` retained, не удалён | HIGH | Decision C accepted-with-rationale (net-effect анализ для 5 case'ов) | **Code fix:** строка удалена; comment block 2212-2218 объясняет rationale. `applyRecoveryReset` единственный источник DiagnosticDone management |
| **#4** Spec описывает «add»/«implement», но код уже в HEAD | MEDIUM | Existing implementation status секция + Tasks T2-T10 переформулированы как gating-checks | Не требует code fix; spec остаётся в gating-checks форме |

**Round 2 — final:** все 4 finding'а закрыты через **более строгое соответствие AC** (code fix > documentation accommodation).

---

## Testing Plan

### Unit tests (~14 functions)

См. таблицу в Existing implementation status. Все тесты в HEAD `29b1ac7` зелёные (включая `TestApplyRecoveryReset_RoundTrip` добавленный fix-commit'ом и adapted `TestRunner_Execute_ExhaustedDiagnosticContinue` под новое diagnostic re-fire поведение).

**Naming convention:**
- `TestExecute_*` — Execute method of Runner.
- `TestHandleExhausted_*` — handleExhausted func.
- `TestConfig_Defaults_*` / `TestConfig_Validate_*` — Type=Config, Method-like.
- `TestLoadEscalationState_*` / `TestPersistEscalation_*` — package-level / unexported funcs (test names use exported form).

### Regression / sanity gates

Подтверждены developer'ом в commit'ах `4e23f40` + `29b1ac7` (clean-checkout build verification round 2):
- `go test ./runner/... -run TestHandleFilterToZero -count=1` → 4 existing тесты PASS (AC-25).
- `go test ./runner/... -count=1` → полный пакет включая Story 28-6 review tests, Story D.* decompose tests, **adapted** `TestRunner_Execute_ExhaustedDiagnosticContinue` (diagnosticCount=2 после Story 31-1 invariant change).
- `go test ./config/... -count=1` → ~12 hand-built fixtures дополнены `MaxRecoveryAttempts: 3` для прохождения strict Validate.
- `go test ./... -count=1` → все 8+ пакетов.

### Symmetric assertions

- AC-11..AC-14 / AC-15-16: positive (rewrite/epic_regen reset counter) / negative (retry/decompose НЕ reset).
- AC-22 / AC-23: pre-v3.2 migration applies / v3.2+ legitimate state preserved.
- AC-21 / AC-22: zero-value parsing vs migration application.
- AC-18 boundary: counter==MaxRecoveryAttempts → halt; counter==MaxRecoveryAttempts-1 → diag invoked (implicit через AC-11..AC-14 которые setup counter=0 и handler работает normally).

### Production code claim verification (per Story D.5 + Epic 29+30 retro)

Reviewer обязан **открыть файлы** и независимо подтвердить (HEAD `29b1ac7`):

1. `grep -n "applyRecoveryReset" runner/runner.go` → **8 hits** на 2237/2245/2568/2575/2952/2959/3078/3087. EXHAUSTED/SPINNING передают `""`; FTZ/HFP передают локальную `reason`.
2. `escalationRetry` callsites НЕ содержат `applyRecoveryReset` (negative grep).
3. `runner/runner.go:2212-2218` — comment block (НЕ строка `taskEsc.DiagnosticDone = true`); строка удалена fix-commit'ом per Decision C.
4. Migration block в `runner/escalation.go:1859-1871` срабатывает только при `te.StateVersion == 0`.
5. `persistEscalation` `runner/runner.go:963` — первая мутация в функции (после `log := r.logger()`).
6. `config/defaults.yaml:47` содержит `max_recovery_attempts: 3` (line 47, не 48).
7. `config/config.go:507` — Validate strict `< 1 || > 10` (НЕ `< 0 || > 10`).
8. **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS до PASS verdict (per memory rule `feedback_atomic_commits_per_story`).

## References

- [Source: docs/epics/epic-31-diagnostic-recovery-stories.md#Story 31-1] — canonical AC-1..AC-23 + Tasks T1..T11.
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md] — Final v3.4 design doc (4 итерации: v3.0→v3.1→v3.2→v3.3→v3.4).
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md#v3.3 Patch summary] — StateVersion sentinel rationale, taskText parameter rationale.
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md#v3.4 Patch summary] — LOW #3 persistEscalation T-task.
- [Source: HEAD `4e23f40`] — Story 31-1 initial implementation commit.
- [Source: HEAD `29b1ac7`] — Story 31-1 fix-commit (sync с validated spec; strict spec compliance, 6 расхождений закрыты).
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

### Production code change actual (cumulative `4e23f40` + `29b1ac7`)

`4e23f40` initial: 6 файлов, +620 / -2 строк. `29b1ac7` fix: 7 файлов, +134 / -55 строк (включая ~12 fixture updates в config_test/runner_test/escalation_test).

| Файл | Изменения | Объём (4e23f40 stat) |
|---|---|---|
| `config/config.go` | struct field + const + applyEscalationDefaults case + Validate case | +23 строк |
| `config/config_test.go` | 2 новых теста (Defaults + Validate табличный) | +70 строк |
| `config/defaults.yaml` | 1 новый ключ | +1 строка |
| `runner/escalation.go` | const + 4 struct fields + helper applyRecoveryReset + economic guard + 3× LastDiagnosticReason populate + migration block | +112 строк |
| `runner/escalation_test.go` | 2 helper'а + 14 unit тестов + adaptation existing persistence tests | +387 строк |
| `runner/runner.go` | persistEscalation 1-line + 8 callsite (4 ветки × 2 verdict) | +29 / -2 строк |

**Total commit:** 6 файлов, +620 / -2 строк.
