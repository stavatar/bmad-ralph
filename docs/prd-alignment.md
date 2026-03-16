---
stepsCompleted: [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11]
inputDocuments:
  - docs/final-architecture-analysis-2026-03.md (ТОЛЬКО Часть II: Как устроен bmad-ralph)
  - docs/prd.md
  - docs/project-context.md
workflowType: 'prd'
lastStep: 11
project_name: 'bmad-ralph'
user_name: 'Степан'
date: '2026-03-11'
---

# Product Requirements Document — bmad-ralph Alignment

**Author:** Степан
**Date:** 2026-03-11

---

## Executive Summary

PRD-alignment фиксирует требования для приведения кодовой базы bmad-ralph в 100% соответствие с архитектурным описанием из «Часть II: Как устроен bmad-ralph» (final-architecture-analysis-2026-03.md).

Документ является неизменяемым источником истины. Все расхождения устраняются через доработку кода.

Анализ выявил 10 противоречий, из которых 7 требуют реализации, 1 снято (нет противоречия), 2 отложены (Growth):

**MVP (7 пунктов):**

1. **Двухфазный планировщик с DAG** — описан как существующий, не реализован
2. **`ralph run --epics`** — волновое выполнение задач описано, не реализовано
3. **`plan/pool.go`** — worker pool упомянут, файл не существует
4. **Режим `auto` с порогом 50 FR** — описан, реально переключается по кол-ву файлов
6. **`bridge/` в CLAUDE.md** — корректно в документе, но CLAUDE.md устарел
9. **Kahn's algorithm** — топосорт описан (~30 строк Go), не реализован
10. **`epic_plan.md` с YAML frontmatter** — формат описан, не реализован

**Снято:** #5 (роли PO/Architect/Dev) — текущие роли документов корректно отражают BMad-методологию.

**Growth:** #7 (WorktreeManager), #8 (ParallelExecutor) — требуют параллельного выполнения.

### What Makes This Special

Alignment PRD — каждый FR привязан к конкретным строкам документа. Отчёт неизменяем, код подстраивается.

## Project Classification

**Technical Type:** cli_tool
**Domain:** general (developer tooling)
**Complexity:** medium (новые пакеты, plan-time параллелизм, DAG)

## Success Criteria

### User Success

- `ralph plan` в режиме `auto` с >50 FR автоматически переключается на двухфазный режим
- Phase 1 генерирует `epic_plan.md` с YAML frontmatter (DAG зависимостей, shared files)
- Phase 2 запускает параллельные Claude-сессии per-epic через worker pool, каждая генерирует `sprint-tasks-epic-N.md`
- `ralph run --epics` выполняет задачи последовательно в волновом порядке (волна 1 → волна 2 → ...)
- Каждый эпик подаёт в runner только свои задачи (минимальный контекст для Claude)

### Technical Success

| # | Противоречие | Критерий закрытия |
|---|-------------|-------------------|
| 1 | Двухфазный планировщик | `plan/` генерирует `epic_plan.md` → параллельные plan-сессии per-epic |
| 2 | `ralph run --epics` | CLI флаг, задачи в волновом порядке (sequential) |
| 3 | `plan/pool.go` | Worker pool на `sync.WaitGroup` + channels |
| 4 | `auto` порог 50 FR | Regex scan входных документов, >50 → двухфазный |
| 6 | `bridge/` в CLAUDE.md | CLAUDE.md обновлён |
| 9 | Kahn's algorithm | Топосорт ~30 строк Go, тесты на DAG |
| 10 | `epic_plan.md` формат | YAML frontmatter парсится, DAG извлекается |
| NEW-2 | Crash recovery | `epic-state.json` для recovery при `--epics` |

- 0 новых зависимостей
- Существующие тесты не ломаются
- Новые exported функции покрыты unit-тестами

### Measurable Outcomes

- `go test ./...` — green
- `make build` — собирается
- Тест: Kahn's — пустой граф, линейный, diamond, цикл, изолированные узлы
- Тест: FR counter — regex scan, >50 триггерит двухфазный
- Тест: worker pool — 3 эпика, mock Claude, все результаты собраны
- Тест: `ralph run --epics` — волновой порядок с mock Claude
- Тест: crash recovery — epic-state.json корректно восстанавливает прогресс

## Product Scope

### MVP

1. Двухфазный планировщик (plan/)
2. `epic_plan.md` формат с YAML DAG
3. Kahn's algorithm для топосорта
4. Worker pool (`plan/pool.go`)
5. `ralph run --epics` — sequential в волновом порядке
6. Per-epic файлы: `sprint-tasks-epic-N.md`, подача в runner через sprint-tasks.md
7. Порог 50 FR в режиме `auto`
8. `epic-state.json` для crash recovery
9. Safety net: очистка review-findings.md при переключении эпика
10. Обновление CLAUDE.md (удаление bridge/)

### Growth (Post-MVP)

- WorktreeManager + ParallelExecutor (параллельное выполнение задач)
- Git worktree isolation
- Thread-safe MetricsCollector

## User Journeys

### Journey 1: Крупный проект — двухфазный plan

Степан получил PRD на 80 функциональных требований. Запускает `ralph plan docs/prd.md docs/architecture.md`. Режим `auto` сканирует входные документы, находит 80 FR (>50 порог) и автоматически переключается на двухфазный режим.

Phase 1: Claude генерирует `epic_plan.md` — YAML frontmatter с 6 эпиками, DAG зависимостей (`epic-2` зависит от `epic-1`, `epic-3` и `epic-4` независимы). Kahn's algorithm раскладывает в волны: [epic-1], [epic-2, epic-3, epic-4], [epic-5, epic-6].

Phase 2: worker pool запускает 3 параллельные Claude-сессии для эпиков волны 2. Каждая генерирует свой `sprint-tasks-epic-N.md`. Результаты собираются. Review-сессия проверяет качество. Готово за 5 минут вместо 15.

### Journey 2: Небольшой проект — однофазный plan

Степан пишет требования на 15 FR в одном файле. `ralph plan requirements.md` — режим `auto` считает FR, находит 15 (<50). Однофазный режим: одна Claude-сессия генерирует sprint-tasks.md напрямую. Поведение идентично текущему — без epic_plan.md, без worker pool. Обратная совместимость 100%.

### Journey 3: Волновое выполнение — run --epics

Степан запускает `ralph run --epics`. Runner читает `epic_plan.md`, строит волновой порядок (Kahn's). Волна 1: epic-1. Runner записывает содержимое `sprint-tasks-epic-1.md` в `sprint-tasks.md` и запускает стандартный execute loop. Все задачи epic-1 выполняются последовательно — execute → review → gate — как обычно.

Epic-1 завершён (все задачи `[x]`). Runner копирует sprint-tasks.md обратно в `sprint-tasks-epic-1.md`, обновляет `epic-state.json`. Берёт волну 2: epic-2, epic-3, epic-4 (последовательно внутри волны). Записывает `sprint-tasks-epic-2.md` → sprint-tasks.md, выполняет, копирует обратно. И так далее.

Sprint-tasks.md всегда содержит только задачи текущего эпика — минимальный контекст для Claude. LEARNINGS.md глобальный — знания копятся через все эпики.

При crash/перезапуске: runner читает `epic-state.json`, определяет текущий эпик, восстанавливает sprint-tasks.md из per-epic файла, продолжает. Завершённые эпики (все `[x]`) пропускаются.

Если epic_plan.md не найден — `ralph run --epics` выдаёт ошибку: "Run `ralph plan` first to generate epic_plan.md".

### Journey Requirements Summary

| Journey | Требуемые capabilities |
|---------|----------------------|
| #1 Крупный plan | FR counter, двухфазный режим, epic_plan.md генерация, DAG парсинг, Kahn's, worker pool, per-epic файлы |
| #2 Малый plan | FR counter, порог 50, fallback на однофазный |
| #3 Run --epics | epic_plan.md парсинг, Kahn's для порядка, CLI флаг, sprint-tasks.md swap, epic-state.json, review-findings cleanup |

### Архитектурный review (Winston)

Подход оценён как **GREEN** с условиями:

- **Runner core не меняется** — orchestrator вызывает `runner.Run()` per-epic
- `epic-state.json` обязателен для надёжного crash recovery
- Очистка review-findings.md при переключении — safety net для edge case (skip последней задачи)
- Worker pool: errgroup-подобная логика на stdlib (WaitGroup + Once + context.WithCancel), семафор concurrency=3
- `session.Execute` stateless/thread-safe — параллельные plan-сессии безопасны
- Metrics: per-epic RunID, post-hoc агрегация

## CLI-Specific Requirements

### Новые команды и флаги

| Элемент | Описание |
|---------|----------|
| `ralph plan` (расширение) | Двухфазный режим при >50 FR. Новый выходной файл `epic_plan.md` |
| `ralph run --epics` | Новый флаг. Волновое выполнение эпиков. Ошибка (`ExitInputError`) если `epic_plan.md` отсутствует |

### Конфигурация

- `plan_mode`: `"bmad"` / `"single"` / `"auto"` — без изменений
- FR threshold (50) и max concurrency (3) — exported константы в `plan/`, не конфиг-параметры. Конфигурируемость не требуется для MVP
- Валидация: не нужна (константы, не user input)

### Выходные форматы (новые файлы)

| Файл | Формат | Описание |
|------|--------|----------|
| `epic_plan.md` | YAML frontmatter + markdown | Генерируется Phase 1. DAG зависимостей, список эпиков |
| `sprint-tasks-{epic-id}.md` | Markdown (как sprint-tasks.md) | Per-epic task файлы. `epic-id` берётся из YAML в `epic_plan.md` |
| `epic-state.json` | JSON (internal, unstable) | Crash recovery state. Внутренний формат, не stable API |
| `sprint-tasks.md` | Без изменений | Swap-target: содержимое текущего эпика копируется сюда при выполнении |

### Совместимость флагов

- `--epics` + `--non-interactive` = auto-approve all gates (стандартное поведение `--non-interactive`)
- `--epics` без `epic_plan.md` → `ExitInputError` с сообщением «Run `ralph plan` first»
- Без `--epics` → поведение полностью идентично текущему (обратная совместимость 100%)

### Atomic writes

- `epic-state.json` записывается через `writeAtomic` (temp file + rename) — защита от partial write при crash
- Паттерн уже реализован в `plan/plan.go`, переиспользуется

### Тестирование CLI-элементов

- Flag wiring: `--epics` → struct field mapping + DefValue assertion (`cmd/ralph/`)
- `epic-state.json`: write/read round-trip, corrupted JSON recovery, writeAtomic pattern
- Интеграционный тест `--epics`: 2 эпика с 1 задачей каждый, mock Claude через `config.ClaudeCommand`, проверка wave ordering + sprint-tasks.md swap

## Functional Requirements

### Определение режима планирования

- **FR1:** Система может сканировать входные документы и подсчитывать функциональные требования (regex `(?mi)^[\s-*]*FR[-.]?\d+`)
- **FR2:** Система в режиме `auto` автоматически переключается на двухфазный режим при >50 обнаруженных FR
- **FR3:** Система в режиме `auto` при ≤50 FR использует однофазный режим: `epic_plan.md` не генерируется, worker pool не запускается, `sprint-tasks.md` создаётся напрямую одной Claude-сессией
- **FR4:** Режимы `bmad` и `single` продолжают работать без изменений

### Двухфазное планирование

- **FR5:** Система в двухфазном режиме выполняет Phase 1 — генерацию `epic_plan.md` через одну Claude-сессию
- **FR6:** Система генерирует Phase 1 prompt с инструкциями по формату `epic_plan.md` (YAML frontmatter, DAG, список эпиков)
- **FR7:** Система в двухфазном режиме выполняет Phase 2 — параллельную генерацию per-epic task файлов через worker pool
- **FR8:** Система генерирует Phase 2 per-epic prompt с контекстом конкретного эпика (описание, зависимости, shared files)
- **FR9:** Каждая Phase 2 сессия генерирует отдельный файл `sprint-tasks-{epic-id}.md`
- **FR10:** Система проводит одну review-сессию для проверки качества всех результатов Phase 2 (все per-epic файлы подаются на вход)

### Формат epic_plan.md

- **FR11:** `epic_plan.md` содержит YAML frontmatter с перечнем эпиков и DAG зависимостей между ними
- **FR12:** `epic_plan.md` содержит информацию о shared files между эпиками (informational — для включения в per-epic prompts, не для runtime conflict detection)
- **FR13:** Система может парсить YAML frontmatter из `epic_plan.md` и извлекать DAG

### Топологическая сортировка (DAG)

- **FR14:** Система может выполнять топологическую сортировку (Kahn's algorithm) на DAG эпиков
- **FR15:** Результат топосорта — упорядоченные волны эпиков (wave 1, wave 2, ...)
- **FR16:** Система обнаруживает циклы в DAG и сообщает об ошибке
- **FR17:** Эпики без зависимостей группируются в одну волну

### Worker Pool

- **FR18:** Worker pool запускает до 3 параллельных Claude-сессий (exported константа `MaxConcurrency`)
- **FR19:** Worker pool собирает результаты всех сессий и агрегирует ошибки
- **FR20:** Worker pool поддерживает отмену через context (cancel при первой критической ошибке)

### Волновое выполнение эпиков

- **FR21:** Пользователь может запустить `ralph run --epics` для выполнения задач в волновом порядке
- **FR22:** Флаг `--epics` отображается в `ralph run --help` с описанием
- **FR23:** При запуске `--epics` система читает `epic_plan.md` и строит волновой порядок через Kahn's
- **FR24:** Система выполняет эпики последовательно внутри каждой волны (волна 1 → волна 2 → ...)
- **FR25:** Перед выполнением эпика система копирует `sprint-tasks-{epic-id}.md` в `sprint-tasks.md`
- **FR26:** После завершения эпика система копирует `sprint-tasks.md` (с обновлённым статусом задач `[x]`) обратно в `sprint-tasks-{epic-id}.md`
- **FR27:** Runner core (`runner.Run()`) вызывается per-epic без модификации
- **FR28:** `--epics` без `epic_plan.md` завершается с `ExitInputError` и сообщением
- **FR29:** Завершённые эпики (все задачи `[x]`) пропускаются при повторном запуске
- **FR30:** `--epics` совместим с `--non-interactive` (auto-approve all gates)
- **FR31:** Метрики собираются per-epic через существующий metrics collector (каждый `runner.Run()` генерирует свой RunID)

### Crash Recovery

- **FR32:** Система записывает `epic-state.json` после завершения каждого эпика через `writeAtomic`
- **FR33:** При перезапуске `ralph run --epics` система читает `epic-state.json` и продолжает с текущего эпика
- **FR34:** Система восстанавливает `sprint-tasks.md` из per-epic файла при recovery
- **FR35:** При corrupted/отсутствующем `epic-state.json` система сканирует per-epic файлы на `[x]`/`[ ]` и определяет первый незавершённый эпик (graceful fallback)

### Safety Net и Housekeeping

- **FR36:** При переключении на следующий эпик система очищает `review-findings.md` (safety net для edge case emergency gate skip)
- **FR37:** CLAUDE.md обновлён — удалена ссылка на `bridge/` из dependency tree

## Non-Functional Requirements

### Обратная совместимость

- **NFR1:** `ralph plan` в режимах `single` и `bmad` работает идентично текущему поведению. `ralph plan` в режиме `auto` при ≤50 FR работает идентично текущему. `ralph run` без флага `--epics` работает идентично текущему
- **NFR2:** Существующие тесты (`go test ./...`) проходят без изменений
- **NFR3:** Существующий формат `ralph.yaml` конфигурации не требует миграции

### Зависимости и сборка

- **NFR4:** 0 новых внешних зависимостей — только Go stdlib
- **NFR5:** `make build` собирается без ошибок
- **NFR6:** CGO_ENABLED=0 — static linking сохраняется (текущее поведение)

### Тестируемость

- **NFR7:** Новые exported функции покрыты unit-тестами
- **NFR8:** Coverage для пакетов `runner/`, `config/`, `plan/` — >80%
- **NFR9:** Все новые компоненты тестируются через mock Claude (self-reexec pattern)
- **NFR10:** `go test -race ./...` проходит чисто (race detector gate для всех пакетов)

### Надёжность

- **NFR11:** `epic-state.json` записывается атомарно (writeAtomic) — защита от partial write
- **NFR12:** Corrupted state файлы не блокируют работу — система логирует warning в stderr и выполняет fallback (scan per-epic файлов)
- **NFR13:** Worker pool cancel-safe — отмена контекста корректно завершает все горутины

### Горутинная безопасность

- **NFR14:** Параллельные plan-сессии не разделяют mutable state. Каждая горутина получает свою копию конфигурации промпта
- **NFR15:** Результаты worker pool собираются через channel, не через shared slice

### Архитектурные ограничения

- **NFR16:** Dependency direction строго top-down: `cmd/ralph → runner, plan` / `plan → session, config` / `runner → session, gates, config`
- **NFR17:** `config` остаётся leaf package (без зависимостей)
- **NFR18:** Exit codes только в `cmd/ralph/` — пакеты возвращают errors
- **NFR19:** `config.Config` parsed once, passed by pointer, never mutated at runtime
