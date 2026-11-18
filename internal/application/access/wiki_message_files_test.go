package access

import (
	"context"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

type wikiFileKBs struct{}

func (wikiFileKBs) GetKnowledgeBasesByIDsOnly(_ context.Context, ids []string) ([]*types.KnowledgeBase, error) {
	for _, id := range ids {
		if id == "shared" {
			return []*types.KnowledgeBase{{ID: "shared", TenantID: 2}}, nil
		}
	}
	return nil, nil
}

func TestMessageWikiFilesUsePageScopedEvidence(t *testing.T) {
	const ref = "resource://AbCdEfGhIjKlMnOpQrStUv"
	readPage := func(kb, body string) string {
		return "<wiki_page>\n<metadata>\n<knowledge_base_id>" + kb + "</knowledge_base_id>\n<link>[[concept/example|Example]]</link>\n</metadata>\n<content>\n" + body + "\n</content>\n</wiki_page>"
	}
	searchPage := func(kb, body string) string {
		return "<page>\n<knowledge_base_id>" + kb + "</knowledge_base_id>\n<link>[[concept/example|Example]]</link>\n<match_snippet>" + body + "</match_snippet>\n</page>"
	}
	for _, tc := range []struct {
		name, tool, output string
		failed, denied     bool
	}{
		{name: "wiki read", tool: "wiki_read_page", output: readPage("shared", "![figure]("+ref+")")},
		{name: "wiki search", tool: "wiki_search", output: "<search_results>" + searchPage("shared", ref) + "</search_results>"},
		{name: "markdown is not XML", tool: "wiki_read_page", output: readPage("shared", "x < y & z\n![figure]("+ref+")")},
		{name: "later page has its own scope", tool: "wiki_read_page", output: readPage("other", "no image") + readPage("shared", ref)},
		{name: "no sibling KB inheritance", tool: "wiki_read_page", output: readPage("shared", "no image") + readPage("other", ref), denied: true},
		{name: "no sibling search inheritance", tool: "wiki_search", output: searchPage("shared", "no image") + searchPage("other", ref), denied: true},
		{name: "handle prefix rejected", tool: "wiki_read_page", output: readPage("shared", ref+"x"), denied: true},
		{name: "failed tool rejected", tool: "wiki_read_page", output: readPage("shared", ref), failed: true, denied: true},
		{name: "unrelated tool rejected", tool: "read_file", output: readPage("shared", ref), denied: true},
		{name: "incomplete page rejected", tool: "wiki_read_page", output: strings.TrimSuffix(readPage("shared", ref), "</wiki_page>"), denied: true},
		{name: "body metadata rejected", tool: "wiki_read_page", output: "<wiki_page><content><knowledge_base_id>shared</knowledge_base_id>" + ref + "</content></wiki_page>", denied: true},
		{name: "truncated header cannot borrow next page", tool: "wiki_read_page", output: "<wiki_page><metadata><knowledge_base_id>shared</knowledge_base_id></wiki_page>" + readPage("other", ref), denied: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			message := &types.Message{
				ID: "message", AgentID: "builtin-wiki-researcher", AgentTenantID: 1, Role: "assistant",
				Content:    "![figure](" + ref + ")",
				AgentSteps: types.AgentSteps{{ToolCalls: []types.ToolCall{{Name: tc.tool, Result: &types.ToolResult{Success: !tc.failed, Output: tc.output}}}}},
			}
			catalog := fileCatalog{&types.StoredResource{Handle: "AbCdEfGhIjKlMnOpQrStUv", TenantID: 2, PhysicalPath: "local://2/exports/a.png"}}
			binding := &fileBinding{allowed: true}
			shares := &shareLookup{permission: types.OrgRoleViewer}
			authorizer := MessageKBShareAuthorizer{ShareGuard: shares, KBs: wikiFileKBs{}, Bindings: binding}
			file, err := AuthorizeMessageFile(callerContext(), message, ref, nil, catalog, authorizer)
			if tc.denied {
				require.ErrorIs(t, err, ErrForbidden)
				return
			}
			require.NoError(t, err)
			require.Equal(t, uint64(2), file.OwnerTenantID)
			binding.allowed = false
			_, err = AuthorizeMessageFile(callerContext(), message, ref, nil, catalog, authorizer)
			require.ErrorIs(t, err, ErrForbidden, "Wiki text cannot replace a live resource binding")
			binding.allowed = true
			shares.permission = ""
			_, err = AuthorizeMessageFile(callerContext(), message, ref, nil, catalog, authorizer)
			require.ErrorIs(t, err, ErrForbidden, "historical Wiki output cannot bypass revocation")
		})
	}
}
