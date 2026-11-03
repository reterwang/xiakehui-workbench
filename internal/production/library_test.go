package production

import (
	"context"
	"fmt"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestLibrariesIsolationAndLegacyAssignment(t *testing.T) {
	s, _, _ := setup(t)
	ctx := caller(1, "alice")
	legacy := inputDocument()
	legacy.ID = "legacy"
	legacy.TenantID = 1
	legacy.OwnerID = "alice"
	require.NoError(t, s.db.Create(&legacy).Error)
	libs, err := s.Libraries(ctx)
	require.NoError(t, err)
	require.Len(t, libs, 1)
	require.EqualValues(t, 1, libs[0].DocumentCount)
	again, err := s.Libraries(ctx)
	require.NoError(t, err)
	require.Len(t, again, 1)
	require.Equal(t, libs[0].ID, again[0].ID)
	assigned, err := s.document(ctx, legacy.ID)
	require.NoError(t, err)
	require.Equal(t, libs[0].ID, assigned.LibraryID)
	require.Equal(t, legacy.Body, assigned.Body)
	project, err := s.CreateLibrary(ctx, "项目 A", "说明")
	require.NoError(t, err)
	input := inputDocument()
	input.LibraryID = project.ID
	doc, err := s.Import(ctx, input)
	require.NoError(t, err)
	require.Equal(t, project.ID, doc.LibraryID)
	docs, err := s.LibraryDocuments(ctx, project.ID)
	require.NoError(t, err)
	require.Len(t, docs, 1)
	require.Equal(t, "unprocessed", docs[0].Status)
	_, err = s.LibraryDocuments(caller(1, "bob"), project.ID)
	require.Error(t, err)
	_, err = s.Import(caller(2, "alice"), input)
	require.Error(t, err)
	other, err := s.Libraries(caller(1, "bob"))
	require.NoError(t, err)
	require.Len(t, other, 1)
	require.EqualValues(t, 0, other[0].DocumentCount)
	require.NotEqual(t, libs[0].ID, other[0].ID)
	_, err = s.CreateLibrary(ctx, " ", "")
	require.Error(t, err)
}

func TestLibraryDocumentsIncludeAllSourcesAndLatestStatus(t *testing.T) {
	s, q, _ := setup(t)
	ctx := caller(1, "alice")
	library, err := s.CreateLibrary(ctx, "完整导出", "")
	require.NoError(t, err)
	input := inputDocument()
	input.LibraryID = library.ID
	doc, err := s.Import(ctx, input)
	require.NoError(t, err)
	for i := 0; i < 205; i++ {
		d := inputDocument()
		d.ID = fmt.Sprintf("source-%03d", i)
		d.LibraryID = library.ID
		d.TenantID, d.OwnerID = 1, "alice"
		require.NoError(t, s.db.Create(&d).Error)
	}
	run, err := s.Start(ctx, doc.ID, "model-1")
	require.NoError(t, err)
	require.NoError(t, s.Handle(context.Background(), q.task))
	docs, err := s.LibraryDocuments(ctx, library.ID)
	require.NoError(t, err)
	require.Len(t, docs, 206, "整库导出不能被旧的 200 份上限截断")
	statuses := map[string]string{}
	for _, d := range docs {
		require.Empty(t, d.Body, "列表只返回元数据，导出单独读取完整正文")
		statuses[d.ID] = d.Status
	}
	require.Equal(t, "succeeded", statuses[doc.ID])
	require.Equal(t, "unprocessed", statuses["source-000"])
	next, err := s.Start(ctx, doc.ID, "model-1")
	require.NoError(t, err)
	require.NotEqual(t, run.ID, next.ID)
	docs, err = s.LibraryDocuments(ctx, library.ID)
	require.NoError(t, err)
	for _, d := range docs {
		if d.ID == doc.ID {
			require.Equal(t, "queued", d.Status, "列表应展示最新处理批次")
		}
	}
}

func TestLibraryRoleChecks(t *testing.T) {
	s, _, _ := setup(t)
	viewer := types.WithCaller(context.Background(), types.Caller{UserID: "alice", TenantID: 1, Role: types.TenantRoleViewer})
	_, err := s.Libraries(viewer)
	require.NoError(t, err)
	_, err = s.CreateLibrary(viewer, "不可创建", "")
	require.ErrorIs(t, err, ErrForbidden)
	_, err = s.Libraries(context.Background())
	require.ErrorIs(t, err, ErrForbidden)
}
