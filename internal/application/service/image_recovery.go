package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

type imageRecoveryContextKey struct{}

type imageRecoveryGuard struct {
	id    string
	valid func() error
}

// RetryStoredImage bypasses parent fan-in counters: this is a new, independently tracked recovery.
func (s *ImageMultimodalService) RetryStoredImage(ctx context.Context, job types.KnowledgeRetryPayload,
	source types.KnowledgeProcessingSpan,
) error {
	k, err := s.knowledgeRepo.GetKnowledgeByID(ctx, job.TenantID, job.KnowledgeID)
	if err != nil {
		return err
	}
	if k.KnowledgeBaseID != job.KnowledgeBaseID || k.FileHash != job.SourceHash {
		return errors.New("document source changed")
	}
	kb, err := s.kbService.GetKnowledgeBaseByIDOnly(ctx, k.KnowledgeBaseID)
	if err != nil {
		return err
	}
	overrides, _ := k.ProcessOverrides()
	eff := ResolveProcessConfig(kb, overrides)
	url := spanString(source.Input, "image_url")
	parent := spanString(source.Input, "parent_chunk_id")
	if url == "" || parent == "" {
		return errors.New("image ownership missing; use full rebuild")
	}
	owner, err := s.chunkService.GetChunkByIDOnly(ctx, parent)
	if err != nil {
		return err
	}
	if owner.KnowledgeID != k.ID || owner.TenantID != job.TenantID || !strings.Contains(owner.Content, url) {
		return errors.New("image ownership changed")
	}
	// Reuse current policy, but never regenerate successful OCR/caption outputs.
	rows, err := s.chunkService.GetRepository().ListImageInfoByKnowledgeIDs(ctx, job.TenantID, []string{k.ID})
	if err != nil {
		return err
	}
	hasOCR, hasCaption := false, false
	for _, row := range rows {
		var infos []types.ImageInfo
		if json.Unmarshal([]byte(row.ImageInfo), &infos) != nil {
			continue
		}
		for _, info := range infos {
			if info.URL == url {
				hasOCR = hasOCR || info.OCRText != ""
				hasCaption = hasCaption || info.Caption != ""
			}
		}
	}
	if hasOCR && hasCaption {
		return nil
	}
	params := map[string]any{}
	for key, value := range eff.ImagePipelineParams {
		params[key] = value
	}
	// The manual pipeline exposes independent action switches; successful results are preserved.
	pipeline := eff.ImagePipelineID
	needOCR, needCaption := true, true
	if pipeline == types.ImagePipelineDefault {
		if value, ok := params[types.SlotKey(string(pipeline), ImageOCRSwitchKey)].(bool); ok {
			needOCR = value
		}
		if value, ok := params[types.SlotKey(string(pipeline), ImageCaptionSwitchKey)].(bool); ok {
			needCaption = value
		}
	}
	if (!needOCR || hasOCR) && (!needCaption || hasCaption) {
		return nil
	}
	if hasOCR || hasCaption {
		pipeline = types.ImagePipelineDefault
		params[types.SlotKey(string(pipeline), ImageOCRSwitchKey)] = needOCR && !hasOCR
		params[types.SlotKey(string(pipeline), ImageCaptionSwitchKey)] = needCaption && !hasCaption
	}
	payload := types.ImageMultimodalPayload{
		TenantID: job.TenantID, KnowledgeID: k.ID,
		KnowledgeBaseID: k.KnowledgeBaseID,
		ChunkID:         parent, ImageURL: url, ImagePipelineID: pipeline, ImagePipelineParams: params,
		ImageAttrsEnabled: eff.ImageAttrsEnabled, ImageActions: eff.ImageActions,
		ImageVectorEnabled: &eff.ImageVectorEnabled,
	}
	model, cfg, err := s.resolveVLM(ctx, k.KnowledgeBaseID, k.ID)
	if err != nil {
		return err
	}
	out := types.JSONMap{}
	ctx = context.WithValue(ctx, imageRecoveryContextKey{}, imageRecoveryGuard{
		id: source.SpanID,
		valid: func() error {
			current, e := s.knowledgeRepo.GetKnowledgeByID(ctx, job.TenantID, job.KnowledgeID)
			if e != nil {
				return e
			}
			if current.FileHash != job.SourceHash || isInFlightParseStatus(current.ParseStatus) ||
				current.ParseStatus == types.ParseStatusCancelled ||
				current.ParseStatus == types.ParseStatusDeleting || s.tracker().LatestAttempt(ctx,
				job.KnowledgeID) != job.Attempt {
				return errors.New("document changed during image recovery")
			}
			return ctx.Err()
		},
	})
	if err := s.processImage(ctx, &payload, model, cfg, noopSpanTracker{}, out); err != nil {
		return err
	}
	if out[keyOCRResult] == "failed" || out[keyCaptionError] != nil || out[keyObservationError] != nil {
		return errors.New("image recovery incomplete; check model quota and permissions")
	}
	return nil
}
