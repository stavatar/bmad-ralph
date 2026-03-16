# Верификация плана v2: 3 бага Runner

Дата: 2026-03-15
Верификатор: независимый анализ кода

---

## Баг 1: Правки на диске не коммитятся (orphaned review fixes)

### Воспроизведение сценария (задача Submission из wave2-analysis)

1. Execute делает правки (judge0Token @unique, updatedAt, composite @@index, CI wiring), тесты GREEN
2. Execute не успевает `git commit` (max_turns=10 исчерпан)
3. Следующий execute retry видит `headAfter == cycleStartSHA` (строка 1273) -> `needsRetry = true`
4. Через несколько retry: `executeAttempts >= MaxIterations` -> emergency gate или ошибка
5. Задача переходит к следующей итерации outer loop (строка 969)
6. На следующей итерации: `PreFlightCheck` (строка 991) находит коммит `dfd4613` с `[task:hash]` -> `skip=true` -> `return nil`
7. **Правки навечно на диске, runner завершается**

### Пошаговый trace плана v2

**Шаг 1: DirtyFiles добавлен в GitClient** (git.go)
- План добавляет `DirtyFiles(ctx) ([]string, error)` в интерфейс
- Реализация фильтрует `??` и `!!` строки -- корректно
- **Тут план v2 работает**

**Шаг 2: PreFlightCheck проверяет dirty** (preflight.go)
- После проверки findings, перед `return skip=true`, вызывается `git.DirtyFiles(ctx)`
- Если `len(dirty) > 0` -> `skip=false`, reason "commit found but working tree dirty"
- **Тут план v2 работает**

**Шаг 3: Критический вопрос -- ГДЕ вызывается PreFlightCheck?**

Проверяю `runner.go`:
- Строка 991: `PreFlightCheck` вызывается **ровно один раз** -- в начале каждой итерации outer loop (`for i := 0; i < r.Cfg.MaxIterations; i++`)
- Строка 960: `ReconcileOnStartup` вызывает `PreFlightCheck` для всех open задач -- **один раз при старте Execute**

**Внутри review cycle (строки 1026-1745) PreFlightCheck НЕ вызывается.**

Сценарий Submission:
1. Outer loop итерация i=0: `PreFlightCheck` -- коммита нет -> `skip=false` (OK, первый запуск)
2. Execute -> commit `dfd4613`
3. Review -> findings 5 штук -> записаны в review-findings.md
4. Вложенный review cycle: Execute fix session -> правки на диске, тесты GREEN, **не закоммитил**
5. `headAfter == cycleStartSHA` -> retry
6. Retry тоже не коммитит -> `executeAttempts >= MaxIterations`
7. Задача пропускается (skipTask или reviewExhausted)
8. Outer loop итерация i=1: **Тут PreFlightCheck вызывается снова**
9. PreFlightCheck: коммит `dfd4613` найден + **DirtyFiles -> ["schema.prisma", "test.ts", ...]** -> `skip=false`
10. Runner продолжает execute на эту задачу

**Вывод: PreFlightCheck с проверкой DirtyFiles СРАБОТАЕТ, потому что outer loop вернётся к той же задаче (она не помечена [x]).**

НО -- есть нюанс на строке 991-998:
```go
if skip, reason := PreFlightCheck(...); skip {
    return nil // clean exit — do not mark [x] here, do not continue to next task
}
```

Если `skip=true` -> runner делает `return nil` и **полностью завершается**. ReconcileOnStartup при следующем запуске пометит [x].

Если `skip=false` (наш случай с dirty files) -> runner продолжает execute на ту же задачу. Execute увидит dirty файлы + уже существующий коммит `[task:hash]`. Executor может:
- Либо закоммитить orphaned changes (идеальный сценарий)
- Либо сделать новые правки поверх

**Ключевой момент: runner после `skip=false` запускает полный execute на задачу заново.** Executor Claude видит в промпте задачу и `review-findings.md` (если есть). Правки уже на диске. Если executor запустит тесты -> GREEN -> commit. Это ДОЛЖНО сработать.

**НО** есть ещё один сценарий: `return nil` на строке 997 при `skip=true`. В текущем коде после dirty check с ошибкой план v2 возвращает `skip=true`:
```
if dirtyErr != nil {
    return true, "commit found, dirty check failed"
}
```
Это **неправильное fallback поведение**: если DirtyFiles вернул ошибку, план считает "best effort, как было раньше" и пропускает задачу. Но "как было раньше" = потеря правок. Ошибка в DirtyFiles -> правки тоже потеряны.

### Второй критический момент: review cycle loop

Внутри review cycle (строки 1026-1745) нет вызова PreFlightCheck. Сценарий:
1. Execute -> commit (review cycle 1)
2. Review -> findings
3. Execute fix -> правки на диске, НЕ закоммитил
4. `headAfter != cycleStartSHA`? НЕТ, потому что cycleStartSHA обновляется в начале каждого review cycle (строка 1091-1098)

Стоп. Перечитаю внимательнее. `cycleStartSHA` назначается на строке 1098:
```go
cycleStartSHAv, cycleStartErr := r.Git.HeadCommit(ctx)
cycleStartSHA := cycleStartSHAv
```

Это ВНЕ inner review cycle loop. cycleStartSHA назначается **один раз перед execute retry loop** (строка 1091), а не в начале каждого review cycle.

Review cycle loop начинается на строке 1026 (`for {`). Внутри:
- `if !skipExecutePhase { ... }` (строки 1032-1438) -- execute + retry loop
- Review (строки 1441-1745)

Но cycleStartSHA вычисляется внутри `if !skipExecutePhase` блока (строка 1091). Значит при втором проходе review cycle, cycleStartSHA пересчитывается если skipExecutePhase=false.

Так что при review cycle 2:
1. skipExecutePhase=false
2. cycleStartSHA = текущий HEAD (включая коммит от cycle 1)
3. Execute запускается -> если не закоммитил -> headAfter == cycleStartSHA -> needsRetry

**Правки остаются на диске. PreFlightCheck не вызывается внутри review cycle.**

Но после выхода из review cycle (через executeAttempts exhausted -> skipTask=true или reviewExhausted=true), outer loop делает `continue` -> следующая итерация outer loop -> taskText = та же задача (она не [x]) -> PreFlightCheck с DirtyFiles check.

**Если задача была skipped (skipTask=true):**
Строка 1382-1386: `SkipTask(r.TasksFile, taskDesc)` -- помечает `- [x]` в sprint-tasks.md. Задача считается done. Orphaned changes на диске **НЕ** коммитятся. **План v2 не покрывает этот случай.**

**Если review exhausted (reviewExhausted=true):**
Строка 1741-1742: `reviewExhausted = true; break` -- не вызывает SkipTask. Задача остаётся `- [ ]`. Строка 1748-1750: `if reviewExhausted { continue }`. Outer loop продолжается, и на следующей итерации PreFlightCheck с DirtyFiles сработает. **Тут план v2 работает.**

### ВЕРДИКТ: РЕШЁН ЧАСТИЧНО

**Что покрыто:**
- Стандартный сценарий: runner перезапущен, PreFlightCheck на старте видит dirty + коммит -> skip=false -> задача получает ещё execute -> правки коммитятся
- ReviewExhausted без gates: задача остаётся `- [ ]`, следующая итерация подхватит dirty через PreFlightCheck
- ReconcileOnStartup вызывает PreFlightCheck для всех задач при старте

**Что НЕ покрыто:**
1. **skipTask path (emergency gate -> ActionSkip):** Если пользователь на emergency gate выбрал "skip", задача помечается `[x]`, orphaned changes на диске навсегда. PreFlightCheck для неё больше не вызовется (уже [x])
2. **DirtyFiles error -> skip=true (best-effort fallback):** При ошибке git status план возвращает skip=true, что равносильно текущему поведению (потеря правок). Лучше при ошибке возвращать skip=false (safer default)
3. **Внутри review cycle:** Между execute fix attempt и следующим review нет проверки dirty. Если execute не закоммитил но создал правки, следующий review всё равно будет проверять КОД (не файл findings). Review может обнаружить что правки на месте и вернуть clean=true. Но это поведение review, не runner -- не гарантировано

**Как доработать:**
1. В PreFlightCheck: при `dirtyErr != nil` возвращать `skip=false` (не skip=true). Философия: "лучше лишний раз запустить execute, чем потерять правки"
2. В skipTask path (строка 1382): перед SkipTask проверить DirtyFiles. Если dirty -> сначала попытаться `git add -A && git commit -m "[task:hash] orphaned fixes"`, потом SkipTask
3. Или проще: в runner, перед любым break/return из review cycle, вызвать helper `commitOrphanedFixes(ctx, taskHash)` если DirtyFiles непустой

---

## Баг 2: Слишком много замечаний за раз (findings chunking)

### Воспроизведение сценария

Review нашёл 5 findings, chunkSize=2.

**Текущий код (без v2):**
1. Review -> 5 findings
2. FilterBySeverity + TruncateFindings -> допустим все 5 остались
3. writeFilteredFindings записывает все 5 в review-findings.md
4. Review cycle -> execute видит 5 findings -> тратит 10 turns -> исправляет 1-2 -> не коммитит

**С планом v2:**
1. Review -> 5 findings
2. FilterBySeverity + TruncateFindings -> 5 findings (допустим все прошли фильтр)
3. `ChunkFindings(rr.Findings, 2)` -> `[[f1,f2],[f3,f4],[f5]]` -- 3 порции
4. `len(chunked) > 1` -> true
5. `rr.Findings = chunked[0]` -- только [f1, f2]
6. writeFilteredFindings записывает 2 findings в review-findings.md
7. Execute видит 2 findings -> исправляет -> коммитит
8. Review -> проверяет КОД -> видит что f1,f2 исправлены, но f3,f4,f5 не исправлены
9. Review возвращает f3,f4,f5 как новые findings
10. ChunkFindings -> [[f3,f4],[f5]] -> записывает [f3,f4]
11. Execute исправляет f3,f4 -> коммитит
12. Review -> f5 -> одна порция -> записывает [f5]
13. Execute исправляет f5 -> коммитит
14. Review -> clean

### Анализ вопросов

**Вопрос 1: Исправленные замечания не появятся снова?**

Review проверяет КОД, не файл findings. Если f1 был "добавить @unique к judge0Token" и executor добавил @unique, то review при следующем прогоне НЕ создаст finding для @unique (проблема уже исправлена в коде).

**Однако:** Review использует sub-agents с LLM (sonnet). LLM недетерминистичен. В теории review может:
- Сформулировать finding по-другому ("redundant unique constraint" вместо "missing unique constraint")
- Пропустить исправленную проблему (что нам и нужно)
- Найти НОВУЮ проблему, вызванную исправлением (побочный эффект)

**Вывод:** В подавляющем большинстве случаев исправленные findings не появятся повторно. Есть малая вероятность побочных findings (новые проблемы от исправлений), но это нормальный рабочий сценарий ревью.

**Вопрос 2: Неисправленные замечания будут найдены?**

Да, review проверяет код целиком. Если f3,f4,f5 не были исправлены, review найдёт те же проблемы в коде и вернёт их. Формулировка может слегка отличаться (LLM), но суть будет та же.

**Вопрос 3: Цикл конвергирует?**

Конвергенция обеспечивается тремя механизмами:
1. **Progressive severity filtering** (строки 1565-1617): с каждым reviewCycles минимальный severity повышается. К последним циклам принимаются только CRITICAL
2. **MaxReviewIterations** (строка 1685): жёсткий лимит на число review cycles
3. **Hydra detection** (строки 1649-1667): если findings не уменьшаются -> escalation

Chunking добавляет промежуточные review cycles. Рассмотрим worst case:
- 5 findings, chunkSize=2, MaxReviewIterations=5
- Cycle 1: review -> 5 findings -> chunk [f1,f2] -> execute (cycle 1 of 5)
- Cycle 2: review -> 3 findings (f3,f4,f5) -> chunk [f3,f4] -> execute (cycle 2 of 5)
- Cycle 3: review -> 1 finding (f5) -> no chunk -> execute (cycle 3 of 5)
- Cycle 4: review -> clean. Done.

4 review cycles вместо потенциально бесконечных. Это вписывается в MaxReviewIterations=5.

**Потенциальная проблема:** Если каждый chunk порождает НОВЫЕ findings (побочные эффекты):
- Cycle 1: 5 findings -> chunk [f1,f2] -> execute
- Cycle 2: review -> 4 findings (f3,f4,f5 + f6 new) -> chunk [f3,f4]
- Cycle 3: review -> 3 findings (f5, f6, f7 new) -> chunk [f5, f6]
- Cycle 4: review -> 2 findings -> chunk [f7, f8 new]
- Cycle 5: MaxReviewIterations exhausted

Hydra detection (строка 1652) отловит этот паттерн: findings не уменьшаются. Но RecordFindingsCycle получает ПОЛНОЕ число findings (до chunking, строка 1650: `findingsCount := len(rr.Findings)`, а rr.Findings на этом этапе уже = chunked[0]).

**СТОП. Критическая проблема с метриками.**

Посмотрим порядок операций в плане v2:
```
rr.Findings = truncated               // строка 1601
chunked := ChunkFindings(rr.Findings, chunkSize)
rr.Findings = chunked[0]              // ПЕРЕЗАПИСЫВАЕТСЯ!
writeFilteredFindings(rr.Findings)
// ... далее строка 1650:
findingsCount := len(rr.Findings)     // = len(chunked[0]) = chunkSize, НЕ полное число
r.Metrics.RecordFindingsCycle(findingsCount)  // hydra видит 2, а не 5
```

План v2 говорит (A2.7): "RecordFindingsCycle вызывается ОДИН раз за review (строка 1652), с полным числом findings (до chunking)." Но это **неверно**: к моменту строки 1650 `rr.Findings` уже заменён на `chunked[0]`. Метрики получат число findings в chunk, а не полное число. Hydra detection будет видеть стабильные 2 (chunkSize) вместо уменьшающегося числа -> ложное срабатывание hydra.

**Рекомендация:** Сохранить `totalFindingsCount := len(rr.Findings)` ДО chunking. Передать totalFindingsCount в RecordFindingsCycle.

### Другие проверки

**consecutiveNoCommit:** План v2 корректно говорит "НЕ сбрасывать". Поскольку chunking реализован без вложенного цикла (просто перезаписывает rr.Findings перед записью в файл), consecutiveNoCommit продолжает работать как раньше. **OK.**

**Budget check:** Работает между review cycles как раньше. Если бюджет исчерпан после chunk 1, задача skipped. Оставшиеся findings не обрабатываются. **Корректно.**

**writeFilteredFindings:** План v2 перемещает writeFilteredFindings за пределы `if len(truncated) < beforeCount` блока -- вызывается всегда. Это значит что даже когда chunking не нужен (findings <= chunkSize), файл перезаписывается. Это идемпотентно. **OK.**

### ВЕРДИКТ: РЕШЁН ЧАСТИЧНО

**Что покрыто:**
- Механика chunking корректна: ChunkFindings чистая функция, edge cases обработаны (nil, 0, disabled)
- Конвергенция обеспечена существующими механизмами (progressive severity, MaxReviewIterations, hydra)
- consecutiveNoCommit не сбрасывается -- stuck detection не сломан
- Budget check работает корректно между cycles
- Простой diff: 5-10 строк в review outcome area, без рефакторинга execute loop

**Что НЕ покрыто:**
1. **Метрики/Hydra detection получают chunked count вместо total:** `rr.Findings = chunked[0]` перезаписывает до вызова RecordFindingsCycle. Hydra будет видеть стабильный chunkSize вместо реального числа findings. Ложные hydra срабатывания. Нужно сохранить totalCount до chunking
2. **Логирование findings severity breakdown (строки 1619-1647):** Тоже получает chunked subset вместо полного списка. Логи будут показывать "total: 2" вместо "total: 5". Misleading для мониторинга
3. **prevFindingsText (строка 1676-1682):** Строится из rr.Findings = chunked[0]. Следующий review cycle получит контекст только о chunk findings, а не о всех. Не критично (review проверяет код), но может снизить качество incremental review

**Как доработать:**
1. Перед chunking: `totalFindings := len(rr.Findings)`, `allFindings := rr.Findings`
2. После chunking: `rr.Findings = chunked[0]` (для записи в файл)
3. Метрики: `RecordFindingsCycle(totalFindings)` вместо `RecordFindingsCycle(len(rr.Findings))`
4. Logging severity: использовать `allFindings` для breakdown
5. prevFindingsText: использовать `allFindings` для полного контекста

---

## Баг 3: Перегенерация задач при перезапуске

### Воспроизведение сценария

1. Wave 1 выполнен (epic-1-db-schema.md создан, задачи выполнены)
2. Wave 2 сгенерирован (epic-2-frontend.md создан)
3. Ralph остановлен (Ctrl+C или crash) посреди wave 2 execution
4. Ralph перезапущен с `--interleaved`

**Текущий код (без v2):**
1. `resumeWave = existingState.Wave` (из state file)
2. Outer loop: wave 1 -> `waveFullyDone` -> skip (OK)
3. Wave 2: `genWave()` вызывается -> Claude API -> перегенерация задач -> $5-10
4. Новые задачи = новые хеши -> ReconcileOnStartup не найдёт старые коммиты
5. Задачи заново

**С планом v2:**
1. `existingState` загружен, содержит `EpicPlanHash` и `CompletedHash`
2. Wave 1: skip (waveFullyDone)
3. Wave 2:
   - `currentPlanHash = epicPlanHash(epicPlanData)` -- хеш текущего epic-plan.md
   - `currentCompletedHash = completedEpicsHash(completedEpics)` -- хеш завершённых эпиков
   - `existingState.EpicPlanHash == currentPlanHash` && `existingState.CompletedHash == currentCompletedHash`
   - Если совпадают -> `loadCachedWaveTasks()` -> читает epic-2-frontend.md с диска
   - Если файл существует, непустой, содержит `- [ ]` -> cache hit -> genWave НЕ вызывается
4. sprint-tasks.md записывается с `SmartMergeStatus` -> [x] статусы сохранены

### Пошаговый trace SmartMergeStatus

**Формат задач из GenerateWave:**

GenerateWave (строка 1298) вызывает `runGenerate` -> получает raw output от Claude -> это markdown с `- [ ]` задачами.

Формат из epic-plan-prompts: Claude генерирует списки вида:
```
## Epic: db-schema
- [ ] Create Prisma schema with User model
- [ ] Add Topic and Task models with relations
```

SmartMergeStatus (preflight.go:156-183):
- Парсит oldContent: ищет строки начинающиеся с `config.TaskDone + " "` = `"- [x] "` -> извлекает TaskHash
- Парсит newContent: ищет строки начинающиеся с `config.TaskOpen + " "` = `"- [ ] "` -> если хеш совпадает с done -> заменяет `- [ ]` на `- [x]`

**Совместимость форматов:**

SmartMergeStatus проверяет `strings.HasPrefix(line, config.TaskDone+" ")` и `strings.HasPrefix(line, config.TaskOpen+" ")`.

`config.TaskDone = "- [x]"`, `config.TaskOpen = "- [ ]"`.

GenerateWave создаёт задачи с `- [ ]` prefix (через Claude LLM, формат задаётся промптом epic-tasks.md).

TaskHash (preflight.go:19-24) вычисляет hash:
```go
desc := strings.TrimPrefix(taskText, "- [ ] ")
desc = strings.TrimPrefix(desc, "- [x] ")
h := sha256.Sum256([]byte(desc))
return hex.EncodeToString(h[:])[:6]
```

**Критический момент: TaskHash работает с полным текстом строки задачи.** Если GenerateWave при перегенерации даёт ТОЧНО ТАКОЙ ЖЕ текст описания задачи -- хеш совпадёт. Но если текст отличается хоть на символ (пробел, пунктуация, слово) -- хеш другой -> SmartMergeStatus не перенесёт [x].

**НО**: с планом v2 при cache hit перегенерация НЕ происходит (genWave не вызывается). Файлы читаются с диска. Текст тот же -> хеш тот же -> SmartMergeStatus работает корректно.

**Проблема возникает только при cache miss** (epic-plan.md изменён). Тогда genWave вызывается, Claude генерирует новый текст, хеши не совпадают. Но это ожидаемое поведение: если план изменился, задачи должны быть другими.

### Проверка makeRunnerFunc + SmartMergeStatus

Текущий makeRunnerFunc (строки 412-421):
```go
return func(ctx context.Context, cfg *config.Config, tasksContent string) error {
    tasksPath := filepath.Join(cfg.ProjectRoot, "sprint-tasks.md")
    if err := os.WriteFile(tasksPath, []byte(tasksContent), 0644); err != nil {
        return fmt.Errorf("ralph: interleaved: write tasks: %w", err)
    }
    _, err := runner.Run(ctx, cfg)
    return err
}
```

План v2 добавляет SmartMergeStatus:
```go
existing, readErr := os.ReadFile(tasksPath)
if readErr == nil && len(existing) > 0 {
    tasksContent = runner.SmartMergeStatus(string(existing), tasksContent)
}
```

Это сохранит [x] из предыдущего sprint-tasks.md. **При условии** что sprint-tasks.md не был удалён между запусками.

**Дополнительно:** `ReconcileOnStartup` (строка 960 runner.go) вызывается внутри `runner.Run`. Он сканирует open задачи и помечает [x] те, для которых есть коммит с `[task:hash]`. Это **второй уровень защиты**: даже если SmartMergeStatus не перенёс [x] (например, sprint-tasks.md был удалён), ReconcileOnStartup найдёт коммиты по git log.

**НО:** ReconcileOnStartup работает только если хеши совпадают (тот же текст задачи -> тот же `[task:hash]`). При cache hit из плана v2 текст тот же -> хеши совпадают -> ReconcileOnStartup тоже сработает. **OK.**

### Проверка EpicState backward compatibility

Текущий EpicState (plan/state.go:16-24) НЕ содержит полей EpicPlanHash и CompletedHash. План v2 добавляет их с `omitempty`.

При загрузке старого state file:
- `existingState.EpicPlanHash = ""` (zero value)
- `existingState.CompletedHash = ""`
- `currentPlanHash = epicPlanHash(epicPlanData)` = "abc123def456" (непустой)
- `"" != "abc123def456"` -> cache miss -> genWave вызывается

**Backward compatible: старый state -> перегенерация. Корректно.**

### Проверка первого запуска

`existingState == nil` (os.ErrNotExist при LoadState).

В плане v2:
```go
if existingState != nil &&
    existingState.EpicPlanHash == currentPlanHash &&
    existingState.CompletedHash == currentCompletedHash {
    ...
}
```

`existingState == nil` -> условие false -> cacheHit=false -> genWave вызывается. **Корректно, nil dereference защищён.**

### Проверка loadCachedWaveTasks

План v2 проверяет:
1. Файл существует (`os.ReadFile` без ошибки)
2. Файл непустой (`len(strings.TrimSpace(content)) == 0` -> cache miss)
3. Файл содержит task markers (`"- [ ]"` или `"- [x]"`)

**Совместимость с GenerateWave:**
- GenerateWave записывает файлы на строках 654-666 (plan.go): `os.WriteFile(absPath, []byte(content), 0644)`
- Формат: raw output от Claude, содержит `- [ ]` задачи
- loadCachedWaveTasks ищет `strings.Contains(content, "- [ ]")` -- совпадает

**Потенциальная проблема:** Если ВСЕ задачи в файле уже помечены `- [x]` (через SmartMergeStatus при предыдущем запуске), loadCachedWaveTasks проверяет `!strings.Contains(content, "- [ ]") && !strings.Contains(content, "- [x]")`. Если содержит `- [x]` -> `strings.Contains(content, "- [x]") = true` -> условие false -> cache HIT. **Корректно: файл с выполненными задачами = валидный кеш.**

**НО:** epic-*.md файлы записываются из GenerateWave output, который всегда содержит `- [ ]`. SmartMergeStatus применяется ПОСЛЕ loadCachedWaveTasks, в makeRunnerFunc, к sprint-tasks.md (не к epic-*.md файлам). Поэтому epic-*.md файлы всегда содержат `- [ ]` (original generation output). **Нет риска "все [x]" в epic файлах.**

### Проверка stale epic files (A3.7)

План v2 предлагает cleanup при cache miss:
```go
if !cacheHit {
    pattern := filepath.Join(cfg.ProjectRoot, opts.OutputDir, "epic-*-*.md")
    stale, _ := filepath.Glob(pattern)
    for _, f := range stale { os.Remove(f) }
}
```

Это удалит ВСЕ epic файлы, включая файлы от других волн. Если wave 1 создала epic-1-auth.md и wave 2 cache miss -> epic-1-auth.md тоже удалён. **Проблема?**

Нет: файлы волны 1 будут пересозданы при обработке волны 1 (если waveFullyDone -> skip, файлы не нужны). А если wave 1 не fully done, она будет перевыполнена -> файлы пересозданы через genWave.

**Но:** cleanup привязан к wave loop. Каждая волна с cache miss удалит файлы ВСЕХ волн. Если wave 2 = cache miss, а wave 3 = cache hit, файлы wave 3 будут удалены при обработке wave 2 -> wave 3 тоже cache miss. Это "каскадная инвалидация". Технически корректно (перегенерация), но дорого.

**Рекомендация:** Удалять только файлы текущей волны, не все epic-*.md. Фильтровать по epicNumber[epicID] для текущих waveEpics.

### ВЕРДИКТ: РЕШЁН В ОСНОВНОМ (с оговорками)

**Что покрыто:**
- Cache hit при неизменённом epic-plan.md и тех же completedEpics: genWave не вызывается -> экономия $5-10
- Валидация кеша: пустые файлы, файлы без task markers -> cache miss -> безопасная перегенерация
- SmartMergeStatus в makeRunnerFunc: [x] статусы сохраняются при перезапуске
- ReconcileOnStartup: второй уровень защиты через git log
- EpicPlanHash + CompletedHash: двухфакторная инвалидация (plan + dependencies)
- Backward compatibility: старый state -> cache miss -> перегенерация
- Первый запуск: nil state -> genWave вызывается

**Что НЕ покрыто / замечания:**
1. **Каскадная инвалидация при cleanup:** `filepath.Glob("epic-*-*.md")` удаляет файлы ВСЕХ волн, а не только текущей. Рекомендация: фильтровать по epicIDs текущей волны
2. **Per-epic invalidation отсутствует (A3.1):** Изменение одной строки в epic-plan.md инвалидирует ВСЕ волны. Документировано как known limitation. Приемлемо для v1 ($5-10 не критично)
3. **completedEpicsHash не учитывает СОДЕРЖАНИЕ completed эпиков:** Хешируется список ID, но не content. Если волна 1 при перезапуске дала другой код (Claude недетерминистичен), задачи волны 2 основаны на старом контексте. **Однако:** при нормальном flow (crash recovery) волна 1 полностью завершена -> waveFullyDone -> skip -> content не меняется. Проблема только при _retry_ волны 1
4. **Формат совместимости подтверждён:** SmartMergeStatus, TaskHash, GenerateWave, loadCachedWaveTasks все работают с `- [ ]` / `- [x]` форматом из config.TaskOpen/TaskDone

---

## Сводная таблица

| Баг | Вердикт | Критические пробелы |
|-----|---------|-------------------|
| 1: Orphaned fixes | РЕШЁН ЧАСТИЧНО | skipTask path теряет правки; DirtyFiles error fallback = skip=true (потеря правок); нет проверки dirty внутри review cycle |
| 2: Findings chunking | РЕШЁН ЧАСТИЧНО | Метрики/Hydra получают chunked count вместо total; logging severity показывает chunk, а не полный набор |
| 3: Перегенерация задач | РЕШЁН В ОСНОВНОМ | Каскадный cleanup epic файлов; per-epic invalidation отсутствует (документировано) |

## Рекомендации к доработке плана v2

### Баг 1 (высокий приоритет)

1. **DirtyFiles error -> skip=false (не skip=true).** Строка 151 плана: заменить `return true` на `return false`. Безопаснее запустить лишний execute, чем потерять правки
2. **Перед SkipTask (строка 1382 runner.go): проверить и закоммитить orphaned fixes.** Добавить helper:
   ```
   if dirty, _ := r.Git.DirtyFiles(ctx); len(dirty) > 0 {
       // git add -A && git commit -m "[task:<hash>] orphaned review fixes"
   }
   ```
   Это защитит skipTask path

### Баг 2 (средний приоритет)

3. **Сохранить totalFindings перед chunking.** Одна строка: `totalFindings := len(rr.Findings)` до `rr.Findings = chunked[0]`. Использовать totalFindings в RecordFindingsCycle, severity logging, prevFindingsText

### Баг 3 (низкий приоритет)

4. **Cleanup при cache miss: фильтровать по epicIDs текущей волны.** Вместо `filepath.Glob("epic-*-*.md")` удалять только файлы с номерами текущих epicNumber[epicID]
