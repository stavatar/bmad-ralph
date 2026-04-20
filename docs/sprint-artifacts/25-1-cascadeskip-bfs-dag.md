# Story 25.1: CascadeSkip BFS по DAG

Status: done

## Story

As a ralph operator,
I want failed epics to automatically cascade-skip all dependent epics,
So that the system doesn't waste resources on epics missing prerequisites (F-1).

## Acceptance Criteria

**AC-1:** Given epic A is skipped, when `CascadeSkip(dag, "A")` is called, then it builds a reverse DAG (prerequisite -> dependents), performs BFS from failedEpicID.

**AC-2:** Returns all transitively dependent epicIDs (NOT including failedEpicID).

**AC-3:** Accepts `plan.DAG` struct (NOT `map[string][]string`).

**AC-4:** Empty DAG -> empty result. No dependents -> empty result.

**AC-5:** Test: diamond DAG (A->B, A->C, B->D, C->D), skip A -> cascade [B, C, D].

**AC-6:** Test: linear chain (A->B->C->D), skip B -> cascade [C, D].

**AC-7:** Test: independent epic -> empty cascade.

## Tasks / Subtasks

- [ ] Task 1: Create `plan/cascade.go` with `CascadeSkip` function (AC: #1, #2, #3, #4)
  - [ ] 1.1 New file `plan/cascade.go` with package declaration
  - [ ] 1.2 Implement `CascadeSkip(dag DAG, failedEpicID string) []string`
  - [ ] 1.3 Build reverse adjacency map: for each (node, prereqs) in dag.DependsOn, for each prereq -> add node to reverse[prereq]
  - [ ] 1.4 BFS from failedEpicID using reverse edges to find all transitively dependent epics
  - [ ] 1.5 Use visited set to prevent infinite loops (safety net even though DAG should be acyclic)
  - [ ] 1.6 Exclude failedEpicID from result
  - [ ] 1.7 Sort result for deterministic output (`sort.Strings`)
  - [ ] 1.8 Return nil for empty DAG or no dependents
- [ ] Task 2: Write tests in `plan/cascade_test.go` (AC: #5, #6, #7)
  - [ ] 2.1 `TestCascadeSkip_DiamondDAG`: A->B, A->C, B->D, C->D; skip A -> {B, C, D}
  - [ ] 2.2 `TestCascadeSkip_LinearChain`: A->B->C->D; skip B -> {C, D}
  - [ ] 2.3 `TestCascadeSkip_Independent`: epic with no dependents -> empty
  - [ ] 2.4 `TestCascadeSkip_EmptyDAG`: empty DAG -> nil/empty
  - [ ] 2.5 `TestCascadeSkip_NoDependents`: all epics independent -> empty for any skip
  - [ ] 2.6 `TestCascadeSkip_FailedNotInResult`: verify failedEpicID NOT in returned list
  - [ ] 2.7 `TestCascadeSkip_LargeFanOut`: 1 epic with 10 direct children -> all 10 cascaded
  - [ ] 2.8 `TestCascadeSkip_UnknownEpicID`: skip unknown epic not in Nodes -> empty (graceful)
  - [ ] 2.9 Table-driven: all scenarios in one table with `name`, `dag`, `skipID`, `want` fields

## Dev Notes

### Architecture & Design Context

**CascadeSkip is a pure function** — no side effects, no I/O, no Runner dependency. Takes a `plan.DAG` struct (same struct used by TopoSort) and a failed epic ID, returns list of transitively dependent epics.

**Algorithm: BFS on reverse edges.** The `dag.DependsOn` maps `epicID -> []prerequisiteIDs` (forward edges: "I depend on these"). For cascade skip, we need reverse edges: "these epics depend on me". Build reverse map, then BFS from the failed epic to find all downstream dependents.

**Key distinction from TopoSort:** TopoSort processes all nodes in waves. CascadeSkip starts from ONE node and follows ONLY reverse edges. It's a targeted graph traversal, not a full sort.

**Placement in plan/ package:** CascadeSkip operates on `plan.DAG` — same package that owns the type. This follows SRP (DAG operations in plan/) and avoids circular imports (runner/ doesn't need DAG internals).

### Algorithm Pseudocode

```
func CascadeSkip(dag DAG, failedID string) []string:
    // Build reverse adjacency: prereq -> dependents
    reverse := map[string][]string{}
    for node, prereqs := range dag.DependsOn:
        for _, p := range prereqs:
            reverse[p] = append(reverse[p], node)

    // BFS from failedID
    visited := {failedID: true}
    queue := [failedID]
    result := []string{}

    while queue not empty:
        current := queue[0]; queue = queue[1:]
        for _, dep := range reverse[current]:
            if !visited[dep]:
                visited[dep] = true
                result = append(result, dep)
                queue = append(queue, dep)

    sort.Strings(result)
    return result
```

### File Locations

| File | Action | Notes |
|------|--------|-------|
| `plan/cascade.go` | NEW file: CascadeSkip function | Pure function, same package as DAG type |
| `plan/cascade_test.go` | NEW file: 8+ test scenarios | Table-driven, constructed DAG structs |

### Project Structure Notes

- `plan/` invariants: no `os.ReadFile`, no `os.WriteFile` — CascadeSkip is pure computation, fully compliant
- Uses `plan.DAG` struct directly — no need for interface abstraction
- Result is sorted (`sort.Strings`) for deterministic comparison in tests
- No sentinel errors needed — function returns empty slice for "nothing to cascade"

### Critical Patterns

- **Visited set prevents infinite loops:** Even though DAG should be acyclic (validated by TopoSort), BFS with visited set is a safety net. If somehow a cycle exists, BFS terminates instead of looping forever.
- **failedEpicID NOT in result:** The failed epic is the trigger, not a cascade victim. Only its dependents are returned.
- **Unknown epicID handling:** If failedEpicID is not in dag.Nodes or has no dependents in reverse map, return empty slice (graceful, not error).
- **Deterministic output:** `sort.Strings(result)` ensures test assertions don't depend on BFS traversal order.

### Edge Cases

- **Diamond dependency:** A->B, A->C, B->D, C->D. Skip A. BFS visits B, C first (both depend on A), then D (depends on both B and C). D appears exactly once (visited set).
- **Partial cascade:** Skip B in A->B->C->D. A is NOT cascaded (it's upstream). Only C, D are cascaded.
- **Self-loop:** Skip A where A depends on A (invalid DAG, but defensively handled by visited set).

### References

- [Source: docs/epics-escalation-ladder.md#Story 25.1] — Full AC and technical notes
- [Source: plan/dag.go:15-19] — DAG struct definition (Nodes, DependsOn)
- [Source: plan/dag.go:24-95] — TopoSort implementation (reverse edge pattern in dependents map, lines 54-61)
- [Source: docs/sprint-artifacts/tech-spec-escalation-ladder.md#F-1] — Cascade skip FR
- [Source: docs/project-context.md#Plan Package] — plan/ invariants

## Dev Agent Record

### Context Reference

### Agent Model Used

### Debug Log References

### Completion Notes List

### File List
