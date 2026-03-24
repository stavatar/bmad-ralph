You are generating a fix-task description for an environment issue detected during automated development.

## Environment Issue

- **Category:** __ENV_CATEGORY__
- **Description:** __ENV_DETAIL__
- **Suggested fix:** __ENV_FIX_CMD__

## Failed Task Context

The following task failed due to this environment issue:

__FAILED_TASK__
{{- if .HasRawError}}

## Raw Error Output

The following error was captured from the session log:

__RAW_ERROR__
{{- end}}

## Instructions

Generate a single task description that:
1. Installs or configures the missing tool/dependency/service
2. Includes a verify command to confirm the fix works (e.g., `which pnpm`, `node -e "require('dotenv')"`)
3. Commits any configuration changes (e.g., updated package.json, Dockerfile)

Output ONLY the task description text. Include `[skip-review]` at the end of the task — this task does not need code review.
