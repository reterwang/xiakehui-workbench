package tools

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/zloop"
	"github.com/stretchr/testify/require"
)

func TestZloopRemoteWaitKeepsTaskAndFinalAnswer(t *testing.T) {
	running := []byte(`{"kind":"zloop_remote_task","task_id":"same-task","status":"running"}`)
	completed := []byte(`{"kind":"zloop_remote_task","task_id":"same-task","status":"completed","final_answer":"原始答案"}`)
	calls := 0
	var updates []string
	result, err := awaitZloopTask(t.Context(), running, func(_ context.Context, raw json.RawMessage) ([]byte, error) {
		require.JSONEq(t, `{"task_id":"same-task"}`, string(raw))
		calls++
		if calls == 1 {
			return running, nil
		}
		return completed, nil
	}, func(update string) { updates = append(updates, update) }, time.Millisecond)
	require.NoError(t, err)
	require.True(t, result.Success)
	require.JSONEq(t, string(completed), result.Output)
	require.Equal(t, 2, calls)
	require.Len(t, updates, 2)
}

func TestZloopRemoteWaitDoesNotResubmitAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	result, err := awaitZloopTask(ctx,
		[]byte(`{"kind":"zloop_remote_task","task_id":"same-task","status":"running"}`),
		func(context.Context, json.RawMessage) ([]byte, error) { t.Fatal("must not poll"); return nil, nil },
		func(string) {}, time.Second)
	require.NoError(t, err)
	require.False(t, result.Success)
	require.Contains(t, result.Error, "same-task")
	require.Contains(t, result.Error, "不要重新提交")
}

func TestZloopBusyHintReachesAgent(t *testing.T) {
	result, err := zloopResult(nil, &zloop.Failure{Code: "REMOTE_BUSY", Message: "请恢复现有任务"})
	require.NoError(t, err)
	require.Contains(t, result.Error, "请恢复现有任务")
}

func TestZloopRemoteWaitRejectsAnotherTaskAndPreservesPendingQuestion(t *testing.T) {
	running := []byte(`{"kind":"zloop_remote_task","task_id":"same-task","status":"running"}`)
	result, err := awaitZloopTask(t.Context(), running,
		func(context.Context, json.RawMessage) ([]byte, error) {
			return []byte(`{"kind":"zloop_remote_task","task_id":"other-task","status":"completed"}`), nil
		}, func(string) {}, time.Millisecond)
	require.NoError(t, err)
	require.False(t, result.Success)
	pending := []byte(`{"kind":"zloop_remote_task","task_id":"same-task","status":"waiting_input",` +
		`"pending_question":{"requestId":"ask"}}`)
	result, err = awaitZloopTask(t.Context(), pending, nil, func(string) {}, time.Second)
	require.NoError(t, err)
	require.True(t, result.Success)
	require.JSONEq(t, string(pending), result.Output)
}
