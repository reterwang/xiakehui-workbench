package types

import "time"

const (
	ToolShareSkill = "skill"
	ToolShareMCP   = "mcp"
)

// ToolShare grants use of a source resource without transferring ownership.
type ToolShare struct {
	ID                string    `json:"id" gorm:"primaryKey"`
	OrganizationID    string    `json:"organization_id"`
	ResourceType      string    `json:"resource_type"`
	ResourceID        string    `json:"resource_id"`
	SourceTenantID    uint64    `json:"source_tenant_id"`
	SharedByUserID    string    `json:"-"`
	IsPlatformDefault bool      `json:"is_platform_default" gorm:"not null;default:false"`
	CreatedAt         time.Time `json:"created_at"`
}

// ToolShareView deliberately contains no connection settings or credentials.
type ToolShareView struct {
	ToolShare
	Name             string `json:"name"`
	Description      string `json:"description"`
	OrganizationName string `json:"organization_name"`
	SourceTenantName string `json:"source_tenant_name"`
	Available        bool   `json:"available"`
	CanRemove        bool   `json:"can_remove"`
}
