package plan

import "sort"

// CascadeSkip returns all epic IDs transitively dependent on failedEpicID
// via BFS on reverse edges of dag.DependsOn. The failedEpicID itself is
// NOT included in the result. Returns nil for empty DAG or no dependents.
// Result is sorted for deterministic output.
func CascadeSkip(dag DAG, failedEpicID string) []string {
	// Build reverse adjacency: prereq -> dependents
	reverse := make(map[string][]string)
	for node, prereqs := range dag.DependsOn {
		for _, p := range prereqs {
			reverse[p] = append(reverse[p], node)
		}
	}

	// BFS from failedEpicID
	visited := map[string]bool{failedEpicID: true}
	queue := []string{failedEpicID}
	var result []string

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, dep := range reverse[current] {
			if !visited[dep] {
				visited[dep] = true
				result = append(result, dep)
				queue = append(queue, dep)
			}
		}
	}

	if len(result) == 0 {
		return nil
	}
	sort.Strings(result)
	return result
}
