---
stepsCompleted: [1, 2, 3, 4, 5, 6, 7, 8]
status: 'complete'
completedAt: '2026-03-24'
inputDocuments:
  - docs/prd-anti-hallucination.md
workflowType: 'architecture-mini'
lastStep: 1
project_name: 'bmad-ralph'
user_name: 'Степан'
date: '2026-03-24'
feature: 'anti-hallucination-reviewer-detection'
---

# Architecture: Anti-Hallucination Reviewer Detection

**Автор:** Степан
**Дата:** 2026-03-24
**PRD:** `docs/prd-anti-hallucination.md`

---

## 1. Контекст интеграции

Фича встраивается в существующий **review-цикл** в `runner/runner.go`. Никаких новых файлов пакета не требуется — все изменения локальны внутри существующих функций и структур.

### 1.1 Существующий review-цикл (упрощённо)

```
Execute()
  └── for each task:
        reviewCycles := 0
        prevFindingsText := ""          // ← уже есть (Story 9.3)

        for {                           // review-цикл
          [execute phase]               // запуск Claude Code сессии
            └── headChanged? → consecutiveNoCommit / taskHashCommitted

          rr := ReviewFn(ctx, rc)       // ← строка 1850

          if rr.Clean → break           // ← строка 1897
          if rr.Failed → retry

          FilterBySeverity(rr.Findings) // ← строка 1990
          ChunkFindings(rr.Findings)    // ← строка 2018
          writeFilteredFindings(...)    // ← строка 2030

          prevFindingsText = ...        // ← строка 2114
          reviewCycles++                // ← строка 2117
          if reviewCycles >= Max → escalate
        }
```

---

## 2. Архитектурные решения

### AD-1: Где живёт состояние P3

**Решение:** Две новые локальные переменные в теле review-цикла, рядом с существующим `prevFindingsText` (строка 1212):

```go
prevFindingsText := ""       // Story 9.3 — уже есть
prevFindingsHash := ""       // NEW P3: hash findings предыдущего цикла
hallucCount     := 0         // NEW P3: счётчик совпадений подряд
```

**Почему локальные, не в структуре:** Состояние специфично для одной задачи в рамках одного прогона. Не нужно персистить между задачами или прогонами. Сброс при переходе к следующей задаче — автоматически.

**Когда сбрасывать `prevFindingsHash`:** при появлении нового коммита — `prevFindingsHash = ""` во всех местах где `consecutiveNoCommit = 0`:
- Строка 1591 — после `handleStuck()`
- Строка 1600 — при успешном новом коммите
- Строка 1707 — после `escalationRewrite`
- Строка 1712 — после `epicRegen`
- Строка 2139 — после `handleSpinning` (reviewCycles reset)
- Строка 2145 — после второго `handleSpinning` пути

Сброс во всех этих точках гарантирует что P3 не срабатывает ложно после escalation.

---

### AD-2: Алгоритм хеширования findings (P3)

**Решение:** Детерминированный hash по ключевым полям, нечувствительный к порядку:

```go
func hallucinationHash(findings []ReviewFinding) string {
    keys := make([]string, len(findings))
    for i, f := range findings {
        keys[i] = f.Severity + "||" + f.Description + "||" + f.Agent
    }
    sort.Strings(keys)  // нечувствительность к порядку
    h := sha256.Sum256([]byte(strings.Join(keys, "\n")))
    return hex.EncodeToString(h[:8])
}
```

**Поля `File` и `Line` намеренно исключены** из hash: reviewer может возвращать незначительно разные координаты для одного и того же логического замечания, что вызвало бы ложные промахи.

**Место вызова:** после `rr, err := r.ReviewFn(ctx, rc)` (строка 1850), до `FilterBySeverity` (строка 1990). Хешируем `rr.Findings` до фильтрации — работаем с полным набором.

---

### AD-3: Условие срабатывания P3

```go
if currentHash == prevFindingsHash &&
   prevFindingsHash != "" &&
   taskHashCommitted(ctx, r.Git, taskText) {
    hallucCount++
}
```

**Два условия вместе обязательны:**
- `hash совпал` → executor не смог изменить картину за целый цикл
- `taskHashCommitted` → задача была закоммичена, следовательно реализация существует

Только одно условие недостаточно:
- Только hash → может быть реальный stuck (executor пытается но не может)
- Только committed → не доказывает что findings ложные

**Порог:** `hallucCount >= 2` → фильтрация. Первое совпадение не триггерит (могло быть случайным).

---

### AD-4: Нумерация findings для P1

**Проблема:** executor должен ссылаться на конкретный finding по идентификатору, но review-findings.md пишется reviewer-сессией без ID.

**Решение:** Runner пост-обрабатывает review-findings.md сразу после завершения ReviewFn, добавляя номера в headers:

```
До пост-обработки (пишет reviewer):
### [MAJOR] Функция не обрабатывает ошибки

После пост-обработки (runner перезаписывает):
### [MAJOR] Функция не обрабатывает ошибки <!-- finding:1 -->
```

Эта перезапись происходит однократно за цикл — до того как execute-сессия читает файл. Executor видит `<!-- finding:1 -->` и может написать:

```
[FINDINGS_INVALID: id=1 reason=error handling already present at line 47]
```

**Функция пост-обработки:** `NumberFindings(findingsPath string) error` — добавляет/обновляет `<!-- finding:N -->` комментарии к существующим `### [SEVERITY]` заголовкам.

---

### AD-5: Парсинг P1-маркеров из stdout

**Место:** в execute-петле, после `session.ParseResult(raw, elapsed)` (строка ~1429), перед проверкой headChanged.

```go
// P1: parse [FINDINGS_INVALID] markers from executor stdout
invalidIDs := parseInvalidFindingIDs(string(raw.Stdout))
if len(invalidIDs) > 0 {
    removed, err := RemoveFindings(findingsPath, invalidIDs)
    // log finding_filtered for each removed
    // if no findings remain → log findings_all_filtered → clean path
}
```

**Функция `parseInvalidFindingIDs`:**
```go
var findingsInvalidRe = regexp.MustCompile(
    `\[FINDINGS_INVALID:\s*id=(\d+)[^\]]*\]`,
)

func parseInvalidFindingIDs(stdout string) []int {
    matches := findingsInvalidRe.FindAllStringSubmatch(stdout, -1)
    // deduplicate, return sorted slice of ints
}
```

**Функция `RemoveFindings`:** читает review-findings.md, разбивает по `### [SEVERITY]` заголовкам, удаляет секции с matching `<!-- finding:N -->`, перезаписывает файл.

---

### AD-6: Действие при обнаружении галлюцинации

**P3 — batch фильтрация (все findings повторились):**

```go
rr.Findings = nil
// log: event=hallucination_detected method=p3
// НЕ вызывать ClearFindingsFile вручную!
// Существующий код строк 1964-1975 обработает это автоматически:
//   len(rr.Findings) == 0 && !rr.HasUnparsedContent
//   → ClearFindingsFile + SkipTask + break
```

**P1 — partial фильтрация (конкретные findings):**

```go
remaining, _ := RemoveFindings(findingsPath, invalidIDs)
// log: event=finding_filtered id=N reason=...
rr.Findings = remaining  // обновляем in-memory
// Если remaining == nil/empty — тот же путь через строки 1964-1975
// log: event=findings_all_filtered (добавить перед rr.Findings = remaining)
```

**Ключевое решение:** выход из review-цикла при пустых findings обеспечивается **существующим кодом строк 1964-1975**:
```go
// Строки 1964-1975 runner.go (уже существуют):
// "Empty findings file or max retries exhausted — accept as clean."
_ = ClearFindingsFile(r.Cfg.ProjectRoot)
_ = SkipTask(r.TasksFile, taskDescFB)
break
```
Условие срабатывания: `len(rr.Findings) == 0 && !rr.HasUnparsedContent`. При галлюцинации `rr.HasUnparsedContent = false` (reviewer записал валидный markdown, он просто повторился). Никакого нового специального exit-кода не требуется.

---

### AD-7: Расположение P1 и P3 в коде (две разные петли)

P1 и P3 живут в **разных петлях** — это принципиально важно для реализации.

**EXECUTE-ПЕТЛЯ** (~строка 1312, вложенный `for`):
```
execute session → ParseResult(raw, elapsed)   // строка ~1429
↓
[P1: parseInvalidFindingIDs(raw.Stdout)]       // NEW — парсинг маркеров
↓
[P1: RemoveFindings если найдены ID]           // NEW — удаление из файла
↓
headChanged? → consecutiveNoCommit / taskHashCommitted
```

**REVIEW-ПЕТЛЯ** (~строка 1218, внешний `for`):
```
rr := ReviewFn(ctx, rc)                        // строка 1850
↓
[P3: hallucinationHash(rr.Findings)]           // NEW — строка ~1870
↓
[P3: если hash совпал 2+ раз → rr.Findings=nil]// NEW
↓
len(rr.Findings)==0 ? → строки 1964-1975       // СУЩЕСТВУЮЩИЙ exit
↓
FilterBySeverity(rr.Findings)                  // строка 1990 — без изменений
↓
ChunkFindings / writeFilteredFindings          // строки 2018-2030
↓
prevFindingsText = ...                         // строка 2114
prevFindingsHash = currentHash                 // NEW — обновляем hash
reviewCycles++                                 // строка 2117
```

---

## 3. Структура изменений

### 3.1 `runner/runner.go`

| Строка | Тип | Описание |
|---|---|---|
| ~1212 | ADD | `prevFindingsHash := ""`, `hallucCount := 0` |
| ~1429 | ADD | Парсинг `[FINDINGS_INVALID]` из `raw.Stdout` → `RemoveFindings()` |
| ~1870 | ADD | P3: `hallucinationHash()` + сравнение + `hallucCount` + ClearFindingsFile если порог |
| ~1600 | MODIFY | При `consecutiveNoCommit = 0` (новый коммит) → `prevFindingsHash = ""` |
| ~2114 | ADD | `prevFindingsHash = currentHash` |

### 3.2 `runner/runner.go` — новые функции (нижняя часть файла)

```go
// hallucinationHash computes an order-independent hash of findings
// for P3 hallucination detection. Fields File and Line are excluded
// to tolerate minor reviewer positional variations.
func hallucinationHash(findings []ReviewFinding) string

// parseInvalidFindingIDs extracts [FINDINGS_INVALID: id=N] markers from executor stdout.
// Returns deduplicated sorted slice of finding IDs to remove.
func parseInvalidFindingIDs(stdout string) []int
```

### 3.3 `runner/preflight.go`

```go
// taskHashCommitted: увеличить лимит LogOneline с 20 → 50
lines, err := git.LogOneline(ctx, 50)
```

### 3.4 `runner/findings.go` — новый файл

Выделяем finding-специфичные операции в отдельный файл (SRP):

```go
// NumberFindings adds <!-- finding:N --> comments to ### [SEVERITY] headers
// in the findings file. Idempotent: strips all existing <!-- finding:N -->
// comments first, then re-numbers from 1. Safe to call multiple times.
//
// Algorithm:
//   1. Read file content
//   2. Strip all existing `<!-- finding:\d+ -->` via regexp (re-entrant safe)
//   3. Find all `### [SEVERITY]` headers
//   4. Append `<!-- finding:N -->` after each header text (N=1,2,3...)
//   5. Write back to file
func NumberFindings(findingsPath string) error

// RemoveFindings removes finding sections with matching IDs from findingsPath.
// Returns remaining ReviewFinding slice. Best-effort: errors are returned.
func RemoveFindings(findingsPath string, ids []int) ([]ReviewFinding, error)
```

### 3.5 `runner/prompts/execute.md`

Добавить секцию в блок "Signals" (после ENV_BLOCKED):

```markdown
**If a finding is already addressed (invalid/hallucinated):**
After verifying the finding against the code, if the issue does not exist:
```
[FINDINGS_INVALID: id=<N> reason=<brief explanation>]
```
Replace `<N>` with the finding number from `<!-- finding:N -->` comment in review-findings.md.
Only use when you have verified the code is correct and the finding is wrong.
```

---

## 4. Структура данных

### 4.1 `ReviewFinding` — без изменений

```go
type ReviewFinding struct {
    Severity    string `json:"severity"`
    Description string `json:"description"`
    File        string `json:"file"`
    Line        int    `json:"line"`
    Agent       string `json:"agent,omitempty"`
}
```

ID finding'а является **позиционным** (порядковый номер в файле), не хранится в структуре — это избегает изменения метрик и сериализации.

---

## 5. Логирование

Структурированные log-события через существующий `log.Warn/log.Error` с `slog`-style ключами:

```go
// P3 обнаружение
log.Warn("hallucination detected: findings unchanged",
    "event", "hallucination_detected",
    "task", taskText,
    "method", "p3",
    "findings_count", fmt.Sprintf("%d", len(rr.Findings)),
    "hash", currentHash,
    "hallucinationCount", fmt.Sprintf("%d", hallucCount),
)

// P1 удаление конкретного finding
log.Info("finding filtered by executor",
    "event", "finding_filtered",
    "id", fmt.Sprintf("%d", id),
    "reason", reason,
)

// Все findings отфильтрованы
log.Info("all findings filtered — task accepted as done",
    "event", "findings_all_filtered",
    "task", taskText,
    "method", method, // "p1" или "p3"
)
```

---

## 6. Граничные случаи

| Случай | Поведение |
|---|---|
| P3: reviewer слегка перефразировал finding | Hash другой → счётчик сбрасывается → не фильтруем (ложное срабатывание исключено) |
| P1: executor написал неверный id (> N findings) | `RemoveFindings` не находит finding → игнорируем, логируем warn |
| После P3-фильтрации findings не осталось | `rr.Findings = nil` → обычный clean-state path |
| P3 срабатывает, но executor в текущем цикле сделал коммит | `prevFindingsHash = ""` при новом коммите → счётчик сброшен, галлюцинация не триггерится |
| `taskHashCommitted` проверяет 50 коммитов, задача в 51-м | P3 не срабатывает → обычная эскалация (acceptable) |

---

## 7. Тестовая стратегия

### Unit-тесты (`runner/runner_test.go`)

| Тест | Что проверяет |
|---|---|
| `TestHallucinationHash_OrderIndependent` | Одинаковые findings в разном порядке → одинаковый hash |
| `TestHallucinationHash_Different` | Разные findings → разный hash |
| `TestParseInvalidFindingIDs_Basic` | `[FINDINGS_INVALID: id=2]` → `[]int{2}` |
| `TestParseInvalidFindingIDs_Multiple` | Несколько маркеров в stdout → дедуплицированный список |
| `TestParseInvalidFindingIDs_Invalid` | Некорректный формат → пустой список, нет паники |

### Unit-тесты (`runner/findings_test.go`)

| Тест | Что проверяет |
|---|---|
| `TestNumberFindings_Basic` | Добавляет `<!-- finding:N -->` к `### [SEVERITY]` заголовкам |
| `TestNumberFindings_Idempotent` | Повторный вызов перенумеровывает без дублирования |
| `TestRemoveFindings_ByID` | Удаляет секцию с matching ID |
| `TestRemoveFindings_NotFound` | Несуществующий ID → без изменений, нет ошибки |
| `TestRemoveFindings_ReturnsRemaining` | Возвращает корректный slice оставшихся findings |

### Integration-тесты (`runner/runner_test.go`)

| Тест | Что проверяет |
|---|---|
| `TestRunner_Execute_P3HallucinationDetected` | 2 цикла с одинаковым hash + taskHashCommitted → findings очищены, задача done |
| `TestRunner_Execute_P3ResetOnNewCommit` | Новый коммит между циклами → hash сброшен, P3 не срабатывает |
| `TestRunner_Execute_P1FindingsInvalidMarker` | Маркер в stdout → конкретный finding удалён, остальные живут |
| `TestRunner_Execute_MixedFindings` | 1 галлюцинированный + 1 реальный → только галлюцинированный отфильтрован |

---

## 8. Зависимости

Новых внешних зависимостей нет. Используются:
- `crypto/sha256`, `encoding/hex` — уже в stdlib
- `sort`, `regexp` — уже используются в пакете
- `runner.GitClient.LogOneline` — уже есть в интерфейсе

---

## 9. Разбивка на Stories

| Story | Описание | Зависимости |
|---|---|---|
| **27.1** | `findings.go`: `NumberFindings` + `RemoveFindings` + unit-тесты | — |
| **27.2** | `runner.go`: P3 `hallucinationHash` + переменные цикла + сброс при коммите | 27.1 |
| **27.3** | `runner.go`: P1 `parseInvalidFindingIDs` + интеграция в execute-петлю | 27.1 |
| **27.4** | `execute.md`: инструкция `[FINDINGS_INVALID]` + integration-тесты P1+P3 | 27.2, 27.3 |
| **27.5** | `preflight.go`: LogOneline лимит 20→50 + тесты | — |

---

## 10. Валидация архитектуры

**Дата:** 2026-03-24 | **Метод:** Step-07 checklist + Party Mode (Уинстон + Амелия + Д-р Куинн)

### Результаты

| Критерий | Статус | Примечание |
|---|---|---|
| Coherence: Decision Compatibility | ✓ PASS | AD-1..AD-7 образуют единую цепочку без конфликтов |
| Coherence: Pattern Consistency | ✓ PASS | Именование, логирование согласованы |
| Coherence: Structure Alignment | ✓ PASS | SRP через findings.go, изменения локальны |
| AC-1 P3 Coverage | ✓ PASS | AD-2, AD-3, AD-7 |
| AC-2 P1 Coverage | ✓ PASS | AD-4, AD-5, AD-7 |
| AC-3 consecutiveNoCommit isolation | ✓ PASS | P1/P3 в review-петле, счётчик в execute-петле |
| AC-4 Logging | ✓ PASS | 3 события в секции 5 |
| AC-5 Tests | ✓ PASS | 9 тестов в секции 7 |
| GAP-1: Exit из review-цикла | ✓ PASS | Используем строки 1964-1975 (существующий код) |
| GAP-2: P1 в pipeline диаграмме | ✓ PASS | AD-7 разбит на execute-петлю и review-петлю |
| GAP-3: Все места сброса hash | ✓ PASS | 6 строк перечислены в AD-1 |
| GAP-4: NumberFindings алгоритм | ✓ PASS | Описан в docstring секции 3.4 |

**Итог: 12/12 ✓ — ГОТОВ К РЕАЛИЗАЦИИ**

### Ключевое открытие Party Mode

Строки 1964-1975 `runner.go` уже содержат полный exit-путь для пустых findings:
`ClearFindingsFile + SkipTask + break`. P3 просто устанавливает `rr.Findings = nil`
и позволяет этому коду сработать — без дополнительной логики.

---

## 11. Completion Summary

**Архитектурный workflow:** ЗАВЕРШЁН ✅
**Дата:** 2026-03-24
**Документ:** `docs/architecture-anti-hallucination.md`

### Ключевые решения

- **7 архитектурных решений** (AD-1..AD-7)
- **2 механизма** обнаружения галлюцинаций: P1 (executor-сигнал) + P3 (hash-сравнение)
- **0 новых зависимостей** — только stdlib
- **1 новый файл** — `runner/findings.go` (SRP)
- **5 stories** — Epic 27, параллельный старт 27.1 + 27.5

### Для AI-агентов

Этот документ — единственный источник истины для реализации Epic 27.
Следовать AD-1..AD-7 в точности. Особое внимание:
- P1 и P3 в **разных петлях** (см. AD-7)
- Exit реализован через **существующий код** строк 1964-1975 (см. AD-6)
- `prevFindingsHash` сбрасывается в **6 местах** (см. AD-1)

**Статус: READY FOR IMPLEMENTATION ✅**
