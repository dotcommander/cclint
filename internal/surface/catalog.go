// Package surface reads the Claude Code event and tool catalog shared with CUE.
package surface

import (
	_ "embed"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"
	"sync"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
)

//go:embed surface.cue
var fragment string

// Source returns the definitions composed into the validator's schema roots.
func Source() string { return fragment }

var builtin = sync.OnceValues(func() (*Catalog, error) { return decode(fragment) })

// Builtin returns the shared read-only catalog.
func Builtin() (*Catalog, error) { return builtin() }

// Load decodes a fragment, reusing the shared catalog for the embedded source.
func Load(source string) (*Catalog, error) {
	if source == fragment {
		return Builtin()
	}
	return decode(source)
}

type eventFlags struct {
	Component       bool `json:"component"`
	Prompt          bool `json:"prompt"`
	MatcherRequired bool `json:"matcherRequired"`
}

type EventGroup int

const (
	Settings EventGroup = iota
	Component
	Prompt
	MatcherRequired
)

// Catalog contains only Go values and is immutable after loading.
type Catalog struct {
	events map[string]eventFlags
	tools  map[string]bool
}

func decode(source string) (*Catalog, error) {
	root := cuecontext.New().CompileString(source, cue.Filename("surface.cue"))
	if err := root.Err(); err != nil {
		return nil, fmt.Errorf("compile surface.cue: %w", err)
	}
	var c Catalog
	if err := root.LookupPath(cue.MakePath(cue.Def("HookEvents"))).Decode(&c.events); err != nil {
		return nil, fmt.Errorf("decode surface.cue #HookEvents: %w", err)
	}
	var tools map[string]struct {
		SchemaOnly bool `json:"schemaOnly"`
	}
	if err := root.LookupPath(cue.MakePath(cue.Def("ToolCatalog"))).Decode(&tools); err != nil {
		return nil, fmt.Errorf("decode surface.cue #ToolCatalog: %w", err)
	}
	c.tools = make(map[string]bool, len(tools))
	for name, flags := range tools {
		if !flags.SchemaOnly {
			c.tools[name] = true
		}
	}
	return &c, nil
}

func (c *Catalog) HasTool(name string) bool    { return c.tools[name] }
func (c *Catalog) ToolNames() iter.Seq[string] { return maps.Keys(c.tools) }

func (c *Catalog) HasEvent(group EventGroup, name string) bool {
	flags, exists := c.events[name]
	switch group {
	case Settings:
		return exists
	case Component:
		return flags.Component
	case Prompt:
		return flags.Prompt
	case MatcherRequired:
		return flags.MatcherRequired
	default:
		return false
	}
}

func (c *Catalog) EventLabel(group EventGroup) string {
	var names []string
	for name := range c.events {
		if c.HasEvent(group, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}
