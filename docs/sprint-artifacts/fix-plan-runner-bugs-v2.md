# План исправления 3 багов Runner v2 (с учётом adversarial review)

Дата: 2026-03-15
Порядок: Баг 1 -> Баг 2 -> Баг 3 (Баг 1 меняет интерфейс, Баг 3 независим)

---

## Ключевые решения из adversarial review

### Решение по RecoverDirtyState

**Статус:** RecoverDirtyState определена в `runner/runner.go:2041`, имеет тесты (`runner_test.go:20`), но **НЕ вызывается** в продакшн-коде. Это мёртвый код.

**Решение: НЕ трогать.** RecoverDirtyState была намеренно убрана из execute flow
(вероятно, при рефакторинге — HealthCheck уже проверяет dirty state на строке 1976,
и если дерево dirty, execute просто не запускается). Восстановление вызова сейчас
потребовало бы анализа всех edge cases с interrupted sessions. Вместо этого мы
решаем проблему на уровне PreFlightCheck: если коммит есть но дерево dirty ->
не пропускать задачу, а дать execute разобраться.

### Решение по рефакторингу execute loop

**Решение: НЕ рефакторить 400-строчный execute loop.**

Chunking реализуется как обёртка ПОВЕРХ существующего review outcome handling
(строки 1565-1617 в runner.go). Вместо записи всех findings в review-findings.md
одной порцией, записываем первую порцию (chunk), запускаем один review cycle,
затем записываем следующую. Если execute на порцию не сделал коммит -> прерываем
chunking и переходим к финальному review.

Изменения затрагивают **только** область после review (строки 1565-1617),
без извлечения методов и без передачи 15+ переменных.

### Решение по кешу

**Хешировать:** хеш epic-plan.md + хеш списка completedEpics (отсортированные ID через запятую).

Не привязываемся к runID (слишком грубо: каждый новый запуск = cache miss).
Не привязываемся к codeContext (слишком дорого хешировать, часто меняется).

Если epic-plan.md не изменился И список completedEpics тот же ->
файлы epic-N-{id}.md для этой волны валидны. Иначе перегенерация.

Дополнительно: пустой файл (0 байт) = cache miss. Файл без `- [ ]` = cache miss.

---

## Баг 1: Ральф не проверяет git status перед пропуском задачи

### Суть проблемы

PreFlightCheck (runner/preflight.go:31-61) проверяет: коммит с [task:hash] найден + нет findings
-> skip=true. Но если рабочая директория dirty (executor начал правки но не закоммитил),
задача пропускается, а правки теряются при следующем execute.

### Что менять

#### 1. `runner/git.go` -- добавить метод DirtyFiles в интерфейс GitClient

```go
type GitClient interface {
    HealthCheck(ctx context.Context) error
    HeadCommit(ctx context.Context) (string, error)
    RestoreClean(ctx context.Context) error
    DiffStats(ctx context.Context, before, after string) (*DiffStats, error)
    LogOneline(ctx context.Context, n int) ([]string, error)
    DirtyFiles(ctx context.Context) ([]string, error)  // НОВЫЙ
}
```

Реализация в ExecGitClient:

```go
// DirtyFiles returns a list of modified/staged files (tracked only).
// Untracked files (??) and ignored files (!!) are excluded.
// Returns nil if working tree is clean. Errors are returned as-is.
func (e *ExecGitClient) DirtyFiles(ctx context.Context) ([]string, error) {
    cmd := exec.CommandContext(ctx, "git", "status", "--porcelain")
    cmd.Dir = e.Dir
    output, err := cmd.Output()
    if err != nil {
        return nil, fmt.Errorf("runner: git dirty files: %w", err)
    }
    raw := strings.TrimSpace(string(output))
    if raw == "" {
        return nil, nil
    }
    var dirty []string
    for _, line := range strings.Split(raw, "\n") {
        if len(line) < 3 {
            continue
        }
        // Фильтруем untracked (??) и ignored (!!) файлы
        prefix := line[:2]
        if prefix == "??" || prefix == "!!" {
            continue
        }
        dirty = append(dirty, strings.TrimSpace(line[3:]))
    }
    if len(dirty) == 0 {
        return nil, nil
    }
    return dirty, nil
}
```

**Ключевой момент из adversarial review A1.3:** `git status --porcelain` показывает `??` строки
для untracked файлов. Если пользователь создал notes.txt — это НЕ dirty в нашем контексте.
Фильтруем: оставляем только tracked modified/staged файлы (первые 2 символа НЕ `??` и НЕ `!!`).

#### 2. `runner/preflight.go` -- изменить PreFlightCheck

Добавить проверку dirty ПОСЛЕ проверки findings, ПЕРЕД return skip=true:

```go
func PreFlightCheck(ctx context.Context, git GitClient, taskText, projectRoot string) (skip bool, reason string) {
    hash := TaskHash(taskText)
    marker := fmt.Sprintf("[task:%s]", hash)

    lines, err := git.LogOneline(ctx, 20)
    if err != nil {
        log.Printf("WARN: pre-flight git log failed: %v", err)
        return false, "git log error, proceeding"
    }

    found := false
    for _, line := range lines {
        if strings.Contains(line, marker) {
            found = true
            break
        }
    }

    if !found {
        return false, fmt.Sprintf("no matching commit for %s", marker)
    }

    // Commit found -- check for pending review findings
    findingsPath := filepath.Join(projectRoot, "review-findings.md")
    info, err := os.Stat(findingsPath)
    if err == nil && info.Size() > 0 {
        return false, fmt.Sprintf("commit found but findings exist (%s)", findingsPath)
    }

    // НОВОЕ: Commit found, no findings -- check for dirty working tree (tracked files only).
    // Best-effort: DirtyFiles error -> log warning, treat as clean (preserve existing behavior).
    dirty, dirtyErr := git.DirtyFiles(ctx)
    if dirtyErr != nil {
        log.Printf("WARN: pre-flight dirty check failed: %v", dirtyErr)
        // Ошибка DirtyFiles -> best-effort, не ломаем контракт PreFlightCheck
        return true, fmt.Sprintf("commit found, dirty check failed (%s)", marker)
    }
    if len(dirty) > 0 {
        return false, fmt.Sprintf("commit found but working tree dirty (%d files)", len(dirty))
    }

    return true, fmt.Sprintf("commit found, no findings (%s)", marker)
}
```

**Решение из adversarial review B1.1:** При ошибке DirtyFiles -> логируем WARN,
возвращаем skip=true (best-effort, как было раньше). Не превращаем PreFlightCheck
из best-effort в blocking.

#### 3. Обновить ВСЕ mock-реализации GitClient

Добавить метод `DirtyFiles` в 4 структуры:

| Файл | Структура | Реализация |
|------|-----------|------------|
| `internal/testutil/mock_git.go` | `MockGitClient` | Полная: `DirtyFilesResults [][]string`, `DirtyFilesErrors []error`, `DirtyFilesCount int` с sequence-based логикой |
| `runner/coverage_internal_test.go` | `nopGitClient` | `func (nopGitClient) DirtyFiles(_ context.Context) ([]string, error) { return nil, nil }` |
| `runner/preflight_test.go` | `mockLogOnelineGit` | Добавить поля `dirtyFiles []string` и `dirtyErr error`, метод возвращает их |
| `runner/serena_sync_test.go` | `syncTestGitClient` | `func (g *syncTestGitClient) DirtyFiles(_ context.Context) ([]string, error) { return nil, nil }` |

#### 4. НЕ менять RecoverDirtyState

Мёртвый код. Не трогаем. См. обоснование выше.

### Тесты

**Юнит-тесты ExecGitClient.DirtyFiles (`runner/git_test.go`):**
- Чистый репо -> nil, nil
- Modified файл -> ["file.go"], nil
- Staged файл -> ["file.go"], nil
- Untracked файл (`??`) -> nil, nil (отфильтрован)
- Смесь: modified + untracked -> только modified
- Ignored файл (`!!`) -> nil, nil

**Юнит-тесты PreFlightCheck (`runner/preflight_test.go`):**
- Коммит найден + чисто -> skip=true (как раньше)
- Коммит найден + dirty tracked файлы -> skip=false, reason содержит "dirty"
- Коммит найден + untracked only -> skip=true (untracked не считаются dirty)
- Коммит найден + DirtyFiles ошибка -> skip=true (best-effort), reason содержит "dirty check failed"
- Коммит найден + findings exist -> skip=false (existing behavior, не затронут)

**Mock_git тесты (`internal/testutil/mock_git_test.go`):**
- DirtyFiles sequence-based: beyond-length behavior
- DirtyFiles error path

### Подводные камни (оставшиеся)

1. **Race condition (A1.2):** Между DirtyFiles() и return skip=true внешний процесс может создать файл. Документировано как known limitation. Не решаем.
2. **Параллельные ralph (B1.4):** Документировано: один ralph на проект.
3. **.gitignore десинхронизация (A1.4):** Редкий case. Файлы, которые были tracked и теперь в .gitignore, покажутся как dirty. Приемлемо: false negative лучше чем потеря правок.

---

## Баг 2: Порционные замечания (findings chunking)

### Суть проблемы

При 5+ findings executor получает все сразу, тратит 10 turns на исправление 1-2, остальные
остаются нетронутыми. Review находит те же проблемы -> hydra pattern -> деньги потрачены.

### Архитектура: chunking как обёртка, не рефакторинг

Ключевое место: `runner/runner.go` строки 1565-1617 (после review, перед следующим cycle).
Сейчас:
1. Review вернул findings
2. FilterBySeverity + TruncateFindings
3. writeFilteredFindings -> review-findings.md (ВСЕ оставшиеся findings)
4. Продолжить review cycle -> execute прочитает все findings

Новая логика:
1. Review вернул findings
2. FilterBySeverity + TruncateFindings
3. **ChunkFindings** -> разбить на порции по FindingsChunkSize
4. Записать **первую порцию** в review-findings.md
5. Продолжить review cycle (execute исправит первую порцию)
6. Если execute сделал коммит -> при следующем review, оставшиеся порции будут обработаны
   естественно: review увидит неисправленные findings и вернёт их снова.

**ВАЖНО: мы НЕ создаём вложенный цикл по порциям.**

Простая логика: если findings > chunkSize -> записать только первые chunkSize findings.
Остальные findings Claude увидит при СЛЕДУЮЩЕМ review (т.к. они не были исправлены).
Это естественно работает с существующим review cycle loop.

### Что менять

#### 1. `config/config.go` -- новое поле FindingsChunkSize

```go
FindingsChunkSize int `yaml:"findings_chunk_size"` // default: 0 (disabled)
```

Добавить константу:
```go
const DefaultFindingsChunkSize = 0 // 0 = disabled (all findings in one batch), >=2 = chunk size
```

Добавить в `applyPlanDefaults` (или отдельную функцию `applyRunnerDefaults`):
```go
// FindingsChunkSize=0 means disabled (default) -- no changes needed
```

Добавить валидацию в `Validate()`:
```go
if c.FindingsChunkSize == 1 {
    return fmt.Errorf("config: validate: findings_chunk_size must be 0 (disabled) or >= 2, got 1")
}
if c.FindingsChunkSize < 0 {
    return fmt.Errorf("config: validate: findings_chunk_size must be >= 0, got %d", c.FindingsChunkSize)
}
```

#### 2. `config/defaults.yaml` -- добавить дефолт

```yaml
findings_chunk_size: 0
```

#### 3. `runner/progressive.go` -- функция ChunkFindings

```go
// ChunkFindings splits findings into chunks of at most chunkSize.
// Returns all findings in a single chunk when chunkSize <= 0 (disabled).
// Returns empty slice for empty input. Panics on chunkSize == 1 (invalid, caught by config validation).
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

#### 4. `runner/runner.go` -- изменить обработку findings после review (строки ~1565-1617)

Текущий код (строки 1589-1601) пишет ВСЕ truncated findings в review-findings.md.
Заменяем на: записать только первый chunk.

**Изменение в области строк 1589-1601:**

```go
// БЫЛО:
if len(truncated) < beforeCount {
    // ... logging ...
    rewritePath := filepath.Join(r.Cfg.ProjectRoot, "review-findings.md")
    if err := writeFilteredFindings(rewritePath, truncated); err != nil {
        return fmt.Errorf("runner: write filtered findings: %w", err)
    }
    // ... logging ...
}
rr.Findings = truncated

// СТАЛО:
if len(truncated) < beforeCount {
    // ... logging (без изменений) ...
}
rr.Findings = truncated

// Chunking: if findings_chunk_size > 0, write only the first chunk.
// Remaining findings will be rediscovered by the NEXT review cycle
// (they were not fixed, so review will report them again).
chunked := ChunkFindings(rr.Findings, r.Cfg.FindingsChunkSize)
if len(chunked) > 1 {
    log.Info("findings chunked",
        "total", fmt.Sprintf("%d", len(rr.Findings)),
        "chunk_size", fmt.Sprintf("%d", r.Cfg.FindingsChunkSize),
        "chunks", fmt.Sprintf("%d", len(chunked)),
    )
    rr.Findings = chunked[0] // use only first chunk
}

// Rewrite review-findings.md with the (possibly chunked) findings.
rewritePath := filepath.Join(r.Cfg.ProjectRoot, "review-findings.md")
if err := writeFilteredFindings(rewritePath, rr.Findings); err != nil {
    return fmt.Errorf("runner: write filtered findings: %w", err)
}
```

**ВАЖНО из adversarial review:**

- **A2.4: consecutiveNoCommit НЕ сбрасывается.** Мы не создаём вложенный цикл по порциям,
  поэтому consecutiveNoCommit работает как раньше -- растёт непрерывно через review cycles.
  Stuck detection не сломан.

- **A2.2: MaxTurns не исчерпывается.** Каждая порция -- это обычный review cycle. Если
  executor не сделал коммит на 2 findings, он получит retry как обычно. Если exhausted ->
  emergency gate как обычно. Нет риска "3 порции по 10 turns".

- **A2.3: Взаимозависимые findings.** При записи первого chunk оставшиеся findings
  не теряются -- review обнаружит их заново. Если fixing chunk 1 автоматически исправляет
  что-то из chunk 2, review это увидит и не вернёт исправленные findings.

- **A2.7: Metrics.** RecordFindingsCycle вызывается ОДИН раз за review (строка 1652),
  с полным числом findings (до chunking). Chunking не влияет на метрики.

- **A2.5: review-findings.md перезаписывается.** Каждый review полностью перезаписывает
  файл. Chunking пишет первый chunk. Следующий review пишет свои findings с нуля.
  Нет накопления.

- **A2.6: Budget check.** Работает как раньше -- между review cycles проверяется бюджет.
  Если бюджет исчерпан после обработки chunk 1, задача будет skipped. Оставшиеся findings
  не будут обработаны. Это корректное поведение.

### Тесты

**Юнит-тесты ChunkFindings (`runner/progressive_test.go`):**
- `ChunkFindings(nil, 2)` -> nil
- `ChunkFindings([]f{a}, 2)` -> [[a]] (одна порция, один элемент)
- `ChunkFindings([]f{a,b}, 2)` -> [[a,b]] (одна порция, точно chunkSize)
- `ChunkFindings([]f{a,b,c,d,e}, 2)` -> [[a,b],[c,d],[e]] (3 порции)
- `ChunkFindings([]f{a,b,c}, 0)` -> [[a,b,c]] (disabled)
- `ChunkFindings([]f{a,b,c}, -1)` -> [[a,b,c]] (disabled, negative treated as 0)

**Юнит-тесты Config validation (`config/config_test.go`):**
- FindingsChunkSize=0 -> valid
- FindingsChunkSize=2 -> valid
- FindingsChunkSize=1 -> error "must be 0 or >= 2"
- FindingsChunkSize=-1 -> error "must be >= 0"

**Integration-тесты (`runner/runner_test.go`):**
- Review returns 5 findings + FindingsChunkSize=2 -> review-findings.md содержит только 2 findings
- Review returns 2 findings + FindingsChunkSize=2 -> review-findings.md содержит 2 findings (без разбивки)
- Review returns 5 findings + FindingsChunkSize=0 -> review-findings.md содержит 5 findings (disabled)
- consecutiveNoCommit растёт через review cycles (регрессионный тест, A2.4)

### Подводные камни (оставшиеся)

1. **Взаимозависимые findings (A2.3):** Механическая разбивка не учитывает семантику.
   Но: review обнаружит незакрытые findings заново. Worst case: лишний review cycle.
2. **chunkSize=2 при 10 findings:** 5 review cycles вместо 1. Каждый стоит $0.10-0.30.
   Суммарно +$0.50-1.50, но executor лучше фокусируется. Trade-off в пользу качества.
3. **writeFilteredFindings вызывается всегда** (даже когда chunking не нужен). Это
   идемпотентно: если findings == truncated, файл перезаписывается тем же контентом.
   Можно оптимизировать позже (сравнить counts), но не критично.

---

## Баг 3: Не перегенерировать задачи при перезапуске interleaved

### Суть проблемы

`runInterleaved` (cmd/ralph/plan.go) при каждом запуске вызывает `genWave()` для каждой волны,
даже если файлы epic-N-{id}.md уже существуют от предыдущего запуска. Это тратит $5-10
на Claude API для генерации тех же задач. При crash recovery нужно использовать кеш.

### Что менять

#### 1. `plan/state.go` -- добавить поле EpicPlanHash в EpicState

```go
type EpicState struct {
    Version         int               `json:"version"`
    CurrentEpic     string            `json:"current_epic"`
    Wave            int               `json:"wave"`
    Completed       []string          `json:"completed"`
    Status          string            `json:"status"`
    WaveResults     map[string]string `json:"wave_results,omitempty"`
    RunID           string            `json:"run_id,omitempty"`
    EpicPlanHash    string            `json:"epic_plan_hash,omitempty"`    // НОВОЕ
    CompletedHash   string            `json:"completed_hash,omitempty"`   // НОВОЕ
}
```

- `EpicPlanHash`: SHA-256 (первые 12 hex символов) от содержимого epic-plan.md
- `CompletedHash`: SHA-256 (первые 12 hex символов) от sorted join completedEpics

#### 2. `cmd/ralph/plan.go` -- функция loadCachedWaveTasks

Новая функция, вызывается ПЕРЕД genWave():

```go
// loadCachedWaveTasks checks if per-epic task files exist and are valid for this wave.
// Returns (map[epicID]content, true) if all files exist, non-empty, and contain task markers.
// Returns (nil, false) on any miss (missing file, empty file, no task markers).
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
            return nil, false // файл отсутствует -> cache miss
        }
        content := string(data)
        if len(strings.TrimSpace(content)) == 0 {
            return nil, false // пустой файл -> cache miss (A3.5)
        }
        if !strings.Contains(content, "- [ ]") && !strings.Contains(content, "- [x]") {
            return nil, false // нет задач -> битый файл -> cache miss (A3.5)
        }
        results[epicID] = content
    }
    return results, true
}
```

**Решение из adversarial review A3.5:** Пустой файл (прерванная запись) = cache miss.
Файл без task markers = cache miss. Не полагаемся на os.Stat -- читаем и валидируем.

#### 3. `cmd/ralph/plan.go` -- функции хеширования

```go
// epicPlanHash returns first 12 hex chars of SHA-256 of epic-plan content.
func epicPlanHash(data []byte) string {
    h := sha256.Sum256(data)
    return hex.EncodeToString(h[:])[:12]
}

// completedEpicsHash returns first 12 hex chars of SHA-256 of sorted completed epic IDs.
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

#### 4. `cmd/ralph/plan.go` -- изменить runInterleaved (wave loop, строки 605-666)

Заменить участок между "Генерация волны" (строка 632) и genWave вызовом (строка 635):

```go
// БЫЛО:
fmt.Fprintf(pw, "\n[wave-%d] === Генерация волны %d/%d (%d эпиков) ===\n",
    waveNum, waveNum, len(waves), len(waveEpics))

results, _, genErr := genWave(ctx, cfg, plan.WaveOpts{...})

// СТАЛО:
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
        fmt.Fprintf(pw, "[wave-%d] Кеш: задачи загружены из файлов (%d эпиков)\n", waveNum, len(results))
    }
}

if !cacheHit {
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

#### 5. `cmd/ralph/plan.go` -- сохранять хеши в state (строки 620-630 и 717-727)

Добавить поля EpicPlanHash и CompletedHash при создании state:

```go
state := &plan.EpicState{
    Version:       1,
    Wave:          waveNum,
    Completed:     keysFromMap(completedEpics),
    Status:        "in-progress",
    WaveResults:   copyMap(waveResults),
    RunID:         runID,
    EpicPlanHash:  epicPlanHash(epicPlanData),       // НОВОЕ
    CompletedHash: completedEpicsHash(completedEpics), // НОВОЕ
}
```

(В обоих местах: перед волной строка ~620 и после волны строка ~717)

#### 6. `cmd/ralph/plan.go` -- SmartMergeStatus в makeRunnerFunc

Текущий makeRunnerFunc (строки 412-421) перезаписывает sprint-tasks.md полностью.
Добавить merge статусов:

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

**Решение из adversarial review A3.2:** Кеш привязан к completedEpicsHash, а не только
к epic-plan.md. Если волна 1 дала другие результаты и completedEpics изменился ->
completedHash другой -> cache miss для волны 2 -> перегенерация. Это решает проблему
stale cache при изменённых зависимостях.

**Решение из adversarial review A3.3 (hash collision):** TaskHash использует 6 hex символов.
SmartMergeStatus работает на уровне TaskHash. Для 100 задач риск коллизии ~0.03%.
Увеличение до 8 символов (16^8 = 4.3B) снижает до ~0.0001%. Но это breaking change
для существующих commit markers [task:6hex]. Оставляем 6 символов. Документируем.

**Решение из adversarial review A3.6 (первый запуск):** Если existingState == nil
(os.ErrNotExist), то `existingState.EpicPlanHash == currentPlanHash` не выполняется
(nil dereference guard), cacheHit=false -> генерация. Корректно.

### Тесты

**Юнит-тесты loadCachedWaveTasks (`cmd/ralph/plan_test.go`):**
- Все файлы есть и валидны -> (results, true)
- Один файл отсутствует -> (nil, false)
- Один файл пустой (0 байт) -> (nil, false) (A3.5)
- Один файл без task markers -> (nil, false) (A3.5)
- Файл с только `- [x]` (все done) -> (results, true) (валидный)

**Юнит-тесты epicPlanHash, completedEpicsHash:**
- Детерминистичность: один и тот же вход -> один и тот же хеш
- Разный вход -> разный хеш
- completedEpicsHash: порядок ключей не важен (сортировка внутри)
- Пустой map -> стабильный хеш

**Юнит-тесты SmartMergeStatus (`runner/preflight_test.go`):**
- Уже есть. Но добавить:
- Пустой oldContent -> newContent без изменений (existing test)
- oldContent с `[x]` + newContent с `[ ]` того же хеша -> `[x]` сохранён
- Двойной merge (idempotency): SmartMergeStatus(SmartMergeStatus(old, new), new) == SmartMergeStatus(old, new)

**Integration-тесты runInterleaved (`cmd/ralph/plan_test.go`):**
- Первый запуск: genWave вызывается, state сохраняется с хешами
- Второй запуск (resume): файлы есть + хеши совпадают -> genWave НЕ вызывается
- Второй запуск (epic-plan изменён): хеш не совпадает -> genWave вызывается
- Второй запуск (completedEpics изменился): хеш не совпадает -> genWave вызывается
- makeRunnerFunc: sprint-tasks.md с [x] -> merge сохраняет статус

### Подводные камни (оставшиеся)

1. **A3.1 (granular invalidation):** Изменение одной строки в epic-plan.md инвалидирует
   ВСЕ волны. Per-epic section hashing значительно сложнее (требует парсинг секций).
   Приемлемо для v1: перегенерация всех волн стоит $5-10, не критично.

2. **A3.4 (переименованная задача):** SmartMergeStatus работает по TaskHash от описания.
   Если описание перефразировано -> хеш другой -> задача снова open. Документируем.

3. **A3.7 (мусорные файлы):** Если нумерация эпиков изменилась (DAG changed),
   старые epic-*.md остаются. Добавить cleanup при cache miss:
   ```go
   if !cacheHit {
       // Clean up stale epic files before regeneration.
       pattern := filepath.Join(cfg.ProjectRoot, opts.OutputDir, "epic-*-*.md")
       stale, _ := filepath.Glob(pattern)
       for _, f := range stale {
           os.Remove(f)
       }
   }
   ```
   Это безопасно: мы перегенерируем все файлы заново.

4. **EpicState backward compatibility:** Новые поля `EpicPlanHash` и `CompletedHash`
   имеют `omitempty`. Старый state file без этих полей -> пустые строки -> cache miss ->
   перегенерация. Корректное fallback поведение.

---

## Порядок реализации

```
Баг 1 (0.5-1 день):
  1. Добавить DirtyFiles в GitClient интерфейс + ExecGitClient
  2. Обновить 4 mock-структуры
  3. Изменить PreFlightCheck
  4. Написать тесты
  5. Проверить: go build, go test ./...

Баг 2 (0.5-1 день):
  1. Добавить FindingsChunkSize в Config + defaults.yaml + Validate
  2. Написать ChunkFindings в progressive.go
  3. Изменить findings handling в runner.go (5-10 строк diff)
  4. Написать тесты
  5. Проверить: go build, go test ./...

Баг 3 (1-2 дня):
  1. Добавить EpicPlanHash/CompletedHash в EpicState
  2. Написать loadCachedWaveTasks, epicPlanHash, completedEpicsHash
  3. Изменить wave loop в runInterleaved
  4. Изменить makeRunnerFunc (SmartMergeStatus)
  5. Написать тесты (больше всего тестов тут)
  6. Проверить: go build, go test ./...
```

Баг 3 параллелен с Багами 1-2 (нет зависимости).
Баг 2 технически независим от Бага 1, но Баг 1 простой -> делаем первым.

## Оценка рисков после учёта adversarial review

| Баг | Риск (до review) | Риск (после v2) | Почему снизился |
|-----|-------------------|-----------------|-----------------|
| 1 | Средний | Низкий | Убрали RecoverDirtyState, фильтруем untracked, best-effort на ошибки |
| 2 | Высокий | Низкий | Отказались от рефакторинга 400 строк, chunking = 5 строк в review outcome |
| 3 | Средний | Средний | Добавили completedHash, валидацию пустых файлов. Но edge cases с per-epic invalidation остаются |

## Ожидаемый эффект

| Метрика | До | После |
|---------|-----|-------|
| Orphaned fixes (Баг 1) | 2 задачи за волну | 0 |
| Review-execute cycles на 5 findings (Баг 2) | 3-4 (hydra) | 2-3 (focused) |
| Средняя стоимость задачи (Баг 2) | $2.88 | $2.00-2.50 |
| Повторная генерация задач (Баг 3) | $5-10 при каждом перезапуске | $0 (cache hit) |
| Потерянный прогресс [x] (Баг 3) | Все задачи заново | Сохранён через SmartMergeStatus |
