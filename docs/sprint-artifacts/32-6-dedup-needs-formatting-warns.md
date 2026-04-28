# Story 32-6: Дедупликация WARN'ов про needs-formatting

Status: Draft → Validation

## Story

Как разработчик ралфа, эксплуатирующий ралф на codeLearnPlatform, я хочу не видеть 193 повтора `WARNING: Entry saved with [needs-formatting]` за 2-часовой запуск — каждая уникальная entry должна логироваться **один раз** между событиями distill. Текущее поведение даёт ~1 WARN per 37 секунд (193 повтора в smoke-test 2026-04-27 на одной задаче), что засоряет stderr и маскирует реальные сигналы.

## Контекст

### Триггер story (Bug M-1)

Production smoke-test 2026-04-27: 193 повтора `WARNING: Entry saved with [needs-formatting] — will be fixed at distillation (entry: tooling: extract-insights misdispatched)` за 2 часа. Это **by-design** поведение Эпика 6: каждый раз когда ValidateNewLessons находит entry без правильного формата (G1-G6 quality gates), функция тег'ает entry с `[needs-formatting]` и пишет WARN на stderr. Проблема — на каждом execute-цикле та же entry re-validated и WARN re-emitted, давая каскад.

**Severity MEDIUM** (понижено с HIGH в Epic v2.1):
- Только log spam, нет функциональных последствий.
- Story 32-5 (auto-distill retry) уменьшает rate генерации needs-formatting entries (распространённая причина — distill не успевал компрессировать).
- Story 32-6 закрывает оставшийся spam через dedup.

### Существующий код (verified HEAD `feat/epic9-alt`)

`runner/knowledge_write.go:144-152` (внутри `ValidateNewLessons`):
```go
for i, entry := range newEntries {
    issues := validateEntry(entry, i, totalLines, budgetLimit)
    if len(issues) > 0 {
        tagEntryInContent(&lines, entry, issues)
        modified = true
        fmt.Fprintf(os.Stderr, "WARNING: Entry saved with [needs-formatting] — will be fixed at distillation (entry: %s: %s)\n", entry.Category, entry.Topic)
    }
}
```

**WARN pisется через `fmt.Fprintf(os.Stderr, ...)`** — НЕ через RunLogger (как и `Backups restored` до Story 32-5 — pattern в этом файле повторяется). Story 32-6 фокус именно на dedup, не на migration к structured log (отдельный концерн).

### `FileKnowledgeWriter` struct (точка размещения dedup state)

`runner/knowledge_write.go:57-66`:
```go
// FileKnowledgeWriter validates LEARNINGS.md entries written by Claude.
// Sequential architecture — no concurrent access (L2).
type FileKnowledgeWriter struct {
    projectRoot string
}

func NewFileKnowledgeWriter(projectRoot string) *FileKnowledgeWriter {
    return &FileKnowledgeWriter{projectRoot: projectRoot}
}
```

Doc-comment **уже фиксирует** sequential архитектуру (L2 inheritance из Story 6.x). Story 32-6 расширяет struct новыми полями.

### Construction / lifecycle

`runner/runner.go:3523`:
```go
Knowledge: &FileKnowledgeWriter{projectRoot: cfg.ProjectRoot},
```

**Один instance per Runner per run** — так что per-instance state ≈ per-process state.

### `KnowledgeWriter` interface (единая абстракция)

`runner/knowledge.go:14-17`:
```go
type KnowledgeWriter interface {
    WriteProgress(ctx context.Context, data ProgressData) error
    ValidateNewLessons(ctx context.Context, data LessonsData) error
}
```

Реализации: `FileKnowledgeWriter`, `NoOpKnowledgeWriter` (line 20-30), `trackingKnowledgeWriter` в test_helpers (line 341+).

### `parsedEntry` (точка hash key extraction)

`runner/knowledge_write.go:173-178`:
```go
type parsedEntry struct {
    LessonEntry
    rawHeader string
    startLine int
    endLine   int
}
```

`LessonEntry` (line 25-30) содержит `Category string`, `Topic string`, `Content string`, `Citation string`. Dedup key — `Category + ":" + Topic` (canonical entry identity).

### AutoDistill success — точка reset hook (Story 32-5 caller block)

После Story 32-5 (commit `3321296`) caller `runner/runner.go:1466-1490` имеет explicit ordering:
```go
if r.DistillFn != nil {
    log.Info("auto-distill triggered at run start (over budget)", ...)
    if distillErr := AutoDistill(ctx, r.Cfg, &DistillState{}); distillErr != nil {
        // ERROR/WARN log + RestoreDistillationBackups + log.Info "distill backups restored"
    }
    // Story 32-6 reset hook ВСТАВЛЯЕТСЯ ЗДЕСЬ — после AutoDistill success path.
}
```

**Точка reset hook:** после `if distillErr != nil { ... }` block, на success-path. Если distill prevailed — LEARNINGS.md перезаписан → старые entries исчезли → dedup map устарел → reset.

### Существующие инварианты (не ломать)

- `KnowledgeWriter` interface contract (`WriteProgress`, `ValidateNewLessons`) — НЕ меняем.
- `FileKnowledgeWriter` constructor `NewFileKnowledgeWriter(projectRoot)` сигнатура — НЕ меняем.
- `NoOpKnowledgeWriter` — НЕ затрагиваем (он не пишет WARN'ов, dedup нерелевантен).
- WARN message format `"WARNING: Entry saved with [needs-formatting] — will be fixed at distillation (entry: %s: %s)"` сохраняется идентично — change только rate.
- `validateEntry`/`tagEntryInContent` (existing helpers) — НЕ затрагиваем; dedup это decoration на caller-стороне.

## Acceptance Criteria

### Структурные изменения (AC-1..AC-4)

**AC-1 (FileKnowledgeWriter dedup state):** `runner/knowledge_write.go:FileKnowledgeWriter` struct расширяется:
```go
// FileKnowledgeWriter validates LEARNINGS.md entries written by Claude.
// Sequential architecture — no concurrent access (L2).
//
// Story 32-6: per-instance dedup state for [needs-formatting] WARN messages.
// Same (category, topic) key emits WARN only once between distill events;
// ResetDedup() is called by orchestrator after successful AutoDistill (which
// rewrites LEARNINGS.md, invalidating the dedup map).
type FileKnowledgeWriter struct {
    projectRoot string

    // dedupMu guards seenNeedsFormatting against concurrent ValidateNewLessons
    // calls. Defensive — current architecture is sequential (L2), but
    // KnowledgeWriter is a shared interface and future async use (e.g., parallel
    // worktree workers) would otherwise race.
    dedupMu sync.Mutex
    // seenNeedsFormatting maps "category:topic" → struct{} for entries already
    // emitted [needs-formatting] WARN since last ResetDedup. nil means dedup
    // disabled (legacy; constructor defaults to non-nil for normal usage).
    seenNeedsFormatting map[string]struct{}
}
```
`NewFileKnowledgeWriter` обновлён инициализировать map:
```go
func NewFileKnowledgeWriter(projectRoot string) *FileKnowledgeWriter {
    return &FileKnowledgeWriter{
        projectRoot:         projectRoot,
        seenNeedsFormatting: make(map[string]struct{}),
    }
}
```
Direct construction `&FileKnowledgeWriter{projectRoot: ...}` (как на `runner/runner.go:3523`) — обновлён добавить `seenNeedsFormatting: make(map[string]struct{})` либо мигрировать на конструктор. **Decision:** мигрировать на `NewFileKnowledgeWriter(cfg.ProjectRoot)` — это canonical pattern, существующий callsite ему уже соответствует семантически.

**AC-2 (ValidateNewLessons dedup guard):** `runner/knowledge_write.go:144-152` extended:
```go
for i, entry := range newEntries {
    issues := validateEntry(entry, i, totalLines, budgetLimit)
    if len(issues) > 0 {
        tagEntryInContent(&lines, entry, issues)
        modified = true

        // Story 32-6: dedup WARN by (category, topic) until next ResetDedup.
        key := entry.Category + ":" + entry.Topic
        f.dedupMu.Lock()
        _, alreadyWarned := f.seenNeedsFormatting[key]
        if !alreadyWarned {
            f.seenNeedsFormatting[key] = struct{}{}
        }
        f.dedupMu.Unlock()
        if !alreadyWarned {
            fmt.Fprintf(os.Stderr, "WARNING: Entry saved with [needs-formatting] — will be fixed at distillation (entry: %s: %s)\n", entry.Category, entry.Topic)
        }
    }
}
```

**Read-modify-write последовательность под Lock:** check + insert atomically. Lock release **до** `Fprintf` — stderr write не нуждается в защите от concurrent invocations (it's atomic per-line on POSIX/Windows для коротких сообщений), и keeping mutex during I/O увеличило бы contention.

**Nil-map guard:** если `seenNeedsFormatting == nil` (для defensive против hand-built `&FileKnowledgeWriter{...}` без конструктора) — пропустить dedup (`alreadyWarned = false`, no map access). См. AC-2b ниже.

**AC-2b (defensive nil-map handling):** Если `f.seenNeedsFormatting == nil` (test fixtures напрямую конструируют struct без `NewFileKnowledgeWriter`) — guard skip'ает dedup logic, WARN всегда emitted (legacy behavior). Это даёт backward compat для existing tests которые могут конструировать struct напрямую. Реализация:
```go
f.dedupMu.Lock()
alreadyWarned := false
if f.seenNeedsFormatting != nil {
    if _, ok := f.seenNeedsFormatting[key]; ok {
        alreadyWarned = true
    } else {
        f.seenNeedsFormatting[key] = struct{}{}
    }
}
f.dedupMu.Unlock()
```

**AC-3 (ResetDedup method):** На `FileKnowledgeWriter` объявлен публичный метод:
```go
// ResetDedup clears the [needs-formatting] WARN dedup map. Called by
// orchestrator (runner/runner.go) after successful AutoDistill rewrites
// LEARNINGS.md — old entries no longer exist, so dedup state is stale.
//
// Safe to call when dedup map is nil (no-op). Story 32-6.
func (f *FileKnowledgeWriter) ResetDedup() {
    f.dedupMu.Lock()
    defer f.dedupMu.Unlock()
    if f.seenNeedsFormatting == nil {
        return
    }
    // Allocate fresh map instead of clearing — Go runtime's map clear is
    // O(n) and we want predictable single-allocation reset.
    f.seenNeedsFormatting = make(map[string]struct{})
}
```

**Decision: публичный метод НЕ часть `KnowledgeWriter` interface.** Альтернатива (расширить interface) потребовала бы добавить `ResetDedup()` в `NoOpKnowledgeWriter` и `trackingKnowledgeWriter` (test mock) — это inflation interface для feature специфичной для FileKnowledgeWriter. Caller использует **type assertion**:
```go
if fkw, ok := r.Knowledge.(*FileKnowledgeWriter); ok {
    fkw.ResetDedup()
}
```
NoOp / mock implementations skip'аются — desired behavior (они не emit'ят WARN'ы, dedup нерелевантен).

**AC-3b (caller hook в runner/runner.go:1473):** В Story 32-5 caller block (после AutoDistill success path) добавляется:
```go
if r.DistillFn != nil {
    log.Info("auto-distill triggered at run start (over budget)", ...)
    if distillErr := AutoDistill(ctx, r.Cfg, &DistillState{}); distillErr != nil {
        // Story 32-5: ERROR/WARN log + restore + log.Info "distill backups restored"
    } else {
        // Story 32-6: reset dedup map after successful distill (LEARNINGS.md
        // rewritten — old WARN'd entries no longer exist, fresh start).
        if fkw, ok := r.Knowledge.(*FileKnowledgeWriter); ok {
            fkw.ResetDedup()
        }
    }
}
```

**Дополнительный reset hook (рассмотрено, отвергнуто):** Reset на каждом manual `runner distill` CLI вызове (`cmd/ralph/distill.go`). Отвергнуто — manual distill происходит между runs (не в течение одного run'а), а dedup state per-process: следующий run создаст fresh `FileKnowledgeWriter` через `NewFileKnowledgeWriter` с пустым map. **Дополнительный hook не нужен.**

**AC-4 (per-process state):** `seenNeedsFormatting` map — per-`FileKnowledgeWriter`-instance, который один на run (`runner/runner.go:3523`). Single-process ralph + sequential validation = no race в realistic deployment. **`sync.Mutex` defensive** — гарантирует safety если future async use case (например, parallel worktree workers per Эпик 4 backlog) появится. Cost negligible (mutex acquire ~10 ns, `ValidateNewLessons` runs O(seconds)).

### Тесты (AC-5..AC-7)

**AC-5 (dedup same entry — single WARN):** `TestValidateNewLessons_DedupsBySameKey`:
```go
// Setup:
//   tmp := t.TempDir()
//   learnings := `## tooling: extract-insights misdispatched [review, runner/runner.go:42]
// content body 1
// `
//   write learnings to tmp/LEARNINGS.md
//   writer := NewFileKnowledgeWriter(tmp)
//
// Action: вызвать ValidateNewLessons 5 раз с тем же LessonsData
// (Snapshot="" чтобы каждый раз все entries обрабатывались как new).
//
// Capture stderr через os.Pipe redirection (existing pattern в
// knowledge_write_test.go).
//
// Assertions:
//   - count of "WARNING: Entry saved with [needs-formatting]" в captured stderr == 1
//   - len(writer.seenNeedsFormatting) == 1
//   - writer.seenNeedsFormatting содержит ключ "tooling:extract-insights misdispatched"
```

**AC-6 (distinct entries — N WARN'ов):** `TestValidateNewLessons_DistinctEntriesEmitDistinctWarns`:
```go
// Setup: 5 distinct entries в LEARNINGS.md, каждая failing validation:
//   - tooling: extract-insights misdispatched
//   - errors: missing await
//   - prisma: schema migration safety
//   - jose: JWT verification edge cases
//   - testing: snapshot-vs-real DB
// Все 5 — без proper citation format → triggered validateEntry issues.
//
// Action: вызвать ValidateNewLessons 1 раз.
//
// Assertions:
//   - count of WARNING substring в stderr == 5 (one per unique entry)
//   - len(writer.seenNeedsFormatting) == 5
//
// Затем второй вызов с тем же data:
// Assertions after 2nd call:
//   - count of WARNING substring в stderr == 5 (same as before — no new WARN)
//   - len(writer.seenNeedsFormatting) == 5
```

**AC-7 (ResetDedup восстанавливает logging):** `TestValidateNewLessons_ResetDedupRestoresLogging`:
```go
// Setup: same as AC-5 (1 entry).
//
// Action sequence:
//   1. ValidateNewLessons → 1 WARN.
//   2. ValidateNewLessons (same data) → 0 new WARN (deduped).
//   3. writer.ResetDedup().
//   4. ValidateNewLessons (same data) → 1 new WARN.
//
// Assertions:
//   - total WARN count в stderr == 2 (1 from step 1, 1 from step 4)
//   - len(writer.seenNeedsFormatting) == 1 после step 4
```

**AC-7b (ResetDedup на nil map — no-op):** `TestFileKnowledgeWriter_ResetDedup_NilMap`:
```go
// Setup: writer := &FileKnowledgeWriter{projectRoot: tmp} // BYPASS constructor
// (nil seenNeedsFormatting)
//
// Action: writer.ResetDedup() // no panic
//
// Assertions:
//   - writer.seenNeedsFormatting == nil (unchanged)
//   - no panic
```

**AC-7c (concurrent dedup safety — defensive mutex):** `TestValidateNewLessons_ConcurrentSafe`:
```go
// Setup: writer := NewFileKnowledgeWriter(tmp), 1 entry-fail fixture.
//
// Action: spawn 50 goroutines all calling ValidateNewLessons simultaneously
// with same data; sync.WaitGroup на завершение.
//
// Assertions:
//   - WARN count в stderr ≤ 1 (under-counting acceptable due to mutex
//     ordering, но НЕ over-counting — иначе race confirmed)
//   - len(writer.seenNeedsFormatting) == 1
//   - go test -race не репортит race (run with `-race` flag).
```

**Note:** AC-7c — defensive guard, не functional requirement. Если `go test -race` flag fail'нет — significantне чем missing assertion на count. Тест отдельно для документирования thread-safety contract.

**AC-7d (caller hook integration — реальный distill flow):** `TestRunner_StartupDistill_Success_ResetsDedup`:
```go
// Setup: r := setup with FileKnowledgeWriter, mock-Claude AutoDistill returns
// success, LEARNINGS.md initially has 1 needs-formatting-prone entry.
//
// Action sequence:
//   1. ValidateNewLessons calls (via execute path or direct) → 1 WARN.
//   2. Ralph triggers AutoDistill (over-budget condition simulated).
//   3. AutoDistill mock returns success → caller block calls
//      r.Knowledge.(*FileKnowledgeWriter).ResetDedup().
//   4. ValidateNewLessons (same data) → 1 new WARN.
//
// Assertions:
//   - total WARN count == 2 (sym to AC-7 unit test, but через real caller path).
//   - reset hook actually invoked (через отслеживание len(writer.seenNeedsFormatting)
//     до 0 right after distill).
```

### Production verification (AC-8)

**AC-8 (production verification):** Следующий smoke-test после деплоя 32-6:
1. `grep -c "WARNING: Entry saved with \[needs-formatting\]" ralph-stderr.log` — **≤30 unique** WARN'ов за 2-часовой запуск (от 193 в smoke-test 2026-04-27 до ≤30; baseline учитывает 30 distinct entries × 1 reset event per distill ≈ 30 cap).
2. **Главный критерий:** на той же задаче (повторяющиеся `extract-insights` entries) WARN не дублируется в логе.

## Tasks / Subtasks

- [ ] **T1 (read prior art):**
  - `runner/knowledge_write.go:25-55` — `LessonEntry` struct + `needsFormattingTag` const.
  - `runner/knowledge_write.go:57-75` — `FileKnowledgeWriter` declaration + constructor.
  - `runner/knowledge_write.go:84-167` — `ValidateNewLessons` body (точка AC-2).
  - `runner/knowledge_write.go:144-152` — WARN emission loop (точная вставка dedup guard).
  - `runner/knowledge_write.go:173-178` — `parsedEntry` struct (понимание Category/Topic source).
  - `runner/knowledge.go:14-33` — `KnowledgeWriter` interface + NoOp impl.
  - `runner/runner.go:3523` — `&FileKnowledgeWriter{projectRoot: cfg.ProjectRoot}` direct construction (мигрировать на конструктор).
  - `runner/runner.go:1466-1490` — caller block после Story 32-5 (точка AC-3b reset hook).
  - `runner/test_helpers_test.go:341-360` — `trackingKnowledgeWriter` (test mock; НЕ затрагиваем — он не emit'ит WARN'ы).
  - `.claude/rules/test-mocks-infra.md` — mock test patterns; `os.Pipe` для stderr capture.
  - `.claude/rules/test-error-patterns.md` — concurrent test patterns (`-race`).

- [ ] **T2 (FileKnowledgeWriter struct + constructor):** Per AC-1:
  - Добавить `dedupMu sync.Mutex` и `seenNeedsFormatting map[string]struct{}` поля в struct.
  - Обновить `NewFileKnowledgeWriter` инициализировать map.
  - Импорт `sync` если ещё нет (verifier перепроверит).
  - Doc-comment расширить ссылкой на Story 32-6 + L2 sequential context.

- [ ] **T3 (мигрировать direct construction):** `runner/runner.go:3523` — заменить `&FileKnowledgeWriter{projectRoot: cfg.ProjectRoot}` на `NewFileKnowledgeWriter(cfg.ProjectRoot)`. **Verify** grep `FileKnowledgeWriter{` в production code — все callsite'ы должны быть либо через конструктор, либо явно set'ить map поле. Test files — допустимо direct construction с nil map (AC-2b nil-safe).

- [ ] **T4 (ValidateNewLessons dedup guard):** Per AC-2 + AC-2b — extend WARN emission на line 150 dedup-check (read под mutex, write под mutex, Fprintf вне mutex). Nil-map graceful skip.

- [ ] **T5 (ResetDedup method):** Per AC-3 — public method на `*FileKnowledgeWriter`. Doc-comment объясняет contract + nil-safety.

- [ ] **T6 (caller reset hook):** Per AC-3b — в `runner/runner.go:1473` Story 32-5 caller block, на success-path добавить type assert + ResetDedup call.

- [ ] **T7 (тесты — 5 функций):**
  - `TestValidateNewLessons_DedupsBySameKey` (AC-5).
  - `TestValidateNewLessons_DistinctEntriesEmitDistinctWarns` (AC-6).
  - `TestValidateNewLessons_ResetDedupRestoresLogging` (AC-7).
  - `TestFileKnowledgeWriter_ResetDedup_NilMap` (AC-7b).
  - `TestValidateNewLessons_ConcurrentSafe` (AC-7c) — `-race` test.
  - `TestRunner_StartupDistill_Success_ResetsDedup` (AC-7d) — integration в `runner/runner_test.go`.

  Test files:
  - `runner/knowledge_write_test.go` (existing) — добавить 5 unit tests на dedup helpers.
  - `runner/runner_test.go` (existing) — добавить 1 integration test на caller hook.

- [ ] **T8 (toolchain green):**
  - `go build ./...` clean.
  - `go vet ./...` clean.
  - `gofmt -l runner/` empty.
  - `go test ./runner/... -count=1` PASS — все existing tests на `ValidateNewLessons` (которые не должны сломаться — WARN format identical).
  - `go test ./runner/... -count=1 -race` PASS (AC-7c verifies thread-safety).
  - **Финальный grep audit:**
    - `grep -c "seenNeedsFormatting" runner/knowledge_write.go runner/knowledge_write_test.go` → **≥6** (struct field + 2 body usages + ResetDedup body + test access).
    - `grep -c "ResetDedup" runner/knowledge_write.go runner/runner.go` → **≥3** (declaration + caller invoke + test).
    - `grep -c "dedupMu" runner/knowledge_write.go` → **≥3** (declaration + 2 Lock/Unlock pairs).
    - `grep -c "FileKnowledgeWriter{projectRoot:" runner/` → **0** (все мигрированы на NewFileKnowledgeWriter; test files допускают direct construction).
  - **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS.

## Dev Notes

### Hash key choice — `category:topic`, не SHA256

Brief team-lead'а упоминает SHA256 hash, но это overkill:
1. **`Category + ":" + Topic`** — уже canonical entry identity (per `LessonEntry` struct semantics). Two entries с одинаковыми category/topic — это same logical entry (даже если body отличается).
2. SHA256 over full content — ловит **разные** body'и одной темы как distinct entries → каскад WARN'ов на каждом edit'е body'а той же entry. Не desired.
3. Простой string key — readable в debug (`writer.seenNeedsFormatting` map'е dump показывает `tooling:extract-insights misdispatched`, не gibberish hash).
4. Collision risk — 0 (string equality, не hash collision).
5. Memory: ~50 bytes per key × ~200 entries = 10 KB. Negligible.

### Per-instance state, not package-level

Альтернатива (rejected): `var seenNeedsFormatting = sync.Map{}` на package level. Преимущества: simpler. Недостатки:
1. Test isolation: 2 теста в одном run share state → flake risk если порядок выполнения меняется. Per-instance сбрасывается с каждым `t.TempDir()` (новый writer per test).
2. Future multi-runner scenarios (например, parallel worktree per Эпик 4 backlog): shared state ломает identity.
3. Reset semantics requires global hook (не имеем chosen-runner context'а).

Per-instance + ResetDedup() на caller-стороне — clear lifecycle.

### sync.Mutex over sync.RWMutex

Read-modify-write последовательность (`if !ok { add }`) требует exclusive lock — RWMutex не помогает. `sync.Mutex` simpler, контракт ясен. Lock contention низкое (validation runs ~seconds, mutex hold ~microseconds).

### ResetDedup НЕ часть KnowledgeWriter interface

Альтернатива (rejected): расширить `KnowledgeWriter` interface методом `ResetDedup()` для type-uniform invocation. Stricter, но:
1. Interface inflation для feature специфичной для одной impl. NoOp/tracking mock'ам нужно empty body — boilerplate.
2. Type-assert на caller-стороне (`if fkw, ok := r.Knowledge.(*FileKnowledgeWriter); ok { fkw.ResetDedup() }`) — defensive: NoOp/mock skip'аются автоматически (они не emit'ят WARN'ов, dedup нерелевантен).
3. Single callsite (`runner/runner.go:1473` Story 32-5 block) — type assert один раз, простой.

### Caller-side reset hook — почему ТОЛЬКО на success

`AutoDistill` success → LEARNINGS.md rewritten → existing entries удалены или topology-merged → dedup map устарел → reset.

`AutoDistill` failure → LEARNINGS.md restored to original (Story 32-5 caller-side restore) → entries identical to pre-distill state → dedup map актуален → НЕ reset (preserve dedup).

Это exactly параллелит Story 32-5 success/fail dichotomy в caller block.

### Migration `FileKnowledgeWriter{...}` direct construction → NewFileKnowledgeWriter

Production: `runner/runner.go:3523` — единственное место direct construction. Migration trivial — 1 строка.

Test files: возможны direct constructions для legacy reasons. **Decision:** AC-2b nil-safe guard покрывает их без принудительной миграции. Test files можно мигрировать opportunistically в будущих stories.

### Атомарность коммита

Story 32-6 = ОДИН commit. Включает:
- `runner/knowledge_write.go` (+ struct fields + constructor + ValidateNewLessons guard + ResetDedup method).
- `runner/knowledge_write_test.go` (+5 unit тестов).
- `runner/runner.go` (1 callsite update :3523 + reset hook на :1473 Story 32-5 block).
- `runner/runner_test.go` (+1 integration test).

Без всех частей: AC-3b reset hook без AC-1 struct fields → compile error на `fkw.ResetDedup()`.

**Reviewer обязан** перед PASS: clean-checkout build verification + `go test -race ./runner/...` PASS (AC-7c защищает thread-safety).

## Testing Plan

### Unit tests (5 функций — 4 dedup + 1 nil-map)

| Test name | File | Maps to AC |
|---|---|---|
| `TestValidateNewLessons_DedupsBySameKey` | `runner/knowledge_write_test.go` | AC-5 |
| `TestValidateNewLessons_DistinctEntriesEmitDistinctWarns` | `runner/knowledge_write_test.go` | AC-6 |
| `TestValidateNewLessons_ResetDedupRestoresLogging` | `runner/knowledge_write_test.go` | AC-7 |
| `TestFileKnowledgeWriter_ResetDedup_NilMap` | `runner/knowledge_write_test.go` | AC-7b |
| `TestValidateNewLessons_ConcurrentSafe` | `runner/knowledge_write_test.go` | AC-7c |

### Integration test (1)

| Test name | File | Maps to AC |
|---|---|---|
| `TestRunner_StartupDistill_Success_ResetsDedup` | `runner/runner_test.go` | AC-7d |

### Naming convention

- `TestValidateNewLessons_<Scenario>` — Method=ValidateNewLessons (existing pattern).
- `TestFileKnowledgeWriter_<Method>_<Scenario>` — Type=FileKnowledgeWriter, Method=ResetDedup.
- `TestRunner_StartupDistill_<Scenario>` — runner integration tests pattern.

### Symmetric assertions

- AC-5 / AC-6: same key dedup'ится / distinct keys НЕ dedup'ятся (positive vs negative path).
- AC-5 / AC-7: dedup persists / ResetDedup восстанавливает logging (state machine: add → reset → add again).
- AC-2b / AC-7b: nil map в ValidateNewLessons graceful (skip dedup, emit WARN) / nil map в ResetDedup graceful (no panic).
- AC-7c: concurrent invocations safe (race-free).

### Regression / sanity gates

- `go test ./runner/... -run TestValidateNewLessons -count=1` — все existing tests на `ValidateNewLessons` (validation gates, [needs-formatting] tagging, snapshot-diff) PASS. WARN message format identical → existing assertions сохраняются.
- `go test ./runner/... -run TestRunner -count=1 -race` — runner tests PASS включая race detector.
- `go test ./... -count=1` — все 8+ пакетов PASS.

### Adapt notice

**Existing test fixtures** в `runner/knowledge_write_test.go` могут direct-construct'ить `&FileKnowledgeWriter{projectRoot: ...}` без map init — AC-2b nil-safe guard покрывает (WARN всегда emitted, dedup skip'ается). Никаких adapt'ов не требуется.

**`trackingKnowledgeWriter`** в `runner/test_helpers_test.go:341` — это test mock, **не** реальная FileKnowledgeWriter impl. Он не emit'ит needs-formatting WARN'ов, поэтому Story 32-6 его не затрагивает. Type assert в caller hook (AC-3b) skip'нёт его graceful'но.

### Production code claim verification (per Story D.5 + Epic 29+30 retro)

Reviewer обязан **открыть файлы** и независимо подтвердить:
1. `grep -n "seenNeedsFormatting" runner/knowledge_write.go` → 1 struct field + body usages в ValidateNewLessons + ResetDedup body.
2. `grep -n "dedupMu" runner/knowledge_write.go` → 1 declaration + Lock/Unlock pairs (≥2).
3. `grep -n "ResetDedup" runner/knowledge_write.go runner/runner.go` → 1 declaration в knowledge_write.go + 1 callsite в runner.go.
4. `grep -n "FileKnowledgeWriter{projectRoot:" runner/runner.go` → **0** (мигрирован на конструктор).
5. `grep -n "NewFileKnowledgeWriter" runner/runner.go` → **1** (line 3523).
6. AC-3b caller hook на `runner/runner.go:1473` Story 32-5 block содержит `if fkw, ok := r.Knowledge.(*FileKnowledgeWriter); ok { fkw.ResetDedup() }`.
7. `go test -race ./runner/...` PASS (AC-7c thread-safety).
8. **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS.

## Existing implementation status

**Status:** **NOT IMPLEMENTED** — Story 32-6 ещё не реализована в HEAD `feat/epic9-alt`. Verification:
- `runner/knowledge_write.go:FileKnowledgeWriter` struct содержит **только** `projectRoot` поле (line 60); `seenNeedsFormatting` / `dedupMu` отсутствуют.
- `grep -c "ResetDedup\|seenNeedsFormatting\|dedupMu" runner/` → **0**.
- `runner/knowledge_write.go:150` WARN emit'ится unconditionally (без dedup guard).
- `runner/runner.go:3523` использует direct struct literal `&FileKnowledgeWriter{projectRoot: cfg.ProjectRoot}` (не конструктор).
- Story 32-5 caller block (`runner/runner.go:1466-1490`, post commit `3321296`) **не содержит** reset hook.

Story 32-6 — **MEDIUM** task Эпика 32, независимая от 32-7/8/9 (но симбиотически дополняет 32-5: 32-5 reduces rate generation, 32-6 dedup'ует оставшиеся).

## References

- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Story 32-6] — canonical AC-1..AC-8.
- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Bug M-1] — root cause (193 повтора WARN за 2-часовой запуск).
- [Source: docs/sprint-artifacts/32-5-auto-distill-retry.md] — Story 32-5 caller block (точка AC-3b reset hook).
- [Source: docs/sprint-artifacts/32-3-learning-self-reference-filter.md] — pattern story-spec структуры.
- [Source: runner/knowledge_write.go:25-30] — `LessonEntry` struct (Category/Topic source).
- [Source: runner/knowledge_write.go:57-66] — `FileKnowledgeWriter` declaration + constructor.
- [Source: runner/knowledge_write.go:144-152] — WARN emission точка (AC-2 вставка).
- [Source: runner/knowledge.go:14-17] — `KnowledgeWriter` interface (decision НЕ расширять).
- [Source: runner/runner.go:1466-1490] — Story 32-5 caller block (AC-3b hook).
- [Source: runner/runner.go:3523] — direct construction (AC-3 migration).
- [Source: .claude/rules/test-mocks-infra.md] — `os.Pipe` для stderr capture.
- [Source: .claude/rules/test-error-patterns.md] — concurrent test patterns (`-race` flag).
- [Source: .claude/rules/code-quality-patterns.md] — sync.Mutex defensive convention.
- [Source: memory/feedback_atomic_commits_per_story.md] — Atomic commit per story.

### Prerequisites

- **Story 32-5 уже merged** (commit `3321296`) — caller block в `runner/runner.go:1466-1490` существует. AC-3b reset hook добавляется в существующий else-branch (success path).

### Downstream impact

- **Story 32-5 (auto-distill retry):** symbiotic — 32-5 уменьшает rate generation needs-formatting entries, 32-6 dedup'ует оставшиеся; combined effect 193 WARN → ≤30.
- **Story 32-8 (parser skip headers):** independent — orthogonal LEARNINGS lifecycle concerns.
- **Эпик 6 distill core:** distill rewrite triggers ResetDedup → dedup state aligned с file state. Existing distill semantics не меняются.
- **Production observability:** ≤30 unique WARN'ов = signal/noise ratio восстанавливается; реальные diagnostic signals больше не маскируются 193-кратным spam'ом.

### Production code change actual (estimated)

| Файл | Изменения | Estimate |
|---|---|---|
| `runner/knowledge_write.go` | + struct fields (sync.Mutex + map) + constructor update + ValidateNewLessons dedup guard (~10 строк inline) + ResetDedup method (~10 строк) | +35 / -2 |
| `runner/knowledge_write_test.go` | 5 новых тестов (dedup, distinct, reset, nil-map, concurrent) | +200 |
| `runner/runner.go` | direct construction → constructor (line 3523, 1 строка) + reset hook в caller block (line 1473, ~5 строк) | +6 / -1 |
| `runner/runner_test.go` | 1 integration test | +60 |

**Total estimate:** ~300 строк добавлено, ~3 модифицировано, **1 атомарный commit**.
