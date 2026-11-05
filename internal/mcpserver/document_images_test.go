package mcpserver

import (
	"context"
	"encoding/base64"
	"io"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"
)

type mcpImageFiles struct {
	interfaces.FileService
	bytes string
}

func (f mcpImageFiles) GetFile(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(f.bytes)), nil
}
func TestMCPImageSizeAndFormat(t *testing.T) {
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=")
	require.NoError(t, err)
	data, mime, err := readMCPImage(context.Background(), mcpImageFiles{bytes: string(png)}, "unused")
	require.NoError(t, err)
	require.Equal(t, "image/png", mime)
	require.Equal(t, png, data)
	for _, bad := range []string{"<html>not an image</html>", strings.Repeat("x", mcpImageMaxBytes+1)} {
		_, _, err = readMCPImage(context.Background(), mcpImageFiles{bytes: bad}, "unused")
		require.Error(t, err)
	}
}

type mcpImageChunks struct {
	interfaces.ChunkService
	asset  types.ImageAsset
	filter *types.ImageListFilter
	page   *types.Pagination
}

func (c *mcpImageChunks) ListImagesByKnowledgeBaseID(_ context.Context, _ string, p *types.Pagination, f *types.ImageListFilter) (*types.PageResult, error) {
	c.filter = f
	c.page = p
	return types.NewPageResult(4, p, []types.ImageAsset{c.asset}), nil
}
func TestMCPDocumentImagesDoNotFetchUnboundURLs(t *testing.T) {
	f := newResourceURLFixture(t)
	chunks := &mcpImageChunks{asset: types.ImageAsset{ID: "image", KnowledgeID: "doc-1", URL: "https://127.0.0.1/private"}}
	f.srv.chunkService = chunks
	result := mcp.NewToolResultStructured(map[string]any{"content": "original text"}, "original text")
	f.srv.appendDocumentImages(f.ctx, f.ep, &types.Knowledge{ID: "doc-1", KnowledgeBaseID: "kb-1"}, 1, result)
	require.Equal(t, []string{"doc-1"}, chunks.filter.KnowledgeIDs)
	require.True(t, *chunks.filter.IsEnabled)
	require.Equal(t, 3, chunks.page.PageSize)
	require.Zero(t, f.files.calls)
	require.Contains(t, result.Content[len(result.Content)-1].(mcp.TextContent).Text, `"status":"unavailable"`)
	require.Contains(t, result.Content[len(result.Content)-1].(mcp.TextContent).Text, `"next_image_page":2`)
	require.Equal(t, "original text", result.StructuredContent.(map[string]any)["content"])
}

func (f *resourceURLFiles) GetFile(ctx context.Context, reference string) (io.ReadCloser, error) {
	f.tenant = types.MustTenantIDFromContext(ctx)
	return io.NopCloser(strings.NewReader("\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 32))), nil
}
func TestMCPDocumentImagesReturnAuthorizedBinary(t *testing.T) {
	f := newResourceURLFixture(t)
	f.srv.chunkService = &mcpImageChunks{asset: types.ImageAsset{ID: "image", KnowledgeID: "doc-1", URL: f.ref, Caption: "Prototype"}}
	result := mcp.NewToolResultStructured(map[string]any{"content": "text"}, "text")
	f.srv.appendDocumentImages(f.ctx, f.ep, &types.Knowledge{ID: "doc-1", KnowledgeBaseID: "kb-1"}, 1, result)
	count := 0
	for _, c := range result.Content {
		if image, ok := c.(mcp.ImageContent); ok {
			count++
			require.Equal(t, "image/png", image.MIMEType)
			require.NotEmpty(t, image.Data)
		}
	}
	require.Equal(t, 1, count)
	require.EqualValues(t, 2, f.files.tenant)
	f.ep.KnowledgeBaseIDs = types.StringArray{"different-kb"}
	denied := mcp.NewToolResultText("text")
	f.srv.appendDocumentImages(f.ctx, f.ep, &types.Knowledge{ID: "doc-1", KnowledgeBaseID: "kb-1"}, 1, denied)
	for _, c := range denied.Content {
		_, image := c.(mcp.ImageContent)
		require.False(t, image)
	}
}
