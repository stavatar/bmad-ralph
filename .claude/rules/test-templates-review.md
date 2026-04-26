---
globs: ["*_test.go", "**/*_test.go", "**/prompts/*.md"]
---

# Template Testing & Review Process

# Scope: Go template testing, LLM prompt authoring, code review process patterns

## Template Testing

- `text/template` `missingkey=error`: NO-OP for struct data, only maps `[config/prompt.go]`
- `template.Option("missingkey=error")` format: single string with `=`, not two args (panic)
- Template trim markers `{{- if -}}` must be APPLIED, not just documented `[bridge/prompts/]`
- Negative examples (WRONG format) need dedicated test assertions `[bridge/prompt_test.go]`
- Mutually exclusive conditionals: use `{{if}}/{{else}}/{{end}}`, NOT `{{if}}/{{end}} {{if not}}/{{end}}` `[runner/prompts/execute.md]`
- Full template rewrite = test ALL conditional paths (incl. pre-existing ones like GatesEnabled) `[runner/prompt_test.go]`

## Review Process

- Dev Notes error path claims: trace actual code path to verify coverage `[bridge/bridge.go]`
- yaml.v3 #395 guard: `map[string]any` probe before struct unmarshal `[config/config.go]`
- Generator vs parser spec: separate MUST-requirement from guidance in same prompt
- Continuous bullet lists in LLM prompts: no blank lines between related instructions
- Don't add conditionals not in the AC — extra scope = untested risk
- New regex/constant tests go next to existing ones in same file `[config/constants_test.go]`
- Duplicated content between code and docs needs sync test via `strings.Contains`
- Structural Rule #8 symmetry: both consumer test suites verify same marker set
- Design-decision audit section in review output: for stories with non-trivial design choices (signature extension, stub-with-TODO, scope decisions, file naming), the review report must enumerate each decision and tag it Accepted / Rejected / Accepted-with-note with rationale. Team-lead reads this section to confirm or override scope — without it, design drift goes unchallenged across stories `[agent-team workflow]` (Epic Recursive Decomposition)
- Production code claim verification: when developer report says "no production change needed, existing code already behaves correctly per new AC", reviewer MUST open the source file and trace the code flow to confirm — do NOT trust the claim. A claim that `log append happens before verdict switch` requires reading 10-20 lines of code; false claim means silent AC non-compliance `[agent-team workflow]` (Story D.5)
- Severity-rubric enforcement: classify findings CRITICAL (breaks build/tests/silent bug/security) / HIGH (AC missing impl or test, contract violation) / MEDIUM (test pattern violation, DRY, missing edge case) / LOW (hygiene, preference). Only CRITICAL/HIGH/MEDIUM block merge — LOW is informational. Reviewer must resist severity inflation (LOW → MEDIUM) to preserve signal `[agent-team workflow]` (Epic-wide)
- Spec-frozen vs semantic-drift naming: when AC freezes a file/variable name (e.g., `reviewer-disagreements.md`) and later AC expands its semantic scope (records agree AND disagree), the reviewer should flag the naming mismatch as LOW informational (backlog/future story) — NOT force rename in current story, since that breaks ops/telemetry docs `[runner/escalation.go:appendDisagreementLog]` (Story D.5)
- Re-review checklist: after dev closes findings, reviewer verifies (a) each prior finding by file:line + new test name, (b) no regression in adjacent tests, (c) no new findings introduced by the fix, (d) build/vet/test still green. Structured re-review output follows same format as initial review — one "Findings closure" section per finding with CLOSED/REGRESSED verdict `[agent-team workflow]` (Epic-wide)
