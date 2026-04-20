# Story 21.3: Runner epic scanner + conflict warning

Status: done

## Story

As a разработчик,
I want `ralph run` работал с двухфазным форматом (per-epic файлы),
So that задачи из per-epic файлов выполняются в волновом порядке.

## Acceptance Criteria

1. **Волновой порядок задач**: при формате "bmad" runner сканирует per-epic файлы в волновом порядке — задачи wave[0] эпиков идут первыми, затем wave[1]. Внутри волны — в порядке epic ID

2. **`--epics` фильтрация**: `ralph run --epics 1,3` загружает задачи ТОЛЬКО из epic-1 и epic-3. Остальные эпики игнорируются

3. **Conflict warning**: если существуют И `sprint-tasks.md` И `sprint-tasks/epic_plan.md` → предупреждение в stderr: `"warning: both sprint-tasks.md and sprint-tasks/ exist, using two-phase format"`. Используется двухфазный формат (приоритет)

4. **Backward compatibility**: если существует только `sprint-tasks.md` (старый формат) → runner работает как раньше, никаких предупреждений, никаких изменений в поведении

5. **Per-epic файлы парсятся через `ScanTasks`**: существующий `ScanTasks(content)` совместим с per-epic форматом (FR8). Контент нескольких файлов конкатенируется в волновом порядке

6. **Runner НЕ импортирует `plan/`**: направление зависимости сохраняется. `cmd/ralph/` вызывает `plan.DetectFormat()`, `plan.ParseEpicPlan()`, `plan.TopoWaves()` и передаёт результаты в runner

7. **Runner.TasksFile расширение**: для двухфазного формата runner получает либо конкатенированный контент (через новый field), либо список файлов в волновом порядке. `cmd/ralph/` отвечает за сборку

8. **Выполнение строго последовательное**: задачи из per-epic файлов выполняются последовательно, как в существующем flow. Параллельное выполнение = Growth feature

9. **`--epics` flag** добавлен в `runCmd` (cobra) как String. `normalizeEpicIDs` реиспользуется из `cmd/ralph/plan.go` (или выделяется в shared helper)

10. **Тесты**:
    - Волновой порядок: 3 эпика, 2 волны → задачи отсортированы wave[0] first
    - `--epics` фильтрация: 3 эпика, filter=[1,3] → только epic-1 и epic-3 задачи
    - Conflict warning: оба формата существуют → warning в stderr + bmad format selected
    - Single-only: только sprint-tasks.md → no warning, single format
    - Backward compat: существующие тесты runner не ломаются

11. **`go test ./cmd/ralph/... ./runner/... -count=1` проходит**

## Tasks / Subtasks

- [x] Task 1: Расширить Runner для поддержки multi-file task scanning (AC: #1, #5, #7, #8)
  - [x] Добавить field для ordered task files (`TaskFiles []string`)
  - [x] В Execute: если TaskFiles не пустой → конкатенировать content в порядке файлов → ScanTasks
  - [x] Fallback: если TaskFiles пустой → использовать TasksFile (backward compat)

- [x] Task 2: Реализовать conflict detection + format dispatch в `cmd/ralph/` (AC: #3, #4, #6)
  - [x] Перед запуском runner: `plan.DetectFormat(cfg.ProjectRoot)` → format
  - [x] Если format == "bmad" И `sprint-tasks.md` существует → warning в stderr
  - [x] Если format == "bmad" → build epic file list (Task 3), set `Runner.TaskFiles`
  - [x] Если format == "single" → использовать существующий `Runner.TasksFile`

- [x] Task 3: Реализовать сборку ordered file list в `cmd/ralph/` (AC: #1, #2, #6)
  - [x] Вызвать `plan.ParseEpicPlan(content)` → epicPlan
  - [x] Вызвать `plan.TopoWaves(epicPlan)` → waves ([][]string)
  - [x] Apply `--epics` filter (если задан)
  - [x] Для каждого epic в волновом порядке: построить путь `sprint-tasks/epic-{id}-{name}.md`
  - [x] `buildTaskFileList` pure function с filepath.Join

- [x] Task 4: Добавить `--epics` flag в `runCmd` (AC: #2, #9)
  - [x] `runCmd.Flags().String("epics", "", "Comma-separated epic IDs to run (e.g., 1,3,epic-5)")`
  - [x] Реиспользовать `normalizeEpicIDs` из `cmd/ralph/plan.go` (один пакет main)
  - [x] Передать нормализованные IDs в buildTaskFileList

- [x] Task 5: Написать тесты (AC: #10, #11)
  - [x] Runner multi-file scanning test (TaskFiles populated → ConcatTaskFiles_Concatenation)
  - [x] Runner fallback test (TaskFiles empty → ConcatTaskFiles_Fallback)
  - [x] Runner read error test (TaskFiles missing → ConcatTaskFiles_ReadError)
  - [x] Conflict detection tests (BothFormats, SingleOnly, BmadOnly)
  - [x] Wave ordering test (BuildTaskFileList_WaveOrdering)
  - [x] --epics filtering test (BuildTaskFileList_EpicsFilter, EmptyAfterFilter)
  - [x] --epics flag registration (RunCmd_EpicsFlag)
  - [x] Regression: existing runner and cmd/ralph tests pass unchanged

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** D4 (Runner extension), D8 (file output), P5.7 (format autodetect), P5.15 (NFR5), FR16, FR17, FR23, FR26
- **Файлы:** `runner/runner.go` (MOD), `cmd/ralph/main.go` (MOD — runCmd flags), `cmd/ralph/plan.go` (MOD — shared normalizeEpicIDs)
- **Ключевое ограничение:** runner НЕ импортирует `plan/` — dependency direction strictly top-down

### Dependency direction

```
cmd/ralph/
  ├── imports plan/     → DetectFormat, ParseEpicPlan, TopoWaves
  ├── imports runner/   → Runner, Execute
  └── orchestrates: plan/ results → runner/ inputs

runner/
  ├── imports config/   ✓
  ├── imports session/  ✓
  └── imports plan/     ✗ FORBIDDEN
```

`cmd/ralph/` — единственный пакет, который знает о обоих мирах. Он вызывает `plan.DetectFormat()`, `plan.ParseEpicPlan()`, `plan.TopoWaves()`, строит список файлов и передаёт runner через `Runner.TaskFiles`.

### Runner.TaskFiles design

Два варианта:
1. **`TaskFiles []string`** — список путей к per-epic файлам в волновом порядке. Runner конкатенирует content.
2. **`EpicTaskContent string`** — pre-concatenated content (cmd/ralph/ читает и склеивает).

Вариант 1 предпочтителен (SRP: runner знает только пути, cmd/ralph/ решает порядок).

### Conflict warning message

Точный текст: `"warning: both sprint-tasks.md and sprint-tasks/ exist, using two-phase format"`
Вывод в stderr через `fmt.Fprintf(os.Stderr, ...)`.
Проверка: `os.Stat(sprint-tasks.md)` + `plan.DetectFormat() == "bmad"`.

### Per-epic file naming

Per-epic файлы именуются по паттерну из epic_plan.md:
- `sprint-tasks/epic-1-config.md`
- `sprint-tasks/epic-2-auth.md`

Путь строится: `filepath.Join(cfg.PlanOutputDir, fmt.Sprintf("epic-%s-%s.md", epic.ID, epic.Name))` или через glob `epic-{id}-*.md`.

### ScanTasks compatibility (FR8)

Per-epic файлы используют тот же формат задач что и `sprint-tasks.md`:
- `- [ ] Task N: description` (open)
- `- [x] Task N: description` (done)
- `[GATE]` markers

`ScanTasks` работает с любым содержимым, содержащим эти маркеры. Конкатенация per-epic контента — корректный input для ScanTasks.

### normalizeEpicIDs reuse

`normalizeEpicIDs` из Story 21-2 определена в `cmd/ralph/plan.go`. Для `runCmd` в том же пакете — доступна напрямую (один пакет `main`).

### Prerequisites

- Story 21-1: `plan.DetectFormat(baseDir string) string`
- Story 21-2: CLI flags + mode dispatch (normalizeEpicIDs)
- Story 17-3: `plan.ParseEpicPlan(content []byte) (*EpicPlan, error)`
- Story 17-4: `plan.TopoWaves(plan *EpicPlan) ([][]string, error)`

### References

- [Source: docs/epics-plan-improvement.md#Story 5.3] — полные AC
- [Source: docs/architecture-plan-improvement.md#D4] — Runner extension decision
- [Source: docs/architecture-plan-improvement.md#5.7] — Format autodetect + conflict warning
- [Source: docs/architecture-plan-improvement.md#5.10] — --epics filtering
