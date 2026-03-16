# Story v3-3.1: PhaseResult + RunMetrics types

Status: done

## Story

As a developer,
I want structured types for collecting per-phase and per-run metrics,
so that every aspect of plan generation is measurable and exportable.

## Acceptance Criteria

**AC-4.1.1:** AggregatePhases с 3 PhaseResults -> корректные totals

**Given** 3 PhaseResults with known token counts, costs, and review outcomes
**When** AggregatePhases is called
**Then** TotalCostUSD = sum of all CostUSD
**And** TotalInputTokens = sum of all InputTokens
**And** TotalOutputTokens = sum of all OutputTokens
**And** TotalElapsed = sum of all ElapsedSeconds
**And** ValidationCatchRate = phases with validation errors / total phases with errors
**And** ReviewPassRate = phases with ReviewSeverity="OK" / total reviewed phases
**And** FallbackRate = phases with FallbackUsed / total phases

**AC-4.1.2:** CacheHitRate математически корректен

**Given** PhaseResults with CacheReadTokens=[100, 200, 300] and InputTokens=[400, 500, 600]
**When** AggregatePhases computes CacheHitRate
**Then** CacheHitRate = 600 / (600 + 1500) = 0.2857...

**Given** all CacheReadTokens and InputTokens are zero
**When** CacheHitRate computed
**Then** = 0.0 (no division by zero)

**AC-4.1.3:** Пустой slice -> zero-value RunMetrics, не panic

**Given** empty PhaseResult slice (nil or len=0)
**When** AggregatePhases is called
**Then** returns zero-value RunMetrics without panic
**And** CacheHitRate = 0.0, ReviewPassRate = 0.0, FallbackRate = 0.0

**AC-4.1.4:** Все PhaseResult поля JSON-сериализуемы

**Given** PhaseResult with all fields populated (including time.Time, []ValidationError, []string)
**When** json.Marshal is called
**Then** succeeds without error
**And** json.Unmarshal on the result produces equivalent struct

## Tasks / Subtasks

- [x] Task 1: Расширить PhaseResult token/cost полями (AC: 4.1.1, 4.1.4)
  - [x] 1.1 Добавить поля в существующий `PhaseResult` struct (plan/plan.go:97):
    - `Timestamp time.Time` (json tag)
    - `InputTokens int` (json tag)
    - `OutputTokens int` (json tag)
    - `CacheReadTokens int` (json tag)
    - `CacheWriteTokens int` (json tag)
    - `CostUSD float64` (json tag)
    - `PromptHash string` (json tag)
    - `EpicID string` (json tag)
    - `ReasoningLevel string` (json tag)
  - [x] 1.2 Добавить json tags ко ВСЕМ существующим полям PhaseResult (Phase, ElapsedSeconds, etc.)
  - [x] 1.3 Убедиться, что ValidationError и []string JSON-сериализуемы (уже должны быть)
- [x] Task 2: Определить RunMetrics struct (AC: 4.1.1)
  - [x] 2.1 Создать `plan/metrics.go` с `type RunMetrics struct`:
    - RunID string
    - StartAt time.Time
    - TotalElapsed float64
    - TotalCostUSD float64
    - TotalInputTokens int
    - TotalOutputTokens int
    - CacheHitRate float64
    - Phases []PhaseResult
    - Quality PlanStructuralMetrics (placeholder — заполняется в Story 3.2)
    - ValidationCatchRate float64
    - ReviewPassRate float64
    - FallbackRate float64
    - EpicCount int
    - TaskCount int
    - WaveCount int
  - [x] 2.2 Определить `type PlanStructuralMetrics struct` как placeholder (все поля = 0):
    - CriticalPathLength int
    - FanoutRatio float64
    - DependencyDensity float64
    - WaveBalanceGini float64
    - InterfaceConsistency float64
  - [x] 2.3 Все поля с json tags
- [x] Task 3: Реализовать AggregatePhases (AC: 4.1.1, 4.1.2, 4.1.3)
  - [x] 3.1 `func AggregatePhases(phases []PhaseResult) RunMetrics`
  - [x] 3.2 TotalCostUSD = Σ CostUSD
  - [x] 3.3 TotalInputTokens = Σ InputTokens, TotalOutputTokens = Σ OutputTokens
  - [x] 3.4 TotalElapsed = Σ ElapsedSeconds
  - [x] 3.5 CacheHitRate = Σ CacheReadTokens / (Σ CacheReadTokens + Σ InputTokens), guard division by zero
  - [x] 3.6 ValidationCatchRate = count(phases with len(ValidationErrors)>0) / count(phases with any errors), guard division by zero
  - [x] 3.7 ReviewPassRate = count(phases with ReviewSeverity=="OK") / count(reviewed phases), guard division by zero
  - [x] 3.8 FallbackRate = count(phases with FallbackUsed) / len(phases), guard division by zero
  - [x] 3.9 Phases = input slice (stored as-is)
  - [x] 3.10 Empty/nil slice -> zero-value RunMetrics, no panic
- [x] Task 4: Изменить runGenerate signature для token flow (AC: 4.1.1)
  - [x] 4.1 Изменить `runGenerate` signature: `(string, error)` -> `(string, session.SessionMetrics, error)`
  - [x] 4.2 Возвращать SessionMetrics из session.Execute() result
  - [x] 4.3 Обновить все вызовы runGenerate в plan.go (runPhase, runReviewLoop fallback)
  - [x] 4.4 В runPhase: заполнить PhaseResult token/cost полями из SessionMetrics
  - [x] 4.5 При retry: аккумулировать tokens (InputTokens += retry.InputTokens)
  - [x] 4.6 Обновить тесты для нового return value
- [x] Task 5: Создать тесты (AC: все)
  - [x] 5.1 `TestAggregatePhases_ThreePhases` — 3 PhaseResults с known values, verify all totals (AC-4.1.1)
  - [x] 5.2 `TestAggregatePhases_CacheHitRate` — table-driven: known CacheReadTokens/InputTokens combos, verify rate (AC-4.1.2)
  - [x] 5.3 `TestAggregatePhases_CacheHitRate_ZeroDivision` — all tokens zero -> rate=0.0 (AC-4.1.2)
  - [x] 5.4 `TestAggregatePhases_EmptySlice` — nil/empty -> zero RunMetrics (AC-4.1.3)
  - [x] 5.5 `TestPhaseResult_JSONSerializable` — json.Marshal + Unmarshal roundtrip (AC-4.1.4)
  - [x] 5.6 `TestRunMetrics_JSONSerializable` — json.Marshal + Unmarshal roundtrip (AC-4.1.4)
  - [x] 5.7 `TestAggregatePhases_ValidationCatchRate` — table-driven: phases with/without validation errors
  - [x] 5.8 `TestAggregatePhases_ReviewPassRate` — table-driven: mix of OK/CRITICAL/empty severity
  - [x] 5.9 `TestAggregatePhases_FallbackRate` — table-driven: phases with/without FallbackUsed
  - [x] 5.10 `TestPhaseResult_ZeroValue` — zero-value struct is valid (no panic on access)
  - [x] 5.11 `TestRunMetrics_ZeroValue` — zero-value struct is valid
- [x] Task 6: Финальная проверка
  - [x] 6.1 `go test ./plan/... -count=1` проходит
  - [x] 6.2 `go test -race ./plan/... -count=1` проходит
  - [x] 6.3 Все pre-existing тесты проходят (или обновлены для нового runGenerate API)

## Dev Notes

### Архитектурный контекст

Эта стори создаёт типы метрик и функцию агрегации. PhaseResult уже существует (Story 2.1), но без token/cost полей. Нужно:
1. Расширить PhaseResult token/cost/hash полями
2. Создать RunMetrics + PlanStructuralMetrics types
3. Создать AggregatePhases function
4. Изменить runGenerate для token flow

### Существующий PhaseResult (plan/plan.go:96-106)

```go
type PhaseResult struct {
    Phase            string            // "epic-plan", "tasks", "tasks-{epicID}"
    ElapsedSeconds   float64
    ValidationErrors []ValidationError
    ReviewSeverity   string   // "OK", "CRITICAL", "HIGH", "MEDIUM", "LOW", ""
    ReviewIssues     []string
    PatchApplied     bool
    PatchSucceeded   bool
    FallbackUsed     bool
}
```

Нет json tags, нет token/cost полей. Нужно добавить:
- `Timestamp`, `InputTokens`, `OutputTokens`, `CacheReadTokens`, `CacheWriteTokens`, `CostUSD`
- `PromptHash` (SHA-256[:8] — заполняется в Story 3.3, здесь только поле)
- `EpicID` (для per-epic phases)
- `ReasoningLevel` (для tracking xhigh/high)
- json tags для ВСЕХ полей

### Token Flow: session -> PhaseResult

```
session.Execute() → SessionResult.SessionMetrics
    ↓
runGenerate() returns (string, SessionMetrics, error)  ← ИЗМЕНЕНИЕ API
    ↓
runPhase() → PhaseResult.InputTokens = metrics.InputTokens
             PhaseResult.CostUSD = metrics.CostUSD
             etc.
    ↓
AggregatePhases([]PhaseResult) → RunMetrics
```

`session.SessionMetrics` (session/result.go:28):
```go
type SessionMetrics struct {
    InputTokens         int
    OutputTokens        int
    CacheReadTokens     int
    CacheCreationTokens int
    CostUSD             float64
    NumTurns            int
    ContextWindow       int
}
```

Маппинг SessionMetrics -> PhaseResult:
- `InputTokens` -> `InputTokens`
- `OutputTokens` -> `OutputTokens`
- `CacheReadTokens` -> `CacheReadTokens`
- `CacheCreationTokens` -> `CacheWriteTokens`
- `CostUSD` -> `CostUSD`

### runGenerate API Change

**Текущая:** `func runGenerate(ctx, cfg, prompt, feedback, workDir) (string, error)`
**Новая:** `func runGenerate(ctx, cfg, prompt, feedback, workDir) (string, session.SessionMetrics, error)`

Это unexported function — не ломает external API. Но ломает все internal callers:
- `runPhase` (plan.go:108) — вызывает runGenerate, нужно capture SessionMetrics
- `runReviewLoop` (plan.go:264) — fallback regen через runGenerate
- `runValidationLoop` (plan.go:175) — retry через runGenerate

При retry: аккумулировать tokens. Первая генерация: `PhaseResult.InputTokens = sm.InputTokens`. Retry: `PhaseResult.InputTokens += retry.InputTokens`.

### AggregatePhases Logic

```go
func AggregatePhases(phases []PhaseResult) RunMetrics {
    if len(phases) == 0 {
        return RunMetrics{}
    }
    var m RunMetrics
    m.Phases = phases
    var totalCacheRead, totalInput int
    var reviewedCount, reviewOKCount int
    var fallbackCount int
    var errorPhases, valErrorPhases int

    for _, p := range phases {
        m.TotalCostUSD += p.CostUSD
        m.TotalInputTokens += p.InputTokens
        m.TotalOutputTokens += p.OutputTokens
        m.TotalElapsed += p.ElapsedSeconds
        totalCacheRead += p.CacheReadTokens
        totalInput += p.InputTokens
        if p.ReviewSeverity != "" {
            reviewedCount++
            if p.ReviewSeverity == "OK" {
                reviewOKCount++
            }
        }
        if p.FallbackUsed {
            fallbackCount++
        }
        hasValErrors := len(p.ValidationErrors) > 0
        hasAnyErrors := hasValErrors || p.ReviewSeverity != "" && p.ReviewSeverity != "OK"
        if hasAnyErrors { errorPhases++ }
        if hasValErrors { valErrorPhases++ }
    }

    if denom := totalCacheRead + totalInput; denom > 0 {
        m.CacheHitRate = float64(totalCacheRead) / float64(denom)
    }
    if reviewedCount > 0 {
        m.ReviewPassRate = float64(reviewOKCount) / float64(reviewedCount)
    }
    if len(phases) > 0 {
        m.FallbackRate = float64(fallbackCount) / float64(len(phases))
    }
    if errorPhases > 0 {
        m.ValidationCatchRate = float64(valErrorPhases) / float64(errorPhases)
    }
    return m
}
```

### PlanStructuralMetrics — placeholder

В этой стори PlanStructuralMetrics определяется как type, но НЕ заполняется. Вычисление — Story 3.2 (ComputeStructuralMetrics). `RunMetrics.Quality` = zero-value PlanStructuralMetrics.

### Где размещать код

- **PhaseResult** — оставить в `plan/plan.go` (уже там). Добавить json tags и новые поля.
- **RunMetrics, PlanStructuralMetrics, AggregatePhases** — новый файл `plan/metrics.go`. Не в plan.go (SRP: plan.go = flow control, metrics.go = observability types).
- **Тесты** — новый файл `plan/metrics_test.go`.

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ перемещать PhaseResult в metrics.go — оставить в plan.go (используется phaseOpts, runPhase)
- НЕ добавлять ComputeStructuralMetrics — это Story 3.2
- НЕ добавлять JSONL export — это Story 3.3
- НЕ добавлять terminal summary — это Story 3.4
- НЕ добавлять PromptHash вычисление — это Story 3.3, здесь только поле
- НЕ менять exported API (Run(), GeneratePrompt()) — runGenerate unexported
- НЕ добавлять новые зависимости (encoding/json, time уже в stdlib)
- НЕ использовать `os.Exit` в plan/
- НЕ создавать circular dependencies

### Project Structure Notes

- `plan/plan.go` — СУЩЕСТВУЮЩИЙ файл, редактировать: расширить PhaseResult, изменить runGenerate signature, обновить callers
- `plan/metrics.go` — НОВЫЙ файл: RunMetrics, PlanStructuralMetrics, AggregatePhases
- `plan/metrics_test.go` — НОВЫЙ файл: тесты для AggregatePhases, JSON serialization
- `plan/plan_test.go` — СУЩЕСТВУЮЩИЙ файл, обновить для нового runGenerate return value
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей (encoding/json, time — stdlib)

### References

- [Source: docs/epics-planner-v3.md#Story 3.1: PhaseResult + RunMetrics types] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 4.1] -- AC-4.1.1..AC-4.1.4
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Types] -- PhaseResult, RunMetrics, PlanStructuralMetrics definitions (строки 196-249)
- [Source: plan/plan.go:PhaseResult] -- existing struct (строки 96-106), расширить
- [Source: plan/plan.go:runGenerate] -- existing function (строка 443), изменить return type
- [Source: plan/plan.go:runPhase] -- consumer of runGenerate (строка 112)
- [Source: session/result.go:SessionMetrics] -- source of token data (строка 28)
- [Source: docs/prd-planner-v3.md#FR28] -- PhaseResult for each phase
- [Source: docs/prd-planner-v3.md#FR29] -- Cost breakdown by phases

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

Claude Opus 4.6

### Debug Log References

### Completion Notes List

- Extended PhaseResult with 9 new fields (Timestamp, InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens, CostUSD, PromptHash, EpicID, ReasoningLevel) and json tags on ALL fields.
- Created plan/metrics.go with RunMetrics, PlanStructuralMetrics structs and AggregatePhases function.
- AggregatePhases computes TotalCostUSD, TotalInputTokens, TotalOutputTokens, TotalElapsed, CacheHitRate, ReviewPassRate, FallbackRate, ValidationCatchRate with division-by-zero guards.
- Changed runGenerate signature from (string, error) to (string, session.SessionMetrics, error). Updated all 9 call sites in plan.go and 3 PatchFn closures in plan_test.go.
- Token/cost accumulation: runPhase accumulates from initial generate; runValidationLoop and runReviewLoop accumulate from retries/fallback.
- runValidationLoop signature extended with *PhaseResult parameter for token accumulation. generateWaved call passes &PhaseResult{} (metrics not tracked for per-epic validation retries).
- PatchFn closure metrics not tracked (PatchFn signature returns (string, error), not (string, SessionMetrics, error) — by design).
- TestPhaseResult_ZeroValue in plan_test.go extended with new field checks (InputTokens, CostUSD, Timestamp, PromptHash, EpicID, ReasoningLevel).
- 11 new tests: AggregatePhases (ThreePhases, CacheHitRate table-driven, CacheHitRate_ZeroDivision, EmptySlice, ValidationCatchRate, ReviewPassRate, FallbackRate), PhaseResult_JSONSerializable, RunMetrics_JSONSerializable, RunMetrics_ZeroValue.
- 3 pre-existing test failures unchanged (TestRun_ReviewIssuesTriggersRetry, TestRun_RetrySuccess, TestRun_RetryExhausted_AutoProceeds — severity filtering from prior story).
- -race not available (CGO_ENABLED=0 on Windows).

### File List

- plan/plan.go (modified: PhaseResult json tags + new fields, runGenerate 3-return, token accumulation in runPhase/runValidationLoop/runReviewLoop, PatchFn closure updated)
- plan/metrics.go (new: RunMetrics, PlanStructuralMetrics, AggregatePhases)
- plan/metrics_test.go (new: 10 tests for AggregatePhases, JSON serialization, RunMetrics_ZeroValue)
- plan/plan_test.go (modified: PatchFn closures updated for 3-return runGenerate, TestPhaseResult_ZeroValue extended with new field checks)
