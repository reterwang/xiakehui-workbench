package repository

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrCustomAgentNotFound is returned when a custom agent is not found
var ErrCustomAgentNotFound = errors.New("custom agent not found")

// customAgentRepository implements the CustomAgentRepository interface
type customAgentRepository struct {
	db *gorm.DB
}

// NewCustomAgentRepository creates a new custom agent repository
func NewCustomAgentRepository(db *gorm.DB) interfaces.CustomAgentRepository {
	return &customAgentRepository{db: db}
}

// CreateAgent creates a new custom agent
func (r *customAgentRepository) CreateAgent(ctx context.Context, agent *types.CustomAgent) error {
	if types.IsPlatformBuiltinAgent(agent.ID) {
		stored := *agent
		var err error
		stored.TenantID, err = platformInfrastructureScope(ctx, r.db, agent.TenantID)
		if err != nil {
			return err
		}
		agent = &stored
	}
	return SaveResourceModels(r.db.WithContext(ctx), agent, nil, func(tx *gorm.DB) error { return tx.Create(agent).Error })
}

// GetAgentByID gets an agent by id and tenant
func (r *customAgentRepository) GetAgentByID(ctx context.Context, id string, tenantID uint64) (*types.CustomAgent, error) {
	callerTenantID := tenantID
	if types.IsPlatformBuiltinAgent(id) {
		var err error
		tenantID, err = platformInfrastructureScope(ctx, r.db, tenantID)
		if err != nil {
			return nil, err
		}
	}
	var agent types.CustomAgent
	if err := r.db.WithContext(ctx).Where("id = ? AND (tenant_id = ? OR platform_provided = ?)", id, tenantID, true).First(&agent).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if types.IsPlatformBuiltinAgent(id) && r.db.Migrator().HasTable(&PlatformInfrastructure{}) {
				defaults := types.GetBuiltinAgent(id, callerTenantID)
				if defaults != nil {
					models, modelErr := NewModelRepository(r.db).List(ctx, tenantID, "", "")
					if modelErr != nil {
						return nil, modelErr
					}
					types.PinAgentModels(defaults, models)
					return defaults, nil
				}
			}
			return nil, ErrCustomAgentNotFound
		}
		return nil, err
	}
	// Configuration ownership never becomes execution authority. A global
	// agent executes as its actual caller, not as the administrator's tenant.
	if types.IsPlatformBuiltinAgent(id) || agent.PlatformProvided {
		agent.TenantID = callerTenantID
	}
	if agent.PlatformProvided {
		agent.IsBuiltin = true
	}
	return &agent, nil
}

// ListAgentsByTenantID includes platform agents projected into the caller's tenant.
func (r *customAgentRepository) ListAgentsByTenantID(ctx context.Context, tenantID uint64) ([]*types.CustomAgent, error) {
	var agents []*types.CustomAgent
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ? OR platform_provided = ?", tenantID, true).
		Order("created_at DESC").
		Find(&agents).Error; err != nil {
		return nil, err
	}
	for _, agent := range agents {
		if agent.PlatformProvided {
			agent.TenantID = tenantID
			agent.IsBuiltin = true
		}
	}
	return agents, nil
}

// UpdateAgent updates an agent
func (r *customAgentRepository) UpdateAgent(ctx context.Context, agent *types.CustomAgent) error {
	if agent.PlatformProvided {
		var source types.CustomAgent
		if err := r.db.WithContext(ctx).Where("id = ? AND platform_provided = ?", agent.ID, true).First(&source).Error; err != nil {
			return err
		}
		stored := *agent
		stored.TenantID, stored.CreatedBy, stored.IsBuiltin = source.TenantID, source.CreatedBy, source.IsBuiltin
		agent = &stored
	}
	if types.IsPlatformBuiltinAgent(agent.ID) {
		stored := *agent
		var err error
		stored.TenantID, err = platformInfrastructureScope(ctx, r.db, agent.TenantID)
		if err != nil {
			return err
		}
		agent = &stored
	}
	var previous types.CustomAgent
	if err := r.db.WithContext(ctx).First(&previous, "id = ? AND tenant_id = ?", agent.ID, agent.TenantID).Error; err != nil {
		if types.IsPlatformBuiltinAgent(agent.ID) && errors.Is(err, gorm.ErrRecordNotFound) {
			return SaveResourceModels(r.db.WithContext(ctx), agent, nil, func(tx *gorm.DB) error { return tx.Save(agent).Error })
		}
		return err
	}
	return SaveResourceModels(r.db.WithContext(ctx), agent, &previous, func(tx *gorm.DB) error {
		return tx.Omit("PlatformDisabled").Save(agent).Error
	})
}

func (r *customAgentRepository) SetPlatformAgentDisabled(ctx context.Context, agent *types.CustomAgent, disabled bool) error {
	db := r.db.WithContext(ctx)
	query := db.Model(&types.CustomAgent{}).Where("id = ?", agent.ID)
	if !types.IsPlatformBuiltinAgent(agent.ID) {
		return query.Where("platform_provided = ?", true).UpdateColumn("platform_disabled", disabled).Error
	}
	tenantID, err := platformInfrastructureScope(ctx, r.db, agent.TenantID)
	if err != nil {
		return err
	}
	result := query.Where("tenant_id = ?", tenantID).UpdateColumn("platform_disabled", disabled)
	if result.Error != nil || result.RowsAffected > 0 || !disabled {
		return result.Error
	}
	stored := *agent
	stored.TenantID = tenantID
	stored.PlatformDisabled = true
	return SaveResourceModels(db, &stored, nil, func(tx *gorm.DB) error {
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}, {Name: "tenant_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"platform_disabled"}),
		}).Create(&stored).Error
	})
}

// DeleteAgent deletes an agent (soft delete)
func (r *customAgentRepository) DeleteAgent(ctx context.Context, id string, tenantID uint64) error {
	return r.db.WithContext(ctx).Where("id = ? AND tenant_id = ?", id, tenantID).Delete(&types.CustomAgent{}).Error
}

// CountByModelID counts active agents whose config references modelID.
func (r *customAgentRepository) CountByModelID(
	ctx context.Context, tenantID uint64, modelID string,
) (int64, error) {
	var count int64
	query := r.db.WithContext(ctx).
		Model(&types.CustomAgent{}).
		Where("tenant_id = ?", tenantID)
	query = scopeCustomAgentsByModelID(query, modelID)
	err := query.Count(&count).Error
	return count, err
}

// ListModelUsages returns active agents that reference modelID. Only id, name,
// and config are loaded; the config is decoded locally and never returned.
func (r *customAgentRepository) ListModelUsages(
	ctx context.Context, tenantID uint64, modelID string,
) ([]types.ModelUsageResource, error) {
	rows := make([]*types.CustomAgent, 0)
	query := r.db.WithContext(ctx).
		Model(&types.CustomAgent{}).
		Select("id", "name", "config").
		Where("tenant_id = ?", tenantID)
	query = scopeCustomAgentsByModelID(query, modelID)
	if err := query.Order("name ASC, id ASC").Limit(types.ModelUsageListLimit).Find(&rows).Error; err != nil {
		return nil, err
	}

	usages := make([]types.ModelUsageResource, 0, len(rows))
	for _, row := range rows {
		bindings := customAgentModelUsageBindings(row, modelID)
		if len(bindings) == 0 {
			continue
		}
		usages = append(usages, types.ModelUsageResource{
			ID:       row.ID,
			Name:     row.Name,
			Bindings: bindings,
		})
	}
	return usages, nil
}

// CountBySandboxConfigID counts agents pointing at a sandbox config.
//
// Used only to warn the admin which agents reference a config; never use it to
// refuse operations. Agent references are permanent state, so blocking on them
// would make credential rotation impossible.
func (r *customAgentRepository) CountBySandboxConfigID(
	ctx context.Context, tenantID uint64, configID string,
) (int64, error) {
	var count int64
	query := r.db.WithContext(ctx).
		Model(&types.CustomAgent{}).
		Where("tenant_id = ?", tenantID)
	query = scopeCustomAgentsBySandboxConfigID(query, configID)
	err := query.Count(&count).Error
	return count, err
}

// ListNamesBySandboxConfigID returns agent names pointing at a sandbox config.
//
// Used only to warn the admin which agents reference a config; never use it to
// refuse operations. Agent references are permanent state, so blocking on them
// would make credential rotation impossible.
func (r *customAgentRepository) ListNamesBySandboxConfigID(
	ctx context.Context, tenantID uint64, configID string,
) ([]string, error) {
	var names []string
	query := r.db.WithContext(ctx).
		Model(&types.CustomAgent{}).
		Where("tenant_id = ?", tenantID)
	query = scopeCustomAgentsBySandboxConfigID(query, configID)
	err := query.Order("name ASC").Pluck("name", &names).Error
	return names, err
}
