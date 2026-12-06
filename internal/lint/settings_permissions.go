package lint

import (
	"fmt"
	"strings"

	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/surface"
	"github.com/dotcommander/cclint/internal/textutil"
)

// validatePermissions validates the permissions section of settings.json.
// Expected structure: optional allow/deny/ask arrays, defaultMode string, the
// blockReads/blockWritesOutsideWorkingDirectories and denyInsteadOfPrompting
// booleans, and the disable*/additionalDirectories policy keys.
func validatePermissions(perms any, filePath string) []cue.ValidationError {
	var errors []cue.ValidationError

	permsMap, ok := perms.(map[string]any)
	if !ok {
		errors = append(errors, cue.ValidationError{
			File:     filePath,
			Message:  "permissions must be an object with optional 'allow', 'deny', and 'ask' arrays",
			Severity: cue.SeverityError,
			Source:   cue.SourceAnthropicDocs,
		})
		return errors
	}

	for key, val := range permsMap {
		if key == "defaultMode" || key == "disableAutoMode" || key == "disableBypassPermissionsMode" {
			// Claude Code v2.1.296 reads permissions.disableAutoMode and
			// permissions.disableBypassPermissionsMode (each honoring the literal
			// "disable") alongside defaultMode.
			if _, ok := val.(string); !ok {
				errors = append(errors, cue.ValidationError{
					File:     filePath,
					Message:  fmt.Sprintf("permissions.%s must be a string", key),
					Severity: cue.SeverityError,
					Source:   cue.SourceAnthropicDocs,
				})
			}
			continue
		}
		if key == "blockReadsOutsideWorkingDirectories" || key == "blockWritesOutsideWorkingDirectories" || key == "denyInsteadOfPrompting" {
			if _, ok := val.(bool); !ok {
				errors = append(errors, cue.ValidationError{
					File:     filePath,
					Message:  fmt.Sprintf("permissions.%s must be a boolean", key),
					Severity: cue.SeverityError,
					Source:   cue.SourceAnthropicDocs,
				})
			}
			continue
		}
		if key == "additionalDirectories" {
			arr, ok := val.([]any)
			if !ok {
				errors = append(errors, cue.ValidationError{
					File:     filePath,
					Message:  "permissions.additionalDirectories must be an array of directory paths",
					Severity: cue.SeverityError,
					Source:   cue.SourceAnthropicDocs,
				})
				continue
			}
			for i, entry := range arr {
				if s, ok := entry.(string); !ok || s == "" {
					errors = append(errors, cue.ValidationError{
						File:     filePath,
						Message:  fmt.Sprintf("permissions.additionalDirectories[%d]: each entry must be a non-empty string", i),
						Severity: cue.SeverityError,
						Source:   cue.SourceAnthropicDocs,
					})
				}
			}
			continue
		}
		if key != "allow" && key != "deny" && key != "ask" {
			errors = append(errors, cue.ValidationError{
				File:     filePath,
				Message:  fmt.Sprintf("permissions: unknown key '%s'. Supported keys: allow, deny, ask, defaultMode, disableAutoMode, disableBypassPermissionsMode, blockReadsOutsideWorkingDirectories, blockWritesOutsideWorkingDirectories, denyInsteadOfPrompting, additionalDirectories", key),
				Severity: cue.SeverityError,
				Source:   cue.SourceAnthropicDocs,
			})
			continue
		}

		errors = append(errors, validatePermissionEntries(val, key, filePath)...)
	}

	return errors
}

// validatePermissionEntries validates a single permission list (allow, deny, or ask).
func validatePermissionEntries(entries any, listName string, filePath string) []cue.ValidationError {
	var errors []cue.ValidationError

	arr, ok := entries.([]any)
	if !ok {
		errors = append(errors, cue.ValidationError{
			File:     filePath,
			Message:  fmt.Sprintf("permissions.%s must be an array of tool permission strings", listName),
			Severity: cue.SeverityError,
			Source:   cue.SourceAnthropicDocs,
		})
		return errors
	}

	catalog, err := surface.Builtin()
	if err != nil {
		return []cue.ValidationError{{File: filePath, Message: err.Error(), Severity: cue.SeverityError, Source: cue.SourceCClintObserve}}
	}
	for i, entry := range arr {
		str, ok := entry.(string)
		if !ok || str == "" {
			errors = append(errors, cue.ValidationError{
				File:     filePath,
				Message:  fmt.Sprintf("permissions.%s[%d]: each entry must be a non-empty string", listName, i),
				Severity: cue.SeverityError,
				Source:   cue.SourceAnthropicDocs,
			})
			continue
		}

		// Extract tool name from patterns like "Bash(npm*)" or plain "Read"
		toolName := canonicalToolName(str)
		if !isKnownTool(toolName, catalog) {
			errors = append(errors, cue.ValidationError{
				File:     filePath,
				Message:  fmt.Sprintf("permissions.%s[%d]: unrecognized tool name '%s' in '%s'", listName, i, toolName, str),
				Severity: cue.SeveritySuggestion,
				Source:   cue.SourceCClintObserve,
			})
		}
	}

	return errors
}

// canonicalToolName returns the base tool name used for validation.
// "Bash(npm*)" -> "Bash", "Read" -> "Read", "mcp__foo" -> "mcp__"
func canonicalToolName(entry string) string {
	base := textutil.ExtractBaseToolName(entry)
	if strings.HasPrefix(base, "mcp__") {
		return "mcp__"
	}
	return base
}

// isKnownTool checks whether a tool name is in the known tools set.
func isKnownTool(name string, catalog *surface.Catalog) bool {
	return name == "mcp__" || name == "*" || catalog.HasTool(name)
}
