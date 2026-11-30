package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zloop"
)

type zloopBusinessQueryer interface {
	queryZloopBusiness(context.Context, string, string, string) (string, error)
}

func (s *sessionService) runZloopBusinessQA(ctx context.Context, req *types.QARequest, bus *event.EventBus) error {
	queryer, ok := s.agentService.(zloopBusinessQueryer)
	if !ok {
		return zloopBusinessError(&zloop.Failure{Code: "ADAPTER_UNAVAILABLE"})
	}
	if !req.Mode.Attended() || !req.TurnLeaseHeld || req.Resume != nil || req.Session.Kind != "" {
		return zloopBusinessError(&zloop.Failure{Code: "FORBIDDEN"})
	}
	started := time.Now()
	callID := "zloop-business-" + req.AssistantMessageID
	if err := bus.Emit(ctx, event.Event{
		Type: event.EventAgentToolCall, SessionID: req.Session.ID,
		Data: event.AgentToolCallData{
			ToolCallID: callID, ToolName: tools.ToolZloop,
			Arguments: map[string]any{"business_id": req.ZloopBusinessID},
		},
	}); err != nil {
		return err
	}
	answer, err := queryer.queryZloopBusiness(ctx, req.Session.ID, req.ZloopBusinessID, req.Query)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	result := event.AgentToolResultData{
		ToolCallID: callID, ToolName: tools.ToolZloop, Success: err == nil,
		Duration: time.Since(started).Milliseconds(),
	}
	if err != nil {
		err = zloopBusinessError(err)
		result.Error = err.Error()
	}
	_ = bus.Emit(ctx, event.Event{Type: event.EventAgentToolResult, SessionID: req.Session.ID, Data: result})
	complete := event.AgentCompleteData{
		SessionID: req.Session.ID, MessageID: req.AssistantMessageID,
		FinalAnswer: answer, TotalDurationMs: time.Since(started).Milliseconds(),
	}
	if err != nil {
		complete.RunState = types.MessageRunStateAnswerFailed
	} else if emitErr := bus.Emit(ctx, event.Event{
		Type: event.EventAgentFinalAnswer, SessionID: req.Session.ID,
		Data: event.AgentFinalAnswerData{Content: answer, Done: true},
	}); emitErr != nil {
		return emitErr
	}
	completeErr := bus.Emit(ctx, event.Event{Type: event.EventAgentComplete, SessionID: req.Session.ID, Data: complete})
	if err == nil {
		err = completeErr
	}
	return err
}

func (s *agentService) queryZloopBusiness(ctx context.Context, sessionID, businessID, question string) (string, error) {
	client, err := zloop.Default()
	if err != nil || client == nil {
		return "", &zloop.Failure{Code: "ADAPTER_UNAVAILABLE"}
	}
	actor, allowed := client.Actor(ctx, s.db)
	if !allowed || !zloop.OwnsSession(ctx, s.db, actor, sessionID) {
		return "", &zloop.Failure{Code: "FORBIDDEN"}
	}
	return client.QueryBusiness(ctx, actor, sessionID, businessID, question)
}

func zloopBusinessError(err error) error {
	var failure *zloop.Failure
	if !errors.As(err, &failure) {
		return errors.New("查数失败，请先在 Zloop 确认远端任务状态")
	}
	switch failure.Code {
	case "AUTH_REQUIRED", "REAUTH_REQUIRED", "IDENTITY_MISMATCH", "STALE_BINDING", "BINDING_REVOKED":
		return errors.New("请在工具箱 → Zloop 连接中确认本人授权后再试")
	case "FORBIDDEN", "WORKSPACE_DISABLED":
		return errors.New("当前账号或工作区不允许使用 Zloop 查数")
	case "BUSINESS_FORBIDDEN":
		return errors.New("当前账号不能在所选 Zloop 业务域查数，请重新选择业务域")
	case "REMOTE_NEEDS_INPUT":
		return errors.New("远端会话需要补充信息，请在 Zloop 中查看并继续")
	case "REMOTE_ROUTE_MISMATCH":
		return errors.New("远端返回的业务域与所选不一致，工作台未采用结果，也没有重发")
	case "REMOTE_READBACK_UNAVAILABLE":
		return errors.New("远端任务已结束，但未能核对此轮答案。请在 Zloop 查看原文；工作台不会重发")
	case "REMOTE_BUSY":
		return errors.New("当前会话还有未结束的 Zloop 任务，请先查看原任务；本次没有发送新问题")
	case "UPSTREAM_TIMEOUT", "ADAPTER_UNAVAILABLE", "REMOTE_INCOMPLETE", "REMOTE_INTERRUPTED",
		"OUTPUT_TOO_LARGE", "UPSTREAM_OUTPUT_TOO_LARGE":
		return fmt.Errorf("未收到 Zloop 的完整结果（%s）。请先在 Zloop 查看远端状态，工作台不会自动重发", failure.Code)
	default:
		return fmt.Errorf("未收到 Zloop 的可用结果（%s），没有改用其他业务域", failure.Code)
	}
}
