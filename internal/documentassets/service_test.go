package documentassets

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func fixture(t *testing.T) (*Service, context.Context, *types.Knowledge, *types.Knowledge) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "assets.db")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t,
		db.AutoMigrate(&types.Knowledge{},
			&types.Chunk{}, &types.StoredResource{}, &types.ResourceBinding{}, &types.DocumentAsset{}))
	p := &types.Knowledge{
		ID:              "parent",
		TenantID:        1,
		KnowledgeBaseID: "kb", FileType: "md", FileHash: "main-v1", Title: "Spec", FileName: "Spec.md",
		FolderPath: "Spec",
	}
	c := &types.Knowledge{
		ID:              "child",
		TenantID:        1,
		KnowledgeBaseID: "kb",
		FileType:        "png", FileHash: "image-v1", Title: "Image.png", FileName: "Image.png",
		FolderPath: "Spec/图片和附件",
	}
	setMeta(p,
		map[string]string{
			"datasource_id": "source",
			"external_id":   "doc", "attachment_ids": `["doc#image#imageToken123456789"]`,
		})
	setMeta(c,
		map[string]string{
			"datasource_id": "source",
			"external_id":   "doc#image#imageToken123456789", "parent_doc_id": "doc", "attachment": "true",
		})
	require.NoError(t, db.Create(p).Error)
	require.NoError(t, db.Create(c).Error)
	require.NoError(t,
		db.Create(&types.Chunk{
			ID:              "text",
			KnowledgeID:     p.ID,
			KnowledgeBaseID: "kb",
			TenantID:        1, ChunkType: "text", Content: `# Spec ![](imageToken123456789)`,
			IsEnabled: true,
		}).Error)
	require.NoError(t,
		db.Create(&types.StoredResource{
			ID:       "resource",
			Handle:   "abcdefghijklmnopqrstuv",
			TenantID: 1,
			State:    "active", MimeType: "image/png", PhysicalPath: "local://1/test.png",
			LocationHash: "location",
		}).Error)
	require.NoError(t,
		db.Create(&types.ResourceBinding{
			ResourceID: "resource",
			TenantID:   1, OwnerType: "knowledge", OwnerID: "child", Relation: "source_file",
		}).Error)
	return NewService(db, nil, nil, nil), context.Background(), p, c
}

func BenchmarkDeriveLargeSourceDirectory(b *testing.B) {
	parent := types.Knowledge{ID: "main", TenantID: 1, KnowledgeBaseID: "kb", FileType: "md"}
	declared := []string{}
	all := []types.Knowledge{parent}
	resources := map[string][]types.StoredResource{}
	body := ""
	for i := 0; i < 2000; i++ {
		token := fmt.Sprintf("imageToken%015d", i)
		external := "main#image#" + token
		child := types.Knowledge{ID: fmt.Sprint(i), TenantID: 1, KnowledgeBaseID: "kb", FileType: "png"}
		setMeta(&child, map[string]string{
			"datasource_id": "source", "parent_doc_id": "main", "external_id": external, "attachment": "true",
		})
		all = append(all, child)
		if i < 40 {
			declared = append(declared, external)
			body += "![](" + token + ")\n"
			resources[child.ID+":source_file"] = []types.StoredResource{{ID: child.ID, MimeType: "image/png"}}
		}
	}
	list, _ := json.Marshal(declared)
	setMeta(&parent, map[string]string{
		"datasource_id": "source", "external_id": "main", "attachment_ids": string(list),
	})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		links, _ := derive(&parent, all, resources, body, false)
		if len(links) != 40 {
			b.Fatalf("expected40 links, got %d", len(links))
		}
	}
}

func setMeta(k *types.Knowledge, m map[string]string) { k.Metadata, _ = json.Marshal(m) }

func TestSourceRelationshipReturnsImagesWithoutOCRAndRejectsStalePreview(t *testing.T) {
	s, ctx, p, c := fixture(t)
	req := Request{DocumentIDs: []string{p.ID}}
	r, err := s.Preview(ctx, 1, "kb", req)
	require.NoError(t, err)
	require.Len(t, r.Links, 1)
	require.Equal(t, "image", r.Links[0].Kind)
	_, err = s.Apply(ctx, 1, "kb", req, r.Token)
	require.NoError(t, err)
	links, err := s.List(ctx, p)
	require.NoError(t, err)
	require.Len(t, links, 1)
	parents, err := s.Parents(ctx, c)
	require.NoError(t, err)
	require.Len(t, parents, 1)
	ids, err := s.SearchIDs(ctx, 1, "kb", []string{p.ID})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{p.ID, c.ID}, ids)
	r, err = s.Preview(ctx, 1, "kb", req)
	require.NoError(t, err)
	require.NoError(t, s.db.Model(c).Update("file_hash", "image-v2").Error)
	_, err = s.Apply(ctx, 1, "kb", req, r.Token)
	require.Error(t, err)
	c.FileHash = "image-v2"
	parents, err = s.Parents(ctx, c)
	require.NoError(t, err)
	require.Empty(t, parents)
}

func TestHistoricalSourceAndExtractedCopiesReturnOneImagePerExplicitChild(t *testing.T) {
	s, ctx, p, c := fixture(t)
	r := types.StoredResource{
		ID: "extracted", Handle: "1234567890123456789012", TenantID: 1,
		State: "active", MimeType: "image/png", LocationHash: "extracted-location",
	}
	require.NoError(t, s.db.Create(&r).Error)
	for _, owner := range []string{p.ID, c.ID} {
		require.NoError(t, s.db.Create(&types.ResourceBinding{
			ResourceID: r.ID, TenantID: 1, OwnerType: "knowledge", OwnerID: owner, Relation: "extracted_image",
		}).Error)
	}
	preview, err := s.Preview(ctx, 1, "kb", Request{DocumentIDs: []string{p.ID}})
	require.NoError(t, err)
	require.Len(t, preview.Links, 1)
	require.Equal(t, c.ID, preview.Links[0].ChildKnowledgeID)
	require.Contains(t, string(preview.Links[0].References), "resource://")
	_, err = s.Apply(ctx, 1, "kb", Request{DocumentIDs: []string{p.ID}}, preview.Token)
	require.NoError(t, err)
}

func TestCleanPackageRequiresExplicitContractAndSingleMain(t *testing.T) {
	s, ctx, p, c := fixture(t)
	setMeta(p, map[string]string{"upload_batch_id": "batch"})
	setMeta(c, map[string]string{"upload_batch_id": "batch"})
	require.NoError(t, s.db.Model(p).Update("metadata", p.Metadata).Error)
	require.NoError(t, s.db.Model(c).Update("metadata", c.Metadata).Error)
	require.NoError(t, s.db.Model(&types.Chunk{}).Where("id = ?", "text").Update("content",
		"# No inline reference").Error)
	r, err := s.Preview(ctx, 1, "kb", Request{})
	require.NoError(t, err)
	require.Empty(t, r.Links)
	r, err = s.Preview(ctx, 1, "kb", Request{CleanStructure: true})
	require.NoError(t, err)
	require.Len(t, r.Links, 1)
	require.Equal(t, "package", r.Links[0].Basis)
	second := *p
	second.ID = "second"
	second.Title = "Another main"
	second.FileName = "Other.md"
	require.NoError(t, s.db.Create(&second).Error)
	r, err = s.Preview(ctx, 1, "kb", Request{CleanStructure: true})
	require.NoError(t, err)
	require.Empty(t, r.Links)
}

func TestOwnershipMissingAndUnrelatedTokenDoNotCreateRelationships(t *testing.T) {
	s, ctx, p, c := fixture(t)
	m := c.GetMetadata()
	m["datasource_id"] = "other-source"
	setMeta(c, m)
	require.NoError(t, s.db.Model(c).Update("metadata", c.Metadata).Error)
	r, err := s.Preview(ctx, 1, "kb", Request{})
	require.NoError(t, err)
	require.Empty(t, r.Links)
	_, err = s.Preview(ctx, 2, "kb", Request{DocumentIDs: []string{p.ID}})
	require.Error(t, err)
	_, err = s.Preview(ctx, 1, "kb", Request{Assignments: map[string][]string{p.ID: {"outside"}}})
	require.Error(t, err)
}

func TestHistoricalChildrenStayExcludedAndDeletedParentsDoNotSurvive(t *testing.T) {
	s, ctx, p, c := fixture(t)
	require.NoError(t, s.Refresh(ctx, p))
	historical := *c
	historical.ID = "old"
	setMeta(&historical,
		map[string]string{
			"datasource_id": "source",
			"external_id":   "doc#image#old", "parent_doc_id": "doc", "attachment": "true",
		})
	require.NoError(t, s.db.Create(&historical).Error)
	ids, err := s.SearchIDs(ctx, 1, "kb", nil)
	require.NoError(t, err)
	require.NotContains(t, ids, "old")
	require.NoError(t, s.db.Delete(p).Error)
	parents, err := s.Parents(ctx, c)
	require.NoError(t, err)
	require.Empty(t, parents)
}

func TestManualAssignmentPersistsAndPDFEvidenceReturnsThroughMain(t *testing.T) {
	s, ctx, p, c := fixture(t)
	c.FileType = "pdf"
	setMeta(c, map[string]string{})
	require.NoError(t, s.db.Model(c).Updates(map[string]any{"file_type": "pdf", "metadata": c.Metadata}).Error)
	req := Request{DocumentIDs: []string{p.ID}, Assignments: map[string][]string{p.ID: {c.ID}}}
	r, err := s.Preview(ctx, 1, "kb", req)
	require.NoError(t, err)
	require.Len(t, r.Links, 1)
	require.Equal(t, "attachment", r.Links[0].Kind)
	_, err = s.Apply(ctx, 1, "kb", req, r.Token)
	require.NoError(t, err)
	require.NoError(t, s.Refresh(ctx, p))
	parents, err := s.Parents(ctx, c)
	require.NoError(t, err)
	require.Len(t, parents, 1)
	docs, total, err := s.Documents(ctx, 1, "kb", "", 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Len(t, docs, 1)
}
