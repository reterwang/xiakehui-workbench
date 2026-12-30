package mcpserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/chatimage"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"
)

type askEvidenceChunkService struct {
	interfaces.ChunkService
	repo interfaces.ChunkRepository
}

func (s askEvidenceChunkService) GetRepository() interfaces.ChunkRepository { return s.repo }

type askEvidenceChunkRepo struct {
	interfaces.ChunkRepository
	chunks map[string]*types.Chunk
}

func (r askEvidenceChunkRepo) ListChunksByIDOnly(_ context.Context, ids []string) ([]*types.Chunk, error) {
	var out []*types.Chunk
	for _, id := range ids {
		if chunk := r.chunks[id]; chunk != nil {
			out = append(out, chunk)
		}
	}
	return out, nil
}

type askUploadFileService struct {
	interfaces.FileService
	data      [][]byte
	tenants   []uint64
	failAfter int
	deleted   []string
}

func (s *askUploadFileService) SaveBytes(_ context.Context, data []byte, tenantID uint64, name string, _ bool) (string, error) {
	if s.failAfter > 0 && len(s.data) >= s.failAfter {
		return "", fmt.Errorf("storage unavailable")
	}
	s.data = append(s.data, data)
	s.tenants = append(s.tenants, tenantID)
	return fmt.Sprintf("local://%d/%s", tenantID, name), nil
}

func (s *askUploadFileService) DeleteFile(_ context.Context, ref string) error {
	s.deleted = append(s.deleted, ref)
	return nil
}

func askPNG(t *testing.T, shade color.RGBA) ([]byte, string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, shade)
	var out bytes.Buffer
	require.NoError(t, png.Encode(&out, img))
	return out.Bytes(), base64.StdEncoding.EncodeToString(out.Bytes())
}

func askJPEG(t *testing.T, shade color.RGBA) ([]byte, string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, shade)
	var out bytes.Buffer
	require.NoError(t, jpeg.Encode(&out, img, nil))
	return out.Bytes(), base64.StdEncoding.EncodeToString(out.Bytes())
}

type stubAskModelService struct {
	interfaces.ModelService
	byID   map[string]*types.Model
	models []*types.Model
}

func (s *stubAskModelService) GetModelByID(_ context.Context, id string) (*types.Model, error) {
	if m := s.byID[id]; m != nil {
		return m, nil
	}
	return nil, fmt.Errorf("model %s not found", id)
}

func (s *stubAskModelService) ListModels(_ context.Context) ([]*types.Model, error) {
	return s.models, nil
}

func askArguments(args map[string]any) mcp.CallToolRequest {
	return mcp.CallToolRequest{Params: mcp.CallToolParams{Arguments: args}}
}

func TestAskAdvertisesWebImageSchema(t *testing.T) {
	tool := askTool()
	images := tool.InputSchema.Properties["images"].(map[string]any)
	require.Equal(t, chatimage.MaxCount, images["maxItems"])
	require.Equal(t, "array", images["type"])
	item := images["items"].(map[string]any)
	require.Equal(t, []string{"data"}, item["required"])
	require.Equal(t, false, item["additionalProperties"])
	require.NotContains(t, tool.InputSchema.Required, "images")
}

func TestAskParsesOnlyInlineImagesAndEnforcesLimits(t *testing.T) {
	data, encoded := askPNG(t, color.RGBA{R: 255, A: 255})
	canonical := "data:image/png;base64," + encoded
	for _, input := range []string{
		canonical,
		encoded,
		"  " + encoded[:12] + "\n" + encoded[12:] + "  ",
		strings.TrimRight(encoded, "="),
	} {
		uploads, err := parseAskImages(askArguments(map[string]any{"images": []any{map[string]any{"data": input}}}))
		require.NoError(t, err)
		require.Equal(t, []askImageUpload{{dataURI: canonical, data: data, mediaType: "image/png"}}, uploads)
	}
	t.Run("compatible inline shapes", func(t *testing.T) {
		jpgBytes, jpgEncoded := askJPEG(t, color.RGBA{G: 200, A: 255})
		jpgCanonical := "data:image/jpeg;base64," + jpgEncoded
		cases := []struct {
			name string
			item any
			want askImageUpload
		}{
			{
				name: "string data URI",
				item: canonical,
				want: askImageUpload{dataURI: canonical, data: data, mediaType: "image/png"},
			},
			{
				name: "mime_type field",
				item: map[string]any{"data": encoded, "mime_type": "image/png"},
				want: askImageUpload{dataURI: canonical, data: data, mediaType: "image/png"},
			},
			{
				name: "MCP image block shape",
				item: map[string]any{"type": "image", "data": encoded, "mimeType": "image/png"},
				want: askImageUpload{dataURI: canonical, data: data, mediaType: "image/png"},
			},
			{
				name: "image/jpg alias",
				item: map[string]any{"data": "data:image/jpg;base64," + jpgEncoded, "mime_type": "image/jpg"},
				want: askImageUpload{dataURI: jpgCanonical, data: jpgBytes, mediaType: "image/jpeg"},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				uploads, err := parseAskImages(askArguments(map[string]any{"images": []any{tc.item}}))
				require.NoError(t, err)
				require.Equal(t, []askImageUpload{tc.want}, uploads)
			})
		}
	})
	t.Run("null", func(t *testing.T) {
		uploads, err := parseAskImages(askArguments(map[string]any{"images": nil}))
		require.NoError(t, err)
		require.Empty(t, uploads)
	})
	for name, images := range map[string]any{
		"not an array":       "encoded",
		"too many":           make([]any, chatimage.MaxCount+1),
		"URL":                []any{map[string]any{"data": "https://example.test/image.png"}},
		"string URL":         []any{"https://example.test/image.png"},
		"file ID":            []any{map[string]any{"file_id": "image123"}},
		"URL plus data":      []any{map[string]any{"url": "https://example.test/image.png", "data": canonical}},
		"conflicting mime":   []any{map[string]any{"data": encoded, "mimeType": "image/jpeg"}},
		"invalid block type": []any{map[string]any{"type": "resource", "data": encoded}},
		"empty":              []any{map[string]any{"data": ""}},
		"wrong MIME":         []any{map[string]any{"data": "data:image/jpeg;base64," + encoded}},
		"not image":          []any{map[string]any{"data": "data:image/png;base64,aGk="}},
		"oversized":          []any{map[string]any{"data": strings.Repeat("A", base64.StdEncoding.EncodedLen(chatimage.MaxBytes)+1)}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseAskImages(askArguments(map[string]any{"images": images}))
			require.ErrorContains(t, err, "invalid_images")
		})
	}
}

func TestAskUploadsReachBothQAModes(t *testing.T) {
	red, red64 := askPNG(t, color.RGBA{R: 255, A: 255})
	blue, blue64 := askPNG(t, color.RGBA{B: 255, A: 255})
	for _, mode := range []string{types.AgentModeQuickAnswer, types.AgentModeSmartReasoning} {
		t.Run(mode, func(t *testing.T) {
			ep := &types.MCPEndpoint{ID: "ep", TenantID: 1, DefaultAgentID: "test-agent"}
			ctx := mcpCallContext(1, ep)
			s := newScopeTestServer(&types.KnowledgeBase{ID: "kb", TenantID: 1})
			qa := &imageAskSessionService{answer: "image response"}
			messages := &imageAskMessageService{}
			storage := &askUploadFileService{}
			s.sessionService, s.messageService, s.fileService = qa, messages, storage
			agent := &types.CustomAgent{ID: ep.DefaultAgentID, TenantID: ep.TenantID,
				Config: types.CustomAgentConfig{AgentMode: mode, ImageUploadEnabled: true}}
			s.agentService = &stubAgentService{agents: map[string]*types.CustomAgent{agent.ID: agent}}
			for _, question := range []string{"What is shown?", ""} {
				args := map[string]any{"images": []any{
					map[string]any{"data": "data:image/png;base64," + red64}, map[string]any{"data": blue64},
				}}
				if question != "" {
					args["question"] = question
				}
				result, err := s.handleAsk(ctx, askArguments(args))
				require.NoError(t, err)
				require.False(t, result.IsError, "%v", result.Content)
				got := result.StructuredContent.(map[string]any)
				require.Equal(t, qa.answer, got["answer"])
				require.Empty(t, got["references"])
				require.Equal(t, mode == types.AgentModeSmartReasoning, qa.agentic)
				require.True(t, qa.request.RequireImageUnderstanding)
				require.Equal(t, []string{"data:image/png;base64," + red64, "data:image/png;base64," + blue64}, qa.request.ImageURLs)
				require.Equal(t, question, messages.user.Content)
				if question == "" {
					question = types.UploadOnlyQuestion(types.LanguageFromContextOrDefault(ctx))
				}
				require.Equal(t, question, qa.request.Query)
				require.Len(t, messages.user.Images, 2)
				require.True(t, strings.HasPrefix(messages.user.Images[0].URL, "local://1/chat-images/"))
				require.NotContains(t, messages.user.Images[0].URL, red64)
			}
			require.Equal(t, [][]byte{red, blue, red, blue}, storage.data)
			require.Equal(t, []uint64{1, 1, 1, 1}, storage.tenants)
			agent.Config.ImageUploadEnabled = false
			// Image-only call still returns images_unsupported.
			result, err := s.handleAsk(ctx, askArguments(map[string]any{
				"images": []any{map[string]any{"data": red64}},
			}))
			require.NoError(t, err)
			require.True(t, result.IsError)
			require.Contains(t, result.Content[0].(mcp.TextContent).Text, "images_unsupported")
			require.Len(t, storage.data, 4)

			// Text question carrying images (valid base64 or URL object) degrades to text QA.
			for _, badImages := range [][]any{
				{map[string]any{"data": red64}},
				{map[string]any{"url": "https://example.test/image.png"}},
			} {
				result, err := s.handleAsk(ctx, askArguments(map[string]any{
					"question": "this should still run as text", "images": badImages,
				}))
				require.NoError(t, err)
				require.False(t, result.IsError, "%v", result.Content)
				got := result.StructuredContent.(map[string]any)
				require.Equal(t, qa.answer, got["answer"])
				require.Empty(t, qa.request.ImageURLs)
				require.False(t, qa.request.RequireImageUnderstanding)
				require.Len(t, storage.data, 4)
			}
			if mode == types.AgentModeSmartReasoning {
				agent.Config.ImageUploadEnabled = true
				qa.state = types.MessageRunStateAnswerFailed
				result, err := s.handleAsk(ctx, askArguments(map[string]any{
					"question": "this must not return an incomplete answer", "images": []any{map[string]any{"data": red64}},
				}))
				require.NoError(t, err)
				require.True(t, result.IsError)
				require.Contains(t, result.Content[0].(mcp.TextContent).Text, "image_answer_failed")
			}
		})
	}
}

func TestAskFailsWholeUploadIfAnyImageCannotBeStored(t *testing.T) {
	files := &askUploadFileService{failAfter: 1}
	s := &Server{fileService: files}
	_, encoded := askPNG(t, color.RGBA{R: 255, A: 255})
	item := map[string]any{"data": encoded}
	uploads, err := parseAskImages(askArguments(map[string]any{"images": []any{item, item}}))
	require.NoError(t, err)
	stored, data, err := s.saveAskImages(t.Context(), &types.Session{TenantID: 1}, &types.CustomAgent{}, uploads)
	require.ErrorContains(t, err, "image_storage_failed")
	require.Empty(t, stored)
	require.Empty(t, data)
	require.Len(t, files.deleted, 1)
}

func TestAskSmartReasoningReferencesOnlyCitedAuthorizedDatabaseEvidence(t *testing.T) {
	allowed := &types.KnowledgeBase{ID: "allowed", TenantID: 1}
	other := &types.KnowledgeBase{ID: "other", TenantID: 1}
	foreign := &types.KnowledgeBase{ID: "foreign", TenantID: 2}
	s := newScopeTestServer(allowed, other, foreign)
	ep := &types.MCPEndpoint{ID: "ep", TenantID: 1, DefaultAgentID: "agent"}
	ctx := mcpCallContext(1, ep)
	realBody := strings.Repeat("中文", 200) + "基础会员需要另开竞拍买货权限。"
	faq := &types.Chunk{ID: "faq", TenantID: 1, KnowledgeBaseID: "allowed", KnowledgeID: "doc", IsEnabled: true,
		ChunkType: types.ChunkTypeFAQ, Content: "index stores the question only"}
	require.NoError(t, faq.SetFAQMetadata(&types.FAQChunkMetadata{
		StandardQuestion: "基础会员能否竞拍？", Answers: []string{"需要另开竞拍买货权限。"},
	}))
	s.chunkService = askEvidenceChunkService{repo: askEvidenceChunkRepo{chunks: map[string]*types.Chunk{
		"real":      {ID: "real", TenantID: 1, KnowledgeBaseID: "allowed", KnowledgeID: "doc", IsEnabled: true, Content: realBody},
		"faq":       faq,
		"uncited":   {ID: "uncited", TenantID: 1, KnowledgeBaseID: "allowed", KnowledgeID: "doc", IsEnabled: true, Content: "not cited"},
		"disabled":  {ID: "disabled", TenantID: 1, KnowledgeBaseID: "allowed", KnowledgeID: "doc", Content: "disabled"},
		"hidden":    {ID: "hidden", TenantID: 1, KnowledgeBaseID: "allowed", KnowledgeID: "hidden-doc", IsEnabled: true, Content: "hidden"},
		"other":     {ID: "other", TenantID: 1, KnowledgeBaseID: "other", KnowledgeID: "doc-other", IsEnabled: true, Content: "not selected"},
		"foreign":   {ID: "foreign", TenantID: 2, KnowledgeBaseID: "foreign", KnowledgeID: "doc-foreign", IsEnabled: true, Content: "outside tenant"},
		"wrong-doc": {ID: "wrong-doc", TenantID: 1, KnowledgeBaseID: "allowed", KnowledgeID: "doc-other", IsEnabled: true, Content: "wrong identity"},
	}}}
	s.knowledgeService = &stubKnowledgeService{docs: map[string]*types.Knowledge{
		"doc":         {ID: "doc", TenantID: 1, KnowledgeBaseID: "allowed", Title: "真实来源"},
		"hidden-doc":  {ID: "hidden-doc", TenantID: 1, KnowledgeBaseID: "allowed", EnableStatus: "disabled"},
		"doc-other":   {ID: "doc-other", TenantID: 1, KnowledgeBaseID: "other"},
		"doc-foreign": {ID: "doc-foreign", TenantID: 2, KnowledgeBaseID: "foreign"},
	}}
	var answer strings.Builder
	answer.WriteString("基础会员需要另开竞拍买货权限。")
	answer.WriteString(`<kb doc="quote &gt; title" chunk_id="real" kb_id="wrong-kb" />`)
	for _, id := range []string{"real", "faq", "real", "disabled", "hidden", "other", "foreign", "wrong-doc", "missing"} {
		fmt.Fprintf(&answer, `<kb doc="untrusted title" chunk_id="%s" />`, id)
	}
	s.sessionService = &imageAskSessionService{answer: answer.String()}
	s.messageService = &imageAskMessageService{}
	s.agentService = &stubAgentService{agents: map[string]*types.CustomAgent{
		"agent": {ID: "agent", TenantID: 1, Config: types.CustomAgentConfig{AgentMode: types.AgentModeSmartReasoning}},
	}}
	result, err := s.handleAsk(ctx, askArguments(map[string]any{"question": "基础会员能否竞拍？", "knowledge_base_ids": []any{"allowed"}}))
	require.NoError(t, err)
	require.False(t, result.IsError)
	structured := result.StructuredContent.(map[string]any)
	require.Equal(t, answer.String(), structured["answer"])
	refs := structured["references"].([]askReference)
	require.Len(t, refs, 2)
	require.Equal(t, "real", refs[0].ChunkID)
	require.Equal(t, "doc", refs[0].KnowledgeID)
	require.Equal(t, "allowed", refs[0].KnowledgeBaseID)
	require.Equal(t, "真实来源", refs[0].KnowledgeTitle)
	require.Equal(t, realBody, refs[0].Content)
	require.NotContains(t, refs[0].Excerpt, "竞拍")
	require.Equal(t, "faq", refs[1].ChunkID)
	require.Contains(t, refs[1].Content, "需要另开竞拍买货权限。")
	require.Empty(t, s.resolveAskEvidence(ctx, "no citations", nil, []*types.SearchResult{{ID: "uncited"}}))
	require.Empty(t, s.resolveAskEvidence(ctx, `<kb chunk_id="foreign" />`, nil, nil))
}

func TestMCPRejectsOversizedBodyBeforeDispatch(t *testing.T) {
	s := &Server{handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("request dispatched") })}
	req := httptest.NewRequest(http.MethodPost, "/mcp/ep", strings.NewReader("{}"))
	req.ContentLength = maxMCPRequestBodyBytes + 1
	res := httptest.NewRecorder()
	s.Handler().ServeHTTP(res, req)
	require.Equal(t, http.StatusRequestEntityTooLarge, res.Code)
}

func TestAskNoEvidenceSerializesAsAnEmptyArray(t *testing.T) {
	data, err := json.Marshal(summarizeReferences(nil))
	require.NoError(t, err)
	require.JSONEq(t, `[]`, string(data))
}

func TestFilterToolsHidesAskImagesWhenAgentDisablesUpload(t *testing.T) {
	agent := &types.CustomAgent{
		ID: "agent-1", TenantID: 1,
		Config: types.CustomAgentConfig{ImageUploadEnabled: false},
	}
	ep := &types.MCPEndpoint{
		ID: "ep-1", TenantID: 1, DefaultAgentID: "agent-1",
		Tools: types.StringArray{types.MCPEndpointToolAsk},
	}
	s := &Server{agentService: &stubAgentService{agents: map[string]*types.CustomAgent{"agent-1": agent}}}
	ctx := mcpCallContext(1, ep)
	all := []mcp.Tool{askTool()}

	disabled := s.filterTools(ctx, all)
	require.Len(t, disabled, 1)
	require.NotContains(t, disabled[0].InputSchema.Properties, "images")
	require.Contains(t, all[0].InputSchema.Properties, "images", "must not mutate shared tool catalog")

	agent.Config.ImageUploadEnabled = true
	enabled := s.filterTools(ctx, all)
	require.Len(t, enabled, 1)
	require.Contains(t, enabled[0].InputSchema.Properties, "images")
}

func TestFilterToolsAndHandleAskAutoEnableImagesFromModelCapability(t *testing.T) {
	_, red64 := askPNG(t, color.RGBA{R: 255, A: 255})
	canonical := "data:image/png;base64," + red64
	all := []mcp.Tool{askTool()}

	cases := []struct {
		name        string
		agentModel  string
		models      *stubAskModelService
		wantExposed bool
	}{
		{
			name:       "no vision model keeps images hidden",
			agentModel: "text-chat",
			models: &stubAskModelService{
				byID: map[string]*types.Model{
					"text-chat": {ID: "text-chat", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
				},
				models: []*types.Model{
					{ID: "text-chat", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
				},
			},
			wantExposed: false,
		},
		{
			name:       "vision chat model enables images without agent switch",
			agentModel: "vision-chat",
			models: &stubAskModelService{
				byID: map[string]*types.Model{
					"vision-chat": {
						ID: "vision-chat", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive,
						Parameters: types.ModelParameters{SupportsVision: true},
					},
				},
			},
			wantExposed: true,
		},
		{
			name:       "workspace default VLM enables images without agent switch",
			agentModel: "text-chat",
			models: &stubAskModelService{
				byID: map[string]*types.Model{
					"text-chat": {ID: "text-chat", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
				},
				models: []*types.Model{
					{ID: "text-chat", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
					{ID: "vlm-default", Type: types.ModelTypeVLLM, Status: types.ModelStatusActive, IsDefault: true},
				},
			},
			wantExposed: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ep := &types.MCPEndpoint{
				ID: "ep-auto", TenantID: 1, DefaultAgentID: types.BuiltinQuickAnswerID,
				Tools: types.StringArray{types.MCPEndpointToolAsk},
			}
			ctx := mcpCallContext(1, ep)
			s := newScopeTestServer(&types.KnowledgeBase{ID: "kb", TenantID: 1})
			qa := &imageAskSessionService{answer: "parsed image answer"}
			messages := &imageAskMessageService{}
			storage := &askUploadFileService{}
			s.sessionService, s.messageService, s.fileService = qa, messages, storage
			s.modelService = tc.models
			s.agentService = &stubAgentService{agents: map[string]*types.CustomAgent{
				types.BuiltinQuickAnswerID: {
					ID: types.BuiltinQuickAnswerID, IsBuiltin: true,
					Config: types.CustomAgentConfig{
						AgentMode:          types.AgentModeQuickAnswer,
						ModelID:            tc.agentModel,
						ImageUploadEnabled: false,
					},
				},
			}}

			filtered := s.filterTools(ctx, all)
			require.Len(t, filtered, 1)
			if tc.wantExposed {
				require.Contains(t, filtered[0].InputSchema.Properties, "images")
				result, err := s.handleAsk(ctx, askArguments(map[string]any{
					"question": "图里是什么？",
					"images":   []any{map[string]any{"data": red64, "mimeType": "image/png"}},
				}))
				require.NoError(t, err)
				require.False(t, result.IsError, "%v", result.Content)
				require.True(t, qa.request.RequireImageUnderstanding)
				require.Equal(t, []string{canonical}, qa.request.ImageURLs)
				require.Len(t, storage.data, 1)
			} else {
				require.NotContains(t, filtered[0].InputSchema.Properties, "images")
				result, err := s.handleAsk(ctx, askArguments(map[string]any{
					"images": []any{map[string]any{"data": red64}},
				}))
				require.NoError(t, err)
				require.True(t, result.IsError)
				require.Contains(t, result.Content[0].(mcp.TextContent).Text, "images_unsupported")
				require.Empty(t, storage.data)
			}
		})
	}
}
