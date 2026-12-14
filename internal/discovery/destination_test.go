package discovery

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSameDestinationAliases(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "actual")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "input.md")
	if err := os.WriteFile(file, []byte("input"), 0644); err != nil {
		t.Fatal(err)
	}
	hardlink := filepath.Join(root, "hardlink.md")
	if err := os.Link(file, hardlink); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link.md")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, a, b string
		want       bool
	}{
		{"identical", file, file, true},
		{"hardlink", file, hardlink, true},
		{"symlink", file, link, true},
		{"missing leaf with parent alias", filepath.Join(dir, "new.json"), filepath.Join(alias, "new.json"), true},
		{"distinct missing leaves", filepath.Join(dir, "new.json"), filepath.Join(alias, "other.json"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SameDestination(tc.a, tc.b)
			if err != nil || got != tc.want {
				t.Fatalf("SameDestination(%q, %q) = %v, %v; want %v", tc.a, tc.b, got, err, tc.want)
			}
		})
	}
}

func TestSameDestinationIndeterminateParent(t *testing.T) {
	root := t.TempDir()
	_, err := SameDestination(filepath.Join(root, "missing-a", "output"), filepath.Join(root, "missing-b", "output"))
	if err == nil {
		t.Fatal("SameDestination accepted an indeterminate parent identity")
	}
}
