package mcpserver

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"
)

type fakeAutoCaptureRecorder struct {
	mu      sync.Mutex
	enabled bool
	items   []interfaces.AIEvalCaptureRequest
}

func (f *fakeAutoCaptureRecorder) AutoCaptureEnabled() bool { return f.enabled }

func (f *fakeAutoCaptureRecorder) EnqueueAutoCapture(req interfaces.AIEvalCaptureRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items = append(f.items, req)
}

func TestExecuteObservedToolCapturesNonAskAndAskSession(t *testing.T) {
	rec := &fakeAutoCaptureRecorder{enabled: true}
	srv := &Server{evalCapture: rec}
	ep := &types.MCPEndpoint{
		ID:       "ep-1",
		TenantID: 1,
		Name:     "客服端点",
	}

	// Non-ask tool: independent run, tool_call span recorded, image content sanitized.
	searchReq := mcp.CallToolRequest{}
	searchReq.Params.Name = types.MCPEndpointToolSearchKnowledge
	searchReq.Params.Arguments = map[string]any{"query": "报销流程"}

	res, err := srv.executeObservedTool(context.Background(), ep, searchReq,
		func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			_, span := langfuse.GetManager().StartSpan(ctx, langfuse.SpanOptions{Name: "retrieve"})
			span.Finish(map[string]any{"hits": 1}, nil, nil)
			return &mcp.CallToolResult{
				Content: []mcp.Content{
					mcp.TextContent{Type: "text", Text: "found 1 chunk"},
					mcp.ImageContent{Type: "image", MIMEType: "image/png", Data: "AAAA"},
				},
			}, nil
		},
	)
	require.NoError(t, err)
	require.NotNil(t, res)
	require.Len(t, rec.items, 1)
	gotSearch := rec.items[0]
	require.Equal(t, types.EvalRunTypeMCPCall, gotSearch.RunType)
	require.Empty(t, gotSearch.SourceSessionID)
	require.Equal(t, "mcp_endpoint:ep-1", gotSearch.CreatedBy)
	require.Equal(t, types.EvalRunStatusCompleted, gotSearch.Status)
	require.Contains(t, gotSearch.ActualAnswer, "[image image/png, 4 bytes]")
	require.NotContains(t, gotSearch.ActualAnswer, "AAAA")

	var searchSpans []langfuse.RecordedSpan
	require.NoError(t, json.Unmarshal(gotSearch.RawSpansJSON, &searchSpans))
	require.GreaterOrEqual(t, len(searchSpans), 3) // trace + mcp.tool.search_knowledge + retrieve

	// Ask tool: aggregates by session_id via mcpCaptureContext and sanitizes input images.
	askReq := mcp.CallToolRequest{}
	askReq.Params.Name = types.MCPEndpointToolAsk
	askReq.Params.Arguments = map[string]any{
		"question": "怎么申请年假",
		"images":   []any{map[string]any{"data_uri": "data:image/png;base64,BBBB"}},
	}
	_, err = srv.executeObservedTool(context.Background(), ep, askReq,
		func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			meta := mcpCaptureFromContext(ctx)
			require.NotNil(t, meta)
			meta.mu.Lock()
			meta.sessionID = "sess-mcp-1"
			meta.sessionTitle = "年假咨询"
			meta.messageID = "msg-mcp-1"
			meta.query = "怎么申请年假"
			meta.answer = "在 OA 提交"
			meta.agentID = "agent-1"
			meta.ttftMs = 120
			meta.durationMs = 450
			meta.tokenUsage = &types.TokenUsage{TotalTokens: 88}
			meta.mu.Unlock()
			return mcp.NewToolResultText("在 OA 提交"), nil
		},
	)
	require.NoError(t, err)
	require.Len(t, rec.items, 2)
	gotAsk := rec.items[1]
	require.Equal(t, "sess-mcp-1", gotAsk.SourceSessionID)
	require.Equal(t, "msg-mcp-1", gotAsk.SourceMessageID)
	require.Equal(t, "怎么申请年假", gotAsk.Query)
	require.Equal(t, "在 OA 提交", gotAsk.ActualAnswer)
	require.Equal(t, int64(120), gotAsk.TTFTMs)
	require.Equal(t, int64(450), gotAsk.DurationMs)
	require.NotNil(t, gotAsk.TokenUsage)
	require.Equal(t, 88, gotAsk.TokenUsage.TotalTokens)
	require.NotContains(t, string(gotAsk.RawSpansJSON), "BBBB")
	require.Contains(t, gotAsk.RunName, "年假咨询")

	// Disabled recorder with disabled Langfuse is a pass-through.
	disabledSrv := &Server{evalCapture: &fakeAutoCaptureRecorder{enabled: false}}
	called := false
	_, err = disabledSrv.executeObservedTool(context.Background(), ep, searchReq,
		func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			called = true
			return mcp.NewToolResultText("ok"), nil
		},
	)
	require.NoError(t, err)
	require.True(t, called)
	require.NotZero(t, time.Now())
}
