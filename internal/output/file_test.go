package output

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/require"
)

func TestReportPublication(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report")
	link := filepath.Join(dir, "link")
	require.NoError(t, os.Symlink("report", link))
	require.NoError(t, writeReport(link, []byte("first")))
	require.NoError(t, os.Chmod(path, 0640))
	failure := errors.New("interrupted report")
	require.ErrorIs(t, publishReport(link, io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(failure))), failure)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "first", string(data))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.NoError(t, writeReport(link, []byte("next")))
	target, err := os.Readlink(link)
	require.NoError(t, err)
	require.Equal(t, "report", target)
	data, err = os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "next", string(data))
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0640), info.Mode().Perm())
}

func TestReportPublicationNonRegularTarget(t *testing.T) {
	require.NoError(t, writeReport(os.DevNull, []byte("discarded")))

	link := filepath.Join(t.TempDir(), "null-link")
	require.NoError(t, os.Symlink(os.DevNull, link))
	require.NoError(t, writeReport(link, []byte("discarded")))
}
