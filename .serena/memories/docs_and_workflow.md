# Documentation & Workflow

## Key Documentation Files
| File | Purpose |
|------|---------|
| `docs/project-context.md` | Architecture context (dependency rules, exit codes, conventions) |
| `docs/prd.md` | Product Requirements Document (runner) |
| `docs/prd-planner-v3.md` | PRD for Planner v3 (45 FR, 31 NFR) |
| `docs/architecture.md` | System architecture |
| `docs/epics.md` | Epic definitions (runner, Epics 1-10) |
| `docs/epics-alignment.md` | Alignment epics (AL-1 through AL-3) |
| `docs/epics-planner-v3.md` | Planner v3 epics (v3-1 through v3-5, 23 stories) |
| `docs/test-design-system.md` | Test design specification |

## Sprint Tracking
- `docs/sprint-artifacts/sprint-status.yaml` — master status file
- `docs/sprint-artifacts/<story-key>.md` — individual story files
- Story lifecycle: backlog → drafted → ready-for-dev → in-progress → review → done

## BMad Method Workflow
- Phase 0: Discovery (brainstorm, research, product brief)
- Phase 1: Planning (PRD, validation)
- Phase 2: Solutioning (architecture, epics, test design, readiness)
- Phase 3: Implementation (sprint planning, dev stories, code review)
- Communication language: Russian (per CLAUDE.md)

## Code Review Knowledge Extraction
After every code-review, update:
1. `.claude/rules/<topic>.md` — new patterns
2. `.claude/rules/wsl-ntfs.md` — WSL patterns
3. `memory/MEMORY.md` — project status
4. `.claude/violation-tracker.md` — violation counts
