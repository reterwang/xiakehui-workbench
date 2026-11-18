package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func revisionFixture(t *testing.T) (*TenantSkillService, *gorm.DB, context.Context) {
	fx := newInstallFixture(t)
	db := sharedToolsDB(t)
	svc := NewTenantSkillService(repository.NewTenantSkillRepository(db), nil, fx.svc.resolver, nil, nil, nil, nil, nil, nil, nil, nil, nil, HostSandboxManager{})
	return svc, db, serverToolUser(1, "manager")
}

func revisionZip(t *testing.T, name, version, body string) []byte {
	return zipBundle(t, map[string]string{"SKILL.md": "---\nname: " + name + "\ndescription: test\nversion: " + version + "\n---\n\n" + body, "scripts/run.py": body})
}

func TestSkillRevisionPublishHistoryRollbackPreservesIdentity(t *testing.T) {
	svc, db, ctx := revisionFixture(t)
	v1 := revisionZip(t, "sample", "1.0", "first")
	cat, err := svc.RegisterCatalogFromArchive(ctx, 1, v1)
	require.NoError(t, err)
	grant := grantTool(t, db, types.ToolShareSkill, cat.ID)
	require.NoError(t, svc.SetCatalogEnabled(ctx, 1, cat.ID, false))
	preview, err := svc.PrepareSkillRevision(ctx, 1, cat.ID, revisionZip(t, "sample", "2.0", "second"), "")
	require.NoError(t, err)
	current, err := svc.ReadCatalogFile(ctx, 1, cat.ID, "scripts/run.py")
	require.NoError(t, err)
	require.Equal(t, "first", current.Content)
	rows, err := svc.ListSkillRevisions(ctx, 1, cat.ID, 0)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	published, err := svc.PublishSkillRevision(ctx, 1, cat.ID, preview.ID)
	require.NoError(t, err)
	require.EqualValues(t, 2, published.Revision)
	require.Equal(t, "2.0", published.Version)
	require.Equal(t, cat.ID, published.ID)
	require.False(t, published.Enabled)
	require.Equal(t, cat.CreatedBy, published.CreatedBy)
	rows, err = svc.ListSkillRevisions(ctx, 1, cat.ID, 0)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	old, err := svc.ReadSkillRevisionFile(ctx, 1, cat.ID, rows[1].ID, "scripts/run.py")
	require.NoError(t, err)
	require.Equal(t, "first", old.Content)
	rolled, err := svc.RollbackSkillRevision(ctx, 1, cat.ID, rows[1].ID, 2)
	require.NoError(t, err)
	require.EqualValues(t, 3, rolled.Revision)
	require.False(t, rolled.Enabled)
	current, err = svc.ReadCatalogFile(ctx, 1, cat.ID, "scripts/run.py")
	require.NoError(t, err)
	require.Equal(t, "first", current.Content)
	rows, err = svc.ListSkillRevisions(ctx, 1, cat.ID, 0)
	require.NoError(t, err)
	require.Len(t, rows, 3)
	require.Equal(t, "rollback", rows[0].Operation)
	require.Equal(t, rows[2].ID, rows[0].SourceRevisionID)
	var count int64
	require.NoError(t, db.Model(grant).Where("id = ?", grant.ID).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestSkillRevisionRejectsWrongSkillStalePreviewAndExpiredDraft(t *testing.T) {
	svc, _, ctx := revisionFixture(t)
	cat, err := svc.RegisterCatalogFromArchive(ctx, 1, revisionZip(t, "sample", "1", "first"))
	require.NoError(t, err)
	_, err = svc.PrepareSkillRevision(ctx, 1, cat.ID, revisionZip(t, "other", "2", "other"), "")
	require.Error(t, err)
	a, err := svc.PrepareSkillRevision(ctx, 1, cat.ID, revisionZip(t, "sample", "2", "a"), "")
	require.NoError(t, err)
	b, err := svc.PrepareSkillRevision(ctx, 1, cat.ID, revisionZip(t, "sample", "3", "b"), "")
	require.NoError(t, err)
	_, err = svc.PublishSkillRevision(ctx, 1, cat.ID, a.ID)
	require.NoError(t, err)
	_, err = svc.PublishSkillRevision(ctx, 1, cat.ID, b.ID)
	require.Error(t, err)
	_, err = svc.RollbackSkillRevision(ctx, 1, cat.ID, a.ID, 1)
	require.Error(t, err)
	_, err = svc.PublishSkillRevision(ctx, 1, cat.ID, a.ID)
	require.NoError(t, err)
	draft, err := svc.PrepareSkillRevision(ctx, 1, cat.ID, revisionZip(t, "sample", "4", "four"), "")
	require.NoError(t, err)
	svc.now = func() time.Time { return draft.CreatedAt.Add(25 * time.Hour) }
	_, err = svc.PublishSkillRevision(ctx, 1, cat.ID, draft.ID)
	require.Error(t, err)
	rows, err := svc.ListSkillRevisions(ctx, 1, cat.ID, 0)
	require.NoError(t, err)
	require.Len(t, rows, 2)
}

func TestSkillRevisionPermissionAndCrossResourceIsolation(t *testing.T) {
	svc, db, ctx := revisionFixture(t)
	cat, err := svc.RegisterCatalogFromArchive(ctx, 1, revisionZip(t, "sample", "1", "one"))
	require.NoError(t, err)
	draft, err := svc.PrepareSkillRevision(ctx, 1, cat.ID, revisionZip(t, "sample", "2", "two"), "")
	require.NoError(t, err)
	other, err := svc.RegisterCatalogFromArchive(ctx, 1, revisionZip(t, "other", "1", "other"))
	require.NoError(t, err)
	_, err = svc.PublishSkillRevision(ctx, 1, other.ID, draft.ID)
	require.Error(t, err)
	grantTool(t, db, types.ToolShareSkill, cat.ID)
	for _, caller := range []context.Context{serverToolUser(1, "colleague"), serverToolUser(2, "receiver"), serverToolUser(3, "outsider")} {
		_, err = svc.PrepareSkillRevision(caller, 2, cat.ID, revisionZip(t, "sample", "3", "three"), "")
		require.Error(t, err)
		_, err = svc.PublishSkillRevision(caller, 2, cat.ID, draft.ID)
		require.Error(t, err)
		_, err = svc.ListSkillRevisions(caller, 2, cat.ID, 0)
		require.Error(t, err)
	}
	_, err = svc.PublishSkillRevision(ctx, 1, cat.ID, draft.ID)
	require.NoError(t, err)
	rows, err := svc.ListSkillRevisions(ctx, 1, cat.ID, 0)
	require.NoError(t, err)
	_, err = svc.ReadSkillRevisionFile(ctx, 1, cat.ID, rows[0].ID, "../SKILL.md")
	require.Error(t, err)
	_, err = svc.ReadSkillRevisionFile(ctx, 1, cat.ID, rows[0].ID, "missing.txt")
	require.Error(t, err)
}

func TestSkillRevisionSourceAndSameArchiveAreIdempotent(t *testing.T) {
	t.Setenv("WEKNORA_NETWORK_UNRESTRICTED", "true")
	svc, _, ctx := revisionFixture(t)
	v1 := revisionZip(t, "sample", "1", "first")
	cat, err := svc.RegisterCatalogFromArchive(ctx, 1, v1)
	require.NoError(t, err)
	_, err = svc.RegisterCatalogFromArchive(ctx, 1, v1)
	require.NoError(t, err)
	rows, err := svc.ListSkillRevisions(ctx, 1, cat.ID, 0)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	v2 := revisionZip(t, "sample", "2", "source")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(v2)
	}))
	defer server.Close()
	svc.sourceHTTP = server.Client()
	draft, err := svc.PrepareSkillRevision(ctx, 1, cat.ID, nil, server.URL+"/skill.zip")
	require.NoError(t, err)
	_, err = svc.PublishSkillRevision(ctx, 1, cat.ID, draft.ID)
	require.NoError(t, err)
	current, err := svc.ReadCatalogFile(ctx, 1, cat.ID, "scripts/run.py")
	require.NoError(t, err)
	require.Equal(t, "source", current.Content)
	require.False(t, strings.Contains(draft.BundleRef, server.URL))
}

func TestSkillRevisionFailedCommitLeavesCurrentAndHistoryUntouched(t *testing.T) {
	svc, db, ctx := revisionFixture(t)
	cat, err := svc.RegisterCatalogFromArchive(ctx, 1, revisionZip(t, "sample", "1", "first"))
	require.NoError(t, err)
	draft, err := svc.PrepareSkillRevision(ctx, 1, cat.ID, revisionZip(t, "sample", "2", "second"), "")
	require.NoError(t, err)
	require.NoError(t, db.Callback().Update().Before("gorm:update").Register("fail_revision_pointer", func(tx *gorm.DB) {
		if tx.Statement.Table == "tenant_skill_catalog" {
			tx.AddError(fmt.Errorf("injected pointer failure"))
		}
	}))
	_, err = svc.PublishSkillRevision(ctx, 1, cat.ID, draft.ID)
	require.Error(t, err)
	require.NoError(t, db.Callback().Update().Remove("fail_revision_pointer"))
	current, err := svc.ReadCatalogFile(ctx, 1, cat.ID, "scripts/run.py")
	require.NoError(t, err)
	require.Equal(t, "first", current.Content)
	rows, err := svc.ListSkillRevisions(ctx, 1, cat.ID, 0)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	_, err = svc.PublishSkillRevision(ctx, 1, cat.ID, draft.ID)
	require.NoError(t, err)
}

func TestSkillRevisionPlatformMaintainersAndLegacySameNameUpload(t *testing.T) {
	svc, _, ctx := revisionFixture(t)
	ctx = context.WithValue(ctx, types.SystemAdminContextKey, true)
	cat, err := svc.RegisterCatalogFromArchive(ctx, 1, revisionZip(t, "platform", "1", "first"))
	require.NoError(t, err)
	require.True(t, cat.PlatformProvided)
	admin := context.WithValue(serverToolUser(2, "second-admin"), types.SystemAdminContextKey, true)
	draft, err := svc.PrepareSkillRevision(admin, 2, cat.ID, revisionZip(t, "platform", "1", "changed-with-same-version"), "")
	require.NoError(t, err)
	published, err := svc.PublishSkillRevision(admin, 2, cat.ID, draft.ID)
	require.NoError(t, err)
	require.Equal(t, cat.ID, published.ID)
	require.EqualValues(t, 1, published.TenantID)
	_, err = svc.RegisterCatalogFromArchive(ctx, 1, revisionZip(t, "platform", "3", "third"))
	require.NoError(t, err)
	rows, err := svc.ListSkillRevisions(ctx, 1, cat.ID, 0)
	require.NoError(t, err)
	require.Len(t, rows, 3)
	page, err := svc.ListSkillRevisions(ctx, 1, cat.ID, rows[1].Revision)
	require.NoError(t, err)
	require.Len(t, page, 1)
	_, err = svc.ReadSkillRevisionFile(context.WithValue(admin, types.SystemAdminContextKey, false), 2, cat.ID, rows[0].ID, "SKILL.md")
	require.Error(t, err)
	_, err = svc.ReadSkillRevisionFile(ctx, 1, cat.ID, draft.ID, "scripts/run.py")
	require.NoError(t, err)
}
