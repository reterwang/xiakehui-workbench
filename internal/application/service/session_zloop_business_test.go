package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/zloop"
	"github.com/stretchr/testify/require"
)

type recordingZloopQuery struct {
	interfaces.AgentService
	calls  [][3]string
	answer string
	err    error
}

func (query *recordingZloopQuery) queryZloopBusiness(
	_ context.Context, sessionID, domain, question string,
) (string, error) {
	query.calls = append(query.calls, [3]string{sessionID, domain, question})
	return query.answer, query.err
}

func TestZloopSelectedTurnReturnsTheRemoteAnswerWithoutAnEngine(t *testing.T) {
	const question = "上周按天成交量是多少？"
	for _, scenario := range []struct {
		name, answer, state string
		err                 error
	}{
		{name: "success", answer: "样例：6 台"},
		{name: "timeout", err: &zloop.Failure{Code: "UPSTREAM_TIMEOUT"}, state: types.MessageRunStateAnswerFailed},
		{name: "no access", err: &zloop.Failure{Code: "BUSINESS_FORBIDDEN"}, state: types.MessageRunStateAnswerFailed},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			query := &recordingZloopQuery{answer: scenario.answer, err: scenario.err}
			sessions := &sessionService{agentService: query}
			bus := event.NewEventBus()
			var streamed string
			var complete event.AgentCompleteData
			bus.On(event.EventAgentFinalAnswer, func(_ context.Context, evt event.Event) error {
				data := evt.Data.(event.AgentFinalAnswerData)
				streamed += data.Content
				require.True(t, data.Done)
				return nil
			})
			bus.On(event.EventAgentComplete, func(_ context.Context, evt event.Event) error {
				complete = evt.Data.(event.AgentCompleteData)
				return nil
			})
			err := sessions.AgentQA(t.Context(), &types.QARequest{
				Session: &types.Session{ID: "chat"}, CustomAgent: &types.CustomAgent{}, Mode: types.RunModeAttended,
				AssistantMessageID: "message", Query: question, ZloopBusinessID: "163", TurnLeaseHeld: true,
			}, bus)
			if scenario.err != nil {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, [][3]string{{"chat", "163", question}}, query.calls)
			require.Equal(t, scenario.answer, streamed)
			require.Equal(t, "message", complete.MessageID)
			require.Equal(t, scenario.answer, complete.FinalAnswer)
			require.Equal(t, scenario.state, complete.RunState)
		})
	}
}
