package handler

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// AIEvaluationHandler exposes REST and SSE endpoints for the AI evaluation workbench.
type AIEvaluationHandler struct {
	service interfaces.AIEvaluationService
}

// NewAIEvaluationHandler constructs an AIEvaluationHandler.
func NewAIEvaluationHandler(service interfaces.AIEvaluationService) *AIEvaluationHandler {
	return &AIEvaluationHandler{service: service}
}

func (h *AIEvaluationHandler) GetCapabilities(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    h.service.GetCapabilities(c.Request.Context()),
	})
}

func (h *AIEvaluationHandler) ListDatasets(c *gin.Context) {
	items, err := h.service.ListDatasets(c.Request.Context())
	if err != nil {
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func (h *AIEvaluationHandler) CreateDataset(c *gin.Context) {
	var req interfaces.AIEvalDatasetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("Invalid request body").WithDetails(err.Error()))
		return
	}
	ds, err := h.service.CreateDataset(c.Request.Context(), req)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": ds})
}

func (h *AIEvaluationHandler) GetDataset(c *gin.Context) {
	ds, err := h.service.GetDataset(c.Request.Context(), c.Param("id"))
	if err != nil {
		c.Error(errors.NewNotFoundError("Evaluation dataset not found"))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": ds})
}

func (h *AIEvaluationHandler) UpdateDataset(c *gin.Context) {
	var req interfaces.AIEvalDatasetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("Invalid request body").WithDetails(err.Error()))
		return
	}
	ds, err := h.service.UpdateDataset(c.Request.Context(), c.Param("id"), req)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": ds})
}

func (h *AIEvaluationHandler) DeleteDataset(c *gin.Context) {
	if err := h.service.DeleteDataset(c.Request.Context(), c.Param("id")); err != nil {
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func (h *AIEvaluationHandler) ListCases(c *gin.Context) {
	items, err := h.service.ListCases(c.Request.Context(), c.Param("id"))
	if err != nil {
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func (h *AIEvaluationHandler) CreateCase(c *gin.Context) {
	var req interfaces.AIEvalCaseRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("Invalid request body").WithDetails(err.Error()))
		return
	}
	item, err := h.service.CreateCase(c.Request.Context(), c.Param("id"), req)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": item})
}

func (h *AIEvaluationHandler) UpdateCase(c *gin.Context) {
	var req interfaces.AIEvalCaseRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("Invalid request body").WithDetails(err.Error()))
		return
	}
	item, err := h.service.UpdateCase(c.Request.Context(), c.Param("id"), c.Param("caseId"), req)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": item})
}

func (h *AIEvaluationHandler) DeleteCase(c *gin.Context) {
	if err := h.service.DeleteCase(c.Request.Context(), c.Param("id"), c.Param("caseId")); err != nil {
		c.Error(errors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

type importEvalCasesPayload struct {
	Cases []interfaces.AIEvalCaseRequest `json:"cases"`
}

func (h *AIEvaluationHandler) ImportCases(c *gin.Context) {
	var req importEvalCasesPayload
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("Invalid request body").WithDetails(err.Error()))
		return
	}
	count, err := h.service.ImportCases(c.Request.Context(), c.Param("id"), req.Cases)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"imported": count}})
}

type createCaseFromMessagePayload struct {
	SessionID string `json:"session_id" binding:"required"`
	MessageID string `json:"message_id" binding:"required"`
}

func (h *AIEvaluationHandler) CreateCaseFromMessage(c *gin.Context) {
	var req createCaseFromMessagePayload
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("session_id and message_id are required").WithDetails(err.Error()))
		return
	}
	item, err := h.service.CreateCaseFromMessage(c.Request.Context(), c.Param("id"), req.SessionID, req.MessageID)
	if err != nil {
		writeAIEvalError(c, err, errors.NewBadRequestError)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": item})
}

func (h *AIEvaluationHandler) RunPlayground(c *gin.Context) {
	var req interfaces.AIEvalSingleRunRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("Invalid request body").WithDetails(err.Error()))
		return
	}

	wantsStream := strings.Contains(c.GetHeader("Accept"), "text/event-stream") || c.Query("stream") == "true"
	if !wantsStream {
		res, run, err := h.service.RunSingleEvaluation(c.Request.Context(), req, nil)
		if err != nil && res == nil {
			c.Error(errors.NewBadRequestError(err.Error()))
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success": err == nil,
			"data": gin.H{
				"run":    run,
				"result": res,
			},
			"error": errString(err),
		})
		return
	}

	c.Writer.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer.Flush()

	flusher, _ := c.Writer.(http.Flusher)
	reqCtx := c.Request.Context()
	var writeMu sync.Mutex
	writeEvent := func(evt types.EvalStreamEvent) {
		b, err := json.Marshal(evt)
		if err != nil {
			return
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		if reqCtx.Err() != nil {
			return
		}
		if _, err := fmt.Fprintf(c.Writer, "data: %s\n\n", b); err != nil {
			return
		}
		if flusher != nil {
			flusher.Flush()
		}
	}

	baseCtx := logger.CloneContext(reqCtx)
	execCtx, execCancel := context.WithCancel(baseCtx)
	defer execCancel()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-reqCtx.Done():
			execCancel()
		case <-done:
		}
	}()

	res, _, err := h.service.RunSingleEvaluation(execCtx, req, writeEvent)
	if err != nil && res == nil && reqCtx.Err() == nil {
		writeEvent(types.EvalStreamEvent{Type: "error", Message: err.Error()})
	}
}

func (h *AIEvaluationHandler) ListReplaySessions(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "30"))
	items, err := h.service.ListReplaySessions(c.Request.Context(), interfaces.AIEvalReplaySessionQuery{
		Source:     strings.TrimSpace(c.Query("source")),
		EndpointID: strings.TrimSpace(c.Query("endpoint_id")),
		Keyword:    strings.TrimSpace(c.Query("keyword")),
		Limit:      limit,
	})
	if err != nil {
		writeAIEvalError(c, err, errors.NewInternalServerError)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func (h *AIEvaluationHandler) ListReplaySessionMessages(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	items, err := h.service.ListReplaySessionMessages(c.Request.Context(), c.Param("sessionId"), limit)
	if err != nil {
		writeAIEvalError(c, err, errors.NewInternalServerError)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func (h *AIEvaluationHandler) ReplayMessage(c *gin.Context) {
	var req interfaces.AIEvalReplayRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("Invalid request body").WithDetails(err.Error()))
		return
	}
	res, run, err := h.service.ReplayMessageEvaluation(c.Request.Context(), req)
	if err != nil && res == nil {
		writeAIEvalError(c, err, errors.NewBadRequestError)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": err == nil,
		"data": gin.H{
			"run":    run,
			"result": res,
		},
		"error": errString(err),
	})
}

func (h *AIEvaluationHandler) ListRuns(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "30"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	runs, total, err := h.service.ListRuns(c.Request.Context(), interfaces.AIEvalRunListQuery{
		RunType:   strings.TrimSpace(c.Query("run_type")),
		DatasetID: strings.TrimSpace(c.Query("dataset_id")),
		Status:    strings.TrimSpace(c.Query("status")),
		Keyword:   strings.TrimSpace(c.Query("keyword")),
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		writeAIEvalError(c, err, errors.NewInternalServerError)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    gin.H{"items": runs, "total": total},
	})
}

func (h *AIEvaluationHandler) CreateBatchRun(c *gin.Context) {
	var req interfaces.AIEvalBatchRunRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("Invalid request body").WithDetails(err.Error()))
		return
	}
	run, err := h.service.CreateBatchRun(c.Request.Context(), req)
	if err != nil {
		c.Error(errors.NewBadRequestError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": run})
}

func (h *AIEvaluationHandler) GetRunDetail(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "0"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	run, results, resultsTotal, err := h.service.GetRunDetail(c.Request.Context(), c.Param("id"), interfaces.AIEvalResultListQuery{
		Status:       strings.TrimSpace(c.Query("status")),
		HumanVerdict: strings.TrimSpace(c.Query("human_verdict")),
		Tag:          strings.TrimSpace(c.Query("tag")),
		Keyword:      strings.TrimSpace(c.Query("keyword")),
		Limit:        limit,
		Offset:       offset,
	})
	if err != nil {
		writeAIEvalError(c, err, func(string) *errors.AppError {
			return errors.NewNotFoundError("Evaluation run not found")
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"run":           run,
			"results":       results,
			"results_total": resultsTotal,
		},
	})
}

func (h *AIEvaluationHandler) DeleteRun(c *gin.Context) {
	if err := h.service.DeleteRun(c.Request.Context(), c.Param("id")); err != nil {
		writeAIEvalError(c, err, errors.NewInternalServerError)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

type batchDeleteEvalRunsPayload struct {
	IDs []string `json:"ids"`
}

func (h *AIEvaluationHandler) BatchDeleteRuns(c *gin.Context) {
	var req batchDeleteEvalRunsPayload
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("Invalid request body").WithDetails(err.Error()))
		return
	}
	deleted, err := h.service.BatchDeleteRuns(c.Request.Context(), req.IDs)
	if err != nil {
		writeAIEvalError(c, err, errors.NewBadRequestError)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"deleted": deleted}})
}

func (h *AIEvaluationHandler) CancelRun(c *gin.Context) {
	run, err := h.service.CancelRun(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeAIEvalError(c, err, errors.NewBadRequestError)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": run})
}

func (h *AIEvaluationHandler) CompareRuns(c *gin.Context) {
	baseID := strings.TrimSpace(c.Query("base_id"))
	targetID := strings.TrimSpace(c.Query("target_id"))
	if baseID == "" || targetID == "" {
		c.Error(errors.NewBadRequestError("base_id and target_id are required"))
		return
	}
	diff, err := h.service.CompareRuns(c.Request.Context(), baseID, targetID)
	if err != nil {
		writeAIEvalError(c, err, errors.NewBadRequestError)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": diff})
}

func (h *AIEvaluationHandler) GetResult(c *gin.Context) {
	res, err := h.service.GetResult(c.Request.Context(), c.Param("resultId"))
	if err != nil {
		writeAIEvalError(c, err, func(string) *errors.AppError {
			return errors.NewNotFoundError("Evaluation result not found")
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

type triggerJudgePayload struct {
	JudgeModelID string `json:"judge_model_id"`
}

func (h *AIEvaluationHandler) TriggerJudge(c *gin.Context) {
	var req triggerJudgePayload
	if c.Request.Body != nil && c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil && !stderrors.Is(err, io.EOF) {
			c.Error(errors.NewBadRequestError("Invalid request body").WithDetails(err.Error()))
			return
		}
	}
	res, err := h.service.TriggerJudgeEvaluation(c.Request.Context(), c.Param("resultId"), req.JudgeModelID)
	if err != nil {
		writeAIEvalError(c, err, errors.NewBadRequestError)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

func (h *AIEvaluationHandler) SubmitAnnotation(c *gin.Context) {
	var req interfaces.AIEvalAnnotationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewBadRequestError("Invalid request body").WithDetails(err.Error()))
		return
	}
	res, err := h.service.SubmitHumanAnnotation(c.Request.Context(), c.Param("resultId"), req)
	if err != nil {
		writeAIEvalError(c, err, errors.NewBadRequestError)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

func writeAIEvalError(c *gin.Context, err error, fallback func(string) *errors.AppError) {
	var appErr *errors.AppError
	if stderrors.As(err, &appErr) {
		c.Error(appErr)
		return
	}
	c.Error(fallback(err.Error()))
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
