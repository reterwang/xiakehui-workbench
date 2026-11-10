package repository

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *userRepository) GetFeishuIdentity(ctx context.Context, clientID, tenantKey, openID string) (*types.FeishuIdentity, error) {
	var identity types.FeishuIdentity
	err := r.db.WithContext(ctx).Where("client_id = ? AND tenant_key = ? AND open_id = ?", clientID, tenantKey, openID).First(&identity).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &identity, err
}

func (r *userRepository) BindFeishuIdentity(ctx context.Context, identity *types.FeishuIdentity) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user types.User
		if err := tx.Where("id = ? AND is_active = ?", identity.UserID, true).First(&user).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(identity).Error; err != nil {
			return err
		}
		var stored types.FeishuIdentity
		if err := tx.Where("client_id = ? AND tenant_key = ? AND open_id = ?", identity.ClientID, identity.TenantKey, identity.OpenID).First(&stored).Error; err != nil {
			return err
		}
		if stored.UserID != identity.UserID {
			return errors.New("飞书身份已关联其他账号，请联系管理员核实")
		}
		return nil
	})
}
