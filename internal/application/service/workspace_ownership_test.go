package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func ownershipFixture(t *testing.T) (*gorm.DB, context.Context) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, db.AutoMigrate(&types.User{}, &types.Tenant{}, &types.TenantMember{}, &types.AuditLog{}, &types.KnowledgeBase{}, &types.Knowledge{}, &types.Session{}))
	for _, id := range []string{"a", "b", "c"} {
		require.NoError(t, db.Create(&types.User{ID: id, Username: id, Email: id + "@example.test", TenantID: 2}).Error)
	}
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "A 的空间"}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 2, Name: "其他空间"}).Error)
	for _, member := range []types.TenantMember{
		{UserID: "a", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
		{UserID: "c", TenantID: 1, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive},
		{UserID: "b", TenantID: 2, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
	} {
		require.NoError(t, db.Create(&member).Error)
	}
	ctx := context.WithValue(context.Background(), types.SystemAdminContextKey, true)
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "operator"})
	return db, ctx
}

func ownershipRole(t *testing.T, db *gorm.DB, user string, tenant uint64) types.TenantRole {
	t.Helper()
	var member types.TenantMember
	require.NoError(t, db.Where("user_id = ? AND tenant_id = ?", user, tenant).First(&member).Error)
	require.Equal(t, types.TenantMemberStatusActive, member.Status)
	return member.Role
}

func TestWorkspaceOwnershipTransfersAllResourcesByRole(t *testing.T) {
	for _, role := range []types.TenantRole{"", types.TenantRoleViewer, types.TenantRoleContributor, types.TenantRoleAdmin, types.TenantRoleOwner} {
		t.Run("successor_"+string(role), func(t *testing.T) {
			db, ctx := ownershipFixture(t)
			if role != "" {
				require.NoError(t, db.Create(&types.TenantMember{UserID: "b", TenantID: 1, Role: role, Status: types.TenantMemberStatusActive}).Error)
			}
			require.NoError(t, db.Create(&types.KnowledgeBase{ID: "kb", Name: "知识库", TenantID: 1, CreatorID: "a"}).Error)
			require.NoError(t, db.Create(&types.Knowledge{ID: "doc", TenantID: 1, KnowledgeBaseID: "kb", Title: "文档"}).Error)
			require.NoError(t, db.Create(&types.Session{ID: "chat", TenantID: 1, UserID: "a"}).Error)
			var beforeKB types.KnowledgeBase
			var beforeDoc types.Knowledge
			var beforeChat types.Session
			require.NoError(t, db.First(&beforeKB, "id = ?", "kb").Error)
			require.NoError(t, db.First(&beforeDoc, "id = ?", "doc").Error)
			require.NoError(t, db.First(&beforeChat, "user_id = ?", "a").Error)
			var beforeUsers []types.User
			require.NoError(t, db.Order("id").Find(&beforeUsers).Error)

			s := NewWorkspaceOwnershipService(db)
			require.NoError(t, s.Transfer(ctx, 1, "a", " B@EXAMPLE.TEST "))
			require.Equal(t, types.TenantRoleViewer, ownershipRole(t, db, "a", 1))
			require.Equal(t, types.TenantRoleOwner, ownershipRole(t, db, "b", 1))
			require.Equal(t, types.TenantRoleContributor, ownershipRole(t, db, "c", 1))
			require.Equal(t, types.TenantRoleOwner, ownershipRole(t, db, "b", 2))
			var afterKB types.KnowledgeBase
			var afterDoc types.Knowledge
			var afterChat types.Session
			require.NoError(t, db.First(&afterKB, "id = ?", "kb").Error)
			require.NoError(t, db.First(&afterDoc, "id = ?", "doc").Error)
			require.NoError(t, db.First(&afterChat, "user_id = ?", "a").Error)
			require.Equal(t, beforeKB, afterKB)
			require.Equal(t, beforeDoc, afterDoc)
			require.Equal(t, beforeChat, afterChat)
			var afterUsers []types.User
			require.NoError(t, db.Order("id").Find(&afterUsers).Error)
			require.Equal(t, beforeUsers, afterUsers)
			var tenant types.Tenant
			require.NoError(t, db.First(&tenant, 1).Error)
			require.Equal(t, "A 的空间", tenant.Name)

			// 原创建人降为只读后不能借创建人身份编辑，接替人可管理同一知识库。
			_, err := access.CheckOwnershipOrRole(access.OwnershipRequest{UserID: "a", Role: ownershipRole(t, db, "a", 1), Enforce: true}, types.TenantRoleAdmin, func() (string, error) { return afterKB.CreatorID, nil })
			require.ErrorIs(t, err, access.ErrOwnershipForbidden)
			_, err = access.CheckOwnershipOrRole(access.OwnershipRequest{UserID: "b", Role: ownershipRole(t, db, "b", 1), Enforce: true}, types.TenantRoleAdmin, nil)
			require.NoError(t, err)
			var logs []types.AuditLog
			require.NoError(t, db.Find(&logs).Error)
			require.Len(t, logs, 1)
			require.Equal(t, "operator", logs[0].ActorUserID)
			require.Equal(t, uint64(1), logs[0].TenantID)
			require.Equal(t, types.AuditActionWorkspaceOwnershipTransferred, logs[0].Action)
			var details map[string]string
			require.NoError(t, json.Unmarshal(logs[0].Details, &details))
			require.Equal(t, "a", details["previous_owner_id"])
			require.Equal(t, "b", details["successor_id"])
			require.Equal(t, "viewer", details["previous_owner_new_role"])
			require.ErrorIs(t, s.Transfer(ctx, 1, "a", "c@example.test"), ErrWorkspaceOwnershipConflict)
			require.Equal(t, types.TenantRoleContributor, ownershipRole(t, db, "c", 1))
		})
	}
}

func TestWorkspaceOwnershipRejectsInvalidAndUnavailableMembers(t *testing.T) {
	for _, scenario := range []string{"same_user", "not_owner", "wrong_space", "inactive_user", "deleted_user", "missing_user", "suspended_successor", "suspended_owner", "non_admin", "api_key"} {
		t.Run(scenario, func(t *testing.T) {
			db, ctx := ownershipFixture(t)
			tenant, previous, email := uint64(1), "a", "b@example.test"
			switch scenario {
			case "same_user":
				email = "a@example.test"
			case "not_owner":
				previous = "c"
			case "wrong_space":
				tenant = 2
			case "inactive_user":
				require.NoError(t, db.Model(&types.User{}).Where("id = ?", "b").Update("is_active", false).Error)
			case "deleted_user":
				require.NoError(t, db.Delete(&types.User{}, "id = ?", "b").Error)
			case "missing_user":
				email = "missing@example.test"
			case "suspended_successor":
				require.NoError(t, db.Create(&types.TenantMember{UserID: "b", TenantID: 1, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusSuspended}).Error)
			case "suspended_owner":
				require.NoError(t, db.Model(&types.TenantMember{}).Where("user_id = ? AND tenant_id = ?", "a", 1).Update("status", types.TenantMemberStatusSuspended).Error)
			case "non_admin":
				ctx = context.WithValue(ctx, types.SystemAdminContextKey, false)
			case "api_key":
				ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalAPIPlatform, ID: "key"})
			}
			var before []types.TenantMember
			require.NoError(t, db.Order("id").Find(&before).Error)
			require.Error(t, NewWorkspaceOwnershipService(db).Transfer(ctx, tenant, previous, email))
			var after []types.TenantMember
			require.NoError(t, db.Order("id").Find(&after).Error)
			require.Equal(t, before, after)
			var count int64
			require.NoError(t, db.Model(&types.AuditLog{}).Count(&count).Error)
			require.Zero(t, count)
		})
	}
}

func TestWorkspaceOwnershipRollsBackPromotionOnDemotionOrAuditFailure(t *testing.T) {
	for _, fail := range []string{"demotion", "audit"} {
		for _, existing := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s_existing_%t", fail, existing), func(t *testing.T) {
				db, ctx := ownershipFixture(t)
				if existing {
					require.NoError(t, db.Create(&types.TenantMember{UserID: "b", TenantID: 1, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive}).Error)
				}
				trigger := `CREATE TRIGGER fail_transfer BEFORE UPDATE OF role ON tenant_members WHEN OLD.user_id = 'a' BEGIN SELECT RAISE(ABORT, 'injected demotion failure'); END`
				if fail == "audit" {
					trigger = `CREATE TRIGGER fail_transfer BEFORE INSERT ON audit_logs BEGIN SELECT RAISE(ABORT, 'injected audit failure'); END`
				}
				require.NoError(t, db.Exec(trigger).Error)
				require.Error(t, NewWorkspaceOwnershipService(db).Transfer(ctx, 1, "a", "b@example.test"))
				require.Equal(t, types.TenantRoleOwner, ownershipRole(t, db, "a", 1))
				if existing {
					require.Equal(t, types.TenantRoleViewer, ownershipRole(t, db, "b", 1))
				} else {
					var count int64
					require.NoError(t, db.Model(&types.TenantMember{}).Where("user_id = ? AND tenant_id = ?", "b", 1).Count(&count).Error)
					require.Zero(t, count)
				}
			})
		}
	}
}

func TestWorkspaceOwnershipConcurrentTransfersPostgres(t *testing.T) {
	dsn := os.Getenv("WEKNORA_OWNERSHIP_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("设置 WEKNORA_OWNERSHIP_TEST_POSTGRES_DSN 才运行隔离 PostgreSQL 并发交接验证")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	admin, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = admin.Close() })
	schema := "ownership_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, db.Exec("CREATE SCHEMA "+schema).Error)
	t.Cleanup(func() { require.NoError(t, db.Exec("DROP SCHEMA "+schema+" CASCADE").Error) })
	// 专用测试 DSN 使用 keyword 格式；每次运行只操作独立 schema。
	scoped, err := gorm.Open(postgres.Open(dsn+" search_path="+schema), &gorm.Config{})
	require.NoError(t, err)
	pool, err := scoped.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = pool.Close() })
	require.NoError(t, scoped.AutoMigrate(&types.User{}, &types.Tenant{}, &types.TenantMember{}, &types.AuditLog{}))
	require.NoError(t, scoped.Create(&types.Tenant{ID: 1, Name: "原空间"}).Error)
	for _, id := range []string{"a", "b", "c"} {
		require.NoError(t, scoped.Create(&types.User{ID: id, Username: id, Email: id + "@example.test", TenantID: 1}).Error)
	}
	require.NoError(t, scoped.Create(&types.TenantMember{UserID: "a", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive}).Error)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ctx = context.WithValue(ctx, types.SystemAdminContextKey, true)
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "operator"})
	s := NewWorkspaceOwnershipService(scoped)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, email := range []string{"b@example.test", "c@example.test"} {
		go func() { <-start; results <- s.Transfer(ctx, 1, "a", email) }()
	}
	close(start)
	first, second := <-results, <-results
	if first == nil {
		require.ErrorIs(t, second, ErrWorkspaceOwnershipConflict)
	} else {
		require.ErrorIs(t, first, ErrWorkspaceOwnershipConflict)
		require.NoError(t, second)
	}
	require.Equal(t, types.TenantRoleViewer, ownershipRole(t, scoped, "a", 1))
	var count int64
	require.NoError(t, scoped.Model(&types.TenantMember{}).Where("tenant_id = ? AND role = ?", 1, types.TenantRoleOwner).Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.NoError(t, scoped.Model(&types.AuditLog{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
}
