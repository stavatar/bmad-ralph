# Tech-Spec: Recursive Decomposition Escalation

**Created:** 2026-04-20
**Status:** Ready for Development
**Sprint branch:** `feat/escalation-decomposition`
**Estimated:** ~22 SP, 5 stories, ~1500 LOC
**Party-mode review:** 2026-04-20 (Winston + Amelia + Murat + Dr. Quinn) — 6 changes applied

---

## Overview

### Problem Statement

Текущая escalation ladder ralph не справляется с "упорными" задачами — задачами большого scope, где reviewer находит новые findings каждый цикл. Канонический кейс: `48732f` на codeLearnPlatform ("Create docker/judge0.conf + nginx.conf + wire docker-compose") — 5 коммитов, 1 час работы, halt после rewrite + epic_regen.

Конкретные недостатки:
1. **`rewrite` и `epic_regen` жёстко привязаны к счётчикам** — epic регенерируется максимум 1 раз за run, после → halt.
2. **Отсутствует механизм уменьшения scope задачи** — rewrite упрощает AC, но не разбивает артефакты.
3. **Нет диагностики причины SPINNING** — ladder применяет rewrite/regen без анализа, рационально ли это для данной задачи.
4. **Halt как конечная точка** — ralph перестаёт быть автономным, оператор вмешивается вручную.

### Solution

Заменить фиксированную `rewrite → epic_regen → halt` ladder на **diagnostic-driven routing**:

```
SPINNING trigger → DiagnosticRouter (AI) → выбирает инструмент:
  ├─ "ambiguous_ac"          → RewriteTask
  ├─ "oversized_task"        → DecomposeTask (новое, рекурсивно depth ≤ 3)
  ├─ "epic_conflict"         → RegenEpic (без лимита на эпик)
  └─ "reviewer_hallucinating" → CrossModelSmokeTest (новое)
```

Ключевые гарантии:
- **Convergence guarantee** — декомпозиция рекурсивно уменьшает scope до атомарного уровня (invariant: `sum(subtask_AC) ≤ 0.8 * parent_AC`, depth ≤ 3, branching ≤ 4).
- **No halt, no skip** — ralph всегда завершает задачу, либо разбивая её, либо разрешая конфликт моделей.
- **Настраиваемая диагностика** — модель-router (Haiku по умолчанию) конфигурируется через `config.yaml`.
- **Рекурсия через тот же механизм** — подзадача после декомпозиции = обычная задача; при SPINNING на ней снова срабатывает диагностик, возможна повторная декомпозиция.

### Scope (In/Out)

**In:**
- `DecomposeTask(ctx, parent, findings, artifacts, depth) ([]Subtask, error)` — новая Haiku-функция
- `decompose.md` промпт с depth-specific правилами (0→1 по файлам, 1→2 по фичам, 2→3 атомарно)
- `InsertSubtasks(tasksFile, lineNum, subtasks []Subtask) error` в scan.go
- `CrossModelSmokeTest(ctx, taskText, codeDiff) (agree bool, err error)` — Opus верифицирует Opus
- Расширение `DiagnosticResult.Action` значениями `"decompose"`, `"epic_regen"`, `"smoke_test"`
- Переписанный `handleSpinning` — diagnostic-driven routing вместо `WasRewritten`-based
- `TaskEscalation` новые поля: `CurrentTaskDepth int`, `DecomposedFrom string`
- Удаление лимита `epicRegenCount[epicID] >= 1`
- Config: `ModelDiagnostic string` (default "claude-haiku-4-5"), `MaxDecomposeDepth int` (default 3), `DecomposeBranchFactor int` (default 4)

**Out:**
- Изменения в executor/reviewer промптах — не трогаем
- `[INCOMPLETE]` skip / human gates — отменено пользователем
- `RewriteTask` остаётся без изменений (только routing меняется)
- Рефакторинг `RunDiagnostic` внутренностей — только расширение result

---

## Context for Development

### Codebase Patterns

**Haiku-prompt functions (референс для DecomposeTask):**
- `RewriteTask` в `runner/escalation.go:248` — прототип: backup → template → session.Execute → parse response
- `RegenEpic` в `runner/escalation.go:190` — прототип без backup
- `RunDiagnostic` в `runner/escalation.go:320` — возвращает typed result

Все три следуют паттерну:
1. `config.TemplateData{...}` с bool-флагами опциональных секций
2. `assembleHaikuPrompt(templatePath, td)` — внутренний хелпер
3. `session.Execute(ctx, cfg, prompt, cfg.ModelXxx, opts)` — модель из config
4. Парсинг текстового response через regex/structured markers

**Injectable function fields pattern (для тестирования):**
- `Runner` struct имеет `RewriteTaskFn`, `RegenEpicFn`, `RunDiagnosticFn` — nil = real implementation
- Новое: `DecomposeTaskFn`, `CrossModelSmokeTestFn`

**Escalation state persistence:**
- `TaskEscalation` сериализуется в `.ralph/escalation-state.json`
- Поля с `json:"-"` не сохраняются (runtime-only, теряются при crash)
- **CurrentTaskDepth и DecomposedFrom — оба `json:"-"`** чтобы crash-recovery не путался (restart = начинаем с depth=0 если возможно)

**Sprint-tasks.md manipulation:**
- `ReplaceTaskByLine(tasksFile, lineNum, newText)` — заменяет задачу (существует)
- `InsertTaskBefore(tasksFile, beforeTask, newTask)` — вставляет одну задачу
- **Новое `InsertSubtasks`** — заменяет + вставляет N подзадач атомарно

### Files to Reference

| Файл | Роль |
|------|------|
| `runner/escalation.go` | handleSpinning, handleRewrite, handleEpicRegen, RunDiagnostic, RewriteTask, RegenEpic, DiagnosticResult |
| `runner/scan.go` | ReplaceTaskByLine, InsertTaskBefore, TaskEntry, ScanTasks |
| `runner/runner.go` | Runner struct (Fn injections), TaskEscalation init in execute() |
| `runner/prompts/diagnostic.md` | текущий промпт Haiku-диагностика (расширим) |
| `runner/prompts/rewrite.md` | референс структуры промпта |
| `runner/prompts/regen-epic.md` | референс с расширенным контекстом (FileTree, DirtyFiles) |
| `config/config.go` | ModelExecute/ModelReview pattern, Validate() |
| `session/session.go` | session.Execute API |

### Technical Decisions

**D1: DiagnosticRouter vs сохранение фиксированной ladder**
Принято: **diagnostic-driven**. Обоснование: разные причины SPINNING требуют разных ответов (AC ambiguous ≠ task oversized ≠ epic conflict). Haiku-анализ дешев (~$0.003/call), быстр (~2s), и уже интегрирован.

**D2: Модель для CrossModelSmokeTest**
Принято: **использовать тот же Opus что делал execute**. Обоснование: это "второе мнение" от авторитетной модели. Haiku для smoke test недостаточно — его "clean" не даст trust.

**D3: Лимит рекурсии — 3**
Принято: **MaxDecomposeDepth = 3, настраиваемо**. Обоснование: теоретически depth=3 × branching=4 = 64 листовых подзадач (реалистично 6-10). Depth > 3 = подзадачи становятся тривиальными (1 строка), декомпозировать дальше нет смысла.

**D4: Удаление epicRegenCount лимита**
Принято: **убрать лимит полностью**. Обоснование: с diagnostic-driven routing epic_regen будет вызван только когда диагностик явно считает это правильным ответом. "Бесконечный regen" предотвращён тем что rewrite/decompose — альтернативы, и router не будет зацикливаться.

**D5: Идемпотентность при crash во время decompose**
Принято: **DecomposedFrom marker в тексте подзадачи**. При restart ralph видит подзадачи в sprint-tasks.md, понимает что декомпозиция уже произошла, не повторяет. CurrentTaskDepth теряется (json:"-"), но это OK — новая задача просто обработается с depth=0.

**D6: Валидация invariants**
Принято: **hard-fail при нарушении инвариантов**. Если Haiku выдал подзадачи суммарно длиннее parent — retry с более строгим промптом. Если invariant нарушен 2 раза подряд — fallback на epic_regen.

---

## Implementation Plan

### Tasks

- [ ] **D.1:** DecomposeTask primitive + decompose.md prompt + invariants validation (5 SP)
- [ ] **D.2:** InsertSubtasks + TaskEscalation extension + handleSpinning rewrite (5 SP)
- [ ] **D.3:** DiagnosticRouter extension + config ModelDiagnostic field (4 SP)
- [ ] **D.4:** CrossModelSmokeTest + handleSmokeTest integration (3 SP)
- [ ] **D.5:** Integration tests на real BMAD fixture + property/determinism/atomic-write guards + epic regen limit removal (5 SP)

### Acceptance Criteria

#### D.1 — DecomposeTask primitive

**AC-D1.1:** `DecomposeTask(ctx, cfg, params DecomposeParams) ([]Subtask, error)` возвращает 2-4 подзадачи из одной parent. Haiku вызывается с промптом из embedded `decompose.md`, модель `cfg.ModelDiagnostic`.

**AC-D1.2:** `DecomposeParams` содержит: `ParentTaskText string`, `ParentAC []string`, `RecentFindings []Finding`, `Artifacts []string` (список изменённых файлов), `Depth int`, `VerifyOutput, Learnings, FileTree string` (optional, как в Rewrite/Regen).

**AC-D1.3:** Промпт `decompose.md` имеет 3 depth-specific секции: `{{if eq .Depth 1}}по файлам{{end}}`, `{{if eq .Depth 2}}по feature-slots{{end}}`, `{{if eq .Depth 3}}атомарно (1 функция / 1 параметр){{end}}`.

**AC-D1.4:** Invariant validator `ValidateDecomposition(parent, subtasks)`:
- `len(subtasks) >= 2 && len(subtasks) <= cfg.DecomposeBranchFactor`
- `sum(len(subtask.AC)) <= 0.8 * len(parent.AC)` (substring length, не LLM-оценка)
- каждая subtask.Text непустая, не содержит newline
- возвращает `ErrInvariantViolation` с описанием нарушения

**AC-D1.5:** Retry на invariant violation — 1 попытка с более строгим промптом (добавлено "STRICT: subtasks MUST sum to ≤ 80% of parent AC length"). Если повторно fail → возвращает error (caller делает fallback на epic_regen).

**AC-D1.6:** При `Depth > MaxDecomposeDepth` — немедленный error без Haiku вызова.

**AC-D1.7:** Config defaults: `MaxDecomposeDepth=3`, `DecomposeBranchFactor=4`. Validate отклоняет `<1` или `>5` для branching, `<1` или `>5` для depth.

**AC-D1.8:** `ModelDiagnostic string` поле в Config, default `"claude-haiku-4-5"`, используется RunDiagnostic + DecomposeTask.

#### D.2 — InsertSubtasks + handleSpinning rewrite

**AC-D2.1:** `InsertSubtasks(tasksFile string, parentLineNum int, subtasks []Subtask) error` в scan.go:
- Удаляет parent на `parentLineNum` (через existing ReplaceTaskByLine pattern)
- Вставляет subtasks последовательно на место parent, сохраняя отступ
- Каждая подзадача: `- [ ] [DECOMPOSED from <sha256_hex_12>] <subtask.Text>` (маркер для crash-recovery; hash — первые 12 hex-символов sha256 parent.Text, безопасно для markdown)
- **Атомарная запись через temp-file-then-rename**: `os.WriteFile(tasksFile + ".tmp", ...)` → `os.Rename(tmpPath, tasksFile)`. Защита от partial write при kill/crash mid-write.

**AC-D2.2:** TaskEscalation расширен: `CurrentTaskDepth int \`json:"-"\``, `DecomposedFrom string \`json:"-"\``. Оба поля инициализируются в runner.go execute() loop из TaskEntry (новое поле `Depth int` в TaskEntry, парсится из `[DECOMPOSED from XXX]` маркера).

**AC-D2.3:** Новое поле `TaskEntry.Depth int` + парсинг маркера `[DECOMPOSED from HASH]` в ScanTasks. Корневая задача без маркера = Depth=0.

**AC-D2.4:** `handleSpinning` полностью переписан:
```go
func (r *Runner) handleSpinning(ctx, taskEsc) (escalationAction, error) {
    diag, err := r.callDiagnosticRouter(ctx, taskEsc)
    if err != nil {
        r.logger().Warn("[escalation] diagnostic router failed, defaulting to decompose", "error", err.Error())
        return r.handleDecompose(ctx, taskEsc)
    }
    switch diag.Action {
    case "rewrite": return r.handleRewrite(ctx, taskEsc)
    case "decompose": return r.handleDecompose(ctx, taskEsc)
    case "epic_regen": return r.handleEpicRegen(ctx, taskEsc)
    case "smoke_test": return r.handleSmokeTest(ctx, taskEsc)
    default:
        // MUST log — silent fallthrough hides misconfigured diagnostic.md
        r.logger().Warn("[escalation] unknown diagnostic verdict, defaulting to decompose", "verdict", diag.Action, "reason", diag.Reason)
        return r.handleDecompose(ctx, taskEsc)
    }
}
```
Default branch **обязателен с log.Warn** — silent fallthrough скрывает проблемы в diagnostic.md rubric.

**AC-D2.5:** `handleDecompose(ctx, taskEsc)` — новый handler:
- Если `taskEsc.CurrentTaskDepth >= cfg.MaxDecomposeDepth` → fallback на `handleSmokeTest`
- Вызывает DecomposeTask → на error → fallback на handleEpicRegen
- Вызывает InsertSubtasks на success
- Возвращает `escalationRetry` (продолжаем wave с первой подзадачей)

**AC-D2.6:** Удаление `WasRewritten`-based routing. Поле `WasRewritten` остаётся в struct (для истории escalation), но `handleSpinning` его не читает.

**AC-D2.7:** `Runner.DecomposeTaskFn` и `Runner.InsertSubtasksFn` injectable для тестов.

#### D.3 — DiagnosticRouter extension

**AC-D3.1:** `DiagnosticResult.Action` расширен — допустимые значения: `"continue"`, `"rewrite"`, `"prerequisite"` (существующие) + **`"decompose"`, `"epic_regen"`, `"smoke_test"`** (новые).

**AC-D3.2:** Промпт `diagnostic.md` расширен секцией "Decision rubric":
- AC неполный/двусмысленный, executor не может понять цель → `"rewrite"`
- Задача покрывает 2+ независимых артефакта / findings накапливаются каждый цикл → `"decompose"`
- Findings указывают на конфликт с другими задачами эпика / ожидаемый файл уже изменён другой задачей → `"epic_regen"`
- Findings повторяются текстуально (hallucination) / reviewer противоречит сам себе → `"smoke_test"`

**AC-D3.3:** Default fallback при unparseable response: `"decompose"` (было `"rewrite"`). Обоснование: decompose — единственный с convergence guarantee.

**AC-D3.4:** `RunDiagnostic` использует `cfg.ModelDiagnostic` (добавлено в D.1). Существующий `cfg.ModelRewrite`/`ModelDiagnostic` legacy fallback сохраняется до Story D.5.

**AC-D3.5:** `callDiagnosticRouter` — новая wrapper-функция в escalation.go, вызывает RunDiagnostic с построенными DiagnosticParams (включая findings из review-findings.md).

#### D.4 — CrossModelSmokeTest

**AC-D4.1:** `CrossModelSmokeTest(ctx, cfg, params SmokeTestParams) (*SmokeTestResult, error)` в escalation.go:
- Использует `cfg.ModelExecute` (тот же Opus что делал код)
- Промпт `smoke-test.md` просит модель перечитать свой последний коммит и verdict: "agree with reviewer findings" или "findings are hallucinations"
- Response parsed: `Verdict string ("agree"|"disagree")`, `Reason string`

**AC-D4.2:** `SmokeTestParams`: `TaskText`, `CommitSHA`, `Findings []Finding`, `DiffOutput string` (git show).

**AC-D4.3:** `handleSmokeTest(ctx, taskEsc)` — новый handler:
- Вызывает CrossModelSmokeTest
- Если `Verdict=="disagree"` → логирует disagreement в `.ralph/reviewer-disagreements.md` (telemetry), принимает задачу как clean (возвращает `escalationSkipFindings`)
- Если `Verdict=="agree"` → findings подтверждены, fallback на handleDecompose

**AC-D4.4:** `.ralph/reviewer-disagreements.md` формат append-only, одна запись на SPINNING event: timestamp, task, SHA, findings summary, smoke test verdict + reason.

**AC-D4.5:** `Runner.CrossModelSmokeTestFn` injectable.

#### D.5 — Integration tests + epic_regen limit removal

**AC-D5.1:** Удалить `epicRegenCount` map и проверку `>=1` в `handleEpicRegen`. Ralph может регенерировать эпик многократно за run.

**AC-D5.2:** Заменить тесты на epic_regen limit: `TestHandleEpicRegen_NoLimit` — вызов дважды подряд на том же эпике → оба успешны.

**AC-D5.3:** `TestHandleSpinning_DiagnosticRouting` — таблица с 4 вердиктами диагностика × проверка routing:
| Verdict | Expected handler call |
|---|---|
| `rewrite` | handleRewrite |
| `decompose` | handleDecompose |
| `epic_regen` | handleEpicRegen |
| `smoke_test` | handleSmokeTest |

**AC-D5.4:** `TestHandleDecompose_RecursiveOnBMADFixture` — realistic BMAD sprint-tasks.md fixture. Симулирует SPINNING на задаче с 2 файлами, ожидает 2-4 подзадачи после decompose.

**AC-D5.5:** `TestHandleDecompose_DepthLimitEscalatesToSmokeTest` — TaskEscalation.CurrentTaskDepth=3 + SPINNING → handleDecompose fallback на handleSmokeTest (не DecomposeTask).

**AC-D5.6:** `TestDecomposeTask_InvariantViolation_RetriesOnce` — первый Haiku response нарушает invariant (суммарная AC > 80%), retry с строгим промптом → success.

**AC-D5.7:** `TestDecomposeTask_InvariantViolation_FallsBack` — оба Haiku responses нарушают invariant → DecomposeTask возвращает error → handleDecompose делает fallback на handleEpicRegen.

**AC-D5.8:** `TestCrossModelSmokeTest_DisagreeAcceptsTask` — smoke test возвращает `disagree` → задача принята как clean, запись в reviewer-disagreements.md.

**AC-D5.8b:** `TestCrossModelSmokeTest_AgreeConfirmsFindings` (mirror для AC-D5.8) — smoke test возвращает `agree` → findings подтверждены, handleSmokeTest делает fallback на handleDecompose. Запись в reviewer-disagreements.md содержит `Verdict=agree`. Обязательное зеркало negative path — без него coverage асимметричен.

**AC-D5.9:** `TestInsertSubtasks_PreservesIndent` — подзадачи наследуют отступ parent (2sp / 4sp / tab).

**AC-D5.10:** `TestInsertSubtasks_DecomposedMarker` — подзадачи содержат `[DECOMPOSED from <sha256_hex_12>]` маркер; при последующем ScanTasks → `TaskEntry.Depth = parent.Depth + 1`. Hash — детерминированный sha256 от parent.Text[:12].

**AC-D5.11:** `TestDecomposeTask_PropertyFilesPreserved` — property-based test: для любой parent-задачи упоминающей набор файлов `{f1, f2, f3}`, объединение `subtask.Artifacts` после декомпозиции = `{f1, f2, f3}` (никакой файл не потерян, никакой лишний не добавлен). Реализуется через детерминированный mock DecomposeTaskFn возвращающий подзадачи с явно заданным Artifacts-множеством; property проверяется на 5+ parent-fixtures.

**AC-D5.12:** `TestDiagnosticRouter_Deterministic` — 3 вызова RunDiagnostic с идентичными DiagnosticParams → все 3 возвращают идентичный `Action`. Требует `temperature=0` в промпте `diagnostic.md` (явная инструкция "respond deterministically"). Проверяет что routing не flappy между runs.

**AC-D5.13:** `TestInsertSubtasks_AtomicWrite_CrashSafety` — симуляция crash mid-write: mock FileSystem.WriteFile возвращает ошибку на `.tmp` файл → исходный sprint-tasks.md не изменён (parent не удалён, подзадачи не вставлены). После reboot ScanTasks возвращает тот же набор задач что до вызова InsertSubtasks.

---

## Additional Context

### Dependencies

**Существующий код (не меняем, используем):**
- `session.Execute` — вызов Claude CLI
- `config.TemplateData`, `config.AssembleHaikuPrompt` — шаблонизация промптов
- `runner.ReplaceTaskByLine` — замена задачи по номеру строки
- `runner.findings.NumberedFindings` — структура findings для диагностика

**Изменения в существующем (breaking):**
- `runner/escalation.go:handleSpinning` — полностью переписан (D.2)
- `runner/escalation.go:handleEpicRegen` — удаление epicRegenCount (D.5)
- `runner/escalation.go:DiagnosticResult.Action` — расширение допустимых значений (D.3)
- `runner/prompts/diagnostic.md` — новая секция "Decision rubric" (D.3)
- `runner/scan.go:TaskEntry` — новое поле `Depth int` (D.2)
- `runner/scan.go:ScanTasks` — парсинг `[DECOMPOSED from ...]` маркера (D.2)
- `config/config.go` — новые поля `ModelDiagnostic`, `MaxDecomposeDepth`, `DecomposeBranchFactor` (D.1)

### Testing Strategy

**Unit tests (table-driven, per AC):**
- `runner/decompose_test.go` **(new)** — DecomposeTask happy path, invariant violations, depth limit, retry logic (~250 LOC)
- `runner/escalation_test.go` — handleSpinning routing table, handleDecompose fallback paths, handleSmokeTest (~300 LOC addition)
- `runner/scan_test.go` — InsertSubtasks indent preservation, marker parsing, Depth field (~120 LOC addition)
- `config/config_test.go` — ModelDiagnostic default, MaxDecomposeDepth validation, DecomposeBranchFactor validation (~80 LOC)

**Integration tests:**
- `runner/runner_decompose_integration_test.go` **(new)** — realistic BMAD fixture с SPINNING → decompose → recursive → ожидание atomic subtasks (~200 LOC)

**Mock fixtures:**
- `runner/testdata/bmad-sprint-tasks-with-docker-compose.md` — fixture симулирующий задачу типа 48732f
- Mock `DecomposeTaskFn` в test_helpers_test.go — возвращает детерминированные подзадачи

**Manual smoke test после D.5:**
1. Build ralph с изменениями
2. На `E:/Projects/codeLearnPlatform` удалить `.ralph/escalation-halt.json`
3. Запустить ralph на halt'нутой задаче 48732f
4. Ожидаемое: SPINNING → diagnostic verdict `"decompose"` → 3 подзадачи (judge0.conf, nginx.conf, wire в compose) → каждая выполняется отдельно → wave завершается без halt

### Notes

**Migration strategy:**
- Существующий `.ralph/escalation-state.json` формат совместим (новые поля `json:"-"`)
- Существующие тесты `TestHandleSpinning_Routing` (WasRewritten-based) — нужно обновить или удалить в D.2
- `WasRewritten` поле остаётся в TaskEscalation, но только для логирования EscalationHistory — не влияет на routing

**Out-of-scope для этого спринта (потенциальные future stories):**
- LLM-генерация промптов execute/review с учётом "я декомпозированная подзадача" — сейчас подзадачи получают тот же execute-промпт что обычные задачи
- Depth limit > 3 для legacy проектов — пока hardcoded upper bound 5 в Validate
- Учёт cost декомпозиции в RunMetrics — отдельный metrics story

**Risks:**
- **Haiku может систематически выдавать "decompose" для всех SPINNING** — если случится, ralph будет декомпозировать до атомарного уровня даже когда проблема в AC. Mitigation: telemetry в reviewer-disagreements.md + первые 2 реальных прогона смотрим вручную, корректируем rubric в diagnostic.md.
- **Cross-model smoke test: Opus соглашается сам с собой (confirmation bias)** — модель проверяет собственный код, может защищать. Mitigation: явная формулировка в smoke-test.md "adopt adversarial mindset, prefer finding bugs over clearing code".
- **Decomposition разбивает логически связанный код** — promt explicitly запрещает разбивать параметры одного файла на разные подзадачи.
- **Cost**: worst case 3 decompose × 4 subtasks × Haiku + 1 smoke test × Opus = ~$0.05/SPINNING event. Приемлемо.

**Rollback plan:**
- Все изменения на ветке `feat/escalation-decomposition`
- `revert` commits D.1-D.5 → возврат к текущей ladder
- Если D.5 integration tests fail на smoke — можно оставить D.1-D.3 (decompose primitive), откатить только D.4 (smoke test)

---

## Story Execution Order

1. **D.1** (5 SP) — DecomposeTask primitive с промптом и invariants. Без интеграции — только функция.
2. **D.2** (5 SP) — InsertSubtasks + handleSpinning rewrite. **Ломает существующие тесты handleSpinning_Routing** — обновление в том же PR.
3. **D.3** (4 SP) — DiagnosticRouter extension. Зависит от D.2 (handleSpinning вызывает router).
4. **D.4** (3 SP) — CrossModelSmokeTest. Зависит от D.3 (router должен знать про `smoke_test`).
5. **D.5** (3 SP) — Integration tests + epicRegen limit removal. Финализация.

**Critical path:** D.1 → D.2 → D.3 → D.4 → D.5. Параллелизация невозможна — каждая story зависит от предыдущей.

**PR strategy:** один PR с 5 коммитами (по story), или 5 мелких PR. Рекомендация: **один PR** — изменения тесно связаны, ревьюер увидит полную картину.

---

## Party-Mode Review Log (2026-04-20)

Агенты Winston (Architect), Amelia (Dev), Murat (Test Architect), Dr. Quinn (Problem Solver) провели review спека. Применённые изменения:

| Change | Origin | Applied to |
|---|---|---|
| Default branch в handleSpinning switch с log.Warn | Amelia | AC-D2.4 |
| Temp-file-then-rename для atomic write в InsertSubtasks | Amelia | AC-D2.1 |
| SHA256 hex-12 для DECOMPOSED marker hash | Amelia | AC-D2.1, AC-D5.10 |
| Mirror test для smoke test agree path | Murat | AC-D5.8b |
| Property-based test: файлы сохранены после декомпозиции | Murat | AC-D5.11 |
| Determinism guard для DiagnosticRouter (temperature=0) | Murat | AC-D5.12 |
| Atomic write crash safety test | Amelia | AC-D5.13 |

**Hypothesis опровергнута:** Dr. Quinn предположил что проблема в накоплении findings в review-findings.md между cycles → Amelia проверила код (`runner/runner.go:~1550`) → findings write overrides, not appends. D.4 (CrossModelSmokeTest) подтверждена в scope.

**SP update:** D.5 bumped 3→5 SP (added 4 new ACs); total sprint 20→22 SP.
