# Редизайн эскалационной системы ralph

Дата: 2026-03-30

---

## Оглавление

1. [Словарь терминов](#словарь-терминов)
2. [Как ralph выполняет задачу сейчас](#как-ralph-выполняет-задачу-сейчас)
3. [Три триггера проблем (текущая реализация)](#три-триггера-проблем-текущая-реализация)
4. [Проблемы текущей реализации](#проблемы-текущей-реализации)
5. [Предложение: новая архитектура](#предложение-новая-архитектура)
6. [Haiku-диагностика: 10 сценариев](#haiku-диагностика-10-сценариев)
7. [Пакет фактов для Haiku](#пакет-фактов-для-haiku)
8. [Конфигурация](#конфигурация)
9. [Что меняется, что остаётся](#что-меняется-что-остаётся)
10. [План реализации](#план-реализации)

---

## Словарь терминов

### Turn (ход)

Один шаг Claude внутри сессии. Claude прочитал файл — 1 turn. Claude написал код — 1 turn. Claude запустил тесты — 1 turn. Один execute session содержит 10-15 turns.

### Execute session (сессия execute)

Один непрерывный запуск Claude для написания кода. Claude получает задачу, работает 10-15 [turns](#turn-ход), пытается написать код и закоммитить. Это **атомарная единица** — ralph запускает сессию и ждёт пока она закончится.

Результат сессии: либо Claude закоммитил (успех), либо не закоммитил (не успел или не смог).

### Коммит

Executor (Claude) делает `git add` + `git commit` **один раз в конце** [execute session](#execute-session-сессия-execute), только когда считает задачу завершённой и тесты зелёные. Промежуточных коммитов нет. "Нет коммита" = executor не довёл задачу до состояния "тесты проходят" за эту сессию.

### Execute-цикл

Несколько [execute sessions](#execute-session-сессия-execute) подряд для одной задачи **без review между ними**. Executor не закоммитил → ralph запускает его ещё раз. Максимум `max_iterations` сессий (дефолт 3).

```
Execute session 1 → нет коммита
Execute session 2 → нет коммита
Execute session 3 → нет коммита → лимит max_iterations → EXHAUSTED
```

Или:
```
Execute session 1 → нет коммита
Execute session 2 → коммит! → выход из execute-цикла → переход к review
```

### Review session (сессия review)

Отдельный запуск Claude для проверки кода. Claude читает написанный код, запускает тесты, ищет проблемы. Результат: либо "чисто" (задача принята), либо findings (список проблем).

### Review-цикл

Один полный круг: [execute-цикл](#execute-цикл) + [review session](#review-session-сессия-review). Executor написал код → reviewer проверил.

```
[Execute-цикл]         [Review session]
 Execute 1 → нет
 Execute 2 → коммит  →  Review → findings
```

Если review нашёл findings → начинается новый review-цикл (execute снова).
Если review чисто → задача принята.

### Общий цикл задачи

Все [review-циклы](#review-цикл) подряд для одной задачи. Может быть много кругов:

```
Review-цикл 1:  Execute × 2 → коммит → Review → findings (5 проблем)
Review-цикл 2:  Execute × 1 → коммит → Review → findings (2 проблемы)
Review-цикл 3:  Execute × 1 → коммит → Review → чисто ✓
```

В этом примере: 4 [execute sessions](#execute-session-сессия-execute) всего, 3 [review-цикла](#review-цикл), задача принята.

### Общий счётчик execute

**Новый термин (предлагается)**. Суммарное количество [execute sessions](#execute-session-сессия-execute) для одной задачи, через все [review-циклы](#review-цикл). В примере выше = 4. Используется для [spinning_threshold](#spinning_threshold).

---

## Как ralph выполняет задачу сейчас

### Три вложенных уровня

```
Задача
 └── Общий цикл задачи
      └── Review-цикл (повторяется до max_review_iterations раз)
           └── Execute-цикл (повторяется до max_iterations раз)
                └── Execute session (10-15 turns Claude)
```

### Пример нормальной работы

Конфиг: `max_turns: 15`, `max_iterations: 3`, `max_review_iterations: 6`

```
Execute session 1 (15 turns) → executor не успел → нет коммита
Execute session 2 (15 turns) → executor доделал → коммит ✓
→ Review → findings: 3 проблемы

Execute session 3 (15 turns) → исправил 2 из 3 → коммит ✓
→ Review → findings: 1 проблема

Execute session 4 (15 turns) → исправил → коммит ✓
→ Review → чисто ✓ → задача принята
```

Итого: 4 [execute sessions](#execute-session-сессия-execute), 3 [review-цикла](#review-цикл). Прогресс есть — findings уменьшаются (3 → 1 → 0). Это нормально.

### Пример проблемной работы

Важно отличать два типа "проблем":

**Тип 1 — executor работает, но не может довести до конца.**
Пишет код, меняет файлы, но тесты не проходят или executor не успевает исправить всё за 15 turns. Это **нормальная сложная задача** — нужна ещё одна сессия, прогресс есть.

```
Execute session 1 (15 turns) → executor изменил 3 файла, тесты красные → нет коммита
Execute session 2 (15 turns) → executor ещё изменил файлы → тесты зелёные → коммит ✓
```

**Тип 2 — executor застрял, ничего не делает.**
Например задача зависит от файла которого не существует, executor видит ошибку импорта и не знает что делать. Сессии заканчиваются одинаково — без изменений в файлах.

```
Execute session 1 (15 turns) → executor ничего не изменил (не знает как починить import)
Execute session 2 (15 turns) → executor ничего не изменил (та же причина)
Execute session 3 (15 turns) → executor ничего не изменил
  (3 сессии без прогресса — executor в тупике)

...может продолжаться бесконечно, сжигая $0.05-0.10 за пустую сессию.
```

Для **Типа 2** нужен механизм быстрого обнаружения — поймать "executor в тупике" на 2-3 сессии, а не ждать 10 попыток. Этот и другие механизмы описаны в следующем разделе.

---

## Три триггера проблем (текущая реализация)

### STUCK

**Что считает:** количество [execute sessions](#execute-session-сессия-execute) подряд без **прогресса** — то есть когда грязные файлы в рабочем каталоге НЕ меняются. Переменная `consecutiveNoCommit` (название историческое, но смысл — "нет прогресса").

**Важное уточнение:** STUCK это НЕ "нет коммита". [Коммит](#коммит) бывает редко — только в конце задачи. "Нет коммита" это нормально для сложной задачи. STUCK срабатывает когда executor **вообще ничего не делает** — не создаёт и не изменяет файлы в рабочем каталоге.

**Две разные ситуации:**

| Ситуация | Грязные файлы | Коммит | STUCK? |
|----------|--------------|--------|--------|
| Executor пишет код, пытается доделать | Меняются | Нет | НЕ STUCK (прогресс есть) |
| Executor застрял, ничего не делает | Не меняются | Нет | STUCK |
| Executor довёл до конца | Закоммичены | Есть | Задача принята |

**История:** изначально STUCK был привязан к "нет коммита", но Story 22.3 исправила — появлялись false positives: executor активно писал код, но не успевал закоммитить → флагировался как STUCK хотя работа шла. Теперь триггер смотрит именно на **отсутствие прогресса в файлах**.

**Когда срабатывает:** executor 2-3 [execute sessions](#execute-session-сессия-execute) подряд не изменил ни одного файла в рабочем каталоге.

**Что делает:**
1. Error injection — ralph запускает `verify_command` (например `npm test`), берёт вывод ошибок и вставляет в системный промпт следующей [execute session](#execute-session-сессия-execute): "вот твои ошибки, исправь"
2. Если error injection не помог → rewrite задачи (Haiku переписывает AC)
3. Если rewrite не помог → epic regen (Haiku переписывает все задачи эпика)

**Зачем нужен:** без STUCK executor может крутиться в пустом loop на 10+ попыток × $0.05-0.10 = $1+ за одну зависшую задачу. STUCK ломает такой loop рано — на 2-й попытке, давая executor'у подсказку и шанс переосмыслить подход за $0.20-0.30 вместо $1+.

**Реальный кейс из багов:** файл `sse.ts`, executor ничего не находил что исправить, reviewer галлюцинировал 3 findings, 100+ итераций в бесконечном loop — именно STUCK (Story 7.5) это сломал.

**Пример:**
```
Execute session 1 → файлы не менялись → progressCount = 1
Execute session 2 → файлы не менялись → progressCount = 2 → STUCK!
  → error injection (подсказка ошибок из verify_command)
Execute session 3 → файлы начали меняться → НЕ STUCK (прогресс пошёл)
```

Или если подсказка не помогла:
```
Execute session 1 → файлы не менялись
Execute session 2 → файлы не менялись → STUCK → error injection
Execute session 3 → файлы всё ещё не менялись → STUCK повторно → rewrite задачи
```

### EXHAUSTED

**Что считает:** количество [execute sessions](#execute-session-сессия-execute) внутри одного [execute-цикла](#execute-цикл). Переменная `executeAttempts`.

**Когда срабатывает:** `executeAttempts >= max_iterations` (дефолт 3). Executor использовал все попытки в рамках одного [review-цикла](#review-цикл) и ни разу не закоммитил.

**Что делает:** вызывает Haiku-диагностику (`RunDiagnostic`). Haiku получает задачу + verify output + LEARNINGS + file tree и выбирает действие: continue (ещё попытка) / rewrite / prerequisite (epic regen).

**Связь с STUCK:** EXHAUSTED срабатывает когда STUCK не помог. Лестница: подсказка (STUCK) → диагноз (EXHAUSTED).

**Пример:**
```
Execute session 1 → нет коммита → STUCK → error injection
Execute session 2 → нет коммита → STUCK → rewrite
Execute session 3 → нет коммита → EXHAUSTED (3/3) → Haiku-диагноз
```

### SPINNING

**Что считает:** количество [review-циклов](#review-цикл) с findings. Переменная `reviewCycles`.

**Когда срабатывает:** `reviewCycles >= max_review_iterations` (дефолт 6). Review N раз нашёл findings и задача не была принята.

**Что делает:** rewrite задачи **вслепую** (без Haiku-диагностики). Если rewrite уже был → epic regen.

**Пример:**
```
Review-цикл 1: Execute → коммит → Review → findings → reviewCycles = 1
Review-цикл 2: Execute → коммит → Review → findings → reviewCycles = 2
...
Review-цикл 6: Execute → коммит → Review → findings → reviewCycles = 6 → SPINNING!
  → rewrite вслепую
```

---

## Проблемы текущей реализации

### Проблема А: SPINNING и review склеены

`max_review_iterations` одновременно означает:
- "сколько раз запускать review" (настройка review)
- "когда считать SPINNING" (триггер эскалации)

Это два разных смысла в одном числе. Нельзя настроить отдельно.

**Пример проблемы:** пользователь ставит `max_review_iterations: 1` — хочет лёгкий review, одна проверка. Но SPINNING сработает после первого же review с findings. Одна проверка нашла 3 проблемы — и ralph уже считает задачу "крутящейся".

### Проблема Б: Review нельзя отключить

`max_review_iterations` обязательно > 0 в валидации. Нет способа сказать "не запускай review, просто прими коммит".

### Проблема В: SPINNING без диагноза

При [EXHAUSTED](#exhausted) ralph вызывает Haiku — это правильно. При [SPINNING](#spinning) ralph делает rewrite вслепую — не понимая почему задача крутится. Может файл не существует (сценарий 1), может стек неверный (сценарий 5), может задача уже реализована (сценарий 8) — ralph не разбирается.

### Проблема Г: SPINNING не работает без review

Если review выключить (гипотетически) — `reviewCycles` никогда не инкрементируется. SPINNING никогда не сработает. Задача будет крутиться вечно (до [EXHAUSTED](#exhausted) в каждом цикле).

---

## Предложение: новая архитектура

### Принцип

Разделить три вещи:
1. **Review** — сколько раз проверять код (настройка качества)
2. **EXHAUSTED** — executor не справился за N попыток в одном цикле (ранняя диагностика)
3. **SPINNING** — задача крутится слишком долго в целом (финальная диагностика)

### Новые триггеры

#### STUCK (без изменений)

Executor не закоммитил в нескольких [execute sessions](#execute-session-сессия-execute) подряд внутри одного [execute-цикла](#execute-цикл).

Действие: error injection (подсказать ошибки). Быстрая помощь, 0 токенов.

#### EXHAUSTED (расширяем Haiku-промпт)

`executeAttempts >= max_iterations` — executor использовал все попытки в рамках одного [execute-цикла](#execute-цикл).

Действие: **Haiku-диагностика** (уже реализована, расширяем промпт на 10 сценариев). Ранняя диагностика внутри одного цикла.

#### SPINNING (переделываем)

**Новый триггер:** [общий счётчик execute](#общий-счётчик-execute) `>= spinning_threshold`.

Считает ВСЕ [execute sessions](#execute-session-сессия-execute) для задачи — через все [review-циклы](#review-цикл), через все [execute-циклы](#execute-цикл). Не зависит от review.

Действие: **та же Haiku-диагностика** что при [EXHAUSTED](#exhausted-расширяем-haiku-промпт). Тот же промпт, тот же [пакет фактов](#пакет-фактов-для-haiku), те же [10 сценариев](#haiku-диагностика-10-сценариев).

Разница: EXHAUSTED — ранняя диагностика (внутри одного цикла). SPINNING — финальная диагностика (задача крутится слишком долго в целом).

### Итоговая схема

```
Задача начинается
    │
    ▼
┌─ Execute session (10-15 turns) ◄──────────────────────┐
│   │                                                     │
│   ▼                                                     │
│  Закоммитил?                                            │
│   │                                                     │
│   ├── НЕТ                                               │
│   │    │                                                │
│   │    ▼                                                │
│   │   STUCK? (нет коммита 2-3 сессии подряд)            │
│   │    ├── НЕТ → ещё execute session ──────────────────►│
│   │    └── ДА → error injection (подсказать ошибки) ───►│
│   │                                                     │
│   │   EXHAUSTED? (max_iterations попыток без коммита)   │
│   │    └── ДА → Haiku-диагностика → действие            │
│   │                                                     │
│   └── ДА (коммит есть)                                  │
│        │                                                │
│        ▼                                                │
│       Review включён? (max_review_iterations > 0)       │
│        ├── НЕТ → задача принята ✓                       │
│        └── ДА → Review session                          │
│                  ├── Чисто → задача принята ✓            │
│                  └── Findings → обратно к Execute ──────►│
│                                                         │
│   Общий счётчик execute >= spinning_threshold?           │
│    ├── НЕТ → продолжать ──────────────────────────────►│
│    └── ДА → SPINNING → Haiku-диагностика → действие     │
└─────────────────────────────────────────────────────────┘
```

### Пример: review включён, задача нормальная

Конфиг: `max_iterations: 3, max_review_iterations: 6, spinning_threshold: 18`

```
Execute session 1 → нет коммита (общий счётчик: 1)
Execute session 2 → коммит → Review → findings (общий счётчик: 2)
Execute session 3 → коммит → Review → findings (общий счётчик: 3)
Execute session 4 → коммит → Review → чисто ✓ (общий счётчик: 4)
```

Задача принята за 4 execute sessions. Ни один триггер не сработал.

### Пример: review выключен, задача нормальная

Конфиг: `max_iterations: 3, max_review_iterations: 0, spinning_threshold: 9`

```
Execute session 1 → нет коммита (общий счётчик: 1)
Execute session 2 → коммит → задача принята ✓ (общий счётчик: 2)
```

Review не запускается. Задача принята после коммита.

### Пример: задача застряла (с review)

Конфиг: `max_iterations: 3, max_review_iterations: 6, spinning_threshold: 12`

```
Execute session 1 → нет коммита (общий: 1)
Execute session 2 → нет коммита → STUCK → error injection (общий: 2)
Execute session 3 → нет коммита → EXHAUSTED (3/3) → Haiku-диагноз (общий: 3)
  Haiku: "сценарий 1, rewrite" → ralph переписывает задачу
Execute session 4 → коммит → Review → findings (общий: 4)
Execute session 5 → коммит → Review → findings (общий: 5)
...
Execute session 12 → (общий: 12) → SPINNING → Haiku-диагноз (финальный)
  Haiku: "сценарий 9, epic regen" → ralph переписывает все задачи эпика
```

### Пример: задача застряла (без review)

Конфиг: `max_iterations: 3, max_review_iterations: 0, spinning_threshold: 9`

```
Execute session 1 → нет коммита (общий: 1)
Execute session 2 → нет коммита → STUCK → error injection (общий: 2)
Execute session 3 → нет коммита → EXHAUSTED → Haiku-диагноз (общий: 3)
  Haiku: "continue" → ещё попытки
Execute session 4 → нет коммита (общий: 4)
...
Execute session 9 → (общий: 9) → SPINNING → Haiku-диагноз (финальный)
```

SPINNING работает одинаково с review и без — считает [execute sessions](#execute-session-сессия-execute), не [review-циклы](#review-цикл).

---

## Haiku-диагностика: 10 сценариев

Вызывается в двух точках: при [EXHAUSTED](#exhausted-расширяем-haiku-промпт) (ранняя) и при [SPINNING](#spinning-переделываем) (финальная). Один и тот же промпт.

### Сценарии

| # | Сценарий | Описание | Действие |
|---|----------|----------|---------|
| 1 | Несуществующая зависимость | Файл/модуль не существует в проекте | rewrite task |
| 2 | Неверный путь к файлу | Файл есть, но по другому пути | rewrite task |
| 3 | Логический конфликт задач | Предыдущая задача изменила файл, текущая ожидает старую версию | rewrite / epic regen |
| 4 | Задача слишком большая | Не влезает в бюджет [turns](#turn-ход) | rewrite (split на 2-3) |
| 5 | Изменился стек | Задача для mongoose, проект на Prisma | rewrite task |
| 6 | Противоречие архитектуре | AC нарушает правила проекта из LEARNINGS | rewrite task |
| 7 | Неоднозначный AC | AC расплывчаты, executor каждый раз делает разное | rewrite task |
| 8 | Задача-призрак | Функциональность уже реализована | skip task |
| 9 | Неверный порядок | Задача B до задачи A | epic regen |
| 10 | Внешняя система | БД/API недоступны | env fix / halt |

### Ответ Haiku

```
Сценарий: N (1-10)
Confidence: HIGH / LOW
Действие: rewrite_task / epic_regen / skip / env_fix / halt / continue
Причина: одна строка
```

- **HIGH confidence** → ralph выполняет действие
- **LOW confidence** → ralph даёт ещё порцию попыток, повторяет диагноз при следующем триггере

### Когда вызывается EXHAUSTED vs SPINNING

| | EXHAUSTED | SPINNING |
|-|-----------|----------|
| **Когда** | Рано (3 [execute sessions](#execute-session-сессия-execute) без коммита) | Поздно (12-18 [execute sessions](#execute-session-сессия-execute) суммарно) |
| **Смысл** | "Executor не справился за один цикл" | "Задача крутится слишком долго" |
| **Что после** | Действие Haiku, потом новый [execute-цикл](#execute-цикл) | Действие Haiku, если не помогло → halt |
| **Промпт** | Тот же | Тот же |

---

## Пакет фактов для Haiku

Ralph собирает перед вызовом Haiku (0 токенов — только чтение файлов и git):

### Базовый пакет (всегда доступен)

| Факт | Откуда | Зачем |
|------|--------|-------|
| Текст задачи | sprint-tasks.md | Haiku видит что нужно сделать |
| Количество [execute sessions](#execute-session-сессия-execute) | [общий счётчик execute](#общий-счётчик-execute) | Haiku понимает масштаб проблемы |
| По каждой сессии: был [коммит](#коммит) или нет | escalation-state.json | Паттерн: всё без коммитов vs коммитит но review не принимает |
| Verify_command output | `RunVerifyCommand()` | Compile errors — главный источник: `Cannot find module`, `ECONNREFUSED` |
| `git diff --name-only` каждой попытки | git | Какие файлы менялись: одни и те же (сложная задача) или разные (большая задача) |
| File tree проекта | `find . -type f -name "*.ts"` | Haiku видит реальную структуру |
| LEARNINGS последние 10-20 строк | LEARNINGS.md | Архитектурные правила, стек, прошлые проблемы |
| Список открытых задач | sprint-tasks.md | Для [сценария 9](#сценарии): Haiku видит другие задачи и их порядок |

### Дополнительно (если review включён)

| Факт | Откуда | Зачем |
|------|--------|-------|
| Findings из каждого [review-цикла](#review-цикл) | review-findings.md | Конкретные проблемы которые reviewer нашёл |
| File поле из findings | ReviewFinding.File | Какие файлы проблемные (см. [общий механизм извлечения](replan-detection-scenarios.md#общий-механизм-извлечения-имён-файлов-и-модулей)) |

### Дополнительно (специфика отдельных сценариев)

| Сценарий | Доп. факт | Зачем |
|----------|-----------|-------|
| 1, 2 | `find . -name "X"` по именам из verify output | Файл существует? По какому пути? |
| 3 | `git log --oneline -5 -- <файл>` | Кто и когда менял проблемный файл |

---

## Конфигурация

### Текущая

```yaml
max_iterations: 3            # execute попыток в одном execute-цикле
max_review_iterations: 6     # = и "сколько review" и "когда SPINNING" (проблема!)
```

### Предлагаемая

```yaml
# Сколько execute sessions подряд без коммита → EXHAUSTED.
# Внутри одного review-цикла.
max_iterations: 3

# Сколько review-циклов максимум для одной задачи.
# 0 = review выключен (executor коммитит → задача принята).
max_review_iterations: 6

# Общий лимит execute sessions для одной задачи.
# Через все review-циклы суммарно.
# Когда достигнут → SPINNING → Haiku-диагностика.
# Не зависит от review (работает и при max_review_iterations: 0).
spinning_threshold: 18
```

### Примеры конфигов

**Строгий review, высокий порог SPINNING:**
```yaml
max_iterations: 3
max_review_iterations: 6
spinning_threshold: 18
# 6 review-циклов по 3 execute = 18 максимум. SPINNING на потолке.
```

**Лёгкий review, средний порог SPINNING:**
```yaml
max_iterations: 3
max_review_iterations: 1
spinning_threshold: 9
# 1 review, но SPINNING только после 9 execute — не после первого review с findings.
```

**Без review:**
```yaml
max_iterations: 3
max_review_iterations: 0
spinning_threshold: 9
# Review выключен. Executor коммитит → задача принята. SPINNING после 9 execute без коммита.
```

---

## Что меняется, что остаётся

### Не трогаем

| Что | Почему |
|-----|--------|
| Execute промпт (execute.md) | Не связан с эскалацией |
| Review промпт (review.md) | Не связан с эскалацией |
| LEARNINGS | Не связан с эскалацией |
| PreFlightCheck | Работает правильно |
| ENV_SETUP / ENV_BLOCKED / checkEnvRecovery | Полностью покрывает [сценарий 10](#сценарии) |
| BLOCKER маркер | Полностью покрывает часть [сценария 8](#сценарии) |
| P3 Hallucination Detection | Полностью покрывает часть [сценария 8](#сценарии) |
| Error injection в STUCK | Быстрая помощь, 0 токенов |

### Меняем

| Что | Как |
|-----|-----|
| `max_review_iterations: 0` | Разрешить 0 = review выключен |
| Добавить `spinning_threshold` | Новый параметр в конфиге |
| SPINNING триггер | Считать [общий счётчик execute](#общий-счётчик-execute) вместо `reviewCycles` |
| handleSpinning | Haiku-диагностика вместо слепого rewrite |
| handleExhausted → RunDiagnostic | Расширить промпт на 10 сценариев |
| Сбор фактов | Собирать [пакет фактов](#пакет-фактов-для-haiku) перед Haiku |
| Маршрутизация действий | По результату Haiku: rewrite / epic regen / skip / halt |

---

## План реализации

### Блок 1: BUG-A и BUG-B (исправления текущих багов)

| # | Что | Размер | Ссылка |
|---|-----|--------|--------|
| 1.1 | ReplaceTaskByLine — замена задачи по номеру строки | Малый | [open-bugs-escalation.md](open-bugs-escalation.md#bug-a) |
| 1.2 | EpicID в TaskEntry из source-комментариев | Большой | [open-bugs-escalation.md](open-bugs-escalation.md#bug-b) |

### Блок 2: Разделение конфигурации

| # | Что | Размер |
|---|-----|--------|
| 2.1 | Добавить `spinning_threshold` в Config, defaults, валидацию | Малый |
| 2.2 | Разрешить `max_review_iterations: 0` (убрать проверку > 0) | Малый |
| 2.3 | Пропускать review если `max_review_iterations == 0` | Малый |
| 2.4 | Добавить `totalExecuteAttempts` счётчик в runner.go | Малый |
| 2.5 | SPINNING триггер: `totalExecuteAttempts >= spinning_threshold` | Малый |

### Блок 3: Haiku-диагностика

| # | Что | Размер |
|---|-----|--------|
| 3.1 | Сбор [пакета фактов](#пакет-фактов-для-haiku) (verify, git diffs, file tree, LEARNINGS, задачи) | Средний |
| 3.2 | Расширить Haiku-промпт на [10 сценариев](#сценарии) | Средний |
| 3.3 | handleSpinning → Haiku-диагностика вместо слепого rewrite | Средний |
| 3.4 | handleExhausted → тот же расширенный промпт | Малый |
| 3.5 | Маршрутизация: результат Haiku → действие (rewrite/regen/skip/halt) | Средний |
| 3.6 | Сохранение фактов в escalation-state.json между перезапусками | Малый |
