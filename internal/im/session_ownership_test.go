package im

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	appservice "github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/config"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type imOwnershipTestQA struct{ interfaces.SessionService }

func (imOwnershipTestQA) GenerateTitleAsync(context.Context, *types.Session, string, string, *event.EventBus) {
}

func (imOwnershipTestQA) KnowledgeQA(ctx context.Context, req *types.QARequest, bus *event.EventBus) error {
	return bus.Emit(ctx, event.Event{
		Type:      event.EventAgentFinalAnswer,
		SessionID: req.Session.ID,
		Data:      event.AgentFinalAnswerData{Content: "test reply", Done: true},
	})
}

type imOwnershipTestTenant struct{ interfaces.TenantService }

func (imOwnershipTestTenant) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return &types.Tenant{ID: id}, nil
}

type imOwnershipTestAgent struct{ interfaces.CustomAgentService }

func (imOwnershipTestAgent) GetAgentByID(_ context.Context, id string) (*types.CustomAgent, error) {
	return &types.CustomAgent{ID: id}, nil
}

type imOwnershipTestAdapter struct {
	lifecycleTestAdapter
	replies chan string
}

func (adapter *imOwnershipTestAdapter) Platform() Platform { return PlatformFeishu }

func (adapter *imOwnershipTestAdapter) SendReply(_ context.Context, _ *IncomingMessage, reply *ReplyMessage) error {
	adapter.replies <- reply.Content
	return nil
}

func newIMOwnershipTest(test *testing.T, mode SessionMode) (*Service, *gorm.DB, *IMChannel, <-chan string) {
	test.Helper()
	db := newLifecycleTestDB(test)
	sqlDB, err := db.DB()
	require.NoError(test, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(test, db.AutoMigrate(&types.Session{}, &types.Message{}, &types.MessageArtifactRecord{}))
	require.NoError(test, db.Exec(`CREATE TABLE im_channel_sessions (
		id TEXT PRIMARY KEY, platform TEXT NOT NULL, user_id TEXT NOT NULL, chat_id TEXT NOT NULL DEFAULT '',
		thread_id TEXT NOT NULL DEFAULT '', session_id TEXT NOT NULL, tenant_id INTEGER NOT NULL,
		agent_id TEXT DEFAULT '', im_channel_id TEXT DEFAULT '', status TEXT NOT NULL DEFAULT 'active',
		metadata TEXT DEFAULT '{}', created_at DATETIME, updated_at DATETIME, deleted_at DATETIME
	)`).Error)
	require.NoError(test, db.Exec(`CREATE UNIQUE INDEX idx_channel_lookup
		ON im_channel_sessions (platform, user_id, chat_id, tenant_id, agent_id) WHERE deleted_at IS NULL`).Error)
	require.NoError(test, db.Exec(`CREATE UNIQUE INDEX idx_channel_thread_lookup
		ON im_channel_sessions (platform, chat_id, thread_id, tenant_id, agent_id)
		WHERE deleted_at IS NULL AND thread_id != ''`).Error)

	appConfig := &config.Config{IM: &config.IMConfig{Workers: 1}}
	sessionRepo := repository.NewSessionRepository(db)
	messageRepo := repository.NewMessageRepository(db)
	tenants := imOwnershipTestTenant{}
	sessions := appservice.NewSessionService(appConfig, sessionRepo, messageRepo,
		nil, nil, nil, nil, tenants, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		appservice.HostSandboxManager{}, nil, nil, nil, nil, nil)
	messages := appservice.NewMessageService(messageRepo, sessionRepo, tenants, nil, nil, nil, nil)
	service := NewService(db, imOwnershipTestQA{sessions}, messages, tenants, imOwnershipTestAgent{},
		nil, nil, nil, nil, nil, nil, nil, appConfig, nil, nil, nil)
	test.Cleanup(service.Stop)

	adapter := &imOwnershipTestAdapter{replies: make(chan string, 4)}
	factory := func(
		_ context.Context, _ *IMChannel, _ func(context.Context, *IncomingMessage) error,
	) (Adapter, context.CancelFunc, error) {
		return adapter, nil, nil
	}
	service.RegisterAdapterFactory(string(PlatformFeishu), factory)
	channel := &IMChannel{
		ID: "feishu-test", Platform: string(PlatformFeishu), TenantID: 1,
		AgentID: "agent-1", Mode: "websocket", OutputMode: "full", SessionMode: string(mode), Enabled: true,
	}
	require.NoError(test, db.Create(channel).Error)
	require.NoError(test, service.StartChannel(channel))
	return service, db, channel, adapter.replies
}

func sendIMOwnershipTestMessage(
	test *testing.T, service *Service, channel *IMChannel, replies <-chan string, msg *IncomingMessage,
) {
	test.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(test, service.HandleMessage(ctx, msg, channel.ID))
	select {
	case reply := <-replies:
		require.Equal(test, "test reply", reply)
	case <-ctx.Done():
		test.Fatal("no reply to the test message")
	}
}

func TestIMOwnedSessionRepliesToNewPrivateConversation(test *testing.T) {
	service, db, channel, replies := newIMOwnershipTest(test, SessionModeUser)
	msg := &IncomingMessage{
		Platform: PlatformFeishu, UserID: "sender-1", ChatType: ChatTypeDirect,
		MessageType: MessageTypeText, MessageID: "message-1", Content: "first question",
	}
	sendIMOwnershipTestMessage(test, service, channel, replies, msg)
	msg = &IncomingMessage{
		Platform: PlatformFeishu, UserID: "sender-1", ChatType: ChatTypeDirect,
		MessageType: MessageTypeText, MessageID: "message-2", Content: "follow-up",
	}
	sendIMOwnershipTestMessage(test, service, channel, replies, msg)

	var sessions []types.Session
	require.NoError(test, db.Find(&sessions).Error)
	require.Len(test, sessions, 1)
	require.Equal(test, "system-1", sessions[0].UserID)
	require.Equal(test, types.AuthSourceIM, sessions[0].OwnerAuthSource)
	var persisted []string
	historyQuery := db.Model(&types.Message{}).Where("session_id = ?", sessions[0].ID)
	require.NoError(test, historyQuery.Pluck("content", &persisted).Error)
	require.ElementsMatch(test, []string{"first question", "test reply", "follow-up", "test reply"}, persisted)
}

func seedMappedIMSession(
	test *testing.T, db *gorm.DB, channel *IMChannel, msg *IncomingMessage, session *types.Session,
) *ChannelSession {
	test.Helper()
	require.NoError(test, db.Create(session).Error)
	mapping := &ChannelSession{
		Platform: string(msg.Platform), UserID: msg.UserID, ChatID: msg.ChatID, ThreadID: msg.ThreadID,
		SessionID: session.ID, TenantID: channel.TenantID, AgentID: channel.AgentID, IMChannelID: channel.ID,
	}
	require.NoError(test, db.Create(mapping).Error)
	return mapping
}

func TestIMOwnedSessionReusesLegacyThreadAcrossSenders(test *testing.T) {
	service, db, channel, replies := newIMOwnershipTest(test, SessionModeThread)
	msg := &IncomingMessage{
		Platform: PlatformFeishu, UserID: "sender-1", ChatID: "group-1", ThreadID: "topic-1", ChatType: ChatTypeGroup,
		MessageType: MessageTypeText, MessageID: "topic-message-1", Content: "first question after the fix",
	}
	legacy := &types.Session{
		TenantID: channel.TenantID, Title: "Existing topic", OwnerAuthSource: types.AuthSourceUnknown,
	}
	mapping := seedMappedIMSession(test, db, channel, msg, legacy)
	require.NoError(test, db.Model(legacy).UpdateColumn("user_id", nil).Error)
	history := &types.Message{ID: "existing-message", SessionID: legacy.ID, Role: "user", Content: "existing question"}
	require.NoError(test, db.Create(history).Error)

	sendIMOwnershipTestMessage(test, service, channel, replies, msg)
	second := *msg
	second.UserID, second.MessageID, second.Content = "sender-2", "topic-message-2", "another participant's follow-up"
	sendIMOwnershipTestMessage(test, service, channel, replies, &second)

	var mappings []ChannelSession
	require.NoError(test, db.Find(&mappings).Error)
	require.Len(test, mappings, 1)
	require.Equal(test, mapping.ID, mappings[0].ID)
	require.Equal(test, legacy.ID, mappings[0].SessionID)
	var sessions []types.Session
	require.NoError(test, db.Find(&sessions).Error)
	require.Len(test, sessions, 1)
	require.Equal(test, legacy.ID, sessions[0].ID)
	require.Equal(test, legacy.Title, sessions[0].Title)
	require.Equal(test, "system-1", sessions[0].UserID)
	require.Equal(test, types.AuthSourceIM, sessions[0].OwnerAuthSource)
	var persisted []string
	historyQuery := db.Model(&types.Message{}).Where("session_id = ?", legacy.ID)
	require.NoError(test, historyQuery.Pluck("content", &persisted).Error)
	want := []string{history.Content, msg.Content, "test reply", second.Content, "test reply"}
	require.ElementsMatch(test, want, persisted)

	verifyIMSessionRemainsScoped(test, service, legacy.ID, &second)
}

func verifyIMSessionRemainsScoped(test *testing.T, service *Service, sessionID string, msg *IncomingMessage) {
	test.Helper()
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleViewer)
	webCtx := context.WithValue(ctx, types.UserIDContextKey, "web-user")
	webCtx = types.WithPrincipalAuthSource(webCtx, types.AuthSourceWeb)
	_, err := service.sessionService.GetSession(webCtx, sessionID)
	require.ErrorIs(test, err, apperrors.ErrSessionNotFound)

	apiCtx := context.WithValue(ctx, types.UserIDContextKey, "system-1")
	apiCtx = types.WithPrincipal(apiCtx, types.Principal{Type: types.PrincipalAPITenant, ID: "1"})
	apiCtx = types.WithPrincipalAuthSource(apiCtx, types.AuthSourceAPITenantKey)
	apiCtx = types.WithTenantAPIKeyScope(apiCtx, types.TenantAPIKeyScope{KeyID: 1})
	_, err = service.sessionService.GetSession(apiCtx, sessionID)
	require.ErrorIs(test, err, apperrors.ErrSessionNotFound)

	otherTenantCtx := withIMIdentity(ctx, &IMChannel{TenantID: 2, ID: "other-space-channel"}, msg)
	_, err = service.sessionService.GetSession(otherTenantCtx, sessionID)
	require.ErrorIs(test, err, apperrors.ErrSessionNotFound)
}

func TestIMOwnedSessionDoesNotClaimOrRetireConflictingMapping(test *testing.T) {
	for _, testCase := range []struct {
		name, channelID, ownerID, source string
		sessionTenantID                  uint64
	}{
		{name: "different channel", channelID: "other-channel", sessionTenantID: 1},
		{name: "missing channel binding", sessionTenantID: 1},
		{name: "different workspace", channelID: "feishu-test", sessionTenantID: 2},
		{
			name: "different owner", channelID: "feishu-test", sessionTenantID: 1,
			ownerID: "web-user", source: types.AuthSourceWeb,
		},
		{name: "known non-IM source", channelID: "feishu-test", sessionTenantID: 1, source: types.AuthSourceInternal},
	} {
		test.Run(testCase.name, func(subtest *testing.T) {
			service, db, channel, _ := newIMOwnershipTest(subtest, SessionModeUser)
			msg := &IncomingMessage{
				Platform: PlatformFeishu, UserID: "sender-1", ChatType: ChatTypeDirect,
				MessageType: MessageTypeText, MessageID: "message-1", Content: "do not change this mapping",
			}
			session := &types.Session{
				TenantID: testCase.sessionTenantID, UserID: testCase.ownerID, OwnerAuthSource: testCase.source,
			}
			mappingChannel := *channel
			mappingChannel.ID = testCase.channelID
			mapping := seedMappedIMSession(subtest, db, &mappingChannel, msg, session)

			require.Error(subtest, service.HandleMessage(context.Background(), msg, channel.ID))

			var mappings []ChannelSession
			require.NoError(subtest, db.Find(&mappings).Error)
			require.Len(subtest, mappings, 1)
			require.Equal(subtest, mapping.ID, mappings[0].ID)
			require.Equal(subtest, session.ID, mappings[0].SessionID)
			var sessions []types.Session
			require.NoError(subtest, db.Find(&sessions).Error)
			require.Len(subtest, sessions, 1)
			require.Equal(subtest, session.UserID, sessions[0].UserID)
			require.Equal(subtest, session.OwnerAuthSource, sessions[0].OwnerAuthSource)
		})
	}
}

func TestIMOwnedSessionRecreatesDeletedConversation(test *testing.T) {
	for _, testCase := range []struct {
		name string
		mode SessionMode
	}{
		{name: "soft-deleted private conversation", mode: SessionModeUser},
		{name: "missing thread session", mode: SessionModeThread},
	} {
		test.Run(testCase.name, func(subtest *testing.T) {
			service, db, channel, replies := newIMOwnershipTest(subtest, testCase.mode)
			msg := &IncomingMessage{
				Platform: PlatformFeishu, UserID: "sender-1", ChatType: ChatTypeDirect,
				MessageType: MessageTypeText, MessageID: "message-1", Content: "restart after deletion",
			}
			if testCase.mode == SessionModeThread {
				msg.ChatType, msg.ChatID, msg.ThreadID = ChatTypeGroup, "group-1", "topic-1"
			}
			session := &types.Session{
				TenantID: channel.TenantID, UserID: "system-1", OwnerAuthSource: types.AuthSourceIM,
			}
			mapping := seedMappedIMSession(subtest, db, channel, msg, session)
			deleteSession := db
			if testCase.mode == SessionModeThread {
				deleteSession = db.Unscoped()
			}
			require.NoError(subtest, deleteSession.Delete(session).Error)

			sendIMOwnershipTestMessage(subtest, service, channel, replies, msg)

			var mappings []ChannelSession
			require.NoError(subtest, db.Find(&mappings).Error)
			require.Len(subtest, mappings, 1)
			require.NotEqual(subtest, mapping.ID, mappings[0].ID)
			require.NotEqual(subtest, session.ID, mappings[0].SessionID)
			var replacement types.Session
			require.NoError(subtest, db.First(&replacement, "id = ?", mappings[0].SessionID).Error)
			require.Equal(subtest, "system-1", replacement.UserID)
			require.Equal(subtest, types.AuthSourceIM, replacement.OwnerAuthSource)
		})
	}
}
