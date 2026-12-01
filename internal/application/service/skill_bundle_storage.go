package service

import (
	"context"
	"fmt"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// Callers must authorize the catalog/install first. A changed platform default
// must not redirect a previously stored archive to a different backend.
func skillBundleFileService(
	ctx context.Context, db *gorm.DB, resolver interfaces.StorageBackendResolver, tenantID uint64, ref string,
) (interfaces.FileService, error) {
	if resolver == nil {
		return nil, fmt.Errorf("storage resolver is not configured")
	}
	backend, _, _ := types.ParseStorageBackendPath(ref)
	if _, resource := types.ParseResourcePath(ref); resource {
		if db == nil {
			return nil, fmt.Errorf("skill resource catalog is unavailable")
		}
		stored, err := NewResourceCatalog(repository.NewResourceRepository(db)).Resolve(ctx, ref)
		if err != nil {
			return nil, err
		}
		if stored.TenantID != tenantID {
			return nil, fmt.Errorf("skill resource does not belong to its catalog workspace")
		}
		backend = stored.StorageBackendID
		physicalBackend, _, scoped := types.ParseStorageBackendPath(stored.PhysicalPath)
		if scoped {
			if backend != "" && backend != physicalBackend {
				return nil, fmt.Errorf("skill resource storage binding is inconsistent")
			}
			backend = physicalBackend
		}
		if backend == "" {
			return nil, fmt.Errorf("skill resource has no explicit storage binding; repair its binding before retrying")
		}
	}
	fs, _, err := resolver.ResolveFileService(ctx, &types.Tenant{ID: tenantID}, backend, "", "")
	if err != nil {
		return nil, err
	}
	if fs == nil {
		return nil, fmt.Errorf("skill file service is not configured")
	}
	return fs, nil
}
