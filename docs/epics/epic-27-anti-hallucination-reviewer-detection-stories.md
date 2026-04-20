# Epic 27: Anti-Hallucination Reviewer Detection — Stories

**Scope:** AC-1..AC-5
**Stories:** 5 (27.1, 27.2, 27.3, 27.4, 27.5)
**PRD:** [docs/prd-anti-hallucination.md](../prd-anti-hallucination.md)
**Architecture:** [docs/architecture-anti-hallucination.md](../architecture-anti-hallucination.md)

**Контекст:**
Reviewer (LLM) иногда галлюцинирует — находит несуществующие проблемы в коде, который уже корректно реализован. Это вводит executor в бесконечную петлю: executor видит findings → пытается исправить → ничего не меняет (код правильный) → `consecutiveNoCommit++` → STUCK. Epic 27 добавляет два механизма обнаружения: P1 (executor явно маркирует ложный finding через `[FINDINGS_INVALID]` в stdout) и P3 (runner автоматически обнаруживает повторяющиеся findings по hash'у за 2 цикла). Оба механизма фильтруют галлюцинированные findings, позволяя реальным замечаниям продолжать обрабатываться.

**Структура зависимостей:**
```
27.1 findings.go ─────────┬──→ 27.2 P3 (review-петля) ──┐
                           │                              ├──→ 27.4 execute.md + integration tests
27.5 preflight.go ──(нет зависимостей)                   │
                           └──→ 27.3 P1 (execute-петля) ─┘
```

Параллельный старт: **27.1** + **27.5**
После 27.1: **27.2** + **27.3** параллельно
После 27.2 + 27.3: **27.4**

---

## Context Validation

**Загруженные документы:**
- ✓ PRD: `docs/prd-anti-hallucination.md` — 1 файл (194 строки)
- ✓ Architecture: `docs/architecture-anti-hallucination.md` — 1 файл, статус READY FOR IMPLEMENTATION, 12/12 validation checks passed
- ○ UX Design: не найден (backend-only фича, UI не требуется)

**Валидация prerequisites:**
- PRD: ✅ Завершён (stepsCompleted: [1], feature: anti-hallucination-reviewer-detection)
- Architecture: ✅ Завершён (stepsCompleted: [1..8], status: complete, 12/12 party mode validation)

---

## Functional Requirements Inventory

| ID | Описание | Источник |
|---|---|---|
| FR-AH-1 | P3: Детекция повторяющихся findings по hash (2 одинаковых цикла + taskHashCommitted) | PRD AC-1 |
| FR-AH-2 | P1: Маркер `[FINDINGS_INVALID: id=N reason=...]` от executor — парсинг из stdout | PRD AC-2 |
| FR-AH-3 | Разграничение: галлюцинация (фильтрация) ≠ реальный stuck (эскалация) | PRD AC-3 |
| FR-AH-4 | Структурированное логирование: event=hallucination_detected, finding_filtered, findings_all_filtered | PRD AC-4 |
| FR-AH-5 | NumberFindings: добавлять `<!-- finding:N -->` к `### [SEVERITY]` заголовкам в review-findings.md | Architecture AD-4 |
| NFR-AH-1 | Фильтрация findings НЕ влияет на `consecutiveNoCommit` счётчик | PRD AC-3 |
| NFR-AH-2 | Отфильтрованные findings → clean state (через строки 1964-1975), не "skipped" | Architecture AD-6 |

---

---

### Story 27.1: `findings.go` — NumberFindings + RemoveFindings

**User Story:**
Как разработчик, я хочу иметь функции `NumberFindings` и `RemoveFindings` в новом файле `runner/findings.go`, чтобы runner мог нумеровать finding'и для P1-маркера и точечно удалять конкретные finding'и из `review-findings.md`.

**Acceptance Criteria:**

```gherkin
Scenario: NumberFindings — basic numbering (FR-AH-5, AD-4)
  Given review-findings.md with 3 ### [SEVERITY] headers:
    ### [MAJOR] Функция не обрабатывает ошибки
    ### [MINOR] Пропущен test case
    ### [INFO] Улучшение именования
  When NumberFindings(findingsPath) called
  Then file contains:
    ### [MAJOR] Функция не обрабатывает ошибки <!-- finding:1 -->
    ### [MINOR] Пропущен test case <!-- finding:2 -->
    ### [INFO] Улучшение именования <!-- finding:3 -->

Scenario: NumberFindings — idempotent re-numbering (FR-AH-5, AD-4)
  Given review-findings.md already has <!-- finding:N --> comments
  When NumberFindings(findingsPath) called second time
  Then all existing <!-- finding:\d+ --> stripped first
  And re-numbered from 1
  And no duplicate comments

Scenario: NumberFindings — no headers (FR-AH-5)
  Given review-findings.md without ### [SEVERITY] headers
  When NumberFindings(findingsPath) called
  Then returns nil (no error)
  And file unchanged

Scenario: NumberFindings — file not found (FR-AH-5)
  Given non-existent findingsPath
  When NumberFindings(findingsPath) called
  Then returns error wrapping os.ErrNotExist

Scenario: RemoveFindings — remove single finding (FR-AH-2, AD-5)
  Given review-findings.md with 3 numbered findings
  When RemoveFindings(findingsPath, []int{2}) called
  Then finding section with <!-- finding:2 --> removed from file
  And findings 1 and 3 remain in file
  And returns []ReviewFinding containing findings 1 and 3

Scenario: RemoveFindings — remove multiple IDs (FR-AH-2)
  Given review-findings.md with 3 numbered findings
  When RemoveFindings(findingsPath, []int{1, 3}) called
  Then findings 1 and 3 removed from file
  And only finding 2 remains
  And returns []ReviewFinding{finding2}

Scenario: RemoveFindings — ID not found (FR-AH-2)
  Given review-findings.md with findings numbered 1, 2
  When RemoveFindings(findingsPath, []int{5}) called
  Then file unchanged
  And returns original []ReviewFinding (both findings)
  And no error returned

Scenario: RemoveFindings — remove all → empty (FR-AH-2, AD-6)
  Given review-findings.md with 2 numbered findings
  When RemoveFindings(findingsPath, []int{1, 2}) called
  Then file becomes empty (or only non-finding content remains)
  And returns nil or empty slice

Scenario: RemoveFindings — file not found (FR-AH-2)
  Given non-existent findingsPath
  When RemoveFindings(findingsPath, []int{1}) called
  Then returns nil, error wrapping os.ErrNotExist
```

**Technical Notes:**
- Новый файл: `runner/findings.go`
- Новый файл тестов: `runner/findings_test.go`
- Тесты: `TestNumberFindings_Basic`, `TestNumberFindings_Idempotent`, `TestNumberFindings_NoHeaders`, `TestNumberFindings_FileNotFound`, `TestRemoveFindings_ByID`, `TestRemoveFindings_Multiple`, `TestRemoveFindings_NotFound`, `TestRemoveFindings_AllRemoved`, `TestRemoveFindings_FileNotFound`
- `NumberFindings` алгоритм: (1) читаем файл, (2) strip всех `<!-- finding:\d+ -->` через regexp, (3) находим все `### [SEVERITY]` headers, (4) добавляем `<!-- finding:N -->` после каждого, (5) пишем обратно
- Regexp для идемпотентности: `regexp.MustCompile("<!-- finding:\\d+ -->")` — пакетный strip перед re-нумерацией
- `ReviewFinding` struct импортируется из `runner/metrics.go` — используется как возвращаемый тип
- Для парсинга remaining findings: `Severity` из `### [SEVERITY]` header, `Description` из первой строки секции
- `t.TempDir()` для изоляции всех файловых тестов
- Именование тестов: `Test<Type>_<Method>_<Scenario>` — `TestNumberFindings_Basic`, `TestRemoveFindings_ByID` и т.д.

**Prerequisites:** Нет

---

### Story 27.2: P3 Hallucination Detection in Review Loop

**User Story:**
Как разработчик, я хочу чтобы runner автоматически обнаруживал галлюцинирующие findings после 2 одинаковых review-циклов при наличии коммита задачи, чтобы бесконечная петля галлюцинации автоматически завершалась переходом задачи в clean state.

**Acceptance Criteria:**

```gherkin
Scenario: hallucinationHash — order-independent (AC-1, AD-2)
  Given []ReviewFinding: [{Severity:"MAJOR", Description:"X", Agent:"a"}, {Severity:"MINOR", Description:"Y", Agent:"b"}]
  When hallucinationHash called with findings in reversed order
  Then result equals hash of original order
  And hash is 16 hex characters (8 bytes SHA-256)

Scenario: hallucinationHash — different findings → different hash (AC-1, AD-2)
  Given finding set A: Description="missing error handling"
  And finding set B: Description="wrong return value"
  When hallucinationHash called for each
  Then hashes differ

Scenario: hallucinationHash — File/Line excluded from hash (AC-1, AD-2)
  Given two identical findings except File="foo.go" vs File="bar.go" and Line=10 vs Line=20
  When hallucinationHash called for each
  Then hashes are equal (File and Line excluded per AD-2)

Scenario: P3 variables initialized at task start (AC-1, AD-1)
  Given runner/runner.go Execute() review-цикл начинается для новой задачи
  When task processing starts
  Then prevFindingsHash := "" initialized near existing prevFindingsText variable
  And hallucCount := 0 initialized

Scenario: P3 — first cycle does NOT trigger (AC-1, AD-3)
  Given prevFindingsHash = "" (initial state)
  And currentHash = "abc12345abcd1234"
  When P3 condition checked: currentHash == prevFindingsHash && prevFindingsHash != ""
  Then guard "" prevents increment (prevFindingsHash != "" is false)
  And hallucCount stays 0
  And normal flow continues

Scenario: P3 — triggers after 2 identical cycles with committed task (AC-1, AD-3)
  Given task has [task:XXXX] commit present in last 50 git log entries
  And review cycle 1: currentHash = "abc12345abcd1234"
    → prevFindingsHash updated to "abc12345abcd1234"
    → hallucCount = 0 (first cycle doesn't count — prevFindingsHash was "")
  And review cycle 2: currentHash = "abc12345abcd1234" (identical)
    → hash == prevFindingsHash && prevFindingsHash != "" → true
    → taskHashCommitted returns true
  When hallucCount incremented → hallucCount == 1 → then next check hallucCount >= 2
  Then rr.Findings = nil
  And event=hallucination_detected logged with: event, task, method="p3", findings_count, hash, hallucinationCount
  And existing code lines 1964-1975 handles exit: ClearFindingsFile + SkipTask + break

Scenario: P3 — NOT triggered when findings change between cycles (AC-1)
  Given review cycle 1: currentHash = "abc12345abcd1234"
  And review cycle 2: currentHash = "def67890def67890" (reviewer rephrased finding)
  When hash comparison runs
  Then hallucCount = 0 (counter resets because hash changed)
  And no filtering applied

Scenario: P3 — NOT triggered without committed task (AC-1, AD-3)
  Given currentHash == prevFindingsHash (identical consecutive)
  And taskHashCommitted(ctx, git, taskText) returns false (no [task:XXXX] in log)
  When P3 condition checked
  Then hallucCount NOT incremented
  And no filtering applied

Scenario: prevFindingsHash reset on new commit at 6 locations (AC-1, AD-1)
  Given executor makes new commit (consecutiveNoCommit resets to 0)
  When reset code executes at lines 1591, 1600, 1707, 1712, 2139, 2145
  Then prevFindingsHash = "" at each reset point
  And hallucCount = 0 at each reset point

Scenario: prevFindingsHash updated at end of each review cycle (AC-1, AD-7)
  Given review cycle completes without P3 trigger
  When cycle end reached (near reviewCycles++ at ~line 2117)
  Then prevFindingsHash = currentHash saved for next cycle comparison
```

**Technical Notes:**
- Файл: `runner/runner.go`
- ADD ~строка 1212: `prevFindingsHash := ""`; `hallucCount := 0` — рядом с `prevFindingsText`
- ADD ~строка 1870: P3 block — после `rr, err := r.ReviewFn(ctx, rc)`, до `FilterBySeverity` (~строка 1990)
- ADD ~строка 2114: `prevFindingsHash = currentHash` — рядом с `prevFindingsText = ...`
- MODIFY 6 reset points (строки 1591, 1600, 1707, 1712, 2139, 2145): добавить `prevFindingsHash = ""; hallucCount = 0`
- ADD нижняя часть runner.go: `func hallucinationHash(findings []ReviewFinding) string` — sort.Strings ключей, sha256.Sum256[:8]
- Зависимости `crypto/sha256`, `encoding/hex`, `sort`, `strings` — уже используются в пакете
- Тесты в `runner/runner_test.go`: `TestHallucinationHash_OrderIndependent`, `TestHallucinationHash_Different`, `TestHallucinationHash_FileLineExcluded`

**Prerequisites:** 27.1 (ReviewFinding type используется в hallucinationHash)

---

### Story 27.3: P1 `[FINDINGS_INVALID]` Parser in Execute Loop

**User Story:**
Как разработчик, я хочу чтобы runner парсил маркеры `[FINDINGS_INVALID: id=N reason=...]` из stdout execute-сессии и удалял помеченные finding'и, чтобы executor мог явно и быстро сигнализировать о ложных замечаниях начиная с первого цикла.

**Acceptance Criteria:**

```gherkin
Scenario: parseInvalidFindingIDs — single marker (AC-2, AD-5)
  Given stdout = "some output\n[FINDINGS_INVALID: id=2 reason=already implemented]\nmore output"
  When parseInvalidFindingIDs(stdout) called
  Then returns []int{2}

Scenario: parseInvalidFindingIDs — multiple markers (AC-2, AD-5)
  Given stdout contains:
    "[FINDINGS_INVALID: id=1 reason=no issue at all]"
    "[FINDINGS_INVALID: id=3 reason=already handled at line 47]"
  When parseInvalidFindingIDs(stdout) called
  Then returns []int{1, 3} (sorted ascending, deduplicated)

Scenario: parseInvalidFindingIDs — duplicate IDs deduplicated (AC-2)
  Given stdout with "[FINDINGS_INVALID: id=2 reason=x]" appearing twice
  When parseInvalidFindingIDs(stdout) called
  Then returns []int{2} (single entry, deduplication applied)

Scenario: parseInvalidFindingIDs — malformed marker (AC-2)
  Given stdout with "[FINDINGS_INVALID: ]" (no id= field)
  When parseInvalidFindingIDs(stdout) called
  Then returns nil or empty slice (no panic, no error)

Scenario: parseInvalidFindingIDs — empty stdout (AC-2)
  When parseInvalidFindingIDs("") called
  Then returns nil or empty slice (no panic)

Scenario: P1 integration — marker found → finding removed (AC-2, AD-6)
  Given execute session produces stdout with "[FINDINGS_INVALID: id=1 reason=code correct at line 47]"
  And review-findings.md has 2 findings numbered by NumberFindings (<!-- finding:1 --> and <!-- finding:2 -->)
  When P1 code runs after session.ParseResult (~line 1429)
  Then RemoveFindings(findingsPath, []int{1}) called
  And finding 1 removed from review-findings.md
  And finding 2 remains unchanged in file
  And event=finding_filtered logged with id=1, reason="code correct at line 47"
  And rr.Findings updated in-memory to []ReviewFinding{finding2}

Scenario: P1 — all findings removed → clean state exit (AC-2, AD-6)
  Given executor invalidates all findings: stdout with ids={1,2}
  And review-findings.md has exactly 2 numbered findings
  When RemoveFindings removes both
  Then rr.Findings = nil/empty
  And event=findings_all_filtered logged with method="p1"
  And existing lines 1964-1975 trigger: ClearFindingsFile + SkipTask + break

Scenario: P1 — no markers → no action (AC-2)
  Given stdout without any [FINDINGS_INVALID] markers
  When parseInvalidFindingIDs returns empty slice
  Then RemoveFindings NOT called
  And review-findings.md unchanged

Scenario: NumberFindings called after ReviewFn (AC-2, AD-4)
  Given ReviewFn returns findings and writes review-findings.md
  When review cycle processes result
  Then NumberFindings(findingsPath) called immediately after ReviewFn completes
  And before executor phase starts
  And review-findings.md visible to executor contains <!-- finding:N --> comments
```

**Technical Notes:**
- Файл: `runner/runner.go`
- ADD package-level: `var findingsInvalidRe = regexp.MustCompile("`\[FINDINGS_INVALID:\s*id=(\d+)[^\]]*\]`")`
- ADD нижняя часть runner.go: `func parseInvalidFindingIDs(stdout string) []int` — FindAllStringSubmatch + sort + deduplicate
- ADD ~строка 1429 (execute-петля): P1 block после `session.ParseResult(raw, elapsed)`, перед `headChanged` check
- ADD ~строка 1850 (review-петля): `NumberFindings(findingsPath)` сразу после `r.ReviewFn(ctx, rc)` успешно вернул
- `regexp` уже используется в пакете
- Тесты в `runner/runner_test.go`: `TestParseInvalidFindingIDs_Basic`, `TestParseInvalidFindingIDs_Multiple`, `TestParseInvalidFindingIDs_Dedup`, `TestParseInvalidFindingIDs_Invalid`

**Prerequisites:** 27.1 (RemoveFindings)

---

### Story 27.4: execute.md Instructions + Integration Tests

**User Story:**
Как executor (LLM-агент), я хочу видеть в промпте `execute.md` чёткую инструкцию когда и как писать `[FINDINGS_INVALID]`, чтобы явно сигнализировать о ложных замечаниях ревьюера и ускорять выход из петли галлюцинации.

**Acceptance Criteria:**

```gherkin
Scenario: execute.md — FINDINGS_INVALID instruction present (AC-2)
  Given runner/prompts/execute.md
  When file content read
  Then contains "[FINDINGS_INVALID: id=<N> reason=<explanation>]" template string
  And instruction states: use when finding verified wrong / code already correct
  And instruction states: N comes from <!-- finding:N --> comment in review-findings.md
  And includes example: [FINDINGS_INVALID: id=2 reason=error handling present at line 47]
  And instruction states: ONLY use when you have verified the code is correct

Scenario: Integration — P3 detection after 2 identical review cycles (AC-1, AC-5)
  Given mock setup:
    task text = "implement foo" (hash = XXXX)
    mock git log contains "[task:XXXX]" in last 50 entries
    mock ReviewFn returns same findings twice:
      [{Severity:"MAJOR", Description:"missing impl", Agent:"review"}]
    mock executor makes no new commit (headChanged=false both times)
  When Execute() processes 2+ review cycles
  Then hallucCount reaches threshold (≥2)
  And event=hallucination_detected logged (captured via log)
  And task transitions to done via clean-state path (SkipTask called or task marked [x])
  And consecutiveNoCommit counter NOT incremented by filtering action

Scenario: Integration — P3 reset when executor commits (AC-1, AC-5)
  Given mock ReviewFn returns identical findings in cycles 1 and 2
  But mock executor commits between cycle 1 and cycle 2 (headChanged=true)
  When Execute() processes review cycles
  Then prevFindingsHash reset to "" on commit detection
  And P3 does NOT trigger (hallucCount stays 0 after reset)
  And normal flow continues without SkipTask

Scenario: Integration — P1 removes specific finding (AC-2, AC-5)
  Given review-findings.md has 2 findings after NumberFindings call
  And mock execute session stdout = "[FINDINGS_INVALID: id=1 reason=test passes]"
  When P1 processing runs after ParseResult
  Then finding 1 removed from review-findings.md (verified by file content)
  And finding 2 remains in file (verified by file content)
  And event=finding_filtered logged with id=1

Scenario: Integration — mixed: 1 hallucinated + 1 real finding (AC-3, AC-5)
  Given review-findings.md has:
    finding 1 (hallucinated — executor writes FINDINGS_INVALID: id=1)
    finding 2 (real — executor fixes and commits)
  When P1 filters finding 1
  Then review-findings.md contains only finding 2
  And executor continues to address finding 2 in next cycle
  And consecutiveNoCommit not affected by P1 filtering of finding 1

Scenario: consecutiveNoCommit isolation from P3 filtering (AC-3)
  Given P3 triggers: rr.Findings = nil set
  When clean-state exit via lines 1964-1975 runs
  Then consecutiveNoCommit value unchanged at point of filtering
  And task completion recorded as normal clean state (not escalation)
  And no ErrStuck raised from filtering action
```

**Technical Notes:**
- Файл: `runner/prompts/execute.md` — добавить блок в секцию "Signals" (после ENV_BLOCKED сигнала, см. Architecture AD-5 секция 3.5)
- Тесты: `runner/runner_test.go` — 4 новых integration-теста
- Integration test setup: использовать существующий `testConfig(tmpDir, maxIter)` helper + mock ReviewFn + mock git log + mock executor stdout через `config.ClaudeCommand`
- Для P3: mock ReviewFn возвращает идентичные findings 2+ раз; mock git содержит `[task:XXXX]`
- Для P1: mock executor binary записывает `[FINDINGS_INVALID: id=1 reason=test]` в stdout
- Для проверки логирования: capture stdout/log output через существующий паттерн в тестах
- Тест `consecutiveNoCommit` isolation: проверяем значение поля перед и после P3 trigger

**Prerequisites:** 27.2, 27.3

---

### Story 27.5: `preflight.go` — LogOneline Limit 20 → 50

**User Story:**
Как разработчик, я хочу чтобы `taskHashCommitted` проверял последние 50 коммитов вместо 20, чтобы P3-детекция корректно работала когда задача была закоммичена более 20 коммитов назад.

**Acceptance Criteria:**

```gherkin
Scenario: taskHashCommitted uses 50 commits (AC-1, Architecture 3.3)
  Given runner/preflight.go taskHashCommitted function
  When function implementation inspected
  Then LogOneline(ctx, 50) called (not 20)

Scenario: taskHashCommitted — task at position 21-50 found (AC-1)
  Given mock git log returning 50 entries
  And [task:XXXX] marker at position 35 (beyond old 20-entry limit)
  When taskHashCommitted(ctx, git, taskText) called
  Then returns true

Scenario: taskHashCommitted — task beyond 50 not found (AC-1)
  Given mock git log without [task:XXXX] in any of 50 entries
  When taskHashCommitted(ctx, git, taskText) called
  Then returns false

Scenario: PreFlightCheck limit unchanged at 20 (Scope boundary)
  Given runner/preflight.go PreFlightCheck function
  When function implementation inspected
  Then LogOneline(ctx, 20) called (NOT changed — only taskHashCommitted changes)
  And this is explicitly verified to prevent accidental expansion of scope
```

**Technical Notes:**
- Файл: `runner/preflight.go` — одна строка изменения: `git.LogOneline(ctx, 20)` → `git.LogOneline(ctx, 50)` только в `taskHashCommitted`
- `PreFlightCheck` остаётся с лимитом 20 — менять не нужно и не следует
- Тесты: `runner/preflight_test.go` — добавить `TestTaskHashCommitted_BeyondOldLimit` с mock git, возвращающим `[task:XXXX]` на позиции 35
- Минимальное изменение, нет side effects, никаких новых зависимостей

**Prerequisites:** Нет (запускать параллельно с 27.1)

---

## FR Coverage Matrix

| FR | Описание | Story |
|---|---|---|
| FR-AH-1 | P3: Hash-based детекция повторяющихся findings | 27.2, 27.4 |
| FR-AH-2 | P1: `[FINDINGS_INVALID]` маркер + парсинг + удаление | 27.1, 27.3, 27.4 |
| FR-AH-3 | Разграничение: галлюцинация ≠ реальный stuck | 27.4 |
| FR-AH-4 | Структурированное логирование (3 события) | 27.2, 27.3 |
| FR-AH-5 | NumberFindings — нумерация finding'ов для P1 | 27.1 |
| NFR-AH-1 | consecutiveNoCommit изолирован от фильтрации | 27.2, 27.4 |
| NFR-AH-2 | Filtered findings → clean state, не skip | 27.2, 27.3 |

| AC | Описание | Stories |
|---|---|---|
| AC-1 | P3 детекция (hash + threshold + commit check) | 27.2, 27.4 |
| AC-2 | P1 маркер (parse + remove + numbering) | 27.1, 27.3, 27.4 |
| AC-3 | Галлюцинация vs stuck разграничение | 27.4 |
| AC-4 | Логирование 3 событий (detected / filtered / all_filtered) | 27.2, 27.3 |
| AC-5 | Тесты (unit + integration) | 27.1, 27.2, 27.3, 27.4, 27.5 |

**Полное покрытие:** все 5 FR + 2 NFR + 5 AC охвачены историями.

---

## Summary

| Story | Scope | Файлы |
|---|---|---|
| 27.1 | `findings.go`: NumberFindings + RemoveFindings + unit-тесты | `runner/findings.go` (new), `runner/findings_test.go` (new) |
| 27.2 | P3: `hallucinationHash` + loop vars + reset at 6 points | `runner/runner.go` |
| 27.3 | P1: `parseInvalidFindingIDs` + execute-loop integration + NumberFindings call | `runner/runner.go` |
| 27.4 | `execute.md` инструкция + 4 integration-теста P1+P3 | `runner/prompts/execute.md`, `runner/runner_test.go` |
| 27.5 | `preflight.go`: `taskHashCommitted` LogOneline 20→50 | `runner/preflight.go`, `runner/preflight_test.go` |

**Параллельный старт: 27.1 + 27.5**
После 27.1: **27.2 + 27.3** параллельно
После 27.2 + 27.3: **27.4**

---

_Для реализации: использовать `dev-story` workflow для каждой истории._
_Источник истины для AI-агентов: `docs/architecture-anti-hallucination.md` (AD-1..AD-7)._
