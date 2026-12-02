package mcpserver

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/documentassets"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"
)

type assetKnowledgeService struct {
	interfaces.KnowledgeService
	knowledge *types.Knowledge
}

func (s *assetKnowledgeService) GetKnowledgeByIDOnly(context.Context, string) (*types.Knowledge, error) {
	return s.knowledge, nil
}

func TestDocumentAssetEnvelopeUsesAuthorizedFilesWithoutOCR(t *testing.T) {
	f := newResourceURLFixture(t)
	f.ep.DocumentResultFormat = documentAssetsFormat
	require.NoError(t, f.db.AutoMigrate(&types.DocumentAsset{}))
	f.srv.assets = documentassets.NewService(f.db, f.srv.resourceCatalog, f.srv.fileService, f.srv.storageResolver)
	f.srv.db = f.db
	var k types.Knowledge
	require.NoError(t, f.db.First(&k, "id = ?", "doc-1").Error)
	resource, err := f.srv.resourceCatalog.Resolve(f.ctx, f.ref)
	require.NoError(t, err)
	require.NoError(t, f.db.Create(&types.DocumentAsset{
		DocumentID: k.ID, ResourceID: resource.ID, TenantID: k.TenantID,
		KnowledgeBaseID: k.KnowledgeBaseID,
		Kind:            "image", Basis: "embedded", DocumentFingerprint: documentassets.Fingerprint(&k),
		References: types.JSON(`[]`),
	}).Error)
	images, attachments, more, err := f.srv.documentAssets(f.ctx, f.ctx, f.ep, &k, 0)
	require.NoError(t, err)
	require.Len(t, images, 1)
	require.Empty(t, attachments)
	require.False(t, more)
	require.Equal(t, "available", images[0]["status"])
	require.Contains(t, images[0]["url"], "https://")
	f.ep.KnowledgeBaseIDs = types.StringArray{"different-kb"}
	images, _, _, err = f.srv.documentAssets(f.ctx, f.ctx, f.ep, &k, 0)
	require.NoError(t, err)
	require.NotContains(t, images[0], "url")
	require.Equal(t, "unavailable", images[0]["status"])
}

func TestImageHitWithNoRelationshipIsNotReturnedAsDocument(t *testing.T) {
	f := newResourceURLFixture(t)
	f.ep.DocumentResultFormat = documentAssetsFormat
	require.NoError(t, f.db.AutoMigrate(&types.DocumentAsset{}))
	f.srv.assets = documentassets.NewService(f.db, f.srv.resourceCatalog, f.srv.fileService, f.srv.storageResolver)
	f.srv.db = f.db
	// The fixture knowledge service resolves doc-1 through the same KB authorization path.
	f.srv.knowledgeService = &assetKnowledgeService{knowledge: &types.Knowledge{
		ID:       "doc-1",
		TenantID: 2, KnowledgeBaseID: "kb-1", FileType: "png", Title: "screen.png",
	}}
	result := mcp.NewToolResultStructured(map[string]any{"results": []any{map[string]any{
		"knowledge_id": "doc-1",
		"content":      "OCR",
	}}}, "screen.png")
	req := mcp.CallToolRequest{}
	req.Params.Name = "search_knowledge"
	got := f.srv.documentAssetResult(f.ctx, f.ep, req, result)
	require.False(t, got.IsError)
	raw, err := json.Marshal(got.StructuredContent)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"documents":[]`)
	require.NotContains(t, got.Content[0].(mcp.TextContent).Text, "screen.png")
}

func TestExistingEndpointDefaultsToLegacyAndExplicitOverrideIsSupported(t *testing.T) {
	ep := &types.MCPEndpoint{}
	req := mcp.CallToolRequest{}
	require.Equal(t, "legacy", documentFormat(ep, req))
	ep.DocumentResultFormat = documentAssetsFormat
	require.Equal(t, documentAssetsFormat, documentFormat(ep, req))
	req.Params.Arguments = map[string]any{"output_format": "legacy"}
	require.Equal(t, "legacy", documentFormat(ep, req))
}

func TestAssociatedSourceAttachmentIsReadableWithoutOpeningGenericSourceDownloads(t *testing.T) {
	f := newResourceURLFixture(t)
	f.srv.db = f.db
	require.NoError(t, f.db.AutoMigrate(&types.DocumentAsset{}))
	f.srv.assets = documentassets.NewService(f.db, f.srv.resourceCatalog, f.srv.fileService, f.srv.storageResolver)
	resource, err := f.srv.resourceCatalog.Resolve(f.ctx, f.ref)
	require.NoError(t, err)
	f.updateResource(t, map[string]any{"physical_path": "local://2/original/source.png"})
	require.NoError(t, f.db.Where("resource_id = ?", resource.ID).Delete(&types.ResourceBinding{}).Error)
	require.NoError(t, f.db.Create(&types.ResourceBinding{
		ResourceID: resource.ID, TenantID: 2,
		OwnerType: "knowledge", OwnerID: "doc-1", Relation: "document_asset",
	}).Error)
	var k types.Knowledge
	require.NoError(t, f.db.First(&k, "id = ?", "doc-1").Error)
	require.NoError(t, f.db.Create(&types.DocumentAsset{
		DocumentID: k.ID, ResourceID: resource.ID, TenantID: 2,
		KnowledgeBaseID: "kb-1", Kind: "image", Basis: "source", References: types.JSON(`[]`),
		DocumentFingerprint: documentassets.Fingerprint(&k),
	}).Error)
	images, _, _, err := f.srv.documentAssets(f.ctx, f.ctx, f.ep, &k, 0)
	require.NoError(t, err)
	require.Equal(t, "available", images[0]["status"])
	// The old arbitrary-reference rewrite cannot use the original-file namespace.
	legacy := f.rewrite(mcp.NewToolResultText(f.ref))
	require.Equal(t, f.ref, legacy.Content[0].(mcp.TextContent).Text)
}
