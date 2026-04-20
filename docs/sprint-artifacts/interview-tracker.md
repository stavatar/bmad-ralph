# Интервью: архитектурные решения bmad-ralph (v3)

Дата начала: 2026-03-17 | Редакция: v3 (финальная)
Цель: закрыть все 20 открытых issues из all-open-issues.md через последовательность решений.

---

## Инвариант: мульти-итерационная модель

Каждый вопрос в этом документе проектировался с учётом:

1. **Одна задача = 5-6 execute-итераций** (нормально)
2. **No-commit между итерациями = НЕ stuck** — Claude работает инкрементально
3. **Review ТОЛЬКО когда Claude сам коммитит** — задача готова
4. **НИКОГДА не auto-commit неготовый код** — review на неготовом = $0.99 впустую
5. **Stuck = нет НИКАКОГО прогресса** (dirty files не меняются, коммитов нет) за N итераций
6. **Прогресс = dirty files меняются между итерациями** (даже без коммита)

---

## Фундамент (принят безусловно, не обсуждается)

| # | Элемент | Суть | Issues |
|---|---------|------|--------|
| F-1 | Cascade skip (BFS по DAG) | Epic failed/skipped → все транзитивно зависимые auto-skip | P-01 |
| F-2 | verify_command после коммита | Объективный тест (`go test`, `npm test`) перед review | P-08 |
| F-3 | GenWave retry + backoff | Exponential backoff для генерации волн (устраняет асимметрию) | P-03 |
| F-4 | BLOCKER marker в execute.md | Prompt instruction + regex `[BLOCKER: reason]` — бесплатный exit signal | P-02 |
| F-5 | DirtyFiles как сигнал прогресса | Dirty files изменились между итерациями = прогресс, НЕ stuck. ~10 строк. БЕЗ auto-commit, БЕЗ review на неготовом коде | — |

**Итого по фундаменту: 4 issues закрыты (P-01, P-02, P-03, P-08) + 1 механизм прогресса.**

### Почему F-5 — фундамент, а не вопрос

- RecoverDirtyState — **мёртвый код**, dirty files УЖЕ сохраняются между retry
- WIP-коммиты **отвергнуты** — ненадёжно, ломает PreFlightCheck, ни один конкурент не использует
- Auto-commit dirty files **отвергнут** — бессмысленный review ($0.99) на неготовой работе
- Рекомендация: **только Alt F** — DirtyFiles check в stuck detection. Review — ТОЛЬКО когда Claude сам коммитит

---

## Закрытые issues (без вопросов)

| Issue | Почему закрыт | Как |
|-------|--------------|-----|
| P-05 | Баг, исправлен | CurrentEpic + SaveState перед runner.Run |
| P-23 | Уже реализовано | plan/validate.go (9 проверок) |
| P-24 | Уже исправлено | Guard в runner.go:1632-1645 (b252712) |

---

## Структура вопросов

Вопросы разделены на две группы:

**Группа А: "Вероятные подтверждения"** (С-1..С-6) — рекомендация очевидна из анализа, владелец скорее всего согласится. Формат: описание + рекомендация + "Да/Нет". Быстрый проход, набираем momentum.

**Группа Б: "Реальные решения"** (D-1..D-3) — genuinely open, нет очевидного ответа. Здесь нужно обдумать. Максимум 2-3 варианта на каждый.

---

## Decision Tree

```
Группа А (последовательно, быстрый проход):
  С-1 (stuck threshold) → С-2 (resume guard) → С-3 (shared_files → DAG)
    → С-4 (crash detection) → С-5 (review strategy) → С-6 (P3 backlog)

Группа Б (реальные решения, по одному):
  D-1 (что делать при stuck?)
    ├─(A: skip + cascade)────→ D-2
    └─(B: regex + entity)───→ D-2
  D-2 (нужен ли авто-реплэн?)
    ├─(A: только ручной)────→ D-3
    └─(B: авто-триггер)────→ D-3 (+ sub-questions)
  D-3 (blocker persistence для standalone run)
```

**Минимальный путь:** 6 подтверждений + 3 решения = **9 вопросов**
**С быстрыми "да":** если все С-1..С-6 подтверждены = 6 × "да" за 2 минуты → 3 реальных решения

---

## Группа А: Вероятные подтверждения

---

### С-1: Stuck threshold = 3, настраиваемый через конфиг?

**Что это:** после скольких итераций БЕЗ ПРОГРЕССА (dirty files не меняются, коммитов нет) ralph считает задачу stuck.

**Текущее поведение (runner.go:1283-1295):**
```go
consecutiveNoCommit++
if r.Cfg.StuckThreshold > 0 && consecutiveNoCommit >= r.Cfg.StuckThreshold {
    // inject "try different approach" feedback
}
```
Уже существует `StuckThreshold` в конфиге. Но сейчас считает ТОЛЬКО отсутствие коммита. С F-5 добавляется проверка dirty files — если dirty files изменились, `consecutiveNoCommit` НЕ инкрементируется.

**Что меняется в коде:** ~25 строк в runner.go. Локальная функция `progressFiles()` (tracked dirty + untracked, без фильтра `??`). НЕ трогаем `GitClient` interface и `DirtyFiles` — они остаются для PreFlightCheck/AutoCommit. Progress detection — отдельная логика только в runner.go.

```go
// Локальная функция в runner.go (НЕ в GitClient interface):
func progressFiles(ctx context.Context, gitDir string) ([]string, error) {
    // git status --porcelain — включает tracked dirty И untracked
    // Исключает только ignored (!!)
}

// В execute loop после headAfter == cycleStartSHA:
files, _ := progressFiles(ctx, r.Cfg.ProjectRoot)
if !filesChanged(files, r.prevProgressSnapshot) {
    consecutiveNoCommit++
} else {
    log.Info("progress detected via worktree changes")
}
r.prevProgressSnapshot = files
```

**Архитектурное решение (architect review):** Вариант Б (новая функция) принят, но как **локальная функция в runner.go**, не метод GitClient interface. Причины: (1) не трогаем interface = 0 изменений в 6+ mock'ах, (2) progress detection — забота runner'а, не git'а, (3) та же `git status --porcelain`, просто без фильтра `??` чтобы видеть и новые файлы.

**Рекомендация:** default=3, поле `stuck_threshold` (уже есть).
**Issues:** P-04 (stuck threshold), P-11 (resume guard — following question)
**Ответ:** ✅ ПРИНЯТ — default=3, локальная `progressFiles()` в runner.go (tracked + untracked)

---

### С-2: Skip resume при отсутствии коммита?

**Что это:** после каждого execute ralph запускает resume-extraction сессию ($0.26). При stuck задачах это 5 × $0.26 = $1.30 впустую.

**Текущее поведение (runner.go:1424):**
```go
if reErr := r.ResumeExtractFn(ctx, rc, sessionID); reErr != nil {
```
Вызывается безусловно, даже при no-commit.

**Что меняется в коде:** 3 строки в runner.go перед строкой 1424:
```go
if consecutiveNoCommit >= r.Cfg.StuckThreshold {
    log.Info("skipping resume: task stuck, no progress")
} else {
    if reErr := r.ResumeExtractFn(ctx, rc, sessionID); reErr != nil { ... }
}
```

**Issues:** P-11
**Ответ:** ✅ ПРИНЯТ (вариант A) — skip resume ТОЛЬКО при stuck (consecutiveNoCommit >= threshold). Нормальные мульти-итерационные задачи сохраняют resume.

---

### С-3: shared_files → автоматические зависимости в DAG?

**Что это:** два эпика с общими `shared_files` в одной волне = merge conflicts. Сейчас `shared_files` — только warning в validate.go:150-177, не влияет на scheduling.

**Что меняется в коде:** ~60 строк в plan/epic.go. Новая функция `InjectSharedFileDeps(epics []EpicMeta) []EpicMeta` — пересекающиеся shared_files → implicit `depends_on`. Вызывается перед `BuildDAG`.

**Issues:** P-07
**Ответ:** ✅ B — отложить. Эпики в волне сейчас sequential, merge conflicts невозможны. InjectSharedFileDeps станет актуален при параллельном run (Growth). Зафиксировано в CLAUDE.md Growth backlog. P-07 → backlog.

---

### С-4: Crash detection через token budget?

**Что это:** если Claude crashed на 2 turns с $0.03 — это не "no commit attempt", а "сессия не запустилась". Не надо считать это stuck attempt.

**Что меняется в коде:** ~15 строк в runner.go после session.Execute (строка ~1141). Данные уже есть в SessionMetrics:
```go
if result.Metrics != nil && result.Metrics.TurnsUsed < cfg.MinProgressTurns {
    log.Info("low-effort session, not counting as attempt")
    // don't increment consecutiveNoCommit, retry immediately
}
```
Новое поле `MinProgressTurns int` в config (default=3).

**Issues:** — (улучшение точности stuck detection)
**Ответ:** ✅ ПРИНЯТ (A) — MinProgressTurns=3, crash не считается как stuck attempt

---

### С-5: Review strategy — оставить как есть?

**Что это:** review стоит 4x дороже execute ($0.99 vs $0.35). Варианты оптимизации: adaptive max_turns, tiered review (skip/light/full), уменьшение sub-agents.

**Контекст:** DynamicChunkSize уже частично решил P-09. Review no-output (P-16) — мониторинг, не требует решения.

**Issues:** P-09, P-15, P-16
**Ответ:** ✅ Tiered review (вариант C модифицированный):
1. **Light review для мелких дифов** — если diff маленький (мало файлов, мало строк) или задача мелкая → 1 agent вместо 5, или Haiku-class модель. Определение "мелкий" через DiffStats (уже собирается).
2. **Гарантированный output** — улучшить review промпт: review ОБЯЗАНА вернуть structured ответ (findings или explicit "clean"). Нет ситуации "пустой output" — всегда либо findings, либо "no issues found".
3. P-09 (max turns) — DynamicChunkSize достаточно, без дополнительных изменений.
**Фаза реализации:** Phase 2 (не блокирует основную архитектуру)

---

### С-6: P3 issues — всё в backlog?

**Что это:** оставшиеся 8 issues P3 приоритета.

| Issue | Суть | Рекомендация |
|-------|------|-------------|
| P-10 | Wave regeneration (hash mismatch) | Backlog — частично решено кешированием |
| P-12 | 4-level classification | Phase 2 — зависит от P-04 |
| P-13 | Fallback prompt strategy | Phase 2 — зависит от P-12 |
| P-17 | NDI checkpoints | Backlog — F-5 снижает потребность |
| P-18 | Формальные инварианты | Phase 2 — ~40 строк, не critical |
| P-19 | Micro-diagnostic (Haiku) | Phase 3 — отвергнут как baseline |
| P-20 | Task output contract | Backlog — нет реальных проблем |
| P-21 | Runtime-несовместимости | Phase 2 — частично решено verify_command (F-2) |

**Рекомендация:** Всё в backlog — фундамент + С-1..С-5 + D-1..D-3 достаточно для Phase 1.
**Issues:** P-10, P-12, P-13, P-17, P-18, P-19, P-20, P-21
**Ответ:** _pending_ (Да — всё в backlog / Нет — хочу включить конкретные)

---

## Группа Б: Реальные решения

---

### D-1+D-2+D-3 (объединённый): Полная цепочка реакции на проблемы

**Решение владельца: Вариант B "Полная реакция"** с двумя триггерами:

#### Триггер 1: STUCK (dirty files не меняются 3 итерации)

Claude ничего не делает, файлы не меняются. Чистый stuck.

```
Stuck detected (С-1: progressFiles() не меняются 3 итерации) →
  [Шаг 1] Error Injection: verify_command output в prompt         $0
    2 retry →
  [Шаг 2] Haiku Rewrite: переписать задачу                       $0.05
    Input: task + verify errors + LEARNINGS + file tree
    1 retry →
  [Шаг 3] Epic Regen: перегенерировать оставшиеся задачи эпика   $0.30
    Input: epic desc + completed tasks + failed tasks + errors + LEARNINGS
    Max 1 regen per epic →
  Если regen тоже stuck → cascade skip (temporary) →
    wave-end: batch regen для cascade-skipped эпиков
```

#### Триггер 2: SPINNING (лимит итераций исчерпан, но dirty files менялись)

Claude старается, меняет файлы, но задача не завершается за max_iterations × max_review_iterations. Задача описана неправильно или API/контракт изменился.

```
max_iterations исчерпан (сейчас: 3 execute × 6 review = 18 итераций) →
  ВМЕСТО "бросить задачу и пойти дальше" (текущее поведение):
  [Шаг 1] Haiku Rewrite: переписать задачу                       $0.05
    Input: task + verify errors + LEARNINGS + file tree
    Reset stuck counter, retry execute →
  [Шаг 2] Если rewrite не помог → Epic Regen                     $0.30
    Max 1 regen per epic →
  Если regen тоже не помог → cascade skip (temporary) →
    wave-end batch regen
```

#### Контекст для rewriter/replanner

| Источник | Что даёт | Надёжность |
|----------|----------|-----------|
| verify_command output | Конкретные ошибки тестов/компиляции | Высокая |
| LEARNINGS | Что Claude узнал (контекст для rewriter) | Средняя |
| BLOCKER marker | Claude сам сказал "невозможно" | Низкая (бонус) |
| file tree (git ls-files) | Реальная структура проекта | Высокая |

#### Interactive / Non-interactive

- **Interactive:** R/S/A/W menu на каждом decision point (W = human rewrite)
- **Non-interactive:** полностью автоматический rewrite → regen

#### Issues

P-01 (cascade), P-02 (BLOCKER), P-04 (ClassifyFailure — через verify errors), P-06 (auto-replan),
P-08 (verify_command), P-11 (resume skip), P-22 (LEARNINGS как контекст)

**Ответ:** ✅ ПРИНЯТ — Вариант B "Полная реакция" с двумя триггерами (stuck + spinning)

#### Открытые подвопросы (нужно решить):

**D-sub-1: Лимит итераций при spinning — сколько?**
Сейчас max_iterations=3 (execute retry), max_review_iterations=6 (review cycles). Итого до 18 итераций.
Вопрос: при spinning (dirty files меняются, но задача не завершается), на какой итерации триггерить rewrite?
- (a) На текущем лимите (18 итераций) → дорого, но Claude получил максимум шансов
- (b) Раньше — отдельный `task_max_total_iterations` (например 8-10) → экономнее
- (c) Настраиваемо через конфиг
**Ответ:** _pending_

**D-sub-2: Scope реплэна при wave-end batch regen — tail или epic-scoped?**
- (a) Tail replan — пересобрать ВСЕ оставшиеся волны (~100 строк). Проще, но может сломать рабочие эпики.
- (b) Epic-scoped — перегенерировать только failed эпики + зависимые (~200 строк). Точнее.
- Рекомендация: (a) для Phase 1
**Ответ:** _pending_

**D-sub-3: Human gate при реплэне?**
- (a) Interactive → спрашивать (R/S/A/P), non-interactive → авто
- (b) Всегда спрашивать
- Рекомендация: (a)
**Ответ:** _pending_

**D-sub-4: Blocker persistence для standalone `ralph run`?**
- (a) Да, `.ralph/blockers.json` — entity cascade в standalone
- (b) Нет, фокус на interleaved
- Рекомендация: (b) — standalone = legacy
**Ответ:** _pending_

**Рекомендация:** B — standalone run уже legacy path. Entity matching ненадёжен.
**Issues:** P-14
**Ответ:** _pending_ (A или B)
**Пропускается если D-1 = A.**

---

## Полная карта issues → решения

### Закрыты фундаментом (F-1..F-5)

| Issue | Решение |
|-------|---------|
| P-01 | F-1: Cascade skip (BFS по DAG) |
| P-02 | F-4: BLOCKER marker в execute.md |
| P-03 | F-3: GenWave retry + backoff |
| P-05 | Закрыт ранее (баг-фикс) |
| P-08 | F-2: verify_command |
| P-23 | Закрыт ранее (уже реализовано) |
| P-24 | Закрыт ранее (баг-фикс) |

### Закрываются подтверждениями С-1..С-6

| Issue | Подтверждение | Что при "Да" |
|-------|---------------|-------------|
| P-04 (stuck threshold) | С-1 | DirtyFiles check + threshold=3 |
| P-11 | С-2 | Skip resume при no_commit |
| P-07 | С-3 | InjectSharedFileDeps |
| P-09 | С-5 = "оставить" | DynamicChunkSize достаточно |
| P-15 | С-5 = "оставить" | Не приоритет |
| P-16 | С-5 = "оставить" | Мониторинг |

### Закрываются решениями D-1..D-3

| Issue | Решение | Зависит от ответа |
|-------|---------|-------------------|
| P-04 (ClassifyFailure) | D-1 | D-1=B → regex ClassifyFailure |
| P-14 | D-1 + D-3 | D-1=B + D-3=A → blocker persistence |
| P-06 | D-2 | D-2=B → авто-реплэн |
| P-22 | D-2 | D-2=B → LEARNINGS как trigger для shouldReplan() |

### Уходят в backlog/Phase 2+ (С-6)

| Issue | Фаза | Почему |
|-------|------|--------|
| P-10 | Backlog | Частично решено кешированием |
| P-12 | Phase 2 | Зависит от P-04, binary enough для MVP |
| P-13 | Phase 2 | Зависит от P-12 |
| P-17 | Backlog | F-5 снижает потребность |
| P-18 | Phase 2 | ~40 строк, но не critical для MVP |
| P-19 | Phase 3 | Отвергнут как baseline |
| P-20 | Backlog | Нет реальных проблем |
| P-21 | Phase 2 | Частично решено verify_command |

---

## Маппинг вариантов (из all-open-issues.md) на ответы

| Путь через вопросы | Ближайший вариант | Issues покрыты |
|--------------------|-------------------|----------------|
| D-1=A, D-2=A | V1 "Стоик" | 6 core + фундамент |
| D-1=B, D-2=B, D-3=B | V2 "Прагматик" | 9 core + фундамент |
| D-1=B, D-2=B + P-19 в Phase 2 | V3 "Аналитик" | 10 core + фундамент |
| С-6=нет (P-12+P-18) | V4/V5 элементы | 11-13 total |

---

## Порядок проведения интервью

### Сессия 1: Быстрые подтверждения (5-10 минут)

Задать С-1..С-6 подряд. Ожидаемый результат: 6 ответов "Да" (или корректировки).

### Сессия 2: Stuck reaction (D-1) (5 минут)

Один вопрос: regex + entity cascade или просто skip? Определяет scope D-3.

### Сессия 3: Replanning (D-2) (5-10 минут)

Один вопрос: авто или ручной? При авто — 2 sub-questions (scope + gate).

### Сессия 4: Standalone blocker (D-3) (2 минуты)

Только если D-1=B. Рекомендация: Нет.

**Итого: 20-30 минут на все решения.**

---

## Прогресс

| Метрика | Значение |
|---------|----------|
| Фундамент элементов | 5 / 5 принято |
| Подтверждений задано | 5 / 6 |
| Подтверждений получено | 5 / 6 (С-1 ✅, С-2 ✅, С-3 ✅→backlog, С-4 ✅, С-5 ✅ tiered Phase2) |
| Решений задано | 1 / 1 (D-1+D-2+D-3 объединены) |
| Решений получено | 1 / 1 (✅ Вариант B "Полная реакция") |
| Подвопросов открыто | 4 (D-sub-1..D-sub-4) |
| Issues закрыто (фундамент) | 4 / 20 (P-01, P-02, P-03, P-08) |
| Issues закрыто (ранее) | 3 / 24 (P-05, P-23, P-24) |
| Issues закрывается подтверждениями | 6 (P-04, P-07, P-09, P-11, P-15, P-16) |
| Issues закрывается решениями | 4 (P-04, P-06, P-14, P-22) |
| Issues → backlog/Phase 2+ | 8 (P-10, P-12, P-13, P-17, P-18, P-19, P-20, P-21) |
| Всего issues учтено | 24 / 24 |
