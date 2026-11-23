package types

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

const (
	ModelAccountVisibilityAll     = "all"
	ModelAccountVisibilityInclude = "include"
	ModelAccountVisibilityExclude = "exclude"
)

type ModelAccountVisibility struct {
	Mode    string   `json:"mode" binding:"required"`
	UserIDs []string `json:"user_ids"`
}

func (v *ModelAccountVisibility) Normalize() error {
	ids := make([]string, 0, len(v.UserIDs))
	switch v.Mode {
	case ModelAccountVisibilityAll:
	case ModelAccountVisibilityInclude, ModelAccountVisibilityExclude:
		seen := make(map[string]bool, len(v.UserIDs))
		for _, id := range v.UserIDs {
			id = strings.TrimSpace(id)
			if id == "" {
				return fmt.Errorf("账号 ID 不能为空")
			}
			if !seen[id] {
				ids = append(ids, id)
				seen[id] = true
			}
		}
	default:
		return fmt.Errorf("无效的模型账号开放模式")
	}
	v.UserIDs = ids
	return nil
}

func (v ModelAccountVisibility) Allows(ctx context.Context) bool {
	if IsSystemAdminFromContext(ctx) || v.Mode == ModelAccountVisibilityAll {
		return true
	}
	principal, ok := PrincipalFromContext(ctx)
	if !ok {
		return true
	}
	if principal.Type != PrincipalWebUser {
		return false
	}
	selected := slices.Contains(v.UserIDs, principal.ID)
	switch v.Mode {
	case ModelAccountVisibilityInclude:
		return selected
	case ModelAccountVisibilityExclude:
		return !selected
	default:
		return false
	}
}

func FilterAccountVisibleModels(ctx context.Context, models []*Model) []*Model {
	visible := make([]*Model, 0, len(models))
	for _, model := range models {
		if model != nil && model.AccountVisibility.Allows(ctx) {
			visible = append(visible, model)
		}
	}
	return visible
}

func (v ModelAccountVisibility) Value() (driver.Value, error) {
	if v.Mode == "" {
		v.Mode = ModelAccountVisibilityInclude
	}
	if v.UserIDs == nil {
		v.UserIDs = []string{}
	}
	return json.Marshal(v)
}

func (v *ModelAccountVisibility) Scan(value any) error {
	switch raw := value.(type) {
	case []byte:
		return json.Unmarshal(raw, v)
	case string:
		return json.Unmarshal([]byte(raw), v)
	case nil:
		*v = ModelAccountVisibility{}
		return nil
	default:
		return fmt.Errorf("invalid model account visibility type %T", value)
	}
}
