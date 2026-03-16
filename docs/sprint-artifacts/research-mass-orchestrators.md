# Массовые оркестраторы: обработка невыполнимых задач и перегенерация планов

> Дата: 2026-03-15 | Тип: research | Метод: WebSearch по 10+ системам
> Дополняет: research-multi-agent-orchestrators.md (stuck agents & cascading failures)

---

## Ключевой вопрос

**Кто-нибудь из массовых оркестраторов автоматически перегенерирует план/задачи когда обнаруживается что текущий план невыполним?**

**Краткий ответ**: Почти никто. Полной автоматической перегенерации плана при обнаружении невыполнимости нет ни у одного production-ready coding оркестратора. Ближайшие подходы:
- **Ruflo** заявляет GOAP с adaptive replanning, но нет публичных доказательств работы
- **LangGraph Plan-and-Execute** имеет replan-node, но это framework-паттерн, не готовый продукт
- **Ralph Orchestrator** использует loop detection (90% similarity) + iteration limits, но не replanning
- **Gastown** переназначает задачу другому агенту (bead reassign), но не перегенерирует план

Большинство систем используют **retry + escalation to human**, а не автоматическое replanning.

---

## 1. Composio Agent Orchestrator

**GitHub**: [ComposioHQ/agent-orchestrator](https://github.com/ComposioHQ/agent-orchestrator)
**Масштаб**: 30 агентов / 40 worktrees, TypeScript, 40K LOC

### Обработка невыполнимых задач

Composio НЕ имеет явного механизма "задача невыполнима". Вместо этого:

- **CI Failure Injection**: при падении CI лог инжектируется в сессию агента, агент читает и фиксит. Цикл повторяется до успеха или исчерпания retry count. Результат: 41 CI failure, все 41 self-corrected.
- **State Machine (7 состояний)**: Created -> Spawning -> Working -> CI Check -> Review -> Merge -> Done. При CI failure или review changes requested агент возвращается в Working.
- **Inactivity threshold**: при долгом молчании агента отправляется notification.

### Replanning?

**Нет**. Composio не перегенерирует план. Если задача не выполняется после retry, агент остается в состоянии Working. Оператор вмешивается вручную через dashboard.

### Координатор и "невыполнимость"

Координатор читает codebase, декомпозирует фичу на параллельные задачи, назначает агентам. Но если задача оказывается невыполнимой (например, dependency не существует), **нет механизма автоматического обнаружения и перепланирования**. Агент будет retry до timeout.

---

## 2. Gastown (Steve Yegge)

**GitHub**: [steveyegge/gastown](https://github.com/steveyegge/gastown)
**Масштаб**: 20-30 параллельных Claude Code, Go

### Обработка невыполнимых задач

Gastown имеет **самую развитую** систему обнаружения проблем среди coding-оркестраторов:

- **Witness** (AI-агент): анализирует вывод воркера, принимает решение: "думает", "stuck", "нужна помощь". Escalation после 3 неудачных nudge.
- **Bead Reassign** (`gt_bead_reassign`): Mayor может переназначить задачу другому Polecat. Это НЕ replanning, а reassignment тому же таску.
- **Bead Recovery**: при crash/abandon Witness сбрасывает abandoned beads, следующий агент подхватывает.
- **30-минутный порог**: если Polecat не двигается 30 минут, начинается intervention.

### Replanning?

**Частично**. Mayor может:
1. Переназначить задачу другому Polecat (reassign)
2. Обновить bead description (reframe задачу)
3. Handoff контекст в новую сессию

Но Mayor **не перегенерирует план целиком**. Если задача невыполнима в принципе (неправильная декомпозиция), Mayor не может автоматически пересобрать DAG задач. Это требует вмешательства оператора.

### Crash Recovery

Git-backed beads: каждый Polecat работает в feature branch, статус bead отслеживается в Git. При crash — `gt` читает Git history и resume с последнего checkpoint.

---

## 3. Ruflo (ruvnet)

**GitHub**: [ruvnet/ruflo](https://github.com/ruvnet/ruflo)
**Масштаб**: 60+ агентов, 5 consensus protocols, TypeScript, v3.5.0

### Обработка невыполнимых задач

Ruflo **заявляет** самые продвинутые возможности:

- **GOAP (Goal-Oriented Action Planning)**: A* pathfinding + adaptive replanning. Каждый goal может override `ReplanRequired()` для проверки нужен ли replan. При несоблюдении preconditions/effects система bail out из плана и force re-plan.
- **Possibility Check**: система может fall back к lower priority goals когда текущий goal невыполним. Без этого Ruflo будет бесконечно replanning.
- **Recovery patterns**: retry (maxAttempts: 3, exponential backoff), fallback agents (degraded-mode strategy), circuit breakers.
- **Consensus-based fault detection**: Raft heartbeat, BFT voting. При обнаружении faulty agent — Leader переназначает задачу.

### Replanning?

**Заявлено, но не доказано**. GOAP с adaptive replanning — это концептуально правильный подход. Но:
- Нет публичных deployment с реальным replanning
- Документация описывает возможности, мало деталей реализации
- GOAP изначально разработан для game AI (F.E.A.R., 2005), адаптация для coding agents не очевидна

### Критическая оценка

GOAP-подход Ruflo — **единственная система, явно заявляющая automatic replanning**. Но GOAP предполагает четко определенное пространство действий и preconditions, что плохо масштабируется на произвольные coding задачи. Coding task имеет непредсказуемые dependencies и side effects, которые сложно формализовать как GOAP world state.

---

## 4. Multiclaude (Dan Lorenc)

**GitHub**: [dlorenc/multiclaude](https://github.com/dlorenc/multiclaude)
**Масштаб**: параллельные Claude Code instances

### Философия

Multiclaude следует "Brownian ratchet" принципу: **всегда двигаться вперед**. Пока CI проходит — каждый PR мержится. Supervisor ("air traffic control") наблюдает за воркерами, замечает stuck и отправляет nudges.

### Обработка невыполнимых задач

- **Singleplayer mode**: все PR auto-merge без review. Если задача не выполнима — PR не проходит CI — не мержится.
- **Multiplayer mode**: teammates review. Stuck задачи escalate к human.
- **Нет explicit "task impossible" detection**.
- **Нет replanning**: если задача не сделана, она остается в очереди.

### Replanning?

**Нет**. Multiclaude не имеет слоя планирования — это session manager с CI как quality gate.

---

## 5. Code-Conductor (ryanmac)

**GitHub**: [ryanmac/code-conductor](https://github.com/ryanmac/code-conductor)
**Масштаб**: параллельные Claude Code sub-agents

### Обработка невыполнимых задач

- **Worktree isolation**: каждый агент в своём git worktree. Failure одного не затрагивает другие.
- **GitHub Actions health checks**: conductor.yml для task orchestration, conductor-cleanup.yml для stale worktree cleanup.
- **Backup/restore**: installer создает backups в `/tmp/conductor-backup-*`.

### Replanning?

**Нет**. Code-Conductor — инфраструктурный инструмент для параллелизации, не planning engine. Нет механизма обнаружения невыполнимости или автоматического replanning.

### Известные проблемы

- Worktrees могут быть silently deleted с потерей uncommitted changes
- Permission issues: агенты создаются в worktrees но не могут выполнять file operations
- Plan agent использует путь main branch вместо worktree directory

---

## 6. ccswarm (nwiizo)

**GitHub**: [nwiizo/ccswarm](https://github.com/nwiizo/ccswarm)
**Масштаб**: v0.4.3, Git worktree isolation

### Обработка невыполнимых задач

ccswarm — framework для координации специализированных AI агентов с template-based scaffolding. Основная изоляция через Git worktrees.

### Replanning?

**Нет**. ccswarm предоставляет task delegation infrastructure, но не имеет:
- Stuck agent detection
- Automatic retry
- Plan regeneration
- Task impossibility detection

Это scaffolding tool, не planning engine.

---

## 7. Ralph Playbook / Ralph Orchestrator

**Ralph Playbook**: [ClaytonFarr/ralph-playbook](https://github.com/ClaytonFarr/ralph-playbook) — методология
**Ralph Orchestrator**: [mikeyobrien/ralph-orchestrator](https://github.com/mikeyobrien/ralph-orchestrator) — имплементация

### Обработка невыполнимых задач

Ralph Orchestrator — **наиболее релевантная** для bmad-ralph система (однотипная архитектура: loop до завершения):

- **Loop Detection**: fuzzy string matching, порог 90% similarity с последними 5 выводами. При обнаружении loop — агент stuck.
- **Consecutive Fails**: лимит 5 последовательных failures, затем остановка.
- **Max Iterations**: default 100, конфигурируемый.
- **TASK_COMPLETE / LOOP_COMPLETE маркеры**: агент сигнализирует завершение.

### Replanning?

**Частично**. Ключевое наблюдение из документации:

> "The plan is disposable and regeneration costs one planning loop"

Это значит: план может быть перегенерирован за одну итерацию. Но это **не автоматический** replan. Агент сам решает перегенерировать план в рамках следующей итерации. Оркестратор не обнаруживает невыполнимость и не инициирует replan — он просто повторяет loop.

### Философия "градиентного спуска"

Ralph описывает свой подход как аналог gradient descent с monotonic improvement. Но признает: может застрять в local minima, требуется prompt clarification (аналог human intervention).

---

## 8. Oh My Claude (OMC)

**GitHub**: [Yeachan-Heo/oh-my-claudecode](https://github.com/Yeachan-Heo/oh-my-claudecode)
**Масштаб**: 19 agents, 28 skills, plugin для Claude Code

### Обработка невыполнимых задач

- **Ralph skill**: persistence loop, работает до полного завершения + architect-verification. Automatic retry on failure.
- **Pipeline/Handoff**: skills объявляют pipeline contract в frontmatter. Система передает stage, handoff artifact и next Skill invocation.
- **Auto-resume**: при rate limit авто-resume после reset.

### Replanning?

**Нет явного**. OMC оборачивает parallel execution с retry, но не имеет механизма "задача невыполнима, перегенерировать план". При failure — retry, при исчерпании retry — stop.

---

## 9. Conductor OSS

**GitHub**: [conductor-oss/conductor](https://github.com/conductor-oss/conductor)
**Масштаб**: event-driven orchestration platform, Java

### Обработка невыполнимых задач

Conductor — enterprise-grade durable execution engine:

- **Automatic retries**: configurable retry policies с exponential backoff
- **Fallback mechanisms**: circuit breakers с configurable thresholds
- **State management**: offloads failure handling, гарантирует process completion despite failures
- **Self-healing**: automatic retries, anomaly-gated circuit breaking, fallback mechanisms

### Replanning?

**Нет в контексте coding**. Conductor — generic workflow engine. Он retry-ит tasks, но не перегенерирует workflow. Conductor tracks "retries, restores, kill/archive flows", но workflow definition статична.

---

## 10. Overstory (jayminwest)

**GitHub**: [jayminwest/overstory](https://github.com/jayminwest/overstory)
**Масштаб**: pluggable runtime adapters (Claude Code, Pi, Gemini CLI)

### Обработка невыполнимых задач

- **Tiered Watchdog**: Tier 0 (mechanical daemon), Tier 1 (AI-assisted triage), Tier 2 (monitor agent)
- **Automated failure recording**: mulch записывает failure patterns для future reference
- **`ov nudge`**: для stalled agents

### Replanning?

**Нет**. Persistent coordinator agent управляет task decomposition и dispatch, но не перегенерирует план при обнаружении невыполнимости.

### Критическая позиция (STEELMAN.md)

Overstory включает STEELMAN.md с критикой multi-agent orchestration:
> "Every AI agent has a nonzero error rate. When you run agents in parallel, errors compound multiplicatively rather than additively."

Множество failure surfaces: tmux sessions, Git worktrees, SQLite mail, Watchdog daemons, Claude Code hooks, Dashboard TUI.

---

## Дополнительно: LangGraph Plan-and-Execute

**Не оркестратор, а framework-паттерн**, но наиболее близок к automatic replanning:

### Архитектура

3 ноды в StateGraph:
1. **Planner**: генерирует structured checklist из user objective
2. **Agent/Executor**: выполняет один шаг с tools
3. **Replanner**: анализирует `past_steps`, решает: refine remaining plan ИЛИ generate final response

### Automatic Replanning

**Да, встроенное**. После каждого execution step replanner node:
- Получает accumulated past_steps
- Оценивает текущий план
- Либо модифицирует remaining steps
- Либо генерирует follow-up план если первый "didn't have the desired effect"
- Либо завершает с final response

### Ограничения

- Это framework-level паттерн, не production tool
- Replanner — LLM call, который может hallucinate или loop
- Нет explicit "task infeasible" detection — replanner просто пытается другой путь
- Предназначен для single-agent, не multi-agent orchestration

---

## Сводная матрица: Replanning capabilities

| Система | Auto-detect infeasible | Auto-replan | Mechanism | Production-proven |
|---------|----------------------|-------------|-----------|-------------------|
| **Composio** | Нет | Нет | CI retry injection | Да (41 CI self-corrected) |
| **Gastown** | Частично (Witness AI) | Нет (reassign only) | Bead reassign, nudge, handoff | Beta |
| **Ruflo** | Заявлено (GOAP) | Заявлено (adaptive replan) | GOAP + possibility check | Не доказано |
| **Multiclaude** | Нет | Нет | CI as quality gate | Частично |
| **Code-Conductor** | Нет | Нет | Worktree isolation | Нет |
| **ccswarm** | Нет | Нет | Template scaffolding | Нет |
| **Ralph Orchestrator** | Частично (loop detect) | Частично ("plan is disposable") | Loop similarity 90%, max iterations | Да |
| **OMC** | Нет | Нет | Retry on failure | Частично |
| **Conductor OSS** | Нет | Нет | Retry + circuit breaker | Да (enterprise) |
| **Overstory** | Нет | Нет | Tiered watchdog | Нет |
| **LangGraph P&E** | Нет explicit | Да (replan node) | StateGraph с replanner | Framework only |

---

## Общие паттерны обработки невыполнимых задач

Из анализа 10+ систем выделяются 4 стратегии:

### Стратегия 1: Retry Until Timeout (доминирующая)

**Кто**: Composio, OMC, Conductor, Code-Conductor, ccswarm
**Как**: задача retry-ится N раз (обычно 3-5) с exponential backoff. При исчерпании retry — stop или escalation to human.
**Проблема**: не различает "transient failure" от "fundamentally infeasible".

### Стратегия 2: Loop Detection + Stop

**Кто**: Ralph Orchestrator
**Как**: если вывод агента на 90% похож на предыдущие 5 выводов — stuck. Consecutive fails (5) тоже триггер.
**Проблема**: обнаруживает stuck, но не предлагает альтернативу. Stop, не replan.

### Стратегия 3: Reassign to Another Agent

**Кто**: Gastown (bead reassign), Ruflo (Leader reassign)
**Как**: если агент A не справился, задача переназначается агенту B. Тот же таск, другой контекст.
**Проблема**: если задача невыполнима в принципе (неправильная декомпозиция), reassignment не поможет.

### Стратегия 4: Dynamic Replanning (теоретическая)

**Кто**: LangGraph Plan-and-Execute, Ruflo GOAP (заявлено)
**Как**: после каждого шага replanner node анализирует результаты и может модифицировать или перегенерировать план.
**Проблема**: ни один coding orchestrator не имеет production-proven implementation. LangGraph — framework pattern. Ruflo — undocumented claims.

---

## Ключевые выводы для bmad-ralph

### 1. Никто не решил проблему автоматического replanning для coding tasks

Это **открытая проблема** в индустрии. Все production-ready системы используют retry + human escalation. Причины:
- Coding tasks имеют непредсказуемые dependencies
- "Невыполнимость" часто не бинарная (частично выполнима, нужна другая декомпозиция)
- LLM-based replanner может hallucinate ещё хуже, чем оригинальный план

### 2. Ralph Orchestrator — ближайший аналог

Архитектурно наиболее близок к bmad-ralph. Его подход:
- Loop detection (similarity-based) — bmad-ralph может заимствовать
- "Plan is disposable" — план дешево перегенерировать
- Max iterations как safety net

### 3. Gastown's Witness — самый умный detection

AI-агент для оценки "stuck vs thinking" — единственный подход, который семантически понимает контекст. Но дорогой (extra LLM calls) и сам может застрять.

### 4. LangGraph Plan-and-Execute — правильная архитектура

3-node StateGraph (Plan -> Execute -> Replan) — архитектурно правильный подход для bmad-ralph plan:
- После каждого phase/wave результат оценивается
- Replanner решает: continue, modify plan, или abort
- Но нужен robust detection "это невыполнимо" vs "нужно больше попыток"

### 5. Composio's CI Injection — практичный паттерн

Автоматическое инжектирование failure context в следующую сессию агента — уже реализован в bmad-ralph как InjectFeedback. Доказал эффективность: 84.6% CI success rate.

---

## Рекомендации для bmad-ralph plan (Planner v3)

Основываясь на исследовании, предлагается гибридный подход:

### Уровень 1: Task-level (уже есть)
- Retry с feedback injection (как Composio CI Injection)
- Max attempts per task (как Ralph Orchestrator max_iterations)

### Уровень 2: Wave-level (новое)
- После завершения wave анализировать results:
  - Все tasks succeeded -> next wave
  - Some failed -> retry failed tasks (current)
  - **All/most failed -> trigger wave-level replan** (новое)
- Wave-level replan: перегенерировать задачи wave на основе failures

### Уровень 3: Plan-level (будущее)
- Если N consecutive waves fail -> plan-level replan
- Аналог LangGraph Replanner: анализ past_steps, генерация нового плана
- Высокий risk of hallucination, нужны strong guardrails

### Что НЕ делать
- Не делать GOAP (overengineering для coding, Ruflo не доказал)
- Не делать consensus protocols (один агент)
- Не делать AI-based Witness (дорого для single-agent pipeline)

---

## Источники

- [ComposioHQ/agent-orchestrator](https://github.com/ComposioHQ/agent-orchestrator)
- [Composio: The Self-Improving AI System](https://composio.dev/blog/the-self-improving-ai-system-that-built-itself)
- [Open-Sourcing Agent Orchestrator](https://pkarnal.com/blog/open-sourcing-agent-orchestrator)
- [steveyegge/gastown](https://github.com/steveyegge/gastown)
- [Gas Town Explained](https://block.github.io/goose/blog/2026/02/19/gastown-explained-goosetown/)
- [GasTown and the Two Kinds of Multi-Agent](https://paddo.dev/blog/gastown-two-kinds-of-multi-agent/)
- [A Day in Gas Town](https://www.dolthub.com/blog/2026-01-15-a-day-in-gas-town/)
- [Gas Town Emergency User Manual](https://steve-yegge.medium.com/gas-town-emergency-user-manual-cf0e4556d74b)
- [ruvnet/ruflo](https://github.com/ruvnet/ruflo)
- [Ruflo Wiki: Goal Module](https://github.com/ruvnet/ruflo/wiki/Goal-Module)
- [Ruflo Wiki: Workflow Orchestration](https://github.com/ruvnet/ruflo/wiki/Workflow-Orchestration)
- [dlorenc/multiclaude](https://github.com/dlorenc/multiclaude)
- [A Gentle Introduction to multiclaude](https://dlorenc.medium.com/a-gentle-introduction-to-multiclaude-36491514ba89)
- [ryanmac/code-conductor](https://github.com/ryanmac/code-conductor)
- [nwiizo/ccswarm](https://github.com/nwiizo/ccswarm)
- [ClaytonFarr/ralph-playbook](https://github.com/ClaytonFarr/ralph-playbook)
- [mikeyobrien/ralph-orchestrator](https://github.com/mikeyobrien/ralph-orchestrator)
- [Ralph Orchestrator FAQ](https://mikeyobrien.github.io/ralph-orchestrator/faq/)
- [Yeachan-Heo/oh-my-claudecode](https://github.com/Yeachan-Heo/oh-my-claudecode)
- [conductor-oss/conductor](https://github.com/conductor-oss/conductor)
- [jayminwest/overstory](https://github.com/jayminwest/overstory)
- [Overstory STEELMAN.md](https://github.com/jayminwest/overstory/blob/main/STEELMAN.md)
- [LangGraph Plan-and-Execute](https://blog.langchain.com/planning-agents/)
- [Multi-Agent Workflows Often Fail (GitHub Blog)](https://github.blog/ai-and-ml/generative-ai/multi-agent-workflows-often-fail-heres-how-to-engineer-ones-that-dont/)
- [AI Agents Planning in 2026](https://gleecus.com/blogs/ai-agents-planning-2026/)
- [IBM: What is AI Agent Planning](https://www.ibm.com/think/topics/ai-agent-planning)
- [Plan-and-Act: Improving Planning of Agents for Long-Horizon Tasks](https://arxiv.org/html/2503.09572v3)
- [Shipyard: Multi-agent orchestration for Claude Code in 2026](https://shipyard.build/blog/claude-code-multi-agent/)
- [Multi-Agent Solution: Plan, Execute, Re-Plan Process](https://medium.com/@nayan.j.paul/building-a-multi-agent-based-auto-recursive-plan-execute-re-plan-process-4f17a270078c)
