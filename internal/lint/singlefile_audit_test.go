package lint

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dotcommander/cclint/internal/crossfile"
	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
)

func TestAuditSelectedRootExtensions(t *testing.T) {
	t.Parallel()
	const relative = ".claude/agents/example.md"
	const body = "---\nname: example\ndescription: Extension fixture.\nmaxTurns: 50\n---\nBody.\n"
	strict, permissive, missing := selectionTestRoot(t), selectionTestRoot(t), selectionTestRoot(t)
	writeSelectionFile(t, strict, "agent.cue", "#Agent: {maxTurns: int & >100}\n")
	writeSelectionFile(t, permissive, "agent.cue", "#Agent: {maxTurns: int & >10}\n")
	a := writeSelectionFile(t, strict, relative, body)
	b := writeSelectionFile(t, permissive, relative, body)
	c := writeSelectionFile(t, missing, relative, body)
	opts := LinterOptions{SchemaExtensions: map[string]any{"agent": "agent.cue"}}
	for _, paths := range [][]string{{a, b}, {c, b}, {b, c}, {b}} {
		summary, err := LintFilesWithOptions(paths, "", "", opts)
		if err != nil {
			t.Fatal(err)
		}
		if (summary.operationalErr != nil) != (len(paths) > 0 && (paths[0] == c || paths[len(paths)-1] == c)) {
			t.Fatalf("paths %v: operational error = %v", paths, summary.operationalErr)
		}
		wantRoot := ""
		if len(paths) == 1 {
			wantRoot = permissive
		}
		if summary.ProjectRoot != wantRoot || summary.TotalFiles != len(paths) || len(summary.Results) != len(paths) {
			t.Fatalf("paths %v: unexpected summary %+v", paths, summary)
		}
		var failures, errs, warnings, suggestions int
		for _, result := range summary.Results {
			path := filepath.FromSlash(result.File)
			if wantRoot != "" {
				if result.File != relative {
					t.Fatalf("single-root name %q", result.File)
				}
				path = filepath.Join(wantRoot, path)
			}
			var constraint, loadFailure bool
			for _, issue := range result.Errors {
				constraint = constraint || strings.Contains(issue.Message, "maxTurns")
				loadFailure = loadFailure || strings.Contains(issue.Message, "load schema extensions")
			}
			if (path != a && path != b && path != c) || constraint != (path == a) || loadFailure != (path == c) {
				t.Fatalf("wrong root or extension for %q: %+v", path, result.Errors)
			}
			for _, issues := range [][]cue.ValidationError{result.Errors, result.Warnings, result.Suggestions} {
				for _, issue := range issues {
					if wantRoot == "" && issue.File != result.File {
						t.Fatalf("result %q contains issue for %q", result.File, issue.File)
					}
				}
			}
			if len(result.Errors) > 0 {
				failures++
			}
			errs += len(result.Errors)
			warnings += len(result.Warnings)
			suggestions += len(result.Suggestions)
		}
		if summary.FailedFiles != failures || summary.SuccessfulFiles != len(paths)-failures || summary.TotalErrors != errs || summary.TotalWarnings != warnings || summary.TotalSuggestions != suggestions {
			t.Fatalf("incorrect counts: %+v", summary)
		}
	}
}

func TestAuditSelectedQuietDiscovery(t *testing.T) {
	t.Parallel()
	root := selectionTestRoot(t)
	file := discovery.File{RelPath: "agents/example.md", Contents: "---\nname: example\ndescription: Quiet fixture.\n---\nBody.\n"}
	for _, failure := range []error{nil, errors.New("fixture discovery failure")} {
		index := crossFileIndex{err: failure}
		if failure == nil {
			index.validator = crossfile.NewCrossFileValidator(nil, root)
		}
		run := &singleFileInvocation{cross: map[string]crossFileIndex{root: index}}
		lint := func(quiet bool) LintResult {
			ctx := &SingleFileLinterContext{RootPath: root, File: file, Quiet: quiet, invocation: run}
			return lintComponent(ctx, NewAgentLinter())
		}
		normal, quiet := lint(false), lint(true)
		if !reflect.DeepEqual(normal, quiet) {
			t.Fatalf("quiet changed diagnostics: %+v vs %+v", normal, quiet)
		}
		var skipped bool
		for _, issue := range quiet.Errors {
			if strings.Contains(issue.Message, "Cross-file validation skipped") {
				skipped = failure != nil && strings.Contains(issue.Message, failure.Error())
			}
		}
		if skipped != (failure != nil) {
			t.Fatalf("discovery failure %v: errors %+v", failure, quiet.Errors)
		}
		ctx := &SingleFileLinterContext{RootPath: root, File: file, invocation: run}
		lintComponent(ctx, struct{ ComponentLinter }{NewAgentLinter()})
		if ctx.crossLoaded {
			t.Fatal("loaded cross-file index without cross-file capability")
		}
	}
}

func TestSelectedExtensionFailureAndRepair(t *testing.T) {
	t.Parallel()
	root := selectionTestRoot(t)
	file := writeSelectionFile(t, root, "agents/example.md", "---\nname: example\ndescription: Fixture\n---\nBody.\n")
	opts := LinterOptions{SchemaExtensions: map[string]any{"agent": "agent.cue"}}
	for _, contents := range []string{"", "#Agent: { invalid: \n", "#Agent: {maxTurns?: int}\n"} {
		if contents != "" {
			writeSelectionFile(t, root, "agent.cue", contents)
		}
		summary, err := LintFilesWithOptions([]string{file}, root, "", opts)
		if err != nil {
			t.Fatal(err)
		}
		wantFailure := contents == "" || strings.Contains(contents, "invalid")
		if (summary.operationalErr != nil) != wantFailure {
			t.Fatalf("extension %q: operational error = %v", contents, summary.operationalErr)
		}
		if wantFailure && (len(summary.Results) != 1 || len(summary.Results[0].Errors) == 0 || !strings.Contains(summary.Results[0].Errors[0].Message, "load schema extensions")) {
			t.Fatalf("extension failure lost file attribution: %+v", summary.Results)
		}
	}
}

func TestSelectedEmptyReferenceIndexAndUserScope(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := selectionTestRoot(t)
	command := writeSelectionFile(t, root, "custom.md", "---\ndescription: Fixture\n---\nRun Task(cclint-missing-fixture, \"work\").\n")
	check := func(wantMissing bool) {
		t.Helper()
		summary, err := LintFilesWithOptions([]string{command}, root, "command", LinterOptions{})
		if err != nil || summary.operationalErr != nil {
			t.Fatalf("lint: %v / %v", err, summary.operationalErr)
		}
		found := false
		for _, issue := range summary.Results[0].Errors {
			found = found || strings.Contains(issue.Message, "non-existent agent")
		}
		if found != wantMissing {
			t.Fatalf("missing agent = %v, want %v: %+v", found, wantMissing, summary.Results[0])
		}
	}
	check(true)
	writeSelectionFile(t, root, "settings.json", "{}\n")
	check(true)
	writeSelectionFile(t, home, ".claude/agents/cclint-missing-fixture.md", "---\nname: cclint-missing-fixture\n---\nBody.\n")
	check(false)
	if err := os.Remove(filepath.Join(home, ".claude/agents/cclint-missing-fixture.md")); err != nil {
		t.Fatal(err)
	}
	writeSelectionFile(t, root, "agents/cclint-missing-fixture.md", "---\nname: cclint-missing-fixture\n---\nBody.\n")
	check(false)
}

func TestSelectedReferenceBudgetAcrossRoots(t *testing.T) {
	t.Parallel()
	roots := []string{selectionTestRoot(t), selectionTestRoot(t)}
	const agent = "---\nname: helper\n---\nBody.\n"
	var paths []string
	for _, root := range roots {
		writeSelectionFile(t, root, "agents/helper.md", agent)
		paths = append(paths, writeSelectionFile(t, root, "custom.md", "---\ndescription: Fixture\n---\nRun Task(helper, \"work\").\n"))
	}
	for _, limit := range []int64{int64(2 * len(agent)), int64(2*len(agent) - 1)} {
		budget := discovery.NewSourceBudget(limit)
		summary, err := LintFilesWithOptions(paths, "", "command", LinterOptions{inputs: &runInputs{budget: budget}})
		if err != nil {
			t.Fatal(err)
		}
		wantFailure := limit < int64(2*len(agent))
		if errors.Is(summary.operationalErr, discovery.ErrSourceBudget) != wantFailure {
			t.Fatalf("limit %d: operational error %v", limit, summary.operationalErr)
		}
		if wantFailure {
			found := false
			for _, issue := range summary.Results[1].Errors {
				found = found || strings.Contains(issue.Message, discovery.ErrSourceBudget.Error())
			}
			if !found {
				t.Fatalf("discovery failure not attributed to selected file: %+v", summary.Results[1])
			}
		}
		if !wantFailure && budget.RetainedBytes() != limit {
			t.Fatalf("retained %d, want %d", budget.RetainedBytes(), limit)
		}
	}
}
