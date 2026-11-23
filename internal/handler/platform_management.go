package handler

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PlatformManagementHandler 提供平台查询；资源操作复用原处理器，空间交接使用专用事务服务。
type PlatformManagementHandler struct {
	db        *gorm.DB
	ownership *service.WorkspaceOwnershipService
	rootCopy  *service.WorkspaceRootCopyService
}

func NewPlatformManagementHandlerWithRootCopy(db *gorm.DB, rootCopy *service.WorkspaceRootCopyService) *PlatformManagementHandler {
	h := NewPlatformManagementHandler(db)
	h.rootCopy = rootCopy
	return h
}

func NewPlatformManagementHandler(db *gorm.DB) *PlatformManagementHandler {
	return &PlatformManagementHandler{db: db, ownership: service.NewWorkspaceOwnershipService(db)}
}

func platformPage(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if size < 1 || size > 100 {
		size = 20
	}
	return page, size
}

func (h *PlatformManagementHandler) Tenants(c *gin.Context) {
	page, size := platformPage(c)
	q := h.db.WithContext(c.Request.Context()).Model(&types.Tenant{})
	if s := strings.TrimSpace(c.Query("q")); s != "" {
		q = q.Where("name LIKE ?", "%"+s+"%")
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		_ = c.Error(err)
		return
	}
	var rows []struct {
		ID     uint64 `json:"id"`
		Name   string `json:"name"`
		Status string `json:"status"`
	}
	if err := q.Select("id", "name", "status").Order("id ASC").Offset((page - 1) * size).Limit(size).Scan(&rows).Error; err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": rows, "total": total})
}

func (h *PlatformManagementHandler) Scope(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("tenant_id"), 10, 64)
	if err != nil || id == 0 {
		c.AbortWithStatusJSON(400, gin.H{"error": "无效空间"})
		return
	}
	var tenant types.Tenant
	if err := h.db.WithContext(c.Request.Context()).First(&tenant, id).Error; err != nil {
		c.AbortWithStatus(404)
		return
	}
	ctx := context.WithValue(c.Request.Context(), types.TenantIDContextKey, id)
	ctx = context.WithValue(ctx, types.TenantInfoContextKey, &tenant)
	ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleOwner)
	ctx = context.WithValue(ctx, types.SessionTenantIDContextKey, id)
	// Only this SystemAdmin-gated route grants target-tenant authority. Keep
	// the real user identity for ownership checks and audit attribution.
	caller := types.CallerFromContext(ctx)
	caller.TenantID, caller.Role = id, types.TenantRoleOwner
	ctx = types.WithCaller(ctx, caller)
	c.Request = c.Request.WithContext(ctx)
	c.Set(types.TenantIDContextKey.String(), id)
	c.Set(types.TenantInfoContextKey.String(), &tenant)
	c.Set(types.TenantRoleContextKey.String(), types.TenantRoleOwner)
	c.Next()
}

func (h *PlatformManagementHandler) Sessions(c *gin.Context) {
	page, size := platformPage(c)
	q := h.db.WithContext(c.Request.Context()).Model(&types.Session{})
	if raw := c.Query("tenant_id"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 {
			c.AbortWithStatus(400)
			return
		}
		q = q.Where("tenant_id = ?", id)
	}
	if id := c.Query("user_id"); id != "" {
		q = q.Where("user_id = ?", id)
	}
	if search := strings.TrimSpace(c.Query("q")); search != "" {
		q = q.Where("title LIKE ?", "%"+search+"%")
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		_ = c.Error(err)
		return
	}
	var rows []types.Session
	if err := q.Select("id", "tenant_id", "user_id", "title", "kind", "parent_session_id", "created_at", "updated_at").Order("updated_at DESC, id ASC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": rows, "total": total})
}

// ReadSession establishes a read capability for exactly one session. It never
// impersonates the owner, and is never installed on write/runtime routes.
func (h *PlatformManagementHandler) ReadSession(c *gin.Context) {
	var s types.Session
	id := c.Param("id")
	if id == "" {
		id = c.Param("session_id")
	}
	tenantID := types.MustTenantIDFromContext(c.Request.Context())
	if err := h.db.WithContext(c.Request.Context()).Select("id", "tenant_id", "user_id", "title", "kind", "parent_session_id", "created_at", "updated_at").Where("id = ? AND tenant_id = ?", id, tenantID).First(&s).Error; err != nil {
		c.AbortWithStatus(404)
		return
	}
	c.Set("platform_session", &s)
	c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), types.PlatformSessionReadContextKey, id))
	c.Next()
}

func (h *PlatformManagementHandler) Session(c *gin.Context) {
	s, _ := c.Get("platform_session")
	c.JSON(200, gin.H{"data": s, "read_only": true})
}

func (h *PlatformManagementHandler) Defaults(c *gin.Context) {
	ctx := c.Request.Context()
	db := h.db.WithContext(ctx)
	var state types.PlatformModelDefaults
	if err := db.First(&state, 1).Error; err != nil {
		_ = c.Error(err)
		return
	}
	if !types.IsSystemAdminFromContext(ctx) {
		settings := &state.Settings
		slots := []*string{&settings.ChatModelID, &settings.UtilityModelID, &settings.EmbeddingModelID,
			&settings.RerankModelID, &settings.VLMModelID, &settings.ASRModelID}
		var ids []string
		for _, slot := range slots {
			if *slot != "" {
				ids = append(ids, *slot)
			}
		}
		if len(ids) > 0 {
			var models []*types.Model
			if err := db.Select("id", "account_visibility").Where("id IN ?", ids).Find(&models).Error; err != nil {
				_ = c.Error(err)
				return
			}
			visible := make(map[string]bool, len(models))
			for _, model := range types.FilterAccountVisibleModels(ctx, models) {
				visible[model.ID] = true
			}
			for _, slot := range slots {
				if !visible[*slot] {
					*slot = ""
				}
			}
		}
	}
	c.JSON(200, gin.H{"success": true, "data": state.Settings})
}

func (h *PlatformManagementHandler) UpdateDefaults(c *gin.Context) {
	var settings types.DefaultSettings
	if err := c.ShouldBindJSON(&settings); err != nil {
		c.AbortWithStatus(400)
		return
	}
	settings.Normalize()
	err := h.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var state types.PlatformModelDefaults
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&state, 1).Error; err != nil {
			return err
		}
		slots := settings.ModelSlots()
		if settings.UtilityModelID != "" {
			slots["Utility"] = settings.UtilityModelID
		}
		for kind, id := range slots {
			if id == "" {
				continue
			}
			var m types.Model
			if err := tx.First(&m, "id = ?", id).Error; err != nil {
				return apperrors.NewBadRequestError("模型不存在")
			}
			if kind == "Utility" {
				kind = types.ModelTypeKnowledgeQA
			}
			if !m.Enabled || m.Status != types.ModelStatusActive || !m.SupportsType(kind) {
				return apperrors.NewBadRequestError("模型已停用或不支持此用途")
			}
		}
		return tx.Model(&state).Update("settings", settings).Error
	})
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(200, gin.H{"success": true, "data": settings})
}

func (h *PlatformManagementHandler) SetModelEnabled(c *gin.Context) {
	var body struct {
		Enabled *bool `json:"enabled" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.AbortWithStatus(400)
		return
	}
	err := h.db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var state types.PlatformModelDefaults
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&state, 1).Error; err != nil {
			return err
		}
		result := tx.Model(&types.Model{}).Where("id = ?", c.Param("id")).Update("enabled", *body.Enabled)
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
	c.JSON(200, gin.H{"success": true})
}

func (h *PlatformManagementHandler) Resources(c *gin.Context) {
	page, size := platformPage(c)
	var model any
	columns := "id, tenant_id, name, created_at, updated_at"
	switch c.Param("kind") {
	case "knowledge-bases":
		model = &types.KnowledgeBase{}
	case "agents":
		model = &types.CustomAgent{}
	case "members":
		model = &types.TenantMember{}
		columns = "tenant_members.id, tenant_members.tenant_id, tenant_members.user_id, tenant_members.role, tenant_members.status, users.username AS name, users.email"
	default:
		c.AbortWithStatus(404)
		return
	}
	q := h.db.WithContext(c.Request.Context()).Model(model)
	if c.Param("kind") == "members" {
		q = q.Joins("LEFT JOIN users ON users.id = tenant_members.user_id")
	}
	if raw := c.Query("tenant_id"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 {
			c.AbortWithStatus(400)
			return
		}
		if c.Param("kind") == "members" {
			q = q.Where("tenant_members.tenant_id = ?", id)
		} else {
			q = q.Where("tenant_id = ?", id)
		}
	}
	if search := strings.TrimSpace(c.Query("q")); search != "" {
		if c.Param("kind") == "members" {
			q = q.Where("users.username LIKE ? OR users.email LIKE ?", "%"+search+"%", "%"+search+"%")
		} else {
			q = q.Where("name LIKE ?", "%"+search+"%")
		}
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		_ = c.Error(err)
		return
	}
	var rows []map[string]any
	order := "tenant_id ASC, id ASC"
	if c.Param("kind") == "members" {
		order = "tenant_members.tenant_id ASC, tenant_members.id ASC"
	}
	if c.Param("kind") == "knowledge-bases" {
		var knowledgeBases []platformKnowledgeBaseRow
		if err := q.Select(columns + ", creator_id").Order(order).Offset((page - 1) * size).Limit(size).Find(&knowledgeBases).Error; err != nil {
			_ = c.Error(err)
			return
		}
		if err := h.populateKnowledgeBaseOwnership(c.Request.Context(), knowledgeBases); err != nil {
			_ = c.Error(err)
			return
		}
		c.JSON(200, gin.H{"data": knowledgeBases, "total": total})
		return
	}
	if err := q.Select(columns).Order(order).Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(200, gin.H{"data": rows, "total": total})
}
