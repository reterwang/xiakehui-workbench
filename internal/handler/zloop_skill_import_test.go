package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zloop"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type skillImportFixture struct {
	candidate zloop.SkillCandidate
	archive   []byte
	reads     int
	db        *gorm.DB
	actor     zloop.Actor
}

func (fixture *skillImportFixture) ListSkills(
	context.Context, zloop.Actor, zloop.SkillFilter,
) (zloop.SkillList, error) {
	return zloop.SkillList{Items: []zloop.SkillCandidate{fixture.candidate}}, nil
}

func (fixture *skillImportFixture) ResolveSkill(context.Context, zloop.Actor, string) (zloop.SkillCandidate, error) {
	return fixture.candidate, nil
}

func (fixture *skillImportFixture) ReadSkillArchive(context.Context, zloop.Actor, string) ([]byte, error) {
	fixture.reads++
	return fixture.archive, nil
}

func (fixture *skillImportFixture) ImportZloopSkill(
	ctx context.Context, candidate zloop.SkillCandidate, archive []byte,
) (*types.TenantSkillCatalogEntity, bool, error) {
	if string(archive) != string(fixture.archive) {
		return nil, false, &zloop.Failure{Code: "INVALID_ADAPTER_RESPONSE"}
	}
	cat := &types.TenantSkillCatalogEntity{
		ID: uuid.NewString(), TenantID: fixture.actor.WorkspaceID, CreatedBy: fixture.actor.UserID,
		Name: candidate.Name, ZloopOrigin: &candidate.Origin,
	}
	err := fixture.db.WithContext(ctx).Create(cat).Error
	return cat, err == nil, err
}

func TestZloopSkillCandidatesNeverDownloadAndConfirmSkipsExisting(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "skills.db")), &gorm.Config{})
	require.NoError(t, err)
	connection, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, connection.Close()) })
	require.NoError(t, db.AutoMigrate(&types.TenantSkillCatalogEntity{}))
	actor := zloop.Actor{UserID: "alice", WorkspaceID: 2}
	fixture := &skillImportFixture{
		db: db, actor: actor, archive: []byte("fixture only"),
		candidate: zloop.SkillCandidate{
			Name: "sample", Handle: strings.Repeat("h", 43), Origin: strings.Repeat("a", 64), Version: 3,
		},
	}
	skills := zloopSkillImport{db: db, source: fixture, writer: fixture}
	router := gin.New()
	router.POST("/candidates", func(ctx *gin.Context) { skills.list(ctx, actor) })
	router.POST("/import", func(ctx *gin.Context) { skills.importSkill(ctx, actor) })
	post := func(path, body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		return recorder
	}
	for _, other := range []types.TenantSkillCatalogEntity{
		{ID: "colleague", TenantID: 2, CreatedBy: "other", Name: "sample", ZloopOrigin: &fixture.candidate.Origin},
		{ID: "other-space", TenantID: 1, CreatedBy: "alice", Name: "sample", ZloopOrigin: &fixture.candidate.Origin},
	} {
		require.NoError(t, db.Create(&other).Error)
	}
	response := post("/candidates", `{"page":1}`)
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"status":"available"`)
	require.Zero(t, fixture.reads)
	require.Equal(t, http.StatusBadRequest, post("/import", `{"version":1}`).Code)
	selection := `{"handle":"` + fixture.candidate.Handle + `"}`
	response = post("/import", selection)
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"status":"success"`)
	require.Equal(t, 1, fixture.reads)
	response = post("/candidates", `{"page":1}`)
	require.Contains(t, response.Body.String(), `"status":"imported"`)
	require.NotContains(t, response.Body.String(), `"handle"`)
	require.Contains(t, post("/import", selection).Body.String(), `"status":"skipped"`)
	fixture.candidate.Origin = strings.Repeat("b", 64)
	response = post("/candidates", `{"page":1}`)
	require.Contains(t, response.Body.String(), `"status":"name_conflict"`)
	require.Equal(t, http.StatusConflict, post("/import", selection).Code)
	require.Equal(t, 1, fixture.reads)
	fixture.candidate.Source = "plaza"
	fixture.candidate.Name = "plaza-sample"
	fixture.candidate.ReferenceID = uuid.NewString()
	fixture.archive = nil
	response = post("/candidates", `{"page":1,"keyword":"sample"}`)
	require.Contains(t, response.Body.String(), `"source":"plaza"`)
	require.NotContains(t, response.Body.String(), fixture.candidate.ReferenceID)
	require.Equal(t, http.StatusOK, post("/import", selection).Code)
	require.Equal(t, 1, fixture.reads)
}
