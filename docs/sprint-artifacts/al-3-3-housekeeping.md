# Story AL-3.3: Housekeeping

Status: ready-for-dev

## Story

As a разработчик,
I want чтобы документация проекта отражала текущую архитектуру,
so that CLAUDE.md и project-context.md не содержали устаревших ссылок на bridge/ и включали новые plan/ компоненты.

## Acceptance Criteria

**AC-1:** `CLAUDE.md` -- удалена ссылка на `bridge/` из dependency tree (FR37)

**AC-2:** `CLAUDE.md` -- dependency direction обновлён:
- `cmd/ralph -> runner, plan` (без bridge)
- `plan -> session, config`
- `runner -> session, gates, config`

**AC-3:** `docs/project-context.md` -- секция `plan/` обновлена:
- Добавлены новые файлы: `count.go`, `dag.go`, `epic.go`, `pool.go`, `state.go`
- Добавлены новые exported functions: `CountFRs`, `TopoSort`, `ParseEpicPlan`, `RunPool`, `LoadState`, `SaveState`, `ScanEpicProgress`
- Добавлены новые prompts: `epic-plan.md`, `epic-tasks.md`
- Constants: `MaxConcurrency`, `FRThreshold`

**AC-4:** `docs/project-context.md` -- anti-patterns обновлены (если применимо)

**AC-5:** Нет битых ссылок на `bridge/` в CLAUDE.md и project-context.md

## Tasks / Subtasks

- [ ] Task 1: Обновить CLAUDE.md (AC: 1, 2)
  - [ ] 1.1 Удалить `bridge/` из дерева зависимостей в секции "Architecture Rules"
  - [ ] 1.2 Обновить dependency direction:
    - `cmd/ralph -> runner, plan` (без bridge)
    - `plan -> session, config`
  - [ ] 1.3 Удалить или обновить любые упоминания `bridge/` как пакета
  - [ ] 1.4 Проверить: `grep -r "bridge" CLAUDE.md` -- 0 false positives (bridge как слово в англ. допустимо, удалить только package references)
- [ ] Task 2: Обновить docs/project-context.md (AC: 3, 4)
  - [ ] 2.1 Обновить dependency tree diagram: заменить `bridge` на `plan`
  - [ ] 2.2 Обновить Package Entry Points table: убрать `bridge.Run`, добавить `plan.Run`
  - [ ] 2.3 Добавить в секцию plan/ описание новых файлов:
    - `plan/count.go` -- `CountFRs(content []byte) int`
    - `plan/dag.go` -- `DAG`, `TopoSort(dag DAG) ([][]string, error)`
    - `plan/epic.go` -- `ParseEpicPlan(content []byte) (*EpicPlan, DAG, error)`
    - `plan/pool.go` -- `RunPool(ctx, tasks, fn, maxWorkers) ([]Result, error)`
    - `plan/state.go` -- `LoadState`, `SaveState`, `ScanEpicProgress`, `EpicState`
  - [ ] 2.4 Добавить новые prompts: `plan/prompts/epic-plan.md`, `plan/prompts/epic-tasks.md`
  - [ ] 2.5 Добавить exported constants: `MaxConcurrency = 3`, `FRThreshold = 50`
  - [ ] 2.6 Обновить sentinel errors list (если есть): `ErrCycleDetected`, `ErrUnknownDependency`, `ErrCorruptedState`, `ErrInvalidEpicID`, `ErrDuplicateEpicID`
  - [ ] 2.7 Обновить anti-patterns: добавить `plan/` related rules (writeAtomic only, no os.ReadFile inside plan/)
  - [ ] 2.8 Удалить все ссылки на `bridge/` как package (bridge.Run, bridge/ в dependency tree)
- [ ] Task 3: Верификация (AC: 5)
  - [ ] 3.1 Поиск `bridge` в CLAUDE.md -- только допустимые (не package references)
  - [ ] 3.2 Поиск `bridge` в project-context.md -- 0 package references
  - [ ] 3.3 Проверить что все ссылки на план-функции корректны

## Dev Notes

### Scope

Это documentation-only story. Нет изменений в Go коде, тестах или промптах. Только CLAUDE.md и docs/project-context.md.

### CLAUDE.md -- текущее состояние dependency tree

Текущий вид в CLAUDE.md:
```
cmd/ralph -> runner, bridge
runner -> session, gates, config
bridge -> session, config
```

Должно стать:
```
cmd/ralph -> runner, plan
runner -> session, gates, config
plan -> session, config
```

### project-context.md -- текущее состояние plan/

Текущий вид секции Plan Package содержит:
```
plan/plan.go      -- Run(ctx, cfg, PlanOpts); writeAtomic()
plan/merge.go     -- MergeInto(existing, generated []byte)
plan/size.go      -- CheckSize(inputs []PlanInput)
plan/prompts/     -- plan.md, review.md
```

Должно быть расширено:
```
plan/plan.go      -- Run(ctx, cfg, PlanOpts); writeAtomic(); MaxConcurrency, FRThreshold
plan/count.go     -- CountFRs(content []byte) int
plan/dag.go       -- DAG, TopoSort(dag DAG) ([][]string, error)
plan/epic.go      -- ParseEpicPlan, EpicPlan, EpicEntry
plan/pool.go      -- RunPool, SessionFunc, EpicTask, Result
plan/state.go     -- LoadState, SaveState, ScanEpicProgress, EpicState
plan/merge.go     -- MergeInto (unchanged)
plan/size.go      -- CheckSize (unchanged)
plan/prompts/
  plan.md         -- single-phase generator
  review.md       -- reviewer (extended for multi-file)
  epic-plan.md    -- Phase 1 (NEW)
  epic-tasks.md   -- Phase 2 (NEW)
```

### bridge/ Removal Context

`bridge/` удаляется в рамках v2 архитектуры. Порядок:
1. `plan/` полностью покрыт тестами
2. Отдельный коммит: удалить `bridge/`, `cmd/ralph/bridge.go`
3. `go build ./...` + полный test suite

Story AL-3.3 обновляет ДОКУМЕНТАЦИЮ заблаговременно. Фактическое удаление bridge/ кода -- отдельная история (Epic 14, Story 14-2).

**Важно:** НЕ удалять bridge/ код в этой story. Только обновить документацию, предполагая что bridge/ будет удалён.

### Что НЕ менять

- Go файлы (`*.go`) -- не трогать
- Test файлы -- не трогать
- Prompt файлы в `*/prompts/` -- не трогать
- `.claude/rules/*.md` -- не трогать (если только bridge references не critical)
- `go.mod` / `go.sum` -- не трогать

### Project Structure Notes

- CLAUDE.md -- корень проекта, ~80 строк (по правилу из самого файла)
- docs/project-context.md -- ~310 строк, оптимизирован для LLM context
- Оба файла загружаются в context window AI агентов -- точность критична

### References

- [Source: docs/epics-alignment.md#Story 3.3: Housekeeping] -- AC, FR mapping
- [Source: docs/architecture-alignment.md#Project Structure & Boundaries] -- файловая дельта
- [Source: docs/architecture-alignment.md#Decision Impact Analysis] -- полный список plan/ файлов
- [Source: CLAUDE.md] -- текущий dependency tree
- [Source: docs/project-context.md] -- текущая секция plan/
- [Source: docs/architecture-alignment.md#AD-1] -- bridge removal order

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
