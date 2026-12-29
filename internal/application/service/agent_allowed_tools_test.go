package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zloop"
	"github.com/stretchr/testify/require"
)

// An agent's allowed_tools is read in three places: the session config, tool
// registration and the rerank requirement. These tests pin all three to the
// same meaning: an unset list selects the default tools and an empty list
// means no built-in tools.

func TestBuildAgentConfigSeparatesUnsetFromEmptyToolList(t *testing.T) {
	svc := &sessionService{cfg: &config.Config{}, webSearchProviderRepo: &sharedAgentWebSearchRepo{}}
	build := func(allowed []string) []string {
		req := &types.QARequest{
			Session: &types.Session{ID: "session", TenantID: 1},
			CustomAgent: &types.CustomAgent{TenantID: 1, Config: types.CustomAgentConfig{
				AgentMode: types.AgentModeSmartReasoning, AllowedTools: allowed,
			}},
		}
		cfg, err := svc.buildAgentConfig(t.Context(), req, &types.Tenant{ID: 1}, 1)
		require.NoError(t, err)
		return cfg.AllowedTools
	}

	require.Equal(t, tools.DefaultAllowedTools(), build(nil))
	empty := build([]string{})
	require.NotNil(t, empty, "the empty list must reach tool registration as empty, not unset")
	require.Empty(t, empty)
	require.Equal(t, []string{tools.ToolSearchKnowledge}, build([]string{tools.LegacyToolKnowledgeSearch}))
}

func TestBuildAgentConfigFeishuCLIDefaults(t *testing.T) {
	svc := &sessionService{cfg: &config.Config{}, webSearchProviderRepo: &sharedAgentWebSearchRepo{}}
	for _, scenario := range []struct {
		name     string
		id       string
		builtin  bool
		provided bool
		mode     string
		optOut   bool
		selected bool
		want     bool
	}{
		{name: "fixed", id: types.BuiltinSmartReasoningID, want: true},
		{name: "registry", id: types.BuiltinWeKnoraAssistantID, builtin: true, want: true},
		{name: "platform_provided", id: "platform", provided: true, want: true},
		{name: "quick_answer", id: types.BuiltinQuickAnswerID, builtin: true, mode: types.AgentModeQuickAnswer},
		{name: "platform_quick_mode", id: "platform", provided: true, mode: types.AgentModeQuickAnswer},
		{name: "opted_out", id: types.BuiltinSmartReasoningID, optOut: true},
		{name: "already_enabled", id: types.BuiltinSmartReasoningID, selected: true, want: true},
		{name: "tenant_custom", id: "tenant-custom"},
		{name: "tenant_explicit", id: "tenant-custom", selected: true, want: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			mode := scenario.mode
			if mode == "" {
				mode = types.AgentModeSmartReasoning
			}
			allowed := []string{tools.ToolAskUser}
			if scenario.selected {
				allowed = append(allowed, tools.ToolFeishuCLI)
			}
			req := &types.QARequest{
				Session: &types.Session{ID: "session", TenantID: 1},
				CustomAgent: &types.CustomAgent{ID: scenario.id, IsBuiltin: scenario.builtin, PlatformProvided: scenario.provided,
					TenantID: 1, Config: types.CustomAgentConfig{
						AgentMode: mode, AllowedTools: allowed, DisableDefaultFeishuCLI: scenario.optOut,
					}},
			}
			cfg, err := svc.buildAgentConfig(t.Context(), req, &types.Tenant{ID: 1}, 1)
			require.NoError(t, err)
			want := []string{tools.ToolAskUser}
			if scenario.want {
				want = append(want, tools.ToolFeishuCLI)
			}
			require.Equal(t, want, cfg.AllowedTools)
			require.Equal(t, allowed, req.CustomAgent.Config.AllowedTools)
		})
	}
}

func TestRegisterToolsSeparatesUnsetFromEmptyToolList(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(7))
	offered := func(allowed []string) []string {
		chatModel := &fakeAgentChatModel{}
		engine, err := (&agentService{}).CreateAgentEngine(
			ctx, &types.AgentConfig{AllowedTools: allowed}, chatModel, nil, nil, "sess-1", "msg-1")
		require.NoError(t, err)
		_, err = engine.Execute(ctx, "sess-1", "msg-1", "hello", nil)
		require.NoError(t, err)
		return chatModel.lastToolNames
	}

	// Without a knowledge base the retrieval defaults are dropped, which
	// leaves search_conversations as the visible part of the defaults.
	require.Contains(t, offered(nil), tools.ToolSearchConversations)
	require.NotContains(t, offered([]string{}), tools.ToolSearchConversations)
	require.Empty(t, offered([]string{}), "an empty list registers no built-in tool")
}

func TestRerankRequirementSeparatesUnsetFromEmptyToolList(t *testing.T) {
	agent := func(allowed []string) *types.CustomAgent {
		return &types.CustomAgent{Config: types.CustomAgentConfig{KBSelectionMode: "all", AllowedTools: allowed}}
	}
	require.True(t, agentRequiresRerankModel(agent(nil)), "the default tools include search_knowledge")
	require.False(t, agentRequiresRerankModel(agent([]string{})), "no tool calls the reranker")
}

func TestZloopDiscoveryFollowsAgentSelectionAndTurnRefusal(t *testing.T) {
	svc := &sessionService{cfg: &config.Config{}, webSearchProviderRepo: &sharedAgentWebSearchRepo{}}
	for _, scenario := range []struct {
		name     string
		agentID  string
		query    string
		selected bool
		optOut   bool
		want     bool
	}{
		{name: "builtin_without_keyword", agentID: types.BuiltinSmartReasoningID, query: "查我的 OA 待办", want: true},
		{name: "builtin_explicit", agentID: types.BuiltinSmartReasoningID, query: "用 Zloop 查我的 OA 待办", want: true},
		{name: "builtin_disabled", agentID: types.BuiltinSmartReasoningID, query: "用 Zloop 查待办", optOut: true},
		{name: "quick", agentID: types.BuiltinQuickAnswerID, query: "用 Zloop 查待办", selected: true},
		{name: "custom_disabled", agentID: "local-agent", query: "用 Zloop 查待办"},
		{name: "custom_without_keyword", agentID: "local-agent", query: "查我的 OA 待办", selected: true, want: true},
		{name: "custom_followup", agentID: "local-agent", query: "再查一次", selected: true, want: true},
		{name: "custom_explicit", agentID: "local-agent", query: "用 Zloop 查待办", selected: true, want: true},
		{name: "custom_refused", agentID: "local-agent", query: "不要用 Zloop，只查知识库", selected: true},
		{name: "builtin_refused", agentID: types.BuiltinSmartReasoningID, query: "不要用 Zloop，只查知识库"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			allowed := []string{tools.ToolSearchKnowledge}
			if scenario.selected {
				allowed = append(allowed, tools.ToolZloop)
			}
			req := &types.QARequest{
				Session:        &types.Session{ID: "session", TenantID: 1},
				ZloopRequested: zloop.AllowsToolsForTurn(scenario.query),
				CustomAgent: &types.CustomAgent{ID: scenario.agentID, TenantID: 1, Config: types.CustomAgentConfig{
					AgentMode: types.AgentModeSmartReasoning, AllowedTools: allowed,
					DisableDefaultZloop: scenario.optOut, DisableDefaultFeishuCLI: true,
				}},
			}
			cfg, err := svc.buildAgentConfig(t.Context(), req, &types.Tenant{ID: 1}, 1)
			require.NoError(t, err)
			if scenario.want {
				require.Equal(t, []string{tools.ToolSearchKnowledge, tools.ToolZloop}, cfg.AllowedTools)
			} else {
				require.Equal(t, []string{tools.ToolSearchKnowledge}, cfg.AllowedTools)
			}
		})
	}
}
