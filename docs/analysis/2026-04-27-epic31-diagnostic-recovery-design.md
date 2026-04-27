# Эпик 31 — Diagnostic Memory & Re-invocation Design

**Status:** Final v3.4 (финальная итерация — закрыты 3 MEDIUM + 3 LOW translation gaps из третьего ревью)
**Author:** Степан + Claude (team-lead)
**Date:** 2026-04-27
**Prior versions:**
- v1.0 + critical review (3 CRITICAL + 5 HIGH closed via JSONL forensics)
- v2.0 (single counter, prompt rule reorder, mandatory progression rules) — **отвергнута пользователем как слишком жёсткая**
- v3.0 — переход от прескриптивных правил к фактическому контексту + diagnostic heuristics
- v3.1 — добавлена прогрессивная эскалация модели диагностики (Haiku → Sonnet → Opus) на повторных попытках
- v3.2 — устранены 4 CRITICAL findings из ревью: убран несуществующий `escalationDecompose`, counter-инкремент расширен на 4 callsite через helper `applyRecoveryReset`, добавлен `stepName` параметр в `runDiagnosticAndRoute` для telemetry symmetry, добавлена migration для in-flight runs в `LoadEscalationState`
- v3.3 — устранены 3 NEW findings из re-review v3.2: helper signature расширена `taskText` параметром (поле `CurrentTaskText` имеет `json:"-"` и теряется при crash-recovery); `EscalationStep.Verdict` несуществующее поле заменено на `Action: "diagnostic", Result: <verdict>`; migration condition заменена с `RecoveryAttempts==0 && DiagnosticDone` на надёжный `StateVersion==0` sentinel (избегает false-positive после legitimate retry/continue verdict'а); placeholder syntax унифицирован между Stories 31-2 и 31-4 (existing diagnostic.md использует hybrid: `{{- if .HasX }}` для conditionals + `__PLACEHOLDER__` для content)
- v3.4 — финальная итерация после третьего ревью: закрыты 3 MEDIUM + 3 LOW translation gaps. Sentinel `<unknown>` явно ставится в `runDiagnosticAndRoute` helper до `RunDiagnostic` (симметрия EXHAUSTED+STUCK путей); FILTER_TO_ZERO regression-AC добавлена; T-task на модификацию existing `persistEscalation` явно прописан; placeholder `__LAST_DIAGNOSTIC_VERDICT__` слит в `__LAST_VERDICT__` (DRY, переиспользование Story 31-2 placeholder'а); Story 31-2 T13 ownership clarification (где populate params в зависимости от merge order)

---

## Принципиальное изменение философии (v3.0)

**Что было плохо в v2.0:**
- «Mandatory progression rules (HIGHEST PRIORITY)» жёстко форсировали последовательность `rewrite → epic_regen → decompose → smoke_test`
- Новое rule 1 «ALREADY EXISTS» с фиксированными keywords (`already present`, `already registered`, `duplicate`, `redefinition`) — узко затачивает под конкретный incident
- First-match-wins нумерованная иерархия правил режет способность Haiku взвешивать факторы

**Что не так с этим подходом:**
- Зажимает Haiku для **новых** архитектурных проблем которые мы не предвидели — другие keywords, другие конфликты
- Не позволяет повторить тот же verdict если он реально починил часть проблемы (HIGH #3 из ревью v1.0)
- Прескриптивные правила = pattern-matching на keywords, не **причинно-следственный анализ**

**Цель v3.0:**

**Диагностика-как-аналитик.** Дать Haiku **максимум фактического контекста** и **пространство для собственного рассуждения**, не предписывая выводы. Конвергенция гарантируется **экономическим лимитом** (`MaxRecoveryAttempts=3`), не архитектурными правилами.

**Принцип:**

> Мы НЕ прописываем какой verdict выбрать для какого сигнала. Диагностика должна анализировать причины из фактов, а не сопоставлять keywords с правилами.

---

## Контекст триггера

Запуск ралфа на `codeLearnPlatform` 2026-04-27 (Эпики 28+29+30 fixes). Волны 1-2 прошли штатно, 6 задач закрыто. На задаче `app.ts rewrite` ралф застрял из-за архитектурного конфликта (`FST_ERR_CTP_ALREADY_PRESENT` — pre-existing `import.routes.ts:20`). Поведение:

1. Исчерпание попыток → диагностика → вердикт `rewrite`
2. `handleRewrite` сгенерировал новый текст задачи
3. Счётчик сброшен → новый цикл → снова исчерпание
4. На втором исчерпании **диагностика не запустилась** → run завершился `status=error`

## Forensic анализ JSONL диагностической сессии (`88106e0e@03:09`)

**Полный verdict от Haiku:**

```
ACTION: rewrite
REASON: AC is incomplete — task requires removal of duplicate
        `addContentTypeParser('multipart/form-data')` from import.routes.ts:52,
        but this is not listed as a deliverable or even mentioned in the spec,
        making the task structurally unsatisfiable as written per LEARNINGS.md:354.
```

**Что Haiku УЖЕ ПРАВИЛЬНО АНАЛИЗИРОВАЛА:**
- Дубликат регистрации в `import.routes.ts:52`
- Спецификация не упоминает удаление дубликата
- Задача «structurally unsatisfiable as written»

**Почему всё-таки выбрала `rewrite` вместо `epic_regen`:**

В `prompts/diagnostic.md` правила в Decision Rubric идут в порядке приоритета (first-match-wins):
1. AC is incomplete → `rewrite`
2. Task covers 2+ artifacts → `decompose`
3. Conflict with other tasks in epic → `epic_regen`

Haiku сработала по правилу 1 (первое подошедшее), не дойдя до правила 3.

**Главный вывод:** Haiku **корректно диагностировала** проблему, но жёсткие правила в промпте не дали ей применить полный анализ для выбора verdict'а. **Решение:** убрать жёсткие правила, дать пространство для рассуждения.

---

## Найденные архитектурные недостатки

### Недостаток №1 — одноразовая диагностика (`runner.go:2198`)

```go
if hasDirtyFiles && !taskEsc.DiagnosticDone {
    exhaustAction, escErr := r.handleExhausted(ctx, &taskEsc)
    ...
    taskEsc.DiagnosticDone = true  // ← устанавливается один раз навсегда
}
```

`DiagnosticDone` устанавливается в `true` после первой диагностики и **никогда не сбрасывается**. На втором исчерпании условие ложно → диагностика не вызывается → run падает с ошибкой.

### Недостаток №2 — диагностика без контекста о предыдущих попытках

```go
type DiagnosticParams struct {
    TaskText, VerifyOutput, Learnings, FileTree, DirtyFiles, RecentFindings string
}
```

Нет полей про предыдущие вердикты, attempts, escalation history. Haiku работает «свежим взглядом» каждый раз без знания что уже пробовалось.

### Недостаток №3 — Decision Rubric pre-определяет выводы вместо guidance

Текущие правила прескриптивны (`if X → choose Y`), а не аналитичны. Это ловушка для нестандартных архитектурных проблем.

### Недостаток №4 — STUCK path игнорирует диагностику (`escalation.go:475`)

`handleStuck` через M-2 fast-path после первого `rewrite` уходит сразу в `handleEpicRegen` без диагностики. Если задача ушла через STUCK — наша memory не помогает.

---

## Дизайн фикса (Final v3.0)

### Принцип

**Маршрутизатор-диагностика должна:**
1. Срабатывать на **каждом** исчерпании попыток (не только первом)
2. Получать **богатый фактический контекст** о всех предыдущих попытках восстановления — без прескриптивных правил
3. Иметь **diagnostic heuristics** в промпте (вопросы для анализа, не правила first-match-wins) — Haiku применяет judgement
4. **Симметрично работать в STUCK ветке** — не только EXHAUSTED
5. Обосновывать свой выбор через формат `ANALYSIS → ACTION → REASON` для повышения качества рассуждений

---

### Story 31-1 — Reset diagnostic flag + recovery counter convergence

**Файл:** `runner/runner.go` (Execute loop), `runner/escalation.go` (TaskEscalation struct)

**Изменения в `TaskEscalation`:**

```go
type TaskEscalation struct {
    // ... existing fields ...

    // Story 31-1: фактическая история recovery actions
    RecoveryAttempts        int    `json:"recovery_attempts"`        // total recovery actions per task
    LastDiagnosticVerdict   string `json:"last_diagnostic_verdict"`  // последний выбранный verdict (for memory context)
    LastDiagnosticReason    string `json:"last_diagnostic_reason"`   // обоснование последнего verdict
}
```

**Изменения в Execute loop (EXHAUSTED ветка):**

```go
case escalationRewrite:
    executeAttempts = 0
    consecutiveNoCommit = 0
    prevFindingsHash = ""
    hallucCount = 0
    taskEsc.DiagnosticDone = false        // следующее исчерпание снова вызовет диагностику
    taskEsc.RecoveryAttempts++
    taskEsc.LastDiagnosticVerdict = "rewrite"
    taskEsc.LastDiagnosticReason  = result.Reason
    r.persistEscalation(TaskHash(taskText), &taskEsc)
    continue

case escalationEpicRegen:
    // аналогично с LastDiagnosticVerdict = "epic_regen"

case escalationDecompose:
    // аналогично с LastDiagnosticVerdict = "decompose"
```

**`escalationRetry` и `escalationContinue` НЕ сбрасывают флаг** — контекст не изменился.

**Convergence guarantee — economic bound, не архитектурное правило:**

```go
// config.go
const DefaultMaxRecoveryAttempts = 3
type Config struct {
    ...
    MaxRecoveryAttempts int `yaml:"max_recovery_attempts"` // default 3
}
```

В `handleExhausted` (`escalation.go:552`) — guard в начале:

```go
func (r *Runner) handleExhausted(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    log := r.logger()

    // 31-1: economic guard — после 3 любых попыток восстановления halt'имся.
    // НЕ архитектурное правило выбора verdict'а; Haiku свободна выбирать любой
    // verdict (включая повторение) до достижения этого лимита.
    if taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
        log.Warn("[escalation] max recovery attempts reached, halting for human review",
            "attempts", fmt.Sprintf("%d", taskEsc.RecoveryAttempts),
            "last_verdict", taskEsc.LastDiagnosticVerdict)
        return escalationHalt, nil  // переиспользуем existing escalationHalt
    }

    // ... continue with diagnostic call ...
}
```

**Принципиальное замечание:** этот guard — **бюджетный лимит**, не правило выбора verdict'а. Haiku может выбрать **любой** verdict (включая `rewrite` повторно если она обоснованно считает что нужен ещё один rewrite на другой части проблемы), пока бюджет не исчерпан.

#### Acceptance criteria (Story 31-1):

- AC-1: новые поля `RecoveryAttempts int`, `LastDiagnosticVerdict string`, `LastDiagnosticReason string` в `TaskEscalation`
- AC-2: новый config `MaxRecoveryAttempts int` (default 3) + Validate range `[1, 10]`
- AC-3: `defaults.yaml` содержит `max_recovery_attempts: 3`
- AC-4: `LoadEscalationState` корректно восстанавливает новые поля; старый state.json → zero-value
- AC-5: Execute loop при `escalationRewrite` — reset DiagnosticDone, RecoveryAttempts++, LastDiagnosticVerdict="rewrite", persistEscalation
- AC-6: симметрично для `escalationEpicRegen` (LastDiagnosticVerdict="epic_regen")
- AC-7: симметрично для `escalationDecompose` (LastDiagnosticVerdict="decompose")
- AC-8: НЕ сбрасывает флаг для `escalationRetry`/`escalationContinue`
- AC-9: `handleExhausted` economic guard — `RecoveryAttempts >= MaxRecoveryAttempts` → `escalationHalt`
- AC-10: `TestExecute_DiagnosticDoneReset_AfterRewrite` — корректное состояние после rewrite
- AC-11: `TestExecute_DiagnosticDoneReset_AfterEpicRegen`
- AC-12: `TestExecute_DiagnosticDoneReset_AfterDecompose`
- AC-13: `TestExecute_DiagnosticDoneNotReset_AfterRetry`
- AC-14: `TestHandleExhausted_MaxRecoveryAttemptsReached_ReturnsHalt`
- AC-15: `TestConfig_Defaults_MaxRecoveryAttempts`
- AC-16: `TestConfig_Validate_MaxRecoveryAttemptsLimits`
- AC-17: `TestLoadEscalationState_OldFormat_ZeroValueDefaults`
- AC-18: build/vet/test green

---

### Story 31-2 — Rich factual context + diagnostic heuristics (NO prescriptive rules)

**Файл:** `runner/escalation.go` (DiagnosticParams, RunDiagnostic), `runner/prompts/diagnostic.md`

**Принципиальное отличие от v2.0:** мы НЕ добавляем «Mandatory progression rules» и НЕ переписываем Decision Rubric с keyword-triggers. Вместо этого:

1. **Расширяем фактический контекст** — больше данных для собственного анализа Haiku
2. **Заменяем Decision Rubric на Diagnostic Heuristics** — вопросы для размышления, не правила first-match-wins
3. **Изменяем формат ответа** — добавляем `ANALYSIS:` field перед `ACTION:` для обоснования

**Изменения в `DiagnosticParams`:**

```go
type DiagnosticParams struct {
    // ... existing fields ...

    // 31-2: фактический контекст о предыдущих попытках восстановления
    LastDiagnosticVerdict   string  // "rewrite" | "epic_regen" | "decompose" | "" (no prior)
    LastDiagnosticReason    string  // обоснование предыдущего verdict
    RecoveryAttempts        int     // total recovery actions on this task

    // 31-2: история эскалаций для понимания пути задачи
    EscalationHistory       []EscalationStep  // последние 5 events (SPINNING/EXHAUSTED/FILTER_TO_ZERO/ENV_RECOVERY)

    // 31-2: коммиты на этой задаче (что Claude уже зафиксировал)
    RecentCommits           []string  // последние 3-5 commit messages с tag [task:hash]
}
```

**`handleExhausted` populate'ит расширенные params:**

```go
recentCommits, _ := r.Git.LogForTask(ctx, TaskHash(taskEsc.CurrentTaskText), 5)

params := DiagnosticParams{
    TaskText:              taskEsc.CurrentTaskText,
    VerifyOutput:          verifyOutput,
    Learnings:             learnings,
    FileTree:              fileTree,
    DirtyFiles:            dirtyFiles,
    RecentFindings:        recentFindings,
    LastDiagnosticVerdict: taskEsc.LastDiagnosticVerdict,
    LastDiagnosticReason:  taskEsc.LastDiagnosticReason,
    RecoveryAttempts:      taskEsc.RecoveryAttempts,
    EscalationHistory:     taskEsc.EscalationHistory[lastN:],
    RecentCommits:         recentCommits,
}
```

**Изменения в `prompts/diagnostic.md`:**

#### A. Заменяем Decision Rubric на Diagnostic Heuristics

```markdown
## Diagnostic Heuristics

Прежде чем выбрать action, проведи собственный анализ — не сопоставляй keywords
с правилами, а **рассуждай о причинах**.

### Вопросы для анализа

**1. Что именно НЕ работает?**
- Анализируй `verify_output`, `dirty_files`, `recent_findings`, `escalation_history`.
- Ищи **причинно-следственную связь**: какой код / какое решение / какая структура
  плана приводит к текущему сбою.

**2. На каком уровне находится корневая проблема?**

   | Уровень | Признаки | Подходящий action |
   |---|---|---|
   | **Реализация в коде** | Тесты падают на ошибке которая выглядит как баг логики; previous verdict "continue" не helped | `rewrite` (если описание задачи вводит в заблуждение) или `continue` (если просто нужны ещё попытки) |
   | **Описание задачи** | AC требует чего-то неоднозначного / противоречивого / физически нереализуемого как написано | `rewrite` |
   | **План эпика** | Задача требует функционал который **уже реализован** в другом файле, или конфликтует с другой задачей того же эпика, или нарушает порядок зависимостей | `epic_regen` |
   | **Размер задачи** | Findings накапливаются цикл за циклом; задача описывает 2+ независимых артефакта | `decompose` |
   | **Зависимость** | Задача требует компонент который ещё не существует и не может быть создан в её рамках | `prerequisite` |
   | **Хаос ревью** | Findings повторяются текстуально, ревьюер противоречит себе (возможна галлюцинация) | `smoke_test` |

   Это **не правила first-match-wins** — это карта диагностических уровней. Применяй
   judgement; иногда проблема комбинированная и нужно выбрать **доминирующий**
   уровень.

**3. Что мы УЖЕ пробовали (если есть Previous Recovery section)?**

Если предыдущая попытка восстановления зафиксирована:
- Какой был verdict? Что он попытался изменить?
- **Помогло ли это** в какой-то части? Изменился ли `verify_output` / `findings`?
- Если **ничего не изменилось** — текущий уровень анализа не решает проблему,
  стоит подумать **на уровень выше** (например, не описание задачи, а план эпика).
- Если **частично помогло** — возможно нужен **тот же verdict ещё раз** на
  оставшейся части проблемы (например, ещё один `rewrite` на другую часть).

**Это не предписывание прогрессии.** Если ты обоснованно считаешь что повторение
того же verdict'а правильно — выбирай его.

**4. Изменилось ли что-то с прошлой попытки?**
- `verify_output` идентичен? → текущий подход не помогает, нужна другая стратегия.
- `dirty_files` другие? → есть прогресс, но в другом направлении (может быть
  scope creep).
- Новые `recent_commits`? → задача частично коммичена, осталась только часть.
```

#### B. Изменяем формат ответа

```markdown
## Output Format

Respond with exactly three lines:

ANALYSIS: <2-3 sentence analysis of root cause and which level the problem is at>
ACTION: continue|rewrite|prerequisite|decompose|epic_regen|smoke_test
REASON: <one-line concise reasoning for the chosen action>

The ANALYSIS field forces explicit reasoning — write it BEFORE choosing
ACTION. Don't pattern-match on keywords; reason from facts.
```

#### C. Условная секция «Previous Recovery Attempt» — фактическая, не прескриптивная

```markdown
{{- if .HasPreviousVerdict }}

## Previous Recovery Attempt

Runner already tried recovery on this task and it did not fully resolve the issue:

- **Last verdict:** __LAST_VERDICT__
- **Last reason:** __LAST_REASON__
- **Recovery attempts so far:** __RECOVERY_ATTEMPTS__

Это **факт**, не предписание. Используй эту информацию в твоём анализе:
- Подумай, почему предыдущий verdict не помог. Что осталось нерешённым?
- Возможно проблема находится **на другом уровне** (см. таблицу уровней выше).
- Возможно нужен **тот же verdict ещё раз** если он адресовал часть проблемы.
- Решение — за тобой; единственный жёсткий лимит — общее число попыток
  (`max_recovery_attempts`).

{{- end }}

{{- if .HasEscalationHistory }}

## Escalation History (recent 5 events)

__ESCALATION_HISTORY__

{{- end }}

{{- if .HasRecentCommits }}

## Recent Commits for This Task

__RECENT_COMMITS__

{{- end }}
```

#### D. Anti-prescription note (пример анти-паттерна в промпте)

```markdown
## Anti-pattern

**НЕ используй** keyword-matching: «verify_output содержит конкретную фразу X
→ выбираю action Y по правилу». Это поверхностное pattern-matching, которое
ломается на новых неожиданных формулировках ошибок.

**Используй** причинный анализ — рассуждай о структурных причинах, а не о
текстовых совпадениях:
1. Какая структурная проблема стоит за наблюдаемым симптомом?
2. На каком уровне (код / описание / план эпика / размер / зависимость) она
   находится?
3. Что предпринять чтобы устранить причину, а не симптом?
```

#### Acceptance criteria (Story 31-2):

- AC-1: `DiagnosticParams` расширен 5 новыми полями (`LastDiagnosticVerdict`, `LastDiagnosticReason`, `RecoveryAttempts`, `EscalationHistory`, `RecentCommits`)
- AC-2: `TemplateData` имеет `HasPreviousVerdict bool`, `HasEscalationHistory bool`, `HasRecentCommits bool`
- AC-3: новые placeholder'ы `__LAST_VERDICT__`, `__LAST_REASON__`, `__RECOVERY_ATTEMPTS__`, `__ESCALATION_HISTORY__`, `__RECENT_COMMITS__`
- AC-4: новый Git API `Git.LogForTask(ctx, taskHash string, n int) ([]string, error)` — возвращает commit messages с tag `[task:hash]`, max N штук. Mock в `testutil`.
- AC-5: `handleExhausted` populate'ит `EscalationHistory` (last 5) + `RecentCommits` (last 5)
- AC-6: **`prompts/diagnostic.md` НЕ содержит** «Mandatory progression rules» секции (anti-pattern check)
- AC-7: **`prompts/diagnostic.md` НЕ содержит** «first-match-wins» / «in order of priority» / «highest priority» в Decision Rubric (anti-pattern check)
- AC-8: `prompts/diagnostic.md` содержит секцию `## Diagnostic Heuristics` с четырьмя группами вопросов
- AC-9: `prompts/diagnostic.md` содержит таблицу «Уровень корневой проблемы» с 6 строками (реализация / описание / план / размер / зависимость / хаос ревью)
- AC-10: `prompts/diagnostic.md` содержит `## Anti-pattern` секцию с примером
- AC-11: формат ответа изменён: `ANALYSIS:` line добавлена перед `ACTION:`
- AC-12: парсер `RunDiagnostic` разбирает 3-строчный формат (ANALYSIS, ACTION, REASON); если `ANALYSIS` отсутствует — backward compat (старый формат accepted)
- AC-13: тест `TestRunDiagnostic_FirstCall_NoHistory_NoSection` — без previous verdict секция отсутствует
- AC-14: тест `TestRunDiagnostic_SecondCall_HasPreviousVerdict_PromptHasFactualHistory` — секция содержит фактические данные, **НЕ содержит** прескрипций «choose X next»
- AC-15: тест `TestPrompt_Diagnostic_NoMandatoryProgression` — substring count `Mandatory progression rules` = 0
- AC-16: тест `TestPrompt_Diagnostic_HasHeuristicQuestions` — substring count «**1.**», «**2.**», «**3.**», «**4.**» в Diagnostic Heuristics ≥ 4
- AC-17: тест `TestPrompt_Diagnostic_HasLevelTable` — substring count `Реализация в коде`, `Описание задачи`, `План эпика`, `Размер задачи`, `Зависимость`, `Хаос ревью` ≥ 6
- AC-18: тест `TestPrompt_Diagnostic_HasAntiPatternSection` — substring `Anti-pattern` присутствует
- AC-19: тест `TestRunDiagnostic_AnalysisFieldParsed` — ответ Haiku с `ANALYSIS:` line корректно парсится
- AC-20: тест `TestRunDiagnostic_OldFormat_BackwardCompat` — ответ без `ANALYSIS:` (старый формат) парсится корректно
- AC-21: тест `TestGitClient_LogForTask_ReturnsTaggedCommits` — реальный git тест, фикстура с 3 commits с тегом, возвращает 3 messages
- AC-22: build/vet/test green

---

### Story 31-3 — STUCK path symmetric coverage

**Файл:** `runner/runner.go` (Execute STUCK ветка), `runner/escalation.go` (handleStuck)

**Цель:** STUCK path должен иметь те же гарантии что EXHAUSTED — диагностика на каждом срабатывании, фактический контекст, convergence через `MaxRecoveryAttempts`.

**Текущее поведение `handleStuck` (escalation.go:475):**

```go
func (r *Runner) handleStuck(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    if taskEsc.WasRewritten {
        return r.handleEpicRegen(ctx, taskEsc)  // M-2 fast path — без диагностики!
    }
    if taskEsc.ErrorInjectionRetries >= 2 {
        return r.handleRewrite(ctx, taskEsc)  // тоже без диагностики
    }
    // Step 1: error injection (без диагностики, contextual feedback only)
}
```

**Изменение:**

```go
func (r *Runner) handleStuck(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    log := r.logger()

    // 31-3: economic guard (симметрично с handleExhausted из 31-1)
    if taskEsc.RecoveryAttempts >= r.Cfg.MaxRecoveryAttempts {
        log.Warn("[escalation] max recovery attempts reached in STUCK path, halting", ...)
        return escalationHalt, nil
    }

    // 31-3: Step 1 (error injection) только при первом срабатывании stuck'а
    if taskEsc.ErrorInjectionRetries < 1 {
        // existing Step 1 logic: inject verify_command errors → escalationRetry
        ...
        return escalationRetry, nil
    }

    // 31-3: после error-injection — диагностика симметрично с EXHAUSTED.
    return r.runDiagnosticAndRoute(ctx, taskEsc)
}

// 31-3: extract helper, симметрично используется в handleExhausted и handleStuck.
func (r *Runner) runDiagnosticAndRoute(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    // gather context (Story 31-2 fields), call RunDiagnostic, switch on verdict
    // (extracted из handleExhausted body)
}
```

**Удаляем M-2 fast path и Step 2 hardcoded escalation.** Поле `WasRewritten` остаётся (для логов/тестов), но routing на нём убран.

#### Acceptance criteria (Story 31-3):

- AC-1: новый приватный helper `(r *Runner) runDiagnosticAndRoute(ctx, taskEsc)` — extract из `handleExhausted`
- AC-2: `handleExhausted` переписан для использования helper'а (DRY-фикс)
- AC-3: `handleStuck` после `ErrorInjectionRetries >= 1` вызывает `runDiagnosticAndRoute`
- AC-4: M-2 fast path (`if WasRewritten { return handleEpicRegen }`) удалён
- AC-5: Step 2 hardcoded (`if ErrorInjectionRetries >= 2 { return handleRewrite }`) удалён
- AC-6: `WasRewritten` field остаётся, routing на нём не строится; doc-comment обновлён
- AC-7: `handleStuck` имеет economic guard `RecoveryAttempts >= MaxRecoveryAttempts → escalationHalt`
- AC-8: `TestHandleStuck_AfterErrorInjection_CallsDiagnostic`
- AC-9: `TestHandleStuck_NoMoreFastPathBypass`
- AC-10: `TestHandleStuck_MaxRecoveryReached_ReturnsHalt`
- AC-11: `TestRunDiagnosticAndRoute_AllSixVerdicts` — табличный для всех 6 verdict'ов
- AC-12: `TestRunDiagnosticAndRoute_ContinueLimitReached_ForcesDecompose` (М-1 invariant)
- AC-13: `TestRunDiagnosticAndRoute_DiagnosticError_DefaultsDecompose`
- AC-14: regression — все existing `TestHandleExhausted_*` PASS
- AC-15: regression — все existing `TestHandleStuck_*` PASS (с adaptation под новое поведение)
- AC-16: build/vet/test green

---

### Story 31-4 — Diagnostic Model Escalation (Haiku → Sonnet → Opus)

**Файл:** `config/config.go`, `config/defaults.yaml`, `runner/escalation.go` (RunDiagnostic / runDiagnosticAndRoute), `runner/prompts/diagnostic.md`

**Цель:** прогрессивная эскалация интеллекта модели диагностики при повторных попытках восстановления. Дёшево пробуем Haiku с расширенным контекстом из 31-2; если не разрешилось — повышаем до Sonnet, потом до Opus. Расход на типичный случай (1 попытка) остаётся минимальным; сложные случаи получают больше думающей мощности.

#### Ключевая идея

> **Контекст одинаковый, рассуждение разное.** Если 31-2 даёт Haiku богатый фактический материал, а Haiku всё равно не справляется — проблема не в данных, а в глубине causal-анализа. Sonnet/Opus с теми же фактами могут увидеть то что Haiku пропустила.

#### Изменения в config

```go
type Config struct {
    ...
    DiagnosticModel           string   `yaml:"diagnostic_model"`            // existing, base
    DiagnosticModelEscalation []string `yaml:"diagnostic_model_escalation"` // new
}

const DefaultMaxRecoveryAttempts = 3
// defaults.yaml:
//   diagnostic_model_escalation:
//     - claude-sonnet-4-6   # 2-я попытка (RecoveryAttempts=1)
//     - claude-opus-4-7     # 3-я попытка (RecoveryAttempts=2)
```

**Validate:** `len(escalation) <= MaxRecoveryAttempts`. Каждая строка непустая. Пустой массив — валидно (escalation отключена → backward compat).

**Helper:**
```go
func (cfg *Config) DiagnosticModelForAttempt(attempt int) string {
    idx := attempt - 1
    if idx >= 0 && idx < len(cfg.DiagnosticModelEscalation) {
        return cfg.DiagnosticModelEscalation[idx]
    }
    return cfg.DiagnosticModel
}
```

#### Изменения в RunDiagnostic

```go
model := r.Cfg.DiagnosticModelForAttempt(taskEsc.RecoveryAttempts)

params := DiagnosticParams{
    ...all 31-2 fields...
    IsEscalatedTier: taskEsc.RecoveryAttempts >= 1,
    ModelName:       model,
    PreviousModel:   r.Cfg.DiagnosticModelForAttempt(taskEsc.RecoveryAttempts - 1),
}

// session.Execute получает --model <model>
```

#### Новая условная секция в `prompts/diagnostic.md`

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

**Anti-anchoring instruction обоснование:** более мощные модели имеют тенденцию соглашаться с предыдущим рассуждением если оно выглядит разумно. Без явного приглашения пересмотреть, Sonnet/Opus могут просто подтвердить вердикт Haiku и потратить токены впустую.

#### Стоимостный анализ

| Attempt | Модель | Цена за вызов (orientation) | Накопленная цена |
|---|---|---|---|
| 0 (Haiku) | claude-haiku-4-5 | ~$0.005 | $0.005 |
| 1 (Sonnet) | claude-sonnet-4-6 | ~$0.05 | $0.055 |
| 2 (Opus) | claude-opus-4-7 | ~$0.50 | $0.555 |

Worst case за 3 попытки восстановления: ~$0.55 на задачу. Без эскалации (3× Haiku): $0.015. Дельта $0.54 на сложную задачу — приемлемо для autonomous run. Большинство задач разрешается с 1-й попытки → typical cost остаётся $0.005.

#### Acceptance criteria (Story 31-4):

- AC-1: `DiagnosticModelEscalation []string` в `config.Config`
- AC-2: Validate (длина массива, непустые элементы)
- AC-3: Helper `DiagnosticModelForAttempt(attempt int) string` с табличным тестом
- AC-4: `RunDiagnostic` передаёт правильную модель в `session.Execute --model`
- AC-5: Логирование `tier=escalated attempt=N model=<NAME>` при `RecoveryAttempts >= 1`
- AC-6: `DiagnosticParams` расширен `IsEscalatedTier`, `ModelName`, `PreviousModel`
- AC-7: Условная секция `## Diagnostic Tier` в `prompts/diagnostic.md` (рендерится при `IsEscalatedTier=true`)
- AC-8: Backward compat — пустой массив → fallback на base model, `IsEscalatedTier=false`
- AC-9: `TestConfig_DiagnosticModelForAttempt_Table` (6 кейсов)
- AC-10: `TestConfig_Validate_DiagnosticModelEscalation` (5 кейсов)
- AC-11: `TestRunDiagnostic_FirstAttempt_UsesBaseModel` (mock session check)
- AC-12: `TestRunDiagnostic_SecondAttempt_UsesSonnet`
- AC-13: `TestRunDiagnostic_ThirdAttempt_UsesOpus`
- AC-14: `TestPrompt_Diagnostic_TierSection_FirstAttempt_Absent`
- AC-15: `TestPrompt_Diagnostic_TierSection_EscalatedAttempt_Present` (substring `critically re-examine` + `Don't anchor`)
- AC-16: `TestRunDiagnostic_EmptyEscalation_BackwardCompat`
- AC-17: `TestRunDiagnostic_EscalationLogged`
- AC-18: build/vet/test green

#### Синергия с Story 31-2

31-2 и 31-4 — ортогональные оси усиления диагностики:
- 31-2 даёт **информационную** ось (`EscalationHistory`, `RecentCommits`, `LastDiagnosticVerdict`) и **аналитический инструментарий** (Diagnostic Heuristics, ANALYSIS field, Anti-pattern note)
- 31-4 даёт **интеллектуальную** ось (Haiku → Sonnet → Opus)

Вместе они работают мультипликативно: первая попытка — дёшево с богатым контекстом; если не сработало — больше интеллекта над тем же контекстом.

**Композиция секций промпта** (порядок при наличии всех условных блоков):
1. `## Diagnostic Tier` (31-4) — задаёт mindset escalation
2. `## Previous Recovery Attempt` (31-2) — фактическая память
3. `## Escalation History` (31-2) — фактическая память
4. `## Recent Commits for This Task` (31-2) — фактическая память
5. `## Diagnostic Heuristics` (31-2) — таблица уровней + 4 вопроса
6. `## Anti-pattern` (31-2) — против keyword-matching
7. `## Output Format` (31-2) — ANALYSIS → ACTION → REASON

---

## Connection между Stories

```
Story 31-1 (reset flag + counter) ─────────┐
                                            ├─► Recovery loop с фактической памятью,
Story 31-2 (rich context + heuristics) ────┤   гибкими эвристиками вместо правил,
                                            │   обоснованным выбором verdict'а
Story 31-3 (STUCK symmetric)         ──────┤   прогрессивно более умной модели.
                                            │
Story 31-4 (model escalation)        ──────┘
```

**Dependency:**
- Story 31-1 — independent foundation
- Story 31-2 — uses `LastDiagnosticVerdict`/`RecoveryAttempts` fields из 31-1
- Story 31-3 — uses single-counter logic из 31-1, **независим** от 31-2 и 31-4
- Story 31-4 — uses `RecoveryAttempts` из 31-1 для выбора tier модели; **рекомендуется** merge после 31-2 для синергии секций промпта

**Параллельность:** 31-2, 31-3 и 31-4 могут идти параллельно после 31-1 merge. Если 31-2 и 31-4 в одном спринте — последний merger ответственен за корректную композицию условных секций промпта.

---

## Convergence guarantee proof

После всех 3 фиксов maximum recovery path для одной задачи:

1. Первое исчерпание (10 attempts, EXHAUSTED) → диагностика **с богатым контекстом** → `ANALYSIS` + verdict V1 (любой из 6 verdict'ов, выбран Haiku judgement'ом)
2. Если V1 ∈ {`rewrite`, `epic_regen`, `decompose`} → recovery action → `RecoveryAttempts=1`, reset `DiagnosticDone`
3. Второе исчерпание → диагностика **с историей** видит previous=V1, `EscalationHistory`, `RecentCommits` → **Haiku сама решает** какой verdict подходит (тот же V1 если есть прогресс, другой если ничего не изменилось — это её judgement)
4. Если V2 ∈ {`rewrite`, `epic_regen`, `decompose`} → recovery action → `RecoveryAttempts=2`
5. Третье исчерпание → аналогично, `RecoveryAttempts=3` (после action)
6. Четвёртое исчерпание → guard `RecoveryAttempts >= 3` → forced `escalationHalt` без вызова диагностики
7. `escalationHalt` через `handleHalt` (existing) → human review signal

**Wall time bound:** 4 × (10 attempts × ~30s) ≈ 80 минут per task worst case. Acceptable.

**No infinite loops:** economic guard в `handleExhausted` И `handleStuck` (31-3) гарантирует что после 3 любых recovery actions → halt, **независимо** от Haiku verdict'ов.

**Гибкость для Haiku:** в рамках бюджета Haiku **полностью свободна** в выборе verdict'а — может повторить тот же если прогресс есть, может выбрать любой из 6 на основе анализа фактов.

---

## Closed Findings из критических ревью

### Из v1.0 critical review

- **CRITICAL #1 (escalationHalt naming)** — ✅ переиспользуем existing
- **CRITICAL #2 (convergence proof)** — ✅ economic guard через single counter
- **CRITICAL #3 (STUCK path)** — ✅ Story 31-3
- **HIGH #1 (false-negative grep)** — ✅ N/A — Story 31-3 переделана на prompt-only fix; v3.0 расширяет контекст через `EscalationHistory` + `RecentCommits` (не git grep)
- **HIGH #2 (4KB false-positive)** — ✅ N/A
- **HIGH #3 (mandatory progression too rigid)** — ✅ закрыт принципиальной переделкой v3.0 (убраны mandatory rules полностью)
- **HIGH #4 (mock for grep)** — ✅ N/A
- **HIGH #5 (orphaned TaskEscalation entries)** — ❌ deferred — known limitation, MVP acceptable

### Из v2.0 user feedback (главное)

- **«Жёсткие правила в промпте зажимают Haiku для новых ситуаций»** — ✅ закрыт через переход к Diagnostic Heuristics + Anti-pattern note
- **«Диагностика должна сама анализировать причины, не сопоставлять keywords»** — ✅ закрыт через ANALYSIS field в формате ответа + причинный анализ в промпте
- **«Если первая операция диагностики не сработала — следующая не должна быть зажата прескриптивными правилами»** — ✅ закрыт через factual context (LastVerdict, EscalationHistory, RecentCommits) без mandatory progression

---

## Summary

4 stories, ~180-240 строк production-кода + ~500-650 строк тестов:

| Story | Scope | Dependencies | Estimate |
|---|---|---|---|
| **31-1** | reset flag + counters + economic guard | — | ~1.5ч |
| **31-2** | rich factual context + Diagnostic Heuristics + ANALYSIS field | 31-1 | ~2ч |
| **31-3** | STUCK path symmetric (extract helper) | 31-1 | ~2ч |
| **31-4** | model escalation (Haiku → Sonnet → Opus) | 31-1 | ~1.5ч |

**Total:** ~7.5 часов работы команды (Story 31-1 расширен с 1.5ч до 2ч из-за helper + migration logic + 4 callsite tests).

---

## v3.2 Patch summary (после критического ревью)

Ревьюер вернул 4 CRITICAL + 8 HIGH + 7 MEDIUM findings. Дизайн философски согласован, но содержал технические дефекты блокирующие чистую трансляцию в код. Ниже — список устранений:

### CRITICAL findings (закрыты)

- **CRITICAL #1 — `escalationDecompose` не существует:** verdict `decompose` обрабатывается ВНУТРИ `handleExhausted` через `handleDecompose` который возвращает `escalationRetry`. Дизайн v3.1 ссылался на несуществующий enum. **Fix:** Story 31-1 AC-7/AC-16 явно вычеркивают `decompose` из counter-инкрементов; родительская задача исчезает после `InsertSubtasks`, subtasks начинают с `RecoveryAttempts=0`, convergence для них через `MaxDecomposeDepth`.
- **CRITICAL #2 — counter в 4 callsites:** `escalationRewrite`/`escalationEpicRegen` могут вернуться из EXHAUSTED, SPINNING, HIGH_FILL_PCT, FILTER_TO_ZERO веток. v3.1 инкрементил counter ТОЛЬКО в EXHAUSTED switch — convergence proof ложный. **Fix:** Story 31-1 AC-5/AC-6 вводит helper `applyRecoveryReset` вызываемый во **всех 4** callsites + tests AC-10..AC-14 для каждого. Retro Story D.3 «Enum switch completeness across ALL callsites» соблюдён.
- **CRITICAL #3 — telemetry asymmetry STUCK vs EXHAUSTED:** `runDiagnosticAndRoute` не append'ил `EscalationStep` для STUCK пути. **Fix:** Story 31-3 AC-1 добавляет `stepName string` параметр (`"EXHAUSTED_DIAGNOSTIC"` / `"STUCK_DIAGNOSTIC"`); helper append'ит symmetric entry. Tests AC-11/AC-12 проверяют оба пути. Retro Story D.4 «Asymmetric telemetry on parallel code paths» соблюдён.
- **CRITICAL #4 — migration gap:** пользователи с in-flight runs (старый state.json `DiagnosticDone=true`) после апдейта теряли benefit. **Fix:** Story 31-1 AC-9/AC-21 — `LoadEscalationState` при old format (`RecoveryAttempts==0` zero-value) принудительно сбрасывает `DiagnosticDone=false` + лог migration.

### HIGH findings (закрыты)

- **#1 Git tag формат:** Story 31-2 AC-4 явно фиксирует `[task:<TaskHash(text)>]` (тот же формат что existing `AutoCommit`/`EnsureTaskMarker`).
- **#2 EscalationHistory slice clamp:** Story 31-2 AC-5 — explicit clamp + `append([]EscalationStep(nil), …)` defensive copy.
- **#3 ErrorInjectionRetries lifecycle:** Story 31-3 AC-7 фиксирует «не сбрасывается между recovery actions».
- **#4 WasRewritten dead state:** Story 31-3 AC-6 явно описывает что поле остаётся как информационный флаг + продолжает писаться + НЕ драйвит routing.
- **#5 Sequential merge:** Order of Implementation в epic-file запрещает параллель 31-2 и 31-4 (общий файл `prompts/diagnostic.md` + struct `DiagnosticParams`).
- **#6 Anti-rigidity guards vs soft progression:** не fix'им — это намеренный compromise. Таблица уровней даёт guidance но не предписание; «на уровень выше» — soft hint, не правило.
- **#7 Template field name `LastVerdict` → `LastDiagnosticVerdict`:** Story 31-4 AC-7 синхронизирует name с struct field + добавляет fallback `<unknown>` для пустого verdict'а (AC-14 тест).
- **#8 Escalation array shorter than budget:** Story 31-4 AC-2 — Validate не fail'ит, но логирует warn (AC-17 тест).

### MEDIUM findings (частично закрыты)

- **#1 Backward compat parser → table-driven (6 кейсов):** Story 31-2 AC-23 расширен.
- **#2 Anti-pattern keyword paradox:** Story 31-2 AC-21 — guard на отсутствие `already present` в Anti-pattern секции; пример переписан абстрактно.
- **#3 Cost-table input growth:** Final Resolution в epic-file обновлён ($0.85-1.00 worst case вместо $0.55).
- **#4 EscalationHistory population:** уточнено в Story 31-2 AC-5 «уже накапливается existing escalation паттернами».
- **#5 Sentinel-based model assertions:** Story 31-4 AC-11 переписан на sentinel strings.
- **#6 Mixed-path convergence proof:** добавлен ниже в этом разделе.
- **#7 AC-D5.1 invariant consistency:** разрешено через CRITICAL #1 (decompose не учитывается в RecoveryAttempts).

### LOW findings (закрыты)

- Naming `epic_regen` нормализовано
- AC numbering синхронизировано между epic и design
- `## Diagnostic Tier` секция оставлена на английском (consistency с existing diagnostic.md)
- AC-19 substring count scoped «within `## Diagnostic Heuristics` section»
- «4 stories» в Final Resolution

### Mixed-path convergence (MEDIUM #6)

Сценарий: задача → STUCK (RecoveryAttempts=0, error-injection=1) → STUCK (`runDiagnosticAndRoute` → rewrite → `applyRecoveryReset` → RecoveryAttempts=1) → EXHAUSTED (`runDiagnosticAndRoute` → epic_regen → RecoveryAttempts=2) → EXHAUSTED (handleExhausted guard `RecoveryAttempts >= 3`? нет, 2 < 3 → diag → halt-vote / любой verdict → RecoveryAttempts=3) → следующее EXHAUSTED → guard срабатывает → `escalationHalt`.

Maximum recovery actions: **3** (как и в чистом EXHAUSTED loop). Mixed transitions не нарушают bound.

Wall time mixed worst case: 4 × 10 attempts × 30s + 3 × diagnostic 30-60s + 1 × epic_regen 5-10 min ≈ 25-30 минут.

### Verdict после v3.2 patch

Дизайн готов к запуску agent-teams pipeline. CRITICAL findings закрыты, HIGH/MEDIUM/LOW — в AC. Convergence proof валиден для всех путей recovery loop'а (EXHAUSTED-only, STUCK-only, mixed STUCK↔EXHAUSTED). Telemetry symmetry соблюдена. Atomic commit constraint соблюдён через sequential merge order.

---

## v3.3 Patch summary (после повторного ревью)

Re-review нашёл 3 NEW findings, привнесённых v3.2 patch'ем (CRITICAL+HIGH из v3.1 закрыты). Ниже — список устранений:

### NEW findings закрыты

- **NEW #1 (CRITICAL) — `taskEsc.CurrentTaskText` имеет `json:"-"` и теряется при crash-recovery:** `applyRecoveryReset` использовал struct field вместо параметра. После crash + load `CurrentTaskText==""` → `TaskHash("")` → state.json под неправильным ключом. **Fix:** signature расширена на `applyRecoveryReset(taskEsc, taskText, verdict, reason)`; все 4 callsite в Execute loop имеют `taskText` в скоупе.
- **NEW #2 (HIGH) — `EscalationStep.Verdict` поле не существует:** реальная структура (`escalation.go:117-121`) — `StepName/Action/Result`. Compile error при буквальной трансляции AC. **Fix:** Story 31-3 AC-1/AC-11/AC-12 переписаны: `EscalationStep{StepName: stepName, Action: "diagnostic", Result: result.Action}`.
- **NEW #3 (HIGH) — migration false-positive после retry/continue:** condition `RecoveryAttempts==0 && DiagnosticDone` срабатывала на legitimate состоянии нового кода (после verdict=continue/retry counter не инкрементируется, флаг остаётся true → state выглядит как pre-v3.2). **Fix:** добавлено поле `StateVersion int` (Story 31-1 AC-1) + const `CurrentEscalationStateVersion = 1`; migration condition заменена на `StateVersion == 0` (надёжный sentinel — pre-v3.2 не имел этого поля); `persistEscalation` всегда устанавливает `StateVersion=1`.

### MEDIUM findings закрыты

- **NEW #5 — placeholder vs template syntax mismatch:** existing `diagnostic.md` гибридный (`{{- if .HasX }}` для conditionals + `__PLACEHOLDER__` для content). **Fix:** Story 31-4 AC-7 переписан с `{{.ModelName}}` template-syntax на `__MODEL_NAME__`/`__PREVIOUS_MODEL__`/`__LAST_DIAGNOSTIC_VERDICT__` placeholders, согласованно с Story 31-2.
- **NEW #4 — Tasks/AC numbering drift:** Story 31-1 Tasks/Subtasks теперь явно соответствуют новой нумерации AC после расширения с 18 до 23 пунктов.

### LOW findings закрыты

- **NEW #6 — composition helper'ов:** Dev Notes Story 31-1 явно описывает что `applyRecoveryReset` и `runDiagnosticAndRoute` — два helper'а с непересекающимися обязанностями, не вызывают друг друга.
- **NEW #7 — DRY guard:** дублирование `RecoveryAttempts >= MaxRecoveryAttempts` в `handleExhausted`/`handleStuck` оставлено как есть (2 callsite — оправдано); extract в `checkRecoveryBudget` помечен как future improvement если появится третий callsite.

### Breaking change зафиксирован

FILTER_TO_ZERO chains pre-v3.2 не имели counter-инкремента → теоретически могли rewrite'ить ad infinitum. После v3.2 patch они под economic budget. Это намеренная часть convergence proof; для типичного случая поведение неизменно (chains сходятся за 1-2 действия). Зафиксировано в Dev Notes Story 31-1.

### Verdict после v3.3 patch

Все 4 CRITICAL + 8 HIGH из v3.1 + 3 NEW из re-review v3.2 закрыты. Helper API корректен (taskText параметр), telemetry symmetry использует existing struct fields, migration через надёжный StateVersion sentinel, prompt rendering pipeline унифицирован. Дизайн готов к запуску agent-teams pipeline.

---

## v3.4 Patch summary (финальная итерация после третьего ревью)

Третий ревью подтвердил **0 CRITICAL + 0 HIGH** (тренд блокирующих findings: 12 → 3 → 0, экспоненциальная сходимость). Найдены 3 MEDIUM + 3 LOW translation/spec gaps — closing для финализации.

### MEDIUM findings закрыты

- **MEDIUM #1 — sentinel placement без явного AC:** Story 31-3 AC-1.5 фиксирует что sentinel `<unknown>` подставляется в `runDiagnosticAndRoute` helper'е **до** `RunDiagnostic`, симметрично для `stepName="EXHAUSTED_DIAGNOSTIC"` и `stepName="STUCK_DIAGNOSTIC"`. AC-1.6 — соответствующий тест.
- **MEDIUM #2 — FILTER_TO_ZERO regression-AC:** Story 31-1 AC-22.6 явно фиксирует что existing `TestExecute_FilterToZero_*`/`TestRunner_FilterToZero_*` тесты PASS либо адаптированы под новую economic-budget семантику.

### LOW findings закрыты

- **LOW #3 — T-task на модификацию `persistEscalation`:** Story 31-1 T8 явно фиксирует «Модифицировать `persistEscalation`: устанавливать `taskEsc.StateVersion = CurrentEscalationStateVersion` перед save».
- **LOW #4 — placeholder unification:** `__LAST_DIAGNOSTIC_VERDICT__` (Story 31-4) слит в `__LAST_VERDICT__` (Story 31-2) — единое имя, единый replace в template-replacement map. DRY + no prefix-overlap risk.
- **LOW #5 — Story 31-2 T13 ownership ambiguity:** T13 явно описывает зависимость от merge order — populate в `runDiagnosticAndRoute` если Story 31-3 уже merged, иначе в `handleExhausted`.
- **LOW #6 (placeholder dual mapping test):** N/A после LOW #4 unification — два placeholder'а слиты в один.

### Verdict после v3.4 patch

**APPROVE.** 4 CRITICAL + 8 HIGH (v3.1) + 3 NEW (v3.2) + 6 translation gaps (v3.3) — все закрыты. Дизайн концептуально и спецификационно готов к запуску agent-teams pipeline. Тренд итераций (12 → 3 → 0 → 0 blocking) подтверждает сходимость без архитектурного refactor'а.

**Phase ordering (final):**
1. Phase 1 — Story 31-1 (foundation, ~2ч)
2. Phase 2 — Story 31-3 (STUCK symmetric, ~2ч; параллельно с 31-2 разрешено)
3. Phase 3 — Story 31-2 (rich context + heuristics, ~2ч)
4. Phase 4 — Story 31-4 (model escalation, ~1.5ч)

**Total:** ~7.5 часов работы команды.

**Iterations cost:** ~3-4 часа дизайн-итераций (3 ревью + 4 patches) — оправдано избеганием 30+ часов реализационных переоткрытий.

**После Эпика 31** ralph сам разберётся с задачей `app.ts`:
1. Перезапуск ralph
2. Первое исчерпание → диагностика **с богатым контекстом** (verify_output показывает `FST_ERR_CTP_ALREADY_PRESENT`, file_tree показывает `import.routes.ts`, learnings упоминает дубликат) → Haiku **через causal analysis** определяет это как plan-level issue → `epic_regen`
3. Если `epic_regen` не помог → диагностика **с памятью** видит previous=`epic_regen` + `EscalationHistory` + новый `verify_output` → Haiku **сама** решает: ещё `epic_regen` (если виден прогресс) или `decompose` (если ничего не изменилось) или повтор `rewrite` (если изменилось но плохо)
4. Если за 3 попытки не разрешилось → `escalationHalt` → human review

**No mandatory rules**, **no keyword matching**, **no rigid progression**. Haiku принимает решения через causal analysis над фактами.

Ready for `/create-epics-and-stories` workflow.
