package ai_eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

type activeRunHandle struct {
	tenantID uint64
	cancel   context.CancelFunc
	done     chan struct{}
}

type aiEvaluationService struct {
	repo           interfaces.AIEvaluationRepository
	sessionService interfaces.SessionService
	messageService interfaces.MessageService
	agentService   interfaces.CustomAgentService
	modelService   interfaces.ModelService

	mu              sync.Mutex
	cancels         map[string]*activeRunHandle
	langfuseSyncSem chan struct{}

	autoCaptureEnabled bool
	captureMu          sync.RWMutex
	captureClosed      bool
	captureCh          chan interfaces.AIEvalCaptureRequest
	captureWg          sync.WaitGroup
	captureStopOnce    sync.Once
	sessionLocks       sync.Map
}

const (
	defaultLangfuseSyncConcurrency = 8
	defaultLangfuseSyncTimeout     = 30 * time.Second
)

// NewAIEvaluationService creates the AI evaluation workbench service.
func NewAIEvaluationService(
	repo interfaces.AIEvaluationRepository,
	sessionService interfaces.SessionService,
	messageService interfaces.MessageService,
	agentService interfaces.CustomAgentService,
	modelService interfaces.ModelService,
) interfaces.AIEvaluationService {
	svc := &aiEvaluationService{
		repo:            repo,
		sessionService:  sessionService,
		messageService:  messageService,
		agentService:    agentService,
		modelService:    modelService,
		cancels:         make(map[string]*activeRunHandle),
		langfuseSyncSem: make(chan struct{}, defaultLangfuseSyncConcurrency),
	}
	svc.initAutoCapture()
	return svc
}

func (s *aiEvaluationService) GetCapabilities(_ context.Context) *interfaces.AIEvalCapabilities {
	status := langfuse.GetManager().Status()
	return &interfaces.AIEvalCapabilities{
		LangfuseEnabled:   status.Enabled,
		LangfuseUIBaseURL: status.UIBaseURL,
		AttributionTags:   types.DefaultEvalAttributionTags,
	}
}

func (s *aiEvaluationService) CreateDataset(
	ctx context.Context,
	req interfaces.AIEvalDatasetRequest,
) (*types.AIEvalDataset, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, errors.New("dataset name is required")
	}
	tenantID := types.MustTenantIDFromContext(ctx)
	userID, _ := ctx.Value(types.UserIDContextKey).(string)
	now := time.Now()
	ds := &types.AIEvalDataset{
		ID:          uuid.NewString(),
		TenantID:    tenantID,
		Name:        name,
		Description: strings.TrimSpace(req.Description),
		Tags:        nonEmptyTrimmed(req.Tags),
		CreatedBy:   userID,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.repo.CreateDataset(ctx, ds); err != nil {
		return nil, err
	}
	return ds, nil
}

func (s *aiEvaluationService) GetDataset(ctx context.Context, id string) (*types.AIEvalDataset, error) {
	return s.repo.GetDataset(ctx, types.MustTenantIDFromContext(ctx), id)
}

func (s *aiEvaluationService) ListDatasets(ctx context.Context) ([]*types.AIEvalDataset, error) {
	return s.repo.ListDatasets(ctx, types.MustTenantIDFromContext(ctx))
}

func (s *aiEvaluationService) UpdateDataset(
	ctx context.Context,
	id string,
	req interfaces.AIEvalDatasetRequest,
) (*types.AIEvalDataset, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	ds, err := s.repo.GetDataset(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if name := strings.TrimSpace(req.Name); name != "" {
		ds.Name = name
	}
	ds.Description = strings.TrimSpace(req.Description)
	if req.Tags != nil {
		ds.Tags = nonEmptyTrimmed(req.Tags)
	}
	ds.UpdatedAt = time.Now()
	if err := s.repo.UpdateDataset(ctx, ds); err != nil {
		return nil, err
	}
	return ds, nil
}

func (s *aiEvaluationService) DeleteDataset(ctx context.Context, id string) error {
	return s.repo.DeleteDataset(ctx, types.MustTenantIDFromContext(ctx), id)
}

func (s *aiEvaluationService) CreateCase(
	ctx context.Context,
	datasetID string,
	req interfaces.AIEvalCaseRequest,
) (*types.AIEvalCase, error) {
	query := strings.TrimSpace(req.Query)
	if query == "" {
		return nil, errors.New("case query is required")
	}
	tenantID := types.MustTenantIDFromContext(ctx)
	if _, err := s.repo.GetDataset(ctx, tenantID, datasetID); err != nil {
		return nil, fmt.Errorf("dataset not found: %w", err)
	}
	seqNo, err := s.repo.NextCaseSeqNo(ctx, tenantID, datasetID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	c := &types.AIEvalCase{
		ID:              uuid.NewString(),
		TenantID:        tenantID,
		DatasetID:       datasetID,
		SeqNo:           seqNo,
		Query:           query,
		ExpectedAnswer:  strings.TrimSpace(req.ExpectedAnswer),
		ExpectedSources: nonEmptyTrimmed(req.ExpectedSources),
		ExpectedTools:   nonEmptyTrimmed(req.ExpectedTools),
		Tags:            nonEmptyTrimmed(req.Tags),
		SourceSessionID: strings.TrimSpace(req.SourceSessionID),
		SourceMessageID: strings.TrimSpace(req.SourceMessageID),
		Metadata:        req.Metadata,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.repo.CreateCase(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

func (s *aiEvaluationService) ListCases(ctx context.Context, datasetID string) ([]*types.AIEvalCase, error) {
	return s.repo.ListCases(ctx, types.MustTenantIDFromContext(ctx), datasetID)
}

func (s *aiEvaluationService) UpdateCase(
	ctx context.Context,
	datasetID, caseID string,
	req interfaces.AIEvalCaseRequest,
) (*types.AIEvalCase, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	c, err := s.repo.GetCase(ctx, tenantID, datasetID, caseID)
	if err != nil {
		return nil, err
	}
	if q := strings.TrimSpace(req.Query); q != "" {
		c.Query = q
	}
	c.ExpectedAnswer = strings.TrimSpace(req.ExpectedAnswer)
	c.ExpectedSources = nonEmptyTrimmed(req.ExpectedSources)
	c.ExpectedTools = nonEmptyTrimmed(req.ExpectedTools)
	c.Tags = nonEmptyTrimmed(req.Tags)
	if req.Metadata != nil {
		c.Metadata = req.Metadata
	}
	c.UpdatedAt = time.Now()
	if err := s.repo.UpdateCase(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

func (s *aiEvaluationService) DeleteCase(ctx context.Context, datasetID, caseID string) error {
	return s.repo.DeleteCase(ctx, types.MustTenantIDFromContext(ctx), datasetID, caseID)
}

func (s *aiEvaluationService) ImportCases(
	ctx context.Context,
	datasetID string,
	items []interfaces.AIEvalCaseRequest,
) (int, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	if _, err := s.repo.GetDataset(ctx, tenantID, datasetID); err != nil {
		return 0, fmt.Errorf("dataset not found: %w", err)
	}
	nextSeq, err := s.repo.NextCaseSeqNo(ctx, tenantID, datasetID)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	cases := make([]*types.AIEvalCase, 0, len(items))
	for _, req := range items {
		q := strings.TrimSpace(req.Query)
		if q == "" {
			continue
		}
		cases = append(cases, &types.AIEvalCase{
			ID:              uuid.NewString(),
			TenantID:        tenantID,
			DatasetID:       datasetID,
			SeqNo:           nextSeq,
			Query:           q,
			ExpectedAnswer:  strings.TrimSpace(req.ExpectedAnswer),
			ExpectedSources: nonEmptyTrimmed(req.ExpectedSources),
			ExpectedTools:   nonEmptyTrimmed(req.ExpectedTools),
			Tags:            nonEmptyTrimmed(req.Tags),
			SourceSessionID: strings.TrimSpace(req.SourceSessionID),
			SourceMessageID: strings.TrimSpace(req.SourceMessageID),
			Metadata:        req.Metadata,
			CreatedAt:       now,
			UpdatedAt:       now,
		})
		nextSeq++
	}
	if len(cases) == 0 {
		return 0, errors.New("no valid cases with non-empty query found")
	}
	if err := s.repo.BatchCreateCases(ctx, cases); err != nil {
		return 0, err
	}
	return len(cases), nil
}

func (s *aiEvaluationService) CreateCaseFromMessage(
	ctx context.Context,
	datasetID, sessionID, messageID string,
) (*types.AIEvalCase, error) {
	session, userMsg, assistantMsg, err := s.loadMessagePairWithSession(ctx, sessionID, messageID)
	if err != nil {
		return nil, err
	}
	sources := make([]string, 0)
	seen := make(map[string]bool)
	for _, ref := range assistantMsg.KnowledgeReferences {
		if ref == nil {
			continue
		}
		label := strings.TrimSpace(ref.KnowledgeTitle)
		if label == "" {
			label = strings.TrimSpace(ref.KnowledgeID)
		}
		if label != "" && !seen[label] {
			seen[label] = true
			sources = append(sources, label)
		}
	}
	query := ""
	if userMsg != nil {
		query = userMsg.Content
	}
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("could not find the user question corresponding to this assistant message")
	}
	tags := []string{"来自历史对话"}
	var metadata map[string]interface{}
	if isMCPEndpointSession(session) || strings.EqualFold(strings.TrimSpace(assistantMsg.Channel), "mcp") {
		tags = []string{"来自MCP问答"}
		endpointID, endpointName, _ := s.resolveMCPReplayMeta(ctx, session)
		metadata = map[string]interface{}{"channel": "mcp"}
		if endpointID != "" {
			metadata["mcp_endpoint_id"] = endpointID
		}
		if endpointName != "" {
			metadata["mcp_endpoint_name"] = endpointName
		}
	}
	return s.CreateCase(ctx, datasetID, interfaces.AIEvalCaseRequest{
		Query:           query,
		ExpectedAnswer:  assistantMsg.Content,
		ExpectedSources: sources,
		Tags:            tags,
		SourceSessionID: sessionID,
		SourceMessageID: messageID,
		Metadata:        metadata,
	})
}

func (s *aiEvaluationService) RunSingleEvaluation(
	ctx context.Context,
	req interfaces.AIEvalSingleRunRequest,
	onEvent func(types.EvalStreamEvent),
) (*types.AIEvalResult, *types.AIEvalRun, error) {
	query := strings.TrimSpace(req.Query)
	if query == "" {
		return nil, nil, errors.New("query is required")
	}
	agent, snapshot, err := s.resolveAgentAndSnapshot(
		ctx, req.AgentID, req.ModelID, req.KnowledgeBaseIDs, req.WebSearchEnabled,
	)
	if err != nil {
		return nil, nil, err
	}

	tenantID := types.MustTenantIDFromContext(ctx)
	userID, _ := ctx.Value(types.UserIDContextKey).(string)
	now := time.Now()
	run := &types.AIEvalRun{
		ID:            uuid.NewString(),
		TenantID:      tenantID,
		RunType:       types.EvalRunTypeSingle,
		Name:          "单题试跑：" + langfuse.TruncateRunes(query, 40),
		AgentID:       agent.ID,
		AgentSnapshot: snapshot,
		JudgeEnabled:  req.JudgeEnabled,
		JudgeModelID:  strings.TrimSpace(req.JudgeModelID),
		Status:        types.EvalRunStatusRunning,
		TotalCases:    1,
		CreatedBy:     userID,
		StartedAt:     &now,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.repo.CreateRun(ctx, run); err != nil {
		return nil, nil, err
	}

	res, execErr := s.executeSingleCase(ctx, singleCaseExecParams{
		Run:              run,
		SeqNo:            1,
		Agent:            agent,
		Snapshot:         snapshot,
		Query:            query,
		ExpectedAnswer:   strings.TrimSpace(req.ExpectedAnswer),
		ExpectedSources:  nonEmptyTrimmed(req.ExpectedSources),
		ExpectedTools:    nonEmptyTrimmed(req.ExpectedTools),
		ModelID:          req.ModelID,
		KnowledgeBaseIDs: req.KnowledgeBaseIDs,
		WebSearchEnabled: req.WebSearchEnabled,
		JudgeEnabled:     req.JudgeEnabled,
		JudgeModelID:     req.JudgeModelID,
		SourceSessionID:  req.SourceSessionID,
		SourceMessageID:  req.SourceMessageID,
		OnEvent:          onEvent,
	})

	finish := time.Now()
	persistCtx := context.WithoutCancel(ctx)
	run.FinishedAt = &finish
	run.UpdatedAt = finish
	if ctx.Err() != nil {
		run.Status = types.EvalRunStatusCancelled
		run.ErrorMessage = "cancelled"
	} else if execErr != nil {
		run.Status = types.EvalRunStatusFailed
		run.FailedCases = 1
		run.ErrorMessage = execErr.Error()
	} else {
		run.Status = types.EvalRunStatusCompleted
		run.CompletedCases = 1
	}
	if res != nil {
		run.SummaryMetrics = ComputeRunSummary([]*types.AIEvalResult{res})
	}
	updated, updateErr := s.repo.UpdateRunProgressIfActive(persistCtx, run)
	if updateErr != nil {
		logger.Warnf(persistCtx, "[ai_eval] failed to finalize single run %s: %v", run.ID, updateErr)
	} else if !updated {
		if latest, getErr := s.repo.GetRun(persistCtx, tenantID, run.ID); getErr == nil && latest != nil {
			run = latest
		}
	}
	return res, run, execErr
}

func (s *aiEvaluationService) ListReplaySessions(
	ctx context.Context,
	q interfaces.AIEvalReplaySessionQuery,
) ([]*interfaces.AIEvalReplaySessionItem, error) {
	source := strings.ToLower(strings.TrimSpace(q.Source))
	if source == "" {
		source = types.SessionSourceWeb
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}
	tenantID := types.MustTenantIDFromContext(ctx)
	switch source {
	case "mcp":
		if !canReadMCPReplay(ctx) {
			return nil, apperrors.NewForbiddenError("仅空间管理员可查看 MCP 问答历史")
		}
		return s.repo.ListReplayMCPSessions(ctx, tenantID, q.EndpointID, q.Keyword, limit)
	case types.SessionSourceWeb:
		pageRes, err := s.sessionService.ListSessions(ctx, &types.SessionListQuery{
			Source:   types.SessionSourceWeb,
			Keyword:  strings.TrimSpace(q.Keyword),
			Page:     1,
			PageSize: limit,
		})
		if err != nil {
			return nil, err
		}
		rawItems, _ := pageRes.Data.([]*types.SessionListItem)
		items := make([]*interfaces.AIEvalReplaySessionItem, 0, len(rawItems))
		for _, s := range rawItems {
			if s == nil {
				continue
			}
			items = append(items, &interfaces.AIEvalReplaySessionItem{
				ID:        s.ID,
				Title:     s.Title,
				Source:    types.SessionSourceWeb,
				UpdatedAt: s.UpdatedAt,
				CreatedAt: s.CreatedAt,
			})
		}
		return items, nil
	default:
		return nil, apperrors.NewBadRequestError("invalid replay source, expected 'web' or 'mcp'")
	}
}

func (s *aiEvaluationService) ListReplaySessionMessages(
	ctx context.Context,
	sessionID string,
	limit int,
) ([]*interfaces.AIEvalReplayMessageItem, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, apperrors.NewBadRequestError("session_id is required")
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	tenantID := types.MustTenantIDFromContext(ctx)
	session, err := s.sessionService.GetSessionByID(ctx, tenantID, sessionID)
	if err != nil || session == nil {
		return nil, apperrors.NewNotFoundError("session not found in current workspace")
	}

	var messages []*types.Message
	fetchLimit := limit*2 + 2
	if isMCPEndpointSession(session) {
		if !canReadMCPReplay(ctx) {
			return nil, apperrors.NewForbiddenError("仅空间管理员可查看 MCP 问答历史")
		}
		messages, err = s.repo.ListReplaySessionMessages(ctx, sessionID, fetchLimit)
	} else {
		messages, err = s.messageService.GetRecentMessagesBySession(ctx, sessionID, fetchLimit)
	}
	if err != nil {
		return nil, err
	}

	paired := make([]*interfaces.AIEvalReplayMessageItem, 0)
	lastUserQuery := ""
	for _, msg := range messages {
		if msg == nil {
			continue
		}
		if msg.Role == "user" {
			lastUserQuery = msg.Content
			continue
		}
		if msg.Role != "assistant" || msg.ID == "" {
			continue
		}
		paired = append(paired, &interfaces.AIEvalReplayMessageItem{
			ID:              msg.ID,
			SessionID:       sessionID,
			Query:           lastUserQuery,
			Content:         msg.Content,
			Channel:         msg.Channel,
			AgentID:         msg.AgentID,
			ModelID:         msg.ModelID,
			AgentDurationMs: msg.AgentDurationMs,
			CreatedAt:       msg.CreatedAt,
		})
	}
	// Reverse so the newest replies come first, then cap to limit.
	for i, j := 0, len(paired)-1; i < j; i, j = i+1, j-1 {
		paired[i], paired[j] = paired[j], paired[i]
	}
	if len(paired) > limit {
		paired = paired[:limit]
	}
	return paired, nil
}

func (s *aiEvaluationService) ReplayMessageEvaluation(
	ctx context.Context,
	req interfaces.AIEvalReplayRequest,
) (*types.AIEvalResult, *types.AIEvalRun, error) {
	session, userMsg, assistantMsg, err := s.loadMessagePairWithSession(ctx, req.SessionID, req.MessageID)
	if err != nil {
		return nil, nil, err
	}
	isMCP := isMCPEndpointSession(session) || strings.EqualFold(strings.TrimSpace(assistantMsg.Channel), "mcp")
	endpointID, endpointName, defaultAgentID := "", "", ""
	if isMCP {
		endpointID, endpointName, defaultAgentID = s.resolveMCPReplayMeta(ctx, session)
	}
	query := ""
	if userMsg != nil {
		query = userMsg.Content
	}
	if req.Rerun {
		agentID := strings.TrimSpace(req.AgentID)
		if agentID == "" {
			agentID = strings.TrimSpace(assistantMsg.AgentID)
		}
		if agentID == "" && isMCP {
			if defaultAgentID != "" {
				agentID = defaultAgentID
			} else {
				agentID = types.BuiltinQuickAnswerID
			}
		}
		if agentID == "" {
			return nil, nil, errors.New("agent_id is required to rerun this message")
		}
		return s.RunSingleEvaluation(ctx, interfaces.AIEvalSingleRunRequest{
			AgentID:          agentID,
			ModelID:          req.ModelID,
			KnowledgeBaseIDs: req.KnowledgeBaseIDs,
			Query:            query,
			JudgeEnabled:     req.JudgeEnabled,
			JudgeModelID:     req.JudgeModelID,
			SourceSessionID:  req.SessionID,
			SourceMessageID:  req.MessageID,
		}, nil)
	}

	tenantID := types.MustTenantIDFromContext(ctx)
	userID, _ := ctx.Value(types.UserIDContextKey).(string)
	now := time.Now()
	steps := NormalizeMessageSteps(userMsg, assistantMsg)
	if isMCP && len(steps) > 0 {
		inputMap, ok := steps[0].Input.(map[string]interface{})
		if !ok || inputMap == nil {
			inputMap = map[string]interface{}{"query": query}
		}
		inputMap["channel"] = "mcp"
		if endpointID != "" {
			inputMap["mcp_endpoint_id"] = endpointID
		}
		if endpointName != "" {
			inputMap["mcp_endpoint_name"] = endpointName
		}
		steps[0].Input = inputMap
	}
	ruleMetrics := ComputeRuleMetrics(steps, nil, assistantMsg.AgentDurationMs, nil, nil, "", assistantMsg.Content)

	effectiveAgentID := strings.TrimSpace(assistantMsg.AgentID)
	if effectiveAgentID == "" && isMCP && defaultAgentID != "" {
		effectiveAgentID = defaultAgentID
	}
	snapshot := &types.EvalAgentSnapshot{
		AgentID: effectiveAgentID,
		ModelID: assistantMsg.ModelID,
	}
	if effectiveAgentID != "" && s.agentService != nil {
		if ag, err := s.agentService.GetAgentByID(ctx, effectiveAgentID); err == nil && ag != nil {
			snapshot.Name = ag.Name
			snapshot.AgentMode = ag.Config.AgentMode
			snapshot.KnowledgeBaseIDs = ag.Config.KnowledgeBases
		}
	}

	runName := "历史回放：" + langfuse.TruncateRunes(query, 40)
	if isMCP {
		runName = "MCP 回放：" + langfuse.TruncateRunes(query, 40)
	}
	run := &types.AIEvalRun{
		ID:             uuid.NewString(),
		TenantID:       tenantID,
		RunType:        types.EvalRunTypeReplay,
		Name:           runName,
		AgentID:        effectiveAgentID,
		AgentSnapshot:  snapshot,
		JudgeEnabled:   req.JudgeEnabled,
		JudgeModelID:   strings.TrimSpace(req.JudgeModelID),
		Status:         types.EvalRunStatusCompleted,
		TotalCases:     1,
		CompletedCases: 1,
		CreatedBy:      userID,
		StartedAt:      &now,
		FinishedAt:     &now,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.repo.CreateRun(ctx, run); err != nil {
		return nil, nil, err
	}

	res := &types.AIEvalResult{
		ID:                uuid.NewString(),
		TenantID:          tenantID,
		RunID:             run.ID,
		SeqNo:             1,
		Query:             query,
		ActualAnswer:      assistantMsg.Content,
		Status:            types.EvalRunStatusCompleted,
		TraceCompleteness: types.EvalTraceCompletenessMessageSummary,
		SourceSessionID:   req.SessionID,
		SourceMessageID:   req.MessageID,
		DurationMs:        assistantMsg.AgentDurationMs,
		TokenUsage:        assistantMsg.Usage,
		StepsJSON:         steps,
		RawSpansJSON:      types.EvalRawJSON("[]"),
		RuleMetrics:       ruleMetrics,
		JudgeStatus:       types.EvalJudgeStatusNone,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := s.repo.CreateResult(ctx, res); err != nil {
		return nil, nil, err
	}

	if req.JudgeEnabled {
		judgeModelID := strings.TrimSpace(req.JudgeModelID)
		if judgeModelID == "" {
			judgeModelID = s.resolveDefaultChatModelID(ctx)
		}
		if judgeModelID == "" {
			judgeModelID = assistantMsg.ModelID
		}
		_ = s.runJudgeOnResult(ctx, res, judgeModelID)
	}

	run.SummaryMetrics = ComputeRunSummary([]*types.AIEvalResult{res})
	run.UpdatedAt = time.Now()
	if err := s.repo.UpdateRunSummary(
		context.WithoutCancel(ctx), tenantID, run.ID, run.SummaryMetrics, run.UpdatedAt,
	); err != nil {
		logger.Warnf(ctx, "[ai_eval] failed to update replay run summary %s: %v", run.ID, err)
	}
	s.enrichResultLinks(res)
	return res, run, nil
}

func (s *aiEvaluationService) CreateBatchRun(
	ctx context.Context,
	req interfaces.AIEvalBatchRunRequest,
) (*types.AIEvalRun, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	ds, err := s.repo.GetDataset(ctx, tenantID, req.DatasetID)
	if err != nil {
		return nil, fmt.Errorf("dataset not found: %w", err)
	}
	cases, err := s.repo.ListCases(ctx, tenantID, req.DatasetID)
	if err != nil {
		return nil, err
	}
	if len(cases) == 0 {
		return nil, errors.New("dataset has no evaluation cases")
	}
	agent, snapshot, err := s.resolveAgentAndSnapshot(
		ctx, req.AgentID, req.ModelID, req.KnowledgeBaseIDs, req.WebSearchEnabled,
	)
	if err != nil {
		return nil, err
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = fmt.Sprintf("%s · %s", ds.Name, time.Now().Format("01-02 15:04"))
	}
	userID, _ := ctx.Value(types.UserIDContextKey).(string)
	now := time.Now()
	run := &types.AIEvalRun{
		ID:            uuid.NewString(),
		TenantID:      tenantID,
		RunType:       types.EvalRunTypeBatch,
		Name:          name,
		DatasetID:     ds.ID,
		DatasetName:   ds.Name,
		AgentID:       agent.ID,
		AgentSnapshot: snapshot,
		JudgeEnabled:  req.JudgeEnabled,
		JudgeModelID:  strings.TrimSpace(req.JudgeModelID),
		Status:        types.EvalRunStatusPending,
		TotalCases:    len(cases),
		CreatedBy:     userID,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.repo.CreateRun(ctx, run); err != nil {
		return nil, err
	}
	s.startBatchWorker(ctx, run, cases, agent, snapshot, req)
	return run, nil
}

func (s *aiEvaluationService) ListRuns(
	ctx context.Context,
	q interfaces.AIEvalRunListQuery,
) ([]*types.AIEvalRun, int64, error) {
	isAdmin := canReadMCPReplay(ctx)
	if !isAdmin && q.RunType == types.EvalRunTypeMCPCall {
		return nil, 0, apperrors.NewForbiddenError("仅空间管理员可查看 MCP 调用报告")
	}
	userID, _ := ctx.Value(types.UserIDContextKey).(string)
	q.IncludeAllAutoCapture = isAdmin
	q.ViewerUserID = userID
	return s.repo.ListRuns(ctx, types.MustTenantIDFromContext(ctx), q)
}

func (s *aiEvaluationService) GetRunDetail(
	ctx context.Context,
	runID string,
	q interfaces.AIEvalResultListQuery,
) (*types.AIEvalRun, []*types.AIEvalResult, int64, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	run, err := s.repo.GetRun(ctx, tenantID, runID)
	if err != nil {
		return nil, nil, 0, err
	}
	if !canAccessRun(ctx, run) {
		return nil, nil, 0, apperrors.NewForbiddenError("无权查看该测评报告")
	}
	results, err := s.repo.ListResultsByRun(ctx, tenantID, runID, q)
	if err != nil {
		return nil, nil, 0, err
	}
	total := int64(len(results))
	if q.Limit > 0 {
		limit := q.Limit
		if limit > 200 {
			limit = 200
		}
		offset := q.Offset
		if offset < 0 {
			offset = 0
		}
		if offset >= len(results) {
			results = []*types.AIEvalResult{}
		} else {
			end := offset + limit
			if end > len(results) {
				end = len(results)
			}
			results = results[offset:end]
		}
	}
	for _, r := range results {
		s.enrichResultLinks(r)
	}
	return run, results, total, nil
}

func (s *aiEvaluationService) cancelAndWaitHandles(tenantID uint64, runIDs []string) {
	s.mu.Lock()
	var handles []*activeRunHandle
	for _, id := range runIDs {
		if h, ok := s.cancels[id]; ok && h != nil && h.tenantID == tenantID {
			handles = append(handles, h)
		}
	}
	s.mu.Unlock()

	for _, h := range handles {
		h.cancel()
	}
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for _, h := range handles {
		select {
		case <-h.done:
		case <-timer.C:
			return
		}
	}
}

func (s *aiEvaluationService) DeleteRun(ctx context.Context, runID string) error {
	tenantID := types.MustTenantIDFromContext(ctx)
	run, err := s.repo.GetRun(ctx, tenantID, runID)
	if err != nil {
		return err
	}
	if !canAccessRun(ctx, run) {
		return apperrors.NewForbiddenError("无权删除该测评报告")
	}
	s.cancelAndWaitHandles(tenantID, []string{runID})
	return s.repo.DeleteRun(ctx, tenantID, runID)
}

func (s *aiEvaluationService) BatchDeleteRuns(ctx context.Context, runIDs []string) (int64, error) {
	seen := make(map[string]struct{}, len(runIDs))
	cleaned := make([]string, 0, len(runIDs))
	for _, raw := range runIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		cleaned = append(cleaned, id)
	}
	if len(cleaned) == 0 {
		return 0, errors.New("at least one run id is required")
	}

	tenantID := types.MustTenantIDFromContext(ctx)
	for _, id := range cleaned {
		run, err := s.repo.GetRun(ctx, tenantID, id)
		if err != nil {
			continue
		}
		if !canAccessRun(ctx, run) {
			return 0, apperrors.NewForbiddenError("无权删除选中的部分测评报告")
		}
	}
	// Strictly verify tenant ownership before cancelling in-flight worker handles.
	s.cancelAndWaitHandles(tenantID, cleaned)

	return s.repo.BatchDeleteRuns(ctx, tenantID, cleaned)
}

func (s *aiEvaluationService) CancelRun(ctx context.Context, runID string) (*types.AIEvalRun, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	run, err := s.repo.GetRun(ctx, tenantID, runID)
	if err != nil {
		return nil, err
	}
	if !canAccessRun(ctx, run) {
		return nil, apperrors.NewForbiddenError("无权操作该测评报告")
	}
	s.mu.Lock()
	h, ok := s.cancels[runID]
	s.mu.Unlock()
	if ok && h != nil && h.tenantID == tenantID {
		h.cancel()
	}
	if run.Status == types.EvalRunStatusPending || run.Status == types.EvalRunStatusRunning {
		now := time.Now()
		updated, err := s.repo.CancelRunIfActive(ctx, tenantID, runID, now)
		if err != nil {
			return nil, err
		}
		if latest, getErr := s.repo.GetRun(ctx, tenantID, runID); getErr == nil && latest != nil {
			return latest, nil
		}
		if updated {
			run.Status = types.EvalRunStatusCancelled
			run.FinishedAt = &now
			run.UpdatedAt = now
		}
	}
	return run, nil
}

func (s *aiEvaluationService) CompareRuns(
	ctx context.Context,
	baseRunID, targetRunID string,
) (*types.EvalRunCompareResult, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	baseRun, err := s.repo.GetRun(ctx, tenantID, baseRunID)
	if err != nil {
		return nil, fmt.Errorf("base run not found: %w", err)
	}
	if !canAccessRun(ctx, baseRun) {
		return nil, apperrors.NewForbiddenError("无权查看基准测评报告")
	}
	targetRun, err := s.repo.GetRun(ctx, tenantID, targetRunID)
	if err != nil {
		return nil, fmt.Errorf("target run not found: %w", err)
	}
	if !canAccessRun(ctx, targetRun) {
		return nil, apperrors.NewForbiddenError("无权查看目标测评报告")
	}
	baseResults, err := s.repo.ListResultsByRun(ctx, tenantID, baseRunID, interfaces.AIEvalResultListQuery{})
	if err != nil {
		return nil, err
	}
	targetResults, err := s.repo.ListResultsByRun(ctx, tenantID, targetRunID, interfaces.AIEvalResultListQuery{})
	if err != nil {
		return nil, err
	}
	return CompareRunResults(baseRun, baseResults, targetRun, targetResults), nil
}

func (s *aiEvaluationService) GetResult(ctx context.Context, resultID string) (*types.AIEvalResult, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	res, err := s.repo.GetResult(ctx, tenantID, resultID)
	if err != nil {
		return nil, err
	}
	if run, runErr := s.repo.GetRun(ctx, tenantID, res.RunID); runErr == nil && !canAccessRun(ctx, run) {
		return nil, apperrors.NewForbiddenError("无权查看该测评明细")
	}
	s.enrichResultLinks(res)
	return res, nil
}

func (s *aiEvaluationService) TriggerJudgeEvaluation(
	ctx context.Context,
	resultID, judgeModelID string,
) (*types.AIEvalResult, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	res, err := s.repo.GetResult(ctx, tenantID, resultID)
	if err != nil {
		return nil, err
	}
	run, runErr := s.repo.GetRun(ctx, tenantID, res.RunID)
	if runErr == nil && !canAccessRun(ctx, run) {
		return nil, apperrors.NewForbiddenError("无权对该测评明细发起评分")
	}
	if strings.TrimSpace(judgeModelID) == "" {
		judgeModelID = s.resolveDefaultChatModelID(ctx)
	}
	if strings.TrimSpace(judgeModelID) == "" && run != nil {
		if run.JudgeModelID != "" {
			judgeModelID = run.JudgeModelID
		} else if run.AgentSnapshot != nil {
			judgeModelID = run.AgentSnapshot.ModelID
		}
	}
	if err := s.runJudgeOnResult(ctx, res, judgeModelID); err != nil {
		return nil, err
	}
	s.refreshRunSummary(ctx, tenantID, res.RunID)
	s.syncScoresToLangfuseAsync(ctx, res)
	s.enrichResultLinks(res)
	return res, nil
}

func (s *aiEvaluationService) SubmitHumanAnnotation(
	ctx context.Context,
	resultID string,
	req interfaces.AIEvalAnnotationRequest,
) (*types.AIEvalResult, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	res, err := s.repo.GetResult(ctx, tenantID, resultID)
	if err != nil {
		return nil, err
	}
	if run, runErr := s.repo.GetRun(ctx, tenantID, res.RunID); runErr == nil && !canAccessRun(ctx, run) {
		return nil, apperrors.NewForbiddenError("无权标注该测评明细")
	}
	userID, _ := ctx.Value(types.UserIDContextKey).(string)
	now := time.Now()

	verdict := strings.TrimSpace(req.Verdict)
	validVerdict := verdict == "" ||
		verdict == types.EvalHumanVerdictPass ||
		verdict == types.EvalHumanVerdictFail ||
		verdict == types.EvalHumanVerdictNeedsReview
	if !validVerdict {
		return nil, fmt.Errorf("invalid verdict: %s", verdict)
	}
	res.HumanVerdict = verdict
	if req.Score != nil {
		v := clampScore(*req.Score)
		res.HumanScore = &v
	} else {
		res.HumanScore = nil
	}
	res.HumanAttributionTags = nonEmptyTrimmed(req.AttributionTags)
	res.HumanNote = strings.TrimSpace(req.Note)
	res.HumanReviewedBy = userID
	res.HumanReviewedAt = &now
	res.UpdatedAt = now
	if err := s.repo.UpdateResultHumanAnnotation(ctx, res); err != nil {
		return nil, err
	}

	s.refreshRunSummary(ctx, tenantID, res.RunID)
	s.syncScoresToLangfuseAsync(ctx, res)
	s.enrichResultLinks(res)
	return res, nil
}

func (s *aiEvaluationService) resolveDefaultChatModelID(ctx context.Context) string {
	if s.modelService == nil {
		return ""
	}
	models, err := s.modelService.ListModels(ctx)
	if err != nil {
		return ""
	}
	if picked := types.PickChatModel(models, ""); picked != nil {
		return picked.ID
	}
	return ""
}

func (s *aiEvaluationService) runJudgeOnResult(
	ctx context.Context,
	res *types.AIEvalResult,
	judgeModelID string,
) error {
	judgeModelID = strings.TrimSpace(judgeModelID)
	if judgeModelID == "" {
		judgeModelID = s.resolveDefaultChatModelID(ctx)
	}
	if judgeModelID == "" {
		return errors.New("no chat model available for LLM judge")
	}

	persistCtx := context.WithoutCancel(ctx)
	now := time.Now()
	res.JudgeStatus = types.EvalJudgeStatusRunning
	res.UpdatedAt = now
	if err := s.repo.UpdateResultJudge(
		persistCtx, res.TenantID, res.ID, res.JudgeStatus, res.JudgeResult, now,
	); err != nil {
		logger.Warnf(persistCtx, "[ai_eval] failed to mark judge running for result %s: %v", res.ID, err)
	}

	markFailed := func() {
		failedAt := time.Now()
		res.JudgeStatus = types.EvalJudgeStatusFailed
		res.UpdatedAt = failedAt
		if updateErr := s.repo.UpdateResultJudge(
			persistCtx, res.TenantID, res.ID, res.JudgeStatus, res.JudgeResult, failedAt,
		); updateErr != nil {
			logger.Warnf(persistCtx, "[ai_eval] failed to mark judge failed for result %s: %v", res.ID, updateErr)
		}
	}

	model, err := s.modelService.GetChatModel(ctx, judgeModelID)
	if err != nil {
		markFailed()
		return fmt.Errorf("load judge model %s: %w", judgeModelID, err)
	}
	modelName := judgeModelID
	if info, err := s.modelService.GetModelByID(ctx, judgeModelID); err == nil && info != nil {
		if info.Name != "" {
			modelName = info.Name
		}
	}

	judgeResult, err := EvaluateWithLLMJudge(ctx, model, JudgeInput{
		Query:           res.Query,
		ActualAnswer:    res.ActualAnswer,
		ExpectedAnswer:  res.ExpectedAnswer,
		ExpectedSources: res.ExpectedSources,
		ExpectedTools:   res.ExpectedTools,
		Steps:           res.StepsJSON,
		RuleMetrics:     res.RuleMetrics,
		JudgeModelID:    judgeModelID,
		JudgeModelName:  modelName,
	})
	if err != nil {
		markFailed()
		return err
	}

	completedAt := time.Now()
	res.JudgeStatus = types.EvalJudgeStatusCompleted
	res.JudgeResult = judgeResult
	res.UpdatedAt = completedAt
	if err := s.repo.UpdateResultJudge(
		persistCtx, res.TenantID, res.ID, res.JudgeStatus, res.JudgeResult, completedAt,
	); err != nil {
		logger.Warnf(persistCtx, "[ai_eval] failed to persist judge result for %s: %v", res.ID, err)
		return err
	}
	return nil
}

func (s *aiEvaluationService) refreshRunSummary(ctx context.Context, tenantID uint64, runID string) {
	persistCtx := context.WithoutCancel(ctx)
	results, err := s.repo.ListResultsByRun(persistCtx, tenantID, runID, interfaces.AIEvalResultListQuery{})
	if err != nil {
		logger.Warnf(persistCtx, "[ai_eval] failed to list results for run summary %s: %v", runID, err)
		return
	}
	summary := ComputeRunSummary(results)
	if err := s.repo.UpdateRunSummary(persistCtx, tenantID, runID, summary, time.Now()); err != nil {
		logger.Warnf(persistCtx, "[ai_eval] failed to update run summary %s: %v", runID, err)
	}
}

func isMCPEndpointSession(s *types.Session) bool {
	if s == nil {
		return false
	}
	return s.OwnerAuthSource == types.AuthSourceMCPEndpoint ||
		strings.HasPrefix(s.UserID, types.PrincipalMCPEndpoint+":")
}

func extractMCPEndpointID(s *types.Session) string {
	if s == nil {
		return ""
	}
	prefix := types.PrincipalMCPEndpoint + ":"
	if !strings.HasPrefix(s.UserID, prefix) {
		return ""
	}
	parts := strings.SplitN(s.UserID, ":", 3)
	if len(parts) < 3 {
		return ""
	}
	return strings.TrimSpace(parts[2])
}

func canReadMCPReplay(ctx context.Context) bool {
	return types.TenantRoleFromContext(ctx).HasPermission(types.TenantRoleAdmin) ||
		types.IsSystemAdminFromContext(ctx)
}

func canAccessRun(ctx context.Context, run *types.AIEvalRun) bool {
	if run == nil {
		return false
	}
	switch run.RunType {
	case types.EvalRunTypeMCPCall:
		return canReadMCPReplay(ctx)
	case types.EvalRunTypeWebChat:
		if canReadMCPReplay(ctx) {
			return true
		}
		userID, _ := ctx.Value(types.UserIDContextKey).(string)
		return userID != "" && run.CreatedBy == userID
	default:
		return true
	}
}

func (s *aiEvaluationService) resolveMCPReplayMeta(
	ctx context.Context,
	session *types.Session,
) (endpointID, endpointName, defaultAgentID string) {
	if session == nil {
		return "", "", ""
	}
	endpointID = extractMCPEndpointID(session)
	endpointName = strings.TrimSpace(strings.TrimPrefix(session.Description, "MCP endpoint "))
	if endpointID != "" && s.repo != nil {
		if tenantID, ok := types.TenantIDFromContext(ctx); ok && tenantID > 0 {
			if summary, err := s.repo.GetMCPEndpointSummary(ctx, tenantID, endpointID); err == nil && summary != nil {
				if name := strings.TrimSpace(summary.Name); name != "" {
					endpointName = name
				}
				defaultAgentID = strings.TrimSpace(summary.DefaultAgentID)
			}
		}
	}
	return endpointID, endpointName, defaultAgentID
}

func (s *aiEvaluationService) loadMessagePair(
	ctx context.Context,
	sessionID, messageID string,
) (*types.Message, *types.Message, error) {
	_, userMsg, assistantMsg, err := s.loadMessagePairWithSession(ctx, sessionID, messageID)
	return userMsg, assistantMsg, err
}

func (s *aiEvaluationService) loadMessagePairWithSession(
	ctx context.Context,
	sessionID, messageID string,
) (*types.Session, *types.Message, *types.Message, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	session, err := s.sessionService.GetSessionByID(ctx, tenantID, sessionID)
	if err != nil || session == nil {
		return nil, nil, nil, apperrors.NewNotFoundError("session not found in current workspace")
	}

	if isMCPEndpointSession(session) {
		if !canReadMCPReplay(ctx) {
			return nil, nil, nil, apperrors.NewForbiddenError("仅空间管理员可查看 MCP 问答历史")
		}
		assistantMsg, err := s.repo.GetReplaySessionMessage(ctx, sessionID, messageID)
		if err != nil || assistantMsg == nil {
			return nil, nil, nil, apperrors.NewNotFoundError("message not found")
		}
		if assistantMsg.Role != "assistant" {
			return nil, nil, nil, apperrors.NewBadRequestError("only assistant messages can be evaluated or replayed")
		}
		if msgs, err := s.repo.ListReplaySessionMessages(ctx, sessionID, 0); err == nil {
			for i, m := range msgs {
				if m != nil && m.ID == messageID {
					for j := i - 1; j >= 0; j-- {
						if msgs[j] != nil && msgs[j].Role == "user" {
							return session, msgs[j], assistantMsg, nil
						}
					}
					return session, nil, assistantMsg, nil
				}
			}
		}
		return session, nil, assistantMsg, nil
	}

	assistantMsg, err := s.messageService.GetMessage(ctx, sessionID, messageID)
	if err != nil || assistantMsg == nil {
		return nil, nil, nil, fmt.Errorf("message not found")
	}
	if assistantMsg.Role != "assistant" {
		return nil, nil, nil, errors.New("only assistant messages can be evaluated or replayed")
	}
	// Resolve in chronological session order first so user/assistant messages with
	// identical timestamps are paired accurately instead of falling back to an earlier turn.
	if msgs, err := s.messageService.GetMessagesBySession(ctx, sessionID, 1, -1); err == nil {
		for i, m := range msgs {
			if m != nil && m.ID == messageID {
				for j := i - 1; j >= 0; j-- {
					if msgs[j] != nil && msgs[j].Role == "user" {
						return session, msgs[j], assistantMsg, nil
					}
				}
				return session, nil, assistantMsg, nil
			}
		}
	}
	if !assistantMsg.CreatedAt.IsZero() {
		recent, err := s.messageService.GetMessagesBySessionBeforeTime(
			ctx, sessionID, assistantMsg.CreatedAt, 20,
		)
		if err == nil {
			for i := len(recent) - 1; i >= 0; i-- {
				if recent[i] != nil && recent[i].Role == "user" {
					return session, recent[i], assistantMsg, nil
				}
			}
		}
	}
	return session, nil, assistantMsg, nil
}

func (s *aiEvaluationService) enrichResultLinks(res *types.AIEvalResult) {
	if res == nil {
		return
	}
	if res.TraceID != "" {
		res.LangfuseTraceURL = langfuse.GetManager().TraceURL(res.TraceID)
	}
	if len(res.RawSpansJSON) == 0 {
		res.RawSpansJSON = types.EvalRawJSON("[]")
	}
	if res.StepsJSON == nil {
		res.StepsJSON = types.EvalStepSlice{}
	}
	if res.HumanAttributionTags == nil {
		res.HumanAttributionTags = types.EvalStringSlice{}
	}
	// Ensure nested raw JSON is valid JSON for frontend serialization.
	if !json.Valid(res.RawSpansJSON) {
		res.RawSpansJSON = types.EvalRawJSON("[]")
	}
}
