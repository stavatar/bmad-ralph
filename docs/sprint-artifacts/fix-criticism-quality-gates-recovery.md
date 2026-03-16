# Архитектурный анализ: Quality Gates и Error Recovery

## Проблема 4: HEAD changed — слабый критерий успеха

### Текущее состояние

Цикл execute в `runner/runner.go` (строка ~1276) проверяет успех задачи так:

```
headAfter == cycleStartSHA  →  retry (no commit)
headAfter != cycleStartSHA  →  success → переход к review
```

После коммита запускается AI review с 5 sub-agents (quality, implementation, simplification,
design-principles, test-coverage). Это сильнее чем просто HEAD check, но:

1. **AI review не запускает build/test** — агенты читают код, но не выполняют `go test`, `npm test` и т.д.
2. **AI review субъективен** — может пропустить runtime-баги, которые ловятся только запуском тестов.
3. **Коммит без прохождения тестов** — executor в `execute.md` инструктирован запускать тесты
   (шаг 4: "Прогони тесты — все должны пройти"), но это soft constraint через промпт, а не hard gate.
4. **PreFlightCheck** (`runner/preflight.go:31`) проверяет наличие коммита по `[task:hash]`,
   но не верифицирует, что этот коммит проходит тесты.

### Ключевое ограничение

Ralph позиционируется как **language-agnostic** оркестратор. Он не знает, какой тест-раннер
использует целевой проект (Go/TS/Python/Rust/Java). Встроить `go test` напрямую невозможно.

### Вариант A: Configurable Post-Commit Verification Command

**Суть**: новое поле конфига `verify_command` (строка или список), которое Ralph запускает
как subprocess после обнаружения коммита, перед переходом к review.

```yaml
# ralph.yaml
verify_command: "go test ./..."
# или для complex проектов:
verify_command: ["make", "test"]
# или пустое — проверка отключена (backward compatible)
```

**Поведение**:
- После `headAfter != cycleStartSHA` → запустить `verify_command` в `ProjectRoot`.
- Exit 0 → proceed to review (текущая логика).
- Non-zero exit → `needsRetry = true`, инкремент `executeAttempts`, inject feedback
  со stderr вывода verify_command (по аналогии с stuck detection).
- Timeout: использовать `MaxTurns * 10s` или отдельный конфиг `verify_timeout`.

**Точка интеграции**: `runner/runner.go`, строка ~1297 (после `consecutiveNoCommit = 0`,
перед `break // Success`). Новый метод `Runner.runVerification(ctx, headAfter)`.

**Плюсы**:
- Language-agnostic: пользователь задаёт свою команду.
- Минимальное изменение: один if-блок в execute retry loop.
- Backward compatible: пустой `verify_command` = текущее поведение.
- Обнаруживает реальные баги: компиляция + тесты проходят or not.

**Минусы**:
- Дополнительное время на каждый цикл (тесты могут быть долгими).
- Не все проекты имеют один `test` command (microservices, monorepos).
- stderr может быть огромным — нужен бюджет на обрезку перед injection в feedback.

**Сложность**: S (маленький, ~50 строк production + тесты).

---

### Вариант B: Prompt-Enforced Self-Verification с Structured Output

**Суть**: усилить промпт execute.md, чтобы executor обязательно выводил результат
тестов в структурированном виде. Runner парсит stdout и проверяет маркер.

Добавить в `execute.md` секцию:

```
## Verification Contract

После коммита, ОБЯЗАТЕЛЬНО выведи строку:
RALPH_VERIFY: tests_passed=<true|false> test_count=<N> fail_count=<N>

Если тесты не прошли — НЕ делай коммит. Исправь и повтори.
```

Runner после `session.ParseResult` ищет в `raw.Result` или `raw.Stdout` маркер
`RALPH_VERIFY:` и парсит поля. Если `tests_passed=false` или маркер отсутствует —
retry.

**Точка интеграции**:
- `runner/prompts/execute.md` — новая секция.
- `runner/runner.go` — парсинг маркера после `session.ParseResult`, строка ~1207.
- Новая функция `parseVerificationMarker(raw string) (passed bool, found bool)`.

**Плюсы**:
- Не требует внешних команд — всё внутри Claude-сессии.
- Работает с любым языком (Claude знает как запускать тесты).
- Можно парсить failure details для умного feedback.

**Минусы**:
- Soft enforcement: Claude может забыть вывести маркер (LLM не 100% reliable).
- Занимает часть turn-бюджета executor'а на верификацию.
- Не ловит случай когда Claude "говорит" tests passed, но на самом деле не запускал.
- Verification data ненадёжны — LLM может галлюцинировать test counts.

**Сложность**: S (промпт + парсер ~30 строк).

---

### Вариант C: Two-Phase Verification (Prompt + Optional Hard Gate)

**Суть**: комбинация A и B. Prompt enforcement всегда активен (бесплатный soft gate).
`verify_command` — опциональный hard gate для проектов, где это критично.

**Приоритет проверок** (waterfall):
1. HEAD changed? → нет → retry (текущая логика).
2. `RALPH_VERIFY` маркер в output? → `tests_passed=false` → retry с feedback.
3. `verify_command` задан? → запустить → non-zero → retry с stderr feedback.
4. Все проверки прошли → proceed to review.

**Поведение при отсутствии маркера**: если маркер не найден — log warning, proceed.
Маркер НЕ hard gate (LLM unreliable), но даёт полезный signal когда присутствует.

**Точка интеграции**: те же что A + B, но в каскадном порядке.

**Плюсы**:
- Максимальная надёжность при полной backward compatibility.
- Градация: zero-config проекты получают soft check, серьёзные — hard gate.
- Маркер работает как "доказательство" что тесты запускались.

**Минусы**:
- Сложнее чем A или B по отдельности.
- Три точки отказа вместо одной.
- Маркер-парсинг добавляет хрупкость (формат может меняться).

**Сложность**: M (A + B + интеграция).

---

### Рекомендация по Проблеме 4

**Вариант A** — лучший баланс надёжности и простоты. Hard gate через внешнюю команду
даёт реальную гарантию (не LLM-субъективную). Проекты без `verify_command` сохраняют
текущее поведение. Вариант B можно добавить позже как бесплатное усиление промпта.

---

## Проблема 6: Асимметрия error recovery

### Текущее состояние

Три контура оркестрации Ralph имеют разную зрелость error recovery:

| Контур | Retry | R/S/A Gate | Progressive Filtering | Hydra | Stuck | Backoff |
|--------|-------|------------|----------------------|-------|-------|---------|
| **Execute→Review** (`runner/runner.go`) | MaxIterations + MaxReviewIterations | EmergencyGatePromptFn | FilterBySeverity + TruncateFindings | RecordFindingsCycle | consecutiveNoCommit | Exponential |
| **Epic-plan** (`plan/plan.go:runPhase`) | maxRetries (review) + maxValidationRetries (validate) | Нет — auto-accept после exhaust | Нет | Нет | Нет | Нет |
| **GenerateWave** (`plan/plan.go:1238`, `cmd/ralph/plan.go:688`) | Нет retry. Wave failure → R/S/A в interleaved | R/S/A в interleaved (plan.go:723) | Нет | Нет | Нет | Нет |

**Детальный анализ каждого контура:**

#### Execute→Review (полный набор)
- `runner.go:1105` — execute retry loop: до `MaxIterations` попыток, exponential backoff.
- `runner.go:1029` — review cycle loop: до `MaxReviewIterations` циклов.
- `runner.go:1361` — emergency gate при исчерпании execute attempts.
- `runner.go:1721` — emergency gate при исчерпании review cycles.
- `runner.go:1579` — progressive severity filtering (FR72-FR76).
- `runner.go:1683` — hydra pattern detection.
- `runner.go:1284` — stuck detection (consecutiveNoCommit).
- `runner.go:1409` — exponential backoff между retry.
- `runner.go:1424` — resume extraction перед retry.

#### Epic-plan (`plan/plan.go`)
- `runReviewLoop` (строка 220): до `maxRetries` циклов review→patch.
- Patch cycle: review находит issues → `PatchFn` генерирует fix → review again.
- На исчерпание retry: auto-accept плана (строка 297 — `return content, nil`).
- **Нет** R/S/A gate, **нет** progressive filtering, **нет** backoff.
- **Нет** stuck detection — если patch не улучшает план, цикл просто истекает.

#### GenerateWave (`plan/plan.go:1238`)
- Каждый эпик запускается через `RunPool` параллельно.
- Ошибка любого эпика → вся волна считается failed.
- Ошибка просто bubble-up: `return epicPlans, phaseResults, fmt.Errorf(...)`.
- В `cmd/ralph/plan.go:688`: `genErr` → `return fmt.Errorf(...)` — fatal, прерывает всё.
- В interleaved mode (`cmd/ralph/plan.go:711`): runner failure → R/S/A menu.
  Но **generation** failure (строка 688) прерывает раньше, до runner'а.

---

### Вариант A: Retry с Exponential Backoff для GenerateWave

**Суть**: обернуть `genWave(ctx, cfg, waveOpts)` в retry loop с backoff внутри
`runInterleaved` (`cmd/ralph/plan.go`).

```go
// В runInterleaved, вместо прямого вызова:
var results map[string]string
var genErr error
for genAttempt := 0; genAttempt < maxGenRetries; genAttempt++ {
    results, _, genErr = genWave(ctx, cfg, waveOpts)
    if genErr == nil {
        break
    }
    // Transient error (API timeout, rate limit) → retry
    backoff := time.Duration(1<<uint(genAttempt)) * time.Second
    fmt.Fprintf(pw, "[wave-%d] generation failed (attempt %d/%d): %v, retry in %s\n",
        waveNum, genAttempt+1, maxGenRetries, genErr, backoff)
    time.Sleep(backoff)
}
if genErr != nil {
    // Exhausted retries → fall through to R/S/A
    if opts.NoInteractive {
        // auto-skip
    } else {
        action := promptWaveFailure(pw, stdinReader, waveNum, genErr)
        // handle R/S/A
    }
    continue // to next wave or abort
}
```

Новое поле конфига: `plan_max_gen_retries` (default: 2).

**Точка интеграции**: `cmd/ralph/plan.go`, строка ~673 (блок `if !cacheHit`).
Сейчас `genErr` сразу возвращается как fatal. Вместо этого — retry loop, затем
dispatch в существующий R/S/A механизм.

**Плюсы**:
- Покрывает transient failures (API timeouts, rate limits, network glitches).
- Переиспользует существующий R/S/A menu при исчерпании retry.
- Минимальное изменение: ~20 строк в одном месте.

**Минусы**:
- Не помогает при structural failures (плохой промпт, невалидный epic).
- Backoff добавляет задержку при каждом retry.
- Partial results от RunPool теряются при retry (пересоздаются с нуля).

**Сложность**: S.

---

### Вариант B: Per-Epic Retry с Partial Success

**Суть**: вместо retry целой волны, retry только failed эпиков. `GenerateWave`
сейчас возвращает partial results (`epicPlans`) даже при ошибке (строка 1326).
Caller может использовать успешные результаты и retry только неудавшиеся.

Изменение `GenerateWave`:
- Вернуть `(results, failedEpics []string, phaseResults, error)`.
- Caller в `runInterleaved` retry только `failedEpics`:

```go
results, failedEpics, _, genErr := genWave(ctx, cfg, fullWaveOpts)
for retryAttempt := 0; retryAttempt < maxGenRetries && len(failedEpics) > 0; retryAttempt++ {
    retryOpts := waveOpts
    retryOpts.WaveEpics = failedEpics
    retryResults, retryFailed, _, retryErr := genWave(ctx, cfg, retryOpts)
    for k, v := range retryResults {
        results[k] = v
    }
    failedEpics = retryFailed
    // ... backoff
}
```

**Точка интеграции**:
- `plan/plan.go:GenerateWave` — изменить сигнатуру, возвращать failed epic IDs.
- `cmd/ralph/plan.go` — retry loop с partial merge.

**Плюсы**:
- Эффективнее: не пересоздаёт уже-успешные эпики.
- Устойчивее: 1 failed epic из 5 не блокирует остальные 4.
- Позволяет partial wave execution (runner получает что есть).

**Минусы**:
- Сложнее: нужно менять сигнатуру GenerateWave (breaking change для GenerateWaveFn).
- Partial wave execution создаёт dependency issues (epic B зависит от epic A, A failed).
- Нужна логика merge partial results + track что уже успело записаться на диск.

**Сложность**: M.

---

### Вариант C: Unified Recovery Model — RecoveryPolicy

**Суть**: ввести абстракцию `RecoveryPolicy` (retry count, backoff strategy, fallback action),
применяемую единообразно ко всем трём контурам. Это устраняет асимметрию системно.

```go
// config/recovery.go
type RecoveryPolicy struct {
    MaxRetries    int           // retry attempts before escalation
    BackoffBase   time.Duration // exponential backoff base
    FallbackAction string      // "gate" | "skip" | "abort" | "accept"
}
```

Каждый контур получает свою policy из конфига:

```yaml
recovery:
  execute:
    max_retries: 3
    backoff_base: 1s
    fallback: gate       # R/S/A при исчерпании
  plan_review:
    max_retries: 3
    backoff_base: 2s
    fallback: accept     # auto-accept (текущее поведение)
  wave_generate:
    max_retries: 2
    backoff_base: 3s
    fallback: gate       # R/S/A при исчерпании
```

Универсальная функция `runWithRecovery`:

```go
func runWithRecovery[T any](ctx context.Context, policy RecoveryPolicy, fn func() (T, error)) (T, error) {
    var lastErr error
    for attempt := 0; attempt <= policy.MaxRetries; attempt++ {
        result, err := fn()
        if err == nil {
            return result, nil
        }
        lastErr = err
        if attempt < policy.MaxRetries {
            backoff := policy.BackoffBase * time.Duration(1<<uint(attempt))
            time.Sleep(backoff)
        }
    }
    // Fallback based on policy
    var zero T
    return zero, lastErr
}
```

**Точка интеграции**:
- Новый пакет или файл `config/recovery.go` — типы.
- `runner/runner.go` — execute retry loop использует `runWithRecovery`.
- `plan/plan.go` — `runReviewLoop` и `GenerateWave` используют `runWithRecovery`.
- `cmd/ralph/plan.go` — interleaved wave loop использует policy.

**Плюсы**:
- Системное решение: все контуры используют единую модель.
- Конфигурируемость: пользователь может тюнить recovery под свой проект.
- Расширяемость: новые контуры автоматически получают recovery.
- Testability: одна функция `runWithRecovery` покрывает все случаи.

**Минусы**:
- Большой рефакторинг: execute loop слишком сложен для простой обёртки
  (budget checks, gate prompts, resume extraction, similarity detection встроены в loop body).
- Generics `runWithRecovery[T]` — каждый контур имеет разный T.
- Конфиг усложняется: пользователю нужно понимать 3 разных recovery policy.
- Runner recovery неразрывно связан с side effects (InjectFeedback, ResumeExtraction) —
  чистая абстракция не захватит всю семантику.

**Сложность**: L (большой рефакторинг execute loop).

---

### Рекомендация по Проблеме 6

**Вариант A** — для ближайшей итерации. Закрывает главную дыру (GenerateWave без retry)
за минимальный cost. Переиспользует существующий R/S/A в interleaved mode.

**Вариант B** — для следующей итерации. Per-epic retry значительно повышает robustness
wave generation, но требует аккуратного изменения сигнатуры GenerateWave.

**Вариант C** не рекомендуется в текущем виде. Execute loop содержит слишком много
domain-specific side effects (budget, gates, resume, similarity, stuck), чтобы его
можно было обернуть в generic recovery. Однако идея `RecoveryPolicy` как конфига
(retry count + backoff + fallback action) полезна — можно применить к A и B без
полного рефакторинга execute loop.

---

## Матрица решений

| | Надёжность | Простота | Backward compat | Language-agnostic |
|---|---|---|---|---|
| **P4-A** (verify_command) | Высокая | Высокая | Полная | Да |
| **P4-B** (prompt marker) | Низкая | Высокая | Полная | Да |
| **P4-C** (A+B combo) | Максимальная | Средняя | Полная | Да |
| **P6-A** (wave retry) | Средняя | Высокая | Полная | N/A |
| **P6-B** (per-epic retry) | Высокая | Средняя | Breaking (GenerateWaveFn) | N/A |
| **P6-C** (unified policy) | Максимальная | Низкая | Breaking | N/A |

## Предлагаемый порядок реализации

1. **P6-A** (S) — retry для GenerateWave, самый быстрый impact.
2. **P4-A** (S) — verify_command, закрывает главную quality gap.
3. **P6-B** (M) — per-epic retry, когда волны станут больше 3 эпиков.
4. **P4-C** (M) — prompt marker как бесплатное усиление поверх A.
