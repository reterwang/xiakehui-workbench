package mcpserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"strings"

	filesvc "github.com/Tencent/WeKnora/internal/application/service/file"
	"github.com/Tencent/WeKnora/internal/chatimage"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/mark3labs/mcp-go/mcp"
	_ "golang.org/x/image/webp"
)

const maxMCPRequestBodyBytes = chatimage.MaxCount*((chatimage.MaxBytes+2)/3*4) + 2*(1<<20)

type askImageUpload struct {
	dataURI   string
	data      []byte
	mediaType string
}

func askImageSchema() mcp.ToolOption {
	return mcp.WithArray("images", mcp.MaxItems(chatimage.MaxCount),
		mcp.Description("Optional inline images (web chat format). Up to 5 PNG, JPEG, GIF or WebP images, 10 MiB each. No URLs or file IDs."),
		mcp.Items(map[string]any{
			"type": "object",
			"properties": map[string]any{
				"data": map[string]any{"type": "string", "description": "Base64 data URI (web format) or raw Base64 image bytes"},
			},
			"required":             []string{"data"},
			"additionalProperties": false,
		}),
	)
}

func hasSuppliedAskImages(req mcp.CallToolRequest) bool {
	raw, supplied := req.GetArguments()["images"]
	if !supplied || raw == nil {
		return false
	}
	if items, ok := raw.([]any); ok && len(items) == 0 {
		return false
	}
	return true
}

func parseAskImages(req mcp.CallToolRequest) ([]askImageUpload, error) {
	raw, supplied := req.GetArguments()["images"]
	if !supplied || raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok || len(items) > chatimage.MaxCount {
		return nil, fmt.Errorf("invalid_images: images must be an array of at most %d objects", chatimage.MaxCount)
	}
	images := make([]askImageUpload, 0, len(items))
	for index, item := range items {
		object, ok := item.(map[string]any)
		dataURI, hasData := object["data"].(string)
		if !ok || len(object) != 1 || !hasData {
			return nil, fmt.Errorf("invalid_images: images[%d] must contain only a Base64 data field", index)
		}
		data, mediaType, err := decodeAskImage(dataURI)
		if err != nil {
			return nil, fmt.Errorf("invalid_images: images[%d]: %w", index, err)
		}
		switch mediaType {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
		default:
			return nil, fmt.Errorf("invalid_images: images[%d] must be PNG, JPEG, GIF or WebP", index)
		}
		if config, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil ||
			config.Width <= 0 || config.Height <= 0 || http.DetectContentType(data) != mediaType {
			return nil, fmt.Errorf("invalid_images: images[%d] is not a valid image of the declared type", index)
		}
		prefix := "data:" + mediaType + ";base64,"
		canonical := dataURI
		if !strings.HasPrefix(dataURI, prefix) {
			encoded := dataURI
			if strings.HasPrefix(dataURI, "data:") {
				encoded = base64.StdEncoding.EncodeToString(data)
			}
			canonical = prefix + encoded
		}
		images = append(images, askImageUpload{dataURI: canonical, data: data, mediaType: mediaType})
	}
	return images, nil
}

func decodeAskImage(input string) ([]byte, string, error) {
	if strings.HasPrefix(input, "data:") {
		return chatimage.DecodeDataURI(input)
	}
	data, err := chatimage.DecodeBase64(input)
	if err != nil {
		return nil, "", err
	}
	return data, http.DetectContentType(data), nil
}

func (s *Server) saveAskImages(ctx context.Context, session *types.Session, agent *types.CustomAgent,
	uploads []askImageUpload,
) (types.MessageImages, []string, error) {
	if len(uploads) == 0 {
		return nil, nil, nil
	}
	storage := filesvc.ResolveChatImageStorage(ctx, agent.Config.ImageStorageProvider, s.fileService, s.storageResolver)
	images := make(types.MessageImages, 0, len(uploads))
	dataURIs := make([]string, 0, len(uploads))
	for _, upload := range uploads {
		ref, err := filesvc.SaveChatImage(ctx, storage, session.TenantID, upload.data, upload.mediaType)
		if err != nil || ref == "" {
			logger.Warnf(ctx, "[mcpserver] failed to save ask image: %v", err)
			for _, saved := range images {
				if cleanupErr := storage.DeleteFile(ctx, saved.URL); cleanupErr != nil {
					logger.Warnf(ctx, "[mcpserver] failed to clean up ask image: %v", cleanupErr)
				}
			}
			return nil, nil, fmt.Errorf("image_storage_failed: could not store the submitted images")
		}
		images = append(images, types.MessageImage{URL: ref})
		dataURIs = append(dataURIs, upload.dataURI)
	}
	return images, dataURIs, nil
}
