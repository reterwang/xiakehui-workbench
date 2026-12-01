package session

import (
	"context"
	"slices"
	"strings"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zloop"
)

func validateZloopBusinessRequest(
	ctx context.Context, request *CreateKnowledgeQARequest, agent *types.CustomAgent, session *types.Session,
) error {
	principal, authenticated := types.PrincipalFromContext(ctx)
	if !authenticated || principal.Type != types.PrincipalWebUser ||
		types.PrincipalAuthSourceFromContext(ctx) != types.AuthSourceWeb ||
		session.Kind != "" {
		return errors.NewForbiddenError("仅能在自己的网页会话中指定 Zloop 业务域")
	}
	if agent == nil || !agent.IsAgentMode() || agent.ID == types.BuiltinQuickAnswerID ||
		!slices.Contains(tools.AgentAllowedTools(agent), tools.ToolZloop) {
		return errors.NewForbiddenError("当前智能体未启用 Zloop")
	}
	if !zloop.ValidBusinessID(request.ZloopBusinessID) || strings.TrimSpace(request.Query) == "" {
		return errors.NewBadRequestError("指定 Zloop 业务域时，需要有效的业务域和问题正文")
	}
	scopedItems := len(request.Images) + len(request.AttachmentIDs) + len(request.AttachmentUploads) +
		len(request.MentionedItems) + len(request.ConversationLinks) + len(request.MCPServiceIDs) +
		len(request.SkillNames) + len(request.KnowledgeBaseIDs) + len(request.KnowledgeIDs) + len(request.TagIDs)
	if scopedItems != 0 || request.PageContext != nil || request.QuestionOrigin != nil {
		return errors.NewBadRequestError("指定 Zloop 业务域仅支持正文，请先移除附件和引用")
	}
	return nil
}
