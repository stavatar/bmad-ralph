# План реализации: снижение false positive в review pipeline

**Дата:** 2026-03-10
**Входные документы:**
- Исследование: `docs/research/fp-classification-universal.md`
- GAP-анализ аналитика: `docs/research/fp-gap-analysis.md`
- Архитектура от архитектора: `docs/research/fp-architecture.md`

---

## 1. Синтез выводов аналитика и архитектора

### 1.1 Где согласны (100% совпадение)

| Тема | Позиция обоих |
|------|---------------|
| Двухфазная верификация (Phase A deterministic + Phase B judgment) | Замена текущей секции Verification (стр. 43-57) на 5-check protocol |
| Default bias → CONFIRMED | Explicit правило: "When uncertain, classify as CONFIRMED" |
| Scope-decoupled verification | "A finding is NOT false positive just because it is unrelated to AC" |
| Few-shot: 4 примера, language-agnostic | CONFIRMED bug, FP scope, FP mischaracterization, UNCERTAIN→CONFIRMED |
| Checklist (PASS/FAIL), не CoT | Исследования [6], [9], [14] единогласны |
| Минимальная persona | ScienceDirect [9]: persona → overcorrection |
| Отказ от numeric confidence | ECE 0.108-0.427 — некалиброван [15] |
| Фаза 1 = review.md only | Нет изменений Go-кода в P0 |
| UNCERTAIN НЕ вводить как отдельную категорию | Обработка через default bias rule в промпте |
| Anti-patterns inline в review.md | Не в `.claude/rules/fp-patterns.md` |
| Few-shot inline в review.md | Не в отдельном файле |

### 1.2 Где расходятся

| Тема | Аналитик | Архитектор | Решение |
|------|----------|------------|---------|
| **Фазирование Anti-Pattern Catalog** | P1 (отдельная фаза 2) | Рекомендует объединить с Фазой 1, т.к. один файл | **Объединить** — anti-pattern catalog (~15 строк) в том же файле, что и verification protocol. Отдельная story не оправдана |
| **Severity mapping в Check 5** | Предлагает 3 уровня (HIGH/MEDIUM/LOW) | Предлагает 4 уровня (CRITICAL/HIGH/MEDIUM/LOW) — приведение в соответствие с текущей системой | **4 уровня** — текущая система использует 4 уровня (review.md стр. 62-69), Check 5 должен быть согласован |
| **Placement Anti-Pattern Catalog** | После Severity Assignment (секция 5) | Также после Severity Assignment | **Согласие** — но уточнение: перед False Positive Exclusion (стр. 73) |
| **Counterfactual question** | P1 отдельное изменение | Часть Check 5 в Фазе 1 | **Часть Check 5** — counterfactual уже встроен в Check 5 по обоим документам |
| **FP stats в review-findings.md** | Не предлагает | Предлагает `<!-- fp_stats: total=N confirmed=M fp=K -->` как Фаза 4 | **Defer** — требует Go-код changes, отложить в backlog |
| **Порядок Фаз 3 vs 1** | Фаза 3 независима, можно параллельно | Рекомендует после Фазы 1 (safety net сначала) | **После Фазы 1** — verification protocol = safety net; scope guard = усиление detection |

### 1.3 Итоговый порядок фаз

```
Фаза 1 (P0, единая story):
  - Structured Verification Protocol (Phase A + Phase B)
  - Classification Rule (default bias + scope decoupling)
  - Few-shot Examples (4 language-agnostic)
  - Anti-Pattern Catalog
  → Файл: runner/prompts/review.md
  → Тесты: runner/prompt_test.go

Фаза 2 (P2, отдельная story):
  - Scope guard переформулировка в 5 суб-агентах
  → Файлы: runner/prompts/agents/{quality,implementation,simplification,design-principles,test-coverage}.md
  → Тесты: runner/prompt_test.go

Фаза 3 (P3, backlog):
  - FP feedback loop (.claude/rules/fp-patterns.md)
  - FP stats metrics в Go-коде
```

---

## 2. Фаза 1 — Verification Protocol (P0)

### 2.1 Scope

Замена секции `## Verification` (строки 43-57 в `runner/prompts/review.md`) на `## Verification Protocol` (~65 строк) + новая секция `## Anti-Pattern Catalog` (~15 строк) перед `## False Positive Exclusion`.

### 2.2 Файлы

| Файл | Тип изменения |
|------|---------------|
| `runner/prompts/review.md` | Замена секции Verification (стр. 43-57) + новая секция Anti-Pattern Catalog (после Severity Assignment) |
| `runner/prompt_test.go` | Новые assertions для verification protocol content |

### 2.3 Конкретные изменения в review.md

**УДАЛИТЬ** (строки 43-57):
```markdown
## Verification

After all sub-agents report, you MUST verify EACH finding independently.

For every finding reported by a sub-agent:
1. Read the actual source code at the location cited by the finding
2. Check whether the claimed issue actually exists in the code
3. Determine if the issue is a real problem or a false alarm

Classify each finding as exactly one of:
- **CONFIRMED** — the issue is verified to exist in the code and is a real problem
- **FALSE POSITIVE** — the issue does not actually exist, or is not a problem in context

Every finding MUST be classified. Do not skip verification for any finding.
```

**ВСТАВИТЬ** на место удалённого:

```markdown
## Verification Protocol

After all sub-agents report, you MUST verify EACH finding independently.
Apply the checks below IN ORDER. Stop at the first FAIL — classify as FALSE POSITIVE immediately.

### Phase A: Deterministic Checks

**Check 1: Existence (auto-fail if NO)**
Read the source file at the location cited by the finding.
- Code exists and matches the finding's description → PASS
- Code exists but finding mischaracterizes it → FAIL → FALSE POSITIVE
- File or line does not exist → FAIL → FALSE POSITIVE

**Check 2: Scope (auto-fail if NO)**
Was the code at the cited location changed in the current diff?
- YES, code was added or modified → PASS
- NO, but code in the diff directly calls/uses the flagged code → PASS (transitive)
- NO, pre-existing code unrelated to diff → FAIL → FALSE POSITIVE

**Check 3: Uniqueness**
Does this finding duplicate another finding already verified?
- Unique finding → PASS
- Duplicate of an already-classified finding → FAIL → FALSE POSITIVE

### Phase B: Judgment Checks (only if Phase A passed)

**Check 4: Technical Accuracy**
Does the finding correctly identify a real issue in the code?
- Bug, vulnerability, missing handling, real violation → PASS
- Mischaracterization or subjective preference → FAIL → FALSE POSITIVE

**Check 5: Counterfactual Impact**
If this finding is ignored, what is the consequence?
- Data loss, security breach, system crash → CONFIRMED (CRITICAL)
- Significant bug, correctness problem → CONFIRMED (HIGH)
- Maintainability degradation, DRY/SRP violation → CONFIRMED (MEDIUM)
- Minor readability or style improvement → CONFIRMED (LOW)
- No practical consequence → FALSE POSITIVE

### Classification Rule

CRITICAL: When uncertain about Check 4 or Check 5, classify as CONFIRMED,
not FALSE POSITIVE. A real finding lost to false classification is
unrecoverable. An over-reported finding will be filtered in the next
review cycle.

A finding is NOT false positive just because it is unrelated to acceptance
criteria. Bugs, error handling gaps, and design violations are real
problems regardless of task requirements.

### Examples

**Example 1 — CONFIRMED (bug in new code):**
Finding: "Return value from data read operation silently discarded"
Location: source_file.ext:42
Check 1: Code `_ = readData(path)` exists at line 42 → PASS
Check 2: Line 42 is in the diff → PASS
Check 3: No duplicate → PASS
Check 4: Discarded error masks failures → real issue → PASS
Check 5: On error, data is empty → downstream crash → CONFIRMED (HIGH)

**Example 2 — FALSE POSITIVE (scope):**
Finding: "Test lacks assertion on error message content"
Location: tests/module_test.ext:200
Check 1: Test exists → PASS
Check 2: Line 200 NOT modified in diff → FAIL
→ FALSE POSITIVE (pre-existing code)

**Example 3 — FALSE POSITIVE (mischaracterization):**
Finding: "Function violates single responsibility (>50 lines)"
Location: core/config.ext:100-180
Check 1: Function exists → PASS
Check 2: Only 2 lines added, function pre-existing → PASS (transitive)
Check 3: No duplicate → PASS
Check 4: Function performs ONE task (validation). Length from field count,
  not multiple responsibilities → FAIL (mischaracterization)
→ FALSE POSITIVE

**Example 4 — UNCERTAIN → CONFIRMED:**
Finding: "Concurrent write to shared collection without lock"
Location: engine/pool.ext:67
Check 1: Write `results[name] = value` exists → PASS
Check 2: Line 67 in diff → PASS
Check 3: No duplicate → PASS
Check 4: Real if collection accessed from multiple threads → UNCERTAIN
Check 5: Race condition → potential data corruption → HIGH impact
→ CONFIRMED (uncertain defaults to confirmed)
```

**ВСТАВИТЬ** новую секцию после `## Severity Assignment` (после строки 69, перед `## False Positive Exclusion`):

```markdown
---

## Anti-Pattern Catalog

DO NOT classify as FALSE POSITIVE if:
- Finding is about code that IS in the diff (even if unrelated to AC)
- Finding is about missing error handling in new code
- Finding is about doc comment that does not match actual behavior
- Finding is about duplication between files modified in the diff
- Finding is about missing test for newly added functionality

VALID FALSE POSITIVE only if:
- Cited file or line does not exist (hallucination)
- Code at cited location was NOT modified in the diff
- Finding duplicates another finding from the same agent
- Problem is already fixed elsewhere in the diff
- Finding mischaracterizes what the code actually does
```

### 2.4 Оценка размера промпта

| Компонент | До | После |
|-----------|-----|-------|
| Verification секция | ~14 строк / ~200 токенов | ~65 строк / ~850 токенов |
| Anti-Pattern секция | 0 | ~15 строк / ~200 токенов |
| Остальные секции | ~163 строк / ~2200 токенов | ~163 строк / ~2200 токенов |
| **Итого review.md** | **~177 строк / ~2400 токенов** | **~243 строк / ~3250 токенов** |
| **Дельта** | — | **+66 строк / +850 токенов (+35%)** |

+850 токенов приемлемо: system prompt — малая доля context window. Динамический контент (`__TASK_CONTENT__`, `__RALPH_KNOWLEDGE__`, `__LEARNINGS_CONTENT__`) обычно 2000-5000 токенов.

### 2.5 Тестирование

**Unit тесты** в `runner/prompt_test.go`:

| # | Assertion | Что проверяет |
|---|-----------|---------------|
| 1 | `strings.Contains(prompt, "Phase A: Deterministic Checks")` | Наличие Phase A |
| 2 | `strings.Contains(prompt, "Phase B: Judgment Checks")` | Наличие Phase B |
| 3 | `strings.Contains(prompt, "Check 1: Existence")` | Check 1 |
| 4 | `strings.Contains(prompt, "Check 2: Scope")` | Check 2 |
| 5 | `strings.Contains(prompt, "Check 3: Uniqueness")` | Check 3 |
| 6 | `strings.Contains(prompt, "Check 4: Technical Accuracy")` | Check 4 |
| 7 | `strings.Contains(prompt, "Check 5: Counterfactual Impact")` | Check 5 |
| 8 | `strings.Contains(prompt, "classify as CONFIRMED")` | Default bias |
| 9 | `strings.Contains(prompt, "not FALSE POSITIVE")` | Default bias (negative) |
| 10 | `strings.Contains(prompt, "unrelated to acceptance")` | Scope decoupling |
| 11 | `strings.Count(prompt, "Example") >= 4` | 4 few-shot примера |
| 12 | `strings.Contains(prompt, "source_file.ext")` | Language-agnostic примеры |
| 13 | `strings.Contains(prompt, "DO NOT classify as FALSE POSITIVE if")` | Anti-pattern positive list |
| 14 | `strings.Contains(prompt, "VALID FALSE POSITIVE only if")` | Anti-pattern negative list |
| 15 | `!strings.Contains(prompt, "UNCERTAIN")` в Classification output (нет UNCERTAIN как категории) | Бинарная классификация |
| 16 | `strings.Contains(prompt, "MUST NOT modify source code")` | Инвариант сохранён |

**Negative assertions** (language-agnostic guard):
| # | Assertion | Что проверяет |
|---|-----------|---------------|
| 17 | `!strings.Contains(prompt, "os.ReadFile")` | Нет Go-специфики |
| 18 | `!strings.Contains(prompt, "runner/runner.go")` | Нет Go-специфики |
| 19 | `!strings.Contains(prompt, ".py")` в примерах | Нет Python-специфики |
| 20 | `!strings.Contains(prompt, ".js")` в примерах | Нет JS-специфики |

**Ручное интеграционное тестирование:**
- Запустить review 3-5 stories с новым промптом
- Записать: total sub-agent findings, CONFIRMED count, FP count
- Сравнить с baseline (75-80% FP rate)
- Целевое значение: <35% FP rate

### 2.6 Acceptance Criteria

| # | AC | Метод верификации |
|---|----|-------------------|
| AC1 | Секция `## Verification Protocol` заменяет `## Verification` | `strings.Contains(prompt, "Verification Protocol")` |
| AC2 | Phase A содержит 3 deterministic checks (Existence, Scope, Uniqueness) | Unit assertions на Check 1-3 |
| AC3 | Phase B содержит 2 judgment checks (Technical Accuracy, Counterfactual Impact) | Unit assertions на Check 4-5 |
| AC4 | Classification Rule содержит default bias (CONFIRMED, not FALSE POSITIVE) | Unit assertion |
| AC5 | Classification Rule содержит scope-decoupled statement | Unit assertion |
| AC6 | 4 few-shot примера, все language-agnostic | Unit assertions на count + `source_file.ext` |
| AC7 | Anti-Pattern Catalog содержит DO NOT и VALID FP списки | Unit assertions |
| AC8 | Check 5 использует 4-уровневую severity (CRITICAL/HIGH/MEDIUM/LOW) | Unit assertion |
| AC9 | Формат findings (5 полей) не изменён | Existing prompt_test.go assertions pass |
| AC10 | Prompt Invariants не изменены | Existing assertions pass |
| AC11 | Нет language-specific конструкций в промпте | Negative assertions |
| AC12 | Go-код не изменён (только .md файлы) | `git diff --name-only` — only `.md` и `_test.go` |

### 2.7 Go-код: изменений НЕ требуется

| Компонент | Почему без изменений |
|-----------|---------------------|
| `config.AssemblePrompt` | Новые секции — статический текст, placeholders не добавляются |
| `TemplateData` | Нет новых `{{if}}` conditionals |
| `DetermineReviewOutcome` | Формат findings файла не меняется |
| `findingSeverityRe` / `findingAgentRe` | Regex парсинга не затронут |
| `FilterBySeverity` / `TruncateFindings` | Severity levels те же (CRITICAL/HIGH/MEDIUM/LOW) |
| `ProgressiveParams` | Алгоритм progressive review не затронут |
| `ReviewResult` / `ReviewFinding` | Structs не меняются |

---

## 3. Фаза 2 — Scope Guard в суб-агентах (P2)

### 3.1 Scope

Переформулировка scope guard instruction с negative на positive verification step в 5 файлах суб-агентов.

### 3.2 Файлы

| Файл | Строка | Тип изменения |
|------|--------|---------------|
| `runner/prompts/agents/quality.md` | Instructions, пункт 1 (строка 27) | Замена формулировки |
| `runner/prompts/agents/implementation.md` | Instructions, пункт 1 (строка 26) | Замена формулировки |
| `runner/prompts/agents/simplification.md` | Instructions, пункт 1 | Замена формулировки |
| `runner/prompts/agents/design-principles.md` | Instructions, пункт 1 | Замена формулировки |
| `runner/prompts/agents/test-coverage.md` | Instructions, пункт 1 | Замена формулировки |
| `runner/prompt_test.go` | Assertions | Новые + обновлённые |

### 3.3 Конкретные изменения

**УДАЛИТЬ** во всех 5 файлах:
```
1. Review ONLY the diff (changes for the current task). Do NOT criticize pre-existing code that was not modified in this task.
```

**ВСТАВИТЬ** во всех 5 файлах:
```
1. Before reporting a finding, verify the code at the cited location was CHANGED in the current diff. If the code is unchanged, do NOT report it.
```

### 3.4 Тестирование

| # | Assertion | Файл |
|---|-----------|------|
| 1 | `strings.Contains(prompt, "verify the code at the cited location was CHANGED")` | Все 5 агентов |
| 2 | `!strings.Contains(prompt, "Do NOT criticize pre-existing")` | Все 5 агентов (старая формулировка удалена) |

### 3.5 Acceptance Criteria

| # | AC |
|---|----|
| AC1 | Все 5 суб-агентов содержат positive verification step формулировку |
| AC2 | Старая negative формулировка "Do NOT criticize pre-existing" удалена из всех 5 файлов |
| AC3 | Тесты проходят для всех 5 агентов |
| AC4 | Transitive scope сохранён в review.md (Check 2: "directly calls/uses the flagged code → PASS") |

### 3.6 Зависимости

Рекомендуется после Фазы 1: Verification Protocol в review.md = safety net для scope violations, которые проскочат через суб-агентов. Фаза 2 = усиление detection layer.

---

## 4. Фаза 3 — FP Feedback Loop (P3, backlog)

### 4.1 Scope

Создание механизма долгосрочной калибровки через curation отклонённых findings.

### 4.2 Компоненты

| Компонент | Описание |
|-----------|----------|
| `.claude/rules/fp-patterns.md` | Файл с паттернами повторяющихся FP — пополняется вручную |
| `runner/prompts/review.md` | FP stats comment line instruction |
| `runner/runner.go` | Новый regex для `fp_stats` parsing |
| `runner/metrics.go` | FP count metric в `RunMetrics` |

### 4.3 Почему в backlog

1. Требует изменений Go-кода (parser, metrics) — выходит за рамки prompt-only changes
2. Требует ручной curation — workflow ещё не определён
3. Зависит от стабилизации Фазы 1 — нужен baseline для измерения эффекта
4. Требует FP counting metric для программатической оценки

---

## 5. Решения по спорным вопросам

### 5.1 UNCERTAIN category: НЕ вводить

**Решение:** UNCERTAIN обрабатывается через default bias rule в промпте, а не через Go-код.

**Обоснование:**
- Введение UNCERTAIN потребует изменений в `DetermineReviewOutcome` (новый regex), `ReviewFinding` (новый status), `FilterBySeverity` (как фильтровать?)
- UNCERTAIN → CONFIRMED — правило промпта. LLM выдаёт CONFIRMED, Go-код видит только CONFIRMED/FALSE POSITIVE
- Минимизация Go-изменений = минимизация regression risk
- CMU SEI [4] предлагает UNCERTAIN для человеческого escalation; в autonomous pipeline escalation невозможен

### 5.2 Few-shot примеры: inline

**Решение:** 4 примера inline в секции `### Examples` внутри `## Verification Protocol`.

**Обоснование:**
- 4 примера = ~400 токенов — незначительный overhead
- Отдельный файл потребовал бы: (a) новый файл `runner/prompts/examples.md`, (b) новый `__EXAMPLES__` placeholder, (c) изменение `AssemblePrompt` pipeline — несоразмерная сложность
- Исследования [6] показывают: 3-4 примеров достаточно, больше = diminishing returns

### 5.3 Anti-pattern catalog: inline

**Решение:** Inline в review.md, сразу после `## Severity Assignment`, перед `## False Positive Exclusion`.

**Обоснование:**
- Anti-patterns — часть verification protocol, не project rules
- `.claude/rules/` содержит паттерны из code review ralph (testing patterns, error patterns, etc.) — другой семантический scope
- 15 строк — минимальный overhead
- Отдельный файл потребовал бы injection через `--append-system-prompt` или новый placeholder

### 5.4 Numeric confidence vs categorical PASS/FAIL

**Решение:** Categorical PASS/FAIL с sequential early termination.

**Обоснование:**
- LLM confidence scores крайне некалиброваны: ECE 0.108-0.427 [15]
- Weighted formula (`confidence = existence × 0.30 + scope × 0.25 + ...`) создаёт иллюзию precision с arbitrary weights
- Sequential PASS/FAIL с early termination:
  - Проще для LLM (бинарный выбор на каждом шаге)
  - Раннее прекращение экономит tokens
  - Детерминированные checks (Phase A) не нуждаются в confidence scoring

---

## 6. Риски и митигация

| # | Риск | Вероятность | Impact | Митигация |
|---|------|------------|--------|-----------|
| R1 | Увеличенный промпт (+850 токенов) снижает instruction following | Низкая | Средний | +850 — малый % от context window. Мониторинг: clean review rate не должен упасть |
| R2 | Default bias к CONFIRMED увеличивает noise (больше findings) | Средняя | Низкий | Progressive review severity filtering обрезает low-severity. MaxFindings budget ограничивает количество |
| R3 | Few-shot examples создают anchoring bias (LLM копирует примеры) | Низкая | Средний | 4 примера покрывают разные сценарии (TP, FP-scope, FP-accuracy, UNCERTAIN→CONFIRMED). Мониторинг: diversity findings |
| R4 | Early termination ("Stop at first FAIL") — ошибочный FAIL на Check 1 подавляет valid finding | Низкая | Средний | Check 1 (Existence) — детерминированный (код либо существует, либо нет). Ошибочный FAIL маловероятен |
| R5 | "No practical consequence" в Check 5 — LLM считает DRY violation "no consequence" | Средняя | Средний | Explicit listing: "Maintainability degradation, DRY/SRP violation → CONFIRMED (MEDIUM)" |
| R6 | Anti-pattern lists воспринимаются как исчерпывающие — FP-паттерн не в списке не классифицируется | Низкая | Низкий | Формулировка "only if" не является "only and exclusively if". Classification Rule — primary, anti-patterns — supplementary |
| R7 | Scope guard переформулировка снижает recall (агенты пропускают transitive issues) | Низкая | Средний | Новая формулировка аналогична старой по семантике. Transitive scope обработан в Check 2 оркестратора |
| R8 | Нет программатического измерения FP rate | — | Высокий | Interim: manual review. Фаза 3: FP counting metric в RunMetrics |

---

## 7. Метрики

### 7.1 Baseline (до изменений)

| Метрика | Текущее значение | Источник |
|---------|-----------------|----------|
| FP rate | 75-80% | Manual observation |
| Scope-violation FP | Не измеряется | — |
| Repeat FP rate | Не измеряется | — |
| Confirmed accuracy | Не измеряется | — |

### 7.2 Целевые значения (после Фазы 1)

| Метрика | Цель | Метод измерения |
|---------|------|-----------------|
| FP rate | <35% | Manual sample: 10 stories post-change |
| Scope-violation FP | <5% | FP by scope / total FP (manual) |
| Confirmed accuracy | >85% | Human review of confirmed findings (sample 20 findings) |
| Clean review rate | Не ниже текущего | Из RunMetrics (автоматически) |

### 7.3 Метод измерения

**До Фазы 3 (нет Go-кода для counting):**
- Manual review session logs (raw output содержит все sub-agent findings)
- Подсчёт: total sub-agent findings vs CONFIRMED vs FP
- Sample: 10 stories для статистической значимости

**После Фазы 3:**
- `<!-- fp_stats: total=N confirmed=M fp=K -->` в review-findings.md
- Автоматический парсинг в `DetermineReviewOutcome`
- Метрика в `RunMetrics`: FPRate, ConfirmedCount, FPCount

### 7.4 Индустриальные benchmarks для сравнения

| Система | FP metric | Источник |
|---------|-----------|----------|
| Tencent hybrid | 94-98% FP elimination | [11] |
| ZeroFalse | F1 0.912-0.955 | [13] |
| Sifting the Noise | FP rate >92% → 6.3% | [12] |
| LLM4PFA | accuracy 93-94% | [6] |
| Propel | <20% dismissed | [1] |

---

## 8. Инварианты (что НЕЛЬЗЯ менять)

| # | Инвариант | Проверка |
|---|-----------|----------|
| I1 | "MUST NOT modify source code" | prompt_test.go assertion |
| I2 | Формат findings: `### [SEVERITY] Description` + 5 полей | findingSeverityRe / findingAgentRe парсинг |
| I3 | Classification: CONFIRMED / FALSE POSITIVE (бинарная) | Нет UNCERTAIN в выходном формате |
| I4 | Severity: CRITICAL/HIGH/MEDIUM/LOW | SeverityLevel constants |
| I5 | Clean review → mark [x] + clear findings (atomic) | Clean Review Handling секция |
| I6 | Mutation asymmetry: review writes findings/tasks/lessons ONLY | Prompt Invariants секция |
| I7 | Промпты language-agnostic | Negative assertions на Go/Python/JS |

---

## 9. Итоговый draft промпта

Полный текст новой секции Verification Protocol для review.md, ready to paste.
Заменяет строки 43-57 текущего файла.

```markdown
## Verification Protocol

After all sub-agents report, you MUST verify EACH finding independently.
Apply the checks below IN ORDER. Stop at the first FAIL — classify as FALSE POSITIVE immediately.

### Phase A: Deterministic Checks

**Check 1: Existence (auto-fail if NO)**
Read the source file at the location cited by the finding.
- Code exists and matches the finding's description → PASS
- Code exists but finding mischaracterizes it → FAIL → FALSE POSITIVE
- File or line does not exist → FAIL → FALSE POSITIVE

**Check 2: Scope (auto-fail if NO)**
Was the code at the cited location changed in the current diff?
- YES, code was added or modified → PASS
- NO, but code in the diff directly calls/uses the flagged code → PASS (transitive)
- NO, pre-existing code unrelated to diff → FAIL → FALSE POSITIVE

**Check 3: Uniqueness**
Does this finding duplicate another finding already verified?
- Unique finding → PASS
- Duplicate of an already-classified finding → FAIL → FALSE POSITIVE

### Phase B: Judgment Checks (only if Phase A passed)

**Check 4: Technical Accuracy**
Does the finding correctly identify a real issue in the code?
- Bug, vulnerability, missing handling, real violation → PASS
- Mischaracterization or subjective preference → FAIL → FALSE POSITIVE

**Check 5: Counterfactual Impact**
If this finding is ignored, what is the consequence?
- Data loss, security breach, system crash → CONFIRMED (CRITICAL)
- Significant bug, correctness problem → CONFIRMED (HIGH)
- Maintainability degradation, DRY/SRP violation → CONFIRMED (MEDIUM)
- Minor readability or style improvement → CONFIRMED (LOW)
- No practical consequence → FALSE POSITIVE

### Classification Rule

CRITICAL: When uncertain about Check 4 or Check 5, classify as CONFIRMED,
not FALSE POSITIVE. A real finding lost to false classification is
unrecoverable. An over-reported finding will be filtered in the next
review cycle.

A finding is NOT false positive just because it is unrelated to acceptance
criteria. Bugs, error handling gaps, and design violations are real
problems regardless of task requirements.

### Examples

**Example 1 — CONFIRMED (bug in new code):**
Finding: "Return value from data read operation silently discarded"
Location: source_file.ext:42
Check 1: Code `_ = readData(path)` exists at line 42 → PASS
Check 2: Line 42 is in the diff → PASS
Check 3: No duplicate → PASS
Check 4: Discarded error masks failures → real issue → PASS
Check 5: On error, data is empty → downstream crash → CONFIRMED (HIGH)

**Example 2 — FALSE POSITIVE (scope):**
Finding: "Test lacks assertion on error message content"
Location: tests/module_test.ext:200
Check 1: Test exists → PASS
Check 2: Line 200 NOT modified in diff → FAIL
→ FALSE POSITIVE (pre-existing code)

**Example 3 — FALSE POSITIVE (mischaracterization):**
Finding: "Function violates single responsibility (>50 lines)"
Location: core/config.ext:100-180
Check 1: Function exists → PASS
Check 2: Only 2 lines added, function pre-existing → PASS (transitive)
Check 3: No duplicate → PASS
Check 4: Function performs ONE task (validation). Length from field count,
  not multiple responsibilities → FAIL (mischaracterization)
→ FALSE POSITIVE

**Example 4 — UNCERTAIN → CONFIRMED:**
Finding: "Concurrent write to shared collection without lock"
Location: engine/pool.ext:67
Check 1: Write `results[name] = value` exists → PASS
Check 2: Line 67 in diff → PASS
Check 3: No duplicate → PASS
Check 4: Real if collection accessed from multiple threads → UNCERTAIN
Check 5: Race condition → potential data corruption → HIGH impact
→ CONFIRMED (uncertain defaults to confirmed)
```

Новая секция Anti-Pattern Catalog (вставляется после `## Severity Assignment`, перед `## False Positive Exclusion`):

```markdown
---

## Anti-Pattern Catalog

DO NOT classify as FALSE POSITIVE if:
- Finding is about code that IS in the diff (even if unrelated to AC)
- Finding is about missing error handling in new code
- Finding is about doc comment that does not match actual behavior
- Finding is about duplication between files modified in the diff
- Finding is about missing test for newly added functionality

VALID FALSE POSITIVE only if:
- Cited file or line does not exist (hallucination)
- Code at cited location was NOT modified in the diff
- Finding duplicates another finding from the same agent
- Problem is already fixed elsewhere in the diff
- Finding mischaracterizes what the code actually does
```

---

## 10. Совместимость с существующими механизмами

| Механизм | Совместимость | Примечание |
|----------|---------------|------------|
| Progressive Review (ProgressiveParams) | Полная | Verification Protocol работает внутри каждого cycle; progressive filtering — после classification |
| Incremental Review (IncrementalDiff) | Полная | 5 checks применимы к любому diff |
| Knowledge Injection (RALPH_KNOWLEDGE, LEARNINGS_CONTENT) | Полная | Verification Protocol использует knowledge неявно при Check 4 |
| Hydra Detection | Улучшение | Меньше FP → findings count точнее → hydra detection корректнее |
| MaxFindings Budget | Полная | Budget обрезает output после classification, не саму classification |
| MinSeverityLabel Filter | Полная | Severity levels не меняются (CRITICAL/HIGH/MEDIUM/LOW) |
| Template Variables | Полная | Новые секции — static text, нет новых `{{if}}` или placeholders |

---

## 11. Checklist для имплементатора

### Фаза 1 (один PR)

- [ ] Заменить секцию `## Verification` (строки 43-57) в `runner/prompts/review.md` на `## Verification Protocol`
- [ ] Вставить `## Anti-Pattern Catalog` между `## Severity Assignment` и `## False Positive Exclusion`
- [ ] Добавить unit тесты в `runner/prompt_test.go` (assertions 1-20 из секции 2.5)
- [ ] Проверить все existing тесты проходят (`go test ./runner/...`)
- [ ] Проверить language-agnosticism (negative assertions на Go/Python/JS)
- [ ] Проверить размер промпта (~243 строк)
- [ ] Manual integration test: review 3-5 stories, записать FP rate

### Фаза 2 (отдельный PR)

- [ ] Заменить scope guard в 5 файлах суб-агентов (Instructions, пункт 1)
- [ ] Добавить тесты в `runner/prompt_test.go`
- [ ] Проверить все existing тесты проходят
- [ ] Manual integration test: сравнить scope-violation rate

---

## 12. Источники

Все ссылки [N] соответствуют нумерации из `docs/research/fp-classification-universal.md` секция 9.
