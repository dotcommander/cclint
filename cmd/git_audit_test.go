package cmd

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dotcommander/cclint/internal/baseline"
	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/output"
)

func auditGit(t *testing.T, root string, args ...string) {
	t.Helper()
	c := exec.CommandContext(t.Context(), "git", args...)
	c.Dir = root
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func auditGitWrite(t *testing.T, root, path, content string) {
	t.Helper()
	p := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	requireWriteFile(t, p, content)
}

func auditGitCommit(t *testing.T, root string) {
	t.Helper()
	auditGit(t, root, "add", "-f", ".")
	auditGit(t, root, "-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "fixture")
}

func auditGitReport(t *testing.T, path string) output.JSONReport {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var report output.JSONReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	return report
}

// Called by TestAuditGitDeletionSelection; baseline creation avoids process exits.
func testAuditGitDeletionSelectionCases(t *testing.T) {
	t.Run("logical alias override and baseline", func(t *testing.T) {
		root := t.TempDir()
		auditGit(t, root, "init", "-q")
		auditGit(t, root, "config", "--local", "core.excludesFile", os.DevNull)
		auditGitWrite(t, root, ".cclintrc.json", `{"followSymlinks":true,"exclude":["agents/excluded.md"]}`)
		auditGitWrite(t, root, "templates/helper.md", "---\nunclosed")
		auditGitWrite(t, root, "agents/deleted.md", "old")
		auditGitWrite(t, root, "agents/excluded.md", "old")
		auditGitCommit(t, root)
		if err := os.Remove(filepath.Join(root, "agents/deleted.md")); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(root, "agents/excluded.md")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("../templates/helper.md", filepath.Join(root, "agents/alias.md")); err != nil {
			t.Fatal(err)
		}
		diff, create, kind, format := true, true, "command", "json"
		report, snapshot := filepath.Join(t.TempDir(), "report.json"), filepath.Join(t.TempDir(), "baseline.json")
		if err := runGitLint(executionOptions{root: &root, format: &format, output: &report, baselineCreate: &create, baselinePath: &snapshot}, &lintCommand{Diff: &diff, Type: &kind}); err != nil {
			t.Fatal(err)
		}
		got := auditGitReport(t, report)
		if got.Summary.TotalFiles != 1 || got.Summary.FailedFiles != 1 || len(got.Results) != 1 || got.Results[0].File != "agents/alias.md" || got.Results[0].Type != "command" {
			t.Fatalf("report = %+v", got)
		}
		var issues []cue.ValidationError
		for _, group := range [][]output.JSONValidationError{got.Results[0].Errors, got.Results[0].Warnings, got.Results[0].Suggestions} {
			for _, e := range group {
				issues = append(issues, cue.ValidationError{File: e.File, Message: e.Message, Severity: e.Severity, Source: e.Source})
			}
		}
		b, err := baseline.LoadBaseline(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		expected := baseline.CreateBaseline(issues)
		if len(issues) == 0 || !reflect.DeepEqual(b.Fingerprints, expected.Fingerprints) {
			t.Fatalf("snapshot fingerprints %v, report fingerprints %v", b.Fingerprints, expected.Fingerprints)
		}
	})
}

func testGitRecreatedDeletion(t *testing.T) {
	if testing.Short() {
		t.Skip("Git integration")
	}
	for _, tc := range []struct {
		name          string
		valid, staged bool
	}{{"invalid diff", false, false}, {"valid diff", true, false}, {"valid staged", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			auditGit(t, root, "init", "-q")
			auditGit(t, root, "config", "--local", "core.excludesFile", os.DevNull)
			skill := ".claude/skills/replaced/SKILL.md"
			valid := "---\nname: replaced\ndescription: Use this skill when testing Git replacement behavior.\n---\n\n## Quick Reference\n\nUse the fixture.\n\n## Examples\n\nTest a change.\n"
			agent := "---\nname: consumer\ndescription: Use PROACTIVELY when testing Git replacement behavior.\nmodel: sonnet\n---\n\n## Foundation\n\nSkill: replaced\n\n## Workflow\n\n1. Test.\n"
			auditGitWrite(t, root, skill, valid)
			auditGitWrite(t, root, ".claude/agents/consumer.md", agent)
			auditGitWrite(t, root, ".claude/agents/gone.md", agent)
			auditGitCommit(t, root)
			auditGit(t, root, "rm", "-q", "--", skill)
			if err := os.Remove(filepath.Join(root, ".claude/agents/gone.md")); err != nil {
				t.Fatal(err)
			}
			content := valid
			if !tc.valid {
				content = "---\nunclosed"
			}
			auditGitWrite(t, root, skill, content)
			report := filepath.Join(t.TempDir(), "report.json")
			original := exitFunc
			t.Cleanup(func() { exitFunc = original })
			exitCode := 0
			exitFunc = func(code int) { exitCode = code }
			diff, format := !tc.staged, "json"
			if err := runGitLint(executionOptions{root: &root, format: &format, output: &report}, &lintCommand{Staged: &tc.staged, Diff: &diff}); err != nil {
				t.Fatal(err)
			}
			want := 0
			if !tc.valid || tc.staged {
				want = 1
			}
			if exitCode != want {
				t.Fatalf("exit = %d, want %d", exitCode, want)
			}
			got := auditGitReport(t, report)
			data, _ := json.Marshal(got)
			if !tc.valid && (!strings.Contains(string(data), skill) || got.Summary.TotalErrors == 0) {
				t.Fatalf("invalid replacement missing: %s", data)
			}
			if tc.staged && !strings.Contains(string(data), "replaced") {
				t.Fatalf("missing broken reference: %s", data)
			}
			if tc.valid && !tc.staged && got.Summary.TotalErrors != 0 {
				t.Fatalf("valid replacement: %s", data)
			}
		})
	}
}
