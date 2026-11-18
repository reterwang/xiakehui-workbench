package handler

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

type revisionHandlerFake struct {
	fakeSkillCatalog
	id, source string
	archive    []byte
	publishes  int
	base       int64
}

func (f *revisionHandlerFake) PrepareSkillRevision(_ context.Context, _ uint64, id string, archive []byte, source string) (*types.TenantSkillRevision, error) {
	f.id, f.archive, f.source = id, archive, source
	return &types.TenantSkillRevision{ID: "preview", BaseRevision: 1}, nil
}
func (f *revisionHandlerFake) PublishSkillRevision(context.Context, uint64, string, string) (*types.TenantSkillCatalogEntity, error) {
	f.publishes++
	return &types.TenantSkillCatalogEntity{ID: "catalog", Revision: 2}, nil
}
func (f *revisionHandlerFake) RollbackSkillRevision(_ context.Context, _ uint64, _, _ string, base int64) (*types.TenantSkillCatalogEntity, error) {
	f.base = base
	return &types.TenantSkillCatalogEntity{ID: "catalog", Revision: 3}, nil
}
func (f *revisionHandlerFake) ListSkillRevisions(context.Context, uint64, string, int64) ([]types.TenantSkillRevision, error) {
	return []types.TenantSkillRevision{{ID: "one", Revision: 1}}, nil
}
func (f *revisionHandlerFake) ListSkillRevisionFiles(context.Context, uint64, string, string) ([]service.SkillFileEntry, error) {
	return []service.SkillFileEntry{{Path: "SKILL.md"}}, nil
}
func (f *revisionHandlerFake) ReadSkillRevisionFile(context.Context, uint64, string, string, string) (*service.SkillFileContent, error) {
	return &service.SkillFileContent{Path: "SKILL.md", Content: "old"}, nil
}

func TestSkillRevisionHandlerPreviewUsesSpecifiedIDWithoutPublishing(t *testing.T) {
	f := &revisionHandlerFake{}
	h := NewSkillHandler(&fakeUsableSkillLister{}, f, nil)
	router := newCatalogRouter(h)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/skills/catalog?update_catalog_id=target", strings.NewReader(`{"source":"https://example.com/new.zip"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)
	require.Equal(t, "target", f.id)
	require.Equal(t, "https://example.com/new.zip", f.source)
	require.Zero(t, f.publishes)
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	file, err := form.CreateFormFile("file", "skill.zip")
	require.NoError(t, err)
	_, err = file.Write([]byte("archive"))
	require.NoError(t, err)
	require.NoError(t, form.Close())
	w = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/skills/catalog?update_catalog_id=exact", &buf)
	req.Header.Set("Content-Type", form.FormDataContentType())
	router.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)
	require.Equal(t, "exact", f.id)
	require.Equal(t, []byte("archive"), f.archive)
	require.Zero(t, f.publishes)
}

func TestSkillRevisionHandlerRejectsInvalidInputAndRequiresRollbackBase(t *testing.T) {
	f := &revisionHandlerFake{}
	h := NewSkillHandler(&fakeUsableSkillLister{}, f, nil)
	router := newCatalogRouter(h)
	router.POST("/skills/catalog/:id/versions/:versionId/rollback", h.RollbackRevision)
	for _, body := range []string{`{}`, `{"base_revision":0}`, `{"base_revision":"old"}`} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/skills/catalog/id/versions/old/rollback", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(w, req)
		require.Equal(t, 400, w.Code)
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/skills/catalog/id/versions/old/rollback", strings.NewReader(`{"base_revision":2}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)
	require.EqualValues(t, 2, f.base)
	w = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/skills/catalog?update_catalog_id=target", strings.NewReader(`{"source":""}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code)
}

var _ skillRevisionService = (*revisionHandlerFake)(nil)
