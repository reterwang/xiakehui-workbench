package service

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func conversationTestContext(ctx context.Context, userID string, tenantID uint64) context.Context {
	ctx = context.WithValue(ctx, types.TenantIDContextKey, tenantID)
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: userID})
	return types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
}

func TestSessionShareSnapshotAndReferencePermissions(t *testing.T) {
	dialects := map[string]gorm.Dialector{"sqlite": sqlite.Open(":memory:")}
	if dsn := os.Getenv("WEKNORA_SESSION_SHARE_TEST_POSTGRES_DSN"); dsn != "" {
		dialects["postgres"] = postgres.Open(dsn)
	}
	for name, dialector := range dialects {
		t.Run(name, func(t *testing.T) { testSessionShareSnapshotAndReferencePermissions(t, dialector) })
	}
}

func testSessionShareSnapshotAndReferencePermissions(t *testing.T, dialector gorm.Dialector) {
	db, err := gorm.Open(dialector, &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	defer conn.Close()
	conn.SetMaxOpenConns(1)
	db = db.Begin()
	require.NoError(t, db.Error)
	defer db.Rollback()
	require.NoError(t, db.Exec(`CREATE TABLE im_channel_sessions (id VARCHAR(36), session_id VARCHAR(36), platform TEXT)`).Error)
	require.NoError(t, db.AutoMigrate(&types.Session{}, &types.SessionShare{}, &types.TenantMember{}, &types.Message{}, &types.SessionFolder{}))
	service := &sessionService{sessionRepo: repository.NewSessionRepository(db)}
	owner := conversationTestContext(t.Context(), "owner", 10)
	member := conversationTestContext(t.Context(), "member", 10)
	memberOtherWorkspace := conversationTestContext(t.Context(), "member", 20)
	outsider := conversationTestContext(t.Context(), "outsider", 20)
	adminNonMember := context.WithValue(conversationTestContext(t.Context(), "outsider", 10), types.TenantRoleContextKey, types.TenantRoleAdmin)
	apiKey := types.WithPrincipalAuthSource(owner, types.AuthSourceAPIPlatformKey)
	for _, row := range []types.TenantMember{
		{TenantID: 10, UserID: "owner", Role: types.TenantRoleViewer},
		{TenantID: 10, UserID: "member", Role: types.TenantRoleViewer},
		{TenantID: 20, UserID: "member", Role: types.TenantRoleViewer},
		{TenantID: 20, UserID: "outsider", Role: types.TenantRoleAdmin},
	} {
		require.NoError(t, db.Create(&row).Error)
	}
	source := types.Session{TenantID: 10, UserID: "owner", Title: "原始标题"}
	target := types.Session{TenantID: 10, UserID: "member"}
	crossWorkspaceTarget := types.Session{TenantID: 20, UserID: "member"}
	ownerTarget := types.Session{TenantID: 10, UserID: "owner"}
	assistant := types.Session{TenantID: 10, UserID: "owner", Kind: types.SessionKindAssistant}
	im := types.Session{TenantID: 10, UserID: "member"}
	for _, row := range []*types.Session{&source, &target, &crossWorkspaceTarget, &ownerTarget, &assistant, &im} {
		require.NoError(t, db.Create(row).Error)
	}
	require.NoError(t, db.Exec("INSERT INTO im_channel_sessions (id, session_id, platform) VALUES (?, ?, 'feishu')", "binding", im.ID).Error)
	start := time.Now().UTC().Truncate(time.Second)
	for _, row := range []types.Message{
		{SessionID: source.ID, Role: "user", Content: "用户原问题", RenderedContent: "retrieval-secret", Attachments: types.MessageAttachments{{FileName: "private.pdf"}}, CreatedAt: start},
		{SessionID: source.ID, Role: "assistant", Content: "<THINK>隐藏推理</THINK>公开答案<think>末尾推理", IsCompleted: true, CreatedAt: start.Add(time.Second)},
		{SessionID: source.ID, Role: "assistant", Content: "尚未完成", CreatedAt: start.Add(2 * time.Second)},
		{SessionID: source.ID, Role: "system", Content: "系统提示词", CreatedAt: start.Add(3 * time.Second)},
	} {
		require.NoError(t, db.Create(&row).Error)
	}
	info, err := service.GetSessionShare(owner, source.ID)
	require.NoError(t, err)
	require.Nil(t, info)
	_, err = service.CreateSessionShare(member, source.ID)
	require.ErrorIs(t, err, apperrors.ErrSessionNotFound)
	_, err = service.CreateSessionShare(owner, assistant.ID)
	require.ErrorIs(t, err, apperrors.ErrSessionNotFound)
	_, err = service.CreateSessionShare(member, im.ID)
	require.ErrorIs(t, err, apperrors.ErrSessionNotFound)
	_, err = service.CreateSessionShare(apiKey, source.ID)
	require.Error(t, err)
	first, err := service.CreateSessionShare(owner, source.ID)
	require.NoError(t, err)
	require.NotEmpty(t, first.ID)
	require.False(t, first.CreatedAt.IsZero())

	require.NoError(t, db.Model(&types.Session{}).Where("id = ?", source.ID).Update("title", "后来标题").Error)
	require.NoError(t, db.Create(&types.Message{SessionID: source.ID, Role: "user", Content: "后来消息", CreatedAt: start.Add(time.Minute)}).Error)
	_, err = service.SetSessionArchived(owner, source.ID, true)
	require.NoError(t, err)
	repeated, err := service.CreateSessionShare(owner, source.ID)
	require.NoError(t, err)
	require.Equal(t, first.ID, repeated.ID)
	for _, ctx := range []context.Context{owner, member, memberOtherWorkspace} {
		shared, err := service.ReadSessionShare(ctx, first.ID)
		require.NoError(t, err)
		require.Equal(t, types.SessionTranscript{Title: "原始标题", Messages: []types.SessionTranscriptMessage{
			{Role: "user", Content: "用户原问题"}, {Role: "assistant", Content: "公开答案"},
		}}, shared.Snapshot)
		metadata, err := json.Marshal(shared)
		require.NoError(t, err)
		require.NotContains(t, string(metadata), source.ID)
		require.NotContains(t, string(metadata), "公开答案")
	}
	for _, ctx := range []context.Context{apiKey, outsider, adminNonMember, t.Context()} {
		_, err := service.ReadSessionShare(ctx, first.ID)
		require.Error(t, err)
	}
	require.ErrorIs(t, service.RevokeSessionShare(member, source.ID), apperrors.ErrSessionNotFound)

	shareLink := types.SessionLink{Kind: "share", ID: first.ID}
	privateLink := types.SessionLink{Kind: "private", ID: source.ID}
	quoted, err := service.ResolveSessionLinks(member, target.ID, []types.SessionLink{shareLink, shareLink})
	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(quoted, "原始标题"))
	require.Contains(t, quoted, "公开答案")
	for _, private := range []string{"后来消息", "retrieval-secret", "private.pdf", "隐藏推理", "尚未完成", "系统提示词"} {
		require.NotContains(t, quoted, private)
	}
	quoted, err = service.ResolveSessionLinks(owner, ownerTarget.ID, []types.SessionLink{privateLink})
	require.NoError(t, err)
	require.Contains(t, quoted, "后来消息")
	_, err = service.ResolveSessionLinks(member, target.ID, []types.SessionLink{privateLink})
	require.ErrorIs(t, err, apperrors.ErrSessionNotFound)
	_, err = service.ResolveSessionLinks(memberOtherWorkspace, crossWorkspaceTarget.ID, []types.SessionLink{shareLink})
	require.Error(t, err)
	_, err = service.ResolveSessionLinks(member, im.ID, []types.SessionLink{shareLink})
	require.ErrorIs(t, err, apperrors.ErrSessionNotFound)

	require.NoError(t, db.Model(&types.TenantMember{}).Where("tenant_id = ? AND user_id = ?", 10, "member").Update("status", types.TenantMemberStatusSuspended).Error)
	_, err = service.ReadSessionShare(member, first.ID)
	require.Error(t, err)
	require.NoError(t, service.RevokeSessionShare(owner, source.ID))
	_, err = service.ReadSessionShare(owner, first.ID)
	require.Error(t, err)
	regenerated, err := service.CreateSessionShare(owner, source.ID)
	require.NoError(t, err)
	require.NotEqual(t, first.ID, regenerated.ID)
	shared, err := service.ReadSessionShare(owner, regenerated.ID)
	require.NoError(t, err)
	require.Equal(t, "后来标题", shared.Snapshot.Title)
	require.Len(t, shared.Snapshot.Messages, 3)
}
