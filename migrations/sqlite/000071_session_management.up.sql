CREATE TABLE session_folders (
    id VARCHAR(36) PRIMARY KEY NOT NULL,
    tenant_id INTEGER NOT NULL,
    user_id VARCHAR(512) NOT NULL,
    name VARCHAR(80) NOT NULL,
    UNIQUE (tenant_id, user_id, name)
);

ALTER TABLE sessions ADD COLUMN archived_at DATETIME;
ALTER TABLE sessions ADD COLUMN folder_id VARCHAR(36) REFERENCES session_folders(id) ON DELETE SET NULL;

CREATE INDEX idx_sessions_folder ON sessions (folder_id) WHERE folder_id IS NOT NULL;
CREATE INDEX idx_sessions_archive ON sessions (tenant_id, user_id, archived_at DESC)
    WHERE deleted_at IS NULL AND archived_at IS NOT NULL;
