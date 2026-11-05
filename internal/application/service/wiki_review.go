package service

import (
	"context"
	"errors"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// Editing/generation reads the latest proposal; ordinary page reads, search,
// graph and agent retrieval continue to read only the published projection.
func (s *wikiPageService) GetWikiEditingPage(ctx context.Context, kbID, slug string) (*types.WikiPage, error) {
	page, err := s.repo.GetBySlug(ctx, kbID, slug)
	if err != nil {
		return nil, err
	}
	if repo, ok := s.repo.(interfaces.WikiReviewRepository); ok {
		return repo.GetWikiDraft(ctx, page)
	}
	return page, nil
}

func (s *wikiPageService) ListWikiChanges(ctx context.Context, kbID, state string, limit, offset int) (*types.WikiChangeList, error) {
	if state != "" && state != "pending" && state != "rejected" && state != "approved" {
		return nil, errors.New("无效的审核状态")
	}
	if limit < 1 || limit > 100 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}
	return s.repo.(interfaces.WikiReviewRepository).ListWikiChanges(ctx, kbID, state, limit, offset)
}

func (s *wikiPageService) ReviewWikiRevision(ctx context.Context, kbID string, req types.WikiReviewRequest) (*types.WikiPage, error) {
	if req.Action != "approve" && req.Action != "reject" {
		return nil, errors.New("无效的审核操作")
	}
	if req.Action == "reject" && strings.TrimSpace(req.Reason) == "" {
		return nil, errors.New("请填写退回原因")
	}
	if req.Action == "approve" {
		req.Reason = ""
	}
	caller := types.CallerFromContext(ctx)
	previous, err := s.repo.GetBySlug(ctx, kbID, req.Slug)
	if err != nil {
		return nil, err
	}
	if caller.UserID == "" || caller.TenantID != previous.TenantID {
		return nil, errors.New("仅所属空间成员可以审核")
	}
	updated, err := s.repo.(interfaces.WikiReviewRepository).ReviewWikiRevision(ctx, kbID, req, caller.UserID)
	if err != nil {
		return nil, err
	}
	if req.Action == "approve" {
		s.syncInLinks(ctx, updated.TenantID, kbID, updated.Slug, previous.OutLinks, updated.OutLinks)
	}
	return updated, nil
}
