# Deep Research: Ruflo -- AI Agent Orchestrator

**Дата:** 2026-03-15
**Источник:** [github.com/ruvnet/ruflo](https://github.com/ruvnet/ruflo)
**Версия:** v3.5.0 (первый production-ready релиз, 5800+ коммитов, 55 alpha-итераций)
**Лицензия:** MIT | 14k+ GitHub stars, ~500k downloads, ~100k MAU

---

## 1. Обзор проекта

Ruflo (ранее Claude Flow) -- enterprise-платформа оркестрации AI-агентов поверх Claude Code.
Превращает одиночный Claude Code в мульти-агентную среду разработки.

**Ключевые цифры:**
- 60+ специализированных агентов в 8 категориях (coder, tester, reviewer, architect, security, optimizer, researcher, documenter)
- 215 MCP-инструментов
- 4 топологии swarm: hierarchical (queen-led), mesh (peer-to-peer), ring (pipeline), star (hub-spoke)
- 5 протоколов консенсуса
- Self-learning через SONA neural architecture + Q-Learning router
- AgentDB с HNSW vector search (150x--12500x ускорение retrieval)

**Архитектура входных точек:**
- `bin/cli.js` -- CLI-интерфейс
- `bin/mcp-server.js` -- MCP-сервер для нативной интеграции с Claude Code
- Оркестрационный слой: `@claude-flow/cli` + `@claude-flow/mcp` + lifecycle hooks

---

## 2. Пять протоколов консенсуса

Ruflo реализует 5 distributed agreement protocols. Каждый обслуживается выделенным агентом-координатором.

### 2.1 Byzantine (PBFT) -- `byzantine-coordinator`

| Параметр | Значение |
|----------|----------|
| Алгоритм | Practical Byzantine Fault Tolerance |
| Fault tolerance | f < n/3 (выдерживает до 1/3 "предательских" агентов) |
| Латентность | ~100ms |
| Назначение | Adversarial environments, верификация критических решений |

**Применение в Ruflo:** Queen-led Byzantine consensus для ситуаций, когда агенты могут давать
некорректные результаты (галлюцинации, испорченный контекст). Гарантирует accurate review results.
Byzantine-координатор собирает голоса от N агентов, отсеивает аномальные ответы, принимает решение
по supermajority (2/3+1).

**Аналогия для Ralph:** Наш review-цикл (executor -> reviewer -> gate) -- это упрощённый BFT
с 2 "агентами" (executor, reviewer) и арбитром (gate). Ralph не имеет проблемы Byzantine generals
(1 агент за раз), но может перенять: множественный review с голосованием для критических задач.

### 2.2 Raft -- `raft-manager`

| Параметр | Значение |
|----------|----------|
| Алгоритм | Leader-based log replication |
| Fault tolerance | f < n/2 |
| Латентность | ~50ms |
| Назначение | Strong consistency, назначение лидера |

**Применение в Ruflo:** Выбор queen-агента в swarm. Когда queen падает, raft-manager проводит
выборы нового лидера среди доступных агентов. Log replication гарантирует, что все агенты видят
одинаковую последовательность задач.

**Аналогия для Ralph:** Ralph -- single-agent loop, лидер всегда один (claude session).
Но идея Raft полезна для будущего: если Ralph запустит параллельные агенты на разных задачах,
нужен механизм leader election для координации и разрешения конфликтов в общих файлах.

### 2.3 Gossip -- `gossip-coordinator`

| Параметр | Значение |
|----------|----------|
| Алгоритм | Epidemic spreading (push/pull) |
| Consistency | Eventual |
| Назначение | Масштабируемое распространение состояния |

**Применение в Ruflo:** Propagation состояния задач и знаний между агентами в больших swarm.
Не требует центрального координатора. Каждый агент периодически обменивается состоянием с
случайно выбранными соседями. Подходит для dissemination learnings/knowledge между агентами.

**Аналогия для Ralph:** Knowledge-bridge (LEARNINGS.md) -- это по сути gossip с одним источником.
При масштабировании Ralph на параллельные задачи: gossip protocol для синхронизации knowledge
между сессиями без центральной координации.

### 2.4 CRDT -- `crdt-synchronizer`

| Параметр | Значение |
|----------|----------|
| Алгоритм | Conflict-free Replicated Data Types |
| Consistency | Strong eventual |
| Назначение | Concurrent updates без конфликтов |

**Применение в Ruflo:** Shared context store между агентами в swarm. Когда несколько агентов
одновременно обновляют общее состояние (статусы задач, метрики, findings), CRDT гарантирует
автоматическое слияние без конфликтов. Используется для координации без блокировок.

**Аналогия для Ralph:** `review-findings.md` и `task.md` -- shared state между execute/review.
Сейчас работает через файлы (atomic overwrite), конфликтов нет (sequential execution).
При параллелизации: CRDT-подобная структура для task status tracking (G-Counter для метрик,
LWW-Register для статусов).

### 2.5 Quorum -- `quorum-manager`

| Параметр | Значение |
|----------|----------|
| Алгоритм | Tunable consistency (W + R > N) |
| Consistency | Configurable |
| Назначение | Trade-off между скоростью и consistency |

**Применение в Ruflo:** Позволяет настроить порог согласия. Например: для low-risk задач достаточно
1/3 агентов "за", для critical changes нужно 2/3+. Гибкая настройка под risk level задачи.

**Аналогия для Ralph:** Наш gate mechanism (`approve`/`deny`/`skip`) -- quorum из 1.
Идея tunable quorum: для простых задач -- автоматический approve, для epic-level изменений --
усиленная проверка (plan review + code review + test verification).

---

## 3. Failure Handling: Stuck Agent

Ruflo использует многоуровневую стратегию при зависании или падении агента:

### 3.1 Error Handling Configuration (per-agent)

```yaml
errorHandling:
  onError: "retry"          # retry | skip | halt
  maxRetries: 3             # макс. повторных попыток
  retryDelay: 2000          # задержка перед retry (ms)
  retryJitter: 500          # рандомизированный jitter для anti-thundering-herd
  fallbackAgentId: "backup-coder"  # агент-заменитель при исчерпании retries
  humanInTheLoop:
    enabled: true           # пауза и уведомление разработчика
```

### 3.2 Каскад обработки отказа

```
Agent Stuck/Failed
  |
  v
[1] Retry с exponential backoff + jitter
  |-- Успех -> продолжить workflow
  |-- Все retries исчерпаны:
      |
      v
[2] Fallback Agent (fallbackAgentId)
  |-- Задача передаётся резервному агенту
  |-- Резервный агент имеет тот же контекст через shared memory
  |-- Успех -> продолжить workflow
  |-- Fallback тоже failed:
      |
      v
[3] Human-in-the-Loop (если enabled)
  |-- Swarm приостанавливается
  |-- Разработчик получает уведомление
  |-- Ручное вмешательство: fix context, reassign, skip
  |-- Продолжение или halt
      |
      v
[4] Halt Swarm (если humanInTheLoop disabled)
  |-- Полная остановка swarm
  |-- Сохранение состояния для post-mortem
```

### 3.3 Anti-Drift Protection

Ruflo V3 включает anti-drift defaults, предотвращающие уход агентов от первоначальных целей.
Queen-агент мониторит progress и может принудительно перенаправить "застрявшего" worker-агента.

**Сравнение с Ralph:**

| Механизм | Ruflo | Ralph (текущий) | Ralph (можно перенять) |
|-----------|-------|-----------------|----------------------|
| Retry | Configurable, с jitter | maxIterations, без jitter | Добавить jitter при retry |
| Fallback agent | Отдельный агент | Нет (тот же claude) | Переключение модели/prompt при fail |
| Human-in-the-loop | Pause + notify | gate mechanism | Уже есть, расширить |
| Anti-drift | Queen monitoring | review cycle | Добавить progress tracking |
| State preservation | AgentDB persist | session.log + jsonl | Достаточно |

---

## 4. Автоматическая перегенерация задач

### 4.1 Task Decomposition

Ruflo автоматически декомпозирует задачи при получении:
1. Orchestrator принимает высокоуровневую задачу
2. Разбивает на subtasks, подходящие для каждого агента
3. Назначает subtasks по специализации агентов
4. Исполняет с мониторингом success criteria
5. Интегрирует результаты

### 4.2 Перегенерация при неудаче

Прямой документации по автоматическому replan задач при failure не найдено в публичных источниках.
Однако архитектура подразумевает:

- **Skip + Reassign:** `onError: "skip"` пропускает агента, задача может быть reassigned
- **Fallback routing:** задача уходит к fallback-агенту с другой специализацией
- **Memory persistence:** AgentDB сохраняет контекст между перезапусками, что позволяет
  resume после failure без потери прогресса
- **Self-learning:** SONA neural architecture "учится" на failures и корректирует routing

**Сравнение с Ralph:**
Ralph реализует автоматический replan через:
- `plan review` -> feedback -> regeneration (retry loop с `maxPlanReviewRetries`)
- Auto-accept при исчерпании retry (без gate-промпта)
- `InjectFeedback` для передачи замечаний в следующий цикл

Ruflo идёт дальше: fallback на другого агента и self-learning. Ralph может перенять:
**адаптивный prompt switch** при повторном failure (другой system prompt или reasoning level).

---

## 5. Cascading Failures (Agent A failed -> B,C зависят от A)

### 5.1 Механизм в Ruflo

Ruflo использует **dependency-aware orchestration** с handoff-механизмом:

```
Task A (coder) --> handoff --> Task B (tester) --> handoff --> Task C (reviewer)
```

При падении Agent A:
1. **Retry Agent A** (maxRetries раз)
2. **Fallback Agent A'** берёт ту же задачу
3. Если A всё ещё failed: **downstream agents B,C не запускаются**
4. Вся цепочка handoffs блокируется до разрешения upstream dependency
5. При `onError: "skip"`: пропуск A, B и C получают partial/empty context
6. При `onError: "halt"`: полная остановка swarm

### 5.2 Shared Context как буфер

Shared context store (backed by CRDT) позволяет:
- Agent B может начать работу с partial results от A (если A успел что-то записать)
- "Full", "summary", или "filtered" scope handoff -- настраивается per-handoff
- Memory persistence через AgentDB: даже при restart, состояние сохраняется

### 5.3 Сравнение с Ralph

Ralph имеет строго sequential pipeline: execute -> review -> gate -> execute.
Cascading failure = failed execute блокирует review. Текущая обработка:
- `emergencyGateSkip` при исчерпании бюджета
- `autoAccept` при исчерпании review retries

**Что перенять для wave-execution (Epic 15, v3-4-5):**
- DAG-based dependency tracking (уже реализован: `plan/dag.go`)
- При failure задачи в wave: skip dependents, продолжить независимые
- Partial result propagation: записывать промежуточные результаты до failure

---

## 6. Circuit Breaker Pattern

### 6.1 Реализация в Ruflo

Ruflo реализует классический circuit breaker с тремя состояниями:

```
CLOSED (нормальная работа)
  |-- failure count > threshold
  v
OPEN (все вызовы сразу отклоняются, без обращения к agent)
  |-- timeout истёк
  v
HALF-OPEN (пробный вызов)
  |-- success -> CLOSED
  |-- failure -> OPEN
```

**Дополнительно:**
- Rate limiting со sliding window (configurable limits)
- BMSSP WASM acceleration для topology optimization (352x faster)
- Интеграция с retry logic: circuit breaker предотвращает retry storm

### 6.2 Где применяется

- Защита от перегрузки Claude API (rate limits)
- Предотвращение cascading failures между swarm-агентами
- Изоляция "больных" агентов от здоровых

### 6.3 Сравнение с Ralph

| Аспект | Ruflo | Ralph |
|--------|-------|-------|
| Circuit breaker | Полный (closed/open/half-open) | Нет |
| Rate limiting | Sliding window | `sleepBetweenCycles` (фиксированный) |
| Failure isolation | Per-agent | Per-session (single agent) |
| Recovery probe | Half-open test call | Нет (просто retry) |

**Рекомендация для Ralph:**
Для текущей single-agent архитектуры circuit breaker не критичен.
Но при масштабировании на параллельные задачи (wave execution):
- Circuit breaker на Claude API: если N подряд API-вызовов failed -> пауза всех сессий
- Prevents token waste на заведомо нерабочие вызовы
- Half-open: одна пробная сессия перед возобновлением полного потока

---

## 7. Архитектурная сводка: Consensus + Failure Handling

```
                    +------------------+
                    |   Orchestrator   |
                    | (task routing,   |
                    |  decomposition)  |
                    +--------+---------+
                             |
              +--------------+--------------+
              |              |              |
        +-----+----+  +-----+----+  +-----+----+
        | Consensus |  | Circuit  |  | Error    |
        | Layer     |  | Breaker  |  | Handler  |
        | (5 proto) |  | (3-state)|  | (retry+  |
        |           |  |          |  | fallback)|
        +-----+----+  +-----+----+  +-----+----+
              |              |              |
              +--------------+--------------+
                             |
              +--------------+--------------+
              |              |              |
        +-----+----+  +-----+----+  +-----+----+
        |  Agent A  |  |  Agent B  |  |  Agent C  |
        |  (coder)  |  |  (tester) |  | (reviewer)|
        +-----+----+  +-----+----+  +-----+----+
              |              |              |
              +--------------+--------------+
                             |
                    +--------+---------+
                    |   Shared Context  |
                    |   (CRDT-backed    |
                    |    AgentDB)       |
                    +------------------+
```

---

## 8. Что Ralph может перенять (приоритизированный список)

### Высокий приоритет (реализуемо в текущей архитектуре)

1. **Retry с jitter** -- добавить рандомизацию в `sleepBetweenCycles` для предотвращения
   thundering herd при множественных ralph-инстансах на одном проекте.
   Реализация: `time.Sleep(delay + rand.Int63n(jitter))` в `runner.go`.

2. **Fallback prompt strategy** -- при повторном failure того же task, переключить
   reasoning level (high -> medium) или изменить system prompt. Аналог fallbackAgentId,
   но через prompt variation вместо смены агента.

3. **Cascading skip в wave** -- при failure задачи в wave, автоматически skip зависимых
   задач (уже подготовлено: `plan/dag.go` имеет topological sort). Передать partial results
   в следующую wave.

4. **Progress tracking / anti-drift** -- мониторинг прогресса executor по количеству
   tool_use calls, токенам, и соответствию task description. Alert/feedback injection
   при drift detection.

### Средний приоритет (при масштабировании на параллелизм)

5. **Circuit breaker на Claude API** -- при N consecutive failures (ExitError без output):
   перейти в OPEN state, подождать cooldown, пробный вызов в HALF-OPEN.
   Prevents token waste и API rate limit hits.

6. **CRDT-подобный shared state** -- при параллельном execute нескольких задач:
   conflict-free merge статусов задач и метрик. G-Counter для cost tracking,
   LWW-Register для task status.

7. **Gossip knowledge propagation** -- при параллельных сессиях: knowledge/learnings
   обнаруженные одним агентом распространяются другим без центральной координации.

### Низкий приоритет (enterprise-сценарии)

8. **Byzantine review** -- множественный review с голосованием (3 reviewer-а,
   2/3 majority для принятия). Дорого по токенам, но максимальная надёжность.

9. **Raft leader election** -- для координации параллельных ralph-инстансов,
   работающих над одним проектом. Один "master" распределяет задачи.

10. **Quorum-based gate** -- tunable approval threshold в зависимости от
    risk level задачи (auto-approve для low-risk, multi-review для high-risk).

---

## 9. Критический анализ

### Сильные стороны Ruflo
- Богатая абстракция: 5 протоколов покрывают все trade-offs consistency/availability
- Error handling chain: retry -> fallback -> human -> halt -- полная escalation ladder
- Shared memory через AgentDB + CRDT -- решает проблему state synchronization
- Self-learning: Q-Learning router оптимизирует routing на основе истории

### Слабые стороны / вопросы
- **Overengineering risk:** 5 протоколов консенсуса для AI-агентов -- это больше,
  чем реально нужно. AI-агенты не Byzantine adversaries, они просто hallucinate.
  Simpler retry + fallback решает 95% проблем.
- **Complexity cost:** 60+ агентов создают combinatorial explosion координации.
  Каждый handoff -- потенциальная точка отказа + overhead на контекст.
- **Token economics:** Byzantine consensus (N агентов голосуют) = N * token_cost_per_vote.
  Для code review: 3 reviewer * ~50K tokens = 150K tokens per review cycle.
- **Не найдено:** конкретная документация по автоматическому replan задач при cascade failure.
  Механизм skip/halt есть, но intelligent replanning (изменение порядка задач, split failed task)
  не описан в публичных источниках.

### Ralph vs Ruflo: разные парадигмы
- **Ruflo:** горизонтальное масштабирование (больше агентов = больше параллелизма)
- **Ralph:** вертикальная оптимизация (один агент, максимальная эффективность за цикл)
- Ralph оптимизирован для: sequential task execution, budget control, knowledge accumulation
- Ruflo оптимизирован для: parallel swarm execution, fault tolerance, team simulation

---

## Sources

- [GitHub: ruvnet/ruflo](https://github.com/ruvnet/ruflo)
- [Ruflo README](https://github.com/ruvnet/ruflo/blob/main/README.md)
- [Ruflo CLAUDE.md](https://github.com/ruvnet/ruflo/blob/main/CLAUDE.md)
- [Ruflo v3.5.0 Release Overview (Issue #1240)](https://github.com/ruvnet/ruflo/issues/1240)
- [Claude Flow V3 Rebuild (Issue #945)](https://github.com/ruvnet/ruflo/issues/945)
- [Ruflo Wiki: Workflow Orchestration](https://github.com/ruvnet/ruflo/wiki/Workflow-Orchestration)
- [Ruflo Wiki: Home](https://github.com/ruvnet/ruflo/wiki)
- [SitePoint: Deploying Multi-Agent Swarms with Ruflo](https://www.sitepoint.com/deploying-multiagent-swarms-with-ruflo-beyond-singleprompt-coding/)
- [SitePoint: Developer's Guide to Autonomous Coding Agents](https://www.sitepoint.com/the-developers-guide-to-autonomous-coding-agents-orchestrating-claude-code-ruflo-and-deerflow/)
- [Ry Walker Research: Claude Flow](https://rywalker.com/research/claude-flow)
- [DeepWiki: ruvnet/ruflo](https://deepwiki.com/ruvnet/ruflo)
- [MCPWorld: Ruflo v3 Enterprise AI Orchestration](https://www.mcpworld.com/en/detail/2d53b9573f825c1e5f58c2a159cb4933)
- [EveryDev.ai: Claude Flow (Ruflo)](https://www.everydev.ai/tools/claude-flow)
- [OpenClaw API: Ruflo Integration Guide](https://openclawapi.org/en/blog/2026-03-01-ruflo-api)
