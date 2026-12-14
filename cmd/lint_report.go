package cmd

import (
	"errors"

	"github.com/dotcommander/cclint/internal/config"
	"github.com/dotcommander/cclint/internal/lint"
)

func reportLintOutcome(cfg *config.Config, opts executionOptions, result *lint.Result, format func() error) error {
	if err := errors.Join(format(), result.Close()); err != nil {
		return err
	}

	printBaselineSummary(result, cfg.Quiet)
	printValidationReminder(cfg)
	applyFailurePolicy(cfg, opts, result.TotalErrors, result.TotalWarnings, result.TotalSuggestions)
	return nil
}
