package zloop

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestZloopVerifiedMemberScope(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "scope.db")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.User{}, &types.Tenant{}, &types.TenantMember{}, &types.CompanyIdentity{}, &types.Session{}))
	for _, id := range []string{"alice", "bob", "inactive"} {
		require.NoError(t, db.Create(&types.User{ID: id, Username: id, Email: id + "@example.test", IsActive: true}).Error)
	}
	require.NoError(t, db.Model(&types.User{}).Where("id = ?", "inactive").Update("is_active", false).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 123, Name: "Team", Status: "active"}).Error)
	for _, id := range []string{"alice", "bob", "inactive"} {
		require.NoError(t, db.Create(&types.TenantMember{UserID: id, TenantID: 123, Role: types.TenantRoleViewer, Status: types.TenantMemberStatusActive}).Error)
	}
	require.NoError(t, db.Create(&types.CompanyIdentity{Provider: "uniqueauth", Subject: "directory-record", WxID: "qy-alice", UserID: "alice"}).Error)
	session := types.Session{UserID: "alice", TenantID: 123, Kind: types.SessionKindAssistant}
	require.NoError(t, db.Create(&session).Error)
	client := &Client{verifiedMembers: true}
	actorContext := func(userID string, workspaceID uint64, source string) context.Context {
		ctx := context.WithValue(t.Context(), types.TenantIDContextKey, workspaceID)
		ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: userID})
		return types.WithPrincipalAuthSource(ctx, source)
	}
	alice, allowed := client.Actor(actorContext("alice", 123, types.AuthSourceWeb), db)
	require.True(t, allowed)
	require.Equal(t, "qy-alice", alice.ExpectedUID)
	require.True(t, OwnsSession(t.Context(), db, alice, session.ID))
	sharedCtx := types.WithExecutionTenant(actorContext("alice", 123, types.AuthSourceWeb), 456)
	sharedActor, allowed := client.Actor(sharedCtx, db)
	require.True(t, allowed)
	require.Equal(t, alice, sharedActor)
	require.True(t, OwnsSession(sharedCtx, db, sharedActor, session.ID))
	bob, allowed := client.Actor(actorContext("bob", 123, types.AuthSourceWeb), db)
	require.True(t, allowed)
	require.Empty(t, bob.ExpectedUID)
	require.False(t, OwnsSession(t.Context(), db, bob, session.ID))
	require.False(t, client.Allows(Actor{UserID: "alice", WorkspaceID: 123, ExpectedUID: "qy-alice"}))
	for _, ctx := range []context.Context{
		actorContext("inactive", 123, types.AuthSourceWeb),
		actorContext("outside", 123, types.AuthSourceWeb),
		actorContext("alice", 456, types.AuthSourceWeb),
		actorContext("alice", 123, types.AuthSourceAPISignedToken),
	} {
		_, allowed = client.Actor(ctx, db)
		require.False(t, allowed)
	}
	require.NoError(t, db.Model(&types.TenantMember{}).Where("user_id = ?", "alice").Update("status", types.TenantMemberStatusSuspended).Error)
	_, allowed = client.Actor(actorContext("alice", 123, types.AuthSourceWeb), db)
	require.False(t, allowed)
}
