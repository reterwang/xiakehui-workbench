package ai_eval

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	evalPurgeInterval     = 24 * time.Hour
	evalPurgeStartupDelay = 10 * time.Minute
	evalPurgeTimeout      = 2 * time.Minute
)

// AIEvalRetentionRunner periodically removes auto-captured Web/MCP evaluation runs
// older than the configured retention window (default 90 days). Manual batch,
// single, and replay runs are never purged.
type AIEvalRetentionRunner struct {
	svc           interfaces.AIEvaluationService
	retentionDays int
	startupDelay  time.Duration
	interval      time.Duration

	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
	doneCh    chan struct{}
	started   atomic.Bool
}

// NewAIEvalRetentionRunner constructs the retention runner from environment settings.
func NewAIEvalRetentionRunner(svc interfaces.AIEvaluationService) *AIEvalRetentionRunner {
	return NewAIEvalRetentionRunnerWithOptions(
		svc,
		AutoCaptureRetentionDaysFromEnv(),
		evalPurgeStartupDelay,
		evalPurgeInterval,
	)
}

// NewAIEvalRetentionRunnerWithOptions allows tests to supply custom retention timing.
func NewAIEvalRetentionRunnerWithOptions(
	svc interfaces.AIEvaluationService,
	retentionDays int,
	startupDelay time.Duration,
	interval time.Duration,
) *AIEvalRetentionRunner {
	if interval <= 0 {
		interval = evalPurgeInterval
	}
	return &AIEvalRetentionRunner{
		svc:           svc,
		retentionDays: retentionDays,
		startupDelay:  startupDelay,
		interval:      interval,
		stopCh:        make(chan struct{}),
		doneCh:        make(chan struct{}),
	}
}

// Start launches the background sweep loop once. retentionDays <= 0 disables sweeping.
func (r *AIEvalRetentionRunner) Start(ctx context.Context) {
	if r == nil || r.svc == nil {
		return
	}
	r.startOnce.Do(func() {
		r.started.Store(true)
		if r.retentionDays <= 0 {
			logger.Infof(ctx, "[ai-eval-retention] disabled (retention_days=%d)", r.retentionDays)
			close(r.doneCh)
			return
		}
		logger.Infof(
			ctx,
			"[ai-eval-retention] starting daily sweep: retention_days=%d interval=%s",
			r.retentionDays, r.interval,
		)
		go r.loop()
	})
}

// StopWithin signals the loop to exit and waits up to timeout for completion.
func (r *AIEvalRetentionRunner) StopWithin(timeout time.Duration) {
	if r == nil || !r.started.Load() {
		return
	}
	r.stopOnce.Do(func() {
		close(r.stopCh)
	})
	if timeout <= 0 {
		<-r.doneCh
		return
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-r.doneCh:
	case <-timer.C:
		logger.Warnf(context.Background(), "[ai-eval-retention] timed out waiting for sweep loop to stop")
	}
}

func (r *AIEvalRetentionRunner) loop() {
	defer close(r.doneCh)

	if r.startupDelay > 0 {
		timer := time.NewTimer(r.startupDelay)
		select {
		case <-timer.C:
		case <-r.stopCh:
			timer.Stop()
			return
		}
	}
	r.sweepOnce()

	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			r.sweepOnce()
		case <-r.stopCh:
			return
		}
	}
}

func (r *AIEvalRetentionRunner) sweepOnce() {
	ctx, cancel := context.WithTimeout(context.Background(), evalPurgeTimeout)
	defer cancel()
	cutoff := time.Now().AddDate(0, 0, -r.retentionDays)
	deleted, err := r.svc.PurgeExpiredAutoCaptures(ctx, cutoff)
	if err != nil {
		logger.Warnf(ctx, "[ai-eval-retention] purge failed (deleted=%d cutoff=%s): %v",
			deleted, cutoff.Format(time.RFC3339), err)
		return
	}
	if deleted > 0 {
		logger.Infof(ctx, "[ai-eval-retention] purged %d expired auto-captured runs (cutoff=%s)",
			deleted, cutoff.Format(time.RFC3339))
	}
}
