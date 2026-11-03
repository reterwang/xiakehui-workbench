package handler

import (
	"errors"
	"net/http"

	"github.com/Tencent/WeKnora/internal/production"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type ProductionHandler struct{ service *production.Service }

func NewProductionHandler(service *production.Service) *ProductionHandler {
	return &ProductionHandler{service: service}
}
func productionResponse(c *gin.Context, data any, err error) {
	if err == nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
		return
	}
	status, message := http.StatusInternalServerError, "知识生产请求失败，请稍后重试"
	switch {
	case errors.Is(err, production.ErrForbidden):
		status, message = http.StatusForbidden, err.Error()
	case errors.Is(err, gorm.ErrRecordNotFound):
		status, message = http.StatusNotFound, "资料或记录不存在"
	case errors.Is(err, production.ErrConflict):
		status, message = http.StatusConflict, err.Error()
	case errors.Is(err, production.ErrInvalid):
		status, message = http.StatusBadRequest, err.Error()
	}
	c.JSON(status, gin.H{"success": false, "message": message})
}
func (h *ProductionHandler) List(c *gin.Context) {
	v, e := h.service.LibraryDocuments(c.Request.Context(), c.Query("library_id"))
	productionResponse(c, v, e)
}
func (h *ProductionHandler) Import(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256000)
	var input production.Document
	if c.ShouldBindJSON(&input) != nil {
		productionResponse(c, nil, production.ErrInvalid)
		return
	}
	v, e := h.service.Import(c.Request.Context(), input)
	productionResponse(c, v, e)
}
func (h *ProductionHandler) Detail(c *gin.Context) {
	v, e := h.service.Detail(c.Request.Context(), c.Param("id"), c.Query("run_id"))
	productionResponse(c, v, e)
}
func (h *ProductionHandler) Start(c *gin.Context) {
	var input struct {
		ModelID string `json:"model_id"`
	}
	if c.ShouldBindJSON(&input) != nil {
		productionResponse(c, nil, production.ErrInvalid)
		return
	}
	v, e := h.service.Start(c.Request.Context(), c.Param("id"), input.ModelID)
	productionResponse(c, v, e)
}
func (h *ProductionHandler) Tags(c *gin.Context) {
	v, e := h.service.Tags(c.Request.Context())
	productionResponse(c, v, e)
}
func (h *ProductionHandler) Review(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16000)
	var input struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
		Key      string `json:"key"`
		Example  string `json:"example"`
	}
	if c.ShouldBindJSON(&input) != nil {
		productionResponse(c, nil, production.ErrInvalid)
		return
	}
	e := h.service.ReviewTag(c.Request.Context(), c.Param("id"), input.Decision, input.Note, input.Key, input.Example)
	productionResponse(c, true, e)
}

func (h *ProductionHandler) UpdateTag(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16000)
	var input struct {
		Name       string               `json:"name"`
		Definition string               `json:"definition"`
		Example    string               `json:"example"`
		GoodCases  production.GoodCases `json:"good_cases"`
	}
	if c.ShouldBindJSON(&input) != nil {
		productionResponse(c, nil, production.ErrInvalid)
		return
	}
	productionResponse(c, true, h.service.UpdateTag(c.Request.Context(), c.Param("id"), input.Name, input.Definition, input.Example, input.GoodCases))
}
func (h *ProductionHandler) Edit(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2000000)
	var input struct {
		Revision int               `json:"revision"`
		Units    []production.Unit `json:"units"`
	}
	if c.ShouldBindJSON(&input) != nil {
		productionResponse(c, nil, production.ErrInvalid)
		return
	}
	e := h.service.SaveEdits(c.Request.Context(), c.Param("id"), input.Revision, input.Units)
	productionResponse(c, true, e)
}
func (h *ProductionHandler) Export(c *gin.Context) {
	v, e := h.service.Export(c.Request.Context(), c.Param("id"), c.Query("run_id"))
	productionResponse(c, v, e)
}

func (h *ProductionHandler) Libraries(c *gin.Context) {
	v, e := h.service.Libraries(c.Request.Context())
	productionResponse(c, v, e)
}
func (h *ProductionHandler) CreateLibrary(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8000)
	var input struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if c.ShouldBindJSON(&input) != nil {
		productionResponse(c, nil, production.ErrInvalid)
		return
	}
	v, e := h.service.CreateLibrary(c.Request.Context(), input.Name, input.Description)
	productionResponse(c, v, e)
}
