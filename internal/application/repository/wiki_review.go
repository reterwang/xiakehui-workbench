package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func visibleWikiRevisions(q *gorm.DB, ctx context.Context) *gorm.DB {
	caller := types.CallerFromContext(ctx)
	if types.WikiReviewAccessFromContext(ctx) && caller.UserID != "" && caller.TenantID > 0 {
		return q.Where("(review_state IN ('', 'approved') OR tenant_id = ?)", caller.TenantID)
	}
	return q.Where("review_state IN ('', 'approved')")
}

func wikiReviewSnapshot(p *types.WikiPage) *types.WikiPageRevision {
	return &types.WikiPageRevision{
		ID: uuid.NewString(), TenantID: p.TenantID, KnowledgeBaseID: p.KnowledgeBaseID,
		PageID: p.ID, Slug: p.Slug, Version: p.Version, Title: p.Title,
		PageType: p.PageType, Status: p.Status, Content: p.Content, Summary: p.Summary,
		Aliases: p.Aliases, EditSource: types.NormalizeWikiEditSource(p.LastEditSource),
		EditorID: p.LastEditorID, EditedAt: p.UpdatedAt, CreatedAt: time.Now(),
	}
}

func (r *wikiPageRepository) SubmitWikiRevision(ctx context.Context, published, candidate *types.WikiPage) (*types.WikiPage, error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current types.WikiPage
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id = ?", published.ID).Error; err != nil {
			return err
		}
		if current.Version != published.Version || current.ReviewVersion != published.ReviewVersion {
			return ErrWikiPageConflict
		}
		candidate.Version = max(current.Version, current.ReviewVersion) + 1
		candidate.ReviewVersion = candidate.Version
		candidate.ReviewState = "pending"
		payload, err := json.Marshal(candidate)
		if err != nil {
			return err
		}
		rev := wikiReviewSnapshot(candidate)
		rev.ReviewState = "pending"
		rev.CandidateSnapshot = string(payload)
		// Keep the published baseline and every intermediate proposal in the
		// existing ledger. Never overwrite an earlier review decision.
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "page_id"}, {Name: "version"}}, DoNothing: true}).Create(wikiReviewSnapshot(&current)).Error; err != nil {
			return err
		}
		if err := tx.Model(&types.WikiPageRevision{}).Where("page_id = ? AND review_state = ?", current.ID, "pending").Update("review_state", "superseded").Error; err != nil {
			return err
		}
		if err := tx.Create(rev).Error; err != nil {
			return err
		}
		result := tx.Model(&types.WikiPage{}).Where("id = ? AND version = ? AND review_version = ?", current.ID, current.Version, current.ReviewVersion).
			Updates(map[string]interface{}{"review_version": candidate.Version, "review_state": "pending"})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrWikiPageConflict
		}
		published.ReviewVersion, published.ReviewState = candidate.Version, "pending"
		return nil
	})
	return published, err
}

func (r *wikiPageRepository) GetWikiDraft(ctx context.Context, page *types.WikiPage) (*types.WikiPage, error) {
	if page.ReviewVersion <= page.Version || page.ReviewState == "approved" {
		return page, nil
	}
	var rev types.WikiPageRevision
	if err := r.db.WithContext(ctx).Where("page_id = ? AND version = ?", page.ID, page.ReviewVersion).First(&rev).Error; err != nil {
		return nil, err
	}
	var draft types.WikiPage
	if err := json.Unmarshal([]byte(rev.CandidateSnapshot), &draft); err != nil {
		return nil, err
	}
	draft.ReviewVersion, draft.ReviewState = page.ReviewVersion, page.ReviewState
	draft.Version = page.Version
	return &draft, nil
}

func (r *wikiPageRepository) ReviewWikiRevision(ctx context.Context, kbID string, req types.WikiReviewRequest, reviewer string) (*types.WikiPage, error) {
	var published types.WikiPage
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("knowledge_base_id = ? AND slug = ?", kbID, req.Slug).First(&published).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrWikiPageNotFound
			}
			return err
		}
		if published.Version != req.PublishedVersion || published.ReviewVersion != req.Version || published.ReviewState != "pending" {
			return ErrWikiPageConflict
		}
		var rev types.WikiPageRevision
		if err := tx.Where("page_id = ? AND version = ? AND review_state = ?", published.ID, req.Version, "pending").First(&rev).Error; err != nil {
			return err
		}
		now := time.Now()
		state := "rejected"
		if req.Action == "approve" {
			var candidate types.WikiPage
			if err := json.Unmarshal([]byte(rev.CandidateSnapshot), &candidate); err != nil {
				return err
			}
			// Directory moves and backlinks may have changed while reviewing.
			candidate.InLinks = published.InLinks
			candidate.FolderID, candidate.CategoryPath = published.FolderID, published.CategoryPath
			path := append([]string{candidate.PageType}, candidate.CategoryPath...)
			display := strings.TrimSpace(candidate.Title)
			if display == "" {
				display = candidate.Slug
			}
			candidate.WikiPath = strings.Join(append(path, display), "/")
			candidate.Depth, candidate.SortOrder = published.Depth, published.SortOrder
			candidate.Version = published.Version
			candidate.UpdatedAt = now
			if err := updateWikiPageRow(tx, &candidate); err != nil {
				return err
			}
			if err := tx.Model(&types.WikiPage{}).Where("id = ?", published.ID).Update("version", req.Version).Error; err != nil {
				return err
			}
			candidate.Version = req.Version
			published = candidate
			state = "approved"
		} else if req.Action != "reject" || strings.TrimSpace(req.Reason) == "" {
			return fmt.Errorf("退回时必须填写原因")
		}
		result := tx.Model(&types.WikiPageRevision{}).Where("id = ? AND review_state = ?", rev.ID, "pending").Updates(map[string]interface{}{
			"review_state": state, "reviewer_id": reviewer, "reviewed_at": now, "review_reason": strings.TrimSpace(req.Reason),
		})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrWikiPageConflict
		}
		published.ReviewVersion, published.ReviewState = req.Version, state
		return tx.Model(&types.WikiPage{}).Where("id = ?", published.ID).Updates(map[string]interface{}{"review_state": state, "review_version": req.Version}).Error
	})
	return &published, err
}

func (r *wikiPageRepository) ListWikiChanges(ctx context.Context, kbID, state string, limit, offset int) (*types.WikiChangeList, error) {
	q := r.db.WithContext(ctx).Model(&types.WikiPage{}).Where("knowledge_base_id = ? AND review_version > 0", kbID)
	if state != "" {
		q = q.Where("review_state = ?", state)
	}
	var result types.WikiChangeList
	if err := q.Count(&result.Total).Error; err != nil {
		return nil, err
	}
	result.Pages = []*types.WikiPage{}
	// Page bodies stay in the published reader / revision detail, not the list.
	err := q.Omit("content", "page_metadata").Order("review_version DESC, id ASC").Limit(limit).Offset(offset).Find(&result.Pages).Error
	return &result, err
}
