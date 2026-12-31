package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// AIEvalCapabilities reports optional integrations and UI presets for the workbench.
type AIEvalCapabilities struct {
	LangfuseEnabled   bool     `json:"langfuse_enabled"`
	LangfuseUIBaseURL string   `json:"langfuse_ui_base_url,omitempty"`
	AttributionTags   []string `json:"attribution_tags"`
}

// AIEvalDatasetRequest creates or updates an evaluation dataset.
type AIEvalDatasetRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
}

// AIEvalCaseRequest creates or updates an evaluation case.
type AIEvalCaseRequest struct {
	Query           string                 `json:"query"`
	ExpectedAnswer  string                 `json:"expected_answer"`
	ExpectedSources []string               `json:"expected_sources"`
	ExpectedTools   []string               `json:"expected_tools"`
	Tags            []string               `json:"tags"`
	SourceSessionID string                 `json:"source_session_id"`
	SourceMessageID string                 `json:"source_message_id"`
	Metadata        map[string]interface{} `json:"metadata"`
}

// AIEvalSingleRunRequest executes one playground evaluation case.
type AIEvalSingleRunRequest struct {
	AgentID          string   `json:"agent_id"`
	ModelID          string   `json:"model_id"`
	KnowledgeBaseIDs []string `json:"knowledge_base_ids"`
	Query            string   `json:"query"`
	ExpectedAnswer   string   `json:"expected_answer"`
	ExpectedSources  []string `json:"expected_sources"`
	ExpectedTools    []string `json:"expected_tools"`
	JudgeEnabled     bool     `json:"judge_enabled"`
	JudgeModelID     string   `json:"judge_model_id"`
	WebSearchEnabled *bool    `json:"web_search_enabled"`
	SourceSessionID  string   `json:"source_session_id"`
	SourceMessageID  string   `json:"source_message_id"`
}

// AIEvalReplayRequest inspects an existing assistant message or reruns it under full tracing.
type AIEvalReplayRequest struct {
	SessionID        string   `json:"session_id"`
	MessageID        string   `json:"message_id"`
	Rerun            bool     `json:"rerun"`
	AgentID          string   `json:"agent_id"`
	ModelID          string   `json:"model_id"`
	KnowledgeBaseIDs []string `json:"knowledge_base_ids"`
	JudgeEnabled     bool     `json:"judge_enabled"`
	JudgeModelID     string   `json:"judge_model_id"`
}

// AIEvalBatchRunRequest starts a batch regression run over a dataset.
type AIEvalBatchRunRequest struct {
	Name             string   `json:"name"`
	DatasetID        string   `json:"dataset_id"`
	AgentID          string   `json:"agent_id"`
	ModelID          string   `json:"model_id"`
	KnowledgeBaseIDs []string `json:"knowledge_base_ids"`
	Concurrency      int      `json:"concurrency"`
	JudgeEnabled     bool     `json:"judge_enabled"`
	JudgeModelID     string   `json:"judge_model_id"`
	WebSearchEnabled *bool    `json:"web_search_enabled"`
}

// AIEvalAnnotationRequest saves a human review verdict and attribution labels.
type AIEvalAnnotationRequest struct {
	Verdict         string   `json:"verdict"`
	Score           *float64 `json:"score"`
	AttributionTags []string `json:"attribution_tags"`
	Note            string   `json:"note"`
}

// AIEvalRunListQuery filters evaluation runs.
type AIEvalRunListQuery struct {
	RunType               string
	DatasetID             string
	Status                string
	Keyword               string
	Limit                 int
	Offset                int
	ViewerUserID          string
	IncludeAllAutoCapture bool
}

// AIEvalCaptureRequest carries one completed Web chat turn or MCP tool call
// to be normalized and persisted asynchronously into ai_eval_runs/ai_eval_results.
type AIEvalCaptureRequest struct {
	TenantID        uint64
	RunType         string
	RunName         string
	SourceSessionID string
	SourceMessageID string
	CreatedBy       string
	AgentID         string
	AgentSnapshot   *types.EvalAgentSnapshot
	Query           string
	ActualAnswer    string
	Status          string
	ErrorMessage    string
	TraceID         string
	DurationMs      int64
	TTFTMs          int64
	TokenUsage      *types.TokenUsage
	RawSpansJSON    []byte
	StartedAt       time.Time
	FinishedAt      time.Time
	Metadata        map[string]interface{}
}

// AIEvalAutoCaptureRecorder is the minimal non-blocking hook injected into
// live Web chat and MCP handlers so they do not depend on the full eval service.
type AIEvalAutoCaptureRecorder interface {
	AutoCaptureEnabled() bool
	EnqueueAutoCapture(req AIEvalCaptureRequest)
}

// AIEvalResultListQuery filters results within a run.
type AIEvalResultListQuery struct {
	Status       string
	HumanVerdict string
	Tag          string
	Keyword      string
	Limit        int
	Offset       int
}

// AIEvalReplaySessionQuery filters historical sessions available for replay.
type AIEvalReplaySessionQuery struct {
	Source     string
	EndpointID string
	Keyword    string
	Limit      int
}

// AIEvalReplaySessionItem summarizes a historical session selectable in the replay workbench.
type AIEvalReplaySessionItem struct {
	ID              string    `json:"id"`
	Title           string    `json:"title"`
	Source          string    `json:"source"`
	MCPEndpointID   string    `json:"mcp_endpoint_id,omitempty"`
	MCPEndpointName string    `json:"mcp_endpoint_name,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
	CreatedAt       time.Time `json:"created_at"`
}

// AIEvalReplayMessageItem summarizes an assistant reply selectable for replay evaluation.
type AIEvalReplayMessageItem struct {
	ID              string    `json:"id"`
	SessionID       string    `json:"session_id"`
	Query           string    `json:"query,omitempty"`
	Content         string    `json:"content"`
	Channel         string    `json:"channel,omitempty"`
	AgentID         string    `json:"agent_id,omitempty"`
	ModelID         string    `json:"model_id,omitempty"`
	AgentDurationMs int64     `json:"agent_duration_ms,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

// AIEvalMCPEndpointSummary holds the minimal MCP endpoint metadata needed for replay display and fallback.
type AIEvalMCPEndpointSummary struct {
	ID             string
	Name           string
	DefaultAgentID string
}

// AIEvaluationRepository defines persistence operations for the AI evaluation workbench.
type AIEvaluationRepository interface {
	CreateDataset(ctx context.Context, ds *types.AIEvalDataset) error
	GetDataset(ctx context.Context, tenantID uint64, id string) (*types.AIEvalDataset, error)
	ListDatasets(ctx context.Context, tenantID uint64) ([]*types.AIEvalDataset, error)
	UpdateDataset(ctx context.Context, ds *types.AIEvalDataset) error
	DeleteDataset(ctx context.Context, tenantID uint64, id string) error

	CreateCase(ctx context.Context, c *types.AIEvalCase) error
	BatchCreateCases(ctx context.Context, cases []*types.AIEvalCase) error
	GetCase(ctx context.Context, tenantID uint64, datasetID, caseID string) (*types.AIEvalCase, error)
	ListCases(ctx context.Context, tenantID uint64, datasetID string) ([]*types.AIEvalCase, error)
	NextCaseSeqNo(ctx context.Context, tenantID uint64, datasetID string) (int, error)
	UpdateCase(ctx context.Context, c *types.AIEvalCase) error
	DeleteCase(ctx context.Context, tenantID uint64, datasetID, caseID string) error

	CreateRun(ctx context.Context, run *types.AIEvalRun) error
	GetRun(ctx context.Context, tenantID uint64, id string) (*types.AIEvalRun, error)
	FindAutoCaptureRunBySession(
		ctx context.Context, tenantID uint64, runType, sourceSessionID string,
	) (*types.AIEvalRun, error)
	ListRuns(ctx context.Context, tenantID uint64, q AIEvalRunListQuery) ([]*types.AIEvalRun, int64, error)
	UpdateRun(ctx context.Context, run *types.AIEvalRun) error
	UpdateRunProgressIfActive(ctx context.Context, run *types.AIEvalRun) (bool, error)
	CancelRunIfActive(ctx context.Context, tenantID uint64, id string, finishedAt time.Time) (bool, error)
	UpdateRunSummary(
		ctx context.Context, tenantID uint64, id string, summary *types.EvalRunSummary, updatedAt time.Time,
	) error
	DeleteRun(ctx context.Context, tenantID uint64, id string) error
	BatchDeleteRuns(ctx context.Context, tenantID uint64, ids []string) (int64, error)
	PurgeExpiredAutoCaptureRuns(ctx context.Context, cutoff time.Time, batchSize int) (int64, error)

	CreateResult(ctx context.Context, res *types.AIEvalResult) error
	GetResult(ctx context.Context, tenantID uint64, id string) (*types.AIEvalResult, error)
	NextResultSeqNo(ctx context.Context, tenantID uint64, runID string) (int, error)
	ExistsResultBySourceMessage(ctx context.Context, tenantID uint64, runID, sourceMessageID string) (bool, error)
	ListResultsByRun(
		ctx context.Context, tenantID uint64, runID string, q AIEvalResultListQuery,
	) ([]*types.AIEvalResult, error)
	UpdateResult(ctx context.Context, res *types.AIEvalResult) error
	UpdateResultExecution(ctx context.Context, res *types.AIEvalResult) error
	UpdateResultJudge(
		ctx context.Context, tenantID uint64, id string, status string,
		judgeResult *types.EvalJudgeResult, updatedAt time.Time,
	) error
	UpdateResultHumanAnnotation(ctx context.Context, res *types.AIEvalResult) error
	UpdateResultLangfuseSyncedAt(ctx context.Context, tenantID uint64, id string, syncedAt time.Time) error

	ListReplayMCPSessions(
		ctx context.Context, tenantID uint64, endpointID, keyword string, limit int,
	) ([]*AIEvalReplaySessionItem, error)
	ListReplaySessionMessages(ctx context.Context, sessionID string, limit int) ([]*types.Message, error)
	GetReplaySessionMessage(ctx context.Context, sessionID, messageID string) (*types.Message, error)
	GetMCPEndpointSummary(
		ctx context.Context, tenantID uint64, endpointID string,
	) (*AIEvalMCPEndpointSummary, error)
}

// AIEvaluationService orchestrates AI evaluation datasets, playground runs, replays, batch runs, and scoring.
type AIEvaluationService interface {
	AIEvalAutoCaptureRecorder

	GetCapabilities(ctx context.Context) *AIEvalCapabilities
	StopAutoCapture(timeout time.Duration)
	PurgeExpiredAutoCaptures(ctx context.Context, cutoff time.Time) (int64, error)

	CreateDataset(ctx context.Context, req AIEvalDatasetRequest) (*types.AIEvalDataset, error)
	GetDataset(ctx context.Context, id string) (*types.AIEvalDataset, error)
	ListDatasets(ctx context.Context) ([]*types.AIEvalDataset, error)
	UpdateDataset(ctx context.Context, id string, req AIEvalDatasetRequest) (*types.AIEvalDataset, error)
	DeleteDataset(ctx context.Context, id string) error

	CreateCase(ctx context.Context, datasetID string, req AIEvalCaseRequest) (*types.AIEvalCase, error)
	ListCases(ctx context.Context, datasetID string) ([]*types.AIEvalCase, error)
	UpdateCase(ctx context.Context, datasetID, caseID string, req AIEvalCaseRequest) (*types.AIEvalCase, error)
	DeleteCase(ctx context.Context, datasetID, caseID string) error
	ImportCases(ctx context.Context, datasetID string, cases []AIEvalCaseRequest) (int, error)
	CreateCaseFromMessage(ctx context.Context, datasetID, sessionID, messageID string) (*types.AIEvalCase, error)

	RunSingleEvaluation(
		ctx context.Context, req AIEvalSingleRunRequest, onEvent func(types.EvalStreamEvent),
	) (*types.AIEvalResult, *types.AIEvalRun, error)
	ListReplaySessions(ctx context.Context, q AIEvalReplaySessionQuery) ([]*AIEvalReplaySessionItem, error)
	ListReplaySessionMessages(ctx context.Context, sessionID string, limit int) ([]*AIEvalReplayMessageItem, error)
	ReplayMessageEvaluation(ctx context.Context, req AIEvalReplayRequest) (*types.AIEvalResult, *types.AIEvalRun, error)

	CreateBatchRun(ctx context.Context, req AIEvalBatchRunRequest) (*types.AIEvalRun, error)
	ListRuns(ctx context.Context, q AIEvalRunListQuery) ([]*types.AIEvalRun, int64, error)
	GetRunDetail(
		ctx context.Context, runID string, q AIEvalResultListQuery,
	) (*types.AIEvalRun, []*types.AIEvalResult, int64, error)
	DeleteRun(ctx context.Context, runID string) error
	BatchDeleteRuns(ctx context.Context, runIDs []string) (int64, error)
	CancelRun(ctx context.Context, runID string) (*types.AIEvalRun, error)
	CompareRuns(ctx context.Context, baseRunID, targetRunID string) (*types.EvalRunCompareResult, error)

	GetResult(ctx context.Context, resultID string) (*types.AIEvalResult, error)
	TriggerJudgeEvaluation(ctx context.Context, resultID, judgeModelID string) (*types.AIEvalResult, error)
	SubmitHumanAnnotation(
		ctx context.Context, resultID string, req AIEvalAnnotationRequest,
	) (*types.AIEvalResult, error)
}
