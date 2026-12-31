package repository

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openEvalTestSQLite(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)

	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", ".."))
	migrationPath := filepath.Join(repoRoot, "migrations", "sqlite", "000078_ai_evaluation.up.sql")
	sqlBytes, err := os.ReadFile(migrationPath)
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(sqlBytes)).Error)
	autoCapMigrationPath := filepath.Join(repoRoot, "migrations", "sqlite", "000079_ai_evaluation_auto_capture.up.sql")
	autoCapSQL, err := os.ReadFile(autoCapMigrationPath)
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(autoCapSQL)).Error)
	return db
}

func TestAIEvaluationRepositoryHandlesNilJSONPointers(t *testing.T) {
	ctx := context.Background()
	db := openEvalTestSQLite(t)
	repo := NewAIEvaluationRepository(db)

	now := time.Now()
	run := &types.AIEvalRun{
		ID:             "run-1",
		TenantID:       1,
		RunType:        types.EvalRunTypeSingle,
		Name:           "test-run",
		Status:         types.EvalRunStatusPending,
		AgentSnapshot:  nil,
		SummaryMetrics: nil,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	require.NoError(t, repo.CreateRun(ctx, run))

	run.AgentSnapshot = nil
	run.SummaryMetrics = nil
	run.Status = types.EvalRunStatusRunning
	require.NoError(t, repo.UpdateRun(ctx, run))

	res := &types.AIEvalResult{
		ID:                   "res-1",
		TenantID:             1,
		RunID:                run.ID,
		SeqNo:                1,
		Query:                "如何报销差旅费",
		Status:               types.EvalRunStatusRunning,
		TraceCompleteness:    types.EvalTraceCompletenessFull,
		JudgeStatus:          types.EvalJudgeStatusNone,
		ExpectedSources:      nil,
		ExpectedTools:        nil,
		TokenUsage:           nil,
		StepsJSON:            nil,
		RawSpansJSON:         nil,
		RuleMetrics:          nil,
		JudgeResult:          nil,
		HumanAttributionTags: nil,
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	require.NoError(t, repo.CreateResult(ctx, res))

	res.TokenUsage = nil
	res.RuleMetrics = nil
	res.JudgeResult = nil
	res.Status = types.EvalRunStatusCompleted
	res.ActualAnswer = "30天内提交"
	require.NoError(t, repo.UpdateResult(ctx, res))

	gotRun, err := repo.GetRun(ctx, 1, run.ID)
	require.NoError(t, err)
	require.NotNil(t, gotRun.AgentSnapshot)
	require.NotNil(t, gotRun.SummaryMetrics)

	gotRes, err := repo.GetResult(ctx, 1, res.ID)
	require.NoError(t, err)
	require.NotNil(t, gotRes.TokenUsage)
	require.NotNil(t, gotRes.RuleMetrics)
	require.NotNil(t, gotRes.JudgeResult)
	require.Equal(t, "30天内提交", gotRes.ActualAnswer)
}

func TestAIEvaluationRepositoryBatchDeleteRunsTenantIsolation(t *testing.T) {
	ctx := context.Background()
	db := openEvalTestSQLite(t)
	repo := NewAIEvaluationRepository(db)

	now := time.Now()
	for _, r := range []*types.AIEvalRun{
		{
			ID: "r1", TenantID: 1, RunType: types.EvalRunTypeSingle,
			Status: types.EvalRunStatusCompleted, CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "r2", TenantID: 1, RunType: types.EvalRunTypeBatch,
			Status: types.EvalRunStatusCompleted, CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "r3", TenantID: 2, RunType: types.EvalRunTypeSingle,
			Status: types.EvalRunStatusCompleted, CreatedAt: now, UpdatedAt: now,
		},
	} {
		require.NoError(t, repo.CreateRun(ctx, r))
		require.NoError(t, repo.CreateResult(ctx, &types.AIEvalResult{
			ID: "res-" + r.ID, TenantID: r.TenantID, RunID: r.ID, SeqNo: 1, Query: "q",
			Status: types.EvalRunStatusCompleted, CreatedAt: now, UpdatedAt: now,
		}))
	}

	deleted, err := repo.BatchDeleteRuns(ctx, 1, []string{"r1", "r2", "r3"})
	require.NoError(t, err)
	require.Equal(t, int64(2), deleted)

	tenant1Runs, total1, err := repo.ListRuns(ctx, 1, interfaces.AIEvalRunListQuery{})
	require.NoError(t, err)
	require.Equal(t, int64(0), total1)
	require.Empty(t, tenant1Runs)

	// Tenant 2 run and its result must remain untouched.
	gotOther, err := repo.GetRun(ctx, 2, "r3")
	require.NoError(t, err)
	require.Equal(t, "r3", gotOther.ID)
	gotOtherRes, err := repo.GetResult(ctx, 2, "res-r3")
	require.NoError(t, err)
	require.Equal(t, "res-r3", gotOtherRes.ID)
}

func TestAIEvaluationRepositoryCancelRunIfActiveAndPartialUpdates(t *testing.T) {
	ctx := context.Background()
	db := openEvalTestSQLite(t)
	repo := NewAIEvaluationRepository(db)

	now := time.Now()
	running := &types.AIEvalRun{
		ID: "run-running", TenantID: 1, RunType: types.EvalRunTypeBatch,
		Status: types.EvalRunStatusRunning, TotalCases: 3, CompletedCases: 2,
		CreatedAt: now, UpdatedAt: now,
	}
	completed := &types.AIEvalRun{
		ID: "run-done", TenantID: 1, RunType: types.EvalRunTypeBatch,
		Status: types.EvalRunStatusCompleted, TotalCases: 3, CompletedCases: 3,
		CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, repo.CreateRun(ctx, running))
	require.NoError(t, repo.CreateRun(ctx, completed))

	cancelled, err := repo.CancelRunIfActive(ctx, 1, running.ID, now.Add(time.Second))
	require.NoError(t, err)
	require.True(t, cancelled)
	gotRunning, err := repo.GetRun(ctx, 1, running.ID)
	require.NoError(t, err)
	require.Equal(t, types.EvalRunStatusCancelled, gotRunning.Status)
	require.Equal(t, 2, gotRunning.CompletedCases)

	cancelledDone, err := repo.CancelRunIfActive(ctx, 1, completed.ID, now.Add(time.Second))
	require.NoError(t, err)
	require.False(t, cancelledDone)
	gotDone, err := repo.GetRun(ctx, 1, completed.ID)
	require.NoError(t, err)
	require.Equal(t, types.EvalRunStatusCompleted, gotDone.Status)
	require.Equal(t, 3, gotDone.CompletedCases)

	// Partial updates on ai_eval_results must not clobber orthogonal fields.
	res := &types.AIEvalResult{
		ID: "res-partial", TenantID: 1, RunID: completed.ID, SeqNo: 1,
		Query: "q", ActualAnswer: "ans", Status: types.EvalRunStatusCompleted,
		JudgeStatus: types.EvalJudgeStatusNone, CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, repo.CreateResult(ctx, res))

	score := 4.5
	require.NoError(t, repo.UpdateResultHumanAnnotation(ctx, &types.AIEvalResult{
		ID: res.ID, TenantID: 1, HumanVerdict: types.EvalHumanVerdictPass,
		HumanScore: &score, HumanNote: "good", HumanReviewedBy: "u1",
		HumanReviewedAt: &now, UpdatedAt: now,
	}))
	require.NoError(t, repo.UpdateResultJudge(ctx, 1, res.ID, types.EvalJudgeStatusCompleted,
		&types.EvalJudgeResult{OverallScore: 4.0, Summary: "ok"}, now.Add(time.Second)))
	syncAt := now.Add(2 * time.Second)
	require.NoError(t, repo.UpdateResultLangfuseSyncedAt(ctx, 1, res.ID, syncAt))

	gotRes, err := repo.GetResult(ctx, 1, res.ID)
	require.NoError(t, err)
	require.Equal(t, types.EvalHumanVerdictPass, gotRes.HumanVerdict)
	require.NotNil(t, gotRes.HumanScore)
	require.Equal(t, 4.5, *gotRes.HumanScore)
	require.Equal(t, types.EvalJudgeStatusCompleted, gotRes.JudgeStatus)
	require.Equal(t, 4.0, gotRes.JudgeResult.OverallScore)
	require.NotNil(t, gotRes.LangfuseSyncedAt)
}

func TestAIEvaluationRepositoryMCPReplayQueries(t *testing.T) {
	ctx := context.Background()
	db := openEvalTestSQLite(t)
	require.NoError(t, db.Exec(`
		CREATE TABLE sessions (
			id TEXT PRIMARY KEY,
			tenant_id INTEGER NOT NULL,
			user_id TEXT NOT NULL DEFAULT '',
			owner_auth_source TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL DEFAULT '',
			title TEXT NOT NULL DEFAULT '',
			description TEXT NOT NULL DEFAULT '',
			created_at DATETIME,
			updated_at DATETIME,
			deleted_at DATETIME
		);
		CREATE TABLE mcp_endpoints (
			id TEXT PRIMARY KEY,
			tenant_id INTEGER NOT NULL,
			name TEXT NOT NULL DEFAULT '',
			default_agent_id TEXT NOT NULL DEFAULT '',
			deleted_at DATETIME
		);
		CREATE TABLE messages (
			id TEXT PRIMARY KEY,
			request_id TEXT NOT NULL DEFAULT '',
			session_id TEXT NOT NULL,
			role TEXT NOT NULL,
			content TEXT NOT NULL DEFAULT '',
			knowledge_references TEXT,
			agent_steps TEXT,
			mentioned_items TEXT,
			images TEXT,
			artifacts TEXT,
			used_memories TEXT,
			prompt_attachments TEXT,
			sandbox_checkpoint TEXT,
			context_checkpoint TEXT,
			is_completed INTEGER NOT NULL DEFAULT 1,
			run_state TEXT NOT NULL DEFAULT '',
			is_fallback INTEGER NOT NULL DEFAULT 0,
			agent_duration_ms INTEGER NOT NULL DEFAULT 0,
			knowledge_id TEXT NOT NULL DEFAULT '',
			agent_id TEXT NOT NULL DEFAULT '',
			model_id TEXT NOT NULL DEFAULT '',
			channel TEXT NOT NULL DEFAULT '',
			usage TEXT,
			created_at DATETIME,
			updated_at DATETIME,
			deleted_at DATETIME
		);
	`).Error)

	now := time.Now().UTC().Truncate(time.Second)
	ep1Owner := types.MCPEndpointPrincipal(1, "ep-1").StorageID()
	epDeletedOwner := types.MCPEndpointPrincipal(1, "ep-deleted").StorageID()
	otherTenantOwner := types.MCPEndpointPrincipal(2, "ep-9").StorageID()

	require.NoError(t, db.Exec(
		`INSERT INTO mcp_endpoints (id, tenant_id, name, default_agent_id) VALUES (?, ?, ?, ?)`,
		"ep-1", 1, "智能客服Ai", "agent-cs",
	).Error)
	for _, row := range []struct {
		id, userID, authSource, kind, title, desc string
		tenantID                                  uint64
		updatedAt                                 time.Time
	}{
		{"s-mcp-1", ep1Owner, types.AuthSourceMCPEndpoint, "", "退货怎么处理", "MCP endpoint 旧名字", 1, now.Add(2 * time.Minute)},
		{"s-mcp-2", epDeletedOwner, types.AuthSourceMCPEndpoint, "", "发票抬头", "MCP endpoint 已删端点", 1, now.Add(time.Minute)},
		{"s-web", "user-1", types.AuthSourceWeb, "", "普通网页对话", "", 1, now.Add(3 * time.Minute)},
		{"s-other", otherTenantOwner, types.AuthSourceMCPEndpoint, "", "租户2会话", "MCP endpoint 租户2", 2, now.Add(4 * time.Minute)},
	} {
		require.NoError(t, db.Exec(
			`INSERT INTO sessions (id, tenant_id, user_id, owner_auth_source, kind, title, description, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			row.id, row.tenantID, row.userID, row.authSource, row.kind, row.title, row.desc, now, row.updatedAt,
		).Error)
	}

	repo := NewAIEvaluationRepository(db)

	all, err := repo.ListReplayMCPSessions(ctx, 1, "", "", 10)
	require.NoError(t, err)
	require.Len(t, all, 2)
	require.Equal(t, "s-mcp-1", all[0].ID)
	require.Equal(t, "ep-1", all[0].MCPEndpointID)
	require.Equal(t, "智能客服Ai", all[0].MCPEndpointName)
	require.Equal(t, "s-mcp-2", all[1].ID)
	require.Equal(t, "已删端点", all[1].MCPEndpointName)

	byEp, err := repo.ListReplayMCPSessions(ctx, 1, "ep-1", "退货", 10)
	require.NoError(t, err)
	require.Len(t, byEp, 1)
	require.Equal(t, "s-mcp-1", byEp[0].ID)

	summary, err := repo.GetMCPEndpointSummary(ctx, 1, "ep-1")
	require.NoError(t, err)
	require.Equal(t, "智能客服Ai", summary.Name)
	require.Equal(t, "agent-cs", summary.DefaultAgentID)

	// Message read order and single message fetch.
	for i, m := range []struct {
		id, role, content string
		offset            time.Duration
	}{
		{"u1", "user", "Q1", 1 * time.Second},
		{"a1", "assistant", "A1", 2 * time.Second},
		{"u2", "user", "Q2", 3 * time.Second},
		{"a2", "assistant", "A2", 4 * time.Second},
	} {
		_ = i
		require.NoError(t, db.Exec(
			`INSERT INTO messages (id, session_id, role, content, channel, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			m.id, "s-mcp-1", m.role, m.content, "mcp", now.Add(m.offset), now.Add(m.offset),
		).Error)
	}
	msgs, err := repo.ListReplaySessionMessages(ctx, "s-mcp-1", 2)
	require.NoError(t, err)
	require.Len(t, msgs, 2)
	require.Equal(t, "u2", msgs[0].ID)
	require.Equal(t, "a2", msgs[1].ID)

	gotMsg, err := repo.GetReplaySessionMessage(ctx, "s-mcp-1", "a1")
	require.NoError(t, err)
	require.Equal(t, "A1", gotMsg.Content)
}

func TestAIEvaluationRepositoryAutoCaptureIndexesPermissionsAndPurge(t *testing.T) {
	ctx := context.Background()
	db := openEvalTestSQLite(t)
	repo := NewAIEvaluationRepository(db)

	now := time.Now()
	old := now.AddDate(0, 0, -100)

	webUser1 := &types.AIEvalRun{
		ID: "w1", TenantID: 1, RunType: types.EvalRunTypeWebChat,
		Name: "user1 web", SourceSessionID: "sess-1", CreatedBy: "u1",
		Status: types.EvalRunStatusCompleted, CreatedAt: old, UpdatedAt: now.Add(-2 * time.Minute),
	}
	webUser2 := &types.AIEvalRun{
		ID: "w2", TenantID: 1, RunType: types.EvalRunTypeWebChat,
		Name: "user2 web", SourceSessionID: "sess-2", CreatedBy: "u2",
		Status: types.EvalRunStatusCompleted, CreatedAt: old, UpdatedAt: old,
	}
	mcpOld := &types.AIEvalRun{
		ID: "m1", TenantID: 1, RunType: types.EvalRunTypeMCPCall,
		Name: "old mcp", SourceSessionID: "sess-mcp", CreatedBy: "mcp_endpoint:ep1",
		Status: types.EvalRunStatusCompleted, CreatedAt: old, UpdatedAt: old,
	}
	manualOld := &types.AIEvalRun{
		ID: "b1", TenantID: 1, RunType: types.EvalRunTypeBatch,
		Name: "old batch", CreatedBy: "u1",
		Status: types.EvalRunStatusCompleted, CreatedAt: old, UpdatedAt: old,
	}
	for _, r := range []*types.AIEvalRun{webUser1, webUser2, mcpOld, manualOld} {
		require.NoError(t, repo.CreateRun(ctx, r))
		require.NoError(t, repo.CreateResult(ctx, &types.AIEvalResult{
			ID: "res-" + r.ID, TenantID: 1, RunID: r.ID, SeqNo: 1, Query: "q",
			SourceSessionID: r.SourceSessionID, SourceMessageID: "msg-" + r.ID,
			Status: types.EvalRunStatusCompleted, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		}))
	}

	// Partial unique index must block duplicate (tenant_id, run_type, source_session_id).
	dup := &types.AIEvalRun{
		ID: "w1-dup", TenantID: 1, RunType: types.EvalRunTypeWebChat,
		SourceSessionID: "sess-1", Status: types.EvalRunStatusCompleted,
		CreatedAt: now, UpdatedAt: now,
	}
	require.Error(t, repo.CreateRun(ctx, dup))

	found, err := repo.FindAutoCaptureRunBySession(ctx, 1, types.EvalRunTypeWebChat, "sess-1")
	require.NoError(t, err)
	require.Equal(t, "w1", found.ID)

	nextSeq, err := repo.NextResultSeqNo(ctx, 1, "w1")
	require.NoError(t, err)
	require.Equal(t, 2, nextSeq)

	exists, err := repo.ExistsResultBySourceMessage(ctx, 1, "w1", "msg-w1")
	require.NoError(t, err)
	require.True(t, exists)
	existsMissing, err := repo.ExistsResultBySourceMessage(ctx, 1, "w1", "msg-other")
	require.NoError(t, err)
	require.False(t, existsMissing)

	// Admin sees all 4 runs ordered by updated_at DESC (w1 first).
	allRuns, totalAll, err := repo.ListRuns(ctx, 1, interfaces.AIEvalRunListQuery{IncludeAllAutoCapture: true})
	require.NoError(t, err)
	require.Equal(t, int64(4), totalAll)
	require.Equal(t, "w1", allRuns[0].ID)

	// Non-admin u1 sees only own web_chat (w1) and manual batch (b1).
	u1Runs, totalU1, err := repo.ListRuns(ctx, 1, interfaces.AIEvalRunListQuery{
		IncludeAllAutoCapture: false,
		ViewerUserID:          "u1",
	})
	require.NoError(t, err)
	require.Equal(t, int64(2), totalU1)
	require.ElementsMatch(t, []string{"w1", "b1"}, []string{u1Runs[0].ID, u1Runs[1].ID})

	// Purge removes only expired auto-capture runs (w2, m1), leaving active w1 and old manual b1.
	deleted, err := repo.PurgeExpiredAutoCaptureRuns(ctx, now.AddDate(0, 0, -90), 50)
	require.NoError(t, err)
	require.Equal(t, int64(2), deleted)

	remaining, totalRem, err := repo.ListRuns(ctx, 1, interfaces.AIEvalRunListQuery{IncludeAllAutoCapture: true})
	require.NoError(t, err)
	require.Equal(t, int64(2), totalRem)
	require.ElementsMatch(t, []string{"w1", "b1"}, []string{remaining[0].ID, remaining[1].ID})
}

func TestAIEvaluationRepositoryListRunsKeywordSearchScopedByType(t *testing.T) {
	ctx := context.Background()
	db := openEvalTestSQLite(t)
	repo := NewAIEvaluationRepository(db)

	now := time.Now()
	runs := []*types.AIEvalRun{
		{
			ID: "web-1", TenantID: 1, RunType: types.EvalRunTypeWebChat,
			Name: "Web 会话：差旅报销咨询", SourceSessionID: "s-web-1", CreatedBy: "u1",
			Status: types.EvalRunStatusCompleted, CreatedAt: now, UpdatedAt: now.Add(3 * time.Minute),
		},
		{
			ID: "web-2", TenantID: 1, RunType: types.EvalRunTypeWebChat,
			Name: "Web 会话：年假制度", SourceSessionID: "s-web-2", CreatedBy: "u1",
			Status: types.EvalRunStatusCompleted, CreatedAt: now, UpdatedAt: now.Add(2 * time.Minute),
		},
		{
			ID: "batch-1", TenantID: 1, RunType: types.EvalRunTypeBatch,
			Name: "差旅报销回归集", CreatedBy: "u1",
			Status: types.EvalRunStatusCompleted, CreatedAt: now, UpdatedAt: now.Add(time.Minute),
		},
	}
	for _, r := range runs {
		require.NoError(t, repo.CreateRun(ctx, r))
	}
	require.NoError(t, repo.CreateResult(ctx, &types.AIEvalResult{
		ID: "res-web-1", TenantID: 1, RunID: "web-1", SeqNo: 1,
		Query: "差旅报销标准是多少", Status: types.EvalRunStatusCompleted, CreatedAt: now, UpdatedAt: now,
	}))
	require.NoError(t, repo.CreateResult(ctx, &types.AIEvalResult{
		ID: "res-web-2", TenantID: 1, RunID: "web-2", SeqNo: 1,
		Query: "司龄满五年有几天年假，顺便问下发票抬头", Status: types.EvalRunStatusCompleted, CreatedAt: now, UpdatedAt: now,
	}))

	// Searching inside web_chat by run name matches only web-1, not batch-1.
	got, total, err := repo.ListRuns(ctx, 1, interfaces.AIEvalRunListQuery{
		RunType:               types.EvalRunTypeWebChat,
		Keyword:               "差旅报销",
		IncludeAllAutoCapture: true,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Len(t, got, 1)
	require.Equal(t, "web-1", got[0].ID)

	// Searching inside web_chat also matches child result query text even if not in run name.
	gotByQuery, totalByQuery, err := repo.ListRuns(ctx, 1, interfaces.AIEvalRunListQuery{
		RunType:               types.EvalRunTypeWebChat,
		Keyword:               "发票抬头",
		IncludeAllAutoCapture: true,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), totalByQuery)
	require.Len(t, gotByQuery, 1)
	require.Equal(t, "web-2", gotByQuery[0].ID)

	// Searching across all types matches both web-1 and batch-1 with pagination.
	page1, totalAll, err := repo.ListRuns(ctx, 1, interfaces.AIEvalRunListQuery{
		Keyword:               "差旅报销",
		Limit:                 1,
		Offset:                0,
		IncludeAllAutoCapture: true,
	})
	require.NoError(t, err)
	require.Equal(t, int64(2), totalAll)
	require.Len(t, page1, 1)
	require.Equal(t, "web-1", page1[0].ID)
}
