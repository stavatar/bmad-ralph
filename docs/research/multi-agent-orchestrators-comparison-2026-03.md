# Мультиагентные оркестраторы для AI-кодинга: сравнительный анализ

_Дата: 2026-03-10. Методология: deep research (3 агента параллельно, UNION merge)._

---

## 1. Введение

Ландшафт оркестрации AI-агентов для разработки ПО за 2025–2026 прошёл путь от одиночных сессий Claude Code к флотам из 30–60 параллельных агентов. 2026 — «год оркестрации»: узкое место сместилось с «может ли AI писать код» на «как запустить несколько агентов параллельно без хаоса».

Настоящее исследование анализирует **19 инструментов** по шести осям и определяет позицию bmad-ralph на этой карте.

---

## 2. Таксономия

Системы разделены на пять классов:

| Класс | Системы | Суть |
|-------|---------|------|
| **Fleet Orchestrators** | Composio, Gastown, Conductor, Code-Conductor, Ruflo, Multiclaude, ccswarm | Параллельные агенты в worktrees |
| **Runtime-Agnostic** | Overstory, Ralph TUI | Pluggable adapters к любому coding agent |
| **Native Multi-Agent** | Claude Code Agent Teams, Goosetown, Oh My Claude Code | Надстройки для конкретного runtime |
| **Meta-Orchestrators / Dashboards** | AMUX, AI Maestro, OpenClaw, Kilo Code | UI/координация поверх агентов |
| **Agent Runtimes** | OpenCode, Pi (pi-mono) | Не оркестраторы, а runtime-платформы |

bmad-ralph — **последовательный pipeline с quality gates и knowledge lifecycle**, архитектурно ортогональный большинству систем.

### Подтипы по топологии

| Топология | Описание | Системы |
|-----------|----------|---------|
| **Hierarchical** | Центральный координатор → workers | Composio, Gastown, Goosetown, Code-Conductor, ccswarm |
| **Swarm / Task Pool** | Агенты вытягивают задачи из пула | Ruflo, OMC (Swarm mode), AMUX (kanban) |
| **Peer-to-Peer** | Агенты общаются напрямую | Agent Teams, AI Maestro (AMP) |
| **CI-Ratchet** | Если CI проходит — мержим, хаос допустим | Multiclaude |
| **Sequential Pipeline** | Строгая последовательность фаз | bmad-ralph, OMC Pipeline |
| **Phased Parallel** | Последовательные фазы, внутри — параллелизм | Goosetown, Overstory, Ralph TUI |

---

## 3. Сводная сравнительная матрица (основные 11 систем)

| Критерий | bmad-ralph | Composio | Overstory | Gastown | Conductor | Ruflo | Agent Teams | Goosetown | OMC | OpenCode | Pi |
|----------|------------|----------|-----------|---------|-----------|-------|-------------|-----------|-----|----------|-----|
| **Язык** | Go | TypeScript | TypeScript | Go | Swift | TypeScript | N/A | Python | Python | Go | TypeScript |
| **Параллельность** | 1 (seq) | 30 | 5–20 | 20–30 | 5–10 | 60+ | 3–5 | 5–15 | 32 | 1 | 1 |
| **Git isolation** | Нет | Worktree | Worktree | Worktree | Worktree | Нет | Нет | Subagent | Режим | Нет | Нет |
| **Human gates** | Per-task (G1–G6) | PR review | Tier 4 | Нет | Diff review | Нет | Lead | Orchestrator | Режим | Нет | Нет |
| **Knowledge system** | Extract→Distill→Inject (142+ rules) | Нет | Instruction overlays | Seancing | Нет | RAG + self-learning | Нет | Skills (md) | Skills | Нет | Skills |
| **Inter-agent msg** | N/A | Dashboard | SQLite mail | Beads | Нет | Shared memory | team_message() | Town Wall | Нет | Нет | Нет |
| **CI auto-fix** | Нет | Да | Нет | Да | Нет | Нет | Нет | Нет | Нет | Нет | Нет |
| **Review pipeline** | LLM review + human | PR comments | Watchdog | Witness | Manual | Reviewer agent | Нет | Review phase | Нет | Нет | Нет |
| **Cost observability** | MetricsCollector + budget | Нет | Нет | ~$100/час | Нет | Metrics | ~$7.80/task | Нет | Ecomode | Нет | Нет |
| **Runtime agnostic** | Claude Code only | Claude/Codex/Aider | 7+ runtime | Claude only | Claude/Codex | Claude/Codex | Claude only | Goose | Claude only | 75+ LLM | Multi-provider |
| **Maturity** | Production | Beta | Beta | Alpha | Production | v3.5 | Experimental | Beta | Beta | Production | Beta |

---

## 4. Детальный анализ инструментов

### 4.1 ComposioHQ Agent Orchestrator

**Архитектура:** Dual-layered — Planner (декомпозиция задач) + Executor (tool interaction). Каждый агент получает worktree, ветку и PR. 30 агентов / 40 worktrees. Dashboard для мониторинга.

**Сильное:** автоматический CI-fix (при падении CI ошибка инжектируется обратно), review comments роутятся к правильному агенту, 40K строк TypeScript, 3288 тестов, построено за 8 дней собственными агентами.

**Слабое:** stateless (нет knowledge system), нет human gates, привязка к Claude Code.

### 4.2 Overstory

**Архитектура:** Runtime-agnostic через `AgentRuntime` interface — адаптеры для Claude Code, Pi, OpenCode, Codex, Gemini CLI, Sapling, Copilot. SQLite WAL-mode mail (1–5ms). FIFO merge queue с 4-tier conflict resolution. Tiered watchdog (Tier 0: daemon, Tier 1: AI triage, Tier 2: monitor agent).

**Сильное:** единственный оркестратор с 7+ runtime, inter-agent messaging через SQLite, 4-tier merge.

**Слабое:** требует Bun + tmux (не Windows), нет knowledge persistence, complexity overhead для малых задач.

### 4.3 Gastown (Steve Yegge)

**Архитектура:** Go, 7 ролей: Mayor (координатор), Polecats (ephemeral workers), Witness (supervisor), Refinery (merge), Deacon, Dogs, Crew. Beads — git-backed issue tracking. Seancing — воскрешение знаний из прошлых сессий. 225K строк, 100% «vibecoded» за ~17 дней.

**Сильное:** Beads (crash recovery), Seancing (частичный knowledge transfer), 20–30 параллельных.

**Слабое:** $2–5k/мес, 75k строк без тестов, нет human gates, «Wild West» подход.

### 4.4 Conductor (Melty Labs)

**Архитектура:** Native Mac-приложение (Swift). Авто-управление git worktrees. Real-time visibility через нативный UI. Бесплатный.

**Сильное:** лучший UX, простота, прозрачность.

**Слабое:** Mac-only, нет knowledge system, нет task decomposition, нет quality gates.

### 4.5 Code-Conductor (ryanmac)

**Архитектура:** GitHub-native (Bash/Shell). Агенты claim-ят задачи через Issues, работают в worktrees, создают PR автономно. Auto-detect стека.

**Сильное:** интеграция с GitHub, минимальные зависимости (bash + git), полная автономия.

**Слабое:** bash-based (хрупкость), нет human gates, нет knowledge system, только GitHub.

### 4.6 Ruflo / Claude Flow (ruvnet)

**Архитектура:** 60+ агентов в 8 категориях, 215 MCP tools, 8 AgentDB controllers. Hive Mind с тремя Queen (Strategic, Tactical, Adaptive). 5 протоколов консенсуса (Raft, BFT, Gossip, CRDT, Quorum). 4 swarm-топологии. SQLite persistence (12 таблиц). Context Autopilot.

**Сильное:** широчайший набор агентов, Ecomode (smart model routing), RAG, self-learning.

**Слабое:** complexity overhead (5800+ коммитов), platform lock-in, нет worktree isolation, нет human gates.

### 4.7 Claude Code Agent Teams (Anthropic native)

**Архитектура:** Peer-to-peer. `team_message()` для прямого обмена. Shared task list. Worktree isolation. Experimental (февраль 2026).

**Сильное:** нативная интеграция, peer-to-peer (нет bottleneck координатора), stress-tested (16 агентов → C-компилятор, 100K строк).

**Слабое:** experimental, ~$7.80/задача ($20K за C-компилятор), нет knowledge persistence, нет human gates.

### 4.8 Goosetown (Block/Square)

**Архитектура:** Три фазы: research → build → review. Town Wall (append-only shared log). Skills (markdown). Beads (git-backed). Subagents через `delegate()` для clean context.

**Сильное:** чистая архитектура фаз, Town Wall (элегантная координация), subagent isolation.

**Слабое:** alpha-quality, нет human gates, Skills — ручные (нет auto-extraction).

### 4.9 Oh My Claude Code (OMC)

**Архитектура:** Plugin для Claude Code. 5 режимов: Autopilot, Ultrapilot (3–5x parallel), Swarm, Pipeline, Ecomode (30–50% экономия). 32 агента, 40+ skills.

**Сильное:** адаптивность (5 режимов), Ecomode (Haiku для простых, Opus для сложных), zero learning curve.

**Слабое:** нет worktree isolation, нет human gates, нет knowledge extraction.

### 4.10 OpenCode

**Архитектура:** Go CLI с TUI (Bubble Tea). Client/server. SQLite persistence. LSP integration. 75+ LLM providers. Multi-session support. 95K+ GitHub stars, 2.5M monthly devs.

**Роль в экосистеме:** Runtime, используемый оркестраторами (Overstory, Ralph TUI). Не конкурент bmad-ralph, а потенциальный backend.

### 4.11 Pi (pi-mono, Mario Zechner)

**Архитектура:** TypeScript monorepo: pi-ai → pi-agent-core → pi-coding-agent → pi-tui. Минималистичная философия: 4 tools, <1000 tokens system prompt. Extensions, Skills, Prompt Templates, Themes.

**Роль в экосистеме:** Runtime, используемый Overstory. Радикальный минимализм — антипод Ruflo.

---

## 5. Дополнительные инструменты (расширенный обзор)

### 5.1 Multiclaude (Dan Lorenc)

**Концепция:** «Brownian ratchet» — если CI проходит, PR мержится автоматически. Хаос допустим, пока ratchet двигается вперёд. Режимы: singleplayer (auto-merge) и multiplayer (team review).

**Уникальное:** CI как единственный quality gate. Радикально противоположен bmad-ralph (6 gates vs 1 gate).

### 5.2 ccswarm (nwiizo)

**Архитектура:** Rust-based. Master Claude + специализированные пулы (Frontend, Backend, DevOps, QA). Autonomous orchestration: Master анализирует прогресс и генерирует задачи. Self-reflection engine. `cargo install ccswarm`.

**Уникальное:** Rust (performance), специализация по пулам, self-reflection.

### 5.3 AMUX (andyrewlee / mixpeek)

**Архитектура:** TUI multiplexer для параллельных coding agents. Kanban board в SQLite. UUID-based сессии (survive stop/start). Web dashboard. Headless/API mode для automation. Поддерживает Claude Code, Codex, Gemini, Amp, OpenCode, Droid.

**Уникальное:** kanban в SQLite, headless API, десятки параллельных сессий.

### 5.4 AI Maestro (23blocks)

**Архитектура:** Multi-machine peer mesh. Agent auto-discovery. Persistent notes. Agent-to-agent messaging (AMP protocol). Mobile access. 80+ агентов across multiple machines. Node.js + tmux.

**Уникальное:** multi-machine (не одна машина), agent-to-agent protocol, управление 80+ агентами.

### 5.5 OpenClaw

**Архитектура:** Orchestration layer между человеком и агентами. Business context → precise prompts. 50+ bundled skills. Agents в detached tmux sessions. Claude Code + Codex параллельно.

**Уникальное:** business context management, Claude Code (reasoning) + Codex (bulk work) разделение.

### 5.6 Kilo Code

**Архитектура:** IDE-агент (VS Code, JetBrains). Memory Bank (shared memory). Pipeline: architect → coder → debugger. MCP интеграция. Open-source, 25T+ tokens processed, #1 на OpenRouter.

**Контекст S0ER:** обсуждается в русскоязычном dev-сообществе S0ER (soer.pro) как пример агентного оркестратора в IDE. S0ER (Евгений Сергеев) описывает паттерн: один агент пишет код, другой тестирует, третий оптимизирует, четвёртый деплоит — архитектура Kilo Code.

### 5.7 Ralph TUI (subsy/ralph-tui)

**Архитектура:** Terminal UI orchestrator. Runtime-agnostic (Claude Code, OpenCode, Factory Droid, Gemini CLI). Agent adapters для нормализации интерфейсов. Prompt building → execution → completion detection → repeat. Experimental: параллельные worktrees с AI-powered conflict resolution. Визуализация agent call hierarchy в real-time.

**Примечание:** ДРУГОЙ проект, не связан с bmad-ralph, но совпадение имени и концепции примечательно.

### 5.8 TUICommander (sstraus)

**Архитектура:** Desktop terminal orchestrator. Tauri + SolidJS + Rust. Авто-создание git worktrees. Каждый агент в изолированной копии репо.

---

## 6. Механизмы координации

| Система | Канал связи | Shared State | Git координация | Изоляция |
|---------|-------------|--------------|-----------------|----------|
| Composio | Plugin event bus | State machine | Worktree per agent | Полная |
| Gastown | Beads (git-backed) | Git = data + control plane | Worktree + Seancing | Полная |
| Conductor | Нет (ручной) | Dashboard UI | Worktree per agent | Полная |
| Code-Conductor | GitHub Issues | GitHub state store | Worktree per agent | Полная |
| Ruflo | SQLite (12 таблиц) | LRU + SQLite | Нет worktree | Процесс |
| Overstory | SQLite WAL mail | SQLite typed protocol | Worktree + tmux | Полная |
| Agent Teams | Mailbox (P2P) | Shared task list | Нет | Context window |
| Goosetown | Town Wall (gtwall) | Beads | Subagent isolation | Clean context |
| OMC | Internal task queue | Skill registry | Зависит от режима | Зависит от режима |
| AMUX | Kanban SQLite | SQLite sessions | Worktree per workspace | Полная |
| AI Maestro | AMP protocol | Peer mesh | Нет | Process |
| bmad-ralph | Файловая система | YAML + Markdown | Один рабочий каталог | Последовательность |

**Доминирующий паттерн:** git worktree = стандарт де-факто для изоляции параллельных агентов. 7 из 11 оркестраторов используют его.

---

## 7. Обработка конфликтов

| Система | Merge стратегия | Conflict resolution | Автоматизация |
|---------|----------------|--------------------|----|
| Composio | Branch per agent → PR | CI auto-fix | Полная |
| Gastown | Merge requests | Reassign Polecat | Частичная |
| Conductor | Manual merge через UI | Human review | Ручная |
| Overstory | FIFO merge queue | 4 tiers (auto→AI→AI→human) | 3/4 автоматические |
| Ruflo | Shared workspace | BFT/Raft consensus | Алгоритмическая |
| Multiclaude | Auto-merge if CI passes | CI = ratchet | Полная |
| bmad-ralph | N/A (sequential) | Конфликтов нет by design | N/A |

**Три подхода к конфликтам:**
1. **Предотвращение:** worktree isolation (Composio, Conductor, Overstory) или последовательность (bmad-ralph)
2. **Автоматическое разрешение:** CI feedback loop (Composio), tiered merge (Overstory), Brownian ratchet (Multiclaude)
3. **Алгоритмический консенсус:** distributed protocols (Ruflo — Raft/BFT)

---

## 8. Quality Assurance

| Система | Code Review | Gates | Testing | Human-in-the-loop |
|---------|-------------|-------|---------|----|
| Composio | Auto PR comments | CI pass/fail | CI-driven | PR review |
| Gastown | Witness role | Нет формальных | Нет | Mayor |
| Conductor | Manual diff | Нет | Нет | Центральная |
| Code-Conductor | Нет | Нет | Нет | Нет |
| Ruflo | Reviewer agent | BFT consensus | Tester agent | Нет |
| Overstory | Watchdog | 3-tier watchdog | Нет | Tier 4 escalation |
| Goosetown | Review phase | Phase gates | Нет | Orchestrator |
| OMC | Pipeline step | Нет | Нет | Режим |
| Multiclaude | CI only | CI = единственный gate | CI | Singleplayer: нет |
| **bmad-ralph** | **LLM review + human** | **Per-task G1–G6** | **CI + coverage >80%** | **Feedback injection** |

### Глубина QA bmad-ralph (уникальна в экосистеме)

1. **Per-task human gate:** approve (p) / reject (q) / edit (e) с текстовым feedback → `--append-system-prompt`
2. **LLM review:** отдельная Claude-сессия (review.md: atomicity, file-count bundles, GATE density)
3. **Stuck detection:** `consecutiveNoCommit` → feedback injection
4. **Similarity detection:** Jaccard similarity — предотвращение зацикливания
5. **Budget control:** двухпороговая (80% warn, 100% emergency gate)
6. **Knowledge extraction protocol:** обязательное обновление `.claude/rules/` после code review

---

## 9. Persistence и Knowledge

| Система | Хранилище | Cross-session memory | Knowledge lifecycle |
|---------|-----------|---------------------|----|
| Composio | State machine | Plugin system | Нет |
| Gastown | Git (Beads) | Seancing | Частичный transfer |
| Conductor | Ephemeral | Нет | Нет |
| Ruflo | SQLite (12 таблиц) | LRU + agent_memory | Self-learning (neural) |
| Overstory | SQLite WAL | shared_state table | Instruction overlays |
| Goosetown | Beads + gtwall | Town Wall history | Skills (ручные) |
| OMC | Skill registry | Skills | Skills (ручные) |
| Kilo Code | Memory Bank | Shared memory | Memory Bank |
| **bmad-ralph** | **Filesystem** | **LEARNINGS.md → rules/** | **Полный: extract → distill → inject → scoped rules (142+)** |

**bmad-ralph** — единственная система с **полным knowledge lifecycle:**

```
Code Review → Extraction (из review findings)
  → Distillation (claude -p, бюджет 200 строк)
    → Injection (LEARNINGS.md → промпт)
      → Scoped Rules (.claude/rules/*.md, 142+ паттерна)
```

Ruflo имеет «self-learning memory» (LRU + SQLite patterns), но это не кураторские правила с budget control. Gastown Seancing — transfer, но без дистилляции. Kilo Code Memory Bank — shared state, но без extraction из review.

---

## 10. Стоимость и масштабируемость

| Система | Масштаб | Оценка API-затрат | Оптимизация |
|---------|---------|-------------------|-------------|
| Composio | 30 agents | $50–200/час | Plugin model routing |
| Gastown | 20–30 agents | $100+/час | Seancing |
| Conductor | 5–10 agents | Линейно | Нет |
| Ruflo | 60+ agents | Не публикуется | Ecomode routing |
| Agent Teams | 3–5 | ~$7.80/задача | Нет |
| Multiclaude | 5–15 | CI-gated waste | CI filtering |
| **bmad-ralph** | **1 agent (seq)** | **$5–50/sprint** | **Budget alerts, pricing, MetricsCollector** |

**Скрытые затраты параллелизма:**
- Conflict resolution: O(N²) worst case
- Context duplication: N × base context cost
- Communication: P2P = N×(N-1)/2 пар; hierarchical = N сообщений
- Wasted work: Multiclaude принимает waste как architectural trade-off

bmad-ralph — наиболее экономичная система: один агент = предсказуемые затраты. Двухпороговый budget circuit breaker (80%/100%) — уникальная feature.

---

## 11. Архитектурные паттерны оркестрации

| Паттерн | Throughput | Предсказуемость | Cost | Human control | Системы |
|---------|-----------|-----------------|------|---------------|---------|
| Sequential Pipeline | Низкий | Высокая | Низкий | Максимальный | bmad-ralph, OMC Pipeline |
| Hierarchical | Высокий | Средняя | Средний | Низкий | Composio, Gastown, ccswarm |
| Swarm | Очень высокий | Низкая | Высокий | Минимальный | Ruflo, OMC Swarm |
| Peer-to-Peer | Высокий | Низкая | Высокий | Минимальный | Agent Teams, AI Maestro |
| Phased Parallel | Средний | Средняя | Средний | Средний | Goosetown, Overstory |
| CI-Ratchet | Высокий | Низкая | Средний (waste) | Минимальный | Multiclaude |

---

## 12. Позиционирование bmad-ralph

### 12.1. Архитектурная карта

```
                        Параллельность →
                   1          5         15         30        60+
                   │          │          │          │          │
  Автономность  ┌──┴──────────┴──────────┴──────────┴──────────┤
       ↑        │                                    Code-     │
  Полная        │  Multiclaude    OMC               Conductor  Ruflo
  автономность  │  (CI ratchet) (Autopilot)                    │
                │                                              │
  Supervised    │ bmad-ralph    Goosetown     Composio         │
  (gates)       │ (per-task)    (phases)      (CI + PR)        │
                │                                              │
  Manual        │              Conductor                       │
  (human)       │               (diffs)         Gastown        │
                │                              (Mayor)         │
                └──────────────────────────────────────────────┘
```

### 12.2. Уникальные дифференциаторы bmad-ralph

1. **Knowledge Lifecycle** — extract→distill→inject→scoped rules. 142+ паттерна из 45 code reviews. Ни одна другая система не имеет полного цикла.

2. **Per-task Human Gates (G1–G6)** — approve/reject/modify с feedback injection. Единственный инструмент с 6-уровневой системой.

3. **Cost Observability** — MetricsCollector, pricing tables, budget alerts (80%/100%), per-session token tracking. Единственный с budget circuit breaker.

4. **BMad Method Integration** — роли (PO, Architect, Dev), epics/stories/tasks, sprint tracking. Ни одна другая система не интегрирована с SDLC framework.

5. **Sequential Pipeline Simplicity** — zero merge conflicts, predictable token spend, debuggable trace, no coordination overhead.

6. **Structured Prompt Engineering** — двухэтапная template assembly (text/template + strings.Replace) с защитой от template injection. 3 direct deps.

### 12.3. Что bmad-ralph НЕ делает (и кто делает)

| Возможность | Лучшие системы | bmad-ralph |
|-------------|----------------|------------|
| Параллельные агенты | Composio (30), Ruflo (60+) | 1 (sequential); v2: parallel plan sessions |
| Runtime-agnostic | Overstory (7+ runtime) | Claude Code only |
| Swarm topologies | Ruflo (4 топологии) | N/A |
| CI auto-fix | Composio, Multiclaude | Нет (manual) |
| Multi-machine | AI Maestro (80+ agents) | Одна машина |
| Ecomode routing | OMC, Ruflo | Одна модель |

### 12.4. Сценарии применимости

| Сценарий | Лучший выбор | Почему |
|----------|-------------|--------|
| 50 issues за ночь | Composio, Code-Conductor | Параллелизм |
| Исследовательский прототип | Gastown, Agent Teams | Parallel exploration |
| **Долгосрочный проект с quality** | **bmad-ralph** | Knowledge lifecycle + gates + cost control |
| **Solo dev, ограниченный бюджет** | **bmad-ralph** | Один агент = предсказуемые затраты |
| **Strict code review culture** | **bmad-ralph** | Human feedback injection + 142+ паттерна |
| Quick parallel refactoring | Conductor, OMC Ultrapilot | UI + параллелизм |
| Enterprise compliance | Ruflo (audit), Overstory (watchdog) | Enterprise features |
| Runtime diversity | Overstory, Ralph TUI | Multi-runtime adapters |

---

## 13. Рекомендации — что заимствовать

### 13.1. Высокий приоритет

| Идея | Источник | Сложность | Ценность |
|------|----------|-----------|----------|
| **Git worktree isolation** | Composio, Agent Teams, Conductor | Средняя | Высокая |
| **Phased parallel execution** | Goosetown (research→build→review) | Высокая | Высокая |
| **CI failure injection** | Composio | Низкая | Высокая |

### 13.2. Средний приоритет

| Идея | Источник | Сложность | Ценность |
|------|----------|-----------|----------|
| **Town Wall (append-only log)** | Goosetown | Низкая | Средняя |
| **Ecomode (model routing)** | OMC, Ruflo | Средняя | Средняя |
| **Crash recovery через Beads** | Gastown | Средняя | Средняя |
| **Tiered watchdog** | Overstory | Высокая | Средняя |

### 13.3. Низкий приоритет

| Идея | Источник | Сложность | Ценность |
|------|----------|-----------|----------|
| **Runtime-agnostic interface** | Overstory | Высокая | Низкая |
| **Dashboard/TUI** | Conductor, AMUX | Средняя | Низкая |
| **Agent-to-agent messaging** | AI Maestro (AMP) | Высокая | Низкая |

### 13.4. Антипаттерны — чего НЕ заимствовать

1. **60+ агентов (Ruflo):** complexity overhead, compounding errors. Google Research показывает: multi-agent degrades на последовательных задачах.
2. **Полная автономия без gates (Code-Conductor, Gastown):** compounding error rate = техдолг.
3. **Vibecoding (Gastown):** 75k строк за 17 дней без тестов. bmad-ralph: >80% coverage, 142+ patterns.
4. **CI-ratchet без review (Multiclaude):** wasted work как architectural trade-off — неприемлемо для production quality.
5. **Platform lock-in (Ruflo):** 215 MCP tools, 8 controllers — monolithic. bmad-ralph: 3 зависимости.

---

## 14. Тренды 2026

1. **Конвергенция:** fleet orchestrators добавляют quality gates (Composio CI), sequential pipelines добавляют параллелизм (bmad-ralph v2 wave execution). Различия между классами размываются.

2. **Runtime-agnostic:** Overstory формализовал `AgentRuntime` interface. Привязка к одному runtime становится liability.

3. **Knowledge management как differentiator:** из 19 систем только bmad-ralph имеет полный knowledge lifecycle. По мере роста проектов это станет ключевым преимуществом.

4. **Стоимость как ограничитель:** $100+/час (Gastown), непредсказуемые затраты при 60 агентах (Ruflo). Budget control — critical feature.

5. **Git worktree как стандарт:** 7+ из 11 оркестраторов используют worktrees. Это де-факто стандарт изоляции.

---

## 15. Заключение

Спектр инструментов — от ультра-простых (Conductor: запусти CLI в worktrees) до ультра-сложных (Ruflo: 60 агентов, BFT consensus, 12 SQLite таблиц). bmad-ralph занимает уникальную позицию:

- **Не fleet orchestrator** — один агент, последовательно
- **Не примитивный runner** — knowledge lifecycle, human gates, cost observability, BMad Method
- **Архитектурно зрелый** — 142+ паттерна из 45 code reviews, >80% coverage, строгий dependency graph

**Стратегический вектор:** эволюция в phased parallel orchestrator (модель Goosetown) — сохранить sequential phase gates и knowledge lifecycle, добавить параллелизм внутри фаз через git worktree isolation. Двухфазная архитектура plan/ уже движется в этом направлении.

Фундаментальная ценность ralph — не в скорости, а в **кумулятивном эффекте**: 142+ правил делают каждую следующую сессию лучше предыдущей. Это не масштабируется через параллелизм агентов — это масштабируется через время.

---

## Источники

### Fleet Orchestrators
- [ComposioHQ Agent Orchestrator — GitHub](https://github.com/ComposioHQ/agent-orchestrator)
- [Open-Sourcing Agent Orchestrator — pkarnal.com](https://pkarnal.com/blog/open-sourcing-agent-orchestrator)
- [Gastown — GitHub](https://github.com/steveyegge/gastown)
- [Welcome to Gas Town — Steve Yegge](https://steve-yegge.medium.com/welcome-to-gas-town-4f25ee16dd04)
- [Gas Town's Agent Patterns — Maggie Appleton](https://maggieappleton.com/gastown)
- [Conductor — conductor.build](https://www.conductor.build/)
- [Code-Conductor — GitHub](https://github.com/ryanmac/code-conductor)
- [Ruflo (Claude Flow) — GitHub](https://github.com/ruvnet/ruflo)
- [Multiclaude — GitHub](https://github.com/dlorenc/multiclaude)
- [Intro to Multiclaude — Dan Lorenc](https://dlorenc.medium.com/a-gentle-introduction-to-multiclaude-36491514ba89)
- [ccswarm — GitHub](https://github.com/nwiizo/ccswarm)

### Runtime-Agnostic Orchestrators
- [Overstory — GitHub](https://github.com/jayminwest/overstory)
- [Ralph TUI — ralph-tui.com](https://ralph-tui.com/)
- [Ralph TUI — GitHub](https://github.com/subsy/ralph-tui)

### Native Multi-Agent
- [Claude Code Agent Teams — docs](https://code.claude.com/docs/en/agent-teams)
- [Goosetown — GitHub](https://github.com/block/goosetown)
- [Gas Town Explained: Goosetown — Block](https://block.github.io/goose/blog/2026/02/19/gastown-explained-goosetown/)
- [Oh My Claude Code — GitHub](https://github.com/Yeachan-Heo/oh-my-claudecode)

### Meta-Orchestrators & Dashboards
- [AMUX — GitHub](https://github.com/andyrewlee/amux)
- [AMUX (mixpeek) — GitHub](https://github.com/mixpeek/amux)
- [AI Maestro — GitHub](https://github.com/23blocks-OS/ai-maestro)
- [OpenClaw — Guide](https://github.com/affaan-m/everything-claude-code/blob/main/the-openclaw-guide.md)
- [Kilo Code — GitHub](https://github.com/Kilo-Org/kilocode)
- [TUICommander — GitHub](https://github.com/sstraus/tuicommander)

### Agent Runtimes
- [OpenCode — GitHub](https://github.com/opencode-ai/opencode)
- [OpenCode vs Claude Code — DataCamp](https://www.datacamp.com/blog/opencode-vs-claude-code)
- [Pi (pi-mono) — GitHub](https://github.com/badlogic/pi-mono)
- [Pi Coding Agent — mariozechner.at](https://mariozechner.at/posts/2025-11-30-pi-coding-agent/)

### Overviews & Analysis
- [Conductors to Orchestrators — O'Reilly / Addy Osmani](https://www.oreilly.com/radar/conductors-to-orchestrators-the-future-of-agentic-coding/)
- [Awesome Agent Orchestrators — GitHub](https://github.com/andyrewlee/awesome-agent-orchestrators)
- [Multi-agent orchestration for Claude Code in 2026 — Shipyard](https://shipyard.build/blog/claude-code-multi-agent/)
- [Two Kinds of Multi-Agent — paddo.dev](https://paddo.dev/blog/gastown-two-kinds-of-multi-agent/)
- [Claude Code's Hidden Multi-Agent System — paddo.dev](https://paddo.dev/blog/claude-code-hidden-swarm/)

### S0ER & Russian Dev Community
- [S0ER — Telegram](https://t.me/s/softwareengineervlog)
- [soer.pro](https://soer.pro/)
- [Kilo Code — агентное программирование — Tweekly](https://tweekly.ru/idea/kilo-code-agentnoe-programmirovanie-dlya-vseh-8m/)
- [Вайбкодим с Kilo Code — Habr](https://habr.com/ru/articles/977660/)
