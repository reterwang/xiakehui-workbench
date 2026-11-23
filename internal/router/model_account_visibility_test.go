package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/handler/dto"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestModelAccountVisibilityRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "models.db")), &gorm.Config{})
	require.NoError(t, err)
	raw, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = raw.Close() })
	require.NoError(t, db.AutoMigrate(&types.Model{}, &types.PlatformModelDefaults{}, &types.User{}, &types.CustomAgent{}))
	require.NoError(t, db.Create(&types.PlatformModelDefaults{ID: 1, Prepared: true}).Error)
	addUser := func(id string, admin bool) {
		require.NoError(t, db.Create(&types.User{
			ID: id, Username: id, Email: id + "@example.test", TenantID: 10, IsSystemAdmin: admin, IsActive: true,
		}).Error)
	}
	addUser("platform-admin", true)
	addUser("alice", false)
	addUser("bob", false)
	require.NoError(t, db.Create(&types.Model{
		ID: "legacy", TenantID: 20, Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive,
		AccountVisibility: types.ModelAccountVisibility{Mode: types.ModelAccountVisibilityAll},
	}).Error)
	modelSvc := service.NewModelService(repository.NewModelRepository(db), nil, nil, nil, nil, nil)
	agents := service.NewCustomAgentService(repository.NewCustomAgentRepository(db), nil, nil, nil, nil, nil, nil, nil)
	agentHandler := handler.NewCustomAgentHandler(agents, nil, nil, nil, nil, service.HostSandboxManager{}, nil, nil)
	guards := &rbacGuards{cfg: &config.Config{}}
	router := gin.New()
	router.Use(middleware.ErrorHandler(), func(c *gin.Context) {
		c.Set(types.TenantIDContextKey.String(), types.MustTenantIDFromContext(c.Request.Context()))
	})
	api := router.Group("/api/v1")
	RegisterModelRoutes(api, handler.NewModelHandler(modelSvc), &handler.ModelCredentialsHandler{}, guards)
	RegisterCustomAgentRoutes(api, agentHandler, guards)
	RegisterPlatformManagementRoutes(api, RouterParams{
		PlatformManagementHandler: handler.NewPlatformManagementHandler(db), CustomAgentHandler: agentHandler,
	}, guards)

	request := func(actor string, workspace uint64, method, path, body string, code int) *httptest.ResponseRecorder {
		t.Helper()
		ctx := types.WithPrincipal(context.Background(), types.Principal{Type: types.PrincipalWebUser, ID: actor})
		ctx = context.WithValue(ctx, types.TenantIDContextKey, workspace)
		ctx = context.WithValue(ctx, types.UserIDContextKey, actor)
		ctx = context.WithValue(ctx, types.SystemAdminContextKey, actor == "platform-admin")
		ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleOwner)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		require.Equal(t, code, rec.Code, "%s %s as %s in %d: %s", method, path, actor, workspace, rec.Body.String())
		return rec
	}
	rulePath := func(id string) string { return "/system/admin/platform/models/" + id + "/account-visibility" }
	list := func(actor string, workspace uint64, want ...string) {
		t.Helper()
		res := request(actor, workspace, http.MethodGet, "/models", "", http.StatusOK)
		var response struct{ Data []dto.ModelResponse }
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &response))
		ids := make([]string, 0, len(response.Data))
		for _, model := range response.Data {
			ids = append(ids, model.ID)
		}
		require.ElementsMatch(t, want, ids, "model list for %s in workspace %d", actor, workspace)
		require.NotContains(t, res.Body.String(), "account_visibility")
	}
	createModel := func(name string) string {
		t.Helper()
		res := request("platform-admin", 10, http.MethodPost, "/models",
			`{"name":"`+name+`","type":"KnowledgeQA","source":"remote","parameters":{"provider":"openai"}}`, http.StatusCreated)
		var response struct{ Data dto.ModelResponse }
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &response))
		return response.Data.ID
	}
	assertRule := func(id, expected string) {
		t.Helper()
		res := request("platform-admin", 10, http.MethodGet, rulePath(id), "", http.StatusOK)
		require.JSONEq(t, `{"success":true,"data":`+expected+`}`, res.Body.String())
	}
	bind := func(actor string, workspace uint64, modelID string, code int) *httptest.ResponseRecorder {
		t.Helper()
		return request(actor, workspace, http.MethodPost, "/agents",
			`{"name":"agent","config":{"model_id":"`+modelID+`"}}`, code)
	}

	listed := createModel("Selected model")
	except := createModel("Excluded model")
	all := createModel("All accounts model")
	private := createModel("Unassigned model")
	assertRule(private, `{"mode":"include","user_ids":[]}`)
	list("platform-admin", 10, "legacy", listed, except, all, private)
	list("alice", 10, "legacy")
	request("alice", 10, http.MethodGet, "/models/"+private, "", http.StatusNotFound)
	bind("alice", 10, private, http.StatusBadRequest)
	request("alice", 10, http.MethodGet, rulePath(private), "", http.StatusForbidden)
	request("alice", 10, http.MethodPut, rulePath(private), `{"mode":"all"}`, http.StatusForbidden)
	request("platform-admin", 10, http.MethodPut, rulePath(listed), `{"mode":"include","user_ids":["future"]}`, http.StatusBadRequest)
	request("platform-admin", 10, http.MethodPut, rulePath(listed), `{"mode":"include","user_ids":["platform-admin"]}`, http.StatusBadRequest)
	request("platform-admin", 10, http.MethodPut, rulePath(listed), `{"mode":"unknown"}`, http.StatusBadRequest)
	request("platform-admin", 10, http.MethodPut, rulePath(listed), `{"mode":"include","user_ids":["alice","alice"]}`, http.StatusOK)
	request("platform-admin", 10, http.MethodPut, rulePath(except), `{"mode":"exclude","user_ids":["alice"]}`, http.StatusOK)
	request("platform-admin", 10, http.MethodPut, rulePath(all), `{"mode":"all"}`, http.StatusOK)
	assertRule(listed, `{"mode":"include","user_ids":["alice"]}`)
	assertRule(except, `{"mode":"exclude","user_ids":["alice"]}`)
	assertRule(all, `{"mode":"all","user_ids":[]}`)
	machineCtx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(10))
	machineCtx = types.WithPrincipal(machineCtx, types.Principal{Type: types.PrincipalAPITenant, ID: "alice"})
	var machineIDs []string
	machineModels, err := modelSvc.ListModels(machineCtx)
	require.NoError(t, err)
	for _, model := range machineModels {
		machineIDs = append(machineIDs, model.ID)
	}
	require.ElementsMatch(t, []string{"legacy", all}, machineIDs)
	request("platform-admin", 10, http.MethodPatch, "/models/"+listed, `{"display_name":"Renamed"}`, http.StatusOK)
	assertRule(listed, `{"mode":"include","user_ids":["alice"]}`)
	copied := request("platform-admin", 10, http.MethodPost, "/models/"+listed+"/copy", `{"display_name":"Copied model"}`, http.StatusCreated)
	var copyResult struct{ Data dto.ModelResponse }
	require.NoError(t, json.Unmarshal(copied.Body.Bytes(), &copyResult))
	assertRule(copyResult.Data.ID, `{"mode":"include","user_ids":[]}`)

	addUser("future", false)
	for _, workspace := range []uint64{10, 20} {
		list("alice", workspace, "legacy", listed, all)
		list("bob", workspace, "legacy", except, all)
		list("future", workspace, "legacy", except, all)
		bind("alice", workspace, listed, http.StatusCreated)
		bind("alice", workspace, except, http.StatusBadRequest)
		bind("bob", workspace, listed, http.StatusBadRequest)
		bind("bob", workspace, except, http.StatusCreated)
		bind("future", workspace, all, http.StatusCreated)
		bind("future", workspace, listed, http.StatusBadRequest)
		bind("future", workspace, except, http.StatusCreated)
	}
	bind("platform-admin", 10, private, http.StatusCreated)
	request("alice", 20, http.MethodGet, "/models/"+listed, "", http.StatusOK)
	request("bob", 20, http.MethodGet, "/models/"+listed, "", http.StatusNotFound)
	request("platform-admin", 10, http.MethodPut, "/system/admin/platform/model-defaults",
		`{"chat_model_id":"`+listed+`"}`, http.StatusOK)
	require.Contains(t, request("alice", 20, http.MethodGet, "/models/defaults", "", http.StatusOK).Body.String(), listed)
	require.NotContains(t, request("bob", 20, http.MethodGet, "/models/defaults", "", http.StatusOK).Body.String(), listed)
	defaultBinding := bind("bob", 20, "", http.StatusCreated)
	require.Contains(t, defaultBinding.Body.String(), `"model_id":"legacy"`)
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		_, declared := guards.apiKeyAuthorizer.Lookup(method, "/api/v1"+rulePath(listed))
		require.False(t, declared, "model account rules are not API-key routes")
	}
}
