package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/userauth"
	"github.com/Tencent/WeKnora/internal/feishucli"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestMyFeishuConnectionRequiresActiveWebMemberAndDoesNotExposeCredentials(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	for _, q := range []string{
		`CREATE TABLE users(id TEXT PRIMARY KEY,is_active BOOLEAN,deleted_at DATETIME)`,
		`CREATE TABLE tenants(id INTEGER PRIMARY KEY,status TEXT,deleted_at DATETIME)`,
		`CREATE TABLE tenant_members(id INTEGER PRIMARY KEY,tenant_id INTEGER,
			user_id TEXT,status TEXT,deleted_at DATETIME)`,
		`INSERT INTO users(id,is_active) VALUES('member',true)`,
		`INSERT INTO tenants(id,status) VALUES(7,'active'),(8,'active')`,
		`INSERT INTO tenant_members(tenant_id,user_id,status) VALUES(7,'member','active')`,
	} {
		require.NoError(t, db.Exec(q).Error)
	}
	h := NewFeishuConnectionHandler(feishucli.NewService(db, userauth.NewService(db)))
	ctx := types.WithPrincipal(context.Background(), types.Principal{Type: types.PrincipalWebUser, ID: "member"})
	ctx = types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
	ctx = types.WithCaller(ctx, types.Caller{TenantID: 7, UserID: "member"})
	invoke := func(ctx context.Context, method, route, body string, handle gin.HandlerFunc) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(method, route, strings.NewReader(body)).WithContext(ctx)
		c.Request.Header.Set("Content-Type", "application/json")
		handle(c)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		return w
	}
	w := invoke(ctx, http.MethodGet, "/api/v1/me/feishu", "", h.Status)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"enabled":false`)
	for _, secret := range []string{"app_secret", "access_token", "refresh_token", "client_fingerprint"} {
		require.NotContains(t, w.Body.String(), secret)
	}
	for _, invalid := range []context.Context{
		context.Background(),
		types.WithPrincipalAuthSource(ctx, "api_key"),
		types.WithCaller(ctx, types.Caller{TenantID: 8, UserID: "member"}),
	} {
		for _, handle := range []gin.HandlerFunc{
			h.Status, h.Start, h.Poll, h.Disconnect, h.Files, h.Permissions, h.DocumentRequest, h.StartDocumentRequest,
		} {
			w = invoke(invalid, http.MethodPost, "/api/v1/me/feishu", `{}`, handle)
			require.Equal(t, http.StatusForbidden, w.Code)
		}
	}
	w = invoke(ctx, http.MethodPost, "/api/v1/me/feishu/start", "", h.Start)
	require.Equal(t, http.StatusBadRequest, w.Code)
	for _, body := range []string{`{"mode":"everything"}`, `{"mode":"selected","scopes":"im:message:read"}`} {
		w = invoke(ctx, http.MethodPost, "/api/v1/me/feishu/start", body, h.Start)
		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Contains(t, w.Body.String(), "无效的飞书授权请求")
	}
	w = invoke(ctx, http.MethodGet, "/api/v1/me/feishu/authorization/not-found", "", h.DocumentRequest)
	require.Equal(t, http.StatusNotFound, w.Code)
	w = invoke(ctx, http.MethodPost, "/api/v1/me/feishu/authorization/not-found", "", h.StartDocumentRequest)
	require.Equal(t, http.StatusBadRequest, w.Code)
	w = invoke(ctx, http.MethodPost, "/api/v1/me/feishu/poll", `{}`, h.Poll)
	require.Equal(t, http.StatusBadRequest, w.Code)
	w = invoke(ctx, http.MethodPost, "/api/v1/me/feishu/poll", `{"attempt":"other-user-attempt"}`, h.Poll)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"state":"expired"`)
	w = invoke(ctx, http.MethodGet, "/api/v1/me/feishu/permissions", "", h.Permissions)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), "docx:document:create")
	require.NotContains(t, w.Body.String(), "im:message")
}
