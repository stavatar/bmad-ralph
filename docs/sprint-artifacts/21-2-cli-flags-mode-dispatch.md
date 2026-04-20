# Story 21.2: CLI flags + mode dispatch

Status: done

## Story

As a разработчик,
I want управлять режимом планирования через CLI flags,
So that CLI-параметры переопределяют `ralph.yaml`.

## Acceptance Criteria

1. **`--single-phase` flag** добавлен в `planCmd.Flags()` как `Bool`. `--single-phase` = shortcut для `--mode single`

2. **`--mode` flag** добавлен как `String` с допустимыми значениями `"bmad"`, `"single"`, `"auto"`. CLI приоритет: `--single-phase` > `--mode` > `cfg.PlanMode`

3. **Mode dispatch в `runPlan`**: switch по resolved mode:
   - `"single"` → вызывает `plan.Run(ctx, cfg)` (существующий однофазный flow, без изменений)
   - `"bmad"` → вызывает `plan.RunTwoPhase(ctx, cfg)`
   - `"auto"` → `countFRs(cfg.PlanInputs)` > `config.DefaultAutoThresholdFRs` (50) → `plan.RunTwoPhase`, иначе → `plan.Run`

4. **`countFRs(inputs []plan.PlanInput) int`** — локальная функция в `cmd/ralph/plan.go` (~10 строк):
   - Читает содержимое каждого input файла (по `AbsPath`)
   - Regex `FR-?\d+` — подсчёт уникальных FR ID
   - Возвращает количество уникальных FR
   - Ошибка чтения файла → skip (graceful, log warning в stderr)

5. **`--epics` flag** добавлен как `String` (comma-separated). `normalizeEpicIDs(raw string) []string`:
   - `"3"` → `"epic-3"`, `"epic-3"` → `"epic-3"`
   - Пустая строка → nil (все эпики)
   - Нормализованные ID передаются в `plan.RunTwoPhase` через `cfg` или opts

6. **`--max-workers` flag** добавлен как `Int`. Если `cmd.Flags().Changed("max-workers")` → переопределяет `cfg.PlanMaxWorkers`

7. **`--fail-policy` flag** добавлен как `String`. Если Changed → переопределяет `cfg.PlanFailPolicy`

8. **`--timeout` flag** добавлен как `Int`. Если Changed → переопределяет `cfg.PlanTimeout`

9. **CLI override pattern**: все plan-specific flags используют `cmd.Flags().Changed(name)` для переопределения config-значений. Config defaults (Story 17-2) сохраняются если flag не задан

10. **Существующий `plan.Run(ctx, cfg)` — без изменений**: однофазный flow остаётся backward compatible. Все существующие тесты проходят

11. **Тесты в `cmd/ralph/plan_test.go`**:
    - `--single-phase` → mode = "single"
    - `--mode bmad` → mode = "bmad"
    - `--single-phase` + `--mode bmad` → mode = "single" (приоритет)
    - `--mode auto`, 60 FR → two-phase
    - `--mode auto`, 30 FR → single-phase
    - `normalizeEpicIDs("1,3,epic-5")` → `["epic-1", "epic-3", "epic-5"]`
    - `normalizeEpicIDs("")` → nil
    - `countFRs` с файлом содержащим "FR-1, FR-2, FR-1" → 2 (unique)
    - `countFRs` с несуществующим файлом → 0 (graceful skip)
    - CLI override: `--max-workers 2` → `cfg.PlanMaxWorkers == 2`
    - CLI override: `--fail-policy fail-fast` → `cfg.PlanFailPolicy == "fail-fast"`
    - CLI override: `--timeout 600` → `cfg.PlanTimeout == 600`

12. **`go test ./cmd/ralph/... -count=1` проходит**

## Tasks / Subtasks

- [x] Task 1: Добавить CLI flags в `planCmd.Flags()` (AC: #1, #2, #5, #6, #7, #8)
  - [x]`--single-phase` (Bool, default false)
  - [x]`--mode` (String, default "" — не переопределяет config если не задан)
  - [x]`--epics` (String, default "" — comma-separated epic IDs)
  - [x]`--max-workers` (Int)
  - [x]`--fail-policy` (String)
  - [x]`--timeout` (Int)

- [x] Task 2: Реализовать `normalizeEpicIDs` (AC: #5)
  - [x]Split by comma, TrimSpace
  - [x]Prefix "epic-" если отсутствует
  - [x]Пустая строка → nil

- [x] Task 3: Реализовать `countFRs` (AC: #4)
  - [x]Regex `FR-?\d+` compile
  - [x]Итерация по inputs, чтение файлов по AbsPath
  - [x]Unique FR ID set (map[string]bool)
  - [x]Graceful skip при ошибке чтения (stderr warning)

- [x] Task 4: Реализовать mode dispatch в `runPlan` (AC: #3, #9)
  - [x]Resolve mode: `--single-phase` > `--mode` > `cfg.PlanMode`
  - [x]Apply CLI overrides: Changed flags переопределяют config
  - [x]Switch: single → `plan.Run`, bmad → `plan.RunTwoPhase`, auto → countFRs threshold
  - [x]Перестроить `runPlanWithInputs` для поддержки mode dispatch

- [x] Task 5: Написать тесты (AC: #11, #12)
  - [x]`normalizeEpicIDs` table-driven tests
  - [x]`countFRs` table-driven tests (unique counting, graceful skip)
  - [x]Mode resolution tests (priority chain)
  - [x]CLI override tests (Changed pattern)
  - [x]Flag registration tests (existence + default values)

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** D6 (config extensions), D7 (CLI flags), P5.10 (--epics filtering), P5.11 (mode dispatch), FR16-FR17, FR20, FR24, FR25, FR28
- **Файлы:** `cmd/ralph/plan.go` (MOD)
- **Принцип:** Mode dispatch живёт в CLI-слое (`cmd/ralph/`), не в `plan/` — KISS fix #4 из Architecture

### Mode resolution chain

```
--single-phase (Bool)   →  если true: mode = "single"
  ↓ (else)
--mode (String)         →  если Changed: mode = flag value
  ↓ (else)
cfg.PlanMode            →  из ralph.yaml или default "auto"
```

### countFRs implementation sketch

```go
var frRe = regexp.MustCompile(`FR-?\d+`)

func countFRs(inputs []plan.PlanInput) int {
    seen := make(map[string]bool)
    for _, inp := range inputs {
        data, err := os.ReadFile(inp.AbsPath)
        if err != nil {
            fmt.Fprintf(os.Stderr, "warning: countFRs: skip %s: %v\n", inp.File, err)
            continue
        }
        for _, m := range frRe.FindAllString(string(data), -1) {
            seen[m] = true
        }
    }
    return len(seen)
}
```

### normalizeEpicIDs

```go
func normalizeEpicIDs(raw string) []string {
    if raw == "" {
        return nil
    }
    parts := strings.Split(raw, ",")
    var ids []string
    for _, p := range parts {
        p = strings.TrimSpace(p)
        if p == "" { continue }
        if !strings.HasPrefix(p, "epic-") {
            p = "epic-" + p
        }
        ids = append(ids, p)
    }
    return ids
}
```

### CLI override pattern

```go
if cmd.Flags().Changed("max-workers") {
    v, _ := cmd.Flags().GetInt("max-workers")
    cfg.PlanMaxWorkers = v
}
```

Этот паттерн используется для всех plan-specific flags. `Changed` возвращает true только если flag был явно задан пользователем, что позволяет сохранить config defaults.

### Существующий код в plan.go

Текущий `cmd/ralph/plan.go` уже содержит `discoverInputs` с `cfg.PlanMode` switch для `singleDoc` определения (строки 226-233). Mode dispatch для двухфазного flow — новый код, который добавляется ПЕРЕД вызовом `runPlanWithInputs` или вместо него.

### Зависимость от plan.RunTwoPhase

`plan.RunTwoPhase(ctx, cfg)` реализован в Story 18-1. Для тестов mode dispatch используется mock (не вызывается реальный RunTwoPhase). Тесты проверяют КАКОЙ путь выбран, не полный flow.

### parseInput и colon on Windows

Существующий `parseInput` использует `strings.SplitN(s, ":", 2)` — известная проблема с Windows drive letters (Story 11.8 pattern). Эта story НЕ исправляет parseInput — scope ограничен новыми flags.

### Prerequisites

- Story 17-2: `config.Config` с `PlanMode`, `PlanMaxWorkers`, `PlanTimeout`, `PlanFailPolicy`, `PlanOutputDir` полями + constants
- Story 18-1: `plan.RunTwoPhase(ctx, cfg)` entry point
- Story 21-1: `plan.DetectFormat` (используется в Story 21-3, НЕ здесь)

### References

- [Source: docs/epics-plan-improvement.md#Story 5.2] — полные AC
- [Source: docs/architecture-plan-improvement.md#5.11] — Mode Dispatch pattern
- [Source: docs/architecture-plan-improvement.md#5.10] — --epics filtering
- [Source: docs/architecture-plan-improvement.md#D7] — CLI flags decision
