# Часть III: Почему НЕ надо менять архитектуру

_Продолжение итогового архитектурного анализа bmad-ralph. Дата: 2026-03-10._

---

Мы проанализировали 40+ инструментов в экосистеме AI-кодинга. Из них вычленили
10 архитектурных паттернов, которые bmad-ralph мог бы перенять. Каждый был
рассмотрен детально, с цифрами, исследованиями, аналогиями. Вердикт по всем
десяти: **не надо**.

Это не означает, что паттерны плохие. Они плохие *для bmad-ralph*. Разница
существенная. Молоток — отличный инструмент, но им не стоит закручивать шурупы.

Ниже — развёрнутое объяснение по каждому паттерну: что это, кто так делает,
и почему нам не подходит.

---

## 1. Fleet/Swarm — 30-60 параллельных агентов

### Что это простым языком

Представь, что вместо одного программиста ты нанял 30 фрилансеров и дал им
один проект. Каждый работает в своей копии репозитория, каждый пишет код
одновременно. В конце дня все 30 пушат свои ветки, и ты мержишь.

Звучит как мечта менеджера. На практике — кошмар.

### Кто это делает

**Composio** — флагманский fleet orchestrator. 30 агентов, 40 git worktrees,
TypeScript monorepo на 40K строк, 17 плагинов, 3288 тестов. Проект Prateek
Karnal из Composio (Series A, $29M). За 8 дней (с помощью 30 агентов) собрали
себя из 2500 строк bash-скриптов.

**Gastown** — детище Steve Yegge (40+ лет в Amazon/Google). 20-30 параллельных
Claude Code. $100/час burn rate. Сам создатель признаёт: "it's not ready yet".
Один из ранних пользователей описал агента как "murderous rampaging Deacon" —
агент, который ломает всё вокруг себя.

**Ruflo** — 60+ агентов с 5 протоколами консенсуса (включая BFT — Byzantine
Fault Tolerance, алгоритм для распределённых баз данных). TypeScript monorepo,
5800+ коммитов. 215 MCP tools. Это уже не утилита, это операционная система
для AI-кодинга.

### Почему не подходит для bmad-ralph

**Исследование Google Research (декабрь 2025)** — ключевое:

> "Using multiple agents, in any configuration, reduced overall performance
> by huge amounts, ranging between 39% and 70%."

Падение производительности 39-70% по сравнению с одним агентом. Не на 5%, не
на 10% — на 39-70%. Причина: при ограниченном token budget несколько агентов
тратят бюджет на координацию (tool discovery, role negotiation), а не на
решение задачи. Message density насыщается при ~0.39 сообщений/ход — дальше
агенты генерируют redundancy, а не новую информацию.

Google сформулировал **правило 45%**: если один агент решает задачу с точностью
>= 45%, он *всегда* лучше нескольких агентов на последовательных задачах.

А bmad-ralph — это по определению последовательный pipeline: задача -> код ->
тест -> review -> gate -> следующая задача. Fleet здесь — это forced parallelism
на sequential pipeline. Это как пытаться ускорить сборку автомобиля на конвейере,
поставив 30 рабочих на одну станцию вместо одного.

**Compounding errors.** CodeRabbit проанализировал 8.1 миллионов pull requests
и обнаружил: AI-код содержит в 1.7 раза больше багов, чем человеческий. Но
это средний множитель. По категориям:

- Алгоритмические/бизнес-логика ошибки: **2.25x**
- Некорректная конкурентность: **2.29x**
- Ошибки конфигурации: **~2x**
- Обработка ошибок: **~2x**
- Уязвимости безопасности: **2.74x**

Один агент генерирует 1.7x ошибок. N параллельных агентов без cross-review =
1.7^N потенциальных конфликтных ошибок. При N=10: ~200x baseline error rate
в worst case. CI ловит синтаксические проблемы, но семантические — нет.

**METR Study (июль 2025, рецензированное)** добавляет:

> "Developers using AI tools take 19% longer to complete issues —
> while believing they are 20% faster. A 39-percentage-point perception gap."

Это 16 опытных разработчиков на крупных open-source проектах (22K+ stars,
1M+ LOC). Даже один AI-агент с human review замедляет. Fleet из 30 без
review = каскадная катастрофа.

**Cost explosion.** Gastown: $100/час. При 8-часовом рабочем дне = $800/день =
$16000/мес. Solo dev бюджет: обычно $200-500/мес. Два-пять часов работы
Gastown = месячный бюджет. А bmad-ralph тратит $5-50 за sprint.

**Merge conflicts.** При N параллельных агентах, каждый из которых может
затронуть M "горячих" файлов (config, routing, registry) — потенциальных
конфликтных пар: N*(N-1)/2 = O(N^2). При N=20: до 190 пар. Gastown решает
это выделенным merge-агентом ("Refinery"), который сам может генерировать
ошибки, создавая meta-compounding: ошибки при merge ошибочного кода.

Вот простая аналогия. Если один повар готовит обед — он контролирует процесс.
Если 30 поваров готовят один обед одновременно без координации — будет хаос
и несъедобная еда, причём дороже, чем у одного повара.

---

## 2. Runtime Abstraction — поддержка 7+ AI-рантаймов

### Что это простым языком

Идея такая: а давайте не привязываться к Claude Code. Давайте сделаем
абстракцию, чтобы можно было подключить Pi, Codex, Gemini CLI, OpenCode,
Aider — кого угодно. Один интерфейс `AgentRuntime`, под ним 7 адаптеров.
Красиво, гибко, extensible.

### Кто это делает

**Overstory** — мультиагентная платформа с `AgentRuntime` interface для 7+
рантаймов: Claude Code, Pi, OpenCode, Codex, Gemini CLI, Sapling, Copilot.
Каждый адаптер реализует spawning, config deployment, guard enforcement,
readiness detection, transcript parsing.

**Ralph TUI** — аналогичный подход с agent adapters для Claude, OpenCode,
Factory Droid, Gemini. Менее зрелый, но та же идея.

### Почему не подходит для bmad-ralph

Тут классический случай того, что Joel Spolsky в 2001 году назвал
"architecture astronautics":

> "When you go too far up, abstraction-wise, you run out of oxygen.
> Sometimes smart thinkers just don't know when to stop."

Jeff Atwood (Coding Horror) добавил:

> "The hallmark of an architecture astronaut is that they don't solve
> an actual problem — they solve something that appears to be the
> template of a lot of problems."

bmad-ralph глубоко интегрирован с Claude Code. Вот конкретный список
привязок:

- `--append-system-prompt` — инжекция feedback и knowledge. Это Claude-specific
  флаг, у Codex его нет, у Gemini CLI — свой механизм.
- `--resume` — возобновление прерванных сессий. Уникальная фича Claude Code.
- `--dangerously-skip-permissions` — автономный режим. Другие рантаймы
  называют это по-разному (Pi: YOLO by default, Codex: `--yes`).
- Все промпты (plan.md, review.md, execute.md) написаны для Claude — с учётом
  его capabilities, tool набора (Write, Read, Edit, Bash, Glob, Grep),
  thinking patterns.
- Knowledge lifecycle (LEARNINGS.md extraction + distillation + injection) —
  завязан на Claude Write tool.

Абстрагировать runtime = абстрагировать ВСЮ бизнес-логику. Это эквивалентно
полной переписке проекта.

**Правило трёх (Rule of Three):** не абстрагируй, пока нет 3 реальных use case.
У bmad-ralph один use case — Claude Code. Абстракция для одного случая — это
не абстракция, это лишний слой.

> "You first write code to solve your specific, immediate problems,
> and only then do you look for the abstractions."

Каждый рантайм имеет уникальные quirks. bmad-ralph уже борется с WSL/NTFS
quirks (CRLF hooks, go.exe paths, USERPROFILE vs HOME). Абстракция не
устраняет эту сложность — она прячет её за красивым интерфейсом, а потом
вылезает в самый неожиданный момент.

Цена абстракции: тесты нужны для каждого рантайма × каждую фичу = комбинаторный
взрыв. Один баг в abstraction layer ломает ВСЕ рантаймы одновременно. А
одного production-пользователя на каждом из 7 рантаймов ещё нет.

ROI: усилия очень высокие (рефакторинг session/, переписка промптов, адаптеры),
impact — низкий (только Claude используется реально). Итого: отрицательный ROI.

---

## 3. SQLite для хранения состояния

### Что это простым языком

Вместо Markdown и JSON файлов хранить всё в базе данных SQLite. Атомарные
транзакции, structured queries, concurrent access через WAL mode. Звучит
профессионально.

### Кто это делает

**Ruflo** — 12 таблиц SQLite для всего: агенты, задачи, консенсус, память.
**Overstory** — SQLite WAL-mode для inter-agent mail (1-5ms latency).
**AMUX** — SQLite kanban с UUID-based сессиями.

### Почему не подходит для bmad-ralph

Начнём с арифметики. bmad-ralph хранит состояние в:

- `sprint-tasks.md` — статус задач (Markdown checkboxes)
- `review-findings.md` — результаты review (Markdown)
- `LEARNINGS.md` — база знаний (Markdown)
- `.ralph/distill-state.json` — тайминг дистилляции (JSON)
- `.ralph/intent.json` — WAL для distillation (JSON)
- `.ralph/metrics-*.json` — метрики (JSON)

Шесть файлов. Для шести файлов предлагается добавить реляционную базу данных.

Проблема номер один: **правило 3 зависимостей**. bmad-ralph намеренно
ограничивает себя тремя внешними зависимостями: cobra (CLI), yaml.v3
(конфигурация), fatih/color (цветной вывод). Это конкретное преимущество:
`CGO_ENABLED=0 go build` работает на всех платформах, бинарник ~10MB,
аудит безопасности — 3 пакета, обновление — 3 `go get -u`. SQLite — это
четвёртая зависимость, причём тяжёлая.

Проблема номер два: **CGO**. Стандартная Go-обёртка SQLite (mattn/go-sqlite3)
требует CGO. А `CGO_ENABLED=0` — обязательное условие для goreleaser, который
собирает бинарники для linux/darwin/windows, amd64/arm64. Альтернатива —
pure-Go реализация (modernc.org/sqlite), но это 500K+ строк сгенерированного
кода. Для инструмента, который хранит 6 файлов.

Проблема номер три: **человекочитаемость**. sprint-tasks.md можно открыть в
любом текстовом редакторе, посмотреть статус, подправить руками. Это не
теоретическое удобство — это реальный workflow: пользователь видит прогресс
прямо в редакторе, без dashboard и SQL-клиентов. Git diff показывает каждое
изменение статуса.

Проблема номер четыре: **пропорциональность**. Ruflo использует 12 SQLite
таблиц для 60+ агентов. Это оправдано — 60 агентов создают реальную
конкурентность, которая нуждается в транзакционной изоляции. Один
последовательный агент bmad-ralph не создаёт никакой конкурентности.

Аналогия: это как ставить промышленный сервер баз данных для записной книжки.
Технически возможно. Практически абсурдно.

---

## 4. Inter-Agent Messaging — почтовая система для агентов

### Что это простым языком

Агенты общаются друг с другом через message bus. Один агент говорит: "Я
взял файл config.go, не трогайте". Другой отвечает: "Понял, работаю с
runner.go". Как Slack для AI.

### Кто это делает

**Claude Code Agent Teams** — нативный `team_message()` для peer-to-peer
обмена. Агенты общаются напрямую, без координатора.

**Overstory** — SQLite WAL-mode mail с typed protocol. Каждое сообщение
типизировано: file-lock, finding, budget-update.

**AI Maestro** — AMP protocol для multi-machine mesh. 80+ агентов на
нескольких машинах.

**Agentrooms** — координация через @mentions. Агенты общаются текстовыми
упоминаниями, как в чате.

### Почему не подходит для bmad-ralph

Это самый короткий аргумент из десяти.

bmad-ralph запускает одного агента за раз. Один. Последовательно.

Messaging нужен, когда есть кому писать и кому читать. Когда агент один —
он пишет себе. Это как установить корпоративный мессенджер на компьютер
человека, который работает один в кабинете.

Файловая система *уже* является единственным каналом коммуникации: агент
читает sprint-tasks.md, пишет review-findings.md. При одном агенте конфликтов
доступа нет by design.

Теоретически, при переходе к параллельному runner (Growth backlog) messaging
становится полезным. Но даже тогда — append-only Town Wall (паттерн из
Goosetown) проще полноценного mailbox. Просто файл, куда все пишут в конец,
с mutex. Не нужен ни SQLite, ни typed protocol, ни message bus.

Вердикт: зависимость от паттерна, которого у нас нет (параллельный runner).
Чистый over-engineering.

---

## 5. Distributed Consensus (Raft/BFT) — голосование для одного

### Что это простым языком

Raft — это алгоритм распределённого консенсуса. Его придумали для
распределённых баз данных, чтобы несколько серверов могли договориться,
какая запись правильная. BFT (Byzantine Fault Tolerance) — ещё сложнее:
работает даже если часть узлов врёт или сошла с ума.

Некоторые fleet orchestrators используют эти алгоритмы для координации
AI-агентов.

### Кто это делает

**Ruflo** — 5 протоколов консенсуса, включая BFT. 60+ агентов "голосуют"
за решения.

**Overstory** — использует элементы FIFO merge queue, которая концептуально
близка к ordered consensus.

### Почему не подходит для bmad-ralph

Google SRE Book формулирует:

> "Use distributed consensus algorithms ONLY for operations where consistency
> is required across multiple nodes."

Solo dev на одной машине = zero nodes. Zero nodes to coordinate = zero need
for consensus.

Вот аналогия. Raft требует минимум 3 нод для кворума. Кворум — это
"большинство голосует за решение". Если ты один — за кого голосовать?
Это как организовать референдум для одного человека. Да, ты можешь
поставить избирательную урну, бюллетень, комиссию из самого себя,
наблюдателя (тоже себя). Формально всё корректно. Практически —
ты мог просто принять решение.

Даже "простой" Raft — это ~30 страниц формальной спецификации: leader
election, log replication, membership changes. Для CLI tool, который
записывает статус задачи в YAML файл.

Что достаточно для bmad-ralph:

- `sync.Mutex` — для однопроцессного CLI
- YAML файл — для persistence
- Git commits — для audit trail

Всё. Три строки описания вместо 30 страниц спецификации.

---

## 6. Tiered Watchdog — трёхуровневый мониторинг здоровья

### Что это простым языком

Tiered watchdog — это система мониторинга с эскалацией. Tier 0: daemon
проверяет heartbeat ("агент жив?"). Tier 1: AI triage ("что пошло не так?").
Tier 2: monitor agent ("глубокая диагностика"). Tier 3: зовём человека.

### Кто это делает

**Overstory** — полноценная 3-tier система. Daemon мониторит heartbeat каждого
агента, при отсутствии — AI triage пытается понять проблему, если не
справляется — monitor agent проводит глубокую диагностику, если и он не
справляется — escalation к человеку.

### Почему не подходит для bmad-ralph

bmad-ralph уже имеет всё необходимое для обнаружения проблем:

- **Stuck detection:** `consecutiveNoCommit` — счётчик итераций без коммита.
  Если агент крутится, но ничего не коммитит — это stuck. Работает.
- **Loop detection:** Jaccard similarity — сравнивает output текущей итерации
  с предыдущей. Если слишком похожи — агент зациклился. Работает.
- **Budget circuit breaker:** 80% бюджета — warning, 100% — emergency stop.
  Работает.
- **Human gates (G1-G6):** escalation к человеку на каждой задаче. Работает.

Tiered watchdog решает проблему мониторинга *множества* агентов. Когда у тебя
30 параллельных воркеров, ты не можешь следить за каждым лично — нужна
автоматизированная система эскалации.

Когда у тебя один агент — ты и есть watchdog. Stuck detection + Jaccard +
budget breaker + human gate = достаточно.

Watchdog-daemon предполагает tmux/отдельный процесс, что не переносимо на
Windows. Tier 1 AI triage тратит дополнительные токены на диагностику,
которую и так делает review-сессия.

Аналогия: ставить систему видеонаблюдения из 12 камер в однокомнатной
квартире. Можно, но ты и так видишь всю комнату из любой точки.

Пересмотреть при переходе к параллельному runner. До тех пор — не нужен.

---

## 7. Git-Backed State (Beads) — состояние через git commits

### Что это простым языком

Beads — паттерн из Gastown. Вся координация через git commits. Каждый агент
создаёт "bead" — пустой коммит с метаданными в structured commit message.
При crash — `git log` восстанавливает полное состояние системы. Элегантно:
git уже хранит историю, зачем придумывать свой persistence?

### Кто это делает

**Gastown** — Beads: каждое изменение состояния = git commit. При crash —
прочитай git log, восстанови state machine.

**Goosetown** — упрощённая версия Beads.

### Почему не подходит для bmad-ralph

Потому что текущий crash recovery уже работает лучше, чем у 15 из 19
проанализированных конкурентов.

Вот что есть сейчас:

- **RecoverDistillation** — проверяет intent file (phase="backup"|"write"|"commit"),
  выполняет rollback или завершает pending renames
- **RecoverDirtyState** — `git restore` через `GitClient.RestoreClean()`
- **ResumeExtraction** — `claude --resume` для возобновления прерванной сессии
- **DistillState** — JSON persistence в `.ralph/distill-state.json`
- **IntentFile** — WAL-подобный механизм для атомарности distillation

Это покрывает три основных crash-сценария: прерванная дистилляция, грязное
git-состояние, прерванная сессия. Каждый сценарий проверен в production.

Beads предлагает заменить это на git-based persistence. Преимущества Beads:
атомарность (git commit атомарен), версионирование (вся история в git log),
распределённость (git replicates). Но:

- Git history pollution — каждое изменение состояния = пустой коммит.
  Вместо чистой истории "feat: add parser" видишь сотни "bead: task-3-start",
  "bead: task-3-complete", "bead: distill-phase-backup".
- Parsing git log messages — хрупко. Один невалидный commit message ломает
  всё восстановление.
- Переписка работающего кода. IntentFile + DistillState работают. Они
  протестированы. У них есть coverage. Замена ради эстетики — антипаттерн.

Правило: не переписывай работающий recovery ради модного паттерна. Если
дом не горит, не надо менять пожарную сигнализацию на более красивую.

---

## 8. Полная автономия / Brownian Ratchet — "мусор — это нормально"

### Что это простым языком

Brownian ratchet — философия из multiclaude (Dan Lorenc, CEO Chainguard).
Идея: запусти N агентов параллельно, CI = односторонний клапан (ratchet).
Каждый PR, проходящий CI, мержится автоматически. "Most PRs can be garbage,
but the improvements accumulate." Хаос допустим, лишь бы CI не сломался.

> "Redundant work is cheaper than blocked work."

### Кто это делает

**Multiclaude** — CI-first approach. 5-15 параллельных агентов. Auto-merge
при зелёном CI. Без human review.

**Gastown** — похожая философия, но с merge-агентом (Refinery) как
дополнительным качественным слоем.

### Почему не подходит для bmad-ralph

Пять причин, и каждая самодостаточна.

**1. Ограниченный бюджет.** Brownian ratchet работает при неограниченных
ресурсах — неважно, что 70% работы в мусор, если ресурсы бесплатные. При
$200-500/мес бюджете на API, 70% wasted PRs = $140-350 выброшенных денег.
bmad-ralph контролирует каждый доллар через budget circuit breaker.

**2. Sequential dependency chains.** Если задача B зависит от задачи A,
запускать 5 агентов на задачу B бессмысленно — все 5 блокируются на A.
A bmad-ralph pipeline — это по определению последовательные зависимости.

**3. Семантическая корректность.** CI ловит синтаксические ошибки (компиляция,
lint), но не семантические. Gastown сам признаёт проблему "auto-merged failing
tests". Ratchet пропускает код, который компилируется, но делает не то.

Google DORA Report 2025:

> "90% AI adoption increase correlates with 9% climb in bug rates,
> 91% increase in code review time, and 154% increase in PR size."

**4. Архитектурная когерентность.** 5 агентов, решающих одну задачу 5 разными
способами, создают 5 архитектурных стилей в одном проекте. CI не проверяет
consistency of design. Через месяц codebase — лоскутное одеяло.

**5. Cognitive load на ревьювера.** Один человек должен review все PRs от
20 агентов. 20 PRs x 5 мин review = 100 мин. Если 70% garbage — 70 мин на
review мусора. Это два часа потраченного времени, которое METR уже показало
как 19% замедление.

Аналогия: метод Brownian ratchet — это как стрелять из дробовика в мишень
и радоваться, что хотя бы одна дробинка попала в десятку. Технически — да,
попадание есть. Практически — ты потратил весь заряд.

bmad-ralph делает ровно наоборот: один выстрел из винтовки с прицелом
(review + human gate + knowledge injection). Меньше throughput, но каждый
выстрел — в цель.

---

## 9. Dashboard/TUI — визуальный интерфейс

### Что это простым языком

Вместо CLI с текстовым выводом — красивый интерфейс. Kanban-доска с
колонками "Working", "Pending", "Review", "Merge". Графики, метрики,
real-time мониторинг. Как Jira, но для AI-агентов.

### Кто это делает

**Composio** — web dashboard на localhost:3000. 4 kanban lanes, интеллектуальная
аналитика (какой PR блокирует другие, какой CI failure — flaky test), агент
предлагает decisions, а не raw data.

**AMUX** — TUI с kanban в SQLite, headless API, десятки сессий.

**Claude Squad** — Go-based TUI для управления множественными терминальными
агентами. Каждый агент в отдельном tmux pane.

**OpenCode** — 95K GitHub stars, Bubble Tea TUI, 75+ провайдеров.

**Google Antigravity** — Mission Control IDE, визуальный координатор агентов.

### Почему не подходит для bmad-ralph

**CLI по дизайну.** bmad-ralph — это CLI утилита. Не IDE, не web app, не
desktop app. Это осознанное решение, не ограничение. CLI = zero frontend deps,
zero browser deps, zero UI framework deps. Работает в любом терминале, на
любой машине, через SSH.

**Overhead.** OpenCode использует Bubble Tea TUI — это десятки транзитивных
зависимостей. Pi имеет собственный pi-tui (дифференциальный рендеринг, ANSI,
IME support). Composio dashboard — full React web app. Оценка: добавление
TUI к bmad-ralph = ~45K строк кода overhead. Текущий bmad-ralph — ~8K строк.
TUI больше, чем весь проект.

**Один агент.** Dashboard полезен, когда мониторишь 30 параллельных агентов.
Тебе нужно видеть, кто где, кто застрял, где конфликт. Один последовательный
агент не нуждается в kanban-доске — его прогресс виден в sprint-tasks.md
(Markdown checkboxes) и в терминальном выводе.

**Метрики.** bmad-ralph уже имеет `MetricsCollector` (Go structs) — per-session
token tracking, latency, cost estimation. Данные доступны как JSON. Визуализация —
внешний инструмент (jq, gnuplot, whatever). Не нужно встраивать chart library
в CLI утилиту.

**UX цена.** TUI съедает терминальный scrollback (Armin Ronacher критиковал
это в OpenCode). Pi-tui решает проблему через собственный differential
rendering, но это отдельная библиотека. bmad-ralph — headless: запустил,
ушёл, вернулся, прочитал результат. TUI требует, чтобы ты сидел и смотрел.

Весь UI bmad-ralph — это stdin/stdout для human gates (approve/reject/edit).
Это правильный уровень интерфейса для инструмента, который работает
автономно.

---

## 10. Vibecoding — 225K строк без тестов

### Что это простым языком

Vibecoding — термин, появившийся в 2025: давай AI напишет всё, а мы не
будем особо проверять. "It vibes." 25% стартапов YC Winter 2025 имеют 95%+
AI-generated кодбейзы.

### Кто это делает

Множество проектов, которые используют AI-агентов без review pipeline,
без human gates, без knowledge lifecycle. Gastown 40K строк за 8 дней.
Ruflo 5800+ коммитов. Composio self-built за 8 дней.

### Почему философски несовместимо с bmad-ralph

bmad-ralph — это *анти-vibecoding*. Вся архитектура построена вокруг идеи,
что AI-код нужно проверять, исправлять, и учиться на ошибках.

**GitClear (211M строк кода, 2020-2024):**

- Refactoring упал с 25% до 10% изменений (60% снижение)
- Code duplication вырос с 8.3% до 12.3%
- Code churn (ревизия в течение 2 недель): 3.1% -> 5.7%
- 2024 — первый год, когда copy/paste превысил refactoring

**Масштаб проблемы:**

- 42% компаний отказались от AI-инициатив в 2025 (2x рост vs 2024)
- 80% AI-проектов не достигают целей
- 75% tech-компаний ожидают moderate-to-severe technical debt к 2026

> "Rescue engineering will be the hottest discipline in tech in 2026."

Vibecoding создаёт техдолг, который кто-то будет разгребать. bmad-ralph
создаёт knowledge — 142 паттерна в `.claude/rules/`, извлечённые из code
reviews 29 историй. Каждая следующая AI-сессия лучше предыдущей, потому
что агент получает конденсированный опыт всех предыдущих reviews.

Это не vibecoding. Это методичная, контролируемая, кумулятивная разработка.
Медленнее — да. Но код не нужно будет "спасать" через год.

Важная оговорка: **142 правила в `.claude/rules/` — это артефакт
dev-процесса, не фича утилиты**. bmad-ralph не продаёт "142 правила" как
product feature. Это побочный эффект того, что каждое code review
извлекает уроки и сохраняет их. Пользователь bmad-ralph получит свои
правила, свои паттерны, свой кумулятивный опыт — специфичный для его
проекта.

---

## Подробный разбор Composio: мощь, которую не нужно копировать

Composio Agent Orchestrator — наиболее зрелый fleet orchestrator на март 2026.
Разберём подробно, почему при всей его мощи bmad-ralph не должен его копировать.

### Что впечатляет

**84.6% CI success rate с self-correction.** Во время собственной разработки
Agent Orchestrator прошёл через 41 CI failure across 9 branches — все 41 были
self-corrected агентами. Один dashboard redesign прошёл через 12 CI
failure->fix циклов подряд. Это реально впечатляет: агент падает, читает
лог ошибки, чинит, пушит, и так 12 раз до победы.

**40 worktrees.** Пул worktrees больше числа агентов — переиспользование,
hot standby. Dashboard показывает 35 сессий одновременно в разных фазах.

**4-lane dashboard.** Working -> Pending -> Review -> Merge. Не просто
пассивное отображение — оркестратор сам является AI-агентом, который
интерпретирует состояние системы.

**Plugin-архитектура.** 8 заменяемых слотов: Runtime, Agent, Workspace,
Tracker, SCM, Notifier, Terminal, Lifecycle. Всё через TypeScript interface
и `PluginModule`. Хочешь Jira вместо GitHub — меняешь один плагин.

**Self-improvement loop.** Система логирует performance, запускает
retrospectives, определяет какие промпты дают лучший код. Цикл: agents
build features -> orchestrator observes -> adjusts management -> agents
build better features.

### Почему bmad-ralph не должен копировать

**Разные product classes.** Composio и bmad-ralph решают разные проблемы:

| | Composio | bmad-ralph |
|---|----------|------------|
| Вопрос | "Как сделать 50 задач за ночь?" | "Как сделать каждую следующую задачу лучше?" |
| Оптимизация | Throughput | Кумулятивное качество |
| Стоимость | $50-200/час | $5-50/sprint |
| Human involvement | PR review (post-factum) | Per-task gate (pre/post) |
| Knowledge | Stateless (нет lifecycle) | Extract -> Distill -> Inject |
| Целевая аудитория | Команды 10+ инженеров | Solo dev / малые команды |

Копировать 30 параллельных агентов Composio для solo dev — это как
купить автобус для ежедневных поездок на работу. Автобус мощнее
велосипеда, но для одного человека велосипед эффективнее.

**Composio не имеет knowledge lifecycle.** Каждый агент начинает "с нуля"
(если не считать CLAUDE.md в репо). Нет extract -> distill -> inject цикла.
Нет per-task human gates. Нет budget control. 30 агентов генерируют 30 PRs,
но не учатся на своих ошибках.

bmad-ralph, с одним агентом, за 29 reviewed историй накопил 142 паттерна
качества. Composio за 8 дней self-building — ноль паттернов. 40K строк кода
с 3288 тестами, но без кумулятивной памяти.

**Координационный overhead Composio съедает преимущество параллелизма.**
По данным Google Research, multi-agent degradation = 39-70% для последовательных
задач. Composio Planner пытается декомпозировать на независимые sub-tasks,
но не все задачи поддаются такой декомпозиции. При 30 агентах без human gates
каждый агент может внести subtle bug, который не ловится CI.

**tmux dependency.** Composio runtime = tmux. На Windows (WSL) это работает,
но не тестировано. bmad-ralph работает на Windows через WSL/NTFS с
протестированными quirks (CRLF hooks, go.exe paths). Portability — реальное
преимущество.

### Что стоит заимствовать

Не архитектуру, а конкретные идеи:

1. **CI failure injection** — самая ценная идея Composio. Низкая сложность,
   высокая ценность. bmad-ralph может запускать `go test ./...` после execute,
   и при failure инжектировать лог в следующую итерацию через
   `--append-system-prompt`. Это не fleet, это enhancement к sequential pipeline.

2. **Reactions-архитектура** — event-driven responses на внешние события.
   Идея для будущих gates: автоматическая реакция на GitHub CI status.

3. **Git worktree isolation** — уже в Growth backlog bmad-ralph. Но не 40
   worktrees, а 2-4 для волнового параллелизма в двухфазном планировщике.

---

## Подробный разбор Pi: что общего, что разного

Pi от Mario Zechner — полная противоположность Composio: минимализм как
религия. И именно поэтому Pi ближе по духу к bmad-ralph, чем любой fleet
orchestrator.

### Что общего

**Минимализм.** Pi: 4 инструмента, <1000 токенов system prompt.
bmad-ralph: 3 зависимости, ~8K LOC. Оба проекта осознанно отказываются
от раздутой архитектуры.

**CLI-first.** Pi — terminal agent. bmad-ralph — CLI утилита. Оба работают
в терминале, без IDE, без browser, без desktop app.

**File-based plans.** Zechner сознательно отказался от встроенного plan mode
в пользу markdown-файлов. bmad-ralph использует sprint-tasks.md. Pi
валидирует этот подход.

**YAGNI.** Zechner: "If I don't need it, it won't be built". bmad-ralph:
правило 3 зависимостей, без SQLite, без runtime abstraction. Одна философия.

**Скептицизм к AI hype.** Zechner: "Nobody knows yet how to do this properly.
We are all just throwing shit at the wall, declaring victory, while secretly
crying." bmad-ralph: per-task human gate, review каждой задачи, knowledge
extraction из ошибок. Оба проекта не верят, что AI "просто работает".

### Что разного

**Pi — runtime. bmad-ralph — orchestrator.** Pi *является* coding agent
(конкурирует с Claude Code). bmad-ralph *оркестрирует* Claude Code. Разные
слои стека.

| | Pi | bmad-ralph |
|---|---|---|
| Роль | Coding agent | Agent orchestrator |
| Конкурирует с | Claude Code, Codex, OpenCode | Composio, Gastown, OMC |
| Запускает LLM | Напрямую (20+ провайдеров) | Через Claude Code CLI |
| Язык | TypeScript | Go |
| Расширяемость | Extensions, Skills, Templates | Knowledge lifecycle |

**Pi отвергает MCP.** Zechner считает MCP "7-9% контекста на token overhead
для редко используемых инструментов". bmad-ralph работает через Claude Code,
который активно использует MCP. Отказ от MCP для bmad-ralph бессмыслен —
это решение Claude Code, не наше.

**Pi — YOLO security.** Никаких permissions, sandbox бессмысленен при наличии
bash. bmad-ralph оркестрирует автономные сессии — gates и permission boundaries
необходимы.

**Pi — multi-provider.** 20+ LLM-провайдеров, context handoff между
провайдерами mid-session. bmad-ralph привязан к Claude Code. Это осознанный
trade-off: глубокая интеграция с одним рантаймом vs поверхностная с семью.

### Что заимствовать из Pi

1. **Минимизация промптов.** Pi доказал, что <1000 токенов достаточно для
   coding agent. Для bmad-ralph: пересмотреть plan.md и review.md на предмет
   redundancy. Каждый токен промпта должен доказать свою необходимость.

2. **Session branching.** Pi позволяет branch-and-rewind сессий. Для bmad-ralph
   аналог — git checkpoint перед каждой фазой (уже есть в runner).

---

## 22 новых инструмента ПОДТВЕРЖДАЮТ стратегию bmad-ralph

Вторая волна исследования добавила 22 новых инструмента к 19 из первой.
Что показательно: **все 22 решают ту же проблему — throughput — а не quality**.

### Claude Squad, Agent Farm, MCO — throughput tools

**Claude Squad** — Go-based TUI для управления множественными сессиями Claude
Code. Каждый агент в отдельном tmux pane с worktree. Популярный, простой,
удобный. Но: session manager, не quality manager. Нет review, нет knowledge,
нет gates.

**Agent Farm** — Python, 20+ параллельных Claude Code агентов с lock-based
координацией. Специализация: sweep-паттерн (массовое применение правил ко
всем файлам). Полезно для bulk operations, но нет per-task quality control.

**MCO (Multi-CLI Orchestrator)** — единственный инструмент, фокусирующийся
на cross-agent consensus. Одна задача отправляется Claude + Codex + Gemini
параллельно, результаты агрегируются. Интересно, но это не quality — это
diversity of opinion.

### Паттерн: все увеличивают пропускную способность

Вот что делают новые инструменты:

| Инструмент | Что делает | Quality control |
|-----------|-----------|----------------|
| Claude Squad | Параллельные tmux сессии | Нет |
| Agent Farm | Lock-based parallel agents | CI only |
| Agentrooms | @mention координация | Нет |
| Symphony of One | MCP coordination hub | Нет |
| MCO | Cross-model consensus | Diversity, не quality |
| Maestro Gemini | 12 subagents, 4-phase | Phase gates, но нет knowledge |
| Amp | Oracle + subagents | Auto-escalation |
| Cursor Background | 8 parallel + cloud VMs | Async, нет per-task review |

Ни один из 22 не имеет:

- Knowledge lifecycle (extract -> distill -> inject)
- Per-task human gates с feedback injection
- Budget circuit breaker с per-task cost tracking
- Similarity-based loop detection (Jaccard)

Это подтверждает стратегическое позиционирование bmad-ralph: рынок
насыщен throughput tools. Quality tools — дефицит.

### Memorix и Grov — knowledge trend

Два интересных проекта:

**Memorix** — cross-agent memory через MCP, работающая across 10 IDE.
Первый инструмент, решающий проблему потери знаний при смене AI tool.
Но: persistence across *tools*, не across *sessions*. bmad-ralph решает
persistence across sessions с lifecycle (extract -> distill -> inject).

**Grov** — shared reasoning memory поверх Claude Code. Не просто факты,
а цепочки рассуждений. Если Claude однажды решил проблему определённым
способом, Grov кеширует reasoning path.

Оба подтверждают: knowledge management становится differentiator. Из 40+
систем полный knowledge lifecycle (extract -> distill -> inject) имеет
только bmad-ralph.

---

## Cross-model verification (MCO/Zencoder) — интересно, но не сейчас

### Что это

Идея: одна задача отправляется нескольким моделям параллельно. Claude пишет
код, GPT критикует. Или наоборот. Blind spots одной модели компенсируются
другой.

### Кто делает

**MCO** — fan-out: одна задача -> Claude + Codex + Gemini. Результаты в
JSON, SARIF, PR-ready Markdown. Wall-clock time = slowest agent.

**Zencoder Zenflow** — RED/GREEN/VERIFY loops. Cross-model verification:
Claude критикует код, написанный GPT (и наоборот). +20% code correctness
по internal данным.

### Почему пока не для bmad-ralph

**Привязка к Claude Code.** bmad-ralph запускает claude CLI как subprocess.
Для cross-model нужно запускать ещё codex CLI или gemini CLI. Это ещё два
рантайма, каждый со своими quirks, flags, output format. Без runtime
abstraction (которую мы отклонили в паттерне 2) это нереализуемо чисто.

**Cost.** Каждая задача стоит в 2-3 раза дороже — два-три вызова вместо
одного. При budget control это критично.

**Промпты.** Все промпты bmad-ralph написаны для Claude. Переписывать
review.md для GPT или Gemini — отдельный проект.

**Но идея ценная.** Если когда-либо bmad-ralph получит runtime abstraction
(а это может случиться при реальном use case для второго рантайма), cross-model
verification для review pipeline — первый кандидат на реализацию. Claude
пишет код, другая модель ревьюит — это снижает blind spots.

Конкретно Zenflow показывает +20% code correctness. Это ненулевая величина.
Но она получена из internal данных Zencoder, не из рецензированного
исследования. И 20% correctness при удвоении стоимости — спорный ROI.

Вердикт: записать в Growth backlog. Не реализовывать до появления
runtime abstraction.

---

## Итоговая таблица отклонённых паттернов

| # | Паттерн | Главный аргумент | Ключевое доказательство |
|---|---------|-----------------|------------------------|
| 1 | Fleet/Swarm | 39-70% degradation на sequential tasks | Google Research 2025 |
| 2 | Runtime Abstraction | YAGNI — один рантайм, вся логика привязана | Spolsky: architecture astronauts |
| 3 | SQLite State | 3 deps rule, CGO, 6 файлов != database | Правило пропорциональности |
| 4 | Inter-Agent Messaging | Один агент, некому писать | Логическая невозможность |
| 5 | Distributed Consensus | Solo dev = 0 нод для консенсуса | Google SRE Book |
| 6 | Tiered Watchdog | Stuck detection уже работает | Достаточность существующего |
| 7 | Git-Backed State | Текущий recovery лучше 15/19 конкурентов | Working code > elegant code |
| 8 | Brownian Ratchet | 70% wasted work при ограниченном бюджете | METR -19%, CodeRabbit 1.7x |
| 9 | Dashboard/TUI | CLI by design, ~45K LOC overhead | Zero frontend deps |
| 10 | Vibecoding | Философская несовместимость | GitClear: 60% drop in refactoring |

---

## Главный вывод

bmad-ralph дифференцируется через **глубину quality pipeline** (knowledge
lifecycle, human gates, cost observability), а не через **ширину
параллелизма** (fleet, swarm, peer-to-peer).

Рынок насыщен инструментами для throughput. Claude Squad, Agent Farm, MCO,
Composio, Gastown, Ruflo — все решают "как запустить больше агентов
одновременно". Ни один не решает "как сделать каждую следующую сессию
лучше предыдущей".

Текущая архитектура правильная:

1. **Sequential pipeline** — оптимален по данным Google Research
2. **Single agent per task** — 39-70% эффективнее multi-agent на sequential work
3. **Human gate** — единственный надёжный способ предотвратить compounding errors
4. **3 зависимости** — портируемость, аудируемость, простота
5. **Filesystem state** — человекочитаемо, git-trackable, zero overhead
6. **Knowledge lifecycle** — уникальная в экосистеме feature

Что стоит заимствовать (selective adoption, не architectural change):

- **CI failure injection** — enhancement к sequential pipeline, не fleet
- **Model routing (Ecomode)** — оптимизация стоимости, не architectural change
- **Git worktree isolation** — в Growth backlog для 2-4 worktrees, не 40

Всё остальное — architecture astronautics для данного масштаба проекта.

---

_Источники: Google Research (VentureBeat/Fortune), METR arXiv:2507.09089,
CodeRabbit State of AI Code, Google DORA 2025, GitClear 211M LOC,
LinearB 8.1M PRs, Google SRE Book, Raft Paper (Ongaro & Ousterhout 2014),
Joel Spolsky "Architecture Astronauts" (2001/2008), Jeff Atwood "Coding Horror",
Chainguard/Gastown, Composio/Agent Orchestrator, Pi/mariozechner.at,
missed-analogs.md (22 new tools), architectural-patterns-analysis.md (10 patterns)._
