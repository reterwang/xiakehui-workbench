package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestWikiReviewPublishedIsolationAndDecisions(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.WikiFolder{}, &types.WikiPage{}, &types.WikiPageRevision{}))
	repo := repository.NewWikiPageRepository(db)
	svc := NewWikiPageService(repo, nil, nil, nil, nil, nil).(*wikiPageService)
	ctx := types.WithCaller(context.Background(), types.Caller{TenantID: 1, UserID: "viewer-reviewer", Role: types.TenantRoleViewer})
	reviewCtx := types.WithWikiReviewAccess(ctx)
	page, err := svc.CreatePage(ctx, &types.WikiPage{TenantID: 1, KnowledgeBaseID: "kb", Slug: "concept/frequency", PageType: "concept", Title: "频控", Content: "每小时2条", Summary: "原摘要"})
	require.NoError(t, err)
	require.Equal(t, 1, page.Version) // first creation is intentionally exempt
	for i, source := range []string{types.WikiEditSourcePipeline, types.WikiEditSourceUser, types.WikiEditSourceAgent} {
		draft, loadErr := svc.GetWikiEditingPage(ctx, "kb", page.Slug)
		require.NoError(t, loadErr)
		draft.Content = fmt.Sprintf("修订%d每小时%d条", i, i+3)
		draft.Summary = "新摘要"
		draft.SourceRefs = types.StringArray{"source|PRD v0.09"}
		page, err = svc.UpdatePage(types.WithWikiEditSource(ctx, source), draft)
		require.NoError(t, err)
		require.Equal(t, 1, page.Version)
		require.Equal(t, i+2, page.ReviewVersion)
		require.Equal(t, "每小时2条", page.Content)
		read, readErr := svc.GetPageBySlug(ctx, "kb", page.Slug)
		require.NoError(t, readErr)
		require.Equal(t, "原摘要", read.Summary)
		hits, searchErr := svc.SearchPages(ctx, "kb", "修订", 20)
		require.NoError(t, searchErr)
		require.Empty(t, hits)
		_, readErr = svc.GetRevision(ctx, "kb", page.Slug, page.ReviewVersion)
		require.ErrorIs(t, readErr, repository.ErrWikiPageNotFound) // retrieval never sees proposals
	}
	changes, err := svc.ListWikiChanges(ctx, "kb", "pending", 30, 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, changes.Total)
	revs, err := svc.ListRevisions(reviewCtx, "kb", page.Slug, 50, 0)
	require.NoError(t, err)
	require.Len(t, revs.Revisions, 3)
	require.Equal(t, "superseded", revs.Revisions[1].ReviewState)
	// A link decorator working from published text must not erase the proposal.
	decorated, err := svc.GetPageBySlug(ctx, "kb", page.Slug)
	require.NoError(t, err)
	decorated.Content += " [[concept/other]]"
	require.NoError(t, svc.UpdateAutoLinkedContent(ctx, decorated))
	preserved, err := svc.GetWikiEditingPage(ctx, "kb", page.Slug)
	require.NoError(t, err)
	require.Equal(t, 4, preserved.ReviewVersion)
	require.Contains(t, preserved.Content, "修订2")
	proposal, err := svc.GetRevision(reviewCtx, "kb", page.Slug, 4)
	require.NoError(t, err)
	require.Equal(t, types.StringArray{"source|PRD v0.09"}, proposal.SourceRefs)
	_, err = svc.ReviewWikiRevision(ctx, "kb", types.WikiReviewRequest{Slug: page.Slug, Version: 2, PublishedVersion: 1, Action: "approve"})
	require.ErrorIs(t, err, repository.ErrWikiPageConflict)
	_, err = svc.ReviewWikiRevision(ctx, "kb", types.WikiReviewRequest{Slug: page.Slug, Version: 4, PublishedVersion: 1, Action: "reject"})
	require.Error(t, err)
	page, err = svc.ReviewWikiRevision(ctx, "kb", types.WikiReviewRequest{Slug: page.Slug, Version: 4, PublishedVersion: 1, Action: "reject", Reason: "请核实"})
	require.NoError(t, err)
	require.Equal(t, "每小时2条", page.Content)
	draft, err := svc.GetWikiEditingPage(ctx, "kb", page.Slug)
	require.NoError(t, err)
	draft.Content = "确认每小时3条"
	page, err = svc.UpdatePage(types.WithWikiEditSource(ctx, types.WikiEditSourceUser), draft)
	require.NoError(t, err)
	require.Equal(t, 5, page.ReviewVersion)
	other := types.WithCaller(ctx, types.Caller{TenantID: 2, UserID: "outsider"})
	_, err = svc.ReviewWikiRevision(other, "kb", types.WikiReviewRequest{Slug: page.Slug, Version: 5, PublishedVersion: 1, Action: "approve"})
	require.Error(t, err)
	// A failed publish rolls back both the decision and published body.
	require.NoError(t, db.Exec("CREATE TRIGGER fail_publish BEFORE UPDATE OF content ON wiki_pages BEGIN SELECT RAISE(ABORT, 'publish failed'); END").Error)
	_, err = svc.ReviewWikiRevision(ctx, "kb", types.WikiReviewRequest{Slug: page.Slug, Version: 5, PublishedVersion: 1, Action: "approve"})
	require.Error(t, err)
	still, err := svc.GetPageBySlug(ctx, "kb", page.Slug)
	require.NoError(t, err)
	require.Equal(t, "pending", still.ReviewState)
	require.Equal(t, "每小时2条", still.Content)
	require.NoError(t, db.Exec("DROP TRIGGER fail_publish").Error)
	page, err = svc.ReviewWikiRevision(ctx, "kb", types.WikiReviewRequest{Slug: page.Slug, Version: 5, PublishedVersion: 1, Action: "approve"})
	require.NoError(t, err)
	require.Equal(t, "确认每小时3条", page.Content)
	require.Equal(t, 5, page.Version)
	approved, err := svc.GetRevision(reviewCtx, "kb", page.Slug, 5)
	require.NoError(t, err)
	require.Equal(t, "viewer-reviewer", approved.ReviewerID)
	require.NotNil(t, approved.ReviewedAt)
	_, err = svc.ReviewWikiRevision(ctx, "kb", types.WikiReviewRequest{Slug: page.Slug, Version: 5, PublishedVersion: 1, Action: "approve"})
	require.ErrorIs(t, err, repository.ErrWikiPageConflict)
	// A revert also proposes a revision and keeps the current publication.
	page, err = svc.RevertPageToVersion(ctx, "kb", page.Slug, 1)
	require.NoError(t, err)
	require.Equal(t, 5, page.Version)
	require.Equal(t, 6, page.ReviewVersion)
	require.Equal(t, "确认每小时3条", page.Content)
}

func TestWikiReviewConcurrentDecisions(t *testing.T) {
	backlinkBackends(t, func(t *testing.T, h backlinkHarness) {
		ctx := types.WithCaller(context.Background(), types.Caller{TenantID: backlinkTestTenant, UserID: "reviewer"})
		page := seedBacklinkPage(t, h, "concept/rule", "原规则", nil, nil)
		page.Title, page.Content = "新规则标题", "新规则"
		pending, err := h.svc.UpdatePage(ctx, page)
		require.NoError(t, err)
		req := types.WikiReviewRequest{Slug: page.Slug, Version: pending.ReviewVersion, PublishedVersion: pending.Version, Action: "approve"}
		start := make(chan struct{})
		results := make(chan error, 2)
		for i := 0; i < 2; i++ {
			go func() {
				<-start
				_, err := h.svc.(interfaces.WikiReviewService).ReviewWikiRevision(ctx, backlinkTestKB, req)
				results <- err
			}()
		}
		close(start)
		first, second := <-results, <-results
		require.True(t, (first == nil && errors.Is(second, repository.ErrWikiPageConflict)) || (second == nil && errors.Is(first, repository.ErrWikiPageConflict)), "exactly one reviewer publishes: %v / %v", first, second)
		stored, err := h.repo.GetBySlug(ctx, backlinkTestKB, page.Slug)
		require.NoError(t, err)
		require.Equal(t, "新规则", stored.Content)
		require.Contains(t, stored.WikiPath, "新规则标题")
	})
}

func TestWikiReviewSchemaUpgradePreservesLegacyPages(t *testing.T) {
	backlinkBackends(t, func(t *testing.T, h backlinkHarness) {
		page := seedBacklinkPage(t, h, "concept/legacy", "升级前正文", nil, nil)
		for _, column := range []string{"review_version", "review_state"} {
			require.NoError(t, h.db.Exec("ALTER TABLE wiki_pages DROP COLUMN "+column).Error)
		}
		for _, column := range []string{"review_state", "reviewer_id", "reviewed_at", "review_reason", "candidate_snapshot"} {
			require.NoError(t, h.db.Exec("ALTER TABLE wiki_page_revisions DROP COLUMN "+column).Error)
		}
		dir, version := "sqlite", "000055"
		if h.db.Dialector.Name() == "postgres" {
			dir, version = "versioned", "000138"
		}
		base := filepath.Join("..", "..", "..", "migrations", dir, version+"_wiki_revision_review")
		up, err := os.ReadFile(base + ".up.sql")
		require.NoError(t, err)
		require.NoError(t, h.db.Exec(string(up)).Error)
		legacy, err := h.repo.GetBySlug(context.Background(), backlinkTestKB, page.Slug)
		require.NoError(t, err)
		require.Equal(t, page.Version, legacy.Version)
		require.Equal(t, "升级前正文", legacy.Content)
		require.Zero(t, legacy.ReviewVersion)
		legacy.Content = "升级后修订"
		pending, err := h.svc.UpdatePage(context.Background(), legacy)
		require.NoError(t, err)
		require.Equal(t, "pending", pending.ReviewState)
		require.Equal(t, "升级前正文", pending.Content)
		down, err := os.ReadFile(base + ".down.sql")
		require.NoError(t, err)
		require.NoError(t, h.db.Exec(string(down)).Error)
		require.False(t, h.db.Migrator().HasColumn(&types.WikiPage{}, "review_version"))
	})
}
