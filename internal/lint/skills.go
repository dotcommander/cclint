package lint

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
	"github.com/dotcommander/cclint/internal/textutil"
)

// knownSkillFields lists valid frontmatter fields per Anthropic docs and agentskills.io spec
// Sources:
//   - https://code.claude.com/docs/en/skills
//   - https://agentskills.io/specification
var knownSkillFields = map[string]bool{
	// Required fields
	"name":        true, // Optional: skill identifier (defaults to directory name)
	"description": true, // Recommended: what the skill does (critical for discovery)
	// Optional Claude Code fields
	"argument-hint":            true, // Optional: hint shown during autocomplete (e.g., "[issue-number]")
	"disable-model-invocation": true, // Optional: prevent Claude from auto-loading this skill
	"user-invocable":           true, // Optional: show in slash command menu (default true)
	"disallowed-tools":         true,
	"allowed-tools":            true, // Optional: tool access permissions
	"model":                    true, // Optional: model to use when skill is active
	"effort":                   true, // Optional: reasoning effort level (v2.1.80+)
	"context":                  true, // Optional: "fork" for sub-agent context
	"background":               true, // Optional: run forked skill in the background (v2.1.218+)
	"agent":                    true, // Optional: agent type for execution
	"hooks":                    true, // Optional: skill-level hooks (PreToolUse, PostToolUse, Stop)
	// Optional agentskills.io fields
	"license":       true, // Optional: SPDX identifier or license file reference
	"compatibility": true, // Optional: environment requirements (max 500 chars)
	"metadata":      true, // Optional: arbitrary key-value mapping
	// Legacy/common fields
	"version":      true, // Optional: semver version string
	"cross_verify": true, // Optional: signal cross-model verification for high-stakes output
	"triggers":     true,
}

// LintSkills runs linting on skill files using the generic linter.
func LintSkills(rootPath string, quiet bool, verbose bool, noCycleCheck bool, exclude []string) (*LintSummary, error) {
	return lintStandalone(rootPath, quiet, verbose, noCycleCheck, exclude, discovery.FileTypeSkill)
}

// validateSkillBestPractices checks opinionated best practices for skills
func validateSkillBestPractices(filePath string, contents string, fmData map[string]any, root ...string) []cue.ValidationError {
	firstRoot := ""
	if len(root) > 0 {
		firstRoot = root[0]
	}
	return validateSkillBestPracticesWithExclude(filePath, contents, fmData, firstRoot, nil)
}

func validateSkillBestPracticesWithExclude(filePath string, contents string, fmData map[string]any, rootPath string, exclude []string) []cue.ValidationError {
	suggestions := validateBasicSkillFields(fmData, filePath, contents)
	suggestions = append(suggestions, validateSkillContentSections(filePath, contents)...)
	suggestions = append(suggestions, textutil.ValidateToolFieldName(fmData, filePath, contents, "skill")...)
	suggestions = append(suggestions, validateAgentSkillsOSpecFields(fmData, filePath, contents)...)
	directoryPath := filePath
	if rootPath != "" && !filepath.IsAbs(filePath) {
		directoryPath = filepath.Join(rootPath, filePath)
	}
	directoryIssues := ValidateSkillDirectory(directoryPath, contents)
	if rootPath != "" {
		for i := range directoryIssues {
			if rel, err := filepath.Rel(rootPath, directoryIssues[i].File); err == nil {
				directoryIssues[i].File = filepath.ToSlash(rel)
			}
		}
	}
	suggestions = append(suggestions, directoryIssues...)
	suggestions = append(suggestions, validateSkillContentSecurityWithExclude(filePath, contents, directoryPath, rootPath, exclude)...)
	return suggestions
}

// validateBasicSkillFields validates basic skill frontmatter fields.
func validateBasicSkillFields(fmData map[string]any, filePath, contents string) []cue.ValidationError {
	var suggestions []cue.ValidationError
	var warnings []cue.ValidationError

	// XML tag detection and description checks - FROM ANTHROPIC DOCS
	if description, ok := fmData["description"].(string); ok {
		suggestions = append(suggestions, validateSkillDescription(description, filePath, contents)...)
	}

	// argument-hint length check - hints should be concise for autocomplete display
	if ah, ok := fmData["argument-hint"].(string); ok && len(ah) > 80 {
		warnings = append(warnings, cue.ValidationError{
			File:     filePath,
			Message:  fmt.Sprintf("argument-hint is %d chars - keep under 80 for readability in autocomplete", len(ah)),
			Severity: cue.SeverityWarning,
			Source:   cue.SourceAnthropicDocs,
			Line:     textutil.FindFrontmatterFieldLine(contents, "argument-hint"),
		})
	}

	// P3: Semver validation for version field - OUR OBSERVATION
	if version, ok := fmData["version"].(string); ok && version != "" {
		if err := ValidateSemver(version, filePath, textutil.FindFrontmatterFieldLine(contents, "version")); err != nil {
			warnings = append(warnings, *err)
		}
	}

	return append(suggestions, warnings...)
}

// validateSkillContentSections validates content sections of skills.
func validateSkillContentSections(filePath, contents string) []cue.ValidationError {
	var suggestions []cue.ValidationError

	// Check skill size - recommend references for large skills (±10% tolerance: 500 base) - OUR OBSERVATION
	if sizeErr := CheckSizeLimit(contents, 500, 0.10, "skill", filePath); sizeErr != nil {
		suggestions = append(suggestions, *sizeErr)
	}

	// Check for Anti-Patterns section
	suggestions = append(suggestions, checkSkillAntiPatternsSection(filePath, contents)...)

	// Check for Examples section
	suggestions = append(suggestions, checkSkillExamplesSection(filePath, contents)...)

	return suggestions
}

// validateAgentSkillsOSpecFields validates fields per agentskills.io spec.
func validateAgentSkillsOSpecFields(fmData map[string]any, filePath, contents string) []cue.ValidationError {
	var suggestions []cue.ValidationError
	var warnings []cue.ValidationError

	// Rule 052: Validate allowed-tools format
	if tools := textutil.NormalizeStringList(fmData["allowed-tools"]); len(tools) > 0 && !(len(tools) == 1 && tools[0] == "*") {
		allowedTools := strings.Join(tools, " ")
		toolPattern := regexp.MustCompile(`^[A-Z][a-zA-Z]+(\([^)]+\))?$`)
		tokens := strings.Fields(allowedTools)
		for _, token := range tokens {
			if !toolPattern.MatchString(token) {
				warnings = append(warnings, cue.ValidationError{
					File:     filePath,
					Message:  "allowed-tools format should be space-delimited tool names (e.g., 'Bash(git:*) Read Write')",
					Severity: cue.SeverityWarning,
					Source:   cue.SourceAgentSkillsIO,
					Line:     textutil.FindFrontmatterFieldLine(contents, "allowed-tools"),
				})
				break
			}
		}
	}

	// Rule 053: License field validation
	suggestions = append(suggestions, validateSkillLicenseField(fmData, filePath, contents)...)

	// Rule 054: Compatibility field length
	warnings = append(warnings, validateSkillCompatibilityField(fmData, filePath, contents)...)

	// Rule 055: Metadata field structure
	suggestions = append(suggestions, validateSkillMetadataField(fmData, filePath, contents)...)

	return append(suggestions, warnings...)
}

// checkSkillAntiPatternsSection checks for Anti-Patterns section.
func checkSkillAntiPatternsSection(filePath, contents string) []cue.ValidationError {
	lowerContents := strings.ToLower(contents)
	hasAntiPatterns := strings.Contains(contents, "## Anti-Pattern") ||
		strings.Contains(contents, "## Anti-Patterns") ||
		strings.Contains(contents, "### Anti-Pattern") ||
		(strings.Contains(contents, "## Best Practices") && strings.Contains(lowerContents, "### don't")) ||
		strings.Contains(contents, "| Anti-Pattern")

	if !hasAntiPatterns {
		return []cue.ValidationError{{
			File:     filePath,
			Message:  "Consider adding '## Anti-Patterns' section to document common mistakes.",
			Severity: cue.SeveritySuggestion,
			Source:   cue.SourceCClintObserve,
		}}
	}
	return nil
}

// checkSkillExamplesSection checks for Examples section.
func checkSkillExamplesSection(filePath, contents string) []cue.ValidationError {
	hasExamples := strings.Contains(contents, "## Example") ||
		strings.Contains(contents, "## Examples") ||
		strings.Contains(contents, "## Expected Output") ||
		strings.Contains(contents, "## Usage") ||
		strings.Contains(contents, "### Example") ||
		strings.Contains(contents, "references/examples") ||
		strings.Contains(contents, "references/practices") ||
		strings.Contains(contents, "See `references/") ||
		strings.Contains(contents, "## Before/After") ||
		strings.Contains(contents, "## Common Workflows")

	if !hasExamples {
		return []cue.ValidationError{{
			File:     filePath,
			Message:  "Consider adding '## Examples' section to illustrate skill usage.",
			Severity: cue.SeveritySuggestion,
			Source:   cue.SourceCClintObserve,
		}}
	}
	return nil
}

// validateSkillLicenseField validates the license field per agentskills.io spec.
func validateSkillLicenseField(fmData map[string]any, filePath, contents string) []cue.ValidationError {
	if license, ok := fmData["license"].(string); ok {
		if strings.TrimSpace(license) == "" {
			return []cue.ValidationError{{
				File:     filePath,
				Message:  "license field is empty - provide SPDX identifier (e.g., 'MIT', 'Apache-2.0') or license file reference",
				Severity: cue.SeveritySuggestion,
				Source:   cue.SourceAgentSkillsIO,
				Line:     textutil.FindFrontmatterFieldLine(contents, "license"),
			}}
		}
	}
	return nil
}

// validateSkillCompatibilityField validates the compatibility field per agentskills.io spec.
func validateSkillCompatibilityField(fmData map[string]any, filePath, contents string) []cue.ValidationError {
	var errors []cue.ValidationError
	if compat, ok := fmData["compatibility"].(string); ok {
		if len(compat) > 500 {
			errors = append(errors, cue.ValidationError{
				File:     filePath,
				Message:  fmt.Sprintf("compatibility field is %d chars (max 500 per agentskills.io spec)", len(compat)),
				Severity: cue.SeverityWarning,
				Source:   cue.SourceAgentSkillsIO,
				Line:     textutil.FindFrontmatterFieldLine(contents, "compatibility"),
			})
		}
	}
	return errors
}

// validateSkillMetadataField validates the metadata field per agentskills.io spec.
func validateSkillMetadataField(fmData map[string]any, filePath, contents string) []cue.ValidationError {
	if metadata, ok := fmData["metadata"]; ok {
		metaMap, isMap := metadata.(map[string]any)
		if !isMap {
			return []cue.ValidationError{{
				File:     filePath,
				Message:  "metadata field should be key-value mapping (e.g., metadata:\\n  author: example-org\\n  version: \"1.0\")",
				Severity: cue.SeveritySuggestion,
				Source:   cue.SourceAgentSkillsIO,
				Line:     textutil.FindFrontmatterFieldLine(contents, "metadata"),
			}}
		}

		// Validate value types are primitives
		for key, val := range metaMap {
			switch val.(type) {
			case string, int, int64, float64, bool:
				// Valid primitive types
			default:
				return []cue.ValidationError{{
					File:     filePath,
					Message:  fmt.Sprintf("metadata.%s should be primitive value (string, number, or boolean)", key),
					Severity: cue.SeveritySuggestion,
					Source:   cue.SourceAgentSkillsIO,
					Line:     textutil.FindFrontmatterFieldLine(contents, "metadata"),
				}}
			}
		}
	}
	return nil
}

// validateSkillDescription checks description field for style and content issues.
func validateSkillDescription(description, filePath, contents string) []cue.ValidationError {
	var out []cue.ValidationError

	// Anthropic's quick_validate.py rejects all angle brackets — not just XML tags.
	// DetectBareAngleBrackets is a strict superset of DetectXMLTags for this field.
	if bracketErr := DetectBareAngleBrackets(description, "Description", filePath, contents); bracketErr != nil {
		out = append(out, *bracketErr)
	}

	// Every description finding points at the same frontmatter line and source.
	descLine := textutil.FindFrontmatterFieldLine(contents, "description")
	add := func(severity, msg string) {
		out = append(out, cue.ValidationError{
			File:     filePath,
			Message:  msg,
			Severity: severity,
			Source:   cue.SourceAnthropicDocs,
			Line:     descLine,
		})
	}

	// P3: Third-person description check
	firstPersonStarts := []string{"I ", "I'm ", "I'll ", "I've ", "My ", "We ", "We're "}
	for _, fp := range firstPersonStarts {
		if strings.HasPrefix(description, fp) {
			add(cue.SeveritySuggestion, "Skill description should use third person (e.g., 'Analyzes...' not 'I analyze...')")
			break
		}
	}

	if strings.HasPrefix(description, "You ") {
		add(cue.SeveritySuggestion, "Skill description should describe what it does, not address the user")
	}

	if len(description) < 50 {
		add(cue.SeveritySuggestion, fmt.Sprintf("Description is only %d chars. Aim for 50+ to help with skill discovery.", len(description)))
	}

	if len(description) > 1536 {
		add(cue.SeverityWarning, fmt.Sprintf("Description is %d chars, exceeding the 1536-character limit. Skill descriptions over 1536 chars are truncated by Claude Code (v2.1.105).", len(description)))
	}

	lower := strings.ToLower(description)
	hasTrigger := strings.Contains(lower, "use when") ||
		strings.Contains(lower, "use for") ||
		strings.Contains(lower, "use proactively") ||
		strings.Contains(lower, "not for") ||
		strings.Contains(lower, "covers") ||
		strings.Contains(lower, "handles")
	if !hasTrigger && len(description) > 0 {
		add(cue.SeveritySuggestion, "Consider adding trigger phrases like 'Use when...' or 'Use for...' to help skill discovery")
	}

	return out
}

// extractSkillName extracts the skill name from the first heading
func extractSkillName(content, filePath string) string {
	// Try to match "# Heading" pattern
	re := regexp.MustCompile(`^#\s+([^\n]+)`)
	matches := re.FindStringSubmatch(content)
	if len(matches) > 1 {
		name := strings.TrimSpace(matches[1])
		// Clean up common patterns
		name = strings.TrimPrefix(name, "Agent ")
		name = strings.TrimPrefix(name, "Command ")
		name = strings.TrimPrefix(name, "Skill ")
		name = strings.TrimSuffix(name, " Patterns")
		name = strings.ToLower(strings.ReplaceAll(name, " ", "-"))
		return name
	}

	// Fallback to directory name
	parts := strings.Split(filePath, "/")
	if len(parts) > 0 {
		dirName := parts[len(parts)-1]
		return dirName
	}

	return ""
}
