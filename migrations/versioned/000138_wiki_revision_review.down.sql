DROP INDEX IF EXISTS idx_wiki_pages_review;
ALTER TABLE wiki_page_revisions DROP COLUMN candidate_snapshot;
ALTER TABLE wiki_page_revisions DROP COLUMN review_reason;
ALTER TABLE wiki_page_revisions DROP COLUMN reviewed_at;
ALTER TABLE wiki_page_revisions DROP COLUMN reviewer_id;
ALTER TABLE wiki_page_revisions DROP COLUMN review_state;
ALTER TABLE wiki_pages DROP COLUMN review_state;
ALTER TABLE wiki_pages DROP COLUMN review_version;
