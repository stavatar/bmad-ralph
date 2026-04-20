# Story 21.1: DetectFormat

Status: done

## Story

As a разработчик,
I want автоматически определять формат плана,
So that `ralph run` выбирает правильный scanner без ручной настройки.

## Acceptance Criteria

1. **`plan.DetectFormat(baseDir string) string`** в `plan/epic.go` (MOD):
   - Определяет формат плана по наличию файлов в файловой системе

2. **Директория содержит `sprint-tasks/epic_plan.md`** → возвращается `"bmad"`

3. **Директория НЕ содержит `sprint-tasks/epic_plan.md`** → возвращается `"single"`

4. **Директория не существует** → возвращается `"single"` (graceful fallback, не ошибка)

5. **Направление зависимости**: `cmd/ralph/` вызывает `plan.DetectFormat()`, передаёт результат в runner. Runner НЕ импортирует `plan/`

6. **Тесты в `plan/epic_test.go`** (MOD):
   - bmad format: tmpdir с `sprint-tasks/epic_plan.md` → "bmad"
   - single format: tmpdir без epic_plan.md → "single"
   - nonexistent dir: `/nonexistent/path` → "single"
   - empty sprint-tasks dir (no epic_plan.md): → "single"

7. **`go test ./plan/... -count=1` проходит**

## Tasks / Subtasks

- [x] Task 1: Реализовать `DetectFormat` в `plan/epic.go` (AC: #1-#4)
  - [x]`os.Stat(filepath.Join(baseDir, "sprint-tasks", "epic_plan.md"))`
  - [x]`err == nil` → return "bmad"
  - [x]Любая ошибка (включая not exist, permission) → return "single"
  - [x]Doc comment с описанием поведения

- [x] Task 2: Написать тесты в `plan/epic_test.go` (AC: #6, #7)
  - [x]Table-driven `TestDetectFormat`
  - [x]Setup: `t.TempDir()` + `os.MkdirAll` + `os.WriteFile` для bmad case
  - [x]Nonexistent path: use unique path that doesn't exist

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** P5.7 (format autodetect), FR23 (автодетект формата)
- **SRP fix #2:** формат плана — ответственность `plan/`, не `runner/`. Runner не импортирует `plan/`
- **Файл:** `plan/epic.go` (MOD) — добавить функцию к существующему файлу с EpicPlan/Epic types

### Простота реализации

~10 строк кода:

```go
func DetectFormat(baseDir string) string {
    epicPlanPath := filepath.Join(baseDir, "sprint-tasks", "epic_plan.md")
    if _, err := os.Stat(epicPlanPath); err == nil {
        return "bmad"
    }
    return "single"
}
```

Graceful fallback: любая ошибка os.Stat (not exist, permission, etc.) → "single". Не возвращает error — это detection, не validation.

### Использование в cmd/ralph/

```go
// cmd/ralph/plan.go (Story 21-2)
format := plan.DetectFormat(cfg.ProjectRoot)
switch format {
case "bmad":
    return plan.RunTwoPhase(ctx, cfg, opts)
default:
    return plan.Run(ctx, cfg, opts)
}
```

### Prerequisites

Нет прямых зависимостей. `plan/epic.go` уже должен существовать с EpicPlan/Epic types (Story 17-3).

### References

- [Source: docs/epics-plan-improvement.md#Story 5.1] — полные AC
- [Source: docs/architecture-plan-improvement.md#5.7] — Format autodetect
