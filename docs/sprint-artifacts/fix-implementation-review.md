# Код-ревью: 3 коммита исправления багов Runner

Дата: 2026-03-15
Ревьюер: Claude Opus 4.6 (независимый агент)
Коммиты: `9097ecd`, `7f95446`, `dca1654`

---

## Сводка дефектов

| # | Серьёзность | Файл | Описание |
|---|-------------|------|----------|
| 1 | **CRITICAL** | `runner/git.go:179` | `TrimSpace` ломает porcelain-формат git status |
| 2 | **HIGH** | `runner/preflight.go:155` | Переопределение builtin `min` (Go 1.25) |
| 3 | **HIGH** | `config/config.go:241-249` | Новые обязательные валидации вне скоупа бага |
| 4 | **MEDIUM** | `runner/runner.go:2072` | Подпись `commitOrphanedFixes` расходится с планом |
| 5 | **MEDIUM** | `cmd/ralph/plan.go:903` | `completedEpicsHash` хеширует только ключи, не значения |
| 6 | **MEDIUM** | `config/config.go:58-71` | Scope creep: 11 новых Config-полей + 8 валидаций вне плана |
| 7 | **LOW** | `runner/git.go:212-217` | `LogOneline` переименована по сути, но не по имени |
| 8 | **LOW** | `runner/runner.go:1637` | Двойная очистка findings файла при filtered=0 |
| 9 | **LOW** | `runner/preflight_test.go:268` | `commitTrackingGit` дублирует AutoCommit tracking |

---

## Детальный разбор

### Дефект 1 — CRITICAL: `TrimSpace` ломает парсинг `git status --porcelain`

**Файл:** `runner/git.go:179`

**Что не так:**
```go
line = strings.TrimSpace(line)
```

Формат `git status --porcelain` — фиксированный: `XY<space>PATH`, где X — статус в индексе, Y — статус в рабочем дереве. Пример:

- ` M file.go` — modified в рабочем дереве, не staged (первый символ — пробел)
- `M  file.go` — staged для commit
- `?? file.go` — untracked

`TrimSpace` удаляет ведущие пробелы. Строка ` M file.go` превращается в `M file.go`. После этого:
1. Фильтрация `??` и `!!` по-прежнему работает (у них нет ведущих пробелов).
2. Но `line[3:]` извлекает имя файла НЕВЕРНО: для ` M file.go` после TrimSpace получаем `M file.go`, и `line[3:]` = `ile.go` вместо `file.go`.
3. **Хуже:** для строк `A  newfile.go` (added + staged), после TrimSpace `line[3:]` = `ewfile.go`.

Это означает, что `DirtyFiles()` может возвращать усечённые имена файлов. Функцию используют для ПОДСЧЁТА (не для имён), поэтому поведение `commitOrphanedFixes` (которая проверяет `len(dirty) > 0`) не ломается. Но `PreFlightCheck` логирует `"working tree dirty (N files)"` — имена файлов в логах будут мусором.

**Реальный импакт:** Частичный. `len(dirty) > 0` корректен, но имена файлов повреждены. Если в будущем кто-то использует имена файлов из `DirtyFiles()` (например, для smart git add), получит ошибки. Сама логика skip/commit работает правильно, так как AutoCommit использует `git add -u` (по tracked файлам, не по именам из DirtyFiles).

**Как исправить:**
```go
// Не использовать TrimSpace — формат porcelain фиксированный.
// Вместо TrimSpace обрабатываем только trailing \r\n:
line = strings.TrimRight(line, "\r\n")
if line == "" {
    continue
}
```

---

### Дефект 2 — HIGH: Переопределение builtin `min` в Go 1.25

**Файл:** `runner/preflight.go:155-160`

**Что не так:**
```go
func min(a, b int) int {
    if a < b {
        return a
    }
    return b
}
```

Go 1.21+ имеет builtin `min()`. Проект использует Go 1.25 (go.mod). Определение собственной `min` — тень builtin-функции. Компилятор допускает это (пакетная функция имеет приоритет), но это:
1. Нарушает конвенцию проекта (code-quality-patterns: "Variable names must not shadow standard packages")
2. Создаёт путаницу — reader может думать, что вызывается builtin min
3. Может вызвать проблемы при будущей миграции

**Как исправить:**
Удалить функцию `min` из `preflight.go`. Единственный вызов на строке 151:
```go
log.Printf("INFO: reconcile: auto-marked done: %s (%s)", desc[:min(40, len(desc))], reason)
```
Builtin `min` Go 1.25 имеет точно такую же семантику для `int`.

---

### Дефект 3 — HIGH: Новые обязательные валидации вне скоупа бага

**Файл:** `config/config.go:241-249`

**Что не так:** Коммит 2 (findings chunking) добавил 3 новые валидации в начало `Validate()`:
```go
if c.ClaudeCommand == "" {
    return fmt.Errorf("config: validate: claude_command must not be empty")
}
if c.ModelExecute == "" {
    return fmt.Errorf("config: validate: model_execute must not be empty")
}
if c.ModelReview == "" {
    return fmt.Errorf("config: validate: model_review must not be empty")
}
```

Эти валидации **НЕ были в плане v3**. Они были ПЕРВЫМИ в функции Validate(), то есть могут сломать существующих пользователей, которые:
- Запускают `ralph plan` (не `ralph run`) — планирование может не требовать ClaudeCommand в конфиге
- Имеют конфиг без model_execute/model_review (используя defaults.yaml)

На практике defaults.yaml задаёт все 3 поля, поэтому при нормальном использовании проблем нет. Но тесты, которые создают `Config{}` с минимальными полями, теперь будут ломаться — и действительно, в git diff видно что тесты прошли, значит существующие тесты уже заполняли эти поля. Но это **расширение скоупа** — не связано с findings chunking.

Также добавлены валидации `ReviewLightMaxFiles` и `ReviewLightMaxLines` (строки 336-341) и `PlanReasoningGenerate/Review`, `PlanInterleaved + PlanContextBudget` — все вне скоупа плана.

**Как исправить:** Вынести все несвязанные с findings валидации в отдельный коммит. Или задокументировать как intentional scope expansion.

---

### Дефект 4 — MEDIUM: Подпись `commitOrphanedFixes` расходится с планом

**Файл:** `runner/runner.go:2072`

**Что не так:** План v3 определяет:
```go
func commitOrphanedFixes(ctx context.Context, git GitClient, dir, taskHash string, log *RunLogger)
```

Реализация:
```go
func commitOrphanedFixes(ctx context.Context, git GitClient, taskHash string, log *RunLogger)
```

Параметр `dir` удалён. Это правильное решение (ExecGitClient уже знает Dir, AutoCommit не нуждается в отдельном dir), но расхождение с планом нужно задокументировать.

**Как исправить:** Приемлемо — документировать в плане как conscious deviation. Реализация лучше плана.

---

### Дефект 5 — MEDIUM: `completedEpicsHash` хеширует только ключи

**Файл:** `cmd/ralph/plan.go:903-911`

**Что не так:**
```go
func completedEpicsHash(completed map[string]string) string {
    keys := make([]string, 0, len(completed))
    for k := range completed {
        keys = append(keys, k)
    }
    sort.Strings(keys)
    h := sha256.Sum256([]byte(strings.Join(keys, ",")))
    return hex.EncodeToString(h[:])[:12]
}
```

Хеш учитывает только **ключи** (epicID), но игнорирует **значения** (содержимое задач). Это означает:
- Если пользователь вручную отредактировал output задач завершённого эпика (изменил sprint-tasks-core.md)
- completedHash не изменится → cache hit → новые волны не перегенерируются

Впрочем, план v3 явно определяет: "completedEpicsHash: SHA-256 of sorted completed epic IDs joined by comma" — т.е. это **by design**. Cache invalidation работает по набору завершённых эпиков, а не по их содержимому. Содержимое эпиков покрыто через epicPlanHash (если epic-plan изменился, все волны перегенерируются).

**Как исправить:** Приемлемо as-is. Риск минимальный: ручное редактирование завершённых задач — экзотика.

---

### Дефект 6 — MEDIUM: Scope creep в коммите 2

**Файл:** `config/config.go`

**Что не так:** Коммит "feat: add findings chunking" добавляет:
- 11 новых Config-полей: `PlanStack`, `PlanValidationEnabled`, `PlanReasoningGenerate`, `PlanReasoningReview`, `PlanInterleaved`, `PlanContextBudget`, `PlanMetricsOutput`, `PlanKnowledgeBridgeEnabled`, `PlanNoInteractive`, `PlanMaxWaves`, `FindingsChunkSize`
- 8 новых валидаций (3 обязательных поля + 2 reasoning switches + PlanInterleaved/ContextBudget + 2 ReviewLight + FindingsChunkSize)
- Константы: `DefaultPlanValidationEnabled`, `DefaultPlanReasoningGenerate`, `DefaultPlanReasoningReview`, `DefaultPlanContextBudget`, `DefaultPlanMetricsOutput`, `DefaultPlanMaxRetries`, `DefaultFindingsChunkSize`
- Новые default-значения в `applyPlanDefaults`

Из всего этого к плану v3 (findings chunking) относятся только:
- `FindingsChunkSize` (поле + валидация + константа + default)

Остальные 10 полей + 7 валидаций — это незакоммиченные ранее изменения, которые попали в этот коммит. Это нарушает принцип "минимальный diff" из плана v3.

**Как исправить:** В идеале: разбить на 2 коммита (scope cleanup + findings chunking). На практике: уже в истории, задокументировать как batch commit.

---

### Дефект 7 — LOW: `LogOneline` переписан с другим форматом

**Файл:** `runner/git.go:217-240`

**Что не так:** Функция `LogOneline` переписана с `--oneline` на `--format=%h %B%x00`. Это **ломает семантику имени** — "oneline" подразумевает одну строку на коммит, а новый формат включает полное тело коммита (multi-line).

Изменение нужно для того чтобы `PreFlightCheck` находил маркеры `[task:hash]` в теле коммита (не только в subject line). Это правильное решение, но:
1. Имя `LogOneline` теперь misleading
2. Doc comment обновлён корректно, но имя функции/интерфейса не соответствует

**Как исправить:** LOW priority. Переименовать метод в `LogMessages` или `LogFull` было бы чище, но это breaking change для GitClient interface. Приемлемо оставить с обновлённым doc comment.

---

### Дефект 8 — LOW: Двойная очистка findings при filtered=0

**Файл:** `runner/runner.go:1627,1637`

**Что не так:**
1. Строка 1627: `writeFilteredFindings(rewritePath, rr.Findings)` — записывает пустой файл (findings=0)
2. Строка 1637: `ClearFindingsFile(r.Cfg.ProjectRoot)` — удаляет тот же файл

Это идемпотентно и безвредно, но расходует одну лишнюю файловую операцию.

**Как исправить:** Можно добавить `if len(rr.Findings) > 0` guard перед writeFilteredFindings. Не критично.

---

### Дефект 9 — LOW: Дублирование tracking в тестах

**Файл:** `runner/preflight_test.go:307-315`

**Что не так:** `commitTrackingGit` — wrapper для `mockLogOnelineGit` с отдельным `autoCommitCount`. Но `mockLogOnelineGit` уже имеет поле `autoCommitErr` и метод `AutoCommit`. `commitTrackingGit` переопределяет AutoCommit только для tracking, но при этом вызывает `c.mockLogOnelineGit.AutoCommit()` — оба уровня трекают вызовы несогласованно.

**Как исправить:** Добавить `autoCommitCount` прямо в `mockLogOnelineGit` (как уже сделано в MockGitClient). Удалить `commitTrackingGit`.

---

## Проверка по чеклисту плана

### Баг 1: DirtyFiles + PreFlightCheck + commitOrphanedFixes

| Пункт | Статус | Комментарий |
|-------|--------|-------------|
| DirtyFiles фильтрует `??` и `!!` | **PARTIAL** | Фильтрация работает, но TrimSpace ломает имена файлов (Дефект 1) |
| AutoCommit использует `git add -u` | **OK** | Строка 198 |
| PreFlightCheck: ошибка DirtyFiles → skip=false | **OK** | Строка 62-64 |
| commitOrphanedFixes перед ВСЕМИ SkipTask | **OK** | 6 мест: 442, 500, 511, 1385, 1638, 1744 |
| commitOrphanedFixes в clean review path | **OK** | Строка 1525-1529 (inline, не через helper) |
| commitOrphanedFixes при filtered=0 | **OK** | Строка 1638 |
| Все mock-реализации обновлены | **OK** | MockGitClient, nopGitClient, syncTestGitClient, mockLogOnelineGit |
| Тесты: dirty tracked, untracked only, error | **OK** | preflight_test.go: 3 новых теста |
| Тест: AutoCommit error | **MISSING** | Нет теста commitOrphanedFixes_AutoCommitError |

### Баг 2: Findings Chunking

| Пункт | Статус | Комментарий |
|-------|--------|-------------|
| ChunkFindings корректна (5/2→[2,2,1]) | **OK** | progressive.go:160-176, тест подтверждает |
| totalFindingsBeforeChunk ДО chunking | **OK** | Строка 1611: после filtering, до chunking |
| RecordFindingsCycle получает total, не chunk | **OK** | Строка 1680 |
| writeFilteredFindings ПОСЛЕ chunking | **OK** | Строка 1627 |
| FindingsChunkSize: default=0, validation | **OK** | defaults.yaml + Validate() |
| consecutiveNoCommit НЕ сбрасывается | **OK** | Нет вложенного цикла |
| Scope creep: 11 лишних Config-полей | **ISSUE** | Дефект 6 |

### Баг 3: Epic File Caching

| Пункт | Статус | Комментарий |
|-------|--------|-------------|
| Хеши детерминистичные (sort keys) | **OK** | sort.Strings в completedEpicsHash |
| loadCachedWaveTasks: непустота + task markers | **OK** | Строки 931-935 |
| Cache invalidation при изменении epic-plan | **OK** | epicPlanHash сравнивается |
| Cache invalidation при изменении completed | **OK** | completedEpicsHash сравнивается |
| SmartMergeStatus в makeRunnerFunc | **OK** | Строки 418-421 |
| EpicPlanHash и CompletedHash omitempty | **OK** | Строки 72-73 state.go |
| При cache miss — удаляются файлы текущей волны | **OK** | Строки 653-659 plan.go |
| Тесты: hash, cache hit/miss, idempotent | **OK** | ~20 тестов в plan_test.go |

### Общие проверки

| Пункт | Статус | Комментарий |
|-------|--------|-------------|
| Все тесты проходят | **OK** | `go test ./...` — все пакеты OK |
| Нет import cycle | **OK** | Компиляция проходит |
| Error wrapping `"pkg: op: %w"` | **OK** | Все новые fmt.Errorf соблюдают формат |
| Race conditions | **DOCUMENTED** | DirtyFiles→return window, приемлемый риск |
| commitOrphanedFixes может закоммитить мусор | **PARTIAL** | `git add -u` только tracked, но нет фильтрации по task-specific файлам |

---

## Общий вердикт

### Готово к продакшну с оговорками

**Дефект 1 (CRITICAL)** требует исправления перед production use:
- `TrimSpace` в `DirtyFiles` портит имена файлов. Сейчас это не ломает логику (проверяется `len(dirty) > 0`), но создаёт latent bug для будущего использования и генерирует мусорные логи.

**Дефект 2 (HIGH)** рекомендуется исправить:
- Переопределение builtin `min` — техдолг, Go 1.25 предоставляет builtin.

**Дефект 3 (HIGH)** рекомендуется вынести:
- Новые валидации `ClaudeCommand`, `ModelExecute`, `ModelReview` вне скоупа — при нештатной конфигурации могут вызвать неожиданные ошибки валидации.

**Остальные дефекты (MEDIUM/LOW)** — не блокируют выпуск, рекомендуется исправить в следующей итерации.

### Что сделано хорошо

1. **Все 7 путей потери dirty files покрыты** — commitOrphanedFixes вставлен в 6 SkipTask точек + inline autocommit в clean review
2. **Fail-safe в PreFlightCheck** — при ошибке DirtyFiles возвращает skip=false (лучше лишний execute чем потеря)
3. **Chunking корректен** — totalFindingsBeforeChunk гарантирует правильную hydra detection
4. **Cache двухфакторный** — epicPlanHash + completedEpicsHash предотвращает stale cache
5. **SmartMergeStatus идемпотентен** — тест подтверждает, crash recovery безопасен
6. **Backward compatible** — omitempty для новых полей EpicState
7. **Тесты обширные** — ~20 новых тестов для caching, ~6 для chunking, ~8 для dirty files

### Рекомендуемый порядок исправлений

1. `runner/git.go:179` — заменить `TrimSpace` на `TrimRight(line, "\r\n")` (5 мин)
2. `runner/preflight.go:155-160` — удалить `func min` (1 мин)
3. Вынести несвязанные Config-валидации в отдельный коммит или задокументировать (30 мин)
