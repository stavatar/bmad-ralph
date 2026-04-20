package runner

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

// SeverityLevel represents the severity of a review finding.
// Levels are ordered: SeverityLow < SeverityMedium < SeverityHigh < SeverityCritical.
type SeverityLevel int

const (
	// SeverityLow is the lowest severity level.
	SeverityLow SeverityLevel = iota
	// SeverityMedium is a moderate severity level.
	SeverityMedium
	// SeverityHigh is a high severity level.
	SeverityHigh
	// SeverityCritical is the highest severity level.
	SeverityCritical
)

// String returns the string representation of a SeverityLevel.
func (s SeverityLevel) String() string {
	switch s {
	case SeverityLow:
		return "LOW"
	case SeverityMedium:
		return "MEDIUM"
	case SeverityHigh:
		return "HIGH"
	case SeverityCritical:
		return "CRITICAL"
	default:
		return fmt.Sprintf("SeverityLevel(%d)", int(s))
	}
}

// ParseSeverity converts a string to a SeverityLevel.
// Case-insensitive. Returns SeverityLow for unknown or empty input.
func ParseSeverity(s string) SeverityLevel {
	switch strings.ToUpper(s) {
	case "LOW":
		return SeverityLow
	case "MEDIUM":
		return SeverityMedium
	case "HIGH":
		return SeverityHigh
	case "CRITICAL":
		return SeverityCritical
	default:
		return SeverityLow
	}
}

// ProgressiveReviewParams holds review parameters for a specific cycle
// in the progressive review scheme.
type ProgressiveReviewParams struct {
	MinSeverity     SeverityLevel
	MaxFindings     int
	IncrementalDiff bool
	HighEffort      bool
}

// ProgressiveParams returns review parameters for the given cycle number
// within a run of maxCycles total cycles. The cycle is clamped to [1, maxCycles].
//
// For maxCycles=1, returns the strictest params (CRITICAL/1/true/true).
// For maxCycles>1, severity escalates proportionally:
//   - position < 0.33 -> LOW, maxFindings=5, incremental=false, highEffort=false
//   - position <= 0.50 -> MEDIUM, maxFindings=3, incremental=true, highEffort=true
//   - position < 0.67 -> HIGH, maxFindings=1, incremental=true, highEffort=true
//   - position >= 0.67 -> CRITICAL, maxFindings=1, incremental=true, highEffort=true
func ProgressiveParams(cycle, maxCycles int) ProgressiveReviewParams {
	if maxCycles <= 1 {
		return ProgressiveReviewParams{
			MinSeverity:     SeverityCritical,
			MaxFindings:     1,
			IncrementalDiff: true,
			HighEffort:      true,
		}
	}

	// Clamp cycle to [1, maxCycles].
	if cycle < 1 {
		cycle = 1
	}
	if cycle > maxCycles {
		cycle = maxCycles
	}

	position := float64(cycle-1) / float64(maxCycles-1)

	switch {
	case position < 0.33:
		return ProgressiveReviewParams{
			MinSeverity:     SeverityLow,
			MaxFindings:     5,
			IncrementalDiff: false,
			HighEffort:      false,
		}
	case position <= 0.50: // 0.50 inclusive to ensure cycle 2 of 3 maps to MEDIUM per AC
		return ProgressiveReviewParams{
			MinSeverity:     SeverityMedium,
			MaxFindings:     3,
			IncrementalDiff: true,
			HighEffort:      true,
		}
	case position < 0.67:
		return ProgressiveReviewParams{
			MinSeverity:     SeverityHigh,
			MaxFindings:     1,
			IncrementalDiff: true,
			HighEffort:      true,
		}
	default:
		return ProgressiveReviewParams{
			MinSeverity:     SeverityCritical,
			MaxFindings:     1,
			IncrementalDiff: true,
			HighEffort:      true,
		}
	}
}

// ApplyMinSeverityFloor overrides the MinSeverity and MaxFindings in params
// so that severity escalates linearly starting from base: cycle 1 = base,
// cycle 2 = base+1, ..., capped at SeverityCritical. IncrementalDiff and
// HighEffort are preserved from the original params.
//
// MaxFindings is adjusted to match the new severity:
//   - SeverityLow     → 5
//   - SeverityMedium  → 3
//   - SeverityHigh/Critical → 1
//
// When base is empty string (config field not set), params is returned unchanged.
func ApplyMinSeverityFloor(params ProgressiveReviewParams, cycle int, base SeverityLevel) ProgressiveReviewParams {
	if cycle < 1 {
		cycle = 1
	}
	sev := SeverityLevel(int(base) + (cycle - 1))
	if sev > SeverityCritical {
		sev = SeverityCritical
	}
	params.MinSeverity = sev
	switch sev {
	case SeverityLow:
		params.MaxFindings = 5
	case SeverityMedium:
		params.MaxFindings = 3
	default: // SeverityHigh or SeverityCritical
		params.MaxFindings = 1
	}
	return params
}

// FilterBySeverity returns findings with severity >= minSeverity.
// Uses ParseSeverity to convert finding.Severity strings.
// Returns a new slice; the input is not modified.
func FilterBySeverity(findings []ReviewFinding, minSeverity SeverityLevel) []ReviewFinding {
	var result []ReviewFinding
	for _, f := range findings {
		if ParseSeverity(f.Severity) >= minSeverity {
			result = append(result, f)
		}
	}
	return result
}

// TruncateFindings sorts findings by severity descending and returns at most maxCount.
// If len(findings) <= maxCount, returns the input unchanged.
// Makes a copy before sorting to avoid mutating the caller's slice.
// Uses sort.SliceStable to preserve order among equal severities.
func TruncateFindings(findings []ReviewFinding, maxCount int) []ReviewFinding {
	if len(findings) <= maxCount {
		return findings
	}
	copied := make([]ReviewFinding, len(findings))
	copy(copied, findings)
	sort.SliceStable(copied, func(i, j int) bool {
		return ParseSeverity(copied[i].Severity) > ParseSeverity(copied[j].Severity)
	})
	return copied[:maxCount]
}

// ChunkFindings splits findings into chunks of at most chunkSize.
// Returns all findings in a single chunk when chunkSize <= 0 (disabled).
// Returns nil for empty input.
// DynamicChunkSize computes chunk size from max_turns when FindingsChunkSize=0.
// Formula: (maxTurns - overhead) / costPerFinding, minimum 1.
// Overhead = 4 (read task + run tests + git add + git commit).
// CostPerFinding = 3 (read file + edit + verify).
func DynamicChunkSize(maxTurns, cfgChunkSize int) int {
	if cfgChunkSize > 0 {
		return cfgChunkSize // explicit override
	}
	chunk := (maxTurns - 4) / 3
	if chunk < 1 {
		chunk = 1
	}
	return chunk
}

func ChunkFindings(findings []ReviewFinding, chunkSize int) [][]ReviewFinding {
	if len(findings) == 0 {
		return nil
	}
	if chunkSize <= 0 {
		return [][]ReviewFinding{findings}
	}
	var chunks [][]ReviewFinding
	for i := 0; i < len(findings); i += chunkSize {
		end := i + chunkSize
		if end > len(findings) {
			end = len(findings)
		}
		chunks = append(chunks, findings[i:end])
	}
	return chunks
}

// writeFilteredFindings rewrites review-findings.md with the given findings.
// Each finding is written as "### [SEVERITY] Description" matching the format
// parsed by findingSeverityRe in DetermineReviewOutcome.
// File, Line, and Agent fields are included when available to give executor
// actionable context for fixing findings.
func writeFilteredFindings(path string, findings []ReviewFinding) error {
	var b strings.Builder
	for _, f := range findings {
		fmt.Fprintf(&b, "### [%s] %s\n\n", f.Severity, f.Description)
		if f.File != "" {
			if f.Line > 0 {
				fmt.Fprintf(&b, "- **Location**: %s:%d\n", f.File, f.Line)
			} else {
				fmt.Fprintf(&b, "- **Location**: %s\n", f.File)
			}
		}
		if f.Agent != "" {
			fmt.Fprintf(&b, "- **Agent**: %s\n", f.Agent)
		}
		b.WriteString("\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0644)
}
