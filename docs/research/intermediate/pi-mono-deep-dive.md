# Pi (pi-mono) Deep Dive: минималистичный AI coding agent

Дата: 2026-03-10
Автор: bmad-ralph research

---

## Executive Summary

- Pi — минималистичный terminal coding agent от Mario Zechner (создателя libGDX), 22K+ stars, 143 контрибьютора [1]
- Ядро: 4 инструмента (read, write, edit, bash) + system prompt менее 1000 токенов — на порядок меньше Claude Code (~10000 токенов) [2][3]
- Pi стал движком OpenClaw (145K+ stars за неделю), доказав что минимализм масштабируется [4]
- TypeScript monorepo из 7 пакетов с трёхуровневой архитектурой: foundation → infrastructure → application [5]
- Расширяемость через Extensions, Skills, Prompt Templates, Themes и Packages — без модификации ядра [6]
- Overstory использует Pi как один из 7+ pluggable runtime наряду с Claude Code, Codex, Gemini CLI [7]
- Ключевой урок для bmad-ralph: prompt engineering важнее количества инструментов; LLM уже знают что такое coding agent

---

## 1. Архитектура Pi: TypeScript monorepo

Pi живёт в репозитории `badlogic/pi-mono` [1] — TypeScript monorepo на npm workspaces с lockstep-версионированием (все пакеты на одной версии, текущая 0.57.0). Архитектура строго трёхуровневая.

### Foundation Layer (нулевые внутренние зависимости)

**@mariozechner/pi-ai** — унифицированный LLM API:
- 20+ провайдеров (Anthropic, OpenAI, Google, xAI, Groq, Cerebras, OpenRouter, Bedrock, Vertex AI, Mistral, Ollama)
- Каталог 100+ моделей с tool calling
- Два уровня API: `stream()` (нативный провайдер) и `streamSimple()` (каноническая обёртка)
- Context handoff: переключение между провайдерами mid-session с конвертацией (thinking traces Anthropic → XML-блоки для OpenAI)
- OAuth management с file locking и auto-refresh
- Token/cost tracking (best-effort, провайдеры несовместимы)

**@mariozechner/pi-tui** — standalone TUI-библиотека (подробнее в разделе 7)

### Infrastructure Layer

**@mariozechner/pi-agent-core** — agent runtime, зависит только от pi-ai:
- `agentLoop()` — state machine оркестрации
- Tool execution с валидацией через TypeBox schema
- Transport abstraction через `streamFn` callback — декаплит agent logic от network
- Два режима: sequential и batch tool execution

### Application Layer

| Пакет | Зависимости | Назначение |
|-------|-------------|------------|
| **pi-coding-agent** | ai, agent-core, tui | CLI-приложение, extensions, sessions |
| **pi-mom** | coding-agent, agent-core, ai | Slack-бот (переиспользует coding-agent) |
| **pi-web-ui** | ai, tui | React-компоненты для browser chat |
| **pi-pods** | agent-core | CLI для управления vLLM GPU pods |

### Build Order

Строго последовательный с учётом DAG зависимостей [5]:
```
pi-ai → pi-tui → pi-agent-core → pi-coding-agent → pi-mom → pi-web-ui → pi-pods
```

Все пакеты используют `tsgo` (@typescript/native-preview compiler) вместо стандартного tsc. Линтинг через Biome, git hooks через Husky.

**Сравнение с bmad-ralph:** bmad-ralph использует плоскую Go-структуру (`cmd/ralph → runner → session, gates, config`). Pi демонстрирует что даже при 7 пакетах layered architecture работает, если DAG строгий. Однако Go-модульная система проще npm workspaces.

---

## 2. Философия минимализма: почему 4 инструмента работают

### System Prompt

Полный system prompt Pi [2][3]:

> "You are Pi, a coding assistant. You help users write, debug, and understand code. You have access to these tools: read (files/images), write (create/overwrite), edit (surgical text replacement), bash (shell commands). Work directly in the user's project. Read files to understand context before making changes."

Вместе с определениями инструментов — менее 1000 токенов. Для сравнения:
- Claude Code: ~10000 токенов system prompt [3]
- OpenCode: cut-down версия Claude Code prompt [8]
- Codex: сопоставимо минимальный подход [9]

### Почему это работает

Аргументация Zechner основана на трёх тезисах [2]:

1. **RL-training hypothesis**: Все frontier-модели прошли RL-обучение на задачах coding agent и "inherently understand what a coding agent is" без verbose system prompt. 10000 токенов промпта — overhead без added capability.

2. **Bash subsumes tools**: Если нужен ripgrep — `rg` через bash. Если нужен GitHub — `gh` через bash. Модель умеет читать `--help` и документацию CLI-утилит. Специализированные инструменты (Grep, Glob, WebSearch) добавляют токены в prompt без пропорционального прироста качества.

3. **Benchmark evidence**: Terminus 2 — агент, которому дана ТОЛЬКО tmux-сессия, без файловых инструментов — "holding its own against agents with far more sophisticated tooling" на Terminal-Bench [10]. Это эмпирическое доказательство что минимализм не уступает.

### YAGNI как архитектурный принцип

Zechner формулирует: "If I don't need it, it won't be built" [2]. Конкретные осознанные исключения:

| Не включено | Почему |
|-------------|--------|
| YOLO/permissions | "Security theater" — если есть bash, sandbox бессмысленен |
| Встроенные ToDo | Путают модель; внешний markdown-файл лучше |
| Plan mode | Файловые планы дают observability, которой нет у sandboxed planning |
| MCP support | 7-9% контекста на token overhead для редко используемых инструментов |
| Background bash | tmux даёт лучшую observability |
| Sub-agents | Отсутствие прозрачности; spawn через bash когда нужно |

### Критический контрпункт (от самого Zechner)

> "Nobody knows yet how to do this properly. We are all just throwing shit at the wall, declaring victory, while secretly crying." [11]

Это не hubris минималиста — это осознанный скептицизм. Pi работает не потому что 4 инструмента — серебряная пуля, а потому что overhead от дополнительных инструментов в текущих моделях не оправдан.

---

## 3. Extensions, Skills, Prompt Templates, Themes

Pi предлагает четыре механизма расширения без модификации ядра [6][12]:

### Extensions (TypeScript-модули)

Самый мощный механизм. Extension — TypeScript-модуль, загружаемый через `jiti` (JIT-транспиляция), с доступом к:
- **registerTool()** — добавление инструментов, вызываемых LLM
- **registerCommand()** — добавление slash-команд
- **Lifecycle hooks**: `before_agent_start`, `tool_execution_start`, `tool_execution_end`, `message_end`
- **UI overlays**: `ctx.ui.showOverlay()` для кастомных TUI-компонентов
- **Message injection**: вставка контекста перед каждым turn
- **Message filtering**: RAG, long-term memory, custom compaction

Armin Ronacher (создатель Flask) описывает свой опыт [13]: он попросил Pi создать extensions `/answer`, `/todos`, `/review` — "none of this was written by me, it was created by the agent to my specifications." Pi-идея: агент расширяет сам себя.

### Skills (capability packages)

Пакеты возможностей, загружаемые on-demand. Доступны как `/skill:name` команды. Обнаруживаются через DefaultResourceLoader в цепочке приоритетов: project-local → global → installed packages → built-in.

### Prompt Templates (YAML/Markdown)

Структурированные фрагменты system message, расширяемые через `/templatename`. Позволяют переиспользовать паттерны промптов между проектами.

### Themes (визуальная конфигурация)

Размещаются в `~/.pi/agent/themes/` или `.pi/themes/`. Live-reloadable, настраивают цвета и стили TUI.

### Packages (npm/git distribution)

Все четыре типа ресурсов пакуются в Pi Packages и распространяются через npm или git:
```bash
pi install npm:@scope/my-ext    # установка
pi install git:user/repo        # из git
pi config                       # включение/выключение ресурсов
```

**Экосистема**: awesome-pi-agent [14] собирает community-extensions. Форк oh-my-pi [15] добавляет LSP, Python, browser, subagents поверх ядра Pi.

---

## 4. Pi в оркестраторах: Overstory

Overstory [7] — multi-agent orchestration platform с pluggable runtime adapters. Pi — один из 7 поддерживаемых runtime:

| Runtime | CLI | Guard Mechanism |
|---------|-----|-----------------|
| Claude Code | `claude` | settings.local.json hooks |
| **Pi** | `pi` | Guard extension через `.pi/extensions/` |
| Codex | `codex` | Flag-based restrictions |
| Gemini | `gemini` | OS-level sandboxing |
| GitHub Copilot | `copilot` | Runtime-specific |
| OpenCode | `opencode` | Runtime-specific |
| Sapling | `sp` | Runtime-specific |

### Как Overstory интегрирует Pi

`AgentRuntime` interface определяет контракт: spawning, config deployment, guard enforcement, readiness detection, transcript parsing. Для Pi:
- Guard enforcement реализуется через extension, загружаемую в `.pi/extensions/`
- Каждый agent-worker запускается в изолированном git worktree через tmux
- Коммуникация через SQLite mail system (WAL mode, ~1-5ms/query)
- Merge queue (FIFO) с 4-tier conflict resolution

### OpenClaw integration

OpenClaw использует Pi SDK напрямую [4][13]:
```typescript
import { createAgentSession } from '@mariozechner/pi-coding-agent';
```
Не subprocess, не RPC — прямой import и instantiation AgentSession. Это стало возможным благодаря чистому разделению pi-agent-core от CLI-обёртки.

**Релевантность для bmad-ralph:** bmad-ralph запускает Claude Code как subprocess. Pi SDK-подход даёт глубже интеграцию (доступ к session state, token counts, message history). Но это требует TypeScript runtime, что для Go CLI нерелевантно.

---

## 5. Pi vs Claude Code: что лучше, что хуже

### Сводная таблица

| Аспект | Pi | Claude Code |
|--------|-----|-------------|
| System prompt | ~200 токенов core + ~800 tools = <1000 | ~10000 токенов |
| Инструменты (core) | 4 (read, write, edit, bash) | 10+ (Read, Write, Edit, Bash, Glob, Grep, WebSearch, WebFetch, Notebook, Task) |
| Провайдеры | 20+ (OpenAI, Anthropic, Google, xAI, Groq...) | Только Anthropic Claude |
| Security model | YOLO — нет ограничений | Deny-first, 5 modes, sandbox, Haiku pre-screening |
| Расширяемость | Extensions, Skills, Templates, Themes, Packages | Hooks, MCP servers |
| Sub-agents | Нет (spawn через bash) | Встроенные Task sub-agents |
| Plan mode | Нет (файловые планы) | Встроенный |
| Cost tracking | Встроенный, per-session | Встроенный |
| MCP | Нет (осознанное решение) | Да, first-class support |
| Открытость | MIT, полностью open source | Closed source CLI |
| Stars | 22K | ~35K |

### Где Pi сильнее

1. **Provider flexibility**: работает с любой моделью. bmad-ralph теоретически мог бы orchestrate Pi-sessions с разными моделями для разных задач
2. **Token efficiency**: <1000 токенов prompt vs ~10000 — экономия ~9000 токенов на каждом запросе. При 200 iterations за sprint — ощутимая экономия
3. **Transparency**: каждое действие видно, нет invisible sub-agents
4. **Self-extension**: агент может создать себе новый инструмент в runtime
5. **Session branching**: ветвление разговора без потери контекста

### Где Claude Code сильнее

1. **Security**: production-grade permission model, Pi — полный YOLO
2. **Built-in tools**: Glob, Grep, WebSearch, WebFetch оптимизированы для coding tasks
3. **Extended thinking**: глубокая интеграция с Claude reasoning
4. **MCP ecosystem**: доступ к тысячам tool servers
5. **Hooks system**: lifecycle hooks без необходимости писать extension code
6. **Enterprise support**: Anthropic backing, SLA, compliance

---

## 6. Mario Zechner: кто он и почему создал Pi

### Биография

Mario Zechner [16] — 41-летний разработчик, коуч и angel investor из Граца, Австрия. Ключевые вехи:

- **2009-2016**: Создал libGDX — кроссплатформенный Java game framework [17], один из самых популярных в мире (23K+ stars). Начал как AFX (Android Effects), open-sourced в 2010 на Google Code.
- **Книга**: "Beginning Android Games" — стандартный учебник по Android game dev
- **RoboVM**: работал над компилятором Java → native для iOS
- **2024-2025**: Hardware проекты (Boxie — offline audio player), социальные проекты (Cards for Ukraine — €300K+ donations)
- **2025**: Начал строить Pi, разочаровавшись в Claude Code

### Мотивация создания Pi

Zechner объясняет в Year in Review 2025 [11]:

> Frustrated by constant changes to Claude Code's toolset and system prompts disrupting his workflows, Zechner built his own minimal coding agent harness called pi.

Эволюция его подхода к AI coding за 3 года: ChatGPT copy-paste → Copilot autocomplete → Cursor → Claude Code → собственный агент.

### Философия

Zechner — domain expert, не AI researcher. Его подход прагматичный:
- "Agents are really only effective in the hands of domain experts" who can verify outputs [11]
- Скептицизм к AI hype при активном использовании инструментов
- Investigative journalism: анализ AI в австрийских медиа, школьных системах, госсервисах
- Workshops по agentic coding без prescriptive solutions

---

## 7. pi-tui: Terminal UI

pi-tui [18] — standalone TUI-библиотека, переиспользуемая за пределами Pi. Ключевые технические решения:

### Differential Rendering

Алгоритм минимизирует terminal I/O:
1. Full redraw только при изменении размеров терминала или shrink с `clearOnShrink`
2. Line-by-line comparison с предыдущим кадром через `previousLines`
3. Только изменённые строки получают ANSI cursor movement + content update
4. CSI 2026 synchronized output blocks — устраняет flicker
5. `requestRender()` откладывает paint до `process.nextTick` — coalescing multiple state changes

### Component Architecture

Interface `Component` с 4 методами: `render(width)`, `handleInput(data)`, `invalidate()`, `wantsKeyRelease`.

Встроенные компоненты:
- **Editor**: multi-line с autocomplete, undo/redo, kill ring
- **Markdown**: CommonMark с syntax highlighting
- **SelectList**: keyboard-navigable picker
- **Image**: inline через Kitty/iTerm2 protocol
- **Overlay system**: рендеринг поверх содержимого с anchor-позиционированием

### ANSI-Aware Text Utilities

Корректная обработка Unicode: CJK символы (2 columns), emoji с ZWJ sequences, ANSI escape codes (0 columns), OSC 8 hyperlinks.

### IME Support

`Focusable` interface с `CURSOR_MARKER` (APC sequence) для правильного позиционирования IME candidate windows — критично для CJK input.

**Сравнение с bmad-ralph:** bmad-ralph — headless CLI, TUI не требуется. Но pi-tui демонстрирует уровень polish, достижимый в terminal UI, если это приоритет.

---

## 8. Pi vs OpenCode: конкуренция в нише

OpenCode [19] — Go-based terminal coding agent (27K+ stars). Ключевые различия:

| Аспект | Pi | OpenCode |
|--------|-----|----------|
| Язык | TypeScript/Node.js | Go |
| System prompt | <1000 токенов (оригинальный) | Адаптация Claude Code prompt |
| Провайдеры | 20+ | 75+ |
| TUI | Собственный pi-tui (scrollback сохраняется) | Bubbletea (full-screen, теряет scrollback) |
| Расширяемость | Extensions/Skills/Templates/Themes/Packages | Extensions (менее развито) |
| Open source | MIT | MIT |

### HackerNews дискуссия [20]

Сообщество разделено: Pi ценят за philosophy и extensibility, OpenCode — за Go-производительность и количество провайдеров. Оба занимают нишу "open source альтернатива Claude Code."

### Подход к промптам

OpenCode берёт Claude Code prompt и адаптирует, сохраняя структуру и examples [8]. Pi идёт в противоположном направлении — strip everything. Результат: Pi доказывает что 10000 токенов промпта не нужны, OpenCode доказывает что Claude Code prompt портируется на другие модели.

**Релевантность для bmad-ralph:** bmad-ralph написан на Go (как OpenCode), но оркестрирует Claude Code (как модель). Pi и OpenCode показывают два подхода к prompt engineering — максимально детальный vs максимально минимальный. Для ralph plan промптов вопрос: можно ли сократить промпты без потери качества?

---

## 9. Блог-посты Zechner о Pi

### Основной пост: "What I learned building an opinionated and minimal coding agent" (2025-11-30) [2]

Ключевые тезисы:
- Pi создан как "daily driver" для самого Zechner — не как product для рынка
- Terminal-Bench 2.0: pi + Claude Opus 4.5 конкурирует с Codex, Cursor, Windsurf
- Context engineering > prompt engineering: разделение gathering и execution сессий
- Custom compaction: пользователь контролирует что сжимается, а не black-box
- HTML session export для debugging
- Multi-provider context handoff — уникальная фича

### Year in Review 2025 (2025-12-22) [11]

- Pi — "the Hacker's Open Source choice"
- Два месяца ежедневного использования как exclusive driver
- Community contributions растут после launch-поста
- Zechner использует Pi для workshops по agentic coding

### Armin Ronacher: "Pi: The Minimal Agent Within OpenClaw" (2026-01-31) [13]

Ronacher (создатель Flask/Jinja2/Ruff) анализирует:
- "It doesn't flicker, it doesn't consume a lot of memory, it doesn't randomly break"
- Session branching = killer feature для отладки инструментов
- Self-extension > extension marketplace
- "This is not a lazy omission" (об отсутствии MCP)

---

## 10. Что заимствовать для bmad-ralph

### Непосредственно применимые идеи

1. **Минимизация промптов**: Pi доказал что <1000 токенов достаточно для coding agent. Для bmad-ralph это означает: пересмотреть `plan/prompts/plan.md` и `plan/prompts/review.md` на предмет redundancy. Правило: каждый токен промпта должен доказать свою необходимость бенчмарком.

2. **Bash subsumes tools**: вместо добавления новых инструментов в ralph (Grep, Glob) — положиться на bash через Claude Code. Модель умеет `rg`, `find`, `jq`. Меньше инструментов = меньше токенов = больше контекста для задачи.

3. **Session branching для recovery**: pi позволяет branch-and-rewind. Для bmad-ralph аналог — git checkpoint перед каждой фазой (уже есть в runner). Pi подтверждает что этот паттерн работает.

4. **File-based plans > plan mode**: Zechner сознательно отказался от встроенного plan mode в пользу markdown-файлов. bmad-ralph уже использует `sprint-tasks.md` — это правильный подход, Pi валидирует его.

5. **Self-extension паттерн**: вместо предустановленных extensions — дать агенту возможность создать себе tooling. Для ralph run: если Claude Code нужен кастомный скрипт для тестирования, он должен написать его сам.

### Архитектурные наблюдения

6. **Layered packages с чистым DAG**: Pi использует 3 уровня (foundation → infrastructure → application). bmad-ralph использует плоскую структуру. При росте до двухфазного планирования стоит рассмотреть выделение `plan/` в отдельный layer с чётким interface.

7. **Provider abstraction**: Pi работает с 20+ провайдерами. bmad-ralph привязан к Claude Code CLI. Долгосрочно: transport abstraction (subprocess CLI vs SDK vs API) позволит тестировать с mock provider.

8. **Token/cost tracking**: Pi делает best-effort cost tracking per session. bmad-ralph имеет metrics (Story 7.x), но token cost — полезная добавка для sprint budget estimation.

### Чего НЕ стоит заимствовать

9. **YOLO security**: Pi сознательно отказывается от permissions. Для bmad-ralph, оркестрирующего автономные sessions, gates и permission boundaries — необходимость, а не overhead.

10. **Отказ от MCP**: Pi отвергает MCP из-за token overhead. bmad-ralph работает через Claude Code, который активно использует MCP — отказываться от MCP нет смысла.

11. **TypeScript monorepo**: Go + cobra — правильный выбор для CLI orchestrator. TypeScript с npm workspaces вносит complexity (lockstep versioning, node_modules, etc).

---

## 11. Другие аналоги в нише минималистичных coding agents

### Прямые конкуренты Pi

| Agent | Язык | Stars | Подход | Уникальное |
|-------|------|-------|--------|------------|
| **Pi** | TypeScript | 22K | 4 tools, <1000 tok prompt | Self-extension, OpenClaw engine |
| **OpenCode** [19] | Go | 27K | Адаптация Claude Code prompt | 75+ провайдеров, Bubbletea TUI |
| **Aider** [21] | Python | 30K+ | Git-first pair programming | Git как first-class citizen, auto-commit |
| **Goose** [22] | Rust | 27K | On-machine extensible agent | Block (Square) backing, Linux Foundation |
| **Codex CLI** [9] | Rust | 20K+ | OpenAI native | Встроенный code review agent |

### Расширенная экосистема

| Agent | Фокус | Релевантность для bmad-ralph |
|-------|-------|------------------------------|
| **oh-my-pi** [15] | Fork Pi + LSP, subagents, Python, browser | Показывает как минимальное ядро расширяется до полноценного harness |
| **Amp** | Composable tools + sub-agents (Oracle, Librarian) | Модель специализированных sub-agents для разных фаз |
| **Droid** (Factory) | Специализированные sub-agents (Code/Knowledge/Reliability/Product) | Top Terminal-Bench (58.75%), domain-specific agents |
| **RA-Aid** [23] | Research/Plan/Implement pipeline на LangGraph | Closest к bmad-ralph philosophy: фазовый подход |
| **Continue** | IDE extension, model-agnostic | Open source, 100+ языков, но не CLI |
| **Roo Code** | Fork Cline, role-driven modes | Architect/tester specialization |

### Overstory: meta-orchestrator [7]

Overstory — не agent, а **orchestrator of agents**, ближайший конкурент концепции bmad-ralph:
- Pluggable runtime (Pi, Claude Code, Codex, Gemini, OpenCode, Copilot, Sapling)
- Git worktree isolation + tmux sessions
- SQLite-based inter-agent communication
- FIFO merge queue с 4-tier conflict resolution
- Tiered watchdog (mechanical → AI-triage → monitor agent)

**Ключевое отличие от bmad-ralph**: Overstory оркестрирует **параллельные** agents, bmad-ralph — **последовательные** tasks. Overstory Growth backlog bmad-ralph (`ralph run --epics` с волновым параллелизмом) архитектурно близок к Overstory.

---

## Источники

1. [badlogic/pi-mono — GitHub](https://github.com/badlogic/pi-mono) — 22K stars, MIT license, 7 packages
2. [What I learned building an opinionated and minimal coding agent — mariozechner.at](https://mariozechner.at/posts/2025-11-30-pi-coding-agent/) — Основной блог-пост Zechner
3. [Pi vs Claude Code comparison — disler/pi-vs-claude-code](https://github.com/disler/pi-vs-claude-code) — Feature comparison repository
4. [Agent Pi: How 4 Tools Coding Agent Power OpenClaw — Medium](https://medium.com/@shivam.agarwal.in/agentic-ai-pi-anatomy-of-a-minimal-coding-agent-powering-openclaw-5ecd4dd6b440)
5. [Package Architecture — DeepWiki](https://deepwiki.com/badlogic/pi-mono/1.1-package-architecture) — Детальный разбор layered architecture
6. [Extensions documentation — GitHub](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/docs/extensions.md)
7. [Overstory — Multi-agent orchestration — GitHub](https://github.com/jayminwest/overstory)
8. [OpenCode vs Pi — HackerNews discussion](https://news.ycombinator.com/item?id=47085402)
9. [Codex CLI — OpenAI](https://github.com/openai/codex) — Rust-based minimalist agent
10. [Terminal-Bench 2.0](https://www.tbench.ai/) — Benchmark leaderboard
11. [Year in Review 2025 — mariozechner.at](https://mariozechner.at/posts/2025-12-22-year-in-review-2025/)
12. [pi-coding-agent CLI — DeepWiki](https://deepwiki.com/badlogic/pi-mono/4-@mariozechnerpi-coding-agent) — Детали CLI, modes, session management
13. [Pi: The Minimal Agent Within OpenClaw — Armin Ronacher](https://lucumr.pocoo.org/2026/1/31/pi/) — Анализ от создателя Flask
14. [awesome-pi-agent — GitHub](https://github.com/qualisero/awesome-pi-agent) — Community extensions list
15. [oh-my-pi — can1357/oh-my-pi](https://github.com/can1357/oh-my-pi) — Fork с LSP, subagents, browser
16. [Mario Zechner — LinkedIn](https://www.linkedin.com/in/mariozechner/)
17. [libGDX — Wikipedia](https://en.wikipedia.org/wiki/LibGDX) — Java game framework, 23K+ stars
18. [pi-tui — DeepWiki](https://deepwiki.com/badlogic/pi-mono/5-pi-tui:-terminal-ui-library) — Terminal UI library details
19. [OpenCode — opencode-ai/opencode](https://github.com/opencode-ai/opencode) — Go-based terminal agent
20. [Is pi better than opencode? — HackerNews](https://news.ycombinator.com/item?id=47085402)
21. [Aider — aider.chat](https://aider.chat/) — Git-first pair programming
22. [Goose — block/goose](https://github.com/block/goose) — Block's open source agent, 27K stars
23. [RA-Aid — ra-aid.ai](https://www.ra-aid.ai/) — Research/Plan/Implement pipeline
24. [Pi Coding Agent: The Architecture of Agent-Based Minimalism — Innobu](https://www.innobu.com/en/articles/pi-coding-agent-minimalism)
25. [The 2026 Guide to Coding CLI Tools — Tembo](https://www.tembo.io/blog/coding-cli-tools-comparison)
26. [Conductors to Orchestrators — O'Reilly](https://www.oreilly.com/radar/conductors-to-orchestrators-the-future-of-agentic-coding/)
