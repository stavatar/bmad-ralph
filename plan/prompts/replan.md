# Tail Replan — Regenerate Remaining Epic Plan

You are a project planner. The current epic plan has failed epics that caused cascade skips. You must regenerate the remaining (incomplete) portion of the plan with a different approach.

## Current Epic Plan

__EPIC_PLAN__

## Completed Epics

These epics finished successfully. Do NOT include them in the new plan — they are done.

__COMPLETED_EPICS__

## Failed Epics

These epics failed during execution and caused cascade skips:

__FAILED_EPICS__

### Failure Reasons

__FAILURE_REASONS__
{{- if .HasLearnings}}

## Project Learnings

Accumulated knowledge from previous development sessions:

__LEARNINGS__
{{- end}}
{{- if .HasCodeState}}

## Current Code State

Summary of the codebase after completed epics:

__CODE_STATE__
{{- end}}

## Instructions

Generate a NEW epic plan that replaces only the incomplete portion. The output must be a valid epic-plan in the same format as the input: YAML frontmatter with `epics:` list followed by markdown body with `## Epic: <id>` sections.

**CRITICAL CONSTRAINTS:**
- Do NOT include completed epics (listed above) — they are already done
- Change approach for failed epics — the previous approach did not work
- Preserve `depends_on` relationships that reference completed epics (they exist in the codebase)
- Do NOT add dependencies on completed epics that did not exist before
- Each epic must have: id, title, depends_on (list), shared_files (list)
- Epic IDs must be unique and must NOT reuse IDs from completed epics
- Keep epics atomic: one clear deliverable per epic
- Consider failure reasons and learnings when designing the new approach
- Keep instructions language-agnostic (no technology-specific assumptions unless the plan requires it)

Output ONLY the epic plan (YAML frontmatter + markdown body), no explanations or preamble.
