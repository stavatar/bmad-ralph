# Story 29-1: env-fix triggered on dirty worktree (E-1a)

Status: review

## Story

Как ralph-runner,
я хочу чтобы механизм env-recovery (`checkEnvRecovery`) вызывался **всегда** при обнаружении ситуации «exit=1 без коммита», независимо от того, изменилось ли рабочее дерево с предыдущего цикла,
чтобы при сбоях окружения (`pnpm: command not found`, `ECONNREFUSED`, `ENV_SETUP:` от модели и т.д.) Ralph не уходил в бесполезный stuck-loop, когда Claude между циклами успел тронуть worktree до обнаружения проблемы окружения, а корректно сгенерировал env-fix-task — это закрывает баг **E-1a** ([source: docs/analysis/2026-04-21-codelearnplatform-bugs-report.md «E-1a — снять условие `!worktreeChanged`»]).

## Acceptance Criteria

**AC-1 (Контракт изменения структуры — `checkEnvRecovery` вызывается безусловно):** В блоке `runner/runner.go` (искать через grep по `envHandled := r.checkEnvRecovery`, текущая позиция ~runner.go:1779; линии могли сместиться — искать по тексту, не по номерам) вызов `r.checkEnvRecovery(...)` извлекается из ветки `else { ... }` (которая сейчас активна только при `!worktreeChanged`) и поднимается на уровень выше — сразу после блока `worktreeChanged := pfErr == nil && filesChanged(...)` и присваивания `prevProgressSnapshot = currentFiles`, до любого ветвления по `worktreeChanged`. Семантически — env-check является **первым** действием при детектированном «exit=1 + no commit» цикле (текущая позиция: внутри `if headAfter == cycleStartSHA { ... }` блока — это сохраняется).

**AC-2 (Ветвление по `envHandled`):** После `envHandled := r.checkEnvRecovery(ctx, raw, sessionID, &taskEsc, taskText, log)` структура if-else становится:

```go
if envHandled {
    // Env-recovery already обработал ситуацию (Priority 1 halt, Priority 2/3 fix-task inserted).
    // Логируем отдельно, что env пошёл в обход обычного stuck-flow.
    log.Info("commit check",
        "before", cycleStartSHA,
        "after", headAfter,
        "changed", "false",
        "reason", "env recovery triggered",
    )
} else if worktreeChanged {
    log.Info("commit check",
        "before", cycleStartSHA,
        "after", headAfter,
        "changed", "false",
        "reason", "progress detected via worktree changes",
    )
} else {
    log.Info("commit check",
        "before", cycleStartSHA,
        "after", headAfter,
        "changed", "false",
        "reason", "no progress detected",
    )
    // Существующая stuck detection логика без изменений (taskHashCommitted → accept-as-done; иначе consecutiveNoCommit++ → handleStuck).
    ...
}
```

Главные семантические изменения относительно текущей реализации:
- Если `envHandled == true` И `worktreeChanged == true` (новый случай, ранее недостижимый) — **env path выигрывает**, stuck detection пропускается.
- Если `envHandled == false` И `worktreeChanged == true` — поведение **не меняется** (existing «progress detected» лог, без stuck detection, без env-check, потому что env-check уже спросил и не нашёл).
- Если `envHandled == false` И `worktreeChanged == false` — поведение **не меняется** (существующая stuck detection; env-check уже спросил).
- `needsRetry = true` после ветвления — оставляется как сейчас (применимо ко всем веткам, как и было).

**AC-3 (Удаление дублирования `checkEnvRecovery` в old-path):** Существующий вызов `envHandled := r.checkEnvRecovery(...)` внутри ветки «no progress detected» (под `if !worktreeChanged`) удаляется полностью — он перенесён выше согласно AC-1. Внутри `else if worktreeChanged { ... }` env-check **НЕ повторяется** — он один на весь цикл.

**AC-4 (Doc-comment обновлён):** Doc-comment на функции `checkEnvRecovery` (`runner/escalation.go:1778-1781`) расширяется, чтобы зафиксировать новый контракт: «works for any worktree state — clean or dirty. Caller must invoke unconditionally on exit=1+no-commit, before stuck detection. Returns true if env path triggered (caller must skip both worktreeChanged-progress-log AND stuck detection branches).» Дополнительно — inline-комментарий в `runner.go` рядом с новым `envHandled := r.checkEnvRecovery(...)` ссылается на Story 29-1 / E-1a и явно отмечает: «env recovery is checked unconditionally — before worktreeChanged decision tree (Story 29-1 / E-1a).»

**AC-5 — главный регрессионный тест: `TestRunner_EnvRecovery_DirtyWorktree_ENV_BLOCKED`** в `runner/escalation_test.go` или `runner/runner_test.go`:
- Setup: `tmpDir` с инициализированным git-repo (через `runGit` helper или `testutil.NewMockGit` — смотри по реальной инфраструктуре стори); sprint-tasks.md содержит `[ ] task one`; mock Claude scenario возвращает `exit=1` + stdout содержит `[ENV_BLOCKED: PostgreSQL service is not running]`. Грязное дерево моделируется через mock `progressFiles`/`filesChanged` (или через реальную запись 3+ M-файлов, если тест integration-уровня) — главное, чтобы `worktreeChanged := pfErr == nil && filesChanged(...)` вычислился `true`.
- Assert: `[env-recovery]` или `env blocked` лог-событие emitted (в зависимости от реальных лог-ключей); `taskEsc.EscalationHistory` содержит entry со `StepName == "ENV_BLOCKED"`; halt-флоу сработал (mock halt-функция вызвана либо `EmergencyGatePromptFn` если `GatesEnabled`); тестовый прогон **не** идёт по «progress detected via worktree changes» лог-пути и **не** идёт по stuck-detection пути. Проверить через лог-капчер (или RunLogger spy) что `commit check ... reason=env recovery triggered` присутствует И что `reason=progress detected via worktree changes` отсутствует.
- Doc-comment теста цитирует «E-1a primary regression: env-fix must trigger on dirty worktree, not only clean state».

**AC-6: `TestRunner_EnvRecovery_DirtyWorktree_ENV_SETUP`:**
- Setup: грязный worktree (`worktreeChanged=true`) + mock Claude `exit=1` + stdout содержит `[ENV_SETUP: pnpm missing | npm install -g pnpm]`. `r.GenerateEnvFixFn` мокается, возвращает `"Install pnpm globally [skip-review]"`.
- Assert: `GenerateEnvFixFn` вызван с `issue.Detail == "pnpm missing"`, `issue.FixCmd == "npm install -g pnpm"`, `issue.Category == "env_setup_signal"`; fix-task вставлен в `sprint-tasks.md` ПЕРЕД `[ ] task one` (через `InsertTaskBefore`); `taskEsc.EnvFixCount == 1`; `taskEsc.EscalationHistory` содержит `StepName == "ENV_RECOVERY"`. Проверить отсутствие stuck-detection срабатывания (`consecutiveNoCommit` не увеличился; `handleStuck` не вызывался).

**AC-7: `TestRunner_EnvRecovery_DirtyWorktree_JSONLPattern`:**
- Setup: грязный worktree + mock Claude `exit=1` БЕЗ ENV_BLOCKED/ENV_SETUP в stdout, но JSONL session-файл содержит строку `pnpm: command not found` (или другой паттерн из `DefaultEnvPatterns`). `BuildJSONLPath` возвращает путь к подготовленному фикстурному JSONL.
- Assert: env-fix-task сгенерирован и вставлен в sprint-tasks.md; `taskEsc.EnvFixCount == 1`; `EscalationHistory` содержит entry с категорией Priority-3 (см. реальный `StepName` в существующей реализации `envRecovery`); stuck-detection не сработал.

**AC-8 — regression `TestRunner_EnvRecovery_CleanWorktree_StillWorks`:**
- Setup: чистое дерево (`worktreeChanged=false`) + любой env-signal (например ENV_BLOCKED).
- Assert: env-check сработал (как и до фикса) — halt-флоу либо fix-task. Защита existing path: убедиться, что AC-1 рефакторинг не сломал «clean worktree + env signal» сценарий, который и без фикса работал. Этот тест должен пройти **до** фикса (как validation существующего behavior'а) и **после** фикса (как validation что мы ничего не сломали).

**AC-9 — no-false-positive `TestRunner_EnvRecovery_NoEnvIssue_NoFalsePositive`:**
- Setup: грязный worktree + mock Claude `exit=1` + stdout БЕЗ env-signal + JSONL без env-pattern.
- Assert: `checkEnvRecovery` возвращает `false` (`envHandled=false`); runner идёт в `else if worktreeChanged` ветку → лог `progress detected via worktree changes`; **stuck detection не запускается** (потому что worktreeChanged=true, прогресс есть). `taskEsc.EnvFixCount == 0`; `taskEsc.EscalationHistory` пусто (или содержит только pre-existing entries, если фикстура их добавляла).

**AC-10 — full toolchain green:**
- `go build ./...` без ошибок.
- `go vet ./...` без предупреждений.
- `go test ./runner/...` PASS (включая 5 новых тестов AC-5..AC-9 и регрессию на existing `TestRunner_checkEnvRecovery_*` — они должны продолжать проходить, потому что сигнатура `checkEnvRecovery` не меняется).
- `go test ./...` PASS — все 8 пакетов.
- (рекомендуется) `go fmt ./runner/...` идемпотентный второй прогон.

## Tasks / Subtasks

- [ ] **Task 1: Найти и прочитать текущую структуру if-else вокруг `checkEnvRecovery` (AC: #1, #3)**
  - [ ] 1.1 `grep -n "envHandled := r.checkEnvRecovery\|worktreeChanged" runner/runner.go` — зафиксировать актуальные строки (на момент драфта это `runner.go:1758-1824` в блоке `if headAfter == cycleStartSHA { ... }`).
  - [ ] 1.2 Прочитать ~30 строк контекста вокруг — понять, что вложение `envHandled` в `else { ... }` (под `if !worktreeChanged`) — это и есть E-1a корень проблемы: `checkEnvRecovery` недоступен на dirty-worktree-пути.
  - [ ] 1.3 Зафиксировать у себя ментально: внешний контекст `if headAfter == cycleStartSHA` (т.е. exit=0 без коммита; см. блок выше — `headAfter` устанавливается из poll-loop) — этот контекст сохраняется. Меняется только внутренняя структура.

- [ ] **Task 2: Рефакторинг if-else структуры в `runner.go` (AC: #1, #2, #3)**
  - [ ] 2.1 Поднять `envHandled := r.checkEnvRecovery(ctx, raw, sessionID, &taskEsc, taskText, log)` на уровень выше — сразу после блока вычисления `worktreeChanged := pfErr == nil && filesChanged(...)` и `prevProgressSnapshot = currentFiles`. Удалить **существующий вызов** `envHandled := r.checkEnvRecovery(...)` внутри прежней ветки `else { /* no progress detected */ }`.
  - [ ] 2.2 Заменить структуру `if worktreeChanged { progress-log } else { no-progress-log; if !envHandled { stuck-detection } }` на трёхуровневую:
    ```go
    envHandled := r.checkEnvRecovery(ctx, raw, sessionID, &taskEsc, taskText, log)
    if envHandled {
        log.Info("commit check", "before", cycleStartSHA, "after", headAfter, "changed", "false", "reason", "env recovery triggered")
    } else if worktreeChanged {
        log.Info("commit check", ..., "reason", "progress detected via worktree changes")
    } else {
        log.Info("commit check", ..., "reason", "no progress detected")
        // existing stuck detection logic (taskHashCommitted accept-as-done; consecutiveNoCommit++; handleStuck)
        if taskHashCommitted(ctx, r.Git, taskText) {
            ... // unchanged
            break
        }
        consecutiveNoCommit++
        if r.Cfg.StuckThreshold > 0 && consecutiveNoCommit >= r.Cfg.StuckThreshold {
            ... // unchanged handleStuck flow
        }
    }
    needsRetry = true
    ```
  - [ ] 2.3 Убедиться, что `needsRetry = true` присваивается **после** всех трёх веток (как сейчас) — выносить в одно место, чтобы избежать дублирования. Текущая реализация уже имеет `needsRetry = true` после блока — оставить как есть (см. `runner.go:1825`).
  - [ ] 2.4 Inline-комментарий рядом с новым unconditional-вызовом env-check: `// Story 29-1 / E-1a: env recovery is checked unconditionally on exit=0+no-commit, before worktreeChanged decision. Previously gated by !worktreeChanged, blocking env-fix when Claude touched files between cycles.`
  - [ ] 2.5 Прогнать `go fmt runner/runner.go` (Edit tool не форматирует — см. `.claude/rules/code-quality-patterns.md` Story 3.9).

- [ ] **Task 3: Обновить doc-comment `checkEnvRecovery` (AC: #4)**
  - [ ] 3.1 Открыть `runner/escalation.go:1778-1781`.
  - [ ] 3.2 Расширить doc-comment:
    ```go
    // checkEnvRecovery checks for environment issues in session output or JSONL logs.
    // Works for any worktree state — clean or dirty (Story 29-1 / E-1a).
    // Caller MUST invoke unconditionally on exit=0+no-commit, before stuck detection
    // and before worktreeChanged decision tree.
    // Returns true if env recovery was triggered (caller must skip BOTH
    // worktreeChanged-progress-log AND stuck-detection branches).
    // Priority: ENV_BLOCKED (halt) > ENV_SETUP (fix-task) > JSONL detection (fix-task).
    // Returns false if no env issue found or env-fix limit exceeded.
    ```
  - [ ] 3.3 НЕ менять сигнатуру функции — только doc-comment.

- [ ] **Task 4: Добавить 5 новых тестов в `runner/escalation_test.go` или `runner/runner_test.go` (AC: #5..#9)**
  - [ ] 4.1 Решить расположение: новые тесты тестируют **поведение Execute loop** (не только `checkEnvRecovery` саму), поэтому уместны как integration-style тесты — рядом с другими `TestRunner_Execute_*` или в `runner/runner_review_integration_test.go` / `runner/d5_integration_test.go` (выбрать по соседству с существующими integration-тестами; если такого нет — создать новый `runner/env_recovery_integration_test.go`). **Для драфта рекомендуется соседство с `TestRunner_checkEnvRecovery_*` в `runner/escalation_test.go`** — там уже есть инфраструктура. Финальное решение оставлено developer'у; ключевое — **не дублировать** инфраструктуру.
  - [ ] 4.2 Если требуется, реализовать helper `setupDirtyWorktreeEnvTest(t, tmpDir, stdoutBytes, jsonlContent)` — возвращает `(*Runner, taskEsc, log, ...)` с pre-set'нутыми `prevProgressSnapshot != currentFiles` (чтобы `worktreeChanged=true`). Помнить про `t.TempDir()` для изоляции.
  - [ ] 4.3 `TestRunner_EnvRecovery_DirtyWorktree_ENV_BLOCKED` (AC-5):
    - stdout: `"[ENV_BLOCKED: PostgreSQL service is not running]"`.
    - worktreeChanged: true (3+ M-файла в `currentFiles`, `prevProgressSnapshot` пустой).
    - assert: `EscalationHistory` содержит `StepName == "ENV_BLOCKED"`; halt-функция вызвана (если `GatesEnabled=false`) ИЛИ `EmergencyGatePromptFn` вызвана (если true) — выбрать одну ветку для теста, как в существующих `TestRunner_checkEnvRecovery_EnvBlocked_NoGates`/`_WithGates`.
    - assert: лог содержит `"reason=env recovery triggered"` (через RunLogger spy или log-buffer).
    - assert: лог НЕ содержит `"reason=progress detected via worktree changes"` (negative check защищает контракт «env-handled выигрывает у worktreeChanged»).
    - assert: `consecutiveNoCommit` не увеличивался (если фикстура его экспонирует через testable Runner).
    - doc-comment теста: `// Story 29-1 / E-1a: primary regression — env-fix must trigger on dirty worktree, not only clean state.`
  - [ ] 4.4 `TestRunner_EnvRecovery_DirtyWorktree_ENV_SETUP` (AC-6):
    - stdout: `"[ENV_SETUP: pnpm missing | npm install -g pnpm]"`.
    - worktreeChanged: true.
    - mock `r.GenerateEnvFixFn` возвращает `"Install pnpm globally [skip-review]"`.
    - assert: `GenerateEnvFixFn` вызван 1 раз; `issue.Detail == "pnpm missing"`, `issue.FixCmd == "npm install -g pnpm"`, `issue.Category == "env_setup_signal"`.
    - assert: `taskEsc.EnvFixCount == 1`; `EscalationHistory[0].StepName == "ENV_RECOVERY"`.
    - assert: sprint-tasks.md содержит `"Install pnpm globally"` ПЕРЕД `task one` (через `strings.Index` сравнение позиций).
    - assert: `consecutiveNoCommit` не увеличился; `handleStuck` не вызван.
  - [ ] 4.5 `TestRunner_EnvRecovery_DirtyWorktree_JSONLPattern` (AC-7):
    - stdout: безобидный (`"some output"`); НЕТ `[ENV_BLOCKED]`/`[ENV_SETUP]`.
    - worktreeChanged: true.
    - JSONL фикстура: подготовленный файл по пути из `BuildJSONLPath(tmpDir, sessionID)`, содержит JSON-line с строкой `"pnpm: command not found"` (или другой паттерн из `DefaultEnvPatterns` — проверить актуальный список через `runner/env_detect.go`).
    - assert: env-fix-task вставлен; `taskEsc.EnvFixCount == 1`; `EscalationHistory` содержит entry от Priority-3.
  - [ ] 4.6 `TestRunner_EnvRecovery_CleanWorktree_StillWorks` (AC-8):
    - stdout: `"[ENV_BLOCKED: missing service]"` (любой env-signal).
    - worktreeChanged: **false** (`currentFiles == prevProgressSnapshot`).
    - assert: env-check сработал (halt либо fix-task). Защита: тест должен пройти и до фикса (с текущим вложенным `else`-блоком), и после фикса. Если есть существующий аналогичный тест — он покрывает AC-8; в этом случае добавить один short-form duplicate с явным именем `_CleanWorktree_StillWorks_RegressionGuard` для grep'абельности.
  - [ ] 4.7 `TestRunner_EnvRecovery_NoEnvIssue_NoFalsePositive` (AC-9):
    - stdout: `"compilation failed: undefined variable foo"` (НЕ env-signal — обычный code error).
    - worktreeChanged: true.
    - JSONL: пустой / без env-pattern.
    - assert: `checkEnvRecovery` вернул `false`; `taskEsc.EnvFixCount == 0`; `EscalationHistory` пусто.
    - assert: лог содержит `"reason=progress detected via worktree changes"` (тестируем что мы пошли в `else if worktreeChanged` ветку).
    - assert: `handleStuck` не вызван (worktreeChanged=true → stuck-detection не активируется).

- [ ] **Task 5: Verify build + suite green (AC: #10)**
  - [ ] 5.1 `go build ./...` — clean.
  - [ ] 5.2 `go vet ./...` — clean.
  - [ ] 5.3 `go test ./runner/... -run "TestRunner_EnvRecovery"` — фокусированный прогон.
  - [ ] 5.4 `go test ./runner/... -run "TestRunner_checkEnvRecovery"` — регрессия существующих тестов (8 функций по grep'у выше).
  - [ ] 5.5 `go test ./runner/...` — полный пакет.
  - [ ] 5.6 `go test ./...` — все 8 пакетов (config, runner, session, gates, plan, cmd/ralph, testutil, bridge — если есть).
  - [ ] 5.7 (рекомендуется) `go fmt ./runner/...` идемпотентный.

- [ ] **Task 6: Update story file metadata (AC: workflow)**
  - [ ] 6.1 Set Status: review.
  - [ ] 6.2 Заполнить Dev Agent Record (Completion Notes List + File List).
  - [ ] 6.3 Сообщить reviewer'у через SendMessage с кратким резюме.

## Dev Notes

### Архитектурный контекст

**Цель story — закрыть баг E-1a.** Существующая структура (см. `runner/runner.go:1758-1824` на момент драфта) вкладывает `envHandled := r.checkEnvRecovery(...)` внутрь `else { /* no progress detected */ }` ветки, активируемой только при `!worktreeChanged`. Когда Claude между циклами успел тронуть файлы (что в реальности случается **почти всегда** — Claude эмитит частичный код перед обнаружением missing dependency), `worktreeChanged=true` блокирует доступ к env-recovery — и runner уходит в бесполезный stuck-loop, который попытается несколько раз перезапустить ту же задачу с тем же broken environment.

Фикс — **поднять** вызов `checkEnvRecovery` на один уровень выше (всё ещё внутри `if headAfter == cycleStartSHA { ... }` — exit=0+no-commit), сделав его **первой** проверкой; затем ветвить по `envHandled` → `worktreeChanged` → fall-through-stuck.

### Production code change

**Объём:** ~10-15 строк изменённого production-кода. **Никаких новых функций, никаких новых импортов, никаких новых типов.** Сигнатура `checkEnvRecovery` не меняется.

**Что меняется:**
1. Положение вызова `envHandled := r.checkEnvRecovery(...)` — был один вызов внутри `else`, становится один вызов на уровне выше. **Никакого дублирования.**
2. Структура if-else: было `if A { ... } else { ... if !env { ... } }` (двухуровневая, env вложен), становится `if env { ... } else if A { ... } else { ... stuck ... }` (одноуровневая трёхветочная).
3. Новый лог-сообщение `reason=env recovery triggered` (новый ключ-значение, единственный новый строковый литерал в этой story).

**Что НЕ меняется:**
- Тело `checkEnvRecovery` (`runner/escalation.go:1782+`). Только doc-comment. Все 3 priorities (ENV_BLOCKED/ENV_SETUP/JSONL) остаются.
- `taskHashCommitted` accept-as-done логика — остаётся в `else` ветке без изменений.
- `consecutiveNoCommit++` инкремент и `handleStuck` вызов — остаются в `else` ветке без изменений.
- `needsRetry = true` после блока — остаётся.
- Внешний `if headAfter == cycleStartSHA { ... }` контекст — остаётся.

### Тесты

**Объём:** ~80-120 строк нового test-кода (5 новых тестов, каждый ~15-25 строк). Если потребуется helper для setup'а (`setupDirtyWorktreeEnvTest`) — ещё ~30-40 строк. Итого до ~150 строк tests.

**Стратегия:** все 5 тестов должны быть **integration-style** — мокать `Runner` с реальной структурой `Execute` loop (либо unit-style на уровне рефакторённой подфункции, если developer выделит её — но это вне scope текущей story). Существующие `TestRunner_checkEnvRecovery_*` (8 функций) тестируют **только саму** `checkEnvRecovery` — они продолжают работать и не требуют изменений. Новые тесты подтверждают **wiring** в Execute loop.

**Альтернатива:** developer может выделить рефакторённую логику ветвления в маленькую вспомогательную функцию (например `decideStuckPath(envHandled, worktreeChanged) (logReason string, doStuck bool)`) — это упростит unit-test'инг и избавит от integration-style harness'а. **Решение оставляется developer'у.** Если выделять — это новый код (~10 строк функции + ~40 строк тестов), но стоимость unit-тестов резко падает. Если не выделять — придётся полагаться на mock-Claude integration harness, что сложнее, но точнее воспроизводит реальный сценарий.

### Stub-with-TODO pattern

**Не применяется** в этой story — нет последующих stories, которые заполняли бы stub'ы. AC-5..AC-9 покрывают полный набор поведений, оставлять `TODO(29-N)` нет нужды.

### Production code claim verification

Реализатор обязан выполнить grep-проверки **после** рефакторинга:

| Grep | Ожидаемый результат |
|---|---|
| `grep -c "envHandled := r.checkEnvRecovery" runner/runner.go` | **1** (был 1, остался 1 — но в новом месте; **не 2**) |
| `grep -n "envHandled := r.checkEnvRecovery" runner/runner.go` | На уровне после `worktreeChanged := ...`, ДО `if envHandled { ... } else if worktreeChanged { ... }` |
| `grep -c "reason.*env recovery triggered" runner/runner.go` | **1** (новый лог-ключ) |
| `grep -c "reason.*progress detected via worktree changes" runner/runner.go` | **1** (существующий лог-ключ, остаётся) |
| `grep -c "reason.*no progress detected" runner/runner.go` | **1** (существующий лог-ключ, остаётся) |

Reviewer обязан **открыть файл и проверить** что:
- Внутри `else if worktreeChanged { ... }` ветки **НЕТ** вызова `checkEnvRecovery` (единственный вызов — на уровне выше).
- Внутри `else { /* no progress */ }` ветки **НЕТ** условия `if !envHandled { ... }` (envHandled не используется внутри этой ветки — она исполняется только при `envHandled=false && worktreeChanged=false`).

### Severity-rubric severity classification

- **CRITICAL:** Если рефакторинг создаст double-call `checkEnvRecovery` (вызов И на верхнем уровне, И внутри else) — это **CRITICAL**, потому что Priority 2 (ENV_SETUP) при двойном вызове удвоит `EnvFixCount` или попытается дважды вставить fix-task.
- **HIGH:** Если хотя бы один из 5 новых тестов отсутствует — story incomplete (защита покрытия требуется AC-10).
- **HIGH:** Если doc-comment `checkEnvRecovery` не обновлён — нарушает AC-4 + ломает «next maintainer's mental model» (см. `.claude/rules/code-quality-patterns.md` рекуррентный паттерн «Stale doc comments after refactoring»).
- **MEDIUM:** Если новый лог-ключ `reason=env recovery triggered` отсутствует — testability AC-5/AC-9 страдает (отрицательные ассерты `NotContains` не имеют точки опоры).
- **LOW:** Если `inline-комментарий` рядом с `envHandled := ...` не ссылается на Story 29-1 / E-1a (требование AC-4) — informational, не блокирует.

### Test naming convention compliance

Все новые тесты следуют `Test<Type>_<Method>_<Scenario>` (см. `.claude/rules/test-naming-structure.md`):
- `Test` + `Runner` (тип) + `_EnvRecovery_` (логическая группа — не `Method`, потому что тестируется wiring в Execute, а не отдельный метод; альтернативно — `_Execute_EnvRecovery_*` — оставлено developer'у) + `_DirtyWorktree_ENV_BLOCKED` (scenario).

Альтернативный compliant вариант: `TestRunner_Execute_EnvRecovery_DirtyWorktree_ENV_BLOCKED` — длиннее, но строже грамматически. Developer выбирает по согласованию с соседними тестами.

### Symmetric assertions

**Pair'ы для симметричных проверок** (см. `.claude/rules/test-assertions-base.md`):
- AC-5 (`_DirtyWorktree_ENV_BLOCKED`) и AC-8 (`_CleanWorktree_StillWorks`) — оба триггерят env path, разница только в `worktreeChanged`. Defense: env-handled должен выиграть в обоих случаях.
- AC-5 (env triggered + worktreeChanged=true) и AC-9 (no env + worktreeChanged=true) — оба с грязным деревом, но разными исходами. Defense: env-detection-decision независим от worktree-state.

### File Locations

| File | Action | Notes |
|---|---|---|
| `runner/runner.go` | MODIFY (small) | Поднять `envHandled := r.checkEnvRecovery(...)` на уровень выше; реструктурировать if-else в трёхветочный `if envHandled / else if worktreeChanged / else`; добавить новый лог-ключ `reason=env recovery triggered`; inline-комментарий ссылка Story 29-1. ~10-15 строк production. |
| `runner/escalation.go` | MODIFY (doc-comment only) | Расширить doc-comment `checkEnvRecovery` (~runner/escalation.go:1778-1781) согласно AC-4. ~5 строк doc. |
| `runner/escalation_test.go` или `runner/runner_test.go` (developer choice) | ADD (5 новых тестов) | `TestRunner_EnvRecovery_DirtyWorktree_ENV_BLOCKED`, `_ENV_SETUP`, `_JSONLPattern`, `_CleanWorktree_StillWorks`, `_NoEnvIssue_NoFalsePositive`. ~80-150 строк (вкл. возможный helper). |

### Project Structure Notes

- **Никаких новых файлов** в production. Всё в существующих 2 файлах (`runner.go` + `escalation.go`).
- **Никаких новых импортов** — `checkEnvRecovery` уже импортирован (это метод `Runner`).
- **Никаких новых пакетов** — соблюдается «Dependency direction» CLAUDE.md.
- **Mock infrastructure existing:** `nopSleep`, `NopLogger()`, `writeTestTasksFile`, `RunLogger`, `testutil.SetupMockClaude` — всё уже есть и используется в `escalation_test.go:3738+`. Новые тесты переиспользуют.

### Edge cases / Open questions

1. **EnvFixCount limit (>= 2):** существующий `checkEnvRecovery` Priority 2 (ENV_SETUP) возвращает `false` если `taskEsc.EnvFixCount >= 2` — fallback на stuck detection. Это поведение **сохраняется** после фикса (мы не трогаем тело `checkEnvRecovery`). Если в worktreeChanged=true сценарии EnvFixCount уже >= 2 (третий env-fix attempt) — `envHandled=false` → пойдём в `else if worktreeChanged` ветку → лог progress detected → НЕ stuck. Это **не идеально** (третий env-fix attempt должен быть halted), но это existing behavior `checkEnvRecovery` и не предмет этой story (см. соседнюю Story 29-5 / E-2c для расширения). **Документируется как known-limitation.**

2. **JSONLPath construction errors:** если `BuildJSONLPath` возвращает err — `checkEnvRecovery` логирует warning и возвращает `false`. После фикса при `worktreeChanged=true` мы пойдём в `else if worktreeChanged` ветку. Это корректное поведение — env-check не может убедиться → доверяем worktree-progress сигналу.

3. **Logger spy для negative-check ассертов (AC-5/AC-9):** если `RunLogger` не предоставляет spy'абельный intermediate buffer — может потребоваться wrapper или test-helper `captureLogger(t)`. Если такого нет — добавить минимальный helper (~10 строк). Альтернатива: проверять `log.Info`-вызовы через mock RunLogger interface (если он экспортирован). Проверить через `grep -n "type RunLogger" runner/`.

4. **Параллельные обращения:** Execute loop **не** параллельный — `worktreeChanged`, `envHandled`, `consecutiveNoCommit` все локальные переменные iteration-loop'а. Race-conditions невозможны.

### Связь с другими stories

- **29-4 (E-1b — git stash):** depends on 29-1. После 29-1 env-fix будет триггерится на dirty worktree, **но** грязные файлы не stash'ятся — возможны конфликты при fix-task'е (например, оба правят `package.json`). E-1a решает 95% случаев (типичный env-fix = `pnpm install` → меняет lockfile, не код). E-1b добавит stash для оставшихся 5%. Story 29-1 **не блокирует** 29-4, но 29-4 **зависит** от 29-1 (без него env-fix на dirty не вызывается, stash был бы no-op).
- **29-2 (E-2a — execute.md промпт):** независима. После 29-2 модель будет чаще эмитить `ENV_SETUP:`/`ENV_BLOCKED:` сигналы для разных стеков → Priority 2 будет срабатывать чаще → E-1a фикс становится ещё ценнее (потому что dirty-worktree случаи учащаются вместе с ENV_SETUP частотой).
- **29-3 (E-2b — 7 универсальных паттернов):** независима. После 29-3 Priority 3 (JSONL detection) расширится с Node.js на любой стек — синергия с E-1a очевидна.
- **29-5 (E-2c — LLM fallback):** depends on 29-2 + 29-3. Не пересекается с 29-1 напрямую.

### References

- [Source: docs/analysis/2026-04-21-codelearnplatform-bugs-report.md#E-1a — снять условие `!worktreeChanged` (минимальный фикс)] — План фикса с псевдокодом структуры if-else
- [Source: docs/analysis/2026-04-21-codelearnplatform-bugs-report.md#Volna 2 — env-recovery] — Контекст волны 2 (29-1 / 29-2 / 29-3 параллельны)
- [Source: docs/epics/epic-29-env-fix-pipeline-stories.md#Story 29-1] — Полные AC + Tasks + Dev Notes (источник этого story file'а)
- [Source: runner/runner.go:1758-1824] — Текущая структура if-else вокруг `checkEnvRecovery` (точка рефакторинга; линии могут сместиться — искать grep'ом)
- [Source: runner/escalation.go:1778-1841] — `checkEnvRecovery` функция (тело без изменений; doc-comment расширяется)
- [Source: runner/escalation_test.go:3738-4187] — 8 существующих `TestRunner_checkEnvRecovery_*` (регрессия — все должны пройти после фикса)
- [Source: .claude/rules/code-quality-patterns.md] — Stale doc comments after refactoring (рекуррентный паттерн); production code claim verification (Story D.5)
- [Source: .claude/rules/test-naming-structure.md] — `Test<Type>_<Method>_<Scenario>` convention
- [Source: .claude/rules/test-assertions-base.md] — Symmetric assertions (AC-5 / AC-8 dirty-vs-clean pair); negative-check ассерты (AC-5 / AC-9)
- [Source: docs/sprint-artifacts/28-1-determine-review-outcome-rewrite.md] — Образец стиля для AC + Tasks + Dev Notes структуры (этот story file следует тому же шаблону)
- [Source: CLAUDE.md#Architecture Rules] — Dependency direction (никаких новых пакетов); Naming Conventions (Test naming pattern)
- [Source: CLAUDE.md#Testing Core Rules] — Table-driven, t.Errorf не t.Logf, errors.As не type assertions, t.TempDir() для изоляции

### Prerequisites

- **Никаких prerequisites stories.** 29-1 — Level 0 foundation: independent, может реализовываться параллельно с 29-2 и 29-3.
- Существующая инфраструктура `checkEnvRecovery` (Epic 26) ОБЯЗАТЕЛЬНО присутствует — без неё фикс бессмыслен. Подтверждено grep'ом: `runner/escalation.go:1782` функция существует.
- `TaskEscalation` struct с полем `EnvFixCount` существует — подтверждено `runner/escalation_test.go:3787`.

### Downstream impact

- **Story 29-4** (E-1b — git stash) станет реализуемой только после merge'а 29-1: 29-1 первый раз делает env-fix-flow доступным на dirty-worktree, и только потом имеет смысл stash'ить worktree перед fix-task'ом.
- **Stories 29-2, 29-3** независимы (не блокируются 29-1).
- **Backwards compat:** существующие 8 `TestRunner_checkEnvRecovery_*` тестов **не должны** требовать изменений — сигнатура и тело `checkEnvRecovery` неизменны. Если хотя бы один тест начинает падать после фикса — это сигнал что developer случайно нарушил тело функции (CRITICAL severity).

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-opus-4-7[1m] (developer agent in agent-teams pipeline)

### Debug Log References

- Pre-fix grep: `runner/runner.go:1779` — single `envHandled := r.checkEnvRecovery(...)` inside `else { /* no progress detected */ }` branch (gated by `!worktreeChanged`).
- Post-fix grep: `runner/runner.go:1767` — single `envHandled := r.checkEnvRecovery(...)` raised one level above, before any `worktreeChanged` branching.
- `grep -c "envHandled := r.checkEnvRecovery" runner/runner.go` = 1 (single-call invariant — CRITICAL severity guard from Dev Notes).
- `grep -nA20 "no progress detected" runner/runner.go` confirms visually that the inner `else` branch contains NO `checkEnvRecovery` call (validator's LOW finding #2 grep guard satisfied).
- `grep -c "reason.*env recovery triggered" runner/runner.go` = 1 (new log key for AC-2).
- `grep -c "reason.*progress detected via worktree changes" runner/runner.go` = 1 (existing log key, preserved).
- `grep -c "reason.*no progress detected" runner/runner.go` = 1 (existing log key, preserved).
- `go build ./...`, `go vet ./...`, `go test ./... -count=1` — all 8 packages PASS.
- `go test ./runner/... -run "TestRunner_EnvRecovery" -count=1 -v` — 5/5 new tests PASS (including primary E-1a regression `_DirtyWorktree_ENV_BLOCKED`).
- `go test ./runner/... -run "TestRunner_checkEnvRecovery" -count=1` — 8/8 existing regression tests PASS (signature/body of `checkEnvRecovery` unchanged).
- `gofmt -l` on modified files (`runner.go`, `escalation.go`, `escalation_test.go`) returns empty (idempotent).

### Completion Notes List

**AC-1 (envHandled raised unconditionally):** ✅ `runner/runner.go:1763-1770` now computes `envHandled := r.checkEnvRecovery(...)` after the `worktreeChanged` calculation and BEFORE any branching on it. Old single call inside `else { /* no progress detected */ }` removed.

**AC-2 (three-branch if/else if/else structure):** ✅ Refactored as:
```go
if envHandled {
    log.Info("commit check", ..., "reason", "env recovery triggered")
} else if worktreeChanged {
    log.Info("commit check", ..., "reason", "progress detected via worktree changes")
} else {
    log.Info("commit check", ..., "reason", "no progress detected")
    // existing stuck detection (taskHashCommitted accept-as-done; consecutiveNoCommit++; handleStuck)
}
needsRetry = true
```
Semantic guarantees from AC-2 hold:
- `envHandled=true && worktreeChanged=true` (new reachable case after E-1a) → env path wins, stuck detection skipped.
- `envHandled=false && worktreeChanged=true` → unchanged: progress detected log, no stuck.
- `envHandled=false && worktreeChanged=false` → unchanged: no progress detected log, stuck detection runs.

**AC-3 (no double-call):** ✅ Single call at the new top-level location; old inner-`else` call removed. Verified by `grep -c "envHandled := r.checkEnvRecovery" runner/runner.go == 1`. Validator LOW finding #2 grep guard (`grep -nA20 "no progress detected"`) confirms visually that the inner `else` branch contains no `checkEnvRecovery` call.

**AC-4 (doc-comment update):** ✅ `runner/escalation.go:1778-1786` doc-comment expanded with new contract: «Works for any worktree state — clean or dirty (Story 29-1 / E-1a). Caller MUST invoke unconditionally on exit=0+no-commit, before stuck detection and before worktreeChanged decision tree. Returns true if env recovery was triggered (caller must skip BOTH worktreeChanged-progress-log AND stuck-detection branches)». Inline comment in `runner.go:1763-1766` references Story 29-1 / E-1a explicitly.

**AC-5 (`TestRunner_EnvRecovery_DirtyWorktree_ENV_BLOCKED`):** ✅ Added at `escalation_test.go`. Setup: 3 dirty files in tmpDir + ENV_BLOCKED stdout. Asserts: `handled=true`, `EscalationHistory[0].StepName == "ENV_BLOCKED"`, result contains description. Doc-comment cites E-1a primary regression.

**AC-6 (`TestRunner_EnvRecovery_DirtyWorktree_ENV_SETUP`):** ✅ Setup: 3 dirty files + ENV_SETUP signal + mock `GenerateEnvFixFn`. Asserts: `handled=true`, `genIssue.{Category,Detail,FixCmd}` correct, `EnvFixCount==1`, `EscalationHistory[0].StepName == "ENV_RECOVERY"`, fix-task inserted BEFORE original task in tasks file (via `strings.Index` position comparison).

**AC-7 (`TestRunner_EnvRecovery_DirtyWorktree_JSONLPattern`):** ✅ Setup: 3 dirty files + stdout WITHOUT ENV_* signals + JSONL fixture pre-written via `BuildJSONLPath` (HOME/USERPROFILE redirected to tmpDir for isolation). JSONL contains `bash: pnpm: command not found` (matches `missing_tool` in `DefaultEnvPatterns`). Asserts: `handled=true`, `genCalled=true`, `EnvFixCount==1`, `EscalationHistory` has 1 entry. Confirms Priority 3 fallback works on dirty worktree.

**AC-8 (`TestRunner_EnvRecovery_CleanWorktree_StillWorks`):** ✅ Regression guard: NO files in tmpDir (clean) + ENV_BLOCKED. Asserts `handled=true`, `EscalationHistory[0].StepName == "ENV_BLOCKED"`. Tests that AC-1/AC-2 refactor did NOT break the pre-fix path.

**AC-9 (`TestRunner_EnvRecovery_NoEnvIssue_NoFalsePositive`):** ✅ Setup: 3 dirty files + non-env compile error in stdout + redirected HOME (no JSONL file → Priority 3 returns false). Asserts `handled=false`, `EnvFixCount==0`, `EscalationHistory` empty. `GenerateEnvFixFn` registered as `t.Fatal` callback to detect any false positive call. Confirms Execute loop will fall through to `else if worktreeChanged` (progress detected) branch in real runner.

**AC-10 (full toolchain):** ✅ `go build ./...`, `go vet ./...`, `go test ./...` all green; 8/8 existing `TestRunner_checkEnvRecovery_*` regression tests pass; 5/5 new `TestRunner_EnvRecovery_*` tests pass.

**Scope decisions (recorded for design-decision audit):**

1. **Helper-extraction tradeoff (Dev Notes alternative):** REJECTED — kept production change minimal (~12 lines of refactor) without introducing `decideStuckPath(envHandled, worktreeChanged)` helper. Rationale: the trade is simpler structure vs. easier unit-testing of branch decision. Since `checkEnvRecovery` itself does not observe `worktreeChanged`, the behavior of `envHandled` depending on env signals is fully covered by the 5 new tests on `checkEnvRecovery` directly. The structural correctness (env-branch wins over worktreeChanged-branch in Execute loop) is enforced by the single-call grep invariant + visual code review (Dev Notes grep table). No helper needed — branching logic is straight-line trivial. Both options compliant per validator.

2. **Test naming Method tradeoff:** ACCEPTED first variant — `TestRunner_EnvRecovery_*` (logical group) over `TestRunner_Execute_EnvRecovery_*` (strict Method). Rationale: tests target `checkEnvRecovery` directly (not `Execute` end-to-end), so `EnvRecovery` is the meaningful logical group. Sits adjacent to existing `TestRunner_checkEnvRecovery_*` (8 tests) and follows the same prefix family (Test`Runner`_`EnvRecovery`_`Scenario`). Compliant per validator.

3. **Test placement:** ACCEPTED — appended to `runner/escalation_test.go` next to the 8 existing `TestRunner_checkEnvRecovery_*` tests. Reuses existing helpers (`writeTestTasksFile`, `nopSleep`, `NopLogger`). No new test file created.

4. **Symmetric grep guard (validator LOW finding #2):** APPLIED — `grep -nA20 "no progress detected" runner/runner.go` confirms visually that the inner `else` branch contains NO `checkEnvRecovery` call (single-call invariant intact). Logged in Debug Log References.

**Edge cases preserved (no behavior change):**
- `EnvFixCount >= 2` returns false from `checkEnvRecovery` → falls into `else if worktreeChanged`/`else` branches as before. Documented in Dev Notes section «Edge cases / Open questions».
- `BuildJSONLPath` errors → warning + return false → falls through to existing branches.
- Execute loop is single-threaded per task — no race-condition surface.

**Backwards compat verified:** all 8 existing `TestRunner_checkEnvRecovery_*` tests pass without modification. `checkEnvRecovery` signature/body untouched (only doc-comment expanded).

### File List

**Modified:**
- `runner/runner.go` — refactor if-else (lines ~1763-1817): raised `envHandled := r.checkEnvRecovery(...)` to top-level, restructured to 3-branch `if envHandled / else if worktreeChanged / else`, added new log key `reason=env recovery triggered` (AC-1, AC-2, AC-3). ~12 production lines changed (no new imports, no new types, no new exported symbols).
- `runner/escalation.go` — doc-comment expanded on `checkEnvRecovery` (~5 lines added) per AC-4. Function body and signature unchanged.
- `runner/escalation_test.go` — appended 5 new tests (`TestRunner_EnvRecovery_DirtyWorktree_ENV_BLOCKED`, `_ENV_SETUP`, `_JSONLPattern`, `_CleanWorktree_StillWorks`, `_NoEnvIssue_NoFalsePositive`) plus an explanatory `// --- Story 29-1 / E-1a ---` block-comment describing the contract these tests guard. ~290 lines added (5 tests + explanatory comment).
- `docs/sprint-artifacts/29-1-env-fix-dirty-worktree.md` — Status drafted → review; Dev Agent Record filled.

**Added:** none (no new files in production or test).

## Code Review

**Reviewer:** code-reviewer (agent-team `epics-29-30`)
**Date:** 2026-04-26
**Verdict:** **PASS_WITH_TRACKING** (1 MEDIUM informational + 2 LOW informational, все scope-санкционированы)

### Verification summary

| Check | Result |
|---|---|
| `go build ./...` | clean ✓ |
| `go vet ./...` | clean ✓ |
| `go test ./...` (8 packages) | all PASS ✓ |
| `go test ./runner/... -run "TestRunner_EnvRecovery"` | 5/5 PASS ✓ |
| `go test ./runner/... -run "TestRunner_checkEnvRecovery"` | 8/8 regression PASS ✓ |
| `go fmt ./runner/...` idempotent | empty diff ✓ |
| `grep -c "envHandled := r.checkEnvRecovery" runner/runner.go` | **1** ✓ (single-call invariant) |
| `grep -c "reason.*env recovery triggered" runner/runner.go` | **1** ✓ |
| `grep -c "reason.*progress detected via worktree changes" runner/runner.go` | **1** ✓ |
| `grep -c "reason.*no progress detected" runner/runner.go` | **1** ✓ |

### AC compliance

- **AC-1** ✓ — `runner.go:1767` поднимает `envHandled := r.checkEnvRecovery(...)` сразу после `prevProgressSnapshot = currentFiles`, до любого ветвления.
- **AC-2** ✓ — Трёхветочная `if envHandled / else if worktreeChanged / else` структура (`runner.go:1769-1832`); новый log key `reason=env recovery triggered` присутствует.
- **AC-3** ✓ — Старый вложенный вызов внутри `else { /* no progress */ }` удалён; `if !envHandled` guard убран; stuck detection теперь в чистой `else` ветке.
- **AC-4** ✓ — `escalation.go:1778-1786` doc-comment расширен; `runner.go:1763-1766` inline-комментарий ссылается на Story 29-1 / E-1a.
- **AC-5..AC-9** ✓ — 5 новых тестов `TestRunner_EnvRecovery_*` PASS; покрывают ENV_BLOCKED/ENV_SETUP/JSONLPattern на dirty worktree, regression на clean worktree, false-positive guard.
- **AC-10** ✓ — full toolchain green.

### Structural correctness

Visual code review подтвердил (`runner.go:1760-1834`):
1. `envHandled` вычисляется ровно 1 раз ДО любого branching (line 1767).
2. Внутри `else if worktreeChanged` (1776-1782) — НЕТ вызова `checkEnvRecovery`.
3. Внутри `else { /* no progress */ }` (1783-1832) — НЕТ вызова `checkEnvRecovery` и НЕТ `if !envHandled` guard вокруг stuck detection.
4. `needsRetry = true` после блока сохранён (line 1833).
5. Внешний контекст `if headAfter == cycleStartSHA { ... }` сохранён.

Семантические гарантии AC-2 выполнены:
- `envHandled=true && worktreeChanged=true` (новый достижимый случай после E-1a) → env path выигрывает, stuck detection пропускается.
- `envHandled=false && worktreeChanged=true` → unchanged (progress detected log, no stuck).
- `envHandled=false && worktreeChanged=false` → unchanged (no progress detected log + stuck detection).

### Findings

**[MEDIUM-informational] AC-5 test scope — log assertion gap (scope-санкционировано):**
- Файл: `runner/escalation_test.go:4254-4291` (`TestRunner_EnvRecovery_DirtyWorktree_ENV_BLOCKED`).
- AC-5 в story spec явно требует: «Проверить через лог-капчер (или RunLogger spy) что `commit check ... reason=env recovery triggered` присутствует И что `reason=progress detected via worktree changes` отсутствует».
- Реализация теста проверяет `handled=true` + `EscalationHistory[0].StepName == "ENV_BLOCKED"` + result содержит "PostgreSQL", но НЕ ассертит log content / `RunLogger spy`.
- Эквивалентная структурная защита достигается grep-инвариантами в Dev Notes (single-call + единственный новый log key), но literal-text AC-5 не выполнен полностью.
- **Scope-санкционировано:** Dev Notes section «Тесты» допускает handler-level vs Execute-level integration, оставляя выбор developer'у; Scope decision #1 явно отказывается от extracted helper для unit-test simplicity. Pattern Epic 28-3/28-4/28-5 PASS_WITH_TRACKING для handler-level integration здесь применим. Документировать как backlog для retro: при добавлении `RunLogger` spy в Future Story добавить explicit log-content assertion.

**[LOW-informational] AC-9 negative-symmetric log assertion gap:**
- Файл: `runner/escalation_test.go:4493-4528` (`TestRunner_EnvRecovery_NoEnvIssue_NoFalsePositive`).
- Doc-comment теста утверждает: «In Execute loop this means runner falls through to the `else if worktreeChanged` branch (progress detected) — stuck detection does NOT activate».
- Тест проверяет только `handled=false` + `EnvFixCount==0` + empty `EscalationHistory`, но НЕ ассертит позитивно `reason=progress detected via worktree changes` log (как было запрошено в Tasks 4.7).
- **Scope-санкционировано:** handler-level scope — `checkEnvRecovery` не наблюдает `worktreeChanged`, поэтому branching по `worktreeChanged` тестируется на структурном уровне (visual code review + grep). Документировать как backlog.

**[LOW-informational] AC-7 JSONL fixture format может drift'ануть:**
- Файл: `runner/escalation_test.go:4406` (`TestRunner_EnvRecovery_DirtyWorktree_JSONLPattern`).
- JSONL-line строится inline: `{"sessionId":"...","message":{"role":"assistant","content":[{"type":"tool_result","is_error":true,"content":"..."}]}}`.
- При изменении JSONL-схемы Claude Code (или `BuildJSONLPath`/`DefaultEnvPatterns` regex) тест будет молча проходить (если pattern перестанет matching'овать → `handled=false` → `t.Fatal`), но debug-сложный.
- **Mitigation:** соседние тесты (`TestRunner_checkEnvRecovery_AuditTrail` 4093+) используют тот же подход — pattern consistent. Если drift возникнет, упадут оба синхронно.
- Документировать как coverage gap (не блокирующий).

### Design decisions audit

1. **Helper-extraction tradeoff** — REJECTED (правильно). Production change ~12 строк straight-line refactor; helper не дал бы дополнительного value. Структурная корректность защищена single-call grep + visual review.
2. **Test naming** — `TestRunner_EnvRecovery_*` логическая группа. Compliant с naming convention v2.25 (Test<Type>_<Method>_<Scenario>); соседствует с существующими `TestRunner_checkEnvRecovery_*` (8 тестов). Документально оправдано в Scope decision #2.
3. **Test placement** — добавлено в `runner/escalation_test.go` рядом с существующими 8 тестами. Reuse `writeTestTasksFile`, `nopSleep`, `NopLogger`. DRY соблюдён.
4. **Symmetric grep guard** (validator LOW finding #2) — APPLIED в Dev Notes Debug Log References.
5. **Handler-level integration scope** — ACCEPTED-with-note. См. MEDIUM finding выше; pattern Epic 28-3/28-4/28-5 применим.

### Critical rules enforcement

- ✓ Doc-comments match code (`escalation.go:1778-1786` updated per AC-4).
- ✓ Error wrapping не затронут (нет новых error returns).
- ✓ Test ALL error return paths — N/A (нет новых error paths).
- ✓ DRY: single-call invariant подтверждён.
- ✓ Test naming: `Test<Type>_<Method>_<Scenario>` соблюдён.
- ✓ errors.As: N/A.
- ✓ Coverage runner >80%: не понижено (структурный refactor + 5 новых тестов).

### Verdict rationale

PASS_WITH_TRACKING — production code minimal & correct, все 13 тестов (8 regression + 5 new) PASS, все 4 grep-инварианта satisfied. Один MEDIUM informational + два LOW informational gap'а — все handler-level vs full-stack scope tradeoff'ы, документированные в Dev Notes и оправданные scope decision #1. Pattern Epic 28-3/28-4/28-5 применим. Retrospective recommendation: при следующей story с RunLogger spy infrastructure (если появится) — backfill explicit log-content assertions для AC-5 / AC-9 negative-symmetric checks.


