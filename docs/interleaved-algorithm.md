# Алгоритм работы Ralph в режиме `plan --interleaved`

## Содержание

1. [Обзор](#обзор)
2. [Фаза 1: Epic Plan](#фаза-1-epic-plan)
3. [Фаза 2: Wave Loop](#фаза-2-wave-loop)
4. [Внутренняя механика Execute](#внутренняя-механика-execute)
5. [Сценарии](#сценарии)
6. [Диаграммы](#диаграммы)
7. [Структура файлов на диске](#структура-файлов-на-диске)

---

## Обзор

### Что такое interleaved режим

Interleaved -- это режим работы Ralph, в котором **планирование и исполнение чередуются**.
Вместо того чтобы сначала сгенерировать полный план всех задач, а потом запускать
их на исполнение, Ralph:

1. Генерирует **epic-plan** (высокоуровневый план из эпиков с зависимостями).
2. Разбивает эпики на **волны** (waves) по топологической сортировке зависимостей.
3. Для каждой волны: генерирует детальные задачи, **исполняет** их через `ralph run`,
   затем переходит к следующей волне.

### Зачем нужен

- **Контекстная осведомленность**: задачи волны N+1 видят код, написанный в волне N.
- **Параллелизм**: эпики внутри одной волны не зависят друг от друга и генерируются параллельно (до 3 сессий).
- **Crash recovery**: состояние сохраняется после каждой волны, перезапуск продолжит с места остановки.
- **Knowledge bridge**: знания (LEARNINGS.md, ralph knowledge) обновляются между волнами.

### Ключевые принципы

| Принцип | Реализация |
|---------|-----------|
| Frozen epic-plan | Epic-plan генерируется один раз (Фаза 1) и не меняется во время исполнения |
| Wave-level atomicity | Состояние сохраняется после каждой волны, не после каждого эпика |
| Dependency-driven ordering | TopoSort гарантирует, что зависимости выполнены до зависимых эпиков |
| Graceful degradation | Code context, knowledge bridge -- best-effort; ошибки не останавливают pipeline |
| MaxWaves limit | Можно ограничить число волн за один запуск (--max-waves N), продолжить позже |

### CLI-флаги

```
ralph plan --interleaved [--no-review] [--no-interactive] [--max-waves N]
           [--input file:role ...] [--stack go] [--project /path]
```

- `--interleaved` -- включает interleaved режим
- `--no-interactive` -- отключает интерактивные подсказки (auto-skip при ошибке волны)
- `--max-waves N` -- останавливается после N волн (0 = все волны)
- `--no-review` -- пропускает AI-ревью при генерации epic-plan
- `--input file:role` -- явные входные файлы с ролями

---

## Фаза 1: Epic Plan

### Цель

Сгенерировать `epic-plan.md` -- YAML-документ с описанием эпиков, их зависимостей
и shared files. Этот документ "замораживается" и используется как основа для всех
последующих волн.

### Алгоритм

1. **Подготовка входных файлов**: файлы (PRD, architecture, UX design и т.д.)
   читаются и stage-ируются во временную директорию.

2. **Генерация промпта**: `GenerateEpicPlanPrompt` формирует промпт из входных
   документов и стека технологий.

3. **Запуск Claude-сессии**: промпт отправляется Claude через `runPhase`, которая:
   - Запускает генерацию (`runGenerate`).
   - Валидирует результат через `ValidateEpicPlan`.
   - При ошибках валидации -- запускает patch-цикл (regeneration с feedback).
   - Опционально запускает ревью (`runEpicPlanReview`).
   - При проблемах от ревью -- повторяет с patch до `MaxRetries`.

4. **Запись файла**: результат записывается атомарно в `{ProjectRoot}/epic-plan.md`.

### Формат epic-plan.md

```yaml
epics:
  - id: auth
    title: "Authentication module"
    depends_on: []
    shared_files: ["config/config.go"]
  - id: api
    title: "REST API layer"
    depends_on: [auth]
    shared_files: ["router/router.go"]
  - id: frontend
    title: "Frontend SPA"
    depends_on: [api]
    shared_files: []
  - id: monitoring
    title: "Observability stack"
    depends_on: [auth]
    shared_files: ["config/config.go"]
```

После YAML-блока идут markdown-секции с детальными описаниями каждого эпика:

```markdown
## auth: Authentication module

Детальное описание эпика, acceptance criteria, архитектурные решения...

## api: REST API layer

...
```

### Валидация

`ParseEpicPlan` выполняет следующие проверки:
- Каждый ID эпика соответствует паттерну `^[a-z0-9-]+$`.
- Нет дублированных ID.
- YAML парсится корректно (с защитой от yaml.v3 #395 через map probe).

---

## Фаза 2: Wave Loop

### Общий алгоритм

После генерации epic-plan, Ralph:

1. Читает и парсит `epic-plan.md`.
2. Строит DAG зависимостей из `depends_on`.
3. Запускает `TopoSort` -- получает список волн.
4. Для каждой волны:
   - Сохраняет состояние (in-progress).
   - Генерирует задачи для всех эпиков волны параллельно.
   - Записывает файлы `epic-N-{id}.md`.
   - Запускает `runner.Run` (execute loop) для задач волны.
   - При ошибке: R/S/A меню (интерактивный режим) или auto-skip.
   - Обновляет `completedEpics`, `waveResults`.
   - Создает git-тег `ralph-{runID}-wave-{N}-complete`.
   - Извлекает code context для следующей волны.
   - Обновляет knowledge summary.
   - Проверяет MaxWaves лимит.
5. Удаляет state-файл при полном завершении.

### TopoSort: как строятся волны

Используется **алгоритм Кана** (Kahn's BFS) с группировкой по волнам.

**Принцип**: узлы с нулевой входящей степенью (in-degree = 0) формируют текущую волну.
После "обработки" волны, входящая степень зависимых узлов уменьшается. Новые узлы
с нулевой входящей степенью попадают в следующую волну.

**Внутри волны** узлы сортируются лексикографически для детерминизма.

**Пример**:

```
Эпики: auth, api, frontend, monitoring, db, analytics, docs
Зависимости:
  api -> auth
  frontend -> api
  monitoring -> auth
  analytics -> api, db
  docs -> frontend, analytics
```

Результат TopoSort:

| Волна | Эпики |
|-------|-------|
| 1 | auth, db |
| 2 | api, monitoring |
| 3 | analytics, frontend |
| 4 | docs |

- Волна 1: `auth` и `db` не имеют зависимостей -- обрабатываются первыми.
- Волна 2: `api` зависит от `auth`, `monitoring` зависит от `auth` -- обе зависимости в волне 1.
- Волна 3: `frontend` зависит от `api` (волна 2), `analytics` зависит от `api` (волна 2) и `db` (волна 1).
- Волна 4: `docs` зависит от `frontend` и `analytics` (обе в волне 3).

Если в графе есть **цикл**, `TopoSort` возвращает `ErrCycleDetected`.
Если зависимость указывает на **несуществующий ID**, возвращается `ErrUnknownDependency`.

### GenerateWave: генерация задач

Для каждого эпика в волне:

1. **Сбор dependency context**: для каждого `depends_on` берется контент
   из `completedEpics[depID]` -- задачи уже выполненных эпиков-зависимостей.

2. **Code context**: если предыдущая волна исполнялась, добавляется контекст
   из `extractCodeContext` (git diff последнего коммита, экспортированные символы Go-файлов).

3. **Knowledge summary**: LEARNINGS.md и ralph knowledge, если включен knowledge bridge.

4. **Генерация промпта**: `GenerateEpicTasksPrompt` формирует промпт с:
   - Заголовком и телом эпика из epic-plan.
   - Контекстом зависимостей.
   - Shared files.
   - Стеком технологий.
   - Knowledge summary.

5. **Параллельное исполнение**: все эпики волны запускаются через `RunPool`
   с ограничением `MaxConcurrency = 3` параллельных Claude-сессий.

6. **Результат**: `map[string]string` -- epicID к сгенерированному контенту задач.

### Execute задач через runner.Run

После генерации задач для волны:

1. Задачи всех эпиков волны **объединяются** (`mergeWaveContent`) в один файл
   `sprint-tasks.md` через разделитель `\n\n---\n\n`, отсортированные по epicID.

2. `sprint-tasks.md` записывается в `{ProjectRoot}`.

3. Запускается `runner.Run(ctx, cfg)` -- стандартный execute loop Ralph.

### Обработка ошибок волны

При ошибке `RunnerFn` (execute loop вернул ошибку):

**Интерактивный режим** (`--no-interactive` не установлен):
- Показывается меню: `[R]etry / [S]kip / [A]bort?`
- **Retry**: повторяет волну с нуля (`goto runnerRetry`).
- **Skip**: помечает все эпики волны как "skipped", переходит к следующей волне.
- **Abort**: возвращает ошибку с `context.Canceled` (exit code 3).

**Non-interactive режим** (`--no-interactive`):
- Автоматический skip: помечает все эпики волны как "skipped".

### State persistence и crash recovery

**State-файл**: `.ralph-interleaved-state.json` в output directory.

**Формат**:

```json
{
  "version": 1,
  "wave": 3,
  "completed": ["auth", "api", "db", "monitoring"],
  "status": "in-progress",
  "wave_results": {
    "auth": "done",
    "api": "done",
    "db": "done",
    "monitoring": "done",
    "frontend": "skipped"
  },
  "run_id": "a1b2c3d4-..."
}
```

**Запись**: происходит дважды за волну:
- **До** начала волны (wave = N, status = "in-progress").
- **После** завершения волны (с обновленными completed и wave_results).

**Атомарность записи**: `SaveState` использует `json.MarshalIndent` + `writeAtomic`
(запись во временный файл, затем rename).

**Восстановление при перезапуске**:

1. `LoadState` читает state-файл.
2. Если `status == "in-progress"` -- это незавершенный запуск.
3. `resumeWave` = номер волны из state.
4. `runID` восстанавливается из state (не генерируется новый).
5. `completedEpics` заполняется из `state.Completed`.
6. Для волн <= resumeWave:
   - Если **все** эпики волны имеют результат "done" (`waveFullyDone`) -- волна пропускается.
   - Если **хотя бы один** эпик "skipped" или отсутствует -- волна **перезапускается**.
7. Фаза 1 (генерация epic-plan) **пропускается** при восстановлении.

**Удаление state-файла**: происходит только при полном успешном завершении всех волн.

### Git-теги

После каждой успешной волны создается тег:
```
ralph-{runID}-wave-{N}-complete
```

Ошибка создания тега -- не фатальна (warning в лог).

### MaxWaves лимит

Если `--max-waves N` установлен (N > 0):
- После выполнения N волн loop останавливается.
- State-файл **сохраняется** (не удаляется).
- При следующем запуске `ralph plan --interleaved` -- продолжит с волны N+1.
- Это позволяет разбивать длительные запуски на части.

---

## Внутренняя механика Execute

Когда `runInterleaved` вызывает `RunnerFn`, под капотом запускается `runner.Run` --
полноценный execute loop Ralph. Его алгоритм:

### Структура цикла

Два вложенных цикла:

1. **Внешний (task loop)**: итерирует по задачам из `sprint-tasks.md`.
   - Ограничен `MaxIterations`.
   - На каждой итерации: читает файл, парсит задачи, берет первую open.

2. **Средний (review cycle loop)**: цикл execute -> review.
   - Ограничен `MaxReviewIterations`.
   - Чистый review -> выход (задача готова).
   - Findings -> еще один цикл execute + review.

3. **Внутренний (execute retry loop)**: повторы execute-сессии.
   - Ограничен `MaxIterations`.
   - Retry при: non-zero exit code, отсутствии коммита (HEAD не изменился).
   - Экспоненциальный backoff: 1s, 2s, 4s...

### Execute-сессия

1. Читает `review-findings.md` (если есть -- findings от предыдущего ревью).
2. Собирает промпт из `execute.md` шаблона с подстановками:
   - `__TASK_CONTENT__` -- текст текущей задачи.
   - `__FINDINGS_CONTENT__` -- findings от ревью.
   - `__LEARNINGS_CONTENT__` -- знания из LEARNINGS.md.
   - `__RALPH_KNOWLEDGE__` -- distilled knowledge.
   - `__TASK_HASH__` -- хеш задачи для commit marker.
3. Запускает Claude-сессию (`session.Execute`).
4. Проверяет: изменился ли HEAD? (коммит детекция).
   - Да: переходит к review.
   - Нет: retry (с resume-extraction для извлечения insights из прерванной сессии).

### Review-сессия

1. Запускает 5 sub-agent ревьюеров (quality, implementation, simplification, design-principles, test-coverage).
2. Каждый sub-agent анализирует diff.
3. Верификация: каждый finding проверяется -- CONFIRMED или FALSE POSITIVE.
4. Severity: CRITICAL / HIGH / MEDIUM / LOW.
5. Результат:
   - **Clean** (нет findings) -> задача принята, переход к следующей.
   - **Findings** -> записываются в `review-findings.md`, новый execute-цикл.
   - **Failed** (нет вывода) -> retry review (до 3 раз), без нового execute.

### Progressive Review (Story 9.3)

С каждым review-циклом параметры ужесточаются:
- `MinSeverity` повышается (начинается с LOW, к последним циклам -- CRITICAL only).
- `MaxFindings` уменьшается.
- `HighEffort` включается на поздних циклах.
- `IncrementalDiff` -- на поздних циклах ревью только последний коммит.

### Stuck Detection (Story 7.5)

- Считает `consecutiveNoCommit` -- сколько подряд попыток execute не привели к коммиту.
- При `consecutiveNoCommit >= StuckThreshold`: инжектирует feedback в задачу
  ("No commit in last N attempts. Consider a different approach.").
- Не терминирует loop -- только предупреждение.

### Budget Checks

- **Global budget**: общий лимит стоимости запуска.
- **Per-task budget**: лимит стоимости на одну задачу.
- При превышении: emergency gate (skip/retry/quit) или auto-skip.

---

## Сценарии

### Сценарий 1: Happy Path (все волны успешно)

```
1. ralph plan --interleaved --input prd.md:prd --input architecture.md:architecture

2. Фаза 1: генерирует epic-plan.md (4 эпика: auth, db, api, frontend)
   TopoSort: [auth, db] -> [api] -> [frontend]

3. Волна 1: auth + db
   - GenerateWave: 2 параллельных Claude-сессии
   - Записывает epic-1-auth.md, epic-2-db.md
   - runner.Run: исполняет все задачи auth и db
   - Все задачи прошли execute + review clean
   - Git tag: ralph-{runID}-wave-1-complete
   - Code context обновлен

4. Волна 2: api
   - GenerateWave: 1 Claude-сессия, с dependency context от auth
   - Записывает epic-3-api.md
   - runner.Run: исполняет задачи api
   - Git tag: ralph-{runID}-wave-2-complete

5. Волна 3: frontend
   - GenerateWave: 1 Claude-сессия, с dependency context от api
   - Записывает epic-4-frontend.md
   - runner.Run: исполняет задачи frontend
   - Git tag: ralph-{runID}-wave-3-complete

6. State-файл удален
7. Вывод: "Все 3 волн завершены"
```

### Сценарий 2: Crash Recovery

```
1. Запуск: ralph plan --interleaved
   Волна 1: auth, db -- успешно
   Волна 2: api -- начинает исполнение...
   **** Ralph убит (kill, Ctrl+C, потеря питания) ****

2. State на диске (.ralph-interleaved-state.json):
   {
     "version": 1,
     "wave": 2,
     "completed": ["auth", "db"],
     "status": "in-progress",
     "wave_results": {"auth": "done", "db": "done"},
     "run_id": "abc123"
   }

3. Перезапуск: ralph plan --interleaved
   - LoadState: status = "in-progress", resumeWave = 2, runID = "abc123"
   - Фаза 1: ПРОПУЩЕНА (epic-plan.md уже на диске)
   - Волна 1: waveFullyDone(["auth","db"], results) = true -> ПРОПУЩЕНА
   - Волна 2: waveFullyDone(["api"], results) = false (api не в results) -> ПЕРЕЗАПУСК
   - api генерируется заново и исполняется
   - Продолжение с волны 3...
```

### Сценарий 3: Wave Failure с Retry (интерактивный)

```
1. Волна 2: api -- runner.Run вернул ошибку
   "[wave 2] Ошибка: runner: execute attempts exhausted..."
   "[R]etry / [S]kip / [A]bort?"

2. Пользователь нажимает "R" (Retry)
   - goto runnerRetry: runner.Run запускается заново для той же волны
   - sprint-tasks.md все еще содержит задачи api
   - Execute loop начинается с начала

3. Retry успешен -> продолжение к волне 3
```

### Сценарий 4: Wave Failure с Skip

```
1. Волна 2: api -- runner.Run вернул ошибку
   "[wave 2] Ошибка: runner: execute attempts exhausted..."
   "[R]etry / [S]kip / [A]bort?"

2. Пользователь нажимает "S" (Skip)
   - Все эпики волны помечены: waveResults["api"] = "skipped"
   - skippedWaves++
   - Переход к волне 3

3. Волна 3: frontend зависит от api (пропущен)
   - Тем не менее GenerateWave запустится
   - completedEpics НЕ содержит api -> dependency context будет пустым
   - Задачи frontend будут сгенерированы без контекста api

4. Финиш: "2/3 волн завершены, 1 пропущены"
   - Exit code: exitPartial (не 0)
```

### Сценарий 5: Wave Failure с Abort

```
1. Волна 2: api -- runner.Run вернул ошибку
   "[R]etry / [S]kip / [A]bort?"

2. Пользователь нажимает "A" (Abort)
   - return fmt.Errorf("ralph: interleaved: user aborted at wave 2: %w", context.Canceled)
   - Exit code 3

3. State-файл СОХРАНЕН на диске (не удален)
   - Следующий запуск восстановит с волны 2
```

### Сценарий 6: Non-Interactive Auto-Skip

```
1. ralph plan --interleaved --no-interactive
   Волна 2: api -- runner.Run вернул ошибку

2. Автоматический skip (без интерактивного промпта):
   - "[wave 2] skipped: runner: execute attempts exhausted..."
   - waveResults["api"] = "skipped"
   - Переход к волне 3
```

### Сценарий 7: MaxWaves Limit

```
1. ralph plan --interleaved --max-waves 2
   7 эпиков, 4 волны после TopoSort

2. Волна 1: auth, db -- успешно (wavesExecuted = 1)
   Волна 2: api, monitoring -- успешно (wavesExecuted = 2)
   "[interleaved] Лимит волн достигнут (2/4). Запустите снова для следующих волн."
   - State-файл СОХРАНЕН (не удален)
   - Exit code 0

3. ralph plan --interleaved --max-waves 2 (второй запуск)
   - LoadState: wave = 2, completed = [auth, db, api, monitoring]
   - Волны 1, 2: пропущены (все done)
   - Волна 3: frontend, analytics (wavesExecuted = 1, 2)
   - State сохранен

4. ralph plan --interleaved (третий запуск)
   - Волны 1-3: пропущены
   - Волна 4: docs
   - State-файл удален
```

### Сценарий 8: Stuck Detection внутри волны

```
1. Волна 2: api, execute loop
   Задача: "Implement REST endpoints"
   - Execute attempt 1: сессия завершилась, HEAD не изменился
   - consecutiveNoCommit = 1
   - Execute attempt 2: HEAD не изменился
   - consecutiveNoCommit = 2
   - Execute attempt 3: consecutiveNoCommit = 3 >= StuckThreshold
     -> InjectFeedback: "No commit in last 3 attempts. Consider a different approach."
   - Execute attempt 4: HEAD изменился! Коммит детектирован.
   - consecutiveNoCommit = 0 (сброс)
   -> Review session...
```

---

## Диаграммы

### Общая блок-схема Interleaved Pipeline

```mermaid
flowchart TD
    START([ralph plan --interleaved]) --> CHECK_STATE{State-файл<br/>существует?}

    CHECK_STATE -->|Нет| PHASE1[Фаза 1: Генерация<br/>epic-plan.md]
    CHECK_STATE -->|Да, in-progress| RECOVERY[Crash Recovery:<br/>resumeWave, runID]
    RECOVERY --> PARSE

    PHASE1 --> PARSE[Парсинг epic-plan.md<br/>+ TopoSort DAG]
    PARSE --> WAVE_LOOP

    subgraph WAVE_LOOP ["Цикл по волнам"]
        direction TB
        NEXT_WAVE{Есть еще<br/>волны?} -->|Да| CHECK_SKIP{Волна уже<br/>завершена?<br/>recovery}
        CHECK_SKIP -->|Да, done| NEXT_WAVE
        CHECK_SKIP -->|Нет / skipped| SAVE_BEFORE[Сохранить state<br/>in-progress]
        SAVE_BEFORE --> GEN_WAVE[GenerateWave:<br/>параллельная генерация<br/>задач эпиков]
        GEN_WAVE --> WRITE_FILES[Записать<br/>epic-N-id.md файлы]
        WRITE_FILES --> EXECUTE[runner.Run:<br/>Execute Loop]
        EXECUTE --> EXEC_OK{Успех?}
        EXEC_OK -->|Да| TAG[Git tag:<br/>ralph-runID-wave-N-complete]
        TAG --> UPDATE[Обновить:<br/>completedEpics,<br/>codeContext,<br/>knowledge]
        UPDATE --> SAVE_AFTER[Сохранить state]
        SAVE_AFTER --> MAX_CHECK{MaxWaves<br/>достигнут?}
        MAX_CHECK -->|Нет| NEXT_WAVE
        MAX_CHECK -->|Да| PAUSE([Пауза: state сохранен])
        EXEC_OK -->|Нет| FAILURE{Интерактивный<br/>режим?}
        FAILURE -->|Да| RSA{R / S / A?}
        FAILURE -->|Нет| AUTO_SKIP[Auto-skip]
        RSA -->|Retry| EXECUTE
        RSA -->|Skip| MARK_SKIP[waveResults = skipped]
        RSA -->|Abort| ABORT([Exit code 3])
        AUTO_SKIP --> MARK_SKIP
        MARK_SKIP --> SAVE_AFTER
    end

    NEXT_WAVE -->|Нет| CLEANUP{Были<br/>skipped?}
    CLEANUP -->|Нет| SUCCESS([Удалить state,<br/>exit 0])
    CLEANUP -->|Да| PARTIAL([Удалить state,<br/>exit partial])
```

### Flowchart одной волны

```mermaid
flowchart TD
    WAVE_START([Начало волны N]) --> SAVE_STATE_PRE[SaveState:<br/>wave=N, in-progress]
    SAVE_STATE_PRE --> BUILD_CTX[Собрать контекст:<br/>- completedEpics<br/>- codeContext<br/>- knowledgeSummary]
    BUILD_CTX --> GEN_PROMPTS[Для каждого эпика волны:<br/>GenerateEpicTasksPrompt]
    GEN_PROMPTS --> RUN_POOL[RunPool:<br/>до 3 параллельных<br/>Claude-сессий]
    RUN_POOL --> GEN_OK{Все эпики<br/>сгенерированы?}
    GEN_OK -->|Нет| GEN_FAIL([Ошибка генерации:<br/>return error])
    GEN_OK -->|Да| WRITE[Записать файлы:<br/>epic-N-id.md]
    WRITE --> MERGE[mergeWaveContent:<br/>объединить задачи<br/>в sprint-tasks.md]
    MERGE --> RUNNER[runner.Run:<br/>Execute Loop]
    RUNNER --> RUN_OK{Все задачи<br/>выполнены?}
    RUN_OK -->|Да| MARK_DONE[waveResults: done<br/>completedEpics += epics]
    MARK_DONE --> GIT_TAG[git tag<br/>ralph-runID-wave-N-complete]
    GIT_TAG --> CODE_CTX[extractCodeContext:<br/>git diff, exported symbols]
    CODE_CTX --> KNOWLEDGE[buildKnowledgeSummary:<br/>обновить knowledge]
    KNOWLEDGE --> SAVE_STATE_POST[SaveState:<br/>wave=N, обновленные results]
    SAVE_STATE_POST --> WAVE_END([Конец волны N])
    RUN_OK -->|Нет| HANDLE_FAIL[Обработка ошибки:<br/>R/S/A или auto-skip]
    HANDLE_FAIL --> WAVE_END
```

### Execute Loop внутри runner.Run

```mermaid
flowchart TD
    RUN_START([runner.Run]) --> INIT[Инициализация:<br/>RecoverDistillation,<br/>ReconcileOnStartup,<br/>ClearFindings]
    INIT --> SCAN[ScanTasks:<br/>sprint-tasks.md]
    SCAN --> HAS_OPEN{Есть open<br/>задачи?}
    HAS_OPEN -->|Нет| DONE([return nil])
    HAS_OPEN -->|Да| PREFLIGHT[PreFlightCheck:<br/>коммит уже есть?]
    PREFLIGHT -->|Skip| DONE
    PREFLIGHT -->|Continue| BUILD_PROMPT[Собрать execute prompt:<br/>task + findings +<br/>learnings + knowledge]

    subgraph EXECUTE_RETRY ["Execute Retry Loop"]
        BUILD_PROMPT --> SESSION[session.Execute:<br/>Claude-сессия]
        SESSION --> CHECK_ERR{Exit code?}
        CHECK_ERR -->|Non-zero| RETRY_CHECK{Попытки<br/>исчерпаны?}
        CHECK_ERR -->|0| HEAD_CHECK{HEAD<br/>изменился?}
        HEAD_CHECK -->|Нет| RETRY_CHECK
        HEAD_CHECK -->|Да| COMMIT_OK([Коммит детектирован])
        RETRY_CHECK -->|Нет| BACKOFF[Backoff + Resume Extract]
        BACKOFF --> SESSION
        RETRY_CHECK -->|Да| EMERGENCY{Gates<br/>enabled?}
        EMERGENCY -->|Да| GATE[Emergency Gate:<br/>Quit/Skip/Retry]
        EMERGENCY -->|Нет| FAIL([Error: exhausted])
    end

    COMMIT_OK --> REVIEW[Review Session:<br/>5 sub-agents]
    REVIEW --> REVIEW_OK{Clean?}
    REVIEW_OK -->|Да| TASK_DONE[Задача принята:<br/>completedTasks++]
    TASK_DONE --> GATE_CHECK{Gate trigger?<br/>GATE tag /<br/>checkpoint}
    GATE_CHECK -->|Нет| DISTILL{Distill<br/>trigger?}
    GATE_CHECK -->|Да| GATE_PROMPT[Gate Prompt:<br/>Approve/Retry/Quit]
    DISTILL --> SCAN
    REVIEW_OK -->|Findings| FILTER[Progressive Filter:<br/>severity + budget]
    FILTER --> BUILD_PROMPT
    REVIEW_OK -->|Failed| REVIEW_RETRY[Retry review<br/>до 3 раз]
    REVIEW_RETRY --> REVIEW
```

### Sequence Diagram: Crash Recovery

```mermaid
sequenceDiagram
    participant User
    participant Ralph as ralph plan --interleaved
    participant FS as Файловая система
    participant Claude

    Note over Ralph: Первый запуск
    Ralph->>Claude: Фаза 1: генерация epic-plan
    Claude-->>Ralph: epic-plan.md
    Ralph->>FS: Записать epic-plan.md

    Ralph->>FS: SaveState(wave=1, in-progress)
    Ralph->>Claude: GenerateWave (волна 1)
    Claude-->>Ralph: задачи волны 1
    Ralph->>Claude: runner.Run (execute волна 1)
    Claude-->>Ralph: ok
    Ralph->>FS: SaveState(wave=1, auth=done, db=done)

    Ralph->>FS: SaveState(wave=2, in-progress)
    Ralph->>Claude: GenerateWave (волна 2)
    Claude-->>Ralph: задачи волны 2
    Ralph->>Claude: runner.Run (execute волна 2)

    Note over Ralph: CRASH! (kill -9)

    User->>Ralph: ralph plan --interleaved (перезапуск)
    Ralph->>FS: LoadState()
    FS-->>Ralph: wave=2, completed=[auth,db], wave_results={auth:done, db:done}
    Note over Ralph: resumeWave=2, runID восстановлен

    Note over Ralph: Фаза 1: ПРОПУЩЕНА
    Ralph->>FS: Читать epic-plan.md (уже на диске)
    FS-->>Ralph: epic-plan

    Note over Ralph: Волна 1: waveFullyDone=true, ПРОПУЩЕНА
    Note over Ralph: Волна 2: api не в results -> ПЕРЕЗАПУСК

    Ralph->>FS: SaveState(wave=2, in-progress)
    Ralph->>Claude: GenerateWave (волна 2, заново)
    Claude-->>Ralph: задачи api
    Ralph->>Claude: runner.Run (execute волна 2)
    Claude-->>Ralph: ok
    Ralph->>FS: SaveState(wave=2, api=done)

    Note over Ralph: Продолжение волн 3, 4...
```

### State Machine: состояния волны

```mermaid
stateDiagram-v2
    [*] --> Pending: TopoSort определил волну

    Pending --> Skipped_Recovery: Resume: все done
    Pending --> InProgress: Начало генерации

    InProgress --> Generating: GenerateWave запущен
    Generating --> Executing: Файлы записаны,<br/>runner.Run запущен
    Generating --> Failed: Ошибка генерации

    Executing --> Done: runner.Run ok
    Executing --> Failed: runner.Run error
    Executing --> Crashed: Процесс убит

    Failed --> Executing: Retry (R)
    Failed --> Skipped: Skip (S)
    Failed --> Aborted: Abort (A)
    Failed --> Skipped: Auto-skip<br/>(no-interactive)

    Done --> [*]: Git tag создан,<br/>state обновлен
    Skipped --> [*]: waveResults=skipped,<br/>переход к след. волне
    Aborted --> [*]: Exit code 3

    Crashed --> InProgress: Crash recovery<br/>(перезапуск Ralph)
    Skipped_Recovery --> [*]: Волна пропущена<br/>(уже завершена)

    note right of Done
        completedEpics обновлен,
        codeContext извлечен,
        knowledge обновлен
    end note

    note right of Crashed
        State-файл на диске,
        wave=N, in-progress
    end note
```

### DAG-пример: 7 эпиков, 4 волны

```mermaid
graph TD
    subgraph "Волна 1"
        auth["auth<br/>(Authentication)"]
        db["db<br/>(Database layer)"]
    end

    subgraph "Волна 2"
        api["api<br/>(REST API)"]
        monitoring["monitoring<br/>(Observability)"]
    end

    subgraph "Волна 3"
        frontend["frontend<br/>(SPA Frontend)"]
        analytics["analytics<br/>(Analytics)"]
    end

    subgraph "Волна 4"
        docs["docs<br/>(Documentation)"]
    end

    auth --> api
    auth --> monitoring
    api --> frontend
    api --> analytics
    db --> analytics
    frontend --> docs
    analytics --> docs

    style auth fill:#4CAF50,color:#fff
    style db fill:#4CAF50,color:#fff
    style api fill:#2196F3,color:#fff
    style monitoring fill:#2196F3,color:#fff
    style frontend fill:#FF9800,color:#fff
    style analytics fill:#FF9800,color:#fff
    style docs fill:#9C27B0,color:#fff
```

Стрелки показывают направление зависимости: `auth --> api` означает "api зависит от auth".

Цвета обозначают волны:
- Зеленый (волна 1): без зависимостей, исполняются первыми
- Синий (волна 2): зависят только от волны 1
- Оранжевый (волна 3): зависят от волн 1-2
- Фиолетовый (волна 4): зависят от волн 1-3

---

## Структура файлов на диске

После полного запуска interleaved mode, в `{ProjectRoot}` создаются:

```
{ProjectRoot}/
  epic-plan.md                          # Фаза 1: frozen epic plan (YAML + markdown)
  sprint-tasks.md                       # Последняя записанная версия задач (от последней волны)
  {outputDir}/
    epic-1-auth.md                      # Задачи эпика auth (волна 1)
    epic-2-db.md                        # Задачи эпика db (волна 1)
    epic-3-api.md                       # Задачи эпика api (волна 2)
    epic-4-monitoring.md                # Задачи эпика monitoring (волна 2)
    epic-5-frontend.md                  # Задачи эпика frontend (волна 3)
    epic-6-analytics.md                 # Задачи эпика analytics (волна 3)
    epic-7-docs.md                      # Задачи эпика docs (волна 4)
    .ralph-interleaved-state.json       # State (удаляется при успешном завершении)
```

Нумерация файлов (`epic-N-...`) соответствует глобальному порядку эпиков по волнам:
волна 1 получает номера 1-2, волна 2 -- номера 3-4, и т.д.

Git-теги после завершения:
```
ralph-{runID}-wave-1-complete
ralph-{runID}-wave-2-complete
ralph-{runID}-wave-3-complete
ralph-{runID}-wave-4-complete
```

---

## Ссылки на код

| Компонент | Файл | Функция/тип |
|-----------|------|-------------|
| Точка входа interleaved | `cmd/ralph/plan.go` | `runInterleaved` |
| CLI-флаги | `cmd/ralph/plan.go` | `init()` (planCmd.Flags) |
| Epic plan парсинг | `plan/epic.go` | `ParseEpicPlan`, `ExtractEpicBodies` |
| Топологическая сортировка | `plan/dag.go` | `TopoSort` (Kahn's BFS) |
| Генерация волны | `plan/plan.go` | `GenerateWave`, `WaveOpts` |
| Генерация epic-plan | `plan/plan.go` | `RunEpicPlanOnly` |
| Параллельный пул | `plan/pool.go` | `RunPool`, `MaxConcurrency` |
| State persistence | `plan/state.go` | `EpicState`, `SaveState`, `LoadState` |
| Execute loop | `runner/runner.go` | `Runner.Execute`, `Runner.execute` |
| Runner entry point | `runner/runner.go` | `Run` |
| Execute промпт | `runner/prompts/execute.md` | шаблон с `__TASK_CONTENT__` |
| Review промпт | `runner/prompts/review.md` | шаблон с sub-agents |
| Code context | `cmd/ralph/plan.go` | `extractCodeContext` |
| Knowledge bridge | `cmd/ralph/plan.go` | `buildKnowledgeSummary` |
| Wave failure menu | `cmd/ralph/plan.go` | `promptWaveFailure` |
| Git tagging | `cmd/ralph/plan.go` | `createWaveTag` |
