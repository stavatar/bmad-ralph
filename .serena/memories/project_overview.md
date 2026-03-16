# bmad-ralph — Project Overview

Go CLI tool (`ralph`) orchestrating Claude Code sessions for autonomous software development.
Implements the "Ralph Loop" — iterative execute→review→fix cycle with human gates, knowledge management, and observability.

## Key Commands
- `ralph run` — Execute stories via Claude sessions (core loop: execute → review → gate → retry)
- `ralph plan` — Generate development plans from PRDs via AI (Planner v3: deterministic validation, spec anchoring, incremental patch, interleaved execution)
- `ralph distill` — Manual knowledge distillation override
- `ralph init` — Initialize new project config
- `ralph replan` — Regenerate plan preserving completed work

## Tech Stack
- **Language**: Go 1.25
- **Module**: `github.com/bmad-ralph/bmad-ralph`
- **Dependencies** (only 3): cobra (CLI), yaml.v3 (config parsing), fatih/color (terminal colors)
- **Build**: `make build` → `go build -o ralph ./cmd/ralph`
- **CI**: GitHub Actions, golangci-lint v2, goreleaser v2
- **Platform**: Windows 10 (NTFS via WSL), Go binary at `C:\Go\bin\go.exe`

## Package Structure (8 packages, strictly top-down deps)
```
cmd/ralph/  → CLI entry points, exit codes, cobra commands
  ├→ runner/  → Core execution loop (execute, review, gates, knowledge, metrics, serena sync)
  ├→ plan/    → Plan generation (prompts, validation, metrics, patch, merge, DAG, wave execution)
  ├→ session/ → Claude CLI wrapper (exec, JSON parsing, resume)
  ├→ gates/   → Human gate prompts (approve/reject/feedback)
  ├→ config/  → Configuration (YAML parsing, defaults, constants, errors, pricing)
  └→ knowledge/ → Knowledge file reading
internal/testutil/ → Test infrastructure (mock Claude, mock Git, scenarios)
```

## Architecture Rules
- Dependency direction strictly top-down, cycles forbidden
- `config` = leaf package (depends on nothing)
- Exit codes ONLY in `cmd/ralph/`. Packages return errors, never `os.Exit`
- `config.Config` parsed once, passed by pointer, NEVER mutated at runtime
- ≤3 direct dependencies (new deps require justification)

## Current State (2026-03-13)
- **Epics 1-10**: Done (Foundation → Context Window Observability)
- **Epics 11-16**: Done (Plan Core → Replan/Init) — legacy alignment track
- **Planner v3** (5 epics, 23 stories, 35 FR): All done
- **Next**: Stack-agnostic prompts (plan in cached-wondering-harp.md)
