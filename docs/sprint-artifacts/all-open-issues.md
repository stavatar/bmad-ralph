# bmad-ralph -- Сводный трекер проблем

Дата: 2026-03-16 | Верификация против кода: 2026-03-16
Источники: 9 документов, 13 исследований (14 конкурентов, 30+ систем), 35 дефектов adversarial review, 19 замечаний критики, 9 issues wave 2, 3 файла fix-criticism
**Всего: 24 проблемы | 20 открытых | 3 закрытых (P-05, P-23, P-24) | 1 понижен P1→P2 (P-09)**
**Верификация: 9 проблем проверены против кода — 7 корректны, 1 уточнена+закрыта (P-05), 1 исправлена (P-10)**

---

## Исправлено в этой сессии

| # | Что исправлено | Коммит |
|---|---------------|--------|
| 1 | Orphaned review fixes: DirtyFiles + PreFlightCheck + commitOrphanedFixes | `9097ecd` |
| 2 | DirtyFiles TrimSpace -> TrimRight + remove min() builtin shadow | `655b1ef` |
| 3 | Findings chunking + DynamicChunkSize (базовое разбиение) | `7f95446`, `b81db6b` |
| 4 | Epic file caching + SmartMergeStatus (нет перегенерации при рестарте) | `dca1654` |
| 5 | Partial exit state preservation (state не удаляется при skip) | `a38ce6f` |
| 6 | Auto-distill pipeline: timeout 120->600, OutputJSON false, prompt "Do NOT write files" | `b252712` |
| 7 | ValidateDistillation criterion 2 и 3 ослаблены | `b252712` |
| 8 | AutoDistill backup restore + orphaned .bak recovery | `b252712` |
| 9 | clean=false findings=false -> treat as clean | `b252712` |
| 10 | Wave state waveResults recovery при resume | `b252712` |
| 11 | Ранняя валидация epic-plan (P-23) -- уже реализовано в plan/validate.go (9 проверок) | -- |
| 12 | Filtered findings=0 guard (P-24) -- исправлено в runner.go:1632-1645 | `b252712` |
| 13 | P-05: CurrentEpic устанавливается перед выполнением + SaveState до runner.Run | pending |

---

## Нерешённые проблемы

---

### Группа P0: Критические архитектурные проблемы

---

### P-01: Каскадный skip зависимых эпиков [P0] [S]

**Суть:** Когда эпик пропущен (skip/fail), зависимые от него эпики всё равно генерируются и выполняются "вслепую" -- Claude пишет код без базовой зависимости, тратя деньги на заведомо невалидный результат.

**Почему важно:** Самая опасная логическая дыра из критики (З-1): "semantic corruption pipeline". При каскаде из 4 эпиков теряется $5-15 на бесполезные сессии. Bazel, Airflow, Nx реализуют этот паттерн десятилетиями.

**Предлагаемое решение:** Добавить `skipSet map[string]bool` в `runInterleaved`. Перед генерацией волны фильтровать эпики: если зависимость в skipSet -- пропустить с маркером `"skipped-cascade"`. ~40 строк production, ~120 строк тестов.

**Архитектурные блокеры из adversarial review:**
- F1.1-D1 (HIGH): `waveFullyDone` не обрабатывает статус "skipped-cascade" -- при resume волна переисполняется
- F1.1-D2 (MEDIUM): Транзитивные зависимости не собираются автоматически (BFS/DFS по DAG нужен)
- F1.1-D3 (MEDIUM): Все эпики волны skipped -> пустой RunnerFn -> побочные эффекты
- F1.1-D4 (LOW): loadCachedWaveTasks не учитывает skipSet

**Источник:** Критика З-1, fix-criticism-dependency-scheduling.md (Вариант A), final-implementation-plan.md (1.1)
**Ссылки:**
- `docs/sprint-artifacts/criticism-full-review.md` (З-1, З-12)
- `docs/sprint-artifacts/fix-criticism-dependency-scheduling.md` (Вариант A)
- `docs/sprint-artifacts/fix-criticism-unified-plan.md` (Проблема 1)
- `docs/sprint-artifacts/final-implementation-plan.md` (пункт 1.1)
- `docs/sprint-artifacts/final-plan-review.md` (F1.1-D1..D4)
- `docs/sprint-artifacts/research-workflow-engines.md` (Airflow trigger rules, Bazel --keep_going, Nx fail-dependent)
**Статус:** Открыт, готов к реализации
**Зависимости:** нет

---

### P-02: BLOCKER marker -- structured exit signal [P0] [S]

**Суть:** Когда задача принципиально невыполнима (API не существует, зависимость несовместима), Claude продолжает retry в пустоту. Нет механизма для Claude сообщить оркестратору "это невозможно". Prompt instruction + Go-парсинг маркера `[BLOCKER: <причина>]` в output.

**Почему важно:** Structured exit signal -- открытое пространство в индустрии (ни один из 14 конкурентов не реализовал). Бесплатный сигнал через prompt instruction. При каскаде из 4 задач экономит $9 из $10.

**Предлагаемое решение:** Секция "Blocker Protocol" в execute.md, парсинг `[BLOCKER: ...]` в output. При обнаружении -- skip task вместо retry. ~30 строк production, ~80 строк тестов.

**Архитектурные блокеры из adversarial review:**
- F1.3-D1 (HIGH): Маркер парсится только в последней строке -- Claude может поставить его не в конце. Нужен regex `\[BLOCKER:\s*(.+?)\]` по всему output
- F1.3-D2 (MEDIUM): Нет вызова commitOrphanedFixes перед skip при BLOCKER
- F1.3-D3 (LOW): Конфликт приоритетов с clean=false/findings=false -- проверять BLOCKER до проверки findings

**Источник:** blocker-detection-research.md (Слой 3), reactive-replanning-design.md, final-implementation-plan.md (1.3)
**Ссылки:**
- `docs/sprint-artifacts/blocker-detection-research.md` (Часть IV -- Structured exit signal, P1)
- `docs/sprint-artifacts/reactive-replanning-design.md` (3.2 -- архитектура, BLOCKER маркер)
- `docs/sprint-artifacts/final-implementation-plan.md` (пункт 1.3)
- `docs/sprint-artifacts/final-plan-review.md` (F1.3-D1..D3)
- `docs/sprint-artifacts/research-commercial-agents.md` (Gap: structured infeasibility signal)
**Статус:** Открыт, готов к реализации
**Зависимости:** нет

---

### P-03: GenWave retry с exponential backoff [P0] [S]

**Суть:** Любая ошибка генерации волны (API timeout, rate limit) немедленно прерывает весь interleaved run. Execute -> Review имеет полный набор retry/backoff/gate, а GenerateWave -- ничего. Асимметрия error recovery.

**Почему важно:** Устраняет асимметрию error recovery (критика З-6). API timeouts при генерации -- частое событие, но одна ошибка убивает весь run. Composio доказал, что auto-retry CI failures с 84.6% success rate -- практичный паттерн.

**Предлагаемое решение:** Обернуть `genWave()` в retry loop (default 2 попытки) с exponential backoff. При исчерпании retry -- dispatch в R/S/A menu (interactive) или auto-skip (non-interactive). ~50 строк production, ~120 строк тестов.

**Архитектурные блокеры из adversarial review:**
- F1.2-D1 (MEDIUM): Нет различения retryable (API timeout) и non-retryable (validation error) ошибок genWave
- F1.2-D2 (LOW): Нет cap на exponential backoff -- при большом PlanMaxGenRetries ожидание неконтролируемо

**Источник:** Критика З-6, fix-criticism-quality-gates-recovery.md (P6-A), final-implementation-plan.md (1.2)
**Ссылки:**
- `docs/sprint-artifacts/criticism-full-review.md` (З-6)
- `docs/sprint-artifacts/fix-criticism-quality-gates-recovery.md` (Проблема 6)
- `docs/sprint-artifacts/fix-criticism-unified-plan.md` (Проблема 6)
- `docs/sprint-artifacts/final-implementation-plan.md` (пункт 1.2)
- `docs/sprint-artifacts/final-plan-review.md` (F1.2-D1..D2)
- `docs/sprint-artifacts/research-mass-orchestrators.md` (Composio CI retry, 84.6% success rate)
**Статус:** Открыт, готов к реализации
**Зависимости:** нет

---

### Группа P1: Важные системные изменения

---

### P-04: Трёхслойная blocker detection [P1] [L]

**Суть:** Комбинация трёх слоёв обнаружения невыполнимых задач: (1) behavioral -- git-level метрики (DiffStats, consecutive no-commit), (2) BLOCKER marker из P-02, (3) regex-based ClassifyFailure -- анализ новых записей LEARNINGS.md на паттерны блокеров с entity correlation.

**Почему важно:** OpenHands StuckDetector -- лучший в индустрии, но анализирует action/observation внутри сессии. Никто не анализирует git-level метрики. Amp Oracle делает micro-diagnostic через отдельный LLM call ($0.50+); regex-подход бесплатный и детерминированный. Экономия: $9 из $10 на каскаде из 4 задач.

**Предлагаемое решение:** Новый файл `runner/classify.go` с `ClassifyFailure()`, `blockerPatterns`, `extractEntities()`. Интеграция в runner.go после stuck detection. Config: `blocker_detection: false` (opt-in). ~120 строк production, ~200 строк тестов.

**Архитектурные блокеры из adversarial review:**
- F2.1-D1 (CRITICAL): ClassifyFailure привязан к stuck threshold -- при stuck_threshold=0 blocker detection мертва. Нужен отдельный trigger path
- F2.1-D2 (MEDIUM): DiffStats при no-commit = nil, а не zero -- Слой 1 behavioral не может проверить Added/Deleted
- F2.1-D3 (MEDIUM): False positive regex на общих фразах в LEARNINGS ("module not found" при transient network error)

**Источник:** blocker-detection-research.md, reactive-replanning-design.md, final-implementation-plan.md (2.1)
**Ссылки:**
- `docs/sprint-artifacts/blocker-detection-research.md` (Часть I -- 14 конкурентов, Часть IV -- рекомендации)
- `docs/sprint-artifacts/reactive-replanning-design.md` (3.3 -- компоненты ClassifyFailure, 4.1-4.3 -- entity correlation)
- `docs/sprint-artifacts/final-implementation-plan.md` (пункт 2.1)
- `docs/sprint-artifacts/final-plan-review.md` (F2.1-D1..D3)
- `docs/sprint-artifacts/research-academic-agents.md` (OpenHands StuckDetector -- 5 паттернов)
- `docs/sprint-artifacts/research-commercial-agents.md` (Devin confidence, Amp Oracle)
- `docs/sprint-artifacts/research-multi-agent-orchestrators.md` (Goosetown Witness, Deacon)
**Статус:** Открыт
**Зависимости:** P-02 (BLOCKER marker -- Слой 2)

---

### P-05: CurrentEpic не устанавливается при выполнении [P1] [M]

**Суть:** State уже сохраняется per-epic (`cmd/ralph/run.go:275`), однако поле `CurrentEpic` в EpicState никогда не устанавливается в ID текущего выполняемого эпика -- оно только сбрасывается в `""` после завершения (строка 274). При crash во время выполнения эпика невозможно определить, какой эпик прервался. ~~Ранее считалось что state сохраняется per-wave -- верификация (2026-03-16) показала что это per-epic.~~

**Почему важно:** При crash между `session.Execute()` и `SaveState()` завершённый-но-несохранённый эпик будет переисполнен. Temporal использует Saga с per-step compensations; Conductor трекает `[x]` на уровне subtask.

**Предлагаемое решение:** Установить `state.CurrentEpic = epicID` ПЕРЕД запуском эпика + SaveState до runner.Run, чтобы при crash recovery было ясно какой эпик прервался.

**Решение (2026-03-16):** `state.CurrentEpic = epicID` + `SaveState()` добавлены в `cmd/ralph/run.go` перед вызовом `runner.Run()`. После завершения эпика `CurrentEpic` сбрасывается в `""` (уже было). Блокер F2.2-D2 закрыт.

**Оставшиеся архитектурные блокеры:**
- F2.2-D1 (CRITICAL): runner.Run обрабатывает ВСЕ open задачи в sprint-tasks.md. Per-epic execution требует per-epic файлы или scope filter в runner. Масштаб рефакторинга недооценён — НЕ относится к P-05, это отдельная проблема per-epic scope
- ~~F2.2-D2 (HIGH): CurrentEpic не устанавливается ПЕРЕД выполнением эпика~~ — **ЗАКРЫТ**
- F2.2-D3 (MEDIUM): Оценка "~80 строк" занижена — НЕ относится к P-05, это оценка per-epic scope refactoring

**Источник:** Критика З-3, fix-criticism-replanning-checkpointing.md (Вариант A), fix-criticism-unified-plan.md (Проблема 3), final-implementation-plan.md (2.2)
**Ссылки:**
- `docs/sprint-artifacts/criticism-full-review.md` (З-3)
- `docs/sprint-artifacts/fix-criticism-replanning-checkpointing.md` (Проблема 3, Вариант A)
- `docs/sprint-artifacts/fix-criticism-unified-plan.md` (Проблема 3)
- `docs/sprint-artifacts/final-implementation-plan.md` (пункт 2.2)
- `docs/sprint-artifacts/final-plan-review.md` (F2.2-D1..D3)
- `docs/sprint-artifacts/research-workflow-engines.md` (Temporal Saga per-step compensations)
- `docs/sprint-artifacts/research-conductor-deep.md` (Conductor fcoury -- subtask `[x]` tracking)
**Статус:** Закрыт — исправлено в cmd/ralph/run.go (CurrentEpic + SaveState перед runner.Run)
**Зависимости:** P-01 (cascade skip -- per-epic skip logic)

---

### P-06: Tail replan -- пересборка хвоста плана [P1] [L]

**Суть:** Epic-plan генерируется один раз и не пересматривается. Если план неудачный -- система упрямо идёт по кривой дороге до конца. Нужен автоматический replan оставшихся эпиков по метрикам волны (>50% skipped, 2+ волны подряд пропущены).

**Почему важно:** Решает критику З-2 (frozen plan) -- вторую по важности проблему. LangGraph формализует паттерн Plan-and-Execute с Replanner node. Критик рекомендует Вариант 3 + 5 (З-16): "блокировка зависимых + пересборка хвоста". BabyAGI и Magentic-One используют аналогичные feedback loops.

**Предлагаемое решение:** `shouldReplan()` триггер-функция, `replanRemaining()`, новый промпт `replan.md`, пересчёт DAG и waves. Поле `ReplanCount int` в EpicState. Config: `PlanReplanThreshold: 0.5`, `PlanMaxReplans: 2`. ~100 строк production, ~150 строк тестов.

**Архитектурные блокеры из adversarial review:**
- F2.3-D1 (CRITICAL): `for waveIdx` цикл не может продолжить итерацию после replan с новыми waves -- нужен restructure: break + outer loop, или restart runInterleaved
- F2.3-D2 (HIGH): epicNumber не пересчитывается после replan -- новые эпики получат номер 0
- F2.3-D3 (HIGH): ReplanCount отсутствует в EpicState struct -- нужно добавить поле
- F2.3-D4 (MEDIUM): Старые cached epic-файлы с совпадающими ID могут быть переиспользованы после replan

**Источник:** Критика З-2, З-16, З-17, fix-criticism-replanning-checkpointing.md, fix-criticism-unified-plan.md (Проблема 2), final-implementation-plan.md (2.3)
**Ссылки:**
- `docs/sprint-artifacts/criticism-full-review.md` (З-2, З-16, З-17)
- `docs/sprint-artifacts/fix-criticism-replanning-checkpointing.md` (Проблема 2, Вариант A -- replan по метрикам)
- `docs/sprint-artifacts/fix-criticism-unified-plan.md` (Проблема 2)
- `docs/sprint-artifacts/final-implementation-plan.md` (пункт 2.3)
- `docs/sprint-artifacts/final-plan-review.md` (F2.3-D1..D4)
- `docs/sprint-artifacts/research-ai-frameworks.md` (LangGraph Plan-and-Execute + Replanner node)
- `docs/sprint-artifacts/research-mass-orchestrators.md` (BabyAGI, Magentic-One feedback loops)
- `docs/sprint-artifacts/adaptive-planning-research.md` (Augment Intent living spec, Zencoder spec anchoring)
**Статус:** Открыт
**Зависимости:** P-05 (per-epic state -- replan нуждается в точном списке completed)

---

### P-07: InjectSharedFileDeps -- разрешение конфликтов shared_files [P1] [M]

**Суть:** Два эпика с общими shared_files попадают в одну волну, выполняются одновременно и создают merge conflicts. Validation выдаёт warning, но не блокирует. shared_files -- чисто информационное поле, DAG строится только по depends_on.

**Почему важно:** Решает критику З-5 (shared_files не влияют на scheduling). Merge conflicts при выполнении -- потеря денег и прогресса. Augment Intent решает через живую спецификацию, но можно проще -- DAG injection.

**Предлагаемое решение:** `InjectSharedFileDeps(epics, dag)` -- автоматическое добавление implicit зависимостей. Конфликтующие эпики попадают в разные волны. `shared_files_overlap` повышается до `Fatal: true`. ~60 строк production, ~150 строк тестов.

**Архитектурные блокеры из adversarial review:**
- F2.4-D1 (MEDIUM): Path separator mismatch на Windows/WSL -- нужна нормализация через `filepath.ToSlash`
- F2.4-D2 (LOW): shared_files -- опциональное поле, часто пустое -- protection не работает без заполнения Claude

**Источник:** Критика З-5, fix-criticism-dependency-scheduling.md, fix-criticism-unified-plan.md (Проблема 5), final-implementation-plan.md (2.4)
**Ссылки:**
- `docs/sprint-artifacts/criticism-full-review.md` (З-5)
- `docs/sprint-artifacts/fix-criticism-dependency-scheduling.md` (shared_files scheduling)
- `docs/sprint-artifacts/fix-criticism-unified-plan.md` (Проблема 5)
- `docs/sprint-artifacts/final-implementation-plan.md` (пункт 2.4)
- `docs/sprint-artifacts/final-plan-review.md` (F2.4-D1..D2)
- `docs/sprint-artifacts/adaptive-planning-research.md` (Augment Intent -- living spec для conflict detection)
**Статус:** Открыт
**Зависимости:** нет (параллельно с P-04, P-05)

---

### P-08: verify_command -- объективный критерий успеха [P1] [S]

**Суть:** HEAD changed -- слабый критерий успеха: коммит не доказывает что тесты проходят, acceptance criteria закрыты, система не сломана. AI review субъективен, а executor запускает тесты только через "мягкий" промпт.

**Почему важно:** Решает критику З-4 (HEAD changed слабый), З-13 ("готово" = проверяемые условия), З-14 (модель -- плохой единственный судья). Zencoder Zenflow формализует RED/GREEN/VERIFY с hard gate на каждом шаге. Композитный сигнал "коммит + тесты + review" кратно надёжнее одного "HEAD changed".

**Предлагаемое решение:** Новое поле `verify_command` в config. Ralph запускает как subprocess после коммита, перед review. Пустая строка (default) = текущее поведение. Language-agnostic: `go test`, `npm test`, `cargo test`. ~60 строк production, ~100 строк тестов.

**Архитектурные блокеры из adversarial review:**
- F3.1-D1 (HIGH): Verify output не truncated -- sprint-tasks.md может раздуться при огромном test output
- F3.1-D2 (MEDIUM): Verify timeout * max_iterations = excessive wall time (5 * 300s = 25 мин)
- F3.1-D3 (LOW): Verify может создать dirty files (coverage artifacts)

**Источник:** Критика З-4, З-13, З-14, fix-criticism-quality-gates-recovery.md (P4-A), fix-criticism-unified-plan.md (Проблема 4), final-implementation-plan.md (3.1)
**Ссылки:**
- `docs/sprint-artifacts/criticism-full-review.md` (З-4, З-11, З-13, З-14)
- `docs/sprint-artifacts/fix-criticism-quality-gates-recovery.md` (Проблема 4, Вариант A -- verify_command)
- `docs/sprint-artifacts/fix-criticism-unified-plan.md` (Проблема 4)
- `docs/sprint-artifacts/final-implementation-plan.md` (пункт 3.1)
- `docs/sprint-artifacts/final-plan-review.md` (F3.1-D1..D3)
- `docs/sprint-artifacts/adaptive-planning-research.md` (Zencoder Zenflow RED/GREEN/VERIFY)
**Статус:** Открыт
**Зависимости:** нет

---

### P-09: Max turns недостаточно для fix-сессий [P2] [S]

**Суть:** При 5 review findings fix-сессия не укладывается в max_turns=10: нужно прочитать findings, применить 5 правок в разных файлах, прогнать тесты, закоммитить. Commit не происходит, следующие сессии видят old commit и early-exit.

**Почему важно:** Стоимость бага: ~$2.37 (5 пустых execute по $0.47). DynamicChunkSize частично решает через chunking, но не адаптирует max_turns.

**Предлагаемое решение:** Адаптивный max_turns: `base_turns + findings_count * 2`, или разбивать findings на порции по 2-3 на execute сессию (частично реализовано через chunking), или увеличить дефолтный max_turns до 15-20.

**Архитектурные блокеры:** нет
**Источник:** issues-wave2.md (W2-2), CLAUDE.md бэклог "Execute turns vs review findings"
**Ссылки:**
- `D:/Programs/projects/codeLearnPlatforrm/.ralph/issues-wave2.md` (W2-2)
- `CLAUDE.md` (бэклог "Execute turns vs review findings")
- `docs/sprint-artifacts/dynamic-chunk-research.md` (budget = max_turns - overhead, weighted chunk)
- `docs/sprint-artifacts/final-plan-review.md` (E.3 -- W2-2 не включён в план)
**Статус:** Открыт, частично смягчён через DynamicChunkSize. Понижен с P1 до P2 -- частично решено DynamicChunkSize
**Зависимости:** нет

---

### P-10: Wave regeneration ломает reconcile [P1] [S]

**Суть:** При повторном запуске `ralph plan --interleaved` для wave 2 GenerateWave может перегенерировать задачи с новыми task hash'ами. ReconcileOnStartup не может сопоставить старые коммиты `[task:abc123]` с новыми hash'ами. Задачи считаются невыполненными -- бесконечный loop.

**Почему важно:** Стоимость: ~$3.00 (перезапуск уже сделанных задач). Epic file caching (dca1654) смягчает проблему через hash-сравнение (EpicPlanHash + CompletedHash).

**Уточнение (верификация 2026-03-16):** ~~Ранее считалось что `--force` обходит кеш~~ -- на самом деле `--force` (флаг `cmd/ralph/plan.go:31`) обходит ТОЛЬКО size warning (`checkSizeGuard`), а не кеширование. Кеш управляется hash-сравнением в `loadCachedWaveTasks` и обновляется автоматически при изменении epic-plan или списка completed. Проблема перегенерации возникает только при реальном изменении содержимого плана.

**Предлагаемое решение:** Дополнительная проверка: если файл `epic-N-{id}.md` уже существует И sprint-tasks.md содержит задачи для этого эпика -- skip generation. Частично решено через caching (кеш по хешу epic-plan + completed).

**Архитектурные блокеры:** нет
**Источник:** issues-wave2.md (W2-3)
**Ссылки:**
- `D:/Programs/projects/codeLearnPlatforrm/.ralph/issues-wave2.md` (W2-3)
- Коммит `dca1654` (epic file caching -- частичное решение)
**Статус:** Открыт, частично смягчён кешированием
**Зависимости:** нет

---

### Группа P2: Улучшения эффективности и наблюдаемости

---

### P-11: Resume на stuck задачах -- чистый waste [P2] [S]

**Суть:** После каждого execute (даже no-commit) runner запускает resume/extract сессию ($0.26 каждая). На stuck задачах с 5+ попытками это 5 x $0.26 = $1.30 впустую -- resume пытается извлечь learnings из сессии которая ничего не сделала.

**Почему важно:** Стоимость: ~$2.31 за 9 resume сессий в wave 2. Легко исправить: guard `if consecutiveNoCommit > 0 { skip resume }`. Adversarial review (пункт E.2) также отмечает: "Plan НЕ включает fix для этого."

**Предлагаемое решение:** Не запускать resume если execute не произвёл коммита (no_commit). Guard в runner.go перед вызовом ResumeExtractFn.

**Архитектурные блокеры:** нет
**Источник:** issues-wave2.md (W2-4), final-plan-review.md (E.2)
**Ссылки:**
- `D:/Programs/projects/codeLearnPlatforrm/.ralph/issues-wave2.md` (W2-4)
- `docs/sprint-artifacts/final-plan-review.md` (E.2 -- план НЕ включает fix для этого)
**Статус:** Открыт
**Зависимости:** нет

---

### P-12: Четырёхуровневая классификация сессий [P2] [M]

**Суть:** Вместо бинарного success/fail классифицировать Claude-сессии в 4 уровня: live (clean exit + тесты), partial (exit + findings), dead (crash/timeout), unrecoverable (repeated failures). Разный retry budget для каждого класса.

**Почему важно:** Composio реализует 4-level recovery. Ralph не различает "Claude crash" от "задача невыполнима" -- обе ситуации получают одинаковый retry. Graduated escalation (retry -> retry+reduce -> skip) вместо бинарного retry/stop.

**Предлагаемое решение:** `ClassifySession(exitErr, output, diffStats, retryCount) SessionClass` в runner/classify.go. Использовать для выбора стратегии retry. ~80 строк production, ~120 строк тестов.

**Архитектурные блокеры из adversarial review:**
- F3.2-D1 (MEDIUM): "partial" class определяется findings, которые неизвестны на уровне execute classification -- нужно разделить ClassifyExecuteSession и ClassifyReviewCycle
- F3.2-D2 (LOW): Exit code 0 + no commit -- неоднозначная классификация

**Источник:** final-implementation-plan.md (3.2), final-plan-review.md (F3.2)
**Ссылки:**
- `docs/sprint-artifacts/final-implementation-plan.md` (пункт 3.2)
- `docs/sprint-artifacts/final-plan-review.md` (F3.2-D1..D2)
- `docs/sprint-artifacts/research-composio-deep.md` (recovery/validator.ts -- 4-level: live/dead/partial/unrecoverable)
- `docs/sprint-artifacts/research-mass-orchestrators.md` (Composio 4-level classification)
**Статус:** Открыт
**Зависимости:** P-04 (blocker detection -- unrecoverable class)

---

### P-13: Fallback prompt strategy [P2] [S]

**Суть:** При повторном failure на 3+ retry автоматически изменить стратегию: снизить reasoning level (high -> medium), упростить prompt (убрать learnings), добавить hint "попробуй кардинально другой подход".

**Почему важно:** Ruflo реализует fallback через `fallbackAgentId`. AutoCodeRover использует stratified fallback: 3 уровня поиска. RepairAgent имеет FSM с backtracking. У нас один агент, но можно менять "личность" через prompt variation.

**Предлагаемое решение:** Логика выбора prompt strategy в runner.go на основе retry count. Reasoning level через CLAUDE_CODE_EFFORT_LEVEL env. ~40 строк production, ~60 строк тестов.

**Архитектурные блокеры из adversarial review:**
- F3.3-D1 (MEDIUM): Упрощённый prompt может потерять BLOCKER instruction из execute.md
- F3.3-D2 (LOW): Fallback state scope (per-task vs global) не определён

**Источник:** final-implementation-plan.md (3.3), final-plan-review.md (F3.3)
**Ссылки:**
- `docs/sprint-artifacts/final-implementation-plan.md` (пункт 3.3)
- `docs/sprint-artifacts/final-plan-review.md` (F3.3-D1..D2)
- `docs/sprint-artifacts/research-ruflo-deep.md` (fallbackAgentId -- fallback на другого агента)
- `docs/sprint-artifacts/research-academic-agents.md` (AutoCodeRover stratified fallback, RepairAgent FSM с backtracking)
**Статус:** Открыт
**Зависимости:** P-12 (session classification определяет когда переключать стратегию)

---

### P-14: Blocker file persistence + cascade в runner.Run [P2] [S]

**Суть:** Персистентный файл `.ralph/blockers.json` с entity-based cascade skip для standalone `ralph run` (не только interleaved). При обнаружении blocker -- записать entity ("prisma", "auth"). Следующие задачи с entity в описании автоматически пропускаются.

**Почему важно:** Дополняет P-01 (cascade skip в interleaved) аналогичной логикой для standalone. Если первая из 4 prisma-задач заблокирована, оставшиеся 3 не выполняются ($4.50 экономии).

**Предлагаемое решение:** `WriteBlocker()`, `ReadBlockers()`, `FilterBlockedTasks()` в runner/classify.go. Проверка blockers перед запуском каждой задачи. ~60 строк production, ~80 строк тестов.

**Архитектурные блокеры из adversarial review:**
- F3.4-D1 (MEDIUM): Entity matching через `strings.Contains` слишком broad ("auth" -> "authenticate", "author")
- F3.4-D2 (LOW): Нет механизма clear/reset blockers.json

**Источник:** reactive-replanning-design.md (3.3-B, 3.3-C), final-implementation-plan.md (3.4)
**Ссылки:**
- `docs/sprint-artifacts/reactive-replanning-design.md` (3.3-B -- BlockerFile .ralph/blockers.json, 3.3-C -- CascadeSkipCheck)
- `docs/sprint-artifacts/final-implementation-plan.md` (пункт 3.4)
- `docs/sprint-artifacts/final-plan-review.md` (F3.4-D1..D2)
**Статус:** Открыт
**Зависимости:** P-04 (ClassifyFailure)

---

### P-15: Review дороже и дольше execute в 4x [P2] [S]

**Суть:** Средняя review сессия: $0.99, 352s (5 sub-agents, sonnet). Средняя execute: $0.35, 83s. Review использует 5 sub-agents параллельно -- итого дороже execute.

**Почему важно:** Review = $7.89 (47 мин), Execute = $6.65 (26 мин) за wave 2. Оптимизация review может сэкономить 30-50% стоимости.

**Предлагаемое решение:** Варианты: (1) уменьшить sub-agents с 5 до 3 (quality + AC + test), (2) использовать haiku для review-light (< 5 файлов, < 50 строк diff), (3) пропускать review для тривиальных задач (1 файл, < 20 строк).

**Архитектурные блокеры:** нет
**Источник:** issues-wave2.md (W2-6)
**Ссылки:**
- `D:/Programs/projects/codeLearnPlatforrm/.ralph/issues-wave2.md` (W2-6)
- `D:/Programs/projects/codeLearnPlatforrm/.ralph/wave2-analysis.md` (метрики: Review=$7.89/47мин, Execute=$6.65/26мин)
**Статус:** Открыт (design question)
**Зависимости:** нет

---

### P-16: Review session no-output [P2] [S]

**Суть:** Review сессия иногда завершается без output: `review session produced no output`. Retry (до 3 попыток) обычно помогает.

**Почему важно:** Стоимость: ~$0.88 за пустую review сессию. Нечастый баг, но стоит отследить.

**Предлагаемое решение:** Мониторинг частоты. Если участится -- возможно sub-agents timeout или context overflow при большом diff. Вероятное решение: лимит на размер diff для review.

**Архитектурные блокеры:** нет
**Источник:** issues-wave2.md (W2-5)
**Ссылки:**
- `D:/Programs/projects/codeLearnPlatforrm/.ralph/issues-wave2.md` (W2-5)
- `D:/Programs/projects/codeLearnPlatforrm/.ralph/wave2-analysis.md` (частота: 1 из ~10 review сессий)
**Статус:** Открыт (мониторинг)
**Зависимости:** нет

---

### Группа P3: Улучшения на будущее (R&D)

---

### P-17: NDI checkpoints [P3] [S]

**Суть:** Перед каждой execute-сессией сохранять snapshot ключевых файлов (sprint-tasks.md, LEARNINGS.md) в `.ralph/checkpoints/<task-hash>/`. При crash -- новая сессия видит что уже сделано.

**Почему важно:** Gastown (Steve Yegge) формализовал NDI (Nondeterministic Idempotence) как ключевую концепцию: путь агента хаотичен, но результат идемпотентен. Ralph уже частично реализует NDI через `ReconcileOnStartup`, но без explicit checkpoint.

**Предлагаемое решение:** `SaveCheckpoint()`, `LoadCheckpoint()` в runner/checkpoint.go. ~50 строк production, ~80 строк тестов.

**Архитектурные блокеры из adversarial review:**
- F3.5-D1 (LOW): Checkpoint directory может расти неограниченно
- F3.5-D2 (LOW): Checkpoint + auto-distill конфликт -- recovery восстановит pre-distill LEARNINGS

**Источник:** final-implementation-plan.md (3.5), final-plan-review.md (F3.5)
**Ссылки:**
- `docs/sprint-artifacts/final-implementation-plan.md` (пункт 3.5)
- `docs/sprint-artifacts/final-plan-review.md` (F3.5-D1..D2)
- `docs/sprint-artifacts/research-gastown-deep.md` (NDI -- Nondeterministic Idempotence, checkpoint + Witness)
- `docs/sprint-artifacts/research-ai-frameworks.md` (LangGraph checkpoint/resume)
**Статус:** Открыт
**Зависимости:** нет

---

### P-18: Формальные инварианты и validation contract [P3] [S]

**Суть:** Нет формально записанных инвариантов. Примеры нужных: (1) зависимый эпик НЕ МОЖЕТ исполняться при skipped dependency, (2) задача НЕ МОЖЕТ быть done без verify_command, (3) волна НЕ МОЖЕТ начаться без завершения предыдущей.

**Почему важно:** Решает критику З-8 (нет явных инвариантов), З-12 ("система успешно продолжает после смыслового нарушения"), З-15 (формальное правило блокировки пометки done). Temporal использует deterministic replay -- отклонение = NonDeterministicError.

**Предлагаемое решение:** `ValidateWaveInvariants(state, waveEpics, skipSet)` в plan/validate.go. Error return (НЕ panic!), caller сохраняет state перед exit. ~40 строк production, ~80 строк тестов.

**Архитектурные блокеры из adversarial review:**
- F3.6-D1 (HIGH): План предлагает panic -- anti-pattern в production. Нужен error return
- F3.6-D2 (MEDIUM): Инвариант 3 конфликтует с resume logic -- нужен exception для resumeWave > 0
- F3.6-D3 (LOW): Определение "волна завершена" не формализовано для cascade-skip

**Источник:** Критика З-8, З-12, З-15, final-implementation-plan.md (3.6), final-plan-review.md (F3.6)
**Ссылки:**
- `docs/sprint-artifacts/criticism-full-review.md` (З-8, З-11, З-12, З-13, З-15)
- `docs/sprint-artifacts/final-implementation-plan.md` (пункт 3.6)
- `docs/sprint-artifacts/final-plan-review.md` (F3.6-D1..D3)
- `docs/sprint-artifacts/research-workflow-engines.md` (Temporal deterministic replay -- NonDeterministicError)
**Статус:** Открыт
**Зависимости:** P-01 (cascade skip), P-08 (verify_command)

---

### P-19: Micro-diagnostic -- дешёвый LLM call для анализа failure [P3] [M]

**Суть:** При обнаружении stuck -- запуск короткой Haiku-сессии ($0.01) для анализа output. Prompt: "Задача невыполнима? Причина? Варианты: BLOCKER / RETRY_WITH_CHANGES / SKIP". Amp Oracle стоит $0.50+; наш вариант в 50 раз дешевле.

**Почему важно:** Исследование blocker-detection-research.md (Рекомендация P1) отмечает: "Никто не использует дешёвый LLM call (Haiku-class) для анализа output -- это пробел в индустрии". Самая инновационная и дешёвая рекомендация из исследований. Adversarial review (E.1) отмечает: "Plan отказался от самой инновационной рекомендации".

**Предлагаемое решение:** Новая функция `RunMicroDiagnostic()` -- короткая Claude session с Haiku для анализа failure output. Парсинг structured response. ~80 строк production.

**Архитектурные блокеры:** Зависимость от доступности дешёвой модели (haiku). Определение формата structured response.
**Источник:** blocker-detection-research.md (P1), final-plan-review.md (E.1)
**Ссылки:**
- `docs/sprint-artifacts/blocker-detection-research.md` (Часть IV, рекомендация P1 -- micro-diagnostic)
- `docs/sprint-artifacts/final-plan-review.md` (E.1 -- план отказался от самой инновационной рекомендации)
- `docs/sprint-artifacts/research-commercial-agents.md` (Amp Oracle -- $0.50+ за LLM diagnostic)
**Статус:** Открыт (R&D)
**Зависимости:** P-04 (blocker detection -- micro-diagnostic как дополнительный слой)

---

### P-20: Формальный контракт для task output [P3] [S]

**Суть:** Нет жёсткой схемы: что именно обязана вернуть генерация, как это валидируется до runner.Run, что происходит при поломанной структуре. mergeWaveContent может передать мусор runner'у.

**Почему важно:** Решает критику З-9. Без валидации output генерации runner может получить невалидные данные.

**Предлагаемое решение:** Определить формальную схему output для каждой фазы генерации. Валидация содержимого до передачи в runner.

**Архитектурные блокеры:** нет
**Источник:** Критика З-9
**Ссылки:**
- `docs/sprint-artifacts/criticism-full-review.md` (З-9)
- `docs/sprint-artifacts/final-plan-review.md` (E.4 -- план не добавляет валидацию output)
**Статус:** Открыт
**Зависимости:** нет

---

### P-21: Обнаружение runtime-несовместимостей между эпиками [P3] [M]

**Суть:** Нет механизма обнаружения: эпик A изменил интерфейс, от которого зависит B (не через explicit dependency). Два эпика изменили одну структуру данных несовместимо. Breaking change в shared utility.

**Почему важно:** Решает критику З-19 (критичная серьёзность). verify_command (P-08) частично решает (`go test` обнаружит broken imports), но только если тесты покрывают inter-epic зависимости.

**Предлагаемое решение:** Между волнами: как минимум `go build` и `go test` (через verify_command), плюс сверка изменённых файлов с предположениями следующих эпиков.

**Архитектурные блокеры:** Language-specific проверки трудно сделать language-agnostic.
**Источник:** Критика З-19
**Ссылки:**
- `docs/sprint-artifacts/criticism-full-review.md` (З-19)
- `docs/sprint-artifacts/final-plan-review.md` (E.5 -- verify_command частично решает через `go test`)
- `docs/sprint-artifacts/research-workflow-engines.md` (inter-step verification между волнами)
**Статус:** Открыт
**Зависимости:** P-08 (verify_command как базовый механизм проверки)

---

### P-22: LEARNINGS не используются для структурных решений [P3] [S]

**Суть:** LEARNINGS обновляются между волнами, но frozen plan не учитывает новые знания. Tail replan (P-06) решает частично, но trigger основан на метриках (>50% skipped), а не на содержимом LEARNINGS.

**Почему важно:** Решает критику З-18. Ценные runtime-инсайты пропадают при планировании.

**Предлагаемое решение:** Интегрировать содержимое LEARNINGS в триггеры replanning. Если LEARNINGS содержит блокирующую информацию (blocker patterns из P-04) -- инициировать replan даже при низком проценте skipped.

**Архитектурные блокеры:** нет
**Источник:** Критика З-18
**Ссылки:**
- `docs/sprint-artifacts/criticism-full-review.md` (З-18)
- `docs/sprint-artifacts/final-plan-review.md` (E.6 -- LEARNINGS не используются для структурных решений)
- `docs/sprint-artifacts/reactive-replanning-design.md` (LEARNINGS как источник blocker signals)
**Статус:** Открыт
**Зависимости:** P-06 (tail replan)

---

### P-23: Ранняя валидация epic-plan [P3] [XS]

**Суть:** Часть логических ошибок (unknown dependency, cycle) отложена до следующей фазы. Критик предлагает ловить как можно раньше -- на фазе парсинга epic-plan.

**Почему важно:** Критика З-10 (мелочь). Проверить, все ли ошибки ловятся в validate.go на фазе парсинга.

**Предлагаемое решение:** Audit существующего validate.go -- убедиться что все логические проверки происходят до построения DAG.

**Архитектурные блокеры:** нет
**Источник:** Критика З-10
**Ссылки:**
- `docs/sprint-artifacts/criticism-full-review.md` (З-10 -- ранняя валидация epic-plan)
**Статус:** Закрыт -- уже реализовано в plan/validate.go (9 проверок)
**Зависимости:** нет

---

### P-24: Filtered findings = 0 запускает execute [P3] [XS]

**Суть:** Когда runner фильтрует findings до 0 (бюджет исчерпан или все ниже порога), он всё равно запускает следующий execute-цикл. Executor видит findings в review-findings.md и застревает.

**Почему важно:** Упомянуто в CLAUDE.md бэклог. Логическая ошибка: если after_filter=0 -- принять как clean, не стартовать execute.

**Предлагаемое решение:** Guard в runner.go: если после progressive filtering `len(findings) == 0` -- treat as clean, clear findings file, break. Частично решено коммитом `b252712`.

**Архитектурные блокеры:** нет
**Источник:** CLAUDE.md бэклог
**Ссылки:**
- `CLAUDE.md` (бэклог "Filtered findings = 0 -> execute")
- Коммит `b252712` (частичное решение: clean=false findings=false -> treat as clean)
**Статус:** Закрыт -- исправлено в runner.go:1632-1645 (коммит b252712)
**Зависимости:** нет

---

## Архитектурные вопросы для обсуждения

### Вопрос 1: Per-epic execution -- как реализовать?

Adversarial review выявил CRITICAL дефект F2.2-D1: runner.Run обрабатывает ВСЕ open задачи в sprint-tasks.md. Per-epic execution требует одного из решений:
- **(a)** Per-epic sprint-tasks.md файлы -- вызывать runner.Run для каждого файла
- **(b)** Scope filter в runner.Execute -- добавить фильтрацию задач по epic-ID
- **(c)** Отложить per-epic и жить с wave-level recovery (текущее поведение + улучшенный reconcile)

**Рекомендация adversarial review:** вариант (a) или (b). Вариант (c) -- если нет времени.
**Влияет на:** P-05, P-06

### Вопрос 2: Tail replan -- как перезапустить wave loop?

Adversarial review выявил CRITICAL дефект F2.3-D1: `for waveIdx` цикл не может продолжить итерацию после replan с новыми waves. Варианты:
- **(a)** Outer retry loop: break из inner for, outer loop пересоберёт
- **(b)** Restart runInterleaved: recursive call с обновлённым state
- **(c)** Заменить for-range на for-index с dynamic len(waves)

**Рекомендация adversarial review:** вариант (a) или (c).
**Влияет на:** P-06

### Вопрос 3: Micro-diagnostic -- стоит ли реализовывать?

Исследование рекомендует как P1, но план осознанно исключил. Аргументы за: самая инновационная, $0.01 за call, пробел в индустрии. Аргументы против: дополнительная зависимость от haiku, complexity prompt'а, нестабильность structured response.

**Влияет на:** P-19

---

## Порядок реализации (граф зависимостей)

```
Фаза 1 -- Quick Wins (параллельно, 1-2 дня):

  P-01 (cascade skip) ─────────┐
  P-02 (BLOCKER marker) ───────┤  (все три независимы)
  P-03 (GenWave retry) ────────┘

Фаза 2 -- Core Improvements (3-5 дней):

  P-07 (shared_files deps) ────── независим, можно параллельно с остальными
  P-08 (verify_command) ───────── независим
  P-11 (resume skip при stuck) ── независим, quick fix

  P-04 (blocker detection) ────── зависит от P-02
  P-05 (per-epic state) ──────── зависит от P-01
  P-10 (wave regen fix) ──────── независим

Фаза 3 -- Advanced (5-10 дней):

  P-06 (tail replan) ─────────── зависит от P-05
  P-12 (4-level classification) ─ зависит от P-04
  P-13 (fallback prompt) ──────── зависит от P-12
  P-14 (blocker persistence) ──── зависит от P-04

Фаза 4 -- R&D (по мере необходимости):

  P-09 (adaptive max_turns) ───── понижен до P2, частично решено DynamicChunkSize
  P-15 (review optimization) ──── независим
  P-16 (review no-output) ─────── мониторинг
  P-17 (NDI checkpoints) ──────── независим
  P-18 (formal invariants) ────── зависит от P-01, P-08
  P-19 (micro-diagnostic) ─────── зависит от P-04
  P-20 (task output contract) ─── независим
  P-21 (runtime compatibility) ── зависит от P-08
  P-22 (LEARNINGS -> replan) ──── зависит от P-06
  P-23 (early validation) ─────── ЗАКРЫТ (реализовано в plan/validate.go)
  P-24 (filtered=0 guard) ─────── ЗАКРЫТ (b252712, runner.go:1632-1645)
```

---

## Сводная таблица

| # | Проблема | P | Сложность | Источник | Зависимости | Статус |
|---|----------|---|-----------|----------|-------------|--------|
| P-01 | Каскадный skip зависимых эпиков | P0 | S | Критика З-1, fix-deps, plan 1.1 | -- | Открыт |
| P-02 | BLOCKER marker в execute | P0 | S | Research, plan 1.3 | -- | Открыт |
| P-03 | GenWave retry + backoff | P0 | S | Критика З-6, fix-gates, plan 1.2 | -- | Открыт |
| P-04 | Трёхслойная blocker detection | P1 | L | Research, reactive design, plan 2.1 | P-02 | Открыт |
| P-05 | CurrentEpic не устанавливается при выполнении | P1 | M | Критика З-3, fix-checkpoint, plan 2.2 | P-01 | Закрыт (run.go: CurrentEpic + SaveState) |
| P-06 | Tail replan | P1 | L | Критика З-2/З-16/З-17, plan 2.3 | P-05 | Открыт |
| P-07 | InjectSharedFileDeps | P1 | M | Критика З-5, fix-deps, plan 2.4 | -- | Открыт |
| P-08 | verify_command | P1 | S | Критика З-4/З-13/З-14, fix-gates, plan 3.1 | -- | Открыт |
| P-09 | Max turns для fix-сессий | P2 | S | Wave2 W2-2, CLAUDE.md | -- | Открыт (понижен с P1, частично решено DynamicChunkSize) |
| P-10 | Wave regeneration (hash mismatch) | P1 | S | Wave2 W2-3 | -- | Частично (--force не влияет на кеш) |
| P-11 | Resume skip при stuck | P2 | S | Wave2 W2-4, review E.2 | -- | Открыт |
| P-12 | 4-level classification | P2 | M | Plan 3.2 | P-04 | Открыт |
| P-13 | Fallback prompt strategy | P2 | S | Plan 3.3 | P-12 | Открыт |
| P-14 | Blocker persistence (runner.Run) | P2 | S | Reactive design, plan 3.4 | P-04 | Открыт |
| P-15 | Review cost optimization | P2 | S | Wave2 W2-6 | -- | Открыт |
| P-16 | Review no-output | P2 | S | Wave2 W2-5 | -- | Мониторинг |
| P-17 | NDI checkpoints | P3 | S | Plan 3.5 | -- | Открыт |
| P-18 | Формальные инварианты | P3 | S | Критика З-8/З-12/З-15, plan 3.6 | P-01, P-08 | Открыт |
| P-19 | Micro-diagnostic (Haiku) | P3 | M | Research P1, review E.1 | P-04 | R&D |
| P-20 | Task output contract | P3 | S | Критика З-9 | -- | Открыт |
| P-21 | Runtime-несовместимости | P3 | M | Критика З-19 | P-08 | Открыт |
| P-22 | LEARNINGS -> replan trigger | P3 | S | Критика З-18 | P-06 | Открыт |
| P-23 | Ранняя валидация epic-plan | P3 | XS | Критика З-10 | -- | Закрыт (реализовано в plan/validate.go) |
| P-24 | Filtered findings=0 guard | P3 | XS | CLAUDE.md бэклог | -- | Закрыт (b252712, runner.go:1632-1645) |

**Итого: 24 проблемы (20 открытых + 3 закрытых + 1 понижен): 3 P0, 5 P1, 7 P2, 6 P3 (3 closed: P-05, P-23, P-24)**

---

## Связь проблем с adversarial дефектами

| Дефект | Серьёзность | Проблема |
|--------|-------------|----------|
| F2.1-D1 | CRITICAL | P-04 (blocker detection) |
| F2.2-D1 | CRITICAL | P-05 (per-epic state) |
| F2.3-D1 | CRITICAL | P-06 (tail replan) |
| F1.1-D1 | HIGH | P-01 (cascade skip) |
| F1.3-D1 | HIGH | P-02 (BLOCKER marker) |
| F2.2-D2 | HIGH | P-05 (per-epic state) |
| F2.3-D2 | HIGH | P-06 (tail replan) |
| F2.3-D3 | HIGH | P-06 (tail replan) |
| F3.1-D1 | HIGH | P-08 (verify_command) |
| F3.6-D1 | HIGH | P-18 (формальные инварианты) |
| 14x MEDIUM | MEDIUM | Распределены по P-01..P-18 |
| 10x LOW | LOW | Распределены по P-01..P-18 |

**Всего из adversarial review: 3 CRITICAL, 8 HIGH, 14 MEDIUM, 10 LOW = 35 дефектов**

---

## Связь проблем с замечаниями критики

| Замечание | Серьёзность | Проблема |
|-----------|-------------|----------|
| З-1: Skip нарушает dependency | Критично | P-01 |
| З-2: Frozen plan | Критично | P-06 |
| З-3: Wave-level atomicity | Важно | P-05 |
| З-4: HEAD changed слабый | Важно | P-08 |
| З-5: shared_files scheduling | Важно | P-07 |
| З-6: Асимметрия error recovery | Важно | P-03 |
| З-7: Partial exit state | Важно | ИСПРАВЛЕНО (a38ce6f) |
| З-8: Нет инвариантов | Важно | P-18 |
| З-9: Нет контракта output | Важно | P-20 |
| З-10: Ранняя валидация | Мелочь | P-23 (ЗАКРЫТ) |
| З-11: Definition of done | Важно | P-08, P-18 |
| З-12: "Успешно продолжает" | Критично | P-01, P-18 |
| З-13: "Готово" = проверяемые условия | Важно | P-08 |
| З-14: Модель плохой судья | Важно | P-08 |
| З-15: Правило блокировки done | Важно | P-18 |
| З-16: Шесть вариантов replanning | Критично | P-06 |
| З-17: State schema для replan | Важно | P-06 |
| З-18: LEARNINGS не используются | Важно | P-22 |
| З-19: Runtime-несовместимости | Критично | P-21 |

---

## Связь проблем с wave 2 issues

| Issue | Приоритет | Проблема |
|-------|-----------|----------|
| W2-1: Orphaned fixes | P0 | ИСПРАВЛЕНО (9097ecd) |
| W2-2: Max turns | P1 | P-09 |
| W2-3: Wave regeneration | P1 | P-10 |
| W2-4: Resume на stuck | P2 | P-11 |
| W2-5: Review no-output | P2 | P-16 |
| W2-6: Review cost 4x | P2 | P-15 |
| W2-7: Auto-distill | РЕШЕНО | ИСПРАВЛЕНО (b252712) |
| W2-8: clean=false findings=false | РЕШЕНО | ИСПРАВЛЕНО (b252712) |
| W2-9: Wave state resume | РЕШЕНО | ИСПРАВЛЕНО (b252712) |

---

## Верификация против кода (2026-03-16)

9 проблем проверены через анализ исходного кода (Serena + Explore agents):

| Issue | Вердикт | Ключевые находки |
|-------|---------|-----------------|
| P-01 | **Корректен** | `runInterleaved` не проверяет зависимости skipped эпиков. `completedEpics` не обновляется при skip (goto waveEnd пропускает строки 747-749) |
| P-02 | **Корректен** | 0 вхождений "BLOCKER" в Go/промптах. Нет парсинга в runner.go, нет Blocker Protocol в execute.md |
| P-03 | **Корректен** | Execute: exponential backoff `1<<n` (runner.go:1408-1430). GenWave: `if genErr != nil { return }` (plan.go:689) — мгновенный fatal |
| P-05 | **Уточнён → Закрыт** | State сохраняется per-epic (run.go:275), НЕ per-wave. `CurrentEpic` теперь устанавливается + SaveState перед runner.Run |
| P-07 | **Корректен** | DAG строится только из `depends_on` (epic.go:69-72). shared_files — только validation warning (validate.go:150-177) |
| P-08 | **Корректен** | Нет `VerifyCommand` в Config. Единственный критерий успеха: `headAfter != cycleStartSHA` |
| P-10 | **Исправлен** | `--force` обходит ТОЛЬКО size warning (`checkSizeGuard`), а не кеширование. Кеш управляется EpicPlanHash + CompletedHash |
| P-11 | **Корректен** | `ResumeExtractFn` вызывается безусловно (runner.go:1424) без guard на `retryReason` |
| P-24 | **Корректен** | Guard `if len(rr.Findings) == 0 { break }` подтверждён в runner.go:1632-1645 |

---

## Кластерный анализ проблем (2026-03-16)

### Кластеры корневых причин

**Кластер A: "DAG игнорируется в runtime"** → P-01, P-07, P-18, P-21
DAG используется только для группировки в волны, а runtime-оркестрация зависимости игнорирует. Нет enforcement что зависимый эпик не запускается при skipped dependency, shared_files не влияют на scheduling, инварианты не формализованы, breaking changes не обнаруживаются.

**Кластер B: "Нет понимания 'почему задача не получилась'"** → P-02, P-04, P-12, P-13, P-14, P-19
Система не умеет классифицировать причину неудачи. Всё — одинаковый retry. Нет structured exit signal от Claude, нет автоматического определения blocker, бинарный success/fail вместо градации, нет выбора стратегии retry, нет persistence blocker entity.

**Кластер C: "Frozen plan"** → P-06, P-22
Epic-plan генерируется один раз и не пересматривается. LEARNINGS и метрики не влияют на оставшийся план.

**Кластер D: "Нет объективной верификации"** → P-08, P-21
Единственный критерий успеха — HEAD changed. Нет запуска тестов, нет проверки компиляции. P-21 — та же verify_command между волнами.

**Кластер E: "Асимметрия error recovery"** → P-03, P-11
Execute имеет полный retry+backoff+gate, GenWave — мгновенный fatal, Resume — безусловный запуск.

**Кластер F: "Review не адаптируется к масштабу"** → P-09, P-15, P-16
5 sub-agents для тривиальных задач, max_turns не учитывает findings count, context overflow при большом diff.

**Независимые:** P-10 (hash stability, частично решён), P-17 (NDI checkpoints, R&D), P-20 (output contract)

### Каскады исправлений (fix A → упрощает B)

```
P-02 (BLOCKER marker) ──→ P-04 (3-layer detection) ──→ P-12 (4-level classification) ──→ P-13 (fallback strategy)
                                                    ├──→ P-14 (blocker persistence)
                                                    └──→ P-19 (micro-diagnostic)

P-01 (cascade skip)    ──→ P-18 (формальные инварианты — skipSet = 1 строка проверки)
                       └──→ P-07 (InjectSharedFileDeps — новые deps подхватываются skipSet)

P-08 (verify_command)  ──→ P-21 (runtime-несовместимости — та же функция между волнами)

P-06 (tail replan)     ──→ P-22 (LEARNINGS → replan — доп. trigger для shouldReplan())
```

### Архитектурные вопросы (обновлено 2026-03-17)

**ВАЖНО:** Q1 (failure classification), Q2 (DAG enforcement), Q3 (replanning), Q4 (verify_command), Q6 (micro-diagnostic) **объединены в один вопрос** — это неразрывная система "обнаружение проблем + реакция + адаптация плана". Cascade skip — безусловный фундамент для всех вариантов.

#### Ключевые находки из ресёрча (30+ систем, 14 конкурентов)

- **Ни один конкурент** не комбинирует: failure diagnosis + cascade skip + tail replan
- Детерминистические слои (behavioral, BLOCKER marker, regex) дёшевы, но **не умеют рассуждать** — знают ЧТО сломалось, но не ПОЧЕМУ план надо менять и КАК
- LLM-вызовы умеют рассуждать, но стоят денег и могут галлюцинировать
- verify_command — **фундамент** (без объективного теста всё на слабых сигналах "HEAD changed")
- Haiku: используется как diagnostic (Step 0) и rewrite (Step 2) в единой лестнице. Модель настраиваемая через `diagnostic_model`/`rewrite_model`
- Task rewrite через Haiku **принят** как Step 2 лестницы (ранее отвергнут как "micro-replan через execute.md" — теперь отдельная дешёвая сессия)
- Living Plan **отвергнут** — overengineering для single-user CLI
- Claude следует ЗАДАЧЕ, не LEARNINGS (R-4) — LEARNINGS = контекст для rewriter/replanner

#### Безусловный фундамент (во ВСЕХ вариантах)

1. **Cascade skip** — epic failed/skipped → все транзитивно зависимые auto-skip через BFS по DAG
2. **verify_command** — объективный тест (`go test`, `npm test`) после коммита, перед review
3. **GenWave retry** — exponential backoff для генерации волн (устраняет асимметрию error recovery)
4. **BLOCKER marker** — prompt instruction в execute.md + regex парсинг `[BLOCKER: reason]` (бесплатный бонус, ненадёжен сам по себе)

#### Решение: Cascade skip → автоматический rewrite/regen через единую лестницу

Cascade skip = **временное состояние**. Ни одна задача не пропускается навсегда (R-2).

При любом stuck/spinning/exhausted → единая лестница эскалации (Steps 0-5) автоматически пытается исправить задачу через rewrite → epic regen → tail replan. Нет порога ">50%" — реагируем на каждый случай. См. "ПРИНЯТОЕ РЕШЕНИЕ" ниже.

---

### ПРИНЯТОЕ РЕШЕНИЕ: Единая эскалационная лестница (2026-03-17)

**Статус:** APPROVED WITH CHANGES (верификация: verification-3trigger-design.md)

#### Принцип: одна лестница, три точки входа

Единая цепочка эскалации от дешёвого к дорогому. Три триггера — не отдельные системы, а **точки входа** в ту же лестницу:

```
Step 0: Haiku diagnostic ($0.02) — "continue / rewrite / add prerequisite"
  ↓
Step 1: Error injection ($0) — verify_command errors в prompt, 2 retry
  ↓
Step 2: Haiku rewrite ($0.05) — переписать задачу, reset counters, retry
  ↓  (если после rewrite опять stuck → пропустить Step 1, сразу Step 3: M-2)
Step 3: Epic regen ($0.30) — перегенерировать оставшиеся задачи эпика
  ↓
Step 4: Tail replan ($0.50-1.00) — перегенерировать ВСЕ оставшиеся волны
  ↓
Step 5: Cascade skip (temporary) + лог диагностики для человека
```

**Быстрый путь:** BLOCKER marker → сразу Step 3 (M-3), минуя Steps 1-2.

#### Три триггера = три точки входа

| Триггер | Определение | Точка входа |
|---------|------------|-------------|
| **STUCK** | progressFiles() не меняются 3 итерации. Claude ничего не делает. | Step 1 (Error injection) |
| **SPINNING** | Все review-циклы исчерпаны (max_review_iterations=6), dirty files менялись, но задача не завершилась. Задача описана неправильно. | Step 2 (Haiku rewrite) |
| **EXHAUSTED** | Все 3 execute-попытки (max_iterations=3) в одном review-цикле исчерпаны без коммита. Claude работал (dirty files менялись), но не смог завершить ни одну попытку. | Step 0 (Haiku diagnostic) |

#### Обязательные изменения (M-1..M-5 из верификации)

- **M-1:** "continue" из Step 0 = сброс executeAttempts + 1 доп. review cycle. Max 1 continue на задачу.
- **M-2:** После Step 2 (rewrite), повторный stuck → сразу Step 3 (пропуск Step 1). Флаг `wasRewritten`.
- **M-3:** BLOCKER marker → быстрый путь сразу в Step 3 (epic regen).
- **M-4:** Truncate verify_command output до 2000 символов.
- **M-5:** Wave loop restructure для Step 4 (tail replan) — outer/inner loop pattern.

#### Настраиваемые модели

```yaml
diagnostic_model: "claude-haiku-4-5"    # Step 0: diagnostic
rewrite_model: "claude-haiku-4-5"       # Step 2: task rewrite
regen_model: "claude-sonnet-4-6"        # Steps 3-4: epic/plan regen
```

#### Контекст для каждого шага

| Шаг | Получает |
|-----|---------|
| Step 0 (diagnostic) | Task description + verify errors + LEARNINGS + file tree |
| Step 1 (error injection) | verify_command output (truncated 2000 chars) |
| Step 2 (rewrite) | Task + verify errors + LEARNINGS + file tree |
| Step 3 (epic regen) | Epic desc + completed tasks + failed tasks + errors + LEARNINGS |
| Step 4 (tail replan) | Epic-plan + completed epics + failed + LEARNINGS + code state |

#### Ключевые находки из верификации

- STUCK и EXHAUSTED **взаимно исключают** друг друга (dirty files либо менялись, либо нет)
- Step 3 (epic regen) **НЕ требует restructure** wave loop — runner.Run перечитывает sprint-tasks.md каждую итерацию
- Без verify_command лестница работает, но значительно менее эффективна
- Cascade skip = **временное состояние** до replan (R-2: ни одна задача не пропускается навсегда)

#### Реализация

| Фаза | Что | LOC | Дни |
|------|-----|-----|-----|
| Phase 1 | Foundation (F-1..F-5) + С-1,С-2,С-4 + Steps 1-2 (error injection + Haiku rewrite) | ~550 | 10-12 |
| Phase 2 | Step 0 (diagnostic) + Step 3 (epic regen) + Step 4 (tail replan) + M-1..M-5 | ~350 | 7-10 |
| Phase 3 | Tiered review (С-5) + Reference patching (proactive) + Rollback | ~200 | 5-7 |
| **Итого** | | **~1100** | **22-29** |

---

### Полная карта issues → решения (ФИНАЛЬНАЯ)

| Issue | Решение | Фаза | Статус |
|-------|---------|------|--------|
| P-01 | F-1: Cascade skip (BFS по DAG, temporary) | Phase 1 | ✅ Foundation |
| P-02 | F-4: BLOCKER marker + M-3 быстрый путь в Step 3 | Phase 1 | ✅ Foundation |
| P-03 | F-3: GenWave retry + backoff | Phase 1 | ✅ Foundation |
| P-04 | F-5 + С-1: progressFiles() + stuck_threshold=3 + С-4 crash detection | Phase 1 | ✅ Foundation |
| P-05 | Закрыт (CurrentEpic fix) | — | ✅ Done |
| P-06 | Steps 2-4: Haiku rewrite → Epic regen → Tail replan (автоматический) | Phase 1-2 | ✅ Решён |
| P-07 | Growth backlog (sequential execution = no conflicts сейчас) | Growth | Backlog |
| P-08 | F-2: verify_command (фундамент для всей лестницы) | Phase 1 | ✅ Foundation |
| P-09 | С-5: Tiered review (light для мелких дифов) | Phase 3 | Phase 3 |
| P-10 | Частично решено кешированием + epic regen при необходимости | Phase 2 | Backlog |
| P-11 | С-2: Skip resume при stuck | Phase 1 | ✅ Решён |
| P-12 | 3 триггера (STUCK/SPINNING/EXHAUSTED) заменяют 4-level classification | Phase 1-2 | ✅ Заменён |
| P-13 | Step 2 (Haiku rewrite) заменяет fallback prompt strategy | Phase 1 | ✅ Заменён |
| P-14 | Entity cascade через LEARNINGS контекст в Steps 2-4 | Phase 2 | Phase 2 |
| P-15 | С-5: Tiered review | Phase 3 | Phase 3 |
| P-16 | С-5: Гарантированный review output | Phase 3 | Phase 3 |
| P-17 | F-5 (dirty files сохраняются) снижает потребность | — | Backlog |
| P-18 | М-2, M-3 (флаги wasRewritten, BLOCKER fast path) = частичные инварианты | Phase 2 | Phase 2 |
| P-19 | Step 0 (Haiku diagnostic) заменяет micro-diagnostic | Phase 2 | ✅ Заменён |
| P-20 | Нет реальных проблем | — | Backlog |
| P-21 | verify_command (F-2) между волнами | Phase 2 | Phase 2 |
| P-22 | LEARNINGS как контекст для Steps 2-4 | Phase 1 | ✅ Решён |
| P-23 | Закрыт (plan/validate.go) | — | ✅ Done |
| P-24 | Закрыт (runner.go guard) | — | ✅ Done |

**Итого: 10 решено/заменено, 3 закрыто ранее, 5 в Phase 2-3, 3 в Growth/Backlog, 3 уже done = 24/24 учтены**
