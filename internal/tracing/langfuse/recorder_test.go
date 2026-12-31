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
