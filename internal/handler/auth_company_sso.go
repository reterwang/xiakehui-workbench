package handler

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/url"
)

func (h *AuthHandler) GetCompanySSOConfig(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	loginURL := ""
	if h.configInfo.CompanySSOEnabled() {
		f := h.configInfo.CompanySSO
		origin, _ := url.Parse(f.PublicOrigin)
		// Reuse the gateway's browser entry. common/login returns profile JSON,
		// so it is only suitable for the server-side identity exchange.
		q := url.Values{"scheme": {"https"}, "host": {"zzsso.zhuanspirit.com"}, "targetHost": {origin.Host}, "urlParam": {"/redirect?redirect=" + f.PublicOrigin + "%2Flogin"}}
		loginURL = "https://zzsso.zhuanspirit.com/login?" + q.Encode()
	}
	c.JSON(http.StatusOK, gin.H{"enabled": h.configInfo.CompanySSOEnabled(), "login_url": loginURL})
}

func (h *AuthHandler) CompanySSOExchange(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if !h.configInfo.CompanySSOEnabled() {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	// Same-origin POST prevents login CSRF and rejects cross-site form submissions.
	if c.GetHeader("Origin") != h.configInfo.CompanySSO.PublicOrigin || c.GetHeader("X-WeKnora-SSO") != "1" {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	svc, ok := h.userService.(interface {
		LoginWithCompanySSO(context.Context, []*http.Cookie) (*types.OIDCCallbackResponse, error)
	})
	if !ok {
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}
	response, err := svc.LoginWithCompanySSO(c.Request.Context(), c.Request.Cookies())
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, response)
}
