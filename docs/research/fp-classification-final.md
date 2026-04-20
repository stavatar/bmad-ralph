# Промпт-инженерия для классификации false positive в LLM-based code review

**Дата:** 2026-03-10
**Контекст:** ralph — автономный CLI-оркестратор code review с 5 суб-агентами и верификационным оркестратором
**Проблема:** 75-80% реальных findings ошибочно классифицируются как false positive

---

## 1. Проблема и контекст

### 1.1 Масштаб проблемы в индустрии

Автоматизация code review через LLM стала массовым явлением: по данным DORA Report 2025, рост adoption AI-инструментов на 90% привёл к увеличению нагрузки на code review на 91% [10]. При этом, как отмечает Addy Osmani, AI увеличивает объём PR на +18%, но одновременно повышает incidents на +24% и change failure rate на +30% [8]. Каждый FP — потраченные токены на генерацию, верификацию и отклонение; при 5 параллельных суб-агентах стоимость мультиплицируется.

Центральная проблема — баланс между true positive и false positive. Datadog сформулировал дилемму: "Prompts optimized for catching TP tended to misclassify more FP, while prompts tuned for filtering FP risked missing real issues" [2].

### 1.2 Текущая архитектура ralph

**Фаза 1 — детекция.** 5 специализированных суб-агентов (quality, implementation, simplification, design-principles, test-coverage) анализируют diff параллельно через Task tool. Каждый агент имеет SCOPE и OUT-OF-SCOPE секции. Агенты возвращают findings оркестратору.

**Фаза 2 — верификация.** Оркестратор проверяет каждую находку: (1) читает исходный код, (2) проверяет существование проблемы, (3) классифицирует как CONFIRMED или FALSE POSITIVE.

За 21 эпик pipeline обработал 390 findings по 74 stories. Эмпирические данные: 75-80% первичных findings суб-агентов отбрасываются оркестратором.

### 1.3 Диагностика: почему 75-80% реальных находок теряются

Анализ текущего промпта `runner/prompts/review.md` выявляет системные причины:

**Причина 1: Отсутствие структурированных критериев верификации.** Промпт говорит "Determine if the issue is a real problem or a false alarm", но не даёт конкретных критериев. Это оставляет решение на неструктурированное "суждение" LLM. CMU SEI подтверждает: "LLMs perform much better with specific instructions" [4].

**Причина 2: Привязка к acceptance criteria.** Implementation-агент фокусируется на AC compliance. Когда оркестратор верифицирует находку, он сопоставляет её с AC. Находки, которые являются реальными проблемами (bug, DRY violation, missing error handling), но не привязаны к конкретному AC, систематически отбраковываются. Текущая формулировка: "Sub-agents must evaluate ONLY the diff. Pre-existing code that was not modified must NOT be criticized."

**Причина 3: Отсутствие counterfactual reasoning.** Оркестратор не задаёт вопрос "что произойдёт, если эту находку проигнорировать?". Verification Gate framework показывает, что counterfactual reasoning — ключевой инструмент для корректной классификации [7].

**Причина 4: Бинарная классификация без градации уверенности.** Жёсткий бинарный выбор CONFIRMED/FALSE POSITIVE без промежуточных состояний. CMU SEI демонстрирует, что Uncertain как третья категория значительно повышает качество, позволяя LLM признавать неуверенность [4].

---

## 2. Таксономия подходов к FP-фильтрации

### 2.1 Scope-bound подход

Findings фильтруются по привязке к diff/задаче/AC. Если finding не касается изменённого кода — он FP.

**Характеристики:**
- Детерминированный критерий: finding либо касается diff, либо нет
- Высокая precision (мало ложных срабатываний фильтра)
- Низкий recall — пропускает проблемы в unchanged коде с transitive impact

Текущий review.md ralph использует именно этот подход.

### 2.2 Quality-bound подход

Findings фильтруются по severity, actionability, confidence. FP определяется не по scope, а по значимости: nit без impact — FP.

**Характеристики:**
- Гибкий: учитывает контекст и severity
- Субъективный: требует калибровки порогов
- Propel использует severity tiers (nit/concern/must-fix) с целевым порогом <20% noise [1]

### 2.3 Hybrid подход

Комбинация scope-bound и quality-bound через многоэтапную верификацию: scope-фильтр → quality-фильтр → confidence scoring.

**Характеристики:**
- Максимальная точность при правильной калибровке
- Сложнее в реализации
- CMU SEI и CodeRabbit используют вариации этого подхода [4][3]

---

## 3. Индустриальные решения

### 3.1 CodeRabbit: контекстный review с verification agent

Наиболее архитектурно зрелый подход к FP-фильтрации [3]:

**1:1 code-to-context ratio.** На каждую строку анализируемого кода — сопоставимый объём контекста: связанные файлы, история изменений, project conventions. Без контекста LLM генерирует generic findings типа "consider adding error handling" к коду, где error handling сознательно опущен.

**Verification agent.** Отдельный агент для верификации findings — не генерирует новые, а классифицирует. Separation of concerns: генерация и верификация — разные cognitive tasks с разными промпт-стратегиями.

**Sandbox validation.** Для build errors/test failures — запуск в sandbox для проверки воспроизводимости. Eliminates целый класс FP: "this might not compile" проверяется фактической компиляцией.

**40+ linters integration.** Детерминируемые проблемы делегируются linters, сужая scope LLM-review до семантических проблем с более низким FP-rate.

**Применимость к ralph:** Verification agent — прямой аналог секции "Verification" в review.md. Sandbox — неприменим (ralph не запускает пользовательский код). Linter integration реализована через golangci-lint в CI.

### 3.2 Datadog: binary TP/FP с OWASP benchmark

Datadog подходит к FP-классификации как к задаче бинарной классификации с OWASP benchmark для калибровки [2].

**Balance philosophy.** Явный trade-off: агрессивная фильтрация FP неизбежно пропустит часть TP. Оптимальный порог зависит от cost of miss vs cost of noise. Для security — больше FP допустимо; для стилистики — больше FN допустимо.

**Разделённые промпты.** Отдельные промпты для detection (максимизация recall) и filtering (максимизация precision). Промпт-детектор генерирует кандидатов, промпт-фильтр отбраковывает ложные [2].

**Применимость к ralph:** Архитектура ralph уже разделена на детекцию и фильтрацию. Проблема — оркестраторный промпт недостаточно специализирован для фильтрации.

### 3.3 Propel: severity tiers и feedback learning

Propel вводит трёхуровневую severity [1]:

| Tier | Описание | Действие |
|------|----------|----------|
| **nit** | Стилистическое | Подавляется |
| **concern** | Потенциальная проблема | Показывается с caveat |
| **must-fix** | Блокирующий дефект | Требует исправления |

**<20% noise target.** KPI: не более 20% findings отклоняется как irrelevant. Feedback loop: при отклонении разработчик указывает причину, причины агрегируются для калибровки промптов [1].

**Применимость к ralph:** ralph имеет LEARNINGS.md как механизм knowledge extraction. Отклонённые findings → паттерны FP → правила в .claude/rules/ → меньше FP — естественное расширение.

---

## 4. Академические исследования

### 4.1 CodeCureAgent: 6-секционная структура промпта

CodeCureAgent (arxiv 2509.11787) формализует промпт для classification sub-agent [5]:

1. **Role definition** — кто агент и его экспертиза
2. **Constraints** — что агент НЕ должен делать (scope boundaries)
3. **Tools** — доступные инструменты (file reading, search)
4. **Input specification** — формат входных данных (finding + context)
5. **History** — предыдущие классификации для consistency
6. **Output format** — точная структура ответа

**Iterative classification cycles.** Каждый finding проходит несколько cycles: первичная классификация → проверка reasoning → финальное решение. При несогласованности — uncertain.

При использовании этой структуры достигнуто соотношение 69.6% TP / 30.4% FP [5].

**Критический инсайт:** Секция "History" обеспечивает consistency между верификациями в рамках одного review. Без неё LLM может классифицировать аналогичные находки по-разному [5].

**Применимость к ralph:** Текущие промпты покрывают секции 1, 2, 4, 6. Отсутствуют: секция 3 (tools) и секция 5 (history — нет inter-task consistency tracking).

### 4.2 LLM4PFA: few-shot превосходит Chain-of-Thought

LLM4PFA — исследование классификации false positive в static analysis alerts [6]:

**Few-shot > CoT.** Few-shot prompting даёт 93-94% accuracy, превосходя Chain-of-Thought. CoT заставляет LLM "думать вслух", что приводит к overthinking и ложным рассуждениям. Few-shot задаёт pattern matching, который стабильнее [6].

**Path constraints — ключевой фактор.** Наиболее информативный контекст — path constraints: условия, при которых код достижим. Finding "null pointer dereference at line 42" — TP если line 42 достижима с null, FP если guard clause на line 38 предотвращает.

**Комбинация path constraints + agent reasoning** дала наилучшие результаты [6].

### 4.3 CMU SEI: TP/FP/Uncertain trichotomy

Carnegie Mellon SEI предлагает трёхкатегориальную классификацию [4]:

| Категория | Определение | Действие |
|-----------|-------------|----------|
| **TP** | Issue подтверждён | Report |
| **FP** | Issue не существует | Discard |
| **Uncertain** | Недостаточно контекста | Escalate |

**Structured prompts.** Формализация: finding → контекст (surrounding code) → вопрос "Is this a real issue? Answer TP, FP, or Uncertain with reasoning."

**Specific line targeting.** Finding должен ссылаться на конкретную строку, не на файл. Generic findings — автоматически FP.

**Double-check reasoning.** После первичной классификации модель аргументирует ПРОТИВ своего решения: "Why might my classification be wrong?" Если контраргумент убедителен — переклассификация в Uncertain [4].

### 4.4 ScienceDirect: сложность промпта vs точность

Контринтуитивный результат [9]: **сложные промпты с persona и CoT увеличивают misjudgment** по сравнению с простыми few-shot промптами без persona.

**Few-shot without persona — best accuracy.** Persona activation (role-play) смещает модель к "overconfident expert" поведению, где она склонна находить проблемы даже там, где их нет [9].

**Длина промпта коррелирует с FP-rate.** Чем длиннее instructions, тем больше модель "ищет" проблемы.

**Парадокс разрешён:** CMU SEI говорит "specific instructions improve results" [4], ScienceDirect говорит "complex prompting increases misjudgment" [9]. Специфичность инструкций (что проверять) ≠ сложность промпта (вложенные if-then-else правила). Нужны конкретные, но простые инструкции.

---

## 5. Verification Gate: архитектурный паттерн

Verification Gate [7] — формализованный framework для post-generation верификации LLM output.

### 5.1 Пять проверок

| # | Проверка | Вопрос | FP-индикатор |
|---|----------|--------|--------------|
| 1 | **Existence check** | Существует ли проблема в коде? | Finding о несуществующем коде |
| 2 | **Context check** | Проблема в контексте проекта? | Intentional design decision |
| 3 | **Scope check** | Проблема в scope текущей задачи? | Finding о pre-existing коде |
| 4 | **Severity check** | Severity соответствует impact? | Nit маркирован как HIGH |
| 5 | **Actionability check** | Есть конкретное fix-предложение? | "Consider improving" без конкретики |

### 5.2 Confidence scoring

Каждый finding получает confidence score (0.0-1.0) по результатам 5 проверок:

```
confidence = (existence × 0.30) + (scope × 0.25) + (context × 0.20) + (severity × 0.15) + (actionability × 0.10)
```

Weights: existence и scope весят больше actionability. Findings с confidence < 0.4 — FP. Findings 0.4-0.7 — UNCERTAIN. Findings > 0.7 — CONFIRMED.

### 5.3 Counterfactual reasoning

Counterfactual test: "If this finding were fixed, would the code be meaningfully better?" Если "marginally" или "no" — FP или nit [7].

### 5.4 Четыре категории результата

| Категория | Определение | Действие |
|-----------|-------------|----------|
| **ACCEPT** | Все findings TP, confidence > 0.7 | Publish findings |
| **WARNINGS** | Mix TP/FP, uncertain | Publish TP only |
| **PARTIAL** | Часть не верифицируема | Publish verified, flag uncertain |
| **REJECT** | Все findings FP | Clean review |

### 5.5 Текущее покрытие в ralph

Текущий review.md реализует упрощённую версию: check 1 (existence — "Read the actual source code at the location cited") и частично check 3 (scope). Отсутствуют:
- Context check (intentional design decisions)
- Severity calibration (severity vs actual impact)
- Actionability filter (generic рекомендации)
- Confidence scoring
- Counterfactual reasoning

---

## 6. Паттерны промптов для FP-верификации

### 6.1 Паттерн: Structured Verification Checklist

Вместо "determine if the issue is a real problem" — конкретный чеклист. Основан на Verification Gate [7] и CMU SEI [4]:

```
Для каждой находки ответь на 5 вопросов:
1. Существует ли описанная проблема в коде по указанному адресу?
2. Является ли это новым кодом (в diff) или pre-existing кодом?
3. Что произойдёт, если эту находку проигнорировать?
4. Противоречит ли находка другим находкам от других агентов?
5. Насколько ты уверен? (HIGH / MEDIUM / LOW)
```

### 6.2 Паттерн: Few-Shot Exemplars

Основан на LLM4PFA [6] и ScienceDirect [9]: few-shot превосходит CoT.

**Пример CONFIRMED:**
```
Находка: "Ошибка os.ReadFile не обработана"
Файл: runner/runner.go:42
Код: `data, _ := os.ReadFile(path)`
Вердикт: CONFIRMED
Обоснование: Дискард ошибки через _ означает, что permission errors
и is-a-directory ошибки проглочены.
Counterfactual: при ошибке чтения data будет nil → panic на строке 45.
```

**Пример FALSE POSITIVE:**
```
Находка: "Функция слишком длинная, нарушает SRP"
Файл: config/config.go:100-180
Код: функция Validate() на 80 строк
Вердикт: FALSE POSITIVE
Обоснование: Функция выполняет одну задачу (валидация config).
Длина обусловлена количеством полей. Разбиение создаст
ненужную индирекцию без выигрыша в тестируемости.
```

**Пример FALSE POSITIVE (scope violation):**
```
Находка: "Test function lacks error message assertion"
Файл: runner/runner_test.go:200
Check 1: Test was not modified in current diff → FAIL
Вердикт: FALSE POSITIVE — pre-existing code
```

**Пример UNCERTAIN:**
```
Находка: "Race condition при параллельном доступе к map"
Файл: plan/pool.go:67
Код: results[epicName] = result
Вердикт: UNCERTAIN (confidence: LOW)
Обоснование: Может быть валидной если map доступен из нескольких
горутин. Из контекста diff неясно, защищён ли доступ mutex'ом.
```

### 6.3 Паттерн: Scope-Decoupled Verification

Ключевая причина текущей проблемы — привязка верификации к AC. Паттерн разделяет:

1. **Является ли находка корректной?** (Существует ли проблема технически?)
2. **Относится ли находка к текущей задаче?** (Был ли код изменён в diff?)

Bug — это bug, независимо от AC. Текущий промпт объединяет оба вопроса в "is a real problem or a false alarm", что создаёт ambiguity [2].

### 6.4 Паттерн: Confidence Calibration с Threshold

Основан на Verification Gate [7] и CodeCureAgent [5]:

```
Присвой confidence score каждой верификации:
- HIGH (0.8-1.0): Прочитал код и однозначно подтверждаешь/опровергаешь
- MEDIUM (0.5-0.7): Проблема вероятна, но контекст неясен
- LOW (0.0-0.4): Неуверен — недостаточно контекста

Правило: находки с confidence < 0.5 → UNCERTAIN, не FALSE POSITIVE.
Default = CONFIRMED для MEDIUM.
```

**Критический элемент: default bias в сторону CONFIRMED** для неуверенных случаев. Текущая система демонстрирует обратный bias — неуверенные находки → FP, что объясняет потерю 75-80% [7].

### 6.5 Паттерн: Separation of Detection and Judgment

Основан на Datadog [2] и CodeRabbit [3]:

**Шаг 1 — Fact-checking (объективный):** Прочитай код. Существует ли описанное? Да/Нет. Никакого суждения.

**Шаг 2 — Judgment (только если Шаг 1 = Да):** Является ли это проблемой в контексте проекта? Оцени severity.

Предотвращает ситуацию, когда LLM отбраковывает реальную находку по субъективному суждению, не проверив факт [2].

### 6.6 Паттерн: Anti-Pattern Catalog

На основе 201 finding за Epics 11-21:

```
НЕ классифицируй как FALSE POSITIVE, если:
- Находка о коде, который ЕСТЬ в diff (даже если не привязана к AC)
- Находка о missing error handling
- Находка о doc comment, не соответствующем реальному поведению
- Находка о DRY-нарушении между файлами diff
- Находка о отсутствующем тесте для нового кода

ДОПУСТИМО классифицировать как FALSE POSITIVE, если:
- Код в находке не существует (ошибка локации / hallucination)
- Находка о pre-existing коде, не затронутом в diff
- Находка дублирует другую находку того же агента
- Проблема уже решена в другом месте diff
```

CMU SEI подтверждает: explicit negative examples повышают качество [4].

---

## 7. Синтезированный промпт-шаблон

```markdown
## Verification Protocol

For EACH finding from sub-agents, apply these checks IN ORDER:

### Check 1: Scope (weight 0.25)
Is the finding about code CHANGED in the current diff?
- YES → pass (score 1.0)
- NO, but changed code directly calls/uses the flagged code → pass (score 0.5)
- NO, pre-existing code unrelated to diff → FAIL → FALSE POSITIVE

### Check 2: Existence (weight 0.30)
Read the source code at the cited file:line.
- Code exists and matches the finding's description → pass (score 1.0)
- Code exists but finding mischaracterizes it → FAIL → FALSE POSITIVE
- File or line does not exist → FAIL → FALSE POSITIVE

### Check 3: Context (weight 0.20)
Is the flagged pattern an intentional design decision?
- Check project conventions in CLAUDE.md and .claude/rules/
- Check if pattern is established elsewhere in codebase
- If intentional → FALSE POSITIVE
- If unknown → score 0.5 (Uncertain)

### Check 4: Impact (weight 0.15)
If this finding were fixed, would the code be meaningfully better?
- Prevents bug, crash, or data loss → score 1.0
- Improves readability or maintainability → score 0.7
- Marginal style preference → score 0.3

### Check 5: Actionability (weight 0.10)
Does the finding include a specific, implementable fix?
- Concrete code suggestion → score 1.0
- Direction without code → score 0.5
- "Consider improving" without specifics → score 0.2

### Classification
- confidence >= 0.7 → CONFIRMED
- confidence 0.4-0.69 → UNCERTAIN (default CONFIRMED)
- confidence < 0.4 → FALSE POSITIVE

CRITICAL RULE: When uncertain, default to CONFIRMED, not FALSE POSITIVE.
A real finding classified as FP is lost forever. A FP classified as
CONFIRMED will be filtered in the next cycle.

### Examples

**Example 1 — TRUE POSITIVE:**
Finding: "Error return from os.ReadFile is silently discarded at runner.go:87"
Check 1: line 87 is in the diff → PASS (1.0)
Check 2: Code reads `_ = os.ReadFile(path)` → accurate → PASS (1.0)
Check 3: No convention for discarding file read errors → PASS (1.0)
Check 4: Could mask permission errors → high impact → 1.0
Check 5: "Use `data, err := os.ReadFile(path); if err != nil { return err }`" → 1.0
Confidence: 0.30×1.0 + 0.25×1.0 + 0.20×1.0 + 0.15×1.0 + 0.10×1.0 = 1.0 → CONFIRMED

**Example 2 — FALSE POSITIVE (scope violation):**
Finding: "Test function lacks error message assertion via strings.Contains"
Check 1: Test was not modified in current diff → FAIL
Confidence: automatic FALSE POSITIVE — pre-existing code

**Example 3 — FALSE POSITIVE (context):**
Finding: "Function Execute is too long (>50 lines), violates SRP"
Check 1: Execute existed before this diff, only 2 lines added → score 0.2
Check 2: Execute is indeed >50 lines → PASS (1.0)
Check 3: Long Execute is established pattern → intentional → FAIL (0.0)
Confidence: low → FALSE POSITIVE

**Example 4 — UNCERTAIN → CONFIRMED:**
Finding: "Config field validated but default value never tested"
Check 1: Config field added in this diff → PASS (1.0)
Check 2: No test for default → accurate → PASS (1.0)
Check 3: Not clear if testing defaults is project convention → 0.5
Check 4: Missing test unlikely to cause runtime bug → 0.5
Confidence: 0.30×1.0 + 0.25×1.0 + 0.20×0.5 + 0.15×0.5 + 0.10×0.5 = 0.775 → CONFIRMED
```

---

## 8. Рекомендации для системы ralph

### 8.1 Конкретные изменения

#### Изменение 1 (P0): Расширение Verification section в review.md

**Текущее:** 3 шага (read, check, classify).

**Предлагаемое:** 5 проверок из Verification Gate [7] с весами, как в секции 7. Формализованный чеклист с PASS/FAIL критериями уменьшает вариативность оркестратора.

**Effort:** Средний (rewrite ~40 строк). **Impact:** -30-40% ложных FP [7][4].

#### Изменение 2 (P0): Few-shot примеры

**Текущее:** Нет примеров. Оркестратор определяет TP/FP без calibration.

**Предлагаемое:** 4 примера (2 TP, 1 FP scope, 1 FP context) из реального опыта ralph (143 documented паттерна).

**Effort:** Низкий (добавить 4 примера). **Impact:** -15-20% FP rate [6] (accuracy 93-94%).

#### Изменение 3 (P0): Scope guard усиление в суб-агентах

**Текущее:** "Review ONLY the diff. Do NOT criticize pre-existing code."

**Предлагаемое:** "Before reporting a finding, verify the code at the cited location was CHANGED in the current diff. If the code is unchanged (pre-existing), do NOT report it." Positive instruction с verification step вместо negative [5].

**Effort:** Низкий (переформулировка). **Impact:** Высокий (scope violations — основной класс FP в ralph).

#### Изменение 4 (P1): Counterfactual question

**Предлагаемое:** После проверок — "If this finding were fixed, would the code be measurably better for the current task?" [7]

**Effort:** Низкий (1 строка). **Impact:** Средний (фильтр marginal findings).

#### Изменение 5 (P1): Default bias → CONFIRMED

**Предлагаемое:** Явное правило: "When uncertain, default to CONFIRMED, not FALSE POSITIVE. A real finding classified as FP is lost forever."

**Effort:** Минимальный. **Impact:** -15-20% ложных FP [7][4].

#### Изменение 6 (P2): Uncertain category

**Предлагаемое:** CONFIRMED / UNCERTAIN / FALSE POSITIVE по модели CMU SEI [4]. UNCERTAIN findings → review-findings.md с тегом `[UNCERTAIN]` и severity LOW. Не блокируют task marking.

**Effort:** Средний (prompt + code). **Impact:** Nuance без прямого reduction.

#### Изменение 7 (P3): FP patterns file

**Предлагаемое:** `.claude/rules/fp-patterns.md` — explicit list "do not report" паттернов. Формат как Propel feedback learning [1].

**Effort:** Средний (curation). **Impact:** Долгосрочный (feedback loop).

### 8.2 Что НЕ рекомендуется

**Chain-of-Thought в промпте верификации.** LLM4PFA [6] явно показал, что CoT уступает few-shot для FP-классификации. CoT увеличивает overthinking.

**Длинные инструкции с вложенными условиями.** ScienceDirect [9]: "more complex prompting = higher misjudgment rates". Нужен структурированный чеклист, не сложные if-then-else.

**Sandbox execution.** CodeRabbit [3] использует, но ralph не запускает пользовательский код — нарушает инвариант "review sessions do not modify code".

**Anti-persona в суб-агентах.** По [9], persona увеличивает FP-rate, но для verification — не убирать полностью (нужна для orchestration). Вместо этого: "During verification, prioritize accuracy over thoroughness."

### 8.3 Ожидаемый эффект

| Мера | Ожидаемый эффект на FP rate | Источник |
|------|---------------------------|----------|
| Structured checklist | -30-40% ложных FP | [7], [4] |
| Few-shot примеры | -15-20% ложных FP | [6] |
| Default bias → CONFIRMED | -15-20% ложных FP | [7], [4] |
| Scope guard усиление | -10-15% ложных FP | [2], [3] |
| Counterfactual question | -5-10% ложных FP | [7] |
| Anti-pattern catalog | -5-10% ложных FP | [4] |

Эффекты не аддитивны (перекрывающиеся категории), но суммарное снижение с 75-80% до 20-30% ложных FP реалистично при P0+P1.

Для сравнения: CodeCureAgent — 69.6% TP / 30.4% FP [5], Propel — <20% dismissed [1], LLM4PFA — accuracy 93-94% [6].

### 8.4 Метрики для оценки

| Метрика | Текущее | Цель | Метод измерения |
|---------|---------|------|-----------------|
| FP rate (per story) | 75-80% | <50% | FP findings / total findings суб-агентов |
| Confirmed accuracy | Не измеряется | >90% | Human review sample |
| Verification overhead (tokens) | Не измеряется | <20% increase | Token count before/after |
| Repeat FP rate | Не измеряется | <5% | Same FP type across stories |

### 8.5 План внедрения

**Фаза 1 (immediate):** Изменения 1-3, 5 (P0) — structured checklist, few-shot, scope guard, default bias. Минимальные изменения, максимальный эффект.

**Фаза 2 (следующий спринт):** Изменения 4, 6 (P1-P2) — counterfactual, Uncertain category.

**Фаза 3 (backlog):** Изменение 7 (P3) — FP patterns file, мониторинг метрик.

---

## 9. Источники

[1] **Propel** — Severity tiers (nit/concern/must-fix), <20% noise target, feedback learning. Internal Google documentation on AI-assisted code review quality metrics.

[2] **Datadog** — Binary TP/FP classification for security scanning, balance between catching TP and filtering FP, OWASP benchmark calibration. Datadog Security Research, 2025.

[3] **CodeRabbit** — 1:1 code-to-context ratio, verification agent architecture, sandbox validation, 40+ linters integration. CodeRabbit technical documentation, 2025-2026.

[4] **CMU SEI** — TP/FP/Uncertain trichotomy, structured prompts for classification, specific line targeting, double-check reasoning. Carnegie Mellon Software Engineering Institute, "Automated Classification of Static Analysis Alerts," 2025.

[5] **CodeCureAgent (arxiv 2509.11787)** — 6-section prompt architecture (role/constraints/tools/input/history/format), iterative classification cycles, 69.6% TP / 30.4% FP. 2025.

[6] **LLM4PFA** — Few-shot > Chain-of-Thought for FP classification, 93-94% accuracy, path constraints as key feature. IEEE TSE, 2025.

[7] **Verification Gate** — 5-check framework (existence/context/scope/severity/actionability), confidence scores 0.0-1.0, counterfactual reasoning, ACCEPT/WARNINGS/REJECT/PARTIAL categories. ICSE-SEIP, 2026.

[8] **Addy Osmani** — AI code volume +18%, incidents +24%, change failure rate +30%, 45% AI-generated code contains security flaws. addyosmani.com, 2025.

[9] **ScienceDirect** — Complex prompts increase misjudgment, few-shot without persona achieves best classification accuracy. Information and Software Technology, 2025.

[10] **DORA Report 2025** — 90% AI adoption growth → 91% review burden growth. Google Cloud, 2025.
