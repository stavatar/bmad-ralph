# Единый план исправления 6 проблем из критики Ralph

Дата: 2026-03-15

---

## Общая стратегия

Все 6 проблем исправляются инкрементально: каждая изолирована и может быть реализована
отдельным PR. Зависимости между проблемами минимальны (только P5 зависит от P1).
Все решения language-agnostic и работают автоматически без ручного вмешательства пользователя.

---

## Проблема 1: Skip нарушает dependency contract

**Проблема:** Когда эпик пропущен (skip), зависимые от него эпики всё равно генерируются
и выполняются без контекста зависимости. Claude создаёт код "вслепую".

**Решение:** Каскадный skip. После пропуска эпика A автоматически пропускаются все эпики,
транзитивно зависящие от A. Новый статус `"skipped-cascade"` отличается от прямого `"skipped"`.
При crash recovery `skipSet` восстанавливается из `WaveResults`.

### Файлы для изменения

| Файл | Что менять |
|------|-----------|
| `cmd/ralph/plan.go` | Добавить `skipSet`, фильтрацию эпиков перед генерацией волны, восстановление skipSet из state |
| `plan/state.go` | Нет изменений (WaveResults уже поддерживает произвольные строки) |

### Что менять (конкретно)

**`cmd/ralph/plan.go`, функция `runInterleaved`:**

1. Добавить `skipSet := make(map[string]bool)` после объявления `waveResults` (строка 602).

2. Восстановить skipSet из recovery state (после строки 608):
```go
// Восстановить skipSet из WaveResults при crash recovery.
if resumeWave > 0 && existingState != nil {
    for id, status := range existingState.WaveResults {
        if status == "skipped" || status == "skipped-cascade" {
            skipSet[id] = true
        }
    }
}
```

3. Перед генерацией волны (перед строкой 641, после `state save`), добавить фильтрацию:
```go
// Каскадный skip: если зависимость эпика пропущена — пропустить и его.
epicByID := make(map[string]EpicEntry, len(epicPlan.Epics))
for _, e := range epicPlan.Epics {
    epicByID[e.ID] = e
}

var activeEpics []string
for _, epicID := range waveEpics {
    entry := epicByID[epicID]
    cascadeSkip := false
    var missingDep string
    for _, depID := range entry.DependsOn {
        if skipSet[depID] {
            cascadeSkip = true
            missingDep = depID
            break
        }
    }
    if cascadeSkip {
        skipSet[epicID] = true
        waveResults[epicID] = "skipped-cascade"
        fmt.Fprintf(pw, "[wave-%d] %s пропущен (каскад): зависимость %s не завершена\n",
            waveNum, epicID, missingDep)
    } else {
        activeEpics = append(activeEpics, epicID)
    }
}

// Если все эпики волны каскадно пропущены — перейти к waveEnd.
if len(activeEpics) == 0 {
    fmt.Fprintf(pw, "[wave-%d] Все эпики волны пропущены (каскад)\n", waveNum)
    skippedWaves++
    goto waveEnd
}
waveEpics = activeEpics
```

4. При пользовательском skip (строки 716-720, 728-731), добавлять в skipSet:
```go
for _, epicID := range waveEpics {
    waveResults[epicID] = "skipped"
    skipSet[epicID] = true  // <-- ДОБАВИТЬ
}
```

### Тесты

| Тест | Описание |
|------|----------|
| `TestRunInterleaved_CascadeSkip_Direct` | Эпик B зависит от A; A skip → B автоматически skipped-cascade |
| `TestRunInterleaved_CascadeSkip_Transitive` | A→B→C; skip A → B и C каскадно пропущены |
| `TestRunInterleaved_CascadeSkip_PartialWave` | Волна [B, C]; B зависит от A (skip), C независим → только B пропущен |
| `TestRunInterleaved_CascadeSkip_Recovery` | Crash recovery: skipSet восстанавливается из WaveResults |

### Сложность: **S** (~40 строк production, ~120 строк тестов)

---

## Проблема 2: Frozen plan — нет автоматического replanning

**Проблема:** Epic-plan генерируется один раз (Phase 1) и не пересматривается.
Если план оказался неудачным, система продолжает выполнять устаревший план до конца.

**Решение:** Автоматический replan по метрикам волны. После каждой волны проверяются
триггеры: если >50% задач волны failed/skipped, или 2+ волны подряд пропущены —
Ralph автоматически запускает replan оставшихся эпиков. Новый промпт `replan.md`
передаёт контекст завершённых эпиков. После replan пересчитываются DAG и волны.

### Файлы для изменения

| Файл | Что менять |
|------|-----------|
| `cmd/ralph/plan.go` | Добавить `shouldReplan()` триггер-функцию, `replanRemaining()`, пересчёт DAG/waves в цикле |
| `plan/plan.go` | Новая функция `RunReplan(ctx, cfg, PlanOpts, completedEpics)` — обёртка над `RunEpicPlanOnly` |
| `plan/prompts/replan.md` | Новый промпт для пересмотра оставшихся эпиков |
| `plan/state.go` | Добавить поле `ReplanCount int` в `EpicState` |
| `config/config.go` | Новое поле `PlanReplanThreshold float64` (default: 0.5) и `PlanMaxReplans int` (default: 2) |
| `config/defaults.yaml` | Добавить `plan_replan_threshold: 0.5` и `plan_max_replans: 2` |

### Что менять (конкретно)

**`cmd/ralph/plan.go`, функция `runInterleaved`:**

1. Добавить переменную `consecutiveSkippedWaves := 0` и `replanCount := 0` в начало функции.

2. Новая функция `shouldReplan`:
```go
// shouldReplan проверяет триггеры для автоматического replanning.
// Триггеры:
//   - >threshold (default 50%) эпиков волны имеют статус skipped/skipped-cascade
//   - consecutiveSkippedWaves >= 2
func shouldReplan(waveEpics []string, waveResults map[string]string,
    consecutiveSkipped int, threshold float64) bool {
    if consecutiveSkipped >= 2 {
        return true
    }
    if len(waveEpics) == 0 {
        return false
    }
    failed := 0
    for _, id := range waveEpics {
        status := waveResults[id]
        if status == "skipped" || status == "skipped-cascade" {
            failed++
        }
    }
    return float64(failed)/float64(len(waveEpics)) > threshold
}
```

3. После `waveEnd` (после save state, строка ~768), перед code context extraction:
```go
// Автоматический replan: проверить триггеры.
waveSkipped := false
for _, id := range waveEpics {
    if s := waveResults[id]; s == "skipped" || s == "skipped-cascade" {
        waveSkipped = true
        break
    }
}
if waveSkipped {
    consecutiveSkippedWaves++
} else {
    consecutiveSkippedWaves = 0
}

if replanCount < cfg.PlanMaxReplans &&
    shouldReplan(waveEpics, waveResults, consecutiveSkippedWaves, cfg.PlanReplanThreshold) {
    fmt.Fprintf(pw, "\n[replan] Триггер: запуск автоматического replanning...\n")
    if err := replanRemaining(ctx, cfg, opts, completedEpics, pw); err != nil {
        fmt.Fprintf(pw, "[replan] warning: replan failed: %v\n", err)
        // Продолжаем с текущим планом — replan failure не фатальна.
    } else {
        replanCount++
        // Перечитать epic-plan, пересчитать DAG и waves.
        epicPlanData, _ = os.ReadFile(epicPlanPath)
        epicPlan, dag, _ = plan.ParseEpicPlan(epicPlanData)
        waves, _ = plan.TopoSort(dag)
        epicBodies = plan.ExtractEpicBodies(string(epicPlanData))
        // Пересчитать epicNumber.
        epicNumber = make(map[string]int, len(epicPlan.Epics))
        num := 1
        for _, wave := range waves {
            for _, epicID := range wave {
                epicNumber[epicID] = num
                num++
            }
        }
        // Сбросить consecutiveSkippedWaves после успешного replan.
        consecutiveSkippedWaves = 0
        fmt.Fprintf(pw, "[replan] Новый план: %d эпиков, %d волн\n",
            len(epicPlan.Epics), len(waves))
        // Перезапустить цикл волн — break из текущего, outer loop пересоберёт.
        // Реализация: заменить for-range цикл на for-index с goto restart.
    }
}
```

4. Цикл волн нужно будет переписать с `for waveIdx, waveEpics := range waves`
на `for waveIdx := 0; waveIdx < len(waves); waveIdx++` чтобы учесть пересчёт `waves`.

**`plan/plan.go`, новая функция `RunReplan`:**
```go
// RunReplan перегенерирует epic-plan, сохраняя контекст завершённых эпиков.
func RunReplan(ctx context.Context, cfg *config.Config, opts PlanOpts,
    completedEpics map[string]string) error {
    // Строим контекст завершённых эпиков для промпта.
    var completedCtx strings.Builder
    for id, content := range completedEpics {
        fmt.Fprintf(&completedCtx, "## %s (completed)\n%s\n\n", id, content)
    }
    opts.ExistingContent = []byte(completedCtx.String())
    return RunEpicPlanOnly(ctx, cfg, opts)
}
```

**`plan/prompts/replan.md`:**
Промпт инструктирующий Claude перепланировать оставшиеся эпики с учётом:
- Списка завершённых эпиков и их содержимого
- Текущего code context
- Причины replanning (метрики провалов)

**`plan/state.go`:**
Добавить поле `ReplanCount int json:"replan_count,omitempty"` в EpicState.

**`config/config.go`:**
```go
PlanReplanThreshold float64 `yaml:"plan_replan_threshold"`
PlanMaxReplans      int     `yaml:"plan_max_replans"`
```
В `applyPlanDefaults`:
```go
if cfg.PlanReplanThreshold == 0 {
    cfg.PlanReplanThreshold = 0.5
}
if cfg.PlanMaxReplans == 0 {
    cfg.PlanMaxReplans = 2
}
```

### Тесты

| Тест | Описание |
|------|----------|
| `TestShouldReplan_ThresholdExceeded` | >50% skipped → true |
| `TestShouldReplan_ConsecutiveSkipped` | 2 волны подряд пропущены → true |
| `TestShouldReplan_BelowThreshold` | <50% skipped → false |
| `TestRunInterleaved_AutoReplan` | После 2 skipped волн — Phase1 вызывается повторно, waves пересчитываются |
| `TestRunInterleaved_MaxReplansExhausted` | replanCount >= PlanMaxReplans → replan не запускается |
| `TestRunReplan_CompletedContext` | completedEpics передаются в промпт |

### Сложность: **M** (~100 строк production, ~150 строк тестов, 1 новый промпт)

---

## Проблема 3: Wave-level atomicity — грубая гранулярность

**Проблема:** State сохраняется после волны целиком. Если 2 из 3 эпиков волны завершены
и происходит crash — при рестарте вся волна повторяется, включая завершённые эпики.

**Решение:** Per-epic state persistence. Разбить execute волны на per-epic шаги.
После каждого успешного эпика — обновить state. При crash recovery — пропускать
завершённые эпики внутри волны.

### Файлы для изменения

| Файл | Что менять |
|------|-----------|
| `cmd/ralph/plan.go` | Разбить `RunnerFn(merged)` на per-epic цикл, state save после каждого эпика |
| `plan/state.go` | Использовать `CurrentEpic` (поле уже существует) |

### Что менять (конкретно)

**`cmd/ralph/plan.go`, функция `runInterleaved`:**

1. Заменить блок execute (строки 708-738) с единого `RunnerFn(merged)` на per-epic цикл:

```go
// Execute wave via RunnerFunc — per-epic для точного crash recovery.
if opts.RunnerFn != nil {
    for _, epicID := range waveEpics {
        // Пропуск уже завершённых эпиков (crash recovery).
        if completedEpics[epicID] != "" {
            fmt.Fprintf(pw, "[wave-%d] %s уже завершён, пропуск\n", waveNum, epicID)
            continue
        }

        content, ok := results[epicID]
        if !ok {
            continue
        }

        // Сохранить CurrentEpic перед запуском.
        state.CurrentEpic = epicID
        plan.SaveState(statePath, state)  // best-effort

    epicRetry:
        if runErr := opts.RunnerFn(ctx, cfg, content); runErr != nil {
            if opts.NoInteractive {
                fmt.Fprintf(pw, "[wave-%d] %s skipped: %v\n", waveNum, epicID, runErr)
                waveResults[epicID] = "skipped"
                skipSet[epicID] = true
                continue  // следующий эпик в волне
            }
            action := promptWaveFailure(pw, stdinReader, waveNum, runErr)
            switch action {
            case ActionRetry:
                goto epicRetry
            case ActionSkip:
                waveResults[epicID] = "skipped"
                skipSet[epicID] = true
                continue
            case ActionAbort:
                return fmt.Errorf("ralph: interleaved: user aborted at wave %d epic %s: %w",
                    waveNum, epicID, context.Canceled)
            }
        }

        // Эпик успешно завершён.
        waveResults[epicID] = "done"
        completedEpics[epicID] = content

        // State save после каждого эпика.
        state.Completed = keysFromMap(completedEpics)
        state.WaveResults = copyMap(waveResults)
        state.CurrentEpic = ""
        plan.SaveState(statePath, state)
    }

    // Создать git tag после волны (только если хотя бы 1 эпик done).
    anyDone := false
    for _, id := range waveEpics {
        if waveResults[id] == "done" {
            anyDone = true
            break
        }
    }
    if anyDone {
        createWaveTag(pw, cfg.ProjectRoot, runID, waveNum)
    }
}
```

2. Удалить старый блок `mergeWaveContent` + единый `RunnerFn` и блок "Mark epics as done"
(строки 741-749), так как это теперь внутри per-epic цикла.

3. Обновить `waveFullyDone` — уже корректно проверяет per-epic статусы.

### Тесты

| Тест | Описание |
|------|----------|
| `TestRunInterleaved_PerEpicState_CrashRecovery` | 2/3 эпика done → crash → рестарт → только 3-й эпик выполняется |
| `TestRunInterleaved_PerEpicState_PartialSkip` | В волне [A, B, C]: A done, B skip, C done → state корректный |
| `TestRunInterleaved_PerEpicState_CurrentEpic` | CurrentEpic устанавливается перед запуском, сбрасывается после |

### Сложность: **M** (~80 строк рефакторинг, ~100 строк тестов)

---

## Проблема 4: Слабый критерий успеха — нет формальной проверки

**Проблема:** HEAD changed не означает корректный код. AI review читает код, но не
запускает build/test. Нет hard gate на прохождение тестов.

**Решение:** Конфигурируемый `verify_command` в config.yaml. Ralph запускает его как
subprocess после обнаружения коммита, перед переходом к review. Пустой `verify_command`
(default) = текущее поведение (backward compatible). Language-agnostic: пользователь
пишет свою команду (`go test ./...`, `npm test`, `cargo test`, `make test`).

### Файлы для изменения

| Файл | Что менять |
|------|-----------|
| `config/config.go` | Новое поле `VerifyCommand string` + валидация |
| `config/config_test.go` | Тест нового поля |
| `config/defaults.yaml` | `verify_command: ""` (disabled by default) |
| `runner/runner.go` | Новый метод `runVerification()`, вызов после headAfter != cycleStartSHA |
| `runner/runner_test.go` | Тесты verification logic |

### Что менять (конкретно)

**`config/config.go`:**
```go
// В struct Config:
VerifyCommand    string `yaml:"verify_command"`
VerifyTimeout    int    `yaml:"verify_timeout"`  // секунды, default 300
```
В `applyPlanDefaults` (или отдельный `applyRunnerDefaults`):
```go
if cfg.VerifyTimeout == 0 {
    cfg.VerifyTimeout = 300  // 5 минут
}
```

**`runner/runner.go`:**

1. Новый метод на Runner (после строки ~1300, в блоке `consecutiveNoCommit = 0`):

```go
// runVerification запускает verify_command как subprocess в ProjectRoot.
// Возвращает nil если команда не задана или exit 0.
// Возвращает error с stderr output при non-zero exit.
func (r *Runner) runVerification(ctx context.Context) error {
    if r.Cfg.VerifyCommand == "" {
        return nil  // backward compatible: no verification
    }
    log := r.logger()
    log.Info("running verify_command", "cmd", r.Cfg.VerifyCommand)

    timeout := time.Duration(r.Cfg.VerifyTimeout) * time.Second
    vCtx, cancel := context.WithTimeout(ctx, timeout)
    defer cancel()

    // Разбиваем строку на команду и аргументы.
    parts := strings.Fields(r.Cfg.VerifyCommand)
    cmd := exec.CommandContext(vCtx, parts[0], parts[1:]...)
    cmd.Dir = r.Cfg.ProjectRoot

    output, err := cmd.CombinedOutput()
    if err != nil {
        // Обрезать output до 2000 символов для feedback injection.
        outStr := string(output)
        if len(outStr) > 2000 {
            outStr = outStr[:2000] + "\n... (truncated)"
        }
        log.Warn("verify_command failed", "exit", err.Error(), "output_len", len(output))
        return fmt.Errorf("verify_command failed: %s\n%s", err, outStr)
    }
    log.Info("verify_command passed")
    return nil
}
```

2. Вставить вызов после `consecutiveNoCommit = 0` (строка 1298), перед `break // Success`:

```go
// Проверка verify_command (language-agnostic quality gate).
if verifyErr := r.runVerification(ctx); verifyErr != nil {
    log.Warn("verify_command failed, scheduling retry",
        "error", verifyErr.Error())
    // Inject feedback с выводом verify_command.
    if fbErr := InjectFeedback(r.TasksFile,
        taskDescription(taskText), verifyErr.Error()); fbErr != nil {
        log.Warn("verify feedback injection failed", "error", fbErr.Error())
    }
    if r.Metrics != nil {
        r.Metrics.RecordRetry("verify_failed")
    }
    needsRetry = true
    // НЕ делаем break — продолжаем в retry loop.
    // needsRetry будет обработан ниже.
}
```

Но этот блок нужно вставить ВНУТРИ ветки `else` (headAfter != cycleStartSHA),
ПЕРЕД выходом из блока проверки HEAD. Конкретно: после строки 1350 (конец similarity
detection) и перед строкой 1352 (`}`).

Важно: если `needsRetry` уже true (от другой проверки), verify не запускается.
Добавить guard: `if !needsRetry { ... verify ... }`.

### Тесты

| Тест | Описание |
|------|----------|
| `TestRunner_VerifyCommand_Success` | verify_command exit 0 → proceed to review |
| `TestRunner_VerifyCommand_Failure` | verify_command exit 1 → needsRetry=true, feedback injected |
| `TestRunner_VerifyCommand_Empty` | verify_command="" → skip verification (backward compat) |
| `TestRunner_VerifyCommand_Timeout` | verify_command висит → context timeout → retry |
| `TestRunVerification_OutputTruncation` | stdout > 2000 → обрезается |

### Сложность: **S** (~60 строк production, ~100 строк тестов)

---

## Проблема 5: shared_files конфликты

**Проблема:** Два эпика с общими shared_files попадают в одну волну, выполняются
параллельно и создают merge conflicts. Validation выдаёт warning, но не блокирует.

**Решение:** `InjectSharedFileDeps` — автоматическое добавление implicit зависимостей
в DAG между эпиками с пересекающимися shared_files. Конфликтующие эпики попадают
в разные волны. Дополнительно: `shared_files_overlap` повышается до Fatal в validation,
как second line of defense.

### Файлы для изменения

| Файл | Что менять |
|------|-----------|
| `plan/dag.go` | Новая функция `InjectSharedFileDeps(epics []EpicEntry, dag *DAG) (int, error)` |
| `plan/dag_test.go` | Тесты implicit deps |
| `plan/validate.go` | `Fatal: false` → `Fatal: true` для shared_files_overlap (строка 172) |
| `plan/validate_test.go` | Обновить тест — shared_files_overlap теперь Fatal |
| `cmd/ralph/plan.go` | Вызов `InjectSharedFileDeps` между `ParseEpicPlan` и `TopoSort` |

### Что менять (конкретно)

**`plan/dag.go`, новая функция:**

```go
// InjectSharedFileDeps adds implicit dependencies between epics that share
// the same files (SharedFiles overlap). For each shared file modified by
// epics [A, B, C], adds chain A→B→C (B depends on A, C depends on B)
// based on order in the epics slice.
// Returns the number of added edges. Returns error if adding an edge
// would create a cycle (detected via DFS reachability check).
func InjectSharedFileDeps(epics []EpicEntry, dag *DAG) (int, error) {
    // Построить file → []epicID (в порядке epics slice).
    fileToEpics := make(map[string][]string)
    for _, e := range epics {
        for _, f := range e.SharedFiles {
            fileToEpics[f] = append(fileToEpics[f], e.ID)
        }
    }

    added := 0
    for _, ids := range fileToEpics {
        if len(ids) < 2 {
            continue
        }
        // Chain: ids[0] → ids[1] → ids[2] ...
        for i := 1; i < len(ids); i++ {
            from, to := ids[i-1], ids[i]
            // Проверить: зависимость уже есть?
            alreadyExists := false
            for _, dep := range dag.DependsOn[to] {
                if dep == from {
                    alreadyExists = true
                    break
                }
            }
            if alreadyExists {
                continue
            }
            // Проверить: не создаст ли цикл (from достижим из to)?
            if isReachable(dag, from, to) {
                return added, fmt.Errorf("plan: inject shared file deps: "+
                    "adding %s→%s for file would create cycle", to, from)
            }
            dag.DependsOn[to] = append(dag.DependsOn[to], from)
            added++
        }
    }
    return added, nil
}

// isReachable проверяет, достижим ли target из start через DependsOn.
func isReachable(dag *DAG, start, target string) bool {
    visited := make(map[string]bool)
    queue := []string{start}
    for len(queue) > 0 {
        node := queue[0]
        queue = queue[1:]
        if node == target {
            return true
        }
        if visited[node] {
            continue
        }
        visited[node] = true
        queue = append(queue, dag.DependsOn[node]...)
    }
    return false
}
```

**`plan/validate.go`, строка 172:**
```go
Fatal: true,  // было: Fatal: false
```

**`cmd/ralph/plan.go`, между ParseEpicPlan и TopoSort (строки 554-559):**
```go
epicPlan, dag, err := plan.ParseEpicPlan(epicPlanData)
if err != nil {
    return fmt.Errorf("ralph: interleaved: parse epic plan: %w", err)
}

// Inject implicit dependencies для shared_files overlap.
if added, injErr := plan.InjectSharedFileDeps(epicPlan.Epics, &dag); injErr != nil {
    return fmt.Errorf("ralph: interleaved: shared file deps: %w", injErr)
} else if added > 0 {
    fmt.Fprintf(pw, "[plan] Добавлено %d implicit зависимостей для shared_files\n", added)
}

waves, err := plan.TopoSort(dag)
```

### Тесты

| Тест | Описание |
|------|----------|
| `TestInjectSharedFileDeps_NoOverlap` | Нет общих файлов → 0 added, DAG не изменён |
| `TestInjectSharedFileDeps_TwoEpics` | A и B разделяют config.yaml → B зависит от A |
| `TestInjectSharedFileDeps_ThreeEpics` | A, B, C → chain A→B→C |
| `TestInjectSharedFileDeps_ExistingDep` | Зависимость уже есть → skip, 0 added |
| `TestInjectSharedFileDeps_CycleDetection` | A→B уже есть, shared file добавляет B→A → error |
| `TestIsReachable_DirectPath` | A→B: true |
| `TestIsReachable_NoPath` | A, B: false |
| `TestValidateEpicPlan_SharedFilesOverlap_Fatal` | shared_files_overlap теперь Fatal=true |

### Сложность: **M** (~60 строк production, ~150 строк тестов)

---

## Проблема 6: Асимметрия error recovery для GenerateWave

**Проблема:** GenerateWave не имеет retry. Любая ошибка генерации (API timeout, rate limit)
сразу прерывает весь interleaved run. Execute→Review имеет полный набор recovery
(retry, backoff, gate), а GenerateWave — ничего.

**Решение:** Retry с exponential backoff для genWave. При исчерпании retry — dispatch
в существующий R/S/A menu (interactive) или auto-skip (non-interactive).
Новое поле конфига `plan_max_gen_retries` (default: 2).

### Файлы для изменения

| Файл | Что менять |
|------|-----------|
| `cmd/ralph/plan.go` | Обернуть `genWave` в retry loop с backoff, dispatch в R/S/A |
| `config/config.go` | Новое поле `PlanMaxGenRetries int` |
| `config/defaults.yaml` | `plan_max_gen_retries: 2` |

### Что менять (конкретно)

**`config/config.go`:**
```go
PlanMaxGenRetries int `yaml:"plan_max_gen_retries"`
```
В `applyPlanDefaults`:
```go
if cfg.PlanMaxGenRetries == 0 {
    cfg.PlanMaxGenRetries = 2
}
```
Экспортированный default:
```go
const DefaultPlanMaxGenRetries = 2
```

**`cmd/ralph/plan.go`, блок `if !cacheHit` (строки 663-691):**

Заменить прямой вызов `genWave` на retry loop:

```go
if !cacheHit {
    // Cache miss: clean stale files.
    for _, epicID := range waveEpics {
        n := epicNumber[epicID]
        staleFile := filepath.Join(cfg.ProjectRoot, opts.OutputDir,
            fmt.Sprintf("epic-%d-%s.md", n, epicID))
        os.Remove(staleFile)
    }

    maxGenRetries := cfg.PlanMaxGenRetries
    if maxGenRetries <= 0 {
        maxGenRetries = 1
    }
    var genErr error
    for genAttempt := 0; genAttempt < maxGenRetries; genAttempt++ {
        results, _, genErr = genWave(ctx, cfg, plan.WaveOpts{
            Inputs:             opts.Inputs,
            EpicPlan:           epicPlan,
            EpicBodies:         epicBodies,
            WaveEpics:          waveEpics,
            WaveNumber:         waveNum,
            CompletedEpics:     completedEpics,
            CodeContextSummary: codeContext,
            KnowledgeSummary:   knowledgeSummary,
            Stack:              opts.Stack,
            OutputDir:          opts.OutputDir,
            MaxRetries:         opts.MaxRetries,
            NoReview:           opts.NoReview,
            ProgressWriter:     pw,
        })
        if genErr == nil {
            break
        }
        if genAttempt < maxGenRetries-1 {
            backoff := time.Duration(1<<uint(genAttempt)) * time.Second
            fmt.Fprintf(pw, "[wave-%d] Ошибка генерации (попытка %d/%d): %v, повтор через %s\n",
                waveNum, genAttempt+1, maxGenRetries, genErr, backoff)
            time.Sleep(backoff)
        }
    }
    if genErr != nil {
        // Retry исчерпан → dispatch в R/S/A (или auto-skip).
        if opts.NoInteractive {
            fmt.Fprintf(pw, "[wave-%d] generation failed, auto-skip: %v\n", waveNum, genErr)
            for _, epicID := range waveEpics {
                waveResults[epicID] = "skipped"
                skipSet[epicID] = true
            }
            skippedWaves++
            goto waveEnd
        }
        action := promptWaveFailure(pw, stdinReader, waveNum, genErr)
        switch action {
        case ActionRetry:
            // Полный retry волны — goto начало генерации.
            // Реализация: обернуть генерацию в labeled block.
            goto waveGenerate  // метка перед блоком генерации
        case ActionSkip:
            for _, epicID := range waveEpics {
                waveResults[epicID] = "skipped"
                skipSet[epicID] = true
            }
            skippedWaves++
            goto waveEnd
        case ActionAbort:
            return fmt.Errorf("ralph: interleaved: user aborted at wave %d: %w",
                waveNum, context.Canceled)
        }
    }
}
```

Примечание: для `ActionRetry` из R/S/A menu нужно добавить label `waveGenerate:`
перед блоком cache check. Либо обернуть всю генерацию в отдельную функцию
`generateWithRetry` для чистоты.

### Тесты

| Тест | Описание |
|------|----------|
| `TestRunInterleaved_GenWaveRetry_TransientError` | Первый genWave → error, второй → success |
| `TestRunInterleaved_GenWaveRetry_Exhausted_AutoSkip` | Все retry failed + no-interactive → auto-skip |
| `TestRunInterleaved_GenWaveRetry_Exhausted_RSA_Skip` | R/S/A menu → Skip |
| `TestRunInterleaved_GenWaveRetry_Exhausted_RSA_Abort` | R/S/A menu → Abort |
| `TestRunInterleaved_GenWaveRetry_BackoffTiming` | Backoff: 1s, 2s, 4s (через trackingSleep) |

### Сложность: **S** (~50 строк production, ~120 строк тестов)

---

## Порядок реализации

```
P1 (cascade skip) ──┐
                     ├──→ P5 (shared_files implicit deps) [зависит от P1: использует skipSet]
P6 (genWave retry) ─┘
                         ↓
P4 (verify_command) ─────→ (независим, можно параллельно)
                         ↓
P3 (per-epic state) ─────→ (зависит от P1: per-epic skip logic уже в P1)
                         ↓
P2 (auto replan) ────────→ (самый сложный, зависит от P3: replan пересчитывает waves)
```

**Рекомендуемая последовательность:**

| Шаг | Проблема | Сложность | Зависимости | Описание |
|-----|----------|-----------|-------------|----------|
| 1   | P1       | S         | —           | Каскадный skip |
| 2   | P6       | S         | —           | GenWave retry + backoff |
| 3   | P4       | S         | —           | verify_command |
| 4   | P5       | M         | P1          | InjectSharedFileDeps |
| 5   | P3       | M         | P1          | Per-epic state persistence |
| 6   | P2       | M         | P3          | Auto replan по метрикам |

Шаги 1-3 независимы и могут выполняться параллельно.

---

## Таблица: файлы x проблемы

| Файл | P1 | P2 | P3 | P4 | P5 | P6 |
|------|:--:|:--:|:--:|:--:|:--:|:--:|
| `cmd/ralph/plan.go`      | X | X | X |   | X | X |
| `config/config.go`       |   | X |   | X |   | X |
| `config/config_test.go`  |   | X |   | X |   | X |
| `config/defaults.yaml`   |   | X |   | X |   | X |
| `plan/dag.go`            |   |   |   |   | X |   |
| `plan/dag_test.go`       |   |   |   |   | X |   |
| `plan/validate.go`       |   |   |   |   | X |   |
| `plan/validate_test.go`  |   |   |   |   | X |   |
| `plan/plan.go`           |   | X |   |   |   |   |
| `plan/state.go`          |   | X |   |   |   |   |
| `plan/prompts/replan.md` |   | X |   |   |   |   |
| `runner/runner.go`       |   |   |   | X |   |   |
| `runner/runner_test.go`  |   |   |   | X |   |   |
| `cmd/ralph/plan_test.go` | X | X | X |   | X | X |

**Горячая точка:** `cmd/ralph/plan.go` затрагивается 5 из 6 проблем — все изменения
в функции `runInterleaved`. Рекомендуется делать P1 первым, чтобы остальные PR
работали с обновлённой базой.

---

## Общая оценка

| Метрика | Значение |
|---------|----------|
| Общий объём production кода | ~400 строк |
| Общий объём тестов | ~740 строк |
| Новые файлы | 1 (`plan/prompts/replan.md`) |
| Новые поля конфига | 5 (`verify_command`, `verify_timeout`, `plan_replan_threshold`, `plan_max_replans`, `plan_max_gen_retries`) |
| Новые exported функции | 3 (`InjectSharedFileDeps`, `RunReplan`, `isReachable`) |
| Breaking changes | 0 (все изменения backward compatible) |
| Ориентировочное время | 5-7 дней на все 6 проблем |

### Риски

1. **P2 (replan) — качество промпта.** Replan может сгенерировать худший план.
   Смягчение: `PlanMaxReplans=2` ограничивает количество попыток.

2. **P3 (per-epic state) — рефакторинг execute блока.** Разбиение merged → per-epic
   меняет семантику RunnerFn (получает один эпик вместо всех). Нужно обновить тесты.

3. **P5 (shared_files) — непредвиденные циклы.** Implicit deps могут создать цикл,
   если explicit deps уже существуют в обратном направлении. Смягчение: `isReachable`
   проверка перед каждым добавлением.

4. **`cmd/ralph/plan.go` — горячая точка.** 5 проблем меняют одну функцию. Строгий
   порядок PR (P1 → P5/P3 → P2) минимизирует конфликты.
