package repository

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PlatformInfrastructure fixes the configuration source independently of the
// administrator's currently selected workspace. Resource ownership stays local.
type PlatformInfrastructure struct {
	ID       uint64 `gorm:"primaryKey"`
	TenantID uint64
}

func PreparePlatformInfrastructure(db *gorm.DB) error {
	_, err := PlatformInfrastructureTenant(db, 0)
	return err
}

// PlatformInfrastructureTenant returns the pinned administrator home workspace.
// A fresh installation can have no administrator yet; initialization is retried
// after the first administrator signs up. No credentials are copied or moved.
func PlatformInfrastructureTenant(db *gorm.DB, fallback uint64) (uint64, error) {
	if !db.Migrator().HasTable(&PlatformInfrastructure{}) {
		return fallback, nil // focused tests and databases before migration
	}
	var state PlatformInfrastructure
	err := db.First(&state, 1).Error
	if err == nil {
		return state.TenantID, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, err
	}
	var user types.User
	err = db.Select("users.*").Joins("JOIN tenants ON tenants.id = users.tenant_id AND tenants.deleted_at IS NULL").Where("users.is_system_admin = ? AND users.tenant_id > 0", true).Order("users.created_at ASC, users.id ASC").First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fallback, nil
	}
	if err != nil {
		return 0, err
	}
	state = PlatformInfrastructure{ID: 1, TenantID: user.TenantID}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&state).Error; err != nil {
		return 0, err
	}
	if err := db.First(&state, 1).Error; err != nil {
		return 0, err
	}
	return state.TenantID, nil
}

func platformInfrastructureScope(ctx context.Context, db *gorm.DB, tenantID uint64) (uint64, error) {
	return PlatformInfrastructureTenant(db.WithContext(ctx), tenantID)
}

func applyPlatformInfrastructure(db *gorm.DB, tenant *types.Tenant) error {
	id, err := PlatformInfrastructureTenant(db, tenant.ID)
	if err != nil || id == tenant.ID {
		return err
	}
	var source types.Tenant
	if err := db.First(&source, id).Error; err != nil {
		return err
	}
	tenant.WebSearchConfig = source.WebSearchConfig
	tenant.ParserEngineConfig = source.ParserEngineConfig
	tenant.StorageEngineConfig = source.StorageEngineConfig
	tenant.DefaultStorageBackendID = source.DefaultStorageBackendID
	tenant.RetrieverEngines = source.RetrieverEngines
	return nil
}
