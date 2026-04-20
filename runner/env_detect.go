package runner

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// EnvPattern defines a pattern for detecting environment issues in JSONL tool_result errors.
type EnvPattern struct {
	Pattern     *regexp.Regexp
	Category    string
	FixTemplate string
}

// EnvIssue represents a detected environment issue, deduplicated by category.
type EnvIssue struct {
	Category string
	Detail   string
	FixCmd   string
	Count    int
	RawError string // raw error text from JSONL for LLM context (Story 26.4)
}

// DefaultEnvPatterns is the registry of known environment error patterns.
var DefaultEnvPatterns = []EnvPattern{
	{regexp.MustCompile(`(?i)command not found`), "missing_tool", "install the missing tool"},
	{regexp.MustCompile(`(?i)Cannot find module`), "missing_module", "npm install"},
	{regexp.MustCompile(`ECONNREFUSED`), "service_down", "start the required service"},
	{regexp.MustCompile(`(?i)not generated`), "codegen_missing", "run code generation"},
	{regexp.MustCompile(`node_modules.*not found`), "missing_deps", "npm install"},
}

// DangerousCommands is the blacklist of destructive command substrings.
// Trailing spaces in "drop " and "format " prevent false positives with words like "dropdown" and "information".
var DangerousCommands = []string{
	"rm -rf",
	"drop ",
	"--force",
	"reset --hard",
	"format ",
	"del /f",
	"sudo rm",
}

// IsDangerousCommand reports whether cmd contains any blacklisted destructive command.
// Case-insensitive match. Returns false for empty string.
func IsDangerousCommand(cmd string) bool {
	lower := strings.ToLower(cmd)
	for _, pattern := range DangerousCommands {
		if strings.Contains(lower, pattern) {
			return true
		}
	}
	return false
}

// BuildJSONLPath constructs the path to a Claude session JSONL file.
// Format: homeDir/.claude/projects/<sanitized-root>/<sessionID>.jsonl
// where sanitized-root replaces /, \, : with - in projectRoot.
func BuildJSONLPath(projectRoot, sessionID string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("runner: build jsonl path: %w", err)
	}

	// Sanitize project root: replace path separators and drive letter colon.
	sanitized := strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(projectRoot)
	// Trim leading dashes from sanitized path.
	sanitized = strings.TrimLeft(sanitized, "-")

	return filepath.Join(home, ".claude", "projects", sanitized, sessionID+".jsonl"), nil
}

// jsonlLine is the top-level structure of a Claude session JSONL line.
type jsonlLine struct {
	Message struct {
		Content []json.RawMessage `json:"content"`
	} `json:"message"`
}

// contentBlock represents a content entry in a JSONL message.
type contentBlock struct {
	Type    string `json:"type"`
	IsError bool   `json:"is_error"`
	Content string `json:"content"`
}

// DetectEnvIssues parses a JSONL file and matches tool_result errors against DefaultEnvPatterns.
// Returns detected issues deduplicated by category. Malformed lines are silently skipped.
// Returns empty slice and nil error when no env errors are found.
// Returns nil slice and wrapped error when the file cannot be opened.
func DetectEnvIssues(jsonlPath string) ([]EnvIssue, error) {
	f, err := os.Open(jsonlPath)
	if err != nil {
		return nil, fmt.Errorf("runner: detect env: %w", err)
	}
	defer f.Close()

	// Collect error texts from tool_result blocks with is_error=true.
	var errorTexts []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Bytes()
		var jl jsonlLine
		if json.Unmarshal(line, &jl) != nil {
			continue // skip malformed lines
		}
		for _, raw := range jl.Message.Content {
			var block contentBlock
			if json.Unmarshal(raw, &block) != nil {
				continue
			}
			if block.Type == "tool_result" && block.IsError && block.Content != "" {
				errorTexts = append(errorTexts, block.Content)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("runner: detect env: read: %w", err)
	}

	// Match error texts against patterns, dedup by category.
	seen := make(map[string]*EnvIssue)
	for _, text := range errorTexts {
		for _, pat := range DefaultEnvPatterns {
			if pat.Pattern.MatchString(text) {
				if issue, ok := seen[pat.Category]; ok {
					issue.Count++
				} else {
					seen[pat.Category] = &EnvIssue{
						Category: pat.Category,
						Detail:   text,
						FixCmd:   pat.FixTemplate,
						Count:    1,
						RawError: text,
					}
				}
				break // first matching pattern wins per error text
			}
		}
	}

	// Convert map to slice.
	result := make([]EnvIssue, 0, len(seen))
	for _, issue := range seen {
		result = append(result, *issue)
	}
	return result, nil
}
