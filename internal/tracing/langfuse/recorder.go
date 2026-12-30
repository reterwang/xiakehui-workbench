package langfuse

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

const (
	// DefaultMaxRecordedSpans caps the number of spans retained for a single evaluation run.
	DefaultMaxRecordedSpans = 500
	// DefaultMaxRecordedFieldBytes caps serialized JSON size of each span input/output/metadata field.
	DefaultMaxRecordedFieldBytes = 64 * 1024
	// DefaultRecorderEventBufferSize bounds asynchronous onEvent fan-out so slow
	// consumers cannot stall the hot execution path.
	DefaultRecorderEventBufferSize = 64
)

var hexIDFallbackSeq atomic.Uint64

// RecordedSpan captures a single trace, span, or model generation in memory for
// AI evaluation visualization and step-level analysis.
type RecordedSpan struct {
	SpanID          string                 `json:"span_id"`
	ParentSpanID    string                 `json:"parent_span_id,omitempty"`
	TraceID         string                 `json:"trace_id"`
	Name            string                 `json:"name"`
	ObsType         string                 `json:"obs_type"` // "trace" | "span" | "generation"
	Model           string                 `json:"model,omitempty"`
	StartTime       time.Time              `json:"start_time"`
	EndTime         time.Time              `json:"end_time,omitempty"`
	DurationMs      int64                  `json:"duration_ms"`
	TTFTMs          int64                  `json:"ttft_ms,omitempty"`
	Input           interface{}            `json:"input,omitempty"`
	Output          interface{}            `json:"output,omitempty"`
	Metadata        map[string]interface{} `json:"metadata,omitempty"`
	ModelParameters map[string]interface{} `json:"model_parameters,omitempty"`
	Usage           *TokenUsage            `json:"usage,omitempty"`
	Error           string                 `json:"error,omitempty"`
	Truncated       bool                   `json:"truncated,omitempty"`
}

// TraceRecorder collects spans emitted during an evaluation run via context
// propagation without requiring Langfuse to be enabled.
type TraceRecorder struct {
	mu             sync.Mutex
	traceID        string
	spans          []RecordedSpan
	indexByID      map[string]int
	maxSpans       int
	maxFieldBytes  int
	eventCh        chan RecordedSpan
	eventDone      chan struct{}
	closeOnce      sync.Once
	closed         bool
	droppedEvents  atomic.Int64
	droppedSpans   atomic.Int64
	loggedSpanDrop bool
}

// NewTraceRecorder creates a thread-safe recorder with bounded memory usage.
func NewTraceRecorder(onEvent ...func(RecordedSpan)) *TraceRecorder {
	r := &TraceRecorder{
		indexByID:     make(map[string]int),
		maxSpans:      DefaultMaxRecordedSpans,
		maxFieldBytes: DefaultMaxRecordedFieldBytes,
	}
	if len(onEvent) > 0 && onEvent[0] != nil {
		cb := onEvent[0]
		r.eventCh = make(chan RecordedSpan, DefaultRecorderEventBufferSize)
		r.eventDone = make(chan struct{})
		go func() {
			defer close(r.eventDone)
			for span := range r.eventCh {
				cb(span)
			}
		}()
	}
	return r
}

// Close flushes queued asynchronous span callbacks and stops the dispatcher goroutine.
// Safe to call multiple times or on a nil recorder.
func (r *TraceRecorder) Close() {
	if r == nil {
		return
	}
	r.closeOnce.Do(func() {
		r.mu.Lock()
		r.closed = true
		ch := r.eventCh
		r.mu.Unlock()
		if ch != nil {
			close(ch)
			<-r.eventDone
		}
	})
}

// DroppedSpans returns the number of spans dropped after hitting maxSpans.
func (r *TraceRecorder) DroppedSpans() int64 {
	if r == nil {
		return 0
	}
	return r.droppedSpans.Load()
}

// DroppedEvents returns the number of onEvent callbacks dropped due to a full buffer.
func (r *TraceRecorder) DroppedEvents() int64 {
	if r == nil {
		return 0
	}
	return r.droppedEvents.Load()
}

// WithTraceRecorder attaches recorder to ctx so downstream spans/generations are captured.
func WithTraceRecorder(ctx context.Context, recorder *TraceRecorder) context.Context {
	if ctx == nil || recorder == nil {
		return ctx
	}
	return context.WithValue(ctx, types.LangfuseTraceRecorderContextKey, recorder)
}

// ShouldObserve reports whether ctx should emit observations — either
// Langfuse OTLP export is enabled or an in-process TraceRecorder is attached.
func (m *Manager) ShouldObserve(ctx context.Context) bool {
	return m.Enabled() || RecorderFromContext(ctx) != nil
}

// RecorderFromContext returns the active TraceRecorder carried by ctx, if any.
func RecorderFromContext(ctx context.Context) *TraceRecorder {
	if ctx == nil {
		return nil
	}
	r, _ := ctx.Value(types.LangfuseTraceRecorderContextKey).(*TraceRecorder)
	return r
}

func withParentSpanID(ctx context.Context, spanID string) context.Context {
	if ctx == nil || spanID == "" {
		return ctx
	}
	return context.WithValue(ctx, types.LangfuseTraceParentSpanContextKey, spanID)
}

func parentSpanIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(types.LangfuseTraceParentSpanContextKey).(string)
	return id
}

// TraceID returns the trace ID associated with this recording session.
func (r *TraceRecorder) TraceID() string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.traceID
}

// SetTraceID sets the trace ID if one has not already been recorded.
func (r *TraceRecorder) SetTraceID(id string) {
	if r == nil || id == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.traceID == "" {
		r.traceID = id
	}
}

// Spans returns a snapshot copy of all recorded spans in start order.
func (r *TraceRecorder) Spans() []RecordedSpan {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]RecordedSpan, len(r.spans))
	copy(out, r.spans)
	return out
}

func (r *TraceRecorder) start(span RecordedSpan) bool {
	if r == nil {
		return false
	}
	var (
		shouldLogDrop bool
		maxSpans      int
		traceID       string
	)
	r.mu.Lock()
	if span.TraceID == "" {
		if r.traceID == "" {
			r.traceID = newHexID(16)
		}
		span.TraceID = r.traceID
	} else if r.traceID == "" {
		r.traceID = span.TraceID
	}
	if span.SpanID == "" {
		span.SpanID = newHexID(8)
	}
	if len(r.spans) >= r.maxSpans {
		r.droppedSpans.Add(1)
		if !r.loggedSpanDrop {
			r.loggedSpanDrop = true
			shouldLogDrop = true
			maxSpans = r.maxSpans
			traceID = r.traceID
		}
		r.mu.Unlock()
		if shouldLogDrop {
			logger.Warnf(
				context.Background(),
				"[Langfuse] TraceRecorder reached maxSpans=%d for trace=%s; dropping subsequent spans",
				maxSpans, traceID,
			)
		}
		return false
	}
	var truncIn, truncMeta, truncParams bool
	span.Input, truncIn = clipRecordedValue(span.Input, r.maxFieldBytes)
	span.Metadata, truncMeta = clipRecordedMap(span.Metadata, r.maxFieldBytes)
	span.ModelParameters, truncParams = clipRecordedMap(span.ModelParameters, r.maxFieldBytes)
	span.Truncated = span.Truncated || truncIn || truncMeta || truncParams

	idx := len(r.spans)
	r.spans = append(r.spans, span)
	r.indexByID[span.SpanID] = idx
	r.enqueueEventLocked(span)
	r.mu.Unlock()
	return true
}

func (r *TraceRecorder) enqueueEventLocked(span RecordedSpan) {
	if r.closed || r.eventCh == nil {
		return
	}
	select {
	case r.eventCh <- span:
	default:
		r.droppedEvents.Add(1)
	}
}

func (r *TraceRecorder) markTTFT(spanID string, t time.Time) {
	if r == nil || spanID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	idx, ok := r.indexByID[spanID]
	if !ok {
		return
	}
	span := &r.spans[idx]
	if span.TTFTMs == 0 && !span.StartTime.IsZero() && !t.Before(span.StartTime) {
		span.TTFTMs = t.Sub(span.StartTime).Milliseconds()
	}
}

func (r *TraceRecorder) finish(
	spanID string,
	output interface{},
	finishMeta map[string]interface{},
	usage *TokenUsage,
	err error,
) {
	if r == nil || spanID == "" {
		return
	}
	r.mu.Lock()
	idx, ok := r.indexByID[spanID]
	if !ok {
		r.mu.Unlock()
		return
	}
	span := &r.spans[idx]
	end := time.Now()
	span.EndTime = end
	if !span.StartTime.IsZero() && !end.Before(span.StartTime) {
		span.DurationMs = end.Sub(span.StartTime).Milliseconds()
	}
	if output != nil {
		var truncOut bool
		span.Output, truncOut = clipRecordedValue(output, r.maxFieldBytes)
		span.Truncated = span.Truncated || truncOut
	}
	if len(finishMeta) > 0 {
		merged := mergeMetadata(span.Metadata, finishMeta)
		var truncMeta bool
		span.Metadata, truncMeta = clipRecordedMap(merged, r.maxFieldBytes)
		span.Truncated = span.Truncated || truncMeta
	}
	if usage != nil {
		cp := *usage
		span.Usage = &cp
	}
	if err != nil {
		span.Error = err.Error()
	}
	r.enqueueEventLocked(*span)
	r.mu.Unlock()
}

func newHexID(numBytes int) string {
	if numBytes <= 0 {
		return ""
	}
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		// High-entropy fallback using SHA-256 over monotonic counter, nanosecond timestamp,
		// and a fresh crypto/rand attempt so arbitrary numBytes never panic or share prefixes.
		var seed [24]byte
		binary.LittleEndian.PutUint64(seed[0:8], uint64(time.Now().UnixNano()))
		binary.LittleEndian.PutUint64(seed[8:16], hexIDFallbackSeq.Add(1))
		_, _ = rand.Read(seed[16:24])
		filled := 0
		for filled < numBytes {
			sum := sha256.Sum256(seed[:])
			n := copy(b[filled:], sum[:])
			filled += n
			binary.LittleEndian.PutUint64(seed[8:16], hexIDFallbackSeq.Add(1))
		}
	}
	return hex.EncodeToString(b)
}

func truncateUTF8Bytes(b []byte, maxBytes int) string {
	if maxBytes <= 0 || len(b) == 0 {
		return ""
	}
	if len(b) <= maxBytes {
		return string(b)
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(b[end]) {
		end--
	}
	if end > 0 {
		if r, size := utf8.DecodeLastRune(b[:end]); r == utf8.RuneError && size == 1 {
			end--
		}
	}
	return string(b[:end])
}

func clipRecordedValue(v interface{}, maxBytes int) (interface{}, bool) {
	if v == nil || maxBytes <= 0 {
		return v, false
	}
	b, err := json.Marshal(v)
	if err != nil {
		return map[string]interface{}{"_marshal_error": err.Error()}, true
	}
	if len(b) <= maxBytes {
		var normalized interface{}
		if err := json.Unmarshal(b, &normalized); err != nil {
			return v, false
		}
		return normalized, false
	}
	preview := truncateUTF8Bytes(b, maxBytes)
	return map[string]interface{}{
		"_truncated":  true,
		"_size_bytes": len(b),
		"preview":     TruncateRunes(preview, 2000),
	}, true
}

func clipRecordedMap(m map[string]interface{}, maxBytes int) (map[string]interface{}, bool) {
	if len(m) == 0 {
		return nil, false
	}
	b, err := json.Marshal(m)
	if err != nil {
		return map[string]interface{}{"_marshal_error": err.Error()}, true
	}
	if len(b) <= maxBytes {
		var normalized map[string]interface{}
		if err := json.Unmarshal(b, &normalized); err != nil {
			cp := make(map[string]interface{}, len(m))
			for k, v := range m {
				cp[k] = v
			}
			return cp, false
		}
		return normalized, false
	}
	preview := truncateUTF8Bytes(b, maxBytes)
	return map[string]interface{}{
		"_truncated":  true,
		"_size_bytes": len(b),
		"preview":     TruncateRunes(preview, 2000),
	}, true
}
