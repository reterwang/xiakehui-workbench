CREATE TABLE document_assets (
    document_id TEXT NOT NULL,
    resource_id TEXT NOT NULL,
    tenant_id INTEGER NOT NULL,
    knowledge_base_id TEXT NOT NULL,
    child_knowledge_id TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL CHECK (kind IN ('image', 'attachment')),
    basis TEXT NOT NULL,
    "references" TEXT NOT NULL DEFAULT '[]',
    document_fingerprint TEXT NOT NULL,
    child_fingerprint TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (document_id, resource_id)
);
CREATE INDEX idx_document_assets_child ON document_assets (tenant_id, knowledge_base_id, child_knowledge_id);
ALTER TABLE mcp_endpoints ADD COLUMN document_result_format TEXT NOT NULL DEFAULT 'legacy';
