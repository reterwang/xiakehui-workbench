ALTER TABLE ai_eval_runs ADD COLUMN source_session_id TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_ai_eval_runs_auto_session
    ON ai_eval_runs (tenant_id, run_type, source_session_id)
    WHERE source_session_id <> '' AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_ai_eval_runs_tenant_updated
    ON ai_eval_runs (tenant_id, deleted_at, updated_at DESC, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_ai_eval_runs_auto_retention
    ON ai_eval_runs (run_type, updated_at)
    WHERE deleted_at IS NULL;
