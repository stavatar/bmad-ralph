package plan

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestParseEpicPlan_Scenarios(t *testing.T) {
	goldenFixture, err := os.ReadFile("testdata/epic_plan.yaml")
	if err != nil {
		t.Fatalf("failed to read golden fixture: %v", err)
	}

	tests := []struct {
		name           string
		input          []byte
		wantErr        error
		wantErrMsg     string
		wantEpicCount  int
		wantNodes      []string
		wantDepsCount  int
		checkShared    bool
		checkDAGDetail bool
	}{
		{
			name:           "happy path golden fixture",
			input:          goldenFixture,
			wantEpicCount:  3,
			wantNodes:      []string{"auth-system", "user-api", "admin-panel"},
			wantDepsCount:  2,
			checkShared:    true,
			checkDAGDetail: true,
		},
		{
			name: "duplicate epic ID",
			input: []byte(`epics:
  - id: "auth-system"
    title: "Auth"
  - id: "auth-system"
    title: "Auth duplicate"
`),
			wantErr:    ErrDuplicateEpicID,
			wantErrMsg: "plan: parse:",
		},
		{
			name: "invalid ID uppercase",
			input: []byte(`epics:
  - id: "AuthSystem"
    title: "Auth"
`),
			wantErr:    ErrInvalidEpicID,
			wantErrMsg: "plan: parse:",
		},
		{
			name: "invalid ID with spaces",
			input: []byte(`epics:
  - id: "auth system"
    title: "Auth"
`),
			wantErr:    ErrInvalidEpicID,
			wantErrMsg: "plan: parse:",
		},
		{
			name:          "empty YAML",
			input:         []byte(""),
			wantErr:       nil,
			wantEpicCount: 0,
			wantNodes:     []string{},
		},
		{
			name:       "malformed YAML",
			input:      []byte(":\n  :\n    - [invalid"),
			wantErr:    nil,
			wantErrMsg: "plan: parse:",
		},
		{
			name: "no epics key",
			input: []byte(`other_key: value
`),
			wantEpicCount: 0,
			wantNodes:     []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan, dag, err := ParseEpicPlan(tt.input)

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
				return
			}

			// Malformed YAML returns parse error (not sentinel).
			if tt.wantErrMsg != "" && err != nil {
				if !strings.Contains(err.Error(), tt.wantErrMsg) {
					t.Errorf("error message %q does not contain %q", err.Error(), tt.wantErrMsg)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if plan == nil {
				// Empty/nil plan is valid for empty input.
				if tt.wantEpicCount > 0 {
					t.Fatalf("expected %d epics, got nil plan", tt.wantEpicCount)
				}
				return
			}

			if len(plan.Epics) != tt.wantEpicCount {
				t.Errorf("epic count: got %d, want %d", len(plan.Epics), tt.wantEpicCount)
			}

			if tt.wantNodes != nil {
				if len(dag.Nodes) != len(tt.wantNodes) {
					t.Fatalf("DAG.Nodes count: got %d, want %d", len(dag.Nodes), len(tt.wantNodes))
				}
				for i, n := range dag.Nodes {
					if n != tt.wantNodes[i] {
						t.Errorf("DAG.Nodes[%d]: got %q, want %q", i, n, tt.wantNodes[i])
					}
				}
			}

			if tt.checkDAGDetail {
				if len(dag.DependsOn) != tt.wantDepsCount {
					t.Errorf("DAG.DependsOn count: got %d, want %d", len(dag.DependsOn), tt.wantDepsCount)
				}
				// user-api depends on auth-system.
				if deps, ok := dag.DependsOn["user-api"]; !ok {
					t.Error("DAG.DependsOn missing user-api")
				} else if len(deps) != 1 || deps[0] != "auth-system" {
					t.Errorf("user-api deps: got %v, want [auth-system]", deps)
				}
				// admin-panel depends on auth-system and user-api.
				if deps, ok := dag.DependsOn["admin-panel"]; !ok {
					t.Error("DAG.DependsOn missing admin-panel")
				} else if len(deps) != 2 {
					t.Errorf("admin-panel deps count: got %d, want 2", len(deps))
				}
			}

			if tt.checkShared {
				// auth-system has shared_files.
				if len(plan.Epics[0].SharedFiles) != 1 {
					t.Errorf("auth-system shared_files count: got %d, want 1", len(plan.Epics[0].SharedFiles))
				}
				if plan.Epics[0].SharedFiles[0] != "config/config.go" {
					t.Errorf("auth-system shared_files[0]: got %q, want %q", plan.Epics[0].SharedFiles[0], "config/config.go")
				}
				// user-api has 2 shared_files.
				if len(plan.Epics[1].SharedFiles) != 2 {
					t.Errorf("user-api shared_files count: got %d, want 2", len(plan.Epics[1].SharedFiles))
				}
			}
		})
	}
}
