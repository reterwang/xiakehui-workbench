package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestSystemAdminSwitchPreferenceAndRevocation(t *testing.T) {
	ctx := context.Background()
	repo := &switchTenantUserRepo{users: map[string]types.User{
		"operator": {ID: "operator", TenantID: 7, IsSystemAdmin: true},
	}}
	// Only real membership is home; a foreign switch must not add another.
	members := &membershipLookupService{byTenant: map[uint64]*types.TenantMember{
		7: {TenantID: 7, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
	}}
	svc := newSwitchTenantTestService(repo, members)
	user, _ := repo.GetUserByID(ctx, "operator")
	response, err := svc.SwitchTenant(ctx, user, 42, "")
	if err != nil || response == nil || response.User.ID != user.ID {
		t.Fatalf("switch failed or changed identity: response=%+v err=%v", response, err)
	}
	stored, _ := repo.GetUserByID(ctx, user.ID)
	if got := svc.resolveActiveTenantID(ctx, stored); got != 42 {
		t.Fatalf("preferred tenant=%d want=42", got)
	}
	stored.IsSystemAdmin = false
	if got := svc.resolveActiveTenantID(ctx, stored); got != 7 {
		t.Fatalf("revoked administrator tenant=%d want home=7", got)
	}
	if stored.Preferences.LastActiveTenantID != nil {
		t.Fatal("invalid preference must be cleared after revocation")
	}
	if len(members.byTenant) != 1 || members.byTenant[42] != nil {
		t.Fatal("switch created persistent membership")
	}
}
