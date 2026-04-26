---
globs: ["*_test.go", "**/*_test.go"]
---

# Mock & Test Infrastructure

# Scope: mock infrastructure, test helpers, fixture management, golden files, CLI flag testing

- Mock JSON fidelity: expose `is_error`/`subtype` control, not hardcoded values `[testutil/]`
- Test helper `default` case required in TestMain switch — prevents silent typo pass
- Self-reexec dispatch: env var checks BEFORE `RunMockClaude()` for non-mock modes `[bridge/]`
- Fixture copy boilerplate → extract helper on 2nd occurrence: `copyFixtureToScenario(t, name)`
- DRY test closures: when a closure pattern appears 3+ times, extract to package-level var or `func(t) Type` helper `[runner/test_helpers_test.go]`
- DRY test config: extract `testConfig(tmpDir, maxIter)` helper when `config.Config{}` boilerplate repeats 3+ times `[runner/test_helpers_test.go]`
- Initialize ALL injectable function fields on test Runner structs (even if nil won't be hit) `[runner/runner_test.go]`
- `Scenario.Name` field: always set on `testutil.Scenario` structs for debugging
- No dead test fixtures: every testdata file AND inline test constant must be referenced by at least one test `[session/]` `[runner/test_helpers_test.go]` (Story 5.2)
- No vacuous tests: if a test creates a temp resource but code under test never references it, assertion is unfalsifiable `[runner/knowledge_test.go]`
- Extract `runGit(t, dir, args...)` helper for real-git tests — avoids 3+ copies of closure `[runner/git_test.go]`
- Never hardcode default branch name ("master"): use `git rev-parse --abbrev-ref HEAD` after init `[runner/git_test.go]`
- Test ALL indicator file paths: if code checks MERGE_HEAD + rebase-merge + rebase-apply, test at least 2 `[runner/git_test.go]`
- Beyond-length behavior symmetry: if HeadCommit tests beyond-length, HealthCheck must too `[testutil/mock_git_test.go]`
- Track ALL injectable fns exercised in scenario: use `trackingSleep` not `noopSleepFn` — verify call count AND computed values `[runner/runner_integration_test.go]`
- Co-locate related mock types: if `trackingGatePrompt` is in test_helpers_test.go, `sequenceGatePrompt` must be too — don't scatter related mocks across files `[runner/test_helpers_test.go]` (Story 5.3)
- Busy-wait polling loops in tests must include `time.Sleep(time.Millisecond)` — tight spin burns CPU and is fragile on loaded systems `[gates/gates_test.go]` (Story 5.3)
- Related mock types must have consistent API surface: if `sequenceGatePrompt` accumulates `taskTexts []string`, `trackingGatePrompt` should too — inconsistent APIs lead to silent coverage gaps `[runner/test_helpers_test.go]` (Story 5.4)
- Fixture location consistency: if package-level const fixtures exist for test data (e.g., `threeOpenTasks`), new fixtures must follow same pattern — don't declare inline in test functions `[runner/test_helpers_test.go]` (Story 5.4)
- Mock-Claude invocation count via file presence: `testutil.SetupMockClaude` writes `invocation_N.json` per call to stateDir. Exact call count assertion: check `invocation_0.json` exists, `invocation_1.json` exists (for 2-call tests), `invocation_2.json` does NOT exist. Extract helper `assertInvocationCount(t, stateDir, want int)` on 2nd occurrence `[runner/decompose_mock_test.go]` (Story D.1)
- Path construction in mocks — `filepath.Join` over `+"/"+`: mock test helpers constructing `invocation_N.json` / `scenario.json` / similar must use `filepath.Join(stateDir, name)`, not `stateDir + "/" + name`. Consistent with production code convention, cross-platform `[runner/decompose_mock_test.go:assertInvocationCount]` (Story D.1)
- Model-selection sentinels in mock tests: verify which model a function uses via unique sentinel strings in `cfg.ModelExecute` / `cfg.DiagnosticModel` / etc., then assert `ReadInvocationArgs` contains the positive sentinel AND negation-asserts the alternative sentinel is absent. Symmetric positive+negative check catches misconfigured model routing `[runner/smoke_test_mock_test.go:TestCrossModelSmokeTest_UsesModelExecute]` (Story D.4)
- Atomic-write fault injection tricks: to test `tmp+rename` failure without FS layer mocks, use (c) path inside a regular file (os.MkdirAll fails → os.WriteFile on child path fails) OR (d) missing parent dir (read fails before write). Document that post-write-pre-rename race is out-of-unit-scope — use filesystem fault layer or integration test for that `[runner/d5_integration_test.go:TestInsertSubtasks_AtomicWrite_CrashSafety]` (Story D.5)
- Determinism guard via repeat mock scenario: to test "N calls with identical params produce identical output", set up mock Claude scenario with N steps each having IDENTICAL `OutputText`. Three loop iterations then call real function N times and assert `results[i] == results[j]` for all i,j. Mock replays same response each step — if regex parsing / struct assembly is non-deterministic the test catches it `[runner/d5_determinism_test.go:TestDiagnosticRouter_Deterministic]` (Story D.5)
- Property-based invariant via deterministic mocks: for properties like "set union preserved across transformation", write mock `TransformFn` returning pre-known output set per input fixture, then assert `collectOutputSet(mockResult) == expectedInputSet`. 5+ parent-fixtures in table (edge: 1 item; typical: 2-3; stress: 5; overlap: duplicate items). Use `map[string]struct{}` for auto-dedup, `sort.Strings` for determinism-friendly comparison `[runner/d5_integration_test.go:TestDecomposeTask_PropertyFilesPreserved]` (Story D.5)
- Black-box `_test` package for mock-Claude integration tests: when test exercises end-to-end flow through exported API AND needs `testutil.SetupMockClaude` (which cannot be imported from internal `runner` package due to cycle), put test in `runner_test` black-box package. Keep helpers-only (close to implementation) tests in internal package `[runner/decompose_mock_test.go, runner/smoke_test_mock_test.go]` (Stories D.1, D.4)

## CLI Testing

- Flag wiring: test `buildCLIFlags` maps to CORRECT struct fields, not just flag existence `[cmd/ralph/]`
- Flag default values: when AC specifies defaults, add `DefValue` assertion `[cmd/ralph/]`
- CLI arg values need constants: flag names AND fixed values should be const `[cmd/ralph/]`
