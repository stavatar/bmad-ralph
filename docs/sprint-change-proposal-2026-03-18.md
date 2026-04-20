# Sprint Change Proposal: No-Skip Policy — Halt вместо Cascade Skip

**Дата:** 2026-03-18
**Автор:** Степан + Team Lead
**Scope:** Moderate — изменение поведения Step 5, обновление 3 stories

---

## 1. Описание проблемы

При реализации Unified Escalation Ladder (Epics 22-25) ступень 5 спроектирована как "cascade skip (temporary)" — при исчерпании ступеней 0-4 задача пропускается, все зависимые эпики каскадно пропускаются.

**Проблема:** Пропуск задачи нарушает фундаментальное правило проекта R-2: "Skip запрещён. Каждая задача нужна для продукта." Даже "временный" пропуск означает что задача не будет выполнена в текущем run, а зависимые эпики потеряют фундамент.

**Обнаружено:** После реализации 17/24 stories (80% pipeline), при ревью всей архитектуры с владельцем.

---

## 2. Анализ влияния

### Затронутые артефакты

| Артефакт | Влияние |
|----------|---------|
| `runner/escalation.go` | `escalationSkip` → `escalationHalt`, новая логика Step 5 |
| `runner/runner.go` | Обработка `escalationHalt`: gate/stop вместо skip+continue |
| `cmd/ralph/plan.go` | Wave loop: halt вместо cascade skip при исчерпании лестницы |
| Tech-spec | Обновить описание Step 5, AC-CASCADE, AC-GATES-ESCALATION |
| Epics file | Обновить Story 25.4 и 25.5 |
| Test design | Обновить test scenarios для Step 5 |

### НЕ затронутые артефакты

- Ступени 0-4 — без изменений
- `plan/cascade.go` (CascadeSkip BFS) — оставляем как утилиту для диагностики
- Stories 22.1-22.7, 23.1-23.3, 24.1-24.2, 24.4, 24.6, 25.1-25.3 — уже реализованы, не меняются
- Config fields — без изменений

---

## 3. Рекомендованный подход: Direct Adjustment

**Вариант:** Модифицировать существующие stories + обновить реализованный код.

**Обоснование:**
- Изменение локализовано в Step 5 (1 ступень из 6)
- Основная инфраструктура (ступени 0-4) не затрагивается
- CascadeSkip BFS переиспользуется для диагностики (показать человеку кого затронет проблема)
- 80% работы уже сделано и валидно

**Усилие:** Низкое
**Риск:** Низкий

---

## 4. Конкретные изменения

### 4.1 Изменение в коде: `escalationSkip` → `escalationHalt`

**Файл:** `runner/escalation.go`

```
БЫЛО:
  escalationSkip  // cascade skip

БУДЕТ:
  escalationHalt  // stop run, call human
```

### 4.2 Изменение поведения Step 5

**БЫЛО:**
Ступень 5 = cascade skip (temporary):
- Пометить задачу "skipped"
- CascadeSkip BFS → пометить зависимые "skipped-cascade"
- Продолжить run

**БУДЕТ:**
Ступень 5 = HALT + диагностика + вызов человека:
- Собрать diagnostic bundle: задача, verify output, LEARNINGS excerpt, история лестницы (какие ступени пройдены, результаты)
- CascadeSkip BFS → показать человеку список затронутых эпиков (для информации, не для пропуска)
- Interactive mode: emergency gate "Все автоматические способы исчерпаны. Диагностика: [bundle]. Затронутые эпики: [список]. Что делать? [R]etry / [E]dit task / [S]top run"
- Non-interactive mode: сохранить diagnostic bundle в `.ralph/escalation-halt.json` → остановить run с exit code и сообщением

### 4.3 Изменение в wave loop

**Файл:** `cmd/ralph/plan.go`

**БЫЛО:**
```
При escalationSkip от runner:
  → waveResults[epicID] = "skipped"
  → CascadeSkip → "skipped-cascade" для зависимых
  → Продолжить следующую волну
```

**БУДЕТ:**
```
При escalationHalt от runner:
  → waveResults[epicID] = "halted"
  → Показать diagnostic bundle
  → Interactive: emergency gate
  → Non-interactive: сохранить состояние, return error
```

### 4.4 Обновление Story 25.4 (Tail Replan)

**Без изменений** — tail replan остаётся последним автоматическим шагом. Если после реплэна проблема повторяется → ступень 5 (halt).

### 4.5 Обновление Story 25.5

**БЫЛО:** "Step 5 Cascade Skip Finalization + TaskEscalation Persistence"

**БУДЕТ:** "Step 5 Halt + Diagnostic Bundle + Human Gate + TaskEscalation Persistence"

Новые AC:
- **Given** лестница полностью исчерпана (Steps 0-4 не помогли)
- **When** Step 5 fires
- **Then** собирается diagnostic bundle (task, verify output, learnings, escalation history)
- **And** CascadeSkip BFS показывает затронутые эпики (для информации)
- **And** Interactive: emergency gate с опциями Retry/Edit/Stop
- **And** Non-interactive: сохранить `.ralph/escalation-halt.json` → остановить run
- **And** TaskEscalation state persisted для recovery после restart

---

## 5. План реализации

| # | Действие | Кто |
|---|---------|-----|
| 1 | Обновить tech-spec: Step 5 описание, AC | Team Lead |
| 2 | Обновить epics file: Story 25.5 AC | Team Lead |
| 3 | Переименовать `escalationSkip` → `escalationHalt` в escalation.go | Dev |
| 4 | Реализовать оставшиеся 7 stories с учётом нового Step 5 | Dev pipeline |
| 5 | Code review всех изменений | Code Reviewer |

**Критерий успеха:** Run останавливается при исчерпании лестницы, не пропускает задачи. Человек получает полную диагностику для принятия решения.

---

## 6. Handoff

**Scope:** Moderate — изменение поведения одной ступени + обновление документов.

**Исполнители:**
- Team Lead: обновить tech-spec, epics, test design
- Dev pipeline: реализовать оставшиеся 7 stories с новым Step 5
