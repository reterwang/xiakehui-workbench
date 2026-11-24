package repository

import (
	"context"
	"testing"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestPersonalSessionManagementSearchAndArchive(t *testing.T) {
	repo, db := newSessionRepositoryForTest(t)
	require.NoError(t, db.AutoMigrate(&testIMChannelSession{}, &types.Message{}, &types.SessionFolder{}))
	ctx := context.Background()
	prior := time.Date(2025, 11, 22, 10, 0, 0, 0, time.UTC)
	folder := types.SessionFolder{ID: "project", UserID: "alice", TenantID: 1, Name: "项目"}
	require.NoError(t, repo.CreateFolder(ctx, &folder))
	otherFolder := types.SessionFolder{ID: "private", UserID: "bob", TenantID: 1, Name: "项目"}
	require.NoError(t, repo.CreateFolder(ctx, &otherFolder))

	titleMatch := types.Session{TenantID: 1, UserID: "alice", Title: "采购 10%", IsPinned: true, PinnedAt: &prior, UpdatedAt: prior}
	bodyMatch := types.Session{TenantID: 1, UserID: "alice", Title: "供方", IsPinned: true, UpdatedAt: prior.Add(time.Hour)}
	noMatch := types.Session{TenantID: 1, UserID: "alice", Title: "其他"}
	foreign := []types.Session{
		{TenantID: 1, UserID: "bob", Title: "采购 10%"},
		{TenantID: 2, UserID: "alice", Title: "采购 10%"},
		{TenantID: 1, UserID: "alice", Kind: types.SessionKindAssistant, Title: "采购 10%"},
		{TenantID: 1, UserID: "alice", Title: "采购 10%"},
		{TenantID: 1, UserID: "alice", OwnerAuthSource: types.AuthSourceAPIPlatformKey, Title: "采购 10%"},
		{TenantID: 1, UserID: "alice", Description: types.EmbedSessionMarkerPrefix + "web-widget", Title: "采购 10%"},
		{TenantID: 1, UserID: "alice", Description: types.SkillMaintenanceSessionMarker + "asset", Title: "采购 10%"},
	}
	for _, row := range []*types.Session{&titleMatch, &bodyMatch, &noMatch} {
		require.NoError(t, db.Create(row).Error)
	}
	require.NoError(t, db.Create(&foreign).Error)
	require.NoError(t, db.Create(&testIMChannelSession{
		SessionID: foreign[3].ID, TenantID: 1, Platform: "feishu",
	}).Error)
	messages := []types.Message{
		{SessionID: bodyMatch.ID, Role: "assistant", Content: "昨天采购 10%，最低价", CreatedAt: prior},
		{SessionID: bodyMatch.ID, Role: "user", Content: "今天采购 10%", CreatedAt: prior.Add(time.Minute)},
		{SessionID: noMatch.ID, Role: "system", Content: "采购 10%"},
		{SessionID: noMatch.ID, Role: "user", Content: "采购 100元"},
		{SessionID: noMatch.ID, Role: "user", Content: "采购 10%"},
		{SessionID: noMatch.ID, Role: "assistant", Content: "<think>采购 10%</think>甲<think>内文</think>公开答案<think>未闭合排除"},
		{SessionID: noMatch.ID, Role: "user", Content: "用户输入", RenderedContent: "采购 10%"},
	}
	require.NoError(t, db.Create(&messages).Error)
	require.NoError(t, db.Delete(&messages[4]).Error)

	for _, row := range foreign {
		_, err := repo.SetArchived(ctx, 1, "alice", row.ID, true)
		require.ErrorIs(t, err, apperrors.ErrSessionNotFound)
		require.ErrorIs(t, repo.MoveToFolder(ctx, 1, "alice", row.ID, folder.ID), apperrors.ErrSessionNotFound)
	}
	require.Error(t, repo.MoveToFolder(ctx, 1, "alice", titleMatch.ID, otherFolder.ID))
	require.Error(t, repo.RenameFolder(ctx, 1, "alice", otherFolder.ID, "越权修改"))
	require.Error(t, repo.DeleteFolder(ctx, 1, "alice", otherFolder.ID))
	folders, err := repo.ListFolders(ctx, 1, "alice")
	require.NoError(t, err)
	require.Equal(t, []types.SessionFolder{folder}, folders)
	require.NoError(t, repo.MoveToFolder(ctx, 1, "alice", titleMatch.ID, folder.ID))
	query := types.SessionListQuery{TenantID: 1, UserID: "alice", Source: "web", Keyword: "采购 10%", SearchMessages: true, PageSize: 1}
	items, total, err := repo.QueryPaged(ctx, &query)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, items, 1)
	require.Equal(t, titleMatch.ID, items[0].ID)
	query.Page = 2
	items, total, err = repo.QueryPaged(ctx, &query)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, items, 1)
	require.Equal(t, bodyMatch.ID, items[0].ID)
	require.Equal(t, "今天采购 10%", items[0].MatchedContent)
	visibleBody := query
	visibleBody.Page, visibleBody.Keyword = 1, "公开答案"
	items, total, err = repo.QueryPaged(ctx, &visibleBody)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, items, 1)
	require.Equal(t, "甲公开答案", items[0].MatchedContent)
	visibleBody.Keyword = "未闭合排除"
	items, total, err = repo.QueryPaged(ctx, &visibleBody)
	require.NoError(t, err)
	require.Zero(t, total)
	require.Empty(t, items)

	archivedAt, err := repo.SetArchived(ctx, 1, "alice", titleMatch.ID, true)
	require.NoError(t, err)
	require.NotNil(t, archivedAt)
	repeated, err := repo.SetArchived(ctx, 1, "alice", titleMatch.ID, true)
	require.NoError(t, err)
	require.True(t, archivedAt.Equal(*repeated))
	query.Page, query.FolderID = 1, &folder.ID
	items, total, err = repo.QueryPaged(ctx, &query)
	require.NoError(t, err)
	require.Zero(t, total)
	require.Empty(t, items)
	query.Archived = true
	items, total, err = repo.QueryPaged(ctx, &query)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, titleMatch.ID, items[0].ID)
	restored, err := repo.SetArchived(ctx, 1, "alice", titleMatch.ID, false)
	require.NoError(t, err)
	require.Nil(t, restored)
	saved, err := repo.Get(ctx, 1, "alice", titleMatch.ID)
	require.NoError(t, err)
	require.Nil(t, saved.ArchivedAt)
	require.Equal(t, folder.ID, *saved.FolderID)
	require.True(t, saved.IsPinned)
	require.True(t, prior.Equal(*saved.PinnedAt))
	require.True(t, prior.Equal(saved.UpdatedAt))
	require.NoError(t, repo.MoveToFolder(ctx, 1, "alice", titleMatch.ID, ""))
	saved, err = repo.Get(ctx, 1, "alice", titleMatch.ID)
	require.NoError(t, err)
	require.Nil(t, saved.FolderID)
}

func TestSessionProjectArchiveRetainsMembershipAndIndividualState(t *testing.T) {
	repo, db := newSessionRepositoryForTest(t)
	require.NoError(t, db.AutoMigrate(&testIMChannelSession{}, &types.Message{}))
	ctx := t.Context()
	folder := types.SessionFolder{ID: "project", TenantID: 1, UserID: "owner", Name: "进度"}
	require.NoError(t, repo.CreateFolder(ctx, &folder))
	current := types.Session{TenantID: 1, UserID: "owner", Title: "采购进度", IsPinned: true}
	alreadyArchived := types.Session{TenantID: 1, UserID: "owner", Title: "采购旧记录"}
	for _, row := range []*types.Session{&current, &alreadyArchived} {
		require.NoError(t, db.Create(row).Error)
		require.NoError(t, repo.MoveToFolder(ctx, 1, "owner", row.ID, folder.ID))
	}
	_, err := repo.SetArchived(ctx, 1, "owner", alreadyArchived.ID, true)
	require.NoError(t, err)
	yes, no := true, false
	_, err = repo.SetFolderState(ctx, 1, "member", folder.ID, &yes, &yes)
	require.Error(t, err)
	_, err = repo.SetFolderState(ctx, 2, "owner", folder.ID, &yes, &yes)
	require.Error(t, err)
	first, err := repo.SetFolderState(ctx, 1, "owner", folder.ID, &yes, &yes)
	require.NoError(t, err)
	require.NotNil(t, first.PinnedAt)
	require.NotNil(t, first.ArchivedAt)
	require.Error(t, repo.MoveToFolder(ctx, 1, "owner", current.ID, folder.ID))

	query := types.SessionListQuery{TenantID: 1, UserID: "owner", Source: "web", Keyword: "采购", SearchMessages: true}
	_, count, err := repo.QueryPaged(ctx, &query)
	require.NoError(t, err)
	require.Zero(t, count)
	query.Archived = true
	items, count, err := repo.QueryPaged(ctx, &query)
	require.NoError(t, err)
	require.EqualValues(t, 2, count)
	require.Len(t, items, 2)
	archivedAgain, err := repo.SetFolderState(ctx, 1, "owner", folder.ID, nil, &yes)
	require.NoError(t, err)
	require.True(t, first.ArchivedAt.Equal(*archivedAgain.ArchivedAt))
	restored, err := repo.SetFolderState(ctx, 1, "owner", folder.ID, nil, &no)
	require.NoError(t, err)
	require.Nil(t, restored.ArchivedAt)
	require.True(t, first.PinnedAt.Equal(*restored.PinnedAt))
	query.Archived = false
	items, count, err = repo.QueryPaged(ctx, &query)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	require.Equal(t, current.ID, items[0].ID)
	require.Equal(t, folder.ID, *items[0].FolderID)
	require.True(t, items[0].IsPinned)
	query.Archived = true
	items, count, err = repo.QueryPaged(ctx, &query)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	require.Equal(t, alreadyArchived.ID, items[0].ID)
}
