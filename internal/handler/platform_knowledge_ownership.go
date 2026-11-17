package handler

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// 平台列表分别展示空间当前所有者和知识库历史创建者，不从空间名称推断归属。
type platformOwnershipUser struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

type platformOwnershipTransfer struct {
	CreatedAt     time.Time             `json:"created_at"`
	PreviousOwner platformOwnershipUser `json:"previous_owner"`
	Successor     platformOwnershipUser `json:"successor"`
}

type platformKnowledgeBaseRow struct {
	ID                    string                     `json:"id"`
	TenantID              uint64                     `json:"tenant_id"`
	Name                  string                     `json:"name"`
	CreatorID             string                     `json:"creator_id"`
	CreatedAt             time.Time                  `json:"created_at"`
	UpdatedAt             time.Time                  `json:"updated_at"`
	Creator               platformOwnershipUser      `json:"creator" gorm:"-"`
	WorkspaceOwners       []platformOwnershipUser    `json:"workspace_owners" gorm:"-"`
	LastOwnershipTransfer *platformOwnershipTransfer `json:"last_ownership_transfer" gorm:"-"`
}

func (h *PlatformManagementHandler) populateKnowledgeBaseOwnership(ctx context.Context, rows []platformKnowledgeBaseRow) error {
	if len(rows) == 0 {
		return nil
	}
	db := h.db.WithContext(ctx)
	tenantIDs := make([]uint64, 0, len(rows))
	seenTenants := make(map[uint64]bool)
	userIDs := make(map[string]bool)
	for _, row := range rows {
		if !seenTenants[row.TenantID] {
			tenantIDs = append(tenantIDs, row.TenantID)
			seenTenants[row.TenantID] = true
		}
		userIDs[row.CreatorID] = true
	}
	var members []struct {
		TenantID uint64
		UserID   string
	}
	if err := db.Model(&types.TenantMember{}).Select("tenant_id, user_id").
		Where("tenant_id IN ? AND role = ? AND status = ?", tenantIDs, types.TenantRoleOwner, types.TenantMemberStatusActive).
		Order("tenant_id ASC, joined_at ASC, id ASC").Find(&members).Error; err != nil {
		return err
	}
	for _, member := range members {
		userIDs[member.UserID] = true
	}

	// 审计 ID 单调递增；仅取每个空间最近的成功交接。复制和失败操作不表示归属改变。
	latest := db.Model(&types.AuditLog{}).Select("MAX(id)").
		Where("tenant_id IN ? AND action = ? AND outcome = ?", tenantIDs, types.AuditActionWorkspaceOwnershipTransferred, types.AuditOutcomeSuccess).
		Group("tenant_id")
	var audits []types.AuditLog
	if err := db.Select("id, tenant_id, created_at, details").Where("id IN (?)", latest).Find(&audits).Error; err != nil {
		return err
	}
	type transferIDs struct {
		PreviousOwnerID string `json:"previous_owner_id"`
		SuccessorID     string `json:"successor_id"`
	}
	transfers := make(map[uint64]transferIDs, len(audits))
	for _, audit := range audits {
		var ids transferIDs
		if err := json.Unmarshal(audit.Details, &ids); err != nil {
			return err
		}
		transfers[audit.TenantID] = ids
		userIDs[ids.PreviousOwnerID], userIDs[ids.SuccessorID] = true, true
	}
	ids := make([]string, 0, len(userIDs))
	for id := range userIDs {
		if id != "" {
			ids = append(ids, id)
		}
	}
	var users []platformOwnershipUser
	if len(ids) > 0 {
		if err := db.Model(&types.User{}).Select("id, username, display_name").Where("id IN ?", ids).Find(&users).Error; err != nil {
			return err
		}
	}
	usersByID := make(map[string]platformOwnershipUser, len(users))
	for _, user := range users {
		usersByID[user.ID] = user
	}
	userForID := func(id string) platformOwnershipUser {
		if user, ok := usersByID[id]; ok {
			return user
		}
		return platformOwnershipUser{ID: id}
	}
	ownersByTenant := make(map[uint64][]platformOwnershipUser, len(tenantIDs))
	for _, member := range members {
		ownersByTenant[member.TenantID] = append(ownersByTenant[member.TenantID], userForID(member.UserID))
	}
	transfersByTenant := make(map[uint64]*platformOwnershipTransfer, len(audits))
	for _, audit := range audits {
		ids := transfers[audit.TenantID]
		transfersByTenant[audit.TenantID] = &platformOwnershipTransfer{
			CreatedAt: audit.CreatedAt, PreviousOwner: userForID(ids.PreviousOwnerID), Successor: userForID(ids.SuccessorID),
		}
	}
	for i := range rows {
		rows[i].Creator = userForID(rows[i].CreatorID)
		rows[i].WorkspaceOwners = ownersByTenant[rows[i].TenantID]
		if rows[i].WorkspaceOwners == nil {
			rows[i].WorkspaceOwners = []platformOwnershipUser{}
		}
		rows[i].LastOwnershipTransfer = transfersByTenant[rows[i].TenantID]
	}
	return nil
}
