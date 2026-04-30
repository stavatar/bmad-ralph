package runner

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bmad-ralph/bmad-ralph/session"
)

func TestCreateCompactCounter_HappyPath(t *testing.T) {
	path, cleanup := CreateCompactCounter()
	defer cleanup()

	if path == "" {
		t.Fatal("CreateCompactCounter: path is empty, want non-empty")
	}
	if !strings.Contains(filepath.Base(path), "ralph-compact-") {
		t.Errorf("path base = %q, want containing %q", filepath.Base(path), "ralph-compact-")
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("file should exist at %q: %v", path, err)
	}

	// Cleanup removes the file.
	cleanup()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("file should be removed after cleanup, got err: %v", err)
	}
}

func TestCreateCompactCounter_CleanupIdempotent(t *testing.T) {
	path, cleanup := CreateCompactCounter()
	cleanup()
	// Second call should not panic.
	cleanup()

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("file should be removed, got err: %v", err)
	}
}

func TestCreateCompactCounter_Error(t *testing.T) {
	// Point TMPDIR at a file (not directory) to make os.CreateTemp fail.
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	t.Setenv("TMPDIR", blocker)
	t.Setenv("TMP", blocker)
	t.Setenv("TEMP", blocker)

	path, cleanup := CreateCompactCounter()
	if path != "" {
		t.Errorf("path = %q, want empty on error", path)
	}
	// Cleanup should be no-op, not panic.
	cleanup()
}

func TestCountCompactions_Cases(t *testing.T) {
	tests := []struct {
		name      string
		content   string // file content; ignored when missing or emptyPath
		missing   bool
		emptyPath bool
		want      int
	}{
		{
			name:    "empty file",
			content: "",
			want:    0,
		},
		{
			name:    "1 compaction",
			content: "1\n",
			want:    1,
		},
		{
			name:    "3 compactions",
			content: "1\n1\n1\n",
			want:    3,
		},
		{
			name:    "missing file",
			missing: true,
			want:    0,
		},
		{
			name:      "empty path",
			emptyPath: true,
			want:      0,
		},
		{
			name:    "corrupt with blank lines",
			content: "1\n\n1\n\n",
			want:    2,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var path string
			if tc.emptyPath {
				path = ""
			} else if tc.missing {
				path = filepath.Join(t.TempDir(), "nonexistent")
			} else {
				dir := t.TempDir()
				path = filepath.Join(dir, "compact-counter")
				if err := os.WriteFile(path, []byte(tc.content), 0644); err != nil {
					t.Fatalf("WriteFile: %v", err)
				}
			}

			got := CountCompactions(path)
			if got != tc.want {
				t.Errorf("CountCompactions = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestEstimateMaxContextFill_Formula(t *testing.T) {
	tests := []struct {
		name                  string
		metrics               *session.SessionMetrics
		fallbackContextWindow int
		want                  float64
		tolerance             float64
	}{
		{
			name: "happy path real session",
			metrics: &session.SessionMetrics{
				CacheReadTokens:     1456521,
				CacheCreationTokens: 57388,
				InputTokens:         2700,
				NumTurns:            25,
			},
			fallbackContextWindow: 200000,
			want:                  60.66,
			tolerance:             0.1,
		},
		{
			name: "uses metrics.ContextWindow over fallback",
			metrics: &session.SessionMetrics{
				CacheReadTokens:     1456521,
				CacheCreationTokens: 57388,
				InputTokens:         2700,
				NumTurns:            25,
				ContextWindow:       200000,
			},
			fallbackContextWindow: 100000,
			want:                  60.66,
			tolerance:             0.1,
		},
		{
			name: "fallback when ContextWindow is 0",
			metrics: &session.SessionMetrics{
				CacheReadTokens:     1456521,
				CacheCreationTokens: 57388,
				InputTokens:         2700,
				NumTurns:            25,
				ContextWindow:       0,
			},
			fallbackContextWindow: 200000,
			want:                  60.66,
			tolerance:             0.1,
		},
		{
			name: "guard max numTurns 2",
			metrics: &session.SessionMetrics{
				CacheReadTokens:     20000,
				CacheCreationTokens: 5000,
				InputTokens:         500,
				NumTurns:            1,
			},
			fallbackContextWindow: 200000,
			want:                  12.75,
			tolerance:             0.1,
		},
		{
			name: "zero turns",
			metrics: &session.SessionMetrics{
				CacheReadTokens: 1000,
				NumTurns:        0,
			},
			fallbackContextWindow: 200000,
			want:                  0.0,
			tolerance:             0.001,
		},
		{
			name:                  "nil metrics",
			metrics:               nil,
			fallbackContextWindow: 200000,
			want:                  0.0,
			tolerance:             0.001,
		},
		{
			name: "zero context window both",
			metrics: &session.SessionMetrics{
				CacheReadTokens: 1000,
				NumTurns:        5,
				ContextWindow:   0,
			},
			fallbackContextWindow: 0,
			want:                  0.0,
			tolerance:             0.001,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := EstimateMaxContextFill(tc.metrics, tc.fallbackContextWindow, "")
			if math.Abs(got-tc.want) > tc.tolerance {
				t.Errorf("EstimateMaxContextFill = %f, want %f (±%f)", got, tc.want, tc.tolerance)
			}
		})
	}
}

func TestDefaultContextWindow_Value(t *testing.T) {
	if DefaultContextWindow != 1000000 {
		t.Errorf("DefaultContextWindow = %d, want 1000000", DefaultContextWindow)
	}
}

func TestEnsureCompactHook_Script(t *testing.T) {
	tests := []struct {
		name            string
		existingContent string // empty = no file
		wantContent     string
		wantModified    bool // true = file should be written/overwritten
	}{
		{
			name:         "fresh creates script",
			wantContent:  compactHookScript,
			wantModified: true,
		},
		{
			name:            "same content skips write",
			existingContent: compactHookScript,
			wantContent:     compactHookScript,
			wantModified:    false,
		},
		{
			name:            "outdated content overwrites",
			existingContent: "#!/bin/bash\nold stuff\n",
			wantContent:     compactHookScript,
			wantModified:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			scriptPath := filepath.Join(root, ".ralph", "hooks", "count-compact.sh")

			if tc.existingContent != "" {
				if err := os.MkdirAll(filepath.Dir(scriptPath), 0755); err != nil {
					t.Fatalf("MkdirAll: %v", err)
				}
				if err := os.WriteFile(scriptPath, []byte(tc.existingContent), 0644); err != nil {
					t.Fatalf("WriteFile: %v", err)
				}
			}

			// Capture mtime before call for modification check.
			var mtimeBefore time.Time
			if tc.existingContent != "" {
				info, err := os.Stat(scriptPath)
				if err != nil {
					t.Fatalf("Stat before: %v", err)
				}
				mtimeBefore = info.ModTime()
				// Sleep to ensure mtime difference is detectable.
				time.Sleep(50 * time.Millisecond)
			}

			if err := EnsureCompactHook(root); err != nil {
				t.Fatalf("EnsureCompactHook() error = %v", err)
			}

			got, err := os.ReadFile(scriptPath)
			if err != nil {
				t.Fatalf("ReadFile script: %v", err)
			}
			if string(got) != tc.wantContent {
				t.Errorf("script content = %q, want %q", string(got), tc.wantContent)
			}

			info, err := os.Stat(scriptPath)
			if err != nil {
				t.Fatalf("Stat script: %v", err)
			}

			// Verify modification expectation (AC2: same content skips write).
			if tc.existingContent != "" {
				modified := info.ModTime().After(mtimeBefore)
				if modified != tc.wantModified {
					t.Errorf("file modified = %v, want %v", modified, tc.wantModified)
				}
			}

			// WSL/NTFS doesn't support Unix permission bits (always 0666).
			// Skip permission check on NTFS; CI on Linux will catch regressions.
			if info.Mode().Perm() != 0666 && info.Mode()&0100 == 0 {
				t.Errorf("script mode = %o, want executable", info.Mode())
			}
		})
	}
}

func TestEnsureCompactHook_SettingsMerge(t *testing.T) {
	tests := []struct {
		name             string
		existingSettings string // empty = no file; "CORRUPT" = invalid JSON
		wantErr          string // empty = no error
		wantHookCount    int    // expected number of PreCompact entries
		checkPreserved   string // JSON key that must be preserved
	}{
		{
			name:          "fresh creates settings",
			wantHookCount: 1,
		},
		{
			name:             "existing without hooks",
			existingSettings: `{"permissions":{"allow":["Read"]}}`,
			wantHookCount:    1,
			checkPreserved:   "permissions",
		},
		{
			name:             "hooks key exists without PreCompact",
			existingSettings: `{"hooks":{}}`,
			wantHookCount:    1,
		},
		{
			name:             "PreCompact empty array",
			existingSettings: `{"hooks":{"PreCompact":[]}}`,
			wantHookCount:    1,
		},
		{
			name:             "PreCompact with other hook",
			existingSettings: `{"hooks":{"PreCompact":[{"matcher":"auto","hooks":[{"type":"command","command":"other.sh"}]}]}}`,
			wantHookCount:    2,
		},
		{
			name:             "idempotent already registered",
			existingSettings: `{"hooks":{"PreCompact":[{"matcher":"auto","hooks":[{"type":"command","command":".ralph/hooks/count-compact.sh"}]}]}}`,
			wantHookCount:    1,
		},
		{
			name:             "corrupt JSON returns error",
			existingSettings: `{invalid json`,
			wantErr:          "parse settings.json",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			claudeDir := filepath.Join(root, ".claude")
			settingsPath := filepath.Join(claudeDir, "settings.json")

			if tc.existingSettings != "" {
				if err := os.MkdirAll(claudeDir, 0755); err != nil {
					t.Fatalf("MkdirAll: %v", err)
				}
				if err := os.WriteFile(settingsPath, []byte(tc.existingSettings), 0644); err != nil {
					t.Fatalf("WriteFile: %v", err)
				}
			}

			err := EnsureCompactHook(root)

			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("EnsureCompactHook() = nil, want error containing %q", tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("error = %q, want containing %q", err.Error(), tc.wantErr)
				}
				// AC12: settings.json must not be modified on error.
				got, readErr := os.ReadFile(settingsPath)
				if readErr != nil {
					t.Fatalf("ReadFile settings after error: %v", readErr)
				}
				if string(got) != tc.existingSettings {
					t.Errorf("settings modified on error: got %q, want %q", string(got), tc.existingSettings)
				}
				return
			}
			if err != nil {
				t.Fatalf("EnsureCompactHook() error = %v", err)
			}

			// Parse result settings.json.
			data, err := os.ReadFile(settingsPath)
			if err != nil {
				t.Fatalf("ReadFile settings: %v", err)
			}
			var settings map[string]any
			if err := json.Unmarshal(data, &settings); err != nil {
				t.Fatalf("Unmarshal settings: %v", err)
			}

			hooks, ok := settings["hooks"].(map[string]any)
			if !ok {
				t.Fatal("settings missing hooks key")
			}
			preCompact, ok := hooks["PreCompact"].([]any)
			if !ok {
				t.Fatal("settings missing PreCompact key")
			}
			if len(preCompact) != tc.wantHookCount {
				t.Errorf("PreCompact entries = %d, want %d", len(preCompact), tc.wantHookCount)
			}

			if tc.checkPreserved != "" {
				if _, ok := settings[tc.checkPreserved]; !ok {
					t.Errorf("settings missing preserved key %q", tc.checkPreserved)
				}
			}
		})
	}
}

func TestEnsureCompactHook_Backup(t *testing.T) {
	t.Run("creates backup before first modification", func(t *testing.T) {
		root := t.TempDir()
		claudeDir := filepath.Join(root, ".claude")
		settingsPath := filepath.Join(claudeDir, "settings.json")
		bakPath := settingsPath + ".bak"

		original := `{"existing":"data"}`
		if err := os.MkdirAll(claudeDir, 0755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(settingsPath, []byte(original), 0644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		if err := EnsureCompactHook(root); err != nil {
			t.Fatalf("EnsureCompactHook() error = %v", err)
		}

		bak, err := os.ReadFile(bakPath)
		if err != nil {
			t.Fatalf("ReadFile .bak: %v", err)
		}
		if string(bak) != original {
			t.Errorf("backup content = %q, want %q", string(bak), original)
		}
	})

	t.Run("preserves existing backup", func(t *testing.T) {
		root := t.TempDir()
		claudeDir := filepath.Join(root, ".claude")
		settingsPath := filepath.Join(claudeDir, "settings.json")
		bakPath := settingsPath + ".bak"

		if err := os.MkdirAll(claudeDir, 0755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}

		originalBak := `{"original":"backup"}`
		if err := os.WriteFile(bakPath, []byte(originalBak), 0644); err != nil {
			t.Fatalf("WriteFile .bak: %v", err)
		}
		if err := os.WriteFile(settingsPath, []byte(`{"new":"settings"}`), 0644); err != nil {
			t.Fatalf("WriteFile settings: %v", err)
		}

		if err := EnsureCompactHook(root); err != nil {
			t.Fatalf("EnsureCompactHook() error = %v", err)
		}

		bak, err := os.ReadFile(bakPath)
		if err != nil {
			t.Fatalf("ReadFile .bak: %v", err)
		}
		if string(bak) != originalBak {
			t.Errorf("backup content = %q, want original %q", string(bak), originalBak)
		}
	})

	t.Run("no backup for fresh settings", func(t *testing.T) {
		root := t.TempDir()
		bakPath := filepath.Join(root, ".claude", "settings.json.bak")

		if err := EnsureCompactHook(root); err != nil {
			t.Fatalf("EnsureCompactHook() error = %v", err)
		}

		if _, err := os.Stat(bakPath); !os.IsNotExist(err) {
			t.Errorf("backup should not exist for fresh settings, got err: %v", err)
		}
	})
}

func TestLogContextWarnings_Cases(t *testing.T) {
	tests := []struct {
		name           string
		fillPct        float64
		compactions    int
		maxTurns       int
		warnPct        int
		criticalPct    int
		wantWarn       []string // substrings expected in log at WARN level
		wantError      []string // substrings expected in log at ERROR level
		wantSilent     bool     // true = no log output expected
		wantErrorCount int      // minimum count of ERROR lines expected
	}{
		{
			name:        "silent below warn",
			fillPct:     40.0,
			compactions: 0,
			maxTurns:    15,
			warnPct:     55,
			criticalPct: 65,
			wantSilent:  true,
		},
		{
			name:        "warn above warn below critical",
			fillPct:     58.0,
			compactions: 0,
			maxTurns:    15,
			warnPct:     55,
			criticalPct: 65,
			wantWarn:    []string{"context fill 58.0%", "consider reducing max_turns", "current: 15"},
		},
		{
			name:        "error above critical",
			fillPct:     70.0,
			compactions: 0,
			maxTurns:    15,
			warnPct:     55,
			criticalPct: 65,
			wantError:   []string{"context fill 70.0%", "exceeds critical threshold", "current: 15"},
		},
		{
			name:        "error on compaction",
			fillPct:     30.0,
			compactions: 2,
			maxTurns:    15,
			warnPct:     55,
			criticalPct: 65,
			wantError:   []string{"2 compaction(s) detected", "context was compressed", "current: 15"},
		},
		{
			name:           "both fill and compaction",
			fillPct:        70.0,
			compactions:    1,
			maxTurns:       15,
			warnPct:        55,
			criticalPct:    65,
			wantError:      []string{"context fill 70.0%", "1 compaction(s) detected"},
			wantErrorCount: 2,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			log, err := OpenRunLogger(dir, "logs", "")
			if err != nil {
				t.Fatalf("OpenRunLogger: %v", err)
			}
			defer log.Close() //nolint:errcheck

			LogContextWarnings(log, tc.fillPct, tc.compactions, tc.maxTurns, tc.warnPct, tc.criticalPct)

			// Read log file.
			date := time.Now().Format("2006-01-02")
			logPath := filepath.Join(dir, "logs", "ralph-"+date+".log")
			data, readErr := os.ReadFile(logPath)
			if readErr != nil {
				t.Fatalf("ReadFile: %v", readErr)
			}
			content := string(data)

			if tc.wantSilent {
				if len(strings.TrimSpace(content)) > 0 {
					t.Errorf("expected silent, got: %q", content)
				}
				return
			}

			for _, want := range tc.wantWarn {
				if !strings.Contains(content, want) {
					t.Errorf("log missing warn substring %q\ngot: %s", want, content)
				}
			}
			if len(tc.wantWarn) > 0 {
				if !strings.Contains(content, "WARN") {
					t.Errorf("log missing WARN level\ngot: %s", content)
				}
			}
			for _, want := range tc.wantError {
				if !strings.Contains(content, want) {
					t.Errorf("log missing error substring %q\ngot: %s", want, content)
				}
			}
			if len(tc.wantError) > 0 {
				if !strings.Contains(content, "ERROR") {
					t.Errorf("log missing ERROR level\ngot: %s", content)
				}
			}
			// AC5: "both" case must produce 2 ERROR lines (fill + compaction).
			if tc.wantErrorCount > 0 {
				if count := strings.Count(content, "ERROR"); count < tc.wantErrorCount {
					t.Errorf("expected >= %d ERROR messages, got %d\n%s", tc.wantErrorCount, count, content)
				}
			}
		})
	}
}

func TestLogContextWarnings_NilLogger(t *testing.T) {
	// Should not panic with nil logger.
	LogContextWarnings(nil, 70.0, 2, 15, 55, 65)
}

// --- logContextFill tests ---

func TestLogContextFill_SourceModel(t *testing.T) {
	dir := t.TempDir()
	log, err := OpenRunLogger(dir, "logs", "")
	if err != nil {
		t.Fatalf("OpenRunLogger: %v", err)
	}
	defer log.Close() //nolint:errcheck

	metrics := &session.SessionMetrics{ContextWindow: 1000000, NumTurns: 5,
		CacheReadTokens: 50000, CacheCreationTokens: 10000, InputTokens: 1000}
	fillPct := EstimateMaxContextFill(metrics, DefaultContextWindow, "")
	logContextFill(log, metrics, fillPct, "execute", "")

	logPath := filepath.Join(dir, "logs", "ralph-"+time.Now().Format("2006-01-02")+".log")
	data, readErr := os.ReadFile(logPath)
	if readErr != nil {
		t.Fatalf("ReadFile: %v", readErr)
	}
	content := string(data)
	if !strings.Contains(content, "context fill") {
		t.Errorf("missing 'context fill' in log: %s", content)
	}
	if !strings.Contains(content, "1000000") {
		t.Errorf("missing context_window=1000000 in log: %s", content)
	}
	if !strings.Contains(content, "source=model") {
		t.Errorf("missing source=model in log: %s", content)
	}
	if !strings.Contains(content, "session=execute") {
		t.Errorf("missing session=execute in log: %s", content)
	}
}

func TestLogContextFill_SourceDefault(t *testing.T) {
	dir := t.TempDir()
	log, err := OpenRunLogger(dir, "logs", "")
	if err != nil {
		t.Fatalf("OpenRunLogger: %v", err)
	}
	defer log.Close() //nolint:errcheck

	// ContextWindow == 0 → fallback to DefaultContextWindow
	metrics := &session.SessionMetrics{ContextWindow: 0, NumTurns: 3,
		CacheReadTokens: 20000, InputTokens: 500}
	logContextFill(log, metrics, 42.5, "review", "")

	logPath := filepath.Join(dir, "logs", "ralph-"+time.Now().Format("2006-01-02")+".log")
	data, readErr := os.ReadFile(logPath)
	if readErr != nil {
		t.Fatalf("ReadFile: %v", readErr)
	}
	content := string(data)
	if !strings.Contains(content, "1000000") {
		t.Errorf("missing context_window=1000000 (default) in log: %s", content)
	}
	if !strings.Contains(content, "source=default") {
		t.Errorf("missing source=default in log: %s", content)
	}
	if !strings.Contains(content, "session=review") {
		t.Errorf("missing session=review in log: %s", content)
	}
}

func TestLogContextFill_NilMetrics_SkipsLog(t *testing.T) {
	dir := t.TempDir()
	log, err := OpenRunLogger(dir, "logs", "")
	if err != nil {
		t.Fatalf("OpenRunLogger: %v", err)
	}
	defer log.Close() //nolint:errcheck

	// Story 32-10 (L-2): nil metrics should skip log entirely.
	logContextFill(log, nil, 0.0, "execute", "")

	logPath := filepath.Join(dir, "logs", "ralph-"+time.Now().Format("2006-01-02")+".log")
	data, readErr := os.ReadFile(logPath)
	if readErr != nil {
		t.Fatalf("ReadFile: %v", readErr)
	}
	content := string(data)
	// Log should be empty (no "context fill" entry) — nil metrics skip.
	if strings.Contains(content, "context fill") {
		t.Errorf("nil metrics should skip log, got: %s", content)
	}
}

func TestLogContextFill_NilLogger(t *testing.T) {
	// Should not panic.
	logContextFill(nil, &session.SessionMetrics{ContextWindow: 1000000}, 50.0, "execute", "")
}

// --- Story 32-1: NormalizeContextWindow / KnownModelContextWindows tests ---

// TestNormalizeContextWindow_OpusOneMillion (AC-6): exact lookup-table match
// for "claude-opus-4-7[1m]" overrides under-reported CLI value.
func TestNormalizeContextWindow_OpusOneMillion(t *testing.T) {
	cw, src := NormalizeContextWindow("claude-opus-4-7[1m]", 200000)
	if cw != 1_000_000 {
		t.Errorf("contextWindow = %d, want 1000000", cw)
	}
	if src != "model_corrected" {
		t.Errorf("source = %q, want %q", src, "model_corrected")
	}
}

// TestNormalizeContextWindow_UnknownModel (AC-7): passthrough for an unknown
// model with a positive CLI-reported window.
func TestNormalizeContextWindow_UnknownModel(t *testing.T) {
	cw, src := NormalizeContextWindow("claude-future-model", 200000)
	if cw != 200000 {
		t.Errorf("contextWindow = %d, want 200000", cw)
	}
	if src != "model" {
		t.Errorf("source = %q, want %q", src, "model")
	}
}

// TestNormalizeContextWindow_UnknownModel_NoReportedCW (AC-7b): default fallback
// when modelID is unknown and CLI reports zero.
func TestNormalizeContextWindow_UnknownModel_NoReportedCW(t *testing.T) {
	cw, src := NormalizeContextWindow("claude-future-model", 0)
	if cw != DefaultContextWindow {
		t.Errorf("contextWindow = %d, want %d", cw, DefaultContextWindow)
	}
	if src != "default" {
		t.Errorf("source = %q, want %q", src, "default")
	}
}

// TestNormalizeContextWindow_CliReportsCorrect_NoOp (AC-7c): when CLI reports
// the expected (or higher) value, lookup-table is a no-op — passthrough returns
// "model" source so observability shows override is no longer needed.
func TestNormalizeContextWindow_CliReportsCorrect_NoOp(t *testing.T) {
	cw, src := NormalizeContextWindow("claude-opus-4-7[1m]", 1_000_000)
	if cw != 1_000_000 {
		t.Errorf("contextWindow = %d, want 1000000", cw)
	}
	if src != "model" {
		t.Errorf("source = %q, want %q (no-op passthrough)", src, "model")
	}
}

// TestNormalizeContextWindow_RegexFallback_FutureOpus5 (AC-2b): an unknown
// future model with [1m] suffix is caught by the regex fallback.
func TestNormalizeContextWindow_RegexFallback_FutureOpus5(t *testing.T) {
	cw, src := NormalizeContextWindow("claude-opus-5-0[1m]", 200000)
	if cw != 1_000_000 {
		t.Errorf("contextWindow = %d, want 1000000", cw)
	}
	if src != "model_corrected_regex" {
		t.Errorf("source = %q, want %q", src, "model_corrected_regex")
	}
}

// TestNormalizeContextWindow_RegexFallback_Future200k (AC-2c): unknown future
// model with [200k] suffix is caught by the symmetric regex.
func TestNormalizeContextWindow_RegexFallback_Future200k(t *testing.T) {
	cw, src := NormalizeContextWindow("claude-future-model[200k]", 0)
	if cw != 200_000 {
		t.Errorf("contextWindow = %d, want 200000", cw)
	}
	if src != "model_corrected_regex" {
		t.Errorf("source = %q, want %q", src, "model_corrected_regex")
	}
}

// TestKnownModelContextWindows_Coverage (AC-8): every model ID referenced by
// config/defaults.yaml (model_execute, model_review, model_review_light,
// diagnostic_model, rewrite_model, regen_model, diagnostic_model_escalation)
// must be present in KnownModelContextWindows so override behavior is
// well-defined when CLI reports stale values.
func TestKnownModelContextWindows_Coverage(t *testing.T) {
	required := []string{
		"claude-opus-4-6",           // model_execute default
		"claude-sonnet-4-6",         // model_review default + diagnostic_model_escalation[0]
		"claude-haiku-4-5-20251001", // model_review_light default
		"claude-haiku-4-5",          // diagnostic_model + rewrite_model defaults
		"claude-opus-4-7",           // diagnostic_model_escalation[1] default
	}
	for _, m := range required {
		t.Run(m, func(t *testing.T) {
			cw, ok := KnownModelContextWindows[m]
			if !ok {
				t.Fatalf("KnownModelContextWindows[%q]: missing — every defaults.yaml model must be covered", m)
			}
			if cw <= 0 {
				t.Errorf("KnownModelContextWindows[%q] = %d, want > 0", m, cw)
			}
		})
	}
}

// TestEstimateMaxContextFill_OpusOneMillion_NotBlocking (AC-9): production
// regression for Bug C-1 / Story 30-3 R-1 guard. Fixture mirrors the typical
// [1m]-execute-session token volumes seen in 2026-04-27 smoke-test:
// totalCumulative = 150_000, NumTurns = 5 → estimatedMax = 60_000.
// With NormalizeContextWindow override 200_000 → 1_000_000:
//
//	fillPct = 60_000 / 1_000_000 * 100 = 6.0%   ← below HighFillPctThreshold
//
// Without override, fillPct would be 30.0% (still below 95% default but
// above any sub-30% threshold operators might set, and on real production
// session volumes the false-positive is even worse).
func TestEstimateMaxContextFill_OpusOneMillion_NotBlocking(t *testing.T) {
	metrics := &session.SessionMetrics{
		ContextWindow:       200_000,
		CacheReadTokens:     50_000,
		CacheCreationTokens: 50_000,
		InputTokens:         50_000,
		NumTurns:            5,
	}
	got := EstimateMaxContextFill(metrics, DefaultContextWindow, "claude-opus-4-7[1m]")
	want := 6.0
	if math.Abs(got-want) > 0.001 {
		t.Errorf("fillPct = %.3f, want %.3f (override missing — Bug C-1 regression)", got, want)
	}
	// Sanity: must not trip the typical R-1 guard threshold (95%) — and even
	// at conservative threshold (e.g., 30%) override keeps clean review safe.
	if got > 30.0 {
		t.Errorf("fillPct = %.1f%% — R-1 guard would block clean verdict", got)
	}
}

// TestEstimateMaxContextFill_BaseModel_BehaviorPreserved (AC-9b): the same
// fixture with the BASE model id (no [1m]) computes against the genuine
// 200K window — fillPct = 30.0%. Guards the "lookup must NOT override
// base-model passthrough" invariant.
func TestEstimateMaxContextFill_BaseModel_BehaviorPreserved(t *testing.T) {
	metrics := &session.SessionMetrics{
		ContextWindow:       200_000,
		CacheReadTokens:     50_000,
		CacheCreationTokens: 50_000,
		InputTokens:         50_000,
		NumTurns:            5,
	}
	got := EstimateMaxContextFill(metrics, DefaultContextWindow, "claude-opus-4-7")
	want := 30.0
	if math.Abs(got-want) > 0.001 {
		t.Errorf("fillPct = %.3f, want %.3f (base model behavior changed)", got, want)
	}
}

// TestDocSync_ContextWindowDefault (Story 32-10 AC-4): verifies that
// docs/architecture/context-window-observability.md contains the correct
// DefaultContextWindow value, preventing doc drift (Bug L-1).
func TestDocSync_ContextWindowDefault(t *testing.T) {
	docPath := filepath.Join("..", "docs", "architecture", "context-window-observability.md")
	content, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatalf("ReadFile(%q): %v", docPath, err)
	}
	if !strings.Contains(string(content), "DefaultContextWindow = 1000000") {
		t.Errorf("doc missing DefaultContextWindow = 1000000 (Bug L-1: doc drift)")
	}
}
