# Исследование: Dynamic Chunk Size для Ralph Review Findings

**Дата:** 2026-03-15
**Контекст:** Ralph -- оркестратор Claude Code сессий. Review находит N findings, нужно решить сколько передать в fix-execute сессию с лимитом `max_turns=10`.

**Предложенный подход:** weighted chunk по severity.
- `budget = max_turns - 4` (overhead на навигацию, чтение, коммит)
- Веса: LOW=1, MEDIUM=2, HIGH=3, CRITICAL=4
- Набираем findings пока сумма весов <= budget

---

## 1. LLM Agent Task Decomposition -- Как Другие Системы Разбивают Задачи

### 1.1 SWE-Agent (Princeton NLP)

- **Источник:** https://arxiv.org/abs/2405.15793, https://swe-agent.com
- **Подход:** Кастомный Agent-Computer Interface (ACI) -- специализированный интерфейс для навигации по репозиторию, редактирования файлов и запуска тестов. Агент работает в цикле "наблюдение -> действие" без явного ограничения на число шагов, кроме `per_instance_cost_limit`.
- **Ключевой инсайт:** НЕ декомпозирует задачу на подзадачи. Один агент решает одну issue целиком. Лимит -- стоимость, а не число ходов.
- **Применимость к Ralph:** Средняя. SWE-Agent решает одну issue за раз -- это аналог подхода "один finding за сессию". Подтверждает, что фокус на одну проблему эффективнее, чем пакетная обработка.

### 1.2 Agentless (University of Illinois)

- **Источник:** https://arxiv.org/abs/2407.01489
- **Подход:** Фиксированный 3-фазный пайплайн (localization -> repair -> patch validation) без агентного цикла. Достигает 32% на SWE-bench Lite при стоимости $0.70/задача.
- **Ключевой инсайт:** Простой детерминистический пайплайн превосходит сложные агентные системы. "Simplistic three-phase process... without letting the LLM decide future actions."
- **Применимость к Ralph:** Высокая. Показывает, что для fix-задач лучше работает фиксированная структура (найти -> исправить -> проверить), а не свободный агент. Наша формула chunk size -- это именно такая фиксированная структура.

### 1.3 AutoCodeRover

- **Источник:** https://arxiv.org/abs/2404.05427
- **Подход:** Использует AST-представление кода (не файлы) + итеративный поиск + spectrum-based fault localization. Достигает 19% на SWE-bench Lite при средней стоимости $0.43.
- **Ключевой инсайт:** Структурное понимание кода (классы/методы) дает лучшую локализацию. Итеративный поиск сужает контекст перед исправлением.
- **Применимость к Ralph:** Средняя. Подход "сначала локализуй, потом исправляй" -- то, что Claude Code делает внутри сессии. Формула chunk size влияет на входные данные сессии, а не на внутреннюю работу агента.

### 1.4 Aider -- Architect Mode

- **Источник:** https://aider.chat/2024/09/26/architect.html, https://aider.chat/2024/06/02/main-swe-bench.html
- **Подход:** Разделение на Architect (планирование) и Editor (редактирование). На SWE-bench: максимум 2 попытки на задачу (GPT-4o, затем Claude Opus). До 6 попыток на Lite.
- **Ключевой инсайт:** "Adding additional attempts is not guaranteed to monotonically increase the number of resolved problems." Больше попыток != больше решений. Некоторые поздние попытки дают неправильные решения, которые затеняют ранние правильные.
- **Применимость к Ralph:** Высокая. Прямо подтверждает, что бесконечные retry неэффективны. Наш подход с budget лучше, чем "запихнуть все findings и надеяться".

### 1.5 Devin (Cognition)

- **Источник:** https://www.cognition.ai/blog/devin-generally-available
- **Подход:** Рекомендация разработчикам: "Keep sessions under ~3 hours and break down large tasks." Сессии Devin тоже ограничены по объему.
- **Ключевой инсайт:** Даже самый продвинутый coding agent работает лучше на маленьких, хорошо определённых задачах.
- **Применимость к Ralph:** Высокая. Прямое подтверждение необходимости chunking. Задача "fix 8 findings at once" -- это exactly то, от чего Devin предостерегает.

### 1.6 MapCoder

- **Источник:** https://arxiv.org/abs/2405.11403
- **Подход:** 4-агентная архитектура: recall -> plan -> generate -> debug. 93.9% на HumanEval.
- **Ключевой инсайт:** Разделение фаз (вспомнить примеры -> спланировать -> сгенерировать -> отладить) эффективнее единого агента.
- **Применимость к Ralph:** Средняя. Наш review->chunk->execute по сути та же идея разделения фаз.

---

## 2. Context Window Management и Turn Budgeting

### 2.1 SWE-bench Leaderboard -- Эмпирические Данные по Ходам

- **Источник:** https://www.swebench.com (актуальный лидерборд 2026)
- **Данные:**
  - Claude 4.5 Opus: ~32.9 API calls/задача, $0.754/задача, 76.8% resolved
  - Gemini 3 Flash: ~56.1 API calls/задача, $0.356/задача, 75.8% resolved
  - Простые задачи: 15-25 вызовов, Django-задачи: 40-50 вызовов
- **Ключевой инсайт:** Даже для одной issue Claude делает ~33 API calls. Это ~33 "хода" в терминах Ralph. При `max_turns=10` на несколько findings -- budget крайне ограничен.
- **Применимость к Ralph:** Критическая. 33 вызова на одну SWE-bench issue при нашем лимите 10 ходов означает, что даже один CRITICAL finding может потребовать все 10 ходов. Формула budget=max_turns-4=6 может быть слишком оптимистичной для HIGH/CRITICAL.

### 2.2 Anthropic: Claude на SWE-bench

- **Источник:** https://www.anthropic.com/research/swe-bench-sonnet
- **Данные:** "Some tasks took more than 100 turns." "Many successful runs took hundreds of turns and >100k tokens." Claude описан как "tenacious: it can often find its way around a problem given enough time."
- **Ключевой инсайт:** Разброс ходов на задачу ОГРОМНЫЙ. От 2-3 до 100+. Фиксированный вес severity -- грубое приближение.
- **Применимость к Ralph:** Критическая. Показывает, что реальная сложность fix сильно варьируется и плохо предсказуема. Веса LOW=1, HIGH=3 -- это необоснованное предположение, что HIGH ровно в 3 раза сложнее LOW.

### 2.3 Aider -- Context History Management

- **Источник:** https://aider.chat/docs/config/options.html
- **Подход:** `--max-chat-history-tokens` -- мягкий лимит на историю чата, после которого начинается суммаризация. Нет явного лимита на число итераций.
- **Ключевой инсайт:** Aider не лимитирует ходы, а лимитирует контекст. Когда контекст заполняется -- суммаризация вместо остановки.
- **Применимость к Ralph:** Средняя. Мы используем `max_turns`, не контекст. Но идея "суммаризировать и продолжать" может быть альтернативой жесткому лимиту.

### 2.4 Anthropic: Building Effective Agents

- **Источник:** https://www.anthropic.com/engineering/building-effective-agents
- **Ключевые паттерны:**
  - **Prompt chaining:** "Easily and cleanly decomposed into fixed subtasks" -- торгуем latency на accuracy через фокусированные вызовы.
  - **Orchestrator-Workers:** Центральный LLM динамически декомпозирует и делегирует -- для задач, где подзадачи непредсказуемы.
  - **Evaluator-Optimizer:** Генерация + итеративная обратная связь в цикле -- для задач с четкими критериями.
  - **Ключевой принцип:** "Start with simple prompts, optimize them with comprehensive evaluation, and add multi-step agentic systems only when simpler solutions fall short."
- **Применимость к Ralph:** Высокая. Наш review->execute -- это evaluator-optimizer паттерн. Chunking -- это orchestrator решение о scope каждой worker-сессии.

### 2.5 LangChain: Planning for Agents

- **Источник:** https://blog.langchain.com/planning-for-agents
- **Подход:** "Removing the planning responsibilities from the LLM to us as engineers." Кастомные когнитивные архитектуры (AlphaCodium) декомпозируют: generate tests -> write solutions -> iterate.
- **Ключевой инсайт:** Планирование работает лучше когда инженер определяет структуру, а не LLM.
- **Применимость к Ralph:** Высокая. Наша формула weighted chunk -- это именно инженерное планирование scope, а не делегирование LLM.

### 2.6 Magentic-One (Microsoft)

- **Источник:** https://www.microsoft.com/en-us/research/blog/magentic-one-a-generalist-multi-agent-system-for-solving-complex-tasks/
- **Подход:** Двухуровневая архитектура: Outer Loop (Task Ledger + планирование) и Inner Loop (Progress Ledger + назначение агентов). Stall detection: если прогресса нет N шагов, replanning.
- **Ключевой инсайт:** Stall detection (stall count > 2 -> replan) -- адаптивная стратегия вместо фиксированного бюджета.
- **Применимость к Ralph:** Средняя. Идея stall detection может быть полезна для Ralph, но это другой уровень сложности. Наш подход проще и достаточен для текущего масштаба.

---

## 3. Severity-Based Task Prioritization в Code Review Системах

### 3.1 Semgrep

- **Источник:** https://semgrep.dev/docs/semgrep-code/findings
- **Подход:** 4 уровня severity (Low, Medium, High, Critical), вычисляемые через Likelihood x Impact. НЕ оценивает effort на исправление.
- **Ключевой инсайт:** Severity = вероятность x ущерб. Это НЕ то же самое, что сложность исправления. Critical XSS может фикситься одной строкой, а Low стилистическая проблема может требовать рефакторинга 10 файлов.
- **Применимость к Ralph:** Критическая. Прямо подрывает основное допущение нашей формулы: severity != fix effort. Вес CRITICAL=4 некорректен -- это вес приоритета, а не вес сложности.

### 3.2 SonarQube

- **Источник:** https://docs.sonarsource.com/sonarqube/ (перенаправление, основная страница недоступна)
- **Подход:** SonarQube исторически использовал отдельную метрику "remediation effort" (в минутах) помимо severity. Effort оценивается per-rule, не per-severity.
- **Ключевой инсайт:** SonarQube -- единственная крупная система, которая разделяет severity и effort. У каждого правила свой effort вне зависимости от severity.
- **Применимость к Ralph:** Высокая. Подтверждает, что severity и effort -- разные оси. Нужна отдельная метрика "fix complexity" вместо или в дополнение к severity.

### 3.3 Общий вывод по severity

Ни одна из изученных систем (GitHub Code Scanning, Semgrep, SonarQube) не использует severity как proxy для fix effort. Severity -- это бизнес-приоритет (что исправлять первым), а не инженерная оценка (сколько ходов потребуется).

---

## 4. Adaptive Batch Sizing -- Аналогии из ML/Ops

### 4.1 Inference-Time Compute Scaling

- **Источник:** https://arxiv.org/abs/2407.21787
- **Данные:** Coverage (доля решённых задач) масштабируется log-линейно с числом сэмплов. На SWE-bench Lite: 15.9% при 1 попытке -> 56% при 250 попытках.
- **Ключевой инсайт:** Больше попыток = больше решений, но с diminishing returns и по log-линейному закону. Удвоение попыток НЕ удваивает результат.
- **Применимость к Ralph:** Средняя. Для нашей задачи это значит: лучше сделать 2 focused сессии по 3 findings, чем 1 сессию на 6 findings. Маржинальная полезность дополнительного finding в batch падает.

### 4.2 Self-Debugging (LLM self-correction)

- **Источник:** https://arxiv.org/abs/2304.05128
- **Данные:** Self-debugging улучшает результат на 2-12% (зависит от бенчмарка). "Improves sample efficiency, can match models generating 10x candidate programs."
- **Ключевой инсайт:** Один цикл self-correction (выполнить -> проверить -> исправить) дает основной прирост. Последующие циклы -- diminishing returns.
- **Применимость к Ralph:** Высокая. Наш review->execute -- это один цикл self-correction. Budget должен учитывать, что основной эффект от ПЕРВОГО прохода.

### 4.3 Smolagents (HuggingFace) -- max_steps

- **Источник:** https://huggingface.co/docs/smolagents/guided_tour, https://huggingface.co/docs/smolagents/tutorials/building_good_agents
- **Подход:** Agent loop: `while llm_should_continue(memory): action -> observe -> memory`. Параметр `planning_interval=3` для периодического replanning.
- **Ключевые рекомендации:**
  - "Reduce the number of LLM calls as much as you can"
  - "Group 2 tools in one" -- снизить число вызовов
  - "Logic should be based on deterministic functions rather than agentic decisions"
- **Применимость к Ralph:** Высокая. Принцип "минимум вызовов" поддерживает наш подход: лучше передать chunk findings за раз, чем по одному finding за сессию (каждая сессия = startup overhead).

---

## 5. Эмпирические Данные: Tool Calls по Типу Задачи

### 5.1 SWE-bench Leaderboard (2026)

| Агент | API Calls / Задача | Стоимость / Задача | Resolved |
|-------|-------------------|-------------------|----------|
| Claude 4.5 Opus | ~32.9 | $0.754 | 76.8% |
| Gemini 3 Flash | ~56.1 | $0.356 | 75.8% |
| MiniMax M2.5 | ~60.5 | $0.073 | Ниже |

- Простые задачи: 15-25 вызовов
- Django (средние): 40-50 вызовов
- Сложные задачи: 100+ ходов

### 5.2 Aider на SWE-bench

- Максимум 2 попытки на задачу (main) или 6 попыток (Lite)
- 18.9% решений на main (570 задач)
- Больше попыток не всегда лучше из-за "затенения" правильных ранних решений

### 5.3 Экстраполяция на Ralph

Ralph fix-execute -- это НЕ SWE-bench issue. Наши findings -- это конкретные указания "исправь X в файле Y". Это проще, чем SWE-bench issue, которая требует локализации с нуля.

**Оценка ходов на тип finding:**
- LOW (стилистика, naming): 1-2 хода (прочитать файл + отредактировать)
- MEDIUM (логическая ошибка с указанием): 2-4 хода (прочитать + понять контекст + отредактировать + проверить)
- HIGH (рефакторинг, затрагивает несколько файлов): 3-6 ходов
- CRITICAL (архитектурное изменение): 4-8+ ходов

Но это ОЧЕНЬ грубая оценка. Реальный разброс может быть в 3-5x.

---

## 6. Итоговая Оценка Предложенного Подхода

### 6.1 Что хорошо

1. **Сама идея chunking -- правильная.** Все исследованные системы (Devin, Aider, Agentless, Anthropic best practices) подтверждают: маленькие, сфокусированные задачи работают лучше.
2. **Формула budget = max_turns - overhead -- разумна.** Резервирование ходов на накладные расходы -- стандартная практика.
3. **Приоритизация по severity -- правильна.** HIGH/CRITICAL findings должны обрабатываться первыми.
4. **Инженерное (не LLM) решение о scope -- правильно.** LangChain, Anthropic, smolagents -- все рекомендуют: планирование оставлять инженеру.

### 6.2 Что проблематично

1. **Severity != Fix Effort.** Это главная проблема. CRITICAL SQL injection может фикситься добавлением одного `?` в query, а LOW "rename variable for clarity" может потребовать рефакторинга 5 файлов. Ни одна статическая система анализа (Semgrep, SonarQube) не использует severity как proxy для effort.

2. **Линейная шкала весов необоснована.** Почему CRITICAL=4, а не 6 или 10? Данные SWE-bench показывают, что разброс ходов на задачу -- от 15 до 100+, т.е. разница 7x. Наша шкала 1-4 не отражает реальный разброс.

3. **Overhead = 4 хода -- магическое число.** Нет эмпирических данных для этого значения. Для Ralph overhead -- это: прочитать findings файл (1 ход) + закоммитить (1-2 хода). Но может потребоваться ещё: запуск тестов, навигация, git операции.

4. **Нет fallback для "finding съел весь budget."** Если один HIGH finding потребовал 6 ходов из 6 budget -- остальные findings не обработаны. Нет механизма прерывания или re-chunking.

### 6.3 Риски, которые мы не учли

1. **Взаимозависимость findings.** Если finding A и finding B в одном файле, фикс A может сломать/исправить B. Чанк должен группировать findings по файлам, а не только по весам.

2. **Context pollution.** Каждый finding добавляет текст в промпт. 6 findings = длинный промпт = деградация внимания LLM на последних findings (known issue с long context).

3. **False economy of packing.** Данные SWE-bench показывают diminishing returns. 3 findings за 6 ходов может дать 2 исправления. 2 findings за 6 ходов может дать 2 исправления. Меньший chunk может иметь такой же результат.

4. **Невозвратность ошибки.** Если агент неправильно исправил finding 1 на ходе 2, ходы 3-6 тратятся на исправление ошибки агента, а не на findings 2-3.

### 6.4 Лучшие альтернативы из найденного

**Альтернатива A: Фиксированный chunk size (1-3 findings)**
- Самый простой подход. Aider использует 1 issue за попытку. Devin рекомендует маленькие задачи.
- Плюс: предсказуемый, не требует калибровки весов.
- Минус: может недоиспользовать budget для тривиальных findings.

**Альтернатива B: Adaptive с feedback (рекомендуемая)**
- Начать с консервативного chunk (2-3 findings).
- После первого цикла: измерить фактические ходы на finding.
- Адаптировать chunk size на основе исторических данных.
- По аналогии с TCP slow start / adaptive batch в ML.

**Альтернатива C: Severity для приоритизации, count для sizing**
- Severity определяет ПОРЯДОК обработки (CRITICAL первым).
- Размер chunk определяется фиксированным числом (2-3), не весами.
- Проще, чем weighted, и не имеет проблемы "severity != effort".

---

## 7. Конкретная Рекомендация

### Реализовывать с упрощением (Альтернатива C)

**Формула:**
```
chunk_size = min(N_findings, max_chunk)  // max_chunk = 3 по умолчанию, конфигурируемо
порядок = sort by severity DESC, затем by position in файле ASC
```

**Обоснование:**

1. **Severity для приоритизации -- да.** Это правильно и подтверждено всеми системами. CRITICAL исправлять первым.

2. **Severity для оценки effort -- нет.** Нет эмпирических данных, что severity коррелирует с числом ходов. Лучше использовать фиксированный chunk с запасом.

3. **max_chunk = 3 по умолчанию.** Это 2 хода на finding в среднем при budget=6. Покрывает LOW/MEDIUM. Для HIGH/CRITICAL -- возможно 1-2 findings за chunk. Пользователь может настроить.

4. **Метрики для будущей адаптации.** Логировать: (chunk_size, findings_resolved, turns_used). Через 50-100 прогонов у нас будут реальные данные для калибровки.

**Почему не weighted:**
- Добавляет сложность без доказанной пользы.
- Весовая шкала (1-4) -- произвольная, требует калибровки.
- Failure mode: один CRITICAL=4 забирает почти весь budget=6, но реально может фикситься за 2 хода.

**Что оставить от исходного предложения:**
- Идея `budget = max_turns - overhead` -- хорошая как safety net. Если chunk_size * avg_turns_per_finding > budget, уменьшить chunk.
- Приоритизация по severity -- обязательно.

---

## Приложение: Источники

| # | Источник | Ключевой инсайт | Применимость |
|---|---------|-----------------|-------------|
| 1 | SWE-Agent (arXiv:2405.15793) | Один агент = одна issue, лимит по стоимости | Средняя |
| 2 | Agentless (arXiv:2407.01489) | 3-фазный пайплайн лучше свободного агента, $0.70/задача | Высокая |
| 3 | AutoCodeRover (arXiv:2404.05427) | AST + итеративный поиск, $0.43/задача | Средняя |
| 4 | Aider SWE-bench | Max 2 попытки, больше != лучше | Высокая |
| 5 | Devin | "Keep sessions under 3 hours, break down large tasks" | Высокая |
| 6 | SWE-bench Leaderboard 2026 | Claude: ~33 API calls/issue, 15-100+ разброс | Критическая |
| 7 | Anthropic: Claude SWE-bench | "100+ turns", "tenacious but expensive" | Критическая |
| 8 | Anthropic: Building Agents | Orchestrator-Workers, Evaluator-Optimizer паттерны | Высокая |
| 9 | LangChain: Planning for Agents | "Remove planning from LLM to engineers" | Высокая |
| 10 | Magentic-One (Microsoft) | Stall detection, dual-loop architecture | Средняя |
| 11 | Semgrep Findings | Severity = Likelihood x Impact, NOT fix effort | Критическая |
| 12 | Inference-Time Scaling (arXiv:2407.21787) | Log-linear scaling, diminishing returns | Средняя |
| 13 | Self-Debugging (arXiv:2304.05128) | 2-12% gain per self-correction cycle, diminishing | Высокая |
| 14 | Smolagents (HuggingFace) | "Reduce LLM calls", planning_interval, deterministic logic | Высокая |
| 15 | MapCoder (arXiv:2405.11403) | 4-agent pipeline: recall->plan->generate->debug | Средняя |
