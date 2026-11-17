package repository

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

func (r *mcpServiceRepository) projectTool(ctx context.Context, tenant uint64, row *types.MCPService) {
	row.ResourceGroup = ToolGroup(ctx, r.db, types.ToolShareMCP, row.ID, row.PlatformProvided || row.IsBuiltin)
	row.CanManage = !row.IsBuiltin && CanManageTool(ctx, row.CreatedBy, row.PlatformProvided)
	user := ToolUserID(ctx)
	row.Shared = row.TenantID != tenant || row.CreatedBy != user
	if row.Shared && row.AuthConfig.IsOAuth() {
		var creator types.User
		if row.CreatedBy != "" && r.db.WithContext(ctx).Where("id = ? AND is_active = ?", row.CreatedBy, true).First(&creator).Error == nil {
			row.SharedOAuthUserID = row.CreatedBy
		}
	}
}

func (r *mcpServiceRepository) listTools(ctx context.Context, tenant uint64, ids []string, enabled bool) ([]*types.MCPService, error) {
	q := ToolReadScope(ctx, r.db, tenant, "mcp_services", types.ToolShareMCP)
	if ids != nil {
		q = q.Where("id IN ?", ids)
	}
	if enabled {
		q = q.Where("enabled = ?", true)
	}
	var rows []*types.MCPService
	if err := q.Order("created_at, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		r.projectTool(ctx, tenant, row)
	}
	return rows, nil
}
