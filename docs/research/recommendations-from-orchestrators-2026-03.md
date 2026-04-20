# Что заимствовать из мультиагентных оркестраторов: итоговый анализ

_Дата: 2026-03-10. Синтез 3 параллельных анализов (архитектурные паттерны, практические фичи, стратегия). Источник: [19 оркестраторов](multi-agent-orchestrators-comparison-2026-03.md)._

---

## 1. Честная оценка bmad-ralph

### 1.1 РЕАЛЬНЫЕ уникальные преимущества

**Knowledge lifecycle (Extract -> Distill -> Inject).**
Из 19 систем bmad-ralph единственная с полным циклом: review findings -> LEARNINGS.md -> distillation (бюджет 200 строк) -> injection в промпт следующей сессии. Ruflo имеет self-learning (LRU + SQLite), Gastown — Seancing, Kilo Code — Memory Bank — но ни одна не имеет автоматической дистилляции с бюджетом.

Оговорка: lifecycle работает ТОЛЬКО при длительном использовании на одном проекте. На коротком спринте (1-3 дня) — overhead без отдачи.

**Per-task human gates (G1-G6) с feedback injection.**
Ни одна из 19 систем не имеет 6-уровневой системы ворот с approve/reject/edit и инъекцией текстового feedback. Composio имеет PR review, Overstory — Tier 4 escalation, Goosetown — orchestrator review. Всё грубее.

**Budget circuit breaker.**
Двухпороговый (80% warn / 100% emergency) с MetricsCollector, per-session token tracking, pricing tables. Gastown тратит $100+/час без видимости. Agent Teams — $7.80/задача без мониторинга.

**Stuck detection (consecutiveNoCommit + Jaccard similarity).**
Jaccard на скользящем окне предотвращает зацикливание. Аналог — только у Ruflo/ccswarm (self-reflection), но на уровне стратегии, не тактики.

### 1.2 Что ПРЕУВЕЛИЧЕНО

**"142+ scoped rules" — НЕ фича утилиты.**
142 правила в `.claude/rules/` — результат ручного code review РАЗРАБОТЧИКАМИ самого bmad-ralph. Утилита НЕ генерирует scoped rules для пользователей. Генерирует только LEARNINGS.md через extraction + distillation.

**"BMad Method Integration" — нишевая привязка.**
Роли (PO, Architect, Dev), epics/stories/tasks захардкожены в промпты. Пользователь с Kanban/Shape Up/ad-hoc получает меньше ценности. Из 19 конкурентов ни один не привязан к конкретному SDLC — это скорее их преимущество в гибкости.

**"Sequential simplicity = zero merge conflicts" — bottleneck, упакованный как преимущество.**
Конфликтов нет — правда. Но на 50 задачах = 2-3 часа sequential. Composio делает то же за 10-15 минут. Простота ценна, но bottleneck ≠ преимущество.

### 1.3 Где bmad-ralph ОБЪЕКТИВНО слабее

| Область | bmad-ralph | Лучшие конкуренты | Разрыв |
|---------|------------|-------------------|--------|
| Throughput | 1 агент (sequential) | Composio: 30, Ruflo: 60+ | 30-60x |
| Git isolation | Один рабочий каталог | 7/11 используют worktrees | Стандарт индустрии |
| CI integration | Нет auto-fix | Composio: CI failure injection | Manual vs auto |
| Runtime support | Claude Code only | Overstory: 7+ runtime | lock-in |
| Model routing | Одна модель на execute | OMC/Ruflo: Ecomode | Cost overhead |

---

## 2. Менять ли архитектуру?

### **НЕТ.** Точечное заимствование — правильная стратегия.

Сравнение с TOP-3:

| Аспект | bmad-ralph | Composio (fleet) | Goosetown (phased) | Overstory (agnostic) |
|--------|-----------|-------------------|--------------------|-----------------------------|
| Throughput | 1 task/iter | 30 parallel | 5-15 phased | 5-20 parallel |
| Quality | 6 gates + LLM review | CI auto-fix | Review phase | 4-tier watchdog |
| Knowledge | Extract→Distill→Inject | Нет | Skills (ручные) | Instruction overlays |
| Cost control | Budget breaker | Нет | Нет | Нет |

**Обоснование:**

1. **Разные product classes.** Fleet orchestrators (Composio, Ruflo) решают throughput-задачу. bmad-ralph решает quality-задачу. Это разные пользователи.

2. **Эволюция, не революция.** Phased parallel (модель Goosetown) добавляется ПОВЕРХ sequential core. Human gates, knowledge lifecycle, budget control — сохраняются.

3. **Sequential core = конкурентное преимущество.** Per-task gates и knowledge injection работают ТОЛЬКО в sequential pipeline. В fleet нет смысла в per-task approval.

4. **Смена на fleet = потеря дифференциации.** bmad-ralph как "ещё один fleet orchestrator" проиграет Composio (40K LOC, 3288 тестов).

---

## 3. Что заимствовать: 12 фич с приоритизацией

### Таблица приоритетов

| # | Фича | Источник | Priority | Effort | Дни | Зависимости |
|---|-------|----------|----------|--------|-----|-------------|
| 1 | CI Failure Injection | Composio, Multiclaude | **10** | S | 4 | — |
| 2 | Execute Timeout | Overstory (watchdog) | **9** | S | 1 | — |
| 3 | DOING/BLOCKED Task Markers | Code-Conductor, AgentPlane | **8** | S | 2 | — |
| 4 | Model Routing (Ecomode) | OMC, Ruflo | **7** | S | 3 | — |
| 5 | Auto-approve при CI green | Multiclaude, Composio | **7** | S | 3 | #1 |
| 6 | Phase 1 Human Gate | Goosetown (phase gates) | **7** | S | 0.5 | plan/ v2 |
| 7 | Summary-Based Batch Review | Goosetown (review phase) | **6** | S | 3 | — |
| 8 | Execution Profiles | OMC (5 режимов) | **5** | S | 2 | #4, #5 |
| 9 | Crash Recovery Checkpoint | Gastown (Beads) | **4** | S | 2 | — |
| 10 | Git Worktree Isolation | Composio, Conductor | **4** | L | 20 | #3 |
| 11 | Append-Only Coordination Log | Goosetown (Town Wall) | **3** | S | 2 | #10 |
| 12 | 2-Tier Merge Resolution | Overstory (4-tier queue) | **3** | M | 5 | #10 |

---

### Фича 1: CI Failure Injection (Priority 10)

**Суть:** После execute запустить CI (тесты, линтер). При падении — инжектировать stderr в промпт через `--append-system-prompt`, retry execute. Только после исчерпания CI-retry — LLM review.

**Почему P0:** Максимальный ROI. CI feedback детерминирован, $0 за итерацию (vs $0.50-2 за LLM review), ловит compile/test errors до review. Механизм feedback injection уже реализован.

```go
// runner/ci.go
type CIRunner interface {
    Run(ctx context.Context, dir string) (*CIResult, error)
}

type CIResult struct {
    Passed   bool
    Stdout   string
    Stderr   string
    ExitCode int
    Duration time.Duration
}

type ExecCIRunner struct {
    Command string        // e.g. "make test"
    Timeout time.Duration
}

// config/config.go
CICommand    string `yaml:"ci_command"`     // пустая = отключено (default)
CIMaxRetries int    `yaml:"ci_max_retries"` // default: 2
CITimeout    int    `yaml:"ci_timeout"`     // секунды, default: 300
```

Flow: `execute → CI → fail? → inject stderr + retry (до CIMaxRetries) → всё ещё fail? → LLM review`

Трудозатраты: 4 дня. 2 файла (ci.go + ci_test.go), ~120 LOC production, ~200 LOC tests. 0 новых deps.

---

### Фича 2: Execute Timeout (Priority 9)

**Суть:** `context.WithTimeout` на execute сессию. Защита от зависших Claude-процессов.

```go
// config/config.go
ExecuteTimeout int `yaml:"execute_timeout"` // секунды, 0 = без лимита (default)

// runner/runner.go
func (r *Runner) sessionContext(ctx context.Context) (context.Context, context.CancelFunc) {
    if r.Cfg.ExecuteTimeout > 0 {
        return context.WithTimeout(ctx, time.Duration(r.Cfg.ExecuteTimeout)*time.Second)
    }
    return ctx, func() {}
}
```

Трудозатраты: 1 день, ~15 LOC production.

---

### Фича 3: DOING/BLOCKED Task Markers (Priority 8)

**Суть:** Расширить sprint-tasks.md: `[>]` (doing), `[!]` (blocked). Runner записывает маркеры в реальном времени. Позволяет мониторить через `cat sprint-tasks.md`. Необходим для будущего parallel runner.

```go
// config/constants.go
TaskDoingRegex   = regexp.MustCompile(`^-\s+\[>\]\s+`)
TaskBlockedRegex = regexp.MustCompile(`^-\s+\[!\]\s+`)

// runner/task_status.go
func MarkTaskDoing(tasksFile, taskDesc string) error {
    return replaceCheckbox(tasksFile, taskDesc, "[ ]", "[>]")
}

func MarkTaskBlocked(tasksFile, taskDesc string) error {
    return replaceCheckbox(tasksFile, taskDesc, "[>]", "[!]")
}
```

Трудозатраты: 2 дня. Обратная совместимость: `[ ]` и `[x]` сохраняют семантику.

---

### Фича 4: Model Routing / Ecomode (Priority 7)

**Суть:** Расширить `selectReviewModel()` на execute. Лёгкая модель для простых задач, автоэскалация при 2 провалах.

```go
// config/config.go
ModelExecuteLight    string `yaml:"model_execute_light"`     // пустая = отключено
ExecuteLightMaxLines int    `yaml:"execute_light_max_lines"` // порог простоты

// runner/runner.go
func selectExecuteModel(cfg *config.Config, taskText string, isGate bool, consecutiveFails int) string {
    if isGate || cfg.ModelExecuteLight == "" || consecutiveFails >= 2 {
        return cfg.ModelExecute
    }
    if len(strings.Split(strings.TrimSpace(taskText), "\n")) <= cfg.ExecuteLightMaxLines {
        return cfg.ModelExecuteLight
    }
    return cfg.ModelExecute
}
```

Трудозатраты: 3 дня. Паттерн уже установлен (selectReviewModel). ~20-25% экономия API costs.

---

### Фича 5: Auto-approve при CI green (Priority 7)

**Суть:** Если CI проходит + diff < порога + не GATE-задача — auto-approve без human gate.

```go
// config/config.go
AutoApproveCIGreen  bool `yaml:"auto_approve_ci_green"`       // false (default)
AutoApproveMaxDiff  int  `yaml:"auto_approve_max_diff_lines"` // default: 100

// runner/runner.go
func (r *Runner) shouldAutoApprove(ciResult *CIResult, diffLines int, isGate bool) bool {
    if !r.Cfg.AutoApproveCIGreen || isGate || ciResult == nil || !ciResult.Passed {
        return false
    }
    return diffLines <= r.Cfg.AutoApproveMaxDiff
}
```

Трудозатраты: 3 дня. Зависит от #1 (CIRunner).

---

### Фича 6: Phase 1 Human Gate (Priority 7)

**Суть:** `--gate` после Phase 1 планирования — показать epic_plan.md, ждать approve перед дорогой Phase 2.

Трудозатраты: 0.5 дня. `gates.Prompt` уже существует. Зависит от plan/ v2.

---

### Фича 7: Summary-Based Batch Review (Priority 6)

**Суть:** Вместо per-task review — batch review N задач одним промптом (summary + sample). Альтернативный режим, не замена per-task review.

Трудозатраты: 3 дня. Новый промпт + агрегация.

---

### Фича 8: Execution Profiles (Priority 5)

**Суть:** Предустановленные наборы config defaults: `quick` (light model, no review, auto-approve), `normal`, `strict` (Opus, mandatory gate, CI required).

```go
// config/profiles.go
var profiles = map[string]Profile{
    "quick":  {Values: map[string]any{"gates_enabled": false, "review_every": 0}},
    "normal": {Values: map[string]any{}},
    "strict": {Values: map[string]any{"gates_enabled": true, "gates_checkpoint": 1, "ci_command": "make test"}},
}

// config/config.go
Profile string `yaml:"profile"` // quick | normal | strict
```

Трудозатраты: 2 дня. Не новый код — config presets.

---

### Фичи 10-12: Git Worktree Isolation + Coordination + Merge (Growth)

**Суть:** Параллельное выполнение задач в изолированных worktrees. Wave barrier между волнами.

```go
// runner/worktree.go
type WorktreeManager interface {
    Create(ctx context.Context, taskName string) (path string, err error)
    Remove(ctx context.Context, path string) error
    MergeBack(ctx context.Context, path string) error
}

var ErrMergeConflict = errors.New("runner: merge conflict")
```

Merge: 2-tier (auto git merge → human gate при конфликте). AI resolution (Overstory tiers 2-3) отвергнут как ненадёжный.

Трудозатраты: 27 дней суммарно. 0 новых зависимостей. Сложности:
- Thread-safe MetricsCollector (sync.Mutex)
- LEARNINGS.md — shared через main worktree (read-only из worker)
- Parallel human gates UX — нерешённая проблема
- Wave barrier (все задачи волны N merged до волны N+1)

---

## 4. Антирекомендации: что НЕ заимствовать

### Runtime Abstraction (Overstory AgentRuntime)

Промпты, knowledge lifecycle, --resume, --append-system-prompt — всё Claude-specific. Абстрагирование = переписать ВСЮ бизнес-логику. YAGNI при единственном runtime.

### SQLite State (Ruflo, Overstory, AMUX)

Нарушает правило 3 deps. CGO_ENABLED=0 несовместим с mattn/go-sqlite3. sprint-tasks.md — человекочитаем, git-trackable. SQLite для 5 файлов = overengineering.

### Inter-Agent Messaging (Overstory SQLite mail, Agent Teams team_message)

Файловая координация через worktrees + merge достаточна. SQLite protocol для 3-5 агентов = overengineering.

### 60+ Agents / Swarm (Ruflo)

O(N^2) coordination overhead. Google Research: multi-agent degrades на последовательных задачах. bmad-ralph = solo dev tool.

### Полная автономия без gates (Multiclaude, Code-Conductor)

CI-ratchet ("если зелёный — merge") = wasted work как architectural trade-off. Несовместимо с quality focus.

### Dashboard/TUI (AMUX, Conductor, OpenCode)

TUI (Bubble Tea, 45K LOC в OpenCode) = отдельный продукт. Town Wall (append-only log) даёт 80% visibility при 5% effort.

### Vibecoding at scale (Gastown: 225K LOC за 17 дней)

75K строк без тестов. Философски несовместимо с quality-first подходом.

---

## 5. Дорожная карта

### Фаза 1: Quick Wins (0-3 месяца, ~17 дней)

```
Неделя 1:
  [#2] Execute Timeout (1 день)         ← нет зависимостей
  [#1] CI Failure Injection (4 дня)     ← нет зависимостей

Неделя 2:
  [#3] DOING/BLOCKED Markers (2 дня)    ← нет зависимостей
  [#4] Model Routing (3 дня)            ← нет зависимостей

Неделя 3:
  [#5] Auto-approve CI green (3 дня)    ← зависит от #1
  [#6] Phase 1 Gate (0.5 дня)           ← зависит от plan/ v2
  [#9] Crash Recovery Checkpoint (2 дня) ← нет зависимостей

Итого: 15.5 дней, 0 новых зависимостей
```

Результат: 30-50% экономия API costs, timeout safety, CI auto-fix, observability.

### Фаза 2: Polish (3-4 месяца, ~5 дней)

```
  [#7] Batch Review (3 дня)             ← нет зависимостей
  [#8] Execution Profiles (2 дня)       ← зависит от #4, #5
```

### Фаза 3: Parallel Foundation (5-8 месяцев, ~27 дней)

```
Блок A (3 недели):
  [#10] Git Worktree Isolation (20 дн)  ← зависит от #3

Блок B (1 неделя):
  [#11] Coordination Log (2 дня)        ← зависит от #10
  [#12] 2-Tier Merge (5 дней)           ← зависит от #10
```

Результат: 3-5x throughput для крупных проектов (>20 задач).

### Граф зависимостей

```
#2 (Timeout)  ─────────────────────────────────────┐
#1 (CI) ──────────── #5 (Auto-approve) ── #8 (Profiles)
#3 (Markers) ──────── #10 (Worktree) ──┬── #11 (Log)
#4 (Ecomode) ──────── #8 (Profiles)    └── #12 (Merge)
#6 (Phase Gate) ────────────────────────────────────┘
#7 (Batch Review) ──────────────────────────────────┘
#9 (Checkpoint) ────────────────────────────────────┘
```

### Итого

| Фаза | Фичи | Дни | Новые deps | Результат |
|-------|-------|-----|------------|-----------|
| 1 | #1-6, #9 | 15.5 | 0 | CI auto-fix, Ecomode, timeout, observability |
| 2 | #7-8 | 5 | 0 | Batch review, `ralph run --profile quick` |
| 3 | #10-12 | 27 | 0 | 3-5x throughput через worktree parallelism |
| **Всего** | **12** | **47.5** | **0** | Sequential → phased parallel orchestrator |

---

## 6. Главные риски

**Claude Code lock-in.** Если Claude Code станет deprecated — bmad-ralph теряет единственный runtime. Митигация: мониторить, optional adapter для OpenCode в Phase 2 (6-12 мес).

**Throughput gap.** Для 100+ задач sequential слишком медленен. Митигация: Фаза 3 (worktree parallelism) = 3-5x.

**Knowledge lifecycle ceiling.** LEARNINGS.md с бюджетом 200 строк = ~100 правил. При 500+ reviews — переполнение. Митигация: structured knowledge base, auto-archiving.

---

## 7. Стратегический вывод

bmad-ralph конкурирует не скоростью (Composio: 30 агентов), не гибкостью (Overstory: 7 runtime), а **кумулятивным качеством**: knowledge lifecycle + human gates + budget control.

Из 10 архитектурных паттернов, обнаруженных в 19 оркестраторах:
- **2 реализовать немедленно** (CI injection, execute timeout) — S effort, high ROI
- **5 реализовать в следующих спринтах** (ecomode, markers, auto-approve, phase gate, batch review)
- **3 реализовать как Growth** (worktree, coordination log, merge resolution)
- **7 НЕ реализовывать** (runtime abstraction, SQLite, messaging, swarm, TUI, Beads, tiered watchdog)

Фундаментальный принцип: **не копировать fleet orchestrators**. Заимствовать конкретные механизмы, сохраняя архитектурную идентичность. Один агент, делающий правильные вещи с knowledge accumulation, через 6 месяцев производит более качественный код, чем 30 агентов без knowledge lifecycle.

---

## Ссылки

- [Сравнительный отчёт 19 оркестраторов](multi-agent-orchestrators-comparison-2026-03.md)
- [Детальный анализ 10 архитектурных паттернов](architectural-patterns-analysis.md)
- [Практические фичи с Go-скетчами](actionable-features-from-orchestrators-2026-03.md)
- [Стратегический анализ архитектуры](strategic-architecture-analysis-2026-03.md)
