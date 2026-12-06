package schemas

import "strings"

// ============================================================================
// Skill Schema
// Source: https://code.claude.com/docs/en/skills
// String substitutions available in skills:
//   ${CLAUDE_SESSION_ID} - current session ID (v2.1.9+)
//   ${CLAUDE_SKILL_DIR} - skill's own directory path (v2.1.69+)
// ============================================================================

// #KnownTool comes from the shared surface.cue fragment.

// ============================================================================
// Skill Hook Definitions
// ============================================================================

// Component hook definitions (#SkillHookCommand, #SkillHook, #SkillHooks)
// are aliases from component_hooks.cue, composed by schema_loader.go.

// ============================================================================
// Skill Schema
// ============================================================================

// Claude Code accepts bool, 0/1, or yes/no/on/off strings for skill booleans (v2.1.218+).
#ClaudeBool: bool | 0 | 1 | =~"(?i)^(yes|no|on|off|1|0)$"

// Skill frontmatter schema
// Source: https://code.claude.com/docs/en/skills
// Extended: https://agentskills.io/specification
#Skill: {
	// Optional in frontmatter (name defaults to directory name; description is recommended)
	// Name: lowercase, numbers, hyphens only. No leading/trailing/consecutive hyphens.
	name?: string & =~("^[a-z0-9]+(-[a-z0-9]+)*$") & strings.MaxRunes(64)
	description?: string & !="" & strings.MaxRunes(1536)      // non-empty description, max 1536 chars (v2.1.105 raised from 250)

	// Optional Claude Code fields
	"argument-hint"?: string                                  // hint shown during autocomplete (e.g., "[issue-number]")
	"disable-model-invocation"?: #ClaudeBool                  // prevent Claude from auto-loading this skill
	"user-invocable"?: #ClaudeBool                            // show in slash command menu (default true)
	"allowed-tools"?: "*" | string | [...#KnownTool | =~"^mcp__" | =~"^[A-Za-z]+\\(.*\\)$"]          // skills use 'allowed-tools:', NOT 'tools:'
	"disallowed-tools"?: "*" | string | [...#KnownTool | =~"^mcp__" | =~"^[A-Za-z]+\\(.*\\)$"]       // remove tools from model while skill is active (v2.1.152+)
	model?: #Model                                            // model to use when skill is active
	effort?: string                                           // reasoning effort level (v2.1.80+)
	context?: "fork"                                          // run skill in forked sub-agent context
	background?: #ClaudeBool                                  // run forked skill in the background (v2.1.218+)
	agent?: string                                            // agent type for execution
	hooks?: #SkillHooks                                       // skill-level hooks (PreToolUse, PostToolUse, Stop)

	// Optional agentskills.io fields
	license?: string                                          // SPDX identifier or license file reference
	compatibility?: string & strings.MaxRunes(500)            // environment requirements (max 500 chars)
	metadata?: {[string]: string | number | bool}             // arbitrary key-value mapping

	// Allow additional fields
	...
}

// Validation entry point for skills
validate: {
	input: #Skill
	result: true
}
