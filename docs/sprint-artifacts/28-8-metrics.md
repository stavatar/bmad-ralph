# Story 28.8: Метрики observability — 6 полей `RunMetrics` + 3 Record-метода

Status: done

## Story

Как ralph-оператор и BI/observability owner,
я хочу видеть в `RunMetrics` 6 новых полей счётчиков (`FormatterCallsTotal`, `FormatterConsecutiveMax`, `ReviewMalformedRetriesTotal`, `ReviewSessionFailedTotal`, `ReviewFormatBrokenHalts`, `FilterToZeroEscalations`) и 3 новых Record-метода в `MetricsCollector` (`RecordFormatterCall`, `RecordReviewMalformedRetry`, `RecordFilterToZeroEscalation`),
чтобы Stories 28.3, 28.4, 28.5 могли вести наблюдаемость C-2 fix flow и в проде на устойчивых прогонах сработать триггер «`TasksCompleted >= 10 && FormatterCallsTotal/TasksCompleted > 0.5` → миграция Hydra-хеша на нормализованный текст».

## Acceptance Criteria

**AC-1:** В `runner.RunMetrics` (runner/metrics.go:98-118) добавлены 6 новых полей в указанном порядке (после существующего `MaxContextFillPct`):
```go
FormatterCallsTotal         int `json:"formatter_calls_total"`
FormatterConsecutiveMax     int `json:"formatter_consecutive_max"`
ReviewMalformedRetriesTotal int `json:"review_malformed_retries_total"`
ReviewSessionFailedTotal    int `json:"review_session_failed_total"`
ReviewFormatBrokenHalts     int `json:"review_format_broken_halts"`
FilterToZeroEscalations     int `json:"filter_to_zero_escalations"`
```
JSON-теги в snake_case (соответствуют существующему стилю — `tasks_completed`, `tasks_failed` etc.).

**AC-2:** Поле `FormatterConsecutiveMax` имеет doc-comment, объясняющий что метрика at default `FormatterCallLimit=1` всегда `<=1` и становится содержательной только при `FormatterCallLimit>=2`. Точная формулировка из design v2.13:
```go
// FormatterConsecutiveMax tracks the maximum consecutive formatter calls on a
// single task. At default FormatterCallLimit=1 this metric is always <=1
// (ceiling). Becomes meaningful only when FormatterCallLimit>=2 (e.g., for
// experiments with raised limit). Kept for forward-compatibility per design v2.13.
```

**AC-3:** В `taskAccumulator` (runner/metrics.go:121-140) добавлены 4 новых поля для per-task аккумуляции (необходимы для корректного вклада per-task в run-level через `FinishTask` aggregation, а также для соблюдения naming convention v2.25):
```go
formatterCallsForTask         int
formatterConsecutiveCount     int   // running counter for current task; FormatterConsecutiveMax = max over tasks
malformedRetryCount           int
filterToZeroEscalationsForTask int
// reviewSessionFailedCount уже существует в Story 28.4 в Execute loop как локальная переменная — здесь НЕ дублируется
```
Поля размещены в конце struct после `maxContextFillPct`. `reviewSessionFailedCount` остаётся local в Execute loop (не в taskAccumulator), потому что является control-flow счётчиком halt'а, а не observability-метрикой (см. design v2.25 «naming convention table»).

**AC-4:** Новый метод `RecordFormatterCall(success bool)` на `*MetricsCollector`:
- Nil receiver safe (`if mc == nil || mc.current == nil { return }`)
- Инкрементирует `mc.current.formatterCallsForTask++`
- Инкрементирует `mc.current.formatterConsecutiveCount++`
- Параметр `success` зарезервирован для будущего разделения метрики «успешных» vs «CANNOT_TRANSLATE» вызовов; в этой story он принимается, но **в RunMetrics не отдельно учитывается** (run-level FormatterCallsTotal суммирует все вызовы независимо от success). Doc-comment явно фиксирует: `success` будет дифференцироваться в дальнейшей story при расширении observability — сейчас принимаем для callsite-стабильности.

**AC-5:** Новый метод `RecordReviewMalformedRetry()` на `*MetricsCollector`:
- Nil receiver safe
- Инкрементирует `mc.current.malformedRetryCount++`
- Cбрасывает `mc.current.formatterConsecutiveCount = 0` — после malformed-retry серия formatter-вызовов на текущей задаче прерывается, контр сбрасывается до следующего formatter-вызова. Это поведение зафиксировано в design v2.13 «макс серия на одной задаче».

**AC-6:** Новый метод `RecordFilterToZeroEscalation()` на `*MetricsCollector`:
- Nil receiver safe
- Инкрементирует `mc.current.filterToZeroEscalationsForTask++`

**AC-7:** Метод `Finish()` (runner/metrics.go:280-325) расширен агрегацией 6 новых run-level метрик из task-list:
- `FormatterCallsTotal = sum(formatterCallsForTask по всем задачам)` — берётся через TaskMetrics или через mc.current per-task before append. Реализационная деталь: добавить эти поля в `TaskMetrics` (см. AC-9) и суммировать в `Finish()` цикле (где уже считаются `completed/failed/skipped`).
- `FormatterConsecutiveMax = max(formatterConsecutiveCountAtFinishTime по всем задачам)` — берётся аналогично через TaskMetrics.
- `ReviewMalformedRetriesTotal = sum(malformedRetryCount по всем задачам)`
- `FilterToZeroEscalations = sum(filterToZeroEscalationsForTask по всем задачам)`
- `ReviewSessionFailedTotal` и `ReviewFormatBrokenHalts` — НЕ агрегируются из per-task аккумулятора (потому что счётчики живут в Execute loop, не в taskAccumulator, см. AC-3). Story 28.4 при halt'е вызывает `RecordError("review_session_failed", ...)` или `RecordError("review_format_broken", ...)`. В этой story нужно добавить run-level подсчёт через подсчёт случаев в `mc.tasks[].Errors.Categories`. Реализация: новый цикл (или объединить с существующим) считает в `Finish()` `for _, t := range mc.tasks { ... if t.Errors != nil { for _, cat := range t.Errors.Categories { switch cat { case "review_session_failed": ...; case "review_format_broken": ... } } } }`. Это ZERO-coupling путь: counter растёт через существующий `RecordError`, а agreggation обнаруживает категорию.

**AC-8:** `FinishTask` (runner/metrics.go:234-275) расширен сохранением 4 per-task метрик в TaskMetrics struct (см. AC-9): копирует `mc.current.formatterCallsForTask`, `mc.current.formatterConsecutiveCount`, `mc.current.malformedRetryCount`, `mc.current.filterToZeroEscalationsForTask` в новую TaskMetrics запись.

**AC-9:** В `TaskMetrics` (runner/metrics.go:62-85) добавлены 4 новых поля для per-task storage:
```go
FormatterCallsForTask          int `json:"formatter_calls_for_task,omitempty"`
FormatterConsecutiveCount      int `json:"formatter_consecutive_count,omitempty"`
MalformedRetryCount            int `json:"malformed_retry_count,omitempty"`
FilterToZeroEscalationsForTask int `json:"filter_to_zero_escalations_for_task,omitempty"`
```
JSON-теги — snake_case, с `omitempty` (zero values для большинства задач — не загромождать вывод). Поля размещены в конце TaskMetrics после `MaxContextFillPct`.

**AC-10:** Naming convention из design v2.25 соблюдена строго:
- **per-task** (camelCase, `*ForTask` или `*Count` суффикс): `formatterCallsForTask`, `formatterConsecutiveCount`, `malformedRetryCount`, `filterToZeroEscalationsForTask`. Также `reviewSessionFailedCount` (живёт в Execute loop, не в taskAccumulator).
- **run-level** (PascalCase, `Total`/`Max`/`Halts` суффикс): `FormatterCallsTotal`, `FormatterConsecutiveMax`, `ReviewMalformedRetriesTotal`, `ReviewSessionFailedTotal`, `ReviewFormatBrokenHalts`, `FilterToZeroEscalations` (последняя — без суффикса т.к. естественное множественное число).
- **TaskMetrics fields** (PascalCase, JSON snake_case): `FormatterCallsForTask`, `FormatterConsecutiveCount`, `MalformedRetryCount`, `FilterToZeroEscalationsForTask`. Эти поля выставлены в публичный API (TaskMetrics экспортируется) — соответствуют contract per-task observability.

**AC-11:** В `runner/metrics_test.go` добавлено минимум 5 новых тест-функций:
- `TestMetricsCollector_RecordFormatterCall_Increments` — `RecordFormatterCall(true) ×3` → `mc.current.formatterCallsForTask == 3` после `FinishTask`; `result.Tasks[0].FormatterCallsForTask == 3` и `result.FormatterCallsTotal == 3` после `Finish`.
- `TestMetricsCollector_RecordReviewMalformedRetry_ResetsConsecutive` — `RecordFormatterCall ×2`, `RecordReviewMalformedRetry`, `RecordFormatterCall ×1` → `formatterConsecutiveCount == 1` (счётчик сбросился), `formatterCallsForTask == 3`.
- `TestMetricsCollector_RecordFilterToZeroEscalation_Increments` — `RecordFilterToZeroEscalation ×2` → `filterToZeroEscalationsForTask == 2`, `result.FilterToZeroEscalations == 2`.
- `TestMetricsCollector_NewFields_NilReceiver` — все 3 новых метода вызваны на `nil` `*MetricsCollector` → не паникуют.
- `TestMetricsCollector_Finish_AggregatesC2Metrics_AcrossTasks` — 2 задачи: на task1 `RecordFormatterCall ×2 + RecordFilterToZeroEscalation ×1`, на task2 `RecordFormatterCall ×3 + RecordReviewMalformedRetry ×1`. Ожидание после `Finish()`: `FormatterCallsTotal == 5`, `FormatterConsecutiveMax == 3` (max из 2 и 3), `FilterToZeroEscalations == 1`, `ReviewMalformedRetriesTotal == 1`.
- `TestMetricsCollector_Finish_ReviewSessionFailedTotal_FromErrorCategories` — задача с `RecordError("review_session_failed", "...")` ×2 → `result.ReviewSessionFailedTotal == 2`. Аналогично для `review_format_broken` → `ReviewFormatBrokenHalts`.

**AC-12:** Существующие тесты в `runner/metrics_test.go` НЕ модифицируются — добавление 6 новых полей в `RunMetrics` (с zero values) не должно сломать существующих ассертов на старые поля. Если существующий тест делает strict struct comparison (e.g., `if !reflect.DeepEqual(got, want)`) — он провалится; в этом случае разрешено добавить новые поля в `want` фикстуру с zero values (это не модификация семантики, а maintenance).

**AC-13:** API стабильность: НЕ менять сигнатуры существующих публичных методов `MetricsCollector` (RecordSession, FinishTask, Finish, RecordSerenaSync, RecordRetry, RecordError, RecordLatency, etc.) и существующие поля `RunMetrics`/`TaskMetrics`. Только добавление новых методов и полей. Это правило из CLAUDE.md «config.Config parsed once, passed by pointer, NEVER mutated» работает аналогично для MetricsCollector publuc API.

## Tasks / Subtasks

- [x] Task 1: Расширить `RunMetrics` 6 новыми полями (AC: #1, #2)
  - [x] 1.1 Открыть `runner/metrics.go`, найти `RunMetrics` struct (строки 98-118)
  - [x] 1.2 Вставить 6 полей в указанном порядке после `MaxContextFillPct float64` (строка 117)
  - [x] 1.3 Каждое поле имеет JSON-тег в snake_case
  - [x] 1.4 Перед `FormatterConsecutiveMax` вставить doc-comment по тексту AC-2 (точно)
  - [x] 1.5 Убрать комментарий `// RunMetrics holds accumulated metrics for an entire run.` (строка 87) если он стал мёртвым из-за разрыва с struct — не делать; строка 87 — корректный doc-comment для struct ниже, оставить.

- [x] Task 2: Расширить `TaskMetrics` 4 per-task полями (AC: #9)
  - [x] 2.1 Найти `TaskMetrics` struct (runner/metrics.go:62-85)
  - [x] 2.2 Вставить 4 поля после `MaxContextFillPct float64` (строка 84)
  - [x] 2.3 JSON-теги в snake_case с `omitempty`

- [x] Task 3: Расширить `taskAccumulator` 4 полями (AC: #3)
  - [x] 3.1 Найти `taskAccumulator` struct (runner/metrics.go:121-140)
  - [x] 3.2 Вставить 4 поля в конце struct после `maxContextFillPct float64`

- [x] Task 4: Реализовать `RecordFormatterCall(success bool)` (AC: #4)
  - [x] 4.1 Разместить рядом с другими Record-методами (после `RecordLatency`, runner/metrics.go:483)
  - [x] 4.2 Сигнатура: `func (mc *MetricsCollector) RecordFormatterCall(success bool)`
  - [x] 4.3 Тело:
    ```go
    if mc == nil || mc.current == nil {
        return
    }
    mc.current.formatterCallsForTask++
    mc.current.formatterConsecutiveCount++
    _ = success // reserved for future success/failure differentiation per v2.6
    ```
  - [x] 4.4 Doc-comment объясняет: вызывается из Story 28.5 после formatter-сессии; success=true для блоков, success=false для CANNOT_TRANSLATE; параметр зарезервирован, в текущей реализации не дифференцируется в run-level metrics

- [x] Task 5: Реализовать `RecordReviewMalformedRetry()` (AC: #5)
  - [x] 5.1 Разместить после `RecordFormatterCall`
  - [x] 5.2 Тело:
    ```go
    if mc == nil || mc.current == nil {
        return
    }
    mc.current.malformedRetryCount++
    mc.current.formatterConsecutiveCount = 0 // reset consecutive on retry per v2.13
    ```
  - [x] 5.3 Doc-comment объясняет логику reset: «consecutive» означает «без перерыва», malformed retry — точка перерыва

- [x] Task 6: Реализовать `RecordFilterToZeroEscalation()` (AC: #6)
  - [x] 6.1 Разместить после `RecordReviewMalformedRetry`
  - [x] 6.2 Тело:
    ```go
    if mc == nil || mc.current == nil {
        return
    }
    mc.current.filterToZeroEscalationsForTask++
    ```

- [x] Task 7: Расширить `FinishTask` сохранением per-task метрик (AC: #8)
  - [x] 7.1 Найти `FinishTask` (runner/metrics.go:234-275)
  - [x] 7.2 В формирование `TaskMetrics` (строки 239-262) добавить 4 новых поля:
    ```go
    FormatterCallsForTask:          mc.current.formatterCallsForTask,
    FormatterConsecutiveCount:      mc.current.formatterConsecutiveCount,
    MalformedRetryCount:            mc.current.malformedRetryCount,
    FilterToZeroEscalationsForTask: mc.current.filterToZeroEscalationsForTask,
    ```

- [x] Task 8: Расширить `Finish()` агрегацией 6 run-level метрик (AC: #7)
  - [x] 8.1 Найти `Finish()` (runner/metrics.go:280-325)
  - [x] 8.2 В существующем цикле `for _, t := range mc.tasks {...}` (строки 289-302) добавить 4 локальных аккумулятора:
    ```go
    var formatterCallsTotal, reviewMalformedRetriesTotal, filterToZeroEscalations int
    var formatterConsecutiveMax int
    var reviewSessionFailedTotal, reviewFormatBrokenHalts int
    ```
  - [x] 8.3 В теле цикла суммировать:
    ```go
    formatterCallsTotal += t.FormatterCallsForTask
    reviewMalformedRetriesTotal += t.MalformedRetryCount
    filterToZeroEscalations += t.FilterToZeroEscalationsForTask
    if t.FormatterConsecutiveCount > formatterConsecutiveMax {
        formatterConsecutiveMax = t.FormatterConsecutiveCount
    }
    if t.Errors != nil {
        for _, cat := range t.Errors.Categories {
            switch cat {
            case "review_session_failed":
                reviewSessionFailedTotal++
            case "review_format_broken":
                reviewFormatBrokenHalts++
            }
        }
    }
    ```
  - [x] 8.4 В возврате `RunMetrics{...}` (строки 304-324) добавить 6 новых полей с агрегированными значениями

- [x] Task 9: Тесты для 3 новых Record-методов и Finish агрегации (AC: #11)
  - [x] 9.1 Открыть `runner/metrics_test.go`, разместить новые тесты после существующих `RecordXxx` тестов
  - [x] 9.2 Реализовать 6 тестов из AC-11 списка
  - [x] 9.3 Каждый тест следует паттерну: `mc := NewMetricsCollector(...); mc.StartTask(...); mc.RecordXxx(...); mc.FinishTask(...); result := mc.Finish(); assert(...)`
  - [x] 9.4 Использовать `t.Errorf` (НЕ `t.Logf`) для несовпадений
  - [x] 9.5 Использовать count-assertions: `if result.FormatterCallsTotal != 3 { t.Errorf(...) }` (точное равенство, не `>=`)
  - [x] 9.6 Для `TestMetricsCollector_NewFields_NilReceiver`: `var mc *MetricsCollector = nil; mc.RecordFormatterCall(true); mc.RecordReviewMalformedRetry(); mc.RecordFilterToZeroEscalation()` — все 3 не паникуют (assert через `defer recover()` или просто отсутствие паники)

- [x] Task 10: Verify build + suite green
  - [x] 10.1 `go build ./...` — компиляция всего проекта
  - [x] 10.2 `go test ./runner/... -run "TestMetrics"` — все metrics-тесты зелёные (с новыми)
  - [x] 10.3 `go test ./runner/...` — полный пакет runner зелёный (никакой существующий тест не сломан)
  - [x] 10.4 `go vet ./...`

## Dev Notes

### Архитектурный контекст

**Цель story — фундамент для 28.3 и 28.5.** Эта story предоставляет:
- 3 публичных Record-метода (вызываются из 28.4 / 28.5 / 28.3 при наступлении события)
- 6 run-level полей в RunMetrics (читаются BI/observability — JSONL → дашборды)
- 4 per-task поля в TaskMetrics (для трассировки конкретной проблемной задачи в JSONL дампе)

**Без зависимостей.** Может выполняться параллельно с 28.2 и 28.7.

**Зачем 4 поля в taskAccumulator + 4 поля в TaskMetrics + 6 полей в RunMetrics.** Архитектура metrics — два уровня:
1. `taskAccumulator` (приватный, mutable, in-memory) — пока задача в работе.
2. `TaskMetrics` (публичный, immutable после FinishTask) — снапшот задачи в `mc.tasks[]`.
3. `RunMetrics` (публичный, immutable после Finish) — run-level агрегация.

Каждый уровень имеет свою copy/aggregate-семантику. taskAccumulator → TaskMetrics через `FinishTask`; TaskMetrics → RunMetrics через `Finish` цикл. Этот pattern уже работает для `Sessions`, `CostUSD` и т.д. — мы соблюдаем тот же контракт.

**Почему `reviewSessionFailedCount` НЕ в taskAccumulator.** Этот счётчик в дизайне (v2.20, v2.25) живёт в Execute loop как локальная переменная — он управляет халт-логикой (`if reviewSessionFailedCount >= cfg.ReviewSessionFailedRetryLimit: halt`). Перевести его в taskAccumulator означало бы потерять локальный контроль за halt — Execute loop читал бы значение через `mc.CurrentTaskCost`-подобный геттер, что усложнит код без выигрыша. Run-level `ReviewSessionFailedTotal` агрегируется через существующий механизм `RecordError("review_session_failed", ...)` + подсчёт в `Finish()` (см. AC-7).

То же относится к `ReviewFormatBrokenHalts` — агрегируется через категорию `"review_format_broken"`.

Это design decision из v2.25 (naming convention table). В этой story мы его исполняем.

**`FormatterConsecutiveMax` — почему сохраняется при `FormatterCallLimit=1`.** Дизайн v2.13 явно объяснил: метрика становится содержательной только при `FormatterCallLimit>=2`. При default `=1` она всегда `<=1`. Однако оставляется для forward-compatibility — если в будущем эксперимент поднимет лимит, метрика сразу даст signal без миграции данных. Doc-comment из AC-2 фиксирует это для будущих читателей.

**Сброс `formatterConsecutiveCount` при malformed retry.** Logic из v2.13: «consecutive» — без перерыва. Цепочка `formatter → malformed → formatter → ...` без review между — это «серия». Если между ними был malformed retry (новый review-цикл) — серия прервалась. Поэтому `RecordReviewMalformedRetry` сбрасывает `formatterConsecutiveCount = 0`.

**Параметр `success bool` в `RecordFormatterCall`.** Дизайн v2.6 принимает параметр для будущего расширения — различение «valid blocks» vs «CANNOT_TRANSLATE». В этой story параметр **принимается, но не дифференцируется** — run-level `FormatterCallsTotal` суммирует все вызовы. Story 28.5 будет вызывать с `true` или `false` в зависимости от результата ре-парса. Будущая story может ввести `FormatterCallsSuccess`/`FormatterCallsFailed` отдельно. Антипаттерн: НЕ удалять параметр сейчас — это ломает callsite-стабильность.

**Триггер миграции на нормализованный Hydra-хеш** (informative, не имплементируется в этой story). Из design v2.13 + v2.21:
> `TasksCompleted >= 10 && FormatterCallsTotal/TasksCompleted > 0.5 → consider migration of hallucinationHash to normalized text`

Это — критерий для **человеческого решения** в отдельной story после накопления данных в проде, не runtime-проверка. Мета-info для оператора, читающего JSONL отчёт.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/metrics.go` | MODIFY | +6 полей в RunMetrics, +4 в TaskMetrics, +4 в taskAccumulator, +3 метода (RecordFormatterCall, RecordReviewMalformedRetry, RecordFilterToZeroEscalation), +агрегация в FinishTask и Finish |
| `runner/metrics_test.go` | MODIFY | +6 новых тест-функций (см. AC-11) |

### Project Structure Notes

- `runner/metrics.go` остаётся в пакете `runner` (никаких новых файлов).
- Никаких новых импортов — все используется stdlib.
- Никаких изменений сигнатур существующих методов — backward-compatible расширение API.
- JSON Marshal не сломается — добавление новых полей с zero values безопасно.
- `omitempty` на новых TaskMetrics полях — выводы JSONL остаются компактными для большинства задач.

### Critical Patterns

**Nil-receiver safety для всех новых методов.** Существующие `RecordSerenaSync` (runner/metrics.go:332-357), `RecordAgentFinding` (380-408) уже имеют этот pattern — вызываются на nil-receiver и не паникуют. Mы следуем тому же контракту: 3 новых Record-метода защищены `if mc == nil || mc.current == nil { return }`.

**Никаких `RecordError` callsites в этой story.** Категории `"review_session_failed"` и `"review_format_broken"` будут переданы в `RecordError` из Stories 28.4 (halt path). В этой story только агрегация на стороне `Finish()` — мы готовы их получать. Story 28.4 пишет, эта story читает.

**Явная category-string convention.** Категории `"review_session_failed"` и `"review_format_broken"` — точные строки. В Story 28.4 они должны быть переданы **дословно** в `RecordError(category, ...)`. Anti-pattern: использовать `"reviewSessionFailed"` или `"review-session-failed"` — обнаружится только в integration-тестах. Чтобы предотвратить — Story 28.4 должна явно ссылаться на эти строки в коде через `// see runner/metrics.go:Finish — category match`.

Альтернативно (выбираем): в `runner/metrics.go` добавить пакетные константы:
```go
const (
    ErrorCategoryReviewSessionFailed = "review_session_failed"
    ErrorCategoryReviewFormatBroken  = "review_format_broken"
)
```
**НЕ ДЕЛАЕМ это в этой story** — premature, экспортируется только через документацию. В Story 28.4 если developer заметит, что callsite пишется руками — добавит константу. На текущем этапе AC-7 явно фиксирует строки в комментарии метода `Finish` (или в коде switch).

**TaskMetrics struct — обратная совместимость.** Существующие потребители (внешний JSONL-парсер, BI-дашборды) НЕ должны падать на новых полях. JSON-стандарт корректно игнорирует unknown fields в обратном направлении. Зачем `omitempty`: для большинства задач (без C-2 fix событий) поля будут zero — `omitempty` исключает их из JSON для компактности.

**Тесты не используют моки.** Все тесты — pure unit на `MetricsCollector` (no testutil mocks, no t.TempDir). Проверка: state of mc после серии вызовов. Это паттерн существующих metrics-тестов.

**Не разделять `FormatterCallsSuccess` / `FormatterCallsFailed` сейчас.** Задизайнено в v2.6 как «расширение позже». В этой story делаем минимальный API. Если в проде окажется, что разделение нужно — отдельная story.

**Naming convention v2.25 — заявлена, проверяется в AC-10.** Нарушение: `formatterCallsForTask` (camelCase, OK) vs `FormatterCallsForTask` (PascalCase в публичном TaskMetrics, OK). Нарушение было бы: `FormatterCallsForTask` в taskAccumulator (приватная struct, должна camelCase). Наблюдение: этот pattern уже работает в existing-коде — `mc.current.inputTokens` (camelCase) → `tm.InputTokens` (PascalCase) → `mc.totalInput` (camelCase). Мы следуем.

**Никакого Reset() метода.** Никаких экспортированных методов сброса счётчиков. MetricsCollector живёт ровно один run — после `Finish()` создаётся новый instance. Anti-pattern: `RecordFormatterCall` НЕ должен иметь reset-семантики.

### References

- [Source: docs/epics/epic-28-c2-review-capitulation-fix-stories.md#Story 28.8] — Полные AC и Gherkin сценарии
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.6] — Метрики и Record-методы (Блок A: RecordFormatterCall, RecordReviewMalformedRetry; Блок B: 6 полей RunMetrics)
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.13] — `FormatterConsecutiveMax` doc-comment (always <=1 при limit=1, becomes meaningful when limit>=2)
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.21] — Минимальный порог `TasksCompleted >= 10` для триггера миграции (informative)
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.25] — naming convention table (per-task camelCase / run-level PascalCase)
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.17] — `FilterToZeroEscalations` поле и метод
- [Source: runner/metrics.go:62-85] — Текущий `TaskMetrics` (точка модификации)
- [Source: runner/metrics.go:98-118] — Текущий `RunMetrics` (точка модификации)
- [Source: runner/metrics.go:121-140] — Текущий `taskAccumulator` (точка модификации)
- [Source: runner/metrics.go:234-275] — `FinishTask` (точка расширения per-task copy)
- [Source: runner/metrics.go:280-325] — `Finish` (точка расширения run-level aggregation)
- [Source: runner/metrics.go:332-357, 380-408] — Existing nil-receiver safe pattern (RecordSerenaSync, RecordAgentFinding) — использовать как образец
- [Source: runner/metrics.go:454, 458] — Существующие RecordRetry, RecordError (для понимания category-string convention)
- [Source: .claude/rules/code-quality-patterns.md] — «Metrics lifecycle completeness», «Metrics recording on error paths», «Enum switch completeness» (Stories 7.1, 7.9, 7.10)
- [Source: .claude/rules/test-assertions-base.md] — Count assertions, table-driven tests, exact equality not `>=`

### Prerequisites

Нет (фундамент для 28.3, 28.5; используется также 28.4 через RecordError pattern).

### Downstream impact

- **Story 28.5** вызывает `mc.RecordFormatterCall(success)` после formatter-сессии. `success=true` если ре-парс через `DetermineReviewOutcome` дал severity-блоки; `success=false` если CANNOT_TRANSLATE / снова malformed.
- **Story 28.4** вызывает `mc.RecordReviewMalformedRetry()` перед каждым retry новой review-сессии для типов 2/3. На halt'е вызывает `mc.RecordError("review_session_failed", ...)` (тип 1) или `mc.RecordError("review_format_broken", ...)` (типы 2/3) — категории дословно совпадают с агрегацией в `Finish()` (AC-7).
- **Story 28.3** вызывает `mc.RecordFilterToZeroEscalation()` каждый раз когда filter-to-zero обвязка инкрементирует `filterToZeroEscalationsForTask` (до switch на verdict, см. design v2.17 metatest). На halt'е вызывает `mc.RecordError("filter_to_zero_limit_reached", ...)` — это **другая** категория, не аггрегируемая в этой story (она имеет свой sentinel `ErrFilterToZeroLimitReached`, halt-логику в Execute loop). При необходимости отдельной run-level метрики `FilterToZeroLimitReachedHalts` — добавлять в Story 28.3 при имплементации.

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-sonnet-4-6

### Debug Log References

### Completion Notes List

- 2026-04-26 implement: расширены `TaskMetrics` (4 поля с `omitempty`), `RunMetrics` (6 полей, doc-comment для `FormatterConsecutiveMax` процитирован дословно из v2.13), `taskAccumulator` (4 per-task поля). `reviewSessionFailedCount` сознательно НЕ добавлен в taskAccumulator — он живёт в Execute loop как control-flow halt-counter (v2.25).
- 3 nil-receiver-safe Record-метода добавлены сразу перед `CategorizeError` (рядом с другими `RecordXxx` методами). Каждый метод имеет doc-comment, цитирующий design v2.6/v2.13. Параметр `success bool` в `RecordFormatterCall` принимается с `_ = success` и комментарием — зарезервирован для будущего разделения метрик.
- `FinishTask` копирует 4 per-task поля из `taskAccumulator` в `TaskMetrics`. `Finish()` агрегирует 4 метрики через цикл `for _, t := range mc.tasks` (sum для Total, max для Consecutive); `ReviewSessionFailedTotal`/`ReviewFormatBrokenHalts` подсчитываются по строкам `t.Errors.Categories` (`"review_session_failed"`, `"review_format_broken"`) — категории зафиксированы дословно в комментарии switch-case.
- Существующий API не модифицирован: ни сигнатуры публичных методов, ни существующие поля. Reset-методы не добавлены.
- 7 новых тестов добавлены в `runner/metrics_test.go` под заголовком "Story 28.8: C-2 review-capitulation fix metrics observability":
  - `TestMetricsCollector_RecordFormatterCall_Increments` — 3 вызова → per-task=3, run-level FormatterCallsTotal=3, FormatterConsecutiveMax=3.
  - `TestMetricsCollector_RecordReviewMalformedRetry_ResetsConsecutive` — verify reset логики (2× formatter → malformed → 1× formatter → consecutive=1).
  - `TestMetricsCollector_RecordFilterToZeroEscalation_Increments`.
  - `TestMetricsCollector_NewFields_NilReceiver` — все 3 метода + 4 вызова на `var mc *MetricsCollector` без panic'а.
  - `TestMetricsCollector_Finish_AggregatesC2Metrics_AcrossTasks` — 2 задачи: верифицирует sum/max семантику. NB: FormatterConsecutiveMax=2 (не 3) — task 2 в конце имеет consecutive=0 после malformedRetry reset; max берётся из снапшотов на момент finish.
  - `TestMetricsCollector_Finish_ReviewSessionFailedTotal_FromErrorCategories` — 2× review_session_failed + 2× review_format_broken (распределены между двумя задачами) + unrelated category — корректно подсчитывается.
  - `TestRunMetrics_C2Fields_OmitEmpty` — JSON marshal `TaskMetrics{}` не содержит 4 zero-value omitempty-ключа.
- Verification: `go build ./...` clean, `go vet ./...` clean, targeted test run PASS, `go test ./...` PASS (все 8 пакетов).

### File List

- `runner/metrics.go` — MODIFIED: +4 поля в `TaskMetrics` (omitempty), +6 полей в `RunMetrics` (с doc-comment для `FormatterConsecutiveMax`), +4 поля в `taskAccumulator`, +3 nil-safe Record-метода (`RecordFormatterCall`, `RecordReviewMalformedRetry`, `RecordFilterToZeroEscalation`), агрегация в `FinishTask` и `Finish` (sum/max + category-string switch).
- `runner/metrics_test.go` — MODIFIED: +7 новых тест-функций (см. Completion Notes).

## Code Review (2026-04-26)

**Reviewer:** reviewer (epic-28-c2-fix team)
**Verdict:** **PASS** — ready for done
**Findings:** 0 CRITICAL, 0 HIGH, 0 MEDIUM, 1 LOW (informational, не блокирует)

### Build / vet / tests verification

- `go build ./...` — clean.
- `go vet ./...` — clean.
- `go test ./...` — все 8 пакетов PASS, runner package 9.8s.
- `go fmt ./runner/metrics.go ./runner/metrics_test.go` — clean (no diff).
- 7 новых тестов indiv.: `TestMetricsCollector_RecordFormatterCall_Increments`, `_RecordReviewMalformedRetry_ResetsConsecutive`, `_RecordFilterToZeroEscalation_Increments`, `_NewFields_NilReceiver`, `_Finish_AggregatesC2Metrics_AcrossTasks`, `_Finish_ReviewSessionFailedTotal_FromErrorCategories`, `TestRunMetrics_C2Fields_OmitEmpty` — все PASS.

### AC coverage (все 13 AC реализованы)

| AC | Файл / строка | Статус |
|---|---|---|
| AC-1 | `runner/metrics.go:127-138` (6 RunMetrics fields, JSON snake_case) | реализовано |
| AC-2 | `runner/metrics.go:128-132` (FormatterConsecutiveMax doc-comment, текст дословно совпадает с AC) | реализовано |
| AC-3 | `runner/metrics.go:160-167` (4 taskAccumulator fields + inline-comment про `reviewSessionFailedCount` живёт в Execute loop) | реализовано |
| AC-4 | `runner/metrics.go:550-561` (`RecordFormatterCall(success bool)`, nil-safe, 2 increments, `_ = success` с комментарием) | реализовано |
| AC-5 | `runner/metrics.go:566-574` (`RecordReviewMalformedRetry()`, nil-safe, increment + reset consecutive) | реализовано |
| AC-6 | `runner/metrics.go:577-585` (`RecordFilterToZeroEscalation()`, nil-safe, increment) | реализовано |
| AC-7 | `runner/metrics.go:318-360` (Finish aggregation: 4 sum/max + 2 category-string switch на `"review_session_failed"`/`"review_format_broken"`) | реализовано |
| AC-8 | `runner/metrics.go:288-292` (FinishTask копирует 4 per-task fields в TaskMetrics) | реализовано |
| AC-9 | `runner/metrics.go:86-93` (4 TaskMetrics fields с `omitempty`, JSON snake_case) — verified `TestRunMetrics_C2Fields_OmitEmpty` PASS | реализовано |
| AC-10 | Naming convention v2.25: per-task camelCase (`formatterCallsForTask`, etc.), run-level PascalCase (`FormatterCallsTotal`, etc.), TaskMetrics PascalCase + JSON snake_case | соблюдено |
| AC-11 | `runner/metrics_test.go:1601-1799` 7 новых тестов (AC требовал минимум 5) | реализовано (с запасом) |
| AC-12 | Существующие `TestMetricsCollector_*` НЕ модифицированы (verified diff — новый блок добавлен после `TestMetricsCollector_Finish_ContextAggregation`) | соблюдено |
| AC-13 | API стабильность: только добавление полей и методов, существующие сигнатуры не тронуты | соблюдено |

### Production code claims verification

Все claim'ы developer'а сверены с реальным кодом:
- ✅ **6 RunMetrics + 4 TaskMetrics (omitempty) + 4 taskAccumulator + 3 nil-safe methods** — все присутствуют.
- ✅ **Nil-receiver safety на всех 3 методах.** Каждый начинается с `if mc == nil || mc.current == nil { return }`. Тест `TestMetricsCollector_NewFields_NilReceiver` явно вызывает все 4 события (RecordFormatterCall ×2, RecordReviewMalformedRetry, RecordFilterToZeroEscalation) на `var mc *MetricsCollector` (nil) — PASS, не паникует.
- ✅ **Category-string fixed match** (`"review_session_failed"`, `"review_format_broken"`) — точно совпадает между production switch (`metrics.go:353-356`) и тестовыми `RecordError` callsites (`metrics_test.go:1786-1797`). Doc-comment `metrics.go:348-349` явно фиксирует обязательство Story 28.4 использовать ту же строку.
- ✅ **`success bool` зарезервирован.** `RecordFormatterCall` принимает параметр через `_ = success` с inline-комментарием `// reserved for future success/failure differentiation per v2.6` (предотвращает «unused parameter» drift).
- ✅ **`formatterConsecutiveCount = 0` reset в `RecordReviewMalformedRetry`** (verified `_ResetsConsecutive` тестом: 2 formatter → malformed → 1 formatter → consecutive=1, не 3).
- ✅ **`reviewSessionFailedCount` НЕ в taskAccumulator** — inline-comment `metrics.go:160-161` явно объясняет: control-flow halt counter в Execute loop (v2.25). Подтверждено grep'ом — нет ни одного упоминания этого identifier'а в taskAccumulator/TaskMetrics/RunMetrics.
- ✅ **`reviewSessionFailedTotal` агрегируется через RecordError categories** — design decision из v2.25 реализован корректно: switch-case по `t.Errors.Categories` слайсу, без дублирования счётчика.
- ✅ **Backward compat**: существующий API не модифицирован — ни `RecordSession`, ни `FinishTask`, ни `Finish`, ни `RecordSerenaSync`, ни `RecordError`, ни `RecordLatency` сигнатурно не изменены. Никаких удалений полей.
- ✅ **gofmt-clean**, нет лишних импортов.

### Naming convention check

- ✅ `TestMetricsCollector_RecordFormatterCall_Increments` — `Test<Type>_<Method>_<Scenario>`.
- ✅ `TestMetricsCollector_RecordReviewMalformedRetry_ResetsConsecutive` — точно по конвенции.
- ✅ `TestMetricsCollector_RecordFilterToZeroEscalation_Increments` — точно по конвенции.
- ✅ `TestMetricsCollector_NewFields_NilReceiver` — `Test<Type>_<AspectGroup>_<Scenario>`.
- ✅ `TestMetricsCollector_Finish_AggregatesC2Metrics_AcrossTasks` — описательно, читается ясно.
- ✅ `TestMetricsCollector_Finish_ReviewSessionFailedTotal_FromErrorCategories` — описательно.
- ✅ `TestRunMetrics_C2Fields_OmitEmpty` — `Test<Type>_<Aspect>_<Scenario>`.

### LOW findings (informational, не блокируют merge)

**LOW-1** — Category-strings (`"review_session_failed"`, `"review_format_broken"`) дублируются в production switch (`metrics.go:353-356`) и тестовых `RecordError` вызовах (`metrics_test.go:1786, 1788, 1790, 1797`). Story-spec явно отказывается выносить в const ("Critical Patterns" line 264: «НЕ ДЕЛАЕМ это в этой story — premature»). Doc-comment `metrics.go:348-349` явно фиксирует обязательство Story 28.4 использовать те же литералы — это compensating control. Future Story 28.4 при добавлении 1+ callsite в production может вынести в `ErrorCategoryReviewSessionFailed`/`ErrorCategoryReviewFormatBroken` константы. **Решение: оставить, в scope 28.8 решение санкционировано.**
