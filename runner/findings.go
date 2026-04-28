package runner

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// findingNumberRe matches inline finding number comments added by NumberFindings.
// Handles optional whitespace: <!-- finding:1 -->, <!--finding:12-->, etc.
var findingNumberRe = regexp.MustCompile(`<!--\s*finding:\d+\s*-->`)

// findingNumberExtractRe is like findingNumberRe but captures the numeric ID.
var findingNumberExtractRe = regexp.MustCompile(`<!--\s*finding:(\d+)\s*-->`)

// NumberFindings reads review-findings.md at findingsPath, strips any existing
// <!-- finding:N --> comments, then re-numbers each ### [SEVERITY] header line
// inline as "### [SEVERITY] Description <!-- finding:N -->".
//
// Idempotent: calling twice produces the same result as calling once.
// Returns nil (no write) when the file has no ### [SEVERITY] headers.
//
// Story 32-7: an absent file is also a no-op success — the lifecycle treats
// "no findings file" as semantically equivalent to "no findings to number".
// Real I/O failures (permission denied, file-as-directory, etc.) still wrap
// the error as before.
func NumberFindings(findingsPath string) error {
	data, err := os.ReadFile(findingsPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil // Story 32-7: absent file → no-op success
		}
		return fmt.Errorf("runner: number findings: %w", err)
	}

	// Strip all existing <!-- finding:N --> comments for idempotency,
	// then trim trailing spaces left by the removal.
	stripped := findingNumberRe.ReplaceAllString(string(data), "")
	rawLines := strings.Split(stripped, "\n")
	for i, l := range rawLines {
		rawLines[i] = strings.TrimRight(l, " \t")
	}
	content := strings.Join(rawLines, "\n")

	// Walk lines and append <!-- finding:N --> to each ### [SEVERITY] header.
	lines := strings.Split(content, "\n")
	n := 0
	for i, line := range lines {
		if strings.HasPrefix(line, "### [") {
			n++
			lines[i] = line + fmt.Sprintf(" <!-- finding:%d -->", n)
		}
	}

	// No headers found — leave file unchanged.
	if n == 0 {
		return nil
	}

	result := strings.Join(lines, "\n")
	if err := os.WriteFile(findingsPath, []byte(result), 0644); err != nil {
		return fmt.Errorf("runner: number findings: write: %w", err)
	}
	return nil
}

// RemoveFindings removes the finding sections identified by ids from the file at
// findingsPath. A "section" is the block from one ### [SEVERITY] header to the
// next (or end of file). Sections are matched by the <!-- finding:N --> comment
// embedded in the header by NumberFindings.
//
// Returns the []ReviewFinding parsed from the remaining (non-removed) sections.
// If ids contains a value not present in the file, the file is left unchanged.
// If all ids match all sections, the file is written empty and nil/empty slice is returned.
//
// Story 32-7: an absent file is a no-op success returning (nil, nil) — there
// are no findings to remove from a non-existent file. Real I/O failures
// (permission denied, file-as-directory, etc.) still wrap the error as before.
func RemoveFindings(findingsPath string, ids []int) ([]ReviewFinding, error) {
	data, err := os.ReadFile(findingsPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil // Story 32-7: absent file → no-op success
		}
		return nil, fmt.Errorf("runner: remove findings: %w", err)
	}

	// Build O(1) lookup set from ids.
	removeSet := make(map[int]bool, len(ids))
	for _, id := range ids {
		removeSet[id] = true
	}

	text := string(data)

	// Use findingSeverityRe (package-level in runner.go) to locate section boundaries.
	indexes := findingSeverityRe.FindAllStringSubmatchIndex(text, -1)
	matches := findingSeverityRe.FindAllStringSubmatch(text, -1)

	// Preamble: content before the first ### header, if any.
	preamble := ""
	if len(indexes) > 0 {
		preamble = text[:indexes[0][0]]
	}

	// Collect remaining sections (those NOT matching a removal id).
	var remainingSections []string
	for i, m := range matches {
		blockStart := indexes[i][0]
		blockEnd := len(text)
		if i+1 < len(indexes) {
			blockEnd = indexes[i+1][0]
		}
		block := text[blockStart:blockEnd]

		// Extract the finding number from the full header match.
		headerMatch := m[0] // full match: "### [SEVERITY] Description <!-- finding:N -->"
		numSub := findingNumberExtractRe.FindStringSubmatch(headerMatch)
		if numSub != nil {
			id, _ := strconv.Atoi(numSub[1]) // regex \d+ guarantees numeric — cannot fail
			if removeSet[id] {
				continue // remove this section
			}
		}

		remainingSections = append(remainingSections, block)
	}

	// Reconstruct remaining content.
	remaining := preamble + strings.Join(remainingSections, "")

	if err := os.WriteFile(findingsPath, []byte(remaining), 0644); err != nil {
		return nil, fmt.Errorf("runner: remove findings: write: %w", err)
	}

	// Parse []ReviewFinding from remaining sections using the same two-pass logic
	// as RealReview (runner.go:365-396).
	if len(remainingSections) == 0 {
		return nil, nil
	}

	remainingText := strings.Join(remainingSections, "")
	remIndexes := findingSeverityRe.FindAllStringSubmatchIndex(remainingText, -1)
	remMatches := findingSeverityRe.FindAllStringSubmatch(remainingText, -1)

	var findings []ReviewFinding
	for i, rm := range remMatches {
		bStart := remIndexes[i][0]
		bEnd := len(remainingText)
		if i+1 < len(remIndexes) {
			bEnd = remIndexes[i+1][0]
		}
		block := remainingText[bStart:bEnd]

		// Strip the <!-- finding:N --> comment from Description for clean output.
		desc := findingNumberRe.ReplaceAllString(strings.TrimSpace(rm[2]), "")
		desc = strings.TrimSpace(desc)

		f := ReviewFinding{
			Severity:    rm[1],
			Description: desc,
		}
		if agentMatch := findingAgentRe.FindStringSubmatch(block); agentMatch != nil {
			f.Agent = agentMatch[1]
		}
		findings = append(findings, f)
	}

	return findings, nil
}

// hasSeverityAboveLow returns true if any finding has Severity != "LOW".
// Empty severity strings are treated as non-LOW for safety (Story 28.3 defense:
// if severity didn't parse correctly, prefer escalation over silent-accept).
func hasSeverityAboveLow(findings []ReviewFinding) bool {
	for _, f := range findings {
		if f.Severity != "LOW" {
			return true
		}
	}
	return false
}
