package plan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
)

// jsonlPhaseRecord is the JSONL representation of a PhaseResult.
// Uses OTel GenAI naming for token fields and simplified types
// (count instead of slice for validation errors, RFC3339 string for timestamp).
type jsonlPhaseRecord struct {
	Phase            string  `json:"phase"`
	Timestamp        string  `json:"timestamp"`
	ElapsedSeconds   float64 `json:"elapsed_s"`
	InputTokens      int     `json:"gen_ai.usage.input_tokens"`
	OutputTokens     int     `json:"gen_ai.usage.output_tokens"`
	CacheReadTokens  int     `json:"gen_ai.usage.cache_read_tokens"`
	CostUSD          float64 `json:"cost_usd"`
	PromptHash       string  `json:"prompt_hash"`
	ReasoningLevel   string  `json:"reasoning"`
	ValidationErrors int     `json:"validation_errors"`
	ReviewSeverity   string  `json:"review_severity"`
	PatchApplied     bool    `json:"patch_applied"`
	FallbackUsed     bool    `json:"fallback_used"`
}

// SaveRunLog appends a single PhaseResult as one JSONL line to the given path.
// Creates the file if it does not exist; appends if it does.
func SaveRunLog(path string, result PhaseResult) error {
	rec := jsonlPhaseRecord{
		Phase:            result.Phase,
		Timestamp:        result.Timestamp.Format("2006-01-02T15:04:05Z07:00"),
		ElapsedSeconds:   result.ElapsedSeconds,
		InputTokens:      result.InputTokens,
		OutputTokens:     result.OutputTokens,
		CacheReadTokens:  result.CacheReadTokens,
		CostUSD:          result.CostUSD,
		PromptHash:       result.PromptHash,
		ReasoningLevel:   result.ReasoningLevel,
		ValidationErrors: len(result.ValidationErrors),
		ReviewSeverity:   result.ReviewSeverity,
		PatchApplied:     result.PatchApplied,
		FallbackUsed:     result.FallbackUsed,
	}

	data, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("plan: save run log: %w", err)
	}
	data = append(data, '\n')

	return appendToFile(path, data)
}

// SaveRunSummary appends a RunMetrics summary as one JSONL line to the given path.
// Intended to be the last line in a JSONL file after per-phase log entries.
func SaveRunSummary(path string, metrics RunMetrics) error {
	data, err := json.Marshal(metrics)
	if err != nil {
		return fmt.Errorf("plan: save run summary: %w", err)
	}
	data = append(data, '\n')

	return appendToFile(path, data)
}

// appendToFile opens a file with O_APPEND|O_CREATE|O_WRONLY and writes data.
func appendToFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("plan: save run log: %w", err)
	}
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil {
		return fmt.Errorf("plan: save run log: %w", writeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("plan: save run log: %w", closeErr)
	}
	return nil
}

// PromptHash returns the first 8 hex characters of the SHA-256 hash of the prompt.
// Deterministic: same input always produces same output.
func PromptHash(prompt string) string {
	h := sha256.Sum256([]byte(prompt))
	return hex.EncodeToString(h[:4])
}
