# Story 28.7: Конфигурируемые лимиты + `Config.Validate` + 2 sentinel'а

Status: done

## Story

Как ralph-пользователь и runtime developer,
я хочу иметь 4 конфигурируемых лимита в `config.Config` (`ReviewSessionFailedRetryLimit=3`, `ReviewMalformedRetryLimit=2`, `FormatterCallLimit=1`, `FilterToZeroEscalationLimit=2`) с дефолтами в `config/defaults.yaml`, валидацией через `Config.Validate()` (отрицательные → ошибка, `0` принимается как «не делать ни разу»), и два новых sentinel'а (`ErrReviewFormatBroken`, `ErrFilterToZeroLimitReached`) в `config/errors.go`,
чтобы Stories 28.3, 28.4, 28.5 могли их использовать как стабильную конфигурируемую базу под C-2 fix.

## Acceptance Criteria

**AC-1:** В `config.Config` (config/config.go:26) добавлены 4 новых поля с YAML-тегами:
```go
ReviewSessionFailedRetryLimit int `yaml:"review_session_failed_retry_limit"` // default 3
ReviewMalformedRetryLimit     int `yaml:"review_malformed_retry_limit"`      // default 2
FormatterCallLimit            int `yaml:"formatter_call_limit"`              // default 1
FilterToZeroEscalationLimit   int `yaml:"filter_to_zero_escalation_limit"`   // default 2
```
Поля размещены логической группой после `EscalationBudgetUSD` (config.go:79) и до `FindingsChunkSize` (config.go:80) — соседство с другими escalation-лимитами.

**AC-2:** В `const(...)` блоке (config/config.go:107-128) добавлены 4 новых exported default-константы:
```go
DefaultReviewSessionFailedRetryLimit = 3
DefaultReviewMalformedRetryLimit     = 2
DefaultFormatterCallLimit            = 1
DefaultFilterToZeroEscalationLimit   = 2
```
Согласно правилу из `.claude/rules/code-quality-patterns.md` (Story 11.1): «Magic string defaults — use exported constants instead of inline literals».

**AC-3:** `config/defaults.yaml` расширен 4 новыми ключами со значениями `3`, `2`, `1`, `2` соответственно. Размещены после `escalation_budget_usd: 2.0` (defaults.yaml:38) и до `max_decompose_depth: 3` (defaults.yaml:39) — симметрия с расположением полей в struct.

**AC-4:** Семантика `=0` зафиксирована: «не делать эту операцию ни разу» (см. design v2.12). Применяется ко всем 4 полям:
- `ReviewSessionFailedRetryLimit=0` — halt при первой crash-ошибке без retry
- `ReviewMalformedRetryLimit=0` — halt при первой malformed/partial-verdict без retry
- `FormatterCallLimit=0` — formatter отключён (любой malformed → review retry)
- `FilterToZeroEscalationLimit=0` — halt при первом filter-to-zero escalation
Имплементационный контракт: `if count >= limit: halt` (count инициализируется 0, инкрементируется ПОСЛЕ ошибки, сравнивается с лимитом ДО инкремента; при `limit=0` первая ошибка → `0 >= 0` → halt).

**AC-5:** `Config.Validate()` (config/config.go:295) расширен 4 новыми проверками отрицательных значений. Каждая возвращает ошибку с substring имени YAML-поля (для grep'абельности в логах):
- `if c.ReviewSessionFailedRetryLimit < 0 { return fmt.Errorf("config: validate: review_session_failed_retry_limit must be >= 0, got %d", c.ReviewSessionFailedRetryLimit) }`
- аналогично для `review_malformed_retry_limit`, `formatter_call_limit`, `filter_to_zero_escalation_limit`
- Validate НЕ имеет верхнего потолка (см. design v2.12: «Без верхнего потолка — большие значения формально допустимы»).
- Размещение проверок в `Validate` — после блока проверки `FindingsChunkSize` (config.go:406-411) и до `MaxDecomposeDepth` (config.go:417); соседство тематически связано (escalation/review limits).

**AC-6:** `Config.Validate()` принимает `=0` для всех 4 лимитов без ошибки (см. design v2.12). Тесты явно проверяют это (см. AC-9).

**AC-7:** В `config/errors.go` (config/errors.go:9-13) добавлены 2 новых sentinel:
```go
ErrReviewFormatBroken         = errors.New("review format broken: malformed retry limit reached")
ErrFilterToZeroLimitReached   = errors.New("filter-to-zero escalation limit reached")
```
Размещены в существующем `var (...)` блоке после `ErrIncompleteRun`. Текст ошибки совпадает с design v2.6/v2.11 (для `ErrReviewFormatBroken`) и v2.17 (для `ErrFilterToZeroLimitReached`).

**AC-8:** Существующий `TestErrNoTasks_Is_WrappedUnwraps` (config/errors_test.go:11) расширен — в табличный список добавлены 6 новых кейсов (3 на каждый sentinel): unwrap single-wrap, double-wrap, negative cross-type. Имена кейсов в стиле существующих (например, `"ErrReviewFormatBroken unwraps"`, `"ErrReviewFormatBroken double-wrapped"`, `"ErrReviewFormatBroken is not ErrFilterToZeroLimitReached"`).

**AC-9:** В `config/config_test.go` добавлен новый тест `TestConfig_Validate_C2Limits` — табличный, минимум 12 кейсов:
- 4 на `=0` (по одному на каждое поле, ожидание: nil error)
- 4 на отрицательные (по одному на каждое поле, ожидание: error с substring имени поля)
- 4 на большие значения, например `1000` (по одному на каждое поле, ожидание: nil error — без потолка)

**AC-10:** В `config/config_test.go` добавлен новый тест `TestConfig_Defaults_C2Limits` — проверяет, что после `Load` (без `.ralph/config.yaml`) cfg содержит:
- `cfg.ReviewSessionFailedRetryLimit == DefaultReviewSessionFailedRetryLimit (3)`
- `cfg.ReviewMalformedRetryLimit == DefaultReviewMalformedRetryLimit (2)`
- `cfg.FormatterCallLimit == DefaultFormatterCallLimit (1)`
- `cfg.FilterToZeroEscalationLimit == DefaultFilterToZeroEscalationLimit (2)`

**AC-11:** В `config/constants_test.go` (если в нём уже есть тесты на default-константы — например, `TestDefaultMaxDecomposeDepth_Value` или аналогичные) добавлены 4 параллельных value-test'а для 4 новых констант. Если такой паттерн в файле отсутствует — value-test делается inline в `TestConfig_Defaults_C2Limits` (см. AC-10), отдельный файл не модифицируется.

**AC-12:** Существующие тесты `TestConfig_Validate_*` (config/config_test.go) НЕ модифицируются — новые проверки не должны ломать существующих кейсов. Базовая валидная фикстура (используется в существующих тестах) уже содержит ненулевые значения для 4 новых полей через `defaultConfig()` загруженных из `defaults.yaml` — поэтому существующие позитивные тесты остаются зелёными.

## Tasks / Subtasks

- [x] Task 1: Добавить 4 поля в `config.Config` struct (AC: #1)
  - [x] 1.1 Открыть `config/config.go`, найти блок struct `Config` (строки 26-87)
  - [x] 1.2 Вставить 4 поля после `EscalationBudgetUSD float64` (строка 79), до `FindingsChunkSize int` (строка 80)
  - [x] 1.3 Каждое поле — `int` тип, YAML-тег в snake_case
  - [x] 1.4 Сохранить порядок: `ReviewSessionFailedRetryLimit`, `ReviewMalformedRetryLimit`, `FormatterCallLimit`, `FilterToZeroEscalationLimit` (logical: review → formatter → filter)

- [x] Task 2: Добавить 4 default-константы в `const(...)` (AC: #2)
  - [x] 2.1 Открыть блок `const(...)` (config/config.go:107-128)
  - [x] 2.2 Добавить 4 новые exported константы в существующий блок (НЕ создавать новый блок — см. правило из code-quality-patterns.md «Group related constants into const block»)
  - [x] 2.3 Разместить после `DefaultDecomposeBranchFactor` (config.go:127)
  - [x] 2.4 Использовать untyped int literals: `DefaultReviewSessionFailedRetryLimit = 3` (НЕ `int = 3`)
  - [x] 2.5 Каждая константа имеет короткий inline-комментарий (например, `// 3 retries on review session crash without output (type 1)`)

- [x] Task 3: Расширить `config/defaults.yaml` 4 ключами (AC: #3)
  - [x] 3.1 Открыть `config/defaults.yaml`
  - [x] 3.2 Вставить 4 ключа после `escalation_budget_usd: 2.0` (строка 38), до `max_decompose_depth: 3` (строка 39)
  - [x] 3.3 Значения: `review_session_failed_retry_limit: 3`, `review_malformed_retry_limit: 2`, `formatter_call_limit: 1`, `filter_to_zero_escalation_limit: 2`

- [x] Task 4: Расширить `Config.Validate()` 4 проверками (AC: #5, #6)
  - [x] 4.1 Найти блок проверки `FindingsChunkSize` (config.go:406-411)
  - [x] 4.2 Вставить 4 новых проверки после неё, до проверки `MaxDecomposeDepth` (config.go:417)
  - [x] 4.3 Шаблон каждой проверки:
    ```go
    if c.<Field> < 0 {
        return fmt.Errorf("config: validate: <yaml_tag> must be >= 0, got %d", c.<Field>)
    }
    ```
  - [x] 4.4 ВАЖНО: НЕ добавлять верхний потолок (без `> N` проверок) — см. design v2.12 раздел «Без верхнего потолка»

- [x] Task 5: Добавить 2 sentinel'а в `config/errors.go` (AC: #7)
  - [x] 5.1 Открыть `config/errors.go`, найти блок `var (...)` (строки 9-13)
  - [x] 5.2 Добавить 2 sentinel'а после `ErrIncompleteRun`:
    ```go
    ErrReviewFormatBroken       = errors.New("review format broken: malformed retry limit reached")
    ErrFilterToZeroLimitReached = errors.New("filter-to-zero escalation limit reached")
    ```
  - [x] 5.3 НЕ создавать новый блок `var (...)` — расширить существующий (правило из code-quality-patterns.md)

- [x] Task 6: Расширить `TestErrNoTasks_Is_WrappedUnwraps` 6 новыми кейсами (AC: #8)
  - [x] 6.1 Открыть `config/errors_test.go`, найти таблицу в `TestErrNoTasks_Is_WrappedUnwraps` (строка 11+)
  - [x] 6.2 Добавить 6 новых кейсов в существующий слайс (НЕ создавать новый тест-функцию — см. правило `.claude/rules/test-naming-structure.md` «No standalone duplicates of table cases — merge into existing table»):
    - `{"ErrReviewFormatBroken unwraps", fmt.Errorf("runner: review: %w", ErrReviewFormatBroken), ErrReviewFormatBroken, true}`
    - `{"ErrReviewFormatBroken double-wrapped", fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", ErrReviewFormatBroken)), ErrReviewFormatBroken, true}`
    - `{"ErrReviewFormatBroken is not ErrFilterToZeroLimitReached", ErrReviewFormatBroken, ErrFilterToZeroLimitReached, false}`
    - `{"ErrFilterToZeroLimitReached unwraps", fmt.Errorf("runner: review: %w", ErrFilterToZeroLimitReached), ErrFilterToZeroLimitReached, true}`
    - `{"ErrFilterToZeroLimitReached double-wrapped", fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", ErrFilterToZeroLimitReached)), ErrFilterToZeroLimitReached, true}`
    - `{"ErrFilterToZeroLimitReached is not ErrReviewFormatBroken", ErrFilterToZeroLimitReached, ErrReviewFormatBroken, false}`

- [x] Task 7: Добавить `TestConfig_Validate_C2Limits` (AC: #9)
  - [x] 7.1 Расположить в `config/config_test.go`, рядом с существующими `TestConfig_Validate_*` тестами (поиск через grep)
  - [x] 7.2 Использовать тот же паттерн что в существующих validate-тестах (например, `mutate func(*Config)`)
  - [x] 7.3 Минимум 12 кейсов в табличном слайсе:
    | # | name | mutate | wantErr | errSubstr |
    |---|---|---|---|---|
    | 1 | `ReviewSessionFailedRetryLimit=0 accepted` | `c.ReviewSessionFailedRetryLimit = 0` | false | — |
    | 2 | `ReviewSessionFailedRetryLimit=-1 rejected` | `... = -1` | true | `"review_session_failed_retry_limit"` |
    | 3 | `ReviewSessionFailedRetryLimit=1000 accepted` | `... = 1000` | false | — |
    | 4 | `ReviewMalformedRetryLimit=0 accepted` | `... = 0` | false | — |
    | 5 | `ReviewMalformedRetryLimit=-1 rejected` | `... = -1` | true | `"review_malformed_retry_limit"` |
    | 6 | `ReviewMalformedRetryLimit=1000 accepted` | `... = 1000` | false | — |
    | 7 | `FormatterCallLimit=0 accepted` | `... = 0` | false | — |
    | 8 | `FormatterCallLimit=-1 rejected` | `... = -1` | true | `"formatter_call_limit"` |
    | 9 | `FormatterCallLimit=1000 accepted` | `... = 1000` | false | — |
    | 10 | `FilterToZeroEscalationLimit=0 accepted` | `... = 0` | false | — |
    | 11 | `FilterToZeroEscalationLimit=-1 rejected` | `... = -1` | true | `"filter_to_zero_escalation_limit"` |
    | 12 | `FilterToZeroEscalationLimit=1000 accepted` | `... = 1000` | false | — |
  - [x] 7.4 Базовая валидная фикстура — `*defaultConfig()` (загружает defaults.yaml)
  - [x] 7.5 На rejected-кейсах — `strings.Contains(err.Error(), errSubstr)` ассерт (НЕ `errors.Is` — это не sentinel-проверка, а message-content)

- [x] Task 8: Добавить `TestConfig_Defaults_C2Limits` (AC: #10)
  - [x] 8.1 Использовать существующий паттерн из `TestConfig_Defaults` (или аналогичного) в config_test.go
  - [x] 8.2 Загрузить cfg через `Load(CLIFlags{})` в `t.TempDir()` (no `.ralph/config.yaml` → defaults applied)
  - [x] 8.3 4 ассерта с использованием exported констант (НЕ магических чисел): `if cfg.ReviewSessionFailedRetryLimit != DefaultReviewSessionFailedRetryLimit`
  - [x] 8.4 Тест служит regression-guard'ом: если кто-то поменяет default в yaml без обновления константы — тест упадёт

- [x] Task 9 (опционально): Добавить value-tests для 4 новых констант в `config/constants_test.go` (AC: #11)
  - [x] 9.1 Сначала проверить grep'ом есть ли в файле паттерн `TestDefault<Name>_Value`
  - [x] 9.2 Если есть — добавить 4 новых value-теста (по 1 на константу)
  - [x] 9.3 Если паттерна нет — task 9 пропустить, AC-11 покрывается через `TestConfig_Defaults_C2Limits` (AC-10)

- [x] Task 10: Verify build + suite green
  - [x] 10.1 `go build ./...` — компиляция всего проекта
  - [x] 10.2 `go test ./config/...` — все тесты пакета `config` зелёные
  - [x] 10.3 `go vet ./...` — нет предупреждений
  - [x] 10.4 `make build` — финальный CI-параллельный sanity check

## Dev Notes

### Архитектурный контекст

**Цель story — фундамент для 28.3, 28.4, 28.5.** Эта story предоставляет:
- 4 конфигурируемых лимита (заменяют hardcoded константы из текущей версии — см. ниже)
- 2 sentinel'а для halt-семантики
- Валидацию `Config` для защиты от мусорных значений

**Без зависимостей.** Может выполняться параллельно с 28.2 и 28.8 (Уровень 0 — фундамент).

**Замена существующего `maxReviewFailedRetries`.** В текущем коде (предположительно в `runner/runner.go`) есть hardcoded константа `maxReviewFailedRetries` (см. design v2.11). В Story 28.4 эта константа удаляется и заменяется на `cfg.ReviewSessionFailedRetryLimit`. **В этой story константа НЕ трогается** — она остаётся работающей до 28.4. Эта story только добавляет новое поле, не разрывает existing-функционал.

**Семантика `=0` — design v2.12.** Полностью зафиксирована в design v2.12:
- Отрицательные значения **никогда** не имеют осмысленной интерпретации → отклоняем в `Validate`.
- `=0` = «не делать ни разу» (полезный режим: отладка промпта review без formatter, проверка halt-логики на первом fail).
- Без потолка — большие значения формально допустимы; естественные лимиты прогона (общий бюджет, время) сдержат пользователя.

**Имплементационный контракт `if count >= limit`** — реализуется в Story 28.4 (где этот код пишется). В этой story достаточно зафиксировать контракт в doc-comment константы или в комментарии к полю.

**Текст sentinel сообщений** — выбран из design v2.6/v2.11 (для `ErrReviewFormatBroken`) и v2.17 (для `ErrFilterToZeroLimitReached`). Текст должен быть descriptive — он попадёт в `error.Error()` через `errors.Unwrap`, и в логи Ralph через `RecordError("review_format_broken", ...)`.

**Размещение полей в struct.** Решение «после `EscalationBudgetUSD`, до `FindingsChunkSize`» обосновано:
- Тематическая близость: 4 новых поля — escalation/review лимиты, как и `EscalationBudgetUSD`/`MaxDecomposeDepth`/`DecomposeBranchFactor` рядом.
- Исключает конфликты с CLI-flags структурой (CLIFlags на config.go:92-103) — новые поля **не имеют** CLI-flags (их меняют только через config.yaml, не через ralph CLI), поэтому `applyCLIFlags` не модифицируется.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `config/config.go` | MODIFY | +4 поля в Config struct, +4 константы, +4 проверки в Validate |
| `config/defaults.yaml` | MODIFY | +4 ключа |
| `config/errors.go` | MODIFY | +2 sentinel в существующий var-блок |
| `config/config_test.go` | MODIFY | +`TestConfig_Validate_C2Limits` (12 кейсов), +`TestConfig_Defaults_C2Limits` |
| `config/errors_test.go` | MODIFY | +6 кейсов в существующую таблицу `TestErrNoTasks_Is_WrappedUnwraps` |
| `config/constants_test.go` | MODIFY conditionally | +4 value-test'а ЕСЛИ файл уже содержит этот паттерн (см. Task 9) |

### Project Structure Notes

- **`config` остаётся leaf-пакетом** (CLAUDE.md: «config = leaf package, depends on nothing»). 4 новых поля + 2 sentinel'а не вводят новых импортов.
- **Никаких CLI-flags** для новых полей. Они меняются только через `config.yaml`. Это сознательное решение — overrides per-run для C-2 fix не нужны (типичные пользовательские правки делаются на уровне проекта, через `.ralph/config.yaml`). При появлении необходимости — отдельная story.
- **Pricing struct, Plan struct, прочие неизменны** — модификация ограничена 6 файлами выше.
- **Backward compatibility:** существующие `.ralph/config.yaml` без новых ключей продолжают работать — yaml.v3 неизвестные поля игнорирует, defaults.yaml поставляет fallback значения.

### Critical Patterns

**Untyped int constants.** В существующем `const(...)` блоке смешан `DefaultEscalationBudgetUSD float64 = 2.0` (typed) и остальные untyped (`DefaultMinProgressTurns = 3`). Согласно правилу из `.claude/rules/code-quality-patterns.md` (Story 22.1): «Typed constant in untyped const block» — для int-констант **используем untyped literal** `DefaultReviewSessionFailedRetryLimit = 3` (НЕ `int = 3`). Это сохраняет уникальность typed-константы (только `DefaultEscalationBudgetUSD float64 = 2.0` остаётся typed, все int — untyped).

**Sentinel error wording.** Текст sentinel должен быть informative — он попадает в `err.Error()` напрямую (sentinel not wrapped) и в `errors.Unwrap` chain (когда wrapped). Формулировки выбраны не случайно:
- `"review format broken: malformed retry limit reached"` — описывает что лимит достигнут на типах 2/3 (malformed/partial verdict).
- `"filter-to-zero escalation limit reached"` — описывает что filter-to-zero escalation повторился N раз.

Не упрощать до `"review broken"` — теряется контекст для оператора, читающего логи в проде.

**Validate проверки — substring grep'абельность.** Текст ошибки `"review_session_failed_retry_limit must be >= 0, got %d"` явно содержит **YAML-имя** поля (snake_case), не Go-имя (CamelCase). Это нужно для:
- Логов: пользователь читает `.ralph/config.yaml` — видит `review_session_failed_retry_limit: -1` — получает ошибку с тем же именем.
- Тестов: ассерт `strings.Contains(err.Error(), "review_session_failed_retry_limit")` (Task 7.5) работает только при snake_case-formulation.

**`if count >= limit` контракт.** Этот код — задача Story 28.4, не 28.7. В этой story только добавляется поле и валидация. Тестов на runtime-behaviour `if count >= limit` в этой story нет (это integration/runner-tests из 28.4).

**`TestErrNoTasks_Is_WrappedUnwraps` — расширяем, не дублируем.** Правило из `.claude/rules/test-naming-structure.md`: «No standalone duplicates of table cases — merge into existing table». Не создавать `TestErrReviewFormatBroken_*` — добавить кейсы в существующую таблицу.

**`TestConfig_Validate_C2Limits` — отдельная функция.** Хотя предыдущее правило говорит «merge into existing table», для validate-тестов в config_test.go нет единой большой таблицы (есть несколько `TestConfig_Validate_*` функций по тематике). Создаём новую функцию по тематической однородности — все 4 новых поля принадлежат C-2 fix как одной фиче.

**Никаких конфликтов с `applyEscalationDefaults`.** Эта функция (config.go:171-196) применяет defaults ПОСЛЕ yaml.Unmarshal — для 4 новых полей **defaults уже в yaml-файле**, поэтому после Unmarshal они не нулевые. `applyEscalationDefaults` для них НЕ нужен. НЕ добавлять туда `if cfg.ReviewSessionFailedRetryLimit == 0 { ... }` — это сломает семантику `=0` («не делать ни разу»): пользователь явно ставит `=0`, applyEscalationDefaults перезатрёт на 3. **Antipattern явно запрещён.**

**Базовая валидная фикстура для validate-тестов.** Использовать `*defaultConfig()` (приватная функция, доступна в тестах того же пакета) — она возвращает `Config` с дефолтами из `defaults.yaml`. После `mutate(c)` остальные поля валидны → ошибка идёт **только** от мутированного поля.

### References

- [Source: docs/epics/epic-28-c2-review-capitulation-fix-stories.md#Story 28.7] — Полные AC и Gherkin сценарии
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.6] — Лимиты вынесены в Config (configurable, не hardcoded), defaults
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.11] — Два счётчика (тип 1 vs типы 2+3), `ReviewSessionFailedRetryLimit` как замена `maxReviewFailedRetries`
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.12] — Семантика `=0`, отрицательные → ошибка, без потолка
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.17] — `ErrFilterToZeroLimitReached` sentinel, `FilterToZeroEscalationLimit`
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.26] — Финальное закрепление 4 лимитов и 2 sentinel'ов
- [Source: config/config.go:26-87] — Текущая `Config` struct (точка модификации)
- [Source: config/config.go:107-128] — Текущий `const(...)` блок (точка добавления констант)
- [Source: config/config.go:295-424] — Текущий `Validate` метод (точка добавления проверок)
- [Source: config/config.go:171-196] — `applyEscalationDefaults` (НЕ модифицируется)
- [Source: config/defaults.yaml:38-39] — Точка вставки 4 новых ключей
- [Source: config/errors.go:9-13] — Текущий `var(...)` блок sentinel'ов (точка расширения)
- [Source: config/errors_test.go:11-27] — Существующий sentinel unwrap test table (точка расширения)
- [Source: .claude/rules/code-quality-patterns.md] — «Magic string defaults», «Group related constants», «Typed constant in untyped const block», «New sentinels must be added to existing sentinel unwrap test table»
- [Source: .claude/rules/test-naming-structure.md] — «No standalone duplicates of table cases»

### Prerequisites

Нет (фундамент для 28.3, 28.4, 28.5).

### Downstream impact

- **Story 28.4** использует `cfg.ReviewSessionFailedRetryLimit`, `cfg.ReviewMalformedRetryLimit`, удаляет старую константу `maxReviewFailedRetries`, использует sentinel `ErrReviewFormatBroken` для halt.
- **Story 28.5** использует `cfg.FormatterCallLimit` для ограничения formatter-вызовов на задачу.
- **Story 28.3** использует `cfg.FilterToZeroEscalationLimit` и sentinel `ErrFilterToZeroLimitReached` для собственной обвязки filter-to-zero.

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-sonnet-4-6

### Debug Log References

### Completion Notes List

- 2026-04-26 implement: 4 поля добавлены в `Config` struct после `EscalationBudgetUSD`, до `FindingsChunkSize` (group-comment описывает семантику `=0` и контракт `if count >= limit`). `gofmt` распространил выравнивание на соседние строки struct — это ожидаемое cosmetic-изменение.
- 4 untyped int default-константы (`DefaultReviewSessionFailedRetryLimit=3`, `DefaultReviewMalformedRetryLimit=2`, `DefaultFormatterCallLimit=1`, `DefaultFilterToZeroEscalationLimit=2`) добавлены в существующий блок `const(...)` после `DefaultDecomposeBranchFactor`. Использованы untyped literals по правилу из Story 22.1.
- `config/defaults.yaml` расширен 4 ключами после `escalation_budget_usd: 2.0` и до `max_decompose_depth: 3`.
- `Config.Validate()` расширен 4 проверками `< 0` после блока `FindingsChunkSize` (строки 412-426 после изменений). Каждая проверка возвращает ошибку с substring имени YAML-поля. Без верхнего потолка.
- 2 sentinel'а добавлены в существующий `var(...)` блок `config/errors.go` после `ErrIncompleteRun` с тематическим комментарием (v2.6/v2.11/v2.17).
- `applyEscalationDefaults` НЕ модифицирован — antipattern явно запрещён в Dev Notes (сломает семантику `=0`).
- `maxReviewFailedRetries` константа НЕ удалена (graceful migration — Story 28.4 переключит на `cfg.ReviewSessionFailedRetryLimit`).
- Существующий `TestErrNoTasks_Is_WrappedUnwraps` расширен 6 кейсами в той же таблице (правило «merge into existing table»).
- Новый `TestConfig_Validate_C2Limits` — 12 табличных кейсов (4 zero-accepted + 4 negative-rejected + 4 large-1000-accepted), используется `defaultConfig()` + `applyPlanDefaults` + `applyEscalationDefaults` для базовой валидной фикстуры (необходимо т.к. `defaults.yaml` не содержит `plan_context_budget`).
- Новый `TestConfig_Defaults_C2Limits` — round-trip через `Load()` в `t.TempDir()` без `.ralph/config.yaml`, ассерты против exported констант (regression-guard от drift между yaml и константами).
- `config/constants_test.go` расширен 4 value-тестами (паттерн `Test<Const>_Value` уже есть в файле — AC-11 condition выполнено, добавлены параллельные тесты).
- Verification: `go build ./...` clean, `go vet ./...` clean, `go test ./config/...` PASS, `go test ./...` PASS (все 8 пакетов).

### File List

- `config/config.go` — MODIFIED: +4 поля в `Config` struct, +4 default-константы в `const(...)` блок, +4 проверки в `Validate()`. `gofmt` cosmetic re-alignment.
- `config/defaults.yaml` — MODIFIED: +4 ключа после `escalation_budget_usd`.
- `config/errors.go` — MODIFIED: +2 sentinel'а в существующий `var(...)` блок.
- `config/config_test.go` — MODIFIED: +`TestConfig_Validate_C2Limits` (12 кейсов), +`TestConfig_Defaults_C2Limits`.
- `config/errors_test.go` — MODIFIED: +6 кейсов в существующую таблицу `TestErrNoTasks_Is_WrappedUnwraps`.
- `config/constants_test.go` — MODIFIED: +4 value-тестa (`TestDefaultReviewSessionFailedRetryLimit_Value`, `TestDefaultReviewMalformedRetryLimit_Value`, `TestDefaultFormatterCallLimit_Value`, `TestDefaultFilterToZeroEscalationLimit_Value`).

## Code Review (2026-04-26)

**Reviewer:** reviewer (epic-28-c2-fix team)
**Verdict:** **PASS** — ready for done
**Findings:** 0 CRITICAL, 0 HIGH, 0 MEDIUM, 0 LOW

### Build / vet / tests verification

- `go build ./...` — clean.
- `go vet ./...` — clean.
- `go test ./...` — все 8 пакетов PASS (config 0.16s, runner 10.6s, full suite зелёный).
- `go fmt ./config/...` — clean (no diff).
- New tests verified individually: `TestConfig_Validate_C2Limits` 12/12 cases PASS, `TestConfig_Defaults_C2Limits` PASS, `TestErrNoTasks_Is_WrappedUnwraps` 16 cases PASS (10 existing + 6 new), 4 `TestDefault*_Value` PASS.

### AC coverage (все 12 AC реализованы)

| AC | Файл / строка | Статус |
|---|---|---|
| AC-1 | `config/config.go:86-89` (4 fields после `EscalationBudgetUSD`, до `FindingsChunkSize`) | реализовано |
| AC-2 | `config/config.go:141-144` (4 untyped int Default* константы в существующем const-блоке) | реализовано |
| AC-3 | `config/defaults.yaml:39-42` (4 ключа после `escalation_budget_usd`, до `max_decompose_depth`) | реализовано |
| AC-4 | `config/config.go:80-85` group-comment + `config/config.go:139-140` const-block comment явно фиксируют семантику `=0` и контракт `if count >= limit` | реализовано |
| AC-5 | `config/config.go:432-443` 4 проверки `< 0`, каждая с YAML-snake_case substring в error message, без верхнего потолка | реализовано |
| AC-6 | `=0` accepted — подтверждено 4 кейсами в `TestConfig_Validate_C2Limits` (PASS) | реализовано |
| AC-7 | `config/errors.go:14-15` 2 sentinels в существующий var-блок после `ErrIncompleteRun`, текст ошибок точно совпадает с AC | реализовано |
| AC-8 | `config/errors_test.go:28-34` 6 новых кейсов в существующую таблицу `TestErrNoTasks_Is_WrappedUnwraps` (по 3 на каждый sentinel: unwrap single, double-wrap, cross-type negative) | реализовано |
| AC-9 | `config/config_test.go:2305-2350` `TestConfig_Validate_C2Limits` — 12 табличных кейсов (4 zero-accepted + 4 negative-rejected + 4 large-1000-accepted), `strings.Contains` для substring check | реализовано |
| AC-10 | `config/config_test.go:2364-2389` `TestConfig_Defaults_C2Limits` — round-trip через `Load(CLIFlags{})` в `t.TempDir()` без `.ralph/config.yaml`, 4 ассерта против exported констант | реализовано |
| AC-11 | `config/constants_test.go:135-160` 4 параллельных `TestDefault<Field>_Value` (паттерн в файле уже был — Task 9 condition выполнена) | реализовано |
| AC-12 | Существующие `TestConfig_Validate_*` НЕ модифицированы (verified: только новый `TestConfig_Validate_C2Limits` добавлен после `TestConfig_Validate_ValidEscalationFields`) | соблюдено |

### Production code claims verification

- ✅ **4 проверки в Validate, не 1.** `config/config.go:432, 435, 438, 441` — четыре отдельных `if c.<Field> < 0 { return fmt.Errorf(...) }` блока.
- ✅ **Substring имени поля во всех ошибках.** Каждая ошибка содержит snake_case YAML-имя (`review_session_failed_retry_limit`, `review_malformed_retry_limit`, `formatter_call_limit`, `filter_to_zero_escalation_limit`) — для grep'абельности в логах и совпадения с user-facing yaml-конфигом.
- ✅ **6 sentinel cases в errors_test.** `config/errors_test.go:28-34` — три кейса на `ErrReviewFormatBroken` (unwrap, double-wrap, negative cross-type) + три на `ErrFilterToZeroLimitReached` (симметрично). Существующая таблица расширена, новая функция НЕ создана (соблюдено правило `test-naming-structure.md`).
- ✅ **`applyEscalationDefaults` НЕ модифицирован** (`config/config.go:188-213`). Antipattern из Dev Notes избегнут — иначе пользователь, явно указавший `=0` в yaml, получил бы перезатёртое значение `3`.
- ✅ **`maxReviewFailedRetries` НЕ удалена** — graceful migration через 28.4 (developer claim корректен).
- ✅ **Untyped int literals.** `config/config.go:141-144` — все 4 константы `= 3`/`= 2`/`= 1`/`= 2` без `int =`. Согласуется с правилом «Typed constant in untyped const block» (Story 22.1).
- ✅ **Никаких CLI-flags.** `applyCLIFlags` (`config/config.go:217+`) НЕ модифицирован — поля доступны только через config.yaml, что соответствует Dev Notes решению.
- ✅ **Размещение полей соответствует AC** — между `EscalationBudgetUSD` (line 79) и `FindingsChunkSize` (теперь line 90), тематическая близость с другими escalation-лимитами.
- ✅ **Backward compat: существующие тесты не сломаны** — `defaults.yaml` поставляет ненулевые значения, поэтому `Validate()` для базовой фикстуры проходит.

### Naming convention check

- ✅ `TestConfig_Validate_C2Limits` — `Test<Type>_<Method>_<Scenario>` (Type=`Config`, Method=`Validate`, Scenario=`C2Limits`).
- ✅ `TestConfig_Defaults_C2Limits` — `Test<Type>_<Aspect>_<Scenario>` (близко к конвенции).
- ✅ `TestDefault<Field>_Value` × 4 — паттерн уже использовался в `constants_test.go`, новые тесты симметричны.

### LOW findings

Не обнаружено. Все спецификации story точно выполнены, тестовая структура корректна, naming convention соблюдена, error wrapping consistent, dev claims подтверждены.

Story готова к done.
