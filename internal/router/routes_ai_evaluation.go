package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
)

// RegisterAIEvaluationRoutes registers the AI evaluation workbench endpoints.
// Viewer can inspect datasets, runs, and traces; Contributor/Editor+ can manage
// datasets, trigger runs, rerun judges, and submit human annotations.
func RegisterAIEvaluationRoutes(r *gin.RouterGroup, h *handler.AIEvaluationHandler, g *rbacGuards) {
	grp := g.apiKeyGroup(r.Group("/ai-evaluations"), apiKeyRunEvaluations(apiKeyFullAccess()))
	{
		grp.GET("/capabilities", g.Viewer(), h.GetCapabilities)

		grp.GET("/datasets", g.Viewer(), h.ListDatasets)
		grp.POST("/datasets", g.Contributor(), h.CreateDataset)
		grp.GET("/datasets/:id", g.Viewer(), h.GetDataset)
		grp.PUT("/datasets/:id", g.Contributor(), h.UpdateDataset)
		grp.DELETE("/datasets/:id", g.Contributor(), h.DeleteDataset)

		grp.GET("/datasets/:id/cases", g.Viewer(), h.ListCases)
		grp.POST("/datasets/:id/cases", g.Contributor(), h.CreateCase)
		grp.PUT("/datasets/:id/cases/:caseId", g.Contributor(), h.UpdateCase)
		grp.DELETE("/datasets/:id/cases/:caseId", g.Contributor(), h.DeleteCase)
		grp.POST("/datasets/:id/cases/import", g.Contributor(), h.ImportCases)
		grp.POST("/datasets/:id/cases/from-message", g.Contributor(), h.CreateCaseFromMessage)

		grp.POST("/playground/run", g.Contributor(), h.RunPlayground)
		grp.GET("/replay/sessions", g.Viewer(), h.ListReplaySessions)
		grp.GET("/replay/sessions/:sessionId/messages", g.Viewer(), h.ListReplaySessionMessages)
		grp.POST("/replay/message", g.Contributor(), h.ReplayMessage)

		grp.GET("/runs", g.Viewer(), h.ListRuns)
		grp.POST("/runs", g.Contributor(), h.CreateBatchRun)
		grp.GET("/runs/compare", g.Viewer(), h.CompareRuns)
		grp.POST("/runs/batch-delete", g.Contributor(), h.BatchDeleteRuns)
		grp.GET("/runs/:id", g.Viewer(), h.GetRunDetail)
		grp.DELETE("/runs/:id", g.Contributor(), h.DeleteRun)
		grp.POST("/runs/:id/cancel", g.Contributor(), h.CancelRun)

		grp.GET("/results/:resultId", g.Viewer(), h.GetResult)
		grp.POST("/results/:resultId/judge", g.Contributor(), h.TriggerJudge)
		grp.PUT("/results/:resultId/annotation", g.Contributor(), h.SubmitAnnotation)
	}
}
