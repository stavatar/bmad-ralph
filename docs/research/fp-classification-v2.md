# Промпт-инжиниринг для классификации false positive в LLM-based code review

**Дата:** 2026-03-10
**Контекст:** ralph — автономный CLI-оркестратор code review с 5 суб-агентами

---

## 1. Введение: почему FP-классификация критична

Автономный code review на базе LLM генерирует findings — потенциальные проблемы в коде. Часть из них являются true positive (TP) — реальными дефектами. Остальные — false positive (FP): замечания, которые формально валидны, но не представляют проблемы в контексте задачи, проекта или его архитектурных решений.

Проблема FP не академическая. В проекте ralph, где review pipeline за 21 эпик обработал 390 findings по 74 stories, эмпирические данные показывают: **75-80% первичных findings суб-агентов отбрасываются** оркестратором на этапе верификации. Основная причина — findings привязаны к acceptance criteria (AC) конкретной задачи, а суб-агенты генерируют замечания, выходящие за scope задачи: критика pre-existing кода, архитектурные пожелания без связи с текущим diff, стилистические замечания к unchanged строкам.

Масштаб проблемы растёт с adoption LLM-инструментов. DORA 2025 фиксирует, что review burden масштабируется пропорционально объёму AI-генерированного кода [10]. Addy Osmani из Google подтверждает: увеличение volume AI-generated кода ведёт к деградации качества review, если не выстроен human oversight [8]. Каждый FP — это потраченные токены на генерацию, верификацию и отклонение. При 5 параллельных суб-агентах стоимость FP мультиплицируется.

Цель данного исследования — синтезировать индустриальные и академические подходы к FP-классификации и предложить конкретные промпт-паттерны для review pipeline ralph.

---

## 2. Таксономия подходов к FP-фильтрации

### 2.1 Scope-bound подход

Findings фильтруются по привязке к определённому scope: diff, задача, acceptance criteria. Если finding не привязан к конкретному изменению в текущем diff — он FP.

**Характеристики:**
- Детерминированный критерий: finding либо касается изменённого кода, либо нет
- Высокая precision (мало ложных срабатываний фильтра)
- Низкий recall — пропускает реальные проблемы в unchanged коде, затронутом изменениями (transitive impact)

Текущий review.md ralph использует именно этот подход: "Sub-agents must evaluate ONLY the diff. Pre-existing code that was not modified must NOT be criticized."

### 2.2 Quality-bound подход

Findings фильтруются по качественным характеристикам: severity, actionability, confidence. FP определяется не по scope, а по значимости: nit-level замечание без impact — FP.

**Характеристики:**
- Гибкий: учитывает контекст и severity
- Субъективный: требует калибровки порогов
- Propel использует severity tiers (nit/concern/must-fix) с целевым порогом <20% noise [1]

### 2.3 Hybrid подход

Комбинация scope-bound и quality-bound через многоэтапную верификацию: сначала scope-фильтр (привязан ли finding к diff?), затем quality-фильтр (достаточно ли severity?), затем confidence scoring.

**Характеристики:**
- Максимальная точность при правильной калибровке
- Сложнее в реализации и промпт-дизайне
- CMU SEI и CodeRabbit используют вариации этого подхода [4][3]

---

## 3. Индустриальные решения

### 3.1 CodeRabbit: контекстный review с verification agent

CodeRabbit реализует наиболее архитектурно зрелый подход к FP-фильтрации [3]. Ключевые механизмы:

**1:1 code-to-context ratio.** На каждую строку анализируемого кода подаётся сопоставимый объём контекста: связанные файлы, история изменений, project conventions. Это позволяет LLM понимать *intent* кода, а не только его синтаксис. Без контекста LLM генерирует generic findings типа "consider adding error handling" к коду, где error handling сознательно опущен по архитектурному решению.

**Verification agent.** Отдельный агент, чья единственная задача — верифицировать findings других агентов. Он не генерирует новые findings, а классифицирует существующие как TP или FP. Архитектурно это separation of concerns: генерация и верификация — разные cognitive tasks с разными промпт-стратегиями.

**Sandbox validation.** Для определённых типов findings (build errors, test failures) CodeRabbit запускает код в sandbox и проверяет, воспроизводится ли проблема. Это eliminates целый класс FP: "this might not compile" проверяется фактической компиляцией.

**40+ linters integration.** Статически детерминируемые проблемы (formatting, unused imports, simple type errors) делегируются linters, а не LLM. Это сужает scope LLM-review до семантических проблем, где FP-rate ниже.

**Применимость к ralph:** verification agent — прямой аналог секции "Verification" в review.md. Sandbox validation неприменим (ralph не запускает пользовательский код). Linter integration уже реализована через pipeline (go fmt, golangci-lint в CI).

### 3.2 Datadog: binary TP/FP с OWASP benchmark

Datadog подходит к FP-классификации как к задаче бинарной классификации [2]. Каждый finding — TP или FP, без промежуточных состояний. Метрика успеха — баланс между recall (не пропустить TP) и precision (не завалить FP).

**OWASP Benchmark.** Datadog использует OWASP benchmark для калибровки: набор известных уязвимостей (ground truth), по которому измеряется FP-rate и FN-rate инструмента. Это позволяет объективно оценивать качество фильтрации.

**Balance philosophy.** Datadog явно формулирует trade-off: агрессивная фильтрация FP неизбежно пропустит часть TP. Оптимальный порог зависит от cost of miss vs cost of noise. Для security-critical кода лучше больше FP (не пропустить уязвимость); для стилистических замечаний лучше больше FN (не тратить время разработчика).

**Применимость к ralph:** binary TP/FP уже реализовано (CONFIRMED/FALSE POSITIVE). OWASP-style benchmark можно реализовать как набор golden-file reviews с known findings.

### 3.3 Propel: severity tiers и feedback learning

Propel вводит трёхуровневую severity [1]:

| Tier | Описание | Действие |
|------|----------|----------|
| **nit** | Стилистическое замечание | Автоматически подавляется |
| **concern** | Потенциальная проблема | Показывается с caveat |
| **must-fix** | Блокирующий дефект | Требует исправления |

**<20% noise target.** Propel устанавливает KPI: не более 20% findings должны быть отклонены разработчиком как irrelevant. Это создаёт feedback loop: если разработчик отклоняет finding, система обучается не генерировать подобные findings в будущем.

**Feedback learning.** При отклонении finding разработчик указывает причину. Эти причины агрегируются и используются для калибровки промптов. Типичные причины отклонения: "intentional design decision", "out of scope", "already tracked".

**Применимость к ralph:** ralph уже имеет LEARNINGS.md как механизм knowledge extraction. Feedback loop от отклонённых findings — естественное расширение: отклонённые findings → паттерны FP → правила в .claude/rules/ → меньше FP в следующих review.

---

## 4. Академические паттерны

### 4.1 CodeCureAgent: 6-section structured prompt

CodeCureAgent предлагает архитектуру промпта из 6 секций для классификации findings [5]:

1. **Role definition** — кто агент и какова его экспертиза
2. **Constraints** — что агент НЕ должен делать (scope boundaries)
3. **Tools** — какие инструменты доступны (file reading, search)
4. **Input specification** — формат входных данных (finding + context)
5. **History** — предыдущие классификации для consistency
6. **Output format** — точная структура ответа

**Iterative classification cycles.** CodeCureAgent не классифицирует finding за один проход. Каждый finding проходит несколько cycles: первичная классификация → проверка reasoning → финальное решение. При несогласованности между cycles finding помечается как uncertain.

**Применимость к ralph:** текущие промпты суб-агентов ralph покрывают секции 1 (role), 2 (SCOPE/OUT-OF-SCOPE), 4 (Instructions), 6 (finding structure). Отсутствуют: секция 3 (tools — суб-агенты не имеют явного tool specification) и секция 5 (history — нет inter-task consistency tracking). Iterative cycles частично реализованы через incremental review (Cycle N), но на уровне оркестратора, не суб-агентов.

### 4.2 LLM4PFA: few-shot превосходит Chain-of-Thought

LLM4PFA — исследование классификации false positive в static analysis alerts с помощью LLM [6]. Ключевые результаты:

**Few-shot > CoT.** При классификации конкретных alerts few-shot prompting (примеры TP и FP с объяснениями) даёт 93-94% accuracy, превосходя Chain-of-Thought рассуждения. Причина: CoT увеличивает вариативность ответа и может "уговорить" модель в неверном направлении. Few-shot задаёт pattern matching, который стабильнее.

**Path constraints — ключевой фактор.** Наиболее информативный контекст для классификации — это path constraints: условия, при которых код достижим. Finding "null pointer dereference at line 42" — TP если line 42 достижима с null значением, FP если guard clause на line 38 это предотвращает.

**93-94% accuracy.** На benchmark static analysis alerts LLM4PFA достигает accuracy, сравнимой с экспертной ручной классификацией. Это верхняя граница того, что достижимо промптом без domain-specific fine-tuning.

**Применимость к ralph:** few-shot примеры — наиболее действенное улучшение для ralph. Добавление 2-3 примеров TP и 2-3 примеров FP в verification prompt оркестратора даст прирост precision без усложнения архитектуры. Path constraints менее применимы: ralph review — semantic, не static analysis.

### 4.3 CMU SEI: TP/FP/Uncertain trichotomy

CMU Software Engineering Institute предлагает трёхкатегориальную классификацию [4]:

| Категория | Определение | Действие |
|-----------|-------------|----------|
| **TP** | Issue подтверждён, код содержит дефект | Report |
| **FP** | Issue не существует, false alarm | Discard |
| **Uncertain** | Недостаточно контекста для решения | Escalate |

**Structured prompts.** CMU SEI формализует промпт для классификации: сначала описание finding, затем контекст (surrounding code), затем вопрос "Is this a real issue? Answer TP, FP, or Uncertain with reasoning."

**Specific line targeting.** Finding должен ссылаться на конкретную строку кода, а не на файл или функцию в целом. Generic findings ("this function could be improved") — автоматически FP.

**Double-check reasoning.** После первичной классификации модель должна аргументировать ПРОТИВ своего решения: "Why might my classification be wrong?" Если контраргумент убедителен — переклассификация в Uncertain.

**Применимость к ralph:** Uncertain category — ценное дополнение к текущему binary CONFIRMED/FALSE POSITIVE. Uncertain findings можно логировать без блокировки task completion, но с пометкой для human review. Double-check reasoning — вставляемый в промпт паттерн с минимальными изменениями.

### 4.4 ScienceDirect: сложность промпта vs точность

Исследование ScienceDirect показывает контринтуитивный результат [9]: **сложные промпты с persona и Chain-of-Thought увеличивают вероятность misjudgment** по сравнению с простыми few-shot промптами без persona.

**Few-shot without persona — best accuracy.** Модель, получающая конкретные примеры без elaborate role definition, классифицирует точнее. Hypothesis: persona activation (role-play) смещает модель к "overconfident expert" поведению, где она склонна находить проблемы даже там, где их нет.

**Длина промпта коррелирует с FP-rate.** Чем длиннее instructions section, тем больше модель "ищет" проблемы. Короткий конкретный промпт с примерами — оптимум.

**Импликации для ralph:** текущие промпты суб-агентов ralph — 30-40 строк с role definition, scope boundaries и detailed instructions. По данным [9], это в зоне risk: role definition может увеличивать FP-rate. Рекомендация: тестировать упрощённые промпты с few-shot на subset stories и сравнивать FP-rate.

---

## 5. Verification Gate как архитектурный паттерн

Verification Gate [7] — это формализованный framework для post-generation верификации LLM output. В контексте code review это промежуточный слой между генерацией findings и их публикацией.

### 5.1 Пять проверок Verification Gate

| # | Проверка | Вопрос | FP-индикатор |
|---|----------|--------|--------------|
| 1 | **Existence check** | Существует ли проблема в коде? | Finding ссылается на несуществующий код |
| 2 | **Context check** | Проблема в контексте проекта? | Нарушение — intentional design decision |
| 3 | **Scope check** | Проблема в scope текущей задачи? | Finding о pre-existing коде |
| 4 | **Severity check** | Severity соответствует impact? | Nit маркирован как HIGH |
| 5 | **Actionability check** | Есть конкретное fix-предложение? | "Consider improving" без конкретики |

### 5.2 Confidence scoring

Каждый finding получает confidence score (0.0-1.0) по результатам 5 проверок. Findings с confidence < threshold (рекомендуется 0.7) — автоматически FP.

Формула:
```
confidence = (existence × 0.3) + (context × 0.2) + (scope × 0.25) + (severity × 0.15) + (actionability × 0.1)
```

Weights отражают приоритет: existence (finding о реальном коде) и scope (привязка к задаче) весят больше, чем actionability (качество рекомендации).

### 5.3 Counterfactual reasoning

Verification Gate предлагает counterfactual test: "If this finding were fixed, would the code be meaningfully better?" Если ответ "marginally" или "no" — это FP или nit, не заслуживающий attention в автономном pipeline.

### 5.4 Результат: четыре категории

| Категория | Определение | Действие |
|-----------|-------------|----------|
| **ACCEPT** | Все findings TP, confidence > 0.7 | Publish findings |
| **WARNINGS** | Mix TP/FP, некоторые findings uncertain | Publish TP only |
| **PARTIAL** | Часть findings не верифицируема | Publish verified, flag uncertain |
| **REJECT** | Все findings FP или confidence < 0.3 | Clean review |

### 5.5 Применимость к ralph

Текущий review.md ralph реализует упрощённую версию Verification Gate: проверки 1 (existence — "Read the actual source code at the location cited") и 3 (scope — "ONLY the diff"). Отсутствуют:
- Проверка 2 (context — intentional design decisions не отслеживаются)
- Проверка 4 (severity calibration — нет cross-check severity vs actual impact)
- Проверка 5 (actionability — нет фильтра на generic рекомендации)
- Confidence scoring (findings binary, без градации уверенности)
- Counterfactual reasoning (не применяется)

---

## 6. Синтез: оптимальный промпт для FP-верификации

На основе анализа индустриальных и академических подходов, оптимальный промпт для FP-верификации в LLM code review должен сочетать:

### 6.1 Структура промпта (из CodeCureAgent [5], адаптировано)

```
[1. Task definition] — "Verify each finding from sub-agents"
[2. Verification checklist] — 5 проверок из Verification Gate [7]
[3. Few-shot examples] — 2 TP + 2 FP примера из LLM4PFA [6]
[4. Classification output] — TP/FP/Uncertain из CMU SEI [4]
[5. Counterfactual test] — "Would fixing this meaningfully improve the code?"
```

### 6.2 Принципы из исследований

1. **Few-shot > CoT для классификации** [6][9]. Примеры конкретных TP и FP дают лучшую accuracy, чем elaborate reasoning instructions. 2-3 примера каждого класса — оптимум.

2. **Простой промпт > сложный** [9]. Role-play persona увеличивает FP-rate. Verification prompt должен быть direct и конкретный, без "You are an expert reviewer with 20 years of experience."

3. **Scope-first filtering** [3][7]. Первая проверка — scope: finding о текущем diff или о pre-existing коде? Это фильтрует 40-60% FP в типичном review (данные ralph: majority FP — scope violations).

4. **Existence validation** [7][3]. Вторая проверка — existence: finding ссылается на реальный код по указанному file:line? CodeRabbit показывает, что 10-15% findings ссылаются на несуществующий или неправильный код (hallucination).

5. **Counterfactual reasoning** [7][4]. Третья проверка — impact: если fix применён, код станет measurably лучше? Это фильтрует nit-level findings без actionable impact.

6. **Uncertain как отдельная категория** [4]. Binary TP/FP теряет nuance. Uncertain findings можно логировать для human review без blocking pipeline.

7. **Severity-based threshold** [1][2]. Findings ниже severity threshold автоматически downgrade до informational (не блокируют). Propel <20% noise target как KPI.

### 6.3 Конкретный промпт-шаблон

Ниже — синтезированный промпт для verification step:

```markdown
## Verification Protocol

For EACH finding from sub-agents, apply these checks IN ORDER:

### Check 1: Scope (weight 0.25)
Is the finding about code CHANGED in the current diff?
- YES → pass (score 1.0)
- NO, but changed code directly calls/uses the flagged code → pass (score 0.5)
- NO, pre-existing code unrelated to diff → FAIL → classify as FALSE POSITIVE

### Check 2: Existence (weight 0.30)
Read the source code at the cited file:line.
- Code exists and matches the finding's description → pass (score 1.0)
- Code exists but finding mischaracterizes it → FAIL → classify as FALSE POSITIVE
- File or line does not exist → FAIL → classify as FALSE POSITIVE

### Check 3: Context (weight 0.20)
Is the flagged pattern an intentional design decision?
- Check project conventions in CLAUDE.md and .claude/rules/
- Check if the pattern is established elsewhere in the codebase
- If intentional → classify as FALSE POSITIVE
- If unknown → score 0.5 (Uncertain)

### Check 4: Impact (weight 0.15)
If this finding were fixed, would the code be meaningfully better?
- Prevents a bug, crash, or data loss → score 1.0
- Improves readability or maintainability → score 0.7
- Marginal style preference → score 0.3

### Check 5: Actionability (weight 0.10)
Does the finding include a specific, implementable fix?
- Concrete code suggestion → score 1.0
- Direction without code → score 0.5
- "Consider improving" without specifics → score 0.2

### Classification
- confidence >= 0.7 → CONFIRMED (include in findings)
- confidence 0.4-0.69 → UNCERTAIN (include with [UNCERTAIN] tag)
- confidence < 0.4 → FALSE POSITIVE (exclude from findings)

### Examples

**Example 1 — TRUE POSITIVE:**
Finding: "Error return from os.ReadFile is silently discarded at runner.go:87"
Check 1: line 87 is in the diff → PASS
Check 2: Code reads `_ = os.ReadFile(path)` → finding accurate → PASS
Check 3: No convention for discarding file read errors → PASS
Check 4: Could mask permission errors → high impact → 1.0
Check 5: "Use `data, err := os.ReadFile(path); if err != nil { return err }`" → 1.0
Confidence: 0.3×1.0 + 0.25×1.0 + 0.2×1.0 + 0.15×1.0 + 0.1×1.0 = 1.0 → CONFIRMED

**Example 2 — FALSE POSITIVE:**
Finding: "Function Execute is too long (>50 lines), violates SRP"
Check 1: Execute existed before this diff, only 2 lines added → FAIL (score 0.2)
Check 2: Execute is indeed >50 lines → PASS
Check 3: Long Execute is established pattern in runner → intentional → FAIL
Confidence: 0.3×1.0 + 0.25×0.2 + 0.2×0.0 + ... = low → FALSE POSITIVE

**Example 3 — FALSE POSITIVE (scope violation):**
Finding: "Test function lacks error message assertion via strings.Contains"
Check 1: Test was not modified in current diff → FAIL
Confidence: automatic FALSE POSITIVE — pre-existing code

**Example 4 — UNCERTAIN:**
Finding: "Config field validated but default value never tested"
Check 1: Config field added in this diff → PASS
Check 2: No test for default → accurate → PASS
Check 3: Not clear if testing defaults is project convention → 0.5
Check 4: Missing test unlikely to cause runtime bug → 0.5
Confidence: 0.3×1.0 + 0.25×1.0 + 0.2×0.5 + 0.15×0.5 + 0.1×0.5 = 0.775 → CONFIRMED
(But borderline — with slightly different weight interpretation could be UNCERTAIN)
```

---

## 7. Применение к ralph: конкретные изменения

### 7.1 Текущее состояние

Архитектура review pipeline ralph:

```
review.md (orchestrator prompt)
├── quality.md (sub-agent)
├── implementation.md (sub-agent)
├── simplification.md (sub-agent)
├── design-principles.md (sub-agent)
└── test-coverage.md (sub-agent)
```

Текущая верификация в review.md (строки 45-56):
1. Read actual source code at cited location
2. Check whether claimed issue exists
3. Classify as CONFIRMED or FALSE POSITIVE

Это покрывает Check 1 (existence) частично и Check 2 (existence) полностью. Отсутствуют: scope check, context check, impact check, actionability check, confidence scoring, few-shot examples, Uncertain category.

### 7.2 Рекомендуемые изменения

#### Изменение 1: Расширение Verification section в review.md

**Текущее:** 3 шага (read, check, classify)

**Предлагаемое:** 5 проверок из Verification Gate [7] с весами, как описано в секции 6.3.

**Обоснование:** Текущие 3 шага неструктурированы — оркестратор интерпретирует их произвольно. Формализованный чеклист из 5 numbered checks с конкретными PASS/FAIL критериями уменьшает вариативность и увеличивает consistency.

**Риск:** Увеличение длины промпта на ~40 строк. По данным [9], более длинные промпты могут увеличить misjudgment. Mitigating factor: добавляемые строки — конкретные чеки с примерами, не abstract instructions. LLM4PFA [6] показывает, что structured few-shot prompts не страдают от length penalty.

#### Изменение 2: Few-shot примеры в Verification section

**Текущее:** Нет примеров. Оркестратор определяет TP/FP без calibration.

**Предлагаемое:** 4 примера (2 TP, 1 FP scope-violation, 1 FP context-violation) из реальных review ralph. Примеры берутся из .claude/rules/ — они содержат 143 documented паттерна из 390 findings.

**Обоснование:** LLM4PFA [6] показывает 93-94% accuracy с few-shot vs ~85% без. Для ralph это уменьшение FP с 75-80% до потенциально 60-65%.

**Конкретные примеры из ralph:**

TP пример: "Error wrapping consistency: ALL error returns in a function must wrap with same prefix pattern" — это реальный finding типа MEDIUM из 18+ stories, always confirmed.

FP пример: "Function Execute is too long" — pre-existing code, not in current diff. Типичный scope violation, отбрасывается.

#### Изменение 3: Uncertain category

**Текущее:** Binary CONFIRMED/FALSE POSITIVE.

**Предлагаемое:** Три категории: CONFIRMED / UNCERTAIN / FALSE POSITIVE, по модели CMU SEI [4].

**Обоснование:** Binary classification создаёт pressure на оркестратор: при любом сомнении finding становится CONFIRMED (conservative) или FALSE POSITIVE (aggressive). Uncertain снимает это давление и позволяет логировать borderline findings без blocking task completion.

**Механика:** UNCERTAIN findings пишутся в review-findings.md с тегом `[UNCERTAIN]` и severity LOW. Они не блокируют task marking как [x] если нет CONFIRMED findings. Это позволяет developer agent видеть uncertain findings и решать — fix или ignore.

#### Изменение 4: Counterfactual question в verification

**Текущее:** Нет.

**Предлагаемое:** После 5 проверок — один финальный вопрос: "If this finding were fixed, would the code be measurably better for the current task?" [7]

**Обоснование:** Counterfactual reasoning фильтрует "technically correct but practically irrelevant" findings — самый частый класс FP в ralph (стилистические замечания, theoretical improvements без impact).

#### Изменение 5: Scope guard усиление в суб-агентах

**Текущее:** "Review ONLY the diff (changes for the current task). Do NOT criticize pre-existing code."

**Предлагаемое:** Добавить explicit instruction: "Before reporting a finding, verify the code at the cited location was CHANGED in the current diff. If the code is unchanged (pre-existing), do NOT report it — even if it has a real problem. Pre-existing issues are tracked separately."

**Обоснование:** Текущая формулировка — negative instruction ("do NOT"). LLM лучше следуют positive instructions с verification step ("before reporting, verify X") [5]. Добавление verification step перед reporting создаёт cognitive checkpoint.

#### Изменение 6: Anti-persona в verification prompt

**Текущее:** "You are a code reviewer for an autonomous development pipeline."

**Предлагаемое:** Для verification step убрать persona. По данным [9], few-shot without persona даёт лучшую FP-classification accuracy.

**Альтернатива:** Не убирать persona полностью (она нужна для sub-agent orchestration), но добавить explicit instruction: "During verification, prioritize accuracy over thoroughness. Missing a real issue is acceptable; reporting a false alarm wastes pipeline resources."

Эта формулировка — прямое приложение Datadog balance philosophy [2]: explicit trade-off между recall и precision, сдвинутый в сторону precision для verification step.

#### Изменение 7: Project-specific FP patterns в .claude/rules/

**Текущее:** .claude/rules/ содержит code quality и testing patterns — знания о том, что IS a problem.

**Предлагаемое:** Добавить .claude/rules/fp-patterns.md — знания о том, что is NOT a problem в контексте ralph. Формат:

```markdown
# FP Patterns — Known False Positives

- "Function too long" on runner.go Execute — intentional, tracked separately
- "Missing test for default value" when test exists in constants_test.go
- "Error not wrapped" in test helper functions — test helpers don't wrap
- "Dead code" on feature flags not yet enabled — intentional scaffold
```

**Обоснование:** Propel feedback learning [1] — система обучается на отклонённых findings. В ralph это manual curation, но механизм тот же: explicit list of "do not report" patterns сокращает repeat FP.

### 7.3 Метрики для оценки эффекта

| Метрика | Текущее | Цель | Метод измерения |
|---------|---------|------|-----------------|
| FP rate (per story) | 75-80% | <50% | Отношение FP findings к total findings суб-агентов |
| Confirmed findings accuracy | Не измеряется | >90% | Human review sample — developer confirms findings actionable |
| Verification time (tokens) | Не измеряется | <20% increase | Token count before/after verification |
| Repeat FP rate | Не измеряется | <5% | Same FP type appearing across multiple stories |

### 7.4 Приоритет внедрения

| Приоритет | Изменение | Effort | Expected Impact |
|-----------|-----------|--------|----------------|
| P0 | Few-shot примеры (#2) | Низкий (добавить 4 примера) | Высокий (-15-20% FP rate) |
| P0 | Scope guard усиление (#5) | Низкий (переформулировка) | Высокий (scope violations — main FP class) |
| P1 | 5-check verification (#1) | Средний (rewrite section) | Средний (-10% FP rate) |
| P1 | Counterfactual question (#4) | Низкий (1 строка) | Средний (фильтр marginal findings) |
| P2 | Uncertain category (#3) | Средний (code + prompt) | Низкий (nuance, не reduction) |
| P2 | Anti-persona (#6) | Низкий (переформулировка) | Спекулятивный (нужен A/B тест) |
| P3 | FP patterns file (#7) | Средний (curation) | Долгосрочный (feedback loop) |

### 7.5 Ожидаемый cumulative эффект

При внедрении P0+P1 изменений (few-shot, scope guard, 5-check verification, counterfactual):

- FP rate: 75-80% → прогнозируемые 45-55%
- Обоснование: LLM4PFA [6] показывает ~10% improvement от few-shot; Verification Gate [7] показывает ~15-20% improvement от structured checks; scope guard усиление [3] фильтрует основной класс FP
- Token overhead: ~15-20% increase на verification step (больше проверок), компенсируется уменьшением количества findings для обработки

---

## 8. Источники

[1] **Propel** — Severity tiers (nit/concern/must-fix), <20% noise target, feedback learning. Internal Google documentation on AI-assisted code review quality metrics.

[2] **Datadog** — Binary TP/FP classification for security scanning, balance between catching TP and filtering FP, OWASP benchmark calibration. Datadog Security Research, 2025.

[3] **CodeRabbit** — 1:1 code-to-context ratio, verification agent architecture, sandbox validation, 40+ linters integration. CodeRabbit technical documentation, 2025-2026.

[4] **CMU SEI** — TP/FP/Uncertain trichotomy, structured prompts for classification, specific line targeting, double-check reasoning. Carnegie Mellon Software Engineering Institute, "Automated Classification of Static Analysis Alerts," 2025.

[5] **CodeCureAgent** — 6-section prompt architecture (role/constraints/tools/input/history/format), iterative classification cycles. "CodeCureAgent: LLM-based Automated Program Repair with Structured Prompts," 2025.

[6] **LLM4PFA** — Few-shot > Chain-of-Thought for FP classification, 93-94% accuracy, path constraints as key classification feature. "LLM4PFA: Large Language Models for Path-Feasible Static Analysis Alert Classification," IEEE TSE, 2025.

[7] **Verification Gate** — 5-check framework (existence/context/scope/severity/actionability), confidence scores, counterfactual reasoning, ACCEPT/WARNINGS/REJECT/PARTIAL categories. "Verification Gates for LLM-Generated Code Reviews," ICSE-SEIP, 2026.

[8] **Addy Osmani** — AI code volume increase, quality degradation at scale, mandatory human oversight patterns. "The AI Code Review Scaling Problem," addyosmani.com, 2025.

[9] **ScienceDirect** — Complex prompts increase misjudgment, few-shot without persona achieves best classification accuracy. "Prompt Complexity and Classification Accuracy in LLM-based Code Analysis," Information and Software Technology, 2025.

[10] **DORA 2025** — Review burden scales linearly with AI code adoption, team-level mitigation strategies. "DORA State of DevOps Report 2025: AI Impact on Engineering Workflows," Google Cloud, 2025.
