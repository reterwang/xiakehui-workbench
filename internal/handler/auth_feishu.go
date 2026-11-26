package handler

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
)

const feishuNonceCookie = "weknora_feishu_nonce"

func (h *AuthHandler) GetFeishuConfig(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"enabled": h.configInfo.FeishuEnabled()})
}

func (h *AuthHandler) GetFeishuURL(c *gin.Context) {
	if !h.configInfo.FeishuEnabled() {
		c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"message": "飞书登录未启用"})
		return
	}
	f := h.configInfo.FeishuAuth
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}
	encoded := base64.RawURLEncoding.EncodeToString(nonce[:])
	state, err := secutils.SignOIDCState(&secutils.OIDCStatePayload{Nonce: encoded, RedirectURI: f.RedirectURI})
	if err != nil {
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(feishuNonceCookie, encoded, 600, "/api/v1/auth/feishu", "", !f.LocalHTTPCallback(), true)
	query := url.Values{"client_id": {f.ClientID}, "response_type": {"code"}, "redirect_uri": {f.RedirectURI}, "state": {state}}
	// Use the complete flow documented for the embedded QR SDK. The newer
	// authorize/token APIs are not documented as compatible with this SDK.
	authorizationURL := "https://passport.feishu.cn/suite/passport/oauth/authorize?" + query.Encode()
	c.Header("Cache-Control", "no-store")
	// Match the documented flow's URL produced by Feishu QRLogin 1.0.3.
	qrURL := "https://passport.feishu.cn/suite/passport/sso/qr?goto=" +
		url.QueryEscape(authorizationURL) + "&sdk_version=1.0.3"
	c.JSON(http.StatusOK, gin.H{"authorization_url": authorizationURL, "qr_url": qrURL})
}

func (h *AuthHandler) FeishuCallback(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	fail := func(message string) {
		c.Redirect(http.StatusFound, "/login#oidc_error=feishu_login_failed&oidc_error_description="+url.QueryEscape(message))
	}
	if !h.configInfo.FeishuEnabled() {
		fail("飞书登录未启用")
		return
	}
	state, err := secutils.VerifyOIDCState(c.Query("state"))
	cookie, cookieErr := c.Cookie(feishuNonceCookie)
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(feishuNonceCookie, "", -1, "/api/v1/auth/feishu", "",
		!h.configInfo.FeishuAuth.LocalHTTPCallback(), true)
	if err != nil || cookieErr != nil || cookie == "" || state == nil || subtle.ConstantTimeCompare([]byte(cookie), []byte(state.Nonce)) != 1 || state.RedirectURI != h.configInfo.FeishuAuth.RedirectURI {
		fail("二维码已过期或登录状态无效，请刷新二维码后重试")
		return
	}
	if c.Query("error") != "" {
		fail("飞书授权已取消或未通过，请重新扫码")
		return
	}
	code := strings.TrimSpace(c.Query("code"))
	if code == "" {
		fail("未收到飞书授权码，请重新扫码")
		return
	}
	svc, ok := h.userService.(interface {
		LoginWithFeishu(context.Context, string) (*types.OIDCCallbackResponse, error)
	})
	if !ok {
		fail("飞书登录服务尚未就绪")
		return
	}
	response, err := svc.LoginWithFeishu(c.Request.Context(), code)
	if err != nil {
		fail(err.Error())
		return
	}
	if response == nil || !response.Success {
		fail("飞书登录失败，请重试")
		return
	}
	payload, err := encodeOIDCCallbackPayload(response)
	if err != nil {
		fail("无法创建登录状态，请重试")
		return
	}
	// Reuse the existing SPA callback consumer; fragments aren't sent as
	// request URLs or Referer headers. Never place credentials in a query.
	c.Redirect(http.StatusFound, "/login#oidc_result="+url.QueryEscape(payload))
}
