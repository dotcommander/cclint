// Package lint provides the core linting orchestration logic.
package lint

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/dotcommander/cclint/internal/baseline"
	"github.com/dotcommander/cclint/internal/config"
	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
	"github.com/dotcommander/cclint/internal/publication"
)

// OrchestratorConfig holds configuration for the lint orchestrator.
type OrchestratorConfig struct {
	UseBaseline    bool
	CreateBaseline bool
	BaselinePath   string
}

// Orchestrator coordinates the linting process across all component types.
type Orchestrator struct {
	cfg     *config.Config
	opts    OrchestratorConfig
	linters []LinterEntry
}

// NewOrchestrator creates a new lint orchestrator.
func NewOrchestrator(cfg *config.Config, opts OrchestratorConfig) *Orchestrator {
	return &Orchestrator{
		cfg:     cfg,
		opts:    opts,
		linters: DefaultLinters(),
	}
}

// WithLinters allows customizing which linters to run.
func (o *Orchestrator) WithLinters(linters []LinterEntry) *Orchestrator {
	o.linters = linters
	return o
}

// Result holds the outcome of a lint run.
type Result struct {
	// Report belongs to the caller until Close, including on formatting errors.
	Report             *publication.Destination
	StartTime          time.Time
	TotalFiles         int
	TotalErrors        int
	TotalWarnings      int
	TotalSuggestions   int
	HasErrors          bool
	BaselineIgnored    int
	ErrorsIgnored      int
	WarningsIgnored    int
	SuggestionsIgnored int
	Summaries          []*LintSummary
}

func (r *Result) Close() error {
	if r == nil || r.Report == nil {
		return nil
	}
	d := r.Report
	r.Report = nil
	return d.Close()
}

// Run executes the full lint workflow.
func (o *Orchestrator) Run() (*Result, error) {
	return o.RunWithSelection(nil, nil, false)
}

// RunWithSelection widens a Git selection for reference changes or deletions, retaining files
// outside the default batches and explicitly overridden types.
func (o Orchestrator) RunWithSelection(selected *LintSummary, deletedReferences map[string]bool, skillsOnly bool) (*Result, error) {
	if skillsOnly {
		entry, _ := LinterForType(discovery.FileTypeSkill)
		o.linters = []LinterEntry{entry}
	}
	result := &Result{StartTime: time.Now()}
	var inputs *runInputs
	if selected != nil {
		// A richer batch result can replace a selection, but it cannot repair a
		// failed request or make its input safe to overwrite.
		if selected.operationalErr != nil {
			return nil, selected.operationalErr
		}
		inputs = selected.inputs
	}
	opts := LinterOptions{
		Quiet: o.cfg.Quiet, Verbose: o.cfg.Verbose, NoCycleCheck: o.cfg.NoCycleCheck,
		DeletedReferences: deletedReferences, Exclude: o.cfg.Exclude, FollowSymlinks: o.cfg.FollowSymlinks,
		Parallel: o.cfg.Parallel, Concurrency: o.cfg.Concurrency,
		SkipSchemaValidation: !o.cfg.Schemas.Enabled, SchemaExtensions: o.cfg.Schemas.Extensions,
		requiredTypes: requiredTypes(o.linters), inputs: inputs,
	}
	opts.inputs = opts.inputsOrDefault()
	summaries, err := o.runAllLinters(opts, selected, skillsOnly)
	if err != nil {
		return nil, err
	}
	return o.finish(result, opts.inputs, summaries)
}

func (o *Orchestrator) runAllLinters(opts LinterOptions, selected *LintSummary, skillsOnly bool) ([]*LintSummary, error) {
	var ctx *LinterContext
	var err error
	if len(o.linters) > 0 {
		ctx, err = NewLinterContextWithOptions(o.cfg.Root, opts)
		if err != nil {
			return nil, fmt.Errorf("initialize lint context: %w", err)
		}
	}

	// Snapshot memory before any linter runs, even when discovery was empty.
	var issues []cue.ValidationError
	if !skillsOnly {
		issues, err = o.memoryIssues(ctx, opts)
	}
	if err != nil {
		return nil, fmt.Errorf("check project memory: %w", err)
	}
	root := o.cfg.Root
	if ctx != nil {
		root = ctx.RootPath
	}
	remaining := newPendingSelection(selected, root)
	var summaries []*LintSummary
	for _, l := range o.linters {
		summary := lintBatch(ctx, l.New(root))
		if summary.operationalErr != nil {
			return nil, summary.operationalErr
		}
		remaining.mergeBatch(summary)
		if summary.TotalFiles == 0 {
			continue
		}
		summaries = append(summaries, summary)
		if o.cfg.Verbose && !o.cfg.Quiet {
			status := "✓"
			if summary.TotalErrors > 0 {
				status = "✗"
			}
			fmt.Fprintf(os.Stderr, "  %s %s: %d files\n", status, l.Name, summary.TotalFiles)
		}
	}
	if extra := remaining.summary(); extra != nil {
		summaries = append(summaries, extra)
	}
	if len(issues) > 0 {
		summary := &LintSummary{ComponentType: "memory"}
		for _, issue := range issues {
			r := LintResult{File: issue.File, Type: "memory", Success: true}
			categorizeIssues(&r, []cue.ValidationError{issue})
			summary.Results = append(summary.Results, r)
		}
		recalculateTotals(summary)
		summaries = append(summaries, summary)
	}
	return summaries, nil
}

// finish is the single publication boundary for batch and selected runs.
// Complete discovery and check every destination before applying a baseline.
func (o *Orchestrator) finish(result *Result, inputs *runInputs, summaries []*LintSummary) (*Result, error) {
	for _, summary := range summaries {
		if summary.operationalErr != nil && (o.opts.UseBaseline || o.opts.CreateBaseline || errors.Is(summary.operationalErr, discovery.ErrSourceBudget)) {
			return nil, summary.operationalErr
		}
	}
	path := o.resolveBaselinePath()
	base, err := o.checkPublication(result, inputs, path, o.opts.CreateBaseline)
	if err != nil {
		result.Close()
		return nil, err
	}
	if base != nil {
		defer base.Close()
	}
	b, err := o.loadBaseline(path)
	if err != nil {
		result.Close()
		return nil, err
	}
	budget := b.NewBudget()
	var issues []cue.ValidationError
	for _, summary := range summaries {
		issues = append(issues, o.accountSummary(result, summary, budget)...)
	}
	if o.opts.CreateBaseline {
		if err := o.saveBoundBaseline(issues, path, base); err != nil {
			result.Close()
			return nil, err
		}
		result.HasErrors = false
	}
	return result, nil
}

func (o *Orchestrator) accountSummary(result *Result, summary *LintSummary, b *baseline.Budget) []cue.ValidationError {
	if !o.cfg.Rules.Strict {
		demoteSummaryWarnings(summary)
	}
	var issues []cue.ValidationError
	if o.opts.CreateBaseline {
		issues = CollectAllIssues(summary)
	}
	if b != nil {
		result.accumulateIgnored(FilterResultsWithBudget(summary, b))
	}
	result.Summaries = append(result.Summaries, summary)
	result.TotalFiles += summary.TotalFiles
	result.TotalErrors += summary.TotalErrors
	result.TotalWarnings += summary.TotalWarnings
	result.TotalSuggestions += summary.TotalSuggestions
	result.HasErrors = result.TotalErrors > 0
	return issues
}

// EmptySelection binds only the report. Empty Git selections must never
// load, create or refresh a snapshot, even with --baseline-create.
func (o *Orchestrator) EmptySelection() (*Result, error) {
	result := &Result{StartTime: time.Now()}
	if _, err := o.checkPublication(result, LinterOptions{}.inputsOrDefault(), o.resolveBaselinePath(), false); err != nil {
		result.Close()
		return nil, err
	}
	return result, nil
}

// resolveBaselinePath returns the absolute path to the baseline file.
func (o *Orchestrator) resolveBaselinePath() string {
	baselineFile := o.opts.BaselinePath
	if !filepath.IsAbs(baselineFile) {
		baselineFile = filepath.Join(o.cfg.Root, baselineFile)
	}
	return baselineFile
}

// loadBaseline loads the baseline file if baseline mode is enabled.
func (o *Orchestrator) loadBaseline(baselineFile string) (*baseline.Baseline, error) {
	if !o.opts.UseBaseline || o.opts.CreateBaseline {
		return nil, nil
	}

	if _, err := os.Stat(baselineFile); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("cannot access baseline %s: %w", baselineFile, err)
	}

	return baseline.LoadBaseline(baselineFile)
}

func (o *Orchestrator) saveBoundBaseline(issues []cue.ValidationError, baselineFile string, base *publication.Destination) error {
	b := baseline.CreateBaseline(issues)
	b.CreatedAt = time.Now().UTC().Format(time.RFC3339)

	if err := b.SaveBound(base); err != nil {
		return fmt.Errorf("failed to save baseline: %w", err)
	}

	if !o.cfg.Quiet {
		fmt.Fprintf(os.Stderr, "\nBaseline created: %s (%d issues)\n", baselineFile, len(b.Fingerprints))
	}

	return nil
}

func (o *Orchestrator) memoryIssues(ctx *LinterContext, opts LinterOptions) ([]cue.ValidationError, error) {
	root := o.cfg.Root
	var fd *discovery.FileDiscovery
	var files []discovery.File
	if ctx != nil {
		root, fd, files = ctx.RootPath, ctx.Discoverer, ctx.Files
	} else {
		fd = opts.inputs.discoverer(discovery.NewFileDiscovery(root, opts.FollowSymlinks).WithExclude(opts.Exclude))
	}
	combined, err := combinedMemoryIssues(fd, files, opts.requiredTypes)
	if err != nil {
		return nil, err
	}
	issues, err := checkClaudeLocalGitignore(root, opts.inputs)
	if err != nil {
		return nil, err
	}
	kb, err := readReflectOutput(root, opts.Exclude, opts.inputs)
	if err != nil {
		return nil, err
	}
	return append(append(issues, combined...), kb...), nil
}

// ProcessSelected applies the same baseline lifecycle to an explicitly selected
// result set, without expanding its scope to project-wide checks.
func (o *Orchestrator) ProcessSelected(summary *LintSummary) (*Result, error) {
	if summary.mixedRoots && (o.opts.CreateBaseline || o.opts.UseBaseline) {
		return nil, fmt.Errorf("baseline requires one project root")
	}
	recalculateTotals(summary)
	inputs := LinterOptions{inputs: summary.inputs}.inputsOrDefault()
	return o.finish(&Result{StartTime: time.Now()}, inputs, []*LintSummary{summary})
}
