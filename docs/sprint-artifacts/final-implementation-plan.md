# Финальный план реализации: Ralph Next-Gen Resilience

**Дата:** 2026-03-15
**Автор:** Главный архитектор bmad-ralph
**Основа:** 13 исследований (30+ систем), 19 замечаний критики, 6 проблем из fix-plan

---

## Контекст: что уже сделано

В текущей сессии реализованы исправления первого приоритета:

| Исправление | Файлы | Эффект |
|---|---|---|
| DirtyFiles + PreFlightCheck + commitOrphanedFixes | `runner/git.go`, `runner/preflight.go` | Защита от потери незакоммиченных изменений |
| Findings chunking с DynamicChunkSize | `runner/runner.go` | Большие review-findings не обрезаются |
| Epic file caching + SmartMergeStatus | `runner/preflight.go` | Повторная генерация не затирает done-статусы |
| clean=false findings=false = treat as clean | `runner/runner.go` | Нет ложных retry при пустом review |
| Distill pipeline fixes | `runner/knowledge_*.go` | Стабильная авто-дистилляция |
| Partial exit state preservation | `plan/state.go` | Прогресс не теряется при аварийном выходе |

---

## Индустриальный контекст (из 13 исследований)

**Ни один конкурент не решил проблему полностью.**

| Система | Stuck detection | Task abandon | Replan | Structured signal |
|---|---|---|---|---|
| OpenHands | 5 паттернов (лучший) | AgentStuckInLoopError | Нет | Нет |
| Devin v3 | Dynamic replan (частично) | Нет (push forward) | Частично | Confidence score |
| Aider | **Нет** (infinite loops) | Нет | Нет | Нет |
| Composio | State machine + idle | CI retry (84.6%) | Нет | YAML reactions |
| Gastown | Witness AI + Deacon | Bead reassign | Нет | Нет |
| Ruflo | Raft + BFT (заявлено) | Fallback agent | GOAP (не доказано) | Нет |
| LangGraph | Checkpoint replay | Нет | Replan node | past_steps |
| Amp | Oracle escalation | Нет | Нет | Нет |
| **bmad-ralph** | maxIterations + budget | Emergency skip | Нет (frozen plan) | Нет |

**Пробел в индустрии:** никто не реализовал комбинацию:
1. Behavioral detection (git-level: DiffStats, consecutive no-commit)
2. Structured exit signal (BLOCKER marker в output)
3. Cascade skip зависимых задач
4. Tail replan (пересборка хвоста плана)

Ralph может быть первым.

---

## Фаза 1: Quick Wins (1-2 дня)

Минимальные изменения с максимальным эффектом. Независимы друг от друга.

### 1.1 Каскадный skip зависимых эпиков

**Что:** Когда эпик пропущен (skip/fail), все транзитивно зависимые от него эпики автоматически помечаются `skipped-cascade` и не запускаются. Сейчас зависимые эпики выполняются вслепую, тратя бюджет на заведомо невозможный код.

**Зачем:** Решает самую опасную проблему из критики (З-1: "semantic corruption pipeline"). Экономит $5-15 на каждом каскадном провале. Bazel `--keep_going` и Airflow trigger rules реализуют этот паттерн десятилетиями; Nx использует "fail-dependent, continue-independent" по умолчанию.

**Файлы:**
- `cmd/ralph/plan.go` -- добавить `skipSet map[string]bool`, фильтрацию перед генерацией волны, восстановление при crash recovery
- `cmd/ralph/plan_test.go` -- 4 теста (direct, transitive, partial wave, recovery)

**Размер:** ~40 строк прод, ~120 строк тесты

**Зависимости:** нет

---

### 1.2 GenWave retry с exponential backoff

**Что:** Обернуть вызов `genWave()` в retry loop (default 2 попытки) с exponential backoff. При исчерпании retry -- dispatch в R/S/A menu (interactive) или auto-skip (non-interactive). Сейчас любая ошибка генерации (API timeout, rate limit) немедленно прерывает весь interleaved run.

**Зачем:** Устраняет асимметрию error recovery (З-6): execute имеет полный набор retry/backoff/gate, а генерация волны -- ничего. Composio доказал, что auto-retry CI failures с 84.6% success rate -- практичный паттерн.

**Файлы:**
- `cmd/ralph/plan.go` -- retry loop вокруг `genWave`, backoff, dispatch в R/S/A
- `config/config.go` -- новое поле `PlanMaxGenRetries int`
- `config/defaults.yaml` -- `plan_max_gen_retries: 2`
- `cmd/ralph/plan_test.go` -- 5 тестов

**Размер:** ~50 строк прод, ~120 строк тесты

**Зависимости:** нет

---

### 1.3 BLOCKER marker в execute prompt

**Что:** Добавить инструкцию в `execute.md`: "Если задача принципиально невыполнима (API не существует, зависимость несовместима), завершить сессию с последней строкой `[BLOCKER: <причина>]`". Go-код парсит последнюю строку output на наличие маркера. При обнаружении -- skip task вместо retry.

**Зачем:** Structured exit signal -- открытое пространство в индустрии (ни один из 14 конкурентов не реализовал). Amp использует Oracle для диагностики ($0.50+), мы получаем сигнал бесплатно через prompt instruction. Fallback: если LLM не следует инструкции, поведенческий детектор (Фаза 2) подстрахует.

**Файлы:**
- `runner/prompts/execute.md` -- добавить секцию "Blocker Protocol" перед Commit Rules
- `runner/runner.go` -- парсинг `[BLOCKER: ...]` в output, skip при обнаружении
- `runner/runner_test.go` -- 3 теста (blocker detected, no blocker, malformed)
- `runner/prompt_test.go` -- 1 тест (секция присутствует в prompt)

**Размер:** ~30 строк прод, ~80 строк тесты

**Зависимости:** нет

---

## Фаза 2: Core Improvements (3-5 дней)

Системные изменения: blocker detection, per-epic state, tail replan.

### 2.1 Трёхслойная blocker detection

**Что:** Комбинация трёх слоёв обнаружения блокеров:

**Слой 1 -- Behavioral (чистый Go, zero cost):**
- `DiffStats.Added == 0 && Deleted == 0` за 2+ consecutive execute-итерации
- `consecutiveNoCommit >= StuckThreshold` + одна и та же ошибка в LEARNINGS

**Слой 2 -- BLOCKER marker (из 1.3, уже реализовано):**
- Парсинг structured signal из output Claude

**Слой 3 -- Regex-based ClassifyFailure (новый):**
- Анализ diff между snapshot LEARNINGS.md и текущей версией
- Regex на ключевые фразы: "requires X which is not", "API changed", "incompatible version"
- Entity extraction: "Prisma" в задаче + "Prisma 7.5 requires adapter" в LEARNINGS = match
- Порог: min 2 retry перед классификацией (защита от false positives)

**Зачем:** OpenHands StuckDetector -- лучший в индустрии, но анализирует action/observation внутри сессии. Никто не анализирует git-level метрики (DiffStats, consecutive no-commit). Amp Oracle делает micro-diagnostic через отдельный LLM call ($0.50+); наш regex-подход бесплатный и детерминированный. Экономия: $9 из $10 на каскаде из 4 зависимых задач (см. reactive-replanning-design.md).

**Файлы:**
- `runner/classify.go` -- **новый файл**: `ClassifyFailure()`, `blockerPatterns`, `extractEntities()`
- `runner/classify_test.go` -- **новый файл**: ~10 тестов
- `runner/runner.go` -- интеграция после stuck detection, перед retry
- `runner/runner_test.go` -- 3 интеграционных теста
- `config/config.go` -- поля `BlockerDetectionEnabled bool`, `BlockerMinRetries int`, `BlockerCascade bool`
- `config/defaults.yaml` -- `blocker_detection: false` (opt-in)

**Размер:** ~120 строк прод (classify.go), ~40 строк интеграция (runner.go), ~200 строк тесты

**Зависимости:** 1.3 (BLOCKER marker)

---

### 2.2 Per-epic state persistence

**Что:** Разбить выполнение волны на per-epic шаги вместо единого `RunnerFn(mergedContent)`. После каждого успешного эпика -- обновить state. При crash recovery -- пропускать завершённые эпики внутри волны. Сейчас при crash вся волна переисполняется целиком.

**Зачем:** Устраняет проблему З-3 (wave-level atomicity грубая). Temporal использует Saga с per-step compensations. Conductor (fcoury) трекает `[x]` на уровне subtask. При wave из 5 эпиков и crash после 3-го -- экономия 3 * $0.50-$2.00 на повторном execute.

**Файлы:**
- `cmd/ralph/plan.go` -- рефакторинг execute блока: per-epic цикл, state save после каждого эпика, использование `CurrentEpic`
- `plan/state.go` -- уже поддерживает `CurrentEpic` (поле существует)
- `cmd/ralph/plan_test.go` -- 3 теста (crash recovery, partial skip, CurrentEpic tracking)

**Размер:** ~80 строк рефакторинг прод, ~100 строк тесты

**Зависимости:** 1.1 (cascade skip -- per-epic skip logic)

---

### 2.3 Tail replan (пересборка хвоста плана)

**Что:** Автоматический replan оставшихся эпиков по метрикам волны. Триггеры:
- >50% эпиков волны имеют статус skipped/skipped-cascade
- 2+ волны подряд пропущены

При срабатывании: Claude session с промптом `replan.md`, содержащим контекст завершённых эпиков + причину replanning. Новый план заменяет оставшуюся часть, DAG и waves пересчитываются. Ограничение: `PlanMaxReplans=2` (защита от бесконечного replanning).

**Зачем:** Решает З-2 (frozen plan). LangGraph formализует паттерн Plan-and-Execute с Replanner node. Критик рекомендует Вариант 3 + 5 (З-16): "блокировка зависимых + пересборка хвоста". BabyAGI и Magentic-One используют аналогичные feedback loops (past_steps -> replanner).

**Файлы:**
- `cmd/ralph/plan.go` -- `shouldReplan()`, `replanRemaining()`, пересчёт DAG/waves
- `plan/plan.go` -- `RunReplan(ctx, cfg, opts, completedEpics)` -- обёртка над `RunEpicPlanOnly`
- `plan/prompts/replan.md` -- **новый файл**: промпт для replanning
- `plan/state.go` -- поле `ReplanCount int` в `EpicState`
- `config/config.go` -- `PlanReplanThreshold float64` (default 0.5), `PlanMaxReplans int` (default 2)
- `config/defaults.yaml` -- defaults
- `cmd/ralph/plan_test.go` -- 6 тестов

**Размер:** ~100 строк прод, ~150 строк тесты, 1 новый промпт

**Зависимости:** 2.2 (per-epic state -- replan нуждается в точном списке completed)

---

### 2.4 InjectSharedFileDeps (конфликты shared_files)

**Что:** Автоматическое добавление implicit зависимостей в DAG между эпиками с пересекающимися shared_files. Эпики A и B, трогающие один файл `config.yaml`, автоматически выстраиваются в цепочку A->B (порядок из epic-plan). Проверка на циклы через DFS.

**Зачем:** Решает З-5 (shared_files не влияют на scheduling). Без этого два "независимых" эпика лезут в одни файлы и создают merge conflicts. Augment Intent решает это через живую спецификацию, но мы можем решить проще -- через DAG injection.

**Файлы:**
- `plan/dag.go` -- `InjectSharedFileDeps(epics, dag)`, `isReachable(dag, start, target)`
- `plan/dag_test.go` -- 5 тестов (no overlap, 2 epics, 3 epics chain, existing dep, cycle detection)
- `plan/validate.go` -- `shared_files_overlap` повысить до `Fatal: true`
- `plan/validate_test.go` -- обновить
- `cmd/ralph/plan.go` -- вызов между ParseEpicPlan и TopoSort

**Размер:** ~60 строк прод, ~150 строк тесты

**Зависимости:** нет (может параллельно с 2.1-2.3)

---

## Фаза 3: Advanced Features (5-10 дней)

### 3.1 verify_command -- объективный критерий успеха

**Что:** Конфигурируемая команда в `config.yaml` (`verify_command: "go test ./..."`), которую Ralph запускает как subprocess после обнаружения коммита, перед review. При failure -- feedback injection с output команды, retry execute. Пустая строка (default) = текущее поведение (backward compatible). Language-agnostic: `go test`, `npm test`, `cargo test`, `make test`.

**Зачем:** Решает З-4 (HEAD changed -- слабый критерий), З-13 ("готово" = проверяемые условия), З-14 (модель -- плохой единственный судья). Zencoder Zenflow формализует RED/GREEN/VERIFY с hard gate на каждом шаге. Композитный сигнал "коммит есть + тесты прошли + review чист" кратно надёжнее одного "HEAD changed".

**Файлы:**
- `config/config.go` -- `VerifyCommand string`, `VerifyTimeout int` (default 300s)
- `config/defaults.yaml` -- `verify_command: ""`, `verify_timeout: 300`
- `runner/runner.go` -- `runVerification(ctx)`, вызов после `consecutiveNoCommit = 0`
- `runner/runner_test.go` -- 5 тестов (success, failure+feedback, empty=skip, timeout, truncation)

**Размер:** ~60 строк прод, ~100 строк тесты

**Зависимости:** нет

---

### 3.2 Четырёхуровневая классификация сессий

**Что:** Вместо бинарного success/fail классифицировать каждую Claude-сессию в один из 4 уровней:

| Класс | Условие | Действие |
|---|---|---|
| **live** | clean exit, тесты проходят | Accept, next task |
| **partial** | exit но с findings | Retry с feedback |
| **dead** | crash, timeout, ExitError без output | Restore from checkpoint |
| **unrecoverable** | repeated failures, одинаковые ошибки | Skip task, log, continue |

Классификация влияет на выбор стратегии: retry budget разный для каждого класса.

**Зачем:** Composio реализует 4-level recovery (live/dead/partial/unrecoverable) с разными действиями на каждом уровне. Сейчас Ralph не различает "Claude crash" от "задача невыполнима" -- обе ситуации получают одинаковый retry. Graduated escalation (retry -> retry+reduce -> skip) вместо бинарного retry/stop.

**Файлы:**
- `runner/classify.go` -- добавить `ClassifySession(exitErr, output, diffStats, retryCount) SessionClass`
- `runner/classify_test.go` -- ~8 тестов
- `runner/runner.go` -- использовать классификацию для выбора стратегии retry

**Размер:** ~80 строк прод, ~120 строк тесты

**Зависимости:** 2.1 (blocker detection -- unrecoverable class)

---

### 3.3 Fallback prompt strategy

**Что:** При повторном failure того же task на 3+ retry, автоматически изменить стратегию:
1. Снизить reasoning level (`high` -> `medium`)
2. Упростить prompt (убрать learnings, оставить только task + findings)
3. Добавить explicit hint: "Предыдущие 2 попытки не удались. Попробуй кардинально другой подход."

**Зачем:** Ruflo реализует fallback через `fallbackAgentId` -- другой агент с другой специализацией. У нас один агент (Claude), но мы можем менять "личность" через prompt variation. AutoCodeRover использует stratified fallback: 3 уровня поиска, от широкого к узкому. RepairAgent имеет FSM с backtracking: `discard_hypothesis` -> возврат к пониманию бага.

**Файлы:**
- `runner/runner.go` -- логика выбора prompt strategy на основе retry count
- `session/session.go` -- передача reasoning level override
- `runner/runner_test.go` -- 3 теста

**Размер:** ~40 строк прод, ~60 строк тесты

**Зависимости:** 3.2 (session classification определяет, когда переключать стратегию)

---

### 3.4 Blocker file persistence + cascade в runner.Run

**Что:** Персистентный файл `.ralph/blockers.json` с entity-based cascade skip для `ralph run` (не только interleaved). При обнаружении blocker -- записать entity ("prisma", "auth"). Следующие задачи, содержащие entity в описании, автоматически пропускаются.

**Зачем:** Дополняет 1.1 (cascade skip в interleaved) аналогичной логикой для standalone `ralph run`. Экономит деньги: если первая из 4 prisma-задач заблокирована, оставшиеся 3 не выполняются ($4.50 экономии).

**Файлы:**
- `runner/classify.go` -- `WriteBlocker()`, `ReadBlockers()`, `FilterBlockedTasks()`
- `runner/classify_test.go` -- ~5 тестов
- `runner/runner.go` -- проверка blockers перед запуском каждой задачи

**Размер:** ~60 строк прод, ~80 строк тесты

**Зависимости:** 2.1 (ClassifyFailure)

---

### 3.5 NDI -- Nondeterministic Idempotence checkpoints

**Что:** Перед каждой execute-сессией сохранять snapshot ключевых файлов (sprint-tasks.md, LEARNINGS.md) в `.ralph/checkpoints/<task-hash>/`. При crash -- новая сессия видит, что уже сделано, и доделывает. Git worktree state уже является implicit checkpoint; нужно добавить explicit checkpoint для Ralph-specific state.

**Зачем:** Gastown (Steve Yegge) формализовал NDI как ключевую концепцию: путь агента хаотичен, но результат идемпотентен. Если агент умирает на середине -- новый агент смотрит на persistent state и доделывает. Ralph уже частично реализует NDI через `ReconcileOnStartup`, но без explicit checkpoint.

**Файлы:**
- `runner/checkpoint.go` -- **новый файл**: `SaveCheckpoint()`, `LoadCheckpoint()`
- `runner/checkpoint_test.go` -- **новый файл**: ~6 тестов
- `runner/runner.go` -- вызов SaveCheckpoint перед execute, LoadCheckpoint при startup

**Размер:** ~50 строк прод, ~80 строк тесты

**Зависимости:** нет

---

### 3.6 Формальные инварианты и validation contract

**Что:** Добавить секцию "Invariants" в wave execution:
1. Зависимый эпик НЕ МОЖЕТ исполняться, если dependency имеет статус skipped/failed
2. Задача НЕ МОЖЕТ быть помечена done, если verify_command не пройден
3. Волна НЕ МОЖЕТ начаться, если предыдущая волна не завершена (все эпики resolved)

Validate на каждом шаге; при нарушении -- panic с detailed error.

**Зачем:** Решает З-8 (нет явных инвариантов), З-12 ("система успешно продолжает после смыслового нарушения"), З-15 (формальное правило блокировки пометки done). Temporal использует deterministic replay -- любое отклонение от инвариантов = NonDeterministicError. Для Ralph аналог -- assertion checks в критических точках.

**Файлы:**
- `cmd/ralph/plan.go` -- assertion checks перед/после каждой фазы
- `plan/validate.go` -- `ValidateWaveInvariants(state, waveEpics, skipSet)`
- `plan/validate_test.go` -- ~5 тестов

**Размер:** ~40 строк прод, ~80 строк тесты

**Зависимости:** 1.1 (cascade skip), 3.1 (verify_command)

---

## Таблица: файлы x пункты плана

| Файл | 1.1 | 1.2 | 1.3 | 2.1 | 2.2 | 2.3 | 2.4 | 3.1 | 3.2 | 3.3 | 3.4 | 3.5 | 3.6 |
|---|:--:|:--:|:--:|:--:|:--:|:--:|:--:|:--:|:--:|:--:|:--:|:--:|:--:|
| `cmd/ralph/plan.go` | X | X | | | X | X | X | | | | | | X |
| `cmd/ralph/plan_test.go` | X | X | | | X | X | | | | | | | |
| `config/config.go` | | X | | X | | X | | X | | | | | |
| `config/defaults.yaml` | | X | | X | | X | | X | | | | | |
| `runner/runner.go` | | | X | X | | | | X | | X | X | X | |
| `runner/runner_test.go` | | | X | X | | | | X | | X | | | |
| `runner/classify.go` | | | | X | | | | | X | | X | | |
| `runner/classify_test.go` | | | | X | | | | | X | | X | | |
| `runner/checkpoint.go` | | | | | | | | | | | | X | |
| `runner/prompts/execute.md` | | | X | | | | | | | | | | |
| `runner/prompt_test.go` | | | X | | | | | | | | | | |
| `plan/dag.go` | | | | | | | X | | | | | | |
| `plan/dag_test.go` | | | | | | | X | | | | | | |
| `plan/validate.go` | | | | | | | X | | | | | | X |
| `plan/validate_test.go` | | | | | | | X | | | | | | X |
| `plan/plan.go` | | | | | | X | | | | | | | |
| `plan/state.go` | | | | | | X | | | | | | | |
| `plan/prompts/replan.md` | | | | | | X | | | | | | | |
| `session/session.go` | | | | | | | | | | X | | | |

**Горячие точки:**
- `cmd/ralph/plan.go` -- 6 пунктов (1.1, 1.2, 2.2, 2.3, 2.4, 3.6). Строгий порядок: 1.1 первым.
- `runner/runner.go` -- 6 пунктов (1.3, 2.1, 3.1, 3.3, 3.4, 3.5). Точки вставки разные, конфликтов мало.
- `runner/classify.go` -- 3 пункта (2.1, 3.2, 3.4). Новый файл, конфликтов нет.

---

## Порядок реализации (граф зависимостей)

```
Фаза 1 (параллельно, 1-2 дня):
  1.1 Cascade skip ──────────┐
  1.2 GenWave retry ─────────┤ (независимы)
  1.3 BLOCKER marker ────────┘

Фаза 2 (последовательно, 3-5 дней):
  2.4 InjectSharedFileDeps ──── (независим, можно параллельно с 2.1)
  2.1 Blocker detection ─────── зависит от 1.3
  2.2 Per-epic state ────────── зависит от 1.1
  2.3 Tail replan ───────────── зависит от 2.2

Фаза 3 (последовательно, 5-10 дней):
  3.1 verify_command ────────── независим
  3.2 4-level classification ── зависит от 2.1
  3.3 Fallback prompt ───────── зависит от 3.2
  3.4 Blocker file persistence ─ зависит от 2.1
  3.5 NDI checkpoints ───────── независим
  3.6 Формальные инварианты ─── зависит от 1.1, 3.1
```

---

## Общая оценка

| Метрика | Фаза 1 | Фаза 2 | Фаза 3 | Итого |
|---|---|---|---|---|
| **Строки прод-кода** | ~120 | ~360 | ~330 | **~810** |
| **Строки тестов** | ~320 | ~600 | ~420 | **~1340** |
| **Новые файлы** | 0 | 3 | 2 | **5** |
| **Новые поля конфига** | 1 | 5 | 3 | **9** |
| **Новые промпты** | 0 | 1 | 0 | **1** |
| **Breaking changes** | 0 | 0 | 0 | **0** |
| **Дни работы** | 1-2 | 3-5 | 5-10 | **9-17** |

---

## Что Ralph получит в итоге

### До реализации (текущий Ralph)

```
План заморожен → Claude retry в пустоту → $10+ потеряно на каскаде
→ зависимые эпики выполняются вслепую → "semantic corruption"
→ crash теряет прогресс волны → ручное вмешательство
→ "HEAD changed" = единственный сигнал успеха
```

### После реализации (Ralph Next-Gen)

```
1. Blocker detected (3 слоя) → cascade skip зависимых ($9 экономии)
2. Plan broken → tail replan автоматически → новые задачи с учётом реальности
3. Crash → per-epic recovery → потеря максимум 1 эпика, не всей волны
4. verify_command → объективная проверка → "коммит + тесты + review" = done
5. Fallback strategy → другой подход после N retry → меньше wasteful loops
```

### Отличие от конкурентов

| Возможность | Ralph Next-Gen | OpenHands | Devin | Composio | Gastown |
|---|---|---|---|---|---|
| **Трёхслойная blocker detection** | Behavioral + Marker + Regex | 5 паттернов (лучший) | Confidence (ненадёжно) | Idle timer | Witness AI |
| **Cascade skip зависимых** | Автоматический DAG cascade | Нет | Нет | Нет | Нет |
| **Tail replan** | Автоматический по метрикам | Нет | Частично (v3) | Нет | Нет |
| **Объективный verify** | Configurable команда | Нет | CI (indirect) | CI injection | Нет |
| **Per-epic state** | Crash recovery | Checkpoint | Нет | State machine | Beads |
| **Стоимость detection** | $0 (regex + git) | $0 (Python) | $0.50+ | $0 | $0.50+ (LLM) |
| **DAG-based planning** | Полный DAG + toposort | Нет | Нет | Нет (flat) | Нет |

**Ключевое преимущество Ralph:** единственная система с комбинацией DAG-based planning + трёхслойная blocker detection + cascade skip + tail replan + objective verification. Все остальные решают подмножество проблем.

---

## Риски и митигации

| Риск | Вероятность | Митигация |
|---|---|---|
| **False positive blockers** (regex слишком агрессивен) | Средняя | `blocker_detection: false` по умолчанию (opt-in), `blocker_min_retries: 2` |
| **Replan генерирует худший план** | Средняя | `PlanMaxReplans=2`, replan failure не фатальна (продолжаем по старому плану) |
| **Per-epic state ломает существующие тесты** | Низкая | Рефакторинг execute блока, не изменение контракта RunnerFn |
| **verify_command timeout** | Низкая | `verify_timeout: 300` (5 мин), context.WithTimeout |
| **Горячая точка cmd/ralph/plan.go** | Высокая | Строгий порядок PR: 1.1 -> 2.2 -> 2.3. Каждый PR мержится до начала следующего |
| **BLOCKER marker игнорируется Claude** | Высокая | Слой 1 (behavioral) и Слой 3 (regex) подстраховывают |

---

## Чего НЕ делать (уроки из исследований)

1. **Не полагаться на confidence self-assessment** -- урок Devin: "confidently wrong"
2. **Не делать infinite retry без behavioral checks** -- урок Aider: $13 за один loop
3. **Не делать GOAP** -- Ruflo заявляет, но не доказывает; overengineering для coding
4. **Не делать consensus protocols** -- Ralph single-agent, BFT/Raft не нужны
5. **Не делать AI-based Witness** -- дорого для single-agent pipeline ($0.50+ за call)
6. **Не ожидать, что structured exit (BLOCKER marker) будет работать в 100%** -- LLM не всегда следуют инструкциям, поэтому 3 слоя защиты
7. **Не увеличивать max_turns** -- budget exhaustion != невыполнимость; больше turns = больше waste
