# bmad-ralph — Epic Breakdown: Двухфазное планирование ralph plan

**Author:** Степан
**Date:** 2026-03-10
**PRD:** docs/prd-plan-improvement.md
**Architecture:** docs/architecture-plan-improvement.md

---

## Контекстная валидация

### Загруженные документы

| Документ | Статус | Ключевой контент |
|----------|--------|-----------------|
| PRD | ✅ Загружен | 28 FR в 7 capabilities, 11 NFR, 5 user journeys, MVP scope |
| Architecture | ✅ Загружен | 8 решений (D1-D8), 15 паттернов (5.1-5.15), 100% FR/NFR coverage |
| UX Design | ○ Не применимо | CLI-инструмент без UI |

### Извлечённый технический контекст

**Из PRD:**
- Целевая задача: устранить bundle-задачи (48→80-100+ атомарных задач)
- Двухфазный flow: Phase 1 (breadth) → Review #1 → Phase 2 (depth, параллельно) → Review #2
- 5 user journeys: полное планирование, инкрементальное, автодетект, ревью с retry, точечная перегенерация
- Обратная совместимость: автодетект формата, `--single-phase` fallback
- CLI: `ralph plan --epics`, `ralph run --epics`

**Из Architecture:**
- Плоский `plan/` пакет (не sub-packages) — 16 новых файлов
- `EpicPlan` + `Epic` структуры с YAML frontmatter
- Kahn's algorithm для topological sort (~30 строк)
- Worker pool: `sync.WaitGroup` + channels (stdlib, не errgroup)
- Go-валидатор: 6 проверок, 100% coverage, детерминированный
- `config.AssemblePrompt(any)` — DRY refactor для 5 промптов
- `ProgressReporter` — mutex-protected stderr
- `DetectFormat()` в plan/epic.go
- `DefaultPlanFailPolicy = "continue"`, `DefaultAutoThresholdFRs = 50`

### Типы пользователей

- **Разработчик** (основной) — запускает `ralph plan` и `ralph run`
- Один тип пользователя, CLI-взаимодействие

---

## Инвентарь функциональных требований

### Capability 1: Декомпозиция на эпики (Phase 1)

| FR | Описание | Scope |
|---|---|---|
| FR1 | Phase 1 генерирует `epic_plan.md` из входных документов в одной Claude-сессии | MVP |
| FR2 | `epic_plan.md` содержит: эпики, DAG `depends_on[]`, `shared_files` с owner | MVP |
| FR3 | Эпики нумеруются по приоритету MVP-first; `--epics` переопределяет | MVP |
| FR4 | Go-валидатор: ацикличность DAG, ownership, непустые описания. Retry при провале | MVP |
| FR5 | Skip Phase 1 при существующем `epic_plan.md`; `--force-phase1` = Post-MVP | MVP (skip), Post-MVP (flag) |

### Capability 2: Генерация задач (Phase 2)

| FR | Описание | Scope |
|---|---|---|
| FR6 | Параллельные Claude-сессии по топологическим волнам | MVP |
| FR7 | Phase 2 input: `epic_plan.md` + раздел PRD + do-not-modify list → per-epic файл | MVP |
| FR8 | Формат per-epic совместим с `sprint-tasks.md` | MVP |
| FR9 | `--epics 1,3,5` ограничивает Phase 2 scope | MVP |
| FR10 | Повторный `--epics` перезаписывает ТОЛЬКО указанные файлы | MVP |
| FR11 | Настраиваемый timeout на Phase 2 сессию | MVP |

### Capability 3: Контроль качества (LLM-ревью)

| FR | Описание | Scope |
|---|---|---|
| FR12 | LLM-ревью #1 проверяет `epic_plan.md` с retry | MVP |
| FR13 | LLM-ревью #2 кросс-эпик проверка после ВСЕХ эпиков | MVP |
| FR14 | Ревью #2: summary-метрики + выборочные задачи, не полные файлы | MVP |
| FR15 | Auto-accept после исчерпания retry с предупреждением | MVP |

### Capability 4: Управление выполнением

| FR | Описание | Scope |
|---|---|---|
| FR16 | `ralph run` читает `epic_plan.md`, волновой порядок с барьером | MVP |
| FR17 | `ralph run --epics 1,3` — только указанные эпики | MVP |
| FR18 | Параллелизм ≤ `plan_max_workers` (default 4) | MVP |
| FR19 | Failure policy: `fail-fast` / `continue` (default: `continue`) | MVP |
| FR20 | `--single-phase` → однофазный режим | MVP |

### Capability 5: Прогресс и диагностика

| FR | Описание | Scope |
|---|---|---|
| FR21 | Прогресс в stderr: фаза, волна, статус, время | MVP |
| FR22 | При failure: имя эпика, exit code, причина | MVP |

### Capability 6: Обратная совместимость

| FR | Описание | Scope |
|---|---|---|
| FR23 | Автодетект: `epic_plan.md` → волновой, `sprint-tasks.md` → однофазный | MVP |
| FR24 | Малый проект (FR < threshold) → автоматически однофазный | MVP |
| FR25 | Однофазный = текущий flow без изменений | MVP |
| FR26 | Конфликт `sprint-tasks.md` + `sprint-tasks/` → предупреждение | MVP |

### Capability 7: Конфигурация

| FR | Описание | Scope |
|---|---|---|
| FR27 | `ralph.yaml`: `plan_mode`, `plan_max_workers`, `plan_max_retries` | MVP |
| FR28 | CLI приоритет над `ralph.yaml` | MVP |

**Итого:** 28 FR (27 MVP + 1 частично Post-MVP: FR5 `--force-phase1`)

---

## Структура эпиков

### Обзор

5 эпиков, 28 FR, линейный DAG с параллелизмом на Wave 3. Каждый эпик доставляет инкрементальную пользовательскую ценность.

```
Wave 0: Epic 1 (Foundation)
Wave 1: Epic 2 (Phase 1)        → depends_on: [epic-1]
Wave 2: Epic 3 (Phase 2)        → depends_on: [epic-2]
Wave 3: Epic 4 + Epic 5         → epic-4 depends_on: [epic-3]
         (параллельно)           → epic-5 depends_on: [epic-3]
```

### Epic 1: Фундамент — конфигурация, модель данных и валидация

**User Value:** Система понимает новые конфигурационные поля двухфазного режима и умеет парсить/валидировать `epic_plan.md` с DAG зависимостей.

**FR Coverage:** FR2, FR3, FR4, FR27

**Техническая основа (Architecture):**
- D1: Плоский `plan/` пакет — все новые файлы в существующем пакете
- D2: `EpicPlan` + `Epic` структуры с YAML frontmatter
- D6: Config extensions (PlanMode, PlanMaxWorkers, PlanTimeout, PlanFailPolicy, PlanMaxRetries, PlanOutputDir)
- P5.1: Парсинг YAML frontmatter с edge cases
- P5.2: DAG валидация (6 проверок) + Kahn's topological sort
- P5.4: DRY-рефакторинг `config.AssemblePrompt(any)`

**Файлы:**
- `config/prompt.go` (MOD) — AssemblePrompt() расширен до `any` (ПЕРВАЯ story — backward compat тесты до новых типов)
- `config/prompt_test.go` (MOD) — backward compatibility + any data tests
- `config/config.go` (MOD) — новые поля + Validate() enum checks
- `config/config_test.go` (MOD) — тесты новых полей, defaults, enum validation
- `config/constants.go` (MOD) — новые default-константы
- `config/constants_test.go` (MOD) — value tests для новых констант
- `plan/epic.go` (NEW) — EpicPlan, Epic, ParseEpicPlan()
- `plan/epic_test.go` (NEW) — парсинг frontmatter edge cases
- `plan/validate.go` (NEW) — ValidateEpicPlan(), TopoWaves()
- `plan/validate_test.go` (NEW) — coverage 100%: DAG cycles, orphan deps, ownership, FR coverage

**Dependencies:** нет

---

### Epic 2: Phase 1 — генерация плана эпиков с ревью

**User Value:** Разработчик запускает `ralph plan` → получает `epic_plan.md` — манифест проекта с DAG зависимостей, проверенный LLM-ревью #1.

**FR Coverage:** FR1, FR5, FR12, FR15 (частично — auto-accept для Review #1)

**Техническая основа (Architecture):**
- P5.12: RunReview1 — LLM-ревью epic_plan.md с retry
- P5.13: Phase 1 skip при существующем epic_plan.md
- P5.4: Промпт phase1.md через config.AssemblePrompt()

**Boundary:** Epic 2 создаёт `orchestrator.go` с `RunTwoPhase()` как entry point (Phase 1 flow + вызов `runPhase2AndReview()` stub). Epic 3 реализует `runPhase2AndReview()`.

**Файлы:**
- `plan/orchestrator.go` (NEW) — RunTwoPhase() entry point, Phase 1 flow, runPhase2AndReview() stub
- `plan/orchestrator_test.go` (NEW) — Phase 1 flow mock, Phase 1 skip, review retry
- `plan/review1.go` (NEW) — RunReview1()
- `plan/review1_test.go` (NEW) — PASS/ISSUES parsing, retry flow
- `plan/prompts/phase1.md` (NEW) — Phase 1 промпт
- `plan/prompts/review1.md` (NEW) — Review #1 промпт

**Dependencies:** Epic 1

---

### Epic 3: Phase 2 — параллельная генерация задач по волнам

**User Value:** Разработчик получает per-epic файлы с атомарными задачами, сгенерированные параллельно по топологическим волнам с прогрессом и диагностикой в stderr.

**FR Coverage:** FR6, FR7, FR8, FR9, FR10, FR11, FR18, FR19, FR21, FR22

**Техническая основа (Architecture):**
- D3: Волновой оркестратор с worker pool
- P5.3: Worker pool (WaitGroup + semaphore + channels) + failure policy + timeout
- P5.7: Format autodetect + dir bootstrap
- P5.8: Atomic file write (reuse writeAtomic)
- P5.9: Error aggregation (errors.Join)
- P5.10: --epics фильтрация и валидация
- P5.14: ProgressReporter (mutex-protected stderr)
- P5.15: NFR5 контекст ≤50K (архитектурная гарантия)

**Файлы:**
- `plan/pool.go` (NEW) — RunWave() worker pool
- `plan/pool_test.go` (NEW) — MaxWorkers=1 no deadlock, fail-fast cancel, continue policy
- `plan/orchestrator.go` (MOD) — реализация runPhase2AndReview() (заменяет stub из Epic 2)
- `plan/orchestrator_test.go` (MOD) — Phase 2 flow, partial failure, timeout
- `plan/progress.go` (NEW) — ProgressReporter
- `plan/progress_test.go` (NEW) — формат вывода, thread-safety, failure diagnostics
- `plan/prompts/phase2.md` (NEW) — Phase 2 per-epic промпт

**Dependencies:** Epic 2

---

### Epic 4: Кросс-эпик контроль качества

**User Value:** Система автоматически находит пересечения задач между эпиками, пропущенные FR и ownership-нарушения через LLM-ревью #2. Проблемные эпики перегенерируются с конкретным feedback.

**FR Coverage:** FR13, FR14, FR15 (остаток — auto-accept для Review #2)

**Техническая основа (Architecture):**
- D5: Review #2 summary-based с EpicSummary
- P5.5: EpicSummary сборка из per-epic файлов
- P5.6: Review #2 retry flow с per-epic feedback injection

**Файлы:**
- `plan/review2.go` (NEW) — EpicSummary, BuildEpicSummaries(), RunReview2()
- `plan/review2_test.go` (NEW) — summary building, PASS/ISSUES parsing, per-epic retry
- `plan/prompts/review2.md` (NEW) — Review #2 промпт

**Dependencies:** Epic 3

---

### Epic 5: Обратная совместимость и CLI-интеграция

**User Value:** Существующие проекты с `sprint-tasks.md` продолжают работать без изменений. Новые проекты автоматически используют двухфазный режим. `ralph run` бесшовно поддерживает оба формата.

**FR Coverage:** FR16, FR17, FR20, FR23, FR24, FR25, FR26, FR28

**Техническая основа (Architecture):**
- D4: Runner extension — wave-ordered task loading для `ralph run`
- D7: CLI flags (--epics, --single-phase, --max-workers, --fail-policy, --timeout)
- D8: File output structure (sprint-tasks/ directory)
- P5.7: DetectFormat() в plan/epic.go
- P5.11: Mode dispatch в cmd/ralph/plan.go

**Порядок stories от низкого к высокому риску:**
1. DetectFormat() — новая функция в существующем plan/epic.go
2. CLI flags — расширение cobra command в cmd/ralph/plan.go
3. Runner scanner — модификация Execute flow в runner/runner.go

**Файлы:**
- `plan/epic.go` (MOD) — DetectFormat()
- `plan/epic_test.go` (MOD) — DetectFormat tests
- `cmd/ralph/plan.go` (MOD) — CLI flags, normalizeEpicIDs(), countFRs(), mode dispatch
- `cmd/ralph/cmd_test.go` (MOD) — flag wiring tests
- `runner/runner.go` (MOD) — epic scanner code path (wave-ordered task loading)
- `runner/runner_test.go` (MOD) — epic scanner, format conflict warning

**Dependencies:** Epic 3

---

## Технический контекст эпиков

### Shared Files и Ownership

| Файл | Owner | Модифицируется в |
|------|-------|-----------------|
| `plan/epic.go` | Epic 1 | Epic 1 (создание), Epic 5 (DetectFormat) |
| `plan/orchestrator.go` | Epic 2 | Epic 2 (создание: RunTwoPhase + Phase 1 flow + stub), Epic 3 (реализация runPhase2AndReview) |
| `config/config.go` | Epic 1 | Epic 1 |
| `config/constants.go` | Epic 1 | Epic 1 |
| `config/prompt.go` | Epic 1 | Epic 1 |
| `cmd/ralph/plan.go` | Epic 5 | Epic 5 |
| `runner/runner.go` | Epic 5 | Epic 5 |

### Cross-Cutting Concerns по эпикам

- **Error wrapping**: все эпики следуют `fmt.Errorf("plan: op: %w", err)` — единый prefix pattern
- **Testing**: каждый эпик включает `*_test.go` для новых файлов, table-driven, 100% coverage для validate.go
- **Промпты**: каждый эпик с промптом вызывает `config.AssemblePrompt(any)` — зависимость от Epic 1
- **Thread-safety**: Epic 3 (worker pool) и Epic 4 (Review #2 retry) используют ProgressReporter из Epic 3
- **FR15 (auto-accept)**: общий паттерн, реализуется дважды — в Review #1 (Epic 2) и Review #2 (Epic 4). Поведение идентично
- **AssemblePrompt DRY risk**: рефакторинг `any` в Epic 1 — первая story, backward compat тесты до новых типов
- **Epic 5 — только MOD**: нет новых файлов, порядок stories по возрастанию интеграционного риска

### Architectural Invariants (все эпики)

1. `plan/` не импортирует `runner/`, `gates/`, `bridge/`
2. `os.Exit` только в `cmd/ralph/` — пакеты возвращают errors
3. Новых external dependencies = 0 (max 3 правило)
4. `config.Config` иммутабелен после парсинга
5. Atomic write через temp file + rename

---

## Epic 1: Фундамент — конфигурация, модель данных и валидация

**Goal:** Подготовить конфигурационную инфраструктуру, типы данных и валидатор для двухфазного планирования.

### Story 1.1: AssemblePrompt DRY-рефакторинг

As a разработчик,
I want единый `config.AssemblePrompt(any)` pipeline для всех промптов,
So that новые промпты двухфазного режима не дублируют логику сборки.

**Acceptance Criteria:**

**Given** существующий `config.AssemblePrompt` принимает конкретный тип `TemplateData`
**When** сигнатура расширяется до `AssemblePrompt(tmplText string, data any, replacements map[string]string) (string, error)`
**Then** все существующие вызовы в `plan/plan.go` продолжают работать без изменений
**And** новые вызовы с произвольными struct-типами (например, `Phase1Data`, `Phase2Data`) корректно рендерят шаблоны
**And** `unreplacedPlaceholderRe` проверка работает для любого data type
**And** существующие тесты в `config/prompt_test.go` проходят без изменений
**And** добавлены тесты с `any` data: map, custom struct, nil

**Prerequisites:** нет

**Technical Notes:**
- Architecture: P5.4 (DRY fix #1)
- Ключевое изменение: `text/template.New("").Parse(tmplText)` + `tmpl.Execute(buf, data)` — `data any` работает с любым типом
- Удалить дублированный `unreplacedPlaceholderRe` из `plan/plan.go` (DRY fix #2)
- Backward compat: существующие вызовы `AssemblePrompt(tmpl, templateData, replacements)` не ломаются, т.к. `TemplateData` удовлетворяет `any`

---

### Story 1.2: Config plan fields + константы + валидация

As a разработчик,
I want настраивать двухфазный режим через `ralph.yaml`,
So that параметры планирования (mode, workers, timeout, policy) конфигурируемы.

**Acceptance Criteria:**

**Given** `ralph.yaml` содержит новые поля `plan_mode`, `plan_max_workers`, `plan_timeout`, `plan_fail_policy`, `plan_max_retries`, `plan_output_dir`
**When** `config.Load()` парсит файл
**Then** поля заполняются корректными значениями

**Given** поля не указаны в `ralph.yaml`
**When** `config.Load()` применяет defaults
**Then** `PlanMode = "auto"`, `PlanMaxWorkers = 4`, `PlanTimeout = 300`, `PlanFailPolicy = "continue"`, `PlanMaxRetries = 2`, `PlanOutputDir = "sprint-tasks"`

**Given** `PlanMode = "invalid"`
**When** `config.Validate()` проверяет значение
**Then** возвращается ошибка с перечислением допустимых значений: `"bmad"`, `"single"`, `"auto"`

**Given** `PlanFailPolicy = "unknown"`
**When** `config.Validate()` проверяет значение
**Then** возвращается ошибка с допустимыми: `"fail-fast"`, `"continue"`

**And** все default-значения определены как экспортируемые константы в `config/constants.go`
**And** `DefaultAutoThresholdFRs = 50` — порог для auto-режима
**And** каждая новая константа имеет value test в `config/constants_test.go`

**Prerequisites:** нет

**Technical Notes:**
- Architecture: D6 (Config extensions), P5.11 (DefaultAutoThresholdFRs)
- FR27: plan_mode, plan_max_workers, plan_max_retries
- Паттерн: `applyPlanDefaults()` вызывается в `Load()` после YAML unmarshal
- Enum validation: switch + default → error (как существующий паттерн в Validate)

---

### Story 1.3: EpicPlan/Epic типы + ParseEpicPlan

As a разработчик,
I want парсить `epic_plan.md` с YAML frontmatter в Go-структуры,
So that Phase 2 и валидатор работают с типизированными данными.

**Acceptance Criteria:**

**Given** файл `epic_plan.md` с корректным YAML frontmatter между `---` разделителями
**When** `ParseEpicPlan(content)` вызывается
**Then** возвращается `*EpicPlan` с заполненными `Epics`, `SharedFiles`, `AllFRs`

**Given** пустой frontmatter (`---\n---`)
**When** `ParseEpicPlan(content)` вызывается
**Then** возвращается ошибка `"plan: parse: empty frontmatter"`

**Given** отсутствует закрывающий `---`
**When** `ParseEpicPlan(content)` вызывается
**Then** возвращается ошибка `"plan: parse: unclosed frontmatter"`

**Given** Markdown body содержит `---` (horizontal rule)
**When** `ParseEpicPlan(content)` вызывается
**Then** парсер берёт ТОЛЬКО первые два `---`, остальное игнорируется

**Given** невалидный YAML между delimiters
**When** `ParseEpicPlan(content)` вызывается
**Then** возвращается ошибка с wrapped `yaml.Unmarshal` error

**And** `EpicPlan` struct: `Epics []Epic`, `SharedFiles map[string]string`, `AllFRs []string`
**And** `Epic` struct: `ID string`, `Name string`, `Description string`, `DependsOn []string`, `FRs []string`
**And** YAML tags соответствуют snake_case: `yaml:"depends_on"`, `yaml:"shared_files"`, `yaml:"all_frs"`

**Prerequisites:** нет

**Technical Notes:**
- Architecture: D2 (Data Model), P5.1 (YAML frontmatter parsing)
- FR2: epic_plan.md содержит эпики, DAG, shared_files
- Алгоритм: split по `---` → `["", yamlBlock, markdownBody]` → `yaml.Unmarshal`
- Файл: `plan/epic.go` (NEW)

---

### Story 1.4: Go-валидатор DAG + TopoWaves

As a разработчик,
I want детерминированную валидацию `epic_plan.md` до запуска Phase 2,
So that ошибки в DAG ловятся мгновенно без LLM-вызовов.

**Acceptance Criteria:**

**Given** `EpicPlan` с циклом в DAG (epic-1 → epic-2 → epic-1)
**When** `ValidateEpicPlan(plan)` вызывается
**Then** возвращается ошибка `"plan: validate: cycle in DAG"`

**Given** `SharedFiles` с двумя owners для одного файла
**When** `ValidateEpicPlan(plan)` вызывается
**Then** возвращается ошибка с указанием файла и обоих owners

**Given** эпик с пустым `Description`
**When** `ValidateEpicPlan(plan)` вызывается
**Then** возвращается ошибка с указанием epic ID

**Given** `DependsOn` ссылается на несуществующий epic ID
**When** `ValidateEpicPlan(plan)` вызывается
**Then** возвращается ошибка `"plan: validate: orphan dependency"` с указанием ID

**Given** `AllFRs = ["FR1","FR2","FR3"]`, но union(epic.FRs) = ["FR1","FR2"]
**When** `ValidateEpicPlan(plan)` вызывается
**Then** возвращается ошибка с перечислением непокрытых FR: `"FR3"`

**Given** эпики с ID `epic-1, epic-3` (пропуск epic-2)
**When** `ValidateEpicPlan(plan)` вызывается
**Then** возвращается ошибка `"plan: validate: non-sequential IDs"`

**Given** валидный `EpicPlan` без циклов
**When** `TopoWaves(plan)` вызывается
**Then** возвращается `[][]string` с волнами: wave[0] = независимые эпики, wave[1] = зависящие от wave[0], и т.д.
**And** эпики внутри каждой волны отсортированы по `sort.Strings` (детерминизм)

**Given** `EpicPlan` с циклом
**When** `TopoWaves(plan)` вызывается
**Then** возвращается ошибка (self-contained, без precondition)

**And** `ValidateEpicPlan` вызывает `TopoWaves` внутри себя (проверка 1 = acyclicity)
**And** test coverage для `validate.go` = 100%
**And** все 6 проверок имеют отдельные тест-кейсы

**Prerequisites:** Story 1.3

**Technical Notes:**
- Architecture: P5.2 (DAG validation + Kahn's algorithm)
- FR3: последовательная нумерация, FR4: Go-валидатор
- Kahn's algorithm: ~30 строк, inDegree map + dependents map
- `TopoWaves` self-contained: возвращает ошибку при цикле без precondition
- Файл: `plan/validate.go` (NEW)

---

## Epic 2: Phase 1 — генерация плана эпиков с ревью

**Goal:** Разработчик запускает `ralph plan` → получает проверенный `epic_plan.md` с DAG зависимостей.

### Story 2.1: RunTwoPhase entry point + Phase 1 генерация

As a разработчик,
I want запустить Phase 1 через `plan.RunTwoPhase()`,
So that Claude генерирует `epic_plan.md` из входных документов.

**Acceptance Criteria:**

**Given** `cfg` с валидными `PlanInputs` и `PlanOutputDir`
**When** `RunTwoPhase(ctx, cfg)` вызывается
**Then** Phase 1 промпт собирается через `config.AssemblePrompt()` с шаблоном `phase1.md`
**And** `session.Execute(ctx, opts)` вызывается с собранным промптом
**And** результат парсится через `ParseEpicPlan()`
**And** валидируется через `ValidateEpicPlan()`
**And** записывается атомарно в `{PlanOutputDir}/epic_plan.md`
**And** вызывается `runPhase2AndReview()` (stub в этой story — возвращает nil)

**Given** `session.Execute` возвращает ошибку
**When** Phase 1 завершается с ошибкой
**Then** ошибка оборачивается `fmt.Errorf("plan: phase1: %w", err)`

**Given** `ParseEpicPlan` возвращает ошибку (невалидный YAML)
**When** Phase 1 результат некорректен
**Then** retry Phase 1 до `cfg.PlanMaxRetries`
**And** после исчерпания retry — ошибка (НЕ auto-accept для валидатора)

**And** промпт `phase1.md` создан: input = PRD + Architecture, output = YAML frontmatter с эпиками
**And** `orchestrator.go` содержит `RunTwoPhase()` как единственный entry point
**And** `runPhase2AndReview()` — unexported stub, возвращает nil

**Prerequisites:** Stories 1.1-1.4

**Technical Notes:**
- Architecture: P5.13 (Phase 1 flow), D2 (EpicPlan)
- FR1: Phase 1 генерирует epic_plan.md
- Файлы: `plan/orchestrator.go` (NEW), `plan/prompts/phase1.md` (NEW)
- Dir bootstrap: `os.MkdirAll(cfg.PlanOutputDir, 0o755)` перед записью
- Retry loop: Go-валидатор reject = retry (Failure Mode #3: auto-accept запрещён)

---

### Story 2.2: Review #1 + retry + auto-accept

As a разработчик,
I want LLM-ревью проверяло семантику `epic_plan.md`,
So that бессмысленные или неполные декомпозиции ловятся до Phase 2.

**Acceptance Criteria:**

**Given** `epic_plan.md` прошёл Go-валидатор
**When** `RunReview1(ctx, cfg, epicPlanContent, maxRetries)` вызывается
**Then** промпт `review1.md` собирается с содержимым `epic_plan.md`
**And** `session.Execute()` вызывается
**And** ответ парсится: `PASS` или `ISSUES: ...`

**Given** Review #1 возвращает `PASS`
**When** ответ распарсен
**Then** Phase 1 считается успешной, переход к Phase 2

**Given** Review #1 возвращает `ISSUES`
**When** retry ещё доступен
**Then** Phase 1 перегенерируется с feedback из ISSUES
**And** весь цикл (generate → validate → review) повторяется

**Given** Review #1 возвращает `ISSUES` после исчерпания retry
**When** `maxRetries` достигнут
**Then** auto-accept с предупреждением в stderr: `"review #1: auto-accepted after N retries"`
**And** переход к Phase 2

**And** промпт `review1.md` проверяет: осмысленность описаний, полнота декомпозиции, реалистичность DAG
**And** `RunReview1` вызывается из `RunTwoPhase` после Go-валидатора

**Prerequisites:** Story 2.1

**Technical Notes:**
- Architecture: P5.12 (RunReview1), FR12, FR15 (partial)
- Файлы: `plan/review1.go` (NEW), `plan/prompts/review1.md` (NEW)
- Auto-accept запрещён для Go-валидатора (Failure Mode #3), но разрешён для LLM-ревью (Failure Mode #2)
- Порядок: ParseEpicPlan → ValidateEpicPlan (hard fail) → RunReview1 (soft fail, auto-accept)

---

### Story 2.3: Phase 1 skip при существующем epic_plan.md

As a разработчик,
I want пропускать Phase 1 если `epic_plan.md` уже существует,
So that повторный `ralph plan` не перегенерирует эпики, а сразу переходит к Phase 2.

**Acceptance Criteria:**

**Given** файл `{PlanOutputDir}/epic_plan.md` существует
**When** `RunTwoPhase(ctx, cfg)` вызывается
**Then** Phase 1 пропускается
**And** сообщение в stderr: `"epic_plan.md exists, skipping Phase 1"`
**And** существующий файл загружается и парсится через `ParseEpicPlan()`
**And** валидируется через `ValidateEpicPlan()`
**And** при невалидном файле — ошибка `"plan: existing epic_plan invalid: ..."`
**And** при валидном — переход к Phase 2

**Given** файл `{PlanOutputDir}/epic_plan.md` НЕ существует
**When** `RunTwoPhase(ctx, cfg)` вызывается
**Then** Phase 1 запускается нормально

**And** `--force-phase1` = Post-MVP (не реализуется). Для перегенерации — удалить файл вручную

**Prerequisites:** Story 2.1

**Technical Notes:**
- Architecture: P5.13 (Phase 1 skip), FR5
- Проверка: `os.Stat(epicPlanPath)` — `err == nil` = файл существует
- Валидация обязательна даже для существующего файла (мог быть отредактирован вручную)

---

## Epic 3: Phase 2 — параллельная генерация задач по волнам

**Goal:** Разработчик получает per-epic файлы с задачами, сгенерированные параллельно с прогрессом в stderr.

### Story 3.1: ProgressReporter

As a разработчик,
I want видеть прогресс генерации в stderr,
So that я знаю текущую фазу, волну и статус каждого эпика.

**Acceptance Criteria:**

**Given** `ProgressReporter` создан с `io.Writer` (stderr)
**When** `PhaseStart("Phase 2")` вызывается
**Then** в writer записывается `"Phase 2 | ..."`

**When** `WaveStart(0, ["epic-1", "epic-4"])` вызывается
**Then** записывается `"Phase 2 | Wave 0 | epic-1, epic-4: starting (2 workers)"`

**When** `EpicStatus("epic-1", "done", 23*time.Second)` вызывается
**Then** записывается `"Phase 2 | Wave 0 | epic-1: done (23s)"`

**When** `WaveDone(0, 2, 0)` вызывается
**Then** записывается `"Phase 2 | Wave 0 | 2/2 succeeded"`

**When** `Failure("epic-2", 1, "session timeout")` вызывается
**Then** записывается `"Phase 2 | Wave 1 | epic-2: FAILED (exit 1): session timeout"`

**Given** два goroutine одновременно вызывают методы ProgressReporter
**When** записи происходят параллельно
**Then** строки НЕ перемешиваются (mutex protection)

**Prerequisites:** нет (может быть реализован параллельно с другими stories Epic 3)

**Technical Notes:**
- Architecture: P5.14, FR21, FR22
- `sync.Mutex` защищает все записи
- Failure diagnostics: `context.DeadlineExceeded` → "session timeout", `ExitError` → exit code + stderr snippet
- Файл: `plan/progress.go` (NEW)

---

### Story 3.2: Worker pool (RunWave)

As a разработчик,
I want параллельное выполнение Claude-сессий в рамках одной волны,
So that Phase 2 использует все доступные workers.

**Acceptance Criteria:**

**Given** волна с 4 эпиками и `maxWorkers = 2`
**When** `RunWave(ctx, wave, runFn, maxWorkers)` вызывается
**Then** одновременно запущено не более 2 goroutines
**And** все 4 эпика обработаны
**And** результаты собраны в `[]EpicResult`

**Given** `maxWorkers = 1`
**When** `RunWave` вызывается с любой волной
**Then** все сессии последовательно, deadlock невозможен

**Given** `failPolicy = "fail-fast"` и один эпик возвращает ошибку
**When** ошибка обнаружена
**Then** `context.Cancel()` отменяет незавершённые сессии
**And** волна завершается (все goroutines финишируют)
**And** `WaveResult.Failed` содержит ID проблемного эпика

**Given** `failPolicy = "continue"` и один эпик возвращает ошибку
**When** ошибка обнаружена
**Then** остальные сессии продолжают работу
**And** волна завершается полностью
**And** `WaveResult.Failed` содержит ID проблемного эпика

**Given** per-session timeout = `cfg.PlanTimeout` секунд
**When** сессия превышает timeout
**Then** `context.WithTimeout` отменяет сессию
**And** `EpicResult.Error` содержит `context.DeadlineExceeded`

**And** ошибки агрегируются через `errors.Join` (P5.9)
**And** `EpicResult.Duration` фиксирует время каждой сессии

**Prerequisites:** нет (может быть реализован параллельно с Story 3.1)

**Technical Notes:**
- Architecture: D3, P5.3, P5.9
- FR6, FR11, FR18, FR19
- Паттерн: `sem := make(chan struct{}, maxWorkers)` + `sync.WaitGroup`
- `runFn` — injectable function для тестируемости (mock session.Execute)
- Файл: `plan/pool.go` (NEW)

---

### Story 3.3: Phase 2 промпт + per-epic session

As a разработчик,
I want каждый эпик получал фокусированный промпт с контекстом только своего эпика,
So that Claude генерирует атомарные задачи без Lost in the Middle.

**Acceptance Criteria:**

**Given** эпик с `FRs = ["FR6", "FR7"]`, `DependsOn = ["epic-1"]`
**When** промпт Phase 2 собирается
**Then** промпт содержит: YAML frontmatter эпика, раздел PRD для FR6 и FR7, do-not-modify list
**And** промпт НЕ содержит FR других эпиков
**And** промпт собирается через `config.AssemblePrompt(phase2Template, phase2Data, replacements)`

**Given** per-epic сессия успешно завершается
**When** результат записывается
**Then** файл `{PlanOutputDir}/epic-{N}-{name}.md` создаётся атомарно (writeAtomic)
**And** формат совместим с существующим `sprint-tasks.md`

**Given** per-epic сессия завершается с ошибкой
**When** ошибка возвращается
**Then** `EpicResult.Error` содержит wrapped error
**And** ранее записанные per-epic файлы НЕ удаляются

**And** `runEpicSession()` — unexported функция в `orchestrator.go`
**And** do-not-modify list: файлы из `SharedFiles` где owner ≠ текущий эпик

**Prerequisites:** Stories 3.1, 3.2

**Technical Notes:**
- Architecture: P5.4, P5.8, P5.15
- FR7, FR8
- Контекст Phase 2: ~8-18K токенов (архитектурная гарантия ≤50K)
- Файлы: `plan/prompts/phase2.md` (NEW), `plan/orchestrator.go` (MOD)
- Dir bootstrap: `os.MkdirAll(outputDir, 0o755)` перед первой волной (P5.7)

---

### Story 3.4: Phase 2 оркестрация + --epics фильтрация

As a разработчик,
I want волновую оркестрацию Phase 2 с фильтрацией по `--epics`,
So that я могу генерировать задачи для всех или выбранных эпиков.

**Acceptance Criteria:**

**Given** `EpicPlan` с 5 эпиками в 3 волнах
**When** `runPhase2AndReview(ctx, cfg, plan)` вызывается (заменяет stub из Epic 2)
**Then** волны обрабатываются последовательно: Wave 0 → барьер → Wave 1 → барьер → Wave 2
**And** внутри волны — параллельно через `RunWave`
**And** ProgressReporter отображает прогресс каждой волны

**Given** `epicFilter = {"epic-1": true, "epic-3": true}`
**When** Phase 2 запускается с фильтром
**Then** обрабатываются ТОЛЬКО epic-1 и epic-3
**And** остальные эпики пропускаются

**Given** `epicFilter` содержит `"epic-5"`, но `epic-5` зависит от `"epic-3"` которого нет в фильтре
**When** фильтр валидируется
**Then** ошибка: `"plan: epic-5 depends on epic-3 which is not in filter"`
**And** Phase 2 НЕ стартует

**Given** `epicFilter` содержит несуществующий `"epic-99"`
**When** фильтр валидируется
**Then** ошибка: `"plan: unknown epic ID: epic-99"`

**Given** `failPolicy = "continue"` и одна сессия в Wave 1 failed
**When** Wave 1 завершается
**Then** следующая волна НЕ стартует
**And** ошибка содержит все failed epic IDs

**Given** повторный `--epics 3` при существующем `epic-3-api.md`
**When** Phase 2 запускается
**Then** `epic-3-api.md` перезаписывается атомарно
**And** файлы других эпиков НЕ затрагиваются

**Prerequisites:** Stories 3.2, 3.3

**Technical Notes:**
- Architecture: P5.3, P5.7, P5.9, P5.10
- FR6, FR9, FR10
- `runPhase2AndReview` заменяет stub из Story 2.1
- Dependency check: для filtered эпиков — все DependsOn должны быть в filter или иметь уже записанные per-epic файлы
- Error aggregation: `errors.Join` для волны с несколькими failures
- Файл: `plan/orchestrator.go` (MOD)

---

## Epic 4: Кросс-эпик контроль качества

**Goal:** Автоматическая проверка качества всех сгенерированных эпиков через LLM-ревью #2.

### Story 4.1: EpicSummary + BuildEpicSummaries

As a разработчик,
I want собрать summary-метрики из всех per-epic файлов,
So that Review #2 получает компактный обзор без полных файлов.

**Acceptance Criteria:**

**Given** `sprint-tasks/` содержит `epic-1-config.md` с 8 задачами, 3 FR, 12 уникальных файлов
**When** `BuildEpicSummaries(outputDir, plan)` вызывается
**Then** `EpicSummary` для epic-1: `TaskCount=8`, `FRsCovered=["FR2","FR3","FR4"]`, `FileCount=12`
**And** `Sample` содержит `min(5, 8/3)` = 2 первые задачи

**Given** per-epic файл с 30 задачами
**When** summary строится
**Then** `Sample` содержит `min(5, 30/3)` = 5 задач (cap)

**Given** per-epic файл с 3 задачами
**When** summary строится
**Then** `Sample` содержит `min(5, 3/3)` = 1 задачу

**Given** per-epic файл не найден (ошибка чтения)
**When** `BuildEpicSummaries` пытается открыть файл
**Then** возвращается ошибка (НЕ skip — пропущенный эпик = неполный Review #2)

**And** задачи считаются по заголовкам `## Task` в Markdown
**And** `FRsCovered` извлекаются из `source:` строк
**And** `FileCount` — уникальные файлы из всех задач

**Prerequisites:** нет (зависимость на per-epic файлы, но код = pure parsing)

**Technical Notes:**
- Architecture: D5 (EpicSummary), P5.5
- FR14: summary-метрики, не полные файлы
- Sample size: `min(5, taskCount/3)` — масштабируется, избегает Lost in the Middle
- Файл: `plan/review2.go` (NEW)

---

### Story 4.2: RunReview2 + retry + auto-accept

As a разработчик,
I want кросс-эпик LLM-ревью обнаруживало пересечения и пропуски между эпиками,
So that финальный набор задач целостный и полный.

**Acceptance Criteria:**

**Given** все EpicSummary собраны
**When** `RunReview2(ctx, cfg, plan, outputDir, maxRetries)` вызывается
**Then** промпт `review2.md` собирается со всеми summaries
**And** `session.Execute()` вызывается
**And** ответ парсится: `PASS` или `ISSUES: epic-2: ..., epic-5: ...`

**Given** Review #2 возвращает `PASS`
**When** ответ распарсен
**Then** Phase 2 считается успешной

**Given** Review #2 возвращает `ISSUES: epic-2: overlapping tasks with epic-3`
**When** retry доступен
**Then** ТОЛЬКО epic-2 перегенерируется с per-epic feedback: `## Review Feedback\noverlapping tasks with epic-3`
**And** Phase 2 НЕ перегенерирует epic-3 (если не упомянут в ISSUES)
**And** после перегенерации — новый `BuildEpicSummaries()` → новый Review #2

**Given** Review #2 возвращает `ISSUES` после исчерпания retry
**When** `maxRetries` достигнут
**Then** auto-accept с предупреждением: `"review #2: auto-accepted after N retries"`

**And** промпт `review2.md` проверяет: перекрытия задач, пропущенные FR, ownership-нарушения
**And** per-epic feedback injection: секция `## Review Feedback` добавляется в промпт Phase 2 проблемного эпика

**Prerequisites:** Story 4.1

**Technical Notes:**
- Architecture: P5.6, D5
- FR13, FR15 (rest)
- При retry — вызывается `RunWave` только для проблемных эпиков (reuse pool.go из Epic 3)
- Файлы: `plan/review2.go` (MOD — добавление RunReview2), `plan/prompts/review2.md` (NEW)

---

## Epic 5: Обратная совместимость и CLI-интеграция

**Goal:** `ralph run` бесшовно поддерживает оба формата. CLI flags управляют режимом планирования.

### Story 5.1: DetectFormat

As a разработчик,
I want автоматически определять формат плана,
So that `ralph run` выбирает правильный scanner без ручной настройки.

**Acceptance Criteria:**

**Given** директория содержит `sprint-tasks/epic_plan.md`
**When** `plan.DetectFormat(baseDir)` вызывается
**Then** возвращается `"bmad"`

**Given** директория НЕ содержит `sprint-tasks/epic_plan.md`
**When** `plan.DetectFormat(baseDir)` вызывается
**Then** возвращается `"single"`

**Given** директория не существует
**When** `plan.DetectFormat(baseDir)` вызывается
**Then** возвращается `"single"` (graceful fallback)

**Prerequisites:** нет

**Technical Notes:**
- Architecture: P5.7, FR23
- `os.Stat(epicPlanPath)` — `err == nil` = bmad, иначе single
- Файл: `plan/epic.go` (MOD)
- Направление зависимости: `cmd/ralph/` вызывает `plan.DetectFormat()`, передаёт результат в runner

---

### Story 5.2: CLI flags + mode dispatch

As a разработчик,
I want управлять режимом планирования через CLI flags,
So that CLI-параметры переопределяют `ralph.yaml`.

**Acceptance Criteria:**

**Given** `ralph plan --single-phase`
**When** mode dispatch определяет режим
**Then** вызывается `plan.Run(ctx, cfg)` (существующий однофазный flow)

**Given** `ralph plan --mode bmad`
**When** mode dispatch определяет режим
**Then** вызывается `plan.RunTwoPhase(ctx, cfg)`

**Given** `ralph plan` без flags, `plan_mode = "auto"`, PRD содержит 60 FR
**When** `countFRs(cfg.PlanInputs)` возвращает 60 (> DefaultAutoThresholdFRs=50)
**Then** вызывается `plan.RunTwoPhase(ctx, cfg)`

**Given** `ralph plan` без flags, `plan_mode = "auto"`, PRD содержит 30 FR
**When** `countFRs(cfg.PlanInputs)` возвращает 30 (≤ 50)
**Then** вызывается `plan.Run(ctx, cfg)` (однофазный)

**Given** `ralph plan --epics 1,3,epic-5`
**When** `normalizeEpicIDs("1,3,epic-5")` вызывается
**Then** возвращается `["epic-1", "epic-3", "epic-5"]`

**Given** `ralph plan --max-workers 2 --fail-policy fail-fast --timeout 600`
**When** flags парсятся
**Then** `cfg.PlanMaxWorkers = 2`, `cfg.PlanFailPolicy = "fail-fast"`, `cfg.PlanTimeout = 600`
**And** CLI значения переопределяют `ralph.yaml`

**And** `--single-phase` = shortcut для `--mode single`
**And** `countFRs()` — regex `FR-?\d+` подсчёт уникальных ID в input файлах (~10 строк)

**Prerequisites:** Stories 1.2 (config), 2.1 (RunTwoPhase)

**Technical Notes:**
- Architecture: D7, P5.11, FR20, FR24, FR25, FR28
- `plan.Run()` — без изменений (существующий код)
- Mode dispatch: switch в `cmd/ralph/plan.go`, не в `plan/`
- `normalizeEpicIDs`: `"3"` → `"epic-3"`, `"epic-3"` → `"epic-3"`
- Файл: `cmd/ralph/plan.go` (MOD)

---

### Story 5.3: Runner epic scanner + conflict warning

As a разработчик,
I want `ralph run` работал с двухфазным форматом (per-epic файлы),
So that задачи из per-epic файлов выполняются в волновом порядке.

**Acceptance Criteria:**

**Given** `sprint-tasks/epic_plan.md` существует с 3 эпиками в 2 волнах
**When** `ralph run` запускается (формат = "bmad")
**Then** runner сканирует per-epic файлы в волновом порядке
**And** задачи из wave[0] эпиков идут первыми, затем wave[1]
**And** внутри волны — задачи эпиков в порядке epic ID
**And** выполнение строго последовательное (как существующий flow)

**Given** `ralph run --epics 1,3`
**When** runner сканирует задачи
**Then** загружаются задачи ТОЛЬКО из epic-1 и epic-3

**Given** существует И `sprint-tasks.md` И `sprint-tasks/epic_plan.md`
**When** `ralph run` запускается
**Then** предупреждение в stderr: `"warning: both sprint-tasks.md and sprint-tasks/ exist, using two-phase format"`
**And** используется двухфазный формат (приоритет)

**Given** существует только `sprint-tasks.md` (старый формат)
**When** `ralph run` запускается
**Then** runner работает как раньше (без изменений)
**And** никаких предупреждений

**And** runner вызывает `plan.TopoWaves()` для определения порядка волн
**And** per-epic файлы парсятся через существующий `ScanTasks` (совместимый формат, FR8)

**Prerequisites:** Stories 5.1, 5.2

**Technical Notes:**
- Architecture: D4, D8, FR16, FR17, FR26
- Runner НЕ импортирует `plan/` — `cmd/ralph/` вызывает `plan.DetectFormat()` и передаёт format в runner
- Для TopoWaves: `cmd/ralph/` вызывает `plan.ParseEpicPlan` + `plan.TopoWaves`, передаёт порядок в runner
- Conflict warning: проверка в `cmd/ralph/` перед запуском runner
- Файлы: `runner/runner.go` (MOD), `cmd/ralph/plan.go` (MOD)

---

## FR Coverage Matrix

| FR | Описание | Epic | Story |
|---|---|---|---|
| FR1 | Phase 1 → epic_plan.md | 2 | 2.1 |
| FR2 | epic_plan.md: эпики, DAG, shared_files | 1 | 1.3 |
| FR3 | Нумерация по приоритету MVP-first | 1 | 1.4 |
| FR4 | Go-валидатор: DAG, ownership, retry | 1 | 1.4 |
| FR5 | Skip Phase 1 при существующем | 2 | 2.3 |
| FR6 | Параллельные сессии по волнам | 3 | 3.2, 3.4 |
| FR7 | Phase 2 input: epic_plan + PRD + do-not-modify | 3 | 3.3 |
| FR8 | Per-epic формат совместим с sprint-tasks.md | 3 | 3.3 |
| FR9 | --epics фильтрует Phase 2 | 3 | 3.4 |
| FR10 | Повторный --epics перезаписывает ТОЛЬКО указанные | 3 | 3.4 |
| FR11 | Timeout на Phase 2 сессию | 3 | 3.2 |
| FR12 | LLM-ревью #1 epic_plan.md с retry | 2 | 2.2 |
| FR13 | LLM-ревью #2 кросс-эпик | 4 | 4.2 |
| FR14 | Review #2: summary-метрики | 4 | 4.1 |
| FR15 | Auto-accept после исчерпания retry | 2, 4 | 2.2, 4.2 |
| FR16 | ralph run волновой порядок | 5 | 5.3 |
| FR17 | ralph run --epics | 5 | 5.3 |
| FR18 | Параллелизм ≤ max_workers | 3 | 3.2 |
| FR19 | Failure policy | 3 | 3.2 |
| FR20 | --single-phase | 5 | 5.2 |
| FR21 | Прогресс в stderr | 3 | 3.1 |
| FR22 | Failure diagnostics | 3 | 3.1 |
| FR23 | Автодетект формата | 5 | 5.1 |
| FR24 | Малый проект → однофазный | 5 | 5.2 |
| FR25 | Однофазный = текущий flow | 5 | 5.2 |
| FR26 | Конфликт форматов → предупреждение | 5 | 5.3 |
| FR27 | Config: plan_mode, max_workers, max_retries | 1 | 1.2 |
| FR28 | CLI приоритет над config | 5 | 5.2 |

**Результат:** 28/28 FR покрыты. Ни одного пропуска.

---

## Architecture Integration Validation

- ✅ Все 8 решений (D1-D8) реализованы в stories
- ✅ Все 15 паттернов (P5.1-P5.15) упомянуты в Technical Notes
- ✅ Error wrapping: `fmt.Errorf("plan: op: %w", err)` во всех stories
- ✅ 100% test coverage для validate.go (Story 1.4)
- ✅ Backward compatibility: существующий `plan.Run()` без изменений (Story 5.2)
- ✅ No new external dependencies
- ✅ `plan/` не импортирует `runner/`

## Summary

| Epic | Stories | FR покрыто | Файлы |
|------|---------|-----------|-------|
| 1. Фундамент | 4 (1.1-1.4) | FR2,3,4,27 | 10 (5 source + 5 test) |
| 2. Phase 1 | 3 (2.1-2.3) | FR1,5,12,15* | 6 (4 source + 2 промпта) |
| 3. Phase 2 | 4 (3.1-3.4) | FR6-11,18,19,21,22 | 7 (3 source + 3 test + 1 промпт) |
| 4. Review #2 | 2 (4.1-4.2) | FR13,14,15* | 3 (1 source + 1 test + 1 промпт) |
| 5. Backward Compat | 3 (5.1-5.3) | FR16,17,20,23-26,28 | 6 (MOD only) |
| **Итого** | **16 stories** | **28/28 FR** | **32 файла** |

---

_Для реализации: используйте `create-story` workflow для генерации детальных планов из этого epic breakdown._
