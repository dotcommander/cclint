package lint

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/dotcommander/cclint/internal/discovery"
)

func TestMarkerlessSelectedLayout(t *testing.T) {
	t.Parallel()
	root := selectionTestRoot(t)
	var files []string
	want := map[string]string{
		"agents/example.md":        "agent",
		"commands/sub/example.md":  "command",
		"skills/example/SKILL.md":  "skill",
		"rules/sub/example.md":     "rule",
		"output-styles/example.md": "output-style",
	}
	for rel := range want {
		files = append(files, writeSelectionFile(t, root, rel, "---\nname: example\ndescription: Example.\n---\nBody.\n"))
	}
	summary, err := LintFilesWithOptions(files, "", "", LinterOptions{SkipSchemaValidation: true})
	if err != nil {
		t.Fatal(err)
	}
	if summary.operationalErr != nil || summary.mixedRoots || summary.ProjectRoot != root || len(summary.Results) != len(want) {
		t.Fatalf("unexpected selection root or error: %+v", summary)
	}
	for _, result := range summary.Results {
		if kind, ok := want[result.File]; !ok || result.Type != kind {
			t.Errorf("unexpected result %q (%s)", result.File, result.Type)
		}
		delete(want, result.File)
	}
}

func TestSingleFileRootPrecedence(t *testing.T) {
	t.Parallel()
	root := selectionTestRoot(t)
	check := func(file, explicitRoot, override, wantRoot, wantPath string, wantType discovery.FileType) {
		t.Helper()
		ctx, err := newSingleFileLinterContext(SingleFileRequest{
			FilePath: file, RootPath: explicitRoot, TypeOverride: override, SkipSchemaValidation: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if ctx.RootPath != wantRoot || ctx.File.RelPath != wantPath || ctx.File.Type != wantType {
			t.Errorf("got root %q, path %q, type %s", ctx.RootPath, ctx.File.RelPath, ctx.File.Type)
		}
	}
	file := writeSelectionFile(t, root, "agents/sub/commands/example.md", "Body.\n")
	check(file, "", "", filepath.Join(root, "agents", "sub"), "commands/example.md", discovery.FileTypeCommand)
	check(file, root, "", root, "agents/sub/commands/example.md", discovery.FileTypeAgent)
	check(file, "", "rule", filepath.Join(root, "agents", "sub"), "commands/example.md", discovery.FileTypeRule)
	notes := writeSelectionFile(t, root, "notes/agents-backup/example.md", "Body.\n")
	if _, err := NewSingleFileLinterContext(notes, "", "", true, false); err == nil || !strings.Contains(err.Error(), "cannot determine type") {
		t.Fatalf("expected ambiguous Markdown, got %v", err)
	}
	check(notes, "", "agent", filepath.Dir(notes), "example.md", discovery.FileTypeAgent)

	writeSelectionFile(t, root, "go.mod", "module example\n")
	check(file, "", "", root, "agents/sub/commands/example.md", discovery.FileTypeAgent)
	plugin := filepath.Join(root, "agents", "sub")
	writeSelectionFile(t, plugin, ".claude-plugin/plugin.json", `{"name":"example"}`)
	check(file, "", "", plugin, "commands/example.md", discovery.FileTypeCommand)
}
