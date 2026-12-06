package cue

import (
	"strings"
	"testing"
)

// TestNewValidator tests the Validator constructor
func TestNewValidator(t *testing.T) {
	v := NewValidator()
	if v == nil {
		t.Fatal("NewValidator returned nil")
	}
	if v.ctx == nil {
		t.Error("Validator.ctx is nil")
	}
	if v.schemas == nil {
		t.Error("Validator.schemas is nil")
	}
	if len(v.schemas) != 0 {
		t.Errorf("Expected empty schemas map, got %d entries", len(v.schemas))
	}
}

// TestLoadSchemas tests loading embedded CUE schemas
func TestLoadSchemas(t *testing.T) {
	v := NewValidator()
	err := v.LoadSchemas()

	if err != nil {
		t.Errorf("LoadSchemas failed: %v", err)
	}

	// Check that schemas were loaded
	expectedSchemas := []string{"agent", "command", "skill", "settings", "claude_md"}
	for _, name := range expectedSchemas {
		if _, ok := v.schemas[name]; !ok {
			t.Errorf("Expected schema %q to be loaded", name)
		}
	}
}

// TestValidateAgent tests agent validation with valid and invalid data
func TestValidateAgent(t *testing.T) {
	tests := []struct {
		name      string
		data      map[string]any
		wantError bool
	}{
		{
			name: "valid agent",
			data: map[string]any{
				"name":        "test-agent",
				"description": "A test agent",
				"model":       "sonnet",
				"color":       "blue",
				"tools":       "*",
			},
			wantError: false,
		},
		{
			name: "valid agent minimal",
			data: map[string]any{
				"name":        "minimal-agent",
				"description": "Minimal valid agent",
			},
			wantError: false,
		},
		{
			name: "invalid name - uppercase",
			data: map[string]any{
				"name":        "TestAgent",
				"description": "Agent with uppercase name",
			},
			wantError: true,
		},
		{
			name: "invalid name - spaces",
			data: map[string]any{
				"name":        "test agent",
				"description": "Agent with spaces in name",
			},
			wantError: true,
		},
		{
			name: "missing required name",
			data: map[string]any{
				"description": "Agent without name",
			},
			wantError: true,
		},
		{
			name: "missing required description",
			data: map[string]any{
				"name": "test-agent",
			},
			wantError: true,
		},
		{
			name: "empty description",
			data: map[string]any{
				"name":        "test-agent",
				"description": "",
			},
			wantError: true,
		},
		{
			name: "invalid model",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with invalid model",
				"model":       "gpt-4",
			},
			wantError: true,
		},
		{
			name: "invalid color",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with invalid color",
				"color":       "turquoise",
			},
			wantError: true,
		},
		{
			name: "valid tools as string",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with comma-separated tools",
				"tools":       "Read,Write,Edit",
			},
			wantError: false,
		},
		{
			name: "valid tools as array",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with tool array",
				"tools":       []string{"Read", "Write", "Edit"},
			},
			wantError: false,
		},
		{
			name: "valid tools array with MCP and Tool token forms",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with MCP and Tool token forms",
				"tools":       []string{"Read", "mcp__server", "mcp__server__tool", "Tool(Bash:git status)"},
			},
			wantError: false,
		},
		{
			name: "valid with skills",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with auto-load skills",
				"skills":      "skill-one,skill-two",
			},
			wantError: false,
		},
		{
			name: "valid with hooks",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with hooks",
				"hooks": map[string]any{
					"PreToolUse": []map[string]any{
						{
							"matcher": "Bash",
							"hooks": []map[string]any{
								{
									"type":    "command",
									"command": "echo 'test'",
									"timeout": 30,
								},
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "valid agent hook with if condition",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with conditional hook",
				"hooks": map[string]any{
					"PreToolUse": []map[string]any{
						{
							"matcher": "Bash",
							"hooks": []map[string]any{
								{
									"type":    "command",
									"command": "echo 'git hook'",
									"if":      "Bash(git *)",
								},
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "valid with memory user scope",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with user memory",
				"memory":      "user",
			},
			wantError: false,
		},
		{
			name: "valid with memory project scope",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with project memory",
				"memory":      "project",
			},
			wantError: false,
		},
		{
			name: "valid with memory local scope",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with local memory",
				"memory":      "local",
			},
			wantError: false,
		},
		{
			name: "invalid memory scope",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with bad memory scope",
				"memory":      "global",
			},
			wantError: true,
		},
		{
			name: "valid tools with Task(agent_type)",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with restricted sub-agents",
				"tools":       []string{"Read", "Write", "Task(poet-agent)"},
			},
			wantError: false,
		},
		{
			name: "valid tools with multiple Task refs",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with multiple sub-agent restrictions",
				"tools":       []string{"Read", "Task(bee-agent)", "Task(quality-agent)"},
			},
			wantError: false,
		},
		{
			name: "valid tools Task-only",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with only Task refs",
				"tools":       []string{"Task(worker-1)"},
			},
			wantError: false,
		},
		{
			name: "valid tools string with Task syntax",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with Task in comma string",
				"tools":       "Read,Write,Task(poet-agent)",
			},
			wantError: false,
		},
		{
			name: "valid tools array with newer runtime tools",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with task control tools",
				"tools":       []string{"TaskCreate", "TaskUpdate", "TaskList", "TaskGet", "TaskStop", "EnterPlanMode", "KillShell", "TaskStop"},
			},
			wantError: false,
		},
		{
			name: "valid with Setup hook",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with Setup hook",
				"hooks": map[string]any{
					"Setup": []map[string]any{
						{
							"matcher": "init",
							"hooks": []map[string]any{
								{
									"type":    "command",
									"command": "echo 'setup'",
								},
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "valid isolation worktree",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with worktree isolation",
				"isolation":   "worktree",
			},
			wantError: false,
		},
		{
			name: "invalid isolation sandbox",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with invalid isolation",
				"isolation":   "sandbox",
			},
			wantError: true,
		},
		{
			name: "valid background true",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent running as background task",
				"background":  true,
			},
			wantError: false,
		},
		{
			name: "valid background false",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent not running as background task",
				"background":  false,
			},
			wantError: false,
		},
		{
			name: "valid agent without isolation or background",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Minimal agent without new optional fields",
				"model":       "sonnet",
			},
			wantError: false,
		},
		{
			name: "valid agent with both isolation and background",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with both isolation and background",
				"isolation":   "worktree",
				"background":  true,
			},
			wantError: false,
		},
		{
			name: "valid full model ID claude-opus-4-5",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Agent with full model ID",
				"model":       "claude-opus-4-5",
			},
			wantError: false,
		},
		{
			name: "valid initialPrompt field",
			data: map[string]any{
				"name":          "test-agent",
				"description":   "Agent with initial prompt",
				"initialPrompt": "Analyze the current directory and report findings.",
			},
			wantError: false,
		},
	}

	v := NewValidator()
	if err := v.LoadSchemas(); err != nil {
		t.Fatalf("Failed to load schemas: %v", err)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errs, err := v.ValidateAgent(tt.data)
			if err != nil {
				t.Fatalf("ValidateAgent returned error: %v", err)
			}

			hasErrors := len(errs) > 0
			if hasErrors != tt.wantError {
				t.Errorf("ValidateAgent() hasErrors = %v, want %v", hasErrors, tt.wantError)
				if hasErrors {
					for _, e := range errs {
						t.Logf("  Error: %s", e.Message)
					}
				}
			}
		})
	}
}

// TestValidateCommand tests command validation
func TestValidateCommand(t *testing.T) {
	tests := []struct {
		name      string
		data      map[string]any
		wantError bool
	}{
		{
			name: "valid command full",
			data: map[string]any{
				"name":          "test-cmd",
				"description":   "A test command",
				"allowed-tools": "*",
				"argument-hint": "<arg>",
				"model":         "sonnet",
			},
			wantError: false,
		},
		{
			name:      "valid command empty",
			data:      map[string]any{},
			wantError: false,
		},
		{
			name: "valid command minimal",
			data: map[string]any{
				"name": "minimal",
			},
			wantError: false,
		},
		{
			name: "invalid name - uppercase",
			data: map[string]any{
				"name": "TestCommand",
			},
			wantError: true,
		},
		{
			name: "invalid name - underscore",
			data: map[string]any{
				"name": "test_command",
			},
			wantError: true,
		},
		{
			name: "valid allowed-tools as array",
			data: map[string]any{
				"name":          "test-cmd",
				"allowed-tools": []string{"Read", "Write"},
			},
			wantError: false,
		},
		{
			name: "valid allowed-tools array with MCP and Tool token forms",
			data: map[string]any{
				"name":          "test-cmd",
				"allowed-tools": []string{"Read", "mcp__server", "mcp__server__tool", "Tool(Bash:git status)"},
			},
			wantError: false,
		},
		{
			name: "valid disallowed-tools as array with MCP and Tool token forms (v2.1.178)",
			data: map[string]any{
				"name":             "test-cmd",
				"disallowed-tools": []string{"mcp__server", "Tool(AskUserQuestion:approve)", "Tool(Bash:git status)"},
			},
			wantError: false,
		},
		{
			name: "valid allowed-tools array with newer runtime tools",
			data: map[string]any{
				"name":          "test-cmd",
				"allowed-tools": []string{"Agent", "TaskCreate", "TaskUpdate", "TaskList", "TaskGet", "TaskStop", "EnterPlanMode", "KillShell", "TaskStop"},
			},
			wantError: false,
		},
		{
			name: "valid allowed-tools as string",
			data: map[string]any{
				"name":          "test-cmd",
				"allowed-tools": "Read,Write,Edit",
			},
			wantError: false,
		},
		{
			name: "valid command hook with if condition",
			data: map[string]any{
				"name":        "test-cmd",
				"description": "Command with conditional hook",
				"hooks": map[string]any{
					"PreToolUse": []map[string]any{
						{
							"matcher": "Bash",
							"hooks": []map[string]any{
								{
									"type":    "command",
									"command": "echo 'conditional'",
									"if":      "Bash(git *)",
								},
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "invalid model",
			data: map[string]any{
				"name":  "test-cmd",
				"model": "not-a-model",
			},
			wantError: true,
		},
		{
			name: "valid full model ID",
			data: map[string]any{
				"name":  "test-cmd",
				"model": "claude-opus-4-5",
			},
			wantError: false,
		},
	}

	v := NewValidator()
	if err := v.LoadSchemas(); err != nil {
		t.Fatalf("Failed to load schemas: %v", err)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errs, err := v.ValidateCommand(tt.data)
			if err != nil {
				t.Fatalf("ValidateCommand returned error: %v", err)
			}

			hasErrors := len(errs) > 0
			if hasErrors != tt.wantError {
				t.Errorf("ValidateCommand() hasErrors = %v, want %v", hasErrors, tt.wantError)
				if hasErrors {
					for _, e := range errs {
						t.Logf("  Error: %s", e.Message)
					}
				}
			}
		})
	}
}

// TestValidateSkill tests skill validation
func TestValidateSkill(t *testing.T) {
	tests := []struct {
		name      string
		data      map[string]any
		wantError bool
	}{
		{
			name: "valid skill",
			data: map[string]any{
				"name":          "test-skill",
				"description":   "A test skill",
				"allowed-tools": "*",
				"model":         "sonnet",
			},
			wantError: false,
		},
		{
			name: "valid skill minimal",
			data: map[string]any{
				"name":        "minimal-skill",
				"description": "Minimal valid skill",
			},
			wantError: false,
		},
		{
			name: "missing optional name",
			data: map[string]any{
				"description": "Skill without name",
			},
			wantError: false,
		},
		{
			name: "missing optional description",
			data: map[string]any{
				"name": "test-skill",
			},
			wantError: false,
		},
		{
			name: "claude boolean variants accepted",
			data: map[string]any{
				"name":                     "test-skill",
				"user-invocable":           "yes",
				"disable-model-invocation": "off",
				"background":               1,
			},
			wantError: false,
		},
		{
			name: "empty description",
			data: map[string]any{
				"name":        "test-skill",
				"description": "",
			},
			wantError: true,
		},
		{
			name: "invalid name format",
			data: map[string]any{
				"name":        "Test_Skill",
				"description": "Skill with invalid name",
			},
			wantError: true,
		},
		{
			name: "valid with full model name",
			data: map[string]any{
				"name":        "test-skill",
				"description": "Skill with full model name",
				"model":       "claude-sonnet-4-20250514",
			},
			wantError: false,
		},
		{
			name: "valid allowed-tools array",
			data: map[string]any{
				"name":          "test-skill",
				"description":   "Skill with tool array",
				"allowed-tools": []string{"Read", "Grep", "Glob"},
			},
			wantError: false,
		},
		{
			name: "valid allowed-tools array with MCP and Tool token forms",
			data: map[string]any{
				"name":          "test-skill",
				"description":   "Skill with MCP and Tool forms",
				"allowed-tools": []string{"Read", "mcp__server", "mcp__server__tool", "Tool(Bash:git status)"},
			},
			wantError: false,
		},
		{
			name: "valid disallowed-tools array with MCP and Tool token forms",
			data: map[string]any{
				"name":             "test-skill",
				"description":      "Skill with disallowed MCP/Tool forms",
				"disallowed-tools": []string{"mcp__server", "Tool(Bash:git status)"},
			},
			wantError: false,
		},
		{
			name: "valid allowed-tools array with newer runtime tools",
			data: map[string]any{
				"name":          "test-skill",
				"description":   "Skill with task control tools",
				"allowed-tools": []string{"Agent", "TaskCreate", "TaskUpdate", "TaskList", "TaskGet", "TaskStop", "EnterPlanMode", "KillShell", "TaskStop"},
			},
			wantError: false,
		},
		{
			name: "valid skill hook with if condition",
			data: map[string]any{
				"name":        "test-skill",
				"description": "Skill with conditional hook",
				"hooks": map[string]any{
					"PreToolUse": []map[string]any{
						{
							"matcher": "Bash",
							"hooks": []map[string]any{
								{
									"type":    "command",
									"command": "echo 'conditional'",
									"if":      "Bash(git *)",
								},
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "valid disallowed-tools as array (v2.1.152)",
			data: map[string]any{
				"name":             "test-skill",
				"description":      "Skill with disallowed tools",
				"disallowed-tools": []string{"Bash"},
			},
			wantError: false,
		},
		{
			name: "valid disallowed-tools as string (v2.1.152)",
			data: map[string]any{
				"name":             "test-skill",
				"description":      "Skill with disallowed tools string",
				"disallowed-tools": "Bash,Write",
			},
			wantError: false,
		},
		{
			name: "valid allowed-tools with Workflow (v2.1.154)",
			data: map[string]any{
				"name":          "test-skill",
				"description":   "Skill with Workflow tool",
				"allowed-tools": []string{"Workflow"},
			},
			wantError: false,
		},
		{
			name: "description at max length",
			data: map[string]any{
				"name":        "test-skill",
				"description": strings.Repeat("a", 1536),
			},
			wantError: false,
		},
		{
			name: "description exceeds max length",
			data: map[string]any{
				"name":        "test-skill",
				"description": strings.Repeat("a", 1537),
			},
			wantError: true,
		},
	}

	v := NewValidator()
	if err := v.LoadSchemas(); err != nil {
		t.Fatalf("Failed to load schemas: %v", err)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errs, err := v.ValidateSkill(tt.data)
			if err != nil {
				t.Fatalf("ValidateSkill returned error: %v", err)
			}

			hasErrors := len(errs) > 0
			if hasErrors != tt.wantError {
				t.Errorf("ValidateSkill() hasErrors = %v, want %v", hasErrors, tt.wantError)
				if hasErrors {
					for _, e := range errs {
						t.Logf("  Error: %s", e.Message)
					}
				}
			}
		})
	}
}

// TestValidateSettings tests settings validation
func TestValidateSettings(t *testing.T) {
	tests := []struct {
		name      string
		data      map[string]any
		wantError bool
	}{
		{
			name:      "valid empty settings",
			data:      map[string]any{},
			wantError: false,
		},
		{
			name: "valid settings with hooks",
			data: map[string]any{
				"hooks": map[string]any{
					"PreToolUse": []map[string]any{
						{
							"matcher": "Bash",
							"hooks": []map[string]any{
								{
									"type":    "command",
									"command": "echo 'test'",
									"timeout": 30,
								},
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings hook with if condition",
			data: map[string]any{
				"hooks": map[string]any{
					"PreToolUse": []map[string]any{
						{
							"matcher": "Bash",
							"hooks": []map[string]any{
								{
									"type":    "command",
									"command": "echo 'conditional'",
									"if":      "Bash(git *)",
								},
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with additional fields",
			data: map[string]any{
				"model":       "sonnet",
				"permissions": map[string]any{},
				"mcp":         map[string]any{},
			},
			wantError: false,
		},
		{
			name: "valid settings with autoMemoryDirectory",
			data: map[string]any{
				"autoMemoryDirectory": "/custom/memory/path",
			},
			wantError: false,
		},
		{
			name: "valid settings with sandbox",
			data: map[string]any{
				"sandbox": map[string]any{
					"failIfUnavailable": true,
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with sandbox network",
			data: map[string]any{
				"sandbox": map[string]any{
					"network": map[string]any{
						"allowedDomains":  []string{"*.anthropic.com"},
						"deniedDomains":   []string{"evil.example.com"},
						"strictAllowlist": true,
					},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with sandbox credentials (v2.1.187)",
			data: map[string]any{
				"sandbox": map[string]any{
					"credentials": map[string]any{
						"files": []map[string]any{
							{"path": "/Users/me/.aws/credentials", "mode": "deny"},
						},
						"envVars": []map[string]any{
							{"name": "AWS_SECRET_ACCESS_KEY", "mode": "mask"},
							{"name": "DATABASE_URL", "mode": "deny"},
						},
						"allowPlaintextInject": false,
					},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with credential masking and SigV4 controls (v2.1.221-v2.1.224)",
			data: map[string]any{
				"crossSessionInbound": "hold",
				"dialogExpiry":        "10m",
				"sandbox": map[string]any{
					"credentials": map[string]any{
						"files": []map[string]any{
							{
								"path":             "~/.aws/credentials",
								"mode":             "mask",
								"extract":          `(?m)^aws_access_key_id\s*=\s*(\S+)$`,
								"onExtractNoMatch": "deny",
								"decode":           "jwt",
								"maskClaims":       []string{"sub", "email"},
							},
						},
						"envVars": []map[string]any{
							{
								"name":             "DATABASE_URL",
								"mode":             "mask",
								"extract":          `://([^@]+)@`,
								"onExtractNoMatch": "warn",
							},
						},
						"awsPairs": []map[string]any{
							{
								"accessKeyIdVar":     "AWS_ACCESS_KEY_ID",
								"secretAccessKeyVar": "AWS_SECRET_ACCESS_KEY",
								"sessionTokenVar":    "AWS_SESSION_TOKEN",
							},
						},
						"sigv4": map[string]any{
							"streaming": "deny",
							"presigned": "passthrough",
							"sigv4a":    "deny",
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with respondToBashCommands (v2.1.186)",
			data: map[string]any{
				"respondToBashCommands": false,
			},
			wantError: false,
		},
		{
			name: "valid settings with spellcheck (v2.1.235)",
			data: map[string]any{
				"spellcheck": map[string]any{
					"enabled":  true,
					"checker":  "hunspell",
					"language": "en_GB",
					"color":    "magenta",
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with v2.1.238-v2.1.251 sweep keys",
			data: map[string]any{
				"keybindingFlavor":                "readline",
				"claudeMdExcludes":                []string{"vendor/CLAUDE.md"},
				"promptCacheTtl":                  "1h",
				"subagentPromptCacheTtl":          "5m",
				"desktopSessionCleanupPeriodDays": 30,
				"feedbackDrafts":                  "quiet",
				"spinnerTipsOverride": map[string]any{
					"tipsFile": "/etc/claude/tips.json",
					"label":    "acme",
					"tips": []any{
						"plain string tip",
						map[string]any{"id": "tip-1", "text": "object tip", "cooldownSessions": 3, "priority": 10},
					},
				},
				"modelPicker": map[string]any{
					"options": []map[string]any{
						{"model": "claude-opus-5", "label": "Opus"},
					},
					"replaceBuiltInOptions": true,
				},
				"modelPricing": map[string]any{
					"multiplier": 0.8,
					"overrides": map[string]any{
						"claude-opus-5": map[string]any{"input": 1.0, "output": 5.0, "cacheRead": 0.1, "cacheWrite": 1.25},
					},
				},
			},
			wantError: false,
		},
		{
			name:      "invalid keybindingFlavor member",
			data:      map[string]any{"keybindingFlavor": "emacs"},
			wantError: true,
		},
		{
			name:      "invalid promptCacheTtl member",
			data:      map[string]any{"promptCacheTtl": "2h"},
			wantError: true,
		},
		{
			name:      "invalid feedbackDrafts member",
			data:      map[string]any{"feedbackDrafts": "loud"},
			wantError: true,
		},
		{
			name: "valid settings with marketplace aliases (v2.1.232)",
			data: map[string]any{
				"additionalMarketplaces": map[string]any{
					"acme": map[string]any{
						"source": map[string]any{
							"source": "github",
							"repo":   "acme-corp/approved-plugins",
						},
					},
				},
				"allowedMarketplaces": []map[string]any{
					{"source": "github", "repo": "anthropics/claude-code"},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with workflowSizeGuideline (v2.1.202)",
			data: map[string]any{
				"workflowSizeGuideline": "medium",
			},
			wantError: false,
		},
		{
			name: "valid settings with autoMode classifyAllShell (v2.1.193)",
			data: map[string]any{
				"autoMode": map[string]any{
					"classifyAllShell": true,
				},
			},
			wantError: false,
		},
		{
			name: "invalid workflowSizeGuideline value rejected",
			data: map[string]any{
				"workflowSizeGuideline": "huge",
			},
			wantError: true,
		},
		{
			name: "valid settings with sandbox apple events and unsandboxed commands (v2.1.181)",
			data: map[string]any{
				"sandbox": map[string]any{
					"allowAppleEvents":         true,
					"allowUnsandboxedCommands": true,
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with disableDeepLinkRegistration",
			data: map[string]any{
				"disableDeepLinkRegistration": true,
			},
			wantError: false,
		},
		{
			name: "valid settings with cleanupPeriodDays",
			data: map[string]any{
				"cleanupPeriodDays": 30,
			},
			wantError: false,
		},
		{
			name: "invalid settings cleanupPeriodDays zero",
			data: map[string]any{
				"cleanupPeriodDays": 0,
			},
			wantError: true,
		},
		{
			name: "invalid settings cleanupPeriodDays negative",
			data: map[string]any{
				"cleanupPeriodDays": -5,
			},
			wantError: true,
		},
		{
			name: "valid settings with disableSkillShellExecution",
			data: map[string]any{
				"disableSkillShellExecution": true,
			},
			wantError: false,
		},
		{
			name: "valid settings with forceRemoteSettingsRefresh",
			data: map[string]any{
				"forceRemoteSettingsRefresh": true,
			},
			wantError: false,
		},
		{
			name: "valid settings with strictKnownMarketplaces github entry",
			data: map[string]any{
				"strictKnownMarketplaces": []map[string]any{
					{"source": "github", "repo": "acme-corp/approved-plugins"},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with strictKnownMarketplaces archive entry (v2.1.224)",
			data: map[string]any{
				"strictKnownMarketplaces": []map[string]any{
					{"source": "archive", "url": "https://example.com/plugins.zip"},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with strictKnownMarketplaces command entry (v2.1.229)",
			data: map[string]any{
				"strictKnownMarketplaces": []map[string]any{
					{"source": "command", "command": "ide-print-plugin-dir", "mode": "link"},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with strictKnownMarketplaces pathPattern entry",
			data: map[string]any{
				"strictKnownMarketplaces": []map[string]any{
					{"source": "pathPattern", "pathPattern": "^/opt/plugins/.*$"},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with strictKnownMarketplaces skills-dir entry",
			data: map[string]any{
				"strictKnownMarketplaces": []map[string]any{
					{"source": "skills-dir"},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with strictKnownMarketplaces npm entry",
			data: map[string]any{
				"strictKnownMarketplaces": []map[string]any{
					{"source": "npm", "package": "@acme-corp/compliance-plugins"},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with strictKnownMarketplaces hostPattern entry",
			data: map[string]any{
				"strictKnownMarketplaces": []map[string]any{
					{"source": "hostPattern", "hostPattern": `^github\.mycompany\.com$`},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with strictKnownMarketplaces multiple heterogeneous sources",
			data: map[string]any{
				"strictKnownMarketplaces": []map[string]any{
					{"source": "github", "repo": "acme-corp/approved-plugins"},
					{"source": "npm", "package": "@acme-corp/compliance-plugins"},
					{"source": "hostPattern", "hostPattern": `^git\.internal$`},
				},
			},
			wantError: false,
		},
		{
			name: "invalid settings with strictKnownMarketplaces bad source enum",
			data: map[string]any{
				"strictKnownMarketplaces": []map[string]any{
					{"source": "ftp", "url": "ftp://example.com/plugins"},
				},
			},
			wantError: true,
		},
		{
			name: "valid settings with blockedMarketplaces github entry",
			data: map[string]any{
				"blockedMarketplaces": []map[string]any{
					{"source": "github", "repo": "malicious/plugins"},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings with allowManagedDomainsOnly",
			data: map[string]any{
				"allowManagedDomainsOnly": true,
			},
			wantError: false,
		},
		{
			name: "valid settings with allowManagedReadPathsOnly",
			data: map[string]any{
				"allowManagedReadPathsOnly": true,
			},
			wantError: false,
		},
		{
			name: "valid settings with channelsEnabled",
			data: map[string]any{
				"channelsEnabled": true,
			},
			wantError: false,
		},
		{
			name: "valid settings with skillOverrides",
			data: map[string]any{
				"skillOverrides": map[string]any{
					"legacy-context": "name-only",
					"deploy":         "off",
				},
			},
			wantError: false,
		},
		{
			name: "invalid skillOverrides with bad enum value",
			data: map[string]any{
				"skillOverrides": map[string]any{
					"deploy": "hidden", // not in enum
				},
			},
			wantError: true,
		},
		{
			name: "valid settings v2.1.133 fields",
			data: map[string]any{
				"worktree":               map[string]any{"baseRef": "fresh"},
				"sandbox":                map[string]any{"bwrapPath": "/usr/bin/bwrap", "socatPath": "/usr/bin/socat"},
				"parentSettingsBehavior": "merge",
			},
			wantError: false,
		},
		{
			name: "valid settings v2.1.136 autoMode field",
			data: map[string]any{
				"autoMode": map[string]any{
					"hard_deny": []string{"Bash(rm -rf *)", "Bash(curl * | sh)"},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings v2.1.139 hook args exec form",
			data: map[string]any{
				"hooks": map[string]any{
					"PreToolUse": []map[string]any{
						{
							"matcher": "Bash",
							"hooks": []map[string]any{
								{
									"type": "command",
									"args": []string{"echo", "hello"},
								},
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings v2.1.139 hook continueOnBlock",
			data: map[string]any{
				"hooks": map[string]any{
					"PostToolUse": []map[string]any{
						{
							"matcher": "Bash",
							"hooks": []map[string]any{
								{
									"type":            "command",
									"command":         "echo done",
									"continueOnBlock": true,
								},
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "valid settings v2.1.295 hook onFailure block",
			data: map[string]any{
				"hooks": map[string]any{
					"PostToolUse": []map[string]any{
						{
							"matcher": "Bash",
							"hooks": []map[string]any{
								{
									"type":      "command",
									"command":   "echo done",
									"onFailure": "block",
								},
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "reject invalid hook onFailure",
			data: map[string]any{
				"hooks": map[string]any{
					"PostToolUse": []map[string]any{
						{
							"matcher": "Bash",
							"hooks": []map[string]any{
								{
									"type":      "command",
									"command":   "echo done",
									"onFailure": "explode",
								},
							},
						},
					},
				},
			},
			wantError: true,
		},
		{
			name: "valid settings v2.1.143 worktree bgIsolation",
			data: map[string]any{
				"worktree": map[string]any{"bgIsolation": "none"},
			},
			wantError: false,
		},
		{
			name: "invalid worktree bgIsolation enum",
			data: map[string]any{
				"worktree": map[string]any{"bgIsolation": "auto"},
			},
			wantError: true,
		},
		{
			name: "invalid worktree baseRef enum",
			data: map[string]any{
				"worktree": map[string]any{"baseRef": "stale"},
			},
			wantError: true,
		},
		{
			name: "valid hook - missing command (command/args checked by Go layer, not CUE)",
			data: map[string]any{
				"hooks": map[string]any{
					"PreToolUse": []map[string]any{
						{
							"matcher": "Bash",
							"hooks": []map[string]any{
								{
									"type": "command",
									// neither command nor args — caught by validateCommandInnerHook, not CUE schema
								},
							},
						},
					},
				},
			},
			wantError: false,
		},
		{
			name: "invalid hook - wrong type value",
			data: map[string]any{
				"hooks": map[string]any{
					"PreToolUse": []map[string]any{
						{
							"matcher": "Bash",
							"hooks": []map[string]any{
								{
									"type":    "invalid",
									"command": "echo 'test'",
								},
							},
						},
					},
				},
			},
			wantError: true,
		},
	}

	v := NewValidator()
	if err := v.LoadSchemas(); err != nil {
		t.Fatalf("Failed to load schemas: %v", err)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errs, err := v.ValidateSettings(tt.data)
			if err != nil {
				t.Fatalf("ValidateSettings returned error: %v", err)
			}

			hasErrors := len(errs) > 0
			if hasErrors != tt.wantError {
				t.Errorf("ValidateSettings() hasErrors = %v, want %v", hasErrors, tt.wantError)
				if hasErrors {
					for _, e := range errs {
						t.Logf("  Error: %s", e.Message)
					}
				}
			}
		})
	}
}

// TestValidateClaudeMD tests CLAUDE.md validation
func TestValidateClaudeMD(t *testing.T) {
	tests := []struct {
		name      string
		data      map[string]any
		wantError bool
	}{
		{
			name:      "valid empty",
			data:      map[string]any{},
			wantError: false,
		},
		{
			name: "valid with metadata",
			data: map[string]any{
				"title":       "My Project",
				"description": "Project documentation",
			},
			wantError: false,
		},
		{
			name: "valid with model",
			data: map[string]any{
				"model": "sonnet",
			},
			wantError: false,
		},
		{
			name: "valid with allowed-tools string",
			data: map[string]any{
				"allowed-tools": "Read,Write,Edit",
			},
			wantError: false,
		},
		{
			name: "valid with allowed-tools array",
			data: map[string]any{
				"allowed-tools": []string{"Read", "Write", "Edit"},
			},
			wantError: false,
		},
		{
			name: "valid with sections",
			data: map[string]any{
				"sections": []map[string]any{
					{
						"heading": "Build & Commands",
						"content": "Instructions here",
					},
				},
			},
			wantError: false,
		},
		{
			name: "valid with rules",
			data: map[string]any{
				"rules": []map[string]any{
					{
						"name":        "test-rule",
						"description": "A test rule",
					},
				},
			},
			wantError: false,
		},
		{
			name: "valid with additional fields",
			data: map[string]any{
				"title":       "Project",
				"description": "Desc",
				"customField": "custom value",
			},
			wantError: false,
		},
	}

	v := NewValidator()
	if err := v.LoadSchemas(); err != nil {
		t.Fatalf("Failed to load schemas: %v", err)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errs, err := v.ValidateClaudeMD(tt.data)
			if err != nil {
				t.Fatalf("ValidateClaudeMD returned error: %v", err)
			}

			hasErrors := len(errs) > 0
			if hasErrors != tt.wantError {
				t.Errorf("ValidateClaudeMD() hasErrors = %v, want %v", hasErrors, tt.wantError)
				if hasErrors {
					for _, e := range errs {
						t.Logf("  Error: %s", e.Message)
					}
				}
			}
		})
	}
}

// TestValidateAgent_NoSchema tests validation when schema is not loaded
func TestValidateAgent_NoSchema(t *testing.T) {
	v := NewValidator()
	// Don't load schemas

	data := map[string]any{
		"name":        "test-agent",
		"description": "Test",
	}

	errs, err := v.ValidateAgent(data)
	if err != nil {
		t.Fatalf("ValidateAgent should not error when schema missing: %v", err)
	}
	if len(errs) > 0 {
		t.Error("ValidateAgent should return no errors when schema not loaded")
	}
}

// TestValidateCommand_NoSchema tests validation when schema is not loaded
func TestValidateCommand_NoSchema(t *testing.T) {
	v := NewValidator()
	// Don't load schemas

	data := map[string]any{
		"name": "test-cmd",
	}

	errs, err := v.ValidateCommand(data)
	if err != nil {
		t.Fatalf("ValidateCommand should not error when schema missing: %v", err)
	}
	if len(errs) > 0 {
		t.Error("ValidateCommand should return no errors when schema not loaded")
	}
}

// TestValidateSkill_NoSchema tests validation when schema is not loaded
func TestValidateSkill_NoSchema(t *testing.T) {
	v := NewValidator()
	// Don't load schemas

	data := map[string]any{
		"name":        "test-skill",
		"description": "Test",
	}

	errs, err := v.ValidateSkill(data)
	if err != nil {
		t.Fatalf("ValidateSkill should not error when schema missing: %v", err)
	}
	if len(errs) > 0 {
		t.Error("ValidateSkill should return no errors when schema not loaded")
	}
}

// TestValidateSettings_NoSchema tests validation when schema is not loaded
func TestValidateSettings_NoSchema(t *testing.T) {
	v := NewValidator()
	// Don't load schemas

	data := map[string]any{}

	errs, err := v.ValidateSettings(data)
	if err != nil {
		t.Fatalf("ValidateSettings should not error when schema missing: %v", err)
	}
	if len(errs) > 0 {
		t.Error("ValidateSettings should return no errors when schema not loaded")
	}
}

// TestValidateClaudeMD_NoSchema tests validation when schema is not loaded
func TestValidateClaudeMD_NoSchema(t *testing.T) {
	v := NewValidator()
	// Don't load schemas

	data := map[string]any{}

	errs, err := v.ValidateClaudeMD(data)
	if err != nil {
		t.Fatalf("ValidateClaudeMD should not error when schema missing: %v", err)
	}
	if len(errs) > 0 {
		t.Error("ValidateClaudeMD should return no errors when schema not loaded")
	}
}

// TestValidationError tests the ValidationError structure
func TestValidationError(t *testing.T) {
	err := ValidationError{
		File:     "/path/to/file.md",
		Message:  "Test error message",
		Severity: "error",
		Source:   SourceAnthropicDocs,
		Line:     10,
		Column:   5,
	}

	if err.File != "/path/to/file.md" {
		t.Errorf("Expected File = %q, got %q", "/path/to/file.md", err.File)
	}
	if err.Message != "Test error message" {
		t.Errorf("Expected Message = %q, got %q", "Test error message", err.Message)
	}
	if err.Severity != "error" {
		t.Errorf("Expected Severity = %q, got %q", "error", err.Severity)
	}
	if err.Source != SourceAnthropicDocs {
		t.Errorf("Expected Source = %q, got %q", SourceAnthropicDocs, err.Source)
	}
	if err.Line != 10 {
		t.Errorf("Expected Line = %d, got %d", 10, err.Line)
	}
	if err.Column != 5 {
		t.Errorf("Expected Column = %d, got %d", 5, err.Column)
	}
}

// TestParseFrontmatter tests frontmatter parsing
func TestParseFrontmatter(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		wantData  map[string]any
		wantBody  string
		wantError bool
	}{
		{
			name: "valid frontmatter",
			content: `---
name: test-agent
description: Test agent
---
# Agent Body

Content here`,
			wantData: map[string]any{
				"name":        "test-agent",
				"description": "Test agent",
			},
			wantBody:  "\n# Agent Body\n\nContent here",
			wantError: false,
		},
		{
			name: "no frontmatter",
			content: `# Just Content

No frontmatter here`,
			wantData:  map[string]any{},
			wantBody:  "# Just Content\n\nNo frontmatter here",
			wantError: false,
		},
		{
			name:      "empty content",
			content:   "",
			wantData:  map[string]any{},
			wantBody:  "",
			wantError: false,
		},
		{
			name: "invalid YAML",
			content: `---
name: test
  invalid: yaml: syntax
---
Body`,
			wantData:  nil,
			wantBody:  "",
			wantError: true,
		},
		{
			name: "frontmatter with complex data",
			content: `---
name: test-agent
tools:
  - Read
  - Write
hooks:
  PreToolUse:
    - matcher: Bash
      hooks:
        - type: command
          command: echo test
---
Body content`,
			wantData: map[string]any{
				"name":  "test-agent",
				"tools": []any{"Read", "Write"},
				"hooks": map[string]any{
					"PreToolUse": []any{
						map[string]any{
							"matcher": "Bash",
							"hooks": []any{
								map[string]any{
									"type":    "command",
									"command": "echo test",
								},
							},
						},
					},
				},
			},
			wantBody:  "\nBody content",
			wantError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fm, err := ParseFrontmatter(tt.content)

			if tt.wantError {
				if err == nil {
					t.Error("Expected error, got nil")
				}
				return
			}

			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}

			if fm == nil {
				t.Fatal("ParseFrontmatter returned nil")
			}

			if fm.Body != tt.wantBody {
				t.Errorf("Body = %q, want %q", fm.Body, tt.wantBody)
			}

			// Check data keys match
			if len(fm.Data) != len(tt.wantData) {
				t.Errorf("Data has %d keys, want %d", len(fm.Data), len(tt.wantData))
			}

			for key := range tt.wantData {
				if _, ok := fm.Data[key]; !ok {
					t.Errorf("Missing expected key %q in data", key)
				}
			}
		})
	}
}

// TestValidateFile tests file validation
func TestValidateFile(t *testing.T) {
	t.Parallel()
	v := NewValidator()
	if err := v.LoadSchemas(); err != nil {
		t.Fatalf("Failed to load schemas: %v", err)
	}

	tests := []struct {
		name      string
		path      string
		content   string
		fileType  string
		wantError bool
	}{
		{
			name: "valid agent file",
			path: "/test/agent.md",
			content: `---
name: test-agent
description: Test agent
---
# Agent content`,
			fileType:  "agent",
			wantError: false,
		},
		{
			name: "valid command file",
			path: "/test/command.md",
			content: `---
name: test-cmd
---
# Command content`,
			fileType:  "command",
			wantError: false,
		},
		{
			name: "valid skill file",
			path: "/test/skill.md",
			content: `---
name: test-skill
description: Test skill
---
# Skill content`,
			fileType:  "skill",
			wantError: false,
		},
		{
			name: "invalid agent - missing required field",
			path: "/test/agent.md",
			content: `---
name: test-agent
---
# Missing description`,
			fileType:  "agent",
			wantError: true,
		},
		{
			name: "invalid frontmatter YAML",
			path: "/test/agent.md",
			content: `---
invalid: yaml: syntax
---
Content`,
			fileType:  "agent",
			wantError: true,
		},
		{
			name:      "unknown file type",
			path:      "/test/unknown.md",
			content:   "# Content",
			fileType:  "unknown",
			wantError: true,
		},
		{
			name: "valid settings file",
			path: "/test/settings.json",
			content: `---
hooks:
  PreToolUse:
    - matcher: Bash
      hooks:
        - type: command
          command: echo test
---`,
			fileType:  "settings",
			wantError: false,
		},
		{
			name: "valid claude_md file",
			path: "/test/CLAUDE.md",
			content: `---
title: My Project
model: sonnet
---
# Project docs`,
			fileType:  "claude_md",
			wantError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			errs, err := v.ValidateFile(tt.path, tt.content, tt.fileType)

			if tt.fileType == "unknown" {
				if err == nil {
					t.Error("Expected error for unknown file type")
				}
				return
			}

			if err != nil && !strings.Contains(tt.name, "invalid frontmatter") {
				t.Fatalf("ValidateFile returned error: %v", err)
			}

			hasErrors := len(errs) > 0 || err != nil
			if hasErrors != tt.wantError {
				t.Errorf("ValidateFile() hasErrors = %v, want %v", hasErrors, tt.wantError)
				if len(errs) > 0 {
					for _, e := range errs {
						t.Logf("  Error: %s", e.Message)
					}
				}
			}
		})
	}
}

// TestExtractErrorsFromCUE tests error extraction from CUE validation
func TestExtractErrorsFromCUE(t *testing.T) {
	v := NewValidator()
	if err := v.LoadSchemas(); err != nil {
		t.Fatalf("Failed to load schemas: %v", err)
	}

	// Trigger a validation error
	invalidData := map[string]any{
		"name":        "InvalidName", // uppercase not allowed
		"description": "Test",
	}

	errs, err := v.ValidateAgent(invalidData)
	if err != nil {
		t.Fatalf("ValidateAgent returned error: %v", err)
	}

	if len(errs) == 0 {
		t.Error("Expected validation errors, got none")
	}

	for _, e := range errs {
		if e.Message == "" {
			t.Error("ValidationError has empty message")
		}
		if e.Severity != "error" {
			t.Errorf("Expected severity = %q, got %q", "error", e.Severity)
		}
		if e.Source != SourceAnthropicDocs {
			t.Errorf("Expected source = %q, got %q", SourceAnthropicDocs, e.Source)
		}
	}
}

// TestSourceConstants tests the source constants
func TestSourceConstants(t *testing.T) {
	if SourceAnthropicDocs != "anthropic-docs" {
		t.Errorf("SourceAnthropicDocs = %q, want %q", SourceAnthropicDocs, "anthropic-docs")
	}
	if SourceCClintObserve != "cclint-observation" {
		t.Errorf("SourceCClintObserve = %q, want %q", SourceCClintObserve, "cclint-observation")
	}
}

// TestValidateAgainstSchema_InvalidData tests encoding errors
func TestValidateAgainstSchema_InvalidData(t *testing.T) {
	v := NewValidator()
	if err := v.LoadSchemas(); err != nil {
		t.Fatalf("Failed to load schemas: %v", err)
	}

	// Create data with complex types that might cause encoding issues
	// CUE should handle this gracefully
	data := map[string]any{
		"name":        "test-agent",
		"description": "Test with complex nested structures",
		"nested": map[string]any{
			"deep": map[string]any{
				"value": []int{1, 2, 3},
			},
		},
	}

	errs, err := v.ValidateAgent(data)
	if err != nil {
		t.Fatalf("ValidateAgent should handle complex data: %v", err)
	}
	// Nested data should be allowed (schema allows additional fields)
	if len(errs) > 0 {
		t.Logf("Got validation errors: %v", errs)
	}
}

// TestValidateAgainstSchema_MissingDefinition prevents silently skipped validation.
func TestValidateAgainstSchema_MissingDefinition(t *testing.T) {
	v := NewValidator()
	if err := v.LoadSchemas(); err != nil {
		t.Fatalf("Failed to load schemas: %v", err)
	}
	for _, schemaType := range []string{"nonexistent", "claude_md"} {
		t.Run(schemaType, func(t *testing.T) {
			// The agent schema has no context definition; unknown schema types
			// must also be operational errors rather than successful validation.
			errs, err := v.validateAgainstSchema(v.schemas["agent"], map[string]any{}, schemaType)
			if err == nil {
				t.Fatal("Expected visible error for unavailable schema definition")
			}
			if !strings.Contains(err.Error(), schemaType) {
				t.Errorf("Error must identify schema type %q: %v", schemaType, err)
			}
			if len(errs) > 0 {
				t.Errorf("Operational schema failure must not become input diagnostics: %v", errs)
			}
		})
	}
}

// TestValidateAgainstSchema_ConcreteValidation tests concrete value validation
func TestValidateAgainstSchema_ConcreteValidation(t *testing.T) {
	v := NewValidator()
	if err := v.LoadSchemas(); err != nil {
		t.Fatalf("Failed to load schemas: %v", err)
	}

	// Test with incomplete data that fails concrete validation
	// This should trigger the cue.Concrete(true) validation path
	data := map[string]any{
		"name": "test-agent",
		// Missing required description
	}

	errs, err := v.ValidateAgent(data)
	if err != nil {
		t.Fatalf("ValidateAgent returned error: %v", err)
	}

	// Should have validation errors for missing required field
	if len(errs) == 0 {
		t.Error("Expected validation errors for missing required field")
	}
}

// TestValidateAgent_EdgeCases tests edge cases for agent validation
func TestValidateAgent_EdgeCases(t *testing.T) {
	v := NewValidator()
	if err := v.LoadSchemas(); err != nil {
		t.Fatalf("Failed to load schemas: %v", err)
	}

	tests := []struct {
		name      string
		data      map[string]any
		wantError bool
	}{
		{
			name: "name at max length",
			data: map[string]any{
				"name":        strings.Repeat("a", 64),
				"description": "Test",
			},
			wantError: false,
		},
		{
			name: "name exceeds max length",
			data: map[string]any{
				"name":        strings.Repeat("a", 65),
				"description": "Test",
			},
			wantError: true,
		},
		{
			name: "description at max length",
			data: map[string]any{
				"name":        "test-agent",
				"description": strings.Repeat("a", 1024),
			},
			wantError: false,
		},
		{
			name: "description exceeds max length",
			data: map[string]any{
				"name":        "test-agent",
				"description": strings.Repeat("a", 1025),
			},
			wantError: true,
		},
		{
			name: "all valid models",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Test",
				"model":       "sonnet",
			},
			wantError: false,
		},
		{
			name: "all valid colors",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Test",
				"color":       "red",
			},
			wantError: false,
		},
		{
			name: "valid permission modes",
			data: map[string]any{
				"name":           "test-agent",
				"description":    "Test",
				"permissionMode": "acceptEdits",
			},
			wantError: false,
		},
		{
			name: "extra custom fields",
			data: map[string]any{
				"name":        "test-agent",
				"description": "Test",
				"customField": "custom value",
			},
			wantError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errs, err := v.ValidateAgent(tt.data)
			if err != nil {
				t.Fatalf("ValidateAgent returned error: %v", err)
			}

			hasErrors := len(errs) > 0
			if hasErrors != tt.wantError {
				t.Errorf("ValidateAgent() hasErrors = %v, want %v", hasErrors, tt.wantError)
				if hasErrors {
					for _, e := range errs {
						t.Logf("  Error: %s", e.Message)
					}
				}
			}
		})
	}
}

// TestExtractErrorsFromCUE_PerFieldErrors verifies that multiple field-level
// CUE failures surface as distinct ValidationError entries, not one umbrella.
func TestExtractErrorsFromCUE_PerFieldErrors(t *testing.T) {
	t.Parallel()
	v := NewValidator()
	if err := v.LoadSchemas(); err != nil {
		t.Fatalf("Failed to load schemas: %v", err)
	}

	// Two independent field violations via concrete validation:
	//   name is missing → incomplete value for required string+pattern field.
	//   description is missing → incomplete value for required non-empty string field.
	//   Omitting both required fields causes Validate(Concrete(true)) to emit
	//   one cuerrors.Errors entry per missing field (confirmed by probe).
	invalidData := map[string]any{
		"model": "sonnet",
	}

	errs, err := v.ValidateAgent(invalidData)
	if err != nil {
		t.Fatalf("ValidateAgent returned error: %v", err)
	}

	if len(errs) < 2 {
		t.Fatalf("expected at least 2 distinct ValidationError entries, got %d: %+v", len(errs), errs)
	}

	// No umbrella string; messages must be distinct and non-empty.
	seen := make(map[string]bool)
	for _, e := range errs {
		if e.Message == "" {
			t.Error("ValidationError has empty message")
		}
		if strings.Contains(e.Message, "Schema validation failed") {
			t.Errorf("umbrella message leaked: %q", e.Message)
		}
		seen[e.Message] = true
	}
	if len(seen) < 2 {
		t.Fatalf("expected 2 distinct messages, got %d distinct: %+v", len(seen), errs)
	}
}
