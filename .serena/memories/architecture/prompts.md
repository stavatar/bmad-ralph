# Prompt Architecture

## Two-Stage Assembly Pattern
1. **Stage 1**: `text/template` — Go template execution with struct data
2. **Stage 2**: `strings.Replace` — Runtime placeholder injection (`__PLACEHOLDER__`)

## Plan Prompts (`plan/prompts/`)
| File | Purpose |
|------|---------|
| `plan.md` | Main plan generation prompt (task decomposition rules, examples) |
| `review.md` | Plan review prompt (issue detection, spec anchoring) |
| `epic-plan.md` | Epic-level plan generation (DAG structure, shared files) |
| `epic-review.md` | Epic-level plan review |
| `epic-tasks.md` | Per-epic task generation (knowledge bridge, contracts) |
| `patch-epic-plan.md` | Incremental patch for epic plan (5-rule contract) |
| `patch-tasks.md` | Incremental patch for tasks plan |

## Runner Prompts (`runner/prompts/`)
| File | Purpose |
|------|---------|
| `execute.md` | Task execution prompt |
| `review.md` | Code review prompt |
| `distill.md` | Knowledge distillation prompt |
| `serena-sync.md` | Serena memory sync prompt |
| `agents/*.md` | Sub-agent prompts (design-principles, implementation, quality, simplification, test-coverage) |

## Embedding
- All prompts embedded via `go:embed` in respective `prompt.go` files
- `plan/prompt.go` — plan prompt embeddings + accessor functions
- `config/prompt.go` — runner prompt embeddings

## Placeholders (Stage 2)
- `__SPEC__` — PRD/spec content injection
- `__PLAN__` — Current plan content
- `__KNOWLEDGE__` — Knowledge bridge content
- `__PREVIOUS_ISSUES__` — Review findings from prior cycle
- `__CODE_CONTEXT__` — Code context for interleaved execution
