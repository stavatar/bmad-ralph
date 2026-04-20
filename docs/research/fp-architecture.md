# Архитектура снижения false positive в review pipeline

**Дата:** 2026-03-10
**Вход:** `docs/research/fp-classification-universal.md`
**Статус:** Архитектурное решение (проектирование)

---

## 1. Текущее состояние

### 1.1 Промпт review.md — структура (177 строк, ~2400 токенов)

```
1. Роль (строки 1-6)         — описание задачи оркестратора
2. Sub-Agent Orchestration    — запуск 5 суб-агентов через Task tool
3. Verification               — 3 шага: read source → check existence → classify
4. Severity Assignment         — CRITICAL/HIGH/MEDIUM/LOW
5. False Positive Exclusion    — "do not include FP in findings"
6. Finding Structure           — 5 полей: Description/Location/Reasoning/Recommendation/Agent
7. Clean Review Handling       — mark [x] + clear findings
8. Findings Write              — формат записи в review-findings.md
9. Knowledge Extraction        — LEARNINGS.md запись
10. Distilled Knowledge        — __RALPH_KNOWLEDGE__ + __LEARNINGS_CONTENT__
11. Prompt Invariants          — 4 инварианта (read-only, LEARNINGS.md write, no .claude/, mutation asymmetry)
```

### 1.2 Проблемная секция — Verification (строки 43-57)

```markdown
## Verification
After all sub-agents report, you MUST verify EACH finding independently.
For every finding reported by a sub-agent:
1. Read the actual source code at the location cited by the finding
2. Check whether the claimed issue actually exists in the code
3. Determine if the issue is a real problem or a false alarm
Classify each finding as exactly one of:
- CONFIRMED — the issue is verified to exist in the code and is a real problem
- FALSE POSITIVE — the issue does not actually exist, or is not a problem in context
```

**Диагноз:** 3 шага без конкретных критериев. "Real problem or false alarm" — субъективная оценка. Нет guidance по scope vs AC, нет default bias, нет примеров.

### 1.3 Конвейер в Go-коде

```
RealReview (runner.go:144)
  ├── ScanTasks → OpenTasks[0]
  ├── buildKnowledgeReplacements → RALPH_KNOWLEDGE, LEARNINGS_CONTENT
  ├── config.AssemblePrompt(reviewTemplate, TemplateData, replacements)
  │   Stage 1: text/template ({{if .IncrementalDiff}} и др.)
  │   Stage 2: strings.ReplaceAll (__TASK_CONTENT__, __SERENA_HINT__, ...)
  ├── selectReviewModel → model selection (light vs standard)
  ├── session.Execute → claude code session
  └── DetermineReviewOutcome → ReviewResult{Clean, Findings}
        ├── Parsing: findingSeverityRe `### [SEVERITY] Description`
        └── Parsing: findingAgentRe `- **Агент**: <name>`

Execute loop (runner.go:921-1544)
  ├── reviewCycles counter (per-task, resets on clean or gate retry)
  ├── ProgressiveParams(cycle, maxCycles) → MinSeverity, MaxFindings, IncrementalDiff
  ├── FilterBySeverity + TruncateFindings → filtered findings
  └── MaxReviewIterations → emergency gate / skip
```

### 1.4 Суб-агенты — текущая scope guard формулировка

Все 5 агентов содержат одинаковую инструкцию:
```
Review ONLY the diff (changes for the current task).
Do NOT criticize pre-existing code that was not modified in this task.
```

Формулировка negative ("Do NOT") — менее эффективна, чем positive verification step.

---

## 2. Архитектура изменений review.md

### 2.1 Новая структура промпта

Принцип: критические правила размещаются в **начале** промпта (после роли, перед Sub-Agent). Placement в начале обеспечивает приоритет при ограниченном контексте [CMU SEI, Verification Gate].

```
 1. Роль (без изменений)                             — 6 строк
 2. Sub-Agent Orchestration (без изменений)           — 17 строк
 3. ★ Verification Protocol (ЗАМЕНА текущей секции)   — ~65 строк (было ~14)
    ├── Phase A: Deterministic Checks (3 проверки)
    ├── Phase B: Judgment Checks (2 проверки)
    ├── Classification Rule (default bias + scope decoupling)
    └── Examples (4 few-shot exemplars)
 4. Severity Assignment (без изменений)               — 9 строк
 5. ★ Anti-Pattern Catalog (НОВАЯ секция)             — ~15 строк
 6. False Positive Exclusion (без изменений)          — 3 строки
 7. Finding Structure (без изменений)                 — 11 строк
 8. Clean Review Handling (без изменений)             — 9 строк
 9. Findings Write (без изменений)                    — 15 строк
10. Knowledge Extraction (без изменений)              — 13 строк
11. Distilled Knowledge (без изменений)               — шаблон
12. Prompt Invariants (без изменений)                 — 4 строки
```

### 2.2 Секция 3: Verification Protocol (детализация)

Замещает текущую секцию "Verification" (строки 43-57). Структура основана на Verification Gate [7], Tencent hybrid [11], CMU SEI [4].

**Подсекция 3.1 — Phase A: Deterministic Checks**

Три проверки, каждая с binary PASS/FAIL. При первом FAIL — классификация FALSE POSITIVE с ранним выходом. LLM-суждение не требуется.

| Check | Вопрос | FAIL = |
|-------|--------|--------|
| 1. Existence | Код по указанному адресу существует и соответствует описанию? | FALSE POSITIVE (hallucination) |
| 2. Scope | Код в текущем diff или транзитивно зависит от diff? | FALSE POSITIVE (pre-existing) |
| 3. Uniqueness | Finding не дублирует уже верифицированный? | FALSE POSITIVE (duplicate) |

**Подсекция 3.2 — Phase B: Judgment Checks**

Только для findings, прошедших Phase A. Две проверки с LLM-суждением.

| Check | Вопрос | FAIL = |
|-------|--------|--------|
| 4. Technical Accuracy | Finding корректно описывает проблему в коде? | FALSE POSITIVE (mischaracterization) |
| 5. Counterfactual Impact | Если проигнорировать, какие последствия? | Определяет severity; "no consequence" = FALSE POSITIVE |

**Подсекция 3.3 — Classification Rule**

Две ключевые директивы:

1. **Default bias:** "When uncertain about Check 4 or Check 5, classify as CONFIRMED, not FALSE POSITIVE." Обоснование: lost finding = unrecoverable; over-reported finding = filtered in next cycle.

2. **Scope-decoupled verification:** "A finding is NOT false positive just because it is unrelated to acceptance criteria. Bugs, error handling gaps, and design violations are real problems regardless of task requirements."

**Подсекция 3.4 — Few-Shot Examples (inline)**

4 примера, все language-agnostic (абстрактные file.ext, function()):

| # | Verdict | Демонстрирует |
|---|---------|---------------|
| 1 | CONFIRMED (bug) | Полный 5-check проход → CONFIRMED HIGH |
| 2 | FALSE POSITIVE (scope) | Phase A fail на Check 2 → ранний выход |
| 3 | FALSE POSITIVE (mischaracterization) | Phase B fail на Check 4 |
| 4 | UNCERTAIN → CONFIRMED | Default bias в действии |

**Решение: примеры inline, не в отдельном файле.** Обоснование:
- 4 примера добавляют ~30 строк (~400 токенов) — незначительный overhead
- Отдельный файл потребовал бы (a) нового файла в runner/prompts/, (b) нового __PLACEHOLDER__, (c) изменения AssemblePrompt pipeline — несоразмерная сложность
- Исследования [6] показывают, что 3-4 few-shot примеров достаточно; больше — diminishing returns

### 2.3 Секция 5: Anti-Pattern Catalog (новая)

Размещается **после Severity Assignment**, перед False Positive Exclusion. Два списка:

```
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

**Решение: inline в review.md, не в отдельном `.claude/rules/fp-patterns.md`.** Обоснование:
- Anti-patterns — часть verification protocol, не проектных правил
- `.claude/rules/` содержит правила для CLAUDE.md knowledge extraction (паттерны из ревью кода ralph), а не для LLM prompt injection
- Отдельный файл потребовал бы injection через append-system-prompt или новый placeholder
- 15 строк — минимальный overhead

### 2.4 Оценка размера промпта

| Компонент | Текущий | После изменений |
|-----------|---------|-----------------|
| Verification секция | ~14 строк / ~200 токенов | ~65 строк / ~850 токенов |
| Anti-Pattern секция | 0 | ~15 строк / ~200 токенов |
| Остальные секции | ~163 строк / ~2200 токенов | ~163 строк / ~2200 токенов |
| **Итого review.md** | **~177 строк / ~2400 токенов** | **~243 строк / ~3250 токенов** |
| **Дельта** | — | **+66 строк / +850 токенов (+35%)** |

Увеличение на 850 токенов приемлемо: review session использует max_turns (default 25), и system prompt — малая доля контекстного окна. Для сравнения: динамический контент (__TASK_CONTENT__, __RALPH_KNOWLEDGE__, __LEARNINGS_CONTENT__) обычно составляет 2000-5000 токенов.

---

## 3. Влияние на pipeline (Go-код)

### 3.1 Изменения НЕ требуются

| Компонент | Почему без изменений |
|-----------|---------------------|
| `config.AssemblePrompt` | Новые секции — текст в review.md. Placeholders не добавляются |
| `TemplateData` | Новые секции не используют {{if}} conditional — статический текст |
| `DetermineReviewOutcome` | Формат findings файла не меняется: `### [SEVERITY] Description` + 5 полей |
| `findingSeverityRe` / `findingAgentRe` | Regex для парсинга findings не затронуты |
| `FilterBySeverity` / `TruncateFindings` | Severity levels не меняются (CRITICAL/HIGH/MEDIUM/LOW) |
| `ProgressiveParams` | Алгоритм прогрессивного review не затронут |
| `selectReviewModel` | Model selection не затронута |
| `session.Execute` | Session запуск не затронут |
| `ReviewResult` / `ReviewFinding` | Structs не меняются |
| `config.Config` / `Validate` | Нет новых config-полей |

### 3.2 Категория UNCERTAIN — решение: НЕ вводить как отдельную категорию

Исследование предлагало UNCERTAIN как третью категорию. Архитектурное решение: **UNCERTAIN обрабатывается через default bias rule в промпте**, а не через Go-код.

**Обоснование:**
1. Введение UNCERTAIN потребует изменений в `DetermineReviewOutcome` (новый regex или парсинг), `ReviewFinding.Status` (новое поле), `FilterBySeverity` (как фильтровать UNCERTAIN?)
2. UNCERTAIN → CONFIRMED (default bias) — правило промпта. LLM классифицирует finding как CONFIRMED, когда не уверен. Go-код видит только CONFIRMED/FALSE POSITIVE в файле
3. Минимизация изменений Go-кода = минимизация regression risk

### 3.3 Обратная совместимость

Все изменения ограничены содержимым `runner/prompts/review.md`. Формат вывода (review-findings.md) не меняется:

```markdown
### [SEVERITY] Finding title
- **ЧТО не так** — description
- **ГДЕ в коде** — file:line
- **ПОЧЕМУ это проблема** — reasoning
- **КАК исправить** — recommendation
- **Агент**: <agent_name>
```

Go-парсинг (`findingSeverityRe`, `findingAgentRe`) работает с этим форматом без изменений.

---

## 4. Промпт-инженерия: принципы формулировки

### 4.1 Checklist, не CoT

Исследования [6], [9], [14] единогласно: для FP classification задач **few-shot exemplars с минимальным reasoning** превосходят detailed chain-of-thought. CoT увеличивает misjudgment.

**Принцип:** Verification Protocol — это checklist (PASS/FAIL на каждом шаге), не reasoning framework. Оркестратор не должен "обосновывать" каждое решение — он должен пройти 5 checks по порядку.

### 4.2 Positive instructions с verification step

Текущие негативные формулировки в суб-агентах ("Do NOT criticize pre-existing code") менее эффективны, чем позитивные с verification step ("Before reporting, verify the code was changed in the diff").

**Фаза P2:** Переформулировка scope guard во всех 5 суб-агентах с negative на positive:
```
Текущее: "Do NOT criticize pre-existing code that was not modified in this task."
Новое:   "Before reporting a finding, verify the code at the cited location
          was CHANGED in the current diff. If the code is unchanged, do NOT report it."
```

### 4.3 Placement: начало vs конец

Критические rules (default bias, scope decoupling) размещаются:
- **Verification Protocol** — в начале промпта (секция 3), сразу после Sub-Agent Orchestration. Оркестратор обрабатывает findings сразу после получения от суб-агентов
- **Classification Rule** — внутри Verification Protocol, после Phase B, перед Examples. Это "последнее слово" перед тем, как оркестратор увидит примеры

**Anti-Pattern Catalog** — после Severity Assignment (секция 5). Расположение после severity обоснованно: anti-patterns ссылаются на severity classification ("marginal style preference → LOW or FALSE POSITIVE").

### 4.4 Минимальная persona

Текущая роль: "You are a code reviewer for an autonomous development pipeline." — минимальная, без persona amplification. Сохраняем: ScienceDirect [9] показывает, что persona activation смещает модель к overconfident behavior.

### 4.5 Язык промпта

review.md — полностью на английском (language-agnostic инструмент). Русский только в полях вывода (`ЧТО не так`, `ГДЕ в коде`, `ПОЧЕМУ`, `КАК исправить`, `Агент`), что определяется секцией Findings Write. Это текущее поведение; изменения не требуются.

---

## 5. Порядок внедрения (testability на каждом шаге)

### Фаза 1 — P0: Verification Protocol (1 story)

**Scope:** Замена секции Verification в review.md на Phase A + Phase B + Classification Rule + Examples.

**Что меняется:**
- `runner/prompts/review.md` — секция "## Verification" (строки 43-57) заменяется на "## Verification Protocol" (~65 строк)

**Тестирование:**
- Unit: `runner/prompt_test.go` — assertions на содержимое нового промпта:
  - Наличие Phase A/Phase B markers
  - Наличие 5 checks
  - Наличие default bias rule text
  - Наличие scope-decoupled statement
  - Наличие 4 examples
  - Сохранение CONFIRMED/FALSE POSITIVE classification (не UNCERTAIN)
- Интеграция: manual review 3-5 stories с до/после метриками FP rate

**Инварианты (проверяются в тестах):**
- "MUST NOT modify source code" — присутствует в Prompt Invariants
- Формат findings (5 полей) — присутствует в Finding Structure
- CONFIRMED/FALSE POSITIVE — единственные категории в файле (нет UNCERTAIN)

**Совместимость:**
- Go-код не меняется → нет regression risk
- Формат review-findings.md не меняется → парсинг работает
- Progressive review params не затронуты → escalation работает

### Фаза 2 — P1: Anti-Pattern Catalog (1 story, можно объединить с Фазой 1)

**Scope:** Добавление секции Anti-Pattern Catalog после Severity Assignment.

**Что меняется:**
- `runner/prompts/review.md` — новая секция "## Anti-Pattern Catalog" (~15 строк)

**Тестирование:**
- Unit: assertions на наличие "DO NOT classify as FALSE POSITIVE if" и "VALID FALSE POSITIVE only if"
- Unit: assertions на конкретные anti-patterns (error handling, doc comment, duplication)

**Решение об объединении:** Фазы 1 и 2 можно реализовать в одной story (единственный файл, review.md). Разделение на 2 story оправдано только если нужен A/B тест (промпт с Verification Protocol, но без Anti-Pattern Catalog vs с обоими). При отсутствии A/B тестирования — объединить.

### Фаза 3 — P2: Scope Guard в суб-агентах (1 story)

**Scope:** Переформулировка scope guard в 5 файлах суб-агентов.

**Что меняется:**
- `runner/prompts/agents/quality.md` — Instructions, пункт 1
- `runner/prompts/agents/implementation.md` — Instructions, пункт 1
- `runner/prompts/agents/simplification.md` — Instructions, пункт 1
- `runner/prompts/agents/design-principles.md` — Instructions, пункт 1
- `runner/prompts/agents/test-coverage.md` — Instructions, пункт 1

**Тестирование:**
- Unit: `runner/prompt_test.go` — assertions на новую формулировку в каждом агенте
- Negative assertions: старая формулировка "Do NOT criticize pre-existing code" заменена на новую
- Интеграция: FP rate по scope violations (отдельная метрика)

**Зависимости:** Фаза 3 независима от Фаз 1-2. Можно выполнять параллельно. Но рекомендуется после Фазы 1: verification protocol отлавливает scope violations на уровне оркестратора; scope guard в суб-агентах — дополнительная линия обороны.

### Фаза 4 — P3: FP Feedback Loop (backlog)

**Scope:** Создание `.claude/rules/fp-patterns.md`, механизм пополнения.

**Что меняется:**
- Новый файл `.claude/rules/fp-patterns.md` с паттернами отклонённых findings
- Injection: через `--append-system-prompt` или `buildKnowledgeReplacements` (знание из `.claude/rules/`)

**Зависимости:** Требует Фазу 1 (чтобы был baseline для измерения FP rate). Требует ручной curation цикл: review → identify repeat FP → add to fp-patterns.md.

**Тестирование:**
- Unit: наличие файла, корректный формат
- Интеграция: repeat FP rate metric (одинаковые FP типы через N stories)

---

## 6. Инварианты — что НЕЛЬЗЯ менять

### 6.1 Жёсткие инварианты (проверяются тестами)

| # | Инвариант | Где проверяется | Тесты |
|---|-----------|-----------------|-------|
| I1 | "Review sessions MUST NOT modify source code" | review.md Prompt Invariants | prompt_test.go: `strings.Contains(prompt, "MUST NOT modify source code")` |
| I2 | Формат findings: `### [SEVERITY] Description` + 5 полей | review.md Finding Structure | prompt_test.go: assertions на формат; runner.go: `findingSeverityRe` / `findingAgentRe` парсинг |
| I3 | Classification: CONFIRMED / FALSE POSITIVE (бинарная) | review.md Verification | prompt_test.go: нет UNCERTAIN в classification output |
| I4 | Severity: CRITICAL/HIGH/MEDIUM/LOW | review.md Severity Assignment | progressive.go: `SeverityLevel` constants |
| I5 | Clean review → mark [x] + clear findings (atomic) | review.md Clean Review Handling | coverage tests |
| I6 | Mutation asymmetry: review writes findings/tasks/lessons ONLY | review.md Prompt Invariants | prompt_test.go |
| I7 | Промпты language-agnostic — нет language-specific конструкций | Все .md файлы в runner/prompts/ | prompt_test.go: negative assertions на Go/Python/JS keywords |

### 6.2 Мягкие инварианты (convention, не enforced)

| # | Инвариант | Обоснование |
|---|-----------|-------------|
| S1 | review.md на английском, кроме полей вывода | Universal tool |
| S2 | Минимальная persona (без role-play) | ScienceDirect [9]: persona → overcorrection |
| S3 | Чеклист, не CoT | [6], [9], [14]: CoT → misjudgment для classification |
| S4 | Примеры inline, не в отдельном файле | 4 примера — minimal overhead; отдельный файл — несоразмерная сложность |

### 6.3 Что запрещено добавлять в промпты

- **Language-specific конструкции** (Go, Python, JavaScript, etc.) — промпты универсальны
- **Chain-of-thought reasoning requirements** ("explain your reasoning step by step") — увеличивает misjudgment [14]
- **Numeric confidence scores** (0.0-1.0) — LLM confidence некалиброван [15]
- **Persona activation** ("You are an expert senior developer") — overcorrection [9]
- **Weighted scoring formulas** — arbitrary weights, ложная точность

---

## 7. Матрица рисков

| Риск | Вероятность | Impact | Митигация |
|------|------------|--------|-----------|
| Увеличенный промпт снижает instruction following | Низкая | Средний | +850 токенов — малый % от context window. Мониторинг: clean review rate не должен упасть |
| Default bias к CONFIRMED увеличивает noise (больше findings) | Средняя | Низкий | Progressive review severity filtering уже обрезает low-severity на поздних cycles. Developer gate на emergency |
| Few-shot examples создают anchoring (LLM копирует примеры вместо reasoning) | Низкая | Средний | 4 примера достаточно разнообразны (TP, FP scope, FP mischaracterization, UNCERTAIN→CONFIRMED). Мониторинг: diversity findings |
| Scope guard переформулировка в агентах снижает recall (агенты пропускают transitive issues) | Низкая | Средний | Новая формулировка сохраняет transitive scope: "directly calls/uses the flagged code → PASS". Мониторинг: transitive issue detection rate |
| Нет изменений в Go-коде — нельзя измерить FP rate программатически | — | Высокий | Фаза 4 (backlog): добавить FP counting metric в RunMetrics/MetricsCollector |

---

## 8. Метрики для оценки эффективности

### 8.1 Baseline (до изменений)

| Метрика | Текущее значение | Источник |
|---------|-----------------|----------|
| FP rate | 75-80% | Manual observation (исследование fp-classification-universal.md) |
| Scope-violation FP | Не измеряется | — |
| Repeat FP rate | Не измеряется | — |
| Confirmed accuracy | Не измеряется | — |

### 8.2 Целевые значения (после Фазы 1+2)

| Метрика | Цель | Метод измерения |
|---------|------|-----------------|
| FP rate | <35% | Manual sample: 10 stories post-change |
| Scope-violation FP | <5% | FP by scope category / total FP |
| Confirmed accuracy | >85% | Human review of confirmed findings |
| Clean review rate | Не ниже текущего | Автоматически: из RunMetrics |

### 8.3 Измерение без изменений Go-кода

Текущий `DetermineReviewOutcome` парсит только CONFIRMED findings из review-findings.md. FALSE POSITIVE findings не записываются в файл (по дизайну: "FALSE POSITIVE findings MUST NOT appear in review-findings.md").

**Проблема:** Нет программатического способа подсчитать, сколько findings было отброшено как FP. Оркестратор решает внутри session, не оставляя trace.

**Решение (Фаза 4):** Добавить инструкцию в review.md: "After classification, write a summary line at the end of review-findings.md: `<!-- fp_stats: total=N confirmed=M fp=K -->`. This line is for metrics only and will not be shown to the developer." Go-парсинг: новый regex в `DetermineReviewOutcome`. Но это — отдельная story, не в scope текущих фаз.

**Interim измерение:** Manual review findings count in session logs (raw output from session.Execute contains all sub-agent findings).

---

## 9. Связь с существующими механизмами

### 9.1 Progressive Review (Story 9.3)

Verification Protocol работает **внутри** каждого review cycle. Progressive params (severity filtering, findings budget) применяются **после** classification: `FilterBySeverity` и `TruncateFindings` оперируют на уже-CONFIRMED findings.

Взаимодействие: Verification Protocol снижает FP → больше CONFIRMED findings → progressive filtering обрезает по severity → developer видит только high-priority.

Без конфликта: оба механизма работают на разных уровнях (classification vs post-classification filtering).

### 9.2 Incremental Review (IncrementalDiff)

Секция Incremental Review в review.md (строки 7-21) добавляется через `{{if .IncrementalDiff}}`. Verification Protocol работает одинаково для full и incremental review — все 5 checks применимы к любому diff.

### 9.3 Knowledge Injection (RALPH_KNOWLEDGE, LEARNINGS_CONTENT)

Knowledge из `.claude/rules/` и `LEARNINGS.md` инжектируется через placeholders в секции Distilled Knowledge. Verification Protocol использует это знание неявно: оркестратор видит project-specific patterns и учитывает при Check 4 (Technical Accuracy).

FP feedback loop (Фаза 4) расширит knowledge injection: новые FP patterns из `.claude/rules/fp-patterns.md` будут инжектироваться через тот же механизм.

### 9.4 Hydra Detection

Hydra pattern detection (findings count не уменьшается между cycles) → escalation к standard review model. Verification Protocol может помочь: меньше FP → findings count корректнее отражает реальные проблемы → hydra detection точнее (не срабатывает от FP churn).

---

## 10. Решения и обоснования (Decision Log)

| # | Решение | Альтернатива | Обоснование |
|---|---------|-------------|-------------|
| D1 | Примеры inline в review.md | Отдельный файл runner/prompts/examples.md | 4 примера = 400 токенов, не оправдывает новый файл + placeholder + pipeline change |
| D2 | Anti-patterns inline в review.md | .claude/rules/fp-patterns.md | Anti-patterns — часть verification protocol, не project rules. .claude/rules/ для knowledge extraction patterns |
| D3 | UNCERTAIN → default CONFIRMED (prompt rule) | UNCERTAIN как третья категория в Go-коде | Нет изменений Go → нет regression. LLM classifies as CONFIRMED internally |
| D4 | Только промпт-изменения (нет Go) | Добавить FP counting в DetermineReviewOutcome | P0 — максимальный impact при минимальном risk. FP counting = отдельная story (Фаза 4) |
| D5 | Scope guard в агентах — Фаза 3 (после verification) | Одновременно с Фазой 1 | Verification protocol = safety net. Если scope guard не помог, verification отловит. Порядок: сначала safety net, потом усиление detection |
| D6 | Checklist (PASS/FAIL), не CoT | CoT reasoning для каждого finding | [6], [9], [14]: CoT увеличивает misjudgment для classification задач |
| D7 | Default bias к CONFIRMED | Default bias к FALSE POSITIVE (текущее неявное) | Asymmetry of errors: lost finding unrecoverable; over-reported finding → filtered by progressive review |
| D8 | Минимальная persona | Expert reviewer persona | ScienceDirect [9]: persona → overconfident behavior → overcorrection |

---

## 11. Файлы, затрагиваемые изменениями

### Фаза 1+2 (P0+P1)

| Файл | Тип изменения |
|------|---------------|
| `runner/prompts/review.md` | Замена секции Verification + новая секция Anti-Pattern Catalog |
| `runner/prompt_test.go` | Новые assertions для verification protocol content |

### Фаза 3 (P2)

| Файл | Тип изменения |
|------|---------------|
| `runner/prompts/agents/quality.md` | Переформулировка scope guard (Instructions пункт 1) |
| `runner/prompts/agents/implementation.md` | Переформулировка scope guard (Instructions пункт 1) |
| `runner/prompts/agents/simplification.md` | Переформулировка scope guard (Instructions пункт 1) |
| `runner/prompts/agents/design-principles.md` | Переформулировка scope guard (Instructions пункт 1) |
| `runner/prompts/agents/test-coverage.md` | Переформулировка scope guard (Instructions пункт 1) |
| `runner/prompt_test.go` | Assertions на новую формулировку |

### Фаза 4 (P3, backlog)

| Файл | Тип изменения |
|------|---------------|
| `.claude/rules/fp-patterns.md` | Новый файл — FP feedback patterns |
| `runner/prompts/review.md` | FP stats comment line instruction |
| `runner/runner.go` | Новый regex для fp_stats parsing |
| `runner/metrics.go` | FP count metric в RunMetrics |

---

## 12. Источники

Все ссылки [N] соответствуют нумерации из `docs/research/fp-classification-universal.md` секция 9.
