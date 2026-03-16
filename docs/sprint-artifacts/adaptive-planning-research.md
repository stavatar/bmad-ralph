# Исследование: Reactive Replanning в AI-оркестрации

> Дата: 2026-03-15 | Автор: Claude Opus 4.6 (исследование через WebSearch)
> Контекст: Ralph генерирует epic-plan однократно, выполняет задачи волнами. При изменении
> зависимостей (напр. Prisma 6 -> 7.5) задачи становятся невыполнимыми. Нужен механизм:
> обнаружить -> адаптировать план -> продолжить без потери прогресса.

---

## Часть I: Ландшафт решений

### 1. Augment Intent — "Living Specification"

**Архитектура:** три агента — Coordinator, Implementor (6 специализаций), Verifier.
Центральное понятие — "living spec", самоподдерживающийся документ, служащий единственным
источником правды о целях проекта, задачах, выполненной работе и решениях.

**Как обнаруживается устаревание:**
- Когда Implementor-агент меняет API в одном сервисе, spec отражает это изменение немедленно.
- Verifier проверяет результаты против spec и флагает несоответствия.
- Spec обновляется автоматически по мере того, как код меняется.

**Кто принимает решение о replanning:**
- Coordinator анализирует кодовую базу через Context Engine, разбивает spec на задачи,
  определяет зависимости, планирует волны (waves), назначает агентов по типу задач.
- При изменении requirements обновления **propagate ко всем активным агентам** без рестарта.

**Сохранение прогресса:** living spec трекает какие сервисы обновлены, какие интерфейсы
изменились, какие downstream consumers нужно модифицировать. Прогресс зафиксирован в spec.

**Релевантность для Ralph:**
- Паттерн "spec как mutable document of record" напрямую применим.
- Ralph уже имеет `sprint-tasks.md` и `epic-plan.yaml` — потенциальные living specs.
- Ключевая разница: Intent использует полноценный Context Engine (анализ всей кодовой базы),
  Ralph ограничен контекстным окном Claude Code.

### 2. Zencoder Zenflow — "Spec Anchoring + Cross-Model Verification"

**Архитектура:** Zenflow = мозг (решает что и как), Zencoder = движок (пишет/тестирует код).
Четыре столпа: Structured AI Workflows, Spec-Driven Development, Multi-Agent Verification,
параллельное исполнение.

**Обнаружение устаревания:**
- "Spec anchoring" — агенты привязаны к эволюционирующим техническим спецификациям.
- Ошибки ловятся **на уровне spec, до написания кода**, сокращая rework.
- "Iteration drift" — термин Zencoder для ситуации когда AI-код уходит от оригинального замысла.

**Cross-model verification:**
- "Committee approach" — разные модели верифицируют работу друг друга (Claude критикует
  код, написанный GPT, и наоборот).
- Адаптация сложности процесса: система автоматически подстраивается под уровень мониторинга
  и сложность задачи.

**Шаблоны workflow:** Trigger -> Context -> Action -> Verification -> Artifact.
Каждый шаблон включает verification gates и генерацию артефактов.

**Релевантность для Ralph:**
- Ralph уже реализует RED/GREEN/VERIFY цикл через execute -> review -> gate.
- Spec anchoring = аналог текущего `spec-anchoring` в planner v3.
- Cross-model verification интересен, но Ralph привязан к Claude Code.

### 3. Microsoft Magentic-One — "Ledger Pattern"

**Архитектура:** Orchestrator + 4 специализированных агента (WebSurfer, FileSurfer, Coder,
Computer Terminal). Двухуровневый цикл управления.

**Обнаружение и replanning через Ledger:**
- **Task Ledger** (outer loop): факты, предположения, план. Обновляется при обнаружении
  несоответствий.
- **Progress Ledger** (inner loop): текущий прогресс, назначение задач агентам.
  Self-reflection на каждом шаге.

**Механизм восстановления:**
1. Inner loop проверяет прогресс на каждом шаге.
2. Если прогресс не обнаружен — идентификация что пошло не так и какая новая информация получена.
3. Outer loop обновляет Task Ledger, пересматривает план, запускает новый цикл inner loop.
4. Counter-based budget ограничивает количество попыток восстановления.

**Релевантность для Ralph:**
- **Двухуровневый ledger — ближайший аналог того, что нужно Ralph.**
- Task Ledger ~ `epic-plan.yaml` + accumulated knowledge.
- Progress Ledger ~ `sprint-tasks.md` статусы.
- Inner/outer loop ~ execute-review/wave-replanning.
- Counter budget ~ существующий `maxIterations` в Ralph.

### 4. Goosetown (Block) — "Beads + Town Wall"

**Архитектура:** Orchestrator разбивает работу на фазы (research -> build -> review),
запускает параллельные делегаты ("flocks"). Координация через Town Wall.

**Обнаружение проблем:**
- **Town Wall** — append-only лог, куда каждый агент постит свои действия и находки.
  Обеспечивает real-time awareness между фазами.

**Сохранение прогресса:**
- **Beads** — Git-based local issue tracker. Orchestrator создает issues, делегаты обновляют.
  Если сессия падает, следующий агент подхватывает "bead" и продолжает работу.

**Релевантность для Ralph:**
- Town Wall ~ append-only knowledge log (аналог LEARNINGS).
- Beads ~ checkpointed task state с recovery.
- Ralph уже имеет resume-on-rerun, но Beads дают более гранулярный tracking.

### 5. Maestro Gemini — "4-Phase + Resume"

**Архитектура:** TechLead orchestrator + 12 специализированных субагентов.
4 фазы: Design -> Plan -> Execute -> Complete.

**Механизмы:**
- Parallel dispatch: независимые фазы выполняются параллельно через native subagent scheduler.
- Session persistence: YAML/Markdown файлы для возобновления.
- Error retries: встроенные повторы при ошибках.
- Mandatory gate references: все entry points (orchestration, execution, resume) проходят gates.

**Релевантность для Ralph:**
- Resumable sessions через файлы — точно то, что Ralph делает.
- Gate references — Ralph уже имеет human gates.
- Нет явного механизма "tail replan".

---

## Часть II: LLM-фреймворки для orchestration

### 6. LangGraph — "Plan-and-Execute с Replanner"

**Архитектура:** граф-based state machine с поддержкой циклов, условных переходов,
checkpoints. Ключевое отличие от DAG — поддержка произвольных циклов.

**Plan-and-Execute паттерн (эталонная реализация):**

```
State = {
  input: string,          // изначальная задача
  plan: Step[],           // текущий план
  past_steps: (Step, Result)[], // выполненные шаги + результаты
  response: string        // финальный ответ (или null)
}

Graph:
  planner -> executor -> replanner -> [executor | END]
```

**Replanner — ключевой компонент:**
- Получает: оригинальный input, текущий план, past_steps с результатами.
- Решает: (a) план завершен — вернуть response, или (b) план нуждается в корректировке —
  вернуть новый список шагов.
- Replanner видит **всю историю** (past_steps), включая ошибки, и может учесть их.

**Стратегии replanning:**
- **Replanning threshold:** триггер после N последовательных неудач или когда результат
  шага противоречит предположениям плана.
- **Human-in-the-loop checkpoints:** через механизм `interrupt` LangGraph.
- **Plan versioning:** возможность отката к предыдущей версии плана.
- **Cycle counter:** ограничение на количество циклов для защиты от runaway costs.

**Это наиболее формализованный паттерн replanning в экосистеме.**

### 7. CrewAI — "Hierarchical Manager + Planning Agent"

**Архитектура:** Manager agent (автоматический или кастомный) + Worker agents.
Опциональный Planning agent создает step-by-step план перед выполнением.

**Planning:**
- Planning agent создает общий roadmap, shared между всеми агентами.
- В hierarchical mode manager динамически создает задачи и назначает их.
- Shared memory позволяет агентам использовать результаты друг друга.

**Ограничения:**
- Документированные проблемы: manager не эффективно координирует агентов,
  выполняет задачи последовательно вместо интеллектуальной маршрутизации.
- Нет явного механизма replanning при обнаружении невыполнимости задачи.

### 8. AutoGPT / BabyAGI — "Dynamic Task Queue"

**BabyAGI — оригинальный паттерн:**
1. **Task Creation Agent** — создает новые задачи на основе результатов.
2. **Prioritization Agent** — переупорядочивает список по важности.
3. **Execution Agent** — выполняет top-priority задачу.

**Цикл:** Execute -> Analyze result -> Create new tasks -> Reprioritize -> Execute.

**Ключевое свойство:** задача может порождать дочерние задачи. Список задач —
**динамическая очередь**, не фиксированный план.

**AutoGPT:**
- Flexible action sequences для автономных workflow.
- Но тенденция "push forward with impossible tasks rather than escalate"
  (Devin имеет ту же проблему).

**Релевантность для Ralph:**
- BabyAGI ближе всего к идее "tail replan" — после каждого выполнения оставшийся
  план пересматривается.
- Но BabyAGI оперирует микро-задачами, а Ralph — крупными stories.

---

## Часть III: Workflow/Pipeline системы

### 9. Temporal.io — "Signals + Continue-As-New"

**Подход к изменению requirements mid-flight:**

- **Signals:** позволяют отправить внешнее событие в работающий Workflow.
  Workflow может обновить внутреннее состояние и изменить поведение.
- **Continue-As-New:** workflow очищает Event History и стартует заново
  с последним актуальным состоянием, сохраняя тот же Workflow ID.
- **Worker Versioning:** старые Workers выполняют старые code paths,
  новые Workers — новые. Миграция workflow между версиями.
- **Patching:** добавление branches в код, привязанных к конкретным ревизиям.
  Новые Workflow Executions идут по новому пути, in-progress — по старому.

**Механизм replay protection:**
- Event History хранит все Commands.
- При replay, Commands сравниваются с историей — если совпадают, execution продолжается.
- Replay testing: запуск старых Histories против нового кода для проверки совместимости.

**Релевантность для Ralph:**
- Signal ~ "обнаружена проблема, нужен replan".
- Continue-As-New ~ "сбросить контекст, сохранив прогресс" (аналог нового claude session).
- Patching ~ "волна 3 выполняется по новому плану, волны 1-2 уже завершены".
- **Replay protection отсутствует в Ralph** — потенциально полезная идея для проверки
  совместимости нового плана с уже выполненными задачами.

### 10. Argo Workflows — "DAG + Retry + Conditional"

**Механизмы:**
- DAG-структура задач с явными зависимостями.
- Retry policies на уровне отдельных шагов или всего workflow (85% -> 99% success rate).
- Conditional branching через conditional templates.
- Python templates (2026) для программной генерации DAG.

**Ограничения:**
- Структура DAG фиксирована в YAML — нет dynamic task generation как первоклассной фичи.
- Не предназначен для replanning — скорее для retry и conditional paths.

### 11. Apache Airflow — "Dynamic Task Mapping"

**Dynamic Task Mapping:**
- Создание задач в runtime на основе данных, но структура DAG не меняется.
- `.expand()` создает множество экземпляров одного узла (не новые узлы).
- "Changing the structure of DAG at runtime is simply not possible."

**Partial rerun:**
- Поддерживает очистку/перезапуск отдельных задач.
- Catchup mode для пропущенных интервалов.

**Ограничения:**
- DAG = статическая структура. Динамическое создание новых типов задач невозможно.
- Не подходит для сценария "пересмотреть оставшиеся задачи".

### 12. Bazel/Buck2 — "Skyframe Incremental Invalidation"

**Bazel (Skyframe):**
- **Bottom-up invalidation:** при изменении input файлов все транзитивно зависимые
  узлы помечаются dirty и propagate вверх по графу зависимостей.
- **Change pruning:** если после пересборки dirty узла значение не изменилось,
  downstream зависимости "воскрешаются" (не пересобираются).
- Полный data flow graph от inputs к outputs — инвалидируется только минимальное
  необходимое подмножество.

**Buck2:**
- Единый граф (без разделения на target graph / action graph).
- Dynamic dependencies на уровне actions (статический граф на уровне targets).
- Incremental actions: output предыдущей сборки как input новой.
- Depfile tracking: точное отслеживание реально использованных inputs.

**Релевантность для Ralph:**
- **Skyframe invalidation — прямая аналогия для "tail replan".**
  Если зависимость изменилась (Prisma 6 -> 7.5), все задачи, транзитивно зависящие
  от этой библиотеки, помечаются dirty и нуждаются в пересмотре.
- Change pruning: если задача "настроить ORM" дает тот же результат при Prisma 7.5,
  downstream задачи не нуждаются в replanning.
- Ralph мог бы реализовать dependency tracking между задачами для точной инвалидации.

### 13. Nx/Turborepo — "Affected + Cache Invalidation"

**Nx:**
- `nx affected` — вычисляет какие проекты затронуты изменениями (аналогия с PR scope).
- Topological sorting задач по зависимостям.

**Turborepo:**
- Task Graph на основе конфигурации + структуры репозитория.
- Tarjan's algorithm для обнаружения циклических зависимостей.
- Cache invalidation при изменении relevant source files.

**Релевантность:** "affected" computation = определение scope replanning.

---

## Часть IV: Дополнительные инструменты

### 14. Devin AI — "Interactive Planning + Dynamic Re-planning"

- Devin v3.0 (2026): поддержка dynamic re-planning — при roadblock изменяет стратегию
  без вмешательства человека.
- Devin v2.0: Devin Wiki (авто-индексация репозиториев) + Interactive Planning
  (валидация подхода перед execution).
- **Проблема:** тенденция "push forward with impossible tasks" вместо эскалации.
  Низкий процент завершения сложных end-to-end задач.

### 15. ReAct vs Plan-and-Execute

| Аспект | ReAct | Plan-and-Execute |
|--------|-------|------------------|
| Адаптивность | Естественная — каждый шаг пересматривается | Требует явного replanning |
| Эффективность | Низкая — LLM call на каждый шаг | Высокая — один plan, executor без LLM |
| Обнаружение проблем | На каждом шаге через reasoning | Через replanner после execution |
| Подходит для | Исследовательские задачи | Структурированные задачи |
| Ralph context | Не подходит (длинные execution) | **Основа для Ralph replanning** |

---

## Часть V: Синтез — паттерны для Ralph

### Паттерн 1: "Tail Replan" (основной)

**Определение:** пересборка невыполненных задач с учетом новой информации,
при сохранении результатов выполненных задач.

**Кто реализует:** LangGraph (replanner), BabyAGI (task creation agent),
Augment Intent (living spec update).

**Как это работает в LangGraph (эталон):**
1. Executor выполняет задачу из плана.
2. Результат (success/failure + детали) добавляется в `past_steps`.
3. Replanner получает: original input + current plan + past_steps.
4. Replanner решает: продолжить по плану / модифицировать оставшиеся шаги / завершить.
5. Модифицированный план заменяет текущий; executor берет следующую задачу.

**Применение к Ralph:**
```
Волна 1: [task-A: done, task-B: done]
Волна 2: [task-C: failed (Prisma API changed)]
          ^--- executor обнаруживает несовместимость

Replanner получает:
  - epic-plan.yaml (оригинальный)
  - completed: [task-A, task-B] с результатами
  - failed: task-C с описанием ошибки ("Prisma 6 API removed in 7.5")
  - remaining: [task-D, task-E, task-F]

Replanner генерирует:
  - task-C': "мигрировать с Prisma 6 на 7.5 API" (замена task-C)
  - task-D': обновленная формулировка с учетом Prisma 7.5
  - task-E: без изменений (не зависит от Prisma)
  - task-F': обновленная формулировка
```

### Паттерн 2: "Ledger-based Self-Reflection" (Magentic-One)

**Определение:** двухуровневая система мониторинга прогресса.

**Outer loop (Task Ledger):**
- Факты: "Prisma 7.5 несовместима с 6.x API"
- Предположения: "все ORM-задачи требуют обновления"
- План: пересмотренный список задач

**Inner loop (Progress Ledger):**
- На каждом шаге: что сделано? прогресс есть? задача завершена?
- Если нет прогресса — что пошло не так? какая новая информация?
- Пересмотр Task Ledger при обнаружении системной проблемы.

**Применение к Ralph:**
- Knowledge system уже играет роль "facts" из Task Ledger.
- Review findings = аналог Progress Ledger self-reflection.
- Нужно добавить: агрегацию findings в "системные проблемы" -> триггер replan.

### Паттерн 3: "Skyframe Invalidation" (Bazel)

**Определение:** точное определение scope replanning через граф зависимостей.

**Механизм:**
1. Каждая задача имеет список dependencies (inputs).
2. При обнаружении изменения (напр. "Prisma API v7.5") определяется input node.
3. Все задачи, транзитивно зависящие от этого node, помечаются "dirty".
4. Change pruning: если промежуточная задача после пересчета дает тот же результат,
   downstream задачи не инвалидируются.

**Применение к Ralph:**
- epic-plan.yaml уже содержит `depends_on` для DAG.
- При обнаружении проблемы: `invalidate("prisma")` -> помечает все задачи
  с зависимостью от prisma как `needs-replan`.
- Задачи без зависимости от prisma продолжают выполнение.

### Паттерн 4: "Signal-based Interruption" (Temporal)

**Определение:** внешнее или внутреннее событие прерывает текущий flow для replanning.

**Триггеры:**
- **Executor failure:** задача не выполнилась после N retry.
- **Review finding:** reviewer обнаружил системную проблему.
- **External signal:** человек обнаружил проблему.
- **Stall detection:** N задач подряд без прогресса.

**Применение к Ralph:**
- Gate mechanism уже обеспечивает human signals.
- Stall detection через metrics уже реализован.
- Нужно: классификация failures как "recoverable" vs "requires replan".

### Паттерн 5: "Living Spec Propagation" (Augment Intent)

**Определение:** spec обновляется в реальном времени, изменения propagate ко всем агентам.

**Механизм:**
1. Агент обнаруживает изменение (новый API, измененный интерфейс).
2. Spec обновляется автоматически (или через coordinator).
3. Все активные агенты видят обновленный spec.
4. Задачи переформулируются с учетом нового контекста.

**Применение к Ralph:**
- `epic-plan.yaml` как living spec (с версионированием в `backups/`).
- При replan: обновить spec, пересгенерировать задачи для оставшихся волн.

---

## Часть VI: Ответы на ключевые вопросы

### Q1: Есть ли паттерн "tail replan"?

**Да.** LangGraph формализует это через replanner-компонент. Механизм:
- `past_steps` сохраняют выполненное.
- Replanner видит прошлое + текущий план + причину пересмотра.
- Генерирует новый "хвост" плана.
- Completed задачи не затрагиваются.

BabyAGI реализует это непрерывно (после каждой задачи), но это overhead для крупных задач.
Magentic-One реализует через outer loop Task Ledger revision.

**Оптимальный подход для Ralph:** event-triggered tail replan (не после каждой задачи,
а при обнаружении проблемы).

### Q2: Как передается контекст обнаруженной проблемы в replanning prompt?

**LangGraph:** `past_steps` содержит пары (step, result) — replanner видит и задачу,
и результат (включая ошибки). Промпт replanner явно включает:
- Оригинальную задачу (input)
- Текущий план (plan)
- Выполненные шаги с результатами (past_steps)

**Magentic-One:** Task Ledger содержит "facts" и "guesses" + "what went wrong"
из Progress Ledger.

**Augment Intent:** Context Engine обеспечивает "deep understanding of entire codebase"
для всех агентов, включая coordinator при replanning.

**Рекомендация для Ralph:**
```
Replanning prompt = {
  epic_plan_original: "...",
  completed_tasks: [{id, result_summary}],
  failed_task: {id, error_description, review_findings},
  remaining_tasks: [{id, description}],
  discovered_issue: "Prisma 6->7.5 API incompatibility",
  knowledge_accumulated: "LEARNINGS content",
  instruction: "Пересгенерируй оставшиеся задачи с учетом обнаруженной проблемы"
}
```

### Q3: Есть ли "feedback loop" — результаты execution влияют на planning?

**Да, это стандартный паттерн.** Реализации:

| Система | Feedback механизм |
|---------|-------------------|
| LangGraph | `past_steps` -> replanner |
| BabyAGI | Task result -> Task Creation Agent |
| Magentic-One | Progress Ledger -> Task Ledger revision |
| Augment Intent | Agent result -> living spec update -> propagation |
| Zencoder | Verification -> spec drift detection -> correction |
| CrewAI | Shared memory с результатами |
| Goosetown | Town Wall (append-only log) |

Ralph уже имеет элементы feedback loop:
- Review findings -> inject feedback -> next execute cycle.
- Knowledge LEARNINGS -> inject в следующие промпты.
- **Отсутствует:** findings aggregation -> replan trigger.

---

## Часть VII: Рекомендации для Ralph

### Минимально жизнеспособный Replanning (MVP)

1. **Trigger detection:**
   - N последовательных failures на одной волне (threshold, настраиваемый в config).
   - Review finding с severity=critical и пометкой "blocking" (новый тип finding).
   - Human gate signal "replan" (новое действие в gate).

2. **Context assembly:**
   - Собрать completed tasks + results из `sprint-tasks.md`.
   - Описание обнаруженной проблемы из review findings / error logs.
   - Accumulated knowledge (LEARNINGS).
   - Оставшиеся задачи из epic-plan.

3. **Replan session:**
   - Claude Code session с replanning промптом.
   - Output: обновленный "хвост" epic-plan (новые/измененные задачи).
   - Completed задачи не трогаются.

4. **Resume:**
   - Обновить `epic-plan.yaml` (с backup в `backups/`).
   - Обновить `sprint-tasks.md` (заменить/обновить оставшиеся задачи).
   - Продолжить wave execution с новым планом.

### Расширенный Replanning (v2)

5. **Dependency-aware invalidation** (по модели Bazel Skyframe):
   - DAG зависимостей между задачами (уже есть `depends_on`).
   - При обнаружении проблемы: вычислить transitive closure зависящих задач.
   - Пометить только affected задачи как `needs-replan`, остальные оставить.

6. **Двухуровневый ledger** (по модели Magentic-One):
   - Task Ledger: facts + assumptions + plan (обновляется при replan).
   - Progress Ledger: per-task progress tracking (обновляется на каждом шаге).

7. **Automated drift detection:**
   - Анализ execution output на предмет "API not found", "deprecated",
     "version mismatch" паттернов.
   - Автоматический триггер replan при обнаружении.

---

## Источники

### Augment Intent
- [Intent - Build with Intent](https://www.augmentcode.com/product/intent)
- [Intent: A workspace for agent orchestration](https://www.augmentcode.com/blog/intent-a-workspace-for-agent-orchestration)
- [Introducing Intent by Augment](https://docs.augmentcode.com/intent/overview)
- [Augment Intent Research by Ry Walker](https://rywalker.com/research/augment-intent)

### Zencoder Zenflow
- [Zenflow | Zencoder](https://zencoder.ai/zenflow)
- [Zencoder drops Zenflow (VentureBeat)](https://venturebeat.com/ai/zencoder-drops-zenflow-a-free-ai-orchestration-tool-that-pits-claude-against)
- [Spec-Driven Development: Everything You Need to Know](https://zencoder.ai/blog/spec-driven-development)
- [Zencoder Launches Zenflow (PR Newswire)](https://www.prnewswire.com/news-releases/zencoder-launches-zenflow-to-end-the-era-of-vibe-coding-and-bring-engineering-discipline-to-ai-302642786.html)

### LangGraph
- [Plan-and-Execute Agents (LangChain blog)](https://blog.langchain.com/planning-agents/)
- [LangGraph Plan-and-Execute example](https://github.com/langchain-ai/langgraph/blob/main/examples/plan-and-execute/plan-and-execute.ipynb)
- [LangGraph: Agent Orchestration Framework](https://www.langchain.com/langgraph)
- [Agentic AI with LangGraph (2026)](https://adspyder.io/blog/agentic-ai-with-langgraph/)

### Microsoft Magentic-One
- [Magentic-One: A Generalist Multi-Agent System (Microsoft Research)](https://www.microsoft.com/en-us/research/articles/magentic-one-a-generalist-multi-agent-system-for-solving-complex-tasks/)
- [Magentic-One (arXiv)](https://arxiv.org/html/2411.04468v1)
- [Magentic Agent Orchestration (Microsoft Learn)](https://learn.microsoft.com/en-us/semantic-kernel/frameworks/agent/agent-orchestration/magentic)

### Temporal.io
- [Versioning - Go SDK](https://docs.temporal.io/develop/go/versioning)
- [Safely deploying changes to Workflow code](https://docs.temporal.io/develop/safe-deployments)
- [Continue-As-New](https://docs.temporal.io/workflow-execution/continue-as-new)
- [Managing very long-running Workflows](https://temporal.io/blog/very-long-running-workflows)

### Argo Workflows
- [Argo Workflows](https://argoproj.github.io/workflows/)
- [DAG walk-through](https://argo-workflows.readthedocs.io/en/latest/walk-through/dag/)
- [Argo Workflows Python Templates 2026](https://johal.in/argo-workflows-python-templates-cron-suspend-retry-policies-2026/)

### Apache Airflow
- [Dynamic Task Mapping (Airflow 3.1.8)](https://airflow.apache.org/docs/apache-airflow/stable/authoring-and-scheduling/dynamic-task-mapping.html)
- [Rerun Airflow DAGs and tasks (Astronomer)](https://www.astronomer.io/docs/learn/rerunning-dags)

### Bazel / Buck2
- [Skyframe (Bazel)](https://bazel.build/reference/skyframe)
- [Why Buck2](https://buck2.build/docs/about/why/)
- [Incremental Actions (Buck2)](https://buck2.build/docs/rule_authors/incremental_actions/)
- [Buck2 Change Detector](https://github.com/facebookincubator/buck2-change-detector)

### Nx / Turborepo
- [Nx Affected](https://nx.dev/docs/features/ci-features/affected)
- [Turborepo](https://turborepo.com/llms.txt)

### CrewAI
- [Processes - CrewAI](https://docs.crewai.com/en/concepts/processes)
- [Planning - CrewAI](https://docs.crewai.com/en/concepts/planning)

### AutoGPT / BabyAGI
- [What is BabyAGI? (IBM)](https://www.ibm.com/think/topics/babyagi)
- [AutoGPT vs BabyAGI (2026)](https://aiblogfirst.com/autogpt-vs-babyagi-vs-godmode/)

### Goosetown
- [Gastown Explained: How to Use Goosetown](https://block.github.io/goose/blog/2026/02/19/gastown-explained-goosetown/)
- [Goosetown (GitHub)](https://github.com/block/goosetown)

### Maestro Gemini
- [Maestro Gemini (GitHub)](https://github.com/josstei/maestro-gemini)

### Devin AI
- [Devin 2.0 (Cognition)](https://cognition.ai/blog/devin-2)
- [Devin AI Guide 2026](https://aitoolsdevpro.com/ai-tools/devin-guide/)

### Общие
- [ReAct vs Plan-and-Execute Comparison](https://dev.to/jamesli/react-vs-plan-and-execute-a-practical-comparison-of-llm-agent-patterns-4gh9)
- [Agentic Design Patterns 2026 Guide](https://www.sitepoint.com/the-definitive-guide-to-agentic-design-patterns-in-2026/)
- [AI Agent Orchestration Patterns (Azure)](https://learn.microsoft.com/en-us/azure/architecture/ai-ml/guide/ai-agent-design-patterns)
- [Navigating Modern LLM Agent Architectures](https://www.wollenlabs.com/blog-posts/navigating-modern-llm-agent-architectures-multi-agents-plan-and-execute-rewoo-tree-of-thoughts-and-react)
