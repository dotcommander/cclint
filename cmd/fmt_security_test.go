package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/dotcommander/cclint/internal/discovery"
)

func TestFmtDirectoryWriteDoesNotFollowExternalSymlinkWithType(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("symlink semantics differ on windows")
	}

	root := t.TempDir()
	agentsDir := filepath.Join(root, ".claude", "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	realAgent := filepath.Join(agentsDir, "real.md")
	if err := os.WriteFile(realAgent, []byte("---\ndescription: Real.\nname: real\n---\n\nBody.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	outsideDir := t.TempDir()
	victim := filepath.Join(outsideDir, "victim.md")
	const victimOriginal = "---\ndescription: Victim.\nname: victim\n---\n\nVictim body.\n"
	if err := os.WriteFile(victim, []byte(victimOriginal), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(agentsDir, "escape.md")); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	quiet := true
	cmd := fmtCommand{
		Write: true,
		Type:  "agent",
		Args:  []string{".claude/agents"},
	}
	if err := runFmt(executionOptions{root: &root, quiet: &quiet}, &cmd); err != nil {
		t.Fatalf("runFmt() error = %v", err)
	}

	gotVictim, err := os.ReadFile(victim)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotVictim) != victimOriginal {
		t.Fatalf("external symlink target was modified: %q, want %q", gotVictim, victimOriginal)
	}

	gotReal, err := os.ReadFile(realAgent)
	if err != nil {
		t.Fatal(err)
	}
	const wantReal = "---\nname: real\ndescription: Real.\n---\n\nBody.\n"
	if string(gotReal) != wantReal {
		t.Fatalf("real agent = %q, want %q", gotReal, wantReal)
	}
}

func TestFmtDirectorySkipsInternalSymlinkWhenFollowSymlinksFalse(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("symlink semantics differ on windows")
	}

	root := t.TempDir()
	agentsDir := filepath.Join(root, ".claude", "agents")
	targetDir := filepath.Join(root, "notes")
	for _, d := range []string{agentsDir, targetDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(targetDir, "shared.md")
	const targetOriginal = "---\ndescription: Shared.\nname: shared\n---\n\nShared.\n"
	if err := os.WriteFile(target, []byte(targetOriginal), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(agentsDir, "link.md")); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	files, err := collectFilesToFormatWithPolicy(&fmtCommand{Type: "agent", Args: []string{".claude/agents"}}, root, root, nil, false)
	if err != nil {
		t.Fatalf("collectFilesToFormatWithPolicy() error = %v", err)
	}
	if len(files) != 0 {
		t.Fatalf("selected %v, want 0 files when followSymlinks=false", files)
	}
}

func TestFmtDirectorySkipsHiddenAndExcludedDirs(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	agentsDir := filepath.Join(root, "agents")
	for _, rel := range []string{
		"agents/keep.md",
		"agents/excluded.md",
		"agents/.git/notes.md",
		"agents/node_modules/pkg/doc.md",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# Keep\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	files, err := collectFilesToFormatWithPolicy(&fmtCommand{Args: []string{agentsDir}}, root, root, []string{"agents/excluded.md"}, false)
	if err != nil {
		t.Fatalf("collectFilesToFormatWithPolicy() error = %v", err)
	}
	want := filepath.Join(root, "agents", "keep.md")
	if len(files) != 1 || files[0] != want {
		t.Fatalf("selected %v, want [%s]", files, want)
	}
}

func TestReadFormatSourceRejectsOversizedFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "huge.md")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, discovery.MaxComponentFileBytes+1); err != nil {
		t.Fatal(err)
	}

	_, err := readFormatSource(path)
	if !errors.Is(err, discovery.ErrFileTooLarge) {
		t.Fatalf("readFormatSource() error = %v, want ErrFileTooLarge", err)
	}
}
