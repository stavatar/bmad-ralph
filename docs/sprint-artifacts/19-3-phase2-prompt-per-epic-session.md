# Story 19.3: Phase 2 промпт + per-epic session

Status: done

## Story

As a разработчик,
I want каждый эпик получал фокусированный промпт с контекстом только своего эпика,
So that Claude генерирует атомарные задачи без Lost in the Middle.

## Acceptance Criteria

1. **Промпт Phase 2 содержит** для эпика с `FRs = ["FR6", "FR7"]`, `DependsOn = ["epic-1"]`:
   - YAML frontmatter эпика (ID, Name, Description, FRs, DependsOn)
   - Раздел PRD для FR6 и FR7
   - Do-not-modify list (файлы из SharedFiles где owner != текущий эпик)
   - Промпт НЕ содержит FR других эпиков

2. **Промпт собирается через `config.AssemblePrompt(phase2Template, phase2Data, replacements)`**

3. **`Phase2Data` struct** для template rendering:
   - Epic metadata (ID, Name, Description, FRs, DependsOn)
   - Do-not-modify file list
   - Review feedback (empty on first attempt, filled on retry)

4. **Per-epic сессия успешно завершается** → файл `{PlanOutputDir}/epic-{N}-{name}.md` создаётся атомарно через `writeAtomic`

5. **Формат per-epic файла совместим** с существующим `sprint-tasks.md` (FR8)

6. **Per-epic сессия завершается с ошибкой** → `EpicResult.Error` содержит wrapped error. Ранее записанные per-epic файлы НЕ удаляются

7. **`runEpicSession()` — unexported функция** в `plan/orchestrator.go`:
   - Assemble Phase 2 prompt
   - `session.Execute(ctx, opts)` с промптом
   - Read output file (Claude writes via Write tool)
   - Return `EpicResult`

8. **Do-not-modify list**: файлы из `SharedFiles` где owner != текущий эпик. Формат: список путей файлов

9. **Промпт `phase2.md` создан** в `plan/prompts/phase2.md`:
   - Input: эпик metadata + PRD excerpt + do-not-modify list
   - Output: per-epic tasks file (sprint-tasks.md compatible format)
   - Instruction: generate atomic tasks, one file per GATE, source traceability

10. **Тесты**:
    - Prompt assembly: Phase2Data → промпт содержит epic FRs, НЕ содержит other FRs
    - Do-not-modify list: SharedFiles с 3 файлами, epic owns 1 → list contains 2
    - runEpicSession happy path: mock session → file written → EpicResult success
    - runEpicSession error: session fails → wrapped error in EpicResult

11. **`go test ./plan/... -count=1` проходит**

## Tasks / Subtasks

- [x] Task 1: Создать `plan/prompts/phase2.md` (AC: #9)
  - [x] Template с Phase2Data fields: `{{.Epic.ID}}`, `{{.Epic.Name}}`, etc.
  - [x] Do-not-modify section: `{{range .DoNotModify}}...{{end}}`
  - [x] Review feedback section: `{{if .Feedback}}## Review Feedback\n{{.Feedback}}{{end}}`
  - [x] Output instructions: atomic tasks, sprint-tasks.md format, source traceability

- [x] Task 2: Определить `Phase2Data` struct (AC: #3)
  - [x] В `plan/orchestrator.go`
  - [x] Fields: `Epic Epic`, `DoNotModify []string`, `Feedback string`, `OutputPath string`

- [x] Task 3: Реализовать `runEpicSession` (AC: #4, #6, #7, #8)
  - [x] Build Phase2Data from EpicPlan + current epic
  - [x] Do-not-modify: filter SharedFiles where owner != epicID
  - [x] `config.AssemblePrompt(phase2Prompt, data, replacements)`
  - [x] PRD content injection via Stage 2 replacements (`__PRD_EXCERPT__`)
  - [x] `session.Execute(ctx, opts)` → read output file → return EpicResult
  - [x] Atomic write via `writeAtomic` (fallback path only)
  - [x] Error wrapping: `fmt.Errorf("plan: phase2: %s: %w", epicID, err)`

- [x] Task 4: Embed phase2.md промпт
  - [x] `//go:embed prompts/phase2.md`
  - [x] `var phase2Prompt string`

- [x] Task 5: Написать тесты (AC: #10, #11)
  - [x] Prompt assembly test: verify epic-specific FRs present, other FRs absent
  - [x] Do-not-modify test: SharedFiles filtering
  - [x] runEpicSession happy path: mock session + file write
  - [x] runEpicSession error: session failure

## Dev Notes

### Архитектурные ограничения

- **Architecture ref:** P5.4 (AssemblePrompt), P5.8 (atomic write), P5.15 (context <=50K)
- **FR7:** Phase 2 input = epic_plan + PRD + do-not-modify
- **FR8:** per-epic формат совместим с sprint-tasks.md
- **Файлы:** `plan/prompts/phase2.md` (NEW), `plan/orchestrator.go` (MOD)

### Контекст Phase 2 (~8-18K токенов)

Архитектурная гарантия NFR5: контекст Phase 2 <= 50K. Реально:
- epic_plan.md YAML frontmatter: ~2-5K
- Раздел PRD одного эпика: ~3-10K
- Do-not-modify list: ~0.5-1K
- Промпт instructions: ~2K
- **Итого: ~8-18K** — значительно меньше 50K

### Do-not-modify list

```go
var doNotModify []string
for file, owner := range plan.SharedFiles {
    if owner != epicID {
        doNotModify = append(doNotModify, file)
    }
}
sort.Strings(doNotModify) // детерминизм
```

### Per-epic filename

`epic-{N}-{name}.md` где N = числовой суффикс из epic ID, name = `epic.Name` slug. Пример: `epic-1-config.md`, `epic-3-api.md`.

### Dir bootstrap

`os.MkdirAll(outputDir, 0o755)` перед первой волной — выполняется в orchestrator (Story 19-4), не в runEpicSession.

### Связь с Story 20-2 (Review #2)

Review #2 может инжектировать feedback в Phase 2 промпт проблемного эпика. Поле `Phase2Data.Feedback` подготовлено для этого — пустое при первой генерации, заполняется при retry после Review #2.

### Prerequisites

- Story 17-1: `config.AssemblePrompt(tmpl, data any, replacements)`
- Story 17-3: `Epic` type
- Story 19-1: `ProgressReporter` (для logging в runEpicSession)
- Story 19-2: `EpicResult` type

### References

- [Source: docs/epics-plan-improvement.md#Story 3.3] — полные AC
- [Source: docs/architecture-plan-improvement.md#5.4] — AssemblePrompt DRY
- [Source: docs/architecture-plan-improvement.md#5.15] — NFR5 context <=50K
- [Source: plan/plan.go:198-223] — runGenerate паттерн (session + file read)
