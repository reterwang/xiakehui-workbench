package handler

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

func (h *AuthHandler) GetCompanySSOConfig(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	loginURL := ""
	if h.configInfo.CompanySSOEnabled() {
		loginURL = companySSOLoginURL(h.configInfo.CompanySSO.PublicOrigin, "/sso")
	}
	c.JSON(http.StatusOK, gin.H{"enabled": h.configInfo.CompanySSOEnabled(), "login_url": loginURL})
}

func companySSOLoginURL(publicOrigin, callbackPath string) string {
	origin, _ := url.Parse(publicOrigin)
	callback := strings.ReplaceAll(callbackPath, "/", "%2F")
	query := url.Values{
		"scheme": {"https"}, "host": {"zzsso.zhuanspirit.com"}, "targetHost": {origin.Host},
		"urlParam": {"/redirect?redirect=" + publicOrigin + callback},
	}
	return "https://zzsso.zhuanspirit.com/login?" + query.Encode()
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
