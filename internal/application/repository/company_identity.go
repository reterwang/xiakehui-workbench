package repository

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *userRepository) GetCompanyIdentity(ctx context.Context, subject string) (*types.CompanyIdentity, error) {
	var v types.CompanyIdentity
	err := r.db.WithContext(ctx).Where("provider = ? AND subject = ?", "uniqueauth", subject).First(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &v, err
}

func (r *userRepository) BindCompanyIdentity(ctx context.Context, v *types.CompanyIdentity) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user types.User
		if err := tx.Where("id = ? AND is_active = ?", v.UserID, true).First(&user).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(v).Error; err != nil {
			return err
		}
		var stored types.CompanyIdentity
		if err := tx.Where("provider = ? AND subject = ?", v.Provider, v.Subject).First(&stored).Error; err != nil {
			return err
		}
		if stored.UserID != v.UserID {
			return errors.New("公司身份已绑定其他账号")
		}
		return nil
	})
}
