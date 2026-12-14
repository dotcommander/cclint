package output

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/dotcommander/cclint/internal/lint"
)

func TestAuditReportStdout(t *testing.T) {
	// Serial: both formatters use process-global stdout.
	original := os.Stdout
	path := filepath.Join(t.TempDir(), "stdout")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		os.Stdout = original
		_ = out.Close()
	})
	os.Stdout = out
	markdown := NewMarkdownFormatter(false, false, "")
	const text = "# Report\n\n✓"
	if err := markdown.writeOutput(text); err != nil {
		t.Fatal(err)
	}
	report := JSONReport{Header: JSONHeader{Tool: "cclint"}}
	want := text
	for _, indent := range []bool{false, true} {
		if err := NewJSONFormatter(false, indent, "").writeJSON(report); err != nil {
			t.Fatal(err)
		}
		var data []byte
		if indent {
			data, err = json.MarshalIndent(report, "", "  ")
		} else {
			data, err = json.Marshal(report)
		}
		if err != nil {
			t.Fatal(err)
		}
		want += string(data) + "\n"
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("stdout = %q, %v; want %q", got, err, want)
	}
	for _, formatter := range []summaryFormatter{markdown, NewJSONFormatter(false, true, "")} {
		if err := formatter.Format(&lint.LintSummary{}); !errors.Is(err, os.ErrClosed) {
			t.Errorf("%T: expected closed stdout error, got %v", formatter, err)
		}
	}
}
