# Story 20.1: EpicSummary + BuildEpicSummaries

Status: done

## Story

As a разработчик,
I want собрать summary-метрики из всех per-epic файлов,
So that Review #2 получает компактный обзор без полных файлов.

## Acceptance Criteria

1. **`EpicSummary` struct** в `plan/review2.go` (NEW):
   - `EpicID string` — epic ID
   - `TaskCount int` — количество задач
   - `FRsCovered []string` — FR покрытые этим эпиком
   - `FileCount int` — количество уникальных файлов
   - `Sample []string` — выборка первых задач (заголовки)

2. **`BuildEpicSummaries(outputDir string, plan *EpicPlan) ([]EpicSummary, error)`**

3. **Подсчёт задач**: по заголовкам `## Task` в Markdown per-epic файла

4. **FRsCovered**: извлекаются из `source:` строк (regex `FR-?\d+`)

5. **FileCount**: уникальные файлы из всех задач (парсинг file list в задачах)

6. **Sample size**: `min(5, taskCount/3)` задач:
   - per-epic файл с 8 задачами → `min(5, 8/3)` = 2 первые задачи
   - per-epic файл с 30 задачами → `min(5, 30/3)` = 5 задач (cap)
   - per-epic файл с 3 задачами → `min(5, 3/3)` = 1 задача

7. **Ошибка чтения per-epic файла** → возвращается ошибка (НЕ skip — пропущенный эпик = неполный Review #2)

8. **Per-epic filename**: `epic-{N}-{name}.md` (convention из Story 19-3)

9. **Тесты в `plan/review2_test.go`** (NEW):
   - Happy path: 2 per-epic файла с known content → correct TaskCount, FRsCovered, FileCount, Sample
   - Sample cap: 30 tasks → Sample length = 5
   - Sample minimum: 3 tasks → Sample length = 1
   - Missing file: per-epic файл отсутствует → error (not skip)
   - Empty file: per-epic файл пуст → TaskCount = 0, Sample = nil

10. **`go test ./plan/... -count=1` проходит**

## Tasks / Subtasks

- [x] Task 1: Определить `EpicSummary` struct (AC: #1)
  - [x] В `plan/review2.go` (NEW)
  - [x] Doc comments для каждого поля

- [x] Task 2: Реализовать `BuildEpicSummaries` (AC: #2-#8)
  - [x] Iterate `plan.Epics` → build filename → `os.ReadFile`
  - [x] Parse tasks: count `## Task` headings
  - [x] Parse FRsCovered: regex `FR-?\d+` в `source:` строках
  - [x] Parse FileCount: extract unique file paths from tasks
  - [x] Build Sample: first `min(5, taskCount/3)` task headings
  - [x] Error on missing file: `fmt.Errorf("plan: build summaries: %s: %w", epicID, err)`

- [x] Task 3: Написать тесты `plan/review2_test.go` (AC: #9, #10)
  - [x] Create temp dir with mock per-epic files
  - [x] Table-driven for sample size variants
  - [x] Missing file error test
  - [x] Verify ALL EpicSummary fields (not just counts)

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** D5 (EpicSummary), P5.5 (summary building)
- **FR14:** summary-метрики, не полные файлы (Review #2 получает ~2-5K вместо ~50-100K)
- **Файл:** `plan/review2.go` (NEW) — shared с Story 20-2 (RunReview2)

### Парсинг per-epic файла

Per-epic файлы совместимы с sprint-tasks.md (FR8). Формат задачи:

```markdown
## Task 3: Implement config parsing
- [ ] Subtask A
  source: docs/prd.md#FR27
  files: config/config.go, config/config_test.go
```

Парсинг:
- `## Task` headings → TaskCount, Sample
- `source:` строки → regex `FR-?\d+` → FRsCovered (deduplicated)
- `files:` строки → split by `,` → FileCount (deduplicated across all tasks)

### Sample size formula

`min(5, taskCount/3)` — масштабируется с размером эпика, избегает Lost in the Middle для Review #2. Integer division: `taskCount/3` = 2 для 8, 10 для 30, 1 для 3.

### Pure parsing — no LLM

BuildEpicSummaries — чистый Go-парсинг Markdown. Не вызывает session.Execute. Может быть протестирован без mock session.

### Prerequisites

- Story 17-3: `EpicPlan`, `Epic` types
- Story 19-3: per-epic filename convention (`epic-{N}-{name}.md`)

### References

- [Source: docs/epics-plan-improvement.md#Story 4.1] — полные AC
- [Source: docs/architecture-plan-improvement.md#5.5] — EpicSummary сборка
- [Source: docs/architecture-plan-improvement.md#Decision 5] — Review #2 summary-based
