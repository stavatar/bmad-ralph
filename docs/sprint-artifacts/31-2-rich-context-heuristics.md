# Story 31-2: Rich factual context + Diagnostic Heuristics (NO prescriptive rules)

Status: drafted

## Story

Как пользователь Ralph, у которого первый диагностический verdict (например, `rewrite`) не полностью разрешил архитектурный конфликт,
я хочу чтобы второй diagnostic call получал **богатый фактический контекст** о предыдущих попытках восстановления (last verdict, escalation history, recent commits) **без прескриптивных «mandatory progression» правил**, и чтобы промпт предоставлял **diagnostic heuristics** (аналитические вопросы + таблицу уровней корневой проблемы) вместо first-match-wins keyword-triggered rules,
И чтобы формат ответа требовал поле `ANALYSIS:` перед `ACTION:`, заставляющее модель **рассуждать о причинах** до выбора verdict'а,
чтобы Haiku **применяла собственное judgement** к выбору правильного verdict'а (потенциально повторяя один если есть прогресс, переключая уровни если ничего не изменилось) — без жёсткой формализации rigid правилами для непредвиденных архитектурных проблем.

## Контекст

### Триггер story (из Epic 31 Final v3.4)

Производственный verdict trace на `codeLearnPlatform` 2026-04-27 03:09:43:

> **Haiku reason:** «AC is incomplete — task requires removal of duplicate `addContentTypeParser('multipart/form-data')` from import.routes.ts:52, but this is not listed as a deliverable... per LEARNINGS.md:354.»

**Это уже корректная диагностика** — Haiku увидела дубликат, увидела что spec не упоминает удаление, увидела LEARNINGS:354. Проблема была не в её анализе, а в том что **Decision Rubric с first-match-wins правилами форсировал её на правило 1 «AC incomplete»** прежде чем дойти до правила 3 «conflict». Story 31-2 заменяет жёсткие first-match-wins правила на **аналитические эвристики** + таблицу уровней + ANALYSIS field.

### Существующее состояние HEAD `5fd360a` (prior art)

**Story 31-1 (HEAD `29b1ac7`):** добавила `RecoveryAttempts`, `LastDiagnosticVerdict`, `LastDiagnosticReason` поля в `TaskEscalation` struct. Story 31-2 их **читает** (не добавляет).

**Story 31-3 (HEAD `00a20bc` + `5fd360a`):** добавила:
- `runDiagnosticAndRoute` helper (`runner/escalation.go:778-...`) — populate point для Story 31-2.
- `DiagnosticParams` extension: 2 поля (`LastDiagnosticVerdict`, `IsEscalatedTier`) — Story 31-2 расширит ещё 4 полями.
- Sentinel `<unknown>` placement для empty verdict — Story 31-2 наследует.

**Файлы и точки расширения:**

| Артефакт | File:line (HEAD `5fd360a`) | Назначение для Story 31-2 |
|---|---|---|
| `DiagnosticParams` struct | `runner/escalation.go:355-364` | Extension: добавить 4 новых поля (`LastDiagnosticReason`, `RecoveryAttempts`, `EscalationHistory []EscalationStep`, `RecentCommits []string`) |
| `RunDiagnostic` function | `runner/escalation.go:373-450` | Extension: 4 новых replacements в template-replacement map; parser update для `ANALYSIS:` line |
| `actionRE` regex | `runner/escalation.go:41` | Used as-is для backward compat |
| `reasonRE` regex | `runner/escalation.go:44` | Used as-is для backward compat |
| **Новый** `analysisRE` regex | `runner/escalation.go:~45` | Story 31-2: `(?i)ANALYSIS:\s*(.+)` (capture multiline через DOTALL) |
| `DiagnosticResult` struct | `runner/escalation.go:184-187` | Extension: добавить `Analysis string` field |
| `runDiagnosticAndRoute` helper | `runner/escalation.go:778-...` (populate point) | Populate'ить 4 новых params field после Story 31-1 fields read |
| `TemplateData` struct | `config/prompt.go:29-62` | Extension: добавить `HasPreviousVerdict`, `HasEscalationHistory`, `HasRecentCommits` bool fields |
| `prompts/diagnostic.md` | 70 строк, full rewrite | Удалить Decision Rubric (lines 52-60); добавить Diagnostic Heuristics + Anti-pattern + 3 conditional sections + ANALYSIS field в Output Format |
| `GitClient` interface | `runner/git.go:19-31` | Extension: новый метод `LogForTask(ctx, taskHash string, n int) ([]string, error)` |
| `ExecGitClient` impl | `runner/git.go:42+` | Реализация `LogForTask` через `git log --grep='[task:HASH]' -n N --format=%s` |
| Mock Git in `testutil` | `testutil/...` | Mock `LogForTask` для unit tests |
| `TaskHash` function | `runner/preflight.go:34` | Used as-is для AC-4 tag format consistency |
| `EscalationStep` struct | `runner/escalation.go:117-121` | Used as-is для рендера `## Escalation History` секции |

**Текущий `prompts/diagnostic.md` (70 строк):**

- Lines 1-2: Header + intro.
- Lines 5-7: `## Task Description` + `__TASK_TEXT__`.
- Lines 8-15: `{{- if .HasRecentFindings}}` conditional + `## Recent Review Findings`.
- Lines 16-21: `{{- if .HasVerifyOutput}}` + `## Verify Command Errors`.
- Lines 22-27: `{{- if .HasFileTree}}` + `## Project File Tree`.
- Lines 28-33: `{{- if .HasLearnings}}` + `## Project Learnings`.
- Lines 34-41: `{{- if .HasDirtyFiles}}` + `## Dirty Files`.
- Lines 43-50: `## Available Actions` (6 verdict'ов с описаниями) — **сохраняется** в Story 31-2.
- **Lines 52-60: `## Decision Rubric` (numbered first-match-wins rules) — УДАЛЯЕТСЯ ПОЛНОСТЬЮ.**
- Lines 62-70: `## Instructions` + Output Format (2-line ACTION/REASON) — **переписывается** для Story 31-2 (3-line ANALYSIS/ACTION/REASON).

### Что меняется в Story 31-2

1. **`DiagnosticParams`** — 4 новых поля (LastDiagnosticReason, RecoveryAttempts, EscalationHistory, RecentCommits).
2. **`DiagnosticResult.Analysis string`** — новое поле для парсера.
3. **`actionRE`/`reasonRE`** — сохраняются; новый `analysisRE` regex (multiline через DOTALL flag) для парсинга `ANALYSIS:` line.
4. **`TemplateData`** — 3 новых `Has*` bool fields.
5. **`prompts/diagnostic.md`** — полная переделка:
   - Удалить Decision Rubric (lines 52-60).
   - Добавить `## Diagnostic Heuristics` (4 пронумерованных вопроса + таблица уровней).
   - Добавить `## Anti-pattern` (предупреждение против keyword-matching).
   - Изменить Output Format: 3-line ANALYSIS/ACTION/REASON.
   - Добавить 3 условные секции: `## Previous Recovery Attempt`, `## Escalation History`, `## Recent Commits for This Task`.
6. **`GitClient.LogForTask`** — новый метод + impl + mock.
7. **`runDiagnosticAndRoute` populate** (HEAD уже имеет helper, Story 31-2 добавляет 4 строки populate'а в params struct construction + 1 git LogForTask call).
8. **`RunDiagnostic` parser** — extend для разбора `ANALYSIS:` line с backward compat (старый формат без ANALYSIS работает).

## Acceptance Criteria

### Структурные расширения (AC-1..AC-5)

**AC-1 (DiagnosticParams +4 fields):** `runner/escalation.go:355-364` `DiagnosticParams` struct расширяется (добавляются после existing Story 31-3 fields):
```go
type DiagnosticParams struct {
    TaskText              string
    VerifyOutput          string
    Learnings             string
    FileTree              string
    DirtyFiles            string
    LastDiagnosticVerdict string             // Story 31-3 (existing)
    IsEscalatedTier       bool               // Story 31-3 (existing)
    RecentFindings        string             // existing AC-D3.5

    // Story 31-2 (Epic 31): rich factual context for diagnostic memory.
    LastDiagnosticReason  string             // обоснование предыдущего verdict (Story 31-1 field)
    RecoveryAttempts      int                // total recovery actions on this task (Story 31-1 field)
    EscalationHistory     []EscalationStep   // последние ≤ 5 events с clamp + defensive copy
    RecentCommits         []string           // последние ≤ 5 commits с тегом [task:hash]
}
```

**AC-2 (TemplateData +3 fields):** `config/prompt.go:29-62` `TemplateData` struct расширяется тремя новыми bool полями:
```go
// Story 31-2 (Epic 31): conditional sections для Previous Recovery / Escalation History / Recent Commits.
HasPreviousVerdict    bool // params.LastDiagnosticVerdict != "" (включая sentinel <unknown>)
HasEscalationHistory  bool // len(params.EscalationHistory) > 0
HasRecentCommits      bool // len(params.RecentCommits) > 0
```

**AC-3 (template replacements):** `runner/escalation.go:382-399` `RunDiagnostic` template-replacement map расширяется 5 новыми placeholder'ами:
```go
if params.LastDiagnosticVerdict != "" {
    replacements["__LAST_VERDICT__"] = params.LastDiagnosticVerdict
}
if params.LastDiagnosticReason != "" {
    replacements["__LAST_REASON__"] = params.LastDiagnosticReason
}
if params.RecoveryAttempts > 0 {
    replacements["__RECOVERY_ATTEMPTS__"] = fmt.Sprintf("%d", params.RecoveryAttempts)
}
if len(params.EscalationHistory) > 0 {
    replacements["__ESCALATION_HISTORY__"] = formatEscalationHistory(params.EscalationHistory)
}
if len(params.RecentCommits) > 0 {
    replacements["__RECENT_COMMITS__"] = strings.Join(params.RecentCommits, "\n")
}
```

И `TemplateData` populated:
```go
td := config.TemplateData{
    HasVerifyOutput:      params.VerifyOutput != "",
    HasLearnings:         params.Learnings != "",
    HasFileTree:          params.FileTree != "",
    HasDirtyFiles:        params.DirtyFiles != "",
    HasRecentFindings:    params.RecentFindings != "",
    HasPreviousVerdict:   params.LastDiagnosticVerdict != "",
    HasEscalationHistory: len(params.EscalationHistory) > 0,
    HasRecentCommits:     len(params.RecentCommits) > 0,
}
```

**Helper `formatEscalationHistory`:** новая private function в `runner/escalation.go`:
```go
// formatEscalationHistory formats the last N EscalationStep entries as
// human-readable lines for the diagnostic prompt's "## Escalation History" section.
// Format: "- [STEP_NAME] action=<action> result=<result>"
func formatEscalationHistory(history []EscalationStep) string {
    var sb strings.Builder
    for i, step := range history {
        if i > 0 {
            sb.WriteString("\n")
        }
        fmt.Fprintf(&sb, "- [%s] action=%s result=%s", step.StepName, step.Action, step.Result)
    }
    return sb.String()
}
```

**AC-4 (Git.LogForTask API):** `runner/git.go:19` `GitClient` interface расширяется новым методом:
```go
type GitClient interface {
    // ... existing methods ...

    // Story 31-2 (Epic 31): list commit messages tagged with the given task hash.
    // Returns up to N most-recent commit messages (newest first) whose subject
    // contains "[task:<taskHash>]" — same tag format used by AutoCommit and
    // EnsureTaskMarker (escalation.go:209-221 pattern).
    //
    // Empty result (no commits found) returns ([]string{}, nil) — not an error.
    // Underlying git failures (repo missing, etc.) return wrapped error.
    LogForTask(ctx context.Context, taskHash string, n int) ([]string, error)
}
```

`ExecGitClient` impl (`runner/git.go:42+`):
```go
func (e *ExecGitClient) LogForTask(ctx context.Context, taskHash string, n int) ([]string, error) {
    grep := fmt.Sprintf("[task:%s]", taskHash)
    cmd := exec.CommandContext(ctx, "git", "log",
        "--fixed-strings",        // [task:HASH] contains [ ] которые regex-special
        "--grep", grep,
        "-n", fmt.Sprintf("%d", n),
        "--format=%s",
    )
    cmd.Dir = e.Dir
    out, err := cmd.Output()
    if err != nil {
        return nil, fmt.Errorf("runner: git log for task %s: %w", taskHash, err)
    }
    output := strings.TrimSpace(string(out))
    if output == "" {
        return []string{}, nil
    }
    return strings.Split(output, "\n"), nil
}
```

**Integration assertion (AC-24):** commit написанный через `r.Git.AutoCommit(ctx, hash)` (existing method, использует тот же `[task:HASH]` tag format) **затем читается** `LogForTask(ctx, hash, 5)` — gating-тест проверяет что AutoCommit и LogForTask используют один и тот же формат. Mock в `testutil/mock_git.go` имитирует через in-memory commit log.

**AC-5 (`runDiagnosticAndRoute` populate):** `runner/escalation.go:805-814` (params construction в helper) расширяется 4 новыми populate-блоками с **defensive copy** и **clamp**:
```go
// Story 31-2: rich factual context populated from taskEsc + Git.LogForTask.
recentCommits, recentErr := r.Git.LogForTask(ctx, TaskHash(taskEsc.CurrentTaskText), 5)
if recentErr != nil {
    log.Warn("[escalation] git log for task failed during diagnostic", "error", recentErr.Error())
    recentCommits = []string{} // graceful degradation — НЕ fail на missing history
}

// Clamp + defensive copy для EscalationHistory (защита от panic + shared mutation).
const maxHistoryInPrompt = 5
historySlice := taskEsc.EscalationHistory
if len(historySlice) > maxHistoryInPrompt {
    historySlice = historySlice[len(historySlice)-maxHistoryInPrompt:]
}
historyCopy := append([]EscalationStep(nil), historySlice...)

params := DiagnosticParams{
    // ... existing fields (Story 31-3) ...
    LastDiagnosticVerdict: lastVerdict,        // Story 31-3 (sentinel-protected)
    IsEscalatedTier:       isEscalatedTier,    // Story 31-3
    // Story 31-2:
    LastDiagnosticReason: taskEsc.LastDiagnosticReason,
    RecoveryAttempts:     taskEsc.RecoveryAttempts,
    EscalationHistory:    historyCopy,         // ≤ 5 events, defensive copy
    RecentCommits:        recentCommits,
}
```

**Замечание о наполнении `EscalationHistory`:** уже накапливается existing escalation паттернами (SPINNING/FILTER_TO_ZERO/HIGH_FILL_PCT через runner.go callsite-side append; EXHAUSTED/STUCK/SPINNING через `runDiagnosticAndRoute` helper Story 31-3). На первом исчерпании задачи `EscalationHistory` может быть пустым → `HasEscalationHistory=false` → секция в промпте отсутствует — это OK.

### Anti-rigidity guards (AC-6, AC-7) — substring count == 0

**AC-6:** `runner/prompts/diagnostic.md` **НЕ содержит** строки `Mandatory progression rules` (substring count = **0**). Это ключевая anti-rigidity проверка против v2.0 design'а.

**AC-7:** `runner/prompts/diagnostic.md` **НЕ содержит** ни одного из substring'ов: `first-match-wins`, `in order of priority`, `highest priority` (substring count для каждого = **0**). Decision Rubric с приоритезированными правилами должен быть удалён полностью (lines 52-60 текущего файла).

### Diagnostic Heuristics + Level Table (AC-8, AC-9)

**AC-8:** `runner/prompts/diagnostic.md` содержит секцию `## Diagnostic Heuristics` с **четырьмя** пронумерованными группами вопросов (substring count «**1.**», «**2.**», «**3.**», «**4.**» внутри секции `## Diagnostic Heuristics` ≥ 4):

```markdown
## Diagnostic Heuristics

Прежде чем выбрать action, проведи собственный анализ — не сопоставляй
keywords с правилами, а **рассуждай о причинах**.

### Вопросы для анализа

**1. Что именно НЕ работает?**
- Анализируй `verify_output`, `dirty_files`, `recent_findings`,
  `escalation_history`. Ищи **причинно-следственную связь**: какой код
  / какое решение / какая структура плана приводит к текущему сбою.

**2. На каком уровне находится корневая проблема?**

| Уровень | Признаки | Подходящий action |
|---|---|---|
| **Реализация в коде** | Тесты падают на ошибке которая выглядит как баг логики; previous verdict "continue" не helped | `rewrite` (если описание задачи misleading) или `continue` (если просто нужны ещё попытки) |
| **Описание задачи** | AC требует чего-то неоднозначного / противоречивого / физически нереализуемого как написано | `rewrite` |
| **План эпика** | Задача требует функционал который **уже реализован** в другом файле, или конфликтует с другой задачей того же эпика, или нарушает порядок зависимостей | `epic_regen` |
| **Размер задачи** | Findings накапливаются цикл за циклом; задача описывает 2+ независимых артефакта | `decompose` |
| **Зависимость** | Задача требует компонент который ещё не существует и не может быть создан в её рамках | `prerequisite` |
| **Хаос ревью** | Findings повторяются текстуально, ревьюер противоречит себе (возможна галлюцинация) | `smoke_test` |

   Это **не правила first-match-wins** — это карта диагностических уровней.
   Применяй judgement; иногда проблема комбинированная и нужно выбрать
   **доминирующий** уровень.

**3. Что мы УЖЕ пробовали (если есть Previous Recovery section)?**

Если предыдущая попытка восстановления зафиксирована:
- Какой был verdict? Что он попытался изменить?
- **Помогло ли это** в какой-то части? Изменился ли verify_output / findings?
- Если **ничего не изменилось** — текущий уровень анализа не решает проблему,
  стоит подумать **на уровень выше**.
- Если **частично помогло** — возможно нужен **тот же verdict ещё раз** на
  оставшейся части проблемы.

**Это не предписывание прогрессии.** Если ты обоснованно считаешь что
повторение того же verdict'а правильно — выбирай его.

**4. Изменилось ли что-то с прошлой попытки?**
- `verify_output` идентичен? → текущий подход не помогает, нужна другая стратегия.
- `dirty_files` другие? → есть прогресс, но в другом направлении.
- Новые `recent_commits`? → задача частично коммичена, осталась только часть.
```

**AC-9:** Таблица уровней корневой проблемы содержит ровно **6 строк**:
- `Реализация в коде`
- `Описание задачи`
- `План эпика`
- `Размер задачи`
- `Зависимость`
- `Хаос ревью`

Каждая строка содержит признаки и подходящий action. Таблица помечена как **«карта диагностических уровней»** (substring `карта диагностических уровней` присутствует) и **«не правила first-match-wins»** (явное отрицание).

### Anti-pattern section (AC-10, AC-21)

**AC-10:** `runner/prompts/diagnostic.md` содержит секцию `## Anti-pattern` с **явным предупреждением** против keyword-matching:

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

Substring `keyword-matching` или `НЕ используй` присутствует.

**AC-21 (anti-paradox guard):** substring `already present` в Anti-pattern секции **отсутствует** (избегаем парадокса «учим не matchить keyword'ы — приводим production keyword `already present` как пример»). Пример в секции должен быть абстрактным («text matching error string X»), не воспроизводить production-keyword'ы.

### Output Format с ANALYSIS field (AC-11, AC-12)

**AC-11:** Формат ответа изменён в `prompts/diagnostic.md`. Старый блок (lines 67-70 текущего файла):
```
Respond with exactly this format (two lines only):
ACTION: continue|rewrite|prerequisite|decompose|epic_regen|smoke_test
REASON: your one-line explanation
```

Заменяется на:
```markdown
## Output Format

Respond with exactly three lines:

ANALYSIS: <2-3 sentence analysis of root cause and which level the problem is at>
ACTION: continue|rewrite|prerequisite|decompose|epic_regen|smoke_test
REASON: <one-line concise reasoning for the chosen action>

The ANALYSIS field forces explicit reasoning — write it BEFORE choosing
ACTION. Don't pattern-match on keywords; reason from facts.
```

**AC-12 (parser extension):** `RunDiagnostic` parser (`escalation.go:430-449`) расширяется для разбора `ANALYSIS:` line:
```go
// Story 31-2: parse ANALYSIS field. analysisRE uses (?s) DOTALL flag so
// multi-line ANALYSIS is captured up to the next ACTION:/REASON: line.
var analysisRE = regexp.MustCompile(`(?is)ANALYSIS:\s*(.+?)(?:\n(?:ACTION|REASON):|$)`)

// Inside RunDiagnostic, after extracting action/reason:
analysis := ""
if analysisMatch := analysisRE.FindStringSubmatch(output); analysisMatch != nil {
    analysis = strings.TrimSpace(analysisMatch[1])
}

return &DiagnosticResult{Action: action, Reason: reason, Analysis: analysis}, nil
```

`DiagnosticResult` struct (`escalation.go:184-187`) расширяется:
```go
type DiagnosticResult struct {
    Action   string
    Reason   string
    Analysis string // Story 31-2: optional ANALYSIS field; empty if absent (backward compat)
}
```

**Backward compat:** если `ANALYSIS:` line отсутствует (старый 2-line формат) — `analysisRE` не находит match → `Analysis = ""`. ACTION/REASON parse'ятся как раньше. Парсер не падает.

### Conditional sections (AC-13, AC-14)

**AC-13 (Previous Recovery Attempt):** `prompts/diagnostic.md` содержит условную секцию (рендерится при `HasPreviousVerdict=true`):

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
```

Substring `Это факт, не предписание` или эквивалент присутствует. Substring `тот же verdict ещё раз` присутствует — явно даёт право Haiku повторить verdict.

**AC-14 (Escalation History + Recent Commits):** `prompts/diagnostic.md` содержит две дополнительные условные секции:

```markdown
{{- if .HasEscalationHistory }}

## Escalation History (recent 5 events)

__ESCALATION_HISTORY__

{{- end }}

{{- if .HasRecentCommits }}

## Recent Commits for This Task

__RECENT_COMMITS__

{{- end }}
```

### Tests на conditional rendering (AC-15, AC-16)

**AC-15 (`TestRunDiagnostic_FirstCall_NoHistory_NoSection`):** `params.LastDiagnosticVerdict==""`, `len(params.EscalationHistory)==0`, `len(params.RecentCommits)==0` → секции `## Previous Recovery Attempt` / `## Escalation History` / `## Recent Commits for This Task` **отсутствуют** в rendered prompt. Verify через `strings.Contains` на assembled prompt:
- `strings.Contains(prompt, "## Previous Recovery Attempt")` == false
- `strings.Contains(prompt, "## Escalation History")` == false
- `strings.Contains(prompt, "## Recent Commits for This Task")` == false

**AC-16 (`TestRunDiagnostic_SecondCall_HasPreviousVerdict_PromptHasFactualHistory`):** `params.LastDiagnosticVerdict="rewrite"`, `params.LastDiagnosticReason="AC incomplete"`, `params.RecoveryAttempts=1`. Verify:
- `strings.Contains(prompt, "## Previous Recovery Attempt")` == true
- `strings.Contains(prompt, "Last verdict:** rewrite")` == true
- `strings.Contains(prompt, "Last reason:** AC incomplete")` == true
- `strings.Contains(prompt, "Recovery attempts so far:** 1")` == true
- **И** проверяется что в prompt'е НЕТ прескрипций «choose X next» / «must choose» / «mandatory» (substring count = 0).

### Tests на anti-rigidity (AC-17, AC-18, AC-19, AC-20, AC-21)

**AC-17 (`TestPrompt_Diagnostic_NoMandatoryProgression`):** substring count `Mandatory progression rules` в template = **0**.

**AC-18 (`TestPrompt_Diagnostic_NoFirstMatchWins`):** substring count `first-match-wins` + `in order of priority` + `highest priority` = **0** (все три substring'а отсутствуют).

**AC-19 (`TestPrompt_Diagnostic_HasHeuristicQuestions`):** substring `Diagnostic Heuristics` count = **1**, и количество пронумерованных вопросов («**1.**», «**2.**», «**3.**», «**4.**») **внутри секции `## Diagnostic Heuristics`** (от `## Diagnostic Heuristics` до следующего `##` заголовка) ≥ **4**.

**Scoping важен:** test extracts substring между `## Diagnostic Heuristics` и следующим `##` heading'ом, потом считает `**1.**`/`**2.**`/etc. внутри. Защищает от ложных совпадений с нумерацией в Output Format examples или других секциях.

**AC-20 (`TestPrompt_Diagnostic_HasLevelTable`):** substring'и `Реализация в коде`, `Описание задачи`, `План эпика`, `Размер задачи`, `Зависимость`, `Хаос ревью` присутствуют (count ≥ 6).

**AC-21 (`TestPrompt_Diagnostic_HasAntiPatternSection`):** substring `Anti-pattern` присутствует, substring `keyword-matching` или `НЕ используй` присутствует. Дополнительный guard: substring `already present` в секции **отсутствует** (anti-paradox).

### Tests на parser (AC-22, AC-23)

**AC-22 (`TestRunDiagnostic_AnalysisFieldParsed`):** ответ Haiku вида:
```
ANALYSIS: Task requires removal of duplicate registration in import.routes.ts:52, but spec doesn't list it.
ACTION: rewrite
REASON: AC missing remove-duplicate deliverable
```
корректно парсится:
- `result.Analysis == "Task requires removal of duplicate ... spec doesn't list it."`
- `result.Action == "rewrite"`
- `result.Reason == "AC missing remove-duplicate deliverable"`

**AC-23 (`TestRunDiagnostic_ParseFormats`):** табличный тест парсера для **6 форматов**:

| # | Format | Expected Analysis | Expected Action | Expected Reason |
|---|---|---|---|---|
| 1 | `ANALYSIS: x\nACTION: rewrite\nREASON: y` | `"x"` | `"rewrite"` | `"y"` |
| 2 | `ACTION: rewrite\nREASON: y` (старый формат) | `""` (backward compat) | `"rewrite"` | `"y"` |
| 3 | `ACTION: rewrite\nANALYSIS: x\nREASON: y` (порядок инвертирован) | `"x"` | `"rewrite"` | `"y"` |
| 4 | `ACTION:rewrite\nREASON:y` (без пробелов) | `""` | `"rewrite"` | `"y"` |
| 5 | `Action: Rewrite\nReason: y` (case-insensitive) | `""` | `"rewrite"` | `"y"` |
| 6 | `ANALYSIS: line1\nline2\nline3\nACTION: rewrite\nREASON: y` (multiline ANALYSIS) | `"line1\nline2\nline3"` | `"rewrite"` | `"y"` |

Парсер всегда возвращает корректные `Action`/`Reason`; `Analysis` заполнен где есть, иначе пуст. Не падает.

### Tests на Git API (AC-24)

**AC-24 (`TestGitClient_LogForTask_ReturnsTaggedCommits`):** **реальный git тест** в `runner/git_test.go`:
- Setup: `t.TempDir()` + `git init` + 3 commits с tag `[task:HASH]` где `HASH := TaskHash("test task")` (TaskHash из `runner/preflight.go:34`).
- Call: `client.LogForTask(ctx, hash, 5)`.
- Expected: возвращает 3 messages в порядке от свежих к старым.
- Дополнительный assertion: запросы с N=2 возвращают только последние 2 commit'а (truncation works).
- Дополнительный assertion: пустой grep (hash не используется) → `[]string{}` (graceful empty).

**AC-24.5 (integration AutoCommit ↔ LogForTask):** `TestGitClient_AutoCommit_LogForTask_RoundTrip` — gating-тест на формат tag'а:
- Call `r.Git.AutoCommit(ctx, hash)` (existing method).
- Call `r.Git.LogForTask(ctx, hash, 5)`.
- Assert: returned slice contains 1 entry (the just-committed message) с `[task:hash]` substring внутри.

### Build/test green (AC-25)

**AC-25:** `go build ./...`, `go vet ./...`, `go test ./... -count=1` — все 8+ пакетов PASS.

## Tasks / Subtasks

- [ ] **T1 (read prior art):**
  - `runner/escalation.go:355-364` — текущий DiagnosticParams (Story 31-3 fields присутствуют).
  - `runner/escalation.go:184-187` — DiagnosticResult struct (extension target).
  - `runner/escalation.go:41-44` — actionRE/reasonRE (для понимания parser pattern).
  - `runner/escalation.go:373-450` — RunDiagnostic body (template build + parser).
  - `runner/escalation.go:778-...` — runDiagnosticAndRoute helper (populate point).
  - `runner/escalation.go:117-121` — EscalationStep struct (для format helper).
  - `runner/escalation.go:142-160` — TaskEscalation struct (Story 31-1 fields для read).
  - `runner/git.go:19-31` — GitClient interface (extension target).
  - `runner/preflight.go:34` — TaskHash function (для tag format).
  - `config/prompt.go:29-62` — TemplateData struct (extension target).
  - `runner/prompts/diagnostic.md` (70 строк) — full content для understanding rewrite scope.

- [ ] **T2 (DiagnosticResult.Analysis):** Расширить `runner/escalation.go:184-187` `DiagnosticResult` struct полем `Analysis string`. Doc-comment упоминает Story 31-2 + backward-compat semantic (empty if old 2-line format).

- [ ] **T3 (DiagnosticParams +4 fields):** Расширить `runner/escalation.go:355-364` четырьмя новыми полями (LastDiagnosticReason, RecoveryAttempts, EscalationHistory, RecentCommits). Doc-comments с Story 31-2 reference.

- [ ] **T4 (TemplateData +3 fields):** Расширить `config/prompt.go:29-62` тремя новыми bool полями (HasPreviousVerdict, HasEscalationHistory, HasRecentCommits) с Story 31-2 doc-comments.

- [ ] **T5 (analysisRE + parser):** Добавить `var analysisRE` в `runner/escalation.go` (рядом с actionRE на line 41). Расширить parser в `RunDiagnostic` (около line 430-449) — парсить ANALYSIS line, передавать в DiagnosticResult.Analysis. Backward compat: empty Analysis при отсутствии match'а.

- [ ] **T6 (formatEscalationHistory helper):** Добавить private function в `runner/escalation.go` для рендера `[]EscalationStep` в multi-line string. Используется в template-replacement map.

- [ ] **T7 (RunDiagnostic template-replacements + TemplateData populate):** Расширить `escalation.go:374-399` блок populate'а 5 новыми replacements (`__LAST_VERDICT__`, `__LAST_REASON__`, `__RECOVERY_ATTEMPTS__`, `__ESCALATION_HISTORY__`, `__RECENT_COMMITS__`) и 3 новыми `TemplateData.Has*` flags.

- [ ] **T8 (Git.LogForTask interface + impl):** Расширить `runner/git.go:19` interface новым методом `LogForTask(ctx, taskHash, n)`. Реализовать `ExecGitClient.LogForTask` через `git log --fixed-strings --grep='[task:HASH]' -n N --format=%s`. Mock в `testutil/mock_git.go`.

- [ ] **T9 (runDiagnosticAndRoute populate):** Расширить `runner/escalation.go:778-...` (после Story 31-3 helper'а):
  - Вызвать `r.Git.LogForTask(ctx, TaskHash(taskEsc.CurrentTaskText), 5)` с graceful degradation на error.
  - Clamp + defensive copy для `taskEsc.EscalationHistory[max -5:]`.
  - Populate'ить 4 новых params field в `DiagnosticParams{}` constructor.

- [ ] **T10 (delete Decision Rubric):** Удалить **полностью** lines 52-60 из `runner/prompts/diagnostic.md`:
  ```
  ## Decision Rubric

  Apply these rules in order — the first matching rule wins:

  1. AC is incomplete...
  2. The task covers 2+ independent artifacts...
  ...
  5. Otherwise...
  ```

- [ ] **T11 (write Diagnostic Heuristics section):** Добавить новую секцию `## Diagnostic Heuristics` (4 пронумерованных вопроса + таблица 6 уровней корневой проблемы) на место удалённого Decision Rubric.

- [ ] **T12 (write Anti-pattern section):** Добавить секцию `## Anti-pattern` после Diagnostic Heuristics с явным предупреждением против keyword-matching и абстрактным примером (НЕ воспроизводящим production keywords типа `already present`).

- [ ] **T13 (rewrite Output Format):** Заменить старый 2-line Output Format на новый 3-line ANALYSIS/ACTION/REASON. Добавить explanation что ANALYSIS forces reasoning before ACTION.

- [ ] **T14 (add 3 conditional sections):** Добавить условные секции через `{{- if .HasPreviousVerdict }}`, `{{- if .HasEscalationHistory }}`, `{{- if .HasRecentCommits }}` в начале файла (после `## Task Description`, перед `## Recent Review Findings` либо в логически подходящем месте). Каждая секция с placeholder'ами (`__LAST_VERDICT__`, etc.) и явным указанием «факт, не предписание» (для Previous Recovery section).

- [ ] **T15 (tests AC-15..AC-24):**
  - `TestRunDiagnostic_FirstCall_NoHistory_NoSection` (AC-15).
  - `TestRunDiagnostic_SecondCall_HasPreviousVerdict_PromptHasFactualHistory` (AC-16).
  - `TestPrompt_Diagnostic_NoMandatoryProgression` (AC-17).
  - `TestPrompt_Diagnostic_NoFirstMatchWins` (AC-18).
  - `TestPrompt_Diagnostic_HasHeuristicQuestions` (AC-19, scoped substring count).
  - `TestPrompt_Diagnostic_HasLevelTable` (AC-20).
  - `TestPrompt_Diagnostic_HasAntiPatternSection` (AC-21, with anti-paradox guard).
  - `TestRunDiagnostic_AnalysisFieldParsed` (AC-22).
  - `TestRunDiagnostic_ParseFormats` (AC-23, табличный 6 case'ов).
  - `TestGitClient_LogForTask_ReturnsTaggedCommits` (AC-24, real git).
  - `TestGitClient_AutoCommit_LogForTask_RoundTrip` (AC-24.5, integration).

- [ ] **T16 (toolchain green):** `go build/vet/test ./... -count=1`. Финальный grep audit:
  - `grep -c "Mandatory progression" runner/prompts/diagnostic.md` → **0**.
  - `grep -c "first-match-wins" runner/prompts/diagnostic.md` → **0**.
  - `grep -c "in order of priority" runner/prompts/diagnostic.md` → **0**.
  - `grep -c "highest priority" runner/prompts/diagnostic.md` → **0**.
  - `grep -c "Decision Rubric" runner/prompts/diagnostic.md` → **0** (заголовок удалён полностью).
  - `grep -c "## Diagnostic Heuristics" runner/prompts/diagnostic.md` → **1**.
  - `grep -c "## Anti-pattern" runner/prompts/diagnostic.md` → **1**.
  - `grep -c "ANALYSIS:" runner/prompts/diagnostic.md` → **≥1** (минимум один для Output Format example).
  - `grep -c "LogForTask" runner/git.go` → **≥2** (declaration + impl).
  - `grep -c "LastDiagnosticReason" runner/escalation.go` → **≥3** (struct field + populate в runDiagnosticAndRoute + replacements map).

## Dev Notes

### Принципиальная разница с v2.0 (отвергнуто пользователем)

- **v2.0** хотел «Mandatory progression rules (HIGHEST PRIORITY)» — фиксированная последовательность `rewrite → epic_regen → decompose → smoke_test`, и новый rule 1 «ALREADY EXISTS» с keywords (`already present`, `duplicate`). **Отвергнуто пользователем** как зажимающее Haiku для непредвиденных архитектурных проблем.
- **v3.0 (Story 31-2 — current):** расширяет **фактический контекст** (escalation history, recent commits) + заменяет правила на **аналитические вопросы** + требует **причинный анализ через ANALYSIS field**. Сходимость гарантирует **economic guard** из Story 31-1, не правила в промпте.

### Production verdict trace — рестроспективная проверка фикса

Incident 03:09:43 на codeLearnPlatform: Haiku написала reason «AC is incomplete — task requires removal of duplicate `addContentTypeParser` from import.routes.ts:52». **Уже корректная диагностика** — увидела дубликат, увидела что spec не упоминает удаление, увидела LEARNINGS:354. Проблема была в Decision Rubric с first-match-wins правилами:
- Rule 1: AC is incomplete → `rewrite` ← Haiku сработала здесь.
- Rule 3: Findings point to a conflict → `epic_regen` ← Корректный verdict для этого случая.

В Story 31-2 промпте таблица уровней показывает Haiku что «функционал уже реализован в другом файле» = **уровень плана эпика** → `epic_regen` — **без жёсткой первой строки first-match-wins**. ANALYSIS field вынуждает Haiku явно рассуждать о причинах ДО выбора.

### Свобода повторения verdict'а — ключевая фича

Одно из ключевых требований v3.0 — Haiku должна иметь право **повторить тот же verdict** если есть прогресс. Это явно прописано в секции «Previous Recovery Attempt»: «Возможно нужен тот же verdict ещё раз если он адресовал часть проблемы. Решение — за тобой». Конвергенция гарантируется не запретом повторений, а economic guard'ом из 31-1 (`RecoveryAttempts >= MaxRecoveryAttempts → escalationHalt`).

### Anti-pattern note — почему важен явный

LLM имеют сильный bias на pattern-matching — без явной инструкции рассуждать о причинах модель скатится к keyword triggers даже без жёстких правил в промпте. `## Anti-pattern` секция дает прямое предупреждение «НЕ используй keyword-matching, используй причинный анализ» + список 3 рассуждающих вопросов.

**AC-21 anti-paradox guard:** subtle, но важен. Если в Anti-pattern секции примером привести production-keyword'ы (`already present`, `duplicate`), то Haiku может ассоциировать пример с правилом и применить именно его — paradox: учили не matchить, привели keyword. Пример должен быть абстрактным.

### Conditional rendering invariants

- На **первом** исчерпании задачи `params.LastDiagnosticVerdict==""`, `EscalationHistory=[]`, `RecentCommits=[]` → 3 condition'а false → секции отсутствуют. Прoмпт лаконичный.
- На **втором+** исчерпании одна или несколько секций активируются. Promпт постепенно богатеет fact'ами; Haiku видит memory.
- **Sentinel `<unknown>`** (Story 31-3) — `LastDiagnosticVerdict="<unknown>"` тоже non-empty → `HasPreviousVerdict=true` → секция рендерится с `Last verdict: <unknown>` placeholder'ом. Это намеренно — даже sentinel-state даёт Haiku сигнал «predefined recovery happened но verdict не зафиксирован».

### Defensive copy + clamp для EscalationHistory

`taskEsc.EscalationHistory` это `[]EscalationStep` живущий на heap'е. Если params построен напрямую `params.EscalationHistory = taskEsc.EscalationHistory[lastN:]`, любая дальнейшая мутация taskEsc будет видна params'у — race condition в concurrent scenarios. Defensive copy `append([]EscalationStep(nil), historySlice...)` создаёт новый backing array. **Clamp до 5 events** — защита от unbounded log accumulation в prompt'е (long history could blow context budget).

### Git.LogForTask graceful degradation

При empty repo (no commits yet) или missing repo (broken state), `LogForTask` может вернуть error. **Graceful degradation:** в helper'е возвращаем `recentCommits = []string{}` при error → `HasRecentCommits=false` → секция отсутствует. **Не фейлим диагностику** на отсутствии git history — эта информация nice-to-have, не critical. Лог через `log.Warn` зафиксирует error для post-mortem.

### Format `[task:HASH]` consistency

Existing `r.Git.AutoCommit(ctx, hash)` (см. `git.go:26` interface) и `r.Git.EnsureTaskMarker(ctx, hash)` (`git.go:27`) уже используют tag format `[task:HASH]` где HASH — результат `TaskHash(taskText)` (6-char hex, `runner/preflight.go:34`). `LogForTask` использует **тот же format** через `--fixed-strings --grep='[task:HASH]'`. AC-24.5 integration test верифицирует round-trip.

### Helper composition — `runDiagnosticAndRoute` как single populate point

После Story 31-3 helper `runDiagnosticAndRoute` — **единственное место** где populate'ятся params. Все 3 caller'а (handleExhausted/handleStuck/handleSpinning) get one same params populated через helper. Story 31-2 расширяет helper +4 populate-блока — все 3 caller'а автоматически получат rich context. handleFilterToZero (Variant A из Story 31-3) использует separate `callDiagnosticRouter` который Story 31-2 **тоже** расширяет (либо использует тот же formatter). 

**Drafter рекомендует developer'у:** добавить populate'у в **обоих** helper'ах (`runDiagnosticAndRoute` И `callDiagnosticRouter`) либо — preferable — extract gather-context в shared sub-function вызываемую обоими. Для Story 31-2 minimal scope — populate в `runDiagnosticAndRoute` (3 caller'а), оставить `callDiagnosticRouter` без новых полей (FTZ flow не critical для recovery memory). Future story может унифицировать.

### Helper composition с другими stories

- **Story 31-1** добавила `RecoveryAttempts`, `LastDiagnosticVerdict`, `LastDiagnosticReason` поля в `TaskEscalation`. Story 31-2 их **читает**.
- **Story 31-3** добавила `runDiagnosticAndRoute` helper + sentinel placement. Story 31-2 расширяет helper populate (+4 fields) и template (+5 placeholders + 3 conditional sections).
- **Story 31-4** будет читать `IsEscalatedTier` (уже добавлено Story 31-3) для render `## Diagnostic Tier` секции — независимое расширение promпт'а (не конфликтует с Story 31-2).

## Testing Plan

### Unit tests (~10 functions + 1 git integration)

| Test name | File | Maps to AC |
|---|---|---|
| `TestRunDiagnostic_FirstCall_NoHistory_NoSection` | `runner/escalation_test.go` | AC-15 |
| `TestRunDiagnostic_SecondCall_HasPreviousVerdict_PromptHasFactualHistory` | `runner/escalation_test.go` | AC-16 |
| `TestPrompt_Diagnostic_NoMandatoryProgression` | `runner/prompt_test.go` либо `escalation_test.go` | AC-17 |
| `TestPrompt_Diagnostic_NoFirstMatchWins` | как AC-17 | AC-18 |
| `TestPrompt_Diagnostic_HasHeuristicQuestions` | как AC-17 | AC-19 (scoped count) |
| `TestPrompt_Diagnostic_HasLevelTable` | как AC-17 | AC-20 |
| `TestPrompt_Diagnostic_HasAntiPatternSection` | как AC-17 | AC-21 (with anti-paradox guard) |
| `TestRunDiagnostic_AnalysisFieldParsed` | `runner/escalation_test.go` | AC-22 |
| `TestRunDiagnostic_ParseFormats` | `runner/escalation_test.go` | AC-23 (табличный 6 case'ов) |
| `TestGitClient_LogForTask_ReturnsTaggedCommits` | `runner/git_test.go` | AC-24 (real git) |
| `TestGitClient_AutoCommit_LogForTask_RoundTrip` | `runner/git_test.go` либо integration test file | AC-24.5 |

### Regression / sanity gates

- **All existing diagnostic tests** PASS (parser backward compat: 2-line формат всё ещё работает).
- **Story 31-3 tests** PASS unchanged (helper signature не меняется; только populate расширен).
- **Story 31-1 tests** PASS unchanged (taskEsc fields read-only в Story 31-2).

### Symmetric assertions

- AC-15 / AC-16 — symmetric pair: empty params → no section / populated params → section с factual data.
- AC-17 / AC-18 — anti-rigidity guards: substring count = 0 для всех проблемных substring'ов.
- AC-19 / AC-20 — positive content guards: substring count ≥ N для required content.
- AC-21 — anti-paradox: `Anti-pattern` присутствует, но `already present` — нет.
- AC-22 / AC-23 — parser symmetry: новый формат / старый формат / 6 forma'тов общим табличным.

### Production code claim verification

Reviewer обязан **открыть файлы** и независимо подтвердить (HEAD после patch'а):

1. `grep -n "Decision Rubric" runner/prompts/diagnostic.md` → **0** (полностью удалён).
2. `grep -n "Mandatory progression" runner/prompts/diagnostic.md` → **0**.
3. `grep -n "first-match-wins" runner/prompts/diagnostic.md` → **0**.
4. `grep -n "## Diagnostic Heuristics" runner/prompts/diagnostic.md` → **1**.
5. `grep -n "## Anti-pattern" runner/prompts/diagnostic.md` → **1**.
6. `grep -n "ANALYSIS:" runner/prompts/diagnostic.md` → **≥1** (Output Format example).
7. `grep -n "LogForTask" runner/git.go` → **≥2** (interface + impl).
8. `grep -n "LastDiagnosticReason" runner/escalation.go` → **≥3** (struct field + populate + replacement).
9. `grep -n "EscalationHistory" runner/escalation.go` → **≥4** (existing struct field + new DiagnosticParams field + populate + format helper).
10. `grep -n "HasPreviousVerdict\|HasEscalationHistory\|HasRecentCommits" config/prompt.go` → **3 lines** (3 new bool fields).
11. **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS.

## References

- [Source: docs/epics/epic-31-diagnostic-recovery-stories.md#Story 31-2] — canonical AC-1..AC-25.
- [Source: docs/analysis/2026-04-27-epic31-diagnostic-recovery-design.md] — Final v3.4 design doc (Story 31-2 design + v2.0 rejection rationale).
- [Source: HEAD `5fd360a`] — Story 31-3 final implementation (foundation).
- [Source: docs/sprint-artifacts/31-1-reset-flag-recovery-counter.md] — Story 31-1 spec round 5 final.
- [Source: docs/sprint-artifacts/31-3-stuck-symmetric.md] — Story 31-3 spec round 2 (helper + DiagnosticParams +2 fields).
- [Source: runner/escalation.go:355-364] — DiagnosticParams struct (extension target).
- [Source: runner/escalation.go:184-187] — DiagnosticResult struct (extension target).
- [Source: runner/escalation.go:41-44] — actionRE/reasonRE regex patterns.
- [Source: runner/escalation.go:117-121] — EscalationStep struct.
- [Source: runner/escalation.go:142-160] — TaskEscalation struct (Story 31-1 fields).
- [Source: runner/escalation.go:373-450] — RunDiagnostic body (template build + parser).
- [Source: runner/escalation.go:778-...] — runDiagnosticAndRoute helper (populate point).
- [Source: runner/git.go:19-31] — GitClient interface (extension target).
- [Source: runner/preflight.go:34] — TaskHash function.
- [Source: config/prompt.go:29-62] — TemplateData struct (extension target).
- [Source: runner/prompts/diagnostic.md] — current 70-line prompt (full rewrite scope).
- [Source: .claude/rules/test-templates-review.md] — Template testing patterns (`text/template` `missingkey=error`, conditional paths, full template rewrite implications).
- [Source: .claude/rules/test-assertions-prompt.md] — Prompt assertion patterns (out-of-scope checks, anti-rigidity guards).
- [Source: .claude/rules/code-quality-patterns.md] — DRY constraints, defensive copy, graceful degradation.
- [Source: .claude/rules/test-naming-structure.md] — Test naming convention.
- [Source: CLAUDE.md#Architecture Rules] — Dependency direction, Config parsed once / passed by pointer.
- [Source: memory/feedback_atomic_commits_per_story.md] — Atomic commits + clean-checkout build verification.

### Prerequisites

- **Story 31-1 ОБЯЗАТЕЛЬНО merged** (HEAD `29b1ac7`) — `LastDiagnosticVerdict`, `LastDiagnosticReason`, `RecoveryAttempts` fields в TaskEscalation.
- **Story 31-3 ОБЯЗАТЕЛЬНО merged** (HEAD `00a20bc` + `5fd360a`) — `runDiagnosticAndRoute` helper существует как populate point; `DiagnosticParams.LastDiagnosticVerdict`/`IsEscalatedTier` уже добавлены.
- **Story 31-2 НЕ зависит от Story 31-4** — независимое prompt extension.

### Downstream impact

- **Story 31-4** добавит `## Diagnostic Tier` секцию в prompt + escalation.go logic для model selection. Story 31-2 уже rendered'ит conditional sections в **правильном порядке** (Tier section должна быть **первой** при `IsEscalatedTier=true`, потом Previous Recovery, потом Heuristics) — drafter Story 31-4 будет добавлять Tier section **до** Previous Recovery section.
- **Story 31-2 hand-off для Story 31-4:** `params.IsEscalatedTier` уже передаётся в template (Story 31-3). Story 31-4 добавит `{{- if .IsEscalatedTier }}` conditional + replacements `__MODEL_NAME__`, `__PREVIOUS_MODEL__`.

### Production code change estimate

| Файл | Изменения | Объём |
|---|---|---|
| `runner/escalation.go` | DiagnosticResult +Analysis field; DiagnosticParams +4 fields; analysisRE; parser update; formatEscalationHistory helper; runDiagnosticAndRoute populate +4 fields; RunDiagnostic template+5 placeholders +3 Has* flags | ~+50 строк |
| `runner/git.go` | GitClient interface +1 method; ExecGitClient.LogForTask impl | ~+25 строк |
| `runner/prompts/diagnostic.md` | -10 строк Decision Rubric removal; +80 строк Heuristics + Anti-pattern + 3 conditional sections + Output Format rewrite | ~70 → ~140 строк (full rewrite) |
| `config/prompt.go` | TemplateData +3 bool fields | +5 строк |
| `testutil/mock_git.go` | Mock LogForTask | +10 строк |
| `runner/escalation_test.go` либо `prompt_test.go` | 9 unit tests + 2 git integration tests | ~+250 строк |

**Total estimate:** ~80 строк production (Go) + ~70 строк markdown rewrite + ~250 строк tests.
