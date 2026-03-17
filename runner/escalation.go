package runner

import (
	"regexp"
	"strings"
)

// blockerRE matches the BLOCKER signal in session output.
// Format: [BLOCKER: reason description] — case-insensitive, first match.
var blockerRE = regexp.MustCompile(`(?i)\[BLOCKER:\s*(.+)\]`)

// ParseBlocker extracts the blocker reason from raw session output.
// Returns the trimmed reason string, or "" if no BLOCKER marker found.
func ParseBlocker(rawOutput string) string {
	m := blockerRE.FindStringSubmatch(rawOutput)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(m[1])
}
