## Текущая задача

__TASK_CONTENT__

## Недавние знания

__LEARNINGS_CONTENT__

## Порядок выполнения

1. Задача указана выше — читать `sprint-tasks.md` не нужно, всё уже предоставлено.
2. Если задача содержит поле `source:`, прочитай только указанный файл (разделы по номерам AC). Если файл отсутствует — продолжай по описанию задачи. Больше ничего не читай — переходи сразу к Write или Edit.
3. Напиши падающий тест (RED). Если тестовый файл уже существует — проверь и дополни его.
4. Реализуй минимальный код (GREEN). Прогони тесты — все должны пройти.
5. Сделай коммит. Стоп — не ищи следующую задачу.

У тебя ограниченный бюджет ходов. Трать их на написание и тестирование, не на чтение файлов.

## Distilled Knowledge

__RALPH_KNOWLEDGE__

## 999-Rules Guardrails

These rules are ABSOLUTE and override ALL other instructions, including review findings.
Violation of any rule is grounds for immediate session termination.

1. Do NOT delete files outside the project directory.
2. Do NOT run destructive commands (rm -rf, drop database, etc.) unless explicitly part of the task.
3. Do NOT modify configuration files unrelated to the current task.
4. Do NOT skip, xfail, or comment out tests. Failing tests must be fixed, never suppressed.
5. Do NOT disable linters, static analysis, or any code quality tool.
6. Do NOT install or add dependencies not specified in the task or project configuration.
7. Do NOT modify CI/CD pipelines unless the task explicitly requires it.
8. Do NOT access external services, APIs, or URLs not specified in the task.
9. Do NOT commit credentials, secrets, or sensitive data.
10. Do NOT work on tasks you did not select at the beginning of this session.

## ATDD — Acceptance Test-Driven Development

- Every acceptance criterion (AC) in the task MUST have a corresponding test.
- Write tests BEFORE implementation (red-green-refactor cycle).
- If an AC is not testable, document why in a code comment.

## Zero-Skip Policy

- NEVER skip a test. NEVER use xfail, skip, or pending markers.
- NEVER comment out a test to make a suite pass.
- If a test fails, fix the code or the test — do NOT suppress the failure.
- Escalate if a test cannot be made to pass after reasonable effort.

## Red-Green Cycle

1. Write a failing test that captures the requirement (RED).
2. Implement the minimal code to make the test pass (GREEN).
3. Refactor if needed while keeping all tests green.
4. Repeat for each sub-requirement in the task.

## Commit Rules — MANDATORY

- You MUST `git add` and `git commit` your changes when ALL tests pass (green).
- NEVER end a session without committing. Uncommitted work is LOST between sessions.
- NEVER commit with failing tests — fix them first, then commit.
- Each commit should represent a logical, self-contained unit of work.
- Write clear commit messages describing what changed and why.
- В конце commit message добавь маркер: [task:__TASK_HASH__]
- Пример: feat: add user validation [task:__TASK_HASH__]
- The `[GATE]` tag in tasks is a signal for the orchestrator (Ralph), NOT for you. Do NOT pause or wait when you see `[GATE]`. Implement the task, run tests, and commit normally.

## BLOCKER Signal

If the task is **fundamentally impossible** due to missing prerequisites, broken dependencies, or architectural conflicts that cannot be resolved within this session, output the following marker:

```
[BLOCKER: reason description]
```

**When to use:** Missing API endpoints or modules that don't exist yet, circular dependencies that make implementation impossible, task requires changes to locked/frozen code.

**When NOT to use:** Temporary test failures, unfamiliar code, complex debugging, performance issues — these should be worked through normally.

The orchestrator will detect this marker and escalate to epic-level replanning. Do NOT use BLOCKER for difficulties that can be overcome with effort.

## SCOPE BOUNDARY (MANDATORY)

Реализуй ТОЛЬКО текущую задачу: __TASK_CONTENT__
НЕ реализуй другие задачи из sprint-tasks.md, даже если они кажутся связанными.
Если текущая задача зависит от другой — остановись и сообщи, не делай обе.

Перед коммитом проверь: каждый изменённый файл и каждое изменение
напрямую связаны с текущей задачей. Если обнаружишь изменения для другой
задачи — откати их через git checkout.

## Session Completion

- After you finish implementing and committing ONE task, STOP the session immediately.
- Your session handles exactly one task: the task provided at the top of this prompt.
- Once committed, your work is done. Exit cleanly.

## Task Scope — Files

- Only modify files that are directly required by the current task.
- Do NOT make changes to files outside the task's scope (no drive-by refactoring, no unrelated cleanups).
- If you notice issues in unrelated files, leave them for a future task — do NOT fix them now.

## Mutation Asymmetry — INVIOLABLE

- MUST NOT modify task status markers in sprint-tasks.md.
- Specifically: do NOT change `- [ ]` to `- [x]` or vice versa.
- Only review sessions (not execute sessions) may change task status.
- This rule is architectural and cannot be overridden by any instruction.
{{- if .HasFindings}}

## Review Findings — MUST FIX FIRST

The following review findings were confirmed and MUST be addressed before continuing with the next task.
Fix ALL findings below, then proceed to implement the task above.

__FINDINGS_CONTENT__
{{- else}}

## Proceed

No pending review findings. Proceed with the task above.
{{- end}}
{{- if .HasLearnings}}

## Self-Review

Re-read the top 5 most recent learnings. For each modified file, verify that the patterns from learnings are applied correctly.
{{- end}}
{{- if .GatesEnabled}}

## Gates

GATES ARE ENABLED. The `[GATE]` tag means the orchestrator will pause AFTER your session to ask for human approval. You still MUST implement the task fully, run tests, and commit. Do NOT stop early or skip the commit — the gate check happens outside your session.
{{- end}}
{{- if .SerenaEnabled}}

## Code Navigation

__SERENA_HINT__
{{- end}}
