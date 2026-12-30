CREATE TABLE IF NOT EXISTS ai_eval_datasets (
    id TEXT PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    tags TEXT NOT NULL DEFAULT '[]',
    created_by TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME
);

CREATE INDEX IF NOT EXISTS idx_ai_eval_datasets_tenant_updated
    ON ai_eval_datasets (tenant_id, deleted_at, updated_at DESC);

CREATE TABLE IF NOT EXISTS ai_eval_cases (
    id TEXT PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    dataset_id TEXT NOT NULL,
    seq_no INTEGER NOT NULL DEFAULT 0,
    query TEXT NOT NULL,
    expected_answer TEXT NOT NULL DEFAULT '',
    expected_sources TEXT NOT NULL DEFAULT '[]',
    expected_tools TEXT NOT NULL DEFAULT '[]',
    tags TEXT NOT NULL DEFAULT '[]',
    source_session_id TEXT NOT NULL DEFAULT '',
    source_message_id TEXT NOT NULL DEFAULT '',
    metadata TEXT NOT NULL DEFAULT '{}',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME
);

CREATE INDEX IF NOT EXISTS idx_ai_eval_cases_dataset_seq
    ON ai_eval_cases (dataset_id, deleted_at, seq_no);
CREATE INDEX IF NOT EXISTS idx_ai_eval_cases_tenant_dataset
    ON ai_eval_cases (tenant_id, dataset_id);

CREATE TABLE IF NOT EXISTS ai_eval_runs (
    id TEXT PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    run_type TEXT NOT NULL,
    name TEXT NOT NULL DEFAULT '',
    dataset_id TEXT NOT NULL DEFAULT '',
    agent_id TEXT NOT NULL DEFAULT '',
    agent_snapshot TEXT NOT NULL DEFAULT '{}',
    judge_enabled INTEGER NOT NULL DEFAULT 0,
    judge_model_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending',
    total_cases INTEGER NOT NULL DEFAULT 0,
    completed_cases INTEGER NOT NULL DEFAULT 0,
    failed_cases INTEGER NOT NULL DEFAULT 0,
    summary_metrics TEXT NOT NULL DEFAULT '{}',
    error_message TEXT NOT NULL DEFAULT '',
    created_by TEXT NOT NULL DEFAULT '',
    started_at DATETIME,
    finished_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME
);

CREATE INDEX IF NOT EXISTS idx_ai_eval_runs_tenant_type_created
    ON ai_eval_runs (tenant_id, run_type, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_ai_eval_runs_tenant_dataset_created
    ON ai_eval_runs (tenant_id, dataset_id, created_at DESC);

CREATE TABLE IF NOT EXISTS ai_eval_results (
    id TEXT PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    run_id TEXT NOT NULL,
    case_id TEXT NOT NULL DEFAULT '',
    seq_no INTEGER NOT NULL DEFAULT 0,
    query TEXT NOT NULL,
    expected_answer TEXT NOT NULL DEFAULT '',
    expected_sources TEXT NOT NULL DEFAULT '[]',
    expected_tools TEXT NOT NULL DEFAULT '[]',
    actual_answer TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending',
    error_message TEXT NOT NULL DEFAULT '',
    trace_id TEXT NOT NULL DEFAULT '',
    trace_completeness TEXT NOT NULL DEFAULT 'full',
    source_session_id TEXT NOT NULL DEFAULT '',
    source_message_id TEXT NOT NULL DEFAULT '',
    duration_ms INTEGER NOT NULL DEFAULT 0,
    ttft_ms INTEGER NOT NULL DEFAULT 0,
    token_usage TEXT NOT NULL DEFAULT '{}',
    steps_json TEXT NOT NULL DEFAULT '[]',
    raw_spans_json TEXT NOT NULL DEFAULT '[]',
    rule_metrics_json TEXT NOT NULL DEFAULT '{}',
    judge_status TEXT NOT NULL DEFAULT 'none',
    judge_result_json TEXT NOT NULL DEFAULT '{}',
    human_verdict TEXT NOT NULL DEFAULT '',
    human_score REAL,
    human_attribution_tags TEXT NOT NULL DEFAULT '[]',
    human_note TEXT NOT NULL DEFAULT '',
    human_reviewed_by TEXT NOT NULL DEFAULT '',
    human_reviewed_at DATETIME,
    langfuse_synced_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_ai_eval_results_run_seq
    ON ai_eval_results (run_id, seq_no);
CREATE INDEX IF NOT EXISTS idx_ai_eval_results_tenant_source_msg
    ON ai_eval_results (tenant_id, source_message_id);
CREATE INDEX IF NOT EXISTS idx_ai_eval_results_tenant_trace
    ON ai_eval_results (tenant_id, trace_id);
