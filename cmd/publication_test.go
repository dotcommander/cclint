package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dotcommander/cclint/internal/baseline"
	"github.com/dotcommander/cclint/internal/discovery"
	"github.com/dotcommander/cclint/internal/lint"
	"github.com/dotcommander/cclint/internal/output"
)

func requireAuditContents(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("unexpected contents of %s: %q, %v", path, got, err)
	}
}

func testPublicationInputs(t *testing.T) {
	for _, name := range []string{
		"configured output", "selected", "selected dependency", "selected extension",
		"batch extension", "summary", "streamed rule", "hardlink", "symlink", "linked parent",
		"baseline input", "baseline config", "quiet", "distinct",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for _, dir := range []string{"agents", "commands", "rules"} {
				if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
					t.Fatal(err)
				}
			}
			configPath := filepath.Join(root, ".cclintrc.json")
			agent := filepath.Join(root, "agents", "fixture.md")
			command := filepath.Join(root, "commands", "audit.md")
			extension := filepath.Join(root, "agent.cue")
			rule := filepath.Join(root, "rules", "audit.md")
			sources := map[string]string{
				configPath: fmt.Sprintf(`{"output":%q,"schemas":{"extensions":{"agent":"agent.cue"}}}`, configPath),
				extension:  "#Agent: {maxTurns: int & >10}\n",
				agent:      "---\nname: fixture\ndescription: Test fixture.\n---\nBody.\n",
				command:    "---\ndescription: Test command.\n---\nTask(fixture)\n",
				rule:       "# Read this rule\n",
			}
			for path, contents := range sources {
				requireWriteFile(t, path, contents)
			}
			base, report := filepath.Join(root, "baseline.json"), filepath.Join(root, "report.json")
			requireWriteFile(t, base, "previous")
			format, create := "json", true
			dest := agent
			opts := executionOptions{root: &root, output: &dest, format: &format, baselineCreate: &create, baselinePath: &base}
			cmd := &lintCommand{}
			switch name {
			case "configured output":
				dest, opts.output = configPath, nil
			case "selected":
				cmd.Paths = []string{agent}
			case "selected dependency":
				cmd.Paths = []string{command}
			case "batch extension", "selected extension":
				dest = extension
				if name == "selected extension" {
					cmd.Paths = []string{agent}
				}
			case "streamed rule":
				dest, cmd.Paths = rule, []string{"settings"}
			case "hardlink":
				dest = report
				if err := os.Link(agent, dest); err != nil {
					t.Skip(err)
				}
			case "symlink":
				dest = report
				if err := os.Symlink(agent, dest); err != nil {
					t.Skip(err)
				}
			case "linked parent":
				alias := filepath.Join(root, "alias")
				if err := os.Symlink(filepath.Dir(agent), alias); err != nil {
					t.Skip(err)
				}
				dest = filepath.Join(alias, filepath.Base(agent))
				cmd.Paths = []string{"commands"}
			case "baseline input", "baseline config":
				if name == "baseline config" {
					dest = configPath
				}
				opts.output, opts.baselinePath = &report, &dest
			case "quiet":
				opts.quiet = &create
			case "distinct":
				dest = report
			}
			var err error
			if name == "summary" {
				err = runSummary(opts)
			} else {
				err = runRootCommand(opts, cmd)
			}
			for path, contents := range sources {
				requireAuditContents(t, path, contents)
			}
			if name == "quiet" || name == "distinct" {
				if err != nil {
					t.Fatal(err)
				}
				if _, err := baseline.LoadBaseline(base); err != nil {
					t.Fatal(err)
				}
				if name == "distinct" {
					if data, err := os.ReadFile(report); err != nil || !json.Valid(data) {
						t.Fatalf("missing JSON report: %v", err)
					}
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), dest) || !strings.Contains(err.Error(), "overwrite input") {
				t.Fatalf("expected collision naming %s, got %v", dest, err)
			}
			requireAuditContents(t, base, "previous")
			if opts.baselinePath == &dest {
				if _, err := os.Stat(report); !os.IsNotExist(err) {
					t.Fatalf("report published before baseline check: %v", err)
				}
			}
		})
	}
}

func testSelectedFailureLifecycle(t *testing.T) {
	original := exitFunc
	t.Cleanup(func() { exitFunc = original })
	exitFunc = func(code int) { t.Errorf("unexpected exit %d", code) }
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "agents"), 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "agents", "fixture.md")
	requireWriteFile(t, file, "---\nname: fixture\ndescription: Example.\nmaxTurns: 50\n---\nBody.\n")
	requireWriteFile(t, filepath.Join(root, ".cclintrc.json"), `{"schemas":{"extensions":{"agent":"agent.cue"}}}`)
	ext := filepath.Join(root, "agent.cue")
	base := filepath.Join(root, "snapshot.json")
	quiet, policy := true, "error"
	opts := executionOptions{root: &root, quiet: &quiet, failOn: &policy, baselinePath: &base}
	cmd := &lintCommand{Paths: []string{file}}
	cfg, err := loadCLIConfig(opts)
	if err != nil {
		t.Fatal(err)
	}
	// Deliberately construct a legacy snapshot that accepted the setup error.
	s, err := lintSelectedFiles(cfg, cmd.Paths, root, "")
	if err != nil || s.TotalErrors == 0 {
		t.Fatalf("missing setup error: %+v %v", s, err)
	}
	b := baseline.CreateBaseline(lint.CollectAllIssues(s))
	b.Version = "1.0"
	if err := b.SaveBaseline(base); err != nil {
		t.Fatal(err)
	}
	previous, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	assertFailure := func(want string) {
		t.Helper()
		for _, create := range []bool{false, true} {
			use := !create
			opts.baseline, opts.baselineCreate = &use, &create
			if err := runRootCommand(opts, cmd); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("create=%v, expected %q failure, got %v", create, want, err)
			}
			requireAuditContents(t, base, string(previous))
		}
	}
	assertFailure("agent.cue")
	requireWriteFile(t, ext, "#Agent: {")
	assertFailure("agent.cue")
	requireWriteFile(t, ext, "#Agent: {maxTurns: int & >100}\n")
	cmd.Paths = append(cmd.Paths, filepath.Join(root, "agents", "missing.md"))
	assertFailure("missing.md")
	cmd.Paths = cmd.Paths[:1]
	if err := runRootCommand(opts, cmd); err != nil {
		t.Fatal(err)
	}
	repaired, err := baseline.LoadBaseline(base)
	if err != nil || len(repaired.Fingerprints) == 0 || repaired.Version == "1.0" {
		t.Fatalf("repaired extension did not restore validation: %+v, %v", repaired, err)
	}
	use := true
	opts.baseline, opts.baselineCreate = &use, nil
	if err := runRootCommand(opts, cmd); err != nil {
		t.Fatal(err)
	}
}

func TestIncompleteDiscoveryPreservesBaseline(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "agents"), 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "agents", "unreadable.md")
	requireWriteFile(t, file, "body")
	if err := os.Chmod(file, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(file); err == nil {
		// Privileged runners can bypass permissions. Force the bounded read to fail.
		if err := os.Chmod(file, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(file, discovery.MaxComponentFileBytes+1); err != nil {
			t.Fatal(err)
		}
	}
	create := true
	base := filepath.Join(root, "snapshot.json")
	requireWriteFile(t, base, "previous")
	opts := executionOptions{root: &root, quiet: &create, baselineCreate: &create, baselinePath: &base}
	kind := "command"
	custom := filepath.Join(root, "custom.md")
	requireWriteFile(t, custom, "---\ndescription: Test.\n---\nTask(audit-missing)\n")
	for _, cmd := range []*lintCommand{{}, {Paths: []string{custom}, Type: &kind}} {
		if err := runRootCommand(opts, cmd); err == nil || !strings.Contains(err.Error(), filepath.Base(file)) {
			t.Fatalf("expected named discovery failure, got %v", err)
		}
		requireAuditContents(t, base, "previous")
	}
	requireWriteFile(t, filepath.Join(root, ".cclintrc.json"), `{"exclude":["agents/unreadable.md"]}`)
	if err := runRootCommand(opts, &lintCommand{}); err != nil {
		t.Fatal(err)
	}
	if _, err := baseline.LoadBaseline(base); err != nil {
		t.Fatal(err)
	}
}

func TestSelectedCustomCommandEmptyIndex(t *testing.T) {
	root := t.TempDir()
	custom := filepath.Join(root, "custom.md")
	requireWriteFile(t, custom, "---\ndescription: Test command.\n---\nTask(audit-absent-agent)\n")
	kind, format := "command", "json"
	report, base := filepath.Join(root, "result.json"), filepath.Join(root, "snapshot.json")
	create := true
	opts := executionOptions{root: &root, format: &format, output: &report, baselineCreate: &create, baselinePath: &base}
	run := func() string {
		t.Helper()
		if err := runRootCommand(opts, &lintCommand{Paths: []string{custom}, Type: &kind}); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(report)
		if err != nil {
			t.Fatal(err)
		}
		var got output.JSONReport
		if err := json.Unmarshal(data, &got); err != nil || len(got.Results) != 1 {
			t.Fatalf("report: %+v %v", got, err)
		}
		for _, issue := range got.Results[0].Errors {
			if strings.Contains(issue.Message, "audit-absent-agent") {
				return issue.Message
			}
		}
		return ""
	}
	first := run()
	if !strings.Contains(first, "non-existent agent") {
		t.Fatalf("missing empty-index diagnostic: %s", first)
	}
	requireWriteFile(t, filepath.Join(root, "settings.json"), "{}")
	if second := run(); second != first {
		t.Fatalf("unrelated settings changed reference check: %q vs %q", second, first)
	}
	if err := os.Mkdir(filepath.Join(root, "agents"), 0700); err != nil {
		t.Fatal(err)
	}
	requireWriteFile(t, filepath.Join(root, "agents", "audit-absent-agent.md"), "---\nname: audit-absent-agent\ndescription: Test.\n---\nBody.\n")
	if resolved := run(); resolved != "" {
		t.Fatalf("agent not resolved: %s", resolved)
	}
}
