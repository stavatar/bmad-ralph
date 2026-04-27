# Story 32-0: Полное логирование ошибок от всех внешних команд (фундамент Эпика 32)

Status: drafted

## Story

Как разработчик ралфа, диагностирующий сбой на production smoke-test, я хочу чтобы все внешние команды (git, pnpm, vitest, claude CLI, sh -c verify) сохраняли полный текст ошибки в логе, чтобы помощник Клод (диагностика Эпика 31), Эпик 29 ENV_SETUP recovery и я сами могли видеть реальные причины сбоев. Сейчас 14 callsite'ов в `runner/git.go` используют `cmd.Output()` который теряет stderr — невозможно установить причину `git stash: push: exit status 1` без воспроизведения локально.

Эта задача — **фундамент Эпика 32**: 32-2a (анализ stash failures) явно блокируется до её деплоя; косвенно весь эпик выигрывает (точная диагностика Эпика 31, точные LEARNINGS, точные ENV_SETUP recovery actions).

## Контекст

### Триггер story

Production smoke-test 2026-04-27 на codeLearnPlatform: задача `app.ts rewrite` (task:067935) застряла на 13 сессиях / 30 минут. Часть petли — `git stash: push: exit status 1` (7 повторов на одной задаче). При попытке собрать stderr в logs обнаружилось: текст ошибки stash потерян. `runner/git.go:340` использует `pushCmd.Output()` который записывает stderr только в дочерний процесс и **отбрасывает** его, оставляя caller'а только с обёрнутым `*exec.ExitError`. Аналогичная проблема в 13 других callsite'ах git.go и в нескольких местах runner.go / cmd/ralph/plan.go.

Корневая причина дефекта v1: «Stash не передаёт `--include-untracked`» — была неверной (флаг уже добавлен Story 29-4, см. `runner/git.go:338`). Реальная причина неизвестна **именно потому что** stderr теряется. Story 32-0 закрывает этот инфраструктурный gap; Story 32-2a после деплоя 32-0 проведёт классификацию stash failures на новых stderr-снимках.

### Источники истины

Проверено grep'ом по HEAD (`feat/epic9-alt`):

| File | Lines | Pattern | Метод |
|---|---|---|---|
| `runner/git.go` | 60 | `cmd.Output()` | HealthCheck/git-dir |
| `runner/git.go` | 83 | `cmd.Run()` | HealthCheck/symbolic-ref HEAD (без stdout/stderr capture; нужен stderr для отличия detached HEAD от других сбоев) |
| `runner/git.go` | 94 | `cmd.Output()` | HealthCheck/status --porcelain |
| `runner/git.go` | 109 | `cmd.Output()` | HeadCommit |
| `runner/git.go` | 120 | `cmd.Output()` | RestoreClean (`_, err := cmd.Output()`) |
| `runner/git.go` | 139 | `cmd.Output()` | DiffStats/--numstat |
| `runner/git.go` | 186 | `cmd.Output()` | DirtyFiles/status |
| `runner/git.go` | 213 | `addCmd.Output()` | AutoCommit/add -u |
| `runner/git.go` | 219 | `commitCmd.Output()` | AutoCommit/commit -m |
| `runner/git.go` | 233 | `cmd.Output()` | EnsureTaskMarker/log -1 |
| `runner/git.go` | 245 | `amendCmd.Output()` | EnsureTaskMarker/commit --amend |
| `runner/git.go` | 260 | `cmd.Output()` | LogOneline |
| `runner/git.go` | 301 | `cmd.Output()` | LogForTask |
| `runner/git.go` | 330 | `statusCmd.Output()` | Stash/status pre-check |
| `runner/git.go` | 340 | `pushCmd.Output()` | **Stash/push — корневой случай Bug C-2 stash** |
| `runner/git.go` | 368 | `cmd.CombinedOutput()` | StashPop — **хороший образец** (CombinedOutput используется для substring-match на CONFLICT) |
| `runner/runner.go` | 1634 | `parentCmd.Output()` | rev-parse `parent~1` (taskBaseSHA для review diff) |
| `runner/runner.go` | 3582 | `cmd.Output()` | progressFiles/status --porcelain |
| `runner/runner.go` | 3611 | `cmd.Output()` | getFileTree/ls-files (graceful: errors swallowed return "") |
| `runner/escalation.go` | 216 | `cmd.CombinedOutput()` | RunVerifyCommand — **хороший образец**, нужно DEBUG-логирование |
| `runner/escalation.go` | 1267 | `cmd.CombinedOutput()` | gitShow — **хороший образец**, нужно DEBUG-логирование |
| `cmd/ralph/plan.go` | 307 | `cmd.Output()` | extractCodeContext/diff --name-only (graceful: error → "" graceful return) |
| `cmd/ralph/plan.go` | 589 | `cmd.Run()` | createWaveTag/git tag (WARN при fail без stderr текста) |
| `session/session.go` | 97-105 | `var stderrBuf bytes.Buffer; cmd.Stderr = &stderrBuf` | **канонический образец захвата stderr — не трогать** |

**Подсчёт «14 callsite'ов в runner/git.go»** в Epic spec соответствует строкам 60, 94, 109, 120, 139, 186, 213, 219, 233, 245, 260, 301, 330, 340 — это все `cmd.Output()` callsite'ы кроме `cmd.CombinedOutput()` на 368 (StashPop) и `cmd.Run()` на 83 (symbolic-ref HEAD). Story 32-0 расширяет 14 → 15 (включая `cmd.Run()` на 83) для полноты, но сохраняет «14» как канонический счётчик `cmd.Output()`.

### Существующие инварианты (не ломать)

- **`session/session.go:97-105` контракт `RawResult.Stderr`** — расширяем callers (новые helper'ы), не сам контракт.
- **`runner/git.go:368` StashPop substring-match на `CombinedOutput`** — `config.ErrStashPopConflict` детектируется через `strings.Contains(combined, "CONFLICT")`. Замена на разделённый stdout/stderr должна сохранить детекцию (combined = stdout+stderr).
- **`runner/escalation.go:209-230` RunVerifyCommand truncation на `DefaultVerifyOutputMax`** — оставить, добавить DEBUG-логирование сверху без замены `CombinedOutput`.
- **`runner/runner.go:3611` getFileTree graceful degradation** — `out, err := cmd.Output(); if err != nil { return "" }` намеренно swallows error. После замены на helper — error всё ещё swallowed на этом уровне (graceful), но stderr попадает в DEBUG-лог.
- **`cmd/ralph/plan.go:305-310` extractCodeContext graceful degradation** — то же поведение.
- **Story 29-4 `--include-untracked`** на `runner/git.go:338` — оставить как есть, помогает stash, причина текущих сбоев другая.

## Acceptance Criteria

### Структурные изменения (AC-1..AC-7b)

**AC-1 (helper RunCommandCapture):** Создан новый файл `runner/exec_helper.go`. Содержит:
```go
// RunCommandCapture executes cmd, capturing stdout and stderr separately into
// in-memory buffers and measuring wall-clock duration. Stderr is ALWAYS
// returned (even when err == nil) — callers pass it into WrapExecError or
// DEBUG-level logs. Duration is ALWAYS returned (zero only when cmd.Run() did
// not start) — callers log it as `duration_ms` to satisfy AC-4 timing
// observability without per-callsite time.Now() bookkeeping.
//
// Stderr is truncated only when total bytes written to the pipe exceed
// MaxCapturedStderrSize (1 MB). Truncation appends a marker
// "[stderr truncated, total N bytes]" so the size of the dropped tail is
// visible in logs. Truncation never silently drops data without the marker.
//
// stdout is NOT subject to MaxCapturedStderrSize (callers parse stdout structurally).
//
// Use this helper instead of cmd.Output() / cmd.Run() for any external command
// whose stderr is diagnostic signal (git, claude CLI, sh -c verify, etc.).
// Counter-example: session/session.go:97-105 already captures stderr via
// per-call buffer and is the canonical pattern this helper generalizes.
func RunCommandCapture(ctx context.Context, cmd *exec.Cmd) (stdout []byte, stderr []byte, duration time.Duration, err error)
```
Реализация: настраивает `cmd.Stdout = &stdoutBuf` и `cmd.Stderr = <truncating writer>` где truncating writer ограничивает запись `MaxCapturedStderrSize` байт и проставляет marker при overflow. Засекает `start := time.Now()` перед `cmd.Run()`, вычисляет `duration := time.Since(start)` после. Возвращает `(stdoutBuf.Bytes(), stderrBytes, duration, err)`. Контракт: stderr и duration возвращаются **всегда**, даже при `err == nil` или `err == nil && cmd.Run` exit=0. Контекст `ctx` — не используется внутри (cmd уже создан с CommandContext); параметр оставлен для consistency и будущей telemetry. **Duration в return tuple** закрывает AC-4 «логирование длительности» без per-callsite `time.Now()` обвязки.

**AC-1b (helper RunCommandCapture без context):** Реализация `RunCommandCapture` ДОЛЖНА работать корректно когда `cmd` создан через обычный `exec.Command` (без context) — `cmd/ralph/plan.go:587 createWaveTag` использует именно такой паттерн. AC-1 контракт допускает оба варианта.

**AC-2 (14 callsite'ов в runner/git.go):** Все 14 `cmd.Output()` callsite'ов в `runner/git.go` (lines 60, 94, 109, 120, 139, 186, 213, 219, 233, 245, 260, 301, 330, 340) заменены на `RunCommandCapture` ИЛИ ручной паттерн `var stderrBuf bytes.Buffer; cmd.Stderr = &stderrBuf; out, err := cmd.Output()`. Stderr попадает в обёрнутую ошибку через `WrapExecError`. Sentinel-классификация (например, `ErrDirtyTree`, `ErrDetachedHead`, `ErrMergeInProgress`) **сохраняется** — wrapping должно использовать `errors.Join` или такой же `%w` паттерн который сохраняет `errors.Is` semantics для существующих sentinel'ов в HealthCheck. Тесты `TestExecGitClient_HealthCheck_*` (если есть) продолжают PASS.

**AC-2b (cmd.Run() на runner/git.go:83):** `cmd.Run()` на line 83 (symbolic-ref HEAD) расширен ручным захватом stderr через `var stderrBuf bytes.Buffer; cmd.Stderr = &stderrBuf` ИЛИ заменён на `RunCommandCapture` с проигнорированным stdout. При `*exec.ExitError` (detached HEAD) stderr включается в обёртку через `WrapExecError`, sentinel `ErrDetachedHead` сохраняется через `%w`.

**AC-3 (helper WrapExecError):** В `runner/exec_helper.go` объявлен:
```go
// WrapExecError standardizes external-command error wrapping. Format:
//   "runner: <op>: exit <code>: <stderr-trimmed>: <inner err>"
// When stderr is empty:
//   "runner: <op>: <inner err>"
// When err is *exec.ExitError, exitCode is taken from err.ExitCode(); otherwise
// the "exit <code>:" segment is omitted entirely. inner err is preserved via %w
// so callers' errors.Is / errors.As continue to work.
func WrapExecError(op string, stderr []byte, err error) error
```
Параметр `cmd` (упомянутый в Epic spec AC-3 v2.1) **не нужен** — все нужные данные (op, stderr, err) передаются явно; передача `*exec.Cmd` создала бы coupling с пакетом `os/exec` без выгоды.

**AC-4 (RunVerifyCommand DEBUG-логирование):** `runner/escalation.go:209 RunVerifyCommand` уже использует `CombinedOutput` (хороший образец) — оставить. Добавить:
- DEBUG-level лог ПЕРЕД `cmd.Run`: `log.Debug("verify command starting", "command", cfg.VerifyCommand, "dir", cfg.ProjectRoot)`.
- INFO-level лог ПОСЛЕ `cmd.Run` если `err != nil`: `log.Info("verify command failed", "command", cfg.VerifyCommand, "duration", elapsed, "stderr_snippet", first 4KB of output)`.
- DEBUG-level лог ПОСЛЕ `cmd.Run` если `err == nil`: `log.Debug("verify command finished", "duration", elapsed)`.
Доступ к log: `RunVerifyCommand` — package-level функция без `Runner` receiver, поэтому log нужно либо принять параметром (`log *RunLogger`), либо использовать stderr через `fmt.Fprintf` (как `LoadEscalationState` migration block в Story 31-1). **Decision:** добавить параметр `log *RunLogger`, вызовы `RunVerifyCommand` в callsite'ах обновить пробросом `r.logger()`. Если RunLogger не доступен (тесты) — передаётся nil-safe wrapper, в этом случае логирование пропускается (graceful).

**AC-4b (gitShow DEBUG-логирование):** `runner/escalation.go:1265 gitShow` уже использует `CombinedOutput` (хороший образец) — оставить, добавить тот же набор DEBUG/INFO логов по аналогии с AC-4. Сигнатура расширяется параметром `log *RunLogger` (nil-safe).

**AC-5 (3 callsite'а в runner/runner.go):** Все три callsite'а `exec.CommandContext` в `runner/runner.go` обновлены:
1. **Line 1634** `parentCmd := exec.CommandContext(ctx, "git", "rev-parse", parts[0]+"~1")` → переход на `RunCommandCapture` с graceful degradation сохранён (текущий код игнорирует error для taskBaseSHA fallback). Stderr теперь попадает в DEBUG-лог.
2. **Line 3582** `cmd := exec.CommandContext(ctx, "git", "status", "--porcelain")` (progressFiles) → `RunCommandCapture`, error wrapped через `WrapExecError("progress files", ...)`.
3. **Line 3611** `cmd := exec.CommandContext(ctx, "git", "ls-files")` (getFileTree) → `RunCommandCapture`, graceful degradation сохранён (текущий код returns "" on error). Stderr попадает в DEBUG-лог.

**AC-5b (чек-лист exec.Command callsite'ов вне runner/git.go и runner/runner.go):** Все callsite'ы перечислены и обработаны:
1. **`runner/escalation.go:1265 gitShow`** — `CombinedOutput()` сохранён; добавлено DEBUG/INFO-логирование (см. AC-4b). Параметр `log *RunLogger` добавлен.
2. **`runner/escalation.go:209 RunVerifyCommand`** — `CombinedOutput()` сохранён; добавлено DEBUG/INFO-логирование (см. AC-4). Параметр `log *RunLogger` добавлен.
3. **`cmd/ralph/plan.go:305 extractCodeContext`** — текущий `cmd.Output()` с graceful return-empty при error. Заменено на `runner.RunCommandCapture` (импорт `github.com/bmad-ralph/bmad-ralph/runner`) ИЛИ задокументировано в doc-comment "graceful degradation acceptable, stderr loss intentional" если cross-package import нежелателен. **Decision:** **заменить** — поскольку `runner` это leaf-toward-root в зависимости-графе и `cmd/ralph` уже импортирует `runner` (см. `cmd/ralph/exit.go`).
4. **`cmd/ralph/plan.go:587 createWaveTag`** — текущий `cmd.Run()` с WARN на fail. Заменено на `runner.RunCommandCapture`; WARN-сообщение теперь содержит stderr (текст ошибки git, например `tag already exists, fatal: tag 'foo' already exists`). Сигнатура `createWaveTag(pw io.Writer, projectRoot, runID string, waveNum int)` расширена ровно настолько чтобы захватить stderr — `pw io.Writer` достаточен для WARN-вывода.

**AC-6 (cmd/ralph/plan.go обработан per AC-5b):** AC-5b пункты 3-4 закрывают `cmd/ralph/plan.go` exec.Command callsite'ы. Заменены на `RunCommandCapture` (preferred) — graceful degradation сохраняется через явное игнорирование error на caller-стороне; stderr попадает в WARN-сообщение для `createWaveTag` и в DEBUG-лог (если доступен logger) для `extractCodeContext`. Альтернатива «задокументировать как graceful degradation acceptable» **отвергнута** — Эпик 32 фундамент именно про устранение stderr loss.

**AC-7 (MaxCapturedStderrSize = 1 MB):** Stderr **не обрезается** ниже `MaxCapturedStderrSize = 1 * 1024 * 1024` байт (1 MiB) при логировании ошибки на ERROR/WARN level. Контракт: stderr — основной диагностический сигнал, обрезание ниже 1 MB противоречит цели задачи. При превышении 1 MiB — обрезать с маркером ровно `[stderr truncated, total N bytes]` где `N` — фактическое количество байт, попытавшихся записаться в pipe (а не размер сохранённого buffer'а). Truncation **допустим** только для DEBUG-level success-логов с локальным лимитом ~4KB (отдельная tunable константа `DefaultStderrSnippetSize = 4 * 1024`, но **не** через truncation в helper — помощь обрезает уже-захваченный buffer на caller-уровне через `string(stderr[:min(len(stderr), DefaultStderrSnippetSize)])`).

**AC-7b (расположение констант):** Константы `MaxCapturedStderrSize` и `DefaultStderrSnippetSize` определены в `runner/exec_helper.go` рядом с helper-функциями. Doc-comment'ы:
```go
// MaxCapturedStderrSize bounds the stderr buffer in RunCommandCapture to 1 MB.
// Rationale: 1 MB is enough to capture the largest realistic git/pnpm/vitest
// stderr (typical: 1-50 KB; pathological pre-commit hook loops: 100-500 KB).
// Setting the bound higher (e.g., unlimited) would risk OOM on broken verify
// scripts that emit gigabytes (observed in production smoke-test 2026-04-27).
// Setting it lower (e.g., 64 KB) would silently truncate the stash error class
// that motivated this story.
const MaxCapturedStderrSize = 1 * 1024 * 1024

// DefaultStderrSnippetSize bounds DEBUG-level success-log stderr snippets at
// 4 KB. Used by callers to format short DEBUG diagnostics; not enforced by
// RunCommandCapture itself.
const DefaultStderrSnippetSize = 4 * 1024
```

### Тесты (AC-8..AC-10b)

**AC-8 (capture stderr on failure):** `TestRunCommandCapture_CapturesStderrOnFailure` — выполняет `sh -c "echo to_stdout; echo to_stderr 1>&2; exit 1"` (на Windows: `cmd.exe /c` эквивалент или `sh.exe` через WSL — см. Dev Notes); проверяет:
1. `stderr` содержит `to_stderr`,
2. `stdout` содержит `to_stdout`,
3. `err != nil` (`*exec.ExitError`, exit code = 1),
4. `WrapExecError("test op", stderr, err)` строка содержит `to_stderr` И `exit 1` И `test op`.

**AC-9 (capture stderr on success):** `TestRunCommandCapture_CapturesStderrOnSuccess` — выполняет `sh -c "echo to_stderr 1>&2"` (exit=0); проверяет:
1. `stderr` содержит `to_stderr`,
2. `err == nil`,
3. `len(stdout) == 0`.

**AC-10 (WrapExecError format):** Два теста:
1. `TestWrapExecError_FormatWithStderr` — `WrapExecError("git stash", []byte("fatal: nothing to stash"), &exec.ExitError{...exit=1})` → строка содержит `runner: git stash:`, `exit 1`, `fatal: nothing to stash`, и обёрнутая ошибка детектируется через `errors.Is(wrapped, &exec.ExitError{})`.
2. `TestWrapExecError_FormatWithoutStderr` — `WrapExecError("git stash", []byte{}, errors.New("inner"))` → строка `runner: git stash: inner` (нет двоеточия `exit N`, нет двойного двоеточия).

**AC-10b (overflow truncation):** `TestRunCommandCapture_StderrOverflow_Truncated` — выполняет команду генерирующую 2 MB+ stderr, например `sh -c "yes 'x' | head -c 2097152 1>&2; exit 1"` (точно 2 MiB); проверяет:
1. `len(stderr) <= MaxCapturedStderrSize + ~64` (запас на marker),
2. `bytes.Contains(stderr, []byte("[stderr truncated, total "))`,
3. парсинг `total N` через regex даёт `N >= 2_000_000`.

**AC-10c (graceful degradation preservation):** `TestExtractCodeContext_GitFails_GracefulDegradation` — мочит `git diff` через `chdir в `t.TempDir()` (нет `.git`); `extractCodeContext` возвращает `("", nil)` (graceful), но логи (если RunLogger проброшен) содержат stderr-снимок. Защищает от регрессии текущего graceful-поведения.

**AC-10d (RunCommandCapture без context):** `TestRunCommandCapture_NoContextCmd` — `cmd := exec.Command("sh", "-c", "echo ok")` (без CommandContext) → `RunCommandCapture` возвращает `("ok\n", "", nil)` без panic.

**AC-10e (sentinel preservation в HealthCheck):** Existing tests `TestExecGitClient_HealthCheck_*` (если есть в `runner/git_test.go`) PASS без изменений после AC-2 рефакторинга — sentinel ошибки `ErrDirtyTree`, `ErrDetachedHead`, `ErrMergeInProgress` детектируются через `errors.Is` после WrapExecError. Если existing test'ов нет — добавить минимальный `TestExecGitClient_HealthCheck_DirtyTree_PreservesSentinel` через mock filesystem.

### Production verification (AC-11)

**AC-11 (production verification, retro):** Следующий production smoke-test (после деплоя 32-0) обнаруживает реальный текст ошибки `git stash` в логе ralph (не просто `exit status 1`). Acceptance: хотя бы 1 stderr-snippet вида `git stash: push: exit 1: fatal: ...: <inner exit error>` в `ralph-stderr.log`. Закрывает retro-предусловие для Story 32-2a.

## Tasks / Subtasks

- [ ] **T1 (read prior art):**
  - `runner/git.go` целиком (377 строк) — все 14+1 callsite'а.
  - `runner/runner.go:1620-1648` (parentCmd taskBaseSHA), `:3578-3616` (progressFiles + getFileTree).
  - `runner/escalation.go:200-230` (RunVerifyCommand), `:1255-1276` (gitShow).
  - `cmd/ralph/plan.go:295-330` (extractCodeContext), `:580-595` (createWaveTag).
  - `session/session.go:85-115` (канонический образец stderr capture).
  - Existing tests `runner/git_test.go` (если есть) для понимания HealthCheck sentinel-инвариантов.
  - `.claude/rules/code-quality-patterns.md` — Story 4.3 правило про error wrapping pass-through, Story 5.5 про error message inner content.

- [ ] **T2 (создать `runner/exec_helper.go`):** Helper `RunCommandCapture` + `WrapExecError` + константы `MaxCapturedStderrSize` и `DefaultStderrSnippetSize`. Doc-comments объясняющие почему `cmd.Output()` недостаточен и почему именно 1 MB предел (см. AC-7b doc-comment текст).

- [ ] **T3 (обновить runner/git.go — 14+1 callsite):** Заменить `cmd.Output()` → `RunCommandCapture` или manual stderr capture pattern на 14 callsite'ах + line 83 `cmd.Run()` (per AC-2b). Sentinel ошибки `ErrDirtyTree/ErrDetachedHead/ErrMergeInProgress` сохраняются через `%w` или `errors.Join`. Stash/StashPop doc-comment'ы (lines 312-326, 348-361) обновляются ссылкой на `RunCommandCapture` контракт (per T7 ниже).

- [ ] **T4 (обновить 3 callsite'а в runner/runner.go):** Line 1634 (parentCmd), 3582 (progressFiles), 3611 (getFileTree) — per AC-5. Graceful degradation у getFileTree и parentCmd сохраняется (errors swallowed на caller'е).

- [ ] **T5 (расширить runner/escalation.go RunVerifyCommand + gitShow):** Per AC-4 / AC-4b. Сигнатуры расширяются параметром `log *RunLogger` (nil-safe). Вызывающие callsite'ы (`runner.go` где-нибудь — поиск через grep) обновлены пробросом `r.logger()`.

- [ ] **T6 (обновить cmd/ralph/plan.go — 2 callsite):** Per AC-5b пункты 3-4. `extractCodeContext` (line 305) → `runner.RunCommandCapture`; `createWaveTag` (line 587) → `runner.RunCommandCapture`, WARN-сообщение теперь содержит stderr.

- [ ] **T7 (обновить doc-comments Stash / StashPop):** `runner/git.go:312-326` и `:348-361` — добавить ссылку на `RunCommandCapture` контракт. Пример: «Stash uses `RunCommandCapture` to capture stderr on failure (Story 32-0); inner error is wrapped via `WrapExecError` so callers see the actual git message (e.g., `pre-commit hook denied`) instead of bare `exit 1`».

- [ ] **T8 (тесты — 6+ сценариев):**
  - `TestRunCommandCapture_CapturesStderrOnFailure` (AC-8)
  - `TestRunCommandCapture_CapturesStderrOnSuccess` (AC-9)
  - `TestWrapExecError_FormatWithStderr` (AC-10)
  - `TestWrapExecError_FormatWithoutStderr` (AC-10)
  - `TestRunCommandCapture_StderrOverflow_Truncated` (AC-10b)
  - `TestRunCommandCapture_NoContextCmd` (AC-10d)
  - `TestExtractCodeContext_GitFails_GracefulDegradation` (AC-10c) — в `cmd/ralph/plan_test.go`.
  - `TestExecGitClient_HealthCheck_DirtyTree_PreservesSentinel` (AC-10e) — если existing test'ов нет в `runner/git_test.go`.

- [ ] **T9 (обновить vary callsite'ы RunVerifyCommand / gitShow):** grep по `RunVerifyCommand(` и `gitShow(` — все callsite'ы пробрасывают `r.logger()` (или `nil` в тестах).

- [ ] **T10 (toolchain green):**
  - `go build ./...` — clean.
  - `go vet ./...` — clean.
  - `gofmt -l runner/ cmd/ralph/` — empty.
  - `go test ./runner/... -count=1` — PASS (включая existing HealthCheck/Stash тесты).
  - `go test ./cmd/ralph/... -count=1` — PASS (plan_test обновлён).
  - `go test ./... -count=1` — все 8+ пакетов PASS.
  - **Финальный grep audit:**
    - `grep -c "cmd.Output()" runner/git.go` → **0** (все 14 callsite'ов мигрированы).
    - `grep -c "RunCommandCapture" runner/git.go` → **≥14** (helper-вызовы или manual stderrBuf pattern эквивалент — точное число зависит от паттерна).
    - `grep -c "RunCommandCapture\|stderrBuf" runner/git.go` → **≥14**.
    - `grep -c "MaxCapturedStderrSize" runner/exec_helper.go` → **≥2** (const + doc-comment self-reference).
    - `grep -c "WrapExecError" runner/exec_helper.go` → **≥2** (declaration + doc).
  - **Clean-checkout build verification (per memory rule `feedback_atomic_commits_per_story`):**
    `git stash --include-untracked && go build ./... && go test ./... && git stash pop` — PASS до атомарного коммита.

## Dev Notes

### `session/session.go:97-105` — НЕ трогать

Канонический образец захвата stderr (Epic 1):
```go
var stdoutBuf, stderrBuf bytes.Buffer
cmd.Stdout = &stdoutBuf
cmd.Stderr = &stderrBuf
err := cmd.Run()
result := &RawResult{Stdout: stdoutBuf.Bytes(), Stderr: stderrBuf.Bytes(), ExitCode: 0}
```
Helper `RunCommandCapture` **обобщает** этот паттерн (добавляя truncating writer для overflow protection). НО `session.go` использует свой собственный inline pattern и **не должен** мигрировать на `RunCommandCapture` в этой story — risk regression в session lifecycle (Stdin handling на line 93, exit code parsing на 109-114). Миграция `session.go` — отдельная backlog задача если возникнет необходимость.

### Память

- 14 git callsite'ов × 4 KB stderr buffer typical = ~56 KB max — пренебрежимо.
- 1 MB upper bound × 14 callsite'ов = 14 MB worst case (одновременно), что приемлемо (ралф single-process).
- Truncating writer на pipe — O(1) per write (только byte counter + once-set flag).

### Кросс-платформенность тестов

`sh -c` тесты не работают нативно в Windows cmd.exe shell. Решения:
1. Проверить наличие `sh.exe` в PATH через `exec.LookPath("sh")`; `t.Skip()` если нет.
2. Альтернатива: использовать `exec.Command(os.Args[0], "-test.run=TestHelperProcess", ...)` self-reexec pattern из `testutil/` (см. `runner/git_test.go` если он использует этот паттерн).

**Decision:** использовать вариант 1 (LookPath + Skip) для simplicity — тесты на CI запускаются в Linux/macOS где sh доступен; Windows-разработчикам тесты skip'аются с информативным сообщением.

### Не превращать в interface

Helper `RunCommandCapture` — простая функция, не интерфейс. Тесты mock'ируют через `exec.Command` подмену в test'ах не требуется — реальные команды (`sh -c "exit 1"`) достаточны для unit-теста.

### Доступ к RunLogger в RunVerifyCommand / gitShow

Текущая ситуация: обе функции — package-level (без `Runner` receiver). Story 31-1 LoadEscalationState столкнулась с тем же — там решение было `fmt.Fprintf(os.Stderr, ...)`. Для Story 32-0 решение **другое** — добавить параметр `log *RunLogger`:
- Преимущество: structured logging (timestamps, levels, fields) consistent с остальным runner-кодом.
- Стоимость: расширение сигнатуры. Все callsite'ы обновляются (T9).
- Nil-safety: вызовы внутри функции через wrapper `safeDebug(log, ...)` или явный `if log != nil { log.Debug(...) }`.

Если в будущем RunVerifyCommand станет методом (например, `Runner.RunVerifyCommand`) — это упростится. Сейчас параметр-проброс — minimal change.

### Сохранение sentinel ошибок в HealthCheck

`runner/git.go:HealthCheck` возвращает `ErrDirtyTree`/`ErrDetachedHead`/`ErrMergeInProgress` через `fmt.Errorf("...: %w", sentinel)`. После AC-2 рефакторинга:
```go
out, stderr, _, err := RunCommandCapture(ctx, cmd) // duration discarded inside HealthCheck (no logging here)
if err != nil {
    var exitErr *exec.ExitError
    if errors.As(err, &exitErr) {
        return errors.Join(
            fmt.Errorf("runner: git health check: %s", strings.TrimSpace(string(stderr))),
            ErrDetachedHead,
        )
    }
    return WrapExecError("git health check", stderr, err)
}
```
ИЛИ более простой вариант с `fmt.Errorf("...: %s: %w", stderr, sentinel)` — `%w` на sentinel (не на err), так что `errors.Is(retErr, ErrDetachedHead)` продолжает работать. **Decision:** второй вариант — проще, явная связь с существующим pattern на line 86.

### Why 1 MB и не 4 MB / unlimited

Production smoke-test 2026-04-27 показал stderr volume в типичном случае:
- git operations: 1-50 KB (line 340 stash: ~120 bytes typical, ~2 KB worst case).
- claude CLI: до 100-500 KB (через session.go, не через 32-0).
- Pre-commit hooks с broken loop: наблюдали 50-200 MB stderr → OOM на runner.

1 MB — баланс: достаточно для realistic worst case (вышибший 99-й процентиль) и safe upper bound против patho cases. 4 MB не дала бы существенно больше signal; unlimited опасна. Если в ретро после Story 32-0 окажется что 1 MB недостаточно — поднять константу одной строкой, не реструктуризацию.

### Параметр `cmd` в WrapExecError — отвергнут

Epic spec v2.1 AC-3 описывает `WrapExecError(op string, cmd *exec.Cmd, stderr []byte, err error) error`. Дизайн-решение Story 32-0: **не передавать** `cmd`. Причины:
1. `cmd.Args[0]` дублирует `op` параметр в большинстве случаев.
2. `cmd.Path` / `cmd.Dir` для wrapping не нужны — caller знает контекст.
3. Передача `*exec.Cmd` создаёт coupling с пакетом `os/exec` без выгоды.

Alternative-кейс: если caller хочет `cmd.Args` в сообщении — формирует op-строку явно (`fmt.Sprintf("git %s", strings.Join(cmd.Args[1:], " "))`). Это **экстра**, не дефолт.

### Атомарность коммита (per memory rule)

Story 32-0 = ОДИН commit. Содержит: `runner/exec_helper.go` (новый файл), правки в `runner/git.go`, `runner/runner.go`, `runner/escalation.go`, `cmd/ralph/plan.go`, новые/обновлённые тесты в `runner/exec_helper_test.go`, `cmd/ralph/plan_test.go` (если затронут), и обновлённые callsite'ы для RunVerifyCommand/gitShow (`runner/runner.go` — где они вызываются). НИКАКИХ semantic изменений не из этой story.

**Reviewer обязан** перед PASS: `git stash --include-untracked && go build ./... && go test ./... && git stash pop` — clean-checkout build verification. Прецеденты `1766261` (Эпик 29+30 retro) показали что без этой проверки broken-on-checkout commits могут пройти review.

## Testing Plan

### Unit tests (8+ функций)

| Test name | File | Maps to AC |
|---|---|---|
| `TestRunCommandCapture_CapturesStderrOnFailure` | `runner/exec_helper_test.go` | AC-8 |
| `TestRunCommandCapture_CapturesStderrOnSuccess` | `runner/exec_helper_test.go` | AC-9 |
| `TestRunCommandCapture_StderrOverflow_Truncated` | `runner/exec_helper_test.go` | AC-10b |
| `TestRunCommandCapture_NoContextCmd` | `runner/exec_helper_test.go` | AC-10d |
| `TestWrapExecError_FormatWithStderr` | `runner/exec_helper_test.go` | AC-10 |
| `TestWrapExecError_FormatWithoutStderr` | `runner/exec_helper_test.go` | AC-10 |
| `TestExtractCodeContext_GitFails_GracefulDegradation` | `cmd/ralph/plan_test.go` | AC-10c |
| `TestExecGitClient_HealthCheck_DirtyTree_PreservesSentinel` | `runner/git_test.go` | AC-10e |

**Naming convention:**
- `TestRunCommandCapture_*` — function-level, scenario suffix.
- `TestWrapExecError_*` — symmetric pair (with/without stderr).
- `TestExtractCodeContext_*` — function in `cmd/ralph/plan.go`.
- `TestExecGitClient_HealthCheck_*` — Type=ExecGitClient, Method=HealthCheck, Scenario=DirtyTree_PreservesSentinel.

### Symmetric assertions

- AC-8 / AC-9: positive (failure path captures stderr) / negative-side (success path also captures stderr, не теряя его).
- AC-10 / AC-10: with-stderr / without-stderr (формат симметричен через два теста).
- AC-7 (1 MB предел) / AC-10b (truncation marker): структурно один и тот же контракт, два разных угла (что разрешено vs что обрезается).

### Regression / sanity gates

- `go test ./runner/... -run TestExecGitClient -count=1` — все existing HealthCheck/Stash тесты PASS.
- `go test ./runner/... -run TestStash -count=1` — Story 29-4 stash тесты не сломаны (`--include-untracked` flag сохранён).
- `go test ./session/... -count=1` — session/session.go не затронут.
- `go test ./cmd/ralph/... -count=1` — plan тесты PASS.

### Production code claim verification (per Story D.5 + Epic 29+30 retro)

Reviewer обязан **открыть файлы** и независимо подтвердить:
1. `grep -c "cmd.Output()" runner/git.go` → **0** (все 14 мигрированы).
2. `grep -c "cmd.Run()" runner/git.go` → **≤2** (StashPop сохраняет `CombinedOutput`, и symbolic-ref HEAD на 83 теперь `RunCommandCapture` — ноль `cmd.Run()`. Возможно остаётся один-два косвенных вызовов в commit-amend паттернах).
3. `grep -n "RunCommandCapture\|RunCommandCapture" runner/exec_helper.go` показывает declaration (helper существует).
4. `grep -n "MaxCapturedStderrSize = 1" runner/exec_helper.go` → 1 hit (константа определена).
5. `runner/escalation.go:209-230 RunVerifyCommand` сигнатура содержит `log *RunLogger` параметр. Все callsite'ы (`grep -n "RunVerifyCommand(" runner/`) пробрасывают `r.logger()` или `nil`.
6. `cmd/ralph/plan.go:307` НЕ содержит `cmd.Output()` (заменено на `runner.RunCommandCapture`). Line 589 НЕ содержит `cmd.Run()`.
7. **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS до PASS verdict.

## Existing implementation status

**Status:** **NOT IMPLEMENTED** — Story 32-0 — фундаментальная задача Эпика 32, ничего из её AC ещё не реализовано в HEAD `feat/epic9-alt`. Verification:
- `runner/exec_helper.go` — **отсутствует** (`Glob runner/exec_helper*.go` returns 0 results).
- `grep -c "RunCommandCapture" runner/` — **0**.
- `grep -c "WrapExecError" runner/` — **0**.
- `grep -c "MaxCapturedStderrSize" runner/` — **0**.
- 14 callsite'ов `cmd.Output()` в `runner/git.go` — **присутствуют** (line numbers 60, 94, 109, 120, 139, 186, 213, 219, 233, 245, 260, 301, 330, 340).

Это **первая** story Эпика 32 (per Order of Implementation `## Stories` Эпика 32 v2.1) и **prerequisite** для Story 32-2a (анализ stash failures на новых stderr-снимках).

## References

- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Story 32-0] — canonical AC и Tasks.
- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#v2.1 Правка 1] — расширенный чек-лист `exec.Command` callsite'ов.
- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#v2.1 Правка 2] — `MaxCapturedStderrSize = 1 MB` контракт.
- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Bug C-2] — корневой случай (stash exit 1).
- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Order of Implementation] — gating условие 32-2a.
- [Source: docs/sprint-artifacts/31-1-reset-flag-recovery-counter.md] — pattern story-spec структуры (Existing implementation status, Tasks как gating-checks для уже-имплементированных, Production code claim verification).
- [Source: runner/git.go:312-326] — Stash doc-comment (Story 29-4) — обновляется в T7.
- [Source: runner/git.go:348-361] — StashPop doc-comment с CombinedOutput rationale.
- [Source: session/session.go:97-105] — канонический образец stderr capture (Epic 1).
- [Source: runner/escalation.go:209-230] — RunVerifyCommand хороший образец `CombinedOutput`.
- [Source: runner/escalation.go:1257-1276] — gitShow хороший образец.
- [Source: .claude/rules/code-quality-patterns.md#Story 4.3] — error wrapping passthrough (не дабл-wrap'ить).
- [Source: .claude/rules/code-quality-patterns.md#Story 5.5] — error message inner content preservation.
- [Source: .claude/rules/test-error-patterns.md] — Inner error verification, test ALL error paths, platform-agnostic inner error assertions.
- [Source: .claude/rules/test-mocks-infra.md] — `exec.LookPath` + `t.Skip()` pattern для shell тестов на Windows.
- [Source: .claude/rules/wsl-ntfs.md] — claude CLI shim pattern (для понимания почему session.go использует stdin).
- [Source: memory/feedback_atomic_commits_per_story.md] — Atomic commit per story; clean-checkout build verification.
- [Source: CLAUDE.md#Architecture Rules] — Dependency direction: `cmd/ralph → runner` import допустим (runner — leaf-toward-root).

### Prerequisites

- Никаких prerequisite stories — Story 32-0 первая в Эпике 32.

### Downstream impact

- **Story 32-2a (анализ stash failures):** **BLOCKED** до деплоя 32-0 + 1 production smoke-test (см. Order of Implementation gating условие в Эпике 32 v2.1).
- **Story 32-2b (task hash lookup):** независима, но выигрывает от лучшего stderr на debug-сессиях.
- **Эпик 31 диагностика:** получает богатый контекст ошибок git/verify в `EscalationHistory.Stderr` (если будущая story расширит запись).
- **Эпик 29 ENV_SETUP recovery:** видит фактические причины stash failures для правильных recovery actions.
- **LEARNINGS точность:** помощник Клод пишет на основании реальных текстов ошибок, а не догадок.

### Production code change actual (estimated)

| Файл | Изменения | Estimate |
|---|---|---|
| `runner/exec_helper.go` | новый файл с helper'ами + константами | ~80 строк |
| `runner/exec_helper_test.go` | 6 unit тестов | ~150 строк |
| `runner/git.go` | 14+1 callsite'ов мигрированы; doc-comments Stash/StashPop обновлены | net ~0 (in-place замена ~14 строк → ~14 строк), но логически +stderr_buf переменные |
| `runner/runner.go` | 3 callsite'а (1634, 3582, 3611) мигрированы | net ~+5 строк |
| `runner/escalation.go` | RunVerifyCommand + gitShow получают `log` параметр + DEBUG/INFO логирование | net ~+15 строк |
| `cmd/ralph/plan.go` | 2 callsite'а (305, 587) мигрированы; `createWaveTag` сигнатура расширена | net ~+5 строк |
| `cmd/ralph/plan_test.go` | новый тест AC-10c | ~30 строк |
| `runner/git_test.go` | новый тест AC-10e (если existing нет) | ~25 строк |
| Callsite'ы `RunVerifyCommand` / `gitShow` в `runner/runner.go` и где-либо ещё | пробрасывают `r.logger()` | ~+10 строк |

**Total estimate:** ~320 строк добавлено, ~30 строк modified, **1 атомарный commit**.
