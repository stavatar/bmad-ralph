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

// MaxJSONLLineSize bounds the per-line buffer of bufio.Scanner used by
// DetectEnvIssues at 16 MB (initial capacity 64 KB).
//
// Story 32-4 (Bug H-1): Claude Code CLI emits JSONL session lines whose
// tool_result blocks may exceed the stdlib default 64 KB buffer (typical
// worst case ~5 MB; ENV_BLOCKED detection on broken Node.js stack traces
// observed at 1-3 MB). Without explicit Buffer expansion the scanner
// returned bufio.ErrTooLong and DetectEnvIssues silently surfaced no env
// issues — masking the very signals it is supposed to catch.
//
// Convention: every NEW callsite in this codebase that reads JSONL / log /
// file content with bufio.Scanner MUST install
//
//	scanner.Buffer(make([]byte, 0, 64*1024), MaxJSONLLineSize)
//
// BEFORE the first scanner.Scan() (stdlib panics if Buffer is called after
// Scan starts). Stdin / CLI prompt callsites in gates/ and cmd/ralph/ are
// exempt — see "Story 32-4 audit:" doc-comments at those sites.
const MaxJSONLLineSize = 16 * 1024 * 1024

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

// DefaultEnvPatterns is the registry of 7 universal environment error patterns.
// Patterns cover CATEGORIES of errors (tool/module/service/auth/disk/port/memory)
// rather than stack-specific phrases. Stack-specific phrases were deliberately
// removed in favor of E-2a prompt convention (Story 29-2):
// the model is the primary defense; these patterns are a safety net for the
// case when the model "forgot" to emit ENV_SETUP: / ENV_BLOCKED: signals.
//
// Pattern matching is first-match-wins (for-break in DetectEnvIssues).
// Patterns are deliberately disjoint: missing_tool requires "command not found"
// suffix, missing_module requires "module/package/crate not found", so e.g.
// "EACCES: permission denied" falls through to auth_or_permission via no-match
// on earlier patterns rather than via specific-before-general ordering.
//
// Story 29-3 / E-2b: replaces 5 Node.js-specific patterns with 7 universal ones.
var DefaultEnvPatterns = []EnvPattern{
	// Universal "tool not found" — covers any "<name>: command not found".
	{regexp.MustCompile(`(?i)([a-z][\w-]*)\s*:\s*command not found`), "missing_tool", "install the missing tool"},

	// Universal "module/package/crate not found" — Python/Node/Go/Rust.
	{regexp.MustCompile(`(?i)(no module named|cannot find module|cannot find package|can't find crate|crate .* not found)`), "missing_module", "install missing dependency"},

	// Network / service down — universal.
	{regexp.MustCompile(`(?i)(ECONNREFUSED|connection refused|cannot connect to|connection to .* refused)`), "service_down", "start required service"},

	// Auth / permission — universal.
	{regexp.MustCompile(`(?i)(401 unauthorized|403 forbidden|access denied|permission denied|EACCES|authentication required|publickey)`), "auth_or_permission", "check credentials/permissions"},

	// Disk space — universal.
	{regexp.MustCompile(`(?i)(ENOSPC|no space left)`), "disk_full", "free disk space"},

	// Port in use — universal.
	{regexp.MustCompile(`(?i)(EADDRINUSE|address already in use|port .* (?:is )?already)`), "port_in_use", "free the port or use different port"},

	// Out of memory — universal.
	{regexp.MustCompile(`(?i)(out of memory|OOM|cannot allocate memory|JavaScript heap out of memory)`), "memory_exhausted", "increase memory limit or close other processes"},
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
	// Story 32-4: expand line buffer up to MaxJSONLLineSize (16 MB) so
	// large tool_result blocks do not trip bufio.ErrTooLong (default 64 KB).
	// MUST be called before scanner.Scan() per stdlib contract.
	scanner.Buffer(make([]byte, 0, 64*1024), MaxJSONLLineSize)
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
