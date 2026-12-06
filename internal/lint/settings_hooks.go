package lint

import (
	"fmt"

	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/surface"
)

// validateHooks validates hooks for settings (full event set)
func validateHooks(hooks any, filePath string) []cue.ValidationError {
	return validateHooksWithEvents(hooks, filePath, surface.Settings)
}

// ValidateComponentHooks validates hooks for agents, commands and skills (scoped event set)
func ValidateComponentHooks(hooks any, filePath string) []cue.ValidationError {
	return validateHooksWithEvents(hooks, filePath, surface.Component)
}

// validateHooksWithEvents validates the hooks section with specified allowed events
func validateHooksWithEvents(hooks any, filePath string, group surface.EventGroup) []cue.ValidationError {
	var errors []cue.ValidationError

	hooksMap, ok := hooks.(map[string]any)
	if !ok {
		errors = append(errors, cue.ValidationError{
			File:     filePath,
			Message:  "hooks must be an object mapping event names to hook configurations",
			Severity: cue.SeverityError,
			Source:   cue.SourceAnthropicDocs,
		})
		return errors
	}

	catalog, err := surface.Builtin()
	if err != nil {
		return []cue.ValidationError{{File: filePath, Message: err.Error(), Severity: cue.SeverityError, Source: cue.SourceCClintObserve}}
	}

	// Validate each event name and its hooks
	for eventName, eventConfig := range hooksMap {
		errors = append(errors, validateHookEvent(eventName, eventConfig, filePath, catalog, group)...)
	}

	return errors
}

func validateHookEvent(eventName string, eventConfig any, filePath string, catalog *surface.Catalog, group surface.EventGroup) []cue.ValidationError {
	if !catalog.HasEvent(group, eventName) {
		return []cue.ValidationError{{
			File:     filePath,
			Message:  fmt.Sprintf("Unknown hook event '%s'. Valid events: %s", eventName, catalog.EventLabel(group)),
			Severity: cue.SeverityError,
			Source:   cue.SourceAnthropicDocs,
		}}
	}

	hookArray, ok := eventConfig.([]any)
	if !ok {
		return []cue.ValidationError{{
			File:     filePath,
			Message:  fmt.Sprintf("Event '%s': hook configuration must be an array", eventName),
			Severity: cue.SeverityError,
			Source:   cue.SourceAnthropicDocs,
		}}
	}

	var errors []cue.ValidationError
	for i, hookMatcher := range hookArray {
		errors = append(errors, validateHookMatcher(hookMatcher, eventName, i, filePath, catalog, group)...)
	}

	return errors
}

// validateHookMatcher validates a single hook matcher entry within an event.
func validateHookMatcher(hookMatcher any, eventName string, idx int, filePath string, catalog *surface.Catalog, group surface.EventGroup) []cue.ValidationError {
	var errors []cue.ValidationError

	hookMatcherMap, ok := hookMatcher.(map[string]any)
	if !ok {
		return []cue.ValidationError{{
			File:     filePath,
			Message:  fmt.Sprintf("Event '%s' hook %d: must be an object with 'matcher' and 'hooks' fields", eventName, idx),
			Severity: cue.SeverityError,
			Source:   cue.SourceAnthropicDocs,
		}}
	}

	// Check for required 'matcher' field and validate toolName if present
	errors = append(errors, validateHookMatcherField(hookMatcherMap, eventName, idx, filePath, catalog)...)

	// Check for required 'hooks' field
	innerHooks, exists := hookMatcherMap["hooks"]
	if !exists {
		return append(errors, cue.ValidationError{
			File:     filePath,
			Message:  fmt.Sprintf("Event '%s' hook %d: missing required field 'hooks'", eventName, idx),
			Severity: cue.SeverityError,
			Source:   cue.SourceAnthropicDocs,
		})
	}

	innerHooksArray, ok := innerHooks.([]any)
	if !ok {
		return append(errors, cue.ValidationError{
			File:     filePath,
			Message:  fmt.Sprintf("Event '%s' hook %d: 'hooks' field must be an array", eventName, idx),
			Severity: cue.SeverityError,
			Source:   cue.SourceAnthropicDocs,
		})
	}

	for j, innerHook := range innerHooksArray {
		errors = append(errors, validateInnerHook(innerHook, eventName, idx, j, filePath, catalog, group)...)
	}

	return errors
}

// validateHookMatcherField validates the matcher field of a hook matcher entry.
// 'matcher' is required only for tool-scoped events; lifecycle events omit it.
func validateHookMatcherField(hookMatcherMap map[string]any, eventName string, idx int, filePath string, catalog *surface.Catalog) []cue.ValidationError {
	matcherVal, matcherExists := hookMatcherMap["matcher"]
	if !matcherExists {
		if catalog.HasEvent(surface.MatcherRequired, eventName) {
			return []cue.ValidationError{{
				File:     filePath,
				Message:  fmt.Sprintf("Event '%s' hook %d: missing required field 'matcher'", eventName, idx),
				Severity: cue.SeverityError,
				Source:   cue.SourceAnthropicDocs,
			}}
		}
		return nil
	}

	matcherMap, isMap := matcherVal.(map[string]any)
	if !isMap {
		return nil
	}

	toolNameVal, exists := matcherMap["toolName"]
	if !exists {
		return nil
	}

	toolNameStr, isStr := toolNameVal.(string)
	if !isStr || toolNameStr == "" {
		return nil
	}

	location := fmt.Sprintf("Event '%s' hook %d matcher", eventName, idx)
	return validateMatcherToolName(toolNameStr, location, filePath, catalog)
}

// validateInnerHook validates a single inner hook entry (type, command/prompt fields).
func validateInnerHook(innerHook any, eventName string, hookIdx, innerIdx int, filePath string, catalog *surface.Catalog, group surface.EventGroup) []cue.ValidationError {
	fail := func(msg string) []cue.ValidationError {
		return []cue.ValidationError{{
			File:     filePath,
			Message:  fmt.Sprintf("Event '%s' hook %d inner hook %d: %s", eventName, hookIdx, innerIdx, msg),
			Severity: cue.SeverityError,
			Source:   cue.SourceAnthropicDocs,
		}}
	}

	innerHookMap, ok := innerHook.(map[string]any)
	if !ok {
		return fail("must be an object")
	}

	hookType, typeExists := innerHookMap["type"]
	if !typeExists {
		return fail("missing required field 'type'")
	}

	hookTypeStr, ok := hookType.(string)
	if !ok {
		return fail("'type' must be a string")
	}

	if group == surface.Component && hookTypeStr != cue.TypeCommand {
		return fail(fmt.Sprintf("invalid type '%s'. Component hooks only support type: command", hookTypeStr))
	}
	if !validHookTypes[hookTypeStr] {
		return fail(fmt.Sprintf("invalid type '%s'. Valid types: command, prompt, agent, http, mcp_tool", hookTypeStr))
	}

	hookCtx := hookContext{Catalog: catalog, EventName: eventName, HookIdx: hookIdx, InnerIdx: innerIdx, FilePath: filePath}
	return validateInnerHookType(innerHookMap, hookTypeStr, hookCtx)
}

// hookContext holds context information for hook validation
type hookContext struct {
	Catalog   *surface.Catalog
	EventName string
	HookIdx   int
	InnerIdx  int
	FilePath  string
}

// validateInnerHookType validates type-specific requirements for a hook entry.
func validateInnerHookType(hookMap map[string]any, hookType string, ctx hookContext) []cue.ValidationError {
	validator, ok := innerHookValidators[hookType]
	if !ok {
		return nil
	}
	return validator(hookMap, ctx)
}

type innerHookValidator func(map[string]any, hookContext) []cue.ValidationError

var innerHookValidators = map[string]innerHookValidator{
	cue.TypeCommand: validateCommandInnerHook,
	"prompt":        validatePromptInnerHook,
	cue.TypeHTTP:    validateHTTPInnerHook,
	"mcp_tool":      validateMCPToolInnerHook,
}

func validateCommandInnerHook(hookMap map[string]any, ctx hookContext) []cue.ValidationError {
	cmdVal, cmdExists := hookMap["command"]
	_, argsExists := hookMap["args"]

	if !cmdExists && !argsExists {
		return []cue.ValidationError{{
			File:     ctx.FilePath,
			Message:  fmt.Sprintf("Event '%s' hook %d inner hook %d: type 'command' requires 'command' or 'args' field", ctx.EventName, ctx.HookIdx, ctx.InnerIdx),
			Severity: cue.SeverityError,
			Source:   cue.SourceAnthropicDocs,
		}}
	}

	if !cmdExists {
		return nil
	}

	cmdStr, ok := cmdVal.(string)
	if !ok {
		return nil
	}

	return validateHookCommandSecurity(cmdStr, ctx)
}

func validatePromptInnerHook(hookMap map[string]any, ctx hookContext) []cue.ValidationError {
	var errors []cue.ValidationError
	if !ctx.Catalog.HasEvent(surface.Prompt, ctx.EventName) {
		errors = append(errors, cue.ValidationError{
			File:     ctx.FilePath,
			Message:  fmt.Sprintf("Event '%s' hook %d inner hook %d: event '%s' does not support prompt hooks. Prompt hooks only supported for: %s", ctx.EventName, ctx.HookIdx, ctx.InnerIdx, ctx.EventName, ctx.Catalog.EventLabel(surface.Prompt)),
			Severity: cue.SeverityError,
			Source:   cue.SourceAnthropicDocs,
		})
	}
	if _, exists := hookMap["prompt"]; !exists {
		errors = append(errors, cue.ValidationError{
			File:     ctx.FilePath,
			Message:  fmt.Sprintf("Event '%s' hook %d inner hook %d: type 'prompt' requires 'prompt' field", ctx.EventName, ctx.HookIdx, ctx.InnerIdx),
			Severity: cue.SeverityError,
			Source:   cue.SourceAnthropicDocs,
		})
	}
	return errors
}

func validateHTTPInnerHook(hookMap map[string]any, ctx hookContext) []cue.ValidationError {
	if _, exists := hookMap["url"]; exists {
		return nil
	}

	return []cue.ValidationError{{
		File:     ctx.FilePath,
		Message:  fmt.Sprintf("Event '%s' hook %d inner hook %d: type 'http' requires 'url' field", ctx.EventName, ctx.HookIdx, ctx.InnerIdx),
		Severity: cue.SeverityError,
		Source:   cue.SourceAnthropicDocs,
	}}
}

func validateMCPToolInnerHook(hookMap map[string]any, ctx hookContext) []cue.ValidationError {
	var errors []cue.ValidationError
	for _, field := range []string{"server", "tool"} {
		str, _ := hookMap[field].(string)
		if str == "" {
			errors = append(errors, cue.ValidationError{
				File:     ctx.FilePath,
				Message:  fmt.Sprintf("Event '%s' hook %d inner hook %d: type 'mcp_tool' requires '%s' field", ctx.EventName, ctx.HookIdx, ctx.InnerIdx, field),
				Severity: cue.SeverityError,
				Source:   cue.SourceAnthropicDocs,
			})
		}
	}
	return errors
}
