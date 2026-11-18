package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type rootCopyQueue struct {
	tasks []*asynq.Task
	err   error
}

func (q *rootCopyQueue) Enqueue(task *asynq.Task, _ ...asynq.Option) (*asynq.TaskInfo, error) {
	q.tasks = append(q.tasks, task)
	return &asynq.TaskInfo{}, q.err
}

type rootCopySpy struct {
	calls int
	fail  bool
}

func (s *rootCopySpy) copyWorkspaceKnowledgeBase(ctx context.Context, db *gorm.DB, source, target *types.KnowledgeBase, taskID string) error {
	s.calls++
	if s.fail {
		return errors.New("test storage failure")
	}
	return db.WithContext(ctx).Create(target).Error
}

func rootCopyFixture(t *testing.T) (*WorkspaceRootCopyService, context.Context, *rootCopyQueue, *rootCopySpy) {
	db, ctx := ownershipFixture(t)
	require.NoError(t, db.AutoMigrate(&WorkspaceRootCopy{}, &types.TenantSkillCatalogEntity{}, &types.CustomAgent{}, &types.Message{}))
	require.NoError(t, db.Create(&types.User{ID: "root", Username: "root", Email: "root@example.test", TenantID: 2, IsActive: true, IsSystemAdmin: true}).Error)
	require.NoError(t, db.Create(&types.TenantMember{UserID: "root", TenantID: 2, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive}).Error)
	require.NoError(t, db.Create(&types.KnowledgeBase{ID: "source", Name: "源库", TenantID: 1, CreatorID: "a"}).Error)
	queue, copier := &rootCopyQueue{}, &rootCopySpy{}
	return &WorkspaceRootCopyService{db: db, task: queue, copier: copier}, ctx, queue, copier
}

func TestWorkspaceRootCopyPreservesMembershipsAndResumes(t *testing.T) {
	s, ctx, queue, copier := rootCopyFixture(t)
	var before []types.TenantMember
	require.NoError(t, s.db.Order("id").Find(&before).Error)
	id := uuid.NewString()
	job, err := s.Start(ctx, 1, "a", "ROOT@EXAMPLE.TEST", id)
	require.NoError(t, err)
	require.Equal(t, 1, job.Total())
	copyJob, err := s.Start(ctx, 1, "a", "root@example.test", id)
	require.NoError(t, err)
	require.Equal(t, job.Mappings, copyJob.Mappings)
	copier.fail = true
	require.Error(t, s.Process(context.Background(), queue.tasks[0]))
	failed, err := s.Get(ctx, 1, id)
	require.NoError(t, err)
	require.Equal(t, "failed", failed.Status)
	_, err = s.Start(ctx, 1, "a", "root@example.test", id)
	require.NoError(t, err)
	copier.fail = false
	require.NoError(t, s.Process(context.Background(), queue.tasks[len(queue.tasks)-1]))
	require.NoError(t, s.Process(context.Background(), queue.tasks[len(queue.tasks)-1]))
	var after []types.TenantMember
	require.NoError(t, s.db.Order("id").Find(&after).Error)
	require.Equal(t, before, after)
	var copies []types.KnowledgeBase
	require.NoError(t, s.db.Where("tenant_id = ?", 2).Find(&copies).Error)
	require.Len(t, copies, 1)
	require.Equal(t, "root", copies[0].CreatorID)
	require.NotEqual(t, "source", copies[0].ID)
	require.Equal(t, 2, copier.calls)
	done, err := s.Get(ctx, 1, id)
	require.NoError(t, err)
	require.Equal(t, "completed", done.Status)
	_, err = s.Get(ctx, 2, id)
	require.Error(t, err)
}

func TestWorkspaceRootCopyAdmissionAndQueueFailure(t *testing.T) {
	s, ctx, queue, _ := rootCopyFixture(t)
	for _, tc := range []struct {
		ctx                 context.Context
		tenant              uint64
		previous, email, id string
	}{
		{context.Background(), 1, "a", "root@example.test", uuid.NewString()},
		{ctx, 1, "a", "root@example.test", "bad"},
		{ctx, 1, "c", "root@example.test", uuid.NewString()},
		{ctx, 2, "b", "root@example.test", uuid.NewString()},
		{ctx, 1, "a", "c@example.test", uuid.NewString()},
	} {
		_, err := s.Start(tc.ctx, tc.tenant, tc.previous, tc.email, tc.id)
		require.Error(t, err)
	}
	require.Empty(t, queue.tasks)
	require.ErrorIs(t, NewWorkspaceOwnershipService(s.db).Transfer(ctx, 1, "a", "root@example.test"), ErrWorkspaceRootCopyRequired)
	require.Equal(t, types.TenantRoleOwner, ownershipRole(t, s.db, "a", 1))
	queue.err = errors.New("queue unavailable")
	id := uuid.NewString()
	_, err := s.Start(ctx, 1, "a", "root@example.test", id)
	require.Error(t, err)
	job, err := s.Get(ctx, 1, id)
	require.NoError(t, err)
	require.Equal(t, "failed", job.Status)
}

func TestWorkspaceOwnershipCopiesToOrdinarySuccessorAndKeepsPrivateSessions(t *testing.T) {
	s, ctx, queue, copier := rootCopyFixture(t)
	require.NoError(t, s.db.Create(&types.User{ID: "operator", Username: "operator", Email: "operator@example.test", TenantID: 2, IsSystemAdmin: true, IsActive: true}).Error)
	shared := types.Session{TenantID: 1, Title: "业务会话"}
	private := types.Session{TenantID: 1, UserID: "a", Title: "个人会话"}
	require.NoError(t, s.db.Create(&shared).Error)
	require.NoError(t, s.db.Create(&private).Error)
	require.NoError(t, s.db.Create(&types.Message{SessionID: shared.ID, Role: "user", Content: "业务内容", IsCompleted: true}).Error)
	require.NoError(t, s.db.Create(&types.CustomAgent{ID: "agent", TenantID: 1, CreatedBy: "a", Name: "业务助手",
		Config: types.CustomAgentConfig{KBSelectionMode: "selected", KnowledgeBases: []string{"source"}}}).Error)
	job, err := s.Start(ctx, 1, "a", "b@example.test", uuid.NewString())
	require.NoError(t, err)
	require.True(t, job.TransferOwner)
	require.Equal(t, types.TenantRoleOwner, ownershipRole(t, s.db, "a", 1))
	copier.fail = true
	require.Error(t, s.Process(context.Background(), queue.tasks[0]))
	require.Equal(t, types.TenantRoleOwner, ownershipRole(t, s.db, "a", 1))
	_, err = s.Start(ctx, 1, "a", "b@example.test", job.ID)
	require.NoError(t, err)
	copier.fail = false
	require.NoError(t, s.Process(context.Background(), queue.tasks[len(queue.tasks)-1]))
	require.Equal(t, types.TenantRoleViewer, ownershipRole(t, s.db, "a", 1))
	require.Equal(t, types.TenantRoleOwner, ownershipRole(t, s.db, "b", 1))
	var kb types.KnowledgeBase
	require.NoError(t, s.db.First(&kb, "tenant_id = ? AND creator_id = ?", 2, "b").Error)
	var agent types.CustomAgent
	require.NoError(t, s.db.First(&agent, "tenant_id = ? AND created_by = ?", 2, "b").Error)
	require.Equal(t, []string{kb.ID}, agent.Config.KnowledgeBases)
	var sessions []types.Session
	require.NoError(t, s.db.Where("tenant_id = ?", 2).Find(&sessions).Error)
	require.Len(t, sessions, 1)
	require.Equal(t, "b", sessions[0].UserID)
	require.Equal(t, shared.Title, sessions[0].Title)
	var message types.Message
	require.NoError(t, s.db.First(&message, "session_id = ?", sessions[0].ID).Error)
	require.Equal(t, "业务内容", message.Content)
}

func TestWorkspaceRootCanFillHistoricalHandoverWithoutDuplicatingKnowledgeBase(t *testing.T) {
	s, ctx, queue, copier := rootCopyFixture(t)
	job, err := s.Start(ctx, 1, "a", "root@example.test", uuid.NewString())
	require.NoError(t, err)
	require.NoError(t, s.Process(context.Background(), queue.tasks[0]))
	require.NoError(t, s.db.Create(&types.TenantMember{UserID: "root", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive}).Error)
	fill, err := s.Start(ctx, 1, "root", "root@example.test", uuid.NewString())
	require.NoError(t, err)
	require.False(t, fill.TransferOwner)
	require.NotEqual(t, job.ID, fill.ID)
	require.NoError(t, s.Process(context.Background(), queue.tasks[1]))
	require.Equal(t, 1, copier.calls)
	require.Equal(t, types.TenantRoleOwner, ownershipRole(t, s.db, "root", 1))
}

func TestWorkspaceRootCopyContentIsIndependentAndRetryIsIdempotent(t *testing.T) {
	t.Setenv("RETRIEVE_DRIVER", "postgres")
	f := transferFixture(t, "clone")
	require.NoError(t, f.db.AutoMigrate(&types.KnowledgeBase{}, &types.WikiPage{}, &types.WikiFolder{}, &types.PlatformModelDefaults{}, &types.Model{}))
	require.NoError(t, f.db.Create(&types.PlatformModelDefaults{ID: 1}).Error)
	require.NoError(t, f.db.Create(&types.Model{ID: "model", TenantID: 8, Name: "embedding", Type: types.ModelTypeEmbedding, Enabled: true, Status: types.ModelStatusActive}).Error)
	// Raw rows can retain older per-space settings. Runtime tenant resolution
	// overlays the platform settings (documentTenantSpy here), so admission
	// must compare effective settings rather than these stale snapshots.
	require.NoError(t, f.db.Create(&types.Tenant{ID: 8, Name: "root", StorageEngineConfig: &types.StorageEngineConfig{DefaultProvider: "local"}}).Error)
	source := f.kbs.values["kb"]
	source.Name, source.EmbeddingModelID = "来源", "model"
	target := &types.KnowledgeBase{ID: "root-copy-kb", TenantID: 8, CreatorID: "root", Name: "来源（复制）", EmbeddingModelID: "model"}
	f.kbs.values[target.ID] = target
	engine := &cloneCopyEngine{}
	f.svc.retrieveEngine = parentChildRetrieveRegistry{engine: engine}
	f.svc.modelService = parentChildModelService{embedder: parentChildEmbedder{}}
	files := &countingFileService{}
	f.svc.fileSvc = files
	image := "local://7/exports/source.png"
	info, err := json.Marshal([]types.ImageInfo{{URL: image, OriginalURL: image}})
	require.NoError(t, err)
	require.NoError(t, f.db.Model(&types.Chunk{}).Where("id = ?", "chunk").Updates(map[string]any{"image_info": string(info), "content": "![image](" + image + ")"}).Error)
	require.NoError(t, f.db.Model(&types.Knowledge{}).Where("id = ?", "doc").Updates(map[string]any{
		"enable_status": "disabled", "file_path": "local://7/source.pdf", "folder_path": "folder", "file_hash": "same-hash",
		"metadata": `{"content":"![image](` + image + `)"}`,
	}).Error)
	require.NoError(t, f.db.Create(&types.Knowledge{ID: "duplicate", TenantID: 7, KnowledgeBaseID: source.ID,
		Title: "same bytes but different document", FileHash: "same-hash", ParseStatus: types.ParseStatusFailed, EnableStatus: "disabled"}).Error)
	require.NoError(t, f.db.Create(&types.WikiFolder{ID: "folder-id", TenantID: 7, KnowledgeBaseID: source.ID, Name: "folder"}).Error)
	require.NoError(t, f.db.Create(&types.WikiPage{ID: "page-id", TenantID: 7, KnowledgeBaseID: source.ID, Slug: "summary/doc", FolderID: "folder-id",
		SourceRefs: types.StringArray{"doc|title"}, ChunkRefs: types.StringArray{"chunk"}, Content: "[[summary/doc]]"}).Error)
	var beforeDocs []types.Knowledge
	require.NoError(t, f.db.Where("tenant_id = ?", 7).Order("id").Find(&beforeDocs).Error)
	require.NoError(t, f.svc.copyWorkspaceKnowledgeBase(context.Background(), f.db, source, target, "job"))
	var copies []types.Knowledge
	require.NoError(t, f.db.Where("tenant_id = ?", 8).Find(&copies).Error)
	require.Len(t, copies, 2)
	var copied *types.Knowledge
	for i := range copies {
		if copies[i].Title == "original" {
			copied = &copies[i]
		}
	}
	require.NotNil(t, copied)
	require.Equal(t, "disabled", copied.EnableStatus)
	require.Equal(t, "folder", copied.FolderPath)
	require.NotEqual(t, "local://7/source.pdf", copied.FilePath)
	require.Contains(t, copied.FilePath, "local://8/")
	require.Contains(t, string(copied.Metadata), "local://8/")
	chunks, err := f.chunkRepo.ListAllChunksByKnowledgeID(context.Background(), 8, copied.ID)
	require.NoError(t, err)
	require.Len(t, chunks, 1)
	require.Equal(t, rootCopyChunkID(copied.ID, "chunk"), chunks[0].ID)
	require.Contains(t, chunks[0].Content, "local://8/")
	require.Equal(t, chunks[0].ID, engine.copied["chunk"])
	var page types.WikiPage
	require.NoError(t, f.db.First(&page, "tenant_id = ?", 8).Error)
	require.Equal(t, types.StringArray{copied.ID + "|title"}, page.SourceRefs)
	require.Equal(t, types.StringArray{chunks[0].ID}, page.ChunkRefs)
	require.NotEqual(t, "folder-id", page.FolderID)
	require.NoError(t, f.svc.copyWorkspaceKnowledgeBase(context.Background(), f.db, source, target, "job"))
	var count int64
	require.NoError(t, f.db.Model(&types.Knowledge{}).Where("tenant_id = ?", 8).Count(&count).Error)
	require.EqualValues(t, 2, count)
	var afterDocs []types.Knowledge
	require.NoError(t, f.db.Where("tenant_id = ?", 7).Order("id").Find(&afterDocs).Error)
	require.Equal(t, beforeDocs, afterDocs)
	require.Equal(t, 2, files.copyCalls, "retry must not copy files again")
}

// Keep the constructor's interface adapter explicit.
var _ interfaces.TaskEnqueuer = (*rootCopyQueue)(nil)
