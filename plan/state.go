package plan

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrCorruptedState is returned when the epic state JSON file cannot be parsed.
var ErrCorruptedState = errors.New("epic state file corrupted")

// EpicState represents the persisted state of epic execution for crash recovery.
type EpicState struct {
	Version       int               `json:"version"`
	CurrentEpic   string            `json:"current_epic"`
	Wave          int               `json:"wave"`
	Completed     []string          `json:"completed"`
	Status        string            `json:"status"`
	WaveResults   map[string]string `json:"wave_results,omitempty"`  // epicID → "done"|"skipped"
	RunID         string            `json:"run_id,omitempty"`
	EpicPlanHash  string            `json:"epic_plan_hash,omitempty"`  // SHA-256 prefix of epic-plan content
	CompletedHash string            `json:"completed_hash,omitempty"` // SHA-256 prefix of sorted completed epic IDs
}

// SaveState writes the epic state to path as indented JSON via writeAtomic.
func SaveState(path string, state *EpicState) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("plan: state: save: %w", err)
	}
	if err := writeAtomic(path, data); err != nil {
		return fmt.Errorf("plan: state: save: %w", err)
	}
	return nil
}

// LoadState reads and parses epic state JSON from path.
// Returns os.ErrNotExist if the file does not exist (caller creates fresh state).
// Returns ErrCorruptedState (wrapped) if JSON is invalid.
// Returns other file errors wrapped with "plan: state: load:".
func LoadState(path string) (*EpicState, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return nil, fmt.Errorf("plan: state: load: %w", err)
	}

	var state EpicState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("plan: state: load: %w", ErrCorruptedState)
	}
	return &state, nil
}

// ScanEpicProgress iterates over epicIDs, reads sprint-tasks-{id}.md files,
// and determines which epics are completed (all tasks checked [x]).
// Returns the first incomplete epic as currentEpic and all preceding ones as completed.
// If all epics are complete, currentEpic is empty and completed contains all IDs.
func ScanEpicProgress(dir string, epicIDs []string) (currentEpic string, completed []string, err error) {
	for _, id := range epicIDs {
		path := filepath.Join(dir, "sprint-tasks-"+id+".md")
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			if errors.Is(readErr, os.ErrNotExist) {
				// Missing file means epic is not complete.
				return id, completed, nil
			}
			return "", nil, fmt.Errorf("plan: state: scan: %w", readErr)
		}

		// Check if any open tasks remain.
		if strings.Contains(string(data), "- [ ]") {
			return id, completed, nil
		}
		completed = append(completed, id)
	}

	// All epics completed.
	return "", completed, nil
}
