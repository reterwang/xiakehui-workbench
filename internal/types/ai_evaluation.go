package types

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// AI evaluation run types.
const (
	EvalRunTypeSingle  = "single"
	EvalRunTypeBatch   = "batch"
	EvalRunTypeReplay  = "replay"
	EvalRunTypeWebChat = "web_chat"
	EvalRunTypeMCPCall = "mcp_call"
)

// IsAutoCapturedEvalRunType reports whether runType is populated automatically
// from live traffic (Web chat turns or MCP tool calls) rather than triggered
// manually in the evaluation workbench.
func IsAutoCapturedEvalRunType(runType string) bool {
	return runType == EvalRunTypeWebChat || runType == EvalRunTypeMCPCall
}

// AI evaluation run statuses.
const (
	EvalRunStatusPending   = "pending"
	EvalRunStatusRunning   = "running"
	EvalRunStatusCompleted = "completed"
	EvalRunStatusFailed    = "failed"
	EvalRunStatusCancelled = "cancelled"
)

// AI evaluation judge statuses.
const (
	EvalJudgeStatusNone      = "none"
	EvalJudgeStatusPending   = "pending"
	EvalJudgeStatusRunning   = "running"
	EvalJudgeStatusCompleted = "completed"
	EvalJudgeStatusFailed    = "failed"
)

// AI evaluation trace completeness values.
const (
	EvalTraceCompletenessFull           = "full"
	EvalTraceCompletenessMessageSummary = "message_summary"
)

// AI evaluation human verdicts.
const (
	EvalHumanVerdictPass        = "pass"
	EvalHumanVerdictFail        = "fail"
	EvalHumanVerdictNeedsReview = "needs_review"
)

// DefaultEvalAttributionTags are the preset root-cause attribution labels shown in the UI.
var DefaultEvalAttributionTags = []string{
	"召回遗漏",
	"检索噪声",
	"重排误杀",
	"文档切分不佳",
	"查询改写偏差",
	"工具选错/入参错",
	"幻觉/未忠实原文",
	"回答不完整",
	"Prompt 约束不足",
}

// EvalStringSlice stores []string as JSON across PostgreSQL and SQLite.
type EvalStringSlice []string

func (s EvalStringSlice) Value() (driver.Value, error) {
	if s == nil {
		return "[]", nil
	}
	b, err := json.Marshal(s)
	return string(b), err
}

func (s *EvalStringSlice) Scan(value interface{}) error {
	return scanEvalJSON(value, s, []string{})
}

// EvalJSONMap stores map[string]interface{} as JSON across PostgreSQL and SQLite.
type EvalJSONMap map[string]interface{}

func (m EvalJSONMap) Value() (driver.Value, error) {
	if m == nil {
		return "{}", nil
	}
	b, err := json.Marshal(m)
	return string(b), err
}

func (m *EvalJSONMap) Scan(value interface{}) error {
	return scanEvalJSON(value, m, map[string]interface{}{})
}

// EvalRawJSON stores arbitrary JSON arrays/objects as JSON across PostgreSQL and SQLite.
type EvalRawJSON json.RawMessage

func (r EvalRawJSON) Value() (driver.Value, error) {
	if len(r) == 0 {
		return "[]", nil
	}
	return string(r), nil
}

func (r *EvalRawJSON) Scan(value interface{}) error {
	if value == nil {
		*r = nil
		return nil
	}
	switch v := value.(type) {
	case []byte:
		cp := make([]byte, len(v))
		copy(cp, v)
		*r = cp
	case string:
		*r = []byte(v)
	default:
		return fmt.Errorf("EvalRawJSON: unsupported scan type %T", value)
	}
	return nil
}

func (r EvalRawJSON) MarshalJSON() ([]byte, error) {
	if len(r) == 0 {
		return []byte("null"), nil
	}
	return r, nil
}

func (r *EvalRawJSON) UnmarshalJSON(data []byte) error {
	cp := make([]byte, len(data))
	copy(cp, data)
	*r = cp
	return nil
}

func scanEvalJSON[T any](value interface{}, dst *T, fallback T) error {
	if value == nil {
		*dst = fallback
		return nil
	}
	var raw []byte
	switch v := value.(type) {
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return fmt.Errorf("scanEvalJSON: unsupported type %T", value)
	}
	if len(raw) == 0 {
		*dst = fallback
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return errors.New("scanEvalJSON: " + err.Error())
	}
	return nil
}

// EvalAgentSnapshot captures the agent configuration used during a run for reproducibility.
type EvalAgentSnapshot struct {
	AgentID          string   `json:"agent_id"`
	Name             string   `json:"name"`
	AgentMode        string   `json:"agent_mode"`
	ModelID          string   `json:"model_id,omitempty"`
	RerankModelID    string   `json:"rerank_model_id,omitempty"`
	KnowledgeBaseIDs []string `json:"knowledge_base_ids,omitempty"`
	Temperature      float64  `json:"temperature,omitempty"`
	MaxIterations    int      `json:"max_iterations,omitempty"`
	WebSearchEnabled bool     `json:"web_search_enabled,omitempty"`
}

func (s *EvalAgentSnapshot) Value() (driver.Value, error) {
	if s == nil {
		return "{}", nil
	}
	b, err := json.Marshal(s)
	return string(b), err
}

func (s *EvalAgentSnapshot) Scan(value interface{}) error {
	if value == nil {
		return nil
	}
	var tmp EvalAgentSnapshot
	if err := scanEvalJSON(value, &tmp, EvalAgentSnapshot{}); err != nil {
		return err
	}
	*s = tmp
	return nil
}

// EvalRagHit represents one retrieved or filtered chunk preview.
type EvalRagHit struct {
	Rank           int     `json:"rank,omitempty"`
	ChunkID        string  `json:"chunk_id,omitempty"`
	KnowledgeID    string  `json:"knowledge_id,omitempty"`
	KnowledgeTitle string  `json:"knowledge_title,omitempty"`
	Engine         string  `json:"engine,omitempty"`
	Retriever      string  `json:"retriever,omitempty"`
	Score          float64 `json:"score"`
	VectorScore    float64 `json:"vector_score,omitempty"`
	MatchType      string  `json:"match_type,omitempty"`
	SourceType     string  `json:"source_type,omitempty"`
	Decision       string  `json:"decision,omitempty"`
	Reason         string  `json:"reason,omitempty"`
	Preview        string  `json:"preview,omitempty"`
}

// EvalRerankItem captures rank and score changes before vs after reranking.
type EvalRerankItem struct {
	ChunkID        string  `json:"chunk_id,omitempty"`
	KnowledgeID    string  `json:"knowledge_id,omitempty"`
	KnowledgeTitle string  `json:"knowledge_title,omitempty"`
	BeforeRank     int     `json:"before_rank"`
	AfterRank      int     `json:"after_rank,omitempty"` // 0 means dropped
	RankDelta      int     `json:"rank_delta,omitempty"`
	RetrievalScore float64 `json:"retrieval_score"`
	RerankScore    float64 `json:"rerank_score,omitempty"`
	Decision       string  `json:"decision"` // kept | dropped | fallback
	Reason         string  `json:"reason,omitempty"`
	Preview        string  `json:"preview,omitempty"`
}

// EvalRagDetail stores structured diagnostics for retrieval and reranking steps.
type EvalRagDetail struct {
	VectorHits         int              `json:"vector_hits"`
	KeywordHits        int              `json:"keyword_hits"`
	TotalInitialHits   int              `json:"total_initial_hits"`
	KeptAfterFilter    int              `json:"kept_after_filter"`
	FilteredOutCount   int              `json:"filtered_out_count"`
	RerankInputCount   int              `json:"rerank_input_count,omitempty"`
	RerankKeptCount    int              `json:"rerank_kept_count,omitempty"`
	RerankDroppedCount int              `json:"rerank_dropped_count,omitempty"`
	TopScore           float64          `json:"top_score,omitempty"`
	AvgScore           float64          `json:"avg_score,omitempty"`
	InitialHits        []EvalRagHit     `json:"initial_hits,omitempty"`
	FilteredOutHits    []EvalRagHit     `json:"filtered_out_hits,omitempty"`
	RerankComparisons  []EvalRerankItem `json:"rerank_comparisons,omitempty"`
	FinalHits          []EvalRagHit     `json:"final_hits,omitempty"`
	Notes              []string         `json:"notes,omitempty"`
}

// EvalToolDetail stores tool invocation arguments and output.
type EvalToolDetail struct {
	ToolName string      `json:"tool_name"`
	Args     interface{} `json:"args,omitempty"`
	Output   interface{} `json:"output,omitempty"`
	Success  bool        `json:"success"`
	Error    string      `json:"error,omitempty"`
}

// EvalStep is the unified human-readable step model rendered by EvalTraceInspector.
type EvalStep struct {
	StepID string `json:"step_id"`
	// StepType values: input|query_rewrite|memory_recall|rag_retrieve|rag_rerank|agent_think|tool_call|final_answer
	StepType       string          `json:"step_type"`
	Title          string          `json:"title"`
	Status         string          `json:"status"` // ok|warning|error
	StartOffsetMs  int64           `json:"start_offset_ms"`
	DurationMs     int64           `json:"duration_ms"`
	Model          string          `json:"model,omitempty"`
	Input          interface{}     `json:"input,omitempty"`
	Output         interface{}     `json:"output,omitempty"`
	TokenUsage     *TokenUsage     `json:"token_usage,omitempty"`
	RagDetail      *EvalRagDetail  `json:"rag_detail,omitempty"`
	ToolDetail     *EvalToolDetail `json:"tool_detail,omitempty"`
	Children       []EvalStep      `json:"children,omitempty"`
	RelatedSpanIDs []string        `json:"related_span_ids,omitempty"`
	Error          string          `json:"error,omitempty"`
}

// EvalStepSlice stores []EvalStep as JSON.
type EvalStepSlice []EvalStep

func (s EvalStepSlice) Value() (driver.Value, error) {
	if s == nil {
		return "[]", nil
	}
	b, err := json.Marshal(s)
	return string(b), err
}

func (s *EvalStepSlice) Scan(value interface{}) error {
	return scanEvalJSON(value, s, []EvalStep{})
}

// EvalRuleMetrics holds deterministic zero-cost metrics computed from steps and references.
type EvalRuleMetrics struct {
	TotalDurationMs     int64              `json:"total_duration_ms"`
	RetrievalDurationMs int64              `json:"retrieval_duration_ms"`
	RerankDurationMs    int64              `json:"rerank_duration_ms"`
	LLMDurationMs       int64              `json:"llm_duration_ms"`
	ToolDurationMs      int64              `json:"tool_duration_ms"`
	TotalTokens         int                `json:"total_tokens"`
	PromptTokens        int                `json:"prompt_tokens"`
	CompletionTokens    int                `json:"completion_tokens"`
	CachedTokens        int                `json:"cached_tokens,omitempty"`
	CacheHitRate        float64            `json:"cache_hit_rate,omitempty"`
	VectorHits          int                `json:"vector_hits"`
	KeywordHits         int                `json:"keyword_hits"`
	InitialRagHits      int                `json:"initial_rag_hits"`
	FilteredOutCount    int                `json:"filtered_out_count"`
	FilterDropRate      float64            `json:"filter_drop_rate,omitempty"`
	RerankKeptCount     int                `json:"rerank_kept_count"`
	RerankDroppedCount  int                `json:"rerank_dropped_count"`
	RerankKeepRate      float64            `json:"rerank_keep_rate,omitempty"`
	TopRagScore         float64            `json:"top_rag_score,omitempty"`
	AvgRagScore         float64            `json:"avg_rag_score,omitempty"`
	ToolCallCount       int                `json:"tool_call_count"`
	ToolErrorCount      int                `json:"tool_error_count"`
	HitAtK              *float64           `json:"hit_at_k,omitempty"`
	SourcePrecision     *float64           `json:"source_precision,omitempty"`
	SourceRecall        *float64           `json:"source_recall,omitempty"`
	SourceMRR           *float64           `json:"source_mrr,omitempty"`
	ToolHitRate         *float64           `json:"tool_hit_rate,omitempty"`
	RougeL              *float64           `json:"rouge_l,omitempty"`
	Bleu1               *float64           `json:"bleu_1,omitempty"`
	StageDurationRatios map[string]float64 `json:"stage_duration_ratios,omitempty"`
}

func (m *EvalRuleMetrics) Value() (driver.Value, error) {
	if m == nil {
		return "{}", nil
	}
	b, err := json.Marshal(m)
	return string(b), err
}

func (m *EvalRuleMetrics) Scan(value interface{}) error {
	if value == nil {
		return nil
	}
	var tmp EvalRuleMetrics
	if err := scanEvalJSON(value, &tmp, EvalRuleMetrics{}); err != nil {
		return err
	}
	*m = tmp
	return nil
}

// EvalStepJudge holds one LLM-as-a-Judge evaluation for a step or dimension.
type EvalStepJudge struct {
	StepID string `json:"step_id,omitempty"`
	// Dimension values: query_understanding|rag_retrieval|rag_rerank|tool_use|answer_faithfulness|answer_correctness
	Dimension  string  `json:"dimension"`
	Label      string  `json:"label,omitempty"`
	Score      float64 `json:"score"`   // 1..5
	Verdict    string  `json:"verdict"` // good|warning|poor
	Reason     string  `json:"reason"`
	Suggestion string  `json:"suggestion,omitempty"`
}

// EvalJudgeResult holds the full LLM-as-a-Judge critique for one eval result.
type EvalJudgeResult struct {
	OverallScore    float64         `json:"overall_score"` // 1..5
	Summary         string          `json:"summary"`
	Suggestions     []string        `json:"suggestions,omitempty"`
	StepEvaluations []EvalStepJudge `json:"step_evaluations,omitempty"`
	JudgeModelID    string          `json:"judge_model_id,omitempty"`
	JudgeModelName  string          `json:"judge_model_name,omitempty"`
	EvaluatedAt     *time.Time      `json:"evaluated_at,omitempty"`
}

func (r *EvalJudgeResult) Value() (driver.Value, error) {
	if r == nil {
		return "{}", nil
	}
	b, err := json.Marshal(r)
	return string(b), err
}

func (r *EvalJudgeResult) Scan(value interface{}) error {
	if value == nil {
		return nil
	}
	var tmp EvalJudgeResult
	if err := scanEvalJSON(value, &tmp, EvalJudgeResult{}); err != nil {
		return err
	}
	*r = tmp
	return nil
}

// EvalRunSummary aggregates metrics across all results in an evaluation run.
type EvalRunSummary struct {
	TotalCases         int                `json:"total_cases"`
	CompletedCases     int                `json:"completed_cases"`
	FailedCases        int                `json:"failed_cases"`
	AvgJudgeScore      *float64           `json:"avg_judge_score,omitempty"`
	AvgDurationMs      float64            `json:"avg_duration_ms"`
	AvgTTFTMs          float64            `json:"avg_ttft_ms"`
	AvgTokens          float64            `json:"avg_tokens"`
	AvgHitAtK          *float64           `json:"avg_hit_at_k,omitempty"`
	AvgSourceRecall    *float64           `json:"avg_source_recall,omitempty"`
	AvgRougeL          *float64           `json:"avg_rouge_l,omitempty"`
	DimensionAvgScores map[string]float64 `json:"dimension_avg_scores,omitempty"`
	HumanPassCount     int                `json:"human_pass_count"`
	HumanFailCount     int                `json:"human_fail_count"`
	HumanReviewCount   int                `json:"human_review_count"`
	HumanPassRate      *float64           `json:"human_pass_rate,omitempty"`
	AttributionCounts  map[string]int     `json:"attribution_counts,omitempty"`
}

func (s *EvalRunSummary) Value() (driver.Value, error) {
	if s == nil {
		return "{}", nil
	}
	b, err := json.Marshal(s)
	return string(b), err
}

func (s *EvalRunSummary) Scan(value interface{}) error {
	if value == nil {
		return nil
	}
	var tmp EvalRunSummary
	if err := scanEvalJSON(value, &tmp, EvalRunSummary{}); err != nil {
		return err
	}
	*s = tmp
	return nil
}

// AIEvalDataset stores a reusable collection of single-turn evaluation cases.
type AIEvalDataset struct {
	ID          string          `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID    uint64          `json:"tenant_id" gorm:"not null;index"`
	Name        string          `json:"name" gorm:"type:varchar(255);not null"`
	Description string          `json:"description" gorm:"type:text;not null;default:''"`
	Tags        EvalStringSlice `json:"tags" gorm:"type:jsonb;not null"`
	CreatedBy   string          `json:"created_by" gorm:"type:varchar(64);not null;default:''"`
	CaseCount   int64           `json:"case_count" gorm:"-"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
	DeletedAt   gorm.DeletedAt  `json:"-" gorm:"index"`
}

func (AIEvalDataset) TableName() string { return "ai_eval_datasets" }

// AIEvalCase represents one test case inside an evaluation dataset.
type AIEvalCase struct {
	ID              string          `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID        uint64          `json:"tenant_id" gorm:"not null;index"`
	DatasetID       string          `json:"dataset_id" gorm:"type:varchar(36);not null;index"`
	SeqNo           int             `json:"seq_no" gorm:"not null;default:0"`
	Query           string          `json:"query" gorm:"type:text;not null"`
	ExpectedAnswer  string          `json:"expected_answer" gorm:"type:text;not null;default:''"`
	ExpectedSources EvalStringSlice `json:"expected_sources" gorm:"type:jsonb;not null"`
	ExpectedTools   EvalStringSlice `json:"expected_tools" gorm:"type:jsonb;not null"`
	Tags            EvalStringSlice `json:"tags" gorm:"type:jsonb;not null"`
	SourceSessionID string          `json:"source_session_id" gorm:"type:varchar(36);not null;default:''"`
	SourceMessageID string          `json:"source_message_id" gorm:"type:varchar(36);not null;default:''"`
	Metadata        EvalJSONMap     `json:"metadata" gorm:"type:jsonb;not null"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
	DeletedAt       gorm.DeletedAt  `json:"-" gorm:"index"`
}

func (AIEvalCase) TableName() string { return "ai_eval_cases" }

// AIEvalRun stores a single playground run, history replay, or batch regression run.
type AIEvalRun struct {
	ID             string             `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID       uint64             `json:"tenant_id" gorm:"not null;index"`
	RunType        string             `json:"run_type" gorm:"type:varchar(20);not null"`
	Name            string             `json:"name" gorm:"type:varchar(255);not null;default:''"`
	DatasetID       string             `json:"dataset_id" gorm:"type:varchar(36);not null;default:''"`
	DatasetName     string             `json:"dataset_name,omitempty" gorm:"-"`
	SourceSessionID string             `json:"source_session_id,omitempty" gorm:"type:varchar(36);not null;default:''"`
	AgentID         string             `json:"agent_id" gorm:"type:varchar(36);not null;default:''"`
	AgentSnapshot  *EvalAgentSnapshot `json:"agent_snapshot" gorm:"type:jsonb;not null"`
	JudgeEnabled   bool               `json:"judge_enabled" gorm:"not null;default:false"`
	JudgeModelID   string             `json:"judge_model_id" gorm:"type:varchar(64);not null;default:''"`
	Status         string             `json:"status" gorm:"type:varchar(20);not null;default:'pending'"`
	TotalCases     int                `json:"total_cases" gorm:"not null;default:0"`
	CompletedCases int                `json:"completed_cases" gorm:"not null;default:0"`
	FailedCases    int                `json:"failed_cases" gorm:"not null;default:0"`
	SummaryMetrics *EvalRunSummary    `json:"summary_metrics" gorm:"type:jsonb;not null"`
	ErrorMessage   string             `json:"error_message" gorm:"type:text;not null;default:''"`
	CreatedBy      string             `json:"created_by" gorm:"type:varchar(64);not null;default:''"`
	StartedAt      *time.Time         `json:"started_at"`
	FinishedAt     *time.Time         `json:"finished_at"`
	CreatedAt      time.Time          `json:"created_at"`
	UpdatedAt      time.Time          `json:"updated_at"`
	DeletedAt      gorm.DeletedAt     `json:"-" gorm:"index"`
}

func (AIEvalRun) TableName() string { return "ai_eval_runs" }

// AIEvalResult stores one evaluated item along with its normalized steps, raw spans, and scores.
type AIEvalResult struct {
	ID                   string           `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID             uint64           `json:"tenant_id" gorm:"not null;index"`
	RunID                string           `json:"run_id" gorm:"type:varchar(36);not null;index"`
	CaseID               string           `json:"case_id" gorm:"type:varchar(36);not null;default:''"`
	SeqNo                int              `json:"seq_no" gorm:"not null;default:0"`
	Query                string           `json:"query" gorm:"type:text;not null"`
	ExpectedAnswer       string           `json:"expected_answer" gorm:"type:text;not null;default:''"`
	ExpectedSources      EvalStringSlice  `json:"expected_sources" gorm:"type:jsonb;not null"`
	ExpectedTools        EvalStringSlice  `json:"expected_tools" gorm:"type:jsonb;not null"`
	ActualAnswer         string           `json:"actual_answer" gorm:"type:text;not null;default:''"`
	Status               string           `json:"status" gorm:"type:varchar(20);not null;default:'pending'"`
	ErrorMessage         string           `json:"error_message" gorm:"type:text;not null;default:''"`
	TraceID              string           `json:"trace_id" gorm:"type:varchar(64);not null;default:''"`
	TraceCompleteness    string           `json:"trace_completeness" gorm:"type:varchar(24);not null;default:'full'"`
	LangfuseTraceURL     string           `json:"langfuse_trace_url,omitempty" gorm:"-"`
	SourceSessionID      string           `json:"source_session_id" gorm:"type:varchar(36);not null;default:''"`
	SourceMessageID      string           `json:"source_message_id" gorm:"type:varchar(36);not null;default:''"`
	DurationMs           int64            `json:"duration_ms" gorm:"not null;default:0"`
	TTFTMs               int64            `json:"ttft_ms" gorm:"not null;default:0"`
	TokenUsage           *TokenUsage      `json:"token_usage" gorm:"type:jsonb;not null"`
	StepsJSON            EvalStepSlice    `json:"steps" gorm:"column:steps_json;type:jsonb;not null"`
	RawSpansJSON         EvalRawJSON      `json:"raw_spans,omitempty" gorm:"column:raw_spans_json;type:jsonb;not null"`
	RuleMetrics          *EvalRuleMetrics `json:"rule_metrics" gorm:"column:rule_metrics_json;type:jsonb;not null"`
	JudgeStatus          string           `json:"judge_status" gorm:"type:varchar(20);not null;default:'none'"`
	JudgeResult          *EvalJudgeResult `json:"judge_result" gorm:"column:judge_result_json;type:jsonb;not null"`
	HumanVerdict         string           `json:"human_verdict" gorm:"type:varchar(20);not null;default:''"`
	HumanScore           *float64         `json:"human_score"`
	HumanAttributionTags EvalStringSlice  `json:"human_attribution_tags" gorm:"type:jsonb;not null"`
	HumanNote            string           `json:"human_note" gorm:"type:text;not null;default:''"`
	HumanReviewedBy      string           `json:"human_reviewed_by" gorm:"type:varchar(64);not null;default:''"`
	HumanReviewedAt      *time.Time       `json:"human_reviewed_at"`
	LangfuseSyncedAt     *time.Time       `json:"langfuse_synced_at"`
	CreatedAt            time.Time        `json:"created_at"`
	UpdatedAt            time.Time        `json:"updated_at"`
}

func (AIEvalResult) TableName() string { return "ai_eval_results" }

// EvalStreamEvent represents one SSE event emitted by single-case playground execution.
type EvalStreamEvent struct {
	Type    string      `json:"type"` // started | span | answer_chunk | metrics | judge | complete | error
	Message string      `json:"message,omitempty"`
	Data    interface{} `json:"data,omitempty"`
}

// EvalCaseCompareItem holds the diff for one aligned case across two runs.
type EvalCaseCompareItem struct {
	Key              string   `json:"key"`
	CaseID           string   `json:"case_id,omitempty"`
	Query            string   `json:"query"`
	BaseResultID     string   `json:"base_result_id,omitempty"`
	TargetResultID   string   `json:"target_result_id,omitempty"`
	BaseScore        *float64 `json:"base_score,omitempty"`
	TargetScore      *float64 `json:"target_score,omitempty"`
	ScoreDelta       *float64 `json:"score_delta,omitempty"`
	BaseDurationMs   int64    `json:"base_duration_ms"`
	TargetDurationMs int64    `json:"target_duration_ms"`
	DurationDeltaMs  int64    `json:"duration_delta_ms"`
	BaseTokens       int      `json:"base_tokens"`
	TargetTokens     int      `json:"target_tokens"`
	BaseAnswer       string   `json:"base_answer,omitempty"`
	TargetAnswer     string   `json:"target_answer,omitempty"`
	BaseVerdict      string   `json:"base_verdict,omitempty"`
	TargetVerdict    string   `json:"target_verdict,omitempty"`
}

// EvalRunCompareResult holds summary and per-case diffs between two evaluation runs.
type EvalRunCompareResult struct {
	BaseRun       *AIEvalRun            `json:"base_run"`
	TargetRun     *AIEvalRun            `json:"target_run"`
	ScoreDelta    *float64              `json:"score_delta,omitempty"`
	DurationDelta float64               `json:"duration_delta_ms"`
	TokensDelta   float64               `json:"tokens_delta"`
	Items         []EvalCaseCompareItem `json:"items"`
}
