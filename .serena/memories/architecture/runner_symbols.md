# Runner Package — Key Symbols

## Core Types
- `Runner` struct — main execution engine (Execute loop, review, gates, knowledge)
- `Options` — runner configuration (MaxIterations, MaxReviewCycles, etc.)
- `RunMetrics` — execution metrics (tasks, sessions, costs, latency)
- `MetricsCollector` — accumulates metrics during execution

## Key Functions
- `Execute()` — main entry: scan tasks → execute loop → review → gate → retry
- `RunReview()` / `RealReview()` — code review pipeline
- `ScanTasks()` — parse sprint-tasks.yaml
- `AutoDistill()` — knowledge distillation after execution

## Files (40+ files)
- `runner.go` — core loop (Execute, retry, emergency stop)
- `scan.go` — task scanning and parsing
- `git.go` — GitClient interface + ExecGitClient
- `progressive.go` — progressive review types
- `metrics.go` — MetricsCollector, RunMetrics, Finish()
- `preflight.go` — preflight checks (task hash, log)
- `context.go` — context window observability
- `knowledge*.go` — knowledge management (read, write, distill, state)
- `serena.go` — Serena MCP detection and sync
- `similarity.go` — output similarity detection
- `log.go` — session logging
