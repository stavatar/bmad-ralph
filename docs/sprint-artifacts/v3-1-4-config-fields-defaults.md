# Story v3-1.4: Config fields + defaults for v3

Status: done

## Story

As a developer,
I want all new v3 config fields to have sensible defaults,
so that `ralph plan` works without any config changes (zero-config).

## Acceptance Criteria

**AC-1 (AC-2.1.1):** Каждый новый field имеет default в `applyPlanDefaults()`

**Given** пустой `.ralph/config.yaml` (или отсутствующий файл)
**When** `config.Load()` выполняется
**Then** все v3 поля получают defaults:
- `PlanValidationEnabled = true`
- `PlanReasoningGenerate = "xhigh"`
- `PlanReasoningReview = "xhigh"`
- `PlanContextBudget = 2000`
- `PlanMetricsOutput = "plan-metrics.jsonl"`
- `PlanMaxRetries = 1` (ИЗМЕНЕНИЕ: было 3, стало 1 по AD-3/FR17)
- `PlanInterleaved = false` (zero-value, не требует explicit default)
- `PlanNoInteractive = false` (zero-value, не требует explicit default)

**AC-2 (AC-2.1.2):** Exported constants для всех defaults

**Given** пакет `config`
**When** скомпилирован
**Then** экспортированы константы:
```go
const (
    DefaultPlanValidationEnabled = true
    DefaultPlanReasoningGenerate = "xhigh"
    DefaultPlanReasoningReview   = "xhigh"
    DefaultPlanContextBudget     = 2000
    DefaultPlanMetricsOutput     = "plan-metrics.jsonl"
    DefaultPlanMaxRetries        = 1
)
```
**And** каждая константа имеет `TestDefaultPlan*_Value` тест, верифицирующий значение

**AC-3 (AC-2.1.3):** `Validate()` отвергает невалидные reasoning values

**Given** `PlanReasoningGenerate` = `"invalid"`
**When** `config.Validate()` вызывается
**Then** возвращает ошибку `config: validate: plan_reasoning_generate must be "", "high", or "xhigh"`

**Given** `PlanReasoningReview` = `"low"`
**When** `config.Validate()` вызывается
**Then** возвращает ошибку `config: validate: plan_reasoning_review must be "", "high", or "xhigh"`

**Given** `PlanReasoningGenerate` = `"high"`
**When** `config.Validate()` вызывается
**Then** валидация проходит (нет ошибки)

**AC-4 (AC-2.1.4):** `PlanContextBudget > 0` обязателен когда `PlanInterleaved = true`

**Given** `PlanInterleaved = true` и `PlanContextBudget = 0`
**When** `config.Validate()` вызывается
**Then** возвращает ошибку `config: validate: plan_context_budget must be > 0 when plan_interleaved is true`

**Given** `PlanInterleaved = false` и `PlanContextBudget = 0`
**When** `config.Validate()` вызывается
**Then** валидация проходит (контекст не требуется без interleaved)

## Tasks / Subtasks

- [ ] Task 1: Добавить 7 новых полей в `Config` struct (AC: 1)
  - [ ] 1.1 Добавить `PlanValidationEnabled bool` с yaml tag `plan_validation_enabled`
  - [ ] 1.2 Добавить `PlanReasoningGenerate string` с yaml tag `plan_reasoning_generate`
  - [ ] 1.3 Добавить `PlanReasoningReview string` с yaml tag `plan_reasoning_review`
  - [ ] 1.4 Добавить `PlanInterleaved bool` с yaml tag `plan_interleaved`
  - [ ] 1.5 Добавить `PlanContextBudget int` с yaml tag `plan_context_budget`
  - [ ] 1.6 Добавить `PlanMetricsOutput string` с yaml tag `plan_metrics_output`
  - [ ] 1.7 Добавить `PlanNoInteractive bool` с yaml tag `plan_no_interactive`
- [ ] Task 2: Добавить exported constants (AC: 2)
  - [ ] 2.1 Определить const block с DefaultPlan* константами в `config/config.go`
  - [ ] 2.2 Использовать константы в `applyPlanDefaults()` (а не inline literals)
- [ ] Task 3: Обновить `applyPlanDefaults()` (AC: 1)
  - [ ] 3.1 Добавить default для `PlanValidationEnabled` -- ВНИМАНИЕ: bool true нельзя определить по zero-value, нужен sentinel (см. Dev Notes)
  - [ ] 3.2 Добавить default для `PlanReasoningGenerate` (пустая строка -> "xhigh")
  - [ ] 3.3 Добавить default для `PlanReasoningReview` (пустая строка -> "xhigh")
  - [ ] 3.4 Добавить default для `PlanContextBudget` (0 -> 2000)
  - [ ] 3.5 Добавить default для `PlanMetricsOutput` (пустая строка -> "plan-metrics.jsonl")
  - [ ] 3.6 ИЗМЕНИТЬ: `PlanMaxRetries` default 3 -> 1 (FR17: max 1 AI-review)
- [ ] Task 4: Добавить validation rules в `Validate()` (AC: 3, 4)
  - [ ] 4.1 PlanReasoningGenerate: switch "", "high", "xhigh" -- valid; default -- error
  - [ ] 4.2 PlanReasoningReview: switch "", "high", "xhigh" -- valid; default -- error
  - [ ] 4.3 PlanContextBudget > 0 когда PlanInterleaved == true
- [ ] Task 5: Написать тесты в `config_test.go` (AC: 1, 2, 3, 4)
  - [ ] 5.1 `TestDefaultPlanValidationEnabled_Value` -- константа == true
  - [ ] 5.2 `TestDefaultPlanReasoningGenerate_Value` -- константа == "xhigh"
  - [ ] 5.3 `TestDefaultPlanReasoningReview_Value` -- константа == "xhigh"
  - [ ] 5.4 `TestDefaultPlanContextBudget_Value` -- константа == 2000
  - [ ] 5.5 `TestDefaultPlanMetricsOutput_Value` -- константа == "plan-metrics.jsonl"
  - [ ] 5.6 `TestDefaultPlanMaxRetries_Value` -- константа == 1
  - [ ] 5.7 `TestConfig_Load_PlanV3Defaults` -- пустой config -> все defaults
  - [ ] 5.8 `TestConfig_Load_PlanV3FieldsFromYAML` -- явные значения из YAML
  - [ ] 5.9 `TestConfig_Validate_PlanReasoningInvalid` -- table-driven: invalid values
  - [ ] 5.10 `TestConfig_Validate_PlanReasoningValid` -- table-driven: valid values
  - [ ] 5.11 `TestConfig_Validate_PlanContextBudgetInterleaved` -- budget=0 + interleaved=true -> error
  - [ ] 5.12 `TestConfig_Validate_PlanContextBudgetNonInterleaved` -- budget=0 + interleaved=false -> OK
  - [ ] 5.13 Обновить `TestConfig_Load_ValidFullConfig` -- добавить новые поля
  - [ ] 5.14 `go test -race ./config/... -count=1` проходит
- [ ] Task 6: Проверить backward compatibility (AC: 1)
  - [ ] 6.1 `go test ./...` -- все существующие тесты проходят без изменений

## Dev Notes

### Паттерн: bool defaults с true (PlanValidationEnabled)

YAML `bool` zero-value = `false`. Если default = `true`, нельзя определить, задал ли пользователь `false` явно или поле осталось zero-value. Существующий паттерн в проекте:

**Вариант A** (рекомендуемый, по аналогии с существующими bool fields): не добавлять в `defaults.yaml`, а обрабатывать в `applyPlanDefaults()`. Проблема: невозможно отличить "пользователь явно задал false" от "не задавал". Для PlanValidationEnabled это приемлемо -- если пользователь хочет отключить, он явно пишет `plan_validation_enabled: false` в YAML, а `applyPlanDefaults` не трогает bool поля вообще (текущий паттерн: `GatesEnabled` default=false через defaults.yaml).

**Решение:** Добавить `plan_validation_enabled: true` в `defaults.yaml`. Это корректно работает с `defaultConfig()` -> yaml.Unmarshal: default = true. Если пользователь пишет `plan_validation_enabled: false` в config.yaml, второй yaml.Unmarshal перезапишет на false. НЕ трогать в `applyPlanDefaults()`.

### Изменение PlanMaxRetries: 3 -> 1

Текущий default PlanMaxRetries = 3 (задан в `applyPlanDefaults()`). Tech-spec AD-3 и FR17 требуют max 1 AI-review cycle. Изменить default на 1. Это **breaking change** для пользователей, использующих default -- документировать.

Существующий тест `TestConfig_Load_PlanDefaultsApplied` проверяет `PlanMaxRetries != 1` (ожидает 3). Обновить ожидание на 1.

### Файлы, которые нужно изменить

| Файл | Что менять |
|------|-----------|
| `config/config.go` | Config struct (7 полей), applyPlanDefaults(), Validate(), exported constants |
| `config/defaults.yaml` | Добавить `plan_validation_enabled: true` |
| `config/config_test.go` | ~14 новых/обновлённых тестов |

### Паттерн: exported constants (из Story 11.1)

По правилу из `code-quality-patterns.md`: "Magic string defaults: use exported constants instead of inline string/int literals". Все defaults должны быть экспортированными константами, используемыми в `applyPlanDefaults()`.

```go
const (
    DefaultPlanValidationEnabled = true
    DefaultPlanReasoningGenerate = "xhigh"
    DefaultPlanReasoningReview   = "xhigh"
    DefaultPlanContextBudget     = 2000
    DefaultPlanMetricsOutput     = "plan-metrics.jsonl"
    DefaultPlanMaxRetries        = 1
)
```

### Паттерн: enum field validation (из code-quality-patterns.md)

"Enum field validation: when config field has a finite set of valid values, validate in Validate()". Reasoning fields принимают: `""` (omit/default behaviour), `"high"`, `"xhigh"`. Паттерн: switch с default error (как `ReviewMinSeverity` и `SerenaSyncTrigger`).

### Паттерн: conditional validation

PlanContextBudget обязателен > 0 ТОЛЬКО когда PlanInterleaved=true. Аналог: `BudgetWarnPct` валидируется только когда `BudgetMaxUSD > 0`. Паттерн:
```go
if c.PlanInterleaved && c.PlanContextBudget <= 0 {
    return fmt.Errorf("config: validate: plan_context_budget must be > 0 when plan_interleaved is true, got %d", c.PlanContextBudget)
}
```

### Project Structure Notes

- Все изменения в пакете `config/` -- leaf package, нет зависимостей кроме stdlib + yaml.v3
- Dependency direction не нарушается: config/ не импортирует plan/, runner/, cmd/
- Error wrapping: `fmt.Errorf("config: validate: ...", ...)` -- существующий паттерн

### Важные constraints

1. **НЕ добавлять** новые external зависимости (правило: max 3 direct deps)
2. **НЕ мутировать** Config после Load() (runtime immutability)
3. Error wrapping: все ошибки через `fmt.Errorf("config: validate: ...", ...)`
4. Тесты: table-driven, Go stdlib assertions (без testify), `t.TempDir()` для изоляции
5. `go fmt` после редактирования Go файлов

### References

- [Source: docs/epics-planner-v3.md#Story 1.4] -- AC и user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 2.1] -- AC-2.1.1..AC-2.1.4, types, defaults
- [Source: config/config.go#applyPlanDefaults] -- существующий паттерн defaults
- [Source: config/config.go#Validate] -- существующий паттерн validation (switch для enums)
- [Source: config/defaults.yaml] -- embedded defaults для bool fields
- [Source: .claude/rules/code-quality-patterns.md] -- Magic string defaults, Enum field validation

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-opus-4-6

### Debug Log References

N/A

### Completion Notes List

- Added 7 new fields to Config struct: PlanValidationEnabled, PlanReasoningGenerate, PlanReasoningReview, PlanInterleaved, PlanContextBudget, PlanMetricsOutput, PlanNoInteractive
- Added 6 exported DefaultPlan* constants with value tests
- Updated applyPlanDefaults(): PlanMaxRetries 3→1, added defaults for reasoning/context/metrics
- Added plan_validation_enabled: true to defaults.yaml (bool true default pattern)
- Added Validate() rules: PlanReasoningGenerate/Review enum switch, PlanContextBudget conditional
- Updated TestConfig_Load_ValidFullConfig with 7 new fields
- Updated TestConfig_Load_PlanFieldsDefaults with v3 default assertions
- Updated TestConfig_Load_PlanFieldsFromYAML with v3 field assertions
- Added 14 new test functions/cases: 6 constant value tests, 6 invalid reasoning, 4 valid reasoning, 2 context budget
- All config tests pass: go test ./config/... -count=1 OK

### File List

- `config/config.go` — 7 struct fields, 6 constants, applyPlanDefaults, Validate
- `config/defaults.yaml` — +plan_validation_enabled: true
- `config/config_test.go` — ~14 new/updated tests
