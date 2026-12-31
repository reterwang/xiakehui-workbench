package ai_eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

type singleCaseExecParams struct {
	Run              *types.AIEvalRun
	CaseID           string
	SeqNo            int
	Agent            *types.CustomAgent
	Snapshot         *types.EvalAgentSnapshot
	Query            string
	ExpectedAnswer   string
	ExpectedSources  []string
	ExpectedTools    []string
	ModelID          string
	KnowledgeBaseIDs []string
	WebSearchEnabled *bool
	JudgeEnabled     bool
	JudgeModelID     string
	SourceSessionID  string
	SourceMessageID  string
	OnEvent          func(types.EvalStreamEvent)
}

func (s *aiEvaluationService) resolveAgentAndSnapshot(
	ctx context.Context,
	agentID string,
	overrideModelID string,
	overrideKBIDs []string,
	overrideWebSearch *bool,
) (*types.CustomAgent, *types.EvalAgentSnapshot, error) {
	if strings.TrimSpace(agentID) == "" {
		return nil, nil, errors.New("agent_id is required")
	}
	base, err := s.agentService.GetAgentByID(ctx, agentID)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load agent %s: %w", agentID, err)
	}
	if base == nil {
		return nil, nil, fmt.Errorf("agent %s not found", agentID)
	}

	// Deep copy via JSON so overrides never mutate cached/shared agent structs.
	raw, err := json.Marshal(base)
	if err != nil {
		return nil, nil, err
	}
	var copyAgent types.CustomAgent
	if err := json.Unmarshal(raw, &copyAgent); err != nil {
		return nil, nil, err
	}
	copyAgent.EnsureDefaults()

	if strings.TrimSpace(overrideModelID) != "" {
		copyAgent.Config.ModelID = strings.TrimSpace(overrideModelID)
	} else if strings.TrimSpace(copyAgent.Config.ModelID) == "" {
		if defaultModelID := s.resolveDefaultChatModelID(ctx); defaultModelID != "" {
			copyAgent.Config.ModelID = defaultModelID
		}
	}
	if len(overrideKBIDs) > 0 {
		copyAgent.Config.KnowledgeBases = overrideKBIDs
		copyAgent.Config.KBSelectionMode = "selected"
	}
	if overrideWebSearch != nil {
		copyAgent.Config.WebSearchEnabled = *overrideWebSearch
	}

	snapshot := &types.EvalAgentSnapshot{
		AgentID:          copyAgent.ID,
		Name:             copyAgent.Name,
		AgentMode:        copyAgent.Config.AgentMode,
		ModelID:          copyAgent.Config.ModelID,
		RerankModelID:    copyAgent.Config.RerankModelID,
		KnowledgeBaseIDs: copyAgent.Config.KnowledgeBases,
		Temperature:      copyAgent.Config.Temperature,
		MaxIterations:    copyAgent.Config.MaxIterations,
		WebSearchEnabled: copyAgent.Config.WebSearchEnabled,
	}
	return &copyAgent, snapshot, nil
}

func (s *aiEvaluationService) executeSingleCase(
	ctx context.Context,
	p singleCaseExecParams,
) (*types.AIEvalResult, error) {
	tenantID := types.MustTenantIDFromContext(ctx)
	userID, _ := ctx.Value(types.UserIDContextKey).(string)
	now := time.Now()

	emit := func(evt types.EvalStreamEvent) {
		if p.OnEvent != nil {
			p.OnEvent(evt)
		}
	}

	res := &types.AIEvalResult{
		ID:                uuid.NewString(),
		TenantID:          tenantID,
		RunID:             p.Run.ID,
		CaseID:            p.CaseID,
		SeqNo:             p.SeqNo,
		Query:             p.Query,
		ExpectedAnswer:    p.ExpectedAnswer,
		ExpectedSources:   p.ExpectedSources,
		ExpectedTools:     p.ExpectedTools,
		Status:            types.EvalRunStatusRunning,
		TraceCompleteness: types.EvalTraceCompletenessFull,
		SourceSessionID:   p.SourceSessionID,
		SourceMessageID:   p.SourceMessageID,
		JudgeStatus:       types.EvalJudgeStatusNone,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if p.Run.RunType == types.EvalRunTypeBatch {
		if _, err := s.repo.GetRun(context.WithoutCancel(ctx), tenantID, p.Run.ID); err != nil {
			return nil, fmt.Errorf("evaluation run no longer exists: %w", err)
		}
	}
	if err := s.repo.CreateResult(ctx, res); err != nil {
		return nil, fmt.Errorf("create eval result: %w", err)
	}

	emit(types.EvalStreamEvent{
		Type:    "started",
		Message: "开始执行测评",
		Data:    map[string]interface{}{"result_id": res.ID, "run_id": p.Run.ID},
	})

	// Create an isolated evaluation session (hidden from ordinary chat listings).
	sessionTitle := "ai-eval: " + langfuse.TruncateRunes(p.Query, 48)
	evalSession, err := s.sessionService.CreateSession(ctx, &types.Session{
		ID:       uuid.NewString(),
		TenantID: tenantID,
		UserID:   userID,
		Kind:     types.SessionKindEvaluation,
		Title:    sessionTitle,
	})
	if err != nil {
		return s.failResult(ctx, res, fmt.Errorf("create evaluation session: %w", err), emit)
	}

	userMsg, err := s.messageService.CreateMessage(ctx, &types.Message{
		ID:          uuid.NewString(),
		SessionID:   evalSession.ID,
		Role:        "user",
		Content:     p.Query,
		IsCompleted: true,
		Channel:     "evaluation",
		AgentID:     p.Agent.ID,
		CreatedAt:   now,
	})
	if err != nil {
		return s.failResult(ctx, res, fmt.Errorf("create evaluation user message: %w", err), emit)
	}

	assistantMsg, err := s.messageService.CreateMessage(ctx, &types.Message{
		ID:          uuid.NewString(),
		SessionID:   evalSession.ID,
		Role:        "assistant",
		Content:     "",
		IsCompleted: false,
		Channel:     "evaluation",
		AgentID:     p.Agent.ID,
		ModelID:     p.Agent.Config.ModelID,
		CreatedAt:   now,
	})
	if err != nil {
		return s.failResult(ctx, res, fmt.Errorf("create evaluation assistant message: %w", err), emit)
	}

	// Attach side-channel TraceRecorder so all existing langfuse spans are captured
	// even when Langfuse itself is disabled.
	recorder := langfuse.NewTraceRecorder(func(span langfuse.RecordedSpan) {
		if p.OnEvent != nil {
			p.OnEvent(types.EvalStreamEvent{
				Type: "span",
				Data: span,
			})
		}
	})
	defer recorder.Close()
	execCtx := langfuse.WithTraceRecorder(ctx, recorder)
	execCtx, rootTrace := langfuse.GetManager().StartTrace(execCtx, langfuse.TraceOptions{
		Name:      "ai-eval.run",
		UserID:    userID,
		SessionID: evalSession.ID,
		Input: map[string]interface{}{
			"query": p.Query,
			"agent": p.Snapshot,
		},
		Metadata: map[string]interface{}{
			"eval_run_id":    p.Run.ID,
			"eval_result_id": res.ID,
			"eval_case_id":   p.CaseID,
			"agent_mode":     p.Agent.Config.AgentMode,
		},
		Tags: []string{"ai-eval", p.Run.RunType},
	})
	res.TraceID = rootTrace.ID

	// Dedicated EventBus collects streamed final answer and measures TTFT.
	bus := event.NewEventBus()
	startedAt := time.Now()
	var (
		mu        sync.Mutex
		answerBuf strings.Builder
		ttftMs    int64
		streamErr string
	)
	bus.On(event.EventAgentFinalAnswer, func(_ context.Context, evt event.Event) error {
		data, ok := evt.Data.(event.AgentFinalAnswerData)
		if !ok {
			return nil
		}
		mu.Lock()
		if data.Content != "" {
			if ttftMs == 0 {
				ttftMs = time.Since(startedAt).Milliseconds()
			}
			if data.Replace {
				answerBuf.Reset()
			}
			answerBuf.WriteString(data.Content)
		}
		mu.Unlock()
		if data.Content != "" {
			emit(types.EvalStreamEvent{
				Type: "answer_chunk",
				Data: map[string]interface{}{"content": data.Content, "done": data.Done, "replace": data.Replace},
			})
		}
		return nil
	})
	bus.On(event.EventError, func(_ context.Context, evt event.Event) error {
		if data, ok := evt.Data.(event.ErrorData); ok && data.Error != "" {
			mu.Lock()
			streamErr = data.Error
			mu.Unlock()
		}
		return nil
	})

	summaryModelID := strings.TrimSpace(p.ModelID)
	if summaryModelID == "" {
		summaryModelID = strings.TrimSpace(p.Agent.Config.ModelID)
	}

	qaReq := &types.QARequest{
		Session:            evalSession,
		Query:              p.Query,
		AssistantMessageID: assistantMsg.ID,
		UserMessageID:      userMsg.ID,
		CustomAgent:        p.Agent,
		SummaryModelID:     summaryModelID,
		KnowledgeBaseIDs:   p.KnowledgeBaseIDs,
		WebSearchEnabled:   p.Agent.Config.WebSearchEnabled,
		Mode:               types.RunModeUnattended,
		Suspendable:        false,
	}

	var runErr error
	if p.Agent.IsAgentMode() {
		runErr = s.sessionService.AgentQA(execCtx, qaReq, bus)
	} else {
		runErr = s.sessionService.KnowledgeQA(execCtx, qaReq, bus)
	}

	durationMs := time.Since(startedAt).Milliseconds()
	mu.Lock()
	actualAnswer := answerBuf.String()
	capturedTTFT := ttftMs
	capturedStreamErr := streamErr
	mu.Unlock()

	// Fallback to persisted assistant message content if stream chunks were empty.
	if stored, err := s.messageService.GetMessage(ctx, evalSession.ID, assistantMsg.ID); err == nil && stored != nil {
		if strings.TrimSpace(actualAnswer) == "" && strings.TrimSpace(stored.Content) != "" {
			actualAnswer = stored.Content
		}
		needTokens := res.TokenUsage == nil || res.TokenUsage.TotalTokens == 0
		if needTokens && stored.Usage != nil && stored.Usage.TotalTokens > 0 {
			res.TokenUsage = stored.Usage
		}
	}

	finishMeta := map[string]interface{}{
		"duration_ms": durationMs,
		"ttft_ms":     capturedTTFT,
	}
	if runErr != nil {
		finishMeta["error"] = runErr.Error()
	} else if capturedStreamErr != "" {
		finishMeta["stream_error"] = capturedStreamErr
	}
	rootTrace.Finish(actualAnswer, finishMeta)

	rawSpans := recorder.Spans()
	steps := NormalizeTraceSpans(rawSpans, p.Query, actualAnswer, p.Snapshot)
	ruleMetrics := ComputeRuleMetrics(
		steps, rawSpans, durationMs,
		p.ExpectedSources, p.ExpectedTools, p.ExpectedAnswer, actualAnswer,
	)

	res.ActualAnswer = actualAnswer
	res.DurationMs = durationMs
	res.TTFTMs = capturedTTFT
	res.StepsJSON = steps
	if rawJSON, err := json.Marshal(rawSpans); err == nil {
		res.RawSpansJSON = rawJSON
	}
	res.RuleMetrics = ruleMetrics
	if (res.TokenUsage == nil || res.TokenUsage.TotalTokens == 0) && ruleMetrics.TotalTokens > 0 {
		res.TokenUsage = &types.TokenUsage{
			PromptTokens:     ruleMetrics.PromptTokens,
			CompletionTokens: ruleMetrics.CompletionTokens,
			TotalTokens:      ruleMetrics.TotalTokens,
			CachedTokens:     ruleMetrics.CachedTokens,
			CacheReadTokens:  ruleMetrics.CachedTokens,
		}
	}
	persistCtx := context.WithoutCancel(ctx)
	if ctx.Err() != nil {
		res.Status = types.EvalRunStatusCancelled
		res.ErrorMessage = "cancelled"
	} else if runErr != nil {
		res.Status = types.EvalRunStatusFailed
		res.ErrorMessage = runErr.Error()
	} else if capturedStreamErr != "" && strings.TrimSpace(actualAnswer) == "" {
		res.Status = types.EvalRunStatusFailed
		res.ErrorMessage = capturedStreamErr
	} else {
		res.Status = types.EvalRunStatusCompleted
	}
	res.UpdatedAt = time.Now()
	if err := s.repo.UpdateResultExecution(persistCtx, res); err != nil {
		return res, err
	}

	emit(types.EvalStreamEvent{
		Type: "metrics",
		Data: map[string]interface{}{"steps": steps, "rule_metrics": ruleMetrics},
	})

	// Optional LLM-as-a-Judge step evaluation.
	if p.JudgeEnabled && res.Status == types.EvalRunStatusCompleted {
		judgeModelID := strings.TrimSpace(p.JudgeModelID)
		if judgeModelID == "" {
			judgeModelID = s.resolveDefaultChatModelID(ctx)
		}
		if judgeModelID == "" {
			judgeModelID = p.Agent.Config.ModelID
		}
		if err := s.runJudgeOnResult(ctx, res, judgeModelID); err != nil {
			logger.Warnf(ctx, "[ai_eval] judge failed for result %s: %v", res.ID, err)
			emit(types.EvalStreamEvent{
				Type:    "judge",
				Message: "AI 裁判评析失败: " + err.Error(),
				Data:    map[string]interface{}{"judge_status": res.JudgeStatus, "error": err.Error()},
			})
		} else {
			emit(types.EvalStreamEvent{
				Type: "judge",
				Data: map[string]interface{}{"judge_status": res.JudgeStatus, "judge_result": res.JudgeResult},
			})
		}
	}

	s.syncScoresToLangfuseAsync(ctx, res)
	s.enrichResultLinks(res)
	emit(types.EvalStreamEvent{
		Type: "complete",
		Data: res,
	})
	return res, runErr
}

func (s *aiEvaluationService) failResult(
	ctx context.Context,
	res *types.AIEvalResult,
	err error,
	emit func(types.EvalStreamEvent),
) (*types.AIEvalResult, error) {
	persistCtx := context.WithoutCancel(ctx)
	if ctx.Err() != nil {
		res.Status = types.EvalRunStatusCancelled
		res.ErrorMessage = "cancelled"
	} else {
		res.Status = types.EvalRunStatusFailed
		res.ErrorMessage = err.Error()
	}
	res.UpdatedAt = time.Now()
	if updateErr := s.repo.UpdateResultExecution(persistCtx, res); updateErr != nil {
		logger.Warnf(persistCtx, "[ai_eval] failed to persist failed result %s: %v", res.ID, updateErr)
	}
	if emit != nil {
		emit(types.EvalStreamEvent{Type: "error", Message: res.ErrorMessage})
	}
	return res, err
}

func (s *aiEvaluationService) startBatchWorker(
	parentCtx context.Context,
	run *types.AIEvalRun,
	cases []*types.AIEvalCase,
	agent *types.CustomAgent,
	snapshot *types.EvalAgentSnapshot,
	req interfaces.AIEvalBatchRunRequest,
) {
	baseCtx := logger.CloneContextWithoutTrace(parentCtx)
	runCtx, cancel := context.WithCancel(baseCtx)
	runID := run.ID
	tenantID := run.TenantID
	runTemplate := *run
	handle := &activeRunHandle{
		tenantID: tenantID,
		cancel:   cancel,
		done:     make(chan struct{}),
	}
	s.mu.Lock()
	s.cancels[runID] = handle
	s.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			s.mu.Lock()
			if cur, ok := s.cancels[runID]; ok && cur == handle {
				delete(s.cancels, runID)
			}
			s.mu.Unlock()
			close(handle.done)
		}()

		concurrency := req.Concurrency
		if concurrency <= 0 {
			concurrency = 3
		}
		if concurrency > 5 {
			concurrency = 5
		}

		now := time.Now()
		state := runTemplate
		state.Status = types.EvalRunStatusRunning
		state.StartedAt = &now
		state.UpdatedAt = now
		initCopy := state
		if updated, err := s.repo.UpdateRunProgressIfActive(baseCtx, &initCopy); err != nil || !updated {
			return
		}

		var (
			mu        sync.Mutex
			completed int
			failed    int
		)
		g, gCtx := errgroup.WithContext(runCtx)
		g.SetLimit(concurrency)

		for idx, c := range cases {
			c := c
			seqNo := idx + 1
			g.Go(func() error {
				if gCtx.Err() != nil {
					return nil
				}
				// Deep copy agent and run snapshot per goroutine to avoid concurrent reads/writes.
				var agentCopy types.CustomAgent
				var cloneErr error
				raw, marshalErr := json.Marshal(agent)
				if marshalErr != nil {
					cloneErr = fmt.Errorf("marshal agent snapshot: %w", marshalErr)
				} else if unmarshalErr := json.Unmarshal(raw, &agentCopy); unmarshalErr != nil {
					cloneErr = fmt.Errorf("unmarshal agent snapshot: %w", unmarshalErr)
				}
				runSnap := runTemplate

				var execErr error
				if cloneErr != nil {
					execErr = cloneErr
					failedAt := time.Now()
					failedRes := &types.AIEvalResult{
						ID:                uuid.NewString(),
						TenantID:          tenantID,
						RunID:             runSnap.ID,
						CaseID:            c.ID,
						SeqNo:             seqNo,
						Query:             c.Query,
						ExpectedAnswer:    c.ExpectedAnswer,
						ExpectedSources:   c.ExpectedSources,
						ExpectedTools:     c.ExpectedTools,
						Status:            types.EvalRunStatusFailed,
						ErrorMessage:      cloneErr.Error(),
						TraceCompleteness: types.EvalTraceCompletenessFull,
						SourceSessionID:   c.SourceSessionID,
						SourceMessageID:   c.SourceMessageID,
						JudgeStatus:       types.EvalJudgeStatusNone,
						CreatedAt:         failedAt,
						UpdatedAt:         failedAt,
					}
					if createErr := s.repo.CreateResult(baseCtx, failedRes); createErr != nil {
						logger.Warnf(baseCtx, "[ai_eval] failed to record clone error for case %s: %v", c.ID, createErr)
					}
				} else {
					_, execErr = s.executeSingleCase(gCtx, singleCaseExecParams{
						Run:              &runSnap,
						CaseID:           c.ID,
						SeqNo:            seqNo,
						Agent:            &agentCopy,
						Snapshot:         snapshot,
						Query:            c.Query,
						ExpectedAnswer:   c.ExpectedAnswer,
						ExpectedSources:  c.ExpectedSources,
						ExpectedTools:    c.ExpectedTools,
						ModelID:          req.ModelID,
						KnowledgeBaseIDs: req.KnowledgeBaseIDs,
						WebSearchEnabled: req.WebSearchEnabled,
						JudgeEnabled:     req.JudgeEnabled,
						JudgeModelID:     req.JudgeModelID,
						SourceSessionID:  c.SourceSessionID,
						SourceMessageID:  c.SourceMessageID,
					})
				}

				var summary *types.EvalRunSummary
				results, err := s.repo.ListResultsByRun(
					baseCtx, tenantID, runID, interfaces.AIEvalResultListQuery{},
				)
				if err == nil {
					summary = ComputeRunSummary(results)
				}

				mu.Lock()
				if execErr != nil {
					failed++
				} else {
					completed++
				}
				state.CompletedCases = completed
				state.FailedCases = failed
				if summary != nil {
					state.SummaryMetrics = summary
				}
				state.UpdatedAt = time.Now()
				progressCopy := state
				mu.Unlock()

				_, _ = s.repo.UpdateRunProgressIfActive(baseCtx, &progressCopy)
				return nil
			})
		}

		_ = g.Wait()

		finishTime := time.Now()
		var finalSummary *types.EvalRunSummary
		results, err := s.repo.ListResultsByRun(
			baseCtx, tenantID, runID, interfaces.AIEvalResultListQuery{},
		)
		if err == nil {
			finalSummary = ComputeRunSummary(results)
		}

		mu.Lock()
		state.FinishedAt = &finishTime
		state.UpdatedAt = finishTime
		if runCtx.Err() != nil {
			state.Status = types.EvalRunStatusCancelled
		} else if failed > 0 && completed == 0 {
			state.Status = types.EvalRunStatusFailed
		} else {
			state.Status = types.EvalRunStatusCompleted
		}
		if finalSummary != nil {
			state.SummaryMetrics = finalSummary
		}
		finalCopy := state
		mu.Unlock()

		_, _ = s.repo.UpdateRunProgressIfActive(baseCtx, &finalCopy)
	}()
}

func (s *aiEvaluationService) syncScoresToLangfuseAsync(ctx context.Context, res *types.AIEvalResult) {
	mgr := langfuse.GetManager()
	if !mgr.Enabled() || strings.TrimSpace(res.TraceID) == "" {
		return
	}
	baseCtx := logger.CloneContextWithoutTrace(ctx)
	traceID := res.TraceID
	resultID := res.ID
	tenantID := res.TenantID

	var scores []langfuse.ScoreRequest
	if res.JudgeResult != nil && res.JudgeResult.OverallScore > 0 {
		scores = append(scores, langfuse.ScoreRequest{
			TraceID: traceID,
			Name:    "ai_eval.judge_overall",
			Value:   res.JudgeResult.OverallScore,
			Comment: langfuse.TruncateRunes(res.JudgeResult.Summary, 500),
		})
		for _, se := range res.JudgeResult.StepEvaluations {
			scores = append(scores, langfuse.ScoreRequest{
				TraceID: traceID,
				Name:    "ai_eval.judge_" + se.Dimension,
				Value:   se.Score,
				Comment: langfuse.TruncateRunes(se.Reason, 500),
			})
		}
	}
	if res.HumanScore != nil {
		comment := res.HumanNote
		if len(res.HumanAttributionTags) > 0 {
			comment = "[" + strings.Join(res.HumanAttributionTags, ", ") + "] " + comment
		}
		scores = append(scores, langfuse.ScoreRequest{
			TraceID: traceID,
			Name:    "ai_eval.human_score",
			Value:   *res.HumanScore,
			Comment: langfuse.TruncateRunes(comment, 500),
		})
	}
	if res.HumanVerdict != "" {
		scores = append(scores, langfuse.ScoreRequest{
			TraceID:     traceID,
			Name:        "ai_eval.human_verdict",
			DataType:    "CATEGORICAL",
			StringValue: res.HumanVerdict,
			Comment:     langfuse.TruncateRunes(res.HumanNote, 500),
		})
	}
	if len(scores) == 0 {
		return
	}

	sem := s.langfuseSyncSem
	if sem == nil {
		sem = defaultLangfuseSem
	}
	go func() {
		syncCtx, cancel := context.WithTimeout(baseCtx, defaultLangfuseSyncTimeout)
		defer cancel()

		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		case <-syncCtx.Done():
			logger.Warnf(
				baseCtx,
				"[ai_eval] langfuse score sync skipped due to concurrency limit timeout (trace=%s)",
				traceID,
			)
			return
		}

		syncedAny := false
		for _, sc := range scores {
			if err := mgr.CreateScore(syncCtx, sc); err != nil {
				logger.Warnf(
					syncCtx,
					"[ai_eval] sync score %s to langfuse failed (trace=%s): %v",
					sc.Name, traceID, err,
				)
				continue
			}
			syncedAny = true
		}
		if syncedAny {
			now := time.Now()
			if err := s.repo.UpdateResultLangfuseSyncedAt(
				context.WithoutCancel(syncCtx), tenantID, resultID, now,
			); err != nil {
				logger.Warnf(
					baseCtx,
					"[ai_eval] failed to persist langfuse_synced_at for result %s: %v",
					resultID, err,
				)
			}
		}
	}()
}

var defaultLangfuseSem = make(chan struct{}, defaultLangfuseSyncConcurrency)
