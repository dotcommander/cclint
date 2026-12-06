// Shared by the Go lint rules and the embedded CUE schema roots.
// Every listed event is valid in settings. Additional capabilities default to false.
#HookEvents: {
	[string]: #HookFlags
	ConfigChange: {}
	CwdChanged: {}
	DirectoryAdded: {}
	Elicitation: {}
	ElicitationResult: {}
	FileChanged: {}
	InstructionsLoaded: {}
	Interrupt: {}
	MessageDisplay: {}
	Notification: {}
	PermissionDenied: {}
	PermissionRequest: {prompt: true, matcherRequired: true}
	PostCompact: {component: true}
	PostModelSwitch: {}
	PostToolBatch: {}
	PostToolUse: {component: true, matcherRequired: true}
	PostToolUseFailure: {matcherRequired: true}
	PreCompact: {component: true}
	PreModelSwitch: {}
	PreSkillShellCommand: {}
	PreToolUse: {component: true, prompt: true, matcherRequired: true}
	SessionEnd: {component: true}
	SessionStart: {component: true}
	Setup: {}
	Stop: {component: true, prompt: true}
	StopFailure: {}
	SubagentStart: {}
	SubagentStop: {component: true, prompt: true}
	TaskCompleted: {}
	TaskCreated: {}
	TeammateIdle: {}
	UserPromptExpansion: {}
	UserPromptSubmit: {component: true, prompt: true}
	WorktreeCreate: {}
	WorktreeRemove: {}
}

#HookFlags: {
	component:       *false | bool
	prompt:          *false | bool
	matcherRequired: *false | bool
}

// Named tools only. Callers handle wildcard, scoped and MCP syntax.
#ToolCatalog: {
	[string]: #ToolFlags
	Agent: {}
	Artifact: {}
	ArtifactCheck: {}
	ArtifactComments: {}
	ArtifactData: {}
	AskUserQuestion: {}
	Bash: {}
	CronCreate: {}
	CronDelete: {}
	CronList: {}
	DBClient: {schemaOnly: true}
	Edit: {}
	EndConversation: {}
	EnterPlanMode: {}
	EnterWorktree: {}
	ExitPlanMode: {}
	ExitWorktree: {}
	Glob: {}
	Grep: {}
	JavaScript: {}
	KillBash: {schemaOnly: true}
	KillShell: {}
	LS: {}
	LSP: {}
	Monitor: {}
	MultiEdit: {}
	NotebookEdit: {}
	PushNotification: {}
	REPL: {}
	Read: {}
	RemoteTrigger: {}
	ScheduleWakeup: {}
	SendFeedback: {}
	SendMessage: {}
	SendUserMessage: {}
	Skill: {}
	Task: {}
	TaskCreate: {}
	TaskGet: {}
	TaskList: {}
	TaskStop: {}
	TaskUpdate: {}
	TodoWrite: {}
	ToolSearch: {}
	WebFetch: {}
	WebSearch: {}
	Workflow: {}
	Write: {}
}

#ToolFlags: {schemaOnly: *false | bool}

#KnownTool: or([for name, _ in #ToolCatalog {name}])
