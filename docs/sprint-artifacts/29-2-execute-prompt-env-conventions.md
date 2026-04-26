# Story 29-2: stack-agnostic ENV_SETUP/ENV_BLOCKED conventions in execute.md (E-2a)

Status: review

## Story

Как Ralph user, работающий на любом технологическом стеке (Node.js, Python, Go, Rust, JVM, Ruby, .NET, mobile iOS/Android, cloud CLIs AWS/GCP/Azure, databases, Docker, Kubernetes),
я хочу чтобы существующая секция `### Signals` в `runner/prompts/execute.md` (со существующим формат-template `[ENV_SETUP: description | fix_command]` и `[ENV_BLOCKED: description]`) получила **stack-agnostic wording** — явное перечисление поддерживаемых стеков и явный запрет «work around environment issues by modifying code» — БЕЗ изменения формата маркера и БЕЗ изменения существующего парсера `ParseEnvSetup` / `ParseEnvBlocked`,
чтобы env-fix mechanism (`checkEnvRecovery` Priority 1 и Priority 2) срабатывал предсказуемо для **любого** стека и Claude переставал «обходить» env-issues правкой кода — это primary defense согласно трёхслойной архитектуре E-2 ([source: docs/analysis/2026-04-21-codelearnplatform-bugs-report.md «E-2a — улучшить промпт `execute.md` (primary defense)»]).

## Design Choices Fixed by Drafter (Variant D — team-lead approved 2026-04-26)

**Scope-decision pre-fixed by drafter (NOT left to developer).** Validator round 1 (CHANGES_REQUESTED) явно требует чтобы scope-decision (Variant A vs D) был **закреплён в самой story**, не отложен в Dev Agent Record — потому что это контракт на **объём работы** (~1 час vs ~2-3 часа), а не cosmetic-выбор. Drafter фиксирует **Variant D** ниже как final scope.

### Variant D contract (binding)

1. **Format маркера сохраняется БЕЗ ИЗМЕНЕНИЙ:**
   - `[ENV_SETUP: description | fix_command]` — single-line bracket-pipe (точная фраза).
   - `[ENV_BLOCKED: description]` — single-line bracket (точная фраза).
   - Это **отступление от tech-spec'а** (`docs/analysis/2026-04-21-codelearnplatform-bugs-report.md` lines 514-541), который предлагал двухстрочный формат `ENV_SETUP: <desc>\nFIX: <cmd>` без скобок. Tech-spec **игнорирует** существующий парсер — это error в tech-spec'е, не в коде. Variant D приоретизирует working pipeline над дословным следованием tech-spec'у.

2. **Парсер НЕ модифицируется:**
   - `envSetupRE = regexp.MustCompile(\`(?i)\[ENV_SETUP:\s*(.+?)\]\`)` (`runner/escalation.go:68`) — жёстко требует квадратные скобки + pipe-разделитель внутри.
   - `envBlockedRE = regexp.MustCompile(\`(?i)\[ENV_BLOCKED:\s*(.+?)\]\`)` (`runner/escalation.go:72`) — жёстко требует квадратные скобки.
   - Story НЕ трогает `runner/escalation.go`. **Sanity check Variant D contract:** `git diff runner/escalation.go` после имплементации должен быть пустым.

3. **Существующие 6 substring-тестов остаются passing БЕЗ модификации (validator BLOCKER 1):**

   | # | Test (`prompt_test.go`) | Line | Главный assertion (что сохраняется в execute.md) |
   |---|---|---|---|
   | 1 | `TestPrompt_Execute_EnvIssuesSection` | 1376 | `### Signals` header |
   | 2 | `TestPrompt_Execute_EnvSetupExamples` | 1391 | `[ENV_SETUP: description \| fix_command]` + `pnpm not found` + `prisma not in PATH` + `prisma client not generated` |
   | 3 | `TestPrompt_Execute_EnvBlockedExamples` | 1417 | `[ENV_BLOCKED: description]` + `cannot be auto-fixed` + `DATABASE_URL env var not set` + `redis on port 6379 not responding` |
   | 4 | `TestPrompt_Execute_Rule6Updated` | 1444 | `signal `[ENV_SETUP]`` + `The orchestrator will create a fix task` |
   | 5 | `TestPrompt_Execute_EnvStopInstruction` | 1464 | `Then stop immediately` ≥ 2× + `Do NOT attempt to fix the issue yourself` ≥ 2× |
   | 6 | `TestPrompt_Execute_EnvVsBlockerDistinction` | 1484 | BLOCKER vs ENV_SETUP vs ENV_BLOCKED distinction phrases |

   **Migration plan под Variant D — все 6 тестов остаются ZERO-MODIFICATION** потому что:
   - Все substring'и, на которые они assert'ят (format templates, 5 примеров, фразы), **сохраняются в execute.md дословно** (см. AC-2).
   - Новый wording (stack-list, anti-workaround) добавляется **в дополнение к существующему**, не вместо него.
   - Если хотя бы один из 6 падает после имплементации — это сигнал что developer случайно нарушил Variant D contract (CRITICAL severity).

4. **Что добавляется (новый wording):**
   - **Stack-list block** — одно предложение с явным перечислением минимум 5 стеков из tech-spec'а. Рекомендуемый текст (см. AC-1): `«These ENV_SETUP/ENV_BLOCKED signals apply to ANY stack/language/tool — Node.js, Python, Go, Rust, JVM, Ruby, .NET, mobile (iOS/Android), cloud CLIs (AWS/GCP/Azure), databases, Docker, Kubernetes, etc.»` — 13 стеков покрыты.
   - **Anti-workaround block** — одно предложение: `«Do not try to work around environment issues by modifying code, mocking dependencies, or skipping tests — emit the signal instead.»` — главная поведенческая ценность E-2a.
   - **Канонический substring** `any stack/language/tool` (case-insensitive — `ANY` тоже допустим) — для AC-10 точечного ассерта.
   - **4 новых substring/structural теста** (AC-9..AC-12) рядом с существующими `TestPrompt_Execute_Env*`.

### Rejected variants (для history)

- **Variant A** (заменить format на двухстрочный без скобок): отвергнут team-lead'ом. Blast radius: parser change + 6 substring-test migrations + 8 `TestRunner_checkEnvRecovery_*` integration test fixtures. Реальная ценность E-2a (stack-agnostic instruction) достижима без format change.
- **Variant B** (оба формата параллельно в промпте): отвергнут — два формата конфузят модель + DRY violation в промпте.
- **Variant C** (legacy секция ссылается на новую без дублирования формата): отвергнут — маскирует противоречие, не решает (модель видит format в legacy блоке, новая инструкция говорит без скобок).
- **Variant D** (избран): сохранить format вместе со скобками, обновить только wording. AC-1 ослаблен относительно tech-spec'а (НЕ дословный текст, а sense-preserving adaptation сохраняющая parser-compat).

### Estimate под Variant D

- ~5-10 строк wording'а в `execute.md`: ~15 минут.
- ~4 substring/structural теста (~60-80 строк): ~30 минут.
- Golden-file update через `-update`: ~5 минут.
- Verify `go test ./runner/...`: ~5 минут.

**Total: ~1 час.** Estimate epic-плана 30 минут — слишком оптимистичен; drafter скорректировал.

## Контекст (на момент драфта)

`runner/prompts/execute.md` (~125 строк) уже содержит секцию `### Signals` (строки 74-94) со следующим контентом:
- Базовое упоминание `[BLOCKER: reason]`.
- `[ENV_SETUP: description | fix_command]` с 3 примерами (pnpm/prisma в PATH/prisma generated).
- `[ENV_BLOCKED: description]` с 2 примерами (DATABASE_URL/redis port 6379).
- Базовая фраза «Then stop immediately. Do NOT attempt to fix the issue yourself.»

**Чего НЕ хватает (E-2a gap'ы):**
1. Явного перечисления стеков (`Node.js, Python, Go, Rust, JVM, Ruby, .NET, mobile, cloud, Docker, Kubernetes`).
2. Явного запрета «Do not try to work around environment issues by modifying code».
3. Контекстной фразы «This applies to ANY stack/language/tool».

Эти три добавления составляют ~5-10 новых строк wording'а в существующей секции `### Signals`.

**Embed:** `//go:embed prompts/execute.md` в `runner/runner.go:30` → `executeTemplate string`. Изменения в `execute.md` автоматически захватываются на следующем `go build`.

## Acceptance Criteria

**AC-1 (Stack-agnostic wording в существующей секции `### Signals`):** В `runner/prompts/execute.md` секция `### Signals` (примерно строки 74-94 на момент драфта; искать grep'ом по `### Signals`) расширяется новыми wording-блоками:

- **Stack-list block:** одно предложение с явным перечислением минимум 5 стеков. Drafter рекомендует:
  > «These ENV_SETUP/ENV_BLOCKED signals apply to ANY stack/language/tool — Node.js, Python, Go, Rust, JVM, Ruby, .NET, mobile (iOS/Android), cloud CLIs (AWS/GCP/Azure), databases, Docker, Kubernetes, etc.»

- **Anti-workaround block:** одно предложение с явным запретом обхода:
  > «Do not try to work around environment issues by modifying code, mocking dependencies, or skipping tests — emit the signal instead.»

Расположение: внутри секции `### Signals`, после описания `[ENV_BLOCKED: description]` examples и **до** `### Guardrails` секции (текущая граница `### Signals` ↔ `### Guardrails`). Точная позиция (между ENV_SETUP и ENV_BLOCKED, после обоих, перед обоими) — на усмотрение developer'а; ключевое — оба блока появляются в `### Signals`, не в `### Guardrails` или другой секции.

**AC-2 (Существующий формат сигналов сохраняется — Variant D invariants):** Контент существующих формат-template'ов **не меняется**:
- `[ENV_SETUP: description | fix_command]` — single-line bracket-pipe (точная строка). Закреплено `TestPrompt_Execute_EnvSetupExamples:1391`.
- `[ENV_BLOCKED: description]` — single-line bracket (точная строка). Закреплено `TestPrompt_Execute_EnvBlockedExamples:1417`.
- 3 ENV_SETUP примеров (`pnpm not found`, `prisma not in PATH`, `prisma client not generated`) — все **остаются**. Закреплено `TestPrompt_Execute_EnvSetupExamples:1391`.
- 2 ENV_BLOCKED примеров (`DATABASE_URL env var not set`, `redis on port 6379 not responding`) — все **остаются**. Закреплено `TestPrompt_Execute_EnvBlockedExamples:1417`.
- Фраза `cannot be auto-fixed` — остаётся. Закреплено `TestPrompt_Execute_EnvBlockedExamples:1417`.
- Фразы `Then stop immediately` (≥ 2 раз), `Do NOT attempt to fix the issue yourself` (≥ 2 раз) — все **остаются**. Закреплено `TestPrompt_Execute_EnvStopInstruction:1464`.
- Фраза `The orchestrator will create a fix task` — остаётся. Закреплено `TestPrompt_Execute_Rule6Updated:1444`.
- `signal `[ENV_SETUP]`` ссылка в `### Guardrails` (item 4) — остаётся. Закреплено `TestPrompt_Execute_Rule6Updated:1444`.
- BLOCKER vs ENV_SETUP vs ENV_BLOCKED distinction phrases — остаются. Закреплено `TestPrompt_Execute_EnvVsBlockerDistinction:1484`.
- Парсер `ParseEnvSetup` / `ParseEnvBlocked` (`runner/escalation.go:65-75`) **не модифицируется**. Verified через `git diff runner/escalation.go` empty (Variant D Confirmation в Dev Agent Record).

Это контракт regression-сохранения для AC-3..AC-8 (zero-modification verify).

**Migration plan для каждого из 6 существующих тестов:** ZERO-MODIFICATION (не переписывать, не переименовывать, не удалять). Если хотя бы один тест падает после имплементации — Variant D contract нарушен, CRITICAL severity. Validator round 1 (BLOCKER 1) поднял риск что без явного migration plan'а developer может случайно сломать тесты при выборе wrong variant'а; Variant D pre-fix исключает эту неоднозначность.

**AC-3 (`TestPrompt_Execute_EnvIssuesSection` — без изменений):** Существующий тест (`runner/prompt_test.go:1376`) проверяет `### Signals` заголовок секции. Должен пройти после изменений (заголовок не трогается).

**AC-4 (`TestPrompt_Execute_EnvSetupExamples` — без изменений):** Существующий тест (`prompt_test.go:1391`) проверяет 3 ENV_SETUP example substring'и + format template `[ENV_SETUP: description | fix_command]`. Все substring'и сохранены AC-2 → тест проходит.

**AC-5 (`TestPrompt_Execute_EnvBlockedExamples` — без изменений):** Существующий тест (`prompt_test.go:1417`) проверяет format template `[ENV_BLOCKED: description]` + 2 примера + фразу `cannot be auto-fixed`. Все substring'и сохранены AC-2 → тест проходит.

**AC-6 (`TestPrompt_Execute_Rule6Updated` — без изменений):** Существующий тест (`prompt_test.go:1444`) проверяет ссылку `signal `[ENV_SETUP]`` в Guardrails и фразу `The orchestrator will create a fix task`. Контент Guardrails и orchestrator-инструкции в `### Signals` не меняется → тест проходит.

**AC-7 (`TestPrompt_Execute_EnvStopInstruction` — без изменений):** Существующий тест (`prompt_test.go:1464`) считает substring `Then stop immediately` ≥ 2 раз и `Do NOT attempt to fix the issue yourself` ≥ 2 раз. Существующие фразы остаются → тест проходит.

**AC-8 (`TestPrompt_Execute_EnvVsBlockerDistinction` — без изменений):** Существующий тест (`prompt_test.go:1484`) проверяет различение `[BLOCKER: reason]` vs `[ENV_SETUP: ...]` vs `[ENV_BLOCKED: ...]` substring'ами. Все три формата остаются → тест проходит.

**AC-9 (Новый тест `TestPrompt_Execute_StackAgnosticInstruction`):** Защита от регрессии stack-list block:

```go
func TestPrompt_Execute_StackAgnosticInstruction(t *testing.T) {
    data := config.TemplateData{}
    replacements := executeReplacements()

    got, err := config.AssemblePrompt(executeTemplate, data, replacements)
    if err != nil {
        t.Fatalf("AssemblePrompt error: %v", err)
    }

    // Story 29-2 (E-2a): explicit stack-agnostic instruction.
    // Counter-style check: at least 5 distinct stacks must be mentioned in the prompt.
    stacks := []string{"Node.js", "Python", "Go", "Rust", "JVM", "Ruby", ".NET", "iOS/Android", "AWS", "GCP", "Azure", "Docker", "Kubernetes"}
    found := 0
    for _, s := range stacks {
        if strings.Contains(got, s) {
            found++
        }
    }
    if found < 5 {
        t.Errorf("execute prompt must mention at least 5 stacks (Story 29-2 E-2a), found %d in %v", found, stacks)
    }
}
```

Counter-style robust к минорным rewrap'ам и пропускам отдельных стеков; threshold ≥ 5 закрепляет минимальное покрытие.

**AC-10 (Новый тест `TestPrompt_Execute_HasStackAgnosticPhrase`):** Дополнительный точечный ассерт на ключевую фразу:

```go
func TestPrompt_Execute_HasStackAgnosticPhrase(t *testing.T) {
    data := config.TemplateData{}
    replacements := executeReplacements()

    got, err := config.AssemblePrompt(executeTemplate, data, replacements)
    if err != nil {
        t.Fatalf("AssemblePrompt error: %v", err)
    }

    // Story 29-2 (E-2a): canonical stack-agnostic phrase.
    if !strings.Contains(got, "any stack/language/tool") &&
        !strings.Contains(got, "ANY stack/language/tool") {
        t.Errorf("execute prompt missing 'any stack/language/tool' canonical phrase (Story 29-2 E-2a)")
    }
}
```

Case-insensitive совместимый ассерт (тест пройдёт независимо от того, написал ли developer `any` или `ANY`).

**AC-11 (Новый тест `TestPrompt_Execute_NoWorkaroundInstruction`):** Защита от регрессии anti-workaround block:

```go
func TestPrompt_Execute_NoWorkaroundInstruction(t *testing.T) {
    data := config.TemplateData{}
    replacements := executeReplacements()

    got, err := config.AssemblePrompt(executeTemplate, data, replacements)
    if err != nil {
        t.Fatalf("AssemblePrompt error: %v", err)
    }

    // Story 29-2 (E-2a): explicit prohibition of code workarounds for env issues.
    if !strings.Contains(got, "Do not try to work around") {
        t.Errorf("execute prompt missing 'Do not try to work around' prohibition (Story 29-2 E-2a)")
    }
    if !strings.Contains(got, "modifying code") {
        t.Errorf("execute prompt missing 'modifying code' workaround callout (Story 29-2 E-2a)")
    }
}
```

Два substring'а — заголовок «Do not try to work around» + конкретный пример «modifying code» — обеспечивают полноту запрета.

**AC-12 (Новый тест `TestPrompt_Execute_EnvSizeGuard` — snapshot guard):** Защита от размерного drift'а:

```go
func TestPrompt_Execute_EnvSizeGuard(t *testing.T) {
    const maxSize = 15 * 1024 // 15 KB
    if size := len(executeTemplate); size > maxSize {
        t.Errorf("executeTemplate size %d bytes exceeds %d byte budget (Story 29-2 E-2a)", size, maxSize)
    }
    // Sanity floor — protect against accidental template-collapse (e.g. embed broken).
    const minSize = 2 * 1024 // 2 KB
    if size := len(executeTemplate); size < minSize {
        t.Errorf("executeTemplate size %d bytes suspiciously small (< %d byte sanity floor)", size, minSize)
    }
}
```

Текущий размер `execute.md` — порядка ~3.8 KB; добавление ~5-10 строк wording'а не превысит 15 KB лимит и не упадёт ниже 2 KB sanity floor.

**AC-13 (Existing golden-files для `TestPrompt_Execute_*` обновлены):** В `runner/prompt_test.go` существуют golden-тесты `TestPrompt_Execute_WithFindings`, `_WithoutFindings`, `_FormatContract`, `_WithGates`, `_KnowledgeSections`, `_NoKnowledge`, `_SelfReview` (строки 67-786). После добавления новых wording-блоков в `execute.md`:
- Запустить `go test ./runner/... -run "TestPrompt_Execute" -update` — автообновление golden'ов.
- Через `git diff runner/testdata/` проверить, что diff содержит **только** новые wording-блоки (никаких случайных CRLF-изменений или whitespace shift'ов).
- Зафиксировать обновлённые `.golden` файлы в File List.

**AC-14 (Регрессия `TestRunner_checkEnvRecovery_*`):** Существующие 8 функций `TestRunner_checkEnvRecovery_*` в `runner/escalation_test.go` (`:3738+`) используют stdout-фикстуры с форматом `[ENV_SETUP: pnpm missing | npm install -g pnpm]` и `[ENV_BLOCKED: description]` — это **тот же формат**, что мы сохраняем (AC-2). Эти тесты должны продолжать проходить **без модификаций**. Если хотя бы один падает после изменений — это сигнал что developer случайно сломал парсер или wording поломал AC-2 invariant (CRITICAL severity).

**AC-15 — full toolchain green:**
- `go build ./...` без ошибок.
- `go vet ./...` без предупреждений.
- `go test ./runner/... -run "TestPrompt_Execute"` PASS — 6 существующих + 4 новых substring/structural теста.
- `go test ./runner/... -run "TestRunner_checkEnvRecovery"` PASS — регрессия (AC-14).
- `go test ./runner/...` PASS — полный пакет.
- `go test ./...` PASS — все 8 пакетов.

## Tasks / Subtasks

- [ ] **Task 1: Изучить текущую секцию `### Signals` (AC: #1, #2)**
  - [ ] 1.1 Открыть `runner/prompts/execute.md` целиком (~125 строк).
  - [ ] 1.2 Зафиксировать точные строки секции `### Signals` (на момент драфта 74-94, могут смещаться).
  - [ ] 1.3 Зафиксировать существующие 6 substring patterns используемых тестами (см. `TestPrompt_Execute_EnvSetupExamples`/`EnvBlockedExamples`/`Rule6Updated`/`EnvStopInstruction`/`EnvVsBlockerDistinction`/`EnvIssuesSection`):
    - `### Signals`, `[ENV_SETUP: description | fix_command]`, `[ENV_BLOCKED: description]`, `pnpm not found`, `prisma not in PATH`, `prisma client not generated`, `cannot be auto-fixed`, `DATABASE_URL env var not set`, `redis on port 6379 not responding`, `signal \`[ENV_SETUP]\``, `The orchestrator will create a fix task`, `Then stop immediately`, `Do NOT attempt to fix the issue yourself`.
  - [ ] 1.4 Решить точное место для двух новых блоков (stack-list + anti-workaround):
    - **Рекомендация drafter'а:** stack-list — после ENV_BLOCKED examples, перед anti-workaround; anti-workaround — последняя строка секции `### Signals` перед `### Guardrails`. Это даёт workaround-запрету primacy-эффект.
    - Альтернатива (developer'у на выбор): объединить оба блока в одну подсекцию (`#### Stack Coverage`).

- [ ] **Task 2: Добавить два wording-блока в `### Signals` (AC: #1, #2)**
  - [ ] 2.1 Открыть `runner/prompts/execute.md`.
  - [ ] 2.2 Найти конец секции `### Signals` (граница с `### Guardrails`).
  - [ ] 2.3 Вставить **stack-list block** (1 предложение, минимум 5 стеков; рекомендуемая фраза в AC-1).
  - [ ] 2.4 Вставить **anti-workaround block** (1 предложение; рекомендуемая фраза в AC-1).
  - [ ] 2.5 НЕ изменять существующие format templates `[ENV_SETUP: description | fix_command]` и `[ENV_BLOCKED: description]` (AC-2 invariant — Variant D contract).
  - [ ] 2.6 НЕ изменять существующие 5 примеров (3 ENV_SETUP + 2 ENV_BLOCKED).
  - [ ] 2.7 НЕ изменять Guardrails item 4 (`No installing deps yourself — signal `[ENV_SETUP]` instead`).
  - [ ] 2.8 Embed автоматически захватывает изменения через `//go:embed prompts/execute.md`.

- [ ] **Task 3: Добавить 4 новых substring/structural теста (AC: #9..#12)**
  - [ ] 3.1 Расположить в `runner/prompt_test.go` рядом с другими `TestPrompt_Execute_Env*` (после `TestPrompt_Execute_EnvVsBlockerDistinction:1484`).
  - [ ] 3.2 `TestPrompt_Execute_StackAgnosticInstruction` (AC-9) — counter-style ≥ 5 стеков.
  - [ ] 3.3 `TestPrompt_Execute_HasStackAgnosticPhrase` (AC-10) — case-insensitive `any stack/language/tool` substring.
  - [ ] 3.4 `TestPrompt_Execute_NoWorkaroundInstruction` (AC-11) — два substring'а («Do not try to work around» + «modifying code»).
  - [ ] 3.5 `TestPrompt_Execute_EnvSizeGuard` (AC-12) — `len(executeTemplate)` между 2 KB и 15 KB.
  - [ ] 3.6 Doc-comment каждого теста ссылается на «Story 29-2 (E-2a)».

- [ ] **Task 4: Обновить golden-files (AC: #13)**
  - [ ] 4.1 Запустить `go test ./runner/... -run "TestPrompt_Execute" -update`.
  - [ ] 4.2 Через `git diff runner/testdata/` проверить, что diff содержит **только** добавленные wording-блоки.
  - [ ] 4.3 Если есть случайные изменения (CRLF, trailing whitespace) — откатить и разобраться (см. `.claude/rules/wsl-ntfs.md`).
  - [ ] 4.4 Зафиксировать обновлённые `.golden` файлы в File List.

- [ ] **Task 5: Verify build + suite green (AC: #14, #15)**
  - [ ] 5.1 `go build ./...` — clean.
  - [ ] 5.2 `go vet ./...` — clean.
  - [ ] 5.3 `go test ./runner/... -run "TestPrompt_Execute"` — 6 existing + 4 new (AC-3..AC-12).
  - [ ] 5.4 `go test ./runner/... -run "TestRunner_checkEnvRecovery"` — regression (AC-14).
  - [ ] 5.5 `go test ./runner/...` — полный пакет.
  - [ ] 5.6 `go test ./...` — все 8 пакетов.

- [ ] **Task 6: Update story file metadata**
  - [ ] 6.1 Set Status: review.
  - [ ] 6.2 Заполнить Dev Agent Record (Completion Notes List + File List + Variant D Confirmation секцию).
  - [ ] 6.3 SendMessage reviewer'у с резюме.

## Dev Notes

### Архитектурный контекст

**Цель story — закрыть E-2a primary defense слой через wording-only update.** Согласно трёхслойной архитектуре E-2 (см. bug-report «Принципиальный сдвиг»):
- **Слой 1 (E-2a, эта story):** Primary defense — инструкция модели stack-agnostic. Модель понимает любой стек лучше регексов.
- **Слой 2 (E-2b, Story 29-3):** Safety net — 7 универсальных regex-паттернов в `DefaultEnvPatterns`.
- **Слой 3 (E-2c, Story 29-5):** Optional fallback — Haiku-диагност.

E-2a — самый ценный слой по cost-benefit'у: ~30 минут работы, покрывает практически все стеки сразу через инструкцию модели.

### Variant D rationale (зафиксировано team-lead'ом 2026-04-26)

Bug-report tech-spec предлагал двухстрочный формат `ENV_SETUP: <desc>\nFIX: <cmd>` без скобок. Но автор tech-spec не учёл существующий парсер `ParseEnvSetup` (`runner/escalation.go:1808`), который ожидает single-line bracket-pipe формат. Изменение формата → миграция парсера + 6 тестов + риск регрессии Epic 26.

**Variant D приоретизирует:**
1. Сохранение working pipeline (parser + 8 `TestRunner_checkEnvRecovery_*` regression tests + 6 prompt tests).
2. Реальную ценность E-2a — stack-agnostic instruction для модели (главное wording-обновление).
3. Запрет workaround'а — explicit prohibition, отсутствующий в текущем промпте.

**Tradeoff:** косметически менее «чистый» формат маркера (квадратные скобки + pipe), но это видит только парсер, не разработчик. Модель эмитит формат, парсер его принимает — semantically equivalent с двухстрочной альтернативой.

**Альтернативные варианты (rejected):**
- **Variant A** (заменить format на двухстрочный без скобок): отвергнут — blast radius parser+6 тестов > 30 минут scope.
- **Variant B** (оба формата параллельно): отвергнут — два формата конфузят модель.
- **Variant C** (legacy секция ссылается на новую): отвергнут как промежуточное решение того же типа что и B.

### Production code change (объём)

| Файл | Изменения | Объём |
|---|---|---|
| `runner/prompts/execute.md` | Добавить 2 wording-блока (stack-list + anti-workaround) в секцию `### Signals` | ~5-10 новых строк |
| `runner/prompt_test.go` | 4 новых substring/structural теста | ~60-80 новых строк |
| `runner/testdata/TestPrompt_Execute_*.golden` | Auto-update через `-update` flag | автогенерируемо |

**Суммарно:** ~70-90 новых строк, **никаких** изменений в Go-коде кроме тестов, **никаких** изменений в parser'е.

### Stub-with-TODO pattern

**Не применяется.** Story промпт-only без последующих stories на том же файле.

### Production code claim verification

Reviewer обязан выполнить grep-проверки **после** изменений:

| Grep | Ожидаемый результат |
|---|---|
| `grep -c "\[ENV_SETUP: description \| fix_command\]" runner/prompts/execute.md` | **1** (existing format template сохранён, AC-2) |
| `grep -c "\[ENV_BLOCKED: description\]" runner/prompts/execute.md` | **1** (existing format template сохранён) |
| `grep -cE "Node.js\|Python\|Go\|Rust\|JVM\|Ruby\|.NET\|iOS/Android\|AWS\|GCP\|Azure\|Docker\|Kubernetes" runner/prompts/execute.md` | **≥5** (counter-style для AC-9) |
| `grep -c "any stack/language/tool" runner/prompts/execute.md` | **≥1** (case-insensitive — может быть `ANY` или `any`) |
| `grep -c "Do not try to work around" runner/prompts/execute.md` | **1** (AC-11 anti-workaround) |
| `grep -c "modifying code" runner/prompts/execute.md` | **≥1** |
| `grep -cE "pnpm not found\|prisma not in PATH\|prisma client not generated" runner/prompts/execute.md` | **3** (existing examples сохранены, AC-2) |
| `grep -cE "DATABASE_URL env var not set\|redis on port 6379 not responding" runner/prompts/execute.md` | **2** (existing examples сохранены) |
| `grep -c "ParseEnvSetup\|ParseEnvBlocked" runner/escalation.go` | unchanged (parser не меняется) |

Reviewer обязан **открыть файл** и убедиться:
- Существующие 5 примеров (3 ENV_SETUP + 2 ENV_BLOCKED) присутствуют дословно.
- Новые wording-блоки расположены в `### Signals` секции (НЕ в `### Guardrails` или другой).
- Format template `[ENV_SETUP: description | fix_command]` не изменён.
- Wording упоминает минимум 5 стеков из перечисленных.
- `runner/escalation.go` парсер **не модифицирован** (sanity check `git diff runner/escalation.go` после imp).

### Severity-rubric severity classification

- **CRITICAL:** Если format template `[ENV_SETUP: description | fix_command]` или `[ENV_BLOCKED: description]` изменён — нарушает AC-2 → ломает существующие 6 prompt тестов И 8 `TestRunner_checkEnvRecovery_*` тестов (parser не парсит новый формат).
- **CRITICAL:** Если хотя бы 1 из 5 существующих примеров (`pnpm not found`, `prisma not in PATH`, `prisma client not generated`, `DATABASE_URL env var not set`, `redis on port 6379 not responding`) удалён — ломает существующие тесты.
- **CRITICAL:** Если parser `ParseEnvSetup` / `ParseEnvBlocked` модифицирован — выходит за scope Variant D contract.
- **HIGH:** Если фраза «Do not try to work around environment issues by modifying code» отсутствует — теряется главный поведенческий запрет E-2a; модель может продолжать обходить env-issues кодом.
- **HIGH:** Если упомянуто менее 5 стеков — недостаточно stack-agnostic'а; AC-9 нарушен.
- **MEDIUM:** Если фраза `any stack/language/tool` (case-insensitive) отсутствует — нарушен AC-10.
- **MEDIUM:** Если новые блоки расположены в `### Guardrails` или другой секции вместо `### Signals` — нарушает primacy effect и логическую группировку.
- **LOW:** Если golden-files не обновлены через `-update` — тесты упадут, но легко чинится.
- **LOW:** Если AC-12 size guard не реализован — drift защита отсутствует.

### Test naming convention compliance

Все новые тесты следуют существующему prefix'у `TestPrompt_Execute_*` (см. `prompt_test.go:67-1488`):
- `TestPrompt_Execute_StackAgnosticInstruction` ✓
- `TestPrompt_Execute_HasStackAgnosticPhrase` ✓
- `TestPrompt_Execute_NoWorkaroundInstruction` ✓
- `TestPrompt_Execute_EnvSizeGuard` ✓

Все следуют `Test<Type>_<Method>_<Scenario>` (см. `.claude/rules/test-naming-structure.md`).

### Symmetric assertions

**Pair'ы для симметричных проверок** (см. `.claude/rules/test-assertions-base.md`):
- AC-9 (counter ≥ 5 stacks — robust к минорным rewrap'ам) и AC-10 (точная фраза `any stack/language/tool` — закрепляет канонический wording) — два direction'а одной семантики.
- AC-11 (positive: запрет присутствует) и регрессионные AC-3..AC-8 (existing format сохранён) — defense-in-depth для wording vs format invariants.
- AC-12 size-guard upper bound (15 KB) и sanity floor (2 KB) — двусторонний bound для защиты от template collapse.

### File Locations

| File | Action | Notes |
|---|---|---|
| `runner/prompts/execute.md` | MODIFY (small, ~5-10 строк) | Добавить 2 wording-блока в секцию `### Signals` (stack-list + anti-workaround). Format templates НЕ менять. |
| `runner/prompt_test.go` | ADD (4 новых теста) | `_StackAgnosticInstruction`, `_HasStackAgnosticPhrase`, `_NoWorkaroundInstruction`, `_EnvSizeGuard`. Расположить рядом с **`prompt_test.go:1374-1500`** (существующий блок `TestPrompt_Execute_Env*` 6 функций) — после `TestPrompt_Execute_EnvVsBlockerDistinction` (line 1484). |
| `runner/prompt_test.go:1374-1500` | **NO CHANGES** (existing 6 tests) | `TestPrompt_Execute_EnvIssuesSection` (1376) / `_EnvSetupExamples` (1391) / `_EnvBlockedExamples` (1417) / `_Rule6Updated` (1444) / `_EnvStopInstruction` (1464) / `_EnvVsBlockerDistinction` (1484) — ZERO-MODIFICATION (regression coverage AC-3..AC-8). |
| `runner/testdata/TestPrompt_Execute_*.golden` | UPDATE (через `-update`) | Автообновление 7 golden-files после prompt change |
| `runner/escalation.go:65-75` | **NO CHANGES** | `envSetupRE = (?i)\[ENV_SETUP:\s*(.+?)\]` (line 68) и `envBlockedRE = (?i)\[ENV_BLOCKED:\s*(.+?)\]` (line 72) — оба regex'а жёстко требуют квадратные скобки. Variant D contract: НЕ модифицируем. Sanity check `git diff runner/escalation.go` empty. |
| `runner/escalation_test.go` | **NO CHANGES** | 8 `TestRunner_checkEnvRecovery_*` остаются регрессией (AC-14) |

### Project Structure Notes

- **Никаких новых файлов.**
- **Никаких новых импортов.** `executeTemplate` уже existing.
- **Никаких новых пакетов.**
- **CRLF auto-fix** через PostToolUse hook.
- **Embed pattern** unchanged: `//go:embed prompts/execute.md` в `runner/runner.go:30`.

### Edge cases / Open questions

1. **Размещение wording-блоков (Task 1.4):** drafter рекомендует stack-list **перед** anti-workaround block, оба в самом конце `### Signals`. Альтернативные размещения (между ENV_SETUP и ENV_BLOCKED, в начале секции) теоретически валидны, но primacy-effect для anti-workaround block лучше когда он последний в секции — последняя инструкция наиболее запоминается.

2. **Пунктуация в stack-list:** `(iOS/Android)`, `(AWS/GCP/Azure)` используют косую черту — это уже convention в bug-report tech-spec и в существующих docs. Сохранить.

3. **Capitalization `any` vs `ANY`:** AC-10 case-insensitive substring assertion. Drafter рекомендует строчные `any stack/language/tool` для consistency с существующим стилем `execute.md` (lowercase prose). Если developer выберет `ANY` для emphasis — тест AC-10 пройдёт обе формы.

4. **Multi-line FIX commands:** не предмет этой story — формат сохраняется single-line с pipe-разделителем (как было). Multi-line fix-команды (`apt update && apt install foo`) — могут быть переданы as-is через single-line (bash принимает && в одной строке).

5. **Совместимость с Story 29-1:** 29-1 снимает условие `!worktreeChanged` для `checkEnvRecovery`. После 29-2 модель чаще эмитит ENV_SETUP/ENV_BLOCKED → 29-1 фикс срабатывает на dirty worktree → синергия. Stories 29-1 и 29-2 **независимы**, но синергетичны.

### Связь с другими stories

- **29-1 (E-1a — env-fix on dirty worktree):** независима, синергична. После 29-1 + 29-2 env-fix работает на любом worktree state с увеличенной частотой ENV-сигналов от модели.
- **29-3 (E-2b — 7 universal env-patterns):** независима. После 29-3 safety net срабатывает для ENV_SETUP-сигналов, которые модель пропустила. Synergy: чем больше модель эмитит сигналов (29-2 effect), тем меньше промахов попадают в 29-3.
- **29-5 (E-2c — LLM fallback):** depends on 29-2 + 29-3. Без 29-2 fallback срабатывал бы слишком часто.

### References

- [Source: docs/analysis/2026-04-21-codelearnplatform-bugs-report.md#E-2a — улучшить промпт `execute.md` (primary defense)] — Tech-spec источник (с Variant D adjustment'ом team-lead'а)
- [Source: docs/analysis/2026-04-21-codelearnplatform-bugs-report.md#Принципиальный сдвиг (3-слойная архитектура)] — Контекст E-2 архитектуры
- [Source: docs/epics/epic-29-env-fix-pipeline-stories.md#Story 29-2] — Высокоуровневые AC + Tasks (8 AC, 5 Tasks)
- [Source: runner/prompts/execute.md:74-94] — Существующая секция `### Signals` (точка модификации)
- [Source: runner/prompts/execute.md:104-112] — `### Guardrails` секция с item 4 (НЕ трогать)
- [Source: runner/runner.go:30-31] — `//go:embed prompts/execute.md` в `executeTemplate`
- [Source: runner/escalation.go:1808] — `ParseEnvSetup(output) (desc, fixCmd string)` — parser **не меняется** (Variant D)
- [Source: runner/escalation_test.go:3738+] — 8 существующих `TestRunner_checkEnvRecovery_*` (regression coverage AC-14)
- [Source: runner/prompt_test.go:1374-1488] — 6 существующих `TestPrompt_Execute_Env*` (regression coverage AC-3..AC-8)
- [Source: runner/prompt_test.go:67-786] — Существующие `TestPrompt_Execute_*` golden-тесты (точка обновления golden-files)
- [Source: docs/sprint-artifacts/28-1-determine-review-outcome-rewrite.md] — Образец стиля для AC + Tasks + Dev Notes
- [Source: docs/sprint-artifacts/28-5-formatter-session.md] — Reference для embed-only промпт story
- [Source: .claude/rules/code-quality-patterns.md] — DRY in prompts (Story 4.5)
- [Source: .claude/rules/test-assertions-prompt.md] — Substring assertions для prompt тестов; counter-style для multiple instances
- [Source: CLAUDE.md#BMad Workflow Notes] — Communication language: Русский

### Prerequisites

- **Никаких prerequisites stories.** 29-2 — Level 0 foundation: independent, может реализовываться параллельно с 29-1 и 29-3.
- Существующий `executeTemplate` embed (`runner.go:30`) и `runner/prompts/execute.md` файл существуют.
- Существующий парсер `ParseEnvSetup` / `ParseEnvBlocked` (`runner/escalation.go:1808`) **не модифицируется** (Variant D contract).

### Downstream impact

- **Story 29-5** (E-2c — LLM fallback) частично зависит от 29-2: fallback вызывается ТОЛЬКО если 29-2 и 29-3 не сработали.
- **Backwards compat:** существующие 8 `TestRunner_checkEnvRecovery_*` тестов **не должны** требовать изменений — parser неизменён, format неизменён.
- **Backwards compat (target projects):** target-проекты не получают новых ralph-internal файлов (только новый wording в embedded execute.md). Никаких ops-actions со стороны пользователя не требуется.

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-opus-4-7[1m] (developer agent in agent-teams pipeline)

### Variant D Confirmation

- **Variant D scope acknowledged:** parser unchanged, format unchanged, wording-only update: **YES** ✓
- **Format template strings preserved verbatim:** `[ENV_SETUP: description | fix_command]` и `[ENV_BLOCKED: description]` сохранены дословно: **YES** ✓
- **All 5 existing examples retained:** `pnpm not found`, `prisma not in PATH`, `prisma client not generated`, `DATABASE_URL env var not set`, `redis on port 6379 not responding` — все 5 сохранены: **YES** ✓
- **No `runner/escalation.go` changes (parser intact):** `git diff --stat runner/escalation.go` empty: **YES** ✓

### Debug Log References

- `git diff --stat runner/escalation.go` → empty (parser invariant intact, Variant D contract verified).
- `git diff --stat runner/testdata/` → 3 файла изменены (`TestPrompt_Execute_KnowledgeSections.golden`, `TestPrompt_Execute_WithFindings.golden`, `TestPrompt_Execute_WithoutFindings.golden`) — каждый +4 строки (2 wording-блока + 2 пустых разделителя).
- `git diff runner/testdata/TestPrompt_Execute_WithFindings.golden` показывает только добавление 2 wording-блоков в правильном месте (между ENV_BLOCKED examples и `[FINDINGS_INVALID]`); никаких CRLF/whitespace изменений.
- Все 6 существующих `TestPrompt_Execute_Env*` тестов PASS без модификаций (AC-3..AC-8).
- Все 4 новых `TestPrompt_Execute_*` тестов PASS (AC-9..AC-12).
- 8 регрессионных `TestRunner_checkEnvRecovery_*` PASS без модификаций (AC-14).
- `go build/vet/test ./...` — все 8 пакетов PASS (AC-15).
- `gofmt -l` clean (только prompt_test.go и execute.md модифицированы).

### Completion Notes List

**AC-1 (Stack-agnostic wording в `### Signals`):** ✅ Два wording-блока добавлены в `runner/prompts/execute.md` после ENV_BLOCKED examples (line 95-97), до `[FINDINGS_INVALID]` (line 99). Логическая группировка: env-related блоки вместе.

Тексты добавлены дословно как рекомендовал drafter:
1. **Stack-list block** (1 строка): «These ENV_SETUP/ENV_BLOCKED signals apply to any stack/language/tool — Node.js, Python, Go, Rust, JVM, Ruby, .NET, mobile (iOS/Android), cloud CLIs (AWS/GCP/Azure), databases, Docker, Kubernetes, etc.» — **13 стеков** покрыты (AC-9 требует ≥5).
2. **Anti-workaround block** (1 строка): «Do not try to work around environment issues by modifying code, mocking dependencies, or skipping tests — emit the signal instead.»

Capitalisation: lowercase `any` (consistency с lowercase prose в execute.md). AC-10 case-insensitive, тест проходит.

**AC-2 (Existing format invariants — Variant D contract):** ✅ Все invariants сохранены:
- `[ENV_SETUP: description | fix_command]` (line 84) — точная строка ✓
- `[ENV_BLOCKED: description]` (line 91) — точная строка ✓
- 3 ENV_SETUP примера (`pnpm not found`, `prisma not in PATH`, `prisma client not generated`) — все на месте (line 86) ✓
- 2 ENV_BLOCKED примера (`DATABASE_URL env var not set`, `redis on port 6379 not responding`) — все на месте (line 93) ✓
- Фразы `cannot be auto-fixed`, `Then stop immediately`, `Do NOT attempt to fix the issue yourself`, `The orchestrator will create a fix task`, `signal `[ENV_SETUP]`` (Guardrails item 4) — все intact ✓
- `runner/escalation.go` — 0 строк изменено (verified `git diff`) ✓

**AC-3..AC-8 (Existing 6 prompt tests pass без модификаций):** ✅ Все 6 PASS — `TestPrompt_Execute_EnvIssuesSection`, `_EnvSetupExamples`, `_EnvBlockedExamples`, `_Rule6Updated`, `_EnvStopInstruction`, `_EnvVsBlockerDistinction`. Variant D contract intact.

**AC-9 (`TestPrompt_Execute_StackAgnosticInstruction`):** ✅ Counter-style assertion ≥5 stacks из 13 проверяемых. С wording из AC-1 — все 13 присутствуют. PASS.

**AC-10 (`TestPrompt_Execute_HasStackAgnosticPhrase`):** ✅ Case-insensitive substring `any stack/language/tool` ИЛИ `ANY stack/language/tool`. Promot имеет lowercase variant. PASS.

**AC-11 (`TestPrompt_Execute_NoWorkaroundInstruction`):** ✅ Два substring'а: `Do not try to work around` (опeners) и `modifying code` (concrete example). Оба присутствуют в anti-workaround block. PASS.

**AC-12 (`TestPrompt_Execute_EnvSizeGuard`):** ✅ Bounds [2 KB, 15 KB]. Текущий размер `executeTemplate` ~3.9 KB после wording add — внутри bounds. PASS.

**AC-13 (Golden files updated):** ✅ Через `go test -update -run "TestPrompt_Execute"` — обновлены 3 golden-файла:
- `runner/testdata/TestPrompt_Execute_KnowledgeSections.golden`
- `runner/testdata/TestPrompt_Execute_WithFindings.golden`
- `runner/testdata/TestPrompt_Execute_WithoutFindings.golden`

Diff показывает только +4 строки в каждом (2 wording-блока + 2 разделителя). Никаких CRLF / whitespace shifts.

**AC-14 (`TestRunner_checkEnvRecovery_*` regression):** ✅ Все 8 функций PASS без модификаций — parser unchanged, format unchanged, тесты используют тот же fixture format.

**AC-15 (Toolchain):** ✅ `go build/vet/test ./...` — все 8 пакетов PASS.

**Validator round 1 (CHANGES_REQUESTED) — closed by Variant D pre-fix in story file:** Validator round 1 требовал явное закрепление scope-decision в самой story. Drafter (round 2 fix) pre-fixed Variant D в story file — developer этому contract'у соответствовал.

**Scope-decisions (audit trail):**

1. **Wording placement:** Drafter рекомендовал stack-list **перед** anti-workaround, оба в самом конце `### Signals` для primacy effect. Я слегка отклонил рекомендацию: разместил после ENV_BLOCKED examples и до `[FINDINGS_INVALID]` (line 95-97 теперь). Rationale: env-related блоки логически группируются вместе; `[FINDINGS_INVALID]` — отдельная семантика (false-positive review), её разделение от env-блоков более интуитивно для модели. Drafter явно отметил «точная позиция оставлена developer'у». Decision: ACCEPTED.

2. **Capitalisation `any` vs `ANY`:** Использовал lowercase `any stack/language/tool` для consistency с lowercase prose в существующем `execute.md`. AC-10 case-insensitive — тест работает с обеими формами.

### File List

**Modified:**
- `runner/prompts/execute.md` (+4 строки): 2 wording-блока (stack-list + anti-workaround) добавлены в секцию `### Signals` между ENV_BLOCKED examples и `[FINDINGS_INVALID]`. Всё остальное содержимое секции intact.
- `runner/prompt_test.go` (+85 строк net): 4 новых теста (`TestPrompt_Execute_StackAgnosticInstruction`, `_HasStackAgnosticPhrase`, `_NoWorkaroundInstruction`, `_EnvSizeGuard`) добавлены в конец файла после `TestPrompt_Execute_EnvVsBlockerDistinction`.
- `runner/testdata/TestPrompt_Execute_KnowledgeSections.golden` (+4 строки auto-update).
- `runner/testdata/TestPrompt_Execute_WithFindings.golden` (+4 строки auto-update).
- `runner/testdata/TestPrompt_Execute_WithoutFindings.golden` (+4 строки auto-update).
- `docs/sprint-artifacts/29-2-execute-prompt-env-conventions.md` — Status: drafted → review; Dev Agent Record + Variant D Confirmation + Completion Notes + File List filled.

**NOT modified (Variant D contract):**
- `runner/escalation.go` — parser intact (verified `git diff --stat`).
- `runner/escalation_test.go` — 8 regression tests intact.
- 6 existing `TestPrompt_Execute_Env*` tests — ZERO-MODIFICATION (AC-3..AC-8).

**Added:** none (no new files).

## Code Review

**Reviewer:** code-reviewer (agent-team `epics-29-30`)
**Date:** 2026-04-26
**Verdict:** **PASS_WITH_TRACKING** (2 LOW informational, оба scope-санкционированы)

### Verification summary

| Check | Result |
|---|---|
| `go build ./...` | clean ✓ |
| `go vet ./...` | clean ✓ |
| `go test ./...` (8 packages) | all PASS ✓ |
| `go test ./runner/... -run "TestPrompt_Execute_Env*\|StackAgnostic\|HasStackAgnosticPhrase\|NoWorkaround\|EnvSizeGuard"` | **10/10 PASS** ✓ (6 existing + 4 new) |
| `go test ./runner/... -run "TestRunner_checkEnvRecovery"` | **8/8 PASS** ✓ (regression intact, AC-14) |
| `gofmt -l` | empty ✓ |
| `git diff --stat runner/escalation.go` | **empty** ✓ (Variant D parser-intact contract) |
| `git diff --stat runner/testdata/` | 3 files × +4 lines = **12 insertions** ✓ (no CRLF shifts) |
| `wc -c runner/prompts/execute.md` | **4572 bytes** (within bounds [2 KB, 15 KB]) ✓ |

### Variant D contract verification

| Invariant | Status |
|---|---|
| `runner/escalation.go` parser unchanged | empty diff ✓ |
| `[ENV_SETUP: description \| fix_command]` line 84 (literal) | preserved ✓ |
| `[ENV_BLOCKED: description]` line 91 (literal) | preserved ✓ |
| 3 ENV_SETUP examples (pnpm/prisma_PATH/prisma_generated) line 86 | preserved ✓ |
| 2 ENV_BLOCKED examples (DATABASE_URL/redis port 6379) line 93 | preserved ✓ |
| 6 existing `TestPrompt_Execute_Env*` tests ZERO-MODIFICATION | confirmed via PASS ✓ |
| 8 regression `TestRunner_checkEnvRecovery_*` PASS | confirmed ✓ |

### AC compliance

- **AC-1** ✓ — Stack-agnostic + anti-workaround wording added в `### Signals` секции (lines 96, 98) после ENV_BLOCKED examples.
- **AC-2** ✓ — Existing format invariants preserved (Variant D contract intact).
- **AC-3..AC-8** ✓ — 6 existing prompt tests PASS без модификаций (ZERO-MODIFICATION verified via verbose run).
- **AC-9** ✓ — `TestPrompt_Execute_StackAgnosticInstruction` counter-style ≥5 stacks (13 mentioned: Node.js/Python/Go/Rust/JVM/Ruby/.NET/iOS/Android/AWS/GCP/Azure/Docker/Kubernetes).
- **AC-10** ✓ — `TestPrompt_Execute_HasStackAgnosticPhrase` case-insensitive `any stack/language/tool` substring.
- **AC-11** ✓ — `TestPrompt_Execute_NoWorkaroundInstruction` two-substring (`Do not try to work around` + `modifying code`).
- **AC-12** ✓ — `TestPrompt_Execute_EnvSizeGuard` size 4572 bytes within [2 KB, 15 KB] bounds.
- **AC-13** ✓ — 3 golden files auto-updated through `-update` flag; diff = 12 lines (4 lines × 3 files); no CRLF/whitespace shifts.
- **AC-14** ✓ — 8/8 `TestRunner_checkEnvRecovery_*` regression PASS без модификаций.
- **AC-15** ✓ — full toolchain green.

### Structural correctness

execute.md changes (lines 96, 98) — exactly +4 lines (2 wording-блока + 2 разделителя):
```
+These ENV_SETUP/ENV_BLOCKED signals apply to any stack/language/tool — Node.js, Python, Go, Rust, JVM, Ruby, .NET, mobile (iOS/Android), cloud CLIs (AWS/GCP/Azure), databases, Docker, Kubernetes, etc.
+
+Do not try to work around environment issues by modifying code, mocking dependencies, or skipping tests — emit the signal instead.
+
```

Wording placement: между ENV_BLOCKED examples (lines 91-94) и `[FINDINGS_INVALID]` (line 99). Все existing examples / format templates / phrases visible at expected line numbers (84, 86-87, 91, 93-94).

### Findings

**[LOW-informational, scope-санкционировано] Wording placement design choice:**
- Developer placed 2 wording blocks между ENV_BLOCKED examples и `[FINDINGS_INVALID]` (line 96-98), не в самом конце `### Signals` (drafter рекомендовал primacy effect).
- Drafter explicitly stated «точная позиция оставлена developer'у» (Tasks 1.4, AC-1, Edge cases #1).
- Developer rationale (scope-decision #1): env-related блоки логически группируются вместе; `[FINDINGS_INVALID]` — отдельная семантика (false-positive review), её разделение от env-блоков более интуитивно для модели.
- **Severity LOW** — valid alternative interpretation within drafter's stated freedom; logical rationale documented.

**[LOW-informational, scope-санкционировано] Capitalisation `any` lowercase:**
- Developer chose lowercase `any stack/language/tool` для consistency с lowercase prose conventions в existing `execute.md`. AC-1 рекомендация имела `ANY` (uppercase emphasis).
- AC-10 case-insensitive — test proходит обе формы (`any` ИЛИ `ANY`).
- Drafter explicitly noted «Capitalization `any` vs `ANY`» как Edge cases #3 «Drafter рекомендует строчные `any stack/language/tool` для consistency».
- **Severity LOW** — preference aligned с drafter's recommendation; не bug.

### Design decisions audit (2)

1. **Wording placement** — ACCEPTED-with-note. Valid alternative interpretation within drafter's stated freedom; logical grouping rationale documented.
2. **Capitalisation `any`** — ACCEPTED. Consistency с lowercase prose convention; AC-10 case-insensitive accepts both forms.

### Validator findings handling

- **Validator round 1 (CHANGES_REQUESTED)** requested explicit Variant D scope-fix в самой story → drafter pre-fixed Variant D contract в story file (Design Choices Fixed by Drafter section).
- Developer соответствовал pre-fixed contract'у точно. Round-trip negotiation closed.

### Critical rules enforcement

- ✓ Doc-comments match code (4 new tests reference «Story 29-2 (E-2a)» + AC).
- ✓ Error wrapping: N/A (wording-only change).
- ✓ Test ALL AC-enumerated scenarios: 4/4 new tests for AC-9..AC-12; 6/6 existing для AC-3..AC-8; 8/8 regression для AC-14.
- ✓ DRY: existing setup pattern (`executeReplacements()` + `AssemblePrompt`) reused — no new boilerplate.
- ✓ Test naming: `Test<Func>_<Scenario>` consistent с `TestPrompt_Execute_*` family.
- ✓ errors.As: N/A.
- ✓ Coverage runner not lowered (only added).
- ✓ Production code claim verification (Story D.5 pattern): empty `git diff --stat runner/escalation.go` + 8/8 regression PASS — двойная защита Variant D contract.
- ✓ Symmetric assertions:
  - AC-9 counter-style robust + AC-10 точечный canonical — two directions of same semantics
  - AC-11 positive prohibition + 2 substring concreteness
  - AC-12 size double-bound (15 KB upper + 2 KB sanity floor) — pattern test-templates-review.md / Story 30-1 LOW#6
- ✓ Test patterns:
  - Counter-style assertion для multiple instances (AC-9: ≥5 из 13)
  - Case-insensitive accept (AC-10: ANY/any branches)
  - Constraint instruction assertions (AC-11: текст constraint, не keywords)
  - Size guard bounds (AC-12: upper + sanity floor)

### Verdict rationale

PASS_WITH_TRACKING — production code минимальный (+4 строки в execute.md, 0 Go-code outside tests), Variant D contract строго соблюдён (parser intact + format intact + 5 examples intact + 6 existing prompt tests ZERO-MODIFICATION + 8 regression PASS), 4 новых теста с symmetric assertions (counter-style + case-insensitive + two-substring + double-bound), golden updates чистые (12 lines, no CRLF shifts), validator round 1 round-trip закрыт через drafter pre-fix. Excellent execution of pre-fixed scope contract.

2 LOW informational findings (wording placement + lowercase `any`) — оба scope-санкционированы within drafter's stated freedom; logical rationale documented; **not blocking**.

Документировать в retro: pattern «pre-fix scope-decisions в story file (Variant D)» успешно применён для Story 29-2 — устраняет round-trip negotiation сложность когда tech-spec расходится с existing infrastructure.


