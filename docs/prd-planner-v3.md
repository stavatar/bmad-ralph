---
stepsCompleted: [1, 2, 3, 4, 7, 8, 9, 10, 11]
inputDocuments:
  - docs/planner-v3-plan.md
  - docs/project-context.md
  - docs/prd.md
  - C:\Users\Stepan\Documents\Ralph_Planner_V3_Validation_20260312\research_report_20260312_ralph_planner_v3_validation.md
  - C:\Users\Stepan\Documents\Interleaved_Planning_Execution_Research_20260312\research_report_20260312_interleaved_planning_execution.md
  - C:\Users\Stepan\Documents\Harness_Engineering_Ralph_Planner_Research_20260312\research_report_20260312_harness_engineering_ralph_planner.md
  - C:\Users\Stepan\Documents\AI_Agent_Planning_Strategies_Research_20260312\research_report_20260312_ai_agent_planning_strategies.md
  - C:\Users\Stepan\Documents\SDD_Research_20260312\research_report_20260312_sdd_approaches.md
  - C:\Users\Stepan\Documents\AI_Agent_Observability_Research_20260312\research_report_20260312_ai_agent_orchestrator_observability.md
workflowType: 'prd'
lastStep: 11
project_name: 'bmad-ralph'
user_name: 'Степан'
date: '2026-03-12'
---

# Product Requirements Document — bmad-ralph Planner v3

**Author:** Степан
**Date:** 2026-03-12

---

## Executive Summary

Ralph Planner v3 — глубокий рефакторинг планировщика CLI-оркестратора ralph, переходящий от неэффективных многоитерационных AI-ревью (v1) к архитектуре "deterministic-first + max 1 AI review + incremental patching + interleaved execution + exhaustive observability".

### Проблема

Текущий планировщик (v1) тратит ~55% из ~90 минут на AI-ревью карусели, которые не сходятся — каждый фикс порождает новые замечания (доказано NeurIPS 2024, Tang et al. — exploration-exploitation tradeoff). ~70% планов принимаются по таймауту, а не по качеству. Стоимость: $2-5 за один план. При этом отсутствует какая-либо observability — невозможно понять, куда уходят токены, какие фазы тормозят, деградируют ли промпты.

### Решение

1. **Детерминистическая валидация** — структурные ошибки (YAML, DAG циклы, ID уникальность, cross-epic interface consistency, shared_files overlap) ловятся Go-кодом за 0 токенов, до любого AI-ревью
2. **Инкрементальный патч с post-patch re-validation** — точечные фиксы конкретных issues вместо перегенерации всего плана; после патча — повторная детерминистическая валидация; при неудаче — fallback на полную перегенерацию
3. **Spec anchoring** — ревьюер проверяет план против PRD + project module structure, НЕ против прошлых замечаний (Augment Intent pattern)
4. **Ослабленный монотонный fix-контракт** — патч SHOULD NOT удалять контент, не упомянутый в issues (SHOULD NOT, не MUST NOT — разрешает удаление дубликатов)
5. **Промежуточная гранулярность** — задачи с package name + function category + semantic intent, без конкретных сигнатур (FeatureBench: -20-67% при полном удалении interface info)
6. **Reasoning sandwich** — extended thinking (xhigh) для генерации epic-plan и AI-ревью, standard (high) для задач и патча (LangChain TerminalBench: +12.6 п.п. без смены модели)
7. **Минимализм контекста** — сокращение промптов с ~140 до ~80-100 строк; conditional examples; один reference + один anti-example (ETH Zurich: лишний контекст = -3% success, +20% costs)
8. **Interleaved execution** — план волны N → выполнение → план волны N+1 с контекстом реального кода; epic-plan заморожен; context budget ~2000 токенов; wave failure: retry/skip/abort (НЕ rollback)
9. **Knowledge Bridge** — знания runner (LEARNINGS.md + ralph-*.md, 6 quality gates, двухканальная доставка) инжектируются в промпт задач через buildKnowledgeReplacements(); в interleaved mode знания от волны N доступны при планировании волны N+1
10. **Архитектурные инструкции** — промпт epic-plan инструктирует создавать 3-6 forward-only архитектурных слоёв с invariants вместо micromanagement (OpenAI Codex pattern)
11. **Исчерпывающая observability и метрики** — трёхуровневая система мониторинга (Run/Phase/Trend), структурные метрики плана, token economics с cost attribution, prompt degradation detection, JSONL экспорт по стандартам OpenTelemetry GenAI

### Что делает это особенным

- **Единственный CLI-оркестратор с детерминистической pre-validation DAG-планов** — 9 проверок epic-plan + 6 проверок tasks, все за 0 токенов
- **Interleaved mode с knowledge bridge** — реальный код и накопленные знания информируют каждую следующую волну планирования; цикл стабилизации из Harness Engineering Playbook работает автоматически
- **Полная observability** — от структурных метрик плана (Critical Path Length, Fanout Ratio, Dependency Density, Wave Balance Gini) до token economics (cache hit rate, cost per epic, phase cost distribution) и prompt degradation detection (prompt hash tracking, review pass rate trend, Structural Similarity Index)
- **Исследовательская база** — архитектура подтверждена 6 deep research отчётами (87+ источников): review loops validation, interleaved execution, spec anchoring, harness engineering, AI planning strategies, observability best practices

## Project Classification

**Technical Type:** cli_tool / developer_tool — Go CLI-оркестратор для AI-assisted разработки
**Domain:** AI agent orchestration (scientific/general) — оркестрация LLM-сессий, DAG-планирование, multi-phase validation
**Complexity:** medium-high — multi-phase AI оркестрация, детерминистическая валидация DAG, crash recovery, interleaved plan↔execute, knowledge bridge, трёхуровневая observability

## Success Criteria

### User Success

- Разработчик получает структурно корректный план с первой генерации в >90% случаев (детерминистическая валидация ловит ошибки до AI-ревью)
- Task execution success rate ≥ 99% — задачи выполняются runner без ручного вмешательства; это прямой индикатор качества спецификации задач
- В interleaved mode задачи волны N+1 учитывают реальный код волны N — нет "устаревших" задач, ссылающихся на несуществующие интерфейсы
- Прозрачность: в любой момент понятно что происходит (какая фаза, сколько стоит, сколько осталось), после завершения — полный отчёт в JSONL
- Cold start (новый проект, первый запуск) ≤ 25 минут для PRD с ≤ 10 эпиков

### Technical Success

- **Архитектура**: строго top-down dependency direction, без циклов; новый пакет knowledge/ — leaf; plan/ не импортирует runner/; интеграция через RunnerFunc interface в cmd/ralph/
- **Надёжность**: crash recovery через EpicState + git tag checkpoints; wave failure = retry/skip/abort (не rollback); post-patch re-validation с fallback на перегенерацию; max 1 AI review cycle — гарантированная терминация
- **Graceful degradation**: ни одна ошибка внешней системы (Claude API, git, disk) не приводит к panic или потере уже сгенерированных данных; каждый внешний dependency имеет описанный failure mode
- **Zero-config first**: все новые config поля (PlanValidationEnabled, PlanReasoningGenerate/Review, PlanInterleaved, PlanContextBudget и др.) имеют sensible defaults; ralph plan работает без единого config изменения
- **Backward compatibility**: ralph plan v3 корректно работает с существующими plan artifacts от v1/v2, или explicit breaking change с документированной миграцией
- **Детерминистическая валидация**: 9 проверок epic-plan + 6 проверок tasks, все покрыты unit-тестами; ValidateEpicPlan и ValidateTasksPlan дают идентичный результат при повторном вызове с тем же input — никаких race conditions, random, time-dependent checks
- **Observability**: трёхуровневые метрики (Run/Phase/Trend); prompt hash в каждом PhaseResult; token breakdown по фазам; структурные метрики плана (CPL, Fanout, Dependency Density, Wave Gini, Interface Consistency); JSONL экспорт по OTel GenAI naming; JSONL output проходит JSON schema validation; каждый PhaseResult содержит все обязательные поля; RunMetrics корректно агрегирует PhaseResults
- **Тесты**: покрытие >80% для plan/, config/; golden files для всех промптов; изменение промпта без обновления golden files = CI fail; interleaved mode имеет integration test с mock runner, покрывающий минимум 3 волны с code context injection
- **Prompt regression testing**: prompt hash tracking + golden file enforcement; изменение промпта = обязательное обновление golden + тестов
- **Промпты**: stack-agnostic с conditional examples; reasoning sandwich; контекст ~80-100 строк; один reference + один anti-example

### Measurable Outcomes

| Метрика | Baseline (v1) | Цель v3 | Метод измерения |
|---------|--------------|---------|-----------------|
| Время генерации (7 эпиков) | ~90 мин | ≤20 мин/волну | PhaseResult.ElapsedSeconds |
| Cold start (≤10 эпиков) | ~90 мин | ≤25 мин | RunMetrics.TotalElapsed |
| Task execution success rate | Не измеряется | ≥99% | runner task success / total tasks |
| AI-ревью итерации | 2-3 | Max 1 | PhaseResult.PatchApplied count |
| Принятие по таймауту | ~70% | <10% | RunMetrics.TimeoutAcceptRate |
| Стоимость за план | $2-5 | ≤$1/волну | RunMetrics.TotalCostUSD |
| Структурные ошибки до AI | 0% caught | >80% caught | ValidationErrors vs ReviewIssues |
| Post-patch fallback rate | N/A | <5% | RunMetrics.FallbackRate |
| Cache hit rate | N/A | >60% | CacheReadTokens / TotalInput |
| Prompt degradation | Не детектируется | Auto-warning | Review pass rate trend (20-run) |
| Plan structural quality | Не измеряется | Baselined after 10 runs | PlanQualityScore (CPL, Density, Gini) |
| Knowledge Bridge effect | N/A | wave N+1 success ≥ wave N | A/B через config flag |
| Детерминизм валидации | N/A | 100% reproducible | Repeated calls = identical result |
| Test coverage (plan/) | ~60% | >80% | go test -cover |

## Product Scope

### MVP — Ralph Planner v3.0 (полный scope)

**Детерминистическая валидация:**
- ValidateEpicPlan() — 9 проверок
- ValidateTasksPlan() — 6 проверок
- PlanMaxRetries = 1, интеграция в flow

**Патч вместо перегенерации:**
- Patch промпты с ослабленным fix-контрактом
- Post-patch re-validation с fallback
- Spec anchoring (ревью против PRD)

**Reasoning & Prompts:**
- Reasoning sandwich (xhigh/high, configurable)
- Промежуточная гранулярность задач
- Минимизация промптов (~80-100 строк, conditional examples)
- Архитектурные инструкции (forward-only layers)

**Interleaved Execution:**
- Plan wave → execute → plan next wave с code context
- CodeContext extraction (text-based, AST-enrichment для Go)
- Knowledge Bridge (knowledge/ leaf package)
- Wave failure handling (retry/skip/abort + git tag checkpoints)
- Epic-plan frozen на весь run

**Исчерпывающая Observability:**
- PhaseResult + RunMetrics с JSONL экспортом
- Prompt hash tracking + golden file enforcement
- Структурные метрики плана (CPL, Fanout, Density, Gini, Interface Consistency)
- Token breakdown по фазам + cache hit rate
- PlanQualityScore (weighted composite, baselined after 10 runs)
- Token anomaly detection + review pass rate trend
- Wave-level progress events
- Knowledge Bridge A/B measurement
- --metrics-output CLI flag

**Инфраструктура:**
- Graceful degradation для всех внешних dependencies
- Zero-config defaults
- Backward compat с v1/v2 artifacts или explicit migration

### Vision (v4.0+)

- Cross-model review
- LLM-as-judge для plan quality
- Prometheus metrics endpoint
- Auto-prompt optimization (50+ runs)
- Full AST downstream context для всех стеков
- Кросс-запусковая аналитика с dashboard

## User Journeys

### Journey 1: Разработчик с BMad-проектом (batch mode)

Алексей запускает `ralph plan` в проекте с полным набором BMad-документов (PRD, архитектура, дизайн). Ralph автоматически находит документы в `docs/`, определяет стек по `go.mod`, запускает двухфазное планирование. Фаза 1 генерирует epic-plan с DAG зависимостей — детерминистическая валидация ловит цикл между эпиками 3 и 5 за 0 токенов. Ralph автоматически перегенерирует epic-plan, второй раз проходит валидацию. Фаза 2 параллельно генерирует задачи для каждого эпика (до 3 сессий одновременно). AI-ревью находит 2 MEDIUM issues — Ralph патчит их инкрементально, post-patch валидация проходит. Результат: 7 эпиков, 43 задачи за 18 минут, $0.72. Алексей видит финальный отчёт с метриками в терминале и JSONL-файл для дальнейшего анализа.

### Journey 2: Разработчик с одним документом (single-doc mode)

Марина быстро прототипирует — у неё только `requirements.md`. Запускает `ralph plan --input requirements.md:requirements`. Ralph работает в однофазном режиме, генерирует плоский список задач без DAG. Детерминистическая валидация проверяет 6 критериев задач (атомарность, source references, SETUP/GATE порядок). Всё чисто с первого раза, AI-ревью подтверждает — `OK`. 12 задач за 4 минуты, $0.18. Марина запускает `ralph run` и задачи выполняются одна за другой.

### Journey 3: Interleaved mode — планирование с контекстом реального кода

Дмитрий работает над проектом с 9 эпиками. Запускает `ralph plan --interleaved`. Ralph генерирует epic-plan (фаза 1), замораживает его. Планирует волну 1 (эпики без зависимостей: 1, 2, 4) → передаёт задачи runner → runner выполняет. После выполнения Ralph извлекает CodeContext (созданные файлы, экспортированные символы, ~2000 токенов) и знания из Knowledge Bridge. Планирует волну 2 (эпики 3, 5, 6) — задачи ссылаются на реальные интерфейсы из кода волны 1, а не на предположения. Волна 3: эпик 7 падает при выполнении → Ralph предлагает retry/skip/abort → Дмитрий выбирает skip → оставшиеся эпики планируются и выполняются. Итог: 8 из 9 эпиков за 3 волны, git tag checkpoint после каждой волны.

### Journey 4: Анализ метрик после запуска

Катерина — тимлид, мониторит качество планирования по 10 проектам. После каждого `ralph plan` она смотрит `--metrics-output metrics.jsonl`. Видит: cache hit rate упал с 65% до 38% после обновления промпта → промпт стал длиннее, cache invalidation. Review pass rate trend за 20 запусков показывает деградацию — 90% → 72%. Prompt hash изменился 3 запуска назад — ага, это после обновления epic-plan.md. Структурные метрики: Wave Balance Gini = 0.41 (дисбаланс — волна 1 перегружена). PlanQualityScore даёт composite = 0.73. Катерина откатывает промпт, следующий запуск показывает восстановление метрик.

### Journey 5: CI pipeline (headless mode)

CI/CD запускает `ralph plan --no-interactive --metrics-output /tmp/metrics.jsonl` на каждый PR с изменениями в PRD или архитектуре. Без интерактивных gate-промптов: при провале AI-ревью — автоматический skip (не блокирует пайплайн). При ошибке Claude API — graceful degradation, план не генерируется, exit code 2. Метрики уходят в артефакты CI. Если validation catch rate < 50% или cost > $2 — CI помечает PR как warning. Разработчик видит в PR-комментарии: "Plan generated: 5 epics, 28 tasks, $0.54, quality score 0.81".

## CLI-Specific Requirements

### Структура команд

```
ralph plan [flags]
  --input FILE:ROLE          входной документ (можно несколько)
  --output PATH              путь вывода (default: docs/sprint-tasks.md)
  --stack STACK               стек для промптов (go, typescript, python, java, rust)
  --interleaved              волновой режим plan→execute→plan
  --no-interactive           headless для CI (auto-skip при ошибках)
  --metrics-output PATH      JSONL-файл с метриками
  --merge                    слияние с существующим планом
```

### Форматы вывода

| Канал | Формат | Назначение |
|-------|--------|------------|
| stdout | Цветной текст (fatih/color) | Прогресс, статус фаз, финальный отчёт |
| Файл плана | Markdown | sprint-tasks.md / per-epic файлы |
| Метрики | JSONL (OTel GenAI naming) | Машиночитаемый анализ, CI артефакты |
| Лог | Текст (append-only) | Дебаг, аудит |

### Конфигурация

Каскад (приоритет сверху вниз):
1. CLI flags (`--interleaved`, `--stack go`)
2. `.ralph.yaml` поля (`plan_interleaved: true`, `plan_stack: go`)
3. Sensible defaults (все новые поля работают без конфигурации)

Новые config-поля v3: `plan_validation_enabled`, `plan_reasoning_generate`, `plan_reasoning_review`, `plan_interleaved`, `plan_context_budget`, `plan_stack`, `plan_metrics_output`

### Scripting & CI Support

- Exit codes: 0 (успех), 1 (частичный успех — некоторые эпики skipped), 2 (ошибка), 3 (прерван пользователем)
- `--no-interactive`: все gate-промпты auto-skip, никогда не блокирует пайплайн
- `--metrics-output`: детерминистический JSONL, пригоден для `jq` обработки и CI assertions
- stderr не используется (архитектурное решение проекта)

## Стратегия рисков

### Технические риски

| Риск | Вероятность | Влияние | Митигация |
|------|-------------|---------|-----------|
| Interleaved mode: CodeContext extraction неточная | Средняя | Высокое | Text-based fallback всегда работает; AST-enrichment опциональный; context budget ограничивает шум |
| Детерминистическая валидация: ложные срабатывания | Низкая | Среднее | Каждая проверка настраиваемая через config; fallback на AI-ревью |
| Инкрементальный патч: AI не следует fix-контракту | Средняя | Среднее | Post-patch re-validation + fallback на полную перегенерацию |
| Knowledge Bridge: слишком большой контекст | Низкая | Среднее | context_budget жёстко ограничен (~2000 токенов); quality gates фильтруют |
| Claude API latency/downtime | Средняя | Высокое | Graceful degradation; EpicState crash recovery; git tag checkpoints |
| Обратная совместимость артефактов v1/v2 | Средняя | Высокое | Новый валидатор skip-ает legacy файлы без epic-plan YAML; explicit migration path документируется; `plan_validation_enabled: false` как escape hatch |
| Implicit coupling knowledge/ ↔ runner/ | Низкая | Высокое | `knowledge/` принимает пути как параметры, никогда не знает про runner; интеграция через `cmd/ralph/` |
| Prompt hash baseline reset без порога | Средняя | Низкое | Если review pass rate не падает за 5 запусков после hash change — автоматический baseline reset |
| Interleaved: partial wave execution corrupts state | Средняя | Высокое | Git tag checkpoint ДО начала wave execution; EpicState записывает partial progress; состояние восстановимо |
| Mock/prod divergence в interleaved tests | Высокая | Среднее | Минимум 1 end-to-end test с реальным runner на простом проекте (CI canary) |

### Ресурсные риски

- **Минимальная команда**: 1 разработчик (автор проекта)
- **Контингенция при нехватке ресурсов**: эпики независимы, можно релизить по подсистемам (валидация → патч → interleaved → observability)
- **Порядок сокращения scope**: observability trend-метрики → Knowledge Bridge A/B → AST-enrichment → interleaved mode. Ядро (валидация + патч + reasoning) несокращаемо

### Рыночные риски

| Риск | Вероятность | Влияние | Митигация |
|------|-------------|---------|-----------|
| Метрики не валидированы на внешних проектах/стеках | Высокая | Высокое | Бета-тест на 3+ проектах разных стеков перед финальным baseline; stack-specific golden prompts |
| PRD style sensitivity — промпты калиброваны под один стиль | Средняя | Среднее | Тестовый набор из 5 PRD разного стиля (verbose, terse, mixed language) |
| Scale variance — нелинейный рост стоимости при 20+ эпиках | Средняя | Среднее | Мониторинг cost per epic; wave-level budget caps; автоматический warning при cost > $2/волну |
| Единственный пользователь → confirmation bias | Высокая | Среднее | 10 внутренних запусков для baseline → открытый релиз → корректировка метрик по внешнему feedback |

## Functional Requirements

### Генерация плана

- **FR1**: Разработчик может сгенерировать sprint plan из одного документа requirements (однофазный режим)
- **FR2**: Разработчик может сгенерировать epic-plan + per-epic tasks из набора документов (двухфазный режим)
- **FR3**: Система автоматически определяет режим планирования (одно/двухфазный) по количеству FR во входных документах
- **FR4**: Разработчик может указать входные документы через CLI (`--input FILE:ROLE`, несколько раз)
- **FR5**: Система автоматически обнаруживает BMad-документы в `docs/` при отсутствии явных `--input`
- **FR6**: Разработчик может слить новый план с существующим (`--merge`), сохраняя выполненные задачи
- **FR7**: Система параллельно генерирует задачи для независимых эпиков (до MaxConcurrency сессий одновременно)

### Детерминистическая валидация

- **FR8**: Система валидирует epic-plan по 9 структурным проверкам (YAML, DAG циклы, ID уникальность, cross-epic interfaces, shared_files overlap и др.) без AI
- **FR9**: Система валидирует tasks-plan по 6 структурным проверкам (атомарность, source refs, SETUP/GATE порядок и др.) без AI
- **FR10**: При провале валидации система автоматически перегенерирует план (до PlanMaxRetries попыток)
- **FR11**: Разработчик может отключить детерминистическую валидацию через конфигурацию
- **FR12**: Система валидирует cross-epic dependency consistency — задачи, ссылающиеся на output другого эпика, имеют корректные interface contracts

### AI-ревью и инкрементальный патч

- **FR13**: Система проводит AI-ревью плана против исходных документов (spec anchoring), НЕ против прошлых замечаний
- **FR14**: При обнаружении issues система генерирует инкрементальный патч конкретных проблем вместо полной перегенерации
- **FR15**: После применения патча система повторно запускает детерминистическую валидацию
- **FR16**: При неудаче патча система автоматически откатывается к полной перегенерации (fallback)
- **FR17**: Максимум 1 цикл AI-ревью на один план — гарантированная терминация

### Reasoning и промпты

- **FR18**: Система использует настраиваемые уровни reasoning (xhigh/high) для разных фаз планирования
- **FR19**: Система автоматически определяет технологический стек проекта по маркерным файлам и адаптирует примеры в промптах
- **FR20**: Разработчик может явно указать стек через `--stack` flag или config

### Interleaved Execution (волновой режим)

- **FR21**: Разработчик может запустить волновой режим (`--interleaved`): план волны → выполнение → план следующей волны
- **FR22**: Система замораживает epic-plan на весь run и планирует задачи волнами по DAG-зависимостям
- **FR23**: После выполнения волны система извлекает CodeContext (созданные/изменённые файлы, экспортированные символы) для информирования следующей волны
- **FR24**: Система ограничивает CodeContext заданным бюджетом токенов (configurable, default ~2000) с приоритизацией экспортированных символов
- **FR25**: Knowledge Bridge инжектирует накопленные знания runner (LEARNINGS.md, ralph-*.md) в промпт задач следующей волны
- **FR26**: При провале волны разработчик может выбрать retry/skip/abort
- **FR27**: Система создаёт восстановительную точку перед началом каждой волны (механизм определяется архитектурой)

### Observability и метрики

- **FR28**: Система записывает PhaseResult для каждой фазы (токены input/output/cache, стоимость, время, ошибки валидации, review issues)
- **FR29**: Система предоставляет breakdown стоимости по фазам (generate/review/patch) в каждом PhaseResult
- **FR30**: Система вычисляет структурные метрики плана (Critical Path Length, Fanout Ratio, Dependency Density, Wave Balance Gini, Interface Consistency)
- **FR31**: Система экспортирует метрики в JSONL по OTel GenAI naming conventions
- **FR32**: Разработчик может указать путь для JSONL через `--metrics-output`
- **FR33**: Система отслеживает prompt hash для detection деградации промптов; при несовпадении hash с предыдущим запуском — логирует warning "prompt changed"
- **FR34**: Система вычисляет PlanQualityScore как взвешенную сумму структурных метрик с фиксированными весами (документированными в коде)
- **FR35**: Система вычисляет скользящее среднее review pass rate и token consumption; при отклонении >2σ от среднего — выводит предупреждение об аномалии
- **FR36**: Система выводит wave-level progress events (прогресс волн в реальном времени)
- **FR37**: Система выводит финальный отчёт в stdout после завершения: количество эпиков/задач, общая стоимость, время, quality score

### Конфигурация и CLI

- **FR38**: Все новые config-поля имеют sensible defaults — `ralph plan` работает без единого config изменения
- **FR39**: CLI flags переопределяют значения из config-файла
- **FR40**: Разработчик может запустить планировщик в headless режиме (`--no-interactive`) для CI pipeline
- **FR41**: Система возвращает различимые exit codes: 0 (успех), 1 (частичный — некоторые эпики skipped), 2 (ошибка), 3 (прерван пользователем)

### Надёжность и восстановление

- **FR42**: Система восстанавливает состояние после crash через EpicState persistence + восстановительные точки
- **FR43**: Ни одна ошибка внешней системы (Claude API, git, disk) не приводит к потере уже сгенерированных данных
- **FR44**: Система детектирует формат артефактов (v1/v2/v3) и при обнаружении legacy формата пропускает структурную валидацию с предупреждением, сохраняя возможность AI-ревью
- **FR45**: Knowledge Bridge A/B measurement — разработчик может включить/отключить bridge через config для сравнения эффективности

## Non-Functional Requirements

### Performance

- **NFR1**: Cold start (≤10 эпиков, первый запуск) завершается за ≤25 минут
- **NFR2**: Одна волна interleaved mode завершается за ≤20 минут
- **NFR3**: Детерминистическая валидация (ValidateEpicPlan + ValidateTasksPlan) завершается за <1 секунду на плане с 15 эпиками
- **NFR4**: Стоимость одного полного run ≤$1 за волну (при текущих ценах Claude API)
- **NFR5**: Cache hit rate >60% при повторных запусках с теми же входными документами

### Reliability

- **NFR6**: При crash процесса ralph все уже сгенерированные артефакты (epic-plan, per-epic tasks) сохранены на диске и восстановимы
- **NFR7**: При недоступности Claude API — graceful exit с сохранением partial results, не panic
- **NFR8**: При ошибке git operation — продолжение работы без checkpoint, warning в лог
- **NFR9**: При ошибке записи на диск — немедленный exit с описательным сообщением, не silent corruption
- **NFR10**: Детерминистическая валидация даёт идентичный результат при повторном вызове с тем же input — 100% reproducible

### Testability

- **NFR11**: Покрытие тестами >80% для пакетов plan/ и config/
- **NFR12**: Все промпты покрыты golden file тестами; изменение промпта без обновления golden = CI fail
- **NFR13**: Interleaved mode имеет integration test с mock runner, покрывающий минимум 3 волны с code context injection
- **NFR14**: JSONL output проходит JSON schema validation в тестах
- **NFR15**: Каждый PhaseResult содержит все обязательные поля — проверяется unit-тестом
- **NFR16**: Детерминизм валидации подтверждается property-based тестом: 100 вызовов ValidateEpicPlan с идентичным input → 100 идентичных результатов
- **NFR17**: Golden file тесты покрывают минимум 2 варианта каждого conditional block (с и без StackHints, с и без MultiFile, с и без Merge)
- **NFR18**: Mock runner в integration тестах interleaved mode эмулирует все 3 исхода волны: success, partial failure, full failure — каждый покрыт отдельным тест-кейсом

### Maintainability

- **NFR19**: Строго top-down dependency direction; циклические зависимости между пакетами запрещены (проверяется CI)
- **NFR20**: Новый пакет knowledge/ — leaf (не импортирует plan/, runner/, cmd/)
- **NFR21**: plan/ не импортирует runner/ — интеграция только через interfaces в cmd/ralph/
- **NFR22**: Не более 3 direct dependencies в go.mod; новые зависимости требуют обоснования
- **NFR23**: Config struct передаётся by pointer и не содержит мутирующих методов (setter-ов); единственная точка записи — `config.Load()` при инициализации

### Integration

- **NFR24**: Claude CLI вызывается через `exec.CommandContext(ctx)` — всегда с context для cancellation
- **NFR25**: Git operations через `GitClient` interface — prod implementation + mock для тестов
- **NFR26**: Входные документы (PRD, архитектура и т.д.) читает только `cmd/ralph/plan.go`; CodeContext extraction для interleaved mode получает данные через переданные параметры или отдельный интерфейс, не через прямое чтение в plan/
- **NFR27**: Запись plan-артефактов (sprint-tasks.md, per-epic файлы) только через `writeAtomic()` в `plan/plan.go`; EpicState persistence имеет собственный `SaveState()` с аналогичными гарантиями

### Security

- **NFR28**: User-controlled content (PRD, архитектура) вставляется через `strings.Replace` после `template.Execute` — защита от template injection
- **NFR29**: Никакие пользовательские данные не передаются в `text/template` напрямую

### Обратная совместимость

- **NFR30**: `ralph plan v3` корректно обрабатывает артефакты, созданные v1/v2 — парсинг не падает, валидация skip с warning; ни один существующий workflow не ломается при обновлении ralph

### Observability self-consistency

- **NFR31**: RunMetrics корректно агрегирует все PhaseResults: TotalCostUSD = Σ PhaseResult.CostUSD, CacheHitRate = Σ CacheReadTokens / Σ TotalInputTokens — математическая consistency проверяется unit-тестом

