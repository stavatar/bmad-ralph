package plan

import (
	"errors"
	"sort"
	"strings"
	"testing"
)

func TestTopoSort_Scenarios(t *testing.T) {
	tests := []struct {
		name       string
		dag        DAG
		wantWaves  [][]string
		wantErr    error
		wantErrMsg string
	}{
		{
			name: "linear A->B->C",
			dag: DAG{
				Nodes:     []string{"A", "B", "C"},
				DependsOn: map[string][]string{"B": {"A"}, "C": {"B"}},
			},
			wantWaves: [][]string{{"A"}, {"B"}, {"C"}},
		},
		{
			name: "diamond",
			dag: DAG{
				Nodes:     []string{"A", "B", "C", "D"},
				DependsOn: map[string][]string{"B": {"A"}, "C": {"A"}, "D": {"B", "C"}},
			},
			wantWaves: [][]string{{"A"}, {"B", "C"}, {"D"}},
		},
		{
			name: "cycle A->B->C->A",
			dag: DAG{
				Nodes:     []string{"A", "B", "C"},
				DependsOn: map[string][]string{"A": {"C"}, "B": {"A"}, "C": {"B"}},
			},
			wantErr:    ErrCycleDetected,
			wantErrMsg: "plan: toposort:",
		},
		{
			name: "self-loop",
			dag: DAG{
				Nodes:     []string{"A"},
				DependsOn: map[string][]string{"A": {"A"}},
			},
			wantErr:    ErrCycleDetected,
			wantErrMsg: "plan: toposort:",
		},
		{
			name: "empty DAG",
			dag: DAG{
				Nodes:     []string{},
				DependsOn: map[string][]string{},
			},
			wantWaves: [][]string{},
		},
		{
			name: "unknown dependency",
			dag: DAG{
				Nodes:     []string{"A"},
				DependsOn: map[string][]string{"A": {"X"}},
			},
			wantErr:    ErrUnknownDependency,
			wantErrMsg: "plan: toposort:",
		},
		{
			name: "isolated nodes all in wave 1",
			dag: DAG{
				Nodes:     []string{"A", "B", "C"},
				DependsOn: map[string][]string{},
			},
			wantWaves: [][]string{{"A", "B", "C"}},
		},
		{
			name: "duplicate dependencies deduplicated",
			dag: DAG{
				Nodes:     []string{"A", "B"},
				DependsOn: map[string][]string{"B": {"A", "A"}},
			},
			wantWaves: [][]string{{"A"}, {"B"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := TopoSort(tt.dag)

			if tt.wantErr != nil {
				if err == nil {
					t.Fatalf("expected error %v, got nil", tt.wantErr)
				}
				if !errors.Is(err, tt.wantErr) {
					t.Errorf("errors.Is: got %v, want %v", err, tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErrMsg) {
					t.Errorf("error message %q does not contain %q", err.Error(), tt.wantErrMsg)
				}
				if got != nil {
					t.Errorf("expected nil waves on error, got %v", got)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if len(got) != len(tt.wantWaves) {
				t.Fatalf("wave count: got %d, want %d; got=%v", len(got), len(tt.wantWaves), got)
			}

			for i, wave := range got {
				sort.Strings(wave)
				sort.Strings(tt.wantWaves[i])
				if len(wave) != len(tt.wantWaves[i]) {
					t.Errorf("wave[%d] length: got %d, want %d; got=%v want=%v",
						i, len(wave), len(tt.wantWaves[i]), wave, tt.wantWaves[i])
					continue
				}
				for j := range wave {
					if wave[j] != tt.wantWaves[i][j] {
						t.Errorf("wave[%d][%d]: got %q, want %q", i, j, wave[j], tt.wantWaves[i][j])
					}
				}
			}
		})
	}
}
