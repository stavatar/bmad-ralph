# bmad-ralph - Unified Escalation Ladder — Epic Breakdown

**Author:** Степан
**Date:** 2026-03-17
**Project Level:** CLI Tool Enhancement
**Target Scale:** ~1010 production LOC + ~1250 test LOC

---

## Overview

Единая эскалационная лестница (Unified Escalation Ladder) решает 20 открытых архитектурных проблем bmad-ralph через 3 триггера (STUCK, SPINNING, EXHAUSTED) и 6 шагов эскалации (Steps 0-5) от дешёвых к дорогим.

**Эпики организованы по user value:**

| Epic | Название | User Value | Stories |
|------|---------|-----------|---------|
| 22 | Foundation: Config, Progress Detection, Verify | Объективная верификация + progress tracking | 7 |
| 23 | Stuck Recovery: Error Injection + Task Rewrite | Автоматическое восстановление застрявших задач | 6 |
| 24 | Smart Diagnosis + Epic Regeneration | AI-диагностика + перегенерация плана | 6 |
| 25 | Cascade Safety + Tail Replan | Защита DAG-зависимостей + адаптивный реплэн | 5 |

**Итого:** 4 эпика, 24 stories, ~1010 production LOC + ~1250 test LOC

---

## Functional Requirements Inventory

| ID | Требование | Приоритет | Источник |
|----|-----------|-----------|---------|
| F-1 | Cascade skip зависимых эпиков (BFS по DAG) | P0 | P-01 |
| F-2 | verify_command — объективный тест после commit | P0 | P-04 |
| F-3 | GenWave retry с exponential backoff | P0 | P-03 |
| F-4 | BLOCKER marker — structured exit signal | P0 | P-02 |
| F-5 | progressFiles — progress detection через dirty files | P0 | P-10, P-11 |
| F-6 | Stuck detection refactor (dirty files != no progress) | P0 | P-10 |
| F-7 | Skip resume при stuck (С-2) | P1 | P-11 |
| F-8 | Crash detection — low-effort sessions не считаются (С-4) | P1 | P-11 |
| F-9 | Step 0: Haiku diagnostic ($0.02) | P1 | P-10, P-11, P-12 |
| F-10 | Step 1: Error injection (verify output в prompt) | P1 | P-04, P-10 |
| F-11 | Step 2: Haiku rewrite задачи ($0.05) | P1 | P-12 |
| F-12 | Step 3: Epic regen ($0.30) | P1 | P-12, P-13 |
| F-13 | Step 4: Tail replan ($0.50-1.00) | P1 | P-12, P-13 |
| F-14 | Step 5: Cascade skip (temporary) + diagnostic log | P1 | P-01, P-12 |
| F-15 | M-1: "continue" из Step 0 = reset + max 1 | M | Верификация |
| F-16 | M-2: wasRewritten + повторный stuck → сразу Step 3 | M | Верификация |
| F-17 | M-3: BLOCKER → fast path к Step 3 | M | Верификация |
| F-18 | M-4: Truncate verify output до 2000 символов | M | Верификация |
| F-19 | M-5: Wave loop restructure для tail replan | M | Верификация |
| F-20 | SPINNING trigger integration | P1 | P-11 |
| F-21 | GatesEnabled + escalation interaction | P1 | P-11 |
| F-22 | Model fallback при API errors | P2 | P-03 |
| F-23 | TaskEscalation persistence | P2 | P-11 |

---

## FR Coverage Map

| FR | Epic | Story | Описание покрытия |
|----|------|-------|-------------------|
| F-1 | 25 | 25.1, 25.2 | CascadeSkip BFS + wave loop integration |
| F-2 | 22 | 22.5 | RunVerifyCommand + verify after commit |
| F-3 | 25 | 25.3 | GenWave retry + exponential backoff |
| F-4 | 22 | 22.6 | ParseBlocker + BLOCKER Protocol в execute.md |
| F-5 | 22 | 22.2 | progressFiles + filesChanged |
| F-6 | 22 | 22.3 | Stuck detection refactor |
| F-7 | 22 | 22.4 | Skip resume при stuck |
| F-8 | 22 | 22.4 | Crash detection (MinProgressTurns) |
| F-9 | 24 | 24.2, 24.3 | RunDiagnostic + EXHAUSTED integration |
| F-10 | 23 | 23.1 | Error injection (Step 1) |
| F-11 | 23 | 23.2, 23.3 | RewriteTask + ReplaceTask |
| F-12 | 24 | 24.4, 24.5 | RegenEpic + Step 3 integration |
| F-13 | 25 | 25.4 | Tail replan + M-5 wave restructure |
| F-14 | 25 | 25.5 | Step 5 cascade skip finalization |
| F-15 | 24 | 24.3 | M-1: continue reset + max 1 |
| F-16 | 23 | 23.6 | M-2: wasRewritten → fast path |
| F-17 | 22 | 22.6 | M-3: BLOCKER fast path → Step 3 |
| F-18 | 22 | 22.5 | M-4: Truncate verify output |
| F-19 | 25 | 25.4 | M-5: Wave loop restructure |
| F-20 | 23 | 23.5 | SPINNING trigger integration |
| F-21 | 23 | 23.5 | GatesEnabled + escalation interaction |
| F-22 | 24 | 24.6 | Model fallback при API errors |
| F-23 | 25 | 25.5 | TaskEscalation persistence |

---

## Epics Structure Plan

### Epic 22: Foundation — Config, Progress Detection, Verify

**User Value:** Разработчик получает объективную верификацию (`verify_command`) и точное определение прогресса через dirty files. Это фундамент для всей эскалационной лестницы.

**FR Coverage:** F-2, F-4, F-5, F-6, F-7, F-8, F-17, F-18
**Technical Context:** `config/config.go` (7 новых полей), `runner/runner.go` (progressFiles, stuck refactor), `runner/escalation.go` (RunVerifyCommand, ParseBlocker), `runner/prompts/execute.md` (BLOCKER Protocol)
**Dependencies:** Нет (первый эпик)

### Epic 23: Stuck Recovery — Error Injection + Task Rewrite

**User Value:** Застрявшие задачи автоматически восстанавливаются — сначала через inject ошибок в prompt (Step 1), затем через AI-переписывание задачи (Step 2). Без ручного вмешательства.

**FR Coverage:** F-10, F-11, F-16, F-20, F-21
**Technical Context:** `runner/escalation.go` (RewriteTask, handleStuck, handleSpinning), `runner/scan.go` (ReplaceTask), `runner/prompts/rewrite.md`
**Dependencies:** Epic 22 (verify_command, progressFiles, escalationAction type)

### Epic 24: Smart Diagnosis + Epic Regeneration

**User Value:** AI-диагностика определяет ПРИЧИНУ застревания ($0.02), а при системных проблемах перегенерирует весь epic-план ($0.30). Задачи не пропускаются, а адаптируются.

**FR Coverage:** F-9, F-12, F-15, F-22
**Technical Context:** `runner/escalation.go` (RunDiagnostic, RegenEpic), `runner/runner.go` (getFileTree, getLearningsContent, handleExhausted), `runner/prompts/diagnostic.md`, `runner/prompts/regen-epic.md`
**Dependencies:** Epic 23 (handleRewrite для Step 0→rewrite path)

### Epic 25: Cascade Safety + Tail Replan

**User Value:** Провал одного эпика не ломает весь run — зависимые эпики каскадно пропускаются (temporary), план перегенерируется ($0.50-1.00). Полная защита DAG.

**FR Coverage:** F-1, F-3, F-13, F-14, F-19, F-23
**Technical Context:** `plan/cascade.go` (CascadeSkip BFS), `cmd/ralph/plan.go` (wave loop restructure, runTailReplan, GenWave retry), `runner/prompts/replan.md`
**Dependencies:** Epic 24 (epicRegenCount для Step 4 trigger)

---

## Epics Technical Context

### Dependency Direction

```
Epic 22 (Foundation)
  └─→ Epic 23 (Stuck Recovery)
       └─→ Epic 24 (Smart Diagnosis + Epic Regen)
            └─→ Epic 25 (Cascade Safety + Tail Replan)
```

### Package Impact Map

| Package | Epic 22 | Epic 23 | Epic 24 | Epic 25 |
|---------|---------|---------|---------|---------|
| `config/` | +50 LOC (fields, defaults, validation) | — | — | — |
| `runner/` | +80 LOC (progressFiles, verify, blocker) | +130 LOC (rewrite, replace, handlers) | +160 LOC (diagnostic, regen, helpers) | — |
| `runner/prompts/` | +15 LOC (execute.md BLOCKER) | +40 LOC (rewrite.md) | +80 LOC (diagnostic.md, regen-epic.md) | +60 LOC (replan.md) |
| `plan/` | — | — | — | +60 LOC (cascade.go) |
| `cmd/ralph/` | — | — | — | +120 LOC (plan.go wave restructure) |

### Ключевые архитектурные решения

- **R-1:** progressFiles определяет прогресс через dirty+untracked files (не commit)
- **С-1:** progressFiles — unexported функция в runner.go, НЕ метод GitClient
- **M-5:** Wave loop restructure — outer retry loop для tail replan
- **RunnerFn per-wave:** Epic regen (Step 3) работает ВНУТРИ runner.Run
- **escalationAction enum:** Все handler функции возвращают один тип

---

## Epic 22: Foundation — Config, Progress Detection, Verify

**Goal:** Разработчик получает объективную верификацию кода через verify_command, точное определение прогресса через dirty files, и BLOCKER-сигнал от Claude. Это фундамент всей эскалационной лестницы.

---

### Story 22.1: Escalation Config Fields + Defaults + Validation

As a ralph operator,
I want escalation ladder configuration fields with sensible defaults,
So that the escalation system is configurable without requiring manual setup.

**Acceptance Criteria:**

**Given** config.go struct Config
**When** добавляю 7 новых полей (VerifyCommand, MinProgressTurns, DiagnosticModel, RewriteModel, RegenModel, TailReplanMax, EscalationBudgetUSD)
**Then** все поля имеют правильные YAML теги и Go типы

**And** 7 exported defaults constants определены (DefaultMinProgressTurns=3, DefaultDiagnosticModel="claude-haiku-4-5", DefaultRewriteModel="claude-haiku-4-5", DefaultRegenModel="claude-sonnet-4-6", DefaultTailReplanMax=1, DefaultEscalationBudgetUSD=2.0, DefaultVerifyOutputMax=2000)

**And** `applyEscalationDefaults()` вызывается в Load() в 3 местах рядом с `applyPlanDefaults` (строки ~198, ~216, ~228)

**And** Validate() проверяет: MinProgressTurns >= 0, TailReplanMax >= 1, EscalationBudgetUSD >= 0

**And** defaults.yaml содержит все 6 новых значений (verify_command не включаем — пустая строка = disabled)

**And** MinProgressTurns=0 в YAML перезаписывается на default 3 (документировано)

**Prerequisites:** Нет

**Technical Notes:**
- Файлы: `config/config.go`, `config/defaults.yaml`, `config/config_test.go`
- Новые поля вставлять перед строкой 73 (FindingsChunkSize)
- Constants рядом с существующими plan defaults (строка ~106)
- Паттерн: magic string defaults → exported constants (code-quality-patterns.md)
- Est: +50 production LOC, +60 test LOC

**Test Design:**
- **Priority:** P0
- **Test Level:** Unit
- **Scenarios:** 10 сценариев — значения default constants (7 шт), applyEscalationDefaults для zero/explicit values, Validate() с невалидными MinProgressTurns/TailReplanMax/EscalationBudgetUSD, YAML roundtrip, MinProgressTurns=0 overwrite
- **Mocks:** Нет (config — leaf package, t.TempDir() для YAML файлов)
- **Risk Links:** —

---

### Story 22.2: Progress Detection — progressFiles + filesChanged

As a ralph operator,
I want progress detection based on dirty+untracked files,
So that the system distinguishes "working but no commit yet" from "truly stuck".

**Acceptance Criteria:**

**Given** execute loop в runner.go
**When** headAfter == cycleStartSHA (нет commit)
**Then** `progressFiles(ctx, projectRoot)` вызывает `git status --porcelain` и возвращает sorted список всех dirty + untracked файлов (без `!!` ignored)

**And** `filesChanged(prev, current)` сравнивает два sorted среза и возвращает true если содержание отличается

**And** обе функции — unexported в runner.go (НЕ метод GitClient, НЕ exported, по решению С-1)

**And** тест: real git repo в t.TempDir(), create file → appears in progressFiles, modify → filesChanged returns true

**Prerequisites:** Нет

**Technical Notes:**
- Файлы: `runner/runner.go`, `runner/runner_test.go`
- `git status --porcelain` формат: 2 символа статуса + пробел + путь. `??` = untracked, `!!` = ignored
- line[3:] для извлечения пути (skip status + space)
- sort.Strings для стабильного сравнения
- Est: +40 production LOC, +80 test LOC

**Test Design:**
- **Priority:** P0
- **Test Level:** Unit + Integration
- **Scenarios:** 9 сценариев — progressFiles sorted dirty files, excluded ignored, empty repo, untracked included; filesChanged identical/different/nil-vs-empty/different-length; integration real git modified+untracked
- **Mocks:** Нет (real git repo в t.TempDir(), helper `setupGitRepo(t, files)`)
- **Risk Links:** R-002, R-005

---

### Story 22.3: Stuck Detection Refactor

As a ralph operator,
I want stuck detection based on worktree changes, not just commits,
So that tasks with active file modifications are not falsely flagged as stuck (R-1).

**Acceptance Criteria:**

**Given** execute loop в runner.go, headAfter == cycleStartSHA (нет commit)
**When** dirty files ИЗМЕНИЛИСЬ по сравнению с предыдущим snapshot
**Then** consecutiveNoCommit НЕ инкрементируется, log "progress detected via worktree changes"

**And** когда dirty files НЕ изменились → consecutiveNoCommit++, log "no progress detected"

**And** `prevProgressSnapshot` инициализируется перед execute loop

**And** snapshot обновляется после каждой проверки (prevProgressSnapshot = currentFiles)

**And** существующее поведение InjectFeedback при threshold >= stuck_threshold сохраняется

**And** тест: mock progressFiles (или real git), verify что dirty file change предотвращает stuck detection

**Prerequisites:** Story 22.2 (progressFiles, filesChanged)

**Technical Notes:**
- Файлы: `runner/runner.go` (строки 1276-1296)
- Ключевой принцип R-1: No-commit = НОРМАЛЬНО для 5-6 итераций. Stuck = НУЛЕВОЙ прогресс.
- `var prevProgressSnapshot []string` перед task loop (строка ~971)
- Est: +20 production LOC, +40 test LOC

**Test Design:**
- **Priority:** P0
- **Test Level:** Integration
- **Scenarios:** 5 сценариев — dirty files changed → no stuck increment, unchanged → stuck++, empty→non-empty = progress; integration: execute loop full path с mock session, stuck fires after threshold
- **Mocks:** Mock session.Execute (self-reexec), mock progressFiles или real git
- **Risk Links:** R-005, R-006

---

### Story 22.4: Skip Resume при Stuck + Crash Detection

As a ralph operator,
I want stuck tasks to skip resume extraction and crash sessions to not count as attempts,
So that recovery actions are not wasted on stuck state and low-effort crashes don't trigger escalation.

**Acceptance Criteria:**

**Given** задача в execute loop, consecutiveNoCommit >= stuck_threshold
**When** retry scheduled
**Then** ResumeExtractFn НЕ вызывается (С-2), log "skipping resume: task stuck, no progress"

**And** когда consecutiveNoCommit < threshold → ResumeExtractFn вызывается нормально

**Given** session завершилась, sr.Metrics.TurnsUsed < cfg.MinProgressTurns (default 3)
**When** evaluating retry
**Then** executeAttempts НЕ инкрементируется (С-4), log "low-effort session, not counting as attempt"

**And** тест: verify ResumeExtractFn NOT called when stuck, called when normal
**And** тест: mock session с 2 turns → executeAttempts NOT incremented

**Prerequisites:** Story 22.3 (stuck detection refactor), Story 22.1 (MinProgressTurns config)

**Technical Notes:**
- Файлы: `runner/runner.go` (строка ~1424 для skip resume, строка ~1170 для crash detection)
- С-2: 3 строки в runner.go перед строкой 1424
- С-4: проверка TurnsUsed после session.Execute
- Est: +15 production LOC, +40 test LOC

**Test Design:**
- **Priority:** P1
- **Test Level:** Unit + Integration
- **Scenarios:** 5 сценариев — stuck → ResumeExtractFn NOT called (call count==0), normal → called; low-effort TurnsUsed<MinProgressTurns → attempts not incremented, normal → incremented; full path stuck+crash combined
- **Mocks:** Mock ResumeExtractFn (tracking closure с atomic counter), mock session с TurnsUsed control
- **Risk Links:** R-006

---

### Story 22.5: RunVerifyCommand + Verify After Commit

As a ralph operator,
I want an objective verification command to run after each commit,
So that test failures are detected automatically and available for error injection (Step 1).

**Acceptance Criteria:**

**Given** config.VerifyCommand = "go test ./..."
**When** commit detected (headAfter != cycleStartSHA)
**Then** `RunVerifyCommand(ctx, cfg)` запускается через `exec.CommandContext(ctx, "sh", "-c", cfg.VerifyCommand)`

**And** stdout + stderr объединяются, truncate до DefaultVerifyOutputMax (2000) символов (M-4)

**And** при превышении лимита добавляется `\n[TRUNCATED]`

**And** output сохраняется в `r.lastVerifyOutput` (доступен для Step 1 error injection)

**And** log: "verify_command output available" с длиной

**Given** VerifyCommand == ""
**When** verify check
**Then** return "", nil (no-op)

**And** тесты: mock command → truncation работает, empty command → no-op, output сохранён после commit

**Prerequisites:** Story 22.1 (VerifyCommand config field)

**Technical Notes:**
- Файлы: `runner/escalation.go` (RunVerifyCommand), `runner/runner.go` (integration после commit, строки 1297-1350), `runner/escalation_test.go`
- cmd.Dir = cfg.ProjectRoot
- `r.lastVerifyOutput` — новое поле Runner struct (string)
- Est: +45 production LOC, +90 test LOC

**Test Design:**
- **Priority:** P0
- **Test Level:** Unit + Integration
- **Scenarios:** 8 сценариев — RunVerifyCommand success/truncation at 2000/exactly 2000/empty command no-op/command fails stderr captured/lastVerifyOutput stored/commit→verify runs/truncation marker; table-driven truncation boundary tests
- **Mocks:** Mock exec.Command (self-reexec или real shell script в t.TempDir()); t.Skip на WSL для shell tests
- **Risk Links:** R-001, R-004

---

### Story 22.6: ParseBlocker + BLOCKER Protocol

As a ralph operator,
I want Claude to signal impossible tasks via BLOCKER marker,
So that fundamentally blocked tasks escalate immediately to epic regeneration (M-3) instead of wasting retries.

**Acceptance Criteria:**

**Given** session output содержит `[BLOCKER: missing API endpoint]`
**When** `ParseBlocker(rawOutput)` парсит вывод
**Then** возвращает "missing API endpoint"

**And** regex: `(?i)\[BLOCKER:\s*([^\]]+)\]` (case-insensitive, первое совпадение)
**And** без маркера → возвращает ""
**And** несколько маркеров → первый

**Given** BLOCKER detected в execute loop
**When** ParseBlocker возвращает непустую строку
**Then** taskEsc.BlockerReason устанавливается, вызывается handleEpicRegen (Step 3 fast path, M-3)
**And** Steps 1-2 пропускаются

**And** BLOCKER Protocol добавлен в execute.md после "## Commit Rules": инструкция когда использовать, формат, когда НЕ использовать

**And** тесты: с маркером, без маркера, несколько маркеров, nested brackets, case variations
**And** тест prompt: substring "BLOCKER" в assembled execute prompt

**Prerequisites:** Нет

**Technical Notes:**
- Файлы: `runner/escalation.go` (ParseBlocker), `runner/runner.go` (integration, строка ~1207), `runner/prompts/execute.md`, `runner/escalation_test.go`
- Regex `[^\]]+` вместо `.+?` для корректной обработки nested brackets
- BLOCKER detection ПЕРЕД проверкой findings (F1.3-D3)
- Est: +30 production LOC, +60 test LOC

**Test Design:**
- **Priority:** P0
- **Test Level:** Unit
- **Scenarios:** 9 сценариев — ParseBlocker valid/no marker/multiple→first/case insensitive/nested brackets/whitespace trimming/Cyrillic; BLOCKER в execute prompt (substring); BLOCKER→epic regen fast path integration
- **Mocks:** Нет для ParseBlocker (pure function); mock session для integration test
- **Risk Links:** R-003

---

### Story 22.7: escalationAction Type + TaskEscalation Struct + Handler Signatures

As a ralph developer,
I want the escalation type system and handler signatures defined,
So that all subsequent stories have a stable API contract to implement against.

**Acceptance Criteria:**

**Given** новый файл runner/escalation.go
**When** определяю типы
**Then** `escalationAction` enum: escalationRetry, escalationRewrite, escalationEpicRegen, escalationSkip

**And** `TaskEscalation` struct с полями: ErrorInjectionRetries int, WasRewritten bool, DiagnosticDone bool, DiagnosticContinueCount int, BlockerReason string, OriginalTaskBackup string

**And** `DiagnosticResult` struct: Action string, Reason string

**And** handler method signatures на Runner: handleStuck, handleExhausted, handleSpinning, handleRewrite, handleEpicRegen — все возвращают (escalationAction, error)

**And** stub implementations (return escalationRetry, nil) для всех handlers

**And** `var taskEsc TaskEscalation` инициализируется перед execute loop в runner.go

**And** тесты: TaskEscalation zero value, escalationAction constants

**Prerequisites:** Нет

**Technical Notes:**
- Файлы: `runner/escalation.go`, `runner/runner.go` (taskEsc var), `runner/escalation_test.go`
- Stubs позволяют компилировать и тестировать до реализации handlers
- Handlers — методы Runner (доступ к Cfg, TasksFile, etc.)
- Est: +40 production LOC, +30 test LOC

**Test Design:**
- **Priority:** P0 (фундамент для всех handlers)
- **Test Level:** Unit (smoke)
- **Scenarios:** 5 сценариев — escalationAction constants distinct non-zero, TaskEscalation zero value, DiagnosticResult zero value, stub handlers return escalationRetry, all 5 stubs compile без panic
- **Mocks:** Нет (stub implementations)
- **Risk Links:** —

---

## Epic 23: Stuck Recovery — Error Injection + Task Rewrite

**Goal:** Застрявшие задачи автоматически восстанавливаются через двухступенчатый процесс: Step 1 (inject ошибки verify_command в prompt) → Step 2 (AI-переписывание задачи). Без ручного вмешательства.

---

### Story 23.1: Error Injection — Step 1 + handleStuck

As a ralph operator,
I want verify_command errors injected into the execute prompt when a task is stuck,
So that Claude gets objective error feedback and can fix the problem (Step 1).

**Acceptance Criteria:**

**Given** STUCK trigger fired (consecutiveNoCommit >= threshold), errorInjectionRetries < 2
**When** handleStuck() вызывается
**Then** RunVerifyCommand запускается, output inject в appendSysPrompt с prefix "[KNOWN ERRORS from verify_command:]"

**And** errorInjectionRetries++ , consecutiveNoCommit сбрасывается в 0, return escalationRetry

**Given** errorInjectionRetries >= 2
**When** handleStuck() вызывается
**Then** escalate to Step 2 через handleRewrite()

**Given** M-2: taskEsc.WasRewritten == true
**When** handleStuck() вызывается повторно
**Then** сразу escalate к handleEpicRegen() (Step 3), пропуская Steps 1-2

**Given** VerifyCommand пуст
**When** Step 1 triggered
**Then** 2 retry с generic feedback (без error injection). Или сразу Step 2 (configurable).

**And** тесты: mock verify_command → appendSysPrompt содержит output, retry count, M-2 fast path

**Prerequisites:** Story 22.5 (RunVerifyCommand), Story 22.3 (stuck detection), Story 22.7 (handleStuck signature)

**Technical Notes:**
- Файлы: `runner/runner.go` (stuck detection block, строки 1283-1295), `runner/escalation.go` (handleStuck implementation)
- appendSysPrompt через Options.AppendSystemPrompt в следующем вызове session.Execute
- Est: +30 production LOC, +50 test LOC

**Test Design:**
- **Priority:** P0
- **Test Level:** Unit + Integration
- **Scenarios:** 7 сценариев — handleStuck retries<2 → inject+retry (appendSysPrompt содержит "[KNOWN ERRORS"), retries>=2 → Step 2, M-2 WasRewritten → epic regen direct, resets consecutiveNoCommit, empty VerifyCommand → generic feedback, verify output в prompt prefix; integration: full stuck→inject→retry cycle
- **Mocks:** Mock RunVerifyCommand (injectable), mock handleRewrite/handleEpicRegen (call tracking с atomic counters)
- **Risk Links:** R-006

---

### Story 23.2: Haiku Rewrite Prompt + RewriteTask Function

As a ralph operator,
I want a Haiku model to rewrite stuck tasks with corrected file paths and approaches,
So that the rewritten task has a better chance of succeeding (Step 2 — Haiku session).

**Acceptance Criteria:**

**Given** задача нуждается в rewrite (Step 2)
**When** RewriteTask(ctx, cfg, taskText, verifyOutput, learnings, fileTree) вызывается
**Then** собирается prompt из embedded template rewrite.md с placeholders TaskText, VerifyOutput, FileTree, Learnings

**And** session.Execute вызывается с cfg.RewriteModel (default "claude-haiku-4-5")

**And** весь stdout = новый текст задачи (strip leading/trailing whitespace)

**And** backup оригинала сохраняется в `.ralph/task-originals/{sha256[:12]}.md`

**And** при ошибке session → return error (caller escalates to Step 3)

**And** prompt rewrite.md содержит: оригинальную задачу, verify errors, file tree, learnings, инструкцию "выведи ТОЛЬКО переписанный текст"

**And** тесты: mock Claude с rewritten output, verify backup создан, verify prompt содержит задачу и ошибки

**Prerequisites:** Story 22.5 (RunVerifyCommand), Story 22.1 (RewriteModel config)

**Technical Notes:**
- Файлы: `runner/escalation.go` (RewriteTask), `runner/prompts/rewrite.md` (новый, ~40 LOC), `runner/escalation_test.go`
- os.MkdirAll для `.ralph/task-originals/`
- sha256 от taskText для уникального имени backup
- Est: +80 production LOC, +100 test LOC

**Test Design:**
- **Priority:** P1
- **Test Level:** Unit + Integration
- **Scenarios:** 7 сценариев — RewriteTask returns rewritten text, backup created в .ralph/task-originals/{hash}.md, prompt содержит task+errors, uses RewriteModel, session error→return error, strips whitespace, template embedded; self-reexec mock Claude (scenario-based JSON)
- **Mocks:** Self-reexec mock Claude через TestMain + env var dispatch; t.TempDir() для backup dir
- **Risk Links:** R-007

---

### Story 23.3: ReplaceTask + Step 2 Integration

As a ralph operator,
I want a rewritten task to replace the original in sprint-tasks.md,
So that the next execute iteration picks up the corrected task.

**Acceptance Criteria:**

**Given** RewriteTask вернул новый текст задачи
**When** ReplaceTask(tasksFile, oldText, newText) вызывается
**Then** ищет `- [ ] <oldText>` в файле, заменяет на `- [ ] [REWRITTEN] <newText>`

**And** при не найденной задаче → return error "runner: replace task: task not found in file"

**And** `[REWRITTEN]` prefix: ScanTasks обрабатывает как обычную open задачу (prefix не мешает)

**And** тесты: verify замена в файле, verify error при отсутствующей задаче, verify [REWRITTEN] prefix

**Prerequisites:** Story 23.2 (RewriteTask)

**Technical Notes:**
- Файлы: `runner/scan.go` (ReplaceTask), `runner/scan_test.go`
- strings.Replace с count=1 (первое совпадение)
- Проверка updated == original для детекции "not found"
- Est: +30 production LOC, +40 test LOC

**Test Design:**
- **Priority:** P1
- **Test Level:** Unit
- **Scenarios:** 5 сценариев — ReplaceTask success (файл содержит "[REWRITTEN] new task"), not found→error "task not found", first match only, [REWRITTEN] prefix scannable через ScanTasks, preserves rest of file; fixture-based sprint-tasks.md
- **Mocks:** Нет (file operations в t.TempDir())
- **Risk Links:** R-008

---

### Story 23.4: handleRewrite + handleSpinning Implementation

As a ralph operator,
I want the rewrite and spinning handler functions fully implemented,
So that Step 2 (rewrite) and SPINNING trigger have working escalation paths.

**Acceptance Criteria:**

**Given** handleRewrite(ctx, taskText, taskEsc) вызывается
**When** RewriteTask succeeds
**Then** ReplaceTask вызывается, taskEsc.WasRewritten = true, return escalationRewrite

**And** caller resets: consecutiveNoCommit=0, executeAttempts=0, reviewCycles=0

**And** при ошибке RewriteTask → log warning, escalate to handleEpicRegen

**And** при ошибке ReplaceTask → log warning, escalate to handleEpicRegen

**Given** handleSpinning(ctx, taskText, taskEsc, prevSnapshot) вызывается
**When** !taskEsc.WasRewritten
**Then** вызывает handleRewrite (Step 2)

**When** taskEsc.WasRewritten
**Then** вызывает handleEpicRegen (Step 3)

**And** тесты: handleRewrite success → escalationRewrite, handleRewrite fail → escalationEpicRegen, handleSpinning routing

**Prerequisites:** Story 23.3 (ReplaceTask), Story 22.7 (handler signatures)

**Technical Notes:**
- Файлы: `runner/escalation.go` (handleRewrite, handleSpinning implementation), `runner/escalation_test.go`
- handleRewrite вызывает RunVerifyCommand + getFileTree + getLearningsContent для prompt context
- getFileTree/getLearningsContent — stubs до Epic 24 (Story 24.1). Можно использовать пустые строки в Phase 1 тестах.
- Est: +40 production LOC, +60 test LOC

**Test Design:**
- **Priority:** P1
- **Test Level:** Unit
- **Scenarios:** 6 сценариев — table-driven: handleRewrite success→escalationRewrite+WasRewritten=true, RewriteTask fails→handleEpicRegen, ReplaceTask fails→handleEpicRegen, handleSpinning !rewritten→handleRewrite, rewritten→handleEpicRegen, resets counters
- **Mocks:** Mock RewriteTask (injectable fn), mock ReplaceTask, mock handleEpicRegen (call tracking)
- **Risk Links:** R-006

---

### Story 23.5: SPINNING Trigger Integration (Point C) + GatesEnabled

As a ralph operator,
I want the SPINNING trigger to fire when review cycles are exhausted,
So that tasks stuck in review loops get automatically escalated.

**Acceptance Criteria:**

**Given** reviewCycles >= cfg.MaxReviewIterations
**When** SPINNING trigger fires (Point C, runner.go строки 1716-1776)
**Then** handleSpinning() вызывается

**And** log: "SPINNING detected" с task и cycles count

**And** escalation результат обрабатывается: escalationRewrite → continue, escalationEpicRegen → continue, escalationSkip → skipTask

**Given** GatesEnabled=true, лестница исчерпана (escalationSkip returned)
**When** Step 5 cascade skip завершён
**Then** emergency gate (R/S/A) показывается ПОСЛЕ escalation ladder, не вместо неё

**Given** GatesEnabled=false
**When** escalation ladder works
**Then** полностью автоматически, без emergency gates

**And** тесты: mock spinning → handleSpinning called → correct path, GatesEnabled interaction

**Prerequisites:** Story 23.4 (handleSpinning), Story 22.3 (stuck detection for prevSnapshot)

**Technical Notes:**
- Файлы: `runner/runner.go` (строки 1716-1776, Point C integration)
- Emergency gates = fallback ПОСЛЕ лестницы (R-3)
- Est: +25 production LOC, +50 test LOC

**Test Design:**
- **Priority:** P1
- **Test Level:** Integration
- **Scenarios:** 6 сценариев — SPINNING fires→handleSpinning called, escalationRewrite→continue, escalationSkip→task skipped, GatesEnabled=true+skip→gate shown ПОСЛЕ лестницы, GatesEnabled=false→fully automatic, log "SPINNING detected"
- **Mocks:** Mock handleSpinning (injectable), mock gate prompt (trackingGatePrompt), mock session
- **Risk Links:** R-006

---

### Story 23.6: M-2 wasRewritten Fast Path + BLOCKER Fast Path Integration

As a ralph operator,
I want rewritten tasks that get stuck again to skip directly to epic regen,
So that failed rewrites don't waste time repeating Steps 1-2.

**Acceptance Criteria:**

**Given** taskEsc.WasRewritten == true, STUCK trigger fires
**When** handleStuck() вызывается
**Then** сразу вызывает handleEpicRegen() (M-2), пропуская Steps 1-2

**Given** BLOCKER detected (ParseBlocker returns non-empty)
**When** runner.go processing after session.Execute
**Then** taskEsc.BlockerReason set, handleEpicRegen() called directly (M-3 fast path)
**And** Steps 1-2 пропускаются
**And** log: "BLOCKER detected"

**And** тесты: wasRewritten + stuck → epic regen path, BLOCKER → epic regen path, normal stuck → Step 1 path

**Prerequisites:** Story 23.1 (handleStuck), Story 22.6 (ParseBlocker)

**Technical Notes:**
- Файлы: `runner/escalation.go` (handleStuck M-2 check), `runner/runner.go` (BLOCKER integration, строка ~1207)
- handleEpicRegen пока stub (returns escalationEpicRegen, nil) — полная реализация в Epic 24
- Est: +15 production LOC, +30 test LOC

**Test Design:**
- **Priority:** P1
- **Test Level:** Unit
- **Scenarios:** 5 сценариев — table-driven: WasRewritten+stuck→epic regen direct (M-2 fast path), BLOCKER detected→handleEpicRegen+BlockerReason set (M-3 fast path), normal stuck→Step 1 path, BlockerReason field value, BLOCKER log message
- **Mocks:** Mock handleEpicRegen (call tracking), mock RunVerifyCommand
- **Risk Links:** R-006

---

## Epic 24: Smart Diagnosis + Epic Regeneration

**Goal:** AI-диагностика ($0.02) определяет причину застревания и выбирает оптимальное действие. При системных проблемах весь epic-план перегенерируется ($0.30). Задачи не пропускаются, а адаптируются (R-2).

---

### Story 24.1: getFileTree + getLearningsContent Helper Functions

As a ralph developer,
I want helper functions for reading project context,
So that escalation prompts have access to file tree and learnings.

**Acceptance Criteria:**

**Given** `getFileTree(ctx, projectRoot)` вызывается
**When** `git ls-files` succeeds
**Then** возвращает trimmed string со списком файлов

**And** при ошибке → возвращает "" (graceful degradation)

**Given** `getLearningsContent(projectRoot)` вызывается
**When** LEARNINGS.md существует
**Then** возвращает содержимое файла как string

**And** при отсутствии файла или ошибке → возвращает "" (graceful degradation)

**And** обе функции — unexported в runner.go

**And** тесты: getFileTree в real git repo, getLearningsContent с файлом и без, error cases

**Prerequisites:** Нет

**Technical Notes:**
- Файлы: `runner/runner.go` (helpers), `runner/runner_test.go`
- os.ReadFile для LEARNINGS.md — различать os.IsNotExist (expected) от других ошибок
- exec.CommandContext для git ls-files, cmd.Dir = projectRoot
- Est: +25 production LOC, +40 test LOC

**Test Design:**
- **Priority:** P1
- **Test Level:** Unit
- **Scenarios:** 6 сценариев — getFileTree returns file list из real git repo, error→empty string, empty repo; getLearningsContent reads file, missing→empty, directory-instead-of-file→empty (graceful degradation)
- **Mocks:** Нет (real git repo + real filesystem в t.TempDir(), helper `setupGitRepo`)
- **Risk Links:** —

---

### Story 24.2: Haiku Diagnostic Prompt + RunDiagnostic Function

As a ralph operator,
I want a Haiku model to diagnose why a task is stuck,
So that the system chooses the optimal recovery action (continue/rewrite/prerequisite).

**Acceptance Criteria:**

**Given** EXHAUSTED trigger (execute attempts exhausted, dirty files changed)
**When** RunDiagnostic(ctx, cfg, taskText, verifyOutput, learnings, fileTree) вызывается
**Then** собирается prompt из embedded template diagnostic.md

**And** session.Execute вызывается с cfg.DiagnosticModel (default "claude-haiku-4-5")

**And** парсинг ответа: regex `(?i)ACTION:\s*(continue|rewrite|prerequisite)` + `REASON:\s*(.+)`

**And** default при непарсируемом ответе: Action="rewrite" (conservative)

**And** при ошибке API → return error (caller escalates to Step 2)

**And** prompt diagnostic.md содержит: задачу, verify errors, learnings, dirty files, file tree, формат ответа

**And** тесты: mock Claude с каждым из 3 actions, unparseable output → "rewrite", API error

**Prerequisites:** Story 24.1 (getFileTree, getLearningsContent), Story 22.1 (DiagnosticModel config)

**Technical Notes:**
- Файлы: `runner/escalation.go` (RunDiagnostic), `runner/prompts/diagnostic.md` (новый, ~30 LOC), `runner/escalation_test.go`
- Mock Claude через self-reexec pattern (scenario-based JSON)
- Est: +60 production LOC, +80 test LOC

**Test Design:**
- **Priority:** P1
- **Test Level:** Unit
- **Scenarios:** 8 сценариев — table-driven: RunDiagnostic action=continue/rewrite/prerequisite, unparseable→"rewrite" default, API error, uses DiagnosticModel, prompt содержит task+context, case-insensitive ACTION parsing; self-reexec mock Claude (scenario per action)
- **Mocks:** Self-reexec mock Claude через TestMain + env var + scenario dispatch (3 JSON fixtures)
- **Risk Links:** R-007

---

### Story 24.3: Step 0 Integration — EXHAUSTED Trigger + handleExhausted

As a ralph operator,
I want the EXHAUSTED trigger to invoke Haiku diagnostic and route by result,
So that tasks with progress but no commit get intelligent recovery.

**Acceptance Criteria:**

**Given** executeAttempts >= MaxIterations, dirty files менялись, !taskEsc.DiagnosticDone
**When** EXHAUSTED trigger fires (Point B, runner.go строки 1354-1407)
**Then** handleExhausted() вызывается → RunDiagnostic

**And** "continue" → M-1: reset executeAttempts=0, diagnosticContinueCount++, return escalationRetry
**And** max 1 continue per task (diagnosticContinueCount < 1)
**And** после max continues → forced escalation to handleRewrite (Step 2)

**And** "rewrite" → handleRewrite() (Step 2)

**And** "prerequisite" → handleEpicRegen() (Step 3)

**Given** VerifyCommand не настроен (пуст)
**When** EXHAUSTED trigger fires
**Then** diagnostic получает пустой VerifyOutput, prompt содержит fallback "(verify_command не настроен)", лестница продолжает работать с оставшимся контекстом

**Given** diagnostic API fails
**When** RunDiagnostic returns error
**Then** log warning, escalate to handleRewrite (Step 2) — graceful degradation

**And** тесты: each diagnostic outcome → correct path, M-1 continue limit, no verify_command fallback, API error → Step 2

**Prerequisites:** Story 24.2 (RunDiagnostic), Story 23.4 (handleRewrite)

**Technical Notes:**
- Файлы: `runner/escalation.go` (handleExhausted implementation), `runner/runner.go` (Point B integration)
- Perед emergency gate block (существующий код строк 1361-1407)
- Est: +40 production LOC, +60 test LOC

**Test Design:**
- **Priority:** P1
- **Test Level:** Unit + Integration
- **Scenarios:** 7 сценариев — EXHAUSTED→diagnostic continue→retry (executeAttempts=0), M-1 max 1 continue (diagnosticContinueCount=1→forced rewrite), diagnostic rewrite→handleRewrite, prerequisite→handleEpicRegen, no VerifyCommand→fallback text, API fails→Step 2; integration: full EXHAUSTED path в execute loop
- **Mocks:** Mock RunDiagnostic (injectable), mock handleRewrite/handleEpicRegen (call tracking)
- **Risk Links:** R-006

---

### Story 24.4: Epic Regen Prompt + RegenEpic Function

As a ralph operator,
I want the system to regenerate remaining tasks of a failed epic,
So that stuck tasks get a fresh plan with different approach (Step 3).

**Acceptance Criteria:**

**Given** Step 3 triggered (wasRewritten + stuck again, или BLOCKER, или prerequisite)
**When** RegenEpic(ctx, cfg, epicDesc, completedTasks, failedTask, verifyOutput, learnings) вызывается
**Then** собирается prompt из embedded template regen-epic.md

**And** session.Execute вызывается с cfg.RegenModel (default "claude-sonnet-4-6")

**And** output: полный markdown с `- [ ]` tasks (новые задачи для эпика)

**And** prompt содержит: описание эпика, выполненные задачи, провалившуюся задачу, причину провала, verify errors, learnings, состояние кода

**And** инструкция: "НЕ генерируй идентичные задачи, измени подход, разбей иначе"

**And** при ошибке session → return error

**And** тесты: mock Claude, verify prompt содержит completed tasks и failure reason, verify output parseable

**Prerequisites:** Story 22.1 (RegenModel config)

**Technical Notes:**
- Файлы: `runner/escalation.go` (RegenEpic), `runner/prompts/regen-epic.md` (новый, ~50 LOC), `runner/escalation_test.go`
- Est: +60 production LOC, +80 test LOC

**Test Design:**
- **Priority:** P1
- **Test Level:** Unit
- **Scenarios:** 6 сценариев — RegenEpic returns new task list, prompt содержит epic desc+completed+failed, uses RegenModel, session error→return error, prompt instructs different approach ("НЕ генерируй идентичные"), template embedded parses
- **Mocks:** Self-reexec mock Claude
- **Risk Links:** R-007, R-011

---

### Story 24.5: Step 3 Integration — handleEpicRegen Implementation

As a ralph operator,
I want epic regen to overwrite sprint-tasks.md and restart execution,
So that the fresh plan is picked up automatically.

**Acceptance Criteria:**

**Given** handleEpicRegen(ctx, taskText, taskEsc) вызывается
**When** epic regen needed
**Then** определяет epicID по маркеру в sprint-tasks.md (epic headers `## Epic: <epicID>`)

**And** вызывает RegenEpic с описанием этого эпика, completed tasks, failed task

**And** перезаписывает секцию sprint-tasks.md для данного эпика (completed tasks сохраняются)

**And** epicRegenCount[epicID]++ (max 1 per epic, in-memory map на Runner struct)

**And** при epicRegenCount >= 1 → return escalationSkip (trigger Step 4/5 в caller)

**And** runner.Run перечитывает sprint-tasks.md каждую итерацию (строка 973) → новые задачи подхватываются

**And** тесты: trigger Step 3, verify sprint-tasks.md overwritten, verify counter, verify max 1

**Prerequisites:** Story 24.4 (RegenEpic), Story 23.3 (ReplaceTask pattern)

**Technical Notes:**
- Файлы: `runner/escalation.go` (handleEpicRegen full implementation), `runner/runner.go` (epicRegenCount map), `runner/escalation_test.go`
- Архитектурная заметка: RunnerFn per-wave → runner.Run получает merged задачи волны. Epic boundaries определяются по headers в sprint-tasks.md.
- epicRegenCount map передаётся через Runner struct (не closure), т.к. per-wave RunnerFn creates new scope
- Est: +50 production LOC, +60 test LOC

**Test Design:**
- **Priority:** P1
- **Test Level:** Unit + Integration
- **Scenarios:** 6 сценариев — handleEpicRegen overwrites sprint-tasks.md, preserves completed tasks, epicRegenCount incremented, count>=1→escalationSkip, epic ID extracted from header; integration: full Step 3 cycle stuck→BLOCKER→regen→continue
- **Mocks:** Mock RegenEpic (injectable), sprint-tasks.md fixture в t.TempDir()
- **Risk Links:** R-013

---

### Story 24.6: Model Fallback при API Errors

As a ralph operator,
I want escalation steps to gracefully handle model unavailability,
So that API errors don't break the escalation ladder.

**Acceptance Criteria:**

**Given** session.Execute для diagnostic/rewrite/regen returns error
**When** first attempt fails
**Then** retry 1x с 5s backoff

**And** на второй fail → log warning, skip step, escalate дальше

**And** Step 0 unavailable → Step 2 (rewrite)
**And** Step 2 unavailable → Step 3 (epic regen)
**And** Step 3 unavailable → Step 5 (cascade skip)

**And** тесты: mock session.Execute fails → step skipped, correct escalation path

**Prerequisites:** Story 24.2 (RunDiagnostic), Story 24.4 (RegenEpic)

**Technical Notes:**
- Файлы: `runner/escalation.go` (retry wrapper или per-function retry)
- time.Sleep(5 * time.Second) между retries
- Est: +20 production LOC, +40 test LOC

**Test Design:**
- **Priority:** P2
- **Test Level:** Unit
- **Scenarios:** 6 сценариев — first fail→retry after backoff (trackingSleep 5s), both fails→skip+escalate, Step 0 fail→Step 2, Step 2 fail→Step 3, Step 3 fail→Step 5, backoff timing via injectable sleep
- **Mocks:** failSequenceSession (fails N times then succeeds), trackingSleep
- **Risk Links:** R-014

---

## Epic 25: Cascade Safety + Tail Replan

**Goal:** Провал одного эпика не ломает весь run — зависимые эпики каскадно пропускаются (temporary, R-2), план перегенерируется. Полная защита DAG-зависимостей.

---

### Story 25.1: CascadeSkip BFS по DAG

As a ralph operator,
I want failed epics to automatically cascade-skip all dependent epics,
So that the system doesn't waste resources on epics missing prerequisites (F-1).

**Acceptance Criteria:**

**Given** эпик A пропущен
**When** CascadeSkip(dag, "A") вызывается
**Then** строит reverse DAG (prerequisite → dependents), выполняет BFS от failedEpicID

**And** возвращает все транзитивно зависимые epicID (НЕ включая failedEpicID)

**And** принимает `plan.DAG` struct (НЕ `map[string][]string`)

**And** пустой DAG → пустой результат
**And** нет зависимых → пустой результат

**And** тест: diamond DAG (A→B, A→C, B→D, C→D), skip A → cascade [B, C, D]
**And** тест: linear chain (A→B→C→D), skip B → cascade [C, D]
**And** тест: independent epic → empty cascade

**Prerequisites:** Нет

**Technical Notes:**
- Файлы: `plan/cascade.go` (новый), `plan/cascade_test.go` (новый)
- dag.DependsOn: epicID → []prerequisite IDs
- BFS через reverse edges для нахождения всех downstream зависимых
- Est: +40 production LOC, +60 test LOC

**Test Design:**
- **Priority:** P0
- **Test Level:** Unit
- **Scenarios:** 8 сценариев — table-driven: diamond DAG skip A→{B,C,D}, linear chain skip B→{C,D}, independent→empty, empty DAG→empty, no dependents→empty, failed epic NOT in result, cyclic DAG→no infinite loop (visited set), large fan-out 10 children
- **Mocks:** Нет (pure function, constructed plan.DAG structs; helper `buildDAG(edges)`)
- **Risk Links:** R-009

---

### Story 25.2: Cascade Skip Integration в Wave Loop

As a ralph operator,
I want cascade-skipped epics to be automatically excluded from execution,
So that resources are not wasted on epics missing failed dependencies.

**Acceptance Criteria:**

**Given** эпик skip в wave loop
**When** waveEnd block processing
**Then** CascadeSkip(dag, epicID) вызывается для каждого skipped эпика

**And** для каждого cascaded: waveResults[cID] = "skipped-cascade"

**And** log: "[cascade] skip %s because %s skipped"

**And** cascaded эпики пропускаются в последующих волнах (check waveResults перед execution)

**And** cascaded = temporary (R-2): status "skipped-cascade" в state, не "failed"

**And** тест: mock RunnerFn fails epic → dependent epics auto-skipped across waves

**Prerequisites:** Story 25.1 (CascadeSkip)

**Technical Notes:**
- Файлы: `cmd/ralph/plan.go` (waveEnd block, строка ~754)
- Проверка waveResults перед запуском каждого эпика в волне
- "skipped-cascade" статус в EpicState для resume
- Est: +30 production LOC, +50 test LOC

**Test Design:**
- **Priority:** P0
- **Test Level:** Integration
- **Scenarios:** 5 сценариев — skipped epic→dependents auto-skipped, cascade across waves, log "[cascade] skip", independent NOT affected, status "skipped-cascade" в state
- **Mocks:** Mock RunnerFn (one fails, rest succeed), constructed DAG; epic plan fixture с depends_on
- **Risk Links:** R-009

---

### Story 25.3: GenWave Retry + Exponential Backoff

As a ralph operator,
I want GenWave to retry on transient errors with backoff,
So that API timeouts don't kill the entire interleaved run (F-3).

**Acceptance Criteria:**

**Given** genWave() вызывается в runInterleaved
**When** genWave fails (API timeout, rate limit)
**Then** retry до opts.MaxRetries (default 1 = без retry)

**And** exponential backoff: 1s, 2s, 4s...

**And** log: "[wave-%d] GenWave retry %d/%d, backoff %v"

**And** при финальном fail → return error (как раньше)

**And** тест: mock genWave fails 1x then succeeds → retry works, all retries fail → error returned

**Prerequisites:** Нет

**Technical Notes:**
- Файлы: `cmd/ralph/plan.go` (строка ~673, genWave call)
- `time.Duration(1<<uint(attempt-1)) * time.Second` для backoff
- MaxRetries переиспользуется (PlanMaxRetries). Separate field = Phase 2.
- Est: +30 production LOC, +50 test LOC

**Test Design:**
- **Priority:** P1
- **Test Level:** Unit
- **Scenarios:** 5 сценариев — GenWave fails 1x then succeeds, all retries fail→error, exponential backoff 1s/2s/4s (trackingSleep), MaxRetries=1→immediate error, log "GenWave retry X/Y"
- **Mocks:** Mock genWave (fail sequence), trackingSleep (вместо real time.Sleep)
- **Risk Links:** R-010

---

### Story 25.4: Tail Replan + Wave Loop Restructure (M-5)

As a ralph operator,
I want the system to regenerate all remaining waves when epic regen fails,
So that the plan adapts to discovered problems (Step 4, M-5).

**Acceptance Criteria:**

**Given** cascade-skipped эпики + !tailReplanDone + tailAttempt < TailReplanMax
**When** tail replan triggered
**Then** runTailReplan вызывается с: epic-plan data, completed epics, failed epics, failure reasons, learnings, code state

**And** session.Execute с cfg.RegenModel и replan.md prompt

**And** output: новый epic-plan markdown, parseable by ParseEpicPlan

**And** rebuild: waves = TopoSort(new DAG), epicNumber rebuilt, stale cached files удалены

**And** tailReplanDone = true (max 1 per run, default TailReplanMax=1)

**And** wave loop обёрнут в outer loop: `for tailAttempt < cfg.TailReplanMax+1`

**And** prompt replan.md содержит: текущий epic-plan, completed/failed эпики, причины провала, learnings, code state

**And** тесты: mock wave failure → trigger tail replan → rebuild waves, tail replan fail → break

**Prerequisites:** Story 25.2 (cascade skip integration), Story 22.1 (TailReplanMax, RegenModel config)

**Technical Notes:**
- Файлы: `cmd/ralph/plan.go` (runTailReplan function + wave loop restructure, строки 612-785), `runner/prompts/replan.md` (новый, ~60 LOC)
- runTailReplan — unexported в cmd/ralph/plan.go (wave loop level, dependency direction)
- Outer loop pattern: inner loop = existing wave loop, outer = tail replan retry
- os.Remove для stale cached epic files
- Est: +130 production LOC, +150 test LOC

**Test Design:**
- **Priority:** P1
- **Test Level:** Integration
- **Scenarios:** 8 сценариев — wave failure triggers tail replan, rebuilds waves через TopoSort, tailReplanDone prevents second replan, replan fail→break, outer+inner loop restart, prompt содержит failure context, ParseEpicPlan on regen output, stale cached files removed
- **Mocks:** Mock session (self-reexec для replan), mock RunnerFn, trackingSleep; replan.md prompt template
- **Risk Links:** R-011

---

### Story 25.5: Step 5 Halt + Diagnostic Bundle + Human Gate + TaskEscalation Persistence

As a ralph operator,
I want the system to STOP and call for human help when all automatic recovery steps fail,
So that no task is ever skipped and I get full diagnostic information to make a decision (R-2: skip запрещён).

**Acceptance Criteria:**

**Given** лестница полностью исчерпана (Steps 0-4 не помогли: epicRegenCount >= 1 + tailReplanDone)
**When** Step 5 fires
**Then** собирается diagnostic bundle: task text, verify output, LEARNINGS excerpt, escalation history (какие ступени пройдены, результаты каждой)

**And** CascadeSkip BFS вызывается для ИНФОРМАЦИИ: показать человеку список эпиков которые будут затронуты, НЕ для автоматического пропуска

**And** Interactive mode: emergency gate "Все автоматические способы исчерпаны. Диагностика: [bundle]. Затронутые эпики: [список]. Что делать? [R]etry / [E]dit task / [S]top run"

**And** Non-interactive mode: сохранить diagnostic bundle в `.ralph/escalation-halt.json` → остановить run с exit code и сообщением "Escalation exhausted for task: <name>. See .ralph/escalation-halt.json"

**And** `escalationHalt` action (НЕ `escalationSkip`) — задача НИКОГДА не пропускается

**Given** ralph crash во время escalation
**When** ralph restarts
**Then** TaskEscalation state recovered — WasRewritten, ErrorInjectionRetries не потеряны

**And** persistence: `.ralph/escalation-state.json` (marshal TaskEscalation per-task map)

**And** минимум: WasRewritten и ErrorInjectionRetries → предотвращает двойной Step 1 после crash

**And** тесты: verify halt triggered (не skip!), diagnostic bundle content, gate prompt в interactive, exit в non-interactive, crash → restart → state recovered

**Prerequisites:** Story 25.2 (cascade integration для диагностики), Story 24.5 (handleEpicRegen counters)

**Technical Notes:**
- Файлы: `runner/runner.go` (Step 5 halt logic), `runner/escalation.go` (escalationHalt, diagnostic bundle builder), `.ralph/escalation-halt.json` + `.ralph/escalation-state.json` (persistence), тесты
- `escalationSkip` переименован в `escalationHalt` (уже сделано в этом change proposal)
- CascadeSkip BFS используется для диагностики, не для пропуска
- Interactive gate: аналогично существующим emergency gates в runner.go
- Non-interactive: return fmt.Errorf("runner: escalation exhausted: %s", taskName)
- Est: +60 production LOC, +80 test LOC

**Test Design:**
- **Priority:** P0
- **Test Level:** Unit + Integration
- **Scenarios:** 10 сценариев — Step 5 returns escalationHalt (не skip), diagnostic bundle содержит task+verify+history, CascadeSkip показывает affected epics (не пропускает), interactive gate prompt содержит R/E/S options, non-interactive saves JSON и returns error, persistence marshal/unmarshal roundtrip, missing file→empty state, crash recovery WasRewritten preserved, retry after gate→restarts ladder, stop after gate→clean exit
- **Mocks:** t.TempDir() для JSON persistence, mock gate prompt; escalation-halt.json fixture
- **Risk Links:** R-012, R-002

---

## FR Coverage Matrix

| FR | Требование | Story | Статус |
|----|-----------|-------|--------|
| F-1 | Cascade skip (BFS по DAG) | 25.1, 25.2 | Covered |
| F-2 | verify_command | 22.5 | Covered |
| F-3 | GenWave retry + backoff | 25.3 | Covered |
| F-4 | BLOCKER marker | 22.6 | Covered |
| F-5 | progressFiles | 22.2 | Covered |
| F-6 | Stuck detection refactor | 22.3 | Covered |
| F-7 | Skip resume при stuck | 22.4 | Covered |
| F-8 | Crash detection | 22.4 | Covered |
| F-9 | Step 0: Haiku diagnostic | 24.2, 24.3 | Covered |
| F-10 | Step 1: Error injection | 23.1 | Covered |
| F-11 | Step 2: Haiku rewrite | 23.2, 23.3 | Covered |
| F-12 | Step 3: Epic regen | 24.4, 24.5 | Covered |
| F-13 | Step 4: Tail replan | 25.4 | Covered |
| F-14 | Step 5: Halt + human gate (NO skip) | 25.5 | Covered |
| F-15 | M-1: continue reset | 24.3 | Covered |
| F-16 | M-2: wasRewritten fast path | 23.6 | Covered |
| F-17 | M-3: BLOCKER fast path | 22.6, 23.6 | Covered |
| F-18 | M-4: Truncate verify output | 22.5 | Covered |
| F-19 | M-5: Wave loop restructure | 25.4 | Covered |
| F-20 | SPINNING trigger | 23.5 | Covered |
| F-21 | GatesEnabled interaction | 23.5 | Covered |
| F-22 | Model fallback | 24.6 | Covered |
| F-23 | TaskEscalation persistence | 25.5 | Covered |

**Coverage: 23/23 FR — 100%**

---

## Summary

### Итоговая структура

| Epic | Stories | Production LOC | Test LOC |
|------|---------|---------------|----------|
| 22: Foundation | 7 | ~240 | ~340 |
| 23: Stuck Recovery | 6 | ~220 | ~330 |
| 24: Smart Diagnosis + Regen | 6 | ~255 | ~360 |
| 25: Cascade Safety + Replan | 5 | ~280 | ~380 |
| **Итого** | **24** | **~995** | **~1410** |

### Качественная валидация

1. **User Value:** Каждый эпик доставляет инкрементальную ценность — от объективной верификации (22) до полной защиты DAG (25)
2. **Completeness:** Все 23 FR покрыты stories с AC в Given/When/Then
3. **Technical Soundness:** Stories следуют architecture decisions (R-1..R-6, С-1..С-5, M-1..M-5)
4. **Implementation Ready:** Каждая story содержит файлы, строки, AC, prerequisites, technical notes
5. **Story Sizing:** Каждая story = 1 focused dev session (~30-130 LOC production)
6. **Dependencies:** Линейная цепочка Epic 22→23→24→25, внутри эпиков — чёткие prerequisites

### Deferred (Phase 3)

- Tiered review (С-5/P-09/P-15)
- Rollback mechanism (verify_command delta comparison)
- Escalation metrics в RunMetrics
- Reference patching (proactive, между волнами)

---

_For implementation: Use the `create-story` workflow to generate individual story implementation plans from this epic breakdown._
