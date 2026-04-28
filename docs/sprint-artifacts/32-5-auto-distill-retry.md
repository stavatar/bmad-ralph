# Story 32-5: Auto-distill at run start budget headroom + ordering audit

Status: Draft → Validation

## Story

Как ралф, запускающийся со startup'а с LEARNINGS.md в OverBudget состоянии (>200 lines), я хочу что auto-distill **гарантированно** компрессировал файл до бюджета, ретрая с stricter compression target если первая попытка вернула ещё OverBudget результат — чтобы избежать каскада 193 needs-formatting WARN'ов после старта (наблюдалось в production smoke-test 2026-04-27 codeLearnPlatform). Если оба ретрая failед — log ERROR с детальной диагностикой, но run continues (не halt).

## Контекст

### Триггер story (Bug H-2)

Production smoke-test 2026-04-27: 1 случай — auto-distill at run start вернул LEARNINGS.md ≥225 lines на бюджет 200 lines. ValidateDistillation криterion 1 (budget exceeded) fail'ил → defer'ed `RestoreDistillationBackups` восстановил предыдущий файл (≥225 lines, тот же overbudget) → caller log'ит `WARN auto-distill at run start failed, continuing` → run продолжается. Затем 193 каскада `Entry saved [needs-formatting]` WARN'ов потому что LEARNINGS.md остался overbudget на всю сессию.

**Severity HIGH→MEDIUM понижено в Epic v2.1:**
- 1 случай за 2-часовой smoke-run.
- Каскад 193 WARN'ов закрывается отдельно через **Story 32-6 (needs-formatting dedup)** — это шум, не функциональный сбой.
- Story 32-5 фокус: гарантировать distill convergence, не lose budget guarantees.

### Существующий код (verified HEAD `feat/epic9-alt`)

`runner/knowledge_distill.go:808 AutoDistill`:
```go
// Pipeline: backup → read → scope → prompt → session → parse → validate → write → metrics → index.
func AutoDistill(ctx context.Context, cfg *config.Config, state *DistillState) error {
    // ... Step 1: read learnings ...
    // Step 2: backup + defer restore
    // ... Steps 3-7: scope, prompt, execute, parse ...
    // Step 8: ValidateDistillation (3 criteria)
    if err := ValidateDistillation(output, string(learningsContent), cfg.LearningsBudget); err != nil {
        return err // already wrapped
    }
    // ... Steps 9-13: write, metrics, index ...
    return nil
}
```

**Структура текущая — линейная, без retry.** Validate fail → return → defer triggers `RestoreDistillationBackups` → `Backups restored` log на `runner/knowledge_distill.go:217`.

### `ValidateDistillation` — 3 criteria (verified HEAD)

`runner/knowledge_distill.go:670-711`:
1. **Criterion 1: Budget guard** — `lines > budgetLimit` (line 672-676): `fmt.Errorf("runner: distill: validate: criterion 1: budget exceeded (%d > %d lines): %w", lines, budgetLimit, ErrValidationFailed)`.
2. **Criterion 2: Entry count preservation** — `oldEntries > 0 && newEntries == 0` (line 695-698): zero entries в выходе при non-empty input.
3. **Criterion 3: [needs-formatting] count guard** — `newNF > oldNF` (line 705-708): tag count не должен увеличиваться.

**Note:** doc-comment на line 664-668 описывает criteria, **но criterion 2 описан как "Citation preservation >= 80%"** — это **stale doc-comment** (impl уже использует entry count preservation после рефактора). Story 32-5 AC-4 требует sync doc-comment с реальной impl.

### Distill prompt — hardcoded compression target

`runner/prompts/distill.md:1-5`:
```markdown
You are a knowledge compression agent. Your task is to distill LEARNINGS.md into categorized, scoped rule files.

## Compression Target

Compress to <= 100 lines (50% of budget). Remove stale entries, merge duplicates, fix formatting issues.
```

**Текущий target hardcoded `<= 100 lines (50% of budget)`** — НЕ параметр. Stricter retry требует параметризации через placeholder в prompt template:
- `__COMPRESSION_TARGET_LINES__` (e.g. `100` для default, `80` для retry).
- `__COMPRESSION_TARGET_PCT__` (e.g. `50` для default, `40` для retry).

Альтернатива: **hardcoded retry constant** `RetryDistillTargetPct = 80` (= 80% от LearningsBudget = 160 lines на бюджете 200), + **параметризовать prompt** через placeholder. AC-1 описывает 80% retry target.

### Caller `runner/runner.go:1466-1477`

```go
if r.DistillFn != nil {
    log.Info("auto-distill triggered at run start (over budget)",
        "lines", fmt.Sprintf("%d/%d", budgetStatus.Lines, budgetStatus.Limit),
    )
    if distillErr := AutoDistill(ctx, r.Cfg, &DistillState{}); distillErr != nil {
        log.Warn("auto-distill at run start failed, continuing",
            "error", distillErr.Error(),
        )
    }
}
```

**Текущий log level — Warn**, message generic `"auto-distill at run start failed, continuing"`. Story 32-5 AC-2 расширяет это до **Error** с detailed diagnostic.

### Существующие инварианты (не ломать)

- `AutoDistill` сигнатура `(ctx, cfg, state) error` — НЕ меняем (caller compatibility).
- `ValidateDistillation` сигнатура `(output, oldContent, budgetLimit) error` — НЕ меняем (single criterion-failure return preserved).
- `defer RestoreDistillationBackups` (line 825-832) поведение — backup всегда восстанавливается на **любом** error пути, включая retry неудачу.
- `LogLevelError` уже существует на `runner/log.go:26` (Story 32-0) — Story 32-5 использует `log.Error(...)` без расширения log infrastructure.
- Prompt template additions — backward-compatible: existing single-call test'ы передают default placeholders, behavior identical.

## Acceptance Criteria

### Структурные изменения (AC-1..AC-4)

**AC-1 (retry с stricter target):** В `runner/knowledge_distill.go:AutoDistill` пайплайн расширяется retry-loop'ом:

```go
const (
    // DefaultDistillTargetPct is the default compression target as a
    // percentage of LearningsBudget — 50% (= 100 lines на budget=200).
    // Story 6 baseline; passed to distill prompt as __COMPRESSION_TARGET_PCT__.
    DefaultDistillTargetPct = 50
    // RetryDistillTargetPct is the stricter compression target on retry —
    // 80% of LearningsBudget = 160 lines on budget=200. Story 32-5 (Bug H-2):
    // when first attempt returns output that itself exceeds budget,
    // re-prompt with stricter target to give Claude headroom for accurate
    // line counting (LLM line counting often off by 5-15%).
    RetryDistillTargetPct = 80
    // MaxDistillAttempts is the budget for AutoDistill retry loop — 2 means
    // one initial attempt plus one stricter retry. Story 32-5: balance
    // between distill convergence and run-start latency budget (~30s typical
    // distill = 60s worst case for 2 attempts).
    MaxDistillAttempts = 2
)
```

Изменённый `AutoDistill` body (Steps 5-8 заменяются retry-loop):

```go
// Step 5-8 replaced by retry loop (Story 32-5).
var output *DistillOutput
var lastValidateErr error
for attempt := 1; attempt <= MaxDistillAttempts; attempt++ {
    targetPct := DefaultDistillTargetPct
    if attempt > 1 {
        targetPct = RetryDistillTargetPct
        log.Printf("auto-distill: retry attempt %d/%d with stricter target %d%% (= %d lines)",
            attempt, MaxDistillAttempts, targetPct, cfg.LearningsBudget*targetPct/100)
    }

    // Step 5 (per-attempt): assemble prompt with target placeholder
    prompt, promptErr := config.AssemblePrompt(
        distillTemplate,
        config.TemplateData{},
        map[string]string{
            "__LEARNINGS_CONTENT__":       string(learningsContent),
            "__SCOPE_HINTS__":             scopeHints,
            "__EXISTING_RULES__":          existingRules,
            "__COMPRESSION_TARGET_PCT__":  fmt.Sprintf("%d", targetPct),
            "__COMPRESSION_TARGET_LINES__": fmt.Sprintf("%d", cfg.LearningsBudget*targetPct/100),
        },
    )
    if promptErr != nil {
        return fmt.Errorf("runner: distill: assemble prompt: %w", promptErr)
    }

    // Step 6 (per-attempt): execute with timeout
    timeout := time.Duration(cfg.DistillTimeout) * time.Second
    timeoutCtx, cancel := context.WithTimeout(ctx, timeout)
    raw, execErr := session.Execute(timeoutCtx, opts(prompt))
    cancel()
    if execErr != nil {
        if errors.Is(timeoutCtx.Err(), context.DeadlineExceeded) {
            return fmt.Errorf("runner: distill: execute: timeout after %ds: %w", cfg.DistillTimeout, execErr)
        }
        return fmt.Errorf("runner: distill: execute: %w", execErr)
    }

    // Step 7 (per-attempt): parse
    parsedOutput, parseErr := ParseDistillOutput(string(raw.Stdout))
    if parseErr != nil {
        return parseErr
    }

    // Step 8 (per-attempt): validate
    validateErr := ValidateDistillation(parsedOutput, string(learningsContent), cfg.LearningsBudget)
    if validateErr == nil {
        // Validation passed on attempt N — proceed with output.
        output = parsedOutput
        break
    }

    // Validation failed — record error for potential ERROR log on final fail.
    lastValidateErr = validateErr

    // Only retry on Criterion 1 (budget exceeded) — other criteria (zero
    // entries, [needs-formatting] increase) won't improve with stricter
    // target. Returns immediately on non-budget failures.
    if !strings.Contains(validateErr.Error(), "criterion 1: budget exceeded") {
        return validateErr
    }

    // Continue to next iteration if attempts remain.
}

if output == nil {
    // All attempts exhausted on Criterion 1 (budget). Return wrapped error
    // for caller to log at ERROR level with detailed diagnostic.
    return fmt.Errorf("runner: distill: budget exhausted after %d attempts: %w",
        MaxDistillAttempts, lastValidateErr)
}

// Step 9 onwards (write, metrics, index) — unchanged
```

**Note in spec:** AC-1 retry **только** на Criterion 1 (budget exceeded). Criterion 2 (zero entries) и Criterion 3 ([needs-formatting] count) — фундаментальные logic-ошибки в LLM output, retry с stricter target их не исправит (наоборот, более агрессивная компрессия может усугубить). Эти crит fail'ы возвращают error на первом же attempt'е.

**AC-1b (extract opts builder helper):** Текущий `session.Options{...}` literal на line 862-869 повторяется в retry loop. Extract `func distillSessionOpts(cfg *config.Config, prompt string) session.Options` для DRY:

```go
// distillSessionOpts builds session options for distill execution.
// Extracted from inline literal (Story 32-5) for retry loop reuse.
func distillSessionOpts(cfg *config.Config, prompt string) session.Options {
    return session.Options{
        Command:                    cfg.ClaudeCommand,
        Dir:                        cfg.ProjectRoot,
        Prompt:                     prompt,
        MaxTurns:                   0,
        OutputJSON:                 false,
        DangerouslySkipPermissions: true,
    }
}
```

**AC-2 (caller ERROR log на двойной неудаче):** В `runner/runner.go:1466-1477` caller расширяется detailed diagnostic. Старый Warn:
```go
log.Warn("auto-distill at run start failed, continuing", "error", distillErr.Error())
```
Заменён на conditional Error/Warn:
```go
if errors.Is(distillErr, ErrDistillBudgetExhausted) {
    log.Error("auto-distill at run start failed: budget exhausted after retries",
        "error", distillErr.Error(),
        "current_lines", fmt.Sprintf("%d", budgetStatus.Lines),
        "budget_limit", fmt.Sprintf("%d", budgetStatus.Limit),
        "retry_target_pct", fmt.Sprintf("%d", RetryDistillTargetPct),
    )
} else {
    log.Warn("auto-distill at run start failed, continuing", "error", distillErr.Error())
}
```

**AC-2b (sentinel ErrDistillBudgetExhausted):** В `runner/knowledge_distill.go` объявлена sentinel error:
```go
// ErrDistillBudgetExhausted is returned by AutoDistill when all retry
// attempts (MaxDistillAttempts) failed Criterion 1 (budget exceeded).
// Caller logs at ERROR level with detailed diagnostic. Story 32-5.
var ErrDistillBudgetExhausted = errors.New("distill budget exhausted after retries")
```
Расположение: рядом с `ErrValidationFailed` (если есть в `runner/knowledge_distill.go` — verifier перепроверит точную line).

Wrap пути:
- `AutoDistill` финальный error path: `fmt.Errorf("runner: distill: budget exhausted after %d attempts: %w", MaxDistillAttempts, ErrDistillBudgetExhausted)` (на возврате из retry loop).
- Inner ValidateDistillation error остаётся в chain через `errors.Is`/`errors.Unwrap` если нужен caller'у — chained через `lastValidateErr` saved в loop.

**Adjustment to AC-1 retry block:** финальный return меняется на:
```go
return fmt.Errorf("runner: distill: budget exhausted after %d attempts (last_validate=%v): %w",
    MaxDistillAttempts, lastValidateErr, ErrDistillBudgetExhausted)
```
`%v` для `lastValidateErr` (читаемый текст с подробностями criterion 1 line counts), `%w` для `ErrDistillBudgetExhausted` (sentinel propagation).

**AC-3 (ordering audit — caller-side restore + structured log):** В HEAD текущая последовательность fail-path:
1. AutoDistill returns error (line 887).
2. defer внутри AutoDistill (line 830) triggers `RestoreDistillationBackups`, который пишет `fmt.Fprintf(os.Stderr, "Backups restored\n")` (line 217) — **unstructured** stderr write, обходит RunLogger.
3. Caller (runner.go:1473) после получения error пишет `log.Warn(...)` через RunLogger в **structured** stderr log.

**Проблема:** mixing unstructured `fmt.Fprintf(os.Stderr, ...)` с structured logger output создаёт ordering surprise: stderr buffer flushing может interleave с RunLogger output, в результате `Backups restored` появляется **до** `validation failed` в логе (наблюдение из smoke-test).

**AC-3 fix (Variant B — caller-side ordering):** **Никаких signature changes.** Переработать ordering на стороне вызывающего:

1. **Удалить unstructured write** на `runner/knowledge_distill.go:217` — заменить на silent restore (без `fmt.Fprintf`). `RestoreDistillationBackups` становится pure file-restore без log side-effect'а.
2. **Удалить `defer RestoreDistillationBackups(...)`** из `AutoDistill` (line 825-832) — distill становится pure compute, без implicit side-effect управления backup'ами.
3. **Caller `runner/runner.go:1473`** делает explicit restore + structured log в правильном порядке:

```go
// runner/runner.go:1466-1490 (caller block, обновлённый)
if r.DistillFn != nil {
    log.Info("auto-distill triggered at run start (over budget)",
        "lines", fmt.Sprintf("%d/%d", budgetStatus.Lines, budgetStatus.Limit),
    )
    if distillErr := AutoDistill(ctx, r.Cfg, &DistillState{}); distillErr != nil {
        // Story 32-5 AC-3: explicit caller-side restore + structured log
        // for deterministic ordering (validation failed → restore → caller WARN/ERROR).
        if errors.Is(distillErr, ErrDistillBudgetExhausted) {
            log.Error("auto-distill at run start failed: budget exhausted after retries",
                "error", distillErr.Error(),
                "current_lines", fmt.Sprintf("%d", budgetStatus.Lines),
                "budget_limit", fmt.Sprintf("%d", budgetStatus.Limit),
                "retry_target_pct", fmt.Sprintf("%d", RetryDistillTargetPct),
            )
        } else {
            log.Warn("auto-distill at run start failed, continuing", "error", distillErr.Error())
        }
        // Restore explicitly after error log (deterministic order).
        if restoreErr := RestoreDistillationBackups(r.Cfg.ProjectRoot); restoreErr != nil {
            log.Warn("distill backup restore failed", "error", restoreErr.Error())
        } else {
            log.Info("distill backups restored")
        }
    }
}
```

**Result ordering** — все через RunLogger, детерминистический порядок:
1. AutoDistill returns wrapped error (no stderr side-effect).
2. Caller log.Error/Warn о distill failure.
3. Caller invokes RestoreDistillationBackups (pure restore, no side-effect).
4. Caller log.Info "distill backups restored" (или log.Warn если restore fail'нул).

**Trade-off (зафиксирован в Dev Notes Decision #4):** AutoDistill теряет defer-on-panic guarantee — если внутри AutoDistill происходит panic (а не error return), backups не восстановятся автоматически. Mitigation:
- В impl AutoDistill **нет panic точек** (только `return err` paths). Все error pathways покрыты caller-side restore.
- Если в будущем появятся panic-prone changes — caller может добавить `defer` в `runner.go:1473` block (обернуть AutoDistill+restore блок в anonymous function с defer recover).
- Pattern parallels existing Go convention: package-level helpers — pure compute; orchestration (включая cleanup ordering) — caller's responsibility.

**Migration scope (Variant B):** **0 callsite migrations** для production code (все signatures preserved). Изменения только в:
- `runner/knowledge_distill.go:217` — удалить `fmt.Fprintf(os.Stderr, "Backups restored\n")`.
- `runner/knowledge_distill.go:825-832` — удалить `defer RestoreDistillationBackups(...)` block + `backupRestored` flag.
- `runner/knowledge_distill.go:909` — удалить `backupRestored = true` строку (commit succeeded path).
- `runner/runner.go:1466-1490` — расширить caller block (~15 строк replacement).

**AC-4 (Validate doc-comment sync):** `runner/knowledge_distill.go:664-668` doc-comment обновляется чтобы criterion 2 описывал реальную impl (entry count preservation, не "Citation preservation >= 80%"):

```go
// ValidateDistillation checks 3 criteria on distillation output (v6 simplified):
//  1. Budget guard: total lines in CompressedLearnings <= budgetLimit.
//  2. Non-zero entries when source non-empty: when oldContent contains ≥1
//     "## " header, the output must contain ≥1 "## " header. Guards against
//     Claude returning empty or near-empty output. Citation exact-match was
//     REMOVED in earlier refactor because distill legitimately rewrites/merges
//     citations.
//  3. [needs-formatting] count guard: tag count must not increase — distill
//     instructed to fix [needs-formatting] entries (Instruction #3), so topic
//     names may change but tag count must monotonically decrease or stay equal.
//
// Returns nil if all pass. Returns error wrapped with criterion number AND
// ErrValidationFailed sentinel for caller's errors.Is detection.
//
// Story 32-5: only Criterion 1 failure triggers AutoDistill retry — others
// indicate fundamental LLM output issues that won't improve with stricter target.
func ValidateDistillation(output *DistillOutput, oldContent string, budgetLimit int) error
```

### Distill prompt параметризация (AC-4b)

**AC-4b:** `runner/prompts/distill.md:1-5` Compression Target секция параметризуется:
```markdown
## Compression Target

Compress to <= __COMPRESSION_TARGET_LINES__ lines (__COMPRESSION_TARGET_PCT__% of budget). Remove stale entries, merge duplicates, fix formatting issues.
```

Это backward compatible — `AssemblePrompt` validates ВСЕ placeholders заполняются (`config/prompt.go` `missingkey=error` semantics, see `.claude/rules/test-templates-review.md`). AutoDistill всегда передаёт оба placeholder'а (default или retry value).

### Тесты (AC-5..AC-6)

**AC-5 (retry succeeds на 2nd attempt):** `TestAutoDistill_RetryOnBudgetExceeded`:
```go
// Setup:
//   - cfg.LearningsBudget = 200
//   - LEARNINGS.md fixture: 250 lines (over budget)
//   - Mock-Claude scenario:
//       - Step 1 (default target): returns output 225 lines (criterion 1 fail)
//       - Step 2 (retry target): returns output 195 lines (within budget)
//   - State: empty DistillState
//
// Action: err := AutoDistill(ctx, cfg, state)
//
// Assertions:
//   - err == nil (eventual success)
//   - LEARNINGS.md содержит 195-line output (от 2nd attempt)
//   - Mock invocation count == 2 (первый attempt + retry)
//   - Mock второго prompt'а содержит "<= 160 lines (80% of budget)"
//   - Mock первого prompt'а содержит "<= 100 lines (50% of budget)"
//   - Backups remain restored == false (commit succeeded на 2-м attempt)
```

**AC-5b (retry stops при non-budget criterion):** `TestAutoDistill_RetryStopsOnNonBudgetCriterion`:
```go
// Setup: Mock первый attempt returns output passing budget but failing
// criterion 2 (zero entries). Should NOT retry — return immediately.
//
// Assertions:
//   - err != nil
//   - errors.Is(err, ErrValidationFailed) == true
//   - Mock invocation count == 1 (no retry)
//   - errors.Is(err, ErrDistillBudgetExhausted) == false
```

**AC-6 (двойная retry неудача — ERROR + continue):** `TestAutoDistill_TwoRetriesFail`:
```go
// Setup:
//   - cfg.LearningsBudget = 200
//   - LEARNINGS.md: 250 lines
//   - Mock-Claude:
//       - Step 1 (default): 225 lines (criterion 1 fail)
//       - Step 2 (retry): 220 lines (criterion 1 fail)
//
// Action: err := AutoDistill(ctx, cfg, state)
//
// Assertions:
//   - err != nil
//   - errors.Is(err, ErrDistillBudgetExhausted) == true
//   - errors.Is(err, ErrValidationFailed) == true (chained через lastValidateErr)
//   - err.Error() contains "after 2 attempts"
//   - err.Error() contains "criterion 1: budget exceeded" (from chained lastValidateErr)
//   - LEARNINGS.md restored to original (250 lines, defer'ed restore)
//   - Mock invocation count == 2
//   - **No panic, no halt** — function returns gracefully.
```

**AC-6b (caller ERROR log path):** `TestRunner_StartupDistill_BudgetExhausted_LogsError` — integration на caller side:
```go
// Setup:
//   - r.DistillFn возвращает sentinel ErrDistillBudgetExhausted-wrapped error.
//   - budgetStatus.OverBudget = true (трafficная ситуация).
//
// Action: r.Execute(ctx) (или соответствующий entry-point с auto-distill triggering)
//
// Assertions:
//   - Logger captured ERROR (level == LogLevelError) с message "auto-distill at run start failed: budget exhausted after retries"
//   - log fields: error, current_lines, budget_limit, retry_target_pct
//   - Run continues (Execute returns без halt'а; не panic).
```

**Note for tests:** mock-Claude scenario для distill — нестандартный (use existing test infrastructure из `coverage_external_test.go:97+` и `knowledge_distill_test.go:1207+`). Существующие тесты дают паттерн: `testutil.SetupMockClaude` с custom JSONL returning specific stdout.

### Production verification (AC-7)

**AC-7 (production verification):** Следующий smoke-test после деплоя 32-5:
1. `grep -c "auto-distill at run start failed" ralph-stderr.log` — может быть 0 (если retry helps) или ≥1 ERROR (если budget action genuinely needed).
2. `grep -c "auto-distill: retry attempt 2/2 with stricter target" ralph-stderr.log` — telemetry: сколько раз retry triggered. ≥0.
3. **Главный критерий:** на следующем OverBudget startup'е — distilled file ≤budget после AutoDistill завершения. Caskада 193 needs-formatting WARN'ов нет (отделённо закроется Story 32-6).

## Tasks / Subtasks

- [ ] **T1 (read prior art):**
  - `runner/knowledge_distill.go:805-932` — `AutoDistill` целиком (текущий pipeline).
  - `runner/knowledge_distill.go:664-711` — `ValidateDistillation` (3 criteria + stale doc-comment).
  - `runner/knowledge_distill.go:185-219` — `RestoreDistillationBackups` (точка AC-3 fix `fmt.Fprintf` → log.Info).
  - `runner/runner.go:1466-1477` — caller (точка AC-2 fix Warn → Error).
  - `runner/log.go:14-27` — LogLevel enum (Error existing per Story 32-0).
  - `runner/prompts/distill.md:1-5` — Compression Target (точка AC-4b параметризации).
  - `runner/knowledge_distill_test.go:1207+` — existing TimeoutError test (паттерн для mock).
  - `runner/coverage_external_test.go:97-220` — existing AutoDistill happy-path tests.
  - `config/prompt.go` `missingkey=error` semantics — AC-4b backward compat.
  - `.claude/rules/test-error-patterns.md` — sentinel via `errors.Is`, multi-layer wrap testing.
  - `.claude/rules/test-templates-review.md` — placeholder validation tests.

- [ ] **T2 (constants + sentinel):** В `runner/knowledge_distill.go`:
  - Добавить `DefaultDistillTargetPct = 50`, `RetryDistillTargetPct = 80`, `MaxDistillAttempts = 2` константы (рядом с `beginMarker`/`endMarker` блоком, line 39-42).
  - Добавить `var ErrDistillBudgetExhausted = errors.New("distill budget exhausted after retries")` рядом с существующими sentinels (verifier найдёт `ErrValidationFailed`).
  - Doc-comment'ы по AC-1 / AC-2b.

- [ ] **T3 (AutoDistill retry loop):** Переработать `AutoDistill` body Steps 5-8 в retry loop per AC-1. Сохранить Steps 1-4 (read, backup, scope read) и Steps 9-13 (write, metrics, index) идентично. Извлечь `distillSessionOpts` helper (AC-1b).

- [ ] **T4 (distill prompt параметризация):** В `runner/prompts/distill.md` line 5 заменить hardcoded `<= 100 lines (50% of budget)` на placeholder'ы `<= __COMPRESSION_TARGET_LINES__ lines (__COMPRESSION_TARGET_PCT__% of budget)`.

- [ ] **T5 (caller-side ordering refactor — Variant B):** **Никаких signature changes.** Изменения per AC-3:

  | # | File | Line(s) | Действие |
  |---|---|---|---|
  | 1 | `runner/knowledge_distill.go` | 217 | Удалить `fmt.Fprintf(os.Stderr, "Backups restored\n")` — restore становится silent (только file rename'ы). |
  | 2 | `runner/knowledge_distill.go` | 825-832 | Удалить `defer func() { if !backupRestored { _ = RestoreDistillationBackups(...) } }()` block + `backupRestored := false` declaration. |
  | 3 | `runner/knowledge_distill.go` | 909 | Удалить `backupRestored = true` строку (commit succeeded path). |
  | 4 | `runner/runner.go` | 1466-1490 | Расширить caller block: conditional ERROR/WARN log + explicit `RestoreDistillationBackups` call + `log.Info("distill backups restored")`. См. AC-3 code listing. |

  **AutoDistill сигнатура НЕ меняется** (`(ctx, cfg, state) error` сохраняется). `RestoreDistillationBackups(projectRoot string) error` сигнатура НЕ меняется. **0 callsite migrations** в test files — все existing tests AutoDistill / RestoreDistillationBackups продолжают компилироваться и PASS без adapt'а сигнатуры.

- [ ] **T6 (caller ERROR log на runner/runner.go:1473):** Per AC-2 — расширить вызов условным Error/Warn через `errors.Is(distillErr, ErrDistillBudgetExhausted)`.

- [ ] **T7 (Validate doc-comment sync):** Per AC-4 — обновить doc-comment `runner/knowledge_distill.go:664-668` под реальную impl (criterion 2 = entry count preservation, не citation preservation).

- [ ] **T8 (тесты — 4 функции):**
  - `TestAutoDistill_RetryOnBudgetExceeded` (AC-5) — `runner/knowledge_distill_test.go`.
  - `TestAutoDistill_RetryStopsOnNonBudgetCriterion` (AC-5b) — `runner/knowledge_distill_test.go`.
  - `TestAutoDistill_TwoRetriesFail` (AC-6) — `runner/knowledge_distill_test.go`.
  - `TestRunner_StartupDistill_BudgetExhausted_LogsError` (AC-6b) — `runner/runner_test.go` (или соответствующий integration test file).

- [ ] **T9 (toolchain green):**
  - `go build ./...` clean.
  - `go vet ./...` clean.
  - `gofmt -l runner/` empty.
  - `go test ./runner/... -run TestAutoDistill -count=1` PASS.
  - `go test ./runner/... -count=1` PASS.
  - **Финальный grep audit:**
    - `grep -c "MaxDistillAttempts" runner/knowledge_distill.go` → **≥3** (const + body + doc-comment).
    - `grep -c "ErrDistillBudgetExhausted" runner/knowledge_distill.go runner/runner.go` → **≥3** (declaration + AutoDistill wrap + caller errors.Is).
    - `grep -c "RetryDistillTargetPct" runner/knowledge_distill.go` → **≥2** (const + body usage).
    - `grep -c "__COMPRESSION_TARGET_LINES__\|__COMPRESSION_TARGET_PCT__" runner/prompts/distill.md runner/knowledge_distill.go` → **≥4** (2 placeholders × markdown + Go).
    - `grep -c "fmt.Fprintf(os.Stderr.*Backups restored" runner/knowledge_distill.go` → **0** (заменён на log.Info per AC-3).
  - **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS до атомарного коммита.

## Dev Notes

### Why retry only on Criterion 1

**Rationale:** Stricter compression target помогает Claude генерировать более compact output → меньше lines → выше шанс пройти budget guard.

Но Criterion 2 (zero entries) и Criterion 3 ([needs-formatting] count increased) — **fundamental output issues** не связанные с size:
- Zero entries: Claude вернул empty или near-empty output — это либо prompt mis-understanding либо session crash. Stricter target усугубит (more aggressive compression → ещё более empty output).
- [needs-formatting] count increase: Claude добавил new tags вместо fix existing — это logic ошибка, retry с тем же prompt не поможет.

Возвращаем error на первом же fail для не-budget criteria.

### Why 80% target на retry, не 60% или 50%

Production observation: смок-test'е fail случай выдал 225 lines на бюджет 200 — overshoot ~12%. LLM line-counting accuracy типично ±10-15%.

- **60% target** (= 120 lines на бюджете 200) — слишком aggressive, теряем полезное знание.
- **80% target** (= 160 lines) — даёт LLM headroom 20% от бюджета для inaccuracy. Разумный balance.
- **70% target** (= 140 lines) — альтернатива; выбран 80% потому что ближе к existing 50% baseline (меньше disruption распределения entries по размерам).

### Why MaxDistillAttempts = 2, не 3

- Каждая попытка ~30s real-time (Claude session round-trip).
- 2 attempts = 60s worst case latency at run start. Acceptable.
- 3 attempts = 90s — слишком долго для startup. Если 2 attempts not enough, проблема в LLM logic, не в размере target.

### Caller ERROR vs WARN level rationale

Текущий `WARN auto-distill at run start failed, continuing` — uniform для **всех** distill failures. После Story 32-5:
- Budget exhausted после retries → ERROR (это серьёзная degradation observability — каскад needs-formatting WARN'ов будет следовать).
- Other failures (timeout, parse error, criterion 2/3) → WARN (transient, может improve на следующем запуске).

Различение через `errors.Is(err, ErrDistillBudgetExhausted)`.

### Decision #4 (Variant B): caller-side ordering, no signature changes

Текущий код `runner/knowledge_distill.go:217`:
```go
fmt.Fprintf(os.Stderr, "Backups restored\n")
```

Это unstructured stderr write — НЕ через RunLogger → НЕ синхронизирован с structured log buffer. Может появиться before или after structured WARN/ERROR в captured output.

**Rejected alternative (Variant A — был в spec v2):** расширить `RestoreDistillationBackups` сигнатуру `+log *RunLogger` параметром (по pattern Story 32-0 RunVerifyCommand). Это требует 16 callsite migrations (включая `AutoDistill` сигнатуру для defer access + 5+ test files). Scope inflation непропорционален MEDIUM severity story.

**Accepted (Variant B — текущий spec v3):** Caller-side ordering без signature changes:
- Удалить `defer RestoreDistillationBackups(...)` из `AutoDistill` (становится pure compute).
- Удалить `fmt.Fprintf(os.Stderr, "Backups restored\n")` из `RestoreDistillationBackups` (становится silent file-restore).
- Caller `runner/runner.go:1473` делает explicit restore + structured log в детерминистическом порядке.

**Преимущества Variant B:**
- 0 callsite migrations production code.
- 0 test file adapt'ов (signatures preserved).
- RunLogger timestamps гарантируют deterministic ordering без signature surgery.
- Pattern parallels existing Go convention: package-level helpers — pure compute; orchestration cleanup — caller responsibility.

**Trade-off:** AutoDistill теряет defer-on-panic guarantee. Mitigation:
- Impl AutoDistill **не имеет panic точек** (только `return err` paths) — все paths покрыты caller-side restore.
- Если future changes введут panic-prone code — caller может добавить `defer` в `runner.go:1473` block (обернуть в anonymous function с defer-recover).
- Trade-off pure semantic: defer-on-panic теряем (low-probability scenario), gain — 0 callsite migrations + чище architecture.

### Atomic commit

Story 32-5 = ОДИН commit. Все 5 файлов в одном:
- `runner/knowledge_distill.go` (+ retry loop + constants + sentinel + opts helper + Validate doc-comment; **удаление** defer block + backupRestored flag + fmt.Fprintf "Backups restored").
- `runner/knowledge_distill_test.go` (+3 теста).
- `runner/runner.go` (caller ERROR log на :1473).
- `runner/runner_test.go` (+1 test для AC-6b).
- `runner/prompts/distill.md` (parameterize target).

Без всех частей: AC-4b prompt без AC-1 retry → retry call использует stale prompt (no `__COMPRESSION_TARGET_*__`) → AssemblePrompt failed `missingkey=error`.

**Reviewer обязан** перед PASS: clean-checkout build verification.

## Testing Plan

### Unit tests (3 функции в knowledge_distill_test.go)

| Test name | File | Maps to AC |
|---|---|---|
| `TestAutoDistill_RetryOnBudgetExceeded` | `runner/knowledge_distill_test.go` | AC-5 |
| `TestAutoDistill_RetryStopsOnNonBudgetCriterion` | `runner/knowledge_distill_test.go` | AC-5b |
| `TestAutoDistill_TwoRetriesFail` | `runner/knowledge_distill_test.go` | AC-6 |

### Integration test (1 функция в runner_test.go)

| Test name | File | Maps to AC |
|---|---|---|
| `TestRunner_StartupDistill_BudgetExhausted_LogsError` | `runner/runner_test.go` | AC-6b |

### Naming convention

- `TestAutoDistill_<Scenario>` — function-level (existing pattern).
- `TestRunner_StartupDistill_<Scenario>` — Method=Runner.Execute / startup phase.

### Symmetric assertions

- AC-5 / AC-6: retry succeeds / retry fails (positive vs negative path).
- AC-5 / AC-5b: budget retry triggered / non-budget retry NOT triggered.
- AC-6 / AC-6b: distill-side error wrap / caller-side log level routing.

### Regression / sanity gates

- `go test ./runner/... -run TestAutoDistill -count=1` — existing tests на `AutoDistill` (timeout, missing learnings, parse error, happy path) PASS.
  - **Adapt notice:** existing tests могут потребовать обновлёния если использовали single-iteration assumptions. Mock-Claude должен возвращать valid output на FIRST step (не fail criterion 1) для legacy happy-path сохранности.
- `go test ./runner/... -run TestValidateDistillation -count=1` — existing tests на `ValidateDistillation` PASS (logic не изменена, только doc-comment).
- `go test ./runner/... -run TestRunner -count=1` — existing tests на runner startup PASS.

### Adapt notice для existing tests

**Variant B (caller-side ordering) — 0 signature migrations.** Все existing test callsite'ы `AutoDistill(...)` и `RestoreDistillationBackups(...)` продолжают компилироваться без adapt'а. Сигнатуры сохранены идентичными HEAD.

**Семантические adapt'ы (только новое поведение):**

| File:line | Action |
|---|---|
| `runner/coverage_external_test.go:97+` (4-5 функций existing AutoDistill happy-path tests) | Mock-Claude должен возвращать valid output на **первый** step (legacy happy-path semantics). Если test fixture провоцирует criterion 1 fail (output >budget) — Story 32-5 retry trigger'нётся; нужно либо обновить fixture (output ≤budget на первом attempt), либо добавить step #2 в mock scenario. |
| `runner/knowledge_distill_test.go:1207` (`TestAutoDistill_TimeoutError`) | Без изменений — timeout error path orthogonal к retry. |
| `runner/knowledge_distill_test.go:1042, :1094` (RestoreDistillationBackups callsite'ы) | Без изменений — сигнатура helper'а identical, removal of `fmt.Fprintf` invisible для test callsite'ов. |

**Backup ordering adapt:** Если existing test проверяет `Backups restored\n` substring в captured stderr (через `os.Pipe`-based capture pattern в `coverage_external_test.go`) — assertion остаётся valid через captured RunLogger output, но **формат сообщения** изменился: `"Backups restored\n"` (unstructured) → `INFO ... distill backups restored` (structured RunLogger format). Тесты захватывающие RunLogger output получают новое сообщение; тесты захватывающие raw stderr через `os.Pipe` после Story 32-5 НЕ найдут оригинальный substring `"Backups restored"` в stderr — они должны быть adapt'нуты на новый log channel. **Verifier перепроверит** наличие таких pipe-capture'ов в existing AutoDistill tests.

### Production code claim verification (per Story D.5 + Epic 29+30 retro)

Reviewer обязан **открыть файлы** и независимо подтвердить:
1. `grep -n "MaxDistillAttempts" runner/knowledge_distill.go` → 1 const + 1 body usage.
2. `grep -n "ErrDistillBudgetExhausted" runner/knowledge_distill.go runner/runner.go` → declaration + 2 use-sites (wrap + errors.Is).
3. `grep -n "fmt.Fprintf(os.Stderr.*Backups restored" runner/knowledge_distill.go` → **0** (removed entirely per AC-3 Variant B; structured log moved to caller `runner/runner.go:1473`).
3a. `grep -n "defer.*RestoreDistillationBackups" runner/knowledge_distill.go` → **0** (defer block removed; explicit caller-side restore replaces it).
3b. `grep -n "RestoreDistillationBackups" runner/runner.go` → **1** (explicit call в caller block после WARN/ERROR log).
3c. `grep -n "log.Info.*distill backups restored" runner/runner.go` → **1** (structured log на caller-стороне).
4. `runner/prompts/distill.md:5` содержит `__COMPRESSION_TARGET_LINES__` И `__COMPRESSION_TARGET_PCT__` placeholders (НЕ hardcoded `100` / `50%`).
5. `runner/runner.go:1473` callsite — conditional Error/Warn через `errors.Is(distillErr, ErrDistillBudgetExhausted)`.
6. `runner/knowledge_distill.go:664-668 ValidateDistillation` doc-comment — criterion 2 описывает entry count preservation (НЕ citation preservation).
7. **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS.

## Existing implementation status

**Status:** **NOT IMPLEMENTED** — Story 32-5 ещё не реализована в HEAD `feat/epic9-alt`. Verification:
- `runner/knowledge_distill.go` НЕ содержит `MaxDistillAttempts`, `RetryDistillTargetPct`, `ErrDistillBudgetExhausted` (`grep -c` → **0**).
- `runner/knowledge_distill.go:808 AutoDistill` — линейный pipeline без retry.
- `runner/knowledge_distill.go:217` — `fmt.Fprintf(os.Stderr, "Backups restored\n")` (НЕ structured log).
- `runner/prompts/distill.md:5` — hardcoded `<= 100 lines (50% of budget)`.
- `runner/runner.go:1473` — uniform `log.Warn(...)` для всех distill failures.
- `ValidateDistillation` doc-comment (line 664-668) — stale "Citation preservation >= 80%" описание.

Story 32-5 — **MEDIUM** (понижено HIGH→MEDIUM в Epic v2.1) task Эпика 32, независимая.

## References

- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Story 32-5] — canonical AC-1..AC-7.
- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Bug H-2] — root cause (AutoDistill returns overbudget, ordering confusion).
- [Source: docs/sprint-artifacts/32-4-jsonl-scanner-buffer.md] — pattern story-spec структуры.
- [Source: docs/sprint-artifacts/32-0-stderr-capture-foundation.md] — pattern для package-level helper расширения с `log *RunLogger` параметром (RunVerifyCommand, gitShow).
- [Source: runner/knowledge_distill.go:805-932] — `AutoDistill` declaration.
- [Source: runner/knowledge_distill.go:664-711] — `ValidateDistillation` (3 criteria).
- [Source: runner/knowledge_distill.go:185-219] — `RestoreDistillationBackups` (точка AC-3).
- [Source: runner/runner.go:1466-1477] — caller (точка AC-2).
- [Source: runner/log.go:14-27] — LogLevel enum (Error existing).
- [Source: runner/prompts/distill.md:1-5] — Compression Target (точка AC-4b).
- [Source: .claude/rules/test-error-patterns.md] — sentinel errors через `errors.Is`, multi-layer wrap.
- [Source: .claude/rules/test-templates-review.md] — placeholder validation tests, `missingkey=error`.
- [Source: .claude/rules/code-quality-patterns.md#Story 4.3] — error wrapping consistency.
- [Source: memory/feedback_atomic_commits_per_story.md] — Atomic commit per story; clean-checkout build verification.

### Prerequisites

- Никаких prerequisite stories. Story 32-5 независима (Story 32-0 уже merged для structured log access).

### Downstream impact

- **Story 32-6 (needs-formatting dedup):** Story 32-5 уменьшает rate каскада needs-formatting WARN'ов через гарантию distill convergence; Story 32-6 dedup'ует оставшиеся.
- **Story 32-8 (parser skip headers):** independent — orthogonal LEARNINGS lifecycle concerns.
- **Эпик 6 distill core:** retry mechanism — defensive layer над existing distill pipeline. Existing distill semantics (Backup/Validate/Commit/Index) сохранены.
- **Production observability:** ERROR log на budget exhausted — clear signal что нужно human attention (raise budget, manual cleanup, или другое).

### Production code change actual (estimated, Variant B caller-side ordering)

| Файл | Изменения | Estimate |
|---|---|---|
| `runner/knowledge_distill.go` | + 3 константы + 1 sentinel + retry loop в AutoDistill + Validate doc-comment + opts helper. **Удаление:** `defer RestoreDistillationBackups` + `backupRestored` flag block (line 825-832) + `fmt.Fprintf(os.Stderr, "Backups restored\n")` (line 217) + `backupRestored = true` (line 909). Сигнатуры `AutoDistill` и `RestoreDistillationBackups` НЕ меняются. | +60 / -15 |
| `runner/knowledge_distill_test.go` | 3 новых теста | +180 |
| `runner/runner.go` | caller block: ERROR/WARN routing + explicit RestoreDistillationBackups + log.Info "distill backups restored" | +20 / -3 |
| `runner/runner_test.go` | 1 integration test | +60 |
| `runner/prompts/distill.md` | 1 line параметризация | +1 / -1 |

**Total estimate:** ~260 строк добавлено, ~20 модифицировано, **1 атомарный commit**. Variant B сократил scope с ~340/25 (Variant A) до ~260/20 — на ~30% меньше за счёт удаления signature migration burden.
