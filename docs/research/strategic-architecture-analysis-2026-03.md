# Стратегический архитектурный анализ bmad-ralph

_Дата: 2026-03-10. На основе сравнительного исследования 19 оркестраторов._

---

## 1. Архитектурная идентичность

### 1.1 РЕАЛЬНЫЕ уникальные преимущества

**1. Knowledge lifecycle (Extract -> Distill -> Inject) — уникален, но с оговорками.**

Из 19 систем bmad-ralph единственная, у которой полный цикл: review findings -> LEARNINGS.md -> distillation (бюджет 200 строк) -> injection в промпт следующей сессии. Ruflo имеет "self-learning memory" (LRU + SQLite), но это автоматическая кластеризация без кураторского контроля. Gastown Seancing — transfer контекста между сессиями, но без дистилляции. Kilo Code Memory Bank — shared state, но без extraction из review.

Честная оценка ценности: knowledge lifecycle работает ТОЛЬКО при длительном использовании на одном проекте. На коротком спринте (1-3 дня) — это overhead без отдачи. 142 правила в `.claude/rules/` — артефакт dev-процесса самого bmad-ralph, НЕ автоматически генерируемые правила для пользователей.

**2. Per-task human gates (G1-G6) с feedback injection — действительно уникальны.**

Ни одна из 19 систем не имеет 6-уровневой системы ворот с approve/reject/edit и инъекцией текстового feedback через `--append-system-prompt`. Composio имеет PR review, Overstory — Tier 4 escalation, Goosetown — orchestrator review — но это всё грубее. bmad-ralph позволяет человеку корректировать каждую задачу на лету, что критично для production-quality кода.

**3. Budget circuit breaker — уникален.**

Двухпороговый (80% warn / 100% emergency) с MetricsCollector, per-session token tracking и pricing tables. Из 19 систем только OMC имеет Ecomode (smart routing), но это оптимизация, не контроль бюджета. Gastown тратит $100+/час без видимости. Agent Teams — $7.80/задача без мониторинга.

**4. Stuck detection (consecutiveNoCommit + Jaccard similarity) — редкая фича.**

Jaccard similarity на скользящем окне предотвращает зацикливание. Из 19 систем аналог есть только у Ruflo (self-reflection engine) и ccswarm (self-reflection). Но те делают это на уровне стратегии, bmad-ralph — на уровне тактики (per-session).

### 1.2 Преимущества, которые ПРЕУВЕЛИЧЕНЫ

**1. "Полный knowledge lifecycle с 142+ scoped rules" — преувеличение.**

Утилита генерирует LEARNINGS.md через extraction + distillation. 142 правила в `.claude/rules/` — результат ручного code review РАЗРАБОТЧИКАМИ самого bmad-ralph, а не автоматической генерации утилитой. Утилита не создает scoped rules для пользователей. Честное описание: "knowledge extraction и injection через LEARNINGS.md с автоматической дистилляцией".

**2. "Архитектурно зрелый — 142+ паттернов" — относится к процессу, не к продукту.**

Паттерны описывают как писать код bmad-ralph, не как bmad-ralph помогает пользователям. Это показатель дисциплины разработки, не feature для конечного пользователя.

**3. "BMad Method Integration" — нишевая привязка.**

Роли (PO, Architect, Dev), epics/stories/tasks — это workflow самого проекта, захардкоженный в промпты. Пользователь с другой методологией (Kanban, Shape Up, ad-hoc) получает меньше ценности. Из 19 конкурентов ни один не привязан к конкретному SDLC-фреймворку — и это скорее их преимущество в гибкости.

**4. "Sequential pipeline simplicity — zero merge conflicts" — ограничение, упакованное как преимущество.**

Это правда: конфликтов нет. Но throughput — ОДИН агент. На 50 задачах это означает 50 последовательных Claude-сессий. При средней сессии 2-3 минуты — это 2-3 часа. Composio делает те же 50 задач за 10-15 минут. Простота — ценна, но называть bottleneck "преимуществом" — лукавство.

### 1.3 Где bmad-ralph ОБЪЕКТИВНО слабее

| Область | bmad-ralph | Лучшие конкуренты | Разрыв |
|---------|------------|-------------------|--------|
| **Throughput** | 1 агент (sequential) | Composio: 30, Ruflo: 60+ | 30-60x |
| **Git isolation** | Один рабочий каталог | 7/11 используют worktrees | Стандарт индустрии |
| **Runtime support** | Claude Code only | Overstory: 7+ runtime | lock-in |
| **CI integration** | Нет auto-fix | Composio: CI failure injection | Manual vs auto |
| **Inter-agent communication** | N/A | Town Wall, SQLite mail, Beads | N/A |
| **UI/Dashboard** | CLI only | Conductor: native UI, AMUX: TUI | Нет visibility |
| **Model routing** | Одна модель | OMC/Ruflo: Ecomode (smart routing) | Cost overhead |
| **Multi-machine** | Одна машина | AI Maestro: 80+ agents, mesh | Не масштабируется |
| **Crash recovery** | RecoverDirtyState (хорошо) | Gastown Beads: git-backed state | Comparable |

Самые критичные разрывы: throughput (30-60x), git isolation (стандарт индустрии), CI integration (manual loop vs auto).

---

## 2. Менять ли архитектуру?

### 2.1 Сравнение с TOP-3

**Composio (Fleet Orchestrator, TypeScript)**

| Аспект | Composio | bmad-ralph |
|--------|----------|------------|
| Топология | Hierarchical: Planner -> 30 Executors | Sequential pipeline |
| Координация | Plugin event bus, state machine | Файловая система (YAML + MD) |
| Quality | CI auto-fix, PR review | LLM review + human gates |
| Knowledge | Нет | Extract -> Distill -> Inject |
| Cost | $50-200/час, непрозрачно | $5-50/sprint, budget alerts |

Composio решает другую задачу: массовый параллельный throughput. bmad-ralph решает quality + learning. Прямая конкуренция — только в пересечении "30-50 задач на проект". Composio лучше в "50 issues за ночь", bmad-ralph лучше в "долгосрочный проект с quality baseline".

**Goosetown (Phased Parallel, Python)**

| Аспект | Goosetown | bmad-ralph |
|--------|-----------|------------|
| Топология | research -> build -> review (3 фазы) | execute -> review -> gate (per-task) |
| Координация | Town Wall (append-only log) | Файловая система |
| Knowledge | Skills (markdown), ручные | LEARNINGS.md, авто |
| Human control | Orchestrator review | Per-task G1-G6 |

Goosetown — наиболее архитектурно совместимая модель для bmad-ralph. Три фазы (research -> build -> review) отображаются на plan -> execute -> review. Town Wall — элегантное решение для координации без сложности. Subagent isolation через `delegate()` — аналог будущего worktree isolation.

**Overstory (Runtime-Agnostic, TypeScript)**

| Аспект | Overstory | bmad-ralph |
|--------|-----------|------------|
| Runtime | 7+ (Claude, Pi, OpenCode, Codex...) | Claude Code only |
| Координация | SQLite WAL mail, typed protocol | Файловая система |
| Quality | Tiered watchdog (4 уровня) | LLM review + human gates |
| Merge | FIFO queue, 4-tier conflict | N/A (sequential) |

Overstory показывает зрелую модель для runtime-agnostic оркестрации. Для bmad-ralph runtime-agnostic — низкий приоритет (Claude Code достаточно), но `AgentRuntime` interface — паттерн, который стоит заимствовать при добавлении поддержки OpenCode или Codex.

### 2.2 Есть ли архитектура, которая ОБЪЕКТИВНО лучше?

**Нет.** Каждая архитектура оптимальна для своего домена:

- **Fleet (Composio)** оптимален для throughput, но sacrifices quality и learning
- **Phased Parallel (Goosetown)** — лучший баланс, но без knowledge lifecycle и human gates
- **Sequential Pipeline (bmad-ralph)** — оптимален для quality и learning, но sacrifices throughput

Задачи bmad-ralph (quality gates + knowledge lifecycle + cost control) НЕ требуют fleet архитектуры. Fleet orchestrators решают throughput-задачу, которая для solo dev / малых команд не является bottleneck.

### 2.3 Стратегия: точечное заимствование, НЕ смена архитектуры

**Рекомендация: эволюция в Phased Parallel (модель Goosetown), сохраняя sequential core.**

Обоснование:

1. **Двухфазный plan/ уже движется к phased parallel.** Phase 2 worker pool с волновым оркестратором — это phased parallel для планирования. Следующий шаг — то же для execution.

2. **Sequential core — конкурентное преимущество, не ограничение.** Per-task human gates и knowledge injection работают ТОЛЬКО в sequential pipeline. В fleet orchestrator нет смысла в per-task approval — слишком много задач. bmad-ralph занимает уникальную нишу.

3. **Параллелизм нужен внутри фаз, не между ними.** Plan phase: параллельные Claude-сессии per-epic (уже спроектировано). Execute phase: параллельные задачи в worktrees (Growth). Review phase: может быть параллельным (batch review). Каждая фаза — sequential barrier между параллельными внутренностями.

4. **Смена на fleet = потеря дифференциации.** Если bmad-ralph станет "ещё одним fleet orchestrator", он проиграет Composio (40K LOC TypeScript, 3288 тестов, built in 8 days by agents). Уникальность — в quality, не в quantity.

---

## 3. Kill Features

### 3.1 Максимальный ROI при минимальном effort (7 фич)

**1. CI failure injection (из Composio)**
- Суть: при падении CI stderr инжектируется в промпт следующей сессии через `--append-system-prompt`
- Effort: ~1-2 дня (уже есть feedback injection, добавить CI detection)
- ROI: высокий — автоматический fix loop без human intervention
- Зависимости: нет

**2. Town Wall — append-only log (из Goosetown)**
- Суть: файл `ralph-log.md`, куда каждая фаза дописывает summary. Человекочитаемый, git-tracked
- Effort: ~0.5-1 день (тривиальный append)
- ROI: средний — visibility без dashboard, debuggable trace
- Зависимости: нет

**3. Git worktree isolation для параллельного execution (из Composio/Conductor)**
- Суть: `git worktree add .ralph-worktrees/epic-N` для каждой параллельной задачи
- Effort: ~3-5 дней (worktree management + merge + cleanup)
- ROI: высокий — prerequisite для параллельного runner
- Зависимости: блокирует параллельный execution

**4. Ecomode — model routing (из OMC/Ruflo)**
- Суть: простые задачи (scaffold, config) -> Haiku/Sonnet, сложные (architecture, review) -> Opus
- Effort: ~2-3 дня (task complexity heuristic + model selection)
- ROI: средний — 30-50% экономия на API
- Зависимости: требует multi-model config

**5. Phase 1 human gate (из Growth backlog)**
- Суть: `--gate` после Phase 1 — показать epic_plan.md, ждать approve
- Effort: ~0.5 дня (gates.Prompt уже есть)
- ROI: средний — предотвращает дорогой Phase 2 с плохим планом
- Зависимости: двухфазный plan/ (уже спроектирован)

**6. DAG visualization в консоли (из Growth backlog)**
- Суть: ASCII граф эпиков с волнами после Phase 1
- Effort: ~1 день (Kahn's waves -> ASCII render)
- ROI: низкий-средний — UX, не функциональность
- Зависимости: двухфазный plan/

**7. Summary-based batch review (из Goosetown)**
- Суть: вместо per-task review -> batch review N задач одним промптом (summary + sample)
- Effort: ~2-3 дня (агрегация, промпт, retry per-epic)
- ROI: средний — быстрее + дешевле, но меньше глубина
- Зависимости: нет (можно добавить как альтернативный режим)

### 3.2 Фичи, которые КАЖУТСЯ полезными, но over-engineering

**1. Runtime-agnostic interface (из Overstory)**

Зачем: поддержка OpenCode, Codex, Gemini CLI.
Почему over-engineering: bmad-ralph заточен под Claude Code (--append-system-prompt, --output-format json, --resume). Абстрагирование потребует generalized interface, который ТЕРЯЕТ Claude-specific фичи. Overstory может это делать — у него нет глубокой интеграции с конкретным runtime. bmad-ralph имеет.

**2. Inter-agent messaging (SQLite mail, AMP protocol)**

Зачем: координация параллельных агентов.
Почему over-engineering: bmad-ralph использует файловую систему как shared state (YAML + MD). Это ПРОЩЕ и НАДЕЖНЕЕ чем SQLite protocol. При sequential execution messaging не нужен. При параллельном — файловая координация через worktrees + merge достаточна.

**3. Distributed consensus (Raft, BFT из Ruflo)**

Зачем: координация 60+ агентов.
Почему over-engineering: bmad-ralph никогда не будет запускать 60 агентов. Target — 3-10 параллельных задач в worktrees. Для этого достаточно wave barrier + worktree isolation.

**4. Dashboard/TUI (из Conductor, AMUX)**

Зачем: визуальный мониторинг.
Почему over-engineering: bmad-ralph — CLI tool. Добавление TUI (Bubble Tea) — это второй продукт. Town Wall (append-only log) дает 80% value при 5% effort.

**5. Self-learning memory (Neural/LRU из Ruflo)**

Зачем: автоматическое обучение на ошибках.
Почему over-engineering: bmad-ralph уже имеет knowledge lifecycle через LEARNINGS.md. Это куда проще и прозрачнее чем neural self-learning. Человек видит и контролирует каждое правило. Neural = black box.

### 3.3 Что конкуренты делают лучше, и bmad-ralph НЕ должен повторять

**1. Массовый параллелизм (30-60 агентов).**

Composio, Ruflo — fleet orchestrators. Это ДРУГОЙ product class. bmad-ralph для solo dev / малых команд с budget awareness. Попытка конкурировать с fleet = потеря identity.

**2. Multi-machine orchestration.**

AI Maestro (80+ agents across machines). Это enterprise-grade. bmad-ralph — developer tool на одной машине.

**3. Vibecoding at scale.**

Gastown: 225K LOC за 17 дней, 75K строк без тестов. Это философски несовместимо с bmad-ralph (>80% coverage, 142 code review patterns). Разные ценности — разные продукты.

**4. CI-as-only-gate (Brownian Ratchet).**

Multiclaude: "если CI зеленый — merge". Radically opposed к bmad-ralph (6 gates). Wasted work как trade-off неприемлем для quality-focused workflow.

---

## 4. Эволюционная дорожная карта

### Phase 0: Foundation (0-3 месяца)

Фокус: завершить двухфазный plan/, добавить quick wins.

| Фича | Effort | Зависимости | Приоритет |
|------|--------|-------------|-----------|
| Двухфазный plan/ (epics 11-16) | 8-10 дней | Уже спроектировано, 29 stories reviewed | P0 |
| CI failure injection | 1-2 дня | Нет | P1 |
| Town Wall (append-only log) | 0.5-1 день | Нет | P1 |
| Phase 1 human gate (`--gate`) | 0.5 дня | Двухфазный plan/ | P1 |
| DAG visualization | 1 день | Двухфазный plan/ | P2 |

Итого: ~12-15 дней. Результат: двухфазный планировщик + CI auto-fix + visibility.

Метрики успеха:
- Plan генерирует 90+ задач (vs текущие 48)
- CI failures auto-injected
- Каждый run имеет human-readable trace в ralph-log.md

### Phase 1: Parallel Execution (3-6 месяцев)

Фокус: параллельное выполнение задач через git worktrees.

| Фича | Effort | Зависимости | Приоритет |
|------|--------|-------------|-----------|
| Git worktree manager | 3-5 дней | Нет | P0 |
| Parallel runner (wave-based) | 5-7 дней | Worktree manager | P0 |
| Merge conflict resolution | 3-4 дня | Worktree manager | P0 |
| Ecomode (model routing) | 2-3 дня | Нет | P1 |
| Summary-based batch review | 2-3 дня | Нет | P1 |
| Per-phase metrics | 2-3 дня | Parallel runner | P2 |

Итого: ~18-25 дней. Результат: 3-5x throughput через worktree parallelism.

Зависимости:
- Worktree manager блокирует parallel runner
- Parallel runner блокирует per-phase metrics
- Ecomode и batch review — независимые, можно параллельно

Метрики успеха:
- 50 задач выполняются за 30-40 минут (vs 2-3 часа sequential)
- Merge conflicts resolved automatically в >90% случаев
- API cost снижен на 30-50% через Ecomode

Архитектурные решения для Phase 1:
- Runner получает `WorktreeManager` interface (DI, testable)
- Каждый worktree — изолированная копия с собственным `.ralph/` state
- Merge: fast-forward preferred, 3-way merge как fallback, human escalation как последний resort
- Wave barrier: все задачи волны N завершены и merged до старта волны N+1
- Knowledge injection: LEARNINGS.md shared через main worktree (read-only из worker worktrees)

### Phase 2: Intelligence (6-12 месяцев)

Фокус: smart features, усиление knowledge lifecycle.

| Фича | Effort | Зависимости | Приоритет |
|------|--------|-------------|-----------|
| Auto-knowledge extraction из reviews | 3-5 дней | Нет | P1 |
| Task complexity heuristic | 2-3 дня | Нет | P1 |
| Pre-flight architecture analysis (Стратегия 4) | 5-6 дней | Нет | P1 |
| Cross-session context (аналог Seancing) | 3-5 дней | Parallel runner | P2 |
| Optional runtime adapter (OpenCode) | 5-7 дней | Нет | P2 |
| Jira/Linear export | 3-4 дня | Двухфазный plan/ | P3 |

Итого: ~21-30 дней. Результат: smarter planning, deeper learning, optional multi-runtime.

Метрики успеха:
- LEARNINGS.md обновляется автоматически после каждого review (без ручного extraction)
- Task complexity heuristic экономит 20-30% бюджета через model routing
- Pre-flight cache hit rate >70% (повторные runs того же проекта)

---

## 5. Итоговый вердикт

### Менять ли архитектуру?

**НЕТ.** Точечное заимствование — правильная стратегия.

Обоснование:

1. **bmad-ralph занимает уникальную нишу** — quality-focused sequential pipeline с knowledge lifecycle. Ни один из 19 конкурентов не занимает эту нишу. Смена архитектуры = потеря ниши.

2. **Конкуренты не конкуренты** — fleet orchestrators (Composio, Ruflo) решают throughput-задачу. bmad-ralph решает quality-задачу. Это разные product classes для разных пользователей.

3. **Эволюция, не революция** — phased parallel (модель Goosetown) добавляется ПОВЕРХ sequential core. Human gates, knowledge lifecycle, budget control — сохраняются. Параллелизм добавляется внутри фаз, не между ними.

4. **ROI > Effort** — 7 kill features из раздела 3.1 дают 80% value конкурентов при 20% effort. Полная переделка не оправдана.

### Главные риски

1. **Claude Code lock-in.** Если Claude Code станет deprecated или Anthropic изменит API — bmad-ralph теряет единственный runtime. Митигация: мониторить, но не переделывать сейчас. Optional adapter для OpenCode — Phase 2.

2. **Throughput gap.** Для крупных проектов (100+ задач) sequential pipeline слишком медленный. Митигация: Phase 1 (worktree parallelism) закрывает gap до 3-5x.

3. **Knowledge lifecycle ceiling.** LEARNINGS.md с бюджетом 200 строк — это ~100 правил. При 500+ reviews — что делать? Митигация: structured knowledge base (Phase 2, cross-session context).

### Самое важное из сравнительного анализа

bmad-ralph не должен завидовать throughput конкурентов. Один агент, делающий правильные вещи с knowledge accumulation, через 6 месяцев производит более качественный код, чем 30 агентов без knowledge lifecycle. Это не масштабируется через параллелизм — это масштабируется через время.

Конкуренты оптимизируют скорость. bmad-ralph оптимизирует кумулятивное качество. Это разные оси, и попытка оптимизировать обе — architectural trap.

---

_Анализ выполнен на основе исследования 19 оркестраторов (2026-03-10) и текущей архитектуры bmad-ralph (Epics 1-16, 142 code review patterns)._
