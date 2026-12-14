package publication

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func bindForTest(t *testing.T, path string, baseline bool) *Destination {
	t.Helper()
	dest, err := Bind(path, baseline)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, dest.Close()) })
	return dest
}

func linkForTest(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
}

func requireContents(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, want, string(data))
}

func TestBoundParentSurvivesRetarget(t *testing.T) {
	for _, kind := range []string{"report", "baseline"} {
		t.Run(kind, func(t *testing.T) {
			dir, inputDir := t.TempDir(), t.TempDir()
			alias := filepath.Join(t.TempDir(), "alias")
			linkForTest(t, dir, alias)
			input := filepath.Join(inputDir, "file")
			require.NoError(t, os.WriteFile(input, []byte("input"), 0600))
			dest := bindForTest(t, filepath.Join(alias, "file"), kind == "baseline")
			require.NoError(t, os.Remove(alias))
			linkForTest(t, inputDir, alias)
			require.NoError(t, dest.Publish([]byte("published")))
			requireContents(t, filepath.Join(dir, "file"), "published")
			requireContents(t, input, "input")
		})
	}
}

func TestBoundStreamNeverReopensAlias(t *testing.T) {
	alias := filepath.Join(t.TempDir(), "stream")
	linkForTest(t, os.DevNull, alias)
	dest := bindForTest(t, alias, false)
	require.NoError(t, os.Remove(alias))
	require.NoError(t, os.WriteFile(alias, []byte("input"), 0600))
	require.NoError(t, dest.Publish([]byte("discarded")))
	requireContents(t, alias, "input")
}

func TestRejectChangedDestination(t *testing.T) {
	for _, kind := range []string{"report", "baseline"} {
		for _, change := range []string{"created", "replaced", "removed", "symlink", "mode"} {
			t.Run(kind+"/"+change, func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "artifact")
				input := filepath.Join(dir, "input")
				require.NoError(t, os.WriteFile(input, []byte("input"), 0600))
				if change != "created" {
					require.NoError(t, os.WriteFile(path, []byte("old"), 0600))
				}
				dest := bindForTest(t, path, kind == "baseline")
				switch change {
				case "mode":
					require.NoError(t, os.Chmod(path, 0400))
				case "symlink":
					require.NoError(t, os.Remove(path))
					linkForTest(t, input, path)
				case "removed":
					require.NoError(t, os.Remove(path))
				case "replaced":
					require.NoError(t, os.Remove(path))
					fallthrough
				case "created":
					require.NoError(t, os.Link(input, path))
				}
				require.Error(t, dest.Publish([]byte("new")))
				requireContents(t, input, "input")
				switch change {
				case "removed":
					require.NoFileExists(t, path)
				case "mode":
					requireContents(t, path, "old")
				default:
					requireContents(t, path, "input")
				}
				temps, err := filepath.Glob(filepath.Join(dir, ".cclint-*"))
				require.NoError(t, err)
				require.Empty(t, temps)
			})
		}
	}
}
