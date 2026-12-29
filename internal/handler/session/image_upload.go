package session

import (
	"context"
	"fmt"

	filesvc "github.com/Tencent/WeKnora/internal/application/service/file"
	"github.com/Tencent/WeKnora/internal/chatimage"
	"github.com/Tencent/WeKnora/internal/logger"
)

// saveImageAttachments decodes base64 images from the request and saves them to
// storage. The images slice is mutated in place: URL is populated.
// This is always called when images are present. VLM analysis is handled
// separately (either in the pipeline rewrite step for RAG paths, or via
// analyzeImageAttachments for pure chat paths with non-vision models).
func (h *Handler) saveImageAttachments(ctx context.Context, images []ImageAttachment, tenantID uint64, storageProvider string) error {
	if len(images) == 0 {
		return nil
	}
	if len(images) > chatimage.MaxCount {
		return fmt.Errorf("too many images, max %d", chatimage.MaxCount)
	}

	fileSvc := filesvc.ResolveChatImageStorage(ctx, storageProvider, h.fileService, h.storageResolver)

	for i := range images {
		img := &images[i]
		if img.Data == "" {
			continue
		}

		imgBytes, mediaType, err := chatimage.DecodeDataURI(img.Data)
		if err != nil {
			return fmt.Errorf("decode image %d: %w", i, err)
		}

		fileURL, err := filesvc.SaveChatImage(ctx, fileSvc, tenantID, imgBytes, mediaType)
		if err != nil {
			return fmt.Errorf("save image %d: %w", i, err)
		}
		img.URL = fileURL
	}

	return nil
}

// analyzeImageAttachments runs VLM analysis on saved images and populates Caption.
// Used as a fallback for pure chat paths where the pipeline rewrite step won't run.
// For RAG paths, image analysis is handled in the pipeline rewrite step instead.
func (h *Handler) analyzeImageAttachments(ctx context.Context, images []ImageAttachment, vlmModelID string, userQuery string) {
	if len(images) == 0 || vlmModelID == "" {
		return
	}

	vlmModel, err := h.modelService.GetVLMModel(ctx, vlmModelID)
	if err != nil {
		logger.Warnf(ctx, "No VLM model available for image analysis, skipping: %v", err)
		return
	}

	for i := range images {
		img := &images[i]
		if img.Data == "" {
			continue
		}
		imgBytes, _, decErr := chatimage.DecodeDataURI(img.Data)
		if decErr != nil {
			logger.Warnf(ctx, "Failed to decode image %d for VLM analysis: %v", i, decErr)
			continue
		}
		prompt := chatimage.AnalysisPrompt(userQuery)
		analysis, analysisErr := vlmModel.Predict(ctx, [][]byte{imgBytes}, prompt)
		if analysisErr != nil {
			logger.Warnf(ctx, "VLM analysis failed for image %d: %v", i, analysisErr)
		} else {
			img.Caption = analysis
		}
	}
}
