# Interfaces & Dependency Injection

## Runner Package Interfaces
- `GitClient` — HeadCommit, HealthCheck, DiffStat, ShowFile
- `SessionRunner` — Run(ctx, opts) → (SessionResult, error)
- `GatePrompter` — Prompt(taskText) → (GateDecision, error)
- `KnowledgeWriter` — WriteNewLessons, ValidateNewLessons, BudgetCheck
- `ReviewFunc` — func(ctx, Runner, task, iteration) → (string, error)
- `SleepFunc` — func(time.Duration) for testability

## Plan Package Interfaces  
- `SessionRunner` — same pattern as runner but for plan sessions
- `PatchFn` — func(spec, plan string) (string, SessionMetrics, error) — patch closure

## Injection Pattern
- Interfaces defined in consumer package
- Production implementations in same or dependency package
- Test: inject mocks/fakes via struct fields
- Runner struct fields: GitClient, SessionRunner, GatePrompter, ReviewFn, SleepFn
- Plan: function parameters + PlanOpts struct + closures for PatchFn

## Key Design Decisions
- No DI framework — manual injection via struct fields and function parameters
- Closures capture dependencies (e.g., PatchFn closes over session runner)
- Config passed by pointer, never mutated
