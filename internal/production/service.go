package production

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

var ErrConflict = errors.New("内容或任务状态已变化，请刷新后重试")
var ErrInvalid = errors.New("输入不符合要求")
var ErrForbidden = errors.New("当前成员没有执行此操作的权限")

func requireRole(ctx context.Context, role types.TenantRole) error {
	c := types.CallerFromContext(ctx)
	if c.UserID == "" || c.TenantID == 0 || !c.Role.HasPermission(role) {
		return ErrForbidden
	}
	return nil
}

func invalid(message string) error { return fmt.Errorf("%w：%s", ErrInvalid, message) }

type Service struct {
	db     *gorm.DB
	models interfaces.ModelService
	queue  interfaces.TaskEnqueuer
}

func NewService(db *gorm.DB, models interfaces.ModelService, queue interfaces.TaskEnqueuer) *Service {
	return &Service{db: db, models: models, queue: queue}
}

// Lite has an in-memory queue. On process startup any unfinished previous
// attempts have lost their worker and must become explicitly retryable.
func (s *Service) InterruptLostLiteRuns(ctx context.Context) error {
	return s.db.WithContext(ctx).Model(&Run{}).Where("status IN ?", []string{"queued", "running"}).Updates(map[string]any{"status": "failed", "error": "服务曾中断，内存中的任务已结束。原文与历史结果已保留，请重新生产。"}).Error
}
func scope(ctx context.Context, db *gorm.DB) *gorm.DB {
	c := types.CallerFromContext(ctx)
	// A missing signed-in identity must never broaden queries.
	return db.WithContext(ctx).Where("tenant_id = ? AND owner_id = ? AND owner_id <> ''", c.TenantID, c.UserID)
}
func digest(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func encode(v any) string    { b, _ := json.Marshal(v); return string(b) }

func (s *Service) Import(ctx context.Context, input Document) (*Document, error) {
	if err := requireRole(ctx, types.TenantRoleContributor); err != nil {
		return nil, err
	}
	if err := validateDocument(input); err != nil {
		return nil, invalid(err.Error())
	}
	c := types.CallerFromContext(ctx)
	if c.TenantID == 0 || c.UserID == "" {
		return nil, invalid("需要登录后导入资料")
	}
	if input.LibraryID == "" {
		library, err := s.defaultLibrary(ctx)
		if err != nil {
			return nil, err
		}
		input.LibraryID = library.ID
	}
	if _, err := s.Library(ctx, input.LibraryID); err != nil {
		return nil, err
	}
	d := Document{LibraryID: input.LibraryID, ID: uuid.NewString(), TenantID: c.TenantID, OwnerID: c.UserID, Title: strings.TrimSpace(input.Title), Body: input.Body, SourceURL: input.SourceURL, SourceID: input.SourceID, SourceVersion: input.SourceVersion, SourcePath: input.SourcePath, DocumentType: input.DocumentType, Domain: input.Domain, Scenario: input.Scenario, DocumentTime: input.DocumentTime, Hash: digest(input.Body)}
	return &d, s.db.WithContext(ctx).Create(&d).Error
}
func (s *Service) Documents(ctx context.Context) ([]Document, error) {
	return s.LibraryDocuments(ctx, "")
}
func (s *Service) LibraryDocuments(ctx context.Context, libraryID string) ([]Document, error) {
	items := []Document{}
	query := scope(ctx, s.db.Model(&Document{}))
	if libraryID != "" {
		if _, err := s.Library(ctx, libraryID); err != nil {
			return nil, err
		}
		query = query.Where("library_id = ?", libraryID)
	}
	err := query.Select("production_documents.id, library_id, title, source_url, source_id, source_version, source_path, document_type, domain, scenario, document_time, hash, created_at, COALESCE((SELECT status FROM production_runs WHERE document_id = production_documents.id ORDER BY created_at DESC, id DESC LIMIT 1), 'unprocessed') AS status").Order("created_at DESC, id DESC").Find(&items).Error
	return items, err
}
func (s *Service) document(ctx context.Context, id string) (*Document, error) {
	var d Document
	err := scope(ctx, s.db).First(&d, "id = ?", id).Error
	return &d, err
}
func (s *Service) Tags(ctx context.Context) ([]Tag, error) {
	c := types.CallerFromContext(ctx)
	if c.TenantID == 0 || c.UserID == "" {
		return nil, invalid("需要登录")
	}
	seeds := []Tag{
		{Key: "Concept", Name: "业务概念", Definition: "定义业务对象、术语及其含义、边界或关系。", Example: "示例：冻结期是指规则中约定的暂不允许操作的时间段。"},
		{Key: "Rule", Name: "业务规则", Definition: "描述业务约束、条件、判定或执行规则；保留原文适用条件与是否已确认的表述，标签本身不表示规则已批准。", Example: "示例：当订单满足条件 A 时，按照文中规则进入状态 B。"},
		{Key: "Experience", Name: "业务经验", Definition: "来自实践、复盘或观察的经验、建议与教训，不将个别经验提升为普遍规则。", Example: "示例：本次复盘发现，提前核对资料有助于减少返工。"},
	}
	for _, t := range seeds {
		t.ID = uuid.NewString()
		t.TenantID = c.TenantID
		t.Status = "active"
		if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "key"}}, DoNothing: true}).Create(&t).Error; err != nil {
			return nil, err
		}
	}
	items := []Tag{}
	query := s.db.WithContext(ctx).Where("tenant_id = ?", c.TenantID)
	if !c.Role.HasPermission(types.TenantRoleAdmin) {
		query = query.Where("status = ? OR run_id IN (SELECT id FROM production_runs WHERE tenant_id = ? AND owner_id = ?)", "active", c.TenantID, c.UserID)
	}
	err := query.Order("created_at ASC, key ASC").Find(&items).Error
	for i, t := range items {
		if t.Status == "active" {
			items[i] = Tag{ID: t.ID, Key: t.Key, Name: t.Name, Definition: t.Definition, Example: t.Example, Status: t.Status, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt}
		}
	}
	return items, err
}

func (s *Service) Detail(ctx context.Context, id, runID string) (*Detail, error) {
	d, err := s.document(ctx, id)
	if err != nil {
		return nil, err
	}
	// Workers have a ten-minute deadline. A crashed Lite process can lose its
	// in-memory task; expose a retryable failure instead of an eternal spinner.
	if err := scope(ctx, s.db.Model(&Run{})).Where("document_id = ? AND status = ? AND updated_at < ?", id, "running", time.Now().UTC().Add(-12*time.Minute)).Updates(map[string]any{"status": "failed", "error": "处理超时或服务中断，请重新处理"}).Error; err != nil {
		return nil, err
	}
	runs := []Run{}
	if err = scope(ctx, s.db).Omit("result", "edits", "dictionary").Where("document_id = ?", id).Order("created_at DESC, id DESC").Find(&runs).Error; err != nil {
		return nil, err
	}
	out := &Detail{Document: *d, Blocks: Blocks(d.Body), Runs: runs, Units: []Unit{}, Dictionary: []Tag{}, Edits: []Edit{}}
	if len(runs) == 0 {
		return out, nil
	}
	if runID == "" {
		runID = runs[0].ID
	}
	var r Run
	if err = scope(ctx, s.db).Where("document_id = ?", id).First(&r, "id = ?", runID).Error; err != nil {
		return nil, err
	}
	if r.Dictionary != "" {
		if err = json.Unmarshal([]byte(r.Dictionary), &out.Dictionary); err != nil {
			return nil, err
		}
	}
	result := r.Result
	if r.Edits != "" {
		result = r.Edits
	}
	if result != "" {
		if err = json.Unmarshal([]byte(result), &out.Units); err != nil {
			return nil, err
		}
	}
	if err = s.db.WithContext(ctx).Where("run_id = ?", r.ID).Order("revision DESC").Find(&out.Edits).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) Start(ctx context.Context, documentID, modelID string) (*Run, error) {
	if err := requireRole(ctx, types.TenantRoleContributor); err != nil {
		return nil, err
	}
	d, err := s.document(ctx, documentID)
	if err != nil {
		return nil, err
	}
	if modelID == "" {
		return nil, invalid("请选择已配置的对话模型")
	}
	m, err := s.models.GetModelByID(ctx, modelID)
	if err != nil {
		return nil, err
	}
	if m.Type != types.ModelTypeKnowledgeQA {
		return nil, invalid("请选择对话模型")
	}
	tags, err := s.Tags(ctx)
	if err != nil {
		return nil, err
	}
	active := []Tag{}
	for _, t := range tags {
		if t.Status == "active" {
			active = append(active, t)
		}
	}
	dictionary := encode(active)
	r := &Run{ID: uuid.NewString(), TenantID: d.TenantID, OwnerID: d.OwnerID, DocumentID: d.ID, ModelID: modelID, Status: "queued", Dictionary: dictionary, DictionaryHash: digest(dictionary)}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Serialize task creation for this immutable source snapshot.
		if err := tx.Model(&Document{}).Where("id = ?", d.ID).UpdateColumn("hash", d.Hash).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&Run{}).Where("document_id = ? AND status IN ?", d.ID, []string{"queued", "running"}).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrConflict
		}
		return tx.Create(r).Error
	})
	if err != nil {
		return nil, err
	}
	payload := encode(map[string]string{"run_id": r.ID})
	_, err = s.queue.Enqueue(asynq.NewTask(TaskType, []byte(payload)), asynq.Queue(types.QueueDefault), asynq.MaxRetry(0), asynq.Timeout(10*time.Minute))
	if err != nil {
		s.db.WithContext(context.WithoutCancel(ctx)).Model(&Run{}).Where("id = ? AND status = ?", r.ID, "queued").Updates(map[string]any{"status": "failed", "error": "任务提交失败，请检查后台任务服务后重新处理"})
		return nil, fmt.Errorf("任务提交失败：%w", err)
	}
	return r, nil
}

// SaveEdits accepts only a new partition/labels; the source text is immutable.
// Revision compare-and-swap prevents one open browser tab overwriting another.
func (s *Service) SaveEdits(ctx context.Context, runID string, revision int, units []Unit) error {
	if err := requireRole(ctx, types.TenantRoleContributor); err != nil {
		return err
	}
	var r Run
	if err := scope(ctx, s.db).First(&r, "id = ?", runID).Error; err != nil {
		return err
	}
	if r.Status != "succeeded" {
		return ErrConflict
	}
	d, err := s.document(ctx, r.DocumentID)
	if err != nil {
		return err
	}
	var dict []Tag
	if err = json.Unmarshal([]byte(r.Dictionary), &dict); err != nil {
		return err
	}
	if err = ValidateUnits(units, Blocks(d.Body), dict); err != nil {
		return invalid(err.Error())
	}
	for i := range units {
		units[i].ID = fmt.Sprintf("%s:manual:%d:%d", runID, revision+1, i+1)
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := scope(ctx, tx.Model(&Run{})).Where("id = ? AND revision = ? AND status = ?", r.ID, revision, "succeeded").Updates(map[string]any{"edits": encode(units), "revision": revision + 1})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrConflict
		}
		return tx.Create(&Edit{ID: uuid.NewString(), RunID: r.ID, Actor: r.OwnerID, Revision: revision + 1, Units: encode(units)}).Error
	})
}

func (s *Service) ReviewTag(ctx context.Context, id, decision, note, key, example string) error {
	if err := requireRole(ctx, types.TenantRoleAdmin); err != nil {
		return err
	}
	if decision != "active" && decision != "rejected" && decision != "merged" {
		return invalid("审核结果无效")
	}
	if strings.TrimSpace(note) == "" || len(note) > 2000 {
		return invalid("请填写审核说明，最多 2000 字节")
	}
	if decision == "active" && (strings.TrimSpace(key) == "" || len(key) > 64 || strings.TrimSpace(example) == "" || len(example) > 2000) {
		return invalid("批准时需要稳定标签标识及正向示例")
	}
	for _, r := range key {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return invalid("标签标识仅支持英文字母、数字、下划线和连字符")
		}
	}
	c := types.CallerFromContext(ctx)
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var tag Tag
		if err := tx.Where("tenant_id = ? AND status = ?", c.TenantID, "candidate").First(&tag, "id = ?", id).Error; err != nil {
			return err
		}
		changes := map[string]any{"status": decision, "reviewer": c.UserID, "review_note": note}
		if decision == "merged" {
			var target Tag
			if err := tx.Where("tenant_id = ? AND key = ? AND status = ?", c.TenantID, key, "active").First(&target).Error; err != nil {
				return invalid("请选择当前空间已有的正式标签")
			}
			changes["review_note"] = note + "\n归并至正式标签：" + target.Key
		}
		if decision == "active" {
			var count int64
			if err := tx.Model(&Tag{}).Where("tenant_id = ? AND key = ?", c.TenantID, key).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return invalid("标签标识已存在，请选择其他标识")
			}
			changes["key"] = key
			changes["example"] = example
		}
		res := tx.Model(&Tag{}).Where("id = ? AND status = ?", id, "candidate").Updates(changes)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrConflict
		}
		return nil
	})
}

// Updating definitions affects only future dictionary snapshots. Stable keys
// cannot be renamed, so previously exported labels keep their meaning/history.
func (s *Service) UpdateTag(ctx context.Context, id, name, definition, example string) error {
	if err := requireRole(ctx, types.TenantRoleAdmin); err != nil {
		return err
	}
	if strings.TrimSpace(name) == "" || strings.TrimSpace(definition) == "" || strings.TrimSpace(example) == "" || len(name) > 120 || len(definition) > 2000 || len(example) > 2000 {
		return invalid("请填写名称、定义和正向示例，并控制在允许长度内")
	}
	c := types.CallerFromContext(ctx)
	res := s.db.WithContext(ctx).Model(&Tag{}).Where("tenant_id = ? AND id = ? AND status = ?", c.TenantID, id, "active").Updates(map[string]any{"name": name, "definition": definition, "example": example})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (s *Service) Export(ctx context.Context, documentID, runID string) (map[string]any, error) {
	if runID == "" {
		return nil, invalid("请选择生产任务")
	}
	d, err := s.Detail(ctx, documentID, runID)
	if err != nil {
		return nil, err
	}
	var run Run
	for _, r := range d.Runs {
		if r.ID == runID {
			run = r
		}
	}
	if run.Status != "succeeded" {
		return nil, invalid("仅可导出已完成的生产成果")
	}
	return map[string]any{"protocol_version": ProtocolVersion, "policy_version": PolicyVersion, "document": d.Document, "blocks": d.Blocks, "units": d.Units, "dictionary": d.Dictionary, "run": run, "corrections": d.Edits, "publication_status": "not_published"}, nil
}
