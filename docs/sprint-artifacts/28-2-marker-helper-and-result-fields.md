# Story 28.2: `IsMarkerClean` хелпер + поля `HasCleanMarker`/`TaskMarkedDone` в `ReviewResult`

Status: done

## Story

Как ralph-runner,
я хочу иметь хелпер `IsMarkerClean(content string) bool` (BOM/CRLF устойчивый) и новые поля `HasCleanMarker bool`, `TaskMarkedDone bool` в `ReviewResult`,
чтобы Execute loop мог различать ячейки 3, 5, 7 таблицы 4 состояний (`[x]` × {marker / blocks / empty / freeform}) и маршрутизировать каждый тип неудачи в правильный счётчик (тип 1 crash → `reviewSessionFailedCount`, тип 3 partial verdict → `malformedRetryCount`).

## Acceptance Criteria

**AC-1:** Новая публичная функция `IsMarkerClean(content string) bool` живёт в `runner/runner.go` рядом с `DetermineReviewOutcome` (одна зона ответственности — file-state interpretation). Контракт: возвращает `true` если и только если `strings.TrimSpace(strings.TrimPrefix(content, "\xEF\xBB\xBF")) == "# No findings"`. Любой другой текст — `false`.

**AC-2:** `IsMarkerClean` устойчив к UTF-8 BOM (`"\xEF\xBB\xBF"`) — defense-in-depth дублирование нормализации, см. v2.23. Doc-comment явно фиксирует: «BOM-stripping is duplicated here for safety against direct callsites that bypass DetermineReviewOutcome's normalization. This is intentional defense-in-depth, not duplication.»

**AC-3:** `IsMarkerClean` устойчив к CRLF/LF/CR через стандартный `strings.TrimSpace` (без специальной нормализации). См. v2.15: `TrimSpace` уже удаляет `\r`, `\n`, ` `, `\t`. `"# No findings\r\n"`, `"# No findings\n"`, `"# No findings\r"`, `"# No findings  \r\n  "` — все возвращают `true`.

**AC-4:** `IsMarkerClean` строгий контракт — wrong case (`"# no findings"`), partial content (`"# No findin"`), маркер с произвольным трейлинг-текстом (`"# No findings\nadditional text"`), маркер с двойным пробелом (`"#  No findings"`), маркер в середине большого текста, пустая строка `""` — все возвращают `false`.

**AC-5:** В `ReviewResult` (runner/runner.go:105) добавлено новое поле `HasCleanMarker bool`. Doc-comment: `// HasCleanMarker is true when review-findings.md content (after BOM/whitespace normalization) equals exactly the canonical clean marker "# No findings".` Поле размещено сразу после `Failed` и до `HasUnparsedContent` для логической группировки file-state флагов.

**AC-6:** В `ReviewResult` (runner/runner.go:105) добавлено новое поле `TaskMarkedDone bool`. Doc-comment: `// TaskMarkedDone is true when [x] was found in tasks file for the current task. Used by Execute loop to distinguish type 3 partial verdict (cell 3, [x] without marker) from type 1 crash without output (cell 7, no [x] no marker).` Поле размещено рядом с `HasCleanMarker` (file-state group).

**AC-7:** `DetermineReviewOutcome` (runner/runner.go:344) возвращает оба новых поля заполненными для всех путей выхода: `TaskMarkedDone` соответствует существующей локальной переменной `taskMarkedDone` (runner.go:351), `HasCleanMarker` пока выставляется `false` для всех путей (полная логика инициализации `HasCleanMarker = IsMarkerClean(...)` будет добавлена в Story 28.1 одновременно с переписыванием порядка проверок). В этой story достаточно: оба поля скомпилированы, существующие тесты не падают, `TaskMarkedDone` уже отдаёт корректное значение (поднятие локальной переменной в результат — Вариант D из v2.20), `HasCleanMarker` зарезервировано (заполняется в 28.1).

**AC-8:** Существующие тесты `TestDetermineReviewOutcome_*` (runner/runner_test.go: `_Scenarios` строка 2354, `_FindingsParsing` 2542, `_CleanNoFindings` 2609, `_MalformedFindings` 2627, `_AgentParsing` 2657, `_AgentBackwardCompat` 2691) НЕ модифицируются в этой story — они продолжают компилироваться и проходить с нулевой `HasCleanMarker=false`. Полная миграция этих тестов (новая колонка `wantHasCleanMarker bool` в табличных кейсах + переименование `_CleanNoFindings` → `_CleanWithMarker`) — задача Story 28.1.

**AC-9:** Новый тест `TestIsMarkerClean_Scenarios` в `runner/runner_test.go` — табличный, минимум 14 кейсов, охватывающих все ветки AC-1..AC-4 (см. таблицу в Tasks 3.1).

**AC-10:** Новый тест `TestReviewResult_NewFieldsZeroValue` в `runner/runner_test.go` верифицирует zero-value: `var r ReviewResult; r.HasCleanMarker == false; r.TaskMarkedDone == false`. Защита от случайной перестановки полей или смены типа.

**AC-11:** Новый тест `TestDetermineReviewOutcome_TaskMarkedDonePopulatedCorrectly` в `runner/runner_test.go` — проверяет что `TaskMarkedDone` корректно заполняется из tasks-файла: 2 кейса (a) `- [x] Task one` → `TaskMarkedDone=true`, (b) `- [ ] Task one` → `TaskMarkedDone=false`. Фикстура минимальная — без `review-findings.md` (для (b) → `Failed=true`, для (a) → `Clean=true` со старой семантикой `taskMarkedDone && !findingsNonEmpty`, которая в этой story ещё не переключена).

## Tasks / Subtasks

- [x] Task 1: Добавить хелпер `IsMarkerClean` в `runner/runner.go` (AC: #1, #2, #3, #4)
  - [x] 1.1 Импорт `strings` уже присутствует в файле — дополнительно ничего не добавлять
  - [x] 1.2 Разместить функцию сразу после `DetermineReviewOutcome` (после runner.go:403)
  - [x] 1.3 Сигнатура: `func IsMarkerClean(content string) bool`
  - [x] 1.4 Тело: `content = strings.TrimPrefix(content, "\xEF\xBB\xBF"); return strings.TrimSpace(content) == "# No findings"`
  - [x] 1.5 Doc-comment с явной формулировкой defense-in-depth (см. AC-2 текст полностью)

- [x] Task 2: Расширить `ReviewResult` двумя полями (AC: #5, #6)
  - [x] 2.1 В struct `ReviewResult` (runner/runner.go:105) добавить `HasCleanMarker bool` после `Failed` и до `HasUnparsedContent`
  - [x] 2.2 Добавить `TaskMarkedDone bool` рядом с `HasCleanMarker` (точное расположение — после `HasCleanMarker`, до `HasUnparsedContent`)
  - [x] 2.3 Doc-comments для обоих полей по тексту AC-5 и AC-6
  - [x] 2.4 Обновить ВСЕ конструкторы `ReviewResult{...}` в `runner/runner.go` (минимум: возврат на runner.go:402 в `DetermineReviewOutcome`, возврат `Clean: true` в `RealReview` runner.go:190) — добавить `TaskMarkedDone` (для DetermineReviewOutcome — значение существующей `taskMarkedDone`; для RealReview "no open tasks" пути — `false`); `HasCleanMarker` зарезервировать `false` для всех путей этой story

- [x] Task 3: Добавить `TestIsMarkerClean_Scenarios` в `runner/runner_test.go` (AC: #9)
  - [x] 3.1 Табличный тест с минимум 14 кейсами:
    | # | input | want |
    |---|---|---|
    | 1 | `"# No findings"` | `true` |
    | 2 | `"# No findings\n"` | `true` |
    | 3 | `"# No findings\r\n"` | `true` |
    | 4 | `"# No findings\r"` | `true` |
    | 5 | `"# No findings  \r\n  "` | `true` |
    | 6 | `"\xEF\xBB\xBF# No findings"` | `true` |
    | 7 | `"\xEF\xBB\xBF# No findings\r\n"` | `true` |
    | 8 | `"\xEF\xBB\xBF# No findin"` | `false` |
    | 9 | `"# no findings"` | `false` |
    | 10 | `"#  No findings"` | `false` (двойной пробел) |
    | 11 | `"# No findings\nadditional text"` | `false` |
    | 12 | `"prefix\n# No findings"` | `false` (маркер не в начале) |
    | 13 | `""` | `false` |
    | 14 | `"# No findin"` | `false` (truncated) |
  - [x] 3.2 Имена кейсов осмысленные (например, `"exact_match"`, `"crlf_trailing"`, `"bom_only"`, `"bom_with_crlf"`, `"bom_with_partial"`, `"wrong_case"`, `"double_space"`, `"trailing_text"`, `"middle_of_text"`, `"empty"`, `"truncated"`)
  - [x] 3.3 Использовать `t.Errorf` (НЕ `t.Logf`) для несовпадений (см. CLAUDE.md «Testing Core Rules»)
  - [x] 3.4 Тест чистый unit — ни `t.TempDir()`, ни `os.WriteFile` не нужны (хелпер чистая функция)

- [x] Task 4: Добавить `TestReviewResult_NewFieldsZeroValue` (AC: #10)
  - [x] 4.1 `var r ReviewResult` (zero value)
  - [x] 4.2 Ассерты: `r.HasCleanMarker == false`, `r.TaskMarkedDone == false`
  - [x] 4.3 Сообщения ошибок указывают на возможную причину (поле сменило тип / переименовано)

- [x] Task 5: Добавить `TestDetermineReviewOutcome_TaskMarkedDonePopulatedCorrectly` (AC: #11)
  - [x] 5.1 Использовать `t.TempDir()` для изоляции
  - [x] 5.2 Кейс (a): записать `sprint-tasks.md` с `- [x] Task one`, `currentTaskText="Task one"`, `review-findings.md` отсутствует → ассерт `result.TaskMarkedDone == true`
  - [x] 5.3 Кейс (b): записать `sprint-tasks.md` с `- [ ] Task one`, `currentTaskText="Task one"`, `review-findings.md` отсутствует → ассерт `result.TaskMarkedDone == false`
  - [x] 5.4 Минимум assert-ов помимо `TaskMarkedDone` — этот тест узкоцелевой; широкая семантика всех 8 ячеек таблицы 4 состояний покрывается в Story 28.1
  - [x] 5.5 Не дублировать кейсы из существующего `TestDetermineReviewOutcome_Scenarios` — формат теста узкий (только новое поле)

- [x] Task 6: Verify build + suite green
  - [x] 6.1 `go build ./...` — компиляция всего проекта
  - [x] 6.2 `go test ./runner/...` — все тесты пакета `runner` зелёные (включая 6 существующих `TestDetermineReviewOutcome_*`)
  - [x] 6.3 `go vet ./...` — нет предупреждений

## Dev Notes

### Архитектурный контекст

**Цель story — фундамент для 28.1.** Эта story добавляет три минимальных артефакта (`IsMarkerClean`, `HasCleanMarker`, `TaskMarkedDone`) без изменения семантики `Clean`/`Failed`/`HasUnparsedContent`. Полное переключение семантики `Clean = TaskMarkedDone && HasCleanMarker` (вместо текущего `taskMarkedDone && !findingsNonEmpty`) — задача Story 28.1.

**Зачем разделять.** Story 28.1 переписывает порядок проверок в `DetermineReviewOutcome` (маркер первым, до парсинга severity), мигрирует 5 существующих тестов и добавляет 8 новых сценариев (таблица 4 состояний v2.8). Story 28.2 — фундамент: добавить хелпер и поля без миграции. Это позволяет developer'у работать пошагово и каждую story закрывать review'ом изолированно.

**Контракт CLEAN.** Финальный жёсткий контракт `Clean = TaskMarkedDone && HasCleanMarker` (FR-C2-1) реализуется в 28.1; в 28.2 поля присутствуют, но `Clean` ещё считается старым способом. Для existing-tests это прозрачно (старые кейсы остаются с `wantClean=true` если `[x]` есть и file пустой/отсутствует).

**Defense-in-depth для BOM.** Дизайн v2.23 фиксирует двойную нормализацию:
1. В `DetermineReviewOutcome` — `findingsData = bytes.TrimPrefix(findingsData, []byte("\xEF\xBB\xBF"))` после `os.ReadFile` (защищает downstream-парсинг severity-блоков). Эта строка — задача Story 28.1.
2. В `IsMarkerClean` — `content = strings.TrimPrefix(content, "\xEF\xBB\xBF")` (защищает прямые callsites в тестах и из других мест). Эта строка — задача Story 28.2.

Дублирование намеренное. Doc-comment в `IsMarkerClean` явно цитирует обоснование (см. AC-2). Это правило фиксируется в `.claude/rules/code-quality-patterns.md` как пример «осознанного defense-in-depth дублирования с обязательным комментарием-обоснованием».

**Почему `TaskMarkedDone` тоже сейчас, не в 28.1.** Поле уже существует как локальная переменная `taskMarkedDone` (runner.go:351) — поднятие в результат **тривиально** и **изолированно**. В 28.1 оно потребуется Execute loop для различения ячеек 3 (`[x]` без маркера) и 7 (нет ничего) → инкремент разных счётчиков (Story 28.4). Делая поле в 28.2 как фундамент, мы избегаем coupling между 28.1 и 28.4.

**Имена кейсов в табличных тестах** — все snake_case без пробелов, для grep'абельности в логах failures (см. `.claude/rules/test-naming-structure.md`).

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/runner.go` | MODIFY | Добавить `IsMarkerClean` после `DetermineReviewOutcome` (строка ~404+); расширить `ReviewResult` двумя полями (строка 105+); обновить конструкторы `ReviewResult{...}` (минимум на 190 и 402) |
| `runner/runner_test.go` | MODIFY | Добавить 3 новых теста: `TestIsMarkerClean_Scenarios`, `TestReviewResult_NewFieldsZeroValue`, `TestDetermineReviewOutcome_TaskMarkedDonePopulatedCorrectly` |

### Project Structure Notes

- **Один файл, одно ответственное место.** `IsMarkerClean` живёт в `runner/runner.go` рядом с `DetermineReviewOutcome` (та же зона ответственности — file-state interpretation). НЕ создавать новый файл `runner/marker.go` — это over-modularization для одной 2-строчной функции (см. CLAUDE.md «Don't add features... beyond what the task requires»).
- **Никаких новых импортов.** `strings` уже в `runner.go`. `strings.TrimPrefix` стандартный.
- **Никаких новых констант** в этой story. Литерал `"# No findings"` в `IsMarkerClean` — единственное место использования; константа `MarkerNoFindings = "# No findings"` была бы premature abstraction. Если в 28.1 / 28.4 / 28.5 / 28.6 окажется ≥3 callsites — выделить в Story 28.6 или 28.1, не сейчас.
- **Никаких новых регекспов.** `strings.TrimSpace` + `==` достаточно. Регексп — over-engineering для exact-match.

### Critical Patterns

**Не менять семантику `Clean`/`Failed`/`HasUnparsedContent` в этой story.** Логика на runner.go:367-368, 400 остаётся ровно такой же. Новые поля добавлены к ReviewResult, но не используются для вычислений. Cherry-pick scope обозначен явно — это анти-pattern «scope creep» из CLAUDE.md.

**Doc-comment должен описывать ТОЧНУЮ реализацию.** Story 28.1 переключит вычисление `Clean` на новые поля; в этой story doc-comment обоих новых полей не врёт — описывает что они отражают, не их использование в `Clean`.

**Конструкторы `ReviewResult{...}`.** Найти ВСЕ места где создаётся `ReviewResult{...}`:
- `runner/runner.go:182` — `return ReviewResult{}, fmt.Errorf(...)` (error path, оба поля zero, OK без модификации)
- `runner/runner.go:190` — `return ReviewResult{Clean: true}, nil` (no open tasks; добавить `TaskMarkedDone: false` явно или оставить zero — у этого пути нет конкретной задачи, поле семантически не применимо; выбрать: оставить zero, в комментарии явно: `// TaskMarkedDone irrelevant — no current task`)
- `runner/runner.go:402` — главный возврат `DetermineReviewOutcome`: `return ReviewResult{Clean: clean, Failed: failed, HasUnparsedContent: hasUnparsed, Findings: findings}, nil` → расширить до `return ReviewResult{Clean: clean, Failed: failed, HasCleanMarker: false, TaskMarkedDone: taskMarkedDone, HasUnparsedContent: hasUnparsed, Findings: findings}, nil`
- `runner/runner.go:347, 363` — error-return paths (`return ReviewResult{}, ...`) — zero-value, OK
- Также проверить grep'ом `ReviewResult{` по всему проекту (включая тесты) — не должно быть production-callsite, который вручную конструирует ReviewResult и которому теперь нужны новые поля.

**Strings vs bytes для BOM.** `IsMarkerClean` принимает `string`, поэтому `strings.TrimPrefix` (не `bytes.TrimPrefix`). Story 28.1 будет использовать `bytes.TrimPrefix` в `DetermineReviewOutcome` (после `os.ReadFile` возвращает `[]byte`). Это две разные нормализации в разных слоях — не путать.

**Тестирование без mock-инфраструктуры.** `IsMarkerClean` — pure-function тест без `t.TempDir()`, без mock Claude. `TestReviewResult_NewFieldsZeroValue` — также pure (`var r ReviewResult`). Только `TestDetermineReviewOutcome_TaskMarkedDonePopulatedCorrectly` нуждается в `t.TempDir()` (читает реальный `sprint-tasks.md`).

**Никакой CRLF-нормализации в коде.** `strings.TrimSpace` уже корректно обрабатывает `\r`, `\n`. Не добавлять `strings.ReplaceAll(content, "\r\n", "\n")` — лишний код без эффекта (см. `.claude/rules/test-templates-review.md` «no extra scope»).

**Symmetric assertion patterns.** Если в одном тесте проверяется `r.HasCleanMarker == false`, противоположный тест должен также проверять `r.TaskMarkedDone == false` для симметрии (см. `.claude/rules/test-assertions-base.md`).

**Pre-flight для AC-7.** Поскольку `HasCleanMarker` зарезервировано в этой story, это явно задокументировано в комментарии возврата `DetermineReviewOutcome`:

```go
return ReviewResult{
    Clean:              clean,
    Failed:             failed,
    HasCleanMarker:     false, // TODO(28.1): wire to IsMarkerClean(findingsContent) per design v2.5/v2.20
    TaskMarkedDone:     taskMarkedDone,
    HasUnparsedContent: hasUnparsed,
    Findings:           findings,
}, nil
```

Комментарий `TODO(28.1)` явно ссылается на следующую story. Анти-pattern «забытый TODO» — этот комментарий обязан быть удалён в Story 28.1, что фиксируется в её AC.

### References

- [Source: docs/epics/epic-28-c2-review-capitulation-fix-stories.md#Story 28.2] — Полные AC и Gherkin сценарии
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.5] — План миграции тестов, контракт `IsMarkerClean`, новые тест-кейсы
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.15] — CRLF-устойчивость через `strings.TrimSpace`, расширение `TestIsMarkerClean_Scenarios`
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.20] — Поле `TaskMarkedDone bool` в `ReviewResult`, doc-comment текст, использование в Execute loop (для 28.4)
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.23] — UTF-8 BOM защита, defense-in-depth, doc-comment justification для дублирования
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#«Полная таблица 4 состояний»] — Семантика 8 ячеек, как новые поля их различают
- [Source: runner/runner.go:104-113] — Текущая `ReviewResult` struct (точка модификации)
- [Source: runner/runner.go:344-403] — Текущая `DetermineReviewOutcome` (где разместить `IsMarkerClean`, как заполнить новые поля)
- [Source: runner/runner.go:351-358] — Локальная `taskMarkedDone` (поднимается в `TaskMarkedDone`)
- [Source: runner/runner_test.go:2354-2705] — Существующие `TestDetermineReviewOutcome_*` (рядом размещаются новые тесты)
- [Source: CLAUDE.md#Testing Core Rules] — `t.Errorf`, не `t.Logf`; `errors.As` если нужно (здесь не нужно — pure boolean)
- [Source: .claude/rules/test-naming-structure.md] — `Test<Type>_<Method>_<Scenario>` именование
- [Source: .claude/rules/test-assertions-base.md] — Symmetric assertions, count assertions
- [Source: .claude/rules/code-quality-patterns.md] — Doc-comment claims must match reality

### Prerequisites

Нет (фундамент эпика). Может выполняться параллельно с 28.7 и 28.8.

### Downstream impact

- **Story 28.1** заменит `HasCleanMarker: false` на `HasCleanMarker: IsMarkerClean(findingsContent)` после нормализации BOM, переключит порядок проверок (маркер первым) и переключит формулу `Clean` на `taskMarkedDone && HasCleanMarker`.
- **Story 28.4** использует `HasCleanMarker || TaskMarkedDone` (`isPartialVerdict`) для маршрутизации в `malformedRetryCount` (типы 2/3) vs `reviewSessionFailedCount` (тип 1).
- **Story 28.5** на пути «formatter аномально написал маркер» проверяет `rr.HasCleanMarker` для отвержения (v2.4).

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-sonnet-4-6

### Debug Log References

### Completion Notes List

- 2026-04-26 implement: добавлен хелпер `IsMarkerClean(content string) bool` в `runner/runner.go` сразу после `DetermineReviewOutcome` (defense-in-depth BOM trim + `strings.TrimSpace == "# No findings"`); doc-comment явно цитирует обоснование дублирования из v2.23.
- В `ReviewResult` добавлены поля `HasCleanMarker bool` и `TaskMarkedDone bool` (между `Failed` и `HasUnparsedContent`) с doc-comments по AC-5/AC-6.
- Главный конструктор `DetermineReviewOutcome` теперь возвращает `TaskMarkedDone` равным существующей локальной `taskMarkedDone`; `HasCleanMarker` зарезервировано `false` с явным `// TODO(28.1): wire to IsMarkerClean(findingsContent) per design v2.5/v2.20`.
- Конструктор `RealReview` no-open-tasks (runner.go:190) сохранён как `ReviewResult{Clean: true}` с inline-комментарием `// TaskMarkedDone irrelevant — no current task in this branch.`
- Все остальные конструкторы (`ReviewResult{}` error-returns, тестовые конструкторы в `runner_test.go`/`test_helpers_test.go`/`runner_integration_test.go`/`runner_gates_integration_test.go`) — оставлены как есть (новые поля = zero, что корректно для error-paths и тестовых стабов; компиляция гарантирована).
- 6 существующих `TestDetermineReviewOutcome_*` НЕ модифицированы (миграция в Story 28.1).
- 3 новых теста добавлены в `runner/runner_test.go` сразу после `TestDetermineReviewOutcome_AgentBackwardCompat` под заголовком "Story 28.2: IsMarkerClean helper + ReviewResult new fields".
- `TestIsMarkerClean_Scenarios` — 14 табличных кейсов, имена snake_case, `t.Errorf` (не `t.Logf`), `t.Parallel`.
- `TestReviewResult_NewFieldsZeroValue` — узкоцелевой zero-value guard для двух новых полей; не дублирует существующий `TestReviewResult_ZeroValue` (тот покрывает Clean/Failed).
- `TestDetermineReviewOutcome_TaskMarkedDonePopulatedCorrectly` — 2 кейса (`[x]` → true, `[ ]` → false), без `review-findings.md`, минимум ассертов помимо `TaskMarkedDone` по AC-11.
- Verification: `go build ./...` clean, `go vet ./...` clean, `go test ./runner/...` PASS (10.5s), `go test ./...` PASS (все пакеты зелёные).

### File List

- `runner/runner.go` — MODIFIED: расширен `ReviewResult` двумя полями, обновлён главный конструктор `DetermineReviewOutcome`, добавлен `IsMarkerClean`, добавлен inline-комментарий для no-open-tasks-пути в `RealReview`.
- `runner/runner_test.go` — MODIFIED: добавлены 3 новых теста (`TestIsMarkerClean_Scenarios`, `TestReviewResult_NewFieldsZeroValue`, `TestDetermineReviewOutcome_TaskMarkedDonePopulatedCorrectly`).

## Code Review (2026-04-26)

**Reviewer:** reviewer (epic-28-c2-fix team)
**Verdict:** **PASS** — ready for done
**Findings:** 0 CRITICAL, 0 HIGH, 0 MEDIUM, 2 LOW (informational, не блокируют merge)

### Build / vet / tests verification

- `go build ./...` — clean.
- `go vet ./...` — clean.
- `go test ./...` — все пакеты PASS (runner 11.0s; полный suite зелёный).
- `go fmt ./runner/runner.go ./runner/runner_test.go` — clean (no diff).
- Pre-existing gofmt drift в `runner/escalation.go:619` обнаружен в ходе review, но он не относится к scope 28-2 — откатил локально (другая story).

### AC coverage (все 11 AC реализованы)

| AC | Файл / строка | Статус |
|---|---|---|
| AC-1 | `runner/runner.go:422` (`IsMarkerClean(string) bool`, после `DetermineReviewOutcome`) | реализовано |
| AC-2 | `runner/runner.go:415-421` (doc-comment defense-in-depth + `strings.TrimPrefix BOM`) | реализовано |
| AC-3 | `strings.TrimSpace`, без extra-нормализации; CRLF/LF/CR кейсы PASS | реализовано |
| AC-4 | 7 негативных кейсов (`bom_with_partial`, `wrong_case`, `double_space`, `trailing_text`, `middle_of_text`, `empty`, `truncated`) | реализовано |
| AC-5 | `runner/runner.go:108` (`HasCleanMarker bool` между `Failed` и `HasUnparsedContent`) | реализовано |
| AC-6 | `runner/runner.go:109` (`TaskMarkedDone bool` рядом с `HasCleanMarker`) | реализовано |
| AC-7 | `runner/runner.go:405-412` главный возврат: `HasCleanMarker: false // TODO(28.1)`, `TaskMarkedDone: taskMarkedDone`. Error-paths остаются `ReviewResult{}` (zero) — корректно для error-paths | реализовано |
| AC-8 | 6 существующих `TestDetermineReviewOutcome_*` НЕ модифицированы (verified diff: только новые тесты добавлены после `_AgentBackwardCompat`) | соблюдено |
| AC-9 | `TestIsMarkerClean_Scenarios` — 14 кейсов snake_case, `t.Errorf`, `t.Parallel()` | реализовано |
| AC-10 | `TestReviewResult_NewFieldsZeroValue` — оба поля + error-msg намёк на rename/type change | реализовано |
| AC-11 | `TestDetermineReviewOutcome_TaskMarkedDonePopulatedCorrectly` — 2 кейса (`[x]` → true, `[ ]` → false), без `review-findings.md`, узкий scope | реализовано |

### Production code claims verification

Все claim'ы developer'а сверены с реальным кодом:
- `TaskMarkedDone` в главном return — поднят корректно из локальной `taskMarkedDone` (`runner/runner.go:354`). Подтверждено тестом `TestDetermineReviewOutcome_TaskMarkedDonePopulatedCorrectly`.
- `HasCleanMarker: false` зарезервировано с явным `// TODO(28.1): wire to IsMarkerClean(findingsContent) per design v2.5/v2.20` комментарием — не "забытый TODO", ссылка на следующую story явная.
- Все production-callsites `ReviewResult{...}` в `runner/runner.go` (lines 184, 189, 193, 202, 235, 276, 292, 312, 326, 350, 366, 405) перепроверены: error-paths остаются zero, no-open-tasks путь (190) сохранён как `Clean: true` с inline-комментарием `// TaskMarkedDone irrelevant — no current task in this branch`.
- Test-callsites `ReviewResult{Clean: true}` / `ReviewResult{}` не изменены (новые поля = zero default, компиляция гарантирована, существующие 6 `TestDetermineReviewOutcome_*` PASS без модификаций).
- Семантика `Clean`/`Failed`/`HasUnparsedContent` НЕ изменена — `clean := taskMarkedDone && !findingsNonEmpty` (line 370) остался как был. Полная миграция в Story 28.1 (по spec).
- BOM strip в `IsMarkerClean` через `strings.TrimPrefix(content, "\xEF\xBB\xBF")` (string, не bytes) — корректно по дизайну v2.23 (отдельно от `bytes.TrimPrefix` который будет в `DetermineReviewOutcome` в Story 28.1).

### Naming convention check

- `TestIsMarkerClean_Scenarios` — `Test<Func>_<Scenario>` ✅
- `TestReviewResult_NewFieldsZeroValue` — `Test<Type>_<Method>_<Scenario>` ✅
- `TestDetermineReviewOutcome_TaskMarkedDonePopulatedCorrectly` — `Test<Func>_<Scenario>` ✅

### LOW findings (informational, не блокируют merge)

**LOW-1** — `runner/runner.go:108-109` doc-comments полей повторяют имя поля (`// HasCleanMarker is true when ...`, `// TaskMarkedDone is true when ...`). Go convention для полей struct обычно опускает повторение имени, но AC-5 и AC-6 в story прямо требуют именно этот текст — это compliance с AC, не drift. **Решение: оставить.**

**LOW-2** — `runner/runner_test.go:396` (existing `TestReviewResult_ZeroValue` для Clean/Failed) + `runner/runner_test.go:2761` (new `TestReviewResult_NewFieldsZeroValue` для HasCleanMarker/TaskMarkedDone). Формально тривиальное нарушение `test-naming-structure.md` "No standalone duplicates of table cases — merge into existing test". Но Dev Notes (line 208) явно мотивируют разделение: "не дублирует существующий TestReviewResult_ZeroValue (тот покрывает Clean/Failed)". Future Story 28.1 (миграция тестов) может слить. **Решение: оставить, в scope 28.2 разделение санкционировано.**
