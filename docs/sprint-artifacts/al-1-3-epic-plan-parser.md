# Story AL-1.3: Epic Plan YAML Parser

Status: ready-for-dev

## Story

As a system,
I want to parse YAML frontmatter from `epic_plan.md`,
so that I can extract the epic dependency DAG for topological sorting and per-epic prompts.

## Acceptance Criteria

**Given** `plan/epic.go` contains:
```go
type EpicPlan struct {
    Epics []EpicEntry `yaml:"epics"`
}

type EpicEntry struct {
    ID          string   `yaml:"id"`
    Title       string   `yaml:"title"`
    DependsOn   []string `yaml:"depends_on"`
    SharedFiles []string `yaml:"shared_files"`
}

func ParseEpicPlan(content []byte) (*EpicPlan, DAG, error)
```

**AC-1:** `ParseEpicPlan` on valid YAML returns `EpicPlan` with all fields populated and a correct `DAG` (FR13)
- `DAG.Nodes` = all epic IDs in YAML order
- `DAG.DependsOn` = extracted from `depends_on` fields

**AC-2:** `ParseEpicPlan` extracts `shared_files` as informational fields (FR12)
- SharedFiles preserved per EpicEntry, not validated against filesystem

**AC-3:** `ParseEpicPlan` on YAML with duplicate epic IDs returns `ErrDuplicateEpicID`

**AC-4:** `ParseEpicPlan` on YAML with invalid epic ID (uppercase/spaces) returns `ErrInvalidEpicID`

**AC-5:** Epic ID validation: regex `^[a-z0-9-]+$` (lowercase alphanumeric + hyphens only)

**AC-6:** `ParseEpicPlan` on empty/invalid YAML returns error with prefix `"plan: parse:"`

**AC-7:** yaml.v3 #395 guard: `map[string]any` probe before struct unmarshal (same pattern as `config/config.go`)

**And** sentinel errors defined in `epic.go`:
```go
var ErrInvalidEpicID  = errors.New("invalid epic id format")
var ErrDuplicateEpicID = errors.New("duplicate epic id")
```

**And** `DAG.Nodes` = all epic IDs in YAML order, `DAG.DependsOn` = extracted from `depends_on`

**And** golden fixture `plan/testdata/epic_plan.yaml` with 3 epics (auth-system -> user-api -> admin-panel)

**And** `epic_test.go` contains: happy path, duplicate ID, invalid ID, empty YAML, malformed YAML

**And** `go test -race ./plan/... -count=1` passes

## Tasks / Subtasks

- [ ] Task 1: Create `plan/epic.go` with types and `ParseEpicPlan` function (AC: 1, 2, 5, 6, 7)
  - [ ] 1.1 Define `EpicPlan` and `EpicEntry` structs with yaml tags
  - [ ] 1.2 Define sentinel errors `ErrInvalidEpicID`, `ErrDuplicateEpicID`
  - [ ] 1.3 Define epic ID validation regex `^[a-z0-9-]+$` as package-scope `regexp.MustCompile`
  - [ ] 1.4 Implement yaml.v3 #395 guard: `map[string]any` probe before struct unmarshal
  - [ ] 1.5 Implement `ParseEpicPlan` — parse YAML, validate IDs, build DAG, return
  - [ ] 1.6 Error wrapping: all error returns use `"plan: parse: ..."` prefix
- [ ] Task 2: Create golden fixture `plan/testdata/epic_plan.yaml` (AC: 1, 2)
  - [ ] 2.1 Write 3-epic fixture: auth-system (root), user-api (depends on auth-system), admin-panel (depends on auth-system + user-api)
  - [ ] 2.2 Include `shared_files` on at least 2 epics
- [ ] Task 3: Create `plan/epic_test.go` with table-driven tests (AC: 1-7)
  - [ ] 3.1 `TestParseEpicPlan_Scenarios` table-driven: happy path, duplicate ID, invalid ID (uppercase), invalid ID (spaces), empty YAML, malformed YAML, no epics
  - [ ] 3.2 Happy path: verify all EpicEntry fields + DAG.Nodes order + DAG.DependsOn mapping
  - [ ] 3.3 Duplicate ID: verify `errors.Is(err, ErrDuplicateEpicID)` + message content
  - [ ] 3.4 Invalid ID: verify `errors.Is(err, ErrInvalidEpicID)` + message content
  - [ ] 3.5 Empty/malformed YAML: verify error prefix `"plan: parse:"`
  - [ ] 3.6 Verify `shared_files` extraction in happy path
  - [ ] 3.7 Run with `go test -race ./plan/... -count=1`

## Dev Notes

### Architecture Constraints

- **AD-7:** YAML schema with `depends_on` as list of IDs per epic [Source: docs/architecture-alignment.md#AD-7]
- **Enforcement #6:** yaml.v3 #395 guard on struct unmarshal — must do `map[string]any` probe first [Source: docs/architecture-alignment.md#Enforcement]
- **Enforcement #8:** Validate `[a-z0-9-]+`, unique IDs, error on violation [Source: docs/architecture-alignment.md#Enforcement]
- **Error wrapping:** `"plan: parse: ..."` prefix for all errors from this file [Source: docs/architecture-alignment.md#Error-Wrapping]
- **Sentinels:** Define in `epic.go` (file owner). Check `config/errors.go` for duplicates before adding [Source: docs/project-context.md#Error-Handling]
- **No `os.ReadFile` in `plan/`** — content arrives as `[]byte` parameter [Source: docs/project-context.md#Anti-Patterns]

### DAG Struct Dependency (Story AL-1.1)

`ParseEpicPlan` returns a `DAG` struct. This struct is defined in `plan/dag.go` (Story AL-1.1). If AL-1.1 is not yet implemented, you must create the minimal DAG struct first:

```go
// plan/dag.go (minimal, from Story AL-1.1)
type DAG struct {
    Nodes     []string              // all epicID in order
    DependsOn map[string][]string   // epicID -> []prerequisite IDs
}
```

If `plan/dag.go` already exists with the `DAG` struct, import and use it directly. Do NOT duplicate the type.

### yaml.v3 #395 Guard Pattern

Follow the exact pattern from `config/config.go`:
```go
// Step 1: probe with map[string]any to catch yaml.v3 #395 edge cases
var probe map[string]any
if err := yaml.Unmarshal(content, &probe); err != nil {
    return nil, DAG{}, fmt.Errorf("plan: parse: %w", err)
}
// Step 2: unmarshal into struct
var plan EpicPlan
if err := yaml.Unmarshal(content, &plan); err != nil {
    return nil, DAG{}, fmt.Errorf("plan: parse: %w", err)
}
```

### Epic ID Validation

Regex must be compiled at package scope (project convention):
```go
var epicIDPattern = regexp.MustCompile(`^[a-z0-9-]+$`)
```

Validation runs AFTER successful YAML parse, BEFORE building DAG. Check both format and uniqueness in a single pass over `plan.Epics`.

### Golden Fixture Format

`plan/testdata/epic_plan.yaml` — example content matching AD-7 schema:
```yaml
epics:
  - id: "auth-system"
    title: "Authentication System"
    depends_on: []
    shared_files: ["config/config.go"]
  - id: "user-api"
    title: "User API endpoints"
    depends_on: ["auth-system"]
    shared_files: ["config/config.go", "runner/runner.go"]
  - id: "admin-panel"
    title: "Admin Panel"
    depends_on: ["auth-system", "user-api"]
    shared_files: []
```

Expected DAG:
- `Nodes`: `["auth-system", "user-api", "admin-panel"]`
- `DependsOn`: `{"user-api": ["auth-system"], "admin-panel": ["auth-system", "user-api"]}`

### Testing Patterns (Project Rules)

- **Table-driven:** `[]struct{name string; input []byte; ...}` + `t.Run`
- **Error checks:** `errors.Is(err, ErrXxx)` not type assertions
- **Error message:** `strings.Contains(err.Error(), "plan: parse:")` — verify prefix
- **Inner error:** verify message content via `strings.Contains`, not bare `err != nil`
- **Naming:** `TestParseEpicPlan_Scenarios` (Type_Method_Scenario pattern)
- **Assertions:** Go stdlib only, no testify. `if got != want { t.Errorf(...) }`
- **Coverage:** happy path must verify ALL struct fields, not just counts
- **Zero values:** test with empty YAML and nil input
- **No standalone duplicates:** all scenarios in single table-driven test

### Existing Code Reference

- `config/config.go` — yaml.v3 #395 guard pattern reference
- `config/errors.go` — check for sentinel name conflicts
- `plan/plan.go` — existing `plan/` package, same module
- Project uses `gopkg.in/yaml.v3` (already a dependency)

### Project Structure Notes

- New file: `plan/epic.go` — fits existing `plan/` package structure
- New file: `plan/epic_test.go` — follows `plan/*_test.go` pattern
- New file: `plan/testdata/epic_plan.yaml` — golden fixture directory already exists if `plan/testdata/` was created by prior stories
- Check if `plan/testdata/` exists; create if needed

### References

- [Source: docs/epics-alignment.md#Story-1.3] — AC definitions, FR mapping
- [Source: docs/architecture-alignment.md#AD-7] — YAML schema for epic_plan.md
- [Source: docs/architecture-alignment.md#Enforcement] — rules #6, #8
- [Source: docs/architecture-alignment.md#Error-Wrapping] — `"plan: parse:"` prefix
- [Source: docs/architecture-alignment.md#Sentinel-Errors] — ErrInvalidEpicID, ErrDuplicateEpicID
- [Source: docs/project-context.md#Anti-Patterns] — no os.ReadFile in plan/
- [Source: docs/project-context.md#Error-Handling] — wrapping conventions
- [Source: docs/prd-alignment.md] — FR11 (YAML frontmatter), FR12 (shared_files), FR13 (parsing)

## Dev Agent Record

### Context Reference

<!-- Story context fully embedded in Dev Notes above -->

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
