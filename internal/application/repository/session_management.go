package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func sessionSearchMessageText(postgres bool) string {
	const visibleBody = `CASE WHEN messages.role = 'assistant' AND INSTR(LOWER(messages.content), '<think>') > 0 THEN (
		WITH RECURSIVE answer(visible, remaining, in_think) AS (
			SELECT CAST('' AS TEXT), messages.content, 0
			UNION ALL
			SELECT visible || CASE WHEN in_think = 0 THEN SUBSTR(remaining, 1, INSTR(LOWER(remaining), '<think>') - 1) ELSE '' END,
				CASE WHEN in_think = 0 THEN SUBSTR(remaining, INSTR(LOWER(remaining), '<think>') + 7)
					WHEN INSTR(LOWER(remaining), '</think>') > 0 THEN SUBSTR(remaining, INSTR(LOWER(remaining), '</think>') + 8)
					ELSE '' END,
				1 - in_think
			FROM answer WHERE in_think = 1 OR INSTR(LOWER(remaining), '<think>') > 0
		)
		SELECT visible || remaining FROM answer WHERE in_think = 0 AND INSTR(LOWER(remaining), '<think>') = 0
	) ELSE messages.content END`
	if postgres {
		return strings.ReplaceAll(visibleBody, "INSTR(", "STRPOS(")
	}
	return visibleBody
}

func webConversations(db *gorm.DB) *gorm.DB {
	return db.Table("sessions AS s").
		Joins("LEFT JOIN im_channel_sessions ics ON ics.session_id = s.id").
		Where("s.user_id <> '' AND s.kind = '' AND s.deleted_at IS NULL").
		Where("(s.description IS NULL OR s.description NOT LIKE ?)", types.SkillMaintenanceSessionMarker+"%").
		Where(webSessionPredicate, webSessionPredicateArgs()...)
}

func ownedWebConversation(db *gorm.DB, tenantID uint64, userID, id string) *gorm.DB {
	return webConversations(db).Where("s.id = ? AND s.tenant_id = ? AND s.user_id = ?", id, tenantID, userID)
}

func ownedWebSessionUpdate(db *gorm.DB, tenantID uint64, userID, id string) *gorm.DB {
	ids := ownedWebConversation(db.Session(&gorm.Session{NewDB: true}), tenantID, userID, id).Select("s.id")
	return db.Where("id IN (?)", ids)
}

func (r *sessionRepository) SetArchived(ctx context.Context, tenantID uint64, userID, id string, archived bool) (*time.Time, error) {
	var updated types.Session
	var value any
	if archived {
		value = gorm.Expr("COALESCE(archived_at, ?)", time.Now().UTC())
	}
	result := ownedWebSessionUpdate(r.db.WithContext(ctx).Model(&updated), tenantID, userID, id).
		Clauses(clause.Returning{Columns: []clause.Column{{Name: "archived_at"}}}).
		UpdateColumn("archived_at", value)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, apperrors.ErrSessionNotFound
	}
	return updated.ArchivedAt, nil
}

func (r *sessionRepository) MoveToFolder(ctx context.Context, tenantID uint64, userID, id, folderID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var value *string
		if folderID != "" {
			var folder types.SessionFolder
			err := ownedSessionFolders(tx, tenantID, userID).Clauses(clause.Locking{Strength: "SHARE"}).
				First(&folder, "id = ? AND archived_at IS NULL", folderID).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperrors.NewNotFoundError("session folder not found")
			}
			if err != nil {
				return err
			}
			value = &folder.ID
		}
		result := ownedWebSessionUpdate(tx.Model(&types.Session{}), tenantID, userID, id).
			UpdateColumn("folder_id", value)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return apperrors.ErrSessionNotFound
		}
		return nil
	})
}

func ownedSessionFolders(db *gorm.DB, tenantID uint64, userID string) *gorm.DB {
	return db.Model(&types.SessionFolder{}).Where("tenant_id = ? AND user_id = ? AND user_id <> ''", tenantID, userID)
}

func (r *sessionRepository) ListFolders(ctx context.Context, tenantID uint64, userID string) ([]types.SessionFolder, error) {
	folders := make([]types.SessionFolder, 0)
	err := ownedSessionFolders(r.db.WithContext(ctx), tenantID, userID).Order("name, id").Find(&folders).Error
	return folders, err
}

func (r *sessionRepository) CreateFolder(ctx context.Context, folder *types.SessionFolder) error {
	return r.db.WithContext(ctx).Create(folder).Error
}

func (r *sessionRepository) RenameFolder(ctx context.Context, tenantID uint64, userID, id, name string) error {
	result := ownedSessionFolders(r.db.WithContext(ctx), tenantID, userID).Where("id = ?", id).Update("name", name)
	return sessionFolderWriteError(result)
}

func (r *sessionRepository) SetFolderState(ctx context.Context, tenantID uint64, userID, id string, pinned, archived *bool) (*types.SessionFolder, error) {
	var updated types.SessionFolder
	updates := make(map[string]any, 2)
	for column, enabled := range map[string]*bool{"pinned_at": pinned, "archived_at": archived} {
		if enabled == nil {
			continue
		}
		if *enabled {
			updates[column] = gorm.Expr("COALESCE("+column+", ?)", time.Now().UTC())
		} else {
			updates[column] = nil
		}
	}
	result := ownedSessionFolders(r.db.WithContext(ctx), tenantID, userID).Model(&updated).
		Where("id = ?", id).Clauses(clause.Returning{}).UpdateColumns(updates)
	if err := sessionFolderWriteError(result); err != nil {
		return nil, err
	}
	return &updated, nil
}

func (r *sessionRepository) DeleteFolder(ctx context.Context, tenantID uint64, userID, id string) error {
	result := ownedSessionFolders(r.db.WithContext(ctx), tenantID, userID).Where("id = ?", id).Delete(&types.SessionFolder{})
	return sessionFolderWriteError(result)
}

func sessionFolderWriteError(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return apperrors.NewNotFoundError("session folder not found")
	}
	return nil
}
