package wiki

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/core"
	"github.com/stretchr/testify/require"
)

func TestParseWikiParentLink(t *testing.T) {
	for _, tc := range []struct{ input, canonical string }{
		{" https://TEAM.feishu.cn/wiki/parent-node/?from=copy#heading ", "https://team.feishu.cn/wiki/parent-node"},
		{"https://docs.doubao.com/wiki/parent-node", "https://docs.doubao.com/wiki/parent-node"},
	} {
		token, canonical, err := parseWikiParentLink(tc.input)
		require.NoError(t, err)
		require.Equal(t, "parent-node", token)
		require.Equal(t, tc.canonical, canonical)
	}
	for _, input := range []string{
		"", "parent-node", "http://team.feishu.cn/wiki/parent-node", "https://team.feishu.cn/docx/parent-node",
		"https://team.feishu.cn.example.org/wiki/parent-node", "https://user@team.feishu.cn/wiki/parent-node",
		"https://team.feishu.cn:444/wiki/parent-node", "https://team.feishu.cn/wiki/parent-node/another",
		"https://team.feishu.cn/wiki/parent-node%2Fanother",
	} {
		_, _, err := parseWikiParentLink(input)
		require.Error(t, err, input)
	}
}

func newParentWikiServer(t *testing.T, parentCode, childrenCode int, hasChildren, showChildren bool) *core.Config {
	t.Helper()
	parent := fileNode("parent-node", "PRD")
	parent.SpaceID, parent.ParentNodeID, parent.HasChild = "12345", "outside-parent", hasChildren
	rootChild := fileNode("level-one", "自营", func(node *core.WikiNode) { node.HasChild = true })
	grandchild := fileNode("level-two", "规格.pdf")
	mux := http.NewServeMux()
	mux.HandleFunc("/open-apis/auth/v3/tenant_access_token/internal", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, core.TokenResponse{TenantAccessToken: "fake-token", Expire: 7200})
	})
	mux.HandleFunc("/open-apis/wiki/v2/spaces/get_node", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") != parent.NodeToken {
			t.Errorf("requested unexpected wiki node: %s", r.URL.RawQuery)
			http.NotFound(w, r)
			return
		}
		writeJSON(w, core.WikiNodeInfoResponse{
			ApiResponse: core.ApiResponse{Code: parentCode},
			Data:        core.WikiNodeInfoData{Node: parent},
		})
	})
	mux.HandleFunc("/open-apis/wiki/v2/spaces/12345/nodes", func(w http.ResponseWriter, r *http.Request) {
		var nodes []core.WikiNode
		switch r.URL.Query().Get("parent_node_token") {
		case parent.NodeToken:
			if showChildren {
				nodes = []core.WikiNode{rootChild}
			}
		case rootChild.NodeToken:
			nodes = []core.WikiNode{grandchild}
		default:
			t.Errorf("requested nodes outside the selected subtree: %s", r.URL.RawQuery)
			http.NotFound(w, r)
			return
		}
		writeJSON(w, core.WikiNodeListResponse{
			ApiResponse: core.ApiResponse{Code: childrenCode},
			Data:        core.WikiNodeListData{Items: nodes},
		})
	})
	for _, node := range []core.WikiNode{rootChild, grandchild} {
		mux.HandleFunc("/open-apis/drive/v1/files/"+node.ObjToken+"/download", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("document"))
		})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern == "" {
			t.Errorf("unexpected API call: %s", r.URL.Path)
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return &core.Config{AppID: "test-app", AppSecret: "test-secret", BaseURL: server.URL}
}

const wikiParentTestURL = "https://team.feishu.cn/wiki/parent-node"

func TestResolveParentResourceChecksNodeAndChildAccess(t *testing.T) {
	for _, tc := range []struct {
		name, errorText           string
		parentCode, childrenCode  int
		hasChildren, showChildren bool
	}{
		{name: "readable_parent", hasChildren: true, showChildren: true},
		{name: "empty_parent"},
		{name: "parent_denied", parentCode: 131006, errorText: "cannot read the Feishu parent page"},
		{name: "list_denied", hasChildren: true, childrenCode: 131006, errorText: "cannot list children"},
		{name: "children_hidden", hasChildren: true, errorText: "none are visible"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := newParentWikiServer(t, tc.parentCode, tc.childrenCode, tc.hasChildren, tc.showChildren)
			connector := NewConnector(core.RegionFeishu)
			resource, err := connector.ResolveParentResource(context.Background(), makeConfig(server, nil), wikiParentTestURL+"?from=copy")
			if tc.errorText != "" {
				require.ErrorContains(t, err, tc.errorText)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "PRD", resource.Name)
			require.Equal(t, "12345:parent-node", resource.ExternalID)
			require.Equal(t, wikiParentTestURL, resource.URL)
			require.Equal(t, tc.showChildren, resource.HasChildren)
		})
	}
}

func TestWikiParentSyncFetchesOnlyDescendants(t *testing.T) {
	server := newParentWikiServer(t, 0, 0, true, true)
	connector := NewConnector(core.RegionFeishu)
	config := makeConfig(server, []string{"12345:parent-node"})
	config.Settings = map[string]interface{}{parentLinkSetting: wikiParentTestURL}
	ctx := context.Background()

	items, cursor, err := connector.FetchIncremental(ctx, config, nil)
	require.NoError(t, err)
	require.Len(t, items, 2)
	var files []string
	for _, item := range items {
		require.Equal(t, "12345:parent-node", item.SourceResourceID)
		require.Equal(t, "document", strings.TrimSpace(string(item.Content)))
		files = append(files, item.FileName)
	}
	require.ElementsMatch(t, []string{"PRD/自营", "PRD/自营/规格.pdf"}, files)

	items, _, err = connector.FetchIncremental(ctx, config, cursor)
	require.NoError(t, err)
	require.Empty(t, items)

	for _, invalidIDs := range [][]string{nil, {"12345"}, {"12345:other"}, {"12345:parent-node", "12345:outside-parent"}} {
		_, err = connector.FetchAll(ctx, config, invalidIDs)
		require.ErrorContains(t, err, "must contain only the validated parent page")
	}
}
