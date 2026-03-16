# Research: Cascading Failures и Dynamic Replanning в Workflow Engines / Build Systems

Дата: 2026-03-15
Цель: изучить как промышленные системы оркестрации обрабатывают cascading failures и dynamic replanning для применения паттернов в bmad-ralph (plan/runner).

---

## 1. Temporal.io — Workflow Orchestration

**Категория:** durable execution engine для долгоживущих workflow (месяцы/годы).

### Реакция на "step X failed, Y/Z зависят от X"

Temporal не оперирует статическим DAG. Workflow — это код (Go/TS/Python/Java), который исполняется
последовательно. Если Activity X выбросит ошибку, поведение определяется кодом workflow:

- **Retry Policy** — автоматический retry с exponential backoff. Формула задержки:
  `InitialInterval * BackoffCoefficient^N`. Параметры: MaximumAttempts, MaximumInterval,
  NonRetryableErrorTypes. Retry на уровне Activity прозрачен для workflow.
- **Saga Pattern** — после каждого успешного шага регистрируется compensation (undo-функция).
  При отказе шага N выполняются compensations для шагов N-1...1 в обратном порядке (LIFO).
  Каждая compensation должна быть идемпотентной. Compensations сами ретраятся бесконечно.
- **Workflow-level fallback** — код workflow может поймать ошибку и принять решение:
  пропустить шаг, вызвать альтернативный Activity, перепланировать оставшиеся шаги.

### Dynamic Replanning mid-flight

- **Signals и Updates** — внешний процесс может послать Signal (fire-and-forget) или Update
  (request-response) в работающий workflow. Handler может мутировать состояние workflow,
  запускать Activities, ждать условий. Это позволяет менять план "на лету".
- **Patching / Versioning** — для изменения логики уже запущенных workflow. `workflow.GetVersion()`
  создаёт branch в истории: старые executions идут по старому пути, новые — по новому.
  Worker Versioning (2025) — tagged deployments для плавной миграции.
- **Continue-As-New** — workflow завершается и стартует заново с новым состоянием, но тем же
  Workflow ID. Используется для бесконечных workflow (event processing) и для "перепланирования":
  передаём текущее состояние в новый execution.
- **Workflow Reset** — административная операция: replay истории до указанной точки, затем
  продолжение с новым кодом. Reset points: WorkflowTaskStarted/Completed/TimedOut/Failed.

### Partial re-execution

Workflow Reset — ближайший аналог "partial graph re-execution". Копирует Event History до
reset point, далее исполняет новый код. Ранее выполненные Activities не повторяются (их
результаты в истории), только Activities после reset point выполняются заново.

**Ключевой паттерн для ralph:** Saga с compensations + Signal для внешнего вмешательства.
Temporal доказывает, что imperативный код workflow лучше статического DAG для replanning.

Источники:
- [Retry logic in Workflows: Best practices](https://temporal.io/blog/failure-handling-in-practice)
- [Saga Compensating Transactions](https://temporal.io/blog/compensating-actions-part-of-a-complete-breakfast-with-sagas)
- [Saga Pattern Made Easy](https://temporal.io/blog/saga-pattern-made-easy)
- [Patching](https://docs.temporal.io/patching)
- [Continue-As-New](https://docs.temporal.io/workflow-execution/continue-as-new)
- [Workflow Reset CLI](https://docs.temporal.io/cli/workflow)
- [Workflow Message Passing](https://docs.temporal.io/encyclopedia/workflow-message-passing)
- [Dynamic AI agents with Temporal](https://temporal.io/blog/of-course-you-can-build-dynamic-ai-agents-with-temporal)

---

## 2. Argo Workflows — DAG Execution на Kubernetes

**Категория:** Kubernetes-native workflow engine со статическим DAG.

### Реакция на "step X failed, Y/Z зависят от X"

**По умолчанию — fail-fast:** когда один task в DAG падает, новые tasks не планируются.
После завершения уже запущенных tasks весь DAG маркируется как Failed.

**Управление каскадом:**

- **`continueOn`** (старый API, поле `dependencies`) — позволяет продолжить downstream task
  даже если upstream failed/errored. Но есть баги: при использовании с `dependencies` массивом
  dependent task может не запуститься несмотря на `continueOn: failed: true`.
- **Enhanced Depends Logic** (новый API, поле `depends`) — выражения вида:
  ```
  depends: "(task-2.Succeeded || task-2.Skipped) && !task-3.Failed"
  ```
  Операнды: `task.Succeeded`, `task.Failed`, `task.Errored`, `task.Skipped`, `task.Daemoned`.
  Это рекомендуемый подход — полный контроль над downstream-поведением при failures.
- **`when` conditions** — условное выполнение task на основе параметров/результатов.
- **Exit Handlers** — template который выполняется ВСЕГДА (cleanup, нотификации), независимо
  от успеха/провала workflow.

### Retry

`retryStrategy` на уровне task:
- `limit` — максимум попыток
- `retryPolicy` — Always / OnFailure / OnError / OnTransientError
- Conditional retries через выражения: `lastRetry.exitCode`, `lastRetry.status`,
  `lastRetry.duration`, `lastRetry.message`
- Backoff: `duration`, `factor`, `maxDuration`

### Partial re-execution

- **`argo retry`** — повторяет failed steps в существующем Workflow object (без создания нового).
  Флаг `--node-field-selector` выбирает конкретные nodes для retry.
  Флаг `--restart-successful` позволяет перезапустить даже успешные nodes.
  Пример: `argo retry my-wf --restart-successful --node-field-selector id=5`
- **`argo resubmit`** — создаёт НОВЫЙ Workflow object (полный перезапуск).
- В UI retry from specific step пока недоступен (только CLI).

**Ключевой паттерн для ralph:** Enhanced Depends Logic — DSL для описания условий запуска
downstream tasks. `argo retry --node-field-selector` — partial re-execution на уровне CLI.

Источники:
- [Enhanced Depends Logic](https://argo-workflows.readthedocs.io/en/latest/enhanced-depends-logic/)
- [DAG walkthrough](https://argo-workflows.readthedocs.io/en/latest/walk-through/dag/)
- [Retries](https://argo-workflows.readthedocs.io/en/latest/retries/)
- [Exit handlers](https://argo-workflows.readthedocs.io/en/latest/walk-through/exit-handlers/)
- [argo retry CLI](https://argo-workflows.readthedocs.io/en/latest/cli/argo_retry/)
- [Discussion: retry from failed step](https://github.com/argoproj/argo-workflows/discussions/12005)

---

## 3. Apache Airflow — Dynamic DAGs

**Категория:** scheduler-based workflow orchestration с trigger rules.

### Реакция на "step X failed, Y/Z зависят от X"

Airflow имеет самую развитую систему **trigger rules** — 10+ правил определяющих когда
downstream task может запуститься:

| Trigger Rule | Поведение при upstream failure |
|---|---|
| `all_success` (default) | Downstream получает `upstream_failed`, не запускается. Каскадный skip. |
| `all_failed` | Запускается ТОЛЬКО если все upstream failed. |
| `all_done` | Запускается всегда, независимо от статуса upstream. |
| `one_success` | Запускается как только хотя бы один upstream succeeded. |
| `one_failed` | Запускается как только хотя бы один upstream failed. |
| `none_failed` | Запускается если НИ ОДИН upstream не failed (skipped допустимо). |
| `none_failed_min_one_success` | none_failed + хотя бы один success. |
| `none_skipped` | Запускается если ни один upstream не skipped. |

**Каскадное распространение состояний:**
- `all_success` (default) каскадирует: task1 failed → task2 = `upstream_failed` → task3 = `upstream_failed` → ...
- `ShortCircuitOperator` / `LatestOnlyOperator` маркируют прямой downstream как SKIPPED,
  дальнейший каскад определяется scheduler через trigger rules.

### Dynamic DAGs

- **Dynamic Task Mapping** (Airflow 2.3+) — tasks создаются в runtime на основе вывода
  предыдущего task (`expand()` / `expand_kwargs()`). Количество задач неизвестно заранее.
- DAG файл перечитывается scheduler'ом, но СТРУКТУРА DAG фиксирована на момент DagRun.
  Нельзя менять граф mid-execution (в отличие от Temporal).
- Known issues: TaskGroup с dynamic mapping + `none_failed_min_one_success` может skip'нуть
  раньше чем expand завершится.

### Partial re-execution

Airflow имеет встроенную поддержку partial re-execution:

- **Clear task** — через UI или CLI: сбрасывает состояние task (и опционально downstream) в None,
  forcing re-run. Можно фильтровать: only_failed, include_downstream, include_upstream.
- **`airflow tasks clear`** CLI — regex по task_id, date ranges, recursive downstream/upstream.
- **Backfill** с `rerun_failed_tasks=True` — автоматически перезапускает failed tasks в date range.
  Три режима: Missing Runs, Missing+Errored, All Runs.

**Ключевой паттерн для ralph:** trigger rules как декларативный способ описать поведение при
upstream failure. `all_done` для cleanup-задач, `one_success` для fork-join. Clear downstream
from failed task — нативный "tail replan".

Источники:
- [Understanding Airflow Trigger Rules (Astronomer)](https://www.astronomer.io/blog/understanding-airflow-trigger-rules-comprehensive-visual-guide/)
- [Tasks documentation](https://airflow.apache.org/docs/apache-airflow/stable/core-concepts/tasks.html)
- [Dynamic Task Mapping](https://airflow.apache.org/docs/apache-airflow/stable/authoring-and-scheduling/dynamic-task-mapping.html)
- [Rerun Airflow DAGs and tasks (Astronomer)](https://www.astronomer.io/docs/learn/rerunning-dags)
- [DAGs documentation](https://airflow.apache.org/docs/apache-airflow/stable/core-concepts/dags.html)

---

## 4. Nx — Monorepo Task Graph

**Категория:** build tool / task orchestrator для monorepo.

### Реакция на "step X failed, Y/Z зависят от X"

**Поведение по умолчанию (без `--nx-bail`):**
- Upstream task failed → dependent downstream tasks **не запускаются** (сообщение:
  "Tasks not run because their dependencies failed").
- НО другие **независимые** tasks продолжают выполняться.
- Это "fail-dependent, continue-independent" стратегия.

**С `--nx-bail=true`:**
- Первый failed task **немедленно останавливает** весь pipeline. Никакие новые tasks
  не стартуют.

**Task Pipeline Configuration:**
- Зависимости описываются в `nx.json` через `targetDefaults`:
  ```json
  { "build": { "dependsOn": ["^build"] } }
  ```
- `^build` = "сначала build всех зависимостей проекта".
- Orchestrator запускает максимум tasks параллельно с учётом dependency constraints.

### Affected Detection

- `nx affected -t build` — определяет затронутые проекты через Git diff + project graph.
  Алгоритм: changed files → projects owning files → dependent projects → task graph.
- В CI: Nx Cloud строит affected graph для конкретного PR.

### Partial re-execution

- **Flaky task detection** — Nx автоматически идентифицирует flaky tasks и перезапускает
  их на ДРУГОМ агенте (до 2 попыток). Изоляция: другой агент исключает проблемы окружения.
- **Atomizer** — разбивает e2e-тесты на мелкие части для параллелизации. При failure
  перезапускается только failed атомарная часть, а не весь тест.
- **Nx Cloud Task Analytics** (Enterprise) — идентификация flaky tasks, статистика
  по частоте re-run, приоритизация фиксов.
- **2025: AI-assisted fix suggestions** — при failure в PR, Nx анализирует причину и
  предлагает fix прямо в PR (или автоматически коммитит).

**Ключевой паттерн для ralph:** "fail-dependent, continue-independent" — default поведение.
Affected detection через dependency graph — аналог "что нужно перезапустить после fix".

Источники:
- [Run Only Tasks Affected by a PR](https://nx.dev/docs/features/ci-features/affected)
- [What is a Task Pipeline](https://nx.dev/docs/concepts/task-pipeline-configuration)
- [Run Tasks](https://nx.dev/docs/features/run-tasks)
- [Identify and Re-run Flaky Tasks](https://nx.dev/docs/features/ci-features/flaky-tasks)
- [Atomizer](https://nx.dev/docs/features/ci-features/split-e2e-tasks)
- [Reliable CI execution model](https://nx.dev/blog/reliable-ci-a-new-execution-model-fixing-both-flakiness-and-slowness)

---

## 5. Bazel — Action Graph / Build System

**Категория:** hermetic build system с DAG actions.

### Реакция на "step X failed, Y/Z зависят от X"

**По умолчанию (без `--keep_going`):**
- Первый failed action → **немедленная остановка** всего build. Аналог `--nx-bail=true`.

**С `--keep_going` (`-k`):**
- Failed action → **зависимые targets пропускаются** (не включаются в action graph execution).
- Независимые targets **продолжают build**.
- Поведение на двух фазах:
  1. **Analysis phase** — если target не может быть проанализирован (broken deps), он исключается.
     Только успешно проанализированные targets переходят в execution.
  2. **Execution phase** — если action fails, все actions зависящие от его output пропускаются.
     Остальные actions продолжают выполняться.

**Dependency model:**
- Строгий DAG: каждый target декларирует deps, srcs, tools.
- Cyclical dependencies = build error на analysis phase.
- Hermetic: каждый action видит только задекларированные inputs.

### Partial re-execution

- Bazel имеет **incremental builds** через action cache: при повторном `bazel build` выполняются
  только actions чьи inputs изменились. Это нативный "partial re-execution".
- После fix сломанного target: `bazel build //...` с `--keep_going` пересоберёт только
  изменённые targets и их зависимые (invalidated) targets.
- Remote cache / Remote execution (Bazel RBE) — shared cache между builds, позволяет
  переиспользовать actions между разными machines.

**Ключевой паттерн для ralph:** `--keep_going` как стратегия "максимум полезной работы при
failures". Incremental builds через content-addressed cache — аналог "не переделывать то,
что уже успешно".

Источники:
- [Build programs with Bazel](https://bazel.build/run/build)
- [Dependencies](https://bazel.build/concepts/dependencies)
- [User manual (--keep_going)](https://bazel.build/docs/user-manual)
- [Bazel Glossary](https://bazel.build/reference/glossary)

---

## 6. Dagger.io — Pipeline as Code

**Категория:** containerized pipeline engine с lazy DAG evaluation.

### Реакция на "step X failed, Y/Z зависят от X"

Dagger использует **lazy evaluation** (GraphQL-based):
- Pipeline шаги не выполняются сразу — они формируют DAG запросов.
- Execution происходит при "синхронизации" (запрос результата/stdout/exit code).
- При failure — ошибка поднимается в вызывающий код (Go/TS/Python).

**Error propagation:**
- `dagger.ExecError` (Go) / `ExecError` (TS) — специализированный тип ошибки для
  exec-операций. Содержит exit code, stdout, stderr.
- Failure в одном шаге **автоматически блокирует** все зависимые шаги (нет output для input).
- Нет встроенного "continueOn" или trigger rules — вся логика в пользовательском коде.

**Lazy evaluation gotchas:**
- Некоторые операции (метаданные контейнера) не триггерят execution → пользователи думают
  что pipeline не выполнился. Нужен `WithExec(nil)` для явного trigger.
- DAG строится автоматически из GraphQL-запросов, пользователь не описывает граф явно.

### Partial re-execution

- Dagger Engine кэширует слои контейнеров (как Docker BuildKit) → при повторном запуске
  выполняются только изменённые шаги. Это content-addressed partial re-execution.
- **Interactive debugger** — при failure можно "войти" в контейнер на точке отказа для
  диагностики (`dagger call --interactive`).

### Self-healing pipelines (2025)

- **AI Agent integration** — Dagger + LLM-агент для автоматического fix CI failures:
  1. CI stage (lint/test) fails
  2. Agent анализирует failure output + codebase
  3. Итеративно пробует fix, перезапускает тесты
  4. Генерирует diff, постит code suggestions в PR
- JFrog + Dagger: AI-агент инспектирует failures, коррелирует логи и build metadata,
  предлагает fixes через Dagger Functions — "regenerating the pipeline on the fly".

**Ключевой паттерн для ralph:** lazy DAG + container caching = нативный partial re-execution.
Self-healing pipeline pattern = именно то что делает ralph (LLM-агент + retry + fix).

Источники:
- [Errors and Debugging](https://docs.dagger.io/cookbook/errors/)
- [Programmable Workflows](https://docs.dagger.io/features/programmability/)
- [Lazy evaluation issue](https://github.com/dagger/dagger/issues/4668)
- [Self-Healing Pipelines with AI Agents](https://dagger.io/blog/automate-your-ci-fixes-self-healing-pipelines-with-ai-agents)
- [JFrog + Dagger Self-Healing CI/CD](https://swampup.jfrog.com/session/zero-to-hero-self-healing-ci-cd-with-jfrog-dagger-and-ai-agents/)
- [Build AI agents with Dagger](https://docs.dagger.io/ai-agents)

---

## Сравнительная таблица

| Система | Тип графа | Default при failure | Skip dependents | Continue independent | Partial re-exec | Dynamic replan |
|---------|-----------|--------------------|-----------------|--------------------|-----------------|---------------|
| **Temporal** | Императивный код | Retry по policy | N/A (код решает) | N/A | Workflow Reset | Signal/Update/Patch |
| **Argo Workflows** | Статический DAG | Fail-fast | Да (Enhanced Depends) | С `continueOn` | `argo retry --node-field-selector` | Нет (статический DAG) |
| **Airflow** | Статический DAG + dynamic mapping | `upstream_failed` каскад | Через trigger rules | Через trigger rules | Clear task + downstream | Dynamic Task Mapping |
| **Nx** | Статический task graph | Skip dependents | Да (default) | Да (default) | Flaky retry + Atomizer | Affected detection |
| **Bazel** | Статический action graph | Abort all | Да (`--keep_going`) | Да (`--keep_going`) | Incremental build (cache) | Нет |
| **Dagger** | Lazy DAG (implicit) | Error propagation | Да (implicit) | В пользовательском коде | Container layer cache | Self-healing AI agents |

---

## Паттерны применимые к bmad-ralph

### 1. "Fail-dependent, continue-independent" (Nx, Bazel --keep_going)

При failure task X в wave: зависимые tasks Y,Z помечаются как `skipped_upstream_failed`.
Независимые tasks в том же wave продолжают выполняться. Это максимизирует полезную работу.

**Применение:** `plan/pool.go` при параллельном выполнении tasks в wave — если task A
падает, tasks B,C не зависящие от A должны продолжать работу.

### 2. Trigger Rules (Airflow)

Декларативное описание условий запуска downstream task. Вместо boolean "continue/stop" —
гранулярные правила: `all_done` для cleanup, `none_failed` для happy path,
`one_success` для fault-tolerant pipelines.

**Применение:** task metadata в epic plan может содержать `on_dependency_failure: skip | run | run_if_others_success`.

### 3. Saga Compensation (Temporal)

При failure шага N — откат шагов N-1...1 в обратном порядке. Каждый compensation
идемпотентен. Compensation ≠ undo (может быть "пометить как failed в state" или "revert git commit").

**Применение:** при failure task в epic — compensation = `git stash` или `git reset`
изменений этого task, update state.yaml с failed status.

### 4. Partial Graph Re-execution (все системы)

Каждая система реализует это по-своему:
- **Temporal:** Workflow Reset до конкретной точки
- **Argo:** `argo retry --node-field-selector` для конкретных nodes
- **Airflow:** Clear failed task + downstream → re-run
- **Nx:** Re-run affected + flaky tasks
- **Bazel:** Incremental build (cache hit для неизменённых)
- **Dagger:** Container layer cache

**Общий паттерн:** сохранить результаты успешных шагов, перезапустить только failed +
его downstream зависимости. Требует: (a) persistent state для каждого шага,
(b) dependency graph для определения "что invalidated".

**Применение:** `plan/state.go` уже хранит per-task status. При retry epic'а —
пропускать tasks со status=done, начинать с первого failed + все downstream.
Это "tail replan" = "re-execute from failure point forward".

### 5. Self-Healing Pipeline (Dagger + AI)

LLM-агент анализирует failure, итеративно пробует fix, валидирует через re-run тестов.
Именно то что делает ralph, но Dagger формализовал это в pipeline primitive.

**Применение:** уже реализовано в ralph execute loop. Можно формализовать retry budget
не только по turns, но и по cost (как Temporal retry с MaxInterval).

### 6. Imperative vs Declarative Workflow (Temporal vs Airflow/Argo)

Temporal показывает, что для complex replanning императивный код workflow лучше статического
DAG. Код может: catch exception → inspect state → choose alternative path → continue.
Статический DAG требует pre-declare все возможные пути.

**Применение:** ralph runner уже императивный (Go code, не YAML DAG). Это правильный
выбор для нашего use case. Но план (epic plan YAML) — декларативный DAG. Нужен bridge:
декларативный план + императивный executor с правом отклоняться от плана при failures.

---

## Термин "Tail Replan"

Ни одна из исследованных систем не использует этот термин. Но паттерн существует:

**Tail Replan** = "при failure task X: сохранить все completed tasks, пересмотреть
оставшуюся часть графа (tail), возможно изменить план для оставшихся tasks".

Closest implementations:
- **Temporal:** Signal handler меняет workflow state → оставшийся код исполняется с новым state
- **Airflow:** Clear failed + downstream → operator re-evaluates → dynamic task mapping
  может создать другие tasks при re-run
- **Dagger + AI:** Agent анализирует failure → предлагает fix → re-run изменённого pipeline

Для ralph это означает: при failure task в epic wave, runner может:
1. Сохранить state completed tasks
2. Передать failure context в LLM
3. LLM генерирует "patch plan" для оставшихся tasks с учётом failure
4. Executor продолжает с patched планом

Это уже частично реализовано в `plan/patch.go`.

---

## Выводы

1. **Все системы согласны:** dependent tasks при failure upstream должны быть SKIPPED, не FAILED.
   Это разные состояния (Airflow: `upstream_failed` ≠ `failed`). В ralph state.yaml нужно
   различать `failed` (task сам упал) и `blocked` (зависимость упала).

2. **Partial re-execution — обязательная фича** для production workflow engines. Без неё
   каждый failure = полный restart. Ralph уже имеет per-task state, нужно добавить
   resume-from-failure логику в orchestrator.

3. **Imperative workflow > static DAG** для dynamic replanning. Temporal это доказывает.
   Ralph правильно использует Go код, а не YAML execution engine.

4. **Self-healing через AI** — Dagger формализовал то что ralph делает ad-hoc.
   Стоит изучить их абстракции для формализации retry/fix loop.

5. **Trigger rules** (Airflow) — самый гранулярный подход к cascading behavior.
   Для ralph хватит 3 режимов: `skip` (default), `run_always` (cleanup), `run_if_partial` (best-effort).
