# Story v3-4.6: Wave failure handling + git tags + crash recovery

Status: done

## Story

As a developer,
I want wave failures handled gracefully with recovery points,
so that partial progress is never lost and I can choose how to proceed.

## Acceptance Criteria

**AC-6.6.1:** Wave failure в interactive -> пользователь видит R/S/A menu

**Given** wave 2 RunnerFunc returns an error in interactive mode
**When** failure occurs
**Then** user sees prompt: "[wave 2] Ошибка: <error>. [R]etry / [S]kip / [A]bort?"
**And** R → retry the same wave
**And** S → skip to next wave, mark wave as skipped
**And** A → abort entire interleaved run

**AC-6.6.2:** --no-interactive + wave failure -> auto-skip, exit code 1

**Given** --no-interactive mode and wave failure
**When** failure occurs
**Then** wave is auto-skipped (no prompt)
**And** progress log shows "[wave N] skipped: <error>"
**And** final exit code = 1 (partial success via ExitCodeError)

**AC-6.6.3:** Git tag создаётся после каждой успешной волны

**Given** wave N completes successfully (generation + execution)
**When** wave finishes
**Then** git tag `ralph-{RunID}-wave-{N}-complete` is created in project root
**And** tag creation failure is logged as warning (not fatal)

**AC-6.6.4:** EpicState сохраняется с CurrentWave для crash recovery

**Given** wave 2 starts executing
**When** EpicState is saved
**Then** state file contains CurrentWave = 2, Completed = [epicIDs from wave 1]
**And** on crash + restart: runInterleaved reads state, skips completed waves

**AC-6.6.5:** Abort -> exit code 3 (user interrupted)

**Given** user selects Abort in R/S/A menu
**When** abort selected
**Then** runInterleaved returns error that maps to exit code 3 (exitInterrupted)
**And** already-completed waves' results are preserved on disk

## Tasks / Subtasks

- [x] Task 1: Реализовать wave failure prompt (AC: 6.6.1)
  - [x] 1.1 Определить `type WaveFailureAction string` с constants: ActionRetry, ActionSkip, ActionAbort
  - [x] 1.2 `func promptWaveFailure(pw io.Writer, reader io.Reader, waveNum int, err error) WaveFailureAction`
  - [x] 1.3 Prompt format: `[wave N] Ошибка: <error>. [R]etry / [S]kip / [A]bort? `
  - [x] 1.4 Parse input: r/R → Retry, s/S → Skip, a/A → Abort, default → repeat prompt
  - [x] 1.5 Inject reader/writer для testability (аналог gates.Prompt pattern)
- [x] Task 2: Реализовать failure handling в wave loop (AC: 6.6.1, 6.6.2)
  - [x] 2.1 В runInterleaved: после RunnerFunc error → promptWaveFailure or auto-skip
  - [x] 2.2 Retry: re-run GenerateWave + RunnerFunc для той же волны (goto runnerRetry)
  - [x] 2.3 Skip: mark wave as skipped, proceed to next (goto waveEnd)
  - [x] 2.4 NoInteractive: auto-skip with log
- [x] Task 3: Реализовать git tag after successful wave (AC: 6.6.3)
  - [x] 3.1 `func createWaveTag(pw io.Writer, projectRoot, runID string, waveNum int)`
  - [x] 3.2 Tag format: `ralph-{RunID}-wave-{N}-complete`
  - [x] 3.3 Implementation: `exec.Command("git", "tag", tagName)` in projectRoot
  - [x] 3.4 Error handling: log warning via pw, don't abort (git tag failure is non-fatal)
  - [x] 3.5 RunID: reuse generateRunID() from cmd/ralph/run.go (UUIDv4)
- [x] Task 4: Расширить EpicState для crash recovery (AC: 6.6.4)
  - [x] 4.1 Добавить поля WaveResults и RunID в EpicState (plan/state.go)
  - [x] 4.2 SaveState вызывается перед каждой волной (Wave = waveIdx+1)
  - [x] 4.3 SaveState вызывается после каждой волны (Completed += wave epicIDs)
- [x] Task 5: Реализовать crash recovery в runInterleaved (AC: 6.6.4)
  - [x] 5.1 При старте: LoadState → если state exists и status="in-progress" → skip completed waves
  - [x] 5.2 State file path: `interleavedStatePath(projectRoot, outputDir)`
  - [x] 5.3 При успешном завершении: delete state file (clean exit)
  - [x] 5.4 При abort: keep state file (для recovery)
- [x] Task 6: Реализовать exit code mapping (AC: 6.6.2, 6.6.5)
  - [x] 6.1 Abort → return context.Canceled (maps to exitInterrupted=3)
  - [x] 6.2 Skip(s) → return ExitCodeError{Code: exitPartial} (maps to exit code 1)
  - [x] 6.3 All success → return nil (exit code 0)
- [x] Task 7: Создать тесты (AC: все)
  - [x] 7.1 `TestPromptWaveFailure_Retry` — input "r\n" → ActionRetry (AC-6.6.1)
  - [x] 7.2 `TestPromptWaveFailure_Skip` — input "S\n" → ActionSkip (AC-6.6.1)
  - [x] 7.3 `TestPromptWaveFailure_Abort` — input "A\n" → ActionAbort (AC-6.6.1)
  - [x] 7.4 `TestRunInterleaved_WaveFailure_NoInteractive` — auto-skip, verify exit code 1 (AC-6.6.2)
  - [x] 7.5 `TestCreateWaveTag_Success` — git tag created in temp repo (AC-6.6.3)
  - [x] 7.6 `TestCreateWaveTag_NotGitRepo` — warning logged, no error (AC-6.6.3)
  - [x] 7.7 `TestEpicState_WaveResults` — SaveState with WaveResults+RunID, LoadState recovers (AC-6.6.4)
  - [x] 7.8 `TestRunInterleaved_CrashRecovery` — state file exists → skip completed waves (AC-6.6.4)
  - [x] 7.9 `TestRunInterleaved_Abort_ExitCode` — abort → exit code 3 (AC-6.6.5)
  - [x] 7.10 `TestRunInterleaved_CleanExit_DeletesState` — success → state file removed
  - [x] 7.11 `TestPromptWaveFailure_EOF` — EOF → ActionAbort
  - [x] 7.12 `TestPromptWaveFailure_InvalidThenRetry` — invalid input → reprompt
  - [x] 7.13 `TestRunInterleaved_WaveFailure_Interactive_Skip` — interactive skip → partial exit
- [x] Task 8: Финальная проверка
  - [x] 8.1 `go test ./cmd/ralph/... -count=1` проходит
  - [x] 8.2 `go test ./plan/... -count=1` проходит
  - [x] 8.3 No -race on Windows (CGO_ENABLED=0)
  - [x] 8.4 Existing state tests pass (plan/state_test.go)

## Dev Notes

### Архитектурный контекст

Wave failure handling — defensive layer на wave loop (Story 4.5). Три стратегии: retry/skip/abort. Crash recovery через EpicState persistence. Git tags — checkpoint markers.

### R/S/A Pattern

Аналогично gates.Prompt pattern, но упрощённый (3 действия вместо approve/reject/retry/quit):

```go
func promptWaveFailure(pw io.Writer, reader io.Reader, waveNum int, waveErr error) WaveFailureAction {
    fmt.Fprintf(pw, "[wave %d] Ошибка: %v\n[R]etry / [S]kip / [A]bort? ", waveNum, waveErr)
    scanner := bufio.NewScanner(reader)
    for scanner.Scan() {
        switch strings.ToLower(strings.TrimSpace(scanner.Text())) {
        case "r": return ActionRetry
        case "s": return ActionSkip
        case "a": return ActionAbort
        }
        fmt.Fprint(pw, "[R]etry / [S]kip / [A]bort? ")
    }
    return ActionAbort // EOF = abort
}
```

### Git Tag Format

`ralph-{RunID}-wave-{N}-complete`

RunID — short identifier для run session. Варианты:
1. Timestamp-based: `20260313-1430` (human-readable)
2. UUID[:8]: `a1b2c3d4` (unique)

Timestamp проще и достаточно unique для single-user tool.

### EpicState Extension

Текущий EpicState (plan/state.go):
```go
type EpicState struct {
    Version     int      `json:"version"`
    CurrentEpic string   `json:"current_epic"`
    Wave        int      `json:"wave"`
    Completed   []string `json:"completed"`
    Status      string   `json:"status"`
}
```

Добавляемые поля:
- `CurrentWave int` — номер текущей волны (для resume)
- `WaveResults map[string]string` — per-wave status ("done"/"skipped")
- `RunID string` — identifier текущего run

Поле `Wave int` уже есть — можно reuse. Но `Wave` = wave index в batch mode. `CurrentWave` — для interleaved mode (более explicit naming). Решение: использовать существующее поле `Wave` для interleaved mode тоже.

### Exit Code Mapping

Existing exit codes (cmd/ralph/exit.go):
- 0: success
- 1: partial (exitPartial)
- 3: interrupted (exitInterrupted)
- 4: fatal (exitFatal)

Для interleaved:
- All waves success → return nil → exit 0
- Some waves skipped → ExitCodeError{Code: 1} → exit 1
- Abort → context.Canceled → exit 3
- Generation failure → regular error → exit 4

### Crash Recovery Flow

```
Start runInterleaved:
  1. LoadState(statePath)
  2. If state exists && status == "in-progress":
     - resumeWave = state.Wave
     - completedEpics = load from state.Completed
  3. For each wave:
     - If waveIdx < resumeWave: skip (already done)
     - SaveState before wave (CurrentWave = waveIdx)
     - Generate + Execute
     - SaveState after wave (update Completed)
  4. On success: delete state file
  5. On abort: keep state file
```

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ менять wave loop structure (Story 4.5) — эта стори ДОБАВЛЯЕТ failure handling
- НЕ менять exit code constants в exit.go — reuse existing
- НЕ менять existing EpicState fields — только добавлять новые
- НЕ блокировать план на git tag failure — log warning only
- НЕ использовать os.Exit в cmd/ralph/plan.go — return errors
- НЕ добавлять новые зависимости

### Project Structure Notes

- `cmd/ralph/plan.go` — СУЩЕСТВУЮЩИЙ файл, добавить wave failure handling, git tags, crash recovery
- `plan/state.go` — СУЩЕСТВУЮЩИЙ файл, расширить EpicState
- `plan/state_test.go` — СУЩЕСТВУЮЩИЙ файл, добавить тесты для новых полей
- `cmd/ralph/plan_test.go` — СУЩЕСТВУЮЩИЙ файл, добавить integration тесты
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей (bufio, os/exec — stdlib)

### References

- [Source: docs/epics-planner-v3.md#Story 4.6: Wave failure handling + git tags + crash recovery] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 6.6] -- AC-6.6.1..AC-6.6.5
- [Source: plan/state.go:EpicState] -- existing state struct (строка 16)
- [Source: plan/state.go:SaveState] -- existing save function (строка 25)
- [Source: plan/state.go:LoadState] -- existing load function (строка 40)
- [Source: cmd/ralph/exit.go] -- exit code constants (строка 13)
- [Source: gates/gates.go:Prompt] -- existing gate prompt pattern
- [Source: docs/prd-planner-v3.md#FR26] -- Wave failure handling
- [Source: docs/prd-planner-v3.md#FR27] -- Git tag checkpoints
- [Source: docs/prd-planner-v3.md#FR42] -- Crash recovery

## Dev Agent Record

### Context Reference

### Agent Model Used

Claude Opus 4.6

### Debug Log References

### Completion Notes List

- Added `WaveFailureAction` type with `ActionRetry`, `ActionSkip`, `ActionAbort` constants.
- Added `promptWaveFailure(pw, reader, waveNum, err)` — R/S/A interactive menu, EOF → Abort, invalid → reprompt.
- Added `createWaveTag(pw, projectRoot, runID, waveNum)` — creates `ralph-{RunID}-wave-{N}-complete` git tag, non-fatal on failure (logs warning).
- Added `interleavedStatePath(projectRoot, outputDir)` — returns state file path.
- Added `keysFromMap` and `copyMap` helpers for map operations.
- Extended `EpicState` in `plan/state.go` with `WaveResults map[string]string` and `RunID string` fields (backward-compatible, omitempty).
- Rewrote `runInterleaved` with full crash recovery: LoadState on start → skip completed waves → SaveState before/after each wave → delete state on clean exit → keep on abort.
- Wave failure handling: NoInteractive → auto-skip with log; interactive → R/S/A prompt. Retry uses `goto runnerRetry`, skip uses `goto waveEnd`.
- Exit code mapping: all success → nil (0), skipped waves → ExitCodeError{exitPartial} (1), abort → context.Canceled (3).
- RunID reused from existing `generateRunID()` in cmd/ralph/run.go (UUIDv4).
- WaveResults tracks per-epic status ("done"/"skipped") in EpicState.
- Added 13 tests covering all 5 ACs: promptWaveFailure (5 tests), createWaveTag (2 tests), EpicState extension (1 test), runInterleaved integration (5 tests).
- All existing Story 4.5 tests and plan/state tests pass.

### File List

- cmd/ralph/plan.go (modified: added WaveFailureAction, promptWaveFailure, createWaveTag, interleavedStatePath, keysFromMap, copyMap; rewrote runInterleaved with crash recovery + wave failure handling; added imports: bufio, os/exec)
- cmd/ralph/plan_test.go (modified: added 13 tests for Story 4.6 ACs)
- plan/state.go (modified: added WaveResults and RunID fields to EpicState)
