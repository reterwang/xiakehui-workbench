package types

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuiltinAgentIdentityPreservesSavedCapabilities(t *testing.T) {
	for _, tc := range []struct{ id, identity string }{
		{BuiltinSmartReasoningID, "You are WeKnora"},
		{BuiltinQuickAnswerID, "You are WeKnora"},
		{BuiltinWikiResearcherID, "You are WeKnora Wiki Researcher"},
		{BuiltinDataAnalystID, "You are WeKnora Data Analyst"},
		{BuiltinWeKnoraAssistantID, "You are the WeKnora Assistant"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			const instructions = ". Use only authorized tools.\nKeep {{language}}, citations and WeKnora documentation references.\nExample: You are WeKnora.\n"
			originalIntents := map[string]string{"greeting": "You are WeKnora, respond briefly."}
			agent := &CustomAgent{ID: tc.id, IsBuiltin: true, Config: CustomAgentConfig{
				ModelID: "model", KnowledgeBases: []string{"kb"}, AllowedTools: []string{"read_document"},
			}}
			agent.EnsureDefaults()
			before, err := json.Marshal(agent)
			require.NoError(t, err)
			agent.Config.SystemPrompt = " \n" + tc.identity + instructions
			agent.Config.FallbackPrompt = "You are WeKnora, explain the missing evidence."
			agent.Config.IntentPrompts = originalIntents
			agent.EnsureDefaults()
			require.Equal(t, " \nYou are the 侠客汇知识平台助手"+instructions, agent.Config.SystemPrompt)
			require.Equal(t, "You are the 侠客汇知识平台助手, explain the missing evidence.", agent.Config.FallbackPrompt)
			require.Equal(t, "You are the 侠客汇知识平台助手, respond briefly.", agent.Config.IntentPrompts["greeting"])
			require.Equal(t, "You are WeKnora, respond briefly.", originalIntents["greeting"], "do not mutate shared configuration maps")
			once := agent.Config.SystemPrompt
			agent.EnsureDefaults()
			require.Equal(t, once, agent.Config.SystemPrompt)
			agent.Config.SystemPrompt, agent.Config.FallbackPrompt, agent.Config.IntentPrompts = "", "", nil
			after, err := json.Marshal(agent)
			require.NoError(t, err)
			require.JSONEq(t, string(before), string(after), "all non-prompt settings must remain identical")
		})
	}
}

func TestBuiltinAgentIdentityPreservesOtherRolesAndCustomInstructions(t *testing.T) {
	for _, tc := range []struct {
		name, id, prompt string
		builtin          bool
	}{
		{"copy", "copied-agent", "You are WeKnora, keep my role.", false},
		{"untrusted ID", BuiltinWeKnoraAssistantID, "You are the WeKnora Assistant.", false},
		{"internal fixer", BuiltinWikiFixerID, "You are WeKnora Wiki Fixer.", true},
		{"installer", BuiltinSkillInstallerID, "You are the WeKnora Skill Installer.", true},
		{"custom identity", BuiltinQuickAnswerID, "You are a finance expert. Explain WeKnora.", true},
		{"quoted identity", BuiltinQuickAnswerID, "Example: You are WeKnora.\nFollow these instructions.", true},
		{"different name", BuiltinQuickAnswerID, "You are WeKnora Labs, a different assistant.", true},
		{"empty default", BuiltinSmartReasoningID, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			agent := &CustomAgent{ID: tc.id, IsBuiltin: tc.builtin, Config: CustomAgentConfig{SystemPrompt: tc.prompt}}
			agent.EnsureDefaults()
			require.Equal(t, tc.prompt, agent.Config.SystemPrompt)
		})
	}
}
