package agent

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTurnPreparationDeadlineOnlyAppliesToPreparation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, prep := WithTurnPreparation(t.Context(), 2*time.Minute)
		defer prep.Close()

		time.Sleep(90 * time.Second)
		require.NoError(t, finishTurnPreparation(ctx))
		require.True(t, prep.Ready())

		time.Sleep(time.Minute)
		require.NoError(t, ctx.Err())
	})
}

func TestTurnPreparationDistinguishesTimeoutFromCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, prep := WithTurnPreparation(t.Context(), 2*time.Minute)
		defer prep.Close()

		time.Sleep(2 * time.Minute)
		require.ErrorIs(t, finishTurnPreparation(ctx), ErrPreparationTimeout)
		require.False(t, prep.Ready())

		parent, cancel := context.WithCancel(t.Context())
		stoppedCtx, stopped := WithTurnPreparation(parent, 2*time.Minute)
		defer stopped.Close()
		cancel()
		require.ErrorIs(t, finishTurnPreparation(stoppedCtx), context.Canceled)
		require.False(t, stopped.Ready())
	})
}
