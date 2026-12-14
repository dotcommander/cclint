package discovery

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverPathsPreservesFullDiscoveryMetadata(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, rel := range []string{".claude/agents/b.md", ".claude/agents/a.md", "commands/c.md", "commands/skip.md"} {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("body"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fd := NewFileDiscovery(root, false).WithExclude([]string{"commands/skip.md"})
	paths, err := fd.DiscoverPathsOfTypes(map[FileType]bool{FileTypeCommand: true, FileTypeAgent: true})
	if err != nil {
		t.Fatal(err)
	}
	full, err := fd.DiscoverFilesOfTypes(map[FileType]bool{FileTypeCommand: true, FileTypeAgent: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 3 || len(full) != len(paths) {
		t.Fatalf("paths %v; full %v; want three files", paths, full)
	}
	for i, path := range paths {
		if path.Path != full[i].Path || path.RelPath != full[i].RelPath || path.Type != full[i].Type || path.Size != full[i].Size {
			t.Fatalf("metadata/order differs at %d: path %+v full %+v", i, path, full[i])
		}
		if path.Contents != "" || full[i].Contents != "body" {
			t.Fatalf("content mode differs at %d: path %q full %q", i, path.Contents, full[i].Contents)
		}
	}
}

func TestDiscoverPathsSkipsUnreadableFile(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("permissions are not enforced for root")
	}
	root := t.TempDir()
	path := filepath.Join(root, "commands", "unreadable.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("body"), 0o600); err != nil {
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
	fd := NewFileDiscovery(root, false)
	for _, load := range []bool{false, true} {
		_, err := fd.discoverWithRegistry([]FileTypeEntry{{Type: FileTypeCommand, Patterns: []string{"commands/**/*.md"}}}, load)
		if err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("load=%v: expected error naming %s, got %v", load, path, err)
		}
	}
	excluded := NewFileDiscovery(root, false).WithExclude([]string{"commands/unreadable.md"})
	if files, err := excluded.DiscoverFilesOfTypes(map[FileType]bool{FileTypeCommand: true}); err != nil || len(files) != 0 {
		t.Fatalf("excluded file: %v, %v", files, err)
	}
}

func TestDiscoveryInputDisappearsDuringInspection(t *testing.T) {
	for _, load := range []bool{false, true} {
		t.Run(fmt.Sprintf("contents=%v", load), func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "commands", "lost.md")
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("body"), 0o600); err != nil {
				t.Fatal(err)
			}
			fd := NewFileDiscovery(root, false).WithInputObserver(func(observed string) {
				if observed == path {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
			})
			_, err := fd.discoverWithRegistry([]FileTypeEntry{{Type: FileTypeCommand, Patterns: []string{"commands/**/*.md"}}}, load)
			if err == nil || !strings.Contains(err.Error(), path) {
				t.Fatalf("expected path-bearing failure, got %v", err)
			}
		})
	}
}

func TestSharedSourceBudgetAndTransientVisit(t *testing.T) {
	roots := []string{t.TempDir(), t.TempDir()}
	for _, root := range roots {
		p := filepath.Join(root, "commands", "test.md")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("abcd"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	types := map[FileType]bool{FileTypeCommand: true}
	budget := NewSourceBudget(8)
	for _, root := range roots {
		fd := NewFileDiscovery(root, false).WithSourceBudget(budget)
		if err := fd.VisitFilesOfTypes(types, func(f File) error {
			if f.Contents != "abcd" {
				t.Errorf("contents = %q", f.Contents)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := fd.DiscoverFilesOfTypes(types); err != nil {
			t.Fatal(err)
		}
	}
	if got := budget.RetainedBytes(); got != 8 {
		t.Fatalf("retained = %d, want 8", got)
	}
	_, err := NewFileDiscovery(roots[0], false).WithSourceBudget(budget).DiscoverFilesOfTypes(types)
	if !errors.Is(err, ErrSourceBudget) {
		t.Fatalf("expected budget error, got %v", err)
	}
	if got := budget.RetainedBytes(); got != 8 {
		t.Fatalf("overflow charged bytes: %d", got)
	}
	short := NewSourceBudget(7)
	if _, err := NewFileDiscovery(roots[0], false).WithSourceBudget(short).DiscoverFilesOfTypes(types); err != nil {
		t.Fatal(err)
	}
	if _, err := NewFileDiscovery(roots[1], false).WithSourceBudget(short).DiscoverFilesOfTypes(types); !errors.Is(err, ErrSourceBudget) {
		t.Fatalf("one byte over: %v", err)
	}
}
