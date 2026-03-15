# Системный анализ проблем Runner Loop и план улучшений

**Дата:** 2026-03-15
**Контекст:** Анализ wave 2 прогона codeLearnPlatforrm ($16.85, 56% эффективность)
**Ограничение:** max_turns увеличивать нельзя (маленькие сессии — философия Ralph)

---

## A. Системный анализ

### A.1. Корневые причины

#### Проблема 1: Orphaned review fixes

**Что происходит:** Execute fix-сессия применяет правки по findings, тесты GREEN, но 10 ходов
не хватает для `git commit`. Правки остаются на диске. При следующей итерации PreFlightCheck
видит коммит `[task:hash]` в git log и делает `return nil` (строка 997), не проверяя dirty files.

**Корневая причина (код):**
- `PreFlightCheck` (preflight.go:31-61): проверяет только `git log` + наличие `review-findings.md`.
  Не проверяет `git status --porcelain`. Если коммит найден и findings нет → skip=true.
- `execute()` (runner.go:991-998): при skip делает `return nil` — полный выход из цикла.
  Не проверяет, есть ли uncommitted changes перед выходом.
- `RecoverDirtyState` (runner.go:2041): вызывается в `Run()` через `HealthCheck`, но
  его действие — `git checkout -- .` (RestoreClean), т.е. УНИЧТОЖАЕТ dirty files вместо коммита.

**Цепочка слепоты:**
```
execute fix → правки на диске → max_turns → нет коммита
  → retry → headBefore == headAfter (cycleStartSHA) → needsRetry=true
  → executeAttempts++ → resume extraction → backoff → retry execute
  → но execute видит задачу "уже с коммитом" → не понимает что надо коммитить
  → PreFlightCheck(next run) → skip=true → return nil
  → RecoverDirtyState(next Run) → git checkout -- . → правки ПОТЕРЯНЫ
```

#### Проблема 2: Ходов не хватает на fix + commit

**Что происходит:** 5 findings = прочитать файл + 5 правок + тесты + commit = 12-15 tool calls.
max_turns=10 гарантированно не хватит.

**Корневая причина (архитектура):**
- Runner не знает количество findings при выборе параметров execute сессии.
  `opts.MaxTurns` = `r.Cfg.MaxTurns` (runner.go:1074) — фиксированное значение для всех случаев.
- Findings уже прочитаны в `findingsContent` (строка 1034-1042), количество можно легко
  посчитать через `findingSeverityRe.FindAllStringSubmatch`, но это не делается.
- Progressive filtering (Story 9.2, строки 1567-1616) ограничивает findings по severity/budget,
  но это происходит ПОСЛЕ review, а не перед execute.

**Ключевое наблюдение:** Filtering уже частично решает проблему — `TruncateFindings(filtered, params.MaxFindings)`.
Но `MaxFindings` для ранних циклов = 999 (строки ProgressiveParams). Если бы MaxFindings=2 для fix-сессий,
проблема бы сократилась на 60%.

#### Проблема 3: Resume на stuck — waste

**Что происходит:** Resume/extract запускается безусловно перед каждым retry (runner.go:1420):
```go
if reErr := r.ResumeExtractFn(ctx, rc, sessionID); reErr != nil {
    return fmt.Errorf("runner: retry: resume extract: %w", reErr)
}
```
Нет проверки, был ли коммит. На stuck задачах 5+ resume по $0.26 = $1.30 впустую.

**Корневая причина:** `ResumeExtractFn` вызывается внутри блока `if needsRetry` (строки 1351-1427),
который объединяет два разных случая:
1. **exit_error** — сессия упала, resume имеет смысл (извлечь insights)
2. **no_commit** — сессия отработала, но не закоммитила; resume бесполезен

`retryReason` (строка 1407-1411) уже вычисляется, но не используется для skip resume.

#### Проблема 4: Wave regeneration ломает reconcile

**Что происходит:** При повторном запуске `ralph plan --interleaved`:
1. `GenerateWave` всегда генерирует задачи заново (cmd/ralph/plan.go:635)
2. LLM формулирует задачи немного иначе → другой SHA-256 hash
3. `ReconcileOnStartup` (preflight.go:121) ищет `[task:hash]` в git log
4. Старые hash не совпадают с новыми → задачи считаются невыполненными

**Корневая причина:** `runInterleaved` (plan.go:605-744) не проверяет, существуют ли
уже epic файлы и sprint-tasks.md с задачами для данного wave/epic:
```go
results, _, genErr := genWave(ctx, cfg, plan.WaveOpts{...}) // всегда генерирует заново
```
`SmartMergeStatus` (preflight.go:156) работает через `TaskHash`, но TaskHash
считается от формулировки задачи — если LLM переформулировал, hash другой.

### A.2. Общий архитектурный дефект

**"Слепой runner" — отсутствие awareness о состоянии рабочей директории.**

Runner оперирует двумя источниками истины:
1. **sprint-tasks.md** — что считается открытым/завершённым
2. **git log** — какие коммиты были сделаны

Но есть **третий источник**, который runner полностью игнорирует:
3. **git status** — какие файлы изменены, но не закоммичены

Этот "слепой" слой порождает все 4 проблемы:
- Orphaned fixes: runner не видит dirty files после execute
- Not enough turns: runner не адаптирует сессию к объёму работы
- Wasteful resume: runner не различает "сессия упала" от "сессия отработала, но не коммитнула"
- Wave regeneration: runner не проверяет, существуют ли уже артефакты генерации

### A.3. "Слепые" зоны цикла

| Зона | Что не видит | Последствие |
|------|-------------|-------------|
| PreFlightCheck | `git status --porcelain` | Orphaned dirty files пропускаются |
| Execute retry loop | Количество findings | Фиксированный max_turns на любой объём |
| Resume dispatch | `retryReason` (no_commit vs exit_error) | Бесполезные resume сессии |
| Wave generation | Существующие epic файлы и sprint-tasks.md | Перегенерация уже готовых задач |
| RecoverDirtyState | Семантика dirty files | Уничтожает полезные правки вместо коммита |
| Post-execute | Наличие uncommitted staged/unstaged changes | Не пытается salvage работу |

---

## B. Варианты системного решения

### B.1. Salvage Commit — мини-сессия для коммита dirty state

**Описание:** После execute, если `headAfter == headBefore` (no commit), но `git status --porcelain`
показывает изменённые файлы — запустить минимальную "salvage" сессию Claude с урезанным промптом:
"Запусти тесты. Если GREEN — сделай git add + commit с [task:hash]. Если RED — отмени изменения."
MaxTurns=3, модель haiku/sonnet.

**Реализация:**
1. Добавить `DirtyFiles(ctx) ([]string, error)` в `GitClient` (обёртка `git status --porcelain`)
2. В retry loop (строка 1351), после `needsRetry=true` при `no_commit`:
   - Проверить `r.Git.DirtyFiles(ctx)`
   - Если dirty → запустить salvage session вместо полного retry
3. Промпт: "Files changed: [list]. Run tests. If pass: git add -A && git commit -m '...[task:hash]'. If fail: git checkout -- ."

**Плюсы:**
- Решает Проблему 1 (orphaned fixes) напрямую
- Решает Проблему 2 частично (commit — самая дорогая по turns часть fix-сессии)
- Дёшево: haiku + 3 turns ~ $0.02-0.05
- Минимальное изменение в runner loop

**Минусы:**
- Salvage может закоммитить полу-готовые правки (не все findings исправлены)
- Нужен новый метод в GitClient + mock для тестов
- Логика "тесты прошли?" ненадёжна через Claude (нужен Go-native test runner)

**Сложность:** Средняя (2-3 дня)
**Решает:** P1 (orphaned), P2 (частично)

### B.2. Runner Auto-Commit — коммит без Claude

**Описание:** Runner сам, без Claude, делает `git add -A && git commit` после execute,
если обнаружены dirty files и тесты проходят. Используя Go `exec.Command("go", "test", "./...")`.

**Реализация:**
1. Добавить `DirtyFiles` в GitClient
2. После execute no-commit: `go test ./...` → если exit=0 → `git add -A && git commit -m "[task:hash] salvage commit"`
3. Если тесты fail → `git checkout -- .` (RestoreClean) → retry execute с feedback

**Плюсы:**
- Не требует Claude сессии вообще ($0.00)
- Детерминистичное поведение (Go test → binary pass/fail)
- Решает P1 полностью
- Решает P2 частично (commit больше не съедает turns)

**Минусы:**
- Зависит от наличия Go на целевой машине (для не-Go проектов нужен другой runner)
- `go test ./...` может быть долгим (5-30 min на больших проектах)
- Не все проекты Go — нужна абстракция TestRunner
- Коммит может содержать промежуточное состояние (не все findings исправлены)

**Сложность:** Средняя-высокая (3-4 дня, если делать language-agnostic)
**Решает:** P1, P2 (частично)

### B.3. Findings Chunking — разбивка findings на порции

**Описание:** Вместо передачи всех N findings в один execute, разбивать на порции по 2.
Execute fix-сессия с 2 findings уложится в 10 turns: read(1) + fix1(2) + fix2(2) + test(2) + commit(2) = 9.

**Реализация:**
1. После review с N findings: записать все в `review-findings.md`
2. Перед execute fix: прочитать findings, взять первые `min(N, cfg.FindingsChunkSize)` (default=2)
3. Записать урезанный `review-findings.md` с только chunk
4. После успешного execute+commit → удалить исправленные findings из полного списка
5. Если ещё остались → следующий execute с новым chunk

**Плюсы:**
- Решает P2 напрямую (2 findings всегда уложатся в 10 turns)
- Не требует увеличения max_turns
- Прогресс гарантирован: каждый chunk → коммит → прогресс
- Решает P1 косвенно (маленький chunk → commit успевает)

**Минусы:**
- Больше execute+review циклов → медленнее
- Findings могут быть взаимосвязаны (fix одного требует fix другого)
- Усложняет review cycle loop (нужен sub-loop внутри review cycle)
- Каждый chunk = отдельная Claude сессия = overhead

**Сложность:** Средняя (2-3 дня)
**Решает:** P1 (косвенно), P2

### B.4. Conditional Resume Skip

**Описание:** Не запускать resume/extract если причина retry = `no_commit` (не exit_error).

**Реализация:**
Одна строка в runner.go (после строки 1418):
```go
if retryReason == "no_commit" {
    // Skip resume: session completed normally, no insights to extract
} else {
    if reErr := r.ResumeExtractFn(ctx, rc, sessionID); reErr != nil {
        return fmt.Errorf("runner: retry: resume extract: %w", reErr)
    }
}
```

**Плюсы:**
- Решает P3 полностью (экономия $0.26 × N на stuck задачах)
- Тривиальная реализация (1 условие)
- Нулевой риск

**Минусы:**
- На `no_commit` иногда resume всё же полезен (сессия попробовала, не смогла, insights в контексте)
- Не решает другие проблемы

**Сложность:** Низкая (30 минут)
**Решает:** P3

### B.5. Epic File Caching для interleaved mode

**Описание:** Перед `GenerateWave` проверять, существуют ли уже epic файлы и задачи
в sprint-tasks.md. Если да — пропустить генерацию, использовать существующие.

**Реализация:**
В `runInterleaved` (plan.go:635), перед вызовом `genWave`:
1. Для каждого epicID в waveEpics:
   - Проверить файл `epic-N-{id}.md` существует
   - Проверить sprint-tasks.md содержит задачи с matching контентом
2. Если ВСЕ epic файлы существуют → skip generation, читать из файлов
3. Если НЕКОТОРЫЕ → частичная генерация только отсутствующих

**Плюсы:**
- Решает P4 полностью (нет перегенерации → hash стабильны)
- Идемпотентность: повторный запуск безопасен
- Экономия на Claude вызовах генерации

**Минусы:**
- Кэш может устареть (epic-plan изменился, но файлы старые)
- Нужна инвалидация кэша (по hash epic-plan или по дате)
- Частичная генерация усложняет wave flow

**Сложность:** Средняя (2-3 дня)
**Решает:** P4

### B.6. Dirty-Aware PreFlightCheck

**Описание:** Модифицировать PreFlightCheck: если коммит найден, но `git status` показывает
dirty files — не возвращать skip=true. Вместо этого вернуть skip=false с reason "dirty files detected".

**Реализация:**
В preflight.go, между строками 52-60:
```go
if !found {
    return false, fmt.Sprintf("no matching commit for %s", marker)
}

// NEW: Check for uncommitted changes before declaring skip
dirtyCmd := exec.CommandContext(ctx, "git", "status", "--porcelain")
dirtyCmd.Dir = projectRoot
dirtyOut, _ := dirtyCmd.Output()
if len(strings.TrimSpace(string(dirtyOut))) > 0 {
    return false, fmt.Sprintf("commit found but working tree dirty (%s)", marker)
}

findingsPath := filepath.Join(projectRoot, "review-findings.md")
...
```

**Плюсы:**
- Минимальный fix для P1 (не пропускать задачу с dirty files)
- Не требует salvage/auto-commit (следующий execute увидит dirty state)
- Совместим с существующим RecoverDirtyState flow

**Минусы:**
- Не решает корневую проблему: execute всё равно может не закоммитить
- RecoverDirtyState (Run startup) уничтожит dirty files через `git checkout -- .`
  РАНЬШЕ чем execute получит шанс их коммитить
- Нужно также изменить RecoverDirtyState чтобы НЕ уничтожал при наличии [task:hash]

**Сложность:** Низкая-средняя (1 день, с учётом RecoverDirtyState)
**Решает:** P1 (частично)

### B.7. Двухфазный execute: правки отдельно, commit отдельно

**Описание:** Разделить execute на 2 мини-сессии:
1. **Phase A** (max_turns=8): "Прочитай findings, примени правки, запусти тесты. НЕ коммить."
2. **Phase B** (max_turns=3): "Все правки готовы. git add + commit с сообщением [task:hash]."

**Реализация:**
1. Модифицировать execute промпт: убрать инструкцию "commit" из основного шаблона
2. Добавить commit-only промпт: `"Run git add -A && git commit -m '<msg> [task:HASH]'"`
3. В execute retry loop: после Phase A (no commit expected) → запустить Phase B

**Плюсы:**
- Phase A получает +2 turns на правки (не тратит на commit)
- Phase B — детерминистичный commit, почти всегда успешен за 1-2 turns
- Решает P1 и P2 напрямую

**Минусы:**
- Двойной overhead сессий (2 сессии вместо 1)
- Phase B может увидеть failing tests и отказаться коммитить
- Промежуточное состояние (после A, до B) уязвимо к прерыванию
- Значительная переработка execute flow

**Сложность:** Высокая (4-5 дней)
**Решает:** P1, P2

---

## C. Сравнительная матрица

| Вариант | P1 Orphaned | P2 Turns | P3 Resume | P4 Wave | Сложность | Стоимость/run |
|---------|:-----------:|:--------:|:---------:|:-------:|:---------:|:-------------:|
| B.1 Salvage Commit | +++ | + | - | - | Средняя | +$0.02-0.05/salvage |
| B.2 Auto-Commit | +++ | ++ | - | - | Средняя+ | $0.00 |
| B.3 Findings Chunking | ++ | +++ | - | - | Средняя | +cycles |
| B.4 Conditional Resume | - | - | +++ | - | Низкая | -$0.26/stuck |
| B.5 Epic File Caching | - | - | - | +++ | Средняя | -$gen cost |
| B.6 Dirty PreFlight | ++ | - | - | - | Низкая | $0.00 |
| B.7 Two-Phase Execute | +++ | +++ | - | - | Высокая | +$0.05/session |

---

## D. Рекомендуемый план

### Фаза 1: Quick wins (1-2 дня, максимальный ROI при минимальной сложности)

**Шаг 1: Conditional Resume Skip (B.4)**
- Сложность: 30 минут
- Экономия: $0.26 × stuck_count на каждом прогоне (~$1.30 на wave 2)
- Риск: нулевой
- Файл: `runner/runner.go`, строки 1407-1427

**Шаг 2: Dirty-Aware PreFlightCheck (B.6)**
- Сложность: 1 день (включая изменение RecoverDirtyState)
- Эффект: runner не будет пропускать задачи с uncommitted changes
- Критическая деталь: нужно изменить `RecoverDirtyState` чтобы при наличии
  `[task:hash]` коммита в git log НЕ делал `git checkout -- .`, а передавал
  управление execute для salvage
- Файлы: `runner/preflight.go`, `runner/runner.go` (RecoverDirtyState), `runner/git.go` (DirtyFiles)

### Фаза 2: Системное решение (3-4 дня)

**Шаг 3: Findings Chunking (B.3)**
- Сложность: 2-3 дня
- Эффект: гарантированный прогресс при любом количестве findings
- Ключевое решение: `FindingsChunkSize=2` (конфигурируемое)
- Алгоритм:
  1. Review находит 5 findings
  2. Execute fix получает findings[0:2], max_turns=10
  3. Commit → review → ещё findings? → Execute fix с findings[2:4]
  4. Commit → review → ещё findings? → Execute fix с findings[4:5]
  5. Commit → review → clean → done
- Преимущество: каждый chunk гарантированно помещается в 10 turns
- Файлы: `runner/runner.go` (execute loop, findings chunking), `config/config.go` (FindingsChunkSize)

### Фаза 3: Interleaved stability (2-3 дня)

**Шаг 4: Epic File Caching (B.5)**
- Сложность: 2-3 дня
- Эффект: повторный запуск interleaved не перегенерирует задачи
- Алгоритм:
  1. Перед GenerateWave: для каждого epicID проверить `epic-N-{id}.md` + sprint-tasks.md
  2. Если файлы существуют → skip generation, использовать из файлов
  3. Инвалидация: если epic-plan.md изменился (по hash) → перегенерировать
- Файл: `cmd/ralph/plan.go` (runInterleaved)

### Фаза 4: Оптимизация (по желанию, после стабилизации)

**Шаг 5: Runner Auto-Commit (B.2) или Salvage Commit (B.1)**
- Выбор зависит от Фазы 2: если Findings Chunking работает хорошо, orphaned fixes
  станут редкостью. Если всё ещё случаются → добавить auto-commit/salvage.
- Альтернатива: если после B.3+B.6 orphaned fixes исчезнут, этот шаг не нужен.

### Ожидаемый эффект

| Метрика | До | После (прогноз) |
|---------|-----|-----------------|
| Эффективность бюджета | 56% | 80-85% |
| Stuck задачи за wave | 2/4 | 0-1/4 |
| Resume waste на stuck | $1.30+ | $0 |
| Orphaned fixes | 2 задачи | 0 |
| Wave regeneration дубли | 100% при re-run | 0% |
| Средняя стоимость задачи | $2.88 | $1.50-2.00 |

### Порядок приоритетов (по ROI)

1. **B.4** — Conditional Resume Skip: 30 мин работы, немедленная экономия
2. **B.6** — Dirty PreFlight: 1 день, убирает P0 баг
3. **B.3** — Findings Chunking: 2-3 дня, системное решение P2
4. **B.5** — Epic File Caching: 2-3 дня, стабилизация interleaved mode
5. **B.1/B.2** — Salvage/Auto-Commit: по необходимости после B.3+B.6
