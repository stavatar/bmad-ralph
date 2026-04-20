# Атомизация задач в LLM-планировании: аналоги, фреймворки и подходы для ralph plan

> **Дата:** 2026-03-09
> **Проект:** bmad-ralph — фича "ralph plan улучшение"
> **Фаза:** Research (Phase 0, BMad Method Brownfield)
> **Источники:** MetaGPT [1], OpenHands [2], LPW [3], Self-Planning [4], MSG [5], Devin [6], Cursor Plan Mode [7], BMAD-Method [8], INVEST [9], Structured Output [10]

---

## Executive Summary

Проблема bundle-задач в LLM-планировании имеет системный характер: языковые модели оптимизированы для связного текста, а не для структурной декомпозиции с жёсткими границами. Когда `ralph plan` генерирует задачи из PRD (10K–100K токенов), LLM группирует логически связанные изменения в одну нарративно-цельную задачу — даже если они затрагивают несколько независимых слоёв системы.

Анализ лидеров индустрии (MetaGPT, Cursor, OpenHands, Devin) и академических работ (LPW +25.4% Pass@1 [3], Self-Planning +25.2% [4]) показывает единую закономерность: **лучшие системы разделяют планирование и атомизацию как отдельные фазы**. MetaGPT использует ролевую цепочку с структурированными промежуточными артефактами [1], Cursor явно блокирует исполнение в Plan Mode [7], OpenHands требует атомарности задач на входе [2].

Для `ralph plan` выявлены три подхода:
- **Подход A (Prompt Engineering):** изменения только в промпте, быстро, но ограниченно (~80-90 задач, потолок из-за Lost in the Middle)
- **Подход B (Двухфазная генерация):** новый `atomize`-агент между generate и review, соответствует LPW и MetaGPT, ожидаемый результат 100-130 задач, <3 findings
- **Подход C (Structured Output):** JSON Schema принуждение, эффективно структурно, но ограничено по Claude API

**Рекомендация:** реализовать Подход B как основной (sprint N+1), с немедленным улучшением Подхода A (sprint N). Ключевой архитектурный принцип: reviewer должен **верифицировать** атомарность, а не **обеспечивать** её — текущая конфигурация — архитектурная инверсия.

---

## 1. Проблема bundle-задач в ralph plan

### 1.1 Почему LLM генерирует bundles

`ralph plan` принимает PRD и архитектурные документы и генерирует `sprint-tasks.md` — список атомарных задач для выполнения Claude Code сессиями. Главная проблема: LLM создаёт "bundle-задачи" вида "Создать UserService, подключить к DI-контейнеру и добавить health endpoint" вместо трёх атомарных задач.

Механизм проблемы — три фактора:

**Lost in the Middle:** исследования показывают, что LLM при длинном контексте хуже извлекают информацию из середины промпта. Правила атомарности, помещённые в середину plan.md (100K+ токенов), систематически игнорируются. Модель "запоминает" начало (определение задачи) и конец (формат), но специфические правила — нет.

**Отсутствие структурного принуждения:** LLM генерирует свободный текст. Bundle-задача синтаксически корректна и семантически связна — нет механизма, блокирующего "and" между разными директориями. Все ограничения остаются "мягкими" рекомендациями.

**Attention decay:** к 50-й задаче в списке модель "забывает" ограничения из начала промпта. Bundle-задачи концентрируются в середине и конце списка — именно там, где attention к системным инструкциям минимальна.

**Bias к нарративной связности:** предобучение оптимизирует модель за связность текста. "Implement X, update Y, and add tests for Z" — это хорошее предложение по RLHF-метрикам. Bundle-задача — просто связное предложение с несколькими действиями; модели не встроен bias против неё.

### 1.2 Последствия для ralph plan

1. **Трудность оценки прогресса:** нельзя понять, на каком шаге внутри bundle находится агент
2. **Размытые границы коммитов:** один коммит затрагивает несколько несвязанных изменений
3. **Повышенный риск gate-fail:** gate-проверка может провалиться по причинам, не связанным с основной функциональностью
4. **Невозможность параллелизации:** bundle-задачи содержат скрытые зависимости

Текущее состояние после улучшения промпта: 73 задачи, 13 findings от reviewer после 2 retry. Self-Refine потолок: 2-3 итерации — максимум без структурных изменений [3].

---

## 2. LLM-инструменты планирования: как лидеры решают декомпозицию

### 2.1 MetaGPT: цепочка структурированных артефактов

MetaGPT [1] (ICLR 2024 Oral, top 1.2%) решает проблему декомпозиции через ролевую архитектуру с Standardized Operating Procedures:

```
User Requirements → Product Manager (PRD) → Architect (System Design) →
Project Manager (Task Distribution) → Engineer (Code) → QA (Tests)
```

**Ключевой инсайт: каждый агент получает структурированный вход и производит структурированный выход.** Project Manager получает System Design с явными компонентами и API-контрактами, выдаёт task distribution, где каждая задача = один файл/модуль. Bundling невозможен структурно: если System Design содержит 10 файлов, PM генерирует ровно 10 задач.

Результат: HumanEval Pass@1 = 85.9%. Структурированные промежуточные артефакты "значительно повышают качество итогового кода" [1].

Применимость к `ralph plan`: аналог — разделить генерацию на "Component Map" (какие файлы будут изменены и как) и "Task Assignment" (одна задача на файл/компонент). `ralph plan` сейчас маппирует PRD напрямую на задачи — эквивалент попытки PM выдать task list без System Design.

### 2.2 Cursor / Windsurf / Cline: Plan & Act разделение

Cursor Plan Mode [7] реализует строгое разделение фаз:
- **Plan Mode:** модель читает контекст, задаёт уточняющие вопросы, генерирует editable Markdown план с checkboxes. Исполнение заблокировано.
- **Act Mode:** модель исполняет конкретный checkbox. Генерация нового плана заблокирована.

Официальная документация Cursor: *"AI coding breaks when LLMs plan and code simultaneously"* [7]. Windsurf, Cline реализуют идентичный паттерн; Aider использует `architect mode + editor mode` с разными моделями для планирования и реализации.

Применимость: `ralph plan` уже разделяет генерацию и исполнение на уровне CLI (`plan` vs `run`). Но внутри фазы `generate` нет разделения "draft plan" vs "atomize plan".

### 2.3 Devin: планирование перед исполнением

Devin (Cognition AI) [6] создаёт детальный step-by-step план перед любым действием, сохраняет в scratchpad, и сверяется с ним на каждом шаге. Это решает attention decay: план живёт в отдельном контексте и доступен в полном объёме на каждом шаге. Достигает 13.86% на SWE-bench.

"Живое планирование" в отличие от one-shot генерации `ralph plan` допускает итерационное уточнение гранулярности. Devin может уточнить задачу, обнаружив новую информацию в процессе.

### 2.4 OpenHands: атомарность как архитектурное требование

OpenHands [2] явно формулирует: *"Agents great for small, atomic coding tasks — the sort done in a single commit."* Параллельные агенты на атомарных задачах сокращают timeline с месяцев до дней. Достигает 72% resolution rate на SWE-Bench Verified с Claude Sonnet 4.5.

Архитектурный выбор: OpenHands не дробит large tasks во время выполнения. Атомарность задаётся на входе — через структуру work items. Ответственность за атомарность лежит на планировщике, а не на executore.

---

## 3. Академические подходы к двухфазному планированию

### 3.1 LPW: Planning-Driven Programming

LPW [3] — наиболее релевантный академический результат для `ralph plan`. Двухфазная архитектура даёт **+25.4% Pass@1** над прямой генерацией:

**Фаза 1 — Solution Planning:**
1. LLM декомпозирует задачу на sub-problems
2. Генерирует test cases для верификации понимания
3. Верифицирует plan через тест-кейсы: "соответствует ли план тест-кейсам?"
4. Если нет — Self-Refine: LLM улучшает план через self-feedback

**Фаза 2 — Implementation:**
LLM имплементирует по уже верифицированному плану (не по исходной задаче).

Результаты на GPT-4o: HumanEval 98.2%, MBPP 84.8%, APPS 64.0%, CodeContest 35.3% [3].

Ключевой инсайт для `ralph plan`: **верификация каждого sub-plan до следующего шага** эффективнее, чем post-hoc review финального списка. Текущая архитектура `ralph plan` использует reviewer после генерации полного списка задач — это инвертированный порядок.

### 3.2 Self-Planning и Self-Refine

Self-Planning [4] показал +25.2% на HumanEval через two-step: (1) planning phase с few-shot промптингом, (2) implementation по плану. Few-shot примеры атомарных задач в planning phase критичны: модель имитирует структуру примеров.

Self-Refine (Madaan et al., NeurIPS 2023): LLM итеративно улучшает вывод через собственный feedback. **Важное ограничение:** Self-Refine эффективен для 2-3 итераций, после чего модель "застревает" в локальном оптимуме. Это объясняет, почему `ralph plan` с 2 retry оставляет 13 issues — LLM в retry улучшает те же задачи, не меняя структурный подход к декомпозиции.

MSG [5] добавляет промежуточный артефакт "code architecture" между solution plan и implementation. Два промежуточных артефакта дают дополнительное структурирование.

### 3.3 Structured Output: принуждение через JSON Schema

Constrained decoding [10] маскирует невалидные токены, принуждая генерировать только токены, соответствующие JSON Schema. OpenAI Structured Outputs (август 2024) гарантирует 100% соответствие схеме.

**Критическая проблема:** constrained decoding искажает distribution вероятностей — модель вынуждена выбирать из ограниченного набора токенов, что снижает semantic naturalness [10].

**Решение — `chain_of_thought` поле перед структурированными полями:** модель "думает вслух" в свободном поле, затем фиксирует структурированный вывод. Это сохраняет reasoning при structured output.

---

## 4. SDD-фреймворки: структурные гарантии атомарности

### 4.1 BMAD-Method: story-driven decomposition

BMAD-Method [8] — наиболее близкий аналог, поскольку `bmad-ralph` вырос из этого метода. Scrum Master разбивает PRD на атомарные story files:
- Acceptance criteria (AC) — конкретные, проверяемые условия
- User value — зачем это нужно
- Explicit scope — что входит и что НЕ входит
- Test plan

Ключевой структурный инсайт: **story file как контекстное ограничение**. LLM генерирует задачи для одной story, видя только её scope — это физически ограничивает возможность bundle. V6 BMAD-Method вводит строгую интеграцию sprint planning с логическим маппингом на Jira/Linear.

`ralph plan` генерирует задачи напрямую из PRD без промежуточного story-артефакта. Это эквивалент попытки PM выдать task list, не видя stories — именно это и создаёт bundle-задачи.

### 4.2 INVEST: операциональные критерии

INVEST [9] даёт формальный язык для оценки атомарности:

- **Independent:** задача не имеет имплицитных зависимостей (нет cross-directory зависимостей внутри задачи)
- **Negotiable:** scope не фиксирован, можно уточнять
- **Valuable:** задача приносит самостоятельную измеримую ценность
- **Estimable:** сложность оценима изолированно
- **Small:** выполняется в одну сессию агента
- **Testable:** конкретный `verify:` shell command

Bundle-задача нарушает как минимум **I** (скрытые зависимости) и **T** (нельзя верифицировать части bundle независимо).

**Операционализация как co-change test:** "могут ли файлы в задаче изменяться в разных независимых коммитах?" Если да — атомарна. Если нет — bundle.

### 4.3 Вертикальный vs горизонтальный разрез

Agile рекомендует **вертикальный разрез** [9]: каждый slice — полная функциональность через все слои для одной фичи (НЕ "UI отдельно, DB отдельно"). 8 стратегий: по workflow steps, business rules, happy/unhappy flows, input options, data types, операциям, test cases, ролям.

**Горизонтальный разрез** (anti-pattern): задачи по архитектурному слою. Нарушает Independent и Valuable в INVEST.

Для coding agents: оптимальная гранулярность — "один логический компонент" (файл/функция/интерфейс) с полной функциональностью этого компонента. THE ONE RULE в `ralph plan` ("≤2 абстракции, нет and/or между разными директориями") — это операционализация вертикального разбиения. Проблема — в enforcement, не в определении.

---

## 4a. SDD-фреймворки: двухфазное планирование как архитектурный стандарт

Исследование SDD-фреймворков 2024–2025 раскрывает критический паттерн: **все ведущие инструменты реализуют явное разделение фазы создания спецификации и фазы генерации задач**. Это не случайность — это архитектурное решение, продиктованное опытом.

### 4a.1 GitHub Spec Kit: Constitution → Specify → Plan → Tasks → Implement

GitHub Spec Kit [11] кодирует многошаговый workflow:

```
Constitution → Specify → Plan → Tasks → Implement → PR
```

Каждая фаза — отдельный артефакт, входящий во входные данные следующей:

1. **Specify:** разработчик описывает ЧТО нужно построить. LLM генерирует детальную спецификацию: user stories, acceptance criteria, workflows, success metrics.
2. **Plan:** разработчик задаёт технические ограничения (стек, архитектура, compliance). LLM генерирует технический plan на основе спецификации.
3. **Tasks:** задачи декомпозируются из спецификации с явным управлением зависимостями, маркерами параллельного выполнения и путями к файлам.
4. **Implement:** агент реализует каждую задачу отдельно.

**Ключевой инсайт для ralph plan:** Tasks-фаза — это не генерация из сырых требований, а декомпозиция из уже верифицированного Plan-артефакта. Задачи наследуют структуру из Plan, а не из PRD напрямую. Это структурно предотвращает bundle: Plan описывает архитектурные компоненты → Tasks — по одной задаче на компонент.

### 4a.2 AWS Kiro: Specs как живой артефакт между требованиями и кодом

AWS Kiro [12] позиционирует себя как "первый инструмент, принёсший spec-driven development в AI coding". Рабочий процесс:

1. **Промпт → Spec:** natural language → требования в EARS notation + acceptance criteria
2. **Spec → Architecture:** анализ кодовой базы → system design + tech stack
3. **Architecture → Tasks:** implementation plan с discrete tasks, sequenced по зависимостям
4. **Tasks → Code + Tests + Docs:** агент реализует

**Steering Files** в Kiro — аналог `plan.md` промпта в `ralph plan`, но разделённые по доменам: product, tech, structure, api-standards, testing-standards, security-policies. Каждый steering file управляет отдельным аспектом генерации задач.

**Критический инсайт:** Kiro создаёт Tasks из Architecture (а не из Spec напрямую). Промежуточный архитектурный артефакт принуждает задачи к архитектурным границам. Это тот же паттерн, что MetaGPT System Design → Task Distribution [1].

### 4a.3 Tessl: Spec-as-source, код генерируется из спецификации

Tessl [11] идёт дальше — в модели "spec-as-source" спецификация является первичным артефактом, а код генерируется из неё. Это инвертирует традиционный подход: не "код, задокументированный спецификацией", а "спецификация, из которой порождается код".

В контексте задач: Tessl генерирует implementation checklist прямо из spec sections. Каждый раздел spec → один чанк задач. Bundle невозможен структурно: задачи ограничены scope одного spec-раздела.

### 4a.4 BMAD-Method: 4-фазная методология с явным разделением Planning и Implementation

BMAD-Method [8] реализует наиболее детально проработанную многофазную модель:

```
Phase 0 (Discovery): Brainstorm → Research → Product Brief
Phase 1 (Planning):  PRD → UX Design
Phase 2 (Solutioning): Architecture → Epics & Stories → Implementation Readiness
Phase 3 (Implementation): Sprint Planning → Dev Story → Review
```

**Двухфазность на уровне stories:** в 2025 BMAD-Method ввёл критическое изменение — **Epics и Stories создаются ПОСЛЕ Architecture** (не из PRD напрямую). Это произошло потому что:

> *"Architecture decisions (database, API patterns, tech stack) directly affect how work should be broken down"* [8]

Это прямое признание проблемы bundle-задач: без архитектурного контекста stories и tasks получались слишком широкими и захватывали несколько архитектурных слоёв.

**Структурная гарантия:** workflow строит контекст последовательно — каждая фаза производит документы, которые информируют следующую. Агенты всегда знают "что строить и почему" благодаря накопленному контексту. Story файлы — контекстное ограничение: SM агент видит только scope одной story при генерации задач.

### 4a.5 SDD-паттерн: обобщение

Анализ всех SDD-фреймворков выявляет единый паттерн двухфазного планирования:

```
Фаза A: Intent → Specification
         (что строим, зачем, какие ограничения)

Фаза B: Specification → Atomic Tasks
         (как строим, конкретные шаги)
```

Разделение фаз решает bundle-проблему структурно:
- **Фаза A** работает с нарративом — здесь связность и полнота важнее атомарности
- **Фаза B** работает с архитектурными единицами — здесь атомарность принуждается через scope Spec/Architecture

| Фреймворк | Фаза A артефакт | Фаза B артефакт | Структурное ограничение задач |
|---|---|---|---|
| GitHub Spec Kit | Spec + Plan | Tasks из Plan | По Plan-секциям |
| AWS Kiro | Spec | Tasks из Architecture | По архитектурным компонентам |
| Tessl | Spec-as-source | Tasks из Spec | По Spec-разделам |
| BMAD-Method | PRD + Architecture | Stories + Tasks | По Architecture-компонентам |
| MetaGPT [1] | PRD + System Design | Task Distribution | Один файл = одна задача |
| `ralph plan` (сейчас) | PRD + docs | Tasks напрямую | ❌ Нет промежуточного артефакта |

**Вывод:** `ralph plan` — единственный инструмент в таблице без промежуточного архитектурного артефакта между требованиями и задачами. Это и есть корневая причина bundle-проблемы.

---

## 5. Три подхода для ralph plan: детальный анализ

### Подход A: Prompt Engineering (текущий, частично реализован)

**Статус:** реализован частично. 48 → 83 → 73 задачи через итерации промпта. 13 findings после 2 retry.

**Описание.** Улучшение `plan.md` промпта: явные правила, few-shot примеры bundle → atomic, co-change test, FR×1.5 формула, размещение правил в начале и конце промпта (обход Lost in the Middle).

**Ключевые улучшения для Подхода A:**
1. Переместить THE ONE RULE и co-change test в **начало** промпта (не середину)
2. Добавить 3 few-shot примера bundle → atomic с аннотацией причины разбиения [4]
3. Явные INVEST-критерии как numbered checklist: LLM должен проверить каждый пункт
4. Негативные примеры: что НЕ является атомарной задачей (по BMAD-Method [8] anti-patterns)

**Почему недостаточно для решения проблемы:**
- Lost in the Middle: правила при 100K+ токенах игнорируются систематически
- Self-Refine потолок: 2-3 итерации максимум [3]; 4-я итерация не улучшит результат
- "Мягкое" принуждение: LLM следует правилам как рекомендациям, не как инвариантам

**Ожидаемый потолок:** 80-90 атомарных задач, 6-8 findings в reviewer.

**Оценка:** низкая сложность, ограниченный эффект. Реализовать как немедленный quick win.

---

### Подход B: Двухфазная генерация (Draft → Atomize → Review)

**Научное обоснование:** прямое соответствие LPW (+25.4% Pass@1 [3]), MetaGPT PM agent [1], OpenHands атомарности [2].

**Архитектура:**

```
Входные документы (PRD, architecture)
        │
        ▼
┌───────────────────────┐
│  Фаза 1: Draft        │  ← существующий plan.md промпт
│  Свободная генерация  │    (убрать жёсткие правила атомарности)
│  ~50-80 задач         │    (фокус: покрытие всех FR)
└───────────┬───────────┘
            │  draft_tasks.md
            ▼
┌───────────────────────┐
│  Фаза 2: Atomize      │  ← новый atomize.md промпт
│  Co-change test       │    (одна задача на вызов)
│  per-task splitting   │    (параллельно: 4 goroutines)
│  ~100-130 задач       │
└───────────┬───────────┘
            │  atomized_tasks.md
            ▼
┌───────────────────────┐
│  Фаза 3: Review       │  ← существующий review.md промпт
│  Верификация          │    (ожидаемый результат: <3 findings)
└───────────────────────┘
```

**Алгоритм atomize-агента:**

```
atomize(task Task) []Task:
  1. Получить одну задачу: title, files[], provides, verify
  2. Prompt (короткий ~2K токен):
     - Определение атомарной задачи
     - Co-change test: "могут ли files[] изменяться в разных коммитах?"
     - THE ONE RULE (≤2 абстракции)
     - Если атомарна → вернуть [task] без изменений
     - Если bundle → вернуть [task_a, task_b, ...task_n] без потери coverage
  3. Coverage invariant: union(child.files) ⊇ parent.files

atomizeAll(draft []Task) []Task:
  - 4 параллельных goroutines (worker pool)
  - Flatten result
  - Log: draft_count → atomized_count
```

**Технические детали для `plan/plan.go`:**

```go
func (p *Plan) Run(ctx context.Context) error {
    // Фаза 1: существующая generate()
    tasks, err := p.generate(ctx)
    if err != nil { return fmt.Errorf("plan: generate: %w", err) }

    // Фаза 2: новая atomize() — между generate и review
    atomized, err := p.atomize(ctx, tasks)
    if err != nil { return fmt.Errorf("plan: atomize: %w", err) }

    // Фаза 3: существующий reviewLoop()
    return p.reviewLoop(ctx, atomized)
}
```

**Стоимость:** 70 задач × ~2K токен = ~140K дополнительных токен. При $3/M input = ~$0.42 за запуск.

**Параллелизм:** 4 параллельных вызова Claude через worker pool сокращают время Фазы 2 в 4x.

**Промежуточный вариант B2 (Component Map):** вместо split по задачам — промежуточный артефакт "Component Map" (список файлов + тип изменения + зависимости). Фаза 1 генерирует Component Map (аналог MetaGPT System Design), Фаза 2 генерирует по одной задаче на компонент.

```
PRD → [LLM #1] → Component Map → [LLM #2] → Atomic Task List
```

**Плюсы Подхода B:**
- Академически обоснован: LPW +25.4%, MetaGPT, OpenHands
- Короткий контекст на вызов: нет Lost in the Middle
- Co-change test на конкретной задаче (не абстрактном промпте)
- Coverage invariant алгоритмически проверяем
- Совместим с форматом sprint-tasks.md (Markdown выход)
- Трассируемость: дочерние задачи ссылаются на bundle-родителей

**Минусы:**
- Двойной LLM-вызов: +N вызовов на задачу (но параллельно)
- Новая фаза в `plan/plan.go` (средняя сложность)
- Риск потери coverage при неправильном split (решается invariant-проверкой)

**Ожидаемый результат:** 100-130 атомарных задач, <3 findings, reviewer проходит с первого раза.

---

### Подход C: Structured Output (JSON Schema)

**Описание.** Генерация задач через JSON Schema с полями, структурно предотвращающими bundle.

**Схема задачи:**

```json
{
  "type": "object",
  "properties": {
    "chain_of_thought": {"type": "string"},
    "tasks": {
      "type": "array",
      "items": {
        "required": ["id", "title", "files", "provides", "verify"],
        "properties": {
          "files": {
            "type": "array",
            "maxItems": 2,
            "description": "Max 2 files enforces THE ONE RULE"
          },
          "chain_of_thought": {"type": "string"},
          "provides": {"type": "string"},
          "verify": {"type": "string"}
        }
      }
    }
  }
}
```

Поле `"files": {"maxItems": 2}` — прямое структурное принуждение THE ONE RULE. `chain_of_thought` перед `answer` сохраняет reasoning при structured output [10].

**Техническая реализация в ralph plan:**
- Claude API: поддерживает JSON mode, но не полный constrained decoding (как OpenAI Structured Outputs)
- Практический эффект: Claude хорошо следует схеме в промпте (~95%), не 100%
- Требуется: validation post-processing, retry при schema violations
- JSON → Markdown конвертер для sprint-tasks.md

**Плюсы:**
- Структурная гарантия: `maxItems: 2` физически блокирует bundle по файлам
- Машиночитаемый выход: прямой маппинг в Jira/Linear (BMAD-Method V6 [8])
- Явные зависимости через `dependencies` поле

**Минусы:**
- Constrained decoding снижает semantic naturalness [10]
- Claude API не даёт 100% гарантию соответствия схеме
- Не решает семантические bundles: задача с одним файлом может семантически содержать несколько ответственностей
- Высокая сложность: JSON parsing, schema validation, JSON→MD конвертер

**Ожидаемый результат:** 90-110 задач, ~5% структурных нарушений (требуют retry).

---

### Сравнительная таблица подходов

| Критерий | Подход A | Подход B | Подход C |
|---|---|---|---|
| **Сложность реализации** | Низкая (промпт) | Средняя (новая фаза) | Высокая (парсинг + конвертер) |
| **Ожидаемое количество задач** | 80–90 | 100–130 | 90–110 |
| **Устраняет bundles** | ~80% (мягко) | ~95% (алгоритмически) | ~90–95% (структурно) |
| **Требует изменений Go кода** | Нет | Да (atomize + worker pool) | Да (JSON parsing, validation) |
| **Дополнительные LLM-вызовы** | 0 | N параллельных | 0 |
| **Риск деградации качества** | Низкий | Низкий | Средний (constrained decoding) |
| **Совместимость с pipeline** | Полная | Требует новой фазы | Требует рефакторинга |
| **Coverage invariant** | Не гарантирован | Проверяется | Зависит от схемы |
| **Соответствие академическим данным** | Self-Planning [4] | LPW [3] (+25.4%) | Structured Output [10] |
| **Ключевой риск** | Lost in the Middle | Coverage loss при split | Semantic bundling |

---

## 6. Рекомендации

### Краткосрочно (текущий sprint)

Применить улучшения Подхода A:
1. Переместить THE ONE RULE в **начало** plan.md (первые 500 токен)
2. Добавить 3 few-shot примера: bundle → 2-3 атомарных задачи (с аннотацией)
3. Повторить co-change test в **конце** промпта как checklist (обход attention decay)
4. Негативные примеры из реальных findings reviewer

Ожидаемый результат: 85-90 задач, 6-8 findings.

### Среднесрочно (sprint N+1)

**Реализовать Подход B** — двухфазная генерация с atomize-агентом:

1. Создать `plan/prompts/atomize.md` с co-change test промптом
2. В `plan/plan.go` добавить метод `atomize()` с worker pool (4 параллельных вызова)
3. Coverage invariant: `union(child.files) ⊇ parent.files`
4. Метрика: логировать `draft_count → atomized_count`
5. Рассмотреть вариант B2 (Component Map) для максимального эффекта

Ожидаемый результат: 100-130 задач, <3 findings, reviewer проходит с первого раза.

### Долгосрочно

Гибрид B+C: двухфазная генерация, где Фаза 2 (atomize) выдаёт JSON Schema вместо Markdown. Это даёт и семантическую верификацию (двухфазность), и структурную гарантию (maxItems: 2). `chain_of_thought` поле снимает проблему deградации constrained decoding.

Ждать поддержки JSON Schema constrained decoding в Claude API (по аналогии с OpenAI Structured Outputs августа 2024).

### Ключевой архитектурный принцип

> **Reviewer должен верифицировать атомарность, а не обеспечивать её.** Текущая конфигурация перекладывает декомпозицию на reviewer — это архитектурная инверсия. MetaGPT, LPW, Cursor — все лидеры используют специализированный агент планирования **до** верификации [1][2][3][7].

### Метрики успеха

| Метрика | Сейчас | Цель A | Цель B |
|---------|--------|--------|--------|
| Задач в sprint-tasks.md | 73 | 85-90 | 100-130 |
| Findings после review | 13 | 6-8 | <3 |
| Findings после 2 retry | 13 | 4-6 | 0-1 |
| Bundle rate (задач с >1 пакета) | ~18% | ~10% | ~3% |

---

## 7. Ссылки

[1] Hong, S. et al. **MetaGPT: Meta Programming for a Multi-Agent Collaborative Framework**. ICLR 2024 Oral (top 1.2%). https://arxiv.org/abs/2308.00352

[2] Wang, X. et al. **OpenHands: An Open Platform for AI Software Developers as Generalist Agents**. 2024. https://arxiv.org/abs/2407.16741

[3] Tian, R. et al. **LPW: Planning-Driven Programming with Large Language Models**. OpenReview ICLR 2024. +25.4% Pass@1. https://openreview.net/forum?id=Fr6bjeqRec

[4] Jiang, X. et al. **Self-Planning Code Generation with Large Language Models**. ACM TOSEM 2024. +25.2% on HumanEval. https://arxiv.org/abs/2303.06689

[5] **Multi-Stage Guided Code Generation (MSG)**. ScienceDirect 2024. https://www.sciencedirect.com/article/abs/pii/S095219762401649X

[6] Cognition AI. **Introducing Devin, the first AI software engineer**. 2024. https://cognition.ai/blog/introducing-devin

[7] Cursor. **Plan Mode documentation**. 2024. https://cursor.com/docs/agent/planning

[8] BMad Code. **BMAD-METHOD: Breakthrough Method for Agile AI-Driven Development**. V6, 2024-2025. https://github.com/bmad-code-org/BMAD-METHOD

[9] Green, P. & Tanner, R. **The Humanizing Work Guide to Splitting User Stories**. INVEST criteria, 8 vertical slicing strategies. https://www.humanizingwork.com/the-humanizing-work-guide-to-splitting-user-stories/

[10] **Generating Structured Outputs from Language Models: Benchmark and Studies**. arXiv 2025. Constrained decoding, JSON Schema, chain_of_thought field. https://arxiv.org/html/2501.10868v1

[11] GitHub / Tessl. **Understanding Spec-Driven-Development: Kiro, spec-kit, and Tessl**. Martin Fowler, 2025. Workflow: Constitution → Specify → Plan → Tasks → Implement. https://martinfowler.com/articles/exploring-gen-ai/sdd-3-tools.html

[12] AWS. **Kiro: Agentic AI development from prototype to production**. 2025. Spec → Architecture → Tasks pipeline, steering files. https://kiro.dev/docs/specs/

[13] DeepWiki. **BMAD-METHOD: Four-Phase Methodology Overview**. 2025. Epics/Stories после Architecture; Phase 0–3 структура. https://deepwiki.com/bmadcode/BMAD-METHOD/4.1-four-phase-methodology-overview

[14] Thoughtworks. **Spec-driven development: Unpacking one of 2025's key new AI-assisted engineering practices**. 2025. Intent → Spec → Plan → Execution паттерн. https://www.thoughtworks.com/en-us/insights/blog/agile-engineering-practices/spec-driven-development-unpacking-2025-new-engineering-practices
