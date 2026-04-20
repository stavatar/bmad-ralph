# Пропущенные аналоги: мультиагентные оркестраторы для AI-кодинга

_Дата: 2026-03-10. Методология: web search по 10 направлениям, фильтрация по списку 19 уже исследованных._

---

## Контекст

Предыдущее исследование (`multi-agent-orchestrators-comparison-2026-03.md`) покрыло 19 инструментов:
Composio, Gastown, Conductor, Code-Conductor, Ruflo, Multiclaude, ccswarm, Overstory,
Ralph TUI, Agent Teams, Goosetown, OMC, AMUX, AI Maestro, OpenClaw, Kilo Code,
OpenCode, Pi, TUICommander.

Ниже — **только новые находки**, не входящие в этот список.

---

## 1. Claude Code экосистема: новые оркестраторы

### 1.1 Claude Squad
- **GitHub:** [smtg-ai/claude-squad](https://github.com/smtg-ai/claude-squad)
- **Язык:** Go
- **Архитектура:** TUI-менеджер множественных AI-терминальных агентов. Управляет параллельными сессиями Claude Code, Aider, Codex CLI, OpenCode, Amp. Каждый агент работает в отдельном tmux pane с изолированным git worktree.
- **Отличие:** runtime-agnostic менеджер сессий (не оркестратор задач). Фокус на UI управления, а не на декомпозиции задач. Ближе к AMUX, но с worktree isolation.
- **Для bmad-ralph:** паттерн TUI-управления несколькими сессиями. При переходе к параллельному runner (Growth backlog) — референс для tmux-based session management.

### 1.2 Claude Code Agent Farm
- **GitHub:** [Dicklesworthstone/claude_code_agent_farm](https://github.com/Dicklesworthstone/claude_code_agent_farm)
- **Язык:** Python
- **Архитектура:** оркестрация 20+ параллельных Claude Code агентов. Lock-based координация (file locks для предотвращения конфликтов). Real-time tmux мониторинг. Специализация: automated bug fixing, best-practices sweeps.
- **Отличие:** фокус на «sweep» паттерне — один и тот же набор правил применяется ко всем файлам codebase параллельно. Не задачи из плана, а массовые проверки.
- **Для bmad-ralph:** паттерн lock-based координации для параллельного runner. Sweep-режим потенциально полезен для knowledge enforcement (массовое применение 142+ правил).

### 1.3 Claude Code Agentrooms
- **GitHub/сайт:** [claudecode.run](https://claudecode.run/)
- **Язык:** TypeScript
- **Архитектура:** desktop app + API. Координация через @mentions (агенты общаются друг с другом через текстовые упоминания). Routing задач к специализированным агентам. Поддержка local + remote агентов.
- **Отличие:** mention-based коммуникация (не message bus, не SQLite mail). Desktop app с визуальным интерфейсом координации.
- **Для bmad-ralph:** @mention паттерн — легковесная альтернатива формальному inter-agent messaging для Growth-фазы.

### 1.4 Symphony of One MCP
- **GitHub:** [ai-wes/claude-symphony-of-one-mcp](https://github.com/ai-wes/claude-symphony-of-one-mcp)
- **Язык:** TypeScript (MCP server)
- **Архитектура:** MCP-сервер, через который несколько Claude-инстансов координируются через централизованный hub. Predefined agent roles (Development, Analysis, QA, Operations, Docs, Research). Task templates для типовых workflows.
- **Отличие:** реализован как MCP server — подключается к Claude Code через стандартный протокол, без обёрток. Shared workspace + real-time communication через MCP.
- **Для bmad-ralph:** если bmad-ralph когда-либо станет MCP server (а не CLI wrapper), Symphony — референс архитектуры. Role templates — аналог наших agent prompts.

### 1.5 wshobson/agents
- **GitHub:** [wshobson/agents](https://github.com/wshobson/agents)
- **Язык:** Claude Code plugin (Markdown + YAML)
- **Архитектура:** 112 специализированных AI агентов + 16 workflow orchestrators + 146 skills, организованных в 72 single-purpose plugins. Workflows: git, full-stack, TDD, Conductor (context-driven dev), Agent Teams.
- **Отличие:** не код, а plugin-экосистема. Максимально модульная декомпозиция (72 плагина × ~3 агента каждый). Работает поверх Claude Code Plugin System.
- **Для bmad-ralph:** шаблон организации agent prompts через plugin system. 112 ролей — источник идей для расширения нашего набора agent prompts.

### 1.6 SuperClaude Framework
- **GitHub:** [SuperClaude-Org/SuperClaude_Framework](https://github.com/SuperClaude-Org/SuperClaude_Framework)
- **Язык:** Markdown (конфигурация Claude Code)
- **Архитектура:** мета-фреймворк, трансформирующий Claude Code через behavioral instruction injection. Cognitive personas (режимы мышления) + development methodologies. Agents — это .md файлы с domain-specific expertise.
- **Отличие:** не оркестратор, а «прошивка поведения» через правила. Ближе к нашей knowledge system, но без lifecycle (extract → distill → inject).
- **Для bmad-ralph:** паттерн cognitive personas. Если в будущем добавляем «режимы» агента (conservative vs aggressive review), SuperClaude — референс.

---

## 2. Runtime-agnostic и multi-model оркестраторы

### 2.1 MCO (Multi-CLI Orchestrator)
- **GitHub:** [mco-org/mco](https://github.com/mco-org/mco)
- **Язык:** неизвестен (вероятно TypeScript/Go)
- **Архитектура:** нейтральный orchestration layer для Claude Code, Codex CLI, Gemini CLI, OpenCode, Qwen Code. Работает из Cursor, Trae, Copilot, Windsurf или plain shell. Fan-out: одна задача → несколько агентов параллельно. Вывод: JSON, SARIF, PR-ready Markdown.
- **Отличие:** единственный оркестратор, фокусирующийся на cross-agent consensus. Одна задача (e.g., code review) отправляется Claude + Codex + Gemini параллельно, результаты агрегируются. Wall-clock time = slowest agent.
- **Для bmad-ralph:** cross-model verification (e.g., Claude пишет код, Gemini/Codex ревьюит). Потенциально полезно для review pipeline — вместо однократного LLM review использовать MCO-подход с multi-model consensus.

### 2.2 Maestro Gemini
- **GitHub:** [josstei/maestro-gemini](https://github.com/josstei/maestro-gemini)
- **Язык:** TypeScript/Markdown (Gemini CLI extension)
- **Архитектура:** 12 специализированных subagents под управлением TechLead orchestrator. 4-phase workflow: Design → Plan → Execute → Complete. Parallel dispatch независимых фаз. Standalone dev tools (code review, debugging, security, performance).
- **Отличие:** 4-phase структура очень похожа на bmad-ralph pipeline. TechLead = аналог нашего Plan → Execute → Review. Но реализован для Gemini CLI, не Claude.
- **Для bmad-ralph:** 4-phase workflow — валидация нашего подхода от другой экосистемы. 12 subagent roles — источник идей для расширения.

### 2.3 Amp (Sourcegraph)
- **GitHub/сайт:** [ampcode.com](https://ampcode.com/), [sourcegraph.com/amp](https://sourcegraph.com/amp)
- **Язык:** TypeScript
- **Архитектура:** agentic coding tool от Sourcegraph. Subagents с собственными context windows для параллельного выполнения. Автоматический выбор модели (Claude Opus 4.6, GPT-5.4, fast models). Team features — shared threads, context, workflows.
- **Отличие:** multi-model orchestration внутри одного инструмента (не cross-CLI). Oracle pattern: автоматическое обращение к reasoning model (GPT-5) для сложных задач. Codebase intelligence от Sourcegraph.
- **Для bmad-ralph:** Oracle pattern — идея для auto-escalation: если Claude Code не справляется с задачей за N итераций, автоматически переключаться на более мощную модель. Multi-model selection — потенциальная Growth-фича.

---

## 3. IDE-интегрированные агенты с multi-agent capabilities

### 3.1 Google Antigravity
- **Сайт:** Mission Control IDE (Google)
- **Язык:** proprietary
- **Архитектура:** agent-first IDE с Mission Control для координации агентов. Built-in browser. Поддержка Gemini 3 Pro, Claude Sonnet 4.5, GPT-OSS. Multi-agent orchestration из коробки.
- **Отличие:** IDE-first подход (не CLI). Mission Control — визуальный координатор агентов. Multi-model из коробки (Gemini + Claude + GPT).
- **Для bmad-ralph:** концепция Mission Control как dashboard. При добавлении web UI (Growth backlog) — референс визуализации агентных workflow.

### 3.2 Augment Code (Intent)
- **Сайт:** [augmentcode.com](https://www.augmentcode.com/)
- **Язык:** proprietary
- **Архитектура:** spec-driven workspace. Agents share a living specification, execute в изолированных git worktrees. Plans evolve по мере выполнения. Coordination через shared spec, не через messaging.
- **Отличие:** spec-driven coordination — агенты координируются через общий spec-документ, не через message bus. Spec обновляется по мере выполнения, создавая «живой контракт».
- **Для bmad-ralph:** living spec pattern. Наш sprint-tasks.md уже играет роль shared spec. Intent показывает, что можно deepenить этот подход: spec как coordination mechanism, не просто task list.

### 3.3 Cursor Background Agents
- **Сайт:** cursor.com
- **Язык:** proprietary
- **Архитектура:** до 8 parallel subagents + recursive nesting. Background agents бегут в cloud VMs (close laptop, review later). Multi-agent orchestration + swarm experiments (сотни агентов на большие codebase).
- **Отличие:** cloud VM isolation (не worktrees). Background/async execution — агент продолжает работать даже после отключения пользователя.
- **Для bmad-ralph:** async execution pattern. bmad-ralph уже работает неинтерактивно (`--yes` mode), но cloud VM isolation — следующий уровень для Growth.

### 3.4 Windsurf Wave 13
- **Сайт:** windsurf.com
- **Язык:** proprietary
- **Архитектура:** Cascade стал полностью agentic. Multi-agent sessions + git worktrees + SWE-grep для fast context retrieval.
- **Отличие:** SWE-grep — специализированный поисковый движок для быстрого извлечения контекста из codebase, оптимизированный для AI-агентов.
- **Для bmad-ralph:** SWE-grep концепция. Наш context injection pipeline мог бы использовать specialized search вместо generic grep.

### 3.5 JetBrains Junie
- **Сайт:** JetBrains
- **Язык:** Kotlin
- **Архитектура:** coding agent, встроенный во все JetBrains IDE (IntelliJ, PyCharm, GoLand, WebStorm). Agent mode с полным доступом к IDE capabilities (refactoring, analysis, test runner).
- **Отличие:** глубокая интеграция с IDE AST и refactoring engine. Агент использует structured refactoring (не text-based), что снижает ошибки.
- **Для bmad-ralph:** AST-based refactoring — если bmad-ralph будет поддерживать IDE-рантаймы, structured edits надёжнее text-based.

---

## 4. Специализированные оркестраторы

### 4.1 Zencoder Zenflow
- **Сайт:** [zencoder.ai/zenflow](https://zencoder.ai/zenflow)
- **Язык:** desktop app (Electron?)
- **Архитектура:** spec-driven development (SDD). 4 pillars: Structured Workflows (Plan → Implement → Test → Review), Spec-Driven Dev, Multi-Agent Verification, Parallel Execution. Model-agnostic (Anthropic, OpenAI, Gemini). RED/GREEN/VERIFY loops.
- **Отличие:** multi-agent verification — Claude критикует код, написанный GPT (и наоборот). Cross-model verification снижает blind spots. +20% code correctness по internal данным.
- **Для bmad-ralph:** RED/GREEN/VERIFY loop — формализация нашего Execute → Review цикла. Cross-model verification — потенциальная Growth-фича для review pipeline. SDD approach — валидация spec-first, который мы делаем через plan.md.

### 4.2 Roo Code
- **GitHub:** [RooCodeInc/Roo-Code](https://github.com/RooCodeInc/Roo-Code)
- **Язык:** TypeScript (VS Code extension)
- **Архитектура:** role-based modes (Architect, Code, Debug, Ask, Custom). Multi-model support (Claude, GPT, Gemini, Mistral, local via Ollama). Репутация «инструмента, к которому обращаются, когда другие ломаются».
- **Отличие:** custom modes — пользователь определяет свои роли агентов с кастомными system prompts, tool restrictions, file permissions. Granular tool access control per mode.
- **Для bmad-ralph:** tool access control per agent mode. Идея ограничивать инструменты агента в зависимости от фазы (review agent не может редактировать файлы, только читать).

### 4.3 Qwen Code
- **GitHub:** [QwenLM/qwen-code](https://github.com/QwenLM/qwen-code)
- **Язык:** open-source terminal agent
- **Архитектура:** CLI-агент, оптимизированный для Qwen3-Coder. Built-in Skills + SubAgents. Multi-protocol (OpenAI/Anthropic/Gemini APIs + Qwen OAuth). Claude Code-like experience.
- **Отличие:** open-source альтернатива Claude Code с MoE моделью (80B total, 3B active). 1000 бесплатных запросов/день. Plug-in для VS Code, Zed, JetBrains.
- **Для bmad-ralph:** если когда-либо потребуется runtime-agnostic mode, Qwen Code — ещё один целевой runtime. API-совместимость (OpenAI protocol) упрощает интеграцию.

### 4.4 Memorix (Cross-Agent Memory Bridge)
- **GitHub:** [AVIDS2/memorix](https://github.com/AVIDS2/memorix)
- **Язык:** TypeScript (MCP server)
- **Архитектура:** persistent memory через MCP, работающая across 10 IDE (Cursor, Windsurf, Claude Code, Codex, Copilot, Kiro, Antigravity, OpenCode, Trae, Gemini CLI). Team collaboration, auto-cleanup, mini-skills, workspace sync.
- **Отличие:** cross-agent memory. Контекст сохраняется при переключении между инструментами. Первый инструмент, решающий проблему «потери знаний при смене AI tool».
- **Для bmad-ralph:** cross-tool memory — подтверждение важности нашей knowledge system. Memorix решает смежную проблему (persistence across tools), мы решаем persistence across sessions (extract → distill → inject).

### 4.5 Grov
- **Источник:** Product Hunt
- **Архитектура:** shared reasoning memory поверх Claude Code. Переиспользует validated context для экономии токенов и enforcement паттернов.
- **Отличие:** reasoning memory — не просто facts, а цепочки рассуждений. Если Claude однажды решил проблему определённым способом, Grov кеширует reasoning path для аналогичных задач.
- **Для bmad-ralph:** reasoning memory — расширение нашей knowledge system. Мы сохраняем patterns (факты), Grov сохраняет reasoning chains. Потенциально более мощный подход для knowledge injection.

---

## 5. Agent frameworks, адаптированные для кодинга

### 5.1 CrewAI
- **Сайт:** crewai.com
- **Язык:** Python
- **Архитектура:** role-based multi-agent framework. Agents = employees с responsibilities. Lowest barrier to entry. 70% AI-native business workflows используют CrewAI (по данным jan 2026).
- **Отличие:** не специфичен для кодинга, но широко используется для coding workflows (code review crew, testing crew, deploy crew).
- **Для bmad-ralph:** role-based assignment model как вдохновение. Наши agent prompts уже role-based, но CrewAI добавляет delegation patterns (agent может делегировать подзадачу другому агенту).

### 5.2 LangGraph
- **Сайт:** langchain.com
- **Язык:** Python/TypeScript
- **Архитектура:** graph-based orchestration. Workflows как nodes + edges. Conditional execution, stateful, checkpointing. Industry standard для high-stakes deployments.
- **Отличие:** graph-based workflow definition — DAG задач с условными переходами. Checkpointing — можно возобновить workflow с любой точки.
- **Для bmad-ralph:** наша two-phase architecture (Kahn's topo sort, DAG эпиков) концептуально близка к LangGraph. Checkpointing — идея для resume-on-failure (если runner падает, продолжить с последней выполненной задачи).

---

## 6. Codex CLI и смежные CLI-оркестраторы

### 6.1 OpenAI Codex App
- **Сайт:** [openai.com/codex](https://openai.com/codex)
- **Язык:** Rust (CLI), cloud platform
- **Архитектура:** cloud-based coding agent. Multi-agent через Agents SDK (экспериментальный). Git worktree isolation. Cloud environments. Windows support (март 2026).
- **Отличие:** cloud-first (не local). Worktrees в cloud VMs. Agents SDK позволяет spawn specialized agents внутри Codex. GPT-5.2-Codex model с context compaction.
- **Для bmad-ralph:** context compaction — техника сжатия контекста для длинных сессий. Полезно для нашего knowledge injection (сжимать 142+ правил до essential subset).

### 6.2 Gemini CLI Multi-Agent
- **Сайт:** [github.com/google-gemini/gemini-cli](https://github.com/google-gemini/gemini-cli)
- **Язык:** TypeScript
- **Архитектура:** `/agents:run` запускает новый gemini-cli instance с extension-specific context в `--yolo` mode. Isolated agents с собственными tool sets.
- **Отличие:** extension-based agent isolation. Каждый агент — отдельный CLI-процесс с минимальным context. Yolo mode = auto-approve tool calls.
- **Для bmad-ralph:** extension-based isolation pattern. Аналог нашего `--yes` mode, но с per-agent configuration. Идея: разные config profiles для разных фаз runner.

---

## 7. Паттерны из русскоязычных источников

### 7.1 Habr: мультиагентная разработка в Cursor
- **Источник:** [habr.com/ru/articles/971620](https://habr.com/ru/articles/971620/)
- **Тема:** субагенты в Cursor для больших проектов. Паттерн decompose → subagent dispatch → collect results.
- **Для bmad-ralph:** подтверждение, что subagent pattern работает и в IDE-контексте, не только CLI.

### 7.2 Habr: оркестрация в мультиагентных системах (DomClick)
- **Источник:** [habr.com/ru/companies/domclick/articles/966066](https://habr.com/ru/companies/domclick/articles/966066/)
- **Тема:** production-опыт оркестрации агентов в финтехе. Оркестратор как «точка входа для человека и координатор».
- **Для bmad-ralph:** production patterns оркестрации из enterprise. bmad-ralph — development tool, но принципы coordination/monitoring те же.

### 7.3 Google A2A Protocol
- **Источник:** Habr (упоминание)
- **Тема:** Agent-to-Agent protocol (весна 2025) — открытый стандарт обмена сообщениями между агентами разных платформ.
- **Для bmad-ralph:** если Growth-фаза включает multi-runtime support, A2A — стандарт inter-agent communication.

---

## 8. Сводка: что заимствовать для bmad-ralph

| Приоритет | Паттерн | Источник | Применимость |
|-----------|---------|----------|-------------|
| **Высокий** | Lock-based coordination для параллельного runner | Agent Farm | Growth: параллельные задачи |
| **Высокий** | Cross-model verification в review | MCO, Zenflow | Review pipeline: Claude пишет → другая модель ревьюит |
| **Высокий** | Checkpointing / resume-on-failure | LangGraph | Runner reliability: продолжить с последней задачи |
| **Средний** | Oracle/auto-escalation pattern | Amp | Если Claude не справляется → auto-escalate к stronger model |
| **Средний** | Reasoning memory (не только facts) | Grov | Knowledge system: сохранять reasoning chains, не только patterns |
| **Средний** | Living spec coordination | Augment Intent | sprint-tasks.md как coordination mechanism |
| **Средний** | Tool access control per phase | Roo Code | Review agent без Write доступа |
| **Средний** | Context compaction | Codex | Сжатие 142+ правил до essential subset |
| **Низкий** | Sweep mode (bulk rule enforcement) | Agent Farm | Массовое применение правил к codebase |
| **Низкий** | @mention-based communication | Agentrooms | Легковесный inter-agent messaging |
| **Низкий** | SWE-grep specialized search | Windsurf | Оптимизированный context retrieval |
| **Низкий** | MCP-based orchestration | Symphony of One | Альтернативная архитектура (MCP server вместо CLI) |

---

## 9. Итоги

Найдено **22 новых инструмента/проекта**, не входивших в предыдущее исследование 19 систем.

**Ключевые тренды Q1 2026:**
1. **Multi-model verification** — использование разных LLM для взаимной проверки (Zenflow, MCO)
2. **Cloud VM isolation** — переход от worktrees к полной VM-изоляции (Cursor, Codex)
3. **Spec-driven coordination** — shared specification как coordination mechanism (Augment Intent, Zenflow SDD)
4. **Plugin ecosystem explosion** — 9000+ плагинов Claude Code, 1234+ skills (Antigravity Awesome Skills)
5. **Cross-agent memory** — persistent context across tools и sessions (Memorix, Grov)

**Наиболее ценные для bmad-ralph (немедленная применимость):**
- Lock-based coordination (Agent Farm) — для Growth: параллельный runner
- Cross-model verification (MCO/Zenflow) — для улучшения review качества
- Checkpointing (LangGraph) — для надёжности runner при длинных sprint-ах

---

## Источники

- [Claude Squad](https://github.com/smtg-ai/claude-squad)
- [Claude Code Agent Farm](https://github.com/Dicklesworthstone/claude_code_agent_farm)
- [Claude Code Agentrooms](https://claudecode.run/)
- [Symphony of One MCP](https://github.com/ai-wes/claude-symphony-of-one-mcp)
- [wshobson/agents](https://github.com/wshobson/agents)
- [SuperClaude Framework](https://github.com/SuperClaude-Org/SuperClaude_Framework)
- [MCO](https://github.com/mco-org/mco)
- [Maestro Gemini](https://github.com/josstei/maestro-gemini)
- [Amp (Sourcegraph)](https://ampcode.com/)
- [Augment Code Intent](https://www.augmentcode.com/)
- [Roo Code](https://github.com/RooCodeInc/Roo-Code)
- [Qwen Code](https://github.com/QwenLM/qwen-code)
- [Memorix](https://github.com/AVIDS2/memorix)
- [Zencoder Zenflow](https://zencoder.ai/zenflow)
- [OpenAI Codex](https://openai.com/codex/)
- [Gemini CLI Multi-Agent](https://github.com/google-gemini/gemini-cli)
- [Awesome Claude Code](https://github.com/hesreallyhim/awesome-claude-code)
- [Awesome Claude Code Toolkit](https://github.com/rohitg00/awesome-claude-code-toolkit)
- [Habr: мультиагентная разработка](https://habr.com/ru/articles/993470/)
- [Habr: оркестрация (DomClick)](https://habr.com/ru/companies/domclick/articles/966066/)
- [Habr: от Vibe Coding к Agentic Engineering](https://habr.com/ru/articles/1006096/)
- [Multi-Agent Coding Tools 2026 (Verdent)](https://www.verdent.ai/guides/multi-agent-coding-tools)
