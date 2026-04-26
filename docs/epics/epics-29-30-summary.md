# Epics 29 + 30 — Summary & FR Coverage Matrix

**Generated:** 2026-04-26
**Source workflow:** `bmad:bmm:workflows:create-epics-and-stories` (YOLO mode)
**Tech-spec source:** `docs/analysis/2026-04-21-codelearnplatform-bugs-report.md`

---

## Overview

После закрытия Эпика 28 (C-2 review capitulation fix) остались 5 неисправленных багов из bug-report 2026-04-21. Этот документ группирует их в 2 user-value-driven эпика, готовых к реализации через BMad agent-teams pipeline (drafter → validator → developer → reviewer).

**Цель:** **полностью закрыть все 7 багов из bug-report**, включая backlog stories (E-1b, E-2c, D-2c, R-1).

---

## Functional Requirements Inventory

| FR | Bug ID | Severity | Описание | Story |
|---|---|---|---|---|
| **FR1** | E-1a | HIGH | Снять условие `!worktreeChanged` — env-check вызывается всегда при exit=1+no commit | 29-1 |
| **FR2** | E-1b | HIGH | `git stash` + `pop` infrastructure — сохраняет прогресс Claude между переключениями задач | 29-4 |
| **FR3** | E-2a | MEDIUM | Расширить `execute.md` — `ENV_SETUP:` / `ENV_BLOCKED:` conventions для любого стека | 29-2 |
| **FR4** | E-2b | MEDIUM | Заменить `DefaultEnvPatterns` на 7 универсальных паттернов (категории ошибок) | 29-3 |
| **FR5** | E-2c | MEDIUM | LLM fallback (Haiku) для непокрытых паттернов | 29-5 |
| **FR6** | D-2a | HIGH | Sub-agent промпты в файлы + LEARNINGS reference (33 KB → ≤18 KB) | 30-1 |
| **FR7** | D-2c | MEDIUM | Retry с подсказкой при пустом review-output | 30-2 |
| **FR8** | R-1 | MEDIUM | Блокировать clean при `fill_pct > 95%` (defense-in-depth) | 30-3 |

---

## Epic Structure Plan

### Epic 29: Environment Auto-Fix Pipeline

**User Value:** Stack-agnostic env-fix для любого технологического стека (Python, Go, Rust, JVM, cloud, mobile, databases).

| Story | Bug | Severity | Estimate | Dependencies |
|---|---|---|---|---|
| 29-1 | E-1a | HIGH | ~1ч | — |
| 29-2 | E-2a | MEDIUM | ~30мин | — |
| 29-3 | E-2b | MEDIUM | ~2ч | — |
| 29-4 | E-1b | HIGH | ~4-6ч | 29-1 |
| 29-5 | E-2c | MEDIUM | ~3-4ч | 29-2, 29-3 |

**Total:** ~11-14 часов работы команды.

### Epic 30: Review Robustness & Defense-in-Depth

**User Value:** Review-стадия устойчива к truncation (большой diff), к перегретому контексту, к пустым retry.

| Story | Bug | Severity | Estimate | Dependencies |
|---|---|---|---|---|
| 30-1 | D-2a | HIGH | ~3-4ч | — |
| 30-2 | D-2c | MEDIUM | ~1-2ч | 30-1 |
| 30-3 | R-1 | MEDIUM | ~2-3ч | — |

**Total:** ~6-9 часов работы команды.

**Параллельность:** Эпики 29 и 30 не пересекаются по файлам — могут реализовываться одновременно через два разных agent-teams pipeline'а.

---

## FR Coverage Matrix

| FR | Story | AC Count | Acceptance Criteria Highlights | Tests Count |
|---|---|---|---|---|
| FR1 (E-1a) | 29-1 | 10 | env-check ВСЕГДА при exit=1+no commit; AC-5 главный регрессионный тест на dirty worktree + ENV_BLOCKED; symmetric clean worktree regression | ~5 |
| FR2 (E-1b) | 29-4 | 13 | `Git.Stash`/`Git.StashPop` API; `EnvFixStashRef` поле; `ErrStashPopConflict` sentinel; integration тест conflict handling | ~6 |
| FR3 (E-2a) | 29-2 | 8 | Секция «Environment Issues — Reporting Convention»; substring tests для ENV_SETUP/ENV_BLOCKED + ≥5 стеков | ~5 |
| FR4 (E-2b) | 29-3 | 7 | 7 универсальных паттернов; табличный тест ≥30 кейсов across ≥5 стеков; no false positive guard | ~3 (большие табличные) |
| FR5 (E-2c) | 29-5 | 16 | `runEnvFallbackDiagnostic` Haiku call; `AllowedTools="Read"` exact equality; `cfg.EnvFallbackCallLimit` (default 1); LLM call cost-controlled | ~6 |
| FR6 (D-2a) | 30-1 | 13 | Размер промпта ≤18 KB (snapshot guard); 5 sub-agent файлов с full role content (≥3 KB каждый); BuildAgentPromptsContent возвращает ссылки | ~6 |
| FR7 (D-2c) | 30-2 | 15 | Retry hint через AppendSystemPrompt (НЕ модификация review.md); только type 1+3 (НЕ type 2 malformed); `RetryHintInjectedTotal` метрика | ~7 |
| FR8 (R-1) | 30-3 | 18 | `cfg.HighFillPctThreshold=0.95` + `cfg.HighFillPctRetryLimit=1`; конверсия Clean→Failed при fill_pct>95%; escalation через filter-to-zero обвязку (StepName="HIGH_FILL_PCT") | ~9 |
| **TOTAL** | **8 stories** | **100 AC** | | **~47 tests** |

---

## Architecture Integration Validation

### Epic 29 интеграция:

✅ **Epic 26 (Environment Auto-Recovery)** — расширяется существующая `checkEnvRecovery`. Не пересоздаётся.
✅ **Epic 26 API** — `InsertTaskBefore` используется как есть.
✅ **Epic 26 telemetry** — `[env-recovery]` log namespace, `EnvFixesTotal` метрика — extend, не ломаем.
✅ **Naming convention v2.25** — per-task camelCase (`envFallbackCallsForTask`), run-level PascalCase (`EnvFallbackCallsTotal`).
✅ **Story 28-7 config limits pattern** — новые лимиты добавляются по тому же шаблону (Default constants + Validate).
✅ **Story 28-8 metrics 3-tier** — новые метрики через `MetricsCollector.Record*` nil-safe entry points.

### Epic 30 интеграция:

✅ **Story 28-1 (DetermineReviewOutcome)** — R-1 layer ПОВЕРХ существующей формулы v2.26 `Failed = !Clean && !findingsNonEmpty`.
✅ **Story 28-3 (filter-to-zero)** — R-1 escalation через ту же обвязку (новый StepName="HIGH_FILL_PCT").
✅ **Story 28-4 (failure types)** — D-2c hint только для type 1+3 (НЕ type 2 — formatter pipeline).
✅ **Story 28-5 (formatter)** — D-2a уменьшение промпта дополняет formatter (теперь меньше шансов на truncation на старте).
✅ **Story 28-6 (review prompt + sub-agents)** — D-2a наполняет существующие файлы `runner/prompts/agents/*.md` (созданные в 28-6 с `## Constraints` блоками) полным контентом.
✅ **Snapshot guard 9 секций** (Story 28-6 AC-9) сохраняется.

---

## Story Quality Validation

✅ **Каждая story sized for single dev agent session** — проверено по estimate'ам (30 мин — 6 часов).
✅ **Acceptance criteria specific и testable** — каждый AC с явным тестом или substring/snapshot guard.
✅ **Technical implementation guidance** — Dev Notes секции с tech-spec ссылками.
✅ **No forward dependencies** — 29-4 depends on 29-1; 29-5 on 29-2+29-3; 30-2 on 30-1. Все «вперёд».
✅ **Epic sequence delivers incremental value** — Level 0 stories доставляют partial value до Level 1 merge.

---

## Final Quality Checklist

1. **User Value:** ✅ Эпик 29 — env-fix для любого стека; Эпик 30 — review устойчивость.
2. **Completeness:** ✅ Все 5 неисправленных FR (E-1, E-2, D-2a, D-2c, R-1) покрыты.
3. **Technical Soundness:** ✅ Затрагиваемые модули и инварианты явно зафиксированы.
4. **Implementation Ready:** ✅ Stories содержат AC + Tasks + Dev Notes + tech-spec ссылки. Готовы к agent-teams pipeline.

---

## Implementation Order

**Phase 1 (Параллельно через 2 agent-teams pipeline):**

**Pipeline A (Epic 29):**
- Level 0: 29-1, 29-2, 29-3 (independent)
- Level 1: 29-4, 29-5 (после Level 0 merge)

**Pipeline B (Epic 30):**
- Level 0: 30-1, 30-3 (independent)
- Level 1: 30-2 (после 30-1 merge)

**Phase 2 (после всех merge):**
- Update `memory/project_status.md` — все 7 багов закрыты.
- Update `.claude/rules/*.md` — добавить новые patterns (если найдены retro).
- `git push` ветки feat/epic9-alt + open PR.
- Smoke test на codeLearnPlatform — все 9 оставшихся задач должны пройти без E-1 race conditions, без C-2 capitulation, без D-2 truncation.

---

## Status

**Created:** 2026-04-26 by `/create-epics-and-stories` workflow (YOLO mode).

**Next step:** `*create-story` workflow для каждой из 8 stories через BMad agent-teams pipeline.

**Files created:**
- `docs/epics/epic-29-env-fix-pipeline-stories.md`
- `docs/epics/epic-30-review-robustness-stories.md`
- `docs/epics/epics-29-30-summary.md` (this file)
- `docs/epics/index.md` (updated, +3 lines)
- `docs/sprint-artifacts/sprint-status.yaml` (updated, +24 lines)
