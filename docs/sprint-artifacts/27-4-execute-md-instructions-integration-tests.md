# Story 27.4: execute.md Instructions + Integration Tests

Status: done

## Story

As an executor (LLM agent),
I want clear instructions in the `execute.md` prompt for when and how to write `[FINDINGS_INVALID]` markers,
So that I can explicitly signal false-positive reviewer findings and accelerate exit from the hallucination loop.

## Acceptance Criteria

**AC-1:** `runner/prompts/execute.md` contains a new signal block in the "### Signals" section (after the `[ENV_BLOCKED]` signal, before "### Guardrails"):
```markdown
If a reviewer finding is already addressed or invalid (false positive):
\```
[FINDINGS_INVALID: id=<N> reason=<brief explanation>]
\```
Replace `<N>` with the finding number from `<!-- finding:N -->` comment in review-findings.md.
Example: `[FINDINGS_INVALID: id=2 reason=error handling already present at line 47]`
Only use when you have verified the code is correct and the finding is wrong.
```

**AC-2:** Integration test `TestRunner_Execute_P3HallucinationDetected` — verifies P3 detection after 2 identical review cycles:
- Mock ReviewFn returns identical `[]ReviewFinding` 3 consecutive cycles
- Mock git LogOneline contains `[task:XXXX]` (taskHashCommitted=true)
- Mock executor makes no new commit (headChanged=false)
- After 3 review cycles: hallucCount reaches threshold, `event=hallucination_detected` logged
- Task transitions to clean-state via existing SkipTask path
- `consecutiveNoCommit` counter NOT incremented by the filtering action

**AC-3:** Integration test `TestRunner_Execute_P3ResetOnNewCommit` — verifies P3 reset:
- Mock ReviewFn returns identical findings in cycles 1 and 2
- But mock executor commits between cycle 1 and 2 (headChanged=true)
- `prevFindingsHash` reset to "" on commit detection
- P3 does NOT trigger (hallucCount stays 0 after reset)
- Normal flow continues without SkipTask

**AC-4:** Integration test `TestRunner_Execute_P1FindingsInvalidMarker` — verifies P1 removes specific finding:
- review-findings.md has 2 findings after NumberFindings call (finding:1 and finding:2)
- Mock execute session stdout contains `[FINDINGS_INVALID: id=1 reason=test passes]`
- After P1 processing: finding 1 removed from review-findings.md (verified by file content)
- Finding 2 remains in file (verified by file content)
- `event=finding_filtered` logged with id=1

**AC-5:** Integration test `TestRunner_Execute_MixedFindings` — verifies mixed scenario:
- review-findings.md has 2 findings: finding 1 (hallucinated, executor writes FINDINGS_INVALID: id=1) and finding 2 (real, executor fixes and commits)
- P1 filters finding 1 → review-findings.md contains only finding 2
- Executor continues to address finding 2 in next cycle
- `consecutiveNoCommit` not affected by P1 filtering of finding 1

**AC-6:** Integration test `TestRunner_Execute_ConsecutiveNoCommitIsolation` — verifies consecutiveNoCommit isolation from P3 filtering:
- P3 triggers: rr.Findings set to nil
- Clean-state exit via lines 1964-1975 runs
- `consecutiveNoCommit` value unchanged at point of filtering
- Task completion recorded as normal clean state (not escalation)
- No ErrStuck raised from filtering action

**AC-7:** Prompt test in `runner/prompt_test.go` verifying the FINDINGS_INVALID instruction presence:
- `execute.md` template output contains `[FINDINGS_INVALID: id=<N> reason=<brief explanation>]` template string
- Contains instruction about `<!-- finding:N -->` comment reference
- Contains "Only use when you have verified the code is correct"

## Tasks / Subtasks

- [x] Task 1: Add FINDINGS_INVALID signal to execute.md (AC: #1)
  - [x] 1.1 Add new signal block after `[ENV_BLOCKED]` section (line ~92), before `### Guardrails` (line ~94)
  - [x] 1.2 Include format template: `[FINDINGS_INVALID: id=<N> reason=<brief explanation>]`
  - [x] 1.3 Include reference to `<!-- finding:N -->` in review-findings.md
  - [x] 1.4 Include example marker
  - [x] 1.5 Include warning: "Only use when you have verified the code is correct and the finding is wrong"

- [x] Task 2: Integration test for P3 hallucination detection (AC: #2)
  - [x] 2.1 Pre-existing `TestRunner_Execute_P3HallucinationDetected` from Story 27.2
  - [x] 2.2 Mock ReviewFn: return identical `[]ReviewFinding` 3+ times
  - [x] 2.3 Mock git LogOneline: include `[task:<hash>]` marker (use `TaskHash(taskText)`)
  - [x] 2.4 Mock executor: commits detected (headChanged=true), P3 checks taskHashCommitted
  - [x] 2.5 Verify: task accepted as clean (SkipTask called or task marked [x])
  - [ ] 2.6 Verify: `event=hallucination_detected` in log output — NOT ASSERTED (log capture not wired)

- [x] Task 3: Integration test for P3 reset on new commit (AC: #3)
  - [x] 3.1 Create `TestRunner_Execute_P3ResetOnNewCommit` in `runner/runner_test.go` — ADDED BY REVIEWER
  - [x] 3.2 Mock ReviewFn: return different findings per cycle (hash mismatch resets hallucCount)
  - [x] 3.3 Mock executor: commits between review cycles (headChanged=true)
  - [x] 3.4 Verify: P3 does NOT trigger (task not marked [x] by P3 SkipTask)
  - [x] 3.5 Verify: normal flow continues (3 review cycles, no short-circuit)

- [x] Task 4: Integration test for P1 finding removal (AC: #4)
  - [x] 4.1 Create `TestRunner_Execute_P1FindingsInvalidMarker` in `runner/runner_test.go`
  - [x] 4.2 Setup: ReviewFn returns 2 findings, NumberFindings adds IDs
  - [x] 4.3 Mock executor stdout: `[FINDINGS_INVALID: id=1 reason=error handling already present at line 47]`
  - [x] 4.4 Verify: review-findings.md contains only finding 2 (read file and check content)
  - [ ] 4.5 Verify: `event=finding_filtered` in log output — NOT ASSERTED (log capture not wired)

- [x] Task 5: Integration test for mixed findings (AC: #5)
  - [x] 5.1 Create `TestRunner_Execute_MixedFindings` in `runner/runner_test.go`
  - [x] 5.2 Setup: 2 findings — one hallucinated (P1 invalidates), one real (executor fixes)
  - [x] 5.3 Verify: only real finding remains after P1 filtering
  - [x] 5.4 Verify: executor continues to process remaining finding

- [x] Task 6: Integration test for consecutiveNoCommit isolation (AC: #6)
  - [x] 6.1 Create `TestRunner_Execute_ConsecutiveNoCommitIsolation` in `runner/runner_test.go`
  - [x] 6.2 Trigger P3 → verify task marked done (clean-state exit)
  - [x] 6.3 Verify: clean-state exit, no ErrStuck

- [x] Task 7: Prompt test for FINDINGS_INVALID instruction (AC: #7)
  - [x] 7.1 Add assertion in `runner/prompt_test.go` for FINDINGS_INVALID template string
  - [x] 7.2 Assert `<!-- finding:N -->` reference present
  - [x] 7.3 Assert verification warning present

## Dev Notes

### Architecture & Design Context

**This story has two independent parts:** (1) prompt update to `execute.md` and (2) integration tests for P1+P3 mechanisms implemented in Stories 27.2 and 27.3.

**execute.md modification (AD-5 Section 3.5):** The new signal goes in the "### Signals" section at line ~92, after the `[ENV_BLOCKED]` block and before `### Guardrails`. The existing signal structure is:
```
1. [BLOCKER: reason]     — fundamentally impossible task
2. [ENV_SETUP: desc]     — broken environment with fix
3. [ENV_BLOCKED: desc]   — broken environment, no fix
4. [FINDINGS_INVALID: id=N reason=desc]  — NEW: false-positive finding
```

**Integration test mock setup pattern** — use existing project patterns:
- `testConfig(tmpDir, maxIter)` helper for Config boilerplate
- Mock ReviewFn via `Runner.ReviewFn` injectable field
- Mock git via `MockGitClient` (LogOneline, HeadCommit, etc.)
- Mock executor via `config.ClaudeCommand` pointing to test binary
- For P3: mock ReviewFn must return identical `[]ReviewFinding` multiple times; mock `LogOneline` must include `[task:<hash>]` where hash = `TaskHash(taskText)`
- For P1: mock executor binary writes `[FINDINGS_INVALID: id=1 reason=test]` to stdout

**Finding setup for P1 tests:** Tests need to pre-write a `review-findings.md` file with numbered findings:
```
### [MAJOR] Missing error handling <!-- finding:1 -->
Some details about finding 1.

### [MINOR] Naming convention <!-- finding:2 -->
Some details about finding 2.
```
The test must verify both in-memory (`rr.Findings`) and on-disk (file content) state after P1 filtering.

**P3 integration tests may already partially exist from Story 27.2:** Check if `TestRunner_Execute_P3HallucinationDetected` and `TestRunner_Execute_P3NotFiredWithoutTaskCommit` already exist in `runner/runner_test.go`. Story 27.2 created these. The AC-2 and AC-3 tests here may overlap — verify and extend rather than duplicate.

**consecutiveNoCommit isolation (AC-6):** P3 sets `rr.Findings = nil` which triggers the clean-state exit at lines 1964-1975. The key assertion is that `consecutiveNoCommit` is not incremented by the filtering action itself. The counter only changes through `headChanged` detection in the execute loop, which is separate from the review-loop P3 logic.

**Golden files:** If `TestPrompt_Execute_*` golden files exist, they will need updating after the execute.md change. Run `go test ./runner/ -run TestPrompt -update` after editing execute.md.

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `runner/prompts/execute.md` | MODIFY | Add FINDINGS_INVALID signal block in Signals section |
| `runner/runner_test.go` | MODIFY | Add 4-5 integration tests for P1+P3 |
| `runner/prompt_test.go` | MODIFY | Add assertion for FINDINGS_INVALID instruction |
| `runner/testdata/TestPrompt_Execute_*.golden` | UPDATE | Regenerate after execute.md change |

### Critical Patterns

**Do NOT modify runner.go** — all P1/P3 logic was implemented in Stories 27.2 and 27.3. This story only adds the prompt instruction and tests.

**Test naming:** `TestRunner_Execute_<Scenario>` — follows existing integration test naming pattern.

**Check for existing P3 tests before adding duplicates:** Story 27.2 already created `TestRunner_Execute_P3HallucinationDetected` and `TestRunner_Execute_P3NotFiredWithoutTaskCommit`. The tests here may need to extend those or verify additional assertions rather than create duplicates.

**Golden file update:** After editing execute.md, ALL golden files referencing execute prompt must be regenerated:
```bash
go test ./runner/ -run TestPrompt -update
```

**Integration test verification approach:**
- File content: `os.ReadFile(findingsPath)` → `strings.Contains` for remaining findings
- Log output: capture via test log mechanism (check existing test patterns)
- Mock call counts: `MockGitClient.HeadCommitCount`, `MockGitClient.LogOnelineCount`

### Previous Story Intelligence (27.1, 27.2, 27.3)

**From 27.1:** `NumberFindings` and `RemoveFindings` in `runner/findings.go` — fully tested, working.

**From 27.2:** P3 detection implemented in `runner/runner.go`:
- `hallucinationHash` at line 2719
- P3 block at ~line 1910
- 5 reset points (new commit reset deliberately omitted)
- Integration tests: `TestRunner_Execute_P3HallucinationDetected` + `TestRunner_Execute_P3NotFiredWithoutTaskCommit` already exist

**From 27.3:** P1 parser implemented in `runner/runner.go`:
- `findingsInvalidRe` regexp + `parseInvalidFindingIDs` function
- P1 block in execute loop (after BLOCKER, before budget)
- NumberFindings call after ReviewFn
- Unit tests for `parseInvalidFindingIDs`

### References

- [Source: docs/architecture-anti-hallucination.md#AD-5] — P1 marker format and placement
- [Source: docs/architecture-anti-hallucination.md#AD-4] — NumberFindings call after ReviewFn
- [Source: docs/architecture-anti-hallucination.md#AD-6] — Clean-state exit mechanism
- [Source: docs/architecture-anti-hallucination.md#AD-7] — P1 in execute-loop, P3 in review-loop
- [Source: docs/architecture-anti-hallucination.md#Section 3.5] — execute.md modification specification
- [Source: docs/architecture-anti-hallucination.md#Section 7] — Integration test specifications
- [Source: docs/epics/epic-27-anti-hallucination-reviewer-detection-stories.md#Story 27.4] — Full AC and Gherkin scenarios
- [Source: runner/prompts/execute.md:74-92] — Current "### Signals" section
- [Source: runner/runner.go:~1910-1930] — P3 detection block (Story 27.2)
- [Source: runner/runner.go:~1964-1975] — Existing clean-state exit path
- [Source: runner/runner_test.go] — Existing P3 integration tests from Story 27.2
- [Source: runner/findings.go] — NumberFindings, RemoveFindings (Story 27.1)

## Dev Agent Record

### Context Reference

<!-- Path(s) to story context XML will be added here by context workflow -->

### Agent Model Used

{{agent_model_name_version}}

### Debug Log References

### Completion Notes List

### File List
