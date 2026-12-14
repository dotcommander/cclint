package crossfile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
)

// CrossFileValidator validates references between components
type CrossFileValidator struct {
	agents            map[string]discovery.File
	skills            map[string]discovery.File
	commands          map[string]discovery.File
	rootPath          string
	referenceSnapshot *referenceSnapshot
	referencePolicy   ReferencePolicy
	userScopeAgentDir string
	userScopeSkillDir string
}

// NewCrossFileValidator creates a validator with indexed files.
// rootPath is optional; if provided it enables trigger map scanning in orphan detection.
func NewCrossFileValidator(files []discovery.File, rootPath ...string) *CrossFileValidator {
	v := &CrossFileValidator{
		agents:   make(map[string]discovery.File),
		skills:   make(map[string]discovery.File),
		commands: make(map[string]discovery.File),
	}
	if len(rootPath) > 0 {
		v.rootPath = rootPath[0]
	}
	if homeDir, err := os.UserHomeDir(); err == nil {
		claudeDir := filepath.Join(homeDir, ".claude")
		// When the selected layout owns the user components, its discovery
		// index is authoritative, including files omitted by its policy.
		if !sameDirectory(v.rootPath, homeDir) && !sameDirectory(v.rootPath, claudeDir) {
			v.userScopeAgentDir = filepath.Join(claudeDir, "agents")
			v.userScopeSkillDir = filepath.Join(claudeDir, "skills")
		}
	}

	// Index files. User-space components are processed first so they always win
	// over plugin-shipped components of the same bare name.
	// Two passes: (1) user-space components, (2) plugin components (never overwrite user-space).
	userAgents := make(map[string]bool)
	userSkills := make(map[string]bool)
	userCommands := make(map[string]bool)
	for _, f := range files {
		if isPluginRelPath(f.RelPath) {
			continue // handled in second pass
		}
		switch f.Type {
		case discovery.FileTypeAgent:
			name := ExtractAgentName(f.RelPath)
			v.agents[name] = f
			userAgents[name] = true
		case discovery.FileTypeSkill:
			name := ExtractSkillName(f.RelPath)
			v.skills[name] = f
			userSkills[name] = true
		case discovery.FileTypeCommand:
			name := ExtractCommandName(f.RelPath)
			v.commands[name] = f
			userCommands[name] = true
		}
	}
	// Second pass: plugin components cannot overwrite a user-space entry.
	for _, f := range files {
		if !isPluginRelPath(f.RelPath) {
			continue
		}
		switch f.Type {
		case discovery.FileTypeAgent:
			name := ExtractAgentName(f.RelPath)
			if !userAgents[name] {
				v.agents[name] = f
			}
		case discovery.FileTypeSkill:
			name := ExtractSkillName(f.RelPath)
			if !userSkills[name] {
				v.skills[name] = f
			}
		case discovery.FileTypeCommand:
			name := ExtractCommandName(f.RelPath)
			if !userCommands[name] {
				v.commands[name] = f
			}
		}
	}

	return v
}

func sameDirectory(first, second string) bool {
	if first == "" {
		return false
	}
	a, err := os.Stat(first)
	if err != nil {
		return false
	}
	b, err := os.Stat(second)
	return err == nil && os.SameFile(a, b)
}

// checkUnusedAllowedTools detects tools declared in allowed-tools but never used.
func (v *CrossFileValidator) checkUnusedAllowedTools(filePath, contents string, frontmatter map[string]any) []cue.ValidationError {
	var errors []cue.ValidationError

	tools := ParseAllowedTools(allowedToolsText(frontmatter["allowed-tools"]))
	for _, tool := range tools {
		if IsToolUsed(tool, contents) {
			continue
		}

		isDeclarative := strings.Contains(strings.ToLower(contents), "saved as") ||
			strings.Contains(strings.ToLower(contents), "write to") ||
			strings.Contains(strings.ToLower(contents), "output to") ||
			strings.Contains(strings.ToLower(contents), "save to") ||
			strings.Contains(contents, ".md") ||
			strings.Contains(contents, ".json")

		var message string
		switch {
		case isDeclarative && (tool == "Write" || tool == "Read"):
			message = fmt.Sprintf("allowed-tools declares '%s' - consider making tool usage more explicit for LLM (e.g., 'Use Write tool to create...')", tool)
		case isDeclarative:
			message = fmt.Sprintf("allowed-tools declares '%s' without obvious invocation (consider making tool usage explicit)", tool)
		default:
			message = fmt.Sprintf("allowed-tools declares '%s' but it's never used in command body", tool)
		}

		errors = append(errors, cue.ValidationError{
			File:     filePath,
			Message:  message,
			Severity: cue.SeverityInfo,
			Source:   cue.SourceCClintObserve,
		})
	}

	return errors
}

func allowedToolsText(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case []string:
		return strings.Join(value, ",")
	case []any:
		var entries []string
		for _, entry := range value {
			if entry, ok := entry.(string); ok {
				entries = append(entries, entry)
			}
		}
		return strings.Join(entries, ",")
	default:
		return ""
	}
}

// hasResolvableSkill keeps runtime-owned references out of local dangling checks.
func (v *CrossFileValidator) hasResolvableSkill(name string) bool {
	if BuiltInSkillNames[name] || IsPluginNamespacedRef(name) {
		return true
	}
	if _, exists := v.skills[name]; exists {
		return true
	}
	return v.hasUserSkillFile(name)
}

func (v *CrossFileValidator) hasUserSkillFile(name string) bool {
	if v.userScopeSkillDir == "" || name == "" || name == "." || name == ".." ||
		filepath.IsAbs(name) || strings.ContainsAny(name, "/\\") {
		return false
	}
	for _, filename := range []string{"SKILL.md", "skill.md"} {
		path := filepath.Join(v.userScopeSkillDir, name, filename)
		info, err := os.Stat(path)
		if err == nil && info.Mode().IsRegular() {
			v.observeInput(path)
			return true
		}
	}
	return false
}
