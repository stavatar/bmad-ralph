# Epic 28: C-2 Review Capitulation Fix — Stories

**Scope:** Полное исправление бага C-2 (review-капитуляция) согласно дизайн-документу Final v2.27. Включает D-2b как мелкое дополнение.
**Stories:** 8 (28.1, 28.2, 28.3, 28.4, 28.5, 28.6, 28.7, 28.8)
**Tech-Spec / Design:** [docs/analysis/2026-04-25-c2-fix-design.md](../analysis/2026-04-25-c2-fix-design.md) — Final v2.27 (49 пунктов закрыто за 27 итераций от 4 независимых критических ревью).
**Bug-report (контекст):** [docs/analysis/2026-04-21-codelearnplatform-bugs-report.md](../analysis/2026-04-21-codelearnplatform-bugs-report.md) — раздел "Баг C-2".

**Контекст:**
Reviewer (LLM) на повторах ревью «капитулирует» — под давлением 2-х неудачных попыток парсинга результата выбирает путь наименьшего сопротивления: удаляет `review-findings.md` через `rm -f`, ставит `[x]` в `sprint-tasks.md`, объявляет CLEAN REVIEW. Ralph принимает этот ложный CLEAN, дефекты уезжают в продакшен. Зафиксировано на codeLearnPlatform (задача `4e53be`, 4 HIGH-замечания пропущены).

Дизайн v2.27 решает архитектурно через жёсткий контракт CLEAN (`taskMarkedDone && hasCleanMarker`), удаление resume-сессий для review, обязательный маркер `# No findings`, отдельную formatter-сессию (Haiku) с физическим запретом писать маркер, конфигурируемые лимиты retry, новые метрики observability, точечную переделку промпта review, динамический `AllowedTools` для Serena MCP, и собственную обвязку filter-to-zero без `handleSpinning`.

**Структура зависимостей:**
```
28.7 (Config) ──┬──→ 28.4 (Failed types + retry)
                ├──→ 28.5 (Formatter session)
                └──→ 28.3 (Filter-to-zero обвязка)
28.8 (Metrics) ──(нет зависимостей в production)
28.2 (IsMarkerClean + ReviewResult fields) ──→ 28.1 (DetermineReviewOutcome rewrite)
28.1 ───────────┬──→ 28.4
                ├──→ 28.5
                ├──→ 28.3
                └──→ 28.6 (Prompts)
```

Параллельный старт: **28.2** + **28.7** + **28.8** (фундамент без зависимостей).
После 28.2 + 28.7: **28.1** (новый DetermineReviewOutcome).
После 28.1 + 28.7: **28.3**, **28.4**, **28.5** параллельно.
После всех: **28.6** (промпты — финальная интеграция).

---

## Context Validation

**Загруженные документы:**
- ✓ Tech-Spec (combined PRD+Architecture role): `docs/analysis/2026-04-25-c2-fix-design.md` — Final v2.27 (~1700 строк, 27 итераций, 4 независимых критических ревью с гейтом 0 CRITICAL + 0 HIGH + 1 MEDIUM + 2 LOW).
- ✓ Bug-report (motivation): `docs/analysis/2026-04-21-codelearnplatform-bugs-report.md` — раздел C-2.
- ○ UX Design: не применимо (backend-only фича, без UI).

**Валидация prerequisites:**
- ✅ Все 9 пунктов первого критического ревью v1 закрыты (v2 — v2.7).
- ✅ Все 12 пунктов второго ревью v2.7 закрыты (v2.8 — v2.16).
- ✅ Все 14 пунктов третьего ревью v2.16 закрыты (v2.17 — v2.25).
- ✅ Все 11 пунктов финального ре-ревью v2.25 закрыты (v2.26 — v2.27).
- ✅ Финальный prerelease ревью v2.26 нашёл 0 CRITICAL + 0 HIGH (гейт пройден).

**Связанные багфиксы:**
- ✅ **D-1** (HIGH) — `handleSpinning` missing case "continue"+"prerequisite" — закрыт в commit `5cab441`. Не зависимость C-2 (filter-to-zero обвязка имеет свой switch), но рекомендуется до C-2 для общей чистоты escalation router.
- ✅ **C-1** (MEDIUM) — формула `EstimateMaxContextFill` завышает на resume — закрывается **автоматически** с C-2 fix (resume для review удаляется → формула не видит resume-сессий review).
- 📝 **D-2b** (HIGH) — distilled-knowledge override в промпте — включается как **точечное дополнение** в Story 28.6 (~10 минут).

---

## Functional Requirements Inventory

| ID | Описание | Источник |
|---|---|---|
| FR-C2-1 | Жёсткий контракт CLEAN: `clean = taskMarkedDone && hasCleanMarker`. Без маркера clean=false. | v2.1 HIGH #5 |
| FR-C2-2 | Маркер `# No findings` строгий: `strings.TrimSpace(content) == "# No findings"`. | v2.1, v2.5 |
| FR-C2-3 | Удалить resume-сессии для review целиком (поле `RunConfig.ResumeSessionID` + ветка `runner.go:2092-2104` + capitulation clause `runner.go:249-258`). | v2 |
| FR-C2-4 | Formatter-сессия (Haiku) с `AllowedTools="Read Write"`, физическим запретом писать маркер, лимит=1 на задачу. | v2.4 |
| FR-C2-5 | Три типа неудачи review-сессии (crash / malformed / partial verdict) разнесены по двум счётчикам с `ClearFindingsFile()` перед каждым retry. | v2.11, v2.20 |
| FR-C2-6 | Filter-to-zero собственная обвязка (НЕ через `handleSpinning`) с собственным sentinel `ErrFilterToZeroLimitReached`, новой EscalationHistory `StepName="FILTER_TO_ZERO"`. | v2.17 (CRITICAL #1+#2 review v2.16) |
| FR-C2-7 | Конфигурируемые лимиты в `Config`: `ReviewSessionFailedRetryLimit=3`, `ReviewMalformedRetryLimit=2`, `FormatterCallLimit=1`, `FilterToZeroEscalationLimit=2`. | v2.6, v2.12, v2.17, v2.26 |
| FR-C2-8 | `Config.Validate` отклоняет отрицательные лимиты, `=0` означает «не делать ни разу». | v2.12, v2.26 |
| FR-C2-9 | 6 новых полей в `RunMetrics` + 3 Record-метода для observability. | v2.6, v2.13 |
| FR-C2-10 | Динамический `AllowedTools` для review-сессии: `"Read Edit Write Bash Glob Grep Task"` + `"mcp__serena__*"` при `cfg.SerenaEnabled=true`. | v2.18 |
| FR-C2-11 | Точечная переделка `runner/prompts/review.md` (3 секции: Clean Review Handling переписана, Findings Write расширена, Prompt Invariants расширены). | v2.10 |
| FR-C2-12 | Запрет в 5 sub-agent промптах на 10 MCP-edit инструментов + Write tool. | v2.10, v2.18, v2.27 |
| FR-C2-13 | Новый sentinel `ErrReviewFormatBroken` (типы 2/3 retry exhausted). | v2.6, v2.11 |
| FR-C2-14 | Поля `HasCleanMarker bool` и `TaskMarkedDone bool` в `ReviewResult`. | v2.5, v2.20 |
| FR-C2-15 | Хелпер `IsMarkerClean(content string) bool` с BOM/CRLF устойчивостью. | v2.5, v2.15, v2.23 |
| NFR-C2-1 | Нормализация UTF-8 BOM при чтении `review-findings.md` в `DetermineReviewOutcome`. | v2.23 |
| NFR-C2-2 | `ClearFindingsFile` fallback на `truncate-to-empty` при `ERROR_SHARING_VIOLATION` от `os.Remove` на NTFS. | v2.24 |

---

### Story 28.1: `DetermineReviewOutcome` — новый порядок проверок + контракт удаления (CRITICAL #1)

**User Story:**
Как ralph-runner, я хочу чтобы `DetermineReviewOutcome` распознавал маркер `# No findings` ПЕРВЫМ (до парсинга severity-блоков) и применял жёсткий контракт `Clean = taskMarkedDone && hasCleanMarker`, чтобы Ralph не принимал ложный CLEAN при пропущенном маркере (исходный C-2 баг).

**Acceptance Criteria:**

```gherkin
Scenario: Маркер + [x] → Clean (FR-C2-1, FR-C2-15)
  Given sprint-tasks.md содержит "- [x] Task one"
  And review-findings.md содержит ровно "# No findings"
  When DetermineReviewOutcome вызвана
  Then ReviewResult.Clean == true
  And ReviewResult.HasCleanMarker == true
  And ReviewResult.TaskMarkedDone == true
  And ReviewResult.Failed == false
  And ReviewResult.Findings == nil
  And ReviewResult.HasUnparsedContent == false

Scenario: Маркер БЕЗ [x] → Failed (тип 3 partial verdict, FR-C2-5)
  Given sprint-tasks.md содержит "- [ ] Task one"
  And review-findings.md содержит "# No findings"
  When DetermineReviewOutcome вызвана
  Then ReviewResult.Failed == true
  And ReviewResult.HasCleanMarker == true
  And ReviewResult.TaskMarkedDone == false
  And ReviewResult.Clean == false

Scenario: [x] БЕЗ маркера → Failed (тип 3 partial verdict — ячейка 3 v2.26 fix)
  Given sprint-tasks.md содержит "- [x] Task one"
  And review-findings.md отсутствует
  When DetermineReviewOutcome вызвана
  Then ReviewResult.Failed == true
  And ReviewResult.TaskMarkedDone == true
  And ReviewResult.HasCleanMarker == false
  And ReviewResult.Clean == false

Scenario: Crash без output (тип 1) — ячейка 7
  Given sprint-tasks.md содержит "- [ ] Task one"
  And review-findings.md отсутствует
  When DetermineReviewOutcome вызвана
  Then ReviewResult.Failed == true
  And ReviewResult.TaskMarkedDone == false
  And ReviewResult.HasCleanMarker == false

Scenario: Severity-блоки → Dirty
  Given review-findings.md содержит "### [HIGH] описание\n..."
  When DetermineReviewOutcome вызвана
  Then ReviewResult.Clean == false
  And ReviewResult.Failed == false
  And len(ReviewResult.Findings) >= 1

Scenario: UTF-8 BOM в файле → нормализуется (NFR-C2-1)
  Given review-findings.md начинается с "\xEF\xBB\xBF# No findings"
  When DetermineReviewOutcome вызвана
  Then ReviewResult.HasCleanMarker == true (BOM обрезан перед сравнением)

Scenario: Удаляется capitulation clause (FR-C2-3)
  Given реализация runner.go:249-258 (старый rewrite-промпт с фразой "If there are no real issues, mark the task as [x]")
  When после реализации Story 28.1
  Then runner.go:249-258 удалены полностью
  And RunConfig.ResumeSessionID удалено
  And ветка runner.go:2092-2104 (HasUnparsedContent → resume) удалена
  And переменные unparsedRetries, maxUnparsedRetries удалены
  And rc.ResumeSessionID = "" в runner.go:1955 удалено
```

**Technical Notes:**
- См. design v2.27 разделы: «Контракт удаления», «Порядок проверок в DetermineReviewOutcome», «Полная таблица 4 состояний».
- Файлы: `runner/runner.go` (modify `DetermineReviewOutcome` + удаления + Execute loop branches), `runner/runner_test.go` (миграция 5 существующих тестов, добавление новых).
- `ReviewResult.SessionID` остаётся для логов/телеметрии (с doc-comment запретом использовать для resume).
- Полный список тест-кейсов — раздел «План миграции тестов» в дизайне (~13 unit + 12 integration).

**Prerequisites:** 28.2 (нужны поля `HasCleanMarker`, `TaskMarkedDone` в ReviewResult).

---

### Story 28.2: `IsMarkerClean` хелпер + поля в `ReviewResult`

**User Story:**
Как ralph-runner, я хочу иметь хелпер `IsMarkerClean(content string) bool` (BOM/CRLF устойчивый) и новые поля `HasCleanMarker bool`, `TaskMarkedDone bool` в `ReviewResult`, чтобы Execute loop мог различать ячейки 3, 5, 7 таблицы 4 состояний и маршрутизировать в правильный счётчик.

**Acceptance Criteria:**

```gherkin
Scenario: IsMarkerClean — exact match (FR-C2-15)
  When IsMarkerClean("# No findings") вызвана
  Then возвращает true

Scenario: IsMarkerClean — CRLF tolerance
  When IsMarkerClean("# No findings\r\n") вызвана
  Then возвращает true

Scenario: IsMarkerClean — BOM tolerance (NFR-C2-1, defense-in-depth)
  When IsMarkerClean("\xEF\xBB\xBF# No findings") вызвана
  Then возвращает true

Scenario: IsMarkerClean — partial content → false (защита от truncated write)
  When IsMarkerClean("# No findin") вызвана
  Then возвращает false

Scenario: IsMarkerClean — wrong case → false (строгий контракт)
  When IsMarkerClean("# no findings") вызвана
  Then возвращает false

Scenario: IsMarkerClean — extra text → false
  When IsMarkerClean("# No findings\nadditional text") вызвана
  Then возвращает false

Scenario: ReviewResult.HasCleanMarker bool field
  Given новое поле HasCleanMarker bool в ReviewResult struct
  Then doc-comment упоминает "marker # No findings detected"

Scenario: ReviewResult.TaskMarkedDone bool field
  Given новое поле TaskMarkedDone bool в ReviewResult struct
  Then doc-comment упоминает "type 3 partial verdict vs type 1 crash distinction"
```

**Technical Notes:**
- Хелпер живёт в `runner/runner.go` рядом с `DetermineReviewOutcome` (одна зона ответственности).
- Defense-in-depth: BOM нормализация ДВА раза (в `DetermineReviewOutcome` после `os.ReadFile` + в самом `IsMarkerClean`) — намеренное дублирование, см. v2.23 doc-comment.
- 8 тест-кейсов `TestIsMarkerClean_*` в `runner/runner_test.go`.

**Prerequisites:** Нет (фундамент).

---

### Story 28.3: Filter-to-zero собственная обвязка + sentinel `ErrFilterToZeroLimitReached`

**User Story:**
Как ralph-runner, я хочу чтобы filter-to-zero escalation (когда после прогрессивной фильтрации все findings отброшены, но среди отброшенных был HIGH/MEDIUM/CRITICAL) шёл через **собственную обвязку** с диагностическим роутером и явным `case "continue"` (НЕ через `handleSpinning`), чтобы избежать бесконечного цикла CRITICAL #1 v2.16-review и не загрязнять SPINNING-телеметрию.

**Acceptance Criteria:**

```gherkin
Scenario: Filter-to-zero только LOW → accept-as-clean (anti-cycling)
  Given findings перед filter: 3 LOW
  And после FilterBySeverity + TruncateFindings → 0 findings
  When обвязка filter-to-zero
  Then accept-as-clean: ClearFindingsFile + commitOrphanedFixes + SkipTask + log + break
  And счётчик filterToZeroEscalationsForTask НЕ инкрементируется

Scenario: Filter-to-zero с MEDIUM/HIGH/CRITICAL → escalation (FR-C2-6)
  Given findings перед filter: 1 HIGH + 2 LOW
  And после filter → 0 findings (на cycle 5+ MinSeverity=CRITICAL)
  When обвязка filter-to-zero
  Then filterToZeroEscalationsForTask++
  And RecordFilterToZeroEscalation() вызвана
  And callDiagnosticRouter (Haiku) вызван
  And EscalationHistory append с StepName="FILTER_TO_ZERO" (НЕ "SPINNING")
  And RecordRetry("spinning") НЕ инкрементируется

Scenario: Diagnostic verdict "continue" → escalationRetry + ClearFindingsFile (HIGH #2 v2.16-review)
  Given filter-to-zero escalation
  And diag.Action == "continue"
  When обработка
  Then ClearFindingsFile(projectRoot) вызвана
  And возвращается escalationRetry → новый review-цикл

Scenario: Diagnostic verdict "rewrite/decompose/epic_regen/smoke_test" — стандартное делегирование
  Given filter-to-zero escalation
  And diag.Action ∈ {"rewrite", "decompose", "epic_regen", "smoke_test"}
  When обработка
  Then делегируется на handleRewrite/handleDecompose/handleEpicRegen/handleSmokeTest

Scenario: Лимит filterToZeroEscalationsForTask достигнут → halt (FR-C2-6)
  Given filterToZeroEscalationsForTask == cfg.FilterToZeroEscalationLimit (2 default)
  When обвязка filter-to-zero
  Then halt с ErrFilterToZeroLimitReached
  And reviewExhausted = true
  And anyReviewExhausted = true
  And RecordError("filter_to_zero_limit_reached", ...)
  And FinishTask("error", lastKnownSHA)

Scenario: Sentinel ErrFilterToZeroLimitReached в errors_test table
  Given новый sentinel ErrFilterToZeroLimitReached
  Then config/errors_test.go sentinel unwrap test table содержит этот sentinel

Scenario: Counter инкрементируется ДО switch на verdict (защита от inf-loop)
  Given mock RunDiagnosticFn возвращает любой verdict (continue/rewrite/decompose/epic_regen/smoke_test)
  Then во всех 5 веток filterToZeroEscalationsForTask инкрементируется одинаково (snapshot before/after)
```

**Technical Notes:**
- См. design v2.27 раздел «Filter-to-zero — проверка severity отброшенных».
- Файлы: `runner/runner.go` (замена ветки `runner.go:2186-2198`), `runner/runner_test.go` (5+ новых тестов), `config/errors.go` (новый sentinel).
- НЕ через `handleSpinning` — собственный switch с явным `case "continue"`.

**Prerequisites:** 28.1 (новый DetermineReviewOutcome), 28.7 (FilterToZeroEscalationLimit в Config).

---

### Story 28.4: Три типа неудачи review-сессии + retry с очисткой файла

**User Story:**
Как ralph-runner, я хочу чтобы Execute loop различал три типа неудачи review-сессии (тип 1 crash без output / тип 2 malformed / тип 3 partial verdict) и маршрутизировал их в **разные счётчики** с `ClearFindingsFile()` перед каждым retry, чтобы счётчики не смешивались (HIGH #2 v2.16-review).

**Acceptance Criteria:**

```gherkin
Scenario: Тип 1 (crash без output, ячейка 7) → reviewSessionFailedCount (FR-C2-5)
  Given DetermineReviewOutcome вернул Failed=true, TaskMarkedDone=false, HasCleanMarker=false, Findings=nil
  When Execute loop обработка Failed
  Then reviewSessionFailedCount инкрементируется
  And malformedRetryCount НЕ изменяется
  And ClearFindingsFile вызвана перед retry

Scenario: Тип 3 partial verdict (маркер без [x], ячейка 5) → malformedRetryCount
  Given DetermineReviewOutcome вернул Failed=true, HasCleanMarker=true, TaskMarkedDone=false
  When Execute loop обработка
  Then isPartialVerdict := HasCleanMarker || TaskMarkedDone == true
  And malformedRetryCount инкрементируется
  And reviewSessionFailedCount НЕ изменяется

Scenario: Тип 3 partial verdict ([x] без маркера, ячейка 3) → malformedRetryCount
  Given DetermineReviewOutcome вернул Failed=true, HasCleanMarker=false, TaskMarkedDone=true
  When Execute loop обработка
  Then isPartialVerdict == true
  And malformedRetryCount инкрементируется

Scenario: Тип 1 лимит достигнут → halt
  Given reviewSessionFailedCount == cfg.ReviewSessionFailedRetryLimit (3 default)
  When следующий тип-1 fail
  Then RecordError("review_session_failed")
  And reviewExhausted = true (halt)

Scenario: Тип 2/3 лимит достигнут → ErrReviewFormatBroken halt (FR-C2-13)
  Given malformedRetryCount == cfg.ReviewMalformedRetryLimit (2 default)
  When следующий тип-2/3 fail
  Then RecordError("review_format_broken")
  And возврат ErrReviewFormatBroken (sentinel halt)

Scenario: Mixed crash + malformed на одной задаче → счётчики НЕ смешиваются
  Given сессия 1: crash → reviewSessionFailedCount=1
  And сессия 2: malformed → malformedRetryCount=1
  When после двух сессий
  Then ни один счётчик НЕ достиг лимита
  And task продолжает retry

Scenario: ClearFindingsFile вызвана перед каждым retry всех 3 типов
  Given любой тип неудачи (1, 2, 3)
  When обработка Failed/Malformed
  Then ClearFindingsFile(projectRoot) вызвана ПЕРЕД continue (новая review-сессия)
  And `os.Remove` сначала, fallback на truncate-to-empty при sharing violation (NFR-C2-2)

Scenario: Новый sentinel ErrReviewFormatBroken в errors_test table
  Given новый sentinel ErrReviewFormatBroken
  Then config/errors_test.go sentinel unwrap test table содержит этот sentinel
```

**Technical Notes:**
- См. design v2.27 разделы «Три типа неудачи review-сессии и их лимиты», «Очистка файла перед retry».
- Старая константа `maxReviewFailedRetries` удаляется, заменяется на `cfg.ReviewSessionFailedRetryLimit`.
- `ClearFindingsFile` обновляется на `os.Remove` + fallback truncate (см. design v2.24).
- 7+ тест-кейсов в `runner/runner_test.go` + интеграционные.

**Prerequisites:** 28.1 (новый DetermineReviewOutcome возвращает HasCleanMarker + TaskMarkedDone), 28.7 (ReviewSessionFailedRetryLimit + ReviewMalformedRetryLimit + sentinel ErrReviewFormatBroken).

---

### Story 28.5: Formatter-сессия (Haiku) с физическим запретом писать маркер

**User Story:**
Как ralph-runner, я хочу запускать formatter-сессию (Haiku) при malformed review-результате, чтобы попытаться перевести свободный текст в `### [SEVERITY]` блоки. Formatter должен иметь `AllowedTools="Read Write"` и физически НЕ мочь писать маркер `# No findings` (он не делает вердикт).

**Acceptance Criteria:**

```gherkin
Scenario: Formatter активируется на malformed (FR-C2-4)
  Given DetermineReviewOutcome вернул HasUnparsedContent=true (Malformed)
  And formatterCallsForTask < cfg.FormatterCallLimit
  When обработка Malformed
  Then formatter-сессия (Haiku) запущена
  And opts.AllowedTools == "Read Write"
  And промпт содержит "MUST NOT output `# No findings`"

Scenario: Лимит formatter (FormatterCallLimit=1 default)
  Given formatterCallsForTask == cfg.FormatterCallLimit
  When следующий Malformed
  Then formatter НЕ запускается
  And идём в malformedRetryCount++ (как тип 2/3)

Scenario: Formatter вернул валидные блоки → ре-парс → execute
  Given formatter переписал review-findings.md в "### [HIGH] ...\n..."
  When ре-парс через DetermineReviewOutcome
  Then Findings parsed, Clean=false, HasUnparsedContent=false
  And обычный execute path

Scenario: Formatter вернул CANNOT_TRANSLATE → review retry
  Given formatter вернул "CANNOT_TRANSLATE" в файл
  When ре-парс
  Then результат != Clean and != Dirty
  And идём в review retry (fresh session, тип 2/3)

Scenario: Formatter аномально написал маркер → review retry без backup (v2.4)
  Given formatter каким-то образом написал "# No findings" в файл (хотя промпт запрещает)
  When ре-парс показал HasCleanMarker=true
  Then этот результат НЕ принимается как Clean
  And идём в review retry (новая review-сессия)

Scenario: RecordFormatterCall(success) для каждого вызова
  Given formatter-сессия завершилась
  When обработка
  Then RecordFormatterCall(success bool) вызван (success=true для блоков, false для CANNOT_TRANSLATE)
  And FormatterCallsTotal в RunMetrics инкрементируется
```

**Technical Notes:**
- См. design v2.27 раздел «Промпт formatter-сессии», «Formatter — отдельная Haiku-сессия».
- Файлы: новый `runner/prompts/formatter.md`, изменения в `runner/runner.go` (Execute loop ветка Malformed), `runner/metrics.go` (`RecordFormatterCall`).
- Промпт formatter явно запрещает `# No findings` И `[x]` в sprint-tasks.md (formatter не делает вердикт).
- См. также v2.16 MEDIUM #2 ОТКАТ: `writeFilteredFindings` ВСЕГДА вызывается после formatter (Epic 9 progressive filter не должен ломаться).

**Prerequisites:** 28.1, 28.7 (`FormatterCallLimit` в Config), 28.8 (`RecordFormatterCall` метод).

---

### Story 28.6: Промпт review (3 секции) + 5 sub-agent промптов + динамический AllowedTools

**User Story:**
Как ralph-runner, я хочу точечно переделать `runner/prompts/review.md` (3 секции: Clean Review Handling переписана, Findings Write расширена, Prompt Invariants расширены), расширить запрет в 5 sub-agent промптах на 10 MCP-edit инструментов, и собирать `AllowedTools` для review-сессии динамически (`+mcp__serena__*` при Serena enabled).

**Acceptance Criteria:**

```gherkin
Scenario: Clean Review Handling переписана (FR-C2-11)
  Given секция "## Clean Review Handling" в review.md
  Then содержит "# No findings"
  And содержит "FORBIDDEN" (запрет mark [x] без маркера)
  And содержит "atomic" (atomicity вердикта)

Scenario: Findings Write расширена
  Given секция "## Findings Write" в review.md
  Then содержит "mutually exclusive" (Format A vs Format B)
  And содержит запрет писать маркер при наличии findings

Scenario: Prompt Invariants расширены
  Given секция "## Prompt Invariants" в review.md
  Then содержит "Verdict atomicity" инвариант
  And (D-2b) содержит "Distilled-knowledge shortcuts ... bypass marker writing are FORBIDDEN"

Scenario: 9 секций review.md сохранены без изменений (snapshot test)
  Then следующие секции остаются нетронутыми: Incremental Review, Scope Boundary, Sub-Agent Orchestration, Verification, Severity Assignment, False Positive Exclusion, Finding Structure, Knowledge Extraction, Code Navigation

Scenario: Запрет MCP-edit в 5 sub-agent промптах (FR-C2-12)
  Given 5 sub-agent промптов (quality, implementation, simplification, design-principles, test-coverage)
  Then каждый содержит "MUST NOT write to any file"
  And каждый содержит запрет на 10 MCP инструментов: mcp__serena__write_memory, replace_symbol_body, insert_after_symbol, insert_before_symbol, safe_delete_symbol, edit_memory, delete_memory, rename_memory, rename_symbol, replace_content
  And каждый содержит "Read-only Serena operations are allowed"

Scenario: Динамический AllowedTools для review-сессии (FR-C2-10)
  Given cfg.SerenaEnabled == false
  Then opts.AllowedTools == "Read Edit Write Bash Glob Grep Task"

  Given cfg.SerenaEnabled == true
  Then opts.AllowedTools содержит "Read Edit Write Bash Glob Grep Task mcp__serena__*"

Scenario: Wildcard mcp__serena__* — точный suffix (защита от typo)
  Then wildcard стоит ИМЕННО "mcp__serena__*" (не "mcp_serena_*", не "serena__*")
```

**Technical Notes:**
- См. design v2.27 разделы «Промпт review-сессии», «Промпт review и AllowedTools».
- Файлы: `runner/prompts/review.md` (точечная правка), `runner/runner.go` функция `BuildAgentPromptsContent` (строка ~419) или 5 файлов `runner/prompts/agents/*.md` если они вынесены, `runner/runner.go` опция `AllowedTools` (~строка 240).
- Snapshot test 9 неизменных секций — защита от случайной массовой замены.
- D-2b включается как часть этой story (одно предложение в Prompt Invariants).

**Prerequisites:** 28.1 (новая Clean-семантика в коде должна быть готова перед обновлением промпта).

---

### Story 28.7: Конфигурируемые лимиты + `Config.Validate`

**User Story:**
Как ralph-пользователь, я хочу иметь 4 конфигурируемых лимита в `config.yaml` (`review_session_failed_retry_limit=3`, `review_malformed_retry_limit=2`, `formatter_call_limit=1`, `filter_to_zero_escalation_limit=2`) с `Config.Validate` отклоняющим отрицательные значения, чтобы настраивать поведение Ralph под разные проекты.

**Acceptance Criteria:**

```gherkin
Scenario: 4 новых поля в Config (FR-C2-7)
  Given config.Config struct
  Then содержит:
    - ReviewSessionFailedRetryLimit int `yaml:"review_session_failed_retry_limit"` (default 3)
    - ReviewMalformedRetryLimit int `yaml:"review_malformed_retry_limit"` (default 2)
    - FormatterCallLimit int `yaml:"formatter_call_limit"` (default 1)
    - FilterToZeroEscalationLimit int `yaml:"filter_to_zero_escalation_limit"` (default 2)

Scenario: Defaults в config/defaults.yaml (FR-C2-7)
  Given config/defaults.yaml
  Then содержит 4 ключа со значениями 3/2/1/2 соответственно

Scenario: Config.Validate отклоняет отрицательные (FR-C2-8)
  Given Config с одним из лимитов < 0
  When Config.Validate вызвана
  Then возвращает error с substring имени поля (например "review_session_failed_retry_limit")

Scenario: Config.Validate принимает =0 (полезный режим)
  Given Config с FormatterCallLimit=0
  When Config.Validate вызвана
  Then nil error
  And семантика: formatter отключён, malformed → review retry без formatter

Scenario: Config.Validate принимает большие значения (без потолка)
  Given Config с любым лимитом = 1000
  When Config.Validate вызвана
  Then nil error

Scenario: Имплементационный контракт if count >= limit (FR-C2-8)
  Given лимит = 0
  When первая ошибка соответствующего типа
  Then halt сразу (count=0 >= 0 == true)
  And никакого retry

Scenario: 2 новых sentinel'а добавлены в errors_test table (FR-C2-13)
  Then config/errors_test.go sentinel unwrap test table содержит:
    - ErrReviewFormatBroken
    - ErrFilterToZeroLimitReached
```

**Technical Notes:**
- См. design v2.27 раздел «Валидация конфигурируемых лимитов», запись v2.26.
- Файлы: `config/config.go` (4 поля + Validate расширение), `config/config_test.go` (8+ тестов), `config/defaults.yaml`, `config/errors.go` (2 sentinel'а), `config/errors_test.go` (table extension).
- 8 тест-кейсов: 4 negative validation + 4 zero validation.

**Prerequisites:** Нет (фундамент для 28.3, 28.4, 28.5).

---

### Story 28.8: Метрики observability (3 Record-метода + 6 полей `RunMetrics`)

**User Story:**
Как ralph-оператор, я хочу видеть в `RunMetrics` 6 новых полей счётчиков и 3 Record-метода для observability C-2 fix flow (formatter calls, malformed retries, format broken halts, filter-to-zero escalations), чтобы отслеживать частоту и принимать решения о будущих улучшениях (например, миграция Hydra-хеша на нормализованный текст по триггеру `FormatterCallsTotal/TasksCompleted > 0.5 && TasksCompleted >= 10`).

**Acceptance Criteria:**

```gherkin
Scenario: 6 новых полей в RunMetrics (FR-C2-9)
  Given runner.RunMetrics struct
  Then содержит:
    - FormatterCallsTotal int
    - FormatterConsecutiveMax int (legacy, оставлен для forward-compat)
    - ReviewMalformedRetriesTotal int
    - ReviewSessionFailedTotal int
    - ReviewFormatBrokenHalts int
    - FilterToZeroEscalations int

Scenario: RecordFormatterCall(success bool)
  Given MetricsCollector
  When RecordFormatterCall(true) вызван
  Then FormatterCallsTotal++ в run-level
  And task-local formatterCallsForTask++

Scenario: RecordReviewMalformedRetry()
  Given MetricsCollector
  When RecordReviewMalformedRetry() вызван
  Then ReviewMalformedRetriesTotal++

Scenario: RecordFilterToZeroEscalation()
  Given MetricsCollector
  When RecordFilterToZeroEscalation() вызван
  Then FilterToZeroEscalations++

Scenario: FormatterConsecutiveMax doc-comment объясняет ограничение
  Given поле FormatterConsecutiveMax
  Then doc-comment содержит "at default FormatterCallLimit=1 this metric is always <=1. Becomes meaningful only when FormatterCallLimit>=2"

Scenario: Naming convention соблюдена (LOW #1 v2.16-review)
  Given per-task counters: formatterCallsForTask, malformedRetryCount, reviewSessionFailedCount, filterToZeroEscalationsForTask
  And run-level metrics: FormatterCallsTotal, FormatterConsecutiveMax, ReviewMalformedRetriesTotal, ReviewSessionFailedTotal, ReviewFormatBrokenHalts, FilterToZeroEscalations
  Then per-task: camelCase, *ForTask suffix
  And run-level: PascalCase, Total/Max/Halts suffix
```

**Technical Notes:**
- См. design v2.27 запись v2.6 (метрики), v2.13 (триггер), v2.25 (naming table).
- Файлы: `runner/metrics.go` (struct extension + 3 Record-методов), `runner/metrics_test.go` (тесты).
- НЕ меняем существующую `MetricsCollector` API (только добавляем новые методы).

**Prerequisites:** Нет (фундамент для 28.3, 28.5).

---

## Тесты — общие принципы

Все 8 stories вместе должны добавить **~35+ тестов** согласно плану миграции дизайна v2.27:
- ~13 unit-тестов (5 миграция существующих `TestDetermineReviewOutcome_*`, 2 новых `TestIsMarkerClean_*` и `TestDetermineReviewOutcome_HasCleanMarker_*`, 6 валидация Config).
- ~16 integration-тестов в `runner/runner_review_integration_test.go` (12 на Execute loop + 4 на промпт review).
- ~6 дополнительных под filter-to-zero (5 tests v2.17 + 1 metatest CounterIncrementedRegardlessOfAction).

Точные имена тестов и сценарии — в дизайн-документе раздел «План миграции тестов» и записи v2.14, v2.17, v2.20, v2.23, v2.24, v2.26.

---

## Связанные изменения за пределами C-2

**В составе этого epic'а** (D-2b — мелкое дополнение):
- Story 28.6 включает однострочный override в Prompt Invariants для distilled-knowledge shortcuts (D-2b из bug-report).

**После завершения Epic 28** — отдельные stories по другим багам:
- D-2a (~3-4ч) — вынести sub-agent prompts и LEARNINGS из inline в файлы (Volna 3).
- E-1a (~1ч) — снять условие `!worktreeChanged` для env-recovery (Volna 2).
- E-2a (~30мин) + E-2b (~2ч) — улучшение execute.md промпта + 7 универсальных env-паттернов (Volna 2).
- Backlog: E-1b, E-2c, D-2c, R-1.

---

## Reference

- Дизайн-документ Final v2.27: [docs/analysis/2026-04-25-c2-fix-design.md](../analysis/2026-04-25-c2-fix-design.md)
- Bug-report: [docs/analysis/2026-04-21-codelearnplatform-bugs-report.md](../analysis/2026-04-21-codelearnplatform-bugs-report.md)
- Связанные коммиты:
  - `5cab441` — D-1 fix (handleSpinning case "continue"+"prerequisite"), prerequisite чистота для C-2 fix.
  - `5c59d57` — Epic Recursive Decomposition Escalation (D.1-D.5), вводит escalation router который C-2 переиспользует.
  - `d745e01` — bug-report + design Final v2.27 (этот epic).
