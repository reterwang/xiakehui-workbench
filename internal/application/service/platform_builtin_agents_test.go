package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type platformBuiltinRepo struct {
	interfaces.CustomAgentRepository
	global *types.CustomAgent
	copied *types.CustomAgent
	err    error
}

func (r *platformBuiltinRepo) GetAgentByID(_ context.Context, _ string, tenantID uint64) (*types.CustomAgent, error) {
	if r.err != nil {
		return nil, r.err
	}
	b, _ := json.Marshal(r.global)
	var a types.CustomAgent
	_ = json.Unmarshal(b, &a)
	a.TenantID = tenantID
	return &a, nil
}
func (r *platformBuiltinRepo) ListAgentsByTenantID(context.Context, uint64) ([]*types.CustomAgent, error) {
	return []*types.CustomAgent{{ID: types.BuiltinQuickAnswerID, Config: types.CustomAgentConfig{ModelID: "obsolete"}}}, nil
}
func (r *platformBuiltinRepo) UpdateAgent(_ context.Context, a *types.CustomAgent) error {
	r.global = a
	return nil
}
func (r *platformBuiltinRepo) SetPlatformAgentDisabled(_ context.Context, _ *types.CustomAgent, disabled bool) error {
	r.global.PlatformDisabled = disabled
	return nil
}

func TestPlatformAgentDisableVisibility(t *testing.T) {
	require.NoError(t, types.LoadBuiltinAgentsConfig("../../../config"))
	repo := &platformBuiltinRepo{global: types.GetBuiltinAgent(types.BuiltinDataAnalystID, 10)}
	svc := &customAgentService{repo: repo}
	member := platformBuiltinContext(false, types.PrincipalWebUser)
	admin := platformBuiltinContext(true, types.PrincipalWebUser)
	api := platformBuiltinContext(true, types.PrincipalAPIPlatform)
	require.ErrorIs(t, svc.SetPlatformAgentDisabled(member, repo.global.ID, true), ErrCannotModifyBuiltin)
	require.ErrorIs(t, svc.SetPlatformAgentDisabled(api, repo.global.ID, true), ErrCannotModifyBuiltin)
	require.NoError(t, svc.SetPlatformAgentDisabled(admin, repo.global.ID, true))
	_, err := svc.GetAgentByID(member, repo.global.ID)
	require.ErrorIs(t, err, ErrPlatformAgentDisabled)
	managed, err := svc.GetAgentByID(admin, repo.global.ID)
	require.NoError(t, err)
	require.True(t, managed.IsPlatformAgentDisabled())
	require.NoError(t, svc.SetPlatformAgentDisabled(admin, repo.global.ID, false))
	active, err := svc.GetAgentByID(member, repo.global.ID)
	require.NoError(t, err)
	require.False(t, active.IsPlatformAgentDisabled())
}

func TestBuiltinFeishuCLIDefaultAndSavedOptOut(t *testing.T) {
	require.NoError(t, types.LoadBuiltinAgentsConfig("../../../config"))
	ctx := platformBuiltinContext(true, types.PrincipalWebUser)
	repo := &platformBuiltinRepo{err: repository.ErrCustomAgentNotFound}
	svc := &customAgentService{repo: repo}
	for _, id := range []string{
		types.BuiltinQuickAnswerID, types.BuiltinSmartReasoningID, types.BuiltinWikiResearcherID,
		types.BuiltinDataAnalystID, types.BuiltinWikiFixerID, types.BuiltinWeKnoraAssistantID,
	} {
		resolved, err := svc.GetAgentByID(ctx, id)
		require.NoError(t, err)
		if id == types.BuiltinQuickAnswerID {
			require.NotContains(t, resolved.Config.AllowedTools, tools.ToolFeishuCLI)
		} else {
			require.Contains(t, resolved.Config.AllowedTools, tools.ToolFeishuCLI, id)
		}
	}

	repo.err = nil
	repo.global = types.GetBuiltinAgent(types.BuiltinWikiResearcherID, 10)
	repo.global.Config.AllowedTools = []string{tools.ToolWikiReadPage}
	repo.global.Config.SystemPrompt = "Preserve the existing Wiki role."
	id := repo.global.ID
	resolved, err := svc.GetAgentByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, []string{tools.ToolWikiReadPage, tools.ToolZloop, tools.ToolFeishuCLI}, resolved.Config.AllowedTools)
	require.Equal(t, []string{tools.ToolWikiReadPage}, repo.global.Config.AllowedTools)

	resolved.Config.AllowedTools = []string{tools.ToolWikiReadPage, tools.ToolZloop}
	_, err = svc.UpdateAgent(ctx, resolved, nil)
	require.NoError(t, err)
	resolved, err = svc.GetAgentByID(ctx, id)
	require.NoError(t, err)
	require.True(t, resolved.Config.DisableDefaultFeishuCLI)
	require.NotContains(t, resolved.Config.AllowedTools, tools.ToolFeishuCLI)
	require.Equal(t, "Preserve the existing Wiki role.", resolved.Config.SystemPrompt)

	resolved.Config.AllowedTools = append(resolved.Config.AllowedTools, tools.ToolFeishuCLI)
	_, err = svc.UpdateAgent(ctx, resolved, nil)
	require.NoError(t, err)
	resolved, err = svc.GetAgentByID(ctx, id)
	require.NoError(t, err)
	require.False(t, resolved.Config.DisableDefaultFeishuCLI)
	require.Contains(t, resolved.Config.AllowedTools, tools.ToolFeishuCLI)
}

func (r *platformBuiltinRepo) CreateAgent(_ context.Context, a *types.CustomAgent) error {
	r.copied = a
	return nil
}

func platformBuiltinContext(admin bool, principal string) context.Context {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(20))
	ctx = context.WithValue(ctx, types.UserIDContextKey, "user")
	ctx = context.WithValue(ctx, types.SystemAdminContextKey, admin)
	return types.WithPrincipal(ctx, types.Principal{Type: principal, ID: "user"})
}

func TestPlatformBuiltinUpdateRequiresHumanSystemAdmin(t *testing.T) {
	require.NoError(t, types.LoadBuiltinAgentsConfig("../../../config"))
	for _, tc := range []struct {
		name      string
		admin     bool
		principal string
		allowed   bool
	}{
		{"普通用户", false, types.PrincipalWebUser, false},
		{"机器超管", true, types.PrincipalAPIPlatform, false},
		{"缺少身份", true, "", false},
		{"系统管理员", true, types.PrincipalWebUser, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &platformBuiltinRepo{global: types.GetBuiltinAgent(types.BuiltinQuickAnswerID, 10)}
			svc := &customAgentService{repo: repo}
			_, err := svc.UpdateAgent(platformBuiltinContext(tc.admin, tc.principal), &types.CustomAgent{ID: types.BuiltinQuickAnswerID, Config: types.CustomAgentConfig{ModelID: "global"}}, nil)
			if tc.allowed {
				require.NoError(t, err)
				require.Equal(t, "global", repo.global.Config.ModelID)
			} else {
				require.ErrorIs(t, err, ErrCannotModifyBuiltin)
			}
		})
	}
}

func TestPlatformBuiltinCopyRemainsIndependentAndListIgnoresLegacy(t *testing.T) {
	require.NoError(t, types.LoadBuiltinAgentsConfig("../../../config"))
	repo := &platformBuiltinRepo{global: types.GetBuiltinAgent(types.BuiltinQuickAnswerID, 10)}
	repo.global.Config.ModelID = "global-v1"
	svc := &customAgentService{repo: repo}
	ctx := platformBuiltinContext(false, types.PrincipalWebUser)
	copy, err := svc.CopyAgent(ctx, repo.global.ID)
	require.NoError(t, err)
	require.False(t, copy.IsBuiltin)
	require.NotEqual(t, repo.global.ID, copy.ID)
	require.EqualValues(t, 20, copy.TenantID)
	require.Equal(t, "user", copy.CreatedBy)
	repo.global.Config.ModelID = "global-v2"
	require.Equal(t, "global-v1", copy.Config.ModelID)
	agents, err := svc.ListAgents(ctx)
	require.NoError(t, err)
	for _, agent := range agents {
		if types.IsPlatformBuiltinAgent(agent.ID) {
			require.Equal(t, "global-v2", agent.Config.ModelID)
		}
	}
	repo.err = errors.New("database unavailable")
	_, err = svc.GetAgentByID(ctx, types.BuiltinQuickAnswerID)
	require.ErrorContains(t, err, "database unavailable", "不能在数据库异常时悄悄退回旧设置")
	repo.err = repository.ErrCustomAgentNotFound
	_, err = svc.CreateAgent(ctx, &types.CustomAgent{ID: types.BuiltinQuickAnswerID, Name: "forged"})
	require.ErrorIs(t, err, ErrCannotModifyBuiltin)
}

func TestPlatformBuiltinKnowledgeScopeUsesCallerAndCurrentSharing(t *testing.T) {
	require.NoError(t, types.LoadBuiltinAgentsConfig("../../../config"))
	repo := &platformBuiltinRepo{global: types.GetBuiltinAgent(types.BuiltinQuickAnswerID, 10)}
	repo.global.Config.KBSelectionMode = "selected"
	repo.global.Config.KnowledgeBases = []string{"own", "shared", "private", "missing"}
	shares := &suggestionKBShareService{allowed: map[string]bool{"shared": true}}
	svc := &customAgentService{repo: repo, kbShareService: shares, kbService: &suggestionKBService{kbs: map[string]*types.KnowledgeBase{
		"own": {ID: "own", TenantID: 20}, "shared": {ID: "shared", TenantID: 10}, "private": {ID: "private", TenantID: 10},
	}}}
	ctx := platformBuiltinContext(false, types.PrincipalWebUser)
	a, err := svc.GetAgentByID(ctx, repo.global.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"own", "shared"}, a.Config.KnowledgeBases)
	require.Len(t, repo.global.Config.KnowledgeBases, 4, "权限投影不能改写全局原始配置")
	shares.allowed["shared"] = false
	a, err = svc.GetAgentByID(ctx, repo.global.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"own"}, a.Config.KnowledgeBases)
	admin, err := svc.GetAgentByID(platformBuiltinContext(true, types.PrincipalWebUser), repo.global.ID)
	require.NoError(t, err)
	require.Len(t, admin.Config.KnowledgeBases, 4, "管理编辑仍显示完整配置")
	svc.kbService = nil
	a, err = svc.GetAgentByID(ctx, repo.global.ID)
	require.NoError(t, err)
	require.Empty(t, a.Config.KnowledgeBases)
	require.Equal(t, "selected", a.Config.KBSelectionMode, "无权限时不能退化成全部知识库")
}

func TestPlatformBuiltinModelIgnoresStaleClientOverride(t *testing.T) {
	svc := &sessionService{modelService: &stubModelService{modelsByID: map[string]*types.Model{
		"global": {ID: "global", Type: types.ModelTypeKnowledgeQA, AccountVisibility: types.ModelAccountVisibility{Mode: types.ModelAccountVisibilityAll}},
		"old":    {ID: "old", Type: types.ModelTypeKnowledgeQA, AccountVisibility: types.ModelAccountVisibility{Mode: types.ModelAccountVisibilityAll}},
	}}}
	req := &types.QARequest{SummaryModelID: "old", CustomAgent: &types.CustomAgent{
		ID: types.BuiltinQuickAnswerID, Config: types.CustomAgentConfig{ModelID: "global"},
	}}
	id, _, err := svc.resolveChatModelID(platformBuiltinContext(false, types.PrincipalWebUser), req, nil, nil)
	require.NoError(t, err)
	require.Equal(t, "global", id)
	req.CustomAgent.ID = "independent-copy"
	id, _, err = svc.resolveChatModelID(platformBuiltinContext(false, types.PrincipalWebUser), req, nil, nil)
	require.NoError(t, err)
	require.Equal(t, "old", id, "复制品保留原有独立模型选择规则")
	req.CustomAgent.PlatformProvided = true
	id, _, err = svc.resolveChatModelID(platformBuiltinContext(false, types.PrincipalWebUser), req, nil, nil)
	require.NoError(t, err)
	require.Equal(t, "global", id, "管理员创建的内置智能体同样固定统一模型")
}

func TestPlatformProvidedAgentsCreateUpdateCopyAndKnowledge(t *testing.T) {
	for _, tc := range []struct {
		name      string
		admin     bool
		principal string
		platform  bool
	}{
		{"普通用户", false, types.PrincipalWebUser, false},
		{"系统管理员", true, types.PrincipalWebUser, true},
		{"机器主体", true, types.PrincipalAPIPlatform, false},
		{"旧身份回退", true, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := platformBuiltinContext(tc.admin, tc.principal)
			repo := &platformBuiltinRepo{global: &types.CustomAgent{ID: "global", Name: "原智能体", IsBuiltin: true, PlatformProvided: true, Config: types.CustomAgentConfig{KBSelectionMode: "selected", KnowledgeBases: []string{"private"}, ModelID: "model"}}}
			svc := &customAgentService{repo: repo}
			created, err := svc.CreateAgent(ctx, &types.CustomAgent{Name: "新建", PlatformProvided: true, IsBuiltin: true})
			require.NoError(t, err)
			require.Equal(t, tc.platform, created.PlatformProvided)
			require.Equal(t, tc.platform, created.IsBuiltin)
			if tc.platform {
				require.Contains(t, created.Config.AllowedTools, tools.ToolFeishuCLI)
			} else {
				require.NotContains(t, created.Config.AllowedTools, tools.ToolFeishuCLI)
			}
			copy, err := svc.CopyAgent(ctx, "global")
			require.NoError(t, err)
			require.Equal(t, tc.platform, copy.PlatformProvided)
			require.Equal(t, tc.platform, copy.IsBuiltin)
			require.NotEqual(t, "global", copy.ID)
			require.Equal(t, "user", copy.CreatedBy)
			if !tc.platform {
				require.Empty(t, copy.Config.KnowledgeBases)
				require.Equal(t, "selected", copy.Config.KBSelectionMode)
			}
			_, err = svc.UpdateAgent(ctx, &types.CustomAgent{ID: "global", Name: "改名"}, nil)
			if tc.platform {
				require.NoError(t, err)
				require.Equal(t, "改名", repo.global.Name)
			} else {
				require.ErrorIs(t, err, ErrCannotModifyBuiltin)
			}
			require.ErrorIs(t, svc.DeleteAgent(ctx, "global"), ErrCannotDeleteBuiltin)
		})
	}
}
