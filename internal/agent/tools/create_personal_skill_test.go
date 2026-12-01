package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/approval"
	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

type personalSkillFake struct {
	calls int
	key   string
}

func (f *personalSkillFake) ManagePersonalSkill(
	_ context.Context, req types.PersonalSkillRequest, _ string,
) (*types.PersonalSkillResult, error) {
	f.calls++
	return &types.PersonalSkillResult{Status: req.Action, SkillID: req.SkillID}, nil
}

func TestPersonalSkillCombinedToolReadActionsDoNotGrantWriteAccess(t *testing.T) {
	creator := &personalSkillFake{}
	tool := NewConfirmedTool(NewCreatePersonalSkillTool(creator), operations.RiskWrite,
		operations.Access{Level: types.AssistantAccessReadOnly}, nil)
	ctx := WithToolExecContext(context.Background(), &ToolExecContext{
		SessionID: "session", AssistantMessageID: "message", ToolCallID: "call",
	})
	for _, action := range []string{"list", "read", "preview_update", "publish_update", "create", "unknown"} {
		args, err := json.Marshal(types.PersonalSkillRequest{Action: action, SkillID: "skill-id"})
		require.NoError(t, err)
		result, err := tool.Execute(ctx, args)
		require.NoError(t, err)
		require.Equal(t, action == "list" || action == "read", result.Success, action)
	}
	require.Equal(t, 2, creator.calls)
}

func (f *personalSkillFake) CreatePersonalSkill(
	_ context.Context, _, key string,
) (*types.TenantSkillCatalogEntity, error) {
	f.calls++
	f.key = key
	return &types.TenantSkillCatalogEntity{ID: "created", Name: "weekly-report", Revision: 1}, nil
}

func TestPersonalSkillToolUsesConfirmationAndStableCallIdentity(t *testing.T) {
	creator := &personalSkillFake{}
	tool := NewCreatePersonalSkillTool(creator)
	require.True(t, json.Valid(tool.Parameters()), "the model must receive a valid tool parameter schema")
	args := json.RawMessage(`{"skill_md":"content"}`)
	meta := &ToolExecContext{SessionID: "session", AssistantMessageID: "message", ToolCallID: "call"}
	ctx := WithToolExecContext(context.Background(), meta)
	readonly := NewConfirmedTool(tool, operations.RiskWrite,
		operations.Access{Level: types.AssistantAccessReadOnly}, nil)
	result, err := readonly.Execute(ctx, args)
	require.NoError(t, err)
	require.False(t, result.Success)
	require.Zero(t, creator.calls)
	confirm := NewConfirmedTool(tool, operations.RiskWrite, operations.Access{Level: types.AssistantAccessConfirm}, nil)
	result, err = confirm.Execute(ctx, args)
	require.NoError(t, err)
	require.False(t, result.Success)
	require.Zero(t, creator.calls)
	result, err = tool.Execute(ctx, args)
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Equal(t, `["session","message","call"]`, creator.key)
	require.Equal(t, "mine", result.Data["group"])
	result, err = tool.Execute(context.Background(), args)
	require.NoError(t, err)
	require.False(t, result.Success)
	require.Equal(t, 1, creator.calls)
	require.NotContains(t, DefaultAllowedTools(), ToolCreatePersonalSkill)
	require.Contains(t, EffectiveAllowedTools([]string{ToolCreatePersonalSkill}), ToolCreatePersonalSkill)
	for _, approved := range []bool{false, true} {
		gate := &fakeApprover{decision: approval.Decision{Approved: approved}}
		before := creator.calls
		interactive, _ := ToolExecFromContext(interactiveCtx())
		interactive.SessionID, interactive.AssistantMessageID, interactive.ToolCallID = "session", "message", "call"
		wrapped := NewConfirmedTool(tool, operations.RiskWrite,
			operations.Access{Level: types.AssistantAccessConfirm}, gate)
		result, err = wrapped.Execute(WithToolExecContext(context.Background(), interactive), args)
		require.NoError(t, err)
		require.Equal(t, approved, result.Success)
		if approved {
			require.Equal(t, before+1, creator.calls)
		} else {
			require.Equal(t, before, creator.calls)
		}
	}
}
