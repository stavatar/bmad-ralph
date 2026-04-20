# bmad-ralph: Deep Dive в текущую архитектуру

_Промежуточный отчёт для финального писателя. 2026-03-10._
_Источники: исходный код (config/, runner/, session/, gates/, plan/, cmd/ralph/), 5 исследовательских документов, CLAUDE.md._

---

## Раздел A: Текущая архитектура

### A.1. Dependency Graph

```
cmd/ralph/         CLI entry points (cobra commands: run, plan, replan, distill, init)
   |
   +---> runner/   Core execute-review loop, knowledge lifecycle, metrics, git, similarity
   |       |
   |       +---> session/   Claude CLI invocation wrapper (exec.Command)
   |       +---> gates/     Human gate interactive prompt (stdin/stdout)
   |       +---> config/    Configuration, constants, prompt assembly, pricing
   |
   +---> plan/     Sprint plan generation (generate -> review -> retry loop)
   |       |
   |       +---> session/   (same package)
   |       +---> config/    (same package)
   |
   +---> config/   Leaf package (depends on NOTHING internal)
```

**Строгое правило**: зависимости идут только сверху вниз. Циклы запрещены. `config` -- leaf, ни от чего не зависит. `session` и `gates` не зависят друг от друга. `runner` зависит от `session`, `gates`, `config`. `plan` зависит от `session`, `config` (но НЕ от `runner`). Exit codes -- только в `cmd/ralph/`.

**Внешние зависимости -- ровно 3:**
- `github.com/spf13/cobra` -- CLI framework
- `gopkg.in/yaml.v3` -- конфигурация
- `github.com/fatih/color` -- цветной вывод в терминал

Всё остальное -- стандартная библиотека Go.

### A.2. Пакеты: что делает каждый

**config/** -- лист графа зависимостей. Хранит `Config` struct (70+ полей YAML), `CLIFlags` для трёхуровневого каскада (CLI > config file > embedded defaults), `Validate()`, `ResolvePath()` (project > global > embedded fallback), `AssemblePrompt()` (двухэтапный template rendering: text/template + strings.Replace для плейсхолдеров), pricing tables для моделей, regex-константы для парсинга sprint-tasks.md (`TaskOpenRegex`, `TaskDoneRegex`, `GateTagRegex`), sentinel errors (`ErrNoTasks`, `ErrMaxRetries`).

**session/** -- тонкая обёртка над `exec.Command("claude", ...)`. Один публичный метод `Execute(ctx, Options) (*RawResult, error)` и `ParseResult` для разбора JSON stdout. Не импортирует config -- получает всё через `Options` struct. Умеет: `-p` (prompt), `--max-turns`, `--model`, `--output-format json`, `--resume`, `--dangerously-skip-permissions`, `--append-system-prompt` (два канала: system prompt и feedback injection), `--allowed-tools`, пользовательские env vars. Промпты > 30K символов передаются через stdin вместо аргумента `-p` (ограничение Windows CreateProcess).

**gates/** -- интерактивный human gate. Единственная публичная функция `Prompt(ctx, Gate) (*GateDecision, error)`. Gate отображает задачу, предлагает [a]pprove / [r]etry / [s]kip / [q]uit. Режим Emergency (красный заголовок, approve недоступен). При retry собирает многострочный feedback (до пустой строки). Контекст-aware: отмена через ctx.Done(). `GateDecision` передаётся обратно в runner как action + feedback text.

**runner/** -- ядро утилиты. Разбит на ~20 файлов:
- `runner.go` -- основной execute loop (Runner struct, Execute, execute, RunOnce, RealReview, DetermineReviewOutcome, checkBudget, checkTaskBudget, InjectFeedback, RevertTask, SkipTask, ResumeExtraction)
- `scan.go` -- парсинг sprint-tasks.md (ScanTasks -> ScanResult с OpenTasks/DoneTasks)
- `git.go` -- GitClient interface + ExecGitClient (HealthCheck, HeadCommit, RestoreClean, DiffStats, LogOneline)
- `metrics.go` -- MetricsCollector (StartTask/RecordSession/FinishTask/Finish -> RunMetrics JSON)
- `similarity.go` -- SimilarityDetector (Jaccard на скользящем окне diff-пакетов)
- `knowledge.go` -- KnowledgeWriter interface
- `knowledge_read.go` -- ValidateLearnings (JIT citation validation), buildKnowledgeReplacements
- `knowledge_write.go` -- ValidateNewLessons, WriteProgress, BudgetCheck
- `knowledge_distill.go` -- AutoDistill (полный pipeline: backup -> scope detect -> prompt -> session -> parse -> validate -> write pending -> commit -> metrics -> index)
- `knowledge_state.go` -- DistillState persistence, RecoverDistillation (crash recovery)
- `logger.go` -- RunLogger (JSONL лог сессий)
- `serena.go` -- DetectSerena (Serena MCP code indexer detection)
- `compact.go` -- context compaction tracking (RALPH_COMPACT_COUNTER)
- `progressive.go` -- progressive review (severity escalation по циклам)
- `preflight.go` -- PreFlightCheck (skip задач, уже выполненных по commit hash)

**plan/** -- генерация sprint-tasks.md из входных документов. `Run()` координирует generate -> review -> retry loop. `GeneratePrompt()` и `GenerateReviewPrompt()` используют `config.AssemblePrompt` для двухэтапного рендеринга. Claude пишет файл напрямую через Write tool; plan читает результат из файла. Атомарная запись через temp file + rename. В v2 спроектирован (но ещё не реализован) двухфазный режим: Phase 1 breadth (epic plan с YAML DAG) -> Phase 2 depth (параллельные Claude-сессии через worker pool с волновым оркестратором).

**cmd/ralph/** -- CLI entry points. `run.go`: парсит флаги, вызывает `config.Load`, генерирует RunID (UUID v4), вызывает `runner.Run`, записывает JSON run report, печатает summary. `plan.go`: парсит входные файлы, определяет режим (bmad/single/auto), вызывает `plan.Run`. `distill.go`: manual distillation. `init.go`: scaffolding .ralph/ директории. `exit.go`: маппинг ошибок на exit codes (0, 1, 2).

### A.3. Execute Loop: пошагово, что происходит при `ralph run`

1. **CLI layer** (`cmd/ralph/run.go`): парсит флаги -> `config.Load(flags)` -> генерация RunID -> `runner.Run(ctx, cfg)`

2. **runner.Run()** (`runner/runner.go`, не показан в прочитанном -- это wiring функция): создаёт `Runner` struct с инжектированными зависимостями:
   - `ReviewFn = RealReview`
   - `GatePromptFn = closure over gates.Prompt`
   - `EmergencyGatePromptFn = closure over gates.Prompt{Emergency: true}`
   - `ResumeExtractFn = closure over ResumeExtraction`
   - `DistillFn = closure over AutoDistill`
   - `SleepFn = time.Sleep`
   - `Git = ExecGitClient{Dir: cfg.ProjectRoot}`
   - `Knowledge = RealKnowledgeWriter`
   - `Metrics = NewMetricsCollector(cfg.RunID, cfg.ModelPricing)`
   - `Similarity = NewSimilarityDetector(cfg.SimilarityWindow, cfg.SimilarityWarn, cfg.SimilarityHard)`

   Все зависимости injectable -> тестируемость.

3. **Runner.Execute()**: обёртка -- логирует начало/конец, вызывает `execute()`, затем Serena sync (если trigger=="run"), затем `Metrics.Finish()`.

4. **Runner.execute()** -- главный цикл:

   a. **Startup recovery**: `RecoverDistillation()` -> `EnsureCompactHook()` -> `RecoverDirtyState()` (git restore) -> `DetectSerena()` -> `buildKnowledgeReplacements()` -> `BudgetCheck()` -> `LoadDistillState()`

   b. **Outer loop** (`for i := 0; i < MaxIterations; i++`):
      - Читает sprint-tasks.md -> `ScanTasks()` -> если нет open tasks -> return nil (все сделано)
      - Берёт первую open задачу
      - `Metrics.StartTask()`
      - `PreFlightCheck()` -- если commit с task hash уже есть -> skip
      - **Review cycle loop** (`for { ... }`):
        - Читает review-findings.md (если есть)
        - `AssemblePrompt(executeTemplate, ...)` -- собирает промпт с task, findings, knowledge, serena hints
        - `ProgressiveParams()` -- вычисляет severity threshold, findings budget, effort level
        - **Execute retry loop** (`for { ... }`):
          - `Git.HeadCommit()` -> запоминает SHA до
          - `session.Execute()` -> Claude выполняет задачу
          - Парсит результат, записывает метрики
          - `checkBudget()` / `checkTaskBudget()` -- бюджетный circuit breaker
          - `Git.HeadCommit()` -> сравнивает SHA
          - **Commit есть**: сбросить `consecutiveNoCommit`, собрать `DiffStats`, проверить Jaccard similarity -> break
          - **Commit нет**: increment `consecutiveNoCommit`, stuck detection -> inject feedback, increment `executeAttempts`
          - Если `executeAttempts >= MaxIterations` -> emergency gate (skip/retry/quit)
          - `ResumeExtractFn()` -> захватить контекст из прерванной сессии
          - `RecoverDirtyState()` -> git restore
          - Exponential backoff -> continue retry
        - `ReviewFn()` (= RealReview) -> запускает отдельную Claude-сессию с review.md промптом
        - `checkBudget()` / `checkTaskBudget()`
        - Clean? -> break
        - Not clean: `FilterBySeverity()` + `TruncateFindings()` -> `RecordReview()`, hydra detection (findings not decreasing? -> escalate model)
        - `reviewCycles++`; если >= MaxReviewIterations -> emergency gate
      - Если `wasSkipped` -> `FinishTask("skipped")` -> continue
      - `ValidateNewLessons()` -- post-validate LEARNINGS.md entries
      - `completedTasks++`
      - **Gate check**: `[GATE]` tag ИЛИ checkpoint (every N) -> `GatePromptFn()` -> approve/retry/skip/quit
      - **Distillation trigger**: increment `MonotonicTaskCounter`, check budget NearLimit + cooldown -> `DistillFn()`
      - **Serena sync**: если trigger=="task" -> `SerenaSyncFn()`
      - `Metrics.FinishTask("completed", headSHA)`

5. **Runner.Execute()** (обёртка): `Metrics.Finish()` -> return `(*RunMetrics, error)`

6. **CLI layer**: `writeRunReport()` (JSON в logDir), `formatSummary()` (stdout), exit code

### A.4. Knowledge Lifecycle: что РЕАЛЬНО делает утилита

Knowledge lifecycle -- это замкнутый цикл знаний, состоящий из четырёх фаз:

**Фаза 1: Extraction (runner/knowledge_write.go)**
- После каждого execute и каждого review Claude пишет инсайты в LEARNINGS.md
- Формат: `## category: topic [source, file:line]` + тело
- Категории: testing, errors, architecture, performance, tooling, patterns
- Post-validation: `ValidateNewLessons()` сравнивает snapshot до/после сессии, проверяет бюджет

**Фаза 2: Validation (runner/knowledge_read.go)**
- `ValidateLearnings()` -- JIT citation validation при инъекции
- Каждая запись со ссылкой на файл проверяется через `os.Stat` -- если файл удалён, запись помечается stale
- Валидные записи возвращаются в обратном порядке (recency-first) для инъекции в промпт

**Фаза 3: Injection (runner/knowledge_read.go -> runner.go)**
- `buildKnowledgeReplacements()` читает LEARNINGS.md -> валидирует -> подставляет в `__LEARNINGS_CONTENT__`
- Дополнительно: `.ralph/rules/ralph-*.md` файлы:
  - `ralph-critical.md` -> `--append-system-prompt` (Channel 1, system prompt delivery)
  - Остальные `ralph-*.md` -> `__RALPH_KNOWLEDGE__` в промпте (Channel 2, user prompt delivery)
- Двухканальная доставка: Channel 1 (system prompt) для критических правил, Channel 2 (user prompt) для остальных

**Фаза 4: Distillation (runner/knowledge_distill.go)**
- Trigger: бюджет LEARNINGS.md near limit + cooldown (N задач с последней дистилляции)
- Pipeline: backup -> read LEARNINGS.md -> detect project scope (language globs) -> read existing ralph-*.md -> assemble distill prompt -> Claude session (1 turn) -> parse between BEGIN/END markers -> validate (budget, citation preservation >= 80%, [needs-formatting] handling) -> write .pending files -> intent file (WAL) -> commit (rename .pending -> target) -> compute metrics -> index
- Выход: LEARNINGS.md (сжатый), ralph-{category}.md (>= 5 entries per category), ralph-misc.md (< 5 entries), ralph-critical.md (freq >= 10, ANCHOR marker)
- Crash recovery: intent file с phase=backup/write/commit. При backup -> rollback. При write/commit -> complete.

**ВАЖНО**: 142 правила в `.claude/rules/` -- это артефакт ручного code review РАЗРАБОТЧИКОВ bmad-ralph, а НЕ автоматически генерируемые правила для пользователей. Утилита генерирует ralph-*.md через distillation + LEARNINGS.md через extraction. Это разные вещи.

### A.5. Human Gates: G1-G6 и feedback injection

Система human gates в bmad-ralph -- это НЕ 6 отдельных gate-типов, а 6 точек в execute loop, где может быть показан gate prompt:

1. **Execute exhaustion gate** (Emergency): `executeAttempts >= MaxIterations` -- все попытки execute исчерпаны. Options: retry (сброс счётчика + feedback), skip (SkipTask -> [x]), quit (exit code 2).

2. **Review exhaustion gate** (Emergency): `reviewCycles >= MaxReviewIterations` -- все циклы review исчерпаны. Те же options.

3. **Budget exceeded gate** (Emergency): `cumCost >= BudgetMaxUSD` -- общий бюджет превышен. Options: retry (продолжить), skip, quit.

4. **Task budget gate** (Emergency): `taskCost >= TaskBudgetMaxUSD` -- бюджет на задачу превышен. Без gates -> auto-skip.

5. **Normal gate** (Standard): после clean review, когда задача имеет `[GATE]` tag или сработал checkpoint (every N tasks). Options: approve (продолжить), retry (revert task [x]->[  ], inject feedback, continue loop), skip, quit.

6. **Distillation gate** (Standard): при сбое AutoDistill. Options: retry (1 или 5 попыток), skip, quit (non-fatal: continue anyway).

**Feedback injection mechanism**: при retry пользователь вводит текстовый feedback -> `InjectFeedback()` записывает его в sprint-tasks.md как indented строку с `> ralph:` prefix под задачей -> при следующем execute этот feedback попадает в промпт через `__TASK_CONTENT__` placeholder (вся задача с feedback lines). Также `--append-system-prompt` для system-level instructions.

### A.6. Budget Control: MetricsCollector и circuit breaker

**MetricsCollector** -- конкретный struct (не interface), accumulates per-task и per-run метрики:
- Per-task: tokens (input/output/cache/cache_creation), cost USD, turns, sessions, diff stats, findings, findings progression (hydra detection), cycle durations, gate stats, errors, latency breakdown (session/git/gate/review/distill), compactions, context fill %
- Per-run: aggregated totals, tasks completed/failed/skipped, agent finding stats, Serena sync metrics

**Cost calculation**: двойной fallback. Если Claude CLI возвращает `total_cost_usd` (>0) -- использовать как authoritative. Иначе пересчитать через pricing table (`config.ModelPricing`). Если модель не найдена в pricing -- fallback на самую дорогую модель (консервативная оценка).

**Budget circuit breaker**:
- `BudgetMaxUSD > 0` включает контроль бюджета
- Warning: `cumCost >= BudgetMaxUSD * BudgetWarnPct / 100` -- однократное предупреждение + feedback injection ("Consider wrapping up")
- Hard stop: `cumCost >= BudgetMaxUSD` -- если gates enabled -> emergency gate (skip/retry/quit); если нет gates -> hard error
- Task-level: `TaskBudgetMaxUSD > 0` -> аналогичный circuit breaker на уровне одной задачи

**MetricsCollector.Finish()**: при orphaned task (error path, StartTask без FinishTask) -- auto-finish с status="error", чтобы не потерять данные.

### A.7. Stuck Detection: consecutiveNoCommit + Jaccard

**consecutiveNoCommit** -- cross-task счётчик (не сбрасывается между задачами, только при успешном commit):
- Increment: HEAD до == HEAD после session.Execute (Claude не сделал commit)
- Reset: HEAD изменился (commit обнаружен)
- Threshold: `StuckThreshold` (0 = отключено)
- При trigger: inject feedback "No commit in last N attempts. Consider a different approach." + log warning
- НЕ терминирует loop -- только информирует Claude через feedback

**SimilarityDetector** (Jaccard на скользящем окне):
- Что отслеживается: `DiffStats.Packages` -- список пакетов, затронутых каждым diff
- Алгоритм: push snapshot -> sliding window (FIFO, размер `SimilarityWindow`) -> average pairwise Jaccard across ALL pairs
- "warn" level (`avg > SimilarityWarn`): inject feedback "Recent changes are very similar. Try a fundamentally different approach."
- "hard" level (`avg > SimilarityHard`): emergency gate (quit -> error, skip/retry -> continue)
- Цель: предотвратить зацикливание, когда Claude раз за разом трогает одни и те же файлы

### A.8. Crash Recovery: три механизма

**1. RecoverDirtyState** (`runner/git.go`):
- При startup execute loop: `Git.HealthCheck()` -> если `ErrDirtyTree` -> `Git.RestoreClean()` (git restore)
- Если `ErrDetachedHead` или `ErrMergeInProgress` -> abort (не восстановимо автоматически)
- Покрывает: crash во время write (до commit), unclean shutdown

**2. RecoverDistillation** (`runner/knowledge_state.go`):
- Проверяет `.ralph/distill-intent.json` -- WAL-подобный intent file
- Phase="backup": rollback (delete .pending files, delete intent)
- Phase="write" или "commit": complete (rename .pending -> target, delete intent)
- Покрывает: crash во время distillation pipeline

**3. ResumeExtraction** (`runner/runner.go`):
- Перед retry после failed execute: `claude --resume <sessionID> -p "Extract failure insights..."`
- Захватывает WIP из прерванной сессии в LEARNINGS.md
- Покрывает: прерванная Claude-сессия (не crash ralph, а timeout или exit error Claude)

### A.9. Plan v2: двухфазная архитектура (спроектирована, не реализована)

**Текущее состояние** (`plan/plan.go`): однофазный pipeline. Generate -> Review -> Retry loop. Claude получает входные документы (requirements, architecture, etc.) и генерирует sprint-tasks.md. Review-сессия проверяет atomicity, file-count bundles, GATE density. При issues -> retry с feedback injection. Max retries -> auto-accept.

**Спроектированная v2** (docs/architecture-plan-improvement.md, docs/prd-plan-improvement.md):
- **Phase 1 (Breadth)**: Claude генерирует epic_plan.md -- YAML frontmatter (DAG эпиков, shared files) + Markdown body
- **Phase 2 (Depth)**: Worker pool (sync.WaitGroup + channels) запускает параллельные Claude-сессии per-epic
- Topo sort: Kahn's algorithm (~30 строк) -> волновой порядок (эпики без зависимостей = одна волна)
- Go-валидатор epic_plan.md: coverage 100%, детерминированный
- `ralph run --epics`: волновой порядок, задачи последовательно (параллельный run = Growth feature, требует git worktree isolation)
- Режимы: `PlanMode` = "bmad" (multi-document, roles), "single" (один doc), "auto" (> 50 FR -> двухфазный)

---

## Раздел B: Почему текущая архитектура работает

### B.1. Конкретные инженерные решения sequential pipeline

**Filesystem as state store -- правильно для данного use case:**
- sprint-tasks.md -- человекочитаемый, git-trackable, редактируемый в любом редакторе
- LEARNINGS.md -- тот же формат, версионируется в git
- review-findings.md -- временный артефакт между execute и review
- .ralph/distill-state.json -- JSON, 6 полей, тривиальная сериализация
- .ralph/distill-intent.json -- WAL для distillation, тоже JSON
- Нет concurrent access (один агент, последовательно) -> нет race conditions
- Нет миграций, нет schema, нет ORM -- `os.ReadFile` + `os.WriteFile`
- Git diff показывает каждое изменение state -- полная трассировка

Альтернатива SQLite (как у Ruflo, Overstory, AMUX) потребовала бы: новую зависимость (нарушение правила 3 deps), CGO_ENABLED=0 несовместим с mattn/go-sqlite3 (или 500K+ строк modernc.org/sqlite), sprint-tasks.md перестаёт быть source of truth. Для одного последовательного агента с 5 файлами state -- это категорический overengineering.

**Sequential pipeline eliminates coordination overhead:**
- Нет merge conflicts -- by design (один рабочий каталог)
- Нет file locking -- один writer
- Нет message passing -- нечего координировать
- Нет race conditions в MetricsCollector -- нет параллелизма
- Нет distributed state -- всё в одной директории
- Одна транзакция = один Claude session = один commit

Для solo dev с 10-30 задачами в спринте, при средней сессии 2-3 минуты, sequential = 20-90 минут. Это вполне рабочее время (фоновый процесс).

**Strict dependency graph -- конкретная ценность:**
- `config` = leaf -> можно менять config без перекомпиляции runner
- `session` не знает про gates -> можно заменить Claude CLI wrapper без касания gate logic
- `runner` зависит от session через interface -> mock в тестах
- `plan` зависит от session напрямую -> но НЕ от runner (нет циклической зависимости plan <-> runner)
- Каждый пакет тестируется изолированно: config_test, session_test, gates_test, runner_test, plan_test

### B.2. 3 зависимости: конкретное преимущество

1. **cobra** -- CLI framework. Без альтернатив: стандарт Go CLI. 0 security surface.
2. **yaml.v3** -- парсинг конфигурации. Единственная зависимость с attack surface, но: (a) config.yaml -- пользовательский файл, не внешний вход, (b) yaml.v3 -- одна из самых зрелых Go-библиотек.
3. **fatih/color** -- цветной вывод. 0 security surface, 0 side effects.

**Что это даёт конкретно:**
- `CGO_ENABLED=0 go build` работает на всех платформах (linux/darwin/windows, amd64/arm64)
- goreleaser собирает 4 бинарника за секунды, без сложных матриц зависимостей
- `go mod tidy` -- trivial, нет транзитивных конфликтов
- Binary ~10MB, не ~50MB (как у проектов с sqlite, chromedp, etc.)
- Аудит безопасности -- 3 пакета, а не 300
- Обновление зависимостей -- 3 `go get -u`, а не dependency hell

Для сравнения: Ruflo (60+ агентов) -- TypeScript monorepo с 5800+ коммитов и неизвестным количеством зависимостей. OpenCode -- 95K GitHub stars, но Bubble Tea TUI alone тянет десятки транзитивных зависимостей.

### B.3. Claude Code lock-in: осознанное решение

bmad-ralph жёстко привязан к Claude Code через:
- `--append-system-prompt` (feedback injection, knowledge delivery Channel 1)
- `--resume` (ResumeExtraction -- уникальная Claude фича, нет эквивалента в Codex/Gemini/OpenCode)
- `--output-format json` (структурированный парсинг результата: SessionID, tokens, cost)
- `--dangerously-skip-permissions` (автономный режим без подтверждений)
- Write/Read tools в промптах (Claude пишет sprint-tasks.md напрямую)
- Prompt engineering: инструкции заточены под поведение Claude (русскоязычные поля, специфичный формат findings)

Абстрагирование через AgentRuntime interface (как у Overstory с 7+ runtime) потребовало бы:
- Переписать все промпты (10+ .md файлов)
- Отказаться от --resume (knowledge extraction ломается)
- Отказаться от --append-system-prompt (двухканальная доставка ломается)
- Добавить adapter layer для каждого runtime
- Тестировать каждый adapter

ROI: отрицательный. Пока Claude Code -- единственный runtime, абстракция -- чистый overhead.

**Митигация риска**: `session.Options` уже является partial abstraction. Session package не импортирует config. Если потребуется второй runtime -- достаточно выделить `AgentRuntime` interface из `Options` + `RawResult` + `Execute`. Архитектура не блокирует, но и не тратит ресурсы на YAGNI.

### B.4. Почему knowledge lifecycle работает

Knowledge lifecycle bmad-ralph -- единственный полный цикл из 19 оркестраторов. Ближайшие конкуренты:
- Ruflo: self-learning memory (LRU + SQLite patterns) -- автоматическая кластеризация без кураторского контроля
- Gastown: Seancing -- transfer контекста, но без дистилляции
- Kilo Code: Memory Bank -- shared state, но без extraction из review

Почему работает:
1. **Budget control**: LEARNINGS.md с лимитом (`learnings_budget`, default 200 строк). Не растёт бесконечно.
2. **JIT validation**: stale entries (файл удалён) фильтруются при каждой инъекции -- не засоряют контекст
3. **Recency-first**: entries в обратном хронологическом порядке -- свежие знания важнее старых
4. **Auto-distillation**: когда budget near limit + cooldown -> Claude сжимает LEARNINGS.md -> ralph-*.md файлы с YAML frontmatter (globs для scope-based loading)
5. **Two-channel delivery**: критические правила (freq >= 10, ANCHOR) через system prompt; остальные через user prompt. System prompt обрабатывается Claude с более высоким приоритетом
6. **Crash safety**: intent file (WAL) + .pending files + 2-generation backup rotation

Ограничение: lifecycle работает ТОЛЬКО при длительном использовании на одном проекте. На коротком спринте (1-3 дня) -- overhead без отдачи (LEARNINGS.md ещё пустой, distillation не триггерится).

### B.5. Review pipeline: progressive escalation

Review -- не просто "ещё одна Claude-сессия". Это multi-cycle pipeline с progressive escalation:

1. **Cycle 1**: minimum severity = LOW, full findings budget, standard model
2. **Cycle 2**: minimum severity = MEDIUM, reduced findings budget
3. **Cycle 3+**: minimum severity = HIGH, incremental diff (only changes since last cycle), high effort level (`CLAUDE_CODE_EFFORT_LEVEL=high`), previous findings text injected as context

**Hydra detection**: если findings count не уменьшается 2+ cycles подряд -> escalate от light model к standard model. Предотвращает ситуацию "исправляем A -> ломаем B -> исправляем B -> ломаем A".

**Model routing**: `selectReviewModel()` выбирает light model (Sonnet) для маленьких diff, standard model (Opus) для больших diff, GATE задач, hydra escalation, high-effort cycles. Экономит 20-50% на review сессиях.

### B.6. Dependency injection pattern

Runner struct имеет 11 injectable полей:
```
ReviewFn, GatePromptFn, EmergencyGatePromptFn, ResumeExtractFn,
DistillFn, SerenaSyncFn, SleepFn, Knowledge, CodeIndexer, Logger, Metrics
```

Каждое поле -- function type или interface. Production wiring -- в `runner.Run()`. Tests создают Runner напрямую с mock-ами. Это даёт:
- Тесты без реального Claude, git, stdin/stdout
- Scenario-based testing через mock callbacks
- No flaky tests (no real I/O, no network)
- Coverage > 80% в runner и config

---

## Раздел C: Конкретные слабости

### C.1. Throughput bottleneck

**Проблема**: один агент, строго последовательно. При 50 задачах и средней сессии 2-3 минуты = 100-150 минут. Composio делает те же 50 задач за 10-15 минут (30 параллельных агентов).

**Конкретные цифры** (из реальных прогонов bmad-ralph):
- 45 code reviews (Epics 1-16): каждый review = 1 story, ~20-40 минут на story
- Plan generation: 48-83 задачи за один запуск
- Execute sprint: 10-30 задач за run, 20-90 минут sequential

**Почему это проблема сейчас**: пока bmad-ralph для solo dev -- sequential достаточен. Но для масштабирования на team use (несколько человек, 100+ задач) -- bottleneck критичен.

**Запланированное решение**: git worktree isolation (Growth feature). Wave-based parallel execution: задачи одной волны в параллельных worktrees, merge barrier между волнами. Целевой throughput: 3-5x (4 worktrees).

**Нерешённые проблемы для параллелизма**:
- LEARNINGS.md shared state -- concurrent write из нескольких сессий
- sprint-tasks.md -- concurrent read/write (file locking? per-task files?)
- Human gates UX -- N параллельных gate запросов одновременно
- MetricsCollector -- thread safety (нужен sync.Mutex)
- Knowledge lifecycle -- snapshot-diff ломается при параллельных writes

### C.2. Отсутствие CI integration

**Проблема**: bmad-ralph не запускает CI (тесты, линтер) после execute. Review делается отдельной Claude-сессией, которая ловит архитектурные проблемы (DRY, SRP, naming), но пропускает компиляционные ошибки и falling тесты.

**Что теряется**:
- Детерминированный feedback (CI output) vs вероятностный (LLM review)
- $0 за CI iteration vs $0.50-2 за LLM review session
- Compile errors обнаруживаются только при следующем execute (Claude читает sprint-tasks.md и видит ошибки)
- Test failures могут проскочить через review (LLM не запускает тесты)

**Запланированное решение** (Priority 10 из рекомендаций): `CIRunner` interface в `runner/ci.go`. Flow: execute -> CI -> fail? -> inject stderr + retry -> всё ещё fail? -> LLM review. Config: `ci_command`, `ci_max_retries`, `ci_timeout`. Effort: 4 дня, 0 новых deps.

### C.3. Отсутствие model routing для execute

**Проблема**: `selectReviewModel()` уже маршрутизирует light/standard модель для review. Но execute всегда использует `ModelExecute` (обычно Opus). Простые задачи (rename, config change, documentation) не требуют Opus -- Sonnet справился бы за 30-50% стоимости.

**Конкретный overhead**: при спринте из 30 задач, ~15 простых (scaffold, rename, config) -> 15 * ($0.30 Opus - $0.10 Sonnet) = $3 перерасхода на спринт. При 10 спринтах = $30. Немного в абсолютных цифрах, но 30% экономии в относительных.

**Запланированное решение** (Priority 7): расширить паттерн `selectReviewModel()` на execute. Heuristic classification по тексту задачи (keywords, file count, [GATE] tag). Auto-escalation при 2 failах на light модели. Config: `model_execute_light`, `execute_light_max_lines`. Effort: 3 дня.

### C.4. Отсутствие execute timeout

**Проблема**: нет `context.WithTimeout` на session.Execute. Зависший Claude-процесс (NTFS lock, network issue, infinite tool loop) блокирует весь run навсегда.

**Реальные последствия**: на WSL/NTFS Claude Code может зависнуть на файловых операциях. Без timeout единственный выход -- Ctrl+C (потеря MetricsCollector state, потеря LEARNINGS.md writes, dirty git state).

**Запланированное решение** (Priority 9): `ExecuteTimeout` в config (секунды, 0 = без лимита). `context.WithTimeout` в runner execute loop. Effort: 1 день, ~15 LOC.

### C.5. Pre-flight check ограничения

`PreFlightCheck()` (Story 9.7) пропускает задачи, если commit с `[task:<hash>]` уже найден и нет findings. Но:
- Работает только с commit hash в message -- если commit message другого формата, pre-flight не работает
- Не проверяет, что commit действительно решает задачу (только наличие commit)
- Нет обратного пути: если pre-flight ошибочно skip-нул задачу, нет способа re-run кроме ручного edit sprint-tasks.md

### C.6. Serena dependency

Serena MCP (code indexer) detection и memory sync -- опциональная фича, но:
- Код проверки (`DetectSerena`, `runSerenaSync`) занимает значительную часть execute loop
- При отсутствии Serena -- dead code paths при каждом run
- SerenaSyncFn -- nullable, каждый вызов требует nil check + CodeIndexer.Available check

---

_Отчёт подготовлен на основе чтения ~3000 строк production кода, ~1500 строк исследовательских документов, и CLAUDE.md._
