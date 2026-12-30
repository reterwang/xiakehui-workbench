package service

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/vlm"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type stubQAVLM struct {
	id     string
	output string
}

func (s stubQAVLM) Predict(context.Context, [][]byte, string) (string, error) {
	return s.output, nil
}

func (s stubQAVLM) PredictWithOptions(context.Context, [][]byte, string, *vlm.PredictOptions) (string, error) {
	return s.output, nil
}

func (s stubQAVLM) GetModelName() string { return s.id }
func (s stubQAVLM) GetModelID() string   { return s.id }

type stubQAVLMModelService struct {
	interfaces.ModelService
	models     []*types.Model
	listCalls  int
	vlmByID    map[string]vlm.VLM
	fetchedIDs []string
}

func (s *stubQAVLMModelService) ListModels(context.Context) ([]*types.Model, error) {
	s.listCalls++
	return s.models, nil
}

func (s *stubQAVLMModelService) GetVLMModel(_ context.Context, modelID string) (vlm.VLM, error) {
	s.fetchedIDs = append(s.fetchedIDs, modelID)
	return s.vlmByID[modelID], nil
}

func TestResolveQAVLMModelIDAndRequireDescriptionFallback(t *testing.T) {
	imgURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("fake-png-bytes"))

	t.Run("prefers agent configured VLM without listing workspace models", func(t *testing.T) {
		ms := &stubQAVLMModelService{
			models: []*types.Model{{ID: "vlm-default", Type: types.ModelTypeVLLM, Status: types.ModelStatusActive, IsDefault: true}},
		}
		req := &types.QARequest{
			CustomAgent:               &types.CustomAgent{Config: types.CustomAgentConfig{VLMModelID: "agent-vlm"}},
			ImageURLs:                 []string{imgURI},
			RequireImageUnderstanding: true,
		}
		require.Equal(t, "agent-vlm", resolveQAVLMModelID(t.Context(), req, ms))
		require.Zero(t, ms.listCalls)
	})

	t.Run("falls back to default workspace VLM when required and describes image", func(t *testing.T) {
		ms := &stubQAVLMModelService{
			models: []*types.Model{
				{ID: "text-chat", Type: types.ModelTypeKnowledgeQA, Status: types.ModelStatusActive},
				{ID: "vlm-default", Type: types.ModelTypeVLLM, Status: types.ModelStatusActive, IsDefault: true},
			},
			vlmByID: map[string]vlm.VLM{
				"vlm-default": stubQAVLM{id: "vlm-default", output: "截图显示订单已取消"},
			},
		}
		req := &types.QARequest{
			Query:                     "这是什么状态？",
			CustomAgent:               &types.CustomAgent{},
			ImageURLs:                 []string{imgURI},
			RequireImageUnderstanding: true,
		}
		desc, err := requireQAImageDescription(t.Context(), req, ms)
		require.NoError(t, err)
		require.Equal(t, "截图显示订单已取消", desc)
		require.Equal(t, []string{"vlm-default"}, ms.fetchedIDs)
	})

	t.Run("does not list models when image understanding is not required", func(t *testing.T) {
		ms := &stubQAVLMModelService{
			models: []*types.Model{{ID: "vlm-default", Type: types.ModelTypeVLLM, Status: types.ModelStatusActive}},
		}
		req := &types.QARequest{CustomAgent: &types.CustomAgent{}}
		require.Equal(t, "", resolveQAVLMModelID(t.Context(), req, ms))
		require.Zero(t, ms.listCalls)
	})
}
