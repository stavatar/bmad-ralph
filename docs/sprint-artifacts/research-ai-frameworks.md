# Research: Adaptive Planning & Feedback Loops in AI Agent Frameworks

**Дата**: 2026-03-15
**Цель**: Исследование механизмов replanning, feedback loops, escalation и structured output в 6 ведущих AI agent frameworks. Применимость к bmad-ralph (Go CLI, orchestrating Claude Code sessions).

---

## 1. LangGraph (LangChain)

**Репозиторий**: [langchain-ai/langgraph](https://github.com/langchain-ai/langgraph)
**Тип**: Low-level orchestration framework, stateful cyclic graphs

### Архитектура

LangGraph моделирует agent workflows как **циклические графы** (в отличие от DAG в LangChain). Узлы (nodes) -- это функции, edges -- переходы между ними. Состояние (state) -- типизированный объект (TypedDict или Pydantic BaseModel), который передается между узлами.

### Plan-and-Execute паттерн

Ключевой паттерн для adaptive planning:

```
START -> planner -> agent -> replan -> (agent | END)
```

- **Planner node**: генерирует структурированный план (список шагов) из пользовательской цели
- **Agent node**: выполняет текущий шаг плана с доступом к tools
- **Replan node**: получает `past_steps` (накопленные результаты) и решает -- обновить оставшийся план или завершить

Conditional edge функция `should_end` проверяет: если `state["response"]` заполнен -- END, иначе -- обратно к agent.

### Feedback от execution к planning

**Да, явный.** Replan node видит ВСЕ предыдущие шаги с их результатами (`past_steps`). Это полноценный feedback loop: execution результаты напрямую влияют на следующий план. При failure (network timeout, unexpected API response) граф возвращается к replan node для корректировки стратегии.

### Механизм "не могу"

Нет явного "не могу" протокола. Agent сообщает о failure через state -- replan node видит ошибку в `past_steps` и может:
- Переформулировать шаг
- Пропустить шаг
- Завершить с partial result

### Structured output

**Pydantic BaseModel** как state schema. Валидация автоматическая между узлами. `.with_structured_output()` для LLM вызовов. Проблема: при ошибке валидации stack trace не показывает, какой node сломался (известный issue #1978).

### Human-in-the-loop / Escalation

**`interrupt()` функция** -- пауза выполнения внутри node с JSON-serializable payload. Состояние сохраняется через checkpointer. Человек может:
- Approve/reject шаг
- Отредактировать state
- Возобновить с измененного checkpoint

Также: static breakpoints через `interrupt_before` / `interrupt_after` при компиляции графа.

### Judge/Critic agent

Не встроен как паттерн. Реализуется как отдельный node в графе с conditional edge. Self-correcting agents: валидация output -> conditional edge -> retry node при ошибке.

### Ключевые идеи для bmad-ralph

- **Циклический граф с replan node** -- прямая аналогия с review-execute циклом ralph
- **past_steps как feedback** -- ralph уже делает это через review-findings.md
- **Checkpoint/resume** -- ralph имеет session persistence, но не checkpoint на уровне шагов
- **interrupt()** -- аналог gate prompt в ralph

---

## 2. CrewAI

**Репозиторий**: [crewAIInc/crewAI](https://github.com/crewAIInc/crewAI)
**Тип**: High-level multi-agent framework, role-based crews

### Архитектура

Crew = набор agents с roles, каждый выполняет tasks. Три process типа:
- **Sequential** -- задачи по порядку
- **Hierarchical** -- manager agent распределяет и контролирует
- **Consensual** (экспериментальный)

### Hierarchical Process и Manager Agent

Manager agent координирует workflow, делегирует задачи worker agents, валидирует результаты. **Проблема (2025)**: в реальности manager часто не делегирует, а выполняет задачи сам через свои tools -- hierarchical process ведет себя как sequential.

**Решение сообщества**: custom manager agent с explicit step-wise instructions:
1. Получить triage result
2. Conditionally вызвать нужных agents
3. Синтезировать outputs
4. Terminate в нужной точке

### Feedback от execution к planning

**Через guardrails.** Task guardrails -- валидация output после выполнения:
- **Function-based**: Python функция с custom логикой валидации
- **LLM-based**: natural language описание критериев

При провале guardrail -- retry с `guardrail_max_retries`. Депрекирован `max_retries`, заменен на `guardrail_max_retries`.

### Механизм "не могу"

**Нет формального протокола.** Если agent не справляется:
- Guardrail ловит невалидный output и retry
- После исчерпания retries -- exception
- Escalation agent паттерн: support agent -> escalation agent для сложных задач
- `human_input=True` на task -- запрос человеку

### Structured output

**Pydantic models** через `output_pydantic` на Task. CrewAI встраивает formatting instructions в agent prompt. При провале валидации -- retry с более четкими инструкциями. Также `output_json` для JSON schema.

### Escalation protocol

Встроенного нет. Реализуется через:
- `allow_delegation=True/False` на agents
- Custom manager с routing логикой
- `human_input=True` на критических tasks

### Judge/Critic agent

Нет встроенного. Реализуется как отдельный agent в crew с review task после основного.

### Ключевые идеи для bmad-ralph

- **Guardrails как post-execution validation** -- аналог review phase в ralph, но формализованнее
- **guardrail_max_retries** -- ralph имеет MaxIterations, но guardrails дают per-task retry
- **Проблема manager delegation** -- предостережение: оркестратор должен иметь explicit instructions, не полагаться на "умный" routing

---

## 3. AutoGPT

**Репозиторий**: [Significant-Gravitas/AutoGPT](https://github.com/Significant-Gravitas/AutoGPT)
**Тип**: Autonomous agent, self-prompting loop

### Архитектура

Фундаментальный цикл:
```
Goal Definition -> Task Breakdown -> Self-Prompting/Reasoning -> Tool Use -> Reflection -> Iteration
```

Task Creation Agent разбивает high-level цели на actionable task lists.

### Self-Criticism Loop

**Ключевой механизм**: после каждого шага agent:
1. Оценивает outcome
2. Запускает internal reflection (диагностика failure points)
3. Обновляет стратегию
4. Продолжает или корректирует план

**Проблема**: self-criticism -- самая хрупкая часть. Качество полностью зависит от LLM. Агент может:
- Корректно course-correct
- Или застрять в repetitive token-wasting loop

### Feedback от execution к planning

**Да, через self-prompting loop.** Agent генерирует prompts для себя, ревьюит prior actions и outcomes, определяет следующий шаг. Dynamic task creation: при обнаружении новых подзадач agent добавляет их в task list.

### Механизм "не могу"

**Implicit через reflection.** Если progress stalls или unexpected results -- agent запускает internal reflection, пытается диагностировать и обновить стратегию. Нет явного "escalate to orchestrator" -- agent автономен.

### Structured output

Agent Protocol стандарт (AI Engineer Foundation) -- JSON Schema для function calling. Structured data для tool invocation. Но output самого agent -- свободный текст с internal reasoning.

### Escalation protocol

**Нет формального.** Рекомендация 2025: AutoGPT лучше работает как semi-autonomous orchestrator с human-in-the-loop checkpoints, а не как fully hands-off agent.

### Judge/Critic agent

**Встроен как self-criticism**, но это self-critique, не отдельный agent. Один agent и критикует, и исполняет -- bias к подтверждению своих решений.

### Ключевые идеи для bmad-ralph

- **Self-criticism как anti-pattern** -- ralph правильно разделяет executor и reviewer
- **Token-wasting loop** -- ralph защищен MaxIterations и budget tracking
- **Dynamic task creation** -- потенциально полезно для epic planning (добавление подзадач на лету)

---

## 4. Maestro Gemini

**Репозиторий**: [josstei/maestro-gemini](https://github.com/josstei/maestro-gemini)
**Тип**: Multi-agent orchestration extension для Gemini CLI, 12 subagents

### Архитектура

**TechLead** оркестратор координирует 12 специализированных subagents:
- Architect, Coder, Debugger, Security-engineer, Performance tester, Doc-writer, Code-reviewer и др.
- Каждый subagent получает только tools, необходимые для его роли (least-privilege)

### 4-Phase Workflow

1. **Design** -- Guided Design Dialogue: structured requirements gathering с multiple-choice вопросами
2. **Plan** -- Automated Planning: фазы с dependencies, agent assignments, parallelization opportunities
3. **Execute** -- Parallel dispatch: независимые фазы запускаются параллельно через `parallel-dispatch.js`
4. **Complete** -- Code-reviewer pass обязателен; блокирует на Critical/Major findings

### Feedback от execution к planning

**Да, через state tracking и remediation loops.**

Состояние отслеживается в `<MAESTRO_STATE_DIR>/state/active-session.md`:
- Phase status: `pending | in_progress | completed | failed | skipped`
- Error tracking: per-phase error logs с retry counts и resolution records
- Token usage: per-agent, per-phase metrics
- File manifest: created/modified/deleted файлы по фазам

**Remediation loop**: Phase 4 (Complete) блокирует на unresolved Critical/Major findings от code-reviewer. Subagent исправляет -> reviewer проверяет снова.

### Механизм "не могу"

**AfterAgent hook** валидирует output каждого subagent:
- Проверяет наличие Task Report и Downstream Context в handoff report
- При malformed output -- **один retry**
- Phase status -> `failed` при невозможности завершить

### Structured output

**YAML frontmatter** (machine-readable) + **Markdown body** (human-readable) для всех state файлов. Structured session persistence.

### Escalation protocol

TechLead как оркестратор принимает решения при failure:
- Retry subagent
- Skip phase (status = `skipped`)
- Block на remediation loop (code review)
- Error logs с retry counts для audit

### Judge/Critic agent

**Code-reviewer subagent** -- выделенный judge в Phase 4:
- Severity-classified findings (Critical/Major/Minor)
- Блокирует completion на Critical/Major
- Remediation loop до resolution

### Ключевые идеи для bmad-ralph

- **YAML state tracking** -- bmad-ralph может использовать structured YAML для session state (сейчас plain text)
- **Per-phase error logs с retry counts** -- прямо применимо к ralph metrics
- **Remediation loop в Phase 4** -- аналог review-execute цикла ralph, но с severity classification
- **AfterAgent hook для валидации handoff** -- ralph может валидировать output формат между фазами
- **Parallel dispatch** -- ralph сейчас sequential; Maestro показывает как параллелизировать независимые фазы

---

## 5. Microsoft AutoGen

**Репозиторий**: [microsoft/autogen](https://github.com/microsoft/autogen)
**Тип**: Multi-agent conversation framework (в maintenance mode с 2025, переход на Microsoft Agent Framework)

### Архитектура

Agents общаются через conversations. Ключевые patterns:
- **Two-agent chat**: AssistantAgent + UserProxyAgent
- **Group chat**: несколько agents, speaker selection через LLM
- **Nested chat**: reviewer agents внутри critic agent
- **Swarm**: agent handoffs по условиям

### Speaker Selection и Routing

**SelectorGroupChat**: LLM анализирует conversation context + agent descriptions для выбора следующего speaker. Custom `selector_func` позволяет override. Проблема: speaker selection может зациклиться или выбрать неправильного agent.

### Feedback от execution к planning

**Через conversation history.** Все agents видят shared context. Reflection pattern: agent выполняет задачу -> critic agent дает feedback -> agent улучшает.

**Nested chat**: critic agent содержит вложенных reviewer agents, каждый проверяет свой аспект.

### Механизм "не могу" / Stuck detection

**Termination conditions** (не detection как таковой):
- `MaxMessageTermination(N)` -- лимит сообщений
- `TextMentionTermination("TERMINATE")` -- ключевое слово
- `TokenUsageTermination` -- лимит токенов
- `TimeoutTermination(seconds)` -- таймаут
- `HandoffTermination(target)` -- передача управления
- `ExternalTermination` -- программный контроль извне

Условия комбинируются через AND/OR. **Нет автоматического stuck detection** -- нужны custom termination conditions.

### Human-in-the-loop

**UserProxyAgent** с `human_input_mode`:
- `ALWAYS` -- спрашивать каждый раз
- `TERMINATE` -- спрашивать при завершении
- `NEVER` -- полная автономия

**HandoffTermination** + restart: пауза group chat, возврат контроля приложению, restart с user input.

State persistence через `save_state()` / `load_state()`.

### Structured output

Нет жесткой structured output схемы. Communication через natural language messages. Function calling через tool definitions.

### Judge/Critic agent

**Встроен как паттерн:**
- **Reflection**: agent -> critic -> agent (улучшение)
- **Nested chat**: critic содержит несколько reviewer agents
- **Two-agent debate**: adversarial agents проверяют друг друга

Critic agent -- AssistantAgent с system message для evaluation. Feedback от critic идет обратно к original agent.

### Ключевые идеи для bmad-ralph

- **Termination conditions** -- ralph использует MaxIterations и budget, AutoGen дает больше гранулярности
- **Nested chat для review** -- один reviewer вызывает несколько sub-reviewers (code quality, test coverage, etc.)
- **Critic как отдельный agent** -- ralph разделяет executor/reviewer, AutoGen формализует это через reflection pattern
- **HandoffTermination** -- аналог gate prompt с explicit handoff target

---

## 6. MetaGPT

**Репозиторий**: [FoundationAgents/MetaGPT](https://github.com/FoundationAgents/MetaGPT)
**Тип**: Software company simulation, SOP-driven multi-agent framework

### Архитектура

Симулирует software company с 5 ролями:
1. **Product Manager** -- PRD (Product Requirements Document)
2. **Architect** -- System design, API specs, data structures
3. **Project Manager** -- Task breakdown, task allocation
4. **Engineer** -- Code generation
5. **QA Engineer** -- Test cases, code review, bug fixing

### Structured Communication (ключевое отличие)

**MetaGPT НЕ использует natural language для inter-agent communication.** Вместо этого:
- **Shared Message Pool** -- publish-subscribe модель
- Каждый agent публикует **structured artifacts**: PRD, design docs, API specs, code, test cases
- Agents подписываются на сообщения по role profile
- Architect смотрит только PRD от PM, Engineer -- design от Architect и tasks от PM

Это **кардинальное отличие** от всех других фреймворков -- structured documents вместо conversation.

### Feedback от execution к planning

**Executable Feedback Mechanism**:
1. Engineer генерирует код
2. Код запускается и проверяется на ошибки
3. При ошибках -- Engineer сверяется с PRD, system design и code files из памяти
4. Итеративная отладка с использованием execution history

Улучшение: +4.2% на HumanEval, +5.4% на MBPP при использовании executable feedback.

### Механизм "не могу"

**Нет явного escalation протокола "impossible".** Workflow линейный:
```
PM -> Architect -> Project Manager -> Engineer -> QA Engineer
```

При ошибках Engineer:
- Запускает executable feedback loop (compile, run tests, fix)
- Сверяется с memory (past execution и debugging history)
- Итеративно исправляет, но не эскалирует обратно к Architect

QA Engineer:
- Пишет тесты, находит баги
- Feedback идет обратно к Engineer
- Но НЕ эскалирует к PM/Architect если design фундаментально неверный

**Ограничение**: нет upward escalation. Если Architect создал невозможный design, Engineer будет бесконечно пытаться реализовать.

### Structured output

**Максимально structured из всех фреймворков:**
- PRD document (structured)
- System design с API specs
- Flowcharts и interface specifications
- Task list с dependencies
- Code files
- Test cases

### SOP (Standard Operating Procedures)

MetaGPT кодирует SOPs в prompt sequences. Каждая роль следует формализованной процедуре. Intermediate structured outputs верифицируются перед передачей следующей роли.

### Judge/Critic agent

**QA Engineer** -- встроенный judge:
- Пишет test cases
- Проводит code review
- Находит и исправляет баги
- Executable verification (запуск тестов)

Но QA Engineer -- в конце pipeline, не может повлиять на design decisions.

### Ключевые идеи для bmad-ralph

- **Structured artifacts вместо natural language** -- ralph может формализовать communication между фазами (JSON/YAML вместо markdown)
- **Executable feedback** -- ralph уже запускает тесты, но MetaGPT формализует compile-run-fix loop
- **Отсутствие upward escalation** -- ПРЕДОСТЕРЕЖЕНИЕ: ralph тоже не эскалирует к planning при design failures
- **SOP как prompt sequences** -- ralph prompts уже SOP-like, но MetaGPT делает это явно
- **Publish-subscribe message pool** -- потенциально для multi-session ralph координации

---

## Сравнительная таблица

| Аспект | LangGraph | CrewAI | AutoGPT | Maestro Gemini | AutoGen | MetaGPT |
|--------|-----------|--------|---------|----------------|---------|---------|
| **Feedback execution->planning** | Replan node с past_steps | Guardrails + retry | Self-criticism loop | YAML state + remediation | Conversation history | Executable feedback |
| **"Не могу" протокол** | State-based, implicit | Exception после retries | Self-reflection | Phase status=failed | Termination conditions | Нет (iterate forever) |
| **Structured output** | Pydantic state | Pydantic на tasks | Agent Protocol JSON | YAML+Markdown | Natural language | Documents + artifacts |
| **Escalation** | interrupt() -> human | human_input=True | Semi-autonomous | TechLead decides | HandoffTermination | Нет upward |
| **Judge/Critic agent** | Custom node | Custom agent | Self-critique | Code-reviewer subagent | Reflection/Nested chat | QA Engineer |
| **Cycle detection** | Cyclic graphs native | Нет | Max iterations | Phase status tracking | Max messages | Нет |

---

## Кто использует отдельный Judge/Critic agent?

| Framework | Тип Critic | Отдельный agent? | Structured feedback? |
|-----------|-----------|-------------------|---------------------|
| **LangGraph** | Custom node | Да (user-defined) | Через state schema |
| **CrewAI** | Guardrail или agent | Guardrail = не agent; отдельный reviewer agent = да | Pydantic validation |
| **AutoGPT** | Self-critique | **Нет** -- тот же agent | Free text |
| **Maestro Gemini** | Code-reviewer | **Да** -- выделенный subagent | Severity-classified findings |
| **AutoGen** | Critic/Reflection | **Да** -- AssistantAgent с critic role | Natural language + nested reviewers |
| **MetaGPT** | QA Engineer | **Да** -- отдельная роль | Test cases + executable verification |

**Вывод**: 4 из 6 фреймворков используют отдельного judge/critic agent. AutoGPT -- единственный с чистым self-critique (и это его слабость). Maestro Gemini наиболее близок к ralph по архитектуре (code-reviewer с severity, remediation loop).

---

## Выводы для bmad-ralph

### Что ralph уже делает хорошо

1. **Разделение executor/reviewer** -- подтверждено как best practice всеми фреймворками
2. **MaxIterations как safety net** -- аналог termination conditions в AutoGen
3. **Review-findings.md как structured feedback** -- аналог past_steps в LangGraph
4. **Gate prompt как human-in-the-loop** -- аналог interrupt() в LangGraph

### Что можно улучшить (не реализовывать сейчас -- бэклог)

1. **Severity classification в findings** (Maestro pattern): Critical/Major/Minor вместо flat list -- позволяет приоритизировать retry
2. **Per-phase error tracking с retry counts** (Maestro pattern): structured YAML вместо plain log
3. **Guardrail-style post-execution validation** (CrewAI pattern): формальная валидация output формата между фазами
4. **Upward escalation protocol**: когда executor обнаруживает design-level проблему -- эскалировать к planner (MetaGPT этого не делает, и это их слабость)
5. **Nested review** (AutoGen pattern): основной reviewer вызывает sub-reviewers для разных аспектов (code quality, test coverage, security)
6. **AfterAgent hook для handoff validation** (Maestro pattern): проверка что output содержит required fields перед передачей следующей фазе
7. **Checkpoint/resume на уровне шагов** (LangGraph pattern): восстановление не с начала task, а с последнего успешного шага

### Ключевой инсайт

**Maestro Gemini** -- наиболее архитектурно близкий к bmad-ralph фреймворк:
- TechLead = ralph orchestrator
- 4-phase workflow = plan -> execute -> review -> complete
- Code-reviewer subagent с severity = ralph reviewer
- YAML state tracking = ralph session/metrics
- Remediation loop = ralph review-execute cycle

Разница: Maestro поддерживает параллельный dispatch и structured YAML state; ralph -- sequential с plain text.

---

## Источники

### LangGraph
- [LangGraph AI Framework 2025: Architecture Guide](https://latenode.com/blog/ai-frameworks-technical-infrastructure/langgraph-multi-agent-orchestration/langgraph-ai-framework-2025-complete-architecture-guide-multi-agent-orchestration-analysis)
- [LangGraph Explained (2026 Edition)](https://medium.com/@dewasheesh.rana/langgraph-explained-2026-edition-ea8f725abff3)
- [Plan-and-Execute with LangGraph (2026)](https://python.plainenglish.io/built-with-langgraph-33-plan-execute-ea64377fccb1)
- [Plan-and-Execute Agents Blog](https://blog.langchain.com/planning-agents/)
- [LangGraph Interrupts Documentation](https://docs.langchain.com/oss/python/langgraph/interrupts)
- [Structured Output and Self-Correcting Agents](https://machinelearningplus.com/gen-ai/langgraph-structured-output-validation-self-correcting/)
- [Human-in-the-Loop with interrupt()](https://blog.langchain.com/making-it-easier-to-build-human-in-the-loop-agents-with-interrupt/)

### CrewAI
- [Hierarchical Process Documentation](https://docs.crewai.com/en/learn/hierarchical-process)
- [Why CrewAI's Manager-Worker Architecture Fails](https://towardsdatascience.com/why-crewais-manager-worker-architecture-fails-and-how-to-fix-it/)
- [Task Guardrails in CrewAI](https://www.analyticsvidhya.com/blog/2025/11/introduction-to-task-guardrails-in-crewai/)
- [CrewAI Tasks Documentation](https://docs.crewai.com/en/concepts/tasks)
- [Process Types - DeepWiki](https://deepwiki.com/crewAIInc/crewAI/2.4-process-types)

### AutoGPT
- [AutoGPT: Deep Dive, Use Cases & Best Practices 2025](https://axis-intelligence.com/autogpt-deep-dive-use-cases-best-practices/)
- [AutoGPT Review 2025](https://sider.ai/blog/ai-tools/autogpt-review-is-autonomous-ai-ready-for-real-work-in-2025)
- [AI Agents 2025: AutoGPT and CrewAI Struggle with Autonomy](https://dev.to/dataformathub/ai-agents-2025-why-autogpt-and-crewai-still-struggle-with-autonomy-48l0)
- [What is AutoGPT - IBM](https://www.ibm.com/think/topics/autogpt)

### Maestro Gemini
- [GitHub: josstei/maestro-gemini](https://github.com/josstei/maestro-gemini)
- [maestro-gemini: What Developers Need to Know](https://gitgems.app/repo/josstei/maestro-gemini)

### Microsoft AutoGen
- [AutoGen Multi-agent Conversation Framework](https://microsoft.github.io/autogen/0.2/docs/Use-Cases/agent_chat/)
- [Human-in-the-Loop Documentation](https://microsoft.github.io/autogen/stable//user-guide/agentchat-user-guide/tutorial/human-in-the-loop.html)
- [Termination Conditions](https://microsoft.github.io/autogen/stable//user-guide/agentchat-user-guide/tutorial/termination.html)
- [SelectorGroupChat Documentation](https://microsoft.github.io/autogen/stable//user-guide/agentchat-user-guide/selector-group-chat.html)
- [AI Agentic Design Patterns with AutoGen - DeepLearning.AI](https://www.deeplearning.ai/short-courses/ai-agentic-design-patterns-with-autogen/)

### MetaGPT
- [GitHub: FoundationAgents/MetaGPT](https://github.com/FoundationAgents/MetaGPT)
- [MetaGPT Paper (ICLR 2024)](https://arxiv.org/html/2308.00352v6)
- [What is MetaGPT - IBM](https://www.ibm.com/think/topics/metagpt)
- [MetaGPT-style Software Team Agents](https://atoms.dev/insights/metagpt-style-software-team-agents-foundations-architecture-applications-and-performance-trends/7e48a158cab643e4b8ea7157286a92f2)
- [Multi-agent PRD automation with MetaGPT](https://www.ibm.com/think/tutorials/multi-agent-prd-ai-automation-metagpt-ollama-deepseek)

### Cross-Framework Analysis
- [Agent-as-a-Judge Evaluation (2025)](https://arxiv.org/html/2508.02994v1)
- [Building Resilient Multi-Agent Reasoning Systems 2026](https://medium.com/@nraman.n6/building-resilient-multi-agent-reasoning-systems-a-practical-guide-for-2026-23992ab8156f)
- [Agentic AI Design Patterns 2026](https://medium.com/@dewasheesh.rana/agentic-ai-design-patterns-2026-ed-e3a5125162c5)
- [AI Agent Framework Landscape 2025](https://medium.com/@hieutrantrung.it/the-ai-agent-framework-landscape-in-2025-what-changed-and-what-matters-3cd9b07ef2c3)
- [Top 7 Agentic AI Frameworks 2026](https://www.alphamatch.ai/blog/top-agentic-ai-frameworks-2026)
