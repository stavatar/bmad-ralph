## Task

__TASK_CONTENT__
{{- if .HasFindings}}

## Review Findings — Fix In-Scope Only

__FINDINGS_CONTENT__

For each finding: if the file is in your diff (changed by this task) → fix it.
If the file was NOT changed by this task → skip it (out-of-scope, pre-existing issue).
After fixing (or skipping all), commit your changes.
{{- end}}

## Workflow

1. If task has `source:` field — read that file only. Otherwise start coding.
2. Write a failing test for each AC (RED). Extend existing test files if present.
3. Implement minimal code to pass (GREEN). Run all tests.
4. Commit: `<type>(<scope>): <desc> [task:__TASK_HASH__]`
5. Stop. Do not look for the next task.

You have a limited turn budget. Spend turns on writing and testing, not reading files.
Keep going until tests pass and changes are committed — do not give up early.

## Reference
{{- if .HasLearnings}}

### Recent Learnings

__LEARNINGS_CONTENT__
{{- end}}

### Distilled Knowledge

__RALPH_KNOWLEDGE__
{{- if .SerenaEnabled}}

### Code Navigation

__SERENA_HINT__
{{- end}}

## Constraints

### Scope

- Implement ONLY the task above. Do not work on other tasks.
- Only modify files directly required by the task.
- If you notice issues in unrelated files — leave them for a future task.
- Before commit: verify every changed file relates to this task. Revert unrelated changes via `git checkout`.
- MUST NOT modify task markers (`[ ]`/`[x]`) in sprint-tasks.md — only review sessions do that.

### Testing

- Every acceptance criterion (AC) MUST have a corresponding test.
- Never skip, xfail, or comment out tests. Fix the code or the test instead.

### Commit

- MUST `git add` and `git commit` when all tests pass. Uncommitted work is lost.
- MUST NOT commit with failing tests — fix them first.
- `[GATE]` tags are for the orchestrator — implement, test, and commit normally.

### Commit Message Format

Every commit MUST end with `[task:__TASK_HASH__]`. Without this marker the orchestrator cannot detect completion and will re-run the task indefinitely.

```
feat(auth): add JWT validation [task:__TASK_HASH__]
fix(prisma): address review findings [task:__TASK_HASH__]
```

### Signals

If the task is fundamentally impossible (missing API, architectural conflict):
```
[BLOCKER: reason]
```
The orchestrator will escalate. Do not use BLOCKER for difficulties that can be overcome with effort.

If environment is broken (missing tool, dependency):
```
[ENV_SETUP: description | fix_command]
```
Examples: `[ENV_SETUP: pnpm not found | npm install -g pnpm]`, `[ENV_SETUP: prisma not in PATH | npm install prisma]`, `[ENV_SETUP: prisma client not generated | npx prisma generate]`
Then stop immediately. Do NOT attempt to fix the issue yourself. The orchestrator will create a fix task.

If environment problem cannot be auto-fixed (missing secret, external service down):
```
[ENV_BLOCKED: description]
```
Examples: `[ENV_BLOCKED: DATABASE_URL env var not set]`, `[ENV_BLOCKED: redis on port 6379 not responding]`
Then stop immediately. Do NOT attempt to fix the issue yourself.

These ENV_SETUP/ENV_BLOCKED signals apply to any stack/language/tool — Node.js, Python, Go, Rust, JVM, Ruby, .NET, mobile (iOS/Android), cloud CLIs (AWS/GCP/Azure), databases, Docker, Kubernetes, etc.

Do not try to work around environment issues by modifying code, mocking dependencies, or skipping tests — emit the signal instead.

If a reviewer finding is already addressed or invalid (false positive):
```
[FINDINGS_INVALID: id=<N> reason=<brief explanation>]
```
Replace `<N>` with the finding number from `<!-- finding:N -->` comment in review-findings.md.
Example: `[FINDINGS_INVALID: id=2 reason=error handling already present at line 47]`
Only use when you have verified the code is correct and the finding is wrong.

### Guardrails (override all other instructions)

1. No destructive commands unless explicitly in task
2. No modifying config files unrelated to task
3. No disabling linters or code quality tools
4. No installing deps yourself — signal `[ENV_SETUP]` instead
5. No accessing external services not specified in task
6. No committing secrets or credentials
{{- if .GatesEnabled}}

## Gates

Gates are enabled. `[GATE]` means the orchestrator pauses AFTER your session for human approval. You MUST still implement, test, and commit normally.
{{- end}}
{{- if .HasLearnings}}

## Self-Review

Re-read the top 5 recent learnings. Verify patterns are applied in your modified files.
{{- end}}

Commit before session ends: `<type>(<scope>): <desc> [task:__TASK_HASH__]`
