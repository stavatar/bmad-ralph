# Story 31-1: Reset diagnostic flag + recovery counter convergence

Status: drafted

## Story

Как пользователь Ralph, столкнувшийся с задачей которая исчерпала свои попытки выполнения (10/10 attempts) на нескольких циклах подряд (incident `app.ts` на codeLearnPlatform 2026-04-27),
я хочу чтобы после каждого нетривиального действия восстановления (`escalationRewrite`/`escalationEpicRegen` из любой ветки эскалации) счётчик `RecoveryAttempts` инкрементировался, флаг `DiagnosticDone` сбрасывался, а на следующем исчерпании снова срабатывала диагностика — пока бюджет `MaxRecoveryAttempts` не исчерпан,
чтобы вторая (третья, …) диагностика получала возможность выбрать другой verdict (через богатый контекст из Story 31-2), и сходимость гарантировалась экономическим лимитом, а не архитектурными правилами в промпте.

## Контекст

### Триггер story

Запуск ralph на `codeLearnPlatform` 2026-04-27 застрял на задаче `app.ts rewrite`. Поведение:

1. Первое исчерпание (10/10 attempts) → `handleExhausted` → `RunDiagnostic` (Haiku) → verdict `rewrite`.
2. `handleRewrite` сгенерировал новый текст задачи. Установлен `taskEsc.DiagnosticDone = true`.
3. Счётчик `executeAttempts` сброшен → новый цикл выполнения той же (теперь переписанной) задачи.
4. Снова исчерпание → `if hasDirtyFiles && !taskEsc.DiagnosticDone { … }` (`runner.go:~2198`) ложно → диагностика **не запускается**.
5. Run завершается `status=error` без шанса на повторную диагностику.

Все детали в `docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md` (Final v3.4) — секция «Недостаток №1 — одноразовая диагностика».

### Что уже существует в коде (prior art)

**`runner/escalation.go`:**

- `runner/escalation.go:104-114` — `escalationAction` enum: `escalationRetry`, `escalationRewrite`, `escalationEpicRegen`, `escalationHalt`, `escalationSkipFindings`. **Важно:** `escalationDecompose` **отсутствует**; verdict `decompose` обрабатывается внутри `handleExhausted`/`handleSpinning` через `r.handleDecompose(...)` который возвращает `escalationRetry` после `InsertSubtasks` (родительская задача физически заменяется subtasks).
- `runner/escalation.go:117-121` — `EscalationStep struct { StepName, Action, Result string }` — используется для append'ов в `taskEsc.EscalationHistory` в SPINNING/FILTER_TO_ZERO/HIGH_FILL_PCT/ENV_BLOCKED ветках.
- `runner/escalation.go:130-145` — `TaskEscalation struct` уже содержит поля: `ErrorInjectionRetries int`, `WasRewritten bool`, `DiagnosticDone bool`, `DiagnosticContinueCount int`, `EnvFixCount int`, `EnvFixStashRef string`, `BlockerReason/OriginalTaskBackup/CurrentTaskText/CurrentTaskLineNum/CurrentTaskEpicID/CurrentTaskDepth/DecomposedFrom string` (все с `json:"-"` — теряются при crash-recovery), `EscalationHistory []EscalationStep`.
  - **Критично:** `CurrentTaskText` имеет тег `json:"-"` (строка 139). После crash + `LoadEscalationState` это поле — пустая строка. Любой helper который вычисляет `TaskHash(taskEsc.CurrentTaskText)` сломается. Helper `applyRecoveryReset` принимает `taskText` параметром, а не читает из struct.
- `runner/escalation.go:475` — `func (r *Runner) handleStuck(...)` — содержит M-2 fast-path `if taskEsc.WasRewritten { return r.handleEpicRegen(...) }` (строка 478) и Step 2 hardcoded `if taskEsc.ErrorInjectionRetries >= 2 { return r.handleRewrite(...) }` (строка 483). Story 31-1 их не трогает; Story 31-3 удалит.
- `runner/escalation.go:552-611` — `handleExhausted` body: gather context (verify_output, file_tree, learnings, dirty_files) → `RunDiagnostic` → switch на 6 verdict'ов: `continue` (escalationRetry с DiagnosticContinueCount cap 1), `rewrite` (handleRewrite), `prerequisite` (handleEpicRegen), `decompose` (handleDecompose), `epic_regen` (handleEpicRegen), `smoke_test` (handleSmokeTest). Дефолт `default` и diagErr оба → handleDecompose.
- `runner/escalation.go:638-669` — `handleSpinning` имеет ту же структуру switch'а (D.3 enum-switch-completeness).
- `runner/escalation.go:700-727` — `handleFilterToZero` тоже symmetric switch.
- `runner/escalation.go:1758-1777` — `LoadEscalationState`:
  ```go
  func LoadEscalationState(projectRoot string) (map[string]*TaskEscalation, error) {
      path := escalationStatePath(projectRoot)
      data, err := os.ReadFile(path)
      if err != nil {
          if os.IsNotExist(err) {
              return make(map[string]*TaskEscalation), nil
          }
          return nil, fmt.Errorf("runner: load escalation state: %w", err)
      }
      var sf escalationStateFile
      if err := json.Unmarshal(data, &sf); err != nil {
          return nil, fmt.Errorf("runner: load escalation state: unmarshal: %w", err)
      }
      if sf.Tasks == nil {
          return make(map[string]*TaskEscalation), nil
      }
      return sf.Tasks, nil
  }
  ```
  Сейчас функция **не имеет logger'а** и не выполняет миграцию. Story 31-1 расширяет миграционным блоком (см. AC-9).

**`runner/runner.go`:**

- `runner/runner.go:951-964` — `func (r *Runner) persistEscalation(taskHash string, taskEsc *TaskEscalation)`:
  ```go
  func (r *Runner) persistEscalation(taskHash string, taskEsc *TaskEscalation) {
      log := r.logger()
      stateMap, loadErr := LoadEscalationState(r.Cfg.ProjectRoot)
      if loadErr != nil {
          log.Warn("escalation state load for save failed", "error", loadErr.Error())
          stateMap = make(map[string]*TaskEscalation)
      }
      stateMap[taskHash] = taskEsc
      if saveErr := SaveEscalationState(r.Cfg.ProjectRoot, stateMap); saveErr != nil {
          log.Warn("escalation state save failed", "error", saveErr.Error())
      }
  }
  ```
  **Существующая функция; модифицируется (LOW #3 v3.4):** перед сохранением устанавливать `taskEsc.StateVersion = CurrentEscalationStateVersion` (один insert на одну строку в начале функции).

- 4 callsite где Execute loop возвращает `escalationRewrite`/`escalationEpicRegen` — **точные line numbers найдены grep'ом** в текущем `runner.go`:
  1. **EXHAUSTED** ветка — `runner.go:2208-2224` (switch после `r.handleExhausted(...)`):
     ```go
     case escalationRetry:                        // line 2209
         executeAttempts = 0
         continue
     case escalationRewrite:                      // line 2212
         executeAttempts = 0
         consecutiveNoCommit = 0
         prevFindingsHash = ""
         hallucCount = 0
         continue
     case escalationEpicRegen:                    // line 2218
         executeAttempts = 0
         consecutiveNoCommit = 0
         prevFindingsHash = ""
         hallucCount = 0
         continue
     ```
  2. **HIGH_FILL_PCT** ветка — `runner.go:2533-2550` (switch после `r.handleFilterToZero(...)` для high fill_pct path):
     ```go
     case escalationRewrite:                      // line 2539
         reviewCycles = 0
         consecutiveNoCommit = 0
         prevFindingsHash = ""
         hallucCount = 0
         continue
     case escalationEpicRegen:                    // line 2545
         reviewCycles = 0
         consecutiveNoCommit = 0
         prevFindingsHash = ""
         hallucCount = 0
         continue
     ```
  3. **FILTER_TO_ZERO** ветка — `runner.go:2911-2930` (switch после `r.handleFilterToZero(...)` для filter-to-zero path; similar но независимый switch внутри review-cycle loop):
     ```go
     case escalationRewrite:                      // line 2919
         reviewCycles = 0
         consecutiveNoCommit = 0
         prevFindingsHash = ""
         hallucCount = 0
         continue
     case escalationEpicRegen:                    // line 2925
         reviewCycles = 0
         consecutiveNoCommit = 0
         prevFindingsHash = ""
         hallucCount = 0
         continue
     ```
  4. **SPINNING** ветка — `runner.go:3038-3053` (switch после `r.handleSpinning(...)`):
     ```go
     case escalationRewrite:                      // line 3038
         reviewCycles = 0
         consecutiveNoCommit = 0
         prevFindingsHash = ""
         hallucCount = 0
         continue
     case escalationEpicRegen:                    // line 3047
         reviewCycles = 0
         consecutiveNoCommit = 0
         prevFindingsHash = ""
         hallucCount = 0
         continue
     ```

  В каждом callsite `taskText` — переменная **уже доступна в скоупе** (на строках 2204 / 2526-2528 / 2904-2906 / 3031 — везде используется `TaskHash(taskText)` либо аналог в EscalationHistory append).

**`config/config.go`:**

- `config/config.go:103` — `MaxDecomposeDepth int` (existing) для контекста naming-convention (camelCase + `yaml:"max_decompose_depth"` snake_case).
- `config/config.go:105-110` — **поле `MaxRecoveryAttempts` УЖЕ ДОБАВЛЕНО** ранее (видимо preliminary commit):
  ```go
  // Story 31-1 (Epic 31): economic bound on diagnostic-driven recovery actions
  // per task. Counter (TaskEscalation.RecoveryAttempts) increments after each
  // escalationRewrite/escalationEpicRegen returned by handle*-functions.
  // At RecoveryAttempts >= MaxRecoveryAttempts handleExhausted halts without
  // invoking RunDiagnostic — convergence guarantee independent of verdict choice.
  MaxRecoveryAttempts int `yaml:"max_recovery_attempts"` // default 3; range [1, 10]
  ```
- `config/config.go:154` — `DefaultMaxDecomposeDepth = 3` (existing для контекста).
- `config/config.go:157-159` — **константа `DefaultMaxRecoveryAttempts = 3` УЖЕ ДОБАВЛЕНА**.
- `config/config.go:241-243` — **applyEscalationDefaults УЖЕ обрабатывает** `MaxRecoveryAttempts`:
  ```go
  if cfg.MaxRecoveryAttempts == 0 {
      cfg.MaxRecoveryAttempts = DefaultMaxRecoveryAttempts
  }
  ```
- `config/config.go:506-508` — **Validate УЖЕ проверяет** range:
  ```go
  if c.MaxRecoveryAttempts < 1 || c.MaxRecoveryAttempts > 10 {
      return fmt.Errorf("config: validate: max_recovery_attempts must be in [1, 10], got %d", c.MaxRecoveryAttempts)
  }
  ```

**`config/defaults.yaml`:**

- 50 строк существующих keys; `max_decompose_depth: 3` на строке 46. **Ключа `max_recovery_attempts: 3` ПОКА НЕТ** — Story 31-1 добавит (T4).

### Что меняется в Story 31-1

1. **`TaskEscalation` (escalation.go:130-145):** добавляются 4 новых json-сериализуемых поля (`StateVersion`, `RecoveryAttempts`, `LastDiagnosticVerdict`, `LastDiagnosticReason`) + новая константа `CurrentEscalationStateVersion = 1`.
2. **Новый helper `applyRecoveryReset`** (`escalation.go`) — четыре параметра, без чтения `CurrentTaskText` из struct.
3. **`persistEscalation` (runner.go:951)** — модифицируется одной строкой (set `StateVersion`).
4. **`LoadEscalationState` (escalation.go:1758)** — расширяется migration-блоком (StateVersion=0 sentinel → reset DiagnosticDone + bump StateVersion).
5. **`handleExhausted` (escalation.go:552)** — economic guard в начале функции (return escalationHalt при `RecoveryAttempts >= MaxRecoveryAttempts`).
6. **Execute loop (runner.go ~2208 / ~2539-2545 / ~2919-2925 / ~3038-3047)** — четыре callsite добавляют вызов `r.applyRecoveryReset(&taskEsc, taskText, "<verdict>", result.Reason)` ПОСЛЕ существующих counter resets, но ДО `continue`.
7. **`config/defaults.yaml`** — добавляется ключ `max_recovery_attempts: 3`.

### Тесты, которых нужно следить за регрессией

- **FILTER_TO_ZERO breaking change (AC-22.6):** существующие тесты в `runner/filter_to_zero_test.go` (`TestHandleFilterToZero_*` — `_ContinueReturnsRetry`, `_VerdictRouting`, `_UnknownVerdictHalts`, `_RouterErrorHalts`) проверяют только `handleFilterToZero` body — они не зависят от новой логики Execute loop callsite, поэтому должны PASS без изменений. Однако, если в репо есть тесты на Execute-loop поведение FILTER_TO_ZERO (имена вида `TestExecute_FilterToZero_*` или `TestRunner_FilterToZero_*`), — их надо адаптировать на bounded behavior либо подтвердить что они уже консистентны.

## Acceptance Criteria

### Структурные изменения (AC-1..AC-9)

**AC-1:** В `runner/escalation.go` `TaskEscalation` struct (строки 130-145) расширяется четырьмя новыми полями (порядок — после существующих counter-полей, перед `BlockerReason/OriginalTaskBackup/...`):

```go
StateVersion          int    `json:"state_version"`             // 0 = pre-v3.2 (migration target), 1 = v3.2+ (Story 31-1)
RecoveryAttempts      int    `json:"recovery_attempts"`         // total recovery actions (rewrite/epic_regen) per task
LastDiagnosticVerdict string `json:"last_diagnostic_verdict"`   // "rewrite" | "epic_regen" | "" (no prior); used by Story 31-2 prompt context
LastDiagnosticReason  string `json:"last_diagnostic_reason"`    // обоснование предыдущего verdict; used by Story 31-2 prompt context
```

В `runner/escalation.go` (рядом с существующим `escalationAction` enum, например после `const ( escalationRetry … escalationSkipFindings )` блока) добавляется константа:

```go
// CurrentEscalationStateVersion is the schema version persisted by all v3.2+
// writes to .ralph/escalation-state.json. Used by LoadEscalationState to
// detect pre-v3.2 state files (StateVersion == 0) and migrate them.
const CurrentEscalationStateVersion = 1
```

**AC-2 (config — частично уже сделано):** `config.Config.MaxRecoveryAttempts int` (`config/config.go:110`), `DefaultMaxRecoveryAttempts = 3` (`config/config.go:159`), default-fill в `applyEscalationDefaults` (`config/config.go:241-243`) и Validate range `[1, 10]` (`config/config.go:506-508`) **уже присутствуют** в коде. Story 31-1 не дублирует, но AC-2 фиксирует обязательство верифицировать наличие при имплементации (T3 — gating-check, не add).

**AC-3:** `config/defaults.yaml` дополняется ключом (после `max_decompose_depth: 3` на строке 46, перед `decompose_branch_factor: 4`):
```yaml
max_recovery_attempts: 3
```

**AC-4:** `LoadEscalationState` (`escalation.go:1758`) корректно восстанавливает 4 новых поля. Старый state.json без новых полей даёт zero-value (`StateVersion=0`, `RecoveryAttempts=0`, `LastDiagnosticVerdict=""`, `LastDiagnosticReason=""`). После миграционного блока (см. AC-9) `StateVersion` принудительно становится `CurrentEscalationStateVersion=1`.

**AC-5 (helper):** В `runner/escalation.go` (рядом с другими `(r *Runner)` методами, например после `handleHalt` или перед `handleExhausted`) добавляется helper:

```go
// applyRecoveryReset фиксирует факт recovery-action (escalationRewrite/escalationEpicRegen),
// инкрементирует RecoveryAttempts, сохраняет verdict как LastDiagnosticVerdict, сбрасывает
// DiagnosticDone для повторной диагностики на следующем исчерпании, и persists state.
//
// taskText передаётся параметром (НЕ читается из taskEsc.CurrentTaskText — это поле имеет
// json:"-" и теряется после crash-recovery; existing pattern в Execute loop callsite'ах
// всегда передаёт taskText из локальной переменной execute()-функции).
//
// Вызывается во всех 4 Execute-loop callsite'ах при возврате escalationRewrite или
// escalationEpicRegen из handle*-функций: EXHAUSTED, SPINNING, HIGH_FILL_PCT,
// FILTER_TO_ZERO. НЕ вызывается для escalationRetry/escalationContinue (контекст не
// изменился) и НЕ применяется к escalationDecompose (verdict обрабатывается внутри
// handleExhausted через handleDecompose который возвращает escalationRetry; родительская
// задача физически заменяется subtasks через InsertSubtasks, новые task hash'и стартуют
// с RecoveryAttempts=0 — convergence для decompose-цепочек гарантируется existing
// MaxDecomposeDepth, не MaxRecoveryAttempts).
//
// Helper composition (per design v3.3 NEW #6): applyRecoveryReset и runDiagnosticAndRoute
// (Story 31-3) — два helper'а с непересекающимися обязанностями. runDiagnosticAndRoute
// возвращает action; counter-инкремент происходит в Execute loop callsite через
// applyRecoveryReset уже после возврата action'а. Helper'ы НЕ вызывают друг друга.
func (r *Runner) applyRecoveryReset(taskEsc *TaskEscalation, taskText, verdict, reason string) {
    taskEsc.DiagnosticDone = false
    taskEsc.RecoveryAttempts++
    taskEsc.LastDiagnosticVerdict = verdict
    taskEsc.LastDiagnosticReason = reason
    r.persistEscalation(TaskHash(taskText), taskEsc)
}
```

**AC-6 (4 callsite):** `applyRecoveryReset` вызывается в **четырёх** Execute-loop callsite'ах для **каждого** из исходов `escalationRewrite` И `escalationEpicRegen`. В каждой ветке `taskText` уже доступен (используется в существующих `r.persistEscalation(TaskHash(taskText), &taskEsc)` или `EscalationHistory` append'ах рядом).

**Шаблон вставки (на примере EXHAUSTED, runner.go:2212):**
```go
case escalationRewrite:
    executeAttempts = 0
    consecutiveNoCommit = 0
    prevFindingsHash = ""
    hallucCount = 0 // Story 27.2: reset P3 state
    r.applyRecoveryReset(&taskEsc, taskText, "rewrite", "")  // Story 31-1: counter+reset+persist
    continue
case escalationEpicRegen:
    executeAttempts = 0
    consecutiveNoCommit = 0
    prevFindingsHash = ""
    hallucCount = 0 // Story 27.2: reset P3 state
    r.applyRecoveryReset(&taskEsc, taskText, "epic_regen", "")  // Story 31-1
    continue
```

**Замечание про `result.Reason`:** в EXHAUSTED ветке `result := r.handleExhausted(...)` возвращает только `(escalationAction, error)`, без диагностического `result.Reason`. Чтобы передать reason в `applyRecoveryReset`, **есть два варианта**:

- **Вариант A (минимальный для 31-1):** передавать пустую строку `""` как четвёртый аргумент. `LastDiagnosticReason` остаётся пустым в state.json до Story 31-2/31-3, где `runDiagnosticAndRoute` будет иметь доступ к диагностическому reason'у. Доc-комментарий в helper фиксирует «reason can be empty before Story 31-2».
- **Вариант B (более полный):** в Story 31-1 явно не реализуется; помечен как future-work (Story 31-3 при extract'е `runDiagnosticAndRoute` сможет вернуть reason — третье поле возвращаемого значения — и Execute loop будет его передавать).

**Drafter рекомендует Вариант A для Story 31-1.** Он соответствует scope этой story (counter+reset+migration) и не требует изменения сигнатуры `handleExhausted`/`handleSpinning`/`handleFilterToZero`. Reason populate'ится начиная со Story 31-3 (extract helper'а).

В FILTER_TO_ZERO/HIGH_FILL_PCT ветках `verdict`/`reason` уже **доступны как локальные переменные** (используются в `EscalationHistory` append на runner.go:2526-2528 / 2904-2906) — там можно сразу передавать `reason`:
```go
case escalationRewrite:
    reviewCycles = 0
    ...
    r.applyRecoveryReset(&taskEsc, taskText, "rewrite", reason)  // reason доступен с line 2902
    continue
```

В SPINNING ветке `r.handleSpinning(ctx, &taskEsc)` возвращает `(escalationAction, error)`, тоже без явного reason'а — Вариант A (пустая строка) применяется так же как в EXHAUSTED.

**AC-7 (negative invariant — НЕ инкрементировать):** Execute loop **НЕ вызывает** `applyRecoveryReset` для:

- `escalationRetry` / `escalationSkipFindings` — контекст не изменился (retry) или задача принята как clean (skipFindings).
- Когда `handleExhausted`/`handleSpinning`/`handleFilterToZero` вернул `escalationRetry` потому что внутренний `RunDiagnostic` дал verdict `decompose` (handleDecompose выполнен внутри, родительская задача исчезла → state.json[parent_hash] больше не используется). Counter для subtasks начинается с zero-value (новый task hash).

**AC-8 (economic guard в `handleExhausted`):** В `runner/escalation.go:552` (`func (r *Runner) handleExhausted(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error)`) **в самом начале функции** (до gather context block) добавляется guard:

```go
func (r *Runner) handleExhausted(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    log := r.logger()

    // Story 31-1: economic guard — после MaxRecoveryAttempts любых recovery actions
    // (rewrite/epic_regen) halt'имся для human review. Это бюджетный лимит, не правило
    // выбора verdict'а; Haiku свободна выбирать любой verdict (включая повторение)
    // до достижения этого лимита. Reuse'им existing escalationHalt константу.
    if taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
        log.Warn("[escalation] max recovery attempts reached, halting for human review",
            "attempts", fmt.Sprintf("%d", taskEsc.RecoveryAttempts),
            "limit", fmt.Sprintf("%d", r.Cfg.MaxRecoveryAttempts),
            "last_verdict", taskEsc.LastDiagnosticVerdict)
        return escalationHalt, nil
    }

    // ... existing gather context + RunDiagnostic + switch ...
}
```

После этого guard'а `RunDiagnostic` **не вызывается** — экономия на Haiku-вызове после исчерпания бюджета. Возврат `escalationHalt` обрабатывается в Execute loop существующим case'ом (runner.go:2225) → `r.handleHalt(ctx, &taskEsc)` (через emergency gate если включён, иначе human signal).

**Замечание про `handleStuck`:** symmetric guard в `handleStuck` — **scope Story 31-3**, не 31-1. Story 31-1 трогает только EXHAUSTED ветку.

**AC-9 (migration через StateVersion sentinel):** `LoadEscalationState` (`escalation.go:1758`) расширяется блоком после `json.Unmarshal` и before `return sf.Tasks, nil`:

```go
func LoadEscalationState(projectRoot string) (map[string]*TaskEscalation, error) {
    path := escalationStatePath(projectRoot)
    data, err := os.ReadFile(path)
    if err != nil {
        if os.IsNotExist(err) {
            return make(map[string]*TaskEscalation), nil
        }
        return nil, fmt.Errorf("runner: load escalation state: %w", err)
    }

    var sf escalationStateFile
    if err := json.Unmarshal(data, &sf); err != nil {
        return nil, fmt.Errorf("runner: load escalation state: unmarshal: %w", err)
    }

    if sf.Tasks == nil {
        return make(map[string]*TaskEscalation), nil
    }

    // Story 31-1: migrate pre-v3.2 entries (StateVersion==0 zero-value indicator).
    // Pre-v3.2 code set DiagnosticDone=true permanently. For in-flight tasks with
    // diagnostic_done=true, force-reset to give the new diagnostic-loop a chance.
    // StateVersion sentinel is reliable: pre-v3.2 state.json had no state_version
    // key → unmarshal yields zero. Post-v3.2 persistEscalation always sets
    // StateVersion=1, so legitimate state with diagnostic_done=true (after
    // verdict=continue/retry — see AC-7) is preserved by the v3.2-tagged check.
    for hash, taskEsc := range sf.Tasks {
        if taskEsc.StateVersion == 0 {
            if taskEsc.DiagnosticDone {
                // log via package-level slog default OR via injected logger:
                // LoadEscalationState is package-level (no Runner receiver), so we
                // emit via default slog handler. If too noisy, switch to fmt.Fprintln(os.Stderr).
                slog.Default().Info("[escalation] migrating pre-v3.2 state — resetting DiagnosticDone",
                    "task_hash", hash)
                taskEsc.DiagnosticDone = false
            }
            taskEsc.StateVersion = CurrentEscalationStateVersion
        }
    }

    return sf.Tasks, nil
}
```

**Замечание про logger:** `LoadEscalationState` — package-level функция (без `Runner` receiver), не имеет доступа к `r.logger()`. Drafter рекомендует `slog.Default().Info(...)` (lib `log/slog` уже импортирован проектом — verify через `grep "log/slog" runner/`). Альтернатива — добавить параметр `*RunLogger` (breaking change на сигнатуре, потребует обновления callsite'ов в `runner.go:1054, 1796, 1956, ...`). **Drafter выбирает slog.Default — minimal-invasive.**

**AC-10:** Helper `applyRecoveryReset` верифицирован round-trip тестом: вызов на свежем `TaskEscalation` → `RecoveryAttempts==1`, `DiagnosticDone==false`, `LastDiagnosticVerdict=="rewrite"`, `LastDiagnosticReason=="<reason>"`. После save через persistEscalation + load через LoadEscalationState — все 4 поля сохраняются, `StateVersion==1`.

### Тесты на callsite (AC-11..AC-15)

**AC-11:** `TestExecute_DiagnosticDoneReset_AfterRewrite_FromExhausted` — mock `handleExhausted` возвращает `escalationRewrite`, после Execute callsite `taskEsc.DiagnosticDone == false`, `RecoveryAttempts == 1`, `LastDiagnosticVerdict == "rewrite"`. Verify через прямой read state.json после persist.

**AC-12:** `TestExecute_DiagnosticDoneReset_AfterEpicRegen_FromExhausted` — mock возвращает `escalationEpicRegen`, после callsite `LastDiagnosticVerdict == "epic_regen"`, остальные инварианты те же.

**AC-13:** `TestExecute_DiagnosticDoneReset_AfterRewrite_FromSpinning` — задача ушла через SPINNING (mock `handleSpinning` возвращает `escalationRewrite`) → counter == 1, verdict == "rewrite".

**AC-14:** `TestExecute_DiagnosticDoneReset_AfterRewrite_FromFilterToZero` — аналогично из FILTER_TO_ZERO ветки (review-cycle loop, не Execute attempts loop).

**AC-15:** `TestExecute_DiagnosticDoneReset_AfterRewrite_FromHighFillPct` — аналогично из HIGH_FILL_PCT ветки.

### Тесты negative invariants (AC-16..AC-17)

**AC-16:** `TestExecute_DiagnosticDoneNotReset_AfterRetry` — mock возвращает `escalationRetry` → `taskEsc.DiagnosticDone` остаётся в исходном состоянии (true если был установлен, false если нет), `RecoveryAttempts == 0` (не инкрементирован).

**AC-17:** `TestExecute_DiagnosticDoneNotReset_AfterDecompose` — `handleExhausted` внутренне вызвал `handleDecompose` → returned `escalationRetry` (не `escalationRewrite`). На Execute callsite `applyRecoveryReset` не вызывается → `RecoveryAttempts==0` родителя; subtasks физически заменили задачу через `InsertSubtasks`, их state.json[subtask_hash] стартует с zero-value (новый hash, новый entry). Verify оба инварианта: `state.json[parent_hash]` либо отсутствует (removed после decompose) либо `RecoveryAttempts==0`; новые subtask hash'и не имеют entry в state.json (zero-value на первом access).

### Тесты на guard и config (AC-18..AC-20)

**AC-18:** `TestHandleExhausted_MaxRecoveryAttemptsReached_ReturnsHalt` — `taskEsc.RecoveryAttempts = 3`, `r.Cfg.MaxRecoveryAttempts = 3` → `handleExhausted` возвращает `(escalationHalt, nil)` БЕЗ вызова `RunDiagnostic` (mock `r.RunDiagnosticFn` НЕ должен быть вызван — track call count).

**AC-19:** `TestConfig_Defaults_MaxRecoveryAttempts` — `Load(...)` без CLI flags → `cfg.MaxRecoveryAttempts == 3`. (Может уже существовать: `config/config_test.go:2173` показывает паттерн `{"DefaultMaxDecomposeDepth", DefaultMaxDecomposeDepth, 3}` — добавить аналогично для `DefaultMaxRecoveryAttempts`.)

**AC-20:** `TestConfig_Validate_MaxRecoveryAttemptsLimits` — табличный, кейсы `-1` invalid, `0` invalid, `1` valid (boundary), `3` valid, `10` valid (boundary), `11` invalid. (Может существовать частично — проверить `config/config_test.go:2280-2299` паттерн для `MaxDecomposeDepth`; добавить аналогичный блок.)

### Тесты на migration (AC-21..AC-22.6)

**AC-21:** `TestLoadEscalationState_OldFormat_ZeroValueDefaults` — фикстурный `state.json`:
```json
{"tasks": {"abc123": {"error_injection_retries": 0, "was_rewritten": false, "diagnostic_done": false, "escalation_history": []}}}
```
(старый формат БЕЗ новых полей). После `LoadEscalationState` — все 4 новых поля имеют zero-value (`StateVersion=0` initially, далее AC-22 проверит миграцию). Это assertion на zero-value parsing без миграции.

**AC-22 (migration test):** `TestLoadEscalationState_PreV32_StateVersionZero_ResetsDiagnosticDone` — фикстурный `state.json`:
```json
{"tasks": {"abc123": {"diagnostic_done": true, "error_injection_retries": 0}}}
```
(pre-v3.2: `DiagnosticDone=true`, `state_version` отсутствует → загружается как 0). После `LoadEscalationState`:
- `taskEsc.DiagnosticDone == false` (миграция сбросила)
- `taskEsc.StateVersion == 1` (= `CurrentEscalationStateVersion`)
- log содержит запись `migrating pre-v3.2 state` (если тестируется через capture-log, иначе через recorder slog handler)

**AC-23:** `TestLoadEscalationState_V32_DiagnosticDoneTrue_Preserved` — фикстурный `state.json`:
```json
{"tasks": {"abc123": {"state_version": 1, "diagnostic_done": true, "recovery_attempts": 0, "error_injection_retries": 0}}}
```
(legitimate v3.2+ состояние после verdict=continue/retry: `DiagnosticDone=true`, `RecoveryAttempts=0`, `StateVersion=1`). После `LoadEscalationState`:
- `taskEsc.DiagnosticDone == true` (НЕ сбрасывается)
- `taskEsc.StateVersion == 1` (preserved)
Закрывает race condition выявленный в re-review NEW #3 v3.3.

**AC-24:** `TestPersistEscalation_AlwaysSetsStateVersion` — round-trip тест:
- Создать `TaskEscalation` с `StateVersion=0` явно.
- Вызвать `r.persistEscalation(hash, &taskEsc)`.
- Прочитать через `LoadEscalationState` → `loaded[hash].StateVersion == 1`.
- Альтернативно: создать с `StateVersion=999` (бессмыслица) → после persist+load `StateVersion == 1` (forced).

**AC-25 (FILTER_TO_ZERO regression — AC-22.6 Epic):** существующие тесты `TestHandleFilterToZero_*` в `runner/filter_to_zero_test.go` (4 теста: `_ContinueReturnsRetry` — line 71, `_VerdictRouting` — line 96, `_UnknownVerdictHalts` — line 148, `_RouterErrorHalts` — line 173) **PASS без изменений** (они тестируют только `handleFilterToZero` body, не Execute callsite — counter-инкремент в Story 31-1 происходит в Execute callsite, не в handler). Если в будущем появятся тесты на Execute-loop FILTER_TO_ZERO behavior с unbounded chain assumptions, их нужно адаптировать на bounded behavior (≤ MaxRecoveryAttempts). **Сейчас:** verify все existing FilterToZero тесты PASS через `go test ./runner/... -run TestHandleFilterToZero`.

### Build/test green (AC-26)

**AC-26:** `go build ./...`, `go vet ./...`, `go test ./... -count=1` — все 8+ пакетов PASS.

## Tasks / Subtasks

- [ ] **T1 (read prior art):** Прочитать целиком (если ещё не сделано):
  - `runner/escalation.go:104-160` — enum + EscalationStep + TaskEscalation struct.
  - `runner/escalation.go:540-611` — handleExhausted body.
  - `runner/escalation.go:1758-1777` — LoadEscalationState.
  - `runner/runner.go:945-980` — persistEscalation + removeEscalation.
  - `runner/runner.go:2200-2245` — EXHAUSTED switch.
  - `runner/runner.go:2520-2565` — HIGH_FILL_PCT switch.
  - `runner/runner.go:2900-2950` — FILTER_TO_ZERO switch.
  - `runner/runner.go:3025-3075` — SPINNING switch.
  - `config/config.go:95-115` — MaxDecomposeDepth + MaxRecoveryAttempts (AC-2 verify уже есть).
  - `config/config.go:155-175` — Default* константы.
  - `config/config.go:235-244` — applyEscalationDefaults.
  - `config/config.go:494-510` — Validate.
  - `config/defaults.yaml` — все 50 строк (для понимания формата).
  - `runner/filter_to_zero_test.go` — 4 existing FilterToZero handler-тесты.

- [ ] **T2 (TaskEscalation extension):** Добавить 4 новых поля в `runner/escalation.go:130-145` + константу `CurrentEscalationStateVersion = 1` (AC-1). Verify `gofmt` + `go vet` чистые.

- [ ] **T3 (config — verify уже добавлено, не дублировать):** Проверить что `MaxRecoveryAttempts`/`DefaultMaxRecoveryAttempts`/`applyEscalationDefaults`/Validate **уже присутствуют** (`config/config.go:110, 159, 241, 506`). Если каких-то фрагментов нет — добавить. **AC-2 — gating-check, не add.**

- [ ] **T4 (defaults.yaml):** Добавить ключ `max_recovery_attempts: 3` в `config/defaults.yaml` после строки 46 (`max_decompose_depth: 3`), перед `decompose_branch_factor: 4`.

- [ ] **T5 (helper applyRecoveryReset):** Реализовать `func (r *Runner) applyRecoveryReset(taskEsc, taskText, verdict, reason)` в `runner/escalation.go` (AC-5). Добавить doc-comment (полный, как в AC-5 spec).

- [ ] **T6 (4 callsite в Execute loop):** Добавить вызов `r.applyRecoveryReset(...)` в **четырёх** местах `runner/runner.go`:
  - 6a) **EXHAUSTED — line 2212** (escalationRewrite) и **line 2218** (escalationEpicRegen): `taskText` уже доступен (используется на line 2204 `r.persistEscalation(TaskHash(taskText), &taskEsc)`). `reason` — пустая строка (Вариант A).
  - 6b) **HIGH_FILL_PCT — line 2539** (escalationRewrite) и **line 2545** (escalationEpicRegen): `taskText` доступен (line 2526 EscalationHistory append использует taskText в hash). `reason` — переменная `reason` уже определена выше (line 2521-2528).
  - 6c) **FILTER_TO_ZERO — line 2919** (escalationRewrite) и **line 2925** (escalationEpicRegen): `taskText` и `reason` доступны симметрично HIGH_FILL_PCT.
  - 6d) **SPINNING — line 3038** (escalationRewrite) и **line 3047** (escalationEpicRegen): `taskText` доступен (line 3031 persistEscalation). `reason` — пустая строка (handleSpinning не возвращает reason).
  - **Удалить дублирующий `taskEsc.DiagnosticDone = true`** (line 2203) — Story 31-1 переворачивает invariant: после AC-9 migration DiagnosticDone сбрасывается миграцией для pre-v3.2 state, но в текущем работающем коде (post-v3.2) после `handleExhausted → escalationRewrite` мы хотим `DiagnosticDone=false` (чтобы следующее исчерпание снова вызвало диагностику). Logic: `applyRecoveryReset` устанавливает `DiagnosticDone = false`. Если developer оставит `taskEsc.DiagnosticDone = true` на line 2203 (старая строка), а потом `applyRecoveryReset` установит false — net эффект false (что мы и хотим). Однако читабельность пострадает: либо оставить старую строку и положиться на helper-override, либо удалить. **Drafter рекомендует УДАЛИТЬ старую строку 2203** для читабельности; helper становится единственным источником истины. Аналогично для line 3031 в SPINNING ветке если есть `DiagnosticDone=true` или `persistEscalation` уже вызван (а helper делает повторно — overhead на double persist, но best-effort save в persistEscalation идемпотентен → допустимо).
  - **Verify через grep:** `grep -n "applyRecoveryReset" runner/runner.go` — должно быть **8 occurrences** (4 callsite × 2 verdict'а).

- [ ] **T7 (LoadEscalationState migration):** Расширить `runner/escalation.go:1758` (`LoadEscalationState`) migration-блоком (AC-9). Импортировать `log/slog` если ещё не импортирован.

- [ ] **T8 (persistEscalation StateVersion):** Модифицировать `runner/runner.go:953` (`persistEscalation`) — **одна строка** в начале функции:
  ```go
  func (r *Runner) persistEscalation(taskHash string, taskEsc *TaskEscalation) {
      taskEsc.StateVersion = CurrentEscalationStateVersion  // Story 31-1
      log := r.logger()
      ...
  }
  ```
  Это гарантирует что любой save обновляет StateVersion (LOW #3 v3.4 fix).

- [ ] **T9 (handleExhausted economic guard):** Добавить guard в начале `runner/escalation.go:552` `handleExhausted` (AC-8). Расположение — после `log := r.logger()`, до `verifyOutput, verifyErr := RunVerifyCommand(...)`.

- [ ] **T10 (тесты):** Написать ~14 тестов:
  - `TestApplyRecoveryReset_RoundTrip` (AC-10)
  - `TestExecute_DiagnosticDoneReset_AfterRewrite_FromExhausted` (AC-11)
  - `TestExecute_DiagnosticDoneReset_AfterEpicRegen_FromExhausted` (AC-12)
  - `TestExecute_DiagnosticDoneReset_AfterRewrite_FromSpinning` (AC-13)
  - `TestExecute_DiagnosticDoneReset_AfterRewrite_FromFilterToZero` (AC-14)
  - `TestExecute_DiagnosticDoneReset_AfterRewrite_FromHighFillPct` (AC-15)
  - `TestExecute_DiagnosticDoneNotReset_AfterRetry` (AC-16)
  - `TestExecute_DiagnosticDoneNotReset_AfterDecompose` (AC-17)
  - `TestHandleExhausted_MaxRecoveryAttemptsReached_ReturnsHalt` (AC-18)
  - `TestConfig_Defaults_MaxRecoveryAttempts` (AC-19) — может уже частично есть, см. config_test.go:2173
  - `TestConfig_Validate_MaxRecoveryAttemptsLimits` (AC-20) — табличный
  - `TestLoadEscalationState_OldFormat_ZeroValueDefaults` (AC-21)
  - `TestLoadEscalationState_PreV32_StateVersionZero_ResetsDiagnosticDone` (AC-22)
  - `TestLoadEscalationState_V32_DiagnosticDoneTrue_Preserved` (AC-23)
  - `TestPersistEscalation_AlwaysSetsStateVersion` (AC-24)
  - `TestHandleFilterToZero_RegressionGreen` (AC-25 — sanity-проверка через `go test ./runner/... -run TestHandleFilterToZero`; не отдельная test-функция, а pre-merge gate).

  Расположение тестов:
  - Helper test (`TestApplyRecoveryReset_RoundTrip`) — `runner/escalation_test.go` (если файл не существует, создать).
  - Execute callsite tests (`TestExecute_*`) — `runner/runner_test.go` (паттерн `runner_test.go:2486`).
  - Migration tests (`TestLoadEscalationState_*`, `TestPersistEscalation_*`) — `runner/escalation_test.go`.
  - Guard test (`TestHandleExhausted_MaxRecoveryAttemptsReached_ReturnsHalt`) — `runner/escalation_test.go`.
  - Config tests — `config/config_test.go` (рядом с `TestConfig_Defaults_*` и `TestConfig_Validate_*`).

- [ ] **T11 (toolchain green):**
  - `go build ./...` — clean.
  - `go vet ./...` — clean.
  - `gofmt -l runner/ config/` — empty.
  - `go test ./runner/... -count=1` — PASS (включая 4 existing FilterToZero handler-тесты).
  - `go test ./config/... -count=1` — PASS.
  - `go test ./... -count=1` — все 8+ пакетов PASS.
  - **Финальный grep audit:**
    - `grep -c "applyRecoveryReset" runner/runner.go` → **8** (4 callsite × 2 verdict).
    - `grep -c "applyRecoveryReset" runner/escalation.go` → **1** (declaration).
    - `grep -c "RecoveryAttempts" runner/escalation.go` → **≥3** (struct field + handler guard + helper body).
    - `grep -c "StateVersion" runner/escalation.go` → **≥3** (struct field + const + migration).
    - `grep -c "max_recovery_attempts" config/defaults.yaml` → **1** (новый ключ).
    - `grep -c "MaxRecoveryAttempts" config/config.go` → **≥3** (struct field + Validate + applyEscalationDefaults).

## Dev Notes

### Decompose semantics (CRITICAL — read first)

`escalationDecompose` **НЕ существует** как Execute-loop verdict. См. `runner/escalation.go:104-114` — enum содержит только `escalationRetry/escalationRewrite/escalationEpicRegen/escalationHalt/escalationSkipFindings`.

Когда `RunDiagnostic` возвращает verdict `decompose`:
1. `handleExhausted` (`escalation.go:601-602`) вызывает `r.handleDecompose(ctx, taskEsc)`.
2. `handleDecompose` (`escalation.go:811`) выполняет `InsertSubtasks` в sprint-tasks.md и возвращает `escalationRetry`.
3. Execute loop видит `escalationRetry` (line 2209) → `executeAttempts = 0; continue`. Родительская задача физически заменяется N subtasks (новые task hash'и, новые `[task:hash]` маркеры).
4. На следующей итерации Execute loop читает sprint-tasks.md, находит **первую subtask** (родителя нет), создаёт **новый `TaskEscalation` для subtask hash**. `state.json[parent_hash]` остаётся в файле как мёртвая запись (orphaned), но больше не используется.

**Поэтому AC-7 запрещает счётчик-инкремент для escalationRetry** — это правильное поведение. Convergence для decompose-цепочек гарантирует existing `MaxDecomposeDepth = 3` (`config/config.go:154` + Story D.1).

**Критично для developer:** в Tasks/Subtasks НЕ добавлять `applyRecoveryReset(...)` для `case escalationRetry:` — такая попытка инкрементировала бы counter для **всех** retry'ев (continue-verdict, decompose-fallback), нарушая convergence proof и breaking change'я behavior для типовых задач.

### Helper signature rationale (NEW #3 v3.3)

`applyRecoveryReset(taskEsc, taskText, verdict, reason)` принимает `taskText` параметром, а **не читает** из `taskEsc.CurrentTaskText`. Причина — `runner/escalation.go:139` объявляет `CurrentTaskText string `json:"-"`` — поле НЕ сериализуется в state.json.

Сценарий поломки если бы helper читал `taskEsc.CurrentTaskText`:
1. Run падает в середине execute loop'а.
2. `LoadEscalationState` восстанавливает `TaskEscalation` из state.json — `CurrentTaskText == ""` (не было сериализовано).
3. Run перезапускается, проходит несколько итераций, попадает в EXHAUSTED ветку.
4. `applyRecoveryReset` пытается `r.persistEscalation(TaskHash(""), taskEsc)` → `TaskHash("")` это валидный hash пустой строки `e3b0c44...`, но **НЕ совпадает** с настоящим hash'ем задачи.
5. `state.json[wrong_hash] = taskEsc` — настоящий entry для задачи теряется, новый entry под бесполезным ключом захламляет state.

**Параметр `taskText` гарантирует** что helper использует свежий taskText из локальной переменной execute()-функции (там taskText считывается из sprint-tasks.md через ScanTasks → TaskEntry.Text).

### StateVersion sentinel rationale (NEW #3 v3.3)

Альтернативная condition для миграции — `if loaded.RecoveryAttempts==0 && loaded.DiagnosticDone { reset }`.

**Почему она ломается в новом коде:**
- Verdict `continue` (handleExhausted) — `taskEsc.DiagnosticContinueCount++; return escalationRetry, nil`. После этого Execute loop возвращается в новый attempt **без** вызова applyRecoveryReset (AC-7). Состояние: `DiagnosticDone=true` (был установлен раньше), `RecoveryAttempts=0` (никогда не инкрементировался для continue), `StateVersion=1` (persistEscalation всегда устанавливает).
- Crash → restart → load → condition `RecoveryAttempts==0 && DiagnosticDone` истинна → migration **ошибочно сбрасывает** DiagnosticDone → следующее исчерпание вызывает повторную диагностику → вторая diagnostic call для одной и той же задачи без recovery action между ними → ломается convergence proof, бюджет тратится зря.

**StateVersion sentinel надёжно отличает:**
- Pre-v3.2 state.json: НЕТ ключа `state_version` → unmarshal даёт `StateVersion=0` → migration срабатывает.
- Post-v3.2 legitimate-fresh state: `persistEscalation` всегда установил `StateVersion=1` → migration НЕ срабатывает → DiagnosticDone preserved.

### FILTER_TO_ZERO breaking change

До Story 31-1 ветка FILTER_TO_ZERO в Execute loop возвращала `escalationRewrite`/`escalationEpicRegen` **без counter-инкремента** — теоретически могла цепочкой rewrite'ить ad infinitum (если каждый rewrite просто менял задачу но не разрешал её, диагностика снова возвращала `rewrite`, и так далее). После Story 31-1 эти возвраты вызывают `applyRecoveryReset` через AC-6 → counter инкрементируется → economic guard в `handleExhausted` (вызываемый из `handleFilterToZero` в свою очередь) после 3 действий halt'ит.

**Это намеренная часть convergence proof.** Для типичного случая поведение неизменно (chains обычно сходятся за 1-2 действия), но крайне-патологические FILTER_TO_ZERO loops теперь корректно halt'ятся. AC-22.6 (Epic) фиксирует regression-check.

### Helper composition (NEW #6 v3.3)

`applyRecoveryReset` (Story 31-1) и `runDiagnosticAndRoute` (Story 31-3) — **два разных helper'а с непересекающимися обязанностями**:

- `runDiagnosticAndRoute(ctx, taskEsc, stepName)` — gather context, call RunDiagnostic, switch на 6 verdict'ов, return action. Story 31-3 extract'ит из `handleExhausted` body.
- `applyRecoveryReset(taskEsc, taskText, verdict, reason)` — increment counter, reset DiagnosticDone, persist state. Вызывается из Execute loop callsite **после** того как handle*-функция вернула action.

**Helper'ы НЕ вызывают друг друга.** `runDiagnosticAndRoute` возвращает action; counter-инкремент — снаружи в Execute loop. Это явно зафиксировано в doc-comment (AC-5) чтобы будущий developer не вложил их рекурсивно.

### DRY guard (NEW #7 v3.3)

`RecoveryAttempts >= MaxRecoveryAttempts` guard сейчас в Story 31-1 — **только в `handleExhausted`** (AC-8). После Story 31-3 такой же guard появится в `handleStuck`. Дублирование оправдано — два callsite, оба — entry-point handlers. Если в будущем появится **третий** callsite — extract в helper `checkRecoveryBudget` рекомендован, **но не в скоупе Эпика 31** (преждевременное обобщение).

### Reuse `escalationHalt`

Существующая константа `escalationHalt` (`runner/escalation.go:112`) с семантикой «halt run, call human, no skip allowed» (R-2 invariant). Story 31-1 НЕ создаёт новую константу — переиспользует. `handleHalt` (вызывается из Execute switch на runner.go:2225, 2554, 2935, 3058 и др.) обрабатывает gate retry / human gate / direct halt согласно `cfg.GatesEnabled` + `r.EmergencyGatePromptFn`.

### Atomic commit per story

Per memory rule `feedback_atomic_commits_per_story` — одна story = один commit. Не пре-мерджить ничего из Story 31-2/31-3/31-4. Для Story 31-1 commit включает:

- `runner/escalation.go` (struct extension + const + helper + guard + migration)
- `runner/runner.go` (4 callsite + persistEscalation 1-line modification)
- `config/config.go` (verify уже включает MaxRecoveryAttempts; если что-то отсутствует — добавить)
- `config/defaults.yaml` (1 новый ключ)
- `runner/escalation_test.go` либо `runner/runner_test.go` (~14 новых тестов)
- `config/config_test.go` (2 новых теста или дополнения к существующим табличным)

### Reviewer обязательная проверка

Per memory rule `feedback_atomic_commits_per_story` (Epic 29+30 retro):
1. `git stash --include-untracked && go build ./... && go test ./... && git stash pop` ДО PASS verdict (clean-checkout build verification).
2. Все 4 callsite в Execute loop проверить отдельно — `grep -n "applyRecoveryReset" runner/runner.go` должно показать **8 occurrences**.
3. Проверить что `taskEsc.DiagnosticDone = true` (старая строка на line 2203) **удалена** — иначе helper потом сбрасывает на false, что работает корректно но запутывает читателя (двойной write в один и тот же field в одной функции).

## Testing Plan

### Unit tests (~14 functions)

| Test name | File | Pattern | Maps to AC |
|---|---|---|---|
| `TestApplyRecoveryReset_RoundTrip` | `runner/escalation_test.go` | helper body verify (4 поля + persist) | AC-10 |
| `TestExecute_DiagnosticDoneReset_AfterRewrite_FromExhausted` | `runner/runner_test.go` | mock-Claude scenario, mock `r.RunDiagnosticFn` returns `rewrite` | AC-11 |
| `TestExecute_DiagnosticDoneReset_AfterEpicRegen_FromExhausted` | `runner/runner_test.go` | как AC-11, verdict=`epic_regen` | AC-12 |
| `TestExecute_DiagnosticDoneReset_AfterRewrite_FromSpinning` | `runner/runner_test.go` | mock SPINNING path | AC-13 |
| `TestExecute_DiagnosticDoneReset_AfterRewrite_FromFilterToZero` | `runner/runner_test.go` | mock FILTER_TO_ZERO path | AC-14 |
| `TestExecute_DiagnosticDoneReset_AfterRewrite_FromHighFillPct` | `runner/runner_test.go` | mock HIGH_FILL_PCT path | AC-15 |
| `TestExecute_DiagnosticDoneNotReset_AfterRetry` | `runner/runner_test.go` | mock returns `escalationRetry` | AC-16 |
| `TestExecute_DiagnosticDoneNotReset_AfterDecompose` | `runner/runner_test.go` | mock decompose verdict → escalationRetry → no counter inc | AC-17 |
| `TestHandleExhausted_MaxRecoveryAttemptsReached_ReturnsHalt` | `runner/escalation_test.go` | RunDiagnostic mock counter == 0 | AC-18 |
| `TestConfig_Defaults_MaxRecoveryAttempts` | `config/config_test.go` | Load → cfg.MaxRecoveryAttempts == 3 | AC-19 |
| `TestConfig_Validate_MaxRecoveryAttemptsLimits` | `config/config_test.go` | table-driven 6 cases | AC-20 |
| `TestLoadEscalationState_OldFormat_ZeroValueDefaults` | `runner/escalation_test.go` | fixture без новых полей | AC-21 |
| `TestLoadEscalationState_PreV32_StateVersionZero_ResetsDiagnosticDone` | `runner/escalation_test.go` | fixture с DD=true, no state_version | AC-22 |
| `TestLoadEscalationState_V32_DiagnosticDoneTrue_Preserved` | `runner/escalation_test.go` | fixture с DD=true, state_version=1 | AC-23 |
| `TestPersistEscalation_AlwaysSetsStateVersion` | `runner/escalation_test.go` или `runner_test.go` | round-trip + force-override | AC-24 |

### Regression / sanity gates

- `go test ./runner/... -run TestHandleFilterToZero -count=1` → 4 existing тесты PASS (AC-25).
- `go test ./runner/... -count=1` → полный пакет включая Story 28-6 review tests, Story D.* decompose tests, Story 28-1..28-7 tests.
- `go test ./... -count=1` → все 8+ пакетов.

### Test naming convention

Все имена следуют `Test<Type|Func>_<Method|Op>_<Scenario>` (см. `.claude/rules/test-naming-structure.md`):
- `TestExecute_*` — `Execute` это метод `Runner` (Type=Runner, Method=Execute).
- `TestHandleExhausted_*` — функция `handleExhausted` (treated as Func).
- `TestConfig_Defaults_*` / `TestConfig_Validate_*` — Type=Config, Method-like.
- `TestLoadEscalationState_*` — Func=LoadEscalationState.
- `TestPersistEscalation_*` — Func=persistEscalation (despite unexported, test name uses exported form).
- `TestApplyRecoveryReset_*` — Func=applyRecoveryReset.

### Symmetric assertions

- AC-11 / AC-16 — symmetric pair: rewrite resets counter / retry does NOT reset counter.
- AC-22 / AC-23 — symmetric pair: pre-v3.2 migration applies / v3.2+ legitimate state preserved.
- AC-21 / AC-22 — zero-value parsing vs migration application.
- AC-18 — guard at boundary `RecoveryAttempts == MaxRecoveryAttempts == 3`; сложить boundary-1 (counter=2 → diag вызывается) как дополнительный case в табличном тесте если developer считает нужным (out of strict scope, бонус).

### Production code claim verification (per Story D.5 + Epic 29+30 retro)

Reviewer обязан **открыть файлы** и независимо подтвердить:

1. **Helper applyRecoveryReset вызывается из 4 callsite × 2 verdict = 8 raw occurrences** в `runner/runner.go` (`grep -n "applyRecoveryReset" runner/runner.go` → 8 hits).
2. **`escalationRetry` callsite НЕ содержит** `applyRecoveryReset` (negative grep — все 4 retry-cases должны быть «чистые», без helper-вызова).
3. **`taskEsc.DiagnosticDone = true` старая строка удалена** (`grep -n "DiagnosticDone = true" runner/runner.go` → не должно быть в EXHAUSTED ветке; если есть в других местах — это легитимные старые callsite, не Story 31-1 scope).
4. **Migration block в `LoadEscalationState`**: открыть `runner/escalation.go:1758` и убедиться что после `json.Unmarshal` есть `for hash, taskEsc := range sf.Tasks { if taskEsc.StateVersion == 0 { … } }`.
5. **persistEscalation StateVersion set**: открыть `runner/runner.go:953` и убедиться что **первая** строка функции (после `func` declaration) — `taskEsc.StateVersion = CurrentEscalationStateVersion`.
6. **`config/defaults.yaml` содержит `max_recovery_attempts: 3`**.
7. **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS до PASS verdict.

## References

- [Source: docs/epics/epic-31-diagnostic-recovery-stories.md#Story 31-1] — canonical AC-1..AC-23 + Tasks/Subtasks T1..T11.
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md] — Final v3.4 design doc (4 итерации: v3.0 принципиальное изменение → v3.1 model escalation → v3.2 closes 4 CRITICAL → v3.3 closes 3 NEW → v3.4 closes 3 MEDIUM + 3 LOW).
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md#v3.3 Patch summary] — StateVersion sentinel rationale, taskText parameter rationale.
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md#v3.4 Patch summary] — LOW #3 persistEscalation T-task, LOW #4 placeholder unification (применимо к Story 31-2/31-4, не 31-1).
- [Source: runner/escalation.go:104-145] — TaskEscalation struct + escalationAction enum + EscalationStep struct.
- [Source: runner/escalation.go:475-509] — handleStuck (для понимания почему 31-1 не трогает; Story 31-3 scope).
- [Source: runner/escalation.go:540-611] — handleExhausted body (точка вставки economic guard).
- [Source: runner/escalation.go:1758-1777] — LoadEscalationState (точка добавления migration block).
- [Source: runner/runner.go:951-964] — persistEscalation (одна-строчная модификация).
- [Source: runner/runner.go:2200-2245] — EXHAUSTED switch.
- [Source: runner/runner.go:2520-2565] — HIGH_FILL_PCT switch.
- [Source: runner/runner.go:2900-2950] — FILTER_TO_ZERO switch.
- [Source: runner/runner.go:3025-3075] — SPINNING switch.
- [Source: runner/filter_to_zero_test.go:71-200] — 4 existing FilterToZero handler-тесты для regression-check (AC-25).
- [Source: config/config.go:103-110] — MaxDecomposeDepth + MaxRecoveryAttempts struct fields.
- [Source: config/config.go:154-159] — Default* constants.
- [Source: config/config.go:235-244] — applyEscalationDefaults.
- [Source: config/config.go:494-510] — Validate range checks.
- [Source: config/defaults.yaml] — embedded defaults (50 строк).
- [Source: docs/sprint-artifacts/30-1-sub-agent-prompts-external-references.md] — Pattern для story-spec структуры (Status / Story / Контекст / AC / Tasks / Dev Notes / Testing Plan / References).
- [Source: .claude/rules/code-quality-patterns.md] — Helper composition, DRY constraints, Doc-comment claims must match.
- [Source: .claude/rules/test-naming-structure.md] — Test<Type>_<Method>_<Scenario> convention.
- [Source: .claude/rules/test-assertions-base.md] — Symmetric pair assertions, table-driven tests, count assertions.
- [Source: .claude/rules/test-error-patterns.md] — Inner error verification, test ALL error paths.
- [Source: CLAUDE.md#Architecture Rules] — Dependency direction, Exit codes only in cmd/ralph, config.Config parsed once / passed by pointer.
- [Source: memory/feedback_atomic_commits_per_story.md] — Atomic commit per story; clean-checkout build verification.

### Prerequisites

- **Никаких** prerequisite stories из Epic 31 (Story 31-1 — Phase 1 foundation).
- Эпики 28-30 уже merged (smoke test на codeLearnPlatform 2026-04-21 → 2026-04-27 показал что эти эпики работают; Эпик 31 closes отдельный класс багов).

### Downstream impact

- **Story 31-2** depends on `LastDiagnosticVerdict`, `LastDiagnosticReason`, `RecoveryAttempts` fields из 31-1.
- **Story 31-3** depends on `RecoveryAttempts` для `handleStuck` economic guard.
- **Story 31-4** depends on `RecoveryAttempts` для выбора tier модели диагностики.

После Story 31-1 in-flight runs с pre-v3.2 state.json получают шанс на повторную диагностику через миграционный блок (CRITICAL #4 v3.2 fix). До Story 31-2 диагностика всё ещё работает на старом промпте (без рассуждения через ANALYSIS field, без `LastDiagnosticVerdict` контекста), но факт повторного срабатывания — самый важный structural fix.

### Production code change estimate

| Файл | Изменения | Объём |
|---|---|---|
| `runner/escalation.go` | 4 поля в struct + const + helper applyRecoveryReset + economic guard в handleExhausted + migration block в LoadEscalationState | ~50-60 строк |
| `runner/runner.go` | persistEscalation 1-line + 8 callsite (4 ветки × 2 verdict) `applyRecoveryReset` calls + удаление старой `DiagnosticDone=true` line на 2203 | ~10-15 строк net |
| `config/config.go` | verify-only (уже добавлено); 0 строк net | 0 |
| `config/defaults.yaml` | 1 новый ключ | 1 |
| `runner/escalation_test.go` (новый или существующий) | 6 тестов (helper + guard + 4 migration-related) | ~150-200 строк |
| `runner/runner_test.go` | 8 тестов (5 callsite + 2 negative + 1 helper-related) | ~200-250 строк |
| `config/config_test.go` | 2 теста (Defaults + Validate) | ~30-40 строк |

**Total:** ~50-70 строк production + ~250-300 строк tests. Согласуется с Epic spec estimate (~50-70 production + ~250-300 tests).
