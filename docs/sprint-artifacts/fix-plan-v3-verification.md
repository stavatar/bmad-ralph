# Верификация плана v3: пошаговый trace по реальным сценариям

Дата: 2026-03-15
Верификатор: независимый (Claude Opus 4.6)
Входные данные: план v3, исходный код runner/preflight.go, runner/runner.go, runner/git.go, runner/progressive.go, cmd/ralph/plan.go, plan/state.go

---

## Баг 1: Правки на диске не коммитятся

### ВЕРДИКТ: РЕШЁН ЧАСТИЧНО

### Пошаговый trace (сценарий Submission из wave 2)

**Шаг 1-2**: Execute #1 пишет Submission model, коммитит dfd4613 с `[task:4df237]`. Review находит 5 findings. v3 не затрагивает — работает как раньше.

**Шаг 3**: Execute #2 (fix): исправляет все 5, тесты GREEN, max_turns=10 не хватило на commit. Правки schema.prisma, test-schema-submission.sh, ci.yml лежат на диске uncommitted.

**Шаг 4**: Execute #2 завершился. Review cycle loop продолжается (строка 1438 runner.go). Review запускается на ТЕКУЩИЙ diff и видит код (правки на диске). Две ситуации:

- Если review завершился Clean (все findings исправлены) → строка 1519: `ClearFindingsFile`, затем строка 1524+ (wasSkipped check, gate check, completedTasks++). Задача помечается [x] **НО правки на диске остаются uncommitted**. v3 покрывает ✓ — commitOrphanedFixes перед SkipTask (но тут SkipTask не вызывается в clean path! Задача помечается [x] через нормальный flow, не через SkipTask).

  **ПРОБЛЕМА**: План v3 добавляет commitOrphanedFixes только перед вызовами SkipTask (строки 1382, 1714, 442, 499, 509). Но в нормальном clean review path задача помечается [x] через обычную логику (строка после completedTasks++), без SkipTask. Dirty files после clean review **НЕ покрыты планом v3**. v3 НЕ покрывает ✗

- Если review находит новые findings (executor исправил 5, но review нашёл ещё что-то) → следующий execute #3 получит эти findings. Правки на диске видны Claude. Это нормальный путь. v3 не нужен тут.

**Шаг 5 (основной баг)**: Execute #3 завершается. Внешний loop: строка 969 → readFile → ScanTasks → taskText. Строка 991: `PreFlightCheck(ctx, r.Git, taskText, r.Cfg.ProjectRoot)`.

- **Текущий код (без v3)**: LogOneline → находит dfd4613 с `[task:4df237]` → found=true → проверяет findings file → нет (review уже clear или файл удалён) → return skip=true. Execute возвращает nil (строка 997). **Задача застревает навсегда**.

- **С v3**: После findings check (строка 58), перед return true → DirtyFiles(ctx). 3 файла dirty → `return false, "commit found but working tree dirty (3 files)"`. PreFlightCheck возвращает skip=false. v3 покрывает ✓ — execute #3 продолжается.

**Шаг 5a**: Execute #3 получает задачу. Строка 1032: findings file пустой (или удалён предыдущим ClearFindingsFile). Execute видит `findingsContent = ""` (строка 1034-1042). Prompt собирается с `HasFindings: false` (строка 1057). Execute запускает Claude **без findings**, по сути начиная задачу с нуля.

**ПРОБЛЕМА**: После v3, PreFlightCheck пропускает skip, но execute запускается БЕЗ findings (файл удалён). Claude видит задачу "с нуля" при наличии частично-готовых правок на диске. Claude может:
- Заметить существующий код и продолжить → закоммитить → OK
- Начать заново → конфликт с существующими правками
- Закоммитить свои изменения поверх → OK (но может пропустить часть правок)

Это не "stuck" как раньше, но **не оптимально**. Executor должен знать что нужно "только закоммитить". v3 НЕ покрывает ✗ (неоптимально, но не stuck)

**Шаг 5b**: А если execute #3 тоже не закоммитит (опять max_turns)?

- С v3: следующий цикл loop → PreFlightCheck → dirty=true → skip=false → execute #4 → повторяется. **Не stuck, но может зациклиться** пока executeAttempts не исчерпаются. При executeAttempts exhausted → emergency gate → commitOrphanedFixes → autocommit. v3 покрывает ✓

**Шаг 6**: commitOrphanedFixes при emergency gates (строки 1380-1387, 1712-1718).

- Plan v3: перед SkipTask вызывается commitOrphanedFixes → DirtyFiles → AutoCommit (git add -A + git commit). v3 покрывает ✓

**Шаг 7**: Budget skip paths (строки 442, 499, 509).

- Plan v3: перед каждым SkipTask вызывается commitOrphanedFixes. v3 покрывает ✓

### КРИТИЧЕСКАЯ ПРОБЛЕМА: ReconcileOnStartup + dirty files

При **перезапуске** ralph (не retry в том же run, а новый запуск):

1. execute() → строка 960: `ReconcileOnStartup(ctx, r.Git, r.TasksFile, r.Cfg.ProjectRoot)`
2. ReconcileOnStartup (preflight.go:121-143): для каждой open task → `PreFlightCheck`
3. **С v3**: PreFlightCheck видит dirty files → skip=false → задача остаётся open. v3 покрывает ✓
4. **НО**: RecoverDirtyState НЕ вызывается в execute(). Несмотря на doc comment (строка 795), RecoverDirtyState **отсутствует** в коде execute(). Dirty tree на старте execute **не проверяется** через HealthCheck.
5. **Следствие**: если dirty files от предыдущего run остались, execute() НЕ сбрасывает их и НЕ коммитит. ReconcileOnStartup с v3 корректно оставит задачу open. Далее execute loop подхватит задачу, но в execute loop нет проверки dirty tree перед запуском Claude session. Claude видит dirty файлы и может работать с ними. Это **не баг v3**, это существующее поведение. v3 не ухудшает ситуацию.

### ВТОРАЯ ПРОБЛЕМА: SkipTask в строке 1611 (filtered findings = 0)

Строка 1605-1616: если filtering reduced findings to zero → SkipTask вызывается. План v3 **НЕ упоминает** эту точку (строка 1611) в списке мест для commitOrphanedFixes. Но по факту: если findings отфильтрованы до 0, execute НЕ запускался (мы в review path), dirty files от предыдущего execute могут быть на диске.

**Анализ**: Строка 1609: `ClearFindingsFile`. Строка 1611: `SkipTask`. Если до этого execute сделал правки но не закоммитил, а review нашёл findings ниже порога → все findings отфильтрованы → задача marked done → правки на диске потеряны.

**v3 НЕ покрывает**: строка 1611 SkipTask не в списке мест для commitOrphanedFixes. v3 НЕ покрывает ✗

### Третья проблема: AutoCommit с `git add -A`

`git add -A` добавляет ВСЁ, включая untracked файлы (которые DirtyFiles фильтрует). Несоответствие: DirtyFiles пропускает `??` файлы, но AutoCommit включает их через `git add -A`. Это может привести к коммиту мусорных файлов (например, .DS_Store, __pycache__, build artifacts) если gitignore неполный.

**Рекомендация**: AutoCommit должен использовать `git add -u` (только tracked) вместо `git add -A`, чтобы соответствовать фильтрации DirtyFiles. Либо DirtyFiles не должен фильтровать untracked, и тогда `git add -A` корректен.

### Итого по Багу 1

| Точка | Статус |
|-------|--------|
| PreFlightCheck + dirty → skip=false | ✓ Решено |
| Emergency gate execute (стр. 1380-1387) + commitOrphanedFixes | ✓ Решено |
| Emergency gate review (стр. 1712-1718) + commitOrphanedFixes | ✓ Решено |
| Budget skip (стр. 442, 499, 509) + commitOrphanedFixes | ✓ Решено |
| Review filtered=0 SkipTask (стр. 1611) + commitOrphanedFixes | ✗ НЕ покрыто |
| Clean review path (задача [x] без SkipTask, dirty на диске) | ✗ НЕ покрыто |
| ReconcileOnStartup при рестарте | ✓ Решено (через PreFlightCheck) |
| AutoCommit `git add -A` vs DirtyFiles filtering `??` | ✗ Несоответствие |

### Рекомендации

1. **Добавить commitOrphanedFixes перед SkipTask на строке 1611** (filtered findings = 0 path).
2. **Добавить autocommit после clean review path** (когда задача помечается done нормальным путём, но dirty files остались — сценарий "execute исправил, не закоммитил, review сказал clean"). Вариант: после `completedTasks++` проверить DirtyFiles и autocommit.
3. **Заменить `git add -A` на `git add -u`** в AutoCommit, чтобы не коммитить untracked файлы.

---

## Баг 2: Слишком много замечаний за раз

### ВЕРДИКТ: РЕШЁН ПОЛНОСТЬЮ (с одним minor замечанием)

### Пошаговый trace (сценарий RefreshToken из wave 2)

**Шаг 1**: Execute: написал модели, закоммитил.

**Шаг 2**: Review: нашёл 7 findings.

**Шаг 3**: Progressive filtering (строки 1570-1601).
- Cycle 1 из N. progParams: LOW severity, maxFindings=5.
- FilterBySeverity: 7 findings, минимум LOW → все 7 проходят.
- TruncateFindings: 7 → 5 (sorted by severity: 1 HIGH, 4 MEDIUM, 2 LOW → берём top 5).
- `rr.Findings = truncated` → 5 findings.

**Шаг 4 (v3)**: ChunkFindings. Допустим `FindingsChunkSize = 2`:
- `totalFindingsBeforeChunk = 5`
- `chunked = ChunkFindings(rr.Findings, 2)` → `[[0,1], [2,3], [4]]`
- `len(chunked) > 1` → true → log "findings chunked: total=5, chunk_size=2, chunks=3"
- `rr.Findings = chunked[0]` → 2 findings (1 HIGH + 1 MEDIUM)
- writeFilteredFindings записывает 2 findings в review-findings.md. v3 покрывает ✓

**Шаг 5**: Execute получает 2 findings. 2×2 + тесты(2) + commit(2) = 8 ходов ≤ max_turns=10. Коммит. v3 покрывает ✓

**Шаг 6**: Review смотрит СУММАРНЫЙ diff (весь код, не только fix). Может найти:
- Те же 3 оставшихся неисправленных findings (2 MEDIUM + 1 LOW после truncation, не были в chunk)
- Возможно новые findings от fix

**Шаг 7**: Если review нашёл 3 findings:
- Progressive filtering: cycle 2. При N=4 (maxReviewIterations): position=0.33 → MEDIUM, maxFindings=3.
- FilterBySeverity(findings, MEDIUM) → 2 MEDIUM (LOW отсеян)
- TruncateFindings(2, 3) → 2
- ChunkFindings(2, 2) → `[[0,1]]` → одна chunk → без разбивки
- Execute получает 2 findings → fix → commit. v3 покрывает ✓

**Шаг 8**: Review: если 1 LOW остался — FilterBySeverity с порогом MEDIUM отсечёт его. `len(rr.Findings) == 0` → "all findings filtered below threshold" → SkipTask → done. v3 покрывает ✓

### Вопрос: Что если review на шаге 6 найдёт 5 findings (2 старых + 3 новых)?

- Progressive filtering cycle 2: MEDIUM, max=3 → отсечёт LOW, truncate до 3
- ChunkFindings(3, 2) → `[[0,1], [2]]`
- rr.Findings = [0,1] → 2 findings → execute → fix → commit
- Review cycle 3: position=0.67 → HIGH, max=1 → только HIGH/CRITICAL
- Если 1 finding осталось HIGH → execute → fix → commit → review clean

Это работает, но **количество cycles растёт**: 5 findings при chunkSize=2 может потребовать до 4-5 review cycles вместо 1-2. Trade-off документирован в плане (пункт "Оставшиеся риски", п.2). v3 покрывает ✓

### Вопрос: Что если chunked findings взаимосвязаны?

Пример: finding A = "добавь index на поле X", finding B = "добавь foreign key на поле X". Если executor получает только A, fix A может быть неполным без B.

- Review после fix A увидит, что B не исправлен → отправит B в следующем цикле → fix → OK
- Worst case: лишний review cycle. Нет потери данных. Документировано в плане ("Оставшиеся риски", п.1). v3 покрывает ✓

### Вопрос: Сходимость progressive severity filtering + chunking

- Cycle 1: LOW, max=5. 7 findings → truncate→5 → chunk→2. RecordFindingsCycle видит `totalFindingsBeforeChunk=5`.
- Cycle 2: severity threshold escalирует (MEDIUM). Оставшиеся findings фильтруются по MEDIUM → меньше findings. Chunking работает на отфильтрованном массиве.
- Cycle 3: HIGH threshold → ещё меньше findings.

Сходимость обеспечена двумя механизмами: (1) progressive severity поднимает порог → меньше findings, (2) executor фиксит findings → review находит меньше. Chunking не мешает ни одному из них. v3 покрывает ✓

### Вопрос: Hydra detection видит правильное число

- Строка 1650 (план v3): `findingsCount := totalFindingsBeforeChunk` вместо `len(rr.Findings)`.
- RecordFindingsCycle получает 5, не 2.
- Hydra pattern: если cycle N видит 5, cycle N+1 видит 5 → hydra detected. Это **корректно**: 5 findings не уменьшаются = проблема. v3 покрывает ✓

### Minor замечание: writeFilteredFindings дублируется

План v3 говорит "убрать из блока строк 1579-1600 вызов writeFilteredFindings (строки 1590-1593) — теперь файл перезаписывается всегда (после chunking)". Но при len(truncated) == beforeCount (нет фильтрации) И chunkSize=0 (disabled): writeFilteredFindings вызовется с полным массивом, перезаписав файл который review уже записал. Это **идемпотентно** (тот же контент), но лишний IO. Не баг, а неоптимальность.

### Итого по Багу 2

| Аспект | Статус |
|--------|--------|
| ChunkFindings: базовая логика разбивки | ✓ Решено |
| writeFilteredFindings: перезапись chunked findings | ✓ Решено |
| Hydra detection: totalFindingsBeforeChunk | ✓ Решено |
| Config validation: chunkSize=0 disabled, =1 error | ✓ Решено |
| Progressive severity + chunking сходимость | ✓ Решено |
| Взаимозависимые findings | ✓ Документировано (лишний cycle) |
| Стоимость при chunkSize=2 и 10 findings | ✓ Документировано (trade-off) |

---

## Баг 3: Перегенерация задач при перезапуске

### ВЕРДИКТ: РЕШЁН ПОЛНОСТЬЮ (с одним edge case)

### Пошаговый trace (сценарий из wave 2)

**Шаг 1**: Wave 2 запущен. runInterleaved (plan.go:605) → waveIdx=1 (waveNum=2).

**Шаг 2**: genWave вызывается (строка 635). Генерирует epic-2-db-schema.md + epic-3-frontend-shell.md. Файлы записываются (строка 655-666).

**Шаг 3**: makeRunnerFunc вызывается (строка 672). Пишет sprint-tasks.md. Runner выполняет 3 из 6 задач (коммиты с `[task:hash1]`, `[task:hash2]`, `[task:hash3]`).

**Шаг 4**: SaveState (строка 717-727). state = `{Wave:2, Completed:[...], Status:"in-progress", WaveResults:{epic-2:"done", epic-3:"done"}}`.

**С v3**: state дополнительно содержит EpicPlanHash и CompletedHash.

**Шаг 5**: Ralph остановлен вручную (Ctrl+C).

**Шаг 6**: Ralph перезапущен: `plan --interleaved --force`.

**Шаг 7**: runInterleaved (строка 513): LoadState → existingState найдено, Status="in-progress", resumeWave=2.

**Шаг 8**: Wave 1: waveNum=1 ≤ resumeWave=2 → проверяем waveFullyDone. Если wave 1 "done" → skip (строка 612). v3 не затрагивает — работает как раньше.

**Шаг 9**: Wave 2: waveNum=2 ≤ resumeWave=2 → проверяем waveFullyDone.

Тут нюанс: в текущем коде wave 2 могла быть записана как done (runner завершился успешно для всех задач wave 2, включая 3 оставшиеся — но в нашем сценарии runner был остановлен в середине, так что RunnerFn вернул error). Если waveResults[epic-2] == "done" и waveResults[epic-3] == "done" → waveFullyDone=true → skip. Но это **неправильно**: 3 задачи ещё open!

**Анализ текущего кода**: waveResults обновляется ПОСЛЕ RunnerFn (строки 703-705). Если RunnerFn ещё не вернулся (kill) → state сохранён до RunnerFn (строка 620-630), waveResults не содержит epic-2/epic-3 как "done". Значит при crash recovery: waveFullyDone=false → "Повтор" (строка 615).

**С v3**: Wave 2 loop (строка 632+):

- Строка: `currentPlanHash := epicPlanHash(epicPlanData)` → хеш epic-plan.md
- Строка: `currentCompletedHash := completedEpicsHash(completedEpics)` → хеш completed epics
- existingState != nil → true
- existingState.EpicPlanHash == currentPlanHash → true (epic-plan не менялся)
- existingState.CompletedHash == currentCompletedHash → зависит.

**Вопрос**: completedEpics на момент wave 2 при перезапуске. При восстановлении (строка 589-593): `completedEpics[id] = "(recovered)"` для каждого id в existingState.Completed. Допустим при первом запуске wave 1 была completed, completedEpics = {"epic-1": "...content..."}. При crash recovery: completedEpics = {"epic-1": "(recovered)"}. Hash считается по **ключам** (sorted join). Ключи: ["epic-1"]. Hash будет **тот же**, потому что completedEpicsHash использует только ключи, не значения. v3 покрывает ✓

- loadCachedWaveTasks: epic-2-db-schema.md существует → ReadFile OK → TrimSpace не пустой → содержит "- [ ]" → cache hit! Results загружены из файлов. v3 покрывает ✓

- genWave **НЕ вызывается**. $5-10 сэкономлено. v3 покрывает ✓

**Шаг 10**: makeRunnerFunc (с v3):

- tasksPath = sprint-tasks.md
- existing = os.ReadFile(tasksPath) → текущий sprint-tasks.md с 3 задачами [x] и 3 задачами [ ]
- SmartMergeStatus(existing, tasksContent): tasksContent из cached results (все задачи [ ]). SmartMerge: для каждой open задачи в new → проверяет hash в old done → hash1, hash2, hash3 done → transfer [x].
- Результат: sprint-tasks.md с 3 [x] + 3 [ ]. v3 покрывает ✓

**Шаг 11**: Runner: ReconcileOnStartup → проверяет 3 open задачи → все 3 не имеют коммитов → skip=false. Execute loop подхватывает задачу 4. v3 покрывает ✓

### Вопрос: Что если пользователь вручную добавил epic в epic-plan.md?

- epicPlanData изменился → epicPlanHash отличается → cache miss → genWave вызывается
- Новые задачи с новыми хешами → SmartMerge: 3 старых задачи (из предыдущего run) → hash match → [x]. Новые задачи → [ ].

**НО**: перегенерация может изменить формулировки существующих задач → новые хеши → SmartMerge не найдёт match → задачи 1-3 станут [ ] заново.

**Анализ**: Это **правильное** поведение при cache miss. Если epic-plan изменился, задачи ДОЛЖНЫ быть перегенерированы. Старые коммиты с `[task:hash1]` не будут match новым хешам, но ReconcileOnStartup не поможет (другие хеши). Задачи 1-3 будут выполнены заново. Это не баг — это ожидаемое поведение при изменении плана. Документировано в плане ("Оставшиеся риски", п.1). v3 покрывает ✓

### Вопрос: backward compatibility

Старый state без EpicPlanHash/CompletedHash:
- `json:"epic_plan_hash,omitempty"` → загрузится как пустая строка
- existingState.EpicPlanHash == currentPlanHash → "" != "abc123" → cache miss → genWave. v3 покрывает ✓

### Вопрос: cleanup при cache miss

План v3: удаляем только файлы текущей волны (строка: `os.Remove(staleFile)` в цикле по waveEpics). Это предотвращает каскадную инвалидацию файлов других волн. v3 покрывает ✓

### Вопрос: SaveState с хешами в ОБОИХ местах

- Строка 620-630 (до genWave): `state := &plan.EpicState{...}` — план v3 добавляет EpicPlanHash и CompletedHash. v3 покрывает ✓
- Строка 717-727 (после wave): аналогично. v3 покрывает ✓

### Вопрос: генерация runID

При cache hit runID берётся из existingState (строка 516). Стабильность. v3 покрывает ✓

### Edge case: loadCachedWaveTasks при частичной генерации

Если ralph был убит в середине genWave (epic-2.md записан, epic-3.md нет):
- loadCachedWaveTasks: epic-3 файл → ReadFile error → return (nil, false) → cache miss → genWave.
- epic-2 файл удаляется (cleanup перед genWave) → оба файла перегенерируются. v3 покрывает ✓

### Итого по Багу 3

| Аспект | Статус |
|--------|--------|
| Cache hit: хеши совпадают, файлы есть | ✓ Решено |
| Cache miss: план изменился | ✓ Решено |
| Cache miss: completed epics изменились | ✓ Решено |
| SmartMergeStatus в makeRunnerFunc | ✓ Решено |
| Backward compatibility (старый state) | ✓ Решено |
| Cleanup только текущей волны | ✓ Решено |
| Частичная генерация (crash mid-wave) | ✓ Решено |
| Nil state guard (первый запуск) | ✓ Решено |
| completedEpicsHash по ключам (не значениям) | ✓ Решено |

---

## Сводная таблица

| Баг | Вердикт | Непокрытые сценарии |
|-----|---------|---------------------|
| Баг 1: Dirty files | **РЕШЁН ЧАСТИЧНО** | (1) SkipTask при filtered=0 (стр. 1611) — нет commitOrphanedFixes. (2) Clean review path — задача done, dirty на диске. (3) AutoCommit `git add -A` vs DirtyFiles `??` filter |
| Баг 2: Chunking findings | **РЕШЁН ПОЛНОСТЬЮ** | Нет непокрытых сценариев |
| Баг 3: Wave cache | **РЕШЁН ПОЛНОСТЬЮ** | Нет непокрытых сценариев |

---

## Обязательные доработки перед реализацией

### 1. Баг 1: добавить commitOrphanedFixes в строку 1611 (filtered=0 path)

Строка 1609-1615 runner.go — перед `SkipTask(r.TasksFile, taskDescFilter)` на строке 1611:
```
commitOrphanedFixes(ctx, r.Git, r.Cfg.ProjectRoot, TaskHash(taskText), log)
```
Без этого: если progressive filtering отсечёт все findings (severity ниже порога), а executor оставил незакоммиченные правки, они потеряются.

### 2. Баг 1: autocommit после clean review с dirty files

После clean review (строки ~1519-1524), перед обработкой gate/completedTasks:
```go
// Best-effort: commit any orphaned fixes left by executor that ran out of turns.
if dirty, dErr := r.Git.DirtyFiles(ctx); dErr == nil && len(dirty) > 0 {
    log.Info("clean review with dirty files, auto-committing", "files", len(dirty))
    _ = r.Git.AutoCommit(ctx, TaskHash(taskText))
}
```
Это покрывает сценарий: executor исправил findings, не закоммитил, review сказал clean.

### 3. Баг 1: AutoCommit должен использовать `git add -u` вместо `git add -A`

Или DirtyFiles не должен фильтровать `??` — тогда оба метода работают с одним набором файлов.

Рекомендация: `git add -u` (tracked only) — безопаснее, не коммитит случайные untracked файлы.

---

## Заключение

План v3 решает основные сценарии всех трёх багов. Баг 2 и Баг 3 решены полностью. Баг 1 решён на ~80% — остаются два edge case (filtered=0 SkipTask и clean review с dirty files), которые требуют 2 дополнительные вставки commitOrphanedFixes/autocommit (суммарно ~10 строк кода). Также рекомендуется замена `git add -A` на `git add -u` в AutoCommit для consistency с DirtyFiles filtering.

После внесения этих 3 доработок план v3 полностью покрывает все реальные сценарии из wave 2.
