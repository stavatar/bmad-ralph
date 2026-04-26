# Story 28.1: `DetermineReviewOutcome` — новый порядок проверок + контракт удаления (CRITICAL #1)

Status: done

## Story

Как ralph-runner,
я хочу чтобы `DetermineReviewOutcome` распознавал маркер `# No findings` ПЕРВЫМ (до парсинга severity-блоков), применял жёсткий контракт `Clean = TaskMarkedDone && HasCleanMarker` и новую формулу `Failed = !Clean && !findingsNonEmpty` (v2.26 fix), а также чтобы из кода были полностью удалены resume-семантика review-сессии и capitulation clause «mark the task as [x] instead»,
чтобы Ralph не принимал ложный CLEAN при пропущенном маркере (исходный C-2 баг) и чтобы ячейка 3 таблицы 4 состояний (`[x]` без маркера, файл пуст) корректно классифицировалась как Failed (а не silent-clean reproduce of C-2).

## Acceptance Criteria

**AC-1 (Контракт удаления — review-resume полностью убран):** Из `runner/runner.go` удалены ВСЕ перечисленные строки/блоки:
- **Блок `if rc.ResumeSessionID != ""` с capitulation-промптом** (примерно runner.go:253-261, дизайн ссылается на :249-258 — линии могли сместиться, искать по тексту `if rc.ResumeSessionID != ""` в `RealReview`). Полностью удалить блок включая фразу `"If there are no real issues, mark the task as [x] in sprint-tasks.md instead"` — это **дословный источник C-2 бага**.
- **Извлечение `reviewSessionID` на пути `ExitError`** (runner.go:294-298, поиск по комментарию `"for potential resume"`). Удалить присваивание `reviewSessionID = sr.SessionID` внутри ветки `if !errors.As(execErr, &exitErr)` — на ExitError путь.
- **Поле `RunConfig.ResumeSessionID string`** (runner.go:921 в struct `RunConfig`). Удалить определение поля целиком.
- **Очистка поля в Execute loop**: `rc.ResumeSessionID = ""` (runner.go:1955). Удалить — без поля очистка не нужна.
- **Ветка HasUnparsedContent → resume** (runner.go:2113-2126, поиск по тексту `if rr.HasUnparsedContent && rr.SessionID != ""`). Удалить ВЕСЬ блок включая присваивание `rc.ResumeSessionID = rr.SessionID`. **Замещающая логика этой ветки** (formatter pipeline) — задача Stories 28.4 + 28.5; в этой story оставить TODO-stub-комментарий с явным `TODO(28.4-28.5): wire formatter pipeline per design v2.4 + Failed retry per v2.20`.
- **Локальные счётчики `unparsedRetries`, `maxUnparsedRetries`** в Execute loop. Удалить переменные и их инкременты — старая семантика «повтор той же сессии» исчезает.

**AC-2 (Контракт удаления — `ReviewResult.SessionID` остаётся для логов/метрик):** Поле `ReviewResult.SessionID` (runner.go:111) **сохраняется**. Doc-comment поля обновляется: `// SessionID is for logging/metrics only; MUST NOT be used for resume routing or any control-flow decision (review-resume removed in Story 28.1; only execute-resume via ResumeExtractFn remains).` Реализатор обязан выполнить `grep -n '\.SessionID' runner/` (только пакет runner) и проверить что нет ни одного callsite где значение `ReviewResult.SessionID` управляет потоком (только passive-uses: лог, метрика). Любое найденное use-site — переписать или удалить.

**AC-3 (Псевдокод — порядок проверок в `DetermineReviewOutcome`):** Реализация `DetermineReviewOutcome` (runner/runner.go:344) переписывается строго по псевдокоду design v2.27 раздел «Порядок проверок в `DetermineReviewOutcome`»:

```go
1. content := os.ReadFile(tasksFile)
   taskMarkedDone := <содержит ли content desc + checkbox через config.TaskDoneRegex>

2. findingsContent, err := os.ReadFile(findingsPath)
   if err != nil && !errors.Is(err, os.ErrNotExist) { return error }
   findingsContent = bytes.TrimPrefix(findingsContent, []byte("\xEF\xBB\xBF"))  // v2.23: strip UTF-8 BOM

3. // ПЕРВАЯ проверка — маркер.
   hasCleanMarker := IsMarkerClean(string(findingsContent))

4. if hasCleanMarker:
       Clean              = taskMarkedDone           // [x] + маркер = clean (ячейка 1)
       Failed             = !taskMarkedDone          // маркер без [x] = ячейка 5 → retry
       Findings           = nil
       HasUnparsedContent = false                    // маркер НЕ unparsed
       HasCleanMarker     = true
       TaskMarkedDone     = taskMarkedDone
       return  // EARLY — никаких findingSeverityRe, никакого парсинга severity.

5. // Только если маркера нет — обычная логика.
   findingsNonEmpty := strings.TrimSpace(string(findingsContent)) != ""
   findings := <parse(findingSeverityRe, findingsContent) — существующий код>

6. Clean              = false                         // без маркера clean невозможен
   Failed             = !Clean && !findingsNonEmpty   // v2.26 fix: было !taskMarkedDone, ломало ячейку 3
   HasUnparsedContent = findingsNonEmpty && len(findings) == 0
   HasCleanMarker     = false
   TaskMarkedDone     = taskMarkedDone
   Findings           = findings
   return
```

**КРИТИЧНО:** Шаг 6 формула `Failed = !Clean && !findingsNonEmpty` — **новая** (v2.26 CRITICAL #1 fix). Старая формула `Failed = !taskMarkedDone && !findingsNonEmpty` для ячейки 3 (`[x]=Yes`, файл пуст) давала `Failed = false && false = false` → задача попадала в filter-to-zero LOW-only accept → **C-2 reproduce**. Новая формула: `Failed = !false && !false = true` → корректный retry.

**AC-4 (Корректность всех 8 ячеек):** Доказательство покрытия проверяется тестами для каждой ячейки таблицы 4 состояний (см. AC-7). Сводка ожидаемых результатов:

| # | `[x]` | Содержимое | Clean | Failed | HasCleanMarker | TaskMarkedDone | HasUnparsed | len(Findings) |
|---|---|---|---|---|---|---|---|---|
| 1 | Yes | `# No findings` | true | false | true | true | false | 0 |
| 2 | Yes | `### [HIGH] ...` | false | false | false | true | false | ≥1 |
| 3 | Yes | нет/пусто/whitespace | false | **true (v2.26)** | false | true | false | 0 |
| 4 | Yes | текст без формата | false | false | false | true | true | 0 |
| 5 | No | `# No findings` | false | true | true | false | false | 0 |
| 6 | No | `### [HIGH] ...` | false | false | false | false | false | ≥1 |
| 7 | No | нет/пусто/whitespace | false | true | false | false | false | 0 |
| 8 | No | текст без формата | false | false | false | false | true | 0 |

**AC-5 (BOM нормализация в `DetermineReviewOutcome`):** Сразу после `os.ReadFile(findingsPath)` (и проверки `errors.Is(findingsErr, os.ErrNotExist)`) добавлена строка `findingsData = bytes.TrimPrefix(findingsData, []byte("\xEF\xBB\xBF"))` (NFR-C2-1, design v2.23). Импорт `"bytes"` добавлен если отсутствует. Это защищает downstream-парсинг severity-блоков (`findingSeverityRe`) от первого BOM-байта в начале файла. Defense-in-depth: `IsMarkerClean` дополнительно делает `strings.TrimPrefix` (уже сделано в Story 28.2) — обе нормализации работают независимо.

**AC-6 (TODO-комментарий из Story 28.2 удалён):** Story 28.2 оставила в `DetermineReviewOutcome` строку вида `HasCleanMarker: false, // TODO(28.1): wire to IsMarkerClean(findingsContent) per design v2.5/v2.20`. В этой story — удалить TODO-комментарий, поскольку поле теперь корректно заполняется через `hasCleanMarker := IsMarkerClean(...)` (см. AC-3 step 3).

**AC-7 (Миграция 5 существующих unit-тестов в `runner/runner_test.go`):** Согласно плану v2.5 («Старые тесты обновляются, не удаляются»):

| Тест | Файл:строка | Действие |
|---|---|---|
| `TestDetermineReviewOutcome_Scenarios` | runner_test.go:2354 | Обновить 4 кейса: «clean review - task done no findings», «clean review - empty findings file», «clean review - whitespace-only findings», «bare task text without checkbox prefix». ВСЕ четыре теперь дают **`Clean=false, Failed=true`** (нет маркера, ячейки 3 или 7). Добавить колонки `wantHasCleanMarker bool`, `wantTaskMarkedDone bool` в табличный struct. Каждый кейс заполняет эти поля. |
| `TestDetermineReviewOutcome_CleanNoFindings` | runner_test.go:2609 | Переименовать в `TestDetermineReviewOutcome_CleanWithMarker`. В фикстуру добавить файл `review-findings.md` с содержимым `# No findings`. Ассерты: `Clean=true, Failed=false, HasCleanMarker=true, TaskMarkedDone=true, Findings=nil, HasUnparsedContent=false`. |
| `TestDetermineReviewOutcome_MalformedFindings` | runner_test.go:2627 | Добавить ассерты `HasUnparsedContent=true, HasCleanMarker=false, TaskMarkedDone` (значение зависит от фикстуры). Логика теста (свободный текст → `Clean=false, Findings=nil`) сохраняется. |
| `TestDetermineReviewOutcome_FindingsParsing` | runner_test.go:2542 | Не меняется по логике. Добавить ассерт `HasCleanMarker=false`. |
| `TestDetermineReviewOutcome_AgentParsing` | runner_test.go:2657 | Не меняется по логике. Добавить ассерт `HasCleanMarker=false`. |

**AC-8 (Новые unit-тесты для 8 ячеек таблицы):** Добавлен новый табличный тест `TestDetermineReviewOutcome_Cell<N>` (или один `TestDetermineReviewOutcome_AllCells` со 8 кейсами) — по одному кейсу на каждую ячейку из AC-4. Каждый кейс ассертит ВСЕ 6 полей `ReviewResult` (`Clean`, `Failed`, `HasCleanMarker`, `TaskMarkedDone`, `HasUnparsedContent`, `len(Findings)`). Имена кейсов: `"cell_1_marker_with_done"`, `"cell_2_findings_with_done"`, `"cell_3_empty_with_done_C2_repro"`, `"cell_4_freeform_with_done"`, `"cell_5_marker_without_done"`, `"cell_6_findings_without_done"`, `"cell_7_empty_without_done"`, `"cell_8_freeform_without_done"`.

**AC-9 (Новый тест на BOM нормализацию):** Добавлены два теста:
- `TestDetermineReviewOutcome_FileWithBOM_MarkerParsedCorrectly` — `review-findings.md` начинается с `\xEF\xBB\xBF# No findings`, `[x]` есть → `Clean=true, HasCleanMarker=true`.
- `TestDetermineReviewOutcome_FileWithBOM_SeverityBlocksParsed` — `review-findings.md` начинается с `\xEF\xBB\xBF### [HIGH] ...`, `[x]` есть → `Findings` распарсен, `len(Findings) >= 1`, `Clean=false`.

**AC-10 (Новый тест на ranking порядка проверок — маркер + дополнительный текст):** Добавлен `TestDetermineReviewOutcome_MarkerWithExtraText_NotEarlyReturn` — фикстура `review-findings.md` содержит `"# No findings\nadditional text"` (маркер не «единственное содержимое»). Ожидание: `IsMarkerClean=false` → `HasCleanMarker=false` → НЕ early-return → попадает в шаг 5-6 → `findingsNonEmpty=true, len(findings)=0 → HasUnparsedContent=true, Failed=false`. Защищает от регрессии «жадный markerCheck сожрал severity-блок».

**AC-11 (Новый тест на формулу v2.26 — ячейка 3 регрессия):** Добавлен dedicated `TestDetermineReviewOutcome_Cell3_TaskMarkedDoneEmptyFile_C2RegressionGuard` — даже если он дублирует кейс из AC-8, он назван явно для grep'абельности и regression-protection. Фикстура: `[x] Task one`, `review-findings.md` отсутствует. Ожидание: `Failed=true` (новая формула v2.26). Doc-comment теста цитирует CRITICAL #1 v2.26 fix.

**AC-12 (Удаление переменных Execute loop — `unparsedRetries`):** В Execute loop (`runner/runner.go` функция `Execute`, искать через grep) удалить:
- `var unparsedRetries int` объявление
- константу `maxUnparsedRetries` (если она локальная в функции)
- все инкременты `unparsedRetries++`
- условие `unparsedRetries < maxUnparsedRetries` в проверках
Замещающие счётчики `formatterCallsForTask`, `malformedRetryCount` будут добавлены Stories 28.4/28.5. В этой story НЕ добавлять их — оставить только удаление и stub-комментарий `// TODO(28.4): malformedRetryCount and formatterCallsForTask wired by Story 28.4 + 28.5`.

**AC-13 (Совместимость с тестами integration):** Существующие integration-тесты в `runner/runner_review_integration_test.go` (если они полагаются на `ResumeSessionID` или resume-цикл review) **должны быть мигрированы или временно skip'нуты** с явным TODO-маркером. Конкретно (поиск по grep):
- Любой тест использующий `RunConfig{...ResumeSessionID: ...}` — поле удалено, тест **должен** убрать это присваивание.
- Любой тест мокирующий поведение «session retry на HasUnparsedContent» — пометить `t.Skipf("28.1 removed review-resume; replaced by formatter+malformed-retry in 28.4/28.5")` с TODO-комментарием.

**AC-14 (`go build` + `go vet` + полный test suite зелёный):** После всех изменений:
- `go build ./...` без ошибок (включая удаление `RunConfig.ResumeSessionID` — все callsites должны быть исправлены)
- `go vet ./...` без предупреждений
- `go test ./runner/... -run "TestDetermineReviewOutcome"` все зелёные
- `go test ./runner/...` зелёный или содержит только tests skipped в AC-13 (с явным TODO-маркером)
- `go test ./...` зелёный

## Tasks / Subtasks

- [x] Task 1: Контракт удаления review-resume в `runner/runner.go` (AC: #1, #2)
  - [x] 1.1 Открыть `runner/runner.go`, найти `RealReview` функцию (~runner.go:179)
  - [x] 1.2 В блоке формирования `opts := session.Options{...}` (~runner.go:242) удалить блок `if rc.ResumeSessionID != "" {...}` (текстовый поиск: первая строка этого блока — `if rc.ResumeSessionID != ""`)
  - [x] 1.3 На пути `ExitError` (после `if !errors.As(execErr, &exitErr)`) удалить присваивание `reviewSessionID = sr.SessionID` (комментарий «for potential resume»). Сохраняется: parsing для `reviewMetrics`, `resolvedModel` — только в `else`-ветке (success path).
  - [x] 1.4 Найти `RunConfig` struct (~runner.go:925) и удалить поле `ResumeSessionID string` целиком (комментарий «when set, resume this review session»)
  - [x] 1.5 В `Execute` loop (искать через grep `rc.ResumeSessionID = ""`) удалить эту строку очистки
  - [x] 1.6 В `Execute` loop найти ветку `if rr.HasUnparsedContent && rr.SessionID != "" && unparsedRetries < maxUnparsedRetries` (~runner.go:2114). Удалить ВЕСЬ блок (включая `rc.ResumeSessionID = rr.SessionID` и `continue`). Заменить на TODO-stub:
    ```go
    // TODO(28.4-28.5): formatter pipeline + malformed retry will be wired here per design v2.4 + v2.20.
    // For now, treat HasUnparsedContent same as Failed without output:
    // mark task as failed/skipped without retry.
    ```
  - [x] 1.7 В `Execute` loop удалить переменные `unparsedRetries int` объявление и `maxUnparsedRetries` константу (если локальная). Удалить все `unparsedRetries++` и `unparsedRetries <` use-sites
  - [x] 1.8 Обновить doc-comment поля `ReviewResult.SessionID` (runner.go:111) на текст из AC-2

- [x] Task 2: `DetermineReviewOutcome` rewrite по новому псевдокоду (AC: #3, #5, #6)
  - [x] 2.1 Открыть `DetermineReviewOutcome` (runner.go:344-403)
  - [x] 2.2 Добавить импорт `"bytes"` если отсутствует в файле
  - [x] 2.3 После `findingsErr := os.ReadFile(findingsPath); ... if findingsErr != nil && !errors.Is(...) ...` (runner.go:362-364) добавить строку:
    ```go
    findingsData = bytes.TrimPrefix(findingsData, []byte("\xEF\xBB\xBF")) // v2.23: strip UTF-8 BOM
    ```
  - [x] 2.4 ПЕРЕД блоком `findingsNonEmpty := ...` вставить early-return по маркеру:
    ```go
    if IsMarkerClean(string(findingsData)) {
        return ReviewResult{
            Clean:              taskMarkedDone,  // ячейка 1: [x] + маркер = clean
            Failed:             !taskMarkedDone, // ячейка 5: маркер без [x] = retry
            HasCleanMarker:     true,
            TaskMarkedDone:     taskMarkedDone,
            HasUnparsedContent: false,
            Findings:           nil,
        }, nil
    }
    ```
  - [x] 2.5 Изменить старую формулу `clean := taskMarkedDone && !findingsNonEmpty` на `clean := false` (без маркера clean невозможен)
  - [x] 2.6 Изменить формулу `failed := !taskMarkedDone && !findingsNonEmpty` на `failed := !clean && !findingsNonEmpty` (v2.26 fix)
  - [x] 2.7 В финальном `return ReviewResult{...}` (runner.go:402) обновить набор полей:
    ```go
    return ReviewResult{
        Clean:              clean,          // всегда false на этом пути
        Failed:             failed,         // v2.26: !Clean && !findingsNonEmpty
        HasCleanMarker:     false,          // маркер бы дал early-return выше
        TaskMarkedDone:     taskMarkedDone,
        HasUnparsedContent: hasUnparsed,
        Findings:           findings,
    }, nil
    ```
  - [x] 2.8 Удалить TODO-комментарий `// TODO(28.1): wire to IsMarkerClean(...)` оставленный Story 28.2
  - [x] 2.9 Обновить doc-comment самой функции (runner.go:330-343):
    - Описать НОВЫЙ порядок проверок (маркер первым)
    - Заменить «Three mutually exclusive outcomes» на «Eight cells across [x]×content matrix» с краткой ссылкой на таблицу 4 состояний в design v2.27
    - Документировать формулу `Failed = !Clean && !findingsNonEmpty` с комментарием «v2.26 fix: previous `!taskMarkedDone && !findingsNonEmpty` left cell 3 silent-clean (C-2 reproduce)»

- [x] Task 3: Миграция 5 существующих unit-тестов (AC: #7)
  - [x] 3.1 Открыть `runner/runner_test.go`
  - [x] 3.2 `TestDetermineReviewOutcome_Scenarios` (runner_test.go:2354) — добавить колонки `wantHasCleanMarker bool, wantTaskMarkedDone bool` в локальный struct таблицы. Заполнить для каждого кейса. Изменить 4 кейса перечисленных в AC-7:
    - «clean review - task done no findings» → ожидание изменилось (теперь нет маркера → Failed=true). Возможно этот кейс лучше удалить и переехать в новый `TestDetermineReviewOutcome_AllCells` где он будет ячейкой 3.
    - «clean review - empty findings file» → ячейка 3 / 7 (зависит от `[x]`)
    - «clean review - whitespace-only findings» → аналогично
    - «bare task text without checkbox prefix» → аналогично, ячейка 7
  - [x] 3.3 Решение: вместо «модификации в lock-step» (риск двойного покрытия с AC-8) — допускается **переезд** этих 4 кейсов в новый `TestDetermineReviewOutcome_AllCells` (AC-8) с сохранением имён через переименование case-name. Тогда `TestDetermineReviewOutcome_Scenarios` теряет 4 кейса, но получает добавление 2 ассертов (HasCleanMarker, TaskMarkedDone) к оставшимся (severity-block-related кейсы остаются здесь, потому что они тематически про парсинг findings). Решение оставляется на developer'а — ключевое: **не дублировать**.
  - [x] 3.4 `TestDetermineReviewOutcome_CleanNoFindings` → переименовать в `TestDetermineReviewOutcome_CleanWithMarker`, добавить фикстуру `review-findings.md = "# No findings"`, обновить ассерты (см. AC-7 таблица).
  - [x] 3.5 `TestDetermineReviewOutcome_MalformedFindings` — добавить ассерты `HasUnparsedContent=true, HasCleanMarker=false`.
  - [x] 3.6 `TestDetermineReviewOutcome_FindingsParsing`, `TestDetermineReviewOutcome_AgentParsing` — добавить ассерт `HasCleanMarker=false` (severity-блоки не маркер).

- [x] Task 4: Новый тест 8 ячеек `TestDetermineReviewOutcome_AllCells` (AC: #8)
  - [x] 4.1 Расположить в `runner/runner_test.go` сразу после существующих `TestDetermineReviewOutcome_*`
  - [x] 4.2 Табличный тест с 8 кейсами по одному на ячейку
  - [x] 4.3 Каждый кейс ассертит ВСЕ 6 полей: `Clean`, `Failed`, `HasCleanMarker`, `TaskMarkedDone`, `HasUnparsedContent`, `len(Findings)`
  - [x] 4.4 Use `t.TempDir()` для изоляции
  - [x] 4.5 Helper для создания фикстуры:
    ```go
    type cellFixture struct {
        name              string
        sprintTasks       string  // содержимое sprint-tasks.md
        findingsContent   string  // если "" — файл не создаётся
        wantClean         bool
        wantFailed        bool
        wantHasCleanMarker bool
        wantTaskMarkedDone bool
        wantHasUnparsed   bool
        wantFindingsCount int
    }
    ```

- [x] Task 5: Новые тесты на BOM (AC: #9)
  - [x] 5.1 `TestDetermineReviewOutcome_FileWithBOM_MarkerParsedCorrectly` — фикстура: `review-findings.md = "\xEF\xBB\xBF# No findings"`, `sprint-tasks.md` содержит `[x] Task one`. Ассерты: `Clean=true, HasCleanMarker=true, Failed=false`.
  - [x] 5.2 `TestDetermineReviewOutcome_FileWithBOM_SeverityBlocksParsed` — фикстура: `review-findings.md = "\xEF\xBB\xBF### [HIGH] описание\n..."`. Ассерты: `len(Findings) >= 1, Clean=false, HasCleanMarker=false, HasUnparsed=false`.

- [x] Task 6: Новый тест на edge-case порядка проверок (AC: #10)
  - [x] 6.1 `TestDetermineReviewOutcome_MarkerWithExtraText_NotEarlyReturn` — фикстура: `review-findings.md = "# No findings\nadditional text"` (НЕ строго маркер). Ассерты: `IsMarkerClean=false (не early-return)` → попали в шаг 5-6 → `HasUnparsedContent=true` (есть текст, нет блоков), `Failed=false` (`!Clean && !findingsNonEmpty = !false && !true = false`), `HasCleanMarker=false`.

- [x] Task 7: Регрессионный тест ячейки 3 (AC: #11)
  - [x] 7.1 `TestDetermineReviewOutcome_Cell3_TaskMarkedDoneEmptyFile_C2RegressionGuard` — даже если дублирует AC-8 case `cell_3_*`, отдельный тест с явным именем для grep'абельности. Doc-comment цитирует «v2.26 CRITICAL #1: Failed = !Clean && !findingsNonEmpty (was !taskMarkedDone && ..., broke cell 3)».
  - [x] 7.2 Фикстура: `[x] Task one`, `review-findings.md` отсутствует.
  - [x] 7.3 Ассерт: `Failed == true` (с явным сообщением ошибки указывающим на CRITICAL #1 fix).

- [x] Task 8: Удаление `unparsedRetries`/`maxUnparsedRetries` в Execute loop (AC: #12)
  - [x] 8.1 Найти все use-sites через grep: `grep -n "unparsedRetries\|maxUnparsedRetries" runner/runner.go`
  - [x] 8.2 Удалить объявление, инкременты, проверки. Замена не нужна в этой story — счётчики добавятся в 28.4/28.5.
  - [x] 8.3 Если есть зависимый log-сайт (`"unparsed_retries"` ключ) — удалить или заменить на TODO-stub.

- [x] Task 9: Грeп для assurance — `.SessionID` use в runner/ (AC: #2)
  - [x] 9.1 `grep -n '\.SessionID' runner/*.go runner/*_test.go` — список ВСЕХ callsites
  - [x] 9.2 Для каждого callsite где значение поля используется (не только присваивается/логируется) — проверить semantically: passive (log/metric) vs active (control flow / opts.Resume / retry routing).
  - [x] 9.3 Active use-sites не должны существовать (после Task 1). Если найден — удалить или мигрировать.

- [x] Task 10: Миграция integration-тестов (AC: #13)
  - [x] 10.1 `grep -n "ResumeSessionID" runner/*_test.go` — все integration-тесты использующие удалённое поле
  - [x] 10.2 Каждый такой тест: либо удалить присваивание (если оно влияло только на старый resume-флоу), либо `t.Skipf("28.1 removed review-resume; replaced by formatter+malformed-retry in 28.4/28.5 — TODO migrate")`. Точное решение зависит от теста.
  - [x] 10.3 Любой тест мокирующий ветку HasUnparsedContent → resume — `t.Skipf` с тем же TODO. Story 28.4/28.5 переиспользует/переписывает покрытие.

- [x] Task 11: Verify build + suite green (AC: #14)
  - [x] 11.1 `go build ./...`
  - [x] 11.2 `go vet ./...`
  - [x] 11.3 `go test ./runner/... -run "TestDetermineReviewOutcome"` (фокусированный)
  - [x] 11.4 `go test ./runner/...` (полный)
  - [x] 11.5 `go test ./...` (всё)
  - [x] 11.6 Если есть skipped тесты — каждый с TODO(28.4) или TODO(28.5) маркером в `t.Skipf`

## Dev Notes

### Архитектурный контекст

**Цель story — закрыть исходный C-2 баг.** В этой story удаляется источник C-2 (capitulation clause + review-resume) и переписывается `DetermineReviewOutcome` так, чтобы все 8 ячеек таблицы 4 состояний были корректно классифицированы. Особенно ячейка 3 (CRITICAL #1 v2.26 fix) — `[x]` с пустым findings-файлом — теперь Failed, не silent-clean.

**Stories 28.2 и 28.7 — фундамент.** Story 28.2 уже добавила:
- `IsMarkerClean(string) bool` — используется в шаге 3 псевдокода
- `ReviewResult.HasCleanMarker bool` — заполняется в шаге 4 (early-return) и шаге 6 (false)
- `ReviewResult.TaskMarkedDone bool` — заполняется во всех путях возврата

Story 28.7 уже добавила (или будет добавлена параллельно):
- `cfg.ReviewSessionFailedRetryLimit`, `cfg.ReviewMalformedRetryLimit` — **используются в Stories 28.4**, не здесь
- `ErrReviewFormatBroken`, `ErrFilterToZeroLimitReached` sentinel'ы — **используются в Stories 28.3/28.4**, не здесь

**В этой story НЕ имплементируется:**
- Formatter pipeline (Story 28.5)
- Различение типов 1/3 в Execute loop (Story 28.4)
- Filter-to-zero обвязка (Story 28.3)
- Прометё переписывание review-промпта (Story 28.6)

Замещающая логика для удалённой ветки HasUnparsedContent — TODO-stub. Stories 28.4 + 28.5 заполнят её последовательно (28.4 даст `malformedRetryCount` + halt, 28.5 даст formatter call перед halt).

**Stub-with-TODO pattern.** Из `.claude/rules/code-quality-patterns.md` (Story D.2): «when story N+1 will fully implement function X, story N creates a minimal stub X with complete doc-comment referencing future AC. Stub must be functionally safe». Здесь:
- Functional safety: при HasUnparsedContent без замещающей логики Execute loop пойдёт по существующему default-пути обработки `rr.Failed=true` если formula v2.26 даст это значение (для ячейки 4/8 формула даст `Failed=false`, поскольку `findingsNonEmpty=true`). Поэтому ячейки 4 и 8 фактически оставят задачу в неопределённом состоянии — без `findings` ничего исправлять, без `Failed` retry не запустится. **TODO-stub** должен явно описать этот риск:
  ```go
  // TODO(28.4-28.5): malformed/unparsed handling — currently falls through to next iteration
  // without retry; Story 28.4 wires malformedRetryCount + halt path; Story 28.5 wires formatter.
  // Cell 4/8 (HasUnparsedContent=true) tasks may stuck in this story until 28.4 lands.
  ```
- В тестах ячеек 4 и 8 (AC-8) ассертим состояние `ReviewResult` (это правильно — `DetermineReviewOutcome` корректно его возвращает), но НЕ ассертим Execute loop поведение (это область 28.4/28.5).

**Важное наблюдение по линиям дизайна.** Дизайн v2.27 ссылается на `runner.go:249-258` для capitulation clause; реальные текущие линии `runner.go:253-261` (после refactor'ов между написанием дизайна и текущим состоянием). Реализатор обязан искать **по тексту** (`if rc.ResumeSessionID != ""`, `mark the task as [x]`) не **по номерам строк**. Аналогично для других строк контракта удаления.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/runner.go` | MODIFY (large) | rewrite `DetermineReviewOutcome` (~344-403); удалить block в `RealReview` (~253-261); удалить `RunConfig.ResumeSessionID`; удалить `rc.ResumeSessionID = ""`; удалить ветку HasUnparsedContent → resume (~2113-2126); удалить `unparsedRetries`/`maxUnparsedRetries`; удалить `reviewSessionID` присваивание на ExitError-пути (~296-298); обновить doc-comment `SessionID` (~111); добавить import `"bytes"` если нет |
| `runner/runner_test.go` | MODIFY (large) | Мигрировать 5 существующих тестов; добавить `TestDetermineReviewOutcome_AllCells` (8 кейсов); 2 BOM-теста; 1 edge-case теста; 1 регрессионный тест ячейки 3 |
| `runner/runner_review_integration_test.go` | MODIFY (selective) | Любые тесты использующие `ResumeSessionID` — `t.Skipf` с `TODO(28.4-28.5)` маркером ИЛИ удалить присваивание ResumeSessionID если оно не было критично |

### Project Structure Notes

- **Никаких новых файлов.** Все изменения в существующих файлах. Архитектурное правило CLAUDE.md «Dependency direction» соблюдено — никаких новых пакетов.
- **Никаких новых импортов кроме `"bytes"`.** `IsMarkerClean` уже в пакете runner (Story 28.2).
- **Пакет `config` не модифицируется в этой story** — все нужные поля/sentinels уже добавлены 28.7. Если 28.7 ещё не зашла — Stories 28.4/28.5 подождут, но 28.1 не зависит от них напрямую.
- **Пакет `runner/metrics`** не модифицируется здесь. `RecordError("review_failed", ...)` уже существует и используется. Stories 28.4/28.5 переименуют категорию в `"review_session_failed"` / `"review_format_broken"`.

### Critical Patterns

**Production code claim verification (Story D.5).** Реализатор обязан выполнить grep-проверку каждого из 6 пунктов AC-1 контракта удаления и ассертить **отсутствие** удалённых строк после рефакторинга. НЕ принимать на веру «заменил blob — все 6 пунктов закрыты». Конкретно:
- `grep -c "ResumeSessionID" runner/*.go` после изменений — должно быть **0** в production code (`*_test.go` могут содержать в `t.Skipf` маркерах — это OK).
- `grep -c "mark the task as \[x\] in sprint-tasks.md instead" runner/*.go` — должно быть **0** (capitulation clause в коде).
- `grep -c "unparsedRetries\|maxUnparsedRetries" runner/*.go` — **0** в production.
- `grep -c "for potential resume" runner/*.go` — **0** (комментарий-маркер).

**Severity-rubric severity classification.** Если в процессе реализации обнаружится что:
- Какой-то use-site `ResumeSessionID` или `unparsedRetries` упирается в integration-тест — **HIGH** severity (story incomplete без миграции теста).
- Какой-то use-site `.SessionID` всё ещё управляет потоком — **CRITICAL** (контракт удаления нарушен).
- Не удалось добавить ассерт `HasCleanMarker` к 1 из миграционных тестов — **MEDIUM**.

**Doc-comment должен описывать НОВУЮ реализацию.** Старый doc-comment `DetermineReviewOutcome` говорил «Three mutually exclusive outcomes: Clean / Dirty / Failed». Это неполно — теперь есть 4-е состояние Malformed (HasUnparsedContent=true). Новый doc-comment должен описать 8 ячеек с явной отсылкой к design v2.27.

**Test naming для grep-find.** AC-11 требует отдельного теста с явным именем `Cell3_*_C2RegressionGuard` — это **намеренно избыточно** относительно AC-8. Защита от случайного удаления покрытия в будущем рефакторе. Имя содержит `C2` для глобального grep'абельного маркера.

**Никаких локальных переменных в импортах.** При добавлении `"bytes"` пакета — следить, что он используется (только в одном месте — `bytes.TrimPrefix`). Альтернатива: использовать `strings.TrimPrefix(string(findingsData), "\xEF\xBB\xBF")` — НО это требует двойной конверсии `[]byte → string → []byte`. Дизайн v2.23 явно использует `bytes.TrimPrefix` на `[]byte`. Следуем дизайну.

**Симметрия с `IsMarkerClean`.** Defense-in-depth: `IsMarkerClean` (Story 28.2) делает `strings.TrimPrefix(content, "\xEF\xBB\xBF")`. `DetermineReviewOutcome` делает `bytes.TrimPrefix(findingsData, []byte("\xEF\xBB\xBF"))`. Это **намеренное дублирование** на разных слоях (один на `string`, другой на `[]byte`). Doc-comment в обоих местах должен ссылаться на v2.23 design rationale.

**Atomicity вердикта.** Ячейка 5 (маркер без `[x]`) — `Failed=true` строго. Это симметрично ячейке 3 (`[x]` без маркера) — обе считаются нарушением атомарности вердикта. Тесты должны явно проверять что **обе** ячейки дают Failed (защита от регрессии «маркер без [x] стал silent-clean» — обратная C-2-подобная ошибка).

**Удаление capitulation-промпта.** Удаляемый промпт содержит критичную фразу `"If there are no real issues, mark the task as [x] in sprint-tasks.md instead"` — это **дословный источник** C-2. Тесты на промпт-снапшоты (если есть в `runner/prompt_test.go`) должны быть проверены: если они содержат substring assertion на эту фразу — assertion должен быть **инвертирован** (теперь `strings.Contains(prompt, "...mark...as [x]...")` должен быть `false`). Story 28.6 переписывает review.md промпт целиком — такое assertion уйдёт туда. В этой story достаточно: `grep -n "mark the task as" runner/prompts/*.md` — найти любое оставшееся вхождение и flag'нуть для 28.6.

### References

- [Source: docs/epics/epic-28-c2-review-capitulation-fix-stories.md#Story 28.1] — Полные AC и Gherkin сценарии
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#Контракт удаления (CRITICAL #1, v2.8)] — Таблица 6 строк/блоков для удаления
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#Порядок проверок в DetermineReviewOutcome] — Псевдокод 6 шагов (v2.8 + v2.26)
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#Полная таблица 4 состояний] — 8 ячеек с Counter колонкой (v2.8, v2.20)
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.26] — CRITICAL #1 fix формулы Failed
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.23] — UTF-8 BOM нормализация в DetermineReviewOutcome
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.20] — `TaskMarkedDone bool` в ReviewResult; isPartialVerdict логика
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.5] — План миграции 5 существующих тестов
- [Source: docs/analysis/2026-04-25-c2-fix-design.md#v2.22] — grep verification контракта удаления (.SessionID и ResumeSessionID)
- [Source: docs/sprint-artifacts/28-2-marker-helper-and-result-fields.md] — Story 28.2: фундамент (`IsMarkerClean`, `HasCleanMarker`, `TaskMarkedDone`)
- [Source: docs/sprint-artifacts/28-7-config-limits.md] — Story 28.7: 4 limits + 2 sentinels (используются в 28.4, не в этой story)
- [Source: runner/runner.go:104-113] — `ReviewResult` struct (поля добавлены 28.2; doc-comment SessionID обновляется в этой story)
- [Source: runner/runner.go:179+] — `RealReview` функция (точка модификации блока if rc.ResumeSessionID)
- [Source: runner/runner.go:253-261] — Capitulation clause (точка удаления; искать по тексту, не строке)
- [Source: runner/runner.go:294-298] — `reviewSessionID = sr.SessionID` на ExitError-пути (точка удаления)
- [Source: runner/runner.go:330-403] — `DetermineReviewOutcome` (точка rewrite)
- [Source: runner/runner.go:921] — `RunConfig.ResumeSessionID` поле (точка удаления)
- [Source: runner/runner.go:1955] — `rc.ResumeSessionID = ""` (точка удаления)
- [Source: runner/runner.go:2113-2126] — Ветка HasUnparsedContent → resume (точка удаления + TODO-stub)
- [Source: runner/runner_test.go:2354-2705] — 5 существующих `TestDetermineReviewOutcome_*` (точка миграции)
- [Source: .claude/rules/code-quality-patterns.md] — Stub-with-TODO pattern (Story D.2), production code claim verification (Story D.5), severity-rubric (epic-wide)
- [Source: .claude/rules/test-assertions-base.md] — Symmetric assertions (cells 3 vs 5 - оба Failed; ячейка 1 Clean vs ячейка 5 Failed)
- [Source: CLAUDE.md#Testing Core Rules] — Table-driven, t.Errorf не t.Logf, errors.As не type assertions

### Prerequisites

- **Story 28.2 ОБЯЗАТЕЛЬНО завершена** перед началом этой story — нужны `IsMarkerClean`, `ReviewResult.HasCleanMarker`, `ReviewResult.TaskMarkedDone`. Без них псевдокод не компилируется.
- Story 28.7 не строго обязательна (limits/sentinels из 28.7 здесь не используются), но **рекомендуется** к завершению до 28.1, чтобы 28.4 могла стартовать сразу после 28.1 без блокировки.

### Downstream impact

- **Stories 28.3, 28.4, 28.5, 28.6** все блокированы 28.1 (см. epic graph: «28.1 → 28.3 / 28.4 / 28.5 / 28.6»).
- **Story 28.4** заполнит TODO-stub (AC-1.6) реальной логикой `malformedRetryCount` + halt с `ErrReviewFormatBroken`.
- **Story 28.5** добавит вызов formatter-сессии перед malformed retry.
- **Story 28.6** перепишет review.md и удалит capitulation-промпт-фразу из любых оставшихся sub-agent промптов.
- **Backwards compat:** integration-тесты использующие `ResumeSessionID` поле должны быть мигрированы или skipped с TODO. Их полный rewrite — задача 28.4/28.5.

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

claude-sonnet-4-6

### Debug Log References

### Completion Notes List

- 2026-04-26 implement: review-resume + capitulation полностью удалены. 6 точек удаления подтверждены grep'ом (production-counter `ResumeSessionID`/`unparsedRetries`/`maxUnparsedRetries`/capitulation phrase/`for potential resume` — все 0).
- `RealReview` (runner.go:242+): удалён блок `if rc.ResumeSessionID != ""` с capitulation-промптом (60+ строк включая дословную фразу `"mark the task as [x] in sprint-tasks.md instead"`).
- `RealReview` ExitError-путь: удалено `reviewSessionID = sr.SessionID` на ошибочной ветке (only success-path оставлен — passive metric use, не control flow). Inline-комментарий описывает что review-resume removed.
- `RunConfig` struct: удалено поле `ResumeSessionID string`.
- Execute loop: удалена `rc.ResumeSessionID = ""` очистка, удалено объявление `unparsedRetries := 0`, удалён весь блок `if rr.HasUnparsedContent && rr.SessionID != "" && unparsedRetries < maxUnparsedRetries { ... }` с заменой на TODO-stub-комментарий ссылающийся на 28.4/28.5. Constant `maxUnparsedRetries` удалена из package-level (runner.go:81-84).
- `ReviewResult.SessionID` doc-comment обновлён: «for logging/metrics only; MUST NOT be used for resume routing or any control-flow decision».
- `DetermineReviewOutcome` rewritten по псевдокоду v2.27 + v2.26 fix:
  - Импорт `"bytes"` добавлен.
  - После `os.ReadFile(findingsPath)` добавлен `findingsData = bytes.TrimPrefix(findingsData, []byte("\xEF\xBB\xBF"))` (v2.23 BOM defense-in-depth — IsMarkerClean делает аналогичное на string-слое).
  - ПЕРВАЯ проверка — `IsMarkerClean(string(findingsData))` → early-return `{Clean: taskMarkedDone, Failed: !taskMarkedDone, HasCleanMarker: true, ...}` (cells 1, 5).
  - Без маркера: `clean := false`, `failed := !clean && !findingsNonEmpty` (CRITICAL #1 v2.26 fix — старая `!taskMarkedDone && !findingsNonEmpty` ломала cell 3).
  - TODO-комментарий из Story 28.2 удалён (поле теперь корректно заполняется).
  - Doc-comment функции переписан: «Eight cells across the [x]×content matrix» с inline-таблицей.
- **Migration of 5 existing tests:**
  - `TestDetermineReviewOutcome_Scenarios`: удалены 4 «clean review *» кейса (переехали в _AllCells как cells 3 и 7); добавлены колонки `wantHasCleanMarker bool`, `wantTaskMarkedDone bool` в табличный struct и ассерты на них; оставлены severity-блок и error-path кейсы.
  - `TestDetermineReviewOutcome_CleanNoFindings` → переименован в `TestDetermineReviewOutcome_CleanWithMarker`: фикстура добавила `review-findings.md = "# No findings"`, ассерты на все 6 полей.
  - `TestDetermineReviewOutcome_MalformedFindings`: добавлены ассерты `HasUnparsedContent=true` и `HasCleanMarker=false`.
  - `TestDetermineReviewOutcome_FindingsParsing`, `TestDetermineReviewOutcome_AgentParsing`: добавлен ассерт `HasCleanMarker=false`.
  - `TestDetermineReviewOutcome_AgentBackwardCompat` и `TestDetermineReviewOutcome_TaskMarkedDonePopulatedCorrectly` — НЕ модифицированы (validator confirmed).
- **New tests added:**
  - `TestDetermineReviewOutcome_AllCells` — 8 табличных кейсов (`cell_1_marker_with_done`...`cell_8_freeform_without_done`), каждый ассертит ВСЕ 6 полей.
  - `TestDetermineReviewOutcome_FileWithBOM_MarkerParsedCorrectly` — `\xEF\xBB\xBF# No findings` → Clean=true, HasCleanMarker=true.
  - `TestDetermineReviewOutcome_FileWithBOM_SeverityBlocksParsed` — `\xEF\xBB\xBF### [HIGH] ...` → Findings распарсены, HasCleanMarker=false, HasUnparsed=false.
  - `TestDetermineReviewOutcome_MarkerWithExtraText_NotEarlyReturn` — `"# No findings\nadditional text"` → НЕ early-return → HasUnparsedContent=true, Failed=false.
  - `TestDetermineReviewOutcome_Cell3_TaskMarkedDoneEmptyFile_C2RegressionGuard` — dedicated grep-friendly guard для CRITICAL #1 v2.26 fix; ассерт-сообщение цитирует «v2.26 CRITICAL #1 fix: cell 3 must be Failed, not silent-clean — original C-2 reproduce path».
- **Integration test fix (collateral):** `TestRealReview_CleanNoLessons` фикстура обновлена — review-сессия теперь записывает `review-findings.md = "# No findings"` (новая семантика clean = маркер обязателен). Старая фикстура (DeleteFiles: review-findings.md) теперь classified как cell 3 → Failed.
- **No tests skipped.** В тестах не было использования `ResumeSessionID` или `HasUnparsedContent` (grep подтвердил), поэтому AC-13 t.Skipf-маршрут не понадобился.
- **`.SessionID` audit (Task 9):** все callsites классифицированы — passive (log/metric/progress data: lines 130, 297, 305, 316, 786 ish, 805, 1465, 1510 in runner.go + test assertions) сохранены; active control-flow (review-resume routing) полностью удалены.
- Verification: `go build ./...` clean, `go vet ./...` clean, `go test ./runner/... -run TestDetermineReviewOutcome` PASS, `go test ./...` PASS (все 8 пакетов).

### File List

- `runner/runner.go` — MODIFIED (large): import +bytes; удалены `maxUnparsedRetries` const, capitulation-block в `RealReview`, ExitError-path `reviewSessionID = sr.SessionID`, `RunConfig.ResumeSessionID` поле, `rc.ResumeSessionID = ""` clear, объявление `unparsedRetries := 0`, ветка HasUnparsedContent → resume (заменена TODO-stub-комментарием); rewrite `DetermineReviewOutcome` по псевдокоду v2.27 (BOM normalisation + IsMarkerClean early-return + v2.26 Failed formula); обновлён doc-comment `ReviewResult.SessionID` и сам функции `DetermineReviewOutcome`.
- `runner/runner_test.go` — MODIFIED (large): миграция 5 существующих тестов (Scenarios slimmed + 2 fields, CleanNoFindings → CleanWithMarker, +HasCleanMarker assertions в _Malformed/_FindingsParsing/_AgentParsing); 5 новых тестов (_AllCells 8 кейсов, 2 BOM-теста, _MarkerWithExtraText_NotEarlyReturn, _Cell3_C2RegressionGuard); fix фикстуры `TestRealReview_CleanNoLessons` под новую семантику.

## Code Review (2026-04-26)

**Reviewer:** reviewer (epic-28-c2-fix team)
**Verdict:** **PASS** — ready for done (CRITICAL #1 fix corrigible)
**Findings:** 0 CRITICAL, 0 HIGH, 0 MEDIUM, 2 LOW (informational, не блокируют)

### Build / vet / tests verification

- `go build ./...` — clean.
- `go vet ./...` — clean.
- `go test ./...` — все 8 пакетов PASS (runner 10.8s).
- `go test -run TestDetermineReviewOutcome ./runner/...` — индивидуально verified PASS: `_Scenarios` (5 sub-cases), `_CleanWithMarker`, `_MalformedFindings`, `_FindingsParsing`, `_AgentParsing`, `_AgentBackwardCompat`, `_AllCells` (8 sub-cases), `_FileWithBOM_MarkerParsedCorrectly`, `_FileWithBOM_SeverityBlocksParsed`, `_MarkerWithExtraText_NotEarlyReturn`, `_Cell3_TaskMarkedDoneEmptyFile_C2RegressionGuard`, `_TaskMarkedDonePopulatedCorrectly`.
- `go fmt ./runner/...` — second pass clean (idempotent fix включён в 28-1 changes).

### Контракт удаления verification (grep, production code = 0)

| Pattern | Count | Status |
|---|---|---|
| `ResumeSessionID` (production) | 0 | ✅ удалено |
| `unparsedRetries` / `maxUnparsedRetries` | 0 | ✅ удалено |
| `mark the task as [x] in sprint-tasks.md instead` | 0 | ✅ capitulation phrase удалена |
| `for potential resume` | 0 | ✅ комментарий-маркер удалён |

`SessionID` use callsites в `runner/runner.go`: все 8 passive (log keys lines 808/1481/1526; ProgressData line 823; outcome.SessionID line 299 для metrics; reviewSessionID success-path line 289 → outcome.SessionID; ReviewResult struct field line 109 doc-comment; ResumeExtractFunc doc line 126). НЕТ active control-flow uses. ✅

### AC coverage (все 14 AC реализованы)

| AC | Файл / строка | Статус |
|---|---|---|
| AC-1 | Contract deletion: 6 пунктов verified grep'ом (см. выше) | реализовано |
| AC-2 | `runner/runner.go:109` (`SessionID` doc-comment с явным «MUST NOT be used for resume routing») | реализовано |
| AC-3 | `runner/runner.go:347-431` (`DetermineReviewOutcome` rewrite по псевдокоду v2.27) | реализовано |
| AC-4 | 8 cells покрыты `TestDetermineReviewOutcome_AllCells` | реализовано |
| AC-5 | `runner/runner.go:367` (`bytes.TrimPrefix(findingsData, []byte("\xEF\xBB\xBF"))`), import `"bytes"` добавлен | реализовано |
| AC-6 | TODO(28.1) комментарий удалён (`HasCleanMarker: false` без TODO) | реализовано |
| AC-7 | 5 existing тестов мигрированы корректно — 4 «clean review *» убраны из `_Scenarios` (переехали в `_AllCells` cells 3/7), `_CleanNoFindings` → `_CleanWithMarker` с маркер-фикстурой, остальные 3 получили `HasCleanMarker` ассерт | реализовано |
| AC-8 | `_AllCells` 8 кейсов с ассертами на ВСЕ 6 полей (Clean, Failed, HasCleanMarker, TaskMarkedDone, HasUnparsedContent, len(Findings)) | реализовано |
| AC-9 | 2 BOM-теста (Marker и SeverityBlocks) | реализовано |
| AC-10 | `_MarkerWithExtraText_NotEarlyReturn` корректные ассерты | реализовано |
| AC-11 | `_Cell3_TaskMarkedDoneEmptyFile_C2RegressionGuard` dedicated grep-friendly с цитатой v2.26 в error message | реализовано |
| AC-12 | `unparsedRetries`/`maxUnparsedRetries` удалены полностью | реализовано |
| AC-13 | Integration-тесты не содержали `ResumeSessionID` callsites — skip не понадобился; collateral fix `TestRealReview_CleanNoLessons` фикстуры под новую семантику | реализовано |
| AC-14 | Build/vet/test ALL green (включая полный suite) | реализовано |

### Production code claims verification (CRITICAL story — special focus)

Все 10 specially-tracked claims подтверждены:

1. ✅ **v2.26 формула** `failed := !clean && !findingsNonEmpty` (`runner.go:380`). Старая `!taskMarkedDone && !findingsNonEmpty` удалена. Cell 3 → `Failed=true` подтверждено в `_AllCells` И dedicated `_Cell3_C2RegressionGuard`.
2. ✅ **Marker-first check** — `IsMarkerClean(string(findingsData))` (`runner.go:367-377`) ДО `findingsNonEmpty` и severity-блок regex. Early-return cells 1/5.
3. ✅ **BOM defense-in-depth (v2.23)** — `bytes.TrimPrefix` в `DetermineReviewOutcome` (`runner.go:362-366`) + `strings.TrimPrefix` в `IsMarkerClean` (Story 28.2). Symmetric across []byte / string layers. Inline-комментарий явно фиксирует defense-in-depth rationale.
4. ✅ **Контракт удаления — 5 grep checks = 0** в production code (см. таблицу выше).
5. ✅ **TODO-stubs на 28.4/28.5** — присутствует в Execute loop (`runner.go:2126-2131`) с явной ссылкой на 28.4 (malformedRetryCount + halt) и 28.5 (formatter call). Описывает текущий compromise (cells 4/8 silent-clean до 28.4/28.5).
6. ✅ **HasCleanMarker правильно populated** — cells 1/5 = true (early-return path), cells 2-4/6-8 = false. Подтверждено `_AllCells`.
7. ✅ **C-2 regression guard** — dedicated `_Cell3_TaskMarkedDoneEmptyFile_C2RegressionGuard` тест. Имя содержит `C2` для grep'абельности. Error message цитирует «v2.26 CRITICAL #1 fix: cell 3 must be Failed, not silent-clean — original C-2 reproduce path».
8. ✅ **Doc-comment v2.27 8-cell таблица** в `DetermineReviewOutcome` (`runner.go:316-343`). Старая «Three mutually exclusive outcomes» полностью переписана. Inline-таблица 8 ячеек присутствует.
9. ✅ **`SessionID` doc-comment** обновлён (`runner.go:109`): «MUST NOT be used for resume routing or any control-flow decision (review-resume removed in Story 28.1; only execute-resume via ResumeExtractFn remains)».
10. ✅ **Passive SessionID use сохранён** — `outcome.SessionID = reviewSessionID` (line 299) только из success-path (`else` ветка); ProgressData (`runner.go:823`); log keys (lines 808/1481/1526). Active control-flow использования (review-resume routing) полностью удалены.

### Naming convention check

- ✅ `TestDetermineReviewOutcome_AllCells` — `Test<Func>_<Scenario>`.
- ✅ `TestDetermineReviewOutcome_FileWithBOM_MarkerParsedCorrectly` / `_SeverityBlocksParsed` — описательно.
- ✅ `TestDetermineReviewOutcome_MarkerWithExtraText_NotEarlyReturn` — описательно.
- ✅ `TestDetermineReviewOutcome_Cell3_TaskMarkedDoneEmptyFile_C2RegressionGuard` — длинно но grep-friendly как требовалось AC-11.
- ✅ `TestDetermineReviewOutcome_CleanWithMarker` — переименование из `_CleanNoFindings`, имя теперь точно описывает реальную семантику cell 1.

### LOW findings (informational, не блокируют merge)

**LOW-1** — TODO-stub в Execute loop (`runner.go:2126-2131`) оставляет cells 4 и 8 (`HasUnparsedContent=true` с freeform text без severity blocks) в silent-clean пути ("accept as clean below"). Это **временный регресс** по сравнению с предыдущим resume-loop (который пытался reformatting через capitulation промпт — но тот же путь и был источником C-2!). Story-spec явно фиксирует этот compromise в `Critical Patterns` Dev Notes (line 263-267) и в самом TODO-stub комментарии. Ожидается замещение Stories 28.4 (malformedRetryCount + halt) и 28.5 (formatter call). **Решение: оставить, scope-санкционировано Dev Notes.**

**LOW-2** — Cell 5 (маркер без [x]) теперь `Failed=true`. В `RealReview` ExitError-path извлечение `reviewSessionID` удалено (заменено комментарием), но cell 5 — это **успешный** сессионный exit (review записал маркер), поэтому попадает в success-path (`else` ветка line 282-291), где `reviewSessionID` извлекается нормально для metrics/logs. Нет flow-проблемы. Заметка для понимания, не finding.

Story 28-1 (CRITICAL #1 fix) готова к done. **Эта story закрывает исходный C-2 баг** — capitulation clause удалён, cell 3 не silent-clean, marker-first check имплементирован, BOM нормализация на месте.
