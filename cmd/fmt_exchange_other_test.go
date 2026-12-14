//go:build !darwin && !linux

package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAtomicFormatUnsupportedPlatform(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "agent.md")
	require.NoError(t, os.WriteFile(path, []byte("original"), 0o600))
	original, err := readFormatSource(path)
	require.NoError(t, err)
	_, err = replaceFormattedFile(path, original, "formatted", exchangeFormatFiles)
	require.ErrorContains(t, err, "unsupported")
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "original", string(got))
	assertNoFormatterTemps(t, root)
}
