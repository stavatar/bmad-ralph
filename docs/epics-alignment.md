# bmad-ralph — Epic Breakdown (Alignment)

**Author:** Степан
**Date:** 2026-03-11
**PRD:** [prd-alignment.md](./prd-alignment.md)
**Architecture:** [architecture-alignment.md](./architecture-alignment.md)

---

## Overview

Декомпозиция 37 FR из PRD Alignment на эпики и stories. Архитектура уже определила 9 технических stories с файлами и dependencies — здесь они сгруппированы в 3 user-value эпика по user journeys из PRD.

| Epic | Название | User Value | Arch Stories | FR |
|------|----------|-----------|-------------|-----|
| 1 | Foundation | Базовые компоненты для plan и run | 1, 2, 3 | FR1, FR11-17 |
| 2 | Two-Phase Planning | `ralph plan` автопереключение при >50 FR | 5, 6, 7 | FR2-10, FR18-20 |
| 3 | Wave Execution & Housekeeping | `ralph run --epics` + docs sync | 4, 8, 9 | FR21-37 |

**Ключевые решения:**
- Epic State (Story 4) → Epic 3, не Epic 2 — state используется orchestrator'ом, не pool'ом
- Housekeeping (Story 9) → последняя story Epic 3 — слишком мелкий для отдельного эпика
- FR3/FR4 (backward compat) — regression tests в Story 7, не отдельные stories

---

## Functional Requirements Inventory

| FR | Описание | Epic |
|----|----------|------|
| FR1 | Scan входных документов, regex подсчёт FR | 1 |
| FR2 | Auto-режим: >50 FR → двухфазный | 2 |
| FR3 | Auto ≤50 FR → однофазный (regression test в Story 7) | 2 |
| FR4 | bmad/single без изменений (regression test в Story 7) | 2 |
| FR5 | Phase 1 — генерация epic_plan.md | 2 |
| FR6 | Phase 1 prompt с YAML инструкциями | 2 |
| FR7 | Phase 2 — параллельные per-epic сессии | 2 |
| FR8 | Phase 2 per-epic prompt с контекстом | 2 |
| FR9 | Каждая Phase 2 → sprint-tasks-{epic-id}.md | 2 |
| FR10 | Review-сессия для Phase 2 результатов | 2 |
| FR11 | epic_plan.md: YAML frontmatter с DAG | 1 |
| FR12 | epic_plan.md: shared_files (informational) | 1 |
| FR13 | Парсинг YAML frontmatter из epic_plan.md | 1 |
| FR14 | Kahn's algorithm — топосорт DAG | 1 |
| FR15 | Результат: волны эпиков | 1 |
| FR16 | Обнаружение циклов → ошибка | 1 |
| FR17 | Эпики без зависимостей → одна волна | 1 |
| FR18 | Worker pool: до 3 параллельных сессий | 2 |
| FR19 | Pool: агрегация результатов и ошибок | 2 |
| FR20 | Pool: отмена через context | 2 |
| FR21 | `ralph run --epics` — волновое выполнение | 3 |
| FR22 | --epics в `ralph run --help` | 3 |
| FR23 | --epics: parse epic_plan + Kahn's | 3 |
| FR24 | Последовательное выполнение в волнах | 3 |
| FR25 | Копирование sprint-tasks-{epic}.md → sprint-tasks.md | 3 |
| FR26 | Копирование sprint-tasks.md обратно с [x] | 3 |
| FR27 | runner.Run() per-epic без модификации | 3 |
| FR28 | --epics без epic_plan → ExitInputError | 3 |
| FR29 | Пропуск завершённых эпиков | 3 |
| FR30 | --epics + --non-interactive совместимость | 3 |
| FR31 | Метрики per-epic через RunID | 3 |
| FR32 | epic-state.json через writeAtomic | 3 |
| FR33 | Recovery: продолжение с текущего эпика | 3 |
| FR34 | Recovery: восстановление sprint-tasks.md | 3 |
| FR35 | Fallback при corrupted state | 3 |
| FR36 | Cleanup review-findings.md | 3 |
| FR37 | Обновление CLAUDE.md | 3 |

---

## FR Coverage Map

_Полная матрица покрытия — см. [FR Coverage Matrix](#fr-coverage-matrix) в конце документа._

---

## Epic 1: Foundation

**User Value:** Базовые компоненты (DAG, counter, parser) — фундамент для двухфазного планирования и волнового выполнения.
**Arch Stories:** 1, 2, 3
**FR Coverage:** FR1, FR11-17
**Dependencies:** нет (первый эпик, stories 1.1 и 1.2 параллелизуемые)

**Dependency structure:**
```
1.1 DAG & TopoSort ──┐
                      ├──→ 1.3 Epic Plan Parser
1.2 FR Counter ───────┘ (independent)
```

---

### Story 1.1: DAG & TopoSort

Как система, я хочу иметь структуру DAG и алгоритм Kahn's для топологической сортировки, чтобы определять волновой порядок выполнения эпиков.

**Файлы:** `plan/dag.go`, `plan/dag_test.go`
**FR:** FR14 (Kahn's), FR15 (волны), FR16 (циклы), FR17 (без зависимостей → одна волна)

**Acceptance Criteria:**

**Given** `plan/dag.go` содержит:
```go
type DAG struct {
    Nodes     []string
    DependsOn map[string][]string // epicID → []prerequisite IDs
}

func TopoSort(dag DAG) ([][]string, error)
```

**AC-1:** `TopoSort` на линейном DAG (A→B→C) возвращает `[[A], [B], [C]]` (FR15)

**AC-2:** `TopoSort` на diamond DAG (A→B, A→C, B→D, C→D) возвращает `[[A], [B,C], [D]]` — B,C в одной волне (FR17)

**AC-3:** `TopoSort` на DAG с циклом (A→B→C→A) возвращает `ErrCycleDetected` (FR16)

**AC-4:** `TopoSort` с self-loop (A→A) возвращает `ErrCycleDetected` (FR16)

**AC-5:** `TopoSort` на пустом DAG возвращает `[][]string{}`, nil

**AC-6:** `TopoSort` с unknown dependency (A→X, X не в Nodes) возвращает `ErrUnknownDependency`

**AC-7:** `TopoSort` с isolated nodes (нет зависимостей) группирует все в волну 1 (FR17)

**AC-8:** `TopoSort` с duplicate dependencies дедуплицирует silently

**And** sentinel errors определены в `dag.go`:
```go
var ErrCycleDetected    = errors.New("cycle detected in epic dependency graph")
var ErrUnknownDependency = errors.New("epic depends on unknown epic id")
```

**And** error wrapping: `fmt.Errorf("plan: toposort: %w", err)`

**And** `dag_test.go` содержит table-driven тест `TestTopoSort_Scenarios` с 8 сценариями выше

**And** `go test -race ./plan/... -count=1` проходит

**Technical Notes:**
- AD-6: DependsOn (не Edges) — natural mapping из YAML depends_on
- Reverse pass для in-degree внутри TopoSort(), не в структуре данных
- ~30 строк Go (Kahn's algorithm)
- Enforcement #1: error wrapping `"plan: toposort: ..."`

**Prerequisites:** —

---

### Story 1.2: FR Counter

Как система, я хочу подсчитывать функциональные требования во входных документах, чтобы автоматически определять режим планирования (однофазный vs двухфазный).

**Файлы:** `plan/count.go`, `plan/count_test.go`
**FR:** FR1

**Acceptance Criteria:**

**Given** `plan/count.go` содержит:
```go
var frPattern = regexp.MustCompile(`(?mi)^[\s\-*]*FR[-.]?\d+`)

func CountFRs(content []byte) int {
    return len(frPattern.FindAll(content, -1))
}
```

**AC-1:** `CountFRs` на документе с `FR1`, `FR2`, `FR.3` возвращает 3

**AC-2:** `CountFRs` на документе с `INFRASTRUCTURE` (содержит "FR") возвращает 0 — `^` anchor не матчит внутри слов

**AC-3:** `CountFRs` на документе с `- FR1`, `* FR2`, `  FR3` (разные list markers) возвращает 3

**AC-4:** `CountFRs` на пустом `[]byte{}` возвращает 0

**AC-5:** `CountFRs` на документе с `FR-1`, `FR.2` (разные разделители) возвращает 2

**And** `regexp.MustCompile` в package scope (project convention)

**And** `count_test.go` содержит table-driven тест `TestCountFRs_Scenarios` с 5+ сценариями

**And** `go test -race ./plan/... -count=1` проходит

**Technical Notes:**
- AD-11: pure function, zero I/O
- Вызывается в `plan.Run()` на объединённом содержимом всех inputs при mode == "auto"
- Константа `FRThreshold = 50` определяется в Story 2.3 (plan flow)

**Prerequisites:** —

---

### Story 1.3: Epic Plan Parser

Как система, я хочу парсить YAML frontmatter из `epic_plan.md`, чтобы извлекать DAG зависимостей эпиков для топосорта и per-epic промптов.

**Файлы:** `plan/epic.go`, `plan/epic_test.go`, `plan/testdata/epic_plan.yaml`
**FR:** FR11 (YAML frontmatter), FR12 (shared_files), FR13 (парсинг)

**Acceptance Criteria:**

**Given** `plan/epic.go` содержит:
```go
type EpicPlan struct {
    Epics []EpicEntry `yaml:"epics"`
}

type EpicEntry struct {
    ID          string   `yaml:"id"`
    Title       string   `yaml:"title"`
    DependsOn   []string `yaml:"depends_on"`
    SharedFiles []string `yaml:"shared_files"`
}

func ParseEpicPlan(content []byte) (*EpicPlan, DAG, error)
```

**AC-1:** `ParseEpicPlan` на валидном YAML возвращает `EpicPlan` со всеми полями и корректный `DAG` (FR13)

**AC-2:** `ParseEpicPlan` извлекает `shared_files` как informational поля (FR12)

**AC-3:** `ParseEpicPlan` на YAML с duplicate epic IDs возвращает `ErrDuplicateEpicID`

**AC-4:** `ParseEpicPlan` на YAML с невалидным epic ID (содержит uppercase/spaces) возвращает `ErrInvalidEpicID`

**AC-5:** Epic ID validation: regex `[a-z0-9-]+`

**AC-6:** `ParseEpicPlan` на пустом/невалидном YAML возвращает ошибку с prefix `"plan: parse:"`

**AC-7:** yaml.v3 #395 guard: `map[string]any` probe перед struct unmarshal

**And** sentinel errors в `epic.go`:
```go
var ErrInvalidEpicID  = errors.New("invalid epic id format")
var ErrDuplicateEpicID = errors.New("duplicate epic id")
```

**And** `DAG.Nodes` = все epic IDs в порядке YAML, `DAG.DependsOn` = extracted из `depends_on`

**And** golden fixture `plan/testdata/epic_plan.yaml` с 3 эпиками (auth-system → user-api → admin-panel)

**And** `epic_test.go` содержит: happy path, duplicate ID, invalid ID, empty YAML, malformed YAML

**And** `go test -race ./plan/... -count=1` проходит

**Technical Notes:**
- AD-7: YAML schema с depends_on как список ID
- Enforcement #6: yaml.v3 #395 guard при struct unmarshal
- Enforcement #8: validate `[a-z0-9-]+`, unique, error on violation
- Error wrapping: `"plan: parse: ..."`

**Prerequisites:** Story 1.1 (DAG struct)

---

## Epic 2: Two-Phase Planning

**User Value:** Разработчик запускает `ralph plan` на крупном PRD (>50 FR). Система автоматически переключается на двухфазный режим: Phase 1 генерирует epic_plan.md, Phase 2 запускает параллельные Claude-сессии per-epic через worker pool. Результат — набор `sprint-tasks-{epic-id}.md` файлов.
**Arch Stories:** 5, 6, 7
**FR Coverage:** FR2-10, FR18-20
**Dependencies:** Epic 1 (DAG, Counter, Parser)

**Dependency structure:**
```
Epic 1 complete ──→ 2.1 Worker Pool (independent)
                 ──→ 2.2 Phase 1/2 Prompts (independent)
                 ──→ 2.3 Two-Phase Plan Flow (depends on 2.1, 2.2)
```

---

### Story 2.1: Worker Pool

Как система, я хочу запускать параллельные Claude-сессии через worker pool, чтобы генерировать per-epic task файлы одновременно и сократить время Phase 2.

**Файлы:** `plan/pool.go`, `plan/pool_test.go`
**FR:** FR18 (до 3 параллельных), FR19 (агрегация результатов), FR20 (cancel через context)

**Acceptance Criteria:**

**Given** `plan/pool.go` содержит:
```go
type SessionFunc func(ctx context.Context, epicID string, prompt string) ([]byte, error)

type EpicTask struct {
    ID         string
    Prompt     string
    OutputPath string
}

type Result struct {
    EpicID string
    Output []byte
    Err    error
}

func RunPool(ctx context.Context, tasks []EpicTask, fn SessionFunc, maxWorkers int) ([]Result, error)
```

**AC-1:** `RunPool` с 5 задачами и `maxWorkers=3` запускает не более 3 горутин одновременно (FR18)

**AC-2:** `RunPool` возвращает `[]Result` для всех задач — и успешных, и неудачных (FR19)

**AC-3:** При cancel context все горутины завершаются, `RunPool` возвращает partial results + context error (FR20)

**AC-4:** `RunPool` с пустым `[]EpicTask` возвращает `[]Result{}`, nil

**AC-5:** Каждая горутина получает свою копию prompt data — no shared mutable state (NFR14)

**AC-6:** Результаты собираются через channel, не shared slice (NFR15)

**And** семафор: `make(chan struct{}, maxWorkers)` — buffered channel

**And** `sync.WaitGroup` для goroutine lifecycle

**And** error wrapping: `"plan: pool: ..."`

**And** `pool_test.go` содержит:
- `TestRunPool_AllSuccess` — 3 tasks, all succeed
- `TestRunPool_PartialFailure` — 1 of 3 fails, results contain error
- `TestRunPool_ContextCancel` — cancel mid-execution
- `TestRunPool_EmptyTasks` — empty input
- `TestRunPool_MaxWorkersSaturation` — verify concurrency limit

**And** mock helpers в `pool_test.go`:
- `successFunc` — всегда возвращает `[]byte("ok")`
- `failFunc` — всегда возвращает error
- `slowFunc(d time.Duration) SessionFunc` — controllable delay для concurrency behavior testing

**And** `go test -race ./plan/... -count=1` проходит

**Technical Notes:**
- AD-9: функциональная инъекция SessionFunc (не interface) — KISS
- AD-2: internal channel collection, external []Result
- Enforcement #7: SessionFunc MUST respect context cancellation
- Enforcement #10: pool НЕ логирует — возвращает []Result
- `MaxConcurrency = 3` exported constant (определяется в Story 2.3)
- Polling loops в тестах: `time.Sleep(time.Millisecond)` (project rule)

**Prerequisites:** Epic 1 complete

---

### Story 2.2: Phase 1/2 Prompts

Как система, я хочу иметь prompt templates для Phase 1 (epic plan generation) и Phase 2 (per-epic tasks), чтобы Claude получал чёткие инструкции для двухфазного режима.

**Файлы:** `plan/prompts/epic-plan.md`, `plan/prompts/epic-tasks.md`, `plan/prompts/review.md` (mod), `plan/testdata/TestPrompt_EpicPlan.golden`, `plan/testdata/TestPrompt_EpicTasks.golden`
**FR:** FR6 (Phase 1 prompt), FR8 (Phase 2 prompt), FR10 (review extension)

**Acceptance Criteria:**

**AC-1:** `plan/prompts/epic-plan.md` — Phase 1 template инструктирует Claude:
- Генерировать YAML frontmatter с `epics:` списком
- Каждый epic: `id`, `title`, `depends_on`, `shared_files`
- Epic IDs в формате `[a-z0-9-]+`
- Markdown body с описанием каждого эпика (FR6)

**AC-2:** `plan/prompts/epic-tasks.md` — Phase 2 template принимает:
- Описание конкретного эпика
- Список зависимостей (completed epics)
- shared_files для данного эпика
- Инструктирует Claude генерировать `sprint-tasks-{epic-id}.md` (FR8)

**AC-3:** `plan/prompts/review.md` расширен для multi-file mode:
- Если двухфазный режим: reviewer получает все per-epic файлы
- Формат остаётся `OK` / `ISSUES:\n<список>` (FR10)

**AC-4:** Двухэтапная assembly: `text/template` → `strings.Replace` (user content)

**AC-5:** Golden file tests:
- `TestPrompt_EpicPlan` с golden `plan/testdata/TestPrompt_EpicPlan.golden`
- `TestPrompt_EpicTasks` с golden `plan/testdata/TestPrompt_EpicTasks.golden`
- Тесты проходят с `-update` и без

**AC-6:** Template trim markers `{{- if -}}` applied, not just documented

**And** `go test -race ./plan/... -count=1` проходит

**Technical Notes:**
- AD-10: Phase 1 input = все документы, Phase 2 input = per-epic context
- User content через `strings.Replace`, не `template.Execute` (project convention)
- Review extension: conditional section `{{if .MultiFile}}...{{end}}`

**Prerequisites:** Epic 1 complete

---

### Story 2.3: Two-Phase Plan Flow

Как разработчик, я хочу чтобы `ralph plan` в режиме `auto` с >50 FR автоматически переключался на двухфазный режим, чтобы крупные PRD разбивались на управляемые эпики.

**Файлы:** `plan/plan.go` (mod), `plan/plan_test.go` (mod), `plan/plan_integration_test.go` (new)
**FR:** FR2 (auto >50), FR3 (auto ≤50 regression), FR4 (bmad/single regression), FR5 (Phase 1), FR7 (Phase 2 parallel), FR9 (per-epic files), FR10 (review)

**Acceptance Criteria:**

**Given** `plan/plan.go` расширен:
```go
const (
    MaxConcurrency = 3
    FRThreshold    = 50
)
```

**AC-1:** `plan.Run()` при `mode == "auto"` и `CountFRs(content) > FRThreshold` переключается на двухфазный режим (FR2):
- Phase 1: `session.Execute` с epic-plan prompt → epic_plan.md
- `ParseEpicPlan` → `TopoSort` → waves
- Phase 2: `RunPool` per-epic с epic-tasks prompt → per-epic files
- Review session на все per-epic файлы (FR10)

**AC-2:** `plan.Run()` при `mode == "auto"` и `CountFRs(content) <= FRThreshold` использует однофазный режим без изменений — epic_plan.md НЕ генерируется, worker pool НЕ запускается (FR3)

**AC-3:** `plan.Run()` при `mode == "bmad"` или `mode == "single"` работает без изменений (FR4)

**AC-4:** Phase 2 per-epic файлы записываются как `sprint-tasks-{epic-id}.md` через `writeAtomic` (FR9)

**AC-5:** Review session в двухфазном режиме получает все per-epic файлы на вход (FR10)

**AC-6:** `plan_integration_test.go` содержит scenario-based тесты через `config.ClaudeCommand` mock:
- `auto_above_threshold` — двухфазный flow: Phase 1 → parse → toposort → Phase 2 → review
- `auto_below_threshold` — однофазный, без epic_plan.md (FR3 regression)
- `bmad_mode` — без изменений (FR4 regression)
- `phase1_failure` — Phase 1 Claude error → propagate error
- `phase2_partial_failure` — один epic fails → results contain error

**AC-7:** Constants `MaxConcurrency` и `FRThreshold` — exported в `plan/plan.go` (Enforcement #5)

**And** `go test -race ./plan/... -count=1` проходит

**And** **Risk: high** — модифицирует единственный файл с бизнес-логикой, integration test обязателен

**Technical Notes:**
- AD-4: data flow CountFRs → >50? → Phase 1 → ParseEpicPlan → TopoSort → Phase 2 (pool) → review
- Enforcement #5: constants exported в plan/plan.go
- Если plan.go >300 строк → split в plan/twophase.go (deferred decision)
- Error wrapping consistency: все error returns в Run() wrappen с "plan:" prefix

**Prerequisites:** Stories 2.1, 2.2 (+ Epic 1 transitively)

---

## Epic 3: Wave Execution & Housekeeping

**User Value:** Разработчик запускает `ralph run --epics` и задачи выполняются последовательно в волновом порядке. Crash recovery через `epic-state.json`. Документация приведена в sync.
**Arch Stories:** 4, 8, 9
**FR Coverage:** FR21-37
**Dependencies:** Epic 1 (DAG, Parser для --epics flow)

**Dependency structure:**
```
Epic 1 complete ──→ 3.1 Epic State (independent)
                 ──→ 3.2 Epic Orchestrator (depends on 3.1)
                      3.3 Housekeeping (independent, can be parallel)
```

---

### Story 3.1: Epic State

Как система, я хочу сохранять и восстанавливать состояние выполнения эпиков, чтобы при crash/перезапуске продолжать с текущего эпика без потери прогресса.

**Файлы:** `plan/state.go`, `plan/state_test.go`
**FR:** FR32 (writeAtomic), FR33 (recovery), FR34 (restore sprint-tasks), FR35 (fallback)

**Acceptance Criteria:**

**Given** `plan/state.go` содержит:
```go
type EpicState struct {
    Version    int      `json:"version"`
    CurrentEpic string  `json:"current_epic"`
    Wave       int      `json:"wave"`
    Completed  []string `json:"completed"`
    Status     string   `json:"status"`
}

func LoadState(path string) (*EpicState, error)
func SaveState(path string, state *EpicState) error
func ScanEpicProgress(dir string, epicIDs []string) (currentEpic string, completed []string, err error)
```

**AC-1:** `SaveState` записывает JSON через `writeAtomic` (temp file + rename) (FR32)

**AC-2:** `LoadState` на валидном JSON возвращает `*EpicState` (FR33)

**AC-3:** `LoadState` на corrupted JSON возвращает `ErrCorruptedState` (FR35)

**AC-4:** `LoadState` на несуществующем файле возвращает `os.ErrNotExist` (не custom error)

**AC-5:** `ScanEpicProgress` итерирует по epicIDs, читает `sprint-tasks-{id}.md`, проверяет все задачи `[x]`. Первый незавершённый = `currentEpic` (FR35 fallback)

**AC-6:** `ScanEpicProgress` при отсутствии per-epic файла считает epic незавершённым

**AC-7:** `SaveState`/`LoadState` round-trip: save → load → fields match

**AC-8:** JSON format: `json.MarshalIndent(state, "", "  ")` для readability

**AC-9:** `version: 1` в JSON — forward-compatibility

**And** sentinel error в `state.go`:
```go
var ErrCorruptedState = errors.New("epic state file corrupted")
```

**And** error wrapping: `"plan: state: ..."`

**And** `state_test.go` содержит:
- `TestSaveState_LoadState_RoundTrip`
- `TestLoadState_CorruptedJSON`
- `TestLoadState_FileNotExist`
- `TestScanEpicProgress_MixedCompletion` — 3 epics, 1 done, 1 partial, 1 missing file
- `TestScanEpicProgress_AllComplete`

**And** `go test -race ./plan/... -count=1` проходит

**Technical Notes:**
- AD-8: epic-state.json schema с version, completed array, status
- Enforcement #3: encoding/json, MarshalIndent, NewDecoder
- `writeAtomic` из `plan/plan.go` (same package, доступен)
- Enforcement #9: copy files = os.ReadFile + os.WriteFile в cmd/ralph/

**Prerequisites:** Epic 1 complete (writeAtomic доступен в plan/)

---

### Story 3.2: Epic Orchestrator

Как разработчик, я хочу запустить `ralph run --epics` и выполнять задачи эпиков последовательно в волновом порядке, чтобы зависимости между эпиками соблюдались и каждый эпик получал минимальный контекст.

**Файлы:** `cmd/ralph/run.go` (mod)
**FR:** FR21-31, FR36

**Acceptance Criteria:**

**AC-1:** `ralph run --epics` — новый bool flag в cobra, видимый в `--help` (FR21, FR22)

**AC-2:** При `--epics`:
- Читает `epic_plan.md` через `os.ReadFile`
- Вызывает `plan.ParseEpicPlan(content)` → DAG
- Вызывает `plan.TopoSort(dag)` → waves
- Вызывает `plan.LoadState(file)` → recovery state (FR23)

**AC-3:** Выполняет эпики последовательно: wave 1 epic 1, wave 1 epic 2, ..., wave 2 epic 1, ... (FR24)

**AC-4:** Перед каждым эпиком:
- `os.ReadFile("sprint-tasks-{epic-id}.md")` → `os.WriteFile("sprint-tasks.md", ...)` (FR25)

**AC-5:** После каждого эпика:
- `os.ReadFile("sprint-tasks.md")` → `os.WriteFile("sprint-tasks-{epic-id}.md", ...)` (FR26)
- `plan.SaveState(file, updatedState)` (FR32)
- `os.Remove("review-findings.md")` — ignore `os.ErrNotExist` (FR36)

**AC-6:** `runner.Run(ctx, cfg)` вызывается per-epic без модификации (FR27)

**AC-7:** `--epics` без `epic_plan.md` → `ExitInputError` с сообщением "Run `ralph plan` first to generate epic_plan.md" (FR28)

**AC-8:** Завершённые эпики (все `[x]` в per-epic файле или в state.Completed) пропускаются (FR29)

**AC-9:** `--epics` + `--non-interactive` = auto-approve all gates (FR30)

**AC-10:** Каждый `runner.Run()` генерирует свой RunID — метрики per-epic (FR31)

**AC-11:** При recovery (`LoadState` error + `os.ErrNotExist`):
- Если `os.ErrNotExist` — начать с первого эпика
- Если corrupted — `ScanEpicProgress` fallback, warning в stderr (FR33, FR35)
- Восстановить sprint-tasks.md из per-epic файла (FR34)

**AC-12:** Integration test мокает ТОЛЬКО Claude через `config.ClaudeCommand`, plan-functions (`ParseEpicPlan`, `TopoSort`, `LoadState`, `SaveState`) вызываются реальные

**AC-13:** Integration test сценарии:
- `two_epics_fresh_start` — 2 эпика, wave order, sprint-tasks.md swap verified
- `recovery_from_state` — epic-state.json с 1 completed, skip logic verified
- `missing_epic_plan` — ExitInputError
- `corrupted_state_fallback` — ScanEpicProgress path

**And** `go test -race ./cmd/ralph/... -count=1` проходит

**Technical Notes:**
- AD-1: orchestrator в cmd/ralph/run.go — composition root (~50 строк)
- AD-5: data flow parse → toposort → load state → for wave { for epic { copy → run → copy → save → cleanup } }
- Enforcement #9: copy files через os.ReadFile + os.WriteFile в cmd/ralph/
- Enforcement #10: pool не используется здесь — sequential execution
- Exit codes только в cmd/ralph/ через config.ExitCodeError

**Prerequisites:** Story 3.1

---

### Story 3.3: Housekeeping

Как разработчик, я хочу чтобы документация проекта отражала текущую архитектуру, чтобы CLAUDE.md и project-context.md не содержали устаревших ссылок.

**Файлы:** `CLAUDE.md` (mod), `docs/project-context.md` (mod)
**FR:** FR37

**Acceptance Criteria:**

**AC-1:** `CLAUDE.md` — удалена ссылка на `bridge/` из dependency tree (FR37)

**AC-2:** `CLAUDE.md` — dependency direction обновлён:
- `cmd/ralph → runner, plan` (без bridge)
- `plan → session, config`
- `runner → session, gates, config`

**AC-3:** `docs/project-context.md` — секция `plan/` обновлена:
- Добавлены новые файлы: `count.go`, `dag.go`, `epic.go`, `pool.go`, `state.go`
- Добавлены новые exported functions: `CountFRs`, `TopoSort`, `ParseEpicPlan`, `RunPool`, `LoadState`, `SaveState`, `ScanEpicProgress`
- Добавлены новые prompts: `epic-plan.md`, `epic-tasks.md`
- Constants: `MaxConcurrency`, `FRThreshold`

**AC-4:** `docs/project-context.md` — anti-patterns обновлены (если применимо)

**AC-5:** Нет битых ссылок на `bridge/` в CLAUDE.md и project-context.md

**Technical Notes:**
- Story 9 из architecture — housekeeping, не требует кода
- Может выполняться параллельно с Story 3.2

**Prerequisites:** — (независимая, но логически последняя)

---

## FR Coverage Matrix

| FR | Story | AC | Статус |
|----|-------|----|--------|
| FR1 | 1.2 | AC-1..5 | Covered |
| FR2 | 2.3 | AC-1 | Covered |
| FR3 | 2.3 | AC-2 (regression) | Covered |
| FR4 | 2.3 | AC-3 (regression) | Covered |
| FR5 | 2.3 | AC-1 (Phase 1) | Covered |
| FR6 | 2.2 | AC-1 | Covered |
| FR7 | 2.3 | AC-1 (Phase 2 via RunPool) | Covered |
| FR8 | 2.2 | AC-2 | Covered |
| FR9 | 2.3 | AC-4 | Covered |
| FR10 | 2.2 | AC-3, 2.3 AC-5 | Covered |
| FR11 | 1.3 | AC-1 | Covered |
| FR12 | 1.3 | AC-2 | Covered |
| FR13 | 1.3 | AC-1 | Covered |
| FR14 | 1.1 | AC-1..8 | Covered |
| FR15 | 1.1 | AC-1, AC-2 | Covered |
| FR16 | 1.1 | AC-3, AC-4 | Covered |
| FR17 | 1.1 | AC-2, AC-7 | Covered |
| FR18 | 2.1 | AC-1 | Covered |
| FR19 | 2.1 | AC-2 | Covered |
| FR20 | 2.1 | AC-3 | Covered |
| FR21 | 3.2 | AC-1 | Covered |
| FR22 | 3.2 | AC-1 | Covered |
| FR23 | 3.2 | AC-2 | Covered |
| FR24 | 3.2 | AC-3 | Covered |
| FR25 | 3.2 | AC-4 | Covered |
| FR26 | 3.2 | AC-5 | Covered |
| FR27 | 3.2 | AC-6 | Covered |
| FR28 | 3.2 | AC-7 | Covered |
| FR29 | 3.2 | AC-8 | Covered |
| FR30 | 3.2 | AC-9 | Covered |
| FR31 | 3.2 | AC-10 | Covered |
| FR32 | 3.1 AC-1, 3.2 AC-5 | | Covered |
| FR33 | 3.1 AC-2, 3.2 AC-11 | | Covered |
| FR34 | 3.2 | AC-11 | Covered |
| FR35 | 3.1 AC-3..6, 3.2 AC-11 | | Covered |
| FR36 | 3.2 | AC-5 | Covered |
| FR37 | 3.3 | AC-1..5 | Covered |

**FR Coverage: 37/37 (100%)**

---

## NFR Validation

| NFR | Как покрыт |
|-----|-----------|
| NFR1 | Story 2.3 AC-2, AC-3 (regression tests) |
| NFR2 | Все stories: `go test ./...` в AC |
| NFR3 | Нет изменений в ralph.yaml schema |
| NFR4 | 0 новых зависимостей — только stdlib |
| NFR5 | `make build` в CI |
| NFR6 | CGO_ENABLED=0 — без изменений |
| NFR7 | Каждая story имеет unit tests |
| NFR8 | Coverage >80% для plan/ |
| NFR9 | Story 2.3, 3.2: mock Claude через config.ClaudeCommand |
| NFR10 | Все stories: `go test -race` |
| NFR11 | Story 3.1 AC-1: writeAtomic |
| NFR12 | Story 3.2 AC-11: fallback + warning |
| NFR13 | Story 2.1 AC-3: context cancel |
| NFR14 | Story 2.1 AC-5: no shared mutable state |
| NFR15 | Story 2.1 AC-6: channel collection |
| NFR16 | Package boundaries unchanged |
| NFR17 | config остаётся leaf |
| NFR18 | Exit codes в cmd/ralph/ only |
| NFR19 | config.Config immutable |

**NFR Coverage: 19/19 (100%)**

---

## Summary

**Эпиков:** 3
**Stories:** 9 (3 + 3 + 3)
**FR покрытие:** 37/37 (100%)
**NFR покрытие:** 19/19 (100%)

**Порядок имплементации:**
```
Epic 1: 1.1 ──┐
              ├──→ 1.3
  1.2 ────────┘

Epic 2: 2.1 ──┐
              ├──→ 2.3
  2.2 ────────┘

Epic 3: 3.1 ──→ 3.2
  3.3 (parallel)
```

**Параллелизация:**
- Stories 1.1, 1.2: параллельны
- Stories 2.1, 2.2: параллельны
- Story 3.3: параллельна с 3.1/3.2

---

_Для имплементации: используй `bmad:bmm:workflows:dev-story` для выполнения каждой story._
