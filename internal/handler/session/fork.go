package session

import (
	"context"
	stderrors "errors"
	"net/http"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// sessionForker is the fork surface the handler needs. Declaring it here
// rather than depending on *service.SessionForkService keeps the handler
// testable with a stub.
type sessionForker interface {
	Fork(
		ctx context.Context,
		tenantID uint64,
		userID, sourceSessionID, messageID, title string,
	) (*service.ForkResult, error)
	InheritHistory(ctx context.Context, tenantID uint64, userID, sourceSessionID, title string) (*service.ForkResult, error)
}

// ForkSessionRequest is the fork endpoint's body.
type ForkSessionRequest struct {
	// MessageID is the message to branch at. A user message copies history
	// strictly before it (the client prefills that question). An assistant
	// message copies history through that answer so the branch continues after it.
	MessageID string `json:"message_id"`
	// InheritHistory selects the latest completed question and answer. It is mutually exclusive with MessageID.
	InheritHistory bool `json:"inherit_history"`
	// Title is optional. Empty falls back to the source title plus a suffix.
	Title string `json:"title"`
}

// ForkSession godoc
// @Summary      分叉会话
// @Description  指定 message_id 从该消息分叉，或设置 inherit_history 继承截至最近一轮完整问答的对话记录。两种参数互斥。
// @Tags         会话
// @Accept       json
// @Produce      json
// @Param        session_id  path      string              true  "源会话 ID"
// @Param        request     body      ForkSessionRequest  true  "分叉请求"
// @Success      200         {object}  map[string]interface{}  "新会话"
// @Failure      400         {object}  errors.AppError         "请求参数错误 / 分叉点角色不支持"
// @Failure      404         {object}  errors.AppError         "会话或消息不存在"
// @Failure      409         {object}  errors.AppError         "源会话正在生成中 / 没有完整问答"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /sessions/{session_id}/fork [post]
func (h *Handler) ForkSession(c *gin.Context) {
	ctx := c.Request.Context()

	sessionID := strings.TrimSpace(c.Param("session_id"))
	if sessionID == "" {
		sessionID = strings.TrimSpace(c.Param("id"))
	}
	if sessionID == "" {
		_ = c.Error(errors.NewBadRequestError("session ID is required"))
		return
	}

	var req ForkSessionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(errors.NewBadRequestError("invalid fork request"))
		return
	}
	messageID := strings.TrimSpace(req.MessageID)
	if (messageID != "") == req.InheritHistory {
		_ = c.Error(errors.NewBadRequestError("choose either message_id or inherit_history"))
		return
	}

	if h.forkService == nil {
		_ = c.Error(errors.NewBadRequestError("session fork is not available"))
		return
	}

	tenantID, _ := types.TenantIDFromContext(ctx)
	userID := types.SessionOwnerIDFromContext(ctx)

	title := strings.TrimSpace(req.Title)
	var result *service.ForkResult
	var err error
	if req.InheritHistory {
		result, err = h.forkService.InheritHistory(ctx, tenantID, userID, sessionID, title)
	} else {
		result, err = h.forkService.Fork(ctx, tenantID, userID, sessionID, messageID, title)
	}
	if err != nil {
		if stderrors.Is(err, service.ErrForkNoCompletedTurn) {
			c.JSON(http.StatusConflict, gin.H{
				"success": false,
				"error":   "source session has no completed question and answer",
				"code":    "FORK_NO_COMPLETED_TURN",
			})
			return
		}
		// A busy source is a retryable, user-actionable state, not a fault:
		// snapshotting would pause the sandbox and interrupt the running turn.
		if stderrors.Is(err, service.ErrForkSourceBusy) {
			c.JSON(http.StatusConflict, gin.H{
				"success": false,
				"error":   "source session has an active turn",
				"code":    "FORK_SOURCE_BUSY",
			})
			return
		}
		if stderrors.Is(err, service.ErrForkSessionNotFound) {
			_ = c.Error(errors.NewNotFoundError("session not found"))
			return
		}
		if stderrors.Is(err, service.ErrForkMessageNotFound) {
			_ = c.Error(errors.NewNotFoundError("message not found"))
			return
		}
		if stderrors.Is(err, service.ErrForkMessageNotUser) {
			_ = c.Error(errors.NewBadRequestError("fork point must be a user or assistant message"))
			return
		}
		logger.Errorf(ctx, "fork session %s failed: %v", sessionID, err)
		_ = c.Error(errors.NewInternalServerError("fork session failed"))
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}
