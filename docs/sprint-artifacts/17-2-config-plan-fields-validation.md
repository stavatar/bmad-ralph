# Story 17.2: Config plan fields + константы + валидация

Status: done

## Story

As a разработчик,
I want настраивать двухфазный режим через `ralph.yaml`,
So that параметры планирования (mode, workers, timeout, policy) конфигурируемы.

## Acceptance Criteria

1. **Config struct расширен новыми plan-полями** — `config/config.go` содержит:
   - `PlanMaxWorkers int` (`yaml:"plan_max_workers"`) — максимум параллельных workers
   - `PlanTimeout int` (`yaml:"plan_timeout"`) — timeout на Phase 2 сессию в секундах
   - `PlanFailPolicy string` (`yaml:"plan_fail_policy"`) — "fail-fast" | "continue"
   - `PlanOutputDir string` (`yaml:"plan_output_dir"`) — директория для per-epic файлов

2. **Defaults применяются в `applyPlanDefaults()`** — если поля zero value после YAML parsing:
   - `PlanMaxWorkers` → `4`
   - `PlanTimeout` → `300`
   - `PlanFailPolicy` → `"continue"`
   - `PlanOutputDir` → `"sprint-tasks"`
   - Существующие defaults (`PlanOutputPath`, `PlanMaxRetries`, `PlanMode`) без изменений

3. **Enum валидация в `Validate()`**:
   - `PlanMode`: допустимые значения `"bmad"`, `"single"`, `"auto"` — иначе ошибка с перечислением
   - `PlanFailPolicy`: допустимые значения `"fail-fast"`, `"continue"` — иначе ошибка с перечислением

4. **Числовые валидации в `Validate()`**:
   - `PlanMaxWorkers` > 0 — иначе ошибка
   - `PlanTimeout` > 0 — иначе ошибка

5. **Экспортируемые константы в `config/constants.go`**:
   - `DefaultPlanMaxWorkers = 4`
   - `DefaultPlanTimeout = 300`
   - `DefaultPlanFailPolicy = "continue"`
   - `DefaultPlanOutputDir = "sprint-tasks"`
   - `DefaultAutoThresholdFRs = 50` — порог для auto-режима
   - `DefaultPlanOutputPath = "docs/sprint-tasks.md"` — вынести из inline string в applyPlanDefaults
   - `DefaultPlanMaxRetries = 2` — вынести из inline int в applyPlanDefaults
   - `DefaultPlanMode = "auto"` — вынести из inline string в applyPlanDefaults

6. **Value tests для каждой новой константы** в `config/constants_test.go`

7. **Тесты в `config/config_test.go`**:
   - Happy path: YAML с явными новыми полями → корректно распарсены
   - Defaults: YAML без новых полей → default значения
   - Enum validation: `PlanMode = "invalid"` → ошибка
   - Enum validation: `PlanFailPolicy = "unknown"` → ошибка
   - Numeric validation: `PlanMaxWorkers = 0` → ошибка
   - Numeric validation: `PlanTimeout = -1` → ошибка

8. **`go test ./config/... -count=1` проходит**

## Tasks / Subtasks

- [x] Task 1: Добавить константы в `config/constants.go` (AC: #5)
  - [x] Новый `const (...)` блок для plan-related defaults
  - [x] Вынести существующие inline defaults из `applyPlanDefaults` в константы

- [x] Task 2: Добавить value tests в `config/constants_test.go` (AC: #6)
  - [x] Table-driven `TestPlanConstants_Values` с кейсами для каждой константы
  - [x] Следовать существующему паттерну value tests в файле

- [x] Task 3: Расширить `Config` struct новыми полями (AC: #1)
  - [x] `PlanMaxWorkers`, `PlanTimeout`, `PlanFailPolicy`, `PlanOutputDir` с yaml-тегами
  - [x] Добавить группирующий комментарий для двухфазных полей

- [x] Task 4: Обновить `applyPlanDefaults()` (AC: #2)
  - [x] Использовать константы вместо inline значений для существующих defaults
  - [x] Добавить defaults для `PlanMaxWorkers`, `PlanTimeout`, `PlanFailPolicy`, `PlanOutputDir`

- [x] Task 5: Добавить валидацию в `Validate()` (AC: #3, #4)
  - [x] `PlanMode` enum: switch с допустимыми значениями
  - [x] `PlanFailPolicy` enum: switch с допустимыми значениями
  - [x] `PlanMaxWorkers > 0` проверка
  - [x] `PlanTimeout > 0` проверка

- [x] Task 6: Добавить тесты в `config/config_test.go` (AC: #7, #8)
  - [x] Обновить `TestConfig_Load_ValidFullConfig` новыми полями
  - [x] Тест defaults для новых полей (проверить, что existing defaults test покрывает)
  - [x] Validation errors добавлены в `TestConfig_Validate_Errors` table (6 новых кейсов)
  - [x] Все существующие Validate тесты обновлены с plan-полями

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** D6 (Config extensions), P5.11 (DefaultAutoThresholdFRs)
- **Config immutability:** `config.Config` парсится один раз, не мутируется в runtime
- **Паттерн defaults:** `applyPlanDefaults()` вызывается после YAML unmarshal (строка 97-107)
- **Паттерн validation:** switch + default → error (аналогично ReviewMinSeverity, SerenaSyncTrigger)

### Существующие plan-поля (не менять)

- `PlanInputs []PlanInputConfig` — уже есть
- `PlanOutputPath string` — уже есть (default "docs/sprint-tasks.md")
- `PlanMaxRetries int` — уже есть (default 2)
- `PlanMerge bool` — уже есть
- `PlanMode string` — уже есть (default "auto"), НО нет валидации enum → добавить

### Паттерн M1 из Story 11.1

Story 11.1 review нашла M1: "Magic strings для plan defaults". Эта story исправляет — все defaults выносятся в именованные константы.

### FR Coverage

- FR27: plan_mode (enum validation), plan_max_workers, plan_max_retries — все конфигурируемы
- FR19: plan_fail_policy ("fail-fast" | "continue")
- FR11: plan_timeout (timeout на Phase 2 сессию)
- FR24: DefaultAutoThresholdFRs = 50 (>50 FR → двухфазный)

### Зависимость от Story 17-1

Story 17-1 меняет `config.AssemblePrompt` signature — но эта story не затрагивает prompt.go, поэтому конфликтов нет. Можно разрабатывать параллельно при необходимости.

### References

- [Source: docs/epics-plan-improvement.md#Story 1.2] — полные AC
- [Source: docs/architecture-plan-improvement.md#D6] — Config extensions
- [Source: config/config.go:97-107] — существующий applyPlanDefaults
- [Source: config/config.go:203-276] — существующий Validate

## Dev Agent Record

### Changes Made
1. **config/constants.go**: Added 8 plan-related constants (DefaultPlanOutputPath, DefaultPlanMaxRetries, DefaultPlanMode, DefaultPlanMaxWorkers, DefaultPlanTimeout, DefaultPlanFailPolicy, DefaultPlanOutputDir, DefaultAutoThresholdFRs).
2. **config/constants_test.go**: Added `TestPlanConstants_Values` — table-driven test with 8 cases.
3. **config/config.go**: Added 4 new Config fields (PlanMaxWorkers, PlanTimeout, PlanFailPolicy, PlanOutputDir). Updated `applyPlanDefaults()` to use named constants and add defaults for new fields. Added enum validation (PlanMode, PlanFailPolicy) and numeric validation (PlanMaxWorkers, PlanTimeout) to `Validate()`.
4. **config/config_test.go**: Updated `TestConfig_Load_ValidFullConfig` with new fields. Updated `TestConfig_Load_PlanFieldsDefaults` to use constants. Added 6 validation error cases to `TestConfig_Validate_Errors`. Updated all direct-Config Validate tests with required plan fields.

### Test Results
- `go test ./config/... -count=1` — PASS
- `go test ./plan/... -count=1` — PASS
- `go test ./runner/... -count=1` — PASS
