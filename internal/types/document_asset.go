package types

import (
	"context"
	"time"
)

type documentAssetScopeKey struct{}

// WithDocumentAssetScope restricts an MCP QA run's recall without changing
// web/IM retrieval. The scope is server-built after endpoint authorization.
func WithDocumentAssetScope(ctx context.Context, scope map[string][]string) context.Context {
	return context.WithValue(ctx, documentAssetScopeKey{}, scope)
}

// DocumentAssetScope returns the optional restriction for a server-owned run.
func DocumentAssetScope(ctx context.Context) (map[string][]string, bool) {
	scope, ok := ctx.Value(documentAssetScopeKey{}).(map[string][]string)
	return scope, ok
}

// DocumentAsset is an explicit, version-bound relationship. File authorization
// remains in resource_bindings; OCR-derived chunk_images is only enrichment.
type DocumentAsset struct {
	DocumentID          string    `json:"document_id" gorm:"primaryKey"`
	ResourceID          string    `json:"resource_id" gorm:"primaryKey"`
	TenantID            uint64    `json:"tenant_id"`
	KnowledgeBaseID     string    `json:"knowledge_base_id"`
	ChildKnowledgeID    string    `json:"child_knowledge_id,omitempty"`
	Kind                string    `json:"kind"`
	Basis               string    `json:"basis"`
	References          JSON      `json:"references"`
	DocumentFingerprint string    `json:"-"`
	ChildFingerprint    string    `json:"-"`
	CreatedAt           time.Time `json:"created_at"`
}

// TableName identifies the derived, rebuildable relationship table.
func (DocumentAsset) TableName() string { return "document_assets" }
