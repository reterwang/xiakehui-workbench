package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"go.uber.org/dig"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	recoverySpanName = "recovery.failed_images"
	recoveryLease    = 2 * time.Minute
)

type processingSyncBatchKey struct{}

// KnowledgeProcessingParams wires persistent processing records and workers.
type KnowledgeProcessingParams struct {
	dig.In
	DB        *gorm.DB
	Spans     repository.KnowledgeSpanRepository
	Tasks     interfaces.TaskEnqueuer
	Images    interfaces.TaskHandler `name:"imageMultimodal"`
	Knowledge interfaces.KnowledgeService
	Tenants   interfaces.TenantRepository
}

// KnowledgeProcessingService reuses durable spans; it never replays arbitrary queue payloads.
type KnowledgeProcessingService struct {
	db        *gorm.DB
	spans     repository.KnowledgeSpanRepository
	tasks     interfaces.TaskEnqueuer
	images    interfaces.TaskHandler
	knowledge interfaces.KnowledgeService
	tenants   interfaces.TenantRepository
}

// NewKnowledgeProcessingService creates the knowledge-base task projection and recovery service.
func NewKnowledgeProcessingService(p KnowledgeProcessingParams) *KnowledgeProcessingService {
	return &KnowledgeProcessingService{
		db: p.DB, spans: p.Spans, tasks: p.Tasks, images: p.Images,
		knowledge: p.Knowledge, tenants: p.Tenants,
	}
}

func processingError(message string) string {
	message = strings.TrimSpace(message)
	text := strings.ToLower(message)
	switch {
	case strings.Contains(text, "配额"), strings.Contains(text, "quota"), strings.Contains(text, "insufficient_quota"):
		return "模型配额不足，请恢复额度后重试"
	case strings.Contains(text, "401"), strings.Contains(text, "403"), strings.Contains(text, "permission"),
		strings.Contains(text, "授权"):
		return "凭据或权限不可用，请检查授权后重试"
	case strings.Contains(text, "429"), strings.Contains(text, "rate limit"):
		return "服务限流，任务可能正在等待自动重试"
	case strings.Contains(text, "timeout"), strings.Contains(text, "deadline"):
		return "处理超时，可稍后重试"
	case message != "":
		return "处理失败，请查看处理过程或联系管理员"
	default:
		return ""
	}
}

func spanString(values types.JSONMap, key string) string {
	value, _ := values[key].(string)
	return value
}

func retryableImageSpan(row types.KnowledgeProcessingSpan) bool {
	if auto, _ := row.Metadata["auto_retry"].(bool); auto {
		return false
	}
	return row.Status == types.SpanStatusFailed && strings.HasPrefix(row.Name, "multimodal.image[") &&
		spanString(row.Input, "image_url") != "" && spanString(row.Output, "recovered_by") == ""
}

func retryableProcessingSpan(row types.KnowledgeProcessingSpan) bool {
	if retryableImageSpan(row) {
		return true
	}
	return row.Name == "postprocess.summary" && row.Status == types.SpanStatusFailed && spanString(row.Output,
		"recovered_by") == ""
}

func latestProcessingSpans(rows []types.KnowledgeProcessingSpan) []types.KnowledgeProcessingSpan {
	latest := map[string]types.KnowledgeProcessingSpan{}
	for _, row := range rows {
		old, ok := latest[row.Name]
		if !ok || row.CreatedAt.After(old.CreatedAt) || row.ID > old.ID {
			latest[row.Name] = row
		}
	}
	out := []types.KnowledgeProcessingSpan{}
	for _, row := range rows {
		if row.Name == recoverySpanName || latest[row.Name].SpanID == row.SpanID {
			out = append(out, row)
		}
	}
	// Partial image successes record a failed action below a successful image span.
	byID := map[string]types.KnowledgeProcessingSpan{}
	for _, row := range rows {
		byID[row.SpanID] = row
	}
	for i, row := range out {
		if row.Status != types.SpanStatusFailed || !strings.HasPrefix(row.Name, "multimodal.image[") {
			continue
		}
		if spanString(row.Input, "image_url") == "" {
			parent, ok := byID[row.ParentSpanID]
			if ok && spanString(parent.Input, "image_url") != "" {
				out[i].Input = parent.Input
			}
		}
	}
	return out
}

func processingTask(k types.Knowledge, rows []types.KnowledgeProcessingSpan,
	now time.Time,
) types.KnowledgeProcessingTask {
	task := types.KnowledgeProcessingTask{
		ID: k.ID, Title: k.Title, Source: k.Channel, ParseStatus: k.ParseStatus,
		CreatedAt: k.CreatedAt, UpdatedAt: k.UpdatedAt, Steps: []types.ProcessingStep{},
	}
	for _, row := range rows {
		if row.Attempt > task.Attempt {
			task.Attempt = row.Attempt
		}
	}
	metadata := map[string]any{}
	_ = json.Unmarshal(k.Metadata, &metadata)
	task.Batch, _ = metadata["upload_batch_id"].(string)
	if source, ok := metadata["datasource_id"].(string); ok {
		task.Batch = source
	}
	if sync, ok := metadata["sync_log_id"].(string); ok {
		task.Batch = sync
	}
	activeRecovery := false
	latestByName := map[string]types.KnowledgeProcessingSpan{}
	for _, row := range rows {
		if row.Attempt == task.Attempt {
			if old, ok := latestByName[row.Name]; !ok || row.CreatedAt.After(old.CreatedAt) || row.ID > old.ID {
				latestByName[row.Name] = row
			}
		}
	}
	for _, row := range rows {
		if row.Attempt != task.Attempt {
			continue
		}
		if latestByName[row.Name].SpanID != row.SpanID && row.Name != recoverySpanName {
			continue
		}
		if row.UpdatedAt.After(task.UpdatedAt) {
			task.UpdatedAt = row.UpdatedAt
		}
		if row.Name == recoverySpanName {
			task.RetryCount++
			if row.Status == types.SpanStatusPending || row.Status == types.SpanStatusRunning {
				activeRecovery = now.Sub(row.UpdatedAt) < 35*time.Minute
			}
		}
		if row.Kind == types.SpanKindRoot {
			continue
		}
		recovered := spanString(row.Output, "recovered_by") != ""
		step := types.ProcessingStep{
			ID: row.SpanID, Name: row.Name, Status: row.Status,
			Error: processingError(row.ErrorDetail + " " + row.ErrorMessage), Retryable: retryableProcessingSpan(row),
			Recovered: recovered, UpdatedAt: row.UpdatedAt,
		}
		meta, _ := json.Marshal(row.Metadata)
		var retry struct {
			Retried   int  `json:"retried"`
			MaxRetry  int  `json:"max_retry"`
			AutoRetry bool `json:"auto_retry"`
		}
		_ = json.Unmarshal(meta, &retry)
		step.Retried = retry.Retried
		step.MaxRetry = retry.MaxRetry
		step.AutoRetry = retry.AutoRetry
		task.Steps = append(task.Steps, step)
		if step.Retryable {
			task.RetryableSteps++
		}
		if row.Status == types.SpanStatusFailed && !recovered && row.Name != recoverySpanName &&
			row.Kind != types.SpanKindStage {
			task.FailedSteps++
		}
	}
	task.HistoryAvailable = task.Attempt > 0
	switch {
	case activeRecovery:
		task.State = "processing"
	case k.ParseStatus == types.ParseStatusPending:
		task.State = "pending"
	case k.ParseStatus == types.ParseStatusProcessing || k.ParseStatus == types.ParseStatusFinalizing:
		task.State = "processing"
	case k.ParseStatus == types.ParseStatusCancelled || k.ParseStatus == types.ParseStatusDeleting:
		task.State = "cancelled"
	case k.ParseStatus == types.ParseStatusFailed:
		task.State = "failed"
	case task.FailedSteps > 0:
		task.State = "partial_failed"
	default:
		task.State = "completed"
	}
	if activeRecovery {
		task.RetryableSteps = 0
		for i := range task.Steps {
			task.Steps[i].Retryable = false
		}
	}
	if task.State == "pending" || task.State == "processing" || task.State == "cancelled" {
		task.RetryableSteps = 0
		for i := range task.Steps {
			task.Steps[i].Retryable = false
		}
	}
	return task
}

// List uses persisted document/span records, so refresh does not lose task history.
func (s *KnowledgeProcessingService) List(ctx context.Context, kbID string, tenant uint64,
	state, query, batch string, page, size int,
) (*types.KnowledgeProcessingPage, error) {
	if page < 1 {
		page = 1
	}
	if page > 1000000 {
		page = 1000000
	}
	if size < 1 || size > 100 {
		size = 20
	}
	var docs []types.Knowledge
	q := s.db.WithContext(ctx).Select("id", "tenant_id", "knowledge_base_id", "title", "channel",
		"parse_status", "metadata", "created_at", "updated_at").
		Where("knowledge_base_id = ? AND tenant_id = ?", kbID, tenant)
	if query != "" {
		q = q.Where("LOWER(title) LIKE ?", "%"+strings.ToLower(query)+"%")
	}
	if err := q.Order("created_at DESC, id ASC").Find(&docs).Error; err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(docs))
	for _, k := range docs {
		ids = append(ids, k.ID)
	}
	byDoc := make(map[string][]types.KnowledgeProcessingSpan)
	// Read the latest attempt only. Each batch is bounded to keep SQLite's variable limit usable.
	for start := 0; start < len(ids); start += 300 {
		end := min(start+300, len(ids))
		var rows []types.KnowledgeProcessingSpan
		inputExpr := "json_object('image_url', json_extract(input,'$.image_url'), " +
			"'parent_chunk_id', json_extract(input,'$.parent_chunk_id')) AS input"
		outputExpr := "json_object('recovered_by', json_extract(output,'$.recovered_by')) AS output"
		if s.db.Name() == "postgres" {
			inputExpr = "jsonb_build_object('image_url', input->>'image_url', " +
				"'parent_chunk_id', input->>'parent_chunk_id') AS input"
			outputExpr = "jsonb_build_object('recovered_by', output->>'recovered_by') AS output"
		}
		err := s.db.WithContext(ctx).Select("id", "knowledge_id", "attempt", "span_id", "parent_span_id",
			"name", "kind", "status", "error_code", "error_message", "error_detail", "metadata", "created_at",
			"updated_at", inputExpr, outputExpr).Where("knowledge_id IN ?", ids[start:end]).
			Where("attempt = (SELECT MAX(latest.attempt) FROM knowledge_processing_spans " +
				"latest WHERE latest.knowledge_id = " +
				"knowledge_processing_spans.knowledge_id)").
			Order("id ASC").Find(&rows).Error
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			byDoc[row.KnowledgeID] = append(byDoc[row.KnowledgeID], row)
		}
	}
	result := &types.KnowledgeProcessingPage{
		Tasks: []types.KnowledgeProcessingTask{}, Page: page,
		PageSize: size, Counts: map[string]int64{}, Batches: map[string]string{},
	}
	filtered := []types.KnowledgeProcessingTask{}
	for _, k := range docs {
		task := processingTask(k, latestProcessingSpans(byDoc[k.ID]), time.Now())
		if task.Batch != "" {
			if _, ok := result.Batches[task.Batch]; !ok {
				result.Batches[task.Batch] = task.Source + " · " + task.CreatedAt.In(time.FixedZone("CST",
					8*3600)).Format("2006-01-02 15:04")
			}
			task.BatchLabel = result.Batches[task.Batch]
		}
		if batch != "" && task.Batch != batch {
			continue
		}
		result.Counts[task.State]++
		if state == "" || task.State == state {
			filtered = append(filtered, task)
		}
	}
	result.Total = int64(len(filtered))
	start := (page - 1) * size
	if start < len(filtered) {
		result.Tasks = filtered[start:min(start+size, len(filtered))]
	}
	return result, nil
}

// RetryFailed reserves one durable recovery per document under a row lock.
func (s *KnowledgeProcessingService) RetryFailed(ctx context.Context, kbID string, tenant uint64, knowledgeID,
	stepID string,
) (string, error) {
	var job types.KnowledgeProcessingSpan
	var payload types.KnowledgeRetryPayload
	existing := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var k types.Knowledge
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id=? AND knowledge_base_id=? AND tenant_id=?", knowledgeID, kbID, tenant).
			First(&k).Error; err != nil {
			return err
		}
		if isInFlightParseStatus(k.ParseStatus) || k.ParseStatus == types.ParseStatusDeleting ||
			k.ParseStatus == types.ParseStatusCancelled {
			return werrors.NewConflictError("文档正在处理或已取消，请等待当前任务结束")
		}
		var attempt int
		if err := tx.Model(&types.KnowledgeProcessingSpan{}).Where("knowledge_id=?", k.ID).
			Select("COALESCE(MAX(attempt),0)").Scan(&attempt).Error; err != nil {
			return err
		}
		var rows []types.KnowledgeProcessingSpan
		if err := tx.Where("knowledge_id=? AND attempt=?", k.ID, attempt).Find(&rows).Error; err != nil {
			return err
		}
		rows = latestProcessingSpans(rows)
		selected := []string{}
		selectedImages := map[string]bool{}
		for _, r := range rows {
			if r.Name == recoverySpanName && (r.Status == types.SpanStatusPending ||
				r.Status == types.SpanStatusRunning) {
				if time.Since(r.UpdatedAt) < 35*time.Minute {
					job = r
					existing = true
					return nil
				}
				if err := tx.Model(&r).Updates(map[string]any{
					"status":        types.SpanStatusFailed,
					"error_message": "恢复任务已中断，可重新提交", "finished_at": time.Now(),
				}).Error; err != nil {
					return err
				}
			}
			if retryableProcessingSpan(r) && (stepID == "" || stepID == r.SpanID) {
				url := spanString(r.Input, "image_url")
				if url != "" && selectedImages[url] {
					continue
				}
				selectedImages[url] = true
				selected = append(selected, r.SpanID)
			}
		}
		if len(selected) == 0 {
			return werrors.NewBadRequestError("没有可重试的失败图片步骤；正文解析失败请使用完整重建")
		}
		parent := ""
		for _, r := range rows {
			if r.Kind == types.SpanKindRoot {
				parent = r.SpanID
			}
		}
		job = types.KnowledgeProcessingSpan{
			KnowledgeID: k.ID, Attempt: attempt, SpanID: uuid.NewString(),
			ParentSpanID: parent, Name: recoverySpanName,
			Kind: types.SpanKindSubSpan, Status: types.SpanStatusPending,
			Input: types.JSONMap{"steps": selected, "source_hash": k.FileHash}, CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		if err := tx.Create(&job).Error; err != nil {
			return err
		}
		payload = types.KnowledgeRetryPayload{
			TenantID: tenant, KnowledgeBaseID: kbID, KnowledgeID: k.ID,
			SpanID: job.SpanID, Attempt: attempt, SourceHash: k.FileHash,
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if existing {
		return job.SpanID, nil
	}
	data, _ := json.Marshal(payload)
	_, err = s.tasks.Enqueue(asynq.NewTask(types.TypeKnowledgeRetryFailed, data), asynq.
		Queue(types.QueueMultimodal), asynq.TaskID(job.SpanID), asynq.MaxRetry(3), asynq.Timeout(30*time.Minute))
	if err != nil {
		_ = s.db.WithContext(ctx).Model(&job).Updates(map[string]any{
			"status":        types.SpanStatusFailed,
			"error_message": "任务提交失败，请重试", "finished_at": time.Now(),
		}).Error
		return "", err
	}
	return job.SpanID, nil
}

// Handle recovers only explicitly failed images without running parent finalization twice.
func (s *KnowledgeProcessingService) Handle(ctx context.Context, t *asynq.Task) error {
	var p types.KnowledgeRetryPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("invalid recovery payload: %w", asynq.SkipRetry)
	}
	ctx = context.WithValue(ctx, types.TenantIDContextKey, p.TenantID)
	var job types.KnowledgeProcessingSpan
	if err := s.db.WithContext(ctx).Where("knowledge_id=? AND attempt=? AND span_id=? AND name=?",
		p.KnowledgeID, p.Attempt, p.SpanID, recoverySpanName).First(&job).Error; err != nil {
		return asynq.SkipRetry
	}
	if job.Status != types.SpanStatusPending && job.Status != types.SpanStatusRunning {
		return nil
	}
	runID := uuid.NewString()
	now := time.Now()
	claim := s.db.WithContext(ctx).Model(&job).Where("status=? OR (status=? AND updated_at<?)",
		types.SpanStatusPending, types.SpanStatusRunning, now.Add(-recoveryLease)).
		Updates(map[string]any{
			"status": types.SpanStatusRunning, "error_code": runID, "started_at": now,
			"updated_at": now,
		})
	if claim.Error != nil {
		return claim.Error
	}
	if claim.RowsAffected != 1 {
		return fmt.Errorf("recovery lease busy")
	}
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-work.Done():
				return
			case <-ticker.C:
				result := s.db.WithContext(work).Model(&job).Where("status=? AND error_code=?",
					types.SpanStatusRunning, runID).Update("updated_at", time.Now())
				if result.Error != nil || result.RowsAffected != 1 {
					cancel()
					return
				}
			}
		}
	}()
	var ids []string
	raw, _ := json.Marshal(job.Input["steps"])
	_ = json.Unmarshal(raw, &ids)
	retrier, ok := s.images.(interface {
		RetryStoredImage(context.Context, types.KnowledgeRetryPayload, types.KnowledgeProcessingSpan) error
	})
	var failure error
	if !ok {
		failure = errors.New("image recovery unavailable")
	}
	completed := 0
	for _, id := range ids {
		if failure != nil && !ok {
			break
		}
		var k types.Knowledge
		var source types.KnowledgeProcessingSpan
		if err := s.db.WithContext(work).Where("id=? AND tenant_id=? AND knowledge_base_id=? AND file_hash=?",
			p.KnowledgeID, p.TenantID, p.KnowledgeBaseID, p.SourceHash).First(&k).Error; err != nil {
			failure = errors.New("原文已更新或删除，请刷新任务列表")
			break
		}
		latest, latestErr := s.spans.LatestAttempt(work, k.ID)
		if latestErr != nil {
			failure = latestErr
			break
		}
		if isInFlightParseStatus(k.ParseStatus) || k.ParseStatus == types.ParseStatusCancelled ||
			k.ParseStatus == types.ParseStatusDeleting || latest != p.Attempt {
			failure = errors.New("文档已有更新的处理任务，本次重试已停止")
			break
		}
		if err := s.db.WithContext(work).Where("knowledge_id=? AND attempt=? AND span_id=?", p.KnowledgeID,
			p.Attempt, id).First(&source).Error; err != nil {
			failure = err
			break
		}
		if strings.HasPrefix(source.Name, "multimodal.image[") && spanString(source.Input, "image_url") == "" {
			var parent types.KnowledgeProcessingSpan
			if err := s.db.WithContext(work).Where("knowledge_id=? AND attempt=? AND span_id=?", p.KnowledgeID,
				p.Attempt, source.ParentSpanID).First(&parent).Error; err != nil {
				failure = err
				continue
			}
			source.Input = parent.Input
		}
		if !retryableProcessingSpan(source) {
			continue
		}
		var recoverErr error
		if source.Name == "postprocess.summary" {
			if s.knowledge == nil {
				recoverErr = errors.New("summary recovery unavailable")
			} else {
				var summaryCtx context.Context
				summaryCtx, recoverErr = restoreSummaryRefreshTenantInfo(work, s.tenants, p.TenantID)
				if recoverErr == nil {
					_, recoverErr = s.knowledge.RegenerateKnowledgeSummary(summaryCtx, p.KnowledgeID)
				}
			}
		} else {
			recoverErr = retrier.RetryStoredImage(work, p, source)
		}
		if recoverErr != nil {
			failure = recoverErr
			continue
		}
		if err := s.markRecovered(work, source, p.SpanID); err != nil {
			failure = err
			break
		}
		completed++
	}
	status := types.SpanStatusDone
	message := ""
	if failure != nil {
		status = types.SpanStatusFailed
		message = processingError(failure.Error())
		if message == "" {
			message = "重试未完成，请刷新后查看失败步骤"
		}
	}
	result := s.db.WithContext(context.WithoutCancel(ctx)).Model(&job).Where("status=? AND error_code=?",
		types.SpanStatusRunning, runID).
		Updates(map[string]any{
			"status": status, "error_code": "", "error_message": message,
			"output": types.JSONMap{"completed": completed, "total": len(ids)}, "finished_at": time.Now(),
			"updated_at": time.Now(),
		})
	if result.Error != nil {
		return result.Error
	}
	return nil
}

func (s *KnowledgeProcessingService) markRecovered(ctx context.Context, source types.KnowledgeProcessingSpan,
	jobID string,
) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []types.KnowledgeProcessingSpan
		if err := tx.Where("knowledge_id=? AND attempt=?", source.KnowledgeID, source.Attempt).
			Find(&rows).Error; err != nil {
			return err
		}
		selected := map[string]bool{source.SpanID: true}
		if strings.HasPrefix(source.Name, "multimodal.image[") {
			url := spanString(source.Input, "image_url")
			for _, row := range rows {
				if spanString(row.Input, "image_url") == url && url != "" {
					selected[row.SpanID] = true
				}
			}
		}
		for changed := true; changed; {
			changed = false
			for _, row := range rows {
				if selected[row.ParentSpanID] && !selected[row.SpanID] {
					selected[row.SpanID] = true
					changed = true
				}
			}
		}
		for _, row := range rows {
			if !selected[row.SpanID] {
				continue
			}
			output := row.Output
			if output == nil {
				output = types.JSONMap{}
			}
			output["recovered_by"] = jobID
			if err := tx.Model(&row).Update("output", output).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
