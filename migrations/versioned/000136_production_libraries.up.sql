CREATE TABLE production_libraries (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    owner_id VARCHAR(64) NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX production_libraries_owner ON production_libraries (tenant_id, owner_id);
ALTER TABLE production_documents ADD COLUMN library_id VARCHAR(36) NOT NULL DEFAULT '';
CREATE INDEX production_documents_library ON production_documents (library_id, tenant_id, owner_id);
