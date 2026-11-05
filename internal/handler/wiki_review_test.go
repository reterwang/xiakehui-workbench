package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type reviewKBFixture struct {
	interfaces.KnowledgeBaseService
}

func (reviewKBFixture) GetKnowledgeBaseByID(context.Context, string) (*types.KnowledgeBase, error) {
	return &types.KnowledgeBase{ID: "kb", TenantID: 1, Type: types.KnowledgeBaseTypeWiki, IndexingStrategy: types.IndexingStrategy{WikiEnabled: true}}, nil
}

type reviewMemberFixture struct {
	interfaces.TenantMemberRepository
}

func (reviewMemberFixture) Get(_ context.Context, userID string, _ uint64) (*types.TenantMember, error) {
	if userID != "viewer" {
		return nil, nil
	}
	return &types.TenantMember{UserID: userID, TenantID: 1, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive}, nil
}
func TestWikiReviewMemberBoundaryAndHTTPFlow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.WikiFolder{}, &types.WikiPage{}, &types.WikiPageRevision{}))
	svc := service.NewWikiPageService(repository.NewWikiPageRepository(db), nil, nil, nil, nil, nil)
	page, err := svc.CreatePage(context.Background(), &types.WikiPage{TenantID: 1, KnowledgeBaseID: "kb", Slug: "concept/rule", Title: "规则", PageType: "concept", Content: "旧规则"})
	require.NoError(t, err)
	page.Content = "新规则"
	_, err = svc.UpdatePage(context.Background(), page)
	require.NoError(t, err)
	h := &WikiPageHandler{wikiService: svc, kbService: reviewKBFixture{}, memberRepo: reviewMemberFixture{}}
	request := func(caller types.Caller, principal types.Principal, method, path, body string) *httptest.ResponseRecorder {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			ctx := types.WithCaller(c.Request.Context(), caller)
			ctx = types.WithPrincipal(ctx, principal)
			c.Request = c.Request.WithContext(ctx)
			c.Set(types.TenantIDContextKey.String(), uint64(1))
		})
		r.GET("/knowledgebase/:kb_id/wiki/changes", h.ListWikiChanges)
		r.GET("/knowledgebase/:kb_id/wiki/revisions/*slug", h.ListRevisions)
		r.POST("/knowledgebase/:kb_id/wiki/review", h.ReviewWikiRevision)
		r.PUT("/knowledgebase/:kb_id/wiki/pages/*slug", h.UpdatePage)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/knowledgebase/kb/wiki/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(rec, req)
		return rec
	}
	member := types.Caller{TenantID: 1, UserID: "viewer", Role: types.TenantRoleViewer}
	web := types.Principal{Type: types.PrincipalWebUser, ID: "viewer"}
	const approve = `{"slug":"concept/rule","version":2,"published_version":1,"action":"approve"}`
	for _, tc := range []struct {
		name      string
		caller    types.Caller
		principal types.Principal
	}{
		{"other workspace", types.Caller{TenantID: 2, UserID: "outsider"}, web},
		{"non member administrator", types.Caller{TenantID: 1, UserID: "admin", Role: types.TenantRoleAdmin}, types.Principal{Type: types.PrincipalWebUser, ID: "admin"}},
		{"anonymous", types.Caller{TenantID: 1}, web},
		{"API key", member, types.Principal{Type: types.PrincipalAPITenant, ID: "1"}},
		{"agent acting for user", member, types.Principal{Type: types.PrincipalWebUser, ID: "viewer", ActingVia: "agent"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, http.StatusForbidden, request(tc.caller, tc.principal, "GET", "changes", "").Code)
			require.Equal(t, http.StatusForbidden, request(tc.caller, tc.principal, "POST", "review", approve).Code)
			require.Equal(t, http.StatusNotFound, request(tc.caller, tc.principal, "GET", "revisions/concept/rule?version=2", "").Code)
		})
	}
	rec := request(member, web, "GET", "changes?state=pending", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"review_state":"pending"`)
	require.Equal(t, http.StatusOK, request(member, web, "GET", "revisions/concept/rule?version=2", "").Code)
	require.Equal(t, http.StatusBadRequest, request(member, web, "POST", "review", `{"slug":"concept/rule","version":2,"published_version":1,"action":"reject"}`).Code)
	// A stale editor must not silently overwrite the newer proposal.
	require.Equal(t, http.StatusConflict, request(member, web, "PUT", "pages/concept/rule", `{"content":"过期编辑","version":1,"review_version":0}`).Code)
	require.Equal(t, http.StatusOK, request(member, web, "POST", "review", approve).Code)
	require.Equal(t, http.StatusConflict, request(member, web, "POST", "review", approve).Code)
	stored, err := svc.GetPageBySlug(context.Background(), "kb", "concept/rule")
	require.NoError(t, err)
	require.Equal(t, "新规则", stored.Content)
	rec = request(member, web, "GET", "revisions/concept/rule", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"reviewer_id":"viewer"`)
}
