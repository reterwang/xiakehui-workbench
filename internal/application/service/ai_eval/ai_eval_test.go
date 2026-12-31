package ai_eval

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/rerank"
	"github.com/Tencent/WeKnora/internal/reranking"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestNormalizeTraceSpansNestsRagInsideTool(t *testing.T) {
	t0 := time.Now()
	spans := []langfuse.RecordedSpan{
		{
			SpanID:    "root",
			TraceID:   "t1",
			Name:      "ai-eval.run",
			ObsType:   "trace",
			StartTime: t0,
			EndTime:   t0.Add(2 * time.Second),
		},
		{
			SpanID:       "round1",
			ParentSpanID: "root",
			TraceID:      "t1",
			Name:         "agent.round.1",
			ObsType:      "span",
			StartTime:    t0.Add(10 * time.Millisecond),
			DurationMs:   500,
		},
		{
			SpanID:       "gen1",
			ParentSpanID: "round1",
			TraceID:      "t1",
			Name:         "chat.completion.stream",
			ObsType:      "generation",
			Model:        "deepseek-v4-flash",
			StartTime:    t0.Add(20 * time.Millisecond),
			DurationMs:   450,
			Usage:        &langfuse.TokenUsage{Input: 100, Output: 50, Total: 150, CacheRead: 40},
		},
		{
			SpanID:       "tool1",
			ParentSpanID: "root",
			TraceID:      "t1",
			Name:         "agent.tool.search_knowledge",
			ObsType:      "span",
			StartTime:    t0.Add(550 * time.Millisecond),
			DurationMs:   300,
			Input:        map[string]interface{}{"query": "报销制度"},
			Output:       "found 2 docs",
		},
		{
			SpanID:       "ret1",
			ParentSpanID: "tool1",
			TraceID:      "t1",
			Name:         "retrieve",
			ObsType:      "span",
			StartTime:    t0.Add(560 * time.Millisecond),
			DurationMs:   120,
			Output: map[string]interface{}{
				"total_hits":   5,
				"vector_hits":  3,
				"keyword_hits": 2,
				"top_hits": []interface{}{
					map[string]interface{}{
						"rank":            1,
						"chunk_id":        "c1",
						"knowledge_id":    "k1",
						"knowledge_title": "财务报销手册",
						"score":           "0.88",
						"preview":         "差旅费需在 30 天内提交报销。",
					},
				},
			},
		},
		{
			SpanID:       "diag1",
			ParentSpanID: "tool1",
			TraceID:      "t1",
			Name:         "diagnostics.retrieval.vector.filter_decision",
			ObsType:      "span",
			StartTime:    t0.Add(600 * time.Millisecond),
			Output: map[string]interface{}{
				"returned_count": 5,
				"filter_decision_counts": map[string]interface{}{
					"kept":                3,
					"below_img_threshold": 2,
				},
				"image_samples": []interface{}{
					map[string]interface{}{
						"pool_rank":       4,
						"chunk_id":        "img1",
						"raw_score":       "0.21",
						"filter_decision": "below_img_threshold",
					},
				},
			},
		},
		{
			SpanID:       "rer1",
			ParentSpanID: "tool1",
			TraceID:      "t1",
			Name:         "rerank",
			ObsType:      "span",
			StartTime:    t0.Add(700 * time.Millisecond),
			DurationMs:   100,
			Input: map[string]interface{}{
				"query":           "报销制度",
				"candidate_count": 2,
			},
			Output: roundTripJSONMap(t, reranking.BuildRerankSpanOutput(&reranking.Result{
				Candidates: []*types.SearchResult{
					{ID: "c2", KnowledgeID: "k2", KnowledgeTitle: "杂项", Score: 0.70},
					{ID: "c1", KnowledgeID: "k1", KnowledgeTitle: "财务报销手册", Score: 0.65},
				},
				Passages: []string{"无关内容", "差旅费报销"},
				ModelScores: []rerank.RankResult{
					{Index: 1, RelevanceScore: 0.93},
					{Index: 0, RelevanceScore: 0.12},
				},
				Scored: []*types.SearchResult{
					{ID: "c1", KnowledgeID: "k1", KnowledgeTitle: "财务报销手册", Score: 0.93, Content: "差旅费报销"},
				},
				Results: []*types.SearchResult{
					{ID: "c1", KnowledgeID: "k1", KnowledgeTitle: "财务报销手册", Score: 0.93, Content: "差旅费报销"},
				},
				Diagnostics: types.RerankDiagnostics{
					Outcome:            types.RerankOutcomeOK,
					EffectiveThreshold: 0.3,
				},
			}, 0.3, 5)),
		},
		{
			SpanID:       "rer-gen-1",
			ParentSpanID: "rer1",
			TraceID:      "t1",
			Name:         "rerank",
			ObsType:      "generation",
			Model:        "bge-reranker-base",
			StartTime:    t0.Add(705 * time.Millisecond),
			DurationMs:   90,
		},
	}

	steps := NormalizeTraceSpans(
		spans, "如何报销", "差旅费需在30天内提交。",
		&types.EvalAgentSnapshot{AgentID: "a1", AgentMode: "smart-reasoning"},
	)
	require.GreaterOrEqual(t, len(steps), 4)
	require.Equal(t, "input", steps[0].StepType)
	require.Equal(t, "final_answer", steps[len(steps)-1].StepType)

	var toolStep *types.EvalStep
	var thinkStep *types.EvalStep
	for i := range steps {
		if steps[i].StepType == "tool_call" {
			toolStep = &steps[i]
		}
		if steps[i].StepType == "agent_think" {
			thinkStep = &steps[i]
		}
	}
	require.NotNil(t, thinkStep)
	require.Equal(t, "Agent 第 1 轮推理", thinkStep.Title)
	require.Equal(t, "deepseek-v4-flash", thinkStep.Model)
	require.NotNil(t, thinkStep.TokenUsage)
	require.Equal(t, 150, thinkStep.TokenUsage.TotalTokens)

	require.NotNil(t, toolStep)
	require.Equal(t, "search_knowledge", toolStep.ToolDetail.ToolName)
	require.Len(t, toolStep.Children, 2)
	require.Equal(t, "rag_retrieve", toolStep.Children[0].StepType)
	require.Equal(t, 5, toolStep.Children[0].RagDetail.TotalInitialHits)
	require.Equal(t, 2, toolStep.Children[0].RagDetail.FilteredOutCount)
	require.Equal(t, "rag_rerank", toolStep.Children[1].StepType)
	require.Equal(t, "bge-reranker-base", toolStep.Children[1].Model)
	require.Len(t, toolStep.Children[1].RagDetail.RerankComparisons, 2)
	require.Equal(t, "kept", toolStep.Children[1].RagDetail.RerankComparisons[0].Decision)
	require.Equal(t, 1, toolStep.Children[1].RagDetail.RerankComparisons[0].RankDelta)
	require.InDelta(t, 0.93, toolStep.Children[1].RagDetail.RerankComparisons[0].RerankScore, 1e-6)
	require.Equal(t, "dropped", toolStep.Children[1].RagDetail.RerankComparisons[1].Decision)
	require.InDelta(t, 0.12, toolStep.Children[1].RagDetail.RerankComparisons[1].RerankScore, 1e-6)

	metrics := ComputeRuleMetrics(
		steps, spans, 2000, []string{"财务报销手册"}, []string{"search_knowledge"},
		"差旅费需在30天内提交报销", "差旅费需在30天内提交。",
	)
	require.NotNil(t, metrics.HitAtK)
	require.Equal(t, 1.0, *metrics.HitAtK)
	require.NotNil(t, metrics.SourceRecall)
	require.Equal(t, 1.0, *metrics.SourceRecall)
	require.NotNil(t, metrics.SourcePrecision)
	require.Equal(t, 1.0, *metrics.SourcePrecision)
	require.NotNil(t, metrics.SourceMRR)
	require.Equal(t, 1.0, *metrics.SourceMRR)
	require.NotNil(t, metrics.ToolHitRate)
	require.Equal(t, 1.0, *metrics.ToolHitRate)
	require.NotNil(t, metrics.RougeL)
	require.Greater(t, *metrics.RougeL, 0.5)
	require.Equal(t, 150, metrics.TotalTokens)
}

func roundTripJSONMap(t *testing.T, m map[string]interface{}) map[string]interface{} {
	t.Helper()
	b, err := json.Marshal(m)
	require.NoError(t, err)
	var out map[string]interface{}
	require.NoError(t, json.Unmarshal(b, &out))
	return out
}

func TestNormalizeMessageStepsSummary(t *testing.T) {
	user := &types.Message{Role: "user", Content: "请总结年假规则"}
	assistant := &types.Message{
		Role:            "assistant",
		Content:         "入职满一年享 5 天年假。",
		AgentDurationMs: 1200,
		Usage:           &types.TokenUsage{PromptTokens: 200, CompletionTokens: 30, TotalTokens: 230},
		AgentSteps: types.AgentSteps{
			{
				Iteration: 0,
				Thought:   "先检索员工手册",
				ToolCalls: []types.ToolCall{
					{
						Name: "search_knowledge", Args: map[string]interface{}{"query": "年假"}, Duration: 180,
						Result: &types.ToolResult{Success: true, Output: "5天"},
					},
				},
			},
		},
		KnowledgeReferences: types.References{
			{ID: "c1", KnowledgeID: "k1", KnowledgeTitle: "员工手册", Score: 0.91, Content: "年假规则"},
		},
	}

	steps := NormalizeMessageSteps(user, assistant)
	require.GreaterOrEqual(t, len(steps), 5)
	require.Equal(t, "input", steps[0].StepType)
	require.Equal(t, "final_answer", steps[len(steps)-1].StepType)
}

type fakeJudgeChat struct {
	content string
	err     error
}

func (f *fakeJudgeChat) Chat(_ context.Context, _ []chat.Message, _ *chat.ChatOptions) (*types.ChatResponse, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &types.ChatResponse{Content: f.content}, nil
}

func (f *fakeJudgeChat) ChatStream(
	_ context.Context,
	_ []chat.Message,
	_ *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	return nil, nil
}

func (f *fakeJudgeChat) GetModelName() string { return "fake-judge" }
func (f *fakeJudgeChat) GetModelID() string   { return "judge-1" }

func TestEvaluateWithLLMJudgeParsesFencedJSON(t *testing.T) {
	model := &fakeJudgeChat{
		content: "```json\n" + `{
			"overall_score": 4.2,
			"summary": "检索命中准确，回答忠实。",
			"suggestions": ["可提高重排 TopK 保留更多背景信息"],
			"step_evaluations": [
				{"step_id": "step-retrieve-1", "dimension": "rag_retrieval", "score": 4.5,
					"reason": "核心手册命中第1位", "suggestion": ""},
				{"step_id": "step-final-answer", "dimension": "answer_faithfulness", "score": 4.0,
					"reason": "未发现幻觉", "suggestion": ""}
			]
		}` + "\n```",
	}

	res, err := EvaluateWithLLMJudge(context.Background(), model, JudgeInput{
		Query:          "如何报销",
		ActualAnswer:   "提交报销单即可",
		JudgeModelID:   "judge-1",
		JudgeModelName: "fake-judge",
	})
	require.NoError(t, err)
	require.Equal(t, 4.2, res.OverallScore)
	require.Len(t, res.StepEvaluations, 2)
	require.Equal(t, "good", res.StepEvaluations[0].Verdict)
	require.Equal(t, "RAG 检索召回质量", res.StepEvaluations[0].Label)
	require.NotNil(t, res.EvaluatedAt)
}

func TestCompareRunResults(t *testing.T) {
	s1 := 3.0
	s2 := 4.5
	baseRun := &types.AIEvalRun{
		ID:             "r1",
		SummaryMetrics: &types.EvalRunSummary{AvgJudgeScore: &s1, AvgDurationMs: 2000, AvgTokens: 500},
	}
	targetRun := &types.AIEvalRun{
		ID:             "r2",
		SummaryMetrics: &types.EvalRunSummary{AvgJudgeScore: &s2, AvgDurationMs: 1500, AvgTokens: 450},
	}
	diff := CompareRunResults(
		baseRun,
		[]*types.AIEvalResult{{
			ID: "res1", CaseID: "c1", Query: "Q1", DurationMs: 2000,
			JudgeResult: &types.EvalJudgeResult{OverallScore: 3.0},
		}},
		targetRun,
		[]*types.AIEvalResult{{
			ID: "res2", CaseID: "c1", Query: "Q1", DurationMs: 1500,
			JudgeResult: &types.EvalJudgeResult{OverallScore: 4.5},
		}},
	)
	require.NotNil(t, diff.ScoreDelta)
	require.Equal(t, 1.5, *diff.ScoreDelta)
	require.Equal(t, -500.0, diff.DurationDelta)
	require.Len(t, diff.Items, 1)
	require.Equal(t, 1.5, *diff.Items[0].ScoreDelta)
}

type fakeModelService struct {
	interfaces.ModelService
	models []*types.Model
}

func (f *fakeModelService) ListModels(_ context.Context) ([]*types.Model, error) {
	return f.models, nil
}

func TestResolveDefaultChatModelIDPrefersDefaultChatModel(t *testing.T) {
	svc := &aiEvaluationService{
		modelService: &fakeModelService{
			models: []*types.Model{
				{
					ID: "embed-1", Name: "bge-m3", Type: types.ModelTypeEmbedding,
					Status: types.ModelStatusActive, IsDefault: true,
				},
				{
					ID: "chat-other", Name: "other-chat", Type: types.ModelTypeKnowledgeQA,
					Status: types.ModelStatusActive, IsDefault: false,
				},
				{
					ID: "chat-deepseek", Name: "deepseek-v4-flash", Type: types.ModelTypeKnowledgeQA,
					Status: types.ModelStatusActive, IsDefault: true,
				},
			},
		},
	}
	require.Equal(t, "chat-deepseek", svc.resolveDefaultChatModelID(context.Background()))
}

type fakeBatchDeleteRepo struct {
	interfaces.AIEvaluationRepository
	deletedTenant uint64
	deletedIDs    []string
}

func (f *fakeBatchDeleteRepo) GetRun(_ context.Context, tenantID uint64, id string) (*types.AIEvalRun, error) {
	if tenantID == 100 && id == "run-own-tenant" {
		return &types.AIEvalRun{ID: id, TenantID: tenantID, RunType: types.EvalRunTypeBatch}, nil
	}
	return nil, gorm.ErrRecordNotFound
}

func (f *fakeBatchDeleteRepo) BatchDeleteRuns(_ context.Context, tenantID uint64, ids []string) (int64, error) {
	f.deletedTenant = tenantID
	f.deletedIDs = append([]string(nil), ids...)
	return int64(len(ids)), nil
}

func TestBatchDeleteRunsDoesNotCancelOtherTenantHandle(t *testing.T) {
	otherCancelled := false
	ownCancelled := false
	otherDone := make(chan struct{})
	close(otherDone)
	ownDone := make(chan struct{})
	close(ownDone)

	repo := &fakeBatchDeleteRepo{}
	svc := &aiEvaluationService{
		repo: repo,
		cancels: map[string]*activeRunHandle{
			"run-other-tenant": {tenantID: 200, cancel: func() { otherCancelled = true }, done: otherDone},
			"run-own-tenant":   {tenantID: 100, cancel: func() { ownCancelled = true }, done: ownDone},
		},
	}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(100))
	n, err := svc.BatchDeleteRuns(ctx, []string{"run-other-tenant", "run-own-tenant"})
	require.NoError(t, err)
	require.Equal(t, int64(2), n)
	require.False(t, otherCancelled, "must never cancel another tenant's active run")
	require.True(t, ownCancelled, "must cancel own tenant's active run")
	require.Equal(t, uint64(100), repo.deletedTenant)
}

func TestComputeRuleMetricsDeduplicatesRetrieveAndRerankHits(t *testing.T) {
	steps := []types.EvalStep{
		{
			StepType: "rag_retrieve",
			RagDetail: &types.EvalRagDetail{
				FinalHits: []types.EvalRagHit{
					{ChunkID: "c2", KnowledgeTitle: "无关", Score: 0.8},
					{ChunkID: "c1", KnowledgeTitle: "报销手册", Score: 0.7},
				},
			},
		},
		{
			StepType: "rag_rerank",
			RagDetail: &types.EvalRagDetail{
				FinalHits: []types.EvalRagHit{
					{ChunkID: "c1", KnowledgeTitle: "报销手册", Score: 0.95},
					{ChunkID: "c1", KnowledgeTitle: "报销手册", Score: 0.95}, // duplicate
				},
			},
		},
	}
	m := ComputeRuleMetrics(steps, nil, 1000, []string{"报销手册"}, nil, "", "")
	require.NotNil(t, m.SourcePrecision)
	require.Equal(t, 1.0, *m.SourcePrecision)
	require.NotNil(t, m.SourceMRR)
	require.Equal(t, 1.0, *m.SourceMRR)
}

func TestEvaluateWithLLMJudgeMultipleFencesAndInlineBackticks(t *testing.T) {
	raw := "以下是参考说明：\n```text\nnot json\n```\n最终评审结果：\n```json\n" + `{
		"overall_score": 4.5,
		"summary": "包含内联围栏 ` + "```code```" + ` 也能解析",
		"suggestions": ["保持现状"],
		"step_evaluations": [
			{"step_id": "step-final-answer", "dimension": "answer_correctness", "score": 4.5, "reason": "准确"}
		]
	}` + "\n```"
	res, err := EvaluateWithLLMJudge(context.Background(), &fakeJudgeChat{content: raw}, JudgeInput{
		Query: "q", ActualAnswer: "a", JudgeModelID: "j1", JudgeModelName: "m1",
	})
	require.NoError(t, err)
	require.Equal(t, 4.5, res.OverallScore)
	require.Contains(t, res.Summary, "```code```")
}

type memEvalRepo struct {
	interfaces.AIEvaluationRepository
	mu                sync.Mutex
	datasets          map[string]*types.AIEvalDataset
	cases             map[string][]*types.AIEvalCase
	runs              map[string]*types.AIEvalRun
	results           map[string]*types.AIEvalResult
	failUpdateExec    bool
	judgeStatusWrites []string
	mcpSessions       []*interfaces.AIEvalReplaySessionItem
	mcpMessages []*types.Message
	mcpEndpoint *interfaces.AIEvalMCPEndpointSummary
	createdCase *types.AIEvalCase
}

func newMemEvalRepo() *memEvalRepo {
	return &memEvalRepo{
		datasets: make(map[string]*types.AIEvalDataset),
		cases:    make(map[string][]*types.AIEvalCase),
		runs:     make(map[string]*types.AIEvalRun),
		results:  make(map[string]*types.AIEvalResult),
	}
}

func cloneRun(r *types.AIEvalRun) *types.AIEvalRun {
	cp := *r
	if r.SummaryMetrics != nil {
		sm := *r.SummaryMetrics
		cp.SummaryMetrics = &sm
	}
	return &cp
}

func cloneResult(r *types.AIEvalResult) *types.AIEvalResult {
	cp := *r
	return &cp
}

func (m *memEvalRepo) GetDataset(_ context.Context, _ uint64, id string) (*types.AIEvalDataset, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ds, ok := m.datasets[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return ds, nil
}

func (m *memEvalRepo) ListCases(_ context.Context, _ uint64, datasetID string) ([]*types.AIEvalCase, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]*types.AIEvalCase(nil), m.cases[datasetID]...), nil
}

func (m *memEvalRepo) CreateRun(_ context.Context, run *types.AIEvalRun) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs[run.ID] = cloneRun(run)
	return nil
}

func (m *memEvalRepo) GetRun(_ context.Context, _ uint64, id string) (*types.AIEvalRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok {
		return nil, errors.New("run not found")
	}
	return cloneRun(r), nil
}

func (m *memEvalRepo) UpdateRunProgressIfActive(_ context.Context, run *types.AIEvalRun) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.runs[run.ID]
	if !ok {
		return false, nil
	}
	if cur.Status != types.EvalRunStatusPending && cur.Status != types.EvalRunStatusRunning {
		return false, nil
	}
	cur.Status = run.Status
	cur.CompletedCases = run.CompletedCases
	cur.FailedCases = run.FailedCases
	cur.SummaryMetrics = run.SummaryMetrics
	cur.ErrorMessage = run.ErrorMessage
	cur.StartedAt = run.StartedAt
	cur.FinishedAt = run.FinishedAt
	cur.UpdatedAt = run.UpdatedAt
	return true, nil
}

func (m *memEvalRepo) CancelRunIfActive(_ context.Context, _ uint64, id string, finishedAt time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.runs[id]
	if !ok {
		return false, nil
	}
	if cur.Status != types.EvalRunStatusPending && cur.Status != types.EvalRunStatusRunning {
		return false, nil
	}
	cur.Status = types.EvalRunStatusCancelled
	cur.FinishedAt = &finishedAt
	cur.UpdatedAt = finishedAt
	return true, nil
}

func (m *memEvalRepo) UpdateRunSummary(
	_ context.Context, _ uint64, id string, summary *types.EvalRunSummary, updatedAt time.Time,
) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.runs[id]; ok {
		cur.SummaryMetrics = summary
		cur.UpdatedAt = updatedAt
	}
	return nil
}

func (m *memEvalRepo) CreateResult(_ context.Context, res *types.AIEvalResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.results[res.ID] = cloneResult(res)
	return nil
}

func (m *memEvalRepo) GetResult(_ context.Context, _ uint64, id string) (*types.AIEvalResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.results[id]
	if !ok {
		return nil, errors.New("result not found")
	}
	return cloneResult(r), nil
}

func (m *memEvalRepo) ListResultsByRun(
	_ context.Context, _ uint64, runID string, _ interfaces.AIEvalResultListQuery,
) ([]*types.AIEvalResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*types.AIEvalResult
	for _, r := range m.results {
		if r.RunID == runID {
			out = append(out, cloneResult(r))
		}
	}
	return out, nil
}

func (m *memEvalRepo) UpdateResultExecution(_ context.Context, res *types.AIEvalResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failUpdateExec {
		return errors.New("db write error")
	}
	if cur, ok := m.results[res.ID]; ok {
		cur.ActualAnswer = res.ActualAnswer
		cur.Status = res.Status
		cur.ErrorMessage = res.ErrorMessage
		cur.DurationMs = res.DurationMs
		cur.UpdatedAt = res.UpdatedAt
	}
	return nil
}

func (m *memEvalRepo) UpdateResultJudge(
	ctx context.Context, _ uint64, id string, status string, judgeResult *types.EvalJudgeResult, updatedAt time.Time,
) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.judgeStatusWrites = append(m.judgeStatusWrites, status)
	if cur, ok := m.results[id]; ok {
		cur.JudgeStatus = status
		cur.JudgeResult = judgeResult
		cur.UpdatedAt = updatedAt
	}
	return nil
}

type fakeSessionSvc struct {
	interfaces.SessionService
	qaFunc func(ctx context.Context, req *types.QARequest, bus *event.EventBus) error
}

func (f *fakeSessionSvc) GetSessionByID(_ context.Context, tenantID uint64, id string) (*types.Session, error) {
	return &types.Session{ID: id, TenantID: tenantID}, nil
}

func (f *fakeSessionSvc) CreateSession(_ context.Context, s *types.Session) (*types.Session, error) {
	return s, nil
}

func (f *fakeSessionSvc) KnowledgeQA(ctx context.Context, req *types.QARequest, bus *event.EventBus) error {
	if f.qaFunc != nil {
		return f.qaFunc(ctx, req, bus)
	}
	_ = bus.Emit(ctx, event.Event{
		Type: event.EventAgentFinalAnswer,
		Data: event.AgentFinalAnswerData{Content: "answer", Done: true},
	})
	return nil
}

func (f *fakeSessionSvc) AgentQA(ctx context.Context, req *types.QARequest, bus *event.EventBus) error {
	return f.KnowledgeQA(ctx, req, bus)
}

type fakeMessageSvc struct {
	interfaces.MessageService
	ordered []*types.Message
	byID    map[string]*types.Message
}

func (f *fakeMessageSvc) CreateMessage(_ context.Context, m *types.Message) (*types.Message, error) {
	return m, nil
}

func (f *fakeMessageSvc) GetMessage(_ context.Context, _ string, id string) (*types.Message, error) {
	if f.byID != nil {
		if m, ok := f.byID[id]; ok {
			return m, nil
		}
	}
	return nil, errors.New("not found")
}

func (f *fakeMessageSvc) GetMessagesBySession(_ context.Context, _ string, _ int, _ int) ([]*types.Message, error) {
	return f.ordered, nil
}

func (f *fakeMessageSvc) GetMessagesBySessionBeforeTime(
	_ context.Context, _ string, before time.Time, _ int,
) ([]*types.Message, error) {
	var out []*types.Message
	for _, m := range f.ordered {
		if m.CreatedAt.Before(before) {
			out = append(out, m)
		}
	}
	return out, nil
}

type fakeAgentSvc struct {
	interfaces.CustomAgentService
	agent *types.CustomAgent
}

func (f *fakeAgentSvc) GetAgentByID(_ context.Context, _ string) (*types.CustomAgent, error) {
	return f.agent, nil
}

type fakeJudgeModelSvc struct {
	interfaces.ModelService
	chatModel chat.Chat
	chatErr   error
}

func (f *fakeJudgeModelSvc) GetChatModel(_ context.Context, _ string) (chat.Chat, error) {
	if f.chatErr != nil {
		return nil, f.chatErr
	}
	return f.chatModel, nil
}

func (f *fakeJudgeModelSvc) GetModelByID(_ context.Context, id string) (*types.Model, error) {
	return &types.Model{ID: id, Name: "judge-model"}, nil
}

func (f *fakeJudgeModelSvc) ListModels(_ context.Context) ([]*types.Model, error) {
	return []*types.Model{{
		ID: "j1", Name: "judge-model", Type: types.ModelTypeKnowledgeQA,
		Status: types.ModelStatusActive, IsDefault: true,
	}}, nil
}

func TestCancelRunConcurrentDoesNotOverwriteCompleted(t *testing.T) {
	repo := newMemEvalRepo()
	repo.runs["run-1"] = &types.AIEvalRun{
		ID:             "run-1",
		TenantID:       1,
		RunType:        types.EvalRunTypeBatch,
		Status:         types.EvalRunStatusCompleted,
		TotalCases:     2,
		CompletedCases: 2,
		SummaryMetrics: &types.EvalRunSummary{TotalCases: 2, CompletedCases: 2},
	}
	svc := NewAIEvaluationService(repo, nil, nil, nil, nil)
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))

	got, err := svc.CancelRun(ctx, "run-1")
	require.NoError(t, err)
	require.Equal(t, types.EvalRunStatusCompleted, got.Status)
	require.Equal(t, 2, got.CompletedCases)

	// Simulate race: GetRun observed running, then worker completed before CancelRunIfActive ran.
	repo.runs["run-race"] = &types.AIEvalRun{
		ID: "run-race", TenantID: 1, RunType: types.EvalRunTypeBatch,
		Status: types.EvalRunStatusRunning, TotalCases: 2, CompletedCases: 1,
	}
	raceRepo := &raceCancelRepo{memEvalRepo: repo, completeBeforeCancel: true}
	raceSvc := NewAIEvaluationService(raceRepo, nil, nil, nil, nil)
	gotRace, err := raceSvc.CancelRun(ctx, "run-race")
	require.NoError(t, err)
	require.Equal(t, types.EvalRunStatusCompleted, gotRace.Status)
	require.Equal(t, 2, gotRace.CompletedCases)
}

type raceCancelRepo struct {
	*memEvalRepo
	completeBeforeCancel bool
}

func (r *raceCancelRepo) CancelRunIfActive(
	ctx context.Context, tenantID uint64, id string, finishedAt time.Time,
) (bool, error) {
	if r.completeBeforeCancel {
		r.mu.Lock()
		if cur, ok := r.runs[id]; ok {
			cur.Status = types.EvalRunStatusCompleted
			cur.CompletedCases = 2
		}
		r.mu.Unlock()
	}
	return r.memEvalRepo.CancelRunIfActive(ctx, tenantID, id, finishedAt)
}

func TestBatchRunCompleteAndCancelTransitions(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))

	// 1) Normal batch completion
	repo := newMemEvalRepo()
	repo.datasets["ds-1"] = &types.AIEvalDataset{ID: "ds-1", TenantID: 1, Name: "DS"}
	repo.cases["ds-1"] = []*types.AIEvalCase{
		{ID: "c1", DatasetID: "ds-1", Query: "Q1"},
		{ID: "c2", DatasetID: "ds-1", Query: "Q2"},
	}
	svc := NewAIEvaluationService(
		repo,
		&fakeSessionSvc{},
		&fakeMessageSvc{},
		&fakeAgentSvc{
			agent: &types.CustomAgent{ID: "a1", Name: "Agent", Config: types.CustomAgentConfig{ModelID: "m1"}},
		},
		&fakeJudgeModelSvc{},
	)
	run, err := svc.CreateBatchRun(ctx, interfaces.AIEvalBatchRunRequest{
		DatasetID: "ds-1", AgentID: "a1", Concurrency: 2,
	})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		cur, err := repo.GetRun(ctx, 1, run.ID)
		return err == nil && cur.Status == types.EvalRunStatusCompleted && cur.CompletedCases == 2
	}, 3*time.Second, 20*time.Millisecond)

	// 2) Batch cancellation mid-flight
	started := make(chan struct{}, 2)
	repo2 := newMemEvalRepo()
	repo2.datasets["ds-2"] = &types.AIEvalDataset{ID: "ds-2", TenantID: 1, Name: "DS2"}
	repo2.cases["ds-2"] = []*types.AIEvalCase{
		{ID: "c1", DatasetID: "ds-2", Query: "Q1"},
		{ID: "c2", DatasetID: "ds-2", Query: "Q2"},
	}
	svc2 := NewAIEvaluationService(
		repo2,
		&fakeSessionSvc{
			qaFunc: func(qaCtx context.Context, _ *types.QARequest, _ *event.EventBus) error {
				select {
				case started <- struct{}{}:
				default:
				}
				<-qaCtx.Done()
				return qaCtx.Err()
			},
		},
		&fakeMessageSvc{},
		&fakeAgentSvc{
			agent: &types.CustomAgent{ID: "a1", Name: "Agent", Config: types.CustomAgentConfig{ModelID: "m1"}},
		},
		&fakeJudgeModelSvc{},
	)
	run2, err := svc2.CreateBatchRun(ctx, interfaces.AIEvalBatchRunRequest{
		DatasetID: "ds-2", AgentID: "a1", Concurrency: 1,
	})
	require.NoError(t, err)
	<-started
	cancelledRun, err := svc2.CancelRun(ctx, run2.ID)
	require.NoError(t, err)
	require.Equal(t, types.EvalRunStatusCancelled, cancelledRun.Status)
}

func TestLoadMessagePairSameTimestamp(t *testing.T) {
	t1 := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 30, 10, 5, 0, 0, time.UTC)
	u1 := &types.Message{ID: "u1", Role: "user", Content: "第一轮提问", CreatedAt: t1}
	a1 := &types.Message{ID: "a1", Role: "assistant", Content: "第一轮回答", CreatedAt: t1}
	u2 := &types.Message{ID: "u2", Role: "user", Content: "第二轮提问", CreatedAt: t2}
	a2 := &types.Message{ID: "a2", Role: "assistant", Content: "第二轮回答", CreatedAt: t2}

	msgSvc := &fakeMessageSvc{
		ordered: []*types.Message{u1, a1, u2, a2},
		byID:    map[string]*types.Message{"u1": u1, "a1": a1, "u2": u2, "a2": a2},
	}
	svc := &aiEvaluationService{
		sessionService: &fakeSessionSvc{},
		messageService: msgSvc,
	}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	gotUser, gotAssistant, err := svc.loadMessagePair(ctx, "s1", "a2")
	require.NoError(t, err)
	require.NotNil(t, gotUser)
	require.Equal(t, "u2", gotUser.ID)
	require.Equal(t, "第二轮提问", gotUser.Content)
	require.Equal(t, "a2", gotAssistant.ID)
}

func TestRunJudgeOnResultPersistsFailedWhenContextCancelled(t *testing.T) {
	repo := newMemEvalRepo()
	res := &types.AIEvalResult{
		ID: "res-judge-cancel", TenantID: 1, RunID: "run-1",
		Query: "q", ActualAnswer: "a", JudgeStatus: types.EvalJudgeStatusNone,
	}
	require.NoError(t, repo.CreateResult(context.Background(), res))

	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	svc := &aiEvaluationService{
		repo:         repo,
		modelService: &fakeJudgeModelSvc{chatModel: &fakeJudgeChat{err: context.Canceled}},
	}
	err := svc.runJudgeOnResult(cancelledCtx, res, "j1")
	require.Error(t, err)

	stored, getErr := repo.GetResult(context.Background(), 1, res.ID)
	require.NoError(t, getErr)
	require.Equal(t, types.EvalJudgeStatusFailed, stored.JudgeStatus)
	require.Equal(t, []string{types.EvalJudgeStatusRunning, types.EvalJudgeStatusFailed}, repo.judgeStatusWrites)
}

func TestExecuteSingleCaseReturnsResultOnUpdateFailure(t *testing.T) {
	repo := newMemEvalRepo()
	repo.failUpdateExec = true
	svc := &aiEvaluationService{
		repo:           repo,
		sessionService: &fakeSessionSvc{},
		messageService: &fakeMessageSvc{},
		agentService: &fakeAgentSvc{
			agent: &types.CustomAgent{ID: "a1", Config: types.CustomAgentConfig{ModelID: "m1"}},
		},
		modelService: &fakeJudgeModelSvc{},
	}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	res, err := svc.executeSingleCase(ctx, singleCaseExecParams{
		Run:      &types.AIEvalRun{ID: "r1", TenantID: 1, RunType: types.EvalRunTypeSingle},
		SeqNo:    1,
		Agent:    &types.CustomAgent{ID: "a1", Config: types.CustomAgentConfig{ModelID: "m1"}},
		Snapshot: &types.EvalAgentSnapshot{AgentID: "a1"},
		Query:    "hello",
	})
	require.Error(t, err)
	require.NotNil(t, res)
	require.NotEmpty(t, res.ID)
}

func (m *memEvalRepo) ListReplayMCPSessions(
	_ context.Context, _ uint64, _, _ string, _ int,
) ([]*interfaces.AIEvalReplaySessionItem, error) {
	return m.mcpSessions, nil
}

func (m *memEvalRepo) ListReplaySessionMessages(_ context.Context, _ string, _ int) ([]*types.Message, error) {
	return m.mcpMessages, nil
}

func (m *memEvalRepo) GetReplaySessionMessage(_ context.Context, _, messageID string) (*types.Message, error) {
	for _, msg := range m.mcpMessages {
		if msg != nil && msg.ID == messageID {
			return msg, nil
		}
	}
	return nil, errors.New("not found")
}

func (m *memEvalRepo) GetMCPEndpointSummary(_ context.Context, _ uint64, _ string) (*interfaces.AIEvalMCPEndpointSummary, error) {
	if m.mcpEndpoint == nil {
		return nil, errors.New("not found")
	}
	return m.mcpEndpoint, nil
}

func (m *memEvalRepo) NextCaseSeqNo(_ context.Context, _ uint64, _ string) (int, error) {
	return 1, nil
}

func (m *memEvalRepo) CreateCase(_ context.Context, c *types.AIEvalCase) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.createdCase = c
	return nil
}

func (m *memEvalRepo) FindAutoCaptureRunBySession(
	_ context.Context, tenantID uint64, runType, sourceSessionID string,
) (*types.AIEvalRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.runs {
		if r.TenantID == tenantID && r.RunType == runType && r.SourceSessionID == sourceSessionID {
			return cloneRun(r), nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (m *memEvalRepo) NextResultSeqNo(_ context.Context, tenantID uint64, runID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	maxSeq := 0
	for _, res := range m.results {
		if res.TenantID == tenantID && res.RunID == runID && res.SeqNo > maxSeq {
			maxSeq = res.SeqNo
		}
	}
	return maxSeq + 1, nil
}

func (m *memEvalRepo) ExistsResultBySourceMessage(
	_ context.Context, tenantID uint64, runID, sourceMessageID string,
) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, res := range m.results {
		if res.TenantID == tenantID && res.RunID == runID && res.SourceMessageID == sourceMessageID {
			return true, nil
		}
	}
	return false, nil
}

func (m *memEvalRepo) PurgeExpiredAutoCaptureRuns(
	_ context.Context, cutoff time.Time, batchSize int,
) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []string
	for id, r := range m.runs {
		if types.IsAutoCapturedEvalRunType(r.RunType) && r.UpdatedAt.Before(cutoff) {
			ids = append(ids, id)
			if batchSize > 0 && len(ids) >= batchSize {
				break
			}
		}
	}
	for _, id := range ids {
		delete(m.runs, id)
		for rid, res := range m.results {
			if res.RunID == id {
				delete(m.results, rid)
			}
		}
	}
	return int64(len(ids)), nil
}

func (m *memEvalRepo) UpdateRun(_ context.Context, run *types.AIEvalRun) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs[run.ID] = cloneRun(run)
	return nil
}

func (m *memEvalRepo) ListRuns(
	_ context.Context, tenantID uint64, q interfaces.AIEvalRunListQuery,
) ([]*types.AIEvalRun, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*types.AIEvalRun
	for _, r := range m.runs {
		if r.TenantID != tenantID {
			continue
		}
		if !q.IncludeAllAutoCapture {
			if r.RunType == types.EvalRunTypeMCPCall {
				continue
			}
			if r.RunType == types.EvalRunTypeWebChat && r.CreatedBy != q.ViewerUserID {
				continue
			}
		}
		if q.RunType != "" && r.RunType != q.RunType {
			continue
		}
		out = append(out, cloneRun(r))
	}
	return out, int64(len(out)), nil
}

type mcpFakeSessionSvc struct {
	fakeSessionSvc
	sessions map[string]*types.Session
}

func (f *mcpFakeSessionSvc) GetSessionByID(_ context.Context, tenantID uint64, id string) (*types.Session, error) {
	if s, ok := f.sessions[id]; ok {
		return s, nil
	}
	return &types.Session{ID: id, TenantID: tenantID}, nil
}

func TestMCPReplayPermissionsAndMetadata(t *testing.T) {
	now := time.Now()
	mcpOwner := types.MCPEndpointPrincipal(1, "ep-1").StorageID()
	mcpSess := &types.Session{
		ID:              "s-mcp",
		TenantID:        1,
		UserID:          mcpOwner,
		OwnerAuthSource: types.AuthSourceMCPEndpoint,
		Title:           "退款咨询",
		Description:     "MCP endpoint 旧名",
	}
	repo := newMemEvalRepo()
	repo.datasets["ds-1"] = &types.AIEvalDataset{ID: "ds-1", TenantID: 1, Name: "DS"}
	repo.mcpSessions = []*interfaces.AIEvalReplaySessionItem{
		{ID: "s-mcp", Title: "退款咨询", Source: "mcp", MCPEndpointID: "ep-1", MCPEndpointName: "智能客服Ai"},
	}
	repo.mcpEndpoint = &interfaces.AIEvalMCPEndpointSummary{
		ID: "ep-1", Name: "智能客服Ai", DefaultAgentID: "agent-default",
	}
	repo.mcpMessages = []*types.Message{
		{ID: "u1", SessionID: "s-mcp", Role: "user", Content: "能退款吗", Channel: "mcp", CreatedAt: now},
		{ID: "a1", SessionID: "s-mcp", Role: "assistant", Content: "7天内可退", Channel: "mcp", AgentDurationMs: 120, CreatedAt: now.Add(time.Second)},
	}
	svc := NewAIEvaluationService(
		repo,
		&mcpFakeSessionSvc{sessions: map[string]*types.Session{"s-mcp": mcpSess}},
		&fakeMessageSvc{},
		&fakeAgentSvc{agent: &types.CustomAgent{ID: "agent-default", Name: "客服Agent"}},
		&fakeJudgeModelSvc{},
	)

	memberCtx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	memberCtx = context.WithValue(memberCtx, types.TenantRoleContextKey, types.TenantRoleContributor)
	_, err := svc.ListReplaySessions(memberCtx, interfaces.AIEvalReplaySessionQuery{Source: "mcp"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "管理员")
	_, err = svc.ListReplaySessionMessages(memberCtx, "s-mcp", 20)
	require.Error(t, err)
	_, _, err = svc.ReplayMessageEvaluation(memberCtx, interfaces.AIEvalReplayRequest{SessionID: "s-mcp", MessageID: "a1"})
	require.Error(t, err)

	adminCtx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	adminCtx = context.WithValue(adminCtx, types.TenantRoleContextKey, types.TenantRoleAdmin)
	sessions, err := svc.ListReplaySessions(adminCtx, interfaces.AIEvalReplaySessionQuery{Source: "mcp"})
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	require.Equal(t, "智能客服Ai", sessions[0].MCPEndpointName)

	msgs, err := svc.ListReplaySessionMessages(adminCtx, "s-mcp", 20)
	require.NoError(t, err)
	require.Len(t, msgs, 1)
	require.Equal(t, "能退款吗", msgs[0].Query)
	require.Equal(t, "7天内可退", msgs[0].Content)

	res, run, err := svc.ReplayMessageEvaluation(adminCtx, interfaces.AIEvalReplayRequest{
		SessionID: "s-mcp", MessageID: "a1", Rerun: false,
	})
	require.NoError(t, err)
	require.Contains(t, run.Name, "MCP 回放：")
	require.Equal(t, "agent-default", run.AgentID)
	inputMap, ok := res.StepsJSON[0].Input.(map[string]interface{})
	require.True(t, ok)
	require.Equal(t, "mcp", inputMap["channel"])
	require.Equal(t, "ep-1", inputMap["mcp_endpoint_id"])
	require.Equal(t, "智能客服Ai", inputMap["mcp_endpoint_name"])

	createdCase, err := svc.CreateCaseFromMessage(adminCtx, "ds-1", "s-mcp", "a1")
	require.NoError(t, err)
	require.Equal(t, types.EvalStringSlice{"来自MCP问答"}, createdCase.Tags)
	require.Equal(t, "mcp", createdCase.Metadata["channel"])
	require.Equal(t, "ep-1", createdCase.Metadata["mcp_endpoint_id"])
}

func TestAutoCaptureSessionAggregationDedupeAndPermissions(t *testing.T) {
	repo := newMemEvalRepo()
	svc := NewAIEvaluationService(repo, nil, nil, nil, nil)
	defer svc.StopAutoCapture(2 * time.Second)

	t.Setenv("WEKNORA_EVAL_AUTO_CAPTURE", "true")
	impl := svc.(*aiEvaluationService)
	impl.autoCaptureEnabled = true

	t0 := time.Now().Add(-5 * time.Minute)
	searchSpans, err := json.Marshal([]langfuse.RecordedSpan{
		{SpanID: "t1", TraceID: "tr-mcp-search", Name: "mcp.tool.search_knowledge", ObsType: "trace", StartTime: t0, DurationMs: 80},
		{SpanID: "s1", ParentSpanID: "t1", TraceID: "tr-mcp-search", Name: "mcp.tool.search_knowledge", ObsType: "span", StartTime: t0, DurationMs: 75},
	})
	require.NoError(t, err)

	// Two turns in the same Web session aggregate into one run with seq 1, 2.
	require.NoError(t, impl.recordCapturedTurn(context.Background(), interfaces.AIEvalCaptureRequest{
		TenantID:        1,
		RunType:         types.EvalRunTypeWebChat,
		RunName:         "Web 会话：你好",
		SourceSessionID: "web-s1",
		SourceMessageID: "web-m1",
		CreatedBy:       "user-1",
		Query:           "第一问",
		ActualAnswer:    "第一答",
		Status:          types.EvalRunStatusCompleted,
		TraceID:         "tr-w1",
		DurationMs:      300,
		StartedAt:       t0,
		FinishedAt:      t0.Add(300 * time.Millisecond),
	}))
	// Duplicate message ID is ignored.
	require.NoError(t, impl.recordCapturedTurn(context.Background(), interfaces.AIEvalCaptureRequest{
		TenantID:        1,
		RunType:         types.EvalRunTypeWebChat,
		RunName:         "Web 会话：你好",
		SourceSessionID: "web-s1",
		SourceMessageID: "web-m1",
		CreatedBy:       "user-1",
		Query:           "第一问",
		ActualAnswer:    "第一答",
		Status:          types.EvalRunStatusCompleted,
		TraceID:         "tr-w1",
		DurationMs:      300,
	}))
	// Second turn updates run name when a real title arrives.
	require.NoError(t, impl.recordCapturedTurn(context.Background(), interfaces.AIEvalCaptureRequest{
		TenantID:        1,
		RunType:         types.EvalRunTypeWebChat,
		RunName:         "Web 会话：差旅报销咨询",
		SourceSessionID: "web-s1",
		SourceMessageID: "web-m2",
		CreatedBy:       "user-1",
		Query:           "第二问",
		ActualAnswer:    "第二答",
		Status:          types.EvalRunStatusCompleted,
		TraceID:         "tr-w2",
		DurationMs:      500,
		StartedAt:       t0.Add(time.Minute),
		FinishedAt:      t0.Add(time.Minute + 500*time.Millisecond),
	}))
	// MCP independent tool call creates its own run and parses mcp.tool.* step.
	require.NoError(t, impl.recordCapturedTurn(context.Background(), interfaces.AIEvalCaptureRequest{
		TenantID:     1,
		RunType:      types.EvalRunTypeMCPCall,
		RunName:      "MCP · 客服 · search_knowledge",
		CreatedBy:    "mcp_endpoint:ep-1",
		Query:        "[search_knowledge] {}",
		ActualAnswer: "ok",
		Status:       types.EvalRunStatusCompleted,
		TraceID:      "tr-mcp-search",
		DurationMs:   80,
		RawSpansJSON: searchSpans,
		StartedAt:    t0,
		FinishedAt:   t0.Add(80 * time.Millisecond),
	}))

	adminCtx := context.Background()
	adminCtx = context.WithValue(adminCtx, types.TenantIDContextKey, uint64(1))
	adminCtx = context.WithValue(adminCtx, types.TenantRoleContextKey, types.TenantRoleAdmin)
	adminCtx = context.WithValue(adminCtx, types.UserIDContextKey, "admin-1")

	allRuns, total, err := svc.ListRuns(adminCtx, interfaces.AIEvalRunListQuery{})
	require.NoError(t, err)
	require.Equal(t, int64(2), total)
	require.Len(t, allRuns, 2)

	webRun, err := repo.FindAutoCaptureRunBySession(context.Background(), 1, types.EvalRunTypeWebChat, "web-s1")
	require.NoError(t, err)
	require.Equal(t, 2, webRun.TotalCases)
	require.Equal(t, 2, webRun.CompletedCases)

	_, mcpResults, mcpTotal, err := svc.GetRunDetail(adminCtx, func() string {
		for _, r := range allRuns {
			if r.RunType == types.EvalRunTypeMCPCall {
				return r.ID
			}
		}
		return ""
	}(), interfaces.AIEvalResultListQuery{})
	require.NoError(t, err)
	require.Equal(t, int64(1), mcpTotal)
	require.Len(t, mcpResults, 1)

	// Paginated GetRunDetail returns sliced page along with total count.
	_, webPage1, webTotal, err := svc.GetRunDetail(adminCtx, webRun.ID, interfaces.AIEvalResultListQuery{
		Limit:  1,
		Offset: 0,
	})
	require.NoError(t, err)
	require.Equal(t, int64(2), webTotal)
	require.Len(t, webPage1, 1)

	_, webOutOfRange, webTotal2, err := svc.GetRunDetail(adminCtx, webRun.ID, interfaces.AIEvalResultListQuery{
		Limit:  1,
		Offset: 5,
	})
	require.NoError(t, err)
	require.Equal(t, int64(2), webTotal2)
	require.Empty(t, webOutOfRange)
	require.NotNil(t, webOutOfRange)
	foundToolStep := false
	for _, st := range mcpResults[0].StepsJSON {
		if st.StepType == "tool_call" && st.ToolDetail != nil && st.ToolDetail.ToolName == "search_knowledge" {
			foundToolStep = true
		}
	}
	require.True(t, foundToolStep, "expected mcp.tool.search_knowledge to normalize into a tool_call step")

	// Non-admin user-2 cannot list mcp_call or read user-1's web_chat run.
	user2Ctx := context.Background()
	user2Ctx = context.WithValue(user2Ctx, types.TenantIDContextKey, uint64(1))
	user2Ctx = context.WithValue(user2Ctx, types.TenantRoleContextKey, types.TenantRoleContributor)
	user2Ctx = context.WithValue(user2Ctx, types.UserIDContextKey, "user-2")

	_, _, err = svc.ListRuns(user2Ctx, interfaces.AIEvalRunListQuery{RunType: types.EvalRunTypeMCPCall})
	require.Error(t, err)
	_, _, _, err = svc.GetRunDetail(user2Ctx, webRun.ID, interfaces.AIEvalResultListQuery{})
	require.Error(t, err)
	err = svc.DeleteRun(user2Ctx, webRun.ID)
	require.Error(t, err)

	// Owner user-1 can view their own web_chat run.
	user1Ctx := context.Background()
	user1Ctx = context.WithValue(user1Ctx, types.TenantIDContextKey, uint64(1))
	user1Ctx = context.WithValue(user1Ctx, types.TenantRoleContextKey, types.TenantRoleContributor)
	user1Ctx = context.WithValue(user1Ctx, types.UserIDContextKey, "user-1")

	gotRuns, gotTotal, err := svc.ListRuns(user1Ctx, interfaces.AIEvalRunListQuery{})
	require.NoError(t, err)
	require.Equal(t, int64(1), gotTotal)
	require.Equal(t, webRun.ID, gotRuns[0].ID)

	// Retention defaults to 90 days when unset and respects 0 (disabled).
	t.Setenv("WEKNORA_EVAL_AUTO_CAPTURE_RETENTION_DAYS", "")
	require.Equal(t, 90, AutoCaptureRetentionDaysFromEnv())
	t.Setenv("WEKNORA_EVAL_AUTO_CAPTURE_RETENTION_DAYS", "0")
	require.Equal(t, 0, AutoCaptureRetentionDaysFromEnv())
}
