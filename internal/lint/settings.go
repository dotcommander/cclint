package lint

import (
	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
)

// LintSettings runs linting on settings files using the generic linter.
func LintSettings(rootPath string, quiet bool, verbose bool, noCycleCheck bool, exclude []string) (*LintSummary, error) {
	return lintStandalone(rootPath, quiet, verbose, noCycleCheck, exclude, discovery.FileTypeSettings)
}

// Valid hook types
var validHookTypes = map[string]bool{
	"command":  true,
	"prompt":   true,
	"agent":    true,
	"http":     true,
	"mcp_tool": true, // v2.1.118+: invoke MCP tools directly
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
