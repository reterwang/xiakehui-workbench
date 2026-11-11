package handler

import (
	"errors"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"net/http"
)

func (h *AuthHandler) SetAdminAccess(s *service.AdminAccessService) { h.adminAccess = s }
func (h *AuthHandler) adminInviteActor(c *gin.Context) (string, bool) {
	id, ok := types.UserIDFromContext(c.Request.Context())
	if !ok || !types.IsSystemAdminFromContext(c.Request.Context()) {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"message": "仅系统管理员可管理邀请码"})
		return "", false
	}
	user, err := h.userService.GetUserByID(c.Request.Context(), id)
	if err != nil || user == nil || !user.IsActive || !user.IsSystemAdmin {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"message": "仅系统管理员可管理邀请码"})
		return "", false
	}
	if h.adminAccess == nil {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"message": "管理员邀请服务不可用"})
		return "", false
	}
	c.Header("Cache-Control", "no-store")
	return id, true
}
func (h *AuthHandler) AdminInvitation(c *gin.Context)       { h.adminInvite(c, false) }
func (h *AuthHandler) RotateAdminInvitation(c *gin.Context) { h.adminInvite(c, true) }
func (h *AuthHandler) adminInvite(c *gin.Context, rotate bool) {
	actor, ok := h.adminInviteActor(c)
	if !ok {
		return
	}
	code, err := h.adminAccess.Invitation(c.Request.Context(), actor, rotate)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "邀请码读取失败"})
		return
	}
	if rotate {
		logger.Infof(c.Request.Context(), "System administrator invitation rotated by %s", actor)
	}
	c.JSON(http.StatusOK, gin.H{"code": code})
}
func (h *AuthHandler) AdminRegister(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if h.adminAccess == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "管理员邀请服务不可用"})
		return
	}
	var body struct {
		types.RegisterRequest
		InvitationCode string `json:"invitation_code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请填写完整注册信息和管理员邀请码"})
		return
	}
	if err := service.ValidatePasswordPolicy(body.Password, h.complexPasswordEnabled(c.Request.Context())); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	body.TenantProvisioning = h.resolveDefaultTenantMode(c.Request.Context())
	user, err := h.adminAccess.Register(c.Request.Context(), body.InvitationCode, &body.RegisterRequest)
	if err != nil {
		if errors.Is(err, service.ErrAdminInvite) {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "message": err.Error()})
		} else {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "管理员注册失败，请检查账号信息或稍后重试"})
		}
		return
	}
	logger.Infof(c.Request.Context(), "System administrator created through invitation: %s", user.ID)
	c.JSON(http.StatusCreated, types.RegisterResponse{Success: true, Message: "管理员注册成功", User: user})
}
