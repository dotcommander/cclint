package format

import (
	"bytes"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/dotcommander/cclint/internal/discovery"
	"github.com/dotcommander/cclint/internal/textutil"
	"gopkg.in/yaml.v3"
)

// Formatter formats component files canonically.
type Formatter interface {
	// Format takes raw file content and returns formatted content.
	// Returns the formatted content and nil error if successful.
	// Returns original content and error if formatting fails.
	Format(content string) (string, error)
}

// componentFormatterFactories is the formatter-owned capability registry.
// Generic Markdown component types retain the historical SkillFormatter.
// Output styles are intentionally absent: positional fmt arguments have never
// selected them.
var componentFormatterFactories = map[discovery.FileType]func() Formatter{ //nolint:gochecknoglobals // Immutable formatter capability registry.
	discovery.FileTypeAgent:    func() Formatter { return &AgentFormatter{} },
	discovery.FileTypeCommand:  func() Formatter { return &CommandFormatter{} },
	discovery.FileTypeSkill:    func() Formatter { return &SkillFormatter{} },
	discovery.FileTypeSettings: func() Formatter { return &SkillFormatter{} },
	discovery.FileTypeContext:  func() Formatter { return &SkillFormatter{} },
	discovery.FileTypePlugin:   func() Formatter { return &SkillFormatter{} },
	discovery.FileTypeRule:     func() Formatter { return &SkillFormatter{} },
}

// CanFormatComponent reports whether componentType names a component selected
// by positional fmt arguments. Singular and plural discovery aliases are valid.
func CanFormatComponent(componentType string) bool {
	_, ok := formatterFor(componentType)
	return ok
}

// formatterFor resolves the formatter factory registered for a component type.
func formatterFor(componentType string) (func() Formatter, bool) {
	fileType, err := discovery.ParseFileType(componentType)
	if err != nil {
		return nil, false
	}
	factory, ok := componentFormatterFactories[fileType]
	return factory, ok
}

// NewComponentFormatter creates a formatter for a specific component type.
func NewComponentFormatter(componentType string) Formatter {
	if factory, ok := formatterFor(componentType); ok {
		return factory()
	}
	return &SkillFormatter{}
}

// normalizeFrontmatter reorders existing YAML nodes without discarding comments,
// aliases, tags, or scalar styles. Anchor dependencies take precedence over field
// order so that moving a field cannot leave an alias before its anchor.
func normalizeFrontmatter(yamlContent string, priorityFields []string) (string, error) {
	var document yaml.Node
	decoder := yaml.NewDecoder(strings.NewReader(yamlContent))
	if err := decoder.Decode(&document); err != nil && err != io.EOF {
		return "", err
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return "", err
		}
		return "", fmt.Errorf("frontmatter must contain one YAML document")
	}
	if len(document.Content) == 0 {
		return strings.Trim(yamlContent, "\r\n"), nil
	}
	mapping := document.Content[0]
	if mapping.Kind != yaml.MappingNode {
		return "", fmt.Errorf("frontmatter must be a YAML mapping")
	}
	// Node decoding alone does not reject duplicate mapping keys.
	var values map[string]any
	if err := mapping.Decode(&values); err != nil {
		return "", err
	}
	type field struct {
		key, value *yaml.Node
		rank       int
	}
	fields := make([]field, 0, len(mapping.Content)/2)
	owners := make(map[*yaml.Node]int)
	var visit func(*yaml.Node, func(*yaml.Node))
	visit = func(node *yaml.Node, action func(*yaml.Node)) {
		action(node)
		for _, child := range node.Content {
			visit(child, action)
		}
	}
	for i := 0; i < len(mapping.Content); i += 2 {
		key, value := mapping.Content[i], mapping.Content[i+1]
		rank := len(priorityFields)
		for index, name := range priorityFields {
			if key.Value == name {
				rank = index
				break
			}
		}
		fields = append(fields, field{key, value, rank})
		owner := i / 2
		if key.Anchor != "" {
			owners[key] = owner
		}
		visit(value, func(node *yaml.Node) {
			if node.Anchor != "" {
				owners[node] = owner
			}
			// Expand collection syntax as before, retaining scalar quoting/style.
			if node.Kind == yaml.MappingNode || node.Kind == yaml.SequenceNode {
				node.Style &^= yaml.FlowStyle
			}
		})
	}
	// Aliases bind to the most recent definition of a name. Reordering a
	// mapping with repeated anchors can silently rebind an alias on decode.
	anchorNames := make(map[string]bool, len(owners))
	for node := range owners {
		if anchorNames[node.Anchor] {
			return strings.TrimSuffix(yamlContent, "\n"), nil
		}
		anchorNames[node.Anchor] = true
	}
	order := make([]int, len(fields))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := fields[order[i]], fields[order[j]]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		return a.key.Value < b.key.Value
	})
	dependencies := make([][]int, len(fields))
	for i, f := range fields {
		collectDependency := func(node *yaml.Node) {
			if node.Kind == yaml.AliasNode {
				if owner, ok := owners[node.Alias]; ok && owner != i {
					dependencies[i] = append(dependencies[i], owner)
				}
			}
		}
		visit(f.key, collectDependency)
		visit(f.value, collectDependency)
	}
	var ordered []*yaml.Node
	state := make([]uint8, len(fields))
	var appendField func(int) error
	appendField = func(i int) error {
		if state[i] == 2 {
			return nil
		}
		if state[i] == 1 {
			return fmt.Errorf("cyclic YAML anchor dependencies")
		}
		state[i] = 1
		for _, dependency := range dependencies[i] {
			if err := appendField(dependency); err != nil {
				return err
			}
		}
		ordered = append(ordered, fields[i].key, fields[i].value)
		state[i] = 2
		return nil
	}
	for _, i := range order {
		if err := appendField(i); err != nil {
			return "", err
		}
	}
	mapping.Content = ordered
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	if err := encoder.Encode(&document); err != nil {
		return "", err
	}
	if err := encoder.Close(); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// Only normalize the separator and final newline. Spaces and tabs can be
// hard breaks or literal data even when a line looks like ordinary prose.
func normalizeMarkdown(body string, hasFrontmatter bool) string {
	if hasFrontmatter {
		body = "\n\n" + strings.TrimLeft(body, "\n")
	}
	if strings.HasSuffix(body, "\n\n") && endsInVerbatimBlock(body) {
		return body
	}
	return strings.TrimRight(body, "\n") + "\n"
}

// Blank lines at EOF are part of an unclosed code fence or raw HTML block.
// Be conservative about indentation, since a fence may be nested in a list.
func endsInVerbatimBlock(body string) bool {
	var fence, closingTag string
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.Trim(line, " \t\r")
		switch {
		case fence != "":
			if strings.HasPrefix(line, fence) && strings.Trim(line, fence[:1]) == "" {
				fence = ""
			}
		case closingTag != "":
			if strings.Contains(strings.ToLower(line), closingTag) {
				closingTag = ""
			}
		case strings.HasPrefix(line, "```"), strings.HasPrefix(line, "~~~"):
			rest := strings.TrimLeft(line, line[:1])
			if line[0] != '`' || !strings.Contains(rest, "`") {
				fence = line[:len(line)-len(rest)]
			}
		case strings.HasPrefix(line, "<"):
			line = strings.ToLower(line)
			end := strings.IndexAny(line, " \t>")
			if end < 0 {
				end = len(line)
			}
			switch tag := line[1:end]; tag {
			case "pre", "textarea", "script", "style":
				if !strings.Contains(line, "</"+tag+">") {
					closingTag = "</" + tag + ">"
				}
			}
		}
	}
	return fence != "" || closingTag != ""
}

// formatComponent formats a component file with the given priority field ordering.
func formatComponent(content string, priorityFields []string) (string, error) {
	result, err := textutil.ExtractRawFrontmatter(content)
	if err != nil {
		return content, err
	}
	if !result.HasFrontmatter {
		return normalizeMarkdown(result.Body, false), nil
	}
	normalizedFM, err := normalizeFrontmatter(result.YAML, priorityFields)
	if err != nil {
		return content, err
	}
	// Raw extraction retains the closing-line suffix; formatting starts after it.
	_, body, _ := strings.Cut(result.Body, "\n")
	normalizedBody := normalizeMarkdown(body, true)
	return "---\n" + normalizedFM + "\n---" + normalizedBody, nil
}

// AgentFormatter formats agent files.
type AgentFormatter struct{}

func (f *AgentFormatter) Format(content string) (string, error) {
	return formatComponent(content, []string{"name", "description", "model", "tools", "allowed-tools"})
}

// CommandFormatter formats command files.
type CommandFormatter struct{}

func (f *CommandFormatter) Format(content string) (string, error) {
	return formatComponent(content, []string{"name", "description", "allowed-tools"})
}

// SkillFormatter formats skill files.
type SkillFormatter struct{}

func (f *SkillFormatter) Format(content string) (string, error) {
	return formatComponent(content, []string{"name", "description"})
}
