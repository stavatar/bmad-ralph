# Архитектурный анализ: Replanning v2 — Варианты, комбинации, рекомендации

Дата: 2026-03-17 | Аналитик: Claude Opus 4.6 (1M context)
Входы: brainstorm-replan-v2.md (8+6 вариантов), 6 исследований, runner.go, execute.md, ralph loop philosophy

---

## Часть I: Оценка каждого варианта

---

### Level 1: Task Rewrite — 8 вариантов

---

#### Variant 1: Error Injection (append verify errors к prompt)

**Суть:** При stuck — дописать verify_command ошибки в append-system-prompt с инструкцией "задача может быть неправильной, верь ошибкам."

**Осуществимость для ralph:** ВЫСОКАЯ. ~30 строк в execute loop, после stuck detection (runner.go:1283-1295). Механизм `appendSysPrompt` уже существует (строка 1081). Не требует новых зависимостей.

**Конкуренты:** Composio CI Failure Injection — точный аналог. Инжектит CI failure log в сессию агента. Результат: "improved first-attempt success." Но Composio не говорит "задача может быть неправильной" — просто показывает ошибку.

**Риск:** НИЗКИЙ. Контекст в append-system-prompt исчезает между сессиями (не мутирует sprint-tasks.md). Худший случай — Claude игнорирует inject, ничего не ухудшается.

**Ключевая проблема:** Claude следует TASK DESCRIPTION, не LEARNINGS/appendixes. Философия ralph loop прямо говорит: "Claude follows the TASK DESCRIPTION." Inject в append-system-prompt — это по сути LEARNINGS-уровень, который владелец уже назвал ненадёжным.

| Метрика | Оценка |
|---------|--------|
| Value | 4/10 |
| Complexity | 1/10 |
| Risk | 1/10 |

**Вердикт:** Полезен как первый дешёвый шаг, но эффективность ограничена. Не решает "задача говорит используй create(), а нужно constructor()."

---

#### Variant 2: Haiku Micro-Rewrite (дешёвая модель переписывает задачу)

**Суть:** Haiku-class модель за $0.02-0.10 переписывает описание задачи на основе verify_command ошибок + JSONL фрагментов.

**Осуществимость:** СРЕДНЯЯ. Требует нового session launch с другой моделью. Ralph session.go поддерживает Model field в Options (строка 1078). Но: Haiku не имеет tool access — single-turn text-in/text-out. Нужна новая функция `rewriteTaskViaLLM()` ~80 строк.

**Конкуренты:** Amp Oracle pattern — эскалация к более мощной (не дешёвой) модели для анализа failure. Inverse pattern: Amp поднимает качество, Variant 2 снижает стоимость. Никто в индустрии не использует дешёвый LLM для перезаписи задачи.

**Риск:** СРЕДНИЙ. Haiku может галлюцинировать неправильные имена функций/файлов. Без tool access не может проверить реальное состояние кодовой базы. Rewrite может быть хуже оригинала.

| Метрика | Оценка |
|---------|--------|
| Value | 6/10 |
| Complexity | 4/10 |
| Risk | 5/10 |

**Вердикт:** Хорошее соотношение цена/результат для типичных случаев (неправильное имя API, устаревший путь файла). Не подходит для сложных архитектурных несоответствий.

---

#### Variant 3: Task Amendment (дописать NOTE к задаче)

**Суть:** Не переписывать задачу, а дописать `NOTE (auto-generated):` блок с ошибками из verify_command. Персистентно — остаётся в sprint-tasks.md.

**Осуществимость:** ВЫСОКАЯ. `InjectFeedback()` уже существует в runner.go (строка 1289). Можно расширить формат: вместо `USER FEEDBACK:` — `EXECUTION NOTE:` с structured error data. ~50 строк.

**Конкуренты:** Augment Intent Living Spec — spec обновляется по мере работы агентов. NOTE — это примитивная форма living task spec.

**Риск:** НИЗКИЙ. NOTE аддитивен, не разрушает оригинальный AC. Claude видит NOTE в `__TASK_CONTENT__` при каждом retry. Но проблема из Variant 1 сохраняется: Claude может следовать AC буквально, игнорируя NOTE.

**Ключевое отличие от Variant 1:** Variant 1 — ephemeral (append-system-prompt, исчезает). Variant 3 — persistent (в sprint-tasks.md, видна всем retry). Это значительно лучше для мульти-итерационной модели.

| Метрика | Оценка |
|---------|--------|
| Value | 5/10 |
| Complexity | 2/10 |
| Risk | 1/10 |

**Вердикт:** Лучше Variant 1, дешевле Variant 2. Хороший промежуточный шаг. Но не меняет AC — Claude всё равно будет пытаться реализовать "create PrismaClient" даже с NOTE "createClient не существует."

---

#### Variant 4: Scoped Rewrite with Code Context (Opus с Read access)

**Суть:** Полноценная Claude-сессия (та же модель) с Read-only tool access. Может читать файлы, чтобы найти реальные API/функции. Выдаёт переписанную задачу.

**Осуществимость:** СРЕДНЯЯ-ВЫСОКАЯ. Та же инфраструктура что execute session, но с другим prompt. Нужно ограничить: Read-only (без Write/Edit). В Claude Code нет granular tool permissions — нужно через prompt discipline. ~120 строк.

**Конкуренты:** Devin v3.0 dynamic re-planning — ближайший аналог. Planner-агент перестраивает стратегию с доступом к кодовой базе. Но Devin не переписывает task description, а меняет внутреннюю стратегию.

**Риск:** ВЫСОКИЙ. $0.20-0.50 за rewrite — дорого для уровня "одна задача". Claude может попытаться РЕШИТЬ задачу вместо переписывания (scope creep). "DO NOT WRITE CODE" в prompt — ненадёжная инструкция.

| Метрика | Оценка |
|---------|--------|
| Value | 8/10 |
| Complexity | 6/10 |
| Risk | 7/10 |

**Вердикт:** Самый надёжный rewrite (потому что ВИДИТ код), но дорогой и рискованный. Phase 2/3, не Phase 1. Или только как fallback после Variant 2.

---

#### Variant 5: Task Diff from Transcript (извлечь fix из JSONL)

**Суть:** Парсить JSONL transcript сессии, найти что Claude САМА обнаружила (grep результаты, Read результаты), построить correction map, применить к описанию задачи.

**Осуществимость:** НИЗКАЯ-СРЕДНЯЯ. Требует JSONL parsing infrastructure — нового кода. JSONL формат Claude Code не документирован стабильно, может меняться. Путь к файлам: `C:\Users\{user}\.claude\projects\{hash}\*.jsonl` — platform-specific.

**Конкуренты:** Никто не парсит transcript для автоматического извлечения corrections. OpenHands StuckDetector парсит actions/observations, но для detection, не correction.

**Риск:** ВЫСОКИЙ. Зависимость на внутренний формат Claude Code. JSONL может быть 100KB+ — нужна selective extraction. Сложная логика различения "Claude нашла ответ" от "Claude искала и не нашла."

| Метрика | Оценка |
|---------|--------|
| Value | 7/10 |
| Complexity | 8/10 |
| Risk | 7/10 |

**Вердикт:** Теоретически самый точный rewrite (ground truth из реального exploration). Практически слишком сложен для Phase 1. Отложить indefinitely — verify_command даёт 80% той же информации за 0% сложности.

---

#### Variant 6: Pre-Execute Readiness Check (verify_command ДО execute)

**Суть:** Перед каждым execute — проверить file references в задаче через os.Stat. Если файлы не найдены — trigger rewrite ПЕРЕД тратой $0.50 на execute.

**Осуществимость:** ВЫСОКАЯ. `PreFlightCheck()` уже существует (runner.go:994). Расширить: парсить taskText на паттерны путей, проверить os.Stat. ~60 строк.

**Конкуренты:** Augment Intent spec-level pre-validation. Cursor Plan Mode — agent исследует codebase перед execution. Zencoder spec anchoring — ошибки ловятся на уровне spec.

**Риск:** НИЗКИЙ. Happy path — $0, секунды. Worst case — false positive блокирует валидную задачу. Mitigation: проверять только explicit file paths (с `/`), не general keywords.

**Важно:** Variant 6 — это НЕ rewrite. Это TRIGGER для rewrite. Комплементарен любому другому варианту.

| Метрика | Оценка |
|---------|--------|
| Value | 7/10 |
| Complexity | 3/10 |
| Risk | 2/10 |

**Вердикт:** Однозначно включить. Самый высокий ROI. Предотвращает $0.50 waste на каждую задачу со stale references. Foundation для всех других вариантов.

---

#### Variant 7: Resume Rewrite (--resume с инструкцией переписать задачу)

**Суть:** `--resume` на stuck сессии с prompt "STOP implementing. Перепиши задачу." Claude уже видела ошибки.

**Осуществимость:** СРЕДНЯЯ. `--resume` + session ID tracking существуют. Но: Claude Code `--resume` не гарантирует переключение из "implement" в "analyze" mode. Context window может быть заполнен.

**Конкуренты:** LangGraph checkpoint + replay — resume с изменённым state. RepairAgent FSM backtracking — возврат к предыдущему состоянию. Но никто не resume с "перепиши задачу."

**Риск:** ВЫСОКИЙ. Claude сопротивляется mode switching — задокументировано в brainstorm. "Claude may try to fix the code instead of rewriting the task." Нет гарантии, что output будет task rewrite, а не code change.

| Метрика | Оценка |
|---------|--------|
| Value | 5/10 |
| Complexity | 3/10 |
| Risk | 8/10 |

**Вердикт:** Привлекательная идея (контекст уже есть), но ненадёжная на практике. Отложить — Variant 2 (Haiku) дешевле и предсказуемее.

---

#### Variant 8: Human-Assisted Rewrite (спросить человека)

**Суть:** В emergency gate добавить [w] Rewrite — человек описывает что менять, LLM переписывает.

**Осуществимость:** ВЫСОКАЯ. Gate system уже имеет approve/skip/quit/retry (gates.go). Добавить "rewrite" action — ~60 строк. GatePromptFunc уже принимает taskText.

**Конкуренты:** LangGraph human-in-the-loop interrupt. OpenHands WAITING_FOR_CONFIRMATION. Augment Intent pause + rewrite spec. Хорошо известный паттерн.

**Риск:** НИЗКИЙ (для interactive mode). Человек знает intent лучше LLM. Но: блокирует non-interactive mode. Нужен fallback.

| Метрика | Оценка |
|---------|--------|
| Value | 6/10 |
| Complexity | 3/10 |
| Risk | 2/10 |

**Вердикт:** Естественное расширение gate system. Но владелец сказал "replan must be AUTOMATIC." Для interactive mode — Phase 2. Non-interactive fallback к Variant 2/3.

---

### Level 2: Plan Regeneration — 6 вариантов

---

#### Variant A: Tail Replan (все оставшиеся волны)

**Суть:** Пересобрать все невыполненные волны. Полная Claude-сессия с контекстом completed + failed + remaining.

**Осуществимость:** СРЕДНЯЯ. `cmd/ralph/replan.go` уже существует (ручной `ralph replan`). Нужно интегрировать в runInterleaved(). CRITICAL defect F2.3-D1: `for waveIdx` loop не может продолжить после replan с новыми волнами — нужна реструктуризация wave loop.

**Конкуренты:** LangGraph replanner — эталон. BabyAGI Task Creation Agent. Magentic-One Task Ledger revision. Хорошо известный паттерн.

**Риск:** ВЫСОКИЙ. Wave loop restructure (F2.3-D1). EpicNumber recalculation (F2.3-D2). Cached epic files stale (F2.3-D4). $0.50-2.00 за replan.

| Метрика | Оценка |
|---------|--------|
| Value | 9/10 |
| Complexity | 8/10 |
| Risk | 7/10 |

**Вердикт:** Самый мощный Level 2, но самый сложный. Phase 2 minimum, скорее Phase 3.

---

#### Variant B: Epic-Scoped Replan (только текущий эпик)

**Суть:** Пересобрать задачи только текущего эпика. Другие эпики не трогаются.

**Осуществимость:** ВЫСОКАЯ. Уже есть `ralph replan` который пересобирает sprint-tasks.md для одного эпика. Нужно: вызвать из runInterleaved() для конкретного epicID, заменить sprint-tasks-{epicID}.md, перезапустить runner.Run для этого эпика.

**Конкуренты:** CodeR Manager replanning — выбор альтернативного плана (A/B/C/D) для одного issue. Ближайший аналог epic-scoped replan.

**Риск:** СРЕДНИЙ. Меньший scope = меньший blast radius. Но: не ловит cross-epic dependency проблемы.

| Метрика | Оценка |
|---------|--------|
| Value | 7/10 |
| Complexity | 5/10 |
| Risk | 4/10 |

**Вердикт:** Лучшее соотношение value/complexity для Phase 1. Scope ограничен, risk контролируем. Рекомендую как первый Level 2.

---

#### Variant C: Cascade Replan (failed epic + зависимые)

**Суть:** BFS по DAG от failed epic, replan затронутого подграфа.

**Осуществимость:** СРЕДНЯЯ. DAG уже есть в `plan/dag.go`. BFS/cascade skip (F-1) уже запланирован в Foundation. Расширить: вместо skip — replan affected subgraph.

**Конкуренты:** Bazel Skyframe invalidation — bottom-up invalidation зависимых узлов. Nx affected — вычисление затронутых проектов. Хорошо известный паттерн в build systems.

**Риск:** СРЕДНИЙ-ВЫСОКИЙ. Subgraph extraction сложнее полного tail replan. Implicit dependencies (shared files) не в DAG.

| Метрика | Оценка |
|---------|--------|
| Value | 7/10 |
| Complexity | 7/10 |
| Risk | 5/10 |

**Вердикт:** Elegant, но сложнее Variant B при похожем value. Phase 2-3. Имеет смысл только после F-1 (cascade skip).

---

#### Variant D: Task Insertion (вставить 1-3 новых задачи)

**Суть:** Не replan, а insert. Обнаружить missing prerequisite, добавить задачу перед stuck задачей.

**Осуществимость:** ВЫСОКАЯ. Задача = строка в sprint-tasks.md. Insert = InjectFeedback-подобная функция. Обнаружение: regex на verify_command output ("undefined:", "module not found", "not a function"). ~100 строк.

**Конкуренты:** BabyAGI Task Creation Agent — создаёт новые задачи на основе результатов. Единственный конкурент с dynamic task insertion. Но BabyAGI оперирует микро-задачами.

**Риск:** СРЕДНИЙ. Inserted prerequisite может сама потребовать prerequisite (turtle problem). Max 1 insertion deep — разумное ограничение.

| Метрика | Оценка |
|---------|--------|
| Value | 7/10 |
| Complexity | 4/10 |
| Risk | 4/10 |

**Вердикт:** Самый дешёвый Level 2. Решает конкретный класс проблем (missing prerequisite) хорошо. Хорошо комбинируется с Variant B как fallback.

---

#### Variant E: Plan Validation Gate (проверить, потом решить)

**Суть:** После каждой волны — алгоритмическая проверка: все ли файлы/функции из оставшихся задач существуют? Replan только если validation fails.

**Осуществимость:** ВЫСОКАЯ. os.Stat checks на файлы из задач. ~150 строк (parser + validator). $0 в happy path.

**Конкуренты:** Augment Intent spec-level pre-validation. Zencoder spec anchoring. Research-replan-strategies.md Strategy 11 (Reality Reconciliation) — фактически то же самое, вид сбоку.

**Риск:** НИЗКИЙ. Validation — read-only. False positives = unnecessary replan, но replan можно отменить через diff check.

| Метрика | Оценка |
|---------|--------|
| Value | 6/10 |
| Complexity | 5/10 |
| Risk | 2/10 |

**Вердикт:** Хороший "guard" перед дорогим replan. Комбинируется с любым другим Level 2.

---

#### Variant F: Human-Triggered Replan (R/S/A/P menu)

**Суть:** Добавить [P] Replan к wave failure gate. Человек выбирает scope.

**Осуществимость:** ВЫСОКАЯ. Gate system уже есть. ~60 строк. Trivial extension.

**Конкуренты:** LangGraph human-in-the-loop interrupt. Все gate-based системы.

**Риск:** НИЗКИЙ. Non-interactive fallback — auto-replan (Variant B или A по threshold).

| Метрика | Оценка |
|---------|--------|
| Value | 5/10 |
| Complexity | 2/10 |
| Risk | 1/10 |

**Вердикт:** Тривиальная реализация, но противоречит "replan must be automatic." Включить как бонус к любому auto-replan.

---

## Часть II: Оптимальные комбинации

### Какие Level 1 варианты работают вместе

Варианты образуют естественную эскалацию по стоимости:

```
$0       -> Variant 6 (Pre-Execute Check) — предотвращение
$0       -> Variant 1 (Error Injection) — дешёвый подсказ
$0-0.02  -> Variant 3 (Task Amendment) — persistent подсказ
$0.02-0.10 -> Variant 2 (Haiku Rewrite) — переписывание задачи
$0.20-0.50 -> Variant 4 (Opus Rewrite) — переписывание с пониманием кода
```

**Variant 5 (JSONL Diff)** — не вписывается: высокая complexity, marginal benefit поверх verify_command.
**Variant 7 (Resume)** — не вписывается: ненадёжный mode switching.
**Variant 8 (Human)** — orthogonal: interactive-only fallback на любом уровне.

### Какой Level 2 лучший для Phase 1

**Variant B (Epic-Scoped Replan)** — однозначно.

Причины:
1. Ограниченный scope = контролируемый risk
2. `ralph replan` инфраструктура уже существует
3. Не требует wave loop restructure (F2.3-D1)
4. Естественно вписывается в per-epic execution модель
5. $0.20-0.50 — приемлемая стоимость

**Variant D (Task Insertion)** — лучший дополнительный Level 2: решает отдельный класс проблем (missing prerequisite) за $0.05-0.20.

### Эскалационная цепочка

```
TRIGGER: задача без прогресса N итераций (dirty files не меняются)

Step 0: Pre-Execute Check (V6)           Cost: $0, Time: 2s
  Перед каждой задачей проверить file references.
  Если broken → Step 2 сразу (skip Step 1).

Step 1: Error Injection (V1)             Cost: $0, Time: 0s
  Append verify_command errors к execute prompt.
  Max 2 retry с injection. Если нет прогресса → Step 2.

Step 2: Task Amendment (V3)              Cost: $0, Time: 1s
  Append structured NOTE к задаче в sprint-tasks.md.
  1 retry с NOTE. Если нет прогресса → Step 3.

Step 3: Haiku Rewrite (V2)              Cost: $0.05, Time: 10s
  Haiku переписывает задачу.
  1 retry с rewritten task. Если нет прогресса → Step 4.

Step 4A [missing prereq detected]:
  Task Insertion (VD)                    Cost: $0.10, Time: 15s
  Insert prerequisite task, retry original.

Step 4B [no clear prereq]:
  Epic Replan (VB)                       Cost: $0.30, Time: 30s
  Regenerate remaining tasks of current epic.

Step 4C [interactive mode]:
  Human gate (V8 + VF)                   Cost: human, Time: human
  R/S/A/W/P menu.

HARD STOP: max 2 rewrites per task, max 1 replan per epic, max 3 replans per run.
```

---

## Часть III: 4 полных system design

---

### Design 1: "Минималист" — только дешёвые сигналы ($0)

**Философия:** Не тратить деньги на replan. Дать Claude максимум информации, пусть сама разбирается.

**Поток:**
1. **Pre-Execute Check (V6):** Перед каждой задачей — os.Stat на файлы из описания. Если missing → поиск rename через `git diff --name-status`.
2. **Error Injection (V1):** При stuck (3 итерации без progress) — append verify_command output к prompt. "Trust ACTUAL ERRORS over task description."
3. **Task Amendment (V3):** Если Error Injection не помогла (ещё 2 итерации) — append structured NOTE к sprint-tasks.md. Персистентно для всех retry.
4. **Skip + Cascade (F-1):** Если ничего не помогло — skip задачу, cascade skip зависимых эпиков.
5. **Human message:** При >50% wave skipped — лог "⚠ 60% плана заблокировано. Запустите `ralph plan --replan`."

**Стоимость per stuck event:** $0
**Общая сложность:** ~140 строк (V6: 60 + V1: 30 + V3: 50)
**Время реализации:** 3-4 дня

**Какие issues решает:**
- P-04 (stuck detection) — частично, через dirty files progress (F-5)
- P-08 (verify_command) — F-2 даёт сигнал, V1/V3 используют
- P-01 (cascade) — F-1
- P-21 (runtime incompat) — V6 ловит stale file references

**Какие НЕ решает:**
- P-06 (auto replan) — нет, только ручной
- P-22 (LEARNINGS → replan) — нет
- Задачи с неправильным подходом (не stale references, а wrong architecture)

**Пример сценарио:**
> Задача: "Implement DAG validation using `plan.BuildDAG` from `plan/dag.go`."
> V6: проверяет — plan/dag.go существует, `BuildDAG` найден grep'ом. OK.
> Execute: Claude не может написать тесты — BuildDAG signature изменилась.
> Stuck detected (3 iterations, dirty files не меняются).
> V1: append verify_command output "compilation error: too many arguments to BuildDAG."
> Execute retry: Claude видит ошибку, адаптирует call signature. SUCCESS.

---

### Design 2: "Прагматик" — дешёвые сигналы + Haiku rewrite ($0.05)

**Философия:** Дешёвый LLM rewrite решает 70% проблем. Не нужен дорогой Opus для переписывания AC.

**Поток:**
1. **Pre-Execute Check (V6):** Как в Design 1.
2. **Error Injection (V1):** Как в Design 1. Max 2 retry.
3. **Haiku Micro-Rewrite (V2):** Если V1 не помогла — Haiku переписывает задачу за $0.05. Single turn, no tools. Input: original task + verify_command output + relevant file tree. Max 1 rewrite per task.
4. **Skip + Cascade (F-1):** Если rewrite тоже не помогла.
5. **Human gate (V8):** В interactive mode — [w] Rewrite option.

**Стоимость per stuck event:** $0.05
**Общая сложность:** ~220 строк (V6: 60 + V1: 30 + V2: 80 + V8: 50)
**Время реализации:** 5-7 дней

**Какие issues решает (дополнительно к Design 1):**
- Задачи с неправильными API names, file paths, function signatures — Haiku фиксит
- Задачи с устаревшими AC (Prisma create → constructor) — Haiku переписывает

**Какие НЕ решает:**
- P-06 (auto replan) — нет полного replan
- Задачи с фундаментально неправильным подходом

**Пример сценарио:**
> Задача: "Add rate limiting using `middleware.RateLimiter` from `middleware/ratelimit.go`."
> V6: os.Stat(`middleware/ratelimit.go`) → NOT FOUND. Trigger rewrite.
> V2 (Haiku): Input = task + "middleware/ratelimit.go does not exist" + file tree.
> Haiku output: "Add rate limiting. Create `middleware/ratelimit.go` with `RateLimiter` struct."
> Execute: Claude создаёт файл и реализует. SUCCESS.

---

### Design 3: "Адаптивник" — полная эскалация с epic replan ($0.05-0.50)

**Философия:** Полная автоматическая адаптация. От дешёвого inject до epic replan. Non-interactive mode полностью автономен.

**Поток:**
1. **Pre-Execute Check (V6):** Перед каждой задачей.
2. **Error Injection (V1):** При stuck, max 2 retry.
3. **Task Amendment (V3):** Если V1 не помогла, persistent NOTE. 1 retry.
4. **Haiku Micro-Rewrite (V2):** Если V3 не помогла. 1 rewrite.
5. **Decision point по типу проблемы:**
   - **Missing prerequisite detected** (regex на verify: "undefined:", "not found"):
     → **Task Insertion (VD):** Insert prerequisite task. Retry original.
   - **Broader epic problem** (2+ tasks stuck in same epic):
     → **Epic Replan (VB):** Regenerate remaining tasks of current epic.
6. **Hard stop:** Max 2 rewrites/task, max 1 replan/epic, max 3 replans/run.
7. **Gates:** Interactive: R/S/A/W/P. Non-interactive: auto-replan per threshold.

**Стоимость per stuck event:**
- Level 1 only: $0.05 (Steps 1-4)
- With task insertion: $0.15
- With epic replan: $0.35-0.55
- Total budget cap: `replan_budget_max_usd` (default: 10% of `budget_max_usd`)

**Общая сложность:** ~500 строк (V6: 60 + V1: 30 + V3: 50 + V2: 80 + VD: 100 + VB: 120 + VF: 60)
**Время реализации:** 12-15 дней (3 phases)

**Какие issues решает:**
- P-01 (cascade) — F-1 + VD (insert instead of skip when possible)
- P-04 (stuck detection) — F-5 + full escalation
- P-06 (tail replan) — VB (epic-scoped, not full tail)
- P-08 (verify_command) — F-2 → V1/V3/V2
- P-21 (runtime incompat) — V6 + V2
- P-22 (LEARNINGS → replan) — LEARNINGS как supplementary input в VB prompt

**Какие НЕ решает:**
- Cross-epic dependency repair (нужен Variant C, Phase 3)
- Проблемы на уровне всего плана (нужен Variant A, Phase 3)

**Пример сценарио:**
> Epic: auth (4 tasks). Task 1: done. Task 2: done. Task 3: stuck.
> V1: inject verify errors "Error: bcrypt.hash is not a function."
> 2 retry — still stuck.
> V3: NOTE "bcrypt.hash does not exist, bcrypt@5 uses bcrypt.genSalt + bcrypt.hash callback."
> 1 retry — still stuck. Claude follows AC "use bcrypt.hash()."
> V2: Haiku rewrites: "Hash passwords using bcrypt@5 API: `bcrypt.genSalt(10)` then `bcrypt.hash(pass, salt)`."
> Execute with rewritten task — SUCCESS.
>
> Alternative: Task 3 and Task 4 both stuck:
> VB: Epic replan. Regenerate remaining tasks (3-4) using completed tasks (1-2) as context.
> New tasks reflect actual bcrypt@5 API. SUCCESS.

---

### Design 4: "Стратег" — proactive validation + reactive replan ($0-2.00)

**Философия:** Предотвращение лучше лечения. Validate plan после каждой волны, replan только когда объективно нужно.

**Поток:**

**Proactive layer (после каждой волны, $0):**
1. **Plan Validation Gate (VE):** После завершения волны — проверить все file/function references в задачах следующей волны. os.Stat + grep для exported functions.
2. **If validation passes:** Продолжить как обычно.
3. **If validation fails:** Trigger replan (epic or tail, по scope failure).

**Reactive layer (при stuck, $0.05-0.50):**
4. **Pre-Execute Check (V6) + Error Injection (V1) + Haiku Rewrite (V2):** Как в Design 3.
5. **Task Insertion (VD) or Epic Replan (VB):** Как в Design 3.

**Strategic layer (при системном failure):**
6. **Tail Replan (VA):** При >50% волны failed — полная пересборка оставшихся волн.
7. **Human gate (VF):** Interactive mode: R/S/A/P.

**Стоимость:**
- Happy path (validation passes): $0
- Validation-triggered replan: $0.30-0.50
- Stuck task + rewrite: $0.05
- Full tail replan: $0.50-2.00

**Общая сложность:** ~700 строк
**Время реализации:** 18-22 дня (4 phases)

**Какие issues решает:** Все из Design 3 + P-10 (wave regeneration prevention through proactive validation).

**Риск:** Wave loop restructure (F2.3-D1) для Tail Replan. Высокая общая сложность.

**Пример сценарио:**
> Wave 1: [auth, db-schema] — completed. Auth built JWT, not session cookies.
> VE: Plan Validation Gate. Scan Wave 2 tasks for references.
> Task "api-endpoints" references `session.GetUser(ctx)` — grep finds no such function.
> Task "api-endpoints" references `session/middleware.go` — os.Stat NOT FOUND.
> Validation FAILS: 2 broken references.
> VB: Epic replan for api-endpoints. New tasks use JWT middleware.
> Wave 2 executes with corrected tasks. SUCCESS.

---

## Часть IV: Сравнительная таблица designs

| Критерий | Design 1: Минималист | Design 2: Прагматик | Design 3: Адаптивник | Design 4: Стратег |
|----------|---------------------|---------------------|---------------------|-------------------|
| **Стоимость** | $0 | $0.05 | $0.05-0.55 | $0-2.00 |
| **LOC** | ~140 | ~220 | ~500 | ~700 |
| **Дни** | 3-4 | 5-7 | 12-15 | 18-22 |
| **Auto replan** | Нет | Нет | Да (epic) | Да (epic + tail) |
| **Proactive** | V6 only | V6 only | V6 only | V6 + VE |
| **Coverage** | 40-50% stuck | 60-70% stuck | 80-85% stuck | 90-95% stuck |
| **Risk** | Минимальный | Низкий | Средний | Высокий |
| **P-06 (tail replan)** | No | No | Partial (epic) | Yes |
| **Отвечает на владельца** | Частично | Частично | Да | Полностью |

---

## Часть V: Ответ на ключевой вопрос

### "Когда тригерить plan regeneration?"

**Ответ: Graduated response — никогда сразу, никогда после каждой волны, а по объективным метрикам.**

Из анализа 14 конкурентов и 6 академических систем вырисовывается чёткий консенсус:

**1. НЕ сразу при первом block.**
Причина: задача мульти-итерационная (5-6 execute нормально). Block на итерации 3 — это НОРМАЛЬНО. Даже stuck после threshold — сначала дешёвые L1 меры (V1/V3/V2). Plan regeneration на first block — паника, $0.50-2.00 впустую.

Подтверждение: ни один конкурент не replanit при первом failure. OpenHands ждёт 3-4 повторения. SWE-Agent ждёт cost limit. Devin v3.0 пробует dynamic re-planning только после roadblock, не при первом error.

**2. НЕ после каждой волны.**
Причина: в happy path plan валиден. Replan каждой волны = $0.50-1.00 * N волн = $2.50-5.00 overhead даже когда всё работает. BabyAGI replanit после каждой задачи и это сделало его непрактичным для крупных планов.

Исключение: ПРОВЕРКА (validation) после каждой волны — $0, полезна. Но validation != regeneration.

**3. ДА — после task rewrite fails.**
Это точка, где дешёвые L1 меры исчерпаны. Task rewrite (V2/V3) стоит $0.05 max. Если после rewrite задача всё ещё stuck — проблема не в описании одной задачи, а в epic structure. Escalate к epic replan (VB).

**4. ДА — при >50% волны skipped/failed.**
Объективная метрика: если 4 из 6 эпиков в волне skip/fail — plan fundamentally wrong. Trigger: tail replan (VA) или epic replan (VB) для каждого failed epic.

**5. ДА — при cascade skip > 30% оставшегося плана.**
Если cascade skip (F-1) заблокировал 30%+ оставшихся задач — plan нежизнеспособен. Trigger: tail replan (VA).

**Рекомендуемый protocol:**

```
Event                                  Action                    Cost
─────────────────────────────────────  ────────────────────────  ──────
Task iteration no progress             Error Inject (V1)         $0
After 2 more iterations no progress    Task Amendment (V3)       $0
After 1 more iteration no progress     Haiku Rewrite (V2)        $0.05
After 1 more iteration no progress     Check: missing prereq?
  Yes → Task Insert (VD)                                         $0.10
  No  → Skip task + cascade (F-1)                                $0
After completing wave                  Plan Validation (VE)      $0
  Valid  → continue                                               $0
  Invalid → Epic Replan(s) (VB)                                  $0.30
2+ epic fails in wave                  Epic Replan (VB)          $0.30
>50% wave skipped                      Tail Replan (VA)          $0.50-2
>30% remaining plan blocked            Tail Replan (VA)          $0.50-2
```

---

## Часть VI: Рекомендация

### Рекомендуемый путь: Design 3 (Адаптивник), реализованный в 3 фазах

**Phase 1 (3-5 дней): Дешёвые сигналы**
- V6: Pre-Execute Readiness Check
- V1: Error Injection
- V3: Task Amendment
- Prerequisite: F-2 (verify_command)

Результат: 50-60% stuck tasks fixed за $0.

**Phase 2 (5-7 дней): LLM rewrite + epic replan**
- V2: Haiku Micro-Rewrite
- VD: Task Insertion
- VB: Epic-Scoped Replan
- VF: Human gate [P] (trivial addon)

Результат: 80-85% stuck tasks fixed за $0.05-0.55.

**Phase 3 (5-7 дней): Proactive validation**
- VE: Plan Validation Gate
- VA: Tail Replan (при >50% wave failure)
- V8: Human-Assisted Rewrite

Результат: 90-95% stuck tasks fixed.

### Что отложить indefinitely

- **V4 (Opus Rewrite):** $0.20-0.50 за task-level rewrite. Haiku достаточно для 80% случаев. Если Haiku не справилась → epic replan (VB) эффективнее по стоимости.
- **V5 (JSONL Transcript Diff):** Высокая complexity, зависимость на внутренний формат Claude Code. verify_command даёт 80% того же сигнала.
- **V7 (Resume Rewrite):** Ненадёжный mode switching. Haiku rewrite предсказуемее.
- **VC (Cascade Replan):** Variant B + F-1 (cascade skip) дают аналогичный результат проще.

### Критическая зависимость

**Foundation F-2 (verify_command)** — MUST реализовать ДО или ПАРАЛЛЕЛЬНО с Phase 1. Без verify_command все Level 1 варианты работают "вслепую". verify_command output — это THE most reliable error signal по оценке владельца и подтверждению всех конкурентов (Composio CI injection, Zencoder RED/GREEN/VERIFY, Aider auto-lint/auto-test).

---

## Приложение: Конкурентная карта вариантов

| Variant | Ближайший конкурент | Что конкурент делает иначе |
|---------|--------------------|-----------------------------|
| V1 (Error Inject) | Composio CI Failure Injection | Composio не говорит "задача может быть неправильной" |
| V2 (Haiku Rewrite) | Amp Oracle (inverse) | Amp эскалирует к мощной модели, V2 — к дешёвой |
| V3 (Task Amendment) | Augment Intent living spec | Intent обновляет spec автоматически, V3 — append-only |
| V4 (Opus Rewrite) | Devin v3.0 dynamic re-planning | Devin меняет внутреннюю стратегию, не task description |
| V5 (JSONL Diff) | — | Уникальный подход, никто не парсит transcripts |
| V6 (Pre-Execute Check) | Augment spec-level validation | Intent делает на уровне spec, V6 — на уровне файлов |
| V7 (Resume Rewrite) | LangGraph checkpoint replay | LangGraph меняет state, не mode |
| V8 (Human Rewrite) | LangGraph human-in-the-loop | Стандартный паттерн |
| VA (Tail Replan) | LangGraph replanner | Эталонная реализация |
| VB (Epic Replan) | CodeR Manager replanning | CodeR выбирает из предопределённых планов |
| VC (Cascade Replan) | Bazel Skyframe invalidation | Bazel на уровне build targets, VC — на уровне эпиков |
| VD (Task Insertion) | BabyAGI Task Creation Agent | BabyAGI создаёт после каждой задачи, VD — при failure |
| VE (Validation Gate) | Zencoder spec anchoring | Zencoder верифицирует на уровне spec |
| VF (Human Replan) | LangGraph interrupt | Стандартный паттерн |
