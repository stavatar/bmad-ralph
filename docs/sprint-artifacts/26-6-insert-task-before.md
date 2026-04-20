# Story 26.6: InsertTaskBefore — вставка fix-задачи в sprint-tasks.md

Status: done

## Story

As a ralph runner,
I want to insert a fix-task before the current failing task in sprint-tasks.md,
So that the fix-task executes first, fixing the environment before retrying the original task.

## Acceptance Criteria

**AC-1:** `InsertTaskBefore(tasksFile, beforeTask, newTask string) error` reads the file, inserts `- [ ] newTask` on the line immediately above the first occurrence of `- [ ] beforeTask`, and writes the file back.

**AC-2:** Given `beforeTask` is not found in the file (neither as `- [ ]` nor `- [x]`), when `InsertTaskBefore` is called, then it returns a wrapped error.

**AC-3:** Whitespace/indent is preserved: the inserted line uses the same indentation as the `beforeTask` line.

**AC-4:** Multiple calls to `InsertTaskBefore` for the same `beforeTask` each insert above it (stack behavior — most recent insert is closest to beforeTask).

**AC-5:** Max 2 env-fix tasks per original task (loop protection). `EnvFixCount` field in `TaskEscalation` struct tracks this. Third call returns error.

**AC-6:** Tests: insert before first task, insert before middle task, insert two tasks for same beforeTask, insert third → error, beforeTask not found → error, indentation preserved.

## Tasks / Subtasks

- [x] Task 1: Add `EnvFixCount` field to `TaskEscalation` struct (AC: #5)
  - [x] 1.1 Add `EnvFixCount int` with JSON tag `"env_fix_count"` to `TaskEscalation` in `runner/escalation.go`
  - [x] 1.2 Field persists via `.ralph/escalation-state.json` (existing persistence mechanism)
- [x] Task 2: Implement `InsertTaskBefore` function (AC: #1, #2, #3)
  - [x] 2.1 Add to `runner/scan.go` next to `ReplaceTask`
  - [x] 2.2 Read file via `os.ReadFile`
  - [x] 2.3 Split into lines, find line containing `- [ ] beforeTask` (first match)
  - [x] 2.4 If not found, also try `- [x] beforeTask` (task may have been completed)
  - [x] 2.5 If still not found → `return fmt.Errorf("runner: insert task: task not found in file")`
  - [x] 2.6 Extract indentation from the found line (leading whitespace before `- [`)
  - [x] 2.7 Insert `indent + "- [ ] " + newTask` on the line above
  - [x] 2.8 Write back with `os.WriteFile` (same permissions 0644)
  - [x] 2.9 Error wrapping: `fmt.Errorf("runner: insert task: read: %w", err)` and `fmt.Errorf("runner: insert task: write: %w", err)`
- [x] Task 3: Add max env-fix guard (AC: #5)
  - [x] 3.1 Caller (Story 26.7) increments `taskEsc.EnvFixCount` before calling `InsertTaskBefore`
  - [x] 3.2 If `taskEsc.EnvFixCount > 2` → return sentinel error (e.g., `ErrEnvFixLimit`)
  - [x] 3.3 Define `var ErrEnvFixLimit = errors.New("env fix limit reached")` in `runner/escalation.go`
  - [x] 3.4 Note: the limit check is in the caller (orchestration), not in InsertTaskBefore itself — InsertTaskBefore is a pure file operation
- [x] Task 4: Write tests (AC: #6)
  - [x] 4.1 `TestInsertTaskBefore_FirstTask`: insert before first task in file → new task appears above
  - [x] 4.2 `TestInsertTaskBefore_MiddleTask`: insert before middle task → correct position
  - [x] 4.3 `TestInsertTaskBefore_TwoInserts`: two inserts for same task → both present, most recent is closest
  - [x] 4.4 `TestInsertTaskBefore_TaskNotFound`: beforeTask not in file → error
  - [x] 4.5 `TestInsertTaskBefore_IndentPreserved`: indented task `  - [x] task` → inserted line has same indent
  - [x] 4.6 `TestInsertTaskBefore_FileReadError`: non-existent file path → wrapped error
  - [x] 4.7 `TestErrEnvFixLimit_Sentinel`: verify `errors.Is(err, ErrEnvFixLimit)` works

## Dev Notes

### Architecture & Design Context

**InsertTaskBefore follows the ReplaceTask pattern** (runner/scan.go:76) — read file, modify content, write file. The difference is that ReplaceTask replaces a line while InsertTaskBefore inserts a new line before a target line.

**Separation of concerns:** InsertTaskBefore is a pure file operation — it does not check the env-fix count limit. The limit check (`EnvFixCount > 2`) belongs in the orchestration code (Story 26.7) which calls InsertTaskBefore. This keeps InsertTaskBefore reusable for other purposes.

**EnvFixCount persistence:** The `EnvFixCount` field in `TaskEscalation` is automatically persisted to `.ralph/escalation-state.json` by the existing `SaveEscalationState`/`LoadEscalationState` mechanism (Story 25.5). No new persistence code needed.

**Stack behavior:** Multiple inserts before the same task create a stack — the most recently inserted task is closest to the original task. This means the most recent env-fix runs first (LIFO), which makes sense: the latest fix addresses the latest failure.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/scan.go` | Add InsertTaskBefore function | Next to ReplaceTask (~line 76) |
| `runner/escalation.go` | Add EnvFixCount to TaskEscalation + ErrEnvFixLimit sentinel | TaskEscalation struct (~line 73) |
| `runner/scan_test.go` | Add 6 test scenarios | Table-driven, t.TempDir for file I/O |
| `runner/escalation_test.go` | Add ErrEnvFixLimit sentinel test | errors.Is verification |

### Project Structure Notes

- `InsertTaskBefore` is a package-level function (not a method on Runner) — same as `ReplaceTask`
- Uses `os.ReadFile`/`os.WriteFile` — same I/O pattern as `ReplaceTask`
- Line matching: search for `"- [ ] " + beforeTask` as substring in each line
- `ErrEnvFixLimit` sentinel goes in `escalation.go` (escalation concern), not in `scan.go` (file I/O concern)

### Critical Patterns

- **First match wins:** If `beforeTask` appears multiple times, insert before the first occurrence (consistent with ReplaceTask behavior).
- **Indentation detection:** Use `strings.TrimLeft(line, " \t")` to measure indent, then `line[:len(line)-len(trimmed)]` to extract the indent prefix.
- **Newline preservation:** When splitting/joining lines, preserve the original newline style. Use `strings.Split(content, "\n")` and `strings.Join(lines, "\n")`.
- **Write permissions:** Use `0644` for `os.WriteFile` — same as ReplaceTask.
- **Error wrapping consistency:** `"runner: insert task:"` prefix for all errors.

### References

- [Source: docs/epics-env-auto-recovery.md#Story 26.6] — Full AC and context
- [Source: docs/sprint-artifacts/tech-spec-env-auto-recovery.md#Story 26.6] — Tech-spec AC details
- [Source: runner/scan.go:76-95] — ReplaceTask (pattern to follow)
- [Source: runner/escalation.go:69-82] — TaskEscalation struct (add EnvFixCount field)
- [Source: runner/escalation.go:56-60] — Existing sentinel errors pattern
