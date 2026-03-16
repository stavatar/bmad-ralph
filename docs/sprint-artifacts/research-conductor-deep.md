# Deep Research: Code-Conductor, Conductor (fcoury/Gemini), Conductor.build, Agent Orchestrator

Дата: 2026-03-15
Цель: анализ архитектуры, dependency management и failure patterns оркестраторов AI coding agents.

---

## 1. Исследованные проекты

| Проект | GitHub / URL | Язык / Платформа | Модель |
|--------|-------------|-----------------|--------|
| **Code-Conductor** | [ryanmac/code-conductor](https://github.com/ryanmac/code-conductor) | Python + Bash + CLAUDE.md | Параллельные Claude Code агенты через GitHub Issues |
| **Conductor (fcoury)** | [fcoury/conductor](https://github.com/fcoury/conductor) / [gemini-cli-extensions/conductor](https://github.com/gemini-cli-extensions/conductor) | Markdown templates + CLI extension | Последовательный lifecycle: Context -> Spec -> Plan -> Implement |
| **Conductor.build** | [conductor.build](https://www.conductor.build/) / [docs](https://docs.conductor.build/) | Mac Desktop App (Melty Labs, YC) | Параллельные Claude Code / Codex в изолированных workspaces |
| **Agent Orchestrator** | [ComposioHQ/agent-orchestrator](https://github.com/ComposioHQ/agent-orchestrator) | TypeScript (monorepo) | Plugin-based: 8 слотов, reactions system |

---

## 2. Архитектура

### 2.1 Code-Conductor (ryanmac)

**Модель**: Task-claiming через GitHub Issues. Нет явного DAG или dependency graph.

```
Developer создает Issues с label "conductor:task"
    -> ./conductor start <agent-name>
    -> Agent claims unclaimed issue
    -> Создает изолированный git worktree
    -> Реализует, коммитит, открывает PR
    -> ./conductor progress  (отчет в GitHub)
    -> ./conductor complete  (завершение)
    -> Переходит к следующей задаче
```

**Ключевые компоненты**:
- `.conductor/` — конфигурация проекта
- `.conductor/documentation-map.yaml` — контекст для агентов (создается задачей [INIT])
- `conductor-init.sh` — автодетект стека (React, Python, Go и т.д.)
- `conductor-cleanup.yml` — GitHub Action для очистки stale worktrees
- CLAUDE.md содержит validation logic с `handle_validation_failure()`

**Validation flow (из CLAUDE.md)**:
```
Pre-checks:
  - Environment dependencies ✓
  - GitHub authentication ✓
  - Available tasks (unassigned issues) ✓
  - Clean git worktree ✓
  -> All pass? Proceed
  -> Any fail? handle_validation_failure(validations)

Post-checks:
  - Tests pass ✓
  - Lint pass ✓
  - Build pass ✓
  - PR created ✓
```

**Изоляция**: Каждый агент работает в собственном git worktree — как отдельная копия репо. Нет координации между агентами, нет shared state.

### 2.2 Conductor (fcoury / Gemini CLI)

**Модель**: Последовательный lifecycle с phases/tasks/subtasks. Без параллелизма.

```
/conductor:setup      -> Инициализация: product.md, tech-stack.md, workflow.md
/conductor:new-track  -> Создание "track" (unit of work) с spec.md + plan.md
/conductor:implement  -> Последовательное выполнение задач из plan.md
/conductor:status     -> Read-only мониторинг прогресса
/conductor:revert     -> Git-aware откат (track/phase/task уровень)
```

**Трехслойная архитектура**:
1. **Command Layer** — 5 CLI-команд
2. **Artifact Layer** — Markdown + JSON файлы в `conductor/`
3. **Version Control Layer** — Git-интеграция

**Структура директорий**:
```
conductor/
├── product.md                     # Vision, goals, users
├── product-guidelines.md          # Brand voice
├── tech-stack.md                  # Tech constraints
├── workflow.md                    # Dev methodology (TDD и т.д.)
├── tracks.md                      # Master registry всех tracks
├── setup_state.json               # Checkpoint для resume setup
├── code_styleguides/              # Language-specific rules
└── tracks/<track_id>/
    ├── spec.md                    # Requirements + acceptance criteria
    ├── plan.md                    # Phases -> Tasks -> Subtasks + status
    └── metadata.json              # Track state, timestamps, type
```

**Иерархия задач в plan.md**:
```
Phase 1: Database Setup
  ├─ Task 1: Create schema migration         [x] a1b2c3d
  │  ├─ Subtask 1.1: Define tables           [x]
  │  └─ Subtask 1.2: Add indexes             [x]
  └─ Task 2: Implement repository layer      [~]
     ├─ Subtask 2.1: Create base repository  [x]
     └─ Subtask 2.2: Add transaction support [ ]
[checkpoint: 7f8e9d0]

Phase 2: API Endpoints                       [ ]
  └─ Task 3: Build REST controllers          [ ]
```

### 2.3 Conductor.build (Melty Labs)

**Модель**: Mac Desktop App для параллельных Claude Code / Codex агентов.

**Архитектура workspace**:
```
conductor.json определяет 3 lifecycle hooks:
  setup:   -> npm install / symlink .env / install deps
  run:     -> npm run dev / start server
  archive: -> cleanup external resources

Env vars: $CONDUCTOR_ROOT_PATH, $CONDUCTOR_PORT, $CONDUCTOR_WORKSPACE_NAME
```

**Ключевые фичи**:
- Checkpoints: автоматические snapshot'ы через Claude Code hook -> private Git ref
- Diff viewer: показывает изменения агента
- Todos: блокирует merge пока все задачи не checked
- Scripts: setup/run/archive в conductor.json
- Process termination: SIGHUP -> wait 200ms -> SIGKILL

### 2.4 Agent Orchestrator (ComposioHQ)

**Модель**: Plugin-based оркестратор с 8 заменяемыми слотами.

**8 plugin slots**:

| Slot | Default | Alternatives |
|------|---------|-------------|
| Runtime | tmux | docker, k8s, process |
| Agent | claude-code | codex, aider, opencode |
| Workspace | worktree | clone |
| Tracker | github | linear |
| SCM | github | — |
| Notifier | desktop | slack, composio, webhook |
| Terminal | iterm2 | web |
| Lifecycle | core | — |

**Execution flow**:
```
ao spawn my-project 123
  1. Tracker retrieves issue from GitHub/Linear
  2. Workspace creates isolated git worktree + feature branch
  3. Runtime spawns tmux session
  4. Agent (Claude Code) receives issue context
  5. Agent works autonomously: reads code, writes tests, creates PR
  6. Reactions system auto-handles CI failures / review comments
  7. Notifier alerts human when judgment needed
```

**Dual-layer архитектура**:
- **Planner**: декомпозирует задачу на параллелизуемые подзадачи
- **Executor**: выполняет API-вызовы и работу

**Activity detection**: парсит JSONL-сессии Claude Code напрямую (не доверяет self-reporting агента).

---

## 3. Task Graph / Dependency Management

### Сравнительная таблица

| Аспект | Code-Conductor | Conductor (fcoury) | Conductor.build | Agent Orchestrator |
|--------|---------------|--------------------|-----------------|--------------------|
| **Task graph** | Flat (GitHub Issues) | Hierarchical (Phase > Task > Subtask) | Flat (1 workspace = 1 feature) | Flat + Planner decomposition |
| **DAG** | Нет | Нет (последовательные phases) | Нет | Нет явного DAG |
| **Зависимости** | Нет explicit deps | Implicit: subtask < task < phase | Нет | Planner определяет порядок |
| **Параллелизм** | Да (N агентов на N issues) | Нет (один агент, один track) | Да (N workspaces) | Да (N tmux-сессий) |
| **Порядок** | Произвольный (claim-based) | Строгий (phase 1 -> 2 -> ...) | Произвольный (user-managed) | Planner решает |

### Ключевое наблюдение

**Ни один из проектов не реализует полноценный DAG с explicit task dependencies.**

- **Code-Conductor** и **Conductor.build** — "каждый агент работает на отдельной задаче" без координации. Конфликты предотвращаются через git worktree изоляцию, а не через dependency tracking.
- **Conductor (fcoury)** — ближе всего к структурированному подходу: phases выполняются последовательно, внутри phase задачи также последовательны. Но это hardcoded sequential order, не DAG.
- **Agent Orchestrator** — Planner разбивает задачу на подзадачи, но без explicit dependency graph между ними. Координация через наблюдение ("This PR blocks three other tasks").

---

## 4. Failure Handling

### 4.1 Code-Conductor

| Сценарий | Обработка |
|----------|-----------|
| Pre-validation fail | `handle_validation_failure(validations)` — останавливает агента |
| Post-validation fail (tests/lint/build) | Агент самостоятельно валидирует перед complete |
| Agent crash | Нет явного recovery. Stale worktree cleanup через GitHub Action |
| Task failure | Нет retry на уровне задачи. Задача остается unclaimed |
| Merge conflict | Предотвращается через worktree isolation |

**Нет механизма retry, replan или "задача невыполнима".**

### 4.2 Conductor (fcoury / Gemini)

| Сценарий | Обработка |
|----------|-----------|
| Test failure | Max 2 попытки fix. После 2-й -> STOP + report + ask user |
| Phase failure | Human-in-the-loop verification на границе phase |
| Task failure | Нет автоматического skip/retry |
| Rollback | `/conductor:revert` — git-aware откат на уровне track/phase/task |
| Interrupted setup | Resume из `setup_state.json` checkpoint (`last_successful_step`) |

**Failure protocol из workflow.md**:
```
1. Tests fail
2. Inform user, begin debugging
3. Attempt fix #1
4. Tests still fail? Attempt fix #2
5. Still fail? STOP. Report persistent failure. Ask user for guidance.
```

**`/conductor:revert` — 3 уровня**:
- Track-level: откат всего track через Git history
- Phase-level: откат конкретной phase + зависимых задач
- Task-level: откат отдельной задачи с subtasks

Revert обновляет маркеры в plan.md на `[R]` (Reverted).

### 4.3 Conductor.build

| Сценарий | Обработка |
|----------|-----------|
| Agent changes broke code | Checkpoint revert (private Git ref) -> rollback к предыдущему turn |
| Merge conflicts | `/resolve` slash command |
| Failing checks | "If any checks fail, Conductor will help you fix them" |
| Unfinished work | Todos блокируют merge |

**Checkpoint mechanism**:
- Claude Code hook коммитит working branch state в private Git ref перед каждым ответом
- Revert через UI: клик по revert icon -> permanent delete всех messages + code changes от этого turn
- Ограничение: только для Claude Code

### 4.4 Agent Orchestrator (ComposioHQ)

| Сценарий | Обработка |
|----------|-----------|
| CI failure | `reactions.ci-failed`: auto send failure logs to agent, `retries: 2` |
| Review changes requested | `reactions.changes-requested`: send review comments to agent, `escalateAfter: 30m` |
| PR approved | `reactions.approved-and-green`: notify (auto-merge optional) |
| Agent crash | `ao session restore <session>` — revive crashed agent |
| Diagnostics | `ao doctor [--fix]` — deterministic health checks |

**Reactions config (YAML)**:
```yaml
reactions:
  ci-failed:
    auto: true
    action: send-to-agent
    retries: 2
  changes-requested:
    auto: true
    action: send-to-agent
    escalateAfter: 30m
  approved-and-green:
    auto: false
    action: notify
```

**Реальная статистика**: 41 CI failure across 9 branches self-corrected by agents, success rate 84.6%.

---

## 5. "Задача невыполнима" — Infeasibility Detection

| Проект | Механизм |
|--------|----------|
| Code-Conductor | **НЕТ.** Задача просто остается unclaimed или agent застревает |
| Conductor (fcoury) | **Частично.** После 2 неудачных попыток fix — STOP + ask user. Но нет explicit "infeasible" status |
| Conductor.build | **НЕТ.** Полагается на человека |
| Agent Orchestrator | **Частично.** `escalateAfter: 30m` — эскалация к человеку по таймауту. Нет explicit infeasibility detection |

**Вывод**: ни один проект не реализует программный механизм определения "задача невыполнима". Все полагаются на человека как fallback.

---

## 6. Checkpointing / Сохранение прогресса

### Сравнительная таблица

| Аспект | Code-Conductor | Conductor (fcoury) | Conductor.build | Agent Orchestrator |
|--------|---------------|--------------------|-----------------|--------------------|
| **Механизм** | GitHub Issues/PRs | plan.md + setup_state.json | Private Git refs | Session state + JSONL |
| **Granularity** | Task level (issue) | Subtask level (checkbox) | Turn level (per-message) | Session level |
| **Resume** | Claim next unclaimed issue | Re-run implement, reads [x] markers | Revert to turn, continue | `ao session restore` |
| **Git integration** | PR as completion marker | Commit SHA в task markers + checkpoint SHA в phase headers | Private Git ref per turn | Agent создает PR |
| **State format** | GitHub API (labels, assignees) | Markdown checkboxes + JSON | Git refs (internal) | JSONL + session files |

### Conductor (fcoury) — самый детальный checkpointing

```
Task completion:
  1. Task done -> mark [x] in plan.md
  2. Append commit SHA (first 7 chars) to task line: "Task 1 [x] a1b2c3d"

Phase completion:
  3. All tasks in phase [x]
  4. Human verification
  5. Append [checkpoint: <sha>] to phase heading

Setup interruption:
  6. setup_state.json tracks last_successful_step
  7. Re-run /conductor:setup -> resumes from checkpoint
```

---

## 7. Паттерны, релевантные для bmad-ralph

### 7.1 Что стоит заимствовать

1. **Conductor (fcoury) — Status markers в plan.md**
   - `[ ]` pending, `[~]` in-progress, `[x]` done, `[R]` reverted
   - Commit SHA привязка к задаче — аудит-трейл
   - Phase checkpoint SHA — возможность отката к известному хорошему состоянию
   - **Применимость для ralph**: уже реализуем похожее в plan/state.go

2. **Conductor (fcoury) — Failure escalation protocol**
   - Max 2 retry -> STOP -> ask user
   - **Применимость**: близко к текущему retry logic в runner.go, но с явным "2 attempts" ceiling

3. **Agent Orchestrator — Reactions system**
   - Декларативный YAML для CI failure handling
   - `retries: N` + `escalateAfter: duration` — composable failure policy
   - **Применимость**: можно адаптировать для конфигурирования failure policy в config.yaml

4. **Agent Orchestrator — Activity detection через JSONL**
   - Парсинг Claude Code JSONL для определения реального состояния агента
   - **Применимость**: ralph уже использует JSONL-мониторинг (CLAUDE.md секция "Мониторинг")

5. **Conductor.build — Checkpoint через Git refs**
   - Private Git ref как lightweight checkpoint без загрязнения commit history
   - **Применимость**: потенциально для state.go, но добавляет сложность

### 7.2 Чего не хватает во всех проектах

1. **Explicit DAG с task dependencies** — ни один не реализует. bmad-ralph уже имеет plan/dag.go
2. **"Task infeasible" detection** — программный механизм определения невыполнимости. Все полагаются на human fallback
3. **Wave-based execution** — ни один не группирует задачи по "волнам" параллельного выполнения. bmad-ralph планирует это в plan/wave
4. **Structured metrics per task** — Agent Orchestrator собирает общую статистику, но не per-task cost/latency/tokens
5. **Replanning после failure** — ни один не пересчитывает plan после обнаружения, что часть задач провалилась и это влияет на dependent tasks

### 7.3 Архитектурные решения для bmad-ralph

| Решение в bmad-ralph | Аналог в экосистеме | Преимущество ralph |
|----------------------|---------------------|--------------------|
| DAG + toposort (plan/dag.go) | Нет аналога | Explicit dependencies, wave decomposition |
| Wave-based parallel execution | Code-Conductor (flat parallel) | Учет зависимостей при параллелизме |
| Per-task metrics (plan/metrics.go) | Agent Orchestrator (session-level) | Гранулярный cost tracking |
| Structured failure recovery | Conductor revert (git-aware) | Программный replan vs manual revert |
| Epic orchestration (plan/epic.go) | Нет аналога | Multi-epic coordination |

---

## 8. Выводы

### Общие тренды в AI coding agent orchestration (2026)

1. **Git worktree как стандарт изоляции** — все 4 проекта используют worktrees для предотвращения конфликтов
2. **Human-in-the-loop обязателен** — ни один не полностью автономен при failures. Conductor (fcoury) наиболее структурирован (2 retry -> ask human)
3. **Markdown как state store** — plan.md с checkbox markers — доминирующий паттерн (Conductor fcoury, Conductor.build todos)
4. **Plugin-архитектура набирает обороты** — Agent Orchestrator с 8 slots показывает зрелый подход к extensibility
5. **Reactions > DAG** — вместо explicit dependency graph проекты используют event-driven reactions (CI failed -> retry, review -> fix)

### Позиционирование bmad-ralph

bmad-ralph отличается от всех исследованных проектов в нескольких ключевых аспектах:
- **DAG-based task dependencies** — единственный проект с explicit dependency graph
- **Wave decomposition** — группировка параллельных задач с учетом зависимостей
- **Structured per-task metrics** — cost/latency/tokens на уровне отдельной задачи
- **Epic-level orchestration** — координация нескольких epic'ов

Ближайший конкурент по complexity — **Agent Orchestrator (ComposioHQ)**, но он фокусируется на plugin extensibility, а не на task dependency management.

---

## Источники

- [ryanmac/code-conductor](https://github.com/ryanmac/code-conductor) — GitHub-native orchestration for parallel Claude Code agents
- [fcoury/conductor](https://github.com/fcoury/conductor) — Context-driven development lifecycle
- [gemini-cli-extensions/conductor](https://github.com/gemini-cli-extensions/conductor) — Gemini CLI extension for spec/plan/implement
- [conductor.build](https://www.conductor.build/) — Mac app for parallel coding agents (Melty Labs, YC)
- [docs.conductor.build](https://docs.conductor.build/) — Conductor.build documentation
- [docs.conductor.build/core/checkpoints](https://docs.conductor.build/core/checkpoints) — Checkpoint mechanism
- [docs.conductor.build/core/scripts](https://docs.conductor.build/core/scripts) — Scripts and lifecycle hooks
- [ComposioHQ/agent-orchestrator](https://github.com/ComposioHQ/agent-orchestrator) — Plugin-based multi-agent orchestrator
- [pkarnal.com — Open-Sourcing Agent Orchestrator](https://pkarnal.com/blog/open-sourcing-agent-orchestrator) — Architecture deep-dive
- [deepwiki.com/gemini-cli-extensions/conductor](https://deepwiki.com/gemini-cli-extensions/conductor) — Conductor architecture analysis
- [Addy Osmani — Conductors to Orchestrators](https://addyosmani.com/blog/future-agentic-coding/) — Industry trends
- [docs.conductor.build/workflow](https://docs.conductor.build/workflow) — Conductor.build workflow documentation
