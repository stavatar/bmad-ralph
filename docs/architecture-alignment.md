---
stepsCompleted: [1, 2, 3, 4, 5, 6, 7, 8]
inputDocuments:
  - docs/prd-alignment.md
  - docs/project-context.md
  - docs/architecture.md
  - docs/final-architecture-analysis-2026-03.md
workflowType: 'architecture'
lastStep: 8
status: 'complete'
completedAt: '2026-03-11'
project_name: 'bmad-ralph'
user_name: 'Степан'
date: '2026-03-11'
hasProjectContext: true
---

# Architecture Decision Document — bmad-ralph Alignment

_This document builds collaboratively through step-by-step discovery. Sections are appended as we work through each architectural decision together._

## Project Context Analysis

### Requirements Overview

**Functional Requirements:** 37 FR в 8 capability areas — определение режима планирования (FR1-4), двухфазное планирование (FR5-10), формат epic_plan.md (FR11-13), DAG/Kahn's (FR14-17), worker pool (FR18-20), волновое выполнение (FR21-31), crash recovery (FR32-35), housekeeping (FR36-37).

**Non-Functional Requirements:** 19 NFR в 6 категорий — обратная совместимость, зависимости/сборка, тестируемость, надёжность, горутинная безопасность, архитектурные ограничения.

**Scale & Complexity:**
- Primary domain: CLI backend (Go)
- Complexity level: medium (новые компоненты, concurrent код, но ограниченный scope)
- Новых архитектурных компонентов: 5

### Architectural Component Mapping

| Компонент | Файл(ы) | FR покрытие | Описание |
|-----------|---------|-------------|----------|
| FR Counter | `plan/count.go` | FR1-2 | Pure function `CountFRs(content []byte) int` |
| DAG/Kahn's | `plan/dag.go` | FR14-17 | Topological sort, wave ordering, cycle detection |
| Worker Pool | `plan/pool.go` | FR18-20 | Параллельные Claude-сессии, функциональная инъекция |
| epic_plan.md Parser | `plan/epic.go` | FR11-13 | YAML frontmatter parsing, DAG extraction |
| Phase 1/2 Prompts | `plan/prompts/` | FR5-10 | Новые prompt templates для двухфазного режима |
| Epic State | `plan/state.go` | FR32-35 | JSON state с writeAtomic, fallback при corruption |
| Epic Orchestrator | `cmd/ralph/run.go` | FR21-31 | Composition root: parse → toposort → swap → run → save |
| Safety Net | orchestrator + manual | FR36-37 | review-findings cleanup, CLAUDE.md update |

### Key Architectural Decisions (Step 2)

**AD-1: Epic Orchestrator в `cmd/ralph/run.go` (Вариант D)**

Orchestration loop живёт в `cmd/ralph/run.go` как composition code. Оценка:
- **SRP:** `cmd/ralph/` = composition root (собрать компоненты, запустить). Orchestration — это сборка, не бизнес-логика
- **DRY:** DAG/parser в `plan/`, execution в `runner/`. Каждый пакет делает своё
- **KISS:** Нет новых пакетов, нет новых зависимостей между пакетами

Отклонённые варианты:
- A (`epic/` пакет) — over-engineering для ~50 строк
- B (`plan/`) — нарушает SRP (plan ≠ execution), создаёт `plan → runner` зависимость
- C (`runner/`) — runner не должен знать про эпики

**AD-2: Worker Pool — функциональная инъекция**

Pool принимает `SessionFunc` (см. AD-9) вместо interface. Проще чем interface для единственного use case. Тестируется через mock function.

**AD-3: `plan/` экспортирует pure functions**

`ParseEpicPlan`, `TopoSort`, `CountFRs`, `LoadState`, `SaveState` — всё stateless, unit-тестируемое. I/O (чтение файлов) остаётся в `cmd/ralph/`.

**AD-4: Data flow для двухфазного режима**

```
cmd/ralph/plan.go: читает файлы → plan.Run(ctx, cfg, opts)
  plan.Run(): CountFRs() → >50? → Phase 1 (session.Execute) → epic_plan.md
              ParseEpicPlan() → TopoSort() → Phase 2 (pool.Run per-epic)
              → review session → writeAtomic per-epic files
```

**AD-5: Data flow для epic execution**

```
cmd/ralph/run.go: if --epics:
  plan.ParseEpicPlan(content) → plan.TopoSort(dag) → plan.LoadState(file)
  for wave in waves:
    for epic in wave:
      copy sprint-tasks-{epic}.md → sprint-tasks.md
      runner.Run(ctx, cfg)
      copy sprint-tasks.md → sprint-tasks-{epic}.md (с [x] прогрессом)
      plan.SaveState(file, ...)
      cleanup review-findings.md
```

### Technical Constraints (from project-context.md)

- Dependency tree неизменен: `cmd/ralph → runner, plan` / `plan → session, config` / `runner → session, gates, config`
- Файлы читает только `cmd/ralph/` — внутри `plan/` нет `os.ReadFile`
- User content через `strings.Replace`, не `template.Execute`
- `config.Config` immutable в runtime
- Exit codes только в `cmd/ralph/`
- 0 новых внешних зависимостей

### Cross-Cutting Concerns

1. **Горутинная безопасность** — worker pool: no shared mutable state, channel collection (NFR14-15). `go test -race ./...` gate (NFR10)
2. **Atomic writes** — `epic-state.json` и per-epic файлы через `writeAtomic` (паттерн из `plan/plan.go`)
3. **Обратная совместимость** — FR3/FR4/NFR1: single/bmad и auto≤50 без изменений
4. **Testability** — pool через функциональную инъекцию, orchestrator через integration test с mock Claude

## Core Architectural Decisions

### AD-6: DAG Data Structure (`plan/dag.go`)

```go
// DAG представляет граф зависимостей эпиков
type DAG struct {
    Nodes     []string              // все epicID (включая без зависимостей)
    DependsOn map[string][]string   // epicID → []prerequisite IDs
}

// TopoSort возвращает волны эпиков. Reverse pass (in-degree) внутри.
// Errors: cycle detected, unknown dependency, self-loop
func TopoSort(dag DAG) ([][]string, error)
```

**Решения:**
- `DependsOn` (не `Edges`) — natural mapping из YAML `depends_on`
- Reverse pass для in-degree внутри `TopoSort()`, не в структуре данных
- Unknown dependency → error (иначе Kahn's даст неверный порядок)
- Self-loop → error (частный случай cycle)
- Duplicate dependencies → deduplicate silently

### AD-7: epic_plan.md YAML Schema

```yaml
---
epics:
  - id: "auth-system"
    title: "Система аутентификации"
    depends_on: []
    shared_files: ["config/config.go"]
  - id: "user-api"
    title: "User API endpoints"
    depends_on: ["auth-system"]
    shared_files: ["config/config.go", "runner/runner.go"]
  - id: "admin-panel"
    title: "Панель администратора"
    depends_on: ["auth-system", "user-api"]
    shared_files: []
---

# Epic Plan

## auth-system: Система аутентификации
[описание эпика от Claude]

## user-api: User API endpoints
[описание эпика от Claude]

## admin-panel: Панель администратора
[описание эпика от Claude]
```

**Решения:**
- `depends_on` как список ID на каждом эпике (natural для Claude при генерации)
- `shared_files` optional, best-effort от Claude, orchestrator не валидирует
- YAML frontmatter + markdown body (аналог sprint-tasks.md)

**Golden example:** 3 эпика, DAG: auth-system (корень) → user-api → admin-panel. Ожидаемые волны: `[[auth-system], [user-api], [admin-panel]]`.

### AD-8: epic-state.json Schema

```json
{
  "version": 1,
  "current_epic": "user-api",
  "wave": 2,
  "completed": ["auth-system"],
  "status": "in_progress"
}
```

**Решения:**
- `version: 1` — forward-compatibility для Growth (zero cost сейчас)
- `completed` array — для skip logic при повторном запуске
- `status` — `"in_progress"` / `"completed"`
- Записывается через `writeAtomic` (temp file + rename)
- При corruption/отсутствии: warning в stderr, fallback через `ScanEpicProgress`

**Fallback Scan Signature:**

```go
// ScanEpicProgress проверяет per-epic файлы и возвращает первый незавершённый epic-id.
// Используется как fallback при corrupted/отсутствующем epic-state.json.
func ScanEpicProgress(dir string, epicIDs []string) (currentEpic string, completed []string, err error)
```

Живёт в `state.go`. Итерация по epicIDs в wave order, чтение `sprint-tasks-{id}.md`, проверка всех задач `[x]`. Первый незавершённый = `currentEpic`

### AD-9: Worker Pool Signature (`plan/pool.go`)

```go
// SessionFunc — инъекция для testability
type SessionFunc func(ctx context.Context, epicID string, prompt string) ([]byte, error)

// EpicTask — входные данные для одной plan-сессии
type EpicTask struct {
    ID         string
    Prompt     string
    OutputPath string
}

// Result — результат одной plan-сессии
type Result struct {
    EpicID string
    Output []byte
    Err    error
}

// RunPool запускает до maxWorkers параллельных сессий.
// Internal: channel для сбора результатов. External: возвращает []Result.
// Cancel при первой критической ошибке через context.
func RunPool(ctx context.Context, tasks []EpicTask, fn SessionFunc, maxWorkers int) ([]Result, error)
```

**Решения:**
- Функциональная инъекция `SessionFunc` (не interface) — KISS для единственного use case
- Internal channel collection, external `[]Result` — caller не знает про concurrency internals
- `maxWorkers` параметр (не hardcode) — передаётся exported константа `MaxConcurrency = 3`
- Cancel-safe: `context.WithCancel` + `sync.WaitGroup`

### AD-10: Phase 1/2 Prompt Strategy

| Prompt | Файл | Input | Output |
|--------|------|-------|--------|
| Phase 1 | `plan/prompts/epic-plan.md` | Все документы (PRD, arch) | `epic_plan.md` с YAML DAG |
| Phase 2 | `plan/prompts/epic-tasks.md` | Описание эпика + shared files + deps | `sprint-tasks-{epic-id}.md` |
| Review | `plan/prompts/review.md` (расширение) | Все per-epic файлы | Feedback / approve |

**Решения:**
- Phase 1 prompt — новый template, инструктирует Claude генерировать YAML frontmatter
- Phase 2 prompt — новый template, per-epic context (минимальный контекст для Claude)
- Review — расширение существующего `plan/prompts/review.md` для multi-file mode
- Двухэтапная assembly сохраняется: `text/template` → `strings.Replace`

### AD-11: FR Counter (`plan/count.go`)

```go
var frPattern = regexp.MustCompile(`(?mi)^[\s\-*]*FR[-.]?\d+`)

// CountFRs подсчитывает функциональные требования в содержимом документа.
func CountFRs(content []byte) int {
    return len(frPattern.FindAll(content, -1))
}
```

**Решения:**
- `regexp.MustCompile` в package scope (project convention)
- Вызывается в `plan.Run()` на объединённом содержимом всех inputs при `mode == "auto"`
- `^` anchor — не матчит FR внутри слов (INFRASTRUCTURE safe)
- Pure function, zero I/O

### Decision Impact Analysis

**Файловая структура `plan/` после реализации:**

```
plan/
├── plan.go          — Run(), writeAtomic() (существующий, расширяется)
├── count.go         — CountFRs() (NEW)
├── dag.go           — DAG, TopoSort() (NEW)
├── pool.go          — RunPool(), SessionFunc (NEW)
├── epic.go          — ParseEpicPlan(), EpicPlan struct (NEW)
├── state.go         — LoadState(), SaveState(), EpicState struct (NEW)
├── merge.go         — MergeInto() (существующий)
├── size.go          — CheckSize() (существующий)
└── prompts/
    ├── plan.md      — существующий (однофазный)
    ├── review.md    — существующий (расширяется для multi-file)
    ├── epic-plan.md — NEW (Phase 1)
    └── epic-tasks.md — NEW (Phase 2)
```

**Implementation Sequence:** см. Story Breakdown table в секции Project Structure & Boundaries.

## Implementation Patterns & Consistency Rules

### Error Wrapping в новых `plan/` файлах

Паттерн: `fmt.Errorf("plan: <sub-scope>: %w", err)` — sub-scope = логическая область файла.

| Файл | Error prefix | Пример |
|------|-------------|--------|
| `dag.go` | `plan: toposort:` | `"plan: toposort: cycle detected"` |
| `pool.go` | `plan: pool:` | `"plan: pool: session failed: %w"` |
| `state.go` | `plan: state:` | `"plan: state: corrupted json: %w"` |
| `epic.go` | `plan: parse:` | `"plan: parse: invalid epic id: %w"` |
| `count.go` | `plan: count:` | (pure function, не возвращает errors) |

### Sentinel Errors

Определяются в файле-владельце (SRP), проверяются на дубликаты в `config/errors.go`:

```go
// plan/dag.go
var ErrCycleDetected    = errors.New("cycle detected in epic dependency graph")
var ErrUnknownDependency = errors.New("epic depends on unknown epic id")

// plan/state.go
var ErrCorruptedState = errors.New("epic state file corrupted")

// plan/epic.go
var ErrInvalidEpicID = errors.New("invalid epic id format")
var ErrDuplicateEpicID = errors.New("duplicate epic id")
```

### File I/O Patterns

**`writeAtomic` — доступен всем файлам `plan/`:**
- `writeAtomic()` определён в `plan/plan.go`, unexported
- Доступен из `state.go`, `epic.go` и др. (same package)
- Anti-pattern в project-context означает: другие пакеты НЕ пишут файлы напрямую

**Copy sprint-tasks ↔ per-epic файлы:**
- `cmd/ralph/run.go` использует `os.ReadFile` + `os.WriteFile` для copy
- НЕ atomic — source (per-epic file) не теряется при crash
- `writeAtomic` только для `epic-state.json` (единственный source of truth)

**Cleanup review-findings.md:**
- `os.Remove("review-findings.md")` в orchestrator loop при переключении эпика
- `os.ErrNotExist` → игнорировать (`errors.Is(err, os.ErrNotExist)`)
- Safety net для edge case emergency gate skip (FR36)

### JSON Patterns (epic-state.json)

Первый JSON файл в проекте:
- `encoding/json` из stdlib
- `json.MarshalIndent(state, "", "  ")` для readability
- `json.NewDecoder` для parsing
- `version` field для forward-compatibility

### YAML Parsing (epic_plan.md)

- yaml.v3 #395 guard: `map[string]any` probe перед struct unmarshal
- По паттерну `config/config.go`

### Epic ID Validation

При парсинге `epic_plan.md`:
- Format: `[a-z0-9-]+` (lowercase alphanumeric + hyphens)
- Unique: дубликаты → `ErrDuplicateEpicID`
- Validation при parse, не при runtime

### Concurrent Code Patterns

**SessionFunc contract:**
- MUST respect context cancellation (`select { case <-ctx.Done(): }`)
- MUST NOT share mutable state
- Каждая горутина получает свою копию prompt data

**Pool internals:**
- Internal channel для сбора результатов
- `sync.WaitGroup` для goroutine lifecycle
- Семафор через buffered channel `make(chan struct{}, maxWorkers)`

### Test Patterns для новых компонентов

**DAG tests:** table-driven, 8 scenarios:
- empty, linear, diamond, cycle, self-loop, isolated nodes, unknown dependency, duplicate deps

**Pool tests:** mock SessionFunc helpers в `pool_test.go`:
- `successFunc` — всегда успех
- `failFunc` — всегда ошибка
- `slowFunc(d time.Duration) SessionFunc` — controllable delay для concurrency behavior testing (cancellation, timeout, maxWorkers saturation)

**Golden files для промптов:**
- `plan/testdata/TestPrompt_EpicPlan.golden`
- `plan/testdata/TestPrompt_EpicTasks.golden`
- По паттерну `plan/testdata/TestPlanPrompt_Generate.golden`

**Race detection:** `go test -race ./...` на всех пакетах (NFR10)

**Polling loops:** `time.Sleep(time.Millisecond)` в busy-wait (project rule)

### Constants Location

```go
// plan/plan.go
const (
    MaxConcurrency = 3   // максимум параллельных plan-сессий
    FRThreshold    = 50  // порог FR для переключения на двухфазный режим
)
```

### Enforcement: AI Agents MUST

1. Error wrapping: `"plan: <sub-scope>: ..."` для всех `plan/` файлов
2. Sentinels: в файле-владельце, check `config/errors.go` на дубликаты
3. JSON: `encoding/json`, `MarshalIndent`, `NewDecoder`
4. Tests: `-race` flag, `time.Millisecond` в polling, mock functions с delay
5. Constants: exported `const` блок в `plan/plan.go`
6. YAML: yaml.v3 #395 guard при struct unmarshal
7. SessionFunc: respect context cancellation
8. Epic IDs: validate `[a-z0-9-]+`, unique, error on violation
9. Copy files: `os.ReadFile` + `os.WriteFile` в `cmd/ralph/`, не atomic
10. Logging: pool НЕ логирует — возвращает `[]Result`, `cmd/ralph/` обрабатывает

## Project Structure & Boundaries

### Новые файлы (дельта)

```
plan/
├── plan.go              ← MODIFY (двухфазный flow, CountFRs integration)
├── plan_test.go         ← MODIFY (auto mode threshold тесты)
├── plan_integration_test.go ← NEW (двухфазный plan flow с mock Claude)
├── count.go             ← NEW
├── count_test.go        ← NEW
├── dag.go               ← NEW
├── dag_test.go          ← NEW
├── epic.go              ← NEW
├── epic_test.go         ← NEW
├── pool.go              ← NEW
├── pool_test.go         ← NEW
├── state.go             ← NEW
├── state_test.go        ← NEW
├── testdata/
│   ├── TestPrompt_EpicPlan.golden   ← NEW
│   ├── TestPrompt_EpicTasks.golden  ← NEW
│   └── epic_plan.yaml              ← NEW (golden fixture for parser)
└── prompts/
    ├── review.md        ← MODIFY (multi-file review)
    ├── epic-plan.md     ← NEW (Phase 1)
    └── epic-tasks.md    ← NEW (Phase 2)

cmd/ralph/
└── run.go               ← MODIFY (--epics flag + orchestrator loop)

CLAUDE.md                ← MODIFY (удалить bridge/)
docs/project-context.md  ← MODIFY (обновить plan/ section)
```

**Решения по DRY/KISS/SRP review:**
- Orchestrator loop остаётся в `cmd/ralph/run.go` (AD-1, ~50 строк, не оправдывает отдельный файл)
- `plan/twophase.go` НЕ создаётся заранее — split при реализации если `plan.go` >300 строк
- `plan.ExecuteWaves()` НЕ создаётся — противоречит AD-1 (plan ≠ execution)

### FR → File Mapping

| FR | Файл(ы) |
|----|---------|
| FR1-2 | `plan/count.go` |
| FR3-4 | `plan/plan.go` |
| FR5-10 | `plan/plan.go`, `plan/prompts/epic-plan.md`, `plan/prompts/epic-tasks.md`, `plan/pool.go` |
| FR11-13 | `plan/epic.go` |
| FR14-17 | `plan/dag.go` |
| FR18-20 | `plan/pool.go` |
| FR21-31 | `cmd/ralph/run.go` |
| FR32-35 | `plan/state.go`, `cmd/ralph/run.go` |
| FR36 | `cmd/ralph/run.go` |
| FR37 | `CLAUDE.md` |

### Package Boundaries

```
cmd/ralph → runner, plan    (composition root — unchanged)
plan → session, config      (planning + DAG + pool — unchanged)
runner → session, gates, config  (execute loop — unchanged)
```

Новых зависимостей между пакетами нет. `plan/` НЕ импортирует `runner/`.

### Story Breakdown (9 stories)

| # | Story | Файлы | Dependencies |
|---|-------|-------|-------------|
| 1 | DAG & TopoSort | `plan/dag.go`, `dag_test.go` | none |
| 2 | FR Counter | `plan/count.go`, `count_test.go` | none |
| 3 | Epic Plan Parser | `plan/epic.go`, `epic_test.go`, `testdata/epic_plan.yaml` | DAG struct |
| 4 | Epic State | `plan/state.go`, `state_test.go` | writeAtomic |
| 5 | Worker Pool | `plan/pool.go`, `pool_test.go` | SessionFunc |
| 6 | Phase 1/2 Prompts | `plan/prompts/epic-plan.md`, `epic-tasks.md`, golden files | none |
| 7 | Two-Phase Plan Flow | `plan/plan.go` mod, `plan_integration_test.go` | stories 1-6. **Risk: high** — модифицирует единственный файл с бизнес-логикой, integration test обязателен |
| 8 | Epic Orchestrator | `cmd/ralph/run.go` mod, `plan_test.go` mod | stories 1-4 (+ story 7 если `plan.Run` API изменится). Integration test мокает ТОЛЬКО Claude через `config.ClaudeCommand`, plan-functions вызываются реальные |
| 9 | Housekeeping | `CLAUDE.md`, `project-context.md` | none |

## Architecture Validation Results

### Coherence Validation ✅

**Decision Compatibility:** Все 11 AD (AD-1..AD-11) проверены попарно — противоречий нет. Ключевые связи: AD-6 (DAG) → AD-7 (YAML schema) → AD-9 (pool), AD-1 (orchestrator) → AD-5 (run flow) → AD-8 (state). Все решения работают в единой цепочке.

**Pattern Consistency:** Error wrapping (`"plan: <sub-scope>: %w"`), sentinel errors (в файле-владельце), constants (exported в `plan/plan.go`), file I/O (`writeAtomic` из `plan/plan.go`) — все паттерны согласованы с project conventions из `project-context.md`.

**Structure Alignment:** Dependency direction (`cmd/ralph → runner, plan` / `plan → session, config`) не изменяется. Все новые файлы в `plan/`, orchestrator в `cmd/ralph/run.go`. Package boundaries respected.

### Requirements Coverage Validation ✅

**FR Coverage (37/37):** Каждый FR имеет explicit архитектурную поддержку через AD и/или Implementation Pattern. FR→File mapping полный.

| FR | AD/Pattern |
|----|-----------|
| FR1-2 | AD-11 (CountFRs) |
| FR3-4 | AD-4 (data flow), Enforcement #5 (FRThreshold) |
| FR5-10 | AD-9 (RunPool), AD-10 (prompts) |
| FR11-13 | AD-7 (YAML schema), epic.go |
| FR14-17 | AD-6 (DAG, TopoSort) |
| FR18-20 | AD-9 (RunPool, SessionFunc, MaxConcurrency) |
| FR21-31 | AD-1 (orchestrator), AD-5 (run flow), AD-8 (state) |
| FR32-35 | AD-8 (epic-state.json), ScanEpicProgress fallback |
| FR36-37 | AD-5 (cleanup), Story 9 (housekeeping) |

**NFR Coverage (19/19):**

| NFR | AD/Pattern |
|-----|-----------|
| NFR1-3 | AD-4 (backward compat), unchanged dependency tree |
| NFR4-6 | Technical Constraints (0 deps, stdlib, CGO_ENABLED=0) |
| NFR7-10 | Test Patterns (DAG 8 scenarios, pool mocks, -race) |
| NFR11-13 | AD-8 (writeAtomic), File I/O Patterns, Concurrent Code Patterns |
| NFR14-15 | Concurrent Code Patterns (no shared mutable state, channel collection) |
| NFR16-19 | Package Boundaries (unchanged) |

### Implementation Readiness Validation ✅

**Decision Completeness:** Все 11 AD содержат Go type/function signatures. Error prefixes заданы per-file. Sentinel errors определены с текстом. Epic ID validation regex специфицирован. `ScanEpicProgress` signature добавлен для fallback scan.

**Structure Completeness:** 12 новых + 5 модифицируемых файлов перечислены. Golden files и testdata названы. Story breakdown (9 stories) с dependencies и risk assessment.

**Pattern Completeness:** 10 enforcement rules — конкретных и проверяемых. Concurrent code patterns, JSON patterns, YAML patterns — все задокументированы. Mock scope для integration tests зафиксирован.

### Gap Analysis Results

**Критические:** нет.

**Важные (2, исправлены в документе):**

1. **`ScanEpicProgress` signature** — добавлен в AD-8. Без explicit signature AI-agent додумывал бы API fallback scan.

2. **`os.Remove` для review-findings.md** — добавлен в File I/O Patterns. `os.ErrNotExist` игнорируется.

**Party Mode уточнения (4, внесены):**

3. **Story 7 risk: high** — модифицирует `plan/plan.go`, integration test обязателен.

4. **Story 8 dependencies** — уточнены: stories 1-4, опционально story 7 при изменении `plan.Run` API.

5. **Pool test naming** — «race testing» → «concurrency behavior testing (cancellation, timeout, maxWorkers saturation)».

6. **Integration test mock scope** — story 8 мокает ТОЛЬКО Claude через `config.ClaudeCommand`, plan-functions реальные.

### Architecture Completeness Checklist

**✅ Requirements Analysis**

- [x] Project context проанализирован (dependency tree, conventions, anti-patterns)
- [x] Scale и complexity оценены (medium, 5 новых компонентов)
- [x] Technical constraints идентифицированы (6 ограничений из project-context.md)
- [x] Cross-cutting concerns mapped (горутины, atomic writes, backward compat, testability)

**✅ Architectural Decisions**

- [x] 11 решений задокументированы с Go code signatures
- [x] Technology stack: Go stdlib only (encoding/json, sync, context, regexp)
- [x] Integration patterns: SessionFunc injection, writeAtomic, sprint-tasks swap
- [x] Concurrent patterns: channel collection, semaphore, WaitGroup

**✅ Implementation Patterns**

- [x] Error wrapping conventions per-file
- [x] Sentinel errors с файлом-владельцем
- [x] File I/O patterns (writeAtomic, copy, cleanup)
- [x] Test patterns (DAG 8 scenarios, pool mocks, -race, golden files)

**✅ Project Structure**

- [x] Полная файловая дельта (12 new + 5 modified)
- [x] Package boundaries unchanged
- [x] FR→File mapping (37 FR → конкретные файлы)
- [x] Story breakdown (9 stories с dependencies и risk)

### Architecture Readiness Assessment

**Overall Status:** READY FOR IMPLEMENTATION

**Confidence Level:** HIGH

**Key Strengths:**
- Минимальное воздействие на существующий код (только `plan/plan.go`, `cmd/ralph/run.go` модифицируются)
- Все новые компоненты — pure functions с чёткими signatures
- 0 новых зависимостей, 0 новых inter-package dependencies
- Каждый story standalone-тестируем (stories 1, 2, 6 — параллелизуемые)
- DAG/pool/state — полностью isolated от runner core

**Areas for Future Enhancement:**
- Параллельное выполнение эпиков (Growth: WorktreeManager + ParallelExecutor)
- Thread-safe MetricsCollector для параллельных run-сессий
- Конфигурируемый FR threshold (сейчас exported const, достаточно)

### Implementation Handoff

**AI Agent Guidelines:**
- Реализовывать stories 1-9 в указанном порядке (dependency chain)
- Stories 1, 2, 6 не имеют зависимостей — можно параллелить
- Story 7 зависит от stories 1-6, Story 8 от stories 1-4 (+7 optional)
- Story 7: risk high — integration test обязателен
- Story 8: integration test мокает ТОЛЬКО Claude, plan-functions реальные
- Каждый story = отдельный коммит с тестами
- `go test -race ./...` после каждого story

**First Implementation Priority:** Story 1 — `plan/dag.go` + `dag_test.go` (standalone, zero dependencies, основа для остальных stories)

## Architecture Completion Summary

### Workflow Completion

**Architecture Decision Workflow:** COMPLETED ✅
**Total Steps Completed:** 8
**Date Completed:** 2026-03-11
**Document Location:** `docs/architecture-alignment.md`

### Final Architecture Deliverables

- 11 архитектурных решений с Go code signatures
- 10 implementation patterns (enforcement rules)
- 5 sentinel errors определены
- 8 test scenario categories
- 9 implementation stories с dependency chain
- 37 FR → file mapping (100% coverage)
- 19 NFR → architectural support (100% coverage)

**Development Sequence:** см. Story Breakdown table в секции Project Structure & Boundaries.

---

**Architecture Status:** READY FOR IMPLEMENTATION ✅
