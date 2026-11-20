package zloop

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func (client *Client) Actor(ctx context.Context, db *gorm.DB) (Actor, bool) {
	principal, authenticated := types.PrincipalFromContext(ctx)
	workspaceID := types.CallerFromContext(ctx).TenantID
	actor := Actor{UserID: principal.ID, WorkspaceID: workspaceID}
	if !authenticated || principal.Type != types.PrincipalWebUser ||
		types.PrincipalAuthSourceFromContext(ctx) != types.AuthSourceWeb || db == nil ||
		workspaceID == 0 || (!client.UsesVerifiedMembers() && !client.Allows(actor)) {
		return Actor{}, false
	}
	var membership types.TenantMember
	err := db.WithContext(ctx).Select("tenant_members.id").
		Joins("JOIN tenants ON tenants.id = tenant_members.tenant_id AND tenants.deleted_at IS NULL AND tenants.status = ?", "active").
		Joins("JOIN users ON users.id = tenant_members.user_id AND users.deleted_at IS NULL AND users.is_active = ?", true).
		Where("tenant_members.tenant_id = ? AND tenant_members.user_id = ? AND tenant_members.status = ?",
			actor.WorkspaceID, actor.UserID, types.TenantMemberStatusActive).Take(&membership).Error
	if err != nil {
		return Actor{}, false
	}
	actor.verifiedMember = true
	if client.UsesVerifiedMembers() {
		var identity types.CompanyIdentity
		err = db.WithContext(ctx).Select("subject", "wx_id").
			Where("provider = ? AND user_id = ?", "uniqueauth", actor.UserID).Take(&identity).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return Actor{}, false
		}
		actor.CompanySubject = identity.Subject
		if ValidCompanyUID(identity.WxID) {
			actor.ExpectedUID = identity.WxID
		}
	}
	return actor, true
}

func ValidCompanyUID(uid string) bool {
	return uid != "" && len(uid) <= 128 && strings.TrimSpace(uid) == uid && strings.IndexFunc(uid, unicode.IsControl) == -1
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
