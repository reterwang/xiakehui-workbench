package repository

import (
	"context"
	"encoding/json"
	"strings"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PreparePlatformModels freezes legacy per-tenant fallbacks once, before the
// first global list is served. Failure aborts startup instead of changing an
// old resource's effective model silently. Explicit bindings are untouched.
func PreparePlatformModels(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var state types.PlatformModelDefaults
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&state, 1).Error; err != nil {
			return err
		}
		if state.Prepared {
			return nil
		}
		var tenants []types.Tenant
		if err := tx.Find(&tenants).Error; err != nil {
			return err
		}
		for _, tenant := range tenants {
			var models []*types.Model
			if err := tx.Where("tenant_id = ? OR is_builtin = ?", tenant.ID, true).Order("created_at ASC, id ASC").Find(&models).Error; err != nil {
				return err
			}
			if tenant.DefaultSettings != nil {
				tenant.DefaultSettings.ApplyModelDefaults(models)
			}
			var kbs []types.KnowledgeBase
			if err := tx.Where("tenant_id = ?", tenant.ID).Find(&kbs).Error; err != nil {
				return err
			}
			for i := range kbs {
				types.PinKnowledgeBaseModels(&kbs[i], models)
				if err := tx.Model(&kbs[i]).Select("embedding_model_id", "summary_model_id", "vlm_config", "asr_config").Updates(&kbs[i]).Error; err != nil {
					return err
				}
			}
			var agents []types.CustomAgent
			if err := tx.Where("tenant_id = ?", tenant.ID).Find(&agents).Error; err != nil {
				return err
			}
			// Freeze configurable built-in defaults for existing spaces too.
			present := map[string]bool{}
			for _, a := range agents {
				present[a.ID] = true
			}
			for _, id := range types.GetBuiltinAgentIDs() {
				a := types.GetBuiltinAgent(id, tenant.ID)
				if present[id] || a == nil || types.UsesWorkspaceModelFallback(a) {
					continue
				}
				types.PinAgentModels(a, models)
				if err := tx.Create(a).Error; err != nil {
					return err
				}
			}
			for i := range agents {
				types.PinAgentModels(&agents[i], models)
				if err := tx.Model(&agents[i]).Update("config", agents[i].Config).Error; err != nil {
					return err
				}
			}
		}
		return tx.Model(&state).Update("prepared", true).Error
	})
}

// GlobalUsage uses the same binding predicates as the original tenant guard,
// without restricting to the model's historical owning tenant.
func (r *modelRepository) GlobalUsage(ctx context.Context, id string) (types.ModelUsageDetails, error) {
	d := types.ModelUsageDetails{KnowledgeBases: []types.ModelUsageResource{}, Agents: []types.ModelUsageResource{}}
	q := scopeKnowledgeBasesByModelID(r.db.WithContext(ctx).Model(&types.KnowledgeBase{}), id)
	if err := q.Count(&d.KnowledgeBaseTotal).Error; err != nil {
		return d, err
	}
	q = scopeCustomAgentsByModelID(r.db.WithContext(ctx).Model(&types.CustomAgent{}), id)
	if err := q.Count(&d.AgentTotal).Error; err != nil {
		return d, err
	}
	var tenants []types.Tenant
	if err := r.db.WithContext(ctx).Find(&tenants).Error; err != nil {
		return d, err
	}
	for _, t := range tenants {
		if t.MemoryConfig != nil && (t.MemoryConfig.EmbeddingModelID == id || t.MemoryConfig.ExtractModelID == id) {
			d.LongTermMemory.Bindings = append(d.LongTermMemory.Bindings, types.ModelUsageBindingExtractModel)
		}
	}
	// Scheduled runs may hold a model independently of their agent.
	if r.db.Migrator().HasTable(&types.Automation{}) {
		var count int64
		if err := r.db.WithContext(ctx).Model(&types.Automation{}).Where("model_id = ?", id).Count(&count).Error; err != nil {
			return d, err
		}
		d.OtherReferenceTotal += count
	}
	var defaults types.PlatformModelDefaults
	if err := r.db.WithContext(ctx).First(&defaults, 1).Error; err != nil {
		return d, err
	}
	for _, v := range defaults.Settings.ModelSlots() {
		if v == id {
			d.OtherReferenceTotal++
		}
	}
	if defaults.Settings.UtilityModelID == id {
		d.OtherReferenceTotal++
	}
	return d, nil
}

// newResourceModelBindings returns changed model IDs at their original fields,
// including nested question/synthesis/query-understanding configuration.
func newResourceModelBindings(resource, previous any) map[string]bool {
	decode := func(value any) any {
		data, _ := json.Marshal(value)
		var decoded any
		_ = json.Unmarshal(data, &decoded)
		return decoded
	}
	ids := map[string]bool{}
	var walk func(any, any)
	walk = func(next, old any) {
		switch entries := next.(type) {
		case map[string]any:
			oldObject, _ := old.(map[string]any)
			for key, value := range entries {
				oldValue := oldObject[key]
				oldID, _ := oldValue.(string)
				if id, ok := value.(string); ok && id != "" && id != oldID &&
					(key == "model_id" || strings.HasSuffix(key, "_model_id")) {
					ids[id] = true
				}
				walk(value, oldValue)
			}
		case []any:
			oldItems, _ := old.([]any)
			for index, value := range entries {
				var oldValue any
				if index < len(oldItems) {
					oldValue = oldItems[index]
				}
				walk(value, oldValue)
			}
		}
	}
	walk(decode(resource), decode(previous))
	return ids
}

// SaveResourceModels serializes reference changes with model deletion and
// enable/default changes. A disabled model may be retained, never newly bound.
func SaveResourceModels(db *gorm.DB, resource, previous any, save func(*gorm.DB) error) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var state types.PlatformModelDefaults
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&state, 1).Error; err != nil {
			return err
		}
		var models []*types.Model
		if err := tx.Order("created_at ASC, id ASC").Find(&models).Error; err != nil {
			return err
		}
		state.Settings.ApplyModelDefaults(models)
		for _, m := range models {
			if !m.Enabled {
				m.Status = "disabled"
			}
		}
		models = types.FilterAccountVisibleModels(tx.Statement.Context, models)
		if previous == nil {
			switch v := resource.(type) {
			case *types.KnowledgeBase:
				types.PinKnowledgeBaseModels(v, models)
			case *types.CustomAgent:
				types.PinAgentModels(v, models)
			}
		}
		for id := range newResourceModelBindings(resource, previous) {
			usable := false
			for _, m := range models {
				if m.ID == id && m.Enabled && m.Status == types.ModelStatusActive {
					usable = true
					break
				}
			}
			if !usable {
				return apperrors.NewBadRequestError("所选模型不存在、已停用或未向当前账号开放")
			}
		}
		return save(tx)
	})
}
