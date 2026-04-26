package plan

// StackHints provides stack-specific examples and terminology for plan prompts.
// When non-nil, prompts render stack-aware examples; when nil, generic examples are used.
type StackHints struct {
	Name             string // "go", "typescript", "python", etc.
	ModuleTerm       string // "packages" / "modules" / "crates"
	ContractExample  string // inline dependency contract example
	ContractTemplate string // full contract template block (for Task Format section)
	ExamplesSection  string // full WRONG/CORRECT examples section
	ReviewExample    string // ISSUES format example with stack-specific paths
}

// StackMarker maps a marker file to a technology stack for autodetection.
type StackMarker struct {
	File  string
	Stack string
}

// StackMarkers is an ordered list of marker files for stack autodetection.
// Order matters: first match wins. More specific markers come first.
var StackMarkers = []StackMarker{
	{File: "go.mod", Stack: "go"},
	{File: "tsconfig.json", Stack: "typescript"},
	{File: "package.json", Stack: "typescript"},
	{File: "pyproject.toml", Stack: "python"},
	{File: "requirements.txt", Stack: "python"},
	{File: "setup.py", Stack: "python"},
	{File: "Cargo.toml", Stack: "rust"},
	{File: "pom.xml", Stack: "java"},
	{File: "build.gradle", Stack: "java"},
}

// LookupStackHints returns stack-specific hints for the given stack name,
// or nil for empty/unknown stack (resulting in generic prompts).
func LookupStackHints(stack string) *StackHints {
	switch stack {
	case "go":
		return goHints()
	case "typescript":
		return typescriptHints()
	case "python":
		return pythonHints()
	case "java":
		return javaHints()
	case "rust":
		return rustHints()
	default:
		return nil
	}
}

func goHints() *StackHints {
	return &StackHints{
		Name:            "go",
		ModuleTerm:      "packages",
		ContractExample: "`assumes func X(a T) (R, error) exists in pkg/file.go`",
		ContractTemplate: `**Dependency contract template** (use when task B requires output from task A):
` + "```" + `
- [ ] [Task B description]; assumes ` + "`FunctionName(param Type) ReturnType`" + ` exists in ` + "`package/file.go`" + `
  source: doc.md#AC-N
` + "```",
		ExamplesSection: goExamplesSection,
		ReviewExample:   goReviewExample,
	}
}

func typescriptHints() *StackHints {
	return &StackHints{
		Name:            "typescript",
		ModuleTerm:      "modules",
		ContractExample: "`assumes export function X(a: T): R is defined in src/module/file.ts`",
		ContractTemplate: `**Dependency contract template** (use when task B requires output from task A):
` + "```" + `
- [ ] [Task B description]; assumes ` + "`export function FuncName(param: Type): ReturnType`" + ` is defined in ` + "`src/module/file.ts`" + `
  source: doc.md#AC-N
` + "```",
		ExamplesSection: typescriptExamplesSection,
		ReviewExample:   typescriptReviewExample,
	}
}

func pythonHints() *StackHints {
	return &StackHints{
		Name:            "python",
		ModuleTerm:      "modules",
		ContractExample: "`assumes def x(a: T) -> R exists in package/module.py`",
		ContractTemplate: `**Dependency contract template** (use when task B requires output from task A):
` + "```" + `
- [ ] [Task B description]; assumes ` + "`def func_name(param: Type) -> ReturnType`" + ` exists in ` + "`package/module.py`" + `
  source: doc.md#AC-N
` + "```",
		ExamplesSection: pythonExamplesSection,
		ReviewExample:   pythonReviewExample,
	}
}

func javaHints() *StackHints {
	return &StackHints{
		Name:            "java",
		ModuleTerm:      "packages",
		ContractExample: "`assumes public R methodName(T param) exists in com/example/Class.java`",
		ContractTemplate: `**Dependency contract template** (use when task B requires output from task A):
` + "```" + `
- [ ] [Task B description]; assumes ` + "`public ReturnType methodName(Type param)`" + ` exists in ` + "`com/example/Class.java`" + `
  source: doc.md#AC-N
` + "```",
		ExamplesSection: javaExamplesSection,
		ReviewExample:   javaReviewExample,
	}
}

func rustHints() *StackHints {
	return &StackHints{
		Name:            "rust",
		ModuleTerm:      "crates",
		ContractExample: "`assumes pub fn x(a: T) -> R exists in src/module.rs`",
		ContractTemplate: `**Dependency contract template** (use when task B requires output from task A):
` + "```" + `
- [ ] [Task B description]; assumes ` + "`pub fn func_name(param: Type) -> ReturnType`" + ` exists in ` + "`src/module.rs`" + `
  source: doc.md#AC-N
` + "```",
		ExamplesSection: rustExamplesSection,
		ReviewExample:   rustReviewExample,
	}
}

// --- Go examples ---

const goExamplesSection = `## Examples — WRONG vs CORRECT

### Example 1: Bundling (violates Rule 1 — spans 3 concerns in one task)

**WRONG:**
` + "```" + `
- [ ] Implement config loading and add tests and wire CLI flag
  source: story.md#AC-1,AC-2,AC-3
` + "```" + `

**CORRECT — split by concern:**
` + "```" + `
- [ ] Add ` + "`PlanMode`" + ` field to ` + "`config.Config`" + ` in ` + "`config/config.go`" + `; implement ` + "`applyPlanDefaults()`" + ` called from ` + "`config.Load()`" + `; write ` + "`TestApplyPlanDefaults_Defaults`" + ` and ` + "`TestConfig_Validate_InvalidMode`" + ` in ` + "`config/config_test.go`" + `
  source: story.md#AC-1
- [ ] Wire ` + "`--plan-mode`" + ` flag in ` + "`cmd/ralph/plan.go`" + ` mapping to ` + "`cfg.PlanMode`" + `; add ` + "`TestPlanCmd_FlagWiring`" + ` in ` + "`cmd/ralph/cmd_test.go`" + `; assumes ` + "`cfg.PlanMode string`" + ` field exists in ` + "`config/config.go`" + `
  source: story.md#AC-2
- [ ] [GATE] Review PlanMode public API contract before adding downstream consumers
  source: story.md#AC-3
` + "```" + `

*Why CORRECT works: each task touches 1–2 files, includes its own tests, and declares what it assumes from prior tasks.*

### Example 2: Cascade dependency (violates Rule 4 — task B has hidden dependency on task A)

**WRONG:**
` + "```" + `
- [ ] Add ` + "`PlanMode`" + ` field to ` + "`config.Config`" + `
  source: story.md#AC-1
- [ ] Wire ` + "`--plan-mode`" + ` CLI flag
  source: story.md#AC-2
` + "```" + `
*Task 2 will fail: the agent doesn't know about PlanMode — it has no memory of task 1.*

**CORRECT — inline contract in task 2:**
` + "```" + `
- [ ] Add ` + "`PlanMode`" + ` field to ` + "`config.Config`" + ` in ` + "`config/config.go`" + ` with validation and tests
  source: story.md#AC-1
- [ ] Wire ` + "`--plan-mode`" + ` flag in ` + "`cmd/ralph/plan.go`" + `; assumes ` + "`cfg.PlanMode string`" + ` field exists in ` + "`config/config.go`" + ` (added by prior task)
  source: story.md#AC-2
` + "```" + `

### Example 3: Split tests (violates Rule 2 — tests separated from implementation)

**WRONG:**
` + "```" + `
- [ ] Add ` + "`applyPlanDefaults()`" + ` function to ` + "`config/config.go`" + `
  source: story.md#AC-1
- [ ] Write unit tests for ` + "`applyPlanDefaults()`" + `
  source: story.md#AC-1
` + "```" + `
*The test task agent doesn't know the function signature, argument types, or expected behavior.*

**CORRECT — tests in the same task:**
` + "```" + `
- [ ] Add ` + "`applyPlanDefaults()`" + ` to ` + "`config/config.go`" + ` called from ` + "`Load()`" + `; write ` + "`TestApplyPlanDefaults_Defaults`" + ` and ` + "`TestApplyPlanDefaults_Override`" + ` in ` + "`config/config_test.go`" + `
  source: story.md#AC-1
` + "```"

const goReviewExample = `**Bundle detection:**
` + "```" + `
ISSUES:
- Task "Implement config loading and wire CLI flag" bundles 2 concerns; split into (1) add ` + "`PlanMode`" + ` field + defaults in ` + "`config/config.go`" + ` with unit tests, (2) wire ` + "`--plan-mode`" + ` flag in ` + "`cmd/ralph/plan.go`" + `
` + "```" + `

**Vagueness:**
` + "```" + `
ISSUES:
- Task "Add error handling" has no concrete file or function names; specify which function in which file returns the error and what wrapping format to use
` + "```" + `

**Over-scoped:**
` + "```" + `
ISSUES:
- Task references 5 ACs spanning runner/, config/, and cmd/; split into tasks of ≤ 3 ACs each within a single package boundary
` + "```"

// --- TypeScript examples ---

const typescriptExamplesSection = `## Examples — WRONG vs CORRECT

### Example 1: Bundling (violates Rule 1 — spans 3 concerns in one task)

**WRONG:**
` + "```" + `
- [ ] Implement config loading and add tests and wire CLI command
  source: story.md#AC-1,AC-2,AC-3
` + "```" + `

**CORRECT — split by concern:**
` + "```" + `
- [ ] Add ` + "`planMode`" + ` field to ` + "`AppConfig`" + ` interface in ` + "`src/config/types.ts`" + `; implement ` + "`applyPlanDefaults()`" + ` in ` + "`src/config/defaults.ts`" + `; write tests ` + "`should apply default plan mode`" + ` and ` + "`should reject invalid mode`" + ` in ` + "`src/config/__tests__/config.test.ts`" + `
  source: story.md#AC-1
- [ ] Wire ` + "`--plan-mode`" + ` option in ` + "`src/cli/plan.ts`" + ` mapping to ` + "`config.planMode`" + `; add test ` + "`should pass plan mode to config`" + ` in ` + "`src/cli/__tests__/plan.test.ts`" + `; assumes ` + "`planMode: string`" + ` field exists in ` + "`src/config/types.ts`" + `
  source: story.md#AC-2
- [ ] [GATE] Review PlanMode public API contract before adding downstream consumers
  source: story.md#AC-3
` + "```" + `

*Why CORRECT works: each task touches 1–2 files, includes its own tests, and declares what it assumes from prior tasks.*

### Example 2: Cascade dependency (violates Rule 4 — task B has hidden dependency on task A)

**WRONG:**
` + "```" + `
- [ ] Add ` + "`planMode`" + ` field to ` + "`AppConfig`" + `
  source: story.md#AC-1
- [ ] Wire ` + "`--plan-mode`" + ` CLI option
  source: story.md#AC-2
` + "```" + `
*Task 2 will fail: the agent doesn't know about planMode — it has no memory of task 1.*

**CORRECT — inline contract in task 2:**
` + "```" + `
- [ ] Add ` + "`planMode`" + ` field to ` + "`AppConfig`" + ` in ` + "`src/config/types.ts`" + ` with validation and tests
  source: story.md#AC-1
- [ ] Wire ` + "`--plan-mode`" + ` option in ` + "`src/cli/plan.ts`" + `; assumes ` + "`planMode: string`" + ` field exists in ` + "`src/config/types.ts`" + ` (added by prior task)
  source: story.md#AC-2
` + "```" + `

### Example 3: Split tests (violates Rule 2 — tests separated from implementation)

**WRONG:**
` + "```" + `
- [ ] Add ` + "`applyPlanDefaults()`" + ` function to ` + "`src/config/defaults.ts`" + `
  source: story.md#AC-1
- [ ] Write unit tests for ` + "`applyPlanDefaults()`" + `
  source: story.md#AC-1
` + "```" + `
*The test task agent doesn't know the function signature, parameter types, or expected behavior.*

**CORRECT — tests in the same task:**
` + "```" + `
- [ ] Add ` + "`applyPlanDefaults()`" + ` to ` + "`src/config/defaults.ts`" + ` called from ` + "`loadConfig()`" + `; write tests ` + "`should apply defaults`" + ` and ` + "`should preserve overrides`" + ` in ` + "`src/config/__tests__/defaults.test.ts`" + `
  source: story.md#AC-1
` + "```"

const typescriptReviewExample = `**Bundle detection:**
` + "```" + `
ISSUES:
- Task "Implement config loading and wire CLI command" bundles 2 concerns; split into (1) add ` + "`planMode`" + ` field + defaults in ` + "`src/config/types.ts`" + ` with unit tests, (2) wire ` + "`--plan-mode`" + ` option in ` + "`src/cli/plan.ts`" + `
` + "```" + `

**Vagueness:**
` + "```" + `
ISSUES:
- Task "Add error handling" has no concrete file or function names; specify which function in which module throws the error and what error class to use
` + "```" + `

**Over-scoped:**
` + "```" + `
ISSUES:
- Task references 5 ACs spanning src/api/, src/config/, and src/cli/; split into tasks of ≤ 3 ACs each within a single module boundary
` + "```"

// --- Python examples ---

const pythonExamplesSection = `## Examples — WRONG vs CORRECT

### Example 1: Bundling (violates Rule 1 — spans 3 concerns in one task)

**WRONG:**
` + "```" + `
- [ ] Implement config loading and add tests and wire CLI argument
  source: story.md#AC-1,AC-2,AC-3
` + "```" + `

**CORRECT — split by concern:**
` + "```" + `
- [ ] Add ` + "`plan_mode`" + ` field to ` + "`AppConfig`" + ` dataclass in ` + "`src/config/models.py`" + `; implement ` + "`apply_plan_defaults()`" + ` in ` + "`src/config/defaults.py`" + `; write ` + "`test_apply_plan_defaults`" + ` and ` + "`test_validate_invalid_mode`" + ` in ` + "`tests/config/test_config.py`" + `
  source: story.md#AC-1
- [ ] Wire ` + "`--plan-mode`" + ` argument in ` + "`src/cli/plan.py`" + ` mapping to ` + "`config.plan_mode`" + `; add ` + "`test_plan_mode_flag`" + ` in ` + "`tests/cli/test_plan.py`" + `; assumes ` + "`plan_mode: str`" + ` field exists in ` + "`src/config/models.py`" + `
  source: story.md#AC-2
- [ ] [GATE] Review plan_mode public API contract before adding downstream consumers
  source: story.md#AC-3
` + "```" + `

*Why CORRECT works: each task touches 1–2 files, includes its own tests, and declares what it assumes from prior tasks.*

### Example 2: Cascade dependency (violates Rule 4 — task B has hidden dependency on task A)

**WRONG:**
` + "```" + `
- [ ] Add ` + "`plan_mode`" + ` field to ` + "`AppConfig`" + `
  source: story.md#AC-1
- [ ] Wire ` + "`--plan-mode`" + ` CLI argument
  source: story.md#AC-2
` + "```" + `
*Task 2 will fail: the agent doesn't know about plan_mode — it has no memory of task 1.*

**CORRECT — inline contract in task 2:**
` + "```" + `
- [ ] Add ` + "`plan_mode`" + ` field to ` + "`AppConfig`" + ` in ` + "`src/config/models.py`" + ` with validation and tests
  source: story.md#AC-1
- [ ] Wire ` + "`--plan-mode`" + ` argument in ` + "`src/cli/plan.py`" + `; assumes ` + "`plan_mode: str`" + ` field exists in ` + "`src/config/models.py`" + ` (added by prior task)
  source: story.md#AC-2
` + "```" + `

### Example 3: Split tests (violates Rule 2 — tests separated from implementation)

**WRONG:**
` + "```" + `
- [ ] Add ` + "`apply_plan_defaults()`" + ` function to ` + "`src/config/defaults.py`" + `
  source: story.md#AC-1
- [ ] Write unit tests for ` + "`apply_plan_defaults()`" + `
  source: story.md#AC-1
` + "```" + `
*The test task agent doesn't know the function signature, parameter types, or expected behavior.*

**CORRECT — tests in the same task:**
` + "```" + `
- [ ] Add ` + "`apply_plan_defaults()`" + ` to ` + "`src/config/defaults.py`" + ` called from ` + "`load_config()`" + `; write ` + "`test_defaults_applied`" + ` and ` + "`test_overrides_preserved`" + ` in ` + "`tests/config/test_defaults.py`" + `
  source: story.md#AC-1
` + "```"

const pythonReviewExample = `**Bundle detection:**
` + "```" + `
ISSUES:
- Task "Implement config loading and wire CLI argument" bundles 2 concerns; split into (1) add ` + "`plan_mode`" + ` field + defaults in ` + "`src/config/models.py`" + ` with unit tests, (2) wire ` + "`--plan-mode`" + ` argument in ` + "`src/cli/plan.py`" + `
` + "```" + `

**Vagueness:**
` + "```" + `
ISSUES:
- Task "Add error handling" has no concrete file or function names; specify which function in which module raises the exception and what exception class to use
` + "```" + `

**Over-scoped:**
` + "```" + `
ISSUES:
- Task references 5 ACs spanning src/api/, src/config/, and src/cli/; split into tasks of ≤ 3 ACs each within a single module boundary
` + "```"

// --- Java examples ---

const javaExamplesSection = `## Examples — WRONG vs CORRECT

### Example 1: Bundling (violates Rule 1 — spans 3 concerns in one task)

**WRONG:**
` + "```" + `
- [ ] Implement config loading and add tests and wire CLI command
  source: story.md#AC-1,AC-2,AC-3
` + "```" + `

**CORRECT — split by concern:**
` + "```" + `
- [ ] Add ` + "`planMode`" + ` field to ` + "`AppConfig`" + ` class in ` + "`src/main/java/com/example/config/AppConfig.java`" + `; implement ` + "`applyPlanDefaults()`" + ` method; write ` + "`testApplyPlanDefaults`" + ` and ` + "`testValidateInvalidMode`" + ` in ` + "`src/test/java/com/example/config/AppConfigTest.java`" + `
  source: story.md#AC-1
- [ ] Wire ` + "`--plan-mode`" + ` option in ` + "`src/main/java/com/example/cli/PlanCommand.java`" + ` mapping to ` + "`config.planMode`" + `; add ` + "`testPlanModeFlagWiring`" + ` in ` + "`src/test/java/com/example/cli/PlanCommandTest.java`" + `; assumes ` + "`String planMode`" + ` field exists in ` + "`AppConfig.java`" + `
  source: story.md#AC-2
- [ ] [GATE] Review PlanMode public API contract before adding downstream consumers
  source: story.md#AC-3
` + "```" + `

*Why CORRECT works: each task touches 1–2 files, includes its own tests, and declares what it assumes from prior tasks.*

### Example 2: Cascade dependency (violates Rule 4 — task B has hidden dependency on task A)

**WRONG:**
` + "```" + `
- [ ] Add ` + "`planMode`" + ` field to ` + "`AppConfig`" + `
  source: story.md#AC-1
- [ ] Wire ` + "`--plan-mode`" + ` CLI option
  source: story.md#AC-2
` + "```" + `
*Task 2 will fail: the agent doesn't know about planMode — it has no memory of task 1.*

**CORRECT — inline contract in task 2:**
` + "```" + `
- [ ] Add ` + "`planMode`" + ` field to ` + "`AppConfig`" + ` in ` + "`AppConfig.java`" + ` with validation and tests
  source: story.md#AC-1
- [ ] Wire ` + "`--plan-mode`" + ` option in ` + "`PlanCommand.java`" + `; assumes ` + "`String planMode`" + ` field exists in ` + "`AppConfig.java`" + ` (added by prior task)
  source: story.md#AC-2
` + "```" + `

### Example 3: Split tests (violates Rule 2 — tests separated from implementation)

**WRONG:**
` + "```" + `
- [ ] Add ` + "`applyPlanDefaults()`" + ` method to ` + "`AppConfig.java`" + `
  source: story.md#AC-1
- [ ] Write unit tests for ` + "`applyPlanDefaults()`" + `
  source: story.md#AC-1
` + "```" + `
*The test task agent doesn't know the method signature, parameter types, or expected behavior.*

**CORRECT — tests in the same task:**
` + "```" + `
- [ ] Add ` + "`applyPlanDefaults()`" + ` to ` + "`AppConfig.java`" + ` called from ` + "`loadConfig()`" + `; write ` + "`testDefaultsApplied`" + ` and ` + "`testOverridesPreserved`" + ` in ` + "`AppConfigTest.java`" + `
  source: story.md#AC-1
` + "```"

const javaReviewExample = `**Bundle detection:**
` + "```" + `
ISSUES:
- Task "Implement config loading and wire CLI command" bundles 2 concerns; split into (1) add ` + "`planMode`" + ` field + defaults in ` + "`AppConfig.java`" + ` with unit tests, (2) wire ` + "`--plan-mode`" + ` option in ` + "`PlanCommand.java`" + `
` + "```" + `

**Vagueness:**
` + "```" + `
ISSUES:
- Task "Add error handling" has no concrete file or class names; specify which method in which class throws the exception and what exception type to use
` + "```" + `

**Over-scoped:**
` + "```" + `
ISSUES:
- Task references 5 ACs spanning com.example.api, com.example.config, and com.example.cli; split into tasks of ≤ 3 ACs each within a single package boundary
` + "```"

// --- Rust examples ---

const rustExamplesSection = `## Examples — WRONG vs CORRECT

### Example 1: Bundling (violates Rule 1 — spans 3 concerns in one task)

**WRONG:**
` + "```" + `
- [ ] Implement config loading and add tests and wire CLI subcommand
  source: story.md#AC-1,AC-2,AC-3
` + "```" + `

**CORRECT — split by concern:**
` + "```" + `
- [ ] Add ` + "`plan_mode`" + ` field to ` + "`Config`" + ` struct in ` + "`src/config.rs`" + `; implement ` + "`apply_plan_defaults()`" + `; write ` + "`test_apply_plan_defaults`" + ` and ` + "`test_validate_invalid_mode`" + ` in ` + "`src/config.rs`" + ` (` + "`#[cfg(test)]`" + ` module)
  source: story.md#AC-1
- [ ] Wire ` + "`--plan-mode`" + ` subcommand in ` + "`src/cli/plan.rs`" + ` mapping to ` + "`config.plan_mode`" + `; add ` + "`test_plan_mode_flag`" + ` in ` + "`src/cli/plan.rs`" + `; assumes ` + "`plan_mode: String`" + ` field exists in ` + "`src/config.rs`" + `
  source: story.md#AC-2
- [ ] [GATE] Review plan_mode public API contract before adding downstream consumers
  source: story.md#AC-3
` + "```" + `

*Why CORRECT works: each task touches 1–2 files, includes its own tests, and declares what it assumes from prior tasks.*

### Example 2: Cascade dependency (violates Rule 4 — task B has hidden dependency on task A)

**WRONG:**
` + "```" + `
- [ ] Add ` + "`plan_mode`" + ` field to ` + "`Config`" + `
  source: story.md#AC-1
- [ ] Wire ` + "`--plan-mode`" + ` CLI subcommand
  source: story.md#AC-2
` + "```" + `
*Task 2 will fail: the agent doesn't know about plan_mode — it has no memory of task 1.*

**CORRECT — inline contract in task 2:**
` + "```" + `
- [ ] Add ` + "`plan_mode`" + ` field to ` + "`Config`" + ` in ` + "`src/config.rs`" + ` with validation and tests
  source: story.md#AC-1
- [ ] Wire ` + "`--plan-mode`" + ` subcommand in ` + "`src/cli/plan.rs`" + `; assumes ` + "`plan_mode: String`" + ` field exists in ` + "`src/config.rs`" + ` (added by prior task)
  source: story.md#AC-2
` + "```" + `

### Example 3: Split tests (violates Rule 2 — tests separated from implementation)

**WRONG:**
` + "```" + `
- [ ] Add ` + "`apply_plan_defaults()`" + ` function to ` + "`src/config.rs`" + `
  source: story.md#AC-1
- [ ] Write unit tests for ` + "`apply_plan_defaults()`" + `
  source: story.md#AC-1
` + "```" + `
*The test task agent doesn't know the function signature, parameter types, or expected behavior.*

**CORRECT — tests in the same task:**
` + "```" + `
- [ ] Add ` + "`apply_plan_defaults()`" + ` to ` + "`src/config.rs`" + `; write ` + "`test_defaults_applied`" + ` and ` + "`test_overrides_preserved`" + ` in ` + "`src/config.rs`" + ` ` + "`#[cfg(test)]`" + ` module
  source: story.md#AC-1
` + "```"

const rustReviewExample = `**Bundle detection:**
` + "```" + `
ISSUES:
- Task "Implement config loading and wire CLI subcommand" bundles 2 concerns; split into (1) add ` + "`plan_mode`" + ` field + defaults in ` + "`src/config.rs`" + ` with unit tests, (2) wire ` + "`--plan-mode`" + ` subcommand in ` + "`src/cli/plan.rs`" + `
` + "```" + `

**Vagueness:**
` + "```" + `
ISSUES:
- Task "Add error handling" has no concrete file or function names; specify which function in which module returns the error and what error type to use
` + "```" + `

**Over-scoped:**
` + "```" + `
ISSUES:
- Task references 5 ACs spanning src/api/, src/config/, and src/cli/; split into tasks of ≤ 3 ACs each within a single crate module boundary
` + "```"
