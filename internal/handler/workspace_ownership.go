package handler

import (
	"errors"
	"net/http"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// TransferOwnership 仅挂载于平台管理员的目标空间路由，不接受原所有者的新角色参数。
func (h *PlatformManagementHandler) TransferOwnership(c *gin.Context) {
	var req struct {
		PreviousOwnerID string `json:"previous_owner_id" binding:"required,max=36"`
		SuccessorEmail  string `json:"successor_email" binding:"required,email,max=255"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("请选择原所有者并填写接替账号的有效邮箱"))
		return
	}
	err := h.ownership.Transfer(c.Request.Context(), types.MustTenantIDFromContext(c.Request.Context()), req.PreviousOwnerID, req.SuccessorEmail)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, gin.H{"success": true})
	case errors.Is(err, service.ErrWorkspaceOwnershipForbidden):
		c.Error(apperrors.NewForbiddenError(err.Error()))
	case errors.Is(err, service.ErrWorkspaceOwnershipInvalid):
		c.Error(apperrors.NewValidationError(err.Error()))
	case errors.Is(err, service.ErrWorkspaceSuccessorMissing), errors.Is(err, gorm.ErrRecordNotFound):
		c.Error(apperrors.NewNotFoundError("空间或接替账号不存在、已停用或已删除"))
	case errors.Is(err, service.ErrWorkspaceOwnershipConflict), errors.Is(err, service.ErrMembershipAlreadyExists), errors.Is(err, service.ErrLastOwner):
		c.Error(apperrors.NewConflictError("成员状态已变化，请刷新后重试"))
	default:
		c.Error(apperrors.NewInternalServerError("空间交接失败，请重试"))
	}
}
