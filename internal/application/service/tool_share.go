package service

import (
	"context"
	"errors"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func (s *mcpServiceService) sharedMCPServices(ctx context.Context, tenant uint64) ([]*types.MCPService, error) {
	if repository.ToolAccessActive(ctx) {
		return nil, nil
	}
	db := repository.GormDB(s.mcpServiceRepo)
	if db == nil {
		return nil, nil
	}
	shares, err := repository.ListAccessibleToolShares(ctx, db, tenant, types.ToolShareMCP)
	if err != nil {
		return nil, err
	}
	rows := []*types.MCPService{}
	seen := map[string]bool{}
	for _, share := range shares {
		if share.SourceTenantID == tenant || seen[share.ResourceID] {
			continue
		}
		row, err := s.mcpServiceRepo.GetByID(ctx, share.SourceTenantID, share.ResourceID)
		if err != nil {
			return nil, err
		}
		if row == nil || row.IsBuiltin {
			continue
		}
		var user types.User
		// OAuth is explicitly delegated by the sharing manager. Never borrow
		// another member's token or silently ask the receiver to authorize.
		if row.AuthConfig.IsOAuth() {
			if err := db.WithContext(ctx).First(&user, "id = ? AND is_active = ?", share.SharedByUserID, true).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				return nil, err
			}
			row.SharedOAuthUserID = user.ID
		}
		var org types.Organization
		if err := db.WithContext(ctx).First(&org, "id = ?", share.OrganizationID).Error; err != nil {
			return nil, err
		}
		row.Shared, row.SharedOrganizationName = true, org.Name
		rows = append(rows, row)
		seen[row.ID] = true
	}
	return rows, nil
}

func mcpMetadataOwner(tenant uint64, service *types.MCPService) uint64 {
	if service != nil && service.Shared {
		return service.TenantID
	}
	return tenant
}
