package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"reflect"
	"strings"

	"github.com/Tencent/WeKnora/internal/agent/approval"
	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/feishucli"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
)

const (
	discoverFeishuCLI = "discover_feishu_cli"
	// CallFeishuCLIName is the registered Feishu invocation tool.
	CallFeishuCLIName = "call_feishu_cli"
	callFeishuCLI     = CallFeishuCLIName
)

type feishuCLIRuntime interface {
	Actor(context.Context) (feishucli.Actor, error)
	OwnsSession(context.Context, feishucli.Actor, string) bool
	Help(context.Context, feishucli.Actor, []string) (string, string, error)
	Run(context.Context, feishucli.Actor, feishucli.Request) (feishucli.Result, error)
}

type feishuCLITool struct {
	BaseTool
	service   feishuCLIRuntime
	sessionID string
	access    operations.Access
	gate      approval.BuiltinApproval
	files     SandboxFileSource
}

// RegisterFeishuCLI registers personal business tools only for the caller's attended session.
func RegisterFeishuCLI(
	ctx context.Context, registry *ToolRegistry, service *feishucli.Service,
	sessionID string, access operations.Access, gate approval.BuiltinApproval,
) {
	if service == nil || !types.RunModeFromContext(ctx).Attended() {
		return
	}
	actor, err := service.Actor(ctx)
	if err != nil || !service.OwnsSession(ctx, actor, sessionID) {
		return
	}
	discover := &feishuCLITool{service: service, sessionID: sessionID, access: access, gate: gate}
	discover.BaseTool = NewBaseTool(discoverFeishuCLI,
		"Discover official Feishu/Lark CLI business capabilities using this caller's personal authorization. "+
			"This connection requests document scopes: Docs, Drive, Wiki, Sheets, Base, Slides and document media. "+
			"Other domains need separate existing consent; this connection page does not request their permissions. "+
			"With no command, list domains. Pass command segments to read exact help, "+
			"e.g. [\"docs\",\"+fetch\"] or [\"docs\",\"+update\"]. "+
			"Read version-matched skills with [\"skills\",\"read\",\"lark-doc\"] "+
			"and API schemas with [\"schema\",\"drive.file.list\"]. Discover help before calling. "+
			"The same personal Feishu connection is used by data sources.",
		json.RawMessage(`{"type":"object","properties":{
			"command":{"type":"array","items":{"type":"string"},"maxItems":5}
		},"additionalProperties":false}`))
	call := &feishuCLITool{service: service, sessionID: sessionID, access: access, gate: gate}
	call.BaseTool = NewBaseTool(callFeishuCLI,
		"Execute an official Feishu CLI business command after reading its help with discover_feishu_cli. "+
			"command contains only command segments, arguments maps long flag names WITHOUT -- to values; "+
			"structured values are serialized as JSON. For repeated flags use {\"repeat\":[\"value1\",\"value2\"]}. "+
			"Identity is always the current user's Feishu account; never supply as, profile, yes or credential flags. "+
			"Use raw api only when no typed command exists. "+
			"Files persist in a private Feishu workspace per user and workspace; use relative paths. "+
			"workspace_files copies session sandbox sources to Feishu-relative destinations before the command; "+
			"never generate base64. Generated files can be downloaded in Toolbox > My Feishu connection. "+
			"Feishu enforces the caller's resource permissions. The connection page requests document scopes only. "+
			"When the result includes feishu_permission, explain the displayed action and stop. "+
			"Never generate or relay authorization URLs yourself, or retry before the user returns. "+
			"For other domains do not promise that scanning this page grants them. "+
			"missing_scopes from a single API are alternatives (one of them), not an AND requirement. "+
			"Do not retry uncertain writes without checking the result.",
		json.RawMessage(`{"type":"object","properties":{
			"command":{"type":"array","minItems":2,"maxItems":5,"items":{"type":"string"}},
			"arguments":{"type":"object"},
			"workspace_files":{"type":"object","maxProperties":32,"additionalProperties":{"type":"string"}}
		},"required":["command"],"additionalProperties":false}`))
	registry.RegisterTool(discover)
	registry.RegisterTool(call)
}

// BindFeishuCLIFiles gives the tool access to this session's existing file interface.
func BindFeishuCLIFiles(registry *ToolRegistry, files SandboxFileSource) {
	if registered, err := registry.GetTool(callFeishuCLI); err == nil {
		if tool, ok := registered.(*feishuCLITool); ok {
			tool.files = files
		}
	}
}

func (t *feishuCLITool) identity(ctx context.Context) (feishucli.Actor, error) {
	actor, err := t.service.Actor(ctx)
	if err != nil {
		return actor, err
	}
	meta, _ := ToolExecFromContext(ctx)
	principal := types.Principal{Type: types.PrincipalWebUser, ID: actor.UserID}
	if !meta.Attended() || meta.UserID != principal.StorageID() || meta.SessionID != t.sessionID ||
		!t.service.OwnsSession(ctx, actor, t.sessionID) {
		return actor, errors.New("飞书工具仅允许当前用户在本人会话中调用")
	}
	return actor, nil
}

type feishuCLIArguments struct {
	Command        []string          `json:"command"`
	Arguments      map[string]any    `json:"arguments"`
	WorkspaceFiles map[string]string `json:"workspace_files"`
}

func (t *feishuCLITool) Execute(ctx context.Context, raw json.RawMessage) (*types.ToolResult, error) {
	actor, err := t.identity(ctx)
	if err != nil {
		return feishuCLIFailure(err), nil
	}
	var args feishuCLIArguments
	if json.Unmarshal(raw, &args) != nil {
		return feishuCLIFailure(errors.New("无效的飞书CLI参数")), nil
	}
	if t.Name() == discoverFeishuCLI && len(args.Command) == 0 {
		return &types.ToolResult{Success: true, Output: "飞书CLI业务域：docs 云文档，drive 云空间，wiki 知识库，" +
			"im 消息与群聊，calendar 日历，sheets 电子表格，base 多维表格，slides 幻灯片，task 任务，" +
			"approval 审批，mail 邮箱，contact 通讯录，vc 视频会议，minutes/note 妙记与纪要，" +
			"whiteboard 画板，markdown 原生Markdown，mindnotes 思维笔记，okr，attendance 考勤，" +
			"event 实时事件，apps 妙搭应用，application 应用自身管理。" +
			`用 command:["业务域"] 查看下级命令，再指定完整命令读取参数。` +
			`用 ["skills","list"] 查看内嵌官方技能。业务操作均以当前个人账号执行，权限不足不会切换机器人身份。`}, nil
	}
	help, risk, err := t.service.Help(ctx, actor, args.Command)
	if err != nil {
		return feishuCLIFailure(err), nil
	}
	if t.Name() == discoverFeishuCLI {
		return &types.ToolResult{Success: true, Output: help, Data: map[string]any{"risk": risk}}, nil
	}
	// Raw APIs have no reliable per-endpoint risk metadata; always use the confirmation gate.
	if args.Command[0] == "api" {
		risk = "write"
	}
	invocation := &feishuCLIInvocation{feishuCLITool: t, actor: actor, command: args.Command, risk: risk}
	if risk == "read" {
		return invocation.Execute(ctx, raw)
	}
	operationRisk := operations.RiskWrite
	if risk == "high-risk-write" || args.Command[0] == "api" {
		operationRisk = operations.RiskDestructive
	}
	return NewConfirmedTool(invocation, operationRisk, t.access, t.gate).Execute(ctx, raw)
}

type feishuCLIInvocation struct {
	*feishuCLITool
	actor   feishucli.Actor
	command []string
	risk    string
}

func (t *feishuCLIInvocation) ApprovalDescription(context.Context, json.RawMessage) string {
	return "飞书CLI · " + strings.Join(t.command, " ") + "（使用本人飞书账号）"
}

func (t *feishuCLIInvocation) Execute(ctx context.Context, raw json.RawMessage) (*types.ToolResult, error) {
	actor, err := t.identity(ctx)
	if err != nil || actor != t.actor {
		return feishuCLIFailure(errors.New("飞书调用身份已变化")), nil
	}
	var args feishuCLIArguments
	if json.Unmarshal(raw, &args) != nil || !reflect.DeepEqual(args.Command, t.command) {
		return feishuCLIFailure(errors.New("确认后的命令与原命令不一致，请重新发起")), nil
	}
	files, err := t.stageFiles(ctx, args.WorkspaceFiles)
	if err != nil {
		return feishuCLIFailure(err), nil
	}
	result, err := t.service.Run(ctx, actor, feishucli.Request{
		Mode: "call", Command: args.Command, Arguments: args.Arguments,
		Files: files, Confirmed: t.risk != "read", Risk: t.risk,
	})
	if err != nil {
		return feishuCLIFailure(err), nil
	}
	if result.Error != "" {
		return feishuCLIFailure(errors.New(result.Error)), nil
	}
	if result.Permission != nil {
		return feishuPermissionResult(result.Permission), nil
	}
	output := result.Stdout
	if result.ExitCode != 0 {
		output = result.Stderr
		if output == "" {
			output = result.Stdout
		}
	}
	if result.TimedOut || result.Truncated {
		return &types.ToolResult{Success: false, Error: "执行超时或输出超过限制，操作可能已执行；请先核对实际结果，缩小范围后再读取。", Output: output}, nil
	}
	return &types.ToolResult{
		Success: result.ExitCode == 0, Output: output,
		Data: map[string]any{"files": result.Files, "workspace": feishucli.ConnectionPath},
	}, nil
}

func (t *feishuCLITool) stageFiles(ctx context.Context, files map[string]string) (map[string]string, error) {
	if len(files) == 0 {
		return nil, nil
	}
	if len(files) > 32 || t.files == nil {
		return nil, errors.New("当前会话无法读取待上传文件")
	}
	layout, layoutErr := executeWorkspaceLayout(ctx, t.sessionID, t.files)
	if layoutErr != nil {
		return nil, errors.New("无法解析当前会话的文件读取范围")
	}
	ctx = sandbox.WithSessionFileOperation(ctx)
	result := map[string]string{}
	size := 0
	for destination, source := range files {
		if path.IsAbs(destination) || strings.ContainsAny(destination, "\\:") ||
			path.Clean(destination) != destination || strings.HasPrefix(destination, ".") {
			return nil, errors.New("目标必须是飞书工作目录内的相对路径")
		}
		source = resolveIn(layout, source)
		if _, allowed := inspectRoot(layout, source); !allowed {
			return nil, errors.New("源文件超出当前会话允许的读取范围")
		}
		stat, err := t.files.StatSessionFile(ctx, t.sessionID, source)
		if err != nil || stat == nil || stat.Type != sandbox.RemoteEntryFile || stat.Size < 0 ||
			stat.Size > int64((8<<20)-size) {
			return nil, errors.New("源文件不存在或超过8 MiB复制限额")
		}
		body, err := t.files.ReadSessionFile(ctx, t.sessionID, source)
		if err != nil {
			return nil, fmt.Errorf("无法读取本会话文件：%w", err)
		}
		size += len(body)
		if size > 8<<20 {
			return nil, errors.New("文件复制超过8 MiB")
		}
		result[destination] = base64.StdEncoding.EncodeToString(body)
	}
	return result, nil
}

func feishuCLIFailure(err error) *types.ToolResult {
	return &types.ToolResult{Success: false, Error: err.Error(), Data: map[string]any{
		"connection_action": map[string]string{"type": "open_connection_card", "path": feishucli.ConnectionPath},
	}}
}

func feishuPermissionResult(action *feishucli.PermissionAction) *types.ToolResult {
	var message string
	switch action.Kind {
	case "user_scope":
		message = "本次操作需补充飞书权限：" + action.Scope + "。请用户在对话中的授权卡片确认，确认后再继续。"
	case "app_scope":
		message = "飞书企业应用尚未开通所需权限。请应用管理员处理，个人补授权无法解决。"
	default:
		message = "飞书拒绝了目标资源的访问，请核对本人对该文档或文件夹的访问权限。"
	}
	return &types.ToolResult{Error: message, Data: map[string]any{"feishu_permission": action}}
}
