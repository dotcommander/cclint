package lint

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dotcommander/cclint/internal/baseline"
	"github.com/dotcommander/cclint/internal/config"
	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
	"github.com/dotcommander/cclint/internal/publication"
	"github.com/stretchr/testify/require"
)

type recordingComponentLinter struct {
	fileType discovery.FileType
	typeName string
	issues   []cue.ValidationError
	contexts *[]*LinterContext
}

func (l *recordingComponentLinter) Type() string                 { return l.typeName }
func (l *recordingComponentLinter) FileType() discovery.FileType { return l.fileType }
func (l *recordingComponentLinter) ParseContent(string) (map[string]any, string, error) {
	return map[string]any{}, "", nil
}
func (l *recordingComponentLinter) ValidateCUE(*cue.Validator, map[string]any) ([]cue.ValidationError, error) {
	return nil, nil
}
func (l *recordingComponentLinter) ValidateSpecific(_ map[string]any, filePath, _ string) []cue.ValidationError {
	issues := make([]cue.ValidationError, len(l.issues))
	copy(issues, l.issues)
	for i := range issues {
		if issues[i].File == "" {
			issues[i].File = filePath
		}
	}
	return issues
}
func (l *recordingComponentLinter) PostProcessBatch(ctx *LinterContext, _ *LintSummary) {
	if l.contexts != nil {
		*l.contexts = append(*l.contexts, ctx)
	}
}

func writeComponentFile(t *testing.T, root string, fileType discovery.FileType) {
	t.Helper()
	var rel string
	switch fileType {
	case discovery.FileTypeAgent:
		rel = ".claude/agents/test.md"
	case discovery.FileTypeCommand:
		rel = ".claude/commands/test.md"
	default:
		t.Fatalf("unsupported fixture type %s", fileType)
	}
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("fixture"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fakeEntry(fileType discovery.FileType, name string, issues []cue.ValidationError, contexts *[]*LinterContext, roots *[]string) LinterEntry {
	return LinterEntry{
		FileType: fileType,
		Name:     name,
		New: func(rootPath string) ComponentLinter {
			if roots != nil {
				*roots = append(*roots, rootPath)
			}
			return &recordingComponentLinter{fileType: fileType, typeName: name, issues: issues, contexts: contexts}
		},
	}
}

func TestRegistryOrderAndDefaults(t *testing.T) {
	wantRegistry := []struct {
		fileType  discovery.FileType
		name      string
		isDefault bool
	}{
		{discovery.FileTypeAgent, "agents", true},
		{discovery.FileTypeCommand, "commands", true},
		{discovery.FileTypeSkill, "skills", true},
		{discovery.FileTypeSettings, "settings", true},
		{discovery.FileTypeContext, "context", false},
		{discovery.FileTypeRule, "rules", true},
		{discovery.FileTypeOutputStyle, "output-styles", true},
		{discovery.FileTypePlugin, "plugins", true},
	}
	if len(linterRegistry) != len(wantRegistry) {
		t.Fatalf("registry length = %d, want %d", len(linterRegistry), len(wantRegistry))
	}
	for i, want := range wantRegistry {
		got := linterRegistry[i]
		if got.FileType != want.fileType || got.Name != want.name || got.Default != want.isDefault || got.New == nil {
			t.Errorf("registry[%d] = {%s %q %v}, want {%s %q %v}", i, got.FileType, got.Name, got.Default, want.fileType, want.name, want.isDefault)
		}
		lookedUp, ok := LinterForType(want.fileType)
		if !ok || lookedUp.Name != want.name {
			t.Errorf("LinterForType(%s) = {%q, %v}, want %q", want.fileType, lookedUp.Name, ok, want.name)
		}
	}
	if _, ok := LinterForType(discovery.FileTypeUnknown); ok {
		t.Error("LinterForType(unknown) unexpectedly succeeded")
	}

	wantDefaults := []string{"agents", "commands", "skills", "settings", "rules", "output-styles", "plugins"}
	defaults := DefaultLinters()
	if len(defaults) != len(wantDefaults) {
		t.Fatalf("default length = %d, want %d", len(defaults), len(wantDefaults))
	}
	for i, want := range wantDefaults {
		if defaults[i].Name != want {
			t.Errorf("defaults[%d].Name = %q, want %q", i, defaults[i].Name, want)
		}
	}
}

func TestRegistryPluginFactoryReceivesRoot(t *testing.T) {
	entry, ok := LinterForType(discovery.FileTypePlugin)
	if !ok {
		t.Fatal("plugin registry entry missing")
	}
	linter, ok := entry.New("/explicit/root").(*PluginLinter)
	if !ok {
		t.Fatalf("plugin factory returned %T", entry.New("/explicit/root"))
	}
	if linter.RootPath != "/explicit/root" {
		t.Errorf("plugin root = %q, want /explicit/root", linter.RootPath)
	}
}

func TestNewOrchestratorAndWithLinters(t *testing.T) {
	cfg := &config.Config{Rules: config.RulesConfig{Strict: true}, Root: t.TempDir(), Quiet: true}
	orch := NewOrchestrator(cfg, OrchestratorConfig{BaselinePath: ".cclintbaseline.json"})
	if orch.cfg != cfg || len(orch.linters) != len(DefaultLinters()) {
		t.Fatal("NewOrchestrator did not retain config and defaults")
	}
	custom := []LinterEntry{fakeEntry(discovery.FileTypeAgent, "custom", nil, nil, nil)}
	if got := orch.WithLinters(custom); got != orch || len(orch.linters) != 1 || orch.linters[0].Name != "custom" {
		t.Fatal("WithLinters did not replace linters and return the orchestrator")
	}
}

func TestRunSharesContextAndPropagatesResolvedRoot(t *testing.T) {
	root := t.TempDir()
	writeComponentFile(t, root, discovery.FileTypeAgent)
	writeComponentFile(t, root, discovery.FileTypeCommand)

	var contexts []*LinterContext
	var roots []string
	linters := []LinterEntry{
		fakeEntry(discovery.FileTypeAgent, "agents", nil, &contexts, &roots),
		fakeEntry(discovery.FileTypeCommand, "commands", nil, &contexts, &roots),
	}
	orch := NewOrchestrator(&config.Config{Rules: config.RulesConfig{Strict: true}, Root: root, Quiet: true}, OrchestratorConfig{BaselinePath: ".cclintbaseline.json"}).WithLinters(linters)
	result, err := orch.Run()
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.TotalFiles != 2 || len(result.Summaries) != 2 {
		t.Fatalf("Run totals = %d files, %d summaries; want 2, 2", result.TotalFiles, len(result.Summaries))
	}
	if len(contexts) != 2 || contexts[0] != contexts[1] {
		t.Fatalf("batch contexts = %#v, want the same context twice", contexts)
	}
	for _, got := range roots {
		if got != root {
			t.Errorf("factory root = %q, want %q", got, root)
		}
	}
}

func TestRunSelectedSubset(t *testing.T) {
	root := t.TempDir()
	writeComponentFile(t, root, discovery.FileTypeAgent)
	writeComponentFile(t, root, discovery.FileTypeCommand)
	var commandCalls int
	var contexts []*LinterContext
	command := fakeEntry(discovery.FileTypeCommand, "commands", nil, nil, nil)
	command.New = func(string) ComponentLinter {
		commandCalls++
		return &recordingComponentLinter{fileType: discovery.FileTypeCommand, typeName: "commands", contexts: &contexts}
	}

	orch := NewOrchestrator(&config.Config{Rules: config.RulesConfig{Strict: true}, Root: root, Quiet: true}, OrchestratorConfig{}).WithLinters([]LinterEntry{command})
	result, err := orch.Run()
	if err != nil {
		t.Fatal(err)
	}
	if commandCalls != 1 || result.TotalFiles != 1 || len(result.Summaries) != 1 || result.Summaries[0].ComponentType != "commands" {
		t.Fatalf("subset calls command=%d, files=%d summaries=%d", commandCalls, result.TotalFiles, len(result.Summaries))
	}
	if len(contexts) != 1 || len(contexts[0].Files) != 2 {
		t.Fatalf("reference dependencies missing from subset context: %+v", contexts)
	}
}

func TestRunAggregatesAndSkipsEmptySummaries(t *testing.T) {
	root := t.TempDir()
	writeComponentFile(t, root, discovery.FileTypeAgent)
	issues := []cue.ValidationError{
		{Message: "error", Severity: cue.SeverityError},
		{Message: "warning", Severity: cue.SeverityWarning},
		{Message: "suggestion", Severity: cue.SeveritySuggestion},
	}
	linters := []LinterEntry{
		fakeEntry(discovery.FileTypeAgent, "agents", issues, nil, nil),
		fakeEntry(discovery.FileTypeCommand, "commands", nil, nil, nil),
	}
	result, err := NewOrchestrator(&config.Config{Rules: config.RulesConfig{Strict: true}, Root: root, Quiet: true}, OrchestratorConfig{}).WithLinters(linters).Run()
	if err != nil {
		t.Fatal(err)
	}
	if result.TotalFiles != 1 || result.TotalErrors != 1 || result.TotalWarnings != 1 || result.TotalSuggestions != 1 || !result.HasErrors {
		t.Fatalf("unexpected totals: %+v", result)
	}
	if len(result.Summaries) != 1 || result.Summaries[0].ComponentType != "agents" {
		t.Fatalf("summaries = %+v, want only agents", result.Summaries)
	}
}

func TestRunEmptySelectionDoesNotInitializeContext(t *testing.T) {
	result, err := NewOrchestrator(&config.Config{Rules: config.RulesConfig{Strict: true}, Root: t.TempDir(), Quiet: true}, OrchestratorConfig{}).WithLinters(nil).Run()
	if err != nil {
		t.Fatalf("empty run error = %v", err)
	}
	if result.TotalFiles != 0 || len(result.Summaries) != 0 {
		t.Fatalf("empty run result = %+v", result)
	}
}

func TestResolveBaselinePath(t *testing.T) {
	root := t.TempDir()
	tests := []struct{ path, want string }{
		{filepath.Join(root, "absolute.json"), filepath.Join(root, "absolute.json")},
		{"relative.json", filepath.Join(root, "relative.json")},
	}
	for _, tt := range tests {
		orch := NewOrchestrator(&config.Config{Rules: config.RulesConfig{Strict: true}, Root: root}, OrchestratorConfig{BaselinePath: tt.path})
		if got := orch.resolveBaselinePath(); got != tt.want {
			t.Errorf("resolveBaselinePath(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}

func TestLoadAndSaveBaseline(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "baseline.json")
	orch := NewOrchestrator(&config.Config{Rules: config.RulesConfig{Strict: true}, Root: root, Quiet: true}, OrchestratorConfig{UseBaseline: true, BaselinePath: path})
	if got, err := orch.loadBaseline(path); err != nil || got != nil {
		t.Fatalf("missing baseline = (%v, %v), want (nil, nil)", got, err)
	}
	issues := []cue.ValidationError{{File: ".claude/agents/test.md", Message: "known", Severity: cue.SeverityError, Source: "test"}}
	base, err := publication.Bind(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(orch.saveBoundBaseline(issues, path, base), base.Close()); err != nil {
		t.Fatal(err)
	}
	got, err := orch.loadBaseline(path)
	if err != nil || got == nil || len(got.Fingerprints) != 1 {
		t.Fatalf("loaded baseline = (%v, %v)", got, err)
	}
}

func TestRunCreatesBaseline(t *testing.T) {
	root := t.TempDir()
	writeComponentFile(t, root, discovery.FileTypeAgent)
	path := filepath.Join(root, "baseline.json")
	issues := []cue.ValidationError{{Message: "new", Severity: cue.SeverityError, Source: "test"}}
	orch := NewOrchestrator(&config.Config{Rules: config.RulesConfig{Strict: true}, Root: root, Quiet: true}, OrchestratorConfig{CreateBaseline: true, BaselinePath: path}).WithLinters([]LinterEntry{
		fakeEntry(discovery.FileTypeAgent, "agents", issues, nil, nil),
	})
	result, err := orch.Run()
	if err != nil {
		t.Fatal(err)
	}
	if result.HasErrors {
		t.Error("baseline creation must clear HasErrors")
	}
	loaded, err := baseline.LoadBaseline(path)
	if err != nil || len(loaded.Fingerprints) != 1 {
		t.Fatalf("created baseline = (%v, %v)", loaded, err)
	}
}

func TestRunFiltersBaseline(t *testing.T) {
	root := t.TempDir()
	writeComponentFile(t, root, discovery.FileTypeAgent)
	path := filepath.Join(root, "baseline.json")
	known := cue.ValidationError{File: ".claude/agents/test.md", Message: "known", Severity: cue.SeverityError, Source: "test"}
	b := baseline.CreateBaseline([]cue.ValidationError{known})
	b.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := b.SaveBaseline(path); err != nil {
		t.Fatal(err)
	}
	issues := []cue.ValidationError{
		{Message: "known", Severity: cue.SeverityError, Source: "test"},
		{Message: "new", Severity: cue.SeverityError, Source: "test"},
	}
	orch := NewOrchestrator(&config.Config{Rules: config.RulesConfig{Strict: true}, Root: root, Quiet: true}, OrchestratorConfig{UseBaseline: true, BaselinePath: path}).WithLinters([]LinterEntry{
		fakeEntry(discovery.FileTypeAgent, "agents", issues, nil, nil),
	})
	result, err := orch.Run()
	if err != nil {
		t.Fatal(err)
	}
	if result.BaselineIgnored != 1 || result.TotalErrors != 1 || !result.HasErrors {
		t.Fatalf("filtered result = %+v", result)
	}
}

func TestFullLintRejectsMalformedBaselineAndCanRecreateIt(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "baseline.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Root: root, Quiet: true}
	opts := OrchestratorConfig{BaselinePath: path, UseBaseline: true}
	if _, err := NewOrchestrator(cfg, opts).Run(); err == nil {
		t.Fatal("quiet lint accepted malformed baseline")
	}
	opts.CreateBaseline = true
	if _, err := NewOrchestrator(cfg, opts).Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := baseline.LoadBaseline(path); err != nil {
		t.Fatal(err)
	}
}

// TestRetainedBudgetAcrossRoots includes previously retained source in the same invocation.
func TestRetainedBudgetAcrossRoots(t *testing.T) {
	for _, tc := range []struct {
		name      string
		limit     int64
		wantError bool
	}{
		{"exact", 4, false}, {"one_byte_over", 3, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first, second := t.TempDir(), t.TempDir()
			for _, root := range []string{first, second} {
				if err := os.WriteFile(filepath.Join(root, "settings.json"), []byte("{}"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			budget := discovery.NewSourceBudget(tc.limit)
			inputs := &runInputs{budget: budget}
			if _, err := NewLinterContextWithOptions(first, LinterOptions{Quiet: true, SkipSchemaValidation: true, inputs: inputs, requiredTypes: map[discovery.FileType]bool{discovery.FileTypeSettings: true}}); err != nil {
				t.Fatal(err)
			}
			entry, _ := LinterForType(discovery.FileTypeSettings)
			orch := NewOrchestrator(&config.Config{Root: second, Quiet: true, Rules: config.RulesConfig{Strict: true}}, OrchestratorConfig{}).WithLinters([]LinterEntry{entry})
			_, err := orch.RunWithSelection(&LintSummary{inputs: inputs}, nil, false)
			if errors.Is(err, discovery.ErrSourceBudget) != tc.wantError {
				t.Fatalf("RunWithSelection error = %v, want budget error %v", err, tc.wantError)
			}
			want := int64(4)
			if tc.wantError {
				want = 2
			}
			if got := budget.RetainedBytes(); got != want {
				t.Fatalf("retained = %d, want %d", got, want)
			}
		})
	}
}

func TestSettingsLargeRuleWorkload(t *testing.T) {
	if os.Getenv("CCLINT_LARGE_RULES") != "1" {
		t.Skip("set CCLINT_LARGE_RULES=1 to run large workload")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "settings.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	rules := filepath.Join(root, ".claude", "rules")
	if err := os.MkdirAll(rules, 0o700); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(rules, "000.md")
	if err := os.WriteFile(first, []byte(strings.Repeat("x", 8<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < 512; i++ {
		if err := os.Link(first, filepath.Join(rules, fmt.Sprintf("%03d.md", i))); err != nil {
			t.Fatal(err)
		}
	}
	budget := discovery.NewSourceBudget(discovery.DefaultSourceLimit)
	entry, _ := LinterForType(discovery.FileTypeSettings)
	orch := NewOrchestrator(&config.Config{Root: root, Quiet: true, Rules: config.RulesConfig{Strict: true}}, OrchestratorConfig{}).WithLinters([]LinterEntry{entry})
	result, err := orch.RunWithSelection(&LintSummary{inputs: &runInputs{budget: budget}}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("retained source bytes: %d", budget.RetainedBytes())
	if got := budget.RetainedBytes(); got != 2 {
		t.Fatalf("retained = %d, want 2 settings bytes and zero rule bytes", got)
	}
	var messages []string
	for _, summary := range result.Summaries {
		for _, issue := range CollectAllIssues(summary) {
			if strings.HasPrefix(issue.Message, "Always-loaded memory (") {
				messages = append(messages, issue.Message)
			}
		}
	}
	want := formatSizeWarning(512*(8<<20), 0, CombinedMemorySizeWarningKB*1024)
	if len(messages) != 1 || messages[0] != want {
		t.Fatalf("memory warnings = %q, want %q", messages, want)
	}
}

func TestGitSkillScopeIsInvocationLocal(t *testing.T) {
	root := t.TempDir()
	const ref = "skills/router/references/routes.md"
	const skill = "skills/router/SKILL.md"
	writeSelectionFile(t, root, skill, "---\nname: router\ndescription: Use this skill when routing a request to a reviewer.\n---\n[Routes](references/routes.md)\n")
	writeSelectionFile(t, root, ref, "Original\n")
	writeSelectionFile(t, root, "agents/other.md", "---\nunclosed")
	writeSelectionFile(t, root, "CLAUDE.local.md", "Local notes")
	orch := NewOrchestrator(&config.Config{Root: root, Quiet: true}, OrchestratorConfig{})

	check := func(result *Result, agent, memory, missing bool) {
		t.Helper()
		files := map[string]bool{}
		var messages []string
		for _, summary := range result.Summaries {
			for _, r := range summary.Results {
				files[r.File] = true
			}
			for _, issue := range CollectAllIssues(summary) {
				messages = append(messages, issue.Message)
			}
		}
		require.True(t, files[skill])
		require.Equal(t, agent, files["agents/other.md"])
		require.Equal(t, memory, files["CLAUDE.local.md"])
		require.Equal(t, missing, strings.Contains(strings.Join(messages, "\n"), "references/routes.md is mentioned but does not exist"))
	}

	restricted, err := orch.RunWithSelection(nil, map[string]bool{ref: true}, true)
	require.NoError(t, err)
	check(restricted, false, false, true)

	full, err := orch.Run()
	require.NoError(t, err)
	check(full, true, true, false)

	entry, _ := LinterForType(discovery.FileTypeSkill)
	ordinary, err := orch.WithLinters([]LinterEntry{entry}).Run()
	require.NoError(t, err)
	check(ordinary, false, true, false)
}
