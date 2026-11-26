package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Tencent/WeKnora/internal/types"
)

// PersonalSkillCreator only creates a personal definition; it grants no other management operation.
type PersonalSkillCreator interface {
	CreatePersonalSkill(context.Context, string, string) (*types.TenantSkillCatalogEntity, error)
}

type createPersonalSkillTool struct {
	BaseTool
	creator PersonalSkillCreator
}

// NewCreatePersonalSkillTool saves personal definitions without granting catalog management.
func NewCreatePersonalSkillTool(creator PersonalSkillCreator) types.Tool {
	return &createPersonalSkillTool{BaseTool: NewBaseTool(ToolCreatePersonalSkill,
		"Save a reusable personal skill only when the user explicitly asks to create or save one. "+
			"Supply a complete UTF-8 SKILL.md with YAML name and description, "+
			"when to use it, steps and output requirements. Use only the workflow the user provided or confirmed. "+
			"The service saves it for the current caller in the current workspace, including administrators. "+
			"This only saves text; it does not run scripts, share, install or bind the skill. "+
			"An existing name is never overwritten: ask for a different name. "+
			"Report success only after this tool succeeds.",
		json.RawMessage(`{
			"type": "object",
			"properties": {
				"skill_md": {
					"type": "string",
					"description": "Complete SKILL.md, including YAML frontmatter name and description `+
			`and reusable workflow instructions; maximum 65536 UTF-8 bytes."
				}
			},
			"required": ["skill_md"],
			"additionalProperties": false
		}`)), creator: creator}
}

func (t *createPersonalSkillTool) ApprovalDescription(_ context.Context, _ json.RawMessage) string {
	return "将本次整理的 SKILL.md 保存到你的「工具箱 → 技能管理 → 我创建的」。不会覆盖同名技能、共享或自动执行。请核对工具参数中的完整内容。"
}

func (t *createPersonalSkillTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	var params struct {
		SkillMD string `json:"skill_md"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return &types.ToolResult{Success: false, Error: "invalid skill_md argument"}, nil
	}
	meta, ok := ToolExecFromContext(ctx)
	if !ok || meta == nil || meta.SessionID == "" || meta.AssistantMessageID == "" ||
		meta.ToolCallID == "" || t.creator == nil {
		return &types.ToolResult{Success: false, Error: "创建个人技能需要有效的网页会话和工具调用记录"}, nil
	}
	key, _ := json.Marshal([]string{meta.SessionID, meta.AssistantMessageID, meta.ToolCallID})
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
		},
	}, nil
}
