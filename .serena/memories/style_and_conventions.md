# Code Style & Conventions

## Naming
- **Interfaces**: defined in consumer package (`GitClient` in `runner/`, not `git/`)
- **Sentinel errors**: `var ErrNoTasks = errors.New("no tasks")`
- **Error wrapping**: `fmt.Errorf("pkg: op: %w", err)` — ALL returns in function, not just some
- **Tests**: `Test<Type>_<Method>_<Scenario>` — "Type" = real Go type or exported var name
- **Golden files**: `testdata/TestName.golden`
- **Constants**: grouped `const (...)` blocks, exported when needed for test assertions

## Error Handling
- `errors.As(err, &target)` not type assertions — project standard
- Error tests MUST verify message content via `strings.Contains`
- All error return paths need dedicated test cases
- Double-wrap prevention: callee wraps → caller passes through

## Testing
- Table-driven by default, Go stdlib assertions (no testify)
- `t.TempDir()` for isolation
- Golden files with `-update` flag
- Mock Claude: scenario-based JSON via `config.ClaudeCommand`
- Coverage: runner and config >80%
- `t.Errorf`/`t.Fatalf` in assertions, NEVER `t.Logf`
- Never discard return values with `_`

## Prompts (LLM)
- Two-stage assembly: text/template (Stage 1) → strings.Replace placeholders (Stage 2)
- Embedded via `go:embed` in prompt.go files
- Conditional blocks: `{{if .Field}}...{{end}}`
- Placeholders: `__PLACEHOLDER__` pattern for Stage 2 injection

## Go Module
- `go 1.25` in go.mod
- Only 3 direct deps: cobra, yaml.v3, fatih/color
- `go mod tidy` after any import changes

## File Organization
- Production code: `<package>/<name>.go`
- Tests: `<package>/<name>_test.go`
- Prompts: `<package>/prompts/<name>.md`
- Golden files: `<package>/testdata/<TestName>.golden`
- Integration tests: `<package>/<name>_integration_test.go`
