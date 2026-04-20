# Test Design: Escalation Ladder (Epics 22-25)

**Date:** 2026-03-17
**Scope:** 4 эпика, 24 stories, ~1410 test LOC
**Стек тестирования:** Go stdlib testing, table-driven, self-reexec mock, t.TempDir(), golden files

---

## Risk Assessment Matrix

| Risk ID | Категория | Описание | Вероятность | Влияние | Балл | Митигация | Story |
|---------|----------|----------|-------------|---------|------|-----------|-------|
| R-001 | TECH | `exec.CommandContext("sh", "-c")` не работает на Windows/WSL — verify_command может сломаться | Высокая | Высокое | 9 | Platform-agnostic assertions, t.Skip на WSL для shell tests | 22.5 |
| R-002 | TECH | `git status --porcelain` формат различается между версиями git (rename tracking, submodules) | Средняя | Высокое | 6 | Real git repo в t.TempDir(), тест разных статусов (M, ??, A, D) | 22.2 |
| R-003 | TECH | Regex ParseBlocker `[^\]]+` может не обработать Unicode/multiline в BLOCKER reason | Средняя | Среднее | 4 | Table-driven: кириллица, многострочные, вложенные скобки, edge cases | 22.6 |
| R-004 | DATA | Truncation verify output на boundary (ровно 2000, 2001, 1999 символов) может обрезать UTF-8 mid-rune | Средняя | Среднее | 4 | Тест boundary cases + UTF-8 multi-byte символы | 22.5 |
| R-005 | TECH | Race condition: progressFiles вызывается между git operations — dirty state может измениться | Низкая | Высокое | 3 | Тест с детерминированным git state в t.TempDir() | 22.3 |
| R-006 | BUS | handleStuck/handleSpinning routing logic: неверный путь эскалации = потеря задачи или бесконечный loop | Средняя | Критическое | 8 | Exhaustive table-driven тесты всех комбинаций (WasRewritten × retries × trigger) | 23.1, 23.4, 23.6 |
| R-007 | TECH | Self-reexec mock для Haiku/Sonnet sessions: разные модели = разные сценарии mock | Средняя | Среднее | 4 | Scenario-based JSON с model field в mock dispatch | 24.2, 24.4 |
| R-008 | DATA | sprint-tasks.md parsing при ReplaceTask: markdown formatting edge cases ([REWRITTEN] prefix, nested lists) | Средняя | Высокое | 6 | Fixture-based тесты с реальным sprint-tasks.md форматом | 23.3 |
| R-009 | TECH | BFS CascadeSkip: cycle в DAG (malformed input) = бесконечный loop | Низкая | Критическое | 5 | Visited set в BFS, тест с cyclic DAG → graceful return | 25.1 |
| R-010 | OPS | Exponential backoff в GenWave retry: real time.Sleep в тестах = медленные тесты | Высокая | Низкое | 3 | Injectable sleep function (как в runner), trackingSleep mock | 25.3 |
| R-011 | TECH | Tail replan ParseEpicPlan: regenerated plan может не парситься (malformed output от LLM) | Средняя | Высокое | 6 | Mock с валидным и невалидным output, verify error propagation | 25.4 |
| R-012 | DATA | TaskEscalation persistence: JSON marshal/unmarshal с zero values vs nil vs empty | Средняя | Среднее | 4 | Round-trip тесты: marshal → unmarshal → deep equal | 25.5 |
| R-013 | BUS | epicRegenCount max 1 per epic: off-by-one в counter check = лишний regen ($0.30+) | Средняя | Среднее | 4 | Explicit тесты: count=0 → regen, count=1 → skip, count=2 (shouldn't happen) | 24.5 |
| R-014 | TECH | Model fallback cascading: retry + fallback path может запустить дорогую операцию дважды | Низкая | Высокое | 3 | Call count assertions на mock session.Execute | 24.6 |

---

## Test Levels Strategy

Go CLI проект с преобладанием бизнес-логики в `runner/` и `plan/`. Рекомендуемое распределение:

| Уровень | Доля | Описание | Паттерны |
|---------|------|----------|----------|
| **Unit** | 70% (~990 LOC) | Изолированные функции: ParseBlocker, progressFiles, filesChanged, CascadeSkip, RunVerifyCommand, truncation, config validation | Table-driven, mock interfaces, t.TempDir() |
| **Integration** | 25% (~350 LOC) | Handler chains: handleStuck→handleRewrite→handleEpicRegen, execute loop с stuck detection, wave loop с cascade skip | Self-reexec mock Claude, real git repo, mock RunnerFn |
| **Smoke** | 5% (~70 LOC) | End-to-end: config load → escalation defaults applied, escalation type system compiles | Zero-value tests, constant value tests |

**Обоснование:** 70% unit потому что большинство новых функций — чистые (input→output): regex parsing, BFS traversal, file comparison, string truncation. Integration тесты нужны для handler routing (6 handlers × multiple paths) и loop integration points.

---

## Coverage Plan by Story

### Story 22.1: Escalation Config Fields + Defaults + Validation

**Priority:** P0
**Test Level:** Unit
**Risk Links:** —

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 22.1-UNIT-001 | Default constants values | Unit | P0 | Given DefaultMinProgressTurns / When check value / Then == 3 |
| 22.1-UNIT-002 | Default constants all 7 | Unit | P0 | Given all 7 defaults / When check / Then match spec values |
| 22.1-UNIT-003 | applyEscalationDefaults zero values | Unit | P0 | Given Config with zero escalation fields / When Load() / Then defaults applied |
| 22.1-UNIT-004 | applyEscalationDefaults preserves explicit | Unit | P0 | Given Config with explicit MinProgressTurns=5 / When Load() / Then value preserved |
| 22.1-UNIT-005 | Validate MinProgressTurns negative | Unit | P0 | Given MinProgressTurns=-1 / When Validate() / Then error |
| 22.1-UNIT-006 | Validate TailReplanMax zero | Unit | P1 | Given TailReplanMax=0 / When Validate() / Then error (>= 1 required) |
| 22.1-UNIT-007 | Validate EscalationBudgetUSD negative | Unit | P1 | Given EscalationBudgetUSD=-1 / When Validate() / Then error |
| 22.1-UNIT-008 | Validate all fields valid | Unit | P0 | Given all valid values / When Validate() / Then nil |
| 22.1-UNIT-009 | YAML roundtrip defaults.yaml | Unit | P1 | Given defaults.yaml loaded / When check escalation fields / Then all 6 present |
| 22.1-UNIT-010 | MinProgressTurns=0 overwritten | Unit | P1 | Given YAML MinProgressTurns=0 / When Load() / Then == DefaultMinProgressTurns |

**Mock Requirements:** Нет (config — leaf package)
**Data Requirements:** defaults.yaml fixture, temp YAML files через t.TempDir()

---

### Story 22.2: Progress Detection — progressFiles + filesChanged

**Priority:** P0
**Test Level:** Unit + Integration
**Risk Links:** R-002, R-005

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 22.2-UNIT-001 | progressFiles returns sorted dirty files | Unit | P0 | Given real git repo с 3 dirty files / When progressFiles() / Then sorted list of 3 paths |
| 22.2-UNIT-002 | progressFiles excludes ignored files | Unit | P0 | Given .gitignore + ignored file / When progressFiles() / Then ignored file absent |
| 22.2-UNIT-003 | progressFiles empty repo | Unit | P1 | Given clean repo / When progressFiles() / Then empty slice |
| 22.2-UNIT-004 | progressFiles untracked files included | Unit | P0 | Given new untracked file / When progressFiles() / Then file in result |
| 22.2-UNIT-005 | filesChanged identical slices | Unit | P0 | Given same slices / When filesChanged() / Then false |
| 22.2-UNIT-006 | filesChanged different content | Unit | P0 | Given different slices / When filesChanged() / Then true |
| 22.2-UNIT-007 | filesChanged nil vs empty | Unit | P1 | Given nil vs []string{} / When filesChanged() / Then false |
| 22.2-UNIT-008 | filesChanged different length | Unit | P0 | Given 2 vs 3 elements / When filesChanged() / Then true |
| 22.2-INT-009 | progressFiles real git modified+untracked | Integration | P0 | Given real git repo, modify file + create new / When progressFiles() / Then both paths returned |

**Mock Requirements:** Нет (real git repo в t.TempDir())
**Data Requirements:** Real git repo через `git init` + `git add` + `git commit` в t.TempDir(), helper `runGit(t, dir, args...)`

---

### Story 22.3: Stuck Detection Refactor

**Priority:** P0
**Test Level:** Integration
**Risk Links:** R-005, R-006

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 22.3-UNIT-001 | Dirty files changed → no stuck increment | Unit | P0 | Given prev=[a.go] current=[a.go, b.go] / When check / Then consecutiveNoCommit unchanged |
| 22.3-UNIT-002 | Dirty files unchanged → stuck increment | Unit | P0 | Given prev=current / When check / Then consecutiveNoCommit++ |
| 22.3-UNIT-003 | Empty prev to non-empty → progress | Unit | P1 | Given prev=nil current=[a.go] / When check / Then no stuck |
| 22.3-INT-004 | Execute loop stuck detection full path | Integration | P0 | Given mock session no-commit, files changed / When execute loop / Then no stuck trigger |
| 22.3-INT-005 | Execute loop stuck fires after threshold | Integration | P0 | Given mock session no-commit, files unchanged N times / When execute loop / Then stuck at threshold |

**Mock Requirements:** Mock session.Execute (self-reexec), mock progressFiles или real git
**Data Requirements:** t.TempDir() с sprint-tasks.md fixture

---

### Story 22.4: Skip Resume при Stuck + Crash Detection

**Priority:** P1
**Test Level:** Unit + Integration
**Risk Links:** R-006

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 22.4-UNIT-001 | Stuck → ResumeExtractFn NOT called | Unit | P0 | Given consecutiveNoCommit >= threshold / When retry / Then ResumeExtractFn call count == 0 |
| 22.4-UNIT-002 | Normal → ResumeExtractFn called | Unit | P0 | Given consecutiveNoCommit < threshold / When retry / Then ResumeExtractFn call count == 1 |
| 22.4-UNIT-003 | Low-effort session → attempts not incremented | Unit | P0 | Given TurnsUsed=2, MinProgressTurns=3 / When evaluate / Then executeAttempts unchanged |
| 22.4-UNIT-004 | Normal session → attempts incremented | Unit | P0 | Given TurnsUsed=5, MinProgressTurns=3 / When evaluate / Then executeAttempts++ |
| 22.4-INT-005 | Full path: stuck + crash combined | Integration | P1 | Given stuck + crash session / When loop / Then resume skipped AND attempt not counted |

**Mock Requirements:** Mock ResumeExtractFn (tracking closure), mock session с TurnsUsed control
**Data Requirements:** config.Config с MinProgressTurns field

---

### Story 22.5: RunVerifyCommand + Verify After Commit

**Priority:** P0
**Test Level:** Unit + Integration
**Risk Links:** R-001, R-004

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 22.5-UNIT-001 | RunVerifyCommand success output | Unit | P0 | Given mock command echoes "PASS" / When RunVerifyCommand() / Then output == "PASS" |
| 22.5-UNIT-002 | RunVerifyCommand truncation at limit | Unit | P0 | Given output 2500 chars / When RunVerifyCommand() / Then len <= 2000 + "[TRUNCATED]" suffix |
| 22.5-UNIT-003 | RunVerifyCommand exactly at limit | Unit | P1 | Given output exactly 2000 chars / When RunVerifyCommand() / Then no truncation |
| 22.5-UNIT-004 | RunVerifyCommand empty command → no-op | Unit | P0 | Given VerifyCommand="" / When RunVerifyCommand() / Then "", nil |
| 22.5-UNIT-005 | RunVerifyCommand command fails → output captured | Unit | P0 | Given command exits 1 with stderr / When RunVerifyCommand() / Then stderr in output |
| 22.5-UNIT-006 | Verify output stored in lastVerifyOutput | Unit | P0 | Given successful verify / When check r.lastVerifyOutput / Then matches |
| 22.5-INT-007 | Commit detected → verify runs | Integration | P1 | Given mock commit + verify_command / When execute loop / Then verify output available |
| 22.5-UNIT-008 | Truncation preserves newline + marker | Unit | P1 | Given long output / When truncated / Then ends with "\n[TRUNCATED]" |

**Mock Requirements:** Mock exec.Command (через t.Setenv + self-reexec или real shell script в t.TempDir())
**Data Requirements:** t.TempDir() для temp scripts

---

### Story 22.6: ParseBlocker + BLOCKER Protocol

**Priority:** P0
**Test Level:** Unit
**Risk Links:** R-003

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 22.6-UNIT-001 | ParseBlocker with valid marker | Unit | P0 | Given "[BLOCKER: missing API endpoint]" / When ParseBlocker() / Then "missing API endpoint" |
| 22.6-UNIT-002 | ParseBlocker no marker | Unit | P0 | Given "normal output" / When ParseBlocker() / Then "" |
| 22.6-UNIT-003 | ParseBlocker multiple markers → first | Unit | P0 | Given two [BLOCKER:...] / When ParseBlocker() / Then first reason |
| 22.6-UNIT-004 | ParseBlocker case insensitive | Unit | P1 | Given "[blocker: reason]" / When ParseBlocker() / Then "reason" |
| 22.6-UNIT-005 | ParseBlocker nested brackets | Unit | P1 | Given "[BLOCKER: missing [Config] struct]" — внешний `]` закрывает / When ParseBlocker() / Then "missing [Config" (regex `[^\]]+` stops at first `]`) |
| 22.6-UNIT-006 | ParseBlocker whitespace trimming | Unit | P1 | Given "[BLOCKER:  spaces  ]" / When ParseBlocker() / Then trimmed |
| 22.6-UNIT-007 | ParseBlocker Cyrillic reason | Unit | P2 | Given "[BLOCKER: отсутствует API]" / When ParseBlocker() / Then "отсутствует API" |
| 22.6-UNIT-008 | BLOCKER in execute prompt | Unit | P0 | Given assembled execute prompt / When check / Then contains "BLOCKER" substring |
| 22.6-INT-009 | BLOCKER detected → epic regen fast path | Integration | P0 | Given session output with BLOCKER / When execute loop / Then handleEpicRegen called |

**Mock Requirements:** Нет для ParseBlocker (pure function). Mock session для INT-009.
**Data Requirements:** execute.md prompt fixture

---

### Story 22.7: escalationAction Type + TaskEscalation Struct + Handler Signatures

**Priority:** P0 (foundation for all handlers)
**Test Level:** Unit (smoke)
**Risk Links:** —

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 22.7-UNIT-001 | escalationAction constants defined | Unit | P0 | Given escalationRetry..escalationSkip / When check values / Then distinct non-zero |
| 22.7-UNIT-002 | TaskEscalation zero value | Unit | P0 | Given TaskEscalation{} / When check fields / Then all zero/false/"" |
| 22.7-UNIT-003 | DiagnosticResult zero value | Unit | P1 | Given DiagnosticResult{} / When check / Then Action="" Reason="" |
| 22.7-UNIT-004 | Stub handlers return escalationRetry | Unit | P0 | Given Runner with stubs / When handleStuck() / Then escalationRetry, nil |
| 22.7-UNIT-005 | All stub handlers compile | Unit | P0 | Given Runner / When call all 5 handlers / Then no panic, all return (escalationRetry, nil) |

**Mock Requirements:** Нет (stub implementations)
**Data Requirements:** Нет

---

### Story 23.1: Error Injection — Step 1 + handleStuck

**Priority:** P0
**Test Level:** Unit + Integration
**Risk Links:** R-006

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 23.1-UNIT-001 | handleStuck retries < 2 → inject + retry | Unit | P0 | Given errorInjectionRetries=0 / When handleStuck() / Then appendSysPrompt contains "[KNOWN ERRORS", return escalationRetry |
| 23.1-UNIT-002 | handleStuck retries >= 2 → escalate Step 2 | Unit | P0 | Given errorInjectionRetries=2 / When handleStuck() / Then handleRewrite called |
| 23.1-UNIT-003 | handleStuck M-2: WasRewritten → epic regen | Unit | P0 | Given WasRewritten=true / When handleStuck() / Then handleEpicRegen called directly |
| 23.1-UNIT-004 | handleStuck resets consecutiveNoCommit | Unit | P1 | Given stuck / When handleStuck() returns retry / Then consecutiveNoCommit == 0 |
| 23.1-UNIT-005 | handleStuck empty VerifyCommand → generic feedback | Unit | P1 | Given VerifyCommand="" / When handleStuck() / Then retry without error injection |
| 23.1-UNIT-006 | Verify output in appendSysPrompt prefix | Unit | P0 | Given verify output "FAIL: test_x" / When injected / Then prompt contains "FAIL: test_x" |
| 23.1-INT-007 | Full stuck → inject → retry cycle | Integration | P1 | Given execute loop, mock stuck + verify / When cycle / Then 2 retries with injection, then Step 2 |

**Mock Requirements:** Mock RunVerifyCommand (injectable), mock handleRewrite/handleEpicRegen (call tracking)
**Data Requirements:** config.Config с VerifyCommand

---

### Story 23.2: Haiku Rewrite Prompt + RewriteTask Function

**Priority:** P1
**Test Level:** Unit + Integration
**Risk Links:** R-007

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 23.2-UNIT-001 | RewriteTask returns rewritten text | Unit | P0 | Given mock Claude returns "new task" / When RewriteTask() / Then "new task" |
| 23.2-UNIT-002 | RewriteTask backup created | Unit | P0 | Given task text / When RewriteTask() / Then .ralph/task-originals/{hash}.md exists |
| 23.2-UNIT-003 | RewriteTask prompt contains task + errors | Unit | P0 | Given task + verify output / When check prompt / Then contains both |
| 23.2-UNIT-004 | RewriteTask uses RewriteModel | Unit | P1 | Given cfg.RewriteModel="claude-haiku-4-5" / When session created / Then model matches |
| 23.2-UNIT-005 | RewriteTask session error → return error | Unit | P0 | Given mock Claude fails / When RewriteTask() / Then error returned |
| 23.2-UNIT-006 | RewriteTask strips whitespace | Unit | P1 | Given mock output " new task \n" / When RewriteTask() / Then "new task" |
| 23.2-UNIT-007 | Rewrite prompt template embedded | Unit | P1 | Given rewrite.md / When template parse / Then no error, contains placeholders |

**Mock Requirements:** Self-reexec mock Claude (scenario-based JSON), t.TempDir() для backup dir
**Data Requirements:** rewrite.md prompt template

---

### Story 23.3: ReplaceTask + Step 2 Integration

**Priority:** P1
**Test Level:** Unit
**Risk Links:** R-008

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 23.3-UNIT-001 | ReplaceTask success | Unit | P0 | Given file with "- [ ] old task" / When ReplaceTask(old, new) / Then file contains "- [ ] [REWRITTEN] new task" |
| 23.3-UNIT-002 | ReplaceTask not found → error | Unit | P0 | Given file without task / When ReplaceTask() / Then error "task not found" |
| 23.3-UNIT-003 | ReplaceTask first match only | Unit | P1 | Given duplicate tasks / When ReplaceTask() / Then only first replaced |
| 23.3-UNIT-004 | [REWRITTEN] prefix scannable | Unit | P0 | Given replaced file / When ScanTasks() / Then [REWRITTEN] task appears as open |
| 23.3-UNIT-005 | ReplaceTask preserves rest of file | Unit | P1 | Given file with 5 tasks / When replace 3rd / Then 1,2,4,5 unchanged |

**Mock Requirements:** Нет (file operations в t.TempDir())
**Data Requirements:** sprint-tasks.md fixture с `- [ ]` и `- [x]` задачами

---

### Story 23.4: handleRewrite + handleSpinning Implementation

**Priority:** P1
**Test Level:** Unit
**Risk Links:** R-006

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 23.4-UNIT-001 | handleRewrite success → escalationRewrite | Unit | P0 | Given mock RewriteTask OK / When handleRewrite() / Then WasRewritten=true, return escalationRewrite |
| 23.4-UNIT-002 | handleRewrite RewriteTask fails → epic regen | Unit | P0 | Given mock RewriteTask error / When handleRewrite() / Then handleEpicRegen called |
| 23.4-UNIT-003 | handleRewrite ReplaceTask fails → epic regen | Unit | P0 | Given mock ReplaceTask error / When handleRewrite() / Then handleEpicRegen called |
| 23.4-UNIT-004 | handleSpinning not rewritten → rewrite | Unit | P0 | Given WasRewritten=false / When handleSpinning() / Then handleRewrite called |
| 23.4-UNIT-005 | handleSpinning already rewritten → epic regen | Unit | P0 | Given WasRewritten=true / When handleSpinning() / Then handleEpicRegen called |
| 23.4-UNIT-006 | handleRewrite resets counters | Unit | P1 | Given success / When caller processes / Then consecutiveNoCommit=0, executeAttempts=0 |

**Mock Requirements:** Mock RewriteTask (injectable fn), mock ReplaceTask, mock handleEpicRegen (call tracking)
**Data Requirements:** TaskEscalation struct, mock verify output

---

### Story 23.5: SPINNING Trigger Integration + GatesEnabled

**Priority:** P1
**Test Level:** Integration
**Risk Links:** R-006

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 23.5-INT-001 | SPINNING fires → handleSpinning called | Integration | P0 | Given reviewCycles >= MaxReviewIterations / When Point C / Then handleSpinning invoked |
| 23.5-INT-002 | escalationRewrite → continue execution | Integration | P0 | Given handleSpinning returns escalationRewrite / When processed / Then loop continues |
| 23.5-INT-003 | escalationSkip → task skipped | Integration | P0 | Given handleSpinning returns escalationSkip / When processed / Then task skipped |
| 23.5-INT-004 | GatesEnabled=true + escalationSkip → gate shown | Integration | P1 | Given GatesEnabled + skip / When processed / Then emergency gate invoked AFTER ladder |
| 23.5-INT-005 | GatesEnabled=false → fully automatic | Integration | P1 | Given GatesEnabled=false + skip / When processed / Then no gate prompt |
| 23.5-UNIT-006 | Log message contains task and cycles | Unit | P1 | Given spinning / When logged / Then "SPINNING detected" + task name + count |

**Mock Requirements:** Mock handleSpinning (injectable), mock gate prompt, mock session
**Data Requirements:** config.Config с MaxReviewIterations, GatesEnabled

---

### Story 23.6: M-2 wasRewritten Fast Path + BLOCKER Fast Path

**Priority:** P1
**Test Level:** Unit
**Risk Links:** R-006

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 23.6-UNIT-001 | WasRewritten + stuck → epic regen direct | Unit | P0 | Given WasRewritten=true, STUCK / When handleStuck() / Then handleEpicRegen, Steps 1-2 skipped |
| 23.6-UNIT-002 | BLOCKER detected → epic regen direct | Unit | P0 | Given ParseBlocker returns reason / When processing / Then handleEpicRegen called, BlockerReason set |
| 23.6-UNIT-003 | Normal stuck → Step 1 path | Unit | P0 | Given WasRewritten=false, no BLOCKER / When handleStuck() / Then error injection (Step 1) |
| 23.6-UNIT-004 | BLOCKER sets BlockerReason field | Unit | P1 | Given BLOCKER "missing API" / When processed / Then taskEsc.BlockerReason == "missing API" |
| 23.6-UNIT-005 | BLOCKER log message | Unit | P2 | Given BLOCKER detected / When logged / Then "BLOCKER detected" in log |

**Mock Requirements:** Mock handleEpicRegen (call tracking), mock RunVerifyCommand
**Data Requirements:** TaskEscalation struct

---

### Story 24.1: getFileTree + getLearningsContent

**Priority:** P1
**Test Level:** Unit
**Risk Links:** —

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 24.1-UNIT-001 | getFileTree returns file list | Unit | P0 | Given real git repo с 3 files / When getFileTree() / Then trimmed string с 3 paths |
| 24.1-UNIT-002 | getFileTree error → empty string | Unit | P0 | Given non-git directory / When getFileTree() / Then "" |
| 24.1-UNIT-003 | getLearningsContent reads file | Unit | P0 | Given LEARNINGS.md exists / When getLearningsContent() / Then file content |
| 24.1-UNIT-004 | getLearningsContent missing file → empty | Unit | P0 | Given no LEARNINGS.md / When getLearningsContent() / Then "" |
| 24.1-UNIT-005 | getLearningsContent read error → empty | Unit | P1 | Given directory instead of file / When getLearningsContent() / Then "" (graceful) |
| 24.1-UNIT-006 | getFileTree empty repo | Unit | P1 | Given empty git repo / When getFileTree() / Then "" or empty |

**Mock Requirements:** Нет (real git repo + real filesystem в t.TempDir())
**Data Requirements:** t.TempDir() с git init, LEARNINGS.md fixture

---

### Story 24.2: Haiku Diagnostic Prompt + RunDiagnostic

**Priority:** P1
**Test Level:** Unit
**Risk Links:** R-007

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 24.2-UNIT-001 | RunDiagnostic action=continue | Unit | P0 | Given mock output "ACTION: continue\nREASON: almost done" / When RunDiagnostic() / Then Action="continue" |
| 24.2-UNIT-002 | RunDiagnostic action=rewrite | Unit | P0 | Given mock output "ACTION: rewrite\nREASON: wrong approach" / When RunDiagnostic() / Then Action="rewrite" |
| 24.2-UNIT-003 | RunDiagnostic action=prerequisite | Unit | P0 | Given mock output "ACTION: prerequisite\nREASON: missing dep" / When RunDiagnostic() / Then Action="prerequisite" |
| 24.2-UNIT-004 | RunDiagnostic unparseable → rewrite default | Unit | P0 | Given mock output "gibberish" / When RunDiagnostic() / Then Action="rewrite" (conservative) |
| 24.2-UNIT-005 | RunDiagnostic API error | Unit | P0 | Given mock session fails / When RunDiagnostic() / Then error returned |
| 24.2-UNIT-006 | RunDiagnostic uses DiagnosticModel | Unit | P1 | Given cfg.DiagnosticModel / When session / Then correct model |
| 24.2-UNIT-007 | Diagnostic prompt contains task and context | Unit | P1 | Given task + verify + learnings / When check prompt / Then all present |
| 24.2-UNIT-008 | RunDiagnostic case-insensitive ACTION | Unit | P2 | Given "action: CONTINUE" / When parsed / Then Action="continue" |

**Mock Requirements:** Self-reexec mock Claude (scenario-based JSON per action)
**Data Requirements:** diagnostic.md prompt template

---

### Story 24.3: Step 0 Integration — EXHAUSTED Trigger + handleExhausted

**Priority:** P1
**Test Level:** Unit + Integration
**Risk Links:** R-006

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 24.3-UNIT-001 | EXHAUSTED → diagnostic continue → retry | Unit | P0 | Given diagnostic="continue" / When handleExhausted() / Then executeAttempts=0, return escalationRetry |
| 24.3-UNIT-002 | M-1: max 1 continue per task | Unit | P0 | Given diagnosticContinueCount=1 / When continue again / Then forced rewrite (Step 2) |
| 24.3-UNIT-003 | Diagnostic rewrite → handleRewrite | Unit | P0 | Given diagnostic="rewrite" / When handleExhausted() / Then handleRewrite called |
| 24.3-UNIT-004 | Diagnostic prerequisite → handleEpicRegen | Unit | P0 | Given diagnostic="prerequisite" / When handleExhausted() / Then handleEpicRegen called |
| 24.3-UNIT-005 | No VerifyCommand → diagnostic with empty output | Unit | P1 | Given VerifyCommand="" / When EXHAUSTED / Then diagnostic gets "(verify_command не настроен)" |
| 24.3-UNIT-006 | Diagnostic API fails → Step 2 fallback | Unit | P0 | Given RunDiagnostic error / When handleExhausted() / Then handleRewrite called |
| 24.3-INT-007 | Full EXHAUSTED path in execute loop | Integration | P1 | Given mock exhausted attempts / When loop / Then diagnostic invoked |

**Mock Requirements:** Mock RunDiagnostic (injectable), mock handleRewrite, mock handleEpicRegen
**Data Requirements:** config.Config с MaxIterations, DiagnosticModel

---

### Story 24.4: Epic Regen Prompt + RegenEpic Function

**Priority:** P1
**Test Level:** Unit
**Risk Links:** R-007, R-011

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 24.4-UNIT-001 | RegenEpic returns new task list | Unit | P0 | Given mock Claude returns markdown tasks / When RegenEpic() / Then output contains "- [ ]" tasks |
| 24.4-UNIT-002 | RegenEpic prompt contains context | Unit | P0 | Given epic desc + completed + failed / When check prompt / Then all sections present |
| 24.4-UNIT-003 | RegenEpic uses RegenModel | Unit | P1 | Given cfg.RegenModel="claude-sonnet-4-6" / When session / Then model matches |
| 24.4-UNIT-004 | RegenEpic session error → return error | Unit | P0 | Given mock session fails / When RegenEpic() / Then error returned |
| 24.4-UNIT-005 | RegenEpic prompt instructs different approach | Unit | P1 | Given prompt template / When check / Then contains "НЕ генерируй идентичные задачи" or equivalent |
| 24.4-UNIT-006 | Regen prompt template embedded | Unit | P1 | Given regen-epic.md / When template parse / Then no error |

**Mock Requirements:** Self-reexec mock Claude
**Data Requirements:** regen-epic.md prompt template, epic description fixtures

---

### Story 24.5: Step 3 Integration — handleEpicRegen Implementation

**Priority:** P1
**Test Level:** Unit + Integration
**Risk Links:** R-013

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 24.5-UNIT-001 | handleEpicRegen overwrites sprint-tasks.md | Unit | P0 | Given mock RegenEpic output / When handleEpicRegen() / Then sprint-tasks.md updated |
| 24.5-UNIT-002 | handleEpicRegen preserves completed tasks | Unit | P0 | Given completed tasks in section / When regen / Then completed preserved |
| 24.5-UNIT-003 | epicRegenCount incremented | Unit | P0 | Given first regen / When handleEpicRegen() / Then epicRegenCount[epicID]==1 |
| 24.5-UNIT-004 | epicRegenCount >= 1 → escalationSkip | Unit | P0 | Given epicRegenCount=1 / When handleEpicRegen() / Then return escalationSkip |
| 24.5-UNIT-005 | Epic ID extracted from header | Unit | P1 | Given "## Epic: auth-service" / When parse / Then epicID="auth-service" |
| 24.5-INT-006 | Full Step 3 cycle | Integration | P1 | Given stuck → BLOCKER → Step 3 / When execute / Then tasks regenerated, loop continues |

**Mock Requirements:** Mock RegenEpic (injectable), sprint-tasks.md fixture
**Data Requirements:** sprint-tasks.md с epic headers и `- [ ]` / `- [x]` задачами

---

### Story 24.6: Model Fallback при API Errors

**Priority:** P2
**Test Level:** Unit
**Risk Links:** R-014

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 24.6-UNIT-001 | First fail → retry after backoff | Unit | P0 | Given mock fails once then succeeds / When call / Then success on retry |
| 24.6-UNIT-002 | Both fails → skip step + escalate | Unit | P0 | Given mock fails 2x / When call / Then step skipped, next escalation |
| 24.6-UNIT-003 | Step 0 fail → Step 2 | Unit | P0 | Given diagnostic fails / When fallback / Then handleRewrite called |
| 24.6-UNIT-004 | Step 2 fail → Step 3 | Unit | P1 | Given rewrite fails / When fallback / Then handleEpicRegen called |
| 24.6-UNIT-005 | Step 3 fail → Step 5 | Unit | P1 | Given regen fails / When fallback / Then cascade skip |
| 24.6-UNIT-006 | Backoff timing (injectable sleep) | Unit | P1 | Given trackingSleep / When retry / Then sleep called with 5s |

**Mock Requirements:** Mock session.Execute (fail sequence), trackingSleep
**Data Requirements:** Нет

---

### Story 25.1: CascadeSkip BFS по DAG

**Priority:** P0
**Test Level:** Unit
**Risk Links:** R-009

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 25.1-UNIT-001 | Diamond DAG: skip A → cascade B,C,D | Unit | P0 | Given A→B, A→C, B→D, C→D / When CascadeSkip("A") / Then {B,C,D} |
| 25.1-UNIT-002 | Linear chain: skip B → cascade C,D | Unit | P0 | Given A→B→C→D / When CascadeSkip("B") / Then {C,D} |
| 25.1-UNIT-003 | Independent epic → empty cascade | Unit | P0 | Given A→B, C independent / When CascadeSkip("C") / Then {} |
| 25.1-UNIT-004 | Empty DAG → empty result | Unit | P0 | Given empty DAG / When CascadeSkip("A") / Then {} |
| 25.1-UNIT-005 | No dependents → empty result | Unit | P0 | Given leaf epic / When CascadeSkip("D") / Then {} |
| 25.1-UNIT-006 | Failed epic NOT in result | Unit | P0 | Given A→B / When CascadeSkip("A") / Then result contains B, NOT A |
| 25.1-UNIT-007 | Cyclic DAG → no infinite loop | Unit | P1 | Given A→B→A (cycle) / When CascadeSkip("A") / Then returns without hang, visited set prevents loop |
| 25.1-UNIT-008 | Large fan-out | Unit | P2 | Given root → 10 children / When CascadeSkip(root) / Then all 10 returned |

**Mock Requirements:** Нет (pure function, plan.DAG struct)
**Data Requirements:** Constructed DAG structs в тестах

---

### Story 25.2: Cascade Skip Integration в Wave Loop

**Priority:** P0
**Test Level:** Integration
**Risk Links:** R-009

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 25.2-INT-001 | Skipped epic → dependents auto-skipped | Integration | P0 | Given epic A fails, B depends on A / When wave loop / Then B status "skipped-cascade" |
| 25.2-INT-002 | Cascade across waves | Integration | P0 | Given wave 1: A fails, wave 2: B depends on A / When wave 2 / Then B skipped |
| 25.2-INT-003 | Log messages for cascade | Integration | P1 | Given cascade / When logged / Then "[cascade] skip %s because %s skipped" |
| 25.2-INT-004 | Independent epic NOT affected | Integration | P1 | Given A fails, C independent / When wave / Then C executes normally |
| 25.2-INT-005 | Status "skipped-cascade" in state | Integration | P1 | Given cascaded skip / When check state / Then status == "skipped-cascade" |

**Mock Requirements:** Mock RunnerFn (one fails, rest succeed), constructed DAG
**Data Requirements:** Epic plan fixture с depends_on relationships

---

### Story 25.3: GenWave Retry + Exponential Backoff

**Priority:** P1
**Test Level:** Unit
**Risk Links:** R-010

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 25.3-UNIT-001 | GenWave fails 1x then succeeds | Unit | P0 | Given mock fails once / When retry / Then success on second attempt |
| 25.3-UNIT-002 | All retries fail → error returned | Unit | P0 | Given mock always fails / When retry exhausted / Then error |
| 25.3-UNIT-003 | Exponential backoff timing | Unit | P1 | Given trackingSleep / When 3 retries / Then sleep 1s, 2s, 4s |
| 25.3-UNIT-004 | No retry when MaxRetries=1 | Unit | P1 | Given MaxRetries=1 / When first fail / Then error immediately |
| 25.3-UNIT-005 | Log contains retry count and backoff | Unit | P2 | Given retry / When logged / Then "[wave-N] GenWave retry X/Y, backoff Z" |

**Mock Requirements:** Mock genWave (fail sequence), trackingSleep
**Data Requirements:** Нет

---

### Story 25.4: Tail Replan + Wave Loop Restructure

**Priority:** P1
**Test Level:** Integration
**Risk Links:** R-011

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 25.4-INT-001 | Wave failure triggers tail replan | Integration | P0 | Given cascaded skips + !tailReplanDone / When wave end / Then runTailReplan called |
| 25.4-INT-002 | Tail replan rebuilds waves | Integration | P0 | Given mock replan output / When rebuild / Then new waves from TopoSort |
| 25.4-INT-003 | tailReplanDone prevents second replan | Integration | P0 | Given tailReplanDone=true / When cascaded skip / Then NO replan |
| 25.4-INT-004 | Tail replan fail → break | Integration | P0 | Given mock replan fails / When error / Then wave loop exits |
| 25.4-INT-005 | Outer loop + inner wave loop | Integration | P1 | Given tail replan success / When restart / Then inner wave loop restarts from next wave |
| 25.4-INT-006 | Replan prompt contains failure context | Integration | P1 | Given failed epics / When check prompt / Then contains completed, failed, reasons |
| 25.4-UNIT-007 | ParseEpicPlan on regen output | Unit | P1 | Given valid markdown / When ParseEpicPlan() / Then parsed correctly |
| 25.4-UNIT-008 | Stale cached files removed | Unit | P2 | Given cached epic files / When replan / Then old files deleted |

**Mock Requirements:** Mock session (self-reexec для replan), mock RunnerFn, trackingSleep
**Data Requirements:** Epic plan fixture, replan.md prompt template

---

### Story 25.5: Step 5 Cascade Skip Finalization + TaskEscalation Persistence

**Priority:** P1
**Test Level:** Unit + Integration
**Risk Links:** R-012

**Test Scenarios:**

| ID | Сценарий | Тип | Приоритет | Given/When/Then |
|----|----------|-----|-----------|-----------------|
| 25.5-UNIT-001 | Step 5 marks task skipped | Unit | P0 | Given ladder exhausted / When Step 5 / Then task status "skipped-exhausted" |
| 25.5-UNIT-002 | Diagnostic bundle logged | Unit | P0 | Given escalation history / When Step 5 / Then log contains task, verify output, steps taken |
| 25.5-UNIT-003 | Cascade BFS propagates from Step 5 | Unit | P0 | Given failed epic / When Step 5 / Then CascadeSkip called |
| 25.5-UNIT-004 | Persistence marshal/unmarshal roundtrip | Unit | P0 | Given TaskEscalation{WasRewritten:true, Retries:2} / When marshal → unmarshal / Then equal |
| 25.5-UNIT-005 | Persistence loads on restart | Unit | P0 | Given saved escalation-state.json / When ralph starts / Then state recovered |
| 25.5-UNIT-006 | Persistence handles missing file | Unit | P1 | Given no escalation-state.json / When load / Then empty state (no error) |
| 25.5-INT-007 | Crash recovery: WasRewritten preserved | Integration | P1 | Given crash after rewrite / When restart / Then WasRewritten=true, no double Step 1 |
| 25.5-UNIT-008 | Zero-value persistence | Unit | P2 | Given TaskEscalation{} / When roundtrip / Then all fields zero |

**Mock Requirements:** t.TempDir() для JSON persistence, mock CascadeSkip
**Data Requirements:** escalation-state.json fixture

---

## Execution Order

### Phase 1: Smoke (P0 subset) — ~5 min
1. 22.7-UNIT-001..005 — escalation type system compiles
2. 22.1-UNIT-001..002 — config constants defined

### Phase 2: P0 Tests — critical paths (~60% тестов)
3. 22.1-UNIT-003..010 — config defaults + validation
4. 22.2-UNIT-001..008, INT-009 — progressFiles + filesChanged
5. 22.5-UNIT-001..008 — RunVerifyCommand
6. 22.6-UNIT-001..009 — ParseBlocker
7. 23.1-UNIT-001..006 — handleStuck routing
8. 25.1-UNIT-001..008 — CascadeSkip BFS

### Phase 3: P1 Tests — important features (~30% тестов)
9. 22.3-INT-004..005 — stuck detection refactor
10. 22.4-UNIT-001..005 — skip resume + crash
11. 23.2-UNIT-001..007 — RewriteTask
12. 23.3-UNIT-001..005 — ReplaceTask
13. 23.4-UNIT-001..006 — handleRewrite + handleSpinning
14. 23.5-INT-001..006 — SPINNING trigger
15. 23.6-UNIT-001..005 — M-2 + BLOCKER fast paths
16. 24.1..24.5 — diagnostic + regen
17. 25.2..25.5 — cascade integration + tail replan

### Phase 4: P2 Tests (~10% тестов)
18. 24.6-UNIT-001..006 — model fallback
19. Edge cases: Cyrillic BLOCKER, large fan-out, zero-value persistence

---

## Quality Gate Criteria

| Метрика | Порог | Обоснование |
|---------|-------|-------------|
| P0 pass rate | 100% | Критический путь: config, verify, blocker, cascade, stuck handler routing |
| P1 pass rate | >= 95% | Допустимо: platform-specific edge cases (WSL shell) |
| P2 pass rate | >= 90% | Допустимо: cosmetic failures (log format, Cyrillic) |
| Coverage runner/ | >= 80% | Проектный стандарт (CLAUDE.md) |
| Coverage config/ | >= 80% | Проектный стандарт (CLAUDE.md) |
| Coverage plan/ | >= 80% | Проектный стандарт (CLAUDE.md) |
| Lint (golangci-lint v2) | 0 findings | CI blocker |
| Race detector | 0 races | `go test -race` обязателен для concurrent code (GenWave retry) |

---

## Test Infrastructure Additions

### Новые mock-типы

| Mock | Пакет | Описание | Используется в |
|------|-------|----------|----------------|
| `mockVerifyCommand` | runner/ | Возвращает configurable output + error, tracks call count | 22.5, 23.1 |
| `trackingEscalationHandler` | runner/ | Records calls to handleStuck/handleRewrite/handleEpicRegen с args | 23.1, 23.4, 23.5, 23.6 |
| `mockRewriteTask` | runner/ | Configurable rewritten text или error, tracks calls | 23.2, 23.4 |
| `mockDiagnostic` | runner/ | Returns configurable DiagnosticResult или error | 24.2, 24.3 |
| `mockRegenEpic` | runner/ | Returns configurable task list или error | 24.4, 24.5 |
| `failSequenceSession` | runner/ | Fails N times then succeeds (для retry тестов) | 24.6, 25.3 |

### Новые test helpers

| Helper | Описание | Используется в |
|--------|----------|----------------|
| `setupGitRepo(t, files map[string]string) string` | Создаёт real git repo в t.TempDir() с commit, возвращает path | 22.2, 22.3, 24.1 |
| `writeSprintTasks(t, dir string, tasks []string)` | Создаёт sprint-tasks.md с `- [ ]` задачами | 23.3, 24.5 |
| `buildDAG(edges map[string][]string) plan.DAG` | Конструирует DAG struct из adjacency list | 25.1, 25.2 |
| `assertEscalationAction(t, got, want escalationAction)` | Сравнивает escalation actions с readable names | все handler тесты |

### Новые fixtures

| Fixture | Путь | Описание |
|---------|------|----------|
| sprint-tasks-with-epics.md | runner/testdata/ | 3 эпика с open/done задачами для ReplaceTask и handleEpicRegen |
| diagnostic-continue.json | runner/testdata/ | Mock Claude output "ACTION: continue\nREASON: ..." |
| diagnostic-rewrite.json | runner/testdata/ | Mock Claude output "ACTION: rewrite\nREASON: ..." |
| diagnostic-prerequisite.json | runner/testdata/ | Mock Claude output "ACTION: prerequisite\nREASON: ..." |
| regen-output.md | runner/testdata/ | Mock regen output с `- [ ]` задачами |
| escalation-state.json | runner/testdata/ | TaskEscalation persistence fixture |
| diamond-dag.yaml | plan/testdata/ | A→B, A→C, B→D, C→D DAG для CascadeSkip |

### Паттерны тестирования

1. **Self-reexec mock** для всех Claude sessions (diagnostic, rewrite, regen, replan) — через TestMain + env var + scenario dispatch
2. **Real git repo** через `setupGitRepo(t, ...)` для progressFiles, getFileTree — НЕ mock git
3. **Injectable functions** для handlers: RewriteTaskFn, RunDiagnosticFn, RegenEpicFn на Runner struct — позволяет unit test каждый handler изолированно
4. **Table-driven** для всех routing тестов: handleStuck (3+ paths), handleExhausted (4+ paths), handleSpinning (2 paths)
5. **Call count tracking** через atomic counters на mock structs — verify exact invocation count
6. **trackingSleep** вместо noopSleep — verify backoff timing без real delays
