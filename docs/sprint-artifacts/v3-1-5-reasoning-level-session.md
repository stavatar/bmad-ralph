# Story v3-1.5: Reasoning Level в Session

Status: done

## Story

As a developer,
I want to configure extended thinking level (xhigh/high) per session,
so that critical phases use deeper reasoning while fast phases save tokens.

## Acceptance Criteria

**Given** `session.Options` с `ReasoningLevel=""`
**When** `buildArgs()` вызывается
**Then** аргументы НЕ содержат `--thinking-budget`

**AC-1:** `ReasoningLevel=""` -- флаг `--thinking-budget` не добавляется в args (AC-2.2.1)

**AC-2:** `ReasoningLevel="xhigh"` -- args содержат `--thinking-budget xhigh` (AC-2.2.2)

**AC-3:** `ReasoningLevel="high"` -- args содержат `--thinking-budget high`

**AC-4:** Все существующие тесты `session/session_test.go` проходят без изменений (backward compat) (AC-2.2.3)

**And** новая константа `flagThinkingBudget = "--thinking-budget"` в блоке CLI flag constants

**And** поле `ReasoningLevel string` добавлено в `session.Options` struct

**And** `buildArgs()` добавляет `--thinking-budget` + value только при непустом `ReasoningLevel`

**And** `go test -race ./session/... -count=1` проходит

## Tasks / Subtasks

- [ ] Task 1: Добавить поле `ReasoningLevel` в `session.Options` (AC: 1, 2, 3, 4)
  - [ ] 1.1 Добавить `ReasoningLevel string` в struct `Options` с doc-comment: `// "xhigh", "high", "" (omit = default)`
  - [ ] 1.2 Добавить `flagThinkingBudget = "--thinking-budget"` в блок констант CLI flag
- [ ] Task 2: Добавить логику в `buildArgs()` (AC: 1, 2, 3)
  - [ ] 2.1 В `buildArgs()`: если `opts.ReasoningLevel != ""`, append `flagThinkingBudget, opts.ReasoningLevel`
  - [ ] 2.2 Расположить ПОСЛЕ `opts.Model` и ПЕРЕД `opts.OutputJSON` -- порядок flags не критичен для CLI, но логически reasoning рядом с model
- [ ] Task 3: Добавить тесты в `session/session_test.go` (AC: 1, 2, 3, 4)
  - [ ] 3.1 Добавить новые кейсы в таблицу `TestBuildArgs_BasicPrompt`: `ReasoningLevel=""`, `ReasoningLevel="xhigh"`, `ReasoningLevel="high"`
  - [ ] 3.2 Убедиться, что все существующие кейсы таблицы проходят без изменений (backward compat)
  - [ ] 3.3 `go test -race ./session/... -count=1` проходит

## Dev Notes

### Изменяемые файлы

| Файл | Изменение |
|------|-----------|
| `session/session.go` | +1 поле в `Options`, +1 константа, +3 строки в `buildArgs()` |
| `session/session_test.go` | +3 кейса в `TestBuildArgs_BasicPrompt` |

### Добавление поля в Options

```go
type Options struct {
    // ... existing fields ...
    ReasoningLevel string // "xhigh", "high", "" (omit = default)
}
```

Zero-value `""` означает "не передавать флаг" -- backward compat гарантирована: все существующие Options инициализации не задают `ReasoningLevel`, получают `""`, buildArgs не добавляет флаг.

### Добавление константы

В блок `const (...)` добавить:

```go
flagThinkingBudget = "--thinking-budget"
```

По проектной конвенции: CLI flag names как константы для resilience к rename (см. doc-comment блока констант в session.go).

### Изменение buildArgs()

Добавить блок после `opts.Model`:

```go
if opts.ReasoningLevel != "" {
    args = append(args, flagThinkingBudget, opts.ReasoningLevel)
}
```

Аналогичен паттерну `opts.Model` -- string field, пустой = omit.

### Новые тест-кейсы для TestBuildArgs_BasicPrompt

Добавить в существующую таблицу `TestBuildArgs_BasicPrompt` (НЕ отдельные функции -- project convention: merge into table):

| Name | ReasoningLevel | Expected in args |
|------|---------------|-----------------|
| `reasoning level xhigh` | `"xhigh"` | `--thinking-budget xhigh` |
| `reasoning level high` | `"high"` | `--thinking-budget high` |
| `reasoning level empty` | `""` | нет `--thinking-budget` |

Каждый кейс должен включать `Prompt: "test"` и `DangerouslySkipPermissions: true` для consistency с существующими.

### Backward Compatibility

Ключевой инвариант: существующие тесты НЕ модифицируются. Новое поле имеет zero-value `""`, что означает "omit". Все 13 существующих кейсов в `TestBuildArgs_BasicPrompt` не задают `ReasoningLevel` -- получают `""` -- buildArgs не добавляет `--thinking-budget` -- ожидаемые args без изменений.

### Порядок flags в buildArgs

Предлагаемый порядок (для читаемости, не для функциональности):
1. `--resume`
2. `-p`
3. `--max-turns`
4. `--model`
5. `--thinking-budget` (NEW)
6. `--output-format`
7. `--dangerously-skip-permissions`
8. `--append-system-prompt`
9. `--add-dir`
10. `--allowed-tools`
11. `--disable-slash-commands`
12. positional prompt (last)

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ добавлять валидацию значения `ReasoningLevel` в session/ -- session передает как есть, валидация в `config.Validate()` (другая стори v3-1-4)
- НЕ создавать отдельный тест `TestBuildArgs_ReasoningLevel` -- merge в существующую таблицу (project rule: no standalone duplicates)
- НЕ модифицировать существующие тест-кейсы -- backward compat
- НЕ добавлять default value для `ReasoningLevel` в session/ -- defaults в config/ (Story v3-1-4)

### Scope

Минимальная стори: +1 поле, +1 константа, +3 строки в функции, +3 тест-кейса. Нет новых файлов. Нет новых зависимостей. Нет изменений в других пакетах.

### References

- [Source: docs/epics-planner-v3.md#Story 1.5] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 2.2] -- AC-2.2.1..AC-2.2.3
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#session/session.go -- addition] -- type contract
- [Source: session/session.go] -- existing Options struct, buildArgs(), flag constants

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-opus-4-6

### Debug Log References

N/A

### Completion Notes List

- Added `flagThinkingBudget = "--thinking-budget"` constant in CLI flag block
- Added `ReasoningLevel string` field to `session.Options` between Model and OutputJSON
- Added `--thinking-budget` logic in `buildArgs()` after `opts.Model` block
- Added 3 test cases to `TestBuildArgs_BasicPrompt`: xhigh, high, empty
- All 16 TestBuildArgs_BasicPrompt cases pass (13 existing + 3 new)
- All session tests pass: `go test ./session/... -count=1` OK
- No existing tests modified (backward compat preserved)

### File List

- `session/session.go` — +1 constant, +1 field, +3 lines in buildArgs()
- `session/session_test.go` — +3 test cases in TestBuildArgs_BasicPrompt table
