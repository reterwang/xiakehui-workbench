ALTER TABLE tenant_skill_catalog ADD COLUMN zloop_origin VARCHAR(64);
CREATE UNIQUE INDEX uq_tenant_skill_catalog_zloop_origin
    ON tenant_skill_catalog (tenant_id, created_by, zloop_origin)
    WHERE zloop_origin IS NOT NULL AND deleted_at IS NULL;
