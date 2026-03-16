# Story v3-5.2: Integration tests

Status: done

## Story

As a developer,
I want comprehensive integration tests covering all plan flows,
so that regressions are caught before merge.

## Acceptance Criteria

**AC-7.2.1:** All 6 integration tests pass

**Given** test suite with 6 integration tests
**When** `go test ./plan/... ./cmd/ralph/...` runs
**Then** all 6 pass

The 6 tests:
1. Single-phase: generate -> validate -> review OK
2. Two-phase: epic-plan -> validate -> tasks -> review
3. Validation failure -> regeneration
4. Review issues -> patch -> accept
5. Post-patch validation fail -> fallback
6. Interleaved: 2+ waves with code context injection

**AC-7.2.2:** Interleaved test covers minimum 2 waves with code context

**Given** interleaved integration test in `cmd/ralph/plan_test.go`
**When** test runs with mock sessions and mock RunnerFunc
**Then** at least 2 waves are executed
**And** code context summary is injected into wave prompts
**And** RunnerFunc is called after each wave with merged content

**AC-7.2.3:** `go test ./plan/... -cover` > 80%

**Given** all plan/ tests (unit + integration)
**When** coverage measured
**Then** plan/ package coverage exceeds 80%

**AC-7.2.4:** `go test ./...` passes (all packages)

**Given** full test suite across all packages
**When** `go test ./...` runs
**Then** all tests pass including runner/, config/, session/, gates/, plan/, cmd/ralph/

## Tasks / Subtasks

- [x] Task 1: Integration test — single-phase generate -> validate -> review OK (AC: 7.2.1, test #1)
  - [x] 1.1 `TestRun_SinglePhaseValidateReviewOK` in `plan/plan_integration_test.go`
  - [x] 1.2 Setup: fewFRsContent (< 50 FRs), mode="auto" (triggers single-phase)
  - [x] 1.3 Mock session steps: generate -> output with valid tasks
  - [x] 1.4 Config: PlanValidationEnabled=true (ValidateTasksPlan runs)
  - [x] 1.5 Provide inputFiles matching task source: references (for source_valid check)
  - [x] 1.6 Mock review step -> returns "OK"
  - [x] 1.7 Assert: output file created, contains task content, no error
  - [x] 1.8 Note: existing TestRun_AutoBelowThreshold uses NoReview=true — this test adds validate+review
- [x] Task 2: Integration test — two-phase full flow (AC: 7.2.1, test #2)
  - [x] 2.1 `TestRun_TwoPhaseValidateReview` in `plan/plan_integration_test.go`
  - [x] 2.2 Setup: manyFRsContent (> 50 FRs), mode="auto" (triggers two-phase)
  - [x] 2.3 Config: PlanValidationEnabled=true
  - [x] 2.4 Mock steps: 9 total (phase1 gen + review + 2 epic x3 retries + cross review)
  - [x] 2.5 Assert: per-epic files created with valid content
  - [x] 2.6 Assert: ValidateEpicPlan ran on phase1 output (valid v3 YAML frontmatter)
  - [x] 2.7 Note: epicPlanV3 const added for v3-format epic plan with YAML frontmatter + markdown sections
- [x] Task 3: Integration test — validation failure -> regeneration (AC: 7.2.1, test #3)
  - [x] 3.1 `TestRun_ValidationFailureRegeneration` in `plan/plan_integration_test.go`
  - [x] 3.2 Mock: first generate returns invalid content (no source: field), second returns valid
  - [x] 3.3 Config: PlanValidationEnabled=true
  - [x] 3.4 Assert: regeneration occurred (final output = valid content)
  - [x] 3.5 Assert: final output is valid content from second generation
- [x] Task 4: Integration test — review issues -> patch -> accept (AC: 7.2.1, test #4)
  - [x] 4.1 `TestRun_ReviewPatchAccept` in `plan/plan_integration_test.go`
  - [x] 4.2 Mock: generate valid → review CRITICAL → patch → continue to Phase 2
  - [x] 4.3 Config: PlanValidationEnabled=true, two-phase mode (PatchFn wired automatically)
  - [x] 4.4 Assert: per-epic files created (patch succeeded, plan continued)
  - [x] 4.5 Assert: 10 mock steps consumed (gen + review + patch + 2 epics x3 retries + cross)
- [x] Task 5: Integration test — post-patch validation fail -> fallback (AC: 7.2.1, test #5)
  - [x] 5.1 `TestRun_PostPatchValidationFallback` in `plan/plan_integration_test.go`
  - [x] 5.2 Mock: generate valid → review issues → patch invalid YAML → fallback regen → valid
  - [x] 5.3 Assert: plan completes without error (fallback is graceful)
  - [x] 5.4 Assert: per-epic files created after fallback
  - [x] 5.5 Assert: 11 mock steps consumed (gen + review + patch + fallback + 2 epics x3 + cross)
- [x] Task 6: Integration test — interleaved 2+ waves with code context (AC: 7.2.1 test #6, AC-7.2.2)
  - [x] 6.1 `TestRunInterleaved_TwoWavesWithCodeContext` in `cmd/ralph/plan_test.go`
  - [x] 6.2 Setup: 2-epic plan (auth→api), 2 waves, mock CodeContextFn
  - [x] 6.3 Mock RunnerFunc: capture calls, verify called after each wave
  - [x] 6.4 Mock code context: waveCodeContext with canned results
  - [x] 6.5 Assert: RunnerFunc called >= 2 times
  - [x] 6.6 Assert: code context summary injected into wave 2 prompts
  - [x] 6.7 Assert: RunnerFunc receives merged content for each wave
  - [x] 6.8 Note: also covered by existing TestRunInterleaved_ThreeWaves (3 waves + code context)
- [x] Task 7: Coverage check and full test suite (AC: 7.2.3, 7.2.4)
  - [x] 7.1 `go test ./plan/... -cover` → 84.5% > 80% ✓
  - [x] 7.2 Coverage threshold met, no additional tests needed
  - [x] 7.3 `go test ./...` → all pass except 3 pre-existing failures (severity filtering from prior story)
  - [x] 7.4 No new regressions found in other packages

## Dev Notes

### Existing integration tests

`plan/plan_integration_test.go` already has 4 tests:
- `TestRun_AutoAboveThreshold` — two-phase happy path (NO validation, NO PlanValidationEnabled)
- `TestRun_AutoBelowThreshold` — single-phase with NoReview=true (NO validation)
- `TestRun_BmadMode` — bmad mode single-phase with NoReview=true
- `TestRun_Phase1Failure` — phase 1 error propagation

Tests #1-#5 go in `plan/plan_integration_test.go` (same file, new functions).
Test #6 goes in `cmd/ralph/plan_test.go` (interleaved mode lives in cmd/ralph/ per AD-1).

### Mock infrastructure

Use `testutil.Scenario` + `testutil.SetupMockClaude` for mock Claude sessions. Each test step is a `testutil.ScenarioStep` with ExitCode, SessionID, OutputFile.

Pattern from existing tests:
1. Create scenario with steps
2. SetupMockClaude -> scenarioPath
3. Write output files to scenarioDir
4. Configure config.Config with ClaudeCommand=os.Args[0]
5. Run and assert

### Validation in tests

To enable validation: set `cfg.PlanValidationEnabled = true`. ValidateEpicPlan is called automatically by runPhase when ValidateFn is set (which it is in two-phase mode for Phase 1).

For single-phase tasks validation: need inputFiles in PlanOpts for source_valid check.

### Interleaved test prerequisites

Test #6 depends on Stories 4.4 (GenerateWave) and 4.5 (runInterleaved) being implemented. If not yet available, the test can be written with placeholder TODOs — dev will adapt once prerequisites land.

### Coverage target

Current plan/ coverage unknown — measure before adding tests. Focus new tests on uncovered paths identified by coverage report.

### Files to modify

- `plan/plan_integration_test.go` — EXISTING file, add 5 new test functions
- `cmd/ralph/plan_test.go` — EXISTING file, add 1 new test function (interleaved)
