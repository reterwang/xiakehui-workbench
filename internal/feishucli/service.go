package feishucli

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/datasource/connector/feishu/userauth"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// Service binds isolated CLI execution to the platform member's shared personal OAuth grant.
type Service struct {
	DB     *gorm.DB
	OAuth  *userauth.Service
	client *Client
}

// NewService reuses the same OAuth service as Feishu data sources.
func NewService(db *gorm.DB, oauth *userauth.Service) *Service {
	return &Service{DB: db, OAuth: oauth, client: New()}
}

// Actor verifies an active web user and workspace membership at the point of use.
func (s *Service) Actor(ctx context.Context) (Actor, error) {
	principal, ok := types.PrincipalFromContext(ctx)
	actor := Actor{TenantID: types.CallerFromContext(ctx).TenantID, UserID: principal.ID}
	if !ok || principal.Type != types.PrincipalWebUser ||
		types.PrincipalAuthSourceFromContext(ctx) != types.AuthSourceWeb || !actor.Valid() || s == nil || s.DB == nil {
		return Actor{}, errors.New("请使用当前侠客汇用户账号连接飞书")
	}
	var count int64
	err := s.DB.WithContext(ctx).Model(&types.TenantMember{}).
		Joins("JOIN users ON users.id = tenant_members.user_id "+
			"AND users.deleted_at IS NULL AND users.is_active = ?", true).
		Joins("JOIN tenants ON tenants.id = tenant_members.tenant_id "+
			"AND tenants.deleted_at IS NULL AND tenants.status = ?", "active").
		Where("tenant_members.tenant_id = ? AND tenant_members.user_id = ? AND tenant_members.status = ?",
			actor.TenantID, actor.UserID, types.TenantMemberStatusActive).Count(&count).Error
	if err != nil || count != 1 {
		return Actor{}, errors.New("当前工作空间成员身份无效")
	}
	return actor, nil
}

// OwnsSession rejects shared and unattended sessions owned by anyone other than the caller.
func (s *Service) OwnsSession(ctx context.Context, actor Actor, id string) bool {
	if id == "" {
		return false
	}
	var count int64
	return s.DB.WithContext(ctx).Model(&types.Session{}).
		Where("id = ? AND tenant_id = ? AND user_id = ? AND kind IN ?",
			id, actor.TenantID, actor.UserID, []string{"", types.SessionKindAssistant}).
		Count(&count).Error == nil && count == 1
}

// Ready reports whether the isolated CLI runtime is installed and reachable.
func (s *Service) Ready(ctx context.Context) bool {
	return s != nil && s.client != nil && s.client.Ready(ctx)
}

// Run obtains the caller's grant again for every execution, including after an approval wait.
func (s *Service) Run(ctx context.Context, actor Actor, request Request) (Result, error) {
	current, err := s.Actor(ctx)
	if err != nil || current != actor {
		return Result{}, errors.New("飞书调用身份已变化，请重新连接")
	}
	var app userauth.App
	var token string
	if request.Mode == "call" {
		var ok bool
		app, ok = s.OAuth.DefaultApp()
		if !ok {
			return Result{}, errors.New("统一飞书应用尚未配置")
		}
		token, _, err = s.OAuth.AccessToken(ctx, actor.TenantID, actor.UserID, app, "")
		if err != nil {
			return Result{}, errors.New("飞书授权已失效，请到工具箱 → 我的飞书连接重新授权")
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	result, err := s.client.Run(runCtx, actor, app.ID, token, request)
	cancel()
	if err == nil && request.Mode == "call" {
		result.Permission = s.documentPermissionAction(ctx, actor, app, request, result)
	}
	return result, err
}

// Help reads metadata only after rechecking the current member identity.
func (s *Service) Help(ctx context.Context, actor Actor, command []string) (string, string, error) {
	current, err := s.Actor(ctx)
	if err != nil || current != actor {
		return "", "", errors.New("无效的飞书调用身份")
	}
	return s.client.Help(ctx, actor, command)
}
