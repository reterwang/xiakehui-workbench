ALTER TABLE session_folders ADD COLUMN pinned_at DATETIME;
ALTER TABLE session_folders ADD COLUMN archived_at DATETIME;

CREATE TABLE session_shares (
    id VARCHAR(36) PRIMARY KEY NOT NULL,
    session_id VARCHAR(36) NOT NULL UNIQUE REFERENCES sessions(id) ON DELETE CASCADE,
    owner_id VARCHAR(512) NOT NULL,
    snapshot TEXT NOT NULL,
    created_at DATETIME NOT NULL
);
