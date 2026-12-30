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

func (s *Server) askSupportsImages(ctx context.Context, agent *types.CustomAgent) bool {
	if agent == nil {
		return false
	}
	if agent.Config.ImageUploadEnabled {
		return true
	}
	if s.modelService == nil {
		return false
	}
	if vlmID := strings.TrimSpace(agent.Config.VLMModelID); vlmID != "" {
		if m, err := s.modelService.GetModelByID(ctx, vlmID); err == nil && m != nil && m.SupportsType(types.ModelTypeVLLM) {
			return true
		}
	}
	if chatID := strings.TrimSpace(agent.Config.ModelID); chatID != "" {
		if m, err := s.modelService.GetModelByID(ctx, chatID); err == nil && m != nil && m.Parameters.SupportsVision {
			return true
		}
	}
	models, err := s.modelService.ListModels(ctx)
	return err == nil && types.PickDefaultModel(models, types.ModelTypeVLLM) != nil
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
		dataURI, declaredMIME, err := extractAskImageFields(item, index)
		if err != nil {
			return nil, err
		}
		data, mediaType, err := decodeAskImage(dataURI)
		if err != nil {
			return nil, fmt.Errorf("invalid_images: images[%d]: %w", index, err)
		}
		if declaredMIME != "" && declaredMIME != mediaType {
			return nil, fmt.Errorf("invalid_images: images[%d] mime type does not match image content", index)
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
		canonical := "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(data)
		images = append(images, askImageUpload{dataURI: canonical, data: data, mediaType: mediaType})
	}
	return images, nil
}

func extractAskImageFields(item any, index int) (string, string, error) {
	if raw, ok := item.(string); ok {
		return raw, "", nil
	}
	object, ok := item.(map[string]any)
	if !ok {
		return "", "", fmt.Errorf("invalid_images: images[%d] must be an object with a Base64 data field", index)
	}
	dataURI, hasData := object["data"].(string)
	if !hasData {
		return "", "", fmt.Errorf("invalid_images: images[%d] must contain a Base64 data field", index)
	}
	var declaredMIME string
	for key, val := range object {
		switch key {
		case "data":
		case "mime_type", "mimeType":
			if val == nil {
				continue
			}
			rawMIME, ok := val.(string)
			if !ok {
				return "", "", fmt.Errorf("invalid_images: images[%d].%s must be a string", index, key)
			}
			normalized := normalizeImageMediaType(rawMIME)
			if normalized == "" {
				continue
			}
			if declaredMIME != "" && declaredMIME != normalized {
				return "", "", fmt.Errorf("invalid_images: images[%d] has conflicting mime types", index)
			}
			declaredMIME = normalized
		case "type":
			if val == nil {
				continue
			}
			kind, ok := val.(string)
			if !ok || !strings.EqualFold(strings.TrimSpace(kind), "image") {
				return "", "", fmt.Errorf("invalid_images: images[%d].type must be \"image\"", index)
			}
		default:
			return "", "", fmt.Errorf("invalid_images: images[%d] contains unsupported field %q", index, key)
		}
	}
	return dataURI, declaredMIME, nil
}

func normalizeImageMediaType(raw string) string {
	mediaType := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.IndexByte(mediaType, ';'); idx >= 0 {
		mediaType = strings.TrimSpace(mediaType[:idx])
	}
	if mediaType == "image/jpg" {
		return "image/jpeg"
	}
	return mediaType
}

func decodeAskImage(input string) ([]byte, string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return nil, "", fmt.Errorf("empty image data")
	}
	if len(trimmed) >= len("data:") && strings.EqualFold(trimmed[:len("data:")], "data:") {
		meta, encoded, ok := strings.Cut(trimmed[len("data:"):], ",")
		if !ok {
			return nil, "", fmt.Errorf("invalid data URI")
		}
		parts := strings.Split(meta, ";")
		hasBase64 := false
		for _, part := range parts[1:] {
			if strings.EqualFold(strings.TrimSpace(part), "base64") {
				hasBase64 = true
				break
			}
		}
		if !hasBase64 {
			return nil, "", fmt.Errorf("unsupported data URI encoding (expected base64)")
		}
		data, err := decodeFlexibleBase64(encoded)
		if err != nil {
			return nil, "", err
		}
		return data, normalizeImageMediaType(parts[0]), nil
	}
	data, err := decodeFlexibleBase64(trimmed)
	if err != nil {
		return nil, "", err
	}
	return data, http.DetectContentType(data), nil
}

func decodeFlexibleBase64(encoded string) ([]byte, error) {
	maxEncoded := base64.StdEncoding.EncodedLen(chatimage.MaxBytes)
	// Reject obviously oversized payloads before stripping whitespace.
	if len(encoded) > maxEncoded+maxEncoded/4+64 {
		return nil, fmt.Errorf("image exceeds the %d byte limit", chatimage.MaxBytes)
	}
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n', ' ', '\t':
			return -1
		default:
			return r
		}
	}, encoded)
	if cleaned == "" {
		return nil, fmt.Errorf("empty base64 image data")
	}
	if len(cleaned) > maxEncoded {
		return nil, fmt.Errorf("image exceeds the %d byte limit", chatimage.MaxBytes)
	}
	data, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(cleaned)
		if err != nil {
			return nil, fmt.Errorf("invalid base64 image data: %w", err)
		}
	}
	if len(data) > chatimage.MaxBytes {
		return nil, fmt.Errorf("image exceeds the %d byte limit", chatimage.MaxBytes)
	}
	return data, nil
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
