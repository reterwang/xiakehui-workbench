package service

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
)

type adminRegistrationStub struct {
	interfaces.UserService
	calls int
}

func (s *adminRegistrationStub) Register(_ context.Context, r *types.RegisterRequest) (*types.User, error) {
	s.calls++
	return &types.User{IsSystemAdmin: r.SystemAdmin}, nil
}
func TestAdminInvitationRotationAndRegistration(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&adminInvitation{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(1)
	users := &adminRegistrationStub{}
	s := NewAdminAccessService(db, users)
	ctx := context.Background()
	if _, err = s.Register(ctx, "missing", &types.RegisterRequest{}); !errors.Is(err, ErrAdminInvite) {
		t.Fatal(err)
	}
	first, err := s.Invitation(ctx, "admin", false)
	if err != nil || len(first) != 48 {
		t.Fatal(err)
	}
	again, _ := s.Invitation(ctx, "other", false)
	if again != first {
		t.Fatal("GET changed shared code")
	}
	for i := 0; i < 2; i++ {
		u, err := s.Register(ctx, first, &types.RegisterRequest{})
		if err != nil || !u.IsSystemAdmin {
			t.Fatal(err)
		}
	}
	next, err := s.Invitation(ctx, "admin", true)
	if err != nil || next == first {
		t.Fatal(err)
	}
	if _, err = s.Register(ctx, first, &types.RegisterRequest{}); !errors.Is(err, ErrAdminInvite) {
		t.Fatal("old code accepted")
	}
	if users.calls != 2 {
		t.Fatal("invalid invitation reached provisioning")
	}
	u, err := s.Register(ctx, next, &types.RegisterRequest{})
	if err != nil || !u.IsSystemAdmin {
		t.Fatal(err)
	}
	var req types.RegisterRequest
	if err = json.Unmarshal([]byte(`{"SystemAdmin":true,"is_system_admin":true}`), &req); err != nil || req.SystemAdmin {
		t.Fatal("client assigned role")
	}
}
func TestSystemAdminPasswordLoginByUsernameOrEmail(t *testing.T) {
	s, r := companyTestService()
	hash, _ := bcrypt.GenerateFromPassword([]byte("test12"), bcrypt.MinCost)
	r.users["a"] = &types.User{ID: "a", Username: "root", Email: "root@example.com", PasswordHash: string(hash), IsActive: true, IsSystemAdmin: true, TenantID: 7}
	for _, id := range []string{"root", "root@example.com"} {
		v, err := s.Login(context.Background(), &types.LoginRequest{Email: id, Password: "test12"})
		if err != nil || !v.Success || !v.User.IsSystemAdmin {
			t.Fatal("admin login rejected", err)
		}
	}
	r.users["a"].IsSystemAdmin = false
	v, err := s.Login(context.Background(), &types.LoginRequest{Email: "root", Password: "test12"})
	if err != nil || v.Success || v.Token != "" {
		t.Fatal("ordinary password login allowed")
	}
	r.users["a"].IsSystemAdmin = true
	r.users["a"].IsActive = false
	v, _ = s.Login(context.Background(), &types.LoginRequest{Email: "root", Password: "test12"})
	if v.Success {
		t.Fatal("disabled admin accepted")
	}
}
