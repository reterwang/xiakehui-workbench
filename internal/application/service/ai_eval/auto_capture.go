package ai_eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	defaultAutoCaptureQueueSize     = 256
	defaultAutoCaptureWorkers       = 2
	defaultAutoCaptureRetentionDays = 90
	defaultAutoCaptureTaskTimeout   = 15 * time.Second
	defaultPurgeBatchSize           = 200
)

// AutoCaptureEnabledFromEnv reports whether live Web/MCP evaluation capture is enabled.
// It defaults to true unless explicitly disabled via WEKNORA_EVAL_AUTO_CAPTURE.
func AutoCaptureEnabledFromEnv() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("WEKNORA_EVAL_AUTO_CAPTURE")))
	switch v {
	case "0", "false", "no", "off":
		return false
	default:
		return true
	}
}

// AutoCaptureRetentionDaysFromEnv returns how many days auto-captured runs are kept.
// Defaults to 90 days (3 months). Setting 0 disables automatic purging.
func AutoCaptureRetentionDaysFromEnv() int {
	raw := strings.TrimSpace(os.Getenv("WEKNORA_EVAL_AUTO_CAPTURE_RETENTION_DAYS"))
	if raw == "" {
		return defaultAutoCaptureRetentionDays
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		logger.Warnf(
			context.Background(),
			"[ai_eval] invalid WEKNORA_EVAL_AUTO_CAPTURE_RETENTION_DAYS=%q, falling back to %d",
			raw, defaultAutoCaptureRetentionDays,
		)
		return defaultAutoCaptureRetentionDays
	}
	return n
}

func (s *aiEvaluationService) initAutoCapture() {
	s.autoCaptureEnabled = AutoCaptureEnabledFromEnv()
	if !s.autoCaptureEnabled || s.repo == nil {
		return
	}
	s.captureCh = make(chan interfaces.AIEvalCaptureRequest, defaultAutoCaptureQueueSize)
	for i := 0; i < defaultAutoCaptureWorkers; i++ {
		s.captureWg.Add(1)
		go s.runAutoCaptureWorker()
	}
}

// AutoCaptureEnabled reports whether background auto-capture is active.
func (s *aiEvaluationService) AutoCaptureEnabled() bool {
	return s != nil && s.autoCaptureEnabled && s.repo != nil
}

// EnqueueAutoCapture queues one completed Web chat turn or MCP tool call without
// blocking the caller. Items dropped under backpressure are logged as warnings.
func (s *aiEvaluationService) EnqueueAutoCapture(req interfaces.AIEvalCaptureRequest) {
	if !s.AutoCaptureEnabled() {
		return
	}
	if req.TenantID == 0 || !types.IsAutoCapturedEvalRunType(req.RunType) {
		return
	}
	s.captureMu.RLock()
	defer s.captureMu.RUnlock()
	if s.captureClosed || s.captureCh == nil {
		return
	}
	select {
	case s.captureCh <- req:
	default:
		logger.Warnf(
			context.Background(),
			"[ai_eval] auto-capture queue full, dropping %s session=%s msg=%s",
			req.RunType, req.SourceSessionID, req.SourceMessageID,
		)
	}
}

// StopAutoCapture stops accepting new captures and waits up to timeout for queued
// items to finish persisting. Calling it more than once is a no-op.
func (s *aiEvaluationService) StopAutoCapture(timeout time.Duration) {
	if s == nil {
		return
	}
	s.captureStopOnce.Do(func() {
		s.captureMu.Lock()
		s.captureClosed = true
		ch := s.captureCh
		s.captureMu.Unlock()
		if ch == nil {
			return
		}
		close(ch)
		if timeout <= 0 {
			s.captureWg.Wait()
			return
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			s.captureWg.Wait()
		}()
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
			logger.Warnf(context.Background(), "[ai_eval] timed out draining auto-capture queue after %s", timeout)
		}
	})
}

func (s *aiEvaluationService) runAutoCaptureWorker() {
	defer s.captureWg.Done()
	for req := range s.captureCh {
		func() {
			defer func() {
				if r := recover(); r != nil {
					logger.Errorf(context.Background(), "[ai_eval] auto-capture worker panicked: %v", r)
				}
			}()
			ctx, cancel := context.WithTimeout(context.Background(), defaultAutoCaptureTaskTimeout)
			defer cancel()
			if err := s.recordCapturedTurn(ctx, req); err != nil {
				logger.Warnf(
					ctx,
					"[ai_eval] auto-capture persist failed type=%s tenant=%d session=%s msg=%s: %v",
					req.RunType, req.TenantID, req.SourceSessionID, req.SourceMessageID, err,
				)
			}
		}()
	}
}

func (s *aiEvaluationService) getSessionLock(tenantID uint64, runType, sessionID string) *sync.Mutex {
	key := fmt.Sprintf("%d:%s:%s", tenantID, runType, sessionID)
	mu, _ := s.sessionLocks.LoadOrStore(key, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

func (s *aiEvaluationService) recordCapturedTurn(ctx context.Context, req interfaces.AIEvalCaptureRequest) error {
	if s.repo == nil {
		return errors.New("evaluation repository is nil")
	}
	if req.TenantID == 0 || !types.IsAutoCapturedEvalRunType(req.RunType) {
		return nil
	}

	now := time.Now()
	startedAt := req.StartedAt
	if startedAt.IsZero() {
		startedAt = now
	}
	finishedAt := req.FinishedAt
	if finishedAt.IsZero() || finishedAt.Before(startedAt) {
		finishedAt = now
	}
	durationMs := req.DurationMs
	if durationMs <= 0 {
		durationMs = finishedAt.Sub(startedAt).Milliseconds()
	}

	var rawSpans []langfuse.RecordedSpan
	if len(req.RawSpansJSON) > 0 {
		if err := json.Unmarshal(req.RawSpansJSON, &rawSpans); err != nil {
			logger.Warnf(ctx, "[ai_eval] failed to decode captured spans trace=%s: %v", req.TraceID, err)
			rawSpans = nil
		}
	}

	steps := NormalizeTraceSpans(rawSpans, req.Query, req.ActualAnswer, req.AgentSnapshot)
	if len(req.Metadata) > 0 && len(steps) > 0 {
		inputMap, ok := steps[0].Input.(map[string]interface{})
		if !ok || inputMap == nil {
			inputMap = map[string]interface{}{"query": req.Query}
		}
		for k, v := range req.Metadata {
			if v != nil && v != "" {
				inputMap[k] = v
			}
		}
		steps[0].Input = inputMap
	}

	ruleMetrics := ComputeRuleMetrics(steps, rawSpans, durationMs, nil, nil, "", req.ActualAnswer)
	tokenUsage := req.TokenUsage
	if (tokenUsage == nil || tokenUsage.TotalTokens == 0) && ruleMetrics.TotalTokens > 0 {
		tokenUsage = &types.TokenUsage{
			PromptTokens:     ruleMetrics.PromptTokens,
			CompletionTokens: ruleMetrics.CompletionTokens,
			TotalTokens:      ruleMetrics.TotalTokens,
			CachedTokens:     ruleMetrics.CachedTokens,
			CacheReadTokens:  ruleMetrics.CachedTokens,
		}
	}

	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = types.EvalRunStatusCompleted
	}

	sessionID := strings.TrimSpace(req.SourceSessionID)
	var unlock func()
	if sessionID != "" {
		mu := s.getSessionLock(req.TenantID, req.RunType, sessionID)
		mu.Lock()
		unlock = mu.Unlock
	}
	if unlock != nil {
		defer unlock()
	}

	var (
		run *types.AIEvalRun
		err error
	)
	if sessionID != "" {
		run, err = s.repo.FindAutoCaptureRunBySession(ctx, req.TenantID, req.RunType, sessionID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}
	if run == nil {
		runName := strings.TrimSpace(req.RunName)
		if runName == "" {
			prefix := "Web 会话："
			if req.RunType == types.EvalRunTypeMCPCall {
				prefix = "MCP 调用："
			}
			runName = prefix + langfuse.TruncateRunes(req.Query, 40)
		}
		run = &types.AIEvalRun{
			ID:              uuid.NewString(),
			TenantID:        req.TenantID,
			RunType:         req.RunType,
			Name:            runName,
			SourceSessionID: sessionID,
			AgentID:         strings.TrimSpace(req.AgentID),
			AgentSnapshot:   req.AgentSnapshot,
			JudgeEnabled:    false,
			Status:          status,
			CreatedBy:       strings.TrimSpace(req.CreatedBy),
			StartedAt:       &startedAt,
			FinishedAt:      &finishedAt,
			CreatedAt:       startedAt,
			UpdatedAt:       finishedAt,
		}
		if createErr := s.repo.CreateRun(ctx, run); createErr != nil {
			if sessionID != "" {
				// Another replica may have inserted the session run concurrently.
				existing, findErr := s.repo.FindAutoCaptureRunBySession(ctx, req.TenantID, req.RunType, sessionID)
				if findErr == nil && existing != nil {
					run = existing
				} else {
					return createErr
				}
			} else {
				return createErr
			}
		}
	}

	msgID := strings.TrimSpace(req.SourceMessageID)
	if msgID != "" {
		exists, existsErr := s.repo.ExistsResultBySourceMessage(ctx, req.TenantID, run.ID, msgID)
		if existsErr != nil {
			return existsErr
		}
		if exists {
			return nil
		}
	}

	seqNo, err := s.repo.NextResultSeqNo(ctx, req.TenantID, run.ID)
	if err != nil {
		return err
	}

	rawJSON := req.RawSpansJSON
	if len(rawJSON) == 0 || !json.Valid(rawJSON) {
		rawJSON = []byte("[]")
	}

	res := &types.AIEvalResult{
		ID:                uuid.NewString(),
		TenantID:          req.TenantID,
		RunID:             run.ID,
		SeqNo:             seqNo,
		Query:             req.Query,
		ActualAnswer:      req.ActualAnswer,
		Status:            status,
		ErrorMessage:      strings.TrimSpace(req.ErrorMessage),
		TraceID:           strings.TrimSpace(req.TraceID),
		TraceCompleteness: types.EvalTraceCompletenessFull,
		SourceSessionID:   sessionID,
		SourceMessageID:   msgID,
		DurationMs:        durationMs,
		TTFTMs:            req.TTFTMs,
		TokenUsage:        tokenUsage,
		StepsJSON:         steps,
		RawSpansJSON:      types.EvalRawJSON(rawJSON),
		RuleMetrics:       ruleMetrics,
		JudgeStatus:       types.EvalJudgeStatusNone,
		CreatedAt:         startedAt,
		UpdatedAt:         finishedAt,
	}
	if err := s.repo.CreateResult(ctx, res); err != nil {
		return err
	}

	allResults, err := s.repo.ListResultsByRun(ctx, req.TenantID, run.ID, interfaces.AIEvalResultListQuery{})
	if err != nil {
		return err
	}
	completedCount, failedCount := 0, 0
	for _, item := range allResults {
		if item == nil {
			continue
		}
		if item.Status == types.EvalRunStatusFailed || item.Status == types.EvalRunStatusCancelled {
			failedCount++
		} else {
			completedCount++
		}
	}
	run.TotalCases = len(allResults)
	run.CompletedCases = completedCount
	run.FailedCases = failedCount
	run.SummaryMetrics = ComputeRunSummary(allResults)
	if completedCount > 0 {
		run.Status = types.EvalRunStatusCompleted
	} else {
		run.Status = status
	}
	if trimmedName := strings.TrimSpace(req.RunName); trimmedName != "" &&
		(strings.TrimSpace(run.Name) == "" || len(allResults) == 1 || strings.HasPrefix(run.Name, "Web 会话：") && !strings.HasPrefix(trimmedName, "Web 会话：")) {
		run.Name = trimmedName
	}
	run.FinishedAt = &finishedAt
	run.UpdatedAt = finishedAt
	return s.repo.UpdateRun(ctx, run)
}

// PurgeExpiredAutoCaptures physically deletes auto-captured runs (and their results)
// whose last update predates cutoff, in bounded batches. Manual runs are never touched.
func (s *aiEvaluationService) PurgeExpiredAutoCaptures(ctx context.Context, cutoff time.Time) (int64, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		deleted, err := s.repo.PurgeExpiredAutoCaptureRuns(ctx, cutoff, defaultPurgeBatchSize)
		total += deleted
		if err != nil {
			return total, err
		}
		if deleted < defaultPurgeBatchSize {
			return total, nil
		}
	}
}
