package cmd

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	unformatted := "---\nname: test\ndescription: Test agent\ntools:\n- Read\n---\n# Test  \nNext line\t\n"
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
	assert.Contains(t, string(formatted), "# Test  \nNext line\t\n")
	require.NoError(t, runFmt(opts, &fmtCommand{Write: true, Args: []string{path}}))
	files, err := filepath.Glob(filepath.Join(agentDir, ".cclint-recovery-*"))
	require.NoError(t, err)
	require.Len(t, files, 1)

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

	assertNoFormatterTemps(t, filepath.Dir(path))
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
	requireFormatExchangePlatform(t)
	root := t.TempDir()
	target := filepath.Join(root, "target.md")
	link := filepath.Join(root, "link.md")
	require.NoError(t, os.WriteFile(target, []byte("original"), 0o640))
	require.NoError(t, os.Symlink(target, link))
	original, err := readFormatSource(link)
	require.NoError(t, err)
	editor, err := os.OpenFile(link, os.O_WRONLY, 0)
	require.NoError(t, err)
	defer editor.Close()
	recovery, err := replaceFormattedFile(link, original, "formatted", exchangeFormatFiles)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(filepath.Base(recovery), ".cclint-recovery-"))
	retained, err := os.Stat(recovery)
	require.NoError(t, err)
	require.True(t, os.SameFile(original.info, retained))
	require.NoError(t, editor.Truncate(0))
	_, err = editor.WriteString("late editor save")
	require.NoError(t, err)
	saved, err := os.ReadFile(recovery)
	require.NoError(t, err)
	assert.Equal(t, "late editor save", string(saved))
	info, err := os.Stat(target)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o640), info.Mode().Perm())
	linkInfo, err := os.Lstat(link)
	require.NoError(t, err)
	assert.NotZero(t, linkInfo.Mode()&os.ModeSymlink)
	content, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "formatted", string(content))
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
	_, err = replaceFormattedFile(path, original, "replacement", func(source, target string) error {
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
		assert.False(t, strings.HasPrefix(entry.Name(), ".cclint-recovery-"), "left temporary %s", entry.Name())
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
		_, err = replaceFormattedFile(path, source, "formatted", os.Rename)
		require.ErrorContains(t, err, "changed during formatting")
		got, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, want, string(got))
		assertNoFormatterTemps(t, filepath.Dir(path))
	}
}

func requireFormatExchangePlatform(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("atomic exchange is unsupported on this platform")
	}
}

func TestAtomicFormatRecoversConcurrentSave(t *testing.T) {
	requireFormatExchangePlatform(t)
	tests := []struct {
		name string
		edit func(*testing.T, string)
		want string
		mode os.FileMode
	}{
		{"bytes", func(t *testing.T, path string) {
			require.NoError(t, os.WriteFile(path, []byte("editor changes"), 0o640))
		}, "editor changes", 0o640},
		{"replacement with identical bytes", func(t *testing.T, path string) {
			require.NoError(t, os.WriteFile(path+".new", []byte("original"), 0o640))
			require.NoError(t, os.Rename(path+".new", path))
		}, "original", 0o640},
		{"mode", func(t *testing.T, path string) {
			require.NoError(t, os.Chmod(path, 0o600))
		}, "original", 0o600},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "agent.md")
			require.NoError(t, os.WriteFile(path, []byte("original"), 0o640))
			original, err := readFormatSource(path)
			require.NoError(t, err)
			var recovery string
			returned, err := replaceFormattedFile(path, original, "formatted", func(source, target string) error {
				recovery = source
				tc.edit(t, target)
				return exchangeFormatFiles(source, target)
			})
			require.ErrorContains(t, err, "changed during formatting")
			require.NotEmpty(t, recovery)
			require.Equal(t, recovery, returned)
			require.ErrorContains(t, err, path)
			require.ErrorContains(t, err, recovery)
			got, err := os.ReadFile(recovery)
			require.NoError(t, err)
			assert.Equal(t, tc.want, string(got))
			info, err := os.Stat(recovery)
			require.NoError(t, err)
			assert.Equal(t, tc.mode, info.Mode().Perm())
			formatted, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, "formatted", string(formatted))
		})
	}
}

func TestAtomicFormatUnsupportedExchangePreservesOriginal(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "agent.md")
	require.NoError(t, os.WriteFile(path, []byte("original"), 0o640))
	original, err := readFormatSource(path)
	require.NoError(t, err)
	unsupported := errors.New("atomic exchange unsupported")
	_, err = replaceFormattedFile(path, original, "formatted", func(_, _ string) error { return unsupported })
	require.ErrorIs(t, err, unsupported)
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "original", string(got))
	assertNoFormatterTemps(t, root)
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

type fmtFailWriter struct {
	remaining int
	err       error
}

func (w *fmtFailWriter) Write(p []byte) (int, error) {
	if w.remaining == 0 {
		return 0, w.err
	}
	w.remaining--
	return len(p), nil
}

func TestFormatterOutputFailures(t *testing.T) {
	root := t.TempDir()
	first, second := filepath.Join(root, "one.md"), filepath.Join(root, "two.md")
	for _, path := range []string{first, second} {
		require.NoError(t, os.WriteFile(path, []byte("body"), 0o600))
	}
	opts := executionOptions{root: &root, quiet: ptr(false)}
	fail := errors.New("stdout failed")
	savedExit := exitFunc
	t.Cleanup(func() { exitFunc = savedExit })
	exitFunc = func(code int) { t.Fatalf("unexpected check-mode exit %d", code) }

	for _, tc := range []struct {
		name string
		cmd  fmtCommand
	}{
		{"preview", fmtCommand{}},
		{"diff", fmtCommand{Diff: true}},
		{"check", fmtCommand{Check: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := tc.cmd
			cmd.Type, cmd.Args = "agent", []string{first, second}
			for _, remaining := range []int{0, 1, 2} {
				cmd.stdout = &fmtFailWriter{remaining: remaining, err: fail}
				require.ErrorIs(t, runFmt(opts, &cmd), fail)
				cmd.stdout = &fmtFailWriter{remaining: remaining}
				require.ErrorIs(t, runFmt(opts, &cmd), io.ErrShortWrite)
			}
		})
	}
	require.NoError(t, os.WriteFile(first, []byte("body\n"), 0o600))
	opts.verbose = ptr(true)
	cmd := &fmtCommand{Type: "agent", Args: []string{first}, stdout: &fmtFailWriter{err: fail}}
	require.ErrorIs(t, runFmt(opts, cmd), fail)
	assertNoFormatterTemps(t, root)
}

func TestFormatterFailedConfirmationReportsRecovery(t *testing.T) {
	requireFormatExchangePlatform(t)
	root := t.TempDir()
	path := filepath.Join(root, "one.md")
	require.NoError(t, os.WriteFile(path, []byte("body"), 0o600))
	cmd := &fmtCommand{Type: "agent", Write: true, Args: []string{path}, stdout: &fmtFailWriter{}}
	err := runFmt(executionOptions{root: &root, quiet: ptr(false)}, cmd)
	require.ErrorIs(t, err, io.ErrShortWrite)
	require.ErrorContains(t, err, "formatted "+path)
	files, globErr := filepath.Glob(filepath.Join(root, ".cclint-recovery-*"))
	require.NoError(t, globErr)
	require.Len(t, files, 1)
	require.ErrorContains(t, err, filepath.Base(files[0]))
	require.Equal(t, "body", readFmtContents(t, files[0]))
	require.Equal(t, "body\n", readFmtContents(t, path))
}

func readFmtContents(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(body)
}
