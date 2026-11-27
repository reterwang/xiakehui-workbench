package repository

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// ExistingPersonalSessionIDs finds existing ordinary sessions belonging to this user and workspace.
func ExistingPersonalSessionIDs(
	ctx context.Context, db *gorm.DB, tenantID uint64, userID string, ids []string,
) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var existing []string
	err := db.WithContext(ctx).Model(&types.Session{}).
		Where("tenant_id = ? AND user_id = ? AND kind = '' AND id IN ?", tenantID, userID, ids).
		Pluck("id", &existing).Error
	return existing, err
}

// CreateImportedSession atomically writes a normal session and its history, retaining the supplied IDs and times.
func CreateImportedSession(
	ctx context.Context, db *gorm.DB, session *types.Session, messages []types.Message,
) (bool, error) {
	created := false
	err := db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).
		Transaction(func(tx *gorm.DB) error {
			if err := lockLiveWebUser(tx, session.UserID); err != nil {
				return err
			}
			withoutHooks := tx.Session(&gorm.Session{SkipHooks: true})
			insert := withoutHooks.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "id"}}, DoNothing: true,
			}).Create(session)
			if insert.Error != nil {
				return insert.Error
			}
			if insert.RowsAffected == 0 {
				var existing types.Session
				err := tx.Select("id").Where("id = ? AND tenant_id = ? AND user_id = ? AND kind = ''",
					session.ID, session.TenantID, session.UserID).Take(&existing).Error
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return errors.New("cannot reuse imported session id")
				}
				return err
			}
			if err := withoutHooks.CreateInBatches(messages, 100).Error; err != nil {
				return err
			}
			created = true
			return nil
		})
	return created && err == nil, err
}
