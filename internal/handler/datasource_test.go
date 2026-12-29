package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/core"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type stubDataSourceService struct {
	interfaces.DataSourceService
	getSyncLogs        func(ctx context.Context, dsID string, limit int, offset int) ([]*types.SyncLog, error)
	getDataSource      func(ctx context.Context, id string) (*types.DataSource, error)
	validateWikiParent func(
		link string, source *types.DataSource, credentials map[string]interface{},
	) (types.Resource, error)
	validateWikiParents func(
		links []string, source *types.DataSource, credentials map[string]interface{},
	) ([]types.Resource, error)
}

func (s *stubDataSourceService) GetSyncLogs(ctx context.Context, dsID string, limit int, offset int) ([]*types.SyncLog, error) {
	if s.getSyncLogs != nil {
		return s.getSyncLogs(ctx, dsID, limit, offset)
	}
	return nil, nil
}

func (s *stubDataSourceService) GetDataSource(ctx context.Context, id string) (*types.DataSource, error) {
	if s.getDataSource != nil {
		return s.getDataSource(ctx, id)
	}
	return nil, nil
}

func (s *stubDataSourceService) ValidateFeishuWikiParent(
	_ context.Context, link string, source *types.DataSource, credentials map[string]interface{},
) (types.Resource, error) {
	return s.validateWikiParent(link, source, credentials)
}

func (s *stubDataSourceService) ValidateFeishuWikiParents(
	_ context.Context, links []string, source *types.DataSource, credentials map[string]interface{}, _ ...string,
) ([]types.Resource, error) {
	return s.validateWikiParents(links, source, credentials)
}

type stubKBServiceForDS struct {
	interfaces.KnowledgeBaseService
	getByID func(ctx context.Context, id string) (*types.KnowledgeBase, error)
}

func (s *stubKBServiceForDS) GetKnowledgeBaseByID(ctx context.Context, id string) (*types.KnowledgeBase, error) {
	if s.getByID != nil {
		return s.getByID(ctx, id)
	}
	return nil, nil
}

func newDataSourceTestRouter(h *DataSourceHandler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(errorCapture())
	r.Use(func(c *gin.Context) {
		if tenantID, ok := c.Request.Context().Value(types.TenantIDContextKey).(uint64); ok {
			c.Set(types.TenantIDContextKey.String(), tenantID)
		}
		c.Next()
	})
	r.GET("/datasource/:id/logs", h.GetSyncLogs)
	r.POST("/datasource/validate-feishu-wiki-parent", h.ValidateFeishuWikiParent)
	return r
}

func TestValidateFeishuWikiParentChecksSavedSourceOwnership(t *testing.T) {
	const parentURL = "https://example.feishu.cn/wiki/parent-node"
	for _, tc := range []struct {
		name       string
		tenantID   uint64
		payload    string
		wantStatus int
	}{
		{"owned source", 7, `,"data_source_id":"wiki-source"`, http.StatusOK},
		{"other tenant", 8, `,"data_source_id":"wiki-source"`, http.StatusForbidden},
		{"anonymous", 0, `,"data_source_id":"wiki-source"`, http.StatusUnauthorized},
		{
			"new credentials", 7, `,"knowledge_base_id":"private-kb","credentials":{"app_id":"cli_example"}`,
			http.StatusOK,
		},
		{"no scope", 7, "", http.StatusBadRequest},
		{
			"replacement credentials", 7, `,"data_source_id":"wiki-source","credentials":{"app_id":"cli_example"}`,
			http.StatusOK,
		},
		{"different configurator", 7, `,"data_source_id":"another-source"`, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var checked bool
			handler := &DataSourceHandler{
				service: &stubDataSourceService{
					getDataSource: func(_ context.Context, id string) (*types.DataSource, error) {
						source := &types.DataSource{
							ID: id, TenantID: 7, KnowledgeBaseID: "private-kb", Type: types.ConnectorTypeFeishu,
						}
						if id == "another-source" {
							source.FeishuUserID = "another-user"
						}
						return source, nil
					},
					validateWikiParent: func(
						link string, source *types.DataSource, credentials map[string]interface{},
					) (types.Resource, error) {
						checked = true
						if link != parentURL || (source == nil && len(credentials) == 0) {
							t.Errorf("expected parent URL and saved or replacement credentials")
						}
						return types.Resource{ExternalID: "12345:parent-node", Name: "PRD", URL: link}, nil
					},
				},
				kbService: &stubKBServiceForDS{
					getByID: func(_ context.Context, id string) (*types.KnowledgeBase, error) {
						return &types.KnowledgeBase{ID: id, TenantID: 7}, nil
					},
				},
			}
			router := newDataSourceTestRouter(handler)
			request := httptest.NewRequest(http.MethodPost, "/datasource/validate-feishu-wiki-parent",
				strings.NewReader(`{"parent_url":"`+parentURL+`"`+tc.payload+`}`))
			request = withFeishuWikiWebContext(request, tc.tenantID)
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != tc.wantStatus || checked != (tc.wantStatus == http.StatusOK) {
				t.Errorf("status = %d, called validator = %t, want status %d: %s",
					response.Code, checked, tc.wantStatus, response.Body)
			}
		})
	}
}

func TestValidateFeishuWikiParentReportsPermissionWithoutUpstreamDetails(t *testing.T) {
	kbService := &stubKBServiceForDS{getByID: func(_ context.Context, id string) (*types.KnowledgeBase, error) {
		return &types.KnowledgeBase{ID: id, TenantID: 7}, nil
	}}
	handler := &DataSourceHandler{kbService: kbService, service: &stubDataSourceService{
		validateWikiParent: func(string, *types.DataSource, map[string]interface{}) (types.Resource, error) {
			return types.Resource{}, fmt.Errorf("get wiki node: %w", &core.APIError{
				Code: core.WikiNodeReadDeniedCode, Message: `status=400 body={"log_id":"upstream-details"}`,
			})
		},
	}}
	request := httptest.NewRequest(http.MethodPost, "/datasource/validate-feishu-wiki-parent", strings.NewReader(
		`{"parent_url":"https://example.feishu.cn/wiki/parent-node",`+
			`"knowledge_base_id":"private-kb","credentials":{"app_id":"cli_example"}}`,
	))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	newDataSourceTestRouter(handler).ServeHTTP(response, withFeishuWikiWebContext(request, 7))
	var payload map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusBadRequest || payload["code"] != "feishu_wiki_read_denied" ||
		payload["error"] == "" || strings.Contains(response.Body.String(), "upstream-details") {
		t.Fatalf("unexpected validation response: %d %s", response.Code, response.Body)
	}
}

func withFeishuWikiWebContext(req *http.Request, tenantID uint64) *http.Request {
	ctx := withDSCtx(req, tenantID).Context()
	ctx = context.WithValue(ctx, types.UserIDContextKey, "configurator")
	return req.WithContext(types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb))
}

func TestValidateFeishuWikiParentAcceptsBatchWithOneCredentialSet(t *testing.T) {
	called := 0
	kbService := &stubKBServiceForDS{getByID: func(_ context.Context, id string) (*types.KnowledgeBase, error) {
		return &types.KnowledgeBase{ID: id, TenantID: 7}, nil
	}}
	router := newDataSourceTestRouter(&DataSourceHandler{kbService: kbService, service: &stubDataSourceService{
		validateWikiParents: func(
			links []string, source *types.DataSource, credentials map[string]interface{},
		) ([]types.Resource, error) {
			called++
			if len(links) != 2 || source != nil || credentials["app_id"] != "example" {
				t.Fatalf("expected two links and a single credential set")
			}
			if links[0] == links[1] {
				return nil, &datasource.FeishuWikiScopeError{Message: "第 2 条飞书父文档链接已包含在第 1 条链接的同步范围内，请移除重复项"}
			}
			return []types.Resource{{ExternalID: "12345:first"}, {ExternalID: "12345:second"}}, nil
		},
	}})
	for _, tc := range []struct {
		payload string
		status  int
		code    string
	}{
		{
			`"parent_urls":["https://example.feishu.cn/wiki/first","https://example.feishu.cn/wiki/second"]`,
			http.StatusOK, "",
		},
		{
			`"parent_urls":["https://example.feishu.cn/wiki/first","https://example.feishu.cn/wiki/first"]`,
			http.StatusBadRequest, "feishu_wiki_scope_conflict",
		},
		{
			`"parent_url":"https://example.feishu.cn/wiki/first",` +
				`"parent_urls":["https://example.feishu.cn/wiki/second"]`,
			http.StatusBadRequest, "",
		},
		{`"parent_urls":[]`, http.StatusBadRequest, ""},
	} {
		payload := `{"knowledge_base_id":"private-kb","credentials":{"app_id":"example"},` + tc.payload + `}`
		request := httptest.NewRequest(http.MethodPost, "/datasource/validate-feishu-wiki-parent",
			strings.NewReader(payload))
		request = withFeishuWikiWebContext(request, 7)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != tc.status {
			t.Fatalf("status = %d, want %d: %s", response.Code, tc.status, response.Body)
		}
		if tc.status == http.StatusOK {
			var result struct{ Data []types.Resource }
			err := json.Unmarshal(response.Body.Bytes(), &result)
			if err != nil || len(result.Data) != 2 || result.Data[1].ExternalID != "12345:second" {
				t.Fatalf("expected a resource list: %s", response.Body)
			}
		}
		body := response.Body.String()
		if tc.code != "" && (!strings.Contains(body, tc.code) || !strings.Contains(body, "已包含")) {
			t.Fatalf("expected scope conflict details: %s", response.Body)
		}
	}
	if called != 2 {
		t.Fatalf("called batch validation %d times, want 2", called)
	}
}

func withDSCtx(req *http.Request, tenantID uint64) *http.Request {
	ctx := req.Context()
	ctx = context.WithValue(ctx, types.TenantIDContextKey, tenantID)
	return req.WithContext(ctx)
}

func TestDataSource_GetSyncLogs_ValidLimitWithinBounds(t *testing.T) {
	var capturedLimit, capturedOffset int
	dsSvc := &stubDataSourceService{
		getDataSource: func(_ context.Context, id string) (*types.DataSource, error) {
			return &types.DataSource{ID: id, KnowledgeBaseID: "kb1"}, nil
		},
		getSyncLogs: func(_ context.Context, _ string, limit int, offset int) ([]*types.SyncLog, error) {
			capturedLimit = limit
			capturedOffset = offset
			return []*types.SyncLog{
				{ID: "log1", DataSourceID: "ds1"},
			}, nil
		},
	}
	kbSvc := &stubKBServiceForDS{
		getByID: func(_ context.Context, _ string) (*types.KnowledgeBase, error) {
			return &types.KnowledgeBase{ID: "kb1", TenantID: 1}, nil
		},
	}
	h := NewDataSourceHandler(dsSvc, kbSvc)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/datasource/ds1/logs?limit=50&offset=25", nil)
	req = withDSCtx(req, 1)
	newDataSourceTestRouter(h).ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	if capturedLimit != 50 {
		t.Fatalf("expected limit=50, got %d", capturedLimit)
	}
	if capturedOffset != 25 {
		t.Fatalf("expected offset=25, got %d", capturedOffset)
	}
}

func TestDataSource_GetSyncLogs_LimitExceedingMaximum(t *testing.T) {
	dsSvc := &stubDataSourceService{
		getDataSource: func(_ context.Context, id string) (*types.DataSource, error) {
			return &types.DataSource{ID: id, KnowledgeBaseID: "kb1"}, nil
		},
		getSyncLogs: func(_ context.Context, _ string, _ int, _ int) ([]*types.SyncLog, error) {
			t.Fatalf("service must not be called when limit exceeds maximum")
			return nil, nil
		},
	}
	kbSvc := &stubKBServiceForDS{
		getByID: func(_ context.Context, _ string) (*types.KnowledgeBase, error) {
			return &types.KnowledgeBase{ID: "kb1", TenantID: 1}, nil
		},
	}
	h := NewDataSourceHandler(dsSvc, kbSvc)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/datasource/ds1/logs?limit=999", nil)
	req = withDSCtx(req, 1)
	newDataSourceTestRouter(h).ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for limit > 100, got %d body=%s", w.Code, w.Body.String())
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	errMsg, ok := resp["error"].(string)
	if !ok || errMsg == "" {
		t.Fatalf("expected error message in response")
	}
	if errMsg != "limit must be between 1 and 100" {
		t.Fatalf("expected specific error message, got %q", errMsg)
	}
}

func TestDataSource_GetSyncLogs_MissingLimitDefaultsCorrectly(t *testing.T) {
	var capturedLimit, capturedOffset int
	dsSvc := &stubDataSourceService{
		getDataSource: func(_ context.Context, id string) (*types.DataSource, error) {
			return &types.DataSource{ID: id, KnowledgeBaseID: "kb1"}, nil
		},
		getSyncLogs: func(_ context.Context, _ string, limit int, offset int) ([]*types.SyncLog, error) {
			capturedLimit = limit
			capturedOffset = offset
			return []*types.SyncLog{}, nil
		},
	}
	kbSvc := &stubKBServiceForDS{
		getByID: func(_ context.Context, _ string) (*types.KnowledgeBase, error) {
			return &types.KnowledgeBase{ID: "kb1", TenantID: 1}, nil
		},
	}
	h := NewDataSourceHandler(dsSvc, kbSvc)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/datasource/ds1/logs", nil)
	req = withDSCtx(req, 1)
	newDataSourceTestRouter(h).ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	if capturedLimit != 10 {
		t.Fatalf("expected default limit=10, got %d", capturedLimit)
	}
	if capturedOffset != 0 {
		t.Fatalf("expected default offset=0 (page 1), got %d", capturedOffset)
	}
}

func TestDataSource_GetSyncLogs_NonNumericLimitRejected(t *testing.T) {
	dsSvc := &stubDataSourceService{
		getDataSource: func(_ context.Context, id string) (*types.DataSource, error) {
			return &types.DataSource{ID: id, KnowledgeBaseID: "kb1"}, nil
		},
		getSyncLogs: func(_ context.Context, _ string, _ int, _ int) ([]*types.SyncLog, error) {
			t.Fatalf("service must not be called with non-numeric limit")
			return nil, nil
		},
	}
	kbSvc := &stubKBServiceForDS{
		getByID: func(_ context.Context, _ string) (*types.KnowledgeBase, error) {
			return &types.KnowledgeBase{ID: "kb1", TenantID: 1}, nil
		},
	}
	h := NewDataSourceHandler(dsSvc, kbSvc)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/datasource/ds1/logs?limit=abc", nil)
	req = withDSCtx(req, 1)
	newDataSourceTestRouter(h).ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-numeric limit, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestDataSource_GetSyncLogs_ZeroLimitRejected(t *testing.T) {
	dsSvc := &stubDataSourceService{
		getDataSource: func(_ context.Context, id string) (*types.DataSource, error) {
			return &types.DataSource{ID: id, KnowledgeBaseID: "kb1"}, nil
		},
		getSyncLogs: func(_ context.Context, _ string, _ int, _ int) ([]*types.SyncLog, error) {
			t.Fatalf("service must not be called with limit=0")
			return nil, nil
		},
	}
	kbSvc := &stubKBServiceForDS{
		getByID: func(_ context.Context, _ string) (*types.KnowledgeBase, error) {
			return &types.KnowledgeBase{ID: "kb1", TenantID: 1}, nil
		},
	}
	h := NewDataSourceHandler(dsSvc, kbSvc)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/datasource/ds1/logs?limit=0", nil)
	req = withDSCtx(req, 1)
	newDataSourceTestRouter(h).ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for limit=0, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestDataSource_GetSyncLogs_NegativeLimitRejected(t *testing.T) {
	dsSvc := &stubDataSourceService{
		getDataSource: func(_ context.Context, id string) (*types.DataSource, error) {
			return &types.DataSource{ID: id, KnowledgeBaseID: "kb1"}, nil
		},
		getSyncLogs: func(_ context.Context, _ string, _ int, _ int) ([]*types.SyncLog, error) {
			t.Fatalf("service must not be called with negative limit")
			return nil, nil
		},
	}
	kbSvc := &stubKBServiceForDS{
		getByID: func(_ context.Context, _ string) (*types.KnowledgeBase, error) {
			return &types.KnowledgeBase{ID: "kb1", TenantID: 1}, nil
		},
	}
	h := NewDataSourceHandler(dsSvc, kbSvc)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/datasource/ds1/logs?limit=-5", nil)
	req = withDSCtx(req, 1)
	newDataSourceTestRouter(h).ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for negative limit, got %d body=%s", w.Code, w.Body.String())
	}
}
