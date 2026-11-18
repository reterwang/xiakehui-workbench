ALTER TABLE tenant_skill_catalog ADD COLUMN revision INTEGER NOT NULL DEFAULT 1;
CREATE TABLE tenant_skill_revisions (
    id TEXT PRIMARY KEY, catalog_id TEXT NOT NULL, tenant_id INTEGER NOT NULL,
    revision INTEGER NOT NULL DEFAULT 0, base_revision INTEGER NOT NULL DEFAULT 0,
    name TEXT NOT NULL, version TEXT NOT NULL DEFAULT '', description TEXT NOT NULL DEFAULT '',
    instructions TEXT NOT NULL DEFAULT '', bundle_ref TEXT NOT NULL DEFAULT '', bundle_sha256 TEXT NOT NULL DEFAULT '',
    operation TEXT NOT NULL, source_revision_id TEXT NOT NULL DEFAULT '', created_by TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP, published_at DATETIME
);
CREATE UNIQUE INDEX idx_skill_revision_number ON tenant_skill_revisions(catalog_id, revision) WHERE revision > 0;
CREATE INDEX idx_skill_revision_catalog ON tenant_skill_revisions(catalog_id, created_at);
INSERT INTO tenant_skill_revisions
    (id, catalog_id, tenant_id, revision, name, version, description, instructions, bundle_ref, bundle_sha256, operation, created_by, created_at, published_at)
SELECT 'initial-' || id, id, tenant_id, 1, name, COALESCE(version,''), COALESCE(description,''), COALESCE(instructions,''),
    COALESCE(bundle_ref,''), COALESCE(bundle_sha256,''), 'initial', COALESCE(created_by,''), COALESCE(created_at,CURRENT_TIMESTAMP), COALESCE(updated_at,CURRENT_TIMESTAMP)
FROM tenant_skill_catalog WHERE deleted_at IS NULL;
