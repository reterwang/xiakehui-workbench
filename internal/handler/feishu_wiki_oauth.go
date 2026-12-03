package handler

import (
	"net/http"

	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/userauth"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

type feishuWikiAppRequest struct {
	DataSourceID    string                 `json:"data_source_id"`
	KnowledgeBaseID string                 `json:"knowledge_base_id"`
	Credentials     map[string]interface{} `json:"credentials"`
}

const feishuWikiVerifierCookie = "weknora_feishu_wiki_verifier"

// FeishuWikiOAuthHandler exposes user consent for Feishu Wiki data sources.
type FeishuWikiOAuthHandler struct {
	oauth   *userauth.Service
	sources *DataSourceHandler
}

// NewFeishuWikiOAuthHandler wires the grant service to data source authorization routes.
func NewFeishuWikiOAuthHandler(oauth *userauth.Service, sources *DataSourceHandler) *FeishuWikiOAuthHandler {
	return &FeishuWikiOAuthHandler{oauth: oauth, sources: sources}
}

func feishuWikiActor(c *gin.Context) (uint64, string, bool) {
	c.Header("Cache-Control", "no-store")
	ctx := c.Request.Context()
	userID, _ := types.UserIDFromContext(ctx)
	tenantID, _ := types.TenantIDFromContext(ctx)
	if userID == "" || tenantID == 0 || types.PrincipalAuthSourceFromContext(ctx) != types.AuthSourceWeb {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "请使用侠客汇用户账号登录后授权飞书"})
		return 0, "", false
	}
	return tenantID, userID, true
}

func (h *DataSourceHandler) feishuWikiSource(
	c *gin.Context, tenantID uint64, userID string, req feishuWikiAppRequest,
) (*types.DataSource, bool) {
	ctx := c.Request.Context()
	if req.DataSourceID == "" {
		if _, status, msg := h.getOwnedKnowledgeBase(ctx, tenantID, req.KnowledgeBaseID); status != http.StatusOK {
			c.JSON(status, gin.H{"error": msg})
			return nil, false
		}
		return nil, true
	}
	source, status, message := h.getOwnedDataSource(ctx, tenantID, req.DataSourceID)
	if status != http.StatusOK {
		c.JSON(status, gin.H{"error": message})
		return nil, false
	}
	if source.Type != types.ConnectorTypeFeishu || source.TenantID != tenantID ||
		(source.FeishuUserID != "" && source.FeishuUserID != userID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "请由绑定此数据源的配置者管理飞书授权"})
		return nil, false
	}
	return source, true
}

func (h *FeishuWikiOAuthHandler) app(c *gin.Context, tenantID uint64, userID string) (userauth.App, bool, bool) {
	var req feishuWikiAppRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的飞书应用配置"})
		return userauth.App{}, false, false
	}
	source, ok := h.sources.feishuWikiSource(c, tenantID, userID, req)
	if !ok {
		return userauth.App{}, false, false
	}
	if source != nil && len(req.Credentials) == 0 {
		config, err := source.ParseConfig()
		if err == nil && config != nil {
			req.Credentials = config.Credentials
		}
	}
	if len(req.Credentials) == 0 {
		app, _ := h.oauth.DefaultApp()
		return app, app.UsesBrowserConsent(), true
	}
	app, err := userauth.AppFromCredentials(req.Credentials)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return userauth.App{}, false, false
	}
	return app, false, true
}

// Start begins browser or device consent for the current workspace member.
func (h *FeishuWikiOAuthHandler) Start(c *gin.Context) {
	tenantID, userID, ok := feishuWikiActor(c)
	if !ok {
		return
	}
	app, browser, ok := h.app(c, tenantID, userID)
	if !ok {
		return
	}
	if browser {
		challenge, verifier, err := h.oauth.StartBrowser(c.Request.Context(), tenantID, userID, c.GetHeader("Origin"))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie(feishuWikiVerifierCookie, verifier, int(userauth.BrowserOAuthTTL.Seconds()),
			userauth.CallbackPath, "", h.oauth.SecureBrowserCookie(), true)
		c.JSON(http.StatusOK, challenge)
		return
	}
	challenge, err := h.oauth.Start(c.Request.Context(), tenantID, userID, app)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, challenge)
}

// Status returns the member's authorization state for the selected app.
func (h *FeishuWikiOAuthHandler) Status(c *gin.Context) {
	tenantID, userID, ok := feishuWikiActor(c)
	if !ok {
		return
	}
	app, browser, ok := h.app(c, tenantID, userID)
	if !ok {
		return
	}
	if app.ID == "" {
		c.JSON(http.StatusOK, userauth.Status{})
		return
	}
	status, err := h.oauth.Status(c.Request.Context(), tenantID, userID, app)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "无法查询飞书账号授权状态"})
		return
	}
	c.JSON(http.StatusOK, struct {
		userauth.Status
		Browser bool `json:"browser,omitempty"`
	}{status, browser})
}

// Callback completes browser consent using the verifier cookie.
func (h *FeishuWikiOAuthHandler) Callback(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	verifier, _ := c.Cookie(feishuWikiVerifierCookie)
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(feishuWikiVerifierCookie, "", -1, userauth.CallbackPath, "", h.oauth.SecureBrowserCookie(), true)
	if c.Query("error") != "" {
		_ = h.oauth.DenyBrowser(c.Request.Context(), c.Query("state"), verifier)
		c.String(http.StatusBadRequest, "飞书授权已取消或未通过。请关闭此窗口，返回发起授权的页面。")
		return
	}
	if err := h.oauth.CompleteBrowser(c.Request.Context(), c.Query("state"), verifier, c.Query("code")); err != nil {
		c.String(http.StatusBadRequest, "%s", err.Error())
		return
	}
	c.String(http.StatusOK, "已授权飞书账号。请关闭此窗口，返回发起授权的页面。")
}

// Poll returns the progress of the current member's authorization attempt.
func (h *FeishuWikiOAuthHandler) Poll(c *gin.Context) {
	tenantID, userID, ok := feishuWikiActor(c)
	if !ok {
		return
	}
	var req struct {
		Attempt string `json:"attempt" binding:"required,max=64"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的飞书授权请求"})
		return
	}
	c.JSON(http.StatusOK, h.oauth.Poll(c.Request.Context(), tenantID, userID, req.Attempt))
}
