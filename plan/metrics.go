package plan

import (
	"math"
	"time"
)

// RunMetrics aggregates per-phase metrics into a single run summary.
// Phases is the raw slice; rate fields are pre-computed by AggregatePhases.
// Quality (PlanStructuralMetrics) is a placeholder — populated by Story 3.2.
type RunMetrics struct {
	RunID               string                `json:"run_id"`
	StartAt             time.Time             `json:"start_at"`
	TotalElapsed        float64               `json:"total_elapsed"`
	TotalCostUSD        float64               `json:"total_cost_usd"`
	TotalInputTokens    int                   `json:"total_input_tokens"`
	TotalOutputTokens   int                   `json:"total_output_tokens"`
	CacheHitRate        float64               `json:"cache_hit_rate"`
	Phases              []PhaseResult         `json:"phases"`
	Quality             PlanStructuralMetrics `json:"quality"`
	ValidationCatchRate float64               `json:"validation_catch_rate"`
	ReviewPassRate      float64               `json:"review_pass_rate"`
	FallbackRate        float64               `json:"fallback_rate"`
	EpicCount           int                   `json:"epic_count"`
	TaskCount           int                   `json:"task_count"`
	WaveCount           int                   `json:"wave_count"`
}

// PlanStructuralMetrics holds plan quality indicators computed from the DAG.
// All fields are zero until populated by ComputeStructuralMetrics (Story 3.2).
type PlanStructuralMetrics struct {
	CriticalPathLength   int     `json:"critical_path_length"`
	FanoutRatio          float64 `json:"fanout_ratio"`
	DependencyDensity    float64 `json:"dependency_density"`
	WaveBalanceGini      float64 `json:"wave_balance_gini"`
	InterfaceConsistency float64 `json:"interface_consistency"`
}

// AggregatePhases computes totals and rates from a slice of PhaseResults.
// Returns zero-value RunMetrics for nil or empty input (no panic).
func AggregatePhases(phases []PhaseResult) RunMetrics {
	if len(phases) == 0 {
		return RunMetrics{}
	}

	m := RunMetrics{
		Phases: phases,
	}

	var totalCacheRead int
	var reviewedCount, reviewOKCount int
	var fallbackCount int
	var errorPhases, valErrorPhases int

	for _, p := range phases {
		m.TotalCostUSD += p.CostUSD
		m.TotalInputTokens += p.InputTokens
		m.TotalOutputTokens += p.OutputTokens
		m.TotalElapsed += p.ElapsedSeconds

		totalCacheRead += p.CacheReadTokens

		if p.ReviewSeverity != "" {
			reviewedCount++
			if p.ReviewSeverity == "OK" {
				reviewOKCount++
			}
		}

		if p.FallbackUsed {
			fallbackCount++
		}

		hasValErrors := len(p.ValidationErrors) > 0
		hasReviewErrors := p.ReviewSeverity != "" && p.ReviewSeverity != "OK"
		if hasValErrors || hasReviewErrors {
			errorPhases++
		}
		if hasValErrors {
			valErrorPhases++
		}
	}

	if denom := totalCacheRead + m.TotalInputTokens; denom > 0 {
		m.CacheHitRate = float64(totalCacheRead) / float64(denom)
	}

	if reviewedCount > 0 {
		m.ReviewPassRate = float64(reviewOKCount) / float64(reviewedCount)
	}

	m.FallbackRate = float64(fallbackCount) / float64(len(phases))

	if errorPhases > 0 {
		m.ValidationCatchRate = float64(valErrorPhases) / float64(errorPhases)
	}

	return m
}

// ComputeStructuralMetrics computes plan quality indicators from DAG structure,
// wave grouping, and per-epic task counts. Pure function with no side effects.
func ComputeStructuralMetrics(dag DAG, waves [][]string, taskCounts map[string]int) PlanStructuralMetrics {
	nodeCount := len(dag.Nodes)

	var fanout float64
	if nodeCount > 0 {
		totalTasks := 0
		for _, n := range dag.Nodes {
			totalTasks += taskCounts[n]
		}
		fanout = float64(totalTasks) / float64(nodeCount)
	}

	var density float64
	if nodeCount > 0 {
		totalEdges := 0
		for _, deps := range dag.DependsOn {
			totalEdges += len(deps)
		}
		density = float64(totalEdges) / float64(nodeCount)
	}

	var waveTasks []float64
	for _, wave := range waves {
		var count float64
		for _, epic := range wave {
			count += float64(taskCounts[epic])
		}
		waveTasks = append(waveTasks, count)
	}

	return PlanStructuralMetrics{
		CriticalPathLength:   criticalPathLength(dag),
		FanoutRatio:          fanout,
		DependencyDensity:    density,
		WaveBalanceGini:      giniCoefficient(waveTasks),
		InterfaceConsistency: 0.0,
	}
}

// criticalPathLength computes the longest path (in edges) in the DAG.
// Returns 0 for empty DAG or DAG with no dependencies.
func criticalPathLength(dag DAG) int {
	if len(dag.Nodes) == 0 {
		return 0
	}

	// DP: depth[node] = 1 + max(depth[dep] for dep in DependsOn[node]).
	// Nodes with no dependencies have depth 0.
	depth := make(map[string]int, len(dag.Nodes))

	var computeDepth func(node string) int
	computeDepth = func(node string) int {
		if d, ok := depth[node]; ok {
			return d
		}
		maxDep := 0
		for _, dep := range dag.DependsOn[node] {
			if d := computeDepth(dep); d+1 > maxDep {
				maxDep = d + 1
			}
		}
		depth[node] = maxDep
		return maxDep
	}

	maxPath := 0
	for _, n := range dag.Nodes {
		if d := computeDepth(n); d > maxPath {
			maxPath = d
		}
	}
	return maxPath
}

// giniCoefficient computes the Gini coefficient for a distribution of values.
// Returns 0.0 for empty, single-element, or all-zero input.
// Formula: G = Σ_i Σ_j |x_i - x_j| / (2 * n * Σ x_i).
func giniCoefficient(values []float64) float64 {
	n := len(values)
	if n <= 1 {
		return 0.0
	}

	var sum float64
	for _, v := range values {
		sum += v
	}
	if sum == 0 {
		return 0.0
	}

	var diffSum float64
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			diffSum += math.Abs(values[i] - values[j])
		}
	}

	return diffSum / (2.0 * float64(n) * sum)
}
