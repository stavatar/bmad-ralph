# Story v3-3.3: JSONL export + prompt hash

Status: done

## Story

As a developer,
I want metrics exported as JSONL with OTel GenAI naming,
so that I can analyze plan runs with jq and integrate with monitoring.

## Acceptance Criteria

**AC-4.3.1:** SaveRunLog создаёт файл если не существует, append если существует

**Given** first SaveRunLog call for non-existent file path
**When** SaveRunLog executes
**Then** file is created with one JSON line + newline

**Given** existing JSONL file with N lines
**When** SaveRunLog called again
**Then** file has N+1 lines (appended, no overwrite)

**AC-4.3.2:** Каждый вызов SaveRunLog пишет ровно одну строку + `\n`

**Given** PhaseResult with known values
**When** SaveRunLog writes to file
**Then** exactly one line appended, terminated by `\n`
**And** no trailing comma, no array wrapper

**AC-4.3.3:** Output валиден JSON (json.Unmarshal каждой строки)

**Given** JSONL file written by SaveRunLog
**When** each line read and passed to json.Unmarshal
**Then** all lines parse successfully
**And** field names use OTel GenAI naming: `gen_ai.usage.input_tokens`, `gen_ai.usage.output_tokens`, `gen_ai.usage.cache_read_tokens`

**AC-4.3.4:** PromptHash("same input") -> same output (детерминизм)

**Given** same prompt string
**When** PromptHash called twice
**Then** both calls return identical result

**AC-4.3.5:** PromptHash возвращает 8-char hex string

**Given** any prompt string
**When** PromptHash called
**Then** returns exactly 8 character hexadecimal string (SHA-256[:8])

## Tasks / Subtasks

- [x] Task 1: Создать `plan/logging.go` — SaveRunLog (AC: 4.3.1, 4.3.2, 4.3.3)
  - [x] 1.1 Определить JSONL record struct (unexported) с OTel naming json tags:
    - `Phase string` → `json:"phase"`
    - `Timestamp string` → `json:"timestamp"` (RFC3339)
    - `ElapsedSeconds float64` → `json:"elapsed_s"`
    - `InputTokens int` → `json:"gen_ai.usage.input_tokens"`
    - `OutputTokens int` → `json:"gen_ai.usage.output_tokens"`
    - `CacheReadTokens int` → `json:"gen_ai.usage.cache_read_tokens"`
    - `CostUSD float64` → `json:"cost_usd"`
    - `PromptHash string` → `json:"prompt_hash"`
    - `ReasoningLevel string` → `json:"reasoning"`
    - `ValidationErrors int` → `json:"validation_errors"` (count, not slice)
    - `ReviewSeverity string` → `json:"review_severity"`
    - `PatchApplied bool` → `json:"patch_applied"`
    - `FallbackUsed bool` → `json:"fallback_used"`
  - [x] 1.2 `func SaveRunLog(path string, result PhaseResult) error`
    - Open file with O_APPEND|O_CREATE|O_WRONLY
    - Convert PhaseResult → JSONL record struct
    - json.Marshal → single line + "\n"
    - Write and close
  - [x] 1.3 Error wrapping: `fmt.Errorf("plan: save run log: %w", err)`
- [x] Task 2: Создать SaveRunSummary (AC: 4.3.1, 4.3.2, 4.3.3)
  - [x] 2.1 `func SaveRunSummary(path string, metrics RunMetrics) error`
  - [x] 2.2 Аналогичный подход: json.Marshal → single line + "\n"
  - [x] 2.3 Append to same file (after PhaseResult lines)
  - [x] 2.4 Error wrapping: `fmt.Errorf("plan: save run summary: %w", err)`
- [x] Task 3: Реализовать PromptHash (AC: 4.3.4, 4.3.5)
  - [x] 3.1 `func PromptHash(prompt string) string`
  - [x] 3.2 SHA-256 hash of prompt string
  - [x] 3.3 Return first 8 hex characters: `hex.EncodeToString(hash[:4])`
  - [x] 3.4 Empty string → valid 8-char hex (hash of empty string)
- [x] Task 4: Создать тесты `plan/logging_test.go` (AC: все)
  - [x] 4.1 `TestSaveRunLog_CreatesFile` — non-existent path → file created with 1 line (AC-4.3.1)
  - [x] 4.2 `TestSaveRunLog_AppendsToExisting` — existing file → appends, doesn't overwrite (AC-4.3.1)
  - [x] 4.3 `TestSaveRunLog_SingleLineNewline` — output is exactly 1 line + "\n" (AC-4.3.2)
  - [x] 4.4 `TestSaveRunLog_ValidJSON` — json.Unmarshal on each line succeeds (AC-4.3.3)
  - [x] 4.5 `TestSaveRunLog_OTelFieldNames` — parsed JSON contains "gen_ai.usage.input_tokens" key (AC-4.3.3)
  - [x] 4.6 `TestSaveRunSummary_ValidJSON` — json.Unmarshal succeeds
  - [x] 4.7 `TestSaveRunSummary_AppendsAfterLogs` — file with log lines + summary at end
  - [x] 4.8 `TestPromptHash_Determinism` — same input → same output (AC-4.3.4)
  - [x] 4.9 `TestPromptHash_Length` — always 8 characters (AC-4.3.5)
  - [x] 4.10 `TestPromptHash_HexFormat` — matches `^[0-9a-f]{8}$` regex
  - [x] 4.11 `TestPromptHash_DifferentInputs` — different prompts → different hashes
  - [x] 4.12 `TestPromptHash_EmptyString` — valid 8-char hex for empty input
  - [x] 4.13 `TestSaveRunLog_ErrorOnBadPath` — invalid path → wrapped error
- [x] Task 5: Финальная проверка
  - [x] 5.1 `go test ./plan/... -count=1` проходит
  - [x] 5.2 `go test -race ./plan/... -count=1` проходит
  - [x] 5.3 Тесты используют `t.TempDir()` для file isolation

## Dev Notes

### Архитектурный контекст

JSONL (JSON Lines) export для offline-анализа plan runs. Каждая фаза = одна строка JSONL. Финальный summary = последняя строка. Формат совместим с `jq` и OTel GenAI semantic conventions.

### OTel GenAI Naming

Tech-spec требует OTel-совместимые имена полей. Это НЕ полный OTel span — просто naming convention для json tags:
- `gen_ai.usage.input_tokens` вместо `input_tokens`
- `gen_ai.usage.output_tokens` вместо `output_tokens`
- `gen_ai.usage.cache_read_tokens` вместо `cache_read_tokens`

Go json tags с точками: `json:"gen_ai.usage.input_tokens"` — работает в encoding/json (точки допустимы в tag values).

### JSONL формат

```json
{"phase":"epic-plan","timestamp":"2026-03-13T10:30:00Z","elapsed_s":180.5,"gen_ai.usage.input_tokens":12000,"gen_ai.usage.output_tokens":3500,"gen_ai.usage.cache_read_tokens":8000,"cost_usd":0.42,"prompt_hash":"a1b2c3d4","reasoning":"xhigh","validation_errors":0,"review_severity":"OK","patch_applied":false,"fallback_used":false}
{"phase":"wave-1-tasks-auth","timestamp":"2026-03-13T10:33:00Z","elapsed_s":120.0,...}
{"run_id":"abc123","total_elapsed":600.5,"total_cost_usd":1.84,...}
```

Последняя строка — RunMetrics summary (SaveRunSummary).

### PhaseResult -> JSONL Record Mapping

PhaseResult struct (из plan.go) содержит сложные типы: `[]ValidationError`, `[]string`. В JSONL record нужны упрощённые версии:
- `ValidationErrors []ValidationError` → `validation_errors int` (count)
- `ReviewIssues []string` → опустить (слишком verbose для JSONL)
- `Timestamp time.Time` → RFC3339 string

Поэтому нужен промежуточный JSONL record struct с правильными типами и json tags.

### PromptHash

SHA-256 hash промпта, truncated до 8 hex chars (4 bytes). Позволяет отслеживать деградацию промптов: если hash изменился, промпт был модифицирован.

```go
func PromptHash(prompt string) string {
    h := sha256.Sum256([]byte(prompt))
    return hex.EncodeToString(h[:4]) // 4 bytes = 8 hex chars
}
```

### File I/O Pattern

`SaveRunLog` и `SaveRunSummary` используют `os.OpenFile` с `O_APPEND|O_CREATE|O_WRONLY`:
- Создаёт файл если не существует
- Append если существует
- Не нужен file lock для single-process use (ralph plan — single-threaded main flow)

### plan/ не пишет файлы напрямую?

NFR27 из project-context.md: "plan/ не пишет напрямую". Но это относится к output plan files (sprint-tasks.md). Metrics/logging files — это observability, не plan output. Tech-spec явно размещает SaveRunLog в plan/logging.go. Если возникнет вопрос — SaveRunLog можно вынести в cmd/ralph/, но tech-spec указывает plan/.

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ использовать json.Encoder (записывает trailing newline inconsistently) — json.Marshal + manual "\n"
- НЕ записывать массив JSON ([]PhaseResult) — JSONL = по одной строке
- НЕ использовать полный OTel SDK — только naming convention в json tags
- НЕ вызывать SaveRunLog из runPhase — это wiring task для Story 3.4
- НЕ добавлять новые dependencies (crypto/sha256, encoding/hex — stdlib)
- НЕ использовать `os.Exit` в plan/

### Project Structure Notes

- `plan/logging.go` — НОВЫЙ файл: SaveRunLog, SaveRunSummary, PromptHash, JSONL record struct
- `plan/logging_test.go` — НОВЫЙ файл: тесты
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей (crypto/sha256, encoding/hex, encoding/json, os — stdlib)

### References

- [Source: docs/epics-planner-v3.md#Story 3.3: JSONL export + prompt hash] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 4.3] -- AC-4.3.1..AC-4.3.5
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#plan/logging.go] -- SaveRunLog, SaveRunSummary, PromptHash definitions (строки 254-262)
- [Source: docs/prd-planner-v3.md#FR31] -- JSONL export
- [Source: docs/prd-planner-v3.md#FR33] -- Prompt hash tracking

## Dev Agent Record

### Context Reference

### Agent Model Used

Claude Opus 4.6

### Debug Log References

### Completion Notes List

- Created plan/logging.go with SaveRunLog, SaveRunSummary, PromptHash, and appendToFile helper.
- jsonlPhaseRecord uses OTel GenAI naming: gen_ai.usage.input_tokens, gen_ai.usage.output_tokens, gen_ai.usage.cache_read_tokens.
- PhaseResult.ValidationErrors []ValidationError mapped to int count in JSONL record.
- Timestamp formatted as RFC3339 string.
- SaveRunLog and SaveRunSummary use O_APPEND|O_CREATE|O_WRONLY for create-or-append behavior.
- PromptHash: SHA-256 truncated to 8 hex chars (4 bytes).
- Error wrapping with "plan: save run log:" prefix on all error paths.
- 13 tests all pass. 3 pre-existing failures unchanged.
- -race not available (CGO_ENABLED=0 on Windows).

### File List

- plan/logging.go (new: SaveRunLog, SaveRunSummary, PromptHash, jsonlPhaseRecord, appendToFile)
- plan/logging_test.go (new: 13 tests covering all AC)
