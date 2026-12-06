package surface

import (
	"slices"
	"strings"
	"testing"
)

func TestBuiltinCatalog(t *testing.T) {
	t.Parallel()
	c, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range []EventGroup{Settings, Component, Prompt, MatcherRequired} {
		names := strings.Split(c.EventLabel(group), ", ")
		if !slices.IsSorted(names) || slices.Contains(names, "") {
			t.Errorf("invalid event label for group %d: %q", group, names)
		}
		for _, name := range names {
			if !c.HasEvent(group, name) || !c.HasEvent(Settings, name) {
				t.Errorf("unexpected event %q in group %d", name, group)
			}
		}
	}
	for _, tc := range []struct {
		name                       string
		component, prompt, matcher bool
	}{
		{"PreToolUse", true, true, true},
		{"PostToolUse", true, false, true},
		{"PermissionRequest", false, true, true},
		{"PostToolUseFailure", false, false, true},
		{"Stop", true, true, false},
		{"Interrupt", false, false, false},
		{"PreSkillShellCommand", false, false, false},
	} {
		if !c.HasEvent(Settings, tc.name) || c.HasEvent(Component, tc.name) != tc.component ||
			c.HasEvent(Prompt, tc.name) != tc.prompt || c.HasEvent(MatcherRequired, tc.name) != tc.matcher {
			t.Errorf("incorrect event capabilities for %s", tc.name)
		}
	}
	for tool, want := range map[string]bool{"Read": true, "DBClient": false, "KillBash": false, "*": false, "UnknownTool": false} {
		if c.HasTool(tool) != want {
			t.Errorf("HasTool(%q) = %v, want %v", tool, !want, want)
		}
	}
}
