package session

import (
	stderrors "errors"
	"net/http"
	"time"

	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

type sessionArchiveRequest struct {
	Archived *bool `json:"archived" binding:"required"`
}

type sessionFolderMoveRequest struct {
	FolderID *string `json:"folder_id" binding:"required,max=36"`
}

type sessionFolderNameRequest struct {
	Name string `json:"name" binding:"required"`
}

type sessionFolderStateRequest struct {
	Pinned   *bool `json:"pinned"`
	Archived *bool `json:"archived"`
}

type sessionArchiveState struct {
	ArchivedAt *time.Time `json:"archived_at"`
}

type sessionManagementResponse[T any] struct {
	Success bool `json:"success"`
	Data    T    `json:"data"`
}

// @Summary 设置网页会话的归档状态
// @Tags 会话
// @Accept json
// @Produce json
// @Param id path string true "会话 ID"
// @Param request body sessionArchiveRequest true "归档状态"
// @Success 200 {object} sessionManagementResponse[sessionArchiveState]
// @Failure 400 {object} errors.AppError
// @Failure 403 {object} errors.AppError
// @Failure 404 {object} errors.AppError
// @Security Bearer
// @Router /sessions/{id}/archive [put]
func (h *Handler) SetSessionArchived(c *gin.Context) {
	var req sessionArchiveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("archived is required"))
		return
	}
	archivedAt, err := h.sessionService.SetSessionArchived(c.Request.Context(), c.Param("id"), *req.Archived)
	if err != nil {
		writeSessionManagementError(c, err)
		return
	}
	c.JSON(http.StatusOK, sessionManagementResponse[sessionArchiveState]{Success: true, Data: sessionArchiveState{ArchivedAt: archivedAt}})
}

// @Summary 移动网页会话；空字符串表示未分类
// @Tags 会话
// @Accept json
// @Produce json
// @Param id path string true "会话 ID"
// @Param request body sessionFolderMoveRequest true "目标文件夹"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} errors.AppError
// @Failure 403 {object} errors.AppError
// @Failure 404 {object} errors.AppError
// @Security Bearer
// @Router /sessions/{id}/folder [put]
func (h *Handler) MoveSessionToFolder(c *gin.Context) {
	var req sessionFolderMoveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("invalid folder_id"))
		return
	}
	if err := h.sessionService.MoveSessionToFolder(c.Request.Context(), c.Param("id"), *req.FolderID); err != nil {
		writeSessionManagementError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// @Summary 列出当前空间的个人会话文件夹
// @Tags 会话
// @Produce json
// @Success 200 {object} sessionManagementResponse[[]types.SessionFolder]
// @Failure 403 {object} errors.AppError
// @Security Bearer
// @Router /session-folders [get]
func (h *Handler) ListSessionFolders(c *gin.Context) {
	folders, err := h.sessionService.ListSessionFolders(c.Request.Context())
	if err != nil {
		writeSessionManagementError(c, err)
		return
	}
	c.JSON(http.StatusOK, sessionManagementResponse[[]types.SessionFolder]{Success: true, Data: folders})
}

// @Summary 新建个人会话文件夹
// @Tags 会话
// @Accept json
// @Produce json
// @Param request body sessionFolderNameRequest true "文件夹名称"
// @Success 201 {object} sessionManagementResponse[types.SessionFolder]
// @Failure 400 {object} errors.AppError
// @Failure 403 {object} errors.AppError
// @Failure 409 {object} errors.AppError
// @Security Bearer
// @Router /session-folders [post]
func (h *Handler) CreateSessionFolder(c *gin.Context) {
	var req sessionFolderNameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("folder name is required"))
		return
	}
	folder, err := h.sessionService.CreateSessionFolder(c.Request.Context(), req.Name)
	if err != nil {
		writeSessionManagementError(c, err)
		return
	}
	c.JSON(http.StatusCreated, sessionManagementResponse[*types.SessionFolder]{Success: true, Data: folder})
}

// @Summary 重命名个人会话文件夹
// @Tags 会话
// @Accept json
// @Produce json
// @Param id path string true "文件夹 ID"
// @Param request body sessionFolderNameRequest true "文件夹名称"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} errors.AppError
// @Failure 403 {object} errors.AppError
// @Failure 404 {object} errors.AppError
// @Failure 409 {object} errors.AppError
// @Security Bearer
// @Router /session-folders/{id} [put]
func (h *Handler) RenameSessionFolder(c *gin.Context) {
	var req sessionFolderNameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("folder name is required"))
		return
	}
	if err := h.sessionService.RenameSessionFolder(c.Request.Context(), c.Param("id"), req.Name); err != nil {
		writeSessionManagementError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// @Summary 设置个人项目的置顶或归档状态
// @Tags 会话
// @Accept json
// @Produce json
// @Param id path string true "项目 ID"
// @Param request body sessionFolderStateRequest true "置顶或归档状态"
// @Success 200 {object} sessionManagementResponse[types.SessionFolder]
// @Failure 400 {object} errors.AppError
// @Failure 403 {object} errors.AppError
// @Failure 404 {object} errors.AppError
// @Security Bearer
// @Router /session-folders/{id}/state [put]
func (h *Handler) SetSessionFolderState(c *gin.Context) {
	var req sessionFolderStateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("invalid project state"))
		return
	}
	folder, err := h.sessionService.SetSessionFolderState(c.Request.Context(), c.Param("id"), req.Pinned, req.Archived)
	if err != nil {
		writeSessionManagementError(c, err)
		return
	}
	c.JSON(http.StatusOK, sessionManagementResponse[*types.SessionFolder]{Success: true, Data: folder})
}

// @Summary 删除个人会话文件夹；保留其中的会话并移回未分类
// @Tags 会话
// @Produce json
// @Param id path string true "文件夹 ID"
// @Success 200 {object} map[string]interface{}
// @Failure 403 {object} errors.AppError
// @Failure 404 {object} errors.AppError
// @Security Bearer
// @Router /session-folders/{id} [delete]
func (h *Handler) DeleteSessionFolder(c *gin.Context) {
	if err := h.sessionService.DeleteSessionFolder(c.Request.Context(), c.Param("id")); err != nil {
		writeSessionManagementError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func writeSessionManagementError(c *gin.Context, err error) {
	if appErr, ok := errors.IsAppError(err); ok {
		c.Error(appErr)
		return
	}
	if stderrors.Is(err, errors.ErrSessionNotFound) {
		c.Error(errors.NewNotFoundError("session not found"))
		return
	}
	logger.ErrorWithFields(c.Request.Context(), err, nil)
	c.Error(errors.NewInternalServerError("session operation failed"))
}
