# Архитектурный анализ: dependency contract при skip + shared_files scheduling

Дата: 2026-03-15

---

## Проблема 1: Skip нарушает dependency contract

### Текущее поведение

В `cmd/ralph/plan.go` функция `runInterleaved` (строка 612-785) реализует wave loop.
Когда волна fail-ит и пользователь выбирает Skip (или `--no-interactive` автоскип):

```go
// строки 716-720, 728-731
for _, epicID := range waveEpics {
    waveResults[epicID] = "skipped"
}
skippedWaves++
goto waveEnd
```

При этом **skipped эпики НЕ добавляются в `completedEpics`** (строки 747-749 выполняются
только для "done" ветки). Это означает:

1. `completedEpics` не содержит записи для skipped эпика
2. В `GenerateWave` (`plan/plan.go:1257-1263`) зависимость строится через:
   ```go
   if content, ok := opts.CompletedEpics[depID]; ok {
       fmt.Fprintf(&depsCtx, "### Epic %s (completed) tasks:\n\n%s\n\n", depID, content)
   }
   ```
3. Если эпик B зависит от эпика A (skipped), `CompletedEpics["A"]` отсутствует
4. B генерируется и выполняется **без какого-либо контекста от A** — "вслепую"

### Каскадный эффект

TopoSort (`plan/dag.go`) гарантирует только **порядок** волн. Он не знает о runtime skip.
Волна 2 с эпиком B (depends_on: [A]) запустится, получит пустой `depsCtx`,
и Claude сгенерирует задачи без учёта того, что A не был реализован.

### Вариант A: Каскадный пропуск зависимых эпиков (РЕКОМЕНДУЕТСЯ)

**Суть:** Если эпик A пропущен, автоматически пропускаются все эпики, транзитивно
зависящие от A.

**Реализация:**
- После skip волны — добавить все skipped ID в множество `skipSet`
- Перед запуском каждой волны — проверить: если хотя бы одна зависимость эпика в `skipSet`,
  пропустить его и добавить в `skipSet`
- В `waveResults` маркировать как `"skipped-cascade"` для различия от прямого skip

```
// Псевдокод (в runInterleaved, перед генерацией волны):
var waveActive []string
for _, epicID := range waveEpics {
    deps := epicByID[epicID].DependsOn
    hasMissingDep := false
    for _, d := range deps {
        if skipSet[d] {
            hasMissingDep = true
            break
        }
    }
    if hasMissingDep {
        skipSet[epicID] = true
        waveResults[epicID] = "skipped-cascade"
        log("[wave N] %s пропущен: зависимость %s не завершена", epicID, d)
    } else {
        waveActive = append(waveActive, epicID)
    }
}
// Генерировать только waveActive
```

| Плюсы | Минусы |
|-------|--------|
| Безопасность: не генерируется код без контекста | Один skip в корне DAG каскадно блокирует всё дерево |
| Простая реализация: ~20 строк в `runInterleaved` | Пользователь может не ожидать такого поведения |
| Детерминировано: результат зависит только от DAG + skip set | Требует хороший UX: показать "пропущено из-за X" |
| Crash recovery: `skipSet` восстанавливается из `WaveResults` | — |

**Сложность:** S (маленькая). Изменения только в `cmd/ralph/plan.go`.

### Вариант B: Предупреждение + продолжение с пустым контекстом

**Суть:** При отсутствии зависимости в `completedEpics` — вывести warning, но продолжить
генерацию. Claude получит пометку "Epic X was skipped, generate self-contained tasks".

**Реализация:**
- В `GenerateWave`, если `depID` нет в `CompletedEpics` — вставить в `depsCtx`
  предупреждение: `"### Epic {depID} (SKIPPED — not implemented)\n"`
- Добавить в промпт `epic-tasks.md` секцию: "If a dependency was skipped, ensure tasks
  are self-contained and don't assume the dependency's code exists"

| Плюсы | Минусы |
|-------|--------|
| Максимальный прогресс: все эпики генерируются | Claude может сгенерировать невалидные задачи |
| Гибкость: пользователь сам решает | Усложняет промпт дополнительными условиями |
| Простая реализация: ~5 строк в `GenerateWave` | Код может не компилироваться без зависимости |

**Сложность:** S.

### Вариант C: Интерактивный выбор per-epic

**Суть:** При обнаружении skipped зависимости — спросить пользователя для каждого
зависимого эпика: Skip / Force (generate anyway) / Abort.

**Реализация:**
- Перед генерацией волны — проверить каждый эпик на missing deps
- Для каждого проблемного эпика — вывести R/S/A prompt (аналогично `promptWaveFailure`)
- В `--no-interactive` режиме — использовать fallback (каскадный skip или force)

| Плюсы | Минусы |
|-------|--------|
| Максимальный контроль пользователя | Замедляет поток: N вопросов на каждый проблемный эпик |
| Подходит для частичных skip | Усложняет `--no-interactive` логику |
| Можно force отдельные эпики | Пользователь может не понимать последствия force |

**Сложность:** M.

### Рекомендация

**Вариант A (каскадный skip)** — основной выбор. Причины:

1. **Ralph — CLI для автономной разработки.** Генерация кода без контекста зависимости
   приводит к невалидному коду, который runner всё равно не сможет корректно выполнить.
   Лучше честно пропустить, чем тратить бюджет на невалидные сессии.

2. **Простота.** ~20 строк кода, один новый статус `"skipped-cascade"` в `WaveResults`.

3. **Композиция с Вариантом B.** Для опытных пользователей можно добавить флаг
   `--force-skip-deps` (или конфиг `plan_force_skip_deps: true`), который переключает
   на поведение Варианта B. Но дефолт должен быть безопасным.

4. **Восстановимость.** При crash recovery `skipSet` восстанавливается из
   `WaveResults["skipped-cascade"]` — логика не ломается.

---

## Проблема 5: shared_files не влияют на scheduling

### Текущее поведение

В `plan/epic.go` структура `EpicEntry` содержит `SharedFiles []string`.
В `plan/validate.go` (строки 154-177) check 9 (`shared_files_overlap`) обнаруживает конфликт:

```go
if len(owners) > 1 {
    errs = append(errs, ValidationError{
        Field:   "shared_files_overlap",
        Message: fmt.Sprintf("file %q modified by epics %v in same wave", file, owners),
        Fix:     "Add dependency between epics or move shared file changes to separate epic",
        Fatal:   false, // <-- только warning
    })
}
```

Проблема: warning не влияет на scheduling. Два эпика, модифицирующие `config.yaml`,
попадают в одну волну, выполняются параллельно в `RunPool`, и их изменения конфликтуют
(один перезаписывает другого, merge conflict в git, или незамеченная потеря данных).

### Анализ: где shared_files используются

1. **validate.go** — warning при overlap (не блокирует)
2. **prompt.go:79, plan.go:1283** — передаются в промпт `GenerateEpicTasksPrompt` как информация для Claude
3. **dag.go** — **не используются** при TopoSort

То есть `shared_files` — чисто информационное поле. DAG строится только по `depends_on`.

### Вариант A: Автоматическое добавление implicit dependency (РЕКОМЕНДУЕТСЯ)

**Суть:** При обнаружении `shared_files` overlap внутри одной волны — автоматически
добавить зависимость между конфликтующими эпиками, чтобы они оказались в разных волнах.

**Реализация:**
- Новая функция `InjectSharedFileDeps(plan *EpicPlan, dag *DAG)` в `plan/dag.go`
- Алгоритм:
  1. Построить `fileToEpics: map[string][]string` (файл -> эпики, которые его трогают)
  2. Для каждого файла с len(epics) > 1: проверить, есть ли уже dependency между ними
  3. Если нет — добавить зависимость от первого (по порядку в плане) ко второму
  4. Пересчитать DAG
- Вызывать после `ParseEpicPlan` и перед `TopoSort` в `runInterleaved`

```
// Псевдокод:
func InjectSharedFileDeps(epics []EpicEntry, dag *DAG) {
    fileToEpics := map[string][]string{}
    for _, e := range epics {
        for _, f := range e.SharedFiles {
            fileToEpics[f] = append(fileToEpics[f], e.ID)
        }
    }
    for _, ids := range fileToEpics {
        if len(ids) < 2 { continue }
        // Chain: ids[0] → ids[1] → ids[2] → ...
        for i := 1; i < len(ids); i++ {
            if !hasDep(dag, ids[i], ids[i-1]) {
                dag.DependsOn[ids[i]] = append(dag.DependsOn[ids[i]], ids[i-1])
            }
        }
    }
}
```

| Плюсы | Минусы |
|-------|--------|
| Полная защита от merge conflicts | Может создать неожиданные цепочки зависимостей |
| Прозрачно: можно вывести "implicit dep added" | Увеличивает число волн (меньше параллелизма) |
| Чистая функция, легко тестировать | Порядок в цепочке (кто первый) может быть неоптимальным |
| Совместимо с текущим TopoSort без изменений | Может создать цикл, если A→B уже есть, а файл добавит B→A |

**Защита от циклов:** Перед добавлением зависимости проверить, не создаст ли она цикл
(быстрая проверка: DFS reachability от target к source). Если создаст — skip + warning.

**Сложность:** M. Новая функция + тесты + вызов в `runInterleaved`.

### Вариант B: Повысить shared_files_overlap до Fatal

**Суть:** Сделать `shared_files_overlap` ошибкой `Fatal: true` в validation.
Это заблокирует plan до тех пор, пока пользователь (или Claude при patch) не исправит
план — добавит зависимость или вынесет shared file в отдельный эпик.

**Реализация:**
- Одна строка: `Fatal: false` → `Fatal: true` в `validate.go:170`
- Обновить prompt `patch-epic-plan.md` чтобы Claude знал, как исправлять этот тип ошибки

| Плюсы | Минусы |
|-------|--------|
| Минимальная реализация: 1 строка | Перекладывает работу на Claude/пользователя |
| Заставляет план быть корректным до запуска | Claude может исправить некорректно |
| Не меняет DAG runtime | Блокирует запуск до ручного исправления |

**Сложность:** XS.

### Вариант C: Runtime sequencing внутри волны

**Суть:** Не менять DAG, но при выполнении волны с shared files — выполнять
конфликтующие эпики последовательно, а не параллельно.

**Реализация:**
- В `GenerateWave` перед вызовом `RunPool` — проанализировать shared_files
- Разбить волну на подгруппы: независимые эпики — параллельно, конфликтующие — последовательно
- Или: запускать RunPool с `maxConcurrency=1` для конфликтующих пар

| Плюсы | Минусы |
|-------|--------|
| Не меняет DAG | Усложняет GenerateWave |
| Сохраняет параллелизм для неконфликтующих эпиков | Не решает проблему для runner-фазы (execute) |
| — | Генерация последовательна, но execute всё равно работает с merged content |

**Проблема:** Этот вариант решает проблему **генерации** задач, но НЕ решает проблему
**выполнения** — runner получает merged content всех эпиков волны и выполняет их как
единый sprint-tasks.md. Если два эпика модифицируют один файл — конфликт произойдёт
на уровне runner, а не генерации.

**Сложность:** L (и не решает корневую проблему).

### Рекомендация

**Вариант A (implicit dependency injection)** — основной выбор. Причины:

1. **Решает корневую проблему.** Конфликтующие эпики попадают в разные волны,
   и runner выполняет их последовательно. Никаких merge conflicts.

2. **Автоматичность.** Пользователь заполняет `shared_files` (Claude делает это
   при генерации epic-plan), а Ralph автоматически выводит правильный порядок.

3. **Совместимость с Вариантом B.** Можно ТАКЖЕ сделать `Fatal: true` как
   second line of defense: если implicit deps создают цикл (невозможно разрешить
   автоматически), validation блокирует запуск.

**Рекомендуемая комбинация: A + B (fallback):**
- Шаг 1: `InjectSharedFileDeps` добавляет implicit зависимости
- Шаг 2: `ValidateEpicPlan` проверяет, что overlap устранён (теперь `Fatal: true`)
- Шаг 3: Если InjectSharedFileDeps создал цикл — TopoSort поймает через `ErrCycleDetected`
- Пользователь увидит: "cycle created by shared_files conflict — restructure plan"

---

## Матрица приоритетов

| Проблема | Вариант | Сложность | Безопасность | Рекомендация |
|----------|---------|-----------|-------------|--------------|
| 1: Skip dependency | A: каскадный skip | S | Высокая | **Основной** |
| 1: Skip dependency | B: warning + force | S | Низкая | Опциональный флаг |
| 1: Skip dependency | C: интерактив | M | Средняя | Избыточно для CLI |
| 5: shared_files | A: implicit deps | M | Высокая | **Основной** |
| 5: shared_files | B: Fatal validation | XS | Средняя | **Дополнение к A** |
| 5: shared_files | C: runtime sequence | L | Низкая | Не решает runner |

## План реализации

1. **Проблема 1, Вариант A** — каскадный skip (~20 строк в `cmd/ralph/plan.go`)
   - Добавить `skipSet map[string]bool` в `runInterleaved`
   - Перед генерацией волны: фильтровать эпики с missing deps
   - Новый статус `"skipped-cascade"` в `WaveResults`
   - Тесты: 3 кейса (прямая зависимость, транзитивная, частичная волна)

2. **Проблема 5, Вариант A+B** — implicit deps + Fatal validation
   - Новая функция `InjectSharedFileDeps` в `plan/dag.go` (~30 строк)
   - Изменить `Fatal: false` → `Fatal: true` в `validate.go:170`
   - Вызвать `InjectSharedFileDeps` в `runInterleaved` между ParseEpicPlan и TopoSort
   - Тесты: overlap resolved, cycle detection, no-op when no overlap
