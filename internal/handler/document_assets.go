package handler

import (
	"net/http"

	"github.com/Tencent/WeKnora/internal/documentassets"
	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/gin-gonic/gin"
)

// PreviewDocumentAssets scans only the KB already authorized by the route guards.
func (h *KnowledgeHandler) PreviewDocumentAssets(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024*1024)
	if h.assets == nil {
		_ = c.Error(errors.NewBadRequestError("Document asset service unavailable"))
		return
	}
	var req documentassets.Request
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(errors.NewBadRequestError("Invalid asset preview request"))
		return
	}
	kb, kbID, tenant, _, err := h.validateKnowledgeBaseAccessWithKBID(c, c.Param("id"))
	if err != nil {
		_ = c.Error(err)
		return
	}
	_ = kb
	report, err := h.assets.Preview(c.Request.Context(), tenant, kbID, req)
	if err != nil {
		_ = c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": report})
}

// ApplyDocumentAssets requires the unchanged preview token and the same write grant.
func (h *KnowledgeHandler) ApplyDocumentAssets(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024*1024)
	if h.assets == nil {
		_ = c.Error(errors.NewBadRequestError("Document asset service unavailable"))
		return
	}
	var req struct {
		documentassets.Request
		Token string `json:"token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(errors.NewBadRequestError("Invalid asset apply request"))
		return
	}
	_, kbID, tenant, _, err := h.validateKnowledgeBaseAccessWithKBID(c, c.Param("id"))
	if err != nil {
		_ = c.Error(err)
		return
	}
	report, err := h.assets.Apply(c.Request.Context(), tenant, kbID, req.Request, req.Token)
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": report})
}
