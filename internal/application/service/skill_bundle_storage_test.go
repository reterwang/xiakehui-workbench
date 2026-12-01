package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	filesvc "github.com/Tencent/WeKnora/internal/application/service/file"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type recordingSkillStorage struct {
	interfaces.StorageBackendResolver
	files   interfaces.FileService
	backend string
	owner   uint64
}

func (s *recordingSkillStorage) ResolveFileService(
	_ context.Context, tenant *types.Tenant, backend, _, _ string,
) (interfaces.FileService, string, error) {
	s.backend, s.owner = backend, tenant.ID
	return s.files, "local", nil
}

func TestSkillBundleReadUsesStoredBackendInsteadOfChangedDefault(t *testing.T) {
	archive := zipSkillArchive(t, "print('retained')")
	_, db := newAgentSkillBundleService(t, nil)
	require.NoError(t, db.AutoMigrate(&types.StoredResource{}))
	ctx := context.Background()
	stored := filesvc.NewLocalFileService(t.TempDir(), "")
	physical, err := stored.SaveBytes(ctx, archive, 7, "original.zip", false)
	require.NoError(t, err)
	resource := &types.StoredResource{
		ID: "resource-id", Handle: "AbCdEfGhIjKlMnOpQrStUv", TenantID: 7,
		StorageBackendID: "original-backend", PhysicalPath: "storage://original-backend/" + physical,
		State: types.ResourceStateActive,
	}
	require.NoError(t, db.Create(resource).Error)
	// Resource resolution remains on the exact owner and explicitly bound backend.
	files := filesvc.NewResourceCatalogFileService(filesvc.NewBackendScopedFileService("original-backend", stored),
		NewResourceCatalog(repository.NewResourceRepository(db)))
	resolver := &recordingSkillStorage{files: files}
	svc := &agentService{db: db, storageResolver: resolver}
	body, err := svc.readSkillBundle(ctx, 7, "resource://"+resource.Handle)
	require.NoError(t, err)
	require.Equal(t, archive, body)
	require.Equal(t, "original-backend", resolver.backend)
	require.EqualValues(t, 7, resolver.owner)
	_, err = svc.readSkillBundle(ctx, 8, "resource://"+resource.Handle)
	require.ErrorContains(t, err, "does not belong")
	resource.PhysicalPath = "storage://other-backend/" + physical
	require.NoError(t, db.Save(resource).Error)
	_, err = svc.readSkillBundle(ctx, 7, "resource://"+resource.Handle)
	require.ErrorContains(t, err, "inconsistent")
}
