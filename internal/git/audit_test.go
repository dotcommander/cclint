//go:build unix

package git

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Serial: the fake git executable requires a process-wide PATH override.
func TestAuditGitProbes(t *testing.T) {
	root := t.TempDir()
	script := `#!/bin/sh
case "$AUDIT_GIT_MODE" in
  failure) echo 'probe failed' >&2; exit 128 ;;
  empty) echo; exit 0 ;;
  outside) echo 'fatal: not a git repository' >&2; exit 128 ;;
  stdout) exec dd if=/dev/zero bs=65536 count=257 2>/dev/null ;;
  stderr)
    if [ "$2" = --show-toplevel ]; then pwd; exit 0; fi
    if [ "$1" = rev-parse ]; then exec dd if=/dev/zero bs=65536 count=2 >&2; fi
    exit 0 ;;
esac
exit 2
`
	if err := os.WriteFile(filepath.Join(root, "git"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+":/usr/bin:/bin")
	for _, mode := range []string{"failure", "outside"} {
		t.Setenv("AUDIT_GIT_MODE", mode)
		for _, selectChanges := range []func(string) (FileChanges, error){GetStagedChanges, GetChangedFileChanges} {
			_, err := selectChanges(root)
			if err == nil || errors.Is(err, ErrNotGitRepo) != (mode == "outside") || !strings.Contains(err.Error(), "--show-toplevel") {
				t.Fatalf("%s: unexpected root probe result: %v", mode, err)
			}
		}
		for _, selectFiles := range []func(string) ([]string, error){GetStagedFiles, GetChangedFiles} {
			files, err := selectFiles(root)
			if len(files) != 0 || (err == nil) != (mode == "outside") {
				t.Fatalf("%s: legacy result = %v, %v", mode, files, err)
			}
		}
	}

	t.Setenv("AUDIT_GIT_MODE", "empty")
	if top, err := RepositoryRoot(root); top != "" || err == nil {
		t.Fatalf("empty Git root accepted: %q, %v", top, err)
	}
	t.Setenv("AUDIT_GIT_MODE", "stdout")
	if top, err := RepositoryRoot(root); top != "" || !errors.Is(err, errGitOutputLimit) {
		t.Fatalf("oversized stdout: root bytes = %d, err = %v", len(top), err)
	}
	t.Setenv("AUDIT_GIT_MODE", "stderr")
	if _, err := GetChangedFileChanges(root); !errors.Is(err, errGitOutputLimit) {
		t.Fatalf("oversized HEAD stderr must not trigger unborn fallback: %v", err)
	}
}
