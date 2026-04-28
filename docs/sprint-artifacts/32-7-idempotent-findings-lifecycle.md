# Story 32-7: Idempotent findings file lifecycle

Status: Draft → Validation

## Story

Как ралф, выполняющий review-fix цикл (Эпик 30 FINDINGS_INVALID telemetry), я хочу что `RemoveFindings` и `NumberFindings` функции были idempotent — отсутствующий `review-findings.md` это не ошибка, а нормальное состояние (после `ClearFindingsFile` в early-exit или executor сам удалил файл). Сейчас absence файла генерирует `WARN failed to remove invalid findings ... cannot find the file specified` (наблюдалось 2 повтора в production smoke-test 2026-04-27 на codeLearnPlatform). Симметрично с canonical idempotent pattern `ClearFindingsFile` (которая уже корректно обрабатывает `os.IsNotExist`).

## Контекст

### Триггер story (Bug M-2)

Production smoke-test 2026-04-27: 2 повтора `WARN failed to remove invalid findings`. Caller `runner/runner.go:1982`:
```go
remaining, rmErr := RemoveFindings(findingsPath, invalidIDs)
if rmErr != nil {
    log.Warn("failed to remove invalid findings", "error", rmErr.Error())
}
```

Это запускается **только** когда executor пишет `[FINDINGS_INVALID]` markers в stdout (Story 27.3, P1 anti-hallucination). Сценарий race condition:
1. Executor session завершилась с FINDINGS_INVALID telemetry в stdout.
2. **До** обработки этого вывода другой path (Story 28 retry / Story 30 review robustness) уже вызвал `ClearFindingsFile` или executor сам удалил файл (например, через `Bash rm review-findings.md`).
3. Caller на :1980 вызывает `RemoveFindings` → `os.ReadFile` (line 72) возвращает `os.ErrNotExist` → wrap'нутая ошибка → WARN.

**Severity MEDIUM** (Epic v2.1):
- Только 2 повтора в smoke-run (низкий rate).
- Нет функциональных последствий — `[FINDINGS_INVALID]` обработчик и так fallback'ится на normal flow без crash.
- Idempotent fix тривиален и закрывает ложноположительный WARN.

### Существующий код (verified HEAD `feat/epic9-alt`)

#### `runner/findings.go:25 NumberFindings` (точка AC-2)

```go
// NumberFindings reads review-findings.md at findingsPath, strips any existing
// <!-- finding:N --> comments, then re-numbers each ### [SEVERITY] header line
// inline as "### [SEVERITY] Description <!-- finding:N -->".
//
// Idempotent: calling twice produces the same result as calling once.
// Returns nil (no write) when the file has no ### [SEVERITY] headers.
// Returns a wrapped error (errors.Is(err, os.ErrNotExist) == true) when the file is absent.
func NumberFindings(findingsPath string) error {
    data, err := os.ReadFile(findingsPath)
    if err != nil {
        return fmt.Errorf("runner: number findings: %w", err)
    }
    // ...
}
```

**Текущее поведение absent file:** возвращает wrapped error с `errors.Is(err, os.ErrNotExist) == true`. Doc-comment явно фиксирует это (line 24). Story 32-7 меняет: absent file → return nil (silent no-op).

#### `runner/findings.go:71 RemoveFindings` (точка AC-1 — реальное имя)

```go
// RemoveFindings removes the finding sections identified by ids from the file at
// findingsPath. ...
// Returns nil, error (wrapped, errors.Is(err, os.ErrNotExist) == true) when file absent.
func RemoveFindings(findingsPath string, ids []int) ([]ReviewFinding, error) {
    data, err := os.ReadFile(findingsPath)
    if err != nil {
        return nil, fmt.Errorf("runner: remove findings: %w", err)
    }
    // ...
}
```

**Текущее поведение absent file:** возвращает `nil, wrapped_err`. Doc-comment (line 70) явно фиксирует. Story 32-7 меняет: absent file → return `nil, nil` (no findings to remove, no error).

**Note по naming:** Epic spec и brief team-lead'а используют имя `RemoveInvalidFindings`. Реальное имя в коде — `RemoveFindings` (verified `grep "func RemoveFindings\|func RemoveInvalidFindings" runner/`). **Story 32-7 spec использует actual name `RemoveFindings`.** В Dev Notes явно фиксирую расхождение, чтобы downstream Acceptance: closing bug list (Epic spec table) ссылка осталась корректной.

#### `runner/runner.go:690 ClearFindingsFile` — canonical idempotent pattern

```go
func ClearFindingsFile(projectRoot string) error {
    path := filepath.Join(projectRoot, "review-findings.md")
    err := os.Remove(path)
    if err == nil || errors.Is(err, os.ErrNotExist) {
        return nil
    }
    // os.Remove failed for non-NotExist reason — fallback to truncate
    if truncErr := truncateFindingsFile(path); truncErr != nil {
        return fmt.Errorf("runner: clear findings: %w", truncErr)
    }
    return nil
}
```

**Pattern:** absent → `nil`; permission/IO error → `truncateFindingsFile` fallback → `nil` или wrapped error. Story 32-7 расширяет этот pattern на `NumberFindings` и `RemoveFindings`, но **БЕЗ** truncate fallback (он специфичен для `ClearFindingsFile` Windows ERROR_SHARING_VIOLATION case).

### Существующие callsite'ы (для AC-3)

`grep "RemoveFindings\|NumberFindings"` по `runner/`:

| File:line | Контекст | Текущее поведение | После Story 32-7 |
|---|---|---|---|
| `runner/runner.go:1980` | `RemoveFindings(findingsPath, invalidIDs)` после `[FINDINGS_INVALID]` parsing | `rmErr != nil` → WARN | absent → `rmErr == nil` (silent skip), real failure → WARN preserved |
| `runner/runner.go:2457` | `NumberFindings(findingsPath)` после review session | `numErr != nil` → ? (verify caller) | absent → `numErr == nil` (silent skip) |
| `runner/runner.go:2895` | `NumberFindings(rewritePath)` после rewrite session | symmetric с :2457 | symmetric |

**Test callsite'ы** (verified grep):

| File:line | Контекст |
|---|---|
| `runner/findings_test.go:46` | `NumberFindings(path)` happy path |
| `runner/findings_test.go:82` | `NumberFindings(path)` второй вызов на existing file |
| `runner/findings_test.go:88` | symmetric |
| `runner/findings_test.go:123` | another test scenario |
| `runner/findings_test.go:139` | `err := NumberFindings(path)` — **likely existing absent-file test** (verifier перепроверит) |

Возможный existing absent-file test на :139 — нужно adapt'нуть под новый contract (absent → nil вместо absent → wrapped error). Verifier проверит точный test name + assertion direction.

### Существующие инварианты (не ломать)

- `NumberFindings` happy-path semantics (read → strip → re-number → write) — НЕ меняем.
- `NumberFindings` "no headers found" no-write behavior (line 51-53) — НЕ меняем.
- `RemoveFindings` happy-path semantics (parse → filter → write → return findings) — НЕ меняем.
- `RemoveFindings` "all ids match" empty-write behavior (line 119-128) — НЕ меняем.
- `ClearFindingsFile` reference impl — НЕ затрагиваем (уже idempotent).
- Caller behavior на real failures (permission, IO) — preserve WARN (это legitimate signal).

## Acceptance Criteria

### Структурные изменения (AC-1..AC-3)

**AC-1 (RemoveFindings idempotent на absent file):** В `runner/findings.go:71 RemoveFindings`:

```go
// RemoveFindings removes the finding sections identified by ids from the file at
// findingsPath. ...
//
// Idempotent semantics (Story 32-7): file absent → return (nil, nil). Absent
// file is a normal state in review-fix cycle (ClearFindingsFile race or
// executor self-deletion) — caller receives empty findings without WARN.
// Real I/O failures (permission, is-a-directory) still wrap and return as
// errors for caller's WARN log.
func RemoveFindings(findingsPath string, ids []int) ([]ReviewFinding, error) {
    data, err := os.ReadFile(findingsPath)
    if err != nil {
        if errors.Is(err, os.ErrNotExist) {
            return nil, nil // Story 32-7: absent file → no-op success
        }
        return nil, fmt.Errorf("runner: remove findings: %w", err)
    }
    // ... unchanged body ...
}
```

**Изменения сигнатуры:** **никаких** — return tuple identical (nil findings + nil err vs nil findings + wrapped err).

**Doc-comment обновлён** ссылкой на Story 32-7 + объяснение idempotent semantics.

**AC-2 (NumberFindings idempotent на absent file):** В `runner/findings.go:25 NumberFindings`:

```go
// NumberFindings reads review-findings.md at findingsPath, strips any existing
// <!-- finding:N --> comments, then re-numbers each ### [SEVERITY] header line
// inline as "### [SEVERITY] Description <!-- finding:N -->".
//
// Idempotent: calling twice produces the same result as calling once.
// Returns nil (no write) when the file has no ### [SEVERITY] headers.
//
// Idempotent semantics for absent file (Story 32-7): file absent → return nil.
// Absent file is a normal state in review-fix cycle (ClearFindingsFile race
// or skip-review marker bypass) — no error to log. Real I/O failures
// (permission, is-a-directory) still wrap and return as errors.
func NumberFindings(findingsPath string) error {
    data, err := os.ReadFile(findingsPath)
    if err != nil {
        if errors.Is(err, os.ErrNotExist) {
            return nil // Story 32-7: absent file → no-op success
        }
        return fmt.Errorf("runner: number findings: %w", err)
    }
    // ... unchanged body ...
}
```

**AC-3 (callsite review):** Все callsite'ы проверены — semantically они уже корректно обрабатывают `err != nil` как real failure. После AC-1/AC-2 изменений:

| Callsite | Текущий код | После Story 32-7 |
|---|---|---|
| `runner/runner.go:1980-1982` | `if rmErr != nil { log.Warn(...) }` | absent file path → `rmErr == nil` → no WARN. Real failure → WARN preserved. **Никаких изменений в caller.** |
| `runner/runner.go:2457` | (verifier перепроверит body context) | symmetric: absent → no error → continue happy path |
| `runner/runner.go:2895` | symmetric с :2457 | symmetric |

**Decision:** **Никаких caller-side изменений не требуется.** Все callsite'ы уже соответствуют контракту "non-nil err = real failure". Это minimal-disruption refactor — изменение чистое, само в helper functions.

### Тесты (AC-4..AC-6)

**AC-4 (absent file — both functions):** Два sym теста:

`TestRemoveFindings_AbsentFile_NoError`:
```go
tmpDir := t.TempDir()
path := filepath.Join(tmpDir, "review-findings.md") // не создаём файл

findings, err := RemoveFindings(path, []int{1, 2})
if err != nil {
    t.Errorf("RemoveFindings on absent file = %v, want nil", err)
}
if findings != nil {
    t.Errorf("RemoveFindings on absent file = %v findings, want nil", findings)
}
```

`TestNumberFindings_AbsentFile_NoError`:
```go
tmpDir := t.TempDir()
path := filepath.Join(tmpDir, "review-findings.md") // не создаём

err := NumberFindings(path)
if err != nil {
    t.Errorf("NumberFindings on absent file = %v, want nil", err)
}
```

**AC-5 (present file — happy path preserved):** Два sym теста:

`TestRemoveFindings_PresentFile_Removes`:
```go
// Setup: file с 2 findings, ids=[1].
// Action: findings, err := RemoveFindings(path, []int{1})
// Assert: err == nil, len(findings) == 1, file content reflects removal.
```

`TestNumberFindings_PresentFile_Numbers`:
```go
// Setup: file с 3 ### [SEVERITY] headers без <!-- finding:N --> комментариев.
// Action: err := NumberFindings(path)
// Assert: err == nil, file content содержит "<!-- finding:1 -->", "<!-- finding:2 -->", "<!-- finding:3 -->".
```

**Note:** AC-5 тесты — happy path preservation. Если existing tests в `findings_test.go:46+` уже покрывают happy path — Story 32-7 не дублирует, только обновляет absent-file test (если он был на :139).

**AC-6 (permission denied — real failure preserved):** Два sym теста:

`TestRemoveFindings_PermissionDenied_WrapsError`:
```go
// Setup на Linux/macOS:
//   tmpDir := t.TempDir()
//   path := filepath.Join(tmpDir, "review-findings.md")
//   os.WriteFile(path, []byte("# Findings\n### [HIGH] foo\n"), 0644)
//   os.Chmod(path, 0000) // remove read permission
//   defer os.Chmod(path, 0644) // for cleanup
//
// Action: findings, err := RemoveFindings(path, []int{1})
//
// Assert: err != nil; errors.Is(err, os.ErrPermission) || strings.Contains(err.Error(), "permission denied").
//         findings == nil.
//
// Cross-platform note: Windows может вести себя иначе с chmod 0000 (NTFS DACL inheritance).
// Test использует exec.LookPath check либо t.Skipf на Windows если chmod не работает.
```

`TestNumberFindings_PermissionDenied_WrapsError` — symmetric.

**AC-6b (file-as-directory — alternative real failure):** Cross-platform-friendly альтернатива AC-6 для Windows:

`TestRemoveFindings_FileIsDirectory_WrapsError`:
```go
// Setup:
//   tmpDir := t.TempDir()
//   path := filepath.Join(tmpDir, "review-findings.md")
//   os.MkdirAll(path, 0755) // создаём директорию вместо файла
//
// Action: findings, err := RemoveFindings(path, []int{1})
//
// Assert: err != nil (но НЕ os.ErrNotExist — file существует, но не readable as regular file).
//         findings == nil.
```

Это portable check на любой platform — `os.ReadFile` возвращает error на directory regardless of OS.

### Production verification (AC-7)

**AC-7 (production verification):** Следующий smoke-test после деплоя 32-7:
1. `grep -c "failed to remove invalid findings" ralph-stderr.log` — **0** при absent-file race scenario; >0 только если real failure (permission/IO).
2. `grep -c "runner: remove findings:" ralph-stderr.log` — count of real wrapped failures (телеметрия — сколько раз случается legitimate I/O issue).

## Tasks / Subtasks

- [ ] **T1 (read prior art):**
  - `runner/findings.go:25-60` — `NumberFindings` (точка AC-2).
  - `runner/findings.go:62-159` — `RemoveFindings` (точка AC-1).
  - `runner/runner.go:683-703` — `ClearFindingsFile` (canonical idempotent pattern).
  - `runner/runner.go:1976-1990` — caller для `RemoveFindings` (контекст FINDINGS_INVALID flow).
  - `runner/runner.go:2457, :2895` — callsite'ы для `NumberFindings` (контекст для AC-3 verification).
  - `runner/findings_test.go` целиком — existing tests (особенно :139 — потенциальный absent-file test, требующий adapt'а).
  - `.claude/rules/test-error-patterns.md` — sentinel via `errors.Is`, platform-agnostic patterns.
  - `.claude/rules/test-mocks-infra.md` — `t.TempDir()` для file fixture management.
  - `.claude/rules/wsl-ntfs.md` — Windows chmod / file-as-directory tricks.

- [ ] **T2 (RemoveFindings idempotent):** Добавить `errors.Is(err, os.ErrNotExist)` ранний return в `runner/findings.go:71-75`. Update doc-comment per AC-1.

- [ ] **T3 (NumberFindings idempotent):** Добавить `errors.Is(err, os.ErrNotExist)` ранний return в `runner/findings.go:25-29`. Update doc-comment per AC-2.

- [ ] **T4 (callsite review):** Verify `runner/runner.go:1980, :2457, :2895` callsite'ы — НИКАКИЕ изменения не требуются (caller checks `err != nil` для real failure; после AC-1/AC-2 absent file → nil → caller skip'ает WARN graceful).

- [ ] **T5 (тесты — 6 функций):**
  - `TestRemoveFindings_AbsentFile_NoError` (AC-4).
  - `TestNumberFindings_AbsentFile_NoError` (AC-4).
  - `TestRemoveFindings_PresentFile_Removes` (AC-5) — verify existing test or add.
  - `TestNumberFindings_PresentFile_Numbers` (AC-5) — verify existing test or add.
  - `TestRemoveFindings_PermissionDenied_WrapsError` (AC-6) — chmod 0000 на Linux/macOS, t.Skipf на Windows.
  - `TestNumberFindings_PermissionDenied_WrapsError` (AC-6) — symmetric.
  - `TestRemoveFindings_FileIsDirectory_WrapsError` (AC-6b) — portable cross-platform.
  - `TestNumberFindings_FileIsDirectory_WrapsError` (AC-6b) — symmetric.

  Test file: `runner/findings_test.go` (existing).

- [ ] **T6 (adapt existing absent-file test, если есть):** Verify `runner/findings_test.go:139` test scenario — если он testing absent-file → wrapped-error contract, обновить assertion на absent → nil per Story 32-7. Если он testing другое — оставить.

- [ ] **T7 (toolchain green):**
  - `go build ./...` clean.
  - `go vet ./...` clean.
  - `gofmt -l runner/` empty.
  - `go test ./runner/... -run TestNumberFindings -count=1` PASS.
  - `go test ./runner/... -run TestRemoveFindings -count=1` PASS.
  - `go test ./runner/... -run TestRemoveFindings -count=1 -race` PASS (defensive).
  - `go test ./... -count=1` все 8+ пакетов.
  - **Финальный grep audit:**
    - `grep -c "errors.Is(err, os.ErrNotExist)" runner/findings.go` → **≥2** (по одному в `RemoveFindings` и `NumberFindings`).
    - `grep -c "Story 32-7" runner/findings.go` → **≥2** (по одному doc-comment per function).
    - `grep -c "failed to remove invalid findings" runner/runner.go` → **1** (caller на :1982 — НЕ изменён).
  - **Clean-checkout build verification (per memory rule `feedback_atomic_commits_per_story`):**
    `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS.

## Dev Notes

### Naming clarification: brief vs реальное имя

Epic spec и brief team-lead'а используют имя **`RemoveInvalidFindings`**. Реальное имя в HEAD — **`RemoveFindings`** (verified `grep "func RemoveFindings\|func RemoveInvalidFindings" runner/findings.go`):
- `RemoveFindings(findingsPath, ids)` — actual function (line 71).
- `RemoveInvalidFindings` — НЕ существует в коде; вероятно semantic name из Epic spec automation, который никогда не материализовался в Go.

Story 32-7 использует **актуальное имя `RemoveFindings`**. Test names тоже используют `RemoveFindings` (не `RemoveInvalidFindings`). Caller на `runner/runner.go:1980` тоже использует `RemoveFindings` — Story 32-7 не нарушает существующее naming.

WARN message `"failed to remove invalid findings"` (line 1982) — это **сообщение** caller'а, оно описывает intent (removal of executor-flagged invalid findings), не имя функции. Это сообщение остаётся idential — fix Story 32-7 в том, что absent file больше не генерирует это сообщение.

### Symmetry with ClearFindingsFile

`ClearFindingsFile` (`runner/runner.go:690`) уже имеет idempotent semantics:
```go
err := os.Remove(path)
if err == nil || errors.Is(err, os.ErrNotExist) {
    return nil
}
```

Story 32-7 расширяет этот pattern на `RemoveFindings`/`NumberFindings`. Difference: они **читают** файл (`os.ReadFile`), не **удаляют** — соответственно guard на `os.IsNotExist(err)` после `ReadFile`, не после `os.Remove`. Pattern semantically симметричен.

**Out of scope для Story 32-7:** truncate fallback из `ClearFindingsFile` (Windows ERROR_SHARING_VIOLATION). Это специфично для удаления (file deletion может race с external process'ом, чтение — нет). Story 32-7 не добавляет fallback complexity.

### Why no caller-side changes

Caller pattern уже корректный:
```go
if rmErr != nil {
    log.Warn("failed to remove invalid findings", "error", rmErr.Error())
}
```

После AC-1: absent file → `rmErr == nil` → conditional false → WARN не emitted. Real failure (permission/IO) → `rmErr != nil` → WARN emitted с wrapped error message (preserved).

**Никаких изменений в caller не требуется** — это минимальное прикосновение к codebase. Single-file change в `runner/findings.go` + tests.

### Cross-platform test strategy

**AC-6 (permission denied) на Windows:**
- `os.Chmod(path, 0000)` на NTFS не всегда снимает read permission — DACL inheritance может override.
- `t.Skipf("chmod permission test not portable on Windows")` если detect Windows.

**AC-6b (file-as-directory):** Portable workaround — `os.MkdirAll(path, 0755)` создаёт директорию по тому же пути; `os.ReadFile` всегда возвращает error при попытке прочитать directory как файл (cross-platform, через kernel-level distinguishing).

**Recommended approach:** AC-6b как primary cross-platform check, AC-6 как platform-specific (Linux/macOS) с Windows skip. Оба теста дают coverage для real-failure path; AC-6b портабелен, AC-6 закрывает specific permission scenario.

### Атомарность коммита

Story 32-7 = ОДИН commit. Включает:
- `runner/findings.go` (~10 строк добавлено: 2 if-блока + doc-comment updates).
- `runner/findings_test.go` (~150 строк добавлено: 6 новых тестов; возможно adapt 1 existing test на :139).

Без всех частей: только AC-1 без AC-2 — асимметричный fix, NumberFindings продолжает emit'ить WARN'ы при absent file. Атомарность гарантирует semantic consistency.

**Reviewer обязан** перед PASS: clean-checkout build verification.

## Testing Plan

### Unit tests (6+ функций)

| Test name | File | Maps to AC |
|---|---|---|
| `TestRemoveFindings_AbsentFile_NoError` | `runner/findings_test.go` | AC-4 |
| `TestNumberFindings_AbsentFile_NoError` | `runner/findings_test.go` | AC-4 |
| `TestRemoveFindings_PresentFile_Removes` | `runner/findings_test.go` | AC-5 (verify existing) |
| `TestNumberFindings_PresentFile_Numbers` | `runner/findings_test.go` | AC-5 (verify existing) |
| `TestRemoveFindings_PermissionDenied_WrapsError` | `runner/findings_test.go` | AC-6 (Linux/macOS only, Windows skip) |
| `TestNumberFindings_PermissionDenied_WrapsError` | `runner/findings_test.go` | AC-6 (sym) |
| `TestRemoveFindings_FileIsDirectory_WrapsError` | `runner/findings_test.go` | AC-6b (cross-platform) |
| `TestNumberFindings_FileIsDirectory_WrapsError` | `runner/findings_test.go` | AC-6b (sym) |

### Naming convention

- `Test<Function>_<Scenario>` — function-level (existing pattern `TestNumberFindings_*` в HEAD).
- `_AbsentFile_NoError` / `_PermissionDenied_WrapsError` / `_FileIsDirectory_WrapsError` — scenario suffix consistency.

### Symmetric assertions

- AC-4 RemoveFindings absent / AC-4 NumberFindings absent — symmetric pair (idempotent contract обеих функций).
- AC-5 RemoveFindings present / AC-5 NumberFindings present — happy path preservation symmetric.
- AC-6 / AC-6b — permission failure / directory failure (two real-failure paths).
- AC-4 (absent → nil) / AC-6 (real failure → wrapped error) — primary symmetric: distinguishes "expected absent" от "unexpected I/O issue".

### Regression / sanity gates

- `go test ./runner/... -run TestNumberFindings -count=1` — все existing tests на `NumberFindings` (line 46, 82, 88, 123 и т.д.) PASS. Adapt только absent-file test на :139 (если был).
- `go test ./runner/... -run TestRemoveFindings -count=1` — existing tests (если есть) PASS.
- `go test ./runner/... -count=1` — runner integration tests включая `RealReview` flow (которая использует `RemoveFindings` через FINDINGS_INVALID path) PASS.
- `go test ./... -count=1` — все 8+ пакетов.

### Adapt notice

**Existing test на `runner/findings_test.go:139`** — `err := NumberFindings(path)` — нужно прочитать в T1 чтобы понять what scenario tests:
- Если absent-file → wantErr (existing contract): нужно update to absent → wantNil per Story 32-7.
- Если другое (existing/empty file scenarios): оставить без изменений.

**Verifier responsibility:** прочитать line 139 context и подтвердить direction (adapt vs keep). Drafter spec не угадывает direction.

### Production code claim verification (per Story D.5 + Epic 29+30 retro)

Reviewer обязан **открыть файлы** и независимо подтвердить:
1. `grep -n "errors.Is(err, os.ErrNotExist)" runner/findings.go` → **≥2** (по одному в `RemoveFindings` и `NumberFindings`).
2. `runner/findings.go:25-30` начало `NumberFindings` — содержит idempotent guard перед wrap.
3. `runner/findings.go:71-78` начало `RemoveFindings` — содержит idempotent guard перед wrap.
4. `runner/runner.go:1976-1990` caller block для `RemoveFindings` — **НЕ изменён** (caller works correctly с new contract).
5. `runner/runner.go:2457, :2895` callsite'ы `NumberFindings` — **НЕ изменены**.
6. `grep -n "RemoveInvalidFindings" runner/` → **0** (имя из Epic spec не существует в коде, used only в Epic spec narrative).
7. **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS.

## Existing implementation status

**Status:** **NOT IMPLEMENTED** — Story 32-7 ещё не реализована в HEAD `feat/epic9-alt`. Verification:
- `runner/findings.go:27-29` `NumberFindings`: `if err != nil { return fmt.Errorf("runner: number findings: %w", err) }` — НЕ имеет idempotent guard.
- `runner/findings.go:73-75` `RemoveFindings`: same — НЕ имеет idempotent guard.
- `runner/runner.go:690-703 ClearFindingsFile` — already idempotent (canonical reference; Story 32-7 не затрагивает).
- `grep -c "Story 32-7" runner/findings.go` → **0**.

Story 32-7 — **MEDIUM** task Эпика 32, независимая от 32-8/9 (но 32-8/9 могут косвенно полагаться на чище findings lifecycle).

## References

- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Story 32-7] — canonical AC-1..AC-7.
- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Bug M-2] — root cause (review-fix цикл race с ClearFindingsFile).
- [Source: docs/sprint-artifacts/32-6-dedup-needs-formatting-warns.md] — pattern story-spec структуры.
- [Source: docs/sprint-artifacts/27-3-p1-findings-invalid-parser-execute-loop.md] — Story 27.3 P1 FINDINGS_INVALID parser (caller, line 1982).
- [Source: runner/findings.go:25-60] — `NumberFindings` declaration (AC-2 точка).
- [Source: runner/findings.go:71-159] — `RemoveFindings` declaration (AC-1 точка; реальное имя НЕ `RemoveInvalidFindings`).
- [Source: runner/runner.go:683-703] — `ClearFindingsFile` canonical idempotent reference.
- [Source: runner/runner.go:1976-1990] — caller block (no changes needed).
- [Source: runner/runner.go:2457, :2895] — `NumberFindings` callsites (no changes needed).
- [Source: .claude/rules/test-error-patterns.md] — sentinel via `errors.Is`, platform-agnostic.
- [Source: .claude/rules/wsl-ntfs.md] — Windows chmod/file-as-directory tricks.
- [Source: .claude/rules/test-mocks-infra.md] — `t.TempDir()` patterns.
- [Source: memory/feedback_atomic_commits_per_story.md] — Atomic commit per story.

### Prerequisites

- Никаких prerequisite stories. Story 32-7 независима от других stories Эпика 32.

### Downstream impact

- **Эпик 30 review robustness:** `[FINDINGS_INVALID]` path (caller `runner/runner.go:1976-1990`) больше не генерирует ложноположительные WARN'ы при absent file race.
- **Эпик 28-3 filter-to-zero:** `ClearFindingsFile` flow consistent с `RemoveFindings`/`NumberFindings` idempotent — все 3 функции используют единый pattern для absent file.
- **Production observability:** AC-7 grep `failed to remove invalid findings → 0` (при absent-file path) — clear signal что fix работает.

### Production code change actual (estimated)

| Файл | Изменения | Estimate |
|---|---|---|
| `runner/findings.go` | 2 idempotent guard'а (по 2 строки каждый) + doc-comment updates (~10 строк) | +14 / -2 |
| `runner/findings_test.go` | 6 новых тестов (absent × 2 + present × 2 (verify existing) + permission × 2 + directory × 2) | +180 |
| `runner/runner.go` | НЕ изменён (caller pattern correct) | 0 |

**Total estimate:** ~190 строк добавлено, ~2 модифицировано (только doc-comment), **1 атомарный commit**. Самая простая story Эпика 32 после фундаментальной 32-0.
