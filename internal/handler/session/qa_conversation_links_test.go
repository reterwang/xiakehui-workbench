package session

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type conversationLinkSessionStub struct {
	interfaces.SessionService
	kind  string
	links []types.SessionLink
}

func (s *conversationLinkSessionStub) GetOwnedSession(_ context.Context, id string) (*types.Session, error) {
	return &types.Session{ID: id, Kind: s.kind, TenantID: 1}, nil
}

func (s *conversationLinkSessionStub) ResolveSessionLinks(_ context.Context, _ string, links []types.SessionLink) (string, error) {
	s.links = links
	return "", errors.ErrSessionNotFound
}

func TestQAConversationLinksRejectUnavailableReferencesBeforeStreaming(t *testing.T) {
	const shareID = "4a50ab19-1154-4a70-a0a2-68fd0230fb53"
	valid := types.SessionLink{Kind: "share", ID: shareID}
	for _, tt := range []struct {
		name, sessionKind string
		links             []types.SessionLink
		status            int
		resolved          bool
	}{
		{"ordinary web", "", []types.SessionLink{valid}, http.StatusForbidden, true},
		{"standalone assistant", types.SessionKindAssistant, []types.SessionLink{valid}, http.StatusForbidden, false},
		{"too many references", "", []types.SessionLink{valid, valid, valid, valid}, http.StatusBadRequest, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sessions := &conversationLinkSessionStub{kind: tt.sessionKind}
			handler := &Handler{sessionService: sessions}
			engine := gin.New()
			engine.Use(middleware.ErrorHandler())
			engine.POST("/agent-chat/:session_id", handler.AgentQA)
			body, err := json.Marshal(CreateKnowledgeQARequest{Query: "使用会话作为参考", ConversationLinks: tt.links})
			require.NoError(t, err)
			request := httptest.NewRequest(http.MethodPost, "/agent-chat/target", bytes.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, request)
			require.Equal(t, tt.status, response.Code, response.Body.String())
			if tt.status == http.StatusForbidden {
				require.Contains(t, response.Body.String(), `"details":"conversation_link_unavailable"`)
			}
			if tt.resolved {
				require.Equal(t, tt.links, sessions.links)
			} else {
				require.Empty(t, sessions.links)
			}
		})
	}
}
