# Dynamic Chunk Size — проектный документ

## Проблема

Ralph оркестрирует Claude Code сессии с конфигурируемым `max_turns` (по умолчанию 15).
После review с N findings нужно решить, сколько findings передать в execute fix-сессию.

Сейчас `findings_chunk_size` — фиксированное значение из конфига (default: 0 = выключено).
Когда включено, делит findings на порции одинакового размера через `ChunkFindings()`.

Проблемы фиксированного chunk_size:

1. **Не учитывает max_turns.** При max_turns=10 chunk=2 — впритык.
   При max_turns=20 chunk=2 — слишком консервативно, теряем эффективность.
2. **Не учитывает сложность findings.** "Добавь строку" = 1 ход. "Перепиши функцию + тест" = 4 хода.
3. **Не адаптируется к реальности.** Если executor не справился — нет обратной связи.

### Бюджет ходов в execute fix-сессии

Типичная структура расходов внутри execute fix-сессии:

| Действие | Ходы |
|----------|------|
| Чтение задачи + review-findings.md | 1 |
| Fix одного finding (простой: добавить/удалить строку) | 1 |
| Fix одного finding (сложный: рефакторинг + тест) | 3-4 |
| Запуск тестов | 1 |
| Повторный fix если тесты упали | 1-2 |
| git add + git commit | 1 |
| **Overhead (чтение + тесты + commit)** | **3-4** |

Формула: `доступные_ходы = max_turns - overhead`, где overhead ~= 4.

---

## Вариант A: Формула от max_turns (простой)

### Алгоритм

```
chunk = max(1, (max_turns - overhead) / cost_per_finding)

overhead = 4          // чтение задачи + тесты + commit
cost_per_finding = 3  // средняя стоимость одного fix
```

Конкретная формула:

```go
func DynamicChunkSize(maxTurns int) int {
    const overhead = 4
    const costPerFinding = 3
    chunk := (maxTurns - overhead) / costPerFinding
    if chunk < 1 {
        return 1
    }
    return chunk
}
```

### Таблица значений

| max_turns | chunk | Логика |
|-----------|-------|--------|
| 5 | 1 | (5-4)/3 = 0 → clamp to 1 |
| 10 | 2 | (10-4)/3 = 2 |
| 15 | 3 | (15-4)/3 = 3 |
| 20 | 5 | (20-4)/3 = 5 |
| 25 | 7 | (25-4)/3 = 7 |
| 30 | 8 | (30-4)/3 = 8 |

### Плюсы

- Тривиальная реализация (~10 строк, чистая функция)
- Не требует runtime-состояния
- Автоматически подстраивается при изменении max_turns в конфиге
- Легко тестировать (table-driven, детерминистично)
- Не требует изменения структуры runner loop — просто заменить
  `r.Cfg.FindingsChunkSize` на вызов `DynamicChunkSize(r.Cfg.MaxTurns)`

### Минусы

- Не учитывает сложность конкретных findings (все treated одинаково)
- Константы overhead=4 и cost=3 — эмпирические, могут не подойти
  для всех проектов
- Не адаптируется к реальным результатам execute сессий

### Сложность реализации

Минимальная. 1 новая функция + замена одного вызова в runner.go.

---

## Вариант B: Weighted по severity (средний)

### Алгоритм

Каждому severity присваивается "вес" — ожидаемое число ходов на fix.
Набираем findings в chunk пока сумма весов не превысит бюджет.

```go
var severityWeight = map[SeverityLevel]int{
    SeverityLow:      1,  // "добавь строку", "удали unused import"
    SeverityMedium:   2,  // "переименуй переменную", "добавь проверку"
    SeverityHigh:     3,  // "перепиши функцию", "добавь тест"
    SeverityCritical: 4,  // "рефакторинг модуля", "исправь архитектуру"
}

func WeightedChunkSize(findings []ReviewFinding, maxTurns int) int {
    const overhead = 4
    budget := maxTurns - overhead
    if budget < 1 {
        return 1
    }

    totalWeight := 0
    count := 0
    for _, f := range findings {
        w := severityWeight[ParseSeverity(f.Severity)]
        if totalWeight + w > budget {
            break
        }
        totalWeight += w
        count++
    }
    if count < 1 {
        return 1
    }
    return count
}
```

### Примеры

**max_turns=15, budget=11:**

| Findings | Веса | В chunk |
|----------|------|---------|
| 3× LOW, 2× MEDIUM | 1+1+1+2+2=7 | все 5 (7 ≤ 11) |
| 2× HIGH, 1× LOW | 3+3+1=7 | все 3 (7 ≤ 11) |
| 1× CRITICAL, 2× HIGH | 4+3+3=10 | все 3 (10 ≤ 11) |
| 3× CRITICAL | 4+4+4=12 | 2 (8 ≤ 11, 12 > 11) |
| 1× CRITICAL, 1× HIGH, 2× MEDIUM, 1× LOW | 4+3+2+2+1=12 | 4 (11 ≤ 11, 12 > 11) |

**max_turns=10, budget=6:**

| Findings | Веса | В chunk |
|----------|------|---------|
| 3× LOW | 1+1+1=3 | все 3 |
| 2× MEDIUM | 2+2=4 | оба |
| 2× HIGH | 3+3=6 | оба (ровно в бюджет) |
| 1× CRITICAL, 1× HIGH | 4+3=7 | 1 (только CRITICAL) |

### Плюсы

- Учитывает сложность findings через severity как прокси
- Severity уже есть в ReviewFinding — не нужен дополнительный парсинг
- Гибко масштабируется: при max_turns=10 берёт 1 CRITICAL,
  при max_turns=20 берёт 4 CRITICAL
- Findings уже отсортированы по severity (TruncateFindings сортирует
  descending) — первые в chunk = самые важные

### Минусы

- Severity — грубый прокси сложности: HIGH finding может быть
  "переименуй переменную" (1 ход), а LOW — "добавь 5 тестов" (5 ходов)
- Веса — эмпирические константы, требуют калибровки
- Порядок findings влияет на chunk: `[CRITICAL, LOW, LOW]` и
  `[LOW, LOW, CRITICAL]` дадут разные chunk при тесном бюджете
  (впрочем, TruncateFindings гарантирует сортировку)
- Сложнее тестировать чем Вариант A (нужны findings с разными severity)

### Сложность реализации

Средняя. 1 новая функция + маппинг весов + замена вызова в runner.go.
Изменение сигнатуры: `ChunkFindings` сейчас принимает `int chunkSize`,
нужно будет либо:
- (a) вычислить `dynamicChunk` и передать как `chunkSize` (проще)
- (b) передать findings + maxTurns напрямую (чище, но ломает сигнатуру)

Рекомендация: вариант (a) — вычислить chunk count снаружи, а ChunkFindings
оставить как есть (принцип единственной ответственности).

---

## Вариант C: Адаптивный с обратной связью (сложный)

### Алгоритм

Начинаем с chunk, вычисленного по формуле (Вариант A или B).
После каждого execute цикла корректируем:

- Если executor закоммитил и уложился → следующий chunk +1
  (executor справляется, можно дать больше)
- Если executor НЕ закоммитил (no_commit retry) → следующий chunk -1
  (executor не успевает)
- Если execute сессия truncated (error_max_turns) → chunk = max(1, chunk/2)
  (сильно не хватило ходов)

```go
type AdaptiveChunker struct {
    baseChunk   int  // начальный chunk (от Варианта A)
    currentDelta int  // корректировка: +N или -N
    minChunk    int  // нижняя граница (1)
    maxChunk    int  // верхняя граница (из формулы)
}

func (ac *AdaptiveChunker) NextChunk() int {
    chunk := ac.baseChunk + ac.currentDelta
    if chunk < ac.minChunk {
        return ac.minChunk
    }
    if chunk > ac.maxChunk {
        return ac.maxChunk
    }
    return chunk
}

func (ac *AdaptiveChunker) RecordOutcome(committed bool, truncated bool) {
    if truncated {
        ac.currentDelta = max(-ac.baseChunk+1, ac.currentDelta - ac.baseChunk/2)
        return
    }
    if committed {
        ac.currentDelta++
    } else {
        ac.currentDelta--
    }
}
```

### Сценарий работы

max_turns=15, baseChunk=3 (из Варианта A):

1. Review: 7 findings → chunk=3 → execute → commit → OK → delta=+1
2. Review: 4 findings → chunk=4 → execute → no_commit → delta=0
3. Review: 4 findings → chunk=3 → execute → commit → OK → delta=+1
4. Review: 3 findings → chunk=3 (оставшиеся) → execute → commit

### Плюсы

- Самонастройка: адаптируется к реальной сложности проекта
- Учитывает факторы, которые невозможно предсказать заранее
  (размер файлов, сложность тестов, скорость git commit)
- Начинает с разумного значения (не требует warmup)
- Прогресс: при truncated быстро снижает chunk, при успехах — повышает

### Минусы

- **Сложность:** Новый stateful объект в runner loop. Нужно:
  - Инициализировать перед task loop
  - Передавать outcome после каждого execute
  - Обрабатывать edge cases (первый цикл, reset между задачами)
- **Шум:** delta может "дрожать" на задачах со смешанной сложностью
  (+1 -1 +1 -1). Нужен демпфер или скользящее среднее
- **Несколько задач:** delta накапливается между задачами.
  Если задача 1 простая (delta=+3) → задача 2 сложная → первый chunk
  завышен. Нужно сбрасывать delta между задачами или использовать EMA
- **Тестируемость:** нужны integration-тесты с последовательностью
  execute циклов разного исхода. Сложнее, чем stateless функции
- **Отладка:** "почему chunk=1?" — нужно смотреть историю delta

### Сложность реализации

Высокая. Новый тип + интеграция в runner loop + сброс между задачами +
тесты edge cases (truncated на первом цикле, осцилляция delta).

---

## Сравнительная таблица

| Критерий | A: Формула | B: Weighted | C: Адаптивный |
|----------|-----------|-------------|---------------|
| Сложность реализации | Минимальная | Средняя | Высокая |
| Учёт max_turns | Да | Да | Да |
| Учёт сложности findings | Нет | Через severity | Через реальный outcome |
| Runtime state | Нет | Нет | Да (stateful) |
| Тестируемость | Тривиальная | Средняя | Сложная |
| Риск регрессий | Минимальный | Низкий | Средний |
| Точность оценки | Грубая | Средняя | Высокая (после warmup) |
| Новые строки кода | ~15 | ~30 | ~80+ |

---

## Рекомендация

### Реализовать: Вариант A + элементы B (гибрид A/B)

Логика:

1. **Вариант A** — обязательный минимум. Chunk зависит от max_turns —
   это устраняет главную проблему (фиксированный chunk не учитывает
   конфигурацию). Стоимость: 15 строк, нулевой риск.

2. **Элементы Варианта B** — опционально, как второй шаг.
   Использовать severity-weighted подсчёт вместо деления нацело.
   Стоимость: ещё 20 строк.

3. **Вариант C** — отложить. Сложность не оправдана на данном этапе.
   Если наберём данные (через metrics/JSONL), что chunk часто
   "промахивается" — тогда адаптивный алгоритм станет обоснован.

### Конкретный план реализации (гибрид A/B)

```go
// runner/progressive.go

// severityWeight maps finding severity to estimated turns needed for fix.
var severityWeight = map[SeverityLevel]int{
    SeverityLow:      1,
    SeverityMedium:   2,
    SeverityHigh:     3,
    SeverityCritical: 4,
}

// executeOverhead is the estimated turns consumed by non-fix actions
// in an execute session: reading task, running tests, committing.
const executeOverhead = 4

// DynamicChunkSize returns how many findings to include in a single
// execute fix chunk, based on available turns and finding severity.
//
// When findings is nil/empty or maxTurns <= overhead, returns 1.
// When cfg.FindingsChunkSize > 0, uses it as hard override (backwards compat).
func DynamicChunkSize(findings []ReviewFinding, maxTurns, cfgChunkSize int) int {
    // Explicit config override: backwards compatibility with findings_chunk_size.
    if cfgChunkSize > 0 {
        return cfgChunkSize
    }

    budget := maxTurns - executeOverhead
    if budget < 1 {
        return 1
    }

    // Weighted: pack findings until budget is exhausted.
    totalWeight := 0
    count := 0
    for _, f := range findings {
        w := severityWeight[ParseSeverity(f.Severity)]
        if w == 0 {
            w = 2 // fallback for unknown severity
        }
        if totalWeight+w > budget {
            break
        }
        totalWeight += w
        count++
    }
    if count < 1 {
        return 1
    }
    return count
}
```

### Точка интеграции в runner.go

Строка ~1615 (текущий код):

```go
chunked := ChunkFindings(rr.Findings, r.Cfg.FindingsChunkSize)
```

Заменить на:

```go
dynamicChunk := DynamicChunkSize(rr.Findings, r.Cfg.MaxTurns, r.Cfg.FindingsChunkSize)
chunked := ChunkFindings(rr.Findings, dynamicChunk)
```

### Изменения в конфиге

Никаких. `findings_chunk_size: 0` (default) теперь означает
"динамический расчёт". `findings_chunk_size: N` (N >= 2) означает
"принудительный фиксированный размер" (backward compat).

### Тесты

```
TestDynamicChunkSize_MaxTurns5   — returns 1 (бюджет=1)
TestDynamicChunkSize_MaxTurns10  — 3 LOW = 3, 2 HIGH = 2
TestDynamicChunkSize_MaxTurns15  — 5 LOW = 5, 3 CRITICAL = 2
TestDynamicChunkSize_MaxTurns20  — все severity, проверить пропорции
TestDynamicChunkSize_ExplicitOverride — cfgChunkSize=3 → всегда 3
TestDynamicChunkSize_EmptyFindings — returns 1
TestDynamicChunkSize_UnknownSeverity — fallback weight=2
```

---

## Метрика успеха

После внедрения отслеживать через JSONL/metrics:
- **commit rate per execute** — должен вырасти (executor чаще успевает)
- **truncated rate** — должен снизиться (меньше error_max_turns)
- **total findings per run** — не должен измениться (общее качество)
- **cycles per task** — может вырасти (больше мелких chunks),
  но total time/cost должны снизиться

Если commit rate не растёт — калибровать overhead и severity weights.
Если растёт cycles per task без снижения cost — увеличить weights (дать больше per chunk).
