# Story v3-4.3: CodeContext extraction

Status: done

## Story

As a developer,
I want code context extracted from completed wave results,
so that next wave's tasks reference real files and exports, not assumptions.

## Acceptance Criteria

**AC-6.3.1:** extractCodeContext в `t.TempDir()` с git repo возвращает file list

**Given** git repo with recent commits in `t.TempDir()`
**When** `extractCodeContext(cfg, budget)` is called
**Then** returns file list with exported symbols for Go files

**AC-6.3.2:** Go files -- exported symbols extracted via regex

**Given** Go files in git diff
**When** `extractCodeContext` processes them
**Then** extracts exported symbols via regex (`^(func|type|var|const)\s+[A-Z]`)

**AC-6.3.3:** Non-Go files -- только имена

**Given** non-Go files in git diff
**When** `extractCodeContext` processes them
**Then** includes only file names (no symbol extraction)

**AC-6.3.4:** Output <= budget (по символам, приблизительно)

**Given** large diff exceeding budget
**When** `extractCodeContext` runs
**Then** output is trimmed to approximately fit within budget characters

**AC-6.3.5:** Пустой diff -- пустая строка (не ошибка)

**Given** no recent commits (empty diff)
**When** `extractCodeContext` runs
**Then** returns empty string (not error)

## Tasks / Subtasks

- [ ] Task 1: Реализовать `extractCodeContext` в `cmd/ralph/plan.go` (AC: все)
  - [ ] 1.1 Определить функцию `extractCodeContext(cfg *config.Config, budget int) (string, error)` -- unexported, в `cmd/ralph/plan.go`
  - [ ] 1.2 Шаг 1: выполнить `git diff --name-only HEAD~N..HEAD` через `exec.CommandContext(ctx, "git", ...)` с `cmd.Dir = cfg.ProjectRoot` -- получить список изменённых файлов
  - [ ] 1.3 Шаг 2: для Go-файлов (`.go` расширение) -- прочитать файл через `os.ReadFile`, извлечь exported symbols через regex `^(func|type|var|const)\s+([A-Z]\w*)`
  - [ ] 1.4 Шаг 3: для не-Go файлов -- включить только имя файла
  - [ ] 1.5 Шаг 4: форматировать результат: `## Code Context from Wave N\n\nCreated/modified files:\n- file1.go (exports: Type1, Func1)\n- file2.ts\n`
  - [ ] 1.6 Шаг 5: trim до budget -- по строкам, приоритет: exported symbols > file names
  - [ ] 1.7 Пустой diff (пустой stdout от git) -- вернуть `""`, не ошибку
  - [ ] 1.8 Git command failure -- вернуть `""`, не ошибку (graceful degradation: контекст -- nice-to-have, не блокирующий)
- [ ] Task 2: Определить regex для exported symbols в package scope (AC: 6.3.2)
  - [ ] 2.1 `var exportedSymbolRe = regexp.MustCompile(...)` в package scope `cmd/ralph/plan.go`
  - [ ] 2.2 Pattern: `` `^(func|type|var|const)\s+([A-Z]\w*)` `` -- ловит exported func, type, var, const
  - [ ] 2.3 НЕ использовать `go/parser` или `go/ast` -- только regex (AD-2: KISS)
- [ ] Task 3: Создать тесты в `cmd/ralph/plan_test.go` (AC: все)
  - [ ] 3.1 `TestExtractCodeContext_GoFiles` -- t.TempDir с git init, создать Go файл с exported/unexported symbols, commit, проверить что exported найдены, unexported отфильтрованы (AC-6.3.1, 6.3.2)
  - [ ] 3.2 `TestExtractCodeContext_NonGoFiles` -- файлы `.ts`, `.md` -- только имена в output (AC-6.3.3)
  - [ ] 3.3 `TestExtractCodeContext_BudgetTrim` -- большой diff с множеством файлов, budget=100, проверить len(output) <= budget (AC-6.3.4)
  - [ ] 3.4 `TestExtractCodeContext_EmptyDiff` -- пустой repo (нет коммитов) -- пустая строка, nil error (AC-6.3.5)
  - [ ] 3.5 `TestExtractCodeContext_MixedFiles` -- смесь Go и non-Go файлов: Go с exports, non-Go без
  - [ ] 3.6 `go test -race ./cmd/ralph/... -count=1` проходит

## Dev Notes

### Архитектурный контекст

`extractCodeContext` -- unexported функция в `cmd/ralph/plan.go`. Находится в `cmd/ralph/` (не в `plan/`) согласно AD-2: CodeContext extraction -- ответственность cmd/, plan/ не должен знать как парсить файлы.

Функция вызывается из wave loop (Story 4.5) после каждой волны для извлечения контекста реального кода. Результат передаётся в `plan.GenerateWave()` через `WaveOpts.CodeContextSummary`.

### Архитектурное решение AD-2

**KISS: text-based, без AST.** Нет `go/parser`, нет `go/ast`. Только `os.ReadFile` + regex. Это покрывает ~80% пользы за 20% сложности. AST-enrichment -- post-MVP.

### Алгоритм

```
1. git diff --name-only HEAD~N..HEAD → список файлов
2. Для каждого файла:
   a. Если .go:
      - os.ReadFile
      - regex scan: ^(func|type|var|const)\s+([A-Z]\w*)
      - format: "- file.go (exports: Type1, Func1)"
   b. Иначе:
      - format: "- file.ext"
3. Trim до budget (по строкам)
4. Wrap: "## Code Context from Wave N\n\nCreated/modified files:\n{lines}"
```

### Git Command

```go
cmd := exec.CommandContext(ctx, "git", "diff", "--name-only", "HEAD~1..HEAD")
cmd.Dir = cfg.ProjectRoot
output, err := cmd.Output()
```

**ВАЖНО:** `N` в `HEAD~N` -- это количество коммитов для анализа. Для MVP использовать `HEAD~1` (только последний коммит). Позже может стать конфигурируемым. Если git command fails (нет коммитов, не git repo) -- graceful degradation: вернуть пустую строку.

### Regex для exported symbols

```go
var exportedSymbolRe = regexp.MustCompile(`^(?:func|type|var|const)\s+([A-Z]\w*)`)
```

Объявить в package scope `cmd/ralph/plan.go`. НИКОГДА inline compile.

### Budget Trimming

Budget задаётся в символах (int). Алгоритм:
1. Собрать все строки результата
2. Суммировать длины
3. Если sum > budget -- обрезать с конца (последние файлы -- наименее приоритетные)
4. Exported symbols имеют приоритет: Go файлы с exports идут первыми в output

### Graceful Degradation

CodeContext -- nice-to-have контекст для следующей волны. Если git недоступен, нет коммитов, файлы не читаются -- вернуть пустую строку, не ошибку. Это позволяет wave loop продолжать работу даже без контекста.

### Тестирование с реальным git

Тесты используют `t.TempDir()` + `git init` + реальные коммиты. Паттерн из проекта (см. `runner/git_test.go`):

```go
func initGitRepo(t *testing.T) string {
    t.Helper()
    dir := t.TempDir()
    runGit(t, dir, "init")
    runGit(t, dir, "config", "user.email", "test@test.com")
    runGit(t, dir, "config", "user.name", "Test")
    return dir
}

func runGit(t *testing.T, dir string, args ...string) {
    t.Helper()
    cmd := exec.Command("git", args...)
    cmd.Dir = dir
    if out, err := cmd.CombinedOutput(); err != nil {
        t.Fatalf("git %v: %v\n%s", args, err, out)
    }
}
```

**ВАЖНО из CLAUDE.md:** Никогда не хардкодить default branch name ("master") -- использовать `git rev-parse --abbrev-ref HEAD` после init.

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ использовать `go/parser` или `go/ast` -- AD-2 explicitly запрещает AST parsing
- НЕ импортировать `plan/` из этой функции -- она в cmd/ralph/ и уже может импортировать plan/, но extractCodeContext должна быть self-contained
- НЕ использовать `regexp.Compile` inline -- только `regexp.MustCompile` в package scope
- НЕ использовать `exec.Command` без context -- только `exec.CommandContext(ctx)`
- НЕ блокировать wave loop при ошибке git -- graceful degradation (пустая строка)
- НЕ использовать `bufio.Scanner` -- `strings.Split(content, "\n")` + regex (проектный паттерн)
- НЕ хардкодить "master" -- использовать git rev-parse для branch name

### Project Structure Notes

- `cmd/ralph/plan.go` -- СУЩЕСТВУЮЩИЙ файл, добавить `extractCodeContext` и `exportedSymbolRe`
- `cmd/ralph/plan_test.go` -- СУЩЕСТВУЮЩИЙ файл, добавить тесты для `extractCodeContext`
- Функция unexported (строчная буква) -- используется только внутри `cmd/ralph/`
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей. `os/exec` уже в stdlib. `regexp` уже используется

### References

- [Source: docs/epics-planner-v3.md#Story 4.3: CodeContext extraction] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 6.3] -- AC-6.3.1..AC-6.3.5, алгоритм
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#AD-2] -- KISS, text-based, без AST
- [Source: docs/project-context.md#Subprocess] -- exec.CommandContext pattern
- [Source: docs/project-context.md#File I/O] -- strings.Split + regex pattern
- [Source: cmd/ralph/plan.go] -- существующий файл, куда добавляется функция
- [Source: cmd/ralph/plan_helpers.go] -- вспомогательные функции plan subcommand
- [Source: runner/git_test.go] -- паттерн тестирования с реальным git repo

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-opus-4-6

### Debug Log References

N/A

### Completion Notes List

- Added extractCodeContext function to cmd/ralph/plan.go (unexported)
- Added exportedSymbolRe regex in package scope for exported Go symbols
- Added extractExportedSymbols helper for Go file symbol extraction
- Go files: extracts exported func/type/var/const via regex (AC-6.3.2)
- Non-Go files: includes only file names (AC-6.3.3)
- Budget trimming: removes lines from end, then truncates if needed (AC-6.3.4)
- Graceful degradation: git errors and empty diff return empty string (AC-6.3.5)
- Added 5 tests: GoFiles, NonGoFiles, BudgetTrim, EmptyDiff, MixedFiles
- Tests use real git repos with initial commit + second commit pattern
- All cmd/ralph tests pass: go test ./cmd/ralph/... -count=1 OK

### File List

- `cmd/ralph/plan.go` — +extractCodeContext, +exportedSymbolRe, +extractExportedSymbols
- `cmd/ralph/plan_test.go` — +5 test functions, +testRunGit, +testInitGitRepo helpers
