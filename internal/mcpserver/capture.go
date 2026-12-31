package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

type mcpCaptureContextKey struct{}

// mcpCaptureContext carries ask-specific turn metadata back to guardTool so
// session aggregation and rule metrics match the executed QA turn.
type mcpCaptureContext struct {
	mu            sync.Mutex
	sessionID     string
	sessionTitle  string
	messageID     string
	query         string
	answer        string
	agentID       string
	agentSnapshot *types.EvalAgentSnapshot
	ttftMs        int64
	tokenUsage    *types.TokenUsage
	durationMs    int64
}

func withMCPCaptureContext(ctx context.Context, meta *mcpCaptureContext) context.Context {
	if ctx == nil || meta == nil {
		return ctx
	}
	return context.WithValue(ctx, mcpCaptureContextKey{}, meta)
}

func mcpCaptureFromContext(ctx context.Context) *mcpCaptureContext {
	if ctx == nil {
		return nil
	}
	meta, _ := ctx.Value(mcpCaptureContextKey{}).(*mcpCaptureContext)
	return meta
}

func (m *mcpCaptureContext) snapshot() mcpCaptureSnapshot {
	if m == nil {
		return mcpCaptureSnapshot{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return mcpCaptureSnapshot{
		sessionID:     m.sessionID,
		sessionTitle:  m.sessionTitle,
		messageID:     m.messageID,
		query:         m.query,
		answer:        m.answer,
		agentID:       m.agentID,
		agentSnapshot: m.agentSnapshot,
		ttftMs:        m.ttftMs,
		tokenUsage:    m.tokenUsage,
		durationMs:    m.durationMs,
	}
}

type mcpCaptureSnapshot struct {
	sessionID     string
	sessionTitle  string
	messageID     string
	query         string
	answer        string
	agentID       string
	agentSnapshot *types.EvalAgentSnapshot
	ttftMs        int64
	tokenUsage    *types.TokenUsage
	durationMs    int64
}

func (s *Server) executeObservedTool(
	ctx context.Context,
	ep *types.MCPEndpoint,
	req mcp.CallToolRequest,
	next server.ToolHandlerFunc,
) (*mcp.CallToolResult, error) {
	toolName := strings.TrimSpace(req.Params.Name)
	autoCapture := s.evalCapture != nil && s.evalCapture.AutoCaptureEnabled()
	langfuseEnabled := langfuse.GetManager().Enabled()
	if !autoCapture && !langfuseEnabled {
		return next(ctx, req)
	}

	startedAt := time.Now()
	captureMeta := &mcpCaptureContext{}
	callCtx := withMCPCaptureContext(ctx, captureMeta)

	var recorder *langfuse.TraceRecorder
	if autoCapture {
		recorder = langfuse.NewTraceRecorder()
		callCtx = langfuse.WithTraceRecorder(callCtx, recorder)
	}

	sanitizedArgs := langfuse.SanitizeForTracing(req.GetArguments())
	endpointName := strings.TrimSpace(ep.Name)
	if endpointName == "" {
		endpointName = ep.ID
	}
	meta := map[string]interface{}{
		"channel":           "mcp",
		"mcp.endpoint_id":   ep.ID,
		"mcp.endpoint_name": endpointName,
		"mcp.tool_name":     toolName,
	}
	callCtx, rootTrace := langfuse.GetManager().StartTrace(callCtx, langfuse.TraceOptions{
		Name:      "mcp.tool." + toolName,
		UserID:    types.PrincipalMCPEndpoint + ":" + ep.ID,
		SessionID: strings.TrimSpace(req.GetString("session_id", "")),
		Input:     sanitizedArgs,
		Metadata:  meta,
		Tags:      []string{"mcp", toolName},
	})

	var toolSpan *langfuse.Span
	if toolName != types.MCPEndpointToolAsk {
		callCtx, toolSpan = langfuse.GetManager().StartSpan(callCtx, langfuse.SpanOptions{
			Name:     "mcp.tool." + toolName,
			Input:    sanitizedArgs,
			Metadata: meta,
		})
	}

	result, err := next(callCtx, req)

	finishedAt := time.Now()
	durationMs := finishedAt.Sub(startedAt).Milliseconds()
	outputSummary, isErr, errMsg := summarizeMCPToolResult(result, err)
	finishMeta := map[string]interface{}{
		"duration_ms": durationMs,
		"is_error":    isErr,
	}
	if toolSpan != nil {
		var spanErr error
		if err != nil {
			spanErr = err
		} else if isErr && errMsg != "" {
			spanErr = fmt.Errorf("%s", errMsg)
		}
		toolSpan.Finish(outputSummary, finishMeta, spanErr)
	}
	rootTrace.Finish(outputSummary, finishMeta)

	if autoCapture && recorder != nil {
		recorder.Close()
		spansJSON, _ := json.Marshal(recorder.Spans())
		snap := captureMeta.snapshot()

		status := types.EvalRunStatusCompleted
		if isErr {
			status = types.EvalRunStatusFailed
		}
		queryText := snap.query
		if queryText == "" {
			queryText = formatMCPToolQuery(toolName, sanitizedArgs)
		}
		actualAnswer := snap.answer
		if actualAnswer == "" {
			actualAnswer = formatMCPToolOutput(outputSummary)
		}
		finalDuration := durationMs
		if snap.durationMs > 0 {
			finalDuration = snap.durationMs
		}

		sourceSessionID := ""
		sourceMessageID := ""
		runName := fmt.Sprintf("MCP · %s · %s", endpointName, toolName)
		if toolName == types.MCPEndpointToolAsk {
			sourceSessionID = strings.TrimSpace(snap.sessionID)
			sourceMessageID = strings.TrimSpace(snap.messageID)
			title := strings.TrimSpace(snap.sessionTitle)
			if title == "" {
				title = langfuse.TruncateRunes(queryText, 36)
			}
			if title != "" {
				runName = fmt.Sprintf("MCP · %s · %s", endpointName, title)
			}
		}

		s.evalCapture.EnqueueAutoCapture(interfaces.AIEvalCaptureRequest{
			TenantID:        ep.TenantID,
			RunType:         types.EvalRunTypeMCPCall,
			RunName:         runName,
			SourceSessionID: sourceSessionID,
			SourceMessageID: sourceMessageID,
			CreatedBy:       types.PrincipalMCPEndpoint + ":" + ep.ID,
			AgentID:         snap.agentID,
			AgentSnapshot:   snap.agentSnapshot,
			Query:           queryText,
			ActualAnswer:    actualAnswer,
			Status:          status,
			ErrorMessage:    errMsg,
			TraceID:         rootTrace.ID,
			DurationMs:      finalDuration,
			TTFTMs:          snap.ttftMs,
			TokenUsage:      snap.tokenUsage,
			RawSpansJSON:    spansJSON,
			StartedAt:       startedAt,
			FinishedAt:      finishedAt,
			Metadata: map[string]interface{}{
				"channel":           "mcp",
				"mcp_endpoint_id":   ep.ID,
				"mcp_endpoint_name": endpointName,
				"mcp_tool_name":     toolName,
			},
		})
	}
	return result, err
}

func summarizeMCPToolResult(result *mcp.CallToolResult, err error) (interface{}, bool, string) {
	if err != nil {
		return map[string]interface{}{"error": err.Error()}, true, err.Error()
	}
	if result == nil {
		return map[string]interface{}{"empty": true}, false, ""
	}
	texts := make([]string, 0, len(result.Content))
	imageCount := 0
	for _, block := range result.Content {
		switch b := block.(type) {
		case mcp.TextContent:
			texts = append(texts, b.Text)
		case *mcp.TextContent:
			if b != nil {
				texts = append(texts, b.Text)
			}
		case mcp.ImageContent:
			imageCount++
			texts = append(texts, fmt.Sprintf("[image %s, %d bytes]", b.MIMEType, len(b.Data)))
		case *mcp.ImageContent:
			if b != nil {
				imageCount++
				texts = append(texts, fmt.Sprintf("[image %s, %d bytes]", b.MIMEType, len(b.Data)))
			}
		}
	}
	joined := strings.Join(texts, "\n")
	if len([]rune(joined)) > 8000 {
		joined = langfuse.TruncateRunes(joined, 8000) + "... [truncated]"
	}
	summary := map[string]interface{}{
		"text":        joined,
		"is_error":    result.IsError,
		"image_count": imageCount,
	}
	if result.IsError {
		errMsg := strings.TrimSpace(joined)
		if errMsg == "" {
			errMsg = "mcp tool returned error"
		}
		return summary, true, errMsg
	}
	return summary, false, ""
}

func formatMCPToolQuery(toolName string, sanitizedArgs interface{}) string {
	b, err := json.Marshal(sanitizedArgs)
	if err != nil || string(b) == "null" || string(b) == "{}" {
		return fmt.Sprintf("[%s]", toolName)
	}
	return fmt.Sprintf("[%s] %s", toolName, langfuse.TruncateRunes(string(b), 400))
}

func formatMCPToolOutput(summary interface{}) string {
	if m, ok := summary.(map[string]interface{}); ok {
		if text, ok := m["text"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
		if errText, ok := m["error"].(string); ok && strings.TrimSpace(errText) != "" {
			return errText
		}
	}
	b, err := json.Marshal(summary)
	if err != nil {
		return ""
	}
	return langfuse.TruncateRunes(string(b), 8000)
}
