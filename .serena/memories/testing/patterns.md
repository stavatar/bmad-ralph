# Testing Patterns Summary

## ~142 patterns from code reviews across 45 stories

See `.claude/rules/go-testing-patterns.md` for the full index pointing to 7 topic files:
1. `test-naming-structure.md` — 12 rules (naming, table-driven structure)
2. `test-error-patterns.md` — 11 rules (error wrapping, unwrapping, platform-specific)
3. `test-assertions-base.md` — 23 rules (counts, substrings, symmetric checks)
4. `test-assertions-prompt.md` — 12 rules (scope guards, constraints, discriminating asserts)
5. `test-mocks-infra.md` — 22 rules (mocks, fixtures, CLI testing)
6. `code-quality-patterns.md` — 48 rules (doc comments, error wrapping, DRY, sentinels)
7. `test-templates-review.md` — 14 rules (template testing, review process)

## Most Critical Rules
- Test names: `Test<Type>_<Method>_<Scenario>`
- Error tests: verify message content via `strings.Contains`
- `errors.As` not type assertions
- Count: `strings.Count >= N` not just `Contains`
- Never discard return values
- `t.Errorf`/`t.Fatalf`, never `t.Logf`
- Table-driven: no standalone duplicates
- Doc comments must match code after every change
