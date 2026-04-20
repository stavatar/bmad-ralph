# Итоговый архитектурный анализ bmad-ralph (Часть 1)

_Дата: 2026-03-10. Финальный отчёт по результатам deep research (3 агента, 11 промежуточных документов, 40+ инструментов, 50+ академических и индустриальных источников)._

---

## Часть I: Ландшафт — что произошло в мире AI-кодинга

### Год оркестрации

Вот смотри, что произошло за 2025-2026: узкое место в AI-кодинге сместилось. Раньше все спрашивали "может ли AI писать код?". Теперь ответ однозначный — может. Новый вопрос: "как запустить несколько AI-агентов параллельно, чтобы они не мешали друг другу?".

Это породило целую экосистему инструментов. Мы проанализировали 40+ из них — от минималистичных CLI-обёрток с 4 инструментами до монстров с 60+ агентами и протоколами консенсуса, как у распределённых баз данных. Картина получилась очень показательная.

### От 19 к 40+: взрыв экосистемы

В первой волне исследования мы покрыли 19 оркестраторов. Но экосистема растёт быстрее, чем мы успеваем документировать. Вторая волна добавила ещё 22 инструмента — от Claude Squad и Agent Farm до Google Antigravity и Memorix. Общая картина: 40+ инструментов в экосистеме AI-кодинга на март 2026.

Все инструменты можно разбить на семь классов:

**Fleet Orchestrators** — это Composio, Gastown, Conductor, Code-Conductor, Ruflo, Multiclaude, ccswarm. Основная идея: запустить 10-60 агентов параллельно, каждый в своём git worktree, пусть пишут код одновременно. Composio гоняет 30 агентов в 40 worktrees. Ruflo — 60+ агентов с 5 протоколами консенсуса. Gastown — детище Стива Йегге (40+ лет в Amazon/Google) — 20-30 параллельных Claude Code.

**Runtime-Agnostic** — Overstory, Ralph TUI, MCO. Суть: не привязываться к одному AI-агенту. Overstory через интерфейс AgentRuntime подключает 7+ разных бэкендов — Claude Code, Pi, OpenCode, Codex, Gemini CLI. MCO (Multi-CLI Orchestrator) идёт дальше — отправляет одну задачу параллельно Claude, Codex и Gemini, агрегирует результаты для cross-model consensus. Звучит красиво, но за этой гибкостью стоят десятки адаптеров и потеря глубокой интеграции с каждым конкретным рантаймом.

**Native Multi-Agent** — Claude Code Agent Teams, Goosetown, Oh My Claude Code, Agent Farm, Agentrooms, Symphony of One. Надстройки для конкретного рантайма. Agent Teams от самого Anthropic — peer-to-peer, агенты общаются напрямую через team_message(). Goosetown от Block (Square) — три фазы: research, build, review. Agent Farm — lock-based координация 20+ параллельных Claude Code агентов для "sweep" паттернов (массовое применение правил ко всем файлам). Agentrooms — координация через @mentions (агенты общаются текстовыми упоминаниями). Symphony of One — MCP-сервер, через который Claude-инстансы координируются без CLI-обёрток.

**Meta-Orchestrators / Dashboards** — AMUX, AI Maestro, OpenClaw, Kilo Code, Claude Squad, Google Antigravity. UI и координация поверх агентов. AMUX — TUI с kanban-доской в SQLite. AI Maestro — mesh из 80+ агентов на нескольких машинах. Claude Squad — Go-based TUI-менеджер множественных терминальных агентов с worktree isolation, ближайший конкурент AMUX, но проще и популярнее. Antigravity (Google) — agent-first IDE с Mission Control, multi-model из коробки (Gemini + Claude + GPT).

**Agent Runtimes** — OpenCode, Pi, Qwen Code. Не оркестраторы, а платформы, на которых оркестраторы строятся. OpenCode — 95K GitHub stars, 75+ LLM-провайдеров, Go CLI с Bubble Tea TUI, SQLite persistence, LSP integration. Pi — радикальный минимализм: 4 инструмента, менее 1000 токенов system prompt. Qwen Code — open-source альтернатива Claude Code с MoE моделью (80B total, 3B active), 1000 бесплатных запросов/день.

**Spec-Driven / Specialized** — Augment Intent, Zencoder Zenflow, Maestro Gemini, Roo Code. Инструменты с сильной методологической позицией. Intent координирует агентов через shared living specification (spec обновляется по мере выполнения). Zenflow — spec-driven development с cross-model verification (Claude критикует код, написанный GPT). Maestro Gemini — 12 subagents под TechLead orchestrator, 4-phase workflow (Design -> Plan -> Execute -> Complete). Roo Code — role-based modes с tool access control per mode (review agent не может редактировать файлы).

**Knowledge / Memory** — Memorix, Grov, SuperClaude. Инструменты, фокусирующиеся на persistent knowledge. Memorix — cross-agent memory через MCP, работающая across 10 IDE. Grov — shared reasoning memory (не просто факты, а цепочки рассуждений). SuperClaude — мета-фреймворк через behavioral instruction injection, ближе к нашей knowledge system, но без lifecycle.

bmad-ralph ортогонален большинству этих систем. Ближайшие по духу — OMC Pipeline mode (последовательные фазы), Goosetown (phased: research -> build -> review) и Maestro Gemini (4-phase workflow). Но ни один из них не имеет полного knowledge lifecycle и per-task human gates с feedback injection.

### Pi: философия минимализма, которая работает

Отдельного разговора заслуживает Pi (pi-mono) — минималистичный terminal coding agent от Mario Zechner. 22K+ stars, 143 контрибьютора, MIT license. Pi стал движком OpenClaw (145K+ stars за неделю), доказав что минимализм масштабируется.

#### Кто такой Mario Zechner

41-летний разработчик из Граца, Австрия. Создал libGDX — кроссплатформенный Java game framework (23K+ stars), один из самых популярных в мире. Написал книгу "Beginning Android Games" — стандартный учебник по Android game dev. Работал над RoboVM (компилятор Java -> native для iOS). В 2025 году, разочаровавшись в Claude Code ("frustrated by constant changes to Claude Code's toolset and system prompts disrupting his workflows"), создал Pi.

Zechner — domain expert, не AI researcher. Его подход прагматичный: "Agents are really only effective in the hands of domain experts who can verify outputs". Скептицизм к AI hype при активном использовании инструментов. И вот этот самокритичный контрпункт:

> "Nobody knows yet how to do this properly. We are all just throwing shit at the wall, declaring victory, while secretly crying."

Это не hubris минималиста — это осознанный скептицизм.

#### Четыре инструмента и тысяча токенов

Ядро Pi: read, write, edit, bash. System prompt менее 1000 токенов — на порядок меньше Claude Code (~10000 токенов). Вот полный system prompt Pi:

> "You are Pi, a coding assistant. You help users write, debug, and understand code. You have access to these tools: read (files/images), write (create/overwrite), edit (surgical text replacement), bash (shell commands). Work directly in the user's project. Read files to understand context before making changes."

Сравни с Claude Code, где system prompt — это простыня на 10 тысяч токенов с десятком инструментов, описаниями поведения, ограничениями безопасности и примерами. Pi говорит: "Ты кодинг-ассистент. Вот 4 инструмента. Работай." И этого достаточно.

#### Почему это работает

Аргументация Zechner стоит на трёх тезисах:

1. **RL-training hypothesis**: все frontier-модели прошли RL-обучение на задачах coding agent и "inherently understand what a coding agent is" без verbose system prompt. Модель уже знает, что такое coding agent — 10000 токенов промпта добавляют overhead без added capability. Это как объяснять взрослому программисту, что такое переменная — он это знает.

2. **Bash subsumes tools**: если нужен ripgrep — `rg` через bash. Если нужен GitHub — `gh` через bash. Модель умеет читать `--help` и документацию CLI-утилит. Специализированные инструменты (Grep, Glob, WebSearch) добавляют токены в prompt без пропорционального прироста качества. Зачем встроенный поисковик, если модель может набрать `rg "pattern" --type go` в bash?

3. **Benchmark evidence**: Terminus 2 — агент, которому дана ТОЛЬКО tmux-сессия, без файловых инструментов — "holding its own against agents with far more sophisticated tooling" на Terminal-Bench. Pi + Claude Opus 4.5 конкурирует с Codex, Cursor, Windsurf на Terminal-Bench 2.0. То есть эмпирически: минимализм не проигрывает.

#### YAGNI как архитектурный принцип

Zechner формулирует: "If I don't need it, it won't be built". Вот конкретные осознанные исключения — то, что Pi не включает, и почему:

| Не включено | Почему |
|-------------|--------|
| YOLO/permissions | "Security theater" — если есть bash, sandbox бессмысленен |
| Встроенные ToDo | Путают модель; внешний markdown-файл лучше |
| Plan mode | Файловые планы дают observability, которой нет у sandboxed planning |
| MCP support | 7-9% контекста на token overhead для редко используемых инструментов |
| Background bash | tmux даёт лучшую observability |
| Sub-agents | Отсутствие прозрачности; spawn через bash когда нужно |

Каждая строчка — это не "не успели", а "обдумали и решили: не надо". Это зрелый инженерный подход: feature, которую ты не написал, не содержит багов, не тянет зависимостей и не увеличивает system prompt.

#### Архитектура Pi: TypeScript monorepo из 7 пакетов

Pi живёт в репозитории `badlogic/pi-mono` — TypeScript monorepo на npm workspaces с lockstep-версионированием (все пакеты на одной версии). Архитектура строго трёхуровневая:

**Foundation Layer** (нулевые внутренние зависимости):
- **pi-ai** — унифицированный LLM API: 20+ провайдеров (Anthropic, OpenAI, Google, xAI, Groq, Cerebras, OpenRouter, Bedrock, Vertex AI, Mistral, Ollama), каталог 100+ моделей, context handoff между провайдерами mid-session (мысленные цепочки Anthropic конвертируются в XML-блоки для OpenAI), OAuth management, token/cost tracking.
- **pi-tui** — standalone TUI-библиотека с differential rendering (минимизирует terminal I/O), компонентами (Editor, Markdown, SelectList, Image), корректной обработкой Unicode (CJK, emoji с ZWJ), поддержкой IME для CJK ввода.

**Infrastructure Layer**:
- **pi-agent-core** — agent runtime, зависит только от pi-ai. Содержит `agentLoop()` (state machine оркестрации), tool execution с TypeBox schema validation, transport abstraction через `streamFn` callback.

**Application Layer**:
- **pi-coding-agent** — CLI-приложение, extensions, sessions.
- **pi-mom** — Slack-бот (переиспользует coding-agent).
- **pi-web-ui** — React-компоненты для browser chat.
- **pi-pods** — CLI для управления vLLM GPU pods.

Build order строго последовательный с учётом DAG зависимостей: pi-ai -> pi-tui -> pi-agent-core -> pi-coding-agent -> pi-mom -> pi-web-ui -> pi-pods. Чистая layered архитектура с 7 пакетами.

#### Расширяемость без модификации ядра

Pi предлагает четыре механизма расширения:

- **Extensions** (TypeScript-модули): самый мощный. `registerTool()` для новых инструментов, `registerCommand()` для slash-команд, lifecycle hooks (before_agent_start, tool_execution_start/end, message_end), UI overlays, message injection, message filtering (RAG, long-term memory). Armin Ronacher (создатель Flask) описывает: он попросил Pi создать extensions `/answer`, `/todos`, `/review` — "none of this was written by me, it was created by the agent to my specifications." Агент расширяет сам себя. Это красивая идея: инструмент, который может достроить себя по запросу.

- **Skills** — capability packages, загружаемые on-demand через `/skill:name`. Обнаруживаются в цепочке приоритетов: project-local -> global -> installed packages -> built-in.

- **Prompt Templates** — YAML/Markdown фрагменты system message, расширяемые через `/templatename`.

- **Themes** — визуальная конфигурация TUI, live-reloadable.

Все четыре типа ресурсов пакуются в Pi Packages и распространяются через npm или git. Экосистема: awesome-pi-agent собирает community-extensions. Форк oh-my-pi добавляет LSP, Python, browser, subagents поверх ядра Pi.

#### Pi в оркестраторах

Overstory использует Pi как один из 7 pluggable runtime. OpenClaw использует Pi SDK напрямую — не subprocess, не RPC, а прямой import и instantiation AgentSession. Это стало возможным благодаря чистому разделению pi-agent-core от CLI-обёртки. Вот что даёт layered architecture: ты можешь взять core без CLI и встроить в свой продукт.

#### Pi vs Claude Code — что из этого следует

| Аспект | Pi | Claude Code |
|--------|-----|-------------|
| System prompt | ~200 токенов core + ~800 tools = <1000 | ~10000 токенов |
| Инструменты (core) | 4 (read, write, edit, bash) | 10+ (Read, Write, Edit, Bash, Glob, Grep, WebSearch, WebFetch, Notebook, Task) |
| Провайдеры | 20+ (OpenAI, Anthropic, Google, xAI, Groq...) | Только Anthropic Claude |
| Security model | YOLO — нет ограничений | Deny-first, 5 modes, sandbox, Haiku pre-screening |
| Расширяемость | Extensions, Skills, Templates, Themes, Packages | Hooks, MCP servers |
| Sub-agents | Нет (spawn через bash) | Встроенные Task sub-agents |
| Plan mode | Нет (файловые планы) | Встроенный |
| MCP | Нет (осознанное решение) | Да, first-class support |
| Stars | 22K | ~35K |

**Что из Pi полезно для bmad-ralph:**

1. **Минимизация промптов**: Pi доказал что <1000 токенов достаточно для coding agent. Для bmad-ralph: пересмотреть промпты на предмет redundancy. Каждый токен промпта должен доказать свою необходимость бенчмарком.
2. **File-based plans > plan mode**: Zechner сознательно отказался от встроенного plan mode в пользу markdown-файлов. bmad-ralph уже использует sprint-tasks.md — Pi валидирует этот подход.
3. **Provider abstraction для cost optimization**: Pi работает с 20+ провайдерами. Долгосрочно: multi-provider support для model routing (дешёвая модель для простых задач).

**Чего НЕ стоит заимствовать из Pi:**

- YOLO security: Pi сознательно отказывается от permissions. Для bmad-ralph, оркестрирующего автономные sessions, gates — необходимость, а не overhead.
- Отказ от MCP: Pi отвергает MCP из-за token overhead. bmad-ralph работает через Claude Code, который использует MCP — отказываться нет смысла.
- TypeScript monorepo: Go + cobra — правильный выбор для CLI orchestrator. npm workspaces вносят complexity (lockstep versioning, node_modules), которую Go-модули не имеют.

### Composio: флотовый оркестратор, который построил сам себя

Если Pi — это крайность минимализма, то Composio — крайность масштабирования. ComposioHQ Agent Orchestrator — open-source флотовый оркестратор для параллельных coding-агентов. Разработан в Composio (Series A, $29M) Prateek Karnal. Ключевой тезис: как координировать множество агентов параллельно без хаоса.

#### Planner + Executor: разделение планирования и исполнения

В основе архитектуры — разделение двух слоёв:

**Planner** декомпозирует высокоуровневые задачи на параллелизуемые sub-tasks. Читает кодовую базу, анализирует backlog, определяет зависимости между задачами. Оперирует абстракциями: "этот модуль можно менять параллельно с тем", "здесь зависимость — значит последовательно".

**Executor** взаимодействует с инструментами — tool calls, API, runtime. Получает конкретное задание от Planner и выполняет его.

Зачем такое разделение? Три проблемы классических ReAct-циклов:
- Context overload — если агент одновременно планирует и исполняет, он тонет в деталях API.
- Tool selection noise — при 100+ доступных API модель галлюцинирует параметры. Dynamic tool routing даёт Executor только релевантные tool definitions для текущего шага.
- State fragmentation — "messy chat histories" вместо структурированного состояния.

#### 8 plugin slots — всё заменяемо

40K строк TypeScript, 17 плагинов, 3288 тестов. Каждая абстракция заменяема через plugin interface:

| Slot | Default | Альтернативы |
|------|---------|-------------|
| Runtime | tmux | Docker, Kubernetes, SSH, cloud VM |
| Agent | claude-code | Codex, Aider, custom assistants |
| Workspace | worktree | (расширяемый) |
| Tracker | github | Linear, Jira, Asana |
| SCM | github | (расширяемый) |
| Notifier | desktop | Slack, webhook |
| Terminal | iterm2 | (расширяемый) |
| Lifecycle | default | (расширяемый) |

Это важная архитектурная идея: 8 слотов — 8 контрактов. Хочешь заменить Claude Code на Codex? Меняешь один плагин. Хочешь Linear вместо GitHub Issues? Меняешь Tracker. Это не абстрактная гибкость — это конкретная способность адаптироваться.

#### 30 агентов / 40 worktrees: как это работает

Каждый агент получает собственный git worktree (они разделяют .git/ object store с основным репо — это lightweight), собственную ветку и собственный PR. До 30 конкурентных агентов, до 40 worktrees (пул больше числа агентов — переиспользование, hot standby).

Жизненный цикл worktree:
1. Planner декомпозирует задачу на sub-tasks
2. Для каждого sub-task создаётся worktree + branch
3. Агент спаунится в worktree (tmux сессия)
4. Агент работает, коммитит, пушит
5. Создаётся PR
6. CI запускается
7. При CI failure — worktree не удаляется, агент получает feedback
8. После merge — worktree освобождается

#### CI Failure Injection — ключевая инновация

Это одна из самых ценных идей Composio. Когда CI падает:

1. Orchestrator перехватывает GitHub CI event
2. Failure log инжектируется в сессию агента, который создал PR
3. Агент читает CI-логи, диагностирует проблему (type errors, lint failures, test regressions)
4. Агент пушит fix
5. CI перезапускается
6. Цикл повторяется до успеха или исчерпания retry count

Конкретные цифры из self-build: 41 CI failure across 9 branches — все 41 были self-corrected агентами. Общий CI success rate: 84.6%. Один dashboard redesign прошёл через 12 CI failure->fix циклов подряд. Это детерминированный feedback (CI output = точные ошибки, а не "мне кажется тут что-то не так"), и он стоит $0 за итерацию (в отличие от LLM review).

#### Dashboard: 4 kanban-лейна

Dashboard на `http://localhost:3000` показывает все активные сессии в 4 лейнах:

| Lane | Значение |
|------|---------|
| Working | Агенты активно пишут код |
| Pending | Ожидание CI или другой валидации |
| Review | PR submitted, ожидание review feedback |
| Merge | Approved, готов к merge |

Это не просто пассивное отображение данных — оркестратор сам является AI-агентом, который интерпретирует состояние: какой PR блокирует другие, какой CI failure — flaky test, какой review comment действительно важен.

#### State machine: 7 состояний

Ключевое отличие от ReAct loops — структурированная state machine:

```
Created -> Spawning -> Working -> [CI Check] -> Review -> Merge -> Done
                        ^          |              |
                        |     CI Failed           |
                        |    (injection)    Changes Requested
                        +-------------------------+
```

При tool call failure (500, 404, timeout) state machine переходит в recovery branch, а не крашится. Structured error handling вместо "перезапустить с начала".

#### "Built itself in 8 days"

История создания Composio показательна. Prateek Karnal начал с ~2500 строк bash-скриптов, управляющих tmux-сессиями и git worktrees. Уже на этом этапе: 13 PR за один день с ручным переключением между сессиями.

Затем он направил собственных агентов на переписывание bash в TypeScript. 30 конкурентных агентов писали Agent Orchestrator — тот самый, который ими управлял. ~3 дня фокусированной работы, растянутых на 8 дней. Результат: 40K строк TypeScript, 17 плагинов, 3288 тестов. Каждый коммит имеет git trailer, идентифицирующий AI-модель автора.

Скептики на HN резонно заметили: агенты писали код, но человек делал architecture decisions. И стоимость 30 параллельных агентов — $50-200/час на API costs. Это не для команд из 3 человек.

#### Composio vs bmad-ralph: разные задачи

| Измерение | Composio | bmad-ralph |
|-----------|----------|------------|
| Парадигма | Fleet orchestrator | Sequential pipeline |
| Параллельность | 30 агентов | 1 агент |
| Human gates | PR review (post-factum) | Per-task (pre/post) |
| Knowledge | Нет lifecycle (stateless) | Extract -> Distill -> Inject |
| CI integration | Auto-fix injection loop | Нет |
| Cost | $50-200/час | $5-50/sprint |
| State | Explicit state machine | Filesystem (YAML + MD) |

Composio оптимизирует **throughput** (больше PR за день). bmad-ralph оптимизирует **кумулятивное качество** (каждая сессия лучше предыдущей). Это не конкуренты, это дополняющие подходы. Composio: "Как сделать 50 задач за ночь?" bmad-ralph: "Как сделать каждую следующую задачу лучше предыдущей?"

### 22 новых инструмента: что показала вторая волна исследования

Помимо 19 оркестраторов из первой волны и детальных deep dive по Pi и Composio, мы обнаружили ещё 22 инструмента. Вот ключевые, сгруппированные по значимости.

#### Claude Code экосистема — 6 новых проектов

- **Claude Squad** ([smtg-ai/claude-squad](https://github.com/smtg-ai/claude-squad)) — Go-based TUI-менеджер множественных AI-терминальных агентов. Управляет параллельными сессиями Claude Code, Aider, Codex CLI, OpenCode, Amp. Каждый агент в отдельном tmux pane с изолированным git worktree. Не оркестратор задач, а session manager — ближе к AMUX, но с worktree isolation. Для bmad-ralph: референс tmux-based session management при переходе к параллельному runner.

- **Agent Farm** ([Dicklesworthstone/claude_code_agent_farm](https://github.com/Dicklesworthstone/claude_code_agent_farm)) — Python, оркестрация 20+ параллельных Claude Code агентов. **Lock-based координация** (file locks для предотвращения конфликтов). Специализация: automated bug fixing, best-practices sweeps. Sweep-режим — один набор правил применяется ко всем файлам codebase параллельно. Для bmad-ralph: паттерн lock-based координации для параллельного runner; sweep-режим потенциально полезен для массового применения правил.

- **Agentrooms** ([claudecode.run](https://claudecode.run/)) — TypeScript, desktop app + API. Координация через @mentions — агенты общаются текстовыми упоминаниями, не через message bus или SQLite mail. Для bmad-ralph: @mention — легковесная альтернатива формальному inter-agent messaging.

- **Symphony of One MCP** ([ai-wes/claude-symphony-of-one-mcp](https://github.com/ai-wes/claude-symphony-of-one-mcp)) — MCP-сервер, через который Claude-инстансы координируются через централизованный hub. Predefined agent roles (Development, Analysis, QA, Operations, Docs, Research). Для bmad-ralph: если bmad-ralph когда-либо станет MCP server, Symphony — референс архитектуры.

- **wshobson/agents** — 112 специализированных AI агентов + 16 workflow orchestrators + 146 skills в 72 single-purpose plugins. Работает поверх Claude Code Plugin System. Для bmad-ralph: шаблон организации agent prompts через plugin system.

- **SuperClaude Framework** ([SuperClaude-Org/SuperClaude_Framework](https://github.com/SuperClaude-Org/SuperClaude_Framework)) — мета-фреймворк, трансформирующий Claude Code через behavioral instruction injection. Cognitive personas (режимы мышления) + development methodologies. Ближе к нашей knowledge system, но без lifecycle (extract -> distill -> inject). Для bmad-ralph: паттерн cognitive personas для будущих "режимов" агента.

#### Runtime-agnostic и multi-model — 3 новых проекта

- **MCO (Multi-CLI Orchestrator)** ([mco-org/mco](https://github.com/mco-org/mco)) — единственный оркестратор, фокусирующийся на **cross-agent consensus**. Одна задача отправляется Claude + Codex + Gemini параллельно, результаты агрегируются. Wall-clock time = slowest agent. Выход: JSON, SARIF, PR-ready Markdown. Для bmad-ralph: cross-model verification (Claude пишет код, Gemini/Codex ревьюит) — потенциально полезно для review pipeline.

- **Maestro Gemini** ([josstei/maestro-gemini](https://github.com/josstei/maestro-gemini)) — 12 специализированных subagents под TechLead orchestrator. **4-phase workflow: Design -> Plan -> Execute -> Complete**. Параллельный dispatch независимых фаз. Для bmad-ralph: 4-phase workflow — валидация нашего подхода от другой экосистемы.

- **Amp** (Sourcegraph, [ampcode.com](https://ampcode.com/)) — agentic coding tool с subagents, автоматическим выбором модели (Claude Opus 4.6, GPT-5.4, fast models). **Oracle pattern**: автоматическое обращение к reasoning model для сложных задач. Для bmad-ralph: auto-escalation — если Claude Code не справляется за N итераций, переключаться на более мощную модель.

#### IDE-интегрированные агенты — 5 новых проектов

- **Google Antigravity** — agent-first IDE с Mission Control для координации агентов. Multi-model из коробки (Gemini 3 Pro, Claude Sonnet 4.5, GPT-OSS). Для bmad-ralph: концепция Mission Control как dashboard при добавлении web UI.

- **Augment Code (Intent)** ([augmentcode.com](https://www.augmentcode.com/)) — **spec-driven workspace**. Агенты share a living specification, execute в изолированных git worktrees. Plans evolve по мере выполнения. Координация через shared spec, не через messaging. Для bmad-ralph: наш sprint-tasks.md уже играет роль shared spec. Intent показывает, что можно deepenить: spec как coordination mechanism, не просто task list.

- **Cursor Background Agents** — до 8 параллельных subagents + recursive nesting. Background agents бегут в cloud VMs — close laptop, review later. Для bmad-ralph: async execution pattern; bmad-ralph уже работает неинтерактивно (`--yes` mode).

- **Windsurf Wave 13** — SWE-grep для fast context retrieval, оптимизированный для AI-агентов. Для bmad-ralph: специализированный поисковый движок для context injection pipeline.

- **JetBrains Junie** — coding agent во всех JetBrains IDE. AST-based refactoring (structured, не text-based). Для bmad-ralph: structured edits надёжнее text-based при IDE-рантаймах.

#### Специализированные оркестраторы — 5 новых проектов

- **Zencoder Zenflow** ([zencoder.ai/zenflow](https://zencoder.ai/zenflow)) — spec-driven development. 4 pillars: Structured Workflows, Spec-Driven Dev, **Multi-Agent Verification**, Parallel Execution. **RED/GREEN/VERIFY loops**. Cross-model verification: Claude критикует код, написанный GPT (и наоборот). +20% code correctness по internal данным. Для bmad-ralph: формализация Execute -> Review цикла; cross-model verification для review pipeline.

- **Roo Code** ([RooCodeInc/Roo-Code](https://github.com/RooCodeInc/Roo-Code)) — role-based modes (Architect, Code, Debug, Ask, Custom). **Custom modes с tool access control**: пользователь определяет роли с кастомными system prompts, tool restrictions, file permissions. Granular access per mode. Для bmad-ralph: идея ограничивать инструменты агента по фазе (review agent без Write доступа).

- **Qwen Code** ([QwenLM/qwen-code](https://github.com/QwenLM/qwen-code)) — open-source terminal agent, оптимизированный для Qwen3-Coder. MoE модель (80B total, 3B active). 1000 бесплатных запросов/день. Plug-in для VS Code, Zed, JetBrains. Для bmad-ralph: ещё один потенциальный целевой runtime при runtime-agnostic mode.

- **Memorix** ([AVIDS2/memorix](https://github.com/AVIDS2/memorix)) — **cross-agent memory через MCP**, работающая across 10 IDE (Cursor, Windsurf, Claude Code, Codex, Copilot, Kiro, Antigravity, OpenCode, Trae, Gemini CLI). Team collaboration, auto-cleanup. Первый инструмент, решающий проблему потери знаний при смене AI tool. Для bmad-ralph: подтверждение важности нашей knowledge system. Memorix решает persistence across tools, мы — persistence across sessions.

- **Grov** — shared reasoning memory поверх Claude Code. Переиспользует validated context для экономии токенов. **Reasoning memory** — не просто facts, а цепочки рассуждений. Если Claude однажды решил проблему определённым способом, Grov кеширует reasoning path. Для bmad-ralph: расширение knowledge system — сохранять reasoning chains, не только patterns.

#### Agent frameworks — 2 проекта

- **CrewAI** (crewai.com) — role-based multi-agent framework. 70% AI-native business workflows используют CrewAI (по данным jan 2026). Для bmad-ralph: delegation patterns (агент делегирует подзадачу другому).

- **LangGraph** (langchain.com) — graph-based orchestration. Workflows как nodes + edges. **Checkpointing** — можно возобновить workflow с любой точки. Для bmad-ralph: наша two-phase architecture (Kahn's topo sort, DAG эпиков) концептуально близка. Checkpointing — идея для resume-on-failure.

### Минималистичные coding agents: Aider, Goose, Codex CLI и другие

В нише Pi существует несколько прямых конкурентов, каждый с уникальным подходом. Эти инструменты — не оркестраторы, а coding agents, рантаймы, на которых можно строить оркестрацию. Для bmad-ralph они важны как потенциальные target runtimes и как источники идей.

| Agent | Язык | Stars | Подход | Уникальное |
|-------|------|-------|--------|------------|
| **Pi** | TypeScript | 22K | 4 tools, <1000 tok prompt | Self-extension, OpenClaw engine |
| **OpenCode** | Go | 27K | Адаптация Claude Code prompt | 75+ провайдеров, Bubbletea TUI |
| **Aider** | Python | 30K+ | Git-first pair programming | Git как first-class citizen, auto-commit |
| **Goose** | Rust | 27K | On-machine extensible agent | Block (Square) backing, Linux Foundation |
| **Codex CLI** | Rust | 20K+ | OpenAI native | Встроенный code review agent |
| **Droid** (Factory) | N/A | N/A | Специализированные sub-agents | Top Terminal-Bench (58.75%) |
| **RA-Aid** | Python | N/A | Research/Plan/Implement pipeline на LangGraph | Closest к bmad-ralph philosophy |

**Aider** заслуживает отдельного упоминания: это самый популярный из минималистичных agent-ов (30K+ stars). Его принцип — "git как first-class citizen": каждое изменение автоматически коммитится, каждый шаг трассируется через git log. Для bmad-ralph это валидация: мы тоже используем git как основной канал трассировки (HeadCommit before/after, DiffStats, commit hash в sprint-tasks.md).

**Goose** от Block (Square) — Rust-based agent, переданный в Linux Foundation. Важен тем, что крупная финтех-компания (Block) инвестирует в open-source coding agents. Goose стал основой для Goosetown (phased orchestrator), который по архитектуре близок к bmad-ralph (research -> build -> review).

**RA-Aid** — пожалуй, философски ближайший к bmad-ralph: Research/Plan/Implement pipeline на LangGraph. Три чётких фазы, каждая с собственными инструментами. Разница в том, что RA-Aid — standalone agent, а bmad-ralph — оркестратор, использующий Claude Code как рантайм.

**OpenCode vs Pi — спор подходов.** HackerNews дискуссия показала: сообщество разделено. Pi ценят за philosophy и extensibility, OpenCode — за Go-производительность и количество провайдеров. OpenCode берёт Claude Code prompt и адаптирует, сохраняя структуру и examples. Pi идёт в противоположном направлении — strip everything. Для bmad-ralph (Go, оркестрирует Claude Code) оба подхода дают insights: можно ли сократить промпты без потери качества?

### Шесть топологий

Все 40+ инструментов используют шесть разных топологий:

1. **Hierarchical** — центральный координатор раздаёт задачи воркерам. Composio, Gastown, ccswarm, Agent Farm, Maestro Gemini.
2. **Swarm / Task Pool** — агенты сами вытягивают задачи из пула. Ruflo, OMC в режиме Swarm.
3. **Peer-to-Peer** — агенты общаются напрямую, без координатора. Claude Code Agent Teams, Agentrooms (@mention-based).
4. **CI-Ratchet** — если CI зелёный — мёржим. Хаос допустим, лишь бы CI не сломался. Multiclaude.
5. **Sequential Pipeline** — строгая последовательность: задача за задачей. bmad-ralph.
6. **Phased Parallel** — последовательные фазы, внутри каждой — параллелизм. Goosetown, Overstory, Maestro Gemini (Design -> Plan -> Execute -> Complete).

Интересно, что bmad-ralph двигается от топологии 5 к топологии 6: двухфазная архитектура планирования (Phase 1 breadth -> Phase 2 depth с параллельными сессиями) — это именно Phased Parallel.

### Сводная сравнительная матрица: 11 основных систем

Чтобы не утонуть в деталях, вот ключевые характеристики 11 основных систем в одной таблице:

| Критерий | bmad-ralph | Composio | Overstory | Gastown | Conductor | Ruflo | Agent Teams | Goosetown | OMC | OpenCode | Pi |
|----------|------------|----------|-----------|---------|-----------|-------|-------------|-----------|-----|----------|-----|
| Язык | Go | TypeScript | TypeScript | Go | Swift | TypeScript | N/A | Python | Python | Go | TypeScript |
| Параллельность | 1 (seq) | 30 | 5-20 | 20-30 | 5-10 | 60+ | 3-5 | 5-15 | 32 | 1 | 1 |
| Git isolation | Нет | Worktree | Worktree | Worktree | Worktree | Нет | Нет | Subagent | Режим | Нет | Нет |
| Human gates | Per-task | PR review | Tier 4 | Нет | Diff review | Нет | Lead | Orchestrator | Режим | Нет | Нет |
| Knowledge | Full lifecycle | Нет | Overlays | Seancing | Нет | RAG | Нет | Skills | Skills | Нет | Skills |
| CI auto-fix | Нет | Да | Нет | Да | Нет | Нет | Нет | Нет | Нет | Нет | Нет |
| Cost control | Budget breaker | Нет | Нет | ~$100/час | Нет | Metrics | ~$7.80/task | Нет | Ecomode | Нет | Нет |
| Maturity | Production | Beta | Beta | Alpha | Production | v3.5 | Experimental | Beta | Beta | Production | Beta |

Несколько наблюдений из таблицы:

1. **Knowledge system** — пусто у большинства. Только bmad-ralph имеет полный lifecycle. Ruflo имеет RAG, но это автоматическая кластеризация без кураторского контроля.
2. **Human gates** — у большинства fleet orchestrators отсутствуют. Логично: если у тебя 30 параллельных агентов, ты не можешь апрувить каждую задачу вручную. Но без gates — compounding error rate.
3. **Cost control** — только bmad-ralph и OMC. При $100/час (Gastown) или $50-200/час (Composio) это критично.
4. **CI auto-fix** — только Composio и Gastown. Остальные полагаются на LLM review или ручные проверки.

### Основные тренды

Шесть трендов, которые определяют ландшафт:

**Параллелизм как главная ценность.** 7 из 11 основных оркестраторов используют git worktree для изоляции параллельных агентов. Worktree стал де-факто стандартом. Claude Code уже имеет встроенную поддержку через флаг `--worktree`. VS Code добавил worktree support в июле 2025. Superset IDE (март 2026) запускает 10+ параллельных агентов через worktrees. Crystal запускает параллельные Claude Code и Codex sessions. Множественные blog-посты на Medium, DEV Community, tech blogs за 2025-2026 называют worktrees "secret weapon" для параллельного AI-кодинга.

**Конвергенция fleet и sequential.** Fleet orchestrators добавляют quality gates (Composio CI auto-fix). Sequential pipelines добавляют параллелизм (bmad-ralph v2 wave execution). Zenflow формализует Execute -> Review как RED/GREEN/VERIFY. Maestro Gemini имеет 4-phase workflow, близкий к bmad-ralph pipeline. Различия между классами размываются.

**Стоимость как ограничитель.** Gastown тратит $100/час. Agent Teams от Anthropic — $7.80 за задачу ($20K за C-компилятор из 100K строк). При 60 агентах у Ruflo стоимость непредсказуема. Enterprise-масштаб: LLM spending $8.4B в первой половине 2025; 40% enterprise тратят >$250K/год на LLM. Budget control перестаёт быть nice-to-have и становится критической фичей. Из 40+ инструментов только bmad-ralph и OMC имеют хоть какой-то cost control.

**Knowledge management как differentiator.** Из 40+ систем полный knowledge lifecycle (extract -> distill -> inject) имеет только bmad-ralph. Memorix решает смежную проблему (persistence across tools), Grov кеширует reasoning chains, SuperClaude инжектирует behavioral instructions — но ни один не имеет полного цикла с бюджетной дистилляцией и WAL-подобным crash recovery. Ruflo имеет self-learning memory (LRU + SQLite), но это автоматическая кластеризация без кураторского контроля. Gastown Seancing — transfer контекста, но без дистилляции. Kilo Code Memory Bank — shared state, но без extraction из review.

**Cross-model verification — новый тренд.** MCO и Zenflow демонстрируют: одна задача, отправленная нескольким моделям параллельно, даёт +20% code correctness (Zenflow internal data). Claude пишет код, GPT/Gemini критикует — blind spots одной модели компенсируются другой. Для bmad-ralph это потенциально полезно в review pipeline.

**Spec-driven coordination.** Augment Intent и Zenflow SDD показывают: shared specification как coordination mechanism, не просто task list. Наш sprint-tasks.md уже играет эту роль — Intent показывает, что этот подход масштабируется.

---

## Часть II: Как устроен bmad-ralph

### Что это вообще такое

bmad-ralph — Go CLI утилита, которая оркестрирует сессии Claude Code для автономной разработки. Один агент, последовательно выполняющий задачи из sprint-tasks.md. После каждой задачи — review отдельной Claude-сессией, human gate (если включён), knowledge extraction.

Архитектура строго слоистая, зависимости идут только сверху вниз:

```
cmd/ralph/         CLI entry points (cobra: run, plan, replan, distill, init)
   |
   +---> runner/   Core execute-review loop, knowledge, metrics, git, similarity
   |       +---> session/   Claude CLI wrapper (exec.Command)
   |       +---> gates/     Human gate interactive prompt (stdin/stdout)
   |       +---> config/    Configuration, constants, prompt assembly, pricing
   |
   +---> plan/     Sprint plan generation (generate -> review -> retry)
   |       +---> session/
   |       +---> config/
   |
   +---> config/   Leaf package (depends on NOTHING internal)
```

Циклы запрещены. config — лист, ни от чего не зависит. session и gates не зависят друг от друга. Exit codes — только в cmd/ralph/. Пакеты возвращают ошибки, никогда os.Exit.

Три внешние зависимости: cobra (CLI framework, стандарт Go), yaml.v3 (конфигурация), fatih/color (цветной вывод). Всё остальное — стандартная библиотека Go. Это конкретное преимущество: CGO_ENABLED=0 go build работает на всех платформах (linux/darwin/windows, amd64/arm64). goreleaser собирает 4 бинарника за секунды. Binary ~10MB, не ~50MB как у проектов с SQLite или Bubble Tea TUI. Аудит безопасности — 3 пакета, а не 300. Обновление зависимостей — 3 `go get -u`, а не dependency hell.

Для сравнения: Ruflo (60+ агентов) — TypeScript monorepo с 5800+ коммитами. OpenCode — 95K GitHub stars, но его TUI тянет десятки транзитивных зависимостей. Composio — 40K LOC TypeScript, 17 плагинов. Pi — 7 npm пакетов с lockstep-версионированием. bmad-ralph — 3 зависимости и ~8K LOC Go.

### Execute Loop: что происходит при `ralph run`, шаг за шагом

Давай пройдём по всему execute loop — от запуска CLI до завершения. Каждый шаг — с объяснением, зачем он нужен.

#### 1. CLI слой: загрузка и подготовка

Ты запускаешь `ralph run`. `cmd/ralph/run.go` парсит флаги, вызывает `config.Load(flags)` (трёхуровневый каскад: CLI > config file > embedded defaults), генерирует RunID (UUID v4), вызывает `runner.Run(ctx, cfg)`.

Зачем RunID? Чтобы каждый прогон имел уникальный идентификатор — метрики, логи, JSON run report привязаны к этому ID. Если что-то пошло не так — ты точно знаешь, какой именно прогон сломался.

Зачем трёхуровневый каскад? Потому что CLI флаги должны побеждать config file, а config file должен побеждать embedded defaults. Это стандартный паттерн для CLI-утилит (12-factor app), но важно сказать: config.Config парсится один раз и передаётся по указателю. Никаких runtime-мутаций. Если нужно перечитать config — перезапусти ralph. Это сознательное упрощение: один Config struct, иммутабельный после загрузки.

#### 2. Wiring зависимостей: инъекция через Runner struct

`runner.Run()` создаёт Runner struct с 11 injectable полями:

```
ReviewFn = RealReview
GatePromptFn = closure over gates.Prompt
EmergencyGatePromptFn = closure over gates.Prompt{Emergency: true}
ResumeExtractFn = closure over ResumeExtraction
DistillFn = closure over AutoDistill
SleepFn = time.Sleep
Git = ExecGitClient{Dir: cfg.ProjectRoot}
Knowledge = RealKnowledgeWriter
Metrics = NewMetricsCollector(cfg.RunID, cfg.ModelPricing)
Similarity = NewSimilarityDetector(...)
```

Зачем инъекция? Все зависимости — это function types или interfaces. В тестах создаёшь Runner напрямую с mock-ами — никакого реального Claude, git, stdin/stdout. Тесты быстрые, детерминированные, без flaky I/O.

#### 3. Startup recovery: три механизма восстановления

Перед тем как начать основной цикл, runner проверяет: а не осталось ли мусора от предыдущего прогона?

- **RecoverDistillation()** — проверяет `.ralph/distill-intent.json` (WAL-подобный intent file). Если phase="backup" — откат. Если phase="write" или "commit" — завершить операцию. Зачем: если ralph крашнулся во время дистилляции знаний, файлы могут быть в inconsistent state.

- **RecoverDirtyState()** — `Git.HealthCheck()`, и если dirty tree — `Git.RestoreClean()`. Зачем: если предыдущая Claude-сессия начала писать файлы, но не закоммитила (crash, timeout) — нужно откатить к чистому состоянию, чтобы следующая сессия начала с чистого листа.

- **EnsureCompactHook()** — проверяет наличие compaction hook. Зачем: hook нужен для автоматического сжатия контекста при длинных сессиях.

Также: `DetectSerena()` (code indexer detection), `buildKnowledgeReplacements()` (подготовка знаний для инъекции), `BudgetCheck()` (проверка бюджета LEARNINGS.md), `LoadDistillState()` (загрузка состояния дистилляции).

#### 4. Основной цикл: задача за задачей

```
for i := 0; i < MaxIterations; i++ {
    // Читаем sprint-tasks.md -> ScanTasks()
    // Берём первую open задачу
    // Execute -> Review -> Gate -> Next
}
```

Каждая итерация:

**a) Scan:** читаем sprint-tasks.md, парсим с помощью regex (TaskOpenRegex, TaskDoneRegex). Если нет open задач — return nil, все сделано. Берём первую open задачу.

**b) PreFlightCheck:** если commit с `[task:<hash>]` уже найден и нет findings — skip. Зачем: при перезапуске не переделывать уже выполненные задачи.

**c) Execute retry loop:**
- Запоминаем `Git.HeadCommit()` (SHA до)
- `session.Execute()` — Claude выполняет задачу
- Парсим результат, записываем метрики
- `checkBudget()` / `checkTaskBudget()` — бюджетный circuit breaker
- Снова `Git.HeadCommit()` (SHA после)
- **Commit есть?** Сбросить `consecutiveNoCommit`, собрать `DiffStats`, проверить Jaccard similarity -> break
- **Commit нет?** Increment `consecutiveNoCommit`, stuck detection -> inject feedback ("No commit in last N attempts"), increment executeAttempts
- Если executeAttempts >= MaxIterations -> emergency gate (skip/retry/quit)
- `ResumeExtractFn()` -> захватить WIP из прерванной сессии
- `RecoverDirtyState()` -> git restore
- Exponential backoff -> continue retry

Зачем такая сложная retry-логика? Потому что Claude иногда "зависает": пишет код, но не коммитит. Или делает одни и те же изменения в одних и тех же файлах раз за разом (зацикливание). Без stuck detection и similarity detection run может крутиться бесконечно, сжигая бюджет.

**d) Review:**
- `ReviewFn()` (= RealReview) — запуск отдельной Claude-сессии с review.md промптом
- Clean? -> break (задача принята)
- Not clean: FilterBySeverity() + TruncateFindings() -> RecordReview(), hydra detection
- reviewCycles++; если >= MaxReviewIterations -> emergency gate

Зачем отдельная сессия для review? Чистота контекста. Execute-сессия "влюблена" в свой код — она его написала. Review-сессия начинает с нуля, видит только результат. Это как code review коллегой, а не самопроверка.

**e) Gates и завершение:**
- Если задача имеет `[GATE]` tag или сработал checkpoint (every N tasks) -> `GatePromptFn()` -> approve/retry/skip/quit
- `ValidateNewLessons()` — post-validate LEARNINGS.md entries
- Distillation trigger (if budget near limit + cooldown)
- `Metrics.FinishTask("completed", headSHA)`

#### 5. Завершение

`Metrics.Finish()` агрегирует per-task метрики в per-run. CLI записывает JSON run report в logDir, печатает summary на stdout, возвращает exit code (0/1/2).

### Knowledge Lifecycle: конкретный пример

Вот самая уникальная фича bmad-ralph — то, чего нет ни у одного из 40+ конкурентов. Knowledge lifecycle — это замкнутый цикл знаний из четырёх фаз.

#### Фаза 1: Extraction (после каждой сессии)

Допустим, Claude выполняет задачу "добавить обработку ошибок в парсер". В процессе он обнаруживает, что `yaml.v3` имеет баг #395 — при struct unmarshal с `map[string]any` полями тихо теряет данные. Claude записывает инсайт в LEARNINGS.md:

```markdown
## errors: yaml.v3 map probe guard [config/config.go:47]
When unmarshaling YAML with mixed map/struct fields, probe with
`map[string]any` first. yaml.v3 issue #395 silently loses data
on direct struct unmarshal with map fields.
```

Post-validation: `ValidateNewLessons()` сравнивает snapshot LEARNINGS.md до/после сессии, проверяет бюджет (не превышен ли лимит в 200 строк).

#### Фаза 2: Validation (при каждой инъекции)

При следующем запуске, перед тем как инжектировать знания в промпт, `ValidateLearnings()` проверяет каждую запись со ссылкой на файл через `os.Stat`. Если файл удалён — запись помечается stale. Валидные записи возвращаются в обратном хронологическом порядке (recency-first). Свежие знания важнее старых — они о текущем состоянии кодовой базы.

#### Фаза 3: Injection (в промпт)

`buildKnowledgeReplacements()` читает LEARNINGS.md, валидирует, подставляет в placeholder `__LEARNINGS_CONTENT__` в промпте. Дополнительно: файлы `.ralph/rules/ralph-*.md`:
- `ralph-critical.md` доставляется через `--append-system-prompt` (Channel 1 — system prompt). Claude обрабатывает system prompt с повышенным приоритетом.
- Остальные `ralph-*.md` подставляются в placeholder `__RALPH_KNOWLEDGE__` (Channel 2 — user prompt).

Двухканальная доставка — не случайность. Критические правила (те, что нарушаются чаще всего, freq >= 10) нужны Claude "под рукой" всегда. Менее критичные — в контексте задачи.

Вернёмся к нашему примеру. При следующей задаче, связанной с config/, Claude получит в промпте:

```
Recent learnings:
- yaml.v3 map probe guard [config/config.go:47]: When unmarshaling
  YAML with mixed map/struct fields, probe with map[string]any first...
```

И уже не наступит на те же грабли.

#### Фаза 4: Distillation (сжатие при заполнении бюджета)

Когда LEARNINGS.md приближается к лимиту (default 200 строк) и прошло достаточно задач с последней дистилляции (cooldown), запускается AutoDistill:

1. Backup LEARNINGS.md (2-generation rotation)
2. Detect project scope (language globs — Go, TypeScript, Python?)
3. Прочитать существующие ralph-*.md
4. Собрать distill-промпт
5. Одна Claude-сессия (1 turn): "Сожми эти записи, объедини дубликаты, категоризируй"
6. Parse результат между BEGIN/END маркерами
7. Validate: бюджет не превышен, citation preservation >= 80%, [needs-formatting] обработан
8. Записать .pending файлы
9. Intent file (WAL) — точка восстановления
10. Commit: rename .pending -> target
11. Compute метрики, обновить index

Выход: LEARNINGS.md (сжатый, освобождено место для новых записей), ralph-{category}.md (категории с >= 5 записями), ralph-misc.md (мелкие категории), ralph-critical.md (часто нарушаемые правила с ANCHOR маркером).

Crash safety обеспечивается через intent file: если ralph крашится на шаге 8 (write) — при следующем запуске RecoverDistillation завершит операцию. Если крашится на шаге 1 (backup) — откатит.

Результат: knowledge lifecycle гарантирует, что каждая следующая сессия Claude "помнит" уроки предыдущих. При 200 задачах за sprint — это колоссальный кумулятивный эффект. Но нужно понимать ограничение: lifecycle работает только при длительном использовании на одном проекте. На коротком спринте (1-3 дня) LEARNINGS.md ещё пустой, distillation не триггерится.

### Human Gates: как feedback injection меняет поведение

Система human gates — это не 6 отдельных gate-типов, а 6 точек в execute loop, где может быть показан gate prompt.

#### Конкретный пример: feedback injection

Допустим, Claude выполнил задачу "добавить API endpoint для пользователей". Review прошёл чисто. Gate активен (задача помечена `[GATE]`). Ты видишь:

```
=== Task Gate ===
Task: Add user API endpoint
Status: Review passed (clean)
[a]pprove / [r]etry / [s]kip / [q]uit
>
```

Ты смотришь на diff и видишь: Claude добавил endpoint, но забыл rate limiting. Ты выбираешь `r` (retry) и вводишь:

```
Add rate limiting middleware to the new endpoint.
Use the same pattern as /api/orders (10 req/sec per IP).
```

Что происходит дальше:

1. `InjectFeedback()` записывает feedback в sprint-tasks.md как indented строку с `> ralph:` prefix под задачей
2. Задача откатывается: `[x]` -> `[  ]` (marked as open again)
3. `RecoverDirtyState()` — git restore (откат изменений Claude)
4. Следующая итерация подхватывает ту же задачу, но теперь в промпте:

```
Task: Add user API endpoint
> ralph: Add rate limiting middleware to the new endpoint.
> ralph: Use the same pattern as /api/orders (10 req/sec per IP).
```

Claude видит свою задачу + конкретный feedback от человека. Он не начинает с нуля — он получает направление. Это намного эффективнее, чем "переделай" без объяснения, и намного контролируемее, чем "делай что хочешь".

#### Emergency gates

Emergency gates отличаются визуально (красный заголовок) и по опциям (approve недоступен). Они срабатывают когда что-то пошло серьёзно не так:

- **Execute exhaustion**: все попытки execute исчерпаны. Claude N раз подряд не смог закоммитить. Варианты: retry (сброс счётчика + feedback), skip (пометить задачу как [x]), quit.
- **Review exhaustion**: все циклы review исчерпаны. Claude исправляет A -> ломает B -> исправляет B -> ломает A. Hydra.
- **Budget exceeded**: бюджет превышен. $50 за sprint — это лимит, и он достигнут.
- **Similarity hard**: Jaccard > SimilarityHard. Claude трогает одни и те же файлы раз за разом — классическое зацикливание.

Emergency gates — это circuit breaker. Без них автономный агент может крутиться бесконечно, сжигая бюджет. С ними — человек принимает решение в критической точке.

Важный нюанс: в `--yes` mode (полная автономия) gates не отключаются полностью. Emergency gates продолжают работать — они автоматически выбирают skip (пропустить задачу и продолжить). Это защита от бесконечного loop даже в автономном режиме. Обычные gates (после clean review) автоматически approve-ятся.

#### Бюджетный gate: двухпороговый circuit breaker

Отдельно стоит упомянуть budget gate — он работает на двух порогах:

- **Warning** (BudgetWarnPct, default 80%): однократное предупреждение. Если gates включены — feedback injection "Consider wrapping up, budget is at 80%". Claude получает намёк, что пора экономить. Без gates — просто лог.
- **Hard stop** (100%): если gates включены — emergency gate (skip/retry/quit). Без gates — hard error, run останавливается.

Дополнительно есть per-task budget: если одна задача потратила больше TaskBudgetMaxUSD — auto-skip. Это защита от ситуации, когда Claude "зависает" на сложной задаче и сжигает половину бюджета на одну story.

### Progressive Review: эскалация серьёзности

Review — не просто "ещё одна Claude-сессия". Это multi-cycle pipeline с progressive escalation:

- **Cycle 1**: minimum severity = LOW, full findings budget, standard model
- **Cycle 2**: minimum severity = MEDIUM, reduced findings budget
- **Cycle 3+**: minimum severity = HIGH, incremental diff (only changes since last cycle), high effort level, previous findings text injected as context

**Hydra detection**: если findings count не уменьшается 2+ cycles подряд -> escalate от light model (Sonnet) к standard model (Opus). Предотвращает ситуацию "исправляем A -> ломаем B -> исправляем B -> ломаем A".

**Model routing**: `selectReviewModel()` выбирает light model (Sonnet) для маленьких diff, standard model (Opus) для больших diff, GATE задач, hydra escalation, high-effort cycles. Экономит 20-50% на review сессиях.

### Двухфазное планирование: от sprint-tasks.md к DAG эпиков

Текущее планирование однофазное: `ralph plan` получает входные документы (requirements, architecture), одна Claude-сессия генерирует sprint-tasks.md, отдельная Claude-сессия ревьюит (atomicity, file-count bundles, GATE density). При issues — retry с feedback injection. Max retries — auto-accept.

Спроектированная (но ещё не реализованная) двухфазная архитектура добавляет уровень:

**Phase 1 (Breadth)**: Claude генерирует epic_plan.md — YAML frontmatter с DAG зависимостей между эпиками + shared files + Markdown body.

**Phase 2 (Depth)**: Worker pool (sync.WaitGroup + channels) запускает параллельные Claude-сессии per-epic. Каждый эпик получает контекст из Phase 1, зависимости из DAG, и генерирует свою часть sprint-tasks.md.

Topo sort: Kahn's algorithm (~30 строк Go) определяет волновой порядок — эпики без зависимостей = одна волна, эпики зависящие от первой волны = вторая волна, и так далее.

Три режима:
- `bmad` — multi-document (PRD, architecture, epics), роли PO/Architect/Dev
- `single` — один документ с requirements
- `auto` — если > 50 FR -> двухфазный, иначе однофазный

`ralph run --epics` (задуман, не реализован): волновой порядок, задачи последовательно внутри волны. Параллельное выполнение задач = Growth feature, требует git worktree isolation для каждого параллельного агента.

Это эволюция bmad-ralph от топологии 5 (Sequential Pipeline) к топологии 6 (Phased Parallel): последовательные фазы, внутри каждой — потенциальный параллелизм. Та самая конвергенция fleet и sequential, которую мы видим как тренд во всей экосистеме.

### Filesystem как state store: почему это правильно

bmad-ralph хранит всё состояние в файлах:
- sprint-tasks.md — задачи и их статус
- LEARNINGS.md — накопленные знания
- review-findings.md — временный артефакт между execute и review
- .ralph/distill-state.json — состояние дистилляции (6 полей, JSON)
- .ralph/distill-intent.json — WAL для дистилляции

Нет SQLite, нет базы данных, нет ORM. Просто `os.ReadFile` + `os.WriteFile`.

Почему это работает? Потому что один агент, последовательно. Нет concurrent access — нет race conditions. Нет миграций схемы. Git diff показывает каждое изменение state — полная трассировка бесплатно.

Альтернатива SQLite (как у Ruflo, Overstory, AMUX) потребовала бы: новую зависимость (нарушение правила 3 deps), CGO_ENABLED=0 несовместим с mattn/go-sqlite3 (а modernc.org/sqlite — 500K+ строк чистого Go), sprint-tasks.md перестаёт быть source of truth. Для одного последовательного агента с 5 файлами state — это категорический overengineering.

Но при переходе к параллельному выполнению (Growth feature с worktrees) filesystem state станет bottleneck: concurrent write в LEARNINGS.md, concurrent read/write sprint-tasks.md, thread safety MetricsCollector. Это сознательный trade-off: простота сейчас, рефакторинг потом — когда параллелизм реально понадобится.

### Stuck Detection: два механизма против зацикливания

**consecutiveNoCommit** — счётчик, который инкрементируется, когда HEAD до == HEAD после session.Execute (Claude не сделал commit). Сбрасывается при успешном коммите. При threshold: inject feedback "No commit in last N attempts. Consider a different approach." Не терминирует loop — только информирует Claude.

**SimilarityDetector** — Jaccard similarity на скользящем окне. Отслеживает `DiffStats.Packages` — список пакетов, затронутых каждым diff. Скользящее окно (FIFO), average pairwise Jaccard across all pairs. "warn" level: feedback "Recent changes are very similar". "hard" level: emergency gate.

Зачем два механизма? Они ловят разные проблемы. consecutiveNoCommit ловит "Claude думает, но не делает" (пустые сессии). SimilarityDetector ловит "Claude делает, но одно и то же" (зацикливание на одних файлах). Вместе они покрывают оба паттерна застревания.

### Crash Recovery: WAL-подобная устойчивость

Три механизма recovery:

1. **RecoverDirtyState**: git restore при dirty tree после crash.
2. **RecoverDistillation**: intent file (WAL) с phase=backup/write/commit. При backup -> rollback. При write/commit -> complete.
3. **ResumeExtraction**: перед retry после failed execute — `claude --resume <sessionID>` для захвата WIP из прерванной сессии в LEARNINGS.md.

Идея intent file заимствована из WAL (Write-Ahead Log) баз данных. Перед началом операции записываем intent: "я собираюсь сделать X". Если crash — при restart смотрим intent и либо завершаем операцию, либо откатываем. Простой, надёжный паттерн без внешних зависимостей.

---

_Конец Части 1. Часть 2: рекомендации, стратегические решения, roadmap — в отдельном документе._
