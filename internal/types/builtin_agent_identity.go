package types

import "strings"

// Preserve saved instructions while updating only the legacy opening identity
// of the four platform agents and the workspace assistant. Copies stay independent.
func (a *CustomAgent) ensureBuiltinAgentIdentity() {
	if !a.IsBuiltin || (!IsPlatformBuiltinAgent(a.ID) && a.ID != BuiltinWeKnoraAssistantID) {
		return
	}
	a.Config.SystemPrompt = builtinAgentIdentityPrompt(a.Config.SystemPrompt)
	a.Config.FallbackPrompt = builtinAgentIdentityPrompt(a.Config.FallbackPrompt)
	if a.Config.IntentPrompts != nil {
		prompts := make(map[string]string, len(a.Config.IntentPrompts))
		for intent, prompt := range a.Config.IntentPrompts {
			prompts[intent] = builtinAgentIdentityPrompt(prompt)
		}
		a.Config.IntentPrompts = prompts
	}
}

func builtinAgentIdentityPrompt(prompt string) string {
	body := strings.TrimLeft(prompt, " \t\r\n")
	for _, identity := range []string{
		"You are the WeKnora Assistant",
		"You are WeKnora Data Analyst",
		"You are WeKnora Wiki Researcher",
		"You are WeKnora",
	} {
		if !strings.HasPrefix(body, identity) {
			continue
		}
		suffix := body[len(identity):]
		if suffix != "" && !strings.ContainsRune(".,\r\n", rune(suffix[0])) {
			continue
		}
		return prompt[:len(prompt)-len(body)] + "You are the 侠客汇知识平台助手" + suffix
	}
	return prompt
}
