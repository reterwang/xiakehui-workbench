package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"
)

type askSettingsSessionService struct {
	interfaces.SessionService
	answer          string
	refs            []*types.SearchResult
	lastReq         *types.QARequest
	condenseCalls   int
	lastCondenseReq *types.AnswerCondenseRequest
	condenseResult  string
	condenseErr     error
}

func (s *askSettingsSessionService) CreateSession(_ context.Context, session *types.Session) (*types.Session, error) {
	session.ID = "session-settings-1"
	return session, nil
}

func (s *askSettingsSessionService) SetSessionOwnerID(context.Context, uint64, string, string) error {
	return nil
}

func (s *askSettingsSessionService) KnowledgeQA(ctx context.Context, req *types.QARequest, bus *event.EventBus) error {
	s.lastReq = req
	if len(s.refs) > 0 {
		if err := bus.EmitAndWait(ctx, event.Event{
			Type: event.EventAgentReferences,
			Data: event.AgentReferencesData{References: s.refs},
		}); err != nil {
			return err
		}
	}
	return bus.EmitAndWait(ctx, event.Event{
		Type: event.EventAgentFinalAnswer,
		Data: event.AgentFinalAnswerData{Content: s.answer, Done: true},
	})
}

func (s *askSettingsSessionService) CondenseAnswer(_ context.Context, req *types.AnswerCondenseRequest) (string, error) {
	s.condenseCalls++
	s.lastCondenseReq = req
	if s.condenseErr != nil {
		return "", s.condenseErr
	}
	return s.condenseResult, nil
}

type askSettingsMessageService struct {
	interfaces.MessageService
	updated []*types.Message
}

func (s *askSettingsMessageService) CreateMessage(_ context.Context, message *types.Message) (*types.Message, error) {
	message.ID = "msg-" + message.Role
	return message, nil
}

func (s *askSettingsMessageService) UpdateMessage(_ context.Context, message *types.Message) error {
	copyMsg := *message
	s.updated = append(s.updated, &copyMsg)
	return nil
}

func TestBuildAskPromptNote(t *testing.T) {
	require.Empty(t, BuildAskPromptNote(nil))
	require.Empty(t, BuildAskPromptNote(&types.MCPEndpoint{}))

	note := BuildAskPromptNote(&types.MCPEndpoint{
		AskSystemPrompt: "你是亲切的真人客服",
		AskMinChars:     5,
		AskMaxChars:     200,
		AskPlainText:    true,
	})
	require.Contains(t, note, "你是亲切的真人客服")
	require.Contains(t, note, "5 到 200")
	require.Contains(t, note, "纯文本口语回复")
	require.Contains(t, note, "最高优先级")
}

func TestAskAppliesPromptNotePlainTextAndCondenseRules(t *testing.T) {
	makeFixture := func(ep *types.MCPEndpoint, sess *askSettingsSessionService, msgs *askSettingsMessageService) (*Server, context.Context) {
		f := newResourceURLFixture(t)
		f.srv.sessionService = sess
		f.srv.messageService = msgs
		f.srv.agentService = &stubAgentService{agents: map[string]*types.CustomAgent{
			types.BuiltinQuickAnswerID: {ID: types.BuiltinQuickAnswerID, IsBuiltin: true},
		}}
		ctx := context.WithValue(f.ctx, types.MCPEndpointContextKey, ep)
		return f.srv, ctx
	}

	t.Run("plain text disables citations and strips Sources suffix while keeping structuredContent", func(t *testing.T) {
		ep := &types.MCPEndpoint{
			ID: "ep-1", TenantID: 1, AskSystemPrompt: "真人客服", AskMinChars: 5, AskMaxChars: 200, AskPlainText: true,
		}
		sess := &askSettingsSessionService{
			answer: "您好，帮您查到7天内支持无理由退货哦。",
			refs:   []*types.SearchResult{{ID: "c1", KnowledgeID: "d1", KnowledgeTitle: "退货规则", Content: "7天无理由"}},
		}
		msgs := &askSettingsMessageService{}
		srv, ctx := makeFixture(ep, sess, msgs)

		res, err := srv.handleAsk(ctx, mcp.CallToolRequest{Params: mcp.CallToolParams{
			Arguments: map[string]any{"question": "可以退货吗"},
		}})
		require.NoError(t, err)
		require.False(t, res.IsError)
		require.NotNil(t, sess.lastReq)
		require.Contains(t, sess.lastReq.RunNote, "真人客服")
		require.NotNil(t, sess.lastReq.CitationEnabled)
		require.False(t, *sess.lastReq.CitationEnabled)
		require.Equal(t, 0, sess.condenseCalls)

		text := res.Content[0].(mcp.TextContent).Text
		require.Equal(t, sess.answer, text)
		require.NotContains(t, text, "Sources:")
		require.NotContains(t, text, "session_id:")

		raw, err := json.Marshal(res.StructuredContent)
		require.NoError(t, err)
		require.Contains(t, string(raw), `"session_id":"session-settings-1"`)
		require.Contains(t, string(raw), `"references"`)
	})

	t.Run("overlong answer triggers CondenseAnswer and persists condensed text", func(t *testing.T) {
		ep := &types.MCPEndpoint{
			ID: "ep-2", TenantID: 1, AskSystemPrompt: "真人客服", AskMinChars: 5, AskMaxChars: 20, AskPlainText: true,
		}
		sess := &askSettingsSessionService{
			answer:         strings.Repeat("很长", 30),
			condenseResult: "您好，支持7天退货。",
		}
		msgs := &askSettingsMessageService{}
		srv, ctx := makeFixture(ep, sess, msgs)

		res, err := srv.handleAsk(ctx, mcp.CallToolRequest{Params: mcp.CallToolParams{
			Arguments: map[string]any{"question": "退货政策"},
		}})
		require.NoError(t, err)
		require.Equal(t, 1, sess.condenseCalls)
		require.Equal(t, 5, sess.lastCondenseReq.MinChars)
		require.Equal(t, 20, sess.lastCondenseReq.MaxChars)
		require.Equal(t, "您好，支持7天退货。", res.Content[0].(mcp.TextContent).Text)
		require.Len(t, msgs.updated, 1)
		require.Equal(t, "您好，支持7天退货。", msgs.updated[0].Content)
	})

	t.Run("condense failure gracefully keeps original answer", func(t *testing.T) {
		ep := &types.MCPEndpoint{
			ID: "ep-3", TenantID: 1, AskMaxChars: 10, AskPlainText: true,
		}
		orig := strings.Repeat("原始", 15)
		sess := &askSettingsSessionService{
			answer:      orig,
			condenseErr: errors.New("model timeout"),
		}
		msgs := &askSettingsMessageService{}
		srv, ctx := makeFixture(ep, sess, msgs)

		res, err := srv.handleAsk(ctx, mcp.CallToolRequest{Params: mcp.CallToolParams{
			Arguments: map[string]any{"question": "问个问题"},
		}})
		require.NoError(t, err)
		require.Equal(t, 1, sess.condenseCalls)
		require.Equal(t, orig, res.Content[0].(mcp.TextContent).Text)
	})

	t.Run("default endpoint keeps Sources and session_id suffix", func(t *testing.T) {
		ep := &types.MCPEndpoint{ID: "ep-4", TenantID: 1}
		sess := &askSettingsSessionService{
			answer: `Answer with source. <kb chunk_id="c1" kb_id="kb-shared"/>`,
			refs:   []*types.SearchResult{{ID: "c1", KnowledgeID: "d1", KnowledgeBaseID: "kb-shared", KnowledgeTitle: "Doc", Content: "body"}},
		}
		msgs := &askSettingsMessageService{}
		srv, ctx := makeFixture(ep, sess, msgs)
		var kb *types.KnowledgeBase
		for _, v := range srv.kbService.(*stubKBService).kbs {
			kb = v
			break
		}
		require.NotNil(t, kb)
		sess.answer = `Answer with source. <kb chunk_id="c1" kb_id="` + kb.ID + `"/>`
		sess.refs[0].KnowledgeBaseID = kb.ID
		srv.chunkService = askEvidenceChunkService{repo: askEvidenceChunkRepo{chunks: map[string]*types.Chunk{
			"c1": {
				ID: "c1", TenantID: kb.TenantID, KnowledgeBaseID: kb.ID, KnowledgeID: "d1",
				Content: "body", ChunkType: types.ChunkTypeText, IsEnabled: true,
			},
		}}}
		srv.knowledgeService = &stubKnowledgeService{docs: map[string]*types.Knowledge{
			"d1": {ID: "d1", TenantID: kb.TenantID, KnowledgeBaseID: kb.ID, Title: "Doc", EnableStatus: "enabled"},
		}}

		res, err := srv.handleAsk(ctx, mcp.CallToolRequest{Params: mcp.CallToolParams{
			Arguments: map[string]any{"question": "hi"},
		}})
		require.NoError(t, err)
		require.Empty(t, sess.lastReq.RunNote)
		require.Nil(t, sess.lastReq.CitationEnabled)
		text := res.Content[0].(mcp.TextContent).Text
		require.Contains(t, text, "Sources:")
		require.Contains(t, text, "session_id: session-settings-1")
	})
}

type askTelemetrySessionService struct {
	interfaces.SessionService
	agentMode bool
}

func (s *askTelemetrySessionService) CreateSession(_ context.Context, session *types.Session) (*types.Session, error) {
	session.ID = "session-telemetry-1"
	return session, nil
}

func (s *askTelemetrySessionService) SetSessionOwnerID(context.Context, uint64, string, string) error {
	return nil
}

func (s *askTelemetrySessionService) AgentQA(ctx context.Context, req *types.QARequest, bus *event.EventBus) error {
	usage := &types.TokenUsage{PromptTokens: 120, CompletionTokens: 30, TotalTokens: 150}
	steps := []types.AgentStep{{
		Iteration: 0,
		Thought:   "先检索退货规则",
		ToolCalls: []types.ToolCall{{
			ID:       "tc-1",
			Name:     "search_knowledge",
			Args:     map[string]any{"query": "退货规则"},
			Result:   &types.ToolResult{Success: true, Output: "7天无理由"},
			Duration: 42,
		}},
	}}
	return bus.EmitAndWait(ctx, event.Event{
		Type: event.EventAgentComplete,
		Data: event.AgentCompleteData{
			MessageID:       req.AssistantMessageID,
			FinalAnswer:     "支持7天无理由退货。",
			TotalDurationMs: 321,
			AgentSteps:      steps,
			Usage:           usage,
		},
	})
}

func (s *askTelemetrySessionService) KnowledgeQA(ctx context.Context, req *types.QARequest, bus *event.EventBus) error {
	if err := bus.EmitAndWait(ctx, event.Event{
		Type: event.EventAgentToolCall,
		Data: event.AgentToolCallData{
			ToolCallID: "s1",
			ToolName:   "knowledge_search",
			Arguments:  map[string]any{"query": req.Query},
		},
	}); err != nil {
		return err
	}
	if err := bus.EmitAndWait(ctx, event.Event{
		Type: event.EventAgentToolResult,
		Data: event.AgentToolResultData{
			ToolCallID: "s1",
			ToolName:   "knowledge_search",
			Success:    true,
			Output:     "命中 1 条",
			Duration:   88,
		},
	}); err != nil {
		return err
	}
	if err := bus.EmitAndWait(ctx, event.Event{
		Type: event.EventAgentThought,
		Data: event.AgentThoughtData{Content: "根据片段总结回答"},
	}); err != nil {
		return err
	}
	return bus.EmitAndWait(ctx, event.Event{
		Type: event.EventAgentFinalAnswer,
		Data: event.AgentFinalAnswerData{Content: "这是快速问答回复。", Done: true},
	})
}

func TestAskPersistsTelemetryForAgentAndQuickModes(t *testing.T) {
	t.Run("agent mode persists agent_id, model_id, duration, steps, and usage", func(t *testing.T) {
		f := newResourceURLFixture(t)
		msgs := &askSettingsMessageService{}
		f.srv.sessionService = &askTelemetrySessionService{agentMode: true}
		f.srv.messageService = msgs
		f.srv.agentService = &stubAgentService{agents: map[string]*types.CustomAgent{
			"agent-smart": {
				ID:       "agent-smart",
				TenantID: 1,
				Config: types.CustomAgentConfig{
					AgentMode: types.AgentModeSmartReasoning,
					ModelID:   "model-chat-1",
				},
			},
		}}
		ep := &types.MCPEndpoint{ID: "ep-t1", TenantID: 1, DefaultAgentID: "agent-smart"}
		ctx := context.WithValue(f.ctx, types.MCPEndpointContextKey, ep)

		res, err := f.srv.handleAsk(ctx, mcp.CallToolRequest{Params: mcp.CallToolParams{
			Arguments: map[string]any{"question": "可以退货吗"},
		}})
		require.NoError(t, err)
		require.False(t, res.IsError)
		require.Len(t, msgs.updated, 1)
		saved := msgs.updated[0]
		require.Equal(t, "agent-smart", saved.AgentID)
		require.Equal(t, "model-chat-1", saved.ModelID)
		require.Equal(t, int64(321), saved.AgentDurationMs)
		require.NotNil(t, saved.Usage)
		require.Equal(t, 150, saved.Usage.TotalTokens)
		require.Len(t, saved.AgentSteps, 1)
		require.Len(t, saved.AgentSteps[0].ToolCalls, 1)
		require.Equal(t, "search_knowledge", saved.AgentSteps[0].ToolCalls[0].Name)
	})

	t.Run("quick answer mode persists timeline tool calls, reasoning, and duration", func(t *testing.T) {
		f := newResourceURLFixture(t)
		msgs := &askSettingsMessageService{}
		f.srv.sessionService = &askTelemetrySessionService{}
		f.srv.messageService = msgs
		f.srv.agentService = &stubAgentService{agents: map[string]*types.CustomAgent{
			types.BuiltinQuickAnswerID: {
				ID:        types.BuiltinQuickAnswerID,
				IsBuiltin: true,
				Config: types.CustomAgentConfig{
					AgentMode: types.AgentModeQuickAnswer,
					ModelID:   "model-quick-1",
				},
			},
		}}
		ep := &types.MCPEndpoint{ID: "ep-t2", TenantID: 1, DefaultAgentID: types.BuiltinQuickAnswerID}
		ctx := context.WithValue(f.ctx, types.MCPEndpointContextKey, ep)

		res, err := f.srv.handleAsk(ctx, mcp.CallToolRequest{Params: mcp.CallToolParams{
			Arguments: map[string]any{"question": "怎么报销"},
		}})
		require.NoError(t, err)
		require.False(t, res.IsError)
		require.Len(t, msgs.updated, 1)
		saved := msgs.updated[0]
		require.Equal(t, types.BuiltinQuickAnswerID, saved.AgentID)
		require.Equal(t, "model-quick-1", saved.ModelID)
		require.GreaterOrEqual(t, saved.AgentDurationMs, int64(0))
		require.Len(t, saved.AgentSteps, 1)
		require.Equal(t, "根据片段总结回答", saved.AgentSteps[0].ReasoningContent)
		require.Len(t, saved.AgentSteps[0].ToolCalls, 1)
		require.Equal(t, "knowledge_search", saved.AgentSteps[0].ToolCalls[0].Name)
		require.Equal(t, types.PipelineToolCallIDPrefix+"s1", saved.AgentSteps[0].ToolCalls[0].ID)
		require.Equal(t, int64(88), saved.AgentSteps[0].ToolCalls[0].Duration)
	})
}
