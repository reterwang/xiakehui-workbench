package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"
)

func TestSummarizeReferencesPreservesImagesOutsideExcerpt(t *testing.T) {
	const ref = "resource://AbCdEfGhIjKlMnOpQrStUv"
	refs := summarizeReferences([]*types.SearchResult{
		nil,
		{
			ID: "chunk", KnowledgeID: "doc", Content: strings.Repeat("长", 400),
			ImageInfo: `[{"url":"` + ref + `","caption":"diagram","original_url":"private-source"},` +
				`{"url":"","original_url":"private-only"}]`,
		},
		{ID: "chunk", KnowledgeID: "doc", ImageInfo: `[{"url":"` + ref + `","ocr_text":"details"}]`},
		{ID: "broken", ImageInfo: `malformed`},
	})
	require.Len(t, refs, 2)
	require.Equal(t, strings.Repeat("长", askExcerptMaxRunes)+"…", refs[0].Excerpt)
	require.Equal(t, []askImage{{URL: ref, Caption: "diagram", OCRText: "details"}}, refs[0].Images)
	require.Empty(t, refs[1].Images)

	cut := summarizeReferences([]*types.SearchResult{{
		ID: "cut", Content: strings.Repeat("x", askExcerptMaxRunes-10) + "![](" + ref + ")",
	}})
	require.Equal(t, strings.Repeat("x", askExcerptMaxRunes-10)+"![](…", cut[0].Excerpt,
		"a reference crossing the limit is dropped, never halved")
	raw, err := json.Marshal(refs)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "private-source")
	require.NotContains(t, string(raw), "private-only")
}

type imageAskSessionService struct {
	interfaces.SessionService
	refs      []*types.SearchResult
	answer    string
	state     string
	request   *types.QARequest
	agentic   bool
	artifacts types.MessageArtifacts
}

func (s *imageAskSessionService) CreateSession(_ context.Context, session *types.Session) (*types.Session, error) {
	session.ID = "session-1"
	return session, nil
}

func (s *imageAskSessionService) SetSessionOwnerID(context.Context, uint64, string, string) error {
	return nil
}

func (s *imageAskSessionService) KnowledgeQA(ctx context.Context, req *types.QARequest, bus *event.EventBus) error {
	s.request = req
	if err := bus.EmitAndWait(ctx, event.Event{
		Type: event.EventAgentReferences, Data: event.AgentReferencesData{References: s.refs},
	}); err != nil {
		return err
	}
	return bus.EmitAndWait(ctx, event.Event{
		Type: event.EventAgentFinalAnswer,
		Data: event.AgentFinalAnswerData{Content: s.answer, Done: true},
	})
}

func (s *imageAskSessionService) AgentQA(ctx context.Context, req *types.QARequest, bus *event.EventBus) error {
	s.request = req
	s.agentic = true
	if err := bus.EmitAndWait(ctx, event.Event{
		Type: event.EventAgentFinalAnswer,
		Data: event.AgentFinalAnswerData{Content: "I will check the source.", Done: true},
	}); err != nil {
		return err
	}
	return bus.EmitAndWait(ctx, event.Event{
		Type: event.EventAgentComplete,
		Data: event.AgentCompleteData{FinalAnswer: s.answer, RunState: s.state, Artifacts: s.artifacts},
	})
}

type imageAskMessageService struct {
	interfaces.MessageService
	user *types.Message
}

func (s *imageAskMessageService) CreateMessage(_ context.Context, message *types.Message) (*types.Message, error) {
	message.ID = "message-" + message.Role
	if message.Role == "user" {
		s.user = message
	}
	return message, nil
}

func (s *imageAskMessageService) UpdateMessage(context.Context, *types.Message) error { return nil }

func TestAskExposesImageHandlesToTextAndStructuredClients(t *testing.T) {
	f := newResourceURLFixture(t)
	const publicURL = "https://cdn.example/img.png?a=1&b=2"
	info, err := json.Marshal([]types.ImageInfo{{
		URL: f.ref, Caption: "chart", OCRText: "values", OriginalURL: "private-parser-locator",
	}, {URL: publicURL}})
	require.NoError(t, err)
	body := strings.Repeat("long text ", 100) + "Exact evidence after the excerpt."
	f.srv.chunkService = askEvidenceChunkService{repo: repository.NewChunkRepository(f.db)}
	f.srv.knowledgeService = &stubKnowledgeService{docs: map[string]*types.Knowledge{
		"doc-1": {ID: "doc-1", TenantID: 2, Title: "Real source", KnowledgeBaseID: "kb-1"},
	}}
	require.NoError(t, f.db.Create(&types.Chunk{
		ID: "chunk", TenantID: 2, KnowledgeID: "doc-1", KnowledgeBaseID: "kb-1", IsEnabled: true,
		ChunkType: types.ChunkTypeText, SeqID: 1, Content: body, ImageInfo: string(info),
	}).Error)
	f.srv.sessionService = &imageAskSessionService{
		answer: `A textual answer without a Markdown image. <kb doc="Real source" chunk_id="chunk" kb_id="kb-1" />`,
	}
	f.srv.messageService = &imageAskMessageService{}
	f.srv.agentService = &stubAgentService{agents: map[string]*types.CustomAgent{
		types.BuiltinQuickAnswerID: {ID: types.BuiltinQuickAnswerID, IsBuiltin: true},
	}}
	result, err := f.srv.handleAsk(f.ctx, mcp.CallToolRequest{Params: mcp.CallToolParams{
		Arguments: map[string]any{"question": "Explain the diagram"},
	}})
	require.NoError(t, err)
	require.False(t, result.IsError, "%#v", result.Content)
	require.Len(t, result.Content, 2)
	require.Equal(t, "image/png", result.Content[1].(mcp.ImageContent).MIMEType)
	require.Contains(t, result.Content[0].(mcp.TextContent).Text, `Image: "`+f.ref+`"`)
	require.Contains(t, result.Content[0].(mcp.TextContent).Text, `Image: "`+publicURL+`"`)
	result = f.rewrite(result)
	raw, err := json.Marshal(result.StructuredContent)
	require.NoError(t, err)
	var parsed struct {
		References []askReference `json:"references"`
	}
	require.NoError(t, json.Unmarshal(raw, &parsed))
	require.Len(t, parsed.References, 1)
	require.Equal(t, body, parsed.References[0].Content)
	require.NotContains(t, parsed.References[0].Excerpt, "Exact evidence")
	require.Len(t, parsed.References[0].Images, 2)
	require.Equal(t, publicURL, parsed.References[0].Images[1].URL)
	img := parsed.References[0].Images[0]
	require.True(t, strings.HasPrefix(img.URL, "https://weknora.example/prefix/r/"))
	require.Equal(t, "chart", img.Caption)
	require.Equal(t, "values", img.OCRText)
	require.Contains(t, result.Content[0].(mcp.TextContent).Text, img.URL)
	require.NotContains(t, string(raw), "private-parser-locator")
	require.NotContains(t, string(raw), "resource://")
}

func TestAskReturnsAnswerImagesAndCurrentArtifactsInOrder(t *testing.T) {
	f := newResourceURLFixture(t)
	artifactRef, err := f.srv.resourceCatalog.Register(f.ctx, 1, "local://1/exports/generated.png",
		interfaces.ResourceRegistration{OriginalName: "generated.png", MimeType: "image/png"})
	require.NoError(t, err)
	f.srv.sessionService = &imageAskSessionService{
		answer: "Answer ![generated](sandbox:generated.png)\n\n![source][src]\n\n[src]: " + f.ref +
			"\n\n<img src=\"" + f.ref + "\" alt=\"duplicate\">\n\n`![example](local://1/ignored.png)`" +
			"\n\n![external](https://example.net/image.png)",
		artifacts: types.MessageArtifacts{{URL: artifactRef, FileName: "generated.png", FileType: ".png"}},
	}
	f.srv.messageService = &imageAskMessageService{}
	f.ep.DefaultAgentID = types.BuiltinSmartReasoningID
	f.srv.agentService = &stubAgentService{agents: map[string]*types.CustomAgent{
		types.BuiltinSmartReasoningID: {ID: types.BuiltinSmartReasoningID, IsBuiltin: true,
			Config: types.CustomAgentConfig{AgentMode: types.AgentModeSmartReasoning}},
	}}
	result, err := f.srv.handleAsk(f.ctx, mcp.CallToolRequest{Params: mcp.CallToolParams{
		Arguments: map[string]any{"question": "Show the images"},
	}})
	require.NoError(t, err)
	require.False(t, result.IsError, "%#v", result.Content)
	require.Len(t, result.Content, 3)
	for _, block := range result.Content[1:] {
		image := block.(mcp.ImageContent)
		require.Equal(t, "image/png", image.MIMEType)
		decoded, err := base64.StdEncoding.DecodeString(image.Data)
		require.NoError(t, err)
		require.True(t, strings.HasPrefix(string(decoded), "\x89PNG"))
	}
	payload := result.StructuredContent.(map[string]any)
	require.Equal(t, []askReplyImage{{ContentIndex: 1, Alt: "generated", MIMEType: "image/png"},
		{ContentIndex: 2, Alt: "source", MIMEType: "image/png"}}, payload["images"])
	require.NotContains(t, payload, "images_omitted")
	result = f.rewrite(result)
	require.IsType(t, mcp.ImageContent{}, result.Content[2])
}

func TestAskReplyImagesHonorScopedKnowledgeBases(t *testing.T) {
	f := newResourceURLFixture(t)
	result := mcp.NewToolResultStructured(map[string]any{}, "text")
	structured := result.StructuredContent.(map[string]any)
	f.srv.appendAskReplyImages(f.ctx, f.ep, []string{"other-kb"}, &types.Message{
		Content: "![outside scope](" + f.ref + ")",
	}, nil, result, structured)
	require.Len(t, result.Content, 1)
	require.Equal(t, 1, structured["images_omitted"])
	require.Zero(t, f.storage.calls)
}
