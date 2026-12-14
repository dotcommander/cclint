package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dotcommander/cclint/internal/baseline"
	"github.com/dotcommander/cclint/internal/config"
)

func TestAuditReportBaselineCollision(t *testing.T) {
	t.Parallel()
	t.Run("inputs", testPublicationInputs)
	root := t.TempDir()
	name := "accepted.json"
	base := filepath.Join(root, name)
	format := "json"
	create := true
	for _, scenario := range []string{"same", "dangling", "linked-parent", "hardlink"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, name)
			report := path
			switch scenario {
			case "dangling":
				report = filepath.Join(dir, "report")
				if err := os.Symlink(name, report); err != nil {
					t.Skip(err)
				}
			case "linked-parent":
				alias := filepath.Join(t.TempDir(), "alias")
				if err := os.Symlink(dir, alias); err != nil {
					t.Skip(err)
				}
				report = filepath.Join(alias, name)
			case "hardlink":
				requireWriteFile(t, path, "unchanged")
				report = filepath.Join(dir, "other")
				if err := os.Link(path, report); err != nil {
					t.Skip(err)
				}
			}
			opts := executionOptions{root: &dir, baselinePath: &name, baselineCreate: &create, format: &format, output: &report}
			if err := runRootCommand(opts, &lintCommand{}); err == nil || !strings.Contains(err.Error(), "share a destination") {
				t.Fatalf("collision: %v", err)
			}
			data, err := os.ReadFile(path)
			if scenario == "hardlink" {
				if err != nil || string(data) != "unchanged" {
					t.Fatalf("snapshot changed: %q, %v", data, err)
				}
			} else if !os.IsNotExist(err) {
				t.Fatalf("unexpected publication: %v", err)
			}
		})
	}
	file := filepath.Join(root, "CLAUDE.md")
	requireWriteFile(t, file, "# Context")
	opts := executionOptions{root: &root, baselinePath: &name, baselineCreate: &create, output: &base}
	if err := runRootCommand(opts, &lintCommand{Paths: []string{file}}); err == nil {
		t.Fatal("selected file published conflicting outputs")
	}
	if _, err := os.Stat(base); !os.IsNotExist(err) {
		t.Fatal("selected baseline written before collision check")
	}
}

func TestAuditMixedRootsBaseline(t *testing.T) {
	t.Parallel()
	var paths []string
	for range 2 {
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, ".claude"), 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, "CLAUDE.md")
		requireWriteFile(t, path, "---\nmissing closing delimiter")
		paths = append(paths, path)
	}
	cfg := &config.Config{Root: filepath.Dir(paths[0]), Quiet: true}
	summary, err := lintSelectedFiles(cfg, paths, "", "")
	if err != nil {
		t.Fatal(err)
	}
	result, err := processSelected(cfg, executionOptions{}, summary)
	if err != nil || result.TotalFiles != 2 || summary.FailedFiles != 2 {
		t.Fatalf("lost files: %+v, %v", summary, err)
	}
	cfg.Quiet, cfg.Output = false, paths[1]
	if _, err := processSelected(cfg, executionOptions{}, summary); err == nil || !strings.Contains(err.Error(), paths[1]) {
		t.Fatalf("second root was not protected: %v", err)
	}
	cfg.Quiet, cfg.Output = true, ""
	base := filepath.Join(cfg.Root, "baseline.json")
	for _, create := range []bool{false, true} {
		use := !create
		opts := executionOptions{baselineCreate: &create, baseline: &use, baselinePath: &base}
		if _, err := processSelected(cfg, opts, summary); err == nil || !strings.Contains(err.Error(), "one project root") {
			t.Fatalf("mixed-root baseline: %v", err)
		}
	}
	if _, err := os.Stat(base); !os.IsNotExist(err) {
		t.Fatal("mixed-root baseline created")
	}
}

func TestAuditGitDeletionSelection(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("Git integration")
	}
	t.Run("logical paths and recreations", testAuditGitDeletionSelectionCases)
	root := t.TempDir()
	auditGit(t, root, "init", "-q")
	if err := os.Mkdir(filepath.Join(root, "agents"), 0700); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(root, "agents", "gone.md")
	requireWriteFile(t, gone, "old")
	auditGit(t, root, "add", "-f", "agents/gone.md")
	auditGit(t, root, "-c", "user.name=fixture", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "commit", "-qm", "fixture")
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"CLAUDE.md", "agents/new.md"} {
		requireWriteFile(t, filepath.Join(root, file), "---\nunclosed")
	}
	auditGit(t, root, "add", "-f", "-A", "--", "agents", "CLAUDE.md")
	t.Run("widened publication", func(t *testing.T) {
		create, diff := true, true
		base := filepath.Join(t.TempDir(), "snapshot.json")
		requireWriteFile(t, base, "previous")
		input := filepath.Join(root, "agents/new.md")
		opts := executionOptions{root: &root, output: &input, baselineCreate: &create, baselinePath: &base}
		if err := runGitLint(opts, &lintCommand{Diff: &diff}); err == nil || !strings.Contains(err.Error(), input) {
			t.Fatalf("expected named Git input collision, got %v", err)
		}
		requireAuditContents(t, input, "---\nunclosed")
		requireAuditContents(t, base, "previous")
		configPath := filepath.Join(root, ".cclintrc.json")
		requireWriteFile(t, configPath, `{"schemas":{"extensions":{"agent":"absent.cue"}}}`)
		t.Cleanup(func() { os.Remove(configPath) })
		opts.output = nil
		if err := runGitLint(opts, &lintCommand{Diff: &diff}); err == nil || !strings.Contains(err.Error(), "absent.cue") {
			t.Fatalf("expected extension failure in widened Git selection, got %v", err)
		}
		requireAuditContents(t, base, "previous")
	})
	for _, forced := range []string{"", "command"} {
		staged := forced == ""
		diff, create := !staged, true
		format, report, base := "json", filepath.Join(t.TempDir(), "report.json"), filepath.Join(t.TempDir(), "baseline.json")
		opts := executionOptions{root: &root, format: &format, output: &report, baselineCreate: &create, baselinePath: &base}
		if err := runGitLint(opts, &lintCommand{Diff: &diff, Staged: &staged, Type: &forced}); err != nil {
			t.Fatal(err)
		}
		got := auditGitReport(t, report)
		if got.Summary.TotalFiles != 2 || got.Summary.FailedFiles != 2 || len(got.Results) != 2 {
			t.Fatalf("lost or duplicated selection: %+v", got)
		}
		want := map[string]string{"CLAUDE.md": "context", "agents/new.md": "agent"}
		for _, r := range got.Results {
			kind, ok := want[r.File]
			if forced != "" {
				kind = forced
			}
			if !ok || r.Type != kind {
				t.Fatalf("unexpected result: %+v", r)
			}
			delete(want, r.File)
		}
		b, err := baseline.LoadBaseline(base)
		if err != nil || len(b.Fingerprints) < 2 {
			t.Fatalf("missing combined snapshot: %+v, %v", b, err)
		}
	}
}
