package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/types"
)

// PersonalSkillCreator retains the existing create contract for older callers.
type PersonalSkillCreator interface {
	CreatePersonalSkill(context.Context, string, string) (*types.TenantSkillCatalogEntity, error)
}

type personalSkillManager interface {
	ManagePersonalSkill(context.Context, types.PersonalSkillRequest, string) (*types.PersonalSkillResult, error)
}

type createPersonalSkillTool struct {
	BaseTool
	creator PersonalSkillCreator
}

// NewCreatePersonalSkillTool exposes creation and authorized platform revision operations.
func NewCreatePersonalSkillTool(creator PersonalSkillCreator) types.Tool {
	return &createPersonalSkillTool{BaseTool: NewBaseTool(ToolCreatePersonalSkill,
		"Create and update Skills in this knowledge platform's toolbox for the current logged-in user. "+
			"Use list to find a manageable skill by keyword, then read its stable skill_id, raw files and revision. "+
			"For a new skill use create (the default) with a complete UTF-8 skill_md "+
			"containing YAML name and description. "+
			"For an existing skill use preview_update with skill_id, the base_revision returned by read, "+
			"and skill_md and/or files (relative paths to complete UTF-8 replacement text). "+
			"Unchanged files are preserved. Preview only saves a draft. "+
			"Use publish_update with that skill_id and preview_id to publish the requested changes. "+
			"Never create a same-name copy as an update. Use only user-provided or confirmed requirements. "+
			"This tool does not execute, share or install skills, and does not publish to external Zloop Skill Forge. "+
			"For platform updates use this tool instead of shell_exec or Skill Forge. "+
			"Report the exact returned status; claim publication only when status=published and verified=true.",
		json.RawMessage(`{
			"type": "object",
			"properties": {
				"action": {"type":"string","enum":["create","list","read","preview_update","publish_update"],
					"description":"Defaults to create for compatibility."},
				"skill_id": {"type":"string",
					"description":"Exact platform catalog ID returned by list; required for read/update."},
				"base_revision": {"type":"integer","minimum":1,
					"description":"Current revision returned by read; required for preview_update."},
				"preview_id": {"type":"string",
					"description":"Draft ID returned by preview_update; required for publish_update."},
				"path": {"type":"string","description":"Skill-relative text file for read; defaults to SKILL.md."},
				"keyword": {"type":"string","maxLength":100,"description":"Skill name filter for list."},
				"files": {"type":"object","maxProperties":64,"additionalProperties":{"type":"string"},
					"description":"Changed UTF-8 text files keyed by skill-relative path; other files are retained."},
				"skill_md": {
					"type": "string",
					"description": "Complete SKILL.md, including YAML frontmatter name and description `+
			`and reusable workflow instructions; maximum 65536 UTF-8 bytes."
				}
			},
			"additionalProperties": false
		}`)), creator: creator}
}

func (t *createPersonalSkillTool) ApprovalDescription(_ context.Context, raw json.RawMessage) string {
	var req types.PersonalSkillRequest
	_ = json.Unmarshal(raw, &req)
	switch req.Action {
	case "preview_update":
		return fmt.Sprintf("为技能 %s 准备更新草稿，基线修订 %d；保留未修改文件，当前生效版本不变。请核对修改内容。", req.SkillID, req.BaseRevision)
	case "publish_update":
		return fmt.Sprintf("将技能 %s 的草稿 %s 发布为新版本；保留历史版本供查看和回滚。", req.SkillID, req.PreviewID)
	default:
		return "将本次整理的 SKILL.md 保存到你的「工具箱 → 技能管理 → 我创建的」。同名技能需显式更新，不自动覆盖。请核对完整内容。"
	}
}

// Read actions remain available under the conversation's existing access rules.
func (t *createPersonalSkillTool) OperationRisk(raw json.RawMessage) operations.Risk {
	var req types.PersonalSkillRequest
	if json.Unmarshal(raw, &req) == nil && (req.Action == "list" || req.Action == "read") {
		return operations.RiskRead
	}
	return operations.RiskWrite
}

func (t *createPersonalSkillTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	var params types.PersonalSkillRequest
	decoder := json.NewDecoder(strings.NewReader(string(args)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&params); err != nil {
		return &types.ToolResult{Success: false, Error: "无效的 Skill 工具参数"}, nil
	}
	meta, ok := ToolExecFromContext(ctx)
	if !ok || meta == nil || meta.SessionID == "" || meta.AssistantMessageID == "" ||
		meta.ToolCallID == "" || t.creator == nil {
		return &types.ToolResult{Success: false, Error: "创建个人技能需要有效的网页会话和工具调用记录"}, nil
	}
	key, _ := json.Marshal([]string{meta.SessionID, meta.AssistantMessageID, meta.ToolCallID})
	if params.Action != "" && params.Action != "create" {
		manager, ok := t.creator.(personalSkillManager)
		if !ok {
			return &types.ToolResult{Success: false, Error: "Skill 版本管理暂不可用"}, nil
		}
		result, err := manager.ManagePersonalSkill(ctx, params, string(key))
		if err != nil {
			return &types.ToolResult{Success: false, Error: err.Error()}, nil
		}
		body, err := json.Marshal(result)
		if err != nil {
			return nil, err
		}
		return &types.ToolResult{Success: true, Output: string(body), Data: map[string]any{
			"status": result.Status, "verified": result.Verified, "skill_id": result.SkillID,
			"revision": result.Revision, "preview_id": result.PreviewID, "url": "/platform/toolbox/skills",
		}}, nil
	}
	if params.SkillID != "" || params.BaseRevision != 0 || params.PreviewID != "" || len(params.Files) != 0 {
		return &types.ToolResult{Success: false, Error: "更新已有技能请使用 preview_update，不能通过 create 覆盖"}, nil
	}
	cat, err := t.creator.CreatePersonalSkill(ctx, params.SkillMD, string(key))
	if err != nil {
		return &types.ToolResult{Success: false, Error: err.Error()}, nil
	}
	url := "/platform/toolbox/skills"
	return &types.ToolResult{
		Success: true,
		Output:  fmt.Sprintf("已保存个人技能「%s」。可在「工具箱 → 技能管理 → 我创建的」查看；尚未绑定智能体或执行。", cat.Name),
		Data: map[string]any{
			"id": cat.ID, "name": cat.Name, "revision": cat.Revision, "group": "mine", "url": url,
			"status": "created", "target": "knowledge_platform", "verified": true,
		},
	}, nil
}
