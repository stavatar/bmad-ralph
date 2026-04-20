# Аудит покрытия 10 сценариев реплана текущей реализацией ralph

## ТАБЛИЦА ПОКРЫТИЯ

| № | Сценарий | Статус | Механизм | Файл | Строки |
|---|----------|--------|----------|------|--------|
| 1 | Несуществующая зависимость (файл/модуль не существует) | ЧАСТИЧНО | Нет явного детектора; может быть поймано в verify_command или через executor ошибки | escalation.go, runner.go | - |
| 2 | Неверная структура файлов (файл по другому пути) | ПОЛНОСТЬЮ | RewriteTask с file tree + diagnostic (runDiagnostic) | escalation.go:243-301, runner.go:~1600 | - |
| 3 | Логический конфликт задач в волне (A изменила файл, B ожидает старую версию) | НЕ ПОКРЫТО | Нет механизма распределения в рамках волны | - | - |
| 4 | Задача слишком большая (не влезает в max_turns) | ПОЛНОСТЬЮ | checkBudget в execute loop | runner.go:~1950 | - |
| 5 | Изменился стек (задача для mongoose, проект на Prisma) | ЧАСТИЧНО | RewriteTask с learnings, но нет явной проверки compatibility | escalation.go:243-301 | - |
| 6 | Противоречие архитектуре (задача нарушает правила проекта) | ЧАСТИЧНО | LEARNINGS.md + review findings, но нет явной проверки rules | runner.go:~1256 | - |
| 7 | Неоднозначный AC (расплывчатые критерии) | ЧАСТИЧНО | RewriteTask + diagnostic "continue" для уточнения | escalation.go:514-567 | - |
| 8 | Задача-призрак (уже реализовано) | ПОЛНОСТЬЮ | PreFlightCheck + taskHashCommitted + BLOCKER detection | preflight.go:46-114, escalation.go:46-53 | ✓ |
| 9 | Неверный порядок зависимостей (B перед A) | НЕ ПОКРЫТО | Нет механизма анализа зависимостей | - | - |
| 10 | Внешняя система недоступна | ПОЛНОСТЬЮ | ENV_BLOCKED + ENV_SETUP + checkEnvRecovery | escalation.go:1006-1067 | ✓ |

## ПОДРОБНЫЙ АНАЛИЗ МЕХАНИЗМОВ ДЕТЕКЦИИ

### Существующие детекторы в runner.go:execute()

1. **SPINNING detection** (Story 7.5 / Story 23.1)
   - Место: runner.go:~1118-1120, ~1630-1670
   - Логика: `reviewCycles >= MaxReviewIterations` → вызов `handleSpinning()`
   - Действие: handleSpinning() → handleRewrite() или handleEpicRegen()
   - **КОНФЛИКТ С ПЛАНОМ**: Текущий handleSpinning уже делает rewrite ИЛИ epic regen
   - План предлагал: "SPINNING → Haiku диагноз"
   - **ВЫВОД**: Plan contradicts current code. handleSpinning already escalates intelligently.

2. **STUCK detection** (Story 7.5)
   - Место: runner.go:~1118-1120, ~1630-1670
   - Логика: `consecutiveNoCommit >= StuckThreshold` → вызов `handleStuck()`
   - Действие: handleStuck() → error injection (1-2 retries) → handleRewrite() → handleEpicRegen()
   - **ПОКРЫВАЕТ**: Сценарии 2, 7 (неверная структура, неоднозначный AC)
   - Шаг 1: inject verify_command errors
   - Шаг 2: на retry 2+ → handleRewrite()
   - Шаг 3: если уже был rewrite → handleEpicRegen()

3. **EXHAUSTED detection** (MaxReviewIterations / MaxIterations)
   - Место: runner.go:~1221-1229, ~1700-1750
   - Логика: `reviewCycles >= MaxReviewIterations` или `executeAttempts >= MaxIterations`
   - Действие: вызов `handleExhausted()` → RunDiagnostic(Haiku) → [continue|rewrite|prerequisite]
   - **ПОКРЫВАЕТ**: Сценарии 2, 4, 7
   - runDiagnostic собирает контекст (файлы, learnings, verify output, dirty files)
   - Haiku выбирает ACTION: continue / rewrite / prerequisite
   - prerequisite → handleEpicRegen

4. **P3 Hallucination detection** (Story 27.2)
   - Место: runner.go:~1961-1987
   - Логика: 
     - `hallucinationHash(findings) == prevFindingsHash` (same findings 2+ cycles)
     - AND `taskHashCommitted()` (commit exists)
     - → hallucCount++; если >= 2 → mark clean (rr.Findings = nil)
   - **ПОКРЫВАЕТ**: Сценарий 8 (задача-призрак / reviewer hallucinating)
   - Используется hallucinationHash() для order-independent fingerprint
   - Игнорирует File/Line, включает Severity/Description/Agent

5. **HYDRA detection** (DESIGN-4)
   - Место: runner.go:~1146, ~237
   - Логика: metrics.RecordFindingsCycle() → проверка findings progression
   - Условие: findings[cycle] >= findings[cycle-1] → hydra = true
   - Действие: selectReviewModel() выбирает standard (не light) для thorough review
   - **НЕ ИЗОЛИРУЕТ ПРОБЛЕМУ**: только меняет модель, не эскалирует

6. **ENV recovery** (Story 22.5+)
   - Место: escalation.go:1006-1067, runner.go:~1490
   - Приоритет:
     - Priority 1: [ENV_BLOCKED: ...] → halt или emergency gate
     - Priority 2: [ENV_SETUP: description | fixCmd] → GenerateEnvFixTask (лимит 2)
     - Priority 3: DetectEnvIssues(JSONL) fallback
   - **ПОКРЫВАЕТ**: Сценарий 10 (внешняя система недоступна)

7. **PreFlightCheck** (Story ?, Preflight)
   - Место: preflight.go:46-114
   - Логика: ищет [task:HASH] в git log → commit exists? → нет findings? → skip execute → review
   - **ПОКРЫВАЕТ**: Сценарий 8 (task-ghost)
   - Проверка: empty commits? dirty working tree? → fail-open

### Существующие эскалационные обработчики

**escalation.go методы:**
- `handleStuck()` (линии 444-474)
  - Step 1: error injection (verify_command output или generic feedback)
  - Step 2: на retry >= 2 → handleRewrite()
  
- `handleRewrite()` 
  - Вызывает RewriteTask() с file tree + learnings + verify output
  - Создает backup в .ralph/task-originals/
  
- `handleEpicRegen()`
  - Вызывает RegenEpic() для regeneration remaining tasks
  
- `handleSpinning()` (линии 572-577)
  - Если !WasRewritten → handleRewrite()
  - Иначе → handleEpicRegen()
  
- `handleExhausted()` (линии 514-567)
  - Вызывает RunDiagnostic(Haiku) с контекстом:
    - TaskText, VerifyOutput, Learnings, FileTree, DirtyFiles
  - Распределение по ACTION:
    - "continue": retry (лимит 1 раз для DiagnosticContinueCount)
    - "rewrite": handleRewrite()
    - "prerequisite": handleEpicRegen()
  
- `checkEnvRecovery()` (линии 1006-1067)
  - Синтаксический парсер для [ENV_BLOCKED] / [ENV_SETUP] / [ENV_BLOCKED]
  - Fallback на DetectEnvIssues(JSONL) для бинарных ошибок
  - EnvFixCount лимит: 2 попытки

### Отсутствующие механизмы

**Сценарий 1: Несуществующая зависимость**
- Статус: НЕ ЯВНО ПОКРЫТО
- Может быть поймано:
  - В verify_command output (если есть ошибка компиляции)
  - В executor session (import error, undefined symbol)
  - Но НЕТ явного парсера для "module not found" vs "logic error"
- Потребуется: явный parsing для import errors в handleStuck step 1

**Сценарий 3: Логический конфликт в волне**
- Статус: ПОЛНОСТЬЮ ОТСУТСТВУЕТ
- Почему: ralph работает с ОДНОЙ задачей за раз
- Волна = набор эпиков/задач в sprint-tasks.md, но нет координации между задачами
- Потребуется: механизм отслеживания "задачи A коммитит file X, задача B читает file X"

**Сценарий 9: Неверный порядок зависимостей**
- Статус: ПОЛНОСТЬЮ ОТСУТСТВУЕТ
- Почему: нет парсера зависимостей в AC или описании задач
- Потребуется: парсинг task description для "depends on task X"

## АНАЛИЗ ПРОТИВОРЕЧИЙ С ПЛАНОМ

### Противоречие 1: SPINNING → Haiku диагноз vs текущий handleSpinning

**План предложил:**
- SPINNING → вызвать Haiku diagnostic для анализа spinning loop

**Текущая реализация:**
- SPINNING (reviewCycles >= MaxReviewIterations) → handleSpinning()
- handleSpinning():
  - если !WasRewritten → handleRewrite() (Haiku rewrite с file tree)
  - иначе → handleEpicRegen() (regenerate epic)
- **ВЫВОД**: Уже делает что-то лучшее! HandleSpinning не просто диагностирует, 
  а ДЕЙСТВУЕТ: либо переписывает задачу (с file tree + learnings), 
  либо регенерирует эпик.

### Противоречие 2: STUCK → эскалация vs текущий handleStuck

**План предложил:**
- STUCK (consecutiveNoCommit >= threshold) → диагностика

**Текущая реализация:**
- handleStuck имеет 3-step escalation:
  - Step 1: error injection (verify output или generic)
  - Step 2: retry
  - Step 3: на retry >= 2 → handleRewrite()
- **ВЫВОД**: handleStuck уже делает эскалацию, не просто диагностирует.
  Это ЛУЧШЕ плана.

### Противоречие 3: EXHAUSTED → Haiku диагноз vs handleExhausted

**План предложил:**
- EXHAUSTED → вызвать Haiku diagnostic

**Текущая реализация:**
- handleExhausted() уже вызывает RunDiagnostic(Haiku) (линии 514-545)
- Собирает контекст:
  - taskText, verifyOutput, learnings, fileTree, dirtyFiles
  - Вызывает diagFn(params) с cfg.RegenModel (Haiku)
  - Парсит ACTION: continue / rewrite / prerequisite
  - Распределяет по обработчикам
- **ВЫВОД**: План уже реализован! ✓

### Противоречие 4: ENV recovery

**План предложил:**
- checkEnvRecovery должен ловить [ENV_SETUP] и [ENV_BLOCKED]

**Текущая реализация:**
- checkEnvRecovery() уже реализован! (линии 1006-1067)
- Priority 1: [ENV_BLOCKED] → halt/gate
- Priority 2: [ENV_SETUP] → GenerateEnvFixTask (лимит 2)
- Priority 3: JSONL detection fallback
- **ВЫВОД**: План уже реализован! ✓

### Противоречие 5: PreFlightCheck и BLOCKER

**План предложил:**
- PreFlightCheck должен ловить task-ghost (уже реализовано)
- BLOCKER detection должен быть там

**Текущая реализация:**
- PreFlightCheck в preflight.go ищет [task:HASH] в git log
- ParseBlocker в escalation.go парсит [BLOCKER: reason]
- Но BLOCKER парсится в execute loop (runner.go ~1490), не в PreFlight
- **ВЫВОД**: PreFlightCheck уже покрывает task-ghost.
  BLOCKER парсится отдельно в session output handling.
  Нет противоречия — просто разделение concerns.

## ВЫВОДЫ И РЕКОМЕНДАЦИИ

### Что УЖЕ покрыто (НЕ надо менять):

1. ✓ Сценарий 2: Неверная структура файлов
   - handleStuck + handleRewrite с file tree + learnings
   - handleExhausted → Haiku с file tree
   
2. ✓ Сценарий 4: Задача слишком большая
   - checkBudget в execute loop
   - maxTurns check
   
3. ✓ Сценарий 8: Задача-призрак
   - PreFlightCheck: ищет [task:HASH] + checks findings
   - P3 hallucination: prevFindingsHash == currentHash → clean
   
4. ✓ Сценарий 10: Внешняя система недоступна
   - checkEnvRecovery: [ENV_BLOCKED] / [ENV_SETUP] parsing
   - GenerateEnvFixTask с лимитом 2 попыток

### Что ТРЕБУЕТ доработки (сценарии с гадом):

5. Сценарий 1: Несуществующая зависимость
   - РЕШЕНИЕ: Добавить парсер import errors в handleStuck step 1
   - Ловить "module not found", "undefined symbol", "cannot find package"
   - Предложить установку зависимостей через env fix

6. Сценарий 3: Логический конфликт в волне
   - РЕШЕНИЕ: Требует уровня выше (wave orchestrator)
   - ralph не видит взаимодействие задач
   - Потребуется: анализ файловых зависимостей между задачами

7. Сценарий 5: Изменился стек
   - РЕШЕНИЕ: Улучшить learnings.md + AC parsing
   - handleRewrite и handleExhausted уже включают learnings
   - Добавить явный парсер "tech stack" в AC

9. Сценарий 6: Противоречие архитектуре
   - РЕШЕНИЕ: handleExhausted already sends fileTree + learnings to Haiku
   - Нужно лучше структурировать LEARNINGS.md для "architecture rules"

7. Сценарий 7: Неоднозначный AC
   - РЕШЕНИЕ: handleExhausted → diagnostic with "continue" option
   - Уже частично реализовано (DiagnosticContinueCount лимит 1)
   - Можно улучшить: позволить executor задать вопрос через [CLARIFY: ...]

9. Сценарий 9: Неверный порядок зависимостей
   - РЕШЕНИЕ: Требует wave-level analyzer
   - Или парсинг "depends on task X" в AC
   - Можно добавить в PreFlightCheck или planGeneration

### РЕКОМЕНДАЦИЯ ОТНОСИТЕЛЬНО ПЛАНА

**Не нужно менять архитектуру escalation handlers!**

Текущая схема:
- handleStuck: 3-step escalation (injection → retry → rewrite → epic regen)
- handleSpinning: умная выборка (rewrite или epic regen)
- handleExhausted: Haiku diagnostic с ACTION routing

Это ЛУЧШЕ, чем предложенный план "просто диагностировать".

**Вместо этого, сосредоточиться на:**
1. Улучшить парсинг ошибок в verify_command output
2. Добавить детекцию import errors → env fix generation
3. Структурировать LEARNINGS.md для AC/architecture rules
4. Добавить явный парсер зависимостей в AC (опционально)
