package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// KnowledgeProcessingHandler exposes knowledge-base-scoped processing history and recovery.
type KnowledgeProcessingHandler struct {
	processing *service.KnowledgeProcessingService
	knowledge  *KnowledgeHandler
	db         *gorm.DB
	cfg        *config.Config
}

// NewKnowledgeProcessingHandler reuses the existing knowledge access checks.
func NewKnowledgeProcessingHandler(s *service.KnowledgeProcessingService, k *KnowledgeHandler, db *gorm.DB,
	cfg *config.Config,
) *KnowledgeProcessingHandler {
	return &KnowledgeProcessingHandler{processing: s, knowledge: k, db: db, cfg: cfg}
}

// List returns processing tasks visible in the current knowledge base.
func (h *KnowledgeProcessingHandler) List(c *gin.Context) {
	_, kbID, tenant, _, err := h.knowledge.validateKnowledgeBaseAccess(c)
	if err != nil {
		_ = c.Error(err)
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	result, err := h.processing.List(c.Request.Context(), kbID, tenant, c.Query("state"), c.Query("query"), c.
		Query("batch"), page, size)
	if err != nil {
		_ = c.Error(errors.NewInternalServerError("读取处理任务失败"))
		return
	}
	canRetry := h.knowledge.validateProcessingWrite(c, kbID) == nil
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result, "can_retry": canRetry})
}

func (h *KnowledgeHandler) validateProcessingWrite(c *gin.Context, kbID string) error {
	if _, _, _, _, err := h.validateKnowledgeBaseWriteAccessWithKBID(c, kbID); err != nil {
		return err
	}
	return h.requireKBOwnershipOrAdmin(c, kbID)
}

// Retry reserves recoverable failed steps after validating every selected document.
func (h *KnowledgeProcessingHandler) Retry(c *gin.Context) {
	_, kbID, tenant, _, err := h.knowledge.validateKnowledgeBaseWriteAccessWithKBID(c, c.Param("id"))
	if err != nil {
		_ = c.Error(err)
		return
	}
	if err = h.knowledge.requireKBOwnershipOrAdmin(c, kbID); err != nil {
		_ = c.Error(err)
		return
	}
	var req struct {
		KnowledgeIDs []string `json:"knowledge_ids"`
		StepID       string   `json:"step_id"`
	}
	if c.ShouldBindJSON(&req) != nil || len(req.KnowledgeIDs) == 0 || len(req.KnowledgeIDs) > 50 {
		_ = c.Error(errors.NewBadRequestError("请选择1至50份文档"))
		return
	}
	ctx := context.WithValue(c.Request.Context(), types.TenantIDContextKey, tenant)
	// Preflight the entire selection before submitting any work.
	for _, id := range req.KnowledgeIDs {
		var count int64
		if e := h.db.WithContext(ctx).Model(&types.Knowledge{}).
			Where("id=? AND tenant_id=? AND knowledge_base_id=?", id, tenant, kbID).
			Count(&count).Error; e != nil || count != 1 {
			_ = c.Error(errors.NewNotFoundError("文档不在当前知识库内"))
			return
		}
	}
	results := []gin.H{}
	seen := map[string]bool{}
	for _, id := range req.KnowledgeIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		job, e := h.processing.RetryFailed(ctx, kbID, tenant, id, req.StepID)
		row := gin.H{"knowledge_id": id, "accepted": e == nil, "retry_id": job}
		if e != nil {
			row["error"] = "当前步骤无法重试，请刷新列表或查看处理过程"
		}
		results = append(results, row)
	}
	c.JSON(http.StatusAccepted, gin.H{"success": true, "data": results})
}

// SyncHistory projects only logs of this authorized knowledge base, without connector credentials.
func (h *KnowledgeProcessingHandler) SyncHistory(c *gin.Context) {
	_, kbID, tenant, _, err := h.knowledge.validateKnowledgeBaseAccess(c)
	if err != nil {
		_ = c.Error(err)
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	type syncRow struct {
		types.SyncLog
		Name string `json:"source_name"`
	}
	var rows []syncRow
	var total int64
	q := h.db.WithContext(c.Request.Context()).Table("sync_logs l").
		Joins("JOIN data_sources d ON d.id=l.data_source_id").
		Where("d.knowledge_base_id=? AND d.tenant_id=? AND d.deleted_at IS NULL AND l.tenant_id=?", kbID,
			tenant, tenant)
	if source := c.Query("source_id"); source != "" {
		q = q.Where("d.id=?", source)
	}
	if err = q.Count(&total).Error; err != nil {
		_ = c.Error(errors.NewInternalServerError("读取同步记录失败"))
		return
	}
	if err = q.Select("l.*, d.name").Order("l.started_at DESC, l.id ASC").Limit(20).Offset((page - 1) * 20).
		Scan(&rows).Error; err != nil {
		_ = c.Error(errors.NewInternalServerError("读取同步记录失败"))
		return
	}
	for i := range rows {
		rows[i].ErrorMessage = processingSyncError(rows[i].ErrorMessage)
		var result types.SyncResult
		if json.Unmarshal(rows[i].Result, &result) == nil {
			result.NextCursor = nil
			for j := range result.Errors {
				result.Errors[j].Message = processingSyncError(result.Errors[j].Message)
			}
			raw, _ := json.Marshal(result)
			rows[i].Result = types.JSON(raw)
		} else {
			rows[i].Result = nil
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows, "total": total, "page": page})
}

func processingSyncError(message string) string {
	if message == "" {
		return ""
	}
	return "部分文档同步失败，请到知识库设置的数据源同步日志查看详情"
}

// Keep service interfaces checked by the compiler as this handler evolves.
var _ interfaces.TaskHandler = (*service.KnowledgeProcessingService)(nil)
