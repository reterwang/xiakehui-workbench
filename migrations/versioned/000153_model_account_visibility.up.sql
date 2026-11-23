ALTER TABLE models ADD COLUMN account_visibility JSONB NOT NULL DEFAULT '{"mode":"include","user_ids":[]}';
UPDATE models SET account_visibility = '{"mode":"all","user_ids":[]}';
