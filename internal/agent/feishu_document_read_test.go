package agent

import (
	"context"
	"encoding/json"
	"testing"

	agenttools "github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestFeishuReadLinks(t *testing.T) {
	const doc = "https://team.feishu.cn/docx/Doc123"
	const wiki = "https://team.feishu.cn/wiki/Wiki456"
	for _, tc := range []struct {
		query string
		links []string
	}{
		{"请帮我读取这个链接：" + doc + "?from=copy#heading。", []string{doc}},
		{"帮我总结[飞书文档](" + doc + ")", []string{doc}},
		{wiki + "\n可以读取吗？", []string{wiki}},
		{"对比" + wiki + " 和 " + doc + " 和 " + doc + "?from=copy", []string{wiki, doc}},
		{"Please read https://work.doubao.com/wiki/Node123.", []string{"https://work.doubao.com/wiki/Node123"}},
		{"如何读取飞书链接？示例 " + doc, nil},
		{"不要打开 " + doc, nil},
		{"读取 " + doc + "，然后发送给群里", nil},
		{"读一下 " + doc + " 再发给同事", nil},
		{"对比 " + doc + " 和 https://example.com/article", nil},
		{"更新 " + doc, nil},
		{doc, []string{doc}},
		{"  " + doc + "?from=from_copylink\n", []string{doc}},
		{"参考链接：" + doc, nil},
		{"读取 https://team.feishu.cn.example.com/docx/Doc123", nil},
		{"读取 https://evil@team.feishu.cn/docx/Doc123", nil},
		{"读取 https://team.feishu.cn:8443/docx/Doc123", nil},
		{"读取 https://team.feishu.cn/wiki/../Doc123", nil},
	} {
		t.Run(tc.query, func(t *testing.T) {
			require.Equal(t, tc.links, feishuReadLinks(tc.query))
		})
	}
}

type routedFeishuTool struct {
	*countingTool
	result types.ToolResult
	args   []json.RawMessage
}

func (tool *routedFeishuTool) Execute(_ context.Context, args json.RawMessage) (*types.ToolResult, error) {
	tool.args = append(tool.args, args)
	return &tool.result, nil
}

func TestExplicitFeishuReadUsesToolBeforeAnswer(t *testing.T) {
	const query = "https://team.feishu.cn/docx/Doc123?from=from_copylink"
	for _, tc := range []struct {
		name       string
		register   bool
		attended   bool
		result     types.ToolResult
		wantAnswer string
	}{
		{
			name: "success", register: true, attended: true,
			result:     types.ToolResult{Success: true, Output: "Synthetic Feishu content"},
			wantAnswer: "Recovered answer.",
		},
		{
			name: "authorization required", register: true, attended: true,
			result: types.ToolResult{Error: "飞书授权已失效，请到工具箱重新授权", Data: map[string]any{
				"connection_action": map[string]string{"type": "open_connection_card"},
			}},
			wantAnswer: "飞书授权已失效",
		},
		{
			name: "document denied", register: true, attended: true,
			result: types.ToolResult{Error: "飞书拒绝了目标资源的访问", Data: map[string]any{
				"feishu_permission": map[string]string{"kind": "resource_access"},
			}},
			wantAnswer: "飞书拒绝了目标资源的访问",
		},
		{name: "tool unavailable", attended: true, wantAnswer: "飞书 CLI 不可用"},
		{name: "unattended", register: true, wantAnswer: "本人登录的网页会话"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := &finalSynthesisChat{}
			engine := newTestEngine(t, model)
			runtime, parent := engineCollaboration(t)
			engine.SetCollaboration(parent)
			if tc.attended {
				engine.mode = types.RunModeAttended
			}
			engine.toolRegistry = agenttools.NewToolRegistry()
			shell := newCountingTool("shell_exec")
			engine.toolRegistry.RegisterTool(shell)
			feishu := &routedFeishuTool{countingTool: newCountingTool(agenttools.CallFeishuCLIName), result: tc.result}
			if tc.register {
				engine.toolRegistry.RegisterTool(feishu)
			}
			var finalAnswers, toolResults int
			engine.eventBus.On(event.EventAgentFinalAnswer, func(_ context.Context, input event.Event) error {
				if input.Data.(event.AgentFinalAnswerData).Done {
					finalAnswers++
				}
				return nil
			})
			engine.eventBus.On(event.EventAgentToolResult, func(_ context.Context, input event.Event) error {
				toolResults++
				require.Equal(t, tc.result.Data, input.Data.(event.AgentToolResultData).Data)
				return nil
			})
			state := &types.AgentState{}
			_, err := engine.executeLoop(t.Context(), state, query,
				[]chat.Message{{Role: "user", Content: query}}, engine.buildToolsForLLM(), "session", "message")
			require.NoError(t, err)
			require.True(t, state.IsComplete)
			require.Contains(t, state.FinalAnswer, tc.wantAnswer)
			group, err := runtime.Store.Read(t.Context(), parent.Scope)
			require.NoError(t, err)
			require.Equal(t, "completed", group.Status)
			require.Equal(t, 1, finalAnswers)
			require.Zero(t, shell.calls)
			require.Empty(t, model.mockChat.calls, "only the server can select the first tool")
			if tc.register && tc.attended {
				require.Len(t, feishu.args, 1)
				require.JSONEq(t, `{"command":["docs","+fetch"],"arguments":{"doc":"https://team.feishu.cn/docx/Doc123","doc-format":"markdown"}}`, string(feishu.args[0]))
				require.Equal(t, 1, toolResults)
				require.Len(t, state.RoundSteps, 1)
			} else {
				require.Empty(t, feishu.args)
				require.Zero(t, toolResults)
			}
			if tc.result.Success {
				require.Len(t, model.finals, 1)
				messages := model.finals[0]
				require.Equal(t, "tool", messages[len(messages)-1].Role)
				require.Contains(t, messages[len(messages)-1].Content, tc.result.Output)
			} else {
				require.Empty(t, model.finals, "a tool denial must reach the user without model reinterpretation")
			}
		})
	}
}
