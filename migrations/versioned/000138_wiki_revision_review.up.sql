ALTER TABLE wiki_pages ADD COLUMN review_version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE wiki_pages ADD COLUMN review_state VARCHAR(16) NOT NULL DEFAULT '';
ALTER TABLE wiki_page_revisions ADD COLUMN review_state VARCHAR(16) NOT NULL DEFAULT '';
ALTER TABLE wiki_page_revisions ADD COLUMN reviewer_id VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE wiki_page_revisions ADD COLUMN reviewed_at TIMESTAMPTZ;
ALTER TABLE wiki_page_revisions ADD COLUMN review_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE wiki_page_revisions ADD COLUMN candidate_snapshot TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_wiki_pages_review ON wiki_pages (knowledge_base_id, review_state, review_version);
