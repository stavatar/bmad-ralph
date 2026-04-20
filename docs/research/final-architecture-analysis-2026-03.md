# Мультиагентные оркестраторы и bmad-ralph: Полный анализ

> Дата: 2026-03-10 | Версия: 3.0 | Объём данных: 6 промежуточных + 5 аналитических отчётов, 40+ инструментов, 46 references

---

## Часть I: Ландшафт — что произошло в мире AI-кодинга

### Год оркестрации

Вот смотри, что произошло за 2025-2026: узкое место в AI-кодинге сместилось. Раньше все спрашивали "может ли AI писать код?". Теперь ответ однозначный — может. Новый вопрос: "как запустить несколько AI-агентов параллельно, чтобы они не мешали друг другу?".

Это породило целую экосистему инструментов. Мы проанализировали 40+ из них — от минималистичных CLI-обёрток с 4 инструментами до монстров с 60+ агентами и протоколами консенсуса, как у распределённых баз данных. Картина получилась очень показательная.

### От 19 к 40+: взрыв экосистемы

В первой волне исследования мы покрыли 19 оркестраторов. Но экосистема растёт быстрее, чем мы успеваем документировать. Вторая волна добавила ещё 22 инструмента — от Claude Squad и Agent Farm до Google Antigravity и Memorix. Общая картина: 40+ инструментов в экосистеме AI-кодинга на март 2026.

Все инструменты можно разбить на семь классов:

**Массовые оркестраторы** — это Composio, Gastown, Conductor, Code-Conductor, Ruflo, Multiclaude, ccswarm. Основная идея: запустить 10-60 агентов параллельно, каждый в своём git worktree, пусть пишут код одновременно. Composio гоняет 30 агентов в 40 worktrees. Ruflo — 60+ агентов с 5 протоколами консенсуса. Gastown — детище Стива Йегге (40+ лет в Amazon/Google) — 20-30 параллельных Claude Code.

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
| Парадигма | Массовый оркестратор | Sequential pipeline |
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

Разберём каждый из этих инструментов подробнее — понимание их подходов критично для обоснования решений bmad-ralph.

#### OpenCode: Go-рантайм от сообщества

OpenCode (opencode-ai/opencode) — Go-based terminal coding agent с 27K+ stars. Создан сообществом open-source разработчиков как альтернатива Claude Code, но без привязки к одному провайдеру. Поддерживает 75+ LLM-провайдеров — от Anthropic и OpenAI до Ollama и Groq.

Архитектурно OpenCode построен на Bubble Tea — Go-библиотеке для TUI (терминальных интерфейсов). Это даёт красивый интерактивный UI прямо в терминале: split-панели, syntax highlighting, session management. Но Bubble Tea тянет за собой десятки транзитивных зависимостей, что контрастирует с 3-dependency подходом bmad-ralph.

Ключевая идея OpenCode — адаптация Claude Code prompt для других моделей. Разработчики взяли структуру системного промпта Claude Code (~10000 токенов), сохранили формат и examples, но параметризовали под разные бэкенды. Это противоположность подхода Pi (strip everything) — OpenCode говорит: "Claude Code prompt работает, давайте портируем его на GPT-4o, Gemini Pro, Qwen".

Для bmad-ralph OpenCode интересен в двух аспектах. Во-первых, как потенциальный целевой рантайм: если bmad-ralph когда-нибудь станет runtime-agnostic (Growth feature), OpenCode — один из кандидатов. Во-вторых, как подтверждение: Go + terminal agent — работающая комбинация. OpenCode доказывает, что Go-экосистема достаточна для coding agents.

Но есть нюанс: OpenCode не имеет knowledge lifecycle, gates или review pipeline. Это чистый coding agent — получи задачу, сделай, верни результат. Оркестрация, качество, обучение — всё это на плечах пользователя. Именно эту "надстройку" и предоставляет bmad-ralph.

SQLite persistence — ещё одно отличие. OpenCode хранит сессии и конфиг в SQLite. Для интерактивного agent-а с историей сессий это имеет смысл. Для bmad-ralph (автономный pipeline, одна сессия за раз) — overengineering. Наш filesystem state (sprint-tasks.md, LEARNINGS.md, .ralph/*.json) проще и не требует CGO.

#### Aider: git как first-class citizen

Aider (aider-chat/aider) — самый популярный из минималистичных coding agents с 30K+ stars. Python, MIT license. Создатель — Paul Gauthier, бывший инженер в Google и Dropbox.

Главный принцип Aider: **git — это не побочный эффект, а основной механизм**. Каждое изменение автоматически коммитится. Каждый шаг трассируется через git log. Если что-то пошло не так — `git diff HEAD~1` показывает, что именно сделал агент, а `git revert HEAD` откатывает. Для bmad-ralph это прямая валидация нашего подхода: мы тоже используем git как основной канал трассировки (HeadCommit before/after, DiffStats, commit hash в sprint-tasks.md).

Aider ввёл концепцию **architect/editor split**: один LLM-вызов для планирования ("architect"), другой для редактирования ("editor"). Architect видит весь контекст и решает, что менять. Editor получает конкретную инструкцию и выполняет. Это напоминает Composio Planner/Executor, но на уровне одного агента. bmad-ralph делает аналогичное, но между сессиями: execute-сессия — это "editor", review-сессия — это "architect" (оценивает качество, решает что переделать).

**Repo Map** — одна из ключевых фич Aider. При каждом запросе Aider строит карту репозитория: какие файлы есть, какие классы/функции в них, как они связаны. Эта карта добавляется в контекст LLM. Стоимость: сотни-тысячи дополнительных токенов на каждый запрос. Альтернативный подход bmad-ralph: мы не строим repo map, а передаём только контекст текущей задачи из sprint-tasks.md + knowledge из LEARNINGS.md. Это дешевле, но менее информативно. Вопрос: стоит ли repo map своих токенов? Данных нет — Aider не публикует A/B тесты с repo map vs без.

**Watch Mode** — Aider отслеживает изменения в файлах и автоматически реагирует. Изменил файл вручную? Aider подхватит diff и предложит продолжить. Для bmad-ralph watch mode — потенциальная фича (в roadmap как Wave 3): re-trigger review после ручных правок.

#### Goose: корпоративный open-source от Block

Goose (block/goose) — Rust-based on-machine extensible agent от Block (бывший Square), переданный в Linux Foundation. 27K stars. Важен не столько технически, сколько стратегически: крупная финтех-компания с $85B market cap инвестирует в open-source coding agents. Это сигнал: автономные coding agents — не хайп, а инструмент enterprise-разработки.

Goose строит всё на **Extensions** (расширения через MCP) и **CRAB** (CI Retrieval Agent Bot) — агент, который автоматически парсит CI failures и создаёт fix-PR. CRAB концептуально идентичен Composio CI Failure Injection, но реализован как отдельный агент, а не как встроенный цикл.

Goose стал основой для **Goosetown** — phased orchestrator с тремя фазами: research → build → review. Goosetown по архитектуре ближе всего к bmad-ralph: последовательные фазы с разными ролями. Разница: Goosetown — Python-надстройка над Goose, bmad-ralph — Go CLI, оркестрирующий Claude Code. Goosetown параллелит внутри фаз (5-15 агентов), bmad-ralph — последовательно. Но философия одна: **фазы важнее параллелизма**.

#### Codex CLI: минимализм от OpenAI

Codex CLI (openai/codex) — Rust-based coding agent от OpenAI. 20K+ stars. Минимальный: терминальный интерфейс, встроенный sandbox (seatbelt на macOS, Landlock на Linux), auto-apply изменений.

Уникальная фича — **встроенный code review agent**: после генерации кода Codex автоматически запускает review-проход. Это напоминает execute→review цикл bmad-ralph, но внутри одной сессии, а не двух. Преимущество одной сессии: нет потери контекста между execute и review. Преимущество двух сессий (как у нас): чистота — review-сессия не "влюблена" в код, который написала.

Sandbox-подход Codex — полная противоположность Pi YOLO. Codex изолирует каждую сессию через OS-level sandboxing: на macOS — Apple Seatbelt (тот же механизм, что используют App Store приложения), на Linux — Landlock (kernel-level файловые ограничения). Для bmad-ralph это не актуально: мы оркестрируем Claude Code, у которого своя система permission modes. Двойной sandbox — overhead без пользы.

#### RA-Aid: ближайший философский родственник

RA-Aid — Research/Plan/Implement pipeline на LangGraph. Три чётких фазы:
1. **Research**: агент исследует кодовую базу, собирает контекст
2. **Plan**: агент составляет план изменений
3. **Implement**: агент выполняет план

Каждая фаза имеет собственный набор инструментов. Research-фаза может читать файлы и искать, но не может писать. Implement-фаза может писать, но не должна "исследовать" — план уже есть.

Это пожалуй философски ближайшее к bmad-ralph: последовательные фазы с разной ответственностью, strict separation of concerns. Разница фундаментальна: RA-Aid — standalone agent (одна LLM-сессия, 7 шагов), bmad-ralph — оркестратор (множество Claude Code сессий, human gates между ними). RA-Aid не имеет knowledge lifecycle, gates, budget control, stuck detection. Это однократный pipeline: получил задачу → research → plan → implement → готово. bmad-ralph — итеративный: задача за задачей, с обучением между итерациями.

#### Droid (Factory): лидер Terminal-Bench

Factory Droid — проприетарный coding agent, лидирующий на Terminal-Bench 2.0 (58.75% success rate). Использует специализированные sub-agents для разных фаз: analysis, planning, implementation, testing. Каждый sub-agent оптимизирован под свою задачу.

Droid подтверждает тезис: **специализация фаз работает лучше универсальности**. Один "делающий всё" агент хуже набора специализированных. bmad-ralph реализует ту же идею: execute-сессия специализирована на написании кода, review-сессия — на оценке качества. Каждая получает свой промпт, свой контекст, свой набор инструкций.

#### OpenCode vs Pi — спор подходов

HackerNews дискуссия показала: сообщество разделено. Pi ценят за philosophy и extensibility, OpenCode — за Go-производительность и количество провайдеров. OpenCode берёт Claude Code prompt и адаптирует, сохраняя структуру и examples. Pi идёт в противоположном направлении — strip everything.

Для bmad-ralph (Go, оркестрирует Claude Code) оба подхода дают insights. OpenCode подтверждает: Go — правильный язык для CLI-агентов, SQLite — не обязательна для персистенции (хотя OpenCode её использует, это не ключевое преимущество). Pi подтверждает: минимизм промптов работает, каждый токен должен доказать свою необходимость бенчмарком.

Ключевой вопрос из этого спора: **можно ли сократить промпты bmad-ralph без потери качества?** Pi говорит "да", OpenCode говорит "лучше не рисковать". Правда, вероятно, посередине: наши промпты (plan.md, review.md, execute.md) содержат domain-specific инструкции, которые нельзя убрать (они про atomicity, GATE density, file-count bundles), но generic boilerplate можно сжать. Это отдельная задача для оптимизации.

### Подходы к расширяемости: от нуля до 17 плагинов

Один из самых показательных аспектов ландшафта — как разные инструменты решают вопрос расширяемости. Здесь видна вся палитра подходов, от радикального отказа до enterprise-grade plugin systems.

#### Нулевая расширяемость: bmad-ralph

bmad-ralph не имеет plugin system, extension API, MCP-сервера или hook-механизма (кроме Claude Code hooks). Расширяемость реализуется через промпты: если хочешь изменить поведение execute-сессии — измени execute.md. Если хочешь добавить phase — добавь файл промпта и вызов в runner. Это не баг — это принцип: **три зависимости, нет plugin контракта, нет backward compatibility burden**.

Что это означает практически: когда нужно добавить новую фичу (например, CI integration), ты пишешь Go-код напрямую в runner/. Нет indirection через plugin interface, нет registration, нет dependency injection framework. Прямой код, прямые тесты, прямой вызов.

Минус очевиден: сторонние разработчики не могут расширять bmad-ralph без форка. Но для CLI-инструмента с target audience "один разработчик оркестрирует Claude Code" — это приемлемый trade-off. bmad-ralph не платформа, а инструмент.

#### Минимальная расширяемость: Pi Extensions

Pi предлагает четыре слоя расширяемости (Extensions, Skills, Templates, Themes), но все они — инъекции в один agent loop. Extension может зарегистрировать новый tool или hook, но не может изменить core агент loop. Skills — capability packages (markdown промпт + опциональный код). Templates — фрагменты system message. Themes — визуальные настройки TUI.

Красивая идея Pi: агент может создавать extensions для себя. Armin Ronacher (создатель Flask) попросил Pi написать `/answer`, `/todos`, `/review` — "none of this was written by me, it was created by the agent to my specifications." Самомодифицирующийся инструмент. Для bmad-ralph: если Claude может писать LEARNINGS.md (знания для себя), почему бы не давать ему писать prompt fragments для следующих сессий? Это уже частично реализовано: дистилляция генерирует ralph-*.md файлы, которые инжектируются в будущие промпты.

#### Максимальная расширяемость: Composio 8 Plugin Slots

Composio доходит до 8 заменяемых плагинов: Runtime, Agent, Workspace, Tracker, SCM, Notifier, Terminal, Lifecycle. Каждый плагин — TypeScript interface с конкретным контрактом. Хочешь Docker вместо tmux? Меняешь Runtime. Linear вместо GitHub? Меняешь Tracker.

Цена: 40K LOC TypeScript, 17 плагинов, 3288 тестов. Это работает для Composio (Series A, $29M, team of engineers). Для bmad-ralph (solo dev, 3 deps, ~8K LOC) — категорический overengineering. Один plugin interface = один контракт = backward compatibility burden навсегда.

#### MCP как расширяемость: Claude Code

Claude Code использует MCP (Model Context Protocol) для расширяемости. MCP-серверы предоставляют инструменты, ресурсы и промпты. bmad-ralph наследует эту расширяемость бесплатно: любой MCP-сервер, подключённый к Claude Code, доступен в bmad-ralph сессиях. Serena (code indexer), Figma, GitHub — всё работает через MCP.

Pi осознанно отказывается от MCP: "7-9% контекста на token overhead для редко используемых инструментов". Этот аргумент валиден для standalone agent, но не для оркестратора: bmad-ralph не платит за MCP tokens напрямую — это делает Claude Code.

#### Выводы по расширяемости

| Подход | Инструмент | LOC overhead | Plugin контракт | Backward compat burden |
|--------|-----------|-------------|----------------|----------------------|
| Zero | bmad-ralph | 0 | Нет | Нет |
| Minimal | Pi | ~2K | Hooks + tools | Низкий |
| Medium | Goose, Roo Code | ~5-10K | Extensions/Modes | Средний |
| Maximum | Composio | ~15-20K | 8 slot interfaces | Высокий |
| Inherited | bmad-ralph (via Claude Code) | 0 | MCP protocol | Нет (Anthropic-owned) |

bmad-ralph получает лучшее из двух миров: нулевой overhead на собственную plugin system + полная расширяемость Claude Code через MCP. Это не хитрость — это архитектурное решение: пусть Anthropic поддерживает MCP API, а мы сосредоточимся на оркестрации.

### Шесть топологий

Все 40+ инструментов используют шесть разных топологий:

1. **Hierarchical** — центральный координатор раздаёт задачи воркерам. Composio, Gastown, ccswarm, Agent Farm, Maestro Gemini. Координатор — single point of failure, но зато полный контроль над порядком выполнения. Это самый популярный паттерн: 5 из 11 основных систем используют его.

2. **Swarm / Task Pool** — агенты сами вытягивают задачи из пула. Ruflo, OMC в режиме Swarm. Нет единого координатора — пул задач и воркеры. Масштабируется хорошо (добавь воркера = больше throughput), но нет гарантий порядка. Подходит для независимых задач (массовый рефакторинг, code review sweep).

3. **Peer-to-Peer** — агенты общаются напрямую, без координатора. Claude Code Agent Teams, Agentrooms (@mention-based). Максимальная гибкость: любой агент может попросить помощи у любого другого. Но: O(N²) communication overhead, трудно отлаживать, непредсказуемое поведение. Agent Teams (от самого Anthropic) — первая нативная peer-to-peer реализация для Claude Code.

4. **CI-Ratchet** — если CI зелёный — мёржим. Хаос допустим, лишь бы CI не сломался. Multiclaude. Подход экстремальный: никакой координации, только green CI как gate. Работает когда CI покрывает все invariants. Ломается когда CI пропускает subtle bugs (а CI пропускает — всегда).

5. **Sequential Pipeline** — строгая последовательность: задача за задачей. bmad-ralph. Минимальная сложность, максимальная предсказуемость. Throughput = 1 задача за раз, но каждая задача проходит полный quality pipeline (execute → review → gate). Нет merge conflicts по определению — один агент, одна ветка.

6. **Phased Parallel** — последовательные фазы, внутри каждой — параллелизм. Goosetown, Overstory, Maestro Gemini (Design → Plan → Execute → Complete). Баланс между throughput и quality: фазы обеспечивают порядок, параллелизм внутри фаз — скорость. bmad-ralph двигается к этой топологии через двухфазное планирование.

Интересно, что bmad-ralph двигается от топологии 5 к топологии 6: двухфазная архитектура планирования (Phase 1 breadth -> Phase 2 depth с параллельными сессиями) — это именно Phased Parallel.

### Knowledge и Memory: кто помнит что

Пожалуй, самый недооценённый аспект AI-кодинг инструментов — как они работают с накопленными знаниями. Большинство оркестраторов вообще не решают эту проблему: каждая сессия начинается с нуля, без памяти о предыдущих ошибках и открытиях. Но несколько систем предлагают свои подходы, и их стоит разобрать.

#### Stateless (большинство)

Composio, Conductor, Agent Teams, Codex CLI, Cursor Background Agents — все stateless по отношению к знаниям. Каждая сессия получает задачу и контекст из кодовой базы. Никакой памяти о прошлых сессиях. Если агент вчера обнаружил, что yaml.v3 теряет данные при struct unmarshal — сегодня он наступит на те же грабли. Это work-around-ится через rich prompts и documentation, но это manual process, не automated.

Почему большинство не решают эту проблему? Потому что массовые оркестраторы оптимизируют throughput, не quality per task. Когда у тебя 30 агентов, каждый из которых делает одну PR — нет смысла передавать знания от одного к другому: они работают на разных частях кодовой базы. Знания одного агента бесполезны для другого.

#### RAG / Self-Learning: Ruflo

Ruflo (v3.5) имеет self-learning memory: LRU-кеш в SQLite, автоматическая кластеризация по тегам. Когда агент обнаруживает паттерн (например, "в этом проекте используется camelCase, не snake_case"), он записывает его в memory. При следующей задаче похожие записи подтягиваются через similarity search.

Проблема: нет кураторского контроля. Автоматическая кластеризация создаёт шум — полезные записи тонут в тривиальных наблюдениях ("файл X содержит 200 строк"). Нет дистилляции, нет бюджета, нет валидации stale записей. Это лучше, чем ничего, но это не knowledge management — это logging с поиском.

#### Seancing: Gastown

Gastown (Steve Yegge) использует Seancing — transfer контекста между агентами. Один агент завершил задачу? Его "осознание" (summary контекста) передаётся следующему. Красивая метафора, но технически это context injection, не persistent knowledge. Seancing не пережывает перезапуск orchestrator — это volatile, не durable.

#### Skills: Pi, Goosetown, Kilo Code

Несколько систем используют Skills — markdown-файлы с инструкциями, загружаемые по запросу. Pi Skills, Goosetown Skills, Kilo Code Skills. По сути это — статические документы, написанные человеком. Агент может их прочитать, но не может их создавать или обновлять автоматически.

Это ближе к knowledge management, но без автоматизации: человек пишет skill, агент его использует. Нет feedback loop. Если агент обнаружил новый паттерн — он не может записать его как skill без участия человека.

#### Cross-Agent Memory: Memorix и Grov

Memorix — первый инструмент, решающий проблему потери знаний при смене AI tool. MCP-сервер, работающий across 10 IDE (Cursor, Windsurf, Claude Code, Codex, Copilot и др.). Агент записывает memory item, другой агент (возможно, в другом IDE) читает его.

Grov идёт дальше: вместо простых facts сохраняет **reasoning chains**. Если Claude однажды решил проблему определённым способом (и это сработало), Grov кеширует весь путь рассуждений. При похожей задаче — подставляет proven reasoning path.

Оба инструмента решают persistence across tools. bmad-ralph решает persistence across sessions — это смежная, но другая проблема.

#### Full Knowledge Lifecycle: bmad-ralph

bmad-ralph — единственный из 40+ инструментов с полным замкнутым циклом знаний:

1. **Extract**: Claude записывает открытия в LEARNINGS.md (после execute)
2. **Validate**: os.Stat проверяет что файлы из references ещё существуют (при загрузке)
3. **Inject**: валидные записи подставляются в промпт следующей сессии (два канала: system prompt + user prompt)
4. **Distill**: при заполнении бюджета Claude сжимает, категоризирует и дедуплицирует записи
5. **Crash-safe**: WAL-подобный intent file гарантирует consistency при crash

Это compound engineering: каждая следующая задача выполняется в контексте всех предыдущих открытий. При 200 задачах за sprint кумулятивный эффект огромен — агент "знает" весь проект, не потому что прочитал все файлы, а потому что последовательно накопил domain-specific инсайты.

Почему никто больше не делает так? Вероятная причина: полный lifecycle требует sequential pipeline. В массовом оркестраторе (30 параллельных агентов) shared LEARNINGS.md — это race condition. Concurrent write, concurrent distill, merge conflicts на knowledge files. Либо массовый параллелизм, либо knowledge lifecycle — выбирай одно. bmad-ralph выбрал knowledge.

#### Сравнение подходов к knowledge

| Подход | Инструмент | Persistence | Auto-extract | Auto-distill | Validation | Cross-session |
|--------|-----------|-------------|-------------|-------------|------------|--------------|
| Stateless | Composio, Conductor | Нет | Нет | Нет | Нет | Нет |
| RAG | Ruflo | SQLite | Да | Нет | Нет | Да |
| Seancing | Gastown | Volatile | Да | Нет | Нет | Частично |
| Skills | Pi, Goosetown | Files | Нет (manual) | Нет | Нет | Да |
| Cross-agent | Memorix, Grov | MCP | Да | Нет | Нет | Да |
| Full lifecycle | bmad-ralph | Files + WAL | Да | Да | Да (os.Stat) | Да |

bmad-ralph — единственный с автоматической дистилляцией и валидацией stale записей. Это не случайное преимущество — это архитектурное решение, вытекающее из sequential pipeline. В мире массовых оркестраторов такой подход невозможен.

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
2. **Human gates** — у большинства массовых оркестраторов отсутствуют. Логично: если у тебя 30 параллельных агентов, ты не можешь апрувить каждую задачу вручную. Но без gates — compounding error rate.
3. **Cost control** — только bmad-ralph и OMC. При $100/час (Gastown) или $50-200/час (Composio) это критично.
4. **CI auto-fix** — только Composio и Gastown. Остальные полагаются на LLM review или ручные проверки.

### Основные тренды

Шесть трендов, которые определяют ландшафт:

**Параллелизм как главная ценность.** 7 из 11 систем в сводной матрице имеют параллельность >1 (Composio, Overstory, Gastown, Conductor, Ruflo, Goosetown, OMC), и большинство из них используют git worktree для изоляции. Worktree стал де-факто стандартом. Claude Code уже имеет встроенную поддержку через флаг `--worktree`. VS Code добавил worktree support в июле 2025. Superset IDE (март 2026) запускает 10+ параллельных агентов через worktrees. Crystal запускает параллельные Claude Code и Codex sessions. Множественные blog-посты на Medium, DEV Community, tech blogs за 2025-2026 называют worktrees "secret weapon" для параллельного AI-кодинга.

**Конвергенция массовых и последовательных подходов.** Массовые оркестраторы добавляют quality gates (Composio CI auto-fix). Последовательные pipeline добавляют параллелизм (bmad-ralph v2 wave execution). Zenflow формализует Execute -> Review как RED/GREEN/VERIFY. Maestro Gemini имеет 4-phase workflow, близкий к bmad-ralph pipeline. Различия между классами размываются.

**Стоимость как ограничитель.** Gastown тратит $100/час. Agent Teams от Anthropic — $7.80 за задачу ($20K за C-компилятор из 100K строк). При 60 агентах у Ruflo стоимость непредсказуема. Enterprise-масштаб: LLM spending $8.4B в первой половине 2025; 40% enterprise тратят >$250K/год на LLM. Budget control перестаёт быть nice-to-have и становится критической фичей. Из 40+ инструментов только bmad-ralph и OMC имеют хоть какой-то cost control.

**Knowledge management как differentiator.** Из 40+ систем полный knowledge lifecycle (extract -> distill -> inject) имеет только bmad-ralph. Memorix решает смежную проблему (persistence across tools), Grov кеширует reasoning chains, SuperClaude инжектирует behavioral instructions — но ни один не имеет полного цикла с бюджетной дистилляцией и WAL-подобным crash recovery. Ruflo имеет self-learning memory (LRU + SQLite), но это автоматическая кластеризация без кураторского контроля. Gastown Seancing — transfer контекста, но без дистилляции. Kilo Code Memory Bank — shared state, но без extraction из review.

**Cross-model verification — новый тренд.** MCO и Zenflow демонстрируют: одна задача, отправленная нескольким моделям параллельно, даёт +20% code correctness (Zenflow internal data). Claude пишет код, GPT/Gemini критикует — blind spots одной модели компенсируются другой. Для bmad-ralph это потенциально полезно в review pipeline.

**Spec-driven coordination.** Augment Intent и Zenflow SDD показывают: shared specification как coordination mechanism, не просто task list. Наш sprint-tasks.md уже играет эту роль — Intent показывает, что этот подход масштабируется.

---

## Часть II: Как устроен bmad-ralph

### Что это вообще такое

bmad-ralph — Go CLI утилита, которая оркестрирует сессии Claude Code для автономной разработки. Один агент, последовательно выполняющий задачи из sprint-tasks.md. После каждой задачи — review отдельной Claude-сессией, human gate (если включён), knowledge extraction. В Части I мы показали, что среди 40+ инструментов bmad-ralph занимает уникальную нишу: это не массовый оркестратор (как Composio или Ruflo) и не runtime (как OpenCode или Pi), а sequential quality pipeline с полным knowledge lifecycle.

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

Три внешние зависимости: cobra (CLI framework, стандарт Go), yaml.v3 (конфигурация), fatih/color (цветной вывод). Всё остальное — стандартная библиотека Go. Это конкретное преимущество: CGO_ENABLED=0 go build работает на всех платформах (linux/darwin/windows, amd64/arm64). goreleaser собирает 4 бинарника за секунды. Binary ~10MB, не ~50MB как у проектов с SQLite или Bubble Tea TUI. Аудит безопасности — 3 пакета, а не 300. Обновление зависимостей — 3 `go get -u`, а не dependency hell. В Части III (паттерн 3: "SQLite State") мы подробно разбираем, почему при добавлении зависимостей нужна осторожность, а в Разделе 7.5 рассматриваем, когда эти зависимости всё-таки оправданы.

Для сравнения (подробнее — Часть I, "Сводная сравнительная матрица"): Ruflo (60+ агентов) — TypeScript monorepo с 5800+ коммитами. OpenCode — 95K GitHub stars, но его TUI тянет десятки транзитивных зависимостей. Composio — 40K LOC TypeScript, 17 плагинов. Pi — 7 npm пакетов с lockstep-версионированием. bmad-ralph — 3 зависимости и ~8K LOC Go.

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

Вот самая уникальная фича bmad-ralph — то, чего нет ни у одного из 40+ конкурентов (см. Часть I, "Knowledge и Memory: кто помнит что" и сравнительную таблицу подходов к knowledge). Knowledge lifecycle — это замкнутый цикл знаний из четырёх фаз.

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

Результат: knowledge lifecycle гарантирует, что каждая следующая сессия Claude "помнит" уроки предыдущих. При 200 задачах за sprint — это колоссальный кумулятивный эффект. Но нужно понимать ограничение: lifecycle работает только при длительном использовании на одном проекте. На коротком спринте (1-3 дня) LEARNINGS.md ещё пустой, distillation не триггерится — это "недостаток #8" (bootstrap problem, разобран ниже). Для сравнения: Ruflo использует RAG-кеш в SQLite без кураторского контроля, Gastown — volatile Seancing, Memorix — cross-agent MCP memory (подробнее — Часть I, таблица "Сравнение подходов к knowledge").

### Human Gates: как feedback injection меняет поведение

Система human gates — это не 6 отдельных gate-типов, а 6 точек в execute loop, где может быть показан gate prompt. Из 11 основных систем в сводной матрице (Часть I) human gates per-task есть только у bmad-ralph. Composio и Conductor ограничиваются PR review (post-factum), Overstory — Tier 4 gates, а у большинства массовых оркестраторов gates отсутствуют вовсе (при 30 параллельных агентах ручное подтверждение каждой задачи нереалистично).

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

Review — не просто "ещё одна Claude-сессия". Это multi-cycle pipeline с progressive escalation. Для сравнения: Composio полагается на CI auto-fix (84.6% success rate), Zenflow формализует Execute → Review как RED/GREEN/VERIFY с cross-model verification, а большинство массовых оркестраторов вообще не имеют automated review (подробнее — Часть I, "Composio: как работает" и "Подробный разбор Composio" в Части III). Недостатки нашего подхода (review без детерминированной валидации — недостаток #7) закрываются CI Failure Injection (Раздел 5.2, дорожная карта Волна 1).

- **Cycle 1**: minimum severity = LOW, full findings budget, standard model
- **Cycle 2**: minimum severity = MEDIUM, reduced findings budget
- **Cycle 3+**: minimum severity = HIGH, incremental diff (only changes since last cycle), high effort level, previous findings text injected as context

**Hydra detection**: если findings count не уменьшается 2+ cycles подряд -> escalate от light model (Sonnet) к standard model (Opus). Предотвращает ситуацию "исправляем A -> ломаем B -> исправляем B -> ломаем A".

**Model routing**: `selectReviewModel()` выбирает light model (Sonnet) для маленьких diff, standard model (Opus) для больших diff, GATE задач, hydra escalation, high-effort cycles. Экономит 20-50% на review сессиях.

### Двухфазное планирование: от sprint-tasks.md к DAG эпиков

Текущее планирование однофазное: `ralph plan` получает входные документы (requirements, architecture), одна Claude-сессия генерирует sprint-tasks.md, отдельная Claude-сессия ревьюит (atomicity, file-count bundles, GATE density). При issues — retry с feedback injection. Max retries — auto-accept. Среди конкурентов подобную фазность имеют Maestro Gemini (4-phase workflow: Design → Plan → Execute → Complete) и Goosetown (research → build → review) — см. Часть I, "Топологии оркестрации".

Спроектированная (но ещё не реализованная) двухфазная архитектура добавляет уровень:

**Phase 1 (Breadth)**: Claude генерирует epic_plan.md — YAML frontmatter с DAG зависимостей между эпиками + shared files + Markdown body.

**Phase 2 (Depth)**: Worker pool (sync.WaitGroup + channels) запускает параллельные Claude-сессии per-epic. Каждый эпик получает контекст из Phase 1, зависимости из DAG, и генерирует свою часть sprint-tasks.md.

Topo sort: Kahn's algorithm (~30 строк Go) определяет волновой порядок — эпики без зависимостей = одна волна, эпики зависящие от первой волны = вторая волна, и так далее.

Три режима:
- `bmad` — multi-document (PRD, architecture, epics), роли PO/Architect/Dev
- `single` — один документ с requirements
- `auto` — если > 50 FR -> двухфазный, иначе однофазный

`ralph run --epics` (задуман, не реализован): волновой порядок, задачи последовательно внутри волны. Параллельное выполнение задач = Growth feature, требует git worktree isolation для каждого параллельного агента.

Это эволюция bmad-ralph от топологии 5 (Sequential Pipeline) к топологии 6 (Phased Parallel): последовательные фазы, внутри каждой — потенциальный параллелизм. Та самая конвергенция массовых и последовательных подходов, которую мы видим как тренд во всей экосистеме (см. Часть I, "Основные тренды").

### Filesystem как state store: почему это правильно сейчас

bmad-ralph хранит всё состояние в файлах:
- sprint-tasks.md — задачи и их статус
- LEARNINGS.md — накопленные знания
- review-findings.md — временный артефакт между execute и review
- .ralph/distill-state.json — состояние дистилляции (6 полей, JSON)
- .ralph/distill-intent.json — WAL для дистилляции

Нет SQLite, нет базы данных, нет ORM. Просто `os.ReadFile` + `os.WriteFile`.

Почему это работает? Потому что один агент, последовательно. Нет concurrent access — нет race conditions. Нет миграций схемы. Git diff показывает каждое изменение state — полная трассировка бесплатно.

Альтернатива SQLite (как у Ruflo, Overstory, AMUX) потребовала бы: новую зависимость (нарушение правила 3 deps), CGO_ENABLED=0 несовместим с mattn/go-sqlite3 (а modernc.org/sqlite — 500K+ строк чистого Go), sprint-tasks.md перестаёт быть source of truth. Для одного последовательного агента с 5 файлами state — это категорический overengineering (подробнее — Часть III, паттерн 3: "SQLite State" и Часть III, паттерн 7: "Git-Backed State").

Но при переходе к параллельному выполнению (Growth feature с worktrees) filesystem state станет bottleneck: concurrent write в LEARNINGS.md, concurrent read/write sprint-tasks.md, thread safety MetricsCollector. Это сознательный trade-off: простота сейчас, рефакторинг потом — когда параллелизм реально понадобится. Варианты миграции к SQLite и альтернативы рассмотрены в Разделе 7.5 ("Встроенная база данных вместо текстовых файлов").

### Stuck Detection: два механизма против зацикливания

**consecutiveNoCommit** — счётчик, который инкрементируется, когда HEAD до == HEAD после session.Execute (Claude не сделал commit). Сбрасывается при успешном коммите. При threshold: inject feedback "No commit in last N attempts. Consider a different approach." Не терминирует loop — только информирует Claude.

**SimilarityDetector** — Jaccard similarity на скользящем окне. Отслеживает `DiffStats.Packages` — список пакетов, затронутых каждым diff. Скользящее окно (FIFO), average pairwise Jaccard across all pairs. "warn" level: feedback "Recent changes are very similar". "hard" level: emergency gate.

Зачем два механизма? Они ловят разные проблемы. consecutiveNoCommit ловит "Claude думает, но не делает" (пустые сессии). SimilarityDetector ловит "Claude делает, но одно и то же" (зацикливание на одних файлах). Вместе они покрывают оба паттерна застревания. Среди конкурентов: Composio полагается на CI failure loop (зацикливание ловится через повторяющиеся CI failures), Overstory использует tiered watchdog (3 уровня мониторинга), Ruflo — timeout-based circuit breaker. Мы отклонили Tiered Watchdog (Часть III, паттерн 6) как избыточный для текущего масштаба.

### Crash Recovery: WAL-подобная устойчивость

Три механизма recovery:

1. **RecoverDirtyState**: git restore при dirty tree после crash.
2. **RecoverDistillation**: intent file (WAL) с phase=backup/write/commit. При backup -> rollback. При write/commit -> complete.
3. **ResumeExtraction**: перед retry после failed execute — `claude --resume <sessionID>` для захвата WIP из прерванной сессии в LEARNINGS.md.

Идея intent file заимствована из WAL (Write-Ahead Log) баз данных. Перед началом операции записываем intent: "я собираюсь сделать X". Если crash — при restart смотрим intent и либо завершаем операцию, либо откатываем. Простой, надёжный паттерн без внешних зависимостей. Для сравнения: Beads использует git-backed state (каждое изменение — коммит), LangGraph — checkpointing, Composio — явный state machine с 7 состояниями и PostgreSQL/SQLite backend. Мы отклонили Git-Backed State (Часть III, паттерн 7) как избыточный — текущий WAL-подход проще и уже покрывает crash recovery лучше, чем у 15 из 19 конкурентов. Дорожная карта (Раздел 6, Волна 3) предусматривает расширение crash recovery для параллельного runner.

### Архитектурные недостатки bmad-ralph: честный взгляд

Прежде чем обсуждать, что НЕ нужно менять и что нужно заимствовать, разберём слабые места текущей архитектуры. Эти недостатки — не "теоретические проблемы", а конкретные ограничения, которые проявляются при реальном использовании.

#### 1. Нулевая параллельность = бутылочное горлышко throughput

bmad-ralph выполняет одну задачу за раз. При 50 задачах в sprint-tasks.md и среднем времени ~15 минут на задачу (execute + review + gate) — это 12.5 часов чистого времени. Composio с 30 параллельными агентами теоретически проходит те же 50 задач за ~30 минут (если задачи независимы).

Да, sequential pipeline даёт quality per task. Но throughput — это тоже quality: если sprint занимает 3 дня вместо 3 часов, feedback loop растягивается, приоритеты могут измениться, stakeholders теряют терпение.

Двухфазное планирование (Phase 1 breadth → Phase 2 depth) частично решает это для `ralph plan`, но `ralph run` остаётся строго последовательным. Git worktree isolation (Growth backlog) — необходимый шаг, не nice-to-have. Заимствование: Раздел 5.1 (Git Worktree Isolation), перестройка: Раздел 7.6 ("Параллельный запуск задач").

#### 2. Claude Code lock-in — жёсткая привязка

bmad-ralph жёстко привязан к Claude Code через 4 API-специфичных механизма:
- `--append-system-prompt` (knowledge injection Channel 1)
- `--resume` (ResumeExtraction — уникальная Claude Code фича)
- `--output-format json` (структурированный парсинг: SessionID, tokens, cost)
- `--dangerously-skip-permissions` (автономный режим)

Ни один из этих флагов не имеет эквивалента в Codex CLI, OpenCode, Pi или Gemini CLI. Если Anthropic изменит Claude Code API (а они делают breaking changes — Pi был создан именно из-за "constant changes to Claude Code's toolset and system prompts disrupting workflows") — bmad-ralph ломается.

Composio и Overstory решили эту проблему через pluggable runtime abstractions. MCO отправляет задачу нескольким рантаймам параллельно. bmad-ralph — single vendor dependency без fallback.

Это не значит, что нужно немедленно абстрагироваться (см. Часть III, паттерн 2 — Runtime Abstraction). Но это реальный risk, который нужно отслеживать. Минимальный mitigation: session.go уже инкапсулирует вызов Claude Code — если потребуется адаптер для другого рантайма, менять нужно один файл. Долгосрочный путь: перестройка "Прослойка для работы с разными средами выполнения" (Раздел 7.6), которая сделает bmad-ralph runtime-agnostic подобно Overstory.

#### 3. Отсутствие CI integration — слепая зона качества

Composio достигает 84.6% auto-fix rate через CI Failure Injection. bmad-ralph не запускает CI вообще. Review-сессия ловит стилистические и архитектурные проблемы, но не ловит:
- Реальные test failures (review читает код, не запускает тесты)
- Lint violations (если golangci-lint не в PATH — а на WSL его нет)
- Build errors на других платформах (cross-compilation issues)
- Integration test failures

Это серьёзный gap. LLM review — probabilistic, CI — deterministic. LLM может пропустить type error; CI никогда не пропустит. Composio показал, что CI feedback loop работает лучше LLM review для определённого класса проблем (84.6% auto-fix rate — см. "Подробный разбор Composio" в Части III). Zenflow дополняет review cross-model verification (Claude критикует код GPT). Это приоритет #1 для заимствования (подробнее в Части IV, раздел 5.2; реализация через `os/exec.CommandContext` — Раздел 6, Волна 1).

#### 4. Filesystem state не масштабируется

Сейчас состояние — 6 файлов (`sprint-tasks.md`, `LEARNINGS.md`, `review-findings.md`, `.ralph/distill-state.json`, `.ralph/distill-intent.json`, `.ralph/metrics-*.json`). Для одного последовательного агента это работает.

Но при добавлении любого параллелизма (worktree isolation, Wave 3) — filesystem state становится race condition. Два агента параллельно пишут в LEARNINGS.md? Concurrent write. Два агента читают sprint-tasks.md и берут одну задачу? Duplicate work. MetricsCollector accumulates per-task data? Not thread-safe.

Composio решает это через structured state machine (7 состояний, transitions, PostgreSQL/SQLite backend). LangGraph решает через checkpointing. AMUX хранит состояние в SQLite с kanban-доской. bmad-ralph пока не имеет ответа на эту проблему — и это blocker для параллельного runner. Варианты решения: Раздел 7.5 ("Встроенная база данных") и Раздел 7.6 ("Явный автомат состояний").

#### 5. Monolithic runner — растущая сложность

`runner/runner.go` — самый большой файл в проекте. Execute loop содержит: retry logic, stuck detection, similarity detection, budget checking, gate prompting, feedback injection, knowledge extraction, metrics recording, crash recovery. Всё в одном цикле.

Composio делает каждый из этих аспектов отдельным plugin slot (Lifecycle, Runtime, Notifier — 8 заменяемых слотов, см. "Подробный разбор Composio" в Части III). Goosetown разносит фазы по отдельным orchestrators. Maestro Gemini использует 12 subagents.

Для bmad-ralph это пока не критично (8K LOC), но каждая новая фича (CI integration, model routing, watch mode) добавляет ещё одну ответственность в runner. Без декомпозиции runner станет God Object. Частичное решение: перестройка "Хуки жизненного цикла" (Раздел 7.6), которая выносит cross-cutting concerns из основного цикла.

#### 6. Нет observability в реальном времени

Composio имеет dashboard на `localhost:3000`. Claude Squad — tmux-панели с live output. Даже Pi показывает streaming output.

bmad-ralph в режиме `--yes` (автономия) — чёрный ящик. Ты запускаешь `ralph run`, идёшь пить кофе, возвращаешься через час — и видишь только summary. Что происходило между задачами? Сколько retry было? Где застрял? Ответы — только в JSON run report (если дочитаешь до конца).

Structured observability (OpenTelemetry spans, Prometheus metrics) решает эту проблему без dashboard — через стандартные инструменты. Это приоритет для Wave 2 (подробнее в Части IV, раздел 5.4; реализация через JSONL → OTel — Раздел 6, Волна 2; промышленный уровень — Раздел 7.5, "Наблюдаемость промышленного уровня"). Мы осознанно отклонили Dashboard/TUI (Часть III, паттерн 9) как ~45K LOC overhead, не оправданный для CLI-утилиты.

#### 7. Review без детерминированной валидации

Review в bmad-ralph — это LLM-сессия с промптом review.md. Это probabilistic: одна и та же кодовая база может получить разные findings в разных review сессиях. Claude может пропустить bug, может придраться к стилю, может зациклиться (hydra).

Composio CI Failure Injection (84.6% auto-fix — "Подробный разбор Composio" в Части III) и Zenflow RED/GREEN/VERIFY дополняют LLM review детерминированной валидацией: тесты прошли или нет, lint чист или нет, build зелёный или нет. Это не замена LLM review, а дополнение — два слоя валидации вместо одного. Связано с недостатком #3 (отсутствие CI) — решение в Разделе 5.2 и Волне 1 дорожной карты (Раздел 6).

#### 8. Knowledge lifecycle — bootstrap problem

LEARNINGS.md начинает пустым. Дистилляция триггерится при приближении к бюджету (200 строк). На коротком проекте (1-3 дня, 10-20 задач) LEARNINGS.md ещё полупустой, дистилляция не срабатывает, ralph-*.md не генерируются. Knowledge lifecycle — это долгосрочная инвестиция, которая окупается на 50+ задачах.

Ни один конкурент не решает эту bootstrap problem напрямую. Но несколько систем предлагают косвенные подходы: Roo Code — pre-populated Skills для типичных стеков, SuperClaude — behavioral instruction injection, Memorix — cross-agent memory (знания одного проекта доступны в другом). bmad-ralph мог бы предлагать starter LEARNINGS.md для Go/TypeScript/Python проектов — seed knowledge до начала sprint. Это отдельная задача, не покрываемая заимствованиями из Части IV (см. маппинг "недостаток → заимствование" в начале Части IV).

#### Что из этого следует

Эти 8 недостатков группируются в три категории:

**Можно исправить заимствованием** (Часть IV): CI integration (#3, #7), observability (#6), model routing (cost optimization). Это тактические улучшения, не архитектурные перестройки.

**Потребует архитектурных изменений** (Growth): параллелизм (#1), state management (#4), runner decomposition (#5). Это Wave 3, 6-12 месяцев.

**Осознанные trade-offs** (мониторить): Claude Code lock-in (#2), bootstrap problem (#8). Не исправлять, а отслеживать risk.

---

# Часть III: Почему НЕ надо менять архитектуру

> Части I и II описали ландшафт и устройство bmad-ralph, включая 8 честных архитектурных недостатков. Теперь разберём, почему при всех этих недостатках **радикальная** перестройка архитектуры — плохая идея. Недостатки нужно исправлять инкрементально (Часть IV), а не через переписывание фундамента.

Мы вычленили 10 архитектурных паттернов из конкурентов, которые bmad-ralph мог бы перенять целиком. Каждый рассмотрен с цифрами и данными. Вердикт: **как фундаментальную перестройку — не надо, но конкретные элементы из некоторых паттернов — да** (см. Часть IV).

Это не означает, что паттерны плохие. Они плохие *как замена фундамента для bmad-ralph*. Но из каждого можно извлечь тактическое улучшение. Разница
существенная. Молоток — отличный инструмент, но им не стоит закручивать шурупы.

Ниже — развёрнутое объяснение по каждому паттерну: что это, кто так делает,
и почему нам не подходит.

---

## 1. Массовая/роевая оркестрация — 30-60 параллельных агентов

### Что это простым языком

Представь, что вместо одного программиста ты нанял 30 фрилансеров и дал им
один проект. Каждый работает в своей копии репозитория, каждый пишет код
одновременно. В конце дня все 30 пушат свои ветки, и ты мержишь.

Звучит как мечта менеджера. На практике — кошмар.

### Кто это делает

**Composio** — флагманский массовый оркестратор. 30 агентов, 40 git worktrees,
TypeScript monorepo на 40K строк, 17 плагинов, 3288 тестов. Проект Prateek
Karnal из Composio (Series A, $29M). За 8 дней (с помощью 30 агентов) собрали
себя из 2500 строк bash-скриптов.

**Gastown** — детище Steve Yegge (40+ лет в Amazon/Google). 20-30 параллельных
Claude Code. $100/час burn rate. Сам создатель признаёт: "it's not ready yet".
Один из ранних пользователей описал агента как "murderous rampaging Deacon" —
агент, который ломает всё вокруг себя.

**Ruflo** — 60+ агентов с 5 протоколами консенсуса (включая BFT — Byzantine
Fault Tolerance, алгоритм для распределённых баз данных). TypeScript monorepo,
5800+ коммитов. 215 MCP tools. Это уже не утилита, это операционная система
для AI-кодинга.

### Почему не подходит для bmad-ralph

**Исследование Google Research (декабрь 2025)** — ключевое:

> "Using multiple agents, in any configuration, reduced overall performance
> by huge amounts, ranging between 39% and 70%."

Падение производительности 39-70% по сравнению с одним агентом. Не на 5%, не
на 10% — на 39-70%. Причина: при ограниченном token budget несколько агентов
тратят бюджет на координацию (tool discovery, role negotiation), а не на
решение задачи. Message density насыщается при ~0.39 сообщений/ход — дальше
агенты генерируют redundancy, а не новую информацию.

Google сформулировал **правило 45%**: если один агент решает задачу с точностью
>= 45%, он *всегда* лучше нескольких агентов на последовательных задачах.

А bmad-ralph — это по определению последовательный pipeline: задача -> код ->
тест -> review -> gate -> следующая задача. Массовый запуск агентов здесь — это forced parallelism
на sequential pipeline. Это как пытаться ускорить сборку автомобиля на конвейере,
поставив 30 рабочих на одну станцию вместо одного.

**Compounding errors.** CodeRabbit проанализировал 8.1 миллионов pull requests
и обнаружил: AI-код содержит в 1.7 раза больше багов, чем человеческий. Но
это средний множитель. По категориям:

- Алгоритмические/бизнес-логика ошибки: **2.25x**
- Некорректная конкурентность: **2.29x**
- Ошибки конфигурации: **~2x**
- Обработка ошибок: **~2x**
- Уязвимости безопасности: **2.74x**

Один агент генерирует 1.7x ошибок. N параллельных агентов без cross-review =
1.7^N потенциальных конфликтных ошибок. При N=10: ~200x baseline error rate
в worst case. CI ловит синтаксические проблемы, но семантические — нет.

**METR Study (июль 2025, рецензированное)** добавляет:

> "Developers using AI tools take 19% longer to complete issues —
> while believing they are 20% faster. A 39-percentage-point perception gap."

Это 16 опытных разработчиков на крупных open-source проектах (22K+ stars,
1M+ LOC). Даже один AI-агент с human review замедляет. Массовый запуск 30 агентов без
review = каскадная катастрофа.

**Cost explosion.** Gastown: $100/час. При 8-часовом рабочем дне = $800/день =
$16000/мес. Solo dev бюджет: обычно $200-500/мес. Два-пять часов работы
Gastown = месячный бюджет. А bmad-ralph тратит $5-50 за sprint.

**Merge conflicts.** При N параллельных агентах, каждый из которых может
затронуть M "горячих" файлов (config, routing, registry) — потенциальных
конфликтных пар: N*(N-1)/2 = O(N^2). При N=20: до 190 пар. Gastown решает
это выделенным merge-агентом ("Refinery"), который сам может генерировать
ошибки, создавая meta-compounding: ошибки при merge ошибочного кода.

Вот простая аналогия. Если один повар готовит обед — он контролирует процесс.
Если 30 поваров готовят один обед одновременно без координации — будет хаос
и несъедобная еда, причём дороже, чем у одного повара.

---

## 2. Runtime Abstraction — поддержка 7+ AI-рантаймов

### Что это простым языком

Идея такая: а давайте не привязываться к Claude Code. Давайте сделаем
абстракцию, чтобы можно было подключить Pi, Codex, Gemini CLI, OpenCode,
Aider — кого угодно. Один интерфейс `AgentRuntime`, под ним 7 адаптеров.
Красиво, гибко, extensible.

### Кто это делает

**Overstory** — мультиагентная платформа с `AgentRuntime` interface для 7+
рантаймов: Claude Code, Pi, OpenCode, Codex, Gemini CLI, Sapling, Copilot.
Каждый адаптер реализует spawning, config deployment, guard enforcement,
readiness detection, transcript parsing.

**Ralph TUI** — аналогичный подход с agent adapters для Claude, OpenCode,
Factory Droid, Gemini. Менее зрелый, но та же идея.

### Почему не подходит для bmad-ralph

Тут классический случай того, что Joel Spolsky в 2001 году назвал
"architecture astronautics":

> "When you go too far up, abstraction-wise, you run out of oxygen.
> Sometimes smart thinkers just don't know when to stop."

Jeff Atwood (Coding Horror) добавил:

> "The hallmark of an architecture astronaut is that they don't solve
> an actual problem — they solve something that appears to be the
> template of a lot of problems."

bmad-ralph глубоко интегрирован с Claude Code. Вот конкретный список
привязок:

- `--append-system-prompt` — инжекция feedback и knowledge. Это Claude-specific
  флаг, у Codex его нет, у Gemini CLI — свой механизм.
- `--resume` — возобновление прерванных сессий. Уникальная фича Claude Code.
- `--dangerously-skip-permissions` — автономный режим. Другие рантаймы
  называют это по-разному (Pi: YOLO by default, Codex: `--yes`).
- Все промпты (plan.md, review.md, execute.md) написаны для Claude — с учётом
  его capabilities, tool набора (Write, Read, Edit, Bash, Glob, Grep),
  thinking patterns.
- Knowledge lifecycle (LEARNINGS.md extraction + distillation + injection) —
  завязан на Claude Write tool.

Абстрагировать runtime = абстрагировать ВСЮ бизнес-логику. Это эквивалентно
полной переписке проекта.

**Правило трёх (Rule of Three):** не абстрагируй, пока нет 3 реальных use case.
У bmad-ralph один use case — Claude Code. Абстракция для одного случая — это
не абстракция, это лишний слой.

> "You first write code to solve your specific, immediate problems,
> and only then do you look for the abstractions."

Каждый рантайм имеет уникальные quirks. bmad-ralph уже борется с WSL/NTFS
quirks (CRLF hooks, go.exe paths, USERPROFILE vs HOME). Абстракция не
устраняет эту сложность — она прячет её за красивым интерфейсом, а потом
вылезает в самый неожиданный момент.

Цена абстракции: тесты нужны для каждого рантайма × каждую фичу = комбинаторный
взрыв. Один баг в abstraction layer ломает ВСЕ рантаймы одновременно. А
одного production-пользователя на каждом из 7 рантаймов ещё нет.

ROI: усилия очень высокие (рефакторинг session/, переписка промптов, адаптеры),
impact — низкий (только Claude используется реально). Итого: отрицательный ROI.

---

## 3. SQLite для хранения состояния

### Что это простым языком

Вместо Markdown и JSON файлов хранить всё в базе данных SQLite. Атомарные
транзакции, structured queries, concurrent access через WAL mode. Звучит
профессионально.

### Кто это делает

**Ruflo** — 12 таблиц SQLite для всего: агенты, задачи, консенсус, память.
**Overstory** — SQLite WAL-mode для inter-agent mail (1-5ms latency).
**AMUX** — SQLite kanban с UUID-based сессиями.

### Почему не подходит для bmad-ralph

Начнём с арифметики. bmad-ralph хранит состояние в:

- `sprint-tasks.md` — статус задач (Markdown checkboxes)
- `review-findings.md` — результаты review (Markdown)
- `LEARNINGS.md` — база знаний (Markdown)
- `.ralph/distill-state.json` — тайминг дистилляции (JSON)
- `.ralph/distill-intent.json` — WAL для distillation (JSON)
- `.ralph/metrics-*.json` — метрики (JSON)

Шесть файлов. Для шести файлов предлагается добавить реляционную базу данных.

Проблема номер один: **правило 3 зависимостей**. bmad-ralph намеренно
ограничивает себя тремя внешними зависимостями: cobra (CLI), yaml.v3
(конфигурация), fatih/color (цветной вывод). Это конкретное преимущество:
`CGO_ENABLED=0 go build` работает на всех платформах, бинарник ~10MB,
аудит безопасности — 3 пакета, обновление — 3 `go get -u`. SQLite — это
четвёртая зависимость, причём тяжёлая.

Проблема номер два: **CGO**. Стандартная Go-обёртка SQLite (mattn/go-sqlite3)
требует CGO. А `CGO_ENABLED=0` — обязательное условие для goreleaser, который
собирает бинарники для linux/darwin/windows, amd64/arm64. Альтернатива —
pure-Go реализация (modernc.org/sqlite), но это 500K+ строк сгенерированного
кода. Для инструмента, который хранит 6 файлов.

Проблема номер три: **человекочитаемость**. sprint-tasks.md можно открыть в
любом текстовом редакторе, посмотреть статус, подправить руками. Это не
теоретическое удобство — это реальный workflow: пользователь видит прогресс
прямо в редакторе, без dashboard и SQL-клиентов. Git diff показывает каждое
изменение статуса.

Проблема номер четыре: **пропорциональность**. Ruflo использует 12 SQLite
таблиц для 60+ агентов. Это оправдано — 60 агентов создают реальную
конкурентность, которая нуждается в транзакционной изоляции. Один
последовательный агент bmad-ralph не создаёт никакой конкурентности.

Аналогия: это как ставить промышленный сервер баз данных для записной книжки.
Технически возможно. Практически абсурдно.

---

## 4. Inter-Agent Messaging — почтовая система для агентов

### Что это простым языком

Агенты общаются друг с другом через message bus. Один агент говорит: "Я
взял файл config.go, не трогайте". Другой отвечает: "Понял, работаю с
runner.go". Как Slack для AI.

### Кто это делает

**Claude Code Agent Teams** — нативный `team_message()` для peer-to-peer
обмена. Агенты общаются напрямую, без координатора.

**Overstory** — SQLite WAL-mode mail с typed protocol. Каждое сообщение
типизировано: file-lock, finding, budget-update.

**AI Maestro** — AMP protocol для multi-machine mesh. 80+ агентов на
нескольких машинах.

**Agentrooms** — координация через @mentions. Агенты общаются текстовыми
упоминаниями, как в чате.

### Почему не подходит для bmad-ralph

Это самый короткий аргумент из десяти.

bmad-ralph запускает одного агента за раз. Один. Последовательно.

Messaging нужен, когда есть кому писать и кому читать. Когда агент один —
он пишет себе. Это как установить корпоративный мессенджер на компьютер
человека, который работает один в кабинете.

Файловая система *уже* является единственным каналом коммуникации: агент
читает sprint-tasks.md, пишет review-findings.md. При одном агенте конфликтов
доступа нет by design.

Теоретически, при переходе к параллельному runner (Growth backlog) messaging
становится полезным. Но даже тогда — append-only Town Wall (паттерн из
Goosetown) проще полноценного mailbox. Просто файл, куда все пишут в конец,
с mutex. Не нужен ни SQLite, ни typed protocol, ни message bus.

Вердикт: зависимость от паттерна, которого у нас нет (параллельный runner).
Чистый over-engineering.

---

## 5. Distributed Consensus (Raft/BFT) — голосование для одного

### Что это простым языком

Raft — это алгоритм распределённого консенсуса. Его придумали для
распределённых баз данных, чтобы несколько серверов могли договориться,
какая запись правильная. BFT (Byzantine Fault Tolerance) — ещё сложнее:
работает даже если часть узлов врёт или сошла с ума.

Некоторые массовые оркестраторы используют эти алгоритмы для координации
AI-агентов.

### Кто это делает

**Ruflo** — 5 протоколов консенсуса, включая BFT. 60+ агентов "голосуют"
за решения.

**Overstory** — использует элементы FIFO merge queue, которая концептуально
близка к ordered consensus.

### Почему не подходит для bmad-ralph

Google SRE Book формулирует:

> "Use distributed consensus algorithms ONLY for operations where consistency
> is required across multiple nodes."

Solo dev на одной машине = zero nodes. Zero nodes to coordinate = zero need
for consensus.

Вот аналогия. Raft требует минимум 3 нод для кворума. Кворум — это
"большинство голосует за решение". Если ты один — за кого голосовать?
Это как организовать референдум для одного человека. Да, ты можешь
поставить избирательную урну, бюллетень, комиссию из самого себя,
наблюдателя (тоже себя). Формально всё корректно. Практически —
ты мог просто принять решение.

Даже "простой" Raft — это ~30 страниц формальной спецификации: leader
election, log replication, membership changes. Для CLI tool, который
записывает статус задачи в YAML файл.

Что достаточно для bmad-ralph:

- `sync.Mutex` — для однопроцессного CLI
- YAML файл — для persistence
- Git commits — для audit trail

Всё. Три строки описания вместо 30 страниц спецификации.

---

## 6. Tiered Watchdog — трёхуровневый мониторинг здоровья

### Что это простым языком

Tiered watchdog — это система мониторинга с эскалацией. Tier 0: daemon
проверяет heartbeat ("агент жив?"). Tier 1: AI triage ("что пошло не так?").
Tier 2: monitor agent ("глубокая диагностика"). Tier 3: зовём человека.

### Кто это делает

**Overstory** — полноценная 3-tier система. Daemon мониторит heartbeat каждого
агента, при отсутствии — AI triage пытается понять проблему, если не
справляется — monitor agent проводит глубокую диагностику, если и он не
справляется — escalation к человеку.

### Почему не подходит для bmad-ralph

bmad-ralph уже имеет всё необходимое для обнаружения проблем:

- **Stuck detection:** `consecutiveNoCommit` — счётчик итераций без коммита.
  Если агент крутится, но ничего не коммитит — это stuck. Работает.
- **Loop detection:** Jaccard similarity — сравнивает output текущей итерации
  с предыдущей. Если слишком похожи — агент зациклился. Работает.
- **Budget circuit breaker:** 80% бюджета — warning, 100% — emergency stop.
  Работает.
- **Human gates (G1-G6):** escalation к человеку на каждой задаче. Работает.

Tiered watchdog решает проблему мониторинга *множества* агентов. Когда у тебя
30 параллельных воркеров, ты не можешь следить за каждым лично — нужна
автоматизированная система эскалации.

Когда у тебя один агент — ты и есть watchdog. Stuck detection + Jaccard +
budget breaker + human gate = достаточно.

Watchdog-daemon предполагает tmux/отдельный процесс, что не переносимо на
Windows. Tier 1 AI triage тратит дополнительные токены на диагностику,
которую и так делает review-сессия.

Аналогия: ставить систему видеонаблюдения из 12 камер в однокомнатной
квартире. Можно, но ты и так видишь всю комнату из любой точки.

Пересмотреть при переходе к параллельному runner. До тех пор — не нужен.

---

## 7. Git-Backed State (Beads) — состояние через git commits

### Что это простым языком

Beads — паттерн из Gastown. Вся координация через git commits. Каждый агент
создаёт "bead" — пустой коммит с метаданными в structured commit message.
При crash — `git log` восстанавливает полное состояние системы. Элегантно:
git уже хранит историю, зачем придумывать свой persistence?

### Кто это делает

**Gastown** — Beads: каждое изменение состояния = git commit. При crash —
прочитай git log, восстанови state machine.

**Goosetown** — упрощённая версия Beads.

### Почему не подходит для bmad-ralph

Потому что текущий crash recovery уже работает лучше, чем у 15 из 19
проанализированных конкурентов.

Вот что есть сейчас:

- **RecoverDistillation** — проверяет intent file (phase="backup"|"write"|"commit"),
  выполняет rollback или завершает pending renames
- **RecoverDirtyState** — `git restore` через `GitClient.RestoreClean()`
- **ResumeExtraction** — `claude --resume` для возобновления прерванной сессии
- **DistillState** — JSON persistence в `.ralph/distill-state.json`
- **IntentFile** — WAL-подобный механизм для атомарности distillation

Это покрывает три основных crash-сценария: прерванная дистилляция, грязное
git-состояние, прерванная сессия. Каждый сценарий проверен в production.

Beads предлагает заменить это на git-based persistence. Преимущества Beads:
атомарность (git commit атомарен), версионирование (вся история в git log),
распределённость (git replicates). Но:

- Git history pollution — каждое изменение состояния = пустой коммит.
  Вместо чистой истории "feat: add parser" видишь сотни "bead: task-3-start",
  "bead: task-3-complete", "bead: distill-phase-backup".
- Parsing git log messages — хрупко. Один невалидный commit message ломает
  всё восстановление.
- Переписка работающего кода. IntentFile + DistillState работают. Они
  протестированы. У них есть coverage. Замена ради эстетики — антипаттерн.

Правило: не переписывай работающий recovery ради модного паттерна. Если
дом не горит, не надо менять пожарную сигнализацию на более красивую.

---

## 8. Полная автономия / Brownian Ratchet — "мусор — это нормально"

### Что это простым языком

Brownian ratchet — философия из multiclaude (Dan Lorenc, CEO Chainguard).
Идея: запусти N агентов параллельно, CI = односторонний клапан (ratchet).
Каждый PR, проходящий CI, мержится автоматически. "Most PRs can be garbage,
but the improvements accumulate." Хаос допустим, лишь бы CI не сломался.

> "Redundant work is cheaper than blocked work."

### Кто это делает

**Multiclaude** — CI-first approach. 5-15 параллельных агентов. Auto-merge
при зелёном CI. Без human review.

**Gastown** — похожая философия, но с merge-агентом (Refinery) как
дополнительным качественным слоем.

### Почему не подходит для bmad-ralph

Пять причин, и каждая самодостаточна.

**1. Ограниченный бюджет.** Brownian ratchet работает при неограниченных
ресурсах — неважно, что 70% работы в мусор, если ресурсы бесплатные. При
$200-500/мес бюджете на API, 70% wasted PRs = $140-350 выброшенных денег.
bmad-ralph контролирует каждый доллар через budget circuit breaker.

**2. Sequential dependency chains.** Если задача B зависит от задачи A,
запускать 5 агентов на задачу B бессмысленно — все 5 блокируются на A.
A bmad-ralph pipeline — это по определению последовательные зависимости.

**3. Семантическая корректность.** CI ловит синтаксические ошибки (компиляция,
lint), но не семантические. Gastown сам признаёт проблему "auto-merged failing
tests". Ratchet пропускает код, который компилируется, но делает не то.

Google DORA Report 2025:

> "90% AI adoption increase correlates with 9% climb in bug rates,
> 91% increase in code review time, and 154% increase in PR size."

**4. Архитектурная когерентность.** 5 агентов, решающих одну задачу 5 разными
способами, создают 5 архитектурных стилей в одном проекте. CI не проверяет
consistency of design. Через месяц codebase — лоскутное одеяло.

**5. Cognitive load на ревьювера.** Один человек должен review все PRs от
20 агентов. 20 PRs x 5 мин review = 100 мин. Если 70% garbage — 70 мин на
review мусора. Это два часа потраченного времени, которое METR уже показало
как 19% замедление.

Аналогия: метод Brownian ratchet — это как стрелять из дробовика в мишень
и радоваться, что хотя бы одна дробинка попала в десятку. Технически — да,
попадание есть. Практически — ты потратил весь заряд.

bmad-ralph делает ровно наоборот: один выстрел из винтовки с прицелом
(review + human gate + knowledge injection). Меньше throughput, но каждый
выстрел — в цель.

---

## 9. Dashboard/TUI — визуальный интерфейс

### Что это простым языком

Вместо CLI с текстовым выводом — красивый интерфейс. Kanban-доска с
колонками "Working", "Pending", "Review", "Merge". Графики, метрики,
real-time мониторинг. Как Jira, но для AI-агентов.

### Кто это делает

**Composio** — web dashboard на localhost:3000. 4 kanban lanes, интеллектуальная
аналитика (какой PR блокирует другие, какой CI failure — flaky test), агент
предлагает decisions, а не raw data.

**AMUX** — TUI с kanban в SQLite, headless API, десятки сессий.

**Claude Squad** — Go-based TUI для управления множественными терминальными
агентами. Каждый агент в отдельном tmux pane.

**OpenCode** — 95K GitHub stars, Bubble Tea TUI, 75+ провайдеров.

**Google Antigravity** — Mission Control IDE, визуальный координатор агентов.

### Почему не подходит для bmad-ralph

**CLI по дизайну.** bmad-ralph — это CLI утилита. Не IDE, не web app, не
desktop app. Это осознанное решение, не ограничение. CLI = zero frontend deps,
zero browser deps, zero UI framework deps. Работает в любом терминале, на
любой машине, через SSH.

**Overhead.** OpenCode использует Bubble Tea TUI — это десятки транзитивных
зависимостей. Pi имеет собственный pi-tui (дифференциальный рендеринг, ANSI,
IME support). Composio dashboard — full React web app. Оценка: добавление
TUI к bmad-ralph = ~45K строк кода overhead. Текущий bmad-ralph — ~8K строк.
TUI больше, чем весь проект.

**Один агент.** Dashboard полезен, когда мониторишь 30 параллельных агентов.
Тебе нужно видеть, кто где, кто застрял, где конфликт. Один последовательный
агент не нуждается в kanban-доске — его прогресс виден в sprint-tasks.md
(Markdown checkboxes) и в терминальном выводе.

**Метрики.** bmad-ralph уже имеет `MetricsCollector` (Go structs) — per-session
token tracking, latency, cost estimation. Данные доступны как JSON. Визуализация —
внешний инструмент (jq, gnuplot, whatever). Не нужно встраивать chart library
в CLI утилиту.

**UX цена.** TUI съедает терминальный scrollback (Armin Ronacher критиковал
это в OpenCode). Pi-tui решает проблему через собственный differential
rendering, но это отдельная библиотека. bmad-ralph — headless: запустил,
ушёл, вернулся, прочитал результат. TUI требует, чтобы ты сидел и смотрел.

Весь UI bmad-ralph — это stdin/stdout для human gates (approve/reject/edit).
Это правильный уровень интерфейса для инструмента, который работает
автономно.

---

## 10. Vibecoding — 225K строк без тестов

### Что это простым языком

Vibecoding — термин, появившийся в 2025: давай AI напишет всё, а мы не
будем особо проверять. "It vibes." 25% стартапов YC Winter 2025 имеют 95%+
AI-generated кодбейзы.

### Кто это делает

Множество проектов, которые используют AI-агентов без review pipeline,
без human gates, без knowledge lifecycle. Gastown 40K строк за 8 дней.
Ruflo 5800+ коммитов. Composio self-built за 8 дней.

### Почему философски несовместимо с bmad-ralph

bmad-ralph — это *анти-vibecoding*. Вся архитектура построена вокруг идеи,
что AI-код нужно проверять, исправлять, и учиться на ошибках.

**GitClear (211M строк кода, 2020-2024):**

- Refactoring упал с 25% до 10% изменений (60% снижение)
- Code duplication вырос с 8.3% до 12.3%
- Code churn (ревизия в течение 2 недель): 3.1% -> 5.7%
- 2024 — первый год, когда copy/paste превысил refactoring

**Масштаб проблемы:**

- 42% компаний отказались от AI-инициатив в 2025 (2x рост vs 2024)
- 80% AI-проектов не достигают целей
- 75% tech-компаний ожидают moderate-to-severe technical debt к 2026

> "Rescue engineering will be the hottest discipline in tech in 2026."

Vibecoding создаёт техдолг, который кто-то будет разгребать. bmad-ralph
создаёт knowledge — 142 паттерна в `.claude/rules/`, извлечённые из code
reviews 29 историй. Каждая следующая AI-сессия лучше предыдущей, потому
что агент получает конденсированный опыт всех предыдущих reviews.

Это не vibecoding. Это методичная, контролируемая, кумулятивная разработка.
Медленнее — да. Но код не нужно будет "спасать" через год.

Важная оговорка: **142 правила в `.claude/rules/` — это артефакт
dev-процесса, не фича утилиты**. bmad-ralph не продаёт "142 правила" как
product feature. Это побочный эффект того, что каждое code review
извлекает уроки и сохраняет их. Пользователь bmad-ralph получит свои
правила, свои паттерны, свой кумулятивный опыт — специфичный для его
проекта.

---

## Подробный разбор Composio: мощь, которую не нужно копировать

Composio Agent Orchestrator — наиболее зрелый массовый оркестратор на март 2026.
Разберём подробно, почему при всей его мощи bmad-ralph не должен его копировать.

### Что впечатляет

**84.6% CI success rate с self-correction.** Во время собственной разработки
Agent Orchestrator прошёл через 41 CI failure across 9 branches — все 41 были
self-corrected агентами. Один dashboard redesign прошёл через 12 CI
failure->fix циклов подряд. Это реально впечатляет: агент падает, читает
лог ошибки, чинит, пушит, и так 12 раз до победы.

**40 worktrees.** Пул worktrees больше числа агентов — переиспользование,
hot standby. Dashboard показывает 35 сессий одновременно в разных фазах.

**4-lane dashboard.** Working -> Pending -> Review -> Merge. Не просто
пассивное отображение — оркестратор сам является AI-агентом, который
интерпретирует состояние системы.

**Plugin-архитектура.** 8 заменяемых слотов: Runtime, Agent, Workspace,
Tracker, SCM, Notifier, Terminal, Lifecycle. Всё через TypeScript interface
и `PluginModule`. Хочешь Jira вместо GitHub — меняешь один плагин.

**Self-improvement loop.** Система логирует performance, запускает
retrospectives, определяет какие промпты дают лучший код. Цикл: agents
build features -> orchestrator observes -> adjusts management -> agents
build better features.

### Почему bmad-ralph не должен копировать

**Разные product classes.** Composio и bmad-ralph решают разные проблемы:

| | Composio | bmad-ralph |
|---|----------|------------|
| Вопрос | "Как сделать 50 задач за ночь?" | "Как сделать каждую следующую задачу лучше?" |
| Оптимизация | Throughput | Кумулятивное качество |
| Стоимость | $50-200/час | $5-50/sprint |
| Human involvement | PR review (post-factum) | Per-task gate (pre/post) |
| Knowledge | Stateless (нет lifecycle) | Extract -> Distill -> Inject |
| Целевая аудитория | Команды 10+ инженеров | Solo dev / малые команды |

Копировать 30 параллельных агентов Composio для solo dev — это как
купить автобус для ежедневных поездок на работу. Автобус мощнее
велосипеда, но для одного человека велосипед эффективнее.

**Composio не имеет knowledge lifecycle.** Каждый агент начинает "с нуля"
(если не считать CLAUDE.md в репо). Нет extract -> distill -> inject цикла.
Нет per-task human gates. Нет budget control. 30 агентов генерируют 30 PRs,
но не учатся на своих ошибках.

bmad-ralph, с одним агентом, за 29 reviewed историй накопил 142 паттерна
качества. Composio за 8 дней self-building — ноль паттернов. 40K строк кода
с 3288 тестами, но без кумулятивной памяти.

**Координационный overhead Composio съедает преимущество параллелизма.**
По данным Google Research, multi-agent degradation = 39-70% для последовательных
задач. Composio Planner пытается декомпозировать на независимые sub-tasks,
но не все задачи поддаются такой декомпозиции. При 30 агентах без human gates
каждый агент может внести subtle bug, который не ловится CI.

**tmux dependency.** Composio runtime = tmux. На Windows (WSL) это работает,
но не тестировано. bmad-ralph работает на Windows через WSL/NTFS с
протестированными quirks (CRLF hooks, go.exe paths). Portability — реальное
преимущество.

### Что стоит заимствовать

Не архитектуру, а конкретные идеи:

1. **CI failure injection** — самая ценная идея Composio. Низкая сложность,
   высокая ценность. bmad-ralph может запускать `go test ./...` после execute,
   и при failure инжектировать лог в следующую итерацию через
   `--append-system-prompt`. Это не массовая оркестрация, это enhancement к sequential pipeline.

2. **Reactions-архитектура** — event-driven responses на внешние события.
   Идея для будущих gates: автоматическая реакция на GitHub CI status.

3. **Git worktree isolation** — уже в Growth backlog bmad-ralph. Но не 40
   worktrees, а 2-4 для волнового параллелизма в двухфазном планировщике.

---

## Подробный разбор Pi: что общего, что разного

Pi от Mario Zechner — полная противоположность Composio: минимализм как
религия. И именно поэтому Pi ближе по духу к bmad-ralph, чем любой массовый
оркестратор.

### Что общего

**Минимализм.** Pi: 4 инструмента, <1000 токенов system prompt.
bmad-ralph: 3 зависимости, ~8K LOC. Оба проекта осознанно отказываются
от раздутой архитектуры.

**CLI-first.** Pi — terminal agent. bmad-ralph — CLI утилита. Оба работают
в терминале, без IDE, без browser, без desktop app.

**File-based plans.** Zechner сознательно отказался от встроенного plan mode
в пользу markdown-файлов. bmad-ralph использует sprint-tasks.md. Pi
валидирует этот подход.

**YAGNI.** Zechner: "If I don't need it, it won't be built". bmad-ralph:
правило 3 зависимостей, без SQLite, без runtime abstraction. Одна философия.

**Скептицизм к AI hype.** Zechner: "Nobody knows yet how to do this properly.
We are all just throwing shit at the wall, declaring victory, while secretly
crying." bmad-ralph: per-task human gate, review каждой задачи, knowledge
extraction из ошибок. Оба проекта не верят, что AI "просто работает".

### Что разного

**Pi — runtime. bmad-ralph — orchestrator.** Pi *является* coding agent
(конкурирует с Claude Code). bmad-ralph *оркестрирует* Claude Code. Разные
слои стека.

| | Pi | bmad-ralph |
|---|---|---|
| Роль | Coding agent | Agent orchestrator |
| Конкурирует с | Claude Code, Codex, OpenCode | Composio, Gastown, OMC |
| Запускает LLM | Напрямую (20+ провайдеров) | Через Claude Code CLI |
| Язык | TypeScript | Go |
| Расширяемость | Extensions, Skills, Templates | Knowledge lifecycle |

**Pi отвергает MCP.** Zechner считает MCP "7-9% контекста на token overhead
для редко используемых инструментов". bmad-ralph работает через Claude Code,
который активно использует MCP. Отказ от MCP для bmad-ralph бессмыслен —
это решение Claude Code, не наше.

**Pi — YOLO security.** Никаких permissions, sandbox бессмысленен при наличии
bash. bmad-ralph оркестрирует автономные сессии — gates и permission boundaries
необходимы.

**Pi — multi-provider.** 20+ LLM-провайдеров, context handoff между
провайдерами mid-session. bmad-ralph привязан к Claude Code. Это осознанный
trade-off: глубокая интеграция с одним рантаймом vs поверхностная с семью.

### Что заимствовать из Pi

1. **Минимизация промптов.** Pi доказал, что <1000 токенов достаточно для
   coding agent. Для bmad-ralph: пересмотреть plan.md и review.md на предмет
   redundancy. Каждый токен промпта должен доказать свою необходимость.

2. **Session branching.** Pi позволяет branch-and-rewind сессий. Для bmad-ralph
   аналог — git checkpoint перед каждой фазой (уже есть в runner).

---

## 22 новых инструмента ПОДТВЕРЖДАЮТ стратегию bmad-ralph

Вторая волна исследования добавила 22 новых инструмента к 19 из первой.
Что показательно: **все 22 решают ту же проблему — throughput — а не quality**.

### Claude Squad, Agent Farm, MCO — throughput tools

**Claude Squad** — Go-based TUI для управления множественными сессиями Claude
Code. Каждый агент в отдельном tmux pane с worktree. Популярный, простой,
удобный. Но: session manager, не quality manager. Нет review, нет knowledge,
нет gates.

**Agent Farm** — Python, 20+ параллельных Claude Code агентов с lock-based
координацией. Специализация: sweep-паттерн (массовое применение правил ко
всем файлам). Полезно для bulk operations, но нет per-task quality control.

**MCO (Multi-CLI Orchestrator)** — единственный инструмент, фокусирующийся
на cross-agent consensus. Одна задача отправляется Claude + Codex + Gemini
параллельно, результаты агрегируются. Интересно, но это не quality — это
diversity of opinion.

### Паттерн: все увеличивают пропускную способность

Вот что делают новые инструменты:

| Инструмент | Что делает | Quality control |
|-----------|-----------|----------------|
| Claude Squad | Параллельные tmux сессии | Нет |
| Agent Farm | Lock-based parallel agents | CI only |
| Agentrooms | @mention координация | Нет |
| Symphony of One | MCP coordination hub | Нет |
| MCO | Cross-model consensus | Diversity, не quality |
| Maestro Gemini | 12 subagents, 4-phase | Phase gates, но нет knowledge |
| Amp | Oracle + subagents | Auto-escalation |
| Cursor Background | 8 parallel + cloud VMs | Async, нет per-task review |

Ни один из 22 не имеет:

- Knowledge lifecycle (extract -> distill -> inject)
- Per-task human gates с feedback injection
- Budget circuit breaker с per-task cost tracking
- Similarity-based loop detection (Jaccard)

Это подтверждает стратегическое позиционирование bmad-ralph: рынок
насыщен throughput tools. Quality tools — дефицит.

### Memorix и Grov — knowledge trend

Два интересных проекта:

**Memorix** — cross-agent memory через MCP, работающая across 10 IDE.
Первый инструмент, решающий проблему потери знаний при смене AI tool.
Но: persistence across *tools*, не across *sessions*. bmad-ralph решает
persistence across sessions с lifecycle (extract -> distill -> inject).

**Grov** — shared reasoning memory поверх Claude Code. Не просто факты,
а цепочки рассуждений. Если Claude однажды решил проблему определённым
способом, Grov кеширует reasoning path.

Оба подтверждают: knowledge management становится differentiator. Из 40+
систем полный knowledge lifecycle (extract -> distill -> inject) имеет
только bmad-ralph.

---

## Cross-model verification (MCO/Zencoder) — интересно, но не сейчас

### Что это

Идея: одна задача отправляется нескольким моделям параллельно. Claude пишет
код, GPT критикует. Или наоборот. Blind spots одной модели компенсируются
другой.

### Кто делает

**MCO** — fan-out: одна задача -> Claude + Codex + Gemini. Результаты в
JSON, SARIF, PR-ready Markdown. Wall-clock time = slowest agent.

**Zencoder Zenflow** — RED/GREEN/VERIFY loops. Cross-model verification:
Claude критикует код, написанный GPT (и наоборот). +20% code correctness
по internal данным.

### Почему пока не для bmad-ralph

**Привязка к Claude Code.** bmad-ralph запускает claude CLI как subprocess.
Для cross-model нужно запускать ещё codex CLI или gemini CLI. Это ещё два
рантайма, каждый со своими quirks, flags, output format. Без runtime
abstraction (которую мы отклонили в паттерне 2) это нереализуемо чисто.

**Cost.** Каждая задача стоит в 2-3 раза дороже — два-три вызова вместо
одного. При budget control это критично.

**Промпты.** Все промпты bmad-ralph написаны для Claude. Переписывать
review.md для GPT или Gemini — отдельный проект.

**Но идея ценная.** Если когда-либо bmad-ralph получит runtime abstraction
(а это может случиться при реальном use case для второго рантайма), cross-model
verification для review pipeline — первый кандидат на реализацию. Claude
пишет код, другая модель ревьюит — это снижает blind spots.

Конкретно Zenflow показывает +20% code correctness. Это ненулевая величина.
Но она получена из internal данных Zencoder, не из рецензированного
исследования. И 20% correctness при удвоении стоимости — спорный ROI.

Вердикт: записать в Growth backlog. Не реализовывать до появления
runtime abstraction.

---

## Итоговая таблица отклонённых паттернов

| # | Паттерн | Главный аргумент | Ключевое доказательство |
|---|---------|-----------------|------------------------|
| 1 | Массовая/роевая оркестрация | 39-70% degradation на sequential tasks | Google Research 2025 |
| 2 | Runtime Abstraction | YAGNI — один рантайм, вся логика привязана | Spolsky: architecture astronauts |
| 3 | SQLite State | 3 deps rule, CGO, 6 файлов != database | Правило пропорциональности |
| 4 | Inter-Agent Messaging | Один агент, некому писать | Логическая невозможность |
| 5 | Distributed Consensus | Solo dev = 0 нод для консенсуса | Google SRE Book |
| 6 | Tiered Watchdog | Stuck detection уже работает | Достаточность существующего |
| 7 | Git-Backed State | Текущий recovery лучше 15/19 конкурентов | Working code > elegant code |
| 8 | Brownian Ratchet | 70% wasted work при ограниченном бюджете | METR -19%, CodeRabbit 1.7x |
| 9 | Dashboard/TUI | CLI by design, ~45K LOC overhead | Zero frontend deps |
| 10 | Vibecoding | Философская несовместимость | GitClear: 60% drop in refactoring |

---

## Главный вывод

bmad-ralph дифференцируется через **глубину quality pipeline** (knowledge
lifecycle, human gates, cost observability), а не через **ширину
параллелизма** (массовая оркестрация, роевые алгоритмы, peer-to-peer).

Рынок насыщен инструментами для throughput. Claude Squad, Agent Farm, MCO,
Composio, Gastown, Ruflo — все решают "как запустить больше агентов
одновременно". Ни один не решает "как сделать каждую следующую сессию
лучше предыдущей".

Текущая архитектура правильная:

1. **Sequential pipeline** — оптимален по данным Google Research
2. **Single agent per task** — 39-70% эффективнее multi-agent на sequential work
3. **Human gate** — единственный надёжный способ предотвратить compounding errors
4. **3 зависимости** — портируемость, аудируемость, простота
5. **Filesystem state** — человекочитаемо, git-trackable, zero overhead
6. **Knowledge lifecycle** — уникальная в экосистеме feature

Что стоит заимствовать (selective adoption, не architectural change):

- **CI failure injection** — enhancement к sequential pipeline, не массовая оркестрация
- **Model routing (Ecomode)** — оптимизация стоимости, не architectural change
- **Git worktree isolation** — в Growth backlog для 2-4 worktrees, не 40

Всё остальное — architecture astronautics для данного масштаба проекта.

---

_Источники: Google Research (VentureBeat/Fortune), METR arXiv:2507.09089,
CodeRabbit State of AI Code, Google DORA 2025, GitClear 211M LOC,
LinearB 8.1M PRs, Google SRE Book, Raft Paper (Ongaro & Ousterhout 2014),
Joel Spolsky "Architecture Astronauts" (2001/2008), Jeff Atwood "Coding Horror",
Chainguard/Gastown, Composio/Agent Orchestrator, Pi/mariozechner.at,
missed-analogs.md (22 new tools), architectural-patterns-analysis.md (10 patterns)._

---

# Часть IV: Что взять, дорожная карта и выводы

> Из 40+ проанализированных инструментов мы выбрали 8 конкретных фич, которые усилят bmad-ralph без потери его архитектурных преимуществ.

В Части II мы выявили 8 архитектурных недостатков bmad-ralph. В Части III — показали, что 10 радикальных перестроек не решают эти недостатки, а создают новые. Теперь — конструктивная часть: конкретные заимствования из конкурентов, которые **точечно закрывают выявленные недостатки**.

Вот прямая связь "недостаток → заимствование":
- **Недостаток #1** (нулевая параллельность) → **5.1 Git Worktree Isolation**
- **Недостаток #3** (нет CI integration) → **5.2 CI Failure Injection** (из Composio)
- **Недостаток #6** (нет observability) → **5.4 Structured Observability**
- **Недостаток #7** (review без детерминизма) → **5.2 CI Failure Injection** + **5.8 Review Routing**
- **Недостаток #5** (monolithic runner) → решается косвенно через **5.3 Model Routing** (выделение concern)
- **Недостаток #4** (filesystem state) → решается при реализации **5.1 Worktree** (concurrent state)
- **Недостаток #2** (Claude Code lock-in) и **#8** (knowledge bootstrap) → не закрываются заимствованиями; митигируются перестройками "на вырост" (Раздел 7.6: прослойка сред выполнения) и отдельной задачей (starter LEARNINGS.md templates)

Критерий отбора: фича попадает в список, если (a) у неё есть доказанный эффект с конкретными цифрами, (b) она реализуема без новых зависимостей, и (c) она усиливает существующую архитектуру, а не ломает её.

---

# Раздел 5: Что СТОИТ взять из конкурентов

## 5.1 Git Worktree Isolation

### Что это и кто так делает

Git worktree — механизм, позволяющий иметь несколько рабочих деревьев одного
репозитория одновременно. Каждое дерево — собственная ветка, собственная копия
файлов, но общий `.git/` object store. Это lightweight: создание worktree занимает
секунды, не минуты как полный clone.

По нашему анализу 19 оркестраторов, **7 из 11 систем массовой оркестрации** используют worktrees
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

**Как запускать CI:** через `os/exec.CommandContext` — запуск внешней команды (make test, npm test, go test ./...) с контролем таймаута и захватом вывода (stdout + stderr). Вывод CI подаётся агенту через `--append-system-prompt` для автоисправления. Это тот же механизм, что у Composio, но без их TypeScript обёртки — прямой вызов shell-команды.

**Альтернативы реализации CI:**
- *Shell-команда (выбранный вариант):* `ci_command: "make test"` в конфиге. Просто, универсально, работает с любым CI-стеком. Минус: нет структурированного разбора ошибок (только текст).
- *Встроенный `go test` парсер:* разбор JSON-вывода `go test -json`. Даёт структурированные данные (какой тест упал, на какой строке). Минус: работает только для Go, а утилита должна быть языко-независимой.
- *GitHub Actions / GitLab CI интеграция:* запуск CI через API платформы. Даёт реальный CI-пайплайн, но требует аутентификацию, сеть, API-клиент. Слишком сложно для первой итерации; можно добавить позже через хуки (Раздел 7.6, перестройка 2).

**Как работает timeout:** `context.WithTimeout` оборачивает context сессии. При превышении лимита `cmd.Process.Kill()` останавливает процесс Claude Code. Контекст с таймаутом — стандартный паттерн Go, никаких внешних библиотек.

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

**Как работает маршрутизация:** эвристическая, на основе характеристик задачи. Короткая задача (описание до N строк, без слов "архитектура", "рефакторинг") → дешёвая модель (Sonnet/Haiku). Сложная задача → дорогая модель (Opus). При двух подряд неудачах дешёвой модели — автоматическое переключение на дорогую. Это тот же принцип, что RouteLLM (ICLR 2025), но без обученного классификатора — простые правила на старте, усложнение потом.

**Альтернативы маршрутизации:**
- *Эвристика по описанию задачи (выбранный вариант):* regex/keyword matching. Просто, предсказуемо, 0 зависимостей. Минус: грубое разделение, ошибается на нетипичных задачах.
- *Обученный классификатор (RouteLLM):* ML-модель оценивает сложность запроса. Точнее, но требует дополнительную модель-классификатор и данные для обучения. Для нашего масштаба — избыточно.
- *Маршрутизация по результату предыдущих запусков:* если задачи такого типа раньше решались дешёвой моделью — направляй туда. Требует историю запусков (SQLite из Раздела 7.5 или JSON-метрики из Раздела 5.4). Хороший кандидат для второй итерации.

**Связь с Разделом 7.6:** маршрутизация моделей работает в рамках одного провайдера (Claude Code, разные модели через `--model`). Маршрутизация *сред выполнения* (Claude Code vs Codex vs Pi) — это другой уровень, описанный в Разделе 7.6, перестройка 4. Первое не требует второго.

**Пакеты:** runner/ (selection logic), config/ (fields + defaults)

**Estimated effort:** 3 дня = 1-2 stories

### Structured Observability

**Что делать:**
- Расширить MetricsCollector: TaskTrace struct, per-task recording
- JSONL output: `.ralph/traces-<run_id>.jsonl`
- Span-level метрики: latency, tokens, cost, retry count, CI result, model used

**Формат вывода:** JSONL (одна JSON-строка на событие). Каждая строка содержит поля: `timestamp`, `task_id`, `phase` (execute/review/gate/ci), `duration_ms`, `tokens_in`, `tokens_out`, `cost_usd`, `model`, `result` (success/error/stuck). Формат совместим с `jq` для фильтрации и с OpenTelemetry (Раздел 7.5) — при переходе на OTel поля отображаются 1:1 на span attributes.

**Альтернативы формата:**
- *JSONL (выбранный вариант):* одна строка = одно событие. Легко дописывать (append), легко читать `jq`, легко конвертировать. Минус: нет вложенности (плоская структура).
- *Вложенный JSON (один файл на run):* структурированное дерево (run → tasks → phases). Красиво, но нельзя дописывать атомарно — при crash последняя запись теряется. Не подходит для длинных запусков.
- *CSV:* самый простой, но не поддерживает вложенные данные (список ошибок, retry details). Слишком ограниченно.
- *SQLite (Раздел 7.5):* структурированные запросы, агрегация, история. Но добавляет зависимость. JSONL → SQLite можно конвертировать отдельным скриптом, не смешивая ответственности.

**Связь с Разделом 7.5 (OpenTelemetry):** JSONL-наблюдаемость — это "лёгкий" вариант (0 зависимостей, Волна 2). OpenTelemetry — "тяжёлый" вариант (30 пакетов, после Волны 2). JSONL проектируется так, чтобы поля совпадали с OTel span attributes — переход безболезненный, если понадобится.

**Пакеты:** runner/metrics.go (extension)

**Estimated effort:** 2 дня = 1 story

### Incremental Context

**Что делать:**
- `runner/context.go`: SelectRelevantKnowledge(), DiffSinceLastSession()
- Tag extraction из task description (keywords: test, config, prompt, etc.)
- Relevance scoring по tag overlap
- Integration в session buildArgs: selective knowledge injection

**Как определяется релевантность:** из описания задачи извлекаются ключевые слова (имена файлов, пакетов, технические термины). Каждая запись в LEARNINGS.md имеет теги (файлы, к которым относится; категория: test/config/prompt/architecture). Совпадение тегов даёт оценку релевантности. Записи с оценкой выше порога попадают в контекст сессии, остальные — нет.

Это упрощённая версия подхода Aider (repo map + semantic ranking), но без встроенного индексатора — только keyword matching.

**Альтернативы определения релевантности:**
- *Keyword/tag matching (выбранный вариант):* теги по именам файлов и категориям. Просто, предсказуемо, 0 зависимостей. Минус: пропускает семантически связанные записи без совпадения ключевых слов.
- *TF-IDF/BM25 ранжирование:* стандартный текстовый поиск. Лучше keyword matching, но требует библиотеку (bleve или blevesearch для Go). Кандидат на вторую итерацию.
- *Embedding-based search (RAG):* векторный поиск по семантической близости. Самый точный, но требует embedding-модель + векторную базу. Для LEARNINGS.md из 50-100 записей — из пушки по воробьям. Оправдан только при масштабе 1000+ записей, что пока не реально.

**Связь с Разделом 7.5 (SQLite):** сейчас LEARNINGS.md — текстовый файл, теги извлекаются при каждом запуске. С SQLite (Раздел 7.5) теги можно хранить в таблице и запрашивать мгновенно: `SELECT content FROM learnings WHERE tags LIKE '%config%'`. Но это не обязательно — keyword matching по текстовому файлу работает достаточно быстро при 100 записях.

**Пакеты:** runner/ (new file), session/ (buildArgs extension)

**Estimated effort:** 5 дней = 2-3 stories

### Итого Wave 2: 10 дней, 4-6 stories, 0 новых deps

Wave 2 оптимизирует стоимость:

- Model routing: 20-50% экономия API costs (RouteLLM ICLR 2025: 85% при 95% quality)
- Observability: data-driven оптимизация (какие задачи дорогие, где bottleneck)
- Incremental context: 30-50% token savings на knowledge injection

**Точки роста к Разделам 7.5-7.6:** Observability здесь — JSONL-метрики (0 deps). Если этого не хватит → OpenTelemetry (Раздел 7.5). Model routing здесь — в рамках Claude Code (разные модели). Routing между средами (Claude vs Codex) → прослойка (Раздел 7.6, перестройка 4). Incremental context здесь — keyword matching по файлу. Если нужны структурированные запросы → SQLite (Раздел 7.5).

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

**Как создаются worktrees:** `git worktree add <path> -b <branch>` через `os/exec`. Каждый работник получает собственную ветку (например `ralph/task-42`) в отдельной директории. Claude Code вызывается с `--workdir <worktree-path>`. После завершения — `git merge` в основную ветку, затем `git worktree remove`. При merge conflict — человеческие ворота через существующий GatePromptFunc.

**Координация работников — два варианта:**
- *File-lock (базовый, 0 зависимостей, этот раздел):* каждый работник захватывает задачу через `flock(2)` (unix) или `LockFileEx` (windows) на файле `.ralph/task-<id>.lock`. Простой, но flock на WSL/NTFS — непредсказуемое поведение (см. Раздел 7.1 о рисках). Подходит для 2 работников, хрупко для 4.
- *SQLite StateManager (расширенный, Раздел 7.6 + 7.5):* `ClaimTask()` через `UPDATE tasks SET worker = ? WHERE status = 'open' AND worker IS NULL LIMIT 1` — атомарно, надёжно, работает на любой ОС. Требует SQLite (Раздел 7.5). Подходит для 2-4 работников стабильно.

Базовый вариант здесь (Wave 3, 0 зависимостей) использует file-lock. Расширение до SQLite — описано в Разделе 7.6, перестройка 5.

**Связь с errgroup (Раздел 7.5):** работников удобнее координировать через `errgroup.SetLimit(N)` вместо ручного семафора + WaitGroup. Если errgroup подключён к Волне 2 — код Wave 3 упрощается. Если нет — работает на stdlib.

**Пакеты:** runner/ (3 новых файла), config/ (max_workers field)

**Зависимости:** DOING/BLOCKED task markers (для отображения параллельного прогресса)

**Estimated effort:** 20 дней = 8-10 stories

### Watch Mode + Review Routing + Crash Checkpoint

**Что делать:**
- FileWatcher: polling loop с os.Stat, callback на изменение
- ReviewRouter: severity-based escalation
- Checkpoint: JSON файл с позицией, метриками, retry state

**Watch Mode — как это работает:** runner периодически (каждые 5-30 сек, настраивается) проверяет `os.Stat` на sprint-tasks.md. Если файл изменился (timestamp или hash) — пересканировать задачи, добавить новые в очередь. Это позволяет добавлять задачи "на лету" без перезапуска — удобно для длинных запусков.

**Альтернативы отслеживания файлов:**
- *os.Stat polling (выбранный вариант):* проверка mtime каждые N секунд. Просто, кроссплатформенно, 0 зависимостей. Минус: задержка до N секунд.
- *fsnotify (библиотека):* мгновенные уведомления от ОС. Быстрее, но новая зависимость (+1 пакет) и непредсказуемое поведение на WSL/NTFS (см. wsl-ntfs.md). Не оправдано — задержка в 5-30 сек некритична.
- *inotifywait (системная утилита):* только Linux, не кроссплатформенно.

**Review Routing — как это работает:** после LLM-ревью `gates.ReviewRouter` анализирует severity находок. Чистое ревью → auto-approve (если включено). Только предупреждения → auto-approve с записью в лог. Критические находки → человеческие ворота. Пороги настраиваются в конфиге.

**Связь с CI и Auto-Approve (Волна 1):** Review Routing — расширение логики Auto-Approve. Волна 1 даёт простое правило "CI зелёный = approve". Routing добавляет второе измерение: severity ревью. Оба условия проверяются вместе: `ci_green AND review_severity < threshold → auto-approve`.

**Crash Checkpoint — как это работает:** после каждой завершённой задачи runner записывает в `.ralph/checkpoint.json`: какие задачи выполнены, текущая позиция в списке, накопленные метрики, состояние retry. При перезапуске `ralph run --resume` читает checkpoint и продолжает с последней незавершённой задачи. Паттерн уже знаком — WAL-подобный intent file для дистилляции (`distill-state.json`) работает по тому же принципу.

**Пакеты:** runner/ (3 новых файла), gates/ (router), config/ (fields)

**Estimated effort:** 6 дней = 3-4 stories

### Итого Wave 3: 26 дней, 11-14 stories, 0 новых deps

Wave 3 закрывает throughput gap:

- 3-5x ускорение для крупных проектов (>20 задач)
- Continuous workflow с watch mode
- Smart escalation с review routing
- Resilient execution с crash checkpoint

**Базовый vs расширенный вариант:** всё описанное выше — базовый вариант (file-lock координация, 0 зависимостей). Для production-ready параллелизма с 4 работниками и надёжной координацией — расширенный вариант в Разделе 7.6 (перестройка 5), который добавляет SQLite StateManager из Раздела 7.5 и errgroup для координации горутин. Базовый → расширенный: +5 дней overhead, +1 зависимость (SQLite).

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

**Важно:** все 44 дня — без новых зависимостей. Worktree isolation в Wave 3 работает с file-lock координацией (базовый вариант). Полноценный параллельный запуск с 2-4 работниками и потокобезопасным состоянием — это расширенный сценарий, описанный в Разделе 7.6, и он уже потребует SQLite (Раздел 7.5).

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

Git worktree isolation (Wave 3) — самая сложная фича. Базовый scope (WorktreeManager + integration tests) — 20 дней (Раздел 5.1). Расширенный scope с StateManager/SQLite, worker extraction и LEARNINGS.md merge — 26 дней (Раздел 7.6). Multiple edge cases: crash mid-worktree, partial merge, shared state (LEARNINGS.md), thread-safe metrics. Параллельный human gates UX — нерешённая проблема (как approve 3 задачи одновременно в CLI?).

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
- **Non-Claude models в основном цикле** — все промпты написаны для Claude. Полное портирование на
  GPT/Gemini/Qwen — отдельный проект (но прослойка сред выполнения в Разделе 7.6 закладывает для этого фундамент).
- **Team workflows** — bmad-ralph для solo dev. Amp team features, Augment Code
  shared specs — для команд.

---

# Раздел 7.5: Улучшения, требующие новых зависимостей

До этого момента все 8 рекомендаций в Разделе 5 подбирались с жёстким ограничением: никаких новых сторонних библиотек. Это разумная осторожность — у проекта всего 3 зависимости, и каждая новая тянет за собой обновления, поломки совместимости и рост бинарника. Но есть вещи, которые без внешних библиотек сделать либо очень сложно, либо приходится изобретать велосипед. Вот четыре зависимости, которые действительно стоят своей цены.

## Встроенная база данных вместо текстовых файлов

Сейчас всё состояние проекта хранится в обычных файлах: список задач (sprint-tasks.md), накопленные знания (LEARNINGS.md), состояние дистилляции (distill-state.json) и так далее. Для одного агента, работающего последовательно, это нормально — файлы меняются по очереди, конфликтов нет.

Но как только появляется параллельная работа (2-4 агента одновременно, см. Раздел 7.6 про параллельный запуск), текстовые файлы становятся проблемой. Два агента одновременно пишут в один файл — данные портятся. Нужна база данных.

Есть подходящая библиотека: modernc.org/sqlite — полностью переписанный на Go порт SQLite, без необходимости компилировать системный код (совместим с CGO_ENABLED=0, что важно для кросс-компиляции). Она даёт:

- **Безопасную параллельную запись.** Несколько агентов могут одновременно читать и писать, не ломая данные — это обеспечивает WAL-режим SQLite (запись идёт в журнал, читатели не блокируются).
- **Надёжные запросы вместо регулярных выражений.** Сейчас поиск открытых задач работает через regex-парсинг текстового файла. При 200 задачах это хрупко и медленно. SQL-запрос `SELECT * FROM tasks WHERE status = 'open'` — проще, быстрее, надёжнее.
- **Историю и аналитику.** Сейчас отчёт о запуске — один JSON-файл. Серия запусков — россыпь файлов без связи. С базой данных можно считать среднюю длительность сессий, стоимость задач по типам, частоту застреваний.

Этот подход уже проверен конкурентами: Overstory использует SQLite для общения между агентами, AMUX — для канбан-доски, Ruflo — для обучающейся памяти.

**Альтернативы SQLite:**
- *modernc.org/sqlite (рекомендуемый):* чистый Go, CGO_ENABLED=0 совместим. Минус: +15-20 МБ к бинарнику, 15 транзитивных пакетов. Самая зрелая и проверенная.
- *mattn/go-sqlite3:* обёртка над системным SQLite через CGO. Быстрее (нативный C код), бинарник меньше (+5-8 МБ). Минус: требует CGO_ENABLED=1, что ломает кросс-компиляцию в goreleaser. Не совместим с текущей сборкой.
- *bbolt (etcd/bbolt):* key-value хранилище на Go, 0 CGO. Минус: нет SQL, нет WAL-режима для параллельных читателей, всё нужно делать вручную через bucket/key API. Для задач и метрик — слишком низкоуровнево.
- *Обычный JSON-файл с file-lock:* текущий подход с добавлением блокировки. Работает для 2 работников, но flock на WSL/NTFS ненадёжен (см. Раздел 7.1). Не масштабируется до 4 работников.

**Как бы выглядела схема данных:**
Три таблицы: `tasks` (id, name, status, worker_id, started_at, finished_at), `learnings` (id, content, tags, source_task, created_at), `runs` (id, started_at, tokens_in, tokens_out, cost_usd, tasks_completed). Файл sprint-tasks.md генерируется из таблицы `tasks` — остаётся читаемым для человека, но перестаёт быть источником правды.

**Связь с Разделом 6 (Волна 3):** базовый вариант worktree isolation (Раздел 6) работает без SQLite — через file-lock координацию. SQLite нужна для расширенного варианта (Раздел 7.6, перестройка 5) с 2-4 работниками и атомарным захватом задач.

**Цена:** библиотека тянет за собой 15 вспомогательных пакетов, бинарник вырастет на 15-20 МБ. Файл sprint-tasks.md перестанет быть единственным источником правды — его придётся генерировать из базы (для людей, которые хотят просто открыть файл и посмотреть). Нужна будет команда `ralph migrate` для существующих проектов.

**Когда нужна:** только когда параллельный запуск реально будет реализован в расширенном варианте (Горизонт 3 + Раздел 7.6). Базовый вариант Волны 3 (file-lock, 2 работника) обходится без неё. Не раньше.

## Структурированная параллельность (errgroup)

В двухфазном планировщике уже заложена параллельная работа: несколько сессий планирования запускаются одновременно через `sync.WaitGroup` и каналы. Это работает, но код получается многословным — нужно вручную ловить ошибки, останавливать оставшиеся горутины при первом сбое, ограничивать число одновременных потоков.

Библиотека golang.org/x/sync/errgroup решает всё это тремя строчками: `g.Go(func() error { ... })`. При первой ошибке остальные потоки автоматически останавливаются. Ограничение числа потоков — одна строка `g.SetLimit(4)`.

**Цена:** минимальная. Это "почти стандартная" библиотека от команды Go, один пакет без вспомогательных зависимостей, размер бинарника не меняется. Переход с WaitGroup — пара часов рефакторинга.

**Когда нужна:** при доработке параллельного планировщика или параллельного запуска задач. Можно подключать сразу — цена околонулевая, а код станет заметно проще и безопаснее.

## Наблюдаемость промышленного уровня (OpenTelemetry)

В Разделе 5 (Раздел 5.4) предложена наблюдаемость через собственные JSON-метрики — и для большинства случаев этого хватает. Но если bmad-ralph будет запускаться на длинных задачах (10+ часов, сотни задач), JSON-файлы перестают быть удобными: нельзя построить график, нельзя отфильтровать, нельзя связать с данными из CI-системы.

OpenTelemetry — это стандарт для наблюдаемости, который поддерживают Jaeger, Grafana, Datadog и ещё десятки систем. Подключив его, bmad-ralph может записывать "отрезки работы" (spans): вот запуск, внутри него — задачи, внутри задачи — попытка выполнения, проверка CI, ревью. Всё это автоматически складывается в дерево, которое можно рассматривать в удобном интерфейсе.

Дополнительная ценность: OpenTelemetry в 2025 году добавил специальные соглашения для генеративного ИИ — можно записывать число входных и выходных токенов, имя модели, стоимость вызова. Это именно та наблюдаемость, которая есть у Composio с его дашбордом, но без необходимости строить свой дашборд.

**Альтернативы OpenTelemetry:**
- *go.opentelemetry.io/otel (рекомендуемый при необходимости):* полноценный стандарт, поддержка GenAI semantic conventions, экспорт в десятки систем. Минус: 30 пакетов, +5-10 МБ.
- *JSONL-метрики (Раздел 6, Волна 2):* собственный формат, совместимый с OTel по полям. 0 зависимостей. Покрывает 80% потребностей. Для анализа — `jq`, для графиков — импорт в любой инструмент. Рекомендуется начинать с этого.
- *Prometheus client_golang:* другой стандарт наблюдаемости. Метрики (counters, gauges, histograms), но без traces/spans. Для оркестратора spans важнее метрик — не лучший выбор.
- *Собственный structured logger (zerolog/zap):* структурированные логи с JSON-полями вместо spans. Быстро, минимальные зависимости. Минус: нет корреляции между событиями, нет дерева вызовов.

**Путь постепенного внедрения:** Волна 2 → JSONL-метрики (0 deps). Если через 3-6 месяцев нужна визуализация → подключить OTel SDK, заменить JSONL-запись на span-запись. Совместимость полей делает переход механическим.

**Связь с Разделом 6 (Волна 2, Structured Observability):** Раздел 6 описывает JSONL-вариант (0 зависимостей). Этот раздел (7.5) описывает OTel-вариант (30 зависимостей). Это два уровня одной фичи: лёгкий → тяжёлый.

**Цена OTel:** серьёзная. Библиотека тянет 30 вспомогательных пакетов, бинарник вырастет на 5-10 МБ. Нужно расставить точки измерения по всему коду запуска (20+ мест). И главное — без внешней системы визуализации (Jaeger, Grafana) данные идут просто в текстовый вывод, что не намного лучше JSON.

**Когда нужна:** когда bmad-ralph используется как рабочий инструмент для длинных запусков и JSONL-метрик из Волны 2 уже недостаточно. Разумно рассматривать после реализации Волны 2 и оценки, хватает ли JSONL.

## Перекрёстная проверка второй моделью

Сейчас код пишет и проверяет одна и та же модель (Claude). Это как если бы автор проверял свою рукопись сам — слепые пятна неизбежны. MCO и Zenflow показывают: когда одна модель пишет, а другая проверяет, качество кода растёт примерно на 20% (данные Zenflow, не проверенные независимо — см. Раздел 7.3 о надёжности данных).

Для bmad-ralph это работало бы так: код пишется в Claude Code (как сейчас), а для проверки diff отправляется дополнительно в GPT или Gemini. Если оба проверяющих говорят "чисто" — высокая уверенность в качестве. Если расходятся — решает человек (через существующий механизм ворот).

Побочный бонус: если сервис Anthropic временно недоступен, проверку можно переключить на запасную модель.

**Как бы это работало технически:** ревью-сессия отправляет diff и промпт проверки в две среды параллельно (через горутины). Каждая среда возвращает вердикт ("чисто" / список проблем). Логика объединения: оба говорят "чисто" → авто-подтверждение. Хотя бы один нашёл проблему → человеческие ворота с обоими отчётами. Параллельный запуск проверок ≈ `max(задержка_claude, задержка_gpt)`, а не сумма.

**Варианты реализации:**
- *Через прослойку сред выполнения (Раздел 7.6, перестройка 4):* каждая среда — реализация единого интерфейса. Ревью запускается через `runtime.Execute(reviewPrompt)`. Чисто, расширяемо, но требует сначала реализовать прослойку.
- *Прямой вызов API (быстрый путь):* для второго провайдера (GPT/Gemini) — прямой HTTP-вызов через их Go SDK (openai-go или google/generative-ai-go). Не требует прослойки, но создаёт второй путь взаимодействия с ИИ, не согласованный с первым.
- *Через MCP (Model Context Protocol):* стандартизированный протокол взаимодействия с моделями. Перспективен, но пока не зрелый для Go CLI.

**Альтернативы провайдера:**
- *OpenAI Go SDK (github.com/openai/openai-go):* GPT-4o для ревью. Зрелый, хорошо документированный. +5-10 пакетов.
- *Google genai SDK (google.golang.org/genai):* Gemini Pro для ревью. Бесплатный уровень для экспериментов. +5-8 пакетов.
- *Ollama/LM Studio (локальный):* запуск ревью-модели на своём железе. 0 API-затрат, полная приватность. Минус: нужен мощный GPU; качество ревью ниже GPT-4o/Gemini Pro.

**Цена:** второй ключ от другого провайдера, двойная оплата за проверку. Промпты ревью написаны для Claude — другие модели понимают их по-другому, нужны адаптированные версии. Задержка не складывается (проверки идут параллельно), но всё равно дороже одной.

**Когда нужна:** когда качество каждой задачи критичнее стоимости — для проектов с высокими стандартами, код с требованиями безопасности. Предварительное условие — наличие прослойки для работы с разными средами выполнения (Раздел 7.6, перестройка 4) или прямого вызова API (быстрый путь без прослойки).

## Сводка

| Зависимость | Новых пакетов | Рост бинарника | Когда нужна | Отдача |
|---|---|---|---|---|
| SQLite (modernc.org) | +15 | +15-20 МБ | Параллельный запуск | Высокая (при параллелизме) |
| errgroup (x/sync) | +1 | +0 МБ | Планировщик или параллельный запуск | Высокая |
| OpenTelemetry | +30 | +5-10 МБ | Длинные запуски (10+ ч) | Средняя |
| Второй провайдер ИИ | +5-10 | +2-5 МБ | Перекрёстная проверка | Средне-высокая |

**Итого:** errgroup можно подключать сразу — цена почти нулевая, код станет проще. SQLite — только вместе с параллельным запуском, не раньше. OpenTelemetry — после Волны 2, если JSON-метрик окажется мало. Перекрёстная проверка — пробовать, если качество ревью не устраивает.

---

# Раздел 7.6: Архитектурные перестройки "на вырост"

До сих пор отчёт был осторожен: заимствуй точечно, не ломай работающее. Раздел 5 добавил 8 фич без внешних зависимостей. Раздел 7.5 расширил горизонт — показал, какие внешние библиотеки стоят своей цены. Но оба раздела исходят из того, что текущая архитектура bmad-ralph остаётся неизменной.

А что если заглянуть дальше? Представим, что через год bmad-ralph используют десятки разработчиков на проектах в 100 тысяч строк кода. Текущая архитектура — одна задача за раз, один провайдер ИИ, все состояния в текстовых файлах — станет тесной. Какие перестройки дорогие сейчас, но окупятся в будущем?

Ниже пять таких перестроек, от самой дешёвой к самой дорогой. Каждая из них была отклонена в Части III как преждевременная — но здесь мы пересматриваем эти решения с позиции "а если масштаб вырастет?"

## 1. Настраиваемые промпты: дать пользователю менять инструкции без пересборки

Сейчас промпты (инструкции для ИИ: как выполнять задачу, как проверять код, как планировать) зашиты прямо в бинарник. Чтобы поменять хоть слово — нужно скачать исходники, отредактировать файл, скомпилировать заново. Для автора проекта это нормально, для пользователя — барьер.

Решение простое: цепочка поиска промптов. Сначала утилита ищет файл в папке проекта (`.ralph/prompts/`), потом в домашней папке пользователя (`~/.config/ralph/prompts/`), и только если нигде не нашла — берёт встроенный. Тот же механизм использует Pi для своих Skills, Roo Code для инструкций ролей.

**Как это реализуется:** в `config/prompt.go` функция `ResolvePrompt(name string) (string, error)` проверяет три пути в порядке приоритета: `filepath.Join(projectDir, ".ralph/prompts", name)`, `filepath.Join(userConfigDir, "ralph/prompts", name)`, `embed.FS` (текущий). Первый найденный файл побеждает. Для `userConfigDir` — стандартный `os.UserConfigDir()` (Linux: `~/.config`, macOS: `~/Library/Application Support`, Windows: `%AppData%`).

**Варианты расширения:**
- *Полная замена файла (базовый):* пользователь кладёт свой execute.md, он используется вместо встроенного. Просто, но при обновлении bmad-ralph пользовательский промпт может отстать от изменений формата.
- *Шаблонные переменные:* встроенный промпт содержит `{{.UserPreamble}}` и `{{.UserPostamble}}`. Пользователь подставляет свои куски, не заменяя весь файл. Устойчиво к обновлениям. Чуть сложнее (+0,5 дня).
- *Наследование (как CSS каскад):* пользовательский файл содержит `@extend: embedded`, добавляя или перезаписывая секции. Сложно парсить, оправдано только при большом сообществе.

Рекомендация: начать с полной замены + шаблонные переменные. Этого достаточно для 95% случаев.

Это даёт:
- Пользователям — возможность подстроить поведение под свой проект без пересборки.
- Командам — возможность добавить корпоративные требования (например, обязательную проверку безопасности в промпт ревью).
- Разработчикам — A/B тестирование промптов: положил альтернативный файл, запустил, сравнил результат.

**Стоимость:** 2,5 дня. Ничего не ломает, новых зависимостей не требует. Самая дешёвая и сразу полезная из всех перестроек.

## 2. Хуки жизненного цикла: расширяемость через внешние команды

Сейчас любое изменение поведения — это правка исходного кода на Go и перекомпиляция. Хочешь запускать линтер после каждой сессии? Меняй код. Хочешь отправлять уведомление в мессенджер при ошибке CI? Меняй код.

Хуки решают это: в конфигурационном файле можно указать внешние команды, которые автоматически запускаются в ключевые моменты работы: перед выполнением задачи, после выполнения, перед проверкой, при застревании, при исчерпании бюджета. Это не полноценная система плагинов (как 8 точек расширения у Composio — для нас это перебор), а одна простая идея: "в этот момент запусти вот эту команду".

Ближайший пример: сам Claude Code использует хуки (PostToolUse, SessionStart). bmad-ralph наследует их для внутренних сессий, но не имеет собственных хуков для уровня оркестрации. Ещё один пример — Pi Extensions: расширяемость без изменения ядра оказалась ключевым фактором для сообщества.

Практический сценарий: `after_execute: make lint` — это по сути CI-проверка (из Раздела 6, Волна 1) без написания специального интерфейса. Грубее, но работает сразу.

**Как это реализуется:** в `runner/hooks.go` — исполнитель хуков: `RunHook(phase HookPhase, ctx HookContext) error`. Получает фазу и контекст (имя задачи, путь к worktree, результат предыдущего шага). Запускает shell-команду через `os/exec.CommandContext` с таймаутом. Stdout/stderr хука записываются в лог. Код возврата != 0 → зависит от фазы: `before_execute` с ошибкой = пропуск задачи; `after_execute` с ошибкой = предупреждение в лог.

Конфигурация — секция `hooks` в `ralph.yaml`:
```yaml
hooks:
  after_execute:
    - command: "make lint"
      timeout: 60s
  on_stuck:
    - command: "./scripts/notify-slack.sh ${TASK_NAME}"
      timeout: 10s
```

**Связь с CI Injection (Раздел 6, Волна 1):** хуки и CI Injection решают смежные задачи, но по-разному. CI Injection — специализированный механизм с retry-логикой, инжекцией ошибок обратно в сессию, подсчётом попыток. Хуки — общий механизм "запусти команду в определённый момент". Хук `after_execute: make test` — грубый аналог CI Injection, без retry и инжекции. Оба механизма могут сосуществовать: CI Injection для тестов (с retry), хуки для всего остального (уведомления, линтер, деплой).

**Стоимость:** 4 дня. Ничего не ломает. Новых зависимостей нет.

## 3. Явный автомат состояний: вместо вложенных условий — чёткие переходы

Сейчас основной цикл выполнения в runner.go — это скрытый автомат состояний. Состояния (выполнение, повтор, проверка, ворота, застревание, аварийный пропуск) закодированы через вложенные `if`, `for` и счётчики. Работает, пока состояний мало. Но каждая новая фича (проверка CI, маршрутизация моделей, режим наблюдения) добавляет ещё один уровень вложенности, и сложность растёт не линейно, а взрывообразно.

Решение: сделать автомат явным. Каждое состояние (в очереди, выполняется, проверяется CI, на ревью, ожидает решения человека, завершена, пропущена, провалена) — отдельная сущность. Переходы между ними — явные правила "из какого состояния, в какое, при каком условии, какое действие выполнить".

Что это даёт:
- **Тестируемость.** Каждый переход проверяется отдельным коротким тестом. Сейчас основной цикл тестируется целиком через интеграционные тесты с подставными объектами — это медленнее и хрупче.
- **Наблюдаемость.** Переходы записываются автоматически: "Задача X: Выполнение → Проверка CI → Ревью → Ворота → Завершена" — полная трассировка одной строкой.
- **Расширяемость.** Новая функциональность (повтор при падении CI, переключение модели при неудаче) — это новый переход, а не новый вложенный `if`.

Composio пришёл к автомату с 7 состояниями не от хорошей жизни, а от опыта: без него код оркестрации превращается в спагетти. LangGraph и Maestro Gemini используют тот же подход.

**Как это реализуется:** `runner/state.go` содержит тип `TaskState` (перечисление состояний) и `Transition` (откуда, куда, условие перехода, действие). Автомат — это срез переходов + текущее состояние. Цикл: "найди переход из текущего состояния, чьё условие выполнено → выполни действие → перейди в новое состояние". Переход логируется автоматически.

Пример переходов (минимальный набор из 5 состояний):
- В очереди → Выполнение (условие: задача выбрана, действие: запустить сессию)
- Выполнение → Ревью (условие: сессия завершилась, действие: запустить проверку)
- Ревью → Завершена (условие: ревью чистое, действие: пометить задачу)
- Ревью → Выполнение (условие: ревью с ошибками + retry > 0, действие: повтор)
- Ревью → Ворота (условие: ревью с ошибками + retry = 0, действие: спросить человека)

С добавлением CI (Волна 1) появляется новое состояние "Проверка CI" и два перехода: Выполнение → Проверка CI → Ревью (при успехе) / Выполнение (при неудаче). С маршрутизацией моделей (Волна 2) — переход "Выполнение → Выполнение" с переключением модели при неудаче.

**Варианты реализации автомата:**
- *Табличный автомат (рекомендуемый):* срез структур `{From, To, Guard, Action}`. Просто, наглядно, легко расширяется. Go stdlib, 0 зависимостей. Тестируется: каждый guard и action — отдельный unit-тест. ~200 строк кода.
- *Библиотека looplab/fsm:* готовый конечный автомат для Go. Callbacks, event-driven API. Минус: внешняя зависимость (+1 пакет), своя терминология (events, callbacks), может быть избыточна для 5-8 состояний.
- *Граф переходов (LangGraph-подход):* направленный граф, где узлы — функции, рёбра — условия. Мощнее табличного автомата (поддерживает циклы, ветвления, подграфы). Минус: нет готовой Go-библиотеки аналогичного качества; писать с нуля — 400+ строк.

Табличный автомат — оптимальный баланс: достаточно мощный для 8 состояний, достаточно простой для тестирования, 0 зависимостей.

**Связь с Разделом 6:** Волна 1 (CI Injection) и Волна 2 (Model Routing) добавляют по 1-2 новых состояния. Без автомата — это 2-3 вложенных if в текущем цикле. С автоматом — 2-3 новых строки в таблице переходов. Автомат делает Волны 1-2 проще в реализации, но формально не является их зависимостью — можно обойтись и без него (просто код будет грязнее).

**Стоимость:** 14 дней. Ломает текущий runner.go, но не требует новых зависимостей. Имеет смысл делать перед Волной 2, когда в цикл выполнения добавятся CI-проверки и маршрутизация моделей.

**Риск:** если новых состояний не появится — автомат окажется усложнением ради усложнения. Начинать стоит с минимального набора (5 состояний), расширять по мере необходимости.

## 4. Прослойка для работы с разными средами выполнения

bmad-ralph работает только с Claude Code. Если Anthropic резко поднимет цены, сломает интерфейс командной строки или конкурент (Codex, Gemini CLI, Pi) окажется заметно лучше для определённых задач — переключиться невозможно без переписывания трёх пакетов и всех промптов.

Решение: выделить общий интерфейс "среда выполнения" с четырьмя действиями (запустить, продолжить сессию, подставить системную инструкцию, разобрать результат). Текущая реализация через Claude Code становится одной из реализаций этого интерфейса. В будущем можно добавить другие — для Codex, Pi, OpenCode — каждая за 5 дополнительных дней.

Что это даёт:
- **Страховку от зависимости.** Если Claude Code сломается или подорожает — переключение на другую среду не требует переписывания всего.
- **Возможность маршрутизации.** Дешёвые задачи отправляются дешёвой модели, сложные — дорогой. RouteLLM (ICLR 2025) показывает: такая маршрутизация экономит до 85% затрат. Но для маршрутизации на уровне среды (а не только модели) нужна именно эта прослойка.
- **Перекрёстную проверку.** Вместе с прослойкой перекрёстная проверка второй моделью (Раздел 7.5) становится тривиальной задачей: `проверь(claudeRuntime)` + `проверь(gptRuntime)`, объедини результаты. Без прослойки — нужно писать весь код взаимодействия заново для каждого провайдера.

Pi — живой пример того, зачем нужна независимость от провайдера: проект был создан именно потому, что автору надоело зависеть от капризов одного поставщика. Overstory уже поддерживает 7 сред выполнения, MCO — 5. Рынок движется к многовариантности.

Уникальная способность Claude Code — продолжение сессии (`--resume`). В общем интерфейсе это необязательная функция: среды без такой возможности просто возвращают ошибку "не поддерживается", и оркестратор корректно работает без продолжения.

**Как это реализуется:** интерфейс `Runtime` в `session/runtime.go` с 4 методами. Текущий код session/session.go становится `ClaudeCodeRuntime` — реализация этого интерфейса. В runner/ все вызовы `session.Execute()` заменяются на `runtime.Execute()`. Выбор среды — по полю `runtime` в ralph.yaml: `runtime: claude-code` (по умолчанию), `runtime: codex`, `runtime: opencode`.

```
session/
  runtime.go          — интерфейс Runtime (4 метода)
  claude_code.go      — реализация для Claude Code (текущий session.go, переименован)
  codex.go            — реализация для Codex CLI (будущее)
  opencode.go         — реализация для OpenCode (будущее)
```

**Какие среды можно подключить:**
- *Claude Code (текущая):* вызов `claude` CLI с `--append-system-prompt`, `--resume`, `--output-format json`, `--model`. Полная функциональность: продолжение сессии, выбор модели, JSON-вывод с токенами и стоимостью.
- *OpenCode (27K stars):* Go CLI, вызов `opencode` с аналогичными флагами. Поддерживает 75+ провайдеров (OpenAI, Anthropic, Google, Ollama). Минус: нет аналога `--resume`, JSON-вывод другого формата — нужен адаптер парсинга.
- *Codex CLI (OpenAI):* `codex` CLI. Поддерживает `--model`, structured output. Минус: привязан к OpenAI, нет `--resume`.
- *Aider:* `aider --message` для batch mode. Поддерживает 100+ моделей. Минус: другая философия (git-first, auto-commit), нужен адаптер для подавления auto-commit.
- *Pi:* `pi` CLI, 4 инструмента. Минус: ещё молодой проект, API нестабилен.

Каждая новая среда — реализация 4 методов интерфейса + адаптер для парсинга вывода. ~5 дней на среду, включая тесты.

**Связь с Разделом 6 (Волна 2, Model Routing):** маршрутизация моделей в Волне 2 переключает модели *внутри* Claude Code (`--model sonnet` vs `--model opus`). Прослойка сред переключает *среды целиком* (Claude Code vs Codex). Это ортогональные механизмы: маршрутизация моделей работает без прослойки, прослойка работает без маршрутизации. Но вместе они дают два уровня оптимизации: дешёвая модель для простых задач + дешёвая среда для определённых типов работ.

**Связь с Разделом 7.5 (перекрёстная проверка):** прослойка делает перекрёстную проверку архитектурно чистой: `review(claudeRuntime)` + `review(gptRuntime)`, единый интерфейс. Но прослойка не обязательна — в Разделе 7.5 описан быстрый путь через прямой вызов API второго провайдера, без прослойки. Быстрый путь работает раньше, но создаёт второй несогласованный путь взаимодействия с ИИ. Рекомендация: если прослойка уже реализована — использовать её. Если нет — начать с быстрого пути, мигрировать на прослойку позже.

**Стоимость:** 12 дней на прослойку, плюс 5 дней на каждую новую среду. Ломает пакет session/. Новых зависимостей не требует (каждая среда — вызов внешней утилиты через командную строку).

**Риск:** преждевременная абстракция. Если через год Claude Code останется единственной нужной средой — 12 дней потрачены впустую. Противоядие: минимальный интерфейс (4 метода), не усложнять заранее.

## 5. Параллельный запуск задач

Самая дорогая, но и самая мощная перестройка. Сейчас задачи выполняются строго по одной. При 50 задачах это 12 и более часов. Оркестраторы-конкуренты делают то же за 30-60 минут.

Речь не о флоте из 30 агентов (как у Composio) — данные Google Research показывают, что такой подход деградирует на 39-70% для последовательных задач. Речь о контролируемом параллелизме: 2-4 одновременных работника в рамках одной волны (группы независимых задач). Двухфазный планировщик bmad-ralph уже строит направленный граф зависимостей и группирует задачи в волны — инфраструктура для параллелизма есть.

Как это работает: каждый работник получает свою копию репозитория (git worktree), выполняет задачу изолированно, результат вливается обратно. Накопленные знания (LEARNINGS.md) — общие и доступны только для чтения; новые записи накапливает основной процесс. Метрики — потокобезопасные, с отдельными счётчиками для каждого работника.

Git worktree — де-факто стандарт отрасли: 7 из 11 основных оркестраторов используют его. Claude Code нативно поддерживает флаг `--worktree`. Composio управляет 40 worktrees для 30 агентов. Нам не нужны 40 — хватит 3-5 для ускорения в 3-5 раз.

**Ключевая зависимость:** для параллельной работы необходим потокобезопасный менеджер состояния — та самая встроенная база данных из Раздела 7.5. Без неё два работника, одновременно пишущие в текстовый файл, испортят данные. Это единственная перестройка, которая реально оправдывает SQLite.

**Как это устроено внутри:**

Структура файлов:
```
runner/
  worker.go          — одна итерация (извлечено из execute loop в runner.go)
  parallel.go        — координатор: wave barrier, запуск работников, сбор результатов
  worktree.go        — уже описан в Разделе 6 (Wave 3): create/remove/merge
  state_sqlite.go    — реализация StateManager через SQLite
  state_filelock.go  — реализация StateManager через file-lock (fallback)
```

Поток работы:
1. Координатор получает волну задач из планировщика (план уже группирует задачи в волны — Kahn's algorithm)
2. Для каждой задачи: создаёт worktree → назначает работника → работник выполняет задачу в изолированном дереве
3. Работник: `ClaimTask()` → `runtime.Execute()` → CI-проверка → ревью → `FinishTask()`
4. Координатор ждёт завершения всех задач волны (wave barrier), вливает изменения в основную ветку. При конфликте merge — двухуровневая стратегия: сначала автоматический `git merge` (fast-forward предпочтителен); если конфликт — человеческие ворота через существующий GatePromptFunc с показом конфликтных файлов
5. Знания (LEARNINGS.md) — общий файл, работники только читают; новые записи накапливаются в координаторе, дистиллируются между волнами

**Варианты координации работников:**
- *SQLite StateManager (рекомендуемый):* атомарный захват задач через SQL (`UPDATE ... WHERE worker IS NULL LIMIT 1`), потокобезопасный, работает на любой ОС. Требует modernc.org/sqlite (Раздел 7.5). Подходит для 2-4 работников стабильно.
- *File-lock StateManager (облегчённый):* каждая задача — файл `.ralph/lock-<task-id>`. Работник создаёт lock-файл атомарно (`O_CREATE|O_EXCL`). Просто, 0 зависимостей. Минус: ненадёжно на WSL/NTFS; при crash работника lock-файл не освобождается (нужен таймаут или ручная очистка).
- *In-memory с mutex (простейший):* `sync.Mutex` + `map[string]*Task` в координаторе. Работает только в одном процессе (все работники — горутины, не процессы). Самый простой, но не позволяет перезапускать отдельных работников при crash.

**Связь с errgroup (Раздел 7.5):** координация работников через `errgroup.SetLimit(maxWorkers)` вместо ручного семафора. При ошибке одного работника — отмена остальных через context. Если errgroup уже подключён (рекомендация: подключить к Волне 2) — код параллельного запуска упрощается на ~30%.

**Связь с автоматом состояний (перестройка 3):** worker.go — это один проход автомата для одной задачи. Если автомат реализован — worker.go = `stateMachine.Run(task)`. Если нет — worker.go содержит текущий execute loop, извлечённый из runner.go. Автомат упрощает worker, но не является обязательным.

**Связь с Разделом 6 (Волна 3):** Волна 3 целиком = 26 дней (worktree 20 дней + watch/routing/checkpoint 6 дней). Worktree-часть Волны 3 использует file-lock координацию (0 зависимостей) — это базовый вариант параллелизма. Эта перестройка расширяет worktree-часть: заменяет file-lock на SQLite StateManager для надёжной координации 2-4 работников. Дополнительный overhead — ~5 дней на SQLite StateManager поверх базовых 20 дней worktree. Базовый вариант — минимальный жизнеспособный параллелизм. Расширенный — production-ready.

**Стоимость:** 26 дней. Ломает runner/. Требует SQLite (Раздел 7.5). Самая дорогая фича во всём отчёте. Детальная раскладка: worker.go extraction (3 дня), parallel.go координатор (5 дней), SQLite StateManager (3 дня), worktree lifecycle (уже в Волне 3), потокобезопасные метрики (1 день), LEARNINGS.md merge (2 дня), sprint-tasks.md coordination (2 дня), человеческие ворота при параллелизме (3 дня), интеграционные тесты (4 дня), edge cases и crash recovery (3 дня).

**Когда нужна:** последней, после стабилизации всего остального. Это Горизонт 3.

## Сводка и порядок действий

| Перестройка | Дней | Новые зависимости | Ломает текущее? | Отдача сейчас | Отдача через год |
|---|---|---|---|---|---|
| Настраиваемые промпты | 2,5 | Нет | Нет | Высокая | Высокая |
| Хуки жизненного цикла | 4 | Нет | Нет | Средняя | Высокая |
| Автомат состояний | 14 | Нет | Да (runner/) | Средняя | Высокая |
| Прослойка сред выполнения | 12 + 5/среда | Нет | Да (session/) | Низкая | Высокая |
| Параллельный запуск | 20+5 overhead¹ | SQLite (+15 пакетов) | Да (runner/) | Низкая | Очень высокая |

Порядок реализации выстраивается естественно:

1. **Настраиваемые промпты** (2,5 дня) — дешевле всего, полезно сразу, ничего не ломает.
2. **Хуки** (4 дня) — следующий по дешевизне, даёт расширяемость без перекомпиляции.
3. **Автомат состояний** (14 дней) — подготовка к усложнению цикла выполнения (CI, маршрутизация). Делать перед Волной 2.
4. **Прослойка сред выполнения** (12 дней) — открывает дорогу перекрёстной проверке и запасному провайдеру. Делать перед Волной 3.
5. **Параллельный запуск** (20 дней из Волны 3 + 5 дней SQLite overhead) — венец перестройки, после стабилизации всего остального.

¹ 20 дней — worktree-часть Волны 3 (Раздел 6), уже входит в 44 дня дорожной карты. 5 дней — доработка до SQLite StateManager, дополнительно.

Общая стоимость "на вырост" — около 58,5 дней. Но это не 58,5 дней *поверх* Волн 1-3 из дорожной карты (Раздел 6). Параллельный запуск (26 дней здесь) — это расширенный вариант Волны 3 (26 дней в Разделе 6), а не отдельная работа сверху. Разница: базовая Волна 3 использует file-lock координацию без новых зависимостей, расширенный вариант добавляет SQLite и полноценный менеджер состояния. Таким образом, реальный дополнительный объём "на вырост" — это промпты (2,5) + хуки (4) + автомат (14) + прослойка (12) = ~32,5 дня, плюс доработка Волны 3 до расширенного варианта (SQLite + StateManager, ~5 дней overhead).

Порядок интеграции с дорожной картой: промпты и хуки можно делать параллельно с Волной 1. Автомат — перед Волной 2. Прослойка — перед Волной 3. Параллельный запуск — это и есть расширенная Волна 3.

## Что из Части III стоит пересмотреть при росте

В Части III пять паттернов были отклонены — частично из-за текущего масштаба проекта. Вот что меняется при росте:

**Автомат состояний** (отклонён: "3 фазы достаточно"). Но с добавлением CI-проверки, маршрутизации моделей, режима наблюдения, хуков — скрытых состояний уже 7 и больше. При 5 и более функциях в цикле выполнения автомат перестаёт быть усложнением.

**Система расширений** (отклонена: "8 точек — перебор"). Но 1 точка (хуки) — нет. Pi Extensions показали промежуточный путь: не 8 формальных интерфейсов, а хуки жизненного цикла и регистрация инструментов. Начать с хуков, расширять по мере роста сообщества.

**Прослойка сред выполнения** (отклонена: "пока не нужна"). Но несовместимые изменения со стороны Anthropic — реальный риск (Pi создан именно по этой причине). Интерфейс в session/ — страховка за 12 дней, которая окупается при первом же несовместимом обновлении Claude Code.

**Перекрёстная проверка второй моделью** (отклонена: "не для bmad-ralph пока"). Но +20% к качеству кода — значимый результат. При наличии прослойки сред выполнения перекрёстная проверка добавляется за 5 дней: запустить проверку через Claude и через GPT, объединить находки.

**Встроенная база данных** (отклонена: "6 файлов — не база данных"). Но при параллельной работе 6 файлов — это гонки записи. SQLite становится необходимостью, а не роскошью. Вопрос не "нужна ли", а "когда".

---

# Раздел 8: Заключение

## Где мы сейчас: честный баланс

bmad-ralph имеет уникальное сочетание (sequential pipeline + knowledge lifecycle), но и серьёзные пробелы. Вот баланс:

**Что работает хорошо:**
- Knowledge lifecycle (extract → distill → inject) — ни у одного из 40+ конкурентов нет
- Human gates с feedback injection — контроль качества, которого нет у массовых оркестраторов
- Stuck detection (Jaccard + consecutiveNoCommit) — защита от зацикливания
- Budget circuit breaker — контроль расходов
- Crash recovery (WAL-подобный intent file) — robust для CLI

**Что нужно исправлять (из 8 недостатков Части II):**
- CI integration — самый критичный gap: review без детерминированной валидации теряет класс ошибок
- Observability — чёрный ящик в автономном режиме, нет real-time метрик
- Параллельность — throughput бутылочное горлышко при 50+ задачах
- Runner decomposition — monolithic loop растёт с каждой фичей
- Claude Code lock-in — single vendor risk без fallback

Данные из исследования:
- **Composio CI Failure Injection**: 84.6% auto-fix rate, 41/41 CI failures self-corrected (self-reported, не peer-reviewed — см. Раздел 7.3). Но даже со скидкой на self-reporting, детерминированный CI feedback по $0 за итерацию — наиболее обоснованная фича
- **RouteLLM (ICLR 2025)**: 85% cost reduction при 95% quality retention. Model routing — низко висящий фрукт для оптимизации стоимости
- **Google Research**: multi-agent degrades на 39-70% для sequential tasks — подтверждает, что переход к массовой оркестрации нецелесообразен, но не снимает проблему throughput

## Что берём: приоритизированные заимствования

Из 40+ конкурентов — 8 конкретных заимствований, привязанных к выявленным недостаткам:

**Волна 1 (критические, 8 дней):**
1. **CI-проверка с автоисправлением** (из Composio) → закрывает недостаток #3 (отсутствие CI)
   - Бесплатная обратная связь, 30-50% сокращение итераций ревью
   - Composio доказал: 84,6% автоисправлений
   - Самая высокая отдача из всех заимствований
2. **Таймаут выполнения** → защита от инцидентов на $47 тыс. (зацикливание на 11 дней)
3. **Авто-подтверждение при зелёном CI** → ускорение рутинных задач без потери качества

**Волна 2 (оптимизация, 10 дней):**
4. **Маршрутизация моделей** (из RouteLLM/Composio) → 20-50% экономия на API
5. **Структурированная наблюдаемость** (из OpenTelemetry) → закрывает недостаток #6 (чёрный ящик)
6. **Инкрементальный контекст** (из Aider) → 30-50% экономия токенов

**Волна 3 (параллелизм, 26 дней):**
7. **Изоляция через git worktree** (из Composio/Claude Squad/Overstory) → закрывает недостаток #1 (нулевая параллельность), ускорение в 3-5 раз
8. **Маршрутизация ревью** (из Composio) → умная эскалация от ИИ к человеку; вместе с фичей 1 закрывает недостаток #7 (ревью без детерминизма)

Общий effort: 44 дня, 18-25 stories, **0 новых зависимостей**.

## Что особенно важно из Composio

Composio Agent Orchestrator — главный источник заимствований. Из 8 фич 4 прямо или косвенно заимствованы у Composio:

1. **CI Failure Injection** — ключевая инновация Composio. 41 self-corrected CI failure, 84.6% success rate, 12 итераций подряд на одном dashboard redesign. bmad-ralph реализует это как `runner.CIRunner` interface в execute loop, между `session.Execute()` и `RealReview()`.

2. **Git Worktree Isolation** — Composio использует 40 worktrees для 30 агентов. bmad-ralph возьмёт паттерн (worktree pool, hot standby), но с 2-4 worktrees вместо 40.

3. **Model Routing** — Composio использует разные модели для Planner vs Executor. bmad-ralph применит аналогичный подход: дешёвая модель для простых задач/review, дорогая для архитектурных.

4. **Review Routing** — Composio роутит review между LLM и human по severity. bmad-ralph добавит `gates.ReviewRouter` для автоматической эскалации.

Чего НЕ берём из Composio как есть: 8 точек расширения (перебор), 30 параллельных агентов (данные Google Research), дашборд (bmad-ralph — CLI по замыслу). Но автомат состояний и прослойка сред выполнения — пересмотрены в Разделе 7.6 как перестройки "на вырост".

## Что не берём сейчас, а что берём на вырост

| Паттерн | Сейчас | На вырост (Раздел 7.6) |
|---------|--------|----------------------|
| Флот/рой (30-60 агентов) | НЕТ (Google: деградация 39-70%) | НЕТ — контролируемый параллелизм (2-4 работника) вместо флота |
| Прослойка сред выполнения | НЕТ (пока не нужна) | ДА — страховка от несовместимых обновлений Claude Code (~12 дней) |
| Встроенная база данных (SQLite) | НЕТ (6 файлов достаточно) | ДА — необходимость при параллельном запуске |
| Автомат состояний | НЕТ (3 фазы хватает) | ДА — при 5+ функциях в цикле выполнения скрытые состояния = хаос |
| Система расширений (8 точек) | НЕТ (перебор) | ЧАСТИЧНО — хуки (1 точка, внешние команды, ~4 дня) |
| Перекрёстная проверка второй моделью | НЕТ (сложно) | ДА — +20% к качеству, требует прослойку сред |
| Настраиваемые промпты | — | ДА — 2,5 дня, полезно сразу |
| Обмен сообщениями между агентами | НЕТ | НЕТ — даже при параллелизме достаточно общего состояния |
| Дашборд/визуальный интерфейс | НЕТ | НЕТ — наблюдаемость через Jaeger/Grafana покрывает задачу |

## Три горизонта стратегии

**Горизонт 1 (0-3 месяца): быстрые улучшения без новых зависимостей**
Волна 1 (8 дней): CI-проверка, таймаут выполнения, авто-подтверждение.
Волна 2 (10 дней): маршрутизация моделей, наблюдаемость, инкрементальный контекст.
Итого 18 дней, 0 новых зависимостей. Закрывает недостатки #3, #6, #7 (CI, наблюдаемость, детерминизм ревью). #5 (монолитный runner) смягчается косвенно через выделение ответственностей.

**Горизонт 2 (3-6 месяцев): Подготовка фундамента**
Настраиваемые промпты (2,5 дня), хуки (4 дня), автомат состояний (14 дней).
Итого 20,5 дней. Не ломает текущую архитектуру, но создаёт основу для Горизонта 3.

**Горизонт 3 (6-12 месяцев): архитектурные перестройки**
Волна 3: worktree + наблюдение + маршрутизация ревью (26 дней, из Раздела 6).
Прослойка сред выполнения (12 дней), расширение Волны 3 до полноценного параллельного запуска с SQLite (~5 дней overhead), перекрёстная проверка второй моделью (5 дней).
Ломает session/ и runner/, но даёт: независимость от провайдера, ускорение в 3-5 раз, +20% к качеству ревью.

Недостатки #2 (зависимость от Claude Code) и #8 (проблема холодного старта знаний) — не закрываются ни одним горизонтом напрямую. #2 смягчается прослойкой сред выполнения (Горизонт 3). #8 — через стартовые шаблоны LEARNINGS.md (отдельная задача, ~1 день).

**Суммарно:** Волны 1-3 из дорожной карты — 44 дня (0 новых зависимостей). Перестройки "на вырост" — дополнительные ~32,5 дня (промпты, хуки, автомат, прослойка) плюс доработка Волны 3 с SQLite (~5 дней) и перекрёстная проверка (~5 дней). Итого со всеми направлениями: ~86,5 дней. Из них 18 дней — быстрые улучшения без рисков, 20,5 — подготовка фундамента, остальное — контролируемые архитектурные перестройки.

## Итоговый принцип

bmad-ralph сегодня — инструмент для одного разработчика с 8 тысячами строк кода. Но архитектурные решения, принимаемые сейчас (хуки, автомат состояний, прослойка сред), определяют, сможет ли он через год стать инструментом для десятков разработчиков на проектах в 100 тысяч строк.

Composio показал: оркестрация флотом работает для тех, у кого $29M и 40 тысяч строк TypeScript. bmad-ralph может получить 80% пользы за 20% цены: контролируемый параллелизм (2-4 работника) вместо флота (30), хуки вместо 8 точек расширения, перекрёстная проверка вместо распределённого консенсуса.

Стратегия не "скопировать Composio", а **извлечь доказанные паттерны и адаптировать под Go CLI с 3 зависимостями**. CI-проверка с автоисправлением (84,6% у Composio), маршрутизация моделей (85% экономии по данным RouteLLM), git worktree (7 из 11 оркестраторов) — конкретные, измеримые улучшения. Всё остальное — когда данные покажут необходимость.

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

_Итоговый архитектурный анализ bmad-ralph. Дата: 2026-03-10. Версия: 3.0.
4 части + 3 дополнительных раздела, 46 references, 40+ инструментов, 6 промежуточных + 5 аналитических отчётов._
