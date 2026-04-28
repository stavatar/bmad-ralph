# Story 32-2b: Поиск задачи по `[task:HASH]` marker после регенерации sprint-tasks.md

Status: Draft → Validation

## Story

Как ралф, выполняющий ENV_SETUP recovery (Эпик 29) на задаче, текст которой между attempts был перезаписан Эпиком 31 epic_regen, я хочу найти актуальную (перегенерированную) задачу в `sprint-tasks.md` по стабильному `[task:HASH]` marker'у — потому что точное text-сравнение через `InsertTaskBefore` падает с `task not found in file` (7 повторов на одной задаче в production smoke-test 2026-04-27 на codeLearnPlatform).

## Контекст

### Триггер story (Bug C-2 task-not-found часть)

Production smoke-test 2026-04-27: задача застряла на 13 сессиях / 30 минут. Часть petли:
1. ENV_SETUP сигнал → `envRecovery` (`runner/escalation.go:2301`).
2. `InsertTaskBefore(r.TasksFile, taskText, fixTaskText)` (line 2344) ищет точное совпадение `taskText` в файле.
3. Между retry attempts Эпик 31 `handleEpicRegen` (`runner/escalation.go:1908`) **перезаписал** `sprint-tasks.md` с новой формулировкой задачи (LLM regen).
4. `taskText` в памяти runner'а — **старая** редакция; в файле теперь **новая**.
5. `InsertTaskBefore` возвращает `"runner: insert task: task not found in file"` (`runner/scan.go:205`).
6. envRecovery возвращает false → ENV_SETUP не выполняется → grязный worktree сохраняется → петля продолжается.

### Корневая проблема hash semantics

`runner/preflight.go:34`:
```go
func TaskHash(taskText string) string {
    desc := strings.TrimPrefix(taskText, "- [ ] ")
    desc = strings.TrimPrefix(desc, "- [x] ")
    h := sha256.Sum256([]byte(desc))
    return hex.EncodeToString(h[:])[:6]
}
```

**TaskHash зависит от текста** → после epic_regen hash пересчитанный из новой строки **не равен** hash старой задачи. Просто «искать по hash вычисленному из строк файла» **не работает** — это математически невозможно когда text меняется.

**Решение (вариант A team-lead'а):** epic_regen должен **встраивать** marker `[task:OldHash]` в каждую регенерированную задачу. Тогда:
- Hash вычислен от **исходной** задачи (до regen) — известен в `taskEsc.CurrentTaskText` или передан caller'ом.
- Marker присутствует в **тексте** регенерированной задачи как substring — стабилен между attempts.
- `FindTaskByMarker(file, hash)` ищет подстроку `[task:HASH]` — text-substring search, не hash-recompute. Работает регардлесс изменений в человеко-читаемой части задачи.

### Существующий pattern `[task:HASH]` markers

Markers уже широко используются в проекте:
- `runner/git.go:228, 293` (`AutoCommit`, `LogForTask`): `[task:HASH]` в commit messages.
- `runner/git.go:298`: `--fixed-strings` для grep'а по marker.
- `runner/preflight.go:48`: `[task:HASH]` для PreFlightCheck (skip if commit с этим marker'ом существует).

Story 32-2b расширяет этот pattern на **task text** (не только commit messages) для cross-regen identity.

### Существующие callsite'ы (для AC-1b miграции)

| File:line | Контекст | Что меняется |
|---|---|---|
| `runner/escalation.go:1908` | `handleEpicRegen` declaration | + AC-1b: marker injection после regenFn() |
| `runner/escalation.go:1968` | `newTasksText, regenErr := regenFn(...)` | результат LLM — post-process |
| `runner/escalation.go:1974-1977` | empty-check | оставить как есть |
| `runner/escalation.go:1979-1994` | replace open tasks (default + multi-epic ветки) | использовать `newTasksTextWithMarker` |
| `runner/escalation.go:1996` | `os.WriteFile` | оставить как есть |
| `runner/escalation.go:2344` | `envRecovery` `InsertTaskBefore` | + AC-2: fallback на FindTaskByMarker |
| `runner/scan.go:183` | `InsertTaskBefore` declaration | НЕ меняется — оставляем text-match для backward compat; fallback в caller |
| `runner/scan.go:205` | error message `"task not found in file"` | НЕ меняется — caller детектирует через substring |

### Существующие инварианты (не ломать)

- `TaskHash(taskText)` semantics не меняется (используется в auto-commit, EnsureTaskMarker, PreFlightCheck — Story 32-2b не трогает).
- `InsertTaskBefore` text-match semantics сохраняется (это primary path; fallback срабатывает **только** на этом конкретном error).
- `regenFn` контракт (`(ctx, cfg, params) (string, error)`) не меняется — post-processing на caller-стороне после возврата.
- `[task:HASH]` уже используется в commit messages (`runner/git.go:228`) — не конфликтуем; marker встраиваемый в task text legitimate в существующем контексте.
- LLM иногда **сам** генерирует `[task:...]` markers (если видит примеры в учебных данных) — idempotency check (см. AC-1c).

## Acceptance Criteria

### Helper (AC-1)

**AC-1 (FindTaskByMarker helper):** В `runner/scan.go` объявлен helper:
```go
// FindTaskByMarker scans tasksFile and returns the first line whose text
// contains the substring "[task:<taskHash>]". Used by envRecovery (Story 32-2b)
// as a fallback when InsertTaskBefore text-match fails because handleEpicRegen
// rewrote the task text between attempts. The marker is stable across regen
// because handleEpicRegen injects [task:OriginalHash] into every regenerated
// task body (AC-1b).
//
// Returns:
//   - lineNumber (1-based, line in file)
//   - taskText (the matched line, including any "- [ ] " prefix and marker)
//   - error: ErrTaskMarkerNotFound (sentinel, wraps via %w) if no line matches;
//     other errors wrap os.ReadFile failures.
//
// Search semantics:
//   - First match wins (handleEpicRegen always re-injects same marker into
//     every generated line, so the first hit is the first task in the
//     regenerated batch — sufficient for envRecovery's "insert before any
//     task in this group" use case).
//   - Substring match via strings.Contains — robust to any prefix/suffix.
//   - Empty taskHash returns ErrTaskMarkerNotFound (defensive guard against
//     accidental empty-hash lookup).
func FindTaskByMarker(tasksFile, taskHash string) (lineNumber int, taskText string, err error)
```

**AC-1a (sentinel error):** В `runner/scan.go` объявлен sentinel:
```go
// ErrTaskMarkerNotFound is returned by FindTaskByMarker when no line in
// tasksFile contains the [task:<hash>] marker. Callers can detect via
// errors.Is(err, ErrTaskMarkerNotFound) to distinguish "task absent" from
// I/O failures (e.g., file unreadable).
var ErrTaskMarkerNotFound = errors.New("runner: task marker not found in file")
```
Расположение: рядом с `var ErrAlreadyRevised = ...` или подобными в `runner/scan.go` (если нет — top-level вместе с `package runner` блоком).

**AC-1b (handleEpicRegen marker injection):** `runner/escalation.go:handleEpicRegen` после строки 1968 (`newTasksText, regenErr := regenFn(...)`) и до строки 1979 (replace open tasks) вызывает:
```go
oldHash := TaskHash(taskEsc.CurrentTaskText)
newTasksText = injectTaskMarker(newTasksText, oldHash)
```
Где `injectTaskMarker(rawText, hash string) string` — новая helper-функция в `runner/escalation.go`:
```go
// injectTaskMarker postprocesses regen output: for every line matching
// "^- \[ \] (.+)$" (open-task pattern), appends " [task:<hash>]" UNLESS
// the line already contains "[task:" (idempotency — LLM may have copy-pasted
// the marker, OR retry-attempts may re-process already-marked text).
//
// Existing markers are NOT replaced — first marker wins (LLM-injected marker
// could reference an unrelated original-hash; we don't second-guess). This
// is acceptable because envRecovery only needs ANY marker to find the task,
// and orphan markers degrade only one observability metric (override-rate).
//
// Lines not matching the open-task pattern (blank, headers, prose) pass
// through unchanged.
func injectTaskMarker(rawText, hash string) string
```
Проверки idempotency:
- `strings.Contains(line, "[task:")` ложно (no marker) → append ` [task:<hash>]` к концу строки (после trim trailing whitespace).
- `strings.Contains(line, "[task:")` истинно (LLM injected что-то) → строка проходит как есть.

**AC-1c (idempotency сохраняется при повторных regen):** Если задача уже регенерировалась один раз (содержит `[task:OldHash]` в тексте) и регенерируется снова (`taskEsc.CurrentTaskText` теперь == `"- [ ] Add JWT validation [task:e9a3f2]"`), новая итерация:
- `oldHash := TaskHash("- [ ] Add JWT validation [task:e9a3f2]")` — **другой** hash чем первый раз.
- `injectTaskMarker(newOutput, oldHash)` для строк без marker'а — добавит **новый** marker.
- Для строк где LLM скопировал старый marker — старый сохраняется (idempotency check). Это **acceptable** edge-case: cross-regen chain accumulates 1-2 stale markers; envRecovery всё равно найдёт строку через любой из них (FindTaskByMarker firstmatch).

### envRecovery fallback (AC-2..AC-3)

**AC-2 (envRecovery fallback на FindTaskByMarker):** В `runner/escalation.go:envRecovery` (line 2301-2357) callsite `InsertTaskBefore` (line 2344) расширен fallback path:
```go
// Original primary path
if insertErr := InsertTaskBefore(r.TasksFile, taskText, fixTaskText); insertErr != nil {
    if strings.Contains(insertErr.Error(), "task not found in file") {
        // Story 32-2b fallback: epic_regen may have rewritten taskText.
        // Find by [task:hash] marker injected by handleEpicRegen (AC-1b).
        taskHash := TaskHash(taskText)
        _, currentTaskText, findErr := FindTaskByMarker(r.TasksFile, taskHash)
        if findErr == nil {
            // Retry with up-to-date taskText.
            if retryErr := InsertTaskBefore(r.TasksFile, currentTaskText, fixTaskText); retryErr == nil {
                log.Info("env recovery: insert succeeded after marker fallback",
                    "task_hash", taskHash, "original_text_len", len(taskText), "current_text_len", len(currentTaskText))
                // fall-through to taskEsc.EnvFixCount++ block (success path)
                taskEsc.EnvFixCount++
                taskEsc.EscalationHistory = append(taskEsc.EscalationHistory, EscalationStep{
                    StepName: "ENV_RECOVERY", Action: "fix-task-after-marker-fallback", Result: issue.Category,
                })
                r.persistEscalation(TaskHash(taskText), taskEsc)
                log.Info("env recovery", "category", issue.Category, "fix_task", fixTaskText)
                return true
            }
        }
        // AC-3: hash lookup also failed → wrap with hint
        log.Warn("env fix task insertion failed", "error",
            fmt.Errorf("%w (task likely removed by epic_regen)", insertErr).Error())
        return false
    }
    log.Warn("env fix task insertion failed", "error", insertErr.Error())
    return false
}
```
**Note:** `EscalationHistory` action `"fix-task-after-marker-fallback"` (вместо `"fix-task"`) даёт telemetry-сигнал, что произошёл fallback — для retro-analytics. `Result: issue.Category` сохраняется.

**AC-2b (taskHash источник):** `taskHash := TaskHash(taskText)` — в `envRecovery` сигнатура содержит `taskText string` параметр (line 2301). Это **исходный** taskText переданный caller'ом — он мог уже отличаться от файла. Используем именно этот hash, потому что при первом epic_regen marker встраивался **на основе ИСХОДНОГО** taskText — следовательно и здесь. Это работает в линейном случае (epic_regen один раз → marker `[task:OriginalHash]` в файле; envRecovery после регены ищет по `OriginalHash`).

В edge-case с 2+ epic_regen iterations marker меняется (см. AC-1c). FindTaskByMarker может не найти при `taskHash` от текущей итерации. **Mitigation:** AC-3 wraps error с подсказкой; production verification AC-7 покажет реальный rate этого edge-case'а.

**AC-3 (wrap original error):** Если `FindTaskByMarker` тоже возвращает not-found, `envRecovery` логирует через `log.Warn` с обёрткой:
```go
fmt.Errorf("%w (task likely removed by epic_regen)", insertErr)
```
Подсказка `(task likely removed by epic_regen)` помогает диагностике — отличает «задача физически отсутствует в файле» от типичной «текст изменился» причины.

### Тесты (AC-4..AC-6b)

**AC-4 (FindTaskByMarker happy path после regeneration):** `TestFindTaskByMarker_FindsAfterRegeneration`:
```go
// Scenario: pre-regen file had "- [ ] Implement JWT validation [task:e9a3f2]"
// (хотя это уже после первой regen; для unit-теста проще делать фикстуру с marker'ом
// уже встроенным — отделяем тест на FindTaskByMarker от теста на injection).
//
// Post-regen (без перезаписи файла в этом тесте — фикстура уже содержит post-regen
// state): "- [ ] Add JWT token validation [task:e9a3f2]".
//
// Helper находит строку по marker.
tasksContent := "## Epic 1\n\n- [x] Setup project\n- [ ] Add JWT token validation [task:e9a3f2]\n- [ ] Update tests\n"
// helper call:
lineNum, taskText, err := FindTaskByMarker(tasksFile, "e9a3f2")
// assertions:
// err == nil
// lineNum == 4 (1-based)
// taskText == "- [ ] Add JWT token validation [task:e9a3f2]" (full line as-is)
```

**AC-5 (FindTaskByMarker not found):** `TestFindTaskByMarker_NotFound`:
```go
tasksContent := "## Epic 1\n\n- [ ] Some task without marker\n"
_, _, err := FindTaskByMarker(tasksFile, "e9a3f2")
// err != nil
// errors.Is(err, ErrTaskMarkerNotFound) == true
// strings.Contains(err.Error(), "task marker not found") == true
```

**AC-5b (empty hash):** `TestFindTaskByMarker_EmptyHash` — `FindTaskByMarker(tasksFile, "")` → `ErrTaskMarkerNotFound`. Защищает от accidental empty-hash lookup'а (defensive guard в AC-1).

**AC-5c (file-not-readable):** `TestFindTaskByMarker_FileNotReadable` — `FindTaskByMarker("/non/existent/path", "e9a3f2")` → wrapped error contains "no such file" или подобное (platform-agnostic: проверяем что error НЕ `errors.Is(err, ErrTaskMarkerNotFound)`, т.е. отличает I/O failure от absence).

**AC-6 (envRecovery fallback integration):** `TestEnvRecovery_FallbackToMarkerLookup`:
```go
// Setup: sprint-tasks.md содержит "- [ ] Add JWT token validation [task:e9a3f2]"
// (после первого epic_regen). envRecovery вызывается с taskText="Implement JWT validation"
// (старая редакция, в памяти runner'а).
//
// Mock chain:
//   1. InsertTaskBefore(file, "Implement JWT validation", fixTask) → "task not found in file"
//   2. FindTaskByMarker(file, TaskHash("Implement JWT validation")) → succeeds.
//      Per AC-1 contract, helper возвращает taskText БЕЗ "- [ ] " префикса:
//      returns (4, "Add JWT token validation [task:e9a3f2]", nil).
//   3. InsertTaskBefore сам добавляет "- [ ] " префикс при поиске
//      (см. runner/scan.go:190 `searchOpen := "- [ ] " + beforeTask`), поэтому
//      caller (envRecovery) передаёт currentTaskText от FindTaskByMarker как есть:
//      InsertTaskBefore(file, "Add JWT token validation [task:e9a3f2]", fixTask) → succeeds.
//
// Critical contract: FindTaskByMarker НЕ возвращает префикс; InsertTaskBefore
// САМ добавляет префикс. Передача с двойным префиксом ("- [ ] - [ ] ...") —
// баг (приведёт к task-not-found в файле). См. Dev Notes «envRecovery
// taskText стрипает marker перед InsertTaskBefore retry».
//
// Assertions:
//   - envRecovery returns true (success)
//   - taskEsc.EnvFixCount == 1 (incremented)
//   - taskEsc.EscalationHistory содержит entry с
//     StepName="ENV_RECOVERY", Action="fix-task-after-marker-fallback"
//   - sprint-tasks.md after envRecovery содержит fixTask (вставлена)
```

**AC-6b (handleEpicRegen marker injection integration):** `TestHandleEpicRegen_InjectsMarker`:
```go
// Setup: sprint-tasks.md содержит "- [ ] Implement JWT validation" (без marker'а — 
// фикстура pre-regen state).
// taskEsc.CurrentTaskText == "- [ ] Implement JWT validation" (соответствует строке).
// Mock RegenEpicFn возвращает "- [ ] Add JWT token validation\n- [ ] Update tests\n"
// (без marker'ов — LLM их не сгенерировал).
//
// Action: handleEpicRegen runs
//
// Assertions:
//   - file после handleEpicRegen содержит "[task:e9a3f2]" (TaskHash("Implement JWT validation"))
//   - количество [task:e9a3f2] markers >= 2 (по одному на каждую регенерированную задачу — 
//     по стратегии "inject в каждую" из Dev Notes)
//   - FindTaskByMarker(file, "e9a3f2") возвращает первую регенерированную задачу
```

**AC-6c (handleEpicRegen idempotency — LLM уже встроил marker):** `TestHandleEpicRegen_PreservesExistingMarker`:
```go
// Mock RegenEpicFn возвращает "- [ ] Add JWT validation [task:abc123]\n- [ ] Update tests\n"
// (LLM уже встроил marker abc123, по какой-то причине).
//
// Assertions:
//   - первая строка остаётся как есть: "[task:abc123]" сохранён, новый marker НЕ добавлен
//   - вторая строка получает новый marker (без marker'а изначально → `[task:e9a3f2]`)
// Защищает от регрессии idempotency check'а.
```

### Production verification (AC-7)

**AC-7 (production verification):** Следующий smoke-test после деплоя 32-2b:
1. `grep -c "task not found in file" ralph-stderr.log` → **0** (главный критерий — Bug C-2 закрыт).
2. `grep -c "task likely removed by epic_regen" ralph-stderr.log` → ≤2 (edge-case — 2+ epic_regen iterations с marker drift; должно быть редко).
3. `grep -c "fix-task-after-marker-fallback" ralph-stderr.log` → ≥0 (telemetry — сколько раз fallback сработал; нормально если 0 в run без epic_regen, но >0 в run с epic_regen означает работающий fix).

## Tasks / Subtasks

- [ ] **T1 (read prior art):**
  - `runner/preflight.go:30-49` — `TaskHash` (semantics не меняем).
  - `runner/scan.go:183-220` — `InsertTaskBefore` (callsite + error message).
  - `runner/scan.go:222-250` — `ReplaceTask` (контекст соседних helper'ов).
  - `runner/escalation.go:1908-2003` — `handleEpicRegen` (для AC-1b).
  - `runner/escalation.go:2298-2357` — `envRecovery` (для AC-2).
  - `runner/git.go:228, 293` — существующие `[task:HASH]` markers (для consistency naming pattern).
  - `runner/escalation.go:1968-1994` — точка инъекции (после regenFn, до replaceEpicOpenTasks).

- [ ] **T2 (helper FindTaskByMarker + sentinel):** Объявить `ErrTaskMarkerNotFound` и `FindTaskByMarker` в `runner/scan.go` (рядом с существующими scan-related helper'ами). Doc-comments по AC-1 / AC-1a.

- [ ] **T3 (injectTaskMarker helper в escalation.go):** Объявить `injectTaskMarker(rawText, hash string) string` в `runner/escalation.go` рядом с `handleEpicRegen`. Doc-comment объясняет idempotency check и стратегию «inject в каждую открытую задачу».

- [ ] **T4 (handleEpicRegen marker injection):** В `runner/escalation.go:handleEpicRegen` после line 1977 (после empty-check) и до line 1979 (replace open tasks) — вызвать:
  ```go
  oldHash := TaskHash(taskEsc.CurrentTaskText)
  newTasksText = injectTaskMarker(newTasksText, oldHash)
  ```
  Doc-comment у `handleEpicRegen` обновлён ссылкой на Story 32-2b с пояснением что injected marker обеспечивает cross-regen identity для envRecovery fallback.

- [ ] **T5 (envRecovery fallback):** Расширить callsite `InsertTaskBefore` на `runner/escalation.go:2344` per AC-2 / AC-3. Добавить `import "errors"` если ещё нет в файле (для `errors.Is`). Логирование: success path через `log.Info`, fail path через `log.Warn` с wrapped error.

- [ ] **T6 (тесты):**
  - `TestFindTaskByMarker_FindsAfterRegeneration` (AC-4) — `runner/scan_test.go`.
  - `TestFindTaskByMarker_NotFound` (AC-5) — `runner/scan_test.go`.
  - `TestFindTaskByMarker_EmptyHash` (AC-5b) — `runner/scan_test.go`.
  - `TestFindTaskByMarker_FileNotReadable` (AC-5c) — `runner/scan_test.go`.
  - `TestEnvRecovery_FallbackToMarkerLookup` (AC-6) — `runner/escalation_test.go`.
  - `TestHandleEpicRegen_InjectsMarker` (AC-6b) — `runner/escalation_test.go`.
  - `TestHandleEpicRegen_PreservesExistingMarker` (AC-6c) — `runner/escalation_test.go`.
  - `TestInjectTaskMarker_IdempotentOnExisting` — unit-тест на helper отдельно.
  - `TestInjectTaskMarker_SkipsNonOpenTaskLines` — header'ы / blank / completed `- [x]` не трогаются.

- [ ] **T7 (toolchain green):**
  - `go build ./...` clean.
  - `go vet ./...` clean.
  - `gofmt -l runner/` empty.
  - `go test ./runner/... -count=1` PASS, включая existing `TestInsertTaskBefore_*` (которое не должно сломаться).
  - `go test ./... -count=1` все 8+ пакетов.
  - **Финальный grep audit:**
    - `grep -c "FindTaskByMarker(" runner/scan.go` → **≥2** (declaration + doc references).
    - `grep -c "FindTaskByMarker(" runner/escalation.go` → **1** (callsite в envRecovery).
    - `grep -c "injectTaskMarker(" runner/escalation.go` → **≥2** (declaration + handleEpicRegen callsite).
    - `grep -c "ErrTaskMarkerNotFound" runner/scan.go` → **≥2** (declaration + return inside FindTaskByMarker).
    - `grep -c "fix-task-after-marker-fallback" runner/escalation.go runner/escalation_test.go` → **≥2** (production string + test assertion).
  - **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS до атомарного коммита.

## Dev Notes

### Marker injection strategy — выбрана стратегия 2/4 (inject во все открытые задачи)

Из 4 вариантов в team-lead brief'е выбраны **2 (inject во все)** и **4 (postprocess)** комбинированно:
- **Стратегия 4 (postprocess regex):** простой и предсказуемый mechanism — regex-based postprocessing после возврата от LLM, на caller-стороне. Не зависит от LLM cooperation.
- **Стратегия 2 (inject во все открытые задачи):** все регенерированные `- [ ] X` строки получают тот же `[task:OldHash]` marker. FindTaskByMarker возвращает **первое** совпадение — для envRecovery достаточно (helper'у нужна **любая** задача из этой группы для `InsertTaskBefore` insert-before-target).

**Отвергнутые альтернативы:**
- Стратегия 1 (только в первую задачу): хрупко если regen вернул разделение 1→3 — если первую задачу LLM пометил `- [x]` или удалил, marker теряется. Стратегия 2 устойчива.
- Стратегия 3 (попросить LLM встраивать marker через prompt): хрупко — LLM может опустить, изменить format. Postprocess надёжнее (детерминирован).

### Scenarios mapping old → new tasks

`handleEpicRegen` LLM может вернуть:
1. **1→1:** одна задача провалилась, regen вернул одну. Marker встраивается в неё. envRecovery fallback находит её. ✓
2. **1→N:** regen разделил на N. Все N получают тот же marker (стратегия 2). FindTaskByMarker firstmatch возвращает первую — envRecovery вставляет fixTask **перед первой**. Это семантически корректно: ENV_SETUP должен выполниться **до любой** из replacement-задач. ✓
3. **1→0:** regen решил что задача невыполнима, удалил полностью. `newTasksText` пустой строкой → AC-1b skipped (line 1974-1977 already returns escalationHalt при empty). envRecovery не вызовется в этом сценарии. ✓
4. **N→M (multi-task regen):** Текущий handleEpicRegen работает на уровне **epic section**, а не отдельной задачи. `replaceEpicOpenTasks` (line 1993) или default-branch (line 1980-1991) удаляет ВСЕ open tasks в эпике и заменяет на newTasksText. Marker injection прикрепит `[task:OldHash]` (от taskEsc.CurrentTaskText — задачи которая запустила escalation) ко всем replacement-задачам. envRecovery'му достаточно найти **любую** для insert-before. ✓

### Idempotency на повторных regen

**Сценарий:** Задача регенерировалась дважды.
- Iter 1: pre `"- [ ] Implement JWT"`, hash=`e9a3f2`. Marker injected → `"- [ ] Add JWT token validation [task:e9a3f2]"`.
- Iter 2: pre `"- [ ] Add JWT token validation [task:e9a3f2]"`, hash=`7c1d4a` (новый — text изменился, включая marker). Marker injected:
  - LLM возвращает `"- [ ] Refactor JWT module"` (без marker'а) → `injectTaskMarker` добавляет `[task:7c1d4a]` → строка `"- [ ] Refactor JWT module [task:7c1d4a]"`.
  - Старый `[task:e9a3f2]` **не сохраняется** в новой строке (LLM его не вернул, postprocess добавляет только новый).

**envRecovery поведение:** `taskHash := TaskHash(envRecovery.taskText)`. Если `envRecovery.taskText` = `"- [ ] Implement JWT"` (исходный), `taskHash = e9a3f2`. После двух regen в файле marker `[task:7c1d4a]` (от iter 2). FindTaskByMarker(file, "e9a3f2") **не находит**. AC-3 wraps error с подсказкой.

**Mitigation idea (out of scope для 32-2b):** track `taskEsc.MarkerChain []string` — список всех hash'ей которые когда-либо были marker'ом этой задачи. envRecovery пробует каждый. Если в production проблема возникнет — backlog story.

### Why marker injected via postprocess, не через prompt template

`runner/prompts/regen-epic.md` (template для regenFn, см. `regenEpicTemplate` упомянутое в `runner/escalation_test.go:457`) — это shared prompt. Если бы мы попросили LLM встраивать `[task:HASH]` через prompt'е, hash должен бы передаваться в template как replacement. Это:
1. Расширяет prompt template signature.
2. Завязывает корректность Story 32-2b на LLM compliance (могут забыть, отформатировать иначе).
3. Не покрывает случай когда LLM возвращает default markers (из training data).

Postprocess (стратегия 4) деFAULT — короче, проще тестируется, не зависит от LLM. AC-1b idempotency check сохраняет существующие marker'ы если LLM **внезапно** их встроил.

### envRecovery taskText стрипает marker перед InsertTaskBefore retry

В AC-2 retry path:
```go
_, currentTaskText, findErr := FindTaskByMarker(r.TasksFile, taskHash)
// currentTaskText = "- [ ] Add JWT token validation [task:e9a3f2]"
InsertTaskBefore(r.TasksFile, currentTaskText, fixTaskText)
```
Но `InsertTaskBefore` (line 190-191) ищет `"- [ ] " + beforeTask`:
```go
searchOpen := "- [ ] " + beforeTask
```
Если `beforeTask` уже содержит `"- [ ] "` префикс, get `"- [ ] - [ ] Add JWT..."` — не найдётся.

**Decision:** `FindTaskByMarker` возвращает строку **БЕЗ** `- [ ] ` префикса (стрипает). Так:
- `currentTaskText` от helper'а = `"Add JWT token validation [task:e9a3f2]"` (без префикса).
- `InsertTaskBefore(file, "Add JWT token validation [task:e9a3f2]", fixTask)` — `searchOpen = "- [ ] Add JWT token validation [task:e9a3f2]"` — точное совпадение в файле. ✓

**Update AC-1:** doc-comment явно указывает что taskText возвращается **без** `- [ ]` / `- [x]` префикса:
```go
// taskText: matched line content WITHOUT "- [ ] " / "- [x] " prefix —
// suitable for re-passing into InsertTaskBefore which adds the prefix
// internally (see runner/scan.go:190-191).
```

### Почему мы не меняем сам InsertTaskBefore

Альтернатива: расширить `InsertTaskBefore` чтобы он **сам** искал по marker'у при text-mismatch. Отвергнуто потому что:
1. `InsertTaskBefore` используется в **другом** контексте (не только envRecovery), где marker может быть нерелевантен.
2. Caller (envRecovery) знает контекст и hash; helper-функции не должны угадывать.
3. Atomic responsibility: `InsertTaskBefore` делает text-match insertion; `FindTaskByMarker` делает marker lookup. Объединение нарушает SRP.

### Атомарность коммита

Story 32-2b = ОДИН commit. Без AC-1b (marker injection в epic_regen) AC-2 fallback не находит ничего → fix не работает в production. Без AC-1 (helper) AC-2 fallback не существует. Все три части атомарны.

**Reviewer обязан** перед PASS: clean-checkout build verification (Epic 29+30 retro precedent + Story 32-0 ratification).

## Testing Plan

### Unit tests (9 функций)

| Test name | File | Maps to AC |
|---|---|---|
| `TestFindTaskByMarker_FindsAfterRegeneration` | `runner/scan_test.go` | AC-4 |
| `TestFindTaskByMarker_NotFound` | `runner/scan_test.go` | AC-5 |
| `TestFindTaskByMarker_EmptyHash` | `runner/scan_test.go` | AC-5b |
| `TestFindTaskByMarker_FileNotReadable` | `runner/scan_test.go` | AC-5c |
| `TestInjectTaskMarker_IdempotentOnExisting` | `runner/escalation_test.go` | AC-1c |
| `TestInjectTaskMarker_SkipsNonOpenTaskLines` | `runner/escalation_test.go` | AC-1b coverage |
| `TestEnvRecovery_FallbackToMarkerLookup` | `runner/escalation_test.go` | AC-6 |
| `TestHandleEpicRegen_InjectsMarker` | `runner/escalation_test.go` | AC-6b |
| `TestHandleEpicRegen_PreservesExistingMarker` | `runner/escalation_test.go` | AC-6c |

### Naming convention

- `TestFindTaskByMarker_<Scenario>` — function-level (new helper).
- `TestInjectTaskMarker_<Scenario>` — function-level (new internal helper).
- `TestEnvRecovery_<Scenario>` — Method=envRecovery (existing pattern).
- `TestHandleEpicRegen_<Scenario>` — Method=handleEpicRegen (existing pattern).

### Symmetric assertions

- AC-4 / AC-5: marker found / marker not found.
- AC-5 / AC-5b / AC-5c: not-found by absence / empty-hash defensive / I/O failure (3 разных ошибочных пути, все возвращают error но через разные branches).
- AC-6 / AC-3: fallback succeeds / fallback fails after fallback (positive vs negative path в envRecovery).
- AC-6b / AC-6c: marker injected when missing / marker preserved when present (idempotency).

### Regression / sanity gates

- `go test ./runner/... -run TestInsertTaskBefore -count=1` — existing test'ы PASS (`runner/scan_test.go:408` `wantErrContains: "task not found in file"` — sanity, error message сохраняется).
- `go test ./runner/... -run TestRunner_envRecovery -count=1` — existing envRecovery test'ы (`runner/escalation_test.go:4797+`, 5 функций: `TestRunner_envRecovery_DangerousCommand` :4797, `TestRunner_envRecovery_GenFailure` :4833, `TestRunner_envRecovery_RetryOnFailure` :4866, `TestRunner_checkEnvRecovery_AuditTrail` :4910, `TestRunner_envRecovery_RetryOnFirstFailure` :4956) PASS — старая семантика (без marker'а в файле) всё ещё работает: текущие fixtures не содержат `[task:HASH]` markers → FindTaskByMarker возвращает `ErrTaskMarkerNotFound` → AC-3 wrap → return false. Семантика return false для случая отсутствия marker'а сохраняется.

  **Adapt notice:** Если any envRecovery тест setup'ит mock InsertTaskBefore returning `"task not found in file"` И ожидает ровно 1 invocation — после Story 32-2b path расширен fallback'ом, который **не** делает повторного InsertTaskBefore при FindTaskByMarker not-found (см. AC-2 retry logic). Поэтому invocation-count assertion ==1 сохраняется. Если же тест проверяет конкретное error message в return — потребуется adapt на новое сообщение `(task likely removed by epic_regen)` обёртку из AC-3.

  **Cross-reference (важно — out-of-scope для Story 32-2b):** rewrite-path test `runner/escalation_test.go:1416` (`{name: "replace task fails", replaceErr: errors.New("task not found in file"), wantAction: escalationEpicRegen}`) тестирует **handleRewrite → escalationEpicRegen** verdict, а **НЕ** envRecovery. AC-2/AC-3 затрагивают **только** envRecovery callsite (`runner/escalation.go:2344`); rewrite-path callsite (`replace task fails` test:1416) **не затрагивается** и должен PASS без изменений. Validator подтвердит это grep'ом по `wantAction == escalationEpicRegen` в test fixture.

- `go test ./runner/... -run TestHandleEpicRegen -count=1` — existing handleEpicRegen test'ы (`escalation_test.go:454+`) PASS. Они тестируют **prompt template** не output mutation — наша injection после regenFn возврата, не трогает template.

### Production code claim verification (per Story D.5 + Epic 29+30 retro)

Reviewer обязан **открыть файлы** и независимо подтвердить:
1. `grep -n "FindTaskByMarker(" runner/escalation.go` → 1 callsite в `envRecovery`.
2. `grep -n "injectTaskMarker(" runner/escalation.go` → 1 callsite в `handleEpicRegen` (строка между line 1977 и 1979).
3. `runner/escalation.go:1968` (regenFn call) → следующая строка `oldHash := TaskHash(taskEsc.CurrentTaskText)` → следующая `newTasksText = injectTaskMarker(newTasksText, oldHash)`.
4. `runner/escalation.go:2344` callsite `InsertTaskBefore` обёрнут в `if insertErr != nil { if strings.Contains(insertErr.Error(), "task not found in file") { ... } }` — fallback логика присутствует.
5. `runner/scan.go` содержит `var ErrTaskMarkerNotFound = errors.New(...)` declaration.
6. `runner/scan.go:FindTaskByMarker` doc-comment явно указывает что taskText возвращается **без** `- [ ]` префикса (Dev Notes Decision).
7. **Clean-checkout build:** PASS до PASS verdict.

## Existing implementation status

**Status:** **NOT IMPLEMENTED** — Story 32-2b ещё не реализована в HEAD `feat/epic9-alt`. Verification:
- `runner/scan.go` НЕ содержит `FindTaskByMarker` или `ErrTaskMarkerNotFound` (`grep -c "FindTaskByMarker\|ErrTaskMarkerNotFound" runner/scan.go` → **0**).
- `runner/escalation.go` НЕ содержит `injectTaskMarker` (`grep -c "injectTaskMarker" runner/escalation.go` → **0**).
- `runner/escalation.go:2344` `InsertTaskBefore` callsite в envRecovery **НЕ имеет** fallback path (текущий код просто возвращает `false`).
- `runner/escalation.go:1968-1979` `handleEpicRegen` **НЕ имеет** marker injection (текущий код передаёт `newTasksText` напрямую в replace-блок).

Story 32-2b — **CRITICAL** task Эпика 32, независимая (no prerequisites из Эпика 32). Можно делать параллельно с 32-3, 32-4.

## References

- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Story 32-2b] — canonical AC-1..AC-7.
- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Bug C-2] — root cause analysis (epic_regen перегенерирует sprint-tasks.md между attempts).
- [Source: docs/sprint-artifacts/31-1-reset-flag-recovery-counter.md] — pattern story-spec структуры.
- [Source: docs/sprint-artifacts/32-0-stderr-capture-foundation.md] — pattern Existing implementation status секции.
- [Source: docs/sprint-artifacts/32-1-context-window-correction.md] — pattern Production code claim verification.
- [Source: runner/preflight.go:34] — `TaskHash` declaration (semantics не меняется).
- [Source: runner/scan.go:183-220] — `InsertTaskBefore` declaration + error message contract.
- [Source: runner/escalation.go:1908-2003] — `handleEpicRegen` declaration (точка marker injection).
- [Source: runner/escalation.go:2298-2357] — `envRecovery` declaration (точка fallback).
- [Source: runner/git.go:228, 293] — existing `[task:HASH]` pattern в commit messages.
- [Source: .claude/rules/test-error-patterns.md] — sentinel errors через `errors.Is`, platform-agnostic.
- [Source: .claude/rules/test-assertions-base.md] — symmetric pair assertions, table-driven.
- [Source: .claude/rules/code-quality-patterns.md#Story 4.3] — error wrapping passthrough; sentinel errors в файле owning the concern.
- [Source: memory/feedback_atomic_commits_per_story.md] — Atomic commit per story; clean-checkout build verification.
- [Source: CLAUDE.md#Critical: Architecture Rules] — `runner` package ownership of escalation logic.

### Prerequisites

- Никаких prerequisite stories — Story 32-2b независима от 32-1, 32-3, 32-4 (Story 32-0 уже merged).
- Story 31 epic_regen (handleEpicRegen) уже существует — Story 32-2b расширяет его non-invasively (postprocess injection).

### Downstream impact

- **Story 32-2a (анализ stash failures):** независима от 32-2b — stash bug в **другом** code path (`runner/git.go:340`), не пересекается с task-not-found.
- **Эпик 29 ENV_SETUP recovery:** envRecovery становится robust к epic_regen в межитерационном промежутке → больше successful recovery → меньше задач застревает на 13 сессиях.
- **Эпик 31 epic_regen:** handleEpicRegen теперь оставляет stable marker для cross-iteration identity — основа для возможной будущей оптимизации (например, MarkerChain track для multi-regen).
- **Production observability:** `EscalationHistory` action `"fix-task-after-marker-fallback"` даёт telemetry-сигнал — сколько раз fallback сработал → confidence в том, что fix работает.

### Production code change actual (estimated)

| Файл | Изменения | Estimate |
|---|---|---|
| `runner/scan.go` | + `ErrTaskMarkerNotFound` sentinel + `FindTaskByMarker` helper | +40 строк |
| `runner/scan_test.go` | 4 новых теста (AC-4, AC-5, AC-5b, AC-5c) | +80 строк |
| `runner/escalation.go` | + `injectTaskMarker` helper (~20 строк) + handleEpicRegen 2-line вставка + envRecovery fallback (~25 строк) | +50 |
| `runner/escalation_test.go` | 5 новых тестов (AC-1c, AC-1b coverage, AC-6, AC-6b, AC-6c) | +180 строк |

**Total estimate:** ~350 строк добавлено, ~5 модифицировано (existing test adapt), **1 атомарный commit**.
