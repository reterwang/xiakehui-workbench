ALTER TABLE tenant_skill_catalog ADD COLUMN revision BIGINT NOT NULL DEFAULT 1;
CREATE TABLE tenant_skill_revisions (
    id VARCHAR(64) PRIMARY KEY,
    catalog_id VARCHAR(36) NOT NULL,
    tenant_id BIGINT NOT NULL,
    revision BIGINT NOT NULL DEFAULT 0,
    base_revision BIGINT NOT NULL DEFAULT 0,
    name VARCHAR(255) NOT NULL,
    version VARCHAR(64) NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    instructions TEXT NOT NULL DEFAULT '',
    bundle_ref TEXT NOT NULL DEFAULT '',
    bundle_sha256 VARCHAR(64) NOT NULL DEFAULT '',
    operation VARCHAR(20) NOT NULL,
    source_revision_id VARCHAR(64) NOT NULL DEFAULT '',
    created_by VARCHAR(36) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    published_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX idx_skill_revision_number ON tenant_skill_revisions(catalog_id, revision) WHERE revision > 0;
CREATE INDEX idx_skill_revision_catalog ON tenant_skill_revisions(catalog_id, created_at);
INSERT INTO tenant_skill_revisions
    (id, catalog_id, tenant_id, revision, name, version, description, instructions, bundle_ref, bundle_sha256, operation, created_by, created_at, published_at)
SELECT 'initial-' || id, id, tenant_id, 1, name, COALESCE(version,''), COALESCE(description,''), COALESCE(instructions,''),
    COALESCE(bundle_ref,''), COALESCE(bundle_sha256,''), 'initial', COALESCE(created_by,''), COALESCE(created_at,CURRENT_TIMESTAMP), COALESCE(updated_at,CURRENT_TIMESTAMP)
FROM tenant_skill_catalog WHERE deleted_at IS NULL;
