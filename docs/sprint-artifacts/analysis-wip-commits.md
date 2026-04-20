# Анализ: WIP-коммиты и сохранение прогресса между итерациями

Дата: 2026-03-17 | Аналитик: Claude Opus 4.6

---

## Ключевые находки

### 1. RecoverDirtyState — МЁРТВЫЙ КОД
`RecoverDirtyState()` определена в runner.go:2087-2101, но **нигде не вызывается**. Dirty files УЖЕ сохраняются между retry внутри одного run. Проблема потери прогресса возникает ТОЛЬКО при перезапуске ralph (новый процесс).

### 2. WIP-коммиты — НЕ РЕКОМЕНДУЮТСЯ
- Claude не гарантированно следует инструкции (основная причина no-commit retry)
- Меняет хорошо протестированный execute→review flow (45 stories, 201 finding)
- ReconcileOnStartup/PreFlightCheck сломаются (WIP с [task:hash] = "задача готова")
- Ни один из 14 конкурентов не использует WIP-коммиты
- Противоречит правилу "NEVER commit with failing tests" в execute.md

### 3. Рекомендуемое решение: Alt E + F

**Alt F: DirtyFiles в stuck detection (~10 строк)**
После `headAfter == cycleStartSHA`, проверить dirty files:
- Dirty files есть → НЕ инкрементировать consecutiveNoCommit (прогресс есть)
- Dirty files нет → stuck как обычно

**Alt E: Ralph auto-commit dirty files (~15 строк)**
Если dirty tracked files есть → ralph сам вызывает `AutoCommit` (уже существует) → HEAD меняется → обычный review flow.

Итого: 25 строк, 1 день, минимальный риск. Не меняет промпт, не зависит от Claude, совместим с PreFlightCheck.

---

## Все рассмотренные альтернативы

| Подход | Строки | Риск | Рекомендация |
|--------|--------|------|-------------|
| WIP-коммиты (оригинал) | ~80 | Высокий | **НЕТ** |
| Alt A: Не удалять dirty | 0 | Нулевой | Уже так (dead code) |
| Alt B: git stash | ~30 | Средний | Нет (stash conflicts) |
| Alt C: Усиление промпта | ~5 | Низкий | Ненадёжно |
| Alt D: AutoCommit + squash | ~100 | Высокий | Нет (rebase) |
| **Alt E: Ralph auto-commit** | **~15** | **Низкий** | **ДА** |
| **Alt F: DirtyFiles stuck** | **~10** | **Минимальный** | **ДА** |

## Конкуренты

Ни один не использует WIP-коммиты. Composio/LangGraph — state-based persistence. Devin — persistent VM session. Остальные — не решают проблему.

## Файлы для реализации
- `runner/runner.go:1276-1351` — добавить DirtyFiles check + AutoCommit
- `runner/git.go:197-210` — AutoCommit уже существует
- `runner/git.go:170-193` — DirtyFiles уже существует
