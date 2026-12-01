package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zloop"
	"github.com/stretchr/testify/require"
)

func TestZloopCopiesExactSessionFilesWithoutModelBase64(t *testing.T) {
	files := &fakeSandboxFileSource{
		data: []byte{0, 1, 255, 10},
		stat: &sandbox.RemoteStatEntry{Type: sandbox.RemoteEntryFile, Size: 4},
	}
	tool := &zloopTool{files: files}
	args := zloopCallArguments{
		Arguments:      json.RawMessage(`{"positionals":["skill_v5"]}`),
		WorkspaceFiles: map[string]string{"skill_v5/assets/data.bin": "/workspace/v5/assets/data.bin"},
	}
	raw, err := tool.stageWorkspaceFiles(context.Background(), "current-session", args)
	require.NoError(t, err)
	var prepared struct {
		Files map[string]string `json:"files"`
	}
	require.NoError(t, json.Unmarshal(raw, &prepared))
	body, err := base64.StdEncoding.DecodeString(prepared.Files["skill_v5/assets/data.bin"])
	require.NoError(t, err)
	require.Equal(t, files.data, body)
	require.Equal(t, "current-session", files.readSession)
	require.Equal(t, "/workspace/v5/assets/data.bin", files.readPath)
	for _, path := range []string{"../outside", "/workspace/v5/SKILL.md", "a/../outside", "a\\outside"} {
		args.WorkspaceFiles = map[string]string{path: "/workspace/file"}
		_, err := tool.stageWorkspaceFiles(context.Background(), "current-session", args)
		require.Error(t, err)
	}
	args.Arguments = json.RawMessage(`{"files":{"file":"YQ=="}}`)
	args.WorkspaceFiles = map[string]string{"file": "/workspace/file"}
	_, err = tool.stageWorkspaceFiles(context.Background(), "current-session", args)
	require.ErrorContains(t, err, "重复")
	args.Arguments = json.RawMessage(`{}`)
	files.stat.Type = sandbox.RemoteEntryDir
	_, err = tool.stageWorkspaceFiles(context.Background(), "current-session", args)
	require.ErrorContains(t, err, "普通文件")
	files.stat.Type, files.stat.Size = sandbox.RemoteEntryFile, 3<<20
	_, err = tool.stageWorkspaceFiles(context.Background(), "current-session", args)
	require.ErrorContains(t, err, "复制限额")
}

func TestZloopApprovalInvocationUsesWebPrincipalStorageID(t *testing.T) {
	actor := zloop.Actor{UserID: "pilot-user", WorkspaceID: 123}
	tool := &zloopTool{sessionID: "pilot-session"}
	owner := types.Principal{Type: types.PrincipalWebUser, ID: actor.UserID}
	otherUser := types.Principal{Type: types.PrincipalWebUser, ID: "other-user"}
	otherPrincipal := types.Principal{Type: types.PrincipalAPIExternalUser, ID: actor.UserID}
	valid := ToolExecContext{SessionID: tool.sessionID, UserID: owner.StorageID(), Mode: types.RunModeAttended}
	require.True(t, tool.matchesInvocation(&valid, actor))

	for _, differentID := range []string{actor.UserID, otherUser.StorageID(), otherPrincipal.StorageID(), ""} {
		invalid := valid
		invalid.UserID = differentID
		require.False(t, tool.matchesInvocation(&invalid, actor))
	}
	otherSession := valid
	otherSession.SessionID = "other-session"
	require.False(t, tool.matchesInvocation(&otherSession, actor))
	unattended := valid
	unattended.Mode = types.RunModeUnattended
	require.False(t, tool.matchesInvocation(&unattended, actor))
	require.False(t, tool.matchesInvocation(nil, actor))
}

func TestZloopOptInIsAnIndependentToolChoice(t *testing.T) {
	require.NotContains(t, DefaultAllowedTools(), ToolZloop)
	choice := CheckAllowedTools(nil, []string{ToolZloop})
	require.Equal(t, []string{ToolZloop}, choice.Tools)
	require.Empty(t, choice.Rejected)
}
