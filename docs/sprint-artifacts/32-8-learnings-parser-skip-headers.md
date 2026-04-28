# Story 32-8: LEARNINGS parser skip section headers

Status: Draft → Validation

## Story

Как ралф, парсящий LEARNINGS.md после distill rewrite (полная регенерация файла Эпиком 6), я хочу что markdown секционные заголовки (`## Tooling`, `## Errors`) skip'ались парсером и не превращались в pseudo-entries `(entry: : )` с пустыми Category/Topic. Сейчас 1 эпизод distill в production smoke-test 2026-04-27 generates 19 каскадных WARN'ов `WARNING: Entry saved with [needs-formatting] ... (entry: : )` — каждый markdown header в перезаписанном LEARNINGS.md превращается в bogus entry, который проваливает G1:format gate и triggers WARN.

## Контекст

### Триггер story (Bug M-3)

Production smoke-test 2026-04-27: distill rewrite перезаписал LEARNINGS.md с структурой:
```markdown
# LEARNINGS

## Tooling

- some content

## Errors

- some content
```

Когда runner re-parsed этот файл (через `ValidateNewLessons`), `parseEntries` создал **pseudo-entries** для каждого `## Tooling`/`## Errors`/etc — 19 markdown headers стали 19 invalid entries, каждая с empty Category/Topic. Все провалили G1:format gate (`headerRegex` mismatch) → WARN'ы `(entry: : )` × 19.

**Severity MEDIUM** (Epic v2.1):
- Только 1 эпизод distill в smoke-run trigger'нул каскад.
- Story 32-6 (needs-formatting dedup) сократит spam, но Story 32-8 фундаментально устраняет источник pseudo-entries.

### Существующий код (verified HEAD `feat/epic9-alt`)

#### `runner/knowledge_write.go:236 parseEntries` (точка fix'а)

```go
// parseEntries splits LEARNINGS.md content into parsed entries.
func parseEntries(content string) []parsedEntry {
    if strings.TrimSpace(content) == "" {
        return nil
    }

    lines := strings.Split(content, "\n")
    var entries []parsedEntry
    var current *parsedEntry

    for i, line := range lines {
        if strings.HasPrefix(line, "## ") {        // ← line 246: naive split
            if current != nil {
                current.endLine = i
                entries = append(entries, *current)
            }
            entry := parseHeader(line)              // ← line 251: parseHeader
            current = &parsedEntry{
                LessonEntry: entry,
                rawHeader:   line,
                startLine:   i,
            }
        } else if current != nil {
            // Accumulate content
            // ...
        }
    }
    // ...
}
```

**Источник bogus entries:** Line 246 `strings.HasPrefix(line, "## ")` — naive prefix-match. Для `## Tooling` это true, и `parseHeader(line)` возвращает empty `LessonEntry{Content: line}` (Category="", Topic="").

#### `runner/knowledge_write.go:277 parseHeader` (downstream effect)

```go
func parseHeader(line string) LessonEntry {
    matches := headerRegex.FindStringSubmatch(line)
    if matches == nil {
        return LessonEntry{Content: line}     // ← line 280: pseudo-entry
    }
    return LessonEntry{
        Category: matches[1],
        Topic:    matches[2],
        Citation: "[" + matches[3] + "]",
    }
}
```

`headerRegex` (line 49-50): `^##\s+(\w[\w-]*):\s+(.+?)\s+\[(.+)\]$`. Это требует `: topic [citation]` после категории. `## Tooling` НЕ матчит — fall-through на `return LessonEntry{Content: line}` (line 280). **Category и Topic остаются пустыми.**

#### `runner/knowledge_write.go:204` — точка генерации WARN'а `(entry: : )`

```go
fmt.Fprintf(os.Stderr, "WARNING: Entry saved with [needs-formatting] — will be fixed at distillation (entry: %s: %s)\n", entry.Category, entry.Topic)
```

При empty Category и Topic — `(entry: : )`. Story 32-8 устраняет **корневую причину** (pseudo-entry generation), не симптом (WARN format).

#### `runner/knowledge_write.go:294 validateEntry` (downstream gate)

```go
// G1: Format check — header must match pattern
if !headerRegex.MatchString(entry.rawHeader) {
    issues = append(issues, "G1:format")
}
```

G1 fail — это **существующая защита** против malformed lesson headers (например LLM пишет `## tooling: foo` без citation). После Story 32-8 fix'а, **markdown section headers** не достигают G1 (отфильтрованы на parseEntries уровне), но G1 **остаётся** для legitimate malformed lesson entries (LLM-генерируемые без proper format). Это два разных classes ошибок:
- Markdown section headers (`## Tooling`) — distill-tool-generated artifact, не lesson. Skip.
- Malformed lesson entries (`## tooling: foo` без citation) — LLM mistake, нужно tag `[needs-formatting]`. Preserve flow.

### Существующие инварианты (не ломать)

- `parsedEntry` struct (line 227-233) — НЕ меняется.
- `parseHeader` (line 277-287) — НЕ меняется (semantically separate from skip logic).
- `headerRegex` pattern — НЕ меняется (mirror в knowledge/read.go тоже).
- `validateEntry` G1 gate (line 294) — preserves поведение для malformed lesson entries.
- WARN format string (line 204) — preserves identical (Story 32-8 устраняет источник pseudo-entry, не format).

### Соединение с Story 32-3 (LEARNING self-reference filter)

Story 32-3 commit `2f9b9a3` использует `learningHeaderRegex` в `knowledge/read.go:42` (mirror `headerRegex`):
```go
var learningHeaderRegex = regexp.MustCompile(`^##\s+(\w[\w-]*):\s+(.+?)\s+\[(.+)\]$`)
```

`FilterSelfReferentialLearnings` (Story 32-3) парсит entries для category check. **Если Story 32-8 fix не применить**, Story 32-3 тоже видит pseudo-entries (но обрабатывает их корректно через path-prefix check на full header line — markdown headers не матчат `ralph/`/`runner/`/etc prefixes, поэтому проходят filter без false-positive).

**Symmetric extension опционально:** Story 32-8 может расширить `FilterSelfReferentialLearnings` skip'ом markdown section headers (consistent с parseEntries). Но это **не обязательно** для Story 32-8 closing AC — отдельная backlog story если возникнет потребность.

## Acceptance Criteria

### Структурные изменения (AC-1..AC-2)

**AC-1 (parseEntries skip markdown section headers):** В `runner/knowledge_write.go:236 parseEntries` функция получает skip-guard внутри `for i, line := range lines` loop'а. Между `if strings.HasPrefix(line, "## ")` (line 246) и `parseHeader(line)` (line 251) добавляется проверка:

```go
for i, line := range lines {
    if strings.HasPrefix(line, "## ") {
        // Story 32-8 (Bug M-3): skip markdown section headers that are not
        // lesson entries. A line is a section header (NOT a lesson entry) when:
        //   - It does NOT match headerRegex (no "category: topic [citation]" structure)
        //   - AND it matches sectionHeaderRegex (^#{1,3}\s+\w+\s*$ — header без `:`).
        // Distill output emits "## Tooling", "## Errors" etc. as section
        // headers; without skip они становятся pseudo-entries с empty
        // Category/Topic, проваливают G1:format и генерируют bogus WARN.
        if !headerRegex.MatchString(line) && sectionHeaderRegex.MatchString(line) {
            continue // skip section header, do NOT create pseudo-entry
        }

        if current != nil {
            current.endLine = i
            entries = append(entries, *current)
        }
        entry := parseHeader(line)
        current = &parsedEntry{
            LessonEntry: entry,
            rawHeader:   line,
            startLine:   i,
        }
    } else if current != nil {
        // ... unchanged content accumulation ...
    }
}
```

**Skip semantics:** Только когда **обе** проверки истинны — это markdown section header. Если line матчит `headerRegex` (full lesson entry) — обычный flow. Если line **не матчит** ни `headerRegex` ни `sectionHeaderRegex` (malformed lesson entry, например `## tooling: foo` без citation) — обычный flow (G1:format gate flag'нет позже).

**AC-1b (sectionHeaderRegex declaration):** Объявить regex рядом с `headerRegex` (line 49-50):
```go
// sectionHeaderRegex matches markdown section headers без `:` separator —
// pure section markers like "## Tooling", "### Errors", "# Title".
// Used by parseEntries to skip these and avoid generating pseudo-entries
// (Story 32-8 / Bug M-3). Distill output groups entries by category section,
// emitting these headers; skipping them prevents bogus WARN cascades.
//
// Pattern: 1-3 hash chars + whitespace + word characters + optional trailing
// whitespace. Lessons require `: topic [citation]` structure (headerRegex)
// — markdown section headers lack both `:` and citation brackets.
var sectionHeaderRegex = regexp.MustCompile(`^#{1,3}\s+\w[\w-]*\s*$`)
```

**Pattern rationale:**
- `^#{1,3}\s+` — 1-3 hash chars (covers H1/H2/H3) + whitespace.
- `\w[\w-]*` — word characters + hyphens (consistent с category char-class в `headerRegex`). НЕ matches multi-word с пробелами.
- `\s*$` — trailing whitespace allowed (file editing artifacts).

**Edge cases:**
- `## Tooling` → `\w[\w-]*` matches `Tooling`, no `:` → skip. ✓
- `## ralph-internal/X` → `\w[\w-]*` matches `ralph-internal`; `/X` после — НЕ matches `\s*$` → не skip. **Не treat as section header.** Это корректно — это **invalid lesson header** (LLM-generated path-style category), G1 gate flag'нет с G1:format.
- `## tooling: foo` → matches `headerRegex` → first condition (`!headerRegex.MatchString`) false → не skip. ✓
- `## Tooling and More` (multi-word) → `\w[\w-]*` matches только `Tooling`, остаток `and More` → не matches `\s*$` → не skip. **Treat as malformed header**, G1 flag. Conservative — лучше over-flag чем silent skip non-canonical text.

**AC-2 (skip empty / list-only-bullets):** `parseEntries` уже корректно обрабатывает empty lines (else branch line 257 `else if current != nil` — empty lines становятся content для текущего entry, но пустые без content append'нутся как nothing). List-only bullets без content — то же самое (пробелы trim'ятся в line 259 `strings.TrimSpace(line)`). **Никаких изменений для AC-2 не требуется** — текущий impl уже compliant.

**Подтверждение:** AC-2 в Epic spec упоминает «skips empty lines и list-only-bullets без content» — это **уже работает**. Story 32-8 spec фиксирует это как existing behavior (no production change), но добавляет тест для регрессионной защиты.

### Тесты (AC-3..AC-4)

**AC-3 (header skip):** `TestParseEntries_SkipsHeaders`:
```go
content := `## Tooling

## tooling: extract-insights misdispatched [review, foo.go:42]
body 1

## Errors

## errors: missing await [review, src/auth.ts:120]
body 2

### Subsection

## prisma: schema migration safety [review, prisma/schema.prisma:5]
body 3
`

entries := parseEntries(content)

// Assertions:
//   - len(entries) == 3 (только 3 lesson entries; 3 section headers skip'ed)
//   - entries[0].Category == "tooling", entries[0].Topic == "extract-insights misdispatched"
//   - entries[1].Category == "errors", entries[1].Topic == "missing await"
//   - entries[2].Category == "prisma", entries[2].Topic == "schema migration safety"
//   - entries[0].Content == "body 1"
//   - entries[1].Content == "body 2"
//   - entries[2].Content == "body 3"
//
// БЕЗ Story 32-8 fix'а: len(entries) == 6 (3 lesson + 3 pseudo-entry с empty Category/Topic).
// С fix'ом: len(entries) == 3, никаких pseudo-entries.
```

**AC-4 (multi-level header skip):** `TestParseEntries_HandlesMultipleHeaderLevels`:
```go
content := `# H1 Top Title

## H2 Section

### H3 Subsection

## tooling: extract-insights misdispatched [review, foo.go:42]
body
`

entries := parseEntries(content)

// Assertions:
//   - len(entries) == 1 (3 section headers + 1 lesson entry → 1 lesson)
//   - entries[0].Category == "tooling"
//
// Note: # H1 НЕ начинается с "## " (HasPrefix line 246 ложно для "# "),
// поэтому он попадает в content path (else if current != nil) — но т.к.
// он первый в файле, current == nil → строка просто игнорируется.
// "## H2 Section" и "### H3 Subsection" — попадают в HasPrefix true для "## "
// (для "###" префикс "## " тоже истинен — "###" startswith "## "), и оба
// проходят AC-1 skip guard (sectionHeaderRegex matches "## H2 Section"
// если `\w[\w-]*` matches "H2" а не "H2 Section"... wait — multi-word!)
//
// CORRECTION на основе AC-1 edge case: "## H2 Section" multi-word → sectionHeaderRegex НЕ matches
// → не skip → становится pseudo-entry с empty Category/Topic → G1 flag.
//
// Это означает Test AC-4 fixture должна быть скорректирована на single-word headers:
content = `# Title

## Tooling

### Subsection

## tooling: extract-insights misdispatched [review, foo.go:42]
body
`
// Now: "## Tooling" matches sectionHeaderRegex → skip.
//      "### Subsection" matches → skip.
//      "# Title" — НЕ начинается с "## " (HasPrefix false для "# "), вообще не входит в parser branch.
//      Только "## tooling: extract-insights ..." создаёт entry.
//
// Assertions:
//   - len(entries) == 1
//   - entries[0].Category == "tooling"
```

**Note для verifier:** Multi-word section headers (`## Tooling and More`) — edge case. Story 32-8 spec **намеренно консервативен**: только single-word section headers без `:` skip'аются. Multi-word headers продолжают треатить как malformed lesson entries (G1 flag). Это safer чем over-eager skip.

**AC-4b (skip preserves accumulation context):** `TestParseEntries_SkipDoesNotBreakContentAccumulation`:
```go
content := `## tooling: extract-insights misdispatched [review, foo.go:42]
body line 1
body line 2

## Subsection

body line 3 (after section header skip)

## errors: missing await [review, src/auth.ts:120]
body line 4
`

entries := parseEntries(content)

// Critical edge case: section header в середине entry content. parseEntries должна
// либо (A) treat section header as content separator (close current entry, skip header,
// resume на следующем lesson header), либо (B) silent skip (lines after section header
// до следующего lesson header lost).
//
// Текущий fix-Variant (preferred): (A) — close current на section header skip:
//   - При skip section header, also close current entry (current = nil).
//
// Assertions для Variant (A):
//   - len(entries) == 2
//   - entries[0].Category == "tooling", Content includes "body line 1\nbody line 2" (NOT "body line 3")
//   - entries[1].Category == "errors", Content == "body line 4"
//   - "body line 3 (after section header skip)" LOST (acceptable — semantic ambiguity:
//     content между section header и следующим lesson header не имеет очевидного owner'а).
```

**Decision (Variant A):** Skip section header **also closes current entry**. Reasoning: section header semantically отделяет groups of entries (canonical distill output structure); content между section header и next lesson header не имеет clear ownership. Fix:

```go
if !headerRegex.MatchString(line) && sectionHeaderRegex.MatchString(line) {
    // Story 32-8: close current entry (semantic group boundary).
    if current != nil {
        current.endLine = i
        entries = append(entries, *current)
        current = nil
    }
    continue
}
```

**Variant B (rejected):** Silent skip без close — content "body line 3" попал бы в `entries[0].Content`. Это создаёт неправильную semantic association — content расположен **после** другой group'ы. Variant A consistent с distill output structure.

### Production verification (AC-5)

**AC-5 (production verification):** Следующий smoke-test после деплоя 32-8:
1. `grep -c "(entry: : )" ralph-stderr.log` → **0** (главный критерий — Bug M-3 закрыт).
2. `grep -c "WARNING: Entry saved with \[needs-formatting\]" ralph-stderr.log` (post-distill эпизоды) — должен быть значительно ниже чем до Story 32-8 (markdown headers больше не trigger WARN).

## Tasks / Subtasks

- [ ] **T1 (read prior art):**
  - `runner/knowledge_write.go:49-55` — `headerRegex` + constants (для declaration AC-1b рядом).
  - `runner/knowledge_write.go:144-220` — `ValidateNewLessons` (контекст flow от parseEntries до WARN).
  - `runner/knowledge_write.go:227-275` — `parsedEntry` + `parseEntries` (точка AC-1 fix).
  - `runner/knowledge_write.go:277-287` — `parseHeader` (downstream — НЕ меняем).
  - `runner/knowledge_write.go:289-330` — `validateEntry` G1-G6 gates (preserve flow для malformed entries).
  - `knowledge/read.go:42` — Story 32-3 mirror `learningHeaderRegex` (consistency check).
  - `runner/knowledge_write_test.go` — existing tests (Story 32-6 dedup tests, Story 6 G1-G6 gates) — preserve.
  - `.claude/rules/test-assertions-base.md` — count assertions, symmetric pairs.

- [ ] **T2 (sectionHeaderRegex declaration):** Per AC-1b — объявить `var sectionHeaderRegex = regexp.MustCompile(...)` в `runner/knowledge_write.go` рядом с `headerRegex` (line 49-50). Doc-comment по AC-1b.

- [ ] **T3 (parseEntries skip guard):** Per AC-1 + Variant A AC-4b — внутри `for i, line := range lines` (line 245), сразу после `strings.HasPrefix(line, "## ")` ветка добавляется skip guard. На skip — close current entry (`current = nil`) + `continue`.

- [ ] **T4 (тесты — 3+ функции):**
  - `TestParseEntries_SkipsHeaders` (AC-3).
  - `TestParseEntries_HandlesMultipleHeaderLevels` (AC-4) — с corrected fixture (single-word headers).
  - `TestParseEntries_SkipDoesNotBreakContentAccumulation` (AC-4b) — Variant A close-on-skip.
  - `TestParseEntries_MalformedLessonHeaderPreservesG1Flag` (defensive) — `## tooling: foo` без citation → создаётся entry с empty Topic, потом G1 flag. **Не** skip'ается. Защищает от over-eager skip регрессии.

  Test file: `runner/knowledge_write_test.go` (existing).

- [ ] **T5 (toolchain green):**
  - `go build ./...` clean.
  - `go vet ./...` clean.
  - `gofmt -l runner/` empty.
  - `go test ./runner/... -run TestParseEntries -count=1` PASS — все existing tests на `parseEntries` (если есть в `coverage_internal_test.go:80, 93+`) PASS.
  - `go test ./runner/... -count=1` — все runner tests PASS, включая Story 32-6 dedup tests (которые могли использовать markdown headers в test fixtures — verify Adapt Notice).
  - `go test ./... -count=1` все 8+ пакетов.
  - **Финальный grep audit:**
    - `grep -c "sectionHeaderRegex" runner/knowledge_write.go` → **≥3** (declaration + body usage + test).
    - `grep -c "Story 32-8" runner/knowledge_write.go` → **≥2** (declaration doc + body comment).
    - `grep -c "headerRegex.MatchString" runner/knowledge_write.go` → **≥3** (parseEntries body + validateEntry G1 + existing usages).
  - **Clean-checkout build verification:** PASS до атомарного коммита.

## Dev Notes

### Variant A vs Variant B (close-on-skip vs silent-skip)

**AC-4b decision: Variant A (close current entry on section header skip).** Reasoning:
- Section headers разделяют **groups** of entries в canonical distill output structure (`## Tooling` секция содержит tooling entries; `## Errors` секция — errors).
- Content между section header и следующим lesson header не имеет clear semantic ownership — он не принадлежит **ни** предыдущей group entry, **ни** следующей.
- Variant B (silent skip без close) would attribute такой "orphan content" к **previous** lesson entry — это создаёт false semantic association (entry's content includes lines из next section).
- Cost Variant A: ~rare orphan content lines теряются. Acceptable (distill rarely emits orphan content per canonical structure).

### Multi-word section header edge case

`sectionHeaderRegex = ^#{1,3}\s+\w[\w-]*\s*$` — намеренно matches **только single-word** section headers (`## Tooling`, `### Errors`, `# Title`). Multi-word (`## Tooling and More`) НЕ matches → не skip → становится pseudo-entry с empty Category/Topic → G1:format gate flag.

**Reasoning (conservative bias):**
- Distill canonical output uses single-word categories per `runner/prompts/distill.md` instruction `Use ONLY these categories: testing, errors, config, cli, architecture, performance, security, misc.`.
- LLM-generated multi-word headers — **аномалия**, скорее legitimate malformed lesson entry чем legitimate section marker.
- Conservative skip pattern: лучше over-flag (false-positive G1 на multi-word) чем silent skip (lose legitimate lesson entries which случайно начинаются с multi-word category).
- If future evidence shows multi-word section headers — расширить regex как backlog story.

### Skip semantics — both regex matters

Не достаточно просто `!headerRegex.MatchString(line)` skip — это бы отфильтровало **malformed lesson entries** (например `## tooling: foo` без citation), которые должны достичь G1 gate для `[needs-formatting]` tagging.

**Условие skip = `!headerRegex.MatchString` AND `sectionHeaderRegex.MatchString`** — двухсторонняя проверка. Только когда line **не** lesson entry **И** matches "pure section header" pattern.

### Story 32-3 cross-reference (no changes required)

`knowledge/read.go:42 learningHeaderRegex` — mirror `headerRegex`. Story 32-3 `FilterSelfReferentialLearnings` использует path-prefix check на full header line **до** category extraction. Markdown headers (`## Tooling`) НЕ матчат path-prefixes (`ralph/`, `runner/`, etc) → проходят filter без false-positive.

**Story 32-8 НЕ требует изменений в Story 32-3 code** — filter уже robust к pseudo-entries. Symmetric extension (skip in `FilterSelfReferentialLearnings` тоже) — backlog.

### Атомарность коммита

Story 32-8 = ОДИН commit. Включает:
- `runner/knowledge_write.go` (+ sectionHeaderRegex declaration + parseEntries skip guard ~10 строк).
- `runner/knowledge_write_test.go` (+4 теста).

Без всех частей: AC-1 без AC-1b — undefined symbol → compile error.

**Reviewer обязан** перед PASS: clean-checkout build verification.

## Testing Plan

### Unit tests (4 функции)

| Test name | File | Maps to AC |
|---|---|---|
| `TestParseEntries_SkipsHeaders` | `runner/knowledge_write_test.go` | AC-3 |
| `TestParseEntries_HandlesMultipleHeaderLevels` | `runner/knowledge_write_test.go` | AC-4 |
| `TestParseEntries_SkipDoesNotBreakContentAccumulation` | `runner/knowledge_write_test.go` | AC-4b (Variant A) |
| `TestParseEntries_MalformedLessonHeaderPreservesG1Flag` | `runner/knowledge_write_test.go` | defensive — preserve G1 path |

### Naming convention

- `TestParseEntries_<Scenario>` — function-level (existing pattern в `runner/coverage_internal_test.go`).

### Symmetric assertions

- AC-3 / AC-4: single section header skip / multi-level (H1/H2/H3) skip — depth coverage.
- AC-3 / AC-4b: skip без content accumulation effect / skip with content boundary effect — sym coverage.
- AC-4b / defensive (T4 last test): legitimate skip / malformed-but-not-section-header preserved — boundary coverage.

### Regression / sanity gates

- `go test ./runner/... -run TestParseEntries -count=1` — existing tests (если есть в `coverage_internal_test.go:80, 93+`) PASS.
- `go test ./runner/... -run TestValidateNewLessons -count=1` — existing tests на `ValidateNewLessons` (Story 32-6 dedup, Story 6 G-gates) PASS. Adapt notice ниже.
- `go test ./... -count=1` — все 8+ пакетов.

### Adapt notice

**Existing test fixtures** в `runner/knowledge_write_test.go` могли использовать markdown section headers (`## Tooling` и т.п.) в LEARNINGS.md fixtures. После Story 32-8 такие headers **больше не создают pseudo-entries** → existing tests, которые counted entries (включая pseudo) → нужно adapt'нуть expected count.

**Verifier responsibility:**
- Прочитать existing `parseEntries` / `ValidateNewLessons` test fixtures на наличие `## Tooling`/`## Errors`/etc без `: topic [citation]` структуры.
- Если найдены — обновить assertion на entry count (минус skip'нутые section headers).

**Drafter spec не угадывает** конкретные tests — это T-task для verifier'а.

### Production code claim verification (per Story D.5 + Epic 29+30 retro)

Reviewer обязан **открыть файлы** и независимо подтвердить:
1. `grep -n "sectionHeaderRegex" runner/knowledge_write.go` → 1 declaration + 1 body usage в `parseEntries`.
2. `runner/knowledge_write.go:245-260` (parseEntries body) — содержит skip guard `if !headerRegex.MatchString(line) && sectionHeaderRegex.MatchString(line) { ... continue }`.
3. Skip path сбрасывает `current = nil` (Variant A close-on-skip).
4. `parseHeader` (line 277-287) — **НЕ меняется**.
5. `validateEntry` G1 gate (line 294) — **НЕ меняется** (preserves flow для malformed lesson entries).
6. **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS.

## Existing implementation status

**Status:** **NOT IMPLEMENTED** — Story 32-8 ещё не реализована в HEAD `feat/epic9-alt`. Verification:
- `runner/knowledge_write.go:236 parseEntries` — naive `strings.HasPrefix(line, "## ")` без skip guard.
- `grep -c "sectionHeaderRegex" runner/knowledge_write.go` → **0**.
- `grep -c "Story 32-8" runner/knowledge_write.go` → **0**.

Story 32-8 — **MEDIUM** task Эпика 32, независимая от 32-9 (но симбиотически дополняет 32-6: 32-6 dedup'ует remaining WARN'ы; 32-8 устраняет источник pseudo-entry WARN'ов на distill events).

## References

- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Story 32-8] — canonical AC-1..AC-5.
- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Bug M-3] — root cause (LEARNINGS.md rewrite triggers parser pseudo-entries).
- [Source: docs/sprint-artifacts/32-7-idempotent-findings-lifecycle.md] — pattern story-spec структуры.
- [Source: docs/sprint-artifacts/32-3-learning-self-reference-filter.md] — Story 32-3 cross-reference (no changes).
- [Source: docs/sprint-artifacts/32-6-dedup-needs-formatting-warns.md] — Story 32-6 (symbiotic — dedup remaining WARN'ы).
- [Source: runner/knowledge_write.go:49-50] — `headerRegex` (lesson entry pattern).
- [Source: runner/knowledge_write.go:236-275] — `parseEntries` declaration (точка AC-1 fix).
- [Source: runner/knowledge_write.go:277-287] — `parseHeader` (downstream — preserved).
- [Source: runner/knowledge_write.go:289-330] — `validateEntry` G1-G6 gates (preserved).
- [Source: runner/knowledge_write.go:204] — WARN format с `(entry: %s: %s)` placeholder.
- [Source: knowledge/read.go:42] — Story 32-3 `learningHeaderRegex` mirror.
- [Source: runner/prompts/distill.md] — canonical distill output structure (single-word categories).
- [Source: .claude/rules/test-assertions-base.md] — count assertions, sym pairs.
- [Source: .claude/rules/code-quality-patterns.md] — regex naming convention.
- [Source: memory/feedback_atomic_commits_per_story.md] — Atomic commit per story.

### Prerequisites

- Никаких prerequisite stories. Story 32-8 независима от 32-7/32-9.
- Story 32-3 уже merged (commit `2f9b9a3`) — `knowledge/read.go:42 learningHeaderRegex` существует, но НЕ затрагивается Story 32-8.
- Story 32-6 уже merged (commit `b9cedd0`) — dedup map устранит remaining WARN spam после Story 32-8 fix'а.

### Downstream impact

- **Story 32-6 (needs-formatting dedup):** symbiotic — Story 32-8 устраняет 19 pseudo-entry WARN'ов per distill event на корне (parser level); Story 32-6 dedup'ует **legitimate** malformed lesson WARN'ы. Combined: no false-positive pseudo-entry WARN'ы + dedup на real malformed entries.
- **Эпик 6 distill core:** distill output structure (sections by category) теперь корректно интерпретируется парсером — re-parse после rewrite не генерирует bogus entries.
- **Эпик 10 LEARNINGS lifecycle:** lifecycle stages (write → distill → re-parse → re-validate) работают consistent — semantic data preserved.

### Production code change actual (estimated)

| Файл | Изменения | Estimate |
|---|---|---|
| `runner/knowledge_write.go` | + sectionHeaderRegex declaration (~5 строк с doc) + parseEntries skip guard (~7 строк) | +12 |
| `runner/knowledge_write_test.go` | 4 новых теста (skip + multi-level + content-boundary + malformed-preserve) | +180 |

**Total estimate:** ~192 строки добавлено, **0 модифицировано** (только additions), **1 атомарный commit**. После Story 32-7 — вторая по простоте story Эпика 32.
