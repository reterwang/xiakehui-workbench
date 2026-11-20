package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zloop"
	"gorm.io/gorm"
)

type zloopApprovals struct {
	BaseTool
	client    *zloop.Client
	db        *gorm.DB
	sessionID string
}

func RegisterZloop(ctx context.Context, registry *ToolRegistry, db *gorm.DB, sessionID, mcpMode string) {
	if !types.RunModeFromContext(ctx).Attended() || (mcpMode != "" && mcpMode != "all") {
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
	registry.RegisterTool(&zloopApprovals{
		BaseTool: NewBaseTool(zloop.ApprovalTool,
			"通过员工本人的 Zloop 授权只读查询当前对话所有者的普通 OA 待办。仅在员工询问本人的待办时使用。",
			json.RawMessage(`{"type":"object","properties":{"page_num":{"type":"integer","minimum":1,"maximum":100},"page_size":{"type":"integer","minimum":1,"maximum":5}},"additionalProperties":false}`)),
		client: client, db: db, sessionID: sessionID,
	})
}

func (tool *zloopApprovals) Execute(ctx context.Context, raw json.RawMessage) (*types.ToolResult, error) {
	meta, _ := ToolExecFromContext(ctx)
	actor, allowed := tool.client.Actor(ctx, tool.db)
	if !allowed || !tool.matchesInvocation(meta, actor) ||
		!zloop.OwnsSession(ctx, tool.db, actor, meta.SessionID) {
		return zloopToolFailure("FORBIDDEN"), nil
	}
	arguments, err := zloopArguments(raw)
	if err != nil {
		return zloopToolFailure("INVALID_ARGUMENTS"), nil
	}
	data, err := tool.client.PendingApprovals(ctx, actor, meta.SessionID, meta.ToolCallID, arguments)
	if err != nil {
		var failure *zloop.Failure
		if errors.As(err, &failure) {
			return zloopToolFailure(failure.Code), nil
		}
		return zloopToolFailure("ADAPTER_UNAVAILABLE"), nil
	}
	return &types.ToolResult{Success: true, Output: string(data)}, nil
}

func (tool *zloopApprovals) matchesInvocation(meta *ToolExecContext, actor zloop.Actor) bool {
	principal := types.Principal{Type: types.PrincipalWebUser, ID: actor.UserID}
	return meta.Attended() && meta.UserID == principal.StorageID() && meta.SessionID == tool.sessionID
}

func zloopArguments(raw json.RawMessage) (zloop.ApprovalArguments, error) {
	arguments := zloop.ApprovalArguments{PageNum: 1, PageSize: 5}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return arguments, fmt.Errorf("invalid OA arguments")
	}
	for name, value := range fields {
		var number *int
		if json.Unmarshal(value, &number) != nil || number == nil {
			return arguments, fmt.Errorf("invalid OA argument")
		}
		switch name {
		case "page_num":
			arguments.PageNum = *number
		case "page_size":
			arguments.PageSize = *number
		default:
			return arguments, fmt.Errorf("unsupported OA argument")
		}
	}
	return arguments, nil
}

func zloopToolFailure(code string) *types.ToolResult {
	result := &types.ToolResult{Error: "Zloop OA 查询失败（" + code + "）"}
	if code == "AUTH_REQUIRED" || code == "REAUTH_REQUIRED" || code == "STALE_BINDING" {
		result.Error = "请先打开[工具箱 → Zloop 连接](" + zloop.ConnectionPath + ")确认自己的授权，再重试查询。"
		result.Data = map[string]any{"connection_action": map[string]string{
			"type": "open_connection_card", "path": zloop.ConnectionPath,
		}}
	}
	return result
}
