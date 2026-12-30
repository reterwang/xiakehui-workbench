package rerank

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/models"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMaxPassageRunesFromSettings(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		settings api.RerankSettings
		query    string
		want     int
	}{
		{"no limits", api.RerankSettings{}, "query", 0},
		{"per document", api.RerankSettings{MaxDocumentChars: 4096}, "query", 4096},
		{"request budget minus query", api.RerankSettings{MaxRequestChars: 2000}, "查询内容", 1996},
		{"tighter of the two", api.RerankSettings{MaxDocumentChars: 500, MaxRequestChars: 2000}, "q", 500},
		{"request budget tighter", api.RerankSettings{MaxDocumentChars: 4096, MaxRequestChars: 2000}, "q", 1999},
		{"query fills the budget", api.RerankSettings{MaxRequestChars: 3}, "long query", 1},
	}
	for _, tc := range cases {
		r := newWrapped(&fakeProtocol{}, tc.settings)
		assert.Equal(t, tc.want, r.MaxPassageRunes(tc.query), tc.name)
		// Wrappers must not hide the limit.
		for _, wrapped := range []Reranker{&debugReranker{inner: r}, &langfuseReranker{inner: r}} {
			assert.Equal(t, tc.want, MaxPassageRunes(wrapped, tc.query), tc.name+" via %T", wrapped)
		}
	}
}

func TestRerankHTTPClientHasDefaultTimeout(t *testing.T) {
	t.Parallel()
	assert.Equal(t, defaultRerankRequestTimeout, newRerankHTTPClient(0).Timeout)
	assert.Equal(t, 5*time.Second, newRerankHTTPClient(5*time.Second).Timeout)
}

func TestKnownShortContextModelsLimitPassageAndQueryRunes(t *testing.T) {
	withRerankSSRFWhitelist(t, "127.0.0.1,algoagent.zhuaninc.com")

	shortQuery := "转转回收验机报告异常申诉流程是什么？"
	longQuery := strings.Repeat("转转验机流程", 20)

	for _, modelName := range []string{
		"bge-reranker-base",
		"BAAI/bge-reranker-base",
		"bge-reranker-base-fp16",
		"bge-reranker-large",
		"BAAI/bge-reranker-large",
		"bce-reranker-base_v1",
	} {
		t.Run(modelName, func(t *testing.T) {
			r, err := NewReranker(&RerankerConfig{
				Provider:  "generic",
				ModelName: modelName,
				BaseURL:   "http://algoagent.zhuaninc.com/algo/rerank",
			})
			require.NoError(t, err)

			shortLimit := MaxPassageRunes(r, shortQuery)
			longLimit := MaxPassageRunes(r, longQuery)
			queryLimit := MaxQueryRunes(r)

			assert.Greater(t, shortLimit, 200, "short query should leave a usable passage budget")
			assert.Less(t, shortLimit, 450, "512-token model must stay safely below 512 runes")
			assert.Greater(t, shortLimit, longLimit, "longer query must tighten passage budget")
			assert.Greater(t, longLimit, 0)
			assert.Greater(t, queryLimit, 100)
			assert.Less(t, queryLimit, 260)

			// Wrappers must preserve both passage and query limits.
			for _, wrapped := range []Reranker{&debugReranker{inner: r}, &langfuseReranker{inner: r}} {
				assert.Equal(t, shortLimit, MaxPassageRunes(wrapped, shortQuery))
				assert.Equal(t, queryLimit, MaxQueryRunes(wrapped))
			}
		})
	}

	// Long-context models such as bge-reranker-v2-m3 (8192 tokens) must not be
	// mistakenly treated as 512-token models.
	for _, modelName := range []string{"bge-reranker-v2-m3", "BAAI/bge-reranker-v2-m3", "custom-rerank"} {
		t.Run("no_limit_"+modelName, func(t *testing.T) {
			r, err := NewReranker(&RerankerConfig{
				Provider:  "generic",
				ModelName: modelName,
				BaseURL:   "http://algoagent.zhuaninc.com/algo/rerank",
			})
			require.NoError(t, err)
			assert.Equal(t, 0, MaxPassageRunes(r, shortQuery))
			assert.Equal(t, 0, MaxQueryRunes(r))
		})
	}

	// Explicit Spec.ContextWindow applies to arbitrary self-hosted models.
	t.Run("spec_context_window_override", func(t *testing.T) {
		r, err := NewReranker(&RerankerConfig{
			Provider:  "generic",
			ModelName: "my-custom-512-reranker",
			BaseURL:   "http://algoagent.zhuaninc.com/algo/rerank",
			Spec:      &types.ModelSpecOverride{ContextWindow: 512},
		})
		require.NoError(t, err)
		assert.Equal(t, MaxPassageRunesForTokens(512, shortQuery), MaxPassageRunes(r, shortQuery))
		assert.Equal(t, MaxQueryRunesForTokens(512), MaxQueryRunes(r))
	})

	// When server-side truncation is explicitly enabled, do not apply redundant
	// conservative client-side rune trimming.
	t.Run("server_side_truncate_prompt_tokens_disables_client_cap", func(t *testing.T) {
		r, err := NewReranker(&RerankerConfig{
			Provider:    "generic",
			ModelName:   "bge-reranker-base",
			BaseURL:     "http://algoagent.zhuaninc.com/algo/rerank",
			ExtraConfig: map[string]string{models.ExtraTruncatePromptTokens: "512"},
		})
		require.NoError(t, err)
		assert.Equal(t, 0, MaxPassageRunes(r, shortQuery))
		assert.Equal(t, 0, MaxQueryRunes(r))
	})
}

func TestShortContextModelDoesNotSplit200DocumentsIntoSingleRequests(t *testing.T) {
	withRerankSSRFWhitelist(t, "127.0.0.1")

	var requestCount atomic.Int32
	var receivedDocs atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount.Add(1)
		var body struct {
			Query     string   `json:"query"`
			Documents []string `json:"documents"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		receivedDocs.Add(int32(len(body.Documents)))

		results := make([]map[string]any, len(body.Documents))
		for i := range body.Documents {
			results[i] = map[string]any{
				"index":           i,
				"relevance_score": float64(len(body.Documents)-i) / float64(len(body.Documents)+1),
			}
		}
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"results": results}))
	}))
	defer server.Close()

	r, err := NewReranker(&RerankerConfig{
		Provider:  "generic",
		ModelName: "bge-reranker-base",
		BaseURL:   server.URL + "/algo/rerank",
	})
	require.NoError(t, err)

	query := "转转验机异常申诉流程"
	limit := MaxPassageRunes(r, query)
	require.Greater(t, limit, 0)

	docs := make([]string, 200)
	for i := range docs {
		raw := fmt.Sprintf("候选文档 %d: %s", i, strings.Repeat("这是较长的业务规则与表格字段说明内容，", 30))
		if utf8.RuneCountInString(raw) > limit {
			raw = string([]rune(raw)[:limit])
		}
		docs[i] = raw
	}

	got, err := r.Rerank(context.Background(), query, docs)
	require.NoError(t, err)
	assert.Equal(t, int32(1), requestCount.Load(), "200 candidates must stay in one HTTP request")
	assert.Equal(t, int32(200), receivedDocs.Load())
	assert.Len(t, got, 200)
}

func TestParseContextLengthError(t *testing.T) {
	t.Parallel()

	prodBody := `{"error":{"message":"{\"object\":\"error\",\"message\":\"This model's maximum context length is 512 tokens. However, you requested 515 tokens in the input for embedding generation. Please reduce the length of the input.\",\"type\":\"BadRequestError\",\"param\":null,\"code\":400}","type":"invalid_request_error","param":null,"code":null}}`

	cases := []struct {
		name      string
		err       error
		wantMax   int
		wantReq   int
		wantMatch bool
	}{
		{
			name:      "production vLLM nested 400",
			err:       &api.HTTPError{StatusCode: http.StatusBadRequest, Body: prodBody},
			wantMax:   512,
			wantReq:   515,
			wantMatch: true,
		},
		{
			name:      "plain error with resulted in",
			err:       errors.New("API request failed with status 400: This model's maximum context length is 512 tokens. However, your messages resulted in 572 tokens."),
			wantMax:   512,
			wantReq:   572,
			wantMatch: true,
		},
		{
			name:      "TEI 422 must have less than",
			err:       &api.HTTPError{StatusCode: http.StatusUnprocessableEntity, Body: "Input validation error: inputs must have less than 512 tokens. Given: 540"},
			wantMax:   512,
			wantReq:   540,
			wantMatch: true,
		},
		{
			name:      "only max tokens reported",
			err:       &api.HTTPError{StatusCode: http.StatusBadRequest, Body: "maximum context length is 1024 tokens"},
			wantMax:   1024,
			wantReq:   0,
			wantMatch: true,
		},
		{
			name:      "HTTP 500 must not match",
			err:       &api.HTTPError{StatusCode: http.StatusInternalServerError, Body: prodBody},
			wantMatch: false,
		},
		{
			name:      "unrelated HTTP 400 must not match",
			err:       &api.HTTPError{StatusCode: http.StatusBadRequest, Body: `{"error":{"message":"model not found"}}`},
			wantMatch: false,
		},
		{
			name:      "nil error",
			err:       nil,
			wantMatch: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			maxTokens, reqTokens, ok := ParseContextLengthError(tc.err)
			assert.Equal(t, tc.wantMatch, ok)
			assert.Equal(t, tc.wantMax, maxTokens)
			assert.Equal(t, tc.wantReq, reqTokens)
		})
	}
}
