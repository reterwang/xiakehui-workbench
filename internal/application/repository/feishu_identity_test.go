package repository

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestFeishuIdentityMigrationAndBindingConflicts(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "identity.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err = db.Exec("CREATE TABLE users (id TEXT PRIMARY KEY, is_active BOOLEAN, deleted_at DATETIME)").Error; err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../../migrations/sqlite/000057_feishu_identities.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("INSERT INTO users (id,is_active) VALUES ('one',1),('two',1),('disabled',0)").Error; err != nil {
		t.Fatal(err)
	}
	r := &userRepository{db: db}
	ctx := context.Background()
	i := &types.FeishuIdentity{ClientID: "app", TenantKey: "company", OpenID: "open", UserID: "one"}
	if err = r.BindFeishuIdentity(ctx, i); err != nil {
		t.Fatal(err)
	}
	if err = r.BindFeishuIdentity(ctx, i); err != nil {
		t.Fatal("same binding should be idempotent", err)
	}
	conflict := *i
	conflict.UserID = "two"
	if r.BindFeishuIdentity(ctx, &conflict) == nil {
		t.Fatal("identity rebound to another account")
	}
	conflict = *i
	conflict.OpenID = "different"
	if r.BindFeishuIdentity(ctx, &conflict) == nil {
		t.Fatal("account bound to multiple identities")
	}
	conflict = *i
	conflict.OpenID = "disabled"
	conflict.UserID = "disabled"
	if r.BindFeishuIdentity(ctx, &conflict) == nil {
		t.Fatal("inactive account accepted")
	}
	stored, err := r.GetFeishuIdentity(ctx, "app", "company", "open")
	if err != nil || stored == nil || stored.UserID != "one" {
		t.Fatal("original identity changed", err)
	}
}
