package output

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dotcommander/cclint/internal/config"
	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/lint"
	"github.com/dotcommander/cclint/internal/publication"
	"github.com/stretchr/testify/require"
)

func TestReportUsesApprovedDestination(t *testing.T) {
	for _, format := range []string{formatJSON, formatMarkdown, formatConsole} {
		t.Run(format, func(t *testing.T) {
			root := t.TempDir()
			input, report, link := filepath.Join(root, "input"), filepath.Join(root, "report"), filepath.Join(root, "link")
			require.NoError(t, os.WriteFile(input, []byte("keep"), 0600))
			require.NoError(t, os.WriteFile(report, []byte("old"), 0600))
			if err := os.Symlink(report, link); err != nil {
				t.Skip(err)
			}
			dest, err := publication.Bind(link, false)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, dest.Close()) })
			require.NoError(t, os.Remove(link))
			require.NoError(t, os.Symlink(input, link))
			cfg := &config.Config{Root: root, Format: format, Output: link}
			require.NoError(t, FormatAllTo(cfg, []*lint.LintSummary{{TotalFiles: 1, SuccessfulFiles: 1}}, time.Now(), dest))
			data, err := os.ReadFile(input)
			require.NoError(t, err)
			require.Equal(t, "keep", string(data))
			data, err = os.ReadFile(report)
			require.NoError(t, err)
			require.NotEmpty(t, data)
			require.NotEqual(t, "old", string(data))
		})
	}
}

type failAtWriter struct {
	calls, at int
	err       error
}

func (w *failAtWriter) Write(p []byte) (int, error) {
	w.calls++
	if w.calls == w.at {
		return 0, w.err
	}
	return len(p), nil
}

func TestFormatterStopsAtFirstFailedWrite(t *testing.T) {
	summary := &lint.LintSummary{
		StartTime: time.Now(), ComponentType: "agent", TotalFiles: 1, SuccessfulFiles: 1, TotalWarnings: 1,
		Results: []lint.LintResult{{Type: "agent", File: "a.md", Success: true, Warnings: []cue.ValidationError{{File: "a.md", Message: "warning"}}}},
	}
	cases := map[string]func(io.Writer) error{
		"compact": func(w io.Writer) error {
			f := NewCompactFormatter(false, false, false, false, summary.StartTime)
			f.writer = w
			return f.FormatAll([]*lint.LintSummary{summary})
		},
		"verbose": func(w io.Writer) error {
			f := NewCompactFormatter(false, true, false, false, summary.StartTime)
			f.writer = w
			return f.FormatAll([]*lint.LintSummary{summary})
		},
		"console": func(w io.Writer) error {
			f := NewConsoleFormatter(false, true, false, false)
			f.writer = w
			return f.Format(summary)
		},
		"json": func(w io.Writer) error {
			f := NewJSONFormatter(false, true, "")
			f.writer = w
			return f.Format(summary)
		},
		"markdown": func(w io.Writer) error {
			f := NewMarkdownFormatter(false, true, "")
			f.writer = w
			return f.Format(summary)
		},
	}
	for name, format := range cases {
		t.Run(name, func(t *testing.T) {
			count := &failAtWriter{}
			require.NoError(t, format(count))
			require.Positive(t, count.calls)
			if name == "compact" {
				require.GreaterOrEqual(t, count.calls, 3, "must write the warning after PASS")
			}
			for i := 1; i <= count.calls; i++ {
				for _, failure := range []error{errors.New("full"), nil} {
					w := &failAtWriter{at: i, err: failure}
					want := failure
					if want == nil {
						want = io.ErrShortWrite
					}
					require.ErrorIs(t, format(w), want)
					require.Equal(t, i, w.calls)
				}
			}
		})
	}
}
