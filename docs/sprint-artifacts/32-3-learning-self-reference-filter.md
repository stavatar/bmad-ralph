# Story 32-3: Фильтр самореферентных LEARNING-записей

Status: Draft → Validation

## Story

Как помощник Клод, исполняющий задачи в проекте codeLearnPlatform, я хочу не получать в primacy-zone (`__LEARNINGS_CONTENT__`) собственные старые записи о тулинге ралфа (например, `tooling: extract-insights misdispatched`, `orchestrator gate not wired`, `chore-commit pattern`), потому что они создают петлю промптинга: я вижу свои старые наблюдения → пишу похожие новые → следующий запуск получает ещё больше → петля усиливается. В production smoke-test 2026-04-27 эта петля дала 39 повторов `extract-insights` за 2 часа на одной задаче.

## Контекст

### Триггер story (Bug H-3)

Production smoke-test 2026-04-27 на codeLearnPlatform: 39 упоминаний `extract-insights` в WARN-логах LEARNINGS.md (записи `tooling: extract-insights misdispatched` накапливались в файле). На задаче `task:067935` — dispatched 15 раз подряд по словам самого помощника-исполнителя.

**Это не код-баг ралфа** — `extract-insights` подсистемы в Go-коде **нет**. Это **петля промптинга**:
1. Помощник Клод-исполнитель имеет в primacy-zone `__LEARNINGS_CONTENT__` (содержимое LEARNINGS.md с реверсной сортировкой recency-first per `knowledge/read.go:44-47`).
2. В этом содержимом есть записи вида `## tooling: extract-insights misdispatched on task:02fefe [review, runner/runner_test.go:42]`.
3. Помощник, видя эти записи, **сам пишет похожие новые записи** через свои собственные tool calls (`Edit` LEARNINGS.md) в текущей сессии.
4. Каждый следующий ралф-запуск получает ещё больше таких записей в primacy-zone → петля усиливается.

**Решение:** фильтрация самореферентных записей **на инъекции** (не на write-time): они **остаются** в LEARNINGS.md (пусть distill их обработает per Story 32-5), но **не попадают** в `__LEARNINGS_CONTENT__` placeholder.

### Структура LEARNINGS entry (важно для filter semantics)

`runner/knowledge_write.go:49`:
```go
// headerRegex matches lesson entry headers: ## category: topic [citation]
var headerRegex = regexp.MustCompile(`^##\s+(\w[\w-]*):\s+(.+?)\s+\[(.+)\]$`)
```

**Format entry:**
```
## category: topic [citation]
<body content, may span multiple lines>
<...>
```

**Category — первый capture group regex'а** (`\w[\w-]*` — word characters + hyphens, без `:` или `/`). Реальные примеры (из production smoke-test'а LEARNINGS.md):
- `## tooling: extract-insights misdispatched on task:02fefe [review, runner/runner_test.go:42]` — category=`tooling`, topic=`extract-insights ...`.
- `## errors: Missing await in async function [review, src/auth.ts:120]` — category=`errors`, topic=`Missing await ...`.
- `## runner-internal/dirty-state-recovery: ralph dirty restore [review, runner/runner.go:300]` — **гипотетически**, если ralph-internal таги используют `/` разделитель.

### Path-prefix vs тегов через `:` — какая реальность?

**Critical для AC-1 design:** team-lead brief предполагает что category может быть `runner/dirty-state-recovery` (с `/`). НО `headerRegex` требует `\w[\w-]*` — `\w` это `[A-Za-z0-9_]`, **БЕЗ** `/`. Значит реальный production format либо:
- (1) `## runner: dirty-state-recovery ...` — category=`runner`, topic=`dirty-state-recovery ...`. **Path-prefix `runner/` НЕ матчит** (нет `/`).
- (2) `## runner_dirty_state_recovery: foo ...` — category=`runner_dirty_state_recovery` (без `/`). Path-prefix `runner/` всё ещё не матчит.
- (3) Если LLM пишет `## runner/dirty-state-recovery: foo` — `headerRegex.MatchString` возвращает **false** (regex требует `\w` = no `/`), entry парсится как orphan/needs-formatting (`## runner/...` → не матчит → entry получает `[needs-formatting]` per Story 6.4 logic).

**Decision:** AC-1 path-prefix check работает на **полной первой строке заголовка** (substring match на `## ralph/`, `## runner/`, etc.) — это устойчивее к парсинговым edge-case'ам и ловит и (3) сценарий (записи с invalid format'ом которые LLM генерирует на основе primacy-zone образцов). Альтернатива (только category match через regex parse) более precise но пропустит entries которые не парсятся как valid.

**Уточнение в spec'е (не в Epic spec):** prefix `runner/` сравнивается со **строкой заголовка после `## `** — не с текстом category из regex parse. Случаи:
- `## ralph/plan-mode: foo [...]` → header_text=`ralph/plan-mode: foo`, lowercased `ralph/plan-mode: foo` — `strings.HasPrefix("ralph/plan-mode: foo", "ralph/")` = **true**. ✓
- `## runner: dirty-state-recovery ...` → header_text=`runner: dirty-state-recovery ...`, lowercased — `strings.HasPrefix(..., "runner/")` = **false** (`runner:`, не `runner/`). Не матчит — это **canonical category**, не self-referential.
- `## runner-internal/sprint-rotate: foo [...]` → matches `runner-internal/`. ✓
- `## ralph-tooling/distill-fail: foo [...]` → matches `ralph-tooling/`. ✓

Это разделяет «categories которые LLM придумал на лету используя `/` separator» (Bug H-3 паттерн) от **canonical** categories (`runner`, `errors`, `testing` и т.п. без `/` после).

### Где встроить filter

`knowledge/read.go:75-78`:
```go
if err == nil {
    valid, _ := ValidateLearnings(projectRoot, string(learningsData))
    replacements["__LEARNINGS_CONTENT__"] = valid
}
```

Filter добавляется **после** `ValidateLearnings` (которая уже отделяет stale citations) и **до** assignment в map. Сигнатура `BuildKnowledgeReplacements` расширяется параметром `cfg *config.Config` (или новой версией функции `BuildKnowledgeReplacementsWithConfig` для обратной совместимости — см. AC).

### Существующие callsite'ы `BuildKnowledgeReplacements`

```bash
$ grep -rn "BuildKnowledgeReplacements\|buildKnowledgeReplacements" runner/ knowledge/
```
- `knowledge/read.go:63 BuildKnowledgeReplacements` — declaration.
- `runner/knowledge_read.go:18 buildKnowledgeReplacements` — wrapper (re-wraps errors).

Сигнатура изменится → нужно мигрировать **оба** места и все callsite'ы wrapper'а.

```bash
$ grep -rn "buildKnowledgeReplacements(" runner/
```
**Need to verify в T1.** (Скан показывает что wrapper вызывается из нескольких мест в runner.go — точные line refs см. T1.)

### Существующие инварианты (не ломать)

- `ValidateLearnings` (`knowledge/read.go:16`) reverse-order recency-first invariant сохраняется — filter работает после ValidateLearnings.
- Stale citations не ломаются — filter работает только на entries которые прошли citation check.
- `__LEARNINGS_CONTENT__` placeholder семантика (текстовый блок entries разделённых `\n## `) — filter сохраняет splitSections/joinSections format.
- `LessonEntry` struct и `headerRegex` (`runner/knowledge_write.go:49`) — НЕ меняем (это write-side validation; filter работает на текстовом уровне sections).

## Acceptance Criteria

### Структурные изменения (AC-1..AC-4)

**AC-1 (двухуровневый фильтр FilterSelfReferentialLearnings):** В `knowledge/read.go` объявлен helper:
```go
// FilterSelfReferentialLearnings excludes self-referential ralph-internal
// LEARNINGS entries from injection content. An entry is "self-referential"
// when ANY of:
//   (a) Path-prefix evergreen: section's first heading line (lowercased,
//       after "## " strip) starts with one of the prebuilt prefixes:
//         ["ralph/", "runner/", "ralph-internal/", "ralph-tooling/"]
//       Catches ALL future ralph-internal tags without code change.
//   (b) Configurable list: section's category (per headerRegex first capture
//       group) lowercase-equals one of cfg.LearningSelfReferentialTags
//       (after lowercasing both sides). Default tags:
//         ["orchestrator", "extract-insights", "chore-commit", "needs-formatting"]
//       Match semantics: case-insensitive comparison via strings.EqualFold,
//       NOT arbitrary substring. Tag "orchestrator" matches category
//       "Orchestrator" but does NOT match category "orchestration-helper".
//
// Behavior:
//   - Empty input → empty output, droppedCount=0.
//   - Sections that don't parse as headers (orphan first-paragraph,
//     malformed entries) pass through unchanged (filter is conservative;
//     when in doubt, preserve).
//   - Returns (filteredContent string, droppedCount int).
//   - Section order preserved relative to input (filter only removes,
//     never reorders).
//
// Story 32-3 (Bug H-3): closes self-reinforcing primacy-zone loop where
// LLM observes its own ralph-internal entries and writes more of them.
func FilterSelfReferentialLearnings(content string, configurableTags []string) (filtered string, droppedCount int)
```

Реализация:
1. Если `content == ""` → return `("", 0)`.
2. `sections := splitSections(content)` (используем существующий internal helper в `knowledge/read.go:122`).
3. Для каждой секции:
   - Извлечь первую строку начинающуюся с `## ` (через `strings.Split(section, "\n")[0]` если match'ит, или iterate; canonical pattern в `extractCitationFile` line 151-154).
   - **Path-prefix check (a):** `headerLine := strings.ToLower(strings.TrimPrefix(firstLine, "## "))`; if any prefix from `selfReferentialPathPrefixes` `strings.HasPrefix(headerLine, prefix)` → skip section.
   - **Configurable list check (b):** parse category через `runner/knowledge_write.go:headerRegex` analogue — но `knowledge/` пакет НЕ зависит от `runner/`. **Decision:** объявить локальный regex в `knowledge/read.go` (копия pattern с doc-comment'ом «mirrors runner/knowledge_write.go:headerRegex»). Если parse дал category, и `slices.ContainsFunc(configurableTags, func(t string) bool { return strings.EqualFold(category, t) })` истинно → skip section.
   - Иначе → keep section.
4. Подсчёт `droppedCount`.
5. `filtered := joinSections(keptSections)`.

Var declarations:
```go
// selfReferentialPathPrefixes are evergreen markers identifying ralph-internal
// LEARNINGS entries via heading prefix. Lowercased for case-insensitive match.
var selfReferentialPathPrefixes = []string{
    "ralph/",
    "runner/",
    "ralph-internal/",
    "ralph-tooling/",
}

// learningHeaderRegex mirrors runner/knowledge_write.go:headerRegex —
// extracts category (first capture group) from "## category: topic [citation]".
var learningHeaderRegex = regexp.MustCompile(`^##\s+(\w[\w-]*):\s+(.+?)\s+\[(.+)\]$`)
```

**AC-1b (config field LearningSelfReferentialTags):** В `config/config.go`:
1. Поле в `Config struct`:
   ```go
   LearningSelfReferentialTags []string `yaml:"learning_self_referential_tags"`
   ```
   Расположение: рядом с `LearningsBudget` (`config/config.go` существующее поле — verifier'у предложит точную line).
2. Exported default:
   ```go
   // DefaultLearningSelfReferentialTags lists categories considered
   // self-referential by default (Story 32-3 Bug H-3). Operators may extend
   // via cfg.LearningSelfReferentialTags in config file.
   var DefaultLearningSelfReferentialTags = []string{
       "orchestrator",
       "extract-insights",
       "chore-commit",
       "needs-formatting",
   }
   ```
   Расположение: рядом с `DefaultDiagnosticModelEscalation` (`config/config.go:176`).
3. `applyDefaults` (или соответствующая existing функция) — defensive copy при zero-value:
   ```go
   if len(cfg.LearningSelfReferentialTags) == 0 {
       cfg.LearningSelfReferentialTags = append([]string{}, DefaultLearningSelfReferentialTags...)
   }
   ```
   Defensive copy предотвращает mutation глобального default'а если caller модифицирует поле.
4. `Validate` — проверки:
   - Каждый tag в slice non-empty (`strings.TrimSpace(tag) != ""`); если empty — error `"learning_self_referential_tags[%d] is empty"`.
   - Tags не дублируются (case-insensitive check); если дубликат — error `"learning_self_referential_tags has duplicate entry: %q"`.
   - Tags не содержат `:` или `/` (это **категории**, а не path-prefixes — для path-prefix используется hardcoded array); если — error `"learning_self_referential_tags[%d] = %q must not contain ':' or '/' (use hardcoded path-prefix list for those)"`.

**AC-1c (defaults.yaml):** `config/defaults.yaml` после `learnings_budget: 200` (line 16) добавить:
```yaml
learning_self_referential_tags:
  - orchestrator
  - extract-insights
  - chore-commit
  - needs-formatting
```

**AC-2 (заменено на рефакторинг подхода — substring match):** Epic spec v2.1 AC-2 переформулирован: **substring-match через `strings.HasPrefix(strings.ToLower(category), strings.ToLower(tag) + ":")` отвергнут** в пользу более чистого `strings.EqualFold(category, tag)`. Обоснование в Dev Notes.

**Reasoning:** Header format уже даёт чистое разделение `category:topic`. Если `category == "orchestrator"`, то `category + ":"` = `"orchestrator:"` — но это уже **не нужен** разделитель, потому что category extracted regex'ом без `:`. Сравнение через `EqualFold` точное и не подвержено substring-collision (например `ortho-tracker` НЕ совпадает с `orth`).

Path-prefix остаётся через `strings.HasPrefix` потому что там реально работает с full header line (включая часть `: topic`), не только с category.

**AC-3 (exclude из placeholder):** В `knowledge/read.go:75-78` `BuildKnowledgeReplacements` block расширяется:
```go
if err == nil {
    valid, _ := ValidateLearnings(projectRoot, string(learningsData))
    filtered, droppedCount := FilterSelfReferentialLearnings(valid, cfg.LearningSelfReferentialTags)
    if droppedCount > 5 {
        // AC-4 WARN — see below
        if log != nil {
            log.Warn("filtered self-referential learnings",
                "dropped_count", droppedCount,
                "kept_section_count", strings.Count(filtered, "\n## "),
            )
        }
    }
    replacements["__LEARNINGS_CONTENT__"] = filtered
}
```

**Сигнатура `BuildKnowledgeReplacements` изменяется:**
```go
// Было:
func BuildKnowledgeReplacements(projectRoot string) (map[string]string, *string, error)
// Становится:
func BuildKnowledgeReplacements(projectRoot string, cfg *config.Config, log *RunLogger) (map[string]string, *string, error)
```

Новые параметры:
- `cfg *config.Config` — для `LearningSelfReferentialTags`.
- `log *RunLogger` — для AC-4 WARN; nil-safe.

**Decision:** добавить `cfg` напрямую (не интерфейс / не функциональный параметр) — это единственный consumer config внутри `knowledge/`, и зависимость естественна. **НО** это создаёт `knowledge → config` импорт. Проверим что не нарушает CLAUDE.md Architecture Rules: «config = leaf package (depends on nothing)». Да, leaf — `knowledge` может на него полагаться без cycle.

**`runner/knowledge_read.go:18 buildKnowledgeReplacements` wrapper** обновлён аналогично: принимает `cfg *config.Config` и `log *RunLogger`, проксирует в `knowledge.BuildKnowledgeReplacements`.

**AC-4 (WARN если > 5 dropped):** Если `droppedCount > 5` за одну инъекцию — `log.Warn(...)` per code AC-3 (выше). Threshold `5` — magic number, объявить константой:
```go
// MaxSelfReferentialDropsBeforeWarn is the threshold above which filtering
// emits WARN — signal that the LEARNINGS petля is growing, prompting human
// review or distill cycle adjustment (Story 32-3 + 32-5 interaction).
const MaxSelfReferentialDropsBeforeWarn = 5
```
Расположение: в `knowledge/read.go` рядом с filter helper.

### Тесты (AC-5..AC-6c)

**AC-5 (excludes orchestrator):** `TestFilterSelfReferentialLearnings_ExcludesOrchestrator`:
```go
content := `## tooling: extract-insights misdispatched on task:02fefe [review, foo.go:1]
body 1

## errors: Missing await in async function [review, src/auth.ts:120]
body 2

## tooling: extract-insights orchestrator gate not wired [review, foo.go:2]
body 3

## prisma: schema migration safety [review, prisma/schema.prisma:5]
body 4

## tooling: extract-insights chore-commit pattern [review, foo.go:3]
body 5
`
filtered, dropped := FilterSelfReferentialLearnings(content, []string{"extract-insights", "chore-commit"})
// dropped == 3 (3 entries с category="tooling" + topic startswith "extract-insights" or contains "chore-commit"
//  — но waitcategory == "tooling", не "extract-insights"; так что match'ить надо ПО categories
//  не по topic substring. Спека выше использует extracted category — давайте уточним fixture.)
```

**Уточнение fixture per AC-1 semantics:** filter работает **на category** (после regex parse), не на topic substring. Поэтому для теста orchestrator-фильтра fixture должна иметь записи с category-полем `extract-insights`:
```go
content := `## extract-insights: misdispatched on task:02fefe [review, foo.go:1]
body 1

## errors: Missing await in async function [review, src/auth.ts:120]
body 2

## extract-insights: orchestrator gate not wired [review, foo.go:2]
body 3

## prisma: schema migration safety [review, prisma/schema.prisma:5]
body 4

## chore-commit: empty fixation pattern [review, runner/runner.go:3]
body 5
`
filtered, dropped := FilterSelfReferentialLearnings(content, []string{"extract-insights", "chore-commit", "needs-formatting", "orchestrator"})
// Expected: dropped == 3 (1 + 1 extract-insights + 1 chore-commit)
//           filtered содержит только errors:Missing await + prisma:schema migration safety
```

Assertions:
- `dropped == 3`.
- `strings.Count(filtered, "\n## errors:") == 1` (sanity: errors entry preserved).
- `strings.Count(filtered, "\n## prisma:") == 1`.
- `!strings.Contains(filtered, "extract-insights")`.
- `!strings.Contains(filtered, "chore-commit")`.

**AC-6 (preserves domain entries):** `TestFilterSelfReferentialLearnings_PreservesDomainEntries`:
```go
content := `## errors: Missing await in async function [review, src/auth.ts:120]
body 1

## prisma: schema migration safety [review, prisma/schema.prisma:5]
body 2

## jose: JWT verification edge cases [review, src/jwt.ts:42]
body 3

## jwt: token expiry handling [review, src/jwt.ts:55]
body 4

## testing: snapshot-vs-real DB [review, tests/db.test.ts:1]
body 5
`
filtered, dropped := FilterSelfReferentialLearnings(content, DefaultLearningSelfReferentialTags)
// Expected: dropped == 0, filtered == content (unchanged)
```

Assertions:
- `dropped == 0`.
- `filtered == content` (либо `strings.TrimSpace(filtered) == strings.TrimSpace(content)` для tolerance к trailing newline).

**AC-6b (path-prefix catches future tags):** `TestFilterSelfReferentialLearnings_PathPrefixCatchesFutureTags`:
```go
content := `## runner/dirty-state-recovery: ralph dirty restore behavior [review, runner/runner.go:300]
body 1

## ralph/plan-mode: bmad mode primacy ordering [review, plan/plan.go:42]
body 2

## ralph-internal/sprint-rotate: epic_regen between iterations [review, runner/escalation.go:1908]
body 3

## errors: Missing await in async function [review, src/auth.ts:120]
body 4
`
// configurableTags=[]string{} (empty — testing ONLY path-prefix branch)
filtered, dropped := FilterSelfReferentialLearnings(content, []string{})
// Expected: dropped == 3 (все три ralph-internal через path-prefix)
//           filtered содержит только errors:Missing await
```

Assertions:
- `dropped == 3`.
- `!strings.Contains(filtered, "runner/")`.
- `!strings.Contains(filtered, "ralph/plan-mode")`.
- `!strings.Contains(filtered, "ralph-internal/")`.
- `strings.Contains(filtered, "errors: Missing await")`.

**AC-6c (configurable list extension):** `TestFilterSelfReferentialLearnings_ConfigurableListExtension`:
```go
content := `## future-internal-tag: foo [review, runner/runner.go:42]
body 1

## errors: bar [review, src/foo.ts:10]
body 2
`
// Custom tags only — НЕ defaults.
filtered, dropped := FilterSelfReferentialLearnings(content, []string{"future-internal-tag"})
// Expected: dropped == 1 (future-internal-tag filtered)
//           errors entry preserved
```

Assertions:
- `dropped == 1`.
- `strings.Contains(filtered, "errors: bar")`.
- `!strings.Contains(filtered, "future-internal-tag")`.

**AC-6d (empty input edge):** `TestFilterSelfReferentialLearnings_EmptyContent`:
- `FilterSelfReferentialLearnings("", DefaultLearningSelfReferentialTags)` → `("", 0)`.

**AC-6e (orphan first-paragraph preserved):** `TestFilterSelfReferentialLearnings_OrphanFirstParagraph`:
```go
content := `# LEARNINGS

This is a top-of-file paragraph without ## header.

## errors: Missing await [review, src/auth.ts:120]
body
`
filtered, _ := FilterSelfReferentialLearnings(content, DefaultLearningSelfReferentialTags)
// Orphan first paragraph preserved (per ValidateLearnings + splitSections semantics)
// errors entry preserved (category not in tags)
```

Assertions: `strings.Contains(filtered, "# LEARNINGS")`, `strings.Contains(filtered, "errors: Missing await")`.

**AC-6f (case-insensitive match):** `TestFilterSelfReferentialLearnings_CaseInsensitive`:
```go
content := `## EXTRACT-INSIGHTS: misdispatched [review, foo.go:1]
body 1

## Ralph/PLAN-MODE: foo [review, plan/plan.go:42]
body 2
`
filtered, dropped := FilterSelfReferentialLearnings(content, []string{"extract-insights"})
// Both must be filtered — config tag check is case-insensitive (via EqualFold);
// path-prefix check is case-insensitive (via ToLower of header line).
```

Assertions: `dropped == 2`, `filtered` пустой (или whitespace-only).

**AC-6g (config Validate — duplicate tags):** `TestConfig_Validate_LearningSelfReferentialTags_Duplicate`:
```go
cfg.LearningSelfReferentialTags = []string{"orchestrator", "ORCHESTRATOR"}
err := cfg.Validate()
// err != nil; err.Error() contains "duplicate"
```

**AC-6h (config Validate — invalid tag with separator):** `TestConfig_Validate_LearningSelfReferentialTags_InvalidSeparator`:
```go
cfg.LearningSelfReferentialTags = []string{"runner/dirty-state"}
err := cfg.Validate()
// err != nil; err.Error() contains "must not contain ':' or '/'"
```

**AC-6i (config defaults applied):** `TestConfig_Defaults_LearningSelfReferentialTags`:
```go
// Load() без CLI flags
cfg, _ := config.Load(...)
// cfg.LearningSelfReferentialTags == DefaultLearningSelfReferentialTags
// Length == 4, contains "orchestrator", "extract-insights", "chore-commit", "needs-formatting"
```

**AC-6j (BuildKnowledgeReplacements integration):** `TestBuildKnowledgeReplacements_FiltersSelfReferential`:
```go
// Setup: LEARNINGS.md содержит 5 entries — 3 self-referential (extract-insights, chore-commit, ralph/foo)
// + 2 domain (errors, prisma).
// cfg = &config.Config{LearningSelfReferentialTags: DefaultLearningSelfReferentialTags}
// log = nil (test simplicity)

replacements, _, err := BuildKnowledgeReplacements(tmpDir, cfg, nil)
content := replacements["__LEARNINGS_CONTENT__"]
// Expected: content содержит "errors:" и "prisma:", не содержит "extract-insights" / "chore-commit" / "ralph/"
```

### Production verification (AC-7)

**AC-7 (production verification):** Следующий smoke-test после деплоя 32-3:
1. `grep -c "extract-insights" LEARNINGS.md` → ≤2 в primacy-zone (`__LEARNINGS_CONTENT__`). Сама LEARNINGS.md может содержать legacy entries — distill их обработает.
2. `grep -c "filtered self-referential learnings" ralph-stderr.log` — telemetry: сколько раз WARN сработал. ≥0 (нормально 0 если filter eliminates loop вначале; >0 в первой итерации после deploy показывает что legacy entries фильтруются).
3. **Главный критерий:** в LEARNINGS.md следующего запуска новые entries про `extract-insights` НЕ накапливаются (петля затухает).

## Tasks / Subtasks

- [ ] **T1 (read prior art):**
  - `knowledge/read.go` целиком (177 строк) — `ValidateLearnings`, `BuildKnowledgeReplacements`, `splitSections`, `joinSections`, `extractCitationFile`.
  - `runner/knowledge_read.go` (25 строк) — wrapper.
  - `runner/knowledge_write.go:14-55` — header regex и константы.
  - `runner/runner.go:3629-3641` — `getLearningsContent`.
  - `runner/runner.go` callsite'ы `buildKnowledgeReplacements(` — **4 production места** (verified grep'ом по HEAD):
    - **`:204`** — review knowledge build path (Story 6.2 / 30-1: `__LEARNINGS_CONTENT__` overridden to "" для review).
    - **`:1442`** — main execute knowledge fetch.
    - **`:1721`** — fresh re-fetch (resume / re-evaluation path).
    - **`:3370`** — once-knowledge load (single-shot path).
  - `runner/knowledge_read_test.go` — **9 test callsite'ов** wrapper'а `buildKnowledgeReplacements`: lines **160, 199, 229, 258, 321, 333, 361, 387, 410**. Все 9 функций требуют миграции под расширенную сигнатуру (см. Adapt Notice ниже).
  - `runner/serena.go:134` — другой consumer `__LEARNINGS_CONTENT__` (через `opts.Learnings` — НЕ через `BuildKnowledgeReplacements`; не затрагивается напрямую AC-3, но **проверить нет ли двойного источника**).
  - `runner/escalation.go:937, 1088, 1161, 1539, 1997, 2080` — callsite'ы `getLearningsContent` (НЕ через placeholder; не затрагиваются прямым AC-3, но **отметить в Dev Notes** что Story 32-3 фильтрует ТОЛЬКО placeholder path; escalation handlers видят raw LEARNINGS).
  - `config/config.go:36-38, 110, 155-176, 241-244, 494-510` — patterns для добавления Config field + Default + applyDefaults + Validate.
  - `config/config_test.go:1176, 1201, 1256` — patterns для тестов на defaults + validation.
  - `config/defaults.yaml:16` — образец default-yaml entry (`learnings_budget: 200`).
  - `.claude/rules/test-assertions-base.md` — count assertions, symmetric pair.

- [ ] **T2 (FilterSelfReferentialLearnings + constants):** В `knowledge/read.go` объявить:
  - `var selfReferentialPathPrefixes` (4 элемента).
  - `var learningHeaderRegex`.
  - `const MaxSelfReferentialDropsBeforeWarn = 5`.
  - `func FilterSelfReferentialLearnings(content string, configurableTags []string) (string, int)`.

  Doc-comments по AC-1 (включая точное описание behavior, edge cases, mirror-with-write-side note).

- [ ] **T3 (расширить BuildKnowledgeReplacements):** Сигнатура `BuildKnowledgeReplacements` принимает `cfg *config.Config, log *RunLogger`. Body вызывает `FilterSelfReferentialLearnings` после `ValidateLearnings`. WARN-логирование при >5 drops. **Import**: `knowledge` теперь импортирует `config` (leaf — допустимо). **Import**: `knowledge` импортирует `runner` для `RunLogger`? **Decision:** нет — `RunLogger` определён в `runner/`, что создаст cycle. **Mitigation:** определить `Logger` interface локально в `knowledge/` пакете:
  ```go
  // Logger is the minimum interface BuildKnowledgeReplacements needs from
  // its caller. runner.RunLogger satisfies this interface; tests pass nil.
  type Logger interface {
      Warn(msg string, kvs ...any)
  }
  ```
  Сигнатура: `BuildKnowledgeReplacements(projectRoot string, cfg *config.Config, log Logger) (map[string]string, *string, error)`. Caller передаёт `r.logger()` (компилятор verify'нет satisfaction).

- [ ] **T4 (мигрировать wrapper и callsite'ы):** `runner/knowledge_read.go:18 buildKnowledgeReplacements` принимает `(projectRoot string, cfg *config.Config, log *RunLogger)`, проксирует в `knowledge.BuildKnowledgeReplacements` (callsite line `runner/knowledge_read.go:19`).

  **Точная enumeration scope миграции (15 callsite'ов total — verified grep'ом по HEAD):**

  | # | File | Line | Тип |
  |---|---|---|---|
  | 1 | `runner/knowledge_read.go` | 18 | Wrapper declaration (signature update) |
  | 2 | `runner/knowledge_read.go` | 19 | `knowledge.BuildKnowledgeReplacements(...)` proxy call |
  | 3 | `runner/runner.go` | 204 | Production: review knowledge path (Story 30-1) |
  | 4 | `runner/runner.go` | 1442 | Production: main execute knowledge fetch |
  | 5 | `runner/runner.go` | 1721 | Production: fresh re-fetch |
  | 6 | `runner/runner.go` | 3370 | Production: once-knowledge load |
  | 7-15 | `runner/knowledge_read_test.go` | 160, 199, 229, 258, 321, 333, 361, 387, 410 | 9 test invocations |

  **Production callsite'ы (#3-#6)** передают `r.Cfg` и `r.logger()` (либо `rc.Cfg` / `rc.Logger` в зависимости от scope доступа).

  **Test callsite'ы (#7-#15)** передают `&config.Config{LearningSelfReferentialTags: nil}` (или предметный slice если test-сценарий требует filter behavior) и `nil` для `log` параметра.

- [ ] **T5 (config field + defaults):**
  - В `config/config.go` объявить `LearningSelfReferentialTags []string` поле, `DefaultLearningSelfReferentialTags` exported var, `applyDefaults` defensive-copy, `Validate` 3 проверки (empty, duplicate, separator).
  - В `config/defaults.yaml:17` (после `learnings_budget`) добавить `learning_self_referential_tags` ключ с 4 default tags.

- [ ] **T6 (тесты — 10+ функций):**
  - `TestFilterSelfReferentialLearnings_ExcludesOrchestrator` (AC-5).
  - `TestFilterSelfReferentialLearnings_PreservesDomainEntries` (AC-6).
  - `TestFilterSelfReferentialLearnings_PathPrefixCatchesFutureTags` (AC-6b).
  - `TestFilterSelfReferentialLearnings_ConfigurableListExtension` (AC-6c).
  - `TestFilterSelfReferentialLearnings_EmptyContent` (AC-6d).
  - `TestFilterSelfReferentialLearnings_OrphanFirstParagraph` (AC-6e).
  - `TestFilterSelfReferentialLearnings_CaseInsensitive` (AC-6f).
  - `TestConfig_Validate_LearningSelfReferentialTags_Duplicate` (AC-6g).
  - `TestConfig_Validate_LearningSelfReferentialTags_InvalidSeparator` (AC-6h).
  - `TestConfig_Defaults_LearningSelfReferentialTags` (AC-6i).
  - `TestBuildKnowledgeReplacements_FiltersSelfReferential` (AC-6j) — **integration**, в `knowledge/read_test.go` или `runner/knowledge_read_test.go`.

  Test files:
  - `knowledge/read_test.go` (existing) — добавить 7 unit тестов на helper.
  - `config/config_test.go` (existing) — добавить 3 теста на config field.
  - Test fixture files в `testdata/` если нужны для AC-6j integration тест.

- [ ] **T7 (toolchain green):**
  - `go build ./...` clean.
  - `go vet ./...` clean.
  - `gofmt -l knowledge/ runner/ config/` empty.
  - `go test ./knowledge/... -count=1` — все тесты PASS, включая existing `TestValidateLearnings_*` (которые не должны сломаться).
  - `go test ./runner/... -count=1` — все 4+ callsite'ов wrapper'а обновлены, тесты PASS.
  - `go test ./config/... -count=1` — config defaults / validate тесты PASS.
  - `go test ./... -count=1` — все 8+ пакетов.
  - **Финальный grep audit:**
    - `grep -c "FilterSelfReferentialLearnings(" knowledge/read.go knowledge/read_test.go` → **≥7** (declaration + 6 test invocations).
    - `grep -c "selfReferentialPathPrefixes" knowledge/read.go` → **≥2** (declaration + body access).
    - `grep -c "DefaultLearningSelfReferentialTags" config/config.go config/config_test.go` → **≥3** (declaration + applyDefaults + test).
    - `grep -c "learning_self_referential_tags" config/defaults.yaml` → **1** ✓.
    - `grep -c "MaxSelfReferentialDropsBeforeWarn" knowledge/read.go` → **≥2** (const + body).
  - **Clean-checkout build:** `git stash --include-untracked && go build ./... && go test ./... && git stash pop` PASS до атомарного коммита.

## Dev Notes

### Substring vs EqualFold для configurable list

Epic spec v2.1 AC-2 описывает substring-match через `strings.HasPrefix(strings.ToLower(category), strings.ToLower(tag) + ":")`. Story 32-3 spec **отвергает** это в пользу `strings.EqualFold(category, tag)`. Обоснование:

1. **Header regex parse даёт чистый category** (`runner/knowledge_write.go:49` first capture group `(\w[\w-]*)`). Категория уже lowercase-canonical, без `:` суффикса.
2. **`HasPrefix(category, tag + ":")` всегда false** — extracted category НЕ содержит `:`.
3. **`HasPrefix(line, tag + ":")` без extracted category** — substring match на full header line, склонен к collision (например `tag="orch"` ложно матчит entry `## orchestration: ...`).
4. **`EqualFold(category, tag)` точное и case-insensitive** — semantics корректные, нет false-positive.

Path-prefix check (a) **сохраняет** `HasPrefix` потому что работает с **full header line** (после `## ` strip), не с extracted category — там префикс ловит `ralph/X`, `runner/Y`, etc. с любым `topic` после.

### Architectural reasoning: filter в knowledge package, не runner

Альтернативы:
1. **Filter в `runner/knowledge_inject.go` (новый файл)** — но `runner` импортирует `knowledge` (через wrapper), не наоборот. Filter `knowledge` это leaf-toward-root в layer order; logical home.
2. **Filter в `runner/knowledge_read.go` (existing wrapper)** — wrapper минимальный (re-wraps errors); добавить logic нарушит SRP и потребует копирования splitSections/joinSections.
3. **Filter в `knowledge/read.go` (выбрано):** ✅ — родной home для LEARNINGS section parsing logic; helper splitSections/joinSections уже там; ValidateLearnings (predecessor in pipeline) тоже там; единая ответственность за «всё что касается LEARNINGS read pipeline» в `knowledge/`.

### Filter работает только на placeholder, не на escalation context

`getLearningsContent` (`runner/runner.go:3632`) используется в escalation handlers (`escalation.go:937, 1088, 1161, 1539, 1997, 2080`) для diagnostic context. Story 32-3 фильтрует **только** `__LEARNINGS_CONTENT__` placeholder через `BuildKnowledgeReplacements` — escalation handlers видят **raw** LEARNINGS.md.

**Это намеренно:**
- Diagnostic prompt (Story 31-2 `EscalationContext`) — это **diagnostic** контекст, не «learning to follow». Self-referential entries полезны диагностике (показывают что ралф уже наблюдал петлю — diagnostic может предложить distill).
- Filter цель — разорвать execution-time петлю (executor → новые self-references → следующий executor). Diagnostic flow не loop'ит.

В Dev Notes story-spec'а явно зафиксировать это разделение чтобы reviewer не пытался «расширить filter везде».

### Config Validate strict checks rationale

Три проверки в AC-1b Validate:
1. **Empty tag** — defensive. Если LLM сгенерировал config с пустой строкой, filter ничего не выбросит (HasPrefix("", "") = true → ВСЁ отфильтрует), но это catastrophic. Validate fails fast.
2. **Duplicates** — defensive против YAML copy-paste bugs.
3. **No `:` or `/`** — semantic guard. `/` для path-prefix (hardcoded array, не configurable). `:` потому что category extracted regex'ом не содержит `:` — tag с `:` всегда match'ает empty set.

### Architecture: knowledge → config import

CLAUDE.md правило: «config = leaf package (depends on nothing); session and gates do NOT depend on each other; cmd/ralph/ → runner → session, gates, config».

`knowledge` imports:
- Currently: `errors`, `fmt`, `os`, `path/filepath`, `strings` (stdlib only).
- After Story 32-3: + `regexp` (для learningHeaderRegex), + `config` (для `*config.Config` параметр).

**Verify:** does `config` import `knowledge`? `grep -r "knowledge" config/` ожидаем 0. (T1 verify.) Нет cycle — leaf rule сохраняется.

### Idempotency LLM injected uppercase

Сценарий: LLM пишет `## Extract-Insights: foo [review, ...]` (CamelCase в category). `EqualFold("Extract-Insights", "extract-insights") == true` → отфильтровывается. ✓ Тест AC-6f покрывает.

### Атомарность коммита

Story 32-3 = ОДИН commit. Включает:
- `knowledge/read.go` (+filter + constants + signature change).
- `knowledge/read_test.go` (+7 тестов).
- `runner/knowledge_read.go` (wrapper signature update).
- `runner/runner.go` (callsite migrations — минимум 4 места).
- `runner/serena.go` (если есть BuildKnowledgeReplacements callsite — verifier проверит).
- `config/config.go` (+ field + Default + applyDefaults + Validate).
- `config/config_test.go` (+3 теста на config).
- `config/defaults.yaml` (+ key).

Без всех этих частей build broken (signature change). Reviewer'у обязательно clean-checkout build verification.

## Testing Plan

### Unit tests (10 функций — 7 filter + 3 config)

| Test name | File | Maps to AC |
|---|---|---|
| `TestFilterSelfReferentialLearnings_ExcludesOrchestrator` | `knowledge/read_test.go` | AC-5 |
| `TestFilterSelfReferentialLearnings_PreservesDomainEntries` | `knowledge/read_test.go` | AC-6 |
| `TestFilterSelfReferentialLearnings_PathPrefixCatchesFutureTags` | `knowledge/read_test.go` | AC-6b |
| `TestFilterSelfReferentialLearnings_ConfigurableListExtension` | `knowledge/read_test.go` | AC-6c |
| `TestFilterSelfReferentialLearnings_EmptyContent` | `knowledge/read_test.go` | AC-6d |
| `TestFilterSelfReferentialLearnings_OrphanFirstParagraph` | `knowledge/read_test.go` | AC-6e |
| `TestFilterSelfReferentialLearnings_CaseInsensitive` | `knowledge/read_test.go` | AC-6f |
| `TestConfig_Validate_LearningSelfReferentialTags_Duplicate` | `config/config_test.go` | AC-6g |
| `TestConfig_Validate_LearningSelfReferentialTags_InvalidSeparator` | `config/config_test.go` | AC-6h |
| `TestConfig_Defaults_LearningSelfReferentialTags` | `config/config_test.go` | AC-6i |

### Integration test (1)

| Test name | File | Maps to AC |
|---|---|---|
| `TestBuildKnowledgeReplacements_FiltersSelfReferential` | `knowledge/read_test.go` | AC-6j |

### Naming convention

- `TestFilterSelfReferentialLearnings_<Scenario>` — function-level (new helper).
- `TestConfig_Validate_<Field>_<Scenario>` / `TestConfig_Defaults_<Field>` — existing pattern в `config/config_test.go`.
- `TestBuildKnowledgeReplacements_<Scenario>` — function-level (existing pattern с расширением scenarios).

### Symmetric assertions

- AC-5 / AC-6: filtered ≥1 / filtered 0 (positive vs negative).
- AC-6b / AC-6c: path-prefix branch / configurable list branch (independent path coverage).
- AC-6e: orphan preservation — guard against over-aggressive filtering.
- AC-6f: case-insensitive sym — both branches (path + config) correctly normalize.
- AC-6g / AC-6h: validation rejects duplicate / rejects separator (two distinct error paths).

### Regression / sanity gates

- `go test ./knowledge/... -run TestValidateLearnings -count=1` — existing tests PASS (filter не нарушает их logic).
- `go test ./runner/... -run TestBuildKnowledgeReplacements -count=1` — existing tests adapt'нуты под новую сигнатуру (cfg + log параметры передаются).
- `go test ./runner/... -run TestRunner -count=1` — runner integration tests PASS (callsite'ы wrapper'а обновлены).
- `go test ./config/... -count=1` — config tests PASS включая existing fixtures (которые могут потребовать `LearningSelfReferentialTags` field в hand-built Configs).

### Adapt notice для existing tests

Существующие тесты, конструирующие `config.Config{}` вручную **без** `applyDefaults`, могут пропасть Validate после Story 32-3 если:
- Validate теперь требует `LearningSelfReferentialTags` non-empty? **Decision:** **НЕТ** — Validate проверяет только что **non-empty entries** не имеют bad chars; пустой slice разрешён (filter с empty tags просто не filtter'ит configurable branch).
- `BuildKnowledgeReplacements` теперь требует `cfg`? **ДА** — все callsite'ы должны передавать. Тесты в `runner/` могут потребовать adapt: передать `&config.Config{LearningSelfReferentialTags: nil}` для legacy-test поведения (filter inactive — только path-prefix branch работает, что для domain-only test fixtures уместно).

**Точная enumeration test callsite'ов wrapper'а** (verified grep'ом по HEAD `runner/knowledge_read_test.go`):

| # | File:line | Test function (примерно) | Adapt действие |
|---|---|---|---|
| 1 | `runner/knowledge_read_test.go:160` | первая test-функция использующая wrapper | + `&config.Config{}, nil` |
| 2 | `runner/knowledge_read_test.go:199` | следующая | + `&config.Config{}, nil` |
| 3 | `runner/knowledge_read_test.go:229` | следующая | + `&config.Config{}, nil` |
| 4 | `runner/knowledge_read_test.go:258` | следующая | + `&config.Config{}, nil` |
| 5 | `runner/knowledge_read_test.go:321` | следующая | + `&config.Config{}, nil` |
| 6 | `runner/knowledge_read_test.go:333` | следующая | + `&config.Config{}, nil` |
| 7 | `runner/knowledge_read_test.go:361` | следующая | + `&config.Config{}, nil` |
| 8 | `runner/knowledge_read_test.go:387` | следующая | + `&config.Config{}, nil` |
| 9 | `runner/knowledge_read_test.go:410` | последняя | + `&config.Config{}, nil` |

Для test'а нацеленного на **filter behavior** (например, AC-6j integration test `TestBuildKnowledgeReplacements_FiltersSelfReferential`) — передать `&config.Config{LearningSelfReferentialTags: DefaultLearningSelfReferentialTags}` для активации filter'а; для legacy domain-only fixtures — пустой slice (filter inactive).

**Total migration scope:** 15 callsite'ов = 1 wrapper declaration + 1 wrapper proxy call + 4 production + 9 tests.

### Production code claim verification (per Story D.5 + Epic 29+30 retro)

Reviewer обязан **открыть файлы** и независимо подтвердить:
1. `grep -n "FilterSelfReferentialLearnings(" knowledge/read.go` → 1 declaration + 1 callsite внутри `BuildKnowledgeReplacements` (AC-3).
2. `grep -n "BuildKnowledgeReplacements(" knowledge/read.go runner/knowledge_read.go runner/runner.go` → declaration + wrapper + callsites; каждый callsite передаёт `cfg` и `log` (или nil-equivalent).
3. `runner/escalation.go` callsite'ы `getLearningsContent` НЕ изменены (filter работает только на placeholder).
4. `config/defaults.yaml:17` (или ~17) содержит `learning_self_referential_tags` ключ с 4 default tags.
5. `config/config.go` Validate содержит 3 проверки (empty, duplicate, separator) на `LearningSelfReferentialTags`.
6. **Clean-checkout build:** PASS до PASS verdict.

## Existing implementation status

**Status:** **NOT IMPLEMENTED** — Story 32-3 ещё не реализована в HEAD. Verification:
- `runner/knowledge_inject.go` **не существует** (verified `Glob runner/knowledge_*.go` показывает 9 файлов: `knowledge_read.go`, `knowledge_write.go`, `knowledge_distill.go`, `knowledge_state.go` + tests). Filter будет в **`knowledge/read.go`** (knowledge package), не в runner.
- `grep -c "FilterSelfReferentialLearnings\|selfReferentialPathPrefixes" knowledge/ runner/` → **0**.
- `grep -c "LearningSelfReferentialTags\|DefaultLearningSelfReferentialTags" config/` → **0**.
- `grep -c "learning_self_referential_tags" config/defaults.yaml` → **0**.

Story 32-3 — **HIGH** task Эпика 32, независимая (no prerequisites из Эпика 32). Параллельна с 32-2b, 32-4.

## References

- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Story 32-3] — canonical AC-1..AC-7.
- [Source: docs/epics/epic-32-post-31-stabilization-stories.md#Bug H-3] — root cause: петля LLM через primacy-zone.
- [Source: docs/sprint-artifacts/32-2b-find-task-by-marker.md] — pattern story-spec структуры.
- [Source: docs/sprint-artifacts/31-1-reset-flag-recovery-counter.md] — pattern Existing implementation status / Production code claim verification.
- [Source: knowledge/read.go:11-53] — `ValidateLearnings` (predecessor в pipeline; filter работает после).
- [Source: knowledge/read.go:55-118] — `BuildKnowledgeReplacements` (точка integration filter'а).
- [Source: knowledge/read.go:122-146] — `splitSections` / `joinSections` helper'ы (reuse в filter).
- [Source: runner/knowledge_write.go:49] — `headerRegex` pattern (mirror в filter).
- [Source: runner/runner.go:3629-3641] — `getLearningsContent` (escalation path — НЕ затрагивается).
- [Source: runner/escalation.go:937, 1088, 1161, 1539, 1997, 2080] — escalation `getLearningsContent` consumers (out of scope for filter).
- [Source: config/config.go:155-176] — pattern Default* exported vars.
- [Source: config/config.go:241-244] — applyDefaults pattern.
- [Source: config/defaults.yaml:16] — образец `learnings_budget: 200`.
- [Source: .claude/rules/test-assertions-base.md] — count assertions, symmetric pair.
- [Source: .claude/rules/code-quality-patterns.md#Story 11.1] — Magic string defaults → exported constants.
- [Source: CLAUDE.md#Architecture Rules] — `config` leaf, `knowledge` может зависеть от `config`.
- [Source: memory/feedback_atomic_commits_per_story.md] — Atomic commit per story.

### Prerequisites

- Никаких prerequisite stories. Story 32-3 независима от 32-2b, 32-4.
- Story 32-0 уже merged (знакомый pattern для Bash тестов на cross-platform — здесь не нужен).

### Downstream impact

- **Story 32-5 (auto-distill at run start):** Story 32-3 уменьшает rate self-referential entry generation → distill будет реже триггериться по budget overflow. Synergy.
- **Story 32-8 (LEARNINGS parser skip section headers):** Independent — parser работает на write-side, filter на read-side.
- **Эпик 6 distill:** distill читает full LEARNINGS.md (включая self-referential entries) — это нормально, distill цель именно их компрессировать в historical record. Filter работает на отдельном data path.
- **Production observability:** WARN `filtered self-referential learnings` даёт telemetry — сколько entries отфильтровано per injection. Аналитики смогут отслеживать loop rate.

### Production code change actual (estimated)

| Файл | Изменения | Estimate |
|---|---|---|
| `knowledge/read.go` | + filter helper (~50 строк) + constants/vars (~10) + BuildKnowledgeReplacements signature/body (~5 строк modified) + Logger interface (~5) | +70 |
| `knowledge/read_test.go` | 7 unit + 1 integration тест | +220 |
| `runner/knowledge_read.go` | wrapper signature/body update | ±5 |
| `runner/runner.go` | 4+ callsite'ов wrapper'а | +0 (in-place) |
| `config/config.go` | + Field (~3 строк) + Default var (~10) + applyDefaults case (~5) + Validate 3 case (~20) | +40 |
| `config/config_test.go` | 3 новых теста | +80 |
| `config/defaults.yaml` | +5 строк (key + 4 list items) | +5 |

**Total estimate:** ~420 строк добавлено, ~10 модифицировано, **1 атомарный commit**.
