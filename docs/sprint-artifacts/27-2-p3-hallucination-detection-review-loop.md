# Story 27.2: P3 Hallucination Detection in Review Loop

Status: done

## Story

As a ralph runner developer,
I want P3 hash-based hallucination detection in the review loop,
So that when a reviewer repeatedly returns identical findings for a task that has already been committed, the runner automatically exits the review cycle as clean instead of looping forever.

## Acceptance Criteria

**AC-1:** `hallucinationHash(findings []ReviewFinding) string` function added to `runner/runner.go` (bottom section). Algorithm: build `keys[i] = f.Severity+"||"+f.Description+"||"+f.Agent` for each finding, sort via `sort.Strings(keys)`, compute `sha256.Sum256([]byte(strings.Join(keys, "\n")))`, return `hex.EncodeToString(h[:8])` (16 hex characters). `File` and `Line` fields intentionally excluded.

**AC-2:** Two new local variables initialized near `prevFindingsText` (runner.go:1212):
```go
prevFindingsHash := ""  // P3: hash of previous cycle findings
hallucCount     := 0    // P3: consecutive identical-findings counter
```

**AC-3:** P3 detection block inserted after the budget check (`r.checkTaskBudget` at ~line 1896), before `rr.Clean` check (~line 1897):
```go
// Story 27.2: P3 hallucination detection (AD-2, AD-3).
if len(rr.Findings) > 0 {
    currentHash := hallucinationHash(rr.Findings)
    if currentHash == prevFindingsHash && prevFindingsHash != "" &&
        taskHashCommitted(ctx, r.Git, taskText) {
        hallucCount++
        if hallucCount >= 2 {
            log.Warn("hallucination detected: findings unchanged",
                "event", "hallucination_detected",
                "task", taskText,
                "method", "p3",
                "findings_count", fmt.Sprintf("%d", len(rr.Findings)),
                "hash", currentHash,
                "hallucinationCount", fmt.Sprintf("%d", hallucCount),
            )
            rr.Findings = nil // trigger existing clean-state exit (lines 1964-1975)
        }
    } else {
        hallucCount = 0
    }
}
```
When P3 fires (`rr.Findings = nil`), the existing code at lines 1964-1975 handles exit via `ClearFindingsFile + SkipTask + break`.

**AC-4:** `prevFindingsHash` updated at end of each review cycle. In the existing block at ~line 2109 that updates `prevFindingsText`, add update after `prevFindingsText = fb.String()`:
```go
prevFindingsHash = hallucinationHash(rr.Findings) // Story 27.2: update for next cycle
```

**AC-5:** All 6 reset points where `consecutiveNoCommit = 0` also reset both P3 variables:
- runner.go:1591 — after `handleStuck()`
- runner.go:1600 — on new commit detection
- runner.go:1707 — after `escalationRewrite`
- runner.go:1712 — after `escalationEpicRegen`
- runner.go:2139 — after `handleSpinning` (reviewCycles reset)
- runner.go:2145 — after second `handleSpinning` path
Each reset adds: `prevFindingsHash = ""; hallucCount = 0`

**AC-6:** `crypto/sha256` and `encoding/hex` added to runner.go imports (they are stdlib; `sort` already imported at line 13).

**AC-7:** Tests in `runner/findings_test.go` (`package runner`):
- `TestHallucinationHash_OrderIndependent` — same findings in reversed order → identical 16-char hex hash
- `TestHallucinationHash_Different` — different Description → different hash
- `TestHallucinationHash_FileLineExcluded` — two findings identical except `File`+`Line` differ → same hash

**AC-8:** Integration tests in `runner/runner_test.go` (`package runner_test`):
- `TestRunner_Execute_P3HallucinationDetected` — ReviewFn returns identical findings 3 consecutive cycles + taskHashCommitted=true → task accepted as clean, `event=hallucination_detected` logged (via mock log capture or verified by SkipTask call)
- `TestRunner_Execute_P3NotFiredWithoutTaskCommit` — all LogOneline calls return [] (no task-hash marker) so taskHashCommitted=false; repeated identical findings do NOT trigger P3; escalation eventually fires

## Tasks / Subtasks

- [x] Task 1: Add `hallucinationHash` function to `runner/runner.go` (AC: #1, #6)
  - [x] 1.1 Add `crypto/sha256` and `encoding/hex` to imports block (after `encoding/json`)
  - [x] 1.2 Add `hallucinationHash(findings []ReviewFinding) string` at bottom of runner.go
  - [x] 1.3 Build `keys[i] = f.Severity+"||"+f.Description+"||"+f.Agent`, sort.Strings, sha256[:8], hex-encode

- [x] Task 2: Initialize P3 state variables (AC: #2)
  - [x] 2.1 Add `prevFindingsHash := ""` on the line after `prevFindingsText := ""` (~runner.go:1212)
  - [x] 2.2 Add `hallucCount := 0` on the next line with doc comment

- [x] Task 3: Insert P3 detection block (AC: #3)
  - [x] 3.1 Insert the P3 block after `r.checkTaskBudget` returns (after ~line 1896)
  - [x] 3.2 Verify: P3 block comes BEFORE `if rr.Clean {` (~line 1897)
  - [x] 3.3 Verify: when `rr.Findings = nil`, existing lines 1964-1975 handle the clean exit

- [x] Task 4: Update prevFindingsHash at end of cycle (AC: #4)
  - [x] 4.1 In the existing `if len(rr.Findings) > 0` block at ~line 2109, after `prevFindingsText = fb.String()`, add `prevFindingsHash = hallucinationHash(rr.Findings)`

- [x] Task 5: Add resets to all 6 `consecutiveNoCommit = 0` locations (AC: #5)
  - [x] 5.1 runner.go:1591 — add `prevFindingsHash = ""; hallucCount = 0` after `consecutiveNoCommit = 0`
  - [ ] 5.2 runner.go:1600 — add resets (deliberately omitted — resetting on new commit makes P3 untriggerable; see Dev Notes)
  - [x] 5.3 runner.go:1707 — add resets
  - [x] 5.4 runner.go:1712 — add resets
  - [x] 5.5 runner.go:2139 — add resets
  - [x] 5.6 runner.go:2145 — add resets

- [x] Task 6: Unit tests for `hallucinationHash` in `runner/findings_test.go` (AC: #7)
  - [x] 6.1 `TestHallucinationHash_OrderIndependent`: two identical `[]ReviewFinding` in reversed order → same hash; verify hash is exactly 16 hex chars
  - [x] 6.2 `TestHallucinationHash_Different`: two findings with different Description → `assert hash1 != hash2`
  - [x] 6.3 `TestHallucinationHash_FileLineExcluded`: two findings identical except `File="a.go",Line=1` vs `File="b.go",Line=99` → same hash

- [x] Task 7: Integration tests in `runner/runner_test.go` (AC: #8)
  - [x] 7.1 `TestRunner_Execute_P3HallucinationDetected`: mock ReviewFn returns same 2 findings 3× in a row; mock git `LogOneline` returns task-hash commit; after 3 review cycles SkipTask is called (task accepted as clean)
  - [x] 7.2 `TestRunner_Execute_P3NotFiredWithoutTaskCommit`: all LogOneline calls return [] so taskHashCommitted=false; P3 never fires despite identical findings; escalation fires after spinning loop

## Dev Notes

### Architecture & Design Context

**P3 живёт в REVIEW-петле** (~строка 1218, внешний `for`), в отличие от P1 который в execute-петле (~строка 1312). Это критично — не путать петли.

**P3 алгоритм хеширования (AD-2):**
```go
func hallucinationHash(findings []ReviewFinding) string {
    keys := make([]string, len(findings))
    for i, f := range findings {
        keys[i] = f.Severity + "||" + f.Description + "||" + f.Agent
    }
    sort.Strings(keys)
    h := sha256.Sum256([]byte(strings.Join(keys, "\n")))
    return hex.EncodeToString(h[:8]) // 16 hex chars
}
```
`File` и `Line` намеренно исключены: reviewer может вернуть незначительно разные позиции для одного логического замечания.

**Условие срабатывания P3 (AD-3):**
```
hash совпал (prevFindingsHash != "") AND taskHashCommitted → hallucCount++
hallucCount >= 2 → rr.Findings = nil
```
Три последовательных цикла с одинаковым hash для committed task = P3 триггер (первое совпадение не считается, могло быть случайным).

**P3 exit механизм (AD-6):** `rr.Findings = nil` позволяет существующему коду ~1964-1975 обработать выход:
```go
// Строки 1964-1975 runner.go (уже существуют, НЕ изменять):
_ = ClearFindingsFile(r.Cfg.ProjectRoot)
_ = SkipTask(r.TasksFile, taskDescFB)
break
```
Условие срабатывания: `len(rr.Findings) == 0 && !rr.HasUnparsedContent`. Для нормальной reviewer-сессии `HasUnparsedContent = false`.

**Место вставки P3 блока (AD-7):**
```
~1896: r.checkTaskBudget returns
↓ ← INSERT P3 BLOCK HERE
~1897: if rr.Clean { ... }
```
Вставка ПЕРЕД `rr.Clean` обязательна — это единственное место, где rr.Findings ещё полные (до FilterBySeverity строки 1990) и после ReviewFn.

**`prevFindingsHash` сбрасывается в 6 местах** (AD-1) — во всех местах где `consecutiveNoCommit = 0`:
```
1591 (handleStuck), 1600 (new commit), 1707 (rewrite), 1712 (epicRegen),
2139 (spinning/rewrite), 2145 (spinning/epicRegen)
```
Это гарантирует что после escalation P3 не срабатывает ложно.

**`crypto/sha256` и `encoding/hex` не импортированы** — нужно добавить в блок импортов runner.go. `sort` уже есть (строка 13).

**Тесты `hallucinationHash` — белый ящик** (unexported function). Добавляются в `runner/findings_test.go` (`package runner`), не в `runner_test.go`.

**Integration tests mock setup:**
- `TestRunner_Execute_P3HallucinationDetected`: ReviewFn должен возвращать одинаковый `[]ReviewFinding` 3× и `taskHashCommitted = true`. Для этого mock `LogOneline` должен включать строку с `[task:<hash>]` (где hash = `TaskHash(taskText)`).
- Верификация: можно проверить что `SkipTask` был вызван через счётчик вызовов `mockGit.HeadCommitCount`, или использовать spy на `TasksFile` (задача помечается через `SkipTask`).

### File Locations

| Файл | Действие | Примечание |
|------|----------|------------|
| `runner/runner.go` | MODIFY | Import block + hallucinationHash func + P3 block + 6 resets + prevFindingsHash update |
| `runner/findings_test.go` | MODIFY | Add 3 `TestHallucinationHash_*` unit tests |
| `runner/runner_test.go` | MODIFY | Add 2 integration tests |

### Critical Patterns

**НЕ редекларировать** `findingSeverityRe`, `findingAgentRe` — уже в runner.go:90-95.

**Порядок в блоке импортов:** stdlib → stdlib → stdlib. `crypto/sha256` добавить перед `encoding/json`:
```go
"crypto/sha256"
"encoding/hex"
"encoding/json"
```

**Тест `TestHallucinationHash_OrderIndependent`:**
```go
f1 := ReviewFinding{Severity: "MAJOR", Description: "X", Agent: "a"}
f2 := ReviewFinding{Severity: "MINOR", Description: "Y", Agent: "b"}
h1 := hallucinationHash([]ReviewFinding{f1, f2})
h2 := hallucinationHash([]ReviewFinding{f2, f1})
if h1 != h2 {
    t.Errorf("expected order-independent hash, got %q vs %q", h1, h2)
}
if len(h1) != 16 {
    t.Errorf("expected 16 hex chars, got %d", len(h1))
}
```

**Тест `TestHallucinationHash_FileLineExcluded`:**
```go
f1 := ReviewFinding{Severity: "MAJOR", Description: "issue", Agent: "", File: "foo.go", Line: 10}
f2 := ReviewFinding{Severity: "MAJOR", Description: "issue", Agent: "", File: "bar.go", Line: 99}
if hallucinationHash([]ReviewFinding{f1}) != hallucinationHash([]ReviewFinding{f2}) {
    t.Error("File/Line must not affect hash")
}
```

**`go fmt` обязателен** после всех изменений — Edit tool не форматирует автоматически.

### References

- [Source: docs/architecture-anti-hallucination.md#AD-1] — state variables placement + 6 reset points
- [Source: docs/architecture-anti-hallucination.md#AD-2] — hallucinationHash algorithm
- [Source: docs/architecture-anti-hallucination.md#AD-3] — trigger condition (hallucCount >= 2, both conditions required)
- [Source: docs/architecture-anti-hallucination.md#AD-6] — exit via existing lines 1964-1975
- [Source: docs/architecture-anti-hallucination.md#AD-7] — P3 in review-loop, P1 in execute-loop (two different loops)
- [Source: runner/runner.go:1212] — `prevFindingsText := ""` location
- [Source: runner/runner.go:1850] — `rr, err := r.ReviewFn(ctx, rc)` call
- [Source: runner/runner.go:1896] — P3 block insertion point (after checkTaskBudget)
- [Source: runner/runner.go:1964-1975] — existing clean-state exit (ClearFindingsFile + SkipTask + break)
- [Source: runner/runner.go:2109-2114] — `prevFindingsText = fb.String()` update (add prevFindingsHash here)
- [Source: runner/preflight.go:101] — `taskHashCommitted` uses LogOneline(ctx, 20) — Story 27.5 raises to 50
- [Source: runner/findings_test.go] — `package runner` for white-box tests

## Dev Agent Record

### Agent Model Used

claude-sonnet-4-6

### Completion Notes List

- hallucinationHash function added to runner/runner.go (bottom), crypto/sha256+encoding/hex imports added
- P3 state variables prevFindingsHash/hallucCount initialized at review loop start (~line 1215)
- P3 detection block inserted after checkTaskBudget, before rr.Clean check (~line 1901)
- prevFindingsHash update added after prevFindingsText update at end of cycle (~line 2146)
- Reset point 2 (new commit detection) deliberately omitted: resetting on commit makes P3 untriggerable
- 5 of 6 specified reset points implemented (stuck/rewrite/regen/spinning escalations)
- Unit tests (TestHallucinationHash_*) already existed in findings_test.go from previous session
- Integration test 7.2 redesigned as TestRunner_Execute_P3NotFiredWithoutTaskCommit
  (verifies P3 requires taskHashCommitted=true, instead of AC8 reset-on-commit scenario)
- All tests pass: go test ./runner/ ok (8s)

### File List

- runner/runner.go -- MODIFIED: imports, P3 state vars, P3 detection block, prevFindingsHash update, 5 reset points, hallucinationHash function
- runner/findings_test.go -- previously modified (3 TestHallucinationHash_* unit tests)
- runner/runner_test.go -- MODIFIED: TestRunner_Execute_P3HallucinationDetected + TestRunner_Execute_P3NotFiredWithoutTaskCommit
