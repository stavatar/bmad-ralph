# Исследование: обработка невыполнимых задач в академических AI coding agents

> Дата: 2026-03-15 | Цель: паттерны failure handling, retry, abandonment, replanning для bmad-ralph

---

## Резюме

Проанализированы 5 академических систем + 1 дополнительная (RepairAgent) на предмет того, как AI coding agents обрабатывают невыполнимые задачи и адаптируют планы. Ключевой вывод: **ни одна система не имеет явного механизма "задача невыполнима"** -- все полагаются на исчерпание бюджета (итерации, стоимость, время) как proxy для невыполнимости.

### Сводная таблица

| Система | Max iterations | Cost limit | Retry mechanism | Stuck detection | Structured verdict | Replanning |
|---------|---------------|------------|-----------------|-----------------|-------------------|------------|
| SWE-Agent | 10-30 steps | $3/instance | RetryAgent (ScoreRetryLoop/ChooserRetryLoop) | Нет (format error retry) | Нет | Нет |
| AutoCodeRover | 10 context + 3 patch | ~$0.70/task | Linter + test retry loop | Нет | Нет | Stratified fallback |
| OpenHands | Configurable | Нет явного | max_iterations + dynamic extend | **Да -- StuckDetector** (5 паттернов) | AgentState enum (STUCK) | Нет |
| Agentless | Нет (pipeline) | $0.34/task | 42 patch candidates + voting | Нет | Нет | Нет (stateless) |
| CodeR | Budget $8/issue | $8/issue | Manager replanning (Plans A-D) | Нет | Manager verdict | **Да -- task graphs** |
| RepairAgent | 40 cycles | Token budget | FSM backtracking + 30 fix variants | Нет | goal_accomplished | FSM state transitions |

---

## 1. SWE-Agent (Princeton/Stanford)

**Репозиторий**: [github.com/SWE-agent/SWE-agent](https://github.com/SWE-agent/SWE-agent)
**Paper**: [arxiv.org/abs/2405.15793](https://arxiv.org/abs/2405.15793) (NeurIPS 2024)

### Архитектура retry

SWE-Agent реализует двухуровневую систему retry:

**Уровень 1 -- Format Error Recovery** (внутри DefaultAgent):
- Файл: `sweagent/agent/agents.py`
- Параметр: `max_requeries = 3` (по умолчанию)
- При ошибке парсинга (FormatError), blocked action или bash syntax error -- агент переспрашивает модель с контекстом ошибки
- Счётчик `n_format_fails` инкрементируется; при `n_format_fails >= max_requeries` -- step завершается
- History обновляется с error message, модель видит что пошло не так

**Уровень 2 -- Multi-Attempt Strategy** (RetryAgent):
- `RetryAgent` оборачивает `DefaultAgent` для множественных попыток решения
- Два типа retry loop:
  - **ScoreRetryLoop** -- оценивает решения числовым скором, выбирает лучшее
  - **ChooserRetryLoop** -- выбирает лучшее решение из нескольких попыток
- После submission: `_rloop.retry()` возвращает True -- новая попытка с reset окружения
- Оркестратор решает retry на основе оценки, не на основе hardcoded attempt count

### Exit conditions (когда агент останавливается)

| Условие | Параметр | Default | Поведение |
|---------|----------|---------|-----------|
| Cost limit | `per_instance_cost_limit` | $3.00 | `InstanceCostLimitExceededError` |
| Total cost | `total_cost_limit` | 0 (unlimited) | `TotalCostLimitExceededError` |
| API call limit | `per_instance_call_limit` | 0 (unlimited) | `InstanceCallLimitExceededError` |
| Max iterations | configurable | 10-30 | Returns trajectory as-is |
| Explicit submission | agent `submit` action | -- | Success completion |
| Abandonment | agent abandonment action | -- | Marked as abandoned |
| Context timeout | multiple consecutive timeouts | -- | Forced stop |

### Task abandonment

Агент может явно отказаться от задачи через abandonment action (если tool доступен). Abandonment отличается от completion: completed tasks возвращают patches, abandoned -- trajectory с объяснением причины остановки. Однако в практике SWE-bench большинство "отказов" -- это просто исчерпание бюджета.

### Что полезно для bmad-ralph

- **ScoreRetryLoop**: structured evaluation решения перед повтором -- ralph может оценивать quality review findings перед retry
- **Разделение format retry (quick) и solution retry (full reset)** -- два уровня retry с разной стоимостью
- **Cost tracking per instance** -- ralph уже трекает cost, но SWE-Agent делает cost limit первоклассным exit condition

---

## 2. AutoCodeRover (NUS, Singapore)

**Репозиторий**: [github.com/AutoCodeRoverSG/auto-code-rover](https://github.com/AutoCodeRoverSG/auto-code-rover)
**Paper**: [arxiv.org/abs/2404.05427](https://arxiv.org/abs/2404.05427) (ISSTA 2024)

### Двухстадийная архитектура с retry

**Stage 1 -- Context Retrieval** (до 10 итераций):
- Агент навигирует кодовую базу через 7 API (search_class, search_method, search_code, etc.), работающих на AST
- На каждой итерации (stratum) LLM решает: достаточно ли контекста для патча, или нужны дополнительные API-вызовы
- **Max iterations: 10** -- после 10 итераций context retrieval останавливается, лучший контекст передаётся в Stage 2
- Stratified approach: 3 операционных уровня (начальный поиск по описанию -> итеративное уточнение -> Spectrum-Based Fault Localization как fallback при наличии тестов)

**Stage 2 -- Patch Generation** (до 3 retry):
- Агент получает точные code snippets из buggy locations
- Генерирует патч; при неудаче (формат, синтаксис, применимость) -- retry
- **Linter validation** в retry loop: Python-специфичные ошибки (indentation) ловятся до тестов
- **Test validation** (optional): если тест-сьют доступен, патч проверяется; failing patch -- retry
- **Max retries: 3** -- после 3 попыток возвращается лучший патч

### Failure modes

- **Wrong file** (~25.4% failures): context retrieval не нашла правильный файл за 10 итераций
- **No patch**: 10 итераций retrieval + 3 retry patch = всё ещё нет валидного патча
- **Patch doesn't apply**: синтаксически корректный патч не применяется к коду (diff mismatch)
- **Test regression**: патч ломает существующие тесты

### Стоимость

< $0.70 за задачу, время < 7 минут -- значительно дешевле агентных подходов.

### Что полезно для bmad-ralph

- **Stratified fallback**: если основной подход не работает, есть fallback strategy (SBFL) -- ralph может иметь fallback для review/execute
- **Жёсткие лимиты на каждом stage**: не "общий бюджет на всё", а отдельные лимиты на localization и repair
- **Linter как early rejection**: дешёвая проверка перед дорогим test run

---

## 3. OpenHands (ex-OpenDevin)

**Репозиторий**: [github.com/OpenHands/OpenHands](https://github.com/OpenHands/OpenHands)
**Документация**: [docs.openhands.dev](https://docs.openhands.dev)

### AgentController и state machine

OpenHands -- единственная из исследованных систем с полноценной state machine и stuck detection.

**AgentState enum**:
- `IDLE` -- готов принимать задачи
- `RUNNING` -- активное выполнение
- `PAUSED` -- пауза по запросу пользователя
- `WAITING_FOR_CONFIRMATION` -- ожидание подтверждения (human-in-the-loop)
- `FINISHED` -- задача завершена
- `ERROR` -- фатальная ошибка
- `STUCK` -- агент застрял в цикле
- `DELETING` -- удаление conversation

**Метод `_step()`** (файл: `openhands/controller/agent_controller.py`, ~1400 строк):
1. Delegation Check -- перенаправление sub-agent если активен
2. Budget/Iteration Check -- проверка лимитов
3. State Check -- early return если PAUSED/STOPPED
4. **Loop Detection** -- StuckDetector проверка
5. Agent Execution -- `agent.step(state)` -> action
6. Action dispatch -> runtime

### StuckDetector -- ключевая инновация

**Файл**: `openhands/controller/stuck.py`

Детектирует 5 паттернов непродуктивного поведения:

| Паттерн | Порог | Описание |
|---------|-------|----------|
| Repetitive Action-Observation | 4+ повторений | Одно и то же действие даёт одинаковый результат |
| Repetitive Action-Error | 3+ повторений | Одно действие постоянно вызывает ошибку |
| Agent Monologue | 3+ сообщений | Агент шлёт сообщения без прогресса |
| Alternating Patterns | 6+ циклов | Два action-observation чередуются (ping-pong) |
| Context Window Errors | повторные | Ошибки управления памятью |

**Сравнение семантическое**, не по object identity:
- Actions сравниваются по tool name + content + thought
- Observations по content + tool name
- Errors по message
- Messages по content + source

**Результат**: `is_stuck()` возвращает `StuckAnalysis(loop_type, repeat_times, start_index)` -- AgentState переходит в `STUCK`, execution останавливается.

### Max iterations и dynamic extension

- `max_iterations` -- конфигурируемый лимит итераций
- **Dynamic extension**: при новом user message `_handle_message_action` добавляет `initial_max_iterations` к текущему лимиту
- Проблема: max_iterations enforcement не всегда работал корректно (issue #6857 -- агент продолжал до step 6 при `max_iterations=1`)

### Что полезно для bmad-ralph

- **StuckDetector -- прямо применимо**: ralph может детектировать stuck patterns в review findings (одни и те же findings повторяются cycle за cycle)
- **STUCK как explicit state**: не просто "бюджет кончился", а "агент явно застрял" -- разные стратегии реакции
- **Семантическое сравнение**: не строковое равенство, а сравнение по content -- устойчиво к timestamp/format differences
- **WAITING_FOR_CONFIRMATION state**: прямой аналог ralph gates

---

## 4. Agentless (UIUC)

**Репозиторий**: [github.com/OpenAutoCoder/Agentless](https://github.com/OpenAutoCoder/Agentless)
**Paper**: [arxiv.org/abs/2407.01489](https://arxiv.org/abs/2407.01489)

### Pipeline без agent loop

Agentless принципиально отличается от остальных -- это **pipeline без agent loop**, без retry в привычном смысле. Вместо итеративного агента -- три фиксированных фазы с избыточной генерацией и статистическим отбором.

### Phase 1 -- Hierarchical Localization

```
Repository structure -> Top 3 files (greedy)
    -> Classes/Functions (greedy, unlimited)
        -> Edit locations (4 samples per issue)
            -> 2 combined edit location sets
```

- Температура: greedy (0) для files и elements
- 4 samples для edit locations (последний шаг)
- Контекстное окно: +/-10 строк вокруг каждого edit location
- **Failure mode**: ground truth не в top-3 файлах (22.3% потерь на первом шаге)
- Hierarchical сужение: 3305 LoC -> 813 LoC -> 246 LoC (average)

### Phase 2 -- Repair (избыточная генерация)

- **42 патча на задачу** (21 на каждый из 2 edit location sets)
- Per set: 1 greedy + 20 sampled (temperature 0.8)
- Формат: search/replace diff
- **Failure mode**: ни один из 42 патчей не корректен (верхняя граница: 41% задач имеют решение среди всех samples)

### Phase 3 -- Patch Validation и Selection

1. **Regression test filtering**: патчи, ломающие существующие тесты, отбрасываются
2. **Reproduction test generation**: LLM генерирует тест-кейс для issue
3. **Majority voting**: нормализация через AST (удаление docstrings, canonical format), подсчёт голосов по normalized code changes
4. Топ-1 патч по голосам -- финальный submission

### Cost breakdown

| Фаза | Стоимость |
|------|----------|
| File localization | $0.02 |
| Class/Function localization | $0.02 |
| Edit location localization | $0.05 |
| Repair (42 patches) | $0.25 |
| **Total** | **$0.34/issue** |

### Что полезно для bmad-ralph

- **Избыточная генерация + voting вместо retry**: генерировать несколько вариантов решения параллельно, выбирать лучший -- альтернатива последовательным retry
- **AST-нормализация для сравнения**: при сравнении review findings между cycles -- нормализация помогает отличить "тот же finding" от "новый"
- **Жёсткий pipeline без agent autonomy**: если задача не решается pipeline'ом -- это просто failure, без бесконечных retry. Дешевле и предсказуемее
- **Стоимость $0.34** -- доказательство что pipeline может быть на порядок дешевле agent loop

---

## 5. CodeR (Huawei / PKU / SMU)

**Репозиторий**: [github.com/NL2Code/CodeR](https://github.com/NL2Code/CodeR)
**Paper**: [arxiv.org/abs/2406.01304](https://arxiv.org/abs/2406.01304)

### Multi-agent с task graphs и replanning

CodeR -- единственная система с **явным replanning** через Manager agent.

### 5 агентов

| Роль | Функция |
|------|---------|
| **Manager** | Оркестрация, выбор плана, решение retry/abandon |
| **Reproducer** | Генерация тестов для воспроизведения бага |
| **Fault Localizer** | SBFL + BM25, поиск buggy code |
| **Editor** | Модификация кода по контексту от upstream агентов |
| **Verifier** | Запуск тестов для валидации патча |

### Task Graphs (Plans A-D)

Планы -- JSON-структуры, описывающие DAG выполнения:
- **Plan A**: Reproducer -> Fault Localizer -> Editor -> Verifier (standard)
- **Plan B**: Direct resolution для простых issues
- **Plan C**: С feedback loops от тестирования
- **Plan D**: Test-driven подход с ground truth тестами

Каждый граф содержит:
- `entry`: стартовый агент
- `roles`: участвующие агенты
- `downstream`: связи success/failure между агентами
- `tasks`: подзадачи для каждого агента

### Replanning mechanism

1. Manager получает execution summary от агентов
2. При failure: красные стрелки в графе -> Manager видит что упало
3. Manager интерпретирует результат и выбирает:
   - Submit патч (success)
   - Выбрать другой план (A->B->C->D)
   - **"Give up"** -- явный отказ от задачи
4. Budget: **$8 per issue** -- жёсткий лимит стоимости

### Stop conditions

- Manager активируется с successful resolution -> submit
- Budget $8 exceeded -> forced stop
- No viable replanning options -> give up

### Что полезно для bmad-ralph

- **Manager как meta-agent**: отдельный агент, который только планирует и решает retry/abandon -- не тот же агент, который пишет код
- **Predefined plans**: набор стратегий (A, B, C, D) вместо free-form replanning -- структурированный выбор
- **Explicit "give up"**: Manager может явно сказать "эта задача невыполнима" -- structured verdict
- **Task graphs как DAG**: формализация зависимостей между фазами -- ralph уже использует DAG в plan package

---

## 6. RepairAgent (бонус)

**Paper**: [arxiv.org/abs/2403.17134](https://arxiv.org/abs/2403.17134) (ICSE 2025)

### FSM с backtracking

RepairAgent -- единственная система с **finite state machine и back-tracking**.

**4 состояния**:
1. **"Understand the bug"** -- сбор информации о failing tests, формулировка гипотезы
2. **"Collect information to fix the bug"** -- поиск repair ingredients
3. **"Try to fix the bug"** -- генерация и валидация патчей
4. **"Done"** -- терминальное состояние

**Переходы**:
- Forward: `express_hypothesis` -> автоматический переход к сбору информации
- **Backward** (backtracking): `discard_hypothesis` -> возврат к "Understand the bug"
- **Lateral**: `collect_more_information` -> возврат к сбору из стадии fix

### Budget и termination

- **Max cycles: 40** (по умолчанию)
- `write_fix` sampling: до **30 вариантов** патча за одну попытку
- Termination: `goal_accomplished` command или исчерпание 40 циклов
- Стоимость: ~270K токенов/баг (~$0.14 при GPT-3.5)

### Что полезно для bmad-ralph

- **FSM с backtracking** -- если execute не справляется, можно вернуться к review (пере-анализировать задачу)
- **discard_hypothesis** -- structured способ сказать "мой подход не работает, начну заново"
- **30 вариантов за одну попытку** -- sampling diversity на уровне одного шага

---

## Кросс-системные паттерны

### Паттерн 1: Budget exhaustion как proxy для невыполнимости

**Все системы** используют исчерпание бюджета (iterations, cost, time) как основной сигнал невыполнимости. Ни одна не имеет explicit "task is impossible" detector.

| Система | Budget type | Limit |
|---------|-----------|-------|
| SWE-Agent | Cost + iterations | $3 / 10-30 steps |
| AutoCodeRover | Iterations | 10 retrieval + 3 patch |
| OpenHands | Iterations + stuck | Configurable |
| Agentless | Fixed pipeline | 42 patches |
| CodeR | Cost | $8 |
| RepairAgent | Cycles | 40 |

**Вывод для ralph**: budget exhaustion -- необходимый, но недостаточный механизм. Нужен дополнительный signal -- stuck detection (OpenHands) или structured verdict (CodeR Manager).

### Паттерн 2: Два уровня retry

Большинство систем различают:
- **Cheap retry**: format error, syntax error -> re-prompt с контекстом ошибки (SWE-Agent `max_requeries=3`, AutoCodeRover linter retry)
- **Expensive retry**: полный reset и новая попытка (SWE-Agent RetryAgent, CodeR replanning, RepairAgent backtracking)

**Вывод для ralph**: ralph уже имеет два уровня (review feedback vs full re-execute), но не формализует разницу стоимости.

### Паттерн 3: Избыточная генерация vs итеративный retry

Два подхода к failure:
- **Итеративный** (SWE-Agent, OpenHands, RepairAgent): пробуй -> оцени -> повтори
- **Параллельный** (Agentless, AutoCodeRover patch sampling): сгенерируй много -> отфильтруй -> выбери лучший

**Вывод для ralph**: для дешёвых операций (review) -- итеративный retry. Для дорогих (execute) -- потенциально sampling с voting.

### Паттерн 4: Structured output для verdict

| Система | Verdict mechanism |
|---------|------------------|
| SWE-Agent | Abandonment action (tool call) |
| OpenHands | AgentState.STUCK / AgentState.ERROR |
| CodeR | Manager JSON verdict (submit / replan / give up) |
| RepairAgent | FSM state (goal_accomplished / budget exhausted) |
| AutoCodeRover | Implicit (best patch returned) |
| Agentless | Implicit (top-voted patch or empty) |

**Вывод для ralph**: CodeR Manager verdict -- наиболее зрелый подход. Ralph review может возвращать structured JSON: `{"verdict": "clean|retry|abandon", "reason": "...", "findings": [...]}`.

### Паттерн 5: Stuck detection

Только OpenHands имеет dedicated stuck detection. Остальные полагаются на:
- Max iterations (все)
- Cost limits (SWE-Agent, CodeR)
- Implicit (нет прогресса = бюджет кончается быстрее)

**Вывод для ralph**: behavioral stuck detection (повторяющиеся findings, одинаковые ошибки) -- сильная дифференциация. Ralph может детектировать:
- Одни и те же review findings 2+ cycles
- Execute не меняет файлы (no diff)
- Cost per cycle растёт без прогресса

### Паттерн 6: Escalation protocols

Ни одна академическая система не имеет formal escalation к человеку при невыполнимости. Все работают в batch mode (SWE-bench) без human-in-the-loop. Исключение -- OpenHands `WAITING_FOR_CONFIRMATION` state, но это user-initiated pause, не agent-initiated escalation.

**Вывод для ralph**: ralph gates -- уникальное преимущество. Формализация "агент escalate к человеку" с structured reason -- то, чего нет ни в одной академической системе.

---

## Эмпирические данные о failure rates

Из исследования "Beyond Final Code" (arxiv:2503.12374), анализ 3977 trajectories 8 top agents на SWE-Bench:

### Ошибки, от которых агенты не восстанавливаются

| Тип ошибки | Recurrence ratio | Avg repetitions |
|-----------|-----------------|-----------------|
| OSError | 71.43% | 5.80 |
| django.db.utils.IntegrityError | 57.69% | 10.47 |
| IndentationError | 50.00% | 2.44 |
| sqlite3.IntegrityError | 50.00% | 12.22 |

### Корреляция ошибок и качества

- 1-2 ошибки: 58.6% resolution rate
- 20+ ошибок: 22.6% resolution rate
- Корреляция error count <-> reasoning steps: r=0.59, p<0.001

### Failure taxonomy

- **Premature termination**: агент считает задачу решённой при нерешённых issues
- **Error accumulation**: >10 ошибок -> resolution rate обрушивается
- **Domain blind spots**: database/framework ошибки рекуррентны (агент не учится)
- **Cross-phase persistence**: 52 типа ошибок переживают solving->testing phase

---

## Рекомендации для bmad-ralph

### Немедленно применимые (epic 9+)

1. **Stuck detection по findings**: если review возвращает те же findings 2 цикла подряд (semantic match, не string equality) -- escalate или abandon
2. **Structured verdict в review output**: формализовать `{"verdict": "clean|retry|abandon", "confidence": 0.0-1.0, "reason": "..."}`
3. **Budget per phase**: отдельные лимиты на plan, execute, review (как AutoCodeRover: 10+3)
4. **Early rejection**: дешёвая проверка (lint, compile) перед дорогой (full test run)

### Среднесрочные (future epics)

5. **FSM backtracking** (RepairAgent pattern): если execute fails 2x -> вернуться к review -> переформулировать задачу
6. **Manager meta-agent** (CodeR pattern): отдельный LLM-вызов для решения retry/abandon/replan -- не тот же агент
7. **Sampling + voting** (Agentless pattern): для критических задач -- генерировать 3 решения, выбирать лучшее

### Дизайн-решения (open questions)

8. **Agent-initiated escalation**: когда агент сам решает "мне нужен человек" -- через structured output или через behavioral detection?
9. **Невыполнимость vs сложность**: как отличить "задача невозможна" от "нужно больше budget"? Ни одна система не решила это -- все используют fixed budget.
10. **Cost of stuck detection**: StuckDetector OpenHands -- runtime overhead на каждом step. При 1 агенте (ralph) overhead минимален, но семантическое сравнение findings может быть дорогим.

---

## Источники

### Papers
- [SWE-agent: Agent-Computer Interfaces Enable Automated Software Engineering](https://arxiv.org/abs/2405.15793) (NeurIPS 2024)
- [AutoCodeRover: Autonomous Program Improvement](https://arxiv.org/abs/2404.05427) (ISSTA 2024)
- [Agentless: Demystifying LLM-based Software Engineering Agents](https://arxiv.org/abs/2407.01489)
- [CodeR: Issue Resolving with Multi-Agent and Task Graphs](https://arxiv.org/abs/2406.01304)
- [RepairAgent: An Autonomous, LLM-Based Agent for Program Repair](https://arxiv.org/abs/2403.17134) (ICSE 2025)
- [Beyond Final Code: Process-Oriented Error Analysis of Software Development Agents](https://arxiv.org/abs/2503.12374)
- [AI Agentic Programming: A Survey of Techniques, Challenges, and Opportunities](https://arxiv.org/abs/2508.11126)

### Repositories
- [SWE-agent/SWE-agent](https://github.com/SWE-agent/SWE-agent) -- Princeton/Stanford
- [AutoCodeRoverSG/auto-code-rover](https://github.com/AutoCodeRoverSG/auto-code-rover) -- NUS
- [OpenHands/OpenHands](https://github.com/OpenHands/OpenHands) -- All-Hands-AI
- [OpenAutoCoder/Agentless](https://github.com/OpenAutoCoder/Agentless) -- UIUC
- [NL2Code/CodeR](https://github.com/NL2Code/CodeR) -- Huawei/PKU

### Documentation
- [SWE-agent Agent Config Reference](https://swe-agent.com/latest/reference/agent_config/)
- [SWE-agent Agent Class Reference](https://swe-agent.com/latest/reference/agent/)
- [OpenHands Stuck Detector Guide](https://docs.openhands.dev/sdk/guides/agent-stuck-detector)
- [OpenHands StuckDetector Source](https://github.com/OpenHands/OpenHands/blob/main/openhands/controller/stuck.py)
- [OpenHands AgentController Source](https://github.com/OpenHands/OpenHands/blob/main/openhands/controller/agent_controller.py)
- [DeepWiki: SWE-agent Architecture](https://deepwiki.com/SWE-agent/SWE-agent)
- [Awesome Agent Failures](https://github.com/vectara/awesome-agent-failures) -- curated failure modes collection
