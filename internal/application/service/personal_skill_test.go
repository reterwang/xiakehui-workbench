package service

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

const personalManifest = "---\nname: weekly-report\n" +
	"description: Prepare a weekly report from confirmed facts.\n---\n\n# Weekly report\n\n" +
	"Use when the user asks for a weekly report. Collect the supplied progress, blockers and next steps; " +
	"output a Markdown report. Never invent data.\n"

func TestPersonalSkillCreationOwnershipRetryAndUploadCompatibility(t *testing.T) {
	svc, db, ctx := revisionFixture(t)
	// Shared agent execution in another space must not change the caller's destination.
	shared := types.WithExecutionTenant(ctx, 2)
	cat, err := svc.CreatePersonalSkill(shared, personalManifest, "session/message/call")
	require.NoError(t, err)
	require.EqualValues(t, 1, cat.TenantID)
	require.Equal(t, "manager", cat.CreatedBy)
	require.False(t, cat.PlatformProvided)
	require.EqualValues(t, 1, cat.Revision)
	file, err := svc.ReadCatalogFile(ctx, 1, cat.ID, "SKILL.md")
	require.NoError(t, err)
	require.Equal(t, personalManifest, file.Content)
	again, err := svc.CreatePersonalSkill(ctx, personalManifest, "session/message/call")
	require.NoError(t, err)
	require.Equal(t, cat.ID, again.ID)
	_, err = svc.CreatePersonalSkill(ctx,
		strings.ReplaceAll(personalManifest, "weekly-report", "another"), "session/message/call")
	require.Error(t, err)
	_, err = svc.CreatePersonalSkill(ctx,
		strings.ReplaceAll(personalManifest, "Never invent data", "changed"), "another-call")
	require.ErrorContains(t, err, "同名")
	var count int64
	require.NoError(t, db.Model(&types.TenantSkillCatalogEntity{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.NoError(t, db.Model(&types.TenantSkillRevision{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	other, err := svc.CreatePersonalSkill(serverToolUser(1, "other-user"), personalManifest, "session/message/call")
	require.NoError(t, err)
	require.NotEqual(t, cat.ID, other.ID)
	_, err = svc.ReadCatalogFile(serverToolUser(1, "other-user"), 1, cat.ID, "SKILL.md")
	require.Error(t, err)
	// Existing same-name ZIP upload still updates the definition and records a revision.
	updated, err := svc.RegisterCatalogFromArchive(ctx, 1,
		revisionZip(t, "weekly-report", "2", "updated through upload"))
	require.NoError(t, err)
	require.Equal(t, cat.ID, updated.ID)
	require.EqualValues(t, 2, updated.Revision)
}

func TestPersonalSkillToolRegistrationIsExplicitAndIndependentOfSandbox(t *testing.T) {
	_, db, ctx := revisionFixture(t)
	for _, test := range []struct {
		name    string
		allowed []string
		want    bool
	}{
		{"defaults off", nil, false},
		{"empty off", []string{}, false},
		{"explicit on", []string{tools.ToolCreatePersonalSkill}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			model := &fakeAgentChatModel{}
			engine, err := (&agentService{db: db}).CreateAgentEngine(ctx,
				&types.AgentConfig{AllowedTools: test.allowed, SkillsEnabled: false},
				model, nil, nil, "session", "message")
			require.NoError(t, err)
			_, err = engine.Execute(ctx, "session", "message", "hello", nil)
			require.NoError(t, err)
			require.Equal(t, test.want, slices.Contains(model.lastToolNames, tools.ToolCreatePersonalSkill))
		})
	}
}

func TestPersonalSkillAdminStaysPrivateAndRejectsNonWebIdentity(t *testing.T) {
	svc, _, ctx := revisionFixture(t)
	admin := context.WithValue(ctx, types.SystemAdminContextKey, true)
	cat, err := svc.CreatePersonalSkill(admin, personalManifest, "admin-call")
	require.NoError(t, err)
	require.False(t, cat.PlatformProvided)
	require.Equal(t, "manager", cat.CreatedBy)
	for _, bad := range []context.Context{
		context.Background(),
		types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalAPITenant, ID: "api"}),
		types.WithPrincipal(ctx, types.Principal{
			Type: types.PrincipalWebUser, ID: "manager", ActingVia: "automation:test",
		}),
	} {
		_, err := svc.CreatePersonalSkill(bad, personalManifest, "bad-call")
		require.Error(t, err)
	}
	_, err = svc.CreatePersonalSkill(ctx, "---\nname: missing-description\n---\n", "invalid")
	require.Error(t, err)
	_, err = svc.CreatePersonalSkill(ctx, strings.Repeat("a", personalSkillMaxBytes+1), "large")
	require.Error(t, err)
}
