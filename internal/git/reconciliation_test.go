package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestChangedFilesReconcileUntrackedReplacement(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		c := exec.CommandContext(t.Context(), "git", args...)
		c.Dir = root
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-q")
	git("config", "--local", "core.excludesFile", os.DevNull)
	if err := os.MkdirAll(filepath.Join(root, "agents"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"replace[1].md", "gone.md", "gone2.md"} {
		if err := os.WriteFile(filepath.Join(root, "agents", name), []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "-f", "agents")
	git("-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "fixture")
	git("rm", "-q", "--", ":(literal)agents/replace[1].md", "agents/gone.md", "agents/gone2.md")
	replacement := filepath.Join(root, "agents", "replace[1].md")
	if err := os.MkdirAll(filepath.Dir(replacement), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(replacement, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	diff, err := GetChangedFileChanges(root)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(diff.Files, []string{replacement}) || !reflect.DeepEqual(diff.DeletedFiles, []string{"agents/gone.md", "agents/gone2.md"}) {
		t.Fatalf("diff = %+v", diff)
	}
	staged, err := GetStagedChanges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(staged.Files) != 0 || !reflect.DeepEqual(staged.DeletedFiles, []string{"agents/gone.md", "agents/gone2.md", "agents/replace[1].md"}) {
		t.Fatalf("staged = %+v", staged)
	}
}
