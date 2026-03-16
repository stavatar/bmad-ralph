# Мультиагентные оркестраторы: обработка stuck agents и cascading failures

> Дата: 2026-03-15 | Тип: research | Источник: WebSearch + final-architecture-analysis-2026-03.md

---

## Контекст

Исследование посвящено конкретному вопросу: **как мультиагентные оркестраторы обнаруживают и обрабатывают зависшие (stuck) агенты и каскадные сбои?** Анализ 6 систем, каждая с уникальным подходом к fault tolerance.

---

## 1. Goosetown (Block/Square) — Phased Pipeline + Beads + Witness

**GitHub**: [block/goosetown](https://github.com/block/goosetown), [steveyegge/gastown](https://github.com/steveyegge/gastown)
**Блог**: [Gas Town Explained](https://block.github.io/goose/blog/2026/02/19/gastown-explained-goosetown/)

### Архитектура

Goosetown разбивает задачу на 3 фазы: **research -> build -> review**. Главный агент (Orchestrator) создает задачи и распределяет их между параллельными делегатами (5-15 агентов). Каждый делегат работает в своем subagent-контексте.

### Как оркестратор узнает что агент stuck?

**Многоуровневая система мониторинга (graduated intelligence):**

1. **Deacon** (daemon beacon) — фоновый процесс, запускающий непрерывные Patrol-циклы. Проверяет активность воркеров, мониторит health системы, инициирует recovery при неответе агента.
2. **Witness** — AI-агент (не скрипт), который принимает решения о других агентах. Читает недавний вывод воркера, понимает контекст и решает: "ещё думает", "действительно stuck" или "нужна помощь". Witness также проверяет Deacon — не завис ли сам наблюдатель.
3. **Dog plugin** — watchdog, проверяющий Deacon каждые 5 минут. Цепочка подотчётности: Dog -> Deacon -> Workers.
4. **Problems View** (`gt feed --problems`) — агрегированное представление, группирующее агентов по health state. Оператор видит, кто stuck, и может вмешаться.

### Что делает при failure?

- **Beads** (git-based issue tracker) — отслеживают прогресс задач. Если сессия падает, следующий агент **подхватывает bead** и продолжает с того места, где предыдущий остановился. Работа переживает crash.
- **Handoff** (`/handoff`) — обновление сессии агента. Когда контекст заполнен или агент нуждается в свежем старте, handoff переносит рабочее состояние в новую сессию.
- **Intervention keys** — из problems view оператор может:
  - **nudge** — подтолкнуть выбранного агента
  - **handoff** — принудительно обновить контекст
- **Town Wall (gtwall)** — append-only лог, куда каждый делегат пишет что делает и что нашёл. Даёт observability для диагностики.

### Итого: Goosetown

| Аспект | Механизм |
|--------|---------|
| Обнаружение stuck | Deacon patrol + Witness AI-оценка + Dog watchdog |
| Timeout | Конфигурируемые пороги в agent config |
| Реакция на stuck | Nudge, handoff, переназначение bead другому агенту |
| Crash recovery | Beads (git-based), следующий агент подхватывает |
| Cascading failure | Фазовая изоляция (build failure не блокирует research) |
| Human intervention | Problems view с intervention keys |

---

## 2. Claude Code Agent Teams (Anthropic) — Peer-to-Peer + Leader Coordination

**Документация**: [Agent Teams Docs](https://code.claude.com/docs/en/agent-teams)
**Блог**: [Claude Code's Hidden Multi-Agent System](https://paddo.dev/blog/claude-code-hidden-swarm/)

### Архитектура

Один team lead координирует работу, teammates работают независимо в изолированных контекстных окнах (1M токенов каждый). Коммуникация через mailbox-систему: teammate -> leader -> teammate, с расширением до полного peer-to-peer.

### Как оркестратор узнает что агент stuck?

**Ограниченные механизмы (экспериментальная фича):**

1. **TeammateIdle callback** — срабатывает когда teammate собирается перейти в idle. Но idle-уведомления **ненадёжны**: непонятно, агент ещё работает, закончил но не отчитался, или реально остановился.
2. **TaskCompleted callback** — когда задача помечается завершённой.
3. **Нет explicit timeout** — система полагается на idle detection, но idle status имеет задержку, из-за чего lead считает активных агентов idle.

### Известные проблемы (из GitHub issues)

- **Context compaction потеря команды**: когда контекстное окно lead-а заполняется и сжимается, lead **полностью теряет осведомлённость о команде** — не может отправлять сообщения, координировать задачи или даже подтвердить существование команды. Команда "исчезает" mid-session.
- **Задачи "in progress" навсегда**: без explicit timeout задачи могут застрять бессрочно.
- **Нет force-kill**: когда teammate зависает, нет механизма принудительного завершения.

### Что делает при failure?

- **Delegate mode** — ограничение: каждому teammate даются explicit file boundaries в spawn prompt, что уменьшает вероятность конфликтов.
- **Best practice: explicit boundaries** — давать каждому агенту чёткие файловые границы при spawn.
- **Нет автоматического recovery** — если teammate завис, manual intervention.

### Итого: Agent Teams

| Аспект | Механизм |
|--------|---------|
| Обнаружение stuck | TeammateIdle callback (ненадёжный) |
| Timeout | Нет explicit timeout |
| Реакция на stuck | Manual intervention, нет auto-recovery |
| Crash recovery | Нет (teammate пропадает) |
| Cascading failure | Context compaction теряет всю команду |
| Human intervention | Необходимо для любого recovery |

**Вывод**: Agent Teams — экспериментальная фича, **наименее зрелая** из 6 систем по fault tolerance. Основной риск — cascading failure через context compaction lead-а.

---

## 3. Agent Farm (Dicklesworthstone) — Lock-Based + Heartbeat + Auto-Recovery

**GitHub**: [Dicklesworthstone/claude_code_agent_farm](https://github.com/Dicklesworthstone/claude_code_agent_farm)

### Архитектура

Python-оркестрация 20+ параллельных Claude Code агентов в tmux-сессиях. Lock-based координация (file locks для предотвращения конфликтов). Специализация: automated bug fixing, best-practices sweeps.

### Как оркестратор узнает что агент stuck?

**Heartbeat + Adaptive Idle Timeout:**

1. **Heartbeat tracking** — мониторинг-дашборд отображает колонку "Heartbeat" для каждого агента. Отслеживает активность в реальном времени.
2. **`--idle-timeout SECONDS`** (default: 60) — если агент неактивен N секунд, помечается как idle. **Adaptive idle timeout** — порог адаптируется на основе паттернов работы (долгая компиляция vs реальный stuck).
3. **`--check-interval SECONDS`** (default: 10) — частота health check.
4. **Context warnings** — предупреждения о заполнении контекста агента.
5. **tmux pane titles** — обновляются в реальном времени, показывая состояние агента.

### Что делает при failure?

- **`--auto-restart`** — автоматический перезапуск зависших агентов. Auto-Recovery перезапускает агентов когда нужно с адаптивным idle timeout.
- **Force-kill** — graceful shutdown с force-kill при двойном Ctrl+C в течение 3 секунд.
- **Lock-based coordination** — структура координации:
  - Active work registry — кто что делает
  - Completed work logs — что завершено
  - Agent locks — файловые блокировки
  - Planned work queues — очередь работ
- **Real-time tmux monitoring** — визуальный контроль всех агентов.

### Итого: Agent Farm

| Аспект | Механизм |
|--------|---------|
| Обнаружение stuck | Heartbeat + adaptive idle timeout (60s default) |
| Timeout | `--idle-timeout`, `--check-interval` (10s) |
| Реакция на stuck | Auto-restart, force-kill |
| Crash recovery | Lock registry позволяет перехватить работу |
| Cascading failure | File locks предотвращают конфликты |
| Human intervention | tmux monitoring dashboard |

---

## 4. Composio Agent Orchestrator — State Machine + CI Injection + Inactivity Notifications

**GitHub**: [ComposioHQ/agent-orchestrator](https://github.com/ComposioHQ/agent-orchestrator)
**Блог**: [Open-Sourcing Agent Orchestrator](https://pkarnal.com/blog/open-sourcing-agent-orchestrator)

### Архитектура

TypeScript, 40K LOC, 17 плагинов. 30 агентов / 40 worktrees. Каждый агент — собственный git worktree, ветка и PR. Structured state machine из 7 состояний:
```
Created -> Spawning -> Working -> [CI Check] -> Review -> Merge -> Done
                        ^          |              |
                        |     CI Failed           |
                        |    (injection)    Changes Requested
                        +-------------------------+
```

### Как оркестратор узнает что агент stuck?

**State Machine + Inactivity Detection:**

1. **State machine transitions** — каждый агент в одном из 7 состояний. Если агент "Working" слишком долго — аномалия.
2. **Inactivity threshold** — агенты автоматически отправляют "stuck" notifications после превышения порога неактивности.
3. **CI event monitoring** — GitHub CI events перехватываются оркестратором в реальном времени.
4. **`ao doctor`** — диагностика: PATH, бинарники, tmux health, GitHub CLI health, stale temp files.

### Что делает при failure?

- **CI Failure Injection** — ключевая инновация:
  1. Перехватывает GitHub CI event
  2. Failure log инжектируется в сессию агента
  3. Агент читает CI-логи, диагностирует проблему
  4. Агент пушит fix
  5. CI перезапускается
  6. Цикл повторяется до успеха или исчерпания retry count
  - Результат: 41 CI failure across 9 branches — все 41 self-corrected. CI success rate: 84.6%.
- **Correction Loops** — при tool call failure (500, 404, timeout) state machine переходит в recovery branch, не крашится. Structured error handling вместо перезапуска с начала.
- **Resume-on-Failure** — state machine позволяет продолжить с точки сбоя.
- **Review comment routing** — review comments направляются к правильному агенту с контекстом.
- **4 Kanban lanes** (Working, Pending, Review, Merge) — визуальный мониторинг на dashboard.
- **Notification plugins** — desktop, Slack, webhook.

### Итого: Composio

| Аспект | Механизм |
|--------|---------|
| Обнаружение stuck | Inactivity threshold + state machine anomaly |
| Timeout | Inactivity notification после порога |
| Реакция на stuck | Correction loops, resume-on-failure |
| Crash recovery | State machine resume, worktree сохраняется |
| Cascading failure | Worktree изоляция, per-agent state machine |
| Human intervention | Dashboard (4 lanes), Slack/webhook notifications |

---

## 5. Ruflo (ruvnet) — Consensus Protocols + Swarm Fault Tolerance

**GitHub**: [ruvnet/ruflo](https://github.com/ruvnet/ruflo)
**Wiki**: [Ruflo Wiki](https://github.com/ruvnet/ruflo/wiki)

### Архитектура

TypeScript, 60+ специализированных агентов в координированных swarms. 4 топологии (hierarchical, mesh, ring, star). 215 MCP tools. Self-learning memory (SQLite `.swarm/memory.db`). 5800+ коммитов, v3.5.0.

### Как оркестратор узнает что агент stuck?

**Consensus-Based Fault Detection:**

1. **Byzantine Fault Tolerance (BFT)** — защита от "вредоносных" или сбойных агентов. Fault tolerance: f < n/3. Если агент отвечает некорректно или не отвечает вовсе, BFT-протокол определяет его как faulty.
2. **Raft consensus** — Leader поддерживает авторитетный статус. Fault tolerance: f < n/2. Leader обнаруживает отсутствие heartbeat от follower-агентов.
3. **Gossip protocol** — eventual consistency. Информация о состоянии агентов распространяется через gossip (каждый агент периодически сообщает о себе соседям).
4. **CRDT** — для collaborative editing, conflict-free data structures.
5. **Специализированные координаторы** (7 агентов): byzantine-coordinator, raft-manager, gossip-coordinator.

### Что делает при failure?

- **Dynamic Agent Architecture (DAA)** — самоорганизующиеся агенты с fault tolerance. При обнаружении сбойного агента:
  - Raft: Leader переназначает задачу healthy follower
  - Byzantine: агент исключается из consensus group, задача переназначается
  - Gossip: информация о failure распространяется по сети, агенты адаптируются
- **Self-learning memory** — LRU-кеш в SQLite. Запоминает failure patterns для будущего предотвращения.
- **Hook timeout** — default 5000ms (увеличен до 10000ms в issue #1060), предотвращает зависание hooks.

### Критическая оценка

Ruflo заявляет enterprise-grade fault tolerance, но:
- Нет публичных данных о реальных deployment с 60+ агентами
- Byzantine consensus имеет смысл для untrusted environments; для coding agents (все агенты — Claude Code) это overengineering
- Документация описывает возможности, но мало конкретных деталей реализации

### Итого: Ruflo

| Аспект | Механизм |
|--------|---------|
| Обнаружение stuck | Raft heartbeat, BFT voting, Gossip protocol |
| Timeout | Hook timeout (5-10s), consensus timeout |
| Реакция на stuck | Переназначение через Leader (Raft), исключение (BFT) |
| Crash recovery | SQLite memory persistence, DAA self-organization |
| Cascading failure | Consensus isolates faulty agents |
| Human intervention | Minimal (designed for autonomous operation) |

---

## 6. Claude Squad (smtg-ai) — TUI Session Manager + Worktree Isolation

**GitHub**: [smtg-ai/claude-squad](https://github.com/smtg-ai/claude-squad)

### Архитектура

Go-based TUI-менеджер параллельных AI терминальных сессий. Каждый агент — отдельный tmux pane с изолированным git worktree. Поддерживает Claude Code, Aider, Codex CLI, OpenCode, Amp. **Не оркестратор задач**, а session manager.

### Как оркестратор узнает что агент stuck?

**Ограниченные встроенные механизмы:**

1. **Visual monitoring** — TUI показывает статус каждой сессии в реальном времени.
2. **Status tracking** — running, waiting, idle состояния видны в интерфейсе.
3. **Auto-diff** — показывает изменения, сделанные агентом в worktree.
4. **Нет automatic stuck detection** — это open feature gap. Из issues: "The system should somehow monitor agent status so that agents that are stuck get unstuck, and agents that are complete can have their managers auto-notified."

### Что делает при failure?

- **Worktree isolation** — каждая сессия в отдельном worktree + ветке. Failure одного агента **не затрагивает** другие.
- **Manual intervention** — оператор через TUI может:
  - Переключиться на проблемную сессию
  - Увидеть текущий вывод
  - Принять или отвергнуть изменения
- **Нет auto-restart** — если сессия упала, нужно перезапустить вручную.
- **Worktree hooks** (feature request) — post-creation hooks для environment setup (deps, env files, port isolation).

### Известные проблемы

- **Missing deps в worktree** — node_modules, .venv, target/ отсутствуют в новом worktree (не tracked git). Нужна переустановка.
- **Port conflicts** — две сессии на одном порту.
- **Нет automatic recovery** — pure manual management.

### Итого: Claude Squad

| Аспект | Механизм |
|--------|---------|
| Обнаружение stuck | Visual (TUI), нет automatic detection |
| Timeout | Нет |
| Реакция на stuck | Manual intervention через TUI |
| Crash recovery | Worktree сохраняется, сессию надо перезапустить |
| Cascading failure | Worktree isolation предотвращает распространение |
| Human intervention | Основной и единственный механизм |

---

## Сводная матрица

| Механизм | Goosetown | Agent Teams | Agent Farm | Composio | Ruflo | Claude Squad |
|----------|-----------|-------------|------------|----------|-------|-------------|
| **Stuck detection** | Witness AI + Deacon patrol | TeammateIdle (ненадёжный) | Heartbeat + adaptive idle | Inactivity threshold | Raft heartbeat + BFT | Нет (visual) |
| **Timeout** | Config per-agent | Нет | 60s adaptive | Inactivity порог | Hook 5-10s | Нет |
| **Auto-restart** | Handoff | Нет | `--auto-restart` | Resume-on-failure | DAA self-org | Нет |
| **Kill** | Nudge/handoff | Нет force-kill | Force-kill (double Ctrl+C) | State machine reset | BFT exclusion | Manual |
| **Task reassign** | Bead pickup | Нет | Lock registry | CI injection retry | Leader reassign | Нет |
| **Cascading isolation** | Phase isolation | Нет (context compaction risk) | File locks | Worktree + state machine | Consensus isolation | Worktree |
| **Зрелость** | Beta (активная разработка) | Experimental | Production-ready | Beta | v3.5 (claims enterprise) | Production |

---

## Общие паттерны обработки stuck agents

Из анализа 6 систем + industry best practices выделяются 5 основных паттернов:

### Паттерн 1: Heartbeat / Health Check

**Кто использует**: Agent Farm, Ruflo (Raft), Goosetown (Deacon)

Агент периодически сигнализирует о жизнеспособности. Оркестратор проверяет с фиксированным интервалом (Agent Farm: 10s). При отсутствии heartbeat > threshold агент помечается как stuck.

**Плюсы**: простой, надёжный, низкий overhead.
**Минусы**: не различает "агент думает" от "агент завис" (ложные срабатывания при длинных операциях).

### Паттерн 2: Structured Output / State Machine

**Кто использует**: Composio (7 состояний), Goosetown (Beads status)

Агент явно сообщает о переходах между состояниями. Если агент в состоянии "Working" дольше ожидаемого — аномалия.

**Плюсы**: семантически богаче heartbeat, позволяет resume-on-failure.
**Минусы**: требует дисциплины от агента (structured output), не работает если агент завис до отправки статуса.

### Паттерн 3: AI-Based Assessment (Witness)

**Кто использует**: Goosetown (Witness)

Отдельный AI-агент анализирует вывод воркера и принимает решение: "думает", "stuck" или "нужна помощь". Graduated intelligence: Dog -> Deacon -> Witness -> Workers.

**Плюсы**: умнее binary heartbeat, может понимать контекст.
**Минусы**: дополнительные LLM-вызовы ($), сам Witness может застрять (нужен Dog).

### Паттерн 4: Consensus-Based Detection

**Кто использует**: Ruflo (Byzantine, Raft, Gossip)

Группа агентов голосует о состоянии коллег. Если N из M считают агента неотвечающим — он faulty.

**Плюсы**: устойчив к split-brain, формально доказуемые гарантии.
**Минусы**: overhead на consensus протокол, overengineering для coding agents.

### Паттерн 5: Timeout + Kill + Retry

**Кто использует**: Agent Farm, Composio (CI retry), industry standard

Простейший паттерн: deadline на операцию (30-60s для LLM calls). При превышении — kill процесса и retry. Exponential backoff для transient failures.

**Плюсы**: детерминированный, простой в реализации.
**Минусы**: потеря прогресса при kill (если нет checkpointing).

---

## Каскадные сбои: как предотвращают

### Изоляция через worktrees

**Composio, Claude Squad, Goosetown** — каждый агент в своём worktree. Failure одного не затрагивает файлы другого. Самый надёжный механизм — git-уровневая изоляция.

### Circuit Breaker

**Industry pattern** (Augment Code, GitHub Blog) — мониторинг failed requests per agent. После N consecutive failures circuit breaker "срабатывает" и изолирует агента. Предотвращает "retry storm" — когда все агенты одновременно retry на упавший сервис.

### Фазовая изоляция

**Goosetown, Composio** — failure в одной фазе (build) не распространяется на другие (research уже завершён). State machine гарантирует, что completed фазы не откатываются.

### Bead / Checkpoint Recovery

**Goosetown (Beads), Composio (state machine), LangGraph (checkpointing)** — состояние сохраняется на каждом шаге. При crash — resume с последнего checkpoint, не с начала.

---

## Релевантность для bmad-ralph

bmad-ralph — sequential pipeline (1 агент), поэтому проблема stuck agents проще:

| Проблема массовых оркестраторов | Релевантность для bmad-ralph |
|-------------------------------|------------------------------|
| Agent-to-agent conflicts | Нет (1 агент) |
| Consensus protocol | Нет |
| Worktree isolation | Нет (одна ветка) |
| Stuck single agent | **Да** — Claude Code может зависнуть mid-session |
| Cascading failure | **Частично** — failure execute блокирует review |
| Session crash recovery | **Да** — `ralph run` может прерваться |

### Применимые паттерны

1. **Timeout + Kill + Retry** (Паттерн 5) — уже частично реализован через `maxTurns` и `session` timeout. Можно усилить: explicit wall-clock timeout на session.
2. **State Machine / Checkpointing** (Паттерн 2) — sprint-tasks.md уже играет роль state machine (open/done/error статусы). Resume-on-failure через перезапуск `ralph run`.
3. **Heartbeat** (Паттерн 1) — не актуален для single-agent (мы и так ждём session завершения).
4. **CI Failure Injection** (Composio) — потенциально полезен: автоматически инжектировать CI failure в feedback для следующего execute-цикла.
5. **Adaptive timeout** (Agent Farm) — порог timeout адаптируется к сложности задачи. Для ralph: больше turns для сложных задач.

---

## Источники

- [Gas Town Explained — Block/Goose Blog](https://block.github.io/goose/blog/2026/02/19/gastown-explained-goosetown/)
- [block/goosetown — GitHub](https://github.com/block/goosetown)
- [steveyegge/gastown — GitHub](https://github.com/steveyegge/gastown)
- [gastown glossary](https://github.com/steveyegge/gastown/blob/main/docs/glossary.md)
- [Agent Teams Docs — Anthropic](https://code.claude.com/docs/en/agent-teams)
- [Claude Code's Hidden Multi-Agent System — paddo.dev](https://paddo.dev/blog/claude-code-hidden-swarm/)
- [Agent Teams Best Practices — claudefa.st](https://claudefa.st/blog/guide/agents/agent-teams-best-practices)
- [Agent Teams idle status bug — #24246](https://github.com/anthropics/claude-code/issues/24246)
- [Agent team lost on compaction — #23620](https://github.com/anthropics/claude-code/issues/23620)
- [Dicklesworthstone/claude_code_agent_farm — GitHub](https://github.com/Dicklesworthstone/claude_code_agent_farm)
- [ComposioHQ/agent-orchestrator — GitHub](https://github.com/ComposioHQ/agent-orchestrator)
- [Open-Sourcing Agent Orchestrator — pkarnal.com](https://pkarnal.com/blog/open-sourcing-agent-orchestrator)
- [Composio: The Self-Improving AI System](https://composio.dev/blog/the-self-improving-ai-system-that-built-itself)
- [ruvnet/ruflo — GitHub](https://github.com/ruvnet/ruflo)
- [Ruflo Wiki](https://github.com/ruvnet/ruflo/wiki)
- [Ruflo v3.5.0 Release](https://github.com/ruvnet/ruflo/issues/1240)
- [smtg-ai/claude-squad — GitHub](https://github.com/smtg-ai/claude-squad)
- [Why Multi-Agent LLM Systems Fail — Augment Code](https://www.augmentcode.com/guides/why-multi-agent-llm-systems-fail-and-how-to-fix-them)
- [Multi-Agent Workflows Often Fail — GitHub Blog](https://github.blog/ai-and-ml/generative-ai/multi-agent-workflows-often-fail-heres-how-to-engineer-ones-that-dont/)
- [Multi-Agent System Reliability — getmaxim.ai](https://www.getmaxim.ai/articles/multi-agent-system-reliability-failure-patterns-root-causes-and-production-validation-strategies/)
- [GasTown and the Two Kinds of Multi-Agent — paddo.dev](https://paddo.dev/blog/gastown-two-kinds-of-multi-agent/)
- [A Day in Gas Town — DoltHub](https://www.dolthub.com/blog/2026-01-15-a-day-in-gas-town/)
