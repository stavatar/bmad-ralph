# Финальные варианты: Stuck Detection + Replanning

Дата: 2026-03-17 | Аналитик: Claude Opus 4.6 (1M context)
Входы: 6 вариантов brainstorm-v3, 9 исследований (30+ конкурентов), session-summary-replan, analysis-replan-v2, all-open-issues (24 проблемы), runner.go (execute loop), 2 feedback-файла владельца

---

## Правила владельца (R-1..R-6) — контрольный чек-лист

Каждый финальный вариант ОБЯЗАН проходить все 6 правил:

| # | Правило | Суть |
|---|---------|------|
| R-1 | Мульти-итерационная модель | 5-6 итераций без коммита = нормально. Stuck = dirty files не меняются |
| R-2 | Нет постоянного skip | Каждая задача ДОЛЖНА быть выполнена. Skip = временное до rewrite/replan |
| R-3 | Автоматический реплэн | Non-interactive режим полностью автономен |
| R-4 | Claude следует ЗАДАЧЕ | LEARNINGS — советы. Переписать задачу = единственный способ исправить stuck |
| R-5 | LEARNINGS для rewriter/replanner | Контекст для переписывающего, не для исполнителя |
| R-6 | verify_command = самый надёжный сигнал | Объективный тест важнее субъективной оценки LLM |

---

## Часть I: Валидация 6 вариантов brainstorm-v3

### Variant 1: "Immediate Escalation Ladder" (5-step)

**Суть:** При каждом stuck — немедленная эскалация: BLOCKER check → Error Injection → Haiku Rewrite → Task Insertion / Epic Replan. Реагирует внутри execute loop, не ждёт конца волны.

**Соответствие правилам:**
- R-1: PASS — progressFiles() уважает мульти-итерационность
- R-2: PASS — cascade skip только как temporary, wave-end replan batch
- R-3: PASS — полностью автоматический
- R-4: PARTIAL — Error Injection (Step 2) = по сути LEARNINGS-уровень, Claude может проигнорировать. Но Step 3 (Haiku rewrite) ПЕРЕПИСЫВАЕТ задачу — полное соответствие
- R-5: PASS — LEARNINGS подаются в Step 3 и Step 4B
- R-6: PASS — verify_command output = основной сигнал для всех шагов

**Конкуренты:** Composio CI Failure Injection (Step 2), CodeR Manager replanning (Step 4B), Amp Oracle inverse (Step 3 — дешёвая модель вместо дорогой). Ни один конкурент не комбинирует все 5 шагов.

**Реализуемость в коде:** Сложно. Нужна state machine внутри execute loop (runner.go:1029-1436 — уже 400 строк). 5 escalation paths с ветвлением — тестирование всех комбинаций трудоёмко. Но все необходимые инфраструктурные точки существуют: `consecutiveNoCommit` (строка 1283), `InjectFeedback()` (1289), `appendSysPrompt` (1081).

| Метрика | Оценка |
|---------|--------|
| Feasibility | 7/10 |
| Value | 9/10 |
| Complexity | 8/10 |
| Rule Compliance | PASS |

**Лучшие элементы:** Немедленная реакция на stuck (не ждём конца волны). Graduated cost (большинство проблем решается на $0). Decision point в Step 4 (missing prereq vs broader problem).

---

### Variant 2: "Two-Speed System" (Proactive + Reactive)

**Суть:** Между волнами — превентивная проверка ($0): patching file references, dependency check, knowledge drift. Внутри execute loop — простая 2-уровневая реакция: Error Injection → Rewrite/Replan.

**Соответствие правилам:**
- R-1: PASS
- R-2: PASS — wave-end replan batch + tail replan при >50% failure
- R-3: PASS — автоматический на обоих слоях
- R-4: PASS — proactive layer МОДИФИЦИРУЕТ задачу (reference patching). R-4 полностью соблюдён.
- R-5: PASS — P-3 Knowledge Drift Flag использует LEARNINGS
- R-6: PASS — verify_command в reactive layer

**Конкуренты:** Augment Intent spec-level pre-validation (Step P-1), Bazel Skyframe invalidation (batch patching), Zencoder spec anchoring (P-2 dependency check). Proactive layer — паттерн build systems, а не AI agents.

**Реализуемость:** Средняя-высокая. Proactive layer — чистый Go код (os.Stat, grep, string replace), без LLM. Reactive layer — всего 2 уровня. НО: P-1 reference patching требует парсинг markdown для извлечения file/function references — language-fragile (regex на markdown).

| Метрика | Оценка |
|---------|--------|
| Feasibility | 6/10 |
| Value | 8/10 |
| Complexity | 9/10 |
| Rule Compliance | PASS |

**Лучшие элементы:** Proactive reference patching (P-1) — предотвращает stuck ДО execute, $0. Dependency contract check (P-2). Batch обработка S-4 (multiple tasks, same root cause).

---

### Variant 3: "Task-Centric Rewrite with Rollback"

**Суть:** Всё — переписывание задачи на разных уровнях глубины: annotation → Haiku rewrite → Opus deep rewrite (с read access к коду) → full replacement. Уникальная фича: rollback если rewrite ухудшил ситуацию (verify_command errors увеличились).

**Соответствие правилам:**
- R-1: PASS
- R-2: PASS — wave-end bulk regeneration
- R-3: PASS
- R-4: FULL — самое полное соответствие R-4 из всех вариантов. ВСЁ = переписывание задачи
- R-5: PASS — LEARNINGS в Level 1-3
- R-6: PASS — rollback mechanism полностью построен на verify_command

**Конкуренты:** Devin v3.0 dynamic re-planning (Level 3 — closest analog). RepairAgent FSM backtracking (rollback concept). Никто в индустрии не делает rollback на основе verify_command delta.

**Реализуемость:** Средняя. Level 2 (Opus deep rewrite с READ-ONLY) — рискованный. Claude Code не имеет granular tool permissions. Prompt "DO NOT WRITE CODE" — ненадёжная инструкция (session-summary-replan прямо упоминает этот risk). Level 3 (full replacement) может создать задачу, противоречащую другим задачам эпика.

| Метрика | Оценка |
|---------|--------|
| Feasibility | 5/10 |
| Value | 8/10 |
| Complexity | 7/10 |
| Rule Compliance | PASS |

**Лучшие элементы:** Rollback mechanism (уникален). Всё как task rewrite — концептуальная простота. Полное соответствие R-4.

---

### Variant 4: "Minimal Viable Replan" (MVP Phased)

**Суть:** Только Error Injection + Task Annotation + Cascade Skip + Epic Replan at wave end. Минимум кода, максимум итеративности — Phase 1 за 5 дней, Phase 2 добавляет Haiku rewrite, Phase 3 — proactive checks.

**Соответствие правилам:**
- R-1: PASS
- R-2: PASS — "needs-replan" + wave-end replan
- R-3: PASS — auto_replan в конфиге
- R-4: PARTIAL — Error Injection и Task Annotation = LEARNINGS-уровень (Claude может проигнорировать). Haiku rewrite только в Phase 2
- R-5: PASS — LEARNINGS в epic replan context
- R-6: PASS — verify_command output = основной сигнал

**Конкуренты:** Ralph Orchestrator ("plan is disposable" philosophy). SWE-Agent (format retry + full retry — 2 levels).

**Реализуемость:** Высочайшая. Phase 1 = ~285 LOC, все точки интеграции уже существуют. `ralph replan` инфраструктура есть. Минимальный risk.

| Метрика | Оценка |
|---------|--------|
| Feasibility | 10/10 |
| Value | 6/10 (Phase 1), 8/10 (all phases) |
| Complexity | 3/10 (Phase 1) |
| Rule Compliance | PASS |

**Лучшие элементы:** Phased delivery — value на каждом этапе. Минимальный risk Phase 1. Real data информирует Phase 2 design.

---

### Variant 5: "Signal-First Architecture"

**Суть:** Сначала собрать МАКСИМАЛЬНО полный диагноз (5 сигналов: verify output, BLOCKER, git diff, LEARNINGS, reference validity), потом ОДИН раз применить ПРАВИЛЬНОЕ действие. Не эскалация, а диагностика → целевое лечение.

**Соответствие правилам:**
- R-1: PASS
- R-2: PASS — cascade skip + wave-end replan
- R-3: PASS
- R-4: FULL — diagnosis → targeted rewrite задачи
- R-5: PASS — LEARNINGS = Signal 4
- R-6: PASS — verify_command = Signal 1 (primary)

**Конкуренты:** OpenHands StuckDetector (behavioral analysis — 5 patterns). Variant 5 = OpenHands-подход для git-level оркестратора. Никто не комбинирует 5 разных source в structured diagnosis.

**Реализуемость:** Средняя-низкая. StuckDiagnostic struct + classifyStuck() logic = нетривиальная классификация. Git diff analysis на uncommitted work — шумный сигнал. Diagnosis accuracy зависит от regex/heuristic — может неправильно классифицировать. НО: все 5 сигналов = $0 (без LLM).

| Метрика | Оценка |
|---------|--------|
| Feasibility | 5/10 |
| Value | 9/10 |
| Complexity | 9/10 |
| Rule Compliance | PASS |

**Лучшие элементы:** Diagnosis-driven approach — right fix for right problem. S-1 и S-4 всегда $0 (algorithmic patching). StuckDiagnostic struct — ценные данные для метрик и обучения даже при неудачном rewrite.

---

### Variant 6: "Rewrite-or-Regen Binary"

**Суть:** Один bit состояния: задача уже переписывалась? Да → REGEN epic. Нет → REWRITE задачу через Haiku. Error injection всегда фоном.

**Соответствие правилам:**
- R-1: PASS
- R-2: PASS — cascade skip + wave-end regen
- R-3: PASS
- R-4: PARTIAL — error injection фоном (LEARNINGS-уровень), но REWRITE через Haiku = полное соответствие
- R-5: PASS — LEARNINGS в Haiku rewrite и epic regen
- R-6: PASS

**Конкуренты:** CodeR Manager (binary: submit or replan). RepairAgent (FSM: forward or backtrack). Самый простой decision model.

**Реализуемость:** Высокая. 370 LOC, 2 code paths. Один boolean per task. Haiku rewrite = ~60 строк. Epic regen = ~80 строк. Легко тестировать.

| Метрика | Оценка |
|---------|--------|
| Feasibility | 9/10 |
| Value | 7/10 |
| Complexity | 3/10 |
| Rule Compliance | PASS |

**Лучшие элементы:** Простота. 1 decision point, 2 actions. Минимальная когнитивная нагрузка. Быстрая реализация.

---

## Часть II: Лучшие элементы из каждого варианта

### Какой механизм Error Injection лучший?

**Победитель: Variant 6 (всегда фоном).** Error Injection в Variants 1/4 = первый шаг эскалации, требует 2 retry перед следующим шагом. В Variant 6 error injection идёт ВСЕГДА (фоном), параллельно с rewrite. Это дешевле и не задерживает эскалацию. verify_command output в append-system-prompt стоит $0 и не вредит.

### Какой механизм Rewrite лучший?

**Победитель: Haiku single-turn (из Variants 1/6).** Opus deep rewrite (Variant 3, Level 2) = $0.20-0.50 и рискованный (Claude пытается РЕШИТЬ вместо ПЕРЕПИСАТЬ). Haiku = $0.05, single-turn, no tools. Для 70-80% случаев (stale references, wrong API names) Haiku достаточно. Для оставшихся 20-30% — epic regen всё равно эффективнее Opus rewrite.

### Какой механизм Replan лучший?

**Победитель: Epic-scoped regen (из всех вариантов).** Tail replan (все оставшиеся волны) = дорого ($0.50-2.00) и рискованно (wave loop restructure — F2.3-D1 CRITICAL defect). Epic-scoped = ограниченный blast radius, инфраструктура `ralph replan` уже есть. $0.20-0.50 per epic.

### Какой trigger лучший?

**Победитель: гибрид.** Immediate reaction (Variant 1) + wave-boundary batch (Variant 2/4). Первый stuck → немедленный rewrite. Если rewrite не помог → wave-end epic regen. Не надо выбирать — оба дополняют друг друга.

### Какая proactive мера самая ценная?

**Победитель: Reference Patching (Variant 2, Step P-1).** os.Stat + git rename detection, $0, секунды. Решает S-1 и S-4 полностью БЕЗ stuck detection. НО: language-fragile (парсинг markdown для путей). Реализовать в Phase 2, не в Phase 1 — нужны реальные данные о том, какие references ломаются.

### Какой уникальный элемент самый ценный?

**Победитель: Rollback mechanism (Variant 3).** Если verify_command errors увеличились после rewrite — откатить задачу к оригиналу. Уникален в индустрии. НО: требует verify_command (F-2). Стоит добавить в Phase 2 когда verify_command будет готов.

---

## Часть III: 3 финальных варианта для владельца

### Вариант A: "Быстрый старт" (MVP + итерации)

**Философия:** Запустить за 5 дней, собрать реальные данные, итерировать.

**Полная цепочка реакции на stuck:**

```
Задача НЕ ПРОДВИГАЕТСЯ 3 итерации (dirty files не меняются):

  [Фоном, всегда] verify_command output добавляется в prompt         $0

  [Шаг 1] Task Annotation — дописать NOTE в sprint-tasks.md:
     "NOTE: verify_command reports: {errors}. Task may need adjustment."
     Персистентно. Claude видит при каждом retry.
     2 retry с annotation.                                            $0

  [Шаг 2] Если annotation не помогла:
     Cascade skip задачи (temporary).
     Пометить epic как "needs-replan".
     Продолжить с другими задачами эпика.                             $0

  [Конец волны] Для всех "needs-replan" эпиков:
     Запустить epic regen (Claude session):
       Input: epic description + completed tasks + failed tasks + verify errors + LEARNINGS
       Output: новый список задач для эпика
     Заменить sprint-tasks-{epicID}.md.
     Перезапустить эпик с новыми задачами.
     Max 1 regen per epic per run.                                    $0.20-0.50
     Если новые задачи тоже stuck → cascade skip, лог диагностики.

  [Interactive mode] R/S/A/P menu на каждом decision point.
  [Non-interactive] Автоматический replan если auto_replan=true.
```

**Фазы реализации:**

| Фаза | Что | LOC | Дни | Что решает |
|------|-----|-----|-----|------------|
| Phase 1 | Foundation (F-1..F-5) + C-1/C-2/C-4 + Error Injection + Annotation + Epic Regen at wave end | ~350 | 5-7 | P-01, P-02, P-03, P-04, P-08, P-11, P-06 (partial) |
| Phase 2 | Haiku rewrite (внутри execute loop, ДО cascade skip) + Reference Patching (между волнами) + Rollback | ~300 | 5-7 | P-06 (full), P-21, P-22 |
| Phase 3 | Tiered review (C-5) + Plan Validation Gate + Human rewrite gate [W] | ~200 | 5-7 | P-09, P-15, P-16 |

**Стоимость per stuck event:** Phase 1: $0 (annotation) → $0.30 (wave-end regen). Phase 2+: $0.05 (rewrite) → $0.30 (regen).

**Общая реализация:** ~850 LOC production, 15-21 дней в 3 фазах.

**Какие P-issues решает Phase 1:**
- P-01: Cascade skip (F-1)
- P-02: BLOCKER marker (F-4)
- P-03: GenWave retry (F-3)
- P-04: Stuck detection через dirty files progress (F-5 + C-1)
- P-06: Epic regen at wave end (partial auto-replan)
- P-08: verify_command (F-2)
- P-11: Skip resume при stuck (C-2)

**Walkthrough сценария S-2 (missing prerequisite):**
> Task: "Add validation using `validate()` from `validators/index.ts`." Module не существует.
> verify_command: `Error: Cannot find module '../validators'`
> Step 1: NOTE добавлен в sprint-tasks.md: "verify reports: Cannot find module."
> 2 retry — Claude видит NOTE, но AC говорит "use validate()" → stuck.
> Step 2: Cascade skip. Epic помечен "needs-replan."
> Конец волны: Epic regen. Claude session видит: "Task 3 failed because validators module doesn't exist. Generate new tasks that CREATE the module first."
> Новая задача: "Create validators/index.ts with validate() function." → Execute → Success.
> Оригинальная задача (с новым модулем) → Execute → Success.

**Pros:**
- Минимальный risk: Phase 1 = proven patterns (error injection, annotation, cascade skip)
- Real data из Phase 1 информирует Phase 2 (какие stuck types самые частые)
- Каждая фаза самостоятельно полезна

**Cons:**
- Phase 1 не переписывает задачу (только annotation) — R-4 соблюдён частично
- Epic regen только на границе волны — delay для первого stuck task
- ~50% stuck coverage в Phase 1

---

### Вариант B: "Полная реакция" (immediate + wave-end)

**Философия:** Реагировать на каждый stuck СРАЗУ. Graduated cost: $0 → $0.05 → $0.30. Никакой stuck не ждёт конца волны.

**Полная цепочка реакции на stuck:**

```
Задача НЕ ПРОДВИГАЕТСЯ 3 итерации (dirty files не меняются):

  [Фоном, всегда] verify_command output в append-system-prompt        $0

  [Шаг 1] Error Injection — "Known Errors" блок в prompt              $0
     2 retry. Если нет прогресса →

  [Шаг 2] Haiku Rewrite — дешёвая модель переписывает задачу         $0.05
     Input: original task + verify errors + LEARNINGS + file tree
     Output: rewritten task (same intent, fixed references/approach)
     Backup оригинала в .ralph/task-originals/
     Заменить в sprint-tasks.md. Reset stuck counter.
     1 retry. Если нет прогресса →

  [Шаг 3] Decision Point                                              $0
     Анализ verify_command output:
     ├─ "undefined:", "not found", "no such file" → Missing prerequisite
     │   → [Шаг 3A] Task Insertion: Haiku генерирует prerequisite     $0.10
     │     Insert ПЕРЕД stuck задачей. Execute prerequisite, retry original.
     └─ Другие паттерны → [Шаг 3B] Epic Regen                        $0.30
         Claude session регенерирует оставшиеся задачи эпика.
         Max 1 regen per epic.
         Если рegen тоже stuck → cascade skip (temporary).

  [Конец волны] Batch regen для всех cascade-skipped эпиков.
     Max 1 wave-level retry.
     Если >50% волны failed → лог + proceed.

  [Interactive] R/S/A/W/P menu (W = human rewrite).
  [Non-interactive] Полностью автоматический.
```

**Фазы реализации:**

| Фаза | Что | LOC | Дни | Что решает |
|------|-----|-----|-----|------------|
| Phase 1 | Foundation + Error Injection + Haiku Rewrite + Decision Point + Task Insertion + Epic Regen | ~550 | 10-12 | P-01..P-04, P-06, P-08, P-11 |
| Phase 2 | Reference Patching (proactive) + Rollback + Wave-end tail replan | ~250 | 5-7 | P-21, P-22, P-10 |
| Phase 3 | Tiered review + Human rewrite gate + Plan Validation Gate | ~200 | 5-7 | P-09, P-15, P-16 |

**Стоимость per stuck event:** Типичная: $0 (error injection решает) или $0.05 (Haiku rewrite). Максимальная: $0.45 (rewrite + epic regen).

**Общая реализация:** ~1000 LOC production, 20-26 дней в 3 фазах.

**Какие P-issues решает Phase 1:**
- Все из Варианта A Phase 1 ПЛЮС:
- P-06: Full auto-replan (immediate, не только wave-end)
- P-22: LEARNINGS как контекст для Haiku rewrite и epic regen

**Walkthrough сценария S-3 (wrong approach):**
> Task: "Store sessions using HTTP cookies in session.ts." Auth epic built JWT, не cookies.
> verify_command: тесты проходят (пустой файл). Нет ошибок compile/lint.
> Step 1: Error Injection — нет полезных ошибок. 2 retry безрезультатно.
> Step 2: Haiku Rewrite. Haiku получает LEARNINGS ("JWT tokens implemented in auth module").
> Haiku rewrite: "Store user sessions using JWT tokens. Use jwt.sign() for token creation."
> Execute с rewritten task → Success.
> Если Haiku не уловила JWT (LEARNINGS пусты):
> Step 3B: Epic Regen. Claude session видит completed tasks (auth built JWT) + failed task.
> Новые задачи отражают JWT architecture → Success.

**Pros:**
- Немедленная реакция — stuck не ждёт конца волны
- Graduated cost — большинство проблем за $0-0.05
- Decision Point в Step 3 — разные действия для разных типов проблем
- R-4 полностью соблюдён (Haiku ПЕРЕПИСЫВАЕТ задачу)

**Cons:**
- 550 LOC в Phase 1 — существенный объём
- State machine внутри execute loop усложняет тестирование
- Haiku rewrite без code access — может галлюцинировать имена файлов/функций
- Нет proactive prevention в Phase 1 (только reactive)

---

### Вариант C: "Простая бинарная логика"

**Философия:** Не усложнять. Два инструмента, одна точка решения. Первый stuck → rewrite. Второй stuck → regen. Всё.

**Полная цепочка реакции на stuck:**

```
Задача НЕ ПРОДВИГАЕТСЯ 3 итерации (dirty files не меняются):

  [Фоном, всегда] verify_command output в prompt                      $0

  [Вопрос] Задача уже была переписана?

  ├── НЕТ → REWRITE                                                   $0.05
  │   Haiku переписывает задачу.
  │   Input: task + verify errors + LEARNINGS (10 последних) + file tree
  │   Output: переписанная задача.
  │   Заменить в sprint-tasks.md. Reset stuck counter.
  │   Продолжить execute.
  │
  └── ДА → REGEN                                                      $0.20-0.50
      Задача уже переписана и всё равно stuck.
      Значит проблема больше одной задачи.
      → Epic regen: регенерировать ВСЕ оставшиеся задачи эпика.
      Max 1 regen per epic.
      Если regen тоже stuck → cascade skip (temporary).

  [Конец волны] Batch regen для cascade-skipped эпиков.
     Max 1 wave retry.
     >50% failed → лог + proceed.

  [Interactive] R/S/A/P.
  [Non-interactive] Автоматический.
```

**Фазы реализации:**

| Фаза | Что | LOC | Дни | Что решает |
|------|-----|-----|-----|------------|
| Phase 1 | Foundation + Haiku Rewrite + Epic Regen + wave-end batch | ~430 | 7-10 | P-01..P-04, P-06, P-08, P-11, P-22 |
| Phase 2 | Reference Patching + Rollback + Task Insertion (для missing prereq) | ~200 | 5-7 | P-21, P-10 |
| Phase 3 | Tiered review + Human gate + Plan Validation | ~200 | 5-7 | P-09, P-15, P-16 |

**Стоимость per stuck event:** $0.05 (rewrite) или $0.35 (rewrite + regen).

**Общая реализация:** ~830 LOC production, 17-24 дня в 3 фазах.

**Какие P-issues решает Phase 1:**
- Все P0: P-01, P-02, P-03, P-08
- P-04: Stuck detection
- P-06: Auto-replan (immediate + wave-end)
- P-11: Skip resume
- P-22: LEARNINGS в rewrite/regen context

**Walkthrough сценария S-4 (multiple tasks, same root cause):**
> 3 задачи ссылаются на `middleware/auth.go` — файл никогда не был создан.
> Task 1: stuck → REWRITE. Haiku видит "middleware/auth.go not found", переписывает: "Create middleware/auth.go with JWT middleware." Execute → Success.
> Task 2: stuck → REWRITE. Haiku аналогично переписывает. Execute → Success.
> Task 3: stuck → REWRITE. Haiku переписывает. Execute → Success.
> Total: 3 × $0.05 = $0.15.
>
> Если Haiku не справляется (task 1 rewrite тоже stuck):
> Task 1: wasRewritten=true → REGEN epic. Новые задачи создают auth middleware first.
> Tasks 2-3: выполняются с новыми задачами → Success.
> Total: $0.05 (rewrite) + $0.30 (regen) = $0.35.

**Pros:**
- Простейший дизайн: 1 boolean, 2 действия
- Легко тестировать: 2 code paths
- Легко объяснить: "Переписали? Нет → переписать. Да → перегенерировать."
- Минимальная когнитивная нагрузка при поддержке

**Cons:**
- Нет Decision Point — может применить regen когда дешёвый reference fix помог бы
- 3 задачи с одной проблемой → 3 отдельных rewrite ($0.15 вместо $0 batch patching)
- Нет proactive prevention
- Не различает missing prereq vs wrong approach — одинаковый путь для обоих

---

## Часть IV: Сравнительная таблица

| Критерий | A: Быстрый старт | B: Полная реакция | C: Простая бинарная |
|----------|-------------------|-------------------|---------------------|
| **LOC Phase 1** | ~350 | ~550 | ~430 |
| **Дни Phase 1** | 5-7 | 10-12 | 7-10 |
| **LOC всего** | ~850 | ~1000 | ~830 |
| **Дни всего** | 15-21 | 20-26 | 17-24 |
| **Avg cost per stuck** | $0 (Ph1) / $0.10 (Ph2+) | $0.08 | $0.15 |
| **Max cost per stuck** | $0.30 | $0.45 | $0.35 |
| **Stuck coverage Ph1** | ~50% | ~80% | ~70% |
| **Stuck coverage all** | ~85% | ~90% | ~85% |
| **Rewrite в Phase 1** | Нет (только annotation) | Да (Haiku) | Да (Haiku) |
| **Immediate reaction** | Нет (wave-end) | Да | Да |
| **Proactive prevention** | Phase 2 | Phase 2 | Phase 2 |
| **Testability** | Easy | Hard (5 paths) | Easy (2 paths) |
| **R-4 compliance** | Partial (Ph1) / Full (Ph2) | Full | Full |
| **Phased delivery** | Да (3 фазы) | Да (3 фазы) | Да (3 фазы) |
| **P-issues Phase 1** | 7 | 8 | 8 |

---

## Часть V: Рекомендация

### Рекомендую: Вариант C "Простая бинарная логика"

**Почему именно C, а не A или B:**

**Против A (Быстрый старт):**
A быстрее запускается (5 дней), но Phase 1 не переписывает задачу — только добавляет annotation. По правилу R-4 ("Claude следует ЗАДАЧЕ"), annotation = LEARNINGS-уровень сигнал. Владелец 5+ раз говорил: "LEARNINGS — просто советы, Claude может проигнорировать." Annotation без rewrite — то же самое. Phase 1 варианта A нарушает дух R-4 и покрывает только ~50% stuck. Haiku rewrite в Phase 2 поднимает coverage, но это ещё 5-7 дней.

Вариант C за 7-10 дней даёт ~70% coverage И полное R-4 compliance. Разница с A = 2-3 дня, а результат значительно лучше.

**Против B (Полная реакция):**
B — самый мощный, но и самый сложный. 550 LOC в Phase 1, 5 escalation paths, state machine внутри execute loop. Тестирование всех комбинаций = дорого. Decision Point (missing prereq vs wrong approach) зависит от regex-классификации verify_command output — может misclassify.

Данные из исследований: "Beyond Final Code" показывает что 58.6% задач решаются с 1-2 ошибками. Graduated escalation (V1 → V2 → V3 → V4A/V4B) добавляет ~30% стоимости разработки ради ~10% дополнительного coverage. При этом основной выигрыш B над C — Task Insertion для missing prereq (S-2). Но epic regen в C ТОЖЕ решает S-2 (просто через regen всего эпика, а не targeted insertion). Дороже по LLM ($0.30 vs $0.10), но значительно проще в коде.

**Почему C:**

1. **Простота = надёжность.** 2 code paths, 1 boolean per task. Тестирование исчерпывающее: `wasRewritten=false → rewrite`, `wasRewritten=true → regen`. Каждый path покрывается одним test case.

2. **R-4 полностью соблюдён с первого дня.** Haiku ПЕРЕПИСЫВАЕТ задачу — Claude получает НОВОЕ task description с правильными references. Не annotation, не injection, не LEARNINGS-hint.

3. **7-10 дней до production value.** Быстрее B (10-12), ненамного дольше A (5-7), но с LLM rewrite сразу.

4. **Проверено конкурентами.** CodeR Manager = binary decision (submit or replan). RepairAgent FSM = forward or backtrack. Бинарная логика работает для coding agents.

5. **Данные для Phase 2.** Phase 1 собирает метрики: какие задачи решились rewrite, какие потребовали regen, какие причины stuck. Эти данные покажут нужен ли Decision Point (Task Insertion), proactive patching, или rollback.

### Порядок реализации

**Неделя 1 (дни 1-5):** Foundation (F-1..F-5, C-1, C-2, C-4) — cascade skip, verify_command, BLOCKER marker, GenWave retry, dirty files progress, stuck threshold, skip resume, crash detection.

**Неделя 2 (дни 6-10):** Haiku Rewrite + Epic Regen + wave-end batch. Новые файлы: `runner/rewrite.go`, `runner/replan.go`, `runner/prompts/rewrite.md`, `runner/prompts/regen-epic.md`. Интеграция в execute loop.

**Phase 2 (после 2-4 недель эксплуатации):** На основе данных Phase 1 выбрать из: Reference Patching, Rollback, Task Insertion, или всё сразу.

### Критическая зависимость

**F-2 (verify_command)** — MUST реализовать В ПЕРВУЮ ОЧЕРЕДЬ или параллельно. Без verify_command:
- Error Injection пустой (нет ошибок для inject)
- Haiku Rewrite слепой (нет конкретных ошибок в input)
- Rollback невозможен (нет baseline для сравнения)

verify_command = THE most reliable signal. Это подтверждают и владелец (R-6), и конкуренты (Composio CI injection, Zencoder RED/GREEN/VERIFY, Aider auto-lint).

---

## Приложение A: Полная карта P-issues → решения (Вариант C)

| Issue | Решение | Фаза | Статус |
|-------|---------|------|--------|
| P-01 | F-1: Cascade skip (BFS по DAG) | Phase 1 | Foundation |
| P-02 | F-4: BLOCKER marker | Phase 1 | Foundation |
| P-03 | F-3: GenWave retry + backoff | Phase 1 | Foundation |
| P-04 | F-5 + C-1: progressFiles() + stuck_threshold=3 | Phase 1 | Foundation |
| P-05 | Закрыт (CurrentEpic fix) | — | Done |
| P-06 | Haiku rewrite → Epic regen (автоматический) | Phase 1 | Core |
| P-07 | C-3: Отложен (sequential execution = no conflicts) | Growth | Backlog |
| P-08 | F-2: verify_command | Phase 1 | Foundation |
| P-09 | C-5: Tiered review | Phase 3 | Backlog |
| P-10 | Частично решено кешированием + regen при необходимости | Phase 2 | Backlog |
| P-11 | C-2: Skip resume при stuck | Phase 1 | Foundation |
| P-12 | 4-level classification | Phase 2 | Backlog |
| P-13 | Fallback prompt strategy | Phase 2 | Backlog |
| P-14 | Не нужен (фокус на interleaved) | — | Rejected |
| P-15 | Мониторинг | Phase 3 | Backlog |
| P-16 | Гарантированный review output | Phase 3 | Backlog |
| P-17 | F-5 снижает потребность | — | Backlog |
| P-18 | Формальные инварианты | Phase 2 | Backlog |
| P-19 | Haiku rewrite заменяет micro-diagnostic | Phase 1 | Replaced |
| P-20 | Нет реальных проблем | — | Backlog |
| P-21 | Reference Patching (proactive) | Phase 2 | Backlog |
| P-22 | LEARNINGS как контекст для rewrite/regen | Phase 1 | Core |
| P-23 | Закрыт (plan/validate.go) | — | Done |
| P-24 | Закрыт (runner.go guard) | — | Done |

**Phase 1 покрывает: 8 issues resolved, 3 closed (ранее), 1 replaced**
**Phase 2 добавляет: 4 issues**
**Phase 3 добавляет: 3 issues**
**Growth backlog: 5 issues**

---

## Приложение B: Конкурентная валидация Варианта C

| Элемент Варианта C | Кто из конкурентов делает аналогично | Результат у конкурента |
|--------------------|--------------------------------------|------------------------|
| verify_command output в prompt | Composio CI Failure Injection | 84.6% CI success rate, 41/41 self-corrected |
| Haiku rewrite (дешёвая модель) | Amp Oracle (inverse — дорогая модель) | Amp: "Oracle субагент предлагает альтернативную стратегию" |
| Binary decision (rewrite/regen) | CodeR Manager (submit/replan) | CodeR: Plans A-D fallback, $8/issue budget |
| Epic regen (scoped replan) | LangGraph replanner (full replan) | LangGraph: "replanner анализирует past_steps, решает модифицировать/продолжить" |
| Cascade skip (temporary) | Bazel --keep_going + Nx affected | Build systems: стандарт индустрии десятилетия |
| BLOCKER marker | Ни один из 30+ конкурентов | Structured exit signal = открытый пробел в индустрии |
| progressFiles() (dirty files) | OpenHands StuckDetector (action/observation) | OpenHands: 5 patterns, лучший stuck detection в индустрии |

**Ни один конкурент не комбинирует все 7 элементов.** Ralph с Вариантом C будет первым оркестратором, реализующим: git-level stuck detection + structured exit signal + LLM task rewrite + automatic epic regen в единой pipeline.
