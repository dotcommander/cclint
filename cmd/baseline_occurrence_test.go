package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dotcommander/cclint/internal/baseline"
	"github.com/dotcommander/cclint/internal/output"
)

func TestBaselineMalformedCommandHookOccurrences(t *testing.T) {
	root := t.TempDir()
	requireWriteFile(t, filepath.Join(root, ".cclintrc.json"), `{"schemas":{"enabled":false}}`)
	file := filepath.Join(root, "settings.json")
	base := filepath.Join(root, "baseline.json")
	report := filepath.Join(root, "report.json")
	format := "json"
	old := exitFunc
	defer func() { exitFunc = old }()
	run := func(create bool, wantErrors int) {
		t.Helper()
		use := !create
		exit := 0
		exitFunc = func(code int) { exit = code }
		opts := executionOptions{root: &root, format: &format, output: &report, baselinePath: &base, baselineCreate: &create, baseline: &use}
		if err := runRootCommand(opts, &lintCommand{Paths: []string{"settings"}}); err != nil {
			t.Fatal(err)
		}
		if (exit != 0) != (!create && wantErrors > 0) {
			t.Fatalf("create %v, expected %d errors, exit %d", create, wantErrors, exit)
		}
		if create {
			b, err := baseline.LoadBaseline(base)
			if err != nil || b.Version != "1.2" || len(b.Fingerprints) < wantErrors {
				t.Fatalf("unexpected snapshot: %+v, %v", b, err)
			}
			return
		}
		data, err := os.ReadFile(report)
		if err != nil {
			t.Fatal(err)
		}
		var got output.JSONReport
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if got.Summary.TotalErrors != wantErrors || len(got.Results) != 1 || len(got.Results[0].Errors) != wantErrors {
			t.Fatalf("expected %d remaining errors, got %s", wantErrors, data)
		}
		if wantErrors == 1 && !strings.Contains(got.Results[0].Errors[0].Message, "requires 'command' or 'args'") {
			t.Fatalf("unexpected remaining diagnostic: %s", data)
		}
	}
	const start = `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[`
	const end = `]}]}}`
	const hook = `{"type":"command"}`
	requireWriteFile(t, file, start+hook+end)
	run(true, 1)
	requireWriteFile(t, file, start+hook+","+hook+end)
	run(false, 1)
	run(true, 2)
	run(false, 0)
}
