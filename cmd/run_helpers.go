package cmd

import (
	"fmt"
	"os"

	"github.com/dotcommander/cclint/internal/config"
	"github.com/dotcommander/cclint/internal/lint"
	"github.com/dotcommander/cclint/internal/output"
)

func loadCLIConfig(opts executionOptions) (*config.Config, error) {
	cfg, err := config.LoadConfig(stringValue(opts.root))
	if err != nil {
		return nil, fmt.Errorf("error loading configuration: %w", err)
	}

	applyCLIOverrides(cfg, opts)
	return cfg, nil
}

func applyCLIOverrides(cfg *config.Config, opts executionOptions) {
	cfg.Version = Version
	if opts.root != nil {
		cfg.Root = *opts.root
	}
	if opts.quiet != nil {
		cfg.Quiet = *opts.quiet
	}
	if opts.verbose != nil {
		cfg.Verbose = *opts.verbose
	}
	if opts.scores != nil {
		cfg.ShowScores = *opts.scores
	}
	if opts.improvements != nil {
		cfg.ShowImprovements = *opts.improvements
	}
	if opts.format != nil {
		cfg.Format = *opts.format
	}
	if opts.output != nil {
		cfg.Output = *opts.output
	}
	if opts.failOn != nil {
		cfg.FailOn = *opts.failOn
	}
	if opts.noCycleCheck != nil {
		cfg.NoCycleCheck = *opts.noCycleCheck
	}
}

func runOrchestratedLint(cfg *config.Config, opts executionOptions, linters []lint.LinterEntry) (*lint.Result, error) {
	orchestrator := newOrchestrator(cfg, opts)
	if linters != nil {
		orchestrator.WithLinters(linters)
	}

	stop := startSpinner(cfg)
	defer stop()
	result, err := orchestrator.Run()
	stop()
	if err != nil {
		return nil, err
	}

	return result, nil
}

func formatSummaryOutput(cfg *config.Config, summary *lint.LintSummary, result *lint.Result) error {
	return output.FormatSummaryTo(cfg, summary, result.Report)
}

func formatFullRunOutput(cfg *config.Config, result *lint.Result) error {
	return output.FormatAllTo(cfg, result.Summaries, result.StartTime, result.Report)
}

func printBaselineSummary(result *lint.Result, quiet bool) {
	if result.BaselineIgnored == 0 || quiet {
		return
	}
	warnings := ""
	if result.WarningsIgnored > 0 {
		warnings = fmt.Sprintf(", %d warnings", result.WarningsIgnored)
	}
	fmt.Fprintf(os.Stderr, "\n%d baseline issues ignored (%d errors%s, %d suggestions)\n",
		result.BaselineIgnored, result.ErrorsIgnored, warnings, result.SuggestionsIgnored)
}

func printValidationReminder(cfg *config.Config) {
	if cfg.Quiet || !cfg.Verbose {
		return
	}

	fmt.Fprintln(os.Stderr, "\n  Validate suggestions against docs.anthropic.com or docs.claude.com")
}

func applyFailurePolicy(cfg *config.Config, opts executionOptions, errors, warnings, suggestions int) {
	if boolValue(opts.baselineCreate) {
		return
	}

	if shouldFail(cfg, errors, warnings, suggestions) {
		exitFunc(1)
	}
}

func boolValue(value *bool) bool {
	return value != nil && *value
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func stringValueOr(value *string, fallback string) string {
	if value == nil {
		return fallback
	}
	return *value
}

func lintSelectedFiles(cfg *config.Config, files []string, root, typeOverride string) (*lint.LintSummary, error) {
	return lint.LintFilesWithOptions(files, root, typeOverride, selectionOptions(cfg))
}

func selectionOptions(cfg *config.Config) lint.LinterOptions {
	return lint.LinterOptions{
		Quiet: cfg.Quiet, Verbose: cfg.Verbose, Exclude: cfg.Exclude, FollowSymlinks: cfg.FollowSymlinks,
		SkipSchemaValidation: !cfg.Schemas.Enabled, SchemaExtensions: cfg.Schemas.Extensions,
	}
}

func processSelected(cfg *config.Config, opts executionOptions, summary *lint.LintSummary) (*lint.Result, error) {
	return newOrchestrator(cfg, opts).ProcessSelected(summary)
}

func newOrchestrator(cfg *config.Config, opts executionOptions) *lint.Orchestrator {
	return lint.NewOrchestrator(cfg, lint.OrchestratorConfig{
		UseBaseline:    boolValue(opts.baseline),
		CreateBaseline: boolValue(opts.baselineCreate),
		BaselinePath:   stringValueOr(opts.baselinePath, ".cclintbaseline.json"),
	})
}

func runEmptyGit(cfg *config.Config, opts executionOptions) error {
	result, err := newOrchestrator(cfg, opts).EmptySelection()
	if err != nil {
		return err
	}
	return reportLintOutcome(cfg, opts, result, func() error {
		if cfg.Quiet {
			return nil
		}
		if cfg.Format == "console" {
			const msg = "No files to lint\n"
			if result.Report != nil {
				return result.Report.Publish([]byte(msg))
			}
			_, err := fmt.Fprint(output.NewCheckedWriter(os.Stdout), msg)
			return err
		}
		return formatSummaryOutput(cfg, &lint.LintSummary{StartTime: result.StartTime}, result)
	})
}
