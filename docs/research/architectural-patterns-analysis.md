# Архитектурные паттерны мультиагентных оркестраторов: анализ применимости для bmad-ralph

_Дата: 2026-03-10. Источник: сравнительный анализ 19 оркестраторов._

---

## Контекст

bmad-ralph — Go CLI утилита, оркестрирующая сессии Claude Code для автономной разработки. Текущая архитектура: последовательный pipeline (`runner` берёт задачи из sprint-tasks.md, выполняет execute -> review -> gate для каждой). Ключевые фичи: human gates (G1-G6), LLM review, knowledge lifecycle (LEARNINGS.md extraction + distillation + injection), stuck detection, budget control, crash recovery, двухфазное планирование (plan/ v2).

Зависимости: `cmd/ralph -> runner -> session, gates, config` + `cmd/ralph -> plan -> session, config`. Три external deps (cobra, yaml.v3, fatih/color). Правило: новые зависимости требуют обоснования.

---

## 1. Git Worktree Isolation для параллельного runner

### Кто реализует лучше всех

**Composio** — 30 агентов / 40 worktrees, автоматическое создание worktree + ветки + PR для каждого агента. Conductor, Code-Conductor и TUICommander используют аналогичный подход, но Composio единственный совмещает worktree isolation с CI failure injection loop, что делает его наиболее production-ready реализацией.

### Архитектурный анализ для bmad-ralph

Текущее состояние: `ralph run` строго последовательный — конфликтов нет by design. Двухфазный планировщик (plan/) уже использует параллельные Claude-сессии через worker pool (`sync.WaitGroup` + channels), но только для *генерации плана*, а не для *выполнения задач*. Архитектурный документ явно помечает параллельное выполнение задач в runner как "Growth feature" (требует git worktree isolation).

Ценность: при 10 задачах в sprint и ~15 мин на задачу, последовательное выполнение = 2.5 часа. Параллельный runner с 4 worktrees = ~40 мин (throughput 3.75x). Это ключевой bottleneck для масштабирования.

Риски: (a) merge conflicts между worktrees — требует merge strategy; (b) LEARNINGS.md shared state — одновременная запись из нескольких сессий; (c) sprint-tasks.md как единый файл состояния — concurrent read/write; (d) human gates усложняются (N параллельных запросов к пользователю).

### Конкретная реализация

```go
// runner/worktree.go — NEW
type WorktreeManager interface {
    Create(ctx context.Context, taskID string) (worktreePath string, err error)
    Remove(ctx context.Context, taskID string) error
    MergeBack(ctx context.Context, taskID string) error
    List(ctx context.Context) ([]WorktreeInfo, error)
}

type ExecWorktreeManager struct {
    Dir        string // основной репозиторий
    BaseBranch string // ветка для ответвления
}

type WorktreeInfo struct {
    TaskID string
    Path   string
    Branch string
}
```

Изменения в config:
```go
// config/config.go — MOD
type Config struct {
    // ...
    RunParallel    bool   `yaml:"run_parallel"`     // default: false
    RunMaxWorkers  int    `yaml:"run_max_workers"`   // default: 4
    RunMergePolicy string `yaml:"run_merge_policy"`  // "sequential" | "auto"
}
```

Файлы:
- `runner/worktree.go` + `runner/worktree_test.go` (NEW)
- `runner/runner.go` (MOD — параллельный execute loop)
- `runner/scan.go` (MOD — file locking для sprint-tasks.md)
- `config/config.go` (MOD — новые поля)

### Трудозатраты и риски

**Размер:** L (Large) — затрагивает ядро runner, меняет фундаментальную модель выполнения.
**Риски:**
- Merge conflicts — O(N^2) worst case при N параллельных задачах, касающихся одних файлов
- Knowledge lifecycle ломается — LEARNINGS.md нужен lock или per-worktree копия с последующим merge
- Human gates UX деградирует — N запросов одновременно
- Тестируемость — flaky тесты при недетерминированном порядке

### ROI оценка

| Impact | Effort | ROI |
|--------|--------|-----|
| Высокий (3.75x throughput) | Очень высокий (переделка runner core) | Средний |

**Вердикт:** Стратегически важно, но не MVP. Требует предварительного решения паттернов 9 (Inter-Agent Communication) и 10 (Merge Conflict Resolution). Правильный порядок: сначала паттерн 10, потом паттерн 1.

---

## 2. CI Failure Injection Loop

### Кто реализует лучше всех

**Composio** — при падении CI ошибка автоматически инжектируется обратно в агент через review comments, агент исправляет и повторяет. Multiclaude использует CI как единственный quality gate ("Brownian ratchet"), но без направленной injection — просто auto-merge при зелёном CI.

### Архитектурный анализ для bmad-ralph

Текущее состояние: bmad-ralph не запускает CI. Review делается отдельной Claude-сессией (review.md prompt), а не CI pipeline. Stuck detection работает через `consecutiveNoCommit` + Jaccard similarity, но это обнаруживает зацикливание, а не CI failures.

Ценность: CI failure injection дополняет существующий review pipeline. Сейчас review ловит архитектурные проблемы (DRY, SRP, naming), но пропускает компиляционные ошибки и failing тесты, которые CI бы поймал. Инжекция CI-ошибок в `--append-system-prompt` — естественное расширение существующего feedback injection.

### Конкретная реализация

```go
// runner/ci.go — NEW
type CIRunner interface {
    Run(ctx context.Context, dir string) (*CIResult, error)
}

type CIResult struct {
    Passed  bool
    Output  string // stderr/stdout для injection
    Elapsed time.Duration
}

type ExecCIRunner struct {
    Command string // e.g., "make test" or "go test ./..."
}
```

Изменения в config:
```go
// config/config.go — MOD
type Config struct {
    // ...
    CICommand    string `yaml:"ci_command"`     // e.g., "make test"; empty = disabled
    CIMaxRetries int    `yaml:"ci_max_retries"` // default: 2
}
```

Интеграция в runner loop (после execute, перед review):
```go
// runner/runner.go — в execute loop
if cfg.CICommand != "" {
    ciResult, err := ci.Run(ctx, cfg.ProjectRoot)
    if err != nil { /* ... */ }
    if !ciResult.Passed {
        // inject CI output как feedback
        feedbackPrompt := fmt.Sprintf("CI failed:\n%s\nFix and retry.", ciResult.Output)
        // retry execute с feedback injection
    }
}
```

Файлы:
- `runner/ci.go` + `runner/ci_test.go` (NEW)
- `runner/runner.go` (MOD — CI step в execute loop)
- `config/config.go` (MOD — CICommand, CIMaxRetries)

### Трудозатраты и риски

**Размер:** S (Small) — изолированный feature, не меняет существующий flow.
**Риски:**
- CI может быть медленным (полный `go test ./...` = 30-60 сек), увеличивает latency per-task
- CI output может быть огромным — нужна трункация для context window
- Infinite loop: CI fail -> fix -> new CI fail -> fix... (митигация: CIMaxRetries)

### ROI оценка

| Impact | Effort | ROI |
|--------|--------|-----|
| Высокий (ловит compile/test errors до review) | Низкий (изолированный модуль) | Очень высокий |

**Вердикт:** Рекомендуется. Низкие затраты, высокая ценность. Естественное дополнение к существующему review pipeline. Механизм feedback injection (`--append-system-prompt`) уже реализован.

---

## 3. Append-Only Shared Log (Town Wall)

### Кто реализует лучше всех

**Goosetown** (Block/Square) — `gtwall` (Town Wall): append-only log для координации между фазами (research -> build -> review). Каждый агент добавляет записи, но не может удалять или модифицировать чужие. Простота и элегантность — основные преимущества.

### Архитектурный анализ для bmad-ralph

Текущее состояние: bmad-ralph использует файловую систему как shared state — sprint-tasks.md (task status), review-findings.md (review output), LEARNINGS.md (knowledge). Каждый файл read-write, не append-only.

Ценность для последовательного runner: минимальная — при одном агенте нет проблемы конкурентного доступа. Ценность для параллельного runner: высокая — append-only log решает проблему concurrent writes без locking.

Аналогия с существующим: LEARNINGS.md уже де-факто append-only (новые lessons добавляются в конец, AutoDistill обрабатывает периодически). Town Wall формализует этот паттерн.

### Конкретная реализация

```go
// runner/wall.go — NEW (только при параллельном runner)
type Wall struct {
    mu   sync.Mutex
    path string
    f    *os.File
}

func (w *Wall) Append(entry WallEntry) error
func (w *Wall) Read() ([]WallEntry, error)

type WallEntry struct {
    Timestamp time.Time
    AgentID   string // worktree/task ID
    Type      string // "progress" | "finding" | "conflict" | "knowledge"
    Content   string
}
```

### Трудозатраты и риски

**Размер:** S (Small) сам по себе, но зависит от паттерна 1 (Worktree Isolation).
**Риски:** Минимальные — append-only по определению безопасен для concurrent access (с mutex).

### ROI оценка

| Impact | Effort | ROI |
|--------|--------|-----|
| Средний (только для параллельного runner) | Низкий (простая структура) | Средний |

**Вердикт:** Отложить до реализации параллельного runner. При последовательном выполнении — не нужен. Полезен как координационный слой при переходе к многоагентному исполнению.

---

## 4. Model Routing (Ecomode)

### Кто реализует лучше всех

**OMC (Oh My Claude Code)** — Ecomode: Haiku для простых задач, Opus для сложных. 30-50% экономия. **Ruflo** — аналогичный подход через AgentDB routing. Оба определяют сложность задачи до запуска сессии и маршрутизируют к подходящей модели.

### Архитектурный анализ для bmad-ralph

Текущее состояние: bmad-ralph уже реализует примитивную версию model routing через `selectReviewModel()` — light model (Sonnet) для маленьких diff, standard model (Opus) для больших diff, GATE задач и hydra escalation. Это работает для review, но не для execute.

Ценность: расширение model routing на execute сессии. Простые задачи (rename, config change, documentation) не требуют Opus. Потенциальная экономия 30-50% — существенно при budget control.

Существующая инфраструктура:
- `config.ModelExecute`, `config.ModelReview`, `config.ModelReviewLight` — 3 модели уже поддерживаются
- `config.ModelPricing` — таблицы цен для cost estimation
- `MetricsCollector` — per-session token tracking
- `BudgetMaxUSD`, `TaskBudgetMaxUSD` — budget control

### Конкретная реализация

```go
// runner/model_select.go — NEW
type TaskComplexity int

const (
    ComplexityLow    TaskComplexity = iota // docs, config, rename
    ComplexityMedium                        // feature implementation
    ComplexityHigh                          // architecture, multi-file refactor
)

// ClassifyTask estimates task complexity from task text and context.
// Uses heuristics: file count mention, keyword analysis, [GATE] tag presence.
func ClassifyTask(taskText string, isGate bool) TaskComplexity

// SelectExecuteModel returns the model for an execute session.
func SelectExecuteModel(cfg *config.Config, complexity TaskComplexity) string
```

Изменения в config:
```go
type Config struct {
    // ...
    ModelExecuteLight string `yaml:"model_execute_light"` // e.g., "sonnet"
    EcomodeEnabled    bool   `yaml:"ecomode_enabled"`     // default: false
}
```

Файлы:
- `runner/model_select.go` + `runner/model_select_test.go` (NEW)
- `runner/runner.go` (MOD — вызов SelectExecuteModel перед execute)
- `config/config.go` (MOD — ModelExecuteLight, EcomodeEnabled)

### Трудозатраты и риски

**Размер:** M (Medium) — heuristic classification + интеграция в runner loop.
**Риски:**
- Misclassification: простая задача на Sonnet может зациклиться (митигация: fallback на Opus после N retries)
- Sonnet может не справиться с code review constraints из execute.md prompt
- UX confusion: пользователь видит разные модели в разных сессиях

### ROI оценка

| Impact | Effort | ROI |
|--------|--------|-----|
| Средний (30-50% cost reduction) | Средний (heuristic + integration) | Средний-высокий |

**Вердикт:** Рекомендуется как Phase 2 feature. Существующая инфраструктура (`selectReviewModel`, pricing tables, MetricsCollector) делает расширение на execute естественным. Начать с opt-in (`ecomode_enabled: false`).

---

## 5. Crash Recovery через Git-Backed State (Beads)

### Кто реализует лучше всех

**Gastown** — Beads: вся координация через git commits. Каждый агент создаёт "bead" — commit с метаданными в structured message. При crash — `git log` восстанавливает полное состояние. **Goosetown** использует Beads тоже, но в упрощённой форме.

### Архитектурный анализ для bmad-ralph

Текущее состояние: bmad-ralph уже имеет развитую crash recovery:
- `RecoverDistillation` — проверяет intent file (phase="backup"|"write"|"commit"), rollback или complete pending renames
- `RecoverDirtyState` — `git restore` через `GitClient.RestoreClean()`
- `ResumeExtraction` — `claude --resume` для извлечения знаний из прерванной сессии
- `DistillState` — JSON persistence (`{projectRoot}/.ralph/distill-state.json`)
- `IntentFile` — WAL-подобный механизм для атомарности distillation

Beads-подход (git-backed) vs текущий (filesystem-backed):
- Beads: состояние = git log, восстановление = git traversal. Преимущество: atomic, distributed, versioned. Недостаток: pollutes git history метаданными.
- bmad-ralph: состояние = .ralph/*.json + intent files. Преимущество: чистая git history. Недостаток: custom WAL logic.

Текущий подход bmad-ralph *уже* покрывает основные crash scenarios. Beads не даёт существенного улучшения.

### Конкретная реализация

Миграция на Beads потребовала бы:
```go
// runner/beads.go — HYPOTHETICAL
type Bead struct {
    Type      string // "task-start" | "task-complete" | "distill-start" | "distill-complete"
    TaskID    string
    Metadata  map[string]string
}

func WriteBead(ctx context.Context, gc GitClient, b Bead) error {
    // git commit --allow-empty -m "bead: task-start: task-3 ..."
}

func ReadBeads(ctx context.Context, gc GitClient) ([]Bead, error) {
    // git log --grep="^bead:" --format="%s"
}
```

### Трудозатраты и риски

**Размер:** M (Medium) — переписать `DistillState`, `IntentFile`, recovery logic.
**Риски:**
- Git history pollution — каждый state change = empty commit
- Parsing git log messages — хрупко
- Breaks existing recovery logic, которая уже работает

### ROI оценка

| Impact | Effort | ROI |
|--------|--------|-----|
| Низкий (текущий recovery уже хорош) | Средний (переписка working code) | Низкий |

**Вердикт:** Не рекомендуется. Текущий crash recovery (IntentFile + DistillState + RecoverDistillation/DirtyState) покрывает все сценарии. Beads — элегантный паттерн, но переписывать работающий код ради эстетики — антипаттерн.

---

## 6. Tiered Watchdog / Health Monitoring

### Кто реализует лучше всех

**Overstory** — 3-tier watchdog: Tier 0 (daemon — heartbeat), Tier 1 (AI triage — анализ проблемы), Tier 2 (monitor agent — глубокая диагностика), Tier 3 (human escalation). Каждый tier имеет timeout и escalation policy.

### Архитектурный анализ для bmad-ralph

Текущее состояние: bmad-ralph имеет аналоги для Tier 0 и Tier 3:
- **Tier 0 analog:** `consecutiveNoCommit` — счётчик неуспешных итераций (heartbeat)
- **Tier 0 analog:** Jaccard similarity — обнаружение зацикливания
- **Tier 3 analog:** Human gates (G1-G6) — escalation к человеку
- **Budget circuit breaker:** 80% warn (Tier 1-like), 100% emergency (Tier 3-like)

Отсутствует: Tier 1 (AI triage) и Tier 2 (monitor agent). При параллельном runner — Tier 0 daemon становится критическим (heartbeat для каждого worktree).

### Конкретная реализация

```go
// runner/watchdog.go — NEW
type WatchdogConfig struct {
    HeartbeatInterval time.Duration // Tier 0: check every N seconds
    StuckThreshold    time.Duration // Tier 0 -> Tier 1 escalation
    TriageModel       string        // Tier 1: light model for triage
    MaxTriageAttempts int           // Tier 1 -> Tier 2 escalation
}

type Watchdog struct {
    cfg     WatchdogConfig
    tasks   map[string]*TaskHealth // task ID -> health
    mu      sync.Mutex
}

type TaskHealth struct {
    LastHeartbeat time.Time
    LastCommit    time.Time
    Status        string // "running" | "stuck" | "escalated"
}

func (w *Watchdog) Monitor(ctx context.Context)
func (w *Watchdog) Report(taskID string, event HealthEvent)
func (w *Watchdog) Tier() int // текущий tier escalation
```

### Трудозатраты и риски

**Размер:** L (Large) — новая подсистема, интеграция с runner loop + gates.
**Риски:**
- Overstory-стиль watchdog требует tmux/daemon — не переносимо на Windows
- При последовательном runner: stuck detection УЖЕ работает (consecutiveNoCommit + Jaccard)
- Tier 1 AI triage тратит дополнительные токены

### ROI оценка

| Impact | Effort | ROI |
|--------|--------|-----|
| Средний (улучшение диагностики) | Высокий (новая подсистема) | Низкий |

**Вердикт:** Не рекомендуется для текущей архитектуры. Существующие stuck detection + budget circuit breaker покрывают основные сценарии. Tier 1 AI triage — дополнительный cost без чёткого ROI. Пересмотреть при переходе к параллельному runner.

---

## 7. Runtime Abstraction (AgentRuntime Interface)

### Кто реализует лучше всех

**Overstory** — `AgentRuntime` interface с адаптерами для 7+ runtime (Claude Code, Pi, OpenCode, Codex, Gemini CLI, Sapling, Copilot). Единственный оркестратор, абстрагирующий runtime полностью. **Ralph TUI** — аналогичный подход, но менее зрелый.

### Архитектурный анализ для bmad-ralph

Текущее состояние: bmad-ralph жёстко привязан к Claude Code через `session.Execute()`. Session package не импортирует config, получает всё через `Options` struct — это уже частичная абстракция. Но `Options` содержит Claude-специфичные поля (`--dangerously-skip-permissions`, `--resume`, `--append-system-prompt`).

Текущая архитектура делает замену runtime *возможной* без полной переделки:
```
cmd/ralph -> runner -> session.Execute(ctx, opts) -> exec.Command("claude", ...)
```

Для runtime abstraction нужен interface вместо прямого вызова:
```go
type AgentRuntime interface {
    Execute(ctx context.Context, opts RuntimeOpts) (*RuntimeResult, error)
}
```

Ценность: доступ к Codex (bulk work), Gemini (дешёвый), OpenCode (open-source). Но: все промпты bmad-ralph написаны для Claude (русские поля, специфичные instructions), knowledge lifecycle привязан к Claude capabilities (Write tool, Read tool).

### Конкретная реализация

```go
// session/runtime.go — NEW
type AgentRuntime interface {
    Execute(ctx context.Context, opts RuntimeOpts) (*RuntimeResult, error)
    Resume(ctx context.Context, sessionID string, prompt string) (*RuntimeResult, error)
    Capabilities() RuntimeCaps
}

type RuntimeCaps struct {
    SupportsResume  bool
    SupportsTools   bool
    MaxContextTokens int
    SupportsFeedback bool // --append-system-prompt equivalent
}

type RuntimeOpts struct {
    Prompt      string
    Dir         string
    MaxTurns    int
    Model       string
    OutputJSON  bool
    Feedback    string
    Env         map[string]string
}

// session/claude.go — рефакторинг текущего session.go
type ClaudeRuntime struct {
    Command string
}

func (c *ClaudeRuntime) Execute(ctx context.Context, opts RuntimeOpts) (*RuntimeResult, error)
```

### Трудозатраты и риски

**Размер:** L (Large) — рефакторинг session/, переписка промптов, адаптеры.
**Риски:**
- Промпты специфичны для Claude (Write tool, русские поля) — портирование на Codex/Gemini нетривиально
- Resume (`claude --resume`) — уникальная Claude feature, нет эквивалента в других runtime
- Knowledge lifecycle (LEARNINGS.md injection через `--append-system-prompt`) — Claude-specific
- LSP violation: абстрагировать то, что используется только одним способом, = over-engineering

### ROI оценка

| Impact | Effort | ROI |
|--------|--------|-----|
| Низкий (только Claude используется реально) | Очень высокий (рефакторинг + адаптеры) | Очень низкий |

**Вердикт:** Не рекомендуется. YAGNI — bmad-ralph глубоко интегрирован с Claude Code (resume, feedback injection, prompt format). Абстрагировать runtime ради теоретической гибкости — investment с отрицательным ROI. Пересмотреть если/когда появится реальный use case для второго runtime.

---

## 8. Task State Management (SQLite vs Filesystem)

### Кто реализует лучше всех

**Ruflo** — SQLite (12 таблиц) для всего state: агенты, задачи, consensus, memory. **Overstory** — SQLite WAL-mode для inter-agent mail (1-5ms latency). **AMUX** — SQLite kanban с UUID-based сессиями.

### Архитектурный анализ для bmad-ralph

Текущее состояние: bmad-ralph использует файловую систему полностью:
- `sprint-tasks.md` — task status (Markdown checkboxes)
- `review-findings.md` — review output (Markdown)
- `LEARNINGS.md` — knowledge base (Markdown)
- `.ralph/distill-state.json` — distillation timing (JSON)
- `.ralph/intent.json` — WAL для distillation (JSON)
- `.ralph/metrics-*.json` — per-run metrics (JSON)

Преимущества текущего подхода:
- Человекочитаемо — sprint-tasks.md можно редактировать в любом редакторе
- Git-trackable — все изменения видны в diff
- Zero dependencies — нет sqlite3

Преимущества SQLite:
- Атомарные транзакции (vs custom IntentFile WAL)
- Concurrent access (WAL mode) — критично для параллельного runner
- Structured queries — "какие задачи в статусе X" без regex parsing

### Конкретная реализация

```go
// runner/store.go — NEW (HYPOTHETICAL)
type TaskStore interface {
    GetTask(id string) (*Task, error)
    UpdateStatus(id string, status TaskStatus) error
    ListByStatus(status TaskStatus) ([]Task, error)
    RecordMetrics(taskID string, m *TaskMetrics) error
}

// Filesystem implementation (current)
type FileTaskStore struct { /* ... */ }

// SQLite implementation (future)
type SQLiteTaskStore struct { /* ... */ }
```

### Трудозатраты и риски

**Размер:** L (Large) — новая зависимость, миграция state, dual-path support.
**Риски:**
- Новая зависимость (mattn/go-sqlite3 + CGO или modernc.org/sqlite без CGO) — нарушает правило 3 deps
- sprint-tasks.md перестаёт быть source of truth — UX change
- CGO_ENABLED=0 несовместим с mattn/go-sqlite3 — нужен pure-Go sqlite (modernc.org/sqlite = 500K+ строк)
- Миграция существующих данных

### ROI оценка

| Impact | Effort | ROI |
|--------|--------|-----|
| Средний (concurrent access, structured queries) | Очень высокий (new dep + migration) | Низкий |

**Вердикт:** Не рекомендуется. Нарушает правило 3 deps. CGO_ENABLED=0 = проблема с sqlite. Текущий filesystem-based подход хорошо работает для последовательного runner. При переходе к параллельному runner — file locking проще SQLite для данного масштаба.

---

## 9. Inter-Agent Communication (Mailbox)

### Кто реализует лучше всех

**Claude Code Agent Teams** — `team_message()` для peer-to-peer обмена. Нативная интеграция, агенты общаются напрямую без координатора. **Overstory** — SQLite WAL-mode mail с typed protocol. **AI Maestro** — AMP protocol для multi-machine mesh.

### Архитектурный анализ для bmad-ralph

Текущее состояние: N/A — один агент, коммуникация не нужна. Файловая система = единственный канал (agent читает sprint-tasks.md, пишет review-findings.md).

Ценность при параллельном runner: агенты работающие в параллельных worktrees должны знать о:
- Какие файлы модифицирует другой агент (conflict prevention)
- Какие findings обнаружены в других задачах (cross-pollination)
- Budget consumption по всем сессиям (shared budget)

При последовательном runner: ценности нет.

### Конкретная реализация

```go
// runner/mailbox.go — NEW (только при параллельном runner)
type Mailbox interface {
    Send(to string, msg Message) error
    Receive(agentID string) ([]Message, error)
    Broadcast(msg Message) error
}

type Message struct {
    From      string
    To        string // "*" = broadcast
    Type      string // "file-lock" | "finding" | "budget-update"
    Payload   string
    Timestamp time.Time
}

// FileMailbox — простейшая реализация через файлы
type FileMailbox struct {
    dir string // .ralph/mail/
    mu  sync.Mutex
}
```

### Трудозатраты и риски

**Размер:** M (Medium) — зависит от модели параллелизма.
**Риски:**
- Over-engineering для текущего sequential runner
- Message ordering гарантии
- Deadlock при circular dependencies

### ROI оценка

| Impact | Effort | ROI |
|--------|--------|-----|
| Низкий (не нужен для sequential) | Средний | Очень низкий |

**Вердикт:** Не рекомендуется. Зависимость от паттерна 1 (Worktree Isolation). Без параллельного runner — чистый over-engineering. При переходе к параллельному runner — рассмотреть Town Wall (паттерн 3) как более простую альтернативу полноценному mailbox.

---

## 10. Merge Conflict Resolution Strategy

### Кто реализует лучше всех

**Overstory** — 4-tier conflict resolution: Tier 1 (auto-resolve trivial via `git merge --strategy-option=ours/theirs`), Tier 2 (AI resolution — Claude анализирует конфликт), Tier 3 (AI с escalation — второе мнение), Tier 4 (human review). FIFO merge queue предотвращает N^2 conflicts.

### Архитектурный анализ для bmad-ralph

Текущее состояние: конфликтов нет by design — последовательный runner. При переходе к параллельному runner — merge conflicts становятся основным risk.

Overstory 4-tier — лучшая reference architecture, но для bmad-ralph достаточно упрощённой версии:
- Tier 1: `git merge --no-edit` (auto-resolve если нет conflicts)
- Tier 2: AI resolution (Claude-сессия с конфликтными diff)
- Tier 3: Human gate (escalation к пользователю)

FIFO merge queue — ключевая оптимизация: задачи мержатся в определённом порядке, a не all-at-once.

### Конкретная реализация

```go
// runner/merge.go — NEW (только при параллельном runner)
type MergeStrategy interface {
    Merge(ctx context.Context, worktreePath, targetBranch string) (*MergeResult, error)
}

type MergeResult struct {
    Success    bool
    Conflicts  []ConflictFile
    Resolution string // "auto" | "ai" | "human"
}

type ConflictFile struct {
    Path     string
    Ours     string
    Theirs   string
    Resolved string // после AI resolution
}

type TieredMerge struct {
    git     GitClient
    runtime AgentRuntime // для AI resolution
    tier    int          // текущий tier
}

func (t *TieredMerge) Merge(ctx context.Context, worktreePath, targetBranch string) (*MergeResult, error) {
    // Tier 1: git merge --no-edit
    // Tier 2: если conflicts -> Claude-сессия с diff
    // Tier 3: если AI не справился -> human gate
}
```

### Трудозатраты и риски

**Размер:** L (Large) — зависит от паттернов 1 и 7.
**Риски:**
- AI resolution может создать subtle bugs (семантические конфликты vs текстовые)
- Merge order matters — FIFO queue = дополнительная complexity
- Тестирование merge scenarios — combinatorial explosion

### ROI оценка

| Impact | Effort | ROI |
|--------|--------|-----|
| Высокий (enabler для параллельного runner) | Высокий (3-tier + FIFO queue) | Средний |

**Вердикт:** Обязательный enabler для паттерна 1. Без merge strategy параллельный runner невозможен. Рекомендуется проектировать вместе с Worktree Isolation как единый feature set.

---

## Сводная матрица рекомендаций

| # | Паттерн | Размер | Impact | ROI | Рекомендация | Приоритет |
|---|---------|--------|--------|-----|--------------|-----------|
| 2 | CI Failure Injection | S | Высокий | Очень высокий | **Реализовать** | 1 (сейчас) |
| 4 | Model Routing (Ecomode) | M | Средний | Средний-высокий | **Реализовать** | 2 (следующий) |
| 10 | Merge Conflict Resolution | L | Высокий | Средний | Проектировать | 3 (pre-req) |
| 1 | Git Worktree Isolation | L | Высокий | Средний | Проектировать | 4 (после 10) |
| 3 | Append-Only Shared Log | S | Средний | Средний | Отложить | 5 (с п.1) |
| 5 | Git-Backed State (Beads) | M | Низкий | Низкий | **Отклонить** | - |
| 6 | Tiered Watchdog | L | Средний | Низкий | **Отклонить** | - |
| 7 | Runtime Abstraction | L | Низкий | Очень низкий | **Отклонить** | - |
| 8 | SQLite Task State | L | Средний | Низкий | **Отклонить** | - |
| 9 | Inter-Agent Mailbox | M | Низкий | Очень низкий | **Отклонить** | - |

---

## Антипаттерны

### 1. Abstraction Astronautics (Runtime Abstraction без use case)

Overstory AgentRuntime с 7+ адаптерами — впечатляет как инженерное решение, но для bmad-ralph это YAGNI. Все промпты, knowledge lifecycle (LEARNINGS.md extraction + distillation + injection), feedback injection, resume mechanism — завязаны на Claude Code. Абстрагировать runtime означает абстрагировать ВСЮ бизнес-логику, что эквивалентно переписыванию.

**Правило:** абстрагируй только то, что реально варьируется.

### 2. Complexity Cargo Cult (SQLite для 5 файлов)

Ruflo с 12 SQLite таблицами для state management — оправдано для 60+ агентов. Для bmad-ralph с 5 JSON/Markdown файлами и одним последовательным агентом SQLite добавляет зависимость (нарушение правила 3 deps), CGO проблемы, migration overhead — и не решает ни одной реальной проблемы.

**Правило:** инструмент должен соответствовать масштабу проблемы.

### 3. Premature Parallelism

Переход к параллельному runner до решения merge strategy, shared state, и human gates UX — гарантированный источник subtle bugs. 7 из 11 оркестраторов используют worktrees, но ни один не имеет human gates уровня bmad-ralph (G1-G6, per-task feedback injection). Параллельные gates — нерешённая UX проблема.

**Правило:** parallel execution требует parallel coordination. Сначала координация, потом параллелизм.

### 4. Rewrite Working Recovery

Текущий crash recovery (IntentFile + DistillState + RecoverDistillation/DirtyState/ResumeExtraction) — проверен в production, покрывает 3 сценария (interrupted distillation, dirty git state, interrupted session). Замена на Beads (git-backed) ради эстетики ломает работающий код без добавления ценности.

**Правило:** не переписывай работающий recovery ради модного паттерна.

### 5. Watchdog без Watchtower

Tiered watchdog (Overstory) предполагает daemon-процесс, мониторящий агентов. При одном последовательном агенте watchdog мониторит... себя. Stuck detection через `consecutiveNoCommit` + Jaccard similarity — проще и эффективнее для данной архитектуры.

**Правило:** мониторинг должен быть пропорционален количеству мониторируемых единиц.

---

## Стратегическая рекомендация

### Фаза 1: Немедленное улучшение (1-2 недели)

**CI Failure Injection Loop** — единственный паттерн с очень высоким ROI и низкими затратами. Реализация: `CIRunner` interface в `runner/ci.go`, интеграция в execute loop после session completion. Использует существующий `--append-system-prompt` для feedback injection. Минимальный scope: `ci_command` в config, 2 retries, трункация output до 4K chars.

### Фаза 2: Оптимизация стоимости (2-4 недели)

**Model Routing (Ecomode)** — расширение существующего `selectReviewModel()` на execute сессии. Heuristic classification по тексту задачи (keywords, file count, [GATE] tag). Opt-in через `ecomode_enabled`. Fallback на стандартную модель после 2 retries на light модели.

### Фаза 3: Проектирование параллелизма (без реализации)

**Architecture Decision Document** для Worktree Isolation + Merge Conflict Resolution как единого feature set. Решить: (a) FIFO merge queue vs per-task branches; (b) LEARNINGS.md locking strategy; (c) parallel human gates UX; (d) sprint-tasks.md concurrent access (file lock vs per-task files). Не реализовывать до полного проектирования.

### Чего НЕ делать

Не добавлять Runtime Abstraction, SQLite, Inter-Agent Mailbox, Tiered Watchdog. Эти паттерны решают проблемы, которых у bmad-ralph нет. Каждый из них добавляет complexity без пропорциональной ценности.

### Архитектурный принцип

bmad-ralph дифференцируется через **глубину quality pipeline** (knowledge lifecycle, human gates, cost observability), а не через **ширину параллелизма** (fleet, swarm, peer-to-peer). Заимствовать стоит паттерны, усиливающие глубину (CI injection, Ecomode), а не паттерны, меняющие фундаментальную модель (runtime abstraction, distributed state).

Параллельный runner — стратегически важен для throughput, но это эволюция, не революция. Последовательный pipeline с CI injection и Ecomode может дать 50-70% ценности параллельного runner при 10% затрат.
