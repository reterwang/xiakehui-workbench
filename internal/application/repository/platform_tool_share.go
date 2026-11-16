package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PlatformToolSource pins the explicitly selected root workspace independently
// of the global sandbox/configuration source and the current browsing workspace.
type PlatformToolSource struct {
	ID       uint64 `gorm:"primaryKey"`
	TenantID uint64
}

func platformToolSource(db *gorm.DB) (uint64, error) {
	var state PlatformToolSource
	err := db.First(&state, 1).Error
	if err == nil {
		return state.TenantID, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, err
	}
	var root types.User
	err = db.Select("users.*").Joins("JOIN tenants t ON t.id = users.tenant_id AND t.deleted_at IS NULL").
		Where("users.username = ? AND users.is_system_admin = ? AND users.is_active = ?", "root", true, true).
		Order("users.created_at, users.id").First(&root).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	state = PlatformToolSource{ID: 1, TenantID: root.TenantID}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&state).Error; err != nil {
		return 0, err
	}
	err = db.First(&state, 1).Error
	return state.TenantID, err
}

// Serialize organization/resource creation on the pinned source row. Both the
// new definition and its grants commit together; concurrent creates cannot
// each miss the other. Reads and restarts never recreate cancelled grants.
func createWithPlatformToolShares(ctx context.Context, db *gorm.DB, tenant uint64, create func(*gorm.DB, uint64) error) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if !tx.Migrator().HasTable(&PlatformToolSource{}) || !tx.Migrator().HasTable(&types.ToolShare{}) {
			return create(tx, 0)
		}
		source, err := platformToolSource(tx)
		if err != nil {
			return err
		}
		if source == 0 || (tenant != 0 && tenant != source) {
			return create(tx, 0)
		}
		var state PlatformToolSource
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&state, 1).Error; err != nil {
			return err
		}
		return create(tx, state.TenantID)
	})
}

func platformToolShareActor(tx *gorm.DB, source uint64) (string, error) {
	var user types.User
	q := tx.Where("tenant_id = ? AND is_system_admin = ? AND is_active = ?", source, true, true)
	if id, ok := types.UserIDFromContext(tx.Statement.Context); ok {
		if err := q.Session(&gorm.Session{}).First(&user, "id = ?", id).Error; err == nil {
			return user.ID, nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return "", err
		}
	}
	err := q.Order("created_at, id").First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	return user.ID, err
}

func sharePlatformTool(tx *gorm.DB, source uint64, kind, resource, org string) error {
	actor, err := platformToolShareActor(tx, source)
	if err != nil || actor == "" {
		return err
	}
	var orgs []types.Organization
	q := tx.Select("id")
	if org != "" {
		q = q.Where("id = ?", org)
	}
	if err := q.Find(&orgs).Error; err != nil {
		return err
	}
	for _, target := range orgs {
		row := types.ToolShare{ID: uuid.NewString(), OrganizationID: target.ID,
			ResourceType: kind, ResourceID: resource, SourceTenantID: source,
			SharedByUserID: actor, IsPlatformDefault: true, CreatedAt: time.Now().UTC()}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func sharePlatformCatalog(tx *gorm.DB, source uint64, org string) error {
	var services []types.MCPService
	if err := tx.Select("id").Where("tenant_id = ? AND is_builtin = ?", source, false).Find(&services).Error; err != nil {
		return err
	}
	for _, service := range services {
		if err := sharePlatformTool(tx, source, types.ToolShareMCP, service.ID, org); err != nil {
			return err
		}
	}
	var skills []types.TenantSkillCatalogEntity
	if err := tx.Select("id").Where("tenant_id = ?", source).Find(&skills).Error; err != nil {
		return err
	}
	for _, skill := range skills {
		if err := sharePlatformTool(tx, source, types.ToolShareSkill, skill.ID, org); err != nil {
			return err
		}
	}
	return nil
}
