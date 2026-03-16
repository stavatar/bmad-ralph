# Adversarial Review: Финальный план реализации

**Дата:** 2026-03-15
**Ревьюер:** Claude Opus 4.6 (adversarial mode)
**Входные данные:** 13 пунктов плана, 4 исследования, 5 файлов текущего кода, wave-2 баги

---

## Пункт 1.1 — Каскадный skip зависимых эпиков

### A. Корректность

**Проблема:** План предлагает добавить `skipSet map[string]bool` в `cmd/ralph/plan.go` и фильтровать эпики перед генерацией волны. Однако план НЕ указывает конкретную точку вставки в `runInterleaved`. Сейчас волна обрабатывается на строках 612-785 (`for waveIdx, waveEpics := range waves`). Фильтрация должна быть ПЕРЕД `genWave` (строка 673) и ПЕРЕД `WriteFile` (строка 694).

**Пропущенный path:** Если эпик пропущен через cascade skip, он попадает в `waveResults[epicID] = "skipped-cascade"`. Но `waveFullyDone` (строка 809) проверяет `results[id] != "done"` — значит wave с cascade-skipped эпиками НИКОГДА не будет "fully done". При resume этой волны после crash recovery все эпики волны будут переисполнены, включая те, которые не зависят от заблокированного.

### B. Новые баги

- **Пункт 1.1:** F1.1-BUG-1. MEDIUM. `waveFullyDone` не понимает статус `"skipped-cascade"`. При resume волна переисполняется целиком, cascade skip теряется.
  - **Сценарий:** Wave 3 содержит 4 эпика. Эпик A cascade-skipped, B/C/D выполнены. Crash. Resume: `waveFullyDone` возвращает false (A != "done"). Вся волна повторяется. B/C/D перевыполняются ($1.50 waste).
  - **Как исправить:** `waveFullyDone` должен принимать как "done", так и "skipped"/"skipped-cascade" — все resolved-статусы.

- **Пункт 1.1:** F1.1-BUG-2. LOW. `skipSet` строится из DAG, но DAG может НЕ содержать транзитивных зависимостей (только прямые). TopoSort (dag.go строка 24) работает с `DependsOn` — прямыми зависимостями. Если A→B→C, и A пропущен, skipSet получит B, но НЕ получит C, если не пройдётся транзитивно.
  - **Как исправить:** Строить skipSet итеративно: после добавления B, пересканировать DAG на зависимых от B.

### C. Edge cases

1. **Все эпики волны cascade-skipped:** Волна пустая. `genWave` не вызывается, `results` = пустая map. `mergeWaveContent({})` = пустая строка. Если `RunnerFn` вызывается с пустым содержимым — `runner.Run` получает пустой sprint-tasks.md. `ScanTasks` вернёт пустой результат, Execute завершится с `return nil`. Но wave tag будет создан для пустой волны. Нужен guard: если все эпики skipped, пропустить `RunnerFn`.

2. **Эпик одновременно в `completedEpics` и `skipSet`:** При resume, если A выполнен в wave 1, B зависит от A, но B тоже помечен skipped. `completedEpics` и `skipSet` могут конфликтовать.

3. **Partial wave skip:** Wave имеет 3 эпика: A (cascade-skip), B (независим), C (зависит от A). Нужно запустить только B, пропустить A и C. Это требует генерации только для B, не для всей волны. Текущий `genWave` принимает `WaveEpics` — нужно передать отфильтрованный список.

### D. Взаимодействие

- **commitOrphanedFixes + cascade skip:** Нет конфликта. `commitOrphanedFixes` работает на уровне runner.Run, cascade skip — на уровне plan.go. Разные scope.
- **Epic file caching + cascade skip:** Если wave повторно запускается, cached файлы для skipped эпиков загрузятся, но RunnerFn не должен их использовать. Нужен guard в `loadCachedWaveTasks`: если эпик в skipSet, не загружать его.

---

**Пункт 1.1 — Дефекты:**

| # | Серьёзность | Что не так | Как исправить |
|---|---|---|---|
| F1.1-D1 | HIGH | `waveFullyDone` не обрабатывает "skipped-cascade" — resume переисполняет resolved волны | Считать "done", "skipped", "skipped-cascade" как resolved в `waveFullyDone` |
| F1.1-D2 | MEDIUM | Транзитивные зависимости не собираются автоматически — C (зависит от B, B зависит от A) не попадёт в skipSet при пропуске A | Итеративный BFS/DFS по DAG.DependsOn при построении skipSet |
| F1.1-D3 | MEDIUM | Все эпики волны skipped → пустой `RunnerFn` call → побочные эффекты (пустой sprint-tasks.md) | Guard: if len(filteredEpics)==0 → skip RunnerFn, записать wave results, continue |
| F1.1-D4 | LOW | loadCachedWaveTasks не учитывает skipSet — загрузит файлы для skipped эпиков | Фильтровать waveEpics перед вызовом loadCachedWaveTasks |

---

## Пункт 1.2 — GenWave retry с exponential backoff

### A. Корректность

**Проблема:** План предлагает обернуть `genWave()` в retry loop. Текущий код (строка 673):
```go
results, _, genErr = genWave(ctx, cfg, plan.WaveOpts{...})
if genErr != nil {
    return fmt.Errorf("ralph: interleaved: wave %d: %w", waveNum, genErr)
}
```
Ошибка genWave сейчас немедленно прерывает весь run. Retry логичен.

**Пропущенный аспект:** План указывает "dispatch в R/S/A menu (interactive) или auto-skip (non-interactive)". Но genWave failure — это ошибка ГЕНЕРАЦИИ ЗАДАЧ, а не выполнения. Skip волны после ошибки генерации означает пропуск всех задач волны без попытки выполнения. Это нормально для API timeout, но опасно для ошибок валидации (validate returns errors → retry бесполезен).

### B. Новые баги

- **F1.2-BUG-1.** MEDIUM. Нет различения между retryable (API timeout, rate limit) и non-retryable (validation error, parse error) ошибками genWave. Retry на validation error = waste.
  - **Как исправить:** Ввести sentinel error (ErrGenWaveValidation) для ошибок валидации, не retry'ить их.

### C. Edge cases

1. **genWave timeout при retry:** Если `context.Context` имеет deadline, повторные попытки с backoff могут не уложиться. Plan не упоминает context-awareness.

2. **Partial wave generation:** genWave может сгенерировать задачи для 2 из 3 эпиков и упасть. При retry — перегенерация всех 3. Нет partial recovery.

3. **Exponential backoff overflow:** При PlanMaxGenRetries=5 и base=2s, backoff = 2,4,8,16,32s. Итого 62s ожидания. Не упомянут cap на backoff.

### D. Взаимодействие

- **GenWave retry + cascade skip (1.1):** Если genWave fail → auto-skip волны → эпики помечаются "skipped". Cascade skip (1.1) подберёт зависимые. Конфликтов нет, но семантика "skipped из-за ошибки генерации" отличается от "skipped из-за dependency". Стоит иметь разные статусы.

---

**Пункт 1.2 — Дефекты:**

| # | Серьёзность | Что не так | Как исправить |
|---|---|---|---|
| F1.2-D1 | MEDIUM | Нет различения retryable/non-retryable ошибок — retry на validation error = бесполезен | Sentinel error ErrGenWaveValidation, не retry'ить |
| F1.2-D2 | LOW | Нет cap на exponential backoff — при большом PlanMaxGenRetries ожидание неконтролируемо | maxBackoff constant (e.g., 30s) |

---

## Пункт 1.3 — BLOCKER marker в execute prompt

### A. Корректность

**Проблема:** План предлагает парсить `[BLOCKER: <причина>]` в output. Но output Claude Code — это JSON (OutputJSON=true в session.Options). `session.ParseResult` парсит JSON и возвращает `SessionResult` с полем `ResultText`. Нужно парсить `ResultText`, не raw output.

**Конкретная точка вставки:** После `session.ParseResult` (строка 1207) и перед HEAD check (строка 1249). Если BLOCKER обнаружен, skip задачу без проверки коммита.

**Но:** При ExitError (строка 1163), ParseResult может быть частичным — `sr.ResultText` может быть пустым. BLOCKER marker при crash-е потеряется. Это нормально — план говорит "Fallback: если LLM не следует инструкции, поведенческий детектор подстрахует."

### B. Новые баги

- **F1.3-BUG-1.** MEDIUM. Парсинг `[BLOCKER: ...]` в последней строке output. Но Claude может добавить trailing whitespace, markdown formatting, или поместить маркер не в последнюю строку. Regex должен быть tolerant.
  - **Сценарий:** Claude выводит: "I've identified the issue.\n\n[BLOCKER: API incompatible]\n\nLet me know if you need more details." — маркер не в последней строке.
  - **Как исправить:** Искать паттерн `\[BLOCKER:\s*(.+?)\]` в ЛЮБОМ месте output, не только в последней строке.

- **F1.3-BUG-2.** LOW. `clean=false findings=false` fix (уже реализован, строка ~1605) и BLOCKER marker — могут конфликтовать. Если Claude пишет BLOCKER и одновременно review-findings.md пуст, текущий код treat-as-clean. BLOCKER будет проигнорирован.
  - **Как исправить:** Проверять BLOCKER marker ПЕРЕД clean=false/findings=false logic.

### C. Edge cases

1. **Malformed marker:** `[BLOCKER]` без причины, `[BLOCKER: ]` (пустая причина), `[blocker: причина]` (lowercase). Regex должен покрывать.

2. **Множественные BLOCKER маркеры:** Claude может написать несколько. Использовать первый найденный.

3. **BLOCKER в findings:** Claude может написать `[BLOCKER: ...]` в review-findings.md, а не в output. Парсить нужно оба места или только output.

### D. Взаимодействие

- **BLOCKER marker + clean=false findings=false fix:** Уже описано выше — потенциальный конфликт. Порядок проверок важен.
- **BLOCKER marker + commitOrphanedFixes:** Если BLOCKER обнаружен, нужно вызвать commitOrphanedFixes перед skip. План это НЕ упоминает.

---

**Пункт 1.3 — Дефекты:**

| # | Серьёзность | Что не так | Как исправить |
|---|---|---|---|
| F1.3-D1 | HIGH | Маркер парсится только в последней строке — Claude может поставить его не в конце | Regex `\[BLOCKER:\s*(.+?)\]` по всему output |
| F1.3-D2 | MEDIUM | Нет вызова commitOrphanedFixes перед skip при BLOCKER | Добавить commitOrphanedFixes как в остальных skip paths |
| F1.3-D3 | LOW | Конфликт приоритетов с clean=false/findings=false fix | Проверять BLOCKER до проверки findings |

---

## Пункт 2.1 — Трёхслойная blocker detection

### A. Корректность

**Слой 1 (Behavioral):** `DiffStats.Added == 0 && Deleted == 0` за 2+ итерации. Проблема: DiffStats вычисляется только при HEAD changed (строка 1305). Если нет коммита — DiffStats == nil, а не zero. Plan должен отслеживать nil как "no progress", не только zero.

**Слой 3 (Regex ClassifyFailure):** Анализирует diff LEARNINGS.md между snapshot и текущей версией. Snapshot берётся один раз при старте execute (строка 941-944). Но LEARNINGS обновляется ResumeExtraction ПОСЛЕ каждого execute attempt. Т.е. ClassifyFailure видит НОВЫЕ записи. Корректно.

**Точка интеграции:** После stuck detection (строка 1284), перед retry. План указывает "перед retry", но в текущем коде после stuck detection нет явной точки "перед retry" — код просто продолжает `needsRetry = true` → `executeAttempts++`. Нужно вставить между строками 1296 (`needsRetry = true`) и 1354 (`if needsRetry`).

### B. Новые баги

- **F2.1-BUG-1.** HIGH. ClassifyFailure вызывается при `consecutiveNoCommit >= StuckThreshold`, но stuck threshold по дефолту = 3. `BlockerMinRetries` по дефолту = 2. Если stuck_threshold=3, а blocker_min_retries=2, ClassifyFailure срабатывает при 3 no-commit. Но если stuck_threshold=0 (disabled), ClassifyFailure НИКОГДА не вызовется — она привязана к stuck detection block. Plan не описывает альтернативный trigger path при disabled stuck threshold.
  - **Сценарий:** User config: `stuck_threshold: 0, blocker_detection: true`. Ожидание: blocker detection работает. Реальность: ClassifyFailure никогда не вызывается.
  - **Как исправить:** Отвязать ClassifyFailure от stuck threshold. Вызывать при `consecutiveNoCommit >= BlockerMinRetries` независимо от StuckThreshold.

- **F2.1-BUG-2.** MEDIUM. Regex-based classification — false positives на общих фразах. "module not found" срабатывает на `go: module not found in download mirror` (transient network error). "API changed" срабатывает на `// API changed in v2 (backward compatible)` — комментарий в LEARNINGS.
  - **Как исправить:** Entity correlation обязательна (уже в плане), плюс добавить негативные паттерны.

### C. Edge cases

1. **LEARNINGS.md не существует:** `learningsSnapshot` = пустая строка. Новых записей нет → ClassifyFailure возвращает "transient". Корректно по design.

2. **ResumeExtraction отключён:** Если ResumeExtractFn = nil, LEARNINGS не обновляется. ClassifyFailure видит пустой diff → "transient". Нет данных для классификации. Упомянуто в reactive-replanning-design.md (Open Question 4), но план НЕ указывает fallback.

3. **Concurrent modify LEARNINGS.md:** Если auto-distill запускается между snapshot и ClassifyFailure — LEARNINGS может быть полностью переписан. Diff покажет "всё изменилось".

### D. Взаимодействие

- **DynamicChunkSize + blocker detection:** Не конфликтуют. DynamicChunkSize работает на этапе review, blocker detection — на этапе execute no-commit. Разные фазы.
- **commitOrphanedFixes + blocker detection:** При обнаружении blocker, нужно сначала commitOrphanedFixes (dirty files), потом SkipTask. План это описывает.

---

**Пункт 2.1 — Дефекты:**

| # | Серьёзность | Что не так | Как исправить |
|---|---|---|---|
| F2.1-D1 | CRITICAL | ClassifyFailure привязан к stuck threshold — при stuck_threshold=0 blocker detection мертва | Отдельный trigger: `consecutiveNoCommit >= BlockerMinRetries`, независимый от StuckThreshold |
| F2.1-D2 | MEDIUM | DiffStats при no-commit = nil, а не zero — Слой 1 behavioral не может проверить Added/Deleted | Трекать nil DiffStats как "no progress" |
| F2.1-D3 | MEDIUM | False positive regex на общих фразах в LEARNINGS | Добавить негативные паттерны (whitelist исключений) |

---

## Пункт 2.2 — Per-epic state persistence

### A. Корректность

**Проблема:** Рефакторинг execute блока "per-epic цикл, state save после каждого эпика". Текущий `RunnerFn` принимает `tasksContent string` — merged content всех эпиков волны. Per-epic execution требует вызова `RunnerFn` для КАЖДОГО эпика отдельно, а не один раз для merged.

**Это означает:** `makeRunnerFunc` (строка 414) вызывает `runner.Run(ctx, cfg)`, который обрабатывает sprint-tasks.md целиком — ВСЕ open задачи. Per-epic = runner.Run должен обработать только задачи ОДНОГО эпика. Текущий runner.Run не фильтрует задачи по эпикам.

**Масштаб рефакторинга:** Это НЕ "~80 строк рефакторинг". Нужно либо:
1. Писать per-epic sprint-tasks.md и вызывать runner.Run для каждого файла
2. Добавить фильтр в runner.Execute по эпик-ID
3. Менять RunnerFunc API

### B. Новые баги

- **F2.2-BUG-1.** CRITICAL. Runner.Run обрабатывает ВСЕ open задачи в sprint-tasks.md. Если в файле задачи из эпиков A, B, C (одна волна), runner обработает A→B→C последовательно. При per-epic state, state сохраняется после A, но runner уже начал B. При crash посреди B — state говорит "A done", но sprint-tasks.md может содержать partial changes для B. Recovery: per-epic state загружается, A пропускается, B перезапускается. Но sprint-tasks.md может быть corrupted.
  - **Как исправить:** Либо вызывать `runner.Run` per-epic с отдельным файлом задач, либо добавить в runner механизм "обработай N задач и остановись".

- **F2.2-BUG-2.** HIGH. `CurrentEpic` поле в `EpicState` (state.go строка 17) уже существует, но НЕ используется в `runInterleaved` — не устанавливается при SaveState (строки 627-636). Нужно устанавливать при per-epic обработке.

### C. Edge cases

1. **Один эпик в волне:** Per-epic = текущее поведение. Нет проблем.

2. **Crash между SaveState и RunnerFn:** State сохранён с CurrentEpic=B, но B ещё не запускался. Recovery: B запускается заново. Корректно.

3. **RunnerFn error на промежуточном эпике:** State сохранён для A (done), B (error). При retry — нужно пропустить A. Но `SmartMergeStatus` сохранит [x] для задач A. Recovery работает.

### D. Взаимодействие

- **Per-epic state + cascade skip (1.1):** Cascade skip помечает эпик в skipSet. Per-epic loop проверяет skipSet перед вызовом RunnerFn. Совместимы, если фильтрация skipSet происходит ВНУТРИ per-epic loop.

---

**Пункт 2.2 — Дефекты:**

| # | Серьёзность | Что не так | Как исправить |
|---|---|---|---|
| F2.2-D1 | CRITICAL | runner.Run обрабатывает ВСЕ open задачи — per-epic execution требует per-epic файлы или фильтрацию | Вызывать makeRunnerFunc с per-epic sprint-tasks файлом, или добавить scope фильтр в runner |
| F2.2-D2 | HIGH | CurrentEpic не устанавливается в SaveState | Добавить CurrentEpic в state при per-epic обработке |
| F2.2-D3 | MEDIUM | Оценка "~80 строк рефакторинг" занижена — реально 150-200+ из-за изменения RunnerFn контракта | Пересчитать scope |

---

## Пункт 2.3 — Tail replan

### A. Корректность

**Проблема:** "Автоматический replan оставшихся эпиков по метрикам волны" через Claude session с промптом `replan.md`. Новый план заменяет оставшуюся часть, DAG и waves пересчитываются.

**Пропущенное:** После replan, `epicPlanData` (строка 549) устарела — содержит старый план. Хеши невалидны, cached файлы бесполезны. Нужно:
1. Перечитать epic-plan.md после replan
2. Пересчитать DAG, waves
3. Пересчитать epicNumber map
4. Инвалидировать кеш (epicPlanHash изменился → cache miss автоматически)

**Точка вставки:** После проверки `shouldReplan()` и перед следующей волной. Т.е. в конце `waveEnd:` блока (строка 754), перед `wavesExecuted++`.

### B. Новые баги

- **F2.3-BUG-1.** HIGH. Replan генерирует НОВЫЙ epic-plan. Но `epicNumber` map (строка 577) привязывает epicID → номер. После replan, новые эпики не имеют номеров. `epicNumber[newEpicID]` = 0, файл будет `epic-0-newid.md`.
  - **Как исправить:** Пересчитать epicNumber после replan.

- **F2.3-BUG-2.** HIGH. `waves` (строка 559) — массив массивов, итерируется через `for waveIdx, waveEpics := range waves`. После replan, waves пересчитаны, но `waveIdx` в цикле for уже прошёл. Нужно перезапустить цикл или использовать goto/restructure.
  - **Сценарий:** Wave 1 done, Wave 2 → shouldReplan. Replan генерирует 3 новые волны. Но цикл `for waveIdx` продолжает с waveIdx=2, который может не существовать в новом waves.
  - **Как исправить:** При replan → break из текущего for → перезапустить runInterleaved с обновлённым state (recursive call или outer retry loop).

- **F2.3-BUG-3.** MEDIUM. `PlanMaxReplans=2` хранится в config, а `ReplanCount` — в EpicState. Но EpicState не содержит `ReplanCount` сейчас (state.go). Нужно добавить поле и инкрементировать при каждом replan.

### C. Edge cases

1. **Replan генерирует те же эпики:** Хеш epic-plan не изменился → cache hit → старые файлы → бесконечный loop replan.

2. **Replan fail:** "replan failure не фатальна (продолжаем по старому плану)" — OK, но нужно инкрементировать ReplanCount при failure тоже, иначе retry replan до бесконечности.

3. **Replan удаляет зависимости уже выполненных эпиков:** Новый план может ссылаться на выполненные эпики, которых нет в новом DAG. ValidateEpicPlan.dep_ref сломается.

### D. Взаимодействие

- **Epic file caching + tail replan:** После replan, epicPlanHash изменился → cache miss автоматически. Но старые cached файлы (из предыдущих волн) остаются на диске. Если новый план использует те же epicID, файлы могут быть переиспользованы некорректно.

---

**Пункт 2.3 — Дефекты:**

| # | Серьёзность | Что не так | Как исправить |
|---|---|---|---|
| F2.3-D1 | CRITICAL | `for waveIdx` цикл не может продолжить итерацию после replan с новыми waves | Restructure: break + outer loop, или restart runInterleaved |
| F2.3-D2 | HIGH | epicNumber не пересчитывается после replan | Пересчитать epicNumber после ParseEpicPlan |
| F2.3-D3 | HIGH | ReplanCount отсутствует в EpicState struct | Добавить поле ReplanCount int в EpicState |
| F2.3-D4 | MEDIUM | Старые cached epic-файлы с совпадающими ID могут быть переиспользованы после replan | Инвалидировать ВСЕ cached файлы при replan |

---

## Пункт 2.4 — InjectSharedFileDeps

### A. Корректность

**Проблема:** Добавление implicit зависимостей в DAG между эпиками с пересекающимися `shared_files`. Порядок из epic-plan (A перед B). Но epic-plan содержит `EpicMeta` с полем `SharedFiles []string`. `InjectSharedFileDeps` должен добавить edge A→B в DAG.DependsOn.

**Пропущенное:** Текущий ValidateEpicPlan (validate.go строка 154-177) уже проверяет shared_files_overlap с `Fatal: false` (warning). План предлагает повысить до `Fatal: true`. Но если InjectSharedFileDeps УЖЕ решает overlap через DAG injection, то overlap внутри одной волны невозможен (они разведены по зависимостям). Повышение до Fatal бессмысленно если injection уже работает.

### B. Новые баги

- **F2.4-BUG-1.** MEDIUM. `isReachable(dag, start, target)` — DFS проверка на циклы. Но DAG.DependsOn — это `map[string][]string`. Injection добавляет новый edge. Если A→B уже есть через транзитивный путь, добавление прямого A→B — дубликат. Не баг, но лишний edge.

- **F2.4-BUG-2.** MEDIUM. SharedFiles comparison: `e.SharedFiles` содержит строки вида `"config/config.go"`. Два эпика пишут: `"config/config.go"` и `"config\\config.go"`. На Windows/WSL path separators могут различаться. Нужна нормализация через `filepath.ToSlash`.
  - **Как исправить:** Нормализовать shared_files через `filepath.ToSlash` перед сравнением.

### C. Edge cases

1. **Циклическая shared_file:** Три эпика A, B, C все трогают `schema.prisma`. Injection: A→B, B→C. Это OK — линейная цепочка. Но если C→A уже есть в DAG → цикл. Нужна проверка.

2. **Пустой shared_files:** Большинство эпиков не заполняют shared_files (optional). Injection ничего не делает. Это значит protection работает только если Claude корректно заполнит shared_files в epic-plan.

3. **shared_files = ["*"] или glob:** Если Claude написал wildcard, injection создаст зависимости между ВСЕМИ эпиками.

---

**Пункт 2.4 — Дефекты:**

| # | Серьёзность | Что не так | Как исправить |
|---|---|---|---|
| F2.4-D1 | MEDIUM | Path separator mismatch на Windows/WSL | filepath.ToSlash нормализация перед сравнением |
| F2.4-D2 | LOW | shared_files — опциональное поле, часто пустое → protection не работает без заполнения | Документировать требование к Claude заполнять shared_files в epic-plan prompt |

---

## Пункт 3.1 — verify_command

### A. Корректность

**Проблема:** `VerifyCommand` запускается "после обнаружения коммита, перед review". Точка вставки: между строками 1298 (`consecutiveNoCommit = 0`) и 1305 (DiffStats). Если verify fail → feedback injection + retry execute. Корректно.

**Но:** "При failure — feedback injection с output команды, retry execute." Output `go test ./...` может быть ОГРОМНЫМ (тысячи строк). InjectFeedback записывает строку в sprint-tasks.md. Если output 5000 строк — sprint-tasks.md раздуется, и Claude получит гигантский prompt.

### B. Новые баги

- **F3.1-BUG-1.** HIGH. Verify command output truncation не описан. `go test ./...` для большого проекта = мегабайты output.
  - **Сценарий:** verify_command = "go test ./..." на проекте с 500 тестами. 200 fail. Output = 10KB. InjectFeedback записывает 10KB в sprint-tasks.md. Claude получает prompt в 15KB задач, из которых 10KB — test output.
  - **Как исправить:** Truncate output (e.g., last 500 chars или first 2000 chars), упомянуто в плане тестов "truncation", но не в описании поведения.

- **F3.1-BUG-2.** MEDIUM. `context.WithTimeout` для verify. Но verify запускается ВНУТРИ execute retry loop. Если verify timeout = 300s, и max_iterations = 5, worst case: 5 * 300s = 25 минут только на verify. Плюс execute sessions.

### C. Edge cases

1. **verify_command = "":** "Пустая строка (default) = текущее поведение." Корректно — skip verify.

2. **verify_command not found:** `exec.Command("nonexistent")` → error. Нужно отличать от test failure. Path resolution на Windows/WSL тоже проблема.

3. **verify_command модифицирует файлы:** Некоторые test frameworks пишут coverage files. Если verify запускается перед review, эти файлы попадут в dirty state для review.

### D. Взаимодействие

- **verify_command + commitOrphanedFixes:** Verify запускается ПОСЛЕ commit. commitOrphanedFixes запускается ПЕРЕД skip. Нет конфликта.
- **verify_command + BLOCKER marker (1.3):** BLOCKER обнаруживается в execute output. Verify запускается после commit. Если BLOCKER + commit → verify всё равно запустится. Нужен guard: skip verify при BLOCKER.

---

**Пункт 3.1 — Дефекты:**

| # | Серьёзность | Что не так | Как исправить |
|---|---|---|---|
| F3.1-D1 | HIGH | Verify output не truncated — sprint-tasks.md может раздуться | Truncate output до configurable limit (e.g., 2000 chars) |
| F3.1-D2 | MEDIUM | Verify timeout * max_iterations = excessive wall time | Уменьшить default timeout или count verify timeouts toward skip threshold |
| F3.1-D3 | LOW | Verify может создать dirty files (coverage, artifacts) | Документировать: verify_command должен быть read-only |

---

## Пункт 3.2 — Четырёхуровневая классификация сессий

### A. Корректность

**Проблема:** `ClassifySession(exitErr, output, diffStats, retryCount) SessionClass`. Но exitErr и output — это данные из РАЗНЫХ путей кода. При ExitError (строка 1163), output может быть partial. При success (строка 1201), exitErr = nil. Классификация работает, но API не интуитивен.

**"partial" class:** "exit но с findings." Findings определяются ПОСЛЕ review, не после execute. Классификация на уровне execute не может знать о findings. Нужно уточнить: classify execute session или review cycle?

### B. Новые баги

- **F3.2-BUG-1.** MEDIUM. "dead" vs "unrecoverable" различие. "dead" = crash/timeout. "unrecoverable" = repeated failures. Но определение "repeated" зависит от retryCount, который НЕ является свойством сессии, а свойством task execution history. ClassifySession получает retryCount как input, но это mixing concerns.

### C. Edge cases

1. **Exit code 0 but no commit:** Текущий runner уже обрабатывает (needsRetry=true). Как классифицировать? "live" (exit=0) или "partial" (no commit)?

2. **Exit code != 0 but commit exists:** Возможно на Windows/NTFS (head check retry). ClassifySession получает exitErr != nil, но headAfter != headBefore. Конфликт сигналов.

3. **Пустой output при exit=0:** Possible при Claude SDK bug. ClassifySession → "dead" (no output)? Или "live" (exit=0)?

---

**Пункт 3.2 — Дефекты:**

| # | Серьёзность | Что не так | Как исправить |
|---|---|---|---|
| F3.2-D1 | MEDIUM | "partial" class определяется findings, которые неизвестны на уровне execute classification | Разделить: ClassifyExecuteSession и ClassifyReviewCycle |
| F3.2-D2 | LOW | Exit code 0 + no commit → неоднозначная классификация | Определить приоритет сигналов: commit > exit code |

---

## Пункт 3.3 — Fallback prompt strategy

### A. Корректность

**Проблема:** "Снизить reasoning level (`high` -> `medium`)". Текущий session.Options не имеет поля reasoning level. `session/session.go` использует `CLAUDE_CODE_EFFORT_LEVEL` env var (строка 1068-1071). Нужно убедиться, что session.Options поддерживает reasoning override.

**"Упростить prompt":** Убрать learnings, оставить только task + findings. Текущий prompt assembly (строки 1047-1065) строится из `executeTemplate` + `executeReplacements`. "Упростить" = заменить replacements на пустые строки. Технически возможно.

### B. Новые баги

- **F3.3-BUG-1.** LOW. `session.go` — "передача reasoning level override". План указывает изменение в session.go, но session.Options уже имеет Env map (Story 9.4). Reasoning level передаётся через CLAUDE_CODE_EFFORT_LEVEL env. Нового поля не нужно — достаточно изменить env.

### C. Edge cases

1. **Пользователь явно задал reasoning level в config:** Fallback понижает, но пользователь хочет xhigh. Кто выигрывает?

2. **Retry count=3 на первой задаче, retry count=0 на второй:** Fallback state — per-task или global? Если global, вторая задача получит fallback промпт.

3. **Fallback + BLOCKER marker (1.3):** Упрощённый prompt может не содержать BLOCKER instruction.

---

**Пункт 3.3 — Дефекты:**

| # | Серьёзность | Что не так | Как исправить |
|---|---|---|---|
| F3.3-D1 | MEDIUM | Упрощённый prompt может потерять BLOCKER instruction из execute.md | При simplification сохранять critical sections (BLOCKER, Commit Rules, Scope) |
| F3.3-D2 | LOW | Fallback state scope (per-task vs global) не определён | Явно определить: per-task, сбрасывается при переходе к следующей задаче |

---

## Пункт 3.4 — Blocker file persistence + cascade в runner.Run

### A. Корректность

**Проблема:** `.ralph/blockers.json` для entity-based cascade skip. `WriteBlocker()`, `ReadBlockers()`, `FilterBlockedTasks()`. Но runner.Execute (строка 832) обрабатывает задачи последовательно из sprint-tasks.md. Для cascade skip нужно: после blocker → прочитать blockers.json → для каждой следующей задачи проверить entity match → skip.

**Точка вставки:** В цикле `for i := 0; i < r.Cfg.MaxIterations; i++` (строка 972), после `taskText := result.OpenTasks[0].Text` (строка 986), перед `r.Metrics.StartTask` (строка 1003).

### B. Новые баги

- **F3.4-BUG-1.** MEDIUM. Entity matching через `strings.Contains(strings.ToLower(taskDesc), entity)`. Проблема: entity="auth" будет матчить "authenticate", "authorization", "author". Too broad.
  - **Как исправить:** Word boundary matching или minimum entity length (3+ chars) + specific entity list.

### C. Edge cases

1. **blockers.json corrupted:** JSON parse error. Fallback: treat as empty (no blockers). Корректно.

2. **Blocker entity outdated:** User исправил проблему (установил adapter), но blockers.json всё ещё содержит "prisma". Нужен механизм clear/reset.

3. **Blocker file race:** Два `ralph run` на разных sprint-tasks.md в одном проекте. Оба пишут blockers.json. Data corruption.

---

**Пункт 3.4 — Дефекты:**

| # | Серьёзность | Что не так | Как исправить |
|---|---|---|---|
| F3.4-D1 | MEDIUM | Entity matching слишком broad ("auth" → false positives) | Word boundary regex или explicit entity list in blocker record |
| F3.4-D2 | LOW | Нет механизма clear/reset blockers.json | CLI command `ralph clear-blockers` или auto-clear при new run |

---

## Пункт 3.5 — NDI checkpoints

### A. Корректность

**Проблема:** Сохранение snapshot ключевых файлов в `.ralph/checkpoints/<task-hash>/`. "Git worktree state уже является implicit checkpoint" — план правильно отмечает это. Explicit checkpoints добавляют Ralph-specific state (sprint-tasks.md, LEARNINGS.md).

**Но:** LEARNINGS.md snapshot уже берётся на строке 941-944. Sprint-tasks.md перечитывается на каждой итерации (строка 973). Что именно даёт checkpoint, чего нет у текущих механизмов?

### B. Новые баги

- **F3.5-BUG-1.** LOW. `.ralph/checkpoints/` может расти неограниченно. 50 задач * 2 файла * 50KB = 5MB. Нужен cleanup mechanism.

### C. Edge cases

1. **Checkpoint save fails (disk full):** Non-fatal? Plan не указывает.
2. **Task hash collision:** 6-char hex prefix (строка 23 preflight.go) = 16^6 = 16M вариантов. При 1000 задач — коллизия маловероятна, но возможна.
3. **Checkpoint + auto-distill:** Auto-distill переписывает LEARNINGS.md. Checkpoint содержит pre-distill LEARNINGS. При recovery — восстановится старая раздутая версия.

---

**Пункт 3.5 — Дефекты:**

| # | Серьёзность | Что не так | Как исправить |
|---|---|---|---|
| F3.5-D1 | LOW | Checkpoint directory может расти неограниченно | Cleanup: удалять checkpoints для completed задач |
| F3.5-D2 | LOW | Checkpoint + auto-distill конфликт — recovery восстановит pre-distill LEARNINGS | Checkpoint только sprint-tasks.md, не LEARNINGS |

---

## Пункт 3.6 — Формальные инварианты

### A. Корректность

**Проблема:** Три инварианта с assertion checks. Инвариант 2: "Задача не может быть помечена done, если verify_command не пройден." Но verify_command — опциональное поле (default: ""). При пустом verify_command инвариант всегда pass. Это корректно — инвариант тривиален при disabled verify.

**Инвариант 3:** "Волна не может начаться, если предыдущая волна не завершена." Но resume logic (строка 617) намеренно повторяет незавершённые волны. Инвариант будет fire при resume. Нужен exception для resume.

### B. Новые баги

- **F3.6-BUG-1.** HIGH. "При нарушении — panic с detailed error." Panic в Go production code — anti-pattern. При panic весь процесс останавливается, state file не сохраняется, прогресс теряется. Нужен error return, не panic.
  - **Как исправить:** Вернуть error вместо panic. Caller обрабатывает как fatal error с state save.

### C. Edge cases

1. **Инвариант 1 + manual override:** Пользователь вручную изменил state → dependency skipped. Инвариант сработает. Нужен escape hatch (--force?).

2. **Инвариант 3 + partial wave:** Wave с cascade-skipped эпиками — "завершена" или нет? Зависит от определения "resolved".

3. **Validation в ValidateWaveInvariants:** Это pure function? Или она читает файлы? Если читает state file — порядок вызова важен.

---

**Пункт 3.6 — Дефекты:**

| # | Серьёзность | Что не так | Как исправить |
|---|---|---|---|
| F3.6-D1 | HIGH | Panic в production code — теряет state при нарушении инварианта | Вернуть error, caller сохраняет state перед exit |
| F3.6-D2 | MEDIUM | Инвариант 3 конфликтует с resume logic (повтор незавершённой волны) | Exception для resume: skip инвариант при resumeWave > 0 |
| F3.6-D3 | LOW | Определение "волна завершена" не формализовано для cascade-skip | Определить: all epics resolved (done/skipped/skipped-cascade) = завершена |

---

## E. Пропущенное

### Из исследований

1. **Micro-diagnostic (Amp Oracle аналог):** Исследование blocker-detection-research.md (Рекомендация P1) предлагает "дешёвый LLM call для анализа output дорогой сессии". План НЕ включает micro-diagnostic. Обоснование в плане: "regex-подход бесплатный и детерминированный", но исследование отмечает: "Никто не использует дешёвый LLM call (Haiku-class) для анализа output — это пробел в индустрии". Plan отказался от самой инновационной рекомендации исследования.

2. **Issue W2-4 (Resume на stuck):** `issues-wave2.md` описывает waste на resume extraction при stuck. План НЕ включает fix для этого. Resume всё ещё будет запускаться при каждом no-commit, даже при blocker detection.

3. **Issue W2-2 (Max turns для fix):** Проблема "5 findings + max_turns=10 = не успевает commit". Plan 2.1 (chunking) частично решает через DynamicChunkSize, но не упоминает dynamic max_turns.

### Из критики

4. **З-9 (Формальный контракт task output):** Критика указывает отсутствие жёсткой схемы output генерации. План НЕ добавляет валидацию output перед передачей в runner.

5. **З-19 (Runtime-несовместимости между эпиками):** Критика указывает: "Эпик A изменил интерфейс, от которого зависит B (не через explicit dependency)." verify_command (3.1) частично решает (`go test` обнаружит broken imports), но только если тесты покрывают inter-epic зависимости.

6. **З-18 (LEARNINGS не используются для структурных решений):** Критика отмечает: LEARNINGS обновляются, но frozen plan не учитывает новые знания. Tail replan (2.3) решает частично, но trigger основан на метриках (>50% skipped), а не на содержимом LEARNINGS.

---

## Общая таблица дефектов

| # | Пункт | Серьёзность | Описание |
|---|---|---|---|
| F2.1-D1 | 2.1 | CRITICAL | ClassifyFailure привязан к stuck threshold — при stuck_threshold=0 blocker detection мертва |
| F2.2-D1 | 2.2 | CRITICAL | runner.Run обрабатывает ВСЕ open задачи — per-epic требует per-epic файлы |
| F2.3-D1 | 2.3 | CRITICAL | for waveIdx цикл не может продолжить итерацию после replan |
| F1.1-D1 | 1.1 | HIGH | waveFullyDone не обрабатывает "skipped-cascade" |
| F1.1-D2 | 1.1 | MEDIUM | Транзитивные зависимости не собираются |
| F1.3-D1 | 1.3 | HIGH | BLOCKER маркер парсится только в последней строке |
| F1.3-D2 | 1.3 | MEDIUM | Нет commitOrphanedFixes при BLOCKER skip |
| F2.2-D2 | 2.2 | HIGH | CurrentEpic не устанавливается в SaveState |
| F2.2-D3 | 2.2 | MEDIUM | Scope рефакторинга занижен (80 → 200+ строк) |
| F2.3-D2 | 2.3 | HIGH | epicNumber не пересчитывается после replan |
| F2.3-D3 | 2.3 | HIGH | ReplanCount отсутствует в EpicState |
| F2.3-D4 | 2.3 | MEDIUM | Cached файлы не инвалидируются при replan |
| F3.1-D1 | 3.1 | HIGH | Verify output не truncated |
| F3.6-D1 | 3.6 | HIGH | Panic в production code |
| F2.1-D2 | 2.1 | MEDIUM | DiffStats nil vs zero |
| F2.1-D3 | 2.1 | MEDIUM | False positive regex |
| F2.4-D1 | 2.4 | MEDIUM | Path separator mismatch |
| F3.2-D1 | 3.2 | MEDIUM | "partial" class неоднозначна |
| F3.3-D1 | 3.3 | MEDIUM | Fallback prompt теряет BLOCKER instruction |
| F3.4-D1 | 3.4 | MEDIUM | Entity matching too broad |
| F3.6-D2 | 3.6 | MEDIUM | Инвариант 3 конфликтует с resume |
| F1.1-D3 | 1.1 | MEDIUM | Пустая волна → побочные эффекты RunnerFn |
| F1.1-D4 | 1.1 | LOW | loadCachedWaveTasks не фильтрует skipSet |
| F1.2-D1 | 1.2 | MEDIUM | Нет различения retryable/non-retryable |
| F1.2-D2 | 1.2 | LOW | Нет cap на backoff |
| F1.3-D3 | 1.3 | LOW | Конфликт с clean=false/findings=false |
| F2.4-D2 | 2.4 | LOW | shared_files часто пустые |
| F3.1-D2 | 3.1 | MEDIUM | Verify timeout * iterations = excessive |
| F3.1-D3 | 3.1 | LOW | Verify может создать dirty files |
| F3.2-D2 | 3.2 | LOW | Неоднозначная классификация exit=0 + no commit |
| F3.3-D2 | 3.3 | LOW | Fallback state scope не определён |
| F3.4-D2 | 3.4 | LOW | Нет clear/reset blockers.json |
| F3.5-D1 | 3.5 | LOW | Checkpoint directory растёт неограниченно |
| F3.5-D2 | 3.5 | LOW | Checkpoint + auto-distill конфликт |
| F3.6-D3 | 3.6 | LOW | "Завершена" не определено для cascade-skip |

**Итого: 3 CRITICAL, 8 HIGH, 14 MEDIUM, 10 LOW = 35 дефектов**

---

## Вердикт

### План нуждается в доработках.

**Фаза 1 (1.1, 1.2, 1.3):** В целом реализуема, но требует 6 исправлений (1 HIGH, 5 MEDIUM/LOW). Можно начинать после фиксации F1.1-D1 (waveFullyDone) и F1.3-D1 (BLOCKER regex).

**Фаза 2 (2.1-2.4):** Содержит 3 CRITICAL дефекта:
- F2.1-D1: blocker detection мертва при stuck_threshold=0 — архитектурный просчёт
- F2.2-D1: per-epic execution несовместима с текущим RunnerFn API — требует переосмысления подхода
- F2.3-D1: replan ломает iteration cycle — требует restructure всего wave loop

**Фаза 3 (3.1-3.6):** Наименее проработана. F3.6-D1 (panic) — опасен, F3.1-D1 (verify output) — обязателен. Остальные пункты (3.2, 3.3, 3.5) скорее R&D, чем production-ready design.

### Рекомендации:

1. **Начать с Фазы 1**, исправив указанные дефекты
2. **Переработать 2.2** (per-epic state) — текущий design несовместим с runner.Run API. Варианты: (a) per-epic sprint-tasks файлы, (b) runner.Execute с scope filter, (c) отложить 2.2 и жить с wave-level recovery
3. **Переработать 2.3** (tail replan) — for loop restart — реальный архитектурный вызов. Рассмотреть: outer retry loop с break/continue semantics
4. **Добавить micro-diagnostic** (P1 из исследования) — самая инновационная и дешёвая ($0.01) рекомендация, необоснованно исключена из плана
5. **Добавить fix для W2-4** (Resume при stuck) — $2.31 waste документирован, легко исправить (guard: `if consecutiveNoCommit > 0 { skip resume }`)
