# Story 32-1: Поправка контекстного окна для `[1m]` моделей

Status: Draft → Validation

## Story

Как разработчик ралфа, эксплуатирующий ralph на моделях `claude-opus-4-7[1m]` / `claude-sonnet-4-6[1m]` (с расширенным окном 1M токенов), я хочу чтобы runner использовал реальное окно 1M токенов, а не 200K возвращаемое CLI Claude Code в `modelUsage[*].contextWindow`. Сейчас CLI возвращает `200000` (видимо, базовое значение модели — суффикс `[1m]` обрабатывается отдельно), runner считает fill относительно 200K, попадает в Story 30-3 R-1 guard (`HighFillPctThreshold`) и **блокирует чистое ревью**, переводя его в Failed. Это **функциональный bug**, не только шум в логах — каждое реально-чистое review с ~17% fill от 1M (≈85% от 200K) теряется.

## Контекст

### Триггер story

Production smoke-test 2026-04-27 на codeLearnPlatform: 39 повторов `context_window=200000` в логах для модели `claude-opus-4-7[1m]` + 15 ложноположительных ERROR'ов `exceeds critical threshold`. R-1 guard на `runner/runner.go:361-374` (Story 30-3) проверяет `fillPct > rc.Cfg.HighFillPctThreshold` и сбрасывает `outcome.Clean = false; outcome.Failed = true; outcome.HighFillPctBlocked = true` — каждое такое срабатывание (≥98% execute-сессий потенциально подвержены при использовании `[1m]` моделей) превращает чистое review в провал.

### Существующее состояние (HEAD `feat/epic9-alt`)

`runner/context.go` уже **существует** (276 строк) и содержит:
- `DefaultContextWindow = 1000000` (`runner/context.go:23`) — fallback для случаев когда `metrics.ContextWindow == 0`. Doc-comment: «Set to 1M to match claude-opus-4-6[1m] / claude-sonnet-4-6[1m] context window». **Это предпосылка для понимания бага** — fallback выставлен на 1M, но `metrics.ContextWindow == 200000` (НЕ ноль) обходит fallback и сохраняет 200K.
- `EstimateMaxContextFill(metrics, fallbackContextWindow int) float64` (`runner/context.go:75`) — формула с приоритетом `metrics.ContextWindow if > 0 else fallbackContextWindow`.
- `logContextFill(log, metrics, fillPct, sessionType)` (`runner/context.go:146`) — пишет `source="model"` если `metrics.ContextWindow > 0`, иначе `source="default"`.

### Defaults модели (config/defaults.yaml)

| Поле | Значение | `[1m]` маркер | Реальное окно |
|---|---|---|---|
| `model_execute` | `claude-opus-4-6` | НЕТ | 200_000 |
| `model_review` | `claude-sonnet-4-6` | НЕТ | 200_000 |
| `model_review_light` | `claude-haiku-4-5-20251001` | НЕТ | 200_000 |
| `diagnostic_model` | `claude-haiku-4-5` | НЕТ | 200_000 |
| `diagnostic_model_escalation[0]` | `claude-sonnet-4-6` | НЕТ | 200_000 |
| `diagnostic_model_escalation[1]` | `claude-opus-4-7` | НЕТ | 200_000 |
| `rewrite_model` | `claude-haiku-4-5` | НЕТ | 200_000 |
| `regen_model` | `claude-sonnet-4-6` | НЕТ | 200_000 |

**Важно:** **production deployments** в codeLearnPlatform-style проектах используют `claude-opus-4-7[1m]` через CLI override (`--model claude-opus-4-7[1m]`), а не через `defaults.yaml`. Lookup-table должна покрыть **обе** формы — base без суффикса (для defaults) **и** `[1m]`/`[200k]` варианты (для CLI override).

### Существующие callsite'ы (для AC-3/AC-5)

| File:line | Контекст | Тип | Что передавать как modelID |
|---|---|---|---|
| `runner/runner.go:362` | R-1 guard (после review) | `EstimateMaxContextFill` | `rc.Cfg.ModelReview` (review session) |
| `runner/runner.go:1149` | resume session metrics | `EstimateMaxContextFill` | `rc.Cfg.ModelExecute` (resume = execute model) |
| `runner/runner.go:1150` | resume context fill log | `logContextFill` | symmetric с :1149 |
| `runner/runner.go:1877` | execute fill (clean session check) | `EstimateMaxContextFill` | `r.Cfg.ModelExecute` |
| `runner/runner.go:1878` | execute fill log | `logContextFill` | symmetric с :1877 |
| `runner/runner.go:1974` | execute fill (alternative path) | `EstimateMaxContextFill` | `r.Cfg.ModelExecute` |
| `runner/runner.go:1975` | execute fill log | `logContextFill` | symmetric с :1974 |
| `runner/runner.go:2435` | review fill | `EstimateMaxContextFill` | `r.Cfg.ModelReview` (review session) |
| `runner/runner.go:2436` | review fill log | `logContextFill` | symmetric с :2435 |

**Total:** 9 callsite'ов в `runner/runner.go`. R-1 guard на :361-374 — **критичный** для AC-4 (block-clean false-positive).

### Существующие инварианты (не ломать)

- `DefaultContextWindow = 1000000` (`runner/context.go:23`) — оставить как fallback на случай когда `metrics.ContextWindow == 0` И `modelID` не известна / passthrough.
- `EstimateMaxContextFill` идемпотентна (pure function) — пересчёт безопасен; добавление modelID-параметра не меняет идемпотентность.
- Story 30-3 R-1 guard semantics (`outcome.Clean → Failed` при `fillPct > HighFillPctThreshold`) — сохранить, но теперь fillPct считается на правильном окне.
- `logContextFill` `source` field — старые значения `"model"` / `"default"` сохраняются; добавляются `"model_corrected"` / `"model_corrected_regex"`.

## Acceptance Criteria

### Структурные изменения (AC-1..AC-5)

**AC-1 (KnownModelContextWindows lookup-table):** В `runner/context.go` объявлена lookup-table:
```go
// KnownModelContextWindows maps model IDs to their effective context window
// in tokens. Keys cover:
//   - base form (e.g., "claude-opus-4-7") — used when no [1m] / [200k] suffix
//   - extended form ("claude-opus-4-7[1m]") — used by --model CLI flag override
//
// Rationale: Claude Code CLI returns modelUsage[*].contextWindow=200000 even
// for [1m]-suffixed models (apparently the base-model value), forcing runner
// to compute fill against the wrong window and tripping Story 30-3 R-1 guard
// (HighFillPctThreshold) — observed 39 false-positive blocks in production
// smoke-test 2026-04-27. Story 32-1 corrects via NormalizeContextWindow.
//
// Add new models here when they ship; regex fallbacks in NormalizeContextWindow
// catch [1m]/[200k] variants of unknown models.
var KnownModelContextWindows = map[string]int{
    // Extended-context (1M) variants
    "claude-opus-4-7[1m]":    1_000_000,
    "claude-sonnet-4-6[1m]":  1_000_000,

    // Base-context (200K) variants
    "claude-opus-4-7":          200_000,
    "claude-opus-4-6":          200_000,
    "claude-sonnet-4-6":        200_000,
    "claude-haiku-4-5":         200_000,
    "claude-haiku-4-5-20251001": 200_000, // model_review_light default in defaults.yaml
}
```
Содержимое таблицы соответствует `config/defaults.yaml` (см. Контекст выше) **и** `[1m]`-вариантам, упомянутым в Epic spec AC-1.

**AC-1b (опциональная queryHash для escalation моделей):** `claude-sonnet-4-6` и `claude-opus-4-7` (используются в `diagnostic_model_escalation` массиве) **уже** покрыты base-формой. AC-1 удовлетворён; никаких отдельных escalation-key'ов не нужно.

**AC-2 (NormalizeContextWindow):** В `runner/context.go` объявлены regex'ы и helper:
```go
var (
    // contextWindow1mSuffixRe matches model IDs ending in "[1m]" — generic
    // future-proofing for claude-opus-5-0[1m], claude-haiku-5-0[1m], etc.
    contextWindow1mSuffixRe = regexp.MustCompile(`\[1m\]$`)
    // contextWindow200kSuffixRe matches "[200k]" — symmetric guard.
    contextWindow200kSuffixRe = regexp.MustCompile(`\[200k\]$`)
)

// NormalizeContextWindow returns the effective context window for a given
// model ID and CLI-reported window. Resolution priority:
//   1. EXACT lookup-table match (modelID in KnownModelContextWindows) AND
//      reportedCW > 0 AND reportedCW < KnownModelContextWindows[modelID] →
//      return (KnownModelContextWindows[modelID], "model_corrected").
//      Condition reportedCW < expected ensures CLI eventually returning
//      correct values is a no-op (priority drops through to passthrough).
//   2. REGEX fallback for unknown future models:
//        - modelID matches \[1m\]$ → (1_000_000, "model_corrected_regex")
//        - modelID matches \[200k\]$ → (200_000, "model_corrected_regex")
//   3. PASSTHROUGH:
//        - reportedCW > 0 → (reportedCW, "model")
//        - else → (DefaultContextWindow, "default")
//
// Source string lets observability tooling track override rate (model_corrected
// vs model_corrected_regex distinguishes lookup hit from regex fallback).
//
// Examples:
//   NormalizeContextWindow("claude-opus-4-7[1m]", 200000)
//     → (1_000_000, "model_corrected")    // exact match, CLI under-reports
//   NormalizeContextWindow("claude-opus-5-0[1m]", 200000)
//     → (1_000_000, "model_corrected_regex") // unknown model, regex catches
//   NormalizeContextWindow("claude-opus-4-7", 200000)
//     → (200000, "model")                 // exact match, CLI matches expected
//   NormalizeContextWindow("claude-future", 0)
//     → (DefaultContextWindow, "default") // unknown model, no CLI value
func NormalizeContextWindow(modelID string, reportedCW int) (int, string)
```
Реализация ровно в порядке приоритетов выше. `regexp.MustCompile` вызывается на package-init, не per-call.

**AC-2b (regex-fallback тест на будущие модели):** `TestNormalizeContextWindow_RegexFallback_FutureOpus5` — `modelID="claude-opus-5-0[1m]"` (НЕ в lookup-table), `reportedCW=200000` → результат `(1_000_000, "model_corrected_regex")`. Защищает от регрессии C-1 при появлении новых `[1m]` моделей в будущем.

**AC-2c (regex-fallback тест на 200k suffix):** `TestNormalizeContextWindow_RegexFallback_Future200k` — `modelID="claude-future-model[200k]"`, `reportedCW=0` → `(200_000, "model_corrected_regex")`. Симметричен AC-2b.

**AC-3 (logContextFill принимает modelID):** Сигнатура `logContextFill` (`runner/context.go:146`) расширена:
```go
// logContextFill logs context window size and estimated fill percentage after
// each session. Calls NormalizeContextWindow(modelID, metrics.ContextWindow)
// to correct CLI-reported value for [1m]/[200k] models (Story 32-1).
//
// modelID identifies which Cfg.Model* field was used for this session so the
// lookup hits the right key. Pass "" only for code paths where modelID is
// genuinely unknown (legacy callsites should pass actual model from Cfg).
func logContextFill(log *RunLogger, metrics *session.SessionMetrics, fillPct float64, sessionType, modelID string)
```
Body:
```go
reportedCW := 0
if metrics != nil {
    reportedCW = metrics.ContextWindow
}
cw, src := NormalizeContextWindow(modelID, reportedCW)
log.Info("context fill",
    "session", sessionType,
    "fill_pct", fmt.Sprintf("%.1f%%", fillPct),
    "context_window", fmt.Sprintf("%d", cw),
    "source", src,
    "model", modelID, // NEW — observability for override-rate tracking
)
```
**`source`** теперь принимает 4 значения: `"model"` / `"default"` (legacy) + `"model_corrected"` / `"model_corrected_regex"` (Story 32-1).

**AC-4 (EstimateMaxContextFill принимает modelID, R-1 guard fix):** Сигнатура `EstimateMaxContextFill` (`runner/context.go:75`) расширена:
```go
// EstimateMaxContextFill estimates the peak context window fill percentage.
// Calls NormalizeContextWindow(modelID, metrics.ContextWindow) to correct
// CLI-reported value for [1m]/[200k] models (Story 32-1).
//
// fallbackContextWindow is used ONLY when NormalizeContextWindow returns a
// "default" source (genuinely unknown model + zero CLI value). Pass
// DefaultContextWindow at all callsites.
func EstimateMaxContextFill(metrics *session.SessionMetrics, fallbackContextWindow int, modelID string) float64
```
Body:
```go
if metrics == nil { return 0.0 }
if metrics.NumTurns == 0 { return 0.0 }
cw, _ := NormalizeContextWindow(modelID, metrics.ContextWindow)
if cw <= 0 { cw = fallbackContextWindow }
if cw <= 0 { return 0.0 }
totalCumulative := float64(metrics.CacheReadTokens + metrics.CacheCreationTokens + metrics.InputTokens)
effectiveTurns := math.Max(float64(metrics.NumTurns), 2.0)
estimatedMax := 2.0 * totalCumulative / effectiveTurns
return estimatedMax / float64(cw) * 100.0
```
**Критично:** Story 30-3 R-1 guard на `runner/runner.go:362` теперь использует normalized cw — block-clean false-positive исчезает для `[1m]` моделей.

**AC-5 (callsite миграция, 9 мест):** Все 9 callsite'ов из таблицы выше (Контекст / Существующие callsite'ы) обновлены передавать modelID:

| Callsite | До | После |
|---|---|---|
| `runner.go:362` (R-1 guard) | `EstimateMaxContextFill(outcome.SessionMetrics, DefaultContextWindow)` | `EstimateMaxContextFill(outcome.SessionMetrics, DefaultContextWindow, rc.Cfg.ModelReview)` |
| `runner.go:1149` (resume) | `EstimateMaxContextFill(sr.Metrics, DefaultContextWindow)` | `EstimateMaxContextFill(sr.Metrics, DefaultContextWindow, rc.Cfg.ModelExecute)` |
| `runner.go:1150` | `logContextFill(logger, sr.Metrics, resumeFillPct, "resume")` | `logContextFill(logger, sr.Metrics, resumeFillPct, "resume", rc.Cfg.ModelExecute)` |
| `runner.go:1877` | `EstimateMaxContextFill(sr.Metrics, DefaultContextWindow)` | + `r.Cfg.ModelExecute` |
| `runner.go:1878` | `logContextFill(log, sr.Metrics, execFillPct, "execute")` | + `r.Cfg.ModelExecute` |
| `runner.go:1974` | `EstimateMaxContextFill(sr.Metrics, DefaultContextWindow)` | + `r.Cfg.ModelExecute` |
| `runner.go:1975` | `logContextFill(log, sr.Metrics, execFillPct, "execute")` | + `r.Cfg.ModelExecute` |
| `runner.go:2435` | `EstimateMaxContextFill(rr.SessionMetrics, DefaultContextWindow)` | + `r.Cfg.ModelReview` |
| `runner.go:2436` | `logContextFill(log, rr.SessionMetrics, reviewFillPct, "review")` | + `r.Cfg.ModelReview` |

**Также** existing context_test.go callsite'ы (`context_test.go:218, 640-641, 674, 701, 716`) обновлены — это **5 mutations в test'ах**, не в production-коде.

### Тесты (AC-6..AC-9)

**AC-6 (lookup-table happy path):** `TestNormalizeContextWindow_OpusOneMillion` — `modelID="claude-opus-4-7[1m]", reportedCW=200000` → `(1_000_000, "model_corrected")`. Защищает от регрессии C-1 на канонической модели.

**AC-7 (passthrough на unknown):** `TestNormalizeContextWindow_UnknownModel` — `modelID="claude-future-model"` (без `[1m]`/`[200k]`), `reportedCW=200000` → `(200000, "model")` (passthrough). Гарантирует не-инвазивность для будущих моделей которые мы не знаем.

**AC-7b (passthrough при reportedCW=0 на unknown):** `TestNormalizeContextWindow_UnknownModel_NoReportedCW` — `modelID="claude-future-model"`, `reportedCW=0` → `(DefaultContextWindow, "default")`. Закрывает бранч default fallback.

**AC-7c (CLI returns correct value — no-op):** `TestNormalizeContextWindow_CliReportsCorrect_NoOp` — `modelID="claude-opus-4-7[1m]", reportedCW=1_000_000` → `(1_000_000, "model")` (passthrough — `reportedCW < expected` ложно). Защищает от регрессии fail-safe semantics: если CLI когда-нибудь начнёт возвращать правильное значение, lookup-table станет no-op.

**AC-8 (coverage tests на defaults):** `TestKnownModelContextWindows_Coverage` — table-driven, проверяет что **все** значения из `config/defaults.yaml` (полей `model_execute`, `model_review`, `model_review_light`, `diagnostic_model`, `rewrite_model`, `regen_model`, и каждая модель в `diagnostic_model_escalation`) присутствуют в `KnownModelContextWindows`. Конкретные кейсы:
```go
cases := []string{
    "claude-opus-4-6",            // model_execute default
    "claude-sonnet-4-6",          // model_review default + diagnostic_model_escalation[0]
    "claude-haiku-4-5-20251001",  // model_review_light default
    "claude-haiku-4-5",           // diagnostic_model + rewrite_model defaults
    "claude-opus-4-7",            // diagnostic_model_escalation[1] default
}
```
Защищает от регрессии когда новый default добавлен в `defaults.yaml`, но забыт в lookup-table.

**AC-9 (R-1 regression test):** `TestEstimateMaxContextFill_OpusOneMillion_NotBlocking` — фикстура: `metrics = &session.SessionMetrics{ContextWindow: 200_000, CacheReadTokens: 50_000, CacheCreationTokens: 50_000, InputTokens: 50_000, NumTurns: 5}`, `modelID="claude-opus-4-7[1m]"`. Расчёт:
- `totalCumulative = 150_000`
- `effectiveTurns = max(5, 2) = 5`
- `estimatedMax = 2 * 150_000 / 5 = 60_000`
- normalized cw = 1_000_000 (через lookup-table override `200_000 → 1_000_000`)
- `fillPct = 60_000 / 1_000_000 * 100 = 6.0%` (НЕ 30.0% как было бы без override)

Assert: `fillPct < 95.0` (`HighFillPctThreshold` default) → R-1 guard НЕ срабатывает. Этот тест ловит C-1 в самом R-1-guard коде.

**AC-9b (R-1 без override — sanity baseline):** `TestEstimateMaxContextFill_BaseModel_BehaviorPreserved` — та же фикстура с `modelID="claude-opus-4-7"` (без `[1m]`), `reportedCW=200_000`. fillPct = 30.0%, без override (passthrough на base-форму, `reportedCW == expected`). Защищает от регрессии для моделей БЕЗ `[1m]` суффикса.

### Production verification (AC-10)

**AC-10 (production smoke-test):** Следующий production smoke-test (после деплоя 32-1) показывает:
1. `grep "context_window=200000.*model=claude-opus-4-7\[1m\]" ralph-stderr.log` → 0 hits.
2. `grep "context_window=1000000.*source=model_corrected" ralph-stderr.log` → ≥1 hit (override-телеметрия видна).
3. `grep "exceeds critical threshold" ralph-stderr.log` для `[1m]` execute-сессий → 0 hits.
4. `grep "high fill_pct on clean verdict — blocking acceptance" ralph-stderr.log` для `[1m]` review-сессий → 0 hits.

## Tasks / Subtasks

- [ ] **T1 (read prior art):**
  - `runner/context.go` целиком (276 строк) — `DefaultContextWindow`, `EstimateMaxContextFill`, `logContextFill`.
  - `runner/runner.go:355-376` (R-1 guard, Story 30-3 anchor).
  - `runner/runner.go:1145-1155` (resume), `:1870-1880` (execute fill), `:1970-1980` (alt execute), `:2430-2440` (review fill) — 9 callsite'ов.
  - `config/config.go:36-38, 77, 84, 155-176, 241-244` — поля `ModelExecute`/`ModelReview`/`DiagnosticModel`/`DiagnosticModelEscalation` + defaults.
  - `config/defaults.yaml:8-10, 34-39` — embedded defaults для AC-8 coverage.
  - `runner/context_test.go` целиком — для AC-3/AC-5 миграции tests.
  - `.claude/rules/test-assertions-base.md` — table-driven, count assertions.

- [ ] **T2 (KnownModelContextWindows + NormalizeContextWindow):** Объявить lookup-table в `runner/context.go` после `DefaultContextWindow` (line 23) и `regexp` импорт. Объявить `NormalizeContextWindow` сразу после lookup-table. Doc-comments по AC-1 и AC-2.

- [ ] **T3 (мигрировать EstimateMaxContextFill + logContextFill):** Расширить сигнатуры (AC-3, AC-4); внутри вызывать `NormalizeContextWindow`. Doc-comment'ы обновлены пояснением Story 32-1.

- [ ] **T4 (мигрировать 9 callsite'ов в runner/runner.go):** AC-5 таблица. Compile-time гарантия: после миграции `grep -c "EstimateMaxContextFill(" runner/runner.go` → **5** (текущие 5 production callsite'ов, все с modelID); `grep -c "logContextFill(" runner/runner.go` → **4** (текущие 4 callsite'а, все с modelID).

- [ ] **T5 (тесты):**
  - `TestNormalizeContextWindow_OpusOneMillion` (AC-6).
  - `TestNormalizeContextWindow_UnknownModel` (AC-7).
  - `TestNormalizeContextWindow_UnknownModel_NoReportedCW` (AC-7b).
  - `TestNormalizeContextWindow_CliReportsCorrect_NoOp` (AC-7c).
  - `TestNormalizeContextWindow_RegexFallback_FutureOpus5` (AC-2b).
  - `TestNormalizeContextWindow_RegexFallback_Future200k` (AC-2c).
  - `TestKnownModelContextWindows_Coverage` (AC-8) — table-driven по defaults.yaml списку.
  - `TestEstimateMaxContextFill_OpusOneMillion_NotBlocking` (AC-9) — R-1 regression.
  - `TestEstimateMaxContextFill_BaseModel_BehaviorPreserved` (AC-9b) — sanity baseline.
  - **Adapt:** `runner/context_test.go:218, 640-641, 674, 701, 716` — 5 existing callsite'ов `EstimateMaxContextFill`/`logContextFill` обновлены передавать modelID параметр (минимально: пустая строка `""` для legacy сценариев; либо явный модельный ID для тестов которые проверяют lookup-поведение). Test names не меняются.

- [ ] **T6 (toolchain green):**
  - `go build ./...` — clean.
  - `go vet ./...` — clean.
  - `gofmt -l runner/` — empty.
  - `go test ./runner/... -count=1` — все тесты PASS, включая existing `TestEstimateMaxContextFill_*` (после adapt) и Story 30-3 R-1 тесты.
  - `go test ./... -count=1` — все 8+ пакетов PASS.
  - **Финальный grep audit:**
    - `grep -c "EstimateMaxContextFill(" runner/context.go runner/runner.go` → **6** (declaration + 5 production callsite'ов).
    - `grep -c "logContextFill(" runner/context.go runner/runner.go` → **5** (declaration + 4 production callsite'ов).
    - `grep -c "NormalizeContextWindow(" runner/context.go` → **≥3** (declaration + EstimateMaxContextFill caller + logContextFill caller).
    - `grep -c "model_corrected" runner/context.go` → **≥2** (помещения в return value).
  - **Clean-checkout build verification (per memory rule `feedback_atomic_commits_per_story`):**
    `git stash --include-untracked && go build ./... && go test ./... && git stash pop` — PASS до атомарного коммита.

## Dev Notes

### Только `[1m]`/`[200k]` варианты получают override

Для моделей **без** `[1m]` суффикса (canonical 200K окно) CLI Claude Code возвращает корректное значение, lookup-table содержит `expected == 200_000`, и priority (1) условие `reportedCW < expected` **ложно** → passthrough на `(reportedCW, "model")`. Это **намеренный** fail-safe.

### Source field как observability сигнал

Новые значения `source=model_corrected` (точное lookup) и `source=model_corrected_regex` (regex fallback) отличают override-кейсы от `source=model` (passthrough). Аналитики ralph'а смогут отслеживать override-rate через grep по логам и понимать: (1) сколько раз lookup-table сработала, (2) какие модели прошли только через regex-fallback (сигнал что таблицу нужно расширить).

### Risk: CLI eventually returns correct value

Если Claude Code CLI когда-нибудь начнёт возвращать корректное `contextWindow=1000000` сам для `[1m]` моделей, lookup-table станет no-op:
- Priority (1) условие `reportedCW < expected` (`1_000_000 < 1_000_000`) ложно.
- Priority (2) regex'ы тоже ложно — но это уже не важно, потому что (3) passthrough даёт корректное значение.
- Result: `(1_000_000, "model")` — verbose чем `(1_000_000, "model_corrected")`, но функционально идентично.

Это **desired fail-safe behavior**: код не ломается когда CLI улучшается, и observability через `source` показывает «override больше не нужен» (rate `model_corrected → 0%`) — естественный сигнал что lookup-table можно удалить в будущем.

### Why both base AND `[1m]` keys в lookup

`config/defaults.yaml` использует **base** формы (`claude-opus-4-6`, `claude-sonnet-4-6`, `claude-haiku-4-5`). Production deployments переопределяют через CLI flag `--model claude-opus-4-7[1m]`. Lookup-table должна покрыть оба случая:
- Base-форма (`claude-opus-4-6`): для AC-8 coverage test (defaults present in lookup) — даже если override-эффект нулевой, наличие в таблице гарантирует passthrough source `model_corrected` НЕ срабатывает (потому что `reportedCW == expected`).
- `[1m]`-форма (`claude-opus-4-7[1m]`): для C-1 fix.

Если бы lookup содержал только `[1m]`-варианты, base-формы попадали бы в regex (`\[1m\]$` ложно) → passthrough `(reportedCW, "model")` — функционально корректно, но AC-8 coverage test провалился бы (не находит base-форму в таблице).

### Helper composition с Story 30-3 R-1 guard

R-1 guard в `runner.go:361-374` имеет явную последовательность:
1. `outcome.Clean` true.
2. `outcome.SessionMetrics` non-nil.
3. `rc.Cfg.HighFillPctThreshold > 0`.
4. `EstimateMaxContextFill(metrics, DefaultContextWindow, rc.Cfg.ModelReview) > rc.Cfg.HighFillPctThreshold`.

Story 32-1 модифицирует **только** шаг 4 (новый параметр `modelID`). Семантика guard'а (`Clean → Failed`) сохраняется; меняется только source данных для решения. Story 30-3 тесты на R-1 (если есть `TestRunner_R1Guard_*` в `runner/runner_test.go`) PASS без изменений когда test fixture использует base-модель — но **новый** AC-9 тест `TestEstimateMaxContextFill_OpusOneMillion_NotBlocking` ловит регрессию для `[1m]`.

### Атомарность коммита (per memory rule)

Story 32-1 = ОДИН commit. Содержит: `runner/context.go` правки (новые символы + расширенные сигнатуры), `runner/runner.go` 9 callsite migrations, `runner/context_test.go` adapt + 9 новых тестов. **Никаких** semantic изменений вне scope. Никаких production code изменений из других stories Эпика 32 (32-0 уже merged, 32-2b/32-3/32-4 — отдельные commits).

**Reviewer обязан** перед PASS: clean-checkout build verification (Epic 29+30 retro precedent).

## Testing Plan

### Unit tests (9 новых функций + 5 adapt)

| Test name | File | Maps to AC |
|---|---|---|
| `TestNormalizeContextWindow_OpusOneMillion` | `runner/context_test.go` | AC-6 |
| `TestNormalizeContextWindow_UnknownModel` | `runner/context_test.go` | AC-7 |
| `TestNormalizeContextWindow_UnknownModel_NoReportedCW` | `runner/context_test.go` | AC-7b |
| `TestNormalizeContextWindow_CliReportsCorrect_NoOp` | `runner/context_test.go` | AC-7c |
| `TestNormalizeContextWindow_RegexFallback_FutureOpus5` | `runner/context_test.go` | AC-2b |
| `TestNormalizeContextWindow_RegexFallback_Future200k` | `runner/context_test.go` | AC-2c |
| `TestKnownModelContextWindows_Coverage` | `runner/context_test.go` | AC-8 |
| `TestEstimateMaxContextFill_OpusOneMillion_NotBlocking` | `runner/context_test.go` | AC-9 |
| `TestEstimateMaxContextFill_BaseModel_BehaviorPreserved` | `runner/context_test.go` | AC-9b |
| `TestEstimateMaxContextFill_Formula` (adapt) | `runner/context_test.go:128` | AC-3/AC-4 миграция |
| `TestLogContextFill_*` (adapt 4 шт.) | `runner/context_test.go:640-716` | AC-3 миграция |

### Naming convention

- `TestNormalizeContextWindow_<Scenario>` — function-level.
- `TestKnownModelContextWindows_<Aspect>` — type=var (lookup-table), Aspect=Coverage.
- `TestEstimateMaxContextFill_<Scenario>` — function-level (existing pattern, Story 10-3 anchor).

### Symmetric assertions

- AC-6 / AC-7c: lookup срабатывает / lookup НЕ срабатывает (CLI returns correct value).
- AC-2b / AC-2c: regex `[1m]` / regex `[200k]` симметричны.
- AC-7 / AC-7b: passthrough с `reportedCW > 0` / passthrough с `reportedCW == 0` (default fallback).
- AC-9 / AC-9b: `[1m]` model R-1 НЕ срабатывает / base model R-1 семантика сохранена.

### Regression / sanity gates

- `go test ./runner/... -run TestEstimateMaxContextFill -count=1` — existing test'ы (`Formula` table-driven, 90 кейсов в `TestEstimateMaxContextFill_Formula` per source code) PASS после adapt.
- `go test ./runner/... -run TestLogContextFill -count=1` — 4 existing test'а PASS после adapt.
- `go test ./runner/... -run TestRunner -count=1` — Story 30-3 R-1 guard test'ы (если есть `TestRunner_R1Guard_*` или подобные) PASS — semantics R-1 сохранена.
- `go test ./session/... -count=1` — `session.SessionMetrics` тип не затронут.
- `go test ./config/... -count=1` — `config.Config` тип не затронут.

### Production code claim verification (per Story D.5 + Epic 29+30 retro)

Reviewer обязан **открыть файлы** и независимо подтвердить:
1. `grep -n "KnownModelContextWindows" runner/context.go` → 1 declaration + ≥2 references (внутри `NormalizeContextWindow`).
2. `grep -n "NormalizeContextWindow(" runner/context.go` → 1 declaration + 2 callsites (внутри `EstimateMaxContextFill` и `logContextFill`).
3. `grep -n "EstimateMaxContextFill(" runner/runner.go` → ровно **5** (R-1 guard :362, resume :1149, execute :1877 + :1974, review :2435).
4. `grep -n "logContextFill(" runner/runner.go` → ровно **4** (resume :1150, execute :1878 + :1975, review :2436).
5. Каждый из 9 callsite'ов передаёт **корректный** modelID:
   - R-1 :362 + review :2435/:2436 → `rc.Cfg.ModelReview` / `r.Cfg.ModelReview`.
   - Resume :1149/:1150 + execute :1877/:1878/:1974/:1975 → `rc.Cfg.ModelExecute` / `r.Cfg.ModelExecute`.
6. **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS до PASS verdict.

## Existing implementation status

**Status:** **NOT IMPLEMENTED** — Story 32-1 ещё не реализована в HEAD `feat/epic9-alt`. Verification:
- `runner/context.go` существует (276 строк), но **НЕ содержит** `KnownModelContextWindows` или `NormalizeContextWindow` (`grep -c "NormalizeContextWindow" runner/context.go` → **0**).
- `EstimateMaxContextFill` сигнатура НЕ содержит `modelID` (current: `(metrics, fallbackContextWindow int) float64`).
- `logContextFill` сигнатура НЕ содержит `modelID` (current: `(log, metrics, fillPct, sessionType)`).
- 9 callsite'ов в `runner/runner.go` (см. таблицу выше) передают **только** 2 параметра в `EstimateMaxContextFill` и 4 в `logContextFill`, без modelID.

Story 32-1 — **CRITICAL** task Эпика 32, независимая (no prerequisites из Эпика 32). Можно делать параллельно с 32-2b, 32-3, 32-4.

## References

- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Story 32-1] — canonical AC-1..AC-10 + Tasks T1..T5.
- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Bug C-1] — root cause analysis (CLI возвращает 200000 для `[1m]`).
- [Source: docs/sprint-artifacts/31-1-reset-flag-recovery-counter.md] — pattern story-spec структуры (Existing implementation status, Production code claim verification).
- [Source: docs/sprint-artifacts/32-0-stderr-capture-foundation.md] — предшествующая story Эпика 32 (фундамент логирования).
- [Source: runner/context.go:23] — `DefaultContextWindow = 1000000` константа.
- [Source: runner/context.go:75] — `EstimateMaxContextFill` declaration.
- [Source: runner/context.go:146] — `logContextFill` declaration.
- [Source: runner/runner.go:347-375] — Story 30-3 R-1 guard (block-clean при high fill_pct).
- [Source: config/defaults.yaml:8-10, 34-39] — model defaults для AC-8 coverage.
- [Source: config/config.go:155-176] — Default*Model константы.
- [Source: .claude/rules/test-assertions-base.md] — table-driven, count assertions, sym checks.
- [Source: .claude/rules/test-assertions-prompt.md] — N/A (это не prompt-тест; чистый logic).
- [Source: .claude/rules/code-quality-patterns.md#Story 4.3] — error wrapping passthrough.
- [Source: .claude/rules/code-quality-patterns.md#Story 11.1 Magic string defaults] — exported constants для config defaults — расширяется через `KnownModelContextWindows` map.
- [Source: CLAUDE.md#Architecture Rules] — Config parsed once, passed by pointer (модель ID читается из `rc.Cfg.Model*`).
- [Source: memory/feedback_atomic_commits_per_story.md] — Atomic commit per story; clean-checkout build verification.

### Prerequisites

- Никаких prerequisite stories — Story 32-1 независима, может идти параллельно с 32-2b/32-3/32-4 после Story 32-0 (которая уже merged).
- Story 30-3 R-1 guard уже существует на `runner/runner.go:347-375` — Story 32-1 модифицирует его behavior через AC-4, не структуру.

### Downstream impact

- **Story 32-10 (doc sync):** AC-1 lookup-table — single source of truth для `docs/architecture/context-window-observability.md` (текущий drift `DefaultContextWindow=200000` в docs vs `1000000` в коде закроется через ссылку на Story 32-1).
- **Эпик 31 диагностика:** R-1 false-positive больше не блокирует чистое review → меньше ложных diagnostic-сессий → economy budget Story 31-1 (`MaxRecoveryAttempts`) тратится на реальные сбои.
- **Эпик 30 Story 30-3:** R-1 guard работает на правильном окне → защитный слой block-clean срабатывает только когда fill действительно высокий.
- **Production observability:** новый `source=model_corrected*` в `logContextFill` даёт аналитике override-rate metric.

### Production code change actual (estimated)

| Файл | Изменения | Estimate |
|---|---|---|
| `runner/context.go` | + lookup-table (~20 строк) + NormalizeContextWindow (~25 строк) + сигнатуры расширены (2 функции) + body migrations | net +60 / -10 строк |
| `runner/runner.go` | 9 callsite'ов получают modelID параметр | net +0 (in-place правки), но изменено 9 строк |
| `runner/context_test.go` | 9 новых тестов (~120 строк) + 5 adapt-правок (~10 строк) | net +130 |

**Total estimate:** ~190 строк добавлено, ~10 модифицировано, **1 атомарный commit**.
