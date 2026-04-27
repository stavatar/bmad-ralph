# Story 31-4: Diagnostic Model Escalation (Haiku → Sonnet → Opus)

Status: drafted

## Story

Как пользователь Ralph, у которого Haiku корректно получает rich factual context (Story 31-2), но её причинный анализ всё равно пропускает корневую причину из-за ограниченной глубины рассуждения,
я хочу чтобы каждый последующий diagnostic call (`RecoveryAttempts >= 1`) **прогрессивно эскалировался** на более сильную модель (Sonnet → Opus) вдоль recovery loop'а,
И чтобы промпт **знал свой escalation tier** (так что более сильная модель критически переоценила предыдущие verdict'ы вместо anchoring),
чтобы сложные архитектурные проблемы получали прогрессивно больше интеллекта — без оплаты Opus prices за типичный 1-shot resolution.

## Контекст

### Триггер story (из Epic 31 Final v3.4)

**Принцип:** «Контекст одинаковый, рассуждение разное.» Story 31-2 даёт Haiku богатый фактический материал; если Haiku всё равно не справляется — проблема не в данных, а в **глубине causal-анализа**. Sonnet/Opus с теми же фактами могут увидеть то что Haiku пропустила. Story 31-4 ортогональна Story 31-2: 31-2 — информационная ось (`EscalationHistory`, `RecentCommits`), 31-4 — интеллектуальная ось (Haiku → Sonnet → Opus).

**Стоимостный анализ:**

| Attempt | Модель | Цена за вызов | Накопленная цена |
|---|---|---|---|
| 0 (Haiku) | claude-haiku-4-5 | ~$0.005 | $0.005 |
| 1 (Sonnet) | claude-sonnet-4-6 | ~$0.05 | $0.055 |
| 2 (Opus) | claude-opus-4-7 | ~$0.50 | $0.555 |

Worst case за 3 попытки: ~$0.55 на задачу. Без эскалации: $0.015. Дельта $0.54 на сложную задачу — приемлемо для autonomous run; большинство задач разрешается с 1-й попытки → typical cost остаётся $0.005.

### Существующее состояние HEAD `5602b78` (prior art)

**Stories 31-1, 31-2, 31-3 уже merged.** Story 31-4 building **поверх** этого foundation:

| Артефакт | File:line (HEAD `5602b78`) | Story 31-4 действие |
|---|---|---|
| `Config.DiagnosticModel string` | `config/config.go:75` | Used as base model for `DiagnosticModelForAttempt` fallback |
| Const `DefaultDiagnosticModel = "claude-haiku-4-5"` | `config/config.go:146` | Used as is |
| `applyEscalationDefaults` | `config/config.go:220-221` | Extension: новый case для `DiagnosticModelEscalation` |
| `Config.MaxRecoveryAttempts int` | `config/config.go:110` | Used для AC-2 Validate range constraint |
| `DiagnosticParams.IsEscalatedTier bool` | `runner/escalation.go:382` | **Уже существует** (Story 31-3) — Story 31-4 reads + populate symmetric |
| `DiagnosticParams.LastDiagnosticVerdict string` | `runner/escalation.go:381` | **Уже существует** (Story 31-3) — Story 31-4 переиспользует через `__LAST_VERDICT__` |
| `RunDiagnostic` | `runner/escalation.go:419-510` | Extension: `Model: cfg.DiagnosticModelForAttempt(...)` вместо `Model: cfg.DiagnosticModel`; +2 placeholders в replacement map (`__MODEL_NAME__`, `__PREVIOUS_MODEL__`); +1 `IsEscalatedTier` в TemplateData (если ещё не там) |
| `runDiagnosticAndRoute` helper | `runner/escalation.go:778+` | Extension: populate `params.ModelName` + `params.PreviousModel` через `cfg.DiagnosticModelForAttempt(taskEsc.RecoveryAttempts)` и `(taskEsc.RecoveryAttempts - 1)` |
| `prompts/diagnostic.md` | 160 строк (HEAD после Story 31-2) | Extension: добавить condition section `## Diagnostic Tier` **в начале** prompt'а (между header и `## Task Description` либо ПЕРЕД `## Diagnostic Heuristics`) |
| `session.Options.Model string` | `session/session.go:48` | Used as is — Story 31-4 устанавливает в opts уже выбранную модель |
| `actionRE` / `reasonRE` / `analysisRE` | `runner/escalation.go:41-44, 45+` | Used as is — parser не меняется в Story 31-4 |
| `TemplateData` | `config/prompt.go:29-62` | Verify: `IsEscalatedTier` поле есть либо добавить (Story 31-3 могла оставить только в DiagnosticParams; в TemplateData нужно для template render) |

### Что меняется в Story 31-4

1. **`config.Config`** — новое поле `DiagnosticModelEscalation []string`.
2. **Const + Default + applyEscalationDefaults** — новая константа `DefaultDiagnosticModelEscalation` (значение из `defaults.yaml`), default-fill case в `applyEscalationDefaults`.
3. **`config/defaults.yaml`** — новый key `diagnostic_model_escalation: [claude-sonnet-4-6, claude-opus-4-7]`.
4. **`Config.Validate`** — range check (`len <= MaxRecoveryAttempts`, no empty strings, log.Warn на short array).
5. **Helper `(cfg *Config) DiagnosticModelForAttempt(attempt int) string`** — вычисляет model по attempt index с fallback на `cfg.DiagnosticModel`.
6. **`DiagnosticParams`** — 2 новых поля (`ModelName string`, `PreviousModel string`). `IsEscalatedTier` уже есть.
7. **`runDiagnosticAndRoute` helper** — populate'ить ModelName + PreviousModel через helper'ом config'а.
8. **`RunDiagnostic` body** — заменить `Model: cfg.DiagnosticModel` на `Model: params.ModelName` (либо использовать `params.ModelName` если populated, иначе fallback). 2 новых replacement в template map.
9. **`prompts/diagnostic.md`** — новая условная секция `## Diagnostic Tier` через `{{- if .IsEscalatedTier }}`.
10. **`TemplateData`** — verify `IsEscalatedTier bool` поле добавлено (если ещё не там).
11. **Logging** — при escalated tier log Info `[diagnostic] tier=escalated attempt=N model=<name>`.

## Acceptance Criteria

### Config расширение (AC-1, AC-2, AC-3)

**AC-1:** `runner/config/config.go` — новое поле в `Config` struct (рядом с `DiagnosticModel`):
```go
// Story 31-4 (Epic 31): progressive model escalation на recovery loop.
// Empty array → escalation disabled; DiagnosticModelForAttempt всегда возвращает
// cfg.DiagnosticModel (backward compat). При len <= MaxRecoveryAttempts массив
// определяет модель для attempt 1, 2, ... в порядке индексов.
DiagnosticModelEscalation []string `yaml:"diagnostic_model_escalation"`
```

`config/defaults.yaml` (новый key):
```yaml
diagnostic_model_escalation:
  - claude-sonnet-4-6   # 2-я попытка (RecoveryAttempts=1)
  - claude-opus-4-7     # 3-я попытка (RecoveryAttempts=2)
```

`config/config.go` (новая константа в `const (...)` блоке):
```go
// Story 31-4: default escalation chain Haiku → Sonnet → Opus.
// Hand-built test Configs могут оставить nil (escalation disabled). Production
// Load заполняет через applyEscalationDefaults из defaults.yaml.
var DefaultDiagnosticModelEscalation = []string{"claude-sonnet-4-6", "claude-opus-4-7"}
```

**Замечание про `var` vs `const`:** Go не разрешает `const` для slice literal'ов; для default'а массива используем `var`. Альтернатива — функция `defaultDiagnosticModelEscalation() []string`, но `var` короче и mirrors других default'ов в файле. Drafter рекомендует `var`.

`applyEscalationDefaults` (`config/config.go:220+`) — новый case:
```go
if cfg.DiagnosticModelEscalation == nil {
    cfg.DiagnosticModelEscalation = append([]string(nil), DefaultDiagnosticModelEscalation...)
}
```
**Defensive copy** через `append([]string(nil), ...)` — защита от shared-mutation если consumer mutates Default* (тот же pattern что Story 31-2 EscalationHistory clamp).

**AC-2 (Validate):** `Config.Validate` (`config/config.go`, рядом с другими Validate cases) расширяется:
```go
// Story 31-4: validate diagnostic_model_escalation array.
if len(c.DiagnosticModelEscalation) > c.MaxRecoveryAttempts {
    return fmt.Errorf("config: validate: diagnostic_model_escalation length (%d) exceeds max_recovery_attempts (%d)",
        len(c.DiagnosticModelEscalation), c.MaxRecoveryAttempts)
}
for i, model := range c.DiagnosticModelEscalation {
    if strings.TrimSpace(model) == "" {
        return fmt.Errorf("config: validate: diagnostic_model_escalation[%d] is empty", i)
    }
}
// Soft warning: array shorter than budget-1 means late attempts reuse base model.
if len(c.DiagnosticModelEscalation) > 0 && len(c.DiagnosticModelEscalation) < c.MaxRecoveryAttempts-1 {
    // Note: log.Warn вызывается через global slog.Default() — Validate не имеет
    // Runner.logger() context. Альтернатива — return non-fatal warning через
    // отдельный mechanism (warning channel, etc.); текущий проект использует
    // slog.Default для package-level warnings.
    slog.Default().Warn("config: validate: escalation array shorter than recovery budget — late attempts will reuse base model",
        "escalation_len", len(c.DiagnosticModelEscalation),
        "max_recovery_attempts", c.MaxRecoveryAttempts,
    )
}
```

**Range table:**

| Case | Result |
|---|---|
| `len(escalation) == 0` | valid (escalation disabled, backward compat) |
| `len(escalation) == 1` | valid (1 tier; warns if MaxRecoveryAttempts >= 3) |
| `len(escalation) == 2 && MaxRecoveryAttempts == 3` | valid (matches Epic default) |
| `len(escalation) == 3 && MaxRecoveryAttempts == 3` | valid (boundary) |
| `len(escalation) == 4 && MaxRecoveryAttempts == 3` | **Validate error** (exceeds budget) |
| `escalation[i] == ""` (любой i) | **Validate error** (empty string) |
| `escalation[i] == "  "` (whitespace only) | **Validate error** (TrimSpace проверяет) |

**AC-3 (helper DiagnosticModelForAttempt):** `config/config.go` — новый method на `Config`:
```go
// DiagnosticModelForAttempt returns the diagnostic model to use for the given
// recovery attempt index. Story 31-4: implements progressive model escalation
// Haiku → Sonnet → Opus over the recovery loop.
//
// attempt=0 → cfg.DiagnosticModel (base model, e.g. Haiku for 1st diagnostic).
// attempt=1 → DiagnosticModelEscalation[0] if non-empty, else base.
// attempt=N → DiagnosticModelEscalation[N-1] if N-1 < len(escalation), else base.
//
// Negative attempt is treated as 0 (defensive — should never happen, but hand-
// built test Configs могут передать -1 для testing the fallback).
//
// Empty DiagnosticModelEscalation array → all attempts return cfg.DiagnosticModel
// (backward compat).
//
// Covered by TestConfig_DiagnosticModelForAttempt_Table.
func (cfg *Config) DiagnosticModelForAttempt(attempt int) string {
    idx := attempt - 1
    if idx >= 0 && idx < len(cfg.DiagnosticModelEscalation) {
        return cfg.DiagnosticModelEscalation[idx]
    }
    return cfg.DiagnosticModel
}
```

**Edge case attempt=-1:** `idx = -2 < 0` → falls through to `return cfg.DiagnosticModel`. Defensive; не вызывает panic.

### DiagnosticParams + populate (AC-4, AC-5, AC-6)

**AC-4 (model selection в RunDiagnostic):** `runner/escalation.go:478` (`Model: cfg.DiagnosticModel`) заменяется на model из params:
```go
opts := session.Options{
    Command:                    cfg.ClaudeCommand,
    Dir:                        cfg.ProjectRoot,
    Prompt:                     prompt,
    MaxTurns:                   2,
    Model:                      params.ModelName, // Story 31-4: populated by helper via DiagnosticModelForAttempt
    // ... остальные fields ...
}
```

**Fallback:** если `params.ModelName == ""` (например legacy callers, не использующие helper), функция остаётся compatible — `session.Options.Model = ""` означает omit `--model` flag (per session.go:48 doc-comment). В этом случае Claude использует свой default. **Drafter рекомендует** добавить guard в `RunDiagnostic`:
```go
modelName := params.ModelName
if modelName == "" {
    modelName = cfg.DiagnosticModel  // fallback to base config model
}
opts := session.Options{
    // ...
    Model: modelName,
}
```

**AC-5 (logging):** В `runDiagnosticAndRoute` (или в `RunDiagnostic` body) при `params.IsEscalatedTier == true` — log Info:
```go
log.Info("[diagnostic] tier=escalated",
    "attempt", taskEsc.RecoveryAttempts,
    "model", params.ModelName,
)
```

Размещение: в `runDiagnosticAndRoute` **до** вызова `diagFn(ctx, r.Cfg, params)` — log fires unconditionally при escalation, независимо от outcome диагностики. **Не log'ировать** на base tier (RecoveryAttempts=0) — лог содержит escalation flag, base tier — default state.

**AC-6 (DiagnosticParams +2 fields):** `runner/escalation.go:375-388` `DiagnosticParams` struct расширяется:
```go
type DiagnosticParams struct {
    // ... existing fields (Stories 31-1/31-2/31-3) ...
    LastDiagnosticVerdict string
    IsEscalatedTier       bool   // existing (Story 31-3); read by helper for tier section gate

    // Story 31-4 (Epic 31): progressive model escalation context.
    ModelName     string  // current attempt's model (e.g. "claude-sonnet-4-6") — set by helper from cfg.DiagnosticModelForAttempt(RecoveryAttempts)
    PreviousModel string  // prior attempt's model (e.g. "claude-haiku-4-5") — set by helper from cfg.DiagnosticModelForAttempt(RecoveryAttempts - 1)
}
```

**`runDiagnosticAndRoute` populate** (`escalation.go:778+`):
```go
// Story 31-4: model escalation context — current and prior attempt's model name.
modelName := r.Cfg.DiagnosticModelForAttempt(taskEsc.RecoveryAttempts)
previousModel := r.Cfg.DiagnosticModelForAttempt(taskEsc.RecoveryAttempts - 1)

// Story 31-4: log escalation tier for telemetry.
if isEscalatedTier {
    log.Info("[diagnostic] tier=escalated",
        "attempt", taskEsc.RecoveryAttempts,
        "model", modelName,
    )
}

params := DiagnosticParams{
    // ... existing fields (Stories 31-1/31-2/31-3) ...
    LastDiagnosticVerdict: lastVerdict,
    IsEscalatedTier:       isEscalatedTier,
    // Story 31-4:
    ModelName:     modelName,
    PreviousModel: previousModel,
}
```

### Prompt template extension (AC-7, AC-7.5)

**AC-7 (`## Diagnostic Tier` секция):** `runner/prompts/diagnostic.md` содержит **новую условную секцию** через `{{- if .IsEscalatedTier }}`. Размещение — **до** `## Diagnostic Heuristics`, до `## Previous Recovery Attempt`. Drafter рекомендует **в самом верху** prompt'а после `## Task Description`, чтобы tier mindset устанавливался первым.

**Конкретное место в HEAD `5602b78`:** между line 7 (`__TASK_TEXT__`) и line 8 (`{{- if .HasPreviousVerdict }}`). Новая секция:

```markdown
{{- if .IsEscalatedTier }}

## Diagnostic Tier

This is an **escalated diagnostic** (__MODEL_NAME__) — previous diagnostic
on __PREVIOUS_MODEL__ chose `__LAST_VERDICT__` and that did not resolve
the issue.

Apply your stronger reasoning capabilities to **critically re-examine** the
prior analysis. Don't anchor on the previous verdict — verify whether the
diagnosis was correct or whether a different root-cause level needs to be
addressed.

The factual context (verify_output, escalation_history, recent_commits) is
the same data the prior model received. Your edge here is **deeper causal
reasoning**, not new information.
{{- end }}
```

**Placeholder mapping:**
- `__MODEL_NAME__` → `params.ModelName` (новый replacement)
- `__PREVIOUS_MODEL__` → `params.PreviousModel` (новый replacement)
- `__LAST_VERDICT__` → `params.LastDiagnosticVerdict` (**уже existing** placeholder из Story 31-2 Previous Recovery section — переиспользуется per LOW #4 v3.4 unification, single replace в map)

**AC-7.5 (TemplateData.IsEscalatedTier):** `config/prompt.go:29-62` `TemplateData` struct verify содержит `IsEscalatedTier bool` поле; если нет — добавить:
```go
IsEscalatedTier bool // Story 31-4 (Epic 31): true when RecoveryAttempts >= 1; gates ## Diagnostic Tier section.
```

И populate в `RunDiagnostic` (`escalation.go:419-429` td block):
```go
td := config.TemplateData{
    // ... existing flags ...
    IsEscalatedTier: params.IsEscalatedTier,  // Story 31-4
}
```

И replacements:
```go
if params.IsEscalatedTier {
    if params.ModelName != "" {
        replacements["__MODEL_NAME__"] = params.ModelName
    }
    if params.PreviousModel != "" {
        replacements["__PREVIOUS_MODEL__"] = params.PreviousModel
    }
    // __LAST_VERDICT__ уже устанавливается Story 31-2 logic (line 452-454);
    // переиспользуется here. На escalated tier с empty LastDiagnosticVerdict
    // sentinel "<unknown>" уже подставлен helper'ом (Story 31-3 AC-1.5).
}
```

### Backward compat (AC-8)

**AC-8:** При `cfg.DiagnosticModelEscalation == nil` (либо empty `[]string{}`):
- `DiagnosticModelForAttempt(N)` возвращает `cfg.DiagnosticModel` для всех N.
- Helper `runDiagnosticAndRoute` populate'ит `params.ModelName = cfg.DiagnosticModel`, `params.PreviousModel = cfg.DiagnosticModel` (или `""` если RecoveryAttempts == 0 — см. ниже edge case).
- `params.IsEscalatedTier` всё равно может быть `true` если `RecoveryAttempts >= 1` (Story 31-3 logic). **Это нормально** — Tier section render'ится, но содержит тот же model name в обоих placeholder'ах. Drafter рекомендует **дополнительный guard:** не render Tier section если `params.ModelName == params.PreviousModel` (они равны при empty escalation array). Альтернативa — render с одинаковым name и принять это как valid edge case (документирует что escalation off → no tier change).

**Drafter рекомендует Variant A (guard):** Tier section renderитcя только когда **ModelName != PreviousModel**. Это закрывает edge case элегантно и не путает Haiku при escalation=off.

```go
td := config.TemplateData{
    // ...
    IsEscalatedTier: params.IsEscalatedTier && params.ModelName != params.PreviousModel,
}
```

**Edge case `RecoveryAttempts == 0`:** `DiagnosticModelForAttempt(-1) = cfg.DiagnosticModel` (defensive negative branch); `PreviousModel = cfg.DiagnosticModel = ModelName` → guard срабатывает → `IsEscalatedTier_template = false` → секция отсутствует. Корректно — на base attempt нет previous tier.

### Tests на Config (AC-9, AC-10, AC-17)

**AC-9 (`TestConfig_DiagnosticModelForAttempt_Table`):** табличный тест в `config/config_test.go`:

```go
func TestConfig_DiagnosticModelForAttempt_Table(t *testing.T) {
    base := "base-sentinel"
    escalation := []string{"tier1-sentinel", "tier2-sentinel"}
    cfg := &config.Config{
        DiagnosticModel:           base,
        DiagnosticModelEscalation: escalation,
    }
    cases := []struct{
        name    string
        attempt int
        want    string
    }{
        {"attempt 0 → base", 0, base},
        {"attempt 1 → tier1", 1, "tier1-sentinel"},
        {"attempt 2 → tier2", 2, "tier2-sentinel"},
        {"attempt 3 → fallback to base (beyond array)", 3, base},
        {"attempt -1 → fallback (defensive)", -1, base},
    }
    for _, tc := range cases {
        t.Run(tc.name, func(t *testing.T) {
            got := cfg.DiagnosticModelForAttempt(tc.attempt)
            if got != tc.want {
                t.Errorf("DiagnosticModelForAttempt(%d) = %q, want %q", tc.attempt, got, tc.want)
            }
        })
    }
}

// Дополнительный test для empty escalation array.
func TestConfig_DiagnosticModelForAttempt_EmptyArray(t *testing.T) {
    cfg := &config.Config{DiagnosticModel: "base-sentinel", DiagnosticModelEscalation: nil}
    for _, attempt := range []int{0, 1, 2, 3} {
        if got := cfg.DiagnosticModelForAttempt(attempt); got != "base-sentinel" {
            t.Errorf("attempt=%d, got=%q, want base-sentinel (empty array)", attempt, got)
        }
    }
}
```

**AC-10 (`TestConfig_Validate_DiagnosticModelEscalation`):** табличный:

| Sub-test | escalation array | MaxRecoveryAttempts | Expected |
|---|---|---|---|
| empty array | `nil` | 3 | valid |
| 1 element | `[a]` | 3 | valid (warn logged через AC-17) |
| 2 elements | `[a, b]` | 3 | valid |
| 3 elements (boundary) | `[a, b, c]` | 3 | valid |
| 4 elements (exceeds) | `[a, b, c, d]` | 3 | **Validate error** + `"length (4) exceeds max_recovery_attempts (3)"` |
| empty string at index 0 | `["", "b"]` | 3 | **Validate error** + `"diagnostic_model_escalation[0] is empty"` |
| whitespace-only at index 1 | `[a, "   "]` | 3 | **Validate error** + `"diagnostic_model_escalation[1] is empty"` (TrimSpace) |

**AC-17 (`TestConfig_Validate_EscalationShorterThanBudget_LogsWarn`):** `MaxRecoveryAttempts=3, escalation=[tier1]` (length 1, budget-1=2). Verify:
- Validate проходит (no error).
- log capture (через slog test handler) содержит запись с message `escalation array shorter than recovery budget`.

**Реализация log capture в тесте:** установить `slog.SetDefault(slog.New(testHandler))` в test setup, capture log records через test handler. Pattern уже используется проектом (verify через grep `slog.New` в существующих тестах).

### Tests на model selection (AC-11)

**AC-11 (sentinel-based assertions per test-mocks-infra.md Story D.4 retro):** все 4 теста используют **sentinel strings**, НЕ hardcoded production model names:

```go
const (
    baseModelSentinel  = "base-sentinel"
    tier1ModelSentinel = "tier1-sentinel"
    tier2ModelSentinel = "tier2-sentinel"
)
```

**`TestRunDiagnostic_FirstAttempt_UsesBaseModel`:** `taskEsc.RecoveryAttempts=0`, `cfg.DiagnosticModel=baseModelSentinel`, `cfg.DiagnosticModelEscalation=[tier1, tier2]`. Mock-Claude scenario через `testutil.SetupMockClaude`. После `r.runDiagnosticAndRoute(...)`:
- `testutil.ReadInvocationArgs` (existing helper) возвращает args; verify:
  - `strings.Contains(args, "--model "+baseModelSentinel)` == true
  - `strings.Contains(args, tier1ModelSentinel)` == false (negative — base НЕ должен contain'ить escalation tier'ы)
  - `strings.Contains(args, tier2ModelSentinel)` == false

**`TestRunDiagnostic_SecondAttempt_UsesTier1`:** `RecoveryAttempts=1` → args содержат `--model tier1-sentinel`, не содержат `base-sentinel` либо `tier2-sentinel`.

**`TestRunDiagnostic_ThirdAttempt_UsesTier2`:** `RecoveryAttempts=2` → args содержат `--model tier2-sentinel`.

**`TestRunDiagnostic_BeyondArrayLength_FallsBackToBase`:** `RecoveryAttempts=3` (beyond `len(escalation)=2`) → args содержат `--model base-sentinel`. Закрывает defensive fallback path (Epic AC-9 row 4).

### Tests на prompt template (AC-12, AC-13, AC-14)

**AC-12 (`TestPrompt_Diagnostic_TierSection_FirstAttempt_Absent`):** `params.IsEscalatedTier=false` → rendered prompt **НЕ содержит** substring `## Diagnostic Tier`. Verify:
- `strings.Contains(prompt, "## Diagnostic Tier")` == false
- `strings.Contains(prompt, "critically re-examine")` == false
- `strings.Contains(prompt, "Don't anchor")` == false

**AC-13 (`TestPrompt_Diagnostic_TierSection_EscalatedAttempt_Present`):** `params.IsEscalatedTier=true`, `ModelName="tier1-sentinel"`, `PreviousModel="base-sentinel"`, `LastDiagnosticVerdict="rewrite"`. Verify:
- `strings.Contains(prompt, "## Diagnostic Tier")` == true
- `strings.Contains(prompt, "critically re-examine")` == true
- `strings.Contains(prompt, "Don't anchor")` == true
- `strings.Contains(prompt, "tier1-sentinel")` == true (ModelName placeholder substituted)
- `strings.Contains(prompt, "base-sentinel")` == true (PreviousModel substituted)
- `strings.Contains(prompt, "`rewrite`")` == true (LastDiagnosticVerdict substituted; placeholder использует backticks в template)

**AC-14 (`TestPrompt_Diagnostic_TierSection_EmptyVerdict_FallbackRendered`):** `params.IsEscalatedTier=true`, `LastDiagnosticVerdict=""` → handler `runDiagnosticAndRoute` подставляет `<unknown>` через Story 31-3 AC-1.5 sentinel logic. Verify:
- `strings.Contains(prompt, "## Diagnostic Tier")` == true
- `strings.Contains(prompt, "chose `<unknown>`")` == true (sentinel rendered)
- Render не падает (no template error).

**Important** — AC-14 верифицирует **integration**: helper устанавливает sentinel в `params.LastDiagnosticVerdict`, потом template render использует `__LAST_VERDICT__` placeholder который подставляет `<unknown>`. Закрывает Story 31-3 AC-1.5 hand-off.

### Tests на backward compat + integration (AC-15, AC-16)

**AC-15 (`TestRunDiagnostic_EmptyEscalation_BackwardCompat`):** `cfg.DiagnosticModelEscalation=[]` (либо `nil`), `taskEsc.RecoveryAttempts=2`. После `runDiagnosticAndRoute`:
- `params.ModelName == cfg.DiagnosticModel` (helper fallback).
- `params.PreviousModel == cfg.DiagnosticModel` (helper fallback на attempt-1=1, тоже out of empty array).
- `params.IsEscalatedTier_template` (после guard ModelName != PreviousModel) == false → секция `## Diagnostic Tier` отсутствует.
- Mock-Claude args содержат `--model <cfg.DiagnosticModel>`.

**AC-16 (`TestRunDiagnostic_EscalationLogged`):** `taskEsc.RecoveryAttempts=1`, `cfg.DiagnosticModelEscalation=[tier1-sentinel, tier2-sentinel]`. После `runDiagnosticAndRoute`:
- log capture содержит запись с message `[diagnostic] tier=escalated` И атрибутом `model=tier1-sentinel` (либо attribute `attempt=1`).

### Build/test green (AC-18)

**AC-18:** `go build ./...`, `go vet ./...`, `go test ./... -count=1` — все 8+ пакетов PASS.

## Tasks / Subtasks

- [ ] **T1 (read prior art):**
  - `config/config.go:75` — `DiagnosticModel` field (base reference).
  - `config/config.go:146` — `DefaultDiagnosticModel` const.
  - `config/config.go:220-221` — `applyEscalationDefaults` (extension target).
  - `config/config.go` Validate body — для добавления нового case.
  - `config/defaults.yaml` — full file (для placement нового key).
  - `runner/escalation.go:375-388` — `DiagnosticParams` struct (extension target; `IsEscalatedTier`/`LastDiagnosticVerdict` уже есть).
  - `runner/escalation.go:419-510` — `RunDiagnostic` body (Model: cfg... → params.ModelName; +2 placeholders; td.IsEscalatedTier).
  - `runner/escalation.go:778+` — `runDiagnosticAndRoute` (populate point для ModelName/PreviousModel + escalation log).
  - `runner/prompts/diagnostic.md` — full file (160 строк после Story 31-2; placement новой Tier section).
  - `config/prompt.go:29-62` — `TemplateData` struct (verify IsEscalatedTier; добавить если нет).
  - `session/session.go:48` — `Options.Model` (для понимания --model wiring).
  - `runner/escalation_test.go` или `runner/prompt_test.go` — для placement новых тестов.

- [ ] **T2 (Config field + defaults.yaml + const):**
  - `config/config.go`: добавить field `DiagnosticModelEscalation []string` с yaml tag.
  - `config/config.go`: добавить `var DefaultDiagnosticModelEscalation = []string{...}`.
  - `config/defaults.yaml`: добавить key `diagnostic_model_escalation: [...]`.
  - `applyEscalationDefaults`: defensive copy default'а в `cfg.DiagnosticModelEscalation` если nil.

- [ ] **T3 (Validate):** Расширить `Config.Validate` блоком из AC-2 (length check + empty string check + warn-log на short array).

- [ ] **T4 (DiagnosticModelForAttempt helper):** Реализовать `(cfg *Config) DiagnosticModelForAttempt(attempt int) string` per AC-3 spec.

- [ ] **T5 (DiagnosticParams +2 fields):** Расширить `runner/escalation.go:375-388` двумя новыми полями (`ModelName`, `PreviousModel`). Doc-comments с Story 31-4 reference.

- [ ] **T6 (TemplateData.IsEscalatedTier):** Verify в `config/prompt.go:29-62` есть `IsEscalatedTier bool`; если нет — добавить.

- [ ] **T7 (runDiagnosticAndRoute populate):** Расширить `runner/escalation.go:778+` populate'ом `params.ModelName` + `params.PreviousModel` через `cfg.DiagnosticModelForAttempt(...)`. Добавить escalation log при `isEscalatedTier`.

- [ ] **T8 (RunDiagnostic body update):**
  - Заменить `Model: cfg.DiagnosticModel` на `Model: modelName` (с fallback guard).
  - Добавить `IsEscalatedTier: params.IsEscalatedTier && params.ModelName != params.PreviousModel` в TemplateData populate.
  - Добавить 2 новых replacements (`__MODEL_NAME__`, `__PREVIOUS_MODEL__`) gated by `IsEscalatedTier && non-empty values`.

- [ ] **T9 (prompt template):** Добавить условную секцию `## Diagnostic Tier` в `runner/prompts/diagnostic.md` через `{{- if .IsEscalatedTier }}`. Размещение — между line 7 (после `__TASK_TEXT__`) и line 8 (`## Previous Recovery Attempt`). Tier section должна рендериться **первой** среди conditional sections.

- [ ] **T10 (config tests AC-9, AC-10, AC-17):**
  - `TestConfig_DiagnosticModelForAttempt_Table` (5 sub-cases).
  - `TestConfig_DiagnosticModelForAttempt_EmptyArray` (4 attempt values × empty array).
  - `TestConfig_Validate_DiagnosticModelEscalation` (7 sub-cases).
  - `TestConfig_Validate_EscalationShorterThanBudget_LogsWarn` (slog capture).

- [ ] **T11 (model-selection tests AC-11):** 4 теста с sentinel-based assertions:
  - `TestRunDiagnostic_FirstAttempt_UsesBaseModel`.
  - `TestRunDiagnostic_SecondAttempt_UsesTier1`.
  - `TestRunDiagnostic_ThirdAttempt_UsesTier2`.
  - `TestRunDiagnostic_BeyondArrayLength_FallsBackToBase`.

- [ ] **T12 (prompt tests AC-12, AC-13, AC-14):** 3 теста:
  - `TestPrompt_Diagnostic_TierSection_FirstAttempt_Absent`.
  - `TestPrompt_Diagnostic_TierSection_EscalatedAttempt_Present` (5+ substring assertions).
  - `TestPrompt_Diagnostic_TierSection_EmptyVerdict_FallbackRendered` (sentinel rendering).

- [ ] **T13 (backward compat + escalation logged AC-15, AC-16):**
  - `TestRunDiagnostic_EmptyEscalation_BackwardCompat`.
  - `TestRunDiagnostic_EscalationLogged` (slog capture для `tier=escalated`).

- [ ] **T14 (toolchain green AC-18):** `go build/vet/test ./... -count=1`. Финальный grep audit:
  - `grep -c "DiagnosticModelEscalation" config/config.go` → **≥3** (struct field + var Default + applyDefaults).
  - `grep -c "DiagnosticModelForAttempt" config/config.go` → **≥1** (declaration).
  - `grep -c "DiagnosticModelForAttempt" runner/escalation.go` → **≥1** (call в helper'е).
  - `grep -c "diagnostic_model_escalation" config/defaults.yaml` → **1**.
  - `grep -c "## Diagnostic Tier" runner/prompts/diagnostic.md` → **1**.
  - `grep -c "__MODEL_NAME__" runner/prompts/diagnostic.md` → **1**.
  - `grep -c "__PREVIOUS_MODEL__" runner/prompts/diagnostic.md` → **1**.
  - `grep -c "tier=escalated" runner/escalation.go` → **1** (log message).

## Dev Notes

### Принцип «Контекст одинаковый, рассуждение разное»

Story 31-4 ортогональна Story 31-2: 31-2 даёт **информационную** ось (`EscalationHistory`, `RecentCommits`, `LastDiagnosticVerdict`); 31-4 — **интеллектуальную** ось (Haiku → Sonnet → Opus). Вместе они работают мультипликативно: первая попытка — дёшево (Haiku $0.005) с богатым контекстом; если не сработало — больше интеллекта над тем же контекстом.

Ключевая фраза в `## Diagnostic Tier` секции: **«Your edge here is deeper causal reasoning, not new information.»** Это явно говорит Sonnet/Opus что новых фактов в prompt'е нет — выигрыш в reasoning depth.

### Anti-anchoring instruction — почему важна

Более мощные модели (Sonnet, Opus) имеют тенденцию **соглашаться с предыдущим рассуждением** если оно выглядит разумно. Без явного приглашения пересмотреть, Sonnet/Opus могут просто подтвердить вердикт Haiku и потратить токены впустую. Прямая инструкция «**Don't anchor on the previous verdict**» снижает этот bias.

Test AC-13 verify'ит что substring `Don't anchor` присутствует в rendered prompt'е — drift protection (если future edit удалит фразу — тест упадёт).

### Placeholder unification — `__LAST_VERDICT__` (LOW #4 v3.4)

Story 31-2 уже добавила placeholder `__LAST_VERDICT__` для `## Previous Recovery Attempt` секции. Story 31-4 **переиспользует** тот же placeholder для `## Diagnostic Tier` секции — единое имя в template, единый replace в map. **Преимущества:**
1. **DRY** — нет дублирующих replacement'ов (`__LAST_VERDICT_2__` и т.п.).
2. **Consistency** — Haiku/Sonnet/Opus видят одно и то же значение в обоих местах.
3. **No prefix-overlap risk** — если бы был отдельный placeholder с другим именем, можно было бы случайно substitute partial-match (e.g. `__LAST_V__` подmatch'ил бы `__LAST_VERDICT__`).

Sentinel `<unknown>` (Story 31-3 AC-1.5) автоматически распространяется на обе секции — если `LastDiagnosticVerdict == ""` на escalated tier, both sections show `<unknown>`. Симметрично + correct.

### Backward compat guard в TemplateData

`IsEscalatedTier_template = params.IsEscalatedTier && params.ModelName != params.PreviousModel` — guard против render Tier section'а когда escalation array пустой/disabled, но `RecoveryAttempts >= 1`. В этом случае `ModelName == PreviousModel == cfg.DiagnosticModel` (оба fallback'нули на base) → guard срабатывает → секция отсутствует.

**Альтернатива:** render section с одинаковым model name в обоих placeholder'ах. Это **valid edge case** (документирует что escalation off → no tier change), но **сбивает с толку** — Haiku читает «escalated diagnostic on Haiku — previous diagnostic on Haiku» и не понимает что отличается. Drafter рекомендует guard.

### Helper composition — не вызывать друг друга

- `applyRecoveryReset` (Story 31-1) — counter increment + DiagnosticDone reset + persist.
- `runDiagnosticAndRoute` (Story 31-3) — diagnostic + telemetry + verdict routing.
- `DiagnosticModelForAttempt` (Story 31-4) — pure config helper, без side effects.

Story 31-4 helper'ом единственный consumer — `runDiagnosticAndRoute` (внутри populate'а params). Никакого расширения composition rules; helper'ы НЕ вызывают друг друга, как и в предыдущих stories.

### Validate warning — slog.Default vs runner.logger

`Config.Validate` — package-level функция без `Runner` receiver, не имеет `r.logger()` access. Drafter рекомендует `slog.Default().Warn(...)` (mirrors LoadEscalationState migration log из Story 31-1). Альтернатива — return non-fatal warning через отдельный mechanism (warning channel в Validate result), но это breaking change на сигнатуре + over-engineering для one warning.

Test AC-17 capture'ит warn через установку `slog.SetDefault(slog.New(testHandler))` в test setup. Pattern existing в проекте (verify через grep `slog.New` в существующих тестах либо использовать Test-recommended pattern).

### `defaultDiagnosticModelEscalation` — `var` не `const`

Go не разрешает `const` для slice literal'ов — `var DefaultDiagnosticModelEscalation = []string{...}` единственный канонический способ. **Drafter recommends defensive copy** через `append([]string(nil), DefaultDiagnosticModelEscalation...)` в `applyEscalationDefaults` — защита от shared-mutation если consumer (тест либо callsite) mutates `Default*` слайс. Тот же pattern используется Story 31-2 `EscalationHistory` clamp.

### Composition order для conditional sections в diagnostic.md

После Story 31-2 + Story 31-4 prompt содержит **4** conditional sections в порядке (top-down):
1. **`## Diagnostic Tier`** (Story 31-4) — gates `{{- if .IsEscalatedTier }}` — задаёт mindset escalation.
2. **`## Previous Recovery Attempt`** (Story 31-2) — gates `{{- if .HasPreviousVerdict }}` — фактическая память previous verdict.
3. **`## Escalation History`** (Story 31-2) — gates `{{- if .HasEscalationHistory }}` — telemetry trail.
4. **`## Recent Commits for This Task`** (Story 31-2) — gates `{{- if .HasRecentCommits }}` — git evidence.

**Затем** existing 31-2 sections: Diagnostic Heuristics, Anti-pattern, Output Format. Order **критичен** — Tier section должна быть **первой** чтобы установить escalation mindset до того как Haiku/Sonnet/Opus читает остальное.

**Drafter рекомендует developer'у:** проверить что Story 31-2 секции в HEAD `5602b78` ранятся **после** новой Tier section. Если HEAD имеет sections в другом порядке, может потребоваться lightweight rearrangement (Move new Tier section к самому верху).

### Order of Implementation — Phase 4

Per Epic spec: Story 31-4 — **последняя** в эпике, после Story 31-2. Запрет параллели 31-2 ↔ 31-4 (оба редактируют `prompts/diagnostic.md` и `DiagnosticParams` struct). Story 31-2 уже merged (`5602b78`); Story 31-4 building **поверх** без conflict'а.

## Testing Plan

### Unit tests (~13 functions)

| Test name | File | Maps to AC |
|---|---|---|
| `TestConfig_DiagnosticModelForAttempt_Table` | `config/config_test.go` | AC-9 (5 sub-cases) |
| `TestConfig_DiagnosticModelForAttempt_EmptyArray` | `config/config_test.go` | AC-9 (negative — empty array) |
| `TestConfig_Validate_DiagnosticModelEscalation` | `config/config_test.go` | AC-10 (7 sub-cases табличный) |
| `TestConfig_Validate_EscalationShorterThanBudget_LogsWarn` | `config/config_test.go` | AC-17 (slog capture) |
| `TestRunDiagnostic_FirstAttempt_UsesBaseModel` | `runner/escalation_test.go` | AC-11 (sentinel positive + negative) |
| `TestRunDiagnostic_SecondAttempt_UsesTier1` | `runner/escalation_test.go` | AC-11 |
| `TestRunDiagnostic_ThirdAttempt_UsesTier2` | `runner/escalation_test.go` | AC-11 |
| `TestRunDiagnostic_BeyondArrayLength_FallsBackToBase` | `runner/escalation_test.go` | AC-11 (defensive fallback) |
| `TestPrompt_Diagnostic_TierSection_FirstAttempt_Absent` | `runner/escalation_test.go` или `prompt_test.go` | AC-12 |
| `TestPrompt_Diagnostic_TierSection_EscalatedAttempt_Present` | как AC-12 | AC-13 (5+ substring) |
| `TestPrompt_Diagnostic_TierSection_EmptyVerdict_FallbackRendered` | как AC-12 | AC-14 (sentinel render) |
| `TestRunDiagnostic_EmptyEscalation_BackwardCompat` | `runner/escalation_test.go` | AC-15 |
| `TestRunDiagnostic_EscalationLogged` | `runner/escalation_test.go` | AC-16 (slog capture) |

### Regression / sanity gates

- All Story 31-2 tests PASS unchanged (template additions не ломают existing assertions).
- All Story 31-3 tests PASS unchanged (helper signature не меняется; populate расширен).
- All Story 31-1 tests PASS unchanged.
- Existing Validate tests PASS (новый case не ломает others).

### Symmetric assertions

- AC-12 / AC-13 — symmetric pair: empty IsEscalatedTier → no section / true → section с placeholders.
- AC-13 / AC-14 — sentinel coverage: real verdict / sentinel `<unknown>` оба render корректно.
- AC-9 first attempt / AC-9 beyond array — boundary symmetry: attempt < 1 fallback / attempt >= len(escalation) fallback.
- AC-11 positive (`--model tier1-sentinel` present) / AC-11 negative (other tier'ы absent) — symmetric для каждого attempt.

### Production code claim verification

Reviewer обязан **открыть файлы** и независимо подтвердить (HEAD после patch'а):

1. `grep -n "DiagnosticModelEscalation" config/config.go` → **≥3 hits** (struct field + var Default + applyEscalationDefaults).
2. `grep -n "DiagnosticModelForAttempt" config/config.go` → **1 hit** (declaration).
3. `grep -n "DiagnosticModelForAttempt" runner/escalation.go` → **≥1 hit** (call в runDiagnosticAndRoute).
4. `grep -n "diagnostic_model_escalation" config/defaults.yaml` → **1**.
5. `grep -n "## Diagnostic Tier" runner/prompts/diagnostic.md` → **1**.
6. `grep -n "__MODEL_NAME__\|__PREVIOUS_MODEL__" runner/prompts/diagnostic.md` → **2** (по одному каждого placeholder'а).
7. `grep -n "tier=escalated" runner/escalation.go` → **1** (log message).
8. `runner/prompts/diagnostic.md` line 7 (`__TASK_TEXT__`) → следующий блок **должен быть** `{{- if .IsEscalatedTier }}` (Tier section ПЕРЕД Previous Recovery section).
9. `params.ModelName != params.PreviousModel` guard в TemplateData populate.
10. **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS.

## References

- [Source: docs/epics/epic-31-diagnostic-recovery-stories.md#Story 31-4] — canonical AC-1..AC-18.
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md] — Final v3.4 design doc (Story 31-4 cost analysis + synergy с Story 31-2).
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md#v3.3 Patch summary] — NEW #5 placeholder unification rationale.
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md#v3.4 Patch summary] — LOW #4 `__LAST_VERDICT__` consolidation, anti-anchoring instruction.
- [Source: HEAD `5602b78`] — Story 31-2 merged (Phase 3 done; Phase 4 ready to start).
- [Source: docs/sprint-artifacts/31-1-reset-flag-recovery-counter.md] — Story 31-1 spec (foundation).
- [Source: docs/sprint-artifacts/31-2-rich-context-heuristics.md] — Story 31-2 spec (LastDiagnosticVerdict + IsEscalatedTier hand-off).
- [Source: docs/sprint-artifacts/31-3-stuck-symmetric.md] — Story 31-3 spec (runDiagnosticAndRoute helper + sentinel `<unknown>`).
- [Source: docs/sprint-artifacts/30-1-sub-agent-prompts-external-references.md] — Pattern для story-spec структуры.
- [Source: config/config.go:75, 110, 146, 220-221] — DiagnosticModel/MaxRecoveryAttempts/DefaultDiagnosticModel/applyEscalationDefaults.
- [Source: runner/escalation.go:375-388] — DiagnosticParams struct (extension target; IsEscalatedTier/LastDiagnosticVerdict уже existing).
- [Source: runner/escalation.go:419-510] — RunDiagnostic body (Model assignment + replacements + TemplateData).
- [Source: runner/escalation.go:778+] — runDiagnosticAndRoute helper (populate point).
- [Source: runner/prompts/diagnostic.md] — current 160-line prompt с Story 31-2 sections.
- [Source: config/prompt.go:29-62] — TemplateData struct.
- [Source: session/session.go:48] — Options.Model field semantic.
- [Source: .claude/rules/test-mocks-infra.md] — sentinel-based assertions Story D.4 retro («Model-selection sentinels in mock tests»).
- [Source: .claude/rules/test-templates-review.md] — template testing patterns.
- [Source: .claude/rules/code-quality-patterns.md] — defensive copy, helper composition.
- [Source: .claude/rules/test-naming-structure.md] — Test naming convention.
- [Source: CLAUDE.md#Architecture Rules] — Dependency direction, Config parsed once / passed by pointer.
- [Source: memory/feedback_atomic_commits_per_story.md] — Atomic commits + clean-checkout build verification.

### Prerequisites

- **Story 31-1 ОБЯЗАТЕЛЬНО merged** (HEAD `29b1ac7`) — `RecoveryAttempts` поле, `MaxRecoveryAttempts` config, economic guard.
- **Story 31-3 ОБЯЗАТЕЛЬНО merged** (HEAD `5fd360a`) — `runDiagnosticAndRoute` helper (populate point), `IsEscalatedTier` уже в DiagnosticParams.
- **Story 31-2 ОБЯЗАТЕЛЬНО merged** (HEAD `5602b78`) — `__LAST_VERDICT__` placeholder для unification, prompt sections для composition order, DiagnosticParams Story 31-2 fields.

### Downstream impact

Story 31-4 — **последняя** в Epic 31. Никаких downstream stories.

После Story 31-4 закрыт production incident на codeLearnPlatform 2026-04-27 целиком:
1. **Одноразовая диагностика** — Story 31-1 (DiagnosticDone reset + economic guard).
2. **Без фактического контекста** — Story 31-2 (rich context).
3. **Прескриптивные правила** — Story 31-2 (Heuristics + Anti-pattern).
4. **STUCK без диагностики** — Story 31-3 (runDiagnosticAndRoute symmetric).
5. **Limited reasoning depth** — Story 31-4 (Sonnet → Opus escalation).

### Production code change estimate

| Файл | Изменения | Объём |
|---|---|---|
| `config/config.go` | +1 struct field + 1 var Default + applyEscalationDefaults case + Validate block + DiagnosticModelForAttempt method | ~+30 строк |
| `config/defaults.yaml` | +3 строки (key + 2 array elements) | +3 |
| `config/prompt.go` | +1 IsEscalatedTier bool field (если ещё не в TemplateData) | +1-2 |
| `runner/escalation.go` | DiagnosticParams +2 fields; runDiagnosticAndRoute populate (+5 lines: model selection + log + 2 fields); RunDiagnostic Model: → params.ModelName; TemplateData populate; +2 replacements | ~+15 |
| `runner/prompts/diagnostic.md` | +14 строк новой Tier section (between line 7 и line 8 текущего файла) | +14 |
| `config/config_test.go` | 4 новых теста (DiagnosticModelForAttempt + Validate × 2 + EmptyArray) | ~+150 |
| `runner/escalation_test.go` | 9 новых тестов (4 model selection + 3 prompt + 2 backward/log) | ~+200 |

**Total estimate:** ~65 строк production (Go) + 14 строк markdown + ~350 строк tests.
