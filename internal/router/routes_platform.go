package router

import (
	"net/http"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

func RegisterPlatformManagementRoutes(r *gin.RouterGroup, p RouterParams, g *rbacGuards) {
	h := p.PlatformManagementHandler
	if h == nil {
		return
	}
	// Unlike infrastructure API keys, these are interactive human admin
	// surfaces. Never inherit platform-key privileges or impersonate a user.
	admin := r.Group("/system/admin/platform", g.SystemAdmin(), func(c *gin.Context) {
		principal, ok := types.PrincipalFromContext(c.Request.Context())
		if !ok || principal.Type != types.PrincipalWebUser {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.Next()
	})
	admin.GET("/tenants", h.Tenants)
	admin.GET("/resources/:kind", h.Resources)
	admin.GET("/sessions", h.Sessions)
	admin.GET("/builtin-agents", h.BuiltinAgents)
	admin.PUT("/builtin-agents/:id", h.BuiltinAgentScope, p.CustomAgentHandler.UpdateAgent)
	r.GET("/models/defaults", g.Viewer(), h.Defaults)
	admin.GET("/model-defaults", h.Defaults)
	admin.PUT("/model-defaults", h.UpdateDefaults)
	admin.PUT("/models/:id/enabled", h.SetModelEnabled)
	admin.GET("/models/:id/account-visibility", h.ModelAccountVisibility)
	admin.PUT("/models/:id/account-visibility", h.SetModelAccountVisibility)
	scoped := admin.Group("/tenants/:tenant_id", h.Scope)
	scoped.POST("/ownership-transfer", h.TransferOwnership)
	scoped.GET("/ownership-copy/:copy_id", h.RootCopyStatus)
	RegisterKnowledgeBaseRoutes(scoped, p.KBHandler, g)
	RegisterKnowledgeRoutes(scoped, p.KnowledgeHandler, g)
	RegisterKnowledgeProcessingRoutes(scoped, p.KnowledgeProcessingHandler, g)
	RegisterCustomAgentRoutes(scoped, p.CustomAgentHandler, g)
	RegisterInitializationRoutes(scoped, p.InitializationHandler, g)
	RegisterChunkRoutes(scoped, p.ChunkHandler, g)
	RegisterFAQRoutes(scoped, p.FAQHandler, g)
	RegisterKnowledgeTagRoutes(scoped, p.TagHandler, g)
	RegisterWikiPageRoutes(scoped, p.WikiPageHandler, g)
	// :id here remains the tenant ID expected by existing member handlers.
	for _, route := range []struct {
		method, path string
		handler      gin.HandlerFunc
	}{
		{"GET", "/members", p.TenantMemberHandler.ListMembers},
		{"POST", "/members", p.TenantMemberHandler.AddMember},
		{"PUT", "/members/:user_id", p.TenantMemberHandler.UpdateMemberRole},
		{"DELETE", "/members/:user_id", p.TenantMemberHandler.RemoveMember},
		{"GET", "/invitations", p.TenantInvitationHandler.ListTenantInvitations},
		{"POST", "/invitations", p.TenantInvitationHandler.CreateInvitation},
		{"DELETE", "/invitations/:inv_id", p.TenantInvitationHandler.RevokeInvitation},
	} {
		scoped.Handle(route.method, route.path, func(c *gin.Context) {
			c.Params = append(c.Params, gin.Param{Key: "id", Value: c.Param("tenant_id")})
			c.Next()
		}, route.handler)
	}
	read := scoped.Group("/sessions/:id", h.ReadSession)
	read.GET("", h.Session)
	read.GET("/messages", func(c *gin.Context) {
		c.Params = append(c.Params, gin.Param{Key: "session_id", Value: c.Param("id")})
		c.Next()
	}, p.MessageHandler.LoadPlatformMessages)
	read.GET("/attachments", p.SessionHandler.ListTemporaryDocuments)
	read.GET("/attachments/:attachment_id", p.SessionHandler.GetTemporaryDocument)
	read.GET("/attachments/:attachment_id/preview", p.SessionHandler.PreviewTemporaryDocument)
	read.GET("/artifacts", p.SessionHandler.ListSessionArtifacts)
	read.GET("/messages/:message_id/artifacts", p.SessionHandler.ListMessageArtifacts)
	read.GET("/messages/:message_id/artifacts/:index/download", p.SessionHandler.DownloadMessageArtifact)
	// No session mutations, runtime, suggestions or sandbox routes are mounted.
}
