package session

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestZloopBusinessSelectionRequiresWebAndEnabledAgent(t *testing.T) {
	ctx := types.WithPrincipal(t.Context(), types.Principal{Type: types.PrincipalWebUser, ID: "person"})
	ctx = types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
	agent := &types.CustomAgent{Config: types.CustomAgentConfig{
		AgentMode: types.AgentModeSmartReasoning, AllowedTools: []string{tools.ToolZloop},
	}}
	request := &CreateKnowledgeQARequest{Query: "昨日成交量", ZloopBusinessID: "163"}
	session := &types.Session{ID: "chat"}
	require.NoError(t, validateZloopBusinessRequest(ctx, request, agent, session))
	require.Error(t, validateZloopBusinessRequest(ctx, request, nil, session))
	apiCtx := types.WithPrincipalAuthSource(ctx, types.AuthSourceAPISignedToken)
	require.Error(t, validateZloopBusinessRequest(apiCtx, request, agent, session))
	assistant := &types.Session{Kind: types.SessionKindAssistant}
	require.Error(t, validateZloopBusinessRequest(ctx, request, agent, assistant))
	request.AttachmentIDs = []string{"attachment"}
	require.Error(t, validateZloopBusinessRequest(ctx, request, agent, session))
	request.AttachmentIDs = nil
	request.ZloopBusinessID = "163 7"
	require.Error(t, validateZloopBusinessRequest(ctx, request, agent, session))
	request.ZloopBusinessID = "163"
	agent.Config.AllowedTools = []string{}
	require.Error(t, validateZloopBusinessRequest(ctx, request, agent, session))
}

func TestZloopBusinessSelectionCarriesIDSeparatelyFromQuery(t *testing.T) {
	query := "  昨日成交量 / 按天  "
	request := qaRequestContext{
		ctx: t.Context(), userInput: query, query: query,
		assistantMessage: &types.Message{ExecutionContext: types.MessageExecutionContext{ZloopBusinessID: "163"}},
	}
	selected := request.buildQARequest()
	require.Equal(t, "163", selected.ZloopBusinessID)
	require.Equal(t, query, selected.Query)
	require.False(t, selected.ZloopRequested)
	request.assistantMessage.ExecutionContext.ZloopBusinessID = ""
	ordinary := request.buildQARequest()
	require.Empty(t, ordinary.ZloopBusinessID)
	require.False(t, ordinary.ZloopRequested)
}
