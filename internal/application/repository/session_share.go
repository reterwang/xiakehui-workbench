package repository

import (
	"context"
	"slices"
	"strings"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const activeConversationMember = `EXISTS (SELECT 1 FROM tenant_members member
	WHERE member.tenant_id = s.tenant_id AND member.user_id = ? AND member.status = ? AND member.deleted_at IS NULL)`

func shareableConversation(db *gorm.DB, tenantID uint64, userID, sessionID string) *gorm.DB {
	return ownedWebConversation(db, tenantID, userID, sessionID).
		Where(activeConversationMember, userID, types.TenantMemberStatusActive)
}

func getConversationTitle(query *gorm.DB) (string, error) {
	var session types.Session
	result := query.Select("s.id, s.title").Limit(1).Find(&session)
	if result.Error != nil {
		return "", result.Error
	}
	if result.RowsAffected == 0 {
		return "", apperrors.ErrSessionNotFound
	}
	return session.Title, nil
}

func (r *sessionRepository) GetShare(ctx context.Context, tenantID uint64, userID, sessionID string) (*types.SessionShareInfo, error) {
	db := r.db.WithContext(ctx)
	if _, err := getConversationTitle(shareableConversation(db, tenantID, userID, sessionID)); err != nil {
		return nil, err
	}
	return findShareInfo(db, tenantID, userID, sessionID)
}

func findShareInfo(db *gorm.DB, tenantID uint64, userID, sessionID string) (*types.SessionShareInfo, error) {
	var share types.SessionShareInfo
	result := db.Table("session_shares").Select("id, created_at").
		Where("owner_id = ? AND session_id IN (?)", userID, shareableConversation(db, tenantID, userID, sessionID).Select("s.id")).
		Limit(1).Find(&share)
	if result.Error != nil || result.RowsAffected == 0 {
		return nil, result.Error
	}
	return &share, nil
}

func (r *sessionRepository) CreateShare(ctx context.Context, tenantID uint64, userID, sessionID string) (*types.SessionShareInfo, error) {
	var info *types.SessionShareInfo
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		owned := shareableConversation(tx, tenantID, userID, sessionID)
		title, err := getConversationTitle(owned.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "s"}}))
		if err != nil {
			return err
		}
		info, err = findShareInfo(tx, tenantID, userID, sessionID)
		if err != nil || info != nil {
			return err
		}
		messages, err := snapshotConversation(tx, sessionID)
		if err != nil {
			return err
		}
		share := types.SessionShare{
			SessionShareInfo: types.SessionShareInfo{ID: uuid.NewString()},
			SessionID:        sessionID,
			OwnerID:          userID,
			Snapshot:         types.SessionTranscript{Title: title, Messages: messages},
		}
		if err := tx.Where("session_id = ? AND owner_id <> ?", sessionID, userID).Delete(&types.SessionShare{}).Error; err != nil {
			return err
		}
		if err := tx.Create(&share).Error; err != nil {
			return err
		}
		info = &share.SessionShareInfo
		return nil
	})
	return info, err
}

func (r *sessionRepository) RevokeShare(ctx context.Context, tenantID uint64, userID, sessionID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		owned := shareableConversation(tx, tenantID, userID, sessionID)
		if _, err := getConversationTitle(owned.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: "s"}})); err != nil {
			return err
		}
		return tx.Where("session_id = ?", sessionID).Delete(&types.SessionShare{}).Error
	})
}

func (r *sessionRepository) ReadShare(ctx context.Context, tenantID uint64, userID, shareID string) (*types.SessionShare, error) {
	var share types.SessionShare
	query := webConversations(r.db.WithContext(ctx)).Select("shared.*").
		Joins("JOIN session_shares shared ON shared.session_id = s.id AND shared.owner_id = s.user_id").
		Where("shared.id = ?", shareID).
		Where(activeConversationMember, userID, types.TenantMemberStatusActive)
	if tenantID != 0 {
		query = query.Where("s.tenant_id = ?", tenantID)
	}
	result := query.Limit(1).Find(&share)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, apperrors.NewNotFoundError("session share not found")
	}
	return &share, nil
}

func (r *sessionRepository) CheckWebConversationMember(ctx context.Context, tenantID uint64, userID, sessionID string) error {
	_, err := getConversationTitle(shareableConversation(r.db.WithContext(ctx), tenantID, userID, sessionID))
	return err
}

func conversationMessages(db *gorm.DB) *gorm.DB {
	return db.Table("messages").Where("messages.deleted_at IS NULL AND (role = 'user' OR (role = 'assistant' AND is_completed = ?))", true)
}

func snapshotConversation(db *gorm.DB, sessionID string) ([]types.SessionTranscriptMessage, error) {
	const maxMessages = 500
	const maxBytes = 512 * 1024
	content := sessionSearchMessageText(db.Dialector.Name() == "postgres")
	rows, err := conversationMessages(db).Select("role, COALESCE(SUBSTR("+content+", 1, ?), '') AS content", maxBytes+1).
		Where("session_id = ?", sessionID).Order("created_at, id").Limit(maxMessages + 1).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages := make([]types.SessionTranscriptMessage, 0)
	size, count := 0, 0
	for rows.Next() {
		var message types.SessionTranscriptMessage
		if err := rows.Scan(&message.Role, &message.Content); err != nil {
			return nil, err
		}
		size += len(message.Content)
		count++
		if size > maxBytes || count > maxMessages {
			return nil, apperrors.NewBadRequestError("conversation exceeds the share snapshot limit")
		}
		message.Content = strings.TrimSpace(message.Content)
		if message.Content != "" {
			messages = append(messages, message)
		}
	}
	return messages, rows.Err()
}

func (r *sessionRepository) ReadOwnedTranscript(ctx context.Context, tenantID uint64, userID, sessionID string) (*types.SessionTranscript, error) {
	db := r.db.WithContext(ctx)
	title, err := getConversationTitle(shareableConversation(db, tenantID, userID, sessionID))
	if err != nil {
		return nil, err
	}
	content := sessionSearchMessageText(db.Dialector.Name() == "postgres")
	var messages []types.SessionTranscriptMessage
	if err := conversationMessages(db).Select("role, SUBSTR("+content+", 1, 4000) AS content").
		Where("session_id IN (?)", shareableConversation(db, tenantID, userID, sessionID).Select("s.id")).
		Order("created_at DESC, id DESC").Limit(24).Find(&messages).Error; err != nil {
		return nil, err
	}
	slices.Reverse(messages)
	return &types.SessionTranscript{Title: title, Messages: messages}, nil
}
