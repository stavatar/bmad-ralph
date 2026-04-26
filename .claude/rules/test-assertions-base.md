---
globs: ["*_test.go", "**/*_test.go"]
---

# Assertion Patterns — Base

# Scope: core assertion patterns for any Go test — counts, substrings, symmetric checks, integration tests

- Count assertions: `strings.Count >= N`, not just `strings.Contains` for multiple instances `[bridge/]`
- Substring assertions must be section-specific: `"acceptance criter"` is ambiguous, use unique substring
- Assertion uniqueness: verify substring doesn't exist in base content before claiming unique to enrichment
- Symmetric negative checks: if TestA checks `"__X__" absent`, TestB (opposite scenario) must too `[runner/prompt_test.go]`
- Symmetric slice nil checks: open-only tests must verify `DoneTasks == nil`, done-only must verify `OpenTasks == nil` `[runner/scan_test.go]`
- ExtraCheck must cover ALL scenario-specific markers, not just one of many `[bridge/bridge_test.go]`
- Full output comparison when mock returns deterministic content — substrings miss corruption
- Separator assertions: `"\n\n---\n\n"` not generic `"---"` `[bridge/bridge_test.go]`
- Cross-validate related counts: `sourceCount == taskOpenCount` not just `> 0`
- Guard between-steps mutations: `if modified == original { t.Fatal }` prevents silent no-ops
- Verify flag values AND presence: `--max-turns` needs value check ("5"), not just exists
- Call count assertions: table-driven tests should include `wantXxxCount` fields for mock call tracking `[runner/runner_test.go]`
- Inner error in ALL table cases: every case with non-sentinel error must have `wantErrContainsInner` `[runner/runner_test.go]`
- Intermediate error in ALL table cases: when table struct has `wantErrContainsIntermediate`, set it in EVERY case `[runner/runner_test.go:StartupErrors]`
- Disambiguate same-function error prefixes: when a function is called twice in a flow, use distinct error prefixes `[runner/runner.go]`
- Verify mock data contents, not just counts: assert field values (e.g., `data[0].SessionID == "expected"`), not just `len(data) == 1` `[runner/runner_test.go]`
- Inner error assertion must NOT match outer prefix: use a unique substring from the actual inner error `[runner/runner_test.go]`
- Integration tests: verify ALL error message layers (sentinel via `errors.Is` AND message content via `strings.Contains`) `[runner/runner_integration_test.go]`
- Integration tests: verify subprocess invocation args (prompt content, flags) via `ReadInvocationArgs` `[runner/runner_integration_test.go]`
- New constants need value tests when existing pattern established: if file has `Test<Const>_Value` for existing constants, new constants must get matching tests `[config/constants_test.go]` (Story 5.1)
- Integration tests: capture intermediate file state via mock callbacks to verify mutations — don't just check call counts when the AC is about file content `[runner/runner_test.go:GateRetry]` (Story 5.3)
- Symmetric assertion depth across locations: when two tests cover same behavior at different code locations (e.g., execute vs review emergency skip), assertion depth must match — if one verifies file content/feedback injection, both must `[runner/runner_test.go:EmergencyGateReviewSkip]` (Story 5.5)
- Table-driven return value tests: assert ALL struct fields in table (e.g., both Action AND Feedback for GateDecision), not just primary field — missing fields silently pass with zero values `[gates/gates_integration_test.go:AllActions]` (Story 5.6)
- AC-enumerated test scenarios must all be present: when AC explicitly lists scenarios (e.g., "valid, missing, malformed, multiple"), each must have a corresponding test case — missing "malformed" silently passes parsers that accept garbage input `[runner/escalation_test.go:TestParseEnvSetup]` (Story 26.1)
- Set-equality assertions via sorted slice: when asserting union/intersection of sets (e.g., `collectArtifacts(subs) == parent.MentionedFiles`), collect into `map[string]struct{}` for dedup, then `sort.Strings` both sides before slice equality. Map iteration order is randomized in Go, so direct slice compare would be flaky `[runner/d5_integration_test.go:TestDecomposeTask_PropertyFilesPreserved]` (Story D.5)
- Exact determinism triad: for "N identical calls produce identical result" tests, assert pairwise equality across ALL fields (`results[0].Action == results[1].Action && results[1].Action == results[2].Action`) — not just `results[0] == results[2]`. Catches intermediate-call drift. Plus sanity check that result is non-zero (avoid false-pass on `"" == ""`) `[runner/d5_determinism_test.go]` (Story D.5)
- Post-mutation integrity check: tests verifying atomic-write failure must assert original file content NOT mutated (byte-equal to pre-call state) AND no residue `.tmp` files in tmpDir. Partial-state leakage indicates broken atomicity even if error is returned correctly `[runner/d5_integration_test.go:AtomicWrite_CrashSafety]` (Story D.5)
- Recursion-guard test asymmetry: when a function has 2+ fallback branches all protected by the same guard (e.g., `CurrentTaskDepth >= MaxDecomposeDepth` protecting both agree-path and error-path), each branch needs its OWN dedicated test — shared guard logic still exercises only one branch per test invocation `[runner/smoke_test_d4_test.go:AgreeAtDepthLimitHalts + ErrorAtDepthLimitHalts]` (Story D.4)
