package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/contentrefs"
	"github.com/Tencent/WeKnora/internal/documentassets"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/mark3labs/mcp-go/mcp"
)

const documentAssetsFormat = "document-assets.v1"

type assetFormatKey struct{}

func documentFormat(ep *types.MCPEndpoint, req mcp.CallToolRequest) string {
	fallback := ep.DocumentResultFormat
	if fallback == "" {
		fallback = "legacy"
	}
	return req.GetString("output_format", fallback)
}

func documentMode(ctx context.Context) bool {
	mode, _ := ctx.Value(assetFormatKey{}).(bool)
	return mode
}

// documentAssetResult keeps the protocol envelope intact. Legacy wire payloads
// remain available explicitly; the document format never emits a PNG as a document.
func (s *Server) documentAssetResult(ctx context.Context, ep *types.MCPEndpoint,
	req mcp.CallToolRequest, result *mcp.CallToolResult,
) *mcp.CallToolResult {
	if s.assets == nil || result == nil || result.IsError || documentFormat(ep, req) == "legacy" {
		return result
	}
	name := req.Params.Name
	if name == "wiki_read_page" || name == "wiki_search" {
		return s.wikiAssetResult(ctx, ep, req, result)
	}
	if name != "search_knowledge" && name != "grep_chunks" && name != "read_document" && name != "ask" {
		return result
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		return mcp.NewToolResultError("document result encoding failed")
	}
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil || payload == nil {
		return result
	}
	rows := []map[string]any{}
	field := "results"
	if name == "ask" {
		field = "references"
	}
	if list, ok := payload[field].([]any); ok {
		for _, v := range list {
			if row, ok := v.(map[string]any); ok {
				rows = append(rows, row)
			}
		}
	}
	if name == "read_document" {
		if row, ok := payload["document"].(map[string]any); ok {
			row["knowledge_id"] = row["id"]
			row["content"] = payload["content"]
			if row["content"] == nil {
				row["content"] = payload["chunks"]
			}
			rows = append(rows, row)
		}
	}
	documents := []map[string]any{}
	byID := map[string]map[string]any{}
	unresolved := 0
	for _, row := range rows {
		id, _ := row["knowledge_id"].(string)
		if id == "" {
			continue
		}
		k, kb, loadErr := s.knowledgeInScope(ctx, ep, id)
		if loadErr != nil || k == nil {
			continue
		}
		parents, linkErr := s.assets.Parents(ctx, k)
		if linkErr != nil {
			return mcp.NewToolResultError("document asset relationships unavailable")
		}
		if len(parents) == 0 {
			if documentassets.IsImage(k) || documentassets.IsChild(k) {
				unresolved++
				continue
			}
			parents = []types.Knowledge{*k}
		}
		for i := range parents {
			parent := &parents[i]
			if parent.KnowledgeBaseID != kb.ID || parent.TenantID != kb.TenantID {
				continue
			}
			doc := byID[parent.ID]
			if doc == nil {
				scoped, scopeErr := s.scopedKBContext(ctx, kb, types.OrgRoleViewer)
				if scopeErr != nil {
					continue
				}
				images, attachments, hasMore, assetErr := s.documentAssets(ctx, scoped, ep,
					parent, req.GetInt("asset_offset", 0))
				if assetErr != nil {
					return mcp.NewToolResultError("document assets unavailable")
				}
				doc = map[string]any{
					"knowledge_id": parent.ID, "knowledge_base_id": kb.ID, "title": parent.Title,
					"content": "", "evidence": []any{}, "image": images, "attachments": attachments,
					"assets_has_more": hasMore,
				}
				if hasMore {
					doc["next_asset_offset"] = max(0, req.GetInt("asset_offset", 0)) + 20
				}
				byID[parent.ID] = doc
				documents = append(documents, doc)
			}
			content := row["content"]
			if content == nil {
				content = row["excerpt"]
			}
			if k.ID != parent.ID {
				if doc["content"] == "" {
					excerpt, excerptErr := s.assets.Excerpt(ctx, parent)
					if excerptErr != nil {
						return mcp.NewToolResultError("main document context unavailable")
					}
					doc["content"] = excerpt
				}
			} else if content != nil {
				text := documentContentText(content)
				previous, _ := doc["content"].(string)
				if previous != "" {
					text = previous + "\n\n" + text
				}
				runes := []rune(text)
				if len(runes) > 20000 {
					runes = runes[:20000]
					doc["content_truncated"] = true
				}
				doc["content"] = string(runes)
			}
			targets := map[string]string{}
			for _, key := range []string{"image", "attachments"} {
				for _, item := range doc[key].([]map[string]any) {
					address,
						_ := item["url"].(string)
					if address == "" {
						continue
					}
					data,
						_ := json.Marshal(item["references"])
					var refs []string
					_ = json.Unmarshal(data,
						&refs)
					for _, ref := range refs {
						targets[ref] = address
					}
				}
			}
			if text, ok := doc["content"].(string); ok {
				doc["content"] = contentrefs.RewriteImages(text, targets)
			}
			typeName := "document"
			if documentassets.IsImage(k) {
				typeName = "image_ocr"
			} else if k.ID != parent.ID {
				typeName = "attachment"
			}
			evidence := map[string]any{
				"type": typeName, "knowledge_id": k.ID,
				"title":    k.Title,
				"chunk_id": row["chunk_id"], "chunk_type": row["chunk_type"], "content": content,
				"score":       row["score"],
				"chunk_index": row["chunk_index"],
			}
			if chunkID,
				ok := row["chunk_id"].(string); ok && s.db != nil {
				var chunk types.Chunk
				if err := s.db.WithContext(ctx).Where("id = ? AND tenant_id = ? AND knowledge_id = ?",
					chunkID, k.TenantID, k.ID).First(&chunk).Error; err == nil {
					evidence["source_locators"] = chunk.SourceLocators
				}
			}
			doc["evidence"] = append(doc["evidence"].([]any), evidence)
		}
	}
	out := map[string]any{"schema_version": documentAssetsFormat, "documents": documents, "unresolved_hits": unresolved}
	for _, key := range []string{"partial_failures", "mode", "query", "truncated", "omitted_count"} {
		if value, ok := payload[key]; ok {
			out[key] = value
		}
	}
	if name == "ask" {
		out["answer"] = payload["answer"]
		out["session_id"] = payload["session_id"]
	}
	if name == "read_document" {
		for _, key := range []string{"truncated", "next_offset", "total_chunks", "offset", "limit"} {
			if v, ok := payload[key]; ok {
				out[key] = v
			}
		}
	}
	encoded, _ := json.Marshal(out)
	return mcp.NewToolResultStructured(out, string(encoded))
}

func (s *Server) wikiAssetResult(ctx context.Context,
	ep *types.MCPEndpoint, req mcp.CallToolRequest, result *mcp.CallToolResult,
) *mcp.CallToolResult {
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		return result
	}
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil || payload == nil {
		return result
	}
	sources, _ := payload["asset_sources"].(map[string]any)
	images := []map[string]any{}
	attachments := []map[string]any{}
	seen := map[string]bool{}
	for sourceKB, raw := range sources {
		ids, _ := raw.([]any)
		for _, source := range ids {
			sourceID, _ := source.(string)
			k, kb, e := s.knowledgeInScope(ctx, ep, sourceID)
			if e != nil || kb.ID != sourceKB {
				continue
			}
			parents, e := s.assets.Parents(ctx, k)
			if e != nil {
				return mcp.NewToolResultError("wiki asset relationships unavailable")
			}
			if len(parents) == 0 && !documentassets.IsImage(k) && !documentassets.IsChild(k) {
				parents = []types.Knowledge{*k}
			}
			for i := range parents {
				p := &parents[i]
				scoped, e := s.scopedKBContext(ctx, kb, types.OrgRoleViewer)
				if e != nil {
					continue
				}
				im, at, more, e := s.documentAssets(ctx, scoped, ep, p, req.GetInt("asset_offset", 0))
				if e != nil {
					return mcp.NewToolResultError("wiki assets unavailable")
				}
				if more {
					payload["assets_has_more"] = true
					payload["next_asset_offset"] = max(0, req.GetInt("asset_offset", 0)) + 20
				}
				for _, item := range im {
					id, _ := item["resource_id"].(string)
					if !seen[id] {
						seen[id] = true
						item["document_id"] = p.ID
						images = append(images, item)
					}
				}
				for _, item := range at {
					id, _ := item["resource_id"].(string)
					if !seen[id] {
						seen[id] = true
						item["document_id"] = p.ID
						attachments = append(attachments, item)
					}
				}
			}
		}
	}
	payload["schema_version"] = documentAssetsFormat
	payload["image"] = images
	payload["attachments"] = attachments
	encoded, _ := json.Marshal(payload)
	return mcp.NewToolResultStructured(payload, string(encoded))
}

func (s *Server) documentAssets(ctx, scoped context.Context, ep *types.MCPEndpoint, k *types.Knowledge, offset int,
) ([]map[string]any, []map[string]any, bool, error) {
	images := []map[string]any{}
	attachments := []map[string]any{}
	links, err := s.assets.List(scoped, k)
	if err != nil {
		return nil, nil, false, err
	}
	bindings, ok := s.resourceCatalog.(resourceBindingLookup)
	if !ok {
		return images, attachments, false, nil
	}
	resolver := &resourceURLResolver{
		server:   s,
		ctx:      ctx,
		endpoint: ep,
		bindings: bindings, kbs: map[string]*resourceKBScope{}, files: map[resourceStorageKey]interfaces.FileService{},
	}
	offset = max(0, offset)
	if offset > len(links) {
		offset = len(links)
	}
	end := min(offset+20, len(links))
	for _, link := range links[offset:end] {
		resource, readErr := s.assets.Resource(scoped, k.TenantID, link.ResourceID)
		item := map[string]any{
			"resource_id": link.ResourceID,
			"status":      "unavailable", "basis": link.Basis, "references": link.References,
		}
		if link.ChildKnowledgeID != "" {
			item["knowledge_id"] = link.ChildKnowledgeID
		}
		if readErr == nil {
			item["name"] = resource.OriginalName
			item["mime_type"] = resource.MimeType
			ref := types.BuildResourcePath(resource.Handle)
			if file := s.documentAssetFile(ctx, resolver, k, resource); file != nil {
				stream, openErr := file.GetFile(scoped, ref)
				if openErr != nil {
					if link.Kind == "image" {
						images = append(images, item)
					} else {
						attachments = append(attachments, item)
					}
					continue
				}
				prefix, readErr := io.ReadAll(io.LimitReader(stream, 512))
				_ = stream.Close()
				invalidImage := link.Kind == "image" && !strings.HasPrefix(http.DetectContentType(prefix), "image/")
				if readErr != nil || len(prefix) == 0 || invalidImage {
					if link.Kind == "image" {
						images = append(images, item)
					} else {
						attachments = append(attachments, item)
					}
					continue
				}
				if address,
					urlErr := file.GetFileURL(scoped,
					ref); urlErr == nil && (strings.HasPrefix(address, "https://") || strings.HasPrefix(address,
					"http://")) {
					item["url"] = address
					item["status"] = "available"
				}
			}
		}
		if link.Kind == "image" {
			images = append(images, item)
		} else {
			attachments = append(attachments, item)
		}
	}
	return images, attachments, end < len(links), nil
}

// documentAssetFile permits an explicitly associated source attachment as well
// as exports. Generic text URL rewriting keeps its stricter exports-only rule.
func (s *Server) documentAssetFile(ctx context.Context, resolver *resourceURLResolver,
	k *types.Knowledge, r *types.StoredResource,
) interfaces.FileService {
	if r.TenantID != k.TenantID {
		return nil
	}
	scope := resolver.knowledgeBaseScope(k.KnowledgeBaseID)
	if scope.grant == nil || scope.grant.EffectiveTenantID != k.TenantID {
		return nil
	}
	if secutils.ValidateStoragePathTenant(r.PhysicalPath, k.TenantID) != nil {
		return nil
	}
	var count int64
	if err := s.db.WithContext(ctx).Model(&types.ResourceBinding{}).Where(
		"tenant_id = ? AND owner_type = ? AND owner_id = ? AND resource_id = ? AND relation IN ?",
		k.TenantID, "knowledge", k.ID, r.ID, []string{"document_asset", "extracted_image", "attachment"},
	).Count(&count).Error; err != nil || count == 0 {
		return nil
	}
	return resolver.fileService(scope.ctx, access.FileAccess{
		Path:          r.PhysicalPath,
		OwnerTenantID: r.TenantID, StorageBackendID: r.StorageBackendID, Filename: r.OriginalName,
	})
}

// documentContentText gives one stable string shape to paged chunk and passage results.
func documentContentText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case []any:
		parts := []string{}
		for _, row := range v {
			if text := documentContentText(row); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "\n\n")
	case map[string]any:
		return documentContentText(v["content"])
	}
	return ""
}
