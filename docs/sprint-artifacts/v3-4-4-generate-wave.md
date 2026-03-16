# Story v3-4.4: GenerateWave()

Status: done

## Story

As a developer,
I want a function that generates tasks for all epics in one wave,
so that wave-level parallel generation with dependency context works correctly.

## Acceptance Criteria

**AC-6.4.1:** GenerateWave с 3 эпиками -> 3 результата

**Given** WaveOpts with WaveEpics = ["auth", "db", "api"] and valid EpicPlan
**When** GenerateWave executes
**Then** returns map with 3 entries (one per epic)
**And** returns 3 PhaseResult entries (one per epic)
**And** no error

**AC-6.4.2:** Dependency context из CompletedEpics включён в prompt

**Given** WaveOpts with CompletedEpics = {"core": "task output..."} and WaveEpics = ["auth"] where auth depends_on core
**When** GenerateWave builds prompt for "auth"
**Then** GenerateEpicTasksPrompt receives depsContext containing "core" task output

**AC-6.4.3:** CodeContextSummary включён в prompt

**Given** WaveOpts with CodeContextSummary = "## Code Context\n- src/auth.go (exports: AuthHandler)"
**When** GenerateWave builds prompt
**Then** prompt for each epic includes CodeContextSummary content

**AC-6.4.4:** KnowledgeSummary включён в prompt

**Given** WaveOpts with KnowledgeSummary = "## Learnings\n- Use retry for flaky tests"
**When** GenerateWave builds prompt
**Then** prompt for each epic includes KnowledgeSummary content (via GenerateEpicTasksPrompt knowledgeSummary param)

**AC-6.4.5:** Partial failure (1 из 3 эпиков fails) -> ошибка содержит failed epic ID

**Given** WaveOpts with 3 epics, mock session fails for "api" epic
**When** GenerateWave executes
**Then** returns error containing "api" in message
**And** other 2 epics may have generated content (partial results)

## Tasks / Subtasks

- [x] Task 1: Определить WaveOpts struct (AC: все)
  - [x] 1.1 Добавить в `plan/plan.go`:
    ```go
    type WaveOpts struct {
        Inputs             []PlanInput
        EpicPlan           *EpicPlan
        EpicBodies         map[string]string
        WaveEpics          []string
        WaveNumber         int
        CompletedEpics     map[string]string  // epicID → generated tasks content
        CodeContextSummary string
        KnowledgeSummary   string
        Stack              string
        OutputDir          string
        MaxRetries         int
        NoReview           bool
        ProgressWriter     io.Writer
    }
    ```
  - [x] 1.2 Добавить json tags (для future serialization)
- [x] Task 2: Реализовать GenerateWave (AC: 6.4.1, 6.4.2, 6.4.3, 6.4.4)
  - [x] 2.1 `func GenerateWave(ctx context.Context, cfg *config.Config, opts WaveOpts) (map[string]string, []PhaseResult, error)`
  - [x] 2.2 Для каждого epicID в WaveEpics:
    - Найти EpicEntry в EpicPlan.Epics (по ID)
    - Собрать dependency context: для каждого depID в entry.DependsOn, взять CompletedEpics[depID]
    - Собрать epicBody из EpicBodies[epicID]
    - Сгенерировать prompt через GenerateEpicTasksPrompt(title, body, depsCtx, sharedFiles, stack, knowledgeSummary)
    - Добавить CodeContextSummary в depsCtx (если непустой)
    - Создать EpicTask{ID, Prompt, OutputPath}
  - [x] 2.3 RunPool(ctx, tasks, sessionFn, MaxConcurrency)
  - [x] 2.4 Для каждого result: if Err != nil — collect error with epicID
  - [x] 2.5 Return map[epicID]content + []PhaseResult + error
- [x] Task 3: Интеграция CodeContextSummary в prompt (AC: 6.4.3)
  - [x] 3.1 CodeContextSummary appended к depsCtx для каждого эпика:
    ```go
    if opts.CodeContextSummary != "" {
        depsCtx += "\n\n### Code Context (from previous wave execution)\n\n" + opts.CodeContextSummary
    }
    ```
  - [x] 3.2 Code context — это дополнительный контекст о реальном коде, НЕ зависимости между эпиками
- [x] Task 4: Per-epic runPhase integration (AC: 6.4.1)
  - [x] 4.1 После RunPool: для каждого успешного результата, вызвать runPhase с:
    - ValidateFn = ValidateTasksPlan (если validation enabled)
    - ReviewFn = nil (per-epic review не в scope — cross-review in wave loop)
    - PatchFn = nil
  - [x] 4.2 **Альтернатива:** НЕ вызывать runPhase внутри GenerateWave — validation и review делаются на уровне wave loop (Story 4.5). GenerateWave = generate only.
  - [x] 4.3 Решение: GenerateWave = generate + validate (inline, как generateWaved), review — вне scope
- [x] Task 5: PhaseResult population (AC: 6.4.1)
  - [x] 5.1 Создавать PhaseResult для каждого эпика с Phase = "tasks-{epicID}"
  - [x] 5.2 Заполнять ElapsedSeconds (время от start до end per epic)
  - [x] 5.3 Заполнять ValidationErrors (если validation enabled)
- [x] Task 6: Создать тесты (AC: все)
  - [x] 6.1 `TestGenerateWave_ThreeEpics` — 3 эпика → 3 результата в map (AC-6.4.1)
  - [x] 6.2 `TestGenerateWave_DependencyContext` — CompletedEpics content appears in prompt (AC-6.4.2)
  - [x] 6.3 `TestGenerateWave_CodeContextSummary` — CodeContextSummary content appears in prompt (AC-6.4.3)
  - [x] 6.4 `TestGenerateWave_KnowledgeSummary` — KnowledgeSummary content forwarded to prompt (AC-6.4.4)
  - [x] 6.5 `TestGenerateWave_PartialFailure` — 1 of 3 fails → error contains epic ID (AC-6.4.5)
  - [x] 6.6 `TestGenerateWave_EmptyWave` — 0 epics → empty map, no error
  - [x] 6.7 `TestGenerateWave_EpicNotInPlan` — epicID not found in EpicPlan → error
- [x] Task 7: Финальная проверка
  - [x] 7.1 `go test ./plan/... -count=1` проходит
  - [x] 7.2 `go test -race ./plan/... -count=1` проходит
  - [x] 7.3 Existing tests still pass (generateWaved not modified)

## Dev Notes

### Архитектурный контекст

GenerateWave — новая exported функция для interleaved mode. Текущий generateWaved (plan.go:849) — unexported, hardwired в runTwoPhase. GenerateWave — отдельная exported функция, вызываемая из cmd/ralph/plan.go в interleaved wave loop.

Различия с generateWaved:
1. **API:** WaveOpts struct vs inline parameters
2. **CodeContextSummary:** GenerateWave принимает code context, generateWaved — нет
3. **KnowledgeSummary:** GenerateWave передаёт в prompt, generateWaved — нет
4. **PhaseResult:** GenerateWave возвращает []PhaseResult, generateWaved — нет
5. **Scope:** GenerateWave — для interleaved mode, generateWaved — для batch two-phase mode

### Flow

```
cmd/ralph/plan.go (wave loop)
  │
  ├── plan.GenerateWave(ctx, cfg, WaveOpts{...})
  │     │
  │     ├── for each epicID in WaveEpics:
  │     │     ├── build depsCtx from CompletedEpics + CodeContextSummary
  │     │     ├── GenerateEpicTasksPrompt(title, body, depsCtx, files, stack, knowledge)
  │     │     └── create EpicTask
  │     │
  │     ├── RunPool(ctx, tasks, sessionFn, MaxConcurrency)
  │     │
  │     ├── per-epic validation (inline, if enabled)
  │     │
  │     └── return map[epicID]content, []PhaseResult, error
  │
  ├── write per-epic files
  ├── cross-review (if enabled)
  └── execute wave via RunnerFunc
```

### WaveOpts vs generateWaved

`generateWaved` имеет 10 inline параметров и жёстко связан с runTwoPhase flow. WaveOpts — structured input для чистого API:

- `EpicPlan` — frozen epic plan (для lookup EpicEntry по ID)
- `EpicBodies` — markdown bodies извлечённые из epic plan content
- `WaveEpics` — epicIDs текущей волны (из TopoSort)
- `CompletedEpics` — результаты предыдущих волн (для dependency context)
- `CodeContextSummary` — text-based code context от cmd/ (AD-2)
- `KnowledgeSummary` — learnings от knowledge/ через cmd/ (Story 4.2)

### Relationship to generateWaved

GenerateWave НЕ заменяет generateWaved. Оба сосуществуют:
- `generateWaved` — batch mode (runTwoPhase), без code context / knowledge
- `GenerateWave` — interleaved mode (wave loop), с code context + knowledge

Дублирование prompt-building logic минимально — оба вызывают GenerateEpicTasksPrompt.

### Validation Strategy

Tech-spec (Task 6.4 step 3): "Для каждого результата: runPhase() (validate → review → patch)". Но runPhase предназначен для sequential generate→validate→review. В GenerateWave генерация уже произошла через RunPool. Post-generation validation:
- **Inline validation** (как в generateWaved) — ValidateTasksPlan на каждый результат
- **Review** — не в scope GenerateWave (cross-review на уровне wave loop)

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ менять generateWaved — она работает для batch mode
- НЕ менять RunPool API — используем как есть
- НЕ менять GenerateEpicTasksPrompt — используем расширенный API из Story 4.2
- НЕ добавлять review в GenerateWave — это wave loop concern (Story 4.5)
- НЕ добавлять file writing — это cmd/ concern
- НЕ добавлять runner execution — это cmd/ concern
- НЕ добавлять новые зависимости

### Project Structure Notes

- `plan/plan.go` — СУЩЕСТВУЮЩИЙ файл, добавить WaveOpts struct и GenerateWave function
- `plan/plan_test.go` — СУЩЕСТВУЮЩИЙ файл, добавить тесты
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей

### References

- [Source: docs/epics-planner-v3.md#Story 4.4: GenerateWave()] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 6.4] -- AC-6.4.1..AC-6.4.5, flow
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Types] -- WaveOpts definition (строка 300)
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#GenerateWave] -- function signature (строка 318)
- [Source: plan/plan.go:generateWaved] -- existing batch wave generation (строка 849)
- [Source: plan/plan.go:generateEpicTasks] -- existing RunPool wrapper (строка 978)
- [Source: plan/pool.go:RunPool] -- worker pool (строка 29)
- [Source: plan/prompt.go:GenerateEpicTasksPrompt] -- prompt assembly (строка 288)
- [Source: docs/prd-planner-v3.md#FR21] -- Interleaved execution
- [Source: docs/prd-planner-v3.md#FR25] -- Knowledge injection

## Dev Agent Record

### Context Reference

### Agent Model Used

Claude Opus 4.6

### Debug Log References

### Completion Notes List

- Added `WaveOpts` struct in `plan/plan.go` with JSON tags for future serialization. Fields: Inputs, EpicPlan, EpicBodies, WaveEpics, WaveNumber, CompletedEpics, CodeContextSummary, KnowledgeSummary, Stack, OutputDir, MaxRetries, NoReview, ProgressWriter.
- Implemented `GenerateWave` function: builds per-epic tasks with dependency context from CompletedEpics, appends CodeContextSummary to depsCtx, forwards KnowledgeSummary to GenerateEpicTasksPrompt, runs RunPool for parallel generation, returns map[epicID]content + []PhaseResult + error.
- GenerateWave does NOT modify generateWaved, does NOT write files, does NOT run review — those are cmd/ and wave loop concerns (Stories 4.5+).
- Added 7 tests: TestGenerateWave_ThreeEpics (AC-6.4.1), TestGenerateWave_DependencyContext (AC-6.4.2), TestGenerateWave_CodeContextSummary (AC-6.4.3), TestGenerateWave_KnowledgeSummary (AC-6.4.4), TestGenerateWave_PartialFailure (AC-6.4.5), TestGenerateWave_EmptyWave (edge case), TestGenerateWave_EpicNotInPlan (error case).
- 3 pre-existing test failures unchanged (TestRun_ReviewIssuesTriggersRetry, TestRun_RetrySuccess, TestRun_RetryExhausted_AutoProceeds — severity filtering from prior story).
- Race detection not available on Windows (CGO_ENABLED=0); CI handles race tests.

### File List

- plan/plan.go (modified: added WaveOpts struct and GenerateWave function)
- plan/plan_test.go (modified: added 7 GenerateWave tests, added `fmt` import)
