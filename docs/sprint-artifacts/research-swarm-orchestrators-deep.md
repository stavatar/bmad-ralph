# Deep Research: Swarm-оркестраторы Claude Code

Дата: 2026-03-15

---

## 1. Обзор исследованных проектов

| Проект | Автор | Язык | GitHub | Философия |
|--------|-------|------|--------|-----------|
| **ccswarm** | nwiizo | Rust | [nwiizo/ccswarm](https://github.com/nwiizo/ccswarm) | Template-based delegation + Git worktree isolation |
| **multiclaude** | Dan Lorenc (Chainguard) | Go | [dlorenc/multiclaude](https://github.com/dlorenc/multiclaude) | Brownian ratchet: CI = gate, redundancy > blocking |
| **Ralph Playbook** | Clayton Farr | Bash/Markdown | [ClaytonFarr/ralph-playbook](https://github.com/ClaytonFarr/ralph-playbook) | File-based state, backpressure-driven convergence |
| **Ralph Orchestrator** | Mikey O'Brien | Python | [mikeyobrien/ralph-orchestrator](https://github.com/mikeyobrien/ralph-orchestrator) | Hat-based loop + Git checkpointing + loop detection |

---

## 2. ccswarm (nwiizo)

### 2.1 Архитектура

- **Язык**: Rust (crate на crates.io), версия 0.4.3
- **Ядро**: `ProactiveMaster` оркестратор с type-state pattern
- **Координация**: channel-based message-passing, **zero shared state**, без блокировок
- **Провайдеры**: 5 штук (Claude Code, Aider, ClaudeAPI, Codex, Custom)
- **Изоляция**: каждый агент в своём Git worktree (frontend, backend, devops ветки)

### 2.2 Модули

```
src/
  orchestrator/   -- ProactiveMaster (type-state + channels)
  agent/          -- Agent types (Frontend, Backend, DevOps, QA)
  session/        -- Session management + persistence
  template/       -- Template system (variable substitution)
  subagent/       -- Parallel execution
  acp_claude/     -- Claude ACP integration
  tui/            -- Terminal UI (crossterm)
  resource/       -- Resource monitoring
```

### 2.3 Координация swarm сессий

- `ProactiveMaster` анализирует задачи через pattern matching и делегирует специализированным агентам
- Channel-based orchestration: агенты общаются через каналы сообщений, НЕ через shared memory
- `ai-session MessageBus`: нативная система координации с session-aware communication
- Session persistence: автоматическое сохранение состояния сессий, crash recovery

### 2.4 Failure isolation

- Каждый агент изолирован в своём worktree -- падение одного не затрагивает остальных
- Session persistence обеспечивает crash recovery (заявлено 87.5% test success rate)
- Auto-Accept Mode с risk assessment для безопасной автоматизации
- **НО**: оркестратор coordination loop **не полностью реализован** (alpha-стадия)
- Нет явного retry/fallback паттерна на уровне задач в документации

### 2.5 Shared state

- **Принципиально отсутствует.** Zero shared state -- ключевое архитектурное решение
- Координация только через message-passing (каналы)
- MessageBus обеспечивает 93% экономии токенов (context compression)

### 2.6 Knowledge sharing

- Template system с variable substitution -- шаблоны промптов переиспользуются
- Session persistence позволяет resume/fork/checkpoint сессий
- Нет явного механизма shared learnings между агентами

### 2.7 Dependency management

- Нет явного DAG или dependency graph между задачами
- Делегирование идёт от Master к специализированным агентам по типу задачи
- Параллелизм через worktrees, но без формального tracking зависимостей

---

## 3. multiclaude (Dan Lorenc)

### 3.1 Архитектура

- **Язык**: Go
- **Установка**: `go install github.com/dlorenc/multiclaude/cmd/multiclaude@latest`
- **Зависимости**: tmux, git, gh (authenticated)
- **Философия**: "Brownian ratchet" -- случайное движение конвертируется в прогресс через однонаправленный механизм (CI)
- **Self-hosting**: проект написан самими агентами multiclaude

### 3.2 Компоненты

Три роли:
1. **Supervisor** -- "диспетчерская вышка": мониторит воркеров, замечает зависших, отправляет nudge-сообщения
2. **Workers** -- исполнители: получают задачу, делают PR, самоуничтожаются
3. **Merge Queue** -- "вышибала": следит за PR, мёрджит при зелёном CI, спавнит fix-it воркера при красном

### 3.3 Daemon: 4 цикла (каждые ~2 минуты)

| Цикл | Описание |
|------|----------|
| **Health check** | Проверяет жив ли агент (tmux window), воскрешает при закрытии, cleanup при провале |
| **Message router** | Агенты общаются через JSON-файлы на диске, daemon печатает сообщения в tmux-окно получателя |
| **Wake/nudge** | Периодически "тыкает" агентов: "как дела с той фичей?" |
| **Worktree refresh** | Обновляет ветки всех агентов от main, ребейзит до появления merge-конфликтов |

### 3.4 Failure handling

**CI Red --> Fix-it Worker:**
- Merge Queue мониторит статусы PR
- При красном CI -- автоматически спавнит fix-it worker
- Daemon регулярно спрашивает planner проверить статус PR
- При обнаружении failing PR, planner назначает фикс **оригинальному воркеру**
- Не спрашивает разрешения: зелёный = мёрдж, красный = фикс

**Agent Death:**
- Health check loop обнаруживает мёртвые tmux-окна
- Попытка воскрешения (resurrect)
- При провале воскрешения -- cleanup

**Философия**: "redundant work is cheaper than blocked work" -- дублирование дешевле блокировки

### 3.5 Parallel sessions

- Каждый агент -- отдельное tmux-окно + отдельный git worktree
- Агенты видят друг друга и могут отправлять сообщения
- Два режима:
  - **Singleplayer (Gastown)**: все PR автоматически мёрджатся без review
  - **Multiplayer**: teammates могут ревьюить код

### 3.6 Dependency management

- **Нет формального dependency graph.** Задачи параллельны по умолчанию
- Конфликты решаются через CI: если тесты проходят -- мёрдж, если нет -- фикс
- Worktree refresh loop ребейзит ветки, предотвращая merge-конфликты ДО того как они станут критичными
- "If tests pass, ship it; if tests fail, fix it"

### 3.7 Context/Knowledge sharing

- **Между агентами**: JSON-файлы на диске, daemon маршрутизирует сообщения
- **Agent definitions**: `.multiclaude/agents/` -- Markdown файлы с frontmatter (name, description, tools, model)
- **Shared codebase**: все агенты работают на одном репо (разные worktrees)
- Нет явного механизма accumulated learnings -- знания распространяются через мёрджи в main

---

## 4. Ralph Playbook (Clayton Farr)

### 4.1 Архитектура

- **Методология**: 3 фазы, 2 промпта, 1 цикл (не просто bash-loop)
- **Автор концепции**: Geoff Huntley (Ralph Wiggum technique)
- **Язык**: Bash (`loop.sh`) + Markdown (промпты, состояние)

### 4.2 Три фазы

| Фаза | Описание | Артефакт |
|------|----------|----------|
| **1. Requirements** | Спецификации (JTBD, edge cases, acceptance criteria) | `specs/*` |
| **2. Planning** | Gap analysis, декомпозиция | `IMPLEMENTATION_PLAN.md` |
| **3. Building** | Одна задача за итерацию, fresh context | Коммиты |

### 4.3 Ключевые файлы

| Файл | Роль |
|------|------|
| `loop.sh` | Оркестрация (bash while-loop) |
| `PROMPT_plan.md` | Инструкции для фазы планирования |
| `PROMPT_build.md` | Инструкции для фазы строительства |
| `AGENTS.md` | Build-команды, тесты, learnings |
| `specs/*` | Спецификации требований |
| `IMPLEMENTATION_PLAN.md` | Состояние задач (shared state на диске) |

### 4.4 Failure handling

**Backpressure-driven convergence:**
- Тесты, линтинг, type-checking, build -- это downstream gates
- Если gate fails, агент знает что нужно retry или adjust
- Цикл: pick task --> implement --> run tests --> если fail --> retry в следующей итерации
- "Wrong outputs get rejected" -- окружение сконструировано так, что хорошие результаты EMERGE через итерацию

**Escape hatches:**
- `Ctrl+C` -- стоп цикла
- `git reset --hard` -- откат незакоммиченных изменений
- Регенерация плана если траектория неверна (планы одноразовые)

**Loop termination:**
- Sentinel в `IMPLEMENTATION_PLAN.md` (все задачи done)
- Или max iterations

### 4.5 Replanning

- Планы **одноразовые**: регенерация дёшевая
- Используют Opus subagent для анализа findings и пересоздания `IMPLEMENTATION_PLAN.md`
- Нет формального replan trigger -- человек решает когда траектория неверна

### 4.6 Knowledge sharing между итерациями

**AGENTS.md как Knowledge Store:**
- После каждой итерации Ralph обновляет `AGENTS.md` с learnings
- AI-инструменты автоматически читают `AGENTS.md` --> будущие итерации получают patterns, gotchas, conventions
- `IMPLEMENTATION_PLAN.md` обновляется с notes --> "future work depends on this to avoid duplicating efforts"

**Fresh context per iteration:**
- Каждая итерация стартует с чистого контекста
- Состояние восстанавливается из файлов: `PROMPT.md` + `AGENTS.md` + `IMPLEMENTATION_PLAN.md`
- Нет context window bloat

### 4.7 Dependency management

- Последовательное выполнение: одна задача за итерацию
- Зависимости **неявные**: `IMPLEMENTATION_PLAN.md` отсортирован по приоритету
- Нет DAG, нет параллелизма (single-agent loop)

---

## 5. Ralph Orchestrator (Mikey O'Brien)

### 5.1 Архитектура

- **Язык**: Python (`ralph_orchestrator.py`)
- **Ядро**: Hat-based orchestration loop
- **Workspace**: `.agent/` (metrics, checkpoints, prompts, plans)

### 5.2 Основной цикл

```python
while not task_complete:
    execute_agent()
    check_completion()
    handle_errors()
    checkpoint_if_needed()
```

### 5.3 Failure handling

**Loop detection:**
- Сравнивает текущий output с последними 5 outputs
- Порог: >= 90% similarity --> зацикливание обнаружено
- Предотвращает infinite loops

**Git-based checkpointing:**
- Async, non-blocking git commits через configurable interval (default: каждые 5 итераций)
- Rollback к последнему known good state
- History tracking для аудита

**Context management:**
- Fresh context per iteration (как Ralph Playbook)
- `.agent/scratchpad.md` для cross-iteration context
- Git = memory layer (persistent state вне context window)

### 5.4 Knowledge sharing

- `scratchpad.md` -- агенты пишут заметки для следующих итераций
- Git как persistent memory
- Нет multi-agent knowledge sharing (single-agent loop)

---

## 6. Сравнительный анализ

### 6.1 Failure Patterns

| Аспект | ccswarm | multiclaude | Ralph Playbook | Ralph Orchestrator |
|--------|---------|-------------|----------------|-------------------|
| **Agent failure** | Worktree isolation, crash recovery | Health check + resurrect tmux | N/A (single) | Loop detection (90% sim) |
| **Task failure** | Не реализовано явно | CI red --> fix-it worker | Backpressure retry | Git rollback |
| **Retry strategy** | Нет явной | Автоматический fix worker | Следующая итерация | Checkpoint + retry |
| **Replan** | Нет | Нет (CI = единственный gate) | Manual (план одноразовый) | Нет |
| **Isolation** | Git worktree per agent | Git worktree per agent | Single directory | Single directory |
| **Max failure budget** | Не задокументировано | Бесконечно (пока есть API credits) | max_iterations | max_iterations |

### 6.2 Knowledge/Learning между агентами

| Аспект | ccswarm | multiclaude | Ralph Playbook | Ralph Orchestrator |
|--------|---------|-------------|----------------|-------------------|
| **Mechanism** | MessageBus (channels) | JSON files + main merges | AGENTS.md | scratchpad.md |
| **Persistence** | Session persistence | Git (через merge в main) | Файлы на диске | Git + scratchpad |
| **Cross-agent** | Каналы сообщений | Через shared main branch | N/A (single agent) | N/A (single agent) |
| **Token efficiency** | 93% savings (session reuse) | Нет оптимизации | Fresh context | Fresh context |

### 6.3 Dependency Management

| Аспект | ccswarm | multiclaude | Ralph Playbook | Ralph Orchestrator |
|--------|---------|-------------|----------------|-------------------|
| **DAG** | Нет | Нет | Нет | Нет |
| **Task ordering** | Pattern matching delegation | Supervisor assigns | Priority sort в PLAN | Sequential loop |
| **Parallelism** | Worktrees (теор. параллельно) | tmux + worktrees (реально параллельно) | Нет (sequential) | Нет (sequential) |
| **Conflict resolution** | Не реализовано | CI + auto-rebase | N/A | N/A |

---

## 7. Ключевые паттерны и инсайты

### 7.1 Два подхода к failure

1. **CI-as-ratchet (multiclaude)**: не пытаться предотвратить ошибки, а быстро их чинить. Дублирование дешевле блокировки. Прогресс однонаправленный.
2. **Backpressure convergence (Ralph)**: тесты как gate, итерация до сходимости. Ошибки отклоняются окружением, правильные результаты emerge.

### 7.2 Context isolation vs sharing

- **ccswarm/multiclaude**: worktree isolation + message passing -- агенты не видят работу друг друга до merge
- **Ralph**: файлы на диске как единственный shared state, fresh context каждую итерацию

### 7.3 Что НИ ОДИН проект НЕ делает

- **DAG зависимостей между задачами** -- никто не строит граф зависимостей для задач
- **Формальный replan при failure** -- multiclaude чинит failing PR, но не пересматривает plan
- **Shared learnings между параллельными агентами** в реальном времени -- только через merge в main или файловую систему
- **Бюджет ошибок** -- нет explicit failure budget (кроме max_iterations в Ralph)
- **Приоритизация задач после failure** -- никто не перестраивает очередь задач после провала одной

### 7.4 Что bmad-ralph уже делает лучше

| Возможность | bmad-ralph | Аналоги |
|-------------|------------|---------|
| Structured plan (DAG) | plan/dag.go -- toposort | Нет у всех |
| Review cycle с findings | runner review --> findings --> retry | Только multiclaude (CI) |
| Explicit failure budget | MaxIterations + OverBudget | Только max_iterations |
| Knowledge distillation | knowledge/ package | AGENTS.md (Ralph) |
| Replan after failure | plan phase с review | Manual (Ralph) |
| Metrics/observability | JSONL export, phase metrics | Нет у всех |

---

## 8. Релевантные идеи для bmad-ralph

### 8.1 Из multiclaude

- **Fix-it worker pattern**: при CI failure автоматически спавнить фикс-сессию. bmad-ralph уже делает retry, но можно рассмотреть: при N провалах одной задачи -- спавнить отдельную "диагностическую" сессию с расширенным контекстом
- **Health check loop**: периодическая проверка что Claude-сессия жива. Актуально для long-running plan execution
- **Worktree refresh**: если будет multi-agent -- автоматический rebase перед каждой задачей

### 8.2 Из Ralph Playbook

- **AGENTS.md как Knowledge Store**: после каждой итерации обновлять knowledge-файл с learnings. bmad-ralph уже имеет knowledge/, но паттерн "AI auto-reads on start" -- усилить
- **Fresh context per iteration**: bmad-ralph уже делает это (каждая Claude-сессия = fresh). Подтверждение правильности подхода
- **Plans are disposable**: replan дёшевый -- не цепляться за план, а пересоздавать. bmad-ralph уже имеет review --> replan cycle

### 8.3 Из ccswarm

- **Session persistence с 93% token savings**: при crash recovery переиспользовать контекст предыдущей сессии вместо полного restart. Потенциально через `--resume` flag Claude Code
- **MessageBus между агентами**: если bmad-ralph будет поддерживать параллельные wave-задачи -- нужен механизм координации (сейчас sequential)

### 8.4 Из Ralph Orchestrator

- **Loop detection (90% similarity)**: если агент генерирует один и тот же output 5 раз -- обнаружить зацикливание. bmad-ralph может добавить hash comparison для findings
- **Scratchpad для cross-iteration context**: lightweight файл для заметок агента между итерациями. Дополнение к knowledge/

---

## Источники

- [nwiizo/ccswarm](https://github.com/nwiizo/ccswarm) -- GitHub repository
- [ccswarm on crates.io](https://crates.io/crates/ccswarm) -- Rust package
- [ccswarm CHANGELOG](https://github.com/nwiizo/ccswarm/blob/master/CHANGELOG.md)
- [dlorenc/multiclaude](https://github.com/dlorenc/multiclaude) -- GitHub repository
- [A Gentle Introduction to multiclaude](https://dlorenc.medium.com/a-gentle-introduction-to-multiclaude-36491514ba89) -- Dan Lorenc, Medium (Jan 2026)
- [multiclaude GASTOWN docs](https://github.com/dlorenc/multiclaude/blob/main/docs/GASTOWN.md)
- [The Brownian Ratchet and the Chimpanzee Factory](https://www.distributedthoughts.org/brownian-ratchet-chimpanzee-factory/)
- [Gastown, and where software is going](https://www.chainguard.dev/unchained/gastown-and-where-software-is-going) -- Chainguard blog
- [ClaytonFarr/ralph-playbook](https://github.com/ClaytonFarr/ralph-playbook) -- GitHub repository
- [The Ralph Playbook](https://claytonfarr.github.io/ralph-playbook/) -- hosted guide
- [ralph-playbook AGENTS.md](https://github.com/ClaytonFarr/ralph-playbook/blob/main/files/AGENTS.md)
- [ralph-playbook PROMPT_plan.md](https://github.com/ClaytonFarr/ralph-playbook/blob/main/files/PROMPT_plan.md)
- [mikeyobrien/ralph-orchestrator](https://github.com/mikeyobrien/ralph-orchestrator) -- GitHub repository
- [Ralph Orchestrator Architecture](https://mikeyobrien.github.io/ralph-orchestrator/advanced/architecture/)
- [Ralph Orchestrator Context Management](https://mikeyobrien.github.io/ralph-orchestrator/advanced/context-management/)
- [Shipyard: Multi-agent orchestration for Claude Code in 2026](https://shipyard.build/blog/claude-code-multi-agent/)
- [Behold the Zerg! Parallel Claude Code Orchestration](https://www.rockcybermusings.com/p/behold-zerg-parallel-claude-code-orchestration)
