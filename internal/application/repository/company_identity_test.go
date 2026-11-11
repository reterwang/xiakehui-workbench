package repository

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"os"
	"testing"
)

func TestCompanyIdentityMigrationAndBinding(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&types.User{}); err != nil {
		t.Fatal(err)
	}
	// Profile columns are already represented by the model; verify the actual
	// identity-table migration independently of AutoMigrate.
	sql, err := os.ReadFile("../../../migrations/sqlite/000058_company_sso.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Migrator().DropColumn(&types.User{}, "display_name"); err != nil {
		t.Fatal(err)
	}
	if err = db.Migrator().DropColumn(&types.User{}, "department_name"); err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(sql)).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"one", "two"} {
		if err = db.Create(&types.User{ID: id, Username: id, Email: id + "@example.com", IsActive: true}).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := &userRepository{db: db}
	ctx := context.Background()
	v := &types.CompanyIdentity{Provider: "uniqueauth", Subject: "record", WxID: "wx", UserID: "one"}
	if err = repo.BindCompanyIdentity(ctx, v); err != nil {
		t.Fatal(err)
	}
	if err = repo.BindCompanyIdentity(ctx, v); err != nil {
		t.Fatal(err)
	}
	v.UserID = "two"
	if repo.BindCompanyIdentity(ctx, v) == nil {
		t.Fatal("identity rebound")
	}
	v.Subject = "other"
	v.UserID = "one"
	if repo.BindCompanyIdentity(ctx, v) == nil {
		t.Fatal("duplicate user binding")
	}
}
