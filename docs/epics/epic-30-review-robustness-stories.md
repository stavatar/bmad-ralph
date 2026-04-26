# Epic 30 — Review Robustness & Defense-in-Depth

**Status:** drafted
**Author:** Степан
**Date:** 2026-04-26
**Priority:** HIGH+MEDIUM
**Goal:** Усилить review-стадию Ralph через снижение размера промпта (D-2a), retry с подсказкой (D-2c) и блокировку clean при перегретом контексте (R-1).

---

## User Value

После закрытия эпика:
- Review-промпт снижен с 33 KB до ≤18 KB (FR6) — **truncation на больших diff'ах становится редким событием**, sub-agents успевают написать findings.
- Retry на пустом review-output (`failed_count=N/3`) сопровождается **подсказкой** в промпте, объясняющей причину и требуемый формат (FR7) — превращает бесполезный retry в осмысленный.
- Clean review при `fill_pct > 95%` **блокируется** через retry-on-fresh-session (FR8) — defense-in-depth слой против перегретого контекста, дополняющий C-2 fix архитектурно.

Результат: review-стадия Ralph более устойчива к большим diff'ам, длинным сессиям и accumulated learnings, не теряет findings из-за turn-budget exhaustion.

---

## PRD Coverage

| FR | Story | Severity | Bug ID |
|---|---|---|---|
| FR6 | 30-1 | HIGH | D-2a |
| FR7 | 30-2 | MEDIUM | D-2c |
| FR8 | 30-3 | MEDIUM | R-1 |

**Tech-spec source:** `docs/analysis/2026-04-21-codelearnplatform-bugs-report.md` секции «D-2», «R-1».

---

## Architecture Context

**Затрагиваемые модули:**
- `runner/prompts/review.md` — основной review prompt (D-2a уменьшение, D-2c retry hint)
- `runner/prompts/agents/*.md` — 5 sub-agent промптов (УЖЕ существуют после Epic 28-6, **расширяем содержимое**)
- `runner/runner.go:BuildAgentPromptsContent` — генерация **ссылок** вместо inline (D-2a)
- `runner/runner.go:Execute` — retry-логика с hint (D-2c)
- `runner/runner.go:RealReview` — fill_pct check (R-1)
- `runner/context.go` — fill_pct calculation (read-only, для R-1)
- `runner/metrics.go` — `HighFillPctReviewsTotal` метрика (R-1)

**Существующие инварианты (НЕ ломать):**
- Story 28-6 (review prompt rewrite) — точечная переделка 3 секций + snapshot guard 9 секций; D-2a уменьшает inline-блоки, **сохраняет структуру**
- Story 28-1 (DetermineReviewOutcome rewrite) — формула v2.26 `Failed = !Clean && !findingsNonEmpty`; R-1 предкатывает свою защиту перед существующей формулой
- Story 28-4 (failure types) — type 1/2/3 differentiation; D-2c добавляет hint только для type 1+3 retry path
- Story 28-7 (config limits) — `cfg.ReviewSessionFailedRetryLimit`, `cfg.FormatterCallLimit`; **расширяем** новыми полями
- Story 28-8 (metrics) — `RunMetrics`/`TaskMetrics`/`taskAccumulator` 3-tier структура

**Naming convention (v2.25):**
- Per-task: `retryHintInjectedForTask`, `highFillReviewsForTask`
- Run-level: `RetryHintInjectedTotal`, `HighFillPctReviewsTotal`, `HighFillPctRetriesTotal`

---

## Story Dependency Graph

```
Level 0 (foundation):
  30-1 (D-2a)   ←── independent
  30-3 (R-1)    ←── independent

Level 1 (extensions):
  30-2 (D-2c)   ←── depends on 30-1 (uses new prompt structure for hint placement)
```

Stories 30-1, 30-3 могут реализовываться параллельно. После merge 30-1 — 30-2.

**Параллельность с Epic 29:** Эпик 30 не зависит от Эпика 29 — могут реализовываться одновременно через два разных agent-teams pipeline'а.

---

## Stories

### Story 30-1: Sub-agent prompts → external files + LEARNINGS reference (D-2a)

**Status:** drafted
**Severity:** HIGH
**Estimate:** ~3-4 часа
**Dependencies:** Epic 28 — Story 28-6 (sub-agent prompts уже существуют как отдельные файлы)

#### User Story

As a Ralph user reviewing tasks with large diffs (≥500 LOC),
I want review prompt size reduced from 33 KB to ≤18 KB by externalizing sub-agent prompts and LEARNINGS,
So that Claude doesn't truncate sub-agent invocations due to turn-budget exhaustion, and review-findings.md is reliably written.

#### Acceptance Criteria

**AC-1 — главное изменение размера:** После рефакторинга `runner/prompts/review.md` + результат `BuildAgentPromptsContent` снижен с ~33 KB до **≤18 KB** при типовом diff'е.

**AC-2:** Sub-agent промпты в `runner/prompts/agents/*.md` (5 файлов: design-principles, implementation, quality, simplification, test-coverage) — **уже существуют** после Story 28-6. **Эта story** добавляет в каждый файл:
- Полный контент конкретного агента (детальные инструкции для роли)
- Снимет необходимость inline-инъекции через `__AGENT_PROMPTS__`

**AC-3:** `BuildAgentPromptsContent` (`runner/runner.go:419+`) переписана:
- Вместо inline-текста промпта генерирует **ссылки на файлы** в формате:
  ```
  Launch sub-agent X using prompt at: runner/prompts/agents/<name>.md
  (Read the file via Read tool, then invoke the agent with that prompt)
  ```
- Возвращаемый текст ≤2 KB (5 ссылок + краткий контекст), **не** inline-копия 5 промптов.

**AC-4:** В шаблоне `runner/prompts/review.md` блок `__LEARNINGS_CONTENT__` заменён на:
- Краткое предложение: «Consult `LEARNINGS.md` (project root) for accumulated patterns and constraints relevant to this task.»
- Claude использует Read tool по необходимости, не получает inline 200+ строк LEARNINGS.

**AC-5:** Размер итогового review prompt в snapshot тесте (`TestReviewPrompt_SizeUnderLimit`) — `< 20 KB`. Защита от регрессии.

**AC-6:** `TestBuildAgentPromptsContent_ReturnsReferences` — output содержит подстроку `runner/prompts/agents/` (ссылка), substring count = 5 (по одной ссылке на каждого агента), общий size ≤ 2 KB.

**AC-7:** `TestBuildAgentPromptsContent_NoInlinePromptText` — output **НЕ** содержит:
- Длинных substring'ов из старых inline-промптов (детектор: substring `## SCOPE` или `## Instructions` count = 0).
- Подразумевает sub-agent промпты лежат в файлах, не дублированы inline.

**AC-8:** `TestReviewPrompt_LearningsReplaced` — substring `__LEARNINGS_CONTENT__` отсутствует, substring `Consult LEARNINGS.md` присутствует.

**AC-9:** Регрессионный snapshot guard — Story 28-6 invariants сохранены: 9 unchanged sections + 3 modified sections (Clean Review Handling, Findings Write, Prompt Invariants).

**AC-10:** Файлы `runner/prompts/agents/*.md` каждый содержит:
- Существующий блок `## Constraints` (из Story 28-6, AC-5)
- **NEW:** Полный текст роли (≥50 строк инструкций для агента, специфика домена)
- **NEW:** Раздел `## Output Format` (как агент структурирует findings)

**AC-11:** `TestSubAgentPrompts_HaveFullRoleContent` — для каждого из 5 файлов: размер ≥ 3 KB, содержит секции `## Role`, `## Scope`, `## Instructions`, `## Output Format`, `## Constraints` (Constraints из 28-6).

**AC-12:** Integration `TestRealReview_PromptSizeBelowLimit` — реальный вызов `RealReview` через mock-Claude → проверка опций сессии (`opts.Prompt` / appended system prompt) → размер ≤ 20 KB.

**AC-13:** `go build ./...`, `go vet ./...`, `go test ./...` — PASS.

#### Tasks / Subtasks

- [ ] **T1:** Прочитать существующие `runner/prompts/agents/*.md` (5 файлов от 28-6) — увидеть текущий объём (только Constraints).
- [ ] **T2:** Прочитать существующий `BuildAgentPromptsContent` в `runner/runner.go` — понять inline-генерацию.
- [ ] **T3:** Расширить каждый из 5 sub-agent файлов: добавить полный контент роли (Role + Scope + Instructions + Output Format) — копия из текущего inline-блока в `BuildAgentPromptsContent` или из изначального Epic 4 источника.
- [ ] **T4:** Переписать `BuildAgentPromptsContent` чтобы возвращала ссылки + краткий контекст (≤ 2 KB).
- [ ] **T5:** В `runner/prompts/review.md` — заменить `__LEARNINGS_CONTENT__` блок на краткую ссылку.
- [ ] **T6:** Вычислить новый размер промпта (snapshot test).
- [ ] **T7:** Добавить тесты AC-5..AC-12 (5 unit + 1 integration).
- [ ] **T8:** Удалить тесты старых inline-промптов, если такие были.
- [ ] **T9:** `go build/vet/test` зелёные.

#### Dev Notes

**Production code change:** ~50-80 строк изменения в `BuildAgentPromptsContent` + ~5 файлов sub-agent prompts (расширение каждого, ~50-100 строк per file, итого ~300-500 строк нового контента).
**Tests:** ~150-200 строк (5 unit + 1 integration).

**Размер итогового промпта (расчёт):**
- Старый: ~15 KB main review.md + ~15 KB inline 5 sub-agents + ~3 KB LEARNINGS = ~33 KB
- Новый: ~12 KB main review.md (за вычетом inline) + ~2 KB ссылки + ~0.3 KB LEARNINGS pointer = **~14-18 KB**

**Связь с Story 28-6:** 28-6 создал `runner/prompts/agents/*.md` файлы и добавил `## Constraints` блоки. **Эта story** наполняет их полным контентом и переключает `BuildAgentPromptsContent` на ссылки.

**Cause #1 D-2 closure:** truncation на 33 KB промпте — основной двигатель D-2 (review-findings.md not created). После 30-1 размер ~14-18 KB → truncation становится редким событием.

---

### Story 30-2: Retry with hint when review yielded no findings (D-2c)

**Status:** drafted
**Severity:** MEDIUM
**Estimate:** ~1-2 часа
**Dependencies:** 30-1 (uses new prompt structure for hint placement)

#### User Story

As a Ralph user where review session crashed or produced no parseable output,
I want retry №2 and №3 to include an explicit hint about expected output format and common failure modes,
So that retry becomes meaningful (not "same prompt → same result"), and Claude has a clear path to success on subsequent attempts.

#### Acceptance Criteria

**AC-1:** В `runner/runner.go:Execute` retry-логика расширена: на retry №2 (`reviewSessionFailedCount == 1`) и №3 (`reviewSessionFailedCount == 2`) — к промпту добавляется **retry hint**.

**AC-2:** Retry hint текст (точно по bug-report «D-2c — retry с подсказкой»):
```
NOTE (retry attempt N/3): Previous attempt did not produce review-findings.md.
Possible reasons: turns budget exhausted, marker omission. Make sure to:
1. Write review-findings.md with either # No findings marker OR ### [SEVERITY] blocks.
2. Mark task [x] in sprint-tasks.md atomically with the marker.
3. Do NOT delete the file as final step.
```
Где `N/3` — текущая попытка из лимита `cfg.ReviewSessionFailedRetryLimit`.

**AC-3:** Hint вставляется через `opts.AppendSystemPrompt` (НЕ модификация основного review prompt — изоляция).

**AC-4:** Hint embed через `//go:embed prompts/review-retry-hint.md` (новый файл с template-text).

**AC-5:** Type 2 retry (malformed) **НЕ получает** этот hint (формат-фикс делает formatter session, Story 28-5). Hint только для type 1 (session crash) + type 3 (partial verdict).

**AC-6:** Per-task counter `retryHintsInjectedForTask` (naming v2.25).

**AC-7:** Run-level метрика `RetryHintInjectedTotal` в `RunMetrics` (как Story 28-8).

**AC-8:** `RecordRetryHintInjected()` — nil-safe entry point.

**AC-9:** `TestExecute_ReviewRetryHint_FirstFailure_NoHint` — на первой неудаче (`reviewSessionFailedCount == 1` после первого инкремента) hint **НЕ** вставлен (первый retry получает оригинальный промпт).

**Wait — re-thinking AC-9:** retry №2 means count == 1 after first increment. Hint вставляется на retry №2 и №3. Перепроверю: «retry №2 и №3» = на 2-й и 3-й попытках (после 1-го и 2-го failure). Конкретизация — после `reviewSessionFailedCount` инкремента до 1 — это 2-я попытка. Hint вставляется ВПЕРВЫЕ при `reviewSessionFailedCount == 1`. AC-9 reformulated:

**AC-9:** `TestExecute_ReviewRetryHint_FirstAttempt_NoHint` — на самой первой попытке review (counter==0 до инкремента) hint **НЕ** вставлен.

**AC-10:** `TestExecute_ReviewRetryHint_SecondAttempt_HintInjected` — после первого failure (counter==1 до второй попытки) — hint вставлен в `opts.AppendSystemPrompt`.

**AC-11:** `TestExecute_ReviewRetryHint_ThirdAttempt_HintInjected` — после второго failure (counter==2 до третьей попытки) — hint вставлен с правильным `attempt 3/3`.

**AC-12:** `TestExecute_ReviewRetryHint_Type2Malformed_NoHint` — type 2 (malformed) retry path не получает hint.

**AC-13:** `TestRetryHintPrompt_StructuralAnchors` — substring `Possible reasons`, `# No findings`, `### [SEVERITY]`, `Do NOT delete` присутствуют в `review-retry-hint.md`.

**AC-14:** `TestExecute_ReviewRetryHint_CounterRecorded` — после hint injection `RetryHintInjectedTotal` увеличен на 1.

**AC-15:** `go build ./...`, `go vet ./...`, `go test ./...` — PASS.

#### Tasks / Subtasks

- [ ] **T1:** Создать `runner/prompts/review-retry-hint.md` с точным текстом (поддержка `{{.Attempt}}` substitution для N/3).
- [ ] **T2:** Embed: `//go:embed prompts/review-retry-hint.md` → `retryHintTemplate string`.
- [ ] **T3:** Реализовать template substitution для `attempt N/3`.
- [ ] **T4:** В `runner.Execute` — после type 1/3 failure detection (Story 28-4 logic), перед следующей попыткой review, если `reviewSessionFailedCount >= 1` — внедрить hint через `opts.AppendSystemPrompt`.
- [ ] **T5:** Добавить per-task counter `retryHintsInjectedForTask`.
- [ ] **T6:** Добавить `RetryHintInjectedTotal` в `RunMetrics` + `RecordRetryHintInjected` в `MetricsCollector`.
- [ ] **T7:** Тесты AC-9..AC-14 (6 unit + 1 prompt-test).
- [ ] **T8:** `go build/vet/test` зелёные.

#### Dev Notes

**Production code change:** ~30-50 строк (Execute loop hint injection + counter wiring + metrics).
**Tests:** ~120-180 строк.

**Связь с Story 28-4 (failure types):** retry hint только для type 1+3 (session crash + partial verdict). Type 2 (malformed) использует отдельный formatter pipeline (Story 28-5).

**Связь с Story 30-1 (D-2a):** после уменьшения промпта до ~18 KB, hint в `AppendSystemPrompt` не создаёт truncation риск.

**Trigger from production:** изначально D-2c был backlog. Переведён в active по требованию пользователя.

---

### Story 30-3: Block clean review when fill_pct > 95% (R-1)

**Status:** drafted
**Severity:** MEDIUM
**Estimate:** ~2-3 часа
**Dependencies:** —

#### User Story

As a Ralph user where review session ran on a context-overflowed state (`fill_pct > 95%`),
I want clean verdict to be blocked (retry on fresh session OR escalation),
So that defects don't slip through review when context is overheated, providing defense-in-depth against C-2 capitulation pattern.

#### Acceptance Criteria

**AC-1:** Новый конфиг параметр `cfg.HighFillPctThreshold float64` (default 0.95 = 95%) в `config/config.go`.

**AC-2:** Новый конфиг `cfg.HighFillPctRetryLimit int` (default 1) — сколько раз retry на fresh session перед escalation.

**AC-3:** Validate в `config.Validate`:
- `HighFillPctThreshold` ∈ [0.0, 1.5] (1.5 потому что C-1 формула может выдать значения >100%)
- `HighFillPctRetryLimit ≥ 0`

**AC-4:** В `runner.RealReview` после `DetermineReviewOutcome` (если `result.Clean == true`) — проверка:
- Если `result.SessionMetrics != nil && fillPct(result.SessionMetrics) > cfg.HighFillPctThreshold`:
  - Лог `[review] high fill_pct on clean verdict, blocking acceptance` с полем `fill_pct=X.X%`
  - Возвращает `result` с **изменённым** `Clean=false`, `Failed=true` (треат как type 1).
  - Increment per-task counter `highFillRetriesForTask`.
  - Increment metric `HighFillPctReviewsTotal`.

**AC-5:** Если `highFillRetriesForTask >= cfg.HighFillPctRetryLimit` — escalation через filter-to-zero обвязку (Story 28-3) с new step name `"HIGH_FILL_PCT"`.

**AC-6:** `fillPct()` helper читает `result.SessionMetrics.CacheRead + CacheCreation + Input` относительно `cfg.ContextWindow`. Использует логику аналогичную `runner/context.go:EstimateMaxContextFill`, но **без** resume-multiplier (на свежей сессии без resume формула простая).

**AC-7:** Per-task counter `highFillRetriesForTask` в Execute loop.

**AC-8:** Run-level метрики (Story 28-8 pattern):
- `HighFillPctReviewsTotal` — общее число clean→Failed конверсий
- `HighFillPctRetriesTotal` — общее число retry на fresh session
- `HighFillPctEscalationHalts` — общее число halt'ов через escalation

**AC-9:** `RecordHighFillPctReview(retryTriggered bool)` — nil-safe entry point.

**AC-10:** `TestRealReview_FillPctAbove95_BlocksClean` — mock review с metrics → fill_pct=98% + clean=true → возвращается с `Clean=false, Failed=true`.

**AC-11:** `TestRealReview_FillPctBelow95_AcceptsClean` — fill_pct=80% + clean=true → возвращается as-is.

**AC-12:** `TestRealReview_FillPctMissing_AcceptsClean` — `SessionMetrics == nil` (parse failed) → возвращается as-is (не блокирует, т.к. неизвестно).

**AC-13:** `TestRealReview_FillPctRightAtThreshold_AcceptsClean` — fill_pct=95.0% (равно threshold, не больше) → accepts (boundary test).

**AC-14:** `TestExecute_HighFillPctRetry_RetriesOnFreshSession` — first attempt fill_pct=98% → retry called с пустым `ResumeSessionID` (fresh session).

**AC-15:** `TestExecute_HighFillPctRetry_LimitReached_Escalates` — retry лимит исчерпан → escalation через filter-to-zero обвязку, step name `"HIGH_FILL_PCT"`.

**AC-16:** `TestConfig_Defaults_R1` — defaults `HighFillPctThreshold=0.95`, `HighFillPctRetryLimit=1`.

**AC-17:** `TestConfig_Validate_R1Limits` — табличные кейсы valid/invalid threshold (e.g. `-0.1` invalid, `1.5` valid, `2.0` invalid) и retry limit.

**AC-18:** `go build ./...`, `go vet ./...`, `go test ./...` — PASS.

#### Tasks / Subtasks

- [ ] **T1:** Добавить `HighFillPctThreshold` + `HighFillPctRetryLimit` в `config.Config` + Default constants.
- [ ] **T2:** Добавить Validate'ы.
- [ ] **T3:** Реализовать `fillPct()` helper в `runner/context.go` (или `runner/runner.go`).
- [ ] **T4:** В `RealReview` — после `DetermineReviewOutcome` проверка fill_pct, конверсия Clean→Failed.
- [ ] **T5:** В `runner.Execute` — counter `highFillRetriesForTask`, retry-on-fresh-session логика.
- [ ] **T6:** Escalation путь через filter-to-zero обвязку (новый StepName="HIGH_FILL_PCT").
- [ ] **T7:** Метрики в `runner/metrics.go` + `RecordHighFillPctReview`.
- [ ] **T8:** Тесты AC-10..AC-17 (8 unit + integration).
- [ ] **T9:** `go build/vet/test` зелёные.

#### Dev Notes

**Production code change:** ~50-80 строк (config + Validate + helper + RealReview wiring + Execute counter + metrics).
**Tests:** ~250-300 строк.

**Связь с Story 28-1 (DetermineReviewOutcome):** R-1 layer **поверх** существующей формулы v2.26. Если 28-1 вернул Clean=true но fill_pct>95% — R-1 конвертирует в Failed=true (treat as type 1). Это defense-in-depth.

**Связь с Story 28-3 (filter-to-zero):** при исчерпании retry — escalation через ту же обвязку с step name `"HIGH_FILL_PCT"` (telemetry channel separation).

**Связь с C-2 fix архитектура:** C-2 fix v2.27 удалил resume для review (нет capitulation dynamics) → главный риск устранён. R-1 — defense-in-depth для остаточного риска (свежая сессия с большим diff'ом + распухший LEARNINGS → fill_pct может приблизиться к 95% даже без resume).

**Trigger from production:** изначально R-1 был backlog. Переведён в active по требованию пользователя.

**Альтернатива (Вариант C из bug-report — observability-only):** добавить только лог `WARNING: review accepted with high context fill` + метрику без блокировки. **Не выбрана** — пользователь выбрал полный фикс с блокировкой.

---

## Order of Implementation

**Параллельная фаза (Level 0):**
- 30-1 (D-2a) — independent, ~3-4ч
- 30-3 (R-1) — independent, ~2-3ч

**После 30-1 merge (Level 1):**
- 30-2 (D-2c) — depends on 30-1, ~1-2ч

**Total estimate:** ~6-9 часов работы команды (3 stories через agent-teams pipeline).

**Параллельность с Epic 29:** не пересекаются по файлам (Epic 29 затрагивает env-detect, git, execute.md; Epic 30 — review-stage модули). Могут идти одновременно.

---

## Acceptance: Closing Bug Report Items

После закрытия эпика:

| Bug | Status |
|---|---|
| **D-2a** | ✅ Closed by Story 30-1 |
| **D-2c** | ✅ Closed by Story 30-2 |
| **R-1** | ✅ Closed by Story 30-3 |

После merge всех 3 stories: запустить ralph на `E:/Projects/codeLearnPlatform` для smoke-test (review prompt < 20 KB, retry hint должен сработать на synthetic test, R-1 блокировка должна сработать на synthetic high-fill scenario).

---

## Final Resolution

После закрытия Эпика 29 + Эпика 30:

| Bug | Status (post-Epic-30) |
|---|---|
| C-2 | ✅ Closed (Epic 28) |
| C-1 | ✅ Closed автоматически с C-2 |
| D-1 | ✅ Closed (commit 5cab441) |
| D-2 (a) | ✅ Closed by Story 30-1 |
| D-2 (b) | ✅ Closed by Story 28-6 |
| D-2 (c) | ✅ Closed by Story 30-2 |
| E-1 (a) | ✅ Closed by Story 29-1 |
| E-1 (b) | ✅ Closed by Story 29-4 |
| E-2 (a) | ✅ Closed by Story 29-2 |
| E-2 (b) | ✅ Closed by Story 29-3 |
| E-2 (c) | ✅ Closed by Story 29-5 |
| R-1 | ✅ Closed by Story 30-3 |

**Все 7 исходных багов из bug-report 2026-04-21 закрыты.**
