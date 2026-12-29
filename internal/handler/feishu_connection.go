package handler

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/userauth"
	"github.com/Tencent/WeKnora/internal/feishucli"
	"github.com/gin-gonic/gin"
)

// FeishuConnectionHandler exposes the current web member's shared Feishu connection.
type FeishuConnectionHandler struct{ service *feishucli.Service }

// NewFeishuConnectionHandler constructs the personal connection endpoints.
func NewFeishuConnectionHandler(service *feishucli.Service) *FeishuConnectionHandler {
	return &FeishuConnectionHandler{service}
}

func (h *FeishuConnectionHandler) actor(c *gin.Context) (feishucli.Actor, bool) {
	c.Header("Cache-Control", "no-store")
	actor, err := h.service.Actor(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		return feishucli.Actor{}, false
	}
	return actor, true
}

// Status reports grant and runtime availability without returning credentials.
func (h *FeishuConnectionHandler) Status(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	app, configured := h.service.OAuth.DefaultApp()
	var status userauth.DocumentStatus
	if configured {
		var err error
		status, err = h.service.OAuth.DocumentStatus(c.Request.Context(), actor.TenantID, actor.UserID, app)
		if err != nil {
			c.JSON(500, gin.H{"error": "无法查询飞书连接状态"})
			return
		}
	}
	c.JSON(200, struct {
		userauth.DocumentStatus
		CLIReady   bool   `json:"cli_ready"`
		CLIVersion string `json:"cli_version"`
		Browser    bool   `json:"browser"`
	}{status, h.service.Ready(c.Request.Context()), feishucli.Version, app.UsesBrowserConsent()})
}

// Start requests user consent for the server-managed application's user scopes.
func (h *FeishuConnectionHandler) Start(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	var body struct {
		Mode   string   `json:"mode" binding:"omitempty,oneof=all selected"`
		Scopes []string `json:"scopes" binding:"max=4096,dive,max=180"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128*1024)
	if c.ShouldBindJSON(&body) != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的飞书授权请求"})
		return
	}
	challenge, err := h.service.OAuth.StartPersonalConsent(
		c.Request.Context(), actor.TenantID, actor.UserID, c.GetHeader("Origin"), body.Mode, body.Scopes,
	)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	h.writeConsentChallenge(c, challenge)
}

func (h *FeishuConnectionHandler) writeConsentChallenge(c *gin.Context, challenge userauth.ConsentChallenge) {
	if challenge.Browser != nil {
		h.writeBrowserChallenge(c, *challenge.Browser, challenge.Verifier)
		return
	}
	c.JSON(http.StatusOK, challenge.Device)
}

func (h *FeishuConnectionHandler) writeBrowserChallenge(
	c *gin.Context, challenge userauth.BrowserChallenge, verifier string,
) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(feishuWikiVerifierCookie, verifier, int(userauth.BrowserOAuthTTL.Seconds()),
		userauth.CallbackPath, "", h.service.OAuth.SecureBrowserCookie(), true)
	c.JSON(http.StatusOK, challenge)
}

// DocumentRequest returns the authenticated caller's pending scope request.
func (h *FeishuConnectionHandler) DocumentRequest(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	request, err := h.service.OAuth.DocumentRequest(actor.TenantID, actor.UserID, c.Param("requestID"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, request)
}

// StartDocumentRequest starts OAuth after the caller confirms the preview.
func (h *FeishuConnectionHandler) StartDocumentRequest(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	challenge, err := h.service.OAuth.StartDocumentRequest(
		c.Request.Context(), actor.TenantID, actor.UserID, c.Param("requestID"), c.GetHeader("Origin"),
	)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	h.writeConsentChallenge(c, challenge)
}

// Permissions downloads the document user permission template without changing the app configuration.
func (h *FeishuConnectionHandler) Permissions(c *gin.Context) {
	if _, ok := h.actor(c); !ok {
		return
	}
	c.Header("Content-Disposition", "attachment; filename=feishu-document-user-scopes.json")
	c.Data(http.StatusOK, "application/json; charset=utf-8", userauth.DocumentPermissionTemplate())
}

// Poll advances only the current member's matching authorization attempt.
func (h *FeishuConnectionHandler) Poll(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	var body struct {
		Attempt string `json:"attempt" binding:"required,max=64"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if c.ShouldBindJSON(&body) != nil {
		c.JSON(400, gin.H{"error": "无效的授权请求"})
		return
	}
	c.JSON(200, h.service.OAuth.Poll(c.Request.Context(), actor.TenantID, actor.UserID, body.Attempt))
}

// Disconnect unbinds the current member's shared personal Feishu account.
func (h *FeishuConnectionHandler) Disconnect(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	app, configured := h.service.OAuth.DefaultApp()
	if configured {
		if err := h.service.OAuth.Disconnect(c.Request.Context(), actor.TenantID, actor.UserID, app); err != nil {
			c.JSON(400, gin.H{"error": "无法断开飞书连接"})
			return
		}
	}
	c.JSON(200, gin.H{"disconnected": true})
}

// Files lists or downloads files from the current member's private CLI workspace.
func (h *FeishuConnectionHandler) Files(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	request := feishucli.Request{Mode: "files"}
	if p := c.Query("path"); p != "" {
		request.Mode, request.Path = "download", p
	}
	result, err := h.service.Run(c.Request.Context(), actor, request)
	if err != nil || result.Error != "" {
		c.JSON(400, gin.H{"error": "无法读取当前账号的飞书工作文件"})
		return
	}
	if request.Mode == "files" {
		c.JSON(200, gin.H{"files": result.Files})
		return
	}
	body, err := base64.StdEncoding.DecodeString(result.File)
	if err != nil {
		c.JSON(500, gin.H{"error": "文件读取失败"})
		return
	}
	name := strings.ReplaceAll(path.Base(request.Path), "\"", "")
	c.Header("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(200, "application/octet-stream", body)
}
