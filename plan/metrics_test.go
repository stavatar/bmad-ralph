package plan

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func TestAggregatePhases_ThreePhases(t *testing.T) {
	phases := []PhaseResult{
		{
			Phase:            "epic-plan",
			ElapsedSeconds:   10.5,
			InputTokens:      1000,
			OutputTokens:     500,
			CacheReadTokens:  200,
			CacheWriteTokens: 50,
			CostUSD:          0.01,
			ReviewSeverity:   "OK",
		},
		{
			Phase:            "tasks-auth",
			ElapsedSeconds:   20.0,
			InputTokens:      2000,
			OutputTokens:     800,
			CacheReadTokens:  400,
			CacheWriteTokens: 100,
			CostUSD:          0.02,
			ReviewSeverity:   "CRITICAL",
			FallbackUsed:     true,
			ValidationErrors: []ValidationError{{Field: "yaml", Message: "bad", Fatal: true}},
		},
		{
			Phase:           "tasks-payments",
			ElapsedSeconds:  15.0,
			InputTokens:     1500,
			OutputTokens:    600,
			CacheReadTokens: 0,
			CostUSD:         0.015,
			ReviewSeverity:  "OK",
		},
	}

	m := AggregatePhases(phases)

	if m.TotalElapsed != 45.5 {
		t.Errorf("TotalElapsed = %v, want 45.5", m.TotalElapsed)
	}
	if m.TotalInputTokens != 4500 {
		t.Errorf("TotalInputTokens = %d, want 4500", m.TotalInputTokens)
	}
	if m.TotalOutputTokens != 1900 {
		t.Errorf("TotalOutputTokens = %d, want 1900", m.TotalOutputTokens)
	}
	wantCost := 0.045
	if math.Abs(m.TotalCostUSD-wantCost) > 1e-9 {
		t.Errorf("TotalCostUSD = %v, want %v", m.TotalCostUSD, wantCost)
	}

	// CacheHitRate = 600 / (600 + 4500) = 600/5100
	wantCacheRate := 600.0 / 5100.0
	if math.Abs(m.CacheHitRate-wantCacheRate) > 1e-9 {
		t.Errorf("CacheHitRate = %v, want %v", m.CacheHitRate, wantCacheRate)
	}

	// ReviewPassRate = 2 OK / 3 reviewed = 0.6667
	wantReviewRate := 2.0 / 3.0
	if math.Abs(m.ReviewPassRate-wantReviewRate) > 1e-9 {
		t.Errorf("ReviewPassRate = %v, want %v", m.ReviewPassRate, wantReviewRate)
	}

	// FallbackRate = 1/3
	wantFallbackRate := 1.0 / 3.0
	if math.Abs(m.FallbackRate-wantFallbackRate) > 1e-9 {
		t.Errorf("FallbackRate = %v, want %v", m.FallbackRate, wantFallbackRate)
	}

	// ValidationCatchRate = 1 val-error phase / 1 error phase (CRITICAL counts as error)
	// error phases: phase 2 (CRITICAL + val errors) = 1 error phase with val errors
	// Actually: phase 2 has val errors AND review errors -> errorPhases=1, valErrorPhases=1
	// But: phase 1 is OK -> no error. phase 3 is OK -> no error.
	// So ValidationCatchRate = 1/1 = 1.0
	if m.ValidationCatchRate != 1.0 {
		t.Errorf("ValidationCatchRate = %v, want 1.0", m.ValidationCatchRate)
	}

	if len(m.Phases) != 3 {
		t.Errorf("len(Phases) = %d, want 3", len(m.Phases))
	}
}

func TestAggregatePhases_CacheHitRate(t *testing.T) {
	tests := []struct {
		name            string
		cacheReadTokens []int
		inputTokens     []int
		wantRate        float64
	}{
		{
			name:            "AC-4.1.2 example",
			cacheReadTokens: []int{100, 200, 300},
			inputTokens:     []int{400, 500, 600},
			wantRate:        600.0 / (600.0 + 1500.0), // 600/2100 ≈ 0.2857
		},
		{
			name:            "all cache",
			cacheReadTokens: []int{1000, 2000},
			inputTokens:     []int{0, 0},
			wantRate:        1.0, // 3000 / (3000 + 0) = 1.0
		},
		{
			name:            "no cache",
			cacheReadTokens: []int{0, 0},
			inputTokens:     []int{1000, 2000},
			wantRate:        0.0, // 0 / (0 + 3000) = 0.0
		},
		{
			name:            "single phase",
			cacheReadTokens: []int{500},
			inputTokens:     []int{500},
			wantRate:        0.5,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var phases []PhaseResult
			for i := range tt.cacheReadTokens {
				phases = append(phases, PhaseResult{
					CacheReadTokens: tt.cacheReadTokens[i],
					InputTokens:     tt.inputTokens[i],
				})
			}
			m := AggregatePhases(phases)
			if math.Abs(m.CacheHitRate-tt.wantRate) > 1e-9 {
				t.Errorf("CacheHitRate = %v, want %v", m.CacheHitRate, tt.wantRate)
			}
		})
	}
}

func TestAggregatePhases_CacheHitRate_ZeroDivision(t *testing.T) {
	phases := []PhaseResult{
		{CacheReadTokens: 0, InputTokens: 0},
		{CacheReadTokens: 0, InputTokens: 0},
	}
	m := AggregatePhases(phases)
	if m.CacheHitRate != 0.0 {
		t.Errorf("CacheHitRate = %v, want 0.0 (zero division guard)", m.CacheHitRate)
	}
}

func TestAggregatePhases_EmptySlice(t *testing.T) {
	tests := []struct {
		name   string
		phases []PhaseResult
	}{
		{name: "nil", phases: nil},
		{name: "empty", phases: []PhaseResult{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := AggregatePhases(tt.phases)
			if m.TotalElapsed != 0 {
				t.Errorf("TotalElapsed = %v, want 0", m.TotalElapsed)
			}
			if m.TotalCostUSD != 0 {
				t.Errorf("TotalCostUSD = %v, want 0", m.TotalCostUSD)
			}
			if m.TotalInputTokens != 0 {
				t.Errorf("TotalInputTokens = %d, want 0", m.TotalInputTokens)
			}
			if m.TotalOutputTokens != 0 {
				t.Errorf("TotalOutputTokens = %d, want 0", m.TotalOutputTokens)
			}
			if m.CacheHitRate != 0 {
				t.Errorf("CacheHitRate = %v, want 0", m.CacheHitRate)
			}
			if m.ReviewPassRate != 0 {
				t.Errorf("ReviewPassRate = %v, want 0", m.ReviewPassRate)
			}
			if m.FallbackRate != 0 {
				t.Errorf("FallbackRate = %v, want 0", m.FallbackRate)
			}
			if m.ValidationCatchRate != 0 {
				t.Errorf("ValidationCatchRate = %v, want 0", m.ValidationCatchRate)
			}
		})
	}
}

func TestPhaseResult_JSONSerializable(t *testing.T) {
	pr := PhaseResult{
		Phase:            "epic-plan",
		ElapsedSeconds:   12.5,
		ValidationErrors: []ValidationError{{Field: "yaml", Message: "bad yaml", Fatal: true}},
		ReviewSeverity:   "CRITICAL",
		ReviewIssues:     []string{"issue-1", "issue-2"},
		PatchApplied:     true,
		PatchSucceeded:   false,
		FallbackUsed:     true,
		Timestamp:        time.Date(2026, 3, 13, 10, 0, 0, 0, time.UTC),
		InputTokens:      5000,
		OutputTokens:     2000,
		CacheReadTokens:  1000,
		CacheWriteTokens: 500,
		CostUSD:          0.05,
		PromptHash:       "abc12345",
		EpicID:           "auth",
		ReasoningLevel:   "high",
	}

	data, err := json.Marshal(pr)
	if err != nil {
		t.Fatalf("json.Marshal error: %v", err)
	}

	var got PhaseResult
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal error: %v", err)
	}

	if got.Phase != pr.Phase {
		t.Errorf("Phase = %q, want %q", got.Phase, pr.Phase)
	}
	if got.ElapsedSeconds != pr.ElapsedSeconds {
		t.Errorf("ElapsedSeconds = %v, want %v", got.ElapsedSeconds, pr.ElapsedSeconds)
	}
	if len(got.ValidationErrors) != 1 {
		t.Errorf("len(ValidationErrors) = %d, want 1", len(got.ValidationErrors))
	}
	if got.ReviewSeverity != pr.ReviewSeverity {
		t.Errorf("ReviewSeverity = %q, want %q", got.ReviewSeverity, pr.ReviewSeverity)
	}
	if len(got.ReviewIssues) != 2 {
		t.Errorf("len(ReviewIssues) = %d, want 2", len(got.ReviewIssues))
	}
	if got.PatchApplied != pr.PatchApplied {
		t.Errorf("PatchApplied = %v, want %v", got.PatchApplied, pr.PatchApplied)
	}
	if got.PatchSucceeded != pr.PatchSucceeded {
		t.Errorf("PatchSucceeded = %v, want %v", got.PatchSucceeded, pr.PatchSucceeded)
	}
	if got.FallbackUsed != pr.FallbackUsed {
		t.Errorf("FallbackUsed = %v, want %v", got.FallbackUsed, pr.FallbackUsed)
	}
	if !got.Timestamp.Equal(pr.Timestamp) {
		t.Errorf("Timestamp = %v, want %v", got.Timestamp, pr.Timestamp)
	}
	if got.InputTokens != pr.InputTokens {
		t.Errorf("InputTokens = %d, want %d", got.InputTokens, pr.InputTokens)
	}
	if got.OutputTokens != pr.OutputTokens {
		t.Errorf("OutputTokens = %d, want %d", got.OutputTokens, pr.OutputTokens)
	}
	if got.CacheReadTokens != pr.CacheReadTokens {
		t.Errorf("CacheReadTokens = %d, want %d", got.CacheReadTokens, pr.CacheReadTokens)
	}
	if got.CacheWriteTokens != pr.CacheWriteTokens {
		t.Errorf("CacheWriteTokens = %d, want %d", got.CacheWriteTokens, pr.CacheWriteTokens)
	}
	if got.CostUSD != pr.CostUSD {
		t.Errorf("CostUSD = %v, want %v", got.CostUSD, pr.CostUSD)
	}
	if got.PromptHash != pr.PromptHash {
		t.Errorf("PromptHash = %q, want %q", got.PromptHash, pr.PromptHash)
	}
	if got.EpicID != pr.EpicID {
		t.Errorf("EpicID = %q, want %q", got.EpicID, pr.EpicID)
	}
	if got.ReasoningLevel != pr.ReasoningLevel {
		t.Errorf("ReasoningLevel = %q, want %q", got.ReasoningLevel, pr.ReasoningLevel)
	}
}

func TestRunMetrics_JSONSerializable(t *testing.T) {
	rm := RunMetrics{
		RunID:             "run-123",
		StartAt:           time.Date(2026, 3, 13, 10, 0, 0, 0, time.UTC),
		TotalElapsed:      45.5,
		TotalCostUSD:      0.15,
		TotalInputTokens:  10000,
		TotalOutputTokens: 5000,
		CacheHitRate:      0.35,
		Phases: []PhaseResult{
			{Phase: "epic-plan", InputTokens: 5000},
			{Phase: "tasks", InputTokens: 5000},
		},
		Quality: PlanStructuralMetrics{
			CriticalPathLength:   3,
			FanoutRatio:          1.5,
			DependencyDensity:    0.3,
			WaveBalanceGini:      0.1,
			InterfaceConsistency: 0.95,
		},
		ValidationCatchRate: 0.5,
		ReviewPassRate:      0.75,
		FallbackRate:        0.1,
		EpicCount:           5,
		TaskCount:           20,
		WaveCount:           3,
	}

	data, err := json.Marshal(rm)
	if err != nil {
		t.Fatalf("json.Marshal error: %v", err)
	}

	var got RunMetrics
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal error: %v", err)
	}

	if got.RunID != rm.RunID {
		t.Errorf("RunID = %q, want %q", got.RunID, rm.RunID)
	}
	if !got.StartAt.Equal(rm.StartAt) {
		t.Errorf("StartAt = %v, want %v", got.StartAt, rm.StartAt)
	}
	if got.TotalElapsed != rm.TotalElapsed {
		t.Errorf("TotalElapsed = %v, want %v", got.TotalElapsed, rm.TotalElapsed)
	}
	if got.TotalCostUSD != rm.TotalCostUSD {
		t.Errorf("TotalCostUSD = %v, want %v", got.TotalCostUSD, rm.TotalCostUSD)
	}
	if got.TotalInputTokens != rm.TotalInputTokens {
		t.Errorf("TotalInputTokens = %d, want %d", got.TotalInputTokens, rm.TotalInputTokens)
	}
	if got.TotalOutputTokens != rm.TotalOutputTokens {
		t.Errorf("TotalOutputTokens = %d, want %d", got.TotalOutputTokens, rm.TotalOutputTokens)
	}
	if got.CacheHitRate != rm.CacheHitRate {
		t.Errorf("CacheHitRate = %v, want %v", got.CacheHitRate, rm.CacheHitRate)
	}
	if len(got.Phases) != 2 {
		t.Errorf("len(Phases) = %d, want 2", len(got.Phases))
	}
	if got.Quality.CriticalPathLength != 3 {
		t.Errorf("Quality.CriticalPathLength = %d, want 3", got.Quality.CriticalPathLength)
	}
	if got.EpicCount != rm.EpicCount {
		t.Errorf("EpicCount = %d, want %d", got.EpicCount, rm.EpicCount)
	}
	if got.TaskCount != rm.TaskCount {
		t.Errorf("TaskCount = %d, want %d", got.TaskCount, rm.TaskCount)
	}
	if got.WaveCount != rm.WaveCount {
		t.Errorf("WaveCount = %d, want %d", got.WaveCount, rm.WaveCount)
	}
}

func TestAggregatePhases_ValidationCatchRate(t *testing.T) {
	tests := []struct {
		name     string
		phases   []PhaseResult
		wantRate float64
	}{
		{
			name: "all have val errors",
			phases: []PhaseResult{
				{ReviewSeverity: "CRITICAL", ValidationErrors: []ValidationError{{Field: "a", Fatal: true}}},
				{ReviewSeverity: "HIGH", ValidationErrors: []ValidationError{{Field: "b", Fatal: true}}},
			},
			wantRate: 1.0, // 2/2
		},
		{
			name: "only review errors no val",
			phases: []PhaseResult{
				{ReviewSeverity: "CRITICAL"},
				{ReviewSeverity: "HIGH"},
			},
			wantRate: 0.0, // 0/2
		},
		{
			name: "mixed",
			phases: []PhaseResult{
				{ReviewSeverity: "CRITICAL", ValidationErrors: []ValidationError{{Field: "a", Fatal: true}}},
				{ReviewSeverity: "HIGH"},
				{ReviewSeverity: "OK"},
			},
			wantRate: 0.5, // 1 val-error phase / 2 error phases
		},
		{
			name: "no errors at all",
			phases: []PhaseResult{
				{ReviewSeverity: "OK"},
				{ReviewSeverity: "OK"},
			},
			wantRate: 0.0, // 0 error phases -> guard
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := AggregatePhases(tt.phases)
			if math.Abs(m.ValidationCatchRate-tt.wantRate) > 1e-9 {
				t.Errorf("ValidationCatchRate = %v, want %v", m.ValidationCatchRate, tt.wantRate)
			}
		})
	}
}

func TestAggregatePhases_ReviewPassRate(t *testing.T) {
	tests := []struct {
		name     string
		phases   []PhaseResult
		wantRate float64
	}{
		{
			name: "all OK",
			phases: []PhaseResult{
				{ReviewSeverity: "OK"},
				{ReviewSeverity: "OK"},
			},
			wantRate: 1.0,
		},
		{
			name: "none OK",
			phases: []PhaseResult{
				{ReviewSeverity: "CRITICAL"},
				{ReviewSeverity: "HIGH"},
			},
			wantRate: 0.0,
		},
		{
			name: "mixed with unreviewed",
			phases: []PhaseResult{
				{ReviewSeverity: "OK"},
				{ReviewSeverity: "CRITICAL"},
				{ReviewSeverity: ""}, // unreviewed
			},
			wantRate: 0.5, // 1/2 reviewed
		},
		{
			name: "all unreviewed",
			phases: []PhaseResult{
				{ReviewSeverity: ""},
				{ReviewSeverity: ""},
			},
			wantRate: 0.0, // 0 reviewed -> guard
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := AggregatePhases(tt.phases)
			if math.Abs(m.ReviewPassRate-tt.wantRate) > 1e-9 {
				t.Errorf("ReviewPassRate = %v, want %v", m.ReviewPassRate, tt.wantRate)
			}
		})
	}
}

func TestAggregatePhases_FallbackRate(t *testing.T) {
	tests := []struct {
		name     string
		phases   []PhaseResult
		wantRate float64
	}{
		{
			name: "no fallbacks",
			phases: []PhaseResult{
				{FallbackUsed: false},
				{FallbackUsed: false},
			},
			wantRate: 0.0,
		},
		{
			name: "all fallbacks",
			phases: []PhaseResult{
				{FallbackUsed: true},
				{FallbackUsed: true},
			},
			wantRate: 1.0,
		},
		{
			name: "mixed",
			phases: []PhaseResult{
				{FallbackUsed: true},
				{FallbackUsed: false},
				{FallbackUsed: false},
				{FallbackUsed: true},
			},
			wantRate: 0.5,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := AggregatePhases(tt.phases)
			if math.Abs(m.FallbackRate-tt.wantRate) > 1e-9 {
				t.Errorf("FallbackRate = %v, want %v", m.FallbackRate, tt.wantRate)
			}
		})
	}
}

func TestComputeStructuralMetrics_NoDependencies(t *testing.T) {
	dag := DAG{
		Nodes:     []string{"A", "B", "C"},
		DependsOn: map[string][]string{},
	}
	waves := [][]string{{"A", "B", "C"}}
	taskCounts := map[string]int{"A": 5, "B": 5, "C": 5}

	m := ComputeStructuralMetrics(dag, waves, taskCounts)

	if m.CriticalPathLength != 0 {
		t.Errorf("CriticalPathLength = %d, want 0", m.CriticalPathLength)
	}
	if m.DependencyDensity != 0 {
		t.Errorf("DependencyDensity = %v, want 0", m.DependencyDensity)
	}
}

func TestComputeStructuralMetrics_LinearChain(t *testing.T) {
	dag := DAG{
		Nodes: []string{"A", "B", "C", "D"},
		DependsOn: map[string][]string{
			"B": {"A"},
			"C": {"B"},
			"D": {"C"},
		},
	}
	waves := [][]string{{"A"}, {"B"}, {"C"}, {"D"}}
	taskCounts := map[string]int{"A": 3, "B": 3, "C": 3, "D": 3}

	m := ComputeStructuralMetrics(dag, waves, taskCounts)

	if m.CriticalPathLength != 3 {
		t.Errorf("CriticalPathLength = %d, want 3", m.CriticalPathLength)
	}
}

func TestComputeStructuralMetrics_Diamond(t *testing.T) {
	dag := DAG{
		Nodes: []string{"A", "B", "C", "D"},
		DependsOn: map[string][]string{
			"B": {"A"},
			"C": {"A"},
			"D": {"B", "C"},
		},
	}
	waves := [][]string{{"A"}, {"B", "C"}, {"D"}}
	taskCounts := map[string]int{"A": 2, "B": 2, "C": 2, "D": 2}

	m := ComputeStructuralMetrics(dag, waves, taskCounts)

	if m.CriticalPathLength != 2 {
		t.Errorf("CriticalPathLength = %d, want 2", m.CriticalPathLength)
	}
}

func TestGiniCoefficient_EqualDistribution(t *testing.T) {
	g := giniCoefficient([]float64{10, 10, 10})
	if g != 0.0 {
		t.Errorf("Gini = %v, want 0.0", g)
	}
}

func TestGiniCoefficient_SkewedDistribution(t *testing.T) {
	// AC-4.2.4: skewed [10, 1, 1] → Gini = 0.5 (mathematically exact).
	// AC says "> 0.5" but Gini([10,1,1]) = 36/(2*3*12) = 0.5 exactly.
	// Assert >= 0.5 to match AC intent; verify with stricter input too.
	g := giniCoefficient([]float64{10, 1, 1})
	if g < 0.5 {
		t.Errorf("Gini([10,1,1]) = %v, want >= 0.5", g)
	}

	// More skewed distribution should be strictly > 0.5
	g2 := giniCoefficient([]float64{100, 1, 1})
	if g2 <= 0.5 {
		t.Errorf("Gini([100,1,1]) = %v, want > 0.5", g2)
	}
}

func TestGiniCoefficient_SingleValue(t *testing.T) {
	g := giniCoefficient([]float64{42})
	if g != 0.0 {
		t.Errorf("Gini = %v, want 0.0", g)
	}
}

func TestGiniCoefficient_Empty(t *testing.T) {
	g := giniCoefficient([]float64{})
	if g != 0.0 {
		t.Errorf("Gini = %v, want 0.0", g)
	}
}

func TestComputeStructuralMetrics_FanoutRatio(t *testing.T) {
	dag := DAG{
		Nodes:     []string{"A", "B"},
		DependsOn: map[string][]string{},
	}
	waves := [][]string{{"A", "B"}}
	taskCounts := map[string]int{"A": 10, "B": 6}

	m := ComputeStructuralMetrics(dag, waves, taskCounts)

	wantFanout := 8.0 // (10 + 6) / 2
	if m.FanoutRatio != wantFanout {
		t.Errorf("FanoutRatio = %v, want %v", m.FanoutRatio, wantFanout)
	}
}

func TestComputeStructuralMetrics_DependencyDensity(t *testing.T) {
	dag := DAG{
		Nodes: []string{"A", "B", "C", "D"},
		DependsOn: map[string][]string{
			"B": {"A"},
			"C": {"A"},
			"D": {"B", "C"},
		},
	}
	waves := [][]string{{"A"}, {"B", "C"}, {"D"}}
	taskCounts := map[string]int{"A": 1, "B": 1, "C": 1, "D": 1}

	m := ComputeStructuralMetrics(dag, waves, taskCounts)

	// totalEdges = 1 + 1 + 2 = 4, nodes = 4 → density = 1.0
	if m.DependencyDensity != 1.0 {
		t.Errorf("DependencyDensity = %v, want 1.0", m.DependencyDensity)
	}
}

func TestComputeStructuralMetrics_InterfaceConsistency_Placeholder(t *testing.T) {
	dag := DAG{
		Nodes:     []string{"A"},
		DependsOn: map[string][]string{},
	}

	m := ComputeStructuralMetrics(dag, [][]string{{"A"}}, map[string]int{"A": 5})

	if m.InterfaceConsistency != 0.0 {
		t.Errorf("InterfaceConsistency = %v, want 0.0 (placeholder)", m.InterfaceConsistency)
	}
}

func TestComputeStructuralMetrics_Determinism(t *testing.T) {
	dag := DAG{
		Nodes: []string{"A", "B", "C"},
		DependsOn: map[string][]string{
			"B": {"A"},
			"C": {"A"},
		},
	}
	waves := [][]string{{"A"}, {"B", "C"}}
	taskCounts := map[string]int{"A": 5, "B": 3, "C": 7}

	m1 := ComputeStructuralMetrics(dag, waves, taskCounts)
	m2 := ComputeStructuralMetrics(dag, waves, taskCounts)

	if m1 != m2 {
		t.Errorf("non-deterministic: %+v != %+v", m1, m2)
	}
}

func TestComputeStructuralMetrics_EmptyDAG(t *testing.T) {
	dag := DAG{
		Nodes:     []string{},
		DependsOn: map[string][]string{},
	}

	m := ComputeStructuralMetrics(dag, [][]string{}, map[string]int{})

	want := PlanStructuralMetrics{}
	if m != want {
		t.Errorf("got %+v, want zero-value %+v", m, want)
	}
}

func TestRunMetrics_ZeroValue(t *testing.T) {
	var rm RunMetrics
	if rm.RunID != "" {
		t.Errorf("RunID = %q, want empty", rm.RunID)
	}
	if rm.TotalElapsed != 0 {
		t.Errorf("TotalElapsed = %v, want 0", rm.TotalElapsed)
	}
	if rm.TotalCostUSD != 0 {
		t.Errorf("TotalCostUSD = %v, want 0", rm.TotalCostUSD)
	}
	if rm.Phases != nil {
		t.Errorf("Phases = %v, want nil", rm.Phases)
	}
	if !rm.StartAt.IsZero() {
		t.Errorf("StartAt = %v, want zero", rm.StartAt)
	}

	// Marshal should not panic
	data, err := json.Marshal(rm)
	if err != nil {
		t.Fatalf("json.Marshal on zero RunMetrics: %v", err)
	}
	if len(data) == 0 {
		t.Error("json.Marshal produced empty output")
	}
}
