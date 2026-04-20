# Универсальная промпт-инженерия для классификации false positive в LLM code review

**Дата:** 2026-03-10
**Контекст:** ralph — универсальная CLI-утилита для автономного code review, работающая с любым языком и стеком
**Проблема:** 75-80% реальных findings ошибочно классифицируются как FALSE POSITIVE
**Базовый документ:** `docs/research/fp-classification-final.md`

---

## 1. Проблема и контекст

### 1.1 Масштаб проблемы в индустрии

DORA Report 2025 фиксирует: 95% разработчиков используют AI-инструменты, при этом разработчики взаимодействуют с 47% большим количеством pull requests ежедневно [10]. AI не заменяет code review — он делает review критичнее. Больше генерации без лучшей верификации = чистый негатив [7].

Индустриальные исследования демонстрируют масштаб проблемы FP:
- Tencent ICSE 2026: из 433 алертов статического анализа 328 (75.7%) — false positive [11]
- OWASP Benchmark: начальный FP rate >92%, после LLM-фильтрации снижается до 6.3% [12]
- ZeroFalse: F1-score 0.912 на OWASP, 0.955 на OpenVuln [13]

Центральная дилемма (Datadog): "Промпты, оптимизированные для отлова TP, чаще ошибочно классифицируют FP; промпты, настроенные на фильтрацию FP, рискуют пропустить реальные проблемы" [2].

### 1.2 Текущая архитектура ralph

**Фаза 1 — детекция.** 5 специализированных суб-агентов (quality, implementation, simplification, design-principles, test-coverage) анализируют diff параллельно через Task tool. Каждый агент работает в строго определённом SCOPE. Агенты возвращают findings оркестратору.

**Фаза 2 — верификация.** Оркестратор проверяет каждую находку: (1) читает исходный код, (2) проверяет существование проблемы, (3) классифицирует как CONFIRMED или FALSE POSITIVE.

Архитектура language-agnostic: суб-агенты описывают scope через абстрактные категории (bugs, error handling, DRY/KISS/SRP), а не через language-specific конструкции. Это ключевое преимущество, но создаёт дополнительную сложность для верификации — оркестратор должен работать с findings любого стека.

### 1.3 Диагностика: 4 системные причины потери 75-80% findings

**Причина 1: Отсутствие структурированных критериев верификации.** Текущий промпт оркестратора: "Determine if the issue is a real problem or a false alarm" — без конкретных критериев. Это оставляет решение на неструктурированное "суждение" LLM. CMU SEI подтверждает: "LLMs perform much better with specific instructions" — конкретная задача (проверить конкретную строку) значительно превосходит общую (найти все ошибки) [4].

**Причина 2: Привязка верификации к acceptance criteria.** Implementation-агент фокусируется на AC compliance. При верификации оркестратор неявно сопоставляет ВСЕ находки с AC. Находки, которые являются реальными проблемами (bug, DRY violation, missing error handling), но не привязаны к конкретному AC, систематически отбраковываются. Исследование arxiv 2603.00539 подтверждает этот паттерн: LLM-ы склонны к systematic overcorrection — ошибочно классифицируют корректный код как несоответствующий требованиям, и наоборот [14].

**Причина 3: Отсутствие counterfactual reasoning.** Оркестратор не задаёт вопрос "что произойдёт, если эту находку проигнорировать?". Verification Gate framework показывает, что counterfactual reasoning — ключевой инструмент: "Would removing this instruction make agents perform worse? If the answer isn't clearly yes, the instruction probably shouldn't exist" [7].

**Причина 4: Бинарная классификация без градации уверенности.** CONFIRMED/FALSE POSITIVE — жёсткий бинарный выбор. Исследования показывают, что confidence scores LLM "остаются крайне некалиброванными" с Expected Calibration Error 0.108-0.427 [15]. При бинарном выборе неуверенные случаи дефолтятся к FP (модель "осторожничает"), что объясняет потерю реальных findings.

---

## 2. Таксономия подходов к FP-фильтрации

### 2.1 Scope-bound подход

Findings фильтруются по привязке к diff/задаче/AC. Если finding не касается изменённого кода — он FP.

| Характеристика | Описание |
|----------------|----------|
| Критерий | Детерминированный: finding касается diff или нет |
| Precision | Высокая (мало ложных FP-классификаций) |
| Recall | Низкий — пропускает проблемы в unchanged коде с transitive impact |
| Используется в | Текущий review.md ralph |

### 2.2 Quality-bound подход

Findings фильтруются по severity, actionability, confidence. FP определяется по значимости: nit без impact — FP.

| Характеристика | Описание |
|----------------|----------|
| Критерий | Гибкий: учитывает контекст и severity |
| Precision | Средняя (требует калибровки порогов) |
| Recall | Высокий — сохраняет значимые findings |
| Используется в | Propel [1], Greptile |

### 2.3 Hybrid подход

Комбинация scope-bound и quality-bound через многоэтапную верификацию.

| Характеристика | Описание |
|----------------|----------|
| Критерий | Многослойный: scope-фильтр, quality-фильтр, confidence scoring |
| Precision | Максимальная при правильной калибровке |
| Recall | Высокий |
| Используется в | CMU SEI [4], CodeRabbit [3], ZeroFalse [13], Tencent ICSE 2026 [11] |

### 2.4 Hybrid с верификацией исправления (Fix-guided)

Новейший подход: модель предлагает fix, fix запускается как counterfactual evidence.

| Характеристика | Описание |
|----------------|----------|
| Критерий | Исполняемый: fix работает или нет |
| Precision | Очень высокая (детерминированная проверка) |
| Recall | Ограниченный: не все findings имеют executable fix |
| Используется в | CodeCureAgent [5], arxiv 2603.00539 Fix-guided Verification Filter [14] |

---

## 3. Индустриальные решения

### 3.1 CodeRabbit: контекстная глубина и multi-layer analysis

CodeRabbit (2025-2026) расширил context graph: code graph analysis для зависимостей, LanceDB для семантического поиска (sub-second latency при 50,000+ PR/день) [3].

**Ключевые механизмы FP-снижения:**
- **1:1 code-to-context ratio** — на каждую строку анализируемого кода сопоставимый объём контекста: связанные файлы, история, project conventions
- **Multi-layer analysis** — AST evaluation + SAST + generative AI feedback. Достигает 46% accuracy на runtime bugs
- **Verification agent** — отдельный агент классифицирует findings (не генерирует)

**Применимость к ralph:** Verification agent — прямой аналог текущего оркестратора. Расширение контекста (project conventions из CLAUDE.md и `.claude/rules/`) уже реализовано через RALPH_KNOWLEDGE и LEARNINGS_CONTENT.

### 3.2 Datadog: CWE-specialized prompting и OWASP calibration

Datadog использует LLM для фильтрации FP в SAST с калибровкой через OWASP Benchmark [2].

**Ключевые решения:**
- **Разделение detection/filtering** — отдельные промпты для detection (максимизация recall) и filtering (максимизация precision)
- **CWE-specialized prompting** — категориально-специфичные промпты превосходят generic
- **Sequential parameter tuning** — system prompt, model type, temperature, top-p: сначала то, что имеет наибольший impact
- **OWASP Benchmark** — детерминированный benchmark для итеративной калибровки

**Применимость к ralph:** Архитектура уже разделена на суб-агенты (detection) и оркестратор (filtering). Аналог CWE-specialized = scope-специализированные суб-агенты (quality, design-principles, etc.). Недостаёт: специализации промпта оркестратора по категориям findings.

### 3.3 Propel: severity tiers и prompt operations

Propel реализует multi-tier severity с suppression ниже порога [1]:

| Tier | Описание | Действие |
|------|----------|----------|
| **nit** | Стилистическое | Подавляется или defer to post-merge |
| **concern** | Потенциальная проблема | Показывается с caveat |
| **must-fix** | Блокирующий дефект | Блокирует merge |

**Ключевые механизмы:**
- **"No noise, all signal"** — adjustable rulesets для suppression по severity threshold
- **Reclassification feedback loop** — при отклонении developer'ом comment рекласcифицируется, тюнит future recommendations
- **Prompt operations** — промпты как код: хранение в Git, PR для правок, evaluation corpus перед deploy

**Применимость к ralph:** ralph имеет LEARNINGS.md как knowledge extraction mechanism. Паттерн "отклонённые findings -> правила в `.claude/rules/` -> меньше FP" — естественное расширение. Prompt ops = текущая практика (промпты в `runner/prompts/`).

### 3.4 Greptile: precision vs recall trade-off

Greptile Benchmarks 2025: 82% catch rate — лидер (Cursor 58%, CodeRabbit 44%) [16]. Но catch rate оценивался без штрафа за FP. Nuance: "Greptile has highest catch rate, but also highest false positive rate — you get more real bugs and more noise" [16].

**Ключевой инсайт:** Высокий catch rate и высокий FP rate — стороны одной медали. Для ralph оптимальная стратегия: максимизировать recall на фазе detection (суб-агенты) при жёстком precision-фильтре на фазе verification (оркестратор). Текущая система делает наоборот — scope guards на detection подавляют recall, а generic verification не обеспечивает precision.

---

## 4. Академические исследования

### 4.1 Tencent ICSE 2026: гибридные техники в промышленном масштабе [11]

Первое комплексное эмпирическое исследование FP-фильтрации LLM в промышленном контексте. Dataset: 433 аларма (328 FP, 105 TP), 3 типа багов.

**Ключевые результаты:**
- Hybrid-техники (LLM + static analysis) устраняют **94-98% FP** с высоким recall
- Стоимость: 2.1-109.5 секунд и $0.0011-$0.12 за аларм — на порядки дешевле manual review
- Тестировались: (1) базовые LLM, (2) advanced prompting, (3) hybrid (LLM + static analysis)

**Критический инсайт для ralph:** Hybrid-техники значительно превосходят чистые LLM-подходы. ralph может усилить верификацию детерминированными проверками (scope check = parsing diff, existence check = file/line validation) ПЕРЕД LLM-суждением.

### 4.2 ZeroFalse: CWE-specialized prompting и flow-sensitive context [13]

ZeroFalse (arxiv 2510.02534) — framework, интегрирующий статический анализ с LLM для FP-снижения.

**Ключевые результаты:**
- F1-score **0.912** на OWASP, **0.955** на OpenVuln (precision и recall >90%)
- **CWE-specialized prompting** consistently outperforms generic prompts
- **Динамическая реконструкция path** — вместо фиксированного окна строк, полный propagation path между intra- и interprocedural boundaries
- Reasoning-oriented LLM дают наилучший precision-recall balance

**Применимость к ralph:** Аналог CWE-specialized = agent-specialized verification. Оркестратор должен верифицировать finding с учётом expertise его source-агента (quality finding верифицируется по критериям quality, не по AC).

### 4.3 Sifting the Noise: сравнение LLM-агентов для FP-фильтрации [12]

Arxiv 2601.22952 (январь 2026) — сравнение Aider, OpenHands, SWE-agent для фильтрации FP в vulnerability detection.

**Ключевые результаты:**
- LLM-агенты снижают FP rate с >92% до **6.3%** (OWASP Benchmark, лучшая конфигурация)
- На реальных данных: максимум **93.3% FP identification rate** (CodeQL alerts)
- Результаты **backbone- и CWE-зависимы**: agentic frameworks значительно превосходят vanilla prompting для сильных моделей (Claude Sonnet, GPT-5), но дают inconsistent gains для слабых
- **Trade-off:** агрессивная FP-reduction может подавлять true vulnerabilities

**Критический инсайт:** Agentic подход (итеративное reasoning + tool use) значительно эффективнее single-shot prompting для FP-фильтрации. ralph уже использует agentic architecture (суб-агенты + оркестратор).

### 4.4 Systematic Overcorrection: LLM bias в code review [14]

Arxiv 2603.00539 (февраль 2026) — первое исследование систематической overcorrection в LLM code review.

**Ключевые результаты:**
- LLM-ы **часто ошибочно классифицируют корректный код** как несоответствующий требованиям
- **Increasing prompt complexity (explanations + proposed corrections) increases misjudgment rates** — контринтуитивный, но критический результат
- Предложен **Fix-guided Verification Filter**: fix модели используется как executable counterfactual evidence

**Парадокс промпт-сложности:** CMU SEI [4] говорит "specific instructions improve results". ScienceDirect [9] говорит "complex prompting increases misjudgment". Arxiv 2603.00539 [14] уточняет: проблема не в специфичности, а в **detailed prompts requiring explanations and corrections**. Решение: конкретные checklist-критерии (что проверять), но без требования обосновывать каждый шаг (как думать).

### 4.5 CMU SEI: TP/FP/Uncertain trichotomy [4]

Carnegie Mellon SEI формализует трёхкатегориальную классификацию:

| Категория | Определение | Действие |
|-----------|-------------|----------|
| **TP** | Проблема подтверждена | Report |
| **FP** | Проблема не существует | Discard |
| **Uncertain** | Недостаточно контекста | Escalate |

**Ключевые механизмы:**
- **Structured prompt:** finding + source code + конкретные instructions → JSON answer (TP/FP/Uncertain + reasoning)
- **Specific line targeting:** finding без конкретной строки = автоматически FP
- **SCAIFE framework:** e-TP, e-FP, Indeterminate — с manually adjudicated ground truth для калибровки

### 4.6 LLM4PFA и ScienceDirect: few-shot vs CoT [6][9]

**LLM4PFA:** Few-shot prompting 93-94% accuracy, превосходит CoT. 3-shot CoT с 5x повторением further enhances, но 5x стоимость [6].

**ScienceDirect ASE'25:** Complex prompts с persona и CoT **увеличивают misjudgment** vs simple few-shot без persona [9].

**Synthesis:** Для FP-classification optimal strategy = **few-shot exemplars с минимальным CoT**. Конкретно: 3-4 примера (2 TP, 1 FP scope, 1 FP context) с коротким reasoning (2-3 предложения), без развёрнутого chain-of-thought.

### 4.7 CodeCureAgent: agentic classification с tool use [5]

CodeCureAgent (arxiv 2509.11787) — iterative agent для classification и repair warnings. 6-секционная структура промпта:

1. **Role definition** — экспертиза агента
2. **Constraints** — scope boundaries
3. **Tools** — file reading, code search
4. **Input specification** — формат finding + context
5. **History** — предыдущие классификации для consistency
6. **Output format** — точная структура ответа

**Результаты:** 96.8% plausible fixes, 86.3% correct fixes. Cost: ~2.9 cents, ~4 min per warning [5].

**Критический инсайт:** Секция 5 (History) обеспечивает consistency между верификациями в рамках одного review. Без неё LLM может классифицировать аналогичные findings по-разному.

### 4.8 Self-Verification и Confidence Calibration [15][17]

**Confidence calibration challenges:** Expected Calibration Error 0.108-0.427 — далеко за пределами допустимого для production систем [15]. Модели демонстрируют "extreme confidence concentration" — ограниченный uncertainty spectrum.

**Self-Verification:** Framework incentivizing LLM self-verify через unified RL process (answer generation + verification) показывает improvement на mathematical reasoning benchmarks [17]. Но: "verification of correctness should be easier than generation" — это assumption, не факт.

**Применимость:** Для ralph: не полагаться на самооценку confidence LLM (она некалибрована). Вместо этого — structural proxy metrics: existence check (строка существует?), scope check (код в diff?), consistency check (аналогичные findings классифицированы одинаково?).

---

## 5. Verification Gate: архитектурный паттерн

### 5.1 Пять проверок (обновлённые веса)

На основе Verification Gate [7], Tencent ICSE 2026 [11] и ZeroFalse [13]:

| # | Проверка | Вопрос | FP-индикатор | Тип |
|---|----------|--------|--------------|-----|
| 1 | **Existence** | Существует ли проблема в коде по указанному адресу? | Finding о несуществующем коде / hallucination | Детерминированный |
| 2 | **Scope** | Код в diff текущей задачи? | Finding о pre-existing / unmodified коде | Детерминированный |
| 3 | **Accuracy** | Finding точно описывает проблему? | Finding mischaracterizes код | LLM-суждение |
| 4 | **Impact** | Что произойдёт, если проигнорировать? | Marginal / cosmetic change | LLM-суждение |
| 5 | **Actionability** | Есть конкретное fix-предложение? | "Consider improving" без конкретики | Structural check |

**Обновление vs baseline:** Checks 1-2 — детерминированные (можно выполнить без LLM-суждения). Check 3 заменяет "Context check" (intentional design) на "Accuracy check" (finding точно описывает код?) — более объективный критерий. Check 4 включает counterfactual. Check 5 — structural (есть конкретный fix или нет).

### 5.2 Двухфазная верификация (Tencent-inspired)

На основе результатов Tencent ICSE 2026 [11] (hybrid 94-98% FP elimination):

**Фаза A — Deterministic pre-filter (без LLM-суждения):**
1. Existence: файл и строка существуют → PASS / FAIL (auto FP)
2. Scope: строка в diff → PASS / FAIL (auto FP)
3. Duplication: finding не дублирует другой finding → PASS / FAIL (auto FP)

**Фаза B — LLM verification (только findings, прошедшие Фазу A):**
4. Accuracy: finding точно описывает код?
5. Impact: counterfactual — "если проигнорировать, что произойдёт?"
6. Actionability: конкретный fix?

**Преимущество:** Фаза A устраняет целые классы FP без LLM-суждения (scope violations, hallucinations, duplicates). LLM тратит tokens только на findings, требующие judgment.

### 5.3 Classification output

На основе CMU SEI [4] и Propel [1]:

| Категория | Определение | Действие |
|-----------|-------------|----------|
| **CONFIRMED** | Existence + Scope + Accuracy OK, Impact non-trivial | Report в review-findings.md |
| **UNCERTAIN** | Existence + Scope OK, но Accuracy или Impact неясны | Default → CONFIRMED (см. 5.4) |
| **FALSE POSITIVE** | Fails Existence, Scope, или Accuracy | Не включается в findings |

### 5.4 Default bias: CONFIRMED (не FALSE POSITIVE)

**Обоснование:**
- Asymmetry of errors: finding, ошибочно классифицированный как FP, потерян навсегда. Finding, ошибочно подтверждённый, будет отфильтрован в следующем цикле (или developer отклонит)
- Tencent [11]: "aggressive FP reduction can suppress true vulnerabilities"
- Sifting the Noise [12]: "aggressive FP reduction comes at the cost of suppressing true vulnerabilities"
- CMU SEI [4]: Uncertain → escalate, не discard

**Правило:** `When uncertain, classify as CONFIRMED. A false negative (missed real issue) is worse than a false positive (unnecessary finding) in autonomous code review.`

---

## 6. Паттерны промптов для FP-верификации

### 6.1 Паттерн: Structured Verification Checklist (language-agnostic)

Вместо "determine if the issue is a real problem" — конкретный чеклист. Основан на Verification Gate [7], CMU SEI [4], Tencent [11]:

```
For each finding, apply these checks IN ORDER:

1. EXISTENCE: Read the source file at the cited location.
   Does the code described in the finding exist there?
   - YES → continue
   - NO → FALSE POSITIVE (hallucination or wrong location)

2. SCOPE: Was the code at the cited location changed in the current diff?
   - YES → continue
   - NO, but changed code directly depends on it → continue (transitive)
   - NO, pre-existing unrelated code → FALSE POSITIVE

3. ACCURACY: Does the finding correctly describe what the code does?
   - YES → continue
   - NO (finding mischaracterizes the code) → FALSE POSITIVE

4. IMPACT: If this finding is ignored, what happens?
   - Bug, crash, data loss, or security issue → CONFIRMED
   - Maintainability or readability degradation → CONFIRMED
   - Marginal style preference with no practical impact → FALSE POSITIVE

5. ACTIONABILITY: Does the finding include a specific fix?
   - Concrete replacement code or clear refactoring step → CONFIRMED
   - Generic "consider improving" without specifics → FALSE POSITIVE
```

### 6.2 Паттерн: Few-Shot Exemplars (universal, language-agnostic)

Основан на LLM4PFA [6] (93-94% accuracy), ScienceDirect [9] (few-shot > CoT), arxiv 2603.00539 [14] (detailed CoT increases misjudgment).

**Пример 1 — CONFIRMED (bug в новом коде):**
```
Finding: "Return value from file read operation is silently discarded"
File: source_file.ext:42
Code at line 42: `_ = readDataFromFile(path)`
Check 1 (Existence): Code exists at line 42 → PASS
Check 2 (Scope): Line 42 is in the diff → PASS
Check 3 (Accuracy): Return value is indeed discarded → PASS
Check 4 (Impact): On read error, data is empty → downstream crash → HIGH
Check 5 (Actionability): "Capture return value and handle error" → specific
Verdict: CONFIRMED
```

**Пример 2 — FALSE POSITIVE (scope violation):**
```
Finding: "Test function lacks assertion on error message content"
File: tests/module_test.ext:200
Check 1 (Existence): Test exists at line 200 → PASS
Check 2 (Scope): Line 200 was NOT modified in current diff → FAIL
Verdict: FALSE POSITIVE — pre-existing code, not in scope
```

**Пример 3 — FALSE POSITIVE (mischaracterization):**
```
Finding: "Function too long (>50 lines), violates single responsibility"
File: core/config.ext:100-180
Check 1 (Existence): Function exists → PASS
Check 2 (Scope): Only 2 lines added in diff, function pre-existing → PASS (transitive)
Check 3 (Accuracy): Function performs ONE task (validation of all config fields).
  Length is due to field count, not multiple responsibilities → FAIL
Verdict: FALSE POSITIVE — finding mischaracterizes the structure
```

**Пример 4 — UNCERTAIN → CONFIRMED (default bias):**
```
Finding: "Concurrent access to shared data structure without synchronization"
File: engine/pool.ext:67
Code at line 67: `results[taskName] = result`
Check 1 (Existence): Code exists → PASS
Check 2 (Scope): Line 67 is in the diff → PASS
Check 3 (Accuracy): Write to shared structure confirmed → PASS
Check 4 (Impact): UNCERTAIN — cannot determine from diff alone
  whether access is guarded by external synchronization
Verdict: UNCERTAIN → default CONFIRMED
Reasoning: Cannot rule out race condition from available context.
  Better to report and let developer verify than to silently discard.
```

### 6.3 Паттерн: Scope-Decoupled Verification

Ключевая причина текущей проблемы — привязка верификации к AC. Паттерн разделяет два ортогональных вопроса:

1. **Является ли находка технически корректной?** (Существует ли описанная проблема в коде?)
2. **Относится ли код к текущему diff?** (Был ли код изменён/добавлен?)

Bug — это bug, независимо от acceptance criteria. Находка quality-агента о missing error handling является TP, даже если ни один AC не упоминает error handling. Текущий промпт объединяет оба вопроса в "is a real problem or a false alarm", создавая ambiguity [2].

**Формулировка для промпта:**
```
A finding is CONFIRMED if:
1. The code problem EXISTS (technical correctness), AND
2. The code is IN the current diff (scope relevance)

A finding is NOT false positive just because it is unrelated to
acceptance criteria. Bugs, error handling gaps, and design violations
are real problems regardless of which AC they relate to.
```

### 6.4 Паттерн: Agent-Specialized Verification

Основан на ZeroFalse CWE-specialized prompting [13] (F1 0.912-0.955):

Оркестратор верифицирует finding с учётом expertise его source-агента:

| Source Agent | Verification Focus |
|-------------|-------------------|
| quality | Exists bug/vulnerability at cited location? Reproducible scenario? |
| implementation | AC mapping correct? Implementation gap real? |
| simplification | Simpler alternative valid? Preserves behavior? |
| design-principles | Duplication/complexity exists across files in diff? |
| test-coverage | AC without test? Test quality issue real? |

**Формулировка:**
```
When verifying a finding, consider the expertise of the reporting agent.
A quality agent finding about error handling should be evaluated on
technical correctness, not on AC relevance.
A design-principles finding about DRY violation should be evaluated on
whether duplication actually exists in the diff, not on task scope.
```

### 6.5 Паттерн: Anti-Pattern Catalog (universal)

Explicit negative examples повышают качество классификации (CMU SEI [4], ZeroFalse [13]):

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

### 6.6 Паттерн: Consistency Guard

Основан на CodeCureAgent History section [5]:

```
Consistency rule: If two findings describe the same type of issue
(e.g., both are about missing error handling), they MUST receive
the same classification. Do not classify one as CONFIRMED and
the other as FALSE POSITIVE unless the specific circumstances
differ (e.g., one is in diff, the other is not).
```

---

## 7. Синтезированный промпт-шаблон (universal, language-agnostic)

```markdown
## Verification Protocol

For EACH finding from sub-agents, apply these checks IN ORDER.
Stop at the first FAIL — classify as FALSE POSITIVE immediately.

### Phase A: Deterministic Checks

**Check 1: Existence (auto-fail if NO)**
Read the source file at the location cited by the finding.
- Code exists and matches the finding's description → PASS
- Code exists but finding mischaracterizes it → FAIL → FALSE POSITIVE
- File or line does not exist → FAIL → FALSE POSITIVE

**Check 2: Scope (auto-fail if NO)**
Was the code at the cited location changed in the current diff?
- YES, code was added or modified → PASS
- NO, but code in the diff directly calls/uses the flagged code → PASS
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
- Bug, crash, data loss, security risk → CONFIRMED (severity HIGH)
- Maintainability degradation, DRY/SRP violation → CONFIRMED (severity MEDIUM)
- Minor readability or style improvement → CONFIRMED (severity LOW)
- No practical consequence → FALSE POSITIVE

### Classification Rule

CRITICAL: When uncertain about Check 4 or Check 5, classify as
CONFIRMED, not FALSE POSITIVE. A real finding lost to false
classification is unrecoverable. An over-reported finding
will be filtered in the next review cycle.

A finding is NOT false positive just because it is unrelated to
acceptance criteria. Bugs, error handling gaps, and design violations
are real problems regardless of task requirements.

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

---

## 8. Рекомендации для системы ralph

### 8.1 Приоритизированные изменения

#### Изменение 1 (P0): Structured Verification Checklist в review.md

**Текущее:** 3 шага (read, check, classify) без конкретных критериев.

**Предлагаемое:** 5-check verification protocol из секции 7 с Phase A (deterministic) + Phase B (judgment). Формализованный чеклист с PASS/FAIL уменьшает вариативность оркестратора.

| Параметр | Значение |
|----------|----------|
| Effort | Средний (~50 строк rewrite секции Verification) |
| Impact | -30-40% ложных FP |
| Источник | [7], [4], [11] |

#### Изменение 2 (P0): 4 few-shot примера (language-agnostic)

**Текущее:** Нет примеров. Оркестратор определяет TP/FP без calibration.

**Предлагаемое:** 4 примера из секции 7 (1 TP bug, 1 FP scope, 1 FP mischaracterization, 1 UNCERTAIN→CONFIRMED). Все примеры используют абстрактные `source_file.ext`, `function_name()`, `tests/module_test.ext`.

| Параметр | Значение |
|----------|----------|
| Effort | Низкий (~30 строк добавления) |
| Impact | -15-20% FP rate |
| Источник | [6] (accuracy 93-94%), [9], [14] |

#### Изменение 3 (P0): Default bias → CONFIRMED

**Текущее:** Нет explicit bias. Неявный default к FP.

**Предлагаемое:** Explicit rule: "When uncertain, classify as CONFIRMED, not FALSE POSITIVE. A real finding lost to false classification is unrecoverable."

| Параметр | Значение |
|----------|----------|
| Effort | Минимальный (~3 строки) |
| Impact | -15-20% ложных FP |
| Источник | [7], [4], [12] |

#### Изменение 4 (P0): Scope-decoupled verification

**Текущее:** Верификация неявно привязана к AC через формулировку "is a real problem".

**Предлагаемое:** Explicit statement: "A finding is NOT false positive just because it is unrelated to acceptance criteria. Bugs are bugs regardless of task requirements."

| Параметр | Значение |
|----------|----------|
| Effort | Минимальный (~4 строки) |
| Impact | Высокий (scope bias — основная причина 75-80% FP) |
| Источник | [2], [14] |

#### Изменение 5 (P1): Anti-pattern catalog

**Предлагаемое:** "DO NOT classify as FALSE POSITIVE if..." и "VALID FALSE POSITIVE only if..." списки из паттерна 6.5.

| Параметр | Значение |
|----------|----------|
| Effort | Низкий (~15 строк) |
| Impact | -10-15% ложных FP |
| Источник | [4], [13] |

#### Изменение 6 (P1): Counterfactual question

**Предлагаемое:** В Check 5: "If this finding is ignored, what is the consequence?" вместо абстрактного "is it a real problem?".

| Параметр | Значение |
|----------|----------|
| Effort | Минимальный (~2 строки) |
| Impact | Средний (фильтр marginal findings) |
| Источник | [7] |

#### Изменение 7 (P2): Scope guard усиление в суб-агентах

**Текущее:** "Review ONLY the diff. Do NOT criticize pre-existing code."

**Предлагаемое:** "Before reporting a finding, verify the code at the cited location was CHANGED in the current diff. If the code is unchanged, do NOT report it." Positive instruction с verification step вместо negative.

| Параметр | Значение |
|----------|----------|
| Effort | Низкий (переформулировка в 5 агентах) |
| Impact | Средний (уменьшает scope violations на уровне detection) |
| Источник | [5] |

#### Изменение 8 (P3): FP feedback loop

**Предлагаемое:** Файл `.claude/rules/fp-patterns.md` с explicit "do not report" паттернами. Пополняется из отклонённых findings. Формат как Propel feedback learning [1].

| Параметр | Значение |
|----------|----------|
| Effort | Средний (curation + injection) |
| Impact | Долгосрочный (feedback loop) |
| Источник | [1] |

### 8.2 Что НЕ рекомендуется

**Chain-of-Thought в промпте верификации.** Три независимых источника ([6], [9], [14]) показывают, что CoT / detailed reasoning увеличивает misjudgment для задач classification. Few-shot exemplars стабильнее.

**Numeric confidence scoring (0.0-1.0).** Исследования [15] показывают, что confidence scores LLM крайне некалиброваны (ECE 0.108-0.427). Вместо numeric scoring — categorical classification (CONFIRMED / FALSE POSITIVE) с default bias к CONFIRMED.

**Weighted formula для confidence.** Baseline-отчёт предлагал `confidence = (existence × 0.30) + (scope × 0.25) + ...`. Эта формула создаёт иллюзию precision, но веса arbitrary, а LLM-оценки checks некалиброваны. Лучше: sequential PASS/FAIL с early termination на первом FAIL.

**Persona activation для verification.** ScienceDirect [9]: persona (role-play) смещает модель к "overconfident expert" поведению. Для verification agent — минимальная persona.

**Sandbox execution.** CodeRabbit [3] использует, но ralph не запускает пользовательский код — нарушает инвариант "review sessions MUST NOT modify source code".

### 8.3 Ожидаемый эффект

| Мера | Ожидаемый эффект | Источник | Приоритет |
|------|-----------------|----------|-----------|
| Structured checklist (Phase A+B) | -30-40% ложных FP | [7], [4], [11] | P0 |
| Few-shot exemplars (4 universal) | -15-20% FP rate | [6], [9] | P0 |
| Default bias → CONFIRMED | -15-20% ложных FP | [7], [4], [12] | P0 |
| Scope-decoupled verification | -20-30% ложных FP | [2], [14] | P0 |
| Anti-pattern catalog | -10-15% ложных FP | [4], [13] | P1 |
| Counterfactual question | -5-10% ложных FP | [7] | P1 |
| Scope guard в суб-агентах | -5-10% на detection | [5] | P2 |
| FP feedback loop | Долгосрочное снижение | [1] | P3 |

**Эффекты не аддитивны** (перекрывающиеся категории). Суммарное снижение при реализации P0+P1: **с 75-80% до 25-35% ложных FP** — реалистичная оценка.

Для сравнения индустриальных benchmarks:
- Tencent hybrid: 94-98% FP elimination [11]
- ZeroFalse: F1 0.912-0.955 [13]
- Sifting the Noise: FP rate >92% → 6.3% [12]
- CodeCureAgent: 69.6% TP / 30.4% FP [5]
- Propel: <20% dismissed [1]
- LLM4PFA: accuracy 93-94% [6]

### 8.4 Метрики для оценки

| Метрика | Текущее | Цель | Метод измерения |
|---------|---------|------|-----------------|
| FP rate (per story) | 75-80% | <35% | FP findings / total sub-agent findings |
| Confirmed accuracy | Не измеряется | >85% | Human review sample (10 stories) |
| Scope-violation FP | Не измеряется | <5% | FP by scope / total FP |
| Repeat FP rate | Не измеряется | <5% | Same FP type across stories |

### 8.5 Изменения относительно baseline-отчёта

| Аспект | Baseline (fp-classification-final.md) | Обновление |
|--------|---------------------------------------|------------|
| Примеры | Go-specific (`os.ReadFile`, `runner/runner.go`) | Language-agnostic (`source_file.ext`, `readData()`) |
| Confidence scoring | Numeric 0.0-1.0 с weighted formula | Categorical PASS/FAIL (некалиброванность numeric scores [15]) |
| Verification flow | 5 checks параллельно | 2 фазы: deterministic pre-filter → LLM judgment (Tencent hybrid [11]) |
| Новые источники | — | [11] Tencent ICSE 2026, [12] Sifting the Noise, [13] ZeroFalse, [14] Overcorrection, [15] Confidence Calibration |
| Default bias | Упомянут | Формализован с обоснованием из 3 независимых источников |
| Agent-specialized verification | Нет | Добавлен (ZeroFalse CWE-specialized [13]) |
| Paradox resolution | Complexity vs specificity | Уточнён: detailed CoT increases misjudgment [14] |
| Uncertain category | Рекомендован как P2 | Упрощён: UNCERTAIN → default CONFIRMED (не отдельная категория) |
| Anti-pattern catalog | Go-specific примеры | Universal, language-agnostic |

### 8.6 План внедрения

**Фаза 1 (immediate, P0):** Изменения 1-4. Structured checklist + few-shot + default bias + scope decoupling. Минимальные правки промпта review.md (~80 строк), максимальный эффект.

**Фаза 2 (следующий спринт, P1):** Изменения 5-6. Anti-pattern catalog + counterfactual в оркестраторе.

**Фаза 3 (спринт+1, P2):** Изменение 7. Scope guard усиление в промптах 5 суб-агентов.

**Фаза 4 (backlog, P3):** Изменение 8. FP patterns file, мониторинг метрик, feedback loop.

---

## 9. Источники

[1] **Propel** — Severity tiers (nit/concern/must-fix), <20% noise target, reclassification feedback loop, prompt operations. [How to Improve Your AI Code Review Process (2025)](https://www.propelcode.ai/blog/improve-ai-code-review-process-2025). [Code Review Nitpicks vs. Must-Fix Issues](https://www.propelcode.ai/blog/code-review-nitpicks-vs-must-fix-issues).

[2] **Datadog** — Binary TP/FP classification, CWE-specialized prompting, OWASP Benchmark calibration, sequential parameter tuning. [Using LLMs to filter out false positives from static code analysis](https://www.datadoghq.com/blog/using-llms-to-filter-out-false-positives/).

[3] **CodeRabbit** — 1:1 code-to-context ratio, multi-layer analysis (AST + SAST + AI), context graph expansion (LanceDB, code graph analysis). [How CodeRabbit delivers accurate AI code reviews on massive codebases](https://www.coderabbit.ai/blog/how-coderabbit-delivers-accurate-ai-code-reviews-on-massive-codebases). [2025 was the year of AI speed. 2026 will be the year of AI quality](https://www.coderabbit.ai/blog/2025-was-the-year-of-ai-speed-2026-will-be-the-year-of-ai-quality).

[4] **CMU SEI** — TP/FP/Uncertain trichotomy, structured prompts, specific line targeting, SCAIFE framework. [Evaluating Static Analysis Alerts with LLMs](https://www.sei.cmu.edu/blog/evaluating-static-analysis-alerts-with-llms/). [Using LLMs to Adjudicate Static-Analysis Alerts](https://www.andrew.cmu.edu/user/wklieber/LLMs-to-Adjudicate-Static-Analysis-Alerts.pdf).

[5] **CodeCureAgent (arxiv 2509.11787)** — 6-section prompt architecture, iterative classification cycles, 96.8% plausible fixes, 86.3% correct fixes. [CodeCureAgent: Automatic Classification and Repair of Static Analysis Warnings](https://arxiv.org/abs/2509.11787).

[6] **LLM4PFA / Static Analysis FP Classification** — Few-shot > CoT for FP classification, 93-94% accuracy, 3-shot CoT optimal, path constraints as key feature. [Enhancing Static Analysis with LLMs](https://escholarship.org/content/qt0kj3k9h9/qt0kj3k9h9.pdf). [Benchmarking LLMs in Practical Vulnerability Detection](https://aclanthology.org/2025.acl-long.1490.pdf).

[7] **Verification Gate** — 5-check framework, counterfactual reasoning, "The Agent That Says No" — verification beats generation. [The Agent That Says No: Why Verification Beats Generation](https://vadim.blog/verification-gate-research-to-practice).

[8] **Addy Osmani** — AI code volume +18%, incidents +24%, change failure rate +30%.

[9] **ScienceDirect / ASE'25** — Complex prompts increase misjudgment, few-shot without persona achieves best classification accuracy. [Fine-tuning and prompt engineering for LLM-based code review automation](https://www.sciencedirect.com/science/article/pii/S0950584924001289).

[10] **DORA Report 2025** — 95% AI adoption, 47% more PRs daily, review as critical control point. [DORA | State of AI-assisted Software Development 2025](https://dora.dev/research/2025/dora-report/).

[11] **Tencent ICSE 2026** — First comprehensive empirical study: hybrid LLM + static analysis eliminates 94-98% FP, cost $0.001-$0.12/alarm. [Reducing False Positives in Static Bug Detection with LLMs: An Empirical Study in Industry](https://arxiv.org/abs/2601.18844).

[12] **Sifting the Noise (arxiv 2601.22952, January 2026)** — Comparative study of Aider, OpenHands, SWE-agent for FP filtering. FP rate >92% → 6.3% (OWASP), 93.3% FP identification (real-world CodeQL). Backbone- and CWE-dependent. [Sifting the Noise: A Comparative Study of LLM Agents in Vulnerability False Positive Filtering](https://arxiv.org/abs/2601.22952).

[13] **ZeroFalse (arxiv 2510.02534)** — CWE-specialized prompting, flow-sensitive context, F1 0.912 (OWASP) / 0.955 (OpenVuln). [ZeroFalse: Improving Precision in Static Analysis with LLMs](https://arxiv.org/abs/2510.02534).

[14] **Systematic Overcorrection (arxiv 2603.00539, February 2026)** — LLMs frequently misjudge correct code as failing requirements. Increasing prompt complexity increases misjudgment. Fix-guided Verification Filter proposed. [Are LLMs Reliable Code Reviewers? Systematic Overcorrection in Requirement Conformance Judgement](https://arxiv.org/abs/2603.00539).

[15] **Confidence Calibration** — Expected Calibration Error 0.108-0.427, extreme confidence concentration, RL-trained models exhibit poorer calibration. [Uncertainty Quantification and Confidence Calibration in Large Language Models: A Survey](https://arxiv.org/abs/2503.15850). [Balancing Classification and Calibration in Decision-Making LLMs](https://arxiv.org/html/2601.13284).

[16] **Greptile Benchmarks 2025** — 82% catch rate (leader), but also highest FP rate. Trade-off: more bugs caught = more noise. [AI Code Review Benchmarks 2025](https://www.greptile.com/benchmarks).

[17] **Self-Verification Prompting** — Unified RL for answer generation + verification, improved reasoning benchmarks, but LLM self-verification has fundamental limitations. [Incentivizing LLMs to Self-Verify Their Answers](https://arxiv.org/abs/2506.01369). [Self-Verification Prompting](https://learnprompting.org/docs/advanced/self_criticism/self_verification).
