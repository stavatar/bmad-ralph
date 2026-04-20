# bmad-ralph - Epic Breakdown: Environment Auto-Recovery

**Author:** Степан
**Date:** 2026-03-18
**Source:** tech-spec-env-auto-recovery.md

---

## Overview

Этот документ содержит декомпозицию Epic 26: Environment Auto-Recovery на реализуемые user stories с полными acceptance criteria. Основан на tech-spec `docs/sprint-artifacts/tech-spec-env-auto-recovery.md`, PRD и Architecture.

**Проблема:** Executor (Claude Code сессия) натыкается на проблемы окружения — отсутствующие зависимости, инструменты не в PATH, не запущен codegen, отсутствует .env — и тратит 5-10 attempts впустую. Escalation ladder (Steps 1-5) не помогает, потому что проблема не в задаче, а в окружении.

**Решение:** Новая подсистема Environment Auto-Recovery — перехватывает env-проблемы **до** escalation ladder, генерирует fix-задачу через LLM, вставляет перед текущей задачей, выполняет без review, и ретраит оригинальную задачу.

### Epics Summary

| Epic | Название | Stories | Пользовательская ценность |
|------|----------|---------|---------------------------|
| 26 | Environment Auto-Recovery | 8 | ralph автоматически решает проблемы окружения вместо бесполезной эскалации |

---

## Functional Requirements Inventory

Требования извлечены из tech-spec:

| ID | Требование | Story |
|----|------------|-------|
| TS-1 | Двойное детектирование: парсинг JSONL + executor сигналы ENV_SETUP/ENV_BLOCKED | 26.1, 26.2 |
| TS-2 | JSONL error pattern registry с расширяемым набором паттернов | 26.2 |
| TS-3 | LLM-генерация fix-задачи через replan model с retryEscalationCall | 26.4 |
| TS-4 | Вставка fix-задачи перед текущей в sprint-tasks.md | 26.6 |
| TS-5 | `[skip-review]` маркер — execute без review для env-fix задач | 26.5 |
| TS-6 | Max 2 env-fix на задачу, fallback на escalation ladder | 26.6, 26.7 |
| TS-7 | ENV_BLOCKED → halt/gate (не авто-fix) | 26.7 |
| TS-8 | Dangerous command blacklist для безопасности | 26.8 |
| TS-9 | Execute prompt обновлён: mandatory ENV_SETUP/ENV_BLOCKED protocol | 26.3 |
| TS-10 | Fix-задача содержит audit trail в sprint-tasks.md как `- [x]` | 26.7 |

---

## FR Coverage Map

| FR (PRD) | Покрытие в Epic 26 |
|----------|--------------------|
| FR24 (Gate feedback) | Расширяется: ENV_BLOCKED → human gate |
| FR25 (Knowledge accumulation) | Не затрагивается |
| FR26 (Knowledge injection) | Не затрагивается |
| Новые (TS-1..TS-10) | Полностью покрыты Stories 26.1-26.8 |

---

## Epic 26: Environment Auto-Recovery

**Goal:** ralph автоматически детектирует проблемы окружения (missing deps, tools, codegen) и генерирует fix-задачи, которые устанавливают/настраивают окружение перед ретраем оригинальной задачи — без бесполезного расхода attempts на escalation ladder.

**User Value:** Разработчик получает автоматическое восстановление окружения. Вместо 15+ минут бесполезной диагностики и escalation, ralph сам создаёт и выполняет fix-задачу (npm install, codegen, PATH fix) и ретраит оригинальную задачу.

**Scope:** Interleaved mode (`ralph plan --interleaved`). Standalone `ralph run` — будущая итерация.

**Dependencies:** Escalation ladder (Epics 22-25) — env recovery вызывается ДО stuck detection. LEARNINGS re-read fix (уже сделан).

---

### Story 26.1: ENV_SETUP/ENV_BLOCKED signal protocol + parser

As a ralph runner,
I want to parse ENV_SETUP and ENV_BLOCKED signals from executor output,
So that I can detect environment issues reported by the executor.

**Acceptance Criteria:**

**Given** executor output содержит `[ENV_SETUP: description | fix_command]`
**When** `ParseEnvSetup(output)` вызывается
**Then** возвращается `(description, fixCmd string)` с корректно распарсенными полями

**And** regex `envSetupRE` парсит формат `[ENV_SETUP: description | fix_command]`
**And** regex `envBlockedRE` парсит формат `[ENV_BLOCKED: description]`
**And** pipe `|` внутри description/fixCmd не ломает парсинг (используется первый `|` как разделитель)

**Given** executor output содержит `[ENV_BLOCKED: description]`
**When** `ParseEnvBlocked(output)` вызывается
**Then** возвращается description строка

**Given** executor output не содержит сигналов
**When** парсеры вызываются
**Then** возвращаются пустые строки

**Prerequisites:** Нет (первая story в epic)

**Technical Notes:**
- Файлы: `runner/escalation.go`, `runner/escalation_test.go`
- Паттерн: аналогичен существующему `ParseBlocker` (runner/escalation.go:43)
- Regex стиль: `regexp.MustCompile` на уровне пакета (как `blockerRE`)
- Тесты: valid signal, missing signal, malformed, multiple signals (берём первый), empty fields
- Error wrapping: `fmt.Errorf("runner: parse env: %w", err)`

---

### Story 26.2: JSONL error pattern registry + detector

As a ralph runner,
I want to detect environment issues from Claude session JSONL logs,
So that I can identify env problems even when executor doesn't signal them explicitly.

**Acceptance Criteria:**

**Given** JSONL файл сессии содержит `tool_result` с `is_error: true` и текстом `command not found`
**When** `DetectEnvIssues(jsonlPath)` вызывается
**Then** возвращается `[]EnvIssue` с `Category: "missing_tool"` и правильным `Detail`

**And** `EnvPattern` struct содержит: `Pattern *regexp.Regexp`, `Category string`, `FixTemplate string`
**And** `DefaultEnvPatterns` включает минимум: `command not found`, `Cannot find module`, `ECONNREFUSED`, `not generated`, `node_modules.*not found`
**And** `EnvIssue` struct содержит: `Category`, `Detail`, `FixCmd`, `Count`
**And** дедупликация: одна ошибка 5 раз → 1 EnvIssue с Count=5

**Given** JSONL файл не содержит env-ошибок
**When** `DetectEnvIssues(jsonlPath)` вызывается
**Then** возвращается пустой slice

**Prerequisites:** Нет (независима от 26.1)

**Technical Notes:**
- Файлы: `runner/env_detect.go`, `runner/env_detect_test.go`
- JSONL path: `~/.claude/projects/<project-path-with-dashes>/<SessionID>.jsonl`
- `<project-path-with-dashes>` = `cfg.ProjectRoot` с `/`, `\`, `:` заменёнными на `-`
- JSONL формат: `{sessionId, message: {role, content: [{type: "tool_result", is_error, content}]}}`
- Тесты: каждый паттерн из DefaultEnvPatterns, no match, multiple different errors, dedup
- Registry расширяемый — добавить паттерн = добавить строку в `DefaultEnvPatterns`

---

### Story 26.3: Execute prompt — ENV_SETUP/ENV_BLOCKED mandatory protocol

As a ralph runner,
I want the execute prompt to instruct executor about ENV_SETUP/ENV_BLOCKED signals,
So that executor reports environment issues in a parseable format instead of trying to fix them.

**Acceptance Criteria:**

**Given** execute.md промпт
**When** executor встречает проблему окружения
**Then** промпт содержит секцию "Environment Issues" с обязательным протоколом

**And** правило 6 (999-Rules) изменено: "Do NOT install dependencies YOURSELF — signal [ENV_SETUP] and stop session"
**And** промпт содержит 3 примера ENV_SETUP: missing package, tool not in PATH, codegen not run
**And** промпт содержит 2 примера ENV_BLOCKED: missing secret, service down
**And** промпт содержит инструкцию: "После написания [ENV_SETUP]/[ENV_BLOCKED] — немедленно заверши сессию"

**Prerequisites:** 26.1 (парсеры должны существовать для полноты)

**Technical Notes:**
- Файлы: `runner/prompts/execute.md`, `runner/prompt_test.go`
- Секция добавляется между существующими секциями в execute.md
- Тесты: prompt содержит секцию "Environment Issues", содержит все примеры, правило 6 обновлено
- ENV_SETUP и BLOCKER — взаимоисключающие: ENV_SETUP = окружение сломано но задача корректна, BLOCKER = задача невозможна даже с идеальным окружением

---

### Story 26.4: LLM fix-task generation via replan model

As a ralph runner,
I want to generate fix-task text through LLM (replan model),
So that fix-tasks include full context about what to install, verify, and commit.

**Acceptance Criteria:**

**Given** обнаружена env-issue с category `missing_tool` и detail `pnpm`
**When** `GenerateEnvFixTask(ctx, cfg, envIssue, failedTask)` вызывается
**Then** возвращается текст задачи содержащий: что установить, как проверить, что закоммитить

**And** сгенерированная задача содержит `[skip-review]` маркер
**And** если env issue из JSONL (не из executor signal) — prompt включает raw error text
**And** `retryEscalationCall` (5s backoff) используется для model fallback при API ошибках

**Given** LLM API недоступен
**When** `GenerateEnvFixTask` вызывается
**Then** возвращается ошибка после retry attempts (не паника)

**Prerequisites:** 26.1, 26.2 (нужны EnvIssue и парсеры)

**Technical Notes:**
- Файлы: `runner/escalation.go`, `runner/escalation_test.go`
- Prompt для LLM: описание проблемы + failed task text + env issue details → текст задачи
- Использует существующий `retryEscalationCall` с 5s backoff (Story 24.6)
- Mock тесты: mock LLM returns task text, verify [skip-review] present, verify error context
- Error wrapping: `fmt.Errorf("runner: gen env fix: %w", err)`

---

### Story 26.5: [skip-review] marker — execute without review

As a ralph runner,
I want to skip code review for env-fix tasks,
So that environment setup tasks (npm install, codegen) complete faster without unnecessary review.

**Acceptance Criteria:**

**Given** задача содержит `[skip-review]` в тексте
**When** задача выполняется в execute loop
**Then** после commit detection — review cycle пропускается, задача отмечается done

**And** `HasSkipReview(taskText string) bool` парсит `[skip-review]` в тексте задачи
**And** если no commit после execute — retry как обычно (skip-review не означает skip-commit)
**And** лог содержит `"review skipped"` с reason `"skip-review marker"`

**Given** задача НЕ содержит `[skip-review]`
**When** задача выполняется в execute loop
**Then** ReviewFn вызывается как обычно

**Prerequisites:** Нет (парсер маркера независим)

**Technical Notes:**
- Файлы: `runner/runner.go`, `runner/scan.go`, `runner/runner_test.go`
- `HasSkipReview` добавляется в `runner/scan.go` рядом с существующими парсерами
- В execute loop: check `HasSkipReview` после commit detection, skip `r.ReviewFn(ctx, rc)` call
- Тесты: skip-review task → no ReviewFn called, без маркера → ReviewFn called, no-commit retry works
- `[skip-review]` маркер generic — может использоваться для scaffolding/config-only задач в будущем

---

### Story 26.6: InsertTaskBefore — вставка fix-задачи в sprint-tasks.md

As a ralph runner,
I want to insert a fix-task before the current failing task in sprint-tasks.md,
So that the fix-task executes first, fixing the environment before retrying the original task.

**Acceptance Criteria:**

**Given** sprint-tasks.md содержит `- [ ] original task`
**When** `InsertTaskBefore(tasksFile, beforeTask, newTask)` вызывается
**Then** `- [ ] newTask` вставляется строкой выше `- [ ] beforeTask`

**And** whitespace/indent сохраняется (тот же indent что у beforeTask)
**And** несколько вызовов InsertTaskBefore для одной задачи — каждый вставляет выше (стек)
**And** max 2 env-fix задачи на одну оригинальную задачу (защита от loop)
**And** третий вызов InsertTaskBefore для той же задачи → return error

**Given** beforeTask не найден в файле
**When** `InsertTaskBefore` вызывается
**Then** возвращается ошибка

**Prerequisites:** Нет (pure function для работы с файлом)

**Technical Notes:**
- Файлы: `runner/scan.go`, `runner/scan_test.go`
- Аналог `ReplaceTask` (runner/scan.go:76) — работа со sprint-tasks.md текстом
- Max 2 env-fix: `EnvFixCount int` в `TaskEscalation` struct → персистится в `.ralph/escalation-state.json`
- Тесты: insert before first task, middle task, insert two, insert three → error, task not found
- Error wrapping: `fmt.Errorf("runner: insert task: %w", err)`

---

### Story 26.7: Orchestration — env detection → fix-task → retry (integration)

As a developer using ralph,
I want ralph to automatically detect environment issues, create and execute fix-tasks, and retry the original task,
So that environment problems are resolved without manual intervention or wasted escalation attempts.

**Acceptance Criteria:**

**Given** execute session завершилась с no_commit
**When** `ParseEnvSetup` вернул результат ИЛИ `DetectEnvIssues` нашёл паттерны
**Then** запускается env recovery path: GenerateEnvFixTask → InsertTaskBefore → rescan → execute fix → retry original

**And** env recovery вызывается **ДО** stuck detection (перехватывает раньше escalation ladder)
**And** max 2 env-fix на задачу — после 2й неудачной → fallback на escalation ladder (STUCK)
**And** `ENV_BLOCKED` → если GatesEnabled: human gate → если !GatesEnabled: halt

**And** JSONL path для DetectEnvIssues берётся из session ID
**And** wave state sync: после InsertTaskBefore, ScanTasks при следующем цикле подхватит fix-задачу

**Given** env-fix задача успешно выполнена
**When** оригинальная задача ретраится
**Then** sprint-tasks.md содержит fix-задачу как `- [x]` (audit trail)

**Prerequisites:** 26.1, 26.2, 26.3, 26.4, 26.5, 26.6 (все предыдущие stories)

**Technical Notes:**
- Файлы: `runner/runner.go`, `runner/runner_test.go`, `cmd/ralph/plan.go` (wave state sync)
- Точка вставки: `runner/runner.go:1470-1510` — no_commit detection, ДО STUCK trigger
- Flow: session output → ParseEnvSetup/DetectEnvIssues → env found? → GenerateEnvFixTask → InsertTaskBefore → execute fix → retry
- Integration тесты: env-setup → fix → retry; env-blocked → halt; max 2 → fallback to stuck
- Error wrapping: `fmt.Errorf("runner: env recovery: %w", err)`

---

### Story 26.8: Dangerous command blacklist

As a ralph runner,
I want to block dangerous commands from being auto-executed as env-fix,
So that destructive operations (rm -rf, drop, format) require human approval.

**Acceptance Criteria:**

**Given** fix_command содержит `rm -rf`
**When** `IsDangerousCommand(cmd)` вызывается
**Then** возвращается `true`

**And** blacklist включает: `rm -rf`, `drop`, `--force`, `reset --hard`, `format`, `del /f`, `sudo rm`
**And** если dangerous: лог warning, treat как ENV_BLOCKED (не авто-fix, требует gate/halt)

**Given** fix_command `npm install pnpm`
**When** `IsDangerousCommand(cmd)` вызывается
**Then** возвращается `false`

**Prerequisites:** 26.4 (нужна GenerateEnvFixTask для проверки команд)

**Technical Notes:**
- Файлы: `runner/env_detect.go`, `runner/env_detect_test.go`
- Blacklist как `[]string` с `strings.Contains` проверкой (KISS)
- Тесты: каждая команда из blacklist, safe commands, edge cases (rm -rf внутри строки)
- Error wrapping: не нужен (bool function)

---

## FR Coverage Matrix

| Требование (Tech-Spec) | Epic/Story | Покрытие |
|-------------------------|-----------|----------|
| TS-1: Dual detection (JSONL + executor signals) | 26.1, 26.2, 26.7 | ✅ Полное |
| TS-2: JSONL error pattern registry | 26.2 | ✅ Полное |
| TS-3: LLM fix-task generation | 26.4 | ✅ Полное |
| TS-4: InsertTaskBefore в sprint-tasks.md | 26.6 | ✅ Полное |
| TS-5: [skip-review] маркер | 26.5 | ✅ Полное |
| TS-6: Max 2 env-fix + fallback | 26.6, 26.7 | ✅ Полное |
| TS-7: ENV_BLOCKED → halt/gate | 26.7 | ✅ Полное |
| TS-8: Dangerous command blacklist | 26.8 | ✅ Полное |
| TS-9: Execute prompt protocol | 26.3 | ✅ Полное |
| TS-10: Audit trail в sprint-tasks.md | 26.7 | ✅ Полное |

### Architecture Integration

| Архитектурный аспект | Проверка |
|---------------------|----------|
| Dependency direction: runner → session, config | ✅ Новый код только в runner/ |
| Error wrapping: `fmt.Errorf("runner: op: %w", err)` | ✅ Все stories |
| Config immutability | ✅ EnvFixCount в escalation state, не config |
| os.Exit только в cmd/ralph/ | ✅ runner/ возвращает errors |
| Mock support: config.ClaudeCommand | ✅ Story 26.4, 26.7 |
| Table-driven tests | ✅ Все stories |

### Story Quality Validation

- ✅ Все stories размером для одной dev-agent сессии
- ✅ Acceptance criteria конкретные и тестируемые
- ✅ Technical implementation guidance ясна (файлы, паттерны, точки вставки)
- ✅ Нет forward dependencies — каждая story зависит только от предыдущих
- ✅ Epic 26 deliver incremental value поверх escalation ladder (Epics 22-25)

---

## Summary

**Epic 26: Environment Auto-Recovery** — 8 stories, полностью покрывает 10 функциональных требований из tech-spec.

**Порядок реализации:**
1. Stories 26.1, 26.2 (параллельно) — парсеры и детекторы
2. Story 26.3 — промпт обновление
3. Stories 26.4, 26.5, 26.6 (параллельно) — LLM генерация, skip-review, insert
4. Story 26.7 — интеграция (зависит от всех предыдущих)
5. Story 26.8 — blacklist (параллельно с 26.7)

---

_For implementation: Use the `create-story` workflow to generate individual story implementation plans from this epic breakdown._
