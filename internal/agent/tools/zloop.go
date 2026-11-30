package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/approval"
	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zloop"
	"gorm.io/gorm"
)

const zloopDiscoverTool = "discover_zloop_tools"
const zloopCallTool = "call_zloop_tool"

type zloopTool struct {
	BaseTool
	client    *zloop.Client
	db        *gorm.DB
	sessionID string
	access    operations.Access
	gate      approval.BuiltinApproval
}

func RegisterZloop(ctx context.Context, registry *ToolRegistry, db *gorm.DB, sessionID string, access operations.Access, gate approval.BuiltinApproval) {
	if !types.RunModeFromContext(ctx).Attended() {
		return
	}
	client, err := zloop.Default()
	if err != nil || client == nil {
		return
	}
	actor, allowed := client.Actor(ctx, db)
	if !allowed || !zloop.OwnsSession(ctx, db, actor, sessionID) {
		return
	}
	tool := zloopTool{client: client, db: db, sessionID: sessionID, access: access, gate: gate}
	discover, call := tool, tool
	discover.BaseTool = NewBaseTool(zloopDiscoverTool,
		"Find Zloop business commands available with this employee's authorization (OA approvals, orders, payments, Workbench, etc.). Use query to search by keywords or CLI domain. Pass the exact tool name to get its input schema.",
		json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"},"name":{"type":"string"},"offset":{"type":"integer","minimum":0}},"additionalProperties":false}`))
	call.BaseTool = NewBaseTool(zloopCallTool,
		"Call a Zloop MCP tool discovered with discover_zloop_tools. Get its input schema first, then pass the exact name and the arguments object.",
		json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"},"arguments":{"type":"object"}},"required":["name","arguments"],"additionalProperties":false}`))
	registry.RegisterTool(&discover)
	registry.RegisterTool(&call)
}

func (tool *zloopTool) identity(ctx context.Context) (zloop.Actor, *ToolExecContext, bool) {
	meta, _ := ToolExecFromContext(ctx)
	actor, allowed := tool.client.Actor(ctx, tool.db)
	return actor, meta, allowed && tool.matchesInvocation(meta, actor) && zloop.OwnsSession(ctx, tool.db, actor, meta.SessionID)
}

func (tool *zloopTool) matchesInvocation(meta *ToolExecContext, actor zloop.Actor) bool {
	principal := types.Principal{Type: types.PrincipalWebUser, ID: actor.UserID}
	return meta.Attended() && meta.UserID == principal.StorageID() && meta.SessionID == tool.sessionID
}

type zloopCallArguments struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

func (tool *zloopTool) Execute(ctx context.Context, raw json.RawMessage) (*types.ToolResult, error) {
	actor, _, allowed := tool.identity(ctx)
	if !allowed {
		return zloopToolFailure("FORBIDDEN"), nil
	}
	session, err := tool.client.OpenToolSession(ctx, actor)
	if err != nil {
		return zloopResult(nil, err)
	}
	if tool.Name() == zloopDiscoverTool {
		return discoverZloop(session, raw)
	}
	var arguments zloopCallArguments
	if json.Unmarshal(raw, &arguments) != nil || arguments.Name == "" || len(arguments.Arguments) == 0 {
		return zloopToolFailure("INVALID_ARGUMENTS"), nil
	}
	definition, ok := session.Find(arguments.Name)
	if !ok {
		return zloopToolFailure("TOOL_FORBIDDEN"), nil
	}
	invocation := &zloopMCPInvocation{tool, definition, session, actor}
	if definition.Annotations.ReadOnly {
		return invocation.Execute(ctx, raw)
	}
	risk := operations.RiskWrite
	if definition.Annotations.Destructive {
		risk = operations.RiskDestructive
	}
	return NewConfirmedTool(invocation, risk, tool.access, tool.gate).Execute(ctx, raw)
}

func discoverZloop(session *zloop.ToolSession, raw json.RawMessage) (*types.ToolResult, error) {
	var arguments struct {
		Name   string `json:"name"`
		Query  string `json:"query"`
		Offset int    `json:"offset"`
	}
	if json.Unmarshal(raw, &arguments) != nil || arguments.Offset < 0 {
		return zloopToolFailure("INVALID_ARGUMENTS"), nil
	}
	if arguments.Name != "" {
		definition, ok := session.Find(arguments.Name)
		if !ok {
			return zloopToolFailure("TOOL_FORBIDDEN"), nil
		}
		return zloopResult(json.Marshal(definition))
	}
	query := strings.Fields(strings.ToLower(arguments.Query))
	matches := make([]zloop.Tool, 0)
	for _, definition := range session.Tools {
		text := strings.ToLower(strings.ReplaceAll(definition.Name, "_", " ") + " " + definition.Description)
		matched := true
		for _, term := range query {
			if !strings.Contains(text, term) {
				matched = false
				break
			}
		}
		if matched {
			definition.InputSchema = nil
			matches = append(matches, definition)
		}
	}
	start := min(arguments.Offset, len(matches))
	end := min(start+10, len(matches))
	return zloopResult(json.Marshal(map[string]any{
		"tools": matches[start:end], "total": len(matches), "next_offset": end, "has_more": end < len(matches),
	}))
}

type zloopMCPInvocation struct {
	*zloopTool
	definition zloop.Tool
	session    *zloop.ToolSession
	actor      zloop.Actor
}

func (invocation *zloopMCPInvocation) ApprovalDescription(context.Context, json.RawMessage) string {
	return "Zloop · " + invocation.definition.Description
}

func (invocation *zloopMCPInvocation) Execute(ctx context.Context, raw json.RawMessage) (*types.ToolResult, error) {
	actor, meta, allowed := invocation.identity(ctx)
	if !allowed || actor != invocation.actor {
		return zloopToolFailure("FORBIDDEN"), nil
	}
	var arguments zloopCallArguments
	if json.Unmarshal(raw, &arguments) != nil || arguments.Name != invocation.definition.Name {
		return zloopToolFailure("INVALID_ARGUMENTS"), nil
	}
	data, err := invocation.session.Call(ctx, meta.SessionID, meta.ToolCallID, arguments.Name, arguments.Arguments)
	if err != nil {
		return zloopResult(nil, err)
	}
	if !IsZloopRemoteCall(string(raw)) {
		return zloopResult(data, nil)
	}
	return awaitZloopTask(ctx, data, func(ctx context.Context, args json.RawMessage) ([]byte, error) {
		return invocation.session.Call(ctx, meta.SessionID, meta.ToolCallID, zloopTaskStatus, args)
	}, func(message string) { zloopProgress(ctx, meta, message) }, time.Second)
}

// OutputLimitChars keeps a bounded final answer intact after process logs are removed.
func (tool *zloopTool) OutputLimitChars(raw json.RawMessage) int {
	if tool.Name() == zloopCallTool && IsZloopRemoteCall(string(raw)) {
		return 1 << 20
	}
	return 0
}

func zloopResult(data []byte, err error) (*types.ToolResult, error) {
	if err == nil {
		return &types.ToolResult{Success: true, Output: string(data)}, nil
	}
	var failure *zloop.Failure
	if errors.As(err, &failure) {
		result := zloopToolFailure(failure.Code)
		if failure.Message != "" && len(failure.Message) <= 2048 &&
			failure.Code != "AUTH_REQUIRED" && failure.Code != "REAUTH_REQUIRED" {
			result.Error += "：" + failure.Message
		}
		return result, nil
	}
	return zloopToolFailure("ADAPTER_UNAVAILABLE"), nil
}

func zloopToolFailure(code string) *types.ToolResult {
	result := &types.ToolResult{Error: "Zloop 调用失败（" + code + "）"}
	if code == "AUTH_REQUIRED" || code == "REAUTH_REQUIRED" || code == "STALE_BINDING" || code == "BINDING_REVOKED" {
		result.Error = "请先打开[工具箱 → Zloop 连接](" + zloop.ConnectionPath + ")确认自己的授权，再重试。"
		result.Data = map[string]any{"connection_action": map[string]string{
			"type": "open_connection_card", "path": zloop.ConnectionPath,
		}}
	}
	return result
}
