# Task Completion Checklist

After completing any coding task, verify:

## Code Quality
- [ ] `C:/Go/bin/go.exe fmt ./...` — all files formatted
- [ ] `C:/Go/bin/go.exe build ./...` — compiles without errors
- [ ] `C:/Go/bin/go.exe test ./...` — all tests pass
- [ ] Error wrapping follows `fmt.Errorf("pkg: op: %w", err)` pattern
- [ ] Doc comments match actual behavior (especially after refactoring)
- [ ] No unused variables, imports, or dead code
- [ ] No `_` discards on return values that should be checked

## Testing
- [ ] New code has corresponding tests
- [ ] Table-driven tests for multiple scenarios
- [ ] Error paths tested with message content verification
- [ ] Golden files updated if prompts changed (`-update` flag)
- [ ] Coverage maintained >80% for runner and config packages

## Architecture
- [ ] No circular dependencies between packages
- [ ] Interfaces in consumer package
- [ ] No `os.Exit` outside `cmd/ralph/`
- [ ] Config not mutated after initial parse

## Platform
- [ ] Line endings are LF (hook auto-fixes, but verify with `file <name>`)
- [ ] Paths use `filepath.Join` not string concatenation
