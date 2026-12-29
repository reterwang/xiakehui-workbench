ALTER TABLE feishu_wiki_oauth_grants ADD COLUMN revision TEXT NOT NULL DEFAULT '';
ALTER TABLE data_sources ADD COLUMN feishu_grant_revision TEXT NOT NULL DEFAULT '';
