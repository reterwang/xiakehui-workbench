package service

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrWorkspaceOwnershipForbidden = errors.New("仅平台管理员可交接空间")
	ErrWorkspaceOwnershipInvalid   = errors.New("请选择原所有者和不同的接替账号")
	ErrWorkspaceOwnershipConflict  = errors.New("原所有者或接替人的成员状态已变化，请刷新后重试")
	ErrWorkspaceSuccessorMissing   = errors.New("接替账号不存在、已停用或已删除")
)

// WorkspaceOwnershipService 复用空间成员角色，交接不改变资源归属及历史创建人。
type WorkspaceOwnershipService struct{ db *gorm.DB }

func NewWorkspaceOwnershipService(db *gorm.DB) *WorkspaceOwnershipService {
	return &WorkspaceOwnershipService{db: db}
}

// Transfer 将指定所有者降为只读成员，并将接替人加入或提升为所有者。
// 成员变更和审计必须一起提交，避免前端多次请求造成部分交接。
func (s *WorkspaceOwnershipService) Transfer(ctx context.Context, tenantID uint64, previousID, email string) error {
	principal, ok := types.PrincipalFromContext(ctx)
	if !ok || principal.Type != types.PrincipalWebUser || !types.IsSystemAdminFromContext(ctx) {
		return ErrWorkspaceOwnershipForbidden
	}
	previousID, email = strings.TrimSpace(previousID), strings.TrimSpace(email)
	if tenantID == 0 || previousID == "" || email == "" {
		return ErrWorkspaceOwnershipInvalid
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 空间行协调同时发起的交接；成员行锁与现有所有者降级／移除保护兼容。
		var tenant types.Tenant
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&tenant, tenantID).Error; err != nil {
			return err
		}
		var members []types.TenantMember
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ?", tenantID).
			Order("id ASC").Find(&members).Error; err != nil {
			return err
		}
		var previous *types.TenantMember
		for i := range members {
			if members[i].UserID == previousID {
				previous = &members[i]
				break
			}
		}
		if previous == nil || previous.Role != types.TenantRoleOwner || previous.Status != types.TenantMemberStatusActive {
			return ErrWorkspaceOwnershipConflict
		}
		var successor types.User
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("LOWER(email) = LOWER(?) AND is_active = ?", email, true).
			First(&successor).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrWorkspaceSuccessorMissing
		}
		if err != nil {
			return err
		}
		if successor.ID == previousID {
			return ErrWorkspaceOwnershipInvalid
		}
		if IsRootCopyUser(&successor) {
			return ErrWorkspaceRootCopyRequired
		}
		repo := repository.NewTenantMemberRepository(tx)
		member, err := repo.Get(ctx, successor.ID, tenantID)
		if err != nil {
			return err
		}
		if member != nil && member.Status != types.TenantMemberStatusActive {
			return ErrWorkspaceOwnershipConflict
		}
		// 审计由下方整笔交接事件统一写入，成员服务继续执行现有角色与最后所有者校验。
		service := NewTenantMemberService(repo, nil, nil, nil)
		oldRole := ""
		if member == nil {
			actor := principal.ID
			if _, err := service.AddMember(ctx, successor.ID, tenantID, types.TenantRoleOwner, &actor); err != nil {
				return err
			}
		} else {
			oldRole = string(member.Role)
			if err := service.UpdateRole(ctx, successor.ID, tenantID, types.TenantRoleOwner); err != nil {
				return err
			}
		}
		if err := service.UpdateRole(ctx, previousID, tenantID, types.TenantRoleViewer); err != nil {
			return err
		}
		details, _ := json.Marshal(map[string]string{
			"previous_owner_id": previousID, "successor_id": successor.ID,
			"previous_owner_new_role": string(types.TenantRoleViewer), "successor_old_role": oldRole,
			"successor_new_role": string(types.TenantRoleOwner),
		})
		return NewAuditLogService(repository.NewAuditLogRepository(tx)).Log(ctx, &types.AuditLog{
			TenantID: tenantID, ActorUserID: principal.ID, ActorRole: "system_admin",
			Action: types.AuditActionWorkspaceOwnershipTransferred, TargetType: "tenant",
			TargetID: strconv.FormatUint(tenantID, 10), TargetUserID: successor.ID,
			Outcome: types.AuditOutcomeSuccess, Details: types.JSON(details),
		})
	})
}
