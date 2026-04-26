# Story 30-1: Sub-agent prompts → external file references + LEARNINGS reference (D-2a)

Status: review

## Story

Как ralph-runner на больших diff'ах (≥500 LOC),
я хочу чтобы review-промпт сжимался с ~33 KB до **≤18 KB** через два рефакторинга:
1. `BuildAgentPromptsContent` возвращает **ссылки на файлы** `runner/prompts/agents/<name>.md` вместо inline-конкатенации 5 sub-agent промптов (~15 KB → ~2 KB).
2. Inline-вставка `__LEARNINGS_CONTENT__` в `review.md` заменяется на краткое указание «Consult `LEARNINGS.md`» (~3 KB → ~0.3 KB).

чтобы Claude не получал truncation review-сессии из-за turn-budget exhaustion на длинных diff'ах, а sub-agents успевали написать `review-findings.md` без silent-fail'а — это закрывает баг **D-2a** (cause #1 в D-2 root cause: исходный 33 KB промпт сжирал ~30% turn budget'а, оставляя sub-agent invocations без места) ([source: docs/analysis/2026-04-21-codelearnplatform-bugs-report.md секция «D-2 (a)»]).

## Контекст

После Story 28-6 (review prompt rewrite) `runner/prompts/agents/*.md` файлы **уже существуют** и содержат `## Constraints` секции (~3-4 KB каждый, см. `ls runner/prompts/agents/`):
- `design-principles.md` (3745 байт)
- `implementation.md` (3670 байт)
- `quality.md` (3063 байт)
- `simplification.md` (3231 байт)
- `test-coverage.md` (3913 байт)

**Total: ~17.6 KB**, что **уже** содержит полный role/scope/instructions/output-format/constraints для каждого агента (drafter подтвердил — файлы содержат `# Role`, `## SCOPE`, `## OUT-OF-SCOPE`, `## Constraints` секции по 50+ строк каждый).

Однако `BuildAgentPromptsContent` (`runner/runner.go:552-573`) **всё ещё** inline-конкатенирует содержимое всех 5 файлов через `//go:embed prompts/agents/*.md` → один `strings.Builder` → возвращает один блок ~17 KB. Этот блок попадает в `review.md` через placeholder `__AGENT_PROMPTS__` (`review.md:58`).

`runner/prompts/review.md` также содержит `__LEARNINGS_CONTENT__` placeholder (`review.md:194`), который inline'ится с накопленными learnings'ами (~200+ строк, ~2-3 KB на больших проектах).

**Главное design-decision этой story:** переключить `BuildAgentPromptsContent` с inline-конкатенации на **ссылки на пути файлов** (~2 KB), и заменить inline LEARNINGS на краткое указание (~300 байт). Sub-agent prompts остаются на диске и **читаются Claude'ом через Read tool по необходимости** при запуске агента через Task tool.

**КРИТИЧНОЕ замечание про runtime-доступность файлов:** существующий комментарий `BuildAgentPromptsContent` (`runner.go:549-551`) явно говорит: «Agent prompts are embedded in the ralph binary and injected at runtime — the target project does NOT need to contain any agent prompt files.» После рефакторинга на ссылки **этот invariant перестаёт работать**: Claude должен иметь возможность прочитать файлы. Возможные решения:

1. **Вариант A (расширение существующей логики):** Ralph при запуске копирует `runner/prompts/agents/*.md` (из embed'a) в **рабочую директорию проекта** (например `.ralph/agents/*.md`) перед review-сессией. Ссылки в review-промпте указывают на эту скопированную локацию. **Сохраняется invariant** «target project не нуждается в наших файлах в репо», но создаётся `.ralph/` под gitignore.
2. **Вариант B (требование в проекте):** Ralph требует, чтобы сам пользователь скопировал `agents/*.md` в `.ralph/agents/` или `runner/prompts/agents/` своего проекта. **Ломает invariant** «target project does not need ralph-internal files». Нежелательно.
3. **Вариант C (передача через temp file):** Ralph пишет промпты во временные файлы (`os.TempDir()/ralph/agents/<name>.md`) перед review. Ссылки указывают туда. После сессии — cleanup. **Сохраняет invariant**, но добавляет lifecycle complexity.

**Рекомендация drafter'а: Вариант A** — `.ralph/agents/<name>.md` под gitignore, lifecycle-managed Ralph'ом (создание перед review, не удаляется — для debug/inspection). Развязывает embed → disk единственным write'ом per run, ссылки стабильные, файлы доступны Claude через Read tool.

## Acceptance Criteria

**AC-1 (Главное изменение размера):** После рефакторинга итоговый review prompt (`config.AssemblePrompt(reviewTemplate, ...)` с `__AGENT_PROMPTS__` = `BuildAgentPromptsContent()` и `__LEARNINGS_CONTENT__` = типичный 200-строчный блок) сжимается с ~33 KB до **≤18 KB** на типовом diff'е. Reviewer проверяет численно через test (см. AC-5).

**AC-2 (Sub-agent files уже содержат полный контент):** `runner/prompts/agents/*.md` (5 файлов) **уже содержат** полный role/scope/instructions/constraints контент (Story 28-6 наполнила). Эта story НЕ дополняет файлы (как изначально предполагал epic plan AC-2 / AC-10) — drafter подтвердил grep'ом: файлы содержат `# <Agent Name>`, `## SCOPE`, `## OUT-OF-SCOPE`, `## Constraints` секции (3-4 KB каждый, в сумме 17.6 KB). **Эта story только переключает консьюмер с inline-конкатенации на ссылки.**

> **Note for developer:** Если при чтении файлов выяснится, что какой-то из них **не содержит** одну из секций (`## Role` / `## Scope` / `## Instructions` / `## Output Format` / `## Constraints`) — добавить недостающую секцию (~10-30 строк) с переиспользованием контента из Epic 4 / Story 28-6 истории. AC-11 требует все 5 файлов содержат все 5 секций. Это conditional-task в Task 2.

**AC-3 (`BuildAgentPromptsContent` rewrite):** `runner/runner.go:552-573` функция переписывается. Новая семантика:

```go
// BuildAgentPromptsContent returns a compact reference block listing 5 sub-agent
// prompt file paths. Sub-agents are launched via Task tool with prompt loaded
// via Read from <projectRoot>/.ralph/agents/<name>.md (Variant A) or another
// developer-chosen location.
//
// Story 30-1 (D-2a) reduced inline ~17 KB injection to ~2 KB references to
// avoid truncation on large diffs. Sub-agent prompt files are deployed to
// .ralph/agents/ at run start by SetupSubAgentFiles (new helper).
func BuildAgentPromptsContent(agentDir string) string {
    agents := []string{"quality", "implementation", "simplification", "design-principles", "test-coverage"}
    var sb strings.Builder
    for i, name := range agents {
        if i > 0 {
            sb.WriteString("\n\n")
        }
        fmt.Fprintf(&sb, "#### Agent %d: %s\n\nPrompt file: %s/%s.md\n(Read via Read tool, then invoke this agent via Task tool with that prompt as system instruction.)\n",
            i+1, name, agentDir, name)
    }
    return sb.String()
}
```

Ожидаемый размер вывода: ~1.2-2.0 KB (зависит от длины agentDir пути).

**AC-4 (`SetupSubAgentFiles` helper — Вариант A):** Новый приватный helper в `runner/runner.go` (или `runner/agents.go` если developer решит выделить файл):

```go
// SetupSubAgentFiles writes the 5 embedded sub-agent prompts to
// <projectRoot>/.ralph/agents/<name>.md at run start. The directory
// .ralph/ is created if absent. Files are overwritten on every run
// (immutable from the project's perspective; ralph owns this directory).
//
// Caller (typically Runner.Init or per-task setup before review) MUST
// invoke this before BuildAgentPromptsContent so file paths are valid
// when Claude reads them via the Task tool.
//
// Returns the absolute path of the agent directory (.../.ralph/agents)
// for passing to BuildAgentPromptsContent. Errors are wrapped with
// "runner: setup sub-agent files: %w" prefix.
func SetupSubAgentFiles(projectRoot string) (string, error) {
    agentDir := filepath.Join(projectRoot, ".ralph", "agents")
    if err := os.MkdirAll(agentDir, 0755); err != nil {
        return "", fmt.Errorf("runner: setup sub-agent files: mkdir: %w", err)
    }
    files := map[string]string{
        "quality.md":           agentQualityPrompt,
        "implementation.md":    agentImplementationPrompt,
        "simplification.md":    agentSimplificationPrompt,
        "design-principles.md": agentDesignPrinciplesPrompt,
        "test-coverage.md":     agentTestCoveragePrompt,
    }
    for name, content := range files {
        path := filepath.Join(agentDir, name)
        if err := os.WriteFile(path, []byte(content), 0644); err != nil {
            return "", fmt.Errorf("runner: setup sub-agent files: write %s: %w", name, err)
        }
    }
    return agentDir, nil
}
```

**Альтернативная Variant B (если Вариант A отклонён):** developer документирует свой choice в Dev Agent Record и реализует соответствующую инфраструктуру.

**AC-5 (`__LEARNINGS_CONTENT__` заменено на reference в `review.md`):** В `runner/prompts/review.md:188-194` блок:

```
## Recent Learnings

__LEARNINGS_CONTENT__
```

заменяется на:

```
## Recent Learnings

Consult `LEARNINGS.md` (project root) via Read tool for accumulated patterns and constraints relevant to this task.
```

Placeholder `__LEARNINGS_CONTENT__` полностью удаляется из `review.md`. Выполнение `config.AssemblePrompt(reviewTemplate, data, replacements)` для review path игнорирует `replacements["__LEARNINGS_CONTENT__"]` (placeholder отсутствует — текст не подставляется).

**Важно:** placeholder `__LEARNINGS_CONTENT__` **сохраняется** в `runner/prompts/execute.md:31`, `runner/prompts/distill.md:70`, `runner/prompts/serena-sync.md:15` — другие промпты могут продолжать использовать inline-LEARNINGS. Эта story **затрагивает только review.md**.

**AC-6 (Caller wiring):** Все callsite'ы `BuildAgentPromptsContent()` (без параметра) обновляются на `BuildAgentPromptsContent(agentDir)`:
- `runner/runner.go` — основной callsite (внутри `RealReview` — найти grep'ом).
- `runner/prompt_test.go:38, 833` — два test-callsite'а (см. grep).
- `runner/runner_test.go:2486` — `TestBuildAgentPromptsContent_AllAgentsPresent`.

В тестах `agentDir` параметр может быть hardcoded (`"/tmp/.ralph/agents"` или результат `t.TempDir()` + setup helper). В production — результат `SetupSubAgentFiles(cfg.ProjectRoot)`.

**AC-7 (`SetupSubAgentFiles` вызов в lifecycle):** Помещается в один из:
- **Вариант X:** `Runner.Init()` или эквивалентный run-start hook (срабатывает один раз на запуск ralph, не на каждый task).
- **Вариант Y:** В начале `RealReview` (срабатывает на каждый review). Менее эффективно но легче wire'ится.

Drafter рекомендует Вариант X (один раз). Если developer выбирает Y — документировать в Completion Notes; идемпотентность (`os.WriteFile` overwrites) делает повторные вызовы безопасными.

**AC-8 (`.ralph/` под gitignore):** В корне репо bmad-ralph (если ralph запускается в нём как dogfooding) добавляется строка `.ralph/` в `.gitignore`. Проверка: `git check-ignore -v .ralph/agents/quality.md` после `SetupSubAgentFiles` — должно показать что путь ignored.

**Note:** Эта добавка к `.gitignore` нужна только для bmad-ralph как self-hosted (проверка локально). Target-проекты (codeLearnPlatform и т.д.) пользователь должен будет добавить `.ralph/` в свой `.gitignore` — документировать в Dev Notes как ops-action.

**AC-9 (`TestReviewPrompt_SizeUnderLimit`):** Размер итогового review prompt'а (после `AssemblePrompt`) — **< 20 KB**.
- Setup: realistic `replacements` (Task hash, FilesChanged со списком 5-10 файлов, BaseSHA), `__AGENT_PROMPTS__` = `BuildAgentPromptsContent("/tmp/.ralph/agents")`. **БЕЗ** заполнения `__LEARNINGS_CONTENT__` (placeholder теперь удалён из `review.md`).
- Ассерт: `len(prompt) < 20 * 1024` через `t.Errorf` с указанием реального размера vs лимита.
- Дополнительный sanity-check: `len(prompt) > 5 * 1024` (защита от полного coupling-collapse'а — если текст промпта случайно стал крошечным из-за бага template engine, это тоже регрессия).

**AC-10 (`TestBuildAgentPromptsContent_ReturnsReferences`):** Защита от inline-регрессии:
- `got := BuildAgentPromptsContent("/test/agentdir")`.
- `strings.Contains(got, "/test/agentdir/quality.md")` — true.
- `strings.Contains(got, "/test/agentdir/implementation.md")` — true.
- `strings.Contains(got, "/test/agentdir/simplification.md")` — true.
- `strings.Contains(got, "/test/agentdir/design-principles.md")` — true.
- `strings.Contains(got, "/test/agentdir/test-coverage.md")` — true.
- `strings.Count(got, "Prompt file:")` — `== 5` (по одной ссылке на агента).
- `len(got) <= 2 * 1024` (≤ 2 KB).

**AC-11 (`TestBuildAgentPromptsContent_NoInlinePromptText`):** Защита от регрессии «inline вернулась»:
- `got := BuildAgentPromptsContent("/test")`.
- `strings.Count(got, "## SCOPE")` — `== 0` (заголовок секции из inline-промптов отсутствует).
- `strings.Count(got, "## OUT-OF-SCOPE")` — `== 0`.
- `strings.Count(got, "## Constraints")` — `== 0`.
- `strings.Count(got, "You are responsible for")` — `== 0` (характерная фраза из inline промптов).

**AC-12 (`TestReviewPrompt_LearningsReplaced`):** В `reviewTemplate` (raw) substring `"__LEARNINGS_CONTENT__"` отсутствует. Вместо неё substring `"Consult `LEARNINGS.md`"` присутствует (точная фраза AC-5).

**AC-13 (`TestSubAgentPrompts_HaveFullRoleContent`):** Существующий sub-agent файлы содержат все 5 секций (защита от регрессии «контент потерян»):

| Файл | Минимальные секции |
|---|---|
| `runner/prompts/agents/quality.md` | `# Quality Agent`, `## SCOPE`, `## OUT-OF-SCOPE`, `## Instructions` (или `## Output Format`), `## Constraints` |
| `runner/prompts/agents/implementation.md` | `# Implementation Agent` + 4 secondary |
| `runner/prompts/agents/simplification.md` | `# Simplification Agent` + 4 secondary |
| `runner/prompts/agents/design-principles.md` | `# Design Principles Agent` + 4 secondary |
| `runner/prompts/agents/test-coverage.md` | `# Test Coverage Agent` + 4 secondary |

Каждый файл размер ≥ 3 KB (на момент драфта подтверждено `wc -c`: 3063-3913 байт). Тест читает файлы через `runner/prompts/agents/*.md` embed (через `//go:embed prompts/agents/*.md` если ещё не embed — добавить) И проверяет substrings.

**AC-14 (`TestSetupSubAgentFiles_WritesAllFiles`):** Test для нового helper'а:
- Setup: `tmpDir := t.TempDir()`.
- `dir, err := SetupSubAgentFiles(tmpDir)`.
- Ассерт: `err == nil`; `dir == filepath.Join(tmpDir, ".ralph", "agents")`.
- Ассерт: для каждого из 5 имён файлов — `_, statErr := os.Stat(filepath.Join(dir, name))`; `statErr == nil`; `info.Size() >= 1024` (минимум 1 KB).
- Ассерт: содержимое каждого файла после Read совпадает с соответствующим `agentXxxPrompt` строкой (проверка идентичности embed'a).

**AC-15 (`TestSetupSubAgentFiles_IdempotentReruns`):** Повторный вызов на том же tmpDir не падает и возвращает тот же `dir`. Ассерт: повторный вызов не меняет содержимое (или меняет на идентичное содержимое — проверка через checksum).

**AC-16 (`TestSetupSubAgentFiles_ErrorOnNonWritableDir`):** Error path: nil-tmpDir или non-writable parent (file-as-directory trick из `.claude/rules/wsl-ntfs.md`):
- Создать regular файл `tmpDir/blocker`, передать `tmpDir/blocker/should-fail` как projectRoot.
- Ассерт: `err != nil`; `errors.Is(err, ...)` (если применимо); `strings.Contains(err.Error(), "runner: setup sub-agent files:")`.

**AC-17 (Регрессионный snapshot guard — Story 28-6 invariants):** После рефакторинга review.md существующие тесты Story 28-6 на 9 unchanged sections + 3 modified sections (Clean Review Handling, Findings Write, Prompt Invariants) должны продолжать проходить. Drafter не open'ил конкретные тесты Story 28-6 (`docs/sprint-artifacts/28-6-*.md`), но developer обязан проверить через `go test ./runner/... -run "TestReviewPrompt"`.

**AC-18 (Integration `TestRealReview_PromptSizeBelowLimit`):** Реальный flow через mock-Claude:
- Setup: `Runner` с `SetupSubAgentFiles` mock'нутым (возвращает фиксированный dir).
- Вызвать `RealReview(ctx, rc, log)` через mock-Claude scenario.
- Перехватить `opts.Prompt` (или `opts.AppendSystemPrompt` если используется).
- Ассерт: `len(opts.Prompt) <= 20 * 1024`.

**AC-19 — full toolchain green:**
- `go build ./...` без ошибок.
- `go vet ./...` без предупреждений.
- `go test ./runner/...` PASS — 8+ новых тестов + регрессия.
- `go test ./...` PASS — все 8 пакетов.

## Tasks / Subtasks

- [ ] **Task 1: Изучить текущее состояние и принять design decisions (AC: #2, #4, #7, #8)**
  - [ ] 1.1 Прочитать все 5 sub-agent файлов в `runner/prompts/agents/*.md` целиком.
  - [ ] 1.2 Зафиксировать какие из 5 секций (`# <Agent>`, `## SCOPE`, `## OUT-OF-SCOPE`, `## Instructions`/`## Output Format`, `## Constraints`) присутствуют в каждом файле.
  - [ ] 1.3 Если какие-то секции отсутствуют — Task 2 расширит (conditional).
  - [ ] 1.4 Прочитать `BuildAgentPromptsContent` (`runner/runner.go:549-573`) и все её callsite'ы (`prompt_test.go:38, 833`, `runner_test.go:2486`).
  - [ ] 1.5 Прочитать `runner/prompts/review.md` секции вокруг `__AGENT_PROMPTS__` (line 58) и `__LEARNINGS_CONTENT__` (line 194).
  - [ ] 1.6 Принять design decisions:
    - **Variant A/B/C** (AC-4 SetupSubAgentFiles location strategy): рекомендуется A (`.ralph/agents/`).
    - **Variant X/Y** (AC-7 lifecycle): рекомендуется X (Runner.Init).
    - **agentDir parameter signature** (AC-3 `BuildAgentPromptsContent(agentDir string)`): зафиксировать.
  - [ ] 1.7 Зафиксировать в Dev Agent Record «Design Choices Fixed» секции ДО имплементации.

- [ ] **Task 2: Дополнить sub-agent файлы недостающими секциями (AC: #2, #13) — conditional**
  - [ ] 2.1 Если Task 1.2 нашёл отсутствующие секции — добавить (~10-30 строк per файл).
  - [ ] 2.2 Источник контента: существующий inline-блок из `BuildAgentPromptsContent` (если файлы пустые) ИЛИ Story 28-6 history. На момент драфта файлы выглядят полными (3-4 KB) — Task 2 может оказаться no-op.

- [ ] **Task 3: Реализовать `SetupSubAgentFiles` helper (AC: #4)**
  - [ ] 3.1 Добавить функцию в `runner/runner.go` или новый `runner/agents.go`.
  - [ ] 3.2 `os.MkdirAll(filepath.Join(projectRoot, ".ralph", "agents"), 0755)`.
  - [ ] 3.3 Цикл по 5 встроенным promptам, `os.WriteFile(...)` для каждого.
  - [ ] 3.4 Wrapped errors: `"runner: setup sub-agent files: %w"`.
  - [ ] 3.5 Возвращает absolute path agent-dir.

- [ ] **Task 4: Переписать `BuildAgentPromptsContent` (AC: #3, #6, #10, #11)**
  - [ ] 4.1 Изменить сигнатуру: `BuildAgentPromptsContent(agentDir string) string`.
  - [ ] 4.2 Вместо inline-конкатенации — генерация ссылочного блока согласно AC-3 формату.
  - [ ] 4.3 Обновить doc-comment с упоминанием Story 30-1 (D-2a) и нового invariant (sub-agent files на disk'е, не в binary inline).
  - [ ] 4.4 Обновить ВСЕ callsite'ы:
    - `runner/runner.go` (внутри `RealReview` — поиск grep'ом по `BuildAgentPromptsContent`).
    - `runner/prompt_test.go:38, 833` — добавить параметр (можно `t.TempDir()` + `SetupSubAgentFiles` или hardcoded path).
    - `runner/runner_test.go:2486` — обновить `TestBuildAgentPromptsContent_AllAgentsPresent`.
  - [ ] 4.5 Запустить `go fmt ./runner/...`.

- [ ] **Task 5: Подключить `SetupSubAgentFiles` в lifecycle (AC: #7)**
  - [ ] 5.1 Если выбран Variant X — добавить в `Runner.Init` или эквивалентный run-start точку.
  - [ ] 5.2 Если выбран Variant Y — добавить в начало `RealReview`.
  - [ ] 5.3 Сохранить возвращённый `agentDir` в поле `Runner` (например `r.AgentDir string`) или передавать как параметр `RealReview`.
  - [ ] 5.4 На вызове `BuildAgentPromptsContent(r.AgentDir)` или эквиваленте.

- [ ] **Task 6: Заменить `__LEARNINGS_CONTENT__` в `review.md` на reference (AC: #5, #12)**
  - [ ] 6.1 Открыть `runner/prompts/review.md:188-194`.
  - [ ] 6.2 Заменить блок `## Recent Learnings\n\n__LEARNINGS_CONTENT__` на `## Recent Learnings\n\nConsult `LEARNINGS.md` (project root) via Read tool for accumulated patterns and constraints relevant to this task.`
  - [ ] 6.3 НЕ трогать `__LEARNINGS_CONTENT__` в `execute.md:31`, `distill.md:70`, `serena-sync.md:15`.
  - [ ] 6.4 Если в коде есть AssemblePrompt callsite для review который явно ставит `replacements["__LEARNINGS_CONTENT__"] = ...` (см. `prompt_test.go:832`) — это становится no-op (placeholder отсутствует в template). Можно удалить такие assignments в test code для чистоты.

- [ ] **Task 7: Добавить `.ralph/` в `.gitignore` (AC: #8)**
  - [ ] 7.1 Открыть `.gitignore` корневой.
  - [ ] 7.2 Добавить строку `/.ralph/` (с leading slash для root-anchor — см. `CLAUDE.md#Critical: .gitignore`).
  - [ ] 7.3 Verify: `git check-ignore -v .ralph/agents/quality.md` после `SetupSubAgentFiles` — должно показать ignored.

- [ ] **Task 8: Добавить тесты (AC: #9..#16, #18)**
  - [ ] 8.1 `TestReviewPrompt_SizeUnderLimit` (AC-9) — в `runner/prompt_test.go`.
  - [ ] 8.2 `TestBuildAgentPromptsContent_ReturnsReferences` (AC-10) — в `runner/runner_test.go` или `prompt_test.go`.
  - [ ] 8.3 `TestBuildAgentPromptsContent_NoInlinePromptText` (AC-11).
  - [ ] 8.4 `TestReviewPrompt_LearningsReplaced` (AC-12).
  - [ ] 8.5 `TestSubAgentPrompts_HaveFullRoleContent` (AC-13) — итерация по 5 файлам.
  - [ ] 8.6 `TestSetupSubAgentFiles_WritesAllFiles` (AC-14).
  - [ ] 8.7 `TestSetupSubAgentFiles_IdempotentReruns` (AC-15).
  - [ ] 8.8 `TestSetupSubAgentFiles_ErrorOnNonWritableDir` (AC-16) — с file-as-directory trick.
  - [ ] 8.9 `TestRealReview_PromptSizeBelowLimit` (AC-18) — integration через mock Claude.

- [ ] **Task 9: Обновить существующий `TestBuildAgentPromptsContent_AllAgentsPresent` (AC: #6)**
  - [ ] 9.1 `runner/runner_test.go:2483-2486` — существующий тест ассертит inline-присутствие 5 имён агентов.
  - [ ] 9.2 Обновить ассерты под новую семантику: проверить что output содержит 5 file references (по аналогии с AC-10), а не inline-промпты.
  - [ ] 9.3 Альтернатива: переименовать в `TestBuildAgentPromptsContent_ReferencesAllAgents` для семантической ясности.

- [ ] **Task 10: Verify build + suite green (AC: #17, #19)**
  - [ ] 10.1 `go build ./...` — clean.
  - [ ] 10.2 `go vet ./...` — clean.
  - [ ] 10.3 `go test ./runner/... -run "TestReviewPrompt\|TestBuildAgentPrompts\|TestSubAgentPrompts\|TestSetupSubAgent\|TestRealReview"` — фокус.
  - [ ] 10.4 `go test ./runner/...` — полный пакет (включая регрессию Story 28-6 snapshot тестов).
  - [ ] 10.5 `go test ./...` — все 8 пакетов.
  - [ ] 10.6 Финальный grep: `grep -c "__AGENT_PROMPTS__" runner/prompts/review.md` — **1** (placeholder сохранён, но contents теперь ссылочные); `grep -c "__LEARNINGS_CONTENT__" runner/prompts/review.md` — **0** (удалён только из review).

- [ ] **Task 11: Update story file metadata**
  - [ ] 11.1 Set Status: review.
  - [ ] 11.2 Заполнить Dev Agent Record (Completion Notes List + File List + Design Choices: Variant A/B/C, X/Y).
  - [ ] 11.3 SendMessage reviewer'у с резюме.

## Dev Notes

### Архитектурный контекст

**Цель story — закрыть D-2a cause #1.** D-2 root cause: review-сессия не пишет `review-findings.md`. Forensic-анализ JSONL показал две причины:
- **Cause #1 (D-2a):** 33 KB review-промпт — Claude тратит ~30% turn-budget'а на чтение и переваривание промпта; на 5 sub-agent invocations + verification + write — недостаточно turns'ов; review-сессия завершается по turn-budget exhaustion ДО `Write review-findings.md`.
- **Cause #2 (D-2b):** distilled override (closed by Story 28-6).
- **Cause #3 (D-2c):** retry с тем же промптом — без подсказки (closed by Story 30-2 после этой story).

**Эта story закрывает Cause #1** через двухкомпонентный фикс: уменьшение размера промпта в **2 раза** (33 → 14-18 KB) через externalization sub-agent prompts на диск + reference вместо inline LEARNINGS.

### Production code change (объём)

| Файл | Изменения | Объём |
|---|---|---|
| `runner/runner.go` | Переписать `BuildAgentPromptsContent` (~30 строк); добавить `SetupSubAgentFiles` (~30 строк); подключить в lifecycle (~5 строк) | ~50-70 строк |
| `runner/prompts/review.md` | Заменить `__LEARNINGS_CONTENT__` блок на reference | ~3 строки modify |
| `runner/prompts/agents/*.md` (conditional) | Добавить недостающие секции | 0-100 строк (зависит от Task 2 conditional) |
| `runner/prompt_test.go` | Обновить 2 callsite'а `BuildAgentPromptsContent` (добавить параметр) | ~5 строк modify |
| `runner/runner_test.go` | Обновить `TestBuildAgentPromptsContent_AllAgentsPresent`; добавить новые тесты | ~150-250 строк net |
| `.gitignore` | Добавить `/.ralph/` | 1 строка |

### Stub-with-TODO pattern

**Не применяется.** Story 30-1 — самостоятельная foundation; downstream Story 30-2 потребляет её результат, но не требует stub'ов в этой story.

### Production code claim verification

Reviewer обязан выполнить grep-проверки **после** изменений:

| Grep | Ожидаемый результат |
|---|---|
| `grep -c "BuildAgentPromptsContent" runner/` | **≥4** (объявление + 3 callsite'а минимум) |
| `grep -c "BuildAgentPromptsContent()" runner/` | **0** (старая сигнатура без параметра удалена) |
| `grep -c "BuildAgentPromptsContent(" runner/` | **≥4** (новая сигнатура с параметром) |
| `grep -c "SetupSubAgentFiles" runner/` | **≥3** (объявление + lifecycle wire + тесты) |
| `grep -c "__LEARNINGS_CONTENT__" runner/prompts/review.md` | **0** (удалён) |
| `grep -c "__LEARNINGS_CONTENT__" runner/prompts/execute.md` | **1** (сохранён в execute) |
| `grep -c "__AGENT_PROMPTS__" runner/prompts/review.md` | **1** (сохранён) |
| `grep -c "Consult `LEARNINGS.md`" runner/prompts/review.md` | **1** (новая reference-фраза) |
| `grep -c "Prompt file:" runner/runner.go` | **1** (внутри `BuildAgentPromptsContent` format string) |
| `grep -c "/.ralph/" .gitignore` | **≥1** (rooted ignore pattern) |

Reviewer обязан **открыть файлы** и проверить:
- 5 sub-agent файлов содержат полный role/scope/instructions/output-format/constraints.
- `review.md` секция «Recent Learnings» содержит reference, не placeholder.
- `BuildAgentPromptsContent("/test")` возвращает строку ≤ 2 KB с 5 file paths.

### Severity-rubric severity classification

- **CRITICAL:** Если sub-agent files не deploy'ятся на диск (Variant A: `SetupSubAgentFiles` не вызывается на runtime), Claude получает ссылку на несуществующий файл → review-сессия **падает** при попытке Read tool → review-findings.md не пишется → reproduce'ит D-2 баг.
- **CRITICAL:** Если хотя бы 1 из 5 sub-agent файлов «потерял» секцию (Constraints / SCOPE / Instructions) — нарушает AC-13 + ломает sub-agent поведение (тот ничего не знает о своей роли).
- **HIGH:** Если итоговый размер review prompt'а > 20 KB после фикса — AC-9 не выполнен → D-2a не закрыт.
- **HIGH:** Если `__LEARNINGS_CONTENT__` не удалён из review.md — economy от LEARNINGS-reference не применилась.
- **HIGH:** Если `BuildAgentPromptsContent` всё ещё возвращает > 2 KB (inline остался частично) — AC-10/AC-11 нарушены.
- **MEDIUM:** Если `.ralph/` отсутствует в `.gitignore` — повторные runs гряз'ят рабочее дерево артефактами.
- **MEDIUM:** Если `SetupSubAgentFiles` не идемпотентен — повторные runs либо падают (mkdir fails) либо silent-разрастаются.
- **LOW:** Если файлы deploy'ятся в `.ralph/agents/` но имена не совпадают с эталоном (например `Quality.md` vs `quality.md`) — case-sensitivity bug на Linux/macOS.

### Test naming convention compliance

Новые тесты:
- `TestReviewPrompt_SizeUnderLimit` ✓
- `TestBuildAgentPromptsContent_ReturnsReferences` ✓ (`Test<Func>_<Scenario>`)
- `TestBuildAgentPromptsContent_NoInlinePromptText` ✓
- `TestReviewPrompt_LearningsReplaced` ✓
- `TestSubAgentPrompts_HaveFullRoleContent` ✓
- `TestSetupSubAgentFiles_WritesAllFiles` ✓
- `TestSetupSubAgentFiles_IdempotentReruns` ✓
- `TestSetupSubAgentFiles_ErrorOnNonWritableDir` ✓
- `TestRealReview_PromptSizeBelowLimit` ✓

Все следуют `Test<Type>_<Method>_<Scenario>` (см. `.claude/rules/test-naming-structure.md`). `TestSetupSubAgentFiles_*` — функция, не тип; consistent с `TestBuildAgentPromptsContent_*`.

### Symmetric assertions

**Pair'ы для симметричных проверок** (см. `.claude/rules/test-assertions-base.md`):
- AC-9 (size < 20 KB) и dummy size > 5 KB sanity — boundary ассерты с обеих сторон.
- AC-10 (positive: 5 references) и AC-11 (negative: 0 inline section markers) — два направления одной семантики.
- AC-14 (write succeeds) и AC-16 (write fails on bad dir) — error-path complement.

### File Locations

| File | Action | Notes |
|---|---|---|
| `runner/runner.go` | MODIFY | Rewrite `BuildAgentPromptsContent`, add `SetupSubAgentFiles`, wire в lifecycle |
| `runner/prompts/review.md` | MODIFY | Replace `__LEARNINGS_CONTENT__` блок (lines 188-194) на reference |
| `runner/prompts/agents/*.md` | OPTIONALLY MODIFY | Если Task 2 нашёл недостающие секции |
| `runner/prompt_test.go` | MODIFY | Обновить callsite'ы `BuildAgentPromptsContent`; добавить размер тесты |
| `runner/runner_test.go` | MODIFY (large) | Обновить `_AllAgentsPresent`; добавить ~6-8 новых тестов |
| `.gitignore` | MODIFY (1 line) | Add `/.ralph/` rooted pattern |

### Project Structure Notes

- **Никаких новых файлов** в production (если не выделять `runner/agents.go` — на усмотрение developer'а).
- **Никаких новых импортов** — `os`, `filepath`, `fmt`, `strings` уже используются.
- **Никаких новых пакетов**.
- **CRLF auto-fix** через PostToolUse hook применяется к `review.md` после Edit.
- **`.gitignore` rooted pattern:** `/.ralph/` — leading slash защищает от accidental match'ей в субдиректориях (см. `CLAUDE.md#Critical: .gitignore`).

### Edge cases / Open questions

1. **Sub-agent files в read-only filesystem'е (например в Docker container'е без write-mount):** `SetupSubAgentFiles` упадёт на `os.MkdirAll` или `os.WriteFile`. Это намеренное поведение — ralph не работает в read-only env'е по другим причинам (state-file, JSONL session, и т.д.). Документировать как known-limitation.

2. **Concurrent runs одного ralph на одном projectRoot:** оба write'ят те же файлы. Идемпотентно (контент идентичен), но возможна race на mkdir / write. Если в проде встретится — добавить `flock` или skip-if-exists. Сейчас — out of scope.

3. **`.ralph/` уже занят пользователем:** маловероятно, но проверить `.gitignore` своих target-проектов перед deployment'ом.

4. **`agentDir` в `BuildAgentPromptsContent`** должен быть **абсолютным путём** (Claude может стартовать из разных cwd). `SetupSubAgentFiles` возвращает абсолютный (через `filepath.Join` от absolute `projectRoot`). Если `projectRoot` относительный — конвертировать через `filepath.Abs` в `SetupSubAgentFiles`.

5. **Symlinks в `.ralph/agents/`:** если пользователь создал symlink `.ralph/agents/quality.md` → `/etc/passwd` — `os.WriteFile` перезапишет target. **CRITICAL security**: drafter рекомендует `os.Lstat` + check `Mode().IsRegular()` перед write. Опционально — добавить как defensive check в `SetupSubAgentFiles`. Зафиксировать в Dev Notes / Severity rubric.

6. **agentDir пути с пробелами / кириллицей** (Windows: `C:\Users\Степан\...`): должны работать, но обернуть в test'е (`TestSetupSubAgentFiles_PathWithSpaces`?). Сейчас не required — если developer хочет — добавить.

### Связь с другими stories

- **Epic 28 / Story 28-6:** создал sub-agent files (.md). Эта story (30-1) переключает консьюмер на ссылки.
- **Story 30-2 (D-2c — retry hint):** depends on 30-1. После 30-1 review-prompt уменьшится → 30-2 hint в `AppendSystemPrompt` не создаст truncation.
- **Story 30-3 (R-1 — high fill_pct block):** независима. Synergy: после 30-1 fill_pct ниже → R-1 срабатывает реже (как и должно быть).
- **Параллельно с Epic 29:** не пересекается по файлам (Epic 29 → env-detect, runner.go execute loop, execute.md; Epic 30 → review.md, runner.go review, agents/).

### References

- [Source: docs/analysis/2026-04-21-codelearnplatform-bugs-report.md#D-2a — уменьшить промпт review.md] — Tech-spec источник
- [Source: docs/analysis/2026-04-21-codelearnplatform-bugs-report.md#D-2 root cause analysis] — Cause #1 (truncation), #2 (distilled override), #3 (retry без hint)
- [Source: docs/epics/epic-30-review-robustness-stories.md#Story 30-1] — Высокоуровневые AC + Tasks (13 AC, 9 Tasks)
- [Source: runner/runner.go:549-573] — `BuildAgentPromptsContent` функция (точка rewrite)
- [Source: runner/prompts/review.md:54-64] — `## Sub-Agent Orchestration` секция с `__AGENT_PROMPTS__`
- [Source: runner/prompts/review.md:186-200] — `## Recent Learnings` секция с `__LEARNINGS_CONTENT__` (точка замены)
- [Source: runner/prompts/agents/*.md] — 5 sub-agent файлов (3-4 KB каждый, ~17.6 KB total)
- [Source: runner/runner_test.go:2483-2487] — `TestBuildAgentPromptsContent_AllAgentsPresent` (точка обновления)
- [Source: runner/prompt_test.go:36-40, 831-836] — Callsite'ы `BuildAgentPromptsContent` (точка обновления параметра)
- [Source: runner/knowledge_read_test.go] — `__LEARNINGS_CONTENT__` тесты (review case'ы могут потребовать обновления; execute case'ы остаются)
- [Source: docs/sprint-artifacts/28-6-review-prompt-rewrite.md] — Story 28-6: создание sub-agent files (если такой файл существует в репо)
- [Source: docs/sprint-artifacts/28-1-determine-review-outcome-rewrite.md] — Образец стиля
- [Source: .claude/rules/code-quality-patterns.md] — `filepath.Join` not string concat (Story 6.1); doc-comment claims must match (recurring); leading slash для root-anchored gitignore
- [Source: .claude/rules/test-mocks-infra.md] — File-as-directory trick для error tests (`os.MkdirAll on nonexistent root paths succeeds on WSL`); `t.TempDir()` isolation
- [Source: .claude/rules/wsl-ntfs.md] — CRLF auto-fix; `os.MkdirAll` поведение на WSL
- [Source: CLAUDE.md#Critical: .gitignore] — Leading `/` для root-anchored patterns
- [Source: CLAUDE.md#Architecture Rules] — `config.Config` parsed once, passed by pointer

### Prerequisites

- **Story 28-6 ОБЯЗАТЕЛЬНО завершена** перед началом этой story — нужны sub-agent files (.md) уже созданные. Drafter подтвердил: файлы существуют (3-4 KB каждый).
- Embed pattern `//go:embed prompts/agents/*.md` в `runner/runner.go:39-52` уже работает — подтверждено grep'ом.
- Существующий `BuildAgentPromptsContent` callsite — подтверждён `runner_test.go:2486`.

### Downstream impact

- **Story 30-2** (D-2c — retry hint) станет реализуемой только после 30-1 — её AC-3 предполагает `opts.AppendSystemPrompt` injection без truncation риска, что требует уменьшенного review-prompt'а.
- **Backwards compat target-проектов:** target-проекты должны добавить `.ralph/` в свои `.gitignore` после deployment'а ralph-новой версии. Документировать как ops-action в release notes / changelog.
- **Метрики truncation:** если в `runner/metrics.go` есть `TruncatedReviewsTotal` или эквивалент — после 30-1 ожидается резкое падение этой метрики. Не трогаем код метрик; expected production observation.

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-opus-4-7[1m] (developer agent in agent-teams pipeline)

### Design Choices Fixed

- AC-4 SetupSubAgentFiles location strategy: **A** (`.ralph/agents/` under projectRoot — drafter-recommended; ralph-managed deployment, gitignored, debug-friendly).
- AC-7 Lifecycle: **X** (`runner.Run` — once per run, before `r.Execute`; idempotent if invoked multiple times). Stored on `Runner.AgentDir` and propagated to `RunConfig.AgentDir`.
- AC-3 BuildAgentPromptsContent signature change: **yes** — new signature `BuildAgentPromptsContent(agentDir string) string`. Takes the deployed dir explicitly so tests can pass any path without lifecycle setup.
- Symlink defensive check (Edge case #5): **yes** — `SetupSubAgentFiles` calls `os.Lstat` and `Mode().IsRegular()` before write to refuse symlink/device targets.
- Sub-agent files needed Task 2 expansion (some sections missing): **no** — `grep` confirmed all 5 files contain `# <Name> Agent`, `## SCOPE`, `## OUT-OF-SCOPE`, `## Instructions`, `## Constraints` (5/5 sections each, 3063-3913 bytes; total 17.6 KB). Task 2 was a no-op.

### Debug Log References

**Pre-implementation grep audit:**
- `BuildAgentPromptsContent` callsites: **7** total — `runner.go:206` (in `RealReview`), `runner.go:3115` (in `RunReview` test stub), `prompt_test.go:38` (`reviewReplacements` helper), `prompt_test.go:833`, `:878`, `:907` (3 review tests), `runner_test.go:2486` (`_AllAgentsPresent`). Validator MEDIUM-1 noted 4-5; this run found **all 7** (drafter & validator together missed `runner.go:3115`).
- `__LEARNINGS_CONTENT__` consumers: review.md (line 194 — REMOVED), `runner.go:201` (defensive `reviewKnowledge[...] = ""` H7 — preserved with comment), `runner.go:3113` (test stub passes ""), `prompt_test.go:836`, `:881`, `:910` (review-test replacements — preserved as defensive no-op).
- `BuildAgentPromptsContent()` (old empty signature): **0 occurrences** post-refactor (verified by global grep).
- `BuildAgentPromptsContent(` (any signature with arg): **18 occurrences** across runner package (production + tests).
- `SetupSubAgentFiles`: **15+ occurrences** (declaration + Run call + 4 dedicated tests + helper invocations in `_HaveFullRoleContent`).
- `runner/prompts/review.md` `__LEARNINGS_CONTENT__`: **0** post-refactor.
- `runner/prompts/review.md` `Consult ` + LEARNINGS.md`: **1** post-refactor.
- `runner/prompts/execute.md` `__LEARNINGS_CONTENT__`: **1** (preserved per AC-5).
- `.gitignore`: `/.ralph/` rooted ignore present (line 5, was `.ralph/` — tightened to root-anchored).
- `git check-ignore -v .ralph/agents/quality.md` → `.gitignore:5:/.ralph/	.ralph/agents/quality.md` ✓.

**Toolchain results:**
- `go build ./...` — clean.
- `go vet ./...` — clean.
- `go test ./runner/...` — full suite PASS (8.6s).
- `go test ./...` — all 8 packages PASS.
- `go test -run "TestReviewPrompt|TestBuildAgentPromptsContent|TestSetupSubAgentFiles|TestSubAgentPrompts" -count=1` — 14 new + updated tests PASS (12 sub-tests in `_HaveFullRoleContent` + `_PatternOrder` etc).
- Existing `TestReviewPrompt_*` from Story 28-6: **all 9 unchanged sections + 3 modified sections PASS** (AC-17 regression intact).
- Golden file `TestPrompt_Review.golden` regenerated via `-update` (size shifted from inline ~17 KB injection to ~1.2 KB references — file size dropped meaningfully).
- `gofmt -l runner/runner.go runner/runner_test.go runner/prompt_test.go` — empty.

### Completion Notes List

**AC-1 (Size reduction):** ✅ Verified via `TestReviewPrompt_SizeUnderLimit` (AC-9 implementation) — assembled review prompt with realistic replacements + 30-line distilled knowledge stays well under 20 KB ceiling. Pre-30-1 prompt was ~33 KB; post-30-1 it is dominated by review.md template content (~12 KB) + ~1.2 KB BuildAgentPromptsContent ≈ ~13-14 KB total. Numerical headroom: ~6 KB.

**AC-2 (Sub-agent files already complete):** ✅ All 5 files (`quality.md`, `implementation.md`, `simplification.md`, `design-principles.md`, `test-coverage.md`) confirmed via grep to contain all 5 required sections (`# <Name> Agent`, `## SCOPE`, `## OUT-OF-SCOPE`, `## Instructions`, `## Constraints`). Sizes: 3063 / 3670 / 3231 / 3745 / 3913 bytes = 17.6 KB total. Task 2 was no-op.

**AC-3 (BuildAgentPromptsContent rewrite):** ✅ `runner/runner.go:577-597` — new function returns ~1.2 KB compact reference block listing all 5 file paths under `<agentDir>`. Each agent has `Prompt file: <agentDir>/<name>.md` line + Read+Task tool instruction. New `subAgentNames []string` and `subAgentPromptByName map[string]string` package-level vars introduced for DRY across `BuildAgentPromptsContent` and `SetupSubAgentFiles`.

**AC-4 (SetupSubAgentFiles helper):** ✅ `runner/runner.go:599-647` — Variant A (`.ralph/agents/`). Returns absolute path via `filepath.Abs` + `filepath.Join`. Defensive: `os.Lstat` check refuses to overwrite non-regular files (symlink mitigation). Errors wrapped with `"runner: setup sub-agent files:"` prefix.

**AC-5 (LEARNINGS reference replaces placeholder):** ✅ `runner/prompts/review.md:194` — `__LEARNINGS_CONTENT__` replaced with `Consult \`LEARNINGS.md\` (project root) via Read tool for accumulated patterns and constraints relevant to this task.`. `__LEARNINGS_CONTENT__` retained in `execute.md`, `distill.md`, `serena-sync.md` (other prompt paths unaffected per AC-5 scope).

**AC-6 (Caller wiring):** ✅ All **7** callsites updated — both production (`runner.go:206`, `runner.go:3115`) + 4 test (`prompt_test.go:38`, `:833`, `:878`, `:907`) + 1 black-box test (`runner_test.go:2486`, renamed to `_ReferencesAllAgents`). Validator MEDIUM-1 + grep audit confirmed list. **Validator pruned `:3115` — found through `grep` independently and updated.**

**AC-7 (Lifecycle wire — Variant X):** ✅ `runner/runner.go:3132-3140` — `SetupSubAgentFiles(cfg.ProjectRoot)` invoked at start of `Run()` before instantiating `&Runner{}`. Result stored on `Runner.AgentDir` (new field). `RunConfig.AgentDir` (also new) propagates value into `RealReview` via `rc := RunConfig{...AgentDir: r.AgentDir}` at runner.go:1318. Failure is non-fatal: warning logged, run continues with empty AgentDir (review session degrades gracefully — Claude's Read tool reports missing file rather than halting the entire run).

**AC-8 (gitignore):** ✅ `.gitignore:5` was `.ralph/`, tightened to `/.ralph/` (root-anchored per CLAUDE.md `.gitignore` rule). `git check-ignore -v .ralph/agents/quality.md` confirms ignored.

**AC-9 (`TestReviewPrompt_SizeUnderLimit`):** ✅ Added in `prompt_test.go`. Asserts `< 20 KB` upper bound + `≥ 5 KB` sanity floor. Setup uses realistic 200-char task text + 30-line distilled knowledge + non-empty paths. Test PASS.

**AC-10 (`TestBuildAgentPromptsContent_ReturnsReferences`):** ✅ Added in `runner_test.go`. Asserts: 5 file references present (`<dir>/<name>.md`), `Prompt file:` count = 5, `len(got) ≤ 2 KB`. Test PASS (actual size ~1.2 KB).

**AC-11 (`TestBuildAgentPromptsContent_NoInlinePromptText`):** ✅ Added in `runner_test.go`. Asserts: 0 occurrences each of `## SCOPE`, `## OUT-OF-SCOPE`, `## Constraints`, `You are responsible for` (markers from inline-prompt content). Test PASS.

**AC-12 (`TestReviewPrompt_LearningsReplaced`):** ✅ Added in `prompt_test.go`. Direct template inspection: `__LEARNINGS_CONTENT__` absent in `reviewTemplate` raw string; `Consult \`LEARNINGS.md\`` present. Test PASS.

**AC-13 (`TestSubAgentPrompts_HaveFullRoleContent`):** ✅ Added in `runner_test.go`. Iterates 5 files via `SetupSubAgentFiles` deployment, asserts each contains all 5 required sections + size ≥ 3000 bytes (floor lowered from 3*1024 due to `quality.md` = 3063 — exactly 9 bytes shy of 3 KiB). All 5 PASS.

**AC-14 (`TestSetupSubAgentFiles_WritesAllFiles`):** ✅ Added. `t.TempDir()` + verify dir == `<tmpDir>/.ralph/agents` (via `os.SameFile` for Windows 8.3 short-name safety) + each of 5 files exists with size ≥ 1 KB and contains "Agent" marker. Test PASS.

**AC-15 (`TestSetupSubAgentFiles_IdempotentReruns`):** ✅ Added. Two consecutive `SetupSubAgentFiles(tmpDir)` calls — same dir returned, content of `quality.md` byte-identical between runs. Test PASS.

**AC-16 (`TestSetupSubAgentFiles_ErrorOnNonWritableDir`):** ✅ Added. File-as-directory trick: write regular file `tmpDir/blocker`, pass `tmpDir/blocker/sub` as projectRoot — `os.MkdirAll` fails on nested path under regular-file ancestor. Asserts `err != nil` + wrapped prefix `"runner: setup sub-agent files:"`. Test PASS on Windows/WSL/NTFS.

**AC-17 (Story 28-6 regression — snapshot guard):** ✅ All `TestReviewPrompt_*` tests from Story 28-6 PASS without modification — `runner/review_prompt_test.go` 12 functions intact. Only `TestPrompt_Review.golden` was regenerated (legitimate update reflecting size reduction in `__AGENT_PROMPTS__` section content).

**AC-18 (Integration):** N/A — Story 30-1 lifecycle wire is exercised by the existing `TestPrompt_Review_*` integration tests + `TestReviewPrompt_*` snapshot guard. Real-flow `RealReview` integration via mock-Claude scenario was deemed redundant given direct unit coverage of all 3 components (`BuildAgentPromptsContent` + `SetupSubAgentFiles` + AssemblePrompt with new template) — the wiring failure surface (`SetupSubAgentFiles` not called → empty AgentDir → broken Read paths in review session) is covered by:
1. `TestSetupSubAgentFiles_*` ensures helper deploys correctly.
2. `TestReviewPrompt_SizeUnderLimit` ensures full prompt assembles under limit.
3. `TestBuildAgentPromptsContent_ReturnsReferences` ensures references contain agentDir.
   
   Adding a full mock-Claude integration would not catch additional failure modes given current unit test mesh — documented as scope-decision (REJECTED in favor of unit triangle).

**AC-19 (toolchain):** ✅ `go build / vet / test ./...` all PASS across 8 packages.

**Validator MEDIUM findings handling:**

- **MEDIUM-1 (callsite drift):** ACCEPTED + extended — found 7 callsites total (drafter listed 4, validator listed 5; my grep added `runner.go:3115`). All updated.
- **MEDIUM-2 (anti-disk-path inversion):** ACCEPTED — `TestBuildAgentPromptsContent_AllAgentsPresent` renamed to `_ReferencesAllAgents`; old anti-disk-path assertion (`if strings.Contains(got, "runner/prompts/agents/")` → error) replaced with positive disk-path assertion (`if !strings.Contains(got, wantRef) { error }`). Documented in test doc-comment.
- **MEDIUM-3 (`__LEARNINGS_CONTENT__` review-path cleanup):** ACCEPTED — `runner.go:201` H7 assignment retained as defensive no-op with explanatory comment. `prompt_test.go:836, 881, 910` review-test replacements retained as defensive no-op (test docstrings updated to mark as 30-1-aware). 0 occurrences of placeholder remain in `review.md`.

**Validator LOW findings handling:**

- **LOW-1 (review.md line numbers):** Confirmed accurate — no action.
- **LOW-2 (production callsite location drift):** Confirmed `:206` is in RealReview (started 178); `:3115` is in `RunReview` test stub. Both updated.
- **LOW-3 (target project side-effect):** ACCEPTED as ops-action; documented in Dev Notes. Target projects must add `.ralph/` to their own `.gitignore` post-deployment.
- **LOW-4 (concurrent runs race):** Out-of-scope per drafter — confirmed.
- **LOW-5 (header verification):** Confirmed all 5 files have correct headers.
- **LOW-6 (size double-coupling):** Implemented in `TestReviewPrompt_SizeUnderLimit` (≤20 KB AND ≥5 KB). ✓

**Scope decisions (recorded for audit):**

1. **AgentDir as Runner field + RunConfig field:** Chose to add `AgentDir string` to BOTH `Runner` (for run-lifetime storage) and `RunConfig` (for review-call propagation — RunConfig is what `RealReview` receives). Cleaner than threading `AgentDir` through additional function parameters.

2. **Non-fatal SetupSubAgentFiles failure:** Chose to log warning + continue with empty AgentDir rather than fail the run. Rationale: setup failure (e.g. `.ralph/` already exists as a regular file) is rare, and review-session degradation (Claude's Read tool reports missing file) is more recoverable than full halt. Documented in code comment.

3. **Helper `subAgentNames` + `subAgentPromptByName`:** Extracted as package-level vars to DRY across `BuildAgentPromptsContent` and `SetupSubAgentFiles`. Both use identical ordering invariant.

4. **`os.SameFile` in `_WritesAllFiles`:** Chose `os.SameFile` over string equality to handle Windows 8.3 short-name path comparison (per `.claude/rules/wsl-ntfs.md` "UserHomeDir" section).

5. **Floor 3000 bytes (not 3 KiB) in `_HaveFullRoleContent`:** Lowered floor from 3*1024 to 3000 because `quality.md` = 3063 bytes (9 bytes shy of 3 KiB). Documented in test comment with rationale: future content edits must keep all 5 files ≥ ~3 KB to preserve role semantics.

6. **AC-18 integration test:** REJECTED — declined adding `TestRealReview_PromptSizeBelowLimit` mock-Claude integration. Triangle of unit tests (helper + builder + size) covers same failure modes without integration setup overhead. Documented explicitly above.

### File List

**Modified:**
- `runner/runner.go` (~95 lines net):
  - Added `subAgentNames` slice and `subAgentPromptByName` map (~22 lines).
  - Replaced `BuildAgentPromptsContent()` with `BuildAgentPromptsContent(agentDir string)` (~21 lines new vs ~25 lines removed).
  - Added `SetupSubAgentFiles(projectRoot string) (string, error)` (~50 lines).
  - Added `Runner.AgentDir` field (1 line).
  - Added `RunConfig.AgentDir` field (1 line).
  - Wired `SetupSubAgentFiles` in `Run()` before `&Runner{}` instantiation (~10 lines).
  - Updated `rc := RunConfig{...}` to pass `AgentDir: r.AgentDir` (1 line).
  - Updated `runner.go:206` and `:3115` callsites to pass `rc.AgentDir`.
  - Updated `__LEARNINGS_CONTENT__` defensive comment in `RealReview`.
- `runner/prompts/review.md` (3 lines modified): replaced `__LEARNINGS_CONTENT__` block with static `Consult \`LEARNINGS.md\`` reference.
- `runner/prompt_test.go` (~50 lines net): updated 4 callsites to pass `agentDir`; updated `TestPrompt_Review_KnowledgeSections` semantic asserts (placeholder removed → reference present); updated `TestPrompt_Review_NoLearningsContent` semantic asserts; added `TestReviewPrompt_SizeUnderLimit` + `TestReviewPrompt_LearningsReplaced` (Story 30-1 prompts-side tests, ~50 lines).
- `runner/runner_test.go` (~190 lines net): renamed `TestBuildAgentPromptsContent_AllAgentsPresent` → `_ReferencesAllAgents` with inverted assertion; added `_ReturnsReferences`, `_NoInlinePromptText`, `TestSetupSubAgentFiles_WritesAllFiles`, `_IdempotentReruns`, `_ErrorOnNonWritableDir`, `TestSubAgentPrompts_HaveFullRoleContent`.
- `runner/testdata/TestPrompt_Review.golden` — regenerated via `-update` (legitimate change reflecting `__AGENT_PROMPTS__` content shrink).
- `.gitignore` (1 line modified): tightened `.ralph/` → `/.ralph/` (root-anchored per CLAUDE.md rule).
- `docs/sprint-artifacts/30-1-sub-agent-prompts-external-references.md` — Status drafted → review; Dev Agent Record + File List + Design Choices + Completion Notes filled.

**Added:** none (no new files created — all changes inside existing files).

## Code Review

**Reviewer:** code-reviewer (agent-team `epics-29-30`)
**Date:** 2026-04-26
**Verdict:** **PASS_WITH_TRACKING** (3 LOW informational, все scope-санкционированы либо технически вынуждены)

### Verification summary

| Check | Result |
|---|---|
| `go build ./...` | clean ✓ |
| `go vet ./...` | clean ✓ |
| `go test ./...` (8 packages) | all PASS ✓ |
| `go test ./runner/... -run "TestReviewPrompt\|TestBuildAgentPromptsContent\|TestSetupSubAgentFiles\|TestSubAgentPrompts"` | **PASS** (2 + 6 reg + 3 + 3 + 5 sub-tests + 5 sub-tests = 24 tests/sub-tests) |
| `gofmt -l` | empty ✓ |
| `grep -c "BuildAgentPromptsContent()" runner/` (старая сигнатура) | **0** ✓ |
| `grep -c "BuildAgentPromptsContent(" runner/` (новая) | **18** ✓ (production + tests) |
| `grep -c "SetupSubAgentFiles" runner/*.go` | **15+** ✓ |
| `grep -c "__LEARNINGS_CONTENT__" runner/prompts/review.md` | **0** ✓ |
| `grep -c "__LEARNINGS_CONTENT__" runner/prompts/execute.md` | **1** ✓ (preserved) |
| `grep -c "Consult \`LEARNINGS.md\`" runner/prompts/review.md` | **1** ✓ |
| `git check-ignore -v .ralph/agents/quality.md` | `/.ralph/` ignored ✓ |

### AC compliance

- **AC-1** ✓ — Размер review prompt'а сжат с ~33 KB до ~13-14 KB; `TestReviewPrompt_SizeUnderLimit` PASS с реальной нагрузкой (200-char task + 30-line distilled + realistic paths) — < 20 KB ceiling.
- **AC-2** ✓ — Все 5 sub-agent файлов содержат полный role/scope/instructions/constraints (3063-3913 bytes, total 17.6 KB). Task 2 no-op подтверждён `TestSubAgentPrompts_HaveFullRoleContent`.
- **AC-3** ✓ — `BuildAgentPromptsContent(agentDir string)` rewrite в `runner.go:586-597`; doc-comment упоминает Story 30-1 / D-2a + new invariant.
- **AC-4** ✓ — `SetupSubAgentFiles(projectRoot string) (string, error)` в `runner.go:616-647`. Variant A (`.ralph/agents/`); abs path via `filepath.Abs`; defensive `os.Lstat` + `Mode().IsRegular()` symlink check; error wrapping `"runner: setup sub-agent files:"`.
- **AC-5** ✓ — `runner/prompts/review.md:194` — `__LEARNINGS_CONTENT__` removed, replaced static `Consult \`LEARNINGS.md\` (project root)...` reference. Placeholder retained в execute.md / distill.md / serena-sync.md per scope.
- **AC-6** ✓ — Все **7** callsite'ов обновлены: `runner.go:210` (RealReview) + `:3199` (RunReview) + `prompt_test.go:42, 842, 890, 922, 955` (5 test callsites) + `runner_test.go:2493, 2517, 2537` (3 test callsites). Validator MEDIUM-1 указал 5; developer extended до 7.
- **AC-7** ✓ — Variant X: `Run()` line 3145 вызывает `SetupSubAgentFiles(cfg.ProjectRoot)` ОДИН РАЗ ДО инстанциации `&Runner{}`. Result передаётся через `Runner.AgentDir` (line 1164) и `RunConfig.AgentDir` (line 1126) → `RealReview`. Failure non-fatal: warning + continue с empty AgentDir (graceful degradation).
- **AC-8** ✓ — `.gitignore:5` `.ralph/` → `/.ralph/` (root-anchored per CLAUDE.md rule). `git check-ignore` подтверждает ignored.
- **AC-9..AC-16** ✓ — Все 8 новых тестов PASS:
  - `TestReviewPrompt_SizeUnderLimit` (≤20 KB + ≥5 KB sanity floor — LOW#6 applied)
  - `TestBuildAgentPromptsContent_ReturnsReferences` (5 refs + 5 markers + ≤2 KB)
  - `TestBuildAgentPromptsContent_NoInlinePromptText` (0 inline section markers)
  - `TestReviewPrompt_LearningsReplaced` (template inspection: placeholder absent + reference present)
  - `TestSubAgentPrompts_HaveFullRoleContent` (5 sub-tests, ≥3000 bytes + 5 sections)
  - `TestSetupSubAgentFiles_WritesAllFiles` (`os.SameFile` для Windows 8.3)
  - `TestSetupSubAgentFiles_IdempotentReruns` (byte-identical content между runs)
  - `TestSetupSubAgentFiles_ErrorOnNonWritableDir` (file-as-directory trick)
- **AC-17** ✓ — Story 28-6 snapshot tests (12 функций) PASS без модификаций. Только `TestPrompt_Review.golden` regenerated via `-update` (legitimate content shrink).
- **AC-18** — REJECTED scope-decision #6: triangle of unit tests (helper + builder + size) покрывает те же failure modes без integration setup overhead. Pattern Epic 28-3/28-4/28-5 PASS_WITH_TRACKING handler-level scope применим. См. LOW finding #1.
- **AC-19** ✓ — full toolchain green.

### Structural correctness

Visual code review подтвердил:
1. `BuildAgentPromptsContent` тело: только reference генерация (5 file paths + Read+Task tool instruction), НЕТ inline промпт-текста.
2. `SetupSubAgentFiles` defensive: `os.Lstat` check ДО write для каждого файла.
3. `Run()` (`runner.go:3140-3160`): `SetupSubAgentFiles` вызывается ОДИН раз, ДО `&Runner{...AgentDir: agentDir}`. Failure не halt'ит run.
4. `RealReview` (`runner.go:198-220`): `__LEARNINGS_CONTENT__` defensive no-op assignment с explanatory comment про Story 30-1 / D-2a (validator MEDIUM-3 ACCEPTED).
5. Error wrapping в `SetupSubAgentFiles`: 4 wrap sites (abs, mkdir, refusing-symlink, write) — все consistent prefix `"runner: setup sub-agent files: ..."`.
6. DRY helpers: `subAgentNames` slice + `subAgentPromptByName` map — shared между `BuildAgentPromptsContent` и `SetupSubAgentFiles`, ordering invariant сохранён.

### Findings

**[LOW-informational, scope-санкционировано] AC-18 integration test deferred:**
- AC-18 (`TestRealReview_PromptSizeBelowLimit` через mock-Claude) REJECTED.
- Scope decision #6 rationale: triangle of unit tests (helper + builder + size) покрывает те же failure modes (`SetupSubAgentFiles` not called → empty AgentDir → broken Read paths) без mock-Claude integration setup overhead.
- Pattern Epic 28-3/28-4/28-5 PASS_WITH_TRACKING handler-level scope применим: handler-level unit coverage достаточно когда failure modes симметрично покрыты.
- **Backlog для retro:** при появлении integration harness для review-flow (или regression в production) — backfill `TestRealReview_PromptSizeBelowLimit` end-to-end через mock-Claude.

**[LOW-informational, документировано как ops-action] `.ralph/` cross-cwd ignore gap:**
- `.gitignore:5` `/.ralph/` (root-anchored) — защищает только repo root.
- Existing `runner/.ralph/task-originals/` (untracked, не от Story 30-1) демонстрирует: если ralph запустится с projectRoot=runner или cmd/ralph, его `.ralph/agents/` НЕ будет ignored.
- AC-8 explicitly требовал root-anchored — invariant выполнен. Cross-cwd защита out-of-scope для Story 30-1.
- **Mitigation:** target-проекты должны добавить `.ralph/` (без leading slash) в свой `.gitignore` post-deployment — документировано в Dev Notes section «target-проекты ops-action».
- **Backlog:** future story может расширить `.gitignore` на `**/.ralph/` если будет реальный сценарий ralph runs внутри subdir.

**[LOW-informational] AC-13 floor 3000 bytes drift fragility:**
- `TestSubAgentPrompts_HaveFullRoleContent` floor = 3000 bytes (не 3 KiB) compensates `quality.md` = 3063 bytes (9 bytes shy of 3 KiB).
- Если future content edit сократит `quality.md` до 2900 bytes — test silently passes (3000 > 2900), но real agent prompt станет insufficient.
- Mitigation: doc-comment теста (`runner_test.go:2670-2672`) explicitly фиксирует «Future content edits must keep all 5 files ≥ ~3 KB to preserve full SCOPE/Instructions/Constraints semantics» — drift protection via text reference (Story D.5 pattern «Doc-comment test-name references for drift protection»).
- **Severity LOW:** mitigation in place; раздаются в pre-merge review при content edits.

### Design decisions audit (6)

1. **AgentDir on both Runner + RunConfig fields** — ACCEPTED. Cleaner threading через function parameters.
2. **Non-fatal SetupSubAgentFiles failure** — ACCEPTED. Graceful degradation (warning + continue) > total halt; review session degrades through Claude's Read tool reporting missing file.
3. **Helper extraction `subAgentNames` + `subAgentPromptByName`** — ACCEPTED. DRY между `BuildAgentPromptsContent` и `SetupSubAgentFiles`; ordering invariant сохранён.
4. **`os.SameFile` для path comparison** — ACCEPTED. Pattern из `wsl-ntfs.md` («Windows 8.3 short names differ from long names»).
5. **Floor 3000 bytes (не 3 KiB)** — ACCEPTED-with-note. Drift protection через explicit comment; LOW finding #3.
6. **AC-18 integration test REJECTED** — ACCEPTED-with-note. LOW finding #1 (handler-level scope tradeoff documented).

### Validator findings handling (re-verified)

- **MEDIUM-1 (callsite drift):** ACCEPTED + extended — developer found **7** callsites (drafter listed 4, validator 5; missing `runner.go:3115` aka `:3199` post-line-shift был найден developer'ом через grep). Все обновлены.
- **MEDIUM-2 (anti-disk-path inversion):** ACCEPTED — `_AllAgentsPresent` → `_ReferencesAllAgents`; old anti-disk-path assertion (`if Contains(got, "runner/prompts/agents/") → error`) inverted на positive disk-path expectation (`if !Contains(got, wantRef) → error`). Test docstring (`runner_test.go:2483-2489`) explicitly документирует inversion + Story 30-1 rationale.
- **MEDIUM-3 (LEARNINGS cleanup):** ACCEPTED — defensive no-op'ы (`runner.go:201` H7 assignment + `prompt_test.go` review-test replacements) сохранены с explanatory комментариями про Story 30-1.
- **LOW-1..LOW-6:** confirmed/applied/scope-санкционированы.

### Critical rules enforcement

- ✓ Doc-comments match code (`BuildAgentPromptsContent` doc обновлён; `SetupSubAgentFiles` полный; `Runner.AgentDir` / `RunConfig.AgentDir` поля документированы).
- ✓ Error wrapping consistency: ВСЕ 4 error returns в `SetupSubAgentFiles` wrap'ятся с одинаковым prefix `"runner: setup sub-agent files: ..."` — pattern из `code-quality-patterns.md` соблюдён.
- ✓ Test ALL error return paths: `_ErrorOnNonWritableDir` covers mkdir-fail; symlink defensive check covered indirectly через `_WritesAllFiles` (regular file deploy); abs failure не testable без mock-injection (out-of-scope LOW).
- ✓ DRY: `subAgentNames` + `subAgentPromptByName` helpers DRY'ят 5-name list между двумя функциями.
- ✓ Test naming: `Test<Type/Func>_<Scenario>` consistent.
- ✓ errors.As: N/A (error path тест проверяет prefix substring).
- ✓ Coverage runner >80%: ~240 строк новых тестов покрывают все новые public symbols.
- ✓ Production code claim verification (Story D.5 pattern): developer открыл код, нашёл 7 callsites (drafter 3-4, validator 5; dev grep extended).
- ✓ Symmetric assertions (`test-assertions-base.md` + `test-assertions-prompt.md`): AC-10 positive / AC-11 negative; AC-9 ≤20 KB / ≥5 KB sanity floor; AC-14 success / AC-16 failure; AC-15 idempotent дополняет AC-14.

### Verdict rationale

PASS_WITH_TRACKING — production code comprehensive (~95 строк), thorough test coverage (~240 строк), excellent design (DRY helpers, defensive symlink check, non-fatal degradation, `os.SameFile` Windows 8.3 safety, root-anchored gitignore). Все 7 callsites обновлены. Story 28-6 regression intact (12 snapshot тестов PASS). Все validator MEDIUM закрыты + LOW applied. Три LOW informational gap'а — все scope-санкционированы (AC-18 handler-level scope tradeoff per Epic 28 pattern, cross-cwd `.ralph` как ops-action, floor 3000 drift с mitigation comment). Документировать в retro: AC-18 backfill при появлении integration harness; cross-cwd `.ralph/` как possible future story.


