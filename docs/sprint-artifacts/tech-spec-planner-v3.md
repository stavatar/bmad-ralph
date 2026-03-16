# Tech-Spec: Ralph Planner v3

**Created:** 2026-03-13
**Status:** Ready for Development
**PRD:** `docs/prd-planner-v3.md` (45 FR, 31 NFR)
**Technical Plan:** `docs/planner-v3-plan.md`

---

## Overview

### Problem Statement

Планировщик ralph v1 тратит ~55% из ~90 минут на AI-ревью карусели, которые не сходятся. ~70% планов принимаются по таймауту. Стоимость: $2-5 за план. Отсутствует observability — невозможно понять куда уходят токены и деградируют ли промпты.

### Solution

Рефакторинг `plan/` пакета: детерминистическая валидация (0 токенов) → max 1 AI-ревью → инкрементальный патч → fallback. Плюс: interleaved execution (план волны → выполнение → план следующей волны с контекстом кода), knowledge bridge, исчерпывающая observability.

### Scope

**В scope (MVP v3.0):**
- Детерминистическая валидация (9 + 6 проверок)
- Инкрементальный патч + post-patch re-validation + fallback
- Spec anchoring (ревью против PRD, не прошлого feedback)
- Reasoning sandwich (xhigh/high, configurable)
- Interleaved mode (plan wave → execute → plan next wave)
- Knowledge Bridge (knowledge/ leaf package)
- PhaseResult + RunMetrics + JSONL export
- Raw structural metrics (CPL, Fanout, Density, Gini)
- --metrics-output, --interleaved, --no-interactive CLI flags
- Backward compat с v1/v2 artifacts

**Вне scope (post-MVP, решение Party Mode):**
- Trend-метрики (FR35) — скользящее среднее, anomaly detection; пользователь делает через `jq`
- AST-enrichment для CodeContext — text-based достаточен для MVP
- PlanQualityScore composite — raw metrics сейчас, composite после калибровки на 10+ запусках
- Cross-model review, LLM-as-judge, Prometheus endpoint

---

## Architectural Decisions (Party Mode Review)

### AD-1: RunInterleaved → cmd/ralph/ (SRP + Harness Engineering)

**Решение:** plan/ НЕ содержит orchestrate.go. Логика wave loop живёт в `cmd/ralph/plan.go`.

**Почему:** plan/ отвечает за планирование. Координация plan↔execute — ответственность cmd/. plan/ экспортирует `GenerateWave()` — чистая функция планирования одной волны. cmd/ крутит цикл: GenerateWave → runner.Execute → extractCodeContext → GenerateWave.

**Contract:**
```go
// plan/ экспортирует:
func GenerateWave(ctx context.Context, cfg *config.Config, opts WaveOpts) (map[string]string, []PhaseResult, error)

// cmd/ralph/ реализует wave loop:
// for wave := range waves { plan.GenerateWave() → runner() → extractContext() }
```

### AD-2: CodeContext extraction → cmd/ralph/ (SRP + KISS)

**Решение:** plan/ НЕ содержит context.go с AST-парсингом. CodeContext extraction — ответственность cmd/ralph/.

**Почему:** plan/ не должен знать как парсить Go AST или извлекать символы. cmd/ уже отвечает за file I/O. cmd/ формирует `string` summary и передаёт в plan/ через WaveOpts.

**Contract:**
```go
type WaveOpts struct {
    // ... plan inputs, wave epics, etc.
    CodeContextSummary string // prepared by cmd/ralph/, ≤2000 tokens
    KnowledgeSummary   string // prepared by cmd/ralph/ via knowledge/
}
```

### AD-3: runPhase() — единый DRY-цикл (DRY)

**Решение:** Извлечь `runPhase()` в plan/plan.go — унифицированный цикл generate→validate→review→patch→fallback.

**Почему:** Без этого 3 копии flow (single-phase, two-phase epic-plan, two-phase tasks). С runPhase() — один цикл, вызываемый с разными параметрами.

### AD-4: Промпты — допустимое дублирование (KISS > DRY)

**Решение:** НЕ шаблонизировать 6 промптов через `{{define}}`/`{{template}}`. Допустимо дублирование между review.md/epic-review.md/patch-*.md.

**Почему:** KISS важнее. Шаблоны в шаблонах — complexity tax. 6 промптов = управляемый объём.

---

## Context for Development

### Dependency Direction (строго top-down)

```
cmd/ralph/plan.go         ← CLI, file I/O, wave loop, CodeContext extraction
├── plan/                 ← планирование, валидация, метрики
│   ├── session/          ← вызов Claude CLI
│   └── config/           ← настройки (leaf)
├── knowledge/            ← чтение знаний (leaf, shared с runner/)
└── runner/               ← только через RunnerFunc в wave loop
    ├── knowledge/        ← shared leaf
    ├── session/
    └── config/
```

**Инвариант:** plan/ НИКОГДА не импортирует runner/, cmd/, gates/. knowledge/ НИКОГДА не импортирует plan/, runner/, cmd/.

### Existing Codebase (файлы для reference)

| Файл | LOC | Назначение | Что менять |
|------|-----|-----------|-----------|
| `plan/plan.go` | 1207 | Run(), review loop | Рефакторинг: runPhase(), reasoning, метрики. Prompt generators → plan/prompt.go (SRP) |
| `plan/dag.go` | 96 | DAG + TopoSort + waves | Добавить: ComputeStructuralMetrics() |
| `plan/epic.go` | 157 | ParseEpicPlan, ExtractEpicBodies | Минимальные изменения |
| `plan/pool.go` | 73 | RunPool (worker pool) | Без изменений |
| `plan/count.go` | 13 | CountFRs | Без изменений |
| `plan/state.go` | 82 | EpicState, SaveState, LoadState | Расширить: wave tracking |
| `plan/stack.go` | 517 | StackHints, 5 пресетов | Без изменений |
| `plan/merge.go` | 79 | MergeInto | Без изменений |
| `plan/size.go` | 19 | CheckSize (100KB warning) | Без изменений |
| `plan/prompts/*.md` | — | 6 промптов | Рефакторинг: anchoring, minimization, instructions |
| `config/config.go` | — | Config struct, Load(), defaults | Добавить: 7 новых полей |
| `session/session.go` | — | Options, Execute, buildArgs | Добавить: ReasoningLevel |
| `cmd/ralph/plan.go` | — | CLI, input discovery | Расширить: новые flags, wave loop |
| `cmd/ralph/plan_helpers.go` | — | resolve*, checkSize | Расширить: resolveInterleaved |
| `cmd/ralph/exit.go` | — | Exit code mapping | Добавить: plan exit codes |
| `runner/knowledge_read.go` | — | buildKnowledgeReplacements | Извлечь в knowledge/ |

### New Files

| Файл | Назначение |
|------|-----------|
| `plan/validate.go` | ValidateEpicPlan (9 checks), ValidateTasksPlan (6 checks), ValidationError |
| `plan/validate_test.go` | Table-driven тесты для каждой проверки |
| `plan/patch.go` | GenerateEpicPlanPatchPrompt, GenerateTasksPatchPrompt |
| `plan/patch_test.go` | Golden file тесты патч-промптов |
| `plan/metrics.go` | PhaseResult, RunMetrics, PlanStructuralMetrics, ComputeStructuralMetrics |
| `plan/metrics_test.go` | Aggregation math, zero-value safety |
| `plan/logging.go` | SaveRunLog (JSONL), PromptHash (SHA-256[:8]) |
| `plan/logging_test.go` | JSONL format, hash determinism |
| `plan/prompt.go` | Извлечённые из plan.go Generate*Prompt функции (SRP: plan.go ≤800 LOC) |
| `plan/prompt_test.go` | Golden file тесты промптов (перенос из plan_test.go) |
| `plan/prompts/patch-epic-plan.md` | Промпт патча epic-plan |
| `plan/prompts/patch-tasks.md` | Промпт патча задач |
| `knowledge/read.go` | BuildKnowledgeReplacements, ValidateLearnings (из runner/) |
| `knowledge/read_test.go` | Тесты (из runner/) |

### Codebase Patterns (следовать строго)

1. **Two-stage prompt assembly:** `text/template` (структура) → `strings.Replace` (user content). User content НИКОГДА в template.Execute.
2. **Error wrapping:** `fmt.Errorf("plan: operation: %w", err)` — ВСЕ return paths.
3. **Sentinel errors:** `var ErrXxx = errors.New(...)` в package scope.
4. **File I/O:** `os.ReadFile` / `os.WriteFile` ТОЛЬКО в cmd/ralph/ и plan/plan.go:writeAtomic().
5. **Testing:** table-driven, `t.TempDir()`, golden files с `-update`, Go stdlib assertions.
6. **Config immutability:** config.Config парсится раз, передаётся `*config.Config`, не мутируется.
7. **Regex:** `regexp.MustCompile` в package scope. НИКОГДА inline compile.

### Technical Decisions

**Reasoning level:** Новое поле `session.Options.ReasoningLevel string`. Маппится на `--thinking-budget` CLI flag Claude. Пустая строка = omit (default поведение).

**Prompt hash:** `crypto/sha256`, первые 8 hex символов. Вычисляется от полного промпта ПОСЛЕ template rendering + strings.Replace. Записывается в PhaseResult.

**Structural metrics:** Вычисляются из DAG (уже построенного TopoSort) + epic bodies. Pure function, 0 токенов, 0 I/O.

**JSONL format:** Одна JSON-строка на PhaseResult. Append-only в файл. Поля по OTel GenAI naming (gen_ai.usage.input_tokens и т.д.).

---

## Types and Interfaces

### plan/validate.go

```go
// ValidationError describes a deterministic check failure.
type ValidationError struct {
    Field   string // "yaml_parse", "id_format", "id_unique", "dag_cycle",
                   // "dep_ref", "markdown_section", "epic_count",
                   // "interface_consistency", "shared_files_overlap",
                   // "task_parse", "source_ref", "source_valid",
                   // "file_limit", "setup_order", "duplicate_task"
    Message string // human-readable description
    Fix     string // hint for AI regeneration (injected into retry prompt)
    Fatal   bool   // true = must regenerate; false = warning (passed to AI review)
}

// ValidateEpicPlan runs 9 structural checks on epic-plan content.
// Returns empty slice if all checks pass.
func ValidateEpicPlan(content []byte) []ValidationError

// ValidateTasksPlan runs 6 structural checks on per-epic tasks content.
// inputFiles: list of valid source file names for source: validation.
func ValidateTasksPlan(content []byte, inputFiles []string) []ValidationError
```

### plan/metrics.go

```go
type PhaseResult struct {
    Phase            string    // "epic-plan", "wave-1-tasks-{epicID}", etc.
    Timestamp        time.Time
    ElapsedSeconds   float64
    InputTokens      int
    OutputTokens     int
    CacheReadTokens  int
    CacheWriteTokens int
    CostUSD          float64
    PromptHash       string   // SHA-256[:8] of rendered prompt
    EpicID           string   // for per-epic phases; empty for epic-plan
    ReasoningLevel   string   // "xhigh" or "high"
    ValidationErrors []ValidationError
    ReviewIssues     []string
    ReviewSeverity   string   // "OK", "CRITICAL", "HIGH", "MEDIUM", "LOW"
    PatchApplied     bool
    PatchSucceeded   bool
    FallbackUsed     bool
}

type RunMetrics struct {
    RunID             string
    StartAt           time.Time
    TotalElapsed      float64
    TotalCostUSD      float64
    TotalInputTokens  int
    TotalOutputTokens int
    CacheHitRate      float64 // cache_read / (cache_read + input)
    Phases            []PhaseResult
    Quality           PlanStructuralMetrics
    ValidationCatchRate float64 // validation errors / all errors
    ReviewPassRate    float64   // OK on first review attempt
    FallbackRate      float64   // phases with fallback / total phases
    EpicCount         int
    TaskCount         int
    WaveCount         int
}

type PlanStructuralMetrics struct {
    CriticalPathLength   int     // longest dependency chain
    FanoutRatio          float64 // tasks / epics
    DependencyDensity    float64 // edges / nodes
    WaveBalanceGini      float64 // inequality of tasks per wave
    InterfaceConsistency float64 // undefined refs / total refs (0.0 = perfect)
}

// ComputeStructuralMetrics computes plan quality metrics from DAG and epic data.
// Pure function, 0 tokens, 0 I/O.
func ComputeStructuralMetrics(dag DAG, waves [][]string, taskCounts map[string]int) PlanStructuralMetrics

// AggregatePhases computes RunMetrics totals from a slice of PhaseResults.
func AggregatePhases(phases []PhaseResult) RunMetrics
```

### plan/logging.go

```go
// SaveRunLog appends PhaseResult as JSONL line to the given file path.
// Creates file if not exists. Thread-safe via file-level locking.
func SaveRunLog(path string, result PhaseResult) error

// SaveRunSummary writes complete RunMetrics as single JSONL line.
func SaveRunSummary(path string, metrics RunMetrics) error

// PromptHash returns SHA-256[:8] hex of the given prompt string.
func PromptHash(prompt string) string
```

### plan/patch.go

```go
// GenerateEpicPlanPatchPrompt builds a patch prompt for epic-plan issues.
// issues: ISSUES output from AI review.
// originalPlan: current epic-plan content.
// stack: tech stack for examples (may be "").
func GenerateEpicPlanPatchPrompt(issues string, originalPlan string, stack string) (string, error)

// GenerateTasksPatchPrompt builds a patch prompt for per-epic tasks issues.
func GenerateTasksPatchPrompt(issues string, originalTasks string, epicID string, stack string) (string, error)
```

### plan/plan.go — refactored types

```go
// phaseOpts configures one iteration of the generate→validate→review→patch cycle.
type phaseOpts struct {
    Name         string                                    // "epic-plan", "tasks-{epicID}"
    Prompt       string                                    // generation prompt
    Reasoning    string                                    // "xhigh" or "high"
    WorkDir      string                                    // staged input dir
    Stack        string                                    // tech stack
    MaxRetries   int                                       // regen attempts on validation failure
    NoReview     bool                                      // skip AI review
    ValidateFn   func([]byte) []ValidationError            // nil = skip validation
    ReviewFn     func(context.Context, *config.Config, []PlanInput, string, string, string) (string, error)
    PatchFn      func(string, string, string) (string, error) // nil = full regen on issues
}

// runPhase executes one unified cycle: generate → validate → review → patch → fallback.
// Returns generated content and phase metrics.
func runPhase(ctx context.Context, cfg *config.Config, opts phaseOpts) (string, *PhaseResult, error)

// WaveOpts configures generation of one wave's epics in interleaved mode.
type WaveOpts struct {
    Inputs             []PlanInput
    EpicPlan           *EpicPlan          // frozen epic plan
    EpicBodies         map[string]string  // epic markdown sections
    WaveEpics          []string           // epic IDs in this wave
    WaveNumber         int
    CompletedEpics     map[string]string  // epicID → generated tasks content
    CodeContextSummary string             // from cmd/ralph/, ≤2000 tokens
    KnowledgeSummary   string             // from knowledge/ via cmd/ralph/
    Stack              string
    OutputDir          string
    MaxRetries         int
    NoReview           bool
}

// GenerateWave generates tasks for all epics in one wave.
// Uses RunPool for parallel generation (MaxConcurrency).
// Returns per-epic results and aggregate PhaseResult.
func GenerateWave(ctx context.Context, cfg *config.Config, opts WaveOpts) (map[string]string, []PhaseResult, error)
```

### session/session.go — addition

```go
type Options struct {
    // ... existing fields ...
    ReasoningLevel string // "xhigh", "high", "" (omit = default)
}

// In buildArgs(): if opts.ReasoningLevel != "" → append "--thinking-budget", opts.ReasoningLevel
```

### config/config.go — new fields

```go
// Plan v3 fields (all with sensible defaults via applyPlanDefaults)
PlanValidationEnabled bool   `yaml:"plan_validation_enabled"` // default: true
PlanReasoningGenerate string `yaml:"plan_reasoning_generate"` // default: "xhigh"
PlanReasoningReview   string `yaml:"plan_reasoning_review"`   // default: "xhigh"
PlanInterleaved       bool   `yaml:"plan_interleaved"`        // default: false
PlanContextBudget     int    `yaml:"plan_context_budget"`     // default: 2000 (tokens)
PlanMetricsOutput     string `yaml:"plan_metrics_output"`     // default: "plan-metrics.jsonl"
PlanNoInteractive     bool   `yaml:"plan_no_interactive"`     // default: false
```

### knowledge/read.go — extracted from runner/

```go
package knowledge

// BuildKnowledgeReplacements reads LEARNINGS.md and ralph-*.md files,
// applies quality gates, and returns replacement map for strings.Replace.
// paths: list of file paths to read.
// budget: max total size in bytes.
func BuildKnowledgeReplacements(paths []string, budget int) (map[string]string, error)

// ValidateLearnings checks LEARNINGS.md against budget limit.
func ValidateLearnings(content []byte, maxLines int) (ok bool, lineCount int)
```

### cmd/ralph/ — interleaved types

```go
// RunnerFunc executes tasks for one wave and returns results.
// Defined in cmd/ralph/plan.go, implemented by wrapping runner.Run().
type RunnerFunc func(ctx context.Context, cfg *config.Config, tasksContent string) error

// extractCodeContext runs git diff + regex extraction, returns summary ≤ budget tokens.
// Defined in cmd/ralph/plan.go.
func extractCodeContext(cfg *config.Config, budget int) (string, error)
```

---

## Implementation Plan

### Фаза 1: Детерминистическая валидация [SETUP]

**Зависимости:** нет (можно начинать сразу)
**Файлы:** `plan/validate.go`, `plan/validate_test.go`

#### Task 1.1: ValidateEpicPlan — 9 structural checks

**Создать** `plan/validate.go` с типом `ValidationError` и функцией `ValidateEpicPlan(content []byte) []ValidationError`.

9 проверок (порядок важен — ранние проверки ловят ошибки до дорогих):

| # | Field | Что проверяет | Fatal? |
|---|-------|--------------|--------|
| 1 | `yaml_parse` | YAML frontmatter парсится в EpicPlan struct | yes |
| 2 | `id_format` | Каждый ID соответствует `^[a-z0-9-]+$` | yes |
| 3 | `id_unique` | Нет дублей ID | yes |
| 4 | `dep_ref` | depends_on ссылается на существующий ID | yes |
| 5 | `dag_cycle` | DAG без циклов (переиспользовать TopoSort) | yes |
| 6 | `markdown_section` | Каждый ID имеет `## {id}:` секцию в markdown | yes |
| 7 | `epic_count` | 1 ≤ len(epics) ≤ 20 | yes |
| 8 | `interface_consistency` | Если B depends_on A и B описывает interface из A — A его создаёт? | no |
| 9 | `shared_files_overlap` | Два эпика в одной волне с пересекающимися shared_files? | no |

Проверки 8-9 требуют DAG (для определения волн) и epic bodies (для текстового анализа interfaces). Использовать `ParseEpicPlan()` и `TopoSort()` из существующего кода.

**AC:**
- [ ] AC-1.1.1: ValidateEpicPlan с корректным планом возвращает пустой slice
- [ ] AC-1.1.2: Для каждой из 9 проверок есть table-driven тест с невалидным input, возвращающий ValidationError с правильным Field
- [ ] AC-1.1.3: Fatal=true для проверок 1-7, Fatal=false для 8-9
- [ ] AC-1.1.4: Fix поле содержит actionable hint (не пустую строку)
- [ ] AC-1.1.5: Повторный вызов с тем же input → идентичный результат (детерминизм)

#### Task 1.2: ValidateTasksPlan — 6 structural checks

**Добавить** в `plan/validate.go` функцию `ValidateTasksPlan(content []byte, inputFiles []string) []ValidationError`.

| # | Field | Что проверяет | Fatal? |
|---|-------|--------------|--------|
| 1 | `task_parse` | Содержит хотя бы одну строку `- [ ]` | yes |
| 2 | `source_ref` | Каждая задача имеет `source:` поле | yes |
| 3 | `source_valid` | source-файлы есть в inputFiles | yes |
| 4 | `file_limit` | Задача упоминает ≤3 файлов (regex heuristic) | no |
| 5 | `setup_order` | [SETUP] задачи идут перед обычными | no |
| 6 | `duplicate_task` | Jaccard similarity >0.8 между описаниями | no |

**AC:**
- [ ] AC-1.2.1: ValidateTasksPlan с корректными задачами возвращает пустой slice
- [ ] AC-1.2.2: Для каждой из 6 проверок есть table-driven тест
- [ ] AC-1.2.3: Fatal=true для 1-3, Fatal=false для 4-6
- [ ] AC-1.2.4: Детерминизм: повторный вызов → идентичный результат

#### Task 1.3: Integration validation into plan.go

**Изменить** `plan/plan.go`: после каждого `runGenerate()` вызывать соответствующую ValidateFn. При fatal errors — перегенерация с validation feedback (до MaxRetries попыток). Non-fatal warnings — передать в AI review как контекст.

**AC:**
- [ ] AC-1.3.1: Single-phase flow: generate → ValidateTasksPlan → if fatal, regenerate
- [ ] AC-1.3.2: Two-phase epic-plan flow: generate → ValidateEpicPlan → if fatal, regenerate
- [ ] AC-1.3.3: Two-phase tasks flow: per-epic generate → ValidateTasksPlan → if fatal, regenerate
- [ ] AC-1.3.4: Non-fatal warnings включены в review prompt как context
- [ ] AC-1.3.5: Max 2 validation-retries (не путать с review retries)
- [ ] AC-1.3.6: config.PlanValidationEnabled=false → skip validation entirely

---

### Фаза 2: Config + Session

**Зависимости:** нет (параллельно с Фазой 1)
**Файлы:** `config/config.go`, `config/config_test.go`, `session/session.go`, `session/session_test.go`

#### Task 2.1: Config fields + defaults

**Добавить** в `config.Config` 7 новых полей (см. Types). **Добавить** в `applyPlanDefaults()` sensible defaults.

**Экспортированные константы** для defaults (по паттерну из Story 11.1):
```go
const (
    DefaultPlanValidationEnabled = true
    DefaultPlanReasoningGenerate = "xhigh"
    DefaultPlanReasoningReview   = "xhigh"
    DefaultPlanContextBudget     = 2000
    DefaultPlanMetricsOutput     = "plan-metrics.jsonl"
    DefaultPlanMaxRetries        = 1
)
```

**Валидация** в `Validate()`: PlanReasoningGenerate и PlanReasoningReview должны быть "" | "high" | "xhigh". PlanContextBudget > 0 если PlanInterleaved=true.

**AC:**
- [ ] AC-2.1.1: Каждый новый field имеет default в applyPlanDefaults()
- [ ] AC-2.1.2: Exported constants для defaults (TestDefaultValue tests)
- [ ] AC-2.1.3: Validate() отвергает невалидные reasoning values
- [ ] AC-2.1.4: Пустой .ralph.yaml → все defaults работают, ralph plan запускается

#### Task 2.2: Reasoning level in session

**Добавить** `ReasoningLevel string` в `session.Options`. В `buildArgs()`: если непустой, добавить `--thinking-budget`, value.

**AC:**
- [ ] AC-2.2.1: ReasoningLevel="" → flag не добавляется в args
- [ ] AC-2.2.2: ReasoningLevel="xhigh" → `--thinking-budget xhigh` в args
- [ ] AC-2.2.3: Existing tests не ломаются (backward compat)

---

### Фаза 3: Рефакторинг flow (DRY)

**Зависимости:** Фаза 1 (ValidationError, ValidateFn), Фаза 2 (reasoning)
**Файлы:** `plan/plan.go`, `plan/patch.go`, `plan/prompts/patch-epic-plan.md`, `plan/prompts/patch-tasks.md`, `plan/prompts/review.md`, `plan/prompts/epic-review.md`

#### Task 3.1: runPhase() — unified DRY cycle

**Извлечь** в `plan/plan.go` unexported `runPhase()` (см. Types).

Flow:
```
1. Generate (runGenerate с reasoning level)
2. Validate (если ValidateFn != nil)
   2a. Fatal errors → regenerate с feedback (до MaxRetries)
   2b. Non-fatal warnings → сохранить для review context
3. Review (если ReviewFn != nil && !NoReview)
   3a. "OK" или только LOW → accept
   3b. CRITICAL/HIGH/MEDIUM → patch (если PatchFn != nil)
       3b-i.  Patch (reasoning: "high")
       3b-ii. Post-patch re-validation (если ValidateFn != nil)
       3b-iii. Re-validation OK → accept patched
       3b-iv.  Re-validation FAIL → fallback: full regenerate с review issues
   3c. Нет PatchFn → full regenerate с review issues as feedback
4. Return (content, PhaseResult, error)
```

**Критично:** Max 1 AI review cycle. После patch → НЕТ повторного review. Гарантированная терминация.

**AC:**
- [ ] AC-3.1.1: runPhase() вызывается из Run() (single-phase), runTwoPhase() (epic-plan + tasks)
- [ ] AC-3.1.2: Нет дублирования generate→validate→review logic между single и two-phase
- [ ] AC-3.1.3: PhaseResult заполняется корректно: все поля отражают что произошло
- [ ] AC-3.1.4: Max 1 review cycle — после patch нет повторного review
- [ ] AC-3.1.5: Fallback: если post-patch validation fails → full regeneration
- [ ] AC-3.1.6: Session errors (ExitError, context.Canceled) пробрасываются наверх без retry

#### Task 3.2: Spec anchoring + MaxRetries=1

**Изменить** `plan/prompts/review.md` и `plan/prompts/epic-review.md`:
- Убрать передачу прошлых замечаний ревьюеру
- Добавить инструкцию: "Review plan against INPUT DOCUMENTS (PRD, architecture), NOT against previous feedback"
- Ревьюер проверяет против исходных документов + module structure

**Изменить** `config.PlanMaxRetries` default: `3 → 1`.

**AC:**
- [ ] AC-3.2.1: Review prompt содержит "against input documents" / "spec anchoring" инструкцию
- [ ] AC-3.2.2: Review prompt НЕ содержит placeholder для previous issues
- [ ] AC-3.2.3: DefaultPlanMaxRetries = 1
- [ ] AC-3.2.4: Golden files обновлены

#### Task 3.3: Patch prompts + functions

**Создать** `plan/prompts/patch-epic-plan.md` — промпт для патча epic-plan:
- Input: список ISSUES + текущий epic-plan
- Контракт патча: МОЖНО добавлять/менять упомянутое; НЕ РЕКОМЕНДУЕТСЯ удалять/переписывать не упомянутое; НЕЛЬЗЯ менять ID без явного требования
- Количество эпиков после патча >= до патча

**Создать** `plan/prompts/patch-tasks.md` — промпт для патча задач:
- Аналогичный контракт
- Количество задач после патча >= до патча

**Создать** `plan/patch.go`:
- `GenerateEpicPlanPatchPrompt(issues, originalPlan, stack) (string, error)`
- `GenerateTasksPatchPrompt(issues, originalTasks, epicID, stack) (string, error)`
- Two-stage assembly: template + strings.Replace

**AC:**
- [ ] AC-3.3.1: Patch prompts содержат контракт патча (5 правил)
- [ ] AC-3.3.2: Golden file тесты для обоих промптов
- [ ] AC-3.3.3: Промпты используют StackHints если доступны
- [ ] AC-3.3.4: Two-stage assembly (template → strings.Replace)

#### Task 3.4: Wire patch into runPhase

**Подключить** patch functions как PatchFn в runPhase() вызовах:
- Epic-plan: PatchFn = GenerateEpicPlanPatchPrompt
- Tasks: PatchFn = GenerateTasksPatchPrompt
- Single-phase: PatchFn = nil (MVP: full regen для single-phase)

**AC:**
- [ ] AC-3.4.1: Epic-plan review с CRITICAL issues → patch → post-patch validation
- [ ] AC-3.4.2: Tasks review с HIGH issues → patch → post-patch validation
- [ ] AC-3.4.3: Post-patch validation failure → fallback to full regeneration
- [ ] AC-3.4.4: Integration test: mock session returns issues → patch → accept

---

### Фаза 4: Observability

**Зависимости:** Фаза 3 (PhaseResult из runPhase)
**Файлы:** `plan/metrics.go`, `plan/metrics_test.go`, `plan/logging.go`, `plan/logging_test.go`, `plan/dag.go` (добавить метрики), `cmd/ralph/plan.go`

#### Task 4.1: PhaseResult + RunMetrics types

**Создать** `plan/metrics.go` с типами PhaseResult, RunMetrics, PlanStructuralMetrics (см. Types).

**Добавить** `AggregatePhases(phases []PhaseResult) RunMetrics` — вычисляет totals:
- TotalCostUSD = Σ CostUSD
- TotalInputTokens = Σ InputTokens
- CacheHitRate = Σ CacheReadTokens / (Σ CacheReadTokens + Σ InputTokens)
- ValidationCatchRate = phases с validation errors / phases с любыми ошибками
- ReviewPassRate = phases с ReviewSeverity="OK" на первом review / total reviewed phases
- FallbackRate = phases с FallbackUsed / total phases

**Token flow:** `session.Execute()` возвращает `SessionResult` с `SessionMetrics` (InputTokens, OutputTokens, CacheReadTokens, CostUSD — уже реализовано). `runGenerate()` должен возвращать `(string, session.SessionMetrics, error)` вместо `(string, error)`, чтобы `runPhase()` мог заполнить PhaseResult.InputTokens/OutputTokens/CostUSD из SessionMetrics.

**AC:**
- [ ] AC-4.1.1: AggregatePhases с 3 PhaseResults → корректные totals
- [ ] AC-4.1.2: CacheHitRate математически корректен (unit test)
- [ ] AC-4.1.3: Пустой slice → zero-value RunMetrics, не panic
- [ ] AC-4.1.4: Все PhaseResult поля JSON-сериализуемы (json.Marshal не ошибается)

#### Task 4.2: Structural metrics

**Добавить** в `plan/metrics.go` функцию `ComputeStructuralMetrics(dag DAG, waves [][]string, taskCounts map[string]int) PlanStructuralMetrics`.

Формулы:
- **CPL:** длина самой длинной цепочки зависимостей в DAG (longest path в DAG)
- **FanoutRatio:** Σ taskCounts[epic] / len(dag.Nodes)
- **DependencyDensity:** len(edges) / len(dag.Nodes), где edges = Σ len(dag.DependsOn[node])
- **WaveBalanceGini:** коэффициент Gini распределения количества задач по волнам
- **InterfaceConsistency:** 0.0 (placeholder — требует text analysis, реализовать позже)

**AC:**
- [ ] AC-4.2.1: CPL = 0 для DAG без зависимостей
- [ ] AC-4.2.2: CPL = 3 для линейной цепочки A→B→C→D
- [ ] AC-4.2.3: Gini = 0.0 для равномерного распределения
- [ ] AC-4.2.4: Gini > 0.5 для [10, 1, 1] распределения
- [ ] AC-4.2.5: Pure function, нет side effects

#### Task 4.3: JSONL export + prompt hash

**Создать** `plan/logging.go` (см. Types).

JSONL формат (одна строка на PhaseResult):
```json
{"phase":"epic-plan","timestamp":"2026-03-13T10:30:00Z","elapsed_s":180.5,
 "gen_ai.usage.input_tokens":12000,"gen_ai.usage.output_tokens":3500,
 "gen_ai.usage.cache_read_tokens":8000,"cost_usd":0.42,
 "prompt_hash":"a1b2c3d4","reasoning":"xhigh",
 "validation_errors":0,"review_severity":"OK",
 "patch_applied":false,"fallback_used":false}
```

OTel GenAI naming: `gen_ai.usage.input_tokens`, `gen_ai.usage.output_tokens`, `gen_ai.usage.cache_read_tokens`.

**AC:**
- [ ] AC-4.3.1: SaveRunLog создаёт файл если не существует, append если существует
- [ ] AC-4.3.2: Каждый вызов SaveRunLog пишет ровно одну строку + `\n`
- [ ] AC-4.3.3: Output валиден JSON (json.Unmarshal каждой строки)
- [ ] AC-4.3.4: PromptHash("same input") → same output (детерминизм)
- [ ] AC-4.3.5: PromptHash возвращает 8-char hex string

#### Task 4.4: Terminal summary + --metrics-output CLI

**Добавить** в `plan/plan.go`: после завершения Run() формировать и выводить summary в stdout:
```
Plan complete: 7 epics, 43 tasks, 3 waves
Cost: $0.72 | Time: 18m 23s | Cache hit: 64%
Quality: CPL=3, Fanout=6.1, Density=0.43, Gini=0.28
Metrics: plan-metrics.jsonl
```

**Добавить** в `cmd/ralph/plan.go`:
- `--metrics-output PATH` flag → `cfg.PlanMetricsOutput`
- Передать путь в `plan.Run()` через PlanOpts
- plan.Run() вызывает SaveRunLog + SaveRunSummary после завершения

**AC:**
- [ ] AC-4.4.1: Summary выводится в stdout (через ProgressWriter)
- [ ] AC-4.4.2: --metrics-output flag переопределяет config
- [ ] AC-4.4.3: Без --metrics-output → используется default из config
- [ ] AC-4.4.4: JSONL файл содержит PhaseResult строки + финальную RunMetrics строку

---

### Фаза 5: Промпты

**Зависимости:** Фаза 2 (reasoning level), Фаза 3 (patch prompts done)
**Файлы:** `plan/prompts/epic-plan.md`, `plan/prompts/epic-tasks.md`, `plan/prompts/plan.md`

#### Task 5.1: Prompt minimization + architectural instructions

**Рефакторинг** существующих промптов (НЕ создание новых):

1. **epic-plan.md** — добавить архитектурные инструкции:
   - "Define 3-6 forward-only architectural layers"
   - "Each epic specifies which layer(s) it belongs to"
   - "Focus on invariants (exported interfaces), NOT implementation details"
   - "Dependencies ONLY forward (lower layers don't import upper)"

2. **epic-tasks.md** — промежуточная гранулярность:
   - Заменить конкретные сигнатуры на `"assumes {package} provides {capability}"`
   - Один reference example + один anti-example

3. **plan.md** — сократить примеры:
   - Conditional examples: `{{if .IncludeExamples}}...{{end}}`
   - IncludeExamples = true для первой генерации, false для retry (экономия токенов)
   - Цель: ~80-100 строк вместо ~140

4. **Все промпты** — позиционирование контента:
   - Начало: критические правила (YAML, DAG, ID)
   - Середина: детали
   - Конец: формат вывода и ограничения

**AC:**
- [ ] AC-5.1.1: epic-plan.md содержит "forward-only layers" инструкцию
- [ ] AC-5.1.2: epic-tasks.md использует промежуточную гранулярность (не полные сигнатуры)
- [ ] AC-5.1.3: plan.md ≤100 строк (после template rendering без examples)
- [ ] AC-5.1.4: IncludeExamples=false → примеры отсутствуют в rendered prompt
- [ ] AC-5.1.5: Golden files обновлены для всех вариантов

---

### Фаза 6: Interleaved Mode

**Зависимости:** Фазы 1-4 (validation, config, runPhase, metrics)
**Файлы:** `knowledge/read.go`, `knowledge/read_test.go`, `plan/plan.go`, `plan/state.go`, `cmd/ralph/plan.go`, `cmd/ralph/plan_helpers.go`

#### Task 6.1: knowledge/ package extraction

**Создать** `knowledge/` пакет. Извлечь из `runner/knowledge_read.go`:
- `BuildKnowledgeReplacements(paths []string, budget int) (map[string]string, error)`
- `ValidateLearnings(content []byte, maxLines int) (ok bool, lineCount int)`

**Обновить** `runner/knowledge_read.go`: заменить на вызовы `knowledge.BuildKnowledgeReplacements()`.

**Инвариант:** knowledge/ НЕ импортирует plan/, runner/, cmd/, session/, gates/.

**AC:**
- [ ] AC-6.1.1: `go build ./knowledge/` компилируется
- [ ] AC-6.1.2: knowledge/ не имеет imports кроме stdlib
- [ ] AC-6.1.3: runner/ вызывает knowledge.BuildKnowledgeReplacements() вместо локальной функции
- [ ] AC-6.1.4: Все существующие runner/ тесты проходят
- [ ] AC-6.1.5: knowledge/ тесты покрывают happy path + edge cases

#### Task 6.2: Knowledge Bridge injection

**Добавить** в `plan/prompts/epic-tasks.md` placeholder `__KNOWLEDGE__` для knowledge context.

**Добавить** в `plan/plan.go`: при сборке epic-tasks prompt, вызывать `strings.Replace` для `__KNOWLEDGE__` с переданным KnowledgeSummary.

**В cmd/ralph/plan.go:** вызывать `knowledge.BuildKnowledgeReplacements()` и передавать результат в WaveOpts.KnowledgeSummary.

**AC:**
- [ ] AC-6.2.1: epic-tasks prompt содержит knowledge context когда KnowledgeSummary != ""
- [ ] AC-6.2.2: KnowledgeSummary = "" → placeholder убран (пустая строка)
- [ ] AC-6.2.3: Knowledge injection НЕ использует template.Execute (strings.Replace)
- [ ] AC-6.2.4: Golden file тест с и без knowledge

#### Task 6.3: CodeContext extraction (text-based, cmd/ralph/)

**Добавить** в `cmd/ralph/plan.go` функцию `extractCodeContext(cfg *config.Config, budget int) (string, error)`.

Алгоритм:
1. `git diff --name-only HEAD~N..HEAD` — список изменённых файлов
2. Для Go-файлов: regex `^(func|type|var|const)\s+([A-Z]\w*)` — exported symbols
3. Для остальных файлов: только имена файлов
4. Формат: `## Code Context from Wave N\n\nCreated/modified files:\n- file1.go (exports: Type1, Func1)\n- file2.go\n`
5. Trim до budget (по строкам, приоритет: exported symbols > file names)

**Инвариант:** Нет AST parsing. Нет import `go/parser`. Только text + regex. (AD-2)

**AC:**
- [ ] AC-6.3.1: extractCodeContext в t.TempDir() с git repo → возвращает file list
- [ ] AC-6.3.2: Go files → exported symbols extracted via regex
- [ ] AC-6.3.3: Non-Go files → только имена
- [ ] AC-6.3.4: Output ≤ budget (по символам, приблизительно)
- [ ] AC-6.3.5: Пустой diff → пустая строка (не ошибка)

#### Task 6.4: GenerateWave() in plan/

**Добавить** в `plan/plan.go` функцию `GenerateWave()` (см. Types).

Flow:
1. Для каждого epicID в WaveOpts.WaveEpics:
   - Собрать dependency context из CompletedEpics
   - Сгенерировать промпт через GenerateEpicTasksPrompt() с CodeContextSummary и KnowledgeSummary
   - Создать EpicTask для RunPool
2. RunPool(ctx, tasks, sessionFn, MaxConcurrency)
3. Для каждого результата: runPhase() (validate → review → patch)
4. Вернуть map[epicID]content + []PhaseResult

**AC:**
- [ ] AC-6.4.1: GenerateWave с 3 эпиками → 3 результата
- [ ] AC-6.4.2: Dependency context из CompletedEpics включён в prompt
- [ ] AC-6.4.3: CodeContextSummary включён в prompt
- [ ] AC-6.4.4: KnowledgeSummary включён в prompt
- [ ] AC-6.4.5: Partial failure (1 из 3 эпиков fails) → ошибка содержит failed epic ID

#### Task 6.5: Wave loop in cmd/ralph/

**Добавить** в `cmd/ralph/plan.go` логику wave loop:

```
if opts.Interleaved:
    Phase 1: epic-plan (через plan.Run с single epic-plan flow)
    Parse epic-plan → TopoSort → waves

    for waveIdx, waveEpics := range waves:
        // Plan wave
        results, phases := plan.GenerateWave(ctx, cfg, WaveOpts{
            WaveEpics: waveEpics,
            CodeContextSummary: codeContext,
            KnowledgeSummary: knowledgeSummary,
            ...
        })

        // Write per-epic files
        for epicID, content := range results:
            writeAtomic(outputDir/sprint-tasks-{epicID}.md, content)

        // Execute wave via RunnerFunc
        err := runnerFn(ctx, cfg, mergedContent)
        if err != nil:
            handleWaveFailure(err)  // retry/skip/abort

        // Git tag checkpoint
        gitTag("ralph-wave-{waveIdx+1}-complete")

        // Extract code context for next wave
        codeContext = extractCodeContext(cfg, budget)
        knowledgeSummary = knowledge.BuildKnowledgeReplacements(...)
```

**AC:**
- [ ] AC-6.5.1: Integration test с mock runner: 3 волны, каждая получает CodeContext от предыдущей
- [ ] AC-6.5.2: Epic-plan заморожен — один и тот же plan для всех волн
- [ ] AC-6.5.3: Per-epic файлы записываются после каждой волны
- [ ] AC-6.5.4: RunnerFunc вызывается после каждой волны

#### Task 6.6: Wave failure handling + git tags

**Реализовать** обработку сбоев волн:
- Интерактивный режим: prompt [R]etry / [S]kip / [A]bort
- `--no-interactive`: auto-skip
- Git tag: `ralph-{RunID}-wave-{N}-complete` после успешного выполнения волны

**Расширить** `plan/state.go`: добавить CurrentWave, WaveResults в EpicState для crash recovery.

**AC:**
- [ ] AC-6.6.1: Wave failure в interactive → пользователь видит R/S/A menu
- [ ] AC-6.6.2: --no-interactive + wave failure → auto-skip, exit code 1
- [ ] AC-6.6.3: Git tag создаётся после каждой успешной волны
- [ ] AC-6.6.4: EpicState сохраняется с CurrentWave для crash recovery
- [ ] AC-6.6.5: Abort → exit code 3 (user interrupted)

#### Task 6.7: --interleaved + --no-interactive + exit codes

**Добавить** CLI flags:
- `--interleaved` → `cfg.PlanInterleaved`
- `--no-interactive` → `cfg.PlanNoInteractive`

**Exit codes для plan:**
- 0: success (все эпики завершены)
- 1: partial (некоторые эпики skipped)
- 2: error (план не сгенерирован)
- 3: user interrupted (Abort или Ctrl+C)

**AC:**
- [ ] AC-6.7.1: --interleaved flag включает wave loop
- [ ] AC-6.7.2: --no-interactive flag отключает все gate prompts
- [ ] AC-6.7.3: Exit code 0 при полном успехе
- [ ] AC-6.7.4: Exit code 1 при skip хотя бы одного эпика
- [ ] AC-6.7.5: Exit code 2 при ошибке генерации
- [ ] AC-6.7.6: Exit code 3 при Abort или context.Canceled

---

### Фаза 7: Backward Compat + Integration Tests

**Зависимости:** Фазы 1-6
**Файлы:** `plan/plan.go`, `plan/validate.go`, `plan/plan_integration_test.go`, `cmd/ralph/plan_test.go`

#### Task 7.1: V1/v2 artifact detection

**Добавить** в `plan/plan.go`: при обнаружении legacy формата (нет YAML frontmatter в epic-plan, нет `source:` в задачах) — skip детерминистическую валидацию с warning. AI review по-прежнему работает.

**Добавить** в `plan/validate.go`: `IsLegacyFormat(content []byte) bool` — quick check.

**AC:**
- [ ] AC-7.1.1: V1 sprint-tasks.md (без epic-plan YAML) → validation skipped, warning logged
- [ ] AC-7.1.2: V2 план с epic-plan → validation works normally
- [ ] AC-7.1.3: Existing .ralph.yaml без новых полей → defaults applied, plan works

#### Task 7.2: Integration tests

**Добавить/обновить** integration тесты:
1. `plan/plan_integration_test.go`: full flow single-phase с mock session — generate → validate → review OK
2. `plan/plan_integration_test.go`: full flow two-phase — epic-plan → validate → tasks → cross-review
3. `plan/plan_integration_test.go`: validation failure → regeneration
4. `plan/plan_integration_test.go`: review issues → patch → accept
5. `plan/plan_integration_test.go`: post-patch validation fail → fallback
6. `cmd/ralph/plan_test.go`: interleaved mock flow — 2 waves с code context injection

**AC:**
- [ ] AC-7.2.1: Все 6 integration tests проходят
- [ ] AC-7.2.2: Interleaved test покрывает минимум 2 волны с code context
- [ ] AC-7.2.3: `go test ./plan/... -cover` > 80%
- [ ] AC-7.2.4: `go test ./...` — все тесты проходят (включая runner/, config/)

---

## Testing Strategy

### Unit Tests

- **Table-driven** для всех validation checks (ValidateEpicPlan: 9 × positive + negative = 18+ cases)
- **Golden files** для всех prompt functions (existing pattern: `testdata/TestName.golden` с `-update`)
- **Math tests** для metrics: AggregatePhases, ComputeStructuralMetrics, Gini coefficient
- **Determinism test**: ValidateEpicPlan(sameInput) × 100 → identical results (property-based)

### Integration Tests

- Mock session (testutil.MockClaude) для full flow tests
- Mock RunnerFunc для interleaved tests
- Real git repo (t.TempDir + git init) для CodeContext extraction

### What NOT to test

- Template rendering details — covered by golden files
- Claude output parsing — existing session tests
- Config loading — existing config tests

### Golden Files

При изменении промптов: `go test ./plan/ -update` для регенерации golden files. CI без `-update` = fail при mismatch.

---

## Post-MVP (Deferred)

| Item | FR | Reason | When |
|------|-----|--------|------|
| Trend metrics (скользящее среднее, anomaly detection) | FR35 | Требует persistence между запусками; JSONL + jq достаточен | После 10+ реальных запусков |
| AST-enrichment CodeContext (go/parser, TS regex) | — | Text-based покрывает 80% пользы за 20% сложности | После данных о качестве context |
| PlanQualityScore composite (weighted sum) | FR34 | Веса arbitrary без данных; raw metrics достаточны | После калибровки на 10+ запусках |
| InterfaceConsistency metric (текстовый анализ) | — | Требует NLP-level parsing cross-epic references | Отдельный spike |
| Cross-model review | — | Vision scope, большие архитектурные изменения | v4.0+ |
| Prometheus metrics endpoint | — | Vision scope | v4.0+ |

---

## Dependencies

| Пакет | Зависимость | Примечание |
|-------|------------|-----------|
| `crypto/sha256` | stdlib | Для PromptHash |
| `encoding/json` | stdlib | Для JSONL export |
| `math` | stdlib | Для Gini coefficient |
| `os/exec` | stdlib | Для git commands в extractCodeContext |
| **Нет новых external deps** | — | Правило: ≤3 direct deps |

---

## Notes

### Порядок реализации

Фазы 1-2 можно делать параллельно (нет зависимостей). Фаза 3 зависит от 1+2. Фаза 4 зависит от 3. Фаза 5 можно параллельно с 4. Фаза 6 зависит от 1-4. Фаза 7 — финальная.

```
Фаза 1 (validation)  ──┐
                        ├── Фаза 3 (flow refactor) ── Фаза 4 (observability) ──┐
Фаза 2 (config)       ──┘                                                      ├── Фаза 6 (interleaved) ── Фаза 7 (polish)
                              Фаза 5 (prompts) ────────────────────────────────┘
```

### Миграционный путь

1. Все изменения на ветке `feat/planner-v3`
2. Существующие тесты должны проходить на каждой фазе
3. После Фазы 3: ralph plan v3 работает в batch mode (без interleaved)
4. После Фазы 6: interleaved mode доступен через --interleaved
5. Финальный PR: merge в main после всех integration tests

### Рабочий процесс (для ralph plan на этом tech-spec)

Этот tech-spec — входной документ для `ralph plan`. Запустить:
```bash
cd /path/to/target-project
ralph plan --input docs/sprint-artifacts/tech-spec-planner-v3.md:requirements \
           --input docs/project-context.md:technical_context \
           --input docs/architecture.md:architecture
```
