package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// Any authenticated member of the owning workspace may review, including a
// Viewer or the author. Organization shares and machine principals do not
// grant membership of the owning workspace.
func (h *WikiPageHandler) reviewMember(c *gin.Context) (string, bool) {
	kbID, _, err := h.validateWikiKB(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return "", false
	}
	ctx := c.Request.Context()
	kb, err := h.kbService.GetKnowledgeBaseByID(ctx, kbID)
	if err != nil || !h.canReviewWiki(ctx, kb) {
		c.JSON(http.StatusForbidden, gin.H{"error": "仅知识库所属空间成员可查看待审修订并审核"})
		return "", false
	}
	return kbID, true
}

func (h *WikiPageHandler) canReviewWiki(ctx context.Context, kb *types.KnowledgeBase) bool {
	caller := types.CallerFromContext(ctx)
	principal, _ := types.PrincipalFromContext(ctx)
	if kb == nil || caller.UserID == "" || caller.TenantID != kb.TenantID || principal.Type != types.PrincipalWebUser || principal.ActingVia != "" || principal.ID != caller.UserID || h.memberRepo == nil {
		return false
	}
	member, err := h.memberRepo.Get(ctx, caller.UserID, kb.TenantID)
	return err == nil && member != nil && member.Status == types.TenantMemberStatusActive
}

func (h *WikiPageHandler) ListWikiChanges(c *gin.Context) {
	kbID, ok := h.reviewMember(c)
	if !ok {
		return
	}
	state := c.Query("state")
	if state != "" && state != "pending" && state != "rejected" && state != "approved" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效审核状态"})
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "30"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	result, err := h.wikiService.(interfaces.WikiReviewService).ListWikiChanges(c.Request.Context(), kbID, state, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *WikiPageHandler) ReviewWikiRevision(c *gin.Context) {
	kbID, ok := h.reviewMember(c)
	if !ok {
		return
	}
	var req types.WikiReviewRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择具体修订版本和审核操作"})
		return
	}
	if req.Action == "reject" && strings.TrimSpace(req.Reason) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请填写退回原因"})
		return
	}
	if len(req.Reason) > 4000 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "退回原因过长"})
		return
	}
	page, err := h.wikiService.(interfaces.WikiReviewService).ReviewWikiRevision(c.Request.Context(), kbID, req)
	if err != nil {
		if errors.Is(err, repository.ErrWikiPageNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "页面不存在"})
			return
		}
		if errors.Is(err, repository.ErrWikiPageConflict) {
			c.JSON(http.StatusConflict, gin.H{"error": "修订已变化或已被审核，请重新查看最新差异"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	h.recordManualWikiActivity(c.Request.Context(), page, "review_"+req.Action)
	c.JSON(http.StatusOK, page)
}

func (h *WikiPageHandler) GetWikiEditingPage(c *gin.Context) {
	kbID, _, err := h.validateWikiKB(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	page, err := h.wikiService.(interfaces.WikiEditingService).GetWikiEditingPage(c.Request.Context(), kbID, getSlugParam(c))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "页面不存在"})
		return
	}
	c.JSON(http.StatusOK, page)
}
