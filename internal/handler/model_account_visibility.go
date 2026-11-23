package handler

import (
	"errors"
	"net/http"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (h *PlatformManagementHandler) ModelAccountVisibility(c *gin.Context) {
	var model types.Model
	err := h.db.WithContext(c.Request.Context()).Select("account_visibility").First(&model, "id = ?", c.Param("id")).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = apperrors.NewNotFoundError("模型不存在")
	}
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": model.AccountVisibility})
}

func (h *PlatformManagementHandler) SetModelAccountVisibility(c *gin.Context) {
	var visibility types.ModelAccountVisibility
	if err := c.ShouldBindJSON(&visibility); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("无效的模型账号开放规则"))
		return
	}
	if err := visibility.Normalize(); err != nil {
		_ = c.Error(apperrors.NewBadRequestError(err.Error()))
		return
	}
	err := h.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var state types.PlatformModelDefaults
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&state, 1).Error; err != nil {
			return err
		}
		if len(visibility.UserIDs) > 0 {
			var count int64
			if err := tx.Model(&types.User{}).Where("id IN ? AND is_system_admin = ?", visibility.UserIDs, false).Count(&count).Error; err != nil {
				return err
			}
			if count != int64(len(visibility.UserIDs)) {
				return apperrors.NewBadRequestError("只能选择存在的普通账号")
			}
		}
		result := tx.Model(&types.Model{}).Where("id = ?", c.Param("id")).Update("account_visibility", visibility)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return apperrors.NewNotFoundError("模型不存在")
		}
		return nil
	})
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": visibility})
}
