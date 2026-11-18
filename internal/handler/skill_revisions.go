package handler

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
)

type skillRevisionService interface {
	PrepareSkillRevision(context.Context, uint64, string, []byte, string) (*types.TenantSkillRevision, error)
	PublishSkillRevision(context.Context, uint64, string, string) (*types.TenantSkillCatalogEntity, error)
	RollbackSkillRevision(context.Context, uint64, string, string, int64) (*types.TenantSkillCatalogEntity, error)
	ListSkillRevisions(context.Context, uint64, string, int64) ([]types.TenantSkillRevision, error)
	ListSkillRevisionFiles(context.Context, uint64, string, string) ([]service.SkillFileEntry, error)
	ReadSkillRevisionFile(context.Context, uint64, string, string, string) (*service.SkillFileContent, error)
}

func (h *SkillHandler) revisionService(c *gin.Context) skillRevisionService {
	svc, ok := h.catalog.(skillRevisionService)
	if !ok {
		_ = c.Error(apperrors.NewServiceUnavailableError("技能版本管理暂不可用"))
		return nil
	}
	return svc
}

// PreviewRevision validates and stores a private candidate without publishing it.
// @Summary 预览指定技能的新版本
// @Tags Skills
// @Accept multipart/form-data,json
// @Produce json
// @Param id path string true "技能ID"
// @Param file formData file false "新版ZIP"
// @Success 200 {object} handler.DataResponse{data=types.TenantSkillRevision}
// @Router /skills/catalog/{id}/versions/preview [post]
func (h *SkillHandler) PreviewRevision(c *gin.Context) {
	svc := h.revisionService(c)
	if svc == nil {
		return
	}
	var source string
	var archive []byte
	if strings.HasPrefix(c.ContentType(), "application/json") {
		limitJSONBody(c, skillSourceJSONMaxBytes)
		var req skillSourceRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			if isRequestBodyTooLarge(err) {
				_ = c.Error(skillSourceRequestTooLargeError())
			} else {
				_ = c.Error(apperrors.NewBadRequestError("invalid skill source request"))
			}
			return
		}
		if strings.TrimSpace(req.Source) == "" {
			_ = c.Error(apperrors.NewBadRequestError("source is required"))
			return
		}
		source = req.Source
	} else {
		maxBytes := secutils.GetMaxSkillBundleSize()
		limitSkillUploadBody(c, maxBytes)
		file, header, err := c.Request.FormFile("file")
		if err != nil {
			if isRequestBodyTooLarge(err) {
				_ = c.Error(skillTooLargeError())
			} else {
				_ = c.Error(apperrors.NewBadRequestError("file is required"))
			}
			return
		}
		defer file.Close()
		if header.Size > maxBytes {
			_ = c.Error(skillTooLargeError())
			return
		}
		archive, err = io.ReadAll(io.LimitReader(file, maxBytes+1))
		if err != nil {
			_ = c.Error(apperrors.NewBadRequestError("无法读取技能包"))
			return
		}
		if int64(len(archive)) > maxBytes {
			_ = c.Error(skillTooLargeError())
			return
		}
	}
	row, err := svc.PrepareSkillRevision(c.Request.Context(), sandboxConfigTenantID(c), c.Param("id"), archive, source)
	if err != nil {
		respondSkillServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": row})
}

// ListRevisions returns published versions only, with stable revision pagination.
// @Summary 查询技能历史版本
// @Tags Skills
// @Param id path string true "技能ID"
// @Param before query int false "读取该修订号之前的版本"
// @Success 200 {object} handler.DataResponse{data=[]types.TenantSkillRevision}
// @Router /skills/catalog/{id}/versions [get]
func (h *SkillHandler) ListRevisions(c *gin.Context) {
	svc := h.revisionService(c)
	if svc == nil {
		return
	}
	before, _ := strconv.ParseInt(c.Query("before"), 10, 64)
	rows, err := svc.ListSkillRevisions(c.Request.Context(), sandboxConfigTenantID(c), c.Param("id"), before)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows})
}

// PublishRevision atomically publishes an author's validated candidate.
// @Summary 发布已确认的技能版本
// @Tags Skills
// @Param id path string true "技能ID"
// @Param versionId path string true "预览ID"
// @Success 200 {object} handler.DataResponse
// @Router /skills/catalog/{id}/versions/{versionId}/publish [post]
func (h *SkillHandler) PublishRevision(c *gin.Context) {
	svc := h.revisionService(c)
	if svc == nil {
		return
	}
	cat, err := svc.PublishSkillRevision(c.Request.Context(), sandboxConfigTenantID(c), c.Param("id"), c.Param("versionId"))
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"id": cat.ID, "revision": cat.Revision, "version": cat.Version, "description": cat.Description}})
}

// RollbackRevision creates a new revision from a published snapshot.
// @Summary 回滚技能到历史版本
// @Tags Skills
// @Param id path string true "技能ID"
// @Param versionId path string true "历史版本ID"
// @Param request body map[string]int true "base_revision"
// @Success 200 {object} handler.DataResponse
// @Router /skills/catalog/{id}/versions/{versionId}/rollback [post]
func (h *SkillHandler) RollbackRevision(c *gin.Context) {
	svc := h.revisionService(c)
	if svc == nil {
		return
	}
	limitJSONBody(c, skillSourceJSONMaxBytes)
	var req struct {
		BaseRevision int64 `json:"base_revision"`
	}
	if c.ShouldBindJSON(&req) != nil || req.BaseRevision < 1 {
		_ = c.Error(apperrors.NewBadRequestError("base_revision is required"))
		return
	}
	cat, err := svc.RollbackSkillRevision(c.Request.Context(), sandboxConfigTenantID(c), c.Param("id"), c.Param("versionId"), req.BaseRevision)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"id": cat.ID, "revision": cat.Revision, "version": cat.Version, "description": cat.Description}})
}

// RevisionFiles retains the current file browser's projections and path checks.
// @Summary 查询历史技能文件
// @Tags Skills
// @Param id path string true "技能ID"
// @Param versionId path string true "版本ID"
// @Success 200 {object} handler.DataResponse{data=[]service.SkillFileEntry}
// @Router /skills/catalog/{id}/versions/{versionId}/files [get]
func (h *SkillHandler) RevisionFiles(c *gin.Context) {
	svc := h.revisionService(c)
	if svc == nil {
		return
	}
	rows, err := svc.ListSkillRevisionFiles(c.Request.Context(), sandboxConfigTenantID(c), c.Param("id"), c.Param("versionId"))
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows})
}

// RevisionFile returns immutable history content for the existing preview panel.
// @Summary 读取历史技能文件内容
// @Tags Skills
// @Param id path string true "技能ID"
// @Param versionId path string true "版本ID"
// @Param path query string true "文件路径"
// @Success 200 {object} handler.DataResponse{data=service.SkillFileContent}
// @Router /skills/catalog/{id}/versions/{versionId}/files/content [get]
func (h *SkillHandler) RevisionFile(c *gin.Context) {
	svc := h.revisionService(c)
	if svc == nil {
		return
	}
	row, err := svc.ReadSkillRevisionFile(c.Request.Context(), sandboxConfigTenantID(c), c.Param("id"), c.Param("versionId"), c.Query("path"))
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": row})
}
