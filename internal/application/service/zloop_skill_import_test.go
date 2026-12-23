package service

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zloop"
	"github.com/stretchr/testify/require"
)

func TestBoundedZloopSkillArchive(t *testing.T) {
	const maxFiles = 1024
	const maxBytes = 32 << 20
	require.True(t, boundedZloopSkillArchive(zipBundleWithNFiles(t, maxFiles-1)))
	require.False(t, boundedZloopSkillArchive(zipBundleWithNFiles(t, maxFiles)))

	// The archive size check includes the manifest as well as the declared asset size.
	const assetSize = maxBytes - uint64(len(validSkillMD))
	require.True(t, boundedZloopSkillArchive(zipBundleWithDeclaredSize(t, "assets/logo.bin", assetSize)))
	require.False(t, boundedZloopSkillArchive(zipBundleWithDeclaredSize(t, "assets/logo.bin", assetSize+1)))
}

func TestZloopSkillUsesNativePersonalCatalogAndVersion(t *testing.T) {
	svc, db, ctx := revisionFixture(t)
	ctx = context.WithValue(ctx, types.SystemAdminContextKey, true)
	candidate := zloop.SkillCandidate{Name: "sample-import", Origin: strings.Repeat("a", 64), Version: 7}
	manifest := strings.ReplaceAll(personalManifest, "weekly-report", candidate.Name)
	archive := zipBundle(t, map[string]string{"SKILL.md": manifest, "references/report.md": "Imported reference"})

	cat, created, err := svc.ImportZloopSkill(types.WithExecutionTenant(ctx, 2), candidate, archive)
	require.NoError(t, err)
	require.True(t, created)
	require.EqualValues(t, 1, cat.TenantID)
	require.Equal(t, "manager", cat.CreatedBy)
	require.False(t, cat.PlatformProvided)
	require.Equal(t, "v7", cat.Version)
	require.EqualValues(t, 1, cat.Revision)
	require.Equal(t, candidate.Origin, *cat.ZloopOrigin)
	rows, err := svc.ListCatalog(ctx, 1)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "mine", rows[0].ResourceGroup)
	require.True(t, rows[0].CanManage)
	require.Len(t, svc.ListUsableSkills(ctx, 1, ""), 1)
	colleague := serverToolUser(1, "colleague")
	require.Empty(t, svc.ListUsableSkills(colleague, 1, ""))
	file, err := svc.ReadCatalogFile(ctx, 1, cat.ID, "references/report.md")
	require.NoError(t, err)
	require.Equal(t, "Imported reference", file.Content)
	var revision types.TenantSkillRevision
	require.NoError(t, db.Where("catalog_id = ?", cat.ID).Take(&revision).Error)
	require.Equal(t, cat.BundleRef, revision.BundleRef)
	require.Equal(t, "v7", revision.Version)

	candidate.Version++
	again, created, err := svc.ImportZloopSkill(ctx, candidate, archive)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, cat.ID, again.ID)
	require.Equal(t, "v7", again.Version)
	conflict := candidate
	conflict.Origin = strings.Repeat("b", 64)
	_, _, err = svc.ImportZloopSkill(ctx, conflict, archive)
	require.ErrorContains(t, err, "同名")
	other, created, err := svc.ImportZloopSkill(colleague, candidate, archive)
	require.NoError(t, err)
	require.True(t, created)
	require.NotEqual(t, cat.ID, other.ID)
	_, _, err = svc.ImportZloopSkill(ctx, zloop.SkillCandidate{
		Name: "different-name", Origin: candidate.Origin, Version: 1,
	}, archive)
	require.ErrorIs(t, err, ErrSkillBundleInvalid)
}

func TestZloopSkillReferenceStoresOnlyLocalUsageInstructions(t *testing.T) {
	svc, _, ctx := revisionFixture(t)
	reference := zloop.SkillCandidate{
		Name: "public-report", Source: "plaza", ReferenceID: "15b83e19-e1bb-430a-8675-ba4a331f05b0",
		Origin: strings.Repeat("c", 64), Version: 2,
	}
	cat, created, err := svc.ImportZloopSkill(ctx, reference, nil)
	require.NoError(t, err)
	require.True(t, created)
	require.Equal(t, "Zloop", cat.Version)
	require.Contains(t, cat.Instructions, `[{"publicId":"`+reference.ReferenceID+`"}]`)
	require.Contains(t, cat.Instructions, "zloop_chat_remote")
	archive, err := svc.catalogBundleArchive(ctx, 1, cat)
	require.NoError(t, err)
	bundle, err := ParseSkillBundle(archive)
	require.NoError(t, err)
	require.Len(t, bundle.Files, 1)
	require.Contains(t, bundle.Files, "SKILL.md")
}

func TestZloopSkillConcurrentImportKeepsOneActiveRevision(t *testing.T) {
	svc, db, ctx := revisionFixture(t)
	connection, err := db.DB()
	require.NoError(t, err)
	connection.SetMaxOpenConns(1)
	require.NoError(t, db.Exec(`CREATE UNIQUE INDEX uq_zloop_test_origin
		ON tenant_skill_catalog (tenant_id, created_by, zloop_origin)
		WHERE zloop_origin IS NOT NULL AND deleted_at IS NULL`).Error)
	candidate := zloop.SkillCandidate{Name: "weekly-report", Origin: strings.Repeat("c", 64), Version: 2}
	archive := zipBundle(t, map[string]string{"SKILL.md": personalManifest})
	type result struct {
		id      string
		created bool
		err     error
	}
	results := make(chan result, 2)
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() {
			cat, created, importErr := svc.ImportZloopSkill(ctx, candidate, archive)
			if importErr != nil {
				results <- result{err: importErr}
				return
			}
			results <- result{id: cat.ID, created: created}
		})
	}
	workers.Wait()
	left, right := <-results, <-results
	require.NoError(t, left.err)
	require.NoError(t, right.err)
	require.Equal(t, left.id, right.id)
	require.NotEqual(t, left.created, right.created)
	var revisions int64
	require.NoError(t, db.Model(&types.TenantSkillRevision{}).Count(&revisions).Error)
	require.EqualValues(t, 1, revisions)

	require.NoError(t, svc.DeleteCatalog(ctx, 1, left.id))
	newSkill, created, err := svc.ImportZloopSkill(ctx, candidate, archive)
	require.NoError(t, err)
	require.True(t, created)
	require.NotEqual(t, left.id, newSkill.ID)
}
