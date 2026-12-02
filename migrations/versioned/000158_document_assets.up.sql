CREATE TABLE document_assets (
    document_id VARCHAR(36) NOT NULL,
    resource_id VARCHAR(36) NOT NULL,
    tenant_id BIGINT NOT NULL,
    knowledge_base_id VARCHAR(36) NOT NULL,
    child_knowledge_id VARCHAR(36) NOT NULL DEFAULT '',
    kind VARCHAR(16) NOT NULL CHECK (kind IN ('image', 'attachment')),
    basis VARCHAR(24) NOT NULL,
    "references" JSONB NOT NULL DEFAULT '[]',
    document_fingerprint VARCHAR(64) NOT NULL,
    child_fingerprint VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (document_id, resource_id)
);
CREATE INDEX idx_document_assets_child ON document_assets (tenant_id, knowledge_base_id, child_knowledge_id);
ALTER TABLE mcp_endpoints ADD COLUMN document_result_format VARCHAR(32) NOT NULL DEFAULT 'legacy';
