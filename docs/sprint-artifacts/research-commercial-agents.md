# Исследование: обработка невыполнимых задач в коммерческих AI coding agents

> Дата: 2026-03-15 | Контекст: bmad-ralph epic 9+ | Метод: web research по публичным источникам

---

## Мотивация

bmad-ralph оркестрирует автономные Claude Code сессии. Ключевой вопрос: **что делать, когда задача невыполнима?** Агент может зависнуть в бесконечном retry-цикле, тратить бюджет на невозможный путь, или молча принять плохой результат. Исследуем, как 5 коммерческих систем решают эту проблему.

---

## 1. Devin (Cognition)

### Обнаружение невыполнимости

**Исторически — плохо.** Ранние версии Devin (2024-начало 2025) имели критическую проблему: агент **не распознавал невыполнимые задачи** и продолжал работать днями. Конкретный пример: при задаче деплоя нескольких приложений на Railway, Devin не понял что это невозможно, продолжал пробовать подходы и **галлюцинировал несуществующие фичи** платформы. Независимые исследователи отмечали: "difficult to predict which tasks would succeed, with even tasks similar to early wins failing in complex, time-consuming ways".

### Structured signals (Devin 2.1+)

- **Confidence Scores** — самооценка уверенности перед выполнением. Зелёный = высокая вероятность успеха (2x likelihood of merged PR vs red). Красный = агент сам не уверен.
- **Clarifying questions** — при низкой confidence Devin задаёт уточняющие вопросы вместо того чтобы начинать работу.
- **Interactive Planning (Devin 2.0)** — агент исследует кодовую базу и формирует план, который человек может отредактировать **до** начала автономной работы.

### Escalation

- В Devin 2.0+ агент поднимает вопрос к человеку при низкой confidence
- **Devin Review** — отдельный инструмент ревью, категоризирующий проблемы по серьёзности: red (вероятные баги), yellow (предупреждения), gray (информация)
- **Auto-fix loop** — Devin 2.2 автоматически фиксит CI failures, lint errors, PR review comments. Цикл: write → test → review → fix → repeat

### Self-verification (Devin 2.2)

- Computer use + virtual desktop для визуальной проверки результатов
- Агент сам запускает приложение и отправляет screen recordings для ревью
- Plans → codes → **reviews own output** → catches issues → fixes → всё до того как PR открывается

### Итог для bmad-ralph

| Сигнал | Есть | Structured |
|--------|------|-----------|
| Confidence score | Да (2.1+) | Да, числовой |
| Clarification request | Да | Полуструктурированный (текст) |
| Plan-before-execute | Да (2.0+) | Да, human-editable |
| Stuck detection | Улучшено, но не публично документировано | Нет публичного API |
| CI failure → retry | Да (auto-fix) | Да, event-driven |
| Max retry / give up | Не документировано публично | Неизвестно |

**Ключевой урок:** confidence score перед выполнением — самый ценный structured signal. bmad-ralph может добавить аналог: после plan-фазы оценивать feasibility задачи.

---

## 2. Augment Intent

### Архитектура: Coordinator / Specialist / Verifier

Intent реализует тройную архитектуру:
- **Coordinator** — декомпозирует spec на задачи, делегирует specialist-агентам
- **Specialist** (Auth Agent, API Agent, Test Agent) — каждый работает в изолированном git worktree
- **Verifier** — проверяет результаты против specification, флагает inconsistencies/баги/пропуски

### Living Specification — ключевая инновация

Спецификация **не статична** — она обновляется по мере работы агентов:
- Агент находит существующий theme context provider → spec обновляется: "Wired into existing provider instead of creating new store"
- Spec отражает **что реально построено**, а не что планировалось

### Обнаружение невыполнимости

**Через Verifier:** когда verifier находит расхождение между spec и реализацией:
1. Verifier **флагает** inconsistencies, баги, missing pieces
2. **Coordinator** получает сигнал и может перепланировать
3. Разработчик может **в любой момент** поставить на паузу, переписать часть spec, и агенты подхватят из нового состояния

### Failure modes и recovery (из guide Augment Code)

Augment Code опубликовал исследование о причинах отказов мультиагентных систем:
- **41-86.7%** мультиагентных LLM-систем ломаются в продакшене
- **79%** проблем — от spec ambiguity и coordination, не от технической реализации
- **36.94%** — coordination failures (communication breakdowns, state sync, conflicting objectives)
- Самый частый паттерн отказа: **"missed dependency plus partial fix"**

### Replanning

- Coordinator динамически перераспределяет задачи
- Verifier → Coordinator feedback loop при spec mismatch
- Разработчик = ultimate escalation point (pause + rewrite spec)

### Итог для bmad-ralph

| Сигнал | Есть | Structured |
|--------|------|-----------|
| Spec-reality mismatch | Да (Verifier) | Да, against living spec |
| Coordinator replanning | Да | Полуструктурированный |
| Human escalation | Да (pause + rewrite) | Spec-level, не task-level |
| Stuck detection | Через verifier (косвенно) | Нет dedicated signal |
| Max retry / give up | Не документировано | Неизвестно |

**Ключевой урок:** living specification как single source of truth для обнаружения drift. bmad-ralph уже использует sprint-tasks.md — можно добавить structured diff между expected и actual состоянием задачи.

---

## 3. Zencoder Zenflow

### Spec-Driven Development (SDD)

Zenflow формализует workflow: **Plan → Implement → Test → Review**. Каждый шаг привязан к spec и acceptance criteria.

### RED/GREEN/VERIFY цикл

Ключевая механика — verification loops встроены в plan:
1. **RED** — пишутся тесты (которые ещё не проходят)
2. **GREEN** — пишется код, чтобы тесты прошли
3. **VERIFY** — cross-model verification

Шаг считается завершённым **только после** прохождения всех gates.

### Cross-Model Verification — обнаружение blind spots

Центральная инновация: **разные модели проверяют работу друг друга**.
- Claude критикует код, написанный GPT (и наоборот)
- Модели одного семейства имеют shared blind spots → cross-verification ломает этот паттерн
- Внутренние данные Zencoder: **+20% code correctness** по сравнению с single-model prompting
- Эффект сравним с "next-generation model release", но доступен сейчас

### Failure handling

- Failed tests → автоматический retry/fix агентом
- **Код шипается только после прохождения всех gates** (тесты + cross-agent review)
- Spec drift предотвращается на уровне spec: ошибки ловятся на этапе spec, до написания кода
- Retry координируется Zenflow: "verifies outcomes and coordinates retries or refinements"

### Обнаружение невыполнимости

**Косвенно через verification failure:**
- Если тесты постоянно не проходят → цикл RED/GREEN/VERIFY не завершается
- Cross-model verification может поймать structural issues, которые single model пропускает
- **Нет публично документированного "give up" сигнала** — система ориентирована на "fix until pass"

### Итог для bmad-ralph

| Сигнал | Есть | Structured |
|--------|------|-----------|
| Test failure → retry | Да | Да, automated loop |
| Cross-model verification | Да | Да, structured diff |
| Spec drift detection | Да (spec-level) | Да, against acceptance criteria |
| Stuck detection | Нет dedicated (через test loop timeout?) | Неизвестно |
| Human escalation | Final review | Да, gate-based |
| Max retry / give up | Не документировано публично | Неизвестно |

**Ключевой урок:** cross-model verification как дополнительный detection layer. bmad-ralph уже использует review-фазу — можно рассмотреть cross-model review (другая модель проверяет работу). Также: RED/GREEN/VERIFY как формализованный цикл с gate на каждом шаге.

---

## 4. Cursor Agent

### Tool Call Limit — жёсткий stop

Cursor Agent имеет **детерминистический stop signal**:
- **Стандартный режим:** 25 tool calls → автоматическая остановка
- **MAX mode (Claude 3.7 Sonnet, Gemini 2.5 Pro):** 200 tool calls
- При достижении лимита: кнопка "Continue" / "Skip and Continue" — human checkpoint
- **Это не failure detection, а budget cap** — агент останавливается независимо от прогресса

### Background Agent

- Асинхронные remote agents (Cursor 2.0, январь 2026)
- Работают в sandbox-среде
- **Основная проблема:** агенты **зацикливались**, повторяя одну и ту же terminal-команду без изменения permissions

### Sandbox Failure Recovery

Cursor решил проблему sandbox-зацикливания через **harness-level fix**:
- Shell tool descriptions обновлены для **явного указания sandbox-ограничений**
- Агент теперь знает, какие команды заблокированы, и может запросить elevated permissions
- Результат: "significantly improved offline eval performance"
- 1/3 запросов на поддерживаемых платформах работают в sandbox

### Plan Mode

- Фаза планирования перед execution: агент исследует кодовую базу, задаёт вопросы, формирует plan
- Plan можно отредактировать перед execution
- **Проблема:** state isolation failures — plan mode иногда самопроизвольно переключается в agent mode

### Обнаружение невыполнимости

**Нет dedicated механизма:**
- Tool call limit = hard stop, но не intelligence-based detection
- Sandbox constraints сообщаются агенту, что помогает при permission issues
- **Нет confidence scoring, нет structured "give up" signal**
- Пользовательский подход: "break complex request into smaller steps"

### Итог для bmad-ralph

| Сигнал | Есть | Structured |
|--------|------|-----------|
| Tool call limit | Да (25/200) | Да, детерминистический |
| Human checkpoint at limit | Да (Continue button) | Да |
| Sandbox constraint awareness | Да | Да, в tool description |
| Stuck loop detection | Улучшено через sandbox labels | Полуструктурированный |
| Confidence / feasibility score | Нет | Нет |
| Plan-before-execute | Да | Да, но с state isolation bugs |

**Ключевой урон:** tool call limit как простой, но эффективный budget cap. bmad-ralph уже имеет `maxTurns` — это аналог. Sandbox constraint awareness — хорошая идея: сообщать агенту о его ограничениях в промпте, а не полагаться на discovery через failure.

---

## 5. Windsurf Cascade

### Flow-Based Context Engine

Cascade — agentic AI с уникальной особенностью: **контекст обновляется в реальном времени**, не только при prompt. Flow engine отслеживает изменения пользователя (редактирование файлов, навигация) и обновляет контекст агента.

### Iterative Self-Correction Loop

Основной паттерн обработки ошибок:
1. Cascade пишет код
2. Пытается запустить / скомпилировать
3. При ошибке: **анализирует error message → формулирует гипотезу → модифицирует код → перезапускает**
4. Цикл продолжается до успеха

Дополнительно: **автоматическая интеграция с linter:**
- Run lint → read output → fix
- Cascade автоматически детектирует и фиксит lint errors, которые сам создал

### Cascading Failure Issues

**Документированные проблемы:**
- Cascade может **зависнуть в execution loop**: "every time Cascade tries to run a command, it doesn't and then it gets stuck in a loop"
- Self-correction **не ловит logic regressions** — только compilation/lint errors
- "The agent can be flaky, which can be seriously frustrating"
- Internal errors ("Cascade has encountered an internal error") требуют ручного вмешательства

### Checkpoint Strategy

- **Git checkpoint перед каждой Cascade session — обязательно** (рекомендация из community)
- Cascade пишет **сразу** в файлы — нет staging/preview
- При проблемах: `git checkout main` — rollback мгновенный
- Нет встроенного auto-rollback при failure (в отличие от gates-based подхода)

### Wave 13: Parallel Agents (декабрь 2025)

- Multi-agent sessions через git worktrees
- 5 Cascade агентов параллельно на разных задачах
- Dedicated terminal для reliability (zsh, не default shell)
- **Но: нет координатора** — каждый агент независим, без shared state или verifier

### Обнаружение невыполнимости

**Нет dedicated механизма:**
- Self-correction loop не имеет публично документированного max retry
- Нет confidence scoring
- Нет structured "give up" signal
- Recovery = "try another approach", но без bounded retry count

### Итог для bmad-ralph

| Сигнал | Есть | Structured |
|--------|------|-----------|
| Compile/lint error → auto-fix | Да | Да, loop-based |
| Logic regression detection | Нет | Нет |
| Stuck loop detection | Нет dedicated | Нет |
| Checkpoint/rollback | Manual (git) | Нет автоматического |
| Human escalation | При internal error | Нет structured |
| Max retry / give up | Не документировано | Неизвестно |
| Confidence / feasibility | Нет | Нет |

**Ключевой урок:** real-time context flow — ценная идея (агент видит изменения без re-prompt). Но отсутствие bounded retry и structured escalation — те же проблемы, что bmad-ralph уже решает через gates и maxTurns.

---

## Сравнительная матрица

| Механизм | Devin | Intent | Zenflow | Cursor | Cascade |
|----------|-------|--------|---------|--------|---------|
| **Confidence / feasibility score** | Да (2.1+) | Нет | Нет | Нет | Нет |
| **Pre-execution planning** | Да (2.0+) | Да (spec) | Да (SDD) | Да (plan mode) | Нет |
| **Stuck loop detection** | Улучшено | Через verifier | Через test loop | Sandbox labels | Нет |
| **Bounded retry (max attempts)** | Не документ. | Не документ. | Не документ. | 25/200 tool calls | Не документ. |
| **Cross-model verification** | Нет | Нет | Да | Нет | Нет |
| **Human escalation** | Clarification Q | Pause + rewrite | Final review | Continue button | Manual |
| **Auto-rollback** | Нет | Worktree isolation | Нет | Sandbox | Manual git |
| **Structured "give up" signal** | Нет | Нет | Нет | Tool call limit | Нет |
| **Living spec / drift detection** | Нет | Да | Да (AC-based) | Нет | Нет |
| **CI failure → retry loop** | Да (auto-fix) | Нет | Да (RED/GREEN) | Нет | Да (lint only) |

---

## Ключевые выводы для bmad-ralph

### 1. Никто не решил проблему "невыполнимой задачи" полностью

Ни одна из 5 систем не имеет robust механизма обнаружения, что задача **принципиально** невыполнима. Все ориентированы на retry/fix loop. Отличия — в sophistication:
- **Devin** — ближе всего через confidence scores, но без публичного "give up" порога
- **Intent** — через verifier, но это detection drift, а не infeasibility
- **Остальные** — полагаются на budget cap (tool calls) или timeout

### 2. Три паттерна, применимых к bmad-ralph

**a) Confidence scoring перед execution (из Devin 2.1+)**
- После plan-фазы добавить structured prompt: "Оцени вероятность успешного выполнения 0-100. При <30 — запроси clarification у человека"
- Это дешёвый signal: один LLM-вызов перед началом execution

**b) Living spec drift detection (из Intent)**
- bmad-ralph уже имеет sprint-tasks.md и review-findings.md
- Можно добавить structured diff: expected state vs actual state после каждого цикла
- При persistent drift (3+ циклов без прогресса) → structured escalation

**c) Bounded retry с structured escalation (из Cursor)**
- bmad-ralph уже имеет `maxTurns` — аналог Cursor's tool call limit
- Добавить: при исчерпании retry → **structured report** (что пробовал, что не сработало, hypothesis о причине)
- Это полезнее чем просто "retry exhausted"

### 3. Что bmad-ralph уже делает лучше

- **Human gates** с feedback injection — ни у кого нет per-task human checkpoint с текстовым feedback, который инжектируется в следующий цикл
- **Deterministic budget** (maxTurns) — Cursor имеет аналог, остальные нет
- **Review-execute cycle** — аналог Zenflow's RED/GREEN/VERIFY, но с human gate
- **Git health check** — preflight проверка перед каждой сессией

### 4. Gap: structured infeasibility signal

Ни одна система не генерирует **structured machine-readable** сигнал "задача невыполнима потому что X". Все возвращают текстовые описания проблем. Это открытая возможность для bmad-ralph:

```
{
  "signal": "infeasible",
  "confidence": 0.15,
  "reason": "API endpoint does not exist in target service",
  "attempted": ["direct call", "SDK wrapper", "REST fallback"],
  "recommendation": "clarify API availability with service owner"
}
```

---

## Источники

### Devin (Cognition)
- [Coding Agents 101: The Art of Actually Getting Things Done](https://devin.ai/agents101)
- [Devin 2.0](https://cognition.ai/blog/devin-2)
- [Devin 2.1](https://cognition.ai/blog/devin-2-1)
- [Introducing Devin 2.2](https://cognition.ai/blog/introducing-devin-2-2)
- [Devin's 2025 Performance Review](https://cognition.ai/blog/devin-annual-performance-review-2025)
- [Devin Review: AI to Stop Slop](https://cognition.ai/blog/devin-review)
- [Closing the Agent Loop: Devin Autofixes Review Comments](https://cognition.ai/blog/closing-the-agent-loop-devin-autofixes-review-comments)
- [The "First AI Software Engineer" Is Bungling Tasks](https://futurism.com/first-ai-software-engineer-devin-bungling-tasks)

### Augment Intent
- [Intent - Build with Intent](https://www.augmentcode.com/product/intent)
- [Intent: A workspace for agent orchestration](https://www.augmentcode.com/blog/intent-a-workspace-for-agent-orchestration)
- [Why Multi-Agent LLM Systems Fail (and How to Fix Them)](https://www.augmentcode.com/guides/why-multi-agent-llm-systems-fail-and-how-to-fix-them)
- [Intent vs Claude Code (2026)](https://www.augmentcode.com/tools/intent-vs-claude-code)
- [Intent vs Windsurf (2026)](https://www.augmentcode.com/tools/intent-vs-windsurf)

### Zencoder Zenflow
- [Zenflow](https://zencoder.ai/zenflow)
- [Spec-Driven Development (SDD): The AI Engineering Method](https://zencoder.ai/blog/spec-driven-development-sdd-the-engineering-method-ai-needed)
- [How does Zenflow handle testing?](https://zencoder.ai/blog/how-does-zenflow-handle-testing-a-full-comparison)
- [Zencoder drops Zenflow (VentureBeat)](https://venturebeat.com/orchestration/zencoder-drops-zenflow-a-free-ai-orchestration-tool-that-pits-claude-against)
- [Zenflow gets LLMs to verify each other's work (SiliconANGLE)](https://siliconangle.com/2025/12/16/zencoders-zenflow-gets-llms-verify-others-work-accelerate-ai-code-automation/)
- [Zencoder PR Newswire Launch](https://www.prnewswire.com/news-releases/zencoder-launches-zenflow-to-end-the-era-of-vibe-coding-and-bring-engineering-discipline-to-ai-302642786.html)

### Cursor Agent
- [Cursor Background Agents](https://docs.cursor.com/en/background-agent)
- [Agent Sandboxing Blog](https://cursor.com/blog/agent-sandboxing)
- [Introducing Plan Mode](https://cursor.com/blog/plan-mode)
- [Cursor 2.0 Changelog](https://cursor.com/changelog/2-0)
- [Tool Call Limit Discussion](https://forum.cursor.com/t/how-to-continue-when-25-tool-call-limit-is-reached/62836)
- [Background Agent Failures](https://forum.cursor.com/t/background-agent-keeps-on-failing-why/124970)
- [Cursor Agent System Prompt (March 2025)](https://gist.github.com/sshh12/25ad2e40529b269a88b80e7cf1c38084)

### Windsurf Cascade
- [Cascade](https://windsurf.com/cascade)
- [Windsurf Wave 13: Merry Shipmas](https://windsurf.com/blog/windsurf-wave-13)
- [Windsurf Flow Context Engine (2026)](https://markaicode.com/windsurf-flow-context-engine/)
- [Refactor with Windsurf Cascade Agent (2026)](https://markaicode.com/windsurf-cascade-agent-autonomous-refactoring/)
- [Windsurf Review 2026](https://www.secondtalent.com/resources/windsurf-review/)
- [Cascade Stuck in Loop (GitHub Issue)](https://github.com/Exafunction/codeium/issues/153)

### Общие
- [How to Detect When Your AI Agent Is Stuck (DEV Community)](https://dev.to/clawgenesis/how-to-detect-when-your-ai-agent-is-stuck-and-what-to-do-about-it-ce9)
- [2026 Agentic Coding Trends Report (Anthropic)](https://resources.anthropic.com/hubfs/2026%20Agentic%20Coding%20Trends%20Report.pdf)
- [Best AI Coding Agents for 2026 (Faros AI)](https://www.faros.ai/blog/best-ai-coding-agents-2026)
