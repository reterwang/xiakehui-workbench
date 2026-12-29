package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/mark3labs/mcp-go/mcp"
)

const mcpImagePageSize = 3
const mcpImageMaxBytes = 4 * 1024 * 1024

// Images are opt-in and independently paginated. Only catalog-bound files are
// read: editable document URLs are never fetched over HTTP by this endpoint.
func (s *Server) appendDocumentImages(ctx context.Context, ep *types.MCPEndpoint, k *types.Knowledge, page int, result *mcp.CallToolResult) {
	if page < 1 {
		page = 1
	}
	if page > 10000 {
		page = 10000
	}
	enabled := true
	assets, err := s.chunkService.ListImagesByKnowledgeBaseID(ctx, k.KnowledgeBaseID,
		&types.Pagination{Page: page, PageSize: mcpImagePageSize},
		&types.ImageListFilter{KnowledgeIDs: []string{k.ID}, IsEnabled: &enabled, SortBy: "created_at", SortOrder: "asc"})
	if err != nil || assets == nil {
		result.Content = append(result.Content, mcp.NewTextContent("Document images unavailable; text reading succeeded."))
		return
	}
	raw, err := json.Marshal(assets.Data)
	if err != nil {
		return
	}
	var images []types.ImageAsset
	if json.Unmarshal(raw, &images) != nil {
		return
	}
	bindings, ok := s.resourceCatalog.(resourceBindingLookup)
	var resolver *resourceURLResolver
	if ok {
		resolver = &resourceURLResolver{server: s, ctx: ctx, endpoint: ep, bindings: bindings, kbs: make(map[string]*resourceKBScope), files: make(map[resourceStorageKey]interfaces.FileService)}
	}
	rows := make([]map[string]any, 0, len(images))
	for _, image := range images {
		row := map[string]any{"knowledge_id": k.ID, "chunk_id": image.ChunkID, "image_id": image.ID, "caption": image.Caption, "url": image.URL, "status": "unavailable"}
		if resolver != nil {
			if file := resolver.ResolveFileService(image.URL); file != nil {
				data, mime, readErr := readMCPImage(ctx, file, image.URL)
				if readErr == nil {
					row["status"], row["mime_type"] = "included", mime
					result.Content = append(result.Content, mcp.NewTextContent(fmt.Sprintf("Image %s from document %s: %s", image.ID, k.ID, image.Caption)), mcp.NewImageContent(base64.StdEncoding.EncodeToString(data), mime))
				}
			}
		}
		rows = append(rows, row)
	}
	manifest := map[string]any{"images": rows, "image_total": assets.Total, "image_page": page, "image_page_size": mcpImagePageSize}
	if int64(page*mcpImagePageSize) < assets.Total {
		manifest["next_image_page"] = page + 1
	}
	data, _ := json.Marshal(manifest)
	result.Content = append(result.Content, mcp.NewTextContent(string(data)))
	// Keep the existing structured payload intact, with one additive field.
	if result.StructuredContent != nil {
		old, _ := json.Marshal(result.StructuredContent)
		var payload map[string]any
		if json.Unmarshal(old, &payload) == nil && payload != nil {
			payload["image_assets"] = manifest
			result.StructuredContent = payload
		}
	}
}

func readMCPImage(ctx context.Context, files interfaces.FileService, reference string) ([]byte, string, error) {
	stream, err := files.GetFile(ctx, reference)
	if err != nil {
		return nil, "", err
	}
	defer stream.Close()
	data, err := io.ReadAll(io.LimitReader(stream, mcpImageMaxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > mcpImageMaxBytes {
		return nil, "", fmt.Errorf("image exceeds MCP size budget")
	}
	mime := mcpImageType(data)
	if mime == "" {
		return nil, "", fmt.Errorf("unsupported image format")
	}
	return data, mime, nil
}

func mcpImageType(data []byte) string {
	mime := http.DetectContentType(data)
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return mime
	default:
		return ""
	}
}
