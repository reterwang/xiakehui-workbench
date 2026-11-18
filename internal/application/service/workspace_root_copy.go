package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrWorkspaceRootCopyRequired = errors.New("root 接收资料必须使用复制流程")

func IsRootCopyUser(user *types.User) bool {
	return user != nil && user.Username == "root" && user.IsSystemAdmin
}

type workspaceCopyPair struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Reused bool   `json:"reused,omitempty"`
}

// WorkspaceRootCopy keeps reservations across worker retries.
type WorkspaceRootCopy struct {
	ID              string    `json:"id" gorm:"primaryKey;type:varchar(36)"`
	SourceTenantID  uint64    `json:"source_tenant_id"`
	TargetTenantID  uint64    `json:"target_tenant_id"`
	RootUserID      string    `json:"-"`
	PreviousOwnerID string    `json:"-"`
	ActorID         string    `json:"-"`
	TransferOwner   bool      `json:"-"`
	Mappings        string    `json:"-" gorm:"type:text"`
	Status          string    `json:"status"`
	Completed       int       `json:"completed"`
	Attempt         int       `json:"-"`
	Error           string    `json:"error"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (WorkspaceRootCopy) TableName() string { return "workspace_root_copies" }

func (job *WorkspaceRootCopy) Total() int {
	var pairs []workspaceCopyPair
	_ = json.Unmarshal([]byte(job.Mappings), &pairs)
	return len(pairs)
}

type workspaceKnowledgeCopier interface {
	copyWorkspaceKnowledgeBase(context.Context, *gorm.DB, *types.KnowledgeBase, *types.KnowledgeBase, string) error
}

type WorkspaceRootCopyService struct {
	db     *gorm.DB
	task   interfaces.TaskEnqueuer
	copier workspaceKnowledgeCopier
	skills *TenantSkillService
}

func NewWorkspaceRootCopyService(db *gorm.DB, task interfaces.TaskEnqueuer, knowledge interfaces.KnowledgeService, skills *TenantSkillService) (*WorkspaceRootCopyService, error) {
	copier, ok := knowledge.(workspaceKnowledgeCopier)
	if !ok {
		return nil, errors.New("knowledge service does not support workspace copying")
	}
	return &WorkspaceRootCopyService{db: db, task: task, copier: copier, skills: skills}, nil
}

func requireWorkspaceCopyAdmin(ctx context.Context) error {
	p, ok := types.PrincipalFromContext(ctx)
	if !ok || p.Type != types.PrincipalWebUser || !types.IsSystemAdminFromContext(ctx) {
		return ErrWorkspaceOwnershipForbidden
	}
	return nil
}

func (s *WorkspaceRootCopyService) Get(ctx context.Context, tenantID uint64, id string) (*WorkspaceRootCopy, error) {
	if err := requireWorkspaceCopyAdmin(ctx); err != nil {
		return nil, err
	}
	var job WorkspaceRootCopy
	err := s.db.WithContext(ctx).Where("id = ? AND source_tenant_id = ?", id, tenantID).First(&job).Error
	return &job, err
}

func (s *WorkspaceRootCopyService) Start(ctx context.Context, tenantID uint64, previousID, email, requestID string) (*WorkspaceRootCopy, error) {
	if err := requireWorkspaceCopyAdmin(ctx); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(requestID); err != nil {
		return nil, ErrWorkspaceOwnershipInvalid
	}
	principal, _ := types.PrincipalFromContext(ctx)
	previousID = strings.TrimSpace(previousID)
	var job WorkspaceRootCopy
	enqueue := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var source types.Tenant
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&source, tenantID).Error; err != nil {
			return err
		}
		var root types.User
		if err := tx.Where("LOWER(email) = LOWER(?) AND is_active = ?", strings.TrimSpace(email), true).First(&root).Error; err != nil {
			return ErrWorkspaceSuccessorMissing
		}
		if (!IsRootCopyUser(&root) && root.ID == previousID) || root.TenantID == 0 || root.TenantID == tenantID {
			return ErrWorkspaceOwnershipInvalid
		}
		for _, member := range []types.TenantMember{
			{UserID: strings.TrimSpace(previousID), TenantID: tenantID}, {UserID: root.ID, TenantID: root.TenantID},
		} {
			var count int64
			if err := tx.Model(&types.TenantMember{}).Where("user_id = ? AND tenant_id = ? AND role = ? AND status = ?",
				member.UserID, member.TenantID, types.TenantRoleOwner, types.TenantMemberStatusActive).Count(&count).Error; err != nil {
				return err
			}
			if count != 1 {
				return ErrWorkspaceOwnershipConflict
			}
		}
		var target types.Tenant
		if err := tx.First(&target, root.TenantID).Error; err != nil {
			return err
		}
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&job, "id = ?", requestID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(
				"source_tenant_id = ? AND target_tenant_id = ? AND root_user_id = ? AND previous_owner_id = ? AND actor_id = ? AND status <> ?",
				tenantID, root.TenantID, root.ID, previousID, principal.ID, "completed").Order("created_at DESC").First(&job).Error
		}
		if err == nil {
			if job.SourceTenantID != tenantID || job.TargetTenantID != root.TenantID || job.RootUserID != root.ID ||
				job.PreviousOwnerID != strings.TrimSpace(previousID) || job.ActorID != principal.ID {
				return ErrWorkspaceOwnershipConflict
			}
			if job.Status == "processing" && time.Since(job.UpdatedAt) > 125*time.Minute {
				job.Status = "failed"
			}
			if job.Status != "failed" {
				// Re-enqueue a queued reservation as well, covering a crash between
				// committing the reservation and writing to the task queue.
				enqueue = job.Status == "queued"
				return nil
			}
			job.Attempt++
			job.Status, job.Error = "queued", ""
			enqueue = true
			return tx.Save(&job).Error
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		previousTargets, err := reusableWorkspaceCopies(tx, tenantID, root.TenantID, root.ID)
		if err != nil {
			return err
		}
		if !IsRootCopyUser(&root) {
			var blocked int64
			if err := tx.Model(&types.TenantMember{}).Where("tenant_id = ? AND user_id = ? AND status <> ?",
				tenantID, root.ID, types.TenantMemberStatusActive).Count(&blocked).Error; err != nil {
				return err
			}
			if blocked > 0 {
				return ErrWorkspaceOwnershipConflict
			}
		}
		var kbs []types.KnowledgeBase
		if err := tx.Where("tenant_id = ? AND is_temporary = ?", tenantID, false).Order("id").Find(&kbs).Error; err != nil {
			return err
		}
		pairs := make([]workspaceCopyPair, 0, len(kbs))
		for _, kb := range kbs {
			pair := workspaceCopyPair{Source: kb.ID, Target: uuid.NewString()}
			if priorID := previousTargets[kb.ID]; priorID != "" {
				var count int64
				if err := tx.Model(&types.KnowledgeBase{}).Where("id = ? AND tenant_id = ?", priorID, root.TenantID).Count(&count).Error; err != nil {
					return err
				}
				if count == 1 {
					pair.Target, pair.Reused = priorID, true
				}
			}
			pairs = append(pairs, pair)
		}
		data, _ := json.Marshal(pairs)
		job = WorkspaceRootCopy{ID: requestID, SourceTenantID: tenantID, TargetTenantID: root.TenantID,
			RootUserID: root.ID, PreviousOwnerID: strings.TrimSpace(previousID), ActorID: principal.ID,
			Mappings: string(data), Status: "queued", Attempt: 1, TransferOwner: !IsRootCopyUser(&root)}
		enqueue = true
		return tx.Create(&job).Error
	})
	if err != nil {
		return nil, err
	}
	if enqueue {
		payload, _ := json.Marshal(map[string]any{"job_id": job.ID, "attempt": job.Attempt})
		_, err = s.task.Enqueue(asynq.NewTask(types.TypeWorkspaceRootCopy, payload), asynq.Queue(types.QueueMaintenance),
			asynq.TaskID(fmt.Sprintf("workspace-root-copy:%s:%d", job.ID, job.Attempt)), asynq.MaxRetry(0), asynq.Timeout(2*time.Hour))
		if err != nil && !errors.Is(err, asynq.ErrTaskIDConflict) {
			_ = s.db.Model(&WorkspaceRootCopy{}).Where("id = ? AND status = ? AND attempt = ?", job.ID, "queued", job.Attempt).
				Updates(map[string]any{"status": "failed", "error": "复制任务未能入队，请重试"}).Error
			return nil, err
		}
	}
	return &job, nil
}

func reusableWorkspaceCopies(tx *gorm.DB, sourceID, targetID uint64, successorID string) (map[string]string, error) {
	var jobs []WorkspaceRootCopy
	if err := tx.Where("source_tenant_id = ? AND target_tenant_id = ? AND root_user_id = ?", sourceID, targetID, successorID).
		Order("created_at DESC, id DESC").Find(&jobs).Error; err != nil {
		return nil, err
	}
	targets := make(map[string]string)
	for _, job := range jobs {
		if job.Status != "completed" {
			return nil, ErrWorkspaceCopyPending
		}
		var pairs []workspaceCopyPair
		if err := json.Unmarshal([]byte(job.Mappings), &pairs); err != nil {
			return nil, err
		}
		for _, pair := range pairs {
			if targets[pair.Source] == "" {
				targets[pair.Source] = pair.Target
			}
		}
	}
	return targets, nil
}

var ErrWorkspaceCopyPending = errors.New("该接替人已有未完成的复制任务，请继续原任务")

func (s *WorkspaceRootCopyService) Process(ctx context.Context, task *asynq.Task) (err error) {
	var payload struct {
		JobID   string `json:"job_id"`
		Attempt int    `json:"attempt"`
	}
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return fmt.Errorf("invalid root copy payload: %w", asynq.SkipRetry)
	}
	var job WorkspaceRootCopy
	if err := s.db.WithContext(ctx).First(&job, "id = ?", payload.JobID).Error; err != nil {
		return err
	}
	if job.Status == "completed" || job.Attempt != payload.Attempt {
		return nil
	}
	claim := s.db.WithContext(ctx).Model(&WorkspaceRootCopy{}).
		Where("id = ? AND attempt = ? AND status IN ?", job.ID, job.Attempt, []string{"queued", "failed"}).
		Updates(map[string]any{"status": "processing", "error": "", "updated_at": time.Now()})
	if claim.Error != nil {
		return claim.Error
	}
	if claim.RowsAffected != 1 {
		return nil
	}
	defer func() {
		if err != nil {
			// Preserve a truthful failure even if the worker's deadline elapsed.
			failureCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			_ = s.db.WithContext(failureCtx).Model(&WorkspaceRootCopy{}).Where("id = ? AND attempt = ?", job.ID, job.Attempt).
				Updates(map[string]any{"status": "failed", "error": err.Error(), "updated_at": time.Now()}).Error
		}
	}()
	var root types.User
	if err = s.db.WithContext(ctx).First(&root, "id = ? AND is_active = ?", job.RootUserID, true).Error; err != nil {
		return err
	}
	if job.TransferOwner == IsRootCopyUser(&root) || root.TenantID != job.TargetTenantID || job.SourceTenantID == job.TargetTenantID {
		return ErrWorkspaceOwnershipConflict
	}
	if job.TransferOwner {
		var actor types.User
		if err = s.db.WithContext(ctx).First(&actor, "id = ? AND is_active = ? AND is_system_admin = ?", job.ActorID, true, true).Error; err != nil {
			return ErrWorkspaceOwnershipForbidden
		}
	}
	for _, member := range []types.TenantMember{
		{UserID: job.PreviousOwnerID, TenantID: job.SourceTenantID}, {UserID: root.ID, TenantID: job.TargetTenantID},
	} {
		var count int64
		if err = s.db.WithContext(ctx).Model(&types.TenantMember{}).Where("user_id = ? AND tenant_id = ? AND role = ? AND status = ?",
			member.UserID, member.TenantID, types.TenantRoleOwner, types.TenantMemberStatusActive).Count(&count).Error; err != nil {
			return err
		}
		if count != 1 {
			return ErrWorkspaceOwnershipConflict
		}
	}
	var pairs []workspaceCopyPair
	if err = json.Unmarshal([]byte(job.Mappings), &pairs); err != nil {
		return err
	}
	for i, pair := range pairs {
		if i < job.Completed {
			continue
		}
		if !pair.Reused {
			if err = s.copyReservedKnowledgeBase(ctx, job, pair); err != nil {
				return err
			}
		}
		if err = s.db.WithContext(ctx).Model(&WorkspaceRootCopy{}).Where("id = ? AND attempt = ?", job.ID, job.Attempt).
			Updates(map[string]any{"completed": i + 1, "updated_at": time.Now()}).Error; err != nil {
			return err
		}
	}
	skills, err := s.prepareWorkspaceSkills(ctx, job)
	if err != nil {
		return fmt.Errorf("技能复制失败：%w", err)
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var targetUser types.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&targetUser,
			"id = ? AND tenant_id = ? AND is_active = ?", job.RootUserID, job.TargetTenantID, true).Error; err != nil {
			return err
		}
		if job.TransferOwner == IsRootCopyUser(&targetUser) {
			return ErrWorkspaceOwnershipConflict
		}
		if err := copyWorkspaceResources(tx, job, pairs, skills); err != nil {
			return err
		}
		action := types.AuditAction("workspace.copied_to_root")
		if job.TransferOwner {
			var actor types.User
			if err := tx.First(&actor, "id = ? AND is_active = ? AND is_system_admin = ?", job.ActorID, true, true).Error; err != nil {
				return ErrWorkspaceOwnershipForbidden
			}
			adminCtx := types.WithPrincipal(ctx, types.Principal{ID: actor.ID, Type: types.PrincipalWebUser})
			adminCtx = context.WithValue(adminCtx, types.SystemAdminContextKey, true)
			if err := NewWorkspaceOwnershipService(tx).Transfer(adminCtx, job.SourceTenantID, job.PreviousOwnerID, targetUser.Email); err != nil {
				return err
			}
			action = types.AuditAction("workspace.copied_to_successor")
		}
		details, _ := json.Marshal(map[string]any{"task_id": job.ID, "target_tenant_id": job.TargetTenantID, "knowledge_bases": len(pairs)})
		if err := tx.Create(&types.AuditLog{TenantID: job.SourceTenantID, ActorUserID: job.ActorID, ActorRole: "system_admin",
			Action: action, TargetType: "tenant", TargetID: fmt.Sprint(job.SourceTenantID),
			TargetUserID: job.RootUserID, Outcome: types.AuditOutcomeSuccess, Details: types.JSON(details)}).Error; err != nil {
			return err
		}
		return tx.Model(&WorkspaceRootCopy{}).Where("id = ? AND attempt = ?", job.ID, job.Attempt).
			Updates(map[string]any{"status": "completed", "error": "", "updated_at": time.Now()}).Error
	})
}

func (s *WorkspaceRootCopyService) copyReservedKnowledgeBase(ctx context.Context, job WorkspaceRootCopy, pair workspaceCopyPair) error {
	var err error
	var source types.KnowledgeBase
	if err = s.db.WithContext(ctx).First(&source, "id = ? AND tenant_id = ?", pair.Source, job.SourceTenantID).Error; err != nil {
		return fmt.Errorf("源知识库已变化，请检查后重试: %w", err)
	}
	target, cloneErr := cloneKnowledgeBaseConfiguration(&source)
	if cloneErr != nil {
		return cloneErr
	}
	target.ID, target.TenantID, target.CreatorID = pair.Target, job.TargetTenantID, job.RootUserID
	target.Name = source.Name + "（复制）"
	target.CreatedAt, target.UpdatedAt = time.Now(), time.Now()
	if err = s.copier.copyWorkspaceKnowledgeBase(ctx, s.db, &source, target, job.ID); err != nil {
		return fmt.Errorf("知识库「%s」复制失败：%w", source.Name, err)
	}
	return nil
}
