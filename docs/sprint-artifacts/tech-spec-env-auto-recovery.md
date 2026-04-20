# Tech-Spec: Environment Auto-Recovery

**Создан:** 2026-03-18
**Статус:** Ready for Development

## Обзор

### Проблема

Executor (Claude Code сессия) натыкается на проблемы окружения — отсутствующие зависимости, инструменты не в PATH, не запущен codegen, отсутствует .env — и тратит 5-10 attempts впустую. Escalation ladder (Steps 1-5) не помогает, потому что проблема не в задаче, а в окружении. Executor тратит ходы на диагностику, не успевает закоммитить, ralph видит no_commit → STUCK → error injection → rewrite. Всё бесполезно.

Реальный пример: `pnpm: command not found` — executor тратил 3 attempts × 5 мин = 15 мин на discovery `npx pnpm`. Записал в LEARNINGS, но следующая задача не видела (LEARNINGS читался 1 раз при startup — отдельный баг, исправлен).

### Решение

Новая подсистема **Environment Auto-Recovery** — перехватывает env-проблемы **до** escalation ladder:

1. **Двойное детектирование:** Ralph парсит JSONL сессии (tool_result errors) + executor ОБЯЗАН сигнализировать `[ENV_SETUP]` / `[ENV_BLOCKED]`
2. **LLM генерирует fix-задачу** через replan model (та же что для tail replan)
3. **Fix-задача вставляется** перед текущей в sprint-tasks.md
4. **Execute без review** (маркер `[skip-review]`) — env-fix не нуждается в code review
5. **Retry оригинальной задачи** после успешного env-fix

### Scope

- **In scope:** Interleaved mode (`ralph plan --interleaved`)
- **Out of scope:** Standalone `ralph run` (будущая итерация)

## Контекст разработки

### Кодовая база

**Парсинг сигналов** (аналог ParseBlocker):
- `runner/escalation.go:39` — `blockerRE = regexp.MustCompile(\[BLOCKER:\s*(.+?)\])`
- `runner/escalation.go:43` — `ParseBlocker(rawOutput string) string`

**Execute loop** (место вставки env-detection):
- `runner/runner.go:1318-1360` — execute session finished, commit check
- `runner/runner.go:1470-1510` — no_commit detection, STUCK trigger
- `runner/runner.go:1580-1714` — retry logic

**Sprint-tasks модификация:**
- `runner/scan.go:42` — `ScanTasks(content string)` — парсинг `- [ ]` / `- [x]`
- `runner/scan.go:76` — `ReplaceTask(tasksFile, oldText, newText string)` — замена задачи
- `runner/runner.go:743` — `InjectFeedback(tasksFile, taskDesc, feedback string)`

**Wave state (interleaved mode):**
- `plan/state.go:16` — `EpicState{Wave, Completed, WaveResults, ...}`
- `cmd/ralph/plan.go:641` — `runInterleaved()` — wave loop
- `cmd/ralph/plan.go:659` — `LoadState()` / `SaveState()` — crash recovery

**Review flow:**
- `runner/runner.go:1748` — `r.ReviewFn(ctx, rc)` — review session
- `runner/runner.go:1796` — `rr.Clean` → task done

**Prompt:**
- `runner/prompts/execute.md` — execute prompt (правило 6 запрещает установку зависимостей)
- `runner/prompts/diagnostic.md` — Haiku diagnostic
- `runner/prompts/rewrite.md` — Haiku task rewrite

**Session JSONL:**
- Путь: `~/.claude/projects/<project-path-with-dashes>/<SessionID>.jsonl`
- Пример: `C:/Users/Степан/.claude/projects/E--Projects-codeLearnPlatform/ef3f2fb0-03f6-4877-8993-137ee83b0a2e.jsonl`
- `<project-path-with-dashes>` = `cfg.ProjectRoot` с `/` и `\` и `:` заменёнными на `-`
- `<SessionID>` = `ParseResult().SessionID` (UUID из stdout JSON)
- Структура: `{sessionId, message: {role, content: [{type: "tool_result", is_error, content}]}}`

### Технические решения

**Почему dual detection:** LLM не гарантирует формат. Ralph ДОЛЖЕН детектить env-ошибки самостоятельно по JSONL + stdout. Executor'ский сигнал — mandatory protocol, но не единственный источник.

**Почему skip-review:** Env-fix (npm install, codegen, PATH fix) не содержит бизнес-логики, review бессмысленен. Package install коммитит package.json/lockfile — проверяемо по diff stats, не требует LLM review.

**Почему LLM для fix-задачи:** Шаблонная генерация (`npm install {package}`) покрывает только простые случаи. LLM может написать задачу с контекстом: "Установить dotenv в backend, убедиться что prisma.config.ts загружается, запустить prisma generate, закоммитить package.json и lockfile".

### Решения по открытым вопросам (Party Mode review)

| # | Вопрос | Решение |
|---|--------|---------|
| 1 | ENV_SETUP vs BLOCKER приоритет | Взаимоисключающие ситуации. В промпте чёткая разница: ENV_SETUP = окружение сломано но задача корректна, BLOCKER = задача невозможна даже с идеальным окружением |
| 2 | Счётчик max 2 env-fix | `EnvFixCount int` в существующем `TaskEscalation` struct → персистится в `.ralph/escalation-state.json` |
| 3 | Session ID = JSONL имя файла | Да. Путь: `~/.claude/projects/<project-path-with-dashes>/<SessionID>.jsonl`. Конструируется из `cfg.ProjectRoot` + `ParseResult().SessionID` |
| 4 | JSONL detection в MVP | Да, сразу — dual detection с первой версии |
| 5 | Crash recovery | Стандартный механизм: `ScanTasks()` при рестарте подхватит fix-задачу как обычную `- [ ]` |
| 6 | Шаблон vs LLM | LLM (replan model) — генерирует задачу с полным контекстом через `retryEscalationCall` (5s backoff) |

## План реализации

### Epic 26: Environment Auto-Recovery

#### Story 26.1: ENV_SETUP/ENV_BLOCKED signal protocol + parser

**AC:**
- AC-1: Regex `envSetupRE` парсит `[ENV_SETUP: description | fix_command]` из session output
- AC-2: Regex `envBlockedRE` парсит `[ENV_BLOCKED: description]` из session output
- AC-3: `ParseEnvSetup(output) (description, fixCmd string)` возвращает оба поля
- AC-4: `ParseEnvBlocked(output) string` возвращает описание
- AC-5: Pipe `|` внутри description/fixCmd не ломает парсинг (используется первый `|` как разделитель)
- AC-6: Тесты: valid signal, missing signal, malformed, multiple signals (берём первый), empty fields

**Файлы:** `runner/escalation.go`, `runner/escalation_test.go`

#### Story 26.2: JSONL error pattern registry + detector

**AC:**
- AC-1: `EnvPattern` struct: `Pattern *regexp.Regexp`, `Category string`, `FixTemplate string`
- AC-2: `DefaultEnvPatterns` — начальный набор: `command not found`, `Cannot find module`, `ECONNREFUSED`, `not generated`, `node_modules.*not found`
- AC-3: `DetectEnvIssues(jsonlPath string) []EnvIssue` — парсит JSONL, матчит tool_result errors против паттернов
- AC-4: `EnvIssue` struct: `Category`, `Detail` (matched group), `FixCmd` (из template), `Count` (сколько раз встречалось)
- AC-5: Дедупликация: одна и та же ошибка 5 раз → 1 EnvIssue с Count=5
- AC-6: Тесты: каждый паттерн из DefaultEnvPatterns, no match, multiple different errors, dedup

**Файлы:** `runner/env_detect.go`, `runner/env_detect_test.go`

#### Story 26.3: Execute prompt — ENV_SETUP/ENV_BLOCKED mandatory protocol

**AC:**
- AC-1: Секция "Environment Issues" в execute.md — инструкция ОБЯЗАТЕЛЬНО написать `[ENV_SETUP: ... | ...]` или `[ENV_BLOCKED: ...]`
- AC-2: Правило 6 (999-Rules) изменено: "Do NOT install dependencies YOURSELF — signal [ENV_SETUP] and stop session"
- AC-3: Примеры в промпте: 3 примера ENV_SETUP (missing package, tool not in PATH, codegen not run), 2 примера ENV_BLOCKED (missing secret, service down)
- AC-4: Инструкция: "После написания [ENV_SETUP]/[ENV_BLOCKED] — немедленно заверши сессию. НЕ пытайся починить сам."
- AC-5: Тесты: prompt содержит секцию "Environment Issues", содержит все примеры, правило 6 обновлено

**Файлы:** `runner/prompts/execute.md`, `runner/prompt_test.go`

#### Story 26.4: LLM fix-task generation via replan model

**AC:**
- AC-1: `GenerateEnvFixTask(ctx, cfg, envIssue EnvIssue, failedTask string) (string, error)` — вызывает replan model
- AC-2: Prompt для LLM: описание проблемы + failed task text + env issue details → сгенерировать текст задачи
- AC-3: Сгенерированная задача содержит: что установить/настроить, как проверить что работает, что закоммитить
- AC-4: Задача содержит `[skip-review]` маркер
- AC-5: Если env issue из JSONL (не из executor signal) — prompt включает raw error text для контекста
- AC-6: retryEscalationCall (5s backoff) для model fallback при API ошибках
- AC-7: Тесты: mock LLM returns task text, verify [skip-review] present, verify error context passed

**Файлы:** `runner/escalation.go`, `runner/escalation_test.go`

#### Story 26.5: [skip-review] marker — execute without review

**AC:**
- AC-1: `HasSkipReview(taskText string) bool` — парсит `[skip-review]` в тексте задачи
- AC-2: В execute loop: если `HasSkipReview` — после commit detection, skip review cycle, proceed to task completion
- AC-3: Если no commit после execute — retry как обычно (skip-review не означает skip-commit)
- AC-4: Skip-review задача всё равно проходит: execute → commit check → (commit found) → task done
- AC-5: Log: `"review skipped"` с reason `"skip-review marker"`
- AC-6: Тесты: skip-review task → no ReviewFn called, без маркера → ReviewFn called, no-commit retry works

**Файлы:** `runner/runner.go`, `runner/scan.go`, `runner/runner_test.go`

#### Story 26.6: InsertTaskBefore — вставка fix-задачи в sprint-tasks.md

**AC:**
- AC-1: `InsertTaskBefore(tasksFile, beforeTask, newTask string) error` — вставляет `- [ ] newTask` строкой выше `- [ ] beforeTask`
- AC-2: Если beforeTask не найден — return error
- AC-3: Whitespace/indent сохраняется (тот же indent что у beforeTask)
- AC-4: Несколько вызовов InsertTaskBefore для одной задачи — каждый вставляет выше (стек)
- AC-5: Max 2 env-fix задачи на одну оригинальную задачу (защита от loop). Третья → return error
- AC-6: Тесты: insert before first task, insert before middle task, insert two, insert three → error, task not found

**Файлы:** `runner/scan.go`, `runner/scan_test.go`

#### Story 26.7: Orchestration — env detection → fix-task → retry (integration)

**AC:**
- AC-1: После execute session finished с no_commit: если `ParseEnvSetup` вернул результат ИЛИ `DetectEnvIssues` нашёл паттерны → env recovery path
- AC-2: Env recovery path: `GenerateEnvFixTask()` → `InsertTaskBefore()` → rescan tasks → execute fix-task → retry original
- AC-3: Env recovery вызывается **ДО** stuck detection (перехватывает раньше escalation ladder)
- AC-4: Max 2 env-fix на задачу — после 2й неудачной env-fix → fallback на escalation ladder (STUCK)
- AC-5: `ENV_BLOCKED` → если GatesEnabled: human gate с описанием → если !GatesEnabled: halt (как escalationHalt)
- AC-6: JSONL path для DetectEnvIssues: берётся из session ID (Claude CLI пишет в предсказуемый путь)
- AC-7: Wave state sync: после InsertTaskBefore и успешного env-fix, sprint-tasks.md уже обновлён → ScanTasks при следующем цикле подхватит
- AC-8: Integration тесты: env-setup detected → fix task created and executed → original task retried; env-blocked → halt; max 2 env-fix → fallback to stuck

**Файлы:** `runner/runner.go`, `runner/runner_test.go`, `cmd/ralph/plan.go` (wave state sync если нужно)

#### Story 26.8: Dangerous command blacklist

**AC:**
- AC-1: `IsDangerousCommand(cmd string) bool` — проверяет fix_command против blacklist
- AC-2: Blacklist: `rm -rf`, `drop`, `--force`, `reset --hard`, `format`, `del /f`, `sudo rm`
- AC-3: Если dangerous: log warning, treat как ENV_BLOCKED (не авто-fix)
- AC-4: Тесты: каждая команда из blacklist, safe commands, edge cases (rm -rf внутри строки)

**Файлы:** `runner/env_detect.go`, `runner/env_detect_test.go`

### Acceptance Criteria (сквозные)

- AC-GLOBAL-1: `pnpm: command not found` → env-fix task `npm install -g pnpm` → retry original → commit
- AC-GLOBAL-2: `Cannot find module 'dotenv'` → env-fix task `npm install -D dotenv` → commit package.json → retry
- AC-GLOBAL-3: `ECONNREFUSED 5432` → ENV_BLOCKED → halt (DB не автофиксируется)
- AC-GLOBAL-4: Max 2 env-fix → 3rd failure → escalation ladder kicks in
- AC-GLOBAL-5: Fix-задача не проходит review (skip-review маркер)
- AC-GLOBAL-6: sprint-tasks.md содержит fix-задачу как `- [x]` после выполнения (audit trail)

## Зависимости

- LEARNINGS re-read fix (уже сделан — runner.go, freshKnowledge перед каждой задачей)
- Escalation ladder (Epics 22-25) — env recovery вызывается ДО stuck detection

## Стратегия тестирования

- Unit: каждая story имеет свои тесты (regex, parser, detect, insert)
- Integration: Story 26.7 — full flow mock test (env detected → fix created → executed → retry)
- Real: запуск ralph на codeLearnPlatform с `pnpm: command not found` — verify env-fix создаётся

## Диаграмма потока

```
Execute Session
    │
    ▼
Session Output (stdout + JSONL)
    │
    ├─── ParseEnvSetup() → [ENV_SETUP: X | cmd]? ──┐
    │                                                │
    ├─── ParseEnvBlocked() → [ENV_BLOCKED: X]? ─────┤
    │                                                │
    ├─── DetectEnvIssues(jsonl) → patterns? ─────────┤
    │                                                ▼
    │                                        EnvIssue found?
    │                                        ├── No → normal flow (commit check, stuck, etc.)
    │                                        │
    │                                        ├── ENV_BLOCKED → halt/gate
    │                                        │
    │                                        └── ENV_SETUP →
    │                                             ├── envFixCount < 2?
    │                                             │   ├── Yes → GenerateEnvFixTask(LLM)
    │                                             │   │         → InsertTaskBefore()
    │                                             │   │         → Execute fix-task [skip-review]
    │                                             │   │         → Retry original task
    │                                             │   │
    │                                             │   └── No → fallback to escalation ladder
    │
    ▼
Normal flow (commit check → review → ...)
```

## Заметки

- JSONL path: `C:/Users/<user>/.claude/projects/<project-hash>/<session-id>.jsonl` — session ID возвращается ParseResult
- EnvPattern registry расширяемый — добавить паттерн = добавить строку в `DefaultEnvPatterns`
- Fix-задача — обычная задача в sprint-tasks.md, видна в git history, audit trail
- `[skip-review]` маркер — generic, может использоваться в будущем для scaffolding и config-only задач
