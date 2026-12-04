package discovery

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoveryRejectsNamedPipe(t *testing.T) {
	t.Parallel()
	mkfifo, err := exec.LookPath("mkfifo")
	if err != nil {
		t.Skip("mkfifo unavailable")
	}
	root := t.TempDir()
	path := filepath.Join(root, "agents", "pipe.md")
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command(mkfifo, path).Run(); err != nil {
		t.Fatal(err)
	}
	fd := NewFileDiscovery(root, false)
	for _, discover := range []func() ([]File, error){fd.DiscoverFiles, fd.DiscoverPaths} {
		if _, err := discover(); err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("expected diagnostic for %s, got %v", path, err)
		}
	}
	if _, err := ValidateFilePath(path); err == nil || !strings.Contains(err.Error(), "not a regular") {
		t.Fatalf("explicit FIFO selection: %v", err)
	}
}
