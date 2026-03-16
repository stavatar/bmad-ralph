# Deep Research: Gas Town (Steve Yegge) -- Оркестратор параллельных Claude Code

**Дата исследования:** 2026-03-15
**Репозиторий:** https://github.com/steveyegge/gastown
**Язык:** Go (~189k LOC)
**Автор:** Steve Yegge (40+ лет: Amazon, Google, Sourcegraph)

---

## 1. Обзор архитектуры

Gas Town -- multi-agent workspace manager, координирующий 20-30 параллельных
Claude Code инстансов на одном кодовом базисе. Yegge описывает его как
"Kubernetes для AI coding agents".

Ключевая идея: разработчик превращается из "человека с одним AI-ассистентом"
в "оператора фабрики, управляющего роями агентов".

### 1.1. Слои системы

```
gt CLI (Go binary)
  |
  +-- Gas Town (оркестрация) -- 7 ролей агентов
  |     |
  |     +-- Beads (issue tracking) -- git-backed хранилище состояния
  |     |     |
  |     |     +-- Molecules (workflow chains)
  |     |     +-- Hooks (pinned beads для назначения работы)
  |     |     +-- Dolt DB + JSONL backup
  |     |
  |     +-- Claude Code sessions (эфемерные)
  |
  +-- Git worktrees (изоляция агентов)
```

### 1.2. Семь ролей агентов

| Роль | Уровень | Назначение |
|------|---------|------------|
| **Mayor** | Town | Главный интерфейс для человека. Координирует всех агентов, принимает команды, управляет потоком работы |
| **Polecat** | Rig | Эфемерные рабочие. Выполняют задачи, создают merge requests. Persistent identity, ephemeral sessions |
| **Refinery** | Rig | Merge queue processor. Батчевая обработка MR + бисекция при failure |
| **Witness** | Rig | Health monitor. Обнаруживает зависших агентов, запускает recovery |
| **Deacon** | Town | Daemon beacon. Непрерывные Patrol-циклы, плагины, recycling сессий |
| **Dogs** | Town | Помощники Deacon. Обрабатывают сложные задачи и расследования |
| **Crew** | Rig | Постоянные агенты для collaborative design work |

**Rig** = контейнер для git-проекта + его агентов.
**Town** = совокупность всех ригов.

---

## 2. Task Management

### 2.1. Beads как data plane + control plane

Все состояние живет в Beads -- git-backed issue tracking системе Steve Yegge.
Beads и issues -- синонимы: beads -- формат данных, issues -- рабочие элементы
в этом формате.

- Каждый агент -- это Bead (identity с глобальным адресом)
- Слоты агента: Role Bead, mail inbox, Hook, orchestration state
- Хранение: Dolt DB (primary) + JSONL export в `.beads/backup/` (secondary)

### 2.2. Molecules -- цепочки работы

Molecule = epic с children-beads, каждый -- шаг workflow.
Каждый шаг имеет четкие acceptance criteria.

```
Protomolecule (шаблон)
  |-- design
  |-- plan
  |-- implement
  |-- review
  |-- test
```

Protomolecules -- "классы" для workflow: полный граф template-issues
с инструкциями и зависимостями, настроенными заранее.

При спавне protomolecule создает wisps -- эфемерные child issues,
отслеживающие execution steps.

### 2.3. Hook + GUPP протокол

**Hook** -- специальный pinned bead агента, куда "вешают" molecules.

**GUPP** (Give Up, Pick Up): "Если на твоем hook есть работа -- ТЫ ОБЯЗАН ЕЁ ВЫПОЛНИТЬ."
Это heartbeat автономной операции: агент при старте проверяет hook и берет работу.

Назначение работы: `gt sling` -- "бросает" работу на hook worker-а.

### 2.4. Rule of Five (Jeffrey Emanuel)

Multi-pass refinement strategy для Polecats:
1. **Pass 1** -- CORRECTNESS (исправить ошибки и баги)
2. **Pass 2** -- CLARITY (улучшить читаемость)
3. **Pass 3** -- EDGE CASES (обработать что может пойти не так)
4. **Pass 4** -- EXCELLENCE (финальная полировка)
5. **Pass 5** -- финальная проверка

Каждый pass запускается в отдельной агентской сессии без памяти о предыдущих,
но с доступом к persistent state через Beads.

---

## 3. Dependency Management между задачами

### 3.1. Blocking dependencies

- `bd mol bond A B` -- создает зависимость между work graphs
- "blocks" создает последовательные зависимости
- Отсутствие зависимости = параллельное выполнение
- Агенты выполняют работу до блокировки; когда вся ready-работа сделана -- workflow завершен

### 3.2. Merge Queue (Refinery)

Refinery управляет merge queue по модели **Bors-style batch-then-bisect**:
1. Батчует merge requests от Polecats
2. Запускает тесты на tip батча
3. При failure -- **binary bisect** для нахождения сломанного MR
4. Polecats и Refinery разделяют `.repo.git` -- видят ветки друг друга без push

### 3.3. Cooperative eventing

Town-level eventing -- **кооперативная mail-based система**.
Агенты общаются через mail inbox (slot в Bead).
Workflows могут содержать шаги "run plugins" для расширения.

---

## 4. Failure Handling

### 4.1. Nondeterministic Idempotence (NDI) -- ключевая концепция

В отличие от Temporal (deterministic durable replay), Gas Town достигает
durability через другой механизм:

- **Nondeterministic**: путь агента хаотичен и непредсказуем
- **Idempotent**: результат должен быть идемпотентным
- Если агент умирает на середине задачи -- система НЕ делает rollback
- Новый агент смотрит на persistent state и **доделывает работу**

Пример: если Polecat падает после `run-tests`, новый Polecat подхватывает
на шаге `build-binaries`.

### 4.2. Checkpoint-based recovery

- Недавно добавлена checkpoint-based recovery from session death mid-completion
- Polecats больше не теряют работу при смерти сессий во время `gt done`
- Git worktree-based persistent storage переживает crashes и restarts

### 4.3. Witness -- health monitoring

- Мониторит прогресс Polecats и Refinery внутри Rig
- Обнаруживает зависших агентов
- Может запустить recovery actions автоматически

### 4.4. Problems View -- обнаружение stuck agents

При масштабе 20-50+ агентов заметить зависшего в activity stream сложно.
`gt feed --problems` группирует агентов по health state.

Intervention keys:
- `n` -- nudge (подтолкнуть) зависшего агента
- `h` -- handoff (обновить контекст, пересоздать сессию)

### 4.5. gt doctor -- диагностика

- `gt doctor` -- общая проверка здоровья
- `gt doctor --fix` -- автоматическое исправление

### 4.6. Ограничения failure handling

**Критически важно:** если агент галлюцинирует и портит Molecule (work state),
recovery path -- **ручной и messy**. Автоматического исправления corruption нет.

Из Emergency User Manual: работу агентов можно вручную проверить с Claude Code,
beads "бросить обратно" агентам, и 1-2 цикла такого процесса могут довести
работу до 100% завершения.

---

## 5. Автоматическое переназначение задач

### 5.1. Persistent identity, ephemeral sessions

Polecats имеют:
- **Persistent**: agent bead, CV chain, work history (накапливается)
- **Ephemeral**: sessions и sandboxes (спавнятся для задачи, очищаются)

При смерти сессии identity сохраняется. Новая сессия подхватывает работу
с hook через GUPP.

### 5.2. Механизм переназначения

- Witness обнаруживает stuck/dead agent
- Deacon через Patrol cycles мониторит system health
- Dogs обрабатывают сложные recovery-случаи
- `gt prime` -- восстановление контекста после compaction/clear/new session

Переназначение НЕ полностью автоматическое: при серьезных failure требуется
human intervention через Problems View (nudge/handoff).

---

## 6. Уроки Steve Yegge (40+ лет опыта)

### 6.1. "Design is the bottleneck" (Maggie Appleton analysis)

Когда агенты быстро генерят код, development time перестает быть узким местом.
**Новое узкое место = Design**: воображение + проработка деталей.
Для Polecats нужна "thoroughly decomposed and vetted" работа.

### 6.2. "Agents are approximate workers"

> "Agents like to guess at stuff, and if wrong guesses make it into the code,
> they can become enshrined and other agents may propagate them."

Это прямой урок из distributed systems: garbage in, garbage amplified.

### 6.3. Git как единый source of truth

Все состояние -- в Git. Не в базе данных, не в файловой системе.
Это дает: durability, versioning, conflict resolution, distribution.
Похоже на Amazon-овский подход "everything is a service with durable state".

### 6.4. Cooperative > Preemptive

Eventing система -- кооперативная и mail-based. Нет центрального scheduler.
Каждый агент сам проверяет hook и берет работу (GUPP).
Это напоминает Amazon-овский "two-pizza team" -- автономные единицы.

### 6.5. "Vibecoded" != production-ready

Сам Yegge признает: Gas Town "entirely vibecoded, hastily designed with
off-the-cuff solutions, and inefficiently burning through thousands of dollars
a month in API costs." Один early adopter сообщал о $100/час.

Но паттерны и проблемы, которые Gas Town решает -- **появятся** в следующем
поколении инструментов.

### 6.6. Целевая аудитория

Yegge предупреждает: разработчики на ранних стадиях найдут систему frustrating.
Gas Town нацелен на top-разработчиков, уже жонглирующих несколькими агентами,
которым нужна single point of contact для управления.

---

## 7. Сравнение Gas Town vs Ralph

| Аспект | Gas Town | Ralph |
|--------|----------|-------|
| **Масштаб** | 20-30 параллельных агентов | 1 агент (sequential execute/review loop) |
| **Роли** | 7 специализированных ролей | 2 фазы: executor + reviewer |
| **State** | Beads (git-backed DB) | Файлы в `.ralph/` + git state |
| **Failure recovery** | NDI + checkpoint + Witness | Retry loop + emergency skip |
| **Task decomposition** | Protomolecules (шаблоны) | Plan → tasks YAML |
| **Merge management** | Refinery (Bors-style MQ) | Git commit per task |
| **Dependency graph** | Explicit blocking deps | DAG в plan package (toposort) |
| **Communication** | Mail-based cooperative | Prompt injection (feedback) |
| **Cost** | ~$100/час (20+ agents) | ~$5-15/задача (1 agent) |
| **Maturity** | v0.5.x, "vibecoded" | Planner v3 in progress |
| **Language** | Go | Go |

---

## 8. Что Ralph может перенять

### 8.1. Nondeterministic Idempotence (высокий приоритет)

Ralph уже частично это реализует: при retry после failure executor
видит состояние репозитория и доделывает работу. Но можно усилить:
- **Explicit acceptance criteria per task step** -- не просто "задача сделана",
  а проверяемые критерии для каждого шага
- **Checkpoint state** -- сохранять промежуточный прогресс в `.ralph/state/`,
  чтобы при crash новая сессия знала, что уже сделано

### 8.2. Health monitoring patterns (средний приоритет)

Witness pattern: отдельный мониторинг здоровья сессий.
Ralph мог бы:
- Отслеживать stuck sessions (нет прогресса N ходов)
- Автоматический nudge/restart при зависании
- `ralph doctor` для диагностики

### 8.3. Problems View / Structured diagnostics (средний приоритет)

Gas Town группирует проблемы по health state.
Для Ralph при multi-task execution:
- Dashboard с состоянием всех задач wave
- Группировка failure по типу (timeout, budget, test failure)

### 8.4. Merge Queue patterns (низкий приоритет для текущего масштаба)

Bors-style batch-then-bisect пока не актуален для 1-агентной модели.
Но при будущем масштабировании до multi-agent:
- Batch commit + test tip
- Bisect on failure для нахождения сломанного коммита
- Shared `.repo.git` без push to remote

### 8.5. Rule of Five -- multi-pass refinement (средний приоритет)

Текущий execute/review loop Ralph-а -- это 2-pass подход.
Gas Town показывает ценность targeted passes:
- Correctness pass (текущий execute)
- Clarity pass (можно добавить в review criteria)
- Edge cases pass (можно добавить в review criteria)

### 8.6. Design-first approach (высокий приоритет)

Главный урок Gas Town: **design is the bottleneck**.
"Polecats shouldn't have to make decisions" -- работа должна быть
decomposed и проверена ДО выполнения.

Ralph Planner v3 уже движется в этом направлении:
- Epic plan → task decomposition → validation → execution
- Но можно усилить validation фазу: больше проверок на "достаточно ли
  decomposed задача для executor-а?"

### 8.7. Persistent agent identity (будущее)

Gas Town: identity переживает сессии, накапливает CV chain и work history.
Для Ralph это может быть:
- Knowledge accumulation across tasks (уже есть через learnings)
- Task-specific context carryover между retry
- Session metrics history для adaptive budgeting

---

## 9. Антипаттерны Gas Town (чего НЕ перенимать)

1. **Чрезмерная сложность ролей**: 7 ролей для Ralph избыточны. Executor + Reviewer +
   (будущий) Monitor -- достаточно для single-agent orchestration.

2. **$100/час cost model**: Ralph оптимизирует cost per task, не throughput.
   Параллелизация без cost control -- прямой путь к банкротству.

3. **"Vibecoded" architecture**: Gas Town сам Yegge признает как hastily designed.
   Ralph выигрывает от structured sprint process и code review.

4. **Manual recovery as primary path**: Gas Town при corruption требует
   manual intervention. Ralph должен стремиться к automated recovery
   с human-in-the-loop только как fallback.

5. **Chemistry metaphors (pour, wisp, squash, burn)**: увеличивают когнитивную
   нагрузку без пропорциональной пользы. Ralph использует прямые термины
   (plan, execute, review, retry).

---

## Источники

- [GitHub: steveyegge/gastown](https://github.com/steveyegge/gastown)
- [Steve Yegge: Welcome to Gas Town (Medium)](https://steve-yegge.medium.com/welcome-to-gas-town-4f25ee16dd04)
- [Steve Yegge: The Future of Coding Agents (Medium)](https://steve-yegge.medium.com/the-future-of-coding-agents-e9451a84207c)
- [Steve Yegge: Gas Town Emergency User Manual (Medium)](https://steve-yegge.medium.com/gas-town-emergency-user-manual-cf0e4556d74b)
- [Steve Yegge: Software Survival 3.0 (Medium)](https://steve-yegge.medium.com/software-survival-3-0-97a2a6255f7b)
- [Steve Yegge: Welcome to the Wasteland (Medium)](https://steve-yegge.medium.com/welcome-to-the-wasteland-a-thousand-gas-towns-a5eb9bc8dc1f)
- [Maggie Appleton: Gas Town's Agent Patterns, Design Bottlenecks](https://maggieappleton.com/gastown)
- [Cloud Native Now: Gas Town -- Kubernetes for AI Coding Agents](https://cloudnativenow.com/features/gas-town-what-kubernetes-for-ai-coding-agents-actually-looks-like/)
- [Johnny Clem: Gastown and the Industrialization of the Merge Queue (Medium)](https://medium.com/@johnnyclem/then-god-told-steve-yegge-to-build-an-ark-gastown-and-the-industrialization-of-the-merge-queue-0b7ad30e17f6)
- [GitHub: steveyegge/beads -- MOLECULES.md](https://github.com/steveyegge/beads/blob/main/docs/MOLECULES.md)
- [Gastown Glossary](https://github.com/steveyegge/gastown/blob/main/docs/glossary.md)
- [DeepWiki: Gastown Quick Start Guide](https://deepwiki.com/steveyegge/gastown/1.2-quick-start-guide)
- [Software Engineering Daily: Gas Town podcast](https://softwareengineeringdaily.com/2026/02/12/gas-town-beads-and-the-rise-of-agentic-development-with-steve-yegge/)
- [Eric Koziol: Exploring Gas Town (Substack)](https://embracingenigmas.substack.com/p/exploring-gas-town)
- [Rule of Five Discussion](https://github.com/steveyegge/gastown/discussions/834)
- [ASCII News: Steve Yegge Releases Gas Town](https://ascii.co.uk/news/article/news-20260102-190a5f9f/steve-yegge-releases-gas-town-multi-agent-orchestrator-for-c)
