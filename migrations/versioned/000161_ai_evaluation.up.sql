-- Migration: 000161_ai_evaluation
DO $$ BEGIN RAISE NOTICE '[Migration 000161] Creating AI evaluation workbench tables'; END $$;

CREATE TABLE IF NOT EXISTS ai_eval_datasets (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    name VARCHAR(255) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    tags JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_by VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_ai_eval_datasets_tenant_updated
    ON ai_eval_datasets (tenant_id, deleted_at, updated_at DESC);

CREATE TABLE IF NOT EXISTS ai_eval_cases (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    dataset_id VARCHAR(36) NOT NULL,
    seq_no INT NOT NULL DEFAULT 0,
    query TEXT NOT NULL,
    expected_answer TEXT NOT NULL DEFAULT '',
    expected_sources JSONB NOT NULL DEFAULT '[]'::jsonb,
    expected_tools JSONB NOT NULL DEFAULT '[]'::jsonb,
    tags JSONB NOT NULL DEFAULT '[]'::jsonb,
    source_session_id VARCHAR(36) NOT NULL DEFAULT '',
    source_message_id VARCHAR(36) NOT NULL DEFAULT '',
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_ai_eval_cases_dataset_seq
    ON ai_eval_cases (dataset_id, deleted_at, seq_no);
CREATE INDEX IF NOT EXISTS idx_ai_eval_cases_tenant_dataset
    ON ai_eval_cases (tenant_id, dataset_id);

CREATE TABLE IF NOT EXISTS ai_eval_runs (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    run_type VARCHAR(20) NOT NULL,
    name VARCHAR(255) NOT NULL DEFAULT '',
    dataset_id VARCHAR(36) NOT NULL DEFAULT '',
    agent_id VARCHAR(36) NOT NULL DEFAULT '',
    agent_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    judge_enabled BOOLEAN NOT NULL DEFAULT false,
    judge_model_id VARCHAR(64) NOT NULL DEFAULT '',
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    total_cases INT NOT NULL DEFAULT 0,
    completed_cases INT NOT NULL DEFAULT 0,
    failed_cases INT NOT NULL DEFAULT 0,
    summary_metrics JSONB NOT NULL DEFAULT '{}'::jsonb,
    error_message TEXT NOT NULL DEFAULT '',
    created_by VARCHAR(64) NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_ai_eval_runs_tenant_type_created
    ON ai_eval_runs (tenant_id, run_type, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_ai_eval_runs_tenant_dataset_created
    ON ai_eval_runs (tenant_id, dataset_id, created_at DESC);

CREATE TABLE IF NOT EXISTS ai_eval_results (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    run_id VARCHAR(36) NOT NULL,
    case_id VARCHAR(36) NOT NULL DEFAULT '',
    seq_no INT NOT NULL DEFAULT 0,
    query TEXT NOT NULL,
    expected_answer TEXT NOT NULL DEFAULT '',
    expected_sources JSONB NOT NULL DEFAULT '[]'::jsonb,
    expected_tools JSONB NOT NULL DEFAULT '[]'::jsonb,
    actual_answer TEXT NOT NULL DEFAULT '',
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    error_message TEXT NOT NULL DEFAULT '',
    trace_id VARCHAR(64) NOT NULL DEFAULT '',
    trace_completeness VARCHAR(24) NOT NULL DEFAULT 'full',
    source_session_id VARCHAR(36) NOT NULL DEFAULT '',
    source_message_id VARCHAR(36) NOT NULL DEFAULT '',
    duration_ms BIGINT NOT NULL DEFAULT 0,
    ttft_ms BIGINT NOT NULL DEFAULT 0,
    token_usage JSONB NOT NULL DEFAULT '{}'::jsonb,
    steps_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    raw_spans_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    rule_metrics_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    judge_status VARCHAR(20) NOT NULL DEFAULT 'none',
    judge_result_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    human_verdict VARCHAR(20) NOT NULL DEFAULT '',
    human_score DOUBLE PRECISION,
    human_attribution_tags JSONB NOT NULL DEFAULT '[]'::jsonb,
    human_note TEXT NOT NULL DEFAULT '',
    human_reviewed_by VARCHAR(64) NOT NULL DEFAULT '',
    human_reviewed_at TIMESTAMPTZ,
    langfuse_synced_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_ai_eval_results_run_seq
    ON ai_eval_results (run_id, seq_no);
CREATE INDEX IF NOT EXISTS idx_ai_eval_results_tenant_source_msg
    ON ai_eval_results (tenant_id, source_message_id);
CREATE INDEX IF NOT EXISTS idx_ai_eval_results_tenant_trace
    ON ai_eval_results (tenant_id, trace_id);
