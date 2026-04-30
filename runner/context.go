package runner

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bmad-ralph/bmad-ralph/session"
)

// compactHookScript is the shell script content for the PreCompact hook.
const compactHookScript = "#!/bin/bash\n[ -n \"$RALPH_COMPACT_COUNTER\" ] && echo 1 >> \"$RALPH_COMPACT_COUNTER\"\n"

// compactHookCommand is the command path stored in settings.json for the hook.
const compactHookCommand = ".ralph/hooks/count-compact.sh"

// DefaultContextWindow is the fallback context window size (tokens) when
// the actual value is not available from Claude Code's modelUsage.
// Set to 1M to match claude-opus-4-6[1m] / claude-sonnet-4-6[1m] context window.
const DefaultContextWindow = 1000000

// KnownModelContextWindows maps model IDs to their effective context window
// in tokens. Keys cover:
//   - base form (e.g., "claude-opus-4-7") — used when no [1m] / [200k] suffix
//   - extended form ("claude-opus-4-7[1m]") — used by --model CLI flag override
//
// Rationale: Claude Code CLI returns modelUsage[*].contextWindow=200000 even
// for [1m]-suffixed models (apparently the base-model value), forcing runner
// to compute fill against the wrong window and tripping Story 30-3 R-1 guard
// (HighFillPctThreshold) — observed 39 false-positive blocks in production
// smoke-test 2026-04-27. Story 32-1 corrects via NormalizeContextWindow.
//
// Add new models here when they ship; regex fallbacks in NormalizeContextWindow
// catch [1m]/[200k] variants of unknown models.
var KnownModelContextWindows = map[string]int{
	// Extended-context (1M) variants
	"claude-opus-4-7[1m]":   1_000_000,
	"claude-sonnet-4-6[1m]": 1_000_000,

	// Base-context (200K) variants — mirror config/defaults.yaml
	"claude-opus-4-7":           200_000,
	"claude-opus-4-6":           200_000,
	"claude-sonnet-4-6":         200_000,
	"claude-haiku-4-5":          200_000,
	"claude-haiku-4-5-20251001": 200_000, // model_review_light default
}

var (
	// contextWindow1mSuffixRe matches model IDs ending in "[1m]" — generic
	// future-proofing for claude-opus-5-0[1m], claude-haiku-5-0[1m], etc.
	contextWindow1mSuffixRe = regexp.MustCompile(`\[1m\]$`)
	// contextWindow200kSuffixRe matches "[200k]" — symmetric guard.
	contextWindow200kSuffixRe = regexp.MustCompile(`\[200k\]$`)
)

// NormalizeContextWindow returns the effective context window for a given
// model ID and CLI-reported window. Resolution priority:
//  1. EXACT lookup-table match (modelID in KnownModelContextWindows) AND
//     reportedCW > 0 AND reportedCW < KnownModelContextWindows[modelID] →
//     return (KnownModelContextWindows[modelID], "model_corrected").
//     Condition reportedCW < expected ensures CLI eventually returning
//     correct values is a no-op (priority drops through to passthrough).
//  2. REGEX fallback for unknown future models:
//     - modelID matches \[1m\]$ → (1_000_000, "model_corrected_regex")
//     - modelID matches \[200k\]$ → (200_000, "model_corrected_regex")
//  3. PASSTHROUGH:
//     - reportedCW > 0 → (reportedCW, "model")
//     - else → (DefaultContextWindow, "default")
//
// Source string lets observability tooling track override rate
// (model_corrected vs model_corrected_regex distinguishes lookup hit from
// regex fallback).
func NormalizeContextWindow(modelID string, reportedCW int) (int, string) {
	// Priority 1: exact lookup-table match with under-reported CW.
	if expected, ok := KnownModelContextWindows[modelID]; ok {
		if reportedCW > 0 && reportedCW < expected {
			return expected, "model_corrected"
		}
		// reportedCW == expected, or reportedCW > expected (CLI ahead of us),
		// or reportedCW == 0 — fall through to passthrough; regex fallback
		// is intentionally skipped when modelID is exact-known so the
		// no-op contract (AC-7c) holds.
	} else {
		// Priority 2: regex fallback for unknown future models.
		if contextWindow1mSuffixRe.MatchString(modelID) {
			return 1_000_000, "model_corrected_regex"
		}
		if contextWindow200kSuffixRe.MatchString(modelID) {
			return 200_000, "model_corrected_regex"
		}
	}

	// Priority 3: passthrough.
	if reportedCW > 0 {
		return reportedCW, "model"
	}
	return DefaultContextWindow, "default"
}

// CreateCompactCounter creates a temporary file used by Claude Code's
// PreCompact hook to count context compactions. Returns the file path
// and a cleanup function that removes it. On error, returns ("", no-op).
func CreateCompactCounter() (string, func()) {
	f, err := os.CreateTemp("", "ralph-compact-*")
	if err != nil {
		return "", func() {}
	}
	path := f.Name()
	f.Close()
	return path, func() {
		os.Remove(path) //nolint:errcheck // cleanup best-effort, idempotent
	}
}

// CountCompactions reads the compact counter file and returns the number
// of compactions recorded (non-empty lines). Returns 0 on any error or
// empty/missing file (graceful degradation).
func CountCompactions(path string) int {
	if path == "" {
		return 0
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	if len(data) == 0 {
		return 0
	}
	count := 0
	for _, line := range strings.Split(string(data), "\n") {
		if line != "" {
			count++
		}
	}
	return count
}

// EstimateMaxContextFill estimates the peak context window fill percentage
// using cumulative token counts from a session.
//
// Formula:
//
//	total_cumulative = cache_read + cache_creation + input_tokens
//	effective_turns = max(num_turns, 2)
//	estimated_max = 2 × total_cumulative / effective_turns
//	fill_pct = estimated_max / context_window × 100
//
// Returns 0.0 for nil metrics, zero turns, or zero context window.
//
// Story 32-1: calls NormalizeContextWindow(modelID, metrics.ContextWindow) to
// correct CLI-reported values for [1m]/[200k] models. fallbackContextWindow
// is used ONLY when NormalizeContextWindow returns "default" source
// (genuinely unknown model + zero CLI value). Pass DefaultContextWindow at
// all callsites and the actual modelID from cfg.Model* for the session.
func EstimateMaxContextFill(metrics *session.SessionMetrics, fallbackContextWindow int, modelID string) float64 {
	if metrics == nil {
		return 0.0
	}
	if metrics.NumTurns == 0 {
		return 0.0
	}

	reportedCW := metrics.ContextWindow
	contextWindow, source := NormalizeContextWindow(modelID, reportedCW)
	// "default" source means NormalizeContextWindow had nothing better than
	// DefaultContextWindow. Honour the caller-provided fallback as the
	// authoritative override in that case — fallbackContextWindow == 0 then
	// signals "no fallback either", returning 0.0 (legacy behavior preserved).
	if source == "default" {
		contextWindow = fallbackContextWindow
	}
	if contextWindow <= 0 {
		return 0.0
	}

	totalCumulative := float64(metrics.CacheReadTokens + metrics.CacheCreationTokens + metrics.InputTokens)
	effectiveTurns := math.Max(float64(metrics.NumTurns), 2.0)
	estimatedMax := 2.0 * totalCumulative / effectiveTurns

	return estimatedMax / float64(contextWindow) * 100.0
}

// EnsureCompactHook creates the PreCompact hook script and registers it in
// Claude Code's settings.json. The hook appends "1\n" to $RALPH_COMPACT_COUNTER
// on each compaction event.
//
// Script: .ralph/hooks/count-compact.sh (created/updated, chmod 0755)
// Settings: .claude/settings.json (additive merge, backup before first modification)
//
// Returns error on corrupt settings.json or I/O failure. Caller should log
// as warning and continue (compactions=0 fallback).
func EnsureCompactHook(projectRoot string) error {
	if err := ensureHookScript(projectRoot); err != nil {
		return fmt.Errorf("runner: ensure compact hook: script: %w", err)
	}
	if err := ensureHookSettings(projectRoot); err != nil {
		return fmt.Errorf("runner: ensure compact hook: settings: %w", err)
	}
	return nil
}

// LogContextWarnings logs warnings/errors based on context fill percentage and compactions.
// Silent when fillPct <= warnPct and compactions == 0 (AC1).
// Logs WARN when fillPct > warnPct but <= criticalPct (AC2).
// Logs ERROR when fillPct > criticalPct (AC3) or compactions > 0 (AC4).
// Both fill and compaction checks are independent — both may fire (AC5).
// No-op when log is nil.
func LogContextWarnings(log *RunLogger, fillPct float64, compactions int, maxTurns int, warnPct int, criticalPct int) {
	if log == nil {
		return
	}

	// Fill-level check.
	if fillPct > float64(criticalPct) {
		log.Error(fmt.Sprintf("context fill %.1f%% exceeds critical threshold — quality degradation likely, reduce max_turns (current: %d)", fillPct, maxTurns))
	} else if fillPct > float64(warnPct) {
		log.Warn(fmt.Sprintf("context fill %.1f%% — consider reducing max_turns (current: %d) or splitting task into smaller pieces", fillPct, maxTurns))
	}

	// Compaction check (independent of fill level).
	if compactions > 0 {
		log.Error(fmt.Sprintf("%d compaction(s) detected — context was compressed, quality degraded. Reduce max_turns (current: %d)", compactions, maxTurns))
	}
}

// logContextFill logs context window size and estimated fill percentage after each session.
// sessionType identifies the session kind: "execute", "review", or "resume".
//
// Story 32-1: source field now takes 4 values:
//   - "model"                  — CLI-reported value passes through (legacy)
//   - "default"                — DefaultContextWindow fallback (legacy)
//   - "model_corrected"        — exact lookup-table override
//   - "model_corrected_regex"  — regex \[1m\]/\[200k\] suffix override
//
// Story 32-10 (L-2): skip log entirely when metrics is nil, metrics.NumTurns is 0,
// or fillPct is 0.0 — prevents "fill_pct=0.0% source=default" noise in review sessions.
//
// modelID identifies which Cfg.Model* field was used for this session so
// NormalizeContextWindow hits the right key. Pass "" only when modelID is
// genuinely unknown (legacy callsites should pass actual model from Cfg).
//
// No-op when log is nil.
func logContextFill(log *RunLogger, metrics *session.SessionMetrics, fillPct float64, sessionType, modelID string) {
	if log == nil {
		return
	}
	// Story 32-10 (L-2): skip log when metrics is nil, has zero turns, or fill is 0.0%.
	// Prevents noise like "fill_pct=0.0% source=default" in review sessions.
	if metrics == nil || metrics.NumTurns == 0 || fillPct == 0.0 {
		return
	}
	reportedCW := metrics.ContextWindow
	cw, src := NormalizeContextWindow(modelID, reportedCW)
	log.Info("context fill",
		"session", sessionType,
		"fill_pct", fmt.Sprintf("%.1f%%", fillPct),
		"context_window", fmt.Sprintf("%d", cw),
		"source", src,
		"model", modelID,
	)
}

// ensureHookScript creates or updates .ralph/hooks/count-compact.sh.
// Skips write if file exists with correct content (idempotent).
func ensureHookScript(projectRoot string) error {
	dir := filepath.Join(projectRoot, ".ralph", "hooks")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("mkdir: %w", err)
	}
	scriptPath := filepath.Join(dir, "count-compact.sh")

	existing, err := os.ReadFile(scriptPath)
	if err == nil && string(existing) == compactHookScript {
		return nil // already correct
	}

	if err := os.WriteFile(scriptPath, []byte(compactHookScript), 0644); err != nil {
		return fmt.Errorf("write script: %w", err)
	}
	if err := os.Chmod(scriptPath, 0755); err != nil {
		return fmt.Errorf("chmod: %w", err)
	}
	return nil
}

// ensureHookSettings reads .claude/settings.json, adds PreCompact hook entry
// if not already present, and writes back. Creates file if missing.
// Creates .claude/settings.json.bak before first modification.
func ensureHookSettings(projectRoot string) error {
	dir := filepath.Join(projectRoot, ".claude")
	settingsPath := filepath.Join(dir, "settings.json")
	bakPath := settingsPath + ".bak"

	// Read existing or start fresh.
	var data map[string]any
	existing, err := os.ReadFile(settingsPath)
	if err == nil {
		if err := json.Unmarshal(existing, &data); err != nil {
			return fmt.Errorf("parse settings.json: %w", err)
		}
	} else if os.IsNotExist(err) {
		data = map[string]any{}
	} else {
		return fmt.Errorf("read settings.json: %w", err)
	}

	// Navigate: hooks → PreCompact → []any
	hooks, ok := data["hooks"].(map[string]any)
	if !ok {
		hooks = map[string]any{}
		data["hooks"] = hooks
	}
	preCompact, _ := hooks["PreCompact"].([]any)

	// Idempotency: check if hook already registered.
	for _, entry := range preCompact {
		entryMap, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		hooksArr, ok := entryMap["hooks"].([]any)
		if !ok {
			continue
		}
		for _, h := range hooksArr {
			hMap, ok := h.(map[string]any)
			if !ok {
				continue
			}
			cmd, _ := hMap["command"].(string)
			if strings.Contains(cmd, "count-compact.sh") {
				return nil // already registered
			}
		}
	}

	// Append hook entry.
	hookEntry := map[string]any{
		"matcher": "auto",
		"hooks": []any{
			map[string]any{
				"type":    "command",
				"command": compactHookCommand,
			},
		},
	}
	preCompact = append(preCompact, hookEntry)
	hooks["PreCompact"] = preCompact

	// Marshal.
	out, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal settings.json: %w", err)
	}
	out = append(out, '\n')

	// Backup before first modification (only if settings.json existed and .bak doesn't).
	if existing != nil {
		if _, err := os.Stat(bakPath); os.IsNotExist(err) {
			if err := os.WriteFile(bakPath, existing, 0644); err != nil {
				return fmt.Errorf("backup settings.json: %w", err)
			}
		}
	}

	// Create .claude/ dir if needed, write.
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("mkdir .claude: %w", err)
	}
	if err := os.WriteFile(settingsPath, out, 0644); err != nil {
		return fmt.Errorf("write settings.json: %w", err)
	}
	return nil
}
