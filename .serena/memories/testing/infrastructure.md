# Test Infrastructure

## internal/testutil/
- `mock_claude.go` — Mock Claude CLI (scenario-based JSON responses)
- `mock_git.go` — Mock Git client (configurable responses per method)
- `scenarios/` — JSON fixtures for mock responses
- `testutil.go` — Common test helpers

## Mock Claude Pattern
- Tests configure `config.ClaudeCommand` to point at mock binary
- Mock binary reads scenario JSON, returns corresponding output
- Self-reexec pattern: test binary re-invokes itself with env var to act as mock

## Mock Git Pattern
- `MockGitClient` struct with configurable return values per method
- Call count tracking for assertion verification
- Supports sequence-based responses (different return per call)

## Golden File Pattern
- Location: `<package>/testdata/<TestFunctionName>.golden`
- Update: `go test ./<package>/ -update`
- Tests compare output against golden file content
- Used extensively in prompt tests (plan/, runner/)

## Integration Test Pattern
- Files: `*_integration_test.go`
- Use real file system via `t.TempDir()`
- Mock only external processes (Claude CLI, git)
- Verify full flow including file mutations

## Key Test Helpers
- `testConfig(tmpDir, maxIter)` — creates test config with defaults
- `copyFixtureToScenario(t, name)` — copies test fixtures
- `trackingSleep` — sleep replacement with call tracking
- `sequenceGatePrompt` / `trackingGatePrompt` — gate mock helpers
