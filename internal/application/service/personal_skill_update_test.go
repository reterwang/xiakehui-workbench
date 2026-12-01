package service

import (
	"context"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestPersonalSkillUpdatePreservesPackageAndPublishesVerifiedRevision(t *testing.T) {
	svc, db, ctx := revisionFixture(t)
	archive := zipBundle(t, map[string]string{
		"SKILL.md":       personalManifest,
		"scripts/run.py": "print('original')", "references/guide.md": "original reference",
		"assets/data.bin": "\x00\xff\x01",
	})
	cat, err := svc.RegisterCatalogFromArchive(ctx, 1, archive)
	require.NoError(t, err)
	read, err := svc.ManagePersonalSkill(ctx, types.PersonalSkillRequest{Action: "read", SkillID: cat.ID}, "read")
	require.NoError(t, err)
	require.Equal(t, personalManifest, read.Data["content"])
	require.EqualValues(t, 1, read.Revision)
	request := types.PersonalSkillRequest{
		Action: "preview_update", SkillID: cat.ID, BaseRevision: read.Revision,
		SkillMD: strings.ReplaceAll(personalManifest, "Never invent data", "Always cite evidence; never invent data"),
	}
	draft, err := svc.ManagePersonalSkill(ctx, request, "same-call")
	require.NoError(t, err)
	require.Equal(t, "draft_saved", draft.Status)
	require.False(t, draft.Verified)
	replayed, err := svc.ManagePersonalSkill(ctx, request, "same-call")
	require.NoError(t, err)
	require.Equal(t, draft.PreviewID, replayed.PreviewID)
	var count int64
	require.NoError(t, db.Model(&types.TenantSkillRevision{}).Where("revision = 0").Count(&count).Error)
	require.EqualValues(t, 1, count)
	current, err := svc.ReadCatalogFile(ctx, 1, cat.ID, "SKILL.md")
	require.NoError(t, err)
	require.Equal(t, personalManifest, current.Content, "preview must not change the active version")
	changed := request
	changed.SkillMD += "\nDifferent update"
	_, err = svc.ManagePersonalSkill(ctx, changed, "same-call")
	require.ErrorContains(t, err, "已保存其他")
	publish := types.PersonalSkillRequest{Action: "publish_update", SkillID: cat.ID, PreviewID: draft.PreviewID}
	result, err := svc.ManagePersonalSkill(ctx, publish, "publish")
	require.NoError(t, err)
	require.Equal(t, "published", result.Status)
	require.True(t, result.Verified)
	require.Equal(t, cat.ID, result.SkillID)
	require.EqualValues(t, 2, result.Revision)
	for path, want := range map[string]string{
		"scripts/run.py": "print('original')", "references/guide.md": "original reference",
	} {
		file, err := svc.ReadCatalogFile(ctx, 1, cat.ID, path)
		require.NoError(t, err)
		require.Equal(t, want, file.Content)
	}
	_, row, err := svc.resolveSkillRevision(ctx, 1, cat.ID, draft.PreviewID, true, false)
	require.NoError(t, err)
	bytes, err := svc.revisionArchive(ctx, cat, row)
	require.NoError(t, err)
	binary, err := readSkillZipFile(bytes, "assets/data.bin")
	require.NoError(t, err)
	require.Equal(t, []byte{0, 255, 1}, binary)
	_, err = svc.ManagePersonalSkill(ctx, publish, "retry-publish")
	require.NoError(t, err)
	_, err = svc.ManagePersonalSkill(ctx, request, "stale")
	require.ErrorContains(t, err, "版本已变化")
	history, err := svc.ListSkillRevisions(ctx, 1, cat.ID, 0)
	require.NoError(t, err)
	require.Len(t, history, 2)
	_, err = svc.RollbackSkillRevision(ctx, 1, cat.ID, history[1].ID, 2)
	require.NoError(t, err)
	_, err = svc.ManagePersonalSkill(ctx, publish, "after-rollback")
	require.ErrorContains(t, err, "当前技能版本")
}

func TestPersonalSkillUpdateRejectsUnauthorizedInvalidAndStaleRequests(t *testing.T) {
	svc, db, ctx := revisionFixture(t)
	cat, err := svc.CreatePersonalSkill(ctx, personalManifest, "create")
	require.NoError(t, err)
	grantTool(t, db, types.ToolShareSkill, cat.ID)
	for _, other := range []context.Context{serverToolUser(1, "other-user"), context.Background()} {
		_, err = svc.ManagePersonalSkill(other, types.PersonalSkillRequest{Action: "read", SkillID: cat.ID}, "read")
		require.Error(t, err)
	}
	api := types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalAPITenant, ID: "api"})
	_, err = svc.ManagePersonalSkill(api, types.PersonalSkillRequest{Action: "read", SkillID: cat.ID}, "api")
	require.Error(t, err)
	listed, err := svc.ManagePersonalSkill(serverToolUser(1, "other-user"),
		types.PersonalSkillRequest{Action: "list"}, "list")
	require.NoError(t, err)
	require.Empty(t, listed.Data["skills"])
	for _, files := range []map[string]string{
		{"../SKILL.md": "bad"},
		{"/workspace/SKILL.md": "bad"},
		{"SKILL.md": ""},
		{"SKILL.md": strings.ReplaceAll(personalManifest, "weekly-report", "renamed")},
	} {
		_, err = svc.ManagePersonalSkill(ctx, types.PersonalSkillRequest{
			Action: "preview_update", SkillID: cat.ID,
			BaseRevision: 1, Files: files,
		}, "invalid")
		require.Error(t, err)
	}
}
