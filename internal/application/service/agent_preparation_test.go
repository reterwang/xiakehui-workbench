package service

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/collaboration"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type preparationTestHistory struct{ interfaces.MessageRepository }

func (preparationTestHistory) GetLatestContextCheckpoint(context.Context, string) (*types.Message, error) {
	return nil, nil
}

func (preparationTestHistory) ListMessagesBySessionBeforeCursor(
	context.Context, string, time.Time, string, int,
) ([]*types.Message, error) {
	return nil, nil
}

type preparationTestMemory struct {
	interfaces.MemoryService
	entered chan struct{}
	release chan struct{}
}

func (m *preparationTestMemory) Recall(ctx context.Context, _ string) interfaces.MemoryRecall {
	select {
	case m.entered <- struct{}{}:
	case <-ctx.Done():
	}
	select {
	case <-m.release:
	case <-ctx.Done():
	}
	return interfaces.MemoryRecall{}
}

func newPreparationTestService(
	t *testing.T,
) (*sessionService, *AgentCollaboration, *preparationTestMemory, context.Context) {
	t.Helper()
	collab, _, _, ctx := collaborationService(t)
	memory := &preparationTestMemory{entered: make(chan struct{}, 2), release: make(chan struct{})}
	cfg := &config.Config{}
	svc := &sessionService{
		cfg:           cfg,
		agentService:  &agentService{cfg: cfg, collaboration: collab},
		memoryService: memory,
		messageRepo:   preparationTestHistory{},
		modelService: &stubModelService{
			chatModel: &fakeAgentChatModel{},
			modelsByID: map[string]*types.Model{
				"test-model": {ID: "test-model", TenantID: 7, Type: types.ModelTypeKnowledgeQA},
			},
		},
	}
	return svc, collab, memory, ctx
}

func startPreparationTestTurn(s *sessionService, ctx context.Context, id string) (<-chan error, <-chan event.AgentCompleteData) {
	bus := event.NewEventBus()
	complete := make(chan event.AgentCompleteData, 2)
	bus.On(event.EventAgentComplete, func(_ context.Context, evt event.Event) error {
		complete <- evt.Data.(event.AgentCompleteData)
		return nil
	})
	req := &types.QARequest{
		Session: &types.Session{ID: "parent", TenantID: 7, UserID: "u"},
		Query:   "same question", UserMessageID: id + "-user", AssistantMessageID: id, TurnLeaseHeld: true,
		CustomAgent: &types.CustomAgent{ID: "test-agent", TenantID: 7, Config: types.CustomAgentConfig{
			AgentMode: types.AgentModeSmartReasoning, ModelID: "test-model", AllowedTools: []string{},
			RetrieveKBOnlyWhenMentioned: true, WebSearchProviderID: "unused", MCPSelectionMode: "none",
		}},
	}
	done := make(chan error, 1)
	go func() { done <- s.AgentQA(ctx, req, bus) }()
	return done, complete
}

func awaitPreparationTestValue[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the turn")
		var zero T
		return zero
	}
}

func TestAgentQARenewsParentLeaseDuringPreparation(t *testing.T) {
	svc, collab, memory, ctx := newPreparationTestService(t)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	collab.Runtime.Lease = 450 * time.Millisecond
	startCollaborationTestRuntime(ctx, t, collab.Runtime)
	done, complete := startPreparationTestTurn(svc, ctx, "slow-preparation")
	awaitPreparationTestValue(t, memory.entered)

	scope := collaboration.Scope{TenantID: 7, UserID: "u", SessionID: "parent", ID: "slow-preparation"}
	g, err := collab.Runtime.Store.Read(ctx, scope)
	require.NoError(t, err)
	initialLease := g.ParentLease
	require.Eventually(t, func() bool {
		current, err := collab.Runtime.Store.Read(ctx, scope)
		return err == nil && current.Status == "active" && time.Now().After(initialLease) &&
			current.ParentLease.After(time.Now())
	}, 3*time.Second, 20*time.Millisecond)

	close(memory.release)
	require.NoError(t, awaitPreparationTestValue(t, done))
	require.Equal(t, "ok", awaitPreparationTestValue(t, complete).FinalAnswer)
	g, err = collab.Runtime.Store.Read(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, "completed", g.Status)
}

func TestAgentQAStopDuringPreparationAllowsImmediateRetry(t *testing.T) {
	svc, collab, memory, ctx := newPreparationTestService(t)
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	oldDone, oldComplete := startPreparationTestTurn(svc, runCtx, "stopped")
	awaitPreparationTestValue(t, memory.entered)

	require.NoError(t, collab.Stop(ctx, "parent", "stopped"))
	stop()
	newDone, newComplete := startPreparationTestTurn(svc, ctx, "retry")
	awaitPreparationTestValue(t, memory.entered)
	close(memory.release)

	require.ErrorIs(t, awaitPreparationTestValue(t, oldDone), context.Canceled)
	stopped := awaitPreparationTestValue(t, oldComplete)
	require.Equal(t, types.MessageRunStateStopped, stopped.RunState)
	require.Empty(t, stopped.FinalAnswer)
	require.NoError(t, awaitPreparationTestValue(t, newDone))
	require.Equal(t, "ok", awaitPreparationTestValue(t, newComplete).FinalAnswer)
}
