# Исследование: Обнаружение невыполнимых задач в AI Coding Agents

> Дата: 2026-03-15 | Автор: Исследование для bmad-ralph | Охват: 14 систем, 30+ источников

---

## Контекст проблемы

AI coding agent (Ralph) оркестрирует Claude Code сессии. Задача оказывается невыполнимой в текущем виде (API изменился, зависимость не установлена, конфликт версий). Claude записывает диагноз в текстовый ответ, но оркестратор -- Go-код -- не умеет читать текст и retry'ит в пустоту, сжигая бюджет.

Ключевой вопрос: как конкуренты решают эту проблему? Кто-нибудь вообще её решил?

---

## Часть I: Подходы конкурентов

### 1. OpenHands (ex-OpenDevin) -- StuckDetector: золотой стандарт поведенческого анализа

**Самая зрелая реализация в индустрии.** OpenHands имеет выделенный класс `StuckDetector` в файле `openhands/controller/stuck.py`, который в реальном времени анализирует историю действий агента.

**Пять паттернов обнаружения:**

| # | Паттерн | Порог | Описание |
|---|---------|-------|----------|
| 1 | Repeating Action-Observation Cycles | 4+ повторения | Одно и то же действие даёт одно и то же наблюдение |
| 2 | Repeating Action-Error Cycles | 3+ повторения | Одно и то же действие вызывает одну и ту же ошибку |
| 3 | Agent Monologue | 3+ сообщения | Агент отправляет сообщения подряд без прогресса |
| 4 | Alternating Patterns | 6+ циклов | Два действия чередуются в ping-pong паттерне |
| 5 | Context Window Errors | повторяющиеся | Ошибки управления контекстным окном |

**Алгоритм сравнения:** Действия сравниваются по `tool_name`, `action_content`, `thought` (игнорируя ID и метрики). Наблюдения -- по `observation_content` и `tool_name`. Это позволяет выявлять истинно повторяющееся поведение, игнорируя поверхностные различия (timestamp, event ID).

**Проблемы:**
- Ложные срабатывания: агент, ожидающий завершения долгого процесса (sleep-цикл), убивается детектором (Issue #5355)
- После срабатывания детектора агент не может восстановиться -- нельзя отправить новое сообщение (Issue #5480, исправлено в PR #5500)
- `max_iterations` не всегда корректно ограничивает выполнение (Issue #6857)

**Релевантность для Ralph:** Высокая. StuckDetector анализирует поведение, а не текст. Аналог для Ralph: анализ `DiffStats == 0` + повторяющийся `ExitCode != 0` за N итераций. Не требует понимания текста.

**Источники:**
- [StuckDetector документация](https://docs.openhands.dev/sdk/guides/agent-stuck-detector)
- [Исходный код stuck.py](https://github.com/OpenHands/OpenHands/blob/main/openhands/controller/stuck.py)
- [Issue #5355: Loop detection kills agents on long-running processes](https://github.com/All-Hands-AI/OpenHands/issues/5355)
- [Issue #5480: Cannot recover from stuck](https://github.com/OpenHands/OpenHands/issues/5480)

---

### 2. SWE-Agent (Princeton) -- Cost/Call Limits + Format Error Exit

SWE-Agent не имеет sophisticated stuck detection. Вместо этого использует тройной предохранитель:

**Механизмы:**
- `per_instance_call_limit` -- максимум вызовов на одну задачу (по умолчанию 100)
- `per_instance_cost_limit` -- максимум стоимости на задачу
- `total_cost_limit` -- общий бюджет
- **Format/blocklist exit:** при повторяющихся ошибках форматирования (модель не может произвести правильный формат tool call) агент автоматически выходит

**При exit:** автоматически подаётся пустой патч (no-op patch). Агент сдаётся, но фиксирует это как результат "empty patch submitted". Это важный паттерн: **graceful give-up** вместо бесконечного retry.

**Функция `handle_error_with_retry`** в `agents.py` перезапрашивает модель при format/blocklist/bash syntax ошибках. При исчерпании retry -- exit.

**Релевантность для Ralph:** Средняя. У Ralph уже есть `maxIterations` и budget control. Паттерн empty-patch-as-give-up аналогичен текущему поведению "принять как clean при исчерпании retry". Но SWE-Agent не различает "задача невыполнима" от "исчерпал лимиты" -- всё одинаково заканчивается пустым патчем.

**Источники:**
- [SWE-agent agents.py](https://github.com/SWE-agent/SWE-agent/blob/main/sweagent/agent/agents.py)
- [Issue #1194: Tool call usage in retry strategy](https://github.com/SWE-agent/SWE-agent/issues/1194)
- [Issue #1302: Model keeps looping with BashIncorrectSyntaxError](https://github.com/SWE-agent/SWE-agent/issues/1302)

---

### 3. Devin (Cognition) -- "Spend Days Pursuing Impossible Solutions"

**Самый показательный anti-pattern в индустрии.**

Ранние версии Devin (2024-early 2025) имели критическую проблему: "Devin would spend days pursuing impossible solutions rather than recognizing fundamental blockers" (Answer.AI research). Из 20 тестовых задач Devin успешно завершил только 3.

**Эволюция решения (v2.0 -> v3.0, 2025-2026):**

| Версия | Подход | Результат |
|--------|--------|-----------|
| v1.0 (2024) | Никакого stuck detection | Дни на невыполнимых задачах |
| v2.0 (2025) | Self-assessed confidence evaluation | Запрос уточнений при низкой confidence |
| v2.2 (late 2025) | Исправление зависаний и stuck-on-same-action | Refund ACUs при зависании |
| v3.0 (2026) | Dynamic re-planning | Автоматическое изменение стратегии при roadblock |

**Архитектура v3.0 (Planner / Coder / Critic):**
- **Planner:** высокоуровневый reasoning-модель, строит стратегию
- **Coder:** специализированная модель для написания кода
- **Critic:** adversarial модель, проверяет код до выполнения

**Dynamic re-planning** означает, что при обнаружении roadblock Planner перестраивает стратегию без вмешательства человека. Но SitePoint отмечает: "Devin tends to push forward with impossible tasks rather than escalate" -- даже в 2026 проблема не полностью решена.

**Ключевой инсайт:** confidence-based self-assessment -- первый в индустрии пример, где LLM сама оценивает выполнимость и запрашивает уточнения. Но это ненадёжно: "Devin gave a confident explanation that was confidently wrong."

**Релевантность для Ralph:** Высокая для паттерна dynamic re-planning. Низкая для confidence self-assessment (ненадёжность). Подтверждает, что проблема "push forward into impossible" -- системная для всей индустрии, не специфичная для Ralph.

**Источники:**
- [Devin 2025 Performance Review](https://cognition.ai/blog/devin-annual-performance-review-2025)
- [Devin 2.0 announcement](https://cognition.ai/blog/devin-2)
- [Devin Review: AI to Stop Slop](https://cognition.ai/blog/devin-review)
- [Devin AI Guide 2026](https://aitoolsdevpro.com/ai-tools/devin-guide/)

---

### 4. Aider -- Lint Loop Hell (нерешённая проблема)

**Документированная проблема:** "If Aider is unable to fix lint error, it will loop forever without adding or changing code" (Issue #1090).

**Механизм auto-lint/auto-test:**
1. После каждого LLM edit запускается lint-команда
2. При ошибках -- LLM получает отчёт и пытается исправить
3. Процесс повторяется "a few times"
4. **Нет жёсткого лимита итераций для lint-fix цикла**

**Результат:** пользователь в Issue #1842 получил $13 за один застрявший цикл. Другие пользователи сообщают: "over half of my attempts to use Aider result in infinite loops" (Issue #3614).

**Текущее состояние (2026):** проблема частично смягчена через `--lint-twice` (Issue #2167) и лучшую обработку ошибок, но фундаментально не решена. Нет behavioral stuck detection.

**Релевантность для Ralph:** Высокая как anti-pattern. Показывает, что даже популярный инструмент (30K+ stars) не решил проблему обнаружения бесконечных циклов. Ralph уже лучше Aider благодаря `maxIterations`, но может повторить ту же ошибку на уровне execute-review цикла.

**Источники:**
- [Issue #1090: Lint loop forever](https://github.com/paul-gauthier/aider/issues/1090)
- [Issue #1842: $13 stuck loop](https://github.com/paul-gauthier/aider/issues/1842)
- [Issue #3614: Loops indefinitely](https://github.com/Aider-AI/aider/issues/3614)
- [Linting and testing docs](https://aider.chat/docs/usage/lint-test.html)

---

### 5. Composio Agent Orchestrator -- State Machine + CI Failure Injection

**Архитектура:** 7-state machine (Created -> Spawning -> Working -> CI Check -> Review -> Merge -> Done) с recovery branches.

**Подход к failure:**
- State machine переходит в recovery branch при tool call failure (500, 404, timeout)
- CI Failure Injection: при падении CI, failure log инжектируется в сессию агента
- Конфигурируемый retry: `ci-failed: { auto: true, action: send-to-agent, retries: 2 }`
- Система мониторит "if agents are stuck" автоматически

**Self-improvement:** система логирует performance, отслеживает session outcomes, запускает retrospectives. Учится, какие задачи успешны с первого раза и какие требуют "tighter guardrails".

**Но:** нет механизма "задача невыполнима". Composio оптимизирует retry, а не detection. Если задача принципиально невыполнима -- агент будет retry'ить до исчерпания retries, без диагностики.

**Релевантность для Ralph:** Средняя. CI Failure Injection -- уже реализовано как feedback injection. Self-improvement через логирование -- близко к knowledge system. Но для blocker detection -- ничего нового.

**Источники:**
- [Composio Agent Orchestrator GitHub](https://github.com/ComposioHQ/agent-orchestrator)
- [Open-Sourcing Agent Orchestrator](https://pkarnal.com/blog/open-sourcing-agent-orchestrator)
- [Self-Improving AI System](https://composio.dev/blog/the-self-improving-ai-system-that-built-itself)

---

### 6. Goosetown (Block) -- Beads для crash recovery

**Phased pipeline:** research -> build -> review с параллельными "flocks" (группами агентов).

**Beads:** git-based issue tracker для AI агентов. Orchestrator создаёт issues, delegates обновляют их. При crash сессии -- следующий агент подбирает "bead" и продолжает работу.

**Проблемы:**
- Goose (движок) не имеет retry mechanism для Gemini 2.5 timeouts (Issue #2084)
- Tool-calling прерывается mid-task -- внутренняя проблема оркестрации, не crash и не LLM failure (Issue #3960)
- Нет stuck detection на уровне Goosetown

**Релевантность для Ralph:** Низкая для blocker detection. Beads -- интересный паттерн для crash recovery (resume-on-failure), но Ralph уже имеет session resume. Goosetown не решает проблему "задача невыполнима".

**Источники:**
- [Goosetown GitHub](https://github.com/block/goosetown)
- [Gastown Explained blog](https://block.github.io/goose/blog/2026/02/19/gastown-explained-goosetown/)
- [Beads FAQ](https://github.com/steveyegge/beads/blob/main/docs/FAQ.md)

---

### 7. Augment Intent -- Spec-Level Blocker Detection

**Уникальный подход:** блокеры обнаруживаются на уровне спецификации, до начала реализации.

**Механизм:**
1. Coordinator agent анализирует codebase через Context Engine
2. Разбивает spec на structured task list с зависимостями
3. Идентифицирует зависимости и sequence работы в "parallel waves"
4. **Спецификации -- "living documents":** обновляются по мере реализации, отражая фактическое состояние

**Ключевой тезис:** "spot failure modes at the plan level instead of in generated output." Блокеры идентифицируются ДО написания кода, через анализ спецификации.

**Ограничение:** если блокер появляется runtime (API изменился), spec-level detection не поможет. Augment не документирует, как агенты обрабатывают runtime blockers.

**Релевантность для Ralph:** Средняя. Идея "обнаружить блокеры на уровне плана" применима к plan-фазе Ralph. Но для runtime blockers (основной сценарий Ralph) -- не решение.

**Источники:**
- [Spec-Driven Development & AI Agents Explained](https://www.augmentcode.com/guides/spec-driven-development-ai-agents-explained)
- [Intent product page](https://www.augmentcode.com/product/intent)
- [The End of Linear Work](https://www.augmentcode.com/blog/the-end-of-linear-work)

---

### 8. Maestro Gemini -- Phase Status Tracking с retry counts

**Архитектура:** 12 subagents (architect, coder, debugger, security-engineer...) под TechLead orchestrator. 4-phase workflow: Design -> Plan -> Execute -> Complete.

**Отслеживание failure:**
- Per-phase status tracking: `pending | in_progress | completed | failed | skipped`
- Error tracking с per-phase error logs, retry counts и resolution records
- State file: `.gemini/state/active-session.md` с YAML frontmatter
- `safe_main` wrapper: гарантирует JSON output на всех code paths, ошибки emitят `{}` вместо crash

**`skipped` status** -- единственная система в исследовании, имеющая явный статус "пропущено" для задачи. Но документация не описывает логику, по которой TechLead решает пропустить задачу.

**Релевантность для Ralph:** Средняя. Per-phase error logs + retry counts -- хороший паттерн для observability. Статус `skipped` -- прямой аналог того, что нужно Ralph (отметить задачу как невыполнимую). Но логика принятия решения не документирована.

**Источники:**
- [Maestro Gemini GitHub](https://github.com/josstei/maestro-gemini)
- [Maestro Gemini GitGems](https://gitgems.app/repo/josstei/maestro-gemini)

---

### 9. Claude Code Agent Teams -- Auto-Unblock + Mailbox Escalation

**Механизм координации:**
- Shared task list с dependency tracking
- **Auto-unblocking:** завершение blocking-задачи автоматически разблокирует зависимые задачи
- **Mailbox system:** peer-to-peer messaging между агентами
- **Permission escalation:** структурированные запросы разрешений к team lead

**Проблема:** "Teammates sometimes fail to mark tasks as completed, which blocks dependent tasks." Рекомендация: проверять вручную или "tell the lead to nudge the teammate."

**Для "задача невыполнима":** нет явного механизма. Агент может отправить сообщение через mailbox, но формата "BLOCKER" или structured escalation нет. Если агент застрял -- lead должен заметить это сам.

**Релевантность для Ralph:** Низкая напрямую (Ralph -- sequential, не multi-agent). Но концепция structured escalation через mailbox -- паттерн для будущего.

**Источники:**
- [Agent Teams docs](https://code.claude.com/docs/en/agent-teams)
- [Agent Teams Best Practices](https://claudefa.st/blog/guide/agents/agent-teams-best-practices)
- [Agent Teams Deep Dive](https://www.claudecodecamp.com/p/claude-code-agent-teams-how-they-work-under-the-hood)

---

### 10. Ruflo -- Enterprise Fault Tolerance (Circuit Breaker)

**Самые зрелые enterprise-паттерны:**
- Retry с configurable max attempts + exponential backoff
- **Fallback to alternative agents** с degraded-mode strategies
- **Circuit breaker:** configurable thresholds и reset timing
- Self-learning neural capabilities: учится на каждом execution

**Circuit breaker** -- уникальный паттерн. Если агент N раз подряд failure на определённом типе задач, circuit breaker "размыкается" -- задачи этого типа автоматически направляются другому агенту или откладываются. Порог настраиваемый.

**Релевантность для Ralph:** Средняя. Circuit breaker pattern интересен для будущего, но требует множественных агентов. Для single-agent Ralph применим в упрощённом виде: если задача failed N раз -- пометить как blocked и перейти к следующей.

**Источники:**
- [Ruflo GitHub](https://github.com/ruvnet/ruflo)
- [Ruflo v3.5.0 release](https://github.com/ruvnet/ruflo/issues/1240)
- [Ruflo Workflow Orchestration wiki](https://github.com/ruvnet/ruflo/wiki/Workflow-Orchestration)

---

### 11. Amp (Sourcegraph) -- Oracle Pattern (эскалация к сильной модели)

**Уникальный подход:** при stuck -- эскалация к "Oracle" (более мощная модель).

**Архитектура:**
- **Worker:** Claude Sonnet 4 (быстрая, дешёвая) -- bulk tool use и code generation
- **Oracle:** OpenAI o3 или Gemini 2.5 Pro (мощная, дорогая) -- high-level reasoning, debugging complex issues

**Механизм:** основной агент может автономно решить вызвать Oracle при сложной задаче. Или пользователь может явно сказать "Ask the oracle". Oracle субагент ревьюит работу основного агента и предлагает лучшее решение.

**Ограничение:** Oracle не решает "невыполнимость" -- он предлагает альтернативную стратегию. Если задача принципиально невыполнима, Oracle тоже потратит токены впустую.

**Релевантность для Ralph:** Высокая концептуально. Это **микро-сессия диагностики** в чистом виде -- отдельный LLM call для анализа failure. Но Amp использует модель другого класса, а не тот же Claude. Для Ralph: использовать дешёвый Haiku call для анализа output дорогой сессии -- прямая аналогия.

**Источники:**
- [Amp manual](https://ampcode.com/manual)
- [Amp overview](https://sourcegraph.com/amp)
- [7 Truths About Amp](https://medium.com/@jonathanaraney/7-truths-about-amp-as-an-enterprise-ai-coding-agent-aa8ecbf61087)

---

### 12. CrewAI -- Max Iterations + Partial Results

**Механизм:**
- `max_iter` на уровне агента (по умолчанию 25 итераций)
- При исчерпании -- возвращает partial result, не crash
- `max_rpm` для rate limiting
- Delegation disabled by default (changed в 2025)

**Проблема:** "The hierarchical manager-worker process does not function as documented -- the manager does not effectively coordinate agents; instead, CrewAI executes tasks sequentially." Manager gets stuck и возвращает partial result.

**Релевантность для Ralph:** Низкая. Max iterations + partial result -- паттерн, который Ralph уже реализует лучше.

**Источники:**
- [CrewAI Agents docs](https://docs.crewai.com/core-concepts/Agents/)
- [Why CrewAI Manager-Worker Fails](https://towardsdatascience.com/why-crewais-manager-worker-architecture-fails-and-how-to-fix-it/)

---

### 13. LangGraph -- Checkpoint + Time Travel для debugging

**Уникальный паттерн:** checkpoint-based state replay.

- При failure node сохраняется состояние
- Можно возобновить workflow с любой точки (не с начала)
- "Time Travel" -- replay и инспекция любого шага workflow
- **Dynamic replanning:** planner-node может модифицировать граф runtime

**Проблема:** replanner agent "can get stuck on a task and can't seem to move past it" (Discussion #3105). Checkpoint resume иногда игнорирует checkpoint и стартует с начала.

**Релевантность для Ralph:** Средняя. Checkpoint resume -- аналог Ralph session resume. Но Time Travel (replay конкретного шага) -- интересный паттерн для debugging. Dynamic replanning через граф -- мощнее нашего линейного retry, но сложнее.

**Источники:**
- [LangGraph Durable execution](https://docs.langchain.com/oss/python/langgraph/durable-execution)
- [Discussion #3105: Agent stuck repeating](https://github.com/langchain-ai/langgraph/discussions/3105)

---

### 14. Pi (badlogic) + Forge Orchestrator -- Минималисты без stuck detection

**Pi:** не имеет stuck detection. Философия: "domain expert should verify outputs" -- человек является детектором. При 4 инструментах и интерактивном режиме это работает. При автономной оркестрации (Ralph-сценарий) -- нет.

**Forge Orchestrator (nxtg-ai):** Rust, 4MB binary. Имеет **drift detection** (обнаружение отклонения от плана), но документация не раскрывает алгоритм. Knowledge capture есть, но привязана к file locks, не к stuck detection.

**Источники:**
- [Pi Mono GitHub](https://github.com/badlogic/pi-mono)
- [Forge Orchestrator GitHub](https://github.com/nxtg-ai/forge-orchestrator)

---

## Часть II: Сводная таблица подходов

| Система | Stuck Detection | Task Abandon | Structured Signal | Micro-Diagnostic | Behavioral Analysis |
|---------|----------------|-------------|-------------------|-----------------|-------------------|
| **OpenHands** | 5 паттернов | AgentStuckInLoopError | Нет | Нет | **Да** (лучший) |
| **SWE-Agent** | Call/cost limits | Empty patch | Нет | Нет | Нет |
| **Devin** | Dynamic replan (v3) | Нет (push forward) | Confidence self-assess | Нет | Нет |
| **Aider** | **Нет** (infinite loops) | Нет | Нет | Нет | Нет |
| **Composio** | State machine recovery | Retry exhaustion | Нет | Нет | Мониторинг |
| **Goosetown** | Beads (crash only) | Нет | Нет | Нет | Нет |
| **Augment** | Spec-level (pre-run) | Нет | Нет | Нет | Нет |
| **Maestro** | Phase status + retry | `skipped` status | YAML frontmatter | Нет | Нет |
| **Agent Teams** | Auto-unblock deps | Нет | Mailbox messages | Нет | Нет |
| **Ruflo** | Circuit breaker | Fallback agent | Нет | Нет | Self-learning |
| **Amp** | Oracle escalation | Нет | Нет | **Да** (Oracle) | Нет |
| **CrewAI** | max_iter | Partial result | Нет | Нет | Нет |
| **LangGraph** | Checkpoint replay | Нет (stuck on task) | Нет | Нет | Нет |
| **Pi** | **Нет** | **Нет** | Нет | Нет | Нет |

---

## Часть III: Ответы на ключевые вопросы

### Вопрос 1: Кто-нибудь использует "микро-сессию диагностики"?

**Да, один: Amp (Sourcegraph) -- Oracle pattern.**

Amp использует отдельный LLM call (более мощная модель -- o3, Gemini 2.5 Pro) для анализа ситуации, когда основной агент (Sonnet 4) застрял. Это ближайший аналог "микро-сессии диагностики", но с важным отличием: Oracle предлагает альтернативную стратегию, а не диагностирует невыполнимость.

**Никто не использует дешёвый LLM call (Haiku-class) для анализа output дорогой сессии.** Это пробел в индустрии.

### Вопрос 2: Кто-нибудь парсит output агента для structured signals (маркеры типа BLOCKER)?

**Нет, ни одна из 14 исследованных систем.**

Ближайшие подходы:
- **Devin v2+:** self-assessed confidence evaluation (LLM сам решает, нужно ли уточнение). Но это не structured signal, а внутреннее решение модели.
- **Maestro Gemini:** YAML frontmatter со статусами (including `skipped`), но решение о skip принимает TechLead-промпт, не структурированный выход исполнителя.
- **Composio:** конфигурируемые `reactions` на CI events (`ci-failed: { action: send-to-agent }`), но это парсинг CI output, не LLM output.
- **OpenAI Codex CLI:** exit code 2 для blocked operations в guardrail-скриптах. Но это tool-level blocking, не task-level.

**Вывод:** structured exit signals от LLM к оркестратору -- открытое пространство для инноваций. Ни один конкурент не решил это.

### Вопрос 3: Кто-нибудь анализирует behavioral patterns (0 dirty files = невыполнима)?

**Да, один: OpenHands -- StuckDetector.**

OpenHands анализирует 5 паттернов повторяющегося поведения (описано выше). Но анализирует actions/observations внутри одной сессии, а не git-level метрики (dirty files, diff stats).

**Никто не анализирует git-level метрики** (0 dirty files, 0 new lines, identical DiffStats между итерациями) как сигнал невыполнимости. Это уникальная возможность Ralph, потому что Ralph оркестрирует через git.

**Ruflo** имеет self-learning, анализирующий session outcomes, но это post-hoc learning (улучшение будущих запусков), не real-time detection.

### Вопрос 4: Есть ли подходы, которые мы не рассматривали?

**Да, найдены три дополнительных подхода:**

#### Подход A: Circuit Breaker Pattern (Ruflo)

Из distributed systems: если операция failed N раз подряд, "circuit opens" -- дальнейшие попытки автоматически блокируются на определённый период. Применимо к Ralph: если задача конкретного типа (e.g., "добавить API endpoint") failed 3 раза подряд у разных задач -- это сигнал системной проблемы, а не проблемы конкретной задачи.

#### Подход B: Checkpoint + Time Travel (LangGraph)

Сохранение полного состояния на каждом шаге и возможность replay с любой точки. Для Ralph: сохранять snapshot состояния перед каждой сессией (sprint-tasks.md, LEARNINGS.md, git state). При обнаружении stuck -- rollback к последнему "хорошему" checkpoint и попробовать другую стратегию.

#### Подход C: Spec-Level Pre-validation (Augment Intent)

Проверка выполнимости на уровне плана, до написания кода. Для Ralph plan-фазы: Coordinator анализирует задачу и codebase, идентифицирует потенциальные блокеры (отсутствующие зависимости, конфликтующие версии) до запуска execute-сессии.

---

## Часть IV: Рекомендации для Ralph

### Матрица подходов: что внедрять

| Подход | Сложность | Ценность | Приоритет |
|--------|-----------|----------|-----------|
| **Behavioral: DiffStats == 0 за N итераций** | Низкая (Go код) | Высокая | P0 |
| **Micro-diagnostic: дешёвый LLM call** | Средняя (новая сессия) | Высокая | P1 |
| **Structured exit: BLOCKER маркер** | Низкая (prompt + parse) | Средняя | P1 |
| **Circuit breaker: skip после N failures** | Средняя | Средняя | P2 |
| **Spec-level pre-validation** | Высокая | Средняя | P3 |
| **Checkpoint + replay** | Высокая | Низкая (для single-agent) | P3 |

### Рекомендуемая комбинация (P0 + P1)

**Трёхслойная защита:**

1. **Слой 1 -- Behavioral (вдохновлён OpenHands StuckDetector):**
   - Если `DiffStats.Added == 0 && DiffStats.Deleted == 0` за 2+ consecutive execute-итерации -- задача potentially blocked
   - Если `ExitCode != 0` за 3+ итерации с идентичным exit code -- задача stuck
   - Если `ReviewFindings` содержат одни и те же findings 2+ раза -- цикл без прогресса
   - Реализация: чистый Go, без LLM calls, zero cost

2. **Слой 2 -- Micro-diagnostic (вдохновлён Amp Oracle, но дешевле):**
   - При срабатывании Слоя 1 -- запуск короткой Haiku-сессии (cheap, fast)
   - Prompt: "Проанализируй последний output. Задача невыполнима? Причина? Варианты: BLOCKER / RETRY_WITH_CHANGES / SKIP"
   - Парсинг structured response
   - Стоимость: ~$0.01 за диагностику

3. **Слой 3 -- Structured exit (новый паттерн, не найден у конкурентов):**
   - Добавить в execute/review prompt: "Если задача невыполнима, завершить output маркером `[BLOCKER: <причина>]`"
   - Go-код парсит последнюю строку output на наличие маркера
   - При обнаружении -- skip task, записать причину в sprint-tasks.md
   - Fallback: если LLM не следует инструкции (частый случай), Слой 1 + 2 подстраховывают

### Чего НЕ делать

1. **Не полагаться только на confidence self-assessment** (урок Devin: "confidently wrong")
2. **Не делать infinite retry без behavioral checks** (урок Aider: $13 за один loop)
3. **Не игнорировать false positives** (урок OpenHands: long-running процессы убиваются детектором)
4. **Не ожидать, что structured exit будет работать в 100% случаев** (LLM не всегда следуют инструкциям)

---

## Часть V: Индустриальный контекст

### Кто выигрывает, кто проигрывает

**Никто не решил проблему полностью.** Даже OpenHands с лучшим StuckDetector не различает "невыполнима" от "нужно больше итераций". Devin с $500M funding тратил дни на невыполнимые задачи. Aider с 30K stars имеет бесконечные циклы.

Это не инженерная лень -- это фундаментальная проблема: LLM не имеют calibrated confidence. Модель не знает, что она не знает. Stuck detection по behavioral patterns -- единственный надёжный сигнал, не зависящий от "честности" модели.

### Пробел в индустрии

Ни один конкурент не реализовал комбинацию:
- Behavioral detection (git-level: DiffStats, commit history)
- Micro-diagnostic session (cheap LLM для анализа failure)
- Structured exit signals (маркеры в output)

Ralph может быть первым, кто реализует трёхслойную защиту. Это конкурентное преимущество.

---

## Источники (полный список)

### OpenHands
- [Stuck Detector docs](https://docs.openhands.dev/sdk/guides/agent-stuck-detector)
- [stuck.py source](https://github.com/OpenHands/OpenHands/blob/main/openhands/controller/stuck.py)
- [Issue #5355](https://github.com/All-Hands-AI/OpenHands/issues/5355)
- [Issue #5480](https://github.com/OpenHands/OpenHands/issues/5480)
- [Issue #7183](https://github.com/OpenHands/OpenHands/issues/7183)

### SWE-Agent
- [agents.py](https://github.com/SWE-agent/SWE-agent/blob/main/sweagent/agent/agents.py)
- [Issue #1194](https://github.com/SWE-agent/SWE-agent/issues/1194)
- [Issue #1302](https://github.com/SWE-agent/SWE-agent/issues/1302)
- [Mini SWE-agent Issue #549](https://github.com/SWE-agent/mini-swe-agent/issues/549)

### Devin
- [2025 Performance Review](https://cognition.ai/blog/devin-annual-performance-review-2025)
- [Devin 2.0](https://cognition.ai/blog/devin-2)
- [Devin Review](https://cognition.ai/blog/devin-review)
- [Devin 2.2](https://cognition.ai/blog/introducing-devin-2-2)
- [Devin Guide 2026](https://aitoolsdevpro.com/ai-tools/devin-guide/)
- [SitePoint analysis](https://www.sitepoint.com/devin-ai-engineers-production-realities/)

### Aider
- [Issue #1090: Lint loop](https://github.com/paul-gauthier/aider/issues/1090)
- [Issue #1842: $13 loop](https://github.com/paul-gauthier/aider/issues/1842)
- [Issue #3614: Loops indefinitely](https://github.com/Aider-AI/aider/issues/3614)
- [Lint docs](https://aider.chat/docs/usage/lint-test.html)
- [Troubleshooting](https://aider.chat/docs/troubleshooting.html)

### Composio
- [Agent Orchestrator GitHub](https://github.com/ComposioHQ/agent-orchestrator)
- [Open-sourcing blog](https://pkarnal.com/blog/open-sourcing-agent-orchestrator)
- [Self-Improving AI](https://composio.dev/blog/the-self-improving-ai-system-that-built-itself)

### Goosetown / Goose
- [Goosetown GitHub](https://github.com/block/goosetown)
- [Gastown Explained](https://block.github.io/goose/blog/2026/02/19/gastown-explained-goosetown/)
- [Beads FAQ](https://github.com/steveyegge/beads/blob/main/docs/FAQ.md)

### Augment Intent
- [Spec-Driven Development Guide](https://www.augmentcode.com/guides/spec-driven-development-ai-agents-explained)
- [Intent product](https://www.augmentcode.com/product/intent)
- [End of Linear Work](https://www.augmentcode.com/blog/the-end-of-linear-work)

### Maestro Gemini
- [GitHub](https://github.com/josstei/maestro-gemini)

### Claude Code Agent Teams
- [Official docs](https://code.claude.com/docs/en/agent-teams)
- [Best Practices](https://claudefa.st/blog/guide/agents/agent-teams-best-practices)
- [Under the Hood](https://www.claudecodecamp.com/p/claude-code-agent-teams-how-they-work-under-the-hood)

### Ruflo
- [GitHub](https://github.com/ruvnet/ruflo)
- [Workflow Orchestration wiki](https://github.com/ruvnet/ruflo/wiki/Workflow-Orchestration)

### Amp (Sourcegraph)
- [Manual](https://ampcode.com/manual)
- [Sourcegraph Amp](https://sourcegraph.com/amp)

### CrewAI
- [Agents docs](https://docs.crewai.com/core-concepts/Agents/)
- [Manager-Worker Fails analysis](https://towardsdatascience.com/why-crewais-manager-worker-architecture-fails-and-how-to-fix-it/)

### LangGraph
- [Durable execution](https://docs.langchain.com/oss/python/langgraph/durable-execution)
- [Discussion #3105](https://github.com/langchain-ai/langgraph/discussions/3105)

### General
- [How AI Agents Handle Stalled Tasks](https://dev.to/bobrenze/how-ai-agents-handle-stalled-tasks-and-timeouts-lessons-from-my-production-failure-1jj9)
- [5 Steps to Build Exception Handling for AI Agent Failures](https://datagrid.com/blog/exception-handling-frameworks-ai-agents)
- [Forge Orchestrator](https://github.com/nxtg-ai/forge-orchestrator)
- [Pi Mono](https://github.com/badlogic/pi-mono)
