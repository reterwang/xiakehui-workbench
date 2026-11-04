package production

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

type rateLimitedChat struct {
	testChat
	calls    int
	failures int
	err      error
}

func (m *rateLimitedChat) Chat(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
	m.calls++
	if m.calls <= m.failures {
		return nil, m.err
	}
	return &types.ChatResponse{Content: `{"units":[]}`}, nil
}

func TestProductionRetriesOnlyExplicitRateLimit(t *testing.T) {
	for _, tc := range []struct {
		name            string
		err             error
		failures, calls int
		ok              bool
	}{
		{"limited_then_success", fmt.Errorf("wrapped: %w", &api.HTTPError{StatusCode: 429}), 2, 3, true},
		{"retry_bound", &api.HTTPError{StatusCode: 429}, 20, 5, false},
		{"auth_failure", &api.HTTPError{StatusCode: 401}, 2, 1, false},
		{"server_failure", &api.HTTPError{StatusCode: 503}, 2, 1, false},
		{"ambiguous_transport", errors.New("connection reset after sending"), 2, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &rateLimitedChat{failures: tc.failures, err: tc.err}
			var waits []time.Duration
			result, err := chatWithRateLimitRetry(context.Background(), m, nil, nil, func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil })
			require.Equal(t, tc.calls, m.calls)
			require.Len(t, waits, tc.calls-1)
			if tc.ok {
				require.NoError(t, err)
				require.NotNil(t, result)
			} else {
				require.ErrorIs(t, err, tc.err)
				require.Nil(t, result)
			}
			for i, d := range waits {
				require.GreaterOrEqual(t, d, time.Second*time.Duration(1<<i))
			}
		})
	}
}

func TestProductionRetryAfterAndCancellation(t *testing.T) {
	for _, value := range []string{"3", time.Now().Add(5 * time.Second).UTC().Format(http.TimeFormat)} {
		m := &rateLimitedChat{failures: 1, err: &api.HTTPError{StatusCode: 429, Header: http.Header{"Retry-After": []string{value}}}}
		_, err := chatWithRateLimitRetry(context.Background(), m, nil, nil, func(_ context.Context, d time.Duration) error {
			require.GreaterOrEqual(t, d, 3*time.Second)
			return nil
		})
		require.NoError(t, err)
	}
	m := &rateLimitedChat{failures: 1, err: &api.HTTPError{StatusCode: 429, Header: http.Header{"Retry-After": []string{"3600"}}}}
	_, err := chatWithRateLimitRetry(context.Background(), m, nil, nil, func(context.Context, time.Duration) error { t.Fatal("must not ignore long cooldown"); return nil })
	require.Error(t, err)
	require.Equal(t, 1, m.calls)
	ctx, cancel := context.WithCancel(context.Background())
	m = &rateLimitedChat{failures: 5, err: &api.HTTPError{StatusCode: 429}}
	_, err = chatWithRateLimitRetry(ctx, m, nil, nil, func(c context.Context, _ time.Duration) error { cancel(); return waitProductionRetry(c, time.Hour) })
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, m.calls)
	_, err = chatWithRateLimitRetry(ctx, m, nil, nil, waitProductionRetry)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, m.calls, "cancelled calls never reach provider")
}
