# Brainstorm + Review: отслеживание прогресса между итерациями

Дата: 2026-03-17 | Автор: Claude Opus 4.6 (brainstormer + analyst)

---

## Brainstorm: новые варианты

### Контекст проблемы

ralph оркестрирует Claude Code сессии. Задача может требовать 5-6 execute-итераций. Между ними:
- HEAD не меняется (Claude не закоммитил) -- текущая модель считает это "stuck"
- Dirty files сохраняются на диске (RecoverDirtyState -- dead code, не удаляет)
- Нет способа отличить "прогресс без коммита" от "реально застрял"

**Уже рассмотренные подходы:** WIP-коммиты (F-6), dirty files check (Alt F), ralph auto-commit (Alt E), git stash (Alt B), усиление промпта (Alt C), AutoCommit + squash (Alt D).

---

### Вариант N1: Shadow Worktree Snapshot

**Идея:** ralph перед каждой сессией делает `git stash push --keep-index --include-untracked` в отдельной ветке-тени (shadow branch), а не в основной. Фактически -- periodic snapshot в отдельную ветку, не затрагивающую main workflow.

**Механика:**
1. Перед execute-сессией: `git stash create` (создает stash object без модификации рабочего дерева)
2. `git update-ref refs/ralph/snapshot-N <stash-sha>` -- сохраняет snapshot как ref
3. Между итерациями: `git diff-tree --stat refs/ralph/snapshot-N-1 refs/ralph/snapshot-N` -- есть ли прогресс?
4. При cleanup: `git for-each-ref --format='%(refname)' refs/ralph/ | xargs -n1 git update-ref -d`

**Отличие от Alt B (git stash):** stash refs не конфликтуют, не надо pop/apply, не загрязняют stash list пользователя. Это read-only snapshots.

**Прогресс-сигнал:** если diff-tree между snapshot N-1 и N не пустой -- прогресс есть.

| Метрика | Значение |
|---------|----------|
| Сложность | ~40 строк |
| Риск | Низкий -- не модифицирует рабочее дерево, не меняет HEAD |
| Плюсы | Чистая git-история, не зависит от Claude, полный snapshot (включая untracked) |
| Минусы | `git stash create` при чистом дереве возвращает пустой ref -- нужна обработка. Untracked files требуют `--include-untracked` (медленнее на больших проектах) |
| Совместимость | Не влияет на PreFlightCheck, ReconcileOnStartup, review flow |

---

### Вариант N2: Filesystem Checkpoint (без git)

**Идея:** ralph создает `.ralph/checkpoints/iter-N.manifest` -- список файлов + SHA256 хешей. Между итерациями: сравниваем манифесты. Не зависит от git вообще.

**Механика:**
1. Перед execute: `sha256sum` (или Go `crypto/sha256`) по всем tracked-файлам -> `.ralph/checkpoints/iter-N.manifest`
2. После execute: создать `iter-N+1.manifest`
3. Сравнить: изменённые файлы = прогресс

**Прогресс-сигнал:** если множества SHA отличаются -- прогресс есть. Бонус: можно показать КАКИЕ файлы изменились (информативнее чем boolean).

| Метрика | Значение |
|---------|----------|
| Сложность | ~60 строк (хеширование + сравнение) |
| Риск | Минимальный -- полностью изолирован от git |
| Плюсы | Работает даже если git сломан. Можно использовать для non-git проектов. Детальный diff "что изменилось" |
| Минусы | Не различает "полезные" файлы от мусора (build artifacts, .tmp). Хеширование всех файлов медленнее на больших проектах. Нужна логика определения scope (tracked files only?) |
| Совместимость | Полная -- не трогает git, не трогает review flow |

**Защита от мусора:** использовать `.gitignore`-aware фильтрацию. В Go: `go-gitignore` или собственный парсер (overhead).

---

### Вариант N3: Session Output Semantic Analysis

**Идея:** вместо проверки файлов -- анализировать output самой Claude-сессии. `session.ParseResult` уже возвращает `SessionMetrics` с `TurnsUsed`. Но можно парсить сам output на маркеры прогресса.

**Механика:**
1. Из `SessionResult.RawOutput` парсить: упоминания `git add`, `git commit`, `Created file`, `Modified file`, `Wrote N lines`
2. Regex-массив: `createdFileRe`, `modifiedFileRe`, `testPassedRe`
3. Если regex находит >= N действий -- прогресс есть, даже без коммита

**Прогресс-сигнал:** Claude сообщает о своих действиях в output. Если написал "Created runner/classify.go" -- файл скорее всего создан.

| Метрика | Значение |
|---------|----------|
| Сложность | ~50 строк (regex parsing) |
| Риск | Средний -- зависит от формата output Claude, который может меняться |
| Плюсы | Не требует git-операций. Парсит то, что Claude уже генерирует. Мгновенный (нет IO) |
| Минусы | **Хрупкий**: формат output не контролируется ralph. Claude может изменить формулировки. Ненадежность сопоставима с WIP-коммитами (зависит от Claude). "Created file" не значит файл полезный |
| Совместимость | Полная -- read-only анализ после сессии |

---

### Вариант N4: Token Budget как Proxy для прогресса

**Идея:** если Claude потратил >80% max_turns и >$0.30 -- он что-то делал. Сессия с 1 turn и $0.02 скорее всего crashed/stuck. Сессия с 10 turns и $0.50 -- либо работала, либо зациклилась.

**Механика:**
1. Из `SessionMetrics`: `TurnsUsed`, `InputTokens`, `OutputTokens`, `CostUSD`
2. Эвристика: `if turnsUsed >= maxTurns*0.7 && costUSD > minCostThreshold` -- считать "attempted work"
3. Комбинировать с dirty files: high-cost + dirty files = прогресс. High-cost + clean tree = stuck loop.

**Прогресс-сигнал:** косвенный. Высокий cost + dirty files = прогресс. Высокий cost + чистое дерево = зацикливание.

| Метрика | Значение |
|---------|----------|
| Сложность | ~15 строк (данные уже есть в SessionMetrics) |
| Риск | Низкий -- только эвристика, не модифицирует ничего |
| Плюсы | Данные уже собираются. Нулевой overhead. Различает "crash на старте" от "работал но не закоммитил" |
| Минусы | Не различает "прогресс" от "зацикливание" (оба = high cost). Нужен в комбинации с другим сигналом |
| Совместимость | Полная -- данные уже в RunMetrics |

---

### Вариант N5: Structured Progress Report через промпт

**Идея:** в execute.md добавить секцию: "Перед завершением сессии, если НЕ закоммитил, выведи structured JSON: `{progress: true/false, files_modified: [...], blockers: [...], next_steps: [...]}`. ralph парсит этот JSON и использует для progress detection.

**Механика:**
1. Добавить в execute.md: "If you cannot commit, output `[PROGRESS_REPORT: {...}]` with status"
2. В runner.go: парсить `[PROGRESS_REPORT: ...]` из SessionResult.RawOutput
3. Если `progress: true` и `files_modified` не пуст -- считать прогрессом

**Прогресс-сигнал:** Claude сам сообщает о прогрессе в структурированном формате.

| Метрика | Значение |
|---------|----------|
| Сложность | ~40 строк (prompt change + regex parsing) |
| Риск | Средний -- зависит от compliance Claude (та же проблема что и с WIP-коммитами) |
| Плюсы | Богатая информация (files, blockers, next steps). Structured format легче парсить чем free-text. Можно использовать blockers для cascade skip |
| Минусы | Claude может игнорировать инструкцию (та же проблема что F-6). Занимает turns на report вместо работы. Если Claude crashed -- нет report |
| Совместимость | Конфликтует с BLOCKER marker (P-02) -- два structured output format. Нужна унификация |

---

### Критический анализ рекомендации Alt E+F

#### Скрытая проблема 1: Build Artifacts как мусор

`DirtyFiles()` фильтрует untracked (`??`) и ignored (`!!`), но **не фильтрует**:
- Скомпилированные бинарники, если они tracked (ralph сам в `.gitignore`, но другие проекты?)
- Coverage-файлы (`coverage.out`, `*.lcov`), если tracked
- IDE-файлы (`.idea/workspace.xml`), если tracked
- Lock-файлы (`package-lock.json`, `go.sum`), обновлённые побочно

Если dirty files = только `go.sum` (обновился от `go mod tidy`) -- это не прогресс, но Alt F скажет "прогресс есть".

**Смягчение:** добавить whitelist/blacklist расширений в конфиг. Или проверять только файлы из scope задачи (но scope неизвестен ralph).

#### Скрытая проблема 2: Auto-commit сломанного кода

Alt E вызывает `AutoCommit` при dirty files. Но если Claude написал код с ошибками компиляции:
- Review получит сломанный код (не компилируется)
- Review потратит $0.99 на анализ некомпилируемого кода
- Review напишет findings "код не компилируется" -- это trivial finding, но стоит дорого
- Следующий execute потратит turns на "fix compilation" вместо задачи

**Цена ошибки:** $0.99 (review) + $0.35 (fix execute) = $1.34 на "пустую" итерацию.

**Смягчение:** Alt E + verify_command (P-08): `go build ./...` перед auto-commit. Если не компилируется -- НЕ коммитить, оставить dirty.

#### Скрытая проблема 3: AutoCommit message не информативен

Текущий `AutoCommit` создает коммит: `[task:hash] orphaned review fixes`. Это не описывает что было сделано. Для WIP-прогресса нужен другой message format:
- `wip: partial implementation [task:hash]` -- чтобы различать от orphaned fixes
- Или: `wip: dirty files auto-saved by ralph [task:hash]`

#### Скрытая проблема 4: Race condition с delayed commit

Windows/NTFS уже имеет проблему: коммит Claude может "долететь" после session exit (headCheckRetries). Если ralph делает auto-commit dirty files, а через 1 сек Claude коммит тоже долетает -- будет два коммита. Второй (Claude) может конфликтовать с первым (ralph auto-commit), потому что оба трогают те же файлы.

**Вероятность:** низкая (delayed commit = edge case), но ненулевая на Windows.

#### Скрытая проблема 5: Interaction с ReconcileOnStartup

`ReconcileOnStartup` ищет `[task:hash]` в последних коммитах. Если ralph auto-commit создал `[task:hash] orphaned review fixes`, ReconcileOnStartup пометит задачу как done. Но задача НЕ done -- это был partial progress.

**Фикс:** использовать другой маркер для auto-commit WIP: `[wip:hash]` вместо `[task:hash]`. ReconcileOnStartup игнорирует `[wip:*]`.

---

## Review: сравнительный анализ всех вариантов + TOP-2

### Матрица оценок

| # | Вариант | Feasibility (0-10) | Risk (0-10) | Value (0-10) | Complexity | Скрытые проблемы |
|---|---------|-------------------|-------------|-------------|------------|-----------------|
| F-6 | WIP-коммиты (оригинал) | 4 | 8 | 7 | ~80 строк + prompt change | Claude compliance ~60%, ломает execute flow, конфликт с "NEVER commit failing tests" |
| Alt E+F | Ralph auto-commit + DirtyFiles stuck | 8 | 4 | 7 | ~25 строк | Build artifacts false positive, review на сломанном коде, ReconcileOnStartup confusion |
| N1 | Shadow Worktree Snapshot | 7 | 3 | 6 | ~40 строк | `git stash create` пустой при clean tree, overhead на больших repo |
| N2 | Filesystem Checkpoint | 6 | 2 | 5 | ~60 строк | Build artifacts, scope determination, performance |
| N3 | Session Output Analysis | 5 | 6 | 4 | ~50 строк | Хрупкий формат, зависимость от Claude output structure |
| N4 | Token Budget Proxy | 9 | 1 | 3 | ~15 строк | Не различает прогресс от зацикливания без доп. сигнала |
| N5 | Structured Progress Report | 5 | 5 | 6 | ~40 строк | Claude compliance, конфликт с BLOCKER, cost на report вместо работы |

### Детальный разбор

#### F-6: WIP-коммиты (оригинал)

- **Feasibility: 4/10** -- зависит от Claude compliance. Аналитик верно отметил: если Claude не следует "commit with [task:hash]" (основная причина no-commit retry), почему он будет следовать "commit WIP"?
- **Risk: 8/10** -- ломает 45-story протестированный execute->review flow. PreFlightCheck/ReconcileOnStartup путаются. "NEVER commit with failing tests" vs "commit WIP (возможно с failing tests)" -- прямое противоречие в промпте.
- **Value: 7/10** -- если бы работало -- идеальный сигнал прогресса.
- **Вердикт:** Отклонён аналитиком, согласен. Правильное решение.

#### Alt E+F: Ralph auto-commit + DirtyFiles stuck detection

- **Feasibility: 8/10** -- обе функции (`DirtyFiles`, `AutoCommit`) уже существуют. 25 строк. 1 день.
- **Risk: 4/10** -- основные риски: (1) build artifacts false positive, (2) review сломанного кода, (3) ReconcileOnStartup confusion с `[task:hash]`.
- **Value: 7/10** -- решает 80% случаев. Dirty files = надежный индикатор "Claude что-то делал".
- **Mitigation:** все 5 скрытых проблем решаемы: (1) ignore-list для DirtyFiles, (2) verify_command перед commit, (3) WIP message format, (4) headCheckRetries guard, (5) `[wip:hash]` маркер.
- **Вердикт:** Хороший baseline. С mitigation -- solid choice.

#### N1: Shadow Worktree Snapshot

- **Feasibility: 7/10** -- git refs API стабильный, `git stash create` + `git update-ref` -- стандартные операции. Нужна обработка edge cases (clean tree, empty stash).
- **Risk: 3/10** -- read-only операции. Не трогает HEAD, не меняет working tree. refs/ralph/ -- изолированный namespace.
- **Value: 6/10** -- полный snapshot (включая unstaged), сравнение между итерациями. Но: не решает проблему "review на uncommitted code" -- только detection, не action.
- **Ключевая слабость:** detection без action. Знаем что прогресс есть, но HEAD не изменился -> review flow не работает. Нужна вторая часть (auto-commit или другой механизм).
- **Вердикт:** Хорош как компонент detection, но incomplete без action-части.

#### N2: Filesystem Checkpoint

- **Feasibility: 6/10** -- технически просто, но scope determination (какие файлы хешировать?) требует `.gitignore` parsing или git ls-files integration. На больших проектах (10K+ файлов) -- ощутимый overhead.
- **Risk: 2/10** -- полностью изолирован от git.
- **Value: 5/10** -- детальный manifest, но: (1) дублирует функциональность git status, (2) не решает action-часть, (3) overhead.
- **Вердикт:** Overengineered. `git status --porcelain` (DirtyFiles) уже делает то же самое проще.

#### N3: Session Output Semantic Analysis

- **Feasibility: 5/10** -- зависит от стабильности формата output Claude Code CLI. Формат не документирован, может меняться.
- **Risk: 6/10** -- хрупкий. Обновление Claude CLI может сломать regex.
- **Value: 4/10** -- информация о действиях Claude доступна, но ненадежна.
- **Вердикт:** Слишком хрупкий. Не рекомендуется.

#### N4: Token Budget Proxy

- **Feasibility: 9/10** -- данные уже в SessionMetrics. 15 строк.
- **Risk: 1/10** -- read-only эвристика.
- **Value: 3/10** -- полезен ТОЛЬКО в комбинации с другим сигналом. Сам по себе не различает прогресс от зацикливания.
- **Лучшее применение:** не как основной сигнал, а как **modifier** для stuck threshold. Low cost + no dirty files = crash (не считать как attempt). High cost + no dirty files = stuck (считать). High cost + dirty files = прогресс.
- **Вердикт:** Ценный модификатор, не самостоятельное решение.

#### N5: Structured Progress Report

- **Feasibility: 5/10** -- та же проблема compliance что и WIP-коммиты.
- **Risk: 5/10** -- конфликт с BLOCKER marker (P-02). Два structured output format -- усложняет парсинг.
- **Value: 6/10** -- богатая информация (files, blockers, next_steps). Но если Claude crashed -- report отсутствует.
- **Интересный twist:** можно объединить с BLOCKER marker в единый exit protocol: `[SESSION_EXIT: {status: "progress"|"blocked"|"complete", ...}]`. Но это увеличивает scope P-02.
- **Вердикт:** Интересная идея для Phase 2, но не для MVP. Зависимость от Claude compliance делает её ненадежной как primary signal.

---

### TOP-2 варианта

#### TOP-1: Alt E+F (улучшенный) -- Ralph auto-commit + DirtyFiles + mitigations

**Почему первый:**
1. **Минимальная реализация:** ~25 строк core + ~20 строк mitigations = ~45 строк. 1-2 дня.
2. **Не зависит от Claude:** ralph сам проверяет dirty files и коммитит. Детерминированно.
3. **Инфраструктура готова:** `DirtyFiles()` и `AutoCommit()` уже реализованы и протестированы.
4. **Совместим со всем:** PreFlightCheck, ReconcileOnStartup, review flow -- работают после auto-commit.

**Обязательные mitigations (без них -- не рекомендуется):**
1. **`[wip:hash]` маркер** вместо `[task:hash]` в auto-commit message. ReconcileOnStartup игнорирует `[wip:*]`.
2. **verify_command guard** (P-08): если `go build` / `npm run build` fails -- НЕ коммитить, оставить dirty. Без этого review будет тратить $0.99 на "код не компилируется".
3. **DirtyFiles ignore-list:** `.ralph.yaml` поле `dirty_ignore: ["go.sum", "package-lock.json", "*.lcov"]`. Фильтрация build artifacts перед подсчетом.

**Реализация (шаги):**
1. `runner.go:1276` (после `headAfter == cycleStartSHA`): вызвать `DirtyFiles()`.
2. Если dirty files > 0 (после фильтрации): НЕ инкрементировать `consecutiveNoCommit`.
3. Опционально (если verify_command есть и проходит): `AutoCommit(ctx, "wip:"+taskHash)`.
4. Если verify fails: оставить dirty, логировать "progress detected but build fails, skipping auto-commit".

**Ожидаемый эффект:**
- False "stuck" detection: -80% (большинство no-commit = Claude написал код но не закоммитил)
- Wasted money на retry после stuck: -60%
- Review на broken code: 0% (verify_command guard)

#### TOP-2: Alt E+F + N4 (Token Budget Modifier)

**Почему второй:**
1. **Добавляет 15 строк** к TOP-1 для лучшей классификации.
2. **Различает 4 сценария** вместо 2:

| Cost | Dirty Files | Интерпретация | Действие |
|------|------------|---------------|----------|
| Low (<$0.05, <3 turns) | Нет | Crash/early exit | НЕ считать attempt вообще. Retry немедленно |
| Low | Есть | Leftover от прошлой итерации? | Проверить diff с предыдущим snapshot |
| High (>$0.20, >5 turns) | Нет | Зацикливание | Increment `consecutiveNoCommit`. Inject feedback |
| High | Есть | Реальный прогресс | НЕ increment. Auto-commit (если verify passes) |

3. **Low-cost crash detection:** если Claude crashed на 2 turn с $0.03 -- это не "no commit attempt", это "сессия не запустилась". Не надо считать это stuck attempt и инкрементировать счётчик.

**Дополнительная реализация** (поверх TOP-1):
```
// After session exit, before HEAD check:
if result.Metrics != nil && result.Metrics.TurnsUsed < minProgressTurns {
    log.Info("low-effort session, not counting as attempt",
        "turns", result.Metrics.TurnsUsed)
    continue // retry immediately without incrementing counter
}
```

**Ожидаемый эффект поверх TOP-1:**
- False stuck из-за crash: -100% (crash != attempt)
- Точность stuck detection: +20% (зацикливание = high cost + no dirty)

---

### Итоговая рекомендация

**Phase 1 (MVP, 1-2 дня):** Alt E+F улучшенный (TOP-1)
- DirtyFiles check в stuck detection
- Auto-commit с `[wip:hash]` маркером
- Ignore-list для build artifacts
- verify_command guard (если P-08 реализован; иначе отложить auto-commit до P-08)

**Phase 1.5 (дополнение, +0.5 дня):** + N4 Token Budget Modifier (TOP-2)
- Low-cost session = crash, не stuck attempt
- High-cost + no dirty = зацикливание

**Phase 2+ (будущее):** N1 (Shadow Snapshots) или N5 (Structured Report) -- если нужна детальная информация о прогрессе для replanning.

---

### Замечание о связи с interview-tracker.md

Interview tracker включает F-6 (WIP-коммиты) в "безусловный фундамент". Этот brainstorm показывает, что F-6 **не должен быть фундаментом** -- он ненадежен (Claude compliance), противоречит "NEVER commit failing tests", и заменяется детерминированным Alt E+F. Рекомендуется:

1. Убрать F-6 из фундамента в interview-tracker.md
2. Заменить на "Alt E+F: ralph auto-commit dirty + DirtyFiles stuck detection"
3. Q1 (прогресс) ответить: B (dirty files как основной сигнал) + N4 (token budget как modifier)
