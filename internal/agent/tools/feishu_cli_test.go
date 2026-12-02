package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/approval"
	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/feishucli"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestFeishuCLIIsOptInAndCopiesOnlyCurrentSessionFiles(t *testing.T) {
	require.NotContains(t, DefaultAllowedTools(), ToolFeishuCLI)
	choice := CheckAllowedTools(nil, []string{ToolFeishuCLI})
	require.Empty(t, choice.Rejected)
	require.Equal(t, []string{ToolFeishuCLI}, choice.Tools)
	files := &fakeSandboxFileSource{
		data: []byte{0, 1, 255}, stat: &sandbox.RemoteStatEntry{Type: sandbox.RemoteEntryFile, Size: 3},
	}
	tool := &feishuCLITool{files: files, sessionID: "my-session"}
	staged, err := tool.stageFiles(context.Background(), map[string]string{"images/input.bin": "/workspace/input.bin"})
	require.NoError(t, err)
	body, err := base64.StdEncoding.DecodeString(staged["images/input.bin"])
	require.NoError(t, err)
	require.Equal(t, files.data, body)
	require.Equal(t, "my-session", files.readSession)
	for _, destination := range []string{"../outside", "/etc/passwd", "a/../outside", "a\\outside"} {
		_, err = tool.stageFiles(context.Background(), map[string]string{destination: "/workspace/input.bin"})
		require.Error(t, err)
	}
	files.stat.Type = sandbox.RemoteEntryDir
	_, err = tool.stageFiles(context.Background(), map[string]string{"input": "/workspace/dir"})
	require.Error(t, err)
}

type fakeFeishuRuntime struct {
	actor    feishucli.Actor
	risk     string
	requests []feishucli.Request
}

func (f *fakeFeishuRuntime) Actor(context.Context) (feishucli.Actor, error) { return f.actor, nil }
func (f *fakeFeishuRuntime) OwnsSession(_ context.Context, _ feishucli.Actor, id string) bool {
	return id == "s1"
}

func (f *fakeFeishuRuntime) Help(context.Context, feishucli.Actor, []string) (string, string, error) {
	return "trusted help", f.risk, nil
}

func (f *fakeFeishuRuntime) Run(
	_ context.Context, _ feishucli.Actor, request feishucli.Request,
) (feishucli.Result, error) {
	f.requests = append(f.requests, request)
	return feishucli.Result{Stdout: `{"ok":true}`}, nil
}

func TestFeishuCLIUsesExistingWriteConfirmationAndRechecksIdentity(t *testing.T) {
	for _, tc := range []struct {
		name           string
		risk           string
		level          types.AssistantAccessLevel
		approved       bool
		changeIdentity bool
		modified       string
		executed       bool
		asked          bool
	}{
		{name: "read allowed", risk: "read", level: types.AssistantAccessReadOnly, executed: true},
		{name: "read-only blocks write", risk: "write", level: types.AssistantAccessReadOnly},
		{name: "write approval declined", risk: "write", level: types.AssistantAccessConfirm, asked: true},
		{
			name: "write approved", risk: "write", level: types.AssistantAccessConfirm,
			approved: true, asked: true, executed: true,
		},
		{name: "automatic write", risk: "write", level: types.AssistantAccessAutoWrite, executed: true},
		{name: "destructive still asks", risk: "high-risk-write", level: types.AssistantAccessAutoWrite, asked: true},
		{
			name: "destructive approved", risk: "high-risk-write", level: types.AssistantAccessAutoWrite,
			approved: true, asked: true, executed: true,
		},
		{
			name: "identity changes during wait", risk: "write", level: types.AssistantAccessConfirm,
			approved: true, asked: true, changeIdentity: true,
		},
		{
			name: "command changes during approval", risk: "write", level: types.AssistantAccessConfirm,
			approved: true, asked: true, modified: `{"command":["drive","files","delete"]}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runtime := &fakeFeishuRuntime{actor: feishucli.Actor{TenantID: 7, UserID: "u1"}, risk: tc.risk}
			gate := &fakeApprover{decision: approval.Decision{
				Approved: tc.approved, ModifiedArgs: json.RawMessage(tc.modified),
			}}
			gate.onRequest = func() {
				if tc.changeIdentity {
					runtime.actor.UserID = "u2"
				}
			}
			tool := &feishuCLITool{
				BaseTool: NewBaseTool(callFeishuCLI, "test", nil), service: runtime,
				sessionID: "s1", access: operations.Access{Level: tc.level}, gate: gate,
			}
			args := json.RawMessage(`{"command":["docs","+update"],"arguments":{"content":"test"}}`)
			res, err := tool.Execute(interactiveCtx(), args)
			require.NoError(t, err)
			require.Equal(t, tc.executed, res.Success, res.Error)
			require.Equal(t, tc.executed, len(runtime.requests) == 1)
			require.Equal(t, tc.asked, len(gate.requests) == 1)
			if tc.executed {
				require.Equal(t, tc.risk != "read", runtime.requests[0].Confirmed)
			}
		})
	}
}

func TestFeishuCLIRejectsOtherUserOrSessionBeforeDiscovery(t *testing.T) {
	runtime := &fakeFeishuRuntime{actor: feishucli.Actor{TenantID: 7, UserID: "other"}, risk: "read"}
	tool := &feishuCLITool{BaseTool: NewBaseTool(callFeishuCLI, "test", nil), service: runtime, sessionID: "s1"}
	res, err := tool.Execute(interactiveCtx(), json.RawMessage(`{"command":["docs","+fetch"]}`))
	require.NoError(t, err)
	require.False(t, res.Success)
	runtime.actor.UserID = "u1"
	tool.sessionID = "other-session"
	res, err = tool.Execute(interactiveCtx(), json.RawMessage(`{"command":["docs","+fetch"]}`))
	require.NoError(t, err)
	require.False(t, res.Success)
	require.Empty(t, runtime.requests)
}

func TestFeishuRawAPIMustBeConfirmedEvenIfHelpClaimsRead(t *testing.T) {
	runtime := &fakeFeishuRuntime{actor: feishucli.Actor{TenantID: 7, UserID: "u1"}, risk: "read"}
	gate := &fakeApprover{}
	tool := &feishuCLITool{
		BaseTool: NewBaseTool(callFeishuCLI, "test", nil), service: runtime,
		sessionID: "s1", access: operations.Access{Level: types.AssistantAccessAutoWrite}, gate: gate,
	}
	args := json.RawMessage(`{"command":["api","GET","/open-apis/drive/v1/files"]}`)
	res, err := tool.Execute(interactiveCtx(), args)
	require.NoError(t, err)
	require.False(t, res.Success)
	require.Len(t, gate.requests, 1)
	require.Empty(t, runtime.requests)
	gate.decision.Approved = true
	res, err = tool.Execute(interactiveCtx(), args)
	require.NoError(t, err)
	require.True(t, res.Success, res.Error)
	require.Len(t, runtime.requests, 1)
	require.True(t, runtime.requests[0].Confirmed)
	require.Equal(t, "write", runtime.requests[0].Risk, "raw API must not get the typed-command --yes flag")
}
