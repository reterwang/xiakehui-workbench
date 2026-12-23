package agent

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/collaboration"
)

var ErrPreparationTimeout = errors.New("任务准备超时，请重新发起任务。")

type turnPreparationKey struct{}

// TurnPreparation bounds setup independently of the model and tool execution.
type TurnPreparation struct {
	timer     *time.Timer
	timerDone chan struct{}
	cancel    context.CancelCauseFunc
	ready     bool
}

func WithTurnPreparation(ctx context.Context, timeout time.Duration) (context.Context, *TurnPreparation) {
	ctx, cancel := context.WithCancelCause(ctx)
	prep := &TurnPreparation{cancel: cancel, timerDone: make(chan struct{})}
	// Engine setup binds resources that are used later by the same turn. Keep
	// its context live for execution once the preparation timer is disarmed.
	prep.timer = time.AfterFunc(timeout, func() {
		cancel(ErrPreparationTimeout)
		close(prep.timerDone)
	})
	return context.WithValue(ctx, turnPreparationKey{}, prep), prep
}

func (p *TurnPreparation) Close() {
	p.stopTimer()
	p.cancel(nil)
}

func (p *TurnPreparation) Ready() bool { return p.ready }

func (p *TurnPreparation) stopTimer() {
	if p.timer.Stop() {
		close(p.timerDone)
	}
	<-p.timerDone
}

func finishTurnPreparation(ctx context.Context) error {
	prep, ok := ctx.Value(turnPreparationKey{}).(*TurnPreparation)
	if !ok {
		return nil
	}
	var err error
	if b := collaboration.FromContext(ctx); b != nil && b.ParentOwner != "" {
		err = b.Runtime.CheckParent(ctx, b.Scope, b.ParentOwner)
	}
	prep.stopTimer()
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	prep.ready = err == nil
	return err
}
