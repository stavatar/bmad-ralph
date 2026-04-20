# Промпт-инженерия для определения false positive замечаний в LLM code review

**Дата:** 2026-03-10
**Контекст:** Система ralph — автономный code review pipeline с 5 суб-агентами и верификационным оркестратором
**Проблема:** 75-80% реальных находок ошибочно классифицируются как false positive

---

## 1. Проблема и контекст

### 1.1 Масштаб проблемы в индустрии

Автоматизация code review через LLM стала массовым явлением: по данным DORA Report 2025, рост adoption AI-инструментов на 90% привёл к увеличению нагрузки на code review на 91% [10]. При этом, как отмечает Addy Osmani, AI увеличивает объём PR на +18%, но одновременно повышает incidents на +24% и change failure rate на +30% [8]. Это означает, что потребность в качественном автоматическом review растёт, но качество самого review становится критическим bottleneck.

Центральная проблема LLM-based code review — баланс между true positive (реальные проблемы) и false positive (ложные срабатывания). Datadog сформулировал эту дилемму точно: "Prompts optimized for catching TP tended to misclassify more FP, while prompts tuned for filtering FP risked missing real issues" [2]. Это фундаментальный trade-off, аналогичный precision/recall в классическом ML.

### 1.2 Текущая архитектура ralph

Система ralph использует двухфазную архитектуру code review:

**Фаза 1 — детекция.** 5 специализированных суб-агентов (quality, implementation, simplification, design-principles, test-coverage) анализируют diff параллельно через Task tool. Каждый агент имеет чётко определённый SCOPE и OUT-OF-SCOPE секции, предотвращающие дублирование. Агенты возвращают находки оркестратору.

**Фаза 2 — верификация.** Оркестратор проверяет каждую находку: (1) читает исходный код в указанной локации, (2) проверяет существование проблемы, (3) классифицирует как CONFIRMED или FALSE POSITIVE.

### 1.3 Диагностика: почему 75-80% реальных находок теряются

Анализ текущего промпта `runner/prompts/review.md` выявляет несколько системных причин высокого false positive rate:

**Причина 1: Отсутствие структурированных критериев верификации.** Текущий промпт говорит "Determine if the issue is a real problem or a false alarm", но не даёт конкретных критериев для определения. Это оставляет решение целиком на неструктурированное "суждение" LLM, что, согласно CMU SEI, приводит к значительно худшим результатам: "LLMs perform much better with specific instructions" [4].

**Причина 2: Привязка к acceptance criteria.** Промпт implementation-агента фокусируется на AC compliance. Когда оркестратор верифицирует находку, он сопоставляет её с AC текущей задачи. Находки, которые являются реальными проблемами (bug, DRY violation, missing error handling), но не привязаны напрямую к конкретному AC, систематически отбраковываются как "не относящиеся к задаче".

**Причина 3: Отсутствие counterfactual reasoning.** Оркестратор не задаёт себе вопрос "что произойдёт, если эту находку проигнорировать?". По данным Verification Gate framework, counterfactual reasoning является одним из ключевых инструментов для корректной классификации: "Would the code work correctly without addressing this finding?" [7].

**Причина 4: Бинарная классификация без градации уверенности.** Система использует жёсткий бинарный выбор CONFIRMED/FALSE POSITIVE без промежуточных состояний. CMU SEI демонстрирует, что введение третьего варианта Uncertain значительно повышает качество классификации, позволяя LLM признавать неуверенность вместо принудительного решения [4].

---

## 2. Индустриальные подходы к FP-классификации

### 2.1 Propel Code: трёхуровневая severity с feedback loop

Propel Code использует три уровня severity: nit (cosmetic), concern (should address), и must-fix (blocking) [1]. Ключевое отличие от ralph — наличие weekly feedback loop: разработчики отмечают, какие alerts они dismissed как noise, и эта информация используется для калибровки модели. Target metric: менее 1 из 5 alerts dismissed [1].

**Применимость к ralph:** Прямой feedback loop невозможен (автономный pipeline без участия человека), но концепция severity-based filtering применима. Propel Code показывает, что разделение nit/concern/must-fix значительно уменьшает noise: nit-уровневые находки не блокируют pipeline и не вызывают retry.

### 2.2 Datadog: оптимизация баланса TP/FP

Datadog пришёл к выводу, что оптимизация промпта одновременно для TP и FP невозможна — необходим разделённый подход [2]. Их решение: отдельные промпты для детекции (максимизация recall) и для фильтрации (максимизация precision). Промпт-детектор генерирует кандидатов, промпт-фильтр отбраковывает ложные [2].

**Применимость к ralph:** Архитектура ralph уже разделена на детекцию (суб-агенты) и фильтрацию (оркестратор). Проблема в том, что оркестраторный промпт недостаточно специализирован для фильтрации — он выполняет обе роли одновременно.

### 2.3 CodeRabbit: верификация через исполнение

CodeRabbit применяет принцип "1:1 code-to-context ratio" — для каждой строки изменённого кода подаётся эквивалентный объём контекста (зависимости, вызывающий код, тесты) [3]. Помимо этого, CodeRabbit использует verification agent, который post-validates находки, и sandbox execution для проверяемых утверждений [3]. Интеграция с 40+ линтерами обеспечивает ground truth для калибровки LLM-находок [3].

**Применимость к ralph:** Sandbox execution недоступен в текущей архитектуре (review session не модифицирует код и не запускает тесты). Однако принцип verification agent и code-to-context ratio напрямую применим: оркестратор должен получать больше контекста при верификации, а не только цитируемый файл.

### 2.4 Verification Gate: 5-проверочный framework

Наиболее структурированный подход к верификации описан в Verification Gate framework [7]:

1. **Coherence check** — согласуется ли находка внутренне? Нет ли в ней противоречий?
2. **Cross-skill check** — подтверждают ли другие агенты эту находку косвенно?
3. **Convention check** — нарушает ли находка принятые в проекте соглашения?
4. **Regression check** — может ли эта проблема вызвать регрессию?
5. **Build check** — скомпилируется ли код / пройдут ли тесты с этой проблемой?

Каждая проверка присваивает confidence score от 0.0 до 1.0, и итоговый verdict выбирается из четырёх вариантов: ACCEPT, ACCEPT_WITH_WARNINGS, REJECT, PARTIAL [7]. Counterfactual reasoning является центральным элементом: верификатор спрашивает "Would the code work correctly if this finding is ignored?" [7].

**Применимость к ralph:** Это наиболее прямо применимый подход. Текущий промпт ralph не содержит ни одного из 5 проверочных шагов. Внедрение даже 3-4 из них радикально улучшит качество верификации.

---

## 3. Академические исследования

### 3.1 CMU SEI: структурированные промпты с тремя исходами

Исследование Carnegie Mellon Software Engineering Institute показало, что LLM значительно лучше классифицируют alerts, когда промпт содержит: (1) конкретный alert с текстом предупреждения, (2) соответствующий исходный код, и (3) чёткие инструкции по анализу [4]. Критический вывод: введение трёх возможных исходов (True Positive, False Positive, Uncertain) вместо бинарного TP/FP повышает качество, так как LLM получает возможность выразить неуверенность [4].

Дополнительно, CMU SEI обнаружил, что паттерн "error correction via double-check" — повторная проверка результата с перефразированным вопросом — снижает ошибки классификации [4]. Это прямой аналог counterfactual reasoning из Verification Gate framework [7].

### 3.2 CodeCureAgent: 6-секционная структура промпта

Работа CodeCureAgent (arxiv 2509.11787) предлагает формализованную структуру промпта для classification sub-agent [5]:

1. **Role definition** — чёткая роль агента ("ты верификатор статических анализаторов")
2. **Constraints** — ограничения ("анализируй только указанный фрагмент")
3. **Tools** — доступные инструменты ("можешь читать файлы, но не модифицировать")
4. **Input format** — формат входных данных (alert + code + metadata)
5. **History** — предыдущие решения для consistency
6. **Response format** — строгий формат ответа (verdict + reasoning + confidence)

При использовании этой структуры система достигла соотношения 69.6% TP / 30.4% FP [5], что означает, что только треть находок была ложной — значительно лучше типичных показателей неструктурированных промптов.

**Критический инсайт:** Секция "History" (предыдущие решения) обеспечивает consistency между верификациями в рамках одного review. Без неё LLM может классифицировать аналогичные находки по-разному [5].

### 3.3 LLM4PFA: few-shot превосходит Chain-of-Thought

Исследование LLM4PFA по FP-классификации статических анализаторов пришло к контринтуитивному результату: few-shot learning значительно превосходит Chain-of-Thought (CoT) для задачи FP-классификации [6]. При использовании few-shot примеров accuracy достигала 0.93-0.94, тогда как CoT давал худшие результаты [6].

Объяснение: CoT заставляет LLM "думать вслух", что в случае FP-классификации приводит к overthinkning и ложным рассуждениям. Few-shot вместо этого показывает паттерн правильного решения через примеры, и LLM обучается распознавать паттерн, а не строить цепочку рассуждений [6].

Дополнительно, комбинация path constraints (ограничения по пути исполнения) и agent reasoning дала наилучшие результаты [6]. Path constraints — это конкретные условия, при которых проблема проявляется (или не проявляется), и их явное перечисление помогает LLM сделать более обоснованное решение.

### 3.4 Fine-tuning и сложность промптов

Исследование ScienceDirect показало, что при недостаточных данных (что типично для project-specific code review) few-shot без persona-установки даёт лучшие результаты, чем complex prompting [9]. Ключевой вывод: "more complex prompting = higher misjudgment rates" [9]. Это означает, что добавление длинных инструкций и сложных правил в промпт верификатора может быть контрпродуктивным.

**Парадокс:** CMU SEI говорит "specific instructions improve results" [4], а ScienceDirect говорит "complex prompting increases misjudgment" [9]. Разрешение: специфичность инструкций (что именно проверять) не равна сложности промпта (длинные вложенные правила). Нужны конкретные, но простые инструкции.

---

## 4. Паттерны промптов для FP-верификации

На основе анализа индустриальных подходов и академических исследований выделяются следующие паттерны для промпта верификации.

### 4.1 Паттерн: Structured Verification Checklist

Вместо общей инструкции "determine if the issue is a real problem" — конкретный чеклист проверок для каждой находки. Основан на Verification Gate [7] и CMU SEI [4]:

```
Для каждой находки ответь на 5 вопросов:
1. Существует ли описанная проблема в коде по указанному адресу?
2. Является ли это новым кодом (в diff) или pre-existing кодом?
3. Что произойдёт, если эту находку проигнорировать?
4. Противоречит ли находка другим находкам от других агентов?
5. Насколько ты уверен? (HIGH / MEDIUM / LOW)
```

Вопрос 3 реализует counterfactual reasoning [7], вопрос 4 — cross-skill check [7], вопрос 5 — confidence calibration [7]. Каждый вопрос простой и конкретный, что соответствует рекомендации CMU SEI о specific instructions [4] без чрезмерной сложности [9].

### 4.2 Паттерн: Few-Shot Exemplars

Основан на результатах LLM4PFA [6] и ScienceDirect [9], показавших превосходство few-shot над CoT.

Промпт включает 2-3 примера каждого типа решения:

**Пример CONFIRMED:**
```
Находка: "Ошибка os.ReadFile не обработана"
Файл: runner/runner.go:42
Код: `data, _ := os.ReadFile(path)`
Вердикт: CONFIRMED
Обоснование: Дискард ошибки через _ означает, что permission errors,
is-a-directory ошибки и другие не-NotExist ошибки проглочены.
Counterfactual: при ошибке чтения data будет nil, что вызовет panic
на строке 45 при обращении к data[0].
```

**Пример FALSE POSITIVE:**
```
Находка: "Функция слишком длинная, нарушает SRP"
Файл: config/config.go:100-180
Код: функция Validate() на 80 строк
Вердикт: FALSE POSITIVE
Обоснование: Функция выполняет одну задачу (валидация config).
Длина обусловлена количеством полей, каждое из которых проверяется
последовательно. Разбиение на sub-функции по 10 строк создаст
ненужную индирекцию без выигрыша в тестируемости.
```

**Пример UNCERTAIN:**
```
Находка: "Race condition при параллельном доступе к map"
Файл: plan/pool.go:67
Код: results[epicName] = result
Вердикт: UNCERTAIN (confidence: LOW)
Обоснование: Находка может быть валидной если map results доступен
из нескольких горутин. Однако из контекста diff неясно, защищён ли
доступ mutex'ом выше по стеку.
```

Few-shot примеры калибруют LLM на правильный формат и глубину анализа без длинных инструкций [6]. Каждый пример содержит counterfactual reasoning, что обучает модель применять его автоматически [7].

### 4.3 Паттерн: Scope-Decoupled Verification

Ключевая причина текущей проблемы ralph — привязка верификации к acceptance criteria. Паттерн scope-decoupled verification разделяет два вопроса:

1. **Является ли находка корректной?** (Существует ли проблема технически?)
2. **Относится ли находка к текущей задаче?** (Был ли этот код изменён в diff?)

Вопрос 1 — техническая корректность, независимая от AC. Bug — это bug, независимо от того, упомянут ли он в acceptance criteria. Вопрос 2 — scope check, который должен отбраковывать только находки о pre-existing коде, но не о новом коде, который не привязан к конкретному AC.

Текущий промпт ralph объединяет оба вопроса: "Determine if the issue is a real problem or a false alarm". Это приводит к тому, что LLM интерпретирует "false alarm" как "не связано с AC", а не как "технически некорректно" [2].

### 4.4 Паттерн: Confidence Calibration с Threshold

Основан на Verification Gate [7] и CodeCureAgent [5]:

```
Присвой confidence score каждой верификации:
- HIGH (0.8-1.0): Ты прочитал код и однозначно подтверждаешь/опровергаешь
- MEDIUM (0.5-0.7): Проблема вероятна, но требует дополнительного контекста
- LOW (0.0-0.4): Неуверен — недостаточно контекста для решения

Правило: находки с confidence < 0.5 классифицируются как UNCERTAIN,
не как FALSE POSITIVE. Default = CONFIRMED для MEDIUM.
```

Критический элемент: **default bias в сторону CONFIRMED** для неуверенных случаев. Текущая система демонстрирует обратный bias — неуверенные находки классифицируются как FP, что объясняет потерю 75-80% реальных находок. Default bias должен быть явно установлен в промпте [7].

### 4.5 Паттерн: Separation of Detection and Judgment

Основан на подходе Datadog [2] и CodeRabbit [3]:

Верификация разделяется на два явных шага в промпте:

**Шаг 1 — Fact-checking (объективный):** Прочитай код. Существует ли то, что описывает находка? Да/Нет. Никакого суждения о важности.

**Шаг 2 — Judgment (субъективный, только если Шаг 1 = Да):** Является ли это проблемой в контексте проекта? Оцени severity.

Разделение предотвращает ситуацию, когда LLM отбраковывает реальную находку на основании субъективного суждения о важности, не проверив сначала факт существования проблемы [2]. Это прямой аналог двухфазного подхода Datadog, где detection и filtering выполняются разными промптами [2].

### 4.6 Паттерн: Anti-Pattern Catalog

На основе анализа типичных ложных FP-классификаций (из опыта ralph — 201 finding за Epics 11-21), формируется каталог anti-паттернов верификации:

```
НЕ классифицируй как FALSE POSITIVE, если:
- Находка о коде, который ЕСТЬ в diff (даже если не привязана к AC)
- Находка о missing error handling (частая ошибка: "не критично" ≠ FP)
- Находка о doc comment, не соответствующем реальному поведению
- Находка о DRY-нарушении между файлами diff
- Находка о отсутствующем тесте для нового кода

ДОПУСТИМО классифицировать как FALSE POSITIVE, если:
- Код, указанный в находке, не существует (ошибка локации)
- Находка о pre-existing коде, не затронутом в diff
- Находка дублирует другую находку того же агента
- Проблема уже решена в другом месте diff
```

Явный anti-pattern catalog предотвращает типичные ошибки классификации. По данным CMU SEI, explicit negative examples значительно повышают качество классификации [4].

---

## 5. Рекомендации для системы ralph

### 5.1 Приоритет 1 (критический): Переписать секцию Verification

Текущая секция Verification в `runner/prompts/review.md` содержит 3 шага общего характера. Рекомендация — заменить на структурированный 5-шаговый checklist (паттерн 4.1) с counterfactual reasoning [7] и явным разделением fact-checking/judgment (паттерн 4.5) [2].

Конкретная структура:

```markdown
## Verification

After all sub-agents report, verify EACH finding using this checklist:

### Step 1: Fact-Check (mandatory)
Read the source code at the cited location. Does the described issue exist?
- If the code does not match the finding description → FALSE POSITIVE
- If the cited file/line does not exist → FALSE POSITIVE
- If the issue is in pre-existing code (not in diff) → FALSE POSITIVE
- Otherwise → proceed to Step 2

### Step 2: Counterfactual (mandatory)
What happens if this finding is ignored?
- Code crash, data loss, or security breach → CONFIRMED (HIGH/CRITICAL)
- Incorrect behavior under specific conditions → CONFIRMED (MEDIUM+)
- Maintainability degrades over time → CONFIRMED (LOW/MEDIUM)
- No observable negative consequence → candidate for FALSE POSITIVE

### Step 3: Cross-Validation (if available)
Do other sub-agents' findings corroborate or contradict this finding?
- Multiple agents flag related issues → increases confidence
- Another agent's finding contradicts this one → decreases confidence

### Step 4: Confidence Assessment
- HIGH confidence (verified in code) → classify directly
- MEDIUM confidence (probable but context unclear) → default CONFIRMED
- LOW confidence (insufficient context) → UNCERTAIN, default CONFIRMED

### Step 5: Final Verdict
- CONFIRMED — issue verified, has negative consequence
- FALSE POSITIVE — issue does not exist or is about pre-existing code

CRITICAL RULE: When uncertain, default to CONFIRMED, not FALSE POSITIVE.
A real finding classified as FP is lost forever. A FP classified as
CONFIRMED will be filtered in the next cycle.
```

Обоснование: Verification Gate framework [7] демонстрирует, что структурированный чеклист радикально превосходит неструктурированное суждение. CMU SEI [4] подтверждает, что specific instructions критичны для качества. Явный default bias [7] решает проблему потери 75-80% реальных находок.

### 5.2 Приоритет 2 (высокий): Добавить few-shot примеры

Добавить секцию с 2-3 примерами корректной верификации непосредственно в промпт (паттерн 4.2). LLM4PFA [6] показал accuracy 0.93-0.94 при few-shot vs значительно меньше при CoT. ScienceDirect [9] подтверждает: few-shot без persona лучше complex prompting при ограниченных данных.

Примеры должны быть из реального опыта ralph (201 finding за Epics 11-21 — достаточная база для отбора типичных случаев). Каждый пример должен демонстрировать: (1) чтение кода, (2) counterfactual reasoning, (3) confidence assessment, (4) финальный вердикт.

**Ограничение:** Few-shot примеры увеличивают длину промпта. При 3 примерах (CONFIRMED, FALSE POSITIVE, UNCERTAIN) — примерно +400-600 токенов. В контексте общего промпта review (170 строк) это приемлемо, но требует мониторинга через context window observability (Epic 10).

### 5.3 Приоритет 3 (средний): Decoupled scope check

Разделить проверку "технически корректно?" и "в scope текущей задачи?" (паттерн 4.3). Текущий промпт объединяет оба вопроса в "is a real problem or a false alarm", что создаёт ambiguity [2].

Конкретное изменение: заменить текущую фразу "Determine if the issue is a real problem or a false alarm" на два последовательных вопроса:

```
1. Does this issue technically exist in the code? (fact check)
2. Is the affected code part of the current diff? (scope check)
```

Находка является FALSE POSITIVE только если ответ "нет" хотя бы на один из вопросов. Если оба ответа "да" — находка CONFIRMED, независимо от привязки к acceptance criteria.

### 5.4 Приоритет 4 (средний): Anti-pattern catalog

Добавить явный каталог "что НЕ является false positive" (паттерн 4.6). Основан на анализе наиболее частых ошибочных FP-классификаций в проекте. CMU SEI [4] подтверждает, что explicit negative examples (через double-check или error correction) повышают качество классификации.

Каталог должен быть compact (8-10 правил) и основан на реальных случаях из истории review ralph. Слишком длинный каталог противоречит рекомендации ScienceDirect о вреде complex prompting [9].

### 5.5 Приоритет 5 (низкий, исследовательский): UNCERTAIN как третий класс

CMU SEI [4] и Verification Gate [7] рекомендуют три исхода вместо двух. Однако это требует архитектурных изменений в ralph:

- UNCERTAIN-находки нужно куда-то направлять (сейчас только CONFIRMED → findings file, FP → discard)
- Варианты: (a) UNCERTAIN → CONFIRMED с пометкой, (b) UNCERTAIN → отдельная секция в findings, (c) UNCERTAIN → log для ручного review

Рекомендация на первом этапе: UNCERTAIN не выделять в отдельный класс, но установить default bias "UNCERTAIN = CONFIRMED" через промпт (паттерн 4.4). Это достигает того же эффекта без архитектурных изменений.

### 5.6 Что НЕ рекомендуется

**Не рекомендуется: Chain-of-Thought в промпте верификации.** LLM4PFA [6] явно показал, что CoT уступает few-shot для FP-классификации. Принуждение к "think step-by-step" увеличивает overthinking и приводит к ложным рассуждениям, которые заканчиваются FP-классификацией.

**Не рекомендуется: Длинные инструкции с вложенными условиями.** ScienceDirect [9] показал, что "more complex prompting = higher misjudgment rates". Верификационный промпт должен быть структурированным (чеклист), но не сложным (вложенные if-then-else правила).

**Не рекомендуется: Sandbox execution для верификации.** CodeRabbit [3] использует sandbox, но это требует: (a) запуска тестов из review session (нарушает инвариант "review sessions do not modify code"), (b) значительного увеличения времени review. Cost/benefit не оправдан для текущей архитектуры ralph.

**Не рекомендуется: Линтер-интеграция для ground truth.** CodeRabbit [3] интегрирует 40+ линтеров для калибровки. Однако ralph уже использует golangci-lint в CI, и его результаты не попадают в review prompt. Интеграция потребует передачи lint output в context — полезно как Growth feature, но не как срочное улучшение.

### 5.7 Оценка ожидаемого эффекта

На основе данных из источников:

| Мера | Ожидаемый эффект на FP rate | Источник |
|------|---------------------------|----------|
| Structured checklist | -30-40% ложных FP | [7], [4] |
| Few-shot примеры | -20-30% ложных FP | [6], accuracy 0.93-0.94 |
| Default bias → CONFIRMED | -15-20% ложных FP | [7], [4] |
| Decoupled scope check | -10-15% ложных FP | [2] |
| Anti-pattern catalog | -5-10% ложных FP | [4] |

Эффекты не аддитивны напрямую (перекрывающиеся категории ошибок), но суммарное снижение с 75-80% до 20-30% ложных FP-классификаций является реалистичным целевым показателем при внедрении приоритетов 1-4.

Для сравнения: CodeCureAgent с 6-секционным промптом достигает соотношения 69.6% TP / 30.4% FP [5], Propel Code с feedback loop — менее 20% dismissed [1], LLM4PFA с few-shot — accuracy 0.93-0.94 [6].

### 5.8 План внедрения

**Фаза 1 (immediate):** Переписать секцию Verification (5.1) + добавить default bias rule. Минимальные изменения, максимальный эффект.

**Фаза 2 (следующий спринт):** Добавить few-shot примеры (5.2) + decoupled scope check (5.3). Требует отбора примеров из реальной истории review.

**Фаза 3 (backlog):** Anti-pattern catalog (5.4) + мониторинг метрик FP rate через context window observability.

---

## 6. Источники

[1] **Propel Code** — Трёхуровневая severity classification (nit/concern/must-fix), weekly feedback loop для калибровки FP rate, target: <1/5 alerts dismissed.

[2] **Datadog** — Binary TP/FP classification, trade-off между оптимизацией для TP и FP, рекомендация раздельных промптов для detection и filtering.

[3] **CodeRabbit** — 1:1 code-to-context ratio, verification agent для post-validation, sandbox execution, интеграция 40+ линтеров для ground truth.

[4] **CMU Software Engineering Institute** — Structured prompts (alert + source + instructions), three outcomes (TP/FP/Uncertain), "LLMs perform much better with specific instructions", error correction via double-check.

[5] **CodeCureAgent (arxiv 2509.11787)** — 6-секционная структура промпта classification sub-agent (role, constraints, tools, input, history, response format), достигнутое соотношение 69.6% TP / 30.4% FP.

[6] **LLM4PFA** — Few-shot learning превосходит Chain-of-Thought для FP classification, accuracy 0.93-0.94, наилучшие результаты при комбинации path constraints + agent reasoning.

[7] **Verification Gate (Vadim)** — 5-проверочный framework (coherence, cross-skill, convention, regression, build), confidence calibration 0.0-1.0, counterfactual reasoning, 4 verdict outcomes.

[8] **Addy Osmani** — AI увеличивает PR volume +18%, incidents +24%, change failure rate +30%, 45% AI-generated кода содержит security flaws.

[9] **Fine-tuning paper (ScienceDirect)** — Few-shot без persona лучше при недостаточных данных, "more complex prompting = higher misjudgment rates".

[10] **DORA Report 2025** — 90% рост adoption AI-инструментов → 91% рост нагрузки на code review.
