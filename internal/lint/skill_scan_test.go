package lint

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillScanBounds(t *testing.T) {
	for _, kind := range []string{"depth", "count"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "skills", "example")
			write := func(name string) {
				t.Helper()
				path := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("body"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("SKILL.md")
			write("fixtures/skipped.md")
			var overflow, want string
			switch kind {
			case "depth":
				write(strings.Repeat("d/", maxSkillContentWalkDepth-1) + "accepted.md")
				overflow = strings.Repeat("d/", maxSkillContentWalkDepth) + "extra.md"
				want = "depth limit of 8"
			case "count":
				for i := 0; i < maxSkillContentFiles; i++ {
					write(fmt.Sprintf("%03d.txt", i))
				}
				overflow = "extra.md"
				want = "limit of 200 files"
			}
			run := func(exclude ...string) error {
				inputs := LinterOptions{}.inputsOrDefault()
				l := NewSkillLinter(root)
				observeDependencies(l, inputs, exclude, nil)
				l.ValidateBestPractices("skills/example/SKILL.md", "body", nil)
				return inputs.scanFailure()
			}
			if err := run(); err != nil {
				t.Fatalf("at bound: %v", err)
			}
			write(overflow)
			if err := run(); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("above bound: %v", err)
			}
			if err := run("skills/example/" + overflow); err != nil {
				t.Fatalf("excluded overflow: %v", err)
			}
		})
	}
}

func TestSkillScanDisappearingPaths(t *testing.T) {
	root := t.TempDir()
	l := NewSkillLinter(root)
	inputs := LinterOptions{}.inputsOrDefault()
	observeDependencies(l, inputs, nil, nil)
	skill := filepath.Join(root, "SKILL.md")
	l.validateSkillDirectory(skill, "[missing](references/missing.md)")
	if err := inputs.scanFailure(); err != nil {
		t.Fatalf("optional directory or missing link: %v", err)
	}

	// Simulate removal after eligibility was established, without relying on permissions.
	scripts := filepath.Join(root, "scripts")
	if _, err := readScriptPrefix(filepath.Join(scripts, "missing.sh")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("header: %v", err)
	}
	l.validateScriptsDirectory(scripts)
	l.scanSkillDirectory(filepath.Join(root, "gone"), skill, newSkillContentScan())
	err := inputs.scanFailure()
	if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), scripts) || !strings.Contains(err.Error(), filepath.Join(root, "gone")) {
		t.Fatalf("incomplete traversal: %v", err)
	}
}
