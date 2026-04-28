# Story 32-4: Scanner buffer expansion для JSONL env-detection

Status: Draft → Validation

## Story

Как ралф, читающий JSONL session file от Claude Code CLI для env-detection (Эпик 29 ENV_SETUP recovery), я хочу читать большие JSONL-line'ы (>64KB) без сбоя `bufio.Scanner: token too long`, чтобы env-detection работал на длинных сессиях с большими `tool_result` блоками. В production smoke-test 2026-04-27 на codeLearnPlatform 11 повторов (28% execute-сессий из 40) попадали под этот сбой — env-detection возвращала `nil, nil` (graceful degradation) и Эпик 31 EXHAUSTED diagnostic подхватывал на следующем уровне с потерей точности.

## Контекст

### Триггер story (Bug H-1)

Production smoke-test 2026-04-27: 11 повторов `runner: detect env: read: bufio.Scanner: token too long` в `ralph-stderr.log`.

**Корневая причина:** `runner/env_detect.go:134` использует `bufio.NewScanner(f)` без `scanner.Buffer()` — default `bufio.MaxScanTokenSize = 64*1024` (64 KB). Claude Code JSONL пишет полную сессию **одним JSONL-line per turn** — после 10 turn'ов с большими `tool_result` блоками (например, `pnpm install` с verbose output, или содержание прочитанного файла) одна строка превышает 64 KB.

**Текущее поведение:**
- `scanner.Scan()` останавливается, `scanner.Err()` возвращает `bufio.ErrTooLong`.
- `DetectEnvIssues` возвращает `nil, error wrapped(bufio.ErrTooLong)` (line 151-153).
- Caller (`runner/escalation.go` через сигнал `ENV_SETUP`) видит error, log'ит WARN, продолжает без env-detection.
- **Impact:** env recovery не срабатывает → грязное worktree → следующая сессия видит mixed state → ENV_SETUP сигнал снова → петля. Это понижено до **HIGH** (не CRITICAL) потому что Эпик 31 EXHAUSTED diagnostic подхватывает на следующем уровне (`graceful degradation`); но скорость диагностики страдает.

### Существующий код (verified HEAD `feat/epic9-alt`)

`runner/env_detect.go:121-182 DetectEnvIssues`:
```go
func DetectEnvIssues(jsonlPath string) ([]EnvIssue, error) {
    f, err := os.Open(jsonlPath)
    if err != nil {
        return nil, fmt.Errorf("runner: detect env: %w", err)
    }
    defer f.Close()

    var errorTexts []string
    scanner := bufio.NewScanner(f)            // ← line 134; точка patch'а
    for scanner.Scan() {
        // ... parse jl/block ...
    }
    if err := scanner.Err(); err != nil {
        return nil, fmt.Errorf("runner: detect env: read: %w", err) // ← line 151-153
    }
    // ...
}
```

**Положительная сторона:** error wrap уже **корректный** — `bufio.ErrTooLong` (sentinel в `bufio` пакете) пробрасывается через `%w`. Тест `errors.Is(err, bufio.ErrTooLong)` уже работает. Patch только расширяет buffer; error-handling логика remains.

### 3 non-JSONL Scanner callsite'а вне `runner/env_detect.go` (verified grep)

| File:line | Контекст | Patch | Doc-comment |
|---|---|---|---|
| `gates/gates.go:38` | `bufio.NewScanner(gate.Reader)` для interactive prompt input (gate approve/skip/quit/retry) | **НЕ нужен** | + AC-5 |
| `cmd/ralph/distill.go:66` | `bufio.NewScanner(os.Stdin)` для y/N retry prompt | **НЕ нужен** | + AC-5 |
| `cmd/ralph/plan.go:573` | `bufio.NewScanner(reader)` в `promptWaveFailure` для R/S/A menu | **НЕ нужен** | + AC-5 |

**Note:** Brief team-lead'а указал `cmd/ralph/plan.go:567` — это line объявления struct'а `WaveControlConfig` (`StdinReader io.Reader`); реальный `bufio.NewScanner(reader)` находится на **`:573`** (внутри `promptWaveFailure`). Spec использует actual line.

**Rationale «patch не нужен»** для всех трёх:
- Все три читают **stdin** (interactive CLI input).
- Stdin user input типично 1-100 байт (одна команда: `R`, `S`, `A`, `y`, `N`, опциональный freeform feedback line).
- 64 KB default buffer достаточен для любых realistic command line scenarios — даже `git`-style multi-line commit message <10 KB.
- Изменение buffer для CLI prompts увеличит memory footprint без выгоды.

### Существующие инварианты (не ломать)

- `DetectEnvIssues` сигнатура `(jsonlPath string) ([]EnvIssue, error)` — НЕ меняется.
- Existing error path (line 151-153) `scanner.Err()` wrap'ает inner error через `%w` — сохраняем (только теперь wrap'ает `bufio.ErrTooLong` лишь когда line > 16 MB вместо 64 KB).
- Graceful skip malformed JSONL lines (line 138-139 `json.Unmarshal != nil → continue`) — НЕ меняется.
- 3 stdin Scanner callsite'ов — НЕ меняем поведение, только doc-comment.
- `scanner.Buffer(...)` API per Go stdlib: `func (s *Scanner) Buffer(buf []byte, max int)`. **Важно:** должен вызываться **до** первого `scanner.Scan()`, иначе panic. Buf — initial capacity (start с 64 KB разумно), max — upper bound.

## Acceptance Criteria

### Структурные изменения (AC-1..AC-2)

**AC-1 (scanner.Buffer expansion):** В `runner/env_detect.go:DetectEnvIssues` — между `scanner := bufio.NewScanner(f)` (line 134) и `for scanner.Scan() { ... }` (line 135) — вставить:
```go
scanner.Buffer(make([]byte, 0, 64*1024), MaxJSONLLineSize)
```
Initial buffer capacity 64 KB (= existing default), max — `MaxJSONLLineSize` константа (см. AC-2). Реализация:
```go
scanner := bufio.NewScanner(f)
// Story 32-4: expand line size cap from default 64 KB to MaxJSONLLineSize
// (16 MB) for Claude Code JSONL session files which can pack large
// tool_result blocks into a single per-turn line. Initial capacity 64 KB
// keeps memory low for typical small lines; max grows on demand.
scanner.Buffer(make([]byte, 0, 64*1024), MaxJSONLLineSize)
for scanner.Scan() {
    // ...
}
```

**AC-2 (MaxJSONLLineSize константа):** В начале `runner/env_detect.go` (после импортов, до `EnvPattern struct`) объявлена:
```go
// MaxJSONLLineSize bounds Scanner buffer size when reading Claude Code
// session JSONL files to 16 MB. Rationale: a single JSONL line packs an
// entire CLI turn — including tool_result content blocks (file reads,
// pnpm install logs, etc). Typical: 1-50 KB; observed 90th percentile:
// 200 KB; production worst case (Story 32-4 trigger): ~5 MB. 16 MB
// upper bound covers all realistic cases with 3x headroom; sets a
// hard ceiling against pathological malformed JSONL (one giant
// unterminated line that exhausts memory).
//
// Convention (Story 32-4 AC-5b): every NEW callsite reading
// JSONL/log/file content (NOT stdin/CLI prompts) MUST use
// scanner.Buffer(make([]byte, 0, 64*1024), MaxJSONLLineSize). Stdin/CLI
// prompt callsites in gates/, cmd/ralph/ continue to use default 64 KB —
// see those files' inline doc-comments.
const MaxJSONLLineSize = 16 * 1024 * 1024
```
Расположение: рядом с `EnvPattern struct` declaration (`runner/env_detect.go:14`); перед или после — verifier выберет (рекомендуется перед, как top-of-file constant).

### Тесты (AC-3..AC-4)

**AC-3 (large tool_result block — happy path):** `TestDetectEnvIssues_LargeToolResultBlock`:
```go
// Setup: build JSONL line ~5 MB containing one tool_result block с
// IsError=true и Content содержащим recognizable env error pattern
// (e.g., "EADDRINUSE: address already in use" → port_in_use category).
//
// Construction:
//   padding := strings.Repeat("x", 5*1024*1024)
//   block := contentBlock{Type: "tool_result", IsError: true, Content: padding + "\nEADDRINUSE: address already in use :3000"}
//   blockJSON, _ := json.Marshal(block)
//   jl := jsonlLine{...}; jl.Message.Content = []json.RawMessage{blockJSON}
//   line, _ := json.Marshal(jl)
//   os.WriteFile(jsonlPath, append(line, '\n'), 0644)
//
// Action: issues, err := DetectEnvIssues(jsonlPath)
//
// Assertions:
//   - err == nil (NO bufio.Scanner: token too long)
//   - len(issues) == 1
//   - issues[0].Category == "port_in_use"
//   - issues[0].Detail содержит "EADDRINUSE"
//
// Without Story 32-4 patch: err != nil; errors.Is(err, bufio.ErrTooLong) — тест fails.
// С patch'ем: detection succeeds.
```

**Practical note:** 5 MB padding генерируется в `t.TempDir()` — NTFS/WSL filesystem обработает без проблем. Test не fast (~100-200 ms на write+read), но допустимо для unit-test'а реального fix (нет другого способа верифицировать buffer expansion).

**AC-4 (oversized line — graceful error):** `TestDetectEnvIssues_OversizedLine`:
```go
// Setup: create JSONL file с **одной** line >16 MB (i.e., > MaxJSONLLineSize).
//
// Construction:
//   oversized := strings.Repeat("x", MaxJSONLLineSize + 1024)  // 16 MB + 1 KB
//   os.WriteFile(jsonlPath, append([]byte(oversized), '\n'), 0644)
//
// Action: issues, err := DetectEnvIssues(jsonlPath)
//
// Assertions:
//   - err != nil
//   - errors.Is(err, bufio.ErrTooLong) == true (sentinel propagation через %w)
//   - issues == nil (или len == 0)
//   - error message содержит "runner: detect env: read:" (existing wrap prefix)
//
// Защита от регрессии: panic вместо graceful error. Также гарантирует что
// 16 MB hard ceiling работает (а не silently растёт до OOM).
```

**AC-4b (existing error path PRESERVED):** `TestDetectEnvIssues_FileNotFound` (existing, если есть в `runner/env_detect_test.go`) — НЕ должен сломаться. Patch на `scanner.Buffer()` не затрагивает file-open error path (line 126-128).

**AC-4c (existing happy path PRESERVED):** Существующие тесты на `DetectEnvIssues` с маленькими JSONL fixtures (lines <64 KB) — все PASS без adapt'а. `scanner.Buffer()` с initial 64 KB capacity ведёт себя identical для small lines.

### Audit (AC-5..AC-5b)

**AC-5 (audit doc-comments — 3 stdin callsite'а):** Каждый из 3 stdin Scanner callsite'ов получает inline doc-comment:

1. **`gates/gates.go:37-38`** (перед `scanner := bufio.NewScanner(gate.Reader)`):
```go
// Story 32-4 audit: stdin reader for interactive gate prompt
// (approve/skip/quit/retry + freeform feedback). User input is
// typically 1-200 bytes (single command + optional one-line feedback);
// default Scanner buffer (64 KB) is more than sufficient. No
// scanner.Buffer() override needed.
scanner := bufio.NewScanner(gate.Reader)
```

2. **`cmd/ralph/distill.go:65-66`** (перед `scanner := bufio.NewScanner(os.Stdin)`):
```go
// Story 32-4 audit: stdin reader for y/N retry prompt. Input is 1-2
// chars; default Scanner buffer (64 KB) sufficient. No override needed.
scanner := bufio.NewScanner(os.Stdin)
```

3. **`cmd/ralph/plan.go:572-573`** (перед `scanner := bufio.NewScanner(reader)` в `promptWaveFailure`):
```go
// Story 32-4 audit: stdin reader for R/S/A wave failure menu. Input is
// 1 char per choice; default Scanner buffer (64 KB) sufficient. No
// override needed.
scanner := bufio.NewScanner(reader)
```

**AC-5b (convention для новых callsite'ов):** Doc-comment константы `MaxJSONLLineSize` (см. AC-2) **явно** документирует convention: «every NEW callsite reading JSONL/log/file content (NOT stdin/CLI prompts) MUST use `scanner.Buffer(make([]byte, 0, 64*1024), MaxJSONLLineSize)`». Это устанавливает team-wide guidance и помогает future contributors не забыть buffer expansion.

### Production verification (AC-6)

**AC-6 (production verification):** Следующий smoke-test после деплоя 32-4:
1. `grep -c "bufio.Scanner: token too long" ralph-stderr.log` → **0** (главный критерий — Bug H-1 закрыт).
2. `grep -c "runner: detect env: read:" ralph-stderr.log` → ≥0 (нормально 0 если scanner buffer успешен; >0 только если JSONL >16 MB — patho case).
3. **Главный критерий:** env-detection работает на длинных execute-сессиях (>10 turn'ов с большими tool_result blocks) без `nil, nil` graceful-degradation fallback'а.

## Tasks / Subtasks

- [ ] **T1 (read prior art):**
  - `runner/env_detect.go` целиком (183 строки) — `DetectEnvIssues` (line 121-182), Scanner usage (line 134), error path (line 151-153).
  - `runner/env_detect_test.go` (existing tests на `DetectEnvIssues`) — для AC-4b/AC-4c regression sanity.
  - `gates/gates.go:30-50` (Prompt function with Scanner) для AC-5 doc-comment placement.
  - `cmd/ralph/distill.go:55-75` (retry prompt block) для AC-5 doc-comment placement.
  - `cmd/ralph/plan.go:569-595` (`promptWaveFailure` function) для AC-5 doc-comment placement.
  - Go stdlib `bufio.Scanner.Buffer` API documentation (kept in mind: must call before first Scan(), buf=initial capacity, max=upper bound).
  - `.claude/rules/test-error-patterns.md` — sentinel error через `errors.Is`, platform-agnostic.
  - `.claude/rules/test-mocks-infra.md` — fixture file generation patterns (для 5 MB / 16 MB JSONL).

- [ ] **T2 (constant + scanner.Buffer):** В `runner/env_detect.go`:
  - Добавить `const MaxJSONLLineSize = 16 * 1024 * 1024` после импортов с doc-comment (AC-2).
  - Добавить вызов `scanner.Buffer(make([]byte, 0, 64*1024), MaxJSONLLineSize)` сразу после `scanner := bufio.NewScanner(f)` (AC-1).
  - НЕ менять остальной body `DetectEnvIssues` — error path и parse logic preserved.

- [ ] **T3 (audit doc-comments — 3 файла):** Per AC-5:
  - `gates/gates.go:37` — pre-`bufio.NewScanner` doc-comment.
  - `cmd/ralph/distill.go:65` — pre-`bufio.NewScanner` doc-comment.
  - `cmd/ralph/plan.go:572` — pre-`bufio.NewScanner` doc-comment.
  Все три doc-comment'а имеют consistent prefix `// Story 32-4 audit:` для grepability.

- [ ] **T4 (тесты — 2 функции):**
  - `TestDetectEnvIssues_LargeToolResultBlock` (AC-3) — 5 MB JSONL fixture в `t.TempDir()`, parse, assert success.
  - `TestDetectEnvIssues_OversizedLine` (AC-4) — 16 MB+1 KB line, assert wrapped `bufio.ErrTooLong`.

  Test file: `runner/env_detect_test.go` (existing).

- [ ] **T5 (toolchain green):**
  - `go build ./...` clean.
  - `go vet ./...` clean.
  - `gofmt -l runner/ gates/ cmd/ralph/` empty.
  - `go test ./runner/... -run TestDetectEnvIssues -count=1` PASS — все existing + 2 новых теста.
  - `go test ./gates/... -count=1` PASS (только doc-comment добавлен, behavior identical).
  - `go test ./cmd/ralph/... -count=1` PASS (doc-comments only).
  - `go test ./... -count=1` все 8+ пакетов.
  - **Финальный grep audit:**
    - `grep -c "MaxJSONLLineSize" runner/env_detect.go` → **≥3** (const declaration + body usage + doc-comment self-reference).
    - `grep -c "scanner.Buffer(" runner/env_detect.go` → **1** (single callsite, single Scanner instance).
    - `grep -c "Story 32-4 audit:" gates/gates.go cmd/ralph/distill.go cmd/ralph/plan.go` → **3** (по одному per файл).
    - `grep -c "bufio.NewScanner" runner/env_detect.go` → **1** (single existing callsite).
  - **Clean-checkout build verification (per memory rule `feedback_atomic_commits_per_story`):**
    `git stash --include-untracked && go build ./... && go test ./... && git stash pop` — PASS до атомарного коммита.

## Dev Notes

### Why 16 MB и не 4 MB / unlimited

Production smoke-test 2026-04-27 наблюдения:
- JSONL line typical: 1-50 KB (basic prompt + small tool result).
- 90-й процентиль: 200 KB (полный prompt + medium-sized file content).
- Worst case (Bug H-1 trigger): ~5 MB (verbose pnpm install + large file read).
- Pathological: одна JSONL line с corrupted JSON может содержать gigabytes (если CLI hang без терминатора).

**16 MB баланс:**
- 3x headroom над worst-case 5 MB — устойчиво к будущему росту session size'а.
- Strict ceiling предотвращает OOM на patho cases.
- Memory peak: один Scanner instance, последовательное чтение, peak 16 MB worst case (приемлемо для single-process ralph).

Альтернативы:
- **4 MB** — слишком близко к 5 MB worst case; первый же длинный output сессии trigger'нёт `bufio.ErrTooLong` снова.
- **Unlimited** (`scanner.Buffer(buf, math.MaxInt32)`) — небезопасно (OOM на patho); упускает observability того, что именно превысило размер.
- **64 KB → 1 MB** (more conservative bump) — 5 MB worst case всё ещё trigger'нёт; недостаточно.

### Initial buffer capacity 64 KB (= existing default)

`scanner.Buffer(make([]byte, 0, 64*1024), MaxJSONLLineSize)`:
- **Initial capacity 64 KB:** для типичных JSONL lines (1-50 KB) — Scanner НЕ выделяет full 16 MB upfront. Slice grows on demand до `MaxJSONLLineSize` cap.
- **Max 16 MB:** жёсткий потолок; Scanner возвращает `bufio.ErrTooLong` если line превышает.
- Initial capacity = default `bufio.MaxScanTokenSize` (64 KB) — это **explicit equivalent** существующего behavior'а для small lines.

Без `make([]byte, 0, 64*1024)` (например, передача `nil`) — Scanner начинает с 4 KB и удваивает экспоненциально. Для типичных 1-50 KB lines это means 4→8→16→32→64 KB allocations за 4 grow steps. Initial 64 KB более эффективен (одно выделение для большинства lines).

### scanner.Buffer должен вызываться ДО первого Scan()

Go stdlib contract: `bufio.Scanner.Buffer` panics если вызвать после `scanner.Scan()`. Правильное место — **immediately after** `bufio.NewScanner(f)` и **before** `for scanner.Scan() { ... }`. Spec AC-1 явно фиксирует positioning.

### bufio.ErrTooLong — sentinel, propagation через %w

`bufio.ErrTooLong = errors.New("bufio.Scanner: token too long")` — package-level sentinel. Existing error wrap на line 151-153:
```go
if err := scanner.Err(); err != nil {
    return nil, fmt.Errorf("runner: detect env: read: %w", err)
}
```
`%w` сохраняет sentinel. Test AC-4 использует `errors.Is(err, bufio.ErrTooLong)` для проверки — это canonical pattern (per `.claude/rules/test-error-patterns.md`).

### Memory cost analysis

Single-process ralph runs sequentially. Peak Scanner memory:
- Typical case (most JSONL lines <64 KB): peak 64 KB initial capacity.
- Large tool_result case (5 MB worst case observed): peak 5-8 MB (slice grows to fit).
- Pathological case (16 MB max line): peak 16 MB.

Compare: full JSONL file size может быть 100+ MB (multi-turn session) — но Scanner reads **line-by-line**, not whole file. Memory spike — только размер **самой большой текущей line**.

Acceptable for ralph (single process, sequential, no concurrent sessions reading same JSONL).

### Atomic commit

Story 32-4 = ОДИН commit. Включает:
- `runner/env_detect.go` (+const + scanner.Buffer call ~3 строк production change).
- `runner/env_detect_test.go` (+2 тестов ~50 строк).
- `gates/gates.go` (+ doc-comment ~5 строк).
- `cmd/ralph/distill.go` (+ doc-comment ~3 строки).
- `cmd/ralph/plan.go` (+ doc-comment ~3 строки).

Без всех doc-comment'ов AC-5 audit incomplete; without scanner.Buffer expansion — AC-1 не закрыт. Все 5 файлов in one commit.

**Reviewer обязан** перед PASS: clean-checkout build verification (per Epic 29+30 retro precedent).

## Testing Plan

### Unit tests (2 функции)

| Test name | File | Maps to AC |
|---|---|---|
| `TestDetectEnvIssues_LargeToolResultBlock` | `runner/env_detect_test.go` | AC-3 |
| `TestDetectEnvIssues_OversizedLine` | `runner/env_detect_test.go` | AC-4 |

### Naming convention

- `TestDetectEnvIssues_<Scenario>` — function-level (existing pattern в `env_detect_test.go`).

### Symmetric assertions

- AC-3 / AC-4: success path (5 MB OK) / fail path (16 MB+1 рожает graceful error). Симметричный сценарий boundary testing.
- AC-3 detection succeeds with specific Category — guard against false-positive «всё работает но ничего не нашлось».

### Regression / sanity gates

- `go test ./runner/... -run TestDetectEnvIssues -count=1` — все existing tests на `DetectEnvIssues` PASS без adapt'а:
  - `TestDetectEnvIssues_*` для small JSONL fixtures — buffer with initial 64 KB capacity ведёт себя identically для small lines.
  - File-open error path (line 126-128) НЕ затронут.
  - Malformed line skip (line 138-139) НЕ затронут.
  - Pattern match logic (line 156-174) НЕ затронут.

### Adapt notice

Никаких existing test adapt'ов **не требуется**. Patch additive — добавляет capability (large lines), не меняет existing behavior (small lines).

### Production code claim verification (per Story D.5 + Epic 29+30 retro)

Reviewer обязан **открыть файлы** и независимо подтвердить:
1. `grep -n "MaxJSONLLineSize" runner/env_detect.go` → 1 const declaration + 1 body usage = ≥2 (3 если doc-comment self-references).
2. `grep -n "scanner.Buffer(" runner/env_detect.go` → 1 hit на line после `bufio.NewScanner` (~line 135-136 после patch).
3. `grep -n "scanner := bufio.NewScanner" runner/env_detect.go` → 1 hit на line ~134 (existing, не изменён).
4. `gates/gates.go`, `cmd/ralph/distill.go`, `cmd/ralph/plan.go` каждый содержит **по одному** `// Story 32-4 audit:` doc-comment'у. Production code этих файлов **НЕ изменён**.
5. `runner/env_detect_test.go` содержит 2 новых теста: `TestDetectEnvIssues_LargeToolResultBlock`, `TestDetectEnvIssues_OversizedLine`.
6. **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS до PASS verdict.

## Existing implementation status

**Status:** **NOT IMPLEMENTED** — Story 32-4 ещё не реализована в HEAD `feat/epic9-alt`. Verification:
- `runner/env_detect.go` НЕ содержит `MaxJSONLLineSize` (`grep -c "MaxJSONLLineSize" runner/env_detect.go` → **0**).
- `runner/env_detect.go:134-135` НЕ содержит `scanner.Buffer(...)` вызов (между `scanner := bufio.NewScanner(f)` и `for scanner.Scan()`).
- `gates/gates.go:37` НЕ содержит `// Story 32-4 audit:` doc-comment.
- `cmd/ralph/distill.go:65` НЕ содержит `// Story 32-4 audit:` doc-comment.
- `cmd/ralph/plan.go:572` НЕ содержит `// Story 32-4 audit:` doc-comment.

Story 32-4 — **HIGH** task Эпика 32, независимая (no prerequisites из Эпика 32). Параллельна с 32-2b, 32-3.

## References

- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Story 32-4] — canonical AC-1..AC-6.
- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Bug H-1] — root cause analysis (default 64 KB buffer overflow на JSONL >5 MB).
- [Source: docs/sprint-artifacts/32-3-learning-self-reference-filter.md] — pattern story-spec структуры.
- [Source: docs/sprint-artifacts/31-1-reset-flag-recovery-counter.md] — pattern Existing implementation status / Production code claim verification.
- [Source: runner/env_detect.go:121-182] — `DetectEnvIssues` declaration; line 134 точка patch'а.
- [Source: runner/env_detect.go:151-153] — existing `scanner.Err()` wrap (preserved).
- [Source: gates/gates.go:37-38] — stdin Scanner audit target.
- [Source: cmd/ralph/distill.go:65-66] — stdin Scanner audit target.
- [Source: cmd/ralph/plan.go:572-573] — stdin Scanner audit target.
- [Source: Go stdlib `bufio.Scanner.Buffer`] — `func (s *Scanner) Buffer(buf []byte, max int)`.
- [Source: Go stdlib `bufio.ErrTooLong`] — sentinel error возвращаемый `Scanner.Err()` при overflow.
- [Source: .claude/rules/test-error-patterns.md] — sentinel errors через `errors.Is`, platform-agnostic.
- [Source: .claude/rules/test-mocks-infra.md] — `t.TempDir()` для test fixtures.
- [Source: .claude/rules/code-quality-patterns.md#Magic string defaults] — exported constants pattern (`MaxJSONLLineSize`).
- [Source: memory/feedback_atomic_commits_per_story.md] — Atomic commit per story; clean-checkout build verification.

### Prerequisites

- Никаких prerequisite stories — Story 32-4 независима от 32-2b, 32-3 (Story 32-0 уже merged).

### Downstream impact

- **Эпик 29 ENV_SETUP recovery:** `DetectEnvIssues` теперь работает на длинных сессиях → больше successful env recovery → меньше fall-through на Эпик 31 EXHAUSTED diagnostic для env-issues которые detector мог бы поймать раньше.
- **Эпик 31 диагностика:** меньше workload на diagnostic chain — env recovery подхватывает раньше через improved detection.
- **Production observability:** AC-6 grep `bufio.Scanner: token too long → 0` даёт прямой positive signal что fix работает.

### Production code change actual (estimated)

| Файл | Изменения | Estimate |
|---|---|---|
| `runner/env_detect.go` | + MaxJSONLLineSize const (~10 строк с doc) + scanner.Buffer call (~2 строки с doc) | +12 |
| `runner/env_detect_test.go` | 2 новых теста (LargeBlock + OversizedLine) | +60 |
| `gates/gates.go` | + audit doc-comment (~5 строк) | +5 |
| `cmd/ralph/distill.go` | + audit doc-comment (~3 строки) | +3 |
| `cmd/ralph/plan.go` | + audit doc-comment (~3 строки) | +3 |

**Total estimate:** ~83 строки добавлено, **0 модифицировано** (только additions), **1 атомарный commit**.
