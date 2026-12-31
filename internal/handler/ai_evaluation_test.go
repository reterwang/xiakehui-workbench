package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type fakeAIEvalServiceForHandler struct {
	interfaces.AIEvaluationService
	calledResultID   string
	calledModelID    string
	lastReplayQuery  interfaces.AIEvalReplaySessionQuery
	lastRunsQuery    interfaces.AIEvalRunListQuery
	lastDetailQuery  interfaces.AIEvalResultListQuery
	lastMsgSessionID string
	lastMsgLimit     int
	replayErr        error
}

func (f *fakeAIEvalServiceForHandler) ListReplaySessions(
	_ context.Context,
	q interfaces.AIEvalReplaySessionQuery,
) ([]*interfaces.AIEvalReplaySessionItem, error) {
	f.lastReplayQuery = q
	if f.replayErr != nil {
		return nil, f.replayErr
	}
	return []*interfaces.AIEvalReplaySessionItem{{ID: "s-mcp", Title: "MCP Q", Source: "mcp"}}, nil
}

func (f *fakeAIEvalServiceForHandler) ListReplaySessionMessages(
	_ context.Context,
	sessionID string,
	limit int,
) ([]*interfaces.AIEvalReplayMessageItem, error) {
	f.lastMsgSessionID = sessionID
	f.lastMsgLimit = limit
	if f.replayErr != nil {
		return nil, f.replayErr
	}
	return []*interfaces.AIEvalReplayMessageItem{{ID: "m-1", SessionID: sessionID, Content: "A"}}, nil
}

func (f *fakeAIEvalServiceForHandler) TriggerJudgeEvaluation(
	_ context.Context,
	resultID, judgeModelID string,
) (*types.AIEvalResult, error) {
	f.calledResultID = resultID
	f.calledModelID = judgeModelID
	return &types.AIEvalResult{ID: resultID, JudgeStatus: types.EvalJudgeStatusCompleted}, nil
}

func TestTriggerJudgeRejectsInvalidJSONAndAllowsEmptyBody(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("invalid JSON returns 400", func(t *testing.T) {
		svc := &fakeAIEvalServiceForHandler{}
		h := NewAIEvaluationHandler(svc)
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.POST("/results/:resultId/judge", h.TriggerJudge)

		req := httptest.NewRequest(http.MethodPost, "/results/res-1/judge", strings.NewReader("{bad json"))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		require.Empty(t, svc.calledResultID)
		require.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("empty body succeeds with default model", func(t *testing.T) {
		svc := &fakeAIEvalServiceForHandler{}
		h := NewAIEvaluationHandler(svc)
		r := gin.New()
		r.POST("/results/:resultId/judge", h.TriggerJudge)

		req := httptest.NewRequest(http.MethodPost, "/results/res-2/judge", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, "res-2", svc.calledResultID)
		require.Empty(t, svc.calledModelID)
	})

	t.Run("valid JSON passes judge_model_id", func(t *testing.T) {
		svc := &fakeAIEvalServiceForHandler{}
		h := NewAIEvaluationHandler(svc)
		r := gin.New()
		r.POST("/results/:resultId/judge", h.TriggerJudge)

		req := httptest.NewRequest(
			http.MethodPost, "/results/res-3/judge", strings.NewReader(`{"judge_model_id":"m-judge"}`),
		)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, "res-3", svc.calledResultID)
		require.Equal(t, "m-judge", svc.calledModelID)
	})
}

func TestReplayListHandlersPassParamsAndPreserveForbidden(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("list replay sessions passes source and endpoint_id", func(t *testing.T) {
		svc := &fakeAIEvalServiceForHandler{}
		h := NewAIEvaluationHandler(svc)
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.GET("/replay/sessions", h.ListReplaySessions)

		req := httptest.NewRequest(http.MethodGet, "/replay/sessions?source=mcp&endpoint_id=ep-1&keyword=refund&limit=15", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, "mcp", svc.lastReplayQuery.Source)
		require.Equal(t, "ep-1", svc.lastReplayQuery.EndpointID)
		require.Equal(t, "refund", svc.lastReplayQuery.Keyword)
		require.Equal(t, 15, svc.lastReplayQuery.Limit)
	})

	t.Run("forbidden AppError is preserved as 403", func(t *testing.T) {
		svc := &fakeAIEvalServiceForHandler{replayErr: errors.NewForbiddenError("forbidden")}
		h := NewAIEvaluationHandler(svc)
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.GET("/replay/sessions/:sessionId/messages", h.ListReplaySessionMessages)

		req := httptest.NewRequest(http.MethodGet, "/replay/sessions/s-mcp/messages?limit=25", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusForbidden, w.Code)
		require.Equal(t, "s-mcp", svc.lastMsgSessionID)
		require.Equal(t, 25, svc.lastMsgLimit)
	})

	t.Run("ListRuns and GetRunDetail pass keyword and pagination params", func(t *testing.T) {
		svc := &fakeAIEvalServiceForHandler{}
		h := NewAIEvaluationHandler(svc)
		r := gin.New()
		r.GET("/runs", h.ListRuns)
		r.GET("/runs/:id", h.GetRunDetail)

		w1 := httptest.NewRecorder()
		r.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/runs?run_type=web_chat&keyword=报销&limit=10&offset=20", nil))
		require.Equal(t, http.StatusOK, w1.Code)
		require.Equal(t, "web_chat", svc.lastRunsQuery.RunType)
		require.Equal(t, "报销", svc.lastRunsQuery.Keyword)
		require.Equal(t, 10, svc.lastRunsQuery.Limit)
		require.Equal(t, 20, svc.lastRunsQuery.Offset)

		w2 := httptest.NewRecorder()
		r.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/runs/run-1?keyword=年假&limit=10&offset=10", nil))
		require.Equal(t, http.StatusOK, w2.Code)
		require.Equal(t, "年假", svc.lastDetailQuery.Keyword)
		require.Equal(t, 10, svc.lastDetailQuery.Limit)
		require.Equal(t, 10, svc.lastDetailQuery.Offset)
		require.Contains(t, w2.Body.String(), `"results_total":25`)
	})

	t.Run("ListRuns and GetRunDetail preserve forbidden 403", func(t *testing.T) {
		svc := &fakeAIEvalServiceForHandler{replayErr: errors.NewForbiddenError("forbidden")}
		h := NewAIEvaluationHandler(svc)
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.GET("/runs", h.ListRuns)
		r.GET("/runs/:id", h.GetRunDetail)

		w1 := httptest.NewRecorder()
		r.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/runs?run_type=mcp_call", nil))
		require.Equal(t, http.StatusForbidden, w1.Code)

		w2 := httptest.NewRecorder()
		r.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/runs/run-secret", nil))
		require.Equal(t, http.StatusForbidden, w2.Code)
	})
}

func (f *fakeAIEvalServiceForHandler) ListRuns(
	_ context.Context, q interfaces.AIEvalRunListQuery,
) ([]*types.AIEvalRun, int64, error) {
	f.lastRunsQuery = q
	if f.replayErr != nil {
		return nil, 0, f.replayErr
	}
	return []*types.AIEvalRun{}, 0, nil
}

func (f *fakeAIEvalServiceForHandler) GetRunDetail(
	_ context.Context, _ string, q interfaces.AIEvalResultListQuery,
) (*types.AIEvalRun, []*types.AIEvalResult, int64, error) {
	f.lastDetailQuery = q
	if f.replayErr != nil {
		return nil, nil, 0, f.replayErr
	}
	return &types.AIEvalRun{ID: "run-1"}, []*types.AIEvalResult{}, 25, nil
}
