package wiki

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/core"
	"github.com/Tencent/WeKnora/internal/types"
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

func newParentWikiServer(
	t *testing.T, parentStatus, parentCode, childrenCode int, hasChildren, showChildren bool,
) *core.Config {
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
		if parentStatus != 0 {
			w.WriteHeader(parentStatus)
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
	for _, node := range []core.WikiNode{parent, rootChild, grandchild} {
		downloadPath := "/open-apis/drive/v1/files/" + node.ObjToken + "/download"
		mux.HandleFunc(downloadPath, func(w http.ResponseWriter, _ *http.Request) {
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

func TestWikiSinglePageDoesNotListOrSyncChildren(t *testing.T) {
	ctx := context.Background()
	connector := NewConnector(core.RegionLark)
	for _, hasChildren := range []bool{false, true} {
		// A child-list permission error must not affect the selected page.
		server := newParentWikiServer(t, 0, 0, 131006, hasChildren, false)
		config := makeConfig(server, []string{"12345:parent-node"})
		config.Settings = map[string]interface{}{
			parentLinkSetting:                wikiParentTestURL,
			types.FeishuWikiLinkModesSetting: []string{types.FeishuWikiSinglePage},
		}
		require.NoError(t, connector.Validate(ctx, config))
		items, cursor, err := connector.FetchIncremental(ctx, config, nil)
		require.NoError(t, err)
		require.Len(t, items, 1)
		require.Equal(t, "parent-node", items[0].ExternalID)
		require.Equal(t, "12345:parent-node", items[0].SourceResourceID)
		items, _, err = connector.FetchIncremental(ctx, config, cursor)
		require.NoError(t, err)
		require.Empty(t, items)
	}
}

func TestResolveParentResourceChecksNodeAndChildAccess(t *testing.T) {
	for _, tc := range []struct {
		name, errorText                        string
		parentStatus, parentCode, childrenCode int
		hasChildren, showChildren              bool
	}{
		{name: "readable_parent", hasChildren: true, showChildren: true},
		{name: "empty_parent"},
		{name: "parent_denied", parentCode: 131006, errorText: "cannot read the Feishu parent page"},
		{
			name: "parent_denied_http_400", parentStatus: http.StatusBadRequest, parentCode: 131006,
			errorText: "cannot read the Feishu parent page",
		},
		{name: "list_denied", hasChildren: true, childrenCode: 131006, errorText: "cannot list children"},
		{name: "children_hidden", hasChildren: true, errorText: "none are visible"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := newParentWikiServer(t, tc.parentStatus, tc.parentCode, tc.childrenCode,
				tc.hasChildren, tc.showChildren)
			connector := NewConnector(core.RegionLark)
			resource, err := connector.ResolveParentResource(context.Background(), makeConfig(server, nil),
				wikiParentTestURL+"?from=copy")
			if tc.errorText != "" {
				require.ErrorContains(t, err, tc.errorText)
				if tc.parentCode != 0 || tc.childrenCode != 0 {
					var apiError *core.APIError
					require.ErrorAs(t, err, &apiError)
					require.Equal(t, 131006, apiError.Code)
				}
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
	server := newParentWikiServer(t, 0, 0, 0, true, true)
	connector := NewConnector(core.RegionLark)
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

	for _, invalidIDs := range [][]string{
		nil, {"12345"}, {"12345:other"}, {"12345:parent-node", "12345:outside-parent"},
	} {
		_, err = connector.FetchAll(ctx, config, invalidIDs)
		require.ErrorContains(t, err, "must contain only the validated parent page")
	}
}

func TestWikiMultipleParentsValidateAndSyncSeparateSubtrees(t *testing.T) {
	const baseURL = "https://team.feishu.cn/wiki/"
	nodes := map[string]core.WikiNode{
		"shared": {NodeToken: "shared", Title: "业务空间", SpaceID: "12345", HasChild: true},
		"prd":    {NodeToken: "prd", Title: "产品文档", SpaceID: "12345", ParentNodeID: "shared", HasChild: true},
		"nested": {
			NodeToken: "nested", Title: "流程", SpaceID: "12345",
			ParentNodeID: "prd", HasChild: true, ObjType: "folder",
		},
		"meeting": {NodeToken: "meeting", Title: "会议纪要", SpaceID: "12345", ParentNodeID: "shared", HasChild: true},
		"spec": fileNode("spec", "流程.pdf", func(node *core.WikiNode) {
			node.SpaceID, node.ParentNodeID = "12345", "nested"
		}),
		"notes": fileNode("notes", "纪要.pdf", func(node *core.WikiNode) {
			node.SpaceID, node.ParentNodeID = "12345", "meeting"
		}),
		"same-title": {NodeToken: "same-title", Title: " 产品文档. ", SpaceID: "12345", ParentNodeID: "shared"},
		"invalid":    {NodeToken: "invalid", Title: "..", SpaceID: "12345", ParentNodeID: "shared"},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/open-apis/auth/v3/tenant_access_token/internal", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, core.TokenResponse{TenantAccessToken: "fake-token", Expire: 7200})
	})
	mux.HandleFunc("/open-apis/wiki/v2/spaces/get_node", func(w http.ResponseWriter, r *http.Request) {
		if node, ok := nodes[r.URL.Query().Get("token")]; ok {
			writeJSON(w, core.WikiNodeInfoResponse{Data: core.WikiNodeInfoData{Node: node}})
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/open-apis/wiki/v2/spaces/12345/nodes", func(w http.ResponseWriter, r *http.Request) {
		var children []core.WikiNode
		for _, node := range nodes {
			if node.ParentNodeID == r.URL.Query().Get("parent_node_token") {
				children = append(children, node)
			}
		}
		writeJSON(w, core.WikiNodeListResponse{Data: core.WikiNodeListData{Items: children}})
	})
	for _, node := range []core.WikiNode{nodes["spec"], nodes["notes"]} {
		downloadPath := "/open-apis/drive/v1/files/" + node.ObjToken + "/download"
		mux.HandleFunc(downloadPath, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("document"))
		})
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	connector := NewConnector(core.RegionLark)
	clientConfig := &core.Config{AppID: "test-app", AppSecret: "test-secret", BaseURL: server.URL}
	config := makeConfig(clientConfig, []string{"12345:prd", "12345:meeting"})
	links := []string{baseURL + "prd", baseURL + "meeting"}
	ctx := context.Background()
	parents, err := connector.ResolveParentResources(ctx, config, links)
	require.NoError(t, err)
	require.Len(t, parents, 2)
	require.Equal(t, "产品文档", parents[0].Name)
	require.Equal(t, "会议纪要", parents[1].Name)
	config.Settings = map[string]interface{}{types.FeishuWikiParentURLsSetting: []interface{}{links[0], links[1]}}
	require.NoError(t, connector.Validate(ctx, config))
	items, cursor, err := connector.FetchIncremental(ctx, config, nil)
	require.NoError(t, err)
	paths := make(map[string]string)
	for _, item := range items {
		paths[item.SourceResourceID] = item.FileName
	}
	require.Len(t, items, 2)
	require.Equal(t, map[string]string{"12345:prd": "产品文档/流程/流程.pdf", "12345:meeting": "会议纪要/纪要.pdf"}, paths)
	items, _, err = connector.FetchIncremental(ctx, config, cursor)
	require.NoError(t, err)
	require.Empty(t, items)

	for _, tc := range []struct {
		links []string
		want  string
	}{
		{[]string{baseURL + "prd", baseURL + "prd?from=copy"}, "第 2 条飞书父文档链接已包含在第 1 条"},
		{[]string{baseURL + "spec", baseURL + "prd"}, "第 1 条飞书父文档链接已包含在第 2 条"},
		{[]string{baseURL + "prd", baseURL + "unreadable"}, "第 2 条飞书父文档链接：cannot read"},
		{[]string{baseURL + "prd", baseURL + "same-title"}, "对应同一个目录名"},
		{[]string{baseURL + "prd", baseURL + "invalid"}, "父文档名称不能作为目录名"},
	} {
		_, err := connector.ResolveParentResources(ctx, config, tc.links)
		require.ErrorContains(t, err, tc.want)
	}
	config.Settings[types.FeishuWikiParentURLsSetting] = []string{baseURL + "prd", baseURL + "prd?from=copy"}
	config.ResourceIDs[1] = "12345:prd"
	require.ErrorContains(t, connector.Validate(ctx, config), "已包含")
	config.Settings[types.FeishuWikiParentURLsSetting] = []string{baseURL + "prd", baseURL + "nested"}
	config.ResourceIDs[1] = "12345:nested"
	require.ErrorContains(t, connector.Validate(ctx, config), "已包含")
	_, err = connector.FetchAll(ctx, config, config.ResourceIDs)
	require.ErrorContains(t, err, "已包含")
}
