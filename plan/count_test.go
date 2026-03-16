package plan

import "testing"

func TestCountFRs_Scenarios(t *testing.T) {
	tests := []struct {
		name  string
		input []byte
		want  int
	}{
		{
			name:  "basic FR formats",
			input: []byte("FR1\nFR2\nFR.3\n"),
			want:  3,
		},
		{
			name:  "false positive prevention INFRASTRUCTURE",
			input: []byte("INFRASTRUCTURE requirements\nSome INFRA text\n"),
			want:  0,
		},
		{
			name:  "list markers",
			input: []byte("- FR1\n* FR2\n  FR3\n"),
			want:  3,
		},
		{
			name:  "empty input",
			input: []byte{},
			want:  0,
		},
		{
			name:  "separator variants",
			input: []byte("FR-1\nFR.2\n"),
			want:  2,
		},
		{
			name:  "mixed content with false positive",
			input: []byte("INFRASTRUCTURE\nFR1 is important\nsome OFFERING text\n"),
			want:  1,
		},
		{
			name:  "multiline realistic document",
			input: []byte("# PRD\n\n## Requirements\n\n- FR1: User login\n- FR2: Dashboard\n* FR.3: Reports\n  FR-4: Export\n\n## Non-functional\n\nPerformance requirements.\n"),
			want:  4,
		},
		{
			name:  "case insensitive",
			input: []byte("fr1\nFr2\n"),
			want:  2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CountFRs(tt.input)
			if got != tt.want {
				t.Errorf("CountFRs() = %d, want %d", got, tt.want)
			}
		})
	}
}
