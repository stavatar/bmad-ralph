# План исправления 3 багов Runner v3 (ФИНАЛЬНЫЙ)

Дата: 2026-03-15
Основа: план v2 + adversarial review + верификация v2

---

## Общие принципы

1. **Минимальный diff** — не рефакторить существующий код, добавлять поверх
2. **Best-effort не означает потерю данных** — при ошибках лучше лишний execute чем потеря правок
3. **Backward compatible** — новые поля с `omitempty`, старые state-файлы = cache miss

---

## Баг 1: Ральф не проверяет git status перед пропуском задачи

### Проблема

PreFlightCheck (`runner/preflight.go:31-61`) находит коммит с `[task:hash]` и нет файла findings — возвращает `skip=true`. Но если рабочая директория содержит незакоммиченные правки (executor сделал изменения, но не успел `git commit` из-за лимита turns), задача пропускается, а правки остаются на диске навсегда.

Дополнительно: при emergency gate "skip" (строки 1380-1387 и 1712-1718 в runner.go) задача помечается `[x]` через SkipTask, но orphaned правки на диске не коммитятся. PreFlightCheck для этой задачи больше не вызовется (уже `[x]`), правки потеряны.

### Решение

Три изменения:
1. Добавить метод `DirtyFiles` в интерфейс `GitClient` — возвращает список грязных tracked файлов (фильтрует untracked `??` и ignored `!!`)
2. В PreFlightCheck: после проверки findings, перед `return skip=true` — вызвать `DirtyFiles`. Если есть грязные файлы → `skip=false`. При ошибке DirtyFiles → тоже `skip=false` (безопаснее запустить лишний execute чем потерять правки)
3. Перед каждым вызовом SkipTask в emergency gate paths — проверить DirtyFiles. Если есть грязные файлы → auto-commit с маркером `[task:hash]`, потом SkipTask

### Что менять в коде

#### Файл: `runner/git.go`

**Интерфейс GitClient (строка 17-23):** Добавить метод:
```
DirtyFiles(ctx context.Context) ([]string, error)
```

**Новый метод ExecGitClient.DirtyFiles (после строки 193):**
- Вызывает `git status --porcelain`
- Парсит вывод: пропускает строки с префиксами `??` (untracked) и `!!` (ignored)
- Возвращает список имён грязных файлов из оставшихся строк
- При пустом выводе или только untracked — возвращает `nil, nil`
- При ошибке git — возвращает `nil, fmt.Errorf("runner: git dirty files: %w", err)`

**Новый метод ExecGitClient.AutoCommit (после DirtyFiles):**
- Вызывает `git add -u` и `git commit -m "[task:<hash>] orphaned review fixes"`
- Best-effort: при ошибке возвращает error, но не паникует
- Принимает `ctx context.Context, taskHash string`

#### Файл: `runner/preflight.go`

**Функция PreFlightCheck (строка 31-61):** После проверки findings (строка 58), перед `return true`:
```
// Новый блок: проверка dirty working tree
dirty, dirtyErr := git.DirtyFiles(ctx)
if dirtyErr != nil {
    log.Printf("WARN: pre-flight dirty check failed: %v", dirtyErr)
    return false, fmt.Sprintf("commit found, dirty check failed: %v", dirtyErr)
}
if len(dirty) > 0 {
    return false, fmt.Sprintf("commit found but working tree dirty (%d files)", len(dirty))
}
```

Ключевое отличие от плана v2: при `dirtyErr != nil` возвращаем `skip=false` (не `skip=true`). Философия: лучше запустить лишний execute, чем потерять правки. Это учитывает замечание из верификации v2 пункт 3.

#### Файл: `runner/runner.go`

**Новая вспомогательная функция `commitOrphanedFixes` (рядом с RecoverDirtyState, ~строка 2053):**
```go
// commitOrphanedFixes checks for dirty tracked files and auto-commits them
// with a [task:hash] marker before the task is skipped. Best-effort: errors
// are logged but do not prevent the skip.
func commitOrphanedFixes(ctx context.Context, git GitClient, dir, taskHash string, log *RunLogger) {
    dirty, err := git.DirtyFiles(ctx)
    if err != nil || len(dirty) == 0 {
        return
    }
    log.Info("auto-committing orphaned fixes before skip",
        "files", fmt.Sprintf("%d", len(dirty)),
        "task_hash", taskHash,
    )
    if acErr := git.AutoCommit(ctx, taskHash); acErr != nil {
        log.Warn("auto-commit orphaned fixes failed", "error", acErr.Error())
    }
}
```

**Emergency gate skip в execute exhausted (строки 1380-1387):**
Перед `SkipTask` (строка 1382), добавить вызов:
```go
commitOrphanedFixes(ctx, r.Git, r.Cfg.ProjectRoot, TaskHash(taskText), log)
```

**Emergency gate skip в review exhausted (строки 1712-1718):**
Перед `SkipTask` (строка 1714), добавить тот же вызов:
```go
commitOrphanedFixes(ctx, r.Git, r.Cfg.ProjectRoot, TaskHash(taskText), log)
```

**Budget skip paths (строки 442, 499, 509):**
Перед каждым `SkipTask` — тот же вызов `commitOrphanedFixes`. Это три места в `checkBudget` и `checkTaskBudget`.

**Filtered findings=0 SkipTask (строка ~1611):**
Когда progressive filtering отсекает все findings (severity ниже порога), задача помечается done через SkipTask на строке 1611. Executor мог оставить незакоммиченные правки. Перед `SkipTask` (строка 1611), добавить вызов:
```go
commitOrphanedFixes(ctx, r.Git, r.Cfg.ProjectRoot, TaskHash(taskText), log)
```

**Clean review path — autocommit dirty files (строки ~1519-1520 → break → ~1776):**
Когда review возвращает `Clean=true`, задача проходит к `completedTasks++` (строка 1776) через обычный flow (не через SkipTask). Но executor мог исправить findings и не закоммитить (max_turns). Dirty files останутся на диске, задача будет помечена done, правки потеряны.
Вставить после `break` на строке 1520 (в блок `if rr.Clean`), перед `break`:
```go
// Best-effort: commit orphaned fixes left by executor that ran out of turns.
if dirty, dErr := r.Git.DirtyFiles(ctx); dErr == nil && len(dirty) > 0 {
    log.Info("clean review with dirty files, auto-committing",
        "files", fmt.Sprintf("%d", len(dirty)),
    )
    _ = r.Git.AutoCommit(ctx, TaskHash(taskText))
}
```
Это вставляется ПЕРЕД `break` на строке 1520, ПОСЛЕ `ClearFindingsFile` на строке 1519.

#### Файл: `runner/git.go` — дополнение ExecGitClient

**Новый метод AutoCommit:**
```go
func (e *ExecGitClient) AutoCommit(ctx context.Context, taskHash string) error {
    addCmd := exec.CommandContext(ctx, "git", "add", "-u")
    addCmd.Dir = e.Dir
    if _, err := addCmd.Output(); err != nil {
        return fmt.Errorf("runner: git auto-commit: add: %w", err)
    }
    msg := fmt.Sprintf("[task:%s] orphaned review fixes", taskHash)
    commitCmd := exec.CommandContext(ctx, "git", "commit", "-m", msg)
    commitCmd.Dir = e.Dir
    if _, err := commitCmd.Output(); err != nil {
        return fmt.Errorf("runner: git auto-commit: commit: %w", err)
    }
    return nil
}
```

**Обновить интерфейс GitClient:**
```
AutoCommit(ctx context.Context, taskHash string) error
```

#### Файл: `internal/testutil/mock_git.go`

Добавить поля и методы:
```go
DirtyFilesResults  [][]string
DirtyFilesErrors   []error
DirtyFilesCount    int
AutoCommitErrors   []error
AutoCommitCount    int
```

Методы с sequence-based логикой (как HeadCommit): индекс по Count, beyond-length возвращает last element.

#### Файл: `runner/preflight_test.go` — mockLogOnelineGit

Добавить поля `dirtyFiles []string`, `dirtyErr error`, `autoCommitErr error`. Методы DirtyFiles и AutoCommit.

#### Файл: `runner/coverage_internal_test.go` — nopGitClient

Добавить:
```go
func (nopGitClient) DirtyFiles(_ context.Context) ([]string, error)         { return nil, nil }
func (nopGitClient) AutoCommit(_ context.Context, _ string) error           { return nil }
```

#### Файл: `runner/serena_sync_test.go` — syncTestGitClient

Добавить:
```go
func (g *syncTestGitClient) DirtyFiles(_ context.Context) ([]string, error) { return nil, nil }
func (g *syncTestGitClient) AutoCommit(_ context.Context, _ string) error   { return nil }
```

### Тесты

**Юнит-тесты ExecGitClient.DirtyFiles (`runner/git_test.go`):**
- `DirtyFiles_Clean` — чистый репо → nil, nil
- `DirtyFiles_ModifiedFile` — modified файл → ["file.go"], nil
- `DirtyFiles_StagedFile` — staged файл → ["file.go"], nil
- `DirtyFiles_UntrackedOnly` — только `??` файлы → nil, nil (отфильтрованы)
- `DirtyFiles_Mixed` — modified + untracked → только modified
- `DirtyFiles_IgnoredOnly` — только `!!` файлы → nil, nil

**Юнит-тесты PreFlightCheck (`runner/preflight_test.go`):**
- `CommitFound_Clean` — коммит найден + чисто → skip=true (регрессионный)
- `CommitFound_DirtyTracked` — коммит + dirty tracked → skip=false, reason содержит "dirty"
- `CommitFound_UntrackedOnly` — коммит + untracked only → skip=true
- `CommitFound_DirtyFilesError` — коммит + DirtyFiles ошибка → skip=false (не skip=true!), reason содержит "dirty check failed"
- `CommitFound_FindingsExist` — коммит + findings → skip=false (не затронут)

**Юнит-тесты commitOrphanedFixes (`runner/runner_test.go`):**
- `CommitOrphanedFixes_DirtyFiles` — dirty → AutoCommit вызван
- `CommitOrphanedFixes_Clean` — clean → AutoCommit НЕ вызван
- `CommitOrphanedFixes_DirtyFilesError` — DirtyFiles ошибка → AutoCommit НЕ вызван

**Integration-тесты clean review autocommit (`runner/runner_test.go`):**
- `CleanReview_DirtyFiles_AutoCommit` — review clean + dirty tracked → AutoCommit вызван, задача done
- `CleanReview_Clean_NoAutoCommit` — review clean + чисто → AutoCommit НЕ вызван, задача done

**Integration-тесты filtered=0 commitOrphanedFixes (`runner/runner_test.go`):**
- `FilteredToZero_DirtyFiles_AutoCommit` — все findings отфильтрованы + dirty → commitOrphanedFixes → AutoCommit вызван

**Mock_git тесты (`internal/testutil/mock_git_test.go`):**
- DirtyFiles sequence-based: корректные индексы, beyond-length
- AutoCommit sequence-based

### Учтённые замечания

| Источник | Пункт | Как учтён |
|----------|-------|-----------|
| Adversarial A1.1 | RecoverDirtyState — мёртвый код | НЕ трогаем, оставляем как есть |
| Adversarial A1.2 | Race condition | Документировано как known limitation |
| Adversarial A1.3 | Untracked false positives | DirtyFiles фильтрует `??` и `!!` |
| Adversarial B1.1 | DirtyFiles ошибка | skip=false (не skip=true как в v2). Безопаснее |
| Adversarial B1.4 | Параллельные ralph | Документировано: один ralph на проект |
| Верификация пункт 1 | Emergency gate skip теряет правки | commitOrphanedFixes перед каждым SkipTask |
| Верификация пункт 3 | DirtyFiles error → skip=false | Да, исправлено (отличие от v2) |
| Верификация v3 пробел 1 | SkipTask при filtered=0 (стр. 1611) | commitOrphanedFixes добавлен в 6-ю точку |
| Верификация v3 пробел 2 | Clean review path — dirty на диске | autocommit после clean review, перед break (стр. ~1519) |
| Верификация v3 пробел 3 | `git add -A` vs DirtyFiles `??` filter | AutoCommit заменён на `git add -u` (только tracked) |

### Оставшиеся риски

1. **Race condition** (A1.2): между DirtyFiles() и return может появиться файл. Экзотика, не решаем.
2. **AutoCommit при конфликтах**: `git add -u && git commit` может упасть если есть конфликты. Best-effort: логируем и продолжаем.
3. **Параллельные ralph**: один ralph на проект. Lockfile вне скоупа.

---

## Баг 2: Слишком много замечаний за раз (findings chunking)

### Проблема

При 5+ findings executor получает ВСЕ сразу, тратит 10 turns на исправление 1-2, остальные нетронуты. Review находит те же проблемы → hydra pattern → деньги потрачены впустую. Нужно выдавать findings порциями, чтобы executor мог сфокусироваться.

### Решение

Простая логика без рефакторинга execute loop: если findings > chunkSize, записать в review-findings.md только первые chunkSize findings. Оставшиеся review обнаружит заново при следующем цикле (они не были исправлены в коде). Это работает с существующим review cycle loop без вложенных циклов.

Ключевое отличие от v2: сохраняем `totalFindings` ДО chunking и используем его для метрик/hydra detection, а не `len(rr.Findings)` после перезаписи.

### Что менять в коде

#### Файл: `config/config.go`

**Структура Config (после строки 72, рядом с PlanMaxWaves):** Добавить поле:
```go
FindingsChunkSize int `yaml:"findings_chunk_size"`
```

**Константы (после строки 103):** Добавить:
```go
DefaultFindingsChunkSize = 0 // 0 = disabled, >=2 = chunk size
```

**Функция Validate (перед строкой 340 `return nil`):** Добавить:
```go
if c.FindingsChunkSize == 1 {
    return fmt.Errorf("config: validate: findings_chunk_size must be 0 (disabled) or >= 2, got 1")
}
if c.FindingsChunkSize < 0 {
    return fmt.Errorf("config: validate: findings_chunk_size must be >= 0, got %d", c.FindingsChunkSize)
}
```

#### Файл: `config/defaults.yaml`

Добавить строку:
```yaml
findings_chunk_size: 0
```

#### Файл: `runner/progressive.go`

**Новая функция ChunkFindings (после writeFilteredFindings, ~строка 169):**
```go
// ChunkFindings splits findings into chunks of at most chunkSize.
// Returns all findings in a single chunk when chunkSize <= 0 (disabled).
// Returns nil for empty input.
func ChunkFindings(findings []ReviewFinding, chunkSize int) [][]ReviewFinding {
    if len(findings) == 0 {
        return nil
    }
    if chunkSize <= 0 {
        return [][]ReviewFinding{findings}
    }
    var chunks [][]ReviewFinding
    for i := 0; i < len(findings); i += chunkSize {
        end := i + chunkSize
        if end > len(findings) {
            end = len(findings)
        }
        chunks = append(chunks, findings[i:end])
    }
    return chunks
}
```

#### Файл: `runner/runner.go`

**Область строк 1601-1617 (после filtering, перед severity logging):**

Текущий код:
```go
rr.Findings = truncated
// Если filtering reduced findings to zero → treat as clean (строки 1605-1616)
```

Новый код (вставляется ПОСЛЕ `rr.Findings = truncated` на строке 1601, ПЕРЕД проверкой `len(rr.Findings) == 0` на строке 1605):

```go
// Сохранить полное число findings ДО chunking (для метрик/hydra).
totalFindingsBeforeChunk := len(rr.Findings)

// Chunking: записать только первую порцию в review-findings.md.
// Оставшиеся findings будут переоткрыты следующим review (не исправлены в коде).
chunked := ChunkFindings(rr.Findings, r.Cfg.FindingsChunkSize)
if len(chunked) > 1 {
    log.Info("findings chunked",
        "total", fmt.Sprintf("%d", totalFindingsBeforeChunk),
        "chunk_size", fmt.Sprintf("%d", r.Cfg.FindingsChunkSize),
        "chunks", fmt.Sprintf("%d", len(chunked)),
    )
    rr.Findings = chunked[0]
}

// Всегда перезаписывать review-findings.md (возможно chunked) findings.
rewritePath := filepath.Join(r.Cfg.ProjectRoot, "review-findings.md")
if err := writeFilteredFindings(rewritePath, rr.Findings); err != nil {
    return fmt.Errorf("runner: write filtered findings: %w", err)
}
```

**Строка 1650 (RecordFindingsCycle):** Заменить:
```go
// БЫЛО:
findingsCount := len(rr.Findings)

// СТАЛО:
findingsCount := totalFindingsBeforeChunk
```

Это гарантирует что hydra detection видит РЕАЛЬНОЕ число findings (5, не 2), а не размер chunk.

**Строки 1619-1647 (severity logging):** Оставляем как есть — логирование severity breakdown работает на `rr.Findings` (chunk). Это намеренно: в лог пишем то, что реально уходит на execute. Полное число видно в строке "findings chunked" выше.

**Строки 1674-1682 (prevFindingsText):** Оставляем как есть — prevFindingsText строится из chunked findings. Следующий review получит контекст только о том, что было реально отправлено на execute. Это нормально: review проверяет КОД, а не файл findings.

**Существующий `if len(truncated) < beforeCount` блок (строки 1579-1600):** Убрать из него вызов `writeFilteredFindings` (строки 1590-1593) — теперь файл перезаписывается всегда (после chunking). Оставить только логирование.

### Тесты

**Юнит-тесты ChunkFindings (`runner/progressive_test.go`):**
- `ChunkFindings_Nil` — nil вход → nil
- `ChunkFindings_SingleLessThanChunk` — [a], chunkSize=2 → [[a]]
- `ChunkFindings_ExactChunkSize` — [a,b], chunkSize=2 → [[a,b]]
- `ChunkFindings_MultipleFull` — [a,b,c,d,e], chunkSize=2 → [[a,b],[c,d],[e]]
- `ChunkFindings_Disabled_Zero` — [a,b,c], chunkSize=0 → [[a,b,c]]
- `ChunkFindings_Disabled_Negative` — [a,b,c], chunkSize=-1 → [[a,b,c]]

**Юнит-тесты Config validation (`config/config_test.go`):**
- `FindingsChunkSize_Zero` — valid
- `FindingsChunkSize_Two` — valid
- `FindingsChunkSize_One` — error "must be 0 or >= 2"
- `FindingsChunkSize_Negative` — error "must be >= 0"

**Integration-тесты (`runner/runner_test.go`):**
- `Chunking_5Findings_ChunkSize2` — review-findings.md содержит 2 findings, не 5
- `Chunking_2Findings_ChunkSize2` — без разбивки, review-findings.md содержит 2
- `Chunking_Disabled` — FindingsChunkSize=0, review-findings.md содержит все
- `Chunking_HydraSeesTotal` — RecordFindingsCycle получает 5 (не 2) при chunkSize=2

### Учтённые замечания

| Источник | Пункт | Как учтён |
|----------|-------|-----------|
| Adversarial A2.1 | Рефакторинг 400 строк | НЕ рефакторим, chunking = 10 строк diff |
| Adversarial A2.2 | MaxTurns исчерпание | Нет вложенного цикла: каждая порция = обычный review cycle |
| Adversarial A2.3 | Взаимозависимые findings | Review обнаружит незакрытые findings заново |
| Adversarial A2.4 | consecutiveNoCommit сброс | НЕ сбрасываем (нет вложенного цикла) |
| Adversarial A2.5 | review-findings.md перезапись | Каждый review перезаписывает с нуля |
| Adversarial A2.6 | Budget check | Работает как раньше между review cycles |
| Adversarial A2.7 | Metrics/Hydra | Исправлено: totalFindingsBeforeChunk вместо len(rr.Findings) |
| Adversarial B2.4 | chunkSize=0 / chunkSize=1 | 0=disabled, 1=validation error |
| Верификация пункт 2 | Hydra видит chunkSize | Да, totalFindingsBeforeChunk решает проблему |

### Оставшиеся риски

1. **Взаимозависимые findings** (A2.3): механическая разбивка не учитывает семантику. Worst case: лишний review cycle. Приемлемо.
2. **Стоимость**: chunkSize=2 при 10 findings = 5 review cycles вместо 1. Каждый ~$0.10-0.30. Trade-off в пользу качества.
3. **writeFilteredFindings вызывается всегда**: идемпотентно, можно оптимизировать позже.

---

## Баг 3: Перегенерация задач при перезапуске interleaved

### Проблема

`runInterleaved` (`cmd/ralph/plan.go:635`) при каждом запуске вызывает `genWave()` для каждой волны, даже если файлы `epic-N-{id}.md` уже существуют от предыдущего запуска. При crash recovery это тратит $5-10 на Claude API для генерации идентичных задач. Также sprint-tasks.md перезаписывается полностью, теряя [x] статусы выполненных задач.

### Решение

Двухфакторный кеш: хеш epic-plan.md + хеш completedEpics. Если оба совпадают — загрузить epic файлы с диска вместо genWave. Дополнительно: SmartMergeStatus в makeRunnerFunc для сохранения [x] статусов.

### Что менять в коде

#### Файл: `plan/state.go`

**Структура EpicState (строки 16-24):** Добавить два поля:
```go
EpicPlanHash  string `json:"epic_plan_hash,omitempty"`
CompletedHash string `json:"completed_hash,omitempty"`
```

Поля с `omitempty` → backward compatible: старый state без этих полей загрузится с пустыми строками → cache miss → перегенерация.

#### Файл: `cmd/ralph/plan.go`

**Новые функции хеширования (после extractExportedSymbols, ~строка 852):**

```go
import (
    "crypto/sha256"
    "encoding/hex"
)

// epicPlanHash returns first 12 hex chars of SHA-256 of epic-plan content.
func epicPlanHash(data []byte) string {
    h := sha256.Sum256(data)
    return hex.EncodeToString(h[:])[:12]
}

// completedEpicsHash returns first 12 hex chars of SHA-256 of sorted
// completed epic IDs joined by comma.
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

**Новая функция loadCachedWaveTasks (рядом с хешированием):**

```go
// loadCachedWaveTasks checks if per-epic task files exist, are non-empty,
// and contain task markers. Returns (results, true) on full cache hit,
// (nil, false) on any miss.
func loadCachedWaveTasks(
    projectRoot, outputDir string,
    waveEpics []string,
    epicNumber map[string]int,
) (map[string]string, bool) {
    results := make(map[string]string, len(waveEpics))
    for _, epicID := range waveEpics {
        n := epicNumber[epicID]
        filename := fmt.Sprintf("epic-%d-%s.md", n, epicID)
        absPath := filepath.Join(projectRoot, outputDir, filename)
        data, err := os.ReadFile(absPath)
        if err != nil {
            return nil, false
        }
        content := string(data)
        if len(strings.TrimSpace(content)) == 0 {
            return nil, false // пустой файл (прерванная запись)
        }
        if !strings.Contains(content, "- [ ]") && !strings.Contains(content, "- [x]") {
            return nil, false // нет task markers (битый файл)
        }
        results[epicID] = content
    }
    return results, true
}
```

**Изменение runInterleaved — wave loop (строки 632-652):**

Заменить участок от "Генерация волны" до genWave:

```go
fmt.Fprintf(pw, "\n[wave-%d] === Генерация волны %d/%d (%d эпиков) ===\n",
    waveNum, waveNum, len(waves), len(waveEpics))

// Cache check: reuse existing epic files if epic-plan and completed epics unchanged.
currentPlanHash := epicPlanHash(epicPlanData)
currentCompletedHash := completedEpicsHash(completedEpics)

var results map[string]string
cacheHit := false

if existingState != nil &&
    existingState.EpicPlanHash == currentPlanHash &&
    existingState.CompletedHash == currentCompletedHash {
    cached, ok := loadCachedWaveTasks(cfg.ProjectRoot, opts.OutputDir, waveEpics, epicNumber)
    if ok {
        results = cached
        cacheHit = true
        fmt.Fprintf(pw, "[wave-%d] Кеш: задачи загружены из файлов (%d эпиков)\n",
            waveNum, len(results))
    }
}

if !cacheHit {
    // Cache miss: clean stale files for THIS wave only before regeneration.
    for _, epicID := range waveEpics {
        n := epicNumber[epicID]
        staleFile := filepath.Join(cfg.ProjectRoot, opts.OutputDir,
            fmt.Sprintf("epic-%d-%s.md", n, epicID))
        os.Remove(staleFile) // best-effort
    }

    var genErr error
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
    if genErr != nil {
        return fmt.Errorf("ralph: interleaved: wave %d: %w", waveNum, genErr)
    }
}
```

Первый запуск: `existingState == nil` → условие false → cacheHit=false → genWave. Nil dereference защищён.

**Изменение SaveState — добавить хеши (строки 620-630 и 717-727):**

В обоих местах создания state добавить поля:
```go
state := &plan.EpicState{
    Version:       1,
    Wave:          waveNum,
    Completed:     keysFromMap(completedEpics),
    Status:        "in-progress",
    WaveResults:   copyMap(waveResults),
    RunID:         runID,
    EpicPlanHash:  epicPlanHash(epicPlanData),         // НОВОЕ
    CompletedHash: completedEpicsHash(completedEpics), // НОВОЕ
}
```

**Изменение makeRunnerFunc (строки 412-421):**

```go
func makeRunnerFunc() RunnerFunc {
    return func(ctx context.Context, cfg *config.Config, tasksContent string) error {
        tasksPath := filepath.Join(cfg.ProjectRoot, "sprint-tasks.md")
        // Preserve [x] status from existing file on restart.
        existing, readErr := os.ReadFile(tasksPath)
        if readErr == nil && len(existing) > 0 {
            tasksContent = runner.SmartMergeStatus(string(existing), tasksContent)
        }
        if err := os.WriteFile(tasksPath, []byte(tasksContent), 0644); err != nil {
            return fmt.Errorf("ralph: interleaved: write tasks: %w", err)
        }
        _, err := runner.Run(ctx, cfg)
        return err
    }
}
```

SmartMergeStatus идемпотентен: двойной вызов (crash → restart) даёт тот же результат.

**Cleanup при cache miss:** Удаляем только файлы ТЕКУЩЕЙ волны, не все `epic-*-*.md`. Это избегает каскадной инвалидации (замечание из верификации v2).

### Тесты

**Юнит-тесты loadCachedWaveTasks (`cmd/ralph/plan_test.go`):**
- `CacheHit_AllFilesValid` — все файлы есть и содержат `- [ ]` → (results, true)
- `CacheMiss_MissingFile` — один файл отсутствует → (nil, false)
- `CacheMiss_EmptyFile` — один файл 0 байт → (nil, false)
- `CacheMiss_NoTaskMarkers` — файл без `- [ ]` и `- [x]` → (nil, false)
- `CacheHit_AllDone` — файл с только `- [x]` → (results, true)

**Юнит-тесты хеширования (`cmd/ralph/plan_test.go`):**
- `epicPlanHash_Deterministic` — один вход → один хеш
- `epicPlanHash_Different` — разный вход → разный хеш
- `completedEpicsHash_OrderIndependent` — `{a,b}` == `{b,a}` (сортировка внутри)
- `completedEpicsHash_EmptyMap` — стабильный хеш

**Юнит-тесты SmartMergeStatus (`runner/preflight_test.go`):**
- Уже существующие тесты + добавить:
- `SmartMergeStatus_Idempotent` — SmartMergeStatus(SmartMerge(old,new), new) == SmartMerge(old,new)

**Integration-тесты runInterleaved (`cmd/ralph/plan_test.go`):**
- `Interleaved_FirstRun` — genWave вызывается, state сохраняется с хешами
- `Interleaved_CacheHit` — файлы есть + хеши совпадают → genWave НЕ вызывается
- `Interleaved_CacheMiss_PlanChanged` — хеш epic-plan другой → genWave вызывается
- `Interleaved_CacheMiss_CompletedChanged` — хеш completed другой → genWave вызывается
- `Interleaved_MakeRunnerFunc_MergeStatus` — sprint-tasks.md с [x] → merge сохраняет

### Учтённые замечания

| Источник | Пункт | Как учтён |
|----------|-------|-----------|
| Adversarial A3.1 | Per-epic invalidation | Документировано как known limitation v1 ($5-10 не критично) |
| Adversarial A3.2 | Stale cache при изменении зависимостей | CompletedHash решает: другие completed → cache miss |
| Adversarial A3.3 | TaskHash коллизия | Оставляем 6 hex (breaking change для commit markers). Документировано |
| Adversarial A3.4 | Переименованная задача | Документировано. Fuzzy matching вне скоупа |
| Adversarial A3.5 | Пустой/битый epic файл | loadCachedWaveTasks: ReadFile + TrimSpace + task markers |
| Adversarial A3.6 | Первый запуск nil state | `existingState != nil` guard → genWave |
| Adversarial A3.7 | Мусорные файлы при смене нумерации | Cleanup только текущей волны (не каскадный) |
| Верификация | Каскадный cleanup | Исправлено: удаляем только файлы waveEpics, не glob |

### Оставшиеся риски

1. **Per-epic invalidation** (A3.1): изменение одной строки epic-plan.md инвалидирует ВСЕ волны. Приемлемо для v1.
2. **Переименованная задача** (A3.4): SmartMergeStatus по TaskHash. Перефразирование → новый хеш → задача open заново. Документировано.
3. **EpicState backward compatibility**: старый state → пустые хеши → cache miss. Корректно.

---

## Порядок реализации

```
Баг 1 (1-1.5 дня):
  1. DirtyFiles + AutoCommit в GitClient интерфейс + ExecGitClient
  2. Обновить 4 mock-структуры (mock_git.go, nopGitClient, mockLogOnelineGit, syncTestGitClient)
  3. Изменить PreFlightCheck (dirty check + error → skip=false)
  4. Добавить commitOrphanedFixes helper
  5. Вставить commitOrphanedFixes в 6 мест перед SkipTask (вкл. filtered=0 на стр. 1611)
  5a. Вставить autocommit dirty files в clean review path (стр. ~1519)
  6. Тесты (git_test.go, preflight_test.go, runner_test.go, mock_git_test.go)
  7. go build && go test ./...

Баг 2 (0.5-1 день):
  1. FindingsChunkSize в Config + defaults.yaml + Validate
  2. ChunkFindings в progressive.go
  3. Изменить findings handling в runner.go (~15 строк diff)
  4. Тесты (progressive_test.go, config_test.go, runner_test.go)
  5. go build && go test ./...

Баг 3 (1-2 дня):
  1. EpicPlanHash + CompletedHash в EpicState
  2. epicPlanHash + completedEpicsHash + loadCachedWaveTasks в plan.go
  3. Изменить wave loop в runInterleaved (cache check + cleanup)
  4. Изменить makeRunnerFunc (SmartMergeStatus)
  5. Добавить хеши в оба места SaveState
  6. Тесты (plan_test.go, preflight_test.go)
  7. go build && go test ./...
```

**Зависимости:**
- Баг 1 и Баг 2 независимы друг от друга
- Баг 3 независим от Багов 1 и 2
- Рекомендация: Баг 1 → Баг 2 → Баг 3 (по возрастанию сложности)

---

## Таблица пересечений файлов

| Файл | Баг 1 | Баг 2 | Баг 3 |
|------|:-----:|:-----:|:-----:|
| `runner/git.go` | **X** (DirtyFiles, AutoCommit, interface) | | |
| `runner/preflight.go` | **X** (dirty check) | | |
| `runner/runner.go` | **X** (commitOrphanedFixes, 7 вставок: 5 SkipTask + filtered=0 + clean review) | **X** (chunking, metrics fix) | |
| `runner/progressive.go` | | **X** (ChunkFindings) | |
| `config/config.go` | | **X** (FindingsChunkSize, Validate) | |
| `config/defaults.yaml` | | **X** (findings_chunk_size) | |
| `internal/testutil/mock_git.go` | **X** (DirtyFiles, AutoCommit) | | |
| `runner/coverage_internal_test.go` | **X** (nopGitClient) | | |
| `runner/preflight_test.go` | **X** (mockLogOnelineGit) | | |
| `runner/serena_sync_test.go` | **X** (syncTestGitClient) | | |
| `plan/state.go` | | | **X** (EpicPlanHash, CompletedHash) |
| `cmd/ralph/plan.go` | | | **X** (cache, hash, makeRunnerFunc) |

**Пересечение:** `runner/runner.go` затрагивается Багами 1 и 2. Баг 1 меняет emergency gate paths (строки 1380, 1714, 442, 499, 509), filtered=0 path (строка 1611), и clean review path (строка ~1519). Баг 2 меняет findings handling (строки 1601-1650). Область filtered=0 (строка 1611) близка к chunking (строка 1601), но не пересекается (commitOrphanedFixes вставляется ДО блока chunking). Конфликтов при мерже не ожидается.

---

## Оценка сложности

| Баг | Сложность | Строк diff (оценка) | Файлов | Тестов |
|-----|-----------|---------------------|--------|--------|
| 1: Dirty files + orphaned commits | Средняя | ~135 прод + ~180 тест | 6 прод + 5 тест | ~17 |
| 2: Findings chunking | Низкая | ~40 прод + ~60 тест | 3 прод + 3 тест | ~10 |
| 3: Wave cache | Средняя-Высокая | ~100 прод + ~120 тест | 2 прод + 2 тест | ~12 |
| **Итого** | | **~275 прод + ~360 тест** | **11 прод + 10 тест** | **~39** |

---

## Ожидаемый эффект

| Метрика | До | После |
|---------|-----|-------|
| Потерянные правки (Баг 1) | 2 задачи за волну | 0 (DirtyFiles + autocommit) |
| Review-execute cycles на 5 findings (Баг 2) | 3-4 (hydra) | 2-3 (focused) |
| Средняя стоимость задачи (Баг 2) | $2.88 | $2.00-2.50 |
| Hydra false positives (Баг 2) | Да (видит chunkSize) | Нет (видит totalFindings) |
| Повторная генерация задач (Баг 3) | $5-10 при каждом перезапуске | $0 (cache hit) |
| Потерянный прогресс [x] (Баг 3) | Все задачи заново | Сохранён через SmartMergeStatus |
