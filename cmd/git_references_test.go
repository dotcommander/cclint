package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func assertEmptyGitReport(t *testing.T, path string) {
	t.Helper()
	got := auditGitReport(t, path)
	require.NotNil(t, got.Results, "results must be []")
	require.Empty(t, got.Results)
	s := got.Summary
	require.Zero(t, s.TotalFiles)
	require.Zero(t, s.SuccessfulFiles)
	require.Zero(t, s.FailedFiles)
	require.Zero(t, s.TotalErrors)
	require.Zero(t, s.TotalWarnings)
	require.Zero(t, s.TotalSuggestions)
}

func gitFixture(t *testing.T, root string) executionOptions {
	t.Helper()
	auditGit(t, root, "init", "-q")
	auditGit(t, root, "config", "--local", "core.excludesFile", os.DevNull)
	format, create := "json", true
	dir := t.TempDir()
	report, baseline := filepath.Join(dir, "report.json"), filepath.Join(dir, "baseline.json")
	return executionOptions{root: &root, output: &report, format: &format, baselineCreate: &create, baselinePath: &baseline}
}

func TestGitSkillReferenceSelection(t *testing.T) {
	root := t.TempDir()
	opts := gitFixture(t, root)
	const skill = "skills/router/SKILL.md"
	const ref = "skills/router/references/routes.md"
	const ghost = "| Trigger | Skill |\n|---|---|\n| review | missing-route-fixture |\n"
	const body = "---\nname: router\ndescription: Use this skill when routing a request to a reviewer.\n---\n\n[Routes](references/routes.md)\n"
	auditGitWrite(t, root, "commands/deleted.md", "old")
	auditGitWrite(t, root, skill, body)
	auditGitWrite(t, root, ref, "Original\n")
	auditGitWrite(t, root, "agents/unselected.md", "---\nunclosed")
	auditGitCommit(t, root)

	run := func(staged bool) string {
		t.Helper()
		diff := !staged
		require.NoError(t, runGitLint(opts, &lintCommand{Staged: &staged, Diff: &diff}))
		report := auditGitReport(t, *opts.output)
		seen := map[string]bool{}
		for _, result := range report.Results {
			require.False(t, seen[result.File], "duplicate result %s", result.File)
			seen[result.File] = true
		}
		require.True(t, seen[skill])
		require.False(t, seen["agents/unselected.md"])
		data, err := os.ReadFile(*opts.output)
		require.NoError(t, err)
		return string(data)
	}
	auditGitWrite(t, root, ref, ghost)
	require.Contains(t, run(false), "non-existent skill 'missing-route-fixture'")
	auditGit(t, root, "rm", "-f", "--", ref)
	auditGitWrite(t, root, ref, ghost+"[Nested](references/deeper.md)\n")
	staged := run(true)
	require.Contains(t, staged, "references/routes.md is mentioned but does not exist")
	require.NotContains(t, staged, "missing-route-fixture")
	require.NotContains(t, staged, "Reference chain detected")
	diff := run(false)
	require.Contains(t, diff, "missing-route-fixture")
	require.NotContains(t, diff, "references/routes.md is mentioned but does not exist")

	auditGitWrite(t, root, "skills/router/references/extra.md", "Orphan\n")
	auditGitWrite(t, root, "agents/selected.md", "---\nunclosed")
	auditGitWrite(t, root, skill, body+"Updated\n")
	mixed := run(false)
	require.Contains(t, mixed, "references/extra.md exists but is not mentioned")
	require.Contains(t, mixed, "agents/selected.md")

	// The reference deletion is still staged despite its working-tree recreation.
	auditGit(t, root, "rm", "--", "commands/deleted.md")
	auditGit(t, root, "add", "-f", "--", "agents/selected.md")
	stage, kind := true, "command"
	require.NoError(t, runGitLint(opts, &lintCommand{Staged: &stage, Type: &kind}))
	files := map[string]string{}
	for _, result := range auditGitReport(t, *opts.output).Results {
		require.NotContains(t, files, result.File)
		files[result.File] = result.Type
	}
	require.Contains(t, files, "agents/unselected.md")
	require.Equal(t, "command", files["agents/selected.md"])
	require.NotContains(t, files, "commands/deleted.md")
	data, err := os.ReadFile(*opts.output)
	require.NoError(t, err)
	require.Contains(t, string(data), "references/routes.md is mentioned but does not exist")
	require.NotContains(t, string(data), "missing-route-fixture")
}

func TestEmptyGitPublication(t *testing.T) {
	root := t.TempDir()
	opts := gitFixture(t, root)
	auditGitWrite(t, root, ".cclintrc.json", `{"exclude":["skills/router/references/**"]}`)
	auditGitCommit(t, root)
	staged := true
	cmd := &lintCommand{Staged: &staged}
	report, baseline := *opts.output, *opts.baselinePath
	requireWriteFile(t, report, "stale")
	require.NoError(t, runGitLint(opts, cmd))
	assertEmptyGitReport(t, report)
	require.NoFileExists(t, baseline)

	auditGitWrite(t, root, "skills/router/references/routes.md", "Excluded\n")
	auditGit(t, root, "add", "-f", "skills")
	requireWriteFile(t, baseline, "previous snapshot")
	for _, format := range []string{"json", "markdown", "console"} {
		opts.format = &format
		requireWriteFile(t, report, "stale")
		require.NoError(t, runGitLint(opts, cmd))
		data, err := os.ReadFile(report)
		require.NoError(t, err)
		switch format {
		case "json":
			assertEmptyGitReport(t, report)
		case "markdown":
			require.Contains(t, string(data), "| Files Scanned | 0 |")
		case "console":
			require.Equal(t, "No files to lint\n", string(data))
		}
	}
	quiet := true
	opts.quiet = &quiet
	requireWriteFile(t, report, "preserved")
	require.NoError(t, runGitLint(opts, cmd))
	data, err := os.ReadFile(report)
	require.NoError(t, err)
	require.Equal(t, "preserved", string(data))
	quiet = false
	opts.output = &baseline
	require.ErrorContains(t, runGitLint(opts, cmd), "report and baseline")
	data, err = os.ReadFile(baseline)
	require.NoError(t, err)
	require.Equal(t, "previous snapshot", string(data))
}

func TestGitUnavailableStagedInputs(t *testing.T) {
	root := t.TempDir()
	opts := gitFixture(t, root)
	auditGitWrite(t, root, ".cclintrc.json", `{"exclude":["agents/excluded.md"]}`)
	ignored := []string{"agents/excluded.md", ".claude/notes.md"}
	eligible := []string{"agents/selected.md", "skills/router/references/routes.md"}
	for _, path := range append(ignored, eligible...) {
		auditGitWrite(t, root, path, "original")
	}
	auditGitCommit(t, root)
	change := func(paths []string) {
		t.Helper()
		for _, path := range paths {
			auditGitWrite(t, root, path, "changed")
			auditGit(t, root, "add", "-f", "--", path)
			require.NoError(t, os.Remove(filepath.Join(root, path)))
		}
	}
	change(ignored)
	staged := true
	cmd := &lintCommand{Staged: &staged}
	require.NoError(t, runGitLint(opts, cmd))
	assertEmptyGitReport(t, *opts.output)
	change(eligible)
	requireWriteFile(t, *opts.output, "previous")
	requireWriteFile(t, *opts.baselinePath, "previous")
	err := runGitLint(opts, cmd)
	require.ErrorContains(t, err, "missing from working tree")
	for _, path := range eligible {
		require.ErrorContains(t, err, path)
	}
	for _, path := range ignored {
		require.NotContains(t, err.Error(), path)
	}
	for _, path := range []string{*opts.output, *opts.baselinePath} {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, "previous", string(data))
	}
}

func TestGitRootWhitespaceIsolation(t *testing.T) {
	parent := t.TempDir()
	var opts executionOptions
	for _, name := range []string{"repo", "repo "} {
		root := filepath.Join(parent, name)
		require.NoError(t, os.Mkdir(root, 0700))
		opts = gitFixture(t, root)
		path := "agents/" + strings.ReplaceAll(name, " ", "-space") + ".md"
		auditGitWrite(t, root, path, "---\nunclosed")
		auditGit(t, root, "add", "-f", "--", path)
	}
	staged := true
	cmd := &lintCommand{Staged: &staged}
	require.NoError(t, runGitLint(opts, cmd))
	got := auditGitReport(t, *opts.output)
	require.Len(t, got.Results, 1)
	require.Equal(t, "agents/repo-space.md", got.Results[0].File)

	t.Chdir(filepath.Join(*opts.root, "agents"))
	opts.root = nil
	require.NoError(t, runGitLint(opts, cmd))
	got = auditGitReport(t, *opts.output)
	require.Len(t, got.Results, 1)
	require.Equal(t, "agents/repo-space.md", got.Results[0].File)
}
