## Часть 3: Что взять, дорожная карта и выводы

> Из 30+ инструментов мы выбрали 8 конкретных фич, которые усилят bmad-ralph без потери его архитектурных преимуществ.

---

В предыдущих частях мы разобрали ландшафт (40+ инструментов), честно оценили
сильные и слабые стороны bmad-ralph, и объяснили, почему 10 популярных паттернов
нам не подходят. Теперь — конструктивная часть: что конкретно заимствовать, в каком
порядке, и как это ложится на текущий код.

Критерий отбора простой: фича попадает в список, если (a) у неё есть доказанный
эффект с конкретными цифрами, (b) она реализуема без новых зависимостей, и
(c) она усиливает существующую архитектуру, а не ломает её.

---

# Раздел 5: Что СТОИТ взять из конкурентов

## 5.1 Git Worktree Isolation

### Что это и кто так делает

Git worktree — механизм, позволяющий иметь несколько рабочих деревьев одного
репозитория одновременно. Каждое дерево — собственная ветка, собственная копия
файлов, но общий `.git/` object store. Это lightweight: создание worktree занимает
секунды, не минуты как полный clone.

По нашему анализу 19 оркестраторов, **7 из 11 fleet-систем** используют worktrees
как стандартный механизм изоляции. Composio управляет 40 worktrees для 30 агентов
(пул больше числа агентов — для hot standby и переиспользования). Claude Code
имеет нативный `--worktree` (`-w`) CLI flag. VS Code добавил worktree support
в июле 2025. Superset IDE запускает 10+ параллельных AI-агентов через worktrees.

Это не экспериментальная техника — это де-факто стандарт 2025-2026 для
параллельных AI-сессий.

### Почему полезно для bmad-ralph

bmad-ralph уже имеет двухфазный планировщик с DAG эпиков и волновой
оркестрацией. Задачи внутри одной волны независимы по определению (Kahn's
algorithm гарантирует). Но runner пока выполняет их последовательно — по одной.

При 50 задачах в 5 волнах, каждая по 10 задач, sequential execution = 50
сессий по 2-3 минуты = 2-3 часа. С worktree isolation и 3-4 параллельными
воркерами на волну — те же 50 задач за 40-60 минут. Это 3-5x ускорение
без архитектурных компромиссов.

Worktree уже в Growth backlog (зафиксировано в CLAUDE.md: "параллельное
выполнение задач в runner требует git worktree isolation"). Данные из
исследования подтверждают: не нужно 40 worktrees как у Composio — 3-5
достаточно для волнового параллелизма.

### Как вписывается в архитектуру

Новый injectable dependency в `Runner` struct — `WorktreeManager` interface.
Паттерн уже установлен: `GitClient`, `KnowledgeWriter`, `CodeIndexerDetector` —
все consumer-side interfaces в runner/. WorktreeManager — ещё один.

```go
// runner/worktree.go

// WorktreeManager manages git worktree lifecycle for parallel task execution.
// Consumer-side interface per naming convention (runner owns the interface).
type WorktreeManager interface {
    // Create allocates a worktree with a unique branch from base.
    Create(ctx context.Context, taskName string) (path string, err error)
    // Remove cleans up worktree directory and prunes git metadata.
    Remove(ctx context.Context, path string) error
    // MergeBack merges worktree branch into the base branch.
    MergeBack(ctx context.Context, worktreePath string) error
}

var ErrMergeConflict = errors.New("runner: merge conflict")
```

`ParallelExecutor` в `runner/parallel.go` использует worker pool (семафор +
WaitGroup) — тот же паттерн, что уже спроектирован в `plan/pool.go` для
параллельных Claude-сессий. Wave barrier: все задачи волны N завершены и
merged до старта волны N+1.

Ключевые архитектурные решения:
- LEARNINGS.md — shared через main worktree (read-only из worker worktrees)
- MetricsCollector — thread-safe через sync.Mutex
- Merge: fast-forward preferred, `--no-ff` как fallback, human gate через
  существующий GatePromptFunc при конфликте

### Оценка сложности и приоритет

**Effort: L (20 дней).** Breakdown: WorktreeManager (3 дня), ParallelExecutor
(5 дней), thread-safe MetricsCollector (3 дня), LEARNINGS.md merge logic (3 дня),
integration tests с real git (4 дня), edge cases (2 дня).

**Priority: HIGH.** Блокирует 3-5x throughput для крупных проектов. Но высокая
сложность означает: реализовывать после стабилизации Phase 1 quick wins.

**Зависимости:** DOING/BLOCKED task markers (фича 5.5) — для отображения
параллельного прогресса в sprint-tasks.md.

---

## 5.2 CI Failure Injection

### Что это и кто так делает

Когда CI падает (тесты, линтер, компиляция), система перехватывает failure log
и инжектирует его обратно в сессию агента. Агент читает лог, диагностирует
проблему, пушит fix. Цикл повторяется до успеха или исчерпания retry count.

**Composio** — главный носитель паттерна. Во время собственной разработки Agent
Orchestrator прошёл через 41 CI failure across 9 branches — все 41 были
self-corrected агентами. Общий CI success rate: **84.6%**. Один dashboard redesign
прошёл через 12 CI failure->fix циклов подряд, пока не позеленел. Агенты
автоматически исправили ~68% code review issues.

**Multiclaude** (Dan Lorenc, Chainguard) реализует смежный паттерн — Brownian
ratchet: CI = односторонний клапан. Если PR проходит CI — мержится. Мы не берём
философию "мусор — это нормально", но CI как детерминированный feedback loop —
берём.

### Почему полезно для bmad-ralph

Сейчас bmad-ralph после execute переходит к LLM review. Review стоит $0.50-2 за
итерацию и тратит время. Но многие проблемы тривиальны: compile error, failed test,
lint warning. Для них LLM review — overkill.

CI feedback — детерминированный (stderr конкретен), стоит $0 (go test бесплатен),
и ловит проблемы до дорогого review. Flow меняется:

```
execute → CI → fail? → inject stderr + retry (до CIMaxRetries)
                                              → всё ещё fail? → LLM review
```

Если CI проходит с первого раза — LLM review всё равно запускается (quality gate).
Но если CI ловит ошибку — агент чинит её за секунды, без LLM review-сессии. По
данным Composio, это сокращает review-итерации на 30-50%.

### Как вписывается в архитектуру

Вставляется в runner execute loop между `session.Execute()` и `RealReview()`.
Новый injectable dependency в `Runner` struct. Механизм feedback injection уже
реализован: `--append-system-prompt` используется для human gate feedback и
stuck detection feedback. CI feedback — ещё один источник.

```go
// runner/ci.go

// CIRunner executes CI checks against the working directory.
type CIRunner interface {
    Run(ctx context.Context, dir string) (*CIResult, error)
}

type CIResult struct {
    Passed   bool
    Stdout   string
    Stderr   string
    ExitCode int
    Duration time.Duration
}

type ExecCIRunner struct {
    Command string        // e.g. "make test" or "go test ./..."
    Timeout time.Duration // per-run timeout
}
```

Config-поля:

```go
// config/config.go
CICommand    string `yaml:"ci_command"`     // пустая = отключено (default)
CIMaxRetries int    `yaml:"ci_max_retries"` // default: 2
CITimeout    int    `yaml:"ci_timeout"`     // секунды, default: 300
```

Не затрагивает session/, gates/, plan/. Zero новых зависимостей (os/exec).

### Оценка сложности и приоритет

**Effort: S (4 дня).** 2 файла (ci.go + ci_test.go), ~120 LOC production,
~200 LOC tests.

**Priority: HIGH.** Максимальный ROI из всех фич: детерминированный feedback
за $0 vs $0.50-2 за LLM review. Нет зависимостей — можно начать сразу.

---

## 5.3 Model Routing / Ecomode

### Что это и кто так делает

Вместо одной модели для всех задач — роутинг к подходящей модели по сложности.
Простая задача (scaffold, config change, форматирование) идёт на дешёвую модель.
Архитектурное решение или сложный review — на дорогую.

**RouteLLM (ICLR 2025, UC Berkeley + Anyscale + Canva)** — академически
рецензированная работа. Результаты: **85% снижение стоимости** при сохранении
**95% качества** GPT-4. На MT Bench: 75% снижение стоимости vs random baseline.
До 3.66x снижение стоимости при высоком уровне качества. Это peer-reviewed
conference paper, не маркетинговый блог.

**Индустриальные данные:**
- Swfte AI: 85% экономия через intelligent routing
- Requesty: до 80% savings через routing и caching
- Arcee Conductor: 66.6% accuracy при routing vs 62.25% single model
- Enterprise масштаб: LLM spending $8.4B в первой половине 2025; 40% enterprise
  тратят >$250K/год

**OMC Pipeline** реализует Ecomode: Haiku для рутины, Opus для архитектуры.
30-50% экономия на sprint sessions. **Ruflo** — smart model routing с
автоэскалацией.

### Почему полезно для bmad-ralph

Ценовые уровни (начало 2026):
- Premium (Opus): $30-60/M tokens
- Mid-tier (Sonnet): $10-15/M tokens
- Lightweight (Haiku): $0.50-2/M tokens

Типичный sprint bmad-ralph: 30-50 задач. Если 60% — простые (scaffold, config,
форматирование), а 40% — сложные (архитектура, review), то routing экономит:
60% × (1 - Haiku/Sonnet ratio) = 60% × 85% = ~50% суммарной экономии.

bmad-ralph **уже имеет паттерн**: `selectReviewModel()` в runner.go выбирает
между `ModelReview` и `ModelReviewLight` по количеству файлов и строк. Расширение
на execute — симметрично.

### Как вписывается в архитектуру

Два новых поля в `config.Config`, одна новая функция в `runner/runner.go`.

```go
// config/config.go
ModelExecuteLight    string `yaml:"model_execute_light"`     // пустая = отключено
ExecuteLightMaxLines int    `yaml:"execute_light_max_lines"` // порог простоты

// runner/runner.go
func selectExecuteModel(cfg *config.Config, taskText string,
    isGate bool, consecutiveFails int) string {
    if isGate || cfg.ModelExecuteLight == "" || consecutiveFails >= 2 {
        return cfg.ModelExecute // GATE и повторы — всегда полная модель
    }
    if len(strings.Split(strings.TrimSpace(taskText), "\n")) <= cfg.ExecuteLightMaxLines {
        return cfg.ModelExecuteLight
    }
    return cfg.ModelExecute
}
```

Автоэскалация: если лёгкая модель проваливается 2 раза подряд, переключаемся
на стандартную. Это не magic — это простая эвристика, но RouteLLM доказывает,
что даже простые роутеры дают 75-85% экономии.

### Оценка сложности и приоритет

**Effort: S (3 дня).** ~30 LOC production, ~100 LOC tests. Паттерн уже
установлен (selectReviewModel).

**Priority: MEDIUM.** ~20-50% экономия API costs. Не блокирует другие фичи.

---

## 5.4 Structured Observability

### Что это и кто так делает

Observability для AI-агентов — это не просто логирование. Это structured tracing:
span per task, span per iteration, метрики на каждом уровне.

**OpenTelemetry** определяет GenAI semantic conventions (v1.36.0 experimental):
стандартная схема для tracking prompts, model responses, token usage, tool/agent
calls. 4 pillars: traces, tool calls, decision steps, failures.

**Langfuse** — open-source agent observability с token/cost tracking.
**Datadog** — LLM Observability поддерживает OTel GenAI conventions
($8/10K requests/month). **Braintrust** — real-time monitoring для agent
workflows в production.

bmad-ralph уже имеет `MetricsCollector` (Story 7.1-7.10): per-session token
tracking, latency, cost estimation. Но это per-run агрегация, не per-task
tracing.

### Почему полезно для bmad-ralph

Сейчас, когда sprint занимает 2-3 часа и 50 задач, сложно понять: какие задачи
стоили дороже всего? Где агент тратил время? Какой тип задач стабильно
проваливается с первого раза?

Per-task observability отвечает на эти вопросы. Конкретные метрики:

- **Token usage per task** — какие задачи "дорогие"
- **Latency per task** — где bottleneck
- **Retry count per task** — какие задачи unstable
- **CI pass/fail per task** — где code quality хромает
- **Stuck detection events** — паттерны зацикливания

Эти данные уже частично собираются в MetricsCollector, но не агрегируются
по задачам. Нужно расширить, а не переписать.

### Как вписывается в архитектуру

Расширение `runner/metrics.go`. Не новый пакет, не внешняя зависимость — extension
существующей системы.

```go
// runner/metrics.go — расширение MetricsCollector

// TaskTrace holds per-task observability data.
type TaskTrace struct {
    TaskName       string        `json:"task_name"`
    StartedAt      time.Time     `json:"started_at"`
    CompletedAt    time.Time     `json:"completed_at"`
    Latency        time.Duration `json:"latency_ms"`
    TokensInput    int           `json:"tokens_input"`
    TokensOutput   int           `json:"tokens_output"`
    CostUSD        float64       `json:"cost_usd"`
    RetryCount     int           `json:"retry_count"`
    CIPassedFirst  bool          `json:"ci_passed_first"` // CI green на первой попытке
    StuckDetected  bool          `json:"stuck_detected"`
    ModelUsed      string        `json:"model_used"`
}
```

Вывод: JSONL файл `.ralph/traces-<run_id>.jsonl` — одна строка на задачу.
Анализ — внешний инструмент (jq, Python, whatever). Не встраиваем chart library
в CLI.

### Оценка сложности и приоритет

**Effort: S (2 дня).** Расширение существующего MetricsCollector, ~60 LOC.

**Priority: MEDIUM.** Не критично для корректности, но критично для оптимизации.
Без traces model routing (фича 5.3) работает вслепую.

---

## 5.5 Watch Mode / File Trigger

### Что это и кто так делает

Watch mode — агент отслеживает изменения в файлах и автоматически реагирует.
Пользователь вручную правит файл, агент видит изменение и re-triggers workflow.

**Aider** реализует watch mode: отслеживает изменения в файлах проекта и
автоматически предлагает действия. Пользователь пишет TODO-комментарий в коде,
Aider подхватывает и реализует.

**Gemini CLI** имеет extension-based trigger: файловые изменения запускают
agent re-evaluation.

### Почему полезно для bmad-ralph

Основной use case: re-trigger review после ручных правок. Сценарий:

1. Ralph выполняет задачу, review находит 2 medium findings
2. Пользователь решает исправить вручную (быстрее, чем через gate feedback)
3. Пользователь правит файл, сохраняет
4. Watch mode замечает изменение, re-triggers review
5. Review проходит clean, ralph переходит к следующей задаче

Без watch mode пользователь должен вручную re-run ralph или использовать
gate mechanism. С watch mode — workflow continuous.

Второй use case: monitoring sprint-tasks.md. Если пользователь вручную
отмечает задачу как done (`[x]`) или blocked (`[!]`), runner подхватывает
изменение и адаптирует план.

### Как вписывается в архитектуру

Новый файл `runner/watcher.go`. Использует `fsnotify`-подобный polling
(не inotify — WSL/NTFS имеет quirks с inotify). Но: добавление fsnotify —
это четвёртая зависимость, что нарушает правило 3 deps.

Альтернатива: polling loop с `os.Stat` каждые 2 секунды. Простой, zero deps,
работает на любой FS.

```go
// runner/watcher.go

// FileWatcher polls files for modifications and triggers callbacks.
type FileWatcher struct {
    Paths    []string
    Interval time.Duration       // default: 2s
    OnChange func(path string)
}

func (fw *FileWatcher) Watch(ctx context.Context) {
    modTimes := make(map[string]time.Time)
    for _, p := range fw.Paths {
        if info, err := os.Stat(p); err == nil {
            modTimes[p] = info.ModTime()
        }
    }
    ticker := time.NewTicker(fw.Interval)
    defer ticker.Stop()
    for {
        select {
        case <-ctx.Done():
            return
        case <-ticker.C:
            for _, p := range fw.Paths {
                info, err := os.Stat(p)
                if err != nil { continue }
                if info.ModTime().After(modTimes[p]) {
                    modTimes[p] = info.ModTime()
                    fw.OnChange(p)
                }
            }
        }
    }
}
```

### Оценка сложности и приоритет

**Effort: S (2 дня).** ~40 LOC production, zero deps.

**Priority: LOW.** Convenience feature. Текущий gate mechanism покрывает 90%
use cases. Watch mode — polish для power users.

---

## 5.6 Incremental Context

### Что это и кто так делает

Вместо того чтобы каждую итерацию грузить весь файл в контекст, инжектировать
только diff с прошлой итерации. Уменьшает token consumption на 30-50%.

**Aider** использует repo map подход: строит карту репозитория (файлы, функции,
классы) и инжектирует только релевантную часть. Полная карта — fallback.

**Codex** (OpenAI) реализует context compaction: сжатие контекста для длинных
сессий. Модель GPT-5.2-Codex специально обучена работать с compacted context.

**Pi** от Zechner: <1000 токенов system prompt. Философия: LLM уже знает, что
такое coding agent. 10000 токенов prompt (Claude Code) — overhead без added
capability.

### Почему полезно для bmad-ralph

bmad-ralph инжектирует knowledge через `--append-system-prompt`. Текущий объём:
LEARNINGS.md (до 200 строк) + review findings + gate feedback. При длинном
спринте context растёт.

Incremental context: вместо полного LEARNINGS.md инжектировать diff (что
изменилось с последней сессии) + top-N правил по релевантности к текущей задаче.

Конкретный пример: 142 правила в .claude/rules/ — это ~3000 строк. Если текущая
задача — тестирование, релевантны ~50 правил из test-*.md. Остальные 90 — шум.
Selective injection экономит ~2000 строк ≈ 2500 токенов × цена = ощутимо на
масштабе 50 задач.

### Как вписывается в архитектуру

Расширение `session.buildArgs()`. Новая функция в runner для фильтрации
knowledge по тегам задачи.

```go
// runner/context.go

// SelectRelevantKnowledge filters LEARNINGS.md to rules relevant to the task.
// Tags are extracted from task description keywords (test, config, prompt, etc).
func SelectRelevantKnowledge(learnings string, taskTags []string) string {
    if len(taskTags) == 0 {
        return learnings // fallback: inject all
    }
    // Split learnings into sections, score by tag overlap
    // Return top-N sections by relevance score
    // ...
}

// DiffSinceLastSession returns only new/changed rules since last task.
func DiffSinceLastSession(current, previous string) string {
    // Simple line-level diff
    // ...
}
```

### Оценка сложности и приоритет

**Effort: M (5 дней).** Требует: tag extraction heuristic, relevance scoring,
diff logic. ~100 LOC production.

**Priority: MEDIUM.** 30-50% token savings на knowledge injection. Но:
текущий knowledge объём (200 строк LEARNINGS.md) не критичен. Становится
важнее при росте knowledge base.

---

## 5.7 Auto-Recovery / Crash Resume с Checkpoint

### Что это и кто так делает

Checkpoint после каждой успешной задачи. При crash — resume с точки падения,
не с начала.

**Composio** реализует state machine агентов с structured error handling:
при tool call failure state machine переходит в recovery branch. Correction
Loop — попытка recovery без потери прогресса. Resume-on-Failure —
структурированное восстановление вместо перезапуска.

**Gastown** использует Beads — git-backed issue tracking: каждый issue = git
blob. При crash — `git log` восстанавливает полное состояние.

**LangGraph** — graph-based orchestration с checkpointing: можно возобновить
workflow с любой точки.

### Почему полезно для bmad-ralph

bmad-ralph уже имеет crash recovery: `RecoverDirtyState`, `RecoverDistillation`,
`ResumeExtraction`. Это работает — и работает лучше, чем у 15 из 19
проанализированных конкурентов.

Но текущий recovery восстанавливает *состояние*, не *позицию*. Если runner
упал на задаче 37 из 50, при перезапуске он начинает сканировать sprint-tasks.md
с начала, находит первую незавершённую задачу, и продолжает. Это работает, но:

- Теряются runtime метрики (elapsed time, cumulative cost)
- Нет structured audit trail ("runner упал на задаче 37, retry #2, cost $3.40")
- При длинном спринте (100+ задач) перезапуск занимает секунды на scan, но
  пользователь не видит, где именно был crash

Structured checkpoint решает все три проблемы.

### Как вписывается в архитектуру

Новый файл `runner/checkpoint.go`. JSON файл в `.ralph/checkpoint.json`.
Best-effort записи (ошибки логируются, не возвращаются — checkpoint не должен
ломать основной flow).

```go
// runner/checkpoint.go

type Checkpoint struct {
    RunID          string    `json:"run_id"`
    TaskIndex      int       `json:"task_index"`
    TaskName       string    `json:"task_name"`
    RetryCount     int       `json:"retry_count"`
    CumulativeCost float64   `json:"cumulative_cost"`
    ElapsedMs      int64     `json:"elapsed_ms"`
    UpdatedAt      time.Time `json:"updated_at"`
}

func SaveCheckpoint(projectRoot string, cp Checkpoint) { /* ... */ }
func LoadCheckpoint(projectRoot string) *Checkpoint     { /* ... */ }
func ClearCheckpoint(projectRoot string)                { /* ... */ }
```

### Оценка сложности и приоритет

**Effort: S (2 дня).** ~80 LOC production. Zero deps (encoding/json).

**Priority: LOW.** Текущий recovery покрывает 90% cases. Structured checkpoint —
quality-of-life improvement для длинных спринтов.

---

## 5.8 Review Routing

### Что это и кто так делает

Автоматическое определение severity review findings и эскалация только
критичных на human gate. Рутинные findings — auto-accept.

**Composio** роутит review между LLM и human. Reactions-архитектура: при
`changes-requested` event — forward review comments к агенту. При `approved` —
notification. Человек вовлекается только когда нужен judgment call.

**Roo Code** (форк Cline) использует role-based modes с tool access control:
Architect mode не может редактировать файлы, только читать. Review agent видит
diff, но не может push fix.

### Почему полезно для bmad-ralph

bmad-ralph сейчас имеет бинарный review: либо clean (все findings resolved),
либо dirty (retry). Human gate срабатывает на clean review (approval) или
на emergency (retry exhaustion).

Но не все findings одинаковы. Стили кода (Low severity) не стоят human
attention. Архитектурная ошибка (High severity) — стоит.

Review routing: auto-accept Low findings, log Medium findings, escalate High
на human gate. Это сокращает количество human gate interruptions при
сохранении quality для критичных проблем.

### Как вписывается в архитектуру

Расширение gates logic в runner. Новый config-поле для severity threshold.

```go
// config/config.go
ReviewEscalateSeverity string `yaml:"review_escalate_severity"` // "high"|"medium"|"low"; default: "high"

// gates/review_router.go

// ReviewRouter determines whether findings require human escalation.
type ReviewRouter struct {
    EscalateSeverity string // minimum severity for human gate
}

// ShouldEscalate returns true if any finding meets or exceeds the threshold.
func (rr *ReviewRouter) ShouldEscalate(findings []Finding) bool {
    threshold := severityRank(rr.EscalateSeverity)
    for _, f := range findings {
        if severityRank(f.Severity) >= threshold {
            return true
        }
    }
    return false
}
```

### Оценка сложности и приоритет

**Effort: S (2 дня).** ~50 LOC production. Зависит от structured parsing
review findings (уже есть в review flow).

**Priority: LOW.** Текущий binary review работает. Routing — оптимизация
для power users с длинными спринтами.

---

# Раздел 6: Дорожная карта внедрения

## Принципы дорожной карты

Три принципа определяют порядок:

1. **0 новых зависимостей.** Все 8 фич реализуются на stdlib. bmad-ralph: 3 direct
   deps — это конкурентное преимущество, и мы его не сдаём.

2. **Существующие паттерны.** 6 из 8 фич расширяют уже установленные паттерны:
   selectReviewModel (model routing), GatePromptFunc (review routing),
   MetricsCollector (observability), injectable dependencies в Runner (CI, worktree),
   worker pool из plan/pool.go (parallel execution).

3. **Обратная совместимость.** Все config-поля имеют zero-value defaults (отключено).
   Upgrade = `go install`, без миграции конфигов.

---

## Wave 1: Ближайшая (0-3 месяца) — максимальный ROI

### CI Failure Injection + Execute Timeout

**Что делать:**
- `runner/ci.go` + `runner/ci_test.go`: CIRunner interface, ExecCIRunner implementation
- Config-поля: `ci_command`, `ci_max_retries`, `ci_timeout`
- Интеграция в execute loop: между session.Execute() и RealReview()
- Execute timeout: `context.WithTimeout` на session context
- Config-поле: `execute_timeout` (секунды, 0 = без лимита)

**Пакеты:** runner/ (production), config/ (fields + defaults)

**Зависимости между фичами:** timeout не зависит ни от чего. CI injection
не зависит ни от чего. Можно начать параллельно.

**Estimated effort:** 5 дней (4 дня CI + 1 день timeout) = 2-3 stories

**Результат:**
- Защита от runaway sessions (timeout). $47K инцидент (11 дней recursive loop)
  становится невозможен.
- Автоматический fix compile/test errors без LLM review. 30-50% сокращение
  review-итераций по данным Composio.
- $0 за CI-итерацию vs $0.50-2 за LLM review.

### Auto-Approve при CI Green

**Что делать:**
- Если CI проходит + diff < порога + не GATE-задача — auto-approve без human gate
- Config-поля: `auto_approve_ci_green` (bool), `auto_approve_max_diff_lines` (int)
- Логика в runner gate decision: `shouldAutoApprove()` проверяет 3 условия

**Пакеты:** runner/ (logic), config/ (fields)

**Зависимости:** CIRunner (фича 5.2) — нужен CI result.

**Estimated effort:** 3 дня = 1-2 stories

**Результат:** Ускорение workflow для рутинных задач. Human gate сохраняется
для GATE-задач и задач с большим diff.

### Итого Wave 1: 8 дней, 3-5 stories, 0 новых deps

Wave 1 закрывает две главные слабости: отсутствие CI integration (manual vs auto)
и отсутствие timeout protection. По данным индустрии:

- Composio: 84.6% CI success rate с auto-fix
- $47K runaway incident: предотвращается timeout
- 30-50% экономия на review-итерациях

---

## Wave 2: Среднесрочная (3-6 месяцев) — оптимизация стоимости

### Model Routing (Ecomode)

**Что делать:**
- Config-поля: `model_execute_light`, `execute_light_max_lines`
- `selectExecuteModel()` в runner — зеркало `selectReviewModel()`
- Автоэскалация при 2 consecutiveFails
- Порог простоты: количество строк в описании задачи

**Пакеты:** runner/ (selection logic), config/ (fields + defaults)

**Estimated effort:** 3 дня = 1-2 stories

### Structured Observability

**Что делать:**
- Расширить MetricsCollector: TaskTrace struct, per-task recording
- JSONL output: `.ralph/traces-<run_id>.jsonl`
- Span-level метрики: latency, tokens, cost, retry count, CI result, model used

**Пакеты:** runner/metrics.go (extension)

**Estimated effort:** 2 дня = 1 story

### Incremental Context

**Что делать:**
- `runner/context.go`: SelectRelevantKnowledge(), DiffSinceLastSession()
- Tag extraction из task description (keywords: test, config, prompt, etc.)
- Relevance scoring по tag overlap
- Integration в session buildArgs: selective knowledge injection

**Пакеты:** runner/ (new file), session/ (buildArgs extension)

**Estimated effort:** 5 дней = 2-3 stories

### Итого Wave 2: 10 дней, 4-6 stories, 0 новых deps

Wave 2 оптимизирует стоимость:

- Model routing: 20-50% экономия API costs (RouteLLM ICLR 2025: 85% при 95% quality)
- Observability: data-driven оптимизация (какие задачи дорогие, где bottleneck)
- Incremental context: 30-50% token savings на knowledge injection

---

## Wave 3: Долгосрочная (6-12 месяцев) — parallel foundation

### Git Worktree Isolation

**Что делать:**
- `runner/worktree.go`: WorktreeManager interface + ExecWorktreeManager
- `runner/parallel.go`: ParallelExecutor с worker pool (semaphore + WaitGroup)
- Thread-safe MetricsCollector (sync.Mutex)
- LEARNINGS.md: shared через main worktree (read-only из workers)
- Wave barrier: все задачи волны N merged до волны N+1
- 2-tier merge: auto git merge → human gate при конфликте

**Пакеты:** runner/ (3 новых файла), config/ (max_workers field)

**Зависимости:** DOING/BLOCKED task markers (для отображения параллельного прогресса)

**Estimated effort:** 20 дней = 8-10 stories

### Watch Mode + Review Routing + Crash Checkpoint

**Что делать:**
- FileWatcher: polling loop с os.Stat, callback на изменение
- ReviewRouter: severity-based escalation
- Checkpoint: JSON файл с позицией, метриками, retry state

**Пакеты:** runner/ (3 новых файла), gates/ (router), config/ (fields)

**Estimated effort:** 6 дней = 3-4 stories

### Итого Wave 3: 26 дней, 11-14 stories, 0 новых deps

Wave 3 закрывает throughput gap:

- 3-5x ускорение для крупных проектов (>20 задач)
- Continuous workflow с watch mode
- Smart escalation с review routing
- Resilient execution с crash checkpoint

---

## Граф зависимостей

```
Wave 1 (immediate):
  CI Injection ──── Auto-Approve CI Green
  Execute Timeout

Wave 2 (medium-term):
  Model Routing (Ecomode)
  Structured Observability
  Incremental Context

Wave 3 (long-term):
  Task Markers ──── Git Worktree Isolation ──┬── Watch Mode
                                             └── Review Routing
  Crash Checkpoint
```

Фичи внутри каждой волны в основном независимы. Между волнами — минимальные
зависимости (auto-approve требует CI runner из Wave 1; worktree требует task
markers, которые можно добавить в начале Wave 3).

---

## Суммарные оценки

| Волна | Фичи | Дни | Stories | Новые deps | Ключевой результат |
|-------|-------|-----|---------|------------|-------------------|
| 1 | CI + Timeout + Auto-approve | 8 | 3-5 | 0 | CI auto-fix, safety, acceleration |
| 2 | Ecomode + Observability + Context | 10 | 4-6 | 0 | 20-50% cost reduction |
| 3 | Worktree + Watch + Routing + Checkpoint | 26 | 11-14 | 0 | 3-5x throughput |
| **Всего** | **8 фич** | **44** | **18-25** | **0** | Sequential → phased parallel |

---

# Раздел 7: Риски и ограничения

## 7.1 Риски внедрения

### Claude Code lock-in

bmad-ralph глубоко интегрирован с Claude Code: `--append-system-prompt`,
`--resume`, `--dangerously-skip-permissions`, JSON output format, Write/Read/Edit
tool набор. Все промпты написаны для Claude. Если Anthropic deprecate Claude Code
CLI или радикально изменит API — bmad-ralph теряет единственный runtime.

**Митигация:** мониторить ecosystem. Не строить runtime abstraction заранее
(YAGNI), но при появлении реального use case для второго рантайма — иметь
архитектурную готовность (injectable dependencies уже есть).

**Вероятность:** низкая в ближайшие 12 месяцев. Claude Code активно развивается,
Anthropic инвестирует в CLI ecosystem.

### Worktree complexity

Git worktree isolation (Wave 3) — самая сложная фича. 20 дней разработки, multiple
edge cases: crash mid-worktree, partial merge, shared state (LEARNINGS.md),
thread-safe metrics. Параллельный human gates UX — нерешённая проблема (как
approve 3 задачи одновременно в CLI?).

**Митигация:** начать с 2-3 воркеров, не 10. Sequential human gates (queue).
Extensive integration tests с real git.

### Shared state при параллелизме

LEARNINGS.md, sprint-tasks.md, .ralph/*.json — all file-based state. При
параллельных воркерах нужна координация записи. flock(2) на WSL/NTFS —
непредсказуемое поведение.

**Митигация:** LEARNINGS.md — read-only из воркеров (inject, не write).
sprint-tasks.md — writer lock в main runner. .ralph/*.json — per-worker
файлы, merge в конце.

## 7.2 Зависимости между фичами

Критический путь:
```
CI Injection → Auto-Approve → (Wave 2 independent) → Task Markers → Worktree
```

Auto-approve без CI бессмысленна (нет сигнала для approve). Worktree без task
markers теряет observability. Observability без model routing работает, но
routing без observability работает вслепую.

Рекомендация: реализовывать строго по волнам. Не перескакивать.

## 7.3 Надёжность данных конкурентов

Большинство данных о конкурентах — self-reported:

- **Composio 84.6% CI success rate** — из блога самого Composio. Не peer-reviewed.
  Проект тестировался на собственной кодбазе, не на independent benchmark.
- **RouteLLM 85% cost reduction** — единственный peer-reviewed результат (ICLR 2025).
  Но: на академических benchmarks (MT Bench), не на real-world coding tasks.
- **Zencoder +20% code correctness** — internal данные, не опубликованы.
- **Gastown $100/час** — оценка early adopter, не систематическое измерение.
- **Every Inc. 1 dev = 5 devs** — маркетинговое утверждение без методологии.

Единственные Tier A (peer-reviewed) источники:
- Google Research: multi-agent degradation 39-70%
- METR: AI tools замедляют на 19%
- CodeRabbit: 1.7x issues в AI-коде (8.1M PRs)
- Google DORA 2025: корреляция AI adoption с +9% bugs

Вывод: используем данные конкурентов для direction (что делать), но не для
magnitude (на сколько). Ожидаемые эффекты могут быть скромнее.

## 7.4 Что НЕ рассматривалось

- **Multi-machine orchestration** — bmad-ralph = solo dev tool на одной машине.
  AI Maestro (80+ agents across machines) — другой product class.
- **IDE integration** — bmad-ralph CLI by design. JetBrains Junie, Cursor
  Background Agents — IDE-first tools, не конкуренты.
- **Security hardening** — bmad-ralph использует `--dangerously-skip-permissions`.
  Sandboxing, permission models — отдельная тема.
- **Non-Claude models** — все промпты написаны для Claude. Портирование на
  GPT/Gemini/Qwen — отдельный проект.
- **Team workflows** — bmad-ralph для solo dev. Amp team features, Augment Code
  shared specs — для команд.

---

# Раздел 8: Заключение

## Где мы сейчас

bmad-ralph находится в правильной архитектурной точке. Sequential pipeline +
knowledge lifecycle — это уникальное сочетание, которого нет ни у одного из 40+
проанализированных инструментов.

Рынок насыщен throughput tools: Claude Squad, Agent Farm, MCO, Composio, Gastown,
Ruflo — все решают "как запустить больше агентов одновременно". Ни один не решает
"как сделать каждую следующую сессию лучше предыдущей".

Данные подтверждают стратегию:

- **Google Research**: multi-agent degrades на 39-70% для sequential tasks. bmad-ralph
  правильно остаётся sequential.
- **Faros AI Productivity Paradox**: +98% PRs, но +91% review time и +9% bugs.
  Параллельный throughput без quality pipeline = paradox. bmad-ralph решает это
  через knowledge lifecycle и human gates.
- **Every Inc. Compound Engineering**: 1 dev с compound engineering = 5 devs
  traditional. bmad-ralph реализует compound engineering через extract -> distill
  -> inject цикл.

## Что берём

Из 40+ конкурентов стоит взять 8 тактических фич, но не менять фундамент:

1. **CI Failure Injection** — $0 feedback, 30-50% сокращение review-итераций
2. **Execute Timeout** — защита от $47K runaway incidents
3. **Auto-Approve CI Green** — ускорение рутинных задач
4. **Model Routing** — 20-50% экономия API costs
5. **Structured Observability** — data-driven оптимизация
6. **Incremental Context** — 30-50% token savings
7. **Git Worktree Isolation** — 3-5x throughput (Growth)
8. **Review Routing** — smart escalation (Growth)

Общий estimated effort: 44 дня, 18-25 stories, **0 новых зависимостей**.

## Чего не берём

- Fleet/swarm (30-60 агентов) — Google Research: 39-70% degradation
- Runtime abstraction — YAGNI, один рантайм
- SQLite state — 3 deps rule, 6 файлов != database
- Inter-agent messaging — один агент, некому писать
- Distributed consensus — solo dev = 0 нод
- Dashboard/TUI — CLI by design, ~45K LOC overhead
- Vibecoding philosophy — GitClear: 60% drop в refactoring

## Фундаментальный принцип

Один агент, делающий правильные вещи с knowledge accumulation, через 6 месяцев
производит более качественный код, чем 30 агентов без knowledge lifecycle. Это не
масштабируется через параллелизм — это масштабируется через время.

bmad-ralph оптимизирует кумулятивное качество. Конкуренты оптимизируют скорость.
Это разные оси, и попытка оптимизировать обе одновременно — architectural trap.

Правильная стратегия: усилить quality pipeline (Wave 1-2) и аккуратно добавить
parallelism (Wave 3) поверх стабильного sequential core. Не наоборот.

---

# Источники

1. [Composio Agent Orchestrator — GitHub](https://github.com/ComposioHQ/agent-orchestrator)
2. [Composio: The Self-Improving AI System That Built Itself](https://composio.dev/blog/the-self-improving-ai-system-that-built-itself)
3. [Claude Code GitLab CI/CD Docs](https://code.claude.com/docs/en/gitlab-ci-cd)
4. [RouteLLM (ICLR 2025)](https://proceedings.iclr.cc/paper_files/paper/2025/hash/5503a7c69d48a2f86fc00b3dc09de686-Abstract-Conference.html)
5. [RouteLLM — GitHub](https://github.com/lm-sys/RouteLLM)
6. [Swfte AI: Intelligent LLM Routing](https://www.swfte.com/blog/intelligent-llm-routing-multi-model-ai)
7. [Requesty: LLM Routing in Enterprise AI](https://www.requesty.ai/blog/intelligent-llm-routing-in-enterprise-ai-uptime-cost-efficiency-and-model)
8. [Arcee AI: Model Routing for Maximum Savings](https://www.arcee.ai/blog/ai-model-routing-for-maximum-savings)
9. [MassChallenge: Incremental Innovation](https://masschallenge.org/articles/incremental-innovation/)
10. [PMI: Kaizen Improvement Through Small Changes](https://www.pmi.org/disciplined-agile/gci/kaizen-improvement-through-small-changes)
11. [Multiclaude — GitHub](https://github.com/dlorenc/multiclaude)
12. [Brownian Ratchet and the Chimpanzee Factory](https://www.distributedthoughts.org/brownian-ratchet-chimpanzee-factory/)
13. [OpenTelemetry: AI Agent Observability](https://opentelemetry.io/blog/2025/ai-agent-observability/)
14. [OpenTelemetry: GenAI Agent Spans](https://opentelemetry.io/docs/specs/semconv/gen-ai/gen-ai-agent-spans/)
15. [Compound Engineering (Every, Inc.)](https://every.to/guides/compound-engineering)
16. [How Every Codes With Agents](https://every.to/chain-of-thought/compound-engineering-how-every-codes-with-agents)
17. [Faros AI: AI Productivity Paradox](https://www.faros.ai/blog/ai-software-engineering)
18. [Faros AI: The AI Paradox Report](https://www.faros.ai/ai-productivity-paradox)
19. [Greptile: State of AI Coding 2025](https://www.greptile.com/state-of-ai-coding-2025)
20. [Upsun: Git Worktrees for Parallel AI Coding Agents](https://devcenter.upsun.com/posts/git-worktrees-for-parallel-ai-coding-agents/)
21. [Dan Does Code: Parallel Vibe Coding with Git Worktrees](https://www.dandoescode.com/blog/parallel-vibe-coding-with-git-worktrees)
22. [Tech Startups: $47K AI Agent Failure](https://techstartups.com/2025/11/14/ai-agents-horror-stories-how-a-47000-failure-exposed-the-hype-and-hidden-risks-of-multi-agent-systems/)
23. [DEV Community: Rate Limiting AI Agents](https://dev.to/askpatrick/rate-limiting-your-own-ai-agent-the-runaway-loop-problem-nobody-talks-about-3dh2)
24. [Claude Code Issue #25963: Runaway State](https://github.com/anthropics/claude-code/issues/25963)
25. [Claude Code Issue #26911: 537GB Disk Leak](https://github.com/anthropics/claude-code/issues/26911)
26. [Token Cost Trap (Medium)](https://medium.com/@klaushofenbitzer/token-cost-trap-why-your-ai-agents-roi-breaks-at-scale-and-how-to-fix-it-4e4a9f6f5b9a)
27. [Langfuse: Token & Cost Tracking](https://langfuse.com/docs/observability/features/token-and-cost-tracking)
28. [Building Evolutionary Architectures](https://evolutionaryarchitecture.com/precis.html)
29. [AWS: Cloud Fitness Functions](https://aws.amazon.com/blogs/architecture/using-cloud-fitness-functions-to-drive-evolutionary-architecture/)
30. [VentureBeat: 'More Agents' Isn't Reliable](https://venturebeat.com/orchestration/research-shows-more-agents-isnt-a-reliable-path-to-better-enterprise-ai)
31. [Google DORA Report 2025](https://cloud.google.com/resources/content/2025-dora-ai-assisted-software-development-report)
32. [METR: Impact of AI on Experienced OS Dev Productivity](https://metr.org/blog/2025-07-10-early-2025-ai-experienced-os-dev-study/) — arXiv:2507.09089
33. [CodeRabbit: State of AI vs Human Code Generation](https://www.coderabbit.ai/blog/state-of-ai-vs-human-code-generation-report)
34. [GitClear: AI Copilot Code Quality 2025](https://www.gitclear.com/ai_assistant_code_quality_2025_research)
35. [LinearB: GenAI Code Report](https://linearb.io/resources/measuring-impact-the-genai-code-report)
36. [Shipyard: Multi-Agent Orchestration for Claude Code](https://shipyard.build/blog/claude-code-multi-agent/)
37. [Datadog: LLM OTel Semantic Conventions](https://www.datadoghq.com/blog/llm-otel-semantic-convention/)
38. [Chainguard: Gastown and Where Software Is Going](https://www.chainguard.dev/unchained/gastown-and-where-software-is-going)
39. [Pi Coding Agent — mariozechner.at](https://mariozechner.at/posts/2025-11-30-pi-coding-agent/)
40. [Aider — aider.chat](https://aider.chat/)
41. [MCO — Multi-CLI Orchestrator](https://github.com/mco-org/mco)
42. [Zencoder Zenflow](https://zencoder.ai/zenflow)
43. [Memorix — Cross-Agent Memory Bridge](https://github.com/AVIDS2/memorix)
44. [Grov — Shared Reasoning Memory](https://www.producthunt.com/posts/grov)
45. [Overstory — Multi-Agent Orchestration](https://github.com/jayminwest/overstory)
46. [Conductors to Orchestrators — O'Reilly / Addy Osmani](https://www.oreilly.com/radar/conductors-to-orchestrators-the-future-of-agentic-coding/)

---

_Часть 3 итогового анализа bmad-ralph. Дата: 2026-03-10.
Источники: 8 промежуточных отчётов, 40+ инструментов, 46 references._
