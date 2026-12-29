package feishucli

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPersonalCLIRejectsMachineIdentityOtherSessionAndInactiveMembership(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	for _, q := range []string{
		`CREATE TABLE users(id TEXT PRIMARY KEY,is_active BOOLEAN,deleted_at DATETIME)`,
		`CREATE TABLE tenants(id INTEGER PRIMARY KEY,status TEXT,deleted_at DATETIME)`,
		`CREATE TABLE tenant_members(id INTEGER PRIMARY KEY,tenant_id INTEGER,
			user_id TEXT,status TEXT,deleted_at DATETIME)`,
		`CREATE TABLE sessions(id TEXT PRIMARY KEY,tenant_id INTEGER,user_id TEXT,kind TEXT,deleted_at DATETIME)`,
		`INSERT INTO users(id,is_active) VALUES('alice',true),('bob',true)`,
		`INSERT INTO tenants(id,status) VALUES(7,'active'),(8,'active')`,
		`INSERT INTO tenant_members(tenant_id,user_id,status) VALUES(7,'alice','active'),(7,'bob','active')`,
		`INSERT INTO sessions(id,tenant_id,user_id,kind)
			VALUES('alice-session',7,'alice',''),('bob-session',7,'bob','')`,
	} {
		require.NoError(t, db.Exec(q).Error)
	}
	s := &Service{DB: db}
	ctx := types.WithPrincipal(context.Background(), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	ctx = types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
	ctx = types.WithCaller(ctx, types.Caller{TenantID: 7, UserID: "alice"})
	actor, err := s.Actor(ctx)
	require.NoError(t, err)
	require.Equal(t, Actor{7, "alice"}, actor)
	require.True(t, s.OwnsSession(ctx, actor, "alice-session"))
	require.False(t, s.OwnsSession(ctx, actor, "bob-session"))
	_, err = s.Actor(types.WithCaller(ctx, types.Caller{TenantID: 8, UserID: "alice"}))
	require.Error(t, err)
	_, err = s.Actor(types.WithPrincipalAuthSource(ctx, "api_key"))
	require.Error(t, err)
	require.NoError(t, db.Exec(`UPDATE tenant_members SET status='suspended' WHERE user_id='alice'`).Error)
	_, err = s.Actor(ctx)
	require.Error(t, err)
}
