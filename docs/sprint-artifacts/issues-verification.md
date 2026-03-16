# Верификация сводного трекера проблем (P-01 -- P-24)

Дата верификации: 2026-03-16
Верифицировано по текущему состоянию кода на ветке `feat/epic9-alt`.

---

## Сводная таблица

| # | Проблема | В коде? | Строки | Приоритет OK? | Примечание |
|---|----------|---------|--------|---------------|------------|
| P-01 | Каскадный skip зависимых эпиков | **ДА** | `cmd/ralph/plan.go:612-754` | P0 -- согласен | Нет `skipSet`, нет проверки зависимостей при skip |
| P-02 | BLOCKER marker в execute | **ДА** | `runner/prompts/execute.md` (весь файл) | P0 -- согласен | Ни слова о "BLOCKER", "невыполнима", "infeasible" |
| P-03 | GenWave retry + backoff | **ДА** | `cmd/ralph/plan.go:688-689` | P0 -- согласен | `genErr != nil` -> немедленный `return`, ни retry ни backoff |
| P-04 | Трёхслойная blocker detection | **ДА** | `runner/runner.go:1284-1295` | P1 -- согласен | Есть только stuck detection (InjectFeedback), нет ClassifyFailure |
| P-05 | Per-epic state persistence | **ДА** | `cmd/ralph/plan.go:626-639, 755-768` | P1 -- согласен | State сохраняется per-wave, не per-epic; CurrentEpic никогда не устанавливается |
| P-06 | Tail replan | **ДА** | `cmd/ralph/plan.go:612-785` | P1 -- согласен | Ноль механизмов replanning -- frozen plan до конца |
| P-07 | shared_files_overlap -- warning | **ДА** | `plan/validate.go:168-176` | P1 -- согласен | `Fatal: false` (строка 173) -- warning, не блокирует |
| P-08 | verify_command | **ДА** | Отсутствует в кодовой базе | P1 -- согласен | Нет ни поля в Config, ни логики verify |
| P-09 | Max turns для fix-сессий | **ЧАСТИЧНО** | `runner/progressive.go:164-173`, `config/defaults.yaml:2` | P1 -> **P2** | DynamicChunkSize решает chunking; default max_turns=15 (было 10); основная проблема смягчена |
| P-10 | Wave regeneration при --force | **ДА** | `cmd/ralph/plan.go:650-661` | P1 -- согласен | Кеш работает при совпадении хешей; `--force` обходит кеш |
| P-11 | Resume skip при stuck | **ДА** | `runner/runner.go:1422-1426` | P2 -- согласен | ResumeExtractFn вызывается при КАЖДОМ retry, без guard на consecutiveNoCommit |
| P-12 | 4-level classification | **ДА** | Отсутствует | P2 -- согласен | Нет ClassifySession -- бинарный success/fail |
| P-13 | Fallback prompt strategy | **ДА** | Отсутствует | P2 -- согласен | Нет изменения стратегии при повторных failure |
| P-14 | Blocker persistence (runner.Run) | **ДА** | Отсутствует | P2 -- согласен | Нет blockers.json, нет cascade skip в standalone mode |
| P-15 | Review cost 4x | **ДА** | `runner/runner.go:383-400` | P2 -- согласен | 5 sub-agents -- архитектурное решение, не баг; design question |
| P-16 | Review no-output | **ДА** | `runner/runner.go:1536-1557` | P2 -- согласен | Есть retry (maxReviewFailedRetries=3), но нет root cause analysis |
| P-17 | NDI checkpoints | **ДА** | Отсутствует | P3 -- согласен | Нет checkpoint/.../snapshot файлов |
| P-18 | Формальные инварианты | **ДА** | Отсутствует | P3 -- согласен | Нет ValidateWaveInvariants |
| P-19 | Micro-diagnostic (Haiku) | **ДА** | Отсутствует | P3 -- согласен | Нет RunMicroDiagnostic |
| P-20 | Task output contract | **ДА** | `cmd/ralph/plan.go:709` | P3 -- согласен | `mergeWaveContent(results)` -- без валидации содержимого |
| P-21 | Runtime-несовместимости | **ДА** | Отсутствует | P3 -- согласен | Нет межволновой проверки совместимости |
| P-22 | LEARNINGS -> replan trigger | **ДА** | Отсутствует | P3 -- согласен | LEARNINGS читаются для prompt injection, но не влияют на план |
| P-23 | Ранняя валидация epic-plan | **НЕТ** | `plan/validate.go:75-180` | P3 -> **ЗАКРЫТЬ** | Все 9 проверок выполняются на этапе парсинга, до DAG/wave build |
| P-24 | Filtered findings=0 guard | **НЕТ** | `runner/runner.go:1634-1645` | P3 -> **ЗАКРЫТЬ** | Полностью исправлено: filtered=0 -> ClearFindingsFile + SkipTask + break |

---

## Детальный анализ каждой проблемы

### P-01: Каскадный skip зависимых эпиков [P0] -- ПОДТВЕРЖДЕНА

**В коде:** В `cmd/ralph/plan.go:612-754` цикл `for waveIdx, waveEpics := range waves` обрабатывает все волны последовательно. При skip волны (строки 714-720):
```go
for _, epicID := range waveEpics {
    waveResults[epicID] = "skipped"
}
skippedWaves++
goto waveEnd
```

Зависимые эпики в следующих волнах **никак не проверяются**. Нет `skipSet`, нет проверки `waveResults` зависимостей перед генерацией. DAG строится только для определения порядка волн (`plan.TopoSort`), но не для cascade skip.

**Пример:** Эпик A в волне 1 пропущен -> эпик B (depends_on: A) в волне 2 всё равно генерируется и выполняется.

**Приоритет:** P0 верный -- самая опасная логическая дыра.

---

### P-02: BLOCKER marker в execute [P0] -- ПОДТВЕРЖДЕНА

**В коде:** Файл `runner/prompts/execute.md` -- прочитан полностью. Grep по "BLOCKER", "невыполним", "infeasible", "impossible" -- **ноль результатов**.

Prompt не содержит никакой инструкции для Claude о том, как сигнализировать о невыполнимости задачи. Executor при невозможности будет retry'ить до MaxIterations.

**Приоритет:** P0 верный -- $9+ потерь на каскаде retry.

---

### P-03: GenWave retry + backoff [P0] -- ПОДТВЕРЖДЕНА

**В коде:** `cmd/ralph/plan.go:688-689`:
```go
if genErr != nil {
    return fmt.Errorf("ralph: interleaved: wave %d: %w", waveNum, genErr)
}
```

Любая ошибка генерации (API timeout, rate limit, validation failure) -- немедленный return с ошибкой. Нет retry, нет backoff, нет различения retryable/non-retryable. При этом execute-фаза (`runner/runner.go:1354-1431`) имеет полноценный exponential backoff с resume extraction.

**Приоритет:** P0 верный -- асимметрия error recovery.

---

### P-04: Трёхслойная blocker detection [P1] -- ПОДТВЕРЖДЕНА

**В коде:** Текущий stuck detection (`runner/runner.go:1284-1295`):
```go
if r.Cfg.StuckThreshold > 0 && consecutiveNoCommit >= r.Cfg.StuckThreshold {
    stuckMsg := fmt.Sprintf("No commit in last %d attempts. Consider a different approach.", consecutiveNoCommit)
    // InjectFeedback -- но НЕ прерывает выполнение
}
```

Stuck detection:
- **Слой 1 (behavioral):** Есть `consecutiveNoCommit` + `StuckThreshold`, но он только inject feedback, не skip/stop.
- **Слой 2 (BLOCKER marker):** Не существует (см. P-02).
- **Слой 3 (ClassifyFailure):** Не существует. Нет файла `runner/classify.go`.

При stuck задача продолжает retry до MaxIterations, потом emergency gate (если включены) или ошибка.

**Приоритет:** P1 верный -- зависит от P-02.

---

### P-05: Per-epic state persistence [P1] -- ПОДТВЕРЖДЕНА

**В коде:** State сохраняется дважды: перед волной (`plan.go:626-639`) и после волны (`plan.go:755-768`). Обе записи -- per-wave, не per-epic:
```go
state := &plan.EpicState{
    Wave:      waveNum,
    Completed: keysFromMap(completedEpics),
    ...
}
```

Поле `CurrentEpic` определено в `plan/state.go:18`, но **нигде не устанавливается** в production коде. Grep по `CurrentEpic` в `cmd/ralph/plan.go` -- **ноль результатов**. При crash между эпиками 2 и 3 из волны -- вся волна переисполняется.

**Приоритет:** P1 верный.

---

### P-06: Tail replan [P1] -- ПОДТВЕРЖДЕНА

**В коде:** В `cmd/ralph/plan.go:612-785` -- единственный `for waveIdx, waveEpics := range waves` цикл. Переменная `waves` вычисляется один раз (строка 559) и **никогда не пересчитывается**. Нет:
- `shouldReplan()` функции
- `replanRemaining()` функции
- `ReplanCount` поля в EpicState
- Промпта `replan.md`

Epic-plan замороженный. Даже если 100% эпиков скипнуты, следующие волны генерируются по тому же плану.

Отдельно существует `cmd/ralph/replan.go` (CLI-команда), но это ручной replan, не автоматический.

**Приоритет:** P1 верный.

---

### P-07: shared_files_overlap -- warning, не fatal [P1] -- ПОДТВЕРЖДЕНА

**В коде:** `plan/validate.go:168-173`:
```go
errs = append(errs, ValidationError{
    Field:   "shared_files_overlap",
    Message: fmt.Sprintf("file %q modified by epics %v in same wave", file, owners),
    Fix:     "Add dependency between epics or move shared file changes to separate epic",
    Fatal:   false,  // <-- WARNING, не блокирует
})
```

`Fatal: false` означает что `hasFatalErrors()` вернёт `false` даже при конфликтах shared_files. DAG строится только по `depends_on`, shared_files никак не влияют на scheduling.

**Приоритет:** P1 верный.

---

### P-08: verify_command [P1] -- ПОДТВЕРЖДЕНА

**В коде:** Grep по `verify_command`, `VerifyCommand` во всей кодовой базе Go-файлов -- **ноль результатов**. Нет поля в `Config`, нет логики выполнения команды проверки после коммита. Единственный критерий успеха -- `HEAD changed` (строки runner.go:1276-1296).

**Приоритет:** P1 верный.

---

### P-09: Max turns для fix-сессий [P1] -- ЧАСТИЧНО РЕШЕНА

**В коде:**
1. `config/defaults.yaml:2` -- `max_turns: 15` (ранее было 10, увеличено).
2. `runner/progressive.go:164-173` -- `DynamicChunkSize` вычисляет chunk size из max_turns:
   ```go
   chunk := (maxTurns - 4) / 3  // overhead=4 (read+test+add+commit), costPerFinding=3
   ```
   Для max_turns=15: chunk = (15-4)/3 = 3. Т.е. максимум 3 findings за execute.
3. `runner/runner.go:1615-1624` -- chunking применяется к findings перед записью.

Max_turns всё ещё фиксированный (15), НЕ адаптивный. Но chunking ограничивает число findings на execute до 3, что решает основную проблему.

**Приоритет:** Предлагаю понизить до **P2** -- основная проблема смягчена через chunking.

---

### P-10: Wave regeneration при --force [P1] -- ПОДТВЕРЖДЕНА

**В коде:** `cmd/ralph/plan.go:650-661` -- кеш проверяется при совпадении `EpicPlanHash` и `CompletedHash`:
```go
if existingState != nil &&
    existingState.EpicPlanHash == currentPlanHash &&
    existingState.CompletedHash == currentCompletedHash {
    cached, ok := loadCachedWaveTasks(...)
```

Но `--force` не влияет на эту логику напрямую. Проблема возникает когда:
- State отсутствует (первый запуск или удалён) -- кеш не срабатывает
- Hash изменился (другие задачи завершены) -- новые task hash'и
- Reconcile не может сопоставить old [task:abc123] с new hash'ами

**Приоритет:** P1 верный.

---

### P-11: Resume skip при stuck [P2] -- ПОДТВЕРЖДЕНА

**В коде:** `runner/runner.go:1422-1426`:
```go
// Resume-extraction: capture WIP state before retry
if reErr := r.ResumeExtractFn(ctx, rc, sessionID); reErr != nil {
    return fmt.Errorf("runner: retry: resume extract: %w", reErr)
}
```

Этот код вызывается при **каждом** retry, без проверки `consecutiveNoCommit`. Даже если задача stuck уже 5 раз подряд, resume extraction ($0.26) запускается на каждой попытке. Guard `if sessionID != ""` в `ResumeExtraction` (строка 553) спасает только если sessionID пуст, но после ExitError sessionID парсится (строка 1170-1171).

**Приоритет:** P2 верный.

---

### P-12: 4-level classification [P2] -- ПОДТВЕРЖДЕНА

**В коде:** Нет `ClassifySession`, нет файла `runner/classify.go`. Бинарная логика:
- `execErr != nil` + `ExitError` -> retry
- `execErr == nil` + HEAD changed -> success
- `execErr == nil` + HEAD unchanged -> retry (no_commit)

Нет различения "crash" от "невыполнима". Все retry имеют одинаковый budget.

**Приоритет:** P2 верный.

---

### P-13: Fallback prompt strategy [P2] -- ПОДТВЕРЖДЕНА

**В коде:** При retry (`runner/runner.go:1408-1431`) нет изменения стратегии:
- Prompt не меняется (одинаковый executeTemplate)
- Model не меняется (всегда `cfg.ModelExecute`)
- Reasoning level меняется только через ProgressiveParams, но это про review, не execute

Execute retry -- полное повторение с тем же prompt. Единственное отличие -- InjectFeedback при stuck, но это мягкий hint, не prompt strategy change.

**Приоритет:** P2 верный.

---

### P-14: Blocker persistence для standalone runner.Run [P2] -- ПОДТВЕРЖДЕНА

**В коде:** Нет `.ralph/blockers.json`, нет `WriteBlocker`, `ReadBlockers`, `FilterBlockedTasks`. Standalone `runner.Run` обрабатывает задачи из sprint-tasks.md последовательно без cross-task blocker intelligence.

**Приоритет:** P2 верный.

---

### P-15: Review дороже execute в 4x [P2] -- ПОДТВЕРЖДЕНА (design question)

**В коде:** 5 sub-agents определены в `runner/runner.go:383-400`:
```go
agents := []agentDef{
    {"quality", agentQualityPrompt},
    {"implementation", agentImplementationPrompt},
    {"simplification", agentSimplificationPrompt},
    {"design-principles", agentDesignPrinciplesPrompt},
    {"test-coverage", agentTestCoveragePrompt},
}
```

Это архитектурное решение, не баг. `selectReviewModel` (строка 121-130) уже использует light model для мелких diff.

**Приоритет:** P2 верный -- design question, не urgent fix.

---

### P-16: Review session no-output [P2] -- ПОДТВЕРЖДЕНА

**В коде:** `runner/runner.go:1536-1557`:
```go
if rr.Failed {
    reviewFailedCount++
    if reviewFailedCount >= maxReviewFailedRetries {  // maxReviewFailedRetries = 3
        // skip task
    }
    skipExecutePhase = true
    continue // retry review
}
```

Retry есть (до 3 раз), но нет анализа причин (context overflow, sub-agent timeout). Мониторинг.

**Приоритет:** P2 верный.

---

### P-17: NDI checkpoints [P3] -- ПОДТВЕРЖДЕНА

**В коде:** Нет `runner/checkpoint.go`, нет `SaveCheckpoint`/`LoadCheckpoint`. Частичная реализация через `ReconcileOnStartup` (preflight.go:131-153), но без explicit file snapshots.

**Приоритет:** P3 верный.

---

### P-18: Формальные инварианты [P3] -- ПОДТВЕРЖДЕНА

**В коде:** Нет `ValidateWaveInvariants`. `plan/validate.go` валидирует epic-plan структуру, но не runtime инварианты (зависимый эпик не исполняется при skipped dependency и т.п.).

**Приоритет:** P3 верный.

---

### P-19: Micro-diagnostic [P3] -- ПОДТВЕРЖДЕНА

**В коде:** Нет `RunMicroDiagnostic`, нет отдельной Haiku-сессии для анализа failure.

**Приоритет:** P3 верный.

---

### P-20: Task output contract [P3] -- ПОДТВЕРЖДЕНА

**В коде:** `cmd/ralph/plan.go:709`:
```go
merged := mergeWaveContent(results)
```

`mergeWaveContent` (строка 842-854) просто join'ит строки через `\n\n---\n\n`. Нет валидации: не проверяется наличие task markers, не проверяется формат.

**Приоритет:** P3 верный.

---

### P-21: Runtime-несовместимости между эпиками [P3] -- ПОДТВЕРЖДЕНА

**В коде:** Между волнами (`cmd/ralph/plan.go:770-771`) извлекается только code context:
```go
codeContext, _ = ccFn(cfg, codeContextBudget)
```

Нет `go build`, нет `go test`, нет проверки совместимости изменений.

**Приоритет:** P3 верный.

---

### P-22: LEARNINGS -> replan trigger [P3] -- ПОДТВЕРЖДЕНА

**В коде:** LEARNINGS читаются в `buildKnowledgeSummary` (`plan.go:858-872`) для injection в prompt генерации следующей волны. Но содержимое LEARNINGS **не анализируется** для trigger'а replanning -- оно просто передаётся Claude как контекст.

**Приоритет:** P3 верный.

---

### P-23: Ранняя валидация epic-plan [P3] -- **НЕ ПОДТВЕРЖДЕНА -- ПРЕДЛАГАЮ ЗАКРЫТЬ**

**В коде:** `plan/validate.go:75-180` (`ValidateEpicPlan`) выполняет **9 проверок**:
1. `yaml_parse` -- парсинг YAML (строка 79)
2. `id_format` -- формат ID (через ParseEpicPlan -> mapParseError)
3. `id_unique` -- уникальность ID (через ParseEpicPlan -> mapParseError)
4. `dep_ref` -- ссылки depends_on (строки 102-120)
5. `dag_cycle` -- циклы в DAG (строки 122-135)
6. `markdown_section` -- наличие ## секций (строки 137-148)
7. `epic_count` -- число эпиков 1-20 (строки 86-100)
8. `interface_consistency` -- placeholder (строка 150)
9. `shared_files_overlap` -- конфликты (строки 154-176)

Все логические проверки (unknown dependency, cycle) выполняются **на этапе парсинга**, до построения DAG и wave execution. Критика З-10 уже закрыта существующей реализацией.

**Рекомендация:** Закрыть P-23.

---

### P-24: Filtered findings=0 guard [P3] -- **НЕ ПОДТВЕРЖДЕНА -- ИСПРАВЛЕНО**

**В коде:** `runner/runner.go:1632-1645`:
```go
// If filtering reduced findings to zero, treat as implicitly clean.
// Mark the task done so the outer loop advances; no execute needed.
if len(rr.Findings) == 0 {
    log.Info("review accepted: all findings filtered below threshold",
        "task", taskText,
    )
    _ = ClearFindingsFile(r.Cfg.ProjectRoot)
    commitOrphanedFixes(ctx, r.Git, TaskHash(taskText), log)
    taskDescFilter := taskDescription(taskText)
    if skipErr := SkipTask(r.TasksFile, taskDescFilter); skipErr != nil {
        log.Warn("review accepted: skip task warning", "err", skipErr.Error())
    }
    break
}
```

Полностью реализовано:
1. `len(rr.Findings) == 0` после filtering -> treat as clean
2. `ClearFindingsFile` -- удаление файла
3. `commitOrphanedFixes` -- коммит оставшихся изменений
4. `SkipTask` -- пометка задачи done
5. `break` -- выход из review cycle loop

Дополнительно, строки 1566-1574:
```go
if len(rr.Findings) == 0 {
    log.Info("review returned non-clean but zero findings, accepting as clean")
    _ = ClearFindingsFile(r.Cfg.ProjectRoot)
    break
}
```

**Рекомендация:** Закрыть P-24.

---

## Итого

| Категория | Количество |
|-----------|-----------|
| Подтверждены (ДА) | **20** |
| Частично решены | **1** (P-09) |
| Не подтверждены (закрыть) | **2** (P-23, P-24) |
| Приоритет изменить | **1** (P-09: P1 -> P2) |

### Рекомендуемые действия:
1. **Закрыть P-23** -- валидация epic-plan уже реализована в validate.go (9 проверок)
2. **Закрыть P-24** -- filtered findings=0 guard полностью реализован (2 guard'а в runner.go)
3. **Понизить P-09 до P2** -- DynamicChunkSize + max_turns=15 существенно смягчили проблему
4. Остальные 21 проблема подтверждены в коде с корректными приоритетами
