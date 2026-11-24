package session

import (
	"net/http"
	"time"

	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// @Summary 查看本人会话的分享状态
// @Tags 会话
// @Produce json
// @Param id path string true "会话 ID"
// @Success 200 {object} sessionManagementResponse[types.SessionShareInfo]
// @Failure 403 {object} errors.AppError
// @Failure 404 {object} errors.AppError
// @Security Bearer
// @Router /sessions/{id}/share [get]
func (h *Handler) GetSessionShare(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	info, err := h.sessionService.GetSessionShare(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeSessionManagementError(c, err)
		return
	}
	c.JSON(http.StatusOK, sessionManagementResponse[*types.SessionShareInfo]{Success: true, Data: info})
}

// @Summary 为本人会话生成同空间只读快照链接
// @Tags 会话
// @Produce json
// @Param id path string true "会话 ID"
// @Success 200 {object} sessionManagementResponse[types.SessionShareInfo]
// @Failure 400 {object} errors.AppError
// @Failure 403 {object} errors.AppError
// @Failure 404 {object} errors.AppError
// @Security Bearer
// @Router /sessions/{id}/share [post]
func (h *Handler) CreateSessionShare(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	info, err := h.sessionService.CreateSessionShare(c.Request.Context(), c.Param("session_id"))
	if err != nil {
		writeSessionManagementError(c, err)
		return
	}
	c.JSON(http.StatusOK, sessionManagementResponse[*types.SessionShareInfo]{Success: true, Data: info})
}

// @Summary 停止分享本人会话，不影响原会话
// @Tags 会话
// @Param id path string true "会话 ID"
// @Success 200 {object} map[string]interface{}
// @Failure 403 {object} errors.AppError
// @Failure 404 {object} errors.AppError
// @Security Bearer
// @Router /sessions/{id}/share [delete]
func (h *Handler) RevokeSessionShare(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if err := h.sessionService.RevokeSessionShare(c.Request.Context(), c.Param("id")); err != nil {
		writeSessionManagementError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

type sharedConversation struct {
	types.SessionTranscript
	SharedAt time.Time `json:"shared_at"`
}

// @Summary 通过链接读取所属空间的会话文字快照
// @Tags 会话
// @Produce json
// @Param share_id path string true "分享 ID"
// @Success 200 {object} sessionManagementResponse[sharedConversation]
// @Failure 403 {object} errors.AppError
// @Failure 404 {object} errors.AppError
// @Security Bearer
// @Router /session-shares/{share_id} [get]
func (h *Handler) ReadSessionShare(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	id, err := uuid.Parse(c.Param("share_id"))
	if err != nil {
		c.Error(errors.NewNotFoundError("session share not found"))
		return
	}
	share, err := h.sessionService.ReadSessionShare(c.Request.Context(), id.String())
	if err != nil {
		writeSessionManagementError(c, err)
		return
	}
	c.JSON(http.StatusOK, sessionManagementResponse[sharedConversation]{Success: true, Data: sharedConversation{
		SessionTranscript: share.Snapshot,
		SharedAt:          share.CreatedAt,
	}})
}
