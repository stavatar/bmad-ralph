# План исправления 3 багов Runner — детальный

Дата: 2026-03-15
Порядок: Баг 1 → Баг 2 → Баг 3 (баг 1 меняет интерфейс, остальные зависят)

---

## Баг 1: Ральф не проверяет git status перед пропуском задачи

### Что менять

**1. `runner/git.go` — добавить метод DirtyFiles в интерфейс GitClient**

```go
type GitClient interface {
    // ... существующие методы ...
    DirtyFiles(ctx context.Context) ([]string, error)  // НОВЫЙ
}
```

Реализация в ExecGitClient — обёртка над `git status --porcelain`. Возвращает список изменённых файлов или nil если рабочая директория чистая.

**2. `runner/preflight.go` — изменить PreFlightCheck**

Сейчас (строка 31-61): коммит найден + нет findings → skip=true.

Добавить перед return skip=true:
```go
dirty, err := git.DirtyFiles(ctx)
if len(dirty) > 0 {
    return false, "commit found but working tree dirty"
}
```

**3. `runner/runner.go` — изменить RecoverDirtyState**

Сейчас (строка 2041): грязная директория → `git checkout -- .` (откатить всё).

Добавить проверку: если последний коммит содержит `[task:...]` → НЕ откатывать. Это значит правки от ревью-фикса, их нужно сохранить.

```go
lines, _ := git.LogOneline(ctx, 1)
if strings.Contains(lines[0], "[task:") {
    return false, nil // не откатываем — это полезные правки
}
```

**4. Обновить все mock-реализации GitClient (~5 структур)**

Добавить метод `DirtyFiles` во все моки: MockGitClient, mockLogOnelineGit, nopGitClient, syncTestGitClient и др.

### Тесты
- PreFlightCheck: коммит есть + dirty files → skip=false
- PreFlightCheck: коммит есть + чисто → skip=true (как раньше)
- RecoverDirtyState: dirty + task-коммит → не откатываем
- RecoverDirtyState: dirty + обычный коммит → откатываем (как раньше)
- ExecGitClient.DirtyFiles: чистый репо → nil, изменённые файлы → список

### Подводные камни
- Изменение интерфейса GitClient ломает все моки — нужно обновить ~5 структур
- Race condition между проверкой dirty и execute — не критично, best-effort

---

## Баг 2: Порционные замечания (findings chunking)

### Что менять

**1. `config/config.go` + `config/defaults.yaml` — новое поле FindingsChunkSize**

```go
FindingsChunkSize int `yaml:"findings_chunk_size"` // default: 2
```

**2. `runner/progressive.go` — функция ChunkFindings**

```go
func ChunkFindings(findings []ReviewFinding, chunkSize int) [][]ReviewFinding
```

Разбивает список замечаний на порции. 5 замечаний с chunkSize=2 → [[0,1], [2,3], [4]].

**3. `runner/runner.go` — цикл по порциям внутри review loop**

Самое сложное изменение. Сейчас после review с findings → один execute получает все findings.

Новая логика:
```
review → 5 findings → разбить на порции [2, 2, 1]
  → записать порцию 1 в review-findings.md → execute → коммит
  → записать порцию 2 в review-findings.md → execute → коммит
  → записать порцию 3 в review-findings.md → execute → коммит
→ следующий review (суммарный diff) → чисто или новые замечания
```

Для этого нужно извлечь execute retry logic в отдельный метод `runExecutePhase()` (~400 строк кода), чтобы вызывать его в цикле по порциям.

### Тесты
- ChunkFindings: 5 findings/chunk=2 → 3 порции
- ChunkFindings: 2 findings/chunk=2 → 1 порция (без разбивки)
- Config: FindingsChunkSize default=2
- Integration: review 4 findings + chunkSize=2 → 2 execute вызова перед финальным review

### Подводные камни
- Рефакторинг execute loop (400 строк) — рискованная операция
- Метрики, budget check, similarity detection — должны работать для каждой порции
- consecutiveNoCommit — правильно сбрасывать между порциями
- review-findings.md — очистить перед финальным review

---

## Баг 3: Не перегенерировать задачи при перезапуске interleaved

### Что менять

**1. `cmd/ralph/plan.go` — функция loadCachedWaveTasks**

Перед вызовом GenerateWave проверить: все файлы `epic-N-{id}.md` существуют?

```go
func loadCachedWaveTasks(projectRoot, outputDir string, waveEpics []string, epicNumber map[string]int) (map[string]string, bool)
```

Если все файлы есть — вернуть содержимое, пропустить генерацию.

**2. `cmd/ralph/plan.go` — инвалидация кеша по хешу epic-plan.md**

Хеш epic-plan.md сохраняется в EpicState. При перезапуске: если хеш изменился → перегенерировать (пользователь обновил требования).

**3. `plan/state.go` — поле EpicPlanHash в EpicState**

```go
EpicPlanHash string `json:"epic_plan_hash,omitempty"`
```

**4. `cmd/ralph/plan.go` — SmartMergeStatus в makeRunnerFunc**

Сейчас sprint-tasks.md перезаписывается при каждом запуске. Нужно сохранять статусы [x] из существующего файла:

```go
existing, _ := os.ReadFile(tasksPath)
if len(existing) > 0 {
    tasksContent = runner.SmartMergeStatus(string(existing), tasksContent)
}
```

### Тесты
- loadCachedWaveTasks: все файлы есть → cache hit
- loadCachedWaveTasks: один файл отсутствует → cache miss
- Integration: создать epic файлы → runInterleaved → genWave НЕ вызывается
- Cache invalidation: изменить epic-plan.md → genWave вызывается

### Подводные камни
- TopoSort должен быть детерминистичным (нумерация эпиков стабильна)
- При первом запуске EpicPlanHash пустой → всегда генерировать
- SmartMergeStatus работает с `- [ ]` строками, не зависит от разделителей `---`

---

## Порядок реализации

```
Баг 1 (1 день) — меняет GitClient интерфейс
    ↓
Баг 2 (2-3 дня) — использует новый GitClient, рефакторит execute loop
    ↓
Баг 3 (2-3 дня) — независимый, можно параллельно с Баг 2
```

## Ожидаемый эффект

| Метрика | До | После |
|---------|-----|-------|
| Эффективность бюджета | 56% | 80-85% |
| Stuck задачи за волну | 2/4 | 0-1/4 |
| Orphaned fixes | 2 задачи | 0 |
| Средняя стоимость задачи | $2.88 | $1.50-2.00 |
