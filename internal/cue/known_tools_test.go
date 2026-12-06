package cue

import (
	"maps"
	"strings"
	"testing"

	"cuelang.org/go/cue"

	"github.com/dotcommander/cclint/internal/surface"
)

func TestFrontmatterToolForms(t *testing.T) {
	t.Parallel()
	v := NewValidator()
	if err := v.LoadSchemas(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		value any
		valid bool
	}{
		{"ordinary", []any{"Read"}, true},
		{"unknown", []any{"UnknownTool"}, false},
		{"schema only KillBash", []any{"KillBash"}, true},
		{"schema only DBClient", []any{"DBClient"}, true},
		{"wildcard", "*", true},
		{"wildcard in array", []any{"*"}, false},
		{"scoped", []any{"Bash(npm:*)"}, true},
		{"MCP", []any{"mcp__server__tool"}, true},
	} {
		for _, kind := range []string{"agent", "command", "skill"} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				field := "allowed-tools"
				if kind == "agent" {
					field = "tools"
				}
				data := map[string]any{"name": "sample", "description": "Sample.", field: tc.value}
				diagnostics, err := v.validateSchema(kind, data)
				if err != nil || (len(diagnostics) == 0) != tc.valid {
					t.Fatalf("diagnostics = %v, error = %v, want valid = %v", diagnostics, err, tc.valid)
				}
			})
		}
	}
}

func TestSurfaceAdditionAndFailedReload(t *testing.T) {
	t.Parallel()
	source := surface.Source() + `
#HookEvents: SyntheticEvent: {component: true, prompt: true, matcherRequired: true}
#ToolCatalog: SyntheticTool: {}
`
	catalog, err := surface.Load(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range []surface.EventGroup{surface.Settings, surface.Component, surface.Prompt, surface.MatcherRequired} {
		if !catalog.HasEvent(group, "SyntheticEvent") || !strings.Contains(catalog.EventLabel(group), "SyntheticEvent") {
			t.Errorf("synthetic event missing from group %d", group)
		}
	}
	if !catalog.HasTool("SyntheticTool") {
		t.Error("synthetic tool missing from Go lookup")
	}
	v := NewValidator()
	if err := v.loadSchemas(schemaFS, source); err != nil {
		t.Fatal(err)
	}
	before := maps.Clone(v.schemas)
	for _, broken := range []string{"#HookEvents: [", source + "\n#HookEvents: SyntheticEvent: {prompt: 42}"} {
		err := v.loadSchemas(schemaFS, broken)
		if err == nil || !strings.Contains(err.Error(), "surface.cue") {
			t.Fatalf("malformed surface error = %v", err)
		}
		if !maps.Equal(v.schemas, before) {
			t.Fatal("malformed surface replaced the published schemas")
		}
	}
	// The previously compiled union is still usable after either failure.
	union := v.schemas["agent"].LookupPath(cue.MakePath(cue.Def("KnownTool")))
	for name, valid := range map[string]bool{"SyntheticTool": true, "KillBash": true, "DBClient": true, "*": false, "UnknownTool": false} {
		if err := union.Unify(v.ctx.Encode(name)).Validate(); (err == nil) != valid {
			t.Errorf("#KnownTool(%q) error = %v, want valid = %v", name, err, valid)
		}
	}
	data := map[string]any{"name": "sample", "description": "Sample.", "tools": []any{"SyntheticTool"}}
	if diagnostics, err := v.ValidateAgent(data); err != nil || len(diagnostics) != 0 {
		t.Errorf("agent rejected synthetic tool: %v, %v", diagnostics, err)
	}
}
