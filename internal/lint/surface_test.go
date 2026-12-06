package lint

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/dotcommander/cclint/internal/surface"
)

func TestHookEventDiagnosticsThroughLintFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	// Empty arrays are valid configurations, isolating event-name checks.
	settings := writeSelectionFile(t, root, ".claude/settings.json", `{
		"hooks": {"Interrupt": [], "PreSkillShellCommand": [], "UnknownEvent": []}
	}`)
	agent := writeSelectionFile(t, root, ".claude/agents/sample.md", `---
name: sample
description: Use PROACTIVELY when testing hook events.
model: sonnet
hooks:
  Interrupt: []
  PreSkillShellCommand: []
  UnknownEvent: []
---
## Foundation

Check hook events.

## Workflow

1. Check the configuration.
`)
	summary, err := LintFiles([]string{settings, agent}, root, "", true, false, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := surface.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Results) != 2 {
		t.Fatalf("got %d results, want 2", len(summary.Results))
	}
	for _, result := range summary.Results {
		group := surface.Settings
		invalid := []string{"UnknownEvent"}
		if result.Type == "agent" {
			group = surface.Component
			invalid = append(invalid, "Interrupt", "PreSkillShellCommand")
		}
		var messages []string
		for _, diagnostic := range result.Errors {
			messages = append(messages, diagnostic.Message)
		}
		if len(messages) != len(invalid) {
			t.Fatalf("%s: expected one error per invalid event, got %v", result.File, messages)
		}
		label := catalog.EventLabel(group)
		for _, name := range invalid {
			want := fmt.Sprintf("Unknown hook event '%s'. Valid events: %s", name, label)
			if !slices.Contains(messages, want) {
				t.Errorf("%s: missing %q in %v", result.File, want, messages)
			}
		}
	}
}

func TestSettingsPromptAndMatcherRequirements(t *testing.T) {
	t.Parallel()
	catalog, err := surface.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	prompt := map[string]any{"type": "prompt", "prompt": "Check."}
	for _, tc := range []struct {
		event     string
		matcher   bool
		wantError string
	}{
		{"Stop", false, ""},
		{"PermissionRequest", true, ""},
		{"PreToolUse", false, "missing required field 'matcher'"},
		{"Interrupt", false, "Prompt hooks only supported for: " + catalog.EventLabel(surface.Prompt)},
	} {
		entry := map[string]any{"hooks": []any{prompt}}
		if tc.matcher {
			entry["matcher"] = "Read"
		}
		diagnostics := validateHooks(map[string]any{tc.event: []any{entry}}, "settings.json")
		if tc.wantError == "" {
			if len(diagnostics) != 0 {
				t.Errorf("%s: unexpected diagnostics %v", tc.event, diagnostics)
			}
		} else if len(diagnostics) != 1 || !strings.HasSuffix(diagnostics[0].Message, tc.wantError) {
			t.Errorf("%s: want one error ending in %q, got %v", tc.event, tc.wantError, diagnostics)
		}
	}
}

func TestPermissionAndMatcherToolForms(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		tool        string
		wantUnknown bool
	}{
		{"Read", false}, {"UnknownTool", true}, {"KillBash", true}, {"DBClient", true},
		{"*", false}, {"Bash(npm:*)", false}, {"mcp__server__tool", false},
	} {
		entry := map[string]any{"matcher": map[string]any{"toolName": tc.tool}, "hooks": []any{}}
		data := map[string]any{
			"permissions": map[string]any{"allow": []any{tc.tool}},
			"hooks":       map[string]any{"PreToolUse": []any{entry}},
		}
		var locations []string
		for _, d := range validateSettingsSpecific(data, "settings.json") {
			location, message, ok := strings.Cut(d.Message, ": ")
			if d.Severity != "suggestion" || !ok || !strings.Contains(message, "unrecognized tool name '"+tc.tool+"'") {
				t.Errorf("%q: unexpected diagnostic %v", tc.tool, d)
			}
			locations = append(locations, location)
		}
		var want []string
		if tc.wantUnknown {
			want = []string{"Event 'PreToolUse' hook 0 matcher", "permissions.allow[0]"}
		}
		slices.Sort(locations)
		if !slices.Equal(locations, want) {
			t.Errorf("%q: locations = %v, want %v", tc.tool, locations, want)
		}
	}
}
