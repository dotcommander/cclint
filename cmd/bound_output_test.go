package cmd

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/dotcommander/cclint/internal/config"
	"github.com/dotcommander/cclint/internal/lint"
	"github.com/dotcommander/cclint/internal/publication"
	"github.com/stretchr/testify/require"
)

type summaryFailure struct {
	writes int
	failAt int
	err    error
}

func (w *summaryFailure) Write(p []byte) (int, error) {
	w.writes++
	if w.writes == w.failAt {
		return len(p) / 2, w.err
	}
	return len(p), nil
}

func TestSummaryWriteFailure(t *testing.T) {
	for _, at := range []int{1, 4} {
		for _, failure := range []error{io.ErrClosedPipe, nil} {
			w := &summaryFailure{failAt: at, err: failure}
			err := writeSummaryReport(w, &ComponentSummary{})
			if failure == nil {
				failure = io.ErrShortWrite
			}
			require.ErrorIs(t, err, failure)
			require.Equal(t, at, w.writes)
		}
	}
}

func TestReportFailurePrecedesExit(t *testing.T) {
	saved := exitFunc
	t.Cleanup(func() { exitFunc = saved })
	exitFunc = func(int) { t.Fatal("applied failure policy before returning write error") }
	err := reportLintOutcome(&config.Config{FailOn: "error"}, executionOptions{}, &lint.Result{TotalErrors: 1}, func() error { return io.ErrClosedPipe })
	require.ErrorIs(t, err, io.ErrClosedPipe)
}

func TestReportClosesBoundOutput(t *testing.T) {
	for _, tc := range []struct {
		name      string
		formatErr error
	}{
		{"success", nil},
		{"failure", io.ErrClosedPipe},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := publication.Bind(os.DevNull, false)
			require.NoError(t, err)
			result := &lint.Result{Report: report}
			defer result.Close()
			err = reportLintOutcome(&config.Config{}, executionOptions{}, result, func() error {
				require.NoError(t, report.Publish([]byte("during formatting")))
				return tc.formatErr
			})
			require.ErrorIs(t, err, tc.formatErr)
			require.Nil(t, result.Report)
			require.ErrorIs(t, report.Publish([]byte("after formatting")), os.ErrClosed)
		})
	}
}

func TestReportUsesApprovedTarget(t *testing.T) {
	for _, mode := range []string{"selected", "batch", "summary"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			input := filepath.Join(root, "commands", "audit.md")
			const body = "---\ndescription: Example command.\n---\nTask(example)\n"
			auditGitWrite(t, root, "commands/audit.md", body)
			target, link := filepath.Join(root, "approved.json"), filepath.Join(root, "report.json")
			requireWriteFile(t, target, "previous")
			require.NoError(t, os.Symlink(target, link))
			cfg := &config.Config{Root: root, Format: "json", Output: link}
			opts := executionOptions{}
			var result *lint.Result
			var summary *lint.LintSummary
			var err error
			if mode == "selected" {
				summary, err = lintSelectedFiles(cfg, []string{input}, root, "")
				require.NoError(t, err)
				result, err = processSelected(cfg, opts, summary)
			} else {
				var entries []lint.LinterEntry
				if mode == "summary" {
					entries, err = summaryLinterEntries()
					require.NoError(t, err)
				}
				result, err = runOrchestratedLint(cfg, opts, entries)
			}
			require.NoError(t, err)
			defer result.Close()
			require.NoError(t, os.Remove(link))
			require.NoError(t, os.Symlink(input, link))
			if mode == "selected" {
				err = formatSummaryOutput(cfg, summary, result)
			} else {
				err = formatFullRunOutput(cfg, result)
			}
			require.NoError(t, err)
			requireAuditContents(t, input, body)
			require.Len(t, auditGitReport(t, target).Results, 1)
		})
	}
}
