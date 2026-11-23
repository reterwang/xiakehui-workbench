DROP INDEX idx_sessions_archive;
DROP INDEX idx_sessions_folder;
ALTER TABLE sessions DROP COLUMN folder_id;
ALTER TABLE sessions DROP COLUMN archived_at;
DROP TABLE session_folders;
