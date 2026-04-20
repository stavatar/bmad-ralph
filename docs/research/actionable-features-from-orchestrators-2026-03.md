# Практические фичи из мультиагентных оркестраторов: Go-скетчи и roadmap

_Дата: 2026-03-10. Источник: [19 оркестраторов](multi-agent-orchestrators-comparison-2026-03.md). Фокус: конкретные фичи с Go-кодом, priority scoring, зависимости._

---

## Таблица приоритетов

| # | Фича | Источник | Priority | Effort | Дни | Зависимости |
|---|-------|----------|----------|--------|-----|-------------|
| 1 | CI Failure Injection | Composio, Multiclaude | **10** | S | 4 | — |
| 2 | Execute Timeout / Watchdog | Overstory (tiered watchdog) | **9** | S | 1 | — |
| 3 | DOING/BLOCKED Task Markers | Code-Conductor, AgentPlane | **8** | S | 2 | — |
| 4 | Model Routing (Ecomode) | OMC, Ruflo | **7** | S | 3 | — |
| 5 | Auto-approve при CI green | Multiclaude, Composio | **7** | S | 3 | #1 |
| 6 | Execution Profiles | OMC (5 режимов) | **5** | S | 2 | #4 |
| 7 | Crash Recovery Checkpoint | Gastown (Beads) | **4** | S | 2 | — |
| 8 | Git Worktree Isolation | Composio, Conductor, Overstory | **4** | L | 20 | #3 |
| 9 | Append-Only Coordination Log | Goosetown (Town Wall) | **3** | S | 2 | #8 |
| 10 | 2-Tier Merge Resolution | Overstory (4-tier queue) | **3** | M | 5 | #8 |

---

## Фича 1: CI Failure Injection

**Источник:** Composio (CI auto-fix loop), Multiclaude (Brownian ratchet)

**Что делает:** После execute запускает CI (тесты, линтер). При падении инжектирует stderr обратно в контекст агента через `--append-system-prompt`, retry execute. Только после исчерпания CI-retry переходит к LLM review. Детерминированный feedback, $0 за итерацию.

**Как ложится на архитектуру:** Вставляется в runner execute loop между `session.Execute()` и `RealReview()`. Новый injectable dependency в `Runner` struct. Config-поля в `config.Config`. Не затрагивает session/, gates/, plan/.

**Go-скетч:**

```go
// runner/ci.go

// CIRunner executes CI checks against the working directory.
// Consumer-side interface (runner owns it, not a separate package).
type CIRunner interface {
    Run(ctx context.Context, dir string) (*CIResult, error)
}

// CIResult holds CI execution outcome.
type CIResult struct {
    Passed   bool
    Stdout   string
    Stderr   string
    ExitCode int
    Duration time.Duration
}

// ExecCIRunner implements CIRunner by shelling out to a configured command.
type ExecCIRunner struct {
    Command string        // e.g. "make test" or "go test ./..."
    Timeout time.Duration // per-run timeout
}

func (e *ExecCIRunner) Run(ctx context.Context, dir string) (*CIResult, error) {
    if e.Command == "" {
        return &CIResult{Passed: true}, nil // CI disabled
    }
    execCtx, cancel := context.WithTimeout(ctx, e.Timeout)
    defer cancel()

    cmd := exec.CommandContext(execCtx, "sh", "-c", e.Command)
    cmd.Dir = dir
    var stdout, stderr bytes.Buffer
    cmd.Stdout = &stdout
    cmd.Stderr = &stderr
    start := time.Now()
    err := cmd.Run()
    elapsed := time.Since(start)

    result := &CIResult{
        Stdout:   stdout.String(),
        Stderr:   stderr.String(),
        Duration: elapsed,
    }
    if err != nil {
        var exitErr *exec.ExitError
        if errors.As(err, &exitErr) {
            result.ExitCode = exitErr.ExitCode()
            return result, nil // CI failed, not a system error
        }
        return nil, fmt.Errorf("runner: ci: %w", err)
    }
    result.Passed = true
    return result, nil
}
```

```go
// config/config.go — новые поля:
CICommand     string `yaml:"ci_command"`       // пустая строка = CI отключен
CIMaxRetries  int    `yaml:"ci_max_retries"`   // default: 2
CITimeout     int    `yaml:"ci_timeout"`       // секунды, default: 300

// runner/runner.go — Runner struct:
CIRunner CIRunner // injectable; nil = CI disabled
```

**Effort:** S (4 дня). 2 новых файла (ci.go + ci_test.go), ~120 LOC production, ~200 LOC tests.

**Priority: 10.** Максимальный ROI: детерминированный feedback за $0 vs $0.50-2 за LLM review. Сокращает LLM review сессии на 30-50%. Zero новых зависимостей (os/exec).

**Зависимости:** нет.

---

## Фича 2: Execute Timeout / Watchdog

**Источник:** Overstory (4-tier watchdog: daemon → AI triage → monitor agent → human escalation)

**Что делает:** `context.WithTimeout` на execute сессию. Защита от зависших Claude-процессов. Из 4 tiers Overstory берём только tier 0 (timeout) — остальные избыточны для single-agent.

**Как ложится на архитектуру:** Одна точка изменения в runner Execute loop. Новое поле в `config.Config`. Не затрагивает другие пакеты.

**Go-скетч:**

```go
// config/config.go
ExecuteTimeout int `yaml:"execute_timeout"` // секунды, 0 = без лимита (default)

// runner/runner.go — внутри execute loop, перед session.Execute():
func (r *Runner) sessionContext(ctx context.Context) (context.Context, context.CancelFunc) {
    if r.Cfg.ExecuteTimeout > 0 {
        return context.WithTimeout(ctx, time.Duration(r.Cfg.ExecuteTimeout)*time.Second)
    }
    return ctx, func() {} // no-op cancel
}

// Использование:
execCtx, cancel := r.sessionContext(ctx)
defer cancel()
raw, execErr := session.Execute(execCtx, opts)
```

**Effort:** S (1 день). ~15 LOC production, ~40 LOC tests.

**Priority: 9.** Минимальный effort, устраняет реальную проблему (зависшие Claude-сессии на NTFS). Нулевой риск при default 0.

**Зависимости:** нет.

---

## Фича 3: DOING/BLOCKED Task Markers

**Источник:** Code-Conductor (GitHub Issues state machine), AgentPlane (task lifecycle states)

**Что делает:** Расширяет sprint-tasks.md за пределы `[ ]`/`[x]`: `[>]` (doing), `[!]` (blocked). Runner записывает `[>]` перед execute, `[x]` после success, `[!]` при stuck detection. Позволяет мониторить прогресс в реальном времени через `cat sprint-tasks.md`. Критично для будущего parallel runner (фича 8).

**Как ложится на архитектуру:** runner/scan.go (парсинг), config/constants.go (regex), runner/runner.go (запись маркеров). Обратная совместимость: новые маркеры опциональны, `[ ]` и `[x]` сохраняют семантику.

**Go-скетч:**

```go
// config/constants.go
var (
    // TaskDoingRegex matches "- [>] description" (task in progress).
    TaskDoingRegex = regexp.MustCompile(`^-\s+\[>\]\s+`)
    // TaskBlockedRegex matches "- [!] description" (task blocked/stuck).
    TaskBlockedRegex = regexp.MustCompile(`^-\s+\[!\]\s+`)
)

// runner/scan.go
const (
    TaskStatusOpen    = "open"
    TaskStatusDone    = "done"
    TaskStatusDoing   = "doing"
    TaskStatusBlocked = "blocked"
)

// Task adds a Status field.
type Task struct {
    Text   string
    Status string // TaskStatusOpen | TaskStatusDone | TaskStatusDoing | TaskStatusBlocked
}

// runner/task_status.go — новый файл
// MarkTaskDoing rewrites the checkbox from [ ] to [>] in the tasks file.
func MarkTaskDoing(tasksFile, taskDesc string) error {
    return replaceCheckbox(tasksFile, taskDesc, "[ ]", "[>]")
}

// MarkTaskBlocked rewrites the checkbox from [>] to [!] in the tasks file.
func MarkTaskBlocked(tasksFile, taskDesc string) error {
    return replaceCheckbox(tasksFile, taskDesc, "[>]", "[!]")
}

func replaceCheckbox(tasksFile, taskDesc, from, to string) error {
    content, err := os.ReadFile(tasksFile)
    if err != nil {
        return fmt.Errorf("runner: mark task: %w", err)
    }
    lines := strings.Split(string(content), "\n")
    found := false
    for i, line := range lines {
        if strings.Contains(line, taskDesc) && strings.Contains(line, from) {
            lines[i] = strings.Replace(line, from, to, 1)
            found = true
            break
        }
    }
    if !found {
        return fmt.Errorf("runner: mark task: %q not found with %s", taskDesc, from)
    }
    return os.WriteFile(tasksFile, []byte(strings.Join(lines, "\n")), 0o644)
}
```

**Effort:** S (2 дня). 1 новый файл + расширение scan.go/constants.go, ~80 LOC production.

**Priority: 8.** Улучшает observability уже сейчас, необходим для parallel runner (фича 8). Обратно совместим.

**Зависимости:** нет.

---

## Фича 4: Model Routing (Ecomode)

**Источник:** OMC (Ecomode: 30-50% экономия, Haiku для простых задач, Opus для сложных), Ruflo (smart model routing)

**Что делает:** Расширяет существующий паттерн `selectReviewModel()` на execute-фазу. Лёгкая модель для простых задач, автоэскалация к standard при двух провалах подряд. bmad-ralph уже имеет ModelReview/ModelReviewLight — расширение симметрично.

**Как ложится на архитектуру:** config/config.go (2 новых поля), runner/runner.go (новая функция `selectExecuteModel`, аналог `selectReviewModel`). Паттерн уже установлен — нет архитектурного риска.

**Go-скетч:**

```go
// config/config.go
ModelExecuteLight     string `yaml:"model_execute_light"`      // пустая = отключено
ExecuteLightMaxLines  int    `yaml:"execute_light_max_lines"`  // порог: task description lines

// runner/runner.go
// selectExecuteModel returns the light model for simple tasks, standard otherwise.
// Mirrors selectReviewModel for consistency. GATE tasks always use standard.
// consecutiveFails tracks light-model failures for auto-escalation.
func selectExecuteModel(cfg *config.Config, taskText string, isGate bool, consecutiveFails int) string {
    if isGate || cfg.ModelExecuteLight == "" || consecutiveFails >= 2 {
        return cfg.ModelExecute
    }
    taskLines := len(strings.Split(strings.TrimSpace(taskText), "\n"))
    if taskLines <= cfg.ExecuteLightMaxLines {
        return cfg.ModelExecuteLight
    }
    return cfg.ModelExecute
}
```

**Effort:** S (3 дня). ~30 LOC production, ~100 LOC tests.

**Priority: 7.** ~20-25% экономия API costs при типичном спринте. Паттерн уже установлен (selectReviewModel), effort минимален.

**Зависимости:** нет.

---

## Фича 5: Auto-approve при CI green

**Источник:** Multiclaude (Brownian ratchet: CI pass → auto-merge), Composio (CI = gate)

**Что делает:** Если CI проходит и diff < порога и не GATE-задача — auto-approve без human gate. Новый уровень G0 (auto) перед G1 (approve). Ускоряет workflow для рутинных задач, сохраняя human gates для ответственных точек.

**Как ложится на архитектуру:** gates/gates.go (новый action), runner/runner.go (условие auto-approve в gate logic). Зависит от фичи 1 (CIRunner).

**Go-скетч:**

```go
// config/config.go
AutoApproveCIGreen    bool `yaml:"auto_approve_ci_green"`      // false по умолчанию
AutoApproveMaxDiff    int  `yaml:"auto_approve_max_diff_lines"` // default: 100

// runner/runner.go — в gate decision logic:
func (r *Runner) shouldAutoApprove(ciResult *CIResult, diffStats *DiffStats, isGate bool) bool {
    if !r.Cfg.AutoApproveCIGreen || isGate || ciResult == nil {
        return false
    }
    if !ciResult.Passed {
        return false
    }
    if diffStats == nil {
        return false
    }
    totalLines := diffStats.Insertions + diffStats.Deletions
    return totalLines <= r.Cfg.AutoApproveMaxDiff
}
```

**Effort:** S (3 дня). ~40 LOC production, ~120 LOC tests.

**Priority: 7.** Устраняет bottleneck на рутинных задачах. Но требует CIRunner (фича 1).

**Зависимости:** #1 (CI Failure Injection).

---

## Фича 6: Execution Profiles

**Источник:** OMC (5 режимов: Autopilot, Ultrapilot, Swarm, Pipeline, Ecomode)

**Что делает:** Предустановленные наборы config defaults: `quick` (light model, no review, auto-approve), `normal` (текущий), `strict` (Opus, mandatory human gate, CI required). Profile = overlay поверх `.ralph.yaml`, не отдельная кодовая ветка. Нет нового runtime поведения — только config presets.

**Как ложится на архитектуру:** config/config.go (новое поле + applyProfile в Load), config/profiles.go (определения профилей). Не затрагивает runner/, session/, plan/.

**Go-скетч:**

```go
// config/profiles.go

// Profile is a named set of config defaults.
type Profile struct {
    Name   string
    Values map[string]any // field name → default value
}

var profiles = map[string]Profile{
    "quick": {
        Name: "quick",
        Values: map[string]any{
            "gates_enabled":        false,
            "review_every":         0, // skip review
            "model_execute":        "claude-sonnet-4-20250514",
            "auto_approve_ci_green": true,
        },
    },
    "normal": {Name: "normal", Values: map[string]any{}}, // all defaults
    "strict": {
        Name: "strict",
        Values: map[string]any{
            "gates_enabled":   true,
            "gates_checkpoint": 1, // gate every task
            "model_execute":   "claude-opus-4-20250514",
            "model_review":    "claude-opus-4-20250514",
            "ci_command":      "make test",
        },
    },
}

// config/config.go
Profile string `yaml:"profile"` // quick | normal | strict; empty = normal
```

**Effort:** S (2 дня). ~60 LOC production.

**Priority: 5.** Convenience feature, не capability. Полезна после реализации model routing (#4) и auto-approve (#5).

**Зависимости:** #4 (Model Routing), #5 (Auto-approve) — для полноценного `quick` профиля.

---

## Фича 7: Crash Recovery Checkpoint

**Источник:** Gastown (Beads — git-backed issue tracking, каждый issue = git blob), Goosetown (Beads + Town Wall)

**Что делает:** Формализует checkpoint-файл `.ralph/checkpoint.json` с метаданными: текущий task index, retry count, elapsed time, cumulative cost. При crash — `ralph run --resume` читает checkpoint и продолжает с последней задачи. bmad-ralph уже имеет RecoverDirtyState/ResumeExtraction, но нет structured checkpoint.

**Как ложится на архитектуру:** runner/checkpoint.go (новый файл), runner/runner.go (write checkpoint в execute loop). Файл в `.ralph/` (не в git, аналог `.ralph/hooks/`).

**Go-скетч:**

```go
// runner/checkpoint.go

// Checkpoint holds structured resume state for crash recovery.
type Checkpoint struct {
    RunID          string    `json:"run_id"`
    TaskIndex      int       `json:"task_index"`        // 0-based index in sprint-tasks.md
    TaskName       string    `json:"task_name"`
    RetryCount     int       `json:"retry_count"`
    CumulativeCost float64   `json:"cumulative_cost"`
    ElapsedMs      int64     `json:"elapsed_ms"`
    UpdatedAt      time.Time `json:"updated_at"`
}

const checkpointFile = ".ralph/checkpoint.json"

// SaveCheckpoint writes checkpoint to disk. Best-effort — errors logged, not returned.
func SaveCheckpoint(projectRoot string, cp Checkpoint) {
    path := filepath.Join(projectRoot, checkpointFile)
    data, err := json.MarshalIndent(cp, "", "  ")
    if err != nil {
        return // defensive: marshal of simple struct should never fail
    }
    _ = os.MkdirAll(filepath.Dir(path), 0o755)
    _ = os.WriteFile(path, data, 0o644)
}

// LoadCheckpoint reads checkpoint from disk. Returns nil if absent or corrupted.
func LoadCheckpoint(projectRoot string) *Checkpoint {
    path := filepath.Join(projectRoot, checkpointFile)
    data, err := os.ReadFile(path)
    if err != nil {
        return nil
    }
    var cp Checkpoint
    if json.Unmarshal(data, &cp) != nil {
        return nil
    }
    return &cp
}

// ClearCheckpoint removes checkpoint file after successful run completion.
func ClearCheckpoint(projectRoot string) {
    path := filepath.Join(projectRoot, checkpointFile)
    _ = os.Remove(path)
}
```

**Effort:** S (2 дня). 1 новый файл, ~80 LOC production.

**Priority: 4.** Текущая recovery (RecoverDirtyState + sprint-tasks.md как checkpoint) покрывает 90% случаев. Structured checkpoint полезен для длинных спринтов (>50 задач).

**Зависимости:** нет.

---

## Фича 8: Git Worktree Isolation

**Источник:** Composio (30 agents / 40 worktrees), Conductor (чистый UX, worktree per agent), Overstory (worktree + tmux)

**Что делает:** Каждая задача в параллельном режиме выполняется в изолированном git worktree. Worktree = отдельная копия рабочего дерева + ветка. Runner запускает N worker-ов (семафор), каждый в своём worktree. Merge обратно в основную ветку после success.

**Как ложится на архитектуру:** runner/worktree.go (WorktreeManager), runner/parallel.go (parallel loop). Требует thread-safe MetricsCollector (sync.Mutex). LEARNINGS.md — race condition: per-worktree копии, merge в конце. Использует паттерн worker pool из plan/pool.go.

**Go-скетч:**

```go
// runner/worktree.go

// WorktreeManager manages git worktree lifecycle.
// Consumer-side interface per naming convention.
type WorktreeManager interface {
    // Create creates a new worktree with a unique branch. Returns worktree path.
    Create(ctx context.Context, taskName string) (string, error)
    // Remove cleans up a worktree directory and prunes git metadata.
    Remove(ctx context.Context, path string) error
    // MergeBack merges worktree branch into the base branch.
    // Returns ErrMergeConflict if git merge fails.
    MergeBack(ctx context.Context, worktreePath string) error
}

// ErrMergeConflict indicates git merge conflict requiring human intervention.
var ErrMergeConflict = errors.New("runner: merge conflict")

// ExecWorktreeManager implements WorktreeManager via git CLI.
type ExecWorktreeManager struct {
    Dir        string // main repo root
    BaseBranch string // branch to create worktrees from
}

func (e *ExecWorktreeManager) Create(ctx context.Context, taskName string) (string, error) {
    branch := fmt.Sprintf("ralph/%s/%s", time.Now().Format("20060102-150405"), sanitize(taskName))
    wtPath := filepath.Join(e.Dir, ".ralph", "worktrees", sanitize(taskName))
    cmd := exec.CommandContext(ctx, "git", "worktree", "add", "-b", branch, wtPath)
    cmd.Dir = e.Dir
    if out, err := cmd.CombinedOutput(); err != nil {
        return "", fmt.Errorf("runner: worktree create: %s: %w", string(out), err)
    }
    return wtPath, nil
}

// runner/parallel.go

// ParallelExecutor runs tasks concurrently in isolated worktrees.
type ParallelExecutor struct {
    Runner           *Runner
    WorktreeManager  WorktreeManager
    MaxWorkers       int // semaphore limit
}

func (pe *ParallelExecutor) ExecuteAll(ctx context.Context, tasks []Task) error {
    sem := make(chan struct{}, pe.MaxWorkers)
    var wg sync.WaitGroup
    var mu sync.Mutex
    var firstErr error

    for _, task := range tasks {
        sem <- struct{}{} // acquire
        wg.Add(1)
        go func(t Task) {
            defer wg.Done()
            defer func() { <-sem }() // release

            wtPath, err := pe.WorktreeManager.Create(ctx, t.Text)
            if err != nil {
                mu.Lock()
                if firstErr == nil { firstErr = err }
                mu.Unlock()
                return
            }
            defer pe.WorktreeManager.Remove(ctx, wtPath)

            // Clone runner config with worktree-specific Dir
            taskRunner := pe.Runner.Clone(wtPath)
            if err := taskRunner.ExecuteTask(ctx, t); err != nil {
                mu.Lock()
                if firstErr == nil { firstErr = err }
                mu.Unlock()
                return
            }

            if err := pe.WorktreeManager.MergeBack(ctx, wtPath); err != nil {
                mu.Lock()
                if firstErr == nil { firstErr = err }
                mu.Unlock()
            }
        }(task)
    }
    wg.Wait()
    return firstErr
}
```

**Effort:** L (20 дней / 4 недели). Основные затраты:
- WorktreeManager: 3 дня
- ParallelExecutor: 5 дней
- Thread-safe MetricsCollector: 3 дня
- LEARNINGS.md merge logic: 3 дня
- Integration tests: 4 дня
- Edge cases (crash mid-worktree, partial merge): 2 дня

**Priority: 4.** Высокий impact для крупных проектов (3-5x throughput), но высокая сложность и зависимость от стабильности plan/ v2. Для текущего use case (solo dev, 10-30 задач) sequential достаточен.

**Зависимости:** #3 (DOING/BLOCKED markers для отображения параллельного прогресса).

---

## Фича 9: Append-Only Coordination Log

**Источник:** Goosetown (Town Wall — append-only shared log, `gtwall` CLI)

**Что делает:** Расширяет RunLogger для параллельного режима: фильтруемый лог с `ReadRecentEntries(n, filter)`. Координатор (runner) читает лог и инжектирует релевантную информацию в промпт каждого агента. НЕ peer-to-peer Town Wall — runner остаётся центральным координатором (hierarchical topology).

**Как ложится на архитектуру:** runner/log.go (расширение RunLogger). Используется ParallelExecutor (фича 8) для координации.

**Go-скетч:**

```go
// runner/log.go — расширение существующего RunLogger

// LogEntry represents a structured log entry for coordination.
type LogEntry struct {
    Timestamp time.Time `json:"ts"`
    RunID     string    `json:"run_id"`
    TaskName  string    `json:"task"`
    EventType string    `json:"type"` // "started", "completed", "finding", "stuck", "merged"
    Message   string    `json:"message"`
}

// ReadRecentEntries returns the last n entries matching the filter.
// Thread-safe (uses sync.Mutex internally).
// filter: empty = all entries; "completed" = only completions; etc.
func (rl *RunLogger) ReadRecentEntries(n int, filter string) []LogEntry {
    rl.mu.Lock()
    defer rl.mu.Unlock()
    // ... read from rl.entries (in-memory ring buffer)
}

// WriteCoordinationEntry appends a structured entry for inter-task coordination.
func (rl *RunLogger) WriteCoordinationEntry(entry LogEntry) {
    rl.mu.Lock()
    defer rl.mu.Unlock()
    rl.entries = append(rl.entries, entry)
    // Also write to JSONL file for persistence
}
```

**Effort:** S (2 дня). ~60 LOC расширение существующего RunLogger.

**Priority: 3.** Полезна только в контексте parallel runner (фича 8). Для sequential — RunLogger уже достаточен.

**Зависимости:** #8 (Git Worktree Isolation).

---

## Фича 10: 2-Tier Merge Conflict Resolution

**Источник:** Overstory (4-tier FIFO queue: auto → AI triage → AI monitor → human)

**Что делает:** Из 4 tiers Overstory берём только 2:
1. **Auto-merge:** `git merge --no-ff` — если git merge succeeds, done
2. **Human gate:** при conflict markers показать конфликт через existing gate mechanism (GatePromptFunc)

AI-driven conflict resolution (tiers 2-3 Overstory) отвергнут: ненадёжна и требует review, что сводит на нет автоматизацию. FIFO queue для 3-5 агентов = overengineering.

**Как ложится на архитектуру:** runner/worktree.go (MergeBack с 2-tier logic), gates/gates.go (merge conflict action type). Использует существующий GatePromptFunc.

**Go-скетч:**

```go
// runner/worktree.go — расширение MergeBack:

func (e *ExecWorktreeManager) MergeBack(ctx context.Context, worktreePath string) error {
    // Determine worktree branch name
    branchCmd := exec.CommandContext(ctx, "git", "rev-parse", "--abbrev-ref", "HEAD")
    branchCmd.Dir = worktreePath
    branchOut, err := branchCmd.Output()
    if err != nil {
        return fmt.Errorf("runner: merge: get branch: %w", err)
    }
    branch := strings.TrimSpace(string(branchOut))

    // Tier 1: auto-merge
    mergeCmd := exec.CommandContext(ctx, "git", "merge", "--no-ff", branch)
    mergeCmd.Dir = e.Dir
    if mergeOut, mergeErr := mergeCmd.CombinedOutput(); mergeErr != nil {
        // Tier 2: conflict → abort and signal human gate
        abortCmd := exec.CommandContext(ctx, "git", "merge", "--abort")
        abortCmd.Dir = e.Dir
        _ = abortCmd.Run()
        return fmt.Errorf("%w: branch %s: %s", ErrMergeConflict, branch, string(mergeOut))
    }
    return nil
}

// runner/parallel.go — при ErrMergeConflict:
if errors.Is(err, ErrMergeConflict) && pe.Runner.GatePromptFn != nil {
    conflictText := fmt.Sprintf("Merge conflict: %v\nResolve manually, then approve.", err)
    decision, gateErr := pe.Runner.GatePromptFn(ctx, conflictText)
    // handle decision...
}
```

**Effort:** M (5 дней). Расширение worktree.go + integration tests с real git.

**Priority: 3.** Необходима только для parallel runner (фича 8). 2-tier достаточен для 3-5 агентов.

**Зависимости:** #8 (Git Worktree Isolation).

---

## Roadmap реализации

```
Фаза 1: Quick Wins (0-3 месяца, ~2 недели работы)
═══════════════════════════════════════════════════
Неделя 1:
  [#2] Execute Timeout (1 день)         ← нет зависимостей
  [#1] CI Failure Injection (4 дня)     ← нет зависимостей

Неделя 2:
  [#3] DOING/BLOCKED Markers (2 дня)    ← нет зависимостей
  [#4] Model Routing (3 дня)            ← нет зависимостей

Неделя 3:
  [#5] Auto-approve CI green (3 дня)    ← зависит от #1
  [#7] Crash Recovery Checkpoint (2 дня) ← нет зависимостей

Итого: 15 дней, 0 новых зависимостей, ~30-50% экономия API costs


Фаза 2: Profiles (3-4 месяца, ~1 неделя)
═════════════════════════════════════════
  [#6] Execution Profiles (2 дня)       ← зависит от #4, #5

Итого: 2 дня


Фаза 3: Parallel Foundation (5-8 месяцев, ~5-6 недель)
══════════════════════════════════════════════════════
Блок A (3 недели):
  [#8] Git Worktree Isolation (20 дней) ← зависит от #3

Блок B (1 неделя, после #8):
  [#9] Coordination Log (2 дня)         ← зависит от #8
  [#10] 2-Tier Merge (5 дней)           ← зависит от #8

Итого: ~27 дней
```

### Граф зависимостей

```
#2 (Timeout)  ─────────────────────────────────────┐
#1 (CI) ──────────── #5 (Auto-approve) ── #6 (Profiles)
#3 (Markers) ──────── #8 (Worktree) ──┬── #9 (Log)
#4 (Ecomode) ──────── #6 (Profiles)   └── #10 (Merge)
#7 (Checkpoint) ───────────────────────────────────┘
```

### Итого

| Фаза | Фичи | Дни | Новые deps | Ключевой результат |
|-------|-------|-----|------------|-------------------|
| 1 | #1-5, #7 | 15 | 0 | 30-50% экономия API, timeout safety, observability |
| 2 | #6 | 2 | 0 | UX: `ralph run --profile quick` |
| 3 | #8-10 | 27 | 0 | 3-5x throughput для крупных проектов |
| **Всего** | **10** | **44** | **0** | Sequential → phased parallel orchestrator |

---

## Принципы отбора

1. **0 новых зависимостей.** Все 10 фич реализуются на stdlib (os/exec, sync, context, encoding/json). bmad-ralph: 3 direct deps — это конкурентное преимущество.

2. **Существующие паттерны.** 6 из 10 фич расширяют уже установленные паттерны: selectReviewModel (#4), GatePromptFunc (#5, #10), RunLogger (#9), worker pool из plan/pool.go (#8), injectable dependencies в Runner (#1).

3. **Обратная совместимость.** Все config-поля имеют zero-value defaults (отключено). Upgrade = `go install`, без миграции конфигов.

4. **НЕ заимствуем:** runtime abstraction (Overstory), SQLite state (Ruflo), inter-agent messaging (AI Maestro), 60+ agents/swarm (Ruflo), full autonomy без gates (Multiclaude), TUI/Dashboard (AMUX/OpenCode).
