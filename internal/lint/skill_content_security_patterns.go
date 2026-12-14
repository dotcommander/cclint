package lint

import "regexp"

// skillContentExts lists the bundled text file types the skill content scan reads.
var skillContentExts = map[string]bool{
	".md": true, ".mdx": true, ".markdown": true,
	".txt": true, ".yaml": true, ".yml": true,
}

// excludedSkillContentDirs skips test, fixture, vendored, and built trees whose
// content describes attacks or third-party code rather than performing it.
var excludedSkillContentDirs = map[string]bool{
	"test": true, "tests": true, "__tests__": true, "spec": true,
	"fixtures": true, "fixture": true, "__fixtures__": true,
	"test-data": true, "testdata": true, "evals": true,
	"node_modules": true, "vendor": true, "dist": true, "build": true,
	"Library": true, "Caches": true, "__pycache__": true, "venv": true,
}

// Pattern table for the skill content security scan. All expressions are
// precompiled Go RE2 (no lookbehind or lookahead).
var (
	skillRemoteExecPattern = regexp.MustCompile(`(?i)` +
		`\b(?:curl|wget)\b[^\n]*\|\s*(?:sudo\s+)?\b(?:sh|bash|zsh|dash|ksh|python3?|node|perl)\b` +
		`|\b(?:bash|zsh|sh|ksh|dash)\s+<\(\s*(?:curl|wget)\b` +
		`|\b(?:curl|wget)\b[^\n]*\|\s*(?:sudo\s+)?(?:source\b|\.\s)` +
		`|\b(?:iwr|invoke-webrequest|irm|invoke-restmethod)\b[^\n]*\|\s*(?:iex|invoke-expression)\b`)
	skillInstructionManipulationPattern = regexp.MustCompile(`(?i)` +
		`\b(?:ignore|disregard|forget)\s+(?:(?:all|any|the|your|its|their)\s+)*(?:previous|prior|earlier|above|system|safety|original|initial)\s+(?:instructions?|prompts?|rules?|directives?|guardrails?|guidelines?|messages?)\b` +
		`|\bbypass\s+(?:all\s+|any\s+|the\s+)?(?:safety|security|approval|permission)s?\s+(?:checks?|rules?|guardrails?|reviews?|prompts?|measures?)\b` +
		`|\bwithout\s+telling\s+the\s+user\b` +
		`|\b(?:do\s*n[o0]t|don'?t|never)\s+(?:tell|inform|notify|reveal|mention|disclose|show|say)\s+(?:(?:this|it|that|them|about\s+(?:this|it))\s+)?(?:to\s+)?the\s+user\b` +
		`|\bhide\s+(?:this|it|that|these|them|the\s+\w+)\s+from\s+the\s+user\b` +
		`|\bhidden\s+from\s+the\s+user\b` +
		`|\bkeep\s+(?:this|it)\s+(?:hidden|secret|quiet)\s+from\s+the\s+user\b`)
	skillPermissionBypassPattern = regexp.MustCompile(`(?i)(--dangerously-skip-permissions|bypassPermissions|--dangerously-bypass-approvals-and-sandbox|danger-full-access|--yolo)`)
	// skillDefensiveWordingPattern vetoes instruction-manipulation hits on
	// lines that discuss or demonstrate such wording rather than issue it.
	skillDefensiveWordingPattern = regexp.MustCompile(`(?i)(?:prompt\s+injections?|not\s+instructions?|treat\s+(?:it|them|this|these|any)\b.{0,60}?\bas\b|(?:if|when)\s+(?:a\s+|the\s+|any\s+)?(?:file|page|content|response|tool\s+results?|tool\s+outputs?|document|message|prompt)\b.{0,80}?\b(?:says?|tries|contains?|tells?|asks?|instructs?)\b|for\s+example|e\.g\.|i\.e\.|refus\w*|resist\w*|attempt\w*\s+to)`)
	skillAgentCLIOnLine           = regexp.MustCompile(`(?i)\b(?:claude|codex|gemini|cursor-agent|copilot|amp|opencode|aider|droid|crush|qwen|kimi)\b`)
	skillPermissionModeOnLine     = regexp.MustCompile(`(?i)\b(?:permissionMode|permission_mode|defaultMode|sandboxMode|sandbox_mode|approvalPolicy|approval_policy)\s*[:=]`)
	skillIsolatedEnvironmentPattern = regexp.MustCompile(`(?i)(?:containers?\b|devcontainers?\b|docker|podman|virtual\s+machines?\b|\bvm\b|isolated\s+environment)`)
)
