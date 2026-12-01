package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type processingQueue struct {
	count int
	task  *asynq.Task
	err   error
}

func (q *processingQueue) Enqueue(t *asynq.Task, _ ...asynq.Option) (*asynq.TaskInfo, error) {
	q.count++
	q.task = t
	return &asynq.TaskInfo{}, q.err
}

type processingImages struct {
	interfaces.TaskHandler
	calls int
	err   error
}

func (i *processingImages) RetryStoredImage(context.Context, types.KnowledgeRetryPayload,
	types.KnowledgeProcessingSpan,
) error {
	i.calls++
	return i.err
}

func processingFixture(t *testing.T) (*KnowledgeProcessingService, *gorm.DB, *processingQueue, *processingImages) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Knowledge{}, &types.KnowledgeProcessingSpan{}))
	q := &processingQueue{}
	images := &processingImages{}
	s := &KnowledgeProcessingService{
		db: db, spans: repository.NewKnowledgeSpanRepository(db), tasks: q,
		images: images,
	}
	k := types.Knowledge{
		ID: "doc", TenantID: 1, KnowledgeBaseID: "kb", Title: "Stored image",
		FileHash: "original", ParseStatus: types.ParseStatusCompleted,
	}
	require.NoError(t, db.Create(&k).Error)
	span := types.KnowledgeProcessingSpan{
		KnowledgeID: k.ID, Attempt: 1, SpanID: "image",
		Name: "multimodal.image[0]", Kind: types.SpanKindGeneration, Status: types.SpanStatusFailed,
		Input:       types.JSONMap{"image_url": "resource://stored-image", "parent_chunk_id": "chunk"},
		ErrorDetail: "403 quota exhausted",
	}
	require.NoError(t, db.Create(&span).Error)
	return s, db, q, images
}

func TestKnowledgeProcessingScopeAndPartialFailure(t *testing.T) {
	s, db, _, _ := processingFixture(t)
	for _, k := range []types.Knowledge{{
		ID: "other-kb", TenantID: 1, KnowledgeBaseID: "private",
		ParseStatus: "completed",
	}, {
		ID: "other-tenant", TenantID: 2, KnowledgeBaseID: "kb",
		ParseStatus: "completed",
	}} {
		require.NoError(t, db.Create(&k).Error)
	}
	page, err := s.List(context.Background(), "kb", 1, "partial_failed", "", "", 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(1), page.Total)
	require.Len(t, page.Tasks, 1)
	require.Equal(t, "doc", page.Tasks[0].ID)
	require.Equal(t, 1, page.Tasks[0].RetryableSteps)
	require.Equal(t, "模型配额不足，请恢复额度后重试", page.Tasks[0].Steps[0].Error)
	_, err = s.RetryFailed(context.Background(), "private", 1, "doc", "")
	require.Error(t, err)
	_, err = s.RetryFailed(context.Background(), "kb", 2, "doc", "")
	require.Error(t, err)
}

func TestKnowledgeProcessingRecoveryDeduplicatesAndPreservesDocument(t *testing.T) {
	s, db, q, images := processingFixture(t)
	id, err := s.RetryFailed(context.Background(), "kb", 1, "doc", "")
	require.NoError(t, err)
	duplicate, err := s.RetryFailed(context.Background(), "kb", 1, "doc", "")
	require.NoError(t, err)
	require.Equal(t, id, duplicate)
	require.Equal(t, 1, q.count)
	require.NoError(t, s.Handle(context.Background(), q.task))
	require.Equal(t, 1, images.calls)
	require.NoError(t, s.Handle(context.Background(), q.task))
	require.Equal(t, 1, images.calls)
	var doc types.Knowledge
	require.NoError(t, db.First(&doc, "id=?", "doc").Error)
	require.Equal(t, "original", doc.FileHash)
	require.Equal(t, types.ParseStatusCompleted, doc.ParseStatus)
	page, err := s.List(context.Background(), "kb", 1, "", "", "", 1, 20)
	require.NoError(t, err)
	require.Equal(t, "completed", page.Tasks[0].State)
	require.Zero(t, page.Tasks[0].RetryableSteps)
	var source types.KnowledgeProcessingSpan
	require.NoError(t, db.First(&source, "span_id=?", "image").Error)
	require.Equal(t, types.SpanStatusFailed, source.Status)
	require.Equal(t, id, spanString(source.Output, "recovered_by"))
}

func TestKnowledgeProcessingRecoveryRejectsUpdatedSource(t *testing.T) {
	s, db, q, images := processingFixture(t)
	_, err := s.RetryFailed(context.Background(), "kb", 1, "doc", "")
	require.NoError(t, err)
	require.NoError(t, db.Model(&types.Knowledge{}).Where("id=?", "doc").Update("file_hash", "new-source").Error)
	require.NoError(t, s.Handle(context.Background(), q.task))
	require.Zero(t, images.calls)
	var job types.KnowledgeProcessingSpan
	require.NoError(t, db.First(&job, "name=?", recoverySpanName).Error)
	require.Equal(t, types.SpanStatusFailed, job.Status)
}

func TestKnowledgeProcessingFailedSubmissionIsVisible(t *testing.T) {
	s, db, q, _ := processingFixture(t)
	q.err = errors.New("queue unavailable")
	_, err := s.RetryFailed(context.Background(), "kb", 1, "doc", "")
	require.Error(t, err)
	var job types.KnowledgeProcessingSpan
	require.NoError(t, db.First(&job, "name=?", recoverySpanName).Error)
	require.Equal(t, types.SpanStatusFailed, job.Status)
	q.err = nil
	_, err = s.RetryFailed(context.Background(), "kb", 1, "doc", "")
	require.NoError(t, err)
	require.Equal(t, 2, q.count)
}

func TestKnowledgeProcessingIgnoresOlderFailedAttemptsAndShowsLegacy(t *testing.T) {
	k := types.Knowledge{ID: "doc", ParseStatus: types.ParseStatusCompleted}
	rows := []types.KnowledgeProcessingSpan{{
		Attempt: 1, Name: "multimodal.image[0]",
		Status: types.SpanStatusFailed,
	}, {Attempt: 2, Name: "docreader", Status: types.SpanStatusDone}}
	row := processingTask(k, rows, time.Now())
	require.Equal(t, "completed", row.State)
	require.Zero(t, row.FailedSteps)
	require.Equal(t, 2, row.Attempt)
	legacy := processingTask(k, nil, time.Now())
	require.False(t, legacy.HistoryAvailable)
	require.Equal(t, "completed", legacy.State)
	data, err := json.Marshal(row)
	require.NoError(t, err)
	require.NotContains(t, string(data), "source_hash")
}

func TestKnowledgeProcessingPartialImageActionCanRecover(t *testing.T) {
	rows := []types.KnowledgeProcessingSpan{
		{
			ID: 1, Attempt: 1, SpanID: "parent", Name: "multimodal.image[0]", Kind: types.SpanKindGeneration,
			Status: types.SpanStatusDone, Input: types.JSONMap{
				"image_url":       "resource://stored",
				"parent_chunk_id": "text",
			},
		},
		{
			ID: 2, Attempt: 1, SpanID: "ocr", ParentSpanID: "parent", Name: "multimodal.image[0].ocr",
			Status: types.SpanStatusFailed,
		},
	}
	projected := latestProcessingSpans(rows)
	require.True(t, retryableImageSpan(projected[1]))
	require.Equal(t, "resource://stored", spanString(projected[1].Input, "image_url"))
	rows = append(rows, types.KnowledgeProcessingSpan{
		ID: 3, Attempt: 1, SpanID: "new-ocr",
		ParentSpanID: "parent", Name: "multimodal.image[0].ocr", Status: types.SpanStatusDone,
	})
	projected = latestProcessingSpans(rows)
	require.Len(t, projected, 2)
	require.Equal(t, "new-ocr", projected[1].SpanID)
}

func TestKnowledgeProcessingRejectsRunningAndSupersededSteps(t *testing.T) {
	s, db, queue, _ := processingFixture(t)
	require.NoError(t, db.Model(&types.Knowledge{}).Where("id=?", "doc").Update("parse_status",
		types.ParseStatusProcessing).Error)
	_, err := s.RetryFailed(context.Background(), "kb", 1, "doc", "")
	require.Error(t, err)
	require.Zero(t, queue.count)
	require.NoError(t, db.Model(&types.Knowledge{}).Where("id=?", "doc").Update("parse_status",
		types.ParseStatusCompleted).Error)
	newSpan := types.KnowledgeProcessingSpan{
		KnowledgeID: "doc", Attempt: 2, SpanID: "new", Name: "docreader",
		Status: types.SpanStatusDone,
	}
	require.NoError(t, db.Create(&newSpan).Error)
	_, err = s.RetryFailed(context.Background(), "kb", 1, "doc", "image")
	require.Error(t, err)
	require.Zero(t, queue.count)
}

func TestKnowledgeProcessingPendingRecoveryHidesRepeatActions(t *testing.T) {
	s, _, _, _ := processingFixture(t)
	_, err := s.RetryFailed(context.Background(), "kb", 1, "doc", "")
	require.NoError(t, err)
	page, err := s.List(context.Background(), "kb", 1, "", "", "", 1, 20)
	require.NoError(t, err)
	require.Equal(t, "processing", page.Tasks[0].State)
	require.Zero(t, page.Tasks[0].RetryableSteps)
	for _, step := range page.Tasks[0].Steps {
		require.False(t, step.Retryable)
	}
}
