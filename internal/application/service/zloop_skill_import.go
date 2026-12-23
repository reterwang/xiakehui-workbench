package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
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
	if !candidate.Valid() {
		return nil, false, ErrSkillBundleInvalid
	}
	if candidate.Remote() {
		return s.saveZloopSkillReference(ctx, caller, candidate)
	}
	if !boundedZloopSkillArchive(archive) {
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

func (s *TenantSkillService) saveZloopSkillReference(
	ctx context.Context, caller types.Caller, candidate zloop.SkillCandidate,
) (*types.TenantSkillCatalogEntity, bool, error) {
	if !candidate.ValidReference() {
		return nil, false, ErrSkillBundleInvalid
	}
	references, err := json.Marshal([]map[string]string{{"publicId": candidate.ReferenceID}})
	if err != nil {
		return nil, false, err
	}
	description := "通过当前用户的授权在 Zloop 远端运行 " + candidate.Name + "。"
	manifest := fmt.Sprintf(`---
name: %q
slug: zloop-%s
description: %q
version: Zloop
---
这是 Zloop 远程技能引用。使用 discover_zloop_tools 获取 zloop_chat_remote 的参数，再通过 call_zloop_tool 发起调用。
将当前用户的任务作为 message，在 flags.referenced-skills 中传入以下 JSON 字符串，并使用 jsonl 输出。由 Zloop 运行作者当前版本。

%s

需要启用智能体的 Zloop 工具并使用本人的 Zloop 授权。若技能已下架、撤回共享或当前账号无权使用，报告 Zloop 返回的错误，结束本次技能调用。
`, candidate.Name, candidate.ReferenceID, description, references)
	archive, err := zipSkillFiles(map[string][]byte{"SKILL.md": []byte(manifest)})
	if err != nil {
		return nil, false, err
	}
	bundle, err := ParseSkillBundle(archive)
	if err != nil {
		return nil, false, err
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
