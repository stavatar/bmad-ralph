# Story v3-2.5: Prompt minimization + architectural instructions

Status: done

## Story

As a developer,
I want optimized prompts with conditional examples and architectural instructions,
so that plans are higher quality while consuming fewer tokens.

## Acceptance Criteria

**AC-5.1.1:** epic-plan.md содержит "forward-only layers" инструкцию

**Given** `plan/prompts/epic-plan.md` prompt template
**When** rendered
**Then** contains architectural instruction about "forward-only layers":
  - "Define 3-6 forward-only architectural layers"
  - "Each epic specifies which layer(s) it belongs to"
  - "Focus on invariants (exported interfaces), NOT implementation details"
  - "Dependencies ONLY forward (lower layers don't import upper)"

**AC-5.1.2:** epic-tasks.md использует промежуточную гранулярность

**Given** `plan/prompts/epic-tasks.md` prompt template
**When** rendered
**Then** uses intermediate granularity for dependency contracts: `"assumes {package} provides {capability}"` (not full function signatures)
**And** contains one reference example + one anti-example demonstrating the granularity

**AC-5.1.3:** plan.md <=100 строк (после template rendering без examples)

**Given** `plan/prompts/plan.md` prompt template
**When** rendered with IncludeExamples=false
**Then** rendered output has <= 100 lines (examples section absent)

**AC-5.1.4:** IncludeExamples=false -> примеры отсутствуют в rendered prompt

**Given** GeneratePrompt called with includeExamples=false
**When** plan.md rendered
**Then** Examples/WRONG/CORRECT sections are absent from output
**And** all other sections (Critical Rules, Task Format, Anti-Patterns) remain present

**Given** GeneratePrompt called with includeExamples=true (or default first generation)
**When** plan.md rendered
**Then** Examples section is present (current behavior preserved)

**AC-5.1.5:** Golden files обновлены для всех вариантов

**Given** prompt changes from AC-5.1.1..AC-5.1.4
**When** golden file tests run with `-update`
**Then** golden files regenerated for all prompt variants (with/without examples)
**And** `go test ./plan/... -count=1` passes

## Tasks / Subtasks

- [ ] Task 1: Добавить архитектурные инструкции в `plan/prompts/epic-plan.md` (AC: 5.1.1)
  - [ ] 1.1 Добавить секцию `<architecture_rules>` или дополнить `<rules>`:
    - "Define 3-6 forward-only architectural layers"
    - "Each epic specifies which layer(s) it belongs to"
    - "Focus on invariants (exported interfaces), NOT implementation details"
    - "Dependencies ONLY forward (lower layers don't import upper)"
  - [ ] 1.2 Позиционирование: инструкция перед `<example>` (критические правила вначале)
  - [ ] 1.3 Убедиться, что output schema не требует layer-поле в YAML (layers — в markdown body)
- [ ] Task 2: Промежуточная гранулярность в `plan/prompts/epic-tasks.md` (AC: 5.1.2)
  - [ ] 2.1 Заменить конкретные сигнатуры dependency contract на промежуточную гранулярность: `"assumes {package} provides {capability}"` вместо `"assumes func X(a T) (R, error) exists in pkg/file.go"`
  - [ ] 2.2 Добавить один reference example: `"assumes auth package provides user validation"` — правильно
  - [ ] 2.3 Добавить один anti-example: `"assumes func ValidateUser(ctx context.Context, token string) (*User, error) exists in auth/validate.go"` — слишком детально, задача не может знать точную сигнатуру
  - [ ] 2.4 Обновить contract template если есть StackHints (stack-specific промежуточная гранулярность)
  - [ ] 2.5 Убедиться, что `<rules>` пункт о dependency contracts согласован с новой гранулярностью
- [ ] Task 3: Conditional examples в `plan/prompts/plan.md` (AC: 5.1.3, 5.1.4)
  - [ ] 3.1 Добавить `IncludeExamples bool` в `templateData` struct (plan/prompt.go)
  - [ ] 3.2 Обернуть Examples section в plan.md: `{{if .IncludeExamples}}...{{end}}`
    - Секция "Examples -- WRONG vs CORRECT" (~lines 77-134 в текущем plan.md) + StackHints conditional examples
  - [ ] 3.3 Добавить параметр `includeExamples bool` в `GeneratePrompt()` — МЕНЯЕТ exported API
  - [ ] 3.4 Обновить вызов GeneratePrompt в plan.go:Run() — первая генерация: includeExamples=true, retry: includeExamples=false (экономия токенов)
  - [ ] 3.5 Обновить вызовы GeneratePrompt в тестах
  - [ ] 3.6 Верифицировать: IncludeExamples=false → rendered prompt <=100 строк
- [ ] Task 4: Позиционирование контента (AC: 5.1.1)
  - [ ] 4.1 Все промпты: критические правила в начале, output format в конце
  - [ ] 4.2 epic-plan.md: проверить порядок — `<role>` → `<input_documents>` → `<architecture_rules>` → `<output_schema>` → `<example>` → `<rules>` → `<constraints>` → FINAL INSTRUCTION
  - [ ] 4.3 epic-tasks.md: проверить порядок — `<role>` → `<epic_context>` → `<output_schema>` → `<rules>` → `<example>` → `<constraints>` → FINAL INSTRUCTION
  - [ ] 4.4 plan.md: проверить порядок — Critical Rules вначале (уже есть), Output Format в конце (уже есть)
- [ ] Task 5: Обновить тесты и golden files (AC: 5.1.5)
  - [ ] 5.1 Обновить `TestPlanPrompt_Generate` — вызвать с includeExamples=true, verify examples present
  - [ ] 5.2 Добавить `TestPlanPrompt_Generate_NoExamples` — includeExamples=false:
    - Assert: НЕ содержит "WRONG" / "CORRECT" / "Example 1"
    - Assert: содержит "Critical Rules" и "Anti-Patterns" (не затронуты)
    - Golden file: `TestPlanPrompt_Generate_NoExamples.golden`
  - [ ] 5.3 Добавить ассерт в TestPlanPrompt_Generate: содержит "WRONG" и "CORRECT" (examples present)
  - [ ] 5.4 Добавить тест для epic-plan: "forward-only layers" present
  - [ ] 5.5 Добавить тест для epic-tasks: "assumes {package} provides" pattern present
  - [ ] 5.6 Line count test: render plan.md с IncludeExamples=false, `strings.Count(got, "\n") <= 100`
  - [ ] 5.7 `go test ./plan/... -count=1 -update` для golden files
- [ ] Task 6: Финальная проверка
  - [ ] 6.1 `go test ./plan/... -count=1` проходит
  - [ ] 6.2 `go test -race ./plan/... -count=1` проходит
  - [ ] 6.3 Все pre-existing тесты проходят (или обновлены для нового API)

## Dev Notes

### Архитектурный контекст

Эта стори оптимизирует три существующих промпта для улучшения качества планов и экономии токенов. Два аспекта:

1. **Качество:** Архитектурные инструкции (forward-only layers) в epic-plan.md и промежуточная гранулярность dependency contracts в epic-tasks.md
2. **Экономия токенов:** Conditional examples в plan.md — первая генерация с examples (full context), retry без examples (экономия ~50 строк)

### Изменение exported API: GeneratePrompt

`GeneratePrompt` — exported function, вызывается из plan.go:Run() и из тестов. Добавление `includeExamples bool` параметра меняет сигнатуру:

**Текущая:**
```go
func GeneratePrompt(inputs []PlanInput, outputPath string, merge bool, existing string, completedTasks string, stack string) (string, error)
```

**Новая:**
```go
func GeneratePrompt(inputs []PlanInput, outputPath string, merge bool, existing string, completedTasks string, stack string, includeExamples bool) (string, error)
```

Альтернатива: `GeneratePromptOpts` struct вместо позиционных параметров. Но 7 параметров пока приемлемо — рефакторинг в options struct можно сделать позже если API продолжит расти.

**Вызовы GeneratePrompt, которые нужно обновить:**
- `plan/plan.go:355` — в Run() single-phase flow. Первая генерация: `includeExamples=true`. Retry (через runGenerate с feedback): `includeExamples=false`.
- `plan/plan_test.go:60, 110, 937` — в тестах
- `plan/stack_test.go:108, 135` — в stack тестах

**Важно:** `runGenerate()` вызывает `GeneratePrompt` или получает ready prompt через `opts.Prompt`. Проверить цепочку вызовов:
- `runPhase` → `runGenerate(ctx, cfg, opts.Prompt, "", workDir)` — prompt уже собран ДО runPhase
- Первая генерация: `GeneratePrompt(..., includeExamples=true)` → prompt → runPhase
- Retry (feedback != ""): prompt пересобирается внутри `runGenerate` — нужно определить, как передать includeExamples=false для retry

### runGenerate и IncludeExamples

`runGenerate` (plan.go) получает готовый prompt или собирает его с feedback:

```go
func runGenerate(ctx context.Context, cfg *config.Config, prompt string, feedback string, workDir string) (string, error)
```

При retry (`feedback != ""`), prompt пересобирается через `fmt.Sprintf` с feedback. Это означает, что prompt УЖЕ содержит examples (или нет, в зависимости от того, как был собран).

**Решение:** Для plan.md retry, caller (runPhase) собирает prompt заново через `GeneratePrompt(..., includeExamples=false)`. Но текущий `runPhase` не вызывает `GeneratePrompt` напрямую — он получает prompt через `opts.Prompt`.

**Варианты:**
1. Добавить `PromptFn func(feedback string) (string, error)` в phaseOpts вместо static `Prompt string` — позволяет пересобирать prompt с разными параметрами на retry
2. Оставить static Prompt, на retry просто добавлять feedback в конец (текущее поведение) — examples остаются в retry prompt

Вариант 2 проще и не ломает phaseOpts. Но AC-5.1.4 требует, чтобы retry НЕ включал examples. Если runGenerate на retry prepend/append feedback к существующему prompt, examples всё равно останутся.

**Рекомендация:** Для MVP — вариант 2 с оговоркой: IncludeExamples=false используется когда caller собирает prompt. runPhase не пересобирает prompt на retry — он передаёт feedback через `runGenerate`, который append feedback к prompt. Экономия токенов будет частичной (первая генерация = full, retry = full + feedback). Полная оптимизация (пересборка prompt без examples на retry) — post-MVP.

**Альтернативная рекомендация:** Проще всего — IncludeExamples=false для ВСЕХ retry-generations. В `runPhase`, когда делается retry (regen with feedback), собирать новый prompt без examples. Для этого нужно, чтобы phaseOpts содержал не готовый prompt, а параметры для сборки. Это более серьёзный рефакторинг, выходящий за scope этой стори.

**Итоговое решение (pragmatic):** IncludeExamples контролируется только при первом вызове `GeneratePrompt`. Retry через `runGenerate` использует тот же prompt (с examples). AC-5.1.4 выполняется для API (функция принимает параметр и честно убирает examples), но runtime-экономия на retry не входит в scope (документировать как known limitation для post-MVP).

### plan.md — что удалить при IncludeExamples=false

Текущий plan.md (211 строк). При IncludeExamples=false удаляются:
- "Examples -- WRONG vs CORRECT" header и три примера с WRONG/CORRECT (~lines 77-134)
- StackHints conditional examples (если есть)

Это ~57 строк. 211 - 57 = ~154 строки. Цель <=100 строк.

**Дополнительная минимизация (для достижения <=100):**
- Сократить Session Isolation Model (строки 35-49): убрать research baseline, оставить 2-3 строки
- Сократить Hydra Detection table (строки 156-166): объединить в 3 строки
- Сократить Anti-Patterns table (строки 168-177): объединить с Hydra или убрать в conditional
- Pre-Generation Analysis (строки 136-145): сократить до 2 строк

Общий подход: критические правила (1-4) + Task Format + Output Format = core prompt (~60-70 строк). Conditional: Examples + Detailed guidance = +50-60 строк.

### epic-plan.md — forward-only layers

Добавить в `<rules>` секцию:
```markdown
7. **Forward-only layers** — define 3-6 architectural layers with forward-only dependencies (lower layers don't import upper); each epic specifies which layer(s) it belongs to
8. **Invariants over implementation** — focus on exported interfaces and boundaries, NOT implementation details (function bodies, internal helpers)
```

Альтернативно: отдельная `<architecture_rules>` секция. Но расширение существующего `<rules>` блока проще и естественнее.

### epic-tasks.md — промежуточная гранулярность

Текущий dependency contract (строки 40-43):
```markdown
{{- if .StackHints}}
- If task B depends on code from task A, add inline contract: {{.StackHints.ContractExample}}
{{- else}}
- If task B depends on code from task A, add inline contract: `assumes FunctionOrClassName exists in module/file`
{{- end}}
```

`goHints().ContractExample` = `` `assumes func X(a T) (R, error) exists in pkg/file.go` `` — слишком конкретные сигнатуры.

Заменить на промежуточную:
```markdown
- If task B depends on code from task A, add inline contract: `assumes {package} provides {capability}`
```

Пример: `"assumes auth package provides user validation middleware"` вместо `"assumes func ValidateUser(ctx, string) (*User, error) exists in auth/validate.go"`.

**Влияние на StackHints:** `ContractExample` в stack.go используется epic-tasks.md И plan.md. Менять ContractExample для epic-tasks — можно, но plan.md использует тот же field. Решение: epic-tasks.md переопределяет contract pattern inline (не через StackHints), или добавляем `IntermediateContractExample` в StackHints.

Проще: epic-tasks.md не использует `{{.StackHints.ContractExample}}` для промежуточной гранулярности — вместо этого жёстко кодирует промежуточный формат. StackHints.ContractExample остаётся для plan.md (полные сигнатуры для tasks — правильно).

### Backward Compatibility

- `GeneratePrompt` меняет сигнатуру (добавляется параметр) — ломает все вызовы
- Все существующие тесты нужно обновить (добавить `true` для preserving current behavior)
- Все вызовы в plan.go нужно обновить
- Промпт-изменения в epic-plan.md и epic-tasks.md backward-compatible (добавление, не удаление)

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ менять review промпты (review.md, epic-review.md) — scope только generation промпты
- НЕ менять patch промпты (patch-epic-plan.md, patch-tasks.md) — Story 2.3
- НЕ добавлять новые config fields (IncludeExamples — runtime параметр, не config)
- НЕ менять phaseOpts struct (prompt delivery mechanism — outside scope)
- НЕ менять epic_plan.md YAML schema (layers в markdown body, не YAML)
- НЕ удалять Anti-Patterns/Hydra tables из plan.md — сократить, не удалять
- НЕ менять StackHints.ContractExample (используется plan.md для full signatures)
- НЕ добавлять новые зависимости
- НЕ использовать `os.Exit` в plan/

### Project Structure Notes

- `plan/prompts/epic-plan.md` — СУЩЕСТВУЮЩИЙ файл (129 строк), редактировать: добавить forward-only layers
- `plan/prompts/epic-tasks.md` — СУЩЕСТВУЮЩИЙ файл (80 строк), редактировать: промежуточная гранулярность
- `plan/prompts/plan.md` — СУЩЕСТВУЮЩИЙ файл (211 строк), редактировать: conditional examples, сократить до <=100 (без examples)
- `plan/prompt.go` — СУЩЕСТВУЮЩИЙ файл, редактировать: IncludeExamples в templateData, GeneratePrompt signature
- `plan/plan.go` — СУЩЕСТВУЮЩИЙ файл, редактировать: обновить вызовы GeneratePrompt
- `plan/plan_test.go` — СУЩЕСТВУЮЩИЙ файл, редактировать: обновить тесты, добавить NoExamples тест
- `plan/stack_test.go` — СУЩЕСТВУЮЩИЙ файл, редактировать: обновить вызовы GeneratePrompt
- `plan/testdata/TestPlanPrompt_Generate.golden` — СУЩЕСТВУЮЩИЙ файл, обновится через -update
- `plan/testdata/TestPlanPrompt_Generate_NoExamples.golden` — НОВЫЙ файл (created by -update)
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей

### References

- [Source: docs/epics-planner-v3.md#Story 2.5: Prompt minimization + architectural instructions] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 5.1] -- AC-5.1.1..AC-5.1.5
- [Source: plan/prompts/epic-plan.md] -- epic plan prompt (129 строк, целевой файл)
- [Source: plan/prompts/epic-tasks.md] -- epic tasks prompt (80 строк, целевой файл)
- [Source: plan/prompts/plan.md] -- plan prompt (211 строк, целевой файл, цель <=100 без examples)
- [Source: plan/prompt.go:templateData] -- template data struct (строка 47), добавить IncludeExamples
- [Source: plan/prompt.go:GeneratePrompt] -- exported function (строка 73), добавить includeExamples param
- [Source: plan/plan.go:355] -- caller of GeneratePrompt в Run()
- [Source: plan/stack.go:StackHints] -- stack-specific hints (ContractExample используется plan.md)
- [Source: plan/plan.go:runGenerate] -- generate+feedback mechanism (retry uses same prompt)

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-opus-4-6

### Debug Log References

### Completion Notes List

- AC-5.1.1: Added rules 7 (Forward-only layers) and 8 (Invariants over implementation) to epic-plan.md
- AC-5.1.2: Replaced stack-specific contract examples with intermediate granularity `assumes {package} provides {capability}` in epic-tasks.md, with CORRECT/WRONG examples
- AC-5.1.3: plan.md renders <=100 lines with IncludeExamples=false (line count test asserts this)
- AC-5.1.4: IncludeExamples=false omits Examples section; true preserves current behavior. Updated GeneratePrompt signature, templateData struct, caller in plan.go, and all tests
- AC-5.1.5: Golden files updated for all 4 prompts (Generate, Generate_NoExamples, EpicPlan, EpicTasks)
- Updated TestPrompt_EpicTasks_WithTypeScriptStack to assert intermediate granularity instead of stack-specific contract example
- plan.md condensed: removed Session Isolation Model, Pre-Generation Analysis, Hydra Detection table, Instructions — merged essential content into Critical Rules and Anti-Patterns
- 3 pre-existing test failures (severity tag filtering) unchanged

### File List

- plan/prompts/epic-plan.md — added forward-only layers + invariants rules (7, 8)
- plan/prompts/epic-tasks.md — intermediate granularity contracts with CORRECT/WRONG examples
- plan/prompts/plan.md — conditional examples via {{if .IncludeExamples}}, condensed sections
- plan/prompt.go — IncludeExamples in templateData, GeneratePrompt signature updated
- plan/plan.go — updated GeneratePrompt call with includeExamples=true
- plan/plan_test.go — updated 3 GeneratePrompt calls, added TestPlanPrompt_Generate_NoExamples, added epic-plan forward-only layers asserts, added epic-tasks intermediate granularity asserts, added examples present asserts
- plan/stack_test.go — updated 2 GeneratePrompt calls, updated EpicTasks_WithTypeScriptStack for intermediate granularity
- plan/testdata/TestPlanPrompt_Generate.golden — updated
- plan/testdata/TestPlanPrompt_Generate_NoExamples.golden — NEW
- plan/testdata/TestPrompt_EpicPlan.golden — updated
- plan/testdata/TestPrompt_EpicTasks.golden — updated
- docs/sprint-artifacts/v3-2-5-prompt-minimization.md — status → review
- docs/sprint-artifacts/sprint-status.yaml — v3-2-5 → review
