package lint

import (
	"maps"
	"slices"
	"strings"

	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
)

// LintSettings runs linting on settings files using the generic linter.
func LintSettings(rootPath string, quiet bool, verbose bool, noCycleCheck bool, exclude []string) (*LintSummary, error) {
	return lintStandalone(rootPath, quiet, verbose, noCycleCheck, exclude, discovery.FileTypeSettings)
}

// Valid hook events according to Anthropic documentation
var validHookEvents = map[string]bool{
	"PreToolUse":           true,
	"PermissionRequest":    true,
	"PostToolUse":          true,
	"PostToolUseFailure":   true,
	"PostToolBatch":        true, // fires once after all tool calls in a parallel batch resolve (pre-v2.1.317 backfill)
	"Notification":         true,
	"MessageDisplay":       true, // transforms/hides assistant message text (v2.1.152+)
	"PreModelSwitch":       true, // block, confirm, or annotate a model switch (v2.1.251)
	"PostModelSwitch":      true, // fires after a model switch completes (v2.1.251)
	"UserPromptSubmit":     true,
	"UserPromptExpansion":  true, // slash-command / MCP prompt expansion before submission (pre-v2.1.317 backfill)
	"Stop":                 true,
	"SubagentStart":        true,
	"SubagentStop":         true,
	"PreCompact":           true,
	"SessionStart":         true,
	"SessionEnd":           true,
	"TeammateIdle":         true, // multi-agent workflow event (v2.1.33+)
	"TaskCompleted":        true, // multi-agent workflow event (v2.1.33+)
	"ConfigChange":         true, // config file change event (v2.1.49+)
	"WorktreeCreate":       true, // worktree lifecycle event (v2.1.50+)
	"WorktreeRemove":       true, // worktree lifecycle event (v2.1.50+)
	"InstructionsLoaded":   true, // instructions loaded event (v2.1.69+)
	"PostCompact":          true, // fires after compaction completes (v2.1.76+)
	"Elicitation":          true, // MCP elicitation request event (v2.1.76+)
	"ElicitationResult":    true, // MCP elicitation result event (v2.1.76+)
	"StopFailure":          true, // API error stop event (v2.1.78+)
	"CwdChanged":           true, // working directory change event (v2.1.83+)
	"FileChanged":          true, // file change event (v2.1.83+)
	"DirectoryAdded":       true, // working directory registration event (v2.1.219+)
	"TaskCreated":          true, // task creation event (v2.1.84+)
	"PermissionDenied":     true, // auto mode denial event (v2.1.88+)
	"Setup":                true, // repo setup hook with init/maintenance triggers (v2.1.100+)
	"PreSkillShellCommand": true, // refuse a skill/command's inline shell commands on load (v2.1.331)
	"Interrupt":            true, // a turn was interrupted (v2.1.335)
}

// validComponentHookEvents lists hook events valid for agents and skills.
// Components arm tool events plus lifecycle/session events (e.g. handoff-guard,
// afk-loop, loop-until-done wire PreCompact + UserPromptSubmit + Stop hooks).
var validComponentHookEvents = map[string]bool{
	"PreToolUse":       true,
	"PostToolUse":      true,
	"Stop":             true,
	"SubagentStop":     true,
	"UserPromptSubmit": true,
	"PreCompact":       true,
	"PostCompact":      true,
	"SessionStart":     true,
	"SessionEnd":       true,
}

// Hook events that support prompt hooks
var promptHookEvents = map[string]bool{
	"Stop":              true,
	"SubagentStop":      true,
	"UserPromptSubmit":  true,
	"PreToolUse":        true,
	"PermissionRequest": true,
}

// Valid hook types
var validHookTypes = map[string]bool{
	"command":  true,
	"prompt":   true,
	"agent":    true,
	"http":     true,
	"mcp_tool": true, // v2.1.118+: invoke MCP tools directly
}

// matcherRequiredEvents are tool-scoped events whose hook entries must carry a
// 'matcher'. Lifecycle/session events (Stop, PreCompact, UserPromptSubmit, ...)
// have no tool to match and legitimately omit it.
var matcherRequiredEvents = map[string]bool{
	"PreToolUse":         true,
	"PostToolUse":        true,
	"PostToolUseFailure": true,
	"PermissionRequest":  true,
}

// eventLabel builds a sorted, comma-separated label from a hook event map.
func eventLabel(events map[string]bool) string {
	keys := slices.Sorted(maps.Keys(events))
	return strings.Join(keys, ", ")
}

// validateSettingsSpecific implements settings-specific validation rules
func validateSettingsSpecific(data map[string]any, filePath string) []cue.ValidationError {
	var errors []cue.ValidationError

	// Check hooks structure if present
	if hooks, ok := data["hooks"]; ok {
		errors = append(errors, validateHooks(hooks, filePath)...)
	}

	// Check permissions structure if present
	if perms, ok := data["permissions"]; ok {
		errors = append(errors, validatePermissions(perms, filePath)...)
	}

	// Check mcpServers structure if present
	if mcpServers, ok := data["mcpServers"]; ok {
		errors = append(errors, validateMCPServers(mcpServers, filePath)...)
	}

	// Check managed MCP servers separately: they are remote HTTP/SSE entries,
	// unlike user/project mcpServers which may name a command.
	if managedMcpServers, ok := data["managedMcpServers"]; ok {
		errors = append(errors, validateManagedMCPServers(managedMcpServers, filePath)...)
	}

	// Check rules array if present
	if rules, ok := data["rules"]; ok {
		errors = append(errors, validateRules(rules, filePath)...)
	}

	// Check cleanupPeriodDays is >= 1 (v2.1.89+: 0 silently disables transcript persistence)
	if val, ok := data["cleanupPeriodDays"]; ok {
		if num, ok := val.(float64); ok && num < 1 {
			errors = append(errors, cue.ValidationError{
				File:     filePath,
				Message:  "cleanupPeriodDays must be >= 1; 0 silently disables transcript persistence",
				Severity: cue.SeverityError,
				Source:   cue.SourceAnthropicDocs,
			})
		}
	}

	return errors
}
