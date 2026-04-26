# Epic 29 — Environment Auto-Fix Pipeline

**Status:** drafted
**Author:** Степан
**Date:** 2026-04-26
**Priority:** HIGH
**Stack-agnostic env-fix: любой стек, любое состояние worktree.**

---

## User Value

Ralph корректно обрабатывает env-issues (отсутствующие пакеты, инструменты, сервисы) для **любого технологического стека** (Node.js, Python, Go, Rust, JVM, Ruby, .NET, mobile, cloud CLIs, databases, Docker, Kubernetes), не зацикливается на бесполезных retry, не теряет прогресс Claude между переключениями задач.

После закрытия эпика:
- env-fix запускается **всегда** при exit=1 без коммита, независимо от состояния worktree (FR1).
- Грязный worktree сохраняется через `git stash` перед env-fix-task и восстанавливается после (FR2).
- Claude эмитит `ENV_SETUP:` / `ENV_BLOCKED:` сигналы для любого стека (FR3).
- 7 универсальных паттернов покрывают категории ошибок: missing_tool, missing_module, service_down, auth_or_permission, disk_full, port_in_use, memory_exhausted (FR4).
- LLM fallback (Haiku) ловит env-issues, не пойманные ни промптом, ни паттернами (FR5).

---

## PRD Coverage

| FR | Story | Severity | Bug ID |
|---|---|---|---|
| FR1 | 29-1 | HIGH | E-1a |
| FR2 | 29-4 | HIGH | E-1b |
| FR3 | 29-2 | MEDIUM | E-2a |
| FR4 | 29-3 | MEDIUM | E-2b |
| FR5 | 29-5 | MEDIUM | E-2c |

**Tech-spec source:** `docs/analysis/2026-04-21-codelearnplatform-bugs-report.md` секции «E-1» и «E-2».

---

## Architecture Context

**Затрагиваемые модули:**
- `runner/runner.go:1621-1681` — env-check entry point (`checkEnvRecovery`)
- `runner/env_detect.go:30-36` — `DefaultEnvPatterns`
- `runner/prompts/execute.md` — execute prompt with ENV_SETUP/ENV_BLOCKED conventions
- `runner/git.go` (NEW методы `Stash`/`StashPop`) — git stash/pop infrastructure
- `runner/diagnostic.go` (USE) — Haiku call для LLM fallback

**Существующие инварианты (НЕ ломать):**
- Epic 26 (Environment Auto-Recovery) `checkEnvRecovery` 3-priority architecture: `ENV_BLOCKED` → halt, `ENV_SETUP` → fix-task insert, JSONL pattern → fix-task insert
- `InsertTaskBefore` API из Epic 26
- Telemetry events: `[env-recovery]` log namespace, `EnvFixesTotal` метрика

**Naming convention** (per `.claude/rules/code-quality-patterns.md` + Story 28-7 v2.25):
- Per-task counters: camelCase + `ForTask` suffix (`envFixCallsForTask`)
- Run-level metrics: PascalCase + `Total`/`Halts` (`EnvFixCallsTotal`, `EnvFallbackHalts`)

---

## Story Dependency Graph

```
Level 0 (foundation):
  29-1 (E-1a)  ←── independent
  29-2 (E-2a)  ←── independent
  29-3 (E-2b)  ←── independent

Level 1 (extensions):
  29-4 (E-1b)  ←── depends on 29-1 (extends env-fix flow with stash)
  29-5 (E-2c)  ←── depends on 29-2 (prompt) + 29-3 (patterns)
```

Stories 29-1, 29-2, 29-3 могут реализовываться параллельно через agent-teams. После их merge — 29-4 и 29-5.

---

## Stories

### Story 29-1: env-fix triggered on dirty worktree (E-1a)

**Status:** drafted
**Severity:** HIGH
**Estimate:** ~1 час
**Dependencies:** —

#### User Story

As a Ralph user,
I want env-fix mechanism to trigger on dirty worktree (not only clean state),
So that когда Claude уже изменил файлы перед обнаружением missing dependency, Ralph не уходит в бесполезный retry-цикл, а корректно генерирует env-fix-task.

#### Acceptance Criteria

**AC-1:** Условие `!worktreeChanged` снято из `runner/runner.go:1621-1681`. Env-check вызывается **всегда** после `exit=1` без коммита.

**AC-2:** Если env-check вернул `envHandled=true` (Priority 1/2/3 сработал) — runner пропускает stuck detection, идёт в env-fix flow.

**AC-3:** Если env-check вернул `envHandled=false` — runner идёт в существующую stuck detection логику (worktreeChanged → "progress detected", иначе → "no progress detected").

**AC-4:** Doc-comment на функции вокруг entry-point обновлён: «env-check works for any stack/state, not just clean worktree».

**AC-5 — главный регрессионный тест:** `TestRunner_EnvRecovery_DirtyWorktree_ENV_BLOCKED`:
- Setup: грязный worktree (3+ M файла) + execute exit=1 + ENV_BLOCKED в stdout.
- Assert: `[env-recovery]` log emitted, halt с правильным sentinel.

**AC-6:** `TestRunner_EnvRecovery_DirtyWorktree_ENV_SETUP`:
- Setup: грязный worktree + execute exit=1 + ENV_SETUP signal.
- Assert: fix-task inserted в sprint-tasks.md ПЕРЕД текущей задачей через `InsertTaskBefore`.

**AC-7:** `TestRunner_EnvRecovery_DirtyWorktree_JSONLPattern`:
- Setup: грязный worktree + `command not found` в JSONL.
- Assert: fix-task inserted.

**AC-8 — regression:** `TestRunner_EnvRecovery_CleanWorktree_StillWorks` — чистое дерево + любой signal → env-check работает (защита existing path).

**AC-9 — no false positive:** `TestRunner_EnvRecovery_NoEnvIssue_NoFalsePositive` — грязное дерево, нет env-signal → env-check возвращает false, normal stuck detection.

**AC-10:** `go build ./...`, `go vet ./...`, `go test ./...` — все 8 пакетов PASS.

#### Tasks / Subtasks

- [ ] **T1:** Найти существующий код вокруг `checkEnvRecovery` через grep по `!worktreeChanged` или `runner/runner.go:1637`.
- [ ] **T2:** Реструктурировать if-else: `envHandled := r.checkEnvRecovery(...)` ВСЕГДА; затем if/else на `envHandled` → skip stuck detection, иначе → существующая stuck logic.
- [ ] **T3:** Обновить doc-comment.
- [ ] **T4:** Добавить 5 тестов (AC-5..AC-9) — таблично или отдельными `Test*` функциями.
- [ ] **T5:** `go build/vet/test` зелёные.
- [ ] **T6:** Update story file: Status: review, Dev Agent Record + File List.

#### Dev Notes

**Production code change:** ~10-15 строк (изменение if-else вокруг существующего вызова).
**Tests:** ~5 новых тестов (~80-120 строк).

**Связь с E-1b (29-4):** E-1a снимает блок «env-check недостижим». E-1b добавит git stash для случаев конфликта между fix-task и грязным worktree. **E-1a и E-1b независимы**, E-1a решает 95% случаев самостоятельно.

**Связь с E-2 (29-2/29-3):** E-1a снимает архитектурный блок, но эффективность Priority 3 зависит от полноты `DefaultEnvPatterns`. E-2 расширяет паттерны.

---

### Story 29-2: stack-agnostic ENV_SETUP/ENV_BLOCKED conventions in execute.md (E-2a)

**Status:** drafted
**Severity:** MEDIUM
**Estimate:** ~30 минут
**Dependencies:** —

#### User Story

As a Ralph user working on any technology stack (Python, Go, Rust, JVM, cloud, mobile),
I want Claude to consistently emit `ENV_SETUP:` or `ENV_BLOCKED:` signals when encountering environment issues,
So that env-fix mechanism kicks in regardless of stack-specific error format.

#### Acceptance Criteria

**AC-1:** В `runner/prompts/execute.md` добавлена секция «Environment Issues — Reporting Convention» с дословным текстом из `docs/analysis/2026-04-21-codelearnplatform-bugs-report.md` секция «E-2a».

**AC-2:** Секция содержит:
- Описание когда эмитить `ENV_SETUP: <description>` + `FIX: <command>` (resolvable, separate task needed)
- Описание когда эмитить `ENV_BLOCKED: <description>` (unrecoverable, requires human)
- Перечисление поддерживаемых стеков: Node.js, Python, Go, Rust, JVM, Ruby, .NET, mobile (iOS/Android), cloud CLIs (AWS/GCP/Azure), databases, Docker, Kubernetes
- Запрет «work around environment issues by modifying code»

**AC-3:** `TestExecutePrompt_HasEnvSetupConvention` — substring `ENV_SETUP:` присутствует в `executePrompt` (embed).

**AC-4:** `TestExecutePrompt_HasEnvBlockedConvention` — substring `ENV_BLOCKED:` присутствует.

**AC-5:** `TestExecutePrompt_StackAgnosticInstruction` — substring `any stack/language/tool` или эквивалент.

**AC-6:** `TestExecutePrompt_ListsMultipleStacks` — substring count для упомянутых стеков ≥ 5 (например `Python|Go|Rust|JVM|Ruby` count ≥ 5).

**AC-7:** Snapshot guard: размер `executePrompt` после изменения не превысил `15 KB` (защита от drift'а).

**AC-8:** `go build ./...`, `go vet ./...`, `go test ./runner/...` — PASS.

#### Tasks / Subtasks

- [ ] **T1:** Прочитать текущий `runner/prompts/execute.md`.
- [ ] **T2:** Добавить секцию «Environment Issues — Reporting Convention» (порядка ~25 строк) в подходящее место (после общих инструкций, до конкретных шагов).
- [ ] **T3:** Embed автоматически захватывает изменения (через `//go:embed prompts/execute.md`).
- [ ] **T4:** Добавить 4-5 substring-тестов в `runner/prompt_test.go`.
- [ ] **T5:** `go build/vet/test` зелёные.

#### Dev Notes

**Production code change:** только `runner/prompts/execute.md` (~25 строк дописать).
**Tests:** 4-5 substring tests (~50 строк).

**Embed pattern reference:** Story 28-5 (`runner/prompts/formatter.md`).

**Stack-agnostic by design:** инструкция модели работает для любого стека, который Claude понимает. Это primary defense — модель знает Python/Go/Rust лучше любого регекса.

---

### Story 29-3: 7 universal env-patterns (E-2b)

**Status:** drafted
**Severity:** MEDIUM
**Estimate:** ~2 часа
**Dependencies:** —

#### User Story

As a Ralph user working on any stack,
I want JSONL env-pattern detection to recognize categories of errors (tool/module/service/auth/disk/port/memory) instead of stack-specific phrases,
So that env-fix Priority 3 fallback works for Python, Go, Rust, JVM, cloud CLIs (not only Node.js).

#### Acceptance Criteria

**AC-1:** `runner/env_detect.go:30-36` `DefaultEnvPatterns` заменён на 7 универсальных паттернов из `docs/analysis/2026-04-21-codelearnplatform-bugs-report.md` секция «E-2b». Категории:

1. `missing_tool` — universal tool not found (`<exe>: command not found`)
2. `missing_module` — Python `No module named` / Node `cannot find module` / Go `cannot find package` / Rust `can't find crate`
3. `service_down` — `ECONNREFUSED|connection refused|cannot connect to`
4. `auth_or_permission` — `401|403|access denied|permission denied|EACCES|publickey`
5. `disk_full` — `ENOSPC|no space left`
6. `port_in_use` — `EADDRINUSE|address already in use|port .* already`
7. `memory_exhausted` — `out of memory|OOM|cannot allocate memory|JavaScript heap out of memory`

**AC-2:** Старые Node-специфичные паттерны удалены: `Cannot find module` (объединён в universal module), `node_modules.*not found` (объединён), `not generated` (переходит в Priority 1/2 через E-2a промпт).

**AC-3 — главный табличный тест:** `TestDetectEnvIssues_UniversalPatterns` с **≥30 кейсами**, покрывающими все 7 категорий и **≥5 стеков**:
- `pnpm: command not found` → `missing_tool`
- `aws: command not found` → `missing_tool`
- `pip: command not found` → `missing_tool`
- `cargo: command not found` → `missing_tool`
- `kubectl: command not found` → `missing_tool`
- `ModuleNotFoundError: No module named 'foo'` → `missing_module`
- `cannot find package "foo" in ...` → `missing_module`
- `error[E0463]: can't find crate for X` → `missing_module`
- `Cannot find module 'X'` → `missing_module`
- `ECONNREFUSED 127.0.0.1:5432` → `service_down`
- `MongoNetworkError: connection refused` → `service_down`
- `psql: error: connection to server ... refused` → `service_down`
- `npm ERR! 401 Unauthorized` → `auth_or_permission`
- `An error occurred (AccessDenied)` → `auth_or_permission`
- `Permission denied (publickey)` → `auth_or_permission`
- `EACCES: permission denied` → `auth_or_permission`
- `ENOSPC: no space left on device` → `disk_full`
- `EADDRINUSE: address already in use 0.0.0.0:8080` → `port_in_use`
- `JavaScript heap out of memory` → `memory_exhausted`
- ≥11 других подобных.

**AC-4:** `TestDetectEnvIssues_NoFalsePositive` — 5+ кейсов non-env errors (`SyntaxError`, `TypeError`, `assertion failed`, `expected X got Y`, `index out of range`) → не матчится.

**AC-5:** `TestDetectEnvIssues_PatternOrder` — специфичные категории не перехватываются общими (например `EACCES` matches `auth_or_permission`, не `missing_tool`).

**AC-6:** Doc-comment `DefaultEnvPatterns` обновлён: «7 universal patterns covering categories of errors (tool/module/service/auth/disk/port/memory). Stack-specific patterns deliberately removed in favor of E-2a prompt convention».

**AC-7:** `go build ./...`, `go vet ./...`, `go test ./runner/...` — PASS.

#### Tasks / Subtasks

- [ ] **T1:** Прочитать текущий `runner/env_detect.go` + `runner/env_detect_test.go`.
- [ ] **T2:** Заменить `DefaultEnvPatterns` 7 новыми паттернами (точные регексы из bug-report).
- [ ] **T3:** Обновить doc-comment.
- [ ] **T4:** Реализовать `TestDetectEnvIssues_UniversalPatterns` табличный (~30 кейсов).
- [ ] **T5:** `TestDetectEnvIssues_NoFalsePositive` (~5 кейсов).
- [ ] **T6:** `TestDetectEnvIssues_PatternOrder` (~5 кейсов проверки приоритета).
- [ ] **T7:** Удалить устаревшие тесты на старые Node-специфичные паттерны (если они зацепляются на старые регексы).
- [ ] **T8:** `go build/vet/test` зелёные.

#### Dev Notes

**Production code change:** ~30 строк (замена существующих 5 паттернов на 7 новых).
**Tests:** ~150-200 строк.

**Связь с E-2a (29-2):** E-2a — primary defense через инструкцию модели. E-2b — safety net когда модель «забыла» эмитить сигнал. **E-2a и E-2b независимы**, рекомендуется делать оба сразу.

---

### Story 29-4: git stash/pop infrastructure for env-fix (E-1b)

**Status:** drafted
**Severity:** HIGH
**Estimate:** ~4-6 часов
**Dependencies:** 29-1 (E-1a) — extends env-fix flow

#### User Story

As a Ralph user with potentially conflicting in-flight changes (Claude wrote partial fix when env-issue surfaced),
I want env-fix-task to run on a clean worktree (Claude's progress safely stashed),
So that fix-task (e.g. `pnpm install eslint`) doesn't corrupt my in-flight work, and Claude returns to original task with both progress AND tool installed.

#### Acceptance Criteria

**AC-1:** Новый Git API: `Git.Stash(ctx, message string) (stashRef string, err error)` и `Git.StashPop(ctx, stashRef string) error`. Размещение: `runner/git.go`.

**AC-2:** `Git.Stash`:
- Проверяет worktree dirty через `git status --porcelain`. Если clean — возвращает `("", nil)` (no-op).
- Иначе — `git stash push -m "ralph env-fix: <task hash>" --include-untracked`.
- Возвращает stash ref (например `stash@{0}`) и nil.
- Wrapped error: `fmt.Errorf("runner: git stash: %w", err)`.

**AC-3:** `Git.StashPop`:
- Если stashRef пустой — no-op (no stash made).
- Иначе — `git stash pop <stashRef>`.
- Если pop failed (merge conflict) — возвращает `ErrStashPopConflict` (новый sentinel в `config/errors.go`).

**AC-4:** Новое поле `EnvFixStashRef string` в `TaskEscalation` (`runner/escalation.go`).

**AC-5:** В `checkEnvRecovery` (Priority 2/3) — перед вызовом `InsertTaskBefore`:
- Вызвать `Git.Stash` → сохранить ref в `taskEsc.EnvFixStashRef`.
- Лог `[env-recovery] worktree stashed before env-fix` с stash ref.

**AC-6:** В `runner.Execute` после успешного завершения env-fix-task (commit detected) — вызвать `Git.StashPop(taskEsc.EnvFixStashRef)`:
- Если успех — лог `[env-recovery] worktree restored after env-fix`.
- Если `ErrStashPopConflict` — лог `[env-recovery] stash pop conflict, original task halted`, halt задачу с явным сигналом.

**AC-7:** `TestGit_Stash_DirtyWorktree_CreatesStash` — реальный git тест, dirty worktree, после Stash — `git stash list` показывает 1 entry.

**AC-8:** `TestGit_Stash_CleanWorktree_NoOp` — clean worktree, Stash возвращает `("", nil)`, `git stash list` пустой.

**AC-9:** `TestGit_StashPop_RestoresWorktree` — после Stash + StashPop — worktree вернулся к pre-Stash состоянию (по `git diff`).

**AC-10:** `TestGit_StashPop_Conflict_ReturnsSentinel` — искусственный конфликт (тот же файл изменён в env-fix-task) → `errors.Is(err, config.ErrStashPopConflict)`.

**AC-11:** Integration: `TestRunner_EnvRecovery_DirtyWorktree_StashAndRestore` — грязный worktree + ENV_SETUP → fix-task → commit → restore worktree без потерь.

**AC-12:** Integration: `TestRunner_EnvRecovery_DirtyWorktree_StashPopConflict_Halt` — конфликт при pop → halt с явным error message.

**AC-13:** `go build ./...`, `go vet ./...`, `go test ./...` — PASS.

#### Tasks / Subtasks

- [ ] **T1:** Добавить `Git.Stash` + `Git.StashPop` в `runner/git.go` (с моком в `testutil`).
- [ ] **T2:** Добавить sentinel `ErrStashPopConflict` в `config/errors.go`.
- [ ] **T3:** Добавить `EnvFixStashRef string` в `TaskEscalation`.
- [ ] **T4:** В `checkEnvRecovery` — Stash перед `InsertTaskBefore` (для Priority 2 + 3).
- [ ] **T5:** В `runner.Execute` — StashPop после env-fix-task commit.
- [ ] **T6:** Тесты `TestGit_Stash_*` (4 unit).
- [ ] **T7:** Integration тесты `TestRunner_EnvRecovery_DirtyWorktree_*` (2 integration).
- [ ] **T8:** `go build/vet/test` зелёные.

#### Dev Notes

**Production code change:** ~80-100 строк (~30 stash API + ~20 escalation field + ~30 wiring в Execute).
**Tests:** ~150-200 строк (4 unit + 2 integration).

**Связь с 29-1:** Эта story depends on 29-1 потому что 29-4 расширяет уже существующий env-fix flow (без 29-1 env-fix не запустится на dirty worktree, и stash будет no-op).

**Edge case (документировать в Dev Notes):** Если env-fix-task failed (не сделал commit) — stash остаётся на месте, runner halt'ит задачу. Пользователь должен вручную `git stash pop` или `git stash drop`. Этот случай редкий (env-fix-task должен быть тривиальным), но документируется.

**Triggers from production:** изначально E-1b был backlog story, переведён в active по требованию пользователя «добить все волны».

---

### Story 29-5: LLM fallback for unrecognized env-issues (E-2c)

**Status:** drafted
**Severity:** MEDIUM
**Estimate:** ~3-4 часа
**Dependencies:** 29-2 (E-2a — promised signal), 29-3 (E-2b — patterns first layer)

#### User Story

As a Ralph user encountering env-issues that don't match the universal patterns AND that Claude forgot to signal explicitly,
I want a Haiku-based fallback to analyze stdout/stderr and detect env-issues automatically,
So that Ralph doesn't waste budget on retry-loops for missing tools that nobody anticipated.

#### Acceptance Criteria

**AC-1:** Новая функция `runEnvFallbackDiagnostic(ctx context.Context, rc RunConfig, raw string, log *RunLogger) (envIssue *DetectedEnvIssue, err error)` в `runner/env_detect.go` или `runner/runner.go`.

**AC-2:** Использует `cfg.DiagnosticModel` (Haiku reuse, как в Story 28-5 formatter).

**AC-3:** `opts.AllowedTools = "Read"` (только чтение, без записи и Bash).

**AC-4:** Промпт fallback в `runner/prompts/env-fallback.md`:
- Embed через `//go:embed prompts/env-fallback.md`
- Запросить: «is this stdout/stderr describing an environment issue? if yes: emit `ENV_SETUP: <description>` + `FIX: <command>`. If no, emit `NO_ENV_ISSUE`.»
- Дословный пример формата ответа.

**AC-5:** Caller в `checkEnvRecovery`: после Priority 1 (ENV_BLOCKED) + Priority 2 (ENV_SETUP) + Priority 3 (DefaultEnvPatterns) — если ни один не сработал, вызвать **Priority 4: LLM fallback**.

**AC-6:** Конфиг лимита: `cfg.EnvFallbackCallLimit int` (default 1, аналог `FormatterCallLimit` в Story 28-7). Если лимит превышен — пропустить fallback.

**AC-7:** Метрика `EnvFallbackCallsTotal` + `EnvFallbackHalts` в `RunMetrics` (наследует pattern из Story 28-8).

**AC-8:** `RecordEnvFallbackCall(success bool)` — nil-safe entry point для вызова из caller'а.

**AC-9:** Per-task counter `envFallbackCallsForTask` рядом с другими (Story 28-7 naming convention v2.25).

**AC-10:** `TestRunEnvFallbackDiagnostic_DetectsEnvIssue` — happy path (mock Claude → "ENV_SETUP: poetry not found").

**AC-11:** `TestRunEnvFallbackDiagnostic_NoEnvIssue` — mock Claude → "NO_ENV_ISSUE" → возвращает `(nil, nil)`.

**AC-12:** `TestRunEnvFallbackDiagnostic_AllowedToolsRestricted` — `opts.AllowedTools == "Read"` exact equality (защита от регрессии).

**AC-13:** `TestEnvFallbackPrompt_StructuralAnchors` — substrings `ENV_SETUP:`, `NO_ENV_ISSUE`, snapshot guard.

**AC-14:** Integration `TestRunner_EnvRecovery_LLMFallback_TriggersFixTask` — ни одна из 3 priorities не сработала, fallback нашёл issue → fix-task вставлен.

**AC-15:** Integration `TestRunner_EnvRecovery_LLMFallback_LimitReached` — попытка #2 пропускается, лог `[env-recovery] fallback call limit reached`.

**AC-16:** `go build ./...`, `go vet ./...`, `go test ./...` — PASS.

#### Tasks / Subtasks

- [ ] **T1:** Создать `runner/prompts/env-fallback.md` с точным промптом.
- [ ] **T2:** Embed: `//go:embed prompts/env-fallback.md`.
- [ ] **T3:** Реализовать `runEnvFallbackDiagnostic` (приватная функция).
- [ ] **T4:** Расширить `checkEnvRecovery` Priority 4 веткой.
- [ ] **T5:** Добавить `EnvFallbackCallLimit` в `config/config.go` (default 1) + Validate.
- [ ] **T6:** Добавить `EnvFallbackCallsTotal`, `EnvFallbackHalts`, `RecordEnvFallbackCall` в `runner/metrics.go`.
- [ ] **T7:** Per-task counter `envFallbackCallsForTask` в `runner.Execute`.
- [ ] **T8:** Тесты unit (AC-10..AC-13) + integration (AC-14..AC-15).
- [ ] **T9:** `go build/vet/test` зелёные.

#### Dev Notes

**Production code change:** ~80-120 строк (новая функция + caller + конфиг + метрики).
**Tests:** ~200-250 строк (unit + integration).

**Связь с E-2a (29-2) и E-2b (29-3):** fallback вызывается **только если** обе предыдущие priorities промахнулись. Без 29-2 (instruction для модели) и 29-3 (universal patterns) — fallback срабатывал бы слишком часто, нарушая cost-budget.

**Cost-budget consideration:** Haiku call ~$0.001-0.005 за вызов. Limit=1 защищает от runaway цикла.

**Trigger from production:** изначально E-2c был backlog. Переведён в active по требованию пользователя «добить все».

---

## Order of Implementation

**Параллельная фаза (Level 0):**
- 29-1 (E-1a) — independent, ~1ч
- 29-2 (E-2a) — independent, ~30мин
- 29-3 (E-2b) — independent, ~2ч

**После Level 0 merge (Level 1):**
- 29-4 (E-1b) — depends on 29-1, ~4-6ч
- 29-5 (E-2c) — depends on 29-2, 29-3, ~3-4ч

**Total estimate:** ~11-14 часов работы команды (5 stories через agent-teams pipeline).

---

## Acceptance: Closing Bug Report Items

После закрытия эпика:

| Bug | Status |
|---|---|
| **E-1a** | ✅ Closed by Story 29-1 |
| **E-1b** | ✅ Closed by Story 29-4 |
| **E-2a** | ✅ Closed by Story 29-2 |
| **E-2b** | ✅ Closed by Story 29-3 |
| **E-2c** | ✅ Closed by Story 29-5 |

После merge всех 5 stories: запустить ralph на `E:/Projects/codeLearnPlatform` для smoke-test (E-1 race condition не должен воспроизводиться, env-fix должен работать на любом стеке).
