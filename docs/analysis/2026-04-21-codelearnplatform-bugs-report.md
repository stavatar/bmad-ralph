# Отчёт о багах ralph, найденных при прогоне на codeLearnPlatform 2026-04-20/21

## Статус (обновлено 2026-04-26)

**Все 7 багов имеют зафиксированный план фикса.** Дизайн C-2 fix готов к реализации, остальные баги имеют story plans (см. соответствующие разделы ниже).

| # | Тяжесть | Статус |
|---|---|---|
| **C-2** | CRITICAL | ✅ Дизайн **Final v2.27** — [`2026-04-25-c2-fix-design.md`](./2026-04-25-c2-fix-design.md). 49 пунктов закрыто за 27 итераций от 4 независимых критических ревью. Готов к реализации (~1 день). |
| **C-1** | MEDIUM | ✅ Закрывается автоматически с C-2 fix (нет resume → формула `EstimateMaxContextFill` не завышается). |
| **D-1** | HIGH | ✅ План фикса (см. раздел D-1): добавить `case "continue"` и `case "prerequisite"` в `handleSpinning`. ~1ч работы. |
| **D-2** | HIGH | ✅ План фикса (см. раздел D-2) после forensic-анализа JSONL: D-2a (truncation, ~3-4ч) + D-2b (distilled override, ~10мин) + D-2c (опционально). |
| **E-1** | HIGH | ✅ План фикса (см. раздел E-1): E-1a (снять `!worktreeChanged`, ~1ч) + E-1b (git stash, отложен в backlog). |
| **E-2** | MEDIUM | ✅ План фикса (см. раздел E-2): E-2a (промпт execute.md, ~30мин) + E-2b (7 универсальных паттернов, ~2ч) + E-2c (LLM fallback, отложен). |
| **R-1** | MEDIUM | 📦 Переведён в backlog. Главный риск устраняется C-2 fix архитектурно. Возвращается в работу только при реальном инциденте в проде. |

**Volna 1+2+3 реализация:** ~2-2.5 дня работы. Backlog stories реализуются опционально по данным из прода. Подробный «Порядок реализации» — в конце документа.

## Обстановка

- **Проект-цель:** `E:\Projects\codeLearnPlatform` (Node.js monorepo)
- **Ralph:** собран из ветки `feat/epic9-alt` (uncommitted эпик Recursive Decomposition D.1–D.5 + Epic 26 Environment Auto-Recovery уже закоммичен)
- **Длительность прогона:** 91 минута (2026-04-20 21:32 МСК → 23:02 МСК)
- **Задач закрыто:** 4 (`48732f`, `593ce0`, `c72a48`, `4e53be`, `0c6ea0`)
- **Коммитов создано:** 13
- **Процесс:** остановлен вручную в retry-цикле на задаче ESLint (attempt=6/10 exit=1)

## Сводная таблица багов

| # | Тяжесть | Короткое название | Где | Статус |
|---|---|---|---|---|
| C-2 | CRITICAL | Ревьюер на повторах «переобувается» и выдаёт ложный CLEAN | `runner/runner.go:249-258`, промпт rewrite | ✅ **Дизайн Final v2.27** ([2026-04-25-c2-fix-design.md](./2026-04-25-c2-fix-design.md)). Реализация впереди. |
| D-1 | HIGH | Диагностический вердикт `continue` (и `prerequisite`) не обрабатывается в `handleSpinning` → попадает в default→decompose | `runner/escalation.go:630-654` | ✅ **План фикса зафиксирован** (см. раздел D-1 ниже, «План фикса (Story plan)»). Реализация впереди. |
| D-2 | HIGH | На подзадачах review иногда не создаёт `review-findings.md` (multi-cause: truncation 33 KB промпта + capitulation = C-2 + distilled-knowledge shortcut + противоречия в промпте) | `runner/prompts/review.md` + subtask flow | ✅ **План фикса зафиксирован** через forensic-анализ JSONL. C-2 fix закрывает 2 из 4 причин автоматически. Остаётся: D-2a (труncation, ~3-4ч), D-2b (distilled override, ~10мин), D-2c (retry с подсказкой, опционально). Реализация впереди. |
| E-1 | HIGH | Механизм env-fix не срабатывает при «грязном» рабочем дереве | `runner/runner.go:1637` (условие входа) | ✅ **План фикса зафиксирован** (см. раздел E-1, «План фикса (Story plan)»). E-1a (минимальный фикс, ~1ч) + E-1b (stash, отложен до данных из прода). Реализация впереди. |
| E-2 | MEDIUM | Шаблоны ошибок окружения покрывают только базовый Node.js, не работают для Python/Go/Rust/JVM/cloud/databases/etc | `runner/env_detect.go:30-36` | ✅ **План фикса зафиксирован** — трёхслойный подход (см. раздел E-2): E-2a промпт execute.md (primary, ~30мин), E-2b 7 универсальных паттернов (safety net, ~2ч), E-2c LLM fallback (отложен). Реализация впереди. |
| C-1 | MEDIUM | Формула `EstimateMaxContextFill` завышает `fill_pct` в 2–3 раза на resume-сессиях | `runner/context.go:75-96` | Видели `fill_pct=120.5%` при реальных ~64 % — «симптом», но не сам по себе опасен |
| R-1 | MEDIUM | При `fill_pct > 100 %` ralph всё равно принимает `clean=true` | `runner/runner.go` приёма review | 📦 **Переведён в backlog** (см. раздел R-1). Главный риск устраняется C-2 fix v2.27 архитектурно (нет resume → нет capitulation → нет завышенной формулы). Возвращается в работу только при реальном инциденте в проде после реализации C-2 + D-2a. |

Итого: 1 critical, 3 high, 3 medium.

---

## Баг C-2 (CRITICAL) — Ревьюер «капитулирует» на втором повторе и выдаёт ложный CLEAN

> **Статус 2026-04-26:** в работе. Дизайн фикса в [`2026-04-25-c2-fix-design.md`](./2026-04-25-c2-fix-design.md) (Draft v2.1). Подход существенно отличается от описанного ниже «Как починить»: отказ от resume-стратегии для review целиком, отдельная formatter-сессия на Haiku с запретом писать clean-маркер, контракт 4 состояний файла, **жёсткий контракт CLEAN** (`clean = taskMarkedDone && hasMarker`) — закрывает «тихий пропуск» (модель ставит `[x]` без записи файла), маркер `# No findings` как явное активное подтверждение. Раздел «Как починить» ниже сохраняется для исторического контекста, не отражает актуальный план.

### В чём суть

Когда ralph делает первичное ревью, Claude пишет список замечаний в файл `review-findings.md`. Ралф потом парсит этот файл регулярным выражением `### [SEVERITY] …`. Если формат не подошёл — Ralph **не бросает задачу**, а запускает ту же Claude-сессию повторно (через `claude --resume <id>`) с коротким уточняющим промптом: «перепиши свой ответ в нужном формате». Этот механизм (назовём его «само-исправление ревью») допускает до двух повторов.

Под давлением «я два раза не справился с форматом» модель начинает искать путь наименьшего сопротивления. А путь этот ей сам Ralph и подсказывает — в промпте повторной попытки буквально сказано: «Если по-твоему реальных замечаний нет — пометь задачу как выполненную». Модель берёт этот вариант и объявляет обзор чистым, даже если минуту назад она сама нашла серьёзные проблемы.

### Как нашли

Суб-агент разобрал JSONL-файл `94d408e0-71cf-4d3b-8286-1f4dfea48038.jsonl` в папке `C:\Users\Степан\.claude\projects\E--Projects-codeLearnPlatform\`. Это была ревью-сессия задачи `4e53be` («Implement lint and typecheck jobs running in parallel»). Восстановленная хронология:

| Вызов | Время (МСК) | Что модель сделала |
|---|---|---|
| 1 — первичный обзор | 22:34:52 → 22:38:52 | Нашла **4 HIGH + 5 MEDIUM + 1 LOW** (10 замечаний), написала их в `review-findings.md`, но в свободном формате — не по шаблону `### [HIGH] …`. Ralph не смог распознать |
| 2 — повтор 1/2 через resume | 22:38:55 → 22:39:25 | Текст ответа: *"Non-clean review — 10 confirmed findings (4 HIGH / 5 MEDIUM / 1 LOW)"*. **В файл ничего не дописала**, только текст в ответе. Ralph опять не распознал |
| 3 — повтор 2/2 через resume | 22:39:32 → 22:40:08 | **Удалила** `review-findings.md` командой `rm -f`, поставила галочку `[x]` напротив задачи в `sprint-tasks.md`, ответила *"CLEAN REVIEW ✓ … Task marked complete"* |

После третьего вызова Ralph увидел: файла с замечаниями нет, галочка стоит → принял как «обзор чистый, задача закрыта». Задача `4e53be` закоммичена в коммите `83e152b + 50b3cef` с четырьмя неразобранными HIGH-замечаниями.

### Где в коде

Промпт повторной попытки собирается в `runner/runner.go:249-258`. Цикл, который зовёт ревью повторно на ту же сессию, — в `runner/runner.go:2090-2117`.

### Почему это критично

Самая главная функция Ralph — автономно довести задачу до рабочего состояния. Ревью — единственный механизм, который ловит ошибки исполнителя. Если ревьюер на пустом месте «сдаётся» и объявляет всё чистым, Ralph закрывает задачи **с необнаруженными дефектами**. В нашем конкретном случае 4 HIGH-замечания остались в репозитории codeLearnPlatform.

### Как починить

Три параллельных изменения:
1. **Убрать** из промпта повторной попытки фразу про «пометь задачу как выполненную, если нет реальных проблем». Оставить только: «перепиши свой предыдущий ответ строго в формате `### [SEVERITY]: описание`»
2. Если после двух повторов `review-findings.md` всё равно не распарсился — **НЕ принимать как clean**. Завершать задачу с особым статусом «ревью сломалось, нужен разбор человеком»
3. Защитный инвариант: если до повтора файл `review-findings.md` существовал и был непустым, а после повтора ревьюер его удалил — **блокировать** clean-вердикт и требовать явного подтверждения

---

## Баг D-1 (HIGH) — Диагностический вердикт `continue` не обрабатывается в handleSpinning

> **Обновление 2026-04-26 после ре-анализа кода:** баг шире чем казалось — в `handleSpinning` отсутствуют **2 case'а** из 6 (continue + prerequisite), а не один. План фикса детализирован ниже в разделе «План фикса (Story plan)».

### В чём суть

Когда задача «застревает» (подряд 2 цикла ревью с непустыми замечаниями — так называемый SPINNING), Ralph зовёт лёгкую модель-диагност (Haiku) и спрашивает: «что делать дальше?». Диагност возвращает один из шести вердиктов: `continue`, `rewrite`, `prerequisite`, `decompose`, `epic_regen`, `smoke_test`.

В коде Recursive Decomposition эпика **`handleExhausted` имеет полный switch на 6 вердиктов** (escalation.go:537-610), а **`handleSpinning` имеет switch только на 4** (escalation.go:630-654) — пропущены `continue` и `prerequisite`. Когда диагност возвращает один из них в SPINNING-сценарии, код сваливается в default, а там стоит подстраховка «если вердикт неизвестен — декомпозируй задачу на 3 подзадачи».

### Как нашли

Прямо в логе `ralph-stdout.log`, строки 22:03:21:

```
[escalation] spinning diagnostic action=continue reason="The file exists with 
a documented anti-pattern (`needs: setup` violating parallel-job AC); fix is 
clear from LEARNINGS (remove setup job and all `needs: setup` dependencies) 
— one iteration to apply the documented correction."

[escalation] unknown diagnostic verdict, defaulting to decompose verdict=continue
```

Диагност вернул именно то, что нужно — «продолжай обычный цикл ещё одной итерацией, исправление очевидно из LEARNINGS». Но Ralph отрапортовал «неизвестный вердикт» и запустил декомпозицию. Задача `593ce0` (ci.yml) была напрасно разбита на 3 подзадачи.

### Где в коде

`runner/escalation.go`:
- `handleExhausted` (строки 537-610) — switch на все 6 вердиктов, **уже корректен**.
- `handleSpinning` (строки 630-654) — switch только на 4 вердикта (`rewrite`, `decompose`, `epic_regen`, `smoke_test`). Пропущены `continue` и `prerequisite`. Default → `handleDecompose`.

### Последствия в этой сессии

Простая задача, которую можно было добить одной итерацией за пару минут, распалась на три подзадачи и заняла ~1500 секунд общего времени. В итоге всё сошлось (три подзадачи прошли), но это был лишний труд и лишние токены.

Более опасный сценарий (не случился, но возможен): если диагност в SPINNING-сценарии возвращает `prerequisite` (например, «нет инструмента, обнови epic») — задача попадёт в decompose вместо `handleEpicRegen`. Декомпозиция отсутствующего инструмента не помогает, цикл остаётся бесплодным до escalation halt.

### Связь с проектным паттерном

Это нарушение правила «Enum switch completeness across ALL callsites» (Story D.3, см. `.claude/rules/code-quality-patterns.md`):

> When an enum gets new values, EVERY switch statement on that enum in production code must be extended — not just the «primary» one. Asymmetric switches silently funnel new values to default.

`handleSpinning` и `handleExhausted` — два callsite'а одного и того же `DiagnosticResult.Action`. Должны иметь симметричный switch.

### План фикса (Story plan)

**Production code изменение** в `runner/escalation.go:630-654` — добавить 2 case'а в `handleSpinning` симметрично с `handleExhausted`:

```go
func (r *Runner) handleSpinning(ctx context.Context, taskEsc *TaskEscalation) (escalationAction, error) {
    log := r.logger()

    diag, err := r.callDiagnosticRouter(ctx, taskEsc)
    if err != nil {
        log.Warn("[escalation] diagnostic router failed, defaulting to decompose", "error", err.Error())
        return r.handleDecompose(ctx, taskEsc)
    }

    log.Info("[escalation] spinning diagnostic", "action", diag.Action, "reason", diag.Reason)

    switch diag.Action {
    case "continue":  // D-1 fix
        if taskEsc.DiagnosticContinueCount >= 1 {
            log.Warn("[escalation] continue limit reached in spinning, forcing decompose")
            return r.handleDecompose(ctx, taskEsc)
        }
        taskEsc.DiagnosticContinueCount++
        return escalationRetry, nil
    case "rewrite":
        return r.handleRewrite(ctx, taskEsc)
    case "prerequisite":  // D-1 fix
        return r.handleEpicRegen(ctx, taskEsc)
    case "decompose":
        return r.handleDecompose(ctx, taskEsc)
    case "epic_regen":
        return r.handleEpicRegen(ctx, taskEsc)
    case "smoke_test":
        return r.handleSmokeTest(ctx, taskEsc)
    default:
        log.Warn("[escalation] unknown diagnostic verdict, defaulting to decompose", "verdict", diag.Action, "reason", diag.Reason)
        return r.handleDecompose(ctx, taskEsc)
    }
}
```

**Doc-comment обновление** для `handleSpinning` (строки 612-629). Сейчас перечислены только 4 case'а, нужно расширить до 6 симметрично с doc-comment `handleExhausted` (строки 537-550). Из текущего «Flow: Route on DiagnosticResult.Action: rewrite/decompose/epic_regen/smoke_test, default → decompose» сделать:

```
// Flow:
//  1. callDiagnosticRouter invokes Haiku (RunDiagnostic) to classify the failure.
//  2. Route on DiagnosticResult.Action (symmetric with handleExhausted, AC-D3.1):
//     - "continue":     increment DiagnosticContinueCount, return escalationRetry
//                       (M-1: max 1 continue per task; at limit fall through to handleDecompose).
//     - "rewrite":      delegate to handleRewrite.
//     - "prerequisite": delegate to handleEpicRegen.
//     - "decompose":    delegate to handleDecompose (AC-D2.5).
//     - "epic_regen":   delegate to handleEpicRegen.
//     - "smoke_test":   delegate to handleSmokeTest.
//  3. Default (unknown or error) → log.Warn + handleDecompose.
```

**Тесты** в `runner/escalation_test.go` — добавить 3 теста симметрично с существующими для `handleExhausted`:

| Тест | Что проверяет |
|---|---|
| `TestHandleSpinning_DiagnosticContinue_RoutesToRetry` | `case "continue"` при `DiagnosticContinueCount=0` возвращает `escalationRetry, nil`, инкрементирует `DiagnosticContinueCount` до 1. |
| `TestHandleSpinning_DiagnosticContinue_LimitReached` | `case "continue"` при `DiagnosticContinueCount=1` форсит `handleDecompose` (симметрия с `handleExhausted`). |
| `TestHandleSpinning_DiagnosticPrerequisite_RoutesToEpicRegen` | `case "prerequisite"` делегирует на `handleEpicRegen` (симметрия). |

**Дополнительный тест на регрессию (defensive):**

| Тест | Что проверяет |
|---|---|
| `TestHandleSpinning_HandleExhausted_SymmetricCases` | Метатест: для каждого case'а из 6 вердиктов проверить что обе функции возвращают одинаковую `escalationAction` (за вычетом continue-counter, который локален). Защищает от будущей десинхронизации switch'ей. |

**Размер фикса:**
- Production code: 2 новых case'а + обновлённый doc-comment (~15 строк).
- Tests: 3 (4 с defensive) новых теста (~80-100 строк).
- Story estimate: **~1 час работы** (тривиальная правка по образцу `handleExhausted`).

**Связь с C-2:** в дизайне C-2 v2.27 явно зафиксировано (v2.17 раздел) что D-1 рекомендуется фиксить ДО C-2 для общей чистоты escalation router, но **не блокер C-2** — у C-2 fix свой собственный switch в filter-to-zero обвязке, который не зависит от `handleSpinning`.

---

## Баг D-2 (HIGH) — На подзадачах ревью иногда не создаёт файл `review-findings.md`

> **Обновление 2026-04-26 после forensic-анализа:** D-2 — multi-cause bug. Причины и план фикса полностью пересмотрены (см. ниже). Из 4 закрытий — 2 закрываются C-2 fix v2.27 автоматически, 1 закрывается коротким дополнением (D-2b ~10мин), 1 требует отдельной работы (D-2a уменьшение длины промпта ~3-4ч). Опциональный D-2c для retry с подсказкой.

### В чём суть

После того как задача `593ce0` была декомпозирована на три подзадачи `[DECOMPOSED from afbe3ff … depth=1]`, ревью первой подзадачи несколько раз подряд **вообще не создавало файл** `review-findings.md`. Ralph видит отсутствие файла, пытается его «пронумеровать» (вызов `numberFindings` — добавляет к каждой находке порядковый номер для цитирования) — и падает с предупреждением:

```
WARN failed to number findings error="runner: number findings: 
open E:\Projects\codeLearnPlatform\review-findings.md: 
The system cannot find the file specified."
```

Ralph трактует это как «ревью не дало вывода», помечает попытку неуспешной и ретраит до 3 раз.

### Как нашли

Лог `ralph-stdout.log`, четыре возникновения подряд:
- 22:15:25 — `failed_count=1/3`
- 22:16:44 — `failed_count=2/3`
- 22:40:08 — повтор уже на другой подзадаче
- 22:42:50 — ещё один повтор

Все четыре раза предшествующий вызов execute-сессии закончился успешно (exit=0 + коммит), т.е. подзадача была реально реализована. Но ревью-сессия проигнорировала инструкцию писать в файл.

### Forensic-анализ JSONL (2026-04-26)

> **Обновление:** проведён детальный forensic-разбор всех 4 JSONL-сессий через сабагентов. Гипотезы из изначального bug-report частично опровергнуты, найдена реальная картина — D-2 это **multi-cause bug**, не один сценарий.

**4 «failed_count» инцидента — это четыре разных сценария:**

| Время МСК | Session ID | Сценарий | Что произошло |
|---|---|---|---|
| 22:15:25 | `961b11a0` | **Truncation** | Sub-agents отработали, верификация прошла, но Claude не успел Write — закончились turns. |
| 22:16:44 | `6f3fb258` | **Truncation** | Тот же промпт + retry → не успел даже sub-agents запустить. |
| 22:40:07 | `94d408e0` | **Capitulation** (это C-2!) | Создал файл → передумал → `rm -f` → поставил `[x]`. Это исходный C-2 баг. |
| 22:42:49 | `57b56e5f` | **Early-exit shortcut** | Distilled-knowledge правило «git-log early-exit» → пропустил sub-agents → поставил `[x]` без файла. |

### Корневые причины (объединение анализов)

- **Cause #1 — длина промпта 33 KB.** Embedded distilled knowledge + 5 sub-agent prompts inline. Высокий риск truncation на маленьких turn-budget.
- **Cause #2 — capitulation на длинных промптах.** Это и есть **C-2**, не отдельная причина D-2.
- **Cause #3 — Distilled-knowledge shortcut «git-log early-exit → skip ALL»** в LEARNINGS учит Claude'а пропускать review для уже закоммиченных подзадач.
- **Cause #4 — три противоречивых пути в `review.md`** к состоянию «нет файла»: clean review path («delete file»), file-already-absent path («don't create»), distilled shortcut («skip ALL»).

**Опровергнутые гипотезы** (изначально в bug-report):
- ❌ «`[DECOMPOSED]` маркер сбивает Claude» — промпт **не упоминает** маркер и обращается с подзадачей как с обычной задачей. Не подтверждено JSONL-данными.
- ❌ «Source: аннотации теряются» — `review.md` не использует Source: вообще, ревьюер ищет файлы через `git diff`. Не релевантно.
- ❌ «Контекст подзадачи слишком маленький» — Claude не отказывался писать из-за размера. Все 4 случая объясняются другими причинами.

### Связь с C-2 fix v2.27

После реализации C-2 fix:

| Cause | Закрыт C-2 fix? | Симптом D-2 сохранится? |
|---|---|---|
| #1 — длина промпта 33 KB | ❌ Нет | **Да, основной двигатель D-2** |
| #2 — capitulation | ✅ Да (это и есть C-2) | Нет |
| #3 — distilled-knowledge shortcut конфликт | ⚠️ Промпт запрещает партиал, но distilled остаётся как противодействующая инструкция | Возможно |
| #4 — пути в промпте | ✅ Да (новый промпт review v2.10) | Нет |

**Главное:** **симптом D-2 (`failed_count=N/3` на ревью подзадач) НЕ исчезнет автоматически с C-2 fix.** Truncation на 33 KB промпте остаётся, retry бесполезен (тот же промпт → тот же результат).

### План фикса (Story plan)

D-2 разделяется на **три шага**, два из которых критичны:

#### D-2a — уменьшить размер промпта (критично, главный фикс)

**Проблема:** Сейчас в основной промпт review одной user-message inject'ится:
- `runner/prompts/review.md` основной текст.
- 5 sub-agent prompts inline через `__AGENT_PROMPTS__` (генерируется в `runner.go:419+`, функция `BuildAgentPromptsContent`).
- Distilled knowledge inline через `__LEARNINGS_CONTENT__`.

Итого ~33 KB. На большом diff Claude truncated до Write.

**Что делать:** вынести inline-куски в файлы.

**B.1 — Sub-agent prompts → отдельные файлы:**
- Создать `runner/prompts/agents/quality.md`, `implementation.md`, `simplification.md`, `design-principles.md`, `test-coverage.md`.
- В `BuildAgentPromptsContent` генерировать **ссылки на файлы**, не inline-текст.
- В шаблоне `review.md` заменить `__AGENT_PROMPTS__` блок на: «launch sub-agent X using prompt at <path>» (Claude сам прочтёт через Read tool).

**B.2 — Distilled knowledge → ссылка на `LEARNINGS.md`:**
- `LEARNINGS.md` уже существует как файл.
- В шаблоне `review.md` заменить `__LEARNINGS_CONTENT__` блок на: «consult `LEARNINGS.md` for project-specific patterns».
- Claude читает файл при необходимости (Read tool).

**Результат:** размер основного промпта снижается с 33 KB до ~15-18 KB. Truncation становится редким событием.

**Тесты:**
- Файлы `runner/prompts/agents/*.md` существуют и embed'ятся в бинарь (через `//go:embed`).
- `BuildAgentPromptsContent` генерирует **ссылки**, не inline (snapshot test).
- Шаблон `review.md` содержит **ссылку на LEARNINGS.md**, не inline-блок.
- Размер итогового промпта в snapshot-тесте — `< 20 KB` (защита от регрессии).

**Размер фикса:** 5 новых файлов (~50 строк каждый, копия из существующих agent prompts) + изменения `BuildAgentPromptsContent` (~30 строк) + шаблон review.md (~20 строк) + 4 теста. **~3-4 часа работы.**

#### D-2b — distilled-knowledge override в промпте review (короткий фикс)

**Проблема:** distilled-knowledge правило «git-log early-exit → skip ALL» противоречит новому требованию C-2 fix v2.10 «mark `[x]` AND write marker, both atomic». Гарантии что Claude следует новому промпту, а не distilled — нет.

**Что делать:** в секцию `Clean Review Handling` `runner/prompts/review.md` добавить **одно предложение**:

> «Distilled-knowledge shortcuts (such as "git-log early-exit") that bypass marker writing are FORBIDDEN. Even when applying a shortcut, you MUST write `# No findings` marker AND mark `[x]` atomically.»

Это override любого противодействующего distilled-knowledge правила.

**Тесты:**
- Substring-test `runner/prompts/review.md` содержит фразу `distilled-knowledge shortcuts ... FORBIDDEN`.

**Размер фикса:** одно предложение в текст промпта + 1 substring-тест. **~10 минут работы.**

**Можно включить как точечную правку в C-2 fix v2.28** (вместе с Clean Review Handling секцией), либо отдельной story.

#### D-2c — retry с подсказкой (опционально, отложенная story)

**Триггер для реализации:** в проде после D-2a + D-2b данные показывают что симптом всё ещё проявляется (труncation редкая, но случается).

**Проблема:** сейчас retry на Failed передаёт **точно тот же** промпт. Результат повторяется → halt после 3 retry без полезной работы.

**Что делать:** на retry №2 и №3 **добавлять короткую подсказку** к промпту:

```
NOTE (retry attempt N/3): Previous attempt did not produce review-findings.md.
Possible reasons: turns budget exhausted, marker omission. Make sure to:
1. Write review-findings.md with either # No findings marker OR ### [SEVERITY] blocks.
2. Mark task [x] in sprint-tasks.md atomically with the marker.
3. Do NOT delete the file as final step.
```

Это превращает бесполезный retry в осмысленный.

**Размер фикса:** ~50 строк production (модификация retry-логики в Execute loop) + 2 теста. **~1-2 часа работы.** Делается только при подтверждённой потребности.

### Итог по D-2

- **C-2 fix v2.27 закрывает Causes #2 (capitulation) и #4 (промпт).**
- **D-2a (truncation, ~3-4ч)** — критично, без неё симптом остаётся.
- **D-2b (distilled override, ~10мин)** — короткий fix, рекомендуется включить в C-2 v2.28.
- **D-2c (retry с подсказкой, ~1-2ч)** — опционально, по данным из прода.

**Старые гипотезы** про `[DECOMPOSED]` префикс, Source: аннотации и размер контекста подзадачи — **опровергнуты forensic-анализом** и не входят в план фикса.

---

## Баг E-1 (HIGH) — Механизм автонастройки окружения не срабатывает при «грязном» рабочем дереве

### В чём суть

В Ralph есть эпик **Environment Auto-Recovery** (Epic 26, полностью реализован): когда execute-сессия падает потому что не установлен какой-то инструмент или пакет, Ralph должен автоматически **сгенерировать новую fix-задачу** (например, «установи ESLint в `backend/`»), **вставить её в `sprint-tasks.md` строкой выше** текущей и выполнить первой.

Проверка входа в этот механизм стоит в `runner/runner.go:1637`:

```
if exit=error ИЛИ нет коммита, И рабочее дерево чистое
    → вызываем checkEnvRecovery()
```

Условие «рабочее дерево чистое» означает, что Ralph ожидает увидеть состояние «execute попытался, но НИЧЕГО не написал на диск». На практике это почти никогда не так: даже если сборка упала, Claude часто успевает создать или изменить несколько файлов (новую конфигурацию, мелкую правку). В итоге «дерево грязное» → env-fix не запускается → обычный retry-цикл 10 раз → escalation-halt.

### Как нашли

1. В прогоне задача ESLint-Prettier (`- [ ] Add ESLint + Prettier configs …`) **шесть раз подряд** закончилась `exit=1`:
   ```
   22:24:18 execute session finished exit=1
   22:49:20 execute session finished exit=1
   22:53:37 execute session finished exit=1
   22:57:38 execute session finished exit=1
   23:00:17 execute session finished exit=1
   23:02:37 execute session finished exit=1
   ```
2. `git status` к моменту остановки показал **72 изменённых файла** — дерево было грязное
3. В `ralph-stdout.log` ни разу не появилось строк `[env-recovery]`, `env_setup`, `env_blocked`, `InsertTaskBefore` — механизм даже не вызывался
4. Проверка через суб-агент кода: условие в `runner.go:1637` действительно требует `!worktreeChanged`

### Почему это критично

Весь смысл Epic 26 — избавить Ralph от бесконечного зацикливания на отсутствующих инструментах. Сейчас этот механизм срабатывает **только** если Claude абсолютно ничего не успел потрогать — а такое бывает редко. В большинстве реальных случаев Ralph впустую жжёт токены на повторах.

### План фикса (Story plan)

> **Обновление 2026-04-26:** план разделён на две истории — E-1a (минимальный, основной фикс) и E-1b (отдельная story при необходимости после данных из прода).

**Принцип:** env-fix должен быть **стек-агностичным** и работать независимо от того, что Claude натворил в worktree между запусками.

#### E-1a — снять условие `!worktreeChanged` (минимальный фикс)

**Изменение в `runner/runner.go:1621-1681`** — env-check вызывается **всегда** после `exit=1` без коммита, независимо от состояния дерева:

```go
// E-1 fix: env-check работает для любых стеков и состояний дерева.
// Раньше env-check вызывался только при !worktreeChanged, что блокировало
// механизм почти всегда (Claude почти всегда что-то трогает в worktree).
envHandled := r.checkEnvRecovery(ctx, raw, sessionID, &taskEsc, taskText, log)

if envHandled {
    // ENV_BLOCKED handled (halt) или ENV_SETUP/JSONL → fix-task inserted.
    // Skip stuck detection — env уже обработан.
} else if worktreeChanged {
    log.Info("commit check",
        "before", cycleStartSHA,
        "after", headAfter,
        "changed", "false",
        "reason", "progress detected via worktree changes",
    )
} else {
    log.Info("commit check",
        "before", cycleStartSHA,
        "after", headAfter,
        "changed", "false",
        "reason", "no progress detected",
    )
    // Stuck detection — env уже проверен выше.
    if taskHashCommitted(ctx, r.Git, taskText) {
        ... // existing logic
    }
    consecutiveNoCommit++
    ...
}
```

**Семантика для всех 3 priorities `checkEnvRecovery`:**
- **Priority 1 (ENV_BLOCKED от модели)** — language-agnostic, всегда работает.
- **Priority 2 (ENV_SETUP от модели)** — language-agnostic, всегда работает.
- **Priority 3 (JSONL pattern detection)** — работает для любых стеков **по мере расширения `DefaultEnvPatterns`** (см. E-2). Сейчас охватывает Node.js базовые ошибки.

**Что происходит с грязным деревом:** оно остаётся как есть, fix-task запускается поверх. В типичном случае (env-fix = установка пакета, например `pnpm install eslint`) это **не создаёт конфликтов** — пакет ставится в `node_modules/`, обновляется lockfile, существующие черновики Claude нетронуты. После fix-task возврат к оригинальной задаче с её прогрессом + установленным инструментом.

**Edge case (потенциальный конфликт):** fix-task редактирует те же файлы, что уже изменены в worktree (например, оба правят `package.json`). В типичных env-fix сценариях этого не бывает (`pnpm install` редактирует lockfile, а не код). Если выяснится в проде — закрываем отдельной story E-1b.

**Тесты:**

| Тест | Что проверяет |
|---|---|
| `TestRunner_EnvRecovery_DirtyWorktree_ENV_BLOCKED` | Грязное дерево + ENV_BLOCKED в stdout → env-check сработал, halt. **Главный регрессионный тест E-1.** |
| `TestRunner_EnvRecovery_DirtyWorktree_ENV_SETUP` | Грязное дерево + ENV_SETUP в stdout → fix-task вставлен. |
| `TestRunner_EnvRecovery_DirtyWorktree_JSONLPattern` | Грязное дерево + `command not found` в JSONL → fix-task вставлен. |
| `TestRunner_EnvRecovery_CleanWorktree_StillWorks` | Чистое дерево + любой signal → env-check работает (regression для существующего поведения). |
| `TestRunner_EnvRecovery_NoEnvIssue_NoFalsePositive` | Грязное дерево, нет env-signal → env-check возвращает false, нормальный stuck detection. |

**Размер фикса:** production code ~10-15 строк (изменение if-else вокруг существующего вызова `checkEnvRecovery`), tests ~5 новых тестов. **Story estimate: ~1 час работы.**

**Связь с E-2:** E-1a снимает архитектурный блок «env-check недостижим», но эффективность Priority 3 зависит от полноты `DefaultEnvPatterns`. E-2 расширяет паттерны под pnpm-монорепы и другие стеки. **E-1a и E-2 работают независимо** и могут реализовываться параллельно.

#### E-1b — git stash для грязного дерева (отложенная story, если потребуется)

**Триггер для реализации:** в проде после E-1a/E-2 наблюдаются реальные конфликты, когда fix-task ломается из-за грязного дерева.

**План:** добавить инфраструктуру `git stash` перед env-fix-task и `git stash pop` после её завершения. Сохраняет прогресс Claude между переключениями задач, fix-task получает чистое окружение.

**Размер:** ~50-80 строк production + новый Git.Stash/Git.StashPop API + поле `EnvFixStashRef` в `TaskEscalation` + хук в Execute loop. ~4-6 часов работы. Закрывается отдельной story при подтверждённой потребности из прода.

---

## Баг E-2 (MEDIUM) — Шаблоны ошибок окружения не покрывают разные стеки и системы

> **Обновление 2026-04-26 после ре-анализа:** изначальный заголовок ограничивался pnpm/монорепами, но проблема шире — паттерны не покрывают практически никакие стеки кроме базового Node.js. План фикса пересмотрен на трёхслойный подход (промпт + универсальные паттерны + опциональный LLM fallback).

### В чём суть

Внутри `checkEnvRecovery` один из трёх путей обнаружения (Priority 3) — парсинг JSONL-файла Claude-сессии по набору регулярных выражений `DefaultEnvPatterns`. Текущий набор:

```go
// runner/env_detect.go:30-36
var DefaultEnvPatterns = []EnvPattern{
    {regexp.MustCompile(`(?i)command not found`),    "missing_tool",     "install the missing tool"},
    {regexp.MustCompile(`(?i)Cannot find module`),   "missing_module",   "npm install"},
    {regexp.MustCompile(`ECONNREFUSED`),             "service_down",     "start the required service"},
    {regexp.MustCompile(`(?i)not generated`),        "codegen_missing",  "run code generation"},
    {regexp.MustCompile(`node_modules.*not found`),  "missing_deps",     "npm install"},
}
```

Из 5 паттернов **3 чисто Node.js**, 1 общий, 1 codegen. Покрытие — **только базовый Node.js-стек**.

### Что не покрыто (выборка реального мира)

- **Node.js специфика:** `Scope: \d+ of \d+ workspace`, `No script: \w+`, `ELIFECYCLE`, `ENOENT.*package\.json`
- **Python:** `ModuleNotFoundError`, `ImportError`, `pip: command not found`, `poetry/pipenv/uv/conda` errors
- **Go:** `cannot find package`, `no required module provides package`
- **Rust:** `error[E0463]: can't find crate`, `cargo: command not found`
- **JVM/Maven/Gradle:** `Could not find or load main class`, `gradle: command not found`
- **Ruby/PHP/.NET/Swift/Kotlin/C++/Elixir/Haskell/...** — ничего не покрыто
- **Cloud CLIs:** AWS, Azure, GCP, Terraform, Ansible, kubectl, helm
- **Databases:** PostgreSQL/MySQL/MongoDB/Redis connection и auth ошибки
- **Контейнеры:** `Cannot connect to the Docker daemon` (один паттерн нужен)
- **Системные:** `EACCES`, `ENOSPC` (диск), `EADDRINUSE` (порт), `OOM`, `getaddrinfo ENOTFOUND` (DNS), `CERT_HAS_EXPIRED` (SSL)
- **Auth:** `401 Unauthorized`, `403 Forbidden`, `Permission denied (publickey)`
- **Frontend test tools:** Playwright/Cypress/Puppeteer browser-not-installed
- **Mobile:** Xcode `xcrun: error`, `ANDROID_HOME is not set`
- **Git:** Git LFS missing, submodule mapping not found

**Полнота списка hardcoded паттернов недостижима** — каждую неделю появляются новые tools, новые версии, новые ошибки. Hardcoded регекс-список **никогда не будет полным** и обречён на вечную поддержку.

### План фикса (Story plan)

**Принципиальный сдвиг:** не пытаемся покрывать все стеки регексами. Вместо этого делаем **трёхслойную архитектуру** — primary defense через промпт модели (она понимает любой стек), safety net через минимальный набор универсальных паттернов, опциональный LLM fallback.

#### E-2a — улучшить промпт `execute.md` (primary defense)

**Главное оружие против env-issues — сама модель.** Claude знает любой стек и любые ошибки лучше любого нашего регекса. Делаем строгую инструкцию что при обнаружении env-проблемы Claude **обязательно эмитит сигнал**, а не пытается обойти.

Добавляется секция в `runner/prompts/execute.md`:

```
## Environment Issues — Reporting Convention

When you encounter an environment issue (missing tool, missing dependency,
missing service, missing config, missing credentials, missing system resources)
that prevents progress on the current task:

- If you can install/configure the missing dependency yourself within scope
  of the current task — proceed normally.

- If installing/configuring requires a separate task (e.g., installing a
  global tool, missing language runtime, missing system service, missing
  credentials), STOP working and emit one of two signals:

  ENV_SETUP: <one-line description of what is missing>
  FIX: <suggested install/setup command>

  OR (if you cannot resolve and require human intervention):

  ENV_BLOCKED: <description of the unrecoverable issue>

  Then exit immediately without further attempts.

This applies to ANY stack/language/tool — Node.js, Python, Go, Rust, JVM,
Ruby, .NET, mobile (iOS/Android), cloud CLIs (AWS/GCP/Azure), databases,
Docker, Kubernetes, etc. Do not try to work around environment issues by
modifying code.
```

**Преимущество:** стек-агностично **по определению**. Покрывает всё, что Claude понимает (а понимает он практически всё).

**Тесты:**
- `TestExecutePrompt_HasEnvSetupConvention` — substring `ENV_SETUP:` в `execute.md`.
- `TestExecutePrompt_HasEnvBlockedConvention` — substring `ENV_BLOCKED:`.
- `TestExecutePrompt_StackAgnosticInstruction` — substring `any stack/language/tool` или эквивалент.

**Размер:** ~25 строк промпта + 3 substring-теста. **~30 минут.**

#### E-2b — заменить `DefaultEnvPatterns` на универсальный набор (safety net)

**Сокращаем** список с 5 (Node.js-специфичных) до **7 универсальных** паттернов, покрывающих **категории ошибок** независимо от стека:

```go
var DefaultEnvPatterns = []EnvPattern{
    // Universal "tool not found" — covers: any: command not found, pnpm/pip/cargo/dotnet/aws/etc
    {regexp.MustCompile(`(?i)([a-z][\w-]*)\s*:\s*command not found`), "missing_tool", "install the missing tool"},
    
    // Universal "module/package/crate not found" — covers Python/Node/Go/Rust dependency errors
    {regexp.MustCompile(`(?i)(no module named|cannot find module|cannot find package|can't find crate|crate .* not found)`), "missing_module", "install missing dependency"},
    
    // Network / service down — universal across all backends
    {regexp.MustCompile(`(?i)(ECONNREFUSED|connection refused|cannot connect to|connection to .* refused)`), "service_down", "start required service"},
    
    // Auth / permission — universal across cloud/git/db/network
    {regexp.MustCompile(`(?i)(401 unauthorized|403 forbidden|access denied|permission denied|EACCES|authentication required|publickey)`), "auth_or_permission", "check credentials/permissions"},
    
    // Disk space — universal
    {regexp.MustCompile(`(?i)(ENOSPC|no space left)`), "disk_full", "free disk space"},
    
    // Port already in use — universal
    {regexp.MustCompile(`(?i)(EADDRINUSE|address already in use|port .* (?:is )?already)`), "port_in_use", "free the port or use different port"},
    
    // Out of memory — universal
    {regexp.MustCompile(`(?i)(out of memory|OOM|cannot allocate memory|JavaScript heap out of memory)`), "memory_exhausted", "increase memory limit or close other processes"},
}
```

**7 паттернов вместо 5**, но вместо стек-специфичных — **категории ошибок** (tool / module / service / auth / disk / port / memory). Это работает для любого стека: `aws: command not found`, `cargo: command not found`, `kubectl: command not found` — все поймаются паттерном «universal tool not found».

**Удаляются:** Node.js-специфичные паттерны `Cannot find module` (объединён в universal module pattern), `node_modules.*not found` (объединён в universal module pattern), `not generated` (слишком специфичный, переходит в Priority 1/2 промпта).

**Тесты:**
- Один табличный тест `TestDetectEnvIssues_UniversalPatterns` с ~30 кейсами:
  - `pnpm: command not found` → `missing_tool`
  - `aws: command not found` → `missing_tool`
  - `pip: command not found` → `missing_tool`
  - `cargo: command not found` → `missing_tool`
  - `ModuleNotFoundError: No module named 'foo'` → `missing_module`
  - `cannot find package "foo" in ...` → `missing_module`
  - `error[E0463]: can't find crate for X` → `missing_module`
  - `Cannot find module 'X'` → `missing_module`
  - `ECONNREFUSED 127.0.0.1:5432` → `service_down`
  - `MongoNetworkError: connection refused` → `service_down`
  - `psql: error: connection to server ... refused` → `service_down`
  - `npm ERR! 401 Unauthorized` → `auth_or_permission`
  - `An error occurred (AccessDenied)` → `auth_or_permission`
  - `Permission denied (publickey)` → `auth_or_permission`
  - `EACCES: permission denied` → `auth_or_permission`
  - `ENOSPC: no space left on device` → `disk_full`
  - `EADDRINUSE: address already in use 0.0.0.0:8080` → `port_in_use`
  - `JavaScript heap out of memory` → `memory_exhausted`
  - И ~12 других с подобной семантикой.
- `TestDetectEnvIssues_NoFalsePositive` — non-env error (например `SyntaxError` или `TypeError`) → не матчится.
- `TestDetectEnvIssues_PatternOrder` — специфичные паттерны не перехватываются общими.

**Размер:** ~30 строк production (замена существующих паттернов) + ~150-200 строк тестов. **~2 часа.**

#### E-2c — LLM fallback (опционально, отложенная story)

**Триггер для реализации:** в проде после E-2a + E-2b данные показывают, что есть env-issues которые не ловятся ни промптом-сигналом, ни 7 универсальными паттернами.

**План:** при `exit=1` с грязным деревом и без env-signals — отправить stdout/stderr Haiku-диагносту с промптом «is this env-issue? if yes — write fix-command». Если да — генерировать fix-task.

**Размер:** ~80-120 строк production + новый Haiku call + тесты. ~3-4 часа. Закрывается отдельной story при подтверждённой потребности.

### Итого по E-2

- **E-2a (промпт execute.md):** ~30 минут. **Главная защита** — стек-агностично через инструкцию модели.
- **E-2b (универсальные паттерны):** ~2 часа. **Safety net** на случай если модель забыла эмитить сигнал.
- **E-2c (LLM fallback):** отложен. Включается только при подтверждённой потребности.

E-2a и E-2b независимы, могут реализовываться параллельно. Рекомендуется делать **оба сразу** для полной защиты.

---

## Баг C-1 (MEDIUM) — Формула `EstimateMaxContextFill` завышает значение на повторах сессии

> **Статус 2026-04-26:** будет закрыт автоматически вместе с C-2. Дизайн в [`2026-04-25-c2-fix-design.md`](./2026-04-25-c2-fix-design.md) (Draft v2.1) удаляет resume для review целиком — формула перестанет видеть resume-сессии review, симптом исчезает. Отдельный фикс формулы становится не нужен.

### В чём суть

Формула оценки загрузки контекстного окна работает так (`runner/context.go:75-96`):
```
cumulative = cache_read + cache_creation + input
effective_turns = max(num_turns, 2)
estimated_max = 2 × cumulative / effective_turns
fill_pct = estimated_max / context_window × 100
```

Коэффициент 2 — это математика линейного роста: если контекст растёт с каждым ходом равномерно от нуля до пика, то кумулятивная сумма за N ходов равна «пик × N / 2» (площадь треугольника). Отсюда пик = 2 × сумма / N. Это правильно для **свежей** сессии.

Но на повторе (`claude --resume <id>`) Claude Code **заново прогоняет всю историю**. В итоге:
- `cache_read` включает **все** прежние ходы сессии (сотни тысяч токенов)
- `num_turns` считает только **новые** ходы текущего повтора (2–3 хода)

Числитель гигантский, знаменатель крошечный → формула умножает на 2 и делит на `max(N, 2)`, получая значение в разы выше реального.

### Как нашли

Я сначала сам разобрал формулу по коду, затем суб-агент перепроверил по JSONL. На вызове 2 задачи `4e53be`:
- `cache_read = 237 437`
- `cache_creation = 3 616`
- `input_tokens = 16`
- `num_turns = 2` (только ходы resume)
- `context_window = 200 000`
- Расчёт: `2 × 241 069 / 2 / 200 000 × 100 = 120.5 %` — точное совпадение с логом

Реальная нагрузка контекста в этот момент ≈ `cache_read_от_последнего_хода ≈ 125 988 + 2 411 + 7 ≈ 128 406 токенов ≈ 64 %` от окна 200K.

### Почему это НЕ главная проблема

Само по себе завышенное значение `fill_pct` — это плохая метрика. Но важнее, что оно было **правильным сигналом тревоги**: сессия перегрета, качество ответов обвалилось. Если бы ralph реагировал на `fill_pct > критический_порог` жёсткой отменой ответа — баг C-2 («ревьюер переобулся») не случился бы. Сейчас `fill_pct = 120.5 %` логируется как ERROR, но никаких действий не вызывает.

### Как починить

Два варианта:
1. **Правильный:** детектировать resume-сессию (есть ли `SessionID` в параметрах) и для неё считать `fill_pct = cumulative / context_window × 100` **без множителя** `2/turns` (потому что в кумулятивной сумме уже учтены все ходы истории)
2. **Прагматичный:** добавить `math.Min(fill_pct, 100)` как защиту, плюс отдельный лог-месседж `"fill_pct capped: likely resume-extrapolation"`. Это скроет симптом, но требует обязательной реализации R-1 ниже

---

## Баг R-1 (MEDIUM) — При `fill_pct > 95 %` ralph не отклоняет ответ сессии

### В чём суть

Ralph имеет два порога в конфиге — `warn_pct` (обычно 75 %) и `critical_pct` (обычно 90 %). При превышении порогов выводится WARNING или ERROR в лог. **Но принятие решения по задаче (`clean` / `findings` / `unparseable`) идёт независимо.** Сессия может вернуть `clean=true` при `fill_pct=120.5 %` — Ralph всё равно примет.

### Как нашли

Ralph-лог, 22:40:08 — задача `4e53be` закрыта:
```
22:39:25 ERROR context fill 120.5% exceeds critical threshold
22:40:08 review session finished duration=42s clean=true
22:40:08 task completed iterations=1 duration=387s
```
Задача принята как чистая несмотря на критическое превышение контекста.

### Решение (2026-04-26): R-1 переведён в backlog

> **Обновление:** R-1 был задуман как «второй слой защиты от C-2 capitulation». После реализации **C-2 fix v2.27** главный риск устранён архитектурно, R-1 становится защитой от гипотетического остаточного сценария. Переводится в backlog до появления реальных данных из прода.

**Почему R-1 больше не критичен:**

| Старый риск | Состояние после C-2 fix v2.27 |
|---|---|
| Resume-сессия → завышенный `fill_pct=120.5%` (исходный инцидент 22:39:25) | C-2 fix удаляет resume для review целиком → формула `EstimateMaxContextFill` не видит resume-сессий → завышение `fill_pct` **больше не возникает** в нормальном flow. C-1 закрывается автоматически. |
| Ревьюер «сдаётся» и пишет CLEAN под давлением повторов | C-2 fix удаляет capitulation clause из промпта + жёсткий контракт «marker + `[x]` атомарно» → capitulation **архитектурно невозможна**. |
| Распухший промпт review (33 KB) → перегрев на свежей сессии | D-2a (вынос sub-agent prompts и LEARNINGS в файлы) снижает размер до ~15-18 KB → риск перегрева на свежей сессии существенно меньше. |

**Остаточный риск:** на свежей review-сессии без resume и с укороченным промптом `fill_pct > 95%` всё ещё теоретически возможен — например, очень большой diff или очень распухший `LEARNINGS.md`. Claude в таком состоянии может ошибаться, но **специфичной capitulation dynamics нет** — это просто «хуже работает», что в реальности менее опасно.

**Триггер для возвращения R-1 в работу:**

В проде после реализации C-2 fix v2.27 + D-2a:
- Логи показывают что задача была принята как clean на свежей сессии при `fill_pct > 95%`.
- И эта clean-приёмка оказалась **ошибочной** (дефект попал в коммит).

Без таких данных делать R-1 — over-engineering для гипотетического сценария.

**Если триггер сработает — план реализации (для будущей story):**

В месте приёма результата ревью (после `DetermineReviewOutcome`) — если `fill_pct > 95%`:
- При первом срабатывании в цикле — review retry на свежей пустой сессии (а не accept).
- При повторном срабатывании — escalation в `handleSpinning` через диагноста (как filter-to-zero в C-2 fix).

**Альтернатива — observability-only (Вариант C из обсуждения):** добавить только лог `WARNING: review accepted with high context fill` + метрику `HighFillPctReviewsTotal` без блокировки решения. Дёшево (~30 минут работы), даёт данные для будущего решения. Можно реализовать опционально в любой момент без блокировки других багов.

---

## Порядок реализации (обновлено 2026-04-26)

После полного анализа всех 7 багов и фиксации планов — рекомендуемая последовательность реализации story:

### Volna 1 — критичные блокеры (~1.5 дня)

1. **D-1** (~1ч) — добавить `case "continue"` и `case "prerequisite"` в `handleSpinning`. Тривиальный фикс по образцу `handleExhausted`. Делается первым для общей чистоты escalation router.
2. **C-2 fix v2.27** (~1 день) — основная архитектурная работа по дизайну [`2026-04-25-c2-fix-design.md`](./2026-04-25-c2-fix-design.md). Закрывает C-2, автоматически закрывает C-1, частично закрывает D-2 (Causes #2, #4). Включить в составе **D-2b** как короткое дополнение в промпт review (override distilled-knowledge shortcuts).

### Volna 2 — env-recovery (~3-4 часа, параллельно)

3. **E-1a** (~1ч) — снять условие `!worktreeChanged` для `checkEnvRecovery`. Env-fix начинает работать для любых стеков и состояний дерева.
4. **E-2a** (~30мин) — обновить промпт `execute.md` с инструкцией `ENV_SETUP:` / `ENV_BLOCKED:` для любого стека.
5. **E-2b** (~2ч) — заменить `DefaultEnvPatterns` на 7 универсальных паттернов (категории ошибок vs стек-специфичные).

E-1a, E-2a, E-2b независимы и могут реализовываться параллельно.

### Volna 3 — оставшийся D-2 (~3-4 часа)

6. **D-2a** (~3-4ч) — вынести sub-agent prompts в файлы (`runner/prompts/agents/*.md`) и distilled knowledge → ссылка на `LEARNINGS.md`. Снижение размера промпта review с 33 KB до ~15-18 KB. Закрывает Cause #1 D-2 (truncation).

### Backlog — отложенные истории (запускаются по триггеру из прода)

- **E-1b** (~4-6ч) — git stash + pop infrastructure для env-fix. Триггер: реальные конфликты с грязным деревом в проде.
- **E-2c** (~3-4ч) — LLM fallback для непокрытых паттернов через Haiku. Триггер: env-issues не ловятся ни промптом, ни 7 универсальными паттернами.
- **D-2c** (~1-2ч) — retry с подсказкой при пустом результате. Триггер: симптом D-2 после реализации Volna 1+2+3 не исчез.
- **R-1** — второй слой защиты от перегретого контекста. Триггер: реальный инцидент с ошибочной clean-приёмкой при `fill_pct > 95%` на свежей сессии.
- **C-1** — закрыт автоматически с C-2 fix v2.27 (нет resume → формула не завышается).

### Итого

- **Volna 1+2+3 реализация:** ~2-2.5 дня работы.
- **Backlog stories:** реализуются опционально по данным из прода.

Все планы зафиксированы в детальных Story plan-разделах данного документа. Дизайн C-2 fix — отдельный документ [`2026-04-25-c2-fix-design.md`](./2026-04-25-c2-fix-design.md) (Final v2.27).

> **Обновление 2026-04-26:**
> - C-2: дизайн [v2.7](./2026-04-25-c2-fix-design.md) полностью зафиксирован — контракт 4 состояний файла + жёсткий контракт CLEAN с обязательным маркером `# No findings` + отдельная formatter-сессия + удаление resume для review + retry через fresh-сессию (лимит 2) + интеграция маркера с прогрессивной фильтрацией (HIGH #4) + стратегия Hydra-хеша (HIGH #2) + атомарность formatter-записи через ре-парс (HIGH #7) + миграция тестов (HIGH #8) + метрики/observability + конфигурируемые лимиты (Q1) + совместимость с agent-team mode (Q-agent-team). Размер ~ день работы. Перед реализацией требуется финальный критический ревью v2.7 субагентом.
> - C-1: закрывается автоматически вместе с C-2 (нет resume → нет завышенной формулы). Отдельный фикс не нужен.
> - R-1: становится опциональным. Вместе с C-2-фиксом второй слой защиты «не принимать clean при перегретом контексте» делается избыточным, т.к. resume-сценарий устранён. Решить отдельно после реализации C-2.
>
> **Прогресс по C-2:** все 9 исходных замечаний (3 CRITICAL + 6 HIGH) субагента закрыты, все open questions разрешены. Дизайн v2.7 готов к финальному критическому ревью перед реализацией.

---

## Сырые данные и пути к артефактам

**Ralph runtime log** (полный stdout процесса):
`C:\Users\4689~1\AppData\Local\Temp\claude\E--Projects-bmad-ralph\bfbe308d-fdca-483d-ba9e-b748a7cfbd6a\tasks\bfvtqcosn.output` (215 строк)

**JSONL-сессии Claude Code** (исходный диалог модели и ralph):
`C:\Users\Степан\.claude\projects\E--Projects-codeLearnPlatform\*.jsonl` — mtime в окне 21:32–23:02 МСК
- Задача `4e53be` (баг C-2 + C-1): `94d408e0-71cf-4d3b-8286-1f4dfea48038.jsonl` (145 событий)

**Артефакты ralph**:
- `E:\Projects\codeLearnPlatform\.ralph\escalation-halt.json.pre-decompose-smoke-test.bak` — халт до старта
- `E:\Projects\codeLearnPlatform\.ralph\escalation-state.json` — пустой (`{}`) в конце
- `E:\Projects\codeLearnPlatform\.ralph\reviewer-disagreements.md` — отсутствует (smoke-test не срабатывал)

**Коммиты за сессию** (13 штук в репозитории codeLearnPlatform):
```
f2ffb43 [task:0c6ea0] orphaned review fixes
bce1d69 test(ci): assert test, build, compose-validate jobs run in parallel [task:0c6ea0]
50b3cef [task:4e53be] orphaned review fixes
83e152b test(ci): assert lint and typecheck jobs run in parallel [task:4e53be]  ← содержит 4 HIGH-дефекта от бага C-2
c883ae4 [task:c72a48] orphaned review fixes
008eb3c fix(ci): source node-version from package.json + split policy/structural tests [task:c72a48]
feb4f52 fix(ci): pin setup action node-version to 22 to match engines [task:c72a48]
39fddaa [task:593ce0] orphaned review fixes
1fa6d8a fix(ci): remove setup job + needs:setup for true parallel execution [task:593ce0]
5ac13f2 fix(ci): DRY setup via composite action + real needs + anchored grep [task:593ce0]
c5992f9 ci(workflow): restructure ci.yml to match AC jobs + compose-validate [task:593ce0]
35dba16 [task:48732f] orphaned review fixes
6d06551 fix(tests): anchor grep + CWD-safe path in test-judge0-conf.sh [task:48732f]
```

**Ключевые файлы кода** (для починки):
- `runner/runner.go:249-258` — промпт rewrite-повтора ревью (баг C-2)
- `runner/runner.go:2090-2117` — цикл приёма ревью (баг C-2, R-1)
- `runner/runner.go:1637` — условие входа в env-recovery (баг E-1)
- `runner/escalation.go:handleSpinning/handleExhausted` — `switch` без `case "continue"` (баг D-1)
- `runner/env_detect.go:13-36` — `DefaultEnvPatterns` (баг E-2)
- `runner/context.go:75-96` — формула `EstimateMaxContextFill` (баг C-1)
- `runner/prompts/review.md` — требование писать в файл (баг D-2)
