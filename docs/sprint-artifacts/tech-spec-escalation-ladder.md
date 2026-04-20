# Tech-Spec: Единая эскалационная лестница

**Создан:** 2026-03-17
**Статус:** Ready for Development
**Источники:** all-open-issues.md, verification-3trigger-design.md, interview-tracker.md, session-summary-replan.md, 2 feedback memory files

---

## Обзор

### Постановка проблемы

bmad-ralph имеет 20 открытых архитектурных проблем (P-01..P-22), сгруппированных в 6 кластеров. Ключевые дефициты:

1. **Нет обнаружения застревания (stuck detection)** — единственный критерий прогресса: HEAD SHA изменился. Если Claude пишет код, но не коммитит (нормальная мульти-итерационная модель: 5-6 итераций на задачу) — система не отличает "работает" от "застрял".
2. **Нет replanning** — epic-plan генерируется раз и заморожен. Если задача невыполнима, план не адаптируется.
3. **Нет verify_command** — объективного теста (`go test`, `npm test`) не запускается. Единственный сигнал успеха: HEAD changed.
4. **Cascade skip ломает зависимости** — пропуск эпика не учитывает транзитивные зависимости в DAG.

### Решение

Единая эскалационная лестница с 3 триггерами и 6 шагами (Steps 0-5). Каждый триггер — точка входа в ту же цепочку от дешёвого к дорогому:

```
Step 0: Haiku diagnostic ($0.02)  → "continue / rewrite / prerequisite"
Step 1: Error injection ($0)      → verify_command errors в prompt, 2 retry
Step 2: Haiku rewrite ($0.05)     → переписать задачу, reset counters
Step 3: Epic regen ($0.30)        → перегенерировать задачи эпика
Step 4: Tail replan ($0.50-1.00)  → перегенерировать ВСЕ оставшиеся волны
Step 5: Cascade skip (temporary)  → лог для человека, продолжение волны
```

### Scope

**В scope (этот spec):**
- Foundation: cascade skip (F-1), verify_command (F-2), GenWave retry (F-3), BLOCKER marker (F-4), progressFiles (F-5)
- Подтверждения: С-1 (stuck threshold), С-2 (skip resume), С-4 (crash detection)
- Лестница: Steps 0-5 с тремя триггерами (STUCK, SPINNING, EXHAUSTED)
- Обязательные изменения: M-1..M-5
- Новые конфиг-поля, промпты, escalation state machine

**Вне scope (Growth/Backlog):**
- С-3: shared_files → DAG зависимости (эпики sequential, conflicts невозможны)
- С-5: Tiered review (Phase 2 по interview-tracker.md С-5; all-open-issues.md относит P-09/P-15 к Phase 3 — используем Phase 3 как conservative default, при необходимости сдвинуть в Phase 2)
- P-07: InjectSharedFileDeps
- P-09: DynamicChunkSize improvements
- P-15/P-16: Review monitoring
- P-17: NDI checkpoints
- P-20: Task output contract
- Reference patching (proactive, между волнами)
- Rollback mechanism (verify_command delta comparison)
- Escalation metrics dashboard

---

## Контекст для разработки

### Паттерны кодовой базы

Из CLAUDE.md и rules файлов — обязательно соблюдать:

- **Go module:** `github.com/bmad-ralph/bmad-ralph`, go 1.25
- **Направление зависимостей:** `cmd/ralph → runner → session, gates, config` / `cmd/ralph → plan → session, config`. `config` = leaf package. Циклы запрещены.
- **Exit codes** только в `cmd/ralph/`. Пакеты возвращают errors, никогда `os.Exit`.
- **Config** парсится один раз, передаётся по pointer, NEVER mutated at runtime.
- **Error wrapping:** `fmt.Errorf("pkg: op: %w", err)` — ВСЕ returns в функции с одним prefix.
- **Sentinel errors:** `var ErrX = errors.New("описание")`. Проверка: `errors.Is`, не type assertion.
- **Тесты:** table-driven, Go stdlib (без testify), `t.TempDir()`, golden files с `-update`.
- **Именование тестов:** `Test<Type>_<Method>_<Scenario>`.
- **Mock Claude:** scenario-based JSON через `config.ClaudeCommand` (self-reexec TestMain).
- **CRLF:** автоматически фиксится PostToolUse hook. Все файлы LF.
- **3 direct deps:** cobra, yaml.v3, fatih/color. Новые зависимости требуют обоснования.

### Файлы для справки (точные пути и строки)

| Файл | Что смотреть | Строки |
|------|-------------|--------|
| `runner/runner.go` | Основной execute loop: task iteration loop (972+), execute retry inner loop (1029-1436), stuck detection (1276-1295), execute exhaustion (1354-1407), review exhaustion (1716-1776) | 972: task loop; 1029-1436: review cycle + execute retry |
| `runner/git.go` | DirtyFiles (фильтрует `??`, для progress нужна НОВАЯ функция), HeadCommit, AutoCommit | 170-193 (DirtyFiles) |
| `runner/prompts/execute.md` | Текущий execute prompt | Полный файл (~130 строк) |
| `runner/prompts/review.md` | Текущий review prompt | Полный файл (~173 строки) |
| `config/config.go` | Config struct (26-78), Validate() (240-349), applyPlanDefaults (122-144) | Новые поля вставлять перед строкой 73 (FindingsChunkSize) |
| `config/defaults.yaml` | Текущие defaults | Полный файл (~36 строк) |
| `cmd/ralph/plan.go` | runInterleaved (499-803), wave loop (612-785), waveEnd label (754), **RunnerFn вызывается per-wave** (708-711) | 708: `opts.RunnerFn(ctx, cfg, merged)` — merged = все эпики волны |
| `cmd/ralph/run.go` | runEpics (175-299): per-epic execution, state management | 259: `runner.Run(ctx, cfg)` |
| `plan/state.go` | EpicState struct, SaveState | 16-26 (struct), 29-58 (Save/Load) |
| `plan/dag.go` | **DAG struct**: `type DAG struct { Nodes []string; DependsOn map[string][]string }`, TopoSort | 16-19 (struct), 24+ (TopoSort) |
| `plan/plan.go` | GenerateWave, RunPool | 1-100+ |
| `session/session.go` | Options struct, Execute() | 43-59 (Options) |

### Технические решения (все принятые)

**Правила владельца (R-1..R-6):**

- **R-1:** Мульти-итерационная модель. Одна задача = 5-6 execute итераций. No-commit = НОРМАЛЬНО. Stuck = НУЛЕВОЙ прогресс (dirty files не меняются) за N итераций.
- **R-2:** Нельзя скипать навсегда. Skip = ВРЕМЕННОЕ состояние до rewrite/replan. Каждая задача нужна для продукта.
- **R-3:** Реплэн автоматический. Non-interactive mode полностью самостоятелен.
- **R-4:** Claude следует ЗАДАЧЕ, не LEARNINGS. LEARNINGS = контекст для rewriter/replanner, но executor их не "выполняет".
- **R-5:** Глубокое исследование перед решениями.
- **R-6:** Один вопрос — один ответ (для интервью; в коде = одна задача = одна ответственность).

**Подтверждения (С-1..С-5):**

- **С-1:** stuck_threshold=3 (уже есть в config). progressFiles() — НОВАЯ локальная unexported функция в runner.go (НЕ метод GitClient). `git status --porcelain` включая untracked. Не трогаем GitClient interface.
- **С-2:** Skip resume при consecutiveNoCommit >= threshold (3 строки в runner.go перед строкой 1424).
- **С-4:** MinProgressTurns=3 — crash session (2 turns, $0.03) не считается stuck attempt.
- **С-5:** Tiered review — Phase 2 по interview-tracker.md. all-open-issues.md относит к Phase 3. Расхождение зафиксировано; не блокирует текущий spec.

**Обязательные изменения (M-1..M-5 из верификации):**

- **M-1:** "continue" из Step 0 = reset executeAttempts + 1 доп. review cycle. Max 1 continue/task (diagnosticContinueCount).
- **M-2:** После rewrite (Step 2) повторный stuck → сразу Step 3 (пропуск Step 1). Флаг wasRewritten.
- **M-3:** BLOCKER marker → быстрый путь сразу в Step 3 (epic regen), минуя Steps 1-2.
- **M-4:** Truncate verify_command output до 2000 символов (maxVerifyOutputLen const).
- **M-5:** Wave loop restructure для Step 4 — outer retry loop pattern в runInterleaved.

**Подвопросы D-sub-1..D-sub-4 (owner-approved defaults):**

Следующие подвопросы интервью формально не были закрыты (status "pending" в interview-tracker.md). Данный spec использует рекомендованные варианты как defaults. Все параметры настраиваемы через конфиг — владелец может переопределить:

- **D-sub-1 (spinning лимит):** Используем текущий 18 (3×6). Для override: `max_iterations` + `max_review_iterations` в конфиге.
- **D-sub-2 (tail vs epic-scoped replan):** Tail replan (Step 4) — проще для Phase 1, настраивается через `tail_replan_max`.
- **D-sub-3 (human gate при реплэне):** Interactive = emergency gates на каждом decision point, non-interactive = полностью авто. Настраивается через `gates_enabled`.
- **D-sub-4 (standalone blocker persistence):** Не реализуется (standalone = legacy path). Фокус на interleaved mode.

---

## План реализации

### Архитектура эскалационной лестницы

```
                    ┌─────────────┐
                    │   TRIGGERS   │
                    └──────┬──────┘
                           │
         ┌─────────────────┼─────────────────┐
         │                 │                 │
    ┌────▼────┐      ┌────▼────┐      ┌────▼────┐
    │  STUCK   │      │EXHAUSTED│      │SPINNING │
    │dirtyFiles│      │attempts │      │review   │
    │unchanged │      │exhausted│      │cycles   │
    │3 iter    │      │dirty OK │      │exhausted│
    └────┬────┘      └────┬────┘      └────┬────┘
         │                │                │
         │           ┌────▼────┐           │
         │           │ Step 0  │           │
         │           │Haiku    │           │
         │           │diagnose │           │
         │           └────┬────┘           │
         │      ┌─────────┼──────┐         │
         │      │         │      │         │
         │  continue   rewrite prereq     │
         │      │         │      │         │
    ┌────▼──────▼───┐     │   ┌──▼──┐      │
    │   Step 1      │     │   │Jump │      │
    │Error injection│     │   │to 3 │      │
    │2 retry        │     │   └──┬──┘      │
    └───────┬───────┘     │      │         │
            │             │      │         │
    ┌───────▼─────────────▼──────┼─────────▼──┐
    │          Step 2                          │
    │    Haiku rewrite task                   │
    │    reset counters, retry                │
    └───────────────┬─────────────────────────┘
                    │ wasRewritten=true, stuck again
    ┌───────────────▼─────────────────────────┐
    │          Step 3: Epic regen              │
    │    regen remaining tasks of epic        │
    │    max 1 per epic                       │
    └───────────────┬─────────────────────────┘
                    │ epic regen failed
    ┌───────────────▼─────────────────────────┐
    │       Step 4: Tail replan               │
    │    regen ALL remaining waves            │
    │    max 1 per run                        │
    └───────────────┬─────────────────────────┘
                    │ tail replan failed
    ┌───────────────▼─────────────────────────┐
    │       Step 5: Cascade skip              │
    │    temporary skip + diagnostic log      │
    │    BFS cascade через DAG                │
    └─────────────────────────────────────────┘

    BLOCKER marker: быстрый путь → Step 3 (M-3)
```

### Защита от бесконечных циклов

| Шаг | Счётчик | Scope | Max | При max |
|-----|---------|-------|-----|---------|
| Step 0 | `DiagnosticDone` | per task | 1 | → Step 2 |
| Step 0 "continue" | `DiagnosticContinueCount` | per task | 1 | → Step 2 |
| Step 1 | `ErrorInjectionRetries` | per task | 2 | → Step 2 |
| Step 2 | `WasRewritten` | per task | 1 (bool) | → Step 3 |
| Step 3 | `epicRegenCount` | per epic | 1 | → Step 4 |
| Step 4 | `TailReplanDone` | per run | 1 (bool) | → Step 5 |
| Step 5 | N/A | — | N/A | cascade skip + log |

### Взаимодействие escalation с GatesEnabled

Escalation ladder = автоматический non-interactive path (R-3). Взаимодействие с GatesEnabled:

- **GatesEnabled=false (non-interactive):** Escalation ladder работает полностью автоматически. Steps 0-5 выполняются без вмешательства человека.
- **GatesEnabled=true (interactive):** Escalation ladder работает автоматически ДО исчерпания (Step 5). Emergency gate = fallback ПОСЛЕ исчерпания лестницы. Порядок: Step 0 → Step 1 → Step 2 → Step 3 → Step 4 → Step 5 → emergency gate (R/S/A). Человек вмешивается только если ВСЯ лестница не помогла.
- Существующие emergency gates (при execute exhaustion, similarity loop) срабатывают ПОСЛЕ escalation ladder, не вместо неё.

### Новые поля конфига

Добавить в `config/config.go` struct Config (перед строкой 73, т.е. перед `FindingsChunkSize`):

```go
// Escalation ladder config fields
VerifyCommand          string  `yaml:"verify_command"`           // Команда верификации, e.g. "go test ./..."
MinProgressTurns       int     `yaml:"min_progress_turns"`       // Min turns для считания сессии attempt (default: 3)
DiagnosticModel        string  `yaml:"diagnostic_model"`         // Model для Step 0 diagnostic (default: "claude-haiku-4-5")
RewriteModel           string  `yaml:"rewrite_model"`            // Model для Step 2 rewrite (default: "claude-haiku-4-5")
RegenModel             string  `yaml:"regen_model"`              // Model для Steps 3-4 regen/replan (default: "claude-sonnet-4-6")
TailReplanMax          int     `yaml:"tail_replan_max"`          // Max tail replans per run (default: 1)
EscalationBudgetUSD    float64 `yaml:"escalation_budget_usd"`    // Per-task escalation budget (default: 2.0)
```

Типы, имена YAML, defaults:

| Go field | YAML name | Go type | Default | Validation |
|----------|-----------|---------|---------|------------|
| `VerifyCommand` | `verify_command` | `string` | `""` (disabled) | — |
| `MinProgressTurns` | `min_progress_turns` | `int` | `3` | `>= 0` |
| `DiagnosticModel` | `diagnostic_model` | `string` | `"claude-haiku-4-5"` | не пустой если задан |
| `RewriteModel` | `rewrite_model` | `string` | `"claude-haiku-4-5"` | не пустой если задан |
| `RegenModel` | `regen_model` | `string` | `"claude-sonnet-4-6"` | не пустой если задан |
| `TailReplanMax` | `tail_replan_max` | `int` | `1` | `>= 1` |
| `EscalationBudgetUSD` | `escalation_budget_usd` | `float64` | `2.0` | `>= 0` |

Exported defaults constants (в `config/config.go`):

```go
const (
    DefaultMinProgressTurns    = 3
    DefaultDiagnosticModel     = "claude-haiku-4-5"
    DefaultRewriteModel        = "claude-haiku-4-5"
    DefaultRegenModel          = "claude-sonnet-4-6"
    DefaultTailReplanMax       = 1
    DefaultEscalationBudgetUSD = 2.0
    DefaultVerifyOutputMax     = 2000
)
```

**MinProgressTurns=0 в YAML:** При `min_progress_turns: 0` в конфиге, `applyEscalationDefaults` перезапишет на default 3 (проверка `== 0`). Для полного отключения crash detection используйте большое значение (e.g. `min_progress_turns: 999`). Документировать в defaults.yaml.

### Новые файлы

#### 1. `runner/escalation.go` (~250 LOC)

**Назначение:** State machine эскалационной лестницы. Functions Steps 0-5, verify_command, BLOCKER parser. **НЕ содержит** progressFiles/filesChanged (они в runner.go по решению С-1).

**Public API:**

```go
// TaskEscalation хранит per-task escalation state (в памяти, не персистится).
// Phase 2 improvement: персистенция в EpicState или .ralph/escalation-state.json
// для восстановления после crash (см. задачу 2.9).
type TaskEscalation struct {
    ErrorInjectionRetries    int
    WasRewritten             bool
    DiagnosticDone           bool
    DiagnosticContinueCount  int
    BlockerReason            string  // set when BLOCKER marker detected
    OriginalTaskBackup       string  // path to backup before rewrite
}

// DiagnosticResult — результат Step 0 Haiku diagnostic.
type DiagnosticResult struct {
    Action string // "continue", "rewrite", "prerequisite"
    Reason string // explanation for logging
}

// RunDiagnostic выполняет Step 0: Haiku диагностику задачи.
// Возвращает DiagnosticResult с рекомендацией действия.
func RunDiagnostic(ctx context.Context, cfg *config.Config, taskText string, verifyOutput string, learnings string, fileTree string) (*DiagnosticResult, error)

// RewriteTask выполняет Step 2: Haiku переписывание задачи.
// Возвращает новый текст задачи. Backup оригинала сохраняется в .ralph/task-originals/.
func RewriteTask(ctx context.Context, cfg *config.Config, taskText string, verifyOutput string, learnings string, fileTree string) (string, error)

// RegenEpic выполняет Step 3: перегенерация оставшихся задач эпика.
// Возвращает новый контент sprint-tasks файла (completed tasks preserved).
func RegenEpic(ctx context.Context, cfg *config.Config, epicDesc string, completedTasks string, failedTask string, verifyOutput string, learnings string) (string, error)

// RunVerifyCommand выполняет verify_command и возвращает truncated output.
// Если verify_command пуст — возвращает "", nil.
// Парсинг команды: exec.CommandContext(ctx, "sh", "-c", cfg.VerifyCommand)
// (оболочка разбирает аргументы; на Windows WSL "sh" доступен).
func RunVerifyCommand(ctx context.Context, cfg *config.Config) (string, error)

// ParseBlocker ищет [BLOCKER: reason] в raw session output.
// Возвращает reason или "" если не найден.
func ParseBlocker(rawOutput string) string
```

**Зависимости:** `config`, `session` (для Claude calls). Не импортирует другие пакеты runner — вызывается из runner.go, не наоборот.

**ВАЖНО:** `RunDiagnostic`, `RewriteTask`, `RegenEpic` вызывают `session.Execute` с соответствующей моделью из конфига. Каждая функция собирает prompt из embedded шаблона, вызывает Claude, парсит результат.

#### 2. `runner/escalation_test.go` (~400 LOC)

Тесты для всех публичных функций escalation.go. Mock Claude через self-reexec pattern.

#### 3. `runner/prompts/diagnostic.md` (~30 LOC)

**Примечание по языку:** Промпты написаны на русском для consistency с проектом. Если качество ответов Haiku на русском окажется ниже ожидаемого, можно перевести на английский (LLM-facing) с сохранением русских комментариев/логов.

```markdown
Ты анализируешь застрявшую задачу. Исполнитель попытался {{.Attempts}} раз,
модифицировал файлы, но не смог закоммитить.

Проанализируй контекст и рекомендуй ОДНО из трёх действий:

- **continue** — задаче нужно больше времени, дай ещё 3 попытки
- **rewrite** — описание задачи некорректно/устарело, нужно переписать
- **prerequisite** — отсутствует зависимость, нужно добавить предварительную задачу

## Задача

{{.TaskText}}

## Ошибки verify_command

{{if .VerifyOutput}}{{.VerifyOutput}}{{else}}(verify_command не настроен или вернул пустой output){{end}}

## Недавние знания (LEARNINGS)

{{.Learnings}}

## Изменённые файлы

{{.DirtyFiles}}

## Структура проекта

{{.FileTree}}

Ответь СТРОГО в формате:
ACTION: <continue|rewrite|prerequisite>
REASON: <объяснение в одну строку>
```

#### 4. `runner/prompts/rewrite.md` (~40 LOC)

```markdown
Перепиши эту задачу, чтобы исправить проблемы, мешающие выполнению.
Сохрани ТОТ ЖЕ intent и acceptance criteria.
Исправь: пути к файлам, имена функций, ссылки на API, подход.

## Оригинальная задача

{{.TaskText}}

## Известные ошибки (verify_command)

{{if .VerifyOutput}}{{.VerifyOutput}}{{else}}(verify_command не настроен){{end}}

## Структура проекта

{{.FileTree}}

## Недавние знания (LEARNINGS)

{{.Learnings}}

Выведи ТОЛЬКО переписанный текст задачи, без объяснений.
Формат: та же markdown-структура что и оригинал.
НЕ добавляй маркеры `- [ ]` или `- [x]` — только текст задачи.
```

#### 5. `runner/prompts/regen-epic.md` (~50 LOC)

```markdown
Перегенерируй оставшиеся задачи для этого эпика.

## Описание эпика

{{.EpicDescription}}

## Уже выполненные задачи

{{.CompletedTasks}}

## Задача, которая провалилась

{{.FailedTask}}

## Причина провала

{{.FailureReason}}

## Ошибки verify_command

{{if .VerifyOutput}}{{.VerifyOutput}}{{else}}(verify_command не настроен){{end}}

## Недавние знания (LEARNINGS)

{{.Learnings}}

## Текущее состояние кода

{{.CodeState}}

ВАЖНО:
- НЕ генерируй задачи идентичные провалившимся. Измени подход, разбей иначе, добавь prerequisites.
- Каждая задача = одно атомарное изменение.
- Формат: markdown список с `- [ ]` маркерами.
- Каждая задача должна иметь чёткие acceptance criteria.
- Учитывай уже выполненные задачи — не дублируй то что уже сделано.
```

#### 6. `runner/prompts/replan.md` (~60 LOC)

```markdown
Перегенерируй оставшуюся часть плана разработки.

## Текущий epic-plan

{{.EpicPlan}}

## Выполненные эпики

{{.CompletedEpics}}

## Провалившиеся/пропущенные эпики

{{.FailedEpics}}

## Причины провала

{{.FailureReasons}}

## Недавние знания (LEARNINGS)

{{.Learnings}}

## Текущее состояние кода

{{.CodeState}}

ВАЖНО:
- Сохрани формат epic-plan (YAML frontmatter + markdown body).
- НЕ включай уже выполненные эпики.
- Учитывай depends_on между эпиками.
- Каждый эпик должен иметь id, title, depends_on, shared_files.
- НЕ генерируй эпики идентичные провалившимся — измени подход.
```

### Модифицируемые файлы

#### 1. `config/config.go`

**Изменения:**

1. Добавить новые поля в struct Config (перед строкой 73, до `FindingsChunkSize`):
```go
VerifyCommand          string  `yaml:"verify_command"`
MinProgressTurns       int     `yaml:"min_progress_turns"`
DiagnosticModel        string  `yaml:"diagnostic_model"`
RewriteModel           string  `yaml:"rewrite_model"`
RegenModel             string  `yaml:"regen_model"`
TailReplanMax          int     `yaml:"tail_replan_max"`
EscalationBudgetUSD    float64 `yaml:"escalation_budget_usd"`
```

2. Добавить exported defaults constants (после строки 106, рядом с существующими plan defaults):
```go
const (
    DefaultMinProgressTurns    = 3
    DefaultDiagnosticModel     = "claude-haiku-4-5"
    DefaultRewriteModel        = "claude-haiku-4-5"
    DefaultRegenModel          = "claude-sonnet-4-6"
    DefaultTailReplanMax       = 1
    DefaultEscalationBudgetUSD = 2.0
    DefaultVerifyOutputMax     = 2000
)
```

3. Добавить `applyEscalationDefaults` (рядом с `applyPlanDefaults`, строка ~144):
```go
func applyEscalationDefaults(cfg *Config) {
    if cfg.MinProgressTurns == 0 {
        cfg.MinProgressTurns = DefaultMinProgressTurns
    }
    if cfg.DiagnosticModel == "" {
        cfg.DiagnosticModel = DefaultDiagnosticModel
    }
    if cfg.RewriteModel == "" {
        cfg.RewriteModel = DefaultRewriteModel
    }
    if cfg.RegenModel == "" {
        cfg.RegenModel = DefaultRegenModel
    }
    if cfg.TailReplanMax == 0 {
        cfg.TailReplanMax = DefaultTailReplanMax
    }
    if cfg.EscalationBudgetUSD == 0 {
        cfg.EscalationBudgetUSD = DefaultEscalationBudgetUSD
    }
}
```

4. Добавить Validate правила (после строки 347):
```go
if cfg.MinProgressTurns < 0 {
    return fmt.Errorf("config: validate: min_progress_turns must be >= 0, got %d", cfg.MinProgressTurns)
}
if cfg.TailReplanMax < 1 {
    return fmt.Errorf("config: validate: tail_replan_max must be >= 1, got %d", cfg.TailReplanMax)
}
if cfg.EscalationBudgetUSD < 0 {
    return fmt.Errorf("config: validate: escalation_budget_usd must be >= 0, got %.2f", cfg.EscalationBudgetUSD)
}
```

5. Вызвать `applyEscalationDefaults(cfg)` в Load() — **3 места**, рядом с каждым вызовом `applyPlanDefaults`:
   - Строка 198 (после yaml.Unmarshal в projectConfig branch)
   - Строка 216 (после yaml.Unmarshal в configPath branch)
   - Строка 228 (финальный, после merge defaults)

**Est. LOC delta:** +50

#### 2. `config/defaults.yaml`

Добавить новые defaults (после строки 36):
```yaml
min_progress_turns: 3
diagnostic_model: "claude-haiku-4-5"
rewrite_model: "claude-haiku-4-5"
regen_model: "claude-sonnet-4-6"
tail_replan_max: 1
escalation_budget_usd: 2.0
```

**Est. LOC delta:** +6

#### 3. `runner/runner.go` — ОСНОВНЫЕ ИЗМЕНЕНИЯ

**progressFiles и filesChanged — unexported функции в runner.go (С-1):**

```go
// progressFiles возвращает sorted список dirty+untracked файлов для progress detection.
// Использует git status --porcelain, включает untracked (??), исключает ignored (!!).
// НЕ метод GitClient — progress detection забота runner'а, не git'а (С-1).
func progressFiles(ctx context.Context, projectRoot string) ([]string, error) {
    cmd := exec.CommandContext(ctx, "git", "status", "--porcelain")
    cmd.Dir = projectRoot
    output, err := cmd.Output()
    if err != nil {
        return nil, fmt.Errorf("runner: progress files: %w", err)
    }
    var files []string
    for _, line := range strings.Split(string(output), "\n") {
        line = strings.TrimRight(line, "\r\n")
        if line == "" || strings.TrimSpace(line) == "" {
            continue
        }
        // Skip ignored (!!) entries only. Include untracked (??) for progress detection.
        if strings.HasPrefix(line, "!!") {
            continue
        }
        if len(line) > 3 {
            files = append(files, line[3:])
        }
    }
    sort.Strings(files)
    return files, nil
}

// filesChanged compares two sorted file snapshots. Returns true if content differs.
func filesChanged(prev, current []string) bool {
    if len(prev) != len(current) {
        return true
    }
    for i := range prev {
        if prev[i] != current[i] {
            return true
        }
    }
    return false
}
```

**getFileTree и getLearningsContent — helper функции в runner.go:**

```go
// getFileTree returns the project file tree via git ls-files for use in escalation prompts.
// Returns empty string on error (graceful degradation).
func getFileTree(ctx context.Context, projectRoot string) string {
    cmd := exec.CommandContext(ctx, "git", "ls-files")
    cmd.Dir = projectRoot
    output, err := cmd.Output()
    if err != nil {
        return ""
    }
    return strings.TrimSpace(string(output))
}

// getLearningsContent reads LEARNINGS.md from project root for escalation prompts.
// Returns empty string if file doesn't exist or on error (graceful degradation).
func getLearningsContent(projectRoot string) string {
    data, err := os.ReadFile(filepath.Join(projectRoot, "LEARNINGS.md"))
    if err != nil {
        return ""
    }
    return string(data)
}
```

**Point A: Stuck detection (строки 1276-1295)**

Текущий код:
```go
if headAfter == cycleStartSHA {
    consecutiveNoCommit++
    if r.Cfg.StuckThreshold > 0 && consecutiveNoCommit >= r.Cfg.StuckThreshold {
        stuckMsg := fmt.Sprintf("No commit in last %d attempts...", consecutiveNoCommit)
        if err := InjectFeedback(r.TasksFile, taskDescription(taskText), stuckMsg); err != nil {
            log.Warn(...)
        }
    }
    needsRetry = true
}
```

Новый код — **функция-обработчик вместо inline logic**:

```go
if headAfter == cycleStartSHA {
    // F-5/C-1: progress detection через dirty+untracked files
    currentFiles, _ := progressFiles(ctx, r.Cfg.ProjectRoot)
    if !filesChanged(prevProgressSnapshot, currentFiles) {
        consecutiveNoCommit++
        log.Info("no progress detected", "count", fmt.Sprintf("%d", consecutiveNoCommit))
    } else {
        log.Info("progress detected via worktree changes")
        // НЕ инкрементируем consecutiveNoCommit — dirty files менялись
    }
    prevProgressSnapshot = currentFiles

    // STUCK trigger: progressFiles не менялись N итераций
    if r.Cfg.StuckThreshold > 0 && consecutiveNoCommit >= r.Cfg.StuckThreshold {
        log.Warn("STUCK detected", "task", taskText, "count", fmt.Sprintf("%d", consecutiveNoCommit))
        action, escErr := r.handleStuck(ctx, taskText, &taskEsc, prevProgressSnapshot)
        if escErr != nil {
            return escErr
        }
        switch action {
        case escalationRetry:
            consecutiveNoCommit = 0
            needsRetry = true
            continue
        case escalationRewrite:
            // handleRewrite called inside handleStuck
            continue
        case escalationEpicRegen:
            // handleEpicRegen called, continue outer loop
            continue
        case escalationSkip:
            wasSkipped = true
            skipTask = true
            break
        }
    }
    needsRetry = true
}
```

Добавить перед execute loop (после строки 971):
```go
var prevProgressSnapshot []string
var taskEsc TaskEscalation
```

**Point B: Execute attempts exhausted (строки 1354-1407)**

Текущий код: emergency gate или fatal error.

Новый код — перед emergency gate block:
```go
if needsRetry {
    executeAttempts++
    if executeAttempts >= r.Cfg.MaxIterations {
        // С-4: crash detection — low-effort sessions don't count
        // (handled earlier: if turns < MinProgressTurns, executeAttempts not incremented)

        // EXHAUSTED trigger: dirty files менялись, но execute exhausted
        currentFiles, _ := progressFiles(ctx, r.Cfg.ProjectRoot)
        dirtyChanged := filesChanged(prevProgressSnapshot, currentFiles)

        if dirtyChanged && !taskEsc.DiagnosticDone {
            action, escErr := r.handleExhausted(ctx, taskText, &taskEsc, prevProgressSnapshot)
            if escErr != nil {
                return escErr
            }
            switch action {
            case escalationRetry:
                executeAttempts = 0
                continue
            case escalationRewrite:
                continue
            case escalationEpicRegen:
                continue
            }
        }

        // Fallback to existing emergency gate behavior...
        // (existing code from lines 1361-1407)
    }
}
```

**Point C: Review cycles exhausted (строки 1716-1776)**

Текущий код: emergency gate или skip+continue.

Новый код — перед emergency gate:
```go
reviewCycles++
if reviewCycles >= r.Cfg.MaxReviewIterations {
    log.Error("SPINNING detected", "task", taskText, "cycles", fmt.Sprintf("%d", reviewCycles))

    // SPINNING trigger → Step 2 (rewrite, если ещё не было) или Step 3
    action, escErr := r.handleSpinning(ctx, taskText, &taskEsc, prevProgressSnapshot)
    if escErr != nil {
        return escErr
    }
    switch action {
    case escalationRewrite:
        continue
    case escalationEpicRegen:
        continue
    case escalationSkip:
        wasSkipped = true
        skipTask = true
        break
    }

    // Fallback emergency gate (если gates enabled)...
}
```

**Escalation — функции вместо goto:**

```go
// escalationAction represents the result of an escalation step.
type escalationAction int

const (
    escalationRetry     escalationAction = iota // retry current task
    escalationRewrite                            // task was rewritten, restart
    escalationEpicRegen                          // epic was regenerated, restart
    escalationSkip                               // cascade skip
)

// handleStuck processes STUCK trigger: Step 1 (error injection) → Step 2 (rewrite) → Step 3 (epic regen).
func (r *Runner) handleStuck(ctx context.Context, taskText string, taskEsc *TaskEscalation, prevSnapshot []string) (escalationAction, error) {
    // M-2: после rewrite повторный stuck → сразу Step 3
    if taskEsc.WasRewritten {
        return r.handleEpicRegen(ctx, taskText, taskEsc)
    }
    // Step 1: error injection (max 2 retries)
    if taskEsc.ErrorInjectionRetries < 2 {
        verifyOut, _ := RunVerifyCommand(ctx, r.Cfg)
        taskEsc.ErrorInjectionRetries++
        if verifyOut != "" {
            // inject verify output into next execute via appendSysPrompt
            return escalationRetry, nil
        }
        // verify_command пуст → generic feedback, still counts as retry
        return escalationRetry, nil
    }
    // Step 1 exhausted → Step 2 (rewrite)
    return r.handleRewrite(ctx, taskText, taskEsc)
}

// handleExhausted processes EXHAUSTED trigger: Step 0 (diagnostic) → route by action.
func (r *Runner) handleExhausted(ctx context.Context, taskText string, taskEsc *TaskEscalation, prevSnapshot []string) (escalationAction, error) {
    verifyOut, _ := RunVerifyCommand(ctx, r.Cfg)
    fileTree := getFileTree(ctx, r.Cfg.ProjectRoot)
    learnings := getLearningsContent(r.Cfg.ProjectRoot)
    result, diagErr := RunDiagnostic(ctx, r.Cfg, taskText, verifyOut, learnings, fileTree)
    if diagErr != nil {
        log.Warn("diagnostic failed, escalating to rewrite", "error", diagErr.Error())
        return r.handleRewrite(ctx, taskText, taskEsc)
    }
    taskEsc.DiagnosticDone = true

    switch result.Action {
    case "continue":
        // M-1: reset attempts, allow 1 extra review cycle
        if taskEsc.DiagnosticContinueCount < 1 {
            taskEsc.DiagnosticContinueCount++
            return escalationRetry, nil
        }
        // Max continues reached → rewrite
        return r.handleRewrite(ctx, taskText, taskEsc)
    case "rewrite":
        return r.handleRewrite(ctx, taskText, taskEsc)
    case "prerequisite":
        return r.handleEpicRegen(ctx, taskText, taskEsc)
    default:
        return r.handleRewrite(ctx, taskText, taskEsc) // conservative default
    }
}

// handleSpinning processes SPINNING trigger: Step 2 or Step 3.
func (r *Runner) handleSpinning(ctx context.Context, taskText string, taskEsc *TaskEscalation, prevSnapshot []string) (escalationAction, error) {
    if !taskEsc.WasRewritten {
        return r.handleRewrite(ctx, taskText, taskEsc)
    }
    // Уже был rewrite → Step 3 (epic regen)
    return r.handleEpicRegen(ctx, taskText, taskEsc)
}

// handleRewrite executes Step 2: Haiku task rewrite.
func (r *Runner) handleRewrite(ctx context.Context, taskText string, taskEsc *TaskEscalation) (escalationAction, error) {
    verifyOut, _ := RunVerifyCommand(ctx, r.Cfg)
    fileTree := getFileTree(ctx, r.Cfg.ProjectRoot)
    learnings := getLearningsContent(r.Cfg.ProjectRoot)
    newTaskText, rwErr := RewriteTask(ctx, r.Cfg, taskText, verifyOut, learnings, fileTree)
    if rwErr != nil {
        log.Warn("rewrite failed, escalating to epic regen", "error", rwErr.Error())
        return r.handleEpicRegen(ctx, taskText, taskEsc)
    }
    if replErr := ReplaceTask(r.TasksFile, taskText, newTaskText); replErr != nil {
        log.Warn("task replacement failed", "error", replErr.Error())
        return r.handleEpicRegen(ctx, taskText, taskEsc)
    }
    taskEsc.WasRewritten = true
    // Reset counters for fresh attempt with rewritten task
    // (caller sets consecutiveNoCommit=0, executeAttempts=0, reviewCycles=0)
    return escalationRewrite, nil
}

// handleEpicRegen executes Step 3: epic regen.
// epicRegenCount tracked per-epic via closure or map in caller.
func (r *Runner) handleEpicRegen(ctx context.Context, taskText string, taskEsc *TaskEscalation) (escalationAction, error) {
    // Caller checks epicRegenCount and routes to Step 4/5 if exceeded.
    // Implementation: call RegenEpic, overwrite sprint-tasks.md, reset counters.
    return escalationEpicRegen, nil
}
```

**С-2: Skip resume при stuck (строка ~1424):**

```go
// Перед строкой 1424:
if consecutiveNoCommit >= r.Cfg.StuckThreshold {
    log.Info("skipping resume: task stuck, no progress")
} else {
    if reErr := r.ResumeExtractFn(ctx, rc, sessionID); reErr != nil {
        return fmt.Errorf("runner: retry: resume extract: %w", reErr)
    }
}
```

**С-4: Crash detection (после session.Execute, строка ~1170):**

```go
// После session.Execute:
if r.Cfg.MinProgressTurns > 0 && sr != nil && sr.Metrics != nil {
    if sr.Metrics.TurnsUsed < r.Cfg.MinProgressTurns {
        log.Info("low-effort session, not counting as attempt",
            "turns", fmt.Sprintf("%d", sr.Metrics.TurnsUsed),
            "min", fmt.Sprintf("%d", r.Cfg.MinProgressTurns),
        )
        continue // don't increment executeAttempts
    }
}
```

**BLOCKER detection (M-3, после session.Execute):**

```go
// После parse result (строка ~1207):
if blockerReason := ParseBlocker(raw.Stdout); blockerReason != "" {
    log.Warn("BLOCKER detected", "reason", blockerReason, "task", taskText)
    taskEsc.BlockerReason = blockerReason
    // M-3: fast path → Step 3 (via handleEpicRegen)
    action, escErr := r.handleEpicRegen(ctx, taskText, &taskEsc)
    if escErr != nil {
        return escErr
    }
    // ... handle action
}
```

**verify_command ПОСЛЕ commit detected (MISS-1, строки 1297-1350):**

```go
// После commit detected (headAfter != cycleStartSHA), рядом со строкой 1298:
consecutiveNoCommit = 0
// ... existing commit logging ...

// Run verify_command after commit (F-2, AC-VERIFY)
if r.Cfg.VerifyCommand != "" {
    verifyOut, verifyErr := RunVerifyCommand(ctx, r.Cfg)
    if verifyErr != nil {
        log.Warn("verify_command failed", "error", verifyErr.Error())
    } else if verifyOut != "" {
        log.Info("verify_command output available", "len", fmt.Sprintf("%d", len(verifyOut)))
        // Store for use in Step 1 error injection
        r.lastVerifyOutput = verifyOut
    }
}
```

**Est. LOC delta:** +120 (net, с удалением текущего behaviour)

#### 4. `runner/prompts/execute.md`

Добавить BLOCKER Protocol (F-4) после раздела "## Commit Rules":

```markdown
## Blocker Protocol

Если ты обнаружишь, что задачу НЕВОЗМОЖНО выполнить из-за:
- Отсутствующей зависимости (модуль, пакет, файл)
- Несовместимого API (функция не существует или изменилась)
- Принципиального противоречия в AC

Тогда напиши в output:
[BLOCKER: краткое описание причины]

Это сигнал оркестратору для перегенерации плана.
НЕ используй BLOCKER для обычных трудностей — только для реально невозможных задач.
```

**Est. LOC delta:** +15

#### 5. `cmd/ralph/plan.go`

**Критическая архитектурная заметка — RunnerFn per-wave:**

`RunnerFn` в `runInterleaved` вызывается **per-wave** (строка 708-711), НЕ per-epic:
```go
// plan.go:708-711
if opts.RunnerFn != nil {
    merged := mergeWaveContent(results)
    if runErr := opts.RunnerFn(ctx, cfg, merged); runErr != nil {
```

`merged` содержит задачи ВСЕХ эпиков волны. `runner.Run` обрабатывает все задачи последовательно, не зная границ эпиков.

**Последствия для Step 3 (epic regen):** Epic regen (Step 3) работает ВНУТРИ `runner.Run`, который обрабатывает все задачи текущей волны. Для regen одного эпика runner.Run должен:
1. Определить к какому эпику относится текущая stuck задача (по маркеру в sprint-tasks.md или по epicID header)
2. Вызвать RegenEpic с описанием этого эпика
3. Перезаписать секцию sprint-tasks.md, относящуюся к этому эпику

Альтернатива: при epic regen, вернуть специальную ошибку из runner.Run → RunnerFn → wave loop обрабатывает regen на уровне волны. Рекомендуемый подход для Phase 1: epic headers в sprint-tasks.md (`## Epic: <epicID>`) позволяют runner определить границы эпика.

**RunTailReplan — в cmd/ralph/plan.go:**

```go
// RunTailReplan выполняет Step 4: перегенерация всех оставшихся волн.
// Размещается в cmd/ralph/plan.go (wave loop level), НЕ в runner/,
// т.к. зависит от plan/ (dependency direction: cmd/ralph → plan).
func runTailReplan(ctx context.Context, cfg *config.Config, epicPlanData []byte, completedEpics map[string]string, failedEpics map[string]string, failureReasons map[string]string) ([]byte, error) {
    learnings := getLearningsContentForPlan(cfg.ProjectRoot)
    codeState := getCodeStateForPlan(ctx, cfg)
    // ... call session.Execute с cfg.RegenModel и replan.md prompt ...
    // ... return new epic-plan bytes ...
}
```

**Wave loop restructure для Step 4 (M-5, tail replan):**

Обернуть текущий wave loop (строки 612-785) в outer loop:

```go
// Вместо текущего:
// for waveIdx, waveEpics := range waves {
//     ...
// }

// Новый код:
tailReplanDone := false
tailAttempt := 0
for tailAttempt < cfg.TailReplanMax + 1 {
    needsTailReplan := false

    for waveIdx, waveEpics := range waves {
        // ... существующий код волны (строки 612-785) ...

        // В waveEnd: проверить cascade-skipped эпики
        hasCascadeSkip := false
        for _, epicID := range waveEpics {
            if waveResults[epicID] == "skipped" || waveResults[epicID] == "skipped-cascade" {
                hasCascadeSkip = true
                break
            }
        }
        if hasCascadeSkip && !tailReplanDone && tailAttempt < cfg.TailReplanMax {
            needsTailReplan = true
            break // выход из inner loop для tail replan
        }
    }

    if !needsTailReplan {
        break // всё завершено, выход из outer loop
    }

    // Step 4: Tail replan
    tailReplanDone = true
    tailAttempt++
    newEpicPlanData, replanErr := runTailReplan(ctx, cfg, epicPlanData, completedEpics, failedEpicsMap, failureReasonsMap)
    if replanErr != nil {
        fmt.Fprintf(pw, "[tail-replan] failed: %v\n", replanErr)
        break
    }

    // Rebuild waves from new epic-plan
    epicPlanData = newEpicPlanData
    epicPlan, dag, err = plan.ParseEpicPlan(epicPlanData)
    if err != nil { break }
    waves, err = plan.TopoSort(dag)
    if err != nil { break }

    // M-5: rebuild epicNumber
    epicNumber = make(map[string]int, len(epicPlan.Epics))
    num := 1
    for _, wave := range waves {
        for _, epicID := range wave {
            epicNumber[epicID] = num
            num++
        }
    }

    // Clear cached files for regenerated epics
    for _, wave := range waves {
        for _, epicID := range wave {
            if _, done := completedEpics[epicID]; !done {
                n := epicNumber[epicID]
                staleFile := filepath.Join(cfg.ProjectRoot, opts.OutputDir,
                    fmt.Sprintf("epic-%d-%s.md", n, epicID))
                os.Remove(staleFile)
            }
        }
    }
}
```

**F-1: Cascade skip BFS:**

Добавить функцию `CascadeSkip` в `plan/cascade.go` (новый файл):

```go
// CascadeSkip выполняет BFS по DAG и возвращает все транзитивно
// зависимые от failedEpicID эпики, которые тоже должны быть пропущены.
// dag.DependsOn содержит epicID → []prerequisite IDs (прямые зависимости).
// CascadeSkip строит reverse DAG (child → dependents) и обходит BFS.
func CascadeSkip(dag DAG, failedEpicID string) []string {
    // Build reverse DAG: prerequisite → []dependents
    reverse := make(map[string][]string)
    for epicID, deps := range dag.DependsOn {
        for _, dep := range deps {
            reverse[dep] = append(reverse[dep], epicID)
        }
    }
    // BFS from failedEpicID through reverse edges
    visited := map[string]bool{failedEpicID: true}
    queue := []string{failedEpicID}
    var cascade []string
    for len(queue) > 0 {
        curr := queue[0]
        queue = queue[1:]
        for _, child := range reverse[curr] {
            if !visited[child] {
                visited[child] = true
                cascade = append(cascade, child)
                queue = append(queue, child)
            }
        }
    }
    return cascade
}
```

В wave loop (waveEnd block, после auto-skip):
```go
// При skip эпика — cascade skip зависимых
for _, epicID := range waveEpics {
    if waveResults[epicID] == "skipped" {
        cascaded := plan.CascadeSkip(dag, epicID)
        for _, cID := range cascaded {
            waveResults[cID] = "skipped-cascade"
            fmt.Fprintf(pw, "[cascade] skip %s because %s skipped\n", cID, epicID)
        }
    }
}
```

**F-3: GenWave retry + backoff:**

В runInterleaved, обернуть genWave вызов (строка 673):
```go
var results map[string]string
var genErr error
maxGenRetries := opts.MaxRetries
if maxGenRetries <= 0 { maxGenRetries = 1 }
for genAttempt := 0; genAttempt < maxGenRetries; genAttempt++ {
    if genAttempt > 0 {
        backoff := time.Duration(1<<uint(genAttempt-1)) * time.Second
        fmt.Fprintf(pw, "[wave-%d] GenWave retry %d/%d, backoff %v\n", waveNum, genAttempt+1, maxGenRetries, backoff)
        time.Sleep(backoff)
    }
    results, _, genErr = genWave(ctx, cfg, plan.WaveOpts{...})
    if genErr == nil { break }
    fmt.Fprintf(pw, "[wave-%d] GenWave failed (attempt %d): %v\n", waveNum, genAttempt+1, genErr)
}
if genErr != nil {
    return fmt.Errorf("ralph: interleaved: wave %d: %w", waveNum, genErr)
}
```

**Примечание:** `MaxRetries` переиспользуется для GenWave retry (то же поле, что и для plan/review retries). Если потребуется раздельное управление — ввести `PlanGenRetries` в Phase 2.

**Est. LOC delta:** +120

#### 6. `runner/scan.go`

Добавить `ReplaceTask` — замена задачи в sprint-tasks.md файле:

```go
// ReplaceTask заменяет текст open задачи в файле.
// Ищет `- [ ] <oldText>`, заменяет на `- [ ] [REWRITTEN] <newText>`.
func ReplaceTask(tasksFile string, oldText string, newText string) error {
    content, err := os.ReadFile(tasksFile)
    if err != nil {
        return fmt.Errorf("runner: replace task: read: %w", err)
    }
    oldLine := "- [ ] " + oldText
    newLine := "- [ ] [REWRITTEN] " + newText
    updated := strings.Replace(string(content), oldLine, newLine, 1)
    if updated == string(content) {
        return fmt.Errorf("runner: replace task: task not found in file")
    }
    if err := os.WriteFile(tasksFile, []byte(updated), 0644); err != nil {
        return fmt.Errorf("runner: replace task: write: %w", err)
    }
    return nil
}
```

**Est. LOC delta:** +30

### Промпты (полный текст выше в разделе "Новые файлы")

Все 4 промпта: `diagnostic.md`, `rewrite.md`, `regen-epic.md`, `replan.md` — полный текст приведён в разделе "Новые файлы".

---

## Задачи (ordered, каждая = 1-2 сессии)

### Phase 1: Foundation + Steps 1-2

#### Задача 1.1: Config fields + defaults + validation

**Что:** Добавить 7 новых полей в Config struct, exported defaults constants, applyEscalationDefaults(), validation rules.

**Файлы:** `config/config.go`, `config/defaults.yaml`, `config/config_test.go`

**AC:**
- Все 7 полей в struct Config с правильными YAML тегами
- 7 exported defaults constants
- `applyEscalationDefaults()` вызывается в Load() в 3 местах: строки 198, 216, 228 (рядом с `applyPlanDefaults`)
- Validate: MinProgressTurns >= 0, TailReplanMax >= 1, EscalationBudgetUSD >= 0
- MinProgressTurns=0 в YAML → перезаписывается на default 3 (документировать)
- Тесты: defaults применяются, validation отвергает невалидные значения, CLI override работает

#### Задача 1.2: progressFiles + filesChanged (F-5, С-1)

**Что:** Unexported функции `progressFiles()` и `filesChanged()` в **runner/runner.go** (НЕ в escalation.go, НЕ exported). `git status --porcelain` включая untracked.

**Файлы:** `runner/runner.go`, `runner/runner_test.go`

**AC:**
- `progressFiles` вызывает `git status --porcelain`, возвращает sorted все dirty + untracked (без `!!` ignored)
- `filesChanged` сравнивает два sorted среза (порядок не важен, содержание — да)
- НЕ метод GitClient interface, НЕ трогаем mock'и, НЕ exported
- Размещение: runner.go (по решению С-1 из interview-tracker.md)
- Тест: real git repo (t.TempDir), create file → appears in progressFiles, modify → filesChanged true

#### Задача 1.3: Stuck detection refactor (С-1)

**Что:** Заменить текущий `consecutiveNoCommit++` (runner.go:1283) на проверку через progressFiles. Если dirty files менялись — НЕ инкрементировать.

**Файлы:** `runner/runner.go` (строки 1276-1296)

**AC:**
- `prevProgressSnapshot` переменная перед execute loop
- При headAfter == cycleStartSHA: вызвать progressFiles, сравнить с предыдущим snapshot
- Если files changed → log "progress detected", consecutiveNoCommit НЕ инкрементируется
- Если files NOT changed → consecutiveNoCommit++
- Существующее поведение InjectFeedback при threshold сохраняется
- Тест: mock progressFiles, проверить что dirty file change предотвращает stuck detection

#### Задача 1.4: Skip resume при stuck (С-2)

**Что:** Пропускать ResumeExtractFn когда задача stuck (consecutiveNoCommit >= threshold).

**Файлы:** `runner/runner.go` (строка ~1424)

**AC:**
- `if consecutiveNoCommit >= r.Cfg.StuckThreshold` → skip resume с log
- Иначе → существующее поведение
- Тест: verify ResumeExtractFn NOT called when stuck, called when normal

#### Задача 1.5: Crash detection (С-4)

**Что:** Если сессия использовала < MinProgressTurns turns, не считать как attempt.

**Файлы:** `runner/runner.go` (после session.Execute, строка ~1170)

**AC:**
- Проверить sr.Metrics.TurnsUsed < cfg.MinProgressTurns
- Если < → log "low-effort session", `continue` (без increment executeAttempts)
- Default: MinProgressTurns=3
- Тест: mock session с 2 turns → executeAttempts NOT incremented

#### Задача 1.6: RunVerifyCommand (F-2)

**Что:** Функция выполнения verify_command с truncation.

**Файлы:** `runner/escalation.go`, `runner/escalation_test.go`

**AC:**
- `RunVerifyCommand(ctx, cfg)` → `exec.CommandContext(ctx, "sh", "-c", cfg.VerifyCommand)`, Dir=cfg.ProjectRoot
- Если VerifyCommand == "" → return "", nil
- stdout + stderr → объединить, truncate до DefaultVerifyOutputMax (2000) символов
- При превышении — добавить `\n[TRUNCATED]`
- Тест: mock command, проверить truncation, проверить empty command

#### Задача 1.6b: verify_command integration ПОСЛЕ commit

**Что:** Запускать verify_command ПОСЛЕ обнаружения commit (headAfter != cycleStartSHA). Сохранять output для доступа из Step 1.

**Файлы:** `runner/runner.go` (строки 1297-1350, block commit detected)

**AC:**
- После commit detected: вызвать RunVerifyCommand, сохранить output в `r.lastVerifyOutput`
- Если VerifyCommand пуст → пропустить
- Output доступен для Step 1 (error injection) в следующей итерации
- Log: "verify_command output available" с длиной
- Тест: mock verify command, verify output сохранён после commit

#### Задача 1.7: ParseBlocker (F-4)

**Что:** Regex парсинг `[BLOCKER: reason]` из session output.

**Файлы:** `runner/escalation.go`, `runner/escalation_test.go`

**AC:**
- Regex: `\[BLOCKER:\s*([^\]]+)\]` (используем `[^\]]+` вместо `.+?` для корректной обработки nested brackets)
- Возвращает reason string или "" если не найден
- Case-insensitive
- Тест: с маркером, без маркера, несколько маркеров (первый), nested brackets

#### Задача 1.8: BLOCKER Protocol в execute.md (F-4)

**Что:** Добавить раздел Blocker Protocol в execute.md.

**Файлы:** `runner/prompts/execute.md`

**AC:**
- Раздел "## Blocker Protocol" после "## Commit Rules"
- Инструкция: когда использовать, формат `[BLOCKER: reason]`, когда НЕ использовать
- Тест prompt: проверить substring "BLOCKER" в assembled prompt

#### Задача 1.9: BLOCKER fast path (M-3)

**Что:** После session.Execute — парсить BLOCKER. Если найден — пропустить Steps 1-2, вызвать handleEpicRegen (Step 3).

**Файлы:** `runner/runner.go` (после строки ~1207)

**AC:**
- Вызвать ParseBlocker(raw.Stdout) после parse result
- Если blockerReason != "" → set taskEsc.BlockerReason, вызвать handleEpicRegen
- Log: "BLOCKER detected"
- Тест: mock session output с BLOCKER → escalation triggered

#### Задача 1.10: Error injection — Step 1

**Что:** При STUCK trigger (consecutiveNoCommit >= threshold) — запустить verify_command, inject output в appendSysPrompt, retry. Max 2 retries. Реализовать через handleStuck().

**Файлы:** `runner/runner.go` (строки 1283-1295, модификация stuck detection block)

**AC:**
- При stuck + errorInjectionRetries < 2: RunVerifyCommand → appendSysPrompt с "[KNOWN ERRORS...]"
- Increment errorInjectionRetries, reset consecutiveNoCommit, continue (retry)
- При stuck + errorInjectionRetries >= 2: escalate to Step 2 (через handleRewrite)
- Если verify_command пуст → Step 1 = no-op retries (без error injection, но с generic feedback), 2 retry. Если verify_command пуст и хочется пропустить пустые retries, сразу перейти на Step 2.
- Тест: mock verify_command, verify appendSysPrompt содержит output, verify retry count

#### Задача 1.11: Haiku rewrite prompt + session (Step 2)

**Что:** Embedded prompt rewrite.md + функция RewriteTask, вызывающая session.Execute с RewriteModel.

**Файлы:** `runner/escalation.go`, `runner/prompts/rewrite.md`, `runner/escalation_test.go`

**AC:**
- Prompt template с placeholders: TaskText, VerifyOutput, FileTree, Learnings
- RewriteTask: собрать prompt, вызвать session.Execute с cfg.RewriteModel
- Парсинг: весь stdout = новый текст задачи (strip leading/trailing whitespace)
- Backup оригинала: `.ralph/task-originals/{sha256[:12]}.md`
- При ошибке session → return error (caller escalates)
- Тест: mock Claude, verify prompt содержит задачу и ошибки, verify backup создан

#### Задача 1.12: ReplaceTask + Step 2 integration

**Что:** Функция замены задачи в sprint-tasks.md + интеграция Step 2 в runner.go через handleRewrite().

**Файлы:** `runner/scan.go` (ReplaceTask), `runner/runner.go` (integration)

**AC:**
- ReplaceTask: ищет `- [ ] <oldText>`, заменяет на `- [ ] [REWRITTEN] <newText>`
- При не найденной задаче → error
- Integration: handleRewrite() вызывает RewriteTask → ReplaceTask
- Reset: consecutiveNoCommit=0, executeAttempts=0, reviewCycles=0
- Set: taskEsc.WasRewritten = true
- `[REWRITTEN]` prefix: ScanTasks обрабатывает как обычную open задачу
- Тест: verify замена в файле, verify counters reset, verify wasRewritten flag

#### Задача 1.13: F-1 Cascade skip (BFS по DAG)

**Что:** Функция CascadeSkip в plan/ — BFS через reverse DAG, помечает транзитивно зависимые.

**Файлы:** `plan/cascade.go` (новый), `plan/cascade_test.go` (новый)

**AC:**
- `CascadeSkip(dag DAG, failedEpicID string)` → []string зависимых epicID
- Принимает `plan.DAG` struct (НЕ `map[string][]string`). DAG.DependsOn содержит epicID → []prerequisite IDs
- Reverse DAG: prerequisite → dependents (кто от него зависит)
- BFS от failedEpicID
- Пустой DAG → пустой результат
- Нет зависимых → пустой результат
- Тест: diamond DAG (A→B, A→C, B→D, C→D), skip A → cascade B, C, D

#### Задача 1.14: Cascade skip integration в wave loop

**Что:** Вызвать CascadeSkip в runInterleaved при skip эпика. Пометить cascaded в waveResults.

**Файлы:** `cmd/ralph/plan.go` (waveEnd block, строка ~754)

**AC:**
- После skip эпика → CascadeSkip(dag, epicID)
- Для каждого cascaded: waveResults[cID] = "skipped-cascade"
- Log: "cascade skip" с epicID и cause
- Cascaded эпики пропускаются в последующих волнах (check waveResults перед execution)
- Тест: mock RunnerFn fails epic → dependent epics auto-skipped

#### Задача 1.15: GenWave retry + backoff (F-3)

**Что:** Обернуть genWave вызов в retry loop с exponential backoff.

**Файлы:** `cmd/ralph/plan.go` (строка ~673)

**AC:**
- Max retries = opts.MaxRetries (default 1 = без retry)
- Exponential backoff: 1s, 2s, 4s...
- Log: retry attempt number + error
- При финальном fail → return error (как раньше)
- Тест: mock genWave fails 1x then succeeds → retry works

### Phase 2: Steps 0, 3-5

#### Задача 2.1: Haiku diagnostic prompt + session (Step 0)

**Что:** Embedded prompt diagnostic.md + функция RunDiagnostic. Также добавить helper-функции getFileTree() и getLearningsContent() в runner.go.

**Файлы:** `runner/escalation.go`, `runner/runner.go` (helpers), `runner/prompts/diagnostic.md`, `runner/escalation_test.go`

**AC:**
- Prompt template с placeholders
- RunDiagnostic: session.Execute с cfg.DiagnosticModel
- Парсинг: regex `(?i)ACTION:\s*(continue|rewrite|prerequisite)` + `REASON:\s*(.+)`
- Default при непарсируемом ответе: "rewrite" (conservative)
- При ошибке API → return error (caller escalates to Step 2)
- `getFileTree(ctx, projectRoot)` — unexported, вызывает `git ls-files`, returns string
- `getLearningsContent(projectRoot)` — unexported, reads LEARNINGS.md, returns string
- Graceful degradation при ошибках (возвращают "")
- Тест: mock Claude с каждым из 3 actions, unparseable output → "rewrite", helpers тестируются

#### Задача 2.2: Step 0 integration (EXHAUSTED trigger)

**Что:** Интегрировать RunDiagnostic в execute attempts exhausted block через handleExhausted().

**Файлы:** `runner/runner.go` (строки 1354-1407)

**AC:**
- EXHAUSTED: executeAttempts >= MaxIterations + dirty files changed
- Вызвать handleExhausted() → RunDiagnostic
- "continue" → M-1: reset attempts, diagnosticContinueCount++, max 1
- "rewrite" → escalate to Step 2 (handleRewrite)
- "prerequisite" → escalate to Step 3 (handleEpicRegen)
- EXHAUSTED без verify_command: diagnostic получает пустой VerifyOutput. Prompt template содержит fallback text "(verify_command не настроен или вернул пустой output)". Haiku анализирует по remaining контексту (task, files, learnings). Качество снижается, но лестница работает.
- Тест: each diagnostic outcome triggers correct path

#### Задача 2.2b: SPINNING trigger integration (Point C)

**Что:** Интегрировать SPINNING trigger в review cycles exhausted block через handleSpinning().

**Файлы:** `runner/runner.go` (строки 1716-1776)

**AC:**
- При reviewCycles >= MaxReviewIterations → вызвать handleSpinning()
- SPINNING → Step 2 (если !wasRewritten) → Step 3 (если wasRewritten)
- Emergency gate как fallback ПОСЛЕ escalation ladder (если GatesEnabled)
- Тест: mock spinning → handleSpinning called → correct escalation path

#### Задача 2.3: Epic regen prompt + session (Step 3)

**Что:** Embedded prompt regen-epic.md + функция RegenEpic.

**Файлы:** `runner/escalation.go`, `runner/prompts/regen-epic.md`, `runner/escalation_test.go`

**AC:**
- Prompt template со всеми полями (completed, failed, errors, learnings, code state)
- RegenEpic: session.Execute с cfg.RegenModel
- Output: полный markdown с `- [ ]` tasks
- При ошибке → return error
- Тест: mock Claude, verify prompt содержит completed tasks и failure reason

#### Задача 2.4: Step 3 integration (epic regen)

**Что:** Интегрировать RegenEpic в runner.go — при wasRewritten + повторный stuck/spinning, через handleEpicRegen().

**Файлы:** `runner/runner.go`

**AC:**
- Trigger: wasRewritten=true + stuck/spinning → handleEpicRegen() → Step 3
- BLOCKER → handleEpicRegen() (M-3 fast path)
- epicRegenCount map (per epic, in-memory). **Примечание:** epicRegenCount передаётся через Runner struct или closure, т.к. RunnerFn per-wave создаёт новый scope runner.Run при каждом вызове.
- Max 1 regen per epic
- После regen: перезаписать sprint-tasks.md (секцию эпика), reset counters
- runner.Run перечитывает файл каждую итерацию (строка 973) → новые задачи подхватываются
- Тест: trigger Step 3, verify sprint-tasks.md overwritten, verify counter

#### Задача 2.5: Tail replan prompt + session (Step 4)

**Что:** Embedded prompt replan.md + функция runTailReplan.

**Файлы:** `cmd/ralph/plan.go` (placement: wave loop level, dependency direction cmd/ralph → plan), `runner/prompts/replan.md`

**AC:**
- Prompt template
- runTailReplan: session.Execute с cfg.RegenModel (unexported, в cmd/ralph/plan.go)
- Output: новый epic-plan markdown
- Тест: mock Claude, verify output parseable by ParseEpicPlan

#### Задача 2.6: Step 4 integration — wave loop restructure (M-5)

**Что:** Outer retry loop в runInterleaved для tail replan.

**Файлы:** `cmd/ralph/plan.go` (строки 612-785)

**AC:**
- Outer loop: `for tailAttempt := 0; tailAttempt < cfg.TailReplanMax+1; tailAttempt++`
- При cascade-skipped эпике + !tailReplanDone → trigger runTailReplan
- Rebuild: waves, epicNumber, clear cached files (M-5)
- tailReplanDone = true
- Тест: mock wave failure → trigger tail replan → rebuild waves

#### Задача 2.7: Step 5 — cascade skip finalization

**Что:** При исчерпании лестницы — cascade skip + diagnostic log.

**Файлы:** `runner/runner.go`, `cmd/ralph/plan.go`

**AC:**
- После Step 3 failed + Step 4 done (или epicRegenCount >= 1 + tailReplanDone) → Step 5
- SkipTask + cascade BFS
- Log: полный diagnostic bundle (task, verify output, LEARNINGS excerpt, escalation history)
- Cascade-skipped = temporary (R-2): waveResults = "skipped-cascade"
- Тест: verify cascade skip triggered, verify log output

#### Задача 2.8: Model fallback на API errors

**Что:** При недоступности модели — skip step, escalate дальше.

**Файлы:** `runner/escalation.go`

**AC:**
- session.Execute error → retry 1x с 5s backoff
- На второй fail → log warning, skip step, escalate
- Step 0 unavailable → Step 2
- Step 2 unavailable → Step 3
- Тест: mock session.Execute fails → step skipped

#### Задача 2.9: TaskEscalation persistence (improvement)

**Что:** Персистировать TaskEscalation state для восстановления после crash.

**Файлы:** `runner/runner.go` или `plan/state.go`

**AC:**
- При crash во время Step 1-2: restart не потеряет escalation progress
- Варианты: добавить EscalationStep поле в EpicState, или отдельный `.ralph/escalation-state.json`
- Минимум: сохранять WasRewritten и ErrorInjectionRetries — предотвращает двойной Step 1 после crash
- Тест: simulate crash → restart → escalation state recovered

### Phase 3 (опционально, deferred)

- Задача 3.1: Tiered review (С-5) — light review для мелких дифов
- Задача 3.2: Rollback mechanism — verify_command delta comparison
- Задача 3.3: Escalation metrics в RunMetrics
- Задача 3.4: Reference patching (proactive, между волнами)

---

## Acceptance Criteria (основные сценарии)

### AC-STUCK: Задача застряла — файлы не меняются

**Given:** задача в execute loop, dirty files НЕ менялись 3 итерации (consecutiveNoCommit >= 3)
**When:** STUCK trigger fires
**Then:**
1. Step 1: verify_command output injected в prompt, retry (2x) — через handleStuck()
2. Если всё ещё stuck → Step 2: Haiku rewrite задачи, reset counters, retry — через handleRewrite()
3. Если rewrite не помог → Step 3: epic regen — через handleEpicRegen()
4. Если epic regen не помог → Step 5: cascade skip (temporary)

### AC-SPINNING: Задача крутится — review cycles исчерпаны

**Given:** задача прошла 6 review cycles (max_review_iterations), dirty files менялись
**When:** SPINNING trigger fires
**Then:**
1. Step 2: Haiku rewrite (если не было) — через handleSpinning()
2. Step 3: epic regen (если rewrite не помог) — через handleEpicRegen()
3. Step 5: cascade skip

### AC-EXHAUSTED: Execute attempts исчерпаны, но прогресс был

**Given:** 3 execute attempts (max_iterations) в одном review cycle, dirty files менялись, нет commit
**When:** EXHAUSTED trigger fires
**Then:**
1. Step 0: Haiku diagnostic → "continue"/"rewrite"/"prerequisite" — через handleExhausted()
2. "continue" → reset attempts, +1 review cycle (max 1 continue: M-1)
3. "rewrite" → Step 2
4. "prerequisite" → Step 3

### AC-EXHAUSTED-NO-VERIFY: EXHAUSTED без verify_command

**Given:** verify_command не настроен (пуст), execute attempts исчерпаны, dirty files менялись
**When:** EXHAUSTED trigger fires
**Then:**
1. Step 0: Haiku diagnostic получает пустой VerifyOutput. Prompt содержит fallback текст "(verify_command не настроен)".
2. Haiku анализирует по оставшемуся контексту (task text, dirty files, learnings, file tree).
3. Рекомендация менее точная, но лестница продолжает работать.
4. Если diagnostic рекомендует "continue" — корректно (дополнительные попытки). Если "rewrite" — Step 2 без error context.

### AC-BLOCKER: Claude сообщил о блокере

**Given:** session output содержит `[BLOCKER: missing API endpoint]`
**When:** ParseBlocker парсит вывод
**Then:** Пропуск Steps 1-2, прямой вызов handleEpicRegen (Step 3, M-3)

### AC-CASCADE: Пропуск эпика каскадирует

**Given:** эпик A пропущен, эпик B зависит от A (depends_on), эпик C зависит от B
**When:** cascade skip для A
**Then:** B и C помечены "skipped-cascade", не выполняются

### AC-VERIFY: verify_command после commit

**Given:** verify_command = "go test ./..."
**When:** commit detected (headAfter != cycleStartSHA)
**Then:** RunVerifyCommand запускается, output truncated до 2000 chars, сохранён в r.lastVerifyOutput, доступен для Step 1

### AC-PROGRESS: Dirty files = прогресс (R-1)

**Given:** headAfter == cycleStartSHA (нет commit), но dirty files изменились
**When:** проверка progress
**Then:** consecutiveNoCommit НЕ инкрементируется, задача продолжается нормально

### AC-RESUME-SKIP: No resume при stuck (С-2)

**Given:** consecutiveNoCommit >= stuck_threshold
**When:** retry scheduled
**Then:** ResumeExtractFn НЕ вызывается

### AC-CRASH: Low-effort session (С-4)

**Given:** session завершилась за 2 turns (< MinProgressTurns=3)
**When:** evaluating retry
**Then:** executeAttempts НЕ инкрементируется

### AC-GATES-ESCALATION: Escalation + GatesEnabled

**Given:** GatesEnabled=true, задача stuck, лестница исчерпана (Step 5)
**When:** Step 5 cascade skip завершён
**Then:** Emergency gate (R/S/A) показывается ПОСЛЕ исчерпания лестницы, не вместо неё

---

## Дополнительный контекст

### Зависимости между задачами

```
Phase 1 (параллельные группы):
  [1.1] Config fields ─── (standalone, нет зависимостей)
  [1.2] progressFiles ──┬─ (standalone, в runner.go)
  [1.6] RunVerifyCommand │  (standalone)
  [1.7] ParseBlocker     │  (standalone)
  [1.8] BLOCKER execute.md│ (standalone)
  [1.13] CascadeSkip     │  (standalone)
  [1.15] GenWave retry    │  (standalone)
                          │
  [1.3] Stuck refactor ──┤← [1.2]
  [1.4] Skip resume ─────┤← [1.3]
  [1.5] Crash detection ─┤← [1.1]
  [1.6b] verify after commit ← [1.6]
  [1.9] BLOCKER fast path─┤← [1.7]
  [1.10] Error injection ─┤← [1.6], [1.3]
  [1.11] Haiku rewrite ──┤← [1.6], [1.1]
  [1.12] Step 2 integration← [1.10], [1.11]
  [1.14] Cascade integrate← [1.13]

Phase 2 (последовательно):
  [2.1] ← [1.1] (includes getFileTree, getLearningsContent)
  [2.2] ← [2.1], [1.12]
  [2.2b] SPINNING integration ← [2.1], [1.12]
  [2.3] ← [1.1]
  [2.4] ← [2.3], [1.12]
  [2.5] ← [1.1] (in cmd/ralph/plan.go)
  [2.6] ← [2.5], [1.14]
  [2.7] ← [2.4], [2.6]
  [2.8] ← [2.1], [2.3]
  [2.9] ← [2.7] (TaskEscalation persistence)
```

### Стратегия тестирования

**Unit тесты:**
- progressFiles: real git repo в t.TempDir()
- filesChanged: table-driven с разными комбинациями
- RunVerifyCommand: mock command через self-reexec (TestMain). Парсинг: `exec.CommandContext(ctx, "sh", "-c", cmd)`.
- ParseBlocker: table-driven regex tests
- CascadeSkip: table-driven с разными топологиями DAG (принимает `plan.DAG` struct)
- RunDiagnostic/RewriteTask/RegenEpic: mock Claude через config.ClaudeCommand
- ReplaceTask: file operations в t.TempDir()
- getFileTree/getLearningsContent: graceful degradation tests

**Integration тесты:**
- Полный stuck → handleStuck → Step 1 → handleRewrite (Step 2) flow
- EXHAUSTED → handleExhausted → Step 0 → каждый outcome
- SPINNING → handleSpinning → correct escalation path
- BLOCKER → handleEpicRegen (Step 3) fast path
- Cascade skip через 3-level DAG
- verify_command ПОСЛЕ commit → output available для Step 1

**Mock стратегия:**
- Claude sessions: self-reexec pattern (scenario-based JSON), как существующие тесты
- Git operations: existing mock GitClient interface
- progressFiles: inject через function field на Runner (или через interface)

### Edge Cases

**Из верификации (verification-3trigger-design.md):**

1. **STUCK и EXHAUSTED одновременно:** Взаимно исключены. Dirty files либо менялись (EXHAUSTED), либо нет (STUCK). Если dirty files менялись для iterations 1-2, но не для 3 — consecutiveNoCommit = 1 (< threshold 3), поэтому EXHAUSTED fires, не STUCK.

2. **STUCK и SPINNING sequential:** Возможно. STUCK fires в ранних циклах, Step 1-2 escalation не помогает, review cycles продолжают accumulate, SPINNING fires на финальном цикле. Корректное поведение.

3. **Haiku unavailable:** Retry 1x с 5s backoff. При повторном fail — skip step, escalate.

4. **Empty verify_command:** Step 1 = generic feedback (см. задачу 1.10 — при пустом verify_command: сразу перейти на Step 2, или 2 retry с generic feedback). Step 0 diagnostic = анализ без error context (prompt содержит fallback text). Лестница работает, но менее эффективно.

5. **Crash во время rewrite:** Backup в `.ralph/task-originals/`. На restart: ReconcileOnStartup видит uncommitted changes, rewritten task в sprint-tasks.md. PreFlightCheck обнаруживает несоответствие → fresh execution. TaskEscalation в памяти потеряна → см. задачу 2.9 (persistence).

6. **Epic regen генерирует идентичные задачи:** Phase 2 improvement (S-3): hash comparison. В Phase 1: prompt instructs "НЕ генерируй идентичные задачи".

7. **Infinite "continue" loop (Step 0):** M-1: diagnosticContinueCount max 1. После одного "continue" → forced escalation to Step 2.

8. **Cost runaway:** EscalationBudgetUSD (default $2.00) cap per task. + existing BudgetMaxUSD/TaskBudgetMaxUSD.

9. **epicRegenCount между вызовами RunnerFn:** RunnerFn вызывается per-wave. Каждый вызов runner.Run создаёт новый scope. epicRegenCount map передаётся через Runner struct или Config (не через closure в RunnerFn). Альтернатива: персистировать в EpicState.

10. **PlanFailPolicy interaction:** Текущий `DefaultPlanFailPolicy = "continue"` совместим с cascade skip: skip = "continue" для волны. Tail replan не конфликтует с fail policy (replan = новая попытка, не fail).

### Заметки для dev agent (правила владельца R-1..R-6)

1. **R-1 (КРИТИЧНО):** No-commit = НОРМАЛЬНО для 5-6 итераций. Stuck = НУЛЕВОЙ прогресс (dirty files НЕ меняются). НИКОГДА не путать "нет коммита" с "застрял".

2. **R-2 (КРИТИЧНО):** Skip = ВРЕМЕННОЕ состояние. Каждая задача ДОЛЖНА быть выполнена. Лестница гарантирует: stuck → rewrite → regen → replan → cascade skip (temporary). Нет "пропустить навсегда".

3. **R-3:** Полностью автоматический в non-interactive mode. Emergency gates — только в interactive mode, И ТОЛЬКО ПОСЛЕ исчерпания escalation ladder (Steps 0-5).

4. **R-4:** Claude executor следует ЗАДАЧЕ, не LEARNINGS. LEARNINGS = контекст для rewriter (Steps 0, 2) и replanner (Steps 3, 4). Единственный способ исправить stuck = переписать задачу или перегенерировать план.

5. **Architecture:** `config` = leaf package. Escalation functions (RunDiagnostic, RewriteTask, RegenEpic, RunVerifyCommand, ParseBlocker) в `runner/escalation.go` (вызывают session.Execute). progressFiles/filesChanged в `runner/runner.go` (unexported, по С-1). getFileTree/getLearningsContent в `runner/runner.go` (unexported helpers). Tail replan (runTailReplan) в `cmd/ralph/plan.go` (wave loop level, dependency direction). CascadeSkip в `plan/cascade.go` (работает с `plan.DAG` struct).

6. **Testing:** Обязательно table-driven. Каждый exported function — dedicated error test. Golden files для промптов. Mock Claude через self-reexec. `t.TempDir()` для file operations. `errors.Is` для sentinels. Assertions через `strings.Contains`, не bare `err != nil`.

### Оценка объёма

| Компонент | Production LOC | Test LOC |
|-----------|---------------|----------|
| Config fields + validation | 50 | 60 |
| progressFiles + filesChanged (runner.go) | 40 | 80 |
| RunVerifyCommand | 30 | 60 |
| verify_command after commit | 15 | 30 |
| ParseBlocker | 15 | 40 |
| Stuck refactor (runner.go) | 40 | 60 |
| Skip resume + crash detection | 15 | 40 |
| Error injection (Step 1) | 30 | 50 |
| Haiku rewrite (Step 2) | 80 | 100 |
| ReplaceTask + integration | 40 | 60 |
| BLOCKER execute.md | 15 | 20 |
| CascadeSkip + integration | 60 | 80 |
| GenWave retry | 30 | 50 |
| Haiku diagnostic (Step 0) + helpers | 80 | 100 |
| SPINNING integration | 20 | 40 |
| Epic regen (Step 3) | 80 | 100 |
| Tail replan (Step 4, in plan.go) | 100 | 120 |
| Cascade skip final (Step 5) | 30 | 50 |
| Model fallback | 20 | 40 |
| TaskEscalation persistence | 30 | 50 |
| Prompts (4 files) | 180 | — |
| GatesEnabled interaction | 10 | 20 |
| **Итого** | **~1010** | **~1250** |

Общая оценка: ~1010 production LOC + ~1250 test LOC = ~2260 total LOC.
