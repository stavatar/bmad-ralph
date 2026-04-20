# Открытые баги: Escalation — ReplaceTask и EpicRegen

Дата: 2026-03-27 | Источник: анализ реального краша ralph на проекте codeLearnPlatform
**Статус (2026-04-19): РЕАЛИЗОВАНО** — все 4 story (N.1–N.4) реализованы и покрыты тестами.

## Реализация

| Story | Функциональность | Файлы |
|-------|------------------|-------|
| N.1 | `ReplaceTaskByLine` + `CurrentTaskLineNum` + приоритетный switch в `handleRewrite` (mock → mock → by-line → fallback) | `runner/scan.go`, `runner/escalation.go`, `runner/runner.go` |
| N.2 | `TaskEntry.EpicID` + парсинг `source:` в `ScanTasks` (регексы `sourceRE`/`epicStemRE`, окно 5 строк) + `CurrentTaskEpicID` в TaskEscalation | `runner/scan.go`, `runner/escalation.go`, `runner/runner.go` |
| N.3 | `extractEpicID(content, taskText, hintEpicID)` — hint shortcut без парсинга content | `runner/escalation.go` |
| N.4 | `extractEpicSection` + `replaceEpicOpenTasks` с BMAD-веткой (`isBMADContent(content)` — детекция по содержимому, НЕ по epicID name) + helpers `sourceEpicMatches`, `taskOwnsBMADEpic`; точное равенство stems | `runner/escalation.go` |

Sentinel errors: `ErrReplaceLineOutOfRange`, `ErrReplaceNotOpenTask` (в `runner/scan.go`).

Тестовое покрытие: ~30 новых unit + integration тестов (`TestReplaceTaskByLine_*`, `TestScanTasks_EpicID*`, `TestExtractEpicID_HintShortcut/LegacyHeaderMode/LegacySingleEpic/NotFound`, `TestExtractEpicSection_BMAD*/LegacyEpicNPrefix`, `TestReplaceEpicOpenTasks_BMAD*/LegacyEpicNPrefix`, `TestHandleEpicRegen_BMADFixture`).

---

## BUG-A: ReplaceTask не находит задачу в файле

### Суть

`ReplaceTask` ищет задачу в sprint-tasks.md по строке:
```go
search := "- [ ] " + oldText
```

Но `oldText` (он же `CurrentTaskText`) берётся из `result.OpenTasks[0].Text`, а `TaskEntry.Text` хранит **полную строку из файла**, включая `"- [ ] "` prefix.

В итоге поиск строит `"- [ ] " + "- [ ] Extend..."` = `"- [ ] - [ ] Extend..."` — **двойной prefix**, которого в файле нет. Задача никогда не находится.

### Дополнительная проблема: рассинхронизация текста

Реальный случай: задача в sprint-tasks.md содержала упрощённую сигнатуру:
```
createAndRunImport(buffer, mentorId)
```

А `CurrentTaskText` хранил полную TypeScript-версию с generic-типами:
```
createAndRunImport(buffer: Buffer, mentorId: string): Promise<{ imported: number, errors: Array<{ line: number, message: string }> }>
```

Это происходит если sprint-tasks.md был изменён после начала выполнения задачи (epic regen, ручная правка). Поиск по тексту сломается даже если double-prefix будет исправлен.

### Наилучшее решение: поиск по номеру строки

Вместо поиска по тексту — сохранять номер строки в `TaskEscalation`:

```go
// runner/escalation.go — добавить поле
type TaskEscalation struct {
    ...
    CurrentTaskLineNum int    // номер строки в tasks file (1-based), для ReplaceTask
    CurrentTaskText    string // текст задачи (для prompt и логов)
}

// runner/runner.go — при инициализации
task := result.OpenTasks[0]
taskEsc := TaskEscalation{
    CurrentTaskText:    task.Text,
    CurrentTaskLineNum: task.LineNum,
}
```

```go
// runner/scan.go — новая функция
// ReplaceTaskByLine заменяет задачу по номеру строки (1-based).
// Надёжна к изменениям текста и TypeScript-типам в AC.
func ReplaceTaskByLine(tasksFile string, lineNum int, newText string) error {
    content, err := os.ReadFile(tasksFile)
    if err != nil {
        return fmt.Errorf("runner: replace task: read: %w", err)
    }
    lines := strings.Split(string(content), "\n")
    idx := lineNum - 1
    if idx < 0 || idx >= len(lines) {
        return fmt.Errorf("runner: replace task: line %d out of range (file has %d lines)", lineNum, len(lines))
    }
    // Убедиться что строка действительно открытая задача
    if !strings.Contains(lines[idx], "- [ ]") {
        return fmt.Errorf("runner: replace task: line %d is not an open task: %q", lineNum, lines[idx])
    }
    // Получить отступ оригинальной строки
    indent := lines[idx][:len(lines[idx])-len(strings.TrimLeft(lines[idx], " \t"))]
    lines[idx] = indent + "- [ ] [REWRITTEN] " + newText
    if err := os.WriteFile(tasksFile, []byte(strings.Join(lines, "\n")), 0644); err != nil {
        return fmt.Errorf("runner: replace task: write: %w", err)
    }
    return nil
}
```

```go
// runner/escalation.go — handleRewrite, заменить вызов
replaceErr := ReplaceTaskByLine(r.TasksFile, taskEsc.CurrentTaskLineNum, newTaskText)
```

**Почему лучший вариант:**
- Не зависит от текста задачи — работает с любыми TypeScript generic, спецсимволами, длинными описаниями
- Не зависит от prefix `"- [ ] "` — читает строку напрямую
- Надёжен при рассинхронизации текста (epic regen, ручная правка)
- Проверяет что строка действительно `"- [ ] "` перед заменой — защита от off-by-one

**Обратная совместимость:** Оставить старый `ReplaceTask(tasksFile, text, newText)` для тестов и внешнего использования, добавить новый `ReplaceTaskByLine`.

---

## BUG-B: extractEpicID не может определить epic для задачи

### Суть

`extractEpicID` ищет заголовки вида `## Epic: <epicID>`:
```go
var epicHeaderRE = regexp.MustCompile(`^## Epic:\s*(.+)$`)
```

Но в реальном sprint-tasks.md (plan_mode: bmad) таких заголовков **нет**. Задачи просто перечислены с `source:` комментариями:
```
- [ ] Extend `backend/src/features/import/import.service.ts` with `ImportService`...
  source: epic-9-import.md#import-service
```

Из-за этого `epicIDs = []`, код идёт в ветку "single-epic file" и пытается найти задачу по `strings.Contains(content, taskText)` — что тоже падает из-за рассинхронизации текста (BUG-A выше).

Дополнительно: даже если задача найдена → возвращается `"default"` → `extractEpicSection("default")` падает → `handleEpicRegen` не знает какой epic переписывать.

### Наилучшее решение: парсить source-комментарии

В sprint-tasks.md каждая задача имеет `source:` строку которая однозначно указывает на epic файл:
```
  source: epic-9-import.md#import-service
```

Добавить второй метод определения epic ID — через поиск `source:` в строках после задачи:

```go
// runner/escalation.go — добавить после epicHeaderRE

// sourceRE matches "  source: epic-N-name.md#section" lines in sprint-tasks.md.
var sourceRE = regexp.MustCompile(`(?i)^\s*source:\s*(\S+)`)

// epicFromSourceRE extracts epic filename prefix from source path.
// "epic-9-import.md#section" → "epic-9-import"
var epicFromSourceRE = regexp.MustCompile(`^(epic-\d+[^.#]*)`)

// extractEpicIDFromSource finds the epic ID for a task by scanning
// source comments in the lines immediately following the task.
// Returns the epic filename stem (e.g. "epic-9-import") or "" if not found.
func extractEpicIDFromSource(lines []string, taskLineIdx int) string {
    // Scan up to 5 lines after the task for a source comment.
    end := taskLineIdx + 5
    if end > len(lines) {
        end = len(lines)
    }
    for i := taskLineIdx + 1; i < end; i++ {
        m := sourceRE.FindStringSubmatch(lines[i])
        if m == nil {
            continue
        }
        // m[1] = "epic-9-import.md#import-service"
        // strip fragment and extension
        withoutFragment := strings.SplitN(m[1], "#", 2)[0]
        withoutExt := strings.TrimSuffix(withoutFragment, ".md")
        if epicFromSourceRE.MatchString(withoutExt) {
            return withoutExt
        }
    }
    return ""
}
```

```go
// Обновить extractEpicID — добавить fallback на source-парсинг
func extractEpicID(content, taskText string) (string, error) {
    lines := strings.Split(content, "\n")

    // 1. Проверить есть ли ## Epic: заголовки (старый формат)
    var epicIDs []string
    for _, line := range lines {
        if m := epicHeaderRE.FindStringSubmatch(strings.TrimRight(line, "\r")); m != nil {
            epicIDs = append(epicIDs, strings.TrimSpace(m[1]))
        }
    }

    // 2. Если нет заголовков — попробовать source: комментарии (BMAD формат)
    if len(epicIDs) == 0 {
        for i, line := range lines {
            if strings.Contains(line, taskText) {
                if epicID := extractEpicIDFromSource(lines, i); epicID != "" {
                    return epicID, nil
                }
                return "default", nil
            }
        }
        // Fallback: поиск по первым 80 символам задачи (защита от рассинхронизации)
        prefix := taskText
        if len(prefix) > 80 {
            prefix = prefix[:80]
        }
        for i, line := range lines {
            if strings.Contains(line, prefix) {
                if epicID := extractEpicIDFromSource(lines, i); epicID != "" {
                    return epicID, nil
                }
                return "default", nil
            }
        }
        return "", fmt.Errorf("runner: epic regen: cannot determine epic ID for task")
    }

    // 3. Старый путь: ## Epic: заголовки
    currentEpic := ""
    for _, line := range lines {
        trimmed := strings.TrimRight(line, "\r")
        if m := epicHeaderRE.FindStringSubmatch(trimmed); m != nil {
            currentEpic = strings.TrimSpace(m[1])
        }
        if currentEpic != "" && strings.Contains(line, taskText) {
            return currentEpic, nil
        }
    }

    return "", fmt.Errorf("runner: epic regen: cannot determine epic ID for task")
}
```

```go
// Обновить handleEpicRegen — поддержать новый epicID формат (не только числа)
// Текущий код: epicHeaderRE ищет "## Epic: 9", но при source-парсинге
// epicID = "epic-9-import" — нужно адаптировать extractEpicSection и replaceEpicOpenTasks
// чтобы они умели работать с source-based файлами (без ## Epic: заголовков).
```

**Почему лучший вариант:**
- Использует реальную структуру sprint-tasks.md — `source:` строки уже есть
- Не требует изменения формата sprint-tasks.md
- Обратно совместим со старым форматом `## Epic:` (два пути)
- Fuzzy-поиск по первым 80 символам защищает от рассинхронизации текста

**Ограничение:** После нахождения epic ID, `extractEpicSection` и `replaceEpicOpenTasks` нужно доработать для BMAD-формата (без `## Epic:` заголовков, разделители `---`). Это отдельная история.

---

## Выбранные решения

| Баг | Выбранный вариант | Суть |
|-----|-------------------|------|
| BUG-A | **Вариант В** | `ReplaceTaskByLine` — замена по номеру строки, не по тексту |
| BUG-B | **Вариант Б/В** | `EpicID` в `TaskEntry` при сканировании + адаптация `extractEpicSection`/`replaceEpicOpenTasks` для BMAD-формата |

---

## Приоритет и зависимости

| # | Баг | Приоритет | Сложность | Блокируется |
|---|-----|-----------|-----------|-------------|
| BUG-A | ReplaceTask double-prefix + текстовая рассинхронизация | P0 | Малая (~50 LOC) | — |
| BUG-B | extractEpicID + BMAD-формат | P1 | Большая (~150 LOC, 3-4 функции) | — |

**BUG-A нужно исправить первым** — он блокирует handleRewrite, является корневой причиной escalation exhausted.

**BUG-B независим от BUG-A**, но крупнее: затрагивает `ScanTasks`, `TaskEntry`, `extractEpicID`, `extractEpicSection`, `replaceEpicOpenTasks`.

---

## Истории для реализации

### Story N.1 — BUG-A: ReplaceTaskByLine (замена по номеру строки)

**Что меняется:** `scan.go`, `escalation.go`, `runner.go`

- AC1: Добавить `CurrentTaskLineNum int` в `TaskEscalation` (escalation.go)
- AC2: Установить `CurrentTaskLineNum = task.LineNum` в runner.go при инициализации задачи
- AC3: Реализовать `ReplaceTaskByLine(tasksFile string, lineNum int, newText string) error` в scan.go
  - Читает файл, split по строкам
  - Проверяет что строка `lineNum` содержит `"- [ ] "` (защита от off-by-one)
  - Сохраняет отступ оригинальной строки
  - Заменяет на `indent + "- [ ] [REWRITTEN] " + newText`
  - Ошибка если lineNum вне диапазона или строка не является открытой задачей
- AC4: В `handleRewrite` использовать `ReplaceTaskByLine` если `CurrentTaskLineNum > 0`, fallback на старый `ReplaceTask` если 0
- AC5: Тест: задача с TypeScript generic-типами `Promise<{imported: number}>` — успешно заменяется по lineNum
- AC6: Тест: lineNum вне диапазона → ошибка с понятным сообщением
- AC7: Тест: строка по lineNum не является `"- [ ] "` → ошибка
- AC8: Тест: fallback на старый ReplaceTask если lineNum == 0

### Story N.2 — BUG-B часть 1: EpicID в TaskEntry (сканирование)

**Что меняется:** `scan.go` (ScanTasks, TaskEntry)

- AC1: Добавить поле `EpicID string` в `TaskEntry`
- AC2: В `ScanTasks` при нахождении открытой задачи — искать `source:` в следующих до 5 строках
- AC3: Парсить `source: epic-N-name.md#section` → `EpicID = "epic-N-name"`
- AC4: Если `source:` не найден — `EpicID = ""` (нет эпика, не критично)
- AC5: Добавить `CurrentTaskEpicID string` в `TaskEscalation`, устанавливать из `task.EpicID` в runner.go
- AC6: Тест: ScanTasks с `source: epic-9-import.md#section` → `TaskEntry.EpicID = "epic-9-import"`
- AC7: Тест: ScanTasks без `source:` строки → `TaskEntry.EpicID = ""`
- AC8: Тест: `source:` с фрагментом `#section` — фрагмент отрезается

### Story N.3 — BUG-B часть 2: extractEpicID через EpicID поле

**Что меняется:** `escalation.go` (extractEpicID, handleEpicRegen)

- AC1: В `extractEpicID` добавить первым шагом: если `taskEsc.CurrentTaskEpicID != ""` — вернуть его сразу (не парсить файл)
- AC2: Сохранить старый путь через `## Epic:` заголовки как fallback
- AC3: Обновить сигнатуру `handleEpicRegen` чтобы передавать `epicID` напрямую из `taskEsc.CurrentTaskEpicID` когда он известен
- AC4: Тест: если `CurrentTaskEpicID = "epic-9-import"` → `extractEpicID` возвращает "epic-9-import" без чтения файла
- AC5: Тест: если `CurrentTaskEpicID = ""` → старый путь через `## Epic:` заголовки

### Story N.4 — BUG-B часть 3: extractEpicSection + replaceEpicOpenTasks для BMAD-формата

**Что меняется:** `escalation.go` (extractEpicSection, replaceEpicOpenTasks)

- AC1: В BMAD-формате нет `## Epic: N` заголовков — задачи разделены `---` и помечены `source: epic-N-name.md#...`
- AC2: `extractEpicSection` для BMAD: находить все задачи с `source:` начинающимся на `epicID`, собирать completed tasks
- AC3: `replaceEpicOpenTasks` для BMAD: заменять открытые `- [ ]` задачи у которых `source:` начинается на `epicID`, оставлять `- [x]` нетронутыми
- AC4: При записи новых задач вставлять их в то место где были старые (не в конец файла)
- AC5: Интеграционный тест: `handleEpicRegen` на fixture похожем на реальный BMAD sprint-tasks.md
- AC6: Тест: старый `## Epic:` формат продолжает работать без изменений
