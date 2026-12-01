package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/zloop"
	"github.com/stretchr/testify/require"
)

type recordingZloopQuery struct {
	interfaces.AgentService
	calls   [][3]string
	answer  string
	err     error
	onQuery func()
}

func (query *recordingZloopQuery) queryZloopBusiness(
	_ context.Context, sessionID, domain, question string,
) (string, error) {
	query.calls = append(query.calls, [3]string{sessionID, domain, question})
	if query.onQuery != nil {
		query.onQuery()
	}
	return query.answer, query.err
}

func TestZloopSelectedTurnReturnsTheRemoteAnswerWithoutAnEngine(t *testing.T) {
	const question = "上周按天成交量是多少？"
	for _, scenario := range []struct {
		name, answer, state string
		err                 error
		cancel              bool
		noAdapter           bool
	}{
		{name: "success", answer: "样例：6 台"},
		{name: "timeout", err: &zloop.Failure{Code: "UPSTREAM_TIMEOUT"}, state: types.MessageRunStateAnswerFailed},
		{
			name: "no access", answer: "partial answer",
			err: &zloop.Failure{Code: "BUSINESS_FORBIDDEN"}, state: types.MessageRunStateAnswerFailed,
		},
		{name: "cancelled", answer: "late answer", cancel: true, state: types.MessageRunStateStopped},
		{name: "missing adapter", noAdapter: true, state: types.MessageRunStateAnswerFailed},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			query := &recordingZloopQuery{answer: scenario.answer, err: scenario.err}
			if scenario.cancel {
				query.onQuery = cancel
			}
			sessions := &sessionService{agentService: query}
			if scenario.noAdapter {
				sessions.agentService = nil
			}
			bus := event.NewEventBus()
			var streamed string
			var call event.AgentToolCallData
			var results []event.AgentToolResultData
			var complete event.AgentCompleteData
			bus.On(event.EventAgentToolCall, func(_ context.Context, evt event.Event) error {
				call = evt.Data.(event.AgentToolCallData)
				require.Empty(t, query.calls, "announce the call before waiting for Zloop")
				return nil
			})
			bus.On(event.EventAgentToolResult, func(_ context.Context, evt event.Event) error {
				results = append(results, evt.Data.(event.AgentToolResultData))
				return nil
			})
			bus.On(event.EventAgentFinalAnswer, func(_ context.Context, evt event.Event) error {
				data := evt.Data.(event.AgentFinalAnswerData)
				streamed += data.Content
				require.True(t, data.Done)
				return nil
			})
			bus.On(event.EventAgentComplete, func(ctx context.Context, evt event.Event) error {
				require.NoError(t, ctx.Err(), "completion must be able to record a cancelled turn")
				complete = evt.Data.(event.AgentCompleteData)
				return nil
			})
			err := sessions.AgentQA(ctx, &types.QARequest{
				Session: &types.Session{ID: "chat"}, CustomAgent: &types.CustomAgent{}, Mode: types.RunModeAttended,
				AssistantMessageID: "message", Query: question, ZloopBusinessID: "163", TurnLeaseHeld: true,
			}, bus)
			if scenario.cancel {
				require.ErrorIs(t, err, context.Canceled)
			} else if scenario.state == types.MessageRunStateAnswerFailed {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			if scenario.noAdapter {
				require.Empty(t, query.calls)
			} else {
				require.Equal(t, [][3]string{{"chat", "163", question}}, query.calls)
			}
			expectedAnswer := scenario.answer
			if err != nil {
				expectedAnswer = ""
			}
			require.Equal(t, expectedAnswer, streamed)
			require.Equal(t, "message", complete.MessageID)
			require.Equal(t, expectedAnswer, complete.FinalAnswer)
			require.Equal(t, scenario.state, complete.RunState)
			steps, ok := complete.AgentSteps.([]types.AgentStep)
			require.True(t, ok, "completed turns must persist the Zloop call for history")
			require.Len(t, steps, 1)
			require.Len(t, steps[0].ToolCalls, 1)
			stored := steps[0].ToolCalls[0]
			require.Equal(t, stored.ID, call.ToolCallID)
			require.True(t, types.IsPipelineToolCallID(stored.ID), "this was not a tool call made by the model")
			require.Equal(t, tools.ToolZloop, stored.Name)
			require.Equal(t, map[string]any{"business_id": "163"}, stored.Args)
			require.Equal(t, stored.Args, call.Arguments)
			require.NotNil(t, stored.Result)
			require.Equal(t, err == nil, stored.Result.Success)
			require.Empty(t, stored.Result.Output, "the remote answer belongs to the final answer")
			if scenario.cancel {
				require.Empty(t, results)
				require.Empty(t, stored.Result.Error)
			} else {
				require.Len(t, results, 1)
				require.Equal(t, stored.ID, results[0].ToolCallID)
				require.Equal(t, stored.Result.Success, results[0].Success)
				require.Equal(t, stored.Result.Error, results[0].Error)
			}
		})
	}
}
