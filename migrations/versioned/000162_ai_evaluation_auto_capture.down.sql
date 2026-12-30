DROP INDEX IF EXISTS idx_ai_eval_runs_auto_retention;
DROP INDEX IF EXISTS idx_ai_eval_runs_tenant_updated;
DROP INDEX IF EXISTS idx_ai_eval_runs_auto_session;
ALTER TABLE ai_eval_runs DROP COLUMN IF EXISTS source_session_id;
