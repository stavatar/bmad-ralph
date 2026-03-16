package plan

import (
	"errors"
	"fmt"
	"sort"
)

// ErrCycleDetected is returned when TopoSort encounters a cycle in the DAG.
var ErrCycleDetected = errors.New("cycle detected in epic dependency graph")

// ErrUnknownDependency is returned when a node depends on an ID not in Nodes.
var ErrUnknownDependency = errors.New("epic depends on unknown epic id")

// DAG represents a directed acyclic graph of epic dependencies.
type DAG struct {
	Nodes     []string
	DependsOn map[string][]string // epicID -> []prerequisite IDs
}

// TopoSort performs Kahn's topological sort on the DAG and returns nodes
// grouped into waves. Nodes within the same wave have no dependencies on
// each other and can be processed in parallel.
func TopoSort(dag DAG) ([][]string, error) {
	if len(dag.Nodes) == 0 {
		return [][]string{}, nil
	}

	nodeSet := make(map[string]bool, len(dag.Nodes))
	for _, n := range dag.Nodes {
		nodeSet[n] = true
	}

	// Validate dependencies and build deduplicated dependency map.
	deps := make(map[string]map[string]bool, len(dag.DependsOn))
	for node, prereqs := range dag.DependsOn {
		seen := make(map[string]bool, len(prereqs))
		for _, p := range prereqs {
			if !nodeSet[p] {
				return nil, fmt.Errorf("plan: toposort: node %q depends on %q: %w", node, p, ErrUnknownDependency)
			}
			seen[p] = true
		}
		if len(seen) > 0 {
			deps[node] = seen
		}
	}

	// Compute in-degree.
	inDegree := make(map[string]int, len(dag.Nodes))
	for _, n := range dag.Nodes {
		inDegree[n] = 0
	}
	// dependents maps a node to the nodes that depend on it.
	dependents := make(map[string][]string)
	for node, prereqs := range deps {
		inDegree[node] = len(prereqs)
		for p := range prereqs {
			dependents[p] = append(dependents[p], node)
		}
	}

	// Kahn's BFS with wave grouping.
	var waves [][]string
	var queue []string
	for _, n := range dag.Nodes {
		if inDegree[n] == 0 {
			queue = append(queue, n)
		}
	}

	processed := 0
	for len(queue) > 0 {
		sort.Strings(queue)
		waves = append(waves, queue)
		processed += len(queue)

		var next []string
		for _, n := range queue {
			for _, dep := range dependents[n] {
				inDegree[dep]--
				if inDegree[dep] == 0 {
					next = append(next, dep)
				}
			}
		}
		queue = next
	}

	if processed != len(dag.Nodes) {
		return nil, fmt.Errorf("plan: toposort: %w", ErrCycleDetected)
	}

	return waves, nil
}
