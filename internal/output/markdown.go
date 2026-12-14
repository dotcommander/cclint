package output

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/lint"
	"github.com/dotcommander/cclint/internal/publication"
	"github.com/dotcommander/cclint/internal/textutil"
)

// MarkdownFormatter formats output as Markdown
type MarkdownFormatter struct {
	Destination      *publication.Destination
	writer           io.Writer
	quiet            bool
	verbose          bool
	outputFile       string
	showImprovements bool
}

// NewMarkdownFormatter creates a new MarkdownFormatter
func NewMarkdownFormatter(quiet, verbose bool, outputFile string) *MarkdownFormatter {
	return &MarkdownFormatter{
		quiet:      quiet,
		verbose:    verbose,
		outputFile: outputFile,
	}
}

// Format formats the lint summary as Markdown
func (f *MarkdownFormatter) Format(summary *lint.LintSummary) error {
	var builder strings.Builder

	f.writeHeader(&builder, summary)
	f.writeSummaryTable(&builder, summary)
	f.writeDetailedResults(&builder, summary, groupIssuesByResult(BuildFlatIssues(summary), len(summary.Results)))
	f.writeConclusion(&builder, summary)

	return f.writeOutput(builder.String())
}

func (f *MarkdownFormatter) writeHeader(builder *strings.Builder, summary *lint.LintSummary) {
	builder.WriteString("# CCLint Report\n\n")
	fmt.Fprintf(builder, "**Generated:** %s\n\n", time.Now().Format("2006-01-02 15:04:05"))
	fmt.Fprintf(builder, "**Project:** ./\n\n")
	fmt.Fprintf(builder, "**Duration:** %v\n\n", time.Since(summary.StartTime).Round(time.Millisecond))
	builder.WriteString(strings.Repeat("-", 50) + "\n\n")
}

func (f *MarkdownFormatter) writeSummaryTable(builder *strings.Builder, summary *lint.LintSummary) {
	builder.WriteString("## Summary\n\n")
	builder.WriteString("| Metric | Count |\n")
	builder.WriteString("|--------|-------|\n")
	fmt.Fprintf(builder, "| Files Scanned | %d |\n", summary.TotalFiles)
	fmt.Fprintf(builder, "| Successful | %d |\n", summary.SuccessfulFiles)
	fmt.Fprintf(builder, "| Failed | %d |\n", summary.FailedFiles)
	fmt.Fprintf(builder, "| Errors | %d |\n", summary.TotalErrors)
	fmt.Fprintf(builder, "| Warnings | %d |\n", summary.TotalWarnings)
	fmt.Fprintf(builder, "| Suggestions | %d |\n", summary.TotalSuggestions)
	builder.WriteString("\n")
}

func (f *MarkdownFormatter) writeDetailedResults(builder *strings.Builder, summary *lint.LintSummary, issuesByResult [][]FlatIssue) {
	builder.WriteString("## Detailed Results\n\n")

	if len(summary.Results) == 0 {
		builder.WriteString("*No files found to validate.*\n")
		return
	}

	f.writeTableOfContents(builder, summary, issuesByResult)
	f.writeFileResults(builder, summary, issuesByResult)
}

func (f *MarkdownFormatter) writeTableOfContents(builder *strings.Builder, summary *lint.LintSummary, issuesByResult [][]FlatIssue) {
	if len(summary.Results) <= 1 {
		return
	}
	builder.WriteString("### Files\n\n")
	for i := range summary.Results {
		result := summary.Results[i]
		if !f.shouldRenderResult(result, issuesByResult[i]) {
			continue
		}
		fileName := strings.TrimPrefix(result.File, "./")
		fmt.Fprintf(builder, "- [%s](#%s)\n", fileName, createAnchor(fileName))
	}
	builder.WriteString("\n")
}

func (f *MarkdownFormatter) writeFileResults(builder *strings.Builder, summary *lint.LintSummary, issuesByResult [][]FlatIssue) {
	for i := range summary.Results {
		result := summary.Results[i]
		fileIssues := issuesByResult[i]
		if !f.shouldRenderResult(result, fileIssues) {
			continue
		}

		fileName := strings.TrimPrefix(result.File, "./")
		fmt.Fprintf(builder, "### %s\n\n", fileName)
		fmt.Fprintf(builder, "Status: %s\n\n", getStatusEmoji(result.Success))
		fmt.Fprintf(builder, "Type: `%s`\n\n", result.Type)

		f.writeIssues(builder, severityErrors(fileIssues, SeverityError), "Errors")
		f.writeIssues(builder, severityErrors(fileIssues, SeverityWarning), "Warnings")
		f.writeIssues(builder, severityErrors(fileIssues, SeveritySuggestion), "Suggestions")
		f.writeImprovements(builder, result.Improvements)

		if !f.verbose {
			builder.WriteString("---\n\n")
		}
	}
}

func (f *MarkdownFormatter) shouldRenderResult(result lint.LintResult, fileIssues []FlatIssue) bool {
	if f.verbose {
		return true
	}
	return !result.Success || len(fileIssues) > 0 || (f.showImprovements && len(result.Improvements) > 0)
}

func (f *MarkdownFormatter) writeImprovements(builder *strings.Builder, recommendations []textutil.ImprovementRecommendation) {
	if !f.showImprovements || len(recommendations) == 0 {
		return
	}
	builder.WriteString("#### Improvements\n\n")
	for _, recommendation := range recommendations {
		fmt.Fprintf(builder, "- **+%d pts:** %s", recommendation.PointValue, recommendation.Description)
		if recommendation.Line > 0 {
			fmt.Fprintf(builder, " (line %d)", recommendation.Line)
		}
		if recommendation.Severity != "" {
			fmt.Fprintf(builder, " `[%s]`", recommendation.Severity)
		}
		builder.WriteString("\n")
	}
	builder.WriteString("\n")
}

func (f *MarkdownFormatter) writeIssues(builder *strings.Builder, issues []cue.ValidationError, title string) {
	if len(issues) == 0 {
		return
	}
	fmt.Fprintf(builder, "#### %s\n\n", title)
	for _, issue := range issues {
		fmt.Fprintf(builder, "- **%s** - %s", issue.File, issue.Message)
		if issue.Line > 0 {
			fmt.Fprintf(builder, " (line %d)", issue.Line)
		}
		if issue.Source != "" {
			fmt.Fprintf(builder, " `[%s]`", formatSourceTag(issue.Source))
		}
		builder.WriteString("\n")
	}
	builder.WriteString("\n")
}

func (f *MarkdownFormatter) writeConclusion(builder *strings.Builder, summary *lint.LintSummary) {
	builder.WriteString("## Conclusion\n\n")
	if summary.FailedFiles > 0 {
		fmt.Fprintf(builder, "✗ %d files failed validation\n", summary.FailedFiles)
	} else if summary.TotalErrors > 0 {
		fmt.Fprintf(builder, "✗ %d errors failed validation\n", summary.TotalErrors)
	} else {
		builder.WriteString("✓ All files passed validation!\n")
	}
}

func (f *MarkdownFormatter) writeOutput(content string) error {
	if f.Destination != nil || f.outputFile != "" {
		if err := writeBoundReport(f.Destination, f.outputFile, []byte(content)); err != nil {
			return fmt.Errorf("error writing to file %s: %w", f.outputFile, err)
		}
		return nil
	}
	_, err := fmt.Fprint(NewCheckedWriter(f.writer), content)
	return err
}

// getStatusEmoji returns an emoji for the status
func getStatusEmoji(success bool) string {
	if success {
		return "✅"
	}
	return "❌"
}

// createAnchor creates a markdown-safe anchor
func createAnchor(text string) string {
	// Simple implementation - replace spaces and special chars
	anchor := strings.ToLower(text)
	anchor = strings.ReplaceAll(anchor, " ", "-")
	anchor = strings.ReplaceAll(anchor, ".", "")
	anchor = strings.ReplaceAll(anchor, "/", "-")
	return anchor
}

// formatSourceTag formats the source tag for display
func formatSourceTag(source string) string {
	switch source {
	case "anthropic-docs":
		return "docs"
	case "cclint-observation":
		return "cclint"
	default:
		return source
	}
}
