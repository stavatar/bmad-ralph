# Epic 31 — Diagnostic Memory & Re-invocation

**Status:** drafted (v3.1 — фактический контекст + diagnostic heuristics + эскалация модели диагностики)
**Author:** Степан
**Date:** 2026-04-27
**Priority:** HIGH
**Triggered by:** Производственный сбой ralph на codeLearnPlatform `app.ts` task (2026-04-27 03:38:06).

---

## User Value

После закрытия эпика ралф **сам разбирается с архитектурными конфликтами** в задачах, не падая с ошибкой `execute attempts exhausted`:
- Диагностический советник (Haiku) **видит фактическую историю** предыдущих попыток восстановления (`LastDiagnosticVerdict`, `EscalationHistory`, `RecentCommits`) и сам решает что делать.
- На повторных исчерпаниях диагностика **снова срабатывает** (а не бесшумно падает).
- Промпт диагностики содержит **diagnostic heuristics** (вопросы для собственного анализа Haiku, таблица уровней корневой проблемы), а **не прескриптивные правила first-match-wins** — Haiku применяет judgement, не keyword-matching.
- Формат ответа требует поле `ANALYSIS:` перед `ACTION:` — заставляет модель **рассуждать о причинах** до выбора verdict'а.
- STUCK-ветка имеет ту же гарантию что EXHAUSTED — диагностика и сходимость через `MaxRecoveryAttempts`.
- Сходимость гарантирована **экономическим лимитом** (`MaxRecoveryAttempts=3`), не архитектурными правилами — Haiku свободна выбирать любой verdict (включая повторение) пока бюджет не исчерпан.

После Эпика 31 застрявшая задача `app.ts` на codeLearnPlatform разрешается автоматически после перезапуска (без ручных правок целевого проекта — per `feedback_no_manual_fixes`).

---

## PRD Coverage

| FR | Story | Severity | Что закрывает |
|---|---|---|---|
| FR1 | 31-1 | HIGH | Reset diagnostic flag + recovery counter + economic convergence guard |
| FR2 | 31-2 | HIGH | Rich factual context (escalation history + recent commits) + Diagnostic Heuristics + ANALYSIS field — без mandatory progression rules |
| FR3 | 31-3 | HIGH | STUCK path symmetric coverage (extract `runDiagnosticAndRoute` helper) |
| FR4 | 31-4 | MEDIUM | Эскалация модели диагностики при повторных попытках (Haiku → Sonnet → Opus) |

**Tech-spec source:** `docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md` (Final v3.1).

---

## Architecture Context

**Затрагиваемые модули:**
- `runner/runner.go:Execute` — Execute loop EXHAUSTED ветка (~lines 2190-2300), STUCK ветка (~lines 1800)
- `runner/escalation.go` — `TaskEscalation` struct, `handleExhausted`, `handleStuck`, `DiagnosticParams`, `RunDiagnostic`
- `runner/prompts/diagnostic.md` — промпт диагностики (полная переделка: Diagnostic Heuristics вместо Decision Rubric, ANALYSIS field, Anti-pattern section)
- `runner/git.go` — новый метод `Git.LogForTask(ctx, taskHash, n) ([]string, error)`
- `config/config.go` — новые поля: `MaxRecoveryAttempts int` (31-1), `DiagnosticModelEscalation []string` (31-4) + Default constants + Validate
- `config/defaults.yaml` — новые keys: `max_recovery_attempts: 3`, `diagnostic_model_escalation: [claude-sonnet-4-6, claude-opus-4-7]`

**Существующие инварианты (НЕ ломать):**
- AC-D5.1: «unlimited regens per epic per run» (epic-level) — наш scope task-level, не конфликтует
- Existing `escalationHalt` константа (`escalation.go:112`) с семантикой «halt run, call human, no skip» — **переиспользуем**, не создаём дубликат
- Story D.3 «Enum switch completeness across ALL callsites» — switch на `result.Action` в `handleExhausted`/`handleSpinning`/`handleFilterToZero` синхронны
- `WasRewritten` поле остаётся (для логов/тестов), но routing на нём убран в Story 31-3

**Принципиальное отличие v3.0 от v2.0:**
- НЕ добавляем «Mandatory progression rules» — это зажимало Haiku для новых неожиданных ситуаций
- НЕ переписываем Decision Rubric с keyword-triggers (`already present`, `duplicate` → `epic_regen`)
- ВМЕСТО этого: **расширяем фактический контекст** + **заменяем правила на эвристики** + **требуем ANALYSIS поле** в ответе

**Naming convention (v2.25):**
- Per-task fields: PascalCase (`RecoveryAttempts`, `LastDiagnosticVerdict`)
- Run-level config: PascalCase + `Max`/`Default` prefix (`MaxRecoveryAttempts`, `DefaultMaxRecoveryAttempts`)
- JSON keys: snake_case (`recovery_attempts`, `last_diagnostic_verdict`)

---

## Story Dependency Graph

```
Level 0 (foundation):
  31-1 (counter + reset)  ←── independent, прокидывает поля для 31-2/31-3/31-4

Level 1 (extensions, параллельно):
  31-2 (rich context + heuristics)  ←── depends on 31-1 (uses LastDiagnosticVerdict + RecoveryAttempts)
  31-3 (STUCK symmetric)            ←── depends on 31-1 (uses RecoveryAttempts)
  31-4 (model escalation)           ←── depends on 31-1 (uses RecoveryAttempts для выбора tier)

Level 2 (integration, если 31-2 и 31-4 идут вместе):
  31-2 + 31-4 — добавляют условную секцию `## Diagnostic Tier` в промпт когда escalated
```

Stories 31-2, 31-3 и 31-4 могут реализовываться параллельно после 31-1 merge. Если 31-2 и 31-4 в одном спринте — последний merger добавляет условную секцию `## Diagnostic Tier` в `prompts/diagnostic.md`.

**Параллельность с другими эпиками:** Эпик 31 не пересекается с Эпиками 28-30 по ключевым файлам, может идти после их merge'а.

---

## Stories

### Story 31-1: Reset diagnostic flag + recovery counter convergence

**Status:** drafted
**Severity:** HIGH
**Estimate:** ~1.5 часа
**Dependencies:** —

#### User Story

As a Ralph user encountering a task that exhausted retries (10/10 attempts),
I want the diagnostic-driven recovery loop to track total recovery attempts and reset the diagnostic flag after each non-trivial recovery action,
So that a second exhaustion triggers a fresh diagnostic call (with factual memory via Story 31-2), and convergence is guaranteed via `MaxRecoveryAttempts` economic bound.

#### Acceptance Criteria

**AC-1:** Новые поля в `TaskEscalation` struct (`runner/escalation.go`):
```go
RecoveryAttempts        int    `json:"recovery_attempts"`
LastDiagnosticVerdict   string `json:"last_diagnostic_verdict"`
LastDiagnosticReason    string `json:"last_diagnostic_reason"`
```

**AC-2:** Новый config `MaxRecoveryAttempts int` в `config.Config` с `DefaultMaxRecoveryAttempts = 3`. Validate range `[1, 10]`.

**AC-3:** `config/defaults.yaml` содержит новый key `max_recovery_attempts: 3`.

**AC-4:** `LoadEscalationState` корректно восстанавливает новые поля. Старый state.json без новых полей → zero-value defaults (`RecoveryAttempts=0`, `LastDiagnosticVerdict=""`, `LastDiagnosticReason=""`).

**AC-5:** Execute loop EXHAUSTED ветка (`runner.go:~2208`) при `escalationRewrite`:
```go
case escalationRewrite:
    executeAttempts = 0
    consecutiveNoCommit = 0
    prevFindingsHash = ""
    hallucCount = 0
    taskEsc.DiagnosticDone = false        // 31-1: следующее исчерпание вызовет диагностику
    taskEsc.RecoveryAttempts++
    taskEsc.LastDiagnosticVerdict = "rewrite"
    taskEsc.LastDiagnosticReason  = result.Reason
    r.persistEscalation(TaskHash(taskText), &taskEsc)
    continue
```

**AC-6:** Execute loop симметрично после `escalationEpicRegen` — `LastDiagnosticVerdict="epic_regen"`.

**AC-7:** Execute loop симметрично после `escalationDecompose` — `LastDiagnosticVerdict="decompose"` (родительская задача получает counter increment перед split на subtasks).

**AC-8:** Execute loop **НЕ сбрасывает** флаг после `escalationRetry` / `escalationContinue` — контекст не изменился.

**AC-9:** `handleExhausted` (`escalation.go:552`) economic guard в самом начале функции:
```go
if taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
    log.Warn("[escalation] max recovery attempts reached, halting for human review",
        "attempts", fmt.Sprintf("%d", taskEsc.RecoveryAttempts),
        "last_verdict", taskEsc.LastDiagnosticVerdict)
    return escalationHalt, nil  // переиспользуем existing escalationHalt
}
```

**Принципиальное замечание:** этот guard — **бюджетный лимит**, не правило выбора verdict'а. Haiku свободна выбрать **любой** verdict (включая повторение `rewrite` если она обоснованно считает что нужен ещё один rewrite на другой части проблемы), пока бюджет не исчерпан.

**AC-10:** `TestExecute_DiagnosticDoneReset_AfterRewrite` — после `escalationRewrite`: `taskEsc.DiagnosticDone == false`, `RecoveryAttempts == 1`, `LastDiagnosticVerdict == "rewrite"`.

**AC-11:** `TestExecute_DiagnosticDoneReset_AfterEpicRegen` — аналогично с `"epic_regen"`.

**AC-12:** `TestExecute_DiagnosticDoneReset_AfterDecompose` — аналогично с `"decompose"`.

**AC-13:** `TestExecute_DiagnosticDoneNotReset_AfterRetry` — после `escalationRetry`: `DiagnosticDone == true`, `RecoveryAttempts == 0`.

**AC-14:** `TestHandleExhausted_MaxRecoveryAttemptsReached_ReturnsHalt` — при `RecoveryAttempts >= 3`, `RunDiagnostic` НЕ вызывается, return `escalationHalt`.

**AC-15:** `TestConfig_Defaults_MaxRecoveryAttempts` — default 3.

**AC-16:** `TestConfig_Validate_MaxRecoveryAttemptsLimits` — табличный (-1 invalid, 0 invalid, 1 valid, 3 valid, 10 valid, 11 invalid).

**AC-17:** `TestLoadEscalationState_OldFormat_ZeroValueDefaults` — старый state.json без новых полей → корректный load с zero-value.

**AC-18:** `go build ./...`, `go vet ./...`, `go test ./... -count=1` — все пакеты PASS.

#### Tasks / Subtasks

- [ ] **T1:** Прочитать существующий `TaskEscalation` struct + `LoadEscalationState`/`persistEscalation` для понимания JSON-encoding pattern.
- [ ] **T2:** Добавить 3 новых поля в `TaskEscalation`.
- [ ] **T3:** Добавить `MaxRecoveryAttempts` в `config.Config` + `DefaultMaxRecoveryAttempts` + Validate.
- [ ] **T4:** `defaults.yaml` — новый key.
- [ ] **T5:** Execute loop — изменить switch для `escalationRewrite`/`escalationEpicRegen`/`escalationDecompose` (3 case'а с counter increment + reset DiagnosticDone + persistEscalation).
- [ ] **T6:** `handleExhausted` — economic guard в начале функции.
- [ ] **T7:** Тесты AC-10..AC-17 (~8 unit тестов).
- [ ] **T8:** `go build/vet/test` зелёные.

#### Dev Notes

**Production code change:** ~30-50 строк (config + struct field + Execute switch + handleExhausted guard).
**Tests:** ~150-200 строк (8 unit тестов).

**Связь с AC-D5.1 (existing invariant):** `RecoveryAttempts` — task-level счётчик (per `TaskEscalation`). Не конфликтует с epic-level «unlimited regens» из D.5.1 — на каждой decompose'нутой подзадаче счётчик начинается с нуля (новый task hash, fresh state).

**Реиспользование `escalationHalt`:** существующая константа (`escalation.go:112`) с handleHalt routing в `runner.go:1005` — НЕ создаём новую константу, переиспользуем семантику «halt run, call human».

**Economic guard, не архитектурное правило:** guard в начале `handleExhausted` ограничивает **общее число recovery actions**, но не предписывает Haiku какой verdict выбрать. Это критическая часть философии v3.0 — конвергенция через бюджет, гибкость через свободу диагностики.

---

### Story 31-2: Rich factual context + Diagnostic Heuristics (NO prescriptive rules)

**Status:** drafted
**Severity:** HIGH
**Estimate:** ~2 часа
**Dependencies:** Story 31-1 (uses `LastDiagnosticVerdict`/`LastDiagnosticReason`/`RecoveryAttempts` fields)

#### User Story

As a Ralph user where the first diagnostic verdict (e.g. `rewrite`) didn't fully resolve the architectural conflict,
I want the second diagnostic call to receive **rich factual context** about prior attempts (last verdict, escalation history, recent commits) without prescriptive «mandatory progression» rules,
And I want the prompt to provide **diagnostic heuristics** (analytical questions + level table) instead of first-match-wins keyword-triggered rules,
And I want the response format to require an `ANALYSIS:` field forcing causal reasoning before `ACTION:`,
So that Haiku **applies its own judgement** to choose the right verdict (potentially repeating one if there's progress, switching levels if nothing changed) — without being zipped up by rigid rules for unforeseen architectural problems.

#### Acceptance Criteria

**AC-1:** `DiagnosticParams` расширен 5 новыми полями (фактический контекст, не прескрипции):
```go
LastDiagnosticVerdict   string             // "rewrite" | "epic_regen" | "decompose" | ""
LastDiagnosticReason    string             // обоснование предыдущего verdict
RecoveryAttempts        int                // total recovery actions on this task
EscalationHistory       []EscalationStep   // последние 5 events
RecentCommits           []string           // последние 3-5 commits с тегом [task:hash]
```

**AC-2:** `TemplateData` имеет `HasPreviousVerdict bool`, `HasEscalationHistory bool`, `HasRecentCommits bool`.

**AC-3:** Новые placeholder'ы `__LAST_VERDICT__`, `__LAST_REASON__`, `__RECOVERY_ATTEMPTS__`, `__ESCALATION_HISTORY__`, `__RECENT_COMMITS__` в template-replacement map.

**AC-4:** Новый Git API `Git.LogForTask(ctx, taskHash string, n int) ([]string, error)` — возвращает commit messages с tag `[task:hash]`, max N штук. Mock в `testutil`.

**AC-5:** `handleExhausted` populate'ит params расширенными полями:
```go
recentCommits, _ := r.Git.LogForTask(ctx, TaskHash(taskEsc.CurrentTaskText), 5)

params := DiagnosticParams{
    ...existing fields...
    LastDiagnosticVerdict: taskEsc.LastDiagnosticVerdict,
    LastDiagnosticReason:  taskEsc.LastDiagnosticReason,
    RecoveryAttempts:      taskEsc.RecoveryAttempts,
    EscalationHistory:     taskEsc.EscalationHistory[lastN:],
    RecentCommits:         recentCommits,
}
```

**AC-6 (anti-pattern guard):** `prompts/diagnostic.md` **НЕ содержит** строки `Mandatory progression rules` (substring count = 0). Это ключевая anti-rigidity проверка.

**AC-7 (anti-pattern guard):** `prompts/diagnostic.md` **НЕ содержит** ни одного из substring'ов: `first-match-wins`, `in order of priority`, `highest priority` (substring count = 0). Decision Rubric с приоритезированными правилами должен быть удалён полностью.

**AC-8:** `prompts/diagnostic.md` содержит секцию `## Diagnostic Heuristics` с **четырьмя** пронумерованными группами вопросов (substring count «**1.**», «**2.**», «**3.**», «**4.**» в Heuristics секции ≥ 4):
- 1. Что именно НЕ работает? (причинно-следственный анализ)
- 2. На каком уровне находится корневая проблема? (таблица уровней)
- 3. Что мы УЖЕ пробовали? (использование Previous Recovery section)
- 4. Изменилось ли что-то с прошлой попытки? (сравнение verify_output / dirty_files / commits)

**AC-9:** `prompts/diagnostic.md` содержит таблицу уровней корневой проблемы с **6 строками**: `Реализация в коде`, `Описание задачи`, `План эпика`, `Размер задачи`, `Зависимость`, `Хаос ревью` — каждая строка содержит признаки и подходящий action. Таблица помечена как **карта диагностических уровней**, не правила first-match-wins.

**AC-10:** `prompts/diagnostic.md` содержит секцию `## Anti-pattern` с **явным предупреждением** против keyword-matching (substring `keyword-matching` или `НЕ используй` присутствует) и пример причинного анализа.

**AC-11:** Формат ответа изменён: добавлено поле `ANALYSIS:` перед `ACTION:`:
```
ANALYSIS: <2-3 sentence analysis of root cause and which level the problem is at>
ACTION: continue|rewrite|prerequisite|decompose|epic_regen|smoke_test
REASON: <one-line concise reasoning for the chosen action>
```

**AC-12:** Парсер `RunDiagnostic` корректно разбирает 3-строчный формат (ANALYSIS, ACTION, REASON). Если `ANALYSIS:` line отсутствует (старый формат) — backward compat: парсер не падает, поле `Analysis` пустое, ACTION/REASON parse'ятся как раньше.

**AC-13:** `prompts/diagnostic.md` содержит условную секцию `## Previous Recovery Attempt` (рендерится при `HasPreviousVerdict=true`) с **фактическими** данными (Last verdict, Last reason, Recovery attempts so far) и **явным указанием что это факт, не предписание**: «Это факт, не предписание. Используй эту информацию в твоём анализе» + «Возможно нужен тот же verdict ещё раз если он адресовал часть проблемы. Решение — за тобой».

**AC-14:** `prompts/diagnostic.md` содержит условные секции `## Escalation History` и `## Recent Commits for This Task` (рендерятся при соответствующих `Has*` флагах).

**AC-15:** `TestRunDiagnostic_FirstCall_NoHistory_NoSection` — `params.LastDiagnosticVerdict==""` → секции «Previous Recovery Attempt» / «Escalation History» / «Recent Commits» отсутствуют в rendered prompt.

**AC-16:** `TestRunDiagnostic_SecondCall_HasPreviousVerdict_PromptHasFactualHistory` — `params.LastDiagnosticVerdict="rewrite"` → секция присутствует с фактическими substitutions, **И** проверяется что в prompt'е НЕТ прескрипций «choose X next» / «must choose» / «mandatory».

**AC-17:** `TestPrompt_Diagnostic_NoMandatoryProgression` — substring count `Mandatory progression rules` в template = 0.

**AC-18:** `TestPrompt_Diagnostic_NoFirstMatchWins` — substring count `first-match-wins` + `in order of priority` + `highest priority` = 0.

**AC-19:** `TestPrompt_Diagnostic_HasHeuristicQuestions` — substring count `Diagnostic Heuristics` = 1, и количество пронумерованных вопросов («**1.**», «**2.**», «**3.**», «**4.**») в этой секции ≥ 4.

**AC-20:** `TestPrompt_Diagnostic_HasLevelTable` — substring'и `Реализация в коде`, `Описание задачи`, `План эпика`, `Размер задачи`, `Зависимость`, `Хаос ревью` присутствуют (count ≥ 6).

**AC-21:** `TestPrompt_Diagnostic_HasAntiPatternSection` — substring `Anti-pattern` присутствует, substring `keyword-matching` или `НЕ используй` присутствует.

**AC-22:** `TestRunDiagnostic_AnalysisFieldParsed` — ответ Haiku вида `ANALYSIS: ...\nACTION: rewrite\nREASON: ...` корректно парсится (Analysis, Action, Reason все заполнены).

**AC-23:** `TestRunDiagnostic_OldFormat_BackwardCompat` — ответ без `ANALYSIS:` (старый формат `ACTION: ...\nREASON: ...`) парсится корректно (Analysis пустое, Action/Reason заполнены).

**AC-24:** `TestGitClient_LogForTask_ReturnsTaggedCommits` — реальный git тест с фикстурой, 3 commits с тегом `[task:abc123]` → возвращает 3 messages.

**AC-25:** `go build ./...`, `go vet ./...`, `go test ./... -count=1` — все пакеты PASS.

#### Tasks / Subtasks

- [ ] **T1:** Прочитать существующий `prompts/diagnostic.md` (~71 строка) для понимания текущего формата.
- [ ] **T2:** Расширить `DiagnosticParams` 5 новыми полями.
- [ ] **T3:** Расширить `TemplateData` тремя `Has*` bool полями.
- [ ] **T4:** Добавить новые placeholder'ы в template-replacement map в `RunDiagnostic`.
- [ ] **T5:** Реализовать `Git.LogForTask` (используя `git log --grep='[task:HASH]' -n N --format=%s`).
- [ ] **T6:** Mock `Git.LogForTask` в `testutil`.
- [ ] **T7:** **Удалить полностью** существующий Decision Rubric (numbered first-match-wins rules).
- [ ] **T8:** Написать новую секцию `## Diagnostic Heuristics` (4 пронумерованных вопроса + таблица уровней).
- [ ] **T9:** Написать секцию `## Anti-pattern` с примером причинного анализа.
- [ ] **T10:** Изменить `## Output Format` — добавить `ANALYSIS:` line + объяснение «write before choosing ACTION».
- [ ] **T11:** Добавить условные секции `## Previous Recovery Attempt`, `## Escalation History`, `## Recent Commits for This Task` (через `{{- if .HasX }}`).
- [ ] **T12:** Расширить парсер `RunDiagnostic` для разбора `ANALYSIS:` (с backward compat).
- [ ] **T13:** В `handleExhausted` — populate'ить params расширенными полями (после Story 31-1 fields доступны).
- [ ] **T14:** Тесты AC-15..AC-24 (~10 unit тестов + 1 git integration test).
- [ ] **T15:** `go build/vet/test` зелёные.

#### Dev Notes

**Production code change:** ~30-40 строк Go (DiagnosticParams + TemplateData + parser update + Git.LogForTask + handleExhausted populate). ~80-100 строк markdown в diagnostic.md (новые секции Heuristics + Anti-pattern + 3 conditional sections).
**Tests:** ~250-300 строк (10 unit тестов + git integration test).

**Принципиальная разница с v2.0:**
- v2.0 хотел **«Mandatory progression rules»** + новый rule 1 «ALREADY EXISTS» с keywords — **отвергнуто**: зажимает Haiku для новых неожиданных архитектурных проблем
- v3.0: расширяет **фактический контекст** (escalation history, recent commits) + заменяет правила на **аналитические вопросы** + требует **причинный анализ через ANALYSIS field**

**Production verdict trace** (incident 03:09:43): Haiku написала reason «AC is incomplete — task requires removal of duplicate addContentTypeParser from import.routes.ts:52». **Это уже корректная диагностика** — Haiku увидела дубликат, увидела что spec не упоминает удаление, увидела LEARNINGS:354. Проблема была не в её анализе, а в том что Decision Rubric с first-match-wins правилами форсировал её на правило 1 «AC incomplete» прежде чем дойти до правила 3 «conflict». В v3.0 промпте таблица уровней показывает Haiku что «функционал уже реализован в другом файле» = **уровень плана эпика** → `epic_regen` — без жёсткой первой строки first-match-wins.

**Свобода повторения verdict'а:** одно из ключевых требований — Haiku должна иметь право повторить тот же verdict если есть прогресс. Это явно прописано в секции «Previous Recovery Attempt»: «Возможно нужен тот же verdict ещё раз если он адресовал часть проблемы». Конвергенция гарантируется не запретом повторений, а economic guard'ом из 31-1.

**Anti-pattern note важен:** прямое предупреждение «НЕ используй keyword-matching» нужно потому что LLM имеют сильный bias на pattern-matching — без явной инструкции рассуждать о причинах, модель скатится к keyword triggers даже без жёстких правил в промпте.

---

### Story 31-3: STUCK path symmetric coverage

**Status:** drafted
**Severity:** HIGH
**Estimate:** ~2 часа
**Dependencies:** Story 31-1 (uses `RecoveryAttempts` для convergence guard); independent of Story 31-2

#### User Story

As a Ralph user where a task ends up stuck (no commit detected, not exhausted),
I want the STUCK recovery path to use the same diagnostic-with-context mechanism as EXHAUSTED (instead of hardcoded fast-paths),
So that STUCK recovery has the same convergence guarantee and benefits from rich factual context + diagnostic heuristics from Story 31-2.

#### Acceptance Criteria

**AC-1:** Новый приватный helper `(r *Runner) runDiagnosticAndRoute(ctx, taskEsc) (escalationAction, error)` в `runner/escalation.go`. Содержит логику gather context + RunDiagnostic + switch на 6 verdict'ов + escalationHalt fallback.

**AC-2:** Существующий `handleExhausted` (`escalation.go:552`) переписан для использования `runDiagnosticAndRoute` (DRY-фикс — извлечение общей логики из `handleExhausted` body).

**AC-3:** `handleStuck` (`escalation.go:475`) переписан:
```go
func (r *Runner) handleStuck(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    log := r.logger()

    // 31-3: economic guard (симметрично с handleExhausted из 31-1)
    if taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
        log.Warn("[escalation] max recovery attempts reached in STUCK path, halting", ...)
        return escalationHalt, nil
    }

    // 31-3: Step 1 (error injection) — только при первом срабатывании stuck'а.
    if taskEsc.ErrorInjectionRetries < 1 {
        // existing Step 1 logic: inject verify_command errors → escalationRetry
        ...
        return escalationRetry, nil
    }

    // 31-3: после первой error-injection попытки → диагностика (симметрично EXHAUSTED).
    return r.runDiagnosticAndRoute(ctx, taskEsc)
}
```

**AC-4:** M-2 fast path (`if taskEsc.WasRewritten { return r.handleEpicRegen(ctx, taskEsc) }`) **удалён** из `handleStuck` — routing теперь через диагностику с фактическим контекстом.

**AC-5:** Step 2 hardcoded escalation (`if taskEsc.ErrorInjectionRetries >= 2 { return r.handleRewrite(ctx, taskEsc) }`) **удалён** — routing через диагностику с памятью.

**AC-6:** Поле `WasRewritten` остаётся в `TaskEscalation` (для логирования / тестов / backward compat), **НЕ используется в routing'е**. Doc-comment на поле обновлён: «Story 31-3: больше не используется в routing — оставлен для информационных логов».

**AC-7:** `TestHandleStuck_AfterErrorInjection_CallsDiagnostic` — после `ErrorInjectionRetries >= 1`, диагностика вызывается через mock `RunDiagnosticFn`.

**AC-8:** `TestHandleStuck_NoMoreFastPathBypass` — задача с `WasRewritten=true` идёт через диагностику, **НЕ через `handleEpicRegen`** напрямую (поведение M-2 fast path удалено).

**AC-9:** `TestHandleStuck_MaxRecoveryReached_ReturnsHalt` — при `RecoveryAttempts >= 3`, helper НЕ вызывается, return `escalationHalt`.

**AC-10:** `TestRunDiagnosticAndRoute_AllSixVerdicts` — табличный тест для всех 6 verdict'ов (continue/rewrite/prerequisite/decompose/epic_regen/smoke_test) — корректное routing на handle*-функции.

**AC-11:** `TestRunDiagnosticAndRoute_ContinueLimitReached_ForcesDecompose` — при `DiagnosticContinueCount >= 1` + verdict `continue` → fallback to `handleDecompose` (М-1 invariant сохранён).

**AC-12:** `TestRunDiagnosticAndRoute_DiagnosticError_DefaultsDecompose` — RunDiagnostic returned error → default to `handleDecompose` (existing fallback из `handleExhausted` сохранён в helper).

**AC-13:** Regression — все существующие `TestHandleExhausted_*` тесты PASS (helper extraction не должно ломать existing behavior).

**AC-14:** Regression — все существующие `TestHandleStuck_*` тесты PASS (с адаптацией под новое поведение Step 1 + диагностика после).

**AC-15:** `go build ./...`, `go vet ./...`, `go test ./... -count=1` — все пакеты PASS.

#### Tasks / Subtasks

- [ ] **T1:** Прочитать существующий `handleExhausted` (552-611) для понимания всей логики которую нужно extract.
- [ ] **T2:** Прочитать `handleStuck` (475-510) для понимания существующих Step 1 / fast paths.
- [ ] **T3:** Прочитать `handleSpinning` и `handleFilterToZero` для consistency check switch'ей (Story D.3 «Enum switch completeness»).
- [ ] **T4:** Создать helper `runDiagnosticAndRoute` — extract логики из `handleExhausted` body.
- [ ] **T5:** Переписать `handleExhausted` — оставить convergence guard (из 31-1) + delegate в helper.
- [ ] **T6:** Переписать `handleStuck` — convergence guard + Step 1 (error injection) + delegate в helper.
- [ ] **T7:** Удалить M-2 fast path и Step 2 hardcoded escalation в `handleStuck`.
- [ ] **T8:** Обновить doc-comment на `WasRewritten` field.
- [ ] **T9:** Тесты AC-7..AC-12 (~6 unit тестов на новое поведение).
- [ ] **T10:** Verify regression — existing TestHandleExhausted_* + TestHandleStuck_* PASS (возможно несколько тестов потребуют адаптации под новое поведение Step 1).
- [ ] **T11:** `go build/vet/test` зелёные.

#### Dev Notes

**Production code change:** ~80-100 строк (helper extraction + handleStuck rewrite + WasRewritten doc-comment update).
**Tests:** ~150-200 строк (6 новых unit тестов + adaptation existing tests).

**DRY-фикс через extract helper:** существующая логика в `handleExhausted` (gather context + RunDiagnostic + switch verdict + halt fallback) — это ~60 строк, которые сейчас дублируются концептуально с тем что нужно в `handleStuck`. Extract в `runDiagnosticAndRoute` устраняет дублирование.

**Регрессионная защита:** существующие `TestHandleExhausted_*` тесты должны проходить без изменений (helper extraction = pure refactoring внутреннего behavior'а). Если любой тест упал — extract не симметричный с original'ом, нужна доработка.

**STUCK path forensic check:** в нашем codeLearnPlatform incident'е (2026-04-27 03:09) `[escalation] diagnostic action=rewrite` без префикса spinning/filter-to-zero ⇒ это была **EXHAUSTED ветка**, не STUCK. Story 31-3 не закрывает наш incident напрямую (он покрыт Stories 31-1 + 31-2), но обеспечивает архитектурную полноту и закрывает gap для других сценариев где задача стала stuck до исчерпания attempts.

---

### Story 31-4: Diagnostic Model Escalation (Haiku → Sonnet → Opus)

**Status:** drafted
**Severity:** MEDIUM
**Estimate:** ~1.5 часа
**Dependencies:** Story 31-1 (uses `RecoveryAttempts` для выбора tier модели); рекомендуется merge после 31-2 (для синергии с расширенным контекстом)

#### User Story

As a Ralph user where Haiku correctly receives rich factual context (Story 31-2) but its causal analysis still misses the root cause due to limited reasoning depth,
I want each subsequent diagnostic call (`RecoveryAttempts >= 1`) to escalate to a stronger model (Sonnet → Opus) along the recovery loop,
And I want the prompt to be aware of its escalation tier (so the stronger model can critically re-examine prior verdicts instead of anchoring),
So that complex architectural problems get progressively more intelligence applied to them — without paying Opus prices for the typical 1-shot resolution.

#### Acceptance Criteria

**AC-1:** Новое поле в `config.Config`:
```go
DiagnosticModelEscalation []string `yaml:"diagnostic_model_escalation"`
```

Default из `defaults.yaml`:
```yaml
diagnostic_model_escalation:
  - claude-sonnet-4-6   # 2-я попытка (RecoveryAttempts=1)
  - claude-opus-4-7     # 3-я попытка (RecoveryAttempts=2)
```

**AC-2:** Validate range: `len(DiagnosticModelEscalation) <= MaxRecoveryAttempts` (массив не длиннее бюджета). Каждая строка непустая. Пустой массив — валидно (escalation отключена → backward compat).

**AC-3:** Новый helper `(cfg *Config) DiagnosticModelForAttempt(attempt int) string` в `config/config.go`:
```go
func (cfg *Config) DiagnosticModelForAttempt(attempt int) string {
    idx := attempt - 1  // attempt=0 → base model, attempt=1 → escalation[0]
    if idx >= 0 && idx < len(cfg.DiagnosticModelEscalation) {
        return cfg.DiagnosticModelEscalation[idx]
    }
    return cfg.DiagnosticModel
}
```

**AC-4:** `RunDiagnostic` (или `runDiagnosticAndRoute` из 31-3) выбирает модель через `cfg.DiagnosticModelForAttempt(taskEsc.RecoveryAttempts)` и передаёт её в `session.Execute` через `--model` флаг.

**AC-5:** Логируется факт эскалации: при `RecoveryAttempts >= 1` лог содержит `[diagnostic] tier=escalated attempt=N model=<NAME>`.

**AC-6:** Новые поля в `DiagnosticParams` (для рендеринга `## Diagnostic Tier` секции в промпте):
```go
IsEscalatedTier  bool    // true если RecoveryAttempts >= 1
ModelName        string  // имя текущей модели (e.g. "claude-sonnet-4-6")
PreviousModel    string  // имя предыдущей модели (e.g. "claude-haiku-4-5")
```

**AC-7:** `prompts/diagnostic.md` содержит условную секцию (рендерится только при `IsEscalatedTier=true`):
```markdown
{{- if .IsEscalatedTier }}

## Diagnostic Tier

This is an **escalated diagnostic** ({{.ModelName}}) — previous diagnostic
on {{.PreviousModel}} chose `{{.LastVerdict}}` and that did not resolve the
issue.

Apply your stronger reasoning capabilities to **critically re-examine** the
prior analysis. Don't anchor on the previous verdict — verify whether the
diagnosis was correct or whether a different root-cause level needs to be
addressed.

The factual context (verify_output, escalation_history, recent_commits) is
the same data the prior model received. Your edge here is **deeper causal
reasoning**, not new information.
{{- end }}
```

**AC-8:** Backward compat — если `DiagnosticModelEscalation: []` (пустой массив), `DiagnosticModelForAttempt` возвращает `cfg.DiagnosticModel` для любого attempt'а; `IsEscalatedTier=false` всегда; секция `## Diagnostic Tier` не рендерится.

**AC-9:** `TestConfig_DiagnosticModelForAttempt_Table` — табличный тест:
- `attempt=0, escalation=[s, o]` → `DiagnosticModel` (base, e.g. "claude-haiku-4-5")
- `attempt=1, escalation=[s, o]` → `"claude-sonnet-4-6"`
- `attempt=2, escalation=[s, o]` → `"claude-opus-4-7"`
- `attempt=3, escalation=[s, o]` → `DiagnosticModel` (за пределами массива → fallback на base)
- `attempt=1, escalation=[]` → `DiagnosticModel` (пустой массив → fallback)
- `attempt=-1, escalation=[s, o]` → `DiagnosticModel` (защита от отрицательных)

**AC-10:** `TestConfig_Validate_DiagnosticModelEscalation` — табличный:
- empty array — valid
- 1 element — valid
- 3 elements (= MaxRecoveryAttempts) — valid
- 4 elements (> MaxRecoveryAttempts=3) — invalid
- empty string в array — invalid

**AC-11:** `TestRunDiagnostic_FirstAttempt_UsesBaseModel` — `taskEsc.RecoveryAttempts=0` → session.Execute получает `--model claude-haiku-4-5` (через `ReadInvocationArgs` mock check).

**AC-12:** `TestRunDiagnostic_SecondAttempt_UsesSonnet` — `taskEsc.RecoveryAttempts=1` → session.Execute получает `--model claude-sonnet-4-6`.

**AC-13:** `TestRunDiagnostic_ThirdAttempt_UsesOpus` — `taskEsc.RecoveryAttempts=2` → session.Execute получает `--model claude-opus-4-7`.

**AC-14:** `TestPrompt_Diagnostic_TierSection_FirstAttempt_Absent` — `IsEscalatedTier=false` → секция `## Diagnostic Tier` отсутствует в rendered prompt.

**AC-15:** `TestPrompt_Diagnostic_TierSection_EscalatedAttempt_Present` — `IsEscalatedTier=true`, `ModelName="claude-sonnet-4-6"`, `PreviousModel="claude-haiku-4-5"` → секция присутствует с правильными substitutions, содержит фразу `critically re-examine` и `Don't anchor`.

**AC-16:** `TestRunDiagnostic_EmptyEscalation_BackwardCompat` — `DiagnosticModelEscalation=[]`, `taskEsc.RecoveryAttempts=2` → используется `cfg.DiagnosticModel`, `IsEscalatedTier=false`.

**AC-17:** Логирование — `TestRunDiagnostic_EscalationLogged` — при `RecoveryAttempts >= 1` лог содержит `tier=escalated`.

**AC-18:** `go build ./...`, `go vet ./...`, `go test ./... -count=1` — все пакеты PASS.

#### Tasks / Subtasks

- [ ] **T1:** Добавить `DiagnosticModelEscalation []string` в `config.Config` + Validate.
- [ ] **T2:** `defaults.yaml` — новый key с `[claude-sonnet-4-6, claude-opus-4-7]`.
- [ ] **T3:** Реализовать `DiagnosticModelForAttempt` helper в `config/config.go`.
- [ ] **T4:** Расширить `DiagnosticParams` тремя полями (`IsEscalatedTier`, `ModelName`, `PreviousModel`).
- [ ] **T5:** В `RunDiagnostic` (или helper'е из 31-3) — populate'ить эти поля + передавать model в session.Execute через `--model`.
- [ ] **T6:** Добавить условную секцию `## Diagnostic Tier` в `prompts/diagnostic.md` (через `{{- if .IsEscalatedTier }}`).
- [ ] **T7:** Логирование факта эскалации.
- [ ] **T8:** Тесты AC-9..AC-17 (~9 unit тестов + 1 integration через mock session).
- [ ] **T9:** `go build/vet/test` зелёные.

#### Dev Notes

**Production code change:** ~30-40 строк Go (config field + helper + DiagnosticParams expansion + RunDiagnostic model selection). ~15 строк markdown в `diagnostic.md` (условная секция).
**Tests:** ~150-200 строк (9 unit тестов + integration).

**Стоимостный анализ recovery loop:**

| Attempt | Модель | Цена за вызов (orientation) | Накопленная цена |
|---|---|---|---|
| 0 (Haiku) | claude-haiku-4-5 | ~$0.005 | $0.005 |
| 1 (Sonnet) | claude-sonnet-4-6 | ~$0.05 | $0.055 |
| 2 (Opus) | claude-opus-4-7 | ~$0.50 | $0.555 |

Worst case за 3 попытки восстановления: ~$0.55 на задачу. Без эскалации (3× Haiku): $0.015. Дельта $0.54 на сложную задачу — приемлемо для autonomous run. Большинство задач разрешается с 1-й попытки → typical cost остаётся $0.005.

**Синергия с Story 31-2:** 31-2 даёт богатый фактический контекст (`EscalationHistory`, `RecentCommits`); 31-4 применяет к этому контексту прогрессивно более глубокое рассуждение. **Контекст одинаковый, рассуждение разное** — ключевая фраза в `## Diagnostic Tier` промпте: «Your edge here is deeper causal reasoning, not new information».

**Anti-anchoring instruction:** прямое указание «Don't anchor on the previous verdict» нужно потому что более мощные модели имеют тенденцию соглашаться с предыдущим рассуждением если оно выглядит разумно. Без явного приглашения пересмотреть, Sonnet/Opus могут просто подтвердить вердикт Haiku и потратить токены впустую.

**Расширяемость:** массив `DiagnosticModelEscalation` позволяет конфигурировать любую эскалационную цепочку (включая «всегда Opus» = `[claude-opus-4-7, claude-opus-4-7]` или «никакой эскалации» = `[]`). Backward compat через пустой массив.

**Интеграция с 31-2 промптом:** `## Diagnostic Tier` секция размещается **перед** `## Diagnostic Heuristics` в промпте — задаёт контекст mindset'а до того как модель приступит к heuristic-анализу. Если 31-2 и 31-4 идут параллельно — последний merger ответственен за корректную композицию секций (порядок: Tier → Previous Recovery → Escalation History → Recent Commits → Diagnostic Heuristics → Anti-pattern → Output Format).

---

## Order of Implementation

**Phase 1 (Level 0):** Story 31-1 — independent foundation, ~1.5h

**Phase 2 (Level 1, параллельно):**
- Story 31-2 (rich context + heuristics) — ~2h
- Story 31-3 (STUCK symmetric) — ~2h
- Story 31-4 (model escalation) — ~1.5h

**Total estimate:** ~7 часов работы команды.

**Рекомендация по порядку merge:** 31-1 → 31-2 → 31-3 → 31-4 (последняя merger 31-4 синхронизирует свою секцию `## Diagnostic Tier` с расширенным промптом из 31-2). Если параллельно — 31-4 разработчику нужно будет сделать rebase на 31-2 для финальной композиции промпта.

---

## Acceptance: Closing Bug Report Items

Эпик 31 закрывает архитектурные недостатки выявленные **через production incident** на codeLearnPlatform 2026-04-27. Это не bug из bug-report 2026-04-21, а **новый класс bug'ов** обнаруженный в production:

| Issue | Closed by |
|---|---|
| Одноразовая диагностика (`DiagnosticDone` flag never reset) | ✅ Story 31-1 |
| Диагностика без фактического контекста о предыдущих попытках | ✅ Story 31-2 |
| Decision Rubric с прескриптивными first-match-wins правилами зажимает анализ Haiku | ✅ Story 31-2 (заменён на Diagnostic Heuristics) |
| Отсутствие требования причинного анализа в формате ответа | ✅ Story 31-2 (ANALYSIS field) |
| STUCK path не имеет диагностики и сходимости | ✅ Story 31-3 |
| Convergence guarantee для recovery loop | ✅ Story 31-1 (MaxRecoveryAttempts=3 economic bound) |
| Haiku не справляется с глубоким архитектурным анализом даже при богатом контексте | ✅ Story 31-4 (эскалация Sonnet → Opus при повторных попытках) |

После merge всех 3 stories → перезапуск ralph на codeLearnPlatform → застрявшая задача `app.ts` разрешается автоматически (Haiku через causal analysis над расширенным контекстом + таблицу уровней корневой проблемы определит что функционал уже реализован в `import.routes.ts` → plan-level issue → `epic_regen`).

---

## Final Resolution

После закрытия Эпика 31 ралф'у достаточно следующего пути для разрешения архитектурного конфликта:

1. **Первое исчерпание** (10 attempts) → диагностика **на Haiku с богатым фактическим контекстом** (verify_output, learnings, file_tree, escalation_history, recent_commits) → Haiku применяет diagnostic heuristics: `ANALYSIS:` идентифицирует уровень корневой проблемы (план эпика — функционал уже реализован в другом файле) → `ACTION: epic_regen`
2. `handleEpicRegen` перегенерирует план эпика с учётом существующего `import.routes.ts:20` → новые задачи без дублирования
3. Если конфликт повторится — второе исчерпание → диагностика **на Sonnet** (Story 31-4 эскалация) **с фактической памятью** видит previous=`epic_regen`, RecoveryAttempts=1, EscalationHistory, новые RecentCommits + промпт явно просит **критически пересмотреть** прежний вердикт → Sonnet **сама** решает: повторить `epic_regen` если есть прогресс, переключиться на `decompose` если ничего не изменилось, или повторить `rewrite` если изменилось но плохо
4. Если третья попытка нужна — диагностика **на Opus** с тем же контекстом + ещё одной escalation_step в истории → максимально глубокое рассуждение
5. Если за 3 попытки не разрешилось → `MaxRecoveryAttempts=3` triggers `escalationHalt` → emergency gate → human review с конкретным контекстом

**Wall time worst case:** ~80 минут per задача (Opus медленнее, но recovery-частота низкая). Acceptable для autonomous run.

**Cost worst case:** ~$0.55 per задача за 3 диагностики (Haiku $0.005 + Sonnet $0.05 + Opus $0.5). Typical case (1 попытка): $0.005.

**No mandatory rules**, **no keyword matching**, **no rigid progression** — модель (Haiku/Sonnet/Opus) принимает решения через causal analysis над фактами в рамках economic budget. Прогрессивная эскалация интеллекта применяется к **тому же** фактическому контексту.

**No manual fixes** в codeLearnPlatform — соответствует `feedback_no_manual_fixes` memory rule.
