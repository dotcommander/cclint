package output

import (
	"bytes"
	"fmt"
	"time"

	"github.com/dotcommander/cclint/internal/config"
	"github.com/dotcommander/cclint/internal/lint"
	"github.com/dotcommander/cclint/internal/publication"
)

const (
	formatConsole  = "console"
	formatJSON     = "json"
	formatMarkdown = "markdown"
)

// summaryFormatter is the behavior required by the configured single-summary
// output path. Concrete formatter types remain owned by this package.
type summaryFormatter interface {
	Format(summary *lint.LintSummary) error
}

// FormatSummary formats one lint summary using the configured output format.
func FormatSummary(cfg *config.Config, summary *lint.LintSummary) error {
	return FormatSummaryTo(cfg, summary, nil)
}

// FormatSummaryTo publishes a single summary to an approved destination.
func FormatSummaryTo(cfg *config.Config, summary *lint.LintSummary, dest *publication.Destination) error {
	if cfg.Quiet {
		return nil
	}
	if summary.StartTime.IsZero() {
		summary.StartTime = time.Now()
	}
	summary.ProjectRoot = cfg.Root

	formatter, err := newSummaryFormatter(cfg, dest)
	if err != nil {
		return err
	}
	if console, ok := formatter.(*ConsoleFormatter); ok && (dest != nil || cfg.Output != "") {
		var buffer bytes.Buffer
		console.writer = &buffer
		if err := console.Format(summary); err != nil {
			return err
		}
		return writeBoundReport(dest, cfg.Output, buffer.Bytes())
	}
	return formatter.Format(summary)
}

func newSummaryFormatter(cfg *config.Config, dest *publication.Destination) (summaryFormatter, error) {
	switch cfg.Format {
	case formatConsole:
		return NewConsoleFormatter(cfg.Quiet, cfg.Verbose, cfg.ShowScores, cfg.ShowImprovements), nil
	case formatJSON:
		formatter := NewJSONFormatterWithVersion(cfg.Quiet, true, cfg.Output, cfg.Version)
		formatter.Destination = dest
		formatter.showImprovements = cfg.ShowImprovements
		return formatter, nil
	case formatMarkdown:
		formatter := NewMarkdownFormatter(cfg.Quiet, cfg.Verbose, cfg.Output)
		formatter.Destination = dest
		formatter.showImprovements = cfg.ShowImprovements
		return formatter, nil
	default:
		return nil, fmt.Errorf("unsupported format: %s", cfg.Format)
	}
}

// FormatAll preserves compact console output and uses one report envelope for
// machine formats, with component types retained on each result.
func FormatAll(cfg *config.Config, summaries []*lint.LintSummary, startTime time.Time) error {
	return FormatAllTo(cfg, summaries, startTime, nil)
}

// FormatAllTo publishes combined results to an approved destination.
func FormatAllTo(cfg *config.Config, summaries []*lint.LintSummary, startTime time.Time, dest *publication.Destination) error {
	if dest != nil || cfg.Format != formatConsole || cfg.Output != "" || cfg.ShowScores || cfg.ShowImprovements {
		combined := &lint.LintSummary{StartTime: startTime, ProjectRoot: cfg.Root}
		for _, summary := range summaries {
			combined.Results = append(combined.Results, summary.Results...)
			combined.TotalFiles += summary.TotalFiles
			combined.SuccessfulFiles += summary.SuccessfulFiles
			combined.FailedFiles += summary.FailedFiles
			combined.TotalErrors += summary.TotalErrors
			combined.TotalWarnings += summary.TotalWarnings
			combined.TotalSuggestions += summary.TotalSuggestions
		}
		return FormatSummaryTo(cfg, combined, dest)
	}
	return NewCompactFormatter(cfg.Quiet, cfg.Verbose, cfg.ShowScores, cfg.ShowImprovements, startTime).FormatAll(summaries)
}
