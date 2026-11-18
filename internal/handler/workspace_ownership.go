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
		RequestID       string `json:"request_id" binding:"omitempty,uuid"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewValidationError("请选择原所有者并填写接替账号的有效邮箱"))
		return
	}
	ctx := c.Request.Context()
	tenantID := types.MustTenantIDFromContext(ctx)
	var successor types.User
	if err := h.db.WithContext(ctx).Where("LOWER(email) = LOWER(?) AND is_active = ?", req.SuccessorEmail, true).First(&successor).Error; err != nil {
		c.Error(apperrors.NewNotFoundError("接替账号不存在、已停用或已删除"))
		return
	}
	if service.IsRootCopyUser(&successor) || successor.TenantID != tenantID {
		if h.rootCopy == nil {
			c.Error(apperrors.NewInternalServerError("空间复制服务未就绪"))
			return
		}
		job, err := h.rootCopy.Start(ctx, tenantID, req.PreviousOwnerID, req.SuccessorEmail, req.RequestID)
		if err == nil {
			mode := "transfer_and_copy"
			if service.IsRootCopyUser(&successor) {
				mode = "copy_to_root"
			}
			c.JSON(http.StatusAccepted, gin.H{"success": true, "mode": mode, "data": job, "total": job.Total()})
			return
		}
		workspaceOwnershipError(c, err)
		return
	}
	err := h.ownership.Transfer(ctx, tenantID, req.PreviousOwnerID, req.SuccessorEmail)
	if err == nil {
		c.JSON(http.StatusOK, gin.H{"success": true})
		return
	}
	workspaceOwnershipError(c, err)
}

func (h *PlatformManagementHandler) RootCopyStatus(c *gin.Context) {
	if h.rootCopy == nil {
		c.Error(apperrors.NewInternalServerError("空间复制服务未就绪"))
		return
	}
	job, err := h.rootCopy.Get(c.Request.Context(), types.MustTenantIDFromContext(c.Request.Context()), c.Param("copy_id"))
	if err != nil {
		workspaceOwnershipError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": job, "total": job.Total()})
}

func workspaceOwnershipError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrWorkspaceOwnershipForbidden):
		c.Error(apperrors.NewForbiddenError(err.Error()))
	case errors.Is(err, service.ErrWorkspaceOwnershipInvalid), errors.Is(err, service.ErrWorkspaceRootCopyRequired):
		c.Error(apperrors.NewValidationError(err.Error()))
	case errors.Is(err, service.ErrWorkspaceSuccessorMissing), errors.Is(err, gorm.ErrRecordNotFound):
		c.Error(apperrors.NewNotFoundError("空间或接替账号不存在、已停用或已删除"))
	case errors.Is(err, service.ErrWorkspaceCopyPending):
		c.Error(apperrors.NewConflictError(err.Error()))
	case errors.Is(err, service.ErrWorkspaceOwnershipConflict), errors.Is(err, service.ErrMembershipAlreadyExists), errors.Is(err, service.ErrLastOwner):
		c.Error(apperrors.NewConflictError("成员状态已变化，请刷新后重试"))
	default:
		c.Error(apperrors.NewInternalServerError("空间交接失败，请重试"))
	}
}
