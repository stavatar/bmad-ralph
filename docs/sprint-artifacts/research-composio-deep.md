# Deep Research: Composio Agent Orchestrator

**Дата**: 2026-03-15
**Источник**: [ComposioHQ/agent-orchestrator](https://github.com/ComposioHQ/agent-orchestrator) (TypeScript, 40K LOC, 17 plugins, 3288 тестов)
**Релевантность для Ralph**: высокая -- оркестратор параллельных AI-агентов с failure recovery, stuck detection, replanning

---

## 1. Обзор архитектуры

Composio Agent Orchestrator -- фреймворк для управления флотом AI coding-агентов (до 30 параллельно). Каждый агент получает изолированный git worktree, ветку и PR. Оркестратор мониторит агентов, пересылает CI-фейлы, комментарии ревьюеров, и эскалирует проблемы человеку.

### Ключевые принципы

- **Dual-Layer Architecture**: Planner (декомпозиция задач) отделен от Executor (взаимодействие с инструментами)
- **Stateful Orchestration**: структурированная state machine вместо stateless ReAct-циклов
- **Plugin System**: 8 заменяемых слотов -- любой компонент можно подменить
- **Correction Loops**: структурированные циклы исправления ошибок без потери прогресса

### Монорепо-структура

```
packages/
  core/src/
    orchestrator-prompt.ts         # Промпт для оркестратора
    orchestrator-session-strategy.ts # Стратегия управления сессиями
    session-manager.ts             # CRUD сессий, spawn/restore/kill
    lifecycle-manager.ts           # State machine, polling, reactions
    decomposer.ts                  # LLM-декомпозиция задач
    agent-selection.ts             # Выбор агента (каскадный fallback)
    config.ts / config-generator.ts
    feedback-tools.ts              # Сбор feedback (bug_report, improvement)
    global-pause.ts                # Глобальная пауза (rate limiting)
    observability.ts               # Метрики, трейсы, мониторинг
    plugin-registry.ts             # Регистрация и загрузка плагинов
    prompt-builder.ts              # Построение промптов
    recovery/                      # *** ПОДСИСТЕМА ВОССТАНОВЛЕНИЯ ***
      manager.ts                   # Оркестрация recovery-процесса
      scanner.ts                   # Сканирование сессий
      validator.ts                 # Классификация: live/dead/partial/unrecoverable
      actions.ts                   # Действия: recover/cleanup/escalate/skip
      types.ts                     # Типы и DEFAULT_RECOVERY_CONFIG
      logger.ts                    # Логирование recovery
```

---

## 2. State Machine: 17 состояний сессии

```
SessionStatus =
  | "spawning"           # Создание сессии
  | "working"            # Агент работает
  | "pr_open"            # PR создан
  | "ci_failed"          # CI упал
  | "review_pending"     # Ожидание ревью
  | "changes_requested"  # Ревьюер запросил изменения
  | "approved"           # PR одобрен
  | "mergeable"          # Готов к мержу
  | "merged"             # Смержен (terminal)
  | "cleanup"            # Очистка (terminal)
  | "needs_input"        # Нужен ввод человека
  | "stuck"              # Застрял (terminal-ish)
  | "errored"            # Ошибка (terminal)
  | "killed"             # Убит (terminal)
  | "idle"               # Простаивает
  | "done"               # Завершен (terminal)
  | "terminated"         # Терминирован (terminal)
```

### Activity Detection (вложенная state machine агента)

```
AgentActivity = "active" | "ready" | "idle" | "waiting_input" | "blocked" | "exited"
```

Детектится через:
1. **JSONL-based**: парсинг Claude Code JSONL event файлов (preferred)
2. **Terminal output fallback**: парсинг вывода терминала

### Алгоритм determineStatus() -- 6-step polling

1. **Runtime liveness** -- жив ли tmux/процесс?
2. **Agent activity** -- JSONL parsing, stuck detection по idle threshold
3. **PR auto-detection** -- поиск PR по branch name
4. **PR state validation** -- CI, reviews, merge status
5. **Post-PR stuck detection** -- PR открыт, но агент idle > threshold
6. **Default fallback** -- previous status или "working"

---

## 3. Failure Handling: Reactions System

Ключевой механизм -- **Reactions**: автоматические реакции на события.

### Конфигурация (YAML)

```yaml
reactions:
  ci-failed:
    auto: true
    action: send-to-agent    # Отправить CI-логи агенту
    retries: 2                # Макс. 2 попытки
    escalateAfter: 2          # Эскалировать после 2 неудач

  changes-requested:
    auto: true
    action: send-to-agent    # Отправить комментарии агенту
    escalateAfter: 30m        # Эскалировать через 30 минут

  approved-and-green:
    auto: false               # Не мержить автоматически
    action: notify
    priority: action

  agent-stuck:
    threshold: 10m            # Порог idle для stuck
    action: notify
    priority: urgent
```

### Три типа actions

| Action | Описание |
|--------|----------|
| `send-to-agent` | Отправить сообщение в сессию агента (retry на фейле) |
| `notify` | Уведомить человека через notifier (Slack/Desktop/Webhook) |
| `auto-merge` | Автоматический мерж PR |

### Escalation Logic (lifecycle-manager.ts)

```typescript
const maxRetries = reactionConfig.retries ?? Infinity;
const escalateAfter = reactionConfig.escalateAfter;

// Эскалация если:
// 1. Превышено maxRetries
// 2. Превышено escalateAfter (duration или count)
```

Каждая реакция трекает `{ attempts, firstTriggered }` в персистентной map по ключу `"sessionId:reactionKey"`.

### Event Priority Mapping

| Событие | Приоритет |
|---------|-----------|
| `session.stuck`, `needs_input`, `errored` | **urgent** |
| `ci.failing`, `changes_requested`, `conflicts` | **warning** |
| `approved`, `merge.ready`, `merged` | **action** |
| summary, defaults | **info** |

---

## 4. Recovery Subsystem (packages/core/src/recovery/)

### Четыре классификации сессий

| Класс | Условие | Действие |
|-------|---------|----------|
| **live** | Runtime + workspace + agent -- все живы | `recover` (re-register) |
| **dead** | Runtime + workspace оба мертвы | `cleanup` или `escalate` |
| **partial** | Смешанное состояние (runtime жив, workspace нет, и т.д.) | `escalate` или `cleanup` |
| **unrecoverable** | Все мертво + terminal metadata | `skip` |

### Recovery Flow

1. **Scan** -- `scanner.ts` сканирует все session directories по проектам
2. **Validate** -- `validator.ts` проверяет runtime.isAlive(), workspace exists, agent.isProcessRunning()
3. **Classify** -- определяет live/dead/partial/unrecoverable
4. **Act** -- `actions.ts` выполняет recover/cleanup/escalate/skip
5. **Log** -- `logger.ts` записывает результат с timestamp, reason, metadata

### DEFAULT_RECOVERY_CONFIG

```typescript
{
  timeout: 30_000,              // 30 секунд на проверку
  parallelValidations: 5,       // 5 параллельных проверок
  autoCleanup: true,            // Автоматическая очистка dead
  maxRecoveryAttempts: 3         // Макс. 3 попытки recovery
}
```

### Recovery с ограничением попыток

Если `recoveryAttempts > maxRecoveryAttempts` -- автоматическая эскалация вместо retry. Metadata обновляется с timestamps восстановления.

### Dry-Run Mode

Все recovery actions поддерживают dry-run -- предпросмотр действий без реального выполнения.

---

## 5. Stuck Detection: Двойная проверка

### Механизм 1: Agent Activity Check (шаг 2 polling)

- Парсинг JSONL event файлов Claude Code
- Определение: `active` / `ready` / `idle` / `waiting_input` / `blocked` / `exited`
- Если `idle` duration > configured threshold (default 10m) → `stuck`

### Механизм 2: Post-PR Stuck Check (шаг 5 polling)

- Ловит ситуацию: PR открыт, но агент idle beyond threshold
- Покрывает случай когда шаг 2 пропущен/bypass

### Activity Detection via JSONL

Claude Code пишет structured JSONL event файлы. Оркестратор читает их:
- Генерирует ли агент токены?
- Ожидает ли tool execution?
- Idle?
- Завершился?

### Observability Metrics

```typescript
// Трейсы: макс. 80 на процесс
ObservabilityTraceRecord: {
  id, timestamp, component, operation, outcome,
  correlationId, projectId, sessionId, durationMs
}

// Метрики по ключу "${projectId}::${metric}"
MetricCounters: {
  total, success, failure,
  lastAt, lastSuccessAt, lastFailureAt
}
```

---

## 6. Task Decomposition (decomposer.ts)

### LLM-Driven Recursive Decomposition

1. **Classify** -- Claude определяет: atomic или composite
   - Atomic: "разработчик может реализовать напрямую без дополнительного планирования"
   - Composite: "явно содержит 2+ независимых задач"
   - Эвристика: depth >= 2 → почти наверняка atomic

2. **Decompose** -- рекурсивное разбиение composite задач:
   - Минимум 2, максимум ~7 подзадач на уровень
   - Исключает "padding tasks" (test and polish)
   - `Promise.all()` для параллельной обработки дочерних

3. **Status Propagation** -- статус поднимается от детей к родителю:
   - Все дети done → parent done
   - Любой child failed → parent failed
   - Любой child running → parent running

### Ограничение: нет replanning

Decomposer НЕ реализует:
- Перегенерацию задач после фейла
- Динамический replanning
- Retry стратегии для декомпозиции
- Обнаружение зависимостей между подзадачами

Фокус исключительно на начальном планировании, не на адаптивном выполнении.

---

## 7. Session Management: Spawn/Restore/Send

### Spawn Flow (session-manager.ts)

1. Проверка: проект не на паузе (rate limits)
2. Resolve agent selection (каскадный fallback)
3. Fetch issue metadata (non-fatal при ошибке)
4. **Atomic reservation** session ID -- предотвращает race condition
5. Create workspace (git worktree)
6. Post-create hooks + cleanup on failure
7. Generate composed prompt
8. Create runtime (tmux session)
9. Write metadata atomically
10. Post-launch setup hooks
11. Для post-launch-delivery: отправка промпта через 5-сек задержку

### Restore Flow (для восстановления упавших)

1. Validate: сессия действительно terminal (activity detection)
2. Check workspace exists → restore if plugin supports
3. Destroy stale runtime → create replacement
4. Fall back to fresh launch if restore unavailable
5. Run post-launch setup + metadata update

### Message Delivery (send)

1. Prepare session (restore if non-running)
2. Wait for interactive readiness
3. Send message + poll for confirmation (6 attempts)
4. Detection: output change, activity shift, queued marker, OpenCode timestamp
5. Unconfirmed but sent → soft success (prevents duplicate dispatch)

### Agent Selection: каскадный fallback

```
1. persistedAgent (ранее сохраненный)
2. spawnAgentOverride (для worker)
3. Role-specific project config
4. Shared project config
5. Role-specific defaults
6. Global defaults
```

---

## 8. Plugin Architecture: 8 слотов

| Слот | Назначение | Примеры |
|------|------------|---------|
| **Runtime** | Среда выполнения | tmux, process, Docker |
| **Agent** | AI-инструмент | Claude Code, Aider, Codex, OpenCode |
| **Workspace** | Изоляция кода | git worktree, clone |
| **Tracker** | Управление задачами | GitHub Issues, Linear, Jira |
| **SCM** | PR/CI lifecycle | GitHub, GitLab |
| **Notifier** | Уведомления | Desktop, Slack, Webhook |
| **Terminal** | UI наблюдение | iTerm2, Web, none |
| **Lifecycle** | State machine | Core system |

### Plugin Interface

```typescript
// Каждый плагин реализует один interface и экспортирует PluginModule
// Все interfaces определены в packages/core/src/types.ts
```

---

## 9. Сравнение с Ralph: Gap Analysis

| Аспект | Composio | Ralph (текущий) | Gap |
|--------|----------|-----------------|-----|
| **State Machine** | 17 состояний, polling 30s | 3 состояния (execute/review/done) | Composio значительно богаче |
| **Stuck Detection** | Двойная: JSONL + idle threshold | `metrics.StuckDetection` по pattern | Ralph: по повторяющимся ошибкам; Composio: по idle time |
| **CI Recovery** | Авто-пересылка CI логов агенту, retries: 2 | Нет (single-agent) | N/A для single-agent |
| **Recovery** | 4-step classify/act + maxRecoveryAttempts | Emergency stop + gate retry | Composio: graceful degradation |
| **Replanning** | Нет (initial decomposition only) | `replan` command (ручной) | Оба слабы в auto-replan |
| **Escalation** | Configurable thresholds + human notify | Emergency stop (жесткий) | Composio мягче |
| **Parallelism** | 30 agents, git worktrees | Single agent | Разный масштаб |
| **Plugin System** | 8 swappable slots | Нет (monolithic) | Composio модульнее |
| **Observability** | JSONL parsing + traces + metrics | JSONL + run metrics | Сопоставимо |

---

## 10. Паттерны для Ralph

### 10.1. Reactions System (ВЫСОКИЙ приоритет)

Ralph может перенять event-driven reactions вместо hardcoded if/else:

```yaml
# Вместо hardcoded retry logic в runner.go
reactions:
  review-findings:
    action: inject-feedback
    retries: 3
    escalateAfter: 3    # Emergency stop

  gate-reject:
    action: retry-with-feedback
    retries: 2
    escalateAfter: 2

  budget-exceeded:
    action: auto-distill
    escalateAfter: 1    # Один раз, потом stop
```

**Выгода**: декларативная конфигурация retry/escalation вместо вкрученной логики.

### 10.2. Graduated Escalation (ВЫСОКИЙ приоритет)

Вместо бинарного "retry или emergency stop":

```
Attempt 1: retry с feedback
Attempt 2: retry с усиленным feedback
Attempt 3: escalate (notify/pause/skip)
```

Composio реализует это через `retries` + `escalateAfter` на каждую реакцию.

**Для Ralph**: configurable `maxRetries` per reaction type, с escalation chain:
1. Retry → inject feedback
2. Retry → inject feedback + reduce scope
3. Escalate → skip task / abort run / notify

### 10.3. Session Classification (СРЕДНИЙ приоритет)

Четырехуровневая классификация вместо бинарной:

| Статус Ralph-сессии | Действие |
|---------------------|----------|
| **live** (clean exit, tests pass) | Accept, next task |
| **partial** (exit но с findings) | Retry with feedback |
| **dead** (crash, timeout) | Restore from checkpoint |
| **unrecoverable** (repeated failures) | Skip task, log, continue |

### 10.4. Dual Stuck Detection (СРЕДНИЙ приоритет)

Ralph уже имеет `metrics.StuckDetection` по повторяющимся паттернам. Можно добавить:

1. **Idle-based**: если агент не генерирует output > N минут → stuck
2. **Pattern-based** (уже есть): повторяющиеся ошибки
3. **Budget-based**: если cost/tokens растут но output не меняется → stuck

### 10.5. Configurable Reactions YAML (НИЗКИЙ приоритет)

Вынести retry/escalation логику в config:

```yaml
# config.yaml дополнение
reactions:
  reviewFindings:
    maxRetries: 3
    escalateAction: emergencyStop
  gateReject:
    maxRetries: 2
    escalateAction: skipTask
  budgetExceeded:
    maxRetries: 1
    escalateAction: autoDistill
```

### 10.6. Atomic Session Reservation (НИЗКИЙ приоритет)

Composio использует atomic reservation при spawn для предотвращения race conditions. Для Ralph (single agent) не критично, но полезно при будущем multi-agent расширении.

### 10.7. Recovery Dry-Run (НИЗКИЙ приоритет)

Возможность предпросмотра recovery действий без выполнения. Для Ralph: `ralph run --dry-run` который показывает план выполнения без запуска Claude.

---

## 11. Ключевые инсайты

### Что Composio делает хорошо

1. **Event-driven architecture** -- reactions как first-class concept, не ad-hoc if/else
2. **Graduated escalation** -- retries → escalate → notify, configurable per event
3. **Dual stuck detection** -- idle time + post-PR idle, покрывает разные failure modes
4. **Recovery classification** -- 4 уровня (live/dead/partial/unrecoverable) вместо binary
5. **Plugin isolation** -- 8 слотов, любой компонент заменяем
6. **Observability-first** -- structured traces, per-project metrics, atomic writes
7. **Resilience patterns** -- exponential backoff, circuit breakers, rate limit handling

### Что Composio НЕ делает

1. **Нет auto-replanning** -- decomposer создает план один раз, нет динамической перегенерации задач при фейле
2. **Нет dependency-aware scheduling** -- задачи считаются независимыми, нет DAG
3. **Нет code review quality gates** -- полагается на внешние CI + reviewer, нет встроенного code review
4. **Manual conflict resolution** -- cross-agent конфликты (два агента в одном файле) решаются вручную
5. **Нет budget management** -- нет контроля стоимости/токенов per task

### Что Ralph делает лучше

1. **Встроенный code review** -- review промпт с severity/findings/feedback loop
2. **Knowledge management** -- learnings, distillation, knowledge injection
3. **Budget awareness** -- стоимость, токены, auto-distill при превышении
4. **DAG-based planning** (v3) -- зависимости между задачами, topological sort
5. **Prompt engineering** -- structured промпты с примерами, constraints, scope guards

---

## 12. Рекомендации для Ralph v3+

### Немедленно применимые (без рефакторинга)

1. **Configurable retry per reaction type** -- вместо единого `MaxIterations`, разные лимиты для review findings vs gate reject vs budget exceed
2. **Graduated escalation chain** -- retry → retry+reduce → skip/abort вместо binary retry/stop
3. **Idle-based stuck detection** -- дополнить pattern-based детектор idle timer

### Требуют планирования

4. **Reactions как config** -- вынести retry/escalation в YAML (аналог Composio reactions)
5. **4-level session classification** -- live/partial/dead/unrecoverable вместо success/fail
6. **Recovery dry-run** -- `--dry-run` для предпросмотра плана

### Для multi-agent будущего

7. **Plugin architecture** -- отделить agent runtime от orchestration logic
8. **Atomic session reservation** -- для предотвращения race conditions
9. **Event bus** -- structured events с priority для reactions routing

---

## Источники

- [ComposioHQ/agent-orchestrator](https://github.com/ComposioHQ/agent-orchestrator) -- исходный код
- [Open-Sourcing Agent Orchestrator: 30 Parallel Agents](https://pkarnal.com/blog/open-sourcing-agent-orchestrator) -- архитектурный обзор от создателя
- [The Self-Improving AI System That Built Itself](https://composio.dev/blog/the-self-improving-ai-system-that-built-itself) -- история разработки
- [Composio Open Sources Agent Orchestrator (MarkTechPost)](https://www.marktechpost.com/2026/02/23/composio-open-sources-agent-orchestrator-to-help-ai-developers-build-scalable-multi-agent-workflows-beyond-the-traditional-react-loops/) -- обзор архитектуры
- [11 Problems Building Agents](https://composio.dev/content/11-problems-i-have-noticed-building-agents-(and-fixes-nobody-talks-about)) -- паттерны resilience
- [Running 20 AI Agents in Parallel](https://pkarnal.com/blog/parallel-ai-agents) -- практический опыт
