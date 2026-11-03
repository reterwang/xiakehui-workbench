package production

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type testQueue struct {
	task *asynq.Task
	fail bool
}

func (q *testQueue) Enqueue(task *asynq.Task, _ ...asynq.Option) (*asynq.TaskInfo, error) {
	if q.fail {
		return nil, errors.New("unavailable")
	}
	q.task = task
	return &asynq.TaskInfo{}, nil
}

type testChat struct {
	bad     bool
	calls   int
	tenants []uint64
	before  func()
}

func (m *testChat) Chat(ctx context.Context, messages []chat.Message, _ *chat.ChatOptions) (*types.ChatResponse, error) {
	if m.before != nil {
		m.before()
	}
	m.calls++
	tenant, _ := types.TenantIDFromContext(ctx)
	m.tenants = append(m.tenants, tenant)
	if m.bad {
		return &types.ChatResponse{Content: `{"units":[{"start_block":999,"end_block":999,"tags":["Fake"]}]}`}, nil
	}
	var input struct {
		Blocks []Block `json:"blocks"`
	}
	if err := json.Unmarshal([]byte(messages[1].Content), &input); err != nil {
		return nil, err
	}
	units := []Unit{}
	for _, b := range input.Blocks {
		u := Unit{Start: b.ID, End: b.ID, Tags: []string{"Concept"}, Candidates: []Candidate{}}
		if b.ID == 1 {
			u.Candidates = []Candidate{{Name: "业务流程", Definition: "描述有序步骤", Reason: "这段涉及有序流程"}}
		}
		units = append(units, u)
	}
	return &types.ChatResponse{Content: encode(map[string]any{"units": units})}, nil
}

func TestPollingDoesNotExpireUTCWorkerInLocalTimezone(t *testing.T) {
	previous := time.Local
	time.Local = time.FixedZone("Asia/Shanghai", 8*60*60)
	t.Cleanup(func() { time.Local = previous })
	s, q, m := setup(t)
	s.db.Config.NowFunc = func() time.Time { return time.Now().UTC() }
	ctx := caller(1, "alice")
	d, err := s.Import(ctx, inputDocument())
	require.NoError(t, err)
	r, err := s.Start(ctx, d.ID, "model-1")
	require.NoError(t, err)
	m.before = func() {
		detail, e := s.Detail(ctx, d.ID, r.ID)
		require.NoError(t, e)
		require.Equal(t, "running", detail.Runs[0].Status, "UTC-stored timestamps must not be compared lexically to local wall time")
	}
	require.NoError(t, s.Handle(context.Background(), q.task))
}
func (*testChat) ChatStream(context.Context, []chat.Message, *chat.ChatOptions) (<-chan types.StreamResponse, error) {
	return nil, nil
}
func (*testChat) GetModelID() string   { return "model-1" }
func (*testChat) GetModelName() string { return "test" }

type testModels struct {
	interfaces.ModelService
	chat *testChat
}

func (m *testModels) GetModelByID(context.Context, string) (*types.Model, error) {
	return &types.Model{ID: "model-1", Type: types.ModelTypeKnowledgeQA}, nil
}
func (m *testModels) GetChatModel(context.Context, string) (chat.Chat, error) { return m.chat, nil }
func caller(tenant uint64, user string) context.Context {
	ctx := types.WithCaller(context.Background(), types.Caller{TenantID: tenant, UserID: user, Role: types.TenantRoleAdmin})
	ctx = context.WithValue(ctx, types.TenantIDContextKey, tenant)
	return context.WithValue(ctx, types.UserIDContextKey, user)
}
func setup(t *testing.T) (*Service, *testQueue, *testChat) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "production.db")+"?_foreign_keys=on&_busy_timeout=5000"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	script, err := os.ReadFile("../../migrations/sqlite/000052_knowledge_production.up.sql")
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(script)).Error)
	migration, err := os.ReadFile("../../migrations/sqlite/000053_production_libraries.up.sql")
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(migration)).Error)
	goodCases, err := os.ReadFile("../../migrations/sqlite/000054_production_tag_good_cases.up.sql")
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(goodCases)).Error)
	q, m := &testQueue{}, &testChat{}
	return NewService(db, &testModels{chat: m}, q), q, m
}
func inputDocument() Document {
	return Document{Title: "真实原文结构", Body: "# 概念\n\n原文条件 A。\n\n## 经验\n\n仅适用于本次复盘。\n", Domain: "商业化", DocumentType: "复盘", SourcePath: "复盘 / 商业化", SourceURL: "https://example.com/source", SourceVersion: "12"}
}

func TestBlocksPreserveEveryByte(t *testing.T) {
	for _, body := range []string{"# 标题\r\n\r\n中文及 emoji🙂\r\n\r\n表格\r\n|A|B|\r\n|--|--|\r\n|1|2|", "\n\n```go\n\nprint(1)\n```\n\n末尾", "  leading spaces\n\n\nno newline", "a\n# Heading\nb"} {
		blocks := Blocks(body)
		var joined strings.Builder
		offset := 0
		for i, b := range blocks {
			require.Equal(t, i+1, b.ID)
			require.Equal(t, offset, b.Start)
			require.Equal(t, body[b.Start:b.End], b.Text)
			offset = b.End
			joined.WriteString(b.Text)
		}
		require.Equal(t, body, joined.String())
		require.Equal(t, len(body), offset)
	}
}
func TestProductionRoundTripAndIsolation(t *testing.T) {
	s, q, m := setup(t)
	ctx := caller(1, "alice")
	d, err := s.Import(ctx, inputDocument())
	require.NoError(t, err)
	r, err := s.Start(ctx, d.ID, "model-1")
	require.NoError(t, err)
	_, err = s.Start(ctx, d.ID, "model-1")
	require.ErrorIs(t, err, ErrConflict)
	require.NoError(t, s.Handle(context.Background(), q.task))
	require.Equal(t, []uint64{1}, m.tenants)
	require.NoError(t, s.Handle(context.Background(), q.task))
	require.Equal(t, 1, m.calls, "redelivery cannot run model twice")
	detail, err := s.Detail(ctx, d.ID, r.ID)
	require.NoError(t, err)
	require.Equal(t, "succeeded", detail.Runs[0].Status)
	require.NotEmpty(t, detail.Units)
	for _, tag := range detail.Dictionary {
		require.Len(t, tag.GoodCases, 3, "run snapshot keeps the three goodcases")
	}
	var joined strings.Builder
	for _, u := range detail.Units {
		for _, b := range detail.Blocks[u.Start-1 : u.End] {
			joined.WriteString(b.Text)
		}
	}
	require.Equal(t, d.Body, joined.String())
	_, err = s.Detail(caller(1, "bob"), d.ID, "")
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = s.Detail(caller(2, "alice"), d.ID, "")
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = s.Start(caller(2, "alice"), d.ID, "model-1")
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	list, err := s.Documents(caller(1, "bob"))
	require.NoError(t, err)
	require.Empty(t, list)
	result, err := s.Export(ctx, d.ID, r.ID)
	require.NoError(t, err)
	require.Equal(t, "not_published", result["publication_status"])
	tags, err := s.Tags(ctx)
	require.NoError(t, err)
	require.Len(t, tags, 4)
	for _, tag := range tags {
		if tag.Status != "active" {
			continue
		}
		require.Len(t, tag.GoodCases, 3, tag.Key)
		for _, item := range tag.GoodCases {
			require.NotEmpty(t, item.Text)
			require.NotEmpty(t, item.SourceTitle)
			require.NotEmpty(t, item.Why)
		}
	}
	other := types.WithCaller(caller(1, "bob"), types.Caller{TenantID: 1, UserID: "bob", Role: types.TenantRoleContributor})
	otherTags, e := s.Tags(other)
	require.NoError(t, e)
	require.Len(t, otherTags, 3, "unrelated private candidate evidence is not visible")
	_, e = s.Import(types.WithCaller(ctx, types.Caller{TenantID: 1, UserID: "alice", Role: types.TenantRoleViewer}), inputDocument())
	require.ErrorIs(t, e, ErrForbidden)
	var candidate Tag
	for _, tag := range tags {
		if tag.Status == "candidate" {
			candidate = tag
		}
	}
	require.Error(t, s.ReviewTag(ctx, candidate.ID, "active", "", "Process", "流程示例"))
	require.NoError(t, s.ReviewTag(ctx, candidate.ID, "active", "有实际依据", "Process", "先 A 后 B"))
	require.ErrorIs(t, s.ReviewTag(other, candidate.ID, "active", "越权", "Another", "示例"), ErrForbidden)
	require.NoError(t, s.db.First(&candidate, "id = ?", candidate.ID).Error)
	require.Equal(t, "active", candidate.Status)
	require.Len(t, candidate.GoodCases, 1)
	require.Equal(t, "先 A 后 B", candidate.GoodCases[0].Text)
	require.Equal(t, "候选批准", candidate.GoodCases[0].SourceTitle)
	require.Error(t, s.ReviewTag(ctx, candidate.ID, "rejected", "重复审核", "", ""))
	merged := Tag{ID: "merge-candidate", TenantID: 1, Key: "candidate_merge", Name: "概念别名", Definition: "定义", Status: "candidate", RunID: r.ID}
	require.NoError(t, s.db.Create(&merged).Error)
	require.NoError(t, s.ReviewTag(ctx, merged.ID, "merged", "正式定义已经覆盖", "Concept", ""))
	require.NoError(t, s.db.First(&merged, "id = ?", merged.ID).Error)
	require.Equal(t, "merged", merged.Status)
	detail, err = s.Detail(ctx, d.ID, r.ID)
	require.NoError(t, err)
	require.Len(t, detail.Dictionary, 3, "old run keeps dictionary snapshot")
	updatedCases := GoodCases{
		{Text: "新的示例 A", SourceTitle: "飞书知识库", SourceSection: "业务介绍", SourceURL: "https://example.com/wiki", Why: "解释业务概念"},
		{Text: "新的示例 B", SourceTitle: "飞书知识库", SourceSection: "业务介绍", Why: "区分相近概念"},
		{Text: "新的示例 C", SourceTitle: "飞书知识库", SourceSection: "业务介绍", Why: "说明边界"},
	}
	require.ErrorIs(t, s.UpdateTag(ctx, detail.Dictionary[0].ID, "新名称", "经过样本校验的定义", "", nil), ErrInvalid)
	require.ErrorIs(t, s.UpdateTag(ctx, detail.Dictionary[0].ID, "新名称", "经过样本校验的定义", "", append(updatedCases, GoodCase{Text: "第四条", SourceTitle: "来源", Why: "理由"})), ErrInvalid)
	require.NoError(t, s.UpdateTag(ctx, detail.Dictionary[0].ID, "新名称", "经过样本校验的定义", "", updatedCases))
	unchanged, e := s.Detail(ctx, d.ID, r.ID)
	require.NoError(t, e)
	require.NotEqual(t, "新名称", unchanged.Dictionary[0].Name)
	fresh, e := s.Tags(ctx)
	require.NoError(t, e)
	updated := false
	for _, tag := range fresh {
		if tag.ID == detail.Dictionary[0].ID {
			updated = true
			require.Equal(t, "新名称", tag.Name)
			require.Len(t, tag.GoodCases, 3)
		}
	}
	require.True(t, updated)
	units := detail.Units
	units[0].Tags = []string{"Experience"}
	require.NoError(t, s.SaveEdits(ctx, r.ID, 0, units))
	require.ErrorIs(t, s.SaveEdits(ctx, r.ID, 0, units), ErrConflict)
	detail, err = s.Detail(ctx, d.ID, r.ID)
	require.NoError(t, err)
	require.Len(t, detail.Edits, 1)
	require.Equal(t, 1, detail.Runs[0].Revision)
	require.Equal(t, []string{"Experience"}, detail.Units[0].Tags)
	units[0].Tags = []string{"Process"}
	require.ErrorIs(t, s.SaveEdits(ctx, r.ID, 1, units), ErrInvalid)
	units[0].Tags = []string{"Concept"}
	units[0].Start = 2
	require.ErrorIs(t, s.SaveEdits(ctx, r.ID, 1, units), ErrInvalid)
}
func TestLegacySeedGoodCasesBackfillOnlyWhenUntouched(t *testing.T) {
	s, _, _ := setup(t)
	ctx := caller(1, "alice")
	legacy := legacySeedTags["Concept"]
	require.NoError(t, s.db.Exec(
		"INSERT INTO production_tags (id, tenant_id, key, name, definition, example, good_cases, status) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		"legacy-concept", 1, "Concept", "业务概念", legacy.Definition, legacy.Example, "", "active",
	).Error)
	_, err := s.Tags(ctx)
	require.NoError(t, err)
	var updated Tag
	require.NoError(t, s.db.First(&updated, "id = ?", "legacy-concept").Error)
	require.Len(t, updated.GoodCases, 3)
	require.NotEqual(t, legacy.Definition, updated.Definition)

	edited := legacySeedTags["Rule"]
	require.NoError(t, s.db.Exec(
		"INSERT INTO production_tags (id, tenant_id, key, name, definition, example, good_cases, status) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		"edited-rule", 2, "Rule", "业务规则", "管理员已经改写的定义。", edited.Example, "", "active",
	).Error)
	_, err = s.Tags(caller(2, "bob"))
	require.NoError(t, err)
	var untouched Tag
	require.NoError(t, s.db.First(&untouched, "id = ?", "edited-rule").Error)
	require.Empty(t, untouched.GoodCases)
	require.Equal(t, "管理员已经改写的定义。", untouched.Definition)
}

func TestInvalidModelOutputFailsWithoutExport(t *testing.T) {
	s, q, m := setup(t)
	ctx := caller(1, "alice")
	m.bad = true
	d, err := s.Import(ctx, inputDocument())
	require.NoError(t, err)
	r, err := s.Start(ctx, d.ID, "model-1")
	require.NoError(t, err)
	require.Error(t, s.Handle(context.Background(), q.task))
	detail, err := s.Detail(ctx, d.ID, r.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", detail.Runs[0].Status)
	require.Empty(t, detail.Units)
	require.Equal(t, inputDocument().Body, detail.Document.Body)
	_, err = s.Export(ctx, d.ID, r.ID)
	require.ErrorIs(t, err, ErrInvalid)
	m.bad = false
	_, err = s.Start(ctx, d.ID, "model-1")
	require.NoError(t, err)
	require.NoError(t, s.Handle(context.Background(), q.task))
	detail, err = s.Detail(ctx, d.ID, "")
	require.NoError(t, err)
	require.Len(t, detail.Runs, 2)
}
func TestEnqueueFailureAndValidation(t *testing.T) {
	s, q, _ := setup(t)
	ctx := caller(1, "alice")
	bad := inputDocument()
	bad.Domain = ""
	_, err := s.Import(ctx, bad)
	require.ErrorIs(t, err, ErrInvalid)
	bad = inputDocument()
	bad.Body = strings.Repeat("长", 7000)
	_, err = s.Import(ctx, bad)
	require.ErrorIs(t, err, ErrInvalid)
	bad = inputDocument()
	bad.SourceURL = "javascript:alert(1)"
	_, err = s.Import(ctx, bad)
	require.ErrorIs(t, err, ErrInvalid)
	_, err = s.Import(context.Background(), inputDocument())
	require.ErrorIs(t, err, ErrForbidden)
	d, err := s.Import(ctx, inputDocument())
	require.NoError(t, err)
	q.fail = true
	_, err = s.Start(ctx, d.ID, "model-1")
	require.Error(t, err)
	detail, err := s.Detail(ctx, d.ID, "")
	require.NoError(t, err)
	require.Equal(t, "failed", detail.Runs[0].Status)
}
func TestBatchGlobalOffsetsAndValidation(t *testing.T) {
	blocks := []Block{{ID: 41, Text: "a"}, {ID: 42, Text: "b"}}
	dict := []Tag{{Key: "Concept"}}
	valid := `{"units":[{"start_block":41,"end_block":42,"tags":["Concept"],"candidates":[]}]}`
	units, err := parseBatch("```json\n"+valid+"\n```", blocks, dict)
	require.NoError(t, err)
	require.Equal(t, 41, units[0].Start)
	for _, content := range []string{`{"units":[]}`, strings.Replace(valid, "41", "42", 1), strings.Replace(valid, "Concept", "Rule", 1), `{"units":[{"start_block":41,"end_block":41,"tags":[]}]}`, "not json"} {
		_, err := parseBatch(content, blocks, dict)
		require.Error(t, err, fmt.Sprintf("must reject %s", content))
	}
}
