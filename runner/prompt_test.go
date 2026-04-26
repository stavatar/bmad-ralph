package runner

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"text/template"

	"github.com/bmad-ralph/bmad-ralph/config"
)

var update = flag.Bool("update", false, "update golden files")

// executeReplacements returns a base replacements map with all execute template
// placeholders set to empty. Callers override specific keys as needed.
func executeReplacements() map[string]string {
	return map[string]string{
		"__FORMAT_CONTRACT__":   "",
		"__RALPH_KNOWLEDGE__":   "",
		"__LEARNINGS_CONTENT__": "",
		"__FINDINGS_CONTENT__":  "",
		"__SERENA_HINT__":       "",
		"__TASK_CONTENT__":      "example task",
		"__TASK_HASH__":         "abc123",
	}
}

// reviewReplacements returns a base replacements map with all review template
// placeholders set to empty. Callers override specific keys as needed.
//
// Story 30-1 (D-2a): __LEARNINGS_CONTENT__ key retained as defensive no-op
// — review.md no longer contains the placeholder, but other template paths
// may reuse this map.
func reviewReplacements() map[string]string {
	return map[string]string{
		"__TASK_CONTENT__":       "",
		"__RALPH_KNOWLEDGE__":    "",
		"__LEARNINGS_CONTENT__":  "",
		"__SERENA_HINT__":        "",
		"__AGENT_PROMPTS__":      BuildAgentPromptsContent("/test/.ralph/agents"),
		"__TASKS_FILE_PATH__":    "sprint-tasks.md",
		"__TASK_BASE_SHA__":      "abc123",
		"__FINDINGS_FILE_PATH__": "review-findings.md",
	}
}

// goldenTest compares got against a golden file, updating it if -update flag is set.
func goldenTest(t *testing.T, name, got string) {
	t.Helper()
	golden := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll(filepath.Dir(golden), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(got), 0644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read golden: %v (run with -update to create)", err)
	}
	if got != string(want) {
		t.Errorf("output mismatch (run with -update to refresh)\ngot:\n%s\nwant:\n%s", got, string(want))
	}
}

func TestPrompt_Execute_WithFindings(t *testing.T) {
	findingsText := "- [HIGH] Missing input validation in handler.go:42\n- [MED] Unused import in utils.go:3"
	data := config.TemplateData{
		HasFindings: true,
	}
	replacements := executeReplacements()
	replacements["__FORMAT_CONTRACT__"] = config.SprintTasksFormat()
	replacements["__FINDINGS_CONTENT__"] = findingsText

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	// Verify key sections present in restructured prompt
	checks := []struct {
		name    string
		substr  string
		present bool
	}{
		// Primacy zone: task + findings
		{"task section", "## Task", true},
		{"findings header", "Review Findings", true},
		{"findings scope check", "Fix In-Scope Only", true},
		{"findings content injected", "Missing input validation", true},
		{"findings content severity", "[HIGH]", true},
		// Workflow
		{"workflow section", "## Workflow", true},
		{"workflow source field", "source:", true},
		{"workflow failing test", "failing test", true},
		{"workflow minimal code", "minimal code", true},
		{"workflow task hash in commit", "[task:", true},
		{"workflow stop", "Do not look for the next task", true},
		// Constraints: scope
		{"scope section", "### Scope", true},
		{"scope only task", "Implement ONLY the task above", true},
		{"scope only required files", "directly required by the task", true},
		{"scope no task markers", "MUST NOT modify task markers", true},
		// Constraints: testing
		{"testing AC must have test", "Every acceptance criterion", true},
		{"testing never skip", "Never skip, xfail", true},
		// Constraints: commit
		{"commit when tests pass", "MUST `git add` and `git commit` when all tests pass", true},
		{"commit not with failing", "MUST NOT commit with failing tests", true},
		{"commit message format", "Commit Message Format", true},
		{"commit marker critical", "[task:__TASK_HASH__]", false}, // should be replaced
		// Signals
		{"blocker signal", "[BLOCKER:", true},
		{"env setup signal", "[ENV_SETUP:", true},
		{"env blocked signal", "[ENV_BLOCKED:", true},
		{"findings invalid signal", "[FINDINGS_INVALID:", true},
		{"findings invalid id format", "id=<N>", true},
		{"findings invalid finding comment ref", "<!-- finding:N -->", true},
		{"findings invalid verification warning", "Only use when you have verified", true},
		// Guardrails
		{"guardrails section", "Guardrails", true},
		{"guardrail no destructive", "destructive commands", true},
		{"guardrail no linters", "linters", true},
		{"guardrail no secrets", "secrets", true},
		// Recency zone: final commit reminder
		{"recency commit reminder", "Commit before session ends", true},
		// Absent: old sections removed
		{"no format contract", "Sprint Tasks Format Specification", false},
		{"no findings placeholder", "__FINDINGS_CONTENT__", false},
		{"no proceed when findings", "No pending review findings", false},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			found := strings.Contains(got, c.substr)
			if c.present && !found {
				t.Errorf("expected prompt to contain %q, but it does not", c.substr)
			}
			if !c.present && found {
				t.Errorf("expected prompt NOT to contain %q, but it does", c.substr)
			}
		})
	}

	goldenTest(t, "TestPrompt_Execute_WithFindings", got)
}

func TestPrompt_Execute_WithoutFindings(t *testing.T) {
	data := config.TemplateData{
		HasFindings: false,
	}
	replacements := executeReplacements()
	replacements["__FORMAT_CONTRACT__"] = config.SprintTasksFormat()

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	checks := []struct {
		name    string
		substr  string
		present bool
	}{
		// Key sections present without findings
		{"task section", "## Task", true},
		{"workflow section", "## Workflow", true},
		{"constraints section", "## Constraints", true},
		{"scope only task", "Implement ONLY the task above", true},
		{"scope required files", "directly required by the task", true},
		{"testing section", "### Testing", true},
		{"commit section", "### Commit", true},
		{"guardrails section", "Guardrails", true},
		// No findings section (AC #3)
		{"no findings header", "Review Findings", false},
		{"no findings placeholder", "__FINDINGS_CONTENT__", false},
		// Gates absent by default
		{"no gates section", "Gates are enabled", false},
		// Recency reminder
		{"recency commit reminder", "Commit before session ends", true},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			found := strings.Contains(got, c.substr)
			if c.present && !found {
				t.Errorf("expected prompt to contain %q, but it does not", c.substr)
			}
			if !c.present && found {
				t.Errorf("expected prompt NOT to contain %q, but it does", c.substr)
			}
		})
	}

	goldenTest(t, "TestPrompt_Execute_WithoutFindings", got)
}

// TestPrompt_Execute_FormatContract verifies __FORMAT_CONTRACT__ placeholder is removed
// from execute.md — agents don't need sprint-tasks.md format to implement a task.
// TaskOpen/TaskDone/GateTag still appear in Mutation Asymmetry and Commit Rules.
func TestPrompt_Execute_FormatContract(t *testing.T) {
	data := config.TemplateData{}
	replacements := executeReplacements()

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	// FORMAT_CONTRACT placeholder and its title must be absent
	absent := []struct {
		name   string
		marker string
	}{
		{"format contract placeholder", "__FORMAT_CONTRACT__"},
		{"format contract title", "Sprint Tasks Format Specification"},
		{"FeedbackPrefix marker", config.FeedbackPrefix},
	}
	for _, m := range absent {
		t.Run(m.name, func(t *testing.T) {
			if strings.Contains(got, m.marker) {
				t.Errorf("prompt should NOT contain %q (FORMAT_CONTRACT removed)", m.marker)
			}
		})
	}

	// These markers still appear in other sections (Scope, Commit Rules)
	present := []struct {
		name   string
		marker string
	}{
		{"task markers in scope", "task markers"},
		{"GateTag in commit rules", config.GateTag},
		{"source field in workflow", "source:"},
	}
	for _, m := range present {
		t.Run(m.name, func(t *testing.T) {
			if !strings.Contains(got, m.marker) {
				t.Errorf("prompt should contain %q", m.marker)
			}
		})
	}
}

func TestPrompt_Execute_WithGates(t *testing.T) {
	data := config.TemplateData{
		GatesEnabled: true,
	}
	replacements := executeReplacements()
	replacements["__FORMAT_CONTRACT__"] = config.SprintTasksFormat()

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	checks := []struct {
		name    string
		substr  string
		present bool
	}{
		{"gates section present", "Gates are enabled", true},
		{"gates pause instruction", "pauses AFTER your session", true},
		{"gates GATE tag reference", "[GATE]", true},
		// Core sections still present with gates
		{"guardrails still present", "Guardrails", true},
		// No findings section (HasFindings=false)
		{"no findings header", "Review Findings", false},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			found := strings.Contains(got, c.substr)
			if c.present && !found {
				t.Errorf("expected prompt to contain %q, but it does not", c.substr)
			}
			if !c.present && found {
				t.Errorf("expected prompt NOT to contain %q, but it does", c.substr)
			}
		})
	}
}

func TestPrompt_Execute_Injection(t *testing.T) {
	// AC #5: user content containing Go template syntax must be preserved literally
	dangerousContent := "This has {{.Dangerous}} template syntax and {{range .Items}}bad{{end}}"
	data := config.TemplateData{
		HasFindings: true,
	}
	replacements := executeReplacements()
	replacements["__RALPH_KNOWLEDGE__"] = dangerousContent
	replacements["__FINDINGS_CONTENT__"] = "finding with {{.Exploit}} attempt"

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v (template injection should not cause error)", err)
	}

	// Verify dangerous content preserved literally (not executed by template engine)
	if !strings.Contains(got, "{{.Dangerous}}") {
		t.Errorf("expected {{.Dangerous}} to be preserved literally in output")
	}
	if !strings.Contains(got, "{{range .Items}}bad{{end}}") {
		t.Errorf("expected {{range .Items}} to be preserved literally in output")
	}
	if !strings.Contains(got, "{{.Exploit}}") {
		t.Errorf("expected {{.Exploit}} to be preserved literally in output")
	}
}

// --- Review Prompt Tests (Story 4.4) ---

func TestPrompt_Review(t *testing.T) {
	taskContent := "Implement user authentication for login endpoint"
	data := config.TemplateData{}
	replacements := reviewReplacements()
	replacements["__TASK_CONTENT__"] = taskContent

	got, err := config.AssemblePrompt(reviewTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	// Structural assertions covering AC1-AC4
	checks := []struct {
		name    string
		substr  string
		present bool
	}{
		// AC1: Verification keywords + ordering/completeness constraints
		{"verification keyword CONFIRMED", "CONFIRMED", true},
		{"verification keyword FALSE POSITIVE", "FALSE POSITIVE", true},
		{"verification instruction", "verify EACH finding", true},
		{"collect before verify", "before proceeding to verification", true},
		{"no skip verification", "Do not skip verification", true},
		// AC2: Severity keywords + constraints
		{"severity CRITICAL", "CRITICAL", true},
		{"severity HIGH", "HIGH", true},
		{"severity MEDIUM", "MEDIUM", true},
		{"severity LOW", "LOW", true},
		{"severity exactly one", "exactly one severity", true},
		{"severity mandatory", "Severity is mandatory", true},
		// AC3: False positive exclusion rule
		{"false positive exclusion", "FALSE POSITIVE findings MUST NOT appear", true},
		// AC4: Finding structure 4-field format + mandatory constraint
		{"finding field description", "**Description**", true},
		{"finding field location", "**Location**", true},
		{"finding field reasoning", "**Reasoning**", true},
		{"finding field recommendation", "**Recommendation**", true},
		{"finding fields mandatory", "All 5 fields are mandatory", true},
		// Sub-agent prompts injected inline — no disk file references (AC1 orchestration)
		{"sub-agent quality injected", "Agent 1: quality", true},
		{"sub-agent implementation injected", "Agent 2: implementation", true},
		{"sub-agent simplification injected", "Agent 3: simplification", true},
		{"sub-agent design-principles injected", "Agent 4: design-principles", true},
		{"sub-agent test-coverage injected", "Agent 5: test-coverage", true},
		{"no disk file reference quality", "runner/prompts/agents/quality.md", false},
		{"no disk file reference implementation", "runner/prompts/agents/implementation.md", false},
		// Placeholder replaced
		{"no task placeholder", "__TASK_CONTENT__", false},
		// Task content injected
		{"task content injected", taskContent, true},
		// Invariant guardrails
		{"invariant no modify source", "MUST NOT modify source code", true},
		{"invariant may write learnings", "MAY write to LEARNINGS.md", true},
		{"invariant mutation asymmetry", "Mutation Asymmetry", true},
		// Clean review handling (Story 4.5; rewritten in Story 28.6 — marker, not clear-file).
		{"clean review mark [x]", "mark [x]", true},
		{"clean review keyword", "CLEAN REVIEW", true},
		{"clean review marker write", "# No findings", true},                           // Story 28.6 AC-2: write marker, not clear file
		{"clean review old clear-file phrase removed", "Clear review-findings", false}, // Story 28.6 AC-10 negative: old semantics gone
		{"clean task checkbox open", "- [ ]", true},
		{"clean task checkbox done", "- [x]", true},
		{"clean sprint-tasks.md ref", "sprint-tasks.md", true},
		{"clean atomic operation", "atomically", true},
		{"clean no git commands", "MUST NOT run any git", true},
		{"clean only allowed files constraint", "ONLY modify", true},
		// Findings write (Story 4.6)
		{"findings overwrite instruction", "overwrite review-findings", true},
		{"findings never appended", "never appended", true},
		{"findings severity format template", "[SEVERITY]", true},
		{"findings format keyword ЧТО", "ЧТО", true},
		{"findings format keyword ГДЕ", "ГДЕ", true},
		{"findings format keyword ПОЧЕМУ", "ПОЧЕМУ", true},
		{"findings format keyword КАК", "КАК", true},
		{"findings self-contained", "self-contained", true},
		{"findings only current task", "ONLY current task findings", true},
		{"findings no mark task done", "Do NOT mark [x]", true},
		// Knowledge Extraction section (Story 6.4)
		{"knowledge extraction section", "Knowledge Extraction", true},
		{"knowledge write on findings", "write lessons to LEARNINGS.md", true},
		{"knowledge atomized fact format", "atomized fact", true},
		{"knowledge categories", "testing, errors, architecture", true},
		{"knowledge no lessons on clean", "Do NOT write lessons on clean review", true},
		{"knowledge append only", "only append new ones", true},
		{"knowledge citation format", "category: topic [review, file:line]", true},
		// CLAUDE.md/config protection (Story 6.4)
		{"invariant no claude.md write", "MUST NOT write to CLAUDE.md", true},
		// Diff-only review instruction (DESIGN-5)
		{"diff-only review instruction", "ONLY the diff", true},
		{"diff-only no pre-existing", "Pre-existing code", true},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			found := strings.Contains(got, c.substr)
			if c.present && !found {
				t.Errorf("expected prompt to contain %q, but it does not", c.substr)
			}
			if !c.present && found {
				t.Errorf("expected prompt NOT to contain %q, but it does", c.substr)
			}
		})
	}

	goldenTest(t, "TestPrompt_Review", got)
}

// --- Sub-Agent Prompt Tests (Story 4.2) ---

// scopeRef pairs a domain keyword with its owning agent name for OUT-OF-SCOPE validation.
type scopeRef struct {
	keyword string
	agent   string
}

// assertContains verifies text contains substr, reporting msg on failure.
func assertContains(t *testing.T, text, substr, msg string) {
	t.Helper()
	if !strings.Contains(text, substr) {
		t.Errorf("%s: expected to contain %q", msg, substr)
	}
}

// splitAgentSections extracts SCOPE and OUT-OF-SCOPE text from an agent prompt.
func splitAgentSections(t *testing.T, prompt string) (scope, outOfScope string) {
	t.Helper()
	scopeIdx := strings.Index(prompt, "## SCOPE")
	if scopeIdx == -1 {
		t.Fatal("prompt missing '## SCOPE' section")
	}
	outIdx := strings.Index(prompt, "## OUT-OF-SCOPE")
	if outIdx == -1 {
		t.Fatal("prompt missing '## OUT-OF-SCOPE' section")
	}
	scope = prompt[scopeIdx:outIdx]
	instrIdx := strings.Index(prompt, "## Instructions")
	if instrIdx == -1 {
		outOfScope = prompt[outIdx:]
	} else {
		outOfScope = prompt[outIdx:instrIdx]
	}
	return scope, outOfScope
}

// verifyAgentScope validates SCOPE keywords and OUT-OF-SCOPE cross-references for an agent prompt.
func verifyAgentScope(t *testing.T, prompt string, scopeKeywords []string, outOfScopeRefs []scopeRef) {
	t.Helper()
	scope, outOfScope := splitAgentSections(t, prompt)
	for _, kw := range scopeKeywords {
		assertContains(t, scope, kw, "SCOPE")
	}
	for _, ref := range outOfScopeRefs {
		assertContains(t, outOfScope, ref.keyword, "OUT-OF-SCOPE keyword")
		assertContains(t, outOfScope, ref.agent, "OUT-OF-SCOPE agent ref")
	}
}

// Task 3: Scope boundary validation (AC 2-6) — table-driven across all 5 agents.
func TestPrompt_Agent_Scope(t *testing.T) {
	cases := []struct {
		name           string
		prompt         string
		scopeKeywords  []string
		outOfScopeRefs []scopeRef
	}{
		{
			name:          "quality",
			prompt:        agentQualityPrompt,
			scopeKeywords: []string{"Bugs", "Security issues", "Performance problems", "Error handling"},
			outOfScopeRefs: []scopeRef{
				{"Acceptance criteria compliance", "implementation"},
				{"Code simplification", "simplification"},
				{"DRY/KISS/SRP", "design-principles"},
				{"Test coverage", "test-coverage"},
			},
		},
		{
			name:          "implementation",
			prompt:        agentImplementationPrompt,
			scopeKeywords: []string{"Acceptance criteria compliance", "Feature completeness", "Requirement satisfaction"},
			outOfScopeRefs: []scopeRef{
				{"Code quality", "quality"},
				{"Code simplification", "simplification"},
				{"DRY/KISS/SRP", "design-principles"},
				{"Test coverage", "test-coverage"},
			},
		},
		{
			name:          "simplification",
			prompt:        agentSimplificationPrompt,
			scopeKeywords: []string{"Code readability", "Verbose constructs", "Dead code", "Simpler alternatives"},
			outOfScopeRefs: []scopeRef{
				{"Bugs", "quality"},
				{"Acceptance criteria compliance", "implementation"},
				{"DRY/KISS/SRP", "design-principles"},
				{"Test coverage", "test-coverage"},
			},
		},
		{
			name:          "design-principles",
			prompt:        agentDesignPrinciplesPrompt,
			scopeKeywords: []string{"DRY", "KISS", "SRP"},
			outOfScopeRefs: []scopeRef{
				{"Bugs", "quality"},
				{"Acceptance criteria compliance", "implementation"},
				{"Expression-level simplicity", "simplification"},
				{"Test coverage", "test-coverage"},
			},
		},
		{
			name:          "test-coverage",
			prompt:        agentTestCoveragePrompt,
			scopeKeywords: []string{"ATDD", "Zero-skip", "Test quality"},
			outOfScopeRefs: []scopeRef{
				{"Code bugs", "quality"},
				{"Acceptance criteria compliance", "implementation"},
				{"Code simplification", "simplification"},
				{"DRY/KISS/SRP", "design-principles"},
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			verifyAgentScope(t, c.prompt, c.scopeKeywords, c.outOfScopeRefs)
		})
	}
}

// Task 4: Golden file tests (AC 7) — table-driven across all 5 agents.
func TestPrompt_Agent_Golden(t *testing.T) {
	cases := []struct {
		name   string
		prompt string
	}{
		{"Quality", agentQualityPrompt},
		{"Implementation", agentImplementationPrompt},
		{"Simplification", agentSimplificationPrompt},
		{"DesignPrinciples", agentDesignPrinciplesPrompt},
		{"TestCoverage", agentTestCoveragePrompt},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			goldenTest(t, "TestPrompt_Agent_"+c.name, c.prompt)
		})
	}
}

// Task 5: Adversarial structure tests (AC 8)

// TestPrompt_Agent_ScopeExclusivity verifies each domain keyword appears in exactly
// one agent's SCOPE section — no overlap between the 5 agents.
func TestPrompt_Agent_ScopeExclusivity(t *testing.T) {
	agents := []struct {
		name   string
		prompt string
	}{
		{"quality", agentQualityPrompt},
		{"implementation", agentImplementationPrompt},
		{"simplification", agentSimplificationPrompt},
		{"design-principles", agentDesignPrinciplesPrompt},
		{"test-coverage", agentTestCoveragePrompt},
	}

	scopes := make(map[string]string)
	for _, a := range agents {
		scope, _ := splitAgentSections(t, a.prompt)
		scopes[a.name] = scope
	}

	domains := []struct {
		keyword string
		owner   string
	}{
		{"Bugs", "quality"},
		{"Security issues", "quality"},
		{"Performance problems", "quality"},
		{"Error handling", "quality"},
		{"Acceptance criteria compliance", "implementation"},
		{"Feature completeness", "implementation"},
		{"Requirement satisfaction", "implementation"},
		{"Code readability", "simplification"},
		{"Verbose constructs", "simplification"},
		{"Dead code", "simplification"},
		{"Simpler alternatives", "simplification"},
		{"DRY", "design-principles"},
		{"KISS", "design-principles"},
		{"SRP", "design-principles"},
		{"ATDD", "test-coverage"},
		{"Zero-skip", "test-coverage"},
		{"Test quality", "test-coverage"},
	}

	for _, d := range domains {
		t.Run(d.keyword, func(t *testing.T) {
			var found []string
			for name, scope := range scopes {
				if strings.Contains(scope, d.keyword) {
					found = append(found, name)
				}
			}
			if len(found) == 0 {
				t.Errorf("domain keyword %q not found in any agent's SCOPE", d.keyword)
			} else if len(found) > 1 {
				t.Errorf("domain keyword %q found in multiple agents' SCOPE: %v (expected only %q)", d.keyword, found, d.owner)
			} else if found[0] != d.owner {
				t.Errorf("domain keyword %q found in %q SCOPE, expected %q", d.keyword, found[0], d.owner)
			}
		})
	}
}

// TestPrompt_Agent_OutOfScopeCompleteness verifies each agent's OUT-OF-SCOPE section
// mentions all 4 other agents by name.
func TestPrompt_Agent_OutOfScopeCompleteness(t *testing.T) {
	agents := []struct {
		name   string
		prompt string
	}{
		{"quality", agentQualityPrompt},
		{"implementation", agentImplementationPrompt},
		{"simplification", agentSimplificationPrompt},
		{"design-principles", agentDesignPrinciplesPrompt},
		{"test-coverage", agentTestCoveragePrompt},
	}

	for _, a := range agents {
		t.Run(a.name, func(t *testing.T) {
			_, outOfScope := splitAgentSections(t, a.prompt)
			for _, other := range agents {
				if other.name == a.name {
					continue
				}
				assertContains(t, outOfScope, other.name,
					a.name+" OUT-OF-SCOPE must reference "+other.name)
			}
		})
	}
}

// TestPrompt_Agent_DetectionStructure verifies each prompt has an Instructions section
// with domain-specific guidance keywords enabling issue detection.
func TestPrompt_Agent_DetectionStructure(t *testing.T) {
	cases := []struct {
		name                string
		prompt              string
		instructionKeywords []string
	}{
		{"quality", agentQualityPrompt, []string{"security", "performance"}},
		{"implementation", agentImplementationPrompt, []string{"acceptance criteria", "satisfies", "outside the task's scope"}},
		{"simplification", agentSimplificationPrompt, []string{"verbose", "simpler"}},
		{"design-principles", agentDesignPrinciplesPrompt, []string{"DRY", "KISS", "SRP"}},
		{"test-coverage", agentTestCoveragePrompt, []string{"test coverage", "skip", "t.Errorf"}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			instrIdx := strings.Index(c.prompt, "## Instructions")
			if instrIdx == -1 {
				t.Fatalf("%s prompt missing '## Instructions' section", c.name)
			}
			instructions := c.prompt[instrIdx:]
			for _, kw := range c.instructionKeywords {
				assertContains(t, instructions, kw,
					c.name+" Instructions section detection keyword")
			}
			// DESIGN-5: all agents must have diff-only review instruction
			assertContains(t, instructions, "ONLY the diff",
				c.name+" Instructions diff-only review instruction")
			assertContains(t, instructions, "Do NOT criticize pre-existing",
				c.name+" Instructions no pre-existing code criticism")
		})
	}
}

// --- Story 6.2: Knowledge Injection Prompt Tests ---

// Task 9.9: Execute prompt with knowledge sections
func TestPrompt_Execute_KnowledgeSections(t *testing.T) {
	data := config.TemplateData{
		HasLearnings: true,
	}
	replacements := map[string]string{
		"__FORMAT_CONTRACT__":   config.SprintTasksFormat(),
		"__RALPH_KNOWLEDGE__":   "Distilled testing patterns here",
		"__LEARNINGS_CONTENT__": "Recent learning about assertions",
		"__FINDINGS_CONTENT__":  "",
		"__TASK_CONTENT__":      "Test task",
		"__TASK_HASH__":         "",
	}

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	checks := []struct {
		name    string
		substr  string
		present bool
	}{
		{"distilled knowledge section", "Distilled Knowledge", true},
		{"distilled content injected", "Distilled testing patterns here", true},
		{"recent learnings section", "Recent Learnings", true},
		{"learnings content injected", "Recent learning about assertions", true},
		{"self-review section present", "Self-Review", true},
		{"self-review instruction", "Re-read the top 5 recent learnings", true},
		{"no knowledge placeholder", "__RALPH_KNOWLEDGE__", false},
		{"no learnings placeholder", "__LEARNINGS_CONTENT__", false},
		{"guardrails still present", "Guardrails", true},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			found := strings.Contains(got, c.substr)
			if c.present && !found {
				t.Errorf("expected prompt to contain %q, but it does not", c.substr)
			}
			if !c.present && found {
				t.Errorf("expected prompt NOT to contain %q, but it does", c.substr)
			}
		})
	}

	// Verify ordering: reference (learnings, distilled) BEFORE constraints (guardrails)
	idxLearnings := strings.Index(got, "Recent Learnings")
	idxDistilled := strings.Index(got, "Distilled Knowledge")
	idxGuardrails := strings.Index(got, "Guardrails")
	if idxLearnings >= idxGuardrails {
		t.Errorf("Recent Learnings (at %d) should come BEFORE Guardrails (at %d)", idxLearnings, idxGuardrails)
	}
	if idxDistilled >= idxGuardrails {
		t.Errorf("Distilled Knowledge (at %d) should come BEFORE Guardrails (at %d)", idxDistilled, idxGuardrails)
	}

	goldenTest(t, "TestPrompt_Execute_KnowledgeSections", got)
}

// Task 9.10: Self-review conditional on HasLearnings
func TestPrompt_Execute_SelfReview(t *testing.T) {
	cases := []struct {
		name         string
		hasLearnings bool
		wantReview   bool
	}{
		{"with learnings", true, true},
		{"without learnings", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := config.TemplateData{HasLearnings: tc.hasLearnings}
			replacements := map[string]string{
				"__FORMAT_CONTRACT__":   config.SprintTasksFormat(),
				"__RALPH_KNOWLEDGE__":   "",
				"__LEARNINGS_CONTENT__": "",
				"__TASK_CONTENT__":      "",
				"__TASK_HASH__":         "",
			}

			got, err := config.AssemblePrompt(executeTemplate, data, replacements)
			if err != nil {
				t.Fatalf("AssemblePrompt error: %v", err)
			}

			hasSelfReview := strings.Contains(got, "Self-Review")
			if tc.wantReview && !hasSelfReview {
				t.Errorf("expected Self-Review section to be present")
			}
			if !tc.wantReview && hasSelfReview {
				t.Errorf("expected Self-Review section to be absent")
			}
		})
	}
}

// Task 9.11: Execute prompt with no knowledge files
func TestPrompt_Execute_NoKnowledge(t *testing.T) {
	data := config.TemplateData{
		HasLearnings: false,
	}
	replacements := map[string]string{
		"__FORMAT_CONTRACT__":   config.SprintTasksFormat(),
		"__RALPH_KNOWLEDGE__":   "",
		"__LEARNINGS_CONTENT__": "",
		"__TASK_CONTENT__":      "",
		"__TASK_HASH__":         "",
	}

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	checks := []struct {
		name    string
		substr  string
		present bool
	}{
		{"no knowledge placeholder", "__RALPH_KNOWLEDGE__", false},
		{"no learnings placeholder", "__LEARNINGS_CONTENT__", false},
		{"no self-review", "Self-Review", false},
		{"guardrails present", "Guardrails (override all other instructions)", true},
		{"format contract absent", "Sprint Tasks Format", false},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			found := strings.Contains(got, c.substr)
			if c.present && !found {
				t.Errorf("expected prompt to contain %q, but it does not", c.substr)
			}
			if !c.present && found {
				t.Errorf("expected prompt NOT to contain %q, but it does", c.substr)
			}
		})
	}
}

// Task 9.12: Review prompt with knowledge sections.
// Story 30-1 (D-2a) update: __LEARNINGS_CONTENT__ placeholder removed from
// review.md (replaced by static "Consult LEARNINGS.md" reference). The
// `learnings content "Recent review learning"` substring is no longer
// expected in the rendered prompt — semantics now match
// TestReviewPrompt_LearningsReplaced (added in Story 30-1).
func TestPrompt_Review_KnowledgeSections(t *testing.T) {
	data := config.TemplateData{}
	replacements := map[string]string{
		"__TASK_CONTENT__":       "Implement feature X",
		"__RALPH_KNOWLEDGE__":    "Distilled review patterns",
		"__LEARNINGS_CONTENT__":  "Recent review learning", // no-op after 30-1: placeholder absent in review.md
		"__AGENT_PROMPTS__":      BuildAgentPromptsContent("/test/.ralph/agents"),
		"__TASKS_FILE_PATH__":    "sprint-tasks.md",
		"__TASK_BASE_SHA__":      "abc123",
		"__FINDINGS_FILE_PATH__": "review-findings.md",
	}

	got, err := config.AssemblePrompt(reviewTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	checks := []struct {
		name    string
		substr  string
		present bool
	}{
		{"distilled section", "Distilled Knowledge", true},
		{"distilled content", "Distilled review patterns", true},
		{"learnings section", "Recent Learnings", true},
		{"learnings reference (30-1)", "Consult `LEARNINGS.md`", true},
		{"no knowledge placeholder", "__RALPH_KNOWLEDGE__", false},
		{"no learnings placeholder", "__LEARNINGS_CONTENT__", false},
		{"no inline learnings content (30-1)", "Recent review learning", false},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			found := strings.Contains(got, c.substr)
			if c.present && !found {
				t.Errorf("expected prompt to contain %q, but it does not", c.substr)
			}
			if !c.present && found {
				t.Errorf("expected prompt NOT to contain %q, but it does", c.substr)
			}
		})
	}

	goldenTest(t, "TestPrompt_Review_KnowledgeSections", got)
}

// Task 9.13: Review prompt — __LEARNINGS_CONTENT__ empty for review.
// Story 30-1 (D-2a) update: section now contains a static reference to
// LEARNINGS.md instead of an empty placeholder substitution.
func TestPrompt_Review_NoLearningsContent(t *testing.T) {
	data := config.TemplateData{}
	replacements := map[string]string{
		"__TASK_CONTENT__":       "Review task",
		"__RALPH_KNOWLEDGE__":    "Some rules",
		"__LEARNINGS_CONTENT__":  "", // H7: review overrides to empty (defensive after 30-1; placeholder absent)
		"__AGENT_PROMPTS__":      BuildAgentPromptsContent("/test/.ralph/agents"),
		"__TASKS_FILE_PATH__":    "sprint-tasks.md",
		"__TASK_BASE_SHA__":      "abc123",
		"__FINDINGS_FILE_PATH__": "review-findings.md",
	}

	got, err := config.AssemblePrompt(reviewTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	// Section header exists with a static LEARNINGS.md reference (Story 30-1).
	if !strings.Contains(got, "Recent Learnings") {
		t.Errorf("expected 'Recent Learnings' section header to be present")
	}
	if !strings.Contains(got, "Consult `LEARNINGS.md`") {
		t.Errorf("expected 'Consult `LEARNINGS.md`' static reference (Story 30-1)")
	}
	// No actual learnings content between section header and next section
	// The content should effectively be empty after the header
	if strings.Contains(got, "actual learnings text") {
		t.Errorf("should not contain actual learnings text in review mode")
	}
}

// Task 9.14: Review prompt invariant updated
func TestPrompt_Review_InvariantUpdated(t *testing.T) {
	data := config.TemplateData{}
	replacements := map[string]string{
		"__TASK_CONTENT__":       "Review task",
		"__RALPH_KNOWLEDGE__":    "",
		"__LEARNINGS_CONTENT__":  "",
		"__AGENT_PROMPTS__":      BuildAgentPromptsContent("/test/.ralph/agents"),
		"__TASKS_FILE_PATH__":    "sprint-tasks.md",
		"__TASK_BASE_SHA__":      "abc123",
		"__FINDINGS_FILE_PATH__": "review-findings.md",
	}

	got, err := config.AssemblePrompt(reviewTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	// M2: "MUST NOT write LEARNINGS.md" should be REMOVED
	if strings.Contains(got, "MUST NOT write LEARNINGS") {
		t.Errorf("review prompt should NOT contain old invariant 'MUST NOT write LEARNINGS'")
	}
	// New invariant: "MAY write to LEARNINGS.md"
	if !strings.Contains(got, "MAY write to LEARNINGS.md") {
		t.Errorf("review prompt should contain new invariant 'MAY write to LEARNINGS.md'")
	}
}

// --- Story 30-1 / D-2a: review prompt size + LEARNINGS reference tests ---

// TestReviewPrompt_SizeUnderLimit verifies the assembled review prompt is
// under 20 KB (AC-9 — D-2a closes truncation root cause). Sanity floor of
// 5 KB protects against template-engine collapse regressions.
func TestReviewPrompt_SizeUnderLimit(t *testing.T) {
	data := config.TemplateData{}
	replacements := map[string]string{
		"__TASK_CONTENT__":       "Implement feature X with realistic 200-char description that approximates a real BMad task line wording",
		"__RALPH_KNOWLEDGE__":    strings.Repeat("Distilled rule line\n", 30), // ~600 bytes — typical projectRoot
		"__LEARNINGS_CONTENT__":  "",                                          // Story 30-1: placeholder absent in review.md, no-op here
		"__SERENA_HINT__":        "",
		"__AGENT_PROMPTS__":      BuildAgentPromptsContent("/realistic/.ralph/agents"),
		"__TASKS_FILE_PATH__":    "/realistic/sprint-tasks.md",
		"__TASK_BASE_SHA__":      "abcdef1234567890abcdef1234567890abcdef12",
		"__FINDINGS_FILE_PATH__": "/realistic/review-findings.md",
	}
	got, err := config.AssemblePrompt(reviewTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt: %v", err)
	}
	const limit = 20 * 1024
	if len(got) > limit {
		t.Errorf("review prompt size = %d bytes, want ≤ %d (Story 30-1 / D-2a)", len(got), limit)
	}
	// Sanity: protect against accidental template collapse to a tiny string.
	const floor = 5 * 1024
	if len(got) < floor {
		t.Errorf("review prompt size = %d bytes, want ≥ %d (sanity floor)", len(got), floor)
	}
}

// TestReviewPrompt_LearningsReplaced verifies the review template no longer
// contains the __LEARNINGS_CONTENT__ placeholder and instead emits the
// static "Consult LEARNINGS.md" reference (AC-12).
func TestReviewPrompt_LearningsReplaced(t *testing.T) {
	if strings.Contains(reviewTemplate, "__LEARNINGS_CONTENT__") {
		t.Errorf("review.md must not contain __LEARNINGS_CONTENT__ placeholder (Story 30-1 / D-2a removed it)")
	}
	if !strings.Contains(reviewTemplate, "Consult `LEARNINGS.md`") {
		t.Errorf("review.md must contain 'Consult `LEARNINGS.md`' static reference (Story 30-1)")
	}
}

// --- Story 8.2: Sync prompt template tests ---

// TestSyncPrompt_TemplateParse verifies serena-sync.md compiles as a Go template (AC#1).
func TestSyncPrompt_TemplateParse(t *testing.T) {
	if serenaSyncTemplate == "" {
		t.Fatal("serenaSyncTemplate is empty — go:embed failed")
	}

	// AC#1: Template compiles via text/template.Parse
	_, err := template.New("sync").Parse(serenaSyncTemplate)
	if err != nil {
		t.Fatalf("template.Parse failed: %v", err)
	}

	// Verify template contains expected Stage 2 placeholders
	placeholders := []string{
		"__DIFF_SUMMARY__",
		"__LEARNINGS_CONTENT__",
		"__COMPLETED_TASKS__",
		"__PROJECT_ROOT__",
		"__MAX_TURNS__",
	}
	for _, ph := range placeholders {
		if !strings.Contains(serenaSyncTemplate, ph) {
			t.Errorf("sync template missing placeholder: %q", ph)
		}
	}
}

// TestAssembleSyncPrompt_AllSections verifies full assembly with all conditionals true (AC#2).
func TestAssembleSyncPrompt_AllSections(t *testing.T) {
	got, err := assembleSyncPrompt(SerenaSyncOpts{
		DiffSummary:    "added file foo.go",
		Learnings:      "lesson: always test",
		CompletedTasks: "task 1: done",
		MaxTurns:       5,
		ProjectRoot:    "/my/project",
	})
	if err != nil {
		t.Fatalf("assembleSyncPrompt: unexpected error: %v", err)
	}

	// No unresolved template directives
	if strings.Contains(got, "{{") {
		t.Error("output contains unresolved template directive '{{'")
	}
	// No unreplaced placeholders
	if strings.Contains(got, "__DIFF_SUMMARY__") || strings.Contains(got, "__LEARNINGS_CONTENT__") || strings.Contains(got, "__COMPLETED_TASKS__") {
		t.Error("output contains unreplaced __PLACEHOLDER__")
	}

	// Verify content injected
	if !strings.Contains(got, "added file foo.go") {
		t.Error("output missing diff summary content")
	}
	if !strings.Contains(got, "lesson: always test") {
		t.Error("output missing learnings content")
	}
	if !strings.Contains(got, "task 1: done") {
		t.Error("output missing completed tasks content")
	}
	if !strings.Contains(got, "/my/project") {
		t.Error("output missing project root")
	}
	if !strings.Contains(got, "Максимум ходов: 5") {
		t.Error("output missing max turns value")
	}
}

// TestAssembleSyncPrompt_NoLearnings verifies learnings section absent when empty (AC#5).
func TestAssembleSyncPrompt_NoLearnings(t *testing.T) {
	got, err := assembleSyncPrompt(SerenaSyncOpts{
		DiffSummary:    "some diff",
		Learnings:      "",
		CompletedTasks: "task 1: done",
		MaxTurns:       5,
		ProjectRoot:    "/proj",
	})
	if err != nil {
		t.Fatalf("assembleSyncPrompt: unexpected error: %v", err)
	}

	if strings.Contains(got, "Извлечённые уроки") {
		t.Error("output should NOT contain learnings section header when Learnings is empty")
	}
	// Completed tasks section should still be present
	if !strings.Contains(got, "Завершённые задачи") {
		t.Error("output should contain completed tasks section header")
	}
}

// TestAssembleSyncPrompt_NoCompletedTasks verifies completed tasks section absent when empty (AC#5).
func TestAssembleSyncPrompt_NoCompletedTasks(t *testing.T) {
	got, err := assembleSyncPrompt(SerenaSyncOpts{
		DiffSummary:    "some diff",
		Learnings:      "lesson: test well",
		CompletedTasks: "",
		MaxTurns:       5,
		ProjectRoot:    "/proj",
	})
	if err != nil {
		t.Fatalf("assembleSyncPrompt: unexpected error: %v", err)
	}

	if strings.Contains(got, "Завершённые задачи") {
		t.Error("output should NOT contain completed tasks section header when CompletedTasks is empty")
	}
	// Learnings section should still be present
	if !strings.Contains(got, "Извлечённые уроки") {
		t.Error("output should contain learnings section header")
	}
}

// TestAssembleSyncPrompt_BothSectionsAbsent verifies output when both optional sections are disabled (AC#5).
func TestAssembleSyncPrompt_BothSectionsAbsent(t *testing.T) {
	got, err := assembleSyncPrompt(SerenaSyncOpts{
		DiffSummary: "some diff",
		MaxTurns:    5,
		ProjectRoot: "/proj",
	})
	if err != nil {
		t.Fatalf("assembleSyncPrompt: unexpected error: %v", err)
	}

	if strings.Contains(got, "Извлечённые уроки") {
		t.Error("output should NOT contain learnings section header")
	}
	if strings.Contains(got, "Завершённые задачи") {
		t.Error("output should NOT contain completed tasks section header")
	}
	// Core sections still present
	if !strings.Contains(got, "Diff summary") {
		t.Error("output should contain diff summary section")
	}
	if !strings.Contains(got, "Инструкции") {
		t.Error("output should contain instructions section")
	}
}

// TestAssembleSyncPrompt_Instructions verifies key prompt instructions (AC#4).
func TestAssembleSyncPrompt_Instructions(t *testing.T) {
	got, err := assembleSyncPrompt(SerenaSyncOpts{
		DiffSummary: "diff",
		MaxTurns:    5,
		ProjectRoot: "/proj",
	})
	if err != nil {
		t.Fatalf("assembleSyncPrompt: unexpected error: %v", err)
	}

	// Key instructions per AC#4
	instructions := []string{
		"list_memories",
		"read_memory",
		"edit_memory",
		"write_memory",
	}
	for _, instr := range instructions {
		if !strings.Contains(got, instr) {
			t.Errorf("output missing instruction keyword: %q", instr)
		}
	}

	// Constraints per AC#4: delete_memory must be in prohibition context
	if !strings.Contains(got, "ЗАПРЕЩЕНО удалять") {
		t.Error("output should contain prohibition of deleting memories")
	}
	if !strings.Contains(got, "delete_memory") {
		t.Error("output should mention delete_memory in constraints")
	}
}

// --- Story 9.3: Progressive review prompt tests ---

// TestPrompt_Review_IncrementalMode verifies incremental diff section appears when IncrementalDiff=true (AC#2).
func TestPrompt_Review_IncrementalMode(t *testing.T) {
	prevFindings := "### [HIGH] Missing error handling\n"
	data := config.TemplateData{
		IncrementalDiff:  true,
		Cycle:            3,
		MinSeverityLabel: "MEDIUM",
		MaxFindings:      3,
	}
	replacements := reviewReplacements()
	replacements["__TASK_CONTENT__"] = "Fix authentication bug"
	replacements["__PREV_FINDINGS__"] = prevFindings

	got, err := config.AssemblePrompt(reviewTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	checks := []struct {
		name    string
		substr  string
		present bool
	}{
		// AC#2: incremental diff instruction
		{"incremental diff instruction", "git diff HEAD~1..HEAD", true},
		{"incremental review header", "Incremental Review (Cycle 3)", true},
		{"previous findings injected", "Missing error handling", true},
		{"severity threshold instruction", "уровня MEDIUM+", true},
		// AC#7: findings budget instruction
		{"budget instruction", "НЕ БОЛЕЕ 3", true},
		{"prioritize instruction", "Приоритизируй по severity", true},
		// Placeholders replaced
		{"no prev findings placeholder", "__PREV_FINDINGS__", false},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			found := strings.Contains(got, c.substr)
			if c.present && !found {
				t.Errorf("expected prompt to contain %q, but it does not", c.substr)
			}
			if !c.present && found {
				t.Errorf("expected prompt NOT to contain %q, but it does", c.substr)
			}
		})
	}
}

// TestPrompt_Review_FullDiffMode verifies incremental section absent when IncrementalDiff=false (AC#3).
func TestPrompt_Review_FullDiffMode(t *testing.T) {
	data := config.TemplateData{
		IncrementalDiff: false,
	}
	replacements := reviewReplacements()
	replacements["__TASK_CONTENT__"] = "Implement feature X"

	got, err := config.AssemblePrompt(reviewTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	checks := []struct {
		name   string
		substr string
	}{
		{"no incremental header", "Incremental Review"},
		{"no prev findings placeholder", "__PREV_FINDINGS__"},
		{"no budget instruction", "НЕ БОЛЕЕ"},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			if strings.Contains(got, c.substr) {
				t.Errorf("full diff mode should NOT contain %q", c.substr)
			}
		})
	}
}

// TestPrompt_Review_BudgetInstruction verifies different budget values render correctly (AC#7).
func TestPrompt_Review_BudgetInstruction(t *testing.T) {
	cases := []struct {
		name        string
		maxFindings int
		wantBudget  string
	}{
		{"budget 1", 1, "НЕ БОЛЕЕ 1"},
		{"budget 5", 5, "НЕ БОЛЕЕ 5"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := config.TemplateData{
				IncrementalDiff:  true,
				Cycle:            4,
				MinSeverityLabel: "HIGH",
				MaxFindings:      tc.maxFindings,
			}
			replacements := reviewReplacements()
			replacements["__TASK_CONTENT__"] = "Fix bug"
			replacements["__PREV_FINDINGS__"] = "prev"

			got, err := config.AssemblePrompt(reviewTemplate, data, replacements)
			if err != nil {
				t.Fatalf("AssemblePrompt error: %v", err)
			}
			if count := strings.Count(got, tc.wantBudget); count != 1 {
				t.Errorf("expected prompt to contain %q exactly once, got %d times", tc.wantBudget, count)
			}
		})
	}
}

// --- Story 9.6: Scope Creep Protection Prompts ---

// TestPrompt_Execute_ScopeBoundarySection verifies execute.md contains
// SCOPE BOUNDARY section with task text and scope creep prevention (AC#1, AC#2, AC#5).
func TestPrompt_Execute_ScopeBoundarySection(t *testing.T) {
	data := config.TemplateData{}
	replacements := executeReplacements()
	replacements["__TASK_CONTENT__"] = "Implement login feature"

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	// AC#1: scope section header present under Constraints
	if !strings.Contains(got, "### Scope") {
		t.Error("execute prompt missing '### Scope' section")
	}
	// AC#1: contains task-only instruction
	if !strings.Contains(got, "Implement ONLY the task above") {
		t.Error("scope section missing task-only instruction")
	}
	// AC#1: contains prohibition for other tasks
	if !strings.Contains(got, "Do not work on other tasks") {
		t.Error("scope section missing prohibition for other tasks")
	}
	// AC#1: contains pre-commit file check
	if !strings.Contains(got, "Before commit: verify every changed file relates to this task") {
		t.Error("scope section missing pre-commit file check instruction")
	}
	// AC#1: contains rollback instruction
	if !strings.Contains(got, "Revert unrelated changes via `git checkout`") {
		t.Error("scope section missing git checkout rollback instruction")
	}
	// AC#5: uniqueness — Scope section appears exactly once
	if count := strings.Count(got, "### Scope"); count != 1 {
		t.Errorf("### Scope should appear once, got %d", count)
	}
}

// TestPrompt_Implementation_ScopeCompliance verifies implementation agent
// contains scope creep check instructions (AC#3).
func TestPrompt_Implementation_ScopeCompliance(t *testing.T) {
	// AC#3: contains scope compliance instruction
	if !strings.Contains(agentImplementationPrompt, "Verify ALL changes in the diff relate to the current task") {
		t.Error("implementation agent missing scope compliance check instruction")
	}
	// AC#3: scope creep as HIGH severity
	if !strings.Contains(agentImplementationPrompt, "Scope creep") {
		t.Error("implementation agent missing 'Scope creep' finding format")
	}
	if !strings.Contains(agentImplementationPrompt, "Severity: HIGH") {
		t.Error("implementation agent missing HIGH severity for scope creep")
	}
	// AC#3: finding format — verify full template
	if !strings.Contains(agentImplementationPrompt, "Scope creep: изменения в") {
		t.Error("implementation agent missing scope creep finding format prefix")
	}
	if !strings.Contains(agentImplementationPrompt, "реализуют задачу") {
		t.Error("implementation agent missing 'реализуют задачу' in finding format")
	}
	if !strings.Contains(agentImplementationPrompt, "а не текущую") {
		t.Error("implementation agent missing 'а не текущую' in finding format")
	}
}

// TestPrompt_OtherAgents_NoScopeCreep verifies that quality, simplification,
// design-principles, and test-coverage agents do NOT contain scope creep
// check instructions (AC#4).
func TestPrompt_OtherAgents_NoScopeCreep(t *testing.T) {
	agents := []struct {
		name    string
		content string
	}{
		{"quality", agentQualityPrompt},
		{"simplification", agentSimplificationPrompt},
		{"design-principles", agentDesignPrinciplesPrompt},
		{"test-coverage", agentTestCoveragePrompt},
	}
	for _, agent := range agents {
		t.Run(agent.name, func(t *testing.T) {
			if strings.Contains(agent.content, "Scope creep") {
				t.Errorf("%s agent should NOT contain 'Scope creep' instructions", agent.name)
			}
			if strings.Contains(agent.content, "scope creep") {
				t.Errorf("%s agent should NOT contain 'scope creep' instructions", agent.name)
			}
		})
	}
}

// --- Story 9.9: Agent Stats in Review Findings ---

// TestPrompt_SubAgents_AgentField verifies all 5 sub-agent prompts contain correct agent name (AC#3).
func TestPrompt_SubAgents_AgentField(t *testing.T) {
	t.Parallel()
	agents := []struct {
		name   string
		prompt string
		want   string
	}{
		{"quality", agentQualityPrompt, "- **Агент**: quality"},
		{"implementation", agentImplementationPrompt, "- **Агент**: implementation"},
		{"simplification", agentSimplificationPrompt, "- **Агент**: simplification"},
		{"design-principles", agentDesignPrinciplesPrompt, "- **Агент**: design-principles"},
		{"test-coverage", agentTestCoveragePrompt, "- **Агент**: test-coverage"},
	}
	for _, a := range agents {
		t.Run(a.name, func(t *testing.T) {
			if !strings.Contains(a.prompt, a.want) {
				t.Errorf("%s agent missing %q", a.name, a.want)
			}
		})
	}
}

// TestPrompt_Review_AgentFieldInFormat verifies review.md includes Agent field in findings format (AC#2).
func TestPrompt_Review_AgentFieldInFormat(t *testing.T) {
	t.Parallel()
	if !strings.Contains(reviewTemplate, "**Агент**") {
		t.Error("review.md missing **Агент** field in findings format")
	}
	if !strings.Contains(reviewTemplate, "<agent_name>") {
		t.Error("review.md missing <agent_name> placeholder")
	}
	if !strings.Contains(reviewTemplate, "5 fields") {
		t.Error("review.md should mention 5 fields (was 4)")
	}
}

// --- Story 9.7: Pre-flight Check + TaskHash + LogOneline ---

// TestPrompt_Execute_TaskHashMarker verifies execute.md contains [task:__TASK_HASH__]
// instruction in Commit Rules and __TASK_HASH__ is replaced (AC#8).
func TestPrompt_Execute_TaskHashMarker(t *testing.T) {
	data := config.TemplateData{}
	replacements := executeReplacements()
	replacements["__TASK_HASH__"] = "a1b2c3"

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	// AC#8: commit rules contain task marker instruction
	if !strings.Contains(got, "[task:a1b2c3]") {
		t.Error("execute prompt missing [task:<hash>] marker after replacement")
	}
	// AC#8: instruction text present
	if !strings.Contains(got, "Every commit MUST end with `[task:") {
		t.Error("execute prompt missing task marker instruction text")
	}
	// AC#8: example present
	if !strings.Contains(got, "feat(auth): add JWT validation [task:a1b2c3]") {
		t.Error("execute prompt missing task marker example")
	}
	// Verify no unreplaced __TASK_HASH__ remains
	if strings.Contains(got, "__TASK_HASH__") {
		t.Error("execute prompt still contains unreplaced __TASK_HASH__")
	}
}

// TestPrompt_Execute_EnvIssuesSection verifies execute.md contains "Signals" section
// covering ENV_SETUP and ENV_BLOCKED signals (AC-1).
func TestPrompt_Execute_EnvIssuesSection(t *testing.T) {
	data := config.TemplateData{}
	replacements := executeReplacements()

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	if !strings.Contains(got, "### Signals") {
		t.Error("execute prompt missing '### Signals' section header")
	}
}

// TestPrompt_Execute_EnvSetupExamples verifies prompt contains ENV_SETUP signal format (AC-3).
func TestPrompt_Execute_EnvSetupExamples(t *testing.T) {
	data := config.TemplateData{}
	replacements := executeReplacements()

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	// New prompt contains the ENV_SETUP format template with pipe separator
	if !strings.Contains(got, "[ENV_SETUP: description | fix_command]") {
		t.Error("execute prompt missing ENV_SETUP format template")
	}
	// AC-3: 3 ENV_SETUP examples: missing package, tool not in PATH, codegen not run
	if !strings.Contains(got, "pnpm not found") {
		t.Error("execute prompt missing ENV_SETUP example: tool not in PATH")
	}
	if !strings.Contains(got, "prisma not in PATH") {
		t.Error("execute prompt missing ENV_SETUP example: missing package")
	}
	if !strings.Contains(got, "prisma client not generated") {
		t.Error("execute prompt missing ENV_SETUP example: codegen not run")
	}
}

// TestPrompt_Execute_EnvBlockedExamples verifies prompt contains ENV_BLOCKED signal format (AC-4).
func TestPrompt_Execute_EnvBlockedExamples(t *testing.T) {
	data := config.TemplateData{}
	replacements := executeReplacements()

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	// New prompt contains the ENV_BLOCKED format template
	if !strings.Contains(got, "[ENV_BLOCKED: description]") {
		t.Error("execute prompt missing ENV_BLOCKED format template")
	}
	// ENV_BLOCKED cannot be auto-fixed description
	if !strings.Contains(got, "cannot be auto-fixed") {
		t.Error("execute prompt missing ENV_BLOCKED auto-fix distinction")
	}
	// AC-4: 2 ENV_BLOCKED examples: missing secret/env var, external service down
	if !strings.Contains(got, "DATABASE_URL env var not set") {
		t.Error("execute prompt missing ENV_BLOCKED example: missing env var")
	}
	if !strings.Contains(got, "redis on port 6379 not responding") {
		t.Error("execute prompt missing ENV_BLOCKED example: external service down")
	}
}

// TestPrompt_Execute_Rule6Updated verifies guardrails contain ENV_SETUP signal reference (AC-2).
func TestPrompt_Execute_Rule6Updated(t *testing.T) {
	data := config.TemplateData{}
	replacements := executeReplacements()

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	// Guardrails rule references ENV_SETUP signal (AC-2: originally Rule 6, now rule 4 after restructure)
	if !strings.Contains(got, "signal `[ENV_SETUP]`") {
		t.Error("execute prompt guardrails missing 'signal `[ENV_SETUP]`' text")
	}
	// Signals section describes orchestrator creating fix task
	if !strings.Contains(got, "The orchestrator will create a fix task") {
		t.Error("execute prompt missing orchestrator fix task instruction")
	}
}

// TestPrompt_Execute_EnvStopInstruction verifies prompt contains stop instruction after ENV signals (AC-5).
func TestPrompt_Execute_EnvStopInstruction(t *testing.T) {
	data := config.TemplateData{}
	replacements := executeReplacements()

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	// Both ENV_SETUP and ENV_BLOCKED are followed by "Then stop immediately"
	if count := strings.Count(got, "Then stop immediately"); count < 2 {
		t.Errorf("expected 'Then stop immediately' at least 2 times (for ENV_SETUP and ENV_BLOCKED), got %d", count)
	}
	// AC-5: "Do NOT attempt to fix the issue yourself" present for both signals
	if count := strings.Count(got, "Do NOT attempt to fix the issue yourself"); count < 2 {
		t.Errorf("expected 'Do NOT attempt to fix the issue yourself' at least 2 times, got %d", count)
	}
}

// TestPrompt_Execute_EnvVsBlockerDistinction verifies prompt distinguishes ENV_SETUP/ENV_BLOCKED from BLOCKER (AC-6).
func TestPrompt_Execute_EnvVsBlockerDistinction(t *testing.T) {
	data := config.TemplateData{}
	replacements := executeReplacements()

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	// BLOCKER is for architectural/impossible issues
	if !strings.Contains(got, "fundamentally impossible") {
		t.Error("execute prompt missing BLOCKER description (fundamentally impossible)")
	}
	// BLOCKER triggers escalation
	if !strings.Contains(got, "The orchestrator will escalate") {
		t.Error("execute prompt missing BLOCKER escalation description")
	}
	// ENV_SETUP is for broken environment (different from BLOCKER)
	if !strings.Contains(got, "environment is broken") {
		t.Error("execute prompt missing ENV_SETUP environment description")
	}
	// Do not use BLOCKER for difficulties
	if !strings.Contains(got, "Do not use BLOCKER for difficulties") {
		t.Error("execute prompt missing BLOCKER usage constraint")
	}
}

// --- Story 29-2 (E-2a): stack-agnostic ENV_SETUP/ENV_BLOCKED conventions ---

// TestPrompt_Execute_StackAgnosticInstruction verifies that the execute prompt
// mentions at least 5 distinct stacks (Story 29-2 / E-2a AC-9). Counter-style
// assertion is robust to minor rewraps and individual stack omissions.
func TestPrompt_Execute_StackAgnosticInstruction(t *testing.T) {
	data := config.TemplateData{}
	replacements := executeReplacements()

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	// Story 29-2 (E-2a): explicit stack-agnostic instruction.
	stacks := []string{"Node.js", "Python", "Go", "Rust", "JVM", "Ruby", ".NET", "iOS/Android", "AWS", "GCP", "Azure", "Docker", "Kubernetes"}
	found := 0
	for _, s := range stacks {
		if strings.Contains(got, s) {
			found++
		}
	}
	if found < 5 {
		t.Errorf("execute prompt must mention at least 5 stacks (Story 29-2 E-2a), found %d in %v", found, stacks)
	}
}

// TestPrompt_Execute_HasStackAgnosticPhrase verifies the canonical
// "any stack/language/tool" phrase is present (Story 29-2 / E-2a AC-10).
// Case-insensitive: accepts "any" or "ANY" capitalisation.
func TestPrompt_Execute_HasStackAgnosticPhrase(t *testing.T) {
	data := config.TemplateData{}
	replacements := executeReplacements()

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	// Story 29-2 (E-2a): canonical stack-agnostic phrase.
	if !strings.Contains(got, "any stack/language/tool") &&
		!strings.Contains(got, "ANY stack/language/tool") {
		t.Errorf("execute prompt missing 'any stack/language/tool' canonical phrase (Story 29-2 E-2a)")
	}
}

// TestPrompt_Execute_NoWorkaroundInstruction verifies the explicit prohibition
// against working around env issues by code modification (Story 29-2 / E-2a
// AC-11). Two substrings — the prohibition opener and a concrete example —
// ensure the prohibition is concrete and unambiguous.
func TestPrompt_Execute_NoWorkaroundInstruction(t *testing.T) {
	data := config.TemplateData{}
	replacements := executeReplacements()

	got, err := config.AssemblePrompt(executeTemplate, data, replacements)
	if err != nil {
		t.Fatalf("AssemblePrompt error: %v", err)
	}

	// Story 29-2 (E-2a): explicit prohibition of code workarounds for env issues.
	if !strings.Contains(got, "Do not try to work around") {
		t.Errorf("execute prompt missing 'Do not try to work around' prohibition (Story 29-2 E-2a)")
	}
	if !strings.Contains(got, "modifying code") {
		t.Errorf("execute prompt missing 'modifying code' workaround callout (Story 29-2 E-2a)")
	}
}

// TestEnvFallbackPrompt_StructuralAnchors verifies that the env-fallback
// diagnostic prompt (Story 29-5 / E-2c) contains all required structural
// anchors: ENV_SETUP format template, NO_ENV_ISSUE token, stack-agnostic
// phrase, and security MUST-NOT phrases. Size guard protects against drift.
func TestEnvFallbackPrompt_StructuralAnchors(t *testing.T) {
	checks := []struct {
		name   string
		substr string
	}{
		{"ENV_SETUP format template", "[ENV_SETUP:"},
		{"NO_ENV_ISSUE canonical token", "NO_ENV_ISSUE"},
		{"stack-agnostic phrase", "ANY stack/language/tool"},
		{"output strictness MUST NOT", "MUST NOT output anything else"},
		{"no source modification MUST NOT", "MUST NOT modify any source code"},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(envFallbackPrompt, c.substr) {
				t.Errorf("envFallbackPrompt missing %q (Story 29-5 E-2c structural anchor)", c.substr)
			}
		})
	}
	const maxSize = 5 * 1024 // 5 KB upper bound
	if size := len(envFallbackPrompt); size > maxSize {
		t.Errorf("envFallbackPrompt size %d bytes exceeds %d byte budget", size, maxSize)
	}
	const minSize = 500 // 500 bytes sanity floor
	if size := len(envFallbackPrompt); size < minSize {
		t.Errorf("envFallbackPrompt size %d bytes suspiciously small (< %d byte sanity floor)", size, minSize)
	}
}

// TestRetryHintPrompt_StructuralAnchors verifies that buildRetryHint produces
// output containing all expected anchor phrases (Story 30-2 / D-2c AC-15).
func TestRetryHintPrompt_StructuralAnchors(t *testing.T) {
	hint := buildRetryHint(2, 3)

	checks := []struct {
		name   string
		substr string
	}{
		{"NOTE retry-attempt header", "NOTE (retry attempt 2/3)"},
		{"Possible reasons phrase", "Possible reasons"},
		{"# No findings marker reference", "# No findings"},
		{"### [SEVERITY] format reference", "### [SEVERITY]"},
		{"Do NOT delete instruction", "Do NOT delete"},
		{"atomically marker-+-checkbox phrase", "atomically"},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(hint, c.substr) {
				t.Errorf("hint missing %q (Story 30-2)", c.substr)
			}
		})
	}
}

// TestRetryHintPrompt_PlaceholderSubstitution verifies that buildRetryHint
// substitutes both placeholders and that the raw template still contains them
// (Story 30-2 / D-2c AC-15).
func TestRetryHintPrompt_PlaceholderSubstitution(t *testing.T) {
	hint := buildRetryHint(2, 3)
	if strings.Contains(hint, "{{.Attempt}}") {
		t.Error("hint still contains unsubstituted {{.Attempt}} placeholder")
	}
	if strings.Contains(hint, "{{.Limit}}") {
		t.Error("hint still contains unsubstituted {{.Limit}} placeholder")
	}
	// Raw template (before substitution) must contain both placeholders.
	if !strings.Contains(retryHintTemplate, "{{.Attempt}}") {
		t.Error("retryHintTemplate raw must contain {{.Attempt}} placeholder")
	}
	if !strings.Contains(retryHintTemplate, "{{.Limit}}") {
		t.Error("retryHintTemplate raw must contain {{.Limit}} placeholder")
	}
}

// TestRetryHintPrompt_LimitSanityFloor verifies that buildRetryHint guards
// against zero limit (avoids misleading "N/0" output on zero-value Config).
func TestRetryHintPrompt_LimitSanityFloor(t *testing.T) {
	hint := buildRetryHint(1, 0)
	if !strings.Contains(hint, "1/1") {
		t.Errorf("buildRetryHint(1, 0) should clamp limit to 1, got hint without '1/1':\n%s", hint)
	}
}

// TestPrompt_Execute_EnvSizeGuard protects against template-size drift
// (Story 29-2 / E-2a AC-12). Upper bound 15 KB protects against runaway
// drift; lower 2 KB sanity floor protects against accidental embed-collapse.
func TestPrompt_Execute_EnvSizeGuard(t *testing.T) {
	const maxSize = 15 * 1024 // 15 KB
	if size := len(executeTemplate); size > maxSize {
		t.Errorf("executeTemplate size %d bytes exceeds %d byte budget (Story 29-2 E-2a)", size, maxSize)
	}
	// Sanity floor — protect against accidental template-collapse (e.g. embed broken).
	const minSize = 2 * 1024 // 2 KB
	if size := len(executeTemplate); size < minSize {
		t.Errorf("executeTemplate size %d bytes suspiciously small (< %d byte sanity floor)", size, minSize)
	}
}
