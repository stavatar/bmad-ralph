# Story 22.6: ParseBlocker + BLOCKER Protocol

Status: done

## Story

As a ralph operator,
I want Claude to signal impossible tasks via BLOCKER marker,
So that fundamentally blocked tasks escalate immediately to epic regeneration (M-3) instead of wasting retries.

## Acceptance Criteria

**AC-1:** Given session output contains `[BLOCKER: missing API endpoint]`, when `ParseBlocker(rawOutput)` parses the output, then it returns "missing API endpoint".

**AC-2:** Regex: `(?i)\[BLOCKER:\s*([^\]]+)\]` (case-insensitive, first match). Without marker -> returns "". Multiple markers -> first one.

**AC-3:** Given BLOCKER detected in execute loop, when ParseBlocker returns non-empty string, then `taskEsc.BlockerReason` is set and `handleEpicRegen` is called (Step 3 fast path, M-3). Steps 1-2 are skipped.

**AC-4:** BLOCKER Protocol is added to execute.md after "## Commit Rules": instructions for when to use, format, when NOT to use.

**AC-5:** Tests: with marker, without marker, multiple markers, nested brackets, case variations. Test prompt: substring "BLOCKER" in assembled execute prompt.

## Tasks / Subtasks

- [ ] Task 1: Implement `ParseBlocker(rawOutput string) string` (AC: #1, #2)
  - [ ] 1.1 Create new file `runner/escalation.go` with package-level `var blockerRE = regexp.MustCompile(...)` regex
  - [ ] 1.2 Implement `ParseBlocker`: FindStringSubmatch on blockerRE, return submatch[1] trimmed, or "" if no match
  - [ ] 1.3 Use `[^\]]+` instead of `.+?` for correct handling of nested brackets
- [ ] Task 2: Add BLOCKER Protocol to execute.md (AC: #4)
  - [ ] 2.1 Add new section after "## Commit Rules" block (after line 68, before "## SCOPE BOUNDARY")
  - [ ] 2.2 Title: "## BLOCKER Signal"
  - [ ] 2.3 Content: when to use (task is fundamentally impossible due to missing prerequisites, broken dependencies, or architectural conflicts), format `[BLOCKER: reason description]`, when NOT to use (temporary difficulties, test failures, unfamiliar code — these should be worked through)
- [ ] Task 3: Wire BLOCKER detection into execute loop (AC: #3)
  - [ ] 3.1 In runner.go, after session completes and output is parsed (~line 1207), call `ParseBlocker(raw)` BEFORE findings check
  - [ ] 3.2 If non-empty: set `taskEsc.BlockerReason = reason` (taskEsc struct from Story 22.7 — skip if not yet available; add TODO comment)
  - [ ] 3.3 Log: "blocker detected" with reason
  - [ ] 3.4 NOTE: Full integration (calling handleEpicRegen) depends on Story 22.7 (escalationAction type) and Epic 24 (handleEpicRegen). For now, just parse and log.
- [ ] Task 4: Write tests (AC: #5)
  - [ ] 4.1 `TestParseBlocker_ValidMarker`: `[BLOCKER: missing API endpoint]` -> "missing API endpoint"
  - [ ] 4.2 `TestParseBlocker_NoMarker`: regular output -> ""
  - [ ] 4.3 `TestParseBlocker_MultipleMarkers`: two markers -> returns first
  - [ ] 4.4 `TestParseBlocker_CaseInsensitive`: `[blocker: reason]`, `[Blocker: reason]` -> match
  - [ ] 4.5 `TestParseBlocker_NestedBrackets`: `[BLOCKER: needs [auth] module]` -> "needs [auth] module" (greedy until `]`)
  - [ ] 4.6 `TestParseBlocker_WhitespaceTrimming`: `[BLOCKER:   extra spaces  ]` -> trimmed result
  - [ ] 4.7 `TestParseBlocker_Cyrillic`: `[BLOCKER: отсутствует API]` -> works with non-ASCII
  - [ ] 4.8 Test prompt: assembled execute prompt contains "BLOCKER" substring (prompt_test.go)
  - [ ] 4.9 Table-driven: all ParseBlocker scenarios in one table

## Dev Notes

### Architecture & Design Context

**ParseBlocker is a pure function** — no side effects, no dependencies. Takes raw string output from Claude session, returns extracted reason or empty string. Perfect for exhaustive unit testing.

**New file: runner/escalation.go** — This is the first function in what will become the escalation module. Future stories (22.7, 23.x, 24.x) will add more functions here. Starting the file now establishes the pattern.

**BLOCKER detection order (F1.3-D3):** ParseBlocker must be checked BEFORE findings evaluation in the execute loop. If Claude signals BLOCKER, we skip normal retry/review and escalate immediately. This prevents wasting 3+ execute attempts on impossible tasks.

**M-3 fast path:** BLOCKER -> directly to Step 3 (epic regen), bypassing Steps 1 (error injection) and 2 (task rewrite). Rationale: if the task is fundamentally impossible, rewriting it won't help — the epic plan itself needs regeneration.

**Partial integration note:** Full M-3 integration requires Story 22.7 (TaskEscalation struct, escalationAction type) and Epic 24 (handleEpicRegen). In this story, implement ParseBlocker + prompt + detection with logging. Wire to escalation in later stories.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/escalation.go` | NEW file: ParseBlocker function + blockerRE regex | First file in escalation module |
| `runner/escalation_test.go` | NEW file: 9 test scenarios for ParseBlocker | Table-driven |
| `runner/prompts/execute.md` | Add BLOCKER Protocol section after Commit Rules (line 68) | Before SCOPE BOUNDARY |
| `runner/prompt_test.go` | Add BLOCKER substring assertion in execute prompt test | Extend existing test |
| `runner/runner.go` | Wire ParseBlocker call after session parse (~line 1207) | Log only for now |

### Project Structure Notes

- **Package-level regex:** `var blockerRE = regexp.MustCompile(...)` — never inline compile (project-context.md anti-pattern)
- **New file placement:** `runner/escalation.go` follows SRP — escalation concerns separated from main runner loop
- **Error wrapping not needed:** ParseBlocker returns string, not error
- **Prompt modification:** execute.md uses Go template syntax — BLOCKER section should be static (no conditional), always visible to Claude

### Critical Patterns

- **Regex `[^\]]+` not `.+?`:** The `[^\]]+` pattern correctly handles nested brackets like `[BLOCKER: needs [auth] module]` — it captures everything until the LAST `]` before end of match. Note: `[^\]]+` is greedy and matches everything except `]`, so `[BLOCKER: needs [auth] module]` will match "needs [auth" — need to verify regex behavior. Alternative: use `.+` (greedy) which matches to the last `]`.
- **Case-insensitive flag `(?i)`:** Covers `[BLOCKER:`, `[blocker:`, `[Blocker:]` etc.
- **First match only:** `FindStringSubmatch` returns first match by default
- **strings.TrimSpace on captured group:** Remove leading/trailing whitespace from reason

### Prompt Design Notes

The BLOCKER Protocol section in execute.md must be:
1. **Clear on WHEN to use:** Only for truly impossible tasks — missing prerequisites, broken dependencies, architectural impossibilities
2. **Clear on WHEN NOT to use:** Temporary failures, test difficulties, unfamiliar code, complex debugging — these should be worked through
3. **Format specification:** Exact format `[BLOCKER: reason description]` — machine-parseable
4. **Placed prominently:** After Commit Rules, before SCOPE BOUNDARY — Claude sees it during normal workflow

### References

- [Source: docs/epics-escalation-ladder.md#Story 22.6] — Full AC and technical notes
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#M-3] — BLOCKER fast path to Step 3
- [Source: runner/prompts/execute.md:59-68] — Commit Rules section (BLOCKER Protocol goes after)
- [Source: runner/runner.go:1207] — Session parse result (BLOCKER detection point)
- [Source: docs/project-context.md#String Constants] — regex as package-scope var pattern
- [Source: .claude/rules/code-quality-patterns.md] — doc comment accuracy, error wrapping

## Dev Agent Record

### Context Reference

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List

- `runner/escalation.go` — ParseBlocker function + blockerRE regex (NEW)
- `runner/escalation_test.go` — 10 test scenarios (NEW)
- `runner/prompts/execute.md` — BLOCKER Signal section
- `runner/prompt_test.go` — BLOCKER prompt assertions
- `runner/runner.go` — ParseBlocker wiring (log-only)

### Review Follow-ups (AI)

- [ ] [AI-Review][MEDIUM] M1: ParseBlocker checks only raw.Stdout, BLOCKER marker in stderr would be missed [runner/runner.go:1219]
- [ ] [AI-Review][MEDIUM] M2: BLOCKER prompt assertions only in WithFindings test, not WithoutFindings (symmetric gap) [runner/prompt_test.go]
