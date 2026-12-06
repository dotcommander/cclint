package cmd

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCollectFilesToFormatPrecedence(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	explicit := filepath.Join(root, "explicit.md")
	argument := filepath.Join(root, "argument.md")
	require.NoError(t, os.WriteFile(explicit, []byte("explicit"), 0o600))
	require.NoError(t, os.WriteFile(argument, []byte("argument"), 0o600))

	got, err := collectFilesToFormat(&fmtCommand{
		Files: []string{explicit},
		Args:  []string{argument},
	}, root, root, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{explicit}, got)

	got, err = collectFilesToFormat(&fmtCommand{Args: []string{"agents", argument}}, root, root, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{argument}, got, "path arguments must take precedence over component types")
}

func TestCollectFilesToFormatUsesFormatterCapability(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	agentDir := filepath.Join(root, ".claude", "agents")
	outputStyleDir := filepath.Join(root, ".claude", "output-styles")
	require.NoError(t, os.MkdirAll(agentDir, 0o755))
	require.NoError(t, os.MkdirAll(outputStyleDir, 0o755))
	agent := filepath.Join(agentDir, "agent.md")
	outputStyle := filepath.Join(outputStyleDir, "style.md")
	require.NoError(t, os.WriteFile(agent, []byte("# Agent\n"), 0o600))
	require.NoError(t, os.WriteFile(outputStyle, []byte("# Style\n"), 0o600))

	got, err := collectFilesToFormat(&fmtCommand{Args: []string{"agents"}}, root, root, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{agent}, got, "component selection must use the formatter capability registry")

	_, err = collectFilesToFormat(&fmtCommand{Args: []string{"output-styles"}}, root, root, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot access "+filepath.Join(root, "output-styles"),
		"output styles must remain filesystem arguments rather than formatter component selectors")
}

func TestCollectFilesToFormatExpandsDirectories(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	nested := filepath.Join(root, "nested")
	require.NoError(t, os.Mkdir(nested, 0o755))
	first := filepath.Join(root, "first.md")
	second := filepath.Join(nested, "second.MD")
	require.NoError(t, os.WriteFile(first, nil, 0o600))
	require.NoError(t, os.WriteFile(second, nil, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "ignore.txt"), nil, 0o600))

	got, err := collectFilesToFormat(&fmtCommand{Args: []string{root}}, root, root, nil)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{first, second}, got)
}

func TestRunFmtWriteAndCheckModes(t *testing.T) {
	root := t.TempDir()
	agentDir := filepath.Join(root, ".claude", "agents")
	require.NoError(t, os.MkdirAll(agentDir, 0o755))
	path := filepath.Join(agentDir, "test.md")
	unformatted := "---\nname: test\ndescription: Test agent\ntools:\n- Read\n---\n# Test\n"
	require.NoError(t, os.WriteFile(path, []byte(unformatted), 0o600))

	exited := 0
	originalExit := exitFunc
	t.Cleanup(func() { exitFunc = originalExit })
	exitFunc = func(code int) { exited = code }

	quiet := true
	opts := executionOptions{root: &root, quiet: &quiet}
	require.NoError(t, runFmt(opts, &fmtCommand{Check: true, Args: []string{path}}))
	assert.Equal(t, 1, exited)

	exited = 0
	require.NoError(t, runFmt(opts, &fmtCommand{Write: true, Args: []string{path}}))
	assert.Zero(t, exited)
	formatted, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.NotEqual(t, unformatted, string(formatted))

	require.NoError(t, runFmt(opts, &fmtCommand{Check: true, Args: []string{path}}))
	assert.Zero(t, exited)
}

func TestEmitFormattedModePrecedence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.md")
	require.NoError(t, os.WriteFile(path, []byte("original\n"), 0o600))

	original, err := readFormatSource(path)
	require.NoError(t, err)

	stdout := captureFile(t, os.Stdout, func() {
		require.NoError(t, emitFormatted(executionOptions{}, &fmtCommand{Check: true, Diff: true, Write: true}, path, path, original, "formatted\n"))
	})
	assert.Equal(t, path+" needs formatting\n", stdout)
	contents, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "original\n", string(contents), "check must take precedence over diff and write")

	stdout = captureFile(t, os.Stdout, func() {
		require.NoError(t, emitFormatted(executionOptions{}, &fmtCommand{Diff: true, Write: true}, path, path, original, "formatted\n"))
	})
	assert.Contains(t, stdout, "--- "+path)
	contents, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "original\n", string(contents), "diff must take precedence over write")

	require.NoError(t, emitFormatted(executionOptions{quiet: ptr(true)}, &fmtCommand{Write: true}, path, path, original, "formatted\n"))
	contents, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "formatted\n", string(contents))
}

func TestRunFmtConfiguredQuietControlsDiagnostics(t *testing.T) {
	t.Parallel()
	// The child owns process output so parallel cases never replace shared stderr.
	if root := os.Getenv("CCLINT_FMT_DIAGNOSTICS_ROOT"); root != "" {
		opts := executionOptions{root: &root}
		if os.Getenv("CCLINT_FMT_DIAGNOSTICS_QUIET") == "false" {
			opts.quiet = ptr(false)
		}
		require.NoError(t, runFmt(opts, &fmtCommand{Args: []string{filepath.Join(root, "notes.txt")}}))
		os.Exit(0)
	}
	if testing.Short() {
		t.Skip("subprocess formatter diagnostics")
	}
	for _, tc := range []struct {
		name     string
		cliQuiet string
	}{
		{"configured quiet", ""},
		{"explicit CLI override", "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(root, ".cclintrc.yaml"), []byte("quiet: true\nverbose: true\n"), 0o600))
			nonMarkdown := filepath.Join(root, "notes.txt")
			require.NoError(t, os.WriteFile(nonMarkdown, []byte("notes"), 0o600))
			child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestRunFmtConfiguredQuietControlsDiagnostics$")
			child.Env = append(os.Environ(), "CCLINT_FMT_DIAGNOSTICS_ROOT="+root, "CCLINT_FMT_DIAGNOSTICS_QUIET="+tc.cliQuiet)
			out, err := child.CombinedOutput()
			require.NoError(t, err, "%s", out)
			if tc.cliQuiet == "false" {
				assert.Contains(t, string(out), "Skipping "+nonMarkdown)
			} else {
				assert.Empty(t, out, "configured quiet must suppress diagnostics even with verbose enabled")
			}
		})
	}
}

func TestResolveFileTypeOverride(t *testing.T) {
	cmd := &fmtCommand{Type: "agent"}
	fileType, skip, err := resolveFileType(executionOptions{}, cmd, "irrelevant", "irrelevant", t.TempDir())
	require.NoError(t, err)
	assert.False(t, skip)
	assert.Equal(t, "agent", fileType.String())

	cmd.Type = "invalid"
	_, _, err = resolveFileType(executionOptions{}, cmd, "irrelevant", "irrelevant", t.TempDir())
	require.Error(t, err)
}

func TestAtomicFormatReplacementPreservesModeAndLink(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target.md")
	link := filepath.Join(root, "link.md")
	require.NoError(t, os.WriteFile(target, []byte("original"), 0o640))
	require.NoError(t, os.Symlink(target, link))
	original, err := readFormatSource(link)
	require.NoError(t, err)
	require.NoError(t, replaceFormattedFile(link, original, "formatted", os.Rename))
	info, err := os.Stat(target)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o640), info.Mode().Perm())
	linkInfo, err := os.Lstat(link)
	require.NoError(t, err)
	assert.NotZero(t, linkInfo.Mode()&os.ModeSymlink)
	content, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "formatted", string(content))
	assertNoFormatterTemps(t, root)
}

func TestAtomicFormatFailedRenamePreservesOriginal(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "original.md")
	require.NoError(t, os.WriteFile(path, []byte("original"), 0o640))
	canonicalPath, err := filepath.EvalSymlinks(path)
	require.NoError(t, err)
	failure := errors.New("injected rename failure")
	original, err := readFormatSource(path)
	require.NoError(t, err)
	err = replaceFormattedFile(path, original, "replacement", func(source, target string) error {
		assert.Equal(t, filepath.Dir(canonicalPath), filepath.Dir(source))
		assert.Equal(t, canonicalPath, target)
		prepared, readErr := os.ReadFile(source)
		require.NoError(t, readErr)
		assert.Equal(t, "replacement", string(prepared))
		return failure
	})
	require.ErrorIs(t, err, failure)
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "original", string(content))
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o640), info.Mode().Perm())
	assertNoFormatterTemps(t, root)
}

func assertNoFormatterTemps(t *testing.T, root string) {
	t.Helper()
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	for _, entry := range entries {
		assert.False(t, strings.HasPrefix(entry.Name(), ".cclint-fmt-"), "left temporary %s", entry.Name())
	}
}

func TestAtomicFormatRefusesStaleInput(t *testing.T) {
	for _, replace := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "agent.md")
		require.NoError(t, os.WriteFile(path, []byte("original"), 0600))
		source, err := readFormatSource(path)
		require.NoError(t, err)
		want := "editor changes"
		if replace {
			want = "original"
			require.NoError(t, os.WriteFile(path+".new", []byte(want), 0600))
			require.NoError(t, os.Rename(path+".new", path))
		} else {
			require.NoError(t, os.WriteFile(path, []byte(want), 0600))
		}
		require.ErrorContains(t, replaceFormattedFile(path, source, "formatted", os.Rename), "changed during formatting")
		got, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, want, string(got))
		assertNoFormatterTemps(t, filepath.Dir(path))
	}
}

func TestFmtWriteParentRelativeFromSymlinkedCwd(t *testing.T) {
	base := t.TempDir()
	logicalRoot := filepath.Join(base, "workspace")
	agentsDir := filepath.Join(logicalRoot, "agents")
	realWork := filepath.Join(base, "real-work")
	linkWork := filepath.Join(logicalRoot, "work")
	require.NoError(t, os.MkdirAll(agentsDir, 0o755))
	require.NoError(t, os.MkdirAll(realWork, 0o755))
	require.NoError(t, os.Symlink(realWork, linkWork))

	agentFile := filepath.Join(agentsDir, "sample.md")
	unformatted := "---\nmodel: sonnet\nname: sample\ndescription: Review code.\n---\nBody\n"
	require.NoError(t, os.WriteFile(agentFile, []byte(unformatted), 0o600))

	t.Chdir(linkWork)
	t.Setenv("PWD", linkWork)

	changed, err := formatOneFile(executionOptions{quiet: ptr(true)}, &fmtCommand{Write: true}, "../agents/sample.md", logicalRoot)
	require.NoError(t, err)
	assert.True(t, changed)

	got, err := os.ReadFile(agentFile)
	require.NoError(t, err)
	assert.NotEqual(t, unformatted, string(got))
	assert.Contains(t, string(got), "name: sample\n")
}
