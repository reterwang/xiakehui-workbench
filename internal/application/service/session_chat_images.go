package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/chatimage"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

func requireQAImageDescription(ctx context.Context, req *types.QARequest, models interfaces.ModelService) (string, error) {
	if req.CustomAgent == nil || req.CustomAgent.Config.VLMModelID == "" {
		return "", chatimage.ErrUnderstanding
	}
	model, err := models.GetVLMModel(ctx, req.CustomAgent.Config.VLMModelID)
	if err != nil || model == nil {
		return "", chatimage.ErrUnderstanding
	}
	parts := make([]string, 0, len(req.ImageURLs))
	prompt := chatimage.AnalysisPrompt(req.Query)
	for index, dataURI := range req.ImageURLs {
		decoded, _, err := chatimage.DecodeDataURI(dataURI)
		if err != nil {
			return "", fmt.Errorf("%w (image %d)", chatimage.ErrUnderstanding, index+1)
		}
		description, err := model.Predict(ctx, [][]byte{decoded}, prompt)
		if err != nil || strings.TrimSpace(description) == "" {
			return "", fmt.Errorf("%w (image %d)", chatimage.ErrUnderstanding, index+1)
		}
		parts = append(parts, strings.TrimSpace(description))
	}
	return strings.Join(parts, "\n"), nil
}
