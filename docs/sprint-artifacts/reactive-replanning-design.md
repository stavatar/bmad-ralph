# Reactive Replanning — Design Document

**Дата:** 2026-03-15
**Статус:** Draft / RFC
**Проблема:** Задачи становятся невыполнимыми из-за новой информации, обнаруженной только при execute

---

## 1. Проблема (Case Study: Prisma 7.5)

### Сценарий

1. `ralph plan --interleaved` генерирует epic-plan на основе `architecture.md`
2. В architecture.md описан стандартный Prisma Client API
3. В проекте установлен Prisma 7.5 — кардинально новый API (adapter, нет прямого PrismaClient)
4. Wave 2, задача "Create Prisma client singleton" — Claude при execute обнаруживает несовместимость
5. Claude записывает в LEARNINGS.md: "Prisma 7.5 client engine requires adapter"
6. Тесты падают -> no commit -> retry -> снова падают
7. 5 попыток x $0.50 = $2.50 впустую на одну задачу
8. Все зависимые задачи (миграции, seed, CRUD) — тоже провалятся
9. Epic-plan "frozen" — runner не адаптирует его

### Корневая причина

Plan генерируется на основе документов (architecture.md, prd.md), которые описывают
**намерение**, а не **реальность** кодовой базы. Расхождение обнаруживается только
когда Claude пытается реализовать задачу и сталкивается с фактическим API/версией/структурой.

### Почему текущие механизмы недостаточны

| Механизм | Что делает | Почему не помогает |
|---|---|---|
| **LEARNINGS.md** | Claude записывает инсайт | Runner не читает LEARNINGS при принятии решений — только передаёт в промпт следующей сессии |
| **Stuck detection** (Story 7.5) | `consecutiveNoCommit >= StuckThreshold` -> InjectFeedback | Feedback = "try different approach" — Claude пробует другой подход к той же невыполнимой задаче |
| **Similarity detection** (Story 7.8) | Повторяющиеся diff patterns -> warning/gate | Обнаруживает повтор, но не меняет задачу и не пропускает зависимые |
| **Budget/task budget** | Ограничивает расходы | SkipTask — но не скипает зависимые задачи, и не адаптирует план |
| **Emergency gate** | Человек решает: retry/skip/quit | Ручное вмешательство — для каждой задачи отдельно |
| **Wave failure (interleaved)** | R/S/A menu или auto-skip | Скипает всю волну целиком, не адаптирует следующие |

---

## 2. Таксономия failure: "не смог" vs "невозможно"

Критическое различие — runner должен уметь отличать ситуации:

### A. Transient failure (не хватило ресурсов)

- Dirty files на диске (частичная реализация)
- Тесты проходили на промежуточном этапе
- Claude пишет: "ran out of turns", "need more time"
- LEARNINGS: тактические заметки ("test X needs mock Y")

**Правильная реакция:** retry с увеличенным budget/turns

### B. Systematic failure (задача невыполнима в текущей формулировке)

- Тесты ПАДАЮТ на самом базовом уровне (import fails, API not found)
- Claude пишет: "requires X which is not available", "API changed", "incompatible version"
- LEARNINGS содержит **блокирующую информацию**: "Prisma 7.5 requires adapter", "pg_vector extension not installed"
- Один и тот же паттерн ошибки во всех retry

**Правильная реакция:** остановить retry, классифицировать, адаптировать план

### Сигналы для классификации

```
BLOCKER_SIGNALS = [
  # Ключевые фразы в LEARNINGS.md (последние записи)
  "requires .+ which is not",
  "API changed",
  "incompatible",
  "deprecated .+ removed",
  "not available",
  "breaking change",
  "adapter required",
  "module not found",

  # Структурные паттерны
  "no commit" + "tests fail" + same_error_across_retries,
  LEARNINGS_new_entry_mentions_same_entity_as_task,
]
```

---

## 3. Предлагаемый механизм: Blocker Detection + Reactive Skip

### 3.1 Принципы дизайна

1. **Минимальная инвазивность** — не переписывать runner, добавить один decision point
2. **Language-agnostic** — не парсить конкретные фреймворки, анализировать LEARNINGS
3. **Conservative** — ложный blocker хуже чем лишний retry; порог должен быть высоким
4. **No auto-replan** — автоматическая перегенерация задач слишком рискованна и дорога
5. **Cascade skip** — если задача A помечена blocker, зависимые задачи B,C,D скипаются

### 3.2 Архитектура

```
┌─────────────────────────────────────────────────────┐
│                   runner.execute()                    │
│                                                       │
│  ┌─────────┐    ┌──────────┐    ┌──────────────────┐ │
│  │ execute  │───>│ no commit│───>│ ResumeExtraction │ │
│  │ session  │    │ detected │    │ (writes LEARNINGS)│ │
│  └─────────┘    └──────────┘    └────────┬─────────┘ │
│                                          │            │
│                    ┌─────────────────────┐│           │
│                    │ ClassifyFailure()   ││ <-- NEW   │
│                    │                     ││           │
│                    │ reads: LEARNINGS.md ││           │
│                    │ reads: task text    ││           │
│                    │ reads: retry count  ││           │
│                    │                     ││           │
│                    │ returns:            ││           │
│                    │  - transient        ││           │
│                    │  - blocker(reason)  ││           │
│                    └─────────┬───────────┘│           │
│                              │            │           │
│                   ┌──────────▼──────────┐ │           │
│                   │ if blocker:         │ │           │
│                   │   SkipTask()        │ │           │
│                   │   WriteBlockerFile()│ │           │
│                   │   continue          │ │           │
│                   └─────────────────────┘ │           │
│                                           │           │
└───────────────────────────────────────────┘           │
                                                        │
┌───────────────────────────────────────────────────────┘
│
│  ┌─────────────────────────────────────────────────┐
│  │              runInterleaved()                     │
│  │                                                   │
│  │  before each wave:                                │
│  │    ReadBlockerFile()                              │
│  │    for each epic in wave:                         │
│  │      if any task depends on blocked entity:       │
│  │        skip epic (cascade)                        │
│  │                                                   │
│  │  after all waves:                                 │
│  │    print blocker summary                          │
│  │    suggest: "ralph plan --replan"                 │
│  └─────────────────────────────────────────────────┘
```

### 3.3 Компоненты

#### A. `ClassifyFailure()` — runner/classify.go (новый файл)

```go
// ClassifyFailure analyzes LEARNINGS.md entries written during the current
// task's execute attempts and determines if failure is transient or blocking.
//
// Decision logic:
//   1. If retryCount < minRetriesBeforeClassify (default: 2) → transient
//      (give Claude a fair chance before concluding "blocker")
//   2. Read LEARNINGS.md, extract entries added since snapshot
//   3. Match new entries against blocker signal patterns
//   4. If match found AND task description mentions same entity → blocker
//   5. Otherwise → transient
//
// Returns: classification string ("transient" | "blocker") and reason.
func ClassifyFailure(
    projectRoot string,
    taskText string,
    learningsSnapshot string,  // LEARNINGS.md content before first attempt
    retryCount int,
    cfg ClassifyConfig,
) (classification string, reason string)
```

Ключевые свойства:
- **Пороговый retry count** — не срабатывает на первом failure (может быть случайность)
- **Анализирует только НОВЫЕ записи** — diff между snapshot и текущим LEARNINGS.md
- **Entity matching** — "Prisma" в задаче + "Prisma 7.5 requires adapter" в LEARNINGS = match
- **Паттерн-based, не LLM-based** — regex на ключевые фразы, без доп. сессий Claude

#### B. `BlockerFile` — .ralph/blockers.json

```json
{
  "version": 1,
  "blockers": [
    {
      "task_hash": "a3f2b1",
      "task_desc": "Create Prisma client singleton",
      "reason": "Prisma 7.5 requires adapter pattern, not direct PrismaClient",
      "learning_entry": "## tooling: Prisma 7.5 client engine [prisma, src/lib/prisma.ts:1]\nPrisma 7.5 client engine requires adapter...",
      "entity": "prisma",
      "wave": 2,
      "timestamp": "2026-03-15T14:30:00Z",
      "cost_wasted": 2.50,
      "retry_count": 5
    }
  ]
}
```

Свойства:
- Персистентный между run'ами (crash recovery)
- Содержит `entity` — ключевое слово для cascade-скипа зависимых задач
- Содержит `learning_entry` — оригинальная запись из LEARNINGS для контекста
- Содержит `cost_wasted` — для отчётности

#### C. Cascade Skip в `runInterleaved()` — cmd/ralph/plan.go

Перед запуском каждой волны:
1. Прочитать `.ralph/blockers.json`
2. Для каждого эпика в волне: проверить, содержит ли его описание `entity` из blockers
3. Если да — пометить эпик как "blocked" в waveResults, не генерировать задачи

```go
// filterBlockedEpics removes epics from waveEpics whose descriptions
// mention entities from active blockers. Returns filtered list and
// list of blocked epic IDs with reasons.
func filterBlockedEpics(
    waveEpics []string,
    epicBodies map[string]string,
    blockers []Blocker,
) (allowed []string, blocked map[string]string)
```

#### D. Точка интеграции в runner.execute() (строка ~1283)

Текущий код при stuck detection:

```go
consecutiveNoCommit++
if r.Cfg.StuckThreshold > 0 && consecutiveNoCommit >= r.Cfg.StuckThreshold {
    stuckMsg := fmt.Sprintf("No commit in last %d attempts...", consecutiveNoCommit)
    // ... InjectFeedback
}
```

Предлагаемое изменение — добавить **после** stuck detection, **перед** retry:

```go
// Blocker detection: after stuck threshold, classify failure.
if r.Cfg.BlockerDetectionEnabled && consecutiveNoCommit >= r.Cfg.StuckThreshold {
    classification, reason := ClassifyFailure(
        r.Cfg.ProjectRoot,
        taskText,
        learningsSnapshot,
        consecutiveNoCommit,
        r.Cfg.ClassifyConfig,
    )
    if classification == "blocker" {
        log.Error("blocker detected",
            "task", taskText,
            "reason", reason,
        )
        WriteBlocker(blockerPath, Blocker{
            TaskHash:    TaskHash(taskText),
            TaskDesc:    taskDescription(taskText),
            Reason:      reason,
            // ...
        })
        taskDesc := taskDescription(taskText)
        if err := SkipTask(r.TasksFile, taskDesc); err != nil {
            return err
        }
        if r.Metrics != nil {
            r.Metrics.RecordError("blocker", reason)
            r.Metrics.FinishTask("blocked", lastKnownSHA)
        }
        wasSkipped = true
        break // exit review cycle loop
    }
}
```

---

## 4. Паттерны обнаружения блокеров

### 4.1 Regex-based сигналы в LEARNINGS.md

```go
var blockerPatterns = []*regexp.Regexp{
    // API/version incompatibility
    regexp.MustCompile(`(?i)requires?\s+.+\s+(?:which is not|not available|not installed)`),
    regexp.MustCompile(`(?i)(?:API|interface|method)\s+(?:changed|removed|deprecated|incompatible)`),
    regexp.MustCompile(`(?i)breaking\s+change`),
    regexp.MustCompile(`(?i)(?:module|package|dependency)\s+not\s+found`),
    regexp.MustCompile(`(?i)adapter\s+(?:required|needed|must)`),
    regexp.MustCompile(`(?i)version\s+\d+\.?\d*\s+(?:requires?|needs?|expects?)`),

    // Environment/infra blockers
    regexp.MustCompile(`(?i)(?:extension|plugin|service)\s+not\s+(?:installed|enabled|available)`),
    regexp.MustCompile(`(?i)(?:connection|access)\s+(?:refused|denied|failed)\s+to`),
    regexp.MustCompile(`(?i)(?:permission|credential|auth)\s+(?:denied|missing|invalid)`),
}
```

### 4.2 Entity extraction

Извлечь из LEARNINGS-записи ключевые сущности для cascade:

```go
// extractEntities returns lowercase entity names from a LEARNINGS section header.
// "## tooling: Prisma 7.5 client engine [prisma, src/lib/prisma.ts:1]"
//   → ["prisma"]
//
// "## architecture: NextAuth v5 config [auth, src/auth.ts:1]"
//   → ["nextauth", "auth"]
func extractEntities(section string) []string
```

### 4.3 Task-entity correlation

```go
// taskMentionsEntity returns true if the task description (lowercased)
// contains the entity keyword.
// "Create Prisma client singleton" + "prisma" → true
func taskMentionsEntity(taskDesc string, entity string) bool {
    return strings.Contains(strings.ToLower(taskDesc), strings.ToLower(entity))
}
```

---

## 5. Конфигурация

Новые поля в `config.Config`:

```yaml
# .ralph.yaml
blocker_detection: true          # включить/выключить (default: false, opt-in)
blocker_min_retries: 2           # минимум retry перед классификацией (default: 2)
blocker_cascade: true            # пропускать зависимые задачи (default: true)
```

Осознанный выбор: **opt-in** (default: false). Механизм новый, требует обкатки.
Не включается автоматически, чтобы не ломать существующие workflows.

---

## 6. Поведение в разных режимах

### 6.1 `ralph run` (standalone)

1. Stuck detection -> ClassifyFailure -> если blocker:
   - SkipTask + записать в blockers.json
   - Следующая задача: если зависит от заблокированной (entity match в описании) -> тоже skip
   - Продолжить к следующей независимой задаче

2. В конце run: вывести summary:
   ```
   [blocker] 3 задачи заблокированы (prisma): "Prisma 7.5 requires adapter"
     - Create Prisma client singleton (skipped)
     - Add database migrations (cascade skip)
     - Seed development data (cascade skip)
   Рекомендация: обновите architecture.md и запустите `ralph plan --replan`
   ```

### 6.2 `ralph plan --interleaved` (wave loop)

1. RunnerFunc вызывает `runner.Run()` -> blocker обнаружен внутри run
2. После run: проверить blockers.json перед генерацией следующей волны
3. Эпики, содержащие заблокированные entities -> cascade skip на уровне wave

### 6.3 `ralph plan --replan` (пока не существует, будущая команда)

Перечитывает blockers.json + LEARNINGS.md и регенерирует задачи с учётом
новой информации. Это **ручной** trigger, не автоматический — пользователь
должен сначала решить проблему (обновить architecture.md, установить adapter, etc).

---

## 7. Альтернативы (рассмотренные и отклонённые)

### 7.1 LLM-based classification (отклонено)

**Идея:** Запустить Claude сессию для анализа LEARNINGS + task -> "blocker or not?"

**Против:**
- Дополнительная сессия = $0.10-0.50 за каждый failure
- Latency: 10-30 секунд
- Нет гарантии стабильности (LLM может ответить по-разному)
- Regex-паттерны дешевле, быстрее, детерминированы

### 7.2 Auto-rewrite задачи (отклонено)

**Идея:** Claude переписывает описание задачи на основе LEARNINGS ("use adapter pattern")

**Против:**
- Переписанная задача может быть некорректной (hallucination)
- Нарушает контракт плана — задачи должны быть reviewed
- Добавляет сложность: как валидировать переписанную задачу?
- Может создать несовместимость с последующими задачами

### 7.3 Pause + replan всего плана (отклонено для автоматического режима)

**Идея:** При обнаружении blocker — полная остановка и перегенерация epic-plan

**Против:**
- Дорого ($1-5 за перегенерацию)
- Может сломать уже выполненные волны
- Требует полного контекста (все документы + все выполненные задачи)
- Лучше подходит как ручная команда (`ralph plan --replan`)

### 7.4 Увеличить контекст execute (частично принято — уже работает)

**Идея:** LEARNINGS уже инжектируются в execute prompt

**Проблема:** Claude видит LEARNINGS, но задача по-прежнему требует "Create PrismaClient"
— а правильный ответ это "Create PrismaClient with adapter" или вообще другая архитектура.
LEARNINGS помогают на уровне тактики, но не на уровне стратегии (задача сформулирована
неправильно).

---

## 8. Метрики и наблюдаемость

### 8.1 Structured logs

```
level=ERROR msg="blocker detected" task="- [ ] Create Prisma client singleton" reason="Prisma 7.5 requires adapter" entity="prisma" retry_count=5 cost_wasted=2.50
level=INFO  msg="cascade skip" task="- [ ] Add database migrations" blocked_by="prisma" original_blocker="Create Prisma client singleton"
```

### 8.2 RunMetrics расширение

```go
type RunMetrics struct {
    // ... existing fields
    BlockersDetected int      // количество обнаруженных блокеров
    CascadeSkips     int      // количество cascade-скипов
    BlockedEntities  []string // уникальные entity names
    WastedCost       float64  // деньги потраченные на заблокированные задачи до обнаружения
}
```

### 8.3 Terminal summary

```
[run] 8/12 задач выполнено, 1 заблокирована, 3 cascade-skip
[blocker] prisma: "Prisma 7.5 requires adapter" ($2.50 wasted)
[action] Обновите architecture.md и запустите `ralph plan --replan`
```

---

## 9. Стоимостной анализ

### Без reactive replanning (текущее поведение)

- Задача "Prisma client": 5 retry x $0.50 = **$2.50**
- Зависимая "Migrations": 5 retry x $0.50 = **$2.50**
- Зависимая "Seed data": 5 retry x $0.50 = **$2.50**
- Зависимая "CRUD endpoints": 5 retry x $0.50 = **$2.50**
- **Итого: $10.00** впустую (20 бесполезных сессий)

### С reactive replanning

- Задача "Prisma client": 2 retry x $0.50 = **$1.00** (blocker detected after 2)
- Зависимые: **$0.00** (cascade skip)
- **Итого: $1.00** ($9.00 экономии = 90%)

---

## 10. Поэтапная реализация

### Phase 1: Blocker Detection (MVP)

**Stories:**
1. `ClassifyFailure()` — regex matching на LEARNINGS diff
2. `BlockerFile` read/write — persistence
3. Интеграция в `runner.execute()` после stuck detection
4. Config fields: `blocker_detection`, `blocker_min_retries`
5. Terminal summary в конце run

**Scope:** только `ralph run`, без cascade, без interleaved

### Phase 2: Cascade Skip

**Stories:**
1. Entity extraction из blocker entries
2. `filterBlockedEpics()` — проверка task descriptions
3. Cascade skip в `runner.execute()` (task-level)
4. Config: `blocker_cascade`

### Phase 3: Interleaved Integration

**Stories:**
1. Cascade skip на уровне wave в `runInterleaved()`
2. Blocker summary после всех волн
3. `--replan` CLI flag (placeholder для будущей команды)

### Phase 4: Advanced (future)

- Подсказка "как исправить" на основе LEARNINGS (без auto-fix)
- Метрика "процент планов с блокерами" для обратной связи quality of plans
- Интеграция с knowledge bridge — записать blocker в `.ralph/rules/` для будущих планов

---

## 11. Ограничения и риски

### 11.1 False positives

Regex-паттерны могут ложно сработать:
- "API changed" в комментарии про planned change -> false blocker
- **Митигация:** высокий порог (min 2 retries), entity correlation обязательна

### 11.2 False negatives

Некоторые блокеры не попадут в паттерны:
- Claude не написал в LEARNINGS (маловероятно — resume extraction пишет всегда)
- Новый тип блокера без ключевых слов
- **Митигация:** расширяемый список паттернов, логирование для анализа

### 11.3 Entity matching granularity

"prisma" как entity может быть слишком broad:
- Задача "Update Prisma schema" — не зависит от client API
- **Митигация:** начать с conservative matching, расширять по мере обкатки

### 11.4 No auto-fix

Механизм **обнаруживает** проблему и **останавливает** потерю денег, но не **решает** её.
Решение остаётся за человеком: обновить документацию, изменить архитектуру, перегенерировать план.

---

## 12. Связь с существующими механизмами

```
                    ┌──────────────┐
                    │   execute    │
                    │   session    │
                    └──────┬───────┘
                           │
                    ┌──────▼───────┐
                    │  no commit?  │
                    └──────┬───────┘
                           │ yes
                    ┌──────▼───────────────┐
                    │  ResumeExtraction()  │  <-- пишет LEARNINGS
                    └──────┬───────────────┘
                           │
                    ┌──────▼───────────────┐
                    │  consecutiveNoCommit  │
                    │  >= StuckThreshold?   │
                    └──────┬───────────────┘
                           │ yes
                    ┌──────▼───────────────┐
                    │  InjectFeedback()    │  <-- существующий (сохраняется)
                    └──────┬───────────────┘
                           │
                    ┌──────▼───────────────┐
                    │  ClassifyFailure()   │  <-- НОВЫЙ (после InjectFeedback)
                    │                      │
                    │  blocker? ──yes──>  SkipTask + WriteBlocker
                    │     │                │
                    │    no                │
                    │     │                │
                    │  continue retry      │
                    └──────────────────────┘
```

Порядок важен:
1. ResumeExtraction записывает в LEARNINGS — без этого нечего анализировать
2. InjectFeedback даёт Claude шанс на следующем retry (если transient)
3. ClassifyFailure анализирует LEARNINGS diff — принимает решение blocker/transient
4. Если transient — retry продолжается как обычно
5. Если blocker — SkipTask + запись для cascade

---

## 13. Open Questions

1. **Порог blocker_min_retries: 2 или 3?**
   2 = быстрее обнаружение, больше false positives.
   3 = меньше ошибок, но ещё один retry ($0.50).
   Предлагается: 2 (default), настраиваемый через config.

2. **Cascade scope: task-level или epic-level?**
   Task-level: точнее, но сложнее (нужно парсить зависимости между задачами).
   Epic-level: грубее, но проще (в interleaved — DAG уже есть).
   Предлагается: epic-level для interleaved, task-level entity-match для standalone run.

3. **Нужен ли `ralph plan --replan`?**
   Полезен, но можно начать с ручного `ralph plan` после исправления docs.
   Предлагается: Phase 4, не блокирует MVP.

4. **Как обрабатывать blocker при выключенном resume extraction?**
   Без ResumeExtraction LEARNINGS не обновляется при failure -> ClassifyFailure
   не имеет данных. Предлагается: ClassifyFailure возвращает "transient" если
   LEARNINGS не изменился (no new data = no evidence of blocker).
