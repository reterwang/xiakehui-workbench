package zloop

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func (client *Client) Actor(ctx context.Context, db *gorm.DB) (Actor, bool) {
	principal, authenticated := types.PrincipalFromContext(ctx)
	workspaceID, _ := types.TenantIDFromContext(ctx)
	actor := Actor{UserID: principal.ID, WorkspaceID: workspaceID}
	if !authenticated || principal.Type != types.PrincipalWebUser ||
		types.PrincipalAuthSourceFromContext(ctx) != types.AuthSourceWeb || !client.Allows(actor) || db == nil {
		return Actor{}, false
	}
	var membership types.TenantMember
	err := db.WithContext(ctx).Select("tenant_members.id").
		Joins("JOIN tenants ON tenants.id = tenant_members.tenant_id AND tenants.deleted_at IS NULL AND tenants.status = ?", "active").
		Where("tenant_members.tenant_id = ? AND tenant_members.user_id = ? AND tenant_members.status = ?",
			actor.WorkspaceID, actor.UserID, types.TenantMemberStatusActive).Take(&membership).Error
	return actor, err == nil
}

func OwnsSession(ctx context.Context, db *gorm.DB, actor Actor, sessionID string) bool {
	if db == nil || sessionID == "" || actor.UserID == "" || actor.WorkspaceID == 0 {
		return false
	}
	var session types.Session
	return db.WithContext(ctx).Select("id").
		Where("id = ? AND tenant_id = ? AND user_id = ? AND kind IN ?",
			sessionID, actor.WorkspaceID, actor.UserID, []string{"", types.SessionKindAssistant}).
		Take(&session).Error == nil
}
