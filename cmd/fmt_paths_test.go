package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFmtDiscoverySkipsUnreadablePath(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("permissions are not enforced for root")
	}
	root := t.TempDir()
	path := filepath.Join(root, "commands", "unreadable.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# Example\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
	if f, err := os.Open(path); err == nil {
		_ = f.Close()
		t.Skip("permissions are not enforced on this filesystem")
	}
	good := filepath.Join(root, "commands", "good.md")
	original := []byte("---\nname: good\ndescription: Test\n---\n#  Example  \n")
	if err := os.WriteFile(good, original, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []fmtCommand{{}, {Args: []string{"commands"}}, {Args: []string{filepath.Join(root, "commands")}}} {
		_, err := collectFilesToFormat(&cmd, root, root, nil)
		if err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("selection: expected error naming %s, got %v", path, err)
		}
	}
	quiet := true
	err := runFmt(executionOptions{root: &root, quiet: &quiet}, &fmtCommand{Write: true, Args: []string{"commands"}})
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("format: expected error naming %s, got %v", path, err)
	}
	got, err := os.ReadFile(good)
	if err != nil || string(got) != string(original) {
		t.Fatalf("formatter changed eligible file before selection completed: %q, %v", got, err)
	}
	selected, err := collectFilesToFormat(&fmtCommand{Args: []string{"commands"}}, root, root, []string{"commands/unreadable.md"})
	if err != nil || len(selected) != 1 || selected[0] != good {
		t.Fatalf("excluded selection = %v, %v", selected, err)
	}
}
