package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/userauth"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestFeishuWikiDefaultAppResolutionPreservesLegacyAndRejectsOtherOwner(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", strings.Repeat("a", 32))
	t.Setenv("FEISHU_WIKI_APP_ID", "cli_shared_fixture")
	t.Setenv("FEISHU_WIKI_APP_SECRET", "server-only-fixture")
	t.Setenv("FEISHU_WIKI_APP_SECRET_FILE", "")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sources := &DataSourceHandler{
		kbService: &stubKBServiceForDS{getByID: func(context.Context, string) (*types.KnowledgeBase, error) {
			return &types.KnowledgeBase{ID: "kb", TenantID: 7}, nil
		}},
		service: &stubDataSourceService{getDataSource: func(_ context.Context, id string) (*types.DataSource, error) {
			owner := "alice"
			if id == "other" {
				owner = "bob"
			}
			return &types.DataSource{
				ID: id, KnowledgeBaseID: "kb", TenantID: 7, Type: types.ConnectorTypeFeishu, FeishuUserID: owner,
				Config: types.JSON(`{"credentials":{"app_id":"cli_legacy_fixture",` +
					`"app_secret":"legacy-fixture"},"settings":{},"resource_ids":[]}`),
			}, nil
		}},
	}
	h := NewFeishuWikiOAuthHandler(userauth.NewConfiguredService(db, nil), sources)
	for _, tc := range []struct {
		body, id string
		valid    bool
	}{
		{`{"knowledge_base_id":"kb"}`, "cli_shared_fixture", true},
		{`{"data_source_id":"legacy"}`, "cli_legacy_fixture", true},
		{`{"data_source_id":"other"}`, "", false},
	} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodPost, "/status", strings.NewReader(tc.body))
		app, browser, ok := h.app(c, 7, "alice")
		require.Equal(t, tc.valid, ok)
		if tc.valid {
			require.Equal(t, tc.id, app.ID)
			require.False(t, browser)
		} else {
			require.Equal(t, http.StatusForbidden, recorder.Code)
		}
		raw, err := json.Marshal(recorder.Body.String())
		require.NoError(t, err)
		require.NotContains(t, string(raw), "server-only-fixture")
		require.NotContains(t, string(raw), "legacy-fixture")
	}
}
