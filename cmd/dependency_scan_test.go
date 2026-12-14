package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dotcommander/cclint/internal/discovery"
)

func TestReferencedInputsProtectedAtPublication(t *testing.T) {
	for _, tc := range []struct {
		component, contents, alias string
		selected, baseline         bool
	}{
		{".claude-plugin/plugin.json", `{"name":"example","readme":"./README.md"}`, "direct", true, false},
		{".claude-plugin/plugin.json", `{"name":"example","readme":"./README.md"}`, "hardlink", false, true},
		{".claude-plugin/plugin.json", `{"name":"example","readme":"./README.md"}`, "symlink", false, false},
		{"rules/example.md", "@../README.md\n", "hardlink", true, false},
		{"rules/example.md", "@~/README.md\n", "symlink", false, false},
		{"rules/example.md", "@~/README.md\n", "direct", true, true},
	} {
		t.Run(tc.component+"/"+tc.alias, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("HOME", root)
			t.Setenv("USERPROFILE", root)
			auditGitWrite(t, root, tc.component, tc.contents)
			target := filepath.Join(root, "README.md")
			requireWriteFile(t, target, "preserve dependency")
			dest := filepath.Join(root, "alias.json")
			switch tc.alias {
			case "direct":
				dest = target
			case "symlink":
				if err := os.Symlink(target, dest); err != nil {
					t.Skip(err)
				}
			case "hardlink":
				if err := os.Link(target, dest); err != nil {
					t.Skip(err)
				}
			}
			other := filepath.Join(root, "other.json")
			requireWriteFile(t, other, "prior artifact")
			report, base := dest, other
			if tc.baseline {
				report, base = other, dest
			}
			format, create := "json", true
			opts := executionOptions{root: &root, format: &format, output: &report, baselinePath: &base, baselineCreate: &create}
			cmd := &lintCommand{}
			if tc.selected {
				cmd.Paths = []string{filepath.Join(root, tc.component)}
			}
			if err := runRootCommand(opts, cmd); err == nil || !strings.Contains(err.Error(), "overwrite input") || !strings.Contains(err.Error(), target) {
				t.Fatalf("expected dependency collision for %s, got %v", target, err)
			}
			requireAuditContents(t, target, "preserve dependency")
			requireAuditContents(t, dest, "preserve dependency")
			requireAuditContents(t, other, "prior artifact")
		})
	}
}

func TestSkillScanFailuresPreventPublication(t *testing.T) {
	for _, tc := range []struct {
		path            string
		directory, deny bool
	}{
		{"scripts/run.sh", false, true},
		{"assets/private", true, true},
		{"references/guide.txt", false, false},
		{"assets/large.md", false, false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			root := t.TempDir()
			const skill = "skills/example/SKILL.md"
			auditGitWrite(t, root, skill, "---\nname: example\ndescription: Test skill.\n---\n[guide](references/guide.txt)\n")
			rel := "skills/example/" + tc.path
			path := filepath.Join(root, rel)
			if tc.directory {
				auditGitWrite(t, root, rel+"/data.md", "data")
			} else {
				auditGitWrite(t, root, rel, "data")
			}
			if tc.deny {
				if err := os.Chmod(path, 0); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := os.Chmod(path, 0700); err != nil {
						t.Error(err)
					}
				})
				var err error
				if tc.directory {
					_, err = os.ReadDir(path)
				} else {
					_, err = os.ReadFile(path)
				}
				if err == nil {
					t.Skip("runner bypasses filesystem permissions")
				}
			} else if err := os.Truncate(path, discovery.MaxComponentFileBytes+1); err != nil {
				t.Fatal(err)
			}
			report, base := filepath.Join(root, "report.json"), filepath.Join(root, "baseline.json")
			requireWriteFile(t, report, "old report")
			requireWriteFile(t, base, "old baseline")
			format, create := "json", true
			opts := executionOptions{root: &root, format: &format, output: &report, baselinePath: &base, baselineCreate: &create}
			commands := []*lintCommand{{Paths: []string{filepath.Join(root, skill)}}, {Paths: []string{"skills"}}}
			if tc.path == "assets/large.md" {
				auditGit(t, root, "init", "-q")
				auditGitWrite(t, root, "skills/example/references/changed.md", "changed")
				auditGit(t, root, "add", "-f", "skills/example/references/changed.md")
				staged := true
				commands = append(commands, &lintCommand{Staged: &staged})
			}
			for _, cmd := range commands {
				if err := runRootCommand(opts, cmd); err == nil || !strings.Contains(err.Error(), tc.path) {
					t.Fatalf("expected operational failure for %s with %+v, got %v", path, cmd, err)
				}
				requireAuditContents(t, report, "old report")
				requireAuditContents(t, base, "old baseline")
			}
			cfg, err := json.Marshal(map[string][]string{"exclude": {rel}})
			if err != nil {
				t.Fatal(err)
			}
			requireWriteFile(t, filepath.Join(root, ".cclintrc.json"), string(cfg))
			for _, cmd := range commands {
				if err := runRootCommand(opts, cmd); err != nil {
					t.Fatalf("excluded path still failed: %v", err)
				}
			}
		})
	}
}
