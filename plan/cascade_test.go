package plan

import (
	"testing"
)

// TestCascadeSkip covers all BFS cascade scenarios (AC-1 through AC-7).
func TestCascadeSkip(t *testing.T) {
	tests := []struct {
		name   string
		dag    DAG
		skipID string
		want   []string
	}{
		{
			"diamond DAG skip root",
			DAG{
				Nodes: []string{"A", "B", "C", "D"},
				DependsOn: map[string][]string{
					"B": {"A"},
					"C": {"A"},
					"D": {"B", "C"},
				},
			},
			"A",
			[]string{"B", "C", "D"},
		},
		{
			"linear chain skip middle",
			DAG{
				Nodes: []string{"A", "B", "C", "D"},
				DependsOn: map[string][]string{
					"B": {"A"},
					"C": {"B"},
					"D": {"C"},
				},
			},
			"B",
			[]string{"C", "D"},
		},
		{
			"independent epic",
			DAG{
				Nodes: []string{"A", "B", "C"},
				DependsOn: map[string][]string{
					"B": {"A"},
				},
			},
			"C",
			nil,
		},
		{
			"empty DAG",
			DAG{},
			"A",
			nil,
		},
		{
			"no dependents",
			DAG{
				Nodes:     []string{"A", "B", "C"},
				DependsOn: map[string][]string{},
			},
			"A",
			nil,
		},
		{
			"failed not in result",
			DAG{
				Nodes: []string{"A", "B"},
				DependsOn: map[string][]string{
					"B": {"A"},
				},
			},
			"A",
			[]string{"B"},
		},
		{
			"large fan out",
			DAG{
				Nodes: []string{"root", "c1", "c2", "c3", "c4", "c5", "c6", "c7", "c8", "c9", "c10"},
				DependsOn: map[string][]string{
					"c1": {"root"}, "c2": {"root"}, "c3": {"root"}, "c4": {"root"}, "c5": {"root"},
					"c6": {"root"}, "c7": {"root"}, "c8": {"root"}, "c9": {"root"}, "c10": {"root"},
				},
			},
			"root",
			[]string{"c1", "c10", "c2", "c3", "c4", "c5", "c6", "c7", "c8", "c9"},
		},
		{
			"unknown epic ID",
			DAG{
				Nodes: []string{"A", "B"},
				DependsOn: map[string][]string{
					"B": {"A"},
				},
			},
			"UNKNOWN",
			nil,
		},
		{
			"linear chain skip leaf",
			DAG{
				Nodes: []string{"A", "B", "C"},
				DependsOn: map[string][]string{
					"B": {"A"},
					"C": {"B"},
				},
			},
			"C",
			nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CascadeSkip(tt.dag, tt.skipID)
			if len(got) != len(tt.want) {
				t.Fatalf("CascadeSkip(%q) = %v (len %d), want %v (len %d)", tt.skipID, got, len(got), tt.want, len(tt.want))
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("CascadeSkip(%q)[%d] = %q, want %q", tt.skipID, i, got[i], tt.want[i])
				}
			}
		})
	}
}
