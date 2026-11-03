package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

// Sources and runs are private to their signed-in owner inside the tenant.
// The shared semantic dictionary is tenant infrastructure; extension approval
// follows the existing Admin guard. It is unrelated to Wiki publication.
func RegisterProductionRoutes(r *gin.RouterGroup, h *handler.ProductionHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	p := r.Group("/production", g.Viewer())
	p.GET("/libraries", h.Libraries)
	p.POST("/libraries", g.Contributor(), h.CreateLibrary)
	p.GET("/documents", h.List)
	p.GET("/documents/:id", h.Detail)
	p.GET("/documents/:id/export", h.Export)
	p.GET("/tags", h.Tags)
	p.POST("/documents", g.Contributor(), h.Import)
	p.POST("/documents/:id/runs", g.Contributor(), h.Start)
	p.PUT("/runs/:id/units", g.Contributor(), h.Edit)
	p.POST("/tags/:id/review", g.Admin(), h.Review)
	p.PUT("/tags/:id", g.Admin(), h.UpdateTag)
}
