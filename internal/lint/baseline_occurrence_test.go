package lint

import (
	"path/filepath"
	"testing"

	"github.com/dotcommander/cclint/internal/baseline"
	"github.com/dotcommander/cclint/internal/config"
	"github.com/dotcommander/cclint/internal/cue"
)

func TestBaselineBudgetSpansSummaries(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "baseline.json")
	cfg := &config.Config{Root: root}
	cfg.Rules.Strict = true
	o := NewOrchestrator(cfg, OrchestratorConfig{UseBaseline: true, BaselinePath: path})
	issue := cue.ValidationError{File: "settings.json", Message: "same finding"}
	if err := baseline.CreateBaseline([]cue.ValidationError{issue, issue, issue, issue}).SaveBaseline(path); err != nil {
		t.Fatal(err)
	}
	summary := func() *LintSummary {
		return &LintSummary{Results: []LintResult{{
			File:   issue.File,
			Errors: []cue.ValidationError{issue}, Warnings: []cue.ValidationError{issue}, Suggestions: []cue.ValidationError{issue},
		}}}
	}
	first, second := summary(), summary()
	result, err := o.finish(&Result{}, LinterOptions{}.inputsOrDefault(), []*LintSummary{first, second})
	if err != nil {
		t.Fatal(err)
	}
	defer result.Close()
	if result.BaselineIgnored != 4 || result.ErrorsIgnored != 2 || result.WarningsIgnored != 1 || result.SuggestionsIgnored != 1 ||
		result.HasErrors || result.TotalErrors != 0 || result.TotalWarnings != 1 || result.TotalSuggestions != 1 {
		t.Fatalf("incorrect ignored or remaining totals: %+v", result)
	}
	if first.TotalWarnings != 0 || first.TotalSuggestions != 0 || second.TotalWarnings != 1 || second.TotalSuggestions != 1 {
		t.Fatalf("unexpected filtering order: first %+v, second %+v", first, second)
	}
}
