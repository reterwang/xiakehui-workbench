package langfuse

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestTraceRecorderCapturesHierarchyWhenManagerNilOrDisabled(t *testing.T) {
	var (
		mu     sync.Mutex
		events []RecordedSpan
	)
	rec := NewTraceRecorder(func(s RecordedSpan) {
		mu.Lock()
		events = append(events, s)
		mu.Unlock()
	})
	ctx := WithTraceRecorder(context.Background(), rec)

	var nilMgr *Manager
	rootCtx, tr := nilMgr.StartTrace(ctx, TraceOptions{
		Name:     "ai-eval.run",
		Input:    map[string]interface{}{"query": "如何报销"},
		Metadata: map[string]interface{}{"mode": "smart-reasoning"},
	})
	require.NotEmpty(t, tr.ID)

	// Verify CloneContext preserves recorder and parent span hierarchy.
	clonedCtx := logger.CloneContext(rootCtx)
	spanCtx, sp := nilMgr.StartSpan(clonedCtx, SpanOptions{
		Name:  "tool.search_knowledge",
		Input: map[string]interface{}{"query": "报销"},
	})
	genCtx, gen := nilMgr.StartGeneration(spanCtx, GenerationOptions{
		Name:  "chat",
		Model: "deepseek-v4-flash",
		Input: []string{"hi"},
	})
	_ = genCtx
	time.Sleep(2 * time.Millisecond)
	gen.MarkCompletionStart(time.Now())
	gen.Finish("报销流程...", &TokenUsage{Input: 100, Output: 40, Total: 140}, nil)
	sp.Finish(map[string]interface{}{"hits": 3}, map[string]interface{}{"ok": true}, errors.New("partial warning"))
	tr.Finish("最终回答", map[string]interface{}{"status": "completed"})
	rec.Close()

	// CloneContextWithoutTrace must strip recorder and parent span ID.
	stripped := logger.CloneContextWithoutTrace(spanCtx)
	require.Nil(t, RecorderFromContext(stripped))
	require.Empty(t, parentSpanIDFromContext(stripped))

	spans := rec.Spans()
	require.Len(t, spans, 3)
	require.Equal(t, tr.ID, spans[0].TraceID)
	require.Equal(t, "trace", spans[0].ObsType)
	require.Equal(t, spans[0].SpanID, spans[1].ParentSpanID)
	require.Equal(t, "span", spans[1].ObsType)
	require.Equal(t, "partial warning", spans[1].Error)
	require.Equal(t, spans[1].SpanID, spans[2].ParentSpanID)
	require.Equal(t, "generation", spans[2].ObsType)
	require.Equal(t, "deepseek-v4-flash", spans[2].Model)
	require.NotNil(t, spans[2].Usage)
	require.Equal(t, 140, spans[2].Usage.Total)
	require.GreaterOrEqual(t, spans[2].TTFTMs, int64(0))
	mu.Lock()
	gotEvents := len(events)
	mu.Unlock()
	require.GreaterOrEqual(t, gotEvents, 6)
}

func TestTraceRecorderNonBlockingOnSlowConsumer(t *testing.T) {
	blockCh := make(chan struct{})
	rec := NewTraceRecorder(func(_ RecordedSpan) {
		<-blockCh
	})
	ctx := WithTraceRecorder(context.Background(), rec)
	var mgr *Manager
	start := time.Now()
	for i := 0; i < DefaultRecorderEventBufferSize+20; i++ {
		_, sp := mgr.StartSpan(ctx, SpanOptions{Name: "fast"})
		sp.Finish("ok", nil, nil)
	}
	elapsed := time.Since(start)
	close(blockCh)
	rec.Close()

	require.Less(t, elapsed, 2*time.Second, "slow onEvent consumer must not block caller")
	require.Greater(t, rec.DroppedEvents(), int64(0))
}

func TestTraceRecorderMaxSpansObservabilityAndUTF8Truncation(t *testing.T) {
	rec := NewTraceRecorder()
	rec.maxSpans = 2
	rec.maxFieldBytes = 20 // cuts mid-rune inside multi-byte Chinese JSON string
	ctx := WithTraceRecorder(context.Background(), rec)

	var mgr *Manager
	rootCtx, tr := mgr.StartTrace(ctx, TraceOptions{Name: "root"})
	for i := 0; i < 3; i++ {
		_, sp := mgr.StartSpan(rootCtx, SpanOptions{
			Name:  "utf8-span",
			Input: "中文多字节截断测试内容确保不出现乱码字符",
		})
		sp.Finish("输出中文多字节截断测试内容", nil, nil)
	}
	tr.Finish("done", nil)

	require.Len(t, rec.Spans(), 2)
	require.Equal(t, int64(2), rec.DroppedSpans())
	inMap, ok := rec.Spans()[1].Input.(map[string]interface{})
	require.True(t, ok)
	preview, _ := inMap["preview"].(string)
	require.True(t, utf8.ValidString(preview), "truncated preview must remain valid UTF-8")
	require.NotContains(t, preview, "\uFFFD")
}

func TestSanitizeTraceQuery(t *testing.T) {
	raw := "联系 alice@example.com 或 13812345678，携带 Bearer abc.def.ghi 和 sk-1234567890abcdef\n第二行"
	got := SanitizeTraceQuery(raw, 200)
	require.NotContains(t, got, "alice@example.com")
	require.NotContains(t, got, "13812345678")
	require.NotContains(t, got, "abc.def.ghi")
	require.NotContains(t, got, "sk-1234567890abcdef")
	require.NotContains(t, got, "\n")
	require.Contains(t, got, "138****5678")
	require.Contains(t, got, "[EMAIL]")
	require.Contains(t, got, "[REDACTED]")
	require.LessOrEqual(t, len([]rune(SanitizeTraceQuery(strings.Repeat("测", 300), 50))), 53)
}

func TestTraceRecorderTruncatesOversizedFields(t *testing.T) {
	rec := NewTraceRecorder()
	rec.maxFieldBytes = 128
	ctx := WithTraceRecorder(context.Background(), rec)

	var mgr *Manager
	_, tr := mgr.StartTrace(ctx, TraceOptions{
		Name:  "big",
		Input: strings.Repeat("A", 500),
	})
	tr.Finish(strings.Repeat("B", 500), nil)

	spans := rec.Spans()
	require.Len(t, spans, 1)
	require.True(t, spans[0].Truncated)
	inMap, ok := spans[0].Input.(map[string]interface{})
	require.True(t, ok)
	require.Equal(t, true, inMap["_truncated"])
}

func TestCreateScoreAndTraceURL(t *testing.T) {
	var gotAuth string
	var gotPath string
	var gotBody ScoreRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// Verify disabled behavior first:
	disabled := &Manager{cfg: Config{Enabled: false}}
	require.False(t, disabled.Status().Enabled)
	require.Empty(t, disabled.TraceURL("abc"))
	require.NoError(t, disabled.CreateScore(
		context.Background(),
		ScoreRequest{TraceID: "abc", Name: "score", Value: 4},
	))

	// Verify HTTP payload builder directly against enabled config via Init with testExporter.
	enabledMgr, err := Init(Config{
		Enabled:        true,
		Host:           srv.URL,
		PublicKey:      "pk-test",
		SecretKey:      "sk-test",
		RequestTimeout: 5 * time.Second,
		testExporter:   tracetest.NewInMemoryExporter(),
	})
	require.NoError(t, err)
	defer func() { _ = enabledMgr.Shutdown(context.Background()) }()
	require.True(t, enabledMgr.Status().Enabled)
	require.Equal(t, srv.URL+"/trace/trace-123", enabledMgr.TraceURL("trace-123"))

	err = enabledMgr.CreateScore(context.Background(), ScoreRequest{
		TraceID: "trace-123",
		Name:    "ai_eval.overall",
		Value:   4.5,
		Comment: "召回完整，回答准确",
	})
	require.NoError(t, err)
	require.Equal(t, "/api/public/scores", gotPath)
	require.Equal(t, "Basic "+base64.StdEncoding.EncodeToString([]byte("pk-test:sk-test")), gotAuth)
	require.Equal(t, "trace-123", gotBody.TraceID)
	require.Equal(t, "ai_eval.overall", gotBody.Name)
	require.Equal(t, "NUMERIC", gotBody.DataType)
	require.Equal(t, 4.5, gotBody.Value)

	// Verify 0 numeric score is preserved (not dropped by omitempty) and CATEGORICAL sends string in "value".
	var rawPayload map[string]interface{}
	rawSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawPayload = nil
		require.NoError(t, json.NewDecoder(r.Body).Decode(&rawPayload))
		w.WriteHeader(http.StatusOK)
	}))
	defer rawSrv.Close()

	mgr2, err := Init(Config{
		Enabled:        true,
		Host:           rawSrv.URL,
		PublicKey:      "pk-test",
		SecretKey:      "sk-test",
		RequestTimeout: 5 * time.Second,
		testExporter:   tracetest.NewInMemoryExporter(),
	})
	require.NoError(t, err)
	defer func() { _ = mgr2.Shutdown(context.Background()) }()

	require.NoError(t, mgr2.CreateScore(context.Background(), ScoreRequest{
		TraceID: "trace-zero",
		Name:    "ai_eval.zero",
		Value:   0,
	}))
	v, ok := rawPayload["value"]
	require.True(t, ok, "numeric value 0 must be present in JSON payload")
	require.Equal(t, float64(0), v)

	require.NoError(t, mgr2.CreateScore(context.Background(), ScoreRequest{
		TraceID:     "trace-cat",
		Name:        "ai_eval.human_verdict",
		DataType:    "CATEGORICAL",
		StringValue: "pass",
	}))
	require.Equal(t, "pass", rawPayload["value"])

	// ShouldObserve returns true when TraceRecorder is attached even if manager is disabled/nil.
	require.False(t, disabled.ShouldObserve(context.Background()))
	require.True(t, disabled.ShouldObserve(WithTraceRecorder(context.Background(), NewTraceRecorder())))
}

func TestAttachRecorderAndSanitizeForTracing(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	mgr, err := Init(Config{
		Enabled:        true,
		Host:           "http://localhost:3000",
		PublicKey:      "pk",
		SecretKey:      "sk",
		RequestTimeout: time.Second,
		testExporter:   exporter,
	})
	require.NoError(t, err)
	defer func() { _ = mgr.Shutdown(context.Background()) }()

	// Case 1: existing live trace from middleware is reused without creating a duplicate OTel root trace.
	baseCtx, middlewareTrace := mgr.StartTrace(context.Background(), TraceOptions{Name: "http.middleware"})
	rec := NewTraceRecorder()
	attachedCtx, traceID, finishRoot := mgr.AttachRecorder(baseCtx, rec, TraceOptions{Name: "web.turn"})
	require.Equal(t, middlewareTrace.ID, traceID)

	_, childSpan := mgr.StartSpan(attachedCtx, SpanOptions{Name: "retrieve"})
	childSpan.Finish(map[string]interface{}{"count": 2}, nil, nil)
	finishRoot("answer", map[string]interface{}{"status": "completed"})
	middlewareTrace.Finish(map[string]interface{}{"status": 200}, nil)
	rec.Close()

	spans := rec.Spans()
	require.Len(t, spans, 2)
	require.Equal(t, middlewareTrace.ID, spans[0].TraceID)
	require.Equal(t, middlewareTrace.ID, spans[1].TraceID)
	require.Equal(t, spans[0].SpanID, spans[1].ParentSpanID)

	// Case 2: no existing trace starts a fresh trace and finishes it via callback.
	rec2 := NewTraceRecorder()
	_, traceID2, finish2 := mgr.AttachRecorder(context.Background(), rec2, TraceOptions{Name: "fresh.turn"})
	require.NotEmpty(t, traceID2)
	finish2("ok", nil)
	rec2.Close()
	require.Len(t, rec2.Spans(), 1)
	require.Equal(t, traceID2, rec2.Spans()[0].TraceID)

	// Case 3: SanitizeForTracing strips inline base64 image payloads.
	sanitized := SanitizeForTracing(map[string]interface{}{
		"question": "describe",
		"images": []interface{}{
			map[string]interface{}{"data_uri": "data:image/png;base64," + string(make([]byte, 600))},
		},
	}).(map[string]interface{})
	require.Equal(t, "describe", sanitized["question"])
	imgs := sanitized["images"].([]interface{})
	img := imgs[0].(map[string]interface{})
	require.Contains(t, img["data_uri"].(string), "image payload omitted")
}

func TestProjectIDExplicitConfig(t *testing.T) {
	var discoveryHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/public/projects" {
			discoveryHits.Add(1)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	mgr, err := Init(Config{
		Enabled:        true,
		Host:           srv.URL + "/",
		PublicKey:      "pk-test",
		SecretKey:      "sk-test",
		ProjectID:      "  proj-explicit  ",
		FlushInterval:  time.Hour,
		RequestTimeout: time.Second,
	})
	require.NoError(t, err)
	defer func() { _ = mgr.Shutdown(context.Background()) }()

	require.Equal(t, srv.URL+"/project/proj-explicit", mgr.Status().UIBaseURL)
	require.Equal(t, srv.URL+"/project/proj-explicit/traces/trace-123", mgr.TraceURL("  trace-123  "))
	require.Equal(t, srv.URL+"/project/proj-explicit/traces/trace%2Fwith%20space", mgr.TraceURL("trace/with space"))
	time.Sleep(30 * time.Millisecond)
	require.Zero(t, discoveryHits.Load(), "explicit ProjectID must not trigger /api/public/projects")
}

func TestProjectIDAutoDiscovery(t *testing.T) {
	var (
		hits      atomic.Int32
		gotMethod atomic.Value
		gotPath   atomic.Value
		gotAuth   atomic.Value
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/public/projects" {
			hits.Add(1)
			gotMethod.Store(r.Method)
			gotPath.Store(r.URL.Path)
			gotAuth.Store(r.Header.Get("Authorization"))
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"cmy9y39fj00e9nu07s72vxhb0","name":"侠客汇工作台","organization":{"id":"org-1","name":"侠客汇AI评测"},"metadata":{}}]}`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	mgr, err := Init(Config{
		Enabled:        true,
		Host:           srv.URL + "/",
		PublicKey:      "pk-test",
		SecretKey:      "sk-test",
		FlushInterval:  time.Hour,
		RequestTimeout: 2 * time.Second,
	})
	require.NoError(t, err)
	defer func() { _ = mgr.Shutdown(context.Background()) }()

	wantTraceURL := srv.URL + "/project/cmy9y39fj00e9nu07s72vxhb0/traces/trace-abc"
	wantUIBaseURL := srv.URL + "/project/cmy9y39fj00e9nu07s72vxhb0"
	require.Eventually(t, func() bool {
		return mgr.TraceURL("trace-abc") == wantTraceURL
	}, 2*time.Second, 10*time.Millisecond)

	require.Equal(t, http.MethodGet, gotMethod.Load())
	require.Equal(t, "/api/public/projects", gotPath.Load())
	require.Equal(t, "Basic "+base64.StdEncoding.EncodeToString([]byte("pk-test:sk-test")), gotAuth.Load())
	require.Equal(t, wantUIBaseURL, mgr.Status().UIBaseURL)

	// Repeated reads should reuse the cached project ID without extra HTTP calls.
	for i := 0; i < 5; i++ {
		require.Equal(t, wantUIBaseURL, mgr.Status().UIBaseURL)
		require.Equal(t, wantTraceURL, mgr.TraceURL("trace-abc"))
	}
	require.Equal(t, int32(1), hits.Load())
}

func TestProjectIDFallbackAndLazyRetry(t *testing.T) {
	t.Run("non-200 falls back and retries after cooldown", func(t *testing.T) {
		var (
			hits    atomic.Int32
			recover atomic.Bool
		)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/public/projects" {
				hits.Add(1)
				if !recover.Load() {
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = w.Write([]byte("upstream error"))
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"data":[{"id":"proj-recovered"}]}`))
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		mgr, err := Init(Config{
			Enabled:        true,
			Host:           srv.URL,
			PublicKey:      "pk-test",
			SecretKey:      "sk-test",
			FlushInterval:  time.Hour,
			RequestTimeout: 2 * time.Second,
		})
		require.NoError(t, err)
		defer func() { _ = mgr.Shutdown(context.Background()) }()

		require.Eventually(t, func() bool {
			mgr.projectMu.RLock()
			done := !mgr.projectFetchInFlight && !mgr.projectLastAttempt.IsZero()
			mgr.projectMu.RUnlock()
			return hits.Load() == 1 && done
		}, 2*time.Second, 10*time.Millisecond)

		require.Equal(t, srv.URL, mgr.Status().UIBaseURL)
		require.Equal(t, srv.URL+"/trace/t1", mgr.TraceURL("t1"))
		// Within cooldown window, repeated calls must not re-hit the endpoint.
		for i := 0; i < 3; i++ {
			require.Equal(t, srv.URL, mgr.Status().UIBaseURL)
			require.Equal(t, srv.URL+"/trace/t1", mgr.TraceURL("t1"))
		}
		require.Equal(t, int32(1), hits.Load())

		recover.Store(true)
		mgr.projectMu.Lock()
		mgr.projectRetryCooldown = 15 * time.Millisecond
		mgr.projectMu.Unlock()
		time.Sleep(25 * time.Millisecond)

		// First call after cooldown triggers async retry while falling back immediately.
		require.Equal(t, srv.URL+"/trace/t1", mgr.TraceURL("t1"))
		require.Eventually(t, func() bool {
			return mgr.TraceURL("t1") == srv.URL+"/project/proj-recovered/traces/t1"
		}, 2*time.Second, 10*time.Millisecond)
		require.Equal(t, srv.URL+"/project/proj-recovered", mgr.Status().UIBaseURL)
		require.Equal(t, int32(2), hits.Load())
	})

	t.Run("empty projects list falls back cleanly", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/public/projects" {
				hits.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"data":[]}`))
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		mgr, err := Init(Config{
			Enabled:        true,
			Host:           srv.URL,
			PublicKey:      "pk-test",
			SecretKey:      "sk-test",
			FlushInterval:  time.Hour,
			RequestTimeout: 2 * time.Second,
		})
		require.NoError(t, err)
		defer func() { _ = mgr.Shutdown(context.Background()) }()

		require.Eventually(t, func() bool {
			mgr.projectMu.RLock()
			done := !mgr.projectFetchInFlight && !mgr.projectLastAttempt.IsZero()
			mgr.projectMu.RUnlock()
			return hits.Load() == 1 && done
		}, 2*time.Second, 10*time.Millisecond)

		require.Equal(t, srv.URL, mgr.Status().UIBaseURL)
		require.Equal(t, srv.URL+"/trace/t2", mgr.TraceURL("t2"))
	})

	t.Run("slow server does not block Init or URL helpers", func(t *testing.T) {
		reqStarted := make(chan struct{})
		release := make(chan struct{})
		var closeOnce sync.Once
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/public/projects" {
				closeOnce.Do(func() { close(reqStarted) })
				select {
				case <-release:
				case <-r.Context().Done():
				}
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()
		defer close(release)

		start := time.Now()
		mgr, err := Init(Config{
			Enabled:        true,
			Host:           srv.URL,
			PublicKey:      "pk-test",
			SecretKey:      "sk-test",
			FlushInterval:  time.Hour,
			RequestTimeout: 2 * time.Second,
		})
		require.NoError(t, err)
		require.Equal(t, srv.URL, mgr.Status().UIBaseURL)
		require.Equal(t, srv.URL+"/trace/t3", mgr.TraceURL("t3"))
		require.Less(t, time.Since(start), 200*time.Millisecond)

		select {
		case <-reqStarted:
		case <-time.After(time.Second):
			t.Fatal("expected async project discovery request to start")
		}

		shutdownStart := time.Now()
		require.NoError(t, mgr.Shutdown(context.Background()))
		require.Less(t, time.Since(shutdownStart), 500*time.Millisecond)
	})

	t.Run("unreachable host falls back without error", func(t *testing.T) {
		closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		deadURL := closedSrv.URL
		closedSrv.Close()

		start := time.Now()
		mgr, err := Init(Config{
			Enabled:        true,
			Host:           deadURL,
			PublicKey:      "pk-test",
			SecretKey:      "sk-test",
			FlushInterval:  time.Hour,
			RequestTimeout: 500 * time.Millisecond,
		})
		require.NoError(t, err)
		defer func() { _ = mgr.Shutdown(context.Background()) }()

		require.Equal(t, deadURL, mgr.Status().UIBaseURL)
		require.Equal(t, deadURL+"/trace/t-dead", mgr.TraceURL("t-dead"))
		require.Less(t, time.Since(start), 200*time.Millisecond)
	})
}

func TestProjectIDSkippedInTestExporterMode(t *testing.T) {
	var discoveryHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/public/projects" {
			discoveryHits.Add(1)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	mgr, err := Init(Config{
		Enabled:        true,
		Host:           srv.URL,
		PublicKey:      "pk-test",
		SecretKey:      "sk-test",
		RequestTimeout: time.Second,
		testExporter:   tracetest.NewInMemoryExporter(),
	})
	require.NoError(t, err)
	defer func() { _ = mgr.Shutdown(context.Background()) }()

	require.Equal(t, srv.URL, mgr.Status().UIBaseURL)
	require.Equal(t, srv.URL+"/trace/t4", mgr.TraceURL("t4"))
	time.Sleep(30 * time.Millisecond)
	require.Zero(t, discoveryHits.Load(), "testExporter mode must not call /api/public/projects")
}
