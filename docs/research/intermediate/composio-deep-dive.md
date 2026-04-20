# ComposioHQ Agent Orchestrator: Deep Dive

_Дата: 2026-03-10. Источник данных: WebSearch snippets + docs/research/multi-agent-orchestrators-comparison-2026-03.md._

---

## 1. Обзор и позиционирование

ComposioHQ Agent Orchestrator --- open-source флотовый оркестратор для параллельных
coding-агентов. Разработан в Composio (Series A, $29M) Prateek Karnal.
Репозиторий: [github.com/ComposioHQ/agent-orchestrator](https://github.com/ComposioHQ/agent-orchestrator).

Ключевой тезис проекта: узкое место современной AI-разработки --- не "может ли AI
писать код", а "как координировать множество агентов параллельно без хаоса".
Agent Orchestrator переводит индустрию от stateless ReAct-циклов
("Reason + Act") к stateful agentic workflows --- структурированным,
верифицируемым системам, где AI-агенты трактуются как надёжные программные модули.

**Масштаб кодовой базы:**
- 40 000 строк TypeScript
- 17 плагинов
- 3 288 тестов
- 8 plugin slots (все заменяемые)

---

## 2. Архитектура: Planner + Executor

### 2.1. Двухслойная модель

В основе архитектуры --- разделение Planner и Executor:

| Слой | Ответственность |
|------|----------------|
| **Planner** | Декомпозиция высокоуровневых задач на параллелизуемые sub-tasks. Читает кодовую базу, анализирует backlog, определяет зависимости между задачами |
| **Executor** | Взаимодействие с инструментами (tool calls), API, runtime. Изолирует implementation-логику от планирования |

Разделение решает три проблемы классических ReAct-циклов:
1. **Context overload** --- Planner оперирует высокоуровневыми абстракциями, не тонет в деталях API
2. **Tool selection noise** --- Executor получает только релевантные tool definitions для текущей задачи (dynamic tool routing)
3. **State fragmentation** --- структурированная state machine вместо "messy chat histories"

Dynamic tool routing --- критически важная оптимизация: при 100+ доступных API
модель получает определения только для инструментов, релевантных текущему шагу.
Это снижает "шум" и предотвращает hallucination параметров.

### 2.2. Plugin-архитектура

Все абстракции заменяемы. Каждый плагин реализует один TypeScript interface и
экспортирует `PluginModule`. 8 слотов:

| Slot | Default | Альтернативы |
|------|---------|-------------|
| **Runtime** | tmux | Docker, Kubernetes, SSH, cloud VM |
| **Agent** | claude-code | Codex, Aider, custom assistants |
| **Workspace** | worktree | (расширяемый) |
| **Tracker** | github | Linear, Jira, Asana, custom |
| **SCM** | github | (расширяемый) |
| **Notifier** | desktop | Slack, Composio, webhook |
| **Terminal** | iterm2 | (расширяемый) |
| **Lifecycle** | default | (расширяемый) |

Runtime-agnostic подход: Claude Code, Codex и Aider поддерживаются out of the box.
Tracker-agnostic: GitHub, Linear --- через plugin interface.

### 2.3. YAML-конфигурация

Конфигурация через `agent-orchestrator.yaml`:

```yaml
dataDir: ~/.agent-orchestrator    # метаданные сессий
worktreeDir: ~/.worktrees          # изолированные рабочие области
port: 3000                         # dashboard
projects:
  my-app:
    repo: owner/my-app
    path: ~/my-app
    defaultBranch: main
```

Автодетекция: язык, пакетный менеджер, SCM-платформа, default branch.
Wizard при первом запуске запрашивает data directory, worktree directory, порт.

---

## 3. Git Worktrees: 30 агентов / 40 worktrees

### 3.1. Модель изоляции

Каждый агент получает:
- Собственный **git worktree** (разделяют .git/ object store с основным репо --- lightweight)
- Собственную **ветку**
- Собственный **PR**

Worktrees --- стандарт де-факто для изоляции параллельных coding-агентов в 2026
(7 из 11 fleet orchestrators используют этот паттерн). Composio был одним из
первых, кто формализовал этот подход.

### 3.2. Масштаб

- До 30 конкурентных агентов
- До 40 worktrees (пул больше числа агентов --- переиспользование, hot standby)
- Dashboard показывает 35 сессий одновременно в разных фазах

### 3.3. Жизненный цикл worktree

1. Planner декомпозирует задачу на sub-tasks
2. Для каждого sub-task создаётся worktree + branch
3. Агент спаунится в worktree (tmux сессия)
4. Агент работает, коммитит, пушит
5. Создаётся PR
6. CI запускается
7. При CI failure --- worktree не удаляется, агент получает feedback
8. После merge --- worktree освобождается

---

## 4. CI Failure Injection Loop

### 4.1. Механизм

Это одна из ключевых инноваций Composio. Когда CI падает:

1. Orchestrator перехватывает GitHub CI event
2. Failure log инжектируется в сессию агента, который создал PR
3. Агент читает CI-логи, диагностирует проблему (type errors, lint failures, test regressions)
4. Агент пушит fix
5. CI перезапускается
6. Цикл повторяется до успеха или исчерпания retry count

### 4.2. Конфигурация реакций

```yaml
reactions:
  ci-failed:
    auto: true
    action: send-to-agent
    retryCount: 3
  changes-requested:
    auto: true
    action: send-to-agent
```

### 4.3. Статистика

Во время собственной разработки Agent Orchestrator:
- **41 CI failure** across 9 branches
- Все 41 были **self-corrected** агентами
- Общий **CI success rate: 84.6%**
- Один dashboard redesign прошёл через **12 CI failure->fix циклов** подряд

### 4.4. Correction Loops (обобщение)

CI injection --- частный случай более общего паттерна Correction Loops.
При любом tool call failure (404, 500, timeout) оркестратор запускает
специфическую recovery-логику, не теряя прогресс всей "миссии".
Resume-on-Failure --- структурированное восстановление вместо перезапуска.

### 4.5. Сравнение с bmad-ralph

| Аспект | Composio | bmad-ralph |
|--------|----------|------------|
| CI auto-fix | Автоматический injection loop | Нет (manual) |
| Retry механизм | Configurable retryCount per reaction | consecutiveNoCommit detection + feedback injection |
| Feedback источник | CI logs, review comments | Human text, LLM review findings |
| Recovery | Structured Correction Loops | Similarity detection (Jaccard) + emergency gate |

bmad-ralph не имеет CI injection, но имеет аналог --- stuck detection
(`consecutiveNoCommit`) с автоматической feedback injection. Принципиальная
разница: Composio работает с машинным feedback (CI logs), bmad-ralph ---
с человеческим и LLM-review feedback.

---

## 5. Dashboard

### 5.1. Назначение

Dashboard открывается на `http://localhost:3000` и показывает все активные сессии.
Не просто пассивное отображение данных --- оркестратор сам является AI-агентом,
который интерпретирует состояние системы.

### 5.2. Kanban-подобные lanes

Сессии отображаются в 4 lanes:

| Lane | Значение |
|------|---------|
| **Working** | Агенты активно пишут код |
| **Pending** | Ожидание CI или другой валидации |
| **Review** | PR submitted, ожидание review feedback |
| **Merge** | Approved, готов к merge |

### 5.3. Интеллектуальная аналитика

Dashboard не просто показывает данные --- он принимает решения:
- Какой PR блокирует другие задачи
- Какой CI failure --- flaky test (а не реальная ошибка)
- Какой review comment действительно важен
- Агент предлагает **decisions**, а не raw data

### 5.4. Сравнение с bmad-ralph

bmad-ralph не имеет dashboard. Весь UI --- CLI (approve/reject/edit через
stdin). Это conscious design decision: минимализм, zero frontend deps.
Метрики доступны через `MetricsCollector` (Go structs), но без визуализации.

---

## 6. Review Comments Routing

### 6.1. Механизм

Когда reviewer оставляет комментарий на PR:

1. GitHub webhook доставляет event
2. Orchestrator определяет, какой агент создал этот PR
3. Комментарий с контекстом роутится в правильную agent session
4. Агент читает комментарий, вносит изменения, пушит fix
5. Reviewer получает обновлённый diff

### 6.2. Reactions-архитектура

Reactions --- система автоматических ответов на GitHub events:

| Event | Action |
|-------|--------|
| `ci-failed` | Forward CI logs к агенту |
| `changes-requested` | Forward review comments к агенту |
| `approved` | Notification: PR ready to merge |
| `merged` | Cleanup worktree |

### 6.3. Human-in-the-loop

Человек вовлекается только когда нужно **judgment call**.
Notifier (desktop/Slack/webhook) пингует, когда:
- Agент не может самостоятельно разрешить проблему
- Нужен design decision
- PR требует human review

### 6.4. Сравнение с bmad-ralph

bmad-ralph имеет более глубокий human-in-the-loop: **per-task gate** (approve/reject/edit)
с текстовым feedback, который инжектируется через `--append-system-prompt`.
Composio фокусируется на PR-level review, bmad-ralph --- на task-level gates.

---

## 7. State Machine агентов

### 7.1. Stateful vs Stateless

Ключевое отличие от ReAct loops: Agent Orchestrator поддерживает
**структурированную state machine** вместо stateless циклов.

Преимущества:
- **Resume-on-Failure:** при crash восстановление из последнего известного состояния
- **Audit trail:** каждый decision point логируется
- **Debugging:** структурированная история вместо chat history dump

### 7.2. Состояния агента

```
Created → Spawning → Working → [CI Check] → Review → Merge → Done
                        ↑          |              |
                        |     CI Failed           |
                        |    (injection)    Changes Requested
                        └─────────────────────────┘
```

Основные переходы:
- `Created` -> `Spawning`: worktree allocation, branch creation
- `Spawning` -> `Working`: agent session started in tmux
- `Working` -> CI Check: PR created, CI triggered
- CI Failed -> `Working`: CI logs injected, agent fixes
- CI Pass -> `Review`: awaiting human/bot review
- Changes Requested -> `Working`: review comments injected
- Approved -> `Merge` -> `Done`: worktree cleanup

### 7.3. Structured Error Handling

При tool call failure (500, 404, timeout) state machine переходит в
recovery branch, а не крашится. Correction Loop --- попытка recovery
без потери прогресса всей задачи.

### 7.4. Сравнение с bmad-ralph

bmad-ralph не использует формальную state machine. Состояние хранится
в файловой системе (YAML + Markdown): `sprint-status.yaml`, `sprint-tasks.md`,
`LEARNINGS.md`. Переходы --- implicit, через наличие/отсутствие файлов
и значения полей в YAML. Это проще, но менее формализовано.

| Аспект | Composio | bmad-ralph |
|--------|----------|------------|
| State model | Explicit state machine | Implicit (filesystem) |
| Persistence | In-memory + plugin | YAML + Markdown files |
| Recovery | Structured Correction Loops | Stuck detection + emergency gate |
| Audit | Decision point logging | Git history + LEARNINGS.md |

---

## 8. История создания: "Built Itself in 8 Days"

### 8.1. Предыстория

Prateek Karnal начал с прагматичной потребности: запускать 20+ AI-агентов
параллельно из домашнего каталога. Первая версия --- ~2 500 строк **bash-скриптов**,
управляющих tmux-сессиями и git worktrees.

Начальный workflow:
1. Bash-скрипт создаёт tmux session + worktree для каждого агента
2. Claude Code запускается в каждой сессии
3. Скрипт переключает пользователя между сессиями
4. Ручной мониторинг через tab switching

Уже на этом этапе продуктивность выросла: **13 PR за один день** с ручным
переключением между сессиями.

### 8.2. Bootstrapping

Ключевой момент: Prateek направил собственных агентов на переписывание
bash-скриптов в TypeScript. Агенты использовали Claude Code sessions
для миграции с bash-прототипа на полноценную платформу.

Процесс:
1. Hacky bash orchestrator (v0)
2. Агенты планируют работу через тот же orchestrator
3. 30 конкурентных агентов пишут Agent Orchestrator (v1)
4. ~3 дня фокусированной работы, растянутых на 8 дней

### 8.3. Результат

- 40 000 строк TypeScript (с 2 500 строк bash)
- 17 плагинов
- 3 288 тестов
- Каждый коммит имеет **git trailer**, идентифицирующий AI-модель автора
- 41 CI failure --- все self-corrected

### 8.4. Self-Improvement Loop

После open-source релиза система продолжает улучшать себя:
- Логирует performance (какие задачи успешны с первой попытки)
- Отслеживает session outcomes
- Запускает retrospectives
- Определяет, какие промпты дают лучший код
- Различает flaky tests от реальных CI failures
- Адаптирует guardrails на основе паттернов ошибок

Цикл: agents build features -> orchestrator observes -> adjusts management ->
agents build better features.

### 8.5. Сравнение с bmad-ralph

| Аспект | Composio | bmad-ralph |
|--------|----------|------------|
| Кодовая база | 40K LoC TypeScript | ~8K LoC Go |
| Разработка | 8 дней (30 агентов) | ~3 месяца (1 агент + human) |
| Тесты | 3 288 | ~500+ |
| Self-improvement | Автоматический (metrics + retro) | Ручной (knowledge extraction protocol) |
| Bootstrap | Agents wrote the orchestrator | Human wrote the orchestrator + human gates |

Фундаментальное отличие: Composio оптимизирует **throughput** (больше PR за день),
bmad-ralph оптимизирует **кумулятивное качество** (каждая сессия лучше предыдущей
благодаря 142+ паттернам из code reviews).

---

## 9. Use Cases и Feedback

### 9.1. Целевые сценарии

| Сценарий | Почему Composio |
|----------|----------------|
| **50+ issues за ночь** | 30 параллельных агентов, автономные PR |
| **Массовый рефакторинг** | Worktree isolation, CI auto-fix |
| **Feature decomposition** | Planner декомпозирует epic на tasks |
| **Dependency updates** | Параллелизуемые, изолированные задачи |
| **Test coverage expansion** | Независимые файлы = идеально для параллелизма |
| **Documentation generation** | Low-risk, high-parallelism |

### 9.2. Hacker News (Show HN)

Проект был представлен как "Show HN: Agent Orchestrator -- Built using the
agents it orchestrates" ([HN thread](https://news.ycombinator.com/item?id=47219229)).

Ключевые темы дискуссии:
- Скептицизм по поводу "built itself" narrative (agentы писали код, но human делал architecture decisions)
- Вопросы о стоимости 30 параллельных агентов ($50-200/час на API costs)
- Интерес к plugin-архитектуре и runtime-agnosticism
- Сравнение с Gastown (Steve Yegge) и Multiclaude (Dan Lorenc)

### 9.3. Когда Composio НЕ подходит

- **Команды <10 инженеров:** coordination overhead съедает выгоду (по оценке Addy Osmani)
- **Последовательные задачи с зависимостями:** параллелизм не даёт выигрыша
- **Strict quality requirements:** нет human gates per task, нет knowledge lifecycle
- **Бюджетные ограничения:** $50-200/час vs $5-50/sprint (bmad-ralph)
- **Windows/WSL:** tmux-based runtime не работает нативно на Windows

### 9.4. Community и Open Source

Проект ищет контрибьюторов по направлениям:
- Новые плагины (agent runtimes, trackers, notifiers)
- Docker/K8s runtime
- Reconciler для автоматического обнаружения конфликтов
- Улучшенные escalation rules

---

## 10. Сравнение с bmad-ralph

### 10.1. Архитектурная оппозиция

| Измерение | Composio | bmad-ralph |
|-----------|----------|------------|
| **Парадигма** | Fleet orchestrator | Sequential pipeline |
| **Язык** | TypeScript | Go |
| **Параллельность** | 30 агентов | 1 агент (seq) |
| **Git isolation** | Worktree per agent | Один рабочий каталог |
| **Human gates** | PR review (post-factum) | Per-task G1-G6 (pre/post) |
| **Knowledge** | Нет lifecycle (stateless) | Extract -> Distill -> Inject (142+ rules) |
| **CI integration** | Auto-fix injection loop | Нет |
| **Review** | Auto-route comments | LLM review + human feedback |
| **Cost** | $50-200/час | $5-50/sprint |
| **Dashboard** | Web UI (localhost:3000) | CLI only |
| **Dependencies** | npm ecosystem (heavy) | 3 Go deps (minimal) |
| **State** | Explicit state machine | Filesystem (YAML + MD) |
| **Maturity** | Beta (2026-02) | Production (2025-12) |

### 10.2. Что Composio делает лучше

1. **Throughput:** 30 PR/день vs 3-5 PR/день
2. **CI feedback loop:** автоматический, zero human intervention
3. **Plugin extensibility:** 8 заменяемых слотов vs monolithic pipeline
4. **Dashboard:** visual monitoring vs CLI-only
5. **Runtime-agnostic:** Claude/Codex/Aider vs Claude-only
6. **Auto-scaling:** до 40 worktrees vs 1 workspace

### 10.3. Что bmad-ralph делает лучше

1. **Knowledge lifecycle:** 142+ кураторских паттерна, budgeted distillation --- нет аналога
2. **Per-task human gates:** approve/reject/edit с feedback injection на каждой задаче
3. **Cost predictability:** один агент = предсказуемые затраты, budget circuit breaker (80%/100%)
4. **Simplicity:** 3 зависимости, zero merge conflicts by design
5. **SDLC integration:** BMad Method (PO, Architect, Dev roles), epics/stories/tasks
6. **Similarity detection:** Jaccard-based зацикливание detection --- уникальная feature
7. **Structured prompt engineering:** двухэтапная template assembly с template injection protection

### 10.4. Complementary, не конкуренты

Composio и bmad-ralph решают **разные проблемы:**

- Composio: "Как сделать 50 задач за ночь?" (throughput)
- bmad-ralph: "Как сделать каждую следующую задачу лучше предыдущей?" (quality accumulation)

Теоретическая интеграция: bmad-ralph knowledge lifecycle мог бы работать
как plugin для Composio --- каждый агент получает scoped rules из `.claude/rules/`,
а после merge запускается knowledge extraction. Но это требует human-in-the-loop
на этапе distillation, что противоречит fully-autonomous модели Composio.

---

## 11. Альтернативные Fleet Orchestrators

### 11.1. Прямые конкуренты

| Система | Язык | Параллельность | Ключевое отличие от Composio |
|---------|------|---------------|------------------------------|
| **Gastown** (Steve Yegge) | Go | 20-30 | Seancing (knowledge transfer), Beads (crash recovery), $100+/час |
| **Conductor** (Melty Labs) | Swift | 5-10 | Mac-native UI, простота, бесплатный, нет task decomposition |
| **Code-Conductor** | Bash | N/A | GitHub-native (Issues = tasks), zero deps, нет quality gates |
| **Ruflo** | TypeScript | 60+ | 215 MCP tools, Hive Mind, BFT consensus, extreme complexity |
| **Multiclaude** (Dan Lorenc) | N/A | 5-15 | "Brownian ratchet" --- CI = единственный gate, хаос допустим |
| **ccswarm** | Rust | N/A | Master + специализированные пулы, self-reflection |

### 11.2. Runtime-Agnostic альтернативы

| Система | Runtimes | Ключевое отличие |
|---------|----------|-----------------|
| **Overstory** | 7+ (Claude, Pi, OpenCode, Codex, Gemini, Sapling, Copilot) | SQLite WAL mail, 4-tier conflict resolution |
| **Ralph TUI** | 4+ (Claude, OpenCode, Factory Droid, Gemini) | Agent adapters, AI-powered conflict resolution |

### 11.3. Phased Parallel (ближе к bmad-ralph v2)

| Система | Фазы | Ключевое отличие |
|---------|------|-----------------|
| **Goosetown** (Block) | Research -> Build -> Review | Town Wall (append-only log), subagent isolation |
| **OMC Pipeline** | Configurable pipeline | 5 режимов (Autopilot/Ultrapilot/Swarm/Pipeline/Ecomode) |

### 11.4. Meta-Orchestrators (dashboard-first)

| Система | Фокус | Ключевое отличие |
|---------|-------|-----------------|
| **AMUX** | TUI multiplexer | Kanban в SQLite, headless API, десятки сессий |
| **AI Maestro** | Multi-machine mesh | 80+ агентов across machines, AMP protocol |
| **Claude Squad** | tmux multiplexer | Популярный, простой, параллельные Claude Code сессии |

### 11.5. Тренд конвергенции (2026)

Различия между fleet orchestrators размываются:
- Fleet orchestrators добавляют quality gates (Composio CI auto-fix)
- Sequential pipelines добавляют параллелизм (bmad-ralph v2 wave execution)
- Все движутся к git worktree isolation как стандарту
- Runtime-agnosticism становится ожиданием, не feature

По оценке Addy Osmani (O'Reilly):
> "Start with Claude Squad or Conductor on well-scoped, parallelizable tasks.
> If your team is under 10 engineers, the coordination overhead will eat you alive."

---

## 12. Ограничения и критика Composio

### 12.1. Архитектурные ограничения

1. **Нет knowledge system:** stateless между sessions. Каждый агент начинает "с нуля"
   (если не считать CLAUDE.md в репо). Нет extract -> distill -> inject цикла.
2. **Нет per-task human gates:** review --- на уровне PR (post-factum), не на уровне
   задачи (pre-commit). Ошибки обнаруживаются позже.
3. **Context duplication:** 30 агентов x базовый контекст = O(N) cost на context loading.
4. **Conflict potential:** несмотря на worktree isolation, merge conflicts между
   ветками 30 агентов --- O(N^2) worst case.

### 12.2. Операционные ограничения

5. **Стоимость:** $50-200/час (30 agents x Claude API). Для сравнения: Gastown
   сообщает $100+/час, bmad-ralph --- $5-50/sprint.
6. **tmux dependency:** не работает нативно на Windows. WSL возможен, но не тестирован.
7. **Complexity:** 40K LoC, 17 plugins, 8 slot types --- высокий порог входа.
8. **Beta maturity:** open-source с февраля 2026, production-hardened только для
   внутренних нужд Composio.

### 12.3. Фундаментальная проблема fleet-подхода

Google Research показывает: multi-agent systems degrade на задачах с
последовательными зависимостями. Параллелизм эффективен только для
**независимых** задач. Composio Planner пытается декомпозировать на
независимые sub-tasks, но не все задачи поддаются такой декомпозиции.

Compounding error rate: при 30 агентах без human gates каждый агент может
внести subtle bug, который не ловится CI. 30 PR с subtle bugs = tech debt
amplification. bmad-ralph решает это через per-task review + knowledge
extraction, но жертвует throughput.

---

## 13. Заключение

ComposioHQ Agent Orchestrator --- наиболее зрелый и feature-complete fleet
orchestrator в экосистеме 2026. Plugin-архитектура, CI auto-fix, dashboard,
review routing, state machine --- всё это production-grade.

Однако для проектов, где важно **кумулятивное качество** (каждая сессия лучше
предыдущей), Composio не предоставляет инструментов. Нет knowledge lifecycle,
нет per-task human gates, нет budget control.

**Для bmad-ralph стратегически ценны:**
1. **CI failure injection** (низкая сложность, высокая ценность --- заимствовать)
2. **Git worktree isolation** (средняя сложность --- уже в roadmap bmad-ralph v2)
3. **Reactions-архитектура** (event-driven responses --- идея для будущих gates)

**Не стоит заимствовать:**
- 30 параллельных агентов (complexity overhead для solo dev)
- Dashboard (bmad-ralph CLI-first by design)
- Plugin-архитектуру (3 deps > 17 plugins для данного масштаба проекта)

---

## Источники

- [ComposioHQ Agent Orchestrator --- GitHub](https://github.com/ComposioHQ/agent-orchestrator)
- [Open-Sourcing Agent Orchestrator --- pkarnal.com](https://pkarnal.com/blog/open-sourcing-agent-orchestrator)
- [The Self-Improving AI System That Built Itself --- Composio Blog](https://composio.dev/blog/the-self-improving-ai-system-that-built-itself)
- [Running 20 AI Agents in Parallel --- pkarnal.com](https://pkarnal.com/blog/parallel-ai-agents)
- [Show HN: Agent Orchestrator --- Hacker News](https://news.ycombinator.com/item?id=47219229)
- [Composio Open Sources Agent Orchestrator --- MarkTechPost](https://www.marktechpost.com/2026/02/23/composio-open-sources-agent-orchestrator-to-help-ai-developers-build-scalable-multi-agent-workflows-beyond-the-traditional-react-loops/)
- [Composio Agent Orchestrator --- i10x.ai](https://i10x.ai/news/composio-agent-orchestrator-ai-frameworks)
- [Composio Agent Orchestrator --- aidevsignals.com](https://www.aidevsignals.com/p/composio-open-sources-agent-orchestrator-for-agentic-ai)
- [Agent Orchestrator SETUP.md --- GitHub](https://github.com/ComposioHQ/agent-orchestrator/blob/main/SETUP.md)
- [Conductors to Orchestrators --- O'Reilly / Addy Osmani](https://www.oreilly.com/radar/conductors-to-orchestrators-the-future-of-agentic-coding/)
- [Rise of Coding Agent Orchestrators --- Aviator Blog](https://www.aviator.co/blog/the-rise-of-coding-agent-orchestrators/)
- [Multi-agent orchestration for Claude Code --- Shipyard](https://shipyard.build/blog/claude-code-multi-agent/)
- [GasTown and Two Kinds of Multi-Agent --- paddo.dev](https://paddo.dev/blog/gastown-two-kinds-of-multi-agent/)
- [Gas Town's Agent Patterns --- Maggie Appleton](https://maggieappleton.com/gastown)
- [Awesome Agent Orchestrators --- GitHub](https://github.com/andyrewlee/awesome-agent-orchestrators)
