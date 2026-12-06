# CUE Schema Reference

## Purpose of CUE Validation

CCLint uses CUE (Configure, Unite, Execute) schemas to provide structural validation of component frontmatter. CUE is a configuration language that excels at data validation, constraint enforcement, and type checking.

The validation pipeline:

1. **Frontmatter Extraction** - YAML frontmatter is parsed from markdown files
2. **CUE Schema Validation** - Frontmatter data is validated against type-safe CUE schemas
3. **Go-Based Best Practice Checks** - Additional semantic checks (line limits, patterns, etc.)
4. **Scoring** - Quality scores (0-100) are calculated based on validation results

CUE schemas provide:
- **Type Safety**: Ensures fields match expected types (string, int, bool, arrays)
- **Format Validation**: Regex patterns enforce naming conventions (e.g., lowercase names)
- **Constraint Enforcement**: Length limits, required fields, value constraints
- **Extensibility**: Open schemas (`...`) allow additional fields without breaking validation

## Schema Locations

Schemas are embedded in the cclint binary via `//go:embed`:

```
internal/cue/schemas/
├── agent.cue           # Agent frontmatter schema
├── command.cue         # Command frontmatter schema
├── skill.cue           # Skill frontmatter schema
├── settings.cue        # Settings.json schema
├── claude_md.cue       # Context-file schema (reference links, sections)
└── component_hooks.cue # Definitions-only fragment composed into agent/command/skill schemas
```

## Agent Schema

**File**: `internal/cue/schemas/agent.cue`

**Source**: [https://code.claude.com/docs/en/sub-agents](https://code.claude.com/docs/en/sub-agents)

### Required Fields

| Field | Type | Constraints | Description |
|-------|------|-------------|-------------|
| `name` | string | `^[a-z0-9-]+$`, max 64 chars | Lowercase, numbers, hyphens only |
| `description` | string | non-empty, max 1024 chars | Agent description |

### Optional Fields

| Field | Type | Values | Description |
|-------|------|--------|-------------|
| `model` | string | See [Model Values](#model-values) | Model preference |
| `color` | string | `red`, `blue`, `green`, `yellow`, `purple`, `orange`, `pink`, `cyan`, `gray`, `magenta`, `white` | Terminal color |
| `tools` | `*`, string, array | `*` for all, or tool names | Tool access allowlist (agents use `tools:` not `allowed-tools:`) |
| `disallowedTools` | `*`, string, array | Tool names | Tool access denylist |
| `permissionMode` | string | `default`, `acceptEdits`, `bypassPermissions`, `plan`, `dontAsk`, `auto` | Permission handling |
| `skills` | string | comma-separated skill names | Skills to preload into agent context |
| `hooks` | object | Event → hooks mapping | Agent-level hooks; see [Component Hooks](#component-hooks) |

### Known Tools

```
Read, Write, Edit, MultiEdit, Glob, Grep, LS, Bash, Task, Agent,
NotebookEdit, WebFetch, WebSearch, TodoWrite, AskUserQuestion, TaskCreate,
TaskUpdate, TaskList, TaskGet, TaskStop, KillBash, KillShell, Skill, LSP,
DBClient, SendMessage, Monitor, RemoteTrigger, Workflow, EnterPlanMode,
ExitPlanMode, EnterWorktree, ExitWorktree, CronCreate, CronDelete, CronList,
ScheduleWakeup, PushNotification, REPL, EndConversation, SendFeedback,
JavaScript, ToolSearch, SendUserMessage
```

### Hooks Format

```yaml
hooks:
  PreToolUse:
    - matcher: "Bash"
      hooks:
        - type: command
          command: /path/to/script.sh
          timeout: 30
          once: false
  Stop:
    - hooks:
        - type: command
          command: /cleanup.sh
```

### Component Hooks

The shared component hook schema (`component_hooks.cue`) accepts any event-name key, rather than restricting the map to a fixed list. Component hook entries contain optional `matcher` and required `hooks` arrays; their commands have `type: command` and optional `command` or exec-form `args`. This is narrower than [settings hooks](#settings-schema): component hooks do not accept `prompt`, `agent`, `http`, or `mcp_tool` command types.

**Component hook fields**:
- `matcher` (optional): Tool name pattern to match
- `hooks`: Array of hook commands
  - `type`: Must be `"command"`
  - `command`: Shell command to execute
  - `timeout`: Timeout in seconds (optional)
  - `once`: Run only once per session (optional, v2.1.0+)
  - `args`: Exec-form argument array (optional alternative to `command`)
  - `continueOnBlock`: Continue after a PostToolUse rejection (optional)
  - `onFailure`: `continue` or `block` (optional)
  - `if`: Conditional expression (optional)

### Example

```yaml
---
name: code-poet-agent
description: Deep code-improvement specialist for architectural pattern detection
model: opus
color: purple
tools:
  - Read
  - Write
  - Edit
  - Grep
permissionMode: default
skills: claude-code-skills,component-optimization-patterns
hooks:
  PreToolUse:
    - matcher: Write
      hooks:
        - type: command
          command: .claude/hooks/pre-write-check
---
```

## Command Schema

**File**: `internal/cue/schemas/command.cue`

**Source**: [https://code.claude.com/docs/en/slash-commands](https://code.claude.com/docs/en/slash-commands)

### Required Fields

**None** - All fields are optional per Claude Code specification.

### Optional Fields

| Field | Type | Constraints | Description |
|-------|------|-------------|-------------|
| `name` | string | `^[a-z0-9-]+$`, max 64 chars | Command name (defaults to filename) |
| `description` | string | max 1024 chars | Command description for help |
| `allowed-tools` | `*`, string, array | `*` for all, or tool names | Tools available to command (commands use `allowed-tools:` not `tools:`) |
| `argument-hint` | string | - | Argument hint text for help |
| `model` | string | See [Model Values](#model-values) | Model preference |
| `disable-model-invocation` | bool | - | Prevent SlashCommand tool from calling |
| `disallowed-tools` | `*`, string, array | Tool names | Tools removed from model while command is active (v2.1.152+) |
| `hooks` | object | Event → hooks mapping | Command-level hooks |

### Hooks Format

Same [component hook format](#component-hooks) as agents.

### Example

```yaml
---
name: commit
description: Repository hygiene + commit organization
model: sonnet
allowed-tools:
  - Bash
  - Grep
  - Glob
argument-hint: "[options]"
hooks:
  PreToolUse:
    - matcher: Bash
      hooks:
        - type: command
          command: .claude/hooks/pre-commit-check
---
```

## Skill Schema

**File**: `internal/cue/schemas/skill.cue`

**Sources**:
- [https://code.claude.com/docs/en/skills](https://code.claude.com/docs/en/skills)
- [https://agentskills.io/specification](https://agentskills.io/specification)

### Required Fields

| Field | Type | Constraints | Description |
|-------|------|-------------|-------------|
| `name` | string | `^[a-z0-9]+(-[a-z0-9]+)*$`, max 64 chars | No leading/trailing/consecutive hyphens |
| `description` | string | non-empty, max 1536 chars | Skill description |

### Optional Claude Code Fields

| Field | Type | Values | Description |
|-------|------|--------|-------------|
| `argument-hint` | string | e.g., `[issue-number]` | Hint shown during autocomplete |
| `disable-model-invocation` | bool | `false` (default) | Prevent Claude from auto-loading this skill |
| `user-invocable` | bool | `true` (default) | Include in slash command menu |
| `background` | bool | `true`/`false`, or Claude boolean literals `yes`/`no`/`on`/`off`/`1`/`0` | Run the skill in the background (v2.1.218+) |
| `allowed-tools` | `*`, string, array | `*` for all, or tool names | Tools available (skills use `allowed-tools:` not `tools:`) |
| `model` | string | `sonnet`, `opus`, `haiku`, `sonnet[1m]`, `opusplan`, `inherit`, or full model name | Model preference |
| `context` | string | `fork` | Run in forked sub-agent context |
| `agent` | string | Agent name | Agent type for execution |
| `disallowed-tools` | `*`, string, array | Tool names | Tools removed from model while skill is active (v2.1.152+) |
| `hooks` | object | Event → hooks mapping | Skill-level [component hooks](#component-hooks) |

### Optional AgentSkills.io Fields

| Field | Type | Constraints | Description |
|-------|------|-------------|-------------|
| `license` | string | SPDX identifier | License identifier or file reference |
| `compatibility` | string | max 500 chars | Environment requirements |
| `metadata` | object | String/number/bool values | Arbitrary key-value mapping |

### String Substitutions (v2.1.9+)

Available in skill hook commands:
- `${CLAUDE_SESSION_ID}` - Current session ID

### Hooks Format

Same [component hook format](#component-hooks) as agents.

### Example

```yaml
---
name: react-patterns
description: Implements core React 19+ patterns including hooks, state management, and accessibility
model: sonnet
allowed-tools: "*"
context: fork
user-invocable: true
license: MIT
compatibility: React 19+, Node.js 20+
metadata:
  version: "1.0.0"
  author: Example Author
hooks:
  PreToolUse:
    - matcher: Write
      hooks:
        - type: command
          command: .claude/hooks/react-pre-write
---
```

## Settings Schema

**File**: `internal/cue/schemas/settings.cue`

**Target**: `.claude/settings.json`

### Optional Fields

| Field | Type | Description |
|-------|------|-------------|
| `hooks` | object | Event → hooks mapping |
| `language` | string | Response language (e.g., `"japanese"`, `"spanish"`) - v2.1.0+ |
| `respectGitignore` | bool | Git integration - per-project @-mention picker - v2.1.0+ |
| `plansDirectory` | string | Custom plans directory path (default: `.claude/plans`) - v2.1.9+ |
| `model` | string | Default model |
| `permissions` | object | Permission rules, optional `defaultMode`, `blockReadsOutsideWorkingDirectories` - v2.1.257+, `blockWritesOutsideWorkingDirectories` - v2.1.314+, and `denyInsteadOfPrompting` (bool, deny prompts instead of waiting - v2.1.319+) |
| `mcp` | object | MCP server settings (supports `auto:N` syntax for tool search threshold) - v2.1.9+ |
| `managedMcpServers` | object | Managed HTTP/SSE MCP servers keyed by name; command entries are invalid - v2.1.259+ |
| `sandbox` | object | Sandbox settings - v2.1.83+ |
| `sandbox.excludedCommands` | `[...string]` | Command patterns excluded from the sandbox - the whole command or its start followed by ` *` |
| `sandbox.autoAllowBashIfSandboxed` | bool | Approve sandboxed Bash commands without a permission prompt (macOS/Linux/WSL, default false) - v2.1.325+ |
| `sandbox.filesystem.allowWrite` | `[...string]` | Paths sandboxed commands may write; merged with Edit permission rules - v2.1.326+ |
| `sandbox.filesystem.denyWrite` | `[...string]` | Paths sandboxed commands may not write; merged with Edit deny rules - v2.1.326+ |
| `sandbox.filesystem.denyRead` | `[...string]` | Paths sandboxed commands may not read; merged with Read deny rules - v2.1.326+ |
| `sandbox.filesystem.allowRead` | `[...string]` | Re-allow reads within `denyRead` paths; takes precedence over `denyRead` - v2.1.326+ |
| `sandbox.filesystem.allowManagedReadPathsOnly` | bool | Managed-only: when true, only `allowRead` paths from policySettings are used - v2.1.326+ |
| `sandbox.network.allowedDomains` | `[...string]` | Domains the sandbox may reach (e.g. `"*.anthropic.com"`) - v2.1.83+ |
| `sandbox.network.deniedDomains` | `[...string]` | Domains blocked even when a wildcard `allowedDomains` would permit them - v2.1.113+ |
| `sandbox.network.strictAllowlist` | bool | Require an explicit network allowlist - v2.1.219+ |
| `sandbox.credentials.files[].mode` | string | `deny` or `mask` for credential-file handling - `mask` v2.1.221+ |
| `sandbox.credentials.files[]` masking fields | object fields | `extract`, `onExtractNoMatch`, `decode: "jwt"`, and `maskClaims` - v2.1.224+ |
| `sandbox.credentials.envVars[]` masking fields | object fields | `mode`, `extract`, `onExtractNoMatch`, `decode`, and `maskClaims` - v2.1.224+ |
| `sandbox.credentials.awsPairs` | array of objects | Required `accessKeyIdVar` and `secretAccessKeyVar`, optional `sessionTokenVar` - v2.1.224+ |
| `sandbox.credentials.sigv4` | object | `streaming`, `presigned`, and `sigv4a`: `deny` or `passthrough` - v2.1.224+ |
| `crossSessionInbound` | string | `accept`, `hold`, or `refuse` - v2.1.224+ |
| `dialogExpiry` | string | `60s`, `5m`, `10m`, or `never` - v2.1.224+ |
| `strictKnownMarketplaces` | `[...#MarketplaceSource]` | Managed marketplace source allowlist |
| `allowManagedHooksOnly` | bool | When set, only hooks from managed/enterprise settings and force-enabled plugins run - v2.1.101+ |
| `allowManagedDomainsOnly` | bool | When set, `sandbox.network.allowedDomains` from non-managed sources are ignored - v2.1.126+ |
| `allowManagedReadPathsOnly` | bool | When set, `sandbox.allowedReadPaths` from non-managed sources are ignored - v2.1.126+ |
| `allowedHttpHookUrls` | `[...string]` | Managed-only: URL patterns HTTP hooks may target (`*` wildcard) - binary-verified v2.1.328, present since v2.1.326 |
| `httpHookAllowedEnvVars` | `[...string]` | Managed-only: env var names HTTP hooks may interpolate into headers; intersected with hook `allowedEnvVars` - binary-verified v2.1.328, present since v2.1.326 |
| `wslInheritsWindowsSettings` | bool | WSL on Windows inherits Windows-side managed settings (policy key) - v2.1.118+ |
| `prUrlTemplate` | string | Custom code-review URL for the footer PR badge instead of github.com - v2.1.119+ |
| `allowAllClaudeAiMcps` | bool | Enterprise managed setting loading claude.ai cloud MCP connectors alongside managed-mcp.json - v2.1.149+ |
| `pluginSuggestionMarketplaces` | `[...#MarketplaceSource]` | Managed setting allowlisting org marketplaces whose plugins may be suggested via context-aware tips - v2.1.152+ |
| `prependPlugins` / `appendPlugins` | `[...string]` | Ordered plugin specifiers (`name@marketplace`, primarily managed tier); prepend entries load before the rest, append after - runtime-shape-verified v2.1.325 |
| `pluginDigests` | object | Deprecated and ignored (v2.1.323+): map of marketplace name to plugin digests; settings that hold it still load |
| `allowedMcpServers` | `[...string]` | Managed-settings MCP server allowlist (entry shape inferred) |
| `deniedMcpServers` | `[...string]` | Managed-settings MCP server denylist (entry shape inferred) |
| `agent` | string | Default subagent for dispatched sessions; overridable via `--agent <name>` - v2.1.157+ |
| `timeFormat` | string | `"auto"`, `"12-hour"`, `"24-hour"`, `"24-hour-utc"`, or a strftime pattern - v2.1.257+ |
| `timeZone` | string | IANA time zone used for UI timestamps - v2.1.257+ |
| `attributionProject` | string | Session billing group (`claude_proj_`/`chan_` ID or UUID); empty string names none and stops lower-precedence files - v2.1.327+ |
| `attributionProjectPolicy` | object | Managed-only: `{default?: string}` default billing group for `attributionProject` - v2.1.327+ |

### Hooks Format

Hook types include `command`, `prompt`, `agent` (v2.1.0+), `http` (v2.1.63+), and `mcp_tool` (v2.1.118+):

```json
{
  "hooks": {
    "SessionStart": [
      {
        "matcher": ".*",
        "hooks": [
          {
            "type": "command",
            "command": "/path/to/startup-script.sh",
            "timeout": 30
          }
        ]
      }
    ]
  },
  "language": "spanish",
  "respectGitignore": true
}
```

#### Hook Events

`PreToolUse`, `PermissionRequest`, `PostToolUse`, `PostToolUseFailure`, `PostToolBatch`, `Notification`, `UserPromptSubmit`, `UserPromptExpansion`, `Stop`, `StopFailure`, `SubagentStart`, `SubagentStop`, `PreCompact`, `SessionStart`, `SessionEnd`, `TeammateIdle`, `TaskCompleted`, `TaskCreated`, `ConfigChange`, `WorktreeCreate`, `WorktreeRemove`, `InstructionsLoaded`, `PostCompact`, `Elicitation`, `ElicitationResult`, `CwdChanged`, `FileChanged`, `DirectoryAdded`, `PermissionDenied`, `Setup`, `MessageDisplay`, `PreModelSwitch`, `PostModelSwitch`, `PreSkillShellCommand` (v2.1.331), `Interrupt` (v2.1.335)

This is the canonical hook-event list; other pages link here rather than restating it.

**Hook Fields**:
- `matcher`: Pattern to match (optional for some events)
- `hooks`: Array of hook commands
  - `type`: `command`, `prompt`, `agent` (v2.1.0+), `http` (v2.1.63+), or `mcp_tool` (v2.1.118+)
  - `command`: Shell command (for type=command)
  - `timeout`: Timeout in seconds, default 30
  - `once`: Run only once per session (v2.1.0+)
  - `statusMessage`: Custom spinner message displayed while the hook runs (v2.1.63+)
  - `url`: URL for HTTP hooks (required when type is "http") (v2.1.63+)
  - `headers`: Additional HTTP headers, `{[string]: string}` (http only, v2.1.63+)
  - `allowedEnvVars`: Env vars allowed in header interpolation, `[...string]` (http only, v2.1.63+)
  - `server`: MCP server name (required when type is "mcp_tool") (v2.1.118+)
  - `tool`: MCP tool name (required when type is "mcp_tool") (v2.1.118+)
  - `input`: Tool input for mcp_tool hooks — string or object; supports `${path}` interpolation (e.g. `${tool_input.file_path}`) (v2.1.118+)
  - `async`: Run the hook asynchronously (settings hooks only)
  - `args`: Exec-form arguments, `[...string]` — alternative to `command` for type=`command` (v2.1.139+)
  - `continueOnBlock`: Feed the hook's rejection reason back to Claude and continue the turn (PostToolUse only, v2.1.139+)
  - `if`: Condition expression gating hook execution
  - `model`: Model override for type=`prompt` and type=`agent` hooks (v2.1.300+)
  - `prompt`: Prompt text (for type=`prompt`)
  - `onFailure`: `continue` or `block` when a hook cannot start, times out, or exits unexpectedly (v2.1.295+; command/http hooks, mcp_tool since v2.1.328+)

## Validation Rules Summary

| Component | Required Fields | Naming Convention | Max Length |
|-----------|-----------------|-------------------|------------|
| Agent | `name`, `description` | `^[a-z0-9-]+$` | name: 64, description: 1024 |
| Command | None | `^[a-z0-9-]+$` (if provided) | name: 64, description: 1024 |
| Skill | `name`, `description` | `^[a-z0-9]+(-[a-z0-9]+)*$` | name: 64, description: 1536 |
| Settings | None | - | - |

## Common Patterns

### Tools vs Allowed-Tools

- **Agents**: Use `tools:` field
- **Commands**: Use `allowed-tools:` field
- **Skills**: Use `allowed-tools:` field

### Model Values

Standard model names:
- `sonnet` - Default model for most tasks
- `opus` - Complex reasoning, architecture
- `haiku` - Quick tasks, lookups
- `fable` - Fable model
- `best` - Best available model
- `sonnet[1m]` - Extended context
- `opus[1m]`, `fable[1m]`, `haiku[1m]`, `best[1m]` - Extended-context variants
- `opusplan` - Planning mode
- `opusplan[1m]` - Planning mode with extended context
- `inherit` - Use parent model
- `claude-opus-5` - Claude Opus 5 alias (v2.1.219+)

Full model names are also accepted (e.g., `claude-sonnet-4-20250514`, `claude-fable-5[1m]`).

### Marketplace Source Values

Marketplace sources include `github`, `git`, `git-subdir`, `url`, `npm`, `file`, `directory`, `hostPattern`, `settings`, and `archive` (v2.1.224+).

### Color Values (Agents Only)

Only 11 standard colors supported:
`red`, `blue`, `green`, `yellow`, `purple`, `orange`, `pink`, `cyan`, `gray`, `magenta`, `white`
