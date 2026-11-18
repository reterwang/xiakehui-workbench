package service

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func workspaceResourceCopyID(job WorkspaceRootCopy, kind, sourceID string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("workspace-copy:%d:%d:%s:%s:%s",
		job.SourceTenantID, job.TargetTenantID, job.RootUserID, kind, sourceID))).String()
}

func copyWorkspaceResources(tx *gorm.DB, job WorkspaceRootCopy, pairs []workspaceCopyPair, skills []types.TenantSkillCatalogEntity) error {
	kbs := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		kbs[pair.Source] = pair.Target
	}
	for _, skill := range skills {
		target := skill
		if err := tx.Create(&target).Error; err != nil {
			return fmt.Errorf("技能「%s」复制失败：%w", skill.Name, err)
		}
		if !skill.Enabled {
			if err := tx.Model(&target).Update("enabled", false).Error; err != nil {
				return err
			}
		}
	}
	agents, err := copyWorkspaceAgents(tx, job, kbs)
	if err != nil {
		return fmt.Errorf("助手复制失败：%w", err)
	}
	if err := copyWorkspaceSessions(tx, job, pairs, agents); err != nil {
		return fmt.Errorf("业务会话复制失败：%w", err)
	}
	return nil
}

func (s *WorkspaceRootCopyService) prepareWorkspaceSkills(ctx context.Context, job WorkspaceRootCopy) ([]types.TenantSkillCatalogEntity, error) {
	db := s.db.WithContext(ctx)
	var skills []types.TenantSkillCatalogEntity
	if err := db.Where("tenant_id = ? AND platform_provided = ?", job.SourceTenantID, false).Order("id").Find(&skills).Error; err != nil {
		return nil, err
	}
	var copies []types.TenantSkillCatalogEntity
	names := make(map[string]bool)
	for _, skill := range skills {
		targetID := workspaceResourceCopyID(job, "skill", skill.ID)
		var existing types.TenantSkillCatalogEntity
		err := db.Unscoped().First(&existing, "id = ? AND tenant_id = ? AND created_by = ?", targetID, job.TargetTenantID, job.RootUserID).Error
		if err == nil {
			continue
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		var conflict int64
		if err := db.Model(&types.TenantSkillCatalogEntity{}).Where("tenant_id = ? AND created_by = ? AND name = ?",
			job.TargetTenantID, job.RootUserID, skill.Name).Count(&conflict).Error; err != nil {
			return nil, err
		}
		if conflict > 0 || names[skill.Name] {
			return nil, fmt.Errorf("存在同名技能「%s」，请处理同名项后重试", skill.Name)
		}
		names[skill.Name] = true
		if s.skills == nil {
			return nil, errors.New("技能归档服务未就绪")
		}
		archive, err := s.skills.catalogBundleArchive(ctx, job.SourceTenantID, &skill)
		if err != nil {
			return nil, fmt.Errorf("无法读取技能「%s」的归档：%w", skill.Name, err)
		}
		target := skill
		target.ID, target.TenantID, target.CreatedBy = targetID, job.TargetTenantID, job.RootUserID
		target.BundleRef, target.BundleSHA256 = "", skillArchiveSHA256(archive)
		if _, _, err := s.skills.storeCatalogBundle(ctx, target.TenantID, &target, archive, true); err != nil {
			return nil, fmt.Errorf("无法保存技能「%s」的归档：%w", skill.Name, err)
		}
		copies = append(copies, target)
	}
	return copies, nil
}

func copyWorkspaceAgents(tx *gorm.DB, job WorkspaceRootCopy, kbs map[string]string) (map[string]string, error) {
	var agents []types.CustomAgent
	if err := tx.Where("tenant_id = ? AND is_builtin = ? AND platform_provided = ?", job.SourceTenantID, false, false).Order("id").Find(&agents).Error; err != nil {
		return nil, err
	}
	ids := make(map[string]string, len(agents))
	for _, agent := range agents {
		sourceID := agent.ID
		agent.ID, agent.TenantID, agent.CreatedBy = workspaceResourceCopyID(job, "agent", sourceID), job.TargetTenantID, job.RootUserID
		agent.Config.KnowledgeBases = workspaceMappedIDs(agent.Config.KnowledgeBases, kbs)
		if agent.Config.KBSelectionMode == "all" {
			agent.Config.KBSelectionMode = "selected"
			for _, targetID := range kbs {
				agent.Config.KnowledgeBases = append(agent.Config.KnowledgeBases, targetID)
			}
			sort.Strings(agent.Config.KnowledgeBases)
		}
		agent.Config.SandboxConfigID, agent.Config.SystemPromptID, agent.Config.ContextTemplateID = "", "", ""
		agent.Config.MCPSelectionMode, agent.Config.MCPServices = "none", nil
		agent.Config.ModelID, agent.Config.RerankModelID, agent.Config.VLMModelID, agent.Config.ASRModelID = "", "", "", ""
		agent.Config.WebSearchProviderID, agent.Config.QueryUnderstandModelID = "", ""
		var count int64
		if err := tx.Model(&types.CustomAgent{}).Where("id = ? AND tenant_id = ? AND created_by = ?", agent.ID, job.TargetTenantID, job.RootUserID).Count(&count).Error; err != nil {
			return nil, err
		}
		if count == 0 {
			if err := tx.Create(&agent).Error; err != nil {
				return nil, err
			}
		}
		ids[sourceID] = agent.ID
	}
	return ids, nil
}

func copyWorkspaceSessions(tx *gorm.DB, job WorkspaceRootCopy, pairs []workspaceCopyPair, agents map[string]string) error {
	var sessions []types.Session
	if err := tx.Where("tenant_id = ? AND COALESCE(user_id, '') = '' AND kind = ? AND owner_auth_source = ?",
		job.SourceTenantID, "", "").Order("id").Find(&sessions).Error; err != nil {
		return err
	}
	if len(sessions) == 0 {
		return nil
	}
	documents := make(map[string]string)
	for _, pair := range pairs {
		var copies []types.Knowledge
		if err := tx.Where("tenant_id = ? AND knowledge_base_id = ?", job.TargetTenantID, pair.Target).Find(&copies).Error; err != nil {
			return err
		}
		for _, copy := range copies {
			marker, err := transferState(&copy)
			if err != nil {
				return err
			}
			if marker != nil && marker.SourceKB == pair.Source && marker.TargetKB == pair.Target && marker.Phase == "done" {
				documents[marker.SourceID] = copy.ID
			}
		}
	}
	for _, source := range sessions {
		target := types.Session{ID: workspaceResourceCopyID(job, "session", source.ID), TenantID: job.TargetTenantID,
			UserID: job.RootUserID, OwnerAuthSource: types.AuthSourceWeb, Title: source.Title, Description: source.Description,
			CreatedAt: source.CreatedAt, UpdatedAt: source.UpdatedAt}
		var count int64
		if err := tx.Unscoped().Model(&types.Session{}).Where("id = ?", target.ID).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		var messages []types.Message
		if err := tx.Where("session_id = ? AND (role = ? OR (role = ? AND is_completed = ?))",
			source.ID, "user", "assistant", true).Order("created_at, id").Find(&messages).Error; err != nil {
			return err
		}
		if err := tx.Session(&gorm.Session{SkipHooks: true}).Create(&target).Error; err != nil {
			return err
		}
		copies := make([]types.Message, 0, len(messages))
		for _, message := range messages {
			copy := types.Message{ID: workspaceResourceCopyID(job, "message", message.ID), SessionID: target.ID,
				Content: message.Content, Role: message.Role, IsCompleted: true, AgentID: agents[message.AgentID],
				CreatedAt: message.CreatedAt, UpdatedAt: message.UpdatedAt, KnowledgeReferences: types.References{}}
			if copy.AgentID != "" {
				copy.AgentTenantID = job.TargetTenantID
			}
			for _, ref := range message.KnowledgeReferences {
				if ref != nil && documents[ref.KnowledgeID] != "" && ref.ID != "" {
					docID := documents[ref.KnowledgeID]
					copy.KnowledgeReferences = append(copy.KnowledgeReferences, &types.SearchResult{
						ID: rootCopyChunkID(docID, ref.ID), KnowledgeID: docID, KnowledgeTitle: ref.KnowledgeTitle,
						Content: ref.Content, ChunkIndex: ref.ChunkIndex})
				}
			}
			copies = append(copies, copy)
		}
		if len(copies) > 0 {
			if err := tx.Session(&gorm.Session{SkipHooks: true}).CreateInBatches(copies, 100).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func workspaceMappedIDs(source []string, mapping map[string]string) []string {
	var targets []string
	for _, id := range source {
		if target := mapping[id]; target != "" {
			targets = append(targets, target)
		}
	}
	return targets
}
