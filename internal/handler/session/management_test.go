package session

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type managementTestService struct {
	interfaces.SessionService
	archived *bool
	folderID *string
}

func (s *managementTestService) SetSessionArchived(_ context.Context, _ string, archived bool) (*time.Time, error) {
	s.archived = &archived
	return nil, nil
}

func (s *managementTestService) MoveSessionToFolder(_ context.Context, _, folderID string) error {
	s.folderID = &folderID
	return nil
}

func TestSessionManagementAcceptsRestoreAndUnfileButRejectsMissingInputs(t *testing.T) {
	service := &managementTestService{}
	handler := &Handler{sessionService: service}
	engine := gin.New()
	engine.Use(middleware.ErrorHandler())
	engine.PUT("/sessions/:id/archive", handler.SetSessionArchived)
	engine.PUT("/sessions/:id/folder", handler.MoveSessionToFolder)
	for _, testCase := range []struct {
		path, body string
		status     int
	}{
		{"archive", `{}`, http.StatusBadRequest},
		{"archive", `{"archived":null}`, http.StatusBadRequest},
		{"archive", `{"archived":false}`, http.StatusOK},
		{"folder", `{}`, http.StatusBadRequest},
		{"folder", `{"folder_id":null}`, http.StatusBadRequest},
		{"folder", `{"folder_id":""}`, http.StatusOK},
	} {
		request := httptest.NewRequest(http.MethodPut, "/sessions/session-id/"+testCase.path, strings.NewReader(testCase.body))
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		require.Equal(t, testCase.status, response.Code, response.Body.String())
		if testCase.path == "archive" && testCase.status == http.StatusOK {
			require.JSONEq(t, `{"success":true,"data":{"archived_at":null}}`, response.Body.String())
		}
	}
	require.NotNil(t, service.archived)
	require.False(t, *service.archived)
	require.NotNil(t, service.folderID)
	require.Empty(t, *service.folderID)
}
