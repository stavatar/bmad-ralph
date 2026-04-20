# GAP-анализ: FP-классификация в review pipeline

**Дата:** 2026-03-10
**Источник:** `docs/research/fp-classification-universal.md`
**Затрагиваемые файлы:**
- `runner/prompts/review.md` (оркестратор)
- `runner/prompts/agents/quality.md`
- `runner/prompts/agents/implementation.md`
- `runner/prompts/agents/simplification.md`
- `runner/prompts/agents/design-principles.md`
- `runner/prompts/agents/test-coverage.md`

---

## Сводка

| # | Изменение | Приоритет | Effort | Затрагиваемые секции review.md | Конфликты | Зависимости |
|---|-----------|-----------|--------|-------------------------------|-----------|-------------|
| 1 | Structured Verification Checklist | P0 | Средний | Verification (стр. 44-57) | Нет | — |
| 2 | Few-shot exemplars | P0 | Низкий | Новая секция после Verification | Нет | После #1 |
| 3 | Default bias CONFIRMED | P0 | Минимальный | Verification (стр. 52-54) | Нет | После #1 |
| 4 | Scope-decoupled verification | P0 | Минимальный | Verification (стр. 50-51) | Потенциально с implementation agent | После #1 |
| 5 | Anti-pattern catalog | P1 | Низкий | Новая секция после Verification | Нет | После #1, #4 |
| 6 | Counterfactual question | P1 | Минимальный | Внутри #1 (Check 5) | Нет | Часть #1 |
| 7 | Scope guard усиление в суб-агентах | P2 | Низкий | 5 файлов agents/ | Нет | Независимо |
| 8 | FP feedback loop | P3 | Средний | Новая секция + внешний файл | Нет | После #1-#6 |

---

## Изменение 1 (P0): Structured Verification Checklist

### Текущее состояние

`review.md`, секция `## Verification` (строки 43-57):
```
## Verification

After all sub-agents report, you MUST verify EACH finding independently.

For every finding reported by a sub-agent:
1. Read the actual source code at the location cited by the finding
2. Check whether the claimed issue actually exists in the code
3. Determine if the issue is a real problem or a false alarm

Classify each finding as exactly one of:
- **CONFIRMED** — the issue is verified to exist in the code and is a real problem
- **FALSE POSITIVE** — the issue does not actually exist, or is not a problem in context

Every finding MUST be classified. Do not skip verification for any finding.
```

### Что меняется

Полная замена секции `## Verification` на двухфазный протокол:

**Phase A — Deterministic Checks (3 проверки):**
1. Existence: код по указанному адресу существует?
2. Scope: код изменён в текущем diff?
3. Uniqueness: finding не дублирует другой?

**Phase B — Judgment Checks (2 проверки):**
4. Technical Accuracy: finding корректно описывает проблему?
5. Counterfactual Impact: что произойдёт при игнорировании?

**Classification Rule:** UNCERTAIN defaults to CONFIRMED.

### Совместимость

- **Severity Assignment (стр. 62-69)**: совместимо. Check 5 предлагает severity mapping (HIGH/MEDIUM/LOW), который совпадает с текущими уровнями CRITICAL/HIGH/MEDIUM/LOW. Но формулировка Check 5 использует 3 уровня (HIGH/MEDIUM/LOW), а текущая секция — 4 уровня (CRITICAL/HIGH/MEDIUM/LOW). Необходимо привести в соответствие: либо Check 5 использует 4 уровня текущей системы, либо severity mapping адаптируется.
- **False Positive Exclusion (стр. 73-78)**: совместимо, не требует изменений.
- **Finding Structure (стр. 82-91)**: совместимо.
- **Clean Review Handling (стр. 95-108)**: совместимо.
- **Findings Write (стр. 112-133)**: совместимо.
- **Prompt Invariants (стр. 172-177)**: совместимо.

### Конфликты

Нет прямых конфликтов. Замена является расширением текущей логики (3 шага -> 5 checks), а не противоречием.

### Риски

1. **Увеличение длины промпта**: ~50 строк вместо ~15. Увеличивает context window usage оркестратора. При текущем бюджете (review prompt целиком ~177 строк) это увеличение на ~20%, что приемлемо.
2. **Complexity paradox**: исследование [14] показывает, что detailed prompts увеличивают misjudgment. Но checklist-формат (конкретные PASS/FAIL) отличается от CoT-стиля — это structured criteria, не chain-of-thought рассуждения.
3. **Early termination risk**: "Stop at the first FAIL" может подавить findings с multiple issues, если первая проверка ошибочна. Минимальный риск, т.к. Phase A checks детерминированные.

### Зависимости

Нет входных зависимостей. Изменения 2, 3, 4, 5, 6 логически зависят от этого изменения (встраиваются в новую структуру).

---

## Изменение 2 (P0): Few-shot exemplars

### Текущее состояние

В `review.md` нет примеров верификации. Оркестратор определяет TP/FP без calibration.

### Что меняется

Новая секция `### Examples` внутри или сразу после `## Verification`, содержащая 4 language-agnostic примера:
1. CONFIRMED (bug в новом коде)
2. FALSE POSITIVE (scope violation)
3. FALSE POSITIVE (mischaracterization)
4. UNCERTAIN -> CONFIRMED (default bias)

### Совместимость

- **Finding Structure**: примеры используют 4-field формат (WHAT/WHERE/WHY/HOW), согласованный с текущим Finding Structure.
- **Severity Assignment**: примеры используют severity labels, согласованные с текущими.
- **Language-agnosticism**: примеры используют `source_file.ext`, `tests/module_test.ext`, `engine/pool.ext` — универсальные placeholder'ы. Не привязаны к конкретному языку.

### Конфликты

Нет. Примеры добавляются как новая секция, не модифицируют существующие.

### Риски

1. **Token cost**: ~30 строк. Увеличивает prompt, но few-shot — наиболее cost-effective техника по исследованию [6] (93-94% accuracy).
2. **Anchoring bias**: примеры могут якорить LLM к конкретным паттернам. Митигация: 4 примера покрывают разные сценарии (TP, FP-scope, FP-accuracy, UNCERTAIN).

### Зависимости

Зависит от #1 (Structured Verification Checklist) — примеры ссылаются на Checks 1-5.

---

## Изменение 3 (P0): Default bias CONFIRMED

### Текущее состояние

`review.md`, строки 52-54:
```
Classify each finding as exactly one of:
- **CONFIRMED** — the issue is verified to exist in the code and is a real problem
- **FALSE POSITIVE** — the issue does not actually exist, or is not a problem in context
```

Нет explicit bias. При неуверенности LLM дефолтится к FP (модель "осторожничает"), что является основной системной причиной потери 75-80% findings.

### Что меняется

Добавление explicit правила:
```
CRITICAL: When uncertain about Check 4 or Check 5, classify as
CONFIRMED, not FALSE POSITIVE. A real finding lost to false
classification is unrecoverable. An over-reported finding
will be filtered in the next review cycle.
```

### Совместимость

- **Clean Review Handling**: если default bias увеличит количество CONFIRMED findings, clean reviews станут реже. Это ожидаемое поведение — больше findings = больше итераций fix/review.
- **MaxFindings budget** (IncrementalDiff, стр. 20): `Найди НЕ БОЛЕЕ {{.MaxFindings}} самых важных замечаний. Приоритизируй по severity.` Если CONFIRMED findings увеличиваются, budget ограничивает output. Совместимо.
- **Knowledge Extraction**: больше CONFIRMED = больше lessons в LEARNINGS.md. Приемлемо.

### Конфликты

**Потенциальный конфликт с budget**: при MaxFindings=5 и 10 CONFIRMED findings, 5 будут отброшены по budget. Это нормальное поведение (budget приоритизирует по severity), но может создать проблему: LOW findings, которые раньше были FP, теперь CONFIRMED, но обрезаны budget'ом. Реальный impact минимален — budget сохраняет HIGH/MEDIUM findings.

### Риски

1. **False positive inflation**: default CONFIRMED может увеличить шум. Митигация: Phase A deterministic checks отсекают очевидные FP до LLM-суждения.
2. **Review cycles inflation**: больше findings = больше fix/review циклов = больше token consumption. Митигация: severity budget (MaxFindings) ограничивает количество, а severity filtering (MinSeverityLabel) отсекает LOW.

### Зависимости

Зависит от #1 — правило "uncertain about Check 4 or Check 5" ссылается на checks из нового протокола.

---

## Изменение 4 (P0): Scope-decoupled verification

### Текущее состояние

`review.md`, строка 50-51:
```
3. Determine if the issue is a real problem or a false alarm
```

Формулировка "is a real problem" неявно привязывает верификацию к acceptance criteria. Оркестратор, зная AC из `__TASK_CONTENT__`, подсознательно проверяет findings на соответствие AC, отбраковывая реальные bugs как "не относящиеся к задаче".

### Что меняется

Explicit statement:
```
A finding is NOT false positive just because it is unrelated to
acceptance criteria. Bugs, error handling gaps, and design violations
are real problems regardless of task requirements.
```

### Совместимость

- **Implementation agent scope**: `implementation.md` явно ограничивает свой scope: "verify that code changes fully satisfy the story's acceptance criteria" (строка 3). Scope-decoupled verification не противоречит — это правило для оркестратора при верификации findings от ВСЕХ агентов.
- **Task content injection**: `__TASK_CONTENT__` (строка 6 review.md) содержит AC. Scope-decoupled verification не удаляет AC из контекста, а меняет их роль: AC определяет scope implementation agent'а, но НЕ определяет TP/FP для quality, simplification, design-principles, test-coverage agents.

### Конфликты

**Потенциальный конфликт с implementation agent**: implementation agent по определению оценивает AC compliance. Его findings, по определению, привязаны к AC. Scope-decoupled verification не должно отменять эту привязку для implementation agent'а. Формулировка должна уточнять: "findings от quality, simplification, design-principles, test-coverage agents оцениваются по технической корректности, НЕ по AC. Findings от implementation agent'а оцениваются по AC compliance."

Но такая agent-specific формулировка относится к Изменению из паттерна 6.4 (Agent-Specialized Verification), которое НЕ входит в 8 рекомендуемых изменений. Текущая формулировка "bugs are bugs regardless of task requirements" достаточно нейтральна — она не говорит "ignore AC for implementation findings", а говорит "bugs are real regardless of AC". Implementation findings про "AC not met" — это не bugs, это compliance gaps, и формулировка их не затрагивает.

### Риски

1. **Scope creep в findings**: без привязки к AC оркестратор может начать подтверждать findings о pre-existing коде. Митигация: Check 2 (Scope) в Structured Checklist уже фильтрует pre-existing код.
2. **Inconsistency с implementation agent**: implementation agent выдаёт "AC X not met" findings. Если оркестратор применяет scope-decoupled мышление, он может ошибочно отнести AC-gap finding к "не привязан к AC → тоже TP". Это не проблема, т.к. AC-gap finding по определению привязан к AC.

### Зависимости

Зависит от #1 — scope check (Check 2) в structured checklist — детерминированная проверка, которая заменяет неявную AC-привязку.

---

## Изменение 5 (P1): Anti-pattern catalog

### Текущее состояние

В `review.md` нет explicit negative examples (что НЕ является FP). Нет и positive examples (что IS FP).

### Что меняется

Новая секция или подсекция внутри Verification:

```
DO NOT classify as FALSE POSITIVE if:
- Finding is about code that IS in the diff (even if unrelated to AC)
- Finding is about missing error handling in new code
- Finding is about doc comment that does not match actual behavior
- Finding is about duplication between files modified in the diff
- Finding is about missing test for newly added functionality

VALID FALSE POSITIVE only if:
- Cited file or line does not exist (hallucination)
- Code at cited location was NOT modified in the diff
- Finding duplicates another finding from the same agent
- Problem is already fixed elsewhere in the diff
- Finding mischaracterizes what the code actually does
```

### Совместимость

- **False Positive Exclusion (стр. 73-78)**: текущая секция говорит "FALSE POSITIVE findings MUST NOT appear in review-findings.md". Anti-pattern catalog дополняет, не противоречит.
- **Sub-agent OUT-OF-SCOPE**: каждый суб-агент имеет OUT-OF-SCOPE секцию. Anti-pattern catalog работает на уровне оркестратора, не на уровне суб-агентов. Нет конфликта.
- **Scope guards в суб-агентах**: "Review ONLY the diff" (строка 27 quality.md и аналогичные) — совпадает с VALID FP критерием "Code at cited location was NOT modified in the diff".

### Конфликты

**"Finding is about missing test for newly added functionality"** — это scope test-coverage agent'а. Anti-pattern говорит "не отбраковывай как FP", что корректно. Но если test-coverage agent неправильно определил "newly added" (код pre-existing), anti-pattern может помешать FP-классификации. Митигация: Check 2 (Scope) в structured checklist первичен.

### Риски

1. **List anchoring**: LLM может воспринять DO NOT / ONLY IF списки как исчерпывающие. Если реальный FP-паттерн не в списке, LLM может не классифицировать как FP. Митигация: формулировка "only if" не является "only and exclusively if".
2. **Prompts length**: ~15 строк. Допустимо.

### Зависимости

Зависит от #1 (anti-pattern ссылается на checks) и #4 (scope-decoupled — "even if unrelated to AC").

---

## Изменение 6 (P1): Counterfactual question

### Текущее состояние

`review.md` не содержит counterfactual reasoning. Шаг 3: "Determine if the issue is a real problem or a false alarm" — абстрактный бинарный вопрос.

### Что меняется

Check 5 в Structured Verification Checklist:
```
**Check 5: Counterfactual Impact**
If this finding is ignored, what is the consequence?
- Bug, crash, data loss, security risk → CONFIRMED (severity HIGH)
- Maintainability degradation, DRY/SRP violation → CONFIRMED (severity MEDIUM)
- Minor readability or style improvement → CONFIRMED (severity LOW)
- No practical consequence → FALSE POSITIVE
```

### Совместимость

- **Severity Assignment**: counterfactual impact mapping (HIGH/MEDIUM/LOW) совпадает с текущей severity system. Но текущая система имеет 4 уровня (CRITICAL/HIGH/MEDIUM/LOW), а counterfactual mapping — 3 + FP. Необходимо добавить CRITICAL в mapping или объединить CRITICAL с HIGH.
  - **Рекомендация**: адаптировать Check 5 к 4-уровневой системе:
    - Data loss, security breach → CONFIRMED (CRITICAL)
    - Bug, crash, correctness issue → CONFIRMED (HIGH)
    - Maintainability/readability degradation → CONFIRMED (MEDIUM)
    - Minor style → CONFIRMED (LOW)
    - No practical consequence → FALSE POSITIVE

### Конфликты

Нет. Counterfactual — это уточнение "is a real problem", не противоречие.

### Риски

1. **"No practical consequence" ambiguity**: LLM может посчитать DRY violation "no practical consequence" (код работает). Митигация: explicit listing "Maintainability degradation, DRY/SRP violation → CONFIRMED (MEDIUM)" предотвращает.

### Зависимости

Часть #1 (Structured Verification Checklist). Не может быть реализовано отдельно.

---

## Изменение 7 (P2): Scope guard усиление в суб-агентах

### Текущее состояние

Все 5 суб-агентов содержат идентичную формулировку (строка 1 Instructions каждого):
```
1. Review ONLY the diff (changes for the current task). Do NOT criticize pre-existing code that was not modified in this task.
```

Это negative instruction ("Do NOT").

### Что меняется

Замена negative instruction на positive instruction с verification step:
```
1. Before reporting a finding, verify the code at the cited location was CHANGED
   in the current diff. If the code is unchanged, do NOT report it.
```

### Совместимость — по каждому агенту

**quality.md** (строка 27): текущая формулировка + "Do not speculate about hypothetical issues outside the diff" (строка 14). Новая формулировка совместима, усиливает.

**implementation.md** (строка 26): текущая формулировка. Дополнительно строки 29-32:
```
4. Verify the diff does not touch files outside the task's scope (file-level) — flag any out-of-scope file modifications.
5. Verify ALL changes in the diff relate to the current task's acceptance criteria (task-level). If changes implement a different task from sprint-tasks.md — this is a scope creep finding
```
Специфика implementation: он проверяет scope creep (файлы вне scope). Новая scope guard формулировка совместима — она про "не репорти pre-existing", а не про "не проверяй file scope".

**simplification.md** (строка 26): текущая формулировка. Совместимо.

**design-principles.md** (строка 26): текущая формулировка + "You may read surrounding context for understanding, but findings must be about the changed code." Это уже positive instruction. Новая формулировка усиливает, не конфликтует.

**test-coverage.md** (строка 26): текущая формулировка. Совместимо.

### Конфликты

**design-principles.md**: текущая формулировка (строка 26) уже содержит positive element: "You may read surrounding context for understanding, but findings must be about the changed code." Добавление "verify the code was CHANGED" может создать redundancy, но не конфликт.

**Transitive impact**: исследование [паттерн 6.1, Check 2] предлагает "NO, but changed code directly depends on it → PASS (transitive)". Scope guard в суб-агентах не учитывает transitive impact. Если суб-агент отфильтрует finding о pre-existing коде, который транзитивно затронут diff'ом, finding будет потерян. Но это текущее поведение ("Review ONLY the diff"), и новая формулировка его не ухудшает — она добавляет verification step к той же логике.

### Риски

1. **5 файлов для правки**: необходимо модифицировать все 5 промптов суб-агентов. Но изменение минимальное (1 строка).
2. **False negatives на detection**: более жёсткий scope guard на уровне detection может подавить findings, которые оркестратор мог бы verified. Но текущий scope guard уже даёт ту же инструкцию ("ONLY the diff"). Positive формулировка скорее улучшит compliance, чем ужесточит фильтрацию.

### Зависимости

Независимо от #1-#6 (может быть реализовано отдельно). Но рекомендуется после #1 — structured verification на уровне оркестратора важнее.

---

## Изменение 8 (P3): FP feedback loop

### Текущее состояние

ralph имеет Knowledge Extraction (LEARNINGS.md, строки 137-153 review.md) и distilled knowledge injection (`__RALPH_KNOWLEDGE__`, `__LEARNINGS_CONTENT__`). Но это lessons из CONFIRMED findings, не из отклонённых FP.

### Что меняется

Новый файл `.claude/rules/fp-patterns.md` с explicit "do not report" паттернами, пополняемый из отклонённых findings. Формат:
```
# FP Patterns — known false positive patterns
# These patterns are consistently rejected during review. Do not report them.

- "Function too long" when function performs single validation task
- "Missing error handling" on intentionally discarded returns (annotated with comment)
- ...
```

Инъекция через `__RALPH_KNOWLEDGE__` или `__LEARNINGS_CONTENT__` pipeline.

### Совместимость

- **Knowledge Extraction pipeline**: текущий pipeline (LEARNINGS.md -> distill -> inject) — для lessons, не для FP patterns. Новый файл `.claude/rules/fp-patterns.md` может быть инъектирован через `__RALPH_KNOWLEDGE__` (distilled knowledge), что согласуется с текущей архитектурой.
- **Файловая структура**: `.claude/rules/` уже содержит 7 файлов с паттернами. Добавление `fp-patterns.md` согласуется.

### Конфликты

**Scope vs knowledge**: FP patterns специфичны для проекта (например, "Go's `_` discard is intentional pattern"). Если ralph — universal tool, fp-patterns должны быть project-specific (в `.claude/rules/`), не embedded в промпты. Текущая архитектура поддерживает это: `.claude/rules/` загружаются в context через Knowledge Extraction.

**Автоматическая vs ручная curation**: исследование предлагает "пополняется из отклонённых findings". Но ralph не имеет механизма автоматического определения "отклонённый finding". Findings, классифицированные как FP оркестратором, не попадают в review-findings.md. Для feedback loop нужен ручной (или полуавтоматический) механизм curation.

### Риски

1. **Maintenance burden**: fp-patterns.md требует curation. Без curation список станет stale.
2. **Over-suppression**: паттерны из fp-patterns могут подавлять TP findings, если паттерн описан слишком широко.
3. **Implementation complexity**: средний effort — нужен механизм инъекции, curation workflow, format design.

### Зависимости

Зависит от #1-#6 — FP feedback loop имеет смысл только после того, как верификация оптимизирована. Иначе feedback будет основан на некалиброванной классификации.

---

## Перекрёстный анализ

### Порядок реализации

```
Phase 1 (P0, immediate):
  #1 Structured Verification Checklist  ← базовое изменение, от которого зависят #2-#6
  #3 Default bias CONFIRMED             ← встраивается в #1 (Classification Rule)
  #4 Scope-decoupled verification       ← встраивается в #1 (Classification Rule)
  #6 Counterfactual question            ← часть Check 5 в #1
  #2 Few-shot exemplars                 ← добавляется после #1 (иллюстрирует checks)

Phase 2 (P1, next sprint):
  #5 Anti-pattern catalog               ← дополняет #1 negative/positive examples

Phase 3 (P2, sprint+1):
  #7 Scope guard в суб-агентах          ← независимо, 5 файлов, минимальные правки

Phase 4 (P3, backlog):
  #8 FP feedback loop                   ← после стабилизации #1-#7
```

### Severity mapping alignment

Текущая система (review.md строки 62-69):
- CRITICAL / HIGH / MEDIUM / LOW

Предлагаемый Check 5 (исследование секция 7):
- HIGH / MEDIUM / LOW + FP

**GAP**: отсутствует CRITICAL в Check 5. Необходимо адаптировать Check 5:
```
Check 5: Counterfactual Impact
- Data loss, security breach, system crash → CONFIRMED (CRITICAL)
- Significant bug, correctness problem → CONFIRMED (HIGH)
- Maintainability degradation, DRY/SRP violation → CONFIRMED (MEDIUM)
- Minor readability or style improvement → CONFIRMED (LOW)
- No practical consequence → FALSE POSITIVE
```

### IncrementalDiff compatibility

При инкрементальном review (строки 7-21 review.md) добавлена инструкция:
```
Инструкция: проверь корректность исправлений и отсутствие новых проблем уровня {{.MinSeverityLabel}}+.
Найди НЕ БОЛЕЕ {{.MaxFindings}} самых важных замечаний.
```

Structured Verification Checklist не конфликтует с incremental mode — checklist применяется к каждому finding независимо от режима. MaxFindings budget ограничивает output после верификации, не саму верификацию.

### Template variables compatibility

review.md использует Go template variables:
- `{{.IncrementalDiff}}`, `{{.Cycle}}`, `{{.MinSeverityLabel}}`, `{{.MaxFindings}}`
- `{{.SerenaEnabled}}`
- Placeholder'ы: `__TASK_CONTENT__`, `__PREV_FINDINGS__`, `__RALPH_KNOWLEDGE__`, `__LEARNINGS_CONTENT__`, `__SERENA_HINT__`

Ни одно из 8 изменений не требует новых template variables или placeholder'ов. Все изменения — static text в промпте.

### Архитектурные инварианты

`review.md` строки 172-177:
```
## Prompt Invariants
- MUST NOT modify source code (FR17)
- Review sessions MAY write to LEARNINGS.md (FR28a)
- MUST NOT write to CLAUDE.md or .claude/ directory
- Mutation Asymmetry: review sessions write task markers, findings, and lessons ONLY
```

Ни одно из 8 изменений не нарушает инварианты. Все изменения касаются классификации findings, не мутации файлов.

---

## Нерекомендуемые изменения (из исследования секция 8.2)

Для полноты GAP-анализа — изменения, которые исследование явно НЕ рекомендует:

| Техника | Почему НЕ рекомендуется | Текущее состояние в ralph |
|---------|------------------------|--------------------------|
| Chain-of-Thought в верификации | Увеличивает misjudgment [6,9,14] | Не используется |
| Numeric confidence (0.0-1.0) | Некалиброванность LLM scores [15] | Не используется |
| Weighted formula | Иллюзия precision, arbitrary weights | Не используется |
| Persona activation | Overcorrection [9] | Минимальная persona ("You are a code reviewer") |
| Sandbox execution | Нарушает "MUST NOT modify source code" | Не используется |

Текущий ralph уже корректно избегает этих anti-patterns.

---

## Оценка рисков по фазам

| Фаза | Изменения | Риск сломать текущее поведение | Ожидаемый эффект |
|------|-----------|-------------------------------|------------------|
| 1 | #1,#2,#3,#4,#6 | Низкий — замена секции Verification, остальные секции неизменны | -50-60% ложных FP |
| 2 | #5 | Минимальный — новая секция, нет модификации существующих | -10-15% ложных FP |
| 3 | #7 | Минимальный — 1 строка в 5 файлах | -5-10% на detection |
| 4 | #8 | Средний — новый файл + инъекция workflow | Долгосрочный |

**Суммарный ожидаемый эффект (P0+P1):** снижение FP rate с 75-80% до 25-35% (оценка исследования, секция 8.3).
