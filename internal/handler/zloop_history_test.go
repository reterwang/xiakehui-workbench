package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	chatpipeline "github.com/Tencent/WeKnora/internal/application/service/chat_pipeline"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zloop"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type historyFixture struct {
	candidate zloop.HistoryCandidate
	pages     map[int]zloop.HistoryPage
}

func (fixture historyFixture) ListHistory(
	context.Context, zloop.Actor, zloop.HistoryFilter,
) (zloop.HistoryList, error) {
	return zloop.HistoryList{Items: []zloop.HistoryCandidate{fixture.candidate}}, nil
}

func (fixture historyFixture) ResolveHistory(context.Context, zloop.Actor, string) (zloop.HistoryCandidate, error) {
	return fixture.candidate, nil
}

func (fixture historyFixture) ReadHistory(
	_ context.Context, _ zloop.Actor, _ string, offset int,
) (zloop.HistoryPage, error) {
	page, ok := fixture.pages[offset]
	if !ok {
		return zloop.HistoryPage{}, &zloop.Failure{Code: "UPSTREAM_TIMEOUT"}
	}
	return page, nil
}

func newHistoryFixture(t *testing.T) (zloopHistoryHandler, zloop.Actor, historyFixture) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "history.db")), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	require.NoError(t, db.AutoMigrate(
		&types.User{}, &types.Session{}, &types.Message{}, &types.MessageArtifactRecord{},
	))
	actor := zloop.Actor{UserID: uuid.NewString(), WorkspaceID: 21}
	require.NoError(t, db.Create(&types.User{ID: actor.UserID, Email: "history@example.test", IsActive: true}).Error)
	stamp := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	secondPage := 2
	fixture := historyFixture{
		candidate: zloop.HistoryCandidate{
			Handle: strings.Repeat("h", 43), Origin: strings.Repeat("a", 64), Title: "原有业务会话",
			Source: "chat", UpdatedAt: stamp.Add(time.Hour),
		},
		pages: map[int]zloop.HistoryPage{
			0: {Messages: []zloop.HistoryMessage{
				{Role: "user", Content: "第一问", CreatedAt: stamp},
				{Role: "assistant", Content: "第一答", CreatedAt: stamp},
			}, NextOffset: &secondPage},
			2: {Messages: []zloop.HistoryMessage{
				{Role: "user", Content: "第二问", CreatedAt: stamp},
				{Role: "assistant", Content: "第二答", CreatedAt: stamp},
			}},
		},
	}
	return zloopHistoryHandler{db: db, source: fixture}, actor, fixture
}

func TestZloopHistoryPersistsNativeChatAndLoadsModelContext(t *testing.T) {
	history, actor, source := newHistoryFixture(t)
	router := gin.New()
	router.POST("/history/candidates", func(ctx *gin.Context) { history.list(ctx, actor) })
	router.POST("/history/import", func(ctx *gin.Context) { history.importSession(ctx, actor) })
	post := func(path, body string) *httptest.ResponseRecorder {
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		return reply
	}

	filters := `{"from":"2026-11-01T00:00:00Z","to":"2026-11-26T00:00:00Z"}`
	list := post("/history/candidates", filters)
	require.Equal(t, http.StatusOK, list.Code)
	require.Contains(t, list.Body.String(), `"imported":false`)
	require.NotContains(t, list.Body.String(), source.candidate.Origin)
	require.NotContains(t, list.Body.String(), "第一问")
	require.Equal(t, http.StatusBadRequest, post("/history/import", `{"session_id":"not-a-handle"}`).Code)
	selection := `{"handle":"` + source.candidate.Handle + `"}`
	imported := post("/history/import", selection)
	require.Equal(t, http.StatusOK, imported.Code)
	id := zloopSessionID(actor, source.candidate.Origin)
	require.JSONEq(t, `{"data":{"status":"success","session_id":"`+id+`"}}`, imported.Body.String())
	require.Contains(t, post("/history/candidates", filters).Body.String(), `"imported":true`)
	require.Contains(t, post("/history/import", selection).Body.String(), `"status":"skipped"`)

	sessions := repository.NewSessionRepository(history.db)
	stored, err := sessions.Get(t.Context(), actor.WorkspaceID, actor.UserID, id)
	require.NoError(t, err)
	require.Equal(t, types.AuthSourceWeb, stored.OwnerAuthSource)
	require.Empty(t, stored.Kind)
	require.Equal(t, source.candidate.Title, stored.Title)
	require.Equal(t, source.pages[0].Messages[0].CreatedAt, stored.CreatedAt.UTC())
	require.Equal(t, source.candidate.UpdatedAt, stored.UpdatedAt.UTC())
	_, err = sessions.Get(t.Context(), actor.WorkspaceID, "other-user", id)
	require.Error(t, err)
	_, err = sessions.Get(t.Context(), actor.WorkspaceID+1, actor.UserID, id)
	require.Error(t, err)

	ctx := context.WithValue(t.Context(), types.TenantIDContextKey, actor.WorkspaceID)
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: actor.UserID})
	ctx = types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
	messageService := service.NewMessageService(
		repository.NewMessageRepository(history.db), sessions, nil, nil, nil, nil, nil,
	)
	page, err := messageService.GetRecentMessagesBySession(ctx, id, 10)
	require.NoError(t, err)
	require.Len(t, page, 4)
	require.Equal(t, []string{"第一问", "第一答", "第二问", "第二答"}, []string{
		page[0].Content, page[1].Content, page[2].Content, page[3].Content,
	})
	require.Equal(t, page[0].RequestID, page[1].RequestID)
	require.Equal(t, page[2].RequestID, page[3].RequestID)
	require.NotEqual(t, page[0].RequestID, page[2].RequestID)
	require.True(t, page[3].IsCompleted)

	conversation := &types.ChatManage{PipelineRequest: types.PipelineRequest{SessionID: id, MaxRounds: 2}}
	plugin := chatpipeline.NewPluginLoadHistory(chatpipeline.NewEventManager(), messageService, &config.Config{})
	next := func() *chatpipeline.PluginError { return nil }
	require.Nil(t, plugin.OnEvent(ctx, types.LOAD_HISTORY, conversation, next))
	require.True(t, conversation.HistoryLoaded)
	require.Equal(t, []chat.Message{
		{Role: "user", Content: "第一问"},
		{Role: "assistant", Content: "第一答"},
		{Role: "user", Content: "第二问"},
		{Role: "assistant", Content: "第二答"},
	}, chatpipeline.AppendHistoryMessages(nil, conversation.History))
}

func TestZloopHistoryPageFailureLeavesNoSession(t *testing.T) {
	history, actor, source := newHistoryFixture(t)
	delete(source.pages, 2)
	_, _, err := history.importHistory(t.Context(), actor, source.candidate.Handle)
	require.EqualError(t, err, "UPSTREAM_TIMEOUT")
	for _, table := range []string{"sessions", "messages"} {
		var count int64
		require.NoError(t, history.db.Table(table).Count(&count).Error)
		require.Zero(t, count)
	}
}

func TestZloopHistoryConcurrentImportCreatesOneSession(t *testing.T) {
	history, actor, source := newHistoryFixture(t)
	start := make(chan struct{})
	var workers sync.WaitGroup
	created := make(chan bool, 4)
	for range cap(created) {
		workers.Go(func() {
			<-start
			id, isNew, err := history.importHistory(t.Context(), actor, source.candidate.Handle)
			if err != nil || id != zloopSessionID(actor, source.candidate.Origin) {
				t.Errorf("import failed: %v", err)
			}
			created <- isNew
		})
	}
	close(start)
	workers.Wait()
	close(created)
	var newSessions int
	for isNew := range created {
		if isNew {
			newSessions++
		}
	}
	require.Equal(t, 1, newSessions)
	var count int64
	require.NoError(t, history.db.Model(&types.Message{}).Count(&count).Error)
	require.EqualValues(t, 4, count)
}
