CREATE TABLE production_documents (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    owner_id VARCHAR(64) NOT NULL,
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    source_url TEXT NOT NULL DEFAULT '',
    source_id TEXT NOT NULL DEFAULT '',
    source_version TEXT NOT NULL DEFAULT '',
    source_path TEXT NOT NULL DEFAULT '',
    document_type TEXT NOT NULL DEFAULT '',
    domain TEXT NOT NULL DEFAULT '',
    scenario TEXT NOT NULL DEFAULT '',
    document_time TEXT NOT NULL DEFAULT '',
    hash VARCHAR(64) NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX production_documents_owner ON production_documents (tenant_id, owner_id, created_at);
CREATE TABLE production_runs (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    owner_id VARCHAR(64) NOT NULL,
    document_id VARCHAR(36) NOT NULL REFERENCES production_documents(id) ON DELETE CASCADE,
    model_id TEXT NOT NULL,
    status VARCHAR(24) NOT NULL,
    error TEXT NOT NULL DEFAULT '',
    progress INTEGER NOT NULL DEFAULT 0,
    dictionary TEXT NOT NULL,
    dictionary_hash VARCHAR(64) NOT NULL,
    result TEXT NOT NULL DEFAULT '',
    edits TEXT NOT NULL DEFAULT '',
    revision INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX production_runs_document ON production_runs (tenant_id, owner_id, document_id, created_at);
CREATE TABLE production_tags (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    key VARCHAR(64) NOT NULL,
    name TEXT NOT NULL,
    definition TEXT NOT NULL,
    example TEXT NOT NULL DEFAULT '',
    status VARCHAR(24) NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    run_id TEXT NOT NULL DEFAULT '',
    unit_id TEXT NOT NULL DEFAULT '',
    evidence TEXT NOT NULL DEFAULT '',
    source_title TEXT NOT NULL DEFAULT '',
    reviewer TEXT NOT NULL DEFAULT '',
    review_note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT production_tag_key UNIQUE (tenant_id, key)
);
CREATE TABLE production_edits (
    id VARCHAR(36) PRIMARY KEY,
    run_id VARCHAR(36) NOT NULL REFERENCES production_runs(id) ON DELETE CASCADE,
    actor VARCHAR(64) NOT NULL,
    revision INTEGER NOT NULL,
    units TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX production_edits_run ON production_edits (run_id, revision);
