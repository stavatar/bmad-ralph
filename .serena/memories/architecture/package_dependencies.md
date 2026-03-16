# Package Dependency Map

## Strictly Top-Down (cycles forbidden)

```
cmd/ralph/ ──┬── runner/
             ├── plan/
             ├── session/
             ├── gates/
             ├── config/
             └── knowledge/

runner/ ─────┬── session/
             ├── gates/
             ├── config/
             └── knowledge/

plan/ ───────┬── session/
             └── config/

session/ ────── (no internal deps, uses os/exec)
gates/ ──────── (no internal deps, uses fmt/bufio)
config/ ─────── (leaf — depends on nothing)
knowledge/ ──── (leaf — depends on nothing)
```

## Key Interfaces (defined in consumer package)
- `runner.GitClient` — git operations interface (in runner/, not git/)
- `runner.SessionRunner` — session execution interface
- `runner.GatePrompter` — human gate interface
- `plan.SessionRunner` — plan session execution interface
