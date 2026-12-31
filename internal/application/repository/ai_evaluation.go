package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

type aiEvaluationRepository struct {
	db *gorm.DB
}

// NewAIEvaluationRepository creates a GORM-backed AI evaluation repository compatible with PostgreSQL and SQLite.
func NewAIEvaluationRepository(db *gorm.DB) interfaces.AIEvaluationRepository {
	return &aiEvaluationRepository{db: db}
}

func (r *aiEvaluationRepository) CreateDataset(ctx context.Context, ds *types.AIEvalDataset) error {
	return r.db.WithContext(ctx).Create(ds).Error
}

func (r *aiEvaluationRepository) GetDataset(
	ctx context.Context,
	tenantID uint64,
	id string,
) (*types.AIEvalDataset, error) {
	var ds types.AIEvalDataset
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&ds).Error; err != nil {
		return nil, err
	}
	var count int64
	_ = r.db.WithContext(ctx).Model(&types.AIEvalCase{}).
		Where("tenant_id = ? AND dataset_id = ?", tenantID, ds.ID).
		Count(&count).Error
	ds.CaseCount = count
	return &ds, nil
}

func (r *aiEvaluationRepository) ListDatasets(ctx context.Context, tenantID uint64) ([]*types.AIEvalDataset, error) {
	var datasets []*types.AIEvalDataset
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ?", tenantID).
		Order("updated_at DESC").
		Find(&datasets).Error; err != nil {
		return nil, err
	}
	if len(datasets) == 0 {
		return datasets, nil
	}
	type countRow struct {
		DatasetID string
		Cnt       int64
	}
	var counts []countRow
	_ = r.db.WithContext(ctx).Model(&types.AIEvalCase{}).
		Select("dataset_id, COUNT(*) as cnt").
		Where("tenant_id = ?", tenantID).
		Group("dataset_id").
		Scan(&counts).Error
	countMap := make(map[string]int64, len(counts))
	for _, row := range counts {
		countMap[row.DatasetID] = row.Cnt
	}
	for _, ds := range datasets {
		ds.CaseCount = countMap[ds.ID]
	}
	return datasets, nil
}

func (r *aiEvaluationRepository) UpdateDataset(ctx context.Context, ds *types.AIEvalDataset) error {
	return r.db.WithContext(ctx).
		Model(&types.AIEvalDataset{}).
		Where("tenant_id = ? AND id = ?", ds.TenantID, ds.ID).
		Updates(map[string]interface{}{
			"name":        ds.Name,
			"description": ds.Description,
			"tags":        ds.Tags,
			"updated_at":  ds.UpdatedAt,
		}).Error
}

func (r *aiEvaluationRepository) DeleteDataset(ctx context.Context, tenantID uint64, id string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND dataset_id = ?", tenantID, id).
			Delete(&types.AIEvalCase{}).Error; err != nil {
			return err
		}
		return tx.Where("tenant_id = ? AND id = ?", tenantID, id).Delete(&types.AIEvalDataset{}).Error
	})
}

func (r *aiEvaluationRepository) CreateCase(ctx context.Context, c *types.AIEvalCase) error {
	return r.db.WithContext(ctx).Create(c).Error
}

func (r *aiEvaluationRepository) BatchCreateCases(ctx context.Context, cases []*types.AIEvalCase) error {
	if len(cases) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).CreateInBatches(cases, 100).Error
}

func (r *aiEvaluationRepository) GetCase(
	ctx context.Context,
	tenantID uint64,
	datasetID, caseID string,
) (*types.AIEvalCase, error) {
	var c types.AIEvalCase
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND dataset_id = ? AND id = ?", tenantID, datasetID, caseID).
		First(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *aiEvaluationRepository) ListCases(
	ctx context.Context,
	tenantID uint64,
	datasetID string,
) ([]*types.AIEvalCase, error) {
	var cases []*types.AIEvalCase
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND dataset_id = ?", tenantID, datasetID).
		Order("seq_no ASC, created_at ASC").
		Find(&cases).Error; err != nil {
		return nil, err
	}
	return cases, nil
}

func (r *aiEvaluationRepository) NextCaseSeqNo(ctx context.Context, tenantID uint64, datasetID string) (int, error) {
	var maxSeq int
	err := r.db.WithContext(ctx).Model(&types.AIEvalCase{}).
		Select("COALESCE(MAX(seq_no), 0)").
		Where("tenant_id = ? AND dataset_id = ?", tenantID, datasetID).
		Scan(&maxSeq).Error
	return maxSeq + 1, err
}

func (r *aiEvaluationRepository) UpdateCase(ctx context.Context, c *types.AIEvalCase) error {
	return r.db.WithContext(ctx).
		Model(&types.AIEvalCase{}).
		Where("tenant_id = ? AND dataset_id = ? AND id = ?", c.TenantID, c.DatasetID, c.ID).
		Updates(map[string]interface{}{
			"query":            c.Query,
			"expected_answer":  c.ExpectedAnswer,
			"expected_sources": c.ExpectedSources,
			"expected_tools":   c.ExpectedTools,
			"tags":             c.Tags,
			"metadata":         c.Metadata,
			"updated_at":       c.UpdatedAt,
		}).Error
}

func (r *aiEvaluationRepository) DeleteCase(ctx context.Context, tenantID uint64, datasetID, caseID string) error {
	return r.db.WithContext(ctx).
		Where("tenant_id = ? AND dataset_id = ? AND id = ?", tenantID, datasetID, caseID).
		Delete(&types.AIEvalCase{}).Error
}

func normalizeRunForWrite(run *types.AIEvalRun) {
	if run.AgentSnapshot == nil {
		run.AgentSnapshot = &types.EvalAgentSnapshot{}
	}
	if run.SummaryMetrics == nil {
		run.SummaryMetrics = &types.EvalRunSummary{}
	}
}

func normalizeResultForWrite(res *types.AIEvalResult) {
	if res.ExpectedSources == nil {
		res.ExpectedSources = types.EvalStringSlice{}
	}
	if res.ExpectedTools == nil {
		res.ExpectedTools = types.EvalStringSlice{}
	}
	if res.TokenUsage == nil {
		res.TokenUsage = &types.TokenUsage{}
	}
	if res.StepsJSON == nil {
		res.StepsJSON = types.EvalStepSlice{}
	}
	if len(res.RawSpansJSON) == 0 {
		res.RawSpansJSON = types.EvalRawJSON("[]")
	}
	if res.RuleMetrics == nil {
		res.RuleMetrics = &types.EvalRuleMetrics{}
	}
	if res.JudgeResult == nil {
		res.JudgeResult = &types.EvalJudgeResult{}
	}
	if res.HumanAttributionTags == nil {
		res.HumanAttributionTags = types.EvalStringSlice{}
	}
}

func (r *aiEvaluationRepository) CreateRun(ctx context.Context, run *types.AIEvalRun) error {
	normalizeRunForWrite(run)
	return r.db.WithContext(ctx).Create(run).Error
}

func (r *aiEvaluationRepository) GetRun(ctx context.Context, tenantID uint64, id string) (*types.AIEvalRun, error) {
	var run types.AIEvalRun
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&run).Error; err != nil {
		return nil, err
	}
	if run.DatasetID != "" {
		var ds types.AIEvalDataset
		err := r.db.WithContext(ctx).Unscoped().Select("name").
			Where("tenant_id = ? AND id = ?", tenantID, run.DatasetID).
			First(&ds).Error
		if err == nil {
			run.DatasetName = ds.Name
		}
	}
	return &run, nil
}

func (r *aiEvaluationRepository) FindAutoCaptureRunBySession(
	ctx context.Context,
	tenantID uint64,
	runType, sourceSessionID string,
) (*types.AIEvalRun, error) {
	var run types.AIEvalRun
	if err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND run_type = ? AND source_session_id = ?", tenantID, runType, sourceSessionID).
		First(&run).Error; err != nil {
		return nil, err
	}
	return &run, nil
}

func (r *aiEvaluationRepository) ListRuns(
	ctx context.Context,
	tenantID uint64,
	q interfaces.AIEvalRunListQuery,
) ([]*types.AIEvalRun, int64, error) {
	tx := r.db.WithContext(ctx).Model(&types.AIEvalRun{}).Where("tenant_id = ?", tenantID)
	if !q.IncludeAllAutoCapture {
		tx = tx.Where(
			"(run_type NOT IN (?, ?) OR (run_type = ? AND created_by = ?))",
			types.EvalRunTypeWebChat, types.EvalRunTypeMCPCall,
			types.EvalRunTypeWebChat, q.ViewerUserID,
		)
	}
	if q.RunType != "" {
		tx = tx.Where("run_type = ?", q.RunType)
	}
	if q.DatasetID != "" {
		tx = tx.Where("dataset_id = ?", q.DatasetID)
	}
	if q.Status != "" {
		tx = tx.Where("status = ?", q.Status)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		isPostgres := r.db.Dialector.Name() == "postgres"
		pattern := "%" + escapeLikeKeyword(kw) + "%"
		namePred := containsLikePredicate("ai_eval_runs.name", isPostgres)
		queryPred := containsLikePredicate("ai_eval_results.query", isPostgres)
		tx = tx.Where(
			"("+namePred+" OR EXISTS (SELECT 1 FROM ai_eval_results WHERE ai_eval_results.tenant_id = ai_eval_runs.tenant_id AND ai_eval_results.run_id = ai_eval_runs.id AND "+queryPred+"))",
			pattern, likeEscapeChar, pattern, likeEscapeChar,
		)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	limit := q.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	var runs []*types.AIEvalRun
	if err := tx.Order("updated_at DESC, created_at DESC").Limit(limit).Offset(offset).Find(&runs).Error; err != nil {
		return nil, 0, err
	}
	if len(runs) > 0 {
		ids := make([]string, 0, len(runs))
		for _, run := range runs {
			if run.DatasetID != "" {
				ids = append(ids, run.DatasetID)
			}
		}
		if len(ids) > 0 {
			var datasets []types.AIEvalDataset
			_ = r.db.WithContext(ctx).Unscoped().Select("id, name").
				Where("tenant_id = ? AND id IN ?", tenantID, ids).
				Find(&datasets).Error
			nameMap := make(map[string]string, len(datasets))
			for _, ds := range datasets {
				nameMap[ds.ID] = ds.Name
			}
			for _, run := range runs {
				run.DatasetName = nameMap[run.DatasetID]
			}
		}
	}
	return runs, total, nil
}

func (r *aiEvaluationRepository) UpdateRun(ctx context.Context, run *types.AIEvalRun) error {
	normalizeRunForWrite(run)
	return r.db.WithContext(ctx).
		Model(&types.AIEvalRun{}).
		Where("tenant_id = ? AND id = ?", run.TenantID, run.ID).
		Select(
			"name", "status", "total_cases", "completed_cases", "failed_cases",
			"summary_metrics", "error_message", "started_at", "finished_at", "updated_at",
		).
		Updates(run).Error
}

func (r *aiEvaluationRepository) UpdateRunProgressIfActive(ctx context.Context, run *types.AIEvalRun) (bool, error) {
	normalizeRunForWrite(run)
	res := r.db.WithContext(ctx).
		Model(&types.AIEvalRun{}).
		Where(
			"tenant_id = ? AND id = ? AND status IN ?",
			run.TenantID,
			run.ID,
			[]string{types.EvalRunStatusPending, types.EvalRunStatusRunning},
		).
		Select(
			"status", "completed_cases", "failed_cases",
			"summary_metrics", "error_message", "started_at", "finished_at", "updated_at",
		).
		Updates(run)
	return res.RowsAffected > 0, res.Error
}

func (r *aiEvaluationRepository) CancelRunIfActive(
	ctx context.Context,
	tenantID uint64,
	id string,
	finishedAt time.Time,
) (bool, error) {
	res := r.db.WithContext(ctx).
		Model(&types.AIEvalRun{}).
		Where("tenant_id = ? AND id = ? AND status IN ?", tenantID, id,
			[]string{types.EvalRunStatusPending, types.EvalRunStatusRunning}).
		Updates(map[string]interface{}{
			"status":      types.EvalRunStatusCancelled,
			"finished_at": finishedAt,
			"updated_at":  finishedAt,
		})
	return res.RowsAffected > 0, res.Error
}

func (r *aiEvaluationRepository) UpdateRunSummary(
	ctx context.Context,
	tenantID uint64,
	id string,
	summary *types.EvalRunSummary,
	updatedAt time.Time,
) error {
	if summary == nil {
		summary = &types.EvalRunSummary{}
	}
	return r.db.WithContext(ctx).
		Model(&types.AIEvalRun{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Updates(map[string]interface{}{
			"summary_metrics": summary,
			"updated_at":      updatedAt,
		}).Error
}

func (r *aiEvaluationRepository) DeleteRun(ctx context.Context, tenantID uint64, id string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND run_id = ?", tenantID, id).
			Delete(&types.AIEvalResult{}).Error; err != nil {
			return err
		}
		return tx.Where("tenant_id = ? AND id = ?", tenantID, id).Delete(&types.AIEvalRun{}).Error
	})
}

func (r *aiEvaluationRepository) BatchDeleteRuns(ctx context.Context, tenantID uint64, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var deleted int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND run_id IN ?", tenantID, ids).
			Delete(&types.AIEvalResult{}).Error; err != nil {
			return err
		}
		res := tx.Where("tenant_id = ? AND id IN ?", tenantID, ids).Delete(&types.AIEvalRun{})
		if res.Error != nil {
			return res.Error
		}
		deleted = res.RowsAffected
		return nil
	})
	return deleted, err
}

func (r *aiEvaluationRepository) CreateResult(ctx context.Context, res *types.AIEvalResult) error {
	normalizeResultForWrite(res)
	return r.db.WithContext(ctx).Create(res).Error
}

func (r *aiEvaluationRepository) NextResultSeqNo(ctx context.Context, tenantID uint64, runID string) (int, error) {
	var maxSeq int
	err := r.db.WithContext(ctx).Model(&types.AIEvalResult{}).
		Select("COALESCE(MAX(seq_no), 0)").
		Where("tenant_id = ? AND run_id = ?", tenantID, runID).
		Scan(&maxSeq).Error
	return maxSeq + 1, err
}

func (r *aiEvaluationRepository) ExistsResultBySourceMessage(
	ctx context.Context,
	tenantID uint64,
	runID, sourceMessageID string,
) (bool, error) {
	if sourceMessageID == "" {
		return false, nil
	}
	var count int64
	err := r.db.WithContext(ctx).Model(&types.AIEvalResult{}).
		Where("tenant_id = ? AND run_id = ? AND source_message_id = ?", tenantID, runID, sourceMessageID).
		Count(&count).Error
	return count > 0, err
}

func (r *aiEvaluationRepository) PurgeExpiredAutoCaptureRuns(
	ctx context.Context,
	cutoff time.Time,
	batchSize int,
) (int64, error) {
	if batchSize <= 0 {
		batchSize = 200
	}
	var ids []string
	if err := r.db.WithContext(ctx).
		Unscoped().
		Model(&types.AIEvalRun{}).
		Where("run_type IN (?, ?) AND updated_at < ?",
			types.EvalRunTypeWebChat, types.EvalRunTypeMCPCall, cutoff).
		Order("updated_at ASC").
		Limit(batchSize).
		Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	var deleted int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("run_id IN ?", ids).Delete(&types.AIEvalResult{}).Error; err != nil {
			return err
		}
		res := tx.Unscoped().Where("id IN ?", ids).Delete(&types.AIEvalRun{})
		if res.Error != nil {
			return res.Error
		}
		deleted = res.RowsAffected
		return nil
	})
	return deleted, err
}

func (r *aiEvaluationRepository) GetResult(
	ctx context.Context,
	tenantID uint64,
	id string,
) (*types.AIEvalResult, error) {
	var res types.AIEvalResult
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&res).Error; err != nil {
		return nil, err
	}
	return &res, nil
}

func (r *aiEvaluationRepository) ListResultsByRun(
	ctx context.Context,
	tenantID uint64,
	runID string,
	q interfaces.AIEvalResultListQuery,
) ([]*types.AIEvalResult, error) {
	tx := r.db.WithContext(ctx).Where("tenant_id = ? AND run_id = ?", tenantID, runID)
	if q.Status != "" {
		tx = tx.Where("status = ?", q.Status)
	}
	if q.HumanVerdict != "" {
		tx = tx.Where("human_verdict = ?", q.HumanVerdict)
	}
	var results []*types.AIEvalResult
	if err := tx.Order("seq_no ASC, created_at ASC").Find(&results).Error; err != nil {
		return nil, err
	}
	if q.Tag == "" && q.Keyword == "" {
		return results, nil
	}
	kw := strings.ToLower(strings.TrimSpace(q.Keyword))
	filtered := make([]*types.AIEvalResult, 0, len(results))
	for _, item := range results {
		if q.Tag != "" {
			hasTag := false
			for _, t := range item.HumanAttributionTags {
				if t == q.Tag {
					hasTag = true
					break
				}
			}
			if !hasTag {
				continue
			}
		}
		if kw != "" {
			if !strings.Contains(strings.ToLower(item.Query), kw) &&
				!strings.Contains(strings.ToLower(item.ActualAnswer), kw) &&
				!strings.Contains(strings.ToLower(item.HumanNote), kw) {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return filtered, nil
}

func (r *aiEvaluationRepository) UpdateResult(ctx context.Context, res *types.AIEvalResult) error {
	normalizeResultForWrite(res)
	return r.db.WithContext(ctx).
		Model(&types.AIEvalResult{}).
		Where("tenant_id = ? AND id = ?", res.TenantID, res.ID).
		Select(
			"actual_answer", "status", "error_message", "trace_id", "trace_completeness",
			"duration_ms", "ttft_ms", "token_usage", "steps_json", "raw_spans_json",
			"rule_metrics_json", "judge_status", "judge_result_json",
			"human_verdict", "human_score", "human_attribution_tags", "human_note",
			"human_reviewed_by", "human_reviewed_at", "langfuse_synced_at", "updated_at",
		).
		Updates(res).Error
}

func (r *aiEvaluationRepository) UpdateResultExecution(ctx context.Context, res *types.AIEvalResult) error {
	normalizeResultForWrite(res)
	return r.db.WithContext(ctx).
		Model(&types.AIEvalResult{}).
		Where("tenant_id = ? AND id = ?", res.TenantID, res.ID).
		Select(
			"actual_answer", "status", "error_message", "trace_id", "trace_completeness",
			"duration_ms", "ttft_ms", "token_usage", "steps_json", "raw_spans_json",
			"rule_metrics_json", "updated_at",
		).
		Updates(res).Error
}

func (r *aiEvaluationRepository) UpdateResultJudge(
	ctx context.Context,
	tenantID uint64,
	id string,
	status string,
	judgeResult *types.EvalJudgeResult,
	updatedAt time.Time,
) error {
	if judgeResult == nil {
		judgeResult = &types.EvalJudgeResult{}
	}
	return r.db.WithContext(ctx).
		Model(&types.AIEvalResult{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Updates(map[string]interface{}{
			"judge_status":      status,
			"judge_result_json": judgeResult,
			"updated_at":        updatedAt,
		}).Error
}

func (r *aiEvaluationRepository) UpdateResultHumanAnnotation(ctx context.Context, res *types.AIEvalResult) error {
	normalizeResultForWrite(res)
	return r.db.WithContext(ctx).
		Model(&types.AIEvalResult{}).
		Where("tenant_id = ? AND id = ?", res.TenantID, res.ID).
		Select(
			"human_verdict", "human_score", "human_attribution_tags",
			"human_note", "human_reviewed_by", "human_reviewed_at", "updated_at",
		).
		Updates(res).Error
}

func (r *aiEvaluationRepository) UpdateResultLangfuseSyncedAt(
	ctx context.Context,
	tenantID uint64,
	id string,
	syncedAt time.Time,
) error {
	return r.db.WithContext(ctx).
		Model(&types.AIEvalResult{}).
		Where("tenant_id = ? AND id = ?", tenantID, id).
		Updates(map[string]interface{}{
			"langfuse_synced_at": syncedAt,
			"updated_at":         syncedAt,
		}).Error
}

func (r *aiEvaluationRepository) ListReplayMCPSessions(
	ctx context.Context,
	tenantID uint64,
	endpointID, keyword string,
	limit int,
) ([]*interfaces.AIEvalReplaySessionItem, error) {
	if limit <= 0 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}
	isPostgres := r.db.Dialector.Name() == "postgres"
	ownerPrefix := fmt.Sprintf("%s:%d:%%", types.PrincipalMCPEndpoint, tenantID)
	tx := r.db.WithContext(ctx).
		Model(&types.Session{}).
		Select("id, user_id, title, description, created_at, updated_at").
		Where(
			"tenant_id = ? AND deleted_at IS NULL AND kind = '' AND (owner_auth_source = ? OR user_id LIKE ?)",
			tenantID, types.AuthSourceMCPEndpoint, ownerPrefix,
		)
	if trimmedEndpoint := strings.TrimSpace(endpointID); trimmedEndpoint != "" {
		ownerID := types.MCPEndpointPrincipal(tenantID, trimmedEndpoint).StorageID()
		tx = tx.Where("user_id = ?", ownerID)
	}
	if trimmedKeyword := strings.TrimSpace(keyword); trimmedKeyword != "" {
		pattern := "%" + escapeLikeKeyword(trimmedKeyword) + "%"
		tx = tx.Where(containsLikePredicate("title", isPostgres), pattern, likeEscapeChar)
	}
	var sessions []*types.Session
	if err := tx.Order("updated_at DESC, created_at DESC").Limit(limit).Find(&sessions).Error; err != nil {
		return nil, err
	}
	if len(sessions) == 0 {
		return []*interfaces.AIEvalReplaySessionItem{}, nil
	}

	endpointIDs := make([]string, 0, len(sessions))
	seen := make(map[string]struct{}, len(sessions))
	items := make([]*interfaces.AIEvalReplaySessionItem, 0, len(sessions))
	for _, s := range sessions {
		epID := parseMCPEndpointIDFromOwner(s.UserID)
		if epID != "" {
			if _, ok := seen[epID]; !ok {
				seen[epID] = struct{}{}
				endpointIDs = append(endpointIDs, epID)
			}
		}
		epName := strings.TrimSpace(strings.TrimPrefix(s.Description, "MCP endpoint "))
		items = append(items, &interfaces.AIEvalReplaySessionItem{
			ID:              s.ID,
			Title:           s.Title,
			Source:          "mcp",
			MCPEndpointID:   epID,
			MCPEndpointName: epName,
			UpdatedAt:       s.UpdatedAt,
			CreatedAt:       s.CreatedAt,
		})
	}
	if len(endpointIDs) > 0 {
		var endpoints []struct {
			ID   string
			Name string
		}
		if err := r.db.WithContext(ctx).
			Model(&types.MCPEndpoint{}).
			Select("id, name").
			Where("tenant_id = ? AND id IN ?", tenantID, endpointIDs).
			Scan(&endpoints).Error; err == nil {
			nameMap := make(map[string]string, len(endpoints))
			for _, ep := range endpoints {
				if name := strings.TrimSpace(ep.Name); name != "" {
					nameMap[ep.ID] = name
				}
			}
			for _, item := range items {
				if name, ok := nameMap[item.MCPEndpointID]; ok {
					item.MCPEndpointName = name
				}
			}
		}
	}
	return items, nil
}

func parseMCPEndpointIDFromOwner(ownerID string) string {
	prefix := types.PrincipalMCPEndpoint + ":"
	if !strings.HasPrefix(ownerID, prefix) {
		return ""
	}
	parts := strings.SplitN(ownerID, ":", 3)
	if len(parts) < 3 {
		return ""
	}
	return strings.TrimSpace(parts[2])
}

func (r *aiEvaluationRepository) ListReplaySessionMessages(
	ctx context.Context,
	sessionID string,
	limit int,
) ([]*types.Message, error) {
	var messages []*types.Message
	if limit > 0 {
		if err := r.db.WithContext(ctx).
			Where("session_id = ?", sessionID).
			Order("created_at DESC, id DESC").
			Limit(limit).
			Find(&messages).Error; err != nil {
			return nil, err
		}
		for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
			messages[i], messages[j] = messages[j], messages[i]
		}
		return messages, nil
	}
	if err := r.db.WithContext(ctx).
		Where("session_id = ?", sessionID).
		Order("created_at ASC, id ASC").
		Find(&messages).Error; err != nil {
		return nil, err
	}
	return messages, nil
}

func (r *aiEvaluationRepository) GetReplaySessionMessage(
	ctx context.Context,
	sessionID, messageID string,
) (*types.Message, error) {
	var msg types.Message
	if err := r.db.WithContext(ctx).
		Where("session_id = ? AND id = ?", sessionID, messageID).
		First(&msg).Error; err != nil {
		return nil, err
	}
	return &msg, nil
}

func (r *aiEvaluationRepository) GetMCPEndpointSummary(
	ctx context.Context,
	tenantID uint64,
	endpointID string,
) (*interfaces.AIEvalMCPEndpointSummary, error) {
	var ep types.MCPEndpoint
	if err := r.db.WithContext(ctx).
		Select("id, name, default_agent_id").
		Where("tenant_id = ? AND id = ?", tenantID, endpointID).
		First(&ep).Error; err != nil {
		return nil, err
	}
	return &interfaces.AIEvalMCPEndpointSummary{
		ID:             ep.ID,
		Name:           ep.Name,
		DefaultAgentID: ep.DefaultAgentID,
	}, nil
}
