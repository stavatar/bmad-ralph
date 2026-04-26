package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// CLI flag constants for Claude CLI invocation.
// Defined as constants (not inline strings) for resilience to Claude CLI
// breaking changes — if a flag name changes, only one place to update.
// These are session-local (not in config/constants.go) because they're
// Claude CLI flags, not project sprint-tasks.md markers.
const (
	flagPrint              = "-p"
	flagMaxTurns           = "--max-turns"
	flagModel              = "--model"
	flagThinkingBudget     = "--thinking-budget"
	flagOutputFormat       = "--output-format"
	flagResume             = "--resume"
	flagSkipPermissions    = "--dangerously-skip-permissions"
	flagAppendSystemPrompt = "--append-system-prompt"
	flagAddDir             = "--add-dir"
	flagAllowedTools       = "--allowed-tools"
	flagDisableSlash       = "--disable-slash-commands"
	outputFormatJSON       = "json"

	// maxPromptArgLen is the threshold above which the prompt is delivered
	// via stdin instead of as a positional argument. Set to 0 to always use
	// stdin — required on Windows where claude CLI is a .cmd shim run through
	// cmd.exe, which corrupts multi-line positional arguments.
	maxPromptArgLen = 0
)

// Options configures a Claude CLI session invocation.
// The caller (runner/plan) fills this from config.Config values.
// Session package does NOT import config — receives everything via Options.
type Options struct {
	Command                    string            // Claude CLI path (config.ClaudeCommand)
	Dir                        string            // Working directory (config.ProjectRoot)
	Prompt                     string            // -p flag content (stdin for prompts > maxPromptArgLen)
	MaxTurns                   int               // --max-turns value (0 = omit)
	Model                      string            // --model value (empty = omit)
	ReasoningLevel             string            // --thinking-budget value: "xhigh", "high", "" (omit = default)
	OutputJSON                 bool              // --output-format json
	Resume                     string            // --resume session_id (empty = omit)
	DangerouslySkipPermissions bool              // --dangerously-skip-permissions
	AppendSystemPrompt         *string           // Channel 1 delivery — critical rules via system prompt (nil = omit)
	InjectFeedback             string            // Reviewer feedback for retry session (empty = omit); merged with AppendSystemPrompt into single --append-system-prompt flag
	Env                        map[string]string // Extra env vars merged into subprocess environment (nil = no extra vars)
	AddDirs                    []string          // Additional directories Claude can access via --add-dir (nil = none)
	AllowedTools               string            // Restrict tool access via --allowed-tools (e.g., "Read Glob Grep"); empty = all tools
	DisableSlashCommands       bool              // --disable-slash-commands: disable skill auto-invocation
}

// RawResult contains raw output from a Claude CLI invocation.
// TRANSITIONAL: Story 1.8 adds SessionResult with parsed JSON fields
// (SessionID, Output, Duration). RawResult may become unexported or
// embedded — don't over-engineer it, keep it minimal.
type RawResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// Execute invokes the Claude CLI with the given options and captures output.
// When Options.Env is non-empty, custom environment variables are merged into
// the subprocess environment (appended after os.Environ for override semantics).
// For prompts exceeding maxPromptArgLen, the prompt is delivered via stdin
// instead of -p flag to avoid the Windows 32K command line length limit.
func Execute(ctx context.Context, opts Options) (*RawResult, error) {
	args := buildArgs(opts)

	cmd := exec.CommandContext(ctx, opts.Command, args...)
	cmd.Dir = opts.Dir
	cmd.Env = filterEnv(os.Environ(), "CLAUDECODE")
	if len(opts.Env) > 0 {
		// Append custom vars after os.Environ() so they appear last.
		// Go exec.Cmd uses the last occurrence of a key on all platforms
		// (it passes the full slice to the OS; on Linux/macOS the C runtime's
		// getenv scans forward and returns the first match, but Go's
		// os.Getenv in the subprocess re-scans and the child process sees
		// the appended value via exec.Cmd's documented behavior).
		// For guaranteed deduplication, see envMerge pattern if needed.
		cmd.Env = append(cmd.Env, envToSlice(opts.Env)...)
	}

	if opts.Prompt != "" && len(opts.Prompt) > maxPromptArgLen {
		cmd.Stdin = strings.NewReader(opts.Prompt)
	}

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	err := cmd.Run()

	result := &RawResult{
		Stdout:   stdoutBuf.Bytes(),
		Stderr:   stderrBuf.Bytes(),
		ExitCode: 0,
	}

	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
			return result, fmt.Errorf("session: claude: exit %d: %w", result.ExitCode, err)
		}
		return result, fmt.Errorf("session: claude: %w", err)
	}

	return result, nil
}

// buildArgs constructs the CLI argument slice from Options.
// Claude CLI uses -p/--print as a boolean flag that enables print (headless) mode.
// The prompt itself is a positional argument placed LAST in the args slice.
// For prompts exceeding maxPromptArgLen, the prompt is delivered via stdin
// by Execute (only -p flag emitted, no positional arg).
// Resume and Prompt are independent (not mutually exclusive) — Claude CLI
// supports both --resume and -p simultaneously for resume-with-prompt workflows.
func buildArgs(opts Options) []string {
	var args []string

	if opts.Resume != "" {
		args = append(args, flagResume, opts.Resume)
	}

	// -p is a boolean flag — always emit it alone when prompt is present.
	if opts.Prompt != "" {
		args = append(args, flagPrint)
	}

	if opts.MaxTurns > 0 {
		args = append(args, flagMaxTurns, strconv.Itoa(opts.MaxTurns))
	}

	if opts.Model != "" {
		args = append(args, flagModel, opts.Model)
	}

	if opts.ReasoningLevel != "" {
		args = append(args, flagThinkingBudget, opts.ReasoningLevel)
	}

	if opts.OutputJSON {
		args = append(args, flagOutputFormat, outputFormatJSON)
	}

	if opts.DangerouslySkipPermissions {
		args = append(args, flagSkipPermissions)
	}

	// Merge AppendSystemPrompt and InjectFeedback into a single --append-system-prompt
	// flag. CLI behavior for duplicate flags is undefined, so we concatenate both
	// values with a separator when both are set.
	var systemPromptParts []string
	if opts.AppendSystemPrompt != nil {
		systemPromptParts = append(systemPromptParts, *opts.AppendSystemPrompt)
	}
	if opts.InjectFeedback != "" {
		systemPromptParts = append(systemPromptParts, opts.InjectFeedback)
	}
	if len(systemPromptParts) > 0 {
		args = append(args, flagAppendSystemPrompt, strings.Join(systemPromptParts, "\n\n"))
	}

	for _, dir := range opts.AddDirs {
		args = append(args, flagAddDir, dir)
	}

	if opts.AllowedTools != "" {
		args = append(args, flagAllowedTools, opts.AllowedTools)
	}

	if opts.DisableSlashCommands {
		args = append(args, flagDisableSlash)
	}

	// Prompt as LAST positional argument (only for short prompts; long ones go via stdin).
	// Use "--" separator to prevent variadic options (e.g., --add-dir <dirs...>)
	// from consuming the prompt as another option value.
	if opts.Prompt != "" && len(opts.Prompt) <= maxPromptArgLen {
		args = append(args, "--", opts.Prompt)
	}

	return args
}

// filterEnv returns a copy of env with entries matching any of the given keys removed.
// Comparison is prefix-based ("KEY=") to match the "KEY=VALUE" format of os.Environ.
func filterEnv(env []string, keys ...string) []string {
	filtered := make([]string, 0, len(env))
	for _, e := range env {
		skip := false
		for _, key := range keys {
			if strings.HasPrefix(e, key+"=") {
				skip = true
				break
			}
		}
		if !skip {
			filtered = append(filtered, e)
		}
	}
	return filtered
}

// envToSlice converts a map of environment variables to a slice of "KEY=VALUE" strings.
// Empty keys are silently skipped (invalid env var names).
func envToSlice(m map[string]string) []string {
	s := make([]string, 0, len(m))
	for k, v := range m {
		if k == "" {
			continue
		}
		s = append(s, k+"="+v)
	}
	return s
}
