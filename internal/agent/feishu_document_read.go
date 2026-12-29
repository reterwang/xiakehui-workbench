package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	agenttools "github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
)

const maxFeishuDocumentsPerRead = 3

var (
	feishuDocumentURL  = regexp.MustCompile(`(?i)https?://[^\s<>"'\x60\[\]()，。；！？、（）【】《》]+`)
	feishuDocumentPath = regexp.MustCompile(`^/(?:docx|docs|wiki)/[A-Za-z0-9_-]+/?$`)
	feishuReadRequest  = regexp.MustCompile(`(?i)^` +
		`(?:(?:请|你|帮我|给我|麻烦(?:你)?|可以|能否|能不能|能|直接|先|用飞书(?:\s*CLI)?)\s*)*` +
		`(?:读取|阅读|读一下|读一读|读下|读这|读$|看一下|看下|看看|查看|打开|总结|概括|提炼|梳理|对比|解析|提取|` +
		`(?:please\s+|can you\s+)*(?:read|fetch|open|summarize|summarise|compare|extract)\b)`)
	feishuReadFollowup = regexp.MustCompile(`^(?:这个|这份|这篇|这些|上面|下面|以上|以下)` +
		`[^。！？\n]{0,24}(?:能读取吗|能读吗|可以读取吗|能打开吗|能看吗)`)
	feishuMixedRequest = regexp.MustCompile(`(?i)(?:然后|之后|并且|同时|再|并|接着|后)\s*` +
		`(?:帮我|给我)?\s*(?:在飞书)?\s*(?:修改|编辑|更新|写入|创建|新建|删除|发给|发送|转发|分享|发布|上传|下载|同步|导入|` +
		`执行|搜索|检索|查询|生成文件|对照知识库)|` +
		`\b(?:then|and)\s+(?:edit|update|delete|send|share|publish|upload|download|create|search)\b|` +
		`(?:不要|不用|别|禁止|无需)\s*(?:打开|访问|读取|读|看)`)
)

// feishuReadLinks routes explicit document reads and standalone document links.
// Keep the document path intact for the CLI's Wiki resolution and drop share
// parameters before passing the URL to the tool.
func feishuReadLinks(query string) []string {
	const surrounding = " \t\r\n：:，,。；;！!？?、()[]<>"
	intent := strings.TrimSpace(strings.TrimLeft(feishuDocumentURL.ReplaceAllString(query, ""), surrounding))
	linkOnly := strings.Trim(intent, surrounding) == ""
	if (!linkOnly && !feishuReadRequest.MatchString(intent) && !feishuReadFollowup.MatchString(intent)) ||
		feishuMixedRequest.MatchString(intent) {
		return nil
	}
	var links []string
	seen := make(map[string]bool)
	for _, match := range feishuDocumentURL.FindAllString(query, -1) {
		link, err := url.Parse(strings.TrimRight(match, ".,;!?"))
		if err != nil || link.Scheme != "https" || link.User != nil || link.Port() != "" ||
			!feishuDocumentPath.MatchString(link.EscapedPath()) {
			return nil
		}
		host := strings.ToLower(link.Hostname())
		if host != "feishu.cn" && !strings.HasSuffix(host, ".feishu.cn") &&
			host != "doubao.com" && !strings.HasSuffix(host, ".doubao.com") {
			return nil
		}
		canonical := "https://" + host + strings.TrimSuffix(link.Path, "/")
		if !seen[canonical] {
			seen[canonical] = true
			links = append(links, canonical)
		}
	}
	return links
}

func (e *AgentEngine) readFeishuDocuments(
	ctx context.Context, state *types.AgentState, query string, messages []chat.Message,
	sessionID, messageID string, links []string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(links) > maxFeishuDocumentsPerRead {
		e.finishFeishuRead(ctx, state, sessionID, fmt.Sprintf("一次最多读取 %d 份飞书文档，请分批发送链接。", maxFeishuDocumentsPerRead))
		return nil
	}
	if !e.mode.Attended() {
		e.finishFeishuRead(ctx, state, sessionID, "请在本人登录的网页会话中使用「飞书 CLI」读取这份文档。")
		return nil
	}
	if e.toolRegistry == nil {
		e.finishFeishuRead(ctx, state, sessionID, "当前会话的飞书 CLI 不可用，请检查智能体的飞书工具设置。")
		return nil
	}
	if _, err := e.toolRegistry.GetTool(agenttools.CallFeishuCLIName); err != nil {
		e.finishFeishuRead(ctx, state, sessionID, "当前会话的飞书 CLI 不可用。请检查智能体的飞书工具设置，并确认当前会话属于本人。")
		return nil
	}

	response := &types.ChatResponse{FinishReason: "tool_calls"}
	for _, link := range links {
		args, _ := json.Marshal(map[string]any{
			"command":   []string{"docs", "+fetch"},
			"arguments": map[string]string{"doc": link, "doc-format": "markdown"},
		})
		response.ToolCalls = append(response.ToolCalls, types.LLMToolCall{
			ID: generateEventID("feishu-read"), Type: "function",
			Function: types.FunctionCall{Name: agenttools.CallFeishuCLIName, Arguments: string(args)},
		})
	}
	step := types.AgentStep{Iteration: state.CurrentRound, Timestamp: time.Now()}
	if e.runRoundTools(ctx, state, response, &step, sessionID, messageID) {
		return nil
	}
	state.RoundSteps = append(state.RoundSteps, step)
	state.CurrentRound++
	if err := ctx.Err(); err != nil {
		return err
	}

	successes := 0
	var failures []string
	for i, call := range step.ToolCalls {
		switch result := call.Result; {
		case result != nil && result.Success && strings.TrimSpace(result.Output) != "":
			successes++
		case result != nil && result.Error != "":
			failures = append(failures, fmt.Sprintf("文档 %d：%s", i+1, result.Error))
		default:
			failures = append(failures, fmt.Sprintf("文档 %d：飞书 CLI 未能读取正文。请查看工具返回的错误。", i+1))
		}
	}
	if successes == 0 {
		e.finishFeishuRead(ctx, state, sessionID, strings.Join(failures, "\n\n"))
		return nil
	}

	messages = e.appendToolResults(messages, step)
	e.drainSteerMessages(ctx, state, &messages, sessionID, messageID)
	if err := e.streamFinalAnswerToEventBus(ctx, query, state, sessionID, messages); err != nil {
		return err
	}
	state.IsComplete = true
	return nil
}

func (e *AgentEngine) finishFeishuRead(ctx context.Context, state *types.AgentState, sessionID, answer string) {
	state.FinalAnswer = answer
	state.IsComplete = true
	_ = e.eventBus.Emit(ctx, event.Event{
		ID: generateEventID("answer"), Type: event.EventAgentFinalAnswer, SessionID: sessionID,
		Data: event.AgentFinalAnswerData{Content: answer, Done: true},
	})
}
