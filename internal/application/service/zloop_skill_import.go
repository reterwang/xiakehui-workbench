package service

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zloop"
	"github.com/google/uuid"
)

// ImportZloopSkill stores a confirmed version as a new personal catalog skill.
func (s *TenantSkillService) ImportZloopSkill(
	ctx context.Context, candidate zloop.SkillCandidate, archive []byte,
) (*types.TenantSkillCatalogEntity, bool, error) {
	caller, err := personalSkillCaller(ctx)
	if err != nil {
		return nil, false, err
	}
	if !candidate.Valid() || !boundedZloopSkillArchive(archive) {
		return nil, false, ErrSkillBundleInvalid
	}
	bundle, err := ParseSkillBundle(archive)
	if err != nil {
		return nil, false, err
	}
	if bundle.Name != candidate.Name || utf8.RuneCountInString(bundle.Version) > 64 {
		return nil, false, ErrSkillBundleInvalid
	}
	if bundle.Version == "" {
		bundle.Version = fmt.Sprintf("v%d", candidate.Version)
	}
	return s.savePersonalSkill(ctx, caller, uuid.NewString(), &candidate.Origin, bundle, archive)
}

func boundedZloopSkillArchive(archive []byte) bool {
	if len(archive) > zloop.MaxSkillArchiveBytes {
		return false
	}
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil || len(reader.File) > zloop.MaxSkillBundleFiles {
		return false
	}
	remaining := uint64(zloop.MaxSkillBundleBytes)
	for _, file := range reader.File {
		if file.UncompressedSize64 > remaining {
			return false
		}
		remaining -= file.UncompressedSize64
	}
	return true
}
