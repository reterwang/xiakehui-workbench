ALTER TABLE feishu_wiki_oauth_grants ADD COLUMN revision VARCHAR(36) NOT NULL DEFAULT '';
ALTER TABLE data_sources ADD COLUMN feishu_grant_revision VARCHAR(36) NOT NULL DEFAULT '';
