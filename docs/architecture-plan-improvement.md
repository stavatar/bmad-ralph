---
stepsCompleted: [1, 2, 3, 4, 5, 6, 7, 8]
inputDocuments:
  - docs/prd-plan-improvement.md
  - docs/research/plan-atomization/research-plan-atomization.md
  - docs/research/plan-atomization/validation-two-phase-architecture.md
  - docs/architecture.md
  - docs/project-context.md
workflowType: 'architecture'
lastStep: 8
status: 'completed'
project_name: 'bmad-ralph — двухфазное планирование ralph plan'
user_name: 'Степан'
date: '2026-03-10'
---

# Architecture Decision Document

_This document builds collaboratively through step-by-step discovery. Sections are appended as we work through each architectural decision together._

## Project Context Analysis

### Requirements Overview

**Functional Requirements (28 FR в 7 capability-областях):**

- FR1-FR5 (Декомпозиция): Phase 1 генерирует `epic_plan.md` — манифест с DAG зависимостей и owner-маппингом shared_files. Go-валидатор проверяет ацикличность и полноту до запуска Phase 2.
- FR6-FR11 (Генерация задач): параллельные Claude-сессии по топологическим волнам. Каждая сессия пишет per-epic файл (`sprint-tasks/epic-N-name.md`). `--epics` фильтрует scope. Timeout на сессию.
- FR12-FR15 (Контроль качества): LLM-ревью #1 проверяет `epic_plan.md`, LLM-ревью #2 — кросс-эпик проверка всех задач (summary-based). Auto-accept после исчерпания retry.
- FR16-FR20 (Выполнение): `ralph run` читает `epic_plan.md`, выполняет по волнам с барьерной синхронизацией. Failure policy: `fail-fast` или `continue`. `--single-phase` = fallback.
- FR21-FR22 (Прогресс): статус фазы/волны/эпика в stderr, диагностика при failure.
- FR23-FR26 (Обратная совместимость): автодетект формата, auto single-phase для малых проектов, предупреждение при конфликте форматов.
- FR27-FR28 (Конфигурация): `plan_mode`, `plan_max_workers`, `plan_max_retries` в ralph.yaml. CLI приоритет.

**Non-Functional Requirements (11 NFR в 3 категориях):**

- Производительность (NFR1-3): ≥3x throughput при ≥4 параллельных эпиках. Timeout 5 мин. Оркестрация не является узким местом.
- Масштабируемость (NFR4-6): 3-20 эпиков без деградации. Вход до 200K токенов. `max_workers` ограничивает параллелизм.
- Надёжность (NFR7-11): атомарная запись per-epic файлов, изоляция failure между сессиями, детерминированный Go-валидатор (<1 сек), идемпотентные перезапуски, graceful shutdown при Ctrl+C.

**Scale & Complexity:**

- Primary domain: CLI / Developer Tooling (brownfield extension)
- Complexity level: medium-high (параллельная оркестрация — главный challenge)
- Estimated architectural components: ~8 (validator, wave orchestrator, session pool, cross-epic reviewer, format detector, progress reporter, epic scanner, state coordinator)

### Technical Constraints & Dependencies

- Go 1.25, max 3 external deps (cobra, yaml.v3, fatih/color) — новые запрещены
- Dependency direction: `cmd/ralph → plan → session, config` (+ `cmd/ralph → runner`)
- `plan/` не импортирует `runner/`, `gates/`, `bridge/`
- `session.Execute(ctx, opts)` — единственный интерфейс к Claude
- `config.Config` иммутабелен после парсинга
- `os.Exit` только в `cmd/ralph/`, пакеты возвращают errors
- Atomic write через temp file + rename (паттерн из существующей `writeAtomic()`)
- Mock support через `config.ClaudeCommand` (scenario-based JSON)
- Worker pool через `sync.WaitGroup` + channels (чистый stdlib) — сохраняет правило 3 deps max (errgroup из x/sync = 4-я dep)

### Cross-Cutting Concerns

1. **Параллелизм и синхронизация:** goroutines с worker pool (`sync.WaitGroup` + channels + `context.Context`), барьерная синхронизация между волнами. Первый случай параллельных Claude-сессий в проекте.
2. **Файловая атомарность:** каждый per-epic файл пишется атомарно (temp+rename). При failure одной сессии — уже записанные файлы сохраняются.
3. **Error propagation:** ошибки параллельных сессий агрегируются. Failure policy (`fail-fast`/`continue`) определяет поведение волны.
4. **Обратная совместимость:** `ralph run` работает с обоими форматами — автодетект по наличию `sprint-tasks/epic_plan.md` vs `sprint-tasks.md`. Требуется второй scanner code path в `runner/` для чтения N per-epic файлов + топологическая сортировка.
5. **Signal handling:** SIGINT/SIGTERM обрабатывается в `cmd/ralph/` → context cancellation → `plan/` реагирует на `ctx.Done()` → graceful shutdown worker pool → сохранение уже записанных per-epic файлов. Пакет `plan/` не импортирует `os/signal`.
6. **Двойная роль `plan/`:** одновременно поддерживает однофазный (существующий) и двухфазный (новый) режимы через `plan_mode` config.
7. **State management между фазами:** консистентность файловой системы при переходах Phase 1 → Phase 2 → Review #2. Барьеры гарантируют, что Phase 2 читает `epic_plan.md` только после полного завершения Phase 1. Review #2 стартует только после завершения всех Phase 2 сессий в последней волне.
8. **Thread-safety `session.Execute`:** параллельные вызовы с одним `cfg` — каждый вызов должен быть полностью изолирован (goroutine-локальные temp файлы, независимые процессы Claude). Архитектурная гарантия: `session.Execute` stateless по отношению к `cfg`.
9. **Тестируемость параллелизма:** детерминированный тест-режим для параллельных сессий. Mock'и через `config.ClaudeCommand` позволяют контролировать порядок завершения. Без flaky тестов — порядок обработки результатов не влияет на корректность.

### Архитектурно-критические компоненты

**Go-валидатор `epic_plan.md`** (FR4, NFR9) — единственный компонент с каскадным эффектом ошибки. Некорректная валидация = все Phase 2 сессии наследуют дефект. Требования:
- Coverage: 100% (не стандартные 80%)
- Детерминированный, без LLM, <1 сек
- Проверки: ацикличность DAG, каждый shared_file имеет ровно 1 owner, непустые описания эпиков, нет orphan-зависимостей

### Failure Mode Matrix

| # | Failure Mode | Поведение | Восстановление |
|---|-------------|-----------|----------------|
| 1 | Phase 1 generate fail | Ошибка, нет файлов | Повторный запуск |
| 2 | Phase 1 review fail (ISSUES) | Retry Phase 1 до max_retries | Auto-accept с предупреждением |
| 3 | Go-валидатор reject | Retry Phase 1 до max_retries | Auto-accept запрещён — ошибка |
| 4 | Phase 2 partial fail (1 из N) | Policy: continue → завершить волну, не стартовать следующую. Policy: fail-fast → остановить волну | Уже записанные per-epic файлы сохраняются |
| 5 | Phase 2 timeout | Сессия прерывается, эпик = failed | Как partial fail |
| 6 | Review #2 fail (ISSUES) | Retry проблемных эпиков | Auto-accept с предупреждением |
| 7 | Disk full при записи | Ошибка writeAtomic, temp файл удаляется | Ранее записанные файлы целы |
| 8 | Ctrl+C в середине волны | Context cancellation → kill текущих сессий | Уже записанные per-epic файлы сохраняются, зависших процессов нет |

## Starter Template Evaluation

### Primary Technology Domain

Go CLI tool (brownfield extension) — стек полностью зафиксирован в существующей кодовой базе.

### Existing Stack (не меняется)

- Go 1.25, Cobra, yaml.v3, fatih/color — 3 direct deps (правило max 3)
- text/template + strings.Replace — prompt assembly (двухэтапная)
- golangci-lint v2, goreleaser v2, CGO_ENABLED=0
- Go stdlib tests, table-driven, golden files, mock через config.ClaudeCommand

### New stdlib Packages for Two-Phase

| Пакет | Назначение | Статус |
|-------|-----------|--------|
| `sync` (WaitGroup) | Worker pool для параллельных Phase 2 сессий | Новое использование (stdlib) |
| `context` | Timeout и cancellation Phase 2 сессий | Уже используется |
| `sort` | Не для topo sort — topo sort через Kahn's algorithm (собственная реализация ~30 строк) | Уже используется (но не для topo) |
| `os/signal` | НЕ в `plan/` — signal handling в `cmd/ralph/`, plan/ получает только `context.Context` | Только в cmd/ |

### Format Decision: `epic_plan.md`

**Выбор: YAML frontmatter + Markdown body.**

- YAML frontmatter: машиночитаемая структура (DAG, shared_files, epic metadata) — парсится `yaml.v3` (0 новых deps)
- Markdown body: человекочитаемые описания эпиков
- Go-валидатор работает с YAML-частью, игнорирует Markdown
- Claude хорошо генерирует YAML frontmatter (стандартный паттерн: Jekyll, Hugo, наши workflow файлы)

**Альтернативы отклонены:**
- Чистый YAML: LLM хуже генерирует YAML без ошибок отступов
- Чистый Markdown с regex-парсингом: хрупко, fragile при изменениях формата
- JSON: потребовал бы `encoding/json` и менее читаем для человека

### Starter Template Decision

Не применимо — brownfield extension. Новых external dependencies не требуется. Worker pool, signal handling, topological sort — всё через Go stdlib.

## Core Architectural Decisions

### Decision 1: Package Structure — Плоский `plan/`

**Выбор: расширение существующего пакета `plan/` (плоская структура).**

Альтернатива (`plan/twophase/` sub-package) отклонена по трём критериям:

| Критерий | Плоский `plan/` | Sub-package `plan/twophase/` |
|----------|----------------|------------------------------|
| **SRP** | Ничья — оба варианта изолируют двухфазную логику в отдельных файлах | Ничья |
| **KISS** | Выигрывает — нет межпакетного экспорта, один namespace | Проигрывает — нужен `plan.WriteAtomic` экспорт или дублирование |
| **DRY** | Выигрывает — `writeAtomic`, `GeneratePrompt`, `templateData` доступны напрямую | Проигрывает — Go запрещает circular imports, shared код нужно экспортировать или дублировать |

**Новые файлы в `plan/`:**
- `epic.go` — типы `EpicPlan`, `Epic`, парсинг YAML frontmatter
- `validate.go` — Go-валидатор DAG (Kahn's algorithm, ownership, completeness)
- `orchestrator.go` — волновой оркестратор Phase 2 (worker pool)
- `review2.go` — Review #2 (summary-based кросс-эпик проверка)
- `prompts/phase1.md`, `prompts/phase2.md`, `prompts/review2.md` — промпты

### Decision 2: Data Model — `EpicPlan` и `Epic`

```go
// plan/epic.go
type EpicPlan struct {
    Epics       []Epic            `yaml:"epics"`
    SharedFiles map[string]string `yaml:"shared_files"` // file_path → owner_epic_id
    AllFRs      []string          `yaml:"all_frs"`      // полный список FR из PRD для coverage check
}

type Epic struct {
    ID          string   `yaml:"id"`          // "epic-1", "epic-2", ...
    Name        string   `yaml:"name"`        // slug: "auth", "api", "config"
    Description string   `yaml:"description"` // краткое описание (1-2 предложения)
    DependsOn   []string `yaml:"depends_on"`  // DAG edges: ["epic-1", "epic-3"]
    FRs         []string `yaml:"frs"`         // traceability: ["FR-1", "FR-2"]
}
```

**Решения:**
- ID формат: `epic-1` (числовой суффикс, сортируемый, человекочитаемый)
- `FRs` хранятся в каждом эпике для traceability (Phase 2 проверяет покрытие)
- `SharedFiles` — простой `map[string]string` (файл → эпик-владелец). Достаточно для MVP: owner lookup = O(1)
- `AllFRs` — полный список FR из PRD, добавляется в YAML frontmatter для программной проверки FR coverage (Party Mode #5)

### Decision 3: Волновой оркестратор Phase 2

```go
// plan/orchestrator.go
type WaveResult struct {
    Wave    int
    Results []EpicResult
    Failed  []string // epic IDs с ошибками
}

type EpicResult struct {
    EpicID   string
    Output   string        // путь к записанному per-epic файлу
    Error    error
    Duration time.Duration
}

func RunPhase2(ctx context.Context, cfg *config.Config,
    plan *EpicPlan, waves [][]string,
    maxWorkers int, failPolicy string,
    epicFilter map[string]bool,
) ([]WaveResult, error)
```

**Паттерн worker pool (stdlib):**
```go
sem := make(chan struct{}, maxWorkers) // семафор
var wg sync.WaitGroup
for _, epicID := range wave {
    wg.Add(1)
    sem <- struct{}{} // блокируется при заполненном буфере
    go func(id string) {
        defer wg.Done()
        defer func() { <-sem }()
        // session.Execute(ctx, opts) для данного эпика
    }(epicID)
}
wg.Wait() // барьер синхронизации между волнами
```

**Edge case:** `MaxWorkers=1` — все сессии последовательно, без deadlock (Party Mode #7: обязательный тест).

**Барьеры:** Wave N+1 не стартует, пока все сессии Wave N не завершены. При `fail-fast` — первый error отменяет незавершённые сессии волны через `context.Cancel`. При `continue` — волна завершается, но следующая не стартует если есть failures.

### Decision 4: Расширение Runner — `ralph run --epics`

**MVP:** волновой порядок задач, но выполнение строго последовательное.

Runner получает второй scanner code path:
1. Проверяет наличие `sprint-tasks/epic_plan.md`
2. Если есть — читает DAG, строит волновой порядок (Kahn's algorithm)
3. Сканирует per-epic файлы (`sprint-tasks/epic-N-*.md`) в волновом порядке
4. Выполняет задачи последовательно (как существующий flow)

**Параллельное выполнение задач в runner = Growth feature** (требует git worktree isolation, переделка runner flow, merge conflict resolution). Задокументировано в `docs/roadmap-planner-improvements.md`.

### Decision 5: Review #2 — Summary-Based

```go
// plan/review2.go
type EpicSummary struct {
    EpicID     string
    TaskCount  int
    FRsCovered []string
    FileCount  int
    Sample     []string // первые min(5, taskCount/3) задач — масштабируемый размер
}
```

**Архитектура Review #2:**
1. Go-код собирает `EpicSummary` из каждого per-epic файла
2. Все summaries конкатенируются в один промпт → одна Claude-сессия
3. Claude проверяет: перекрытия задач между эпиками, пропущенные FR, ownership-нарушения
4. При ISSUES → retry только проблемных эпиков с per-epic feedback (Party Mode #6)
5. Auto-accept после исчерпания retry с предупреждением

**Sample size:** `min(5, taskCount/3)` — масштабируется: 3 задачи → 1 sample, 15 задач → 5 samples, 30 задач → 5 samples (cap). Избегает Lost in the Middle для больших эпиков (Party Mode #4).

### Decision 6: Config Extensions

Новые поля в `config.Config`:

```go
// config/config.go
type Config struct {
    // ... existing fields ...
    PlanMode       string `yaml:"plan_mode"`        // "bmad" | "single" | "auto"
    PlanMaxWorkers int    `yaml:"plan_max_workers"`  // default: 4
    PlanTimeout    int    `yaml:"plan_timeout"`      // секунды, default: 300 (5 мин)
    PlanFailPolicy string `yaml:"plan_fail_policy"`  // "fail-fast" | "continue"
    PlanMaxRetries int    `yaml:"plan_max_retries"`  // default: 2
    PlanOutputDir  string `yaml:"plan_output_dir"`   // default: "sprint-tasks"
}
```

**Валидация в `Validate()`:** `PlanMode` ∈ {`"bmad"`, `"single"`, `"auto"`}, `PlanFailPolicy` ∈ {`"fail-fast"`, `"continue"`}.

**Defaults через константы** (не inline literals):
```go
const (
    DefaultPlanMode       = "auto"
    DefaultPlanMaxWorkers = 4
    DefaultPlanTimeout    = 300
    DefaultPlanFailPolicy = "continue"
    DefaultPlanMaxRetries = 2
    DefaultPlanOutputDir  = "sprint-tasks"
)
```

**Breaking change:** `PlanMaxRetries` default 2 (было 1 в однофазном режиме) — задокументировать в changelog (Party Mode #1).

### Decision 7: CLI Flags

```
ralph plan [flags]
  --mode string          Plan mode: bmad, single, auto (default from config)
  --epics string         Comma-separated epic filter: "1,3" or "epic-1,epic-3"
  --single-phase         Force single-phase mode (FR19)
  --max-workers int      Max parallel Phase 2 sessions (overrides config)
  --fail-policy string   "fail-fast" or "continue" (overrides config)
  --timeout int          Phase 2 session timeout in seconds (overrides config)
```

**`--epics` поведение (Party Mode #2, #8, #9):**
- Принимает как номера (`1,3`) так и полные ID (`epic-1,epic-3`)
- Валидация против `epic_plan.md` — несуществующий ID → ошибка до запуска Phase 2
- Неудовлетворённая зависимость → явная ошибка (не auto-include зависимостей)
- Нормализация: `"3"` → `"epic-3"` перед поиском

### Decision 8: File Output Structure

```
sprint-tasks/
  epic_plan.md              # Phase 1 output (YAML frontmatter + Markdown)
  epic-1-config.md          # Phase 2 per-epic tasks
  epic-2-auth.md
  epic-3-api.md
  ...
```

**Формат имени:** `epic-{N}-{name}.md` где `{N}` = числовой ID, `{name}` = Epic.Name slug.

**`PlanOutputDir`** — отдельное поле конфига (не `PlanOutputPath`), default `"sprint-tasks"`. Директория создаётся при первом запуске. Не путать с `PlanOutputPath` для однофазного `sprint-tasks.md` (Party Mode #3).

**Конфликт форматов (FR26, Party Mode #10):**
- Если существует и `sprint-tasks.md` и `sprint-tasks/` — предупреждение в stderr
- `ralph run` автодетект: наличие `sprint-tasks/epic_plan.md` → двухфазный режим
- Обязательный тест: оба формата одновременно → корректное предупреждение

## Implementation Patterns

### 5.1 Парсинг YAML Frontmatter

**Файл:** `plan/epic.go`

```go
func ParseEpicPlan(content []byte) (*EpicPlan, error)
```

Алгоритм:
1. Split `content` по `---` — ожидается `["", yamlBlock, markdownBody]`
2. `yaml.Unmarshal(yamlBlock, &plan)` → `EpicPlan`
3. Возврат ошибки при: пустом YAML, отсутствии закрывающего `---`, невалидном YAML

**Edge cases:**
- Пустой frontmatter (`---\n---`) → ошибка "empty frontmatter"
- Отсутствие закрывающего `---` → ошибка "unclosed frontmatter"
- Markdown body начинается с `---` (h-rule) → парсер берёт ТОЛЬКО первые два `---`
- Non-YAML content между delimiters → `yaml.Unmarshal` вернёт ошибку

### 5.2 DAG: Валидация + Топологическая сортировка

**Файл:** `plan/validate.go`

Обе функции работают с одним графом — объединены в одном файле.

```go
func ValidateEpicPlan(plan *EpicPlan) error          // все проверки
func TopoWaves(plan *EpicPlan) ([][]string, error)   // self-contained: цикл = ошибка
```

**ValidateEpicPlan — 6 проверок:**
1. DAG acyclicity (Kahn's algorithm, ~30 строк)
2. Каждый `shared_file` имеет ровно 1 owner
3. Непустые `Description` у всех эпиков
4. Нет orphan-зависимостей (`depends_on` ссылается на существующий epic ID)
5. `AllFRs` ≠ пустой + union(`epic.FRs`) покрывает `AllFRs`
6. ID последовательные без пропусков: epic-1, epic-2, ... epic-N (FR3: MVP-порядок нумерации)

**TopoWaves — Kahn's algorithm:**
```go
// Возвращает [][]string: wave[0] = ["epic-1","epic-4"], wave[1] = ["epic-2"], ...
func TopoWaves(plan *EpicPlan) ([][]string, error) {
    inDegree := map[string]int{}      // epic_id → кол-во входящих рёбер
    dependents := map[string][]string{} // epic_id → кто от него зависит
    for _, e := range plan.Epics {
        inDegree[e.ID] += 0 // инициализация
        for _, dep := range e.DependsOn {
            inDegree[e.ID]++
            dependents[dep] = append(dependents[dep], e.ID)
        }
    }
    var waves [][]string
    for len(inDegree) > 0 {
        var wave []string
        for id, deg := range inDegree {
            if deg == 0 { wave = append(wave, id) }
        }
        if len(wave) == 0 { return nil, fmt.Errorf("plan: validate: cycle in DAG") }
        sort.Strings(wave) // детерминированный порядок
        waves = append(waves, wave)
        for _, id := range wave {
            delete(inDegree, id)
            for _, dep := range dependents[id] { inDegree[dep]-- }
        }
    }
    return waves, nil
}
```

`TopoWaves` self-contained: возвращает ошибку при цикле без precondition "сначала вызови Validate". Валидатор вызывает `TopoWaves` внутри себя.

### 5.3 Worker Pool + Failure Policy + Timeout

**Файлы:** `plan/pool.go` (worker pool), `plan/orchestrator.go` (оркестрация волн)

Worker pool вынесен в отдельный файл — разделение уровней абстракции (SRP fix #3).

**Worker pool (stdlib):**
```go
sem := make(chan struct{}, maxWorkers)    // семафор
results := make(chan EpicResult, len(wave)) // сбор результатов
var wg sync.WaitGroup
for _, epicID := range wave {
    wg.Add(1)
    sem <- struct{}{}
    go func(id string) {
        defer wg.Done()
        defer func() { <-sem }()
        // per-session timeout
        sessCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.PlanTimeout)*time.Second)
        defer cancel()
        result := runEpicSession(sessCtx, cfg, plan, id)
        results <- result
    }(epicID)
}
wg.Wait()
close(results)
// drain results
var epicResults []EpicResult
for r := range results { epicResults = append(epicResults, r) }
```

**Failure policy dispatch:**
- `fail-fast`: оркестратор создаёт `ctx, cancel := context.WithCancel(parentCtx)`. Первая ошибка → `cancel()` → незавершённые сессии получают `ctx.Done()`. Волна завершается (все goroutines финишируют), следующая НЕ стартует.
- `continue`: нет `cancel` по ошибке. Волна завершается полностью. Если `len(failed) > 0` — следующая волна НЕ стартует.

**Per-session timeout:** `context.WithTimeout` оборачивает каждый `session.Execute` — отдельный от worker pool cancellation. При timeout: `EpicResult.Error` содержит `context.DeadlineExceeded`.

**Edge case:** `MaxWorkers=1` — семафор буфер 1, все сессии последовательно, deadlock невозможен (обязательный тест).

### 5.4 Промпт-сборка (DRY — Единый Pipeline)

**Рефакторинг (DRY fix #1):** `config.AssemblePrompt` расширяется до `any` data type (вместо фиксированного `TemplateData`). `plan/` вызывает `config.AssemblePrompt(tmpl, data, replacements)` — удаляется inline assembly из `plan/plan.go` (~60 строк × 2).

**До (дублирование):**
- `config.AssemblePrompt()` — Stage 1 template + Stage 2 replacements + placeholder validation
- `plan.GeneratePrompt()` — копия того же pipeline (~60 строк)
- `plan.GenerateReviewPrompt()` — ещё одна копия

**После (единая точка):**
```go
// config/prompt.go — расширенная сигнатура
func AssemblePrompt(tmplText string, data any, replacements map[string]string) (string, error)
```

Все 5 промптов (plan, review, phase1, phase2, review2) вызывают `config.AssemblePrompt`. Дублированный `unreplacedPlaceholderRe` удаляется из `plan/plan.go` (DRY fix #2).

**Шаблоны:**
- `prompts/phase1.md` — input: PRD + Architecture, output: `epic_plan.md`. Проверить overlap с `plan.md`: если >70% совпадение → один шаблон с `{{if .EpicMode}}` (KISS fix #5)
- `prompts/phase2.md` — input: `epic_plan.md` + раздел PRD эпика + do-not-modify list, output: per-epic tasks
- `prompts/review2.md` — input: все `EpicSummary`, output: PASS/ISSUES + per-epic feedback

### 5.5 EpicSummary Сборка

**Файл:** `plan/review2.go`

```go
func BuildEpicSummaries(outputDir string, plan *EpicPlan) ([]EpicSummary, error)
```

Data extraction из per-epic файлов (парсинг Markdown, не LLM):
1. Для каждого эпика: открыть `epic-{N}-{name}.md`
2. Подсчитать задачи (по заголовкам `## Task`)
3. Извлечь `source:` строки → `FRsCovered`
4. Подсчитать уникальные файлы → `FileCount`
5. Первые `min(5, taskCount/3)` задач → `Sample`

Ошибка чтения per-epic файла → ошибка (не skip), т.к. пропущенный эпик = неполный Review #2.

### 5.6 Review #2 Retry Flow

**Файл:** `plan/review2.go`

```go
func RunReview2(ctx context.Context, cfg *config.Config,
    plan *EpicPlan, outputDir string, maxRetries int,
) error
```

Поток:
1. `BuildEpicSummaries()` → все summaries
2. `config.AssemblePrompt()` с `review2.md` шаблоном → промпт
3. `session.Execute()` → ответ: `PASS` или `ISSUES: epic-2: ..., epic-5: ...`
4. Если ISSUES — распарсить epic IDs + per-epic feedback
5. Перегенерировать ТОЛЬКО проблемные эпики (inject feedback в промпт Phase 2)
6. Повторить с шага 1 (до `maxRetries`)
7. После исчерпания retry → auto-accept с предупреждением в stderr

**Per-epic feedback injection:** проблемному эпику добавляется секция `## Review Feedback` в промпт Phase 2 с конкретными замечаниями от Review #2.

### 5.7 Format Autodetect + Dir Bootstrap + Conflict Warning

**Файлы:** `plan/orchestrator.go` (dir bootstrap), `plan/epic.go` (autodetect — SRP fix #2)

**Dir bootstrap (plan/orchestrator.go):**
```go
// Перед первой волной Phase 2
if err := os.MkdirAll(outputDir, 0o755); err != nil {
    return fmt.Errorf("plan: create output dir: %w", err)
}
```

**Format autodetect (plan/epic.go — перенесено из runner/, SRP fix #2):**
Формат плана — ответственность `plan/`, не `runner/`. Runner вызывает `plan.DetectFormat()`.
```go
// plan/epic.go
func DetectFormat(baseDir string) string {
    epicPlanPath := filepath.Join(baseDir, "sprint-tasks", "epic_plan.md")
    if _, err := os.Stat(epicPlanPath); err == nil {
        return "bmad" // двухфазный
    }
    return "single" // однофазный
}
```

**Направление зависимости:** `cmd/ralph → runner` и `cmd/ralph → plan` — runner не импортирует plan напрямую. `cmd/ralph/` вызывает `plan.DetectFormat()` и передаёт результат в runner.

**Conflict warning (cmd/ralph/):**
- Если `sprint-tasks.md` существует И `sprint-tasks/epic_plan.md` существует → предупреждение в stderr
- `ralph run` использует двухфазный формат (приоритет), warning информирует пользователя
- Обязательный тест: оба формата → warning + корректный выбор

**Семантика полей конфига (Clarity fix #6):**
- `PlanOutputPath` — путь к файлу single-phase (`sprint-tasks.md`)
- `PlanOutputDir` — путь к каталогу multi-phase (`sprint-tasks/`)

### 5.8 Atomic File Write

**Файл:** `plan/plan.go` (существующий `writeAtomic`)

Reuse для per-epic файлов без изменений. Prerequisite: `os.MkdirAll(outputDir)` (паттерн 5.7).

`writeAtomic` создаёт temp file в `filepath.Dir(path)` → для per-epic файлов `dir` = `sprint-tasks/` (уже создана в 5.7).

### 5.9 Error Aggregation

**Файл:** `plan/orchestrator.go`

```go
// Волна с несколькими ошибками
var waveErrs []error
for _, r := range epicResults {
    if r.Error != nil {
        waveErrs = append(waveErrs, fmt.Errorf("epic %s: %w", r.EpicID, r.Error))
    }
}
if len(waveErrs) > 0 {
    return fmt.Errorf("plan: wave %d: %w", waveIdx, errors.Join(waveErrs...))
}
```

`errors.Join` (Go 1.20+, stdlib) — поддерживает `errors.Is`/`errors.As` unwrap для каждой обёрнутой ошибки. Wrapping с `"plan: wave %d:"` для идентификации уровня.

### 5.10 `--epics` Фильтрация и Валидация

**Файлы:** `cmd/ralph/plan.go` (нормализация), `plan/orchestrator.go` (dependency check)

**Нормализация (CLI-слой):**
```go
func normalizeEpicIDs(raw string) []string {
    parts := strings.Split(raw, ",")
    var ids []string
    for _, p := range parts {
        p = strings.TrimSpace(p)
        if !strings.HasPrefix(p, "epic-") {
            p = "epic-" + p // "3" → "epic-3"
        }
        ids = append(ids, p)
    }
    return ids
}
```

**Валидация (plan/):**
1. Каждый ID существует в `EpicPlan.Epics` — иначе ошибка до Phase 2
2. Dependency check: для каждого filtered эпика проверить `DependsOn` — все зависимости должны быть в filter или уже завершены
3. Неудовлетворённая зависимость → явная ошибка (не auto-include)

### 5.11 Mode Dispatch (KISS fix #4)

**Файл:** `cmd/ralph/plan.go`

Логика выбора режима — в CLI-слое, не в `plan/` (KISS: policy принадлежит вызывающему коду). `plan.RunAuto()` удалён — `plan/` экспортирует только `plan.Run()` и `plan.RunTwoPhase()`.

```go
// cmd/ralph/plan.go — определение режима
mode := cfg.PlanMode // "auto" | "bmad" | "single"
if singlePhaseFlag { mode = "single" }

switch mode {
case "single":
    return plan.Run(ctx, cfg)
case "bmad":
    return plan.RunTwoPhase(ctx, cfg)
case "auto":
    // auto-detect: лёгкий pre-scan PRD (подсчёт FR-ID regex)
    frCount := countFRs(cfg.PlanInputs) // ~10 строк, CLI-local
    if frCount > config.DefaultAutoThresholdFRs {
        return plan.RunTwoPhase(ctx, cfg)
    }
    return plan.Run(ctx, cfg)
}
```

`plan.Run()` — без изменений (существующий код). `plan.RunTwoPhase()` — новый entry point для двухфазного flow.

### 5.12 Review #1 — Проверка `epic_plan.md` (FR12 gap fix)

**Файл:** `plan/review1.go`

```go
func RunReview1(ctx context.Context, cfg *config.Config,
    epicPlanContent string, maxRetries int,
) error
```

**Порядок проверок после Phase 1:**
1. `ParseEpicPlan()` — парсинг YAML frontmatter
2. `ValidateEpicPlan()` — Go-валидатор (детерминированный, 6 проверок). При ошибке → retry Phase 1 до `maxRetries`. Auto-accept **запрещён** для валидатора (Failure Mode #3)
3. `RunReview1()` — LLM-ревью `epic_plan.md` (проверяет семантику: осмысленность описаний, полнота декомпозиции). При ISSUES → retry Phase 1 до `maxRetries`. Auto-accept с предупреждением после исчерпания

**Промпт:** `prompts/review1.md` — input: `epic_plan.md` content, output: PASS/ISSUES

**Отличие от Review #2:** Review #1 проверяет один документ (epic_plan.md), Review #2 проверяет кросс-эпик consistency всех per-epic файлов.

### 5.13 Phase 1 Skip при существующем `epic_plan.md` (FR5 gap fix)

**Файл:** `plan/orchestrator.go` (в начале `RunTwoPhase`)

```go
func RunTwoPhase(ctx context.Context, cfg *config.Config) error {
    epicPlanPath := filepath.Join(cfg.PlanOutputDir, "epic_plan.md")

    // FR5: пропуск Phase 1 если epic_plan.md уже существует
    if _, err := os.Stat(epicPlanPath); err == nil {
        fmt.Fprintf(os.Stderr, "epic_plan.md exists, skipping Phase 1 (use --force-phase1 to regenerate)\n")
        // загрузить существующий план
        content, err := os.ReadFile(epicPlanPath)
        if err != nil { return fmt.Errorf("plan: read epic_plan: %w", err) }
        plan, err := ParseEpicPlan(content)
        if err != nil { return fmt.Errorf("plan: parse epic_plan: %w", err) }
        // валидация существующего плана (ошибка = нужна перегенерация)
        if err := ValidateEpicPlan(plan); err != nil {
            return fmt.Errorf("plan: existing epic_plan invalid: %w", err)
        }
        // сразу Phase 2
        return runPhase2AndReview(ctx, cfg, plan)
    }

    // Phase 1: генерация epic_plan.md
    // ...
}
```

**`--force-phase1`** = Post-MVP (FR5). В MVP: наличие файла = skip. Удаление файла вручную = перегенерация.

### 5.14 Progress Reporter (FR21/FR22 gap fix)

**Файл:** `plan/progress.go`

```go
// plan/progress.go
type ProgressReporter struct {
    mu     sync.Mutex
    writer io.Writer // stderr
}

func (p *ProgressReporter) PhaseStart(phase string)
func (p *ProgressReporter) WaveStart(wave int, epics []string)
func (p *ProgressReporter) EpicStatus(epicID, status string, elapsed time.Duration)
func (p *ProgressReporter) WaveDone(wave int, succeeded, failed int)
func (p *ProgressReporter) Failure(epicID string, exitCode int, reason string)
```

**Thread-safety:** `sync.Mutex` защищает все записи в stderr — параллельные goroutines не перемешивают строки.

**Формат вывода:**
```
Phase 1 | Generating epic_plan.md...
Phase 1 | Review #1: PASS
Phase 2 | Wave 0 | epic-1, epic-4: starting (2 workers)
Phase 2 | Wave 0 | epic-1: done (23s)
Phase 2 | Wave 0 | epic-4: done (31s)
Phase 2 | Wave 0 | 2/2 succeeded
Phase 2 | Wave 1 | epic-2: starting
Phase 2 | Wave 1 | epic-2: FAILED (exit 1): session timeout
Review 2 | Cross-epic check: PASS
```

**Диагностика при failure (FR22):** `Failure()` выводит имя эпика, exit code, и причину ошибки (`context.DeadlineExceeded` → "session timeout", `ExitError` → exit code + stderr snippet).

### 5.15 NFR5 — Контекст Phase 2 ≤50K (архитектурная гарантия)

Phase 2 контекст состоит из:
- `epic_plan.md` YAML frontmatter (~2-5K токенов для 10-20 эпиков)
- Раздел PRD одного эпика (~3-10K токенов)
- Промпт `phase2.md` (~2K токенов)
- Do-not-modify list (~1K токенов)

**Итого: ~8-18K токенов** — архитектурная изоляция (один эпик = малый контекст) обеспечивает ≤50K без программной проверки. Для MVP это достаточно — лимит 50K нарушается только при эпике с >40 FR (нереалистичный сценарий).

**Post-MVP:** добавить pre-flight проверку `len(prompt) > tokenLimit` → warning в stderr.

## Project Structure

### Обзор изменений

Все новые файлы — в существующих пакетах (`plan/`, `config/`, `cmd/ralph/`). Новых пакетов нет. Новых external dependencies нет.

### Структура файлов (NEW = новый, MOD = модифицирован)

```
plan/
  plan.go              — MOD: удалить inline prompt assembly, вызывать config.AssemblePrompt()
  plan_test.go         — MOD: тесты для обновлённых GeneratePrompt/GenerateReviewPrompt
  epic.go              — NEW: EpicPlan, Epic, ParseEpicPlan(), DetectFormat()
  epic_test.go         — NEW: парсинг frontmatter edge cases, DetectFormat
  validate.go          — NEW: ValidateEpicPlan() (5 проверок), TopoWaves() (Kahn's)
  validate_test.go     — NEW: coverage 100% — DAG cycles, orphan deps, ownership, FR coverage
  pool.go              — NEW: RunWave() — worker pool (WaitGroup + semaphore + channels)
  pool_test.go         — NEW: MaxWorkers=1 no deadlock, fail-fast cancel, continue policy
  orchestrator.go      — NEW: RunTwoPhase() — Phase 1 → validate → Review #1 → Phase 2 → Review #2
  orchestrator_test.go — NEW: full flow mock, partial failure, timeout, Phase 1 skip
  review1.go           — NEW: RunReview1() — LLM-ревью epic_plan.md (FR12)
  review1_test.go      — NEW: PASS/ISSUES parsing, retry flow
  review2.go           — NEW: EpicSummary, BuildEpicSummaries(), RunReview2(), retry flow
  review2_test.go      — NEW: summary building, PASS/ISSUES parsing, per-epic retry
  progress.go          — NEW: ProgressReporter — mutex-protected stderr writer (FR21/FR22)
  progress_test.go     — NEW: формат вывода, thread-safety, failure diagnostics
  prompts/
    plan.md            — существующий (без изменений)
    review.md          — существующий (без изменений)
    phase1.md          — NEW: Phase 1 промпт (проверить overlap с plan.md → возможно merge)
    phase2.md          — NEW: Phase 2 per-epic промпт
    review1.md         — NEW: Review #1 проверка epic_plan.md (FR12)
    review2.md         — NEW: Review #2 кросс-эпик проверка

config/
  config.go            — MOD: + PlanMode, PlanMaxWorkers, PlanTimeout, PlanFailPolicy,
                               PlanMaxRetries, PlanOutputDir поля + Validate() enum checks
  config_test.go       — MOD: тесты новых полей, defaults, enum validation
  constants.go         — MOD: + DefaultPlanMode, DefaultPlanMaxWorkers, DefaultPlanTimeout,
                               DefaultPlanFailPolicy, DefaultPlanMaxRetries, DefaultPlanOutputDir,
                               DefaultAutoThresholdFRs
  constants_test.go    — MOD: value tests для новых констант
  prompt.go            — MOD: AssemblePrompt() расширен до any data type (DRY fix #1)
  prompt_test.go       — MOD: тесты с any data

cmd/ralph/
  plan.go              — MOD: + --epics, --single-phase, --max-workers, --fail-policy, --timeout
                               + normalizeEpicIDs(), countFRs(), mode dispatch logic

runner/
  runner.go            — MOD: + epic scanner code path (wave-ordered task loading)
                               detectPlanFormat удалён — вызов plan.DetectFormat() из cmd/ralph/
  runner_test.go       — MOD: тесты epic scanner, format conflict warning
```

### Новые экспортируемые символы (public API)

**plan/**
| Символ | Тип | Описание |
|--------|-----|----------|
| `EpicPlan` | struct | YAML frontmatter модель epic_plan.md |
| `Epic` | struct | Один эпик в EpicPlan |
| `EpicSummary` | struct | Summary для Review #2 |
| `WaveResult` | struct | Результат одной волны |
| `EpicResult` | struct | Результат одного эпика |
| `ParseEpicPlan` | func | Парсинг YAML frontmatter |
| `DetectFormat` | func | Autodetect: "bmad" или "single" |
| `ValidateEpicPlan` | func | 5 проверок DAG |
| `TopoWaves` | func | Kahn's → волны epic IDs |
| `RunTwoPhase` | func | Entry point двухфазного flow |
| `RunWave` | func | Worker pool для одной волны |
| `RunReview1` | func | Review #1 epic_plan.md с retry |
| `BuildEpicSummaries` | func | Сборка summaries из per-epic файлов |
| `RunReview2` | func | Review #2 с retry |
| `ProgressReporter` | struct | Thread-safe прогресс в stderr |

**config/**
| Символ | Тип | Описание |
|--------|-----|----------|
| `DefaultPlanMode` | const | "auto" |
| `DefaultPlanMaxWorkers` | const | 4 |
| `DefaultPlanTimeout` | const | 300 |
| `DefaultPlanFailPolicy` | const | "fail-fast" |
| `DefaultPlanMaxRetries` | const | 2 |
| `DefaultPlanOutputDir` | const | "sprint-tasks" |
| `DefaultAutoThresholdFRs` | const | 50 |

### Зависимости между файлами (plan/)

```
orchestrator.go → pool.go (RunWave)
orchestrator.go → epic.go (EpicPlan, ParseEpicPlan)
orchestrator.go → validate.go (ValidateEpicPlan, TopoWaves)
orchestrator.go → review1.go (RunReview1)
orchestrator.go → review2.go (RunReview2)
orchestrator.go → progress.go (ProgressReporter)
orchestrator.go → plan.go (writeAtomic)
pool.go → epic.go (EpicResult)
pool.go → progress.go (ProgressReporter)
review1.go → epic.go (EpicPlan)
review2.go → epic.go (EpicPlan, EpicSummary)
validate.go → epic.go (EpicPlan)
progress.go → (stdlib only: sync, io, time, fmt)
epic.go → (stdlib only: yaml.v3, filepath, os)
```

### Межпакетные зависимости (без изменений в DAG)

```
cmd/ralph/ → plan/      (существующая)
cmd/ralph/ → runner/    (существующая)
cmd/ralph/ → config/    (существующая)
plan/      → session/   (существующая)
plan/      → config/    (существующая)
runner/    → session/   (существующая)
runner/    → config/    (существующая)
```

Новых межпакетных зависимостей нет. `runner/` НЕ импортирует `plan/` — `DetectFormat` вызывается из `cmd/ralph/`.

## Validation — FR/NFR Coverage

### FR Coverage (28/28)

| FR | Описание | Покрыто | Где |
|---|---|---|---|
| FR1 | Phase 1 → `epic_plan.md` | Да | D2, P5.4 (phase1.md) |
| FR2 | `epic_plan.md`: эпики, DAG, shared_files | Да | D2 (EpicPlan struct) |
| FR3 | Нумерация по приоритету MVP-first | Да | P5.2 (проверка 6: последовательные ID) |
| FR4 | Go-валидатор: DAG, ownership, retry | Да | P5.2 (6 проверок, 100% coverage) |
| FR5 | Skip Phase 1 при существующем epic_plan.md | Да | P5.13 (Phase 1 skip) |
| FR6 | Phase 2: параллельные сессии по волнам | Да | D3, P5.3 (worker pool) |
| FR7 | Phase 2 input: epic_plan + PRD section + do-not-modify | Да | D3, P5.4 (phase2.md) |
| FR8 | Per-epic файл совместим с sprint-tasks.md | Да | D4 (runner scanner) |
| FR9 | `--epics` фильтрует Phase 2 | Да | D7, P5.10 |
| FR10 | Повторный `--epics` перезаписывает ТОЛЬКО указанные | Да | P5.8 (writeAtomic) |
| FR11 | Timeout на Phase 2 сессию | Да | P5.3 (WithTimeout), D6 |
| FR12 | LLM-ревью #1 epic_plan.md с retry | Да | P5.12 (RunReview1) |
| FR13 | LLM-ревью #2 кросс-эпик после всех эпиков | Да | D5, P5.5, P5.6 |
| FR14 | Review #2: summary-метрики, не полные файлы | Да | D5 (EpicSummary, min(5, taskCount/3)) |
| FR15 | Auto-accept после исчерпания retry | Да | P5.6, P5.12, Failure Mode #2/#6 |
| FR16 | `ralph run` читает epic_plan.md, волновой порядок | Да | D4 |
| FR17 | `ralph run --epics` | Да | D7 |
| FR18 | Параллелизм ≤ max_workers | Да | D6, P5.3 (семафор) |
| FR19 | Failure policy: fail-fast / continue (default: continue) | Да | D6, P5.3 (исправлено на continue) |
| FR20 | `--single-phase` → однофазный режим | Да | D7, P5.11 |
| FR21 | Прогресс в stderr: фаза, волна, статус, время | Да | P5.14 (ProgressReporter) |
| FR22 | При failure: имя эпика, exit code, причина | Да | P5.14 (Failure method) |
| FR23 | Автодетект формата: epic_plan.md vs sprint-tasks.md | Да | P5.7 (DetectFormat) |
| FR24 | Малый проект → однофазный (threshold 50 FR) | Да | P5.11 (DefaultAutoThresholdFRs) |
| FR25 | Однофазный = текущий flow без изменений | Да | P5.11 (plan.Run()) |
| FR26 | Конфликт форматов → предупреждение | Да | D8, P5.7 |
| FR27 | Config: plan_mode, max_workers, max_retries | Да | D6 |
| FR28 | CLI приоритет над config | Да | D7, P5.11 |

### NFR Coverage (11/11)

| NFR | Описание | Покрыто | Где |
|---|---|---|---|
| NFR1 | ≥3x throughput при ≥4 эпиках | Да | D3, P5.3 |
| NFR2 | Timeout 5 мин, настраиваемый | Да | D6 (PlanTimeout=300) |
| NFR3 | Оркестрация не узкое место | Да | P5.2 (Kahn's), P5.3 (stdlib) |
| NFR4 | 3-20 эпиков без деградации | Да | D3, D6 (max_workers) |
| NFR5 | Контекст Phase 2 ≤50K | Да | P5.15 (архитектурная гарантия ~8-18K) |
| NFR6 | max_workers ограничивает параллелизм | Да | P5.3 (семафор) |
| NFR7 | Атомарная запись per-epic файлов | Да | P5.8 (writeAtomic) |
| NFR8 | Failure одной сессии не теряет другие | Да | Failure Mode #4, P5.9 |
| NFR9 | Валидатор: детерминированный, <1 сек | Да | P5.2 (Kahn's, 100% coverage) |
| NFR10 | Идемпотентный перезапуск | Да | P5.8, P5.10 |
| NFR11 | Graceful shutdown при Ctrl+C | Да | CC#5, Failure Mode #8 |

**Легенда:** D = Decision, P = Pattern, CC = Cross-Cutting Concern

**Результат:** 28/28 FR покрыты, 11/11 NFR покрыты. Пробелы закрыты паттернами 5.12-5.15.

## Completion

### Итог архитектуры

Двухфазный планировщик `ralph plan` расширяет существующий пакет `plan/` без новых зависимостей и без изменения межпакетного DAG.

**Ключевые решения:**
- Плоский `plan/` (SRP/KISS/DRY — Go circular import prohibition делает sub-package объективно хуже)
- YAML frontmatter + Markdown body для `epic_plan.md` (парсится `yaml.v3`, 0 новых deps)
- Worker pool: `sync.WaitGroup` + buffered channel semaphore (stdlib, не errgroup из x/sync)
- Kahn's algorithm для topological sort (~30 строк, self-contained)
- Go-валидатор: 6 проверок, 100% coverage, детерминированный, <1 сек
- Review #1 (epic_plan.md) + Review #2 (summary-based, кросс-эпик)
- `config.AssemblePrompt(any)` — единый prompt pipeline (DRY refactor)
- `DetectFormat()` в `plan/epic.go` (SRP: формат плана = ответственность plan/)
- Progress reporter с mutex-protected stderr
- `ralph run --epics`: волновой порядок, последовательное выполнение (параллельный runner = Growth)

**Новые файлы (plan/):** 16 файлов (8 .go + 8 _test.go) + 4 промпта
**Модифицированные файлы:** 10 (plan, config, cmd/ralph, runner)
**Новые экспортируемые символы:** 15 (plan/) + 7 (config/)
**FR/NFR coverage:** 28/28 + 11/11 = 100%

### Риски и митигации

| Риск | Вероятность | Митигация |
|------|-------------|-----------|
| Каскадная зависимость от Phase 1 | Высокая | Go-валидатор (6 проверок) + Review #1 + retry |
| Медленная сессия блокирует волну | Средняя | Per-session timeout + fail-fast policy |
| Self-refine ceiling Phase 1 | Средняя | Детерминированная Go-валидация (не LLM-refine) |
| Overhead для малых проектов | Низкая | Auto-detect threshold (50 FR), `--single-phase` |
| Thread-safety session.Execute | Низкая | Архитектурная гарантия: stateless, goroutine-local temps |

### Готовность к следующим фазам

- **Create Epics & Stories:** архитектура достаточна для декомпозиции на эпики и stories
- **Sprint Planning:** файловая структура и зависимости определены, story-level estimation возможна
- **Implementation:** все типы, функции, файлы, промпты специфицированы до уровня сигнатур

### SRP/KISS/DRY Audit Trail

| # | Принцип | Исправление | Где |
|---|---------|-------------|-----|
| 1 | DRY | `config.AssemblePrompt(any)` — единый pipeline | P5.4 |
| 2 | SRP | `DetectFormat()` → `plan/epic.go` | P5.7 |
| 3 | SRP | Worker pool → `plan/pool.go` | P5.3 |
| 4 | KISS | `RunAuto` удалён из plan/, dispatch в cmd/ | P5.11 |
| 5 | KISS | phase1.md vs plan.md — overlap check | P5.4 |
| 6 | Clarity | PlanOutputPath (файл) vs PlanOutputDir (каталог) | P5.7 |
