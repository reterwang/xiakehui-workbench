package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
)

const zloopTaskStatus = "zloop_chat_task_status"

// ZloopRemoteTimeout reserves a window for analysis; individual HTTP calls stay short.
const ZloopRemoteTimeout = 15*time.Minute + 15*time.Second

// IsZloopRemoteCall identifies calls whose adapter owns a remote stream.
func IsZloopRemoteCall(raw string) bool {
	var args zloopCallArguments
	if json.Unmarshal([]byte(raw), &args) != nil {
		return false
	}
	return args.Name == "zloop_chat_remote" || args.Name == "zloop_chat_resume" || args.Name == zloopTaskStatus
}

type zloopRemoteTask struct {
	Kind      string `json:"kind"`
	ID        string `json:"task_id"`
	Status    string `json:"status"`
	Message   string `json:"message"`
	ErrorCode string `json:"error_code"`
}

func awaitZloopTask(
	ctx context.Context, data []byte, poll func(context.Context, json.RawMessage) ([]byte, error),
	progress func(string), interval time.Duration,
) (*types.ToolResult, error) {
	var task zloopRemoteTask
	if json.Unmarshal(data, &task) != nil || task.Kind != "zloop_remote_task" {
		return zloopResult(data, nil)
	}
	if task.ID == "" {
		return zloopToolFailure("INVALID_ADAPTER_RESPONSE"), nil
	}
	id := task.ID
	progress("正在通过 Zloop 取数，正在跟踪同一个远端任务。")
	for {
		switch task.Status {
		case "completed":
			progress("Zloop 取数完成。")
			return zloopResult(data, nil)
		case "waiting_input":
			progress("Zloop 等待你补充信息。")
			return zloopResult(data, nil)
		case "failed", "interrupted", "cancelled":
			result := zloopToolFailure(task.ErrorCode)
			result.Error = fmt.Sprintf("Zloop 任务 %s：%s 不要重复提交分析或自行取消；请检查或恢复原任务。", id, task.Message)
			result.Data = map[string]any{"zloop_task_id": id, "status": task.Status}
			return result, nil
		case "running":
		default:
			return zloopToolFailure("INVALID_ADAPTER_RESPONSE"), nil
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return &types.ToolResult{
				Error: "等待已结束，远端任务可能仍在运行。请查询原任务 " + id + "，不要重新提交。",
				Data:  map[string]any{"zloop_task_id": id},
			}, nil
		case <-timer.C:
		}
		args, _ := json.Marshal(map[string]string{"task_id": id})
		updated, err := poll(ctx, args)
		if err != nil {
			result, _ := zloopResult(nil, err)
			result.Error += "；远端任务可能仍在运行，请查询原任务 " + id + "，不要重新提交。"
			result.Data = map[string]any{"zloop_task_id": id}
			return result, nil
		}
		if json.Unmarshal(updated, &task) != nil || task.ID != id || task.Kind != "zloop_remote_task" {
			return zloopToolFailure("INVALID_ADAPTER_RESPONSE"), nil
		}
		data = updated
	}
}

func zloopProgress(ctx context.Context, meta *ToolExecContext, message string) {
	if meta == nil || meta.EventBus == nil {
		return
	}
	_ = meta.EventBus.Emit(ctx, event.Event{
		ID:   meta.ToolCallID + "-zloop-" + message,
		Type: event.EventAgentProgress, SessionID: meta.SessionID,
		Data: event.AgentProgressData{Content: message},
	})
}
