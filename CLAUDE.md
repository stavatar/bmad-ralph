# CLAUDE.md — bmad-ralph

## Knowledge Extraction Protocol (MANDATORY after every code-review)

After every code-review workflow completes, you MUST update these four locations:
1. **`.claude/rules/<topic>.md`** — new testing/code quality patterns (see index in `go-testing-patterns.md`)
2. **`.claude/rules/wsl-ntfs.md`** — new WSL/NTFS-specific patterns (if any)
3. **`memory/MEMORY.md`** — project status (completed story, next story, metrics update)
4. **`.claude/violation-tracker.md`** — update violation counts after retro (see escalation thresholds)

New learnings go to the appropriate rules file, NOT this CLAUDE.md. This file stays under ~80 lines.

## Project Overview

Go CLI tool orchestrating Claude Code sessions for autonomous development (Ralph Loop).
See `docs/project-context.md` for full architecture context.

## Environment (WSL on Windows)

- **Go binary**: `C:\Go\bin\go.exe` (or `/mnt/c/Go/bin/go.exe` from WSL). In native Windows shell: `C:/Go/bin/go.exe`
- Filesystem is Windows NTFS mounted via WSL — see `.claude/rules/wsl-ntfs.md` for patterns
- **Windows stdin delivery**: `claude` CLI on Windows is a `.cmd` npm shim run via `cmd.exe /c`, which truncates multi-line positional arguments. `session.go` uses `maxPromptArgLen = 0` to always deliver prompts via stdin

## Critical: Line Endings

- CRLF auto-fixed by PostToolUse hook (`.claude/hooks/fix-crlf.sh`) — no manual sed needed
- `.gitattributes` enforces LF on git add, but disk files remain CRLF until hook fixes them
- Verify: `file <filename>` — must say "ASCII text" not "with CRLF line terminators"

## Critical: .gitignore

- Always use leading `/` for root-anchored patterns — `/ralph` not `ralph`
- Verify before commit: `git check-ignore -v <path>`

## Go Module Management

- Module: `github.com/bmad-ralph/bmad-ralph`, go.mod uses `go 1.25`
- Only 3 direct deps: cobra, yaml.v3, fatih/color. New deps require justification
- `go mod tidy` removes deps without imports — blank imports retain during scaffold

## Architecture Rules

- **Dependency direction** (strictly top-down, cycles forbidden):
  `cmd/ralph → runner → session, gates, config` / `cmd/ralph → plan → session, config`
- `config` = leaf package (depends on nothing)
- `session` and `gates` do NOT depend on each other
- Exit codes ONLY in `cmd/ralph/`. Packages return errors, never `os.Exit`
- `config.Config` parsed once, passed by pointer, NEVER mutated at runtime

## Naming Conventions

- Interfaces in consumer package (`GitClient` in `runner/`, not `git/`)
- Sentinel errors: `var ErrNoTasks = errors.New("no tasks")`
- Error wrapping: `fmt.Errorf("pkg: op: %w", err)` — ALL returns in a function, not just some
- Tests: `Test<Type>_<Method>_<Scenario>` — "Type" = real Go type or exported var name
- Golden files: `testdata/TestName.golden`

## Testing Core Rules

- Table-driven by default, Go stdlib assertions (no testify), `t.TempDir()` for isolation
- Golden files with `-update` flag. Mock Claude: scenario-based JSON via `config.ClaudeCommand`
- Coverage: runner and config >80%
- `errors.As(err, &target)` not type assertions — project standard
- Error tests MUST verify message content via `strings.Contains`, not bare `err != nil`
- Count assertions: `strings.Count >= N` when AC specifies multiple instances
- No standalone duplicates of table-driven test cases — merge into table
- Always capture return values, never discard with `_` — breaks assertion coverage
- `t.Errorf`/`t.Fatalf` in assertions, NEVER `t.Logf` (silent pass bug)
- Every exported function needs dedicated `Test<Func>_<Scenario>` error test
- Don't add scope/conditionals not mandated by AC — extra code = untested risk
- Doc comment claims must match reality — verify "all"/"every" assertions
- See `.claude/rules/go-testing-patterns.md` for index of ~111 detailed patterns (7 topic files)

## Build & CI

- `make build` → `go build -o ralph ./cmd/ralph`
- CI: GitHub Actions, Go 1.25 matrix, golangci-lint v2 (7 linters)
- goreleaser v2: `.goreleaser.yaml`, linux/darwin, amd64/arm64, CGO_ENABLED=0

## Мониторинг Ralph-запусков

При анализе работы ralph ВСЕГДА читать JSONL-сессии Claude Code — они содержат полный диалог.
- **Только ralph-логи — недостаточно.** Они показывают только метрики (cost, turns, clean/findings).
- JSONL содержат: thinking (рассуждения), tool_use (вызовы), tool_result (результаты), итоговый текст.
- Путь: `C:/Users/Stepan/.claude/projects/D--Programs-projects-codeLearnPlatforrm/*.jsonl`
- Python: `/c/Users/Stepan/AppData/Local/Programs/Python/Python315/python.exe`
- Структура: `message.role` (user/assistant), `message.content` (list с type=text/thinking/tool_use/tool_result)

## BMad Workflow Notes

- Sprint tracking: `docs/sprint-artifacts/sprint-status.yaml`
- Story/epic files: `docs/sprint-artifacts/<key>.md`, `docs/epics/epic-N-*.md`
- Communication language: Русский
- **СТРОГО**: весь вывод пользователю — только на русском языке. Никакого английского в объяснениях, анализе, таблицах, заголовках. Технические термины (имена функций, пакетов, переменных) остаются как есть, но весь остальной текст — на русском.

## Growth: Идеи для будущих итераций (не реализовывать сейчас)

- **InjectSharedFileDeps (P-07):** Когда параллельный run будет реализован (git worktree),
  добавить `InjectSharedFileDeps()` в plan/epic.go — пересекающиеся shared_files между
  эпиками автоматически создают implicit depends_on, предотвращая merge conflicts.
  Сейчас неактуально: эпики в волне выполняются последовательно.

- **Динамическое встраивание LEARNINGS в workflow:** Парсить LEARNINGS.md и вставлять
  релевантные записи прямо в шаги execute-workflow (например, "session must skip RED" →
  Step 2: "If test file already exists — skip RED phase"). Требует LLM-классификации
  каждого learning по типу (workflow/tooling/pattern) и маппинга на конкретный шаг промпта.
  Сейчас: просто перемещаем `__LEARNINGS_CONTENT__` в primacy-зону (после `__TASK_CONTENT__`).

## Последние исправленные баги (2026-03-14)

Полный разбор и история решений: `D:/Programs/projects/codeLearnPlatforrm/.ralph/issues.md`

- **Issue 1** — `execute.md` переструктурирован: task first, 5-step workflow, source: handling, budget awareness, FORMAT_CONTRACT удалён
- **Issue 2** — `__LEARNINGS_CONTENT__` перемещён в primacy-зону (до инструкций)
- **Issue 3** — auto-distill при OverBudget на старте run (`runner.go`)
- **Issue 6** — `InjectFeedback` заменяет существующую строку вместо накопления

## Бэклог / Open Design Questions

- **Execute turns vs review findings**: при лимите 11 ходов executor может не успеть исправить все замечания ревью + написать тесты + закоммитить. Проблема особенно острая когда: (1) findings много (3+), (2) fix требует отладки (сложные тесты), (3) executor тратит ходы на диагностику. Варианты решения: адаптивный лимит ходов в зависимости от числа findings, разбивка findings на несколько execute-циклов по одному, или отдельная фаза commit после execute.
- **Filtered findings = 0 → execute**: когда runner фильтрует findings до 0 (бюджет исчерпан или все ниже порога), он всё равно запускает следующий execute-цикл. Executor видит findings в review-findings.md и застревает. Нужно: если after_filter=0 → принять как clean, не стартовать execute.
- **no_commit but already committed → forced commit**: когда runner определяет что task уже закоммичен (`git log --grep='task:HASH'` находит коммит) но текущая попытка не сделала новый коммит, runner должен выполнить принудительный `git add -A && git commit` перед тем как принять задачу как done — иначе незакоммиченные изменения из рабочего дерева теряются молча.
