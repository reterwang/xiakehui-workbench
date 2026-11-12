CREATE TABLE IF NOT EXISTS platform_infrastructures (
    id INTEGER PRIMARY KEY,
    tenant_id INTEGER NOT NULL REFERENCES tenants(id)
);
