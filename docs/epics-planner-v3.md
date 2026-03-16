# bmad-ralph — Epics: Planner v3

**Author:** Степан
**Date:** 2026-03-13
**PRD:** `docs/prd-planner-v3.md` (45 FR, 31 NFR)
**Tech-Spec:** `docs/sprint-artifacts/tech-spec-planner-v3.md` (7 фаз, 20 задач)

---

## Overview

Planner v3 — глубокий рефакторинг планировщика ralph: от неэффективных AI-ревью каруселей к архитектуре "deterministic validation → max 1 AI review → incremental patch → interleaved execution → exhaustive observability".

**Входные документы:**
- PRD planner v3 — 45 FR в 8 областях, 31 NFR в 8 категориях
- Tech-spec planner v3 — 4 архитектурных решения (AD-1..AD-4), 7 фаз, 20 задач, ~70 AC
- Architecture v2 — общая архитектура проекта (dependency direction, patterns)

**Ключевые архитектурные решения:**
- AD-1: RunInterleaved в cmd/ralph/ (SRP — plan/ только планирует)
- AD-2: CodeContext extraction в cmd/ralph/ (KISS — text-based, без AST)
- AD-3: runPhase() — единый DRY-цикл generate→validate→review→patch→fallback
- AD-4: Промпты — допустимое дублирование (KISS > DRY)

**Dependency direction (строго top-down):**
```
cmd/ralph/plan.go → plan/, knowledge/, runner/ (через RunnerFunc)
plan/ → session/, config/
knowledge/ — leaf (нет внутренних зависимостей)
```

---

## Functional Requirements Inventory

**Статусы:** `NEW` — новое для v3 | `REFACTOR` — существует, рефакторится | `EXISTS` — уже реализовано, без изменений | `POST-MVP` — отложено

### Генерация плана (FR1-FR7)

| FR | Описание | Статус | Tech-spec Task |
|----|---------|--------|----------------|
| FR1 | Однофазный режим (single doc) | REFACTOR | 3.1 (runPhase) |
| FR2 | Двухфазный режим (epic-plan + per-epic tasks) | REFACTOR | 3.1 (runPhase) |
| FR3 | Автоопределение режима по количеству FR | EXISTS | — |
| FR4 | CLI `--input FILE:ROLE` (несколько) | EXISTS | — |
| FR5 | Автодискавери BMad-документов в docs/ | EXISTS | — |
| FR6 | Merge с существующим планом (`--merge`) | EXISTS | — |
| FR7 | Параллельная генерация задач (MaxConcurrency) | EXISTS | — |

### Детерминистическая валидация (FR8-FR12)

| FR | Описание | Статус | Tech-spec Task |
|----|---------|--------|----------------|
| FR8 | 9 структурных проверок epic-plan (YAML, DAG, ID, interfaces) | NEW | 1.1 |
| FR9 | 6 структурных проверок tasks (атомарность, source refs, SETUP order) | NEW | 1.2 |
| FR10 | Авто-перегенерация при провале (до PlanMaxRetries) | NEW | 1.3 |
| FR11 | Отключение валидации через config | NEW | 1.3, 2.1 |
| FR12 | Cross-epic dependency consistency | NEW | 1.1 (check #8) |

### AI-ревью и патч (FR13-FR17)

| FR | Описание | Статус | Tech-spec Task |
|----|---------|--------|----------------|
| FR13 | Spec anchoring (ревью против PRD, не прошлых замечаний) | NEW | 3.2 |
| FR14 | Инкрементальный патч вместо перегенерации | NEW | 3.3 |
| FR15 | Post-patch re-validation | NEW | 3.4 |
| FR16 | Fallback на перегенерацию при неудаче патча | NEW | 3.4 |
| FR17 | Max 1 AI-ревью цикл — гарантированная терминация | REFACTOR | 3.1 |

### Reasoning и промпты (FR18-FR20)

| FR | Описание | Статус | Tech-spec Task |
|----|---------|--------|----------------|
| FR18 | Настраиваемые уровни reasoning (xhigh/high) | NEW | 2.2 |
| FR19 | Автоопределение стека по маркерным файлам | EXISTS | — |
| FR20 | Явный `--stack` flag | EXISTS | — |

### Interleaved Execution (FR21-FR27)

| FR | Описание | Статус | Tech-spec Task |
|----|---------|--------|----------------|
| FR21 | Волновой режим `--interleaved` | NEW | 6.5, 6.7 |
| FR22 | Frozen epic-plan + задачи волнами по DAG | NEW | 6.5 |
| FR23 | CodeContext extraction после волны | NEW | 6.3 |
| FR24 | Context budget (default ~2000 токенов) | NEW | 6.3, 2.1 |
| FR25 | Knowledge Bridge (LEARNINGS.md, ralph-*.md) | NEW | 6.1, 6.2 |
| FR26 | Wave failure: retry/skip/abort | NEW | 6.6 |
| FR27 | Восстановительные точки перед волной | NEW | 6.6 |

### Observability и метрики (FR28-FR37)

| FR | Описание | Статус | Tech-spec Task |
|----|---------|--------|----------------|
| FR28 | PhaseResult для каждой фазы | NEW | 4.1 |
| FR29 | Cost breakdown по фазам | NEW | 4.1 |
| FR30 | Структурные метрики (CPL, Fanout, Density, Gini) | NEW | 4.2 |
| FR31 | JSONL экспорт (OTel GenAI naming) | NEW | 4.3 |
| FR32 | `--metrics-output` CLI flag | NEW | 4.4 |
| FR33 | Prompt hash tracking | NEW | 4.3 |
| FR34 | PlanQualityScore (weighted composite) | POST-MVP | — |
| FR35 | Скользящее среднее + anomaly detection | POST-MVP | — |
| FR36 | Wave-level progress events | NEW | 4.4, 6.5 |
| FR37 | Финальный отчёт в stdout | NEW | 4.4 |

### Конфигурация и CLI (FR38-FR41)

| FR | Описание | Статус | Tech-spec Task |
|----|---------|--------|----------------|
| FR38 | Sensible defaults (zero-config) | REFACTOR | 2.1 |
| FR39 | CLI flags переопределяют config | EXISTS | — |
| FR40 | Headless режим `--no-interactive` | NEW | 6.7 |
| FR41 | Exit codes: 0/1/2/3 | NEW | 6.7 |

### Надёжность и восстановление (FR42-FR45)

| FR | Описание | Статус | Tech-spec Task |
|----|---------|--------|----------------|
| FR42 | Crash recovery через EpicState + git tags | NEW | 6.6 |
| FR43 | Graceful degradation (Claude API, git, disk) | NEW | 3.1 (AC-3.1.6) |
| FR44 | Legacy artifact detection (v1/v2) | NEW | 7.1 |
| FR45 | Knowledge Bridge A/B measurement | NEW | 6.2 |

### Сводка по статусам

| Статус | Количество | Нужны стори? |
|--------|-----------|-------------|
| NEW | 31 | Да |
| REFACTOR | 4 (FR1, FR2, FR17, FR38) | Да (часть других стори) |
| EXISTS | 8 (FR3-7, FR19-20, FR39) | Нет |
| POST-MVP | 2 (FR34, FR35) | Нет |
| **В scope стори** | **35** | — |

**Scope уточнения (из tech-spec, Post-MVP):**
- FR34 (PlanQualityScore composite) → post-MVP, raw metrics в MVP
- FR35 (trend metrics, anomaly detection) → post-MVP, пользователь делает через jq
- InterfaceConsistency = 0.0 placeholder в MVP

---

## FR Coverage Map

| Epic | FR покрытие | Стори |
|------|------------|-------|
| Epic 1: Deterministic Validation & Config | FR8-12, FR18, FR38 (7) | 5 |
| Epic 2: Smart Planning Flow | FR1-2, FR13-17, FR43 (8) | 5 |
| Epic 3: Exhaustive Observability | FR28-33, FR36-37 (8) | 4 |
| Epic 4: Interleaved Execution | FR21-27, FR40-42, FR45 (11) | 7 |
| Epic 5: Production Readiness | FR44 (1) | 2 |
| **Итого** | **35 FR** | **23 стори** |

---

## Epic 1: Deterministic Validation & Config Foundation

**User Value:** Ralph plan мгновенно ловит структурные ошибки (YAML, DAG циклы, дублирующиеся ID, битые зависимости) за 0 токенов и <1 секунду. Разработчик видит конкретные ошибки с подсказками для фикса вместо непонятных AI-hallucinations. Плюс: настраиваемые уровни reasoning для оптимизации cost/quality.

**FR покрытие:** FR8, FR9, FR10, FR11, FR12, FR18, FR38
**Tech-spec:** Фазы 1 + 2
**Зависимости:** нет (можно начинать сразу)

### Story 1.1: ValidateEpicPlan — 9 structural checks

As a developer,
I want ralph plan to validate epic-plan structure with 9 deterministic checks,
So that YAML errors, DAG cycles, and ID conflicts are caught instantly without spending AI tokens.

**Acceptance Criteria:**

**Given** valid epic-plan YAML content
**When** ValidateEpicPlan is called
**Then** returns empty ValidationError slice

**Given** epic-plan with YAML parse error
**When** ValidateEpicPlan is called
**Then** returns ValidationError with Field="yaml_parse" and Fatal=true

**Given** epic-plan with cyclic dependencies (A→B→C→A)
**When** ValidateEpicPlan is called
**Then** returns ValidationError with Field="dag_cycle" and Fatal=true

**And** each of 9 checks has dedicated table-driven test case
**And** checks 1-7 are Fatal=true, checks 8-9 are Fatal=false
**And** Fix field contains actionable hint (non-empty string)
**And** repeated calls with same input produce identical result (determinism)

**Tech-spec:** Task 1.1 (AC-1.1.1..AC-1.1.5)
**Prerequisites:** none
**Файлы:** `plan/validate.go`, `plan/validate_test.go`

---

### Story 1.2: ValidateTasksPlan — 6 structural checks

As a developer,
I want ralph plan to validate per-epic tasks with 6 deterministic checks,
So that missing source refs, oversized tasks, and duplicate descriptions are caught before AI review.

**Acceptance Criteria:**

**Given** valid tasks content with `- [ ]` items and `source:` fields
**When** ValidateTasksPlan is called with matching inputFiles
**Then** returns empty ValidationError slice

**Given** tasks content without any `- [ ]` line
**When** ValidateTasksPlan is called
**Then** returns ValidationError with Field="task_parse" and Fatal=true

**And** each of 6 checks has dedicated table-driven test case
**And** checks 1-3 are Fatal=true, checks 4-6 are Fatal=false
**And** determinism: repeated calls produce identical result

**Tech-spec:** Task 1.2 (AC-1.2.1..AC-1.2.4)
**Prerequisites:** none (parallel with Story 1.1)
**Файлы:** `plan/validate.go`, `plan/validate_test.go`

---

### Story 1.3: Validation integration into plan flow

As a developer,
I want validation to run automatically after every generation,
So that fatal errors trigger regeneration and non-fatal warnings feed into AI review.

**Acceptance Criteria:**

**Given** runGenerate() produces plan content
**When** ValidateFn returns fatal errors
**Then** system regenerates with validation feedback (up to MaxRetries)

**Given** runGenerate() produces plan content
**When** ValidateFn returns non-fatal warnings only
**Then** warnings are included in review prompt as context

**Given** config.PlanValidationEnabled = false
**When** plan runs
**Then** validation is skipped entirely

**And** single-phase: generate → ValidateTasksPlan → if fatal, regenerate
**And** two-phase epic-plan: generate → ValidateEpicPlan → if fatal, regenerate
**And** max 2 validation-retries (separate from review retries)

**Tech-spec:** Task 1.3 (AC-1.3.1..AC-1.3.6)
**Prerequisites:** Story 1.1, Story 1.2
**Файлы:** `plan/plan.go`

---

### Story 1.4: Config fields + defaults for v3

As a developer,
I want all new v3 config fields to have sensible defaults,
So that `ralph plan` works without any config changes (zero-config).

**Acceptance Criteria:**

**Given** empty .ralph.yaml
**When** config.Load() runs
**Then** PlanValidationEnabled=true, PlanReasoningGenerate="xhigh", PlanReasoningReview="xhigh", PlanContextBudget=2000, PlanMetricsOutput="plan-metrics.jsonl", PlanMaxRetries=1

**Given** PlanReasoningGenerate set to "invalid"
**When** config.Validate() runs
**Then** returns validation error

**And** exported constants: DefaultPlanValidationEnabled, DefaultPlanReasoningGenerate, DefaultPlanReasoningReview, DefaultPlanContextBudget, DefaultPlanMetricsOutput, DefaultPlanMaxRetries
**And** PlanContextBudget > 0 required when PlanInterleaved=true

**Tech-spec:** Task 2.1 (AC-2.1.1..AC-2.1.4)
**Prerequisites:** none
**Файлы:** `config/config.go`, `config/config_test.go`

---

### Story 1.5: Reasoning level in session

As a developer,
I want to configure extended thinking level (xhigh/high) per session,
So that critical phases use deeper reasoning while fast phases save tokens.

**Acceptance Criteria:**

**Given** session.Options with ReasoningLevel=""
**When** buildArgs() runs
**Then** no --thinking-budget flag in args

**Given** session.Options with ReasoningLevel="xhigh"
**When** buildArgs() runs
**Then** args contain `--thinking-budget xhigh`

**And** existing session tests pass unchanged (backward compat)

**Tech-spec:** Task 2.2 (AC-2.2.1..AC-2.2.3)
**Prerequisites:** none
**Файлы:** `session/session.go`, `session/session_test.go`

---

## Epic 2: Smart Planning Flow with Patch

**User Value:** Ralph plan выполняет однопроходный цикл: generate → validate → review → patch → fallback. Max 1 AI-ревью за run — гарантированная терминация. Spec anchoring предотвращает feedback loops. Инкрементальный патч конкретных issues вместо полной перегенерации экономит токены и время.

**FR покрытие:** FR1, FR2, FR13, FR14, FR15, FR16, FR17, FR43
**Tech-spec:** Фаза 3 + Фаза 5
**Зависимости:** Epic 1 (validation + config + reasoning)

### Story 2.1: runPhase() — unified DRY cycle

As a developer,
I want a single runPhase() function handling the generate→validate→review→patch→fallback cycle,
So that there's no code duplication between single-phase and two-phase flows.

**Acceptance Criteria:**

**Given** phaseOpts with ValidateFn, ReviewFn, and PatchFn
**When** runPhase() executes
**Then** follows flow: generate → validate → review → patch (if issues) → post-patch validation → accept or fallback

**Given** review returns "OK" or only LOW severity
**When** runPhase() processes review result
**Then** content is accepted without patching

**And** runPhase() called from Run() (single-phase) and runTwoPhase() (epic-plan + tasks)
**And** no duplication of generate→validate→review logic
**And** PhaseResult filled correctly: all fields reflect what happened
**And** max 1 review cycle — no re-review after patch
**And** fallback: post-patch validation fails → full regeneration
**And** session errors (ExitError, context.Canceled) propagate up without retry

**Tech-spec:** Task 3.1 (AC-3.1.1..AC-3.1.6)
**Prerequisites:** Epic 1 complete
**Файлы:** `plan/plan.go`, `plan/prompt.go` (extracted generators), `plan/plan_test.go`

**Technical Notes:**
- Extract Generate*Prompt functions from plan.go → plan/prompt.go (SRP, plan.go ≤800 LOC)
- runGenerate() returns `(string, session.SessionMetrics, error)` for token flow into PhaseResult

---

### Story 2.2: Spec anchoring + MaxRetries=1

As a developer,
I want AI review to check plan against input documents (PRD, architecture),
So that review doesn't drift into feedback loops from previous review cycles.

**Acceptance Criteria:**

**Given** review prompt template
**When** rendered
**Then** contains "against input documents" / spec anchoring instruction

**Given** review prompt template
**When** rendered
**Then** does NOT contain placeholder for previous issues

**And** DefaultPlanMaxRetries = 1
**And** golden files updated for all review prompts

**Tech-spec:** Task 3.2 (AC-3.2.1..AC-3.2.4)
**Prerequisites:** Story 2.1
**Файлы:** `plan/prompts/review.md`, `plan/prompts/epic-review.md`, golden files

---

### Story 2.3: Patch prompts + functions

As a developer,
I want incremental patch prompts for fixing specific review issues,
So that the system patches targeted problems instead of regenerating the entire plan.

**Acceptance Criteria:**

**Given** review ISSUES output and current epic-plan content
**When** GenerateEpicPlanPatchPrompt is called
**Then** returns prompt with: patch contract (5 rules), current content, issues list

**Given** review ISSUES output and current tasks content
**When** GenerateTasksPatchPrompt is called
**Then** returns prompt with: patch contract, current content, issues, epicID

**And** patch prompts use StackHints if available
**And** two-stage assembly (template → strings.Replace)
**And** golden file tests for both prompts
**And** patch contract: CAN add/change mentioned; SHOULD NOT delete unmentioned; CANNOT change IDs without explicit request

**Tech-spec:** Task 3.3 (AC-3.3.1..AC-3.3.4)
**Prerequisites:** Story 2.1
**Файлы:** `plan/patch.go`, `plan/patch_test.go`, `plan/prompts/patch-epic-plan.md`, `plan/prompts/patch-tasks.md`

---

### Story 2.4: Wire patch into runPhase

As a developer,
I want patch functions wired into the runPhase cycle,
So that review issues trigger patching with post-patch validation and fallback.

**Acceptance Criteria:**

**Given** epic-plan review with CRITICAL issues
**When** runPhase processes
**Then** PatchFn = GenerateEpicPlanPatchPrompt → patch → post-patch ValidateEpicPlan

**Given** post-patch validation fails
**When** runPhase processes
**Then** fallback to full regeneration with review issues as feedback

**And** single-phase: PatchFn = nil (MVP: full regen)
**And** integration test: mock session returns issues → patch → accept

**Tech-spec:** Task 3.4 (AC-3.4.1..AC-3.4.4)
**Prerequisites:** Story 2.1, Story 2.3
**Файлы:** `plan/plan.go`, `plan/plan_test.go`

---

### Story 2.5: Prompt minimization + architectural instructions

As a developer,
I want optimized prompts with conditional examples and architectural instructions,
So that plans are higher quality while consuming fewer tokens.

**Acceptance Criteria:**

**Given** epic-plan prompt
**When** rendered
**Then** contains "forward-only layers" architectural instruction

**Given** epic-tasks prompt
**When** rendered
**Then** uses intermediate granularity ("assumes {package} provides {capability}"), not full signatures

**Given** plan.md prompt with IncludeExamples=false
**When** rendered
**Then** examples section is absent; prompt ≤100 lines

**And** critical rules at start, output format at end (positional optimization)
**And** golden files updated for all prompt variants (with/without examples)

**Tech-spec:** Task 5.1 (AC-5.1.1..AC-5.1.5)
**Prerequisites:** Story 2.1 (prompts used by runPhase)
**Файлы:** `plan/prompts/epic-plan.md`, `plan/prompts/epic-tasks.md`, `plan/prompts/plan.md`, golden files

---

## Epic 3: Exhaustive Observability

**User Value:** После каждого ralph plan разработчик видит полную картину: стоимость по фазам, качество плана (структурные метрики), prompt hash для tracking деградации, JSONL для анализа через jq и CI. Терминальный summary показывает ключевые цифры сразу.

**FR покрытие:** FR28, FR29, FR30, FR31, FR32, FR33, FR36, FR37
**Tech-spec:** Фаза 4
**Зависимости:** Epic 2 (PhaseResult из runPhase)

### Story 3.1: PhaseResult + RunMetrics types

As a developer,
I want structured types for collecting per-phase and per-run metrics,
So that every aspect of plan generation is measurable and exportable.

**Acceptance Criteria:**

**Given** 3 PhaseResults with known values
**When** AggregatePhases is called
**Then** TotalCostUSD, TotalInputTokens, CacheHitRate are mathematically correct

**Given** empty PhaseResult slice
**When** AggregatePhases is called
**Then** returns zero-value RunMetrics without panic

**And** all PhaseResult fields are JSON-serializable (json.Marshal succeeds)
**And** CacheHitRate = Σ CacheReadTokens / (Σ CacheReadTokens + Σ InputTokens)

**Technical Notes:**
- Token flow: `session.Execute()` → `SessionResult.SessionMetrics` → `PhaseResult` fields
- `runGenerate()` signature: `(string, session.SessionMetrics, error)`

**Tech-spec:** Task 4.1 (AC-4.1.1..AC-4.1.4)
**Prerequisites:** Epic 2 complete (runPhase produces PhaseResults)
**Файлы:** `plan/metrics.go`, `plan/metrics_test.go`

---

### Story 3.2: Structural metrics

As a developer,
I want plan quality metrics computed from DAG structure,
So that I can assess plan quality objectively without AI tokens.

**Acceptance Criteria:**

**Given** DAG with no dependencies
**When** ComputeStructuralMetrics is called
**Then** CPL = 0

**Given** linear chain A→B→C→D
**When** ComputeStructuralMetrics is called
**Then** CPL = 3

**Given** equal task distribution [5, 5, 5] across waves
**When** Gini computed
**Then** = 0.0

**Given** skewed distribution [10, 1, 1]
**When** Gini computed
**Then** > 0.5

**And** pure function, no side effects
**And** InterfaceConsistency = 0.0 (placeholder for post-MVP)

**Tech-spec:** Task 4.2 (AC-4.2.1..AC-4.2.5)
**Prerequisites:** Story 3.1
**Файлы:** `plan/metrics.go`, `plan/metrics_test.go`

---

### Story 3.3: JSONL export + prompt hash

As a developer,
I want metrics exported as JSONL with OTel GenAI naming,
So that I can analyze plan runs with jq and integrate with monitoring.

**Acceptance Criteria:**

**Given** first SaveRunLog call for non-existent file
**When** SaveRunLog executes
**Then** file is created with one JSON line + newline

**Given** existing JSONL file
**When** SaveRunLog called again
**Then** appends one line (no overwrite)

**And** each JSONL line is valid JSON (json.Unmarshal succeeds)
**And** OTel naming: `gen_ai.usage.input_tokens`, `gen_ai.usage.output_tokens`, `gen_ai.usage.cache_read_tokens`
**And** PromptHash("same input") → same 8-char hex output (determinism)

**Tech-spec:** Task 4.3 (AC-4.3.1..AC-4.3.5)
**Prerequisites:** Story 3.1
**Файлы:** `plan/logging.go`, `plan/logging_test.go`

---

### Story 3.4: Terminal summary + --metrics-output CLI

As a developer,
I want a clear terminal summary after plan completion and a CLI flag for metrics path,
So that I can see key results immediately and configure metrics export for CI.

**Acceptance Criteria:**

**Given** completed plan run
**When** Run() finishes
**Then** stdout shows: epic count, task count, wave count, cost, time, cache hit rate, quality metrics

**Given** --metrics-output flag set to custom path
**When** plan runs
**Then** JSONL written to custom path (overrides config default)

**Given** no --metrics-output flag
**When** plan runs
**Then** uses config.PlanMetricsOutput default

**And** JSONL file contains PhaseResult lines + final RunMetrics summary line

**Tech-spec:** Task 4.4 (AC-4.4.1..AC-4.4.4)
**Prerequisites:** Story 3.1, Story 3.3
**Файлы:** `plan/plan.go`, `cmd/ralph/plan.go`

---

## Epic 4: Interleaved Execution

**User Value:** Разработчик запускает `ralph plan --interleaved` — ralph планирует волну, выполняет задачи runner'ом, извлекает контекст реального кода и накопленные знания, планирует следующую волну. Задачи волны N+1 ссылаются на реальные интерфейсы из кода, не на предположения. При сбое волны — retry/skip/abort, прогресс никогда не теряется.

**FR покрытие:** FR21, FR22, FR23, FR24, FR25, FR26, FR27, FR40, FR41, FR42, FR45
**Tech-spec:** Фаза 6
**Зависимости:** Epics 1-3 (validation, config, flow, metrics)

### Story 4.1: knowledge/ package extraction

As a developer,
I want knowledge reading logic extracted into a shared leaf package,
So that both plan/ and runner/ can access LEARNINGS.md and ralph-*.md without circular deps.

**Acceptance Criteria:**

**Given** knowledge/ package
**When** `go build ./knowledge/` runs
**Then** compiles successfully

**Given** knowledge/ import graph
**When** analyzed
**Then** no imports except stdlib

**And** runner/ calls knowledge.BuildKnowledgeReplacements() instead of local function
**And** all existing runner/ tests pass
**And** knowledge/ tests cover happy path + edge cases (empty files, budget exceeded)

**Tech-spec:** Task 6.1 (AC-6.1.1..AC-6.1.5)
**Prerequisites:** none (leaf package, can start early — parallel with Epic 1)
**Файлы:** `knowledge/read.go`, `knowledge/read_test.go`, `runner/knowledge_read.go` (update)

---

### Story 4.2: Knowledge Bridge injection

As a developer,
I want accumulated knowledge injected into task generation prompts,
So that tasks benefit from lessons learned during previous waves.

**Acceptance Criteria:**

**Given** epic-tasks prompt with KnowledgeSummary != ""
**When** prompt rendered
**Then** contains knowledge context in output

**Given** KnowledgeSummary = ""
**When** prompt rendered
**Then** `__KNOWLEDGE__` placeholder removed (empty string)

**And** injection uses strings.Replace, NOT template.Execute
**And** golden file tests with and without knowledge
**And** Knowledge Bridge A/B: config flag to enable/disable for measurement (FR45)

**Tech-spec:** Task 6.2 (AC-6.2.1..AC-6.2.4)
**Prerequisites:** Story 4.1
**Файлы:** `plan/prompts/epic-tasks.md`, `plan/plan.go`

---

### Story 4.3: CodeContext extraction

As a developer,
I want code context extracted from completed wave results,
So that next wave's tasks reference real files and exports, not assumptions.

**Acceptance Criteria:**

**Given** git repo with recent commits in t.TempDir()
**When** extractCodeContext called
**Then** returns file list with exported symbols for Go files

**Given** Go files in diff
**When** extractCodeContext processes them
**Then** extracts exported symbols via regex (`^(func|type|var|const)\s+[A-Z]`)

**Given** non-Go files in diff
**When** extractCodeContext processes them
**Then** includes only file names

**And** output ≤ context budget (by characters, approximate)
**And** empty diff → empty string (not error)
**And** no AST parsing, no `go/parser` import (AD-2: KISS)

**Tech-spec:** Task 6.3 (AC-6.3.1..AC-6.3.5)
**Prerequisites:** none
**Файлы:** `cmd/ralph/plan.go`

---

### Story 4.4: GenerateWave()

As a developer,
I want a function that generates tasks for all epics in one wave,
So that wave-level parallel generation with dependency context works correctly.

**Acceptance Criteria:**

**Given** WaveOpts with 3 epicIDs
**When** GenerateWave executes
**Then** returns 3 results (map[epicID]content)

**Given** CompletedEpics with previous wave results
**When** GenerateWave generates tasks
**Then** dependency context from CompletedEpics included in prompt

**And** CodeContextSummary included in prompt
**And** KnowledgeSummary included in prompt
**And** partial failure (1 of 3 epics fails) → error contains failed epic ID
**And** uses RunPool for parallel generation (MaxConcurrency)

**Tech-spec:** Task 6.4 (AC-6.4.1..AC-6.4.5)
**Prerequisites:** Stories 4.1, 4.2, 4.3; Epic 2 (runPhase)
**Файлы:** `plan/plan.go`, `plan/plan_test.go`

---

### Story 4.5: Wave loop in cmd/ralph/

As a developer,
I want the wave loop implemented in cmd/ralph/,
So that interleaved mode orchestrates plan→execute→plan cycles with frozen epic-plan.

**Acceptance Criteria:**

**Given** --interleaved flag
**When** plan runs
**Then** generates epic-plan (phase 1) → freezes → plans waves by DAG → executes each via RunnerFunc

**Given** 3-wave plan
**When** interleaved runs
**Then** each wave gets CodeContext from previous wave + Knowledge summary

**And** epic-plan frozen — same plan used for all waves
**And** per-epic files written after each wave (writeAtomic)
**And** RunnerFunc called after each wave with merged content

**Tech-spec:** Task 6.5 (AC-6.5.1..AC-6.5.4)
**Prerequisites:** Story 4.4
**Файлы:** `cmd/ralph/plan.go`

---

### Story 4.6: Wave failure handling + git tags + crash recovery

As a developer,
I want wave failures handled gracefully with recovery points,
So that partial progress is never lost and I can choose how to proceed.

**Acceptance Criteria:**

**Given** wave failure in interactive mode
**When** failure occurs
**Then** user sees R(etry)/S(kip)/A(bort) menu

**Given** --no-interactive + wave failure
**When** failure occurs
**Then** auto-skip, exit code 1

**And** git tag `ralph-{RunID}-wave-{N}-complete` after each successful wave
**And** EpicState saved with CurrentWave for crash recovery
**And** Abort → exit code 3 (user interrupted)

**Tech-spec:** Task 6.6 (AC-6.6.1..AC-6.6.5)
**Prerequisites:** Story 4.5
**Файлы:** `cmd/ralph/plan.go`, `plan/state.go`

---

### Story 4.7: --interleaved + --no-interactive + exit codes

As a developer,
I want CLI flags for interleaved and headless modes with clear exit codes,
So that I can use ralph plan in both interactive and CI workflows.

**Acceptance Criteria:**

**Given** --interleaved flag
**When** plan runs
**Then** wave loop activated

**Given** --no-interactive flag
**When** plan runs
**Then** all gate prompts disabled (auto-skip on errors)

**And** exit code 0: all epics completed successfully
**And** exit code 1: some epics skipped (partial success)
**And** exit code 2: plan generation error
**And** exit code 3: Abort or context.Canceled

**Tech-spec:** Task 6.7 (AC-6.7.1..AC-6.7.6)
**Prerequisites:** Story 4.6
**Файлы:** `cmd/ralph/plan.go`

---

## Epic 5: Production Readiness

**User Value:** Разработчик может безопасно обновить ralph без риска сломать существующие v1/v2 workflows. Полное покрытие integration тестами гарантирует регрессионную защиту.

**FR покрытие:** FR44
**Tech-spec:** Фаза 7
**Зависимости:** Epics 1-4

### Story 5.1: V1/v2 artifact detection

As a developer,
I want ralph plan to detect legacy plan formats,
So that existing v1/v2 plans work without breaking after upgrade.

**Acceptance Criteria:**

**Given** v1 sprint-tasks.md (no epic-plan YAML frontmatter)
**When** plan validates
**Then** validation skipped with warning logged

**Given** v2 plan with epic-plan YAML
**When** plan validates
**Then** validation works normally

**And** existing .ralph.yaml without new v3 fields → defaults applied, plan works
**And** IsLegacyFormat(content) → quick check function in plan/validate.go

**Tech-spec:** Task 7.1 (AC-7.1.1..AC-7.1.3)
**Prerequisites:** Epic 1 (validation)
**Файлы:** `plan/validate.go`, `plan/plan.go`

---

### Story 5.2: Integration tests

As a developer,
I want comprehensive integration tests covering all plan flows,
So that regressions are caught before merge.

**Acceptance Criteria:**

**Given** test suite
**When** `go test ./plan/... -cover` runs
**Then** coverage > 80%

**And** 6 integration tests:
1. Single-phase: generate → validate → review OK
2. Two-phase: epic-plan → validate → tasks → review
3. Validation failure → regeneration
4. Review issues → patch → accept
5. Post-patch validation fail → fallback
6. Interleaved: 2+ waves with code context injection

**And** `go test ./...` — all tests pass (including runner/, config/)

**Tech-spec:** Task 7.2 (AC-7.2.1..AC-7.2.4)
**Prerequisites:** Epics 1-4 complete
**Файлы:** `plan/plan_integration_test.go`, `cmd/ralph/plan_test.go`

---

## FR Coverage Matrix

| FR | Описание | Epic | Story | Статус |
|----|---------|------|-------|--------|
| FR1 | Однофазный режим | 2 | 2.1 | REFACTOR |
| FR2 | Двухфазный режим | 2 | 2.1 | REFACTOR |
| FR3 | Автоопределение режима | — | — | EXISTS |
| FR4 | CLI --input FILE:ROLE | — | — | EXISTS |
| FR5 | Автодискавери docs/ | — | — | EXISTS |
| FR6 | Merge --merge | — | — | EXISTS |
| FR7 | Параллельная генерация | — | — | EXISTS |
| FR8 | 9 проверок epic-plan | 1 | 1.1 | NEW |
| FR9 | 6 проверок tasks | 1 | 1.2 | NEW |
| FR10 | Авто-перегенерация | 1 | 1.3 | NEW |
| FR11 | Отключение валидации | 1 | 1.3, 1.4 | NEW |
| FR12 | Cross-epic consistency | 1 | 1.1 | NEW |
| FR13 | Spec anchoring | 2 | 2.2 | NEW |
| FR14 | Инкрементальный патч | 2 | 2.3 | NEW |
| FR15 | Post-patch re-validation | 2 | 2.4 | NEW |
| FR16 | Fallback на перегенерацию | 2 | 2.4 | NEW |
| FR17 | Max 1 AI-ревью | 2 | 2.1 | REFACTOR |
| FR18 | Reasoning levels | 1 | 1.5 | NEW |
| FR19 | Автоопределение стека | — | — | EXISTS |
| FR20 | --stack flag | — | — | EXISTS |
| FR21 | --interleaved | 4 | 4.7 | NEW |
| FR22 | Frozen epic-plan + waves | 4 | 4.5 | NEW |
| FR23 | CodeContext extraction | 4 | 4.3 | NEW |
| FR24 | Context budget | 4 | 4.3 | NEW |
| FR25 | Knowledge Bridge | 4 | 4.1, 4.2 | NEW |
| FR26 | Wave failure handling | 4 | 4.6 | NEW |
| FR27 | Восстановительные точки | 4 | 4.6 | NEW |
| FR28 | PhaseResult | 3 | 3.1 | NEW |
| FR29 | Cost breakdown | 3 | 3.1 | NEW |
| FR30 | Структурные метрики | 3 | 3.2 | NEW |
| FR31 | JSONL экспорт | 3 | 3.3 | NEW |
| FR32 | --metrics-output | 3 | 3.4 | NEW |
| FR33 | Prompt hash tracking | 3 | 3.3 | NEW |
| FR34 | PlanQualityScore composite | — | — | POST-MVP |
| FR35 | Trend metrics + anomaly | — | — | POST-MVP |
| FR36 | Wave progress events | 3 | 3.4 | NEW |
| FR37 | Terminal summary | 3 | 3.4 | NEW |
| FR38 | Sensible defaults | 1 | 1.4 | REFACTOR |
| FR39 | CLI overrides config | — | — | EXISTS |
| FR40 | --no-interactive | 4 | 4.7 | NEW |
| FR41 | Exit codes 0/1/2/3 | 4 | 4.7 | NEW |
| FR42 | Crash recovery | 4 | 4.6 | NEW |
| FR43 | Graceful degradation | 2 | 2.1 | NEW |
| FR44 | Legacy artifact detection | 5 | 5.1 | NEW |
| FR45 | Knowledge Bridge A/B | 4 | 4.2 | NEW |

**Validation:** 45/45 FR учтены. 35 покрыты стори. 8 EXISTS. 2 POST-MVP.

---

## Summary

**5 эпиков**, **23 стори** покрывают **35 FR** (из 45). 8 FR уже реализованы (EXISTS), 2 отложены (POST-MVP).

| Epic | Стори | FR | Зависимости |
|------|-------|-----|-------------|
| 1. Deterministic Validation & Config | 5 | 7 | нет |
| 2. Smart Planning Flow | 5 | 8 | Epic 1 |
| 3. Exhaustive Observability | 4 | 8 | Epic 2 |
| 4. Interleaved Execution | 7 | 11 | Epics 1-3 |
| 5. Production Readiness | 2 | 1 | Epics 1-4 |

**Порядок реализации:**

```
Epic 1 (validation + config)  ──┐
                                 ├── Epic 2 (flow) ── Epic 3 (observability) ──┐
Story 4.1, 4.3 (can start early) ─────────────────────────────────────────────┼── Epic 4 (interleaved) ── Epic 5 (production)
                                                                               │
```

**Ранний старт:** Story 4.1 (knowledge/ package) и Story 4.3 (CodeContext extraction) не имеют зависимостей от Epics 1-3 и могут начинаться параллельно.

**Ключевые архитектурные инварианты:**
- plan/ НЕ импортирует runner/, cmd/, gates/ (dependency direction)
- knowledge/ — leaf package (только stdlib)
- User content через strings.Replace, НИКОГДА через template.Execute
- os.Exit ТОЛЬКО в cmd/ralph/
- Все новые типы JSON-сериализуемы

---

_Для имплементации: используйте `create-story` workflow для генерации отдельных story implementation plans из этого epic breakdown._
