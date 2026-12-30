package reranking

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/rerank"
	"github.com/Tencent/WeKnora/internal/types"
)

// stubReranker returns canned scores (or an error) without any network call.
type stubReranker struct {
	scores    []float64
	err       error
	calls     int
	documents []string
}

func (s *stubReranker) Rerank(_ context.Context, _ string, documents []string) ([]rerank.RankResult, error) {
	s.calls++
	s.documents = documents
	if s.err != nil {
		return nil, s.err
	}
	out := make([]rerank.RankResult, 0, len(documents))
	for i := range documents {
		score := 0.0
		if i < len(s.scores) {
			score = s.scores[i]
		}
		out = append(out, rerank.RankResult{Index: i, RelevanceScore: score})
	}
	return out, nil
}

func (s *stubReranker) GetModelName() string { return "stub-rerank" }
func (s *stubReranker) GetModelID() string   { return "stub-rerank-id" }

func rows(contents ...string) []*types.SearchResult {
	out := make([]*types.SearchResult, len(contents))
	for i, c := range contents {
		out[i] = &types.SearchResult{ID: "c" + string(rune('1'+i)), Content: c, Score: 0.5}
	}
	return out
}

func ids(results []*types.SearchResult) string {
	parts := make([]string, len(results))
	for i, r := range results {
		parts[i] = r.ID
	}
	return strings.Join(parts, ",")
}

func TestRerank_thresholdKeepsPassingBestFirst(t *testing.T) {
	t.Parallel()
	in := rows("alpha", "beta", "gamma")
	res := Rerank(context.Background(), &stubReranker{scores: []float64{0.4, 0.9, 0.1}}, "q", in,
		Options{Threshold: 0.3, FallbackMinScore: DefaultFallbackMinScore})

	if got := ids(res.Results); got != "c2,c1" {
		t.Fatalf("results = %s, want c2,c1", got)
	}
	if res.Indices[0] != 1 || res.Indices[1] != 0 {
		t.Fatalf("indices = %v, want [1 0]", res.Indices)
	}
	d := res.Diagnostics
	if !d.Applied || d.Outcome != types.RerankOutcomeOK || d.TopScore != 0.9 ||
		d.CandidateCount != 3 || d.ResultCount != 2 {
		t.Fatalf("diagnostics = %+v", d)
	}
	if res.Results[0].Metadata["model_score"] != "0.9000" || res.Results[0].Metadata["base_score"] != "0.5000" {
		t.Fatalf("metadata = %v", res.Results[0].Metadata)
	}
	if want := 0.6*0.9 + 0.3*0.5 + 0.1; math.Abs(res.Results[0].Score-want) > 1e-9 {
		t.Fatalf("composite = %v, want %v", res.Results[0].Score, want)
	}
	// Inputs are never modified.
	if in[1].Score != 0.5 || in[1].Metadata != nil {
		t.Fatalf("input row was mutated: %+v", in[1])
	}
}

func TestRerank_degradesHighThresholdBeforeFallback(t *testing.T) {
	t.Parallel()
	// 0.5 rejects everything; degraded threshold is max(0.5*0.7, 0.3) = 0.35.
	res := Rerank(context.Background(), &stubReranker{scores: []float64{0.36, 0.2}}, "q", rows("a", "b"),
		Options{Threshold: 0.5, FallbackMinScore: DefaultFallbackMinScore})
	if got := ids(res.Results); got != "c1" {
		t.Fatalf("results = %s, want c1", got)
	}
	if res.Diagnostics.Outcome != types.RerankOutcomeThresholdDegraded ||
		math.Abs(res.Diagnostics.EffectiveThreshold-0.35) > 1e-9 {
		t.Fatalf("diagnostics = %+v", res.Diagnostics)
	}
}

func TestRerank_fallbackTop1AndEmpty(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	res := Rerank(ctx, &stubReranker{scores: []float64{0.05, 0.20}}, "q", rows("a", "b"),
		Options{Threshold: 0.3, FallbackMinScore: DefaultFallbackMinScore})
	if ids(res.Results) != "c2" || res.Diagnostics.Outcome != types.RerankOutcomeFallbackTop1 {
		t.Fatalf("expected best candidate fallback, got %s %+v", ids(res.Results), res.Diagnostics)
	}

	res = Rerank(ctx, &stubReranker{scores: []float64{0.10, 0.04}}, "q", rows("a", "b"),
		Options{Threshold: 0.3, FallbackMinScore: DefaultFallbackMinScore})
	if len(res.Results) != 0 || res.Diagnostics.Outcome != types.RerankOutcomeAllBelowThreshold ||
		res.Diagnostics.TopScore != 0.10 {
		t.Fatalf("expected empty result, got %s %+v", ids(res.Results), res.Diagnostics)
	}

	// An explicit scope keeps its best candidate even with a negative score.
	res = Rerank(ctx, &stubReranker{scores: []float64{-2, -1}}, "q", rows("a", "b"),
		Options{Threshold: 0.3, FallbackMinScore: FallbackMinScore(true)})
	if ids(res.Results) != "c2" {
		t.Fatalf("explicit scope must keep its best candidate, got %s", ids(res.Results))
	}
}

func TestRerank_modelErrorReturnsInputUnchanged(t *testing.T) {
	t.Parallel()
	in := rows("a", "b")
	model := &stubReranker{err: errors.New("upstream 500")}
	res := Rerank(context.Background(), model, "q", in, Options{Threshold: 0.3})
	if res.Diagnostics.Outcome != types.RerankOutcomeModelError || res.Diagnostics.Applied ||
		res.Diagnostics.Error != "upstream 500" {
		t.Fatalf("diagnostics = %+v", res.Diagnostics)
	}
	if len(res.Results) != 2 || res.Results[0] != in[0] || res.Results[1] != in[1] {
		t.Fatalf("expected the input rows, got %#v", res.Results)
	}
	if model.calls != 1 {
		t.Fatalf("expected one model call, got %d", model.calls)
	}
}

func TestRerank_skipsEmptyPassagesAndReportsNoCandidates(t *testing.T) {
	t.Parallel()
	model := &stubReranker{scores: []float64{0.9}}
	res := Rerank(context.Background(), model, "q", rows("   ", "body"), Options{Threshold: 0.3})
	if len(model.documents) != 1 || ids(res.Results) != "c2" || res.Indices[0] != 1 {
		t.Fatalf("documents=%q results=%s indices=%v", model.documents, ids(res.Results), res.Indices)
	}

	model = &stubReranker{}
	res = Rerank(context.Background(), model, "q", rows(""), Options{Threshold: 0.3})
	if model.calls != 0 || res.Diagnostics.Outcome != types.RerankOutcomeNoCandidates {
		t.Fatalf("calls=%d diagnostics=%+v", model.calls, res.Diagnostics)
	}
}

func TestRerank_topKAppliesMMRAndFAQBoost(t *testing.T) {
	t.Parallel()
	in := rows("alpha beta", "gamma delta", "epsilon zeta")
	in[2].ChunkType = string(types.ChunkTypeFAQ)
	res := Rerank(context.Background(), &stubReranker{scores: []float64{0.9, 0.8, 0.7}}, "q", in,
		Options{Threshold: 0.3, TopK: 2, FAQScoreBoost: 1.5})
	if len(res.Results) != 2 || len(res.Scored) != 3 {
		t.Fatalf("results=%d scored=%d", len(res.Results), len(res.Scored))
	}
	// The FAQ entry is boosted from 0.67 to 1.005, capped at 1, and ranks
	// first; its pre-boost score stays available for absolute thresholds.
	top := res.Results[0]
	if top.ID != "c3" || top.Metadata["faq_boosted"] != "true" || math.Abs(top.Score-1.0) > 1e-9 {
		t.Fatalf("FAQ boost not applied: %+v", top)
	}
	if got := PreBoostScore(top); math.Abs(got-0.67) > 1e-9 {
		t.Fatalf("pre-boost score = %v, want 0.67", got)
	}
}

// Strong FAQ entries are capped at 1 and tie; their order must still follow
// relevance, and the boost must not leave the [0, 1] scale.
func TestRerank_boostedFAQsKeepRelevanceOrder(t *testing.T) {
	t.Parallel()
	in := rows("faq weaker", "faq stronger")
	for _, r := range in {
		r.ChunkType = string(types.ChunkTypeFAQ)
	}
	res := Rerank(context.Background(), &stubReranker{scores: []float64{0.9, 0.95}}, "q", in,
		Options{Threshold: 0.3, FAQScoreBoost: 1.5})
	if len(res.Results) != 2 || res.Results[0].ID != "c2" {
		t.Fatalf("boosted FAQs lost their order: %+v / %+v", res.Results[0], res.Results[1])
	}
	for _, r := range res.Results {
		if r.Score > 1 {
			t.Fatalf("boosted score %v exceeds 1", r.Score)
		}
	}
}

// Graph hits have no retrieval score; the model score stands in for it.
func TestCompositeScore_graphHitUsesModelScoreAsBase(t *testing.T) {
	t.Parallel()
	graph := &types.SearchResult{MatchType: types.MatchTypeGraph}
	if got := CompositeScore(graph, 0.8, 0); math.Abs(got-(0.9*0.8+0.1)) > 1e-9 {
		t.Fatalf("graph composite = %v", got)
	}
	vector := &types.SearchResult{MatchType: types.MatchTypeEmbedding}
	if got := CompositeScore(vector, 0.8, 0); math.Abs(got-(0.6*0.8+0.1)) > 1e-9 {
		t.Fatalf("vector composite = %v", got)
	}
}

func TestPreBoostScore_fallsBackToScore(t *testing.T) {
	t.Parallel()
	if got := PreBoostScore(&types.SearchResult{Score: 0.42}); got != 0.42 {
		t.Fatalf("PreBoostScore without rerank metadata = %v", got)
	}
	if got := PreBoostScore(nil); got != 0 {
		t.Fatalf("PreBoostScore(nil) = %v", got)
	}
}

// A chunk rarely names its document's subject, so the rerank model sees the
// document title; FAQ entries are scored on their own question.
func TestModelPassage_prefixesDocumentTitle(t *testing.T) {
	t.Parallel()
	model := &stubReranker{scores: []float64{0.5, 0.5, 0.5}}
	Rerank(context.Background(), model, "q", []*types.SearchResult{
		{
			ID: "c1", Content: "allocate inference across **open-weight** models",
			KnowledgeTitle: " Show HN: Echo ", ChunkType: string(types.ChunkTypeText),
		},
		{ID: "c2", Content: "What is Echo?", KnowledgeTitle: "FAQ set", ChunkType: string(types.ChunkTypeFAQ)},
		{ID: "c3", Content: "untitled"},
	}, Options{})
	want := []string{"Show HN: Echo\n\nallocate inference across open-weight models", "What is Echo?", "untitled"}
	for i, w := range want {
		if model.documents[i] != w {
			t.Fatalf("passage %d = %q, want %q", i, model.documents[i], w)
		}
	}
}

func TestFallbackMinScore(t *testing.T) {
	t.Parallel()
	if got := FallbackMinScore(false); got != DefaultFallbackMinScore {
		t.Fatalf("default fallback minimum = %v", got)
	}
	if got := FallbackMinScore(true); !math.IsInf(got, -1) {
		t.Fatalf("explicit-scope fallback minimum = %v, want -Inf", got)
	}
}

// limitedReranker is a stubReranker whose vendor documents a passage limit.
type limitedReranker struct {
	stubReranker
	limit int
}

func (l *limitedReranker) MaxPassageRunes(string) int { return l.limit }

// An oversized passage used to fail the whole request, costing every
// candidate its score. Passages are now fitted to the documented limit,
// keeping the title and body ahead of the appended enrichments.
func TestRerank_fitsPassagesToModelLimit(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("长", 50)
	model := &limitedReranker{stubReranker: stubReranker{scores: []float64{0.9, 0.8}}, limit: 20}
	res := Rerank(context.Background(), model, "q", rows(long, "short"), Options{Threshold: 0.3})
	if len(model.documents) != 2 {
		t.Fatalf("documents sent = %d", len(model.documents))
	}
	if n := len([]rune(model.documents[0])); n != 20 {
		t.Fatalf("long passage has %d runes, want 20", n)
	}
	if model.documents[1] != "short" {
		t.Fatalf("short passage changed: %q", model.documents[1])
	}
	if len(res.Results) != 2 {
		t.Fatalf("results = %d", len(res.Results))
	}
}

// An OCR chunk's body is the OCR text and its image_info repeats it.
func TestEnrichedPassage_skipsImageTextRepeatingTheBody(t *testing.T) {
	t.Parallel()
	r := &types.SearchResult{
		Content:   "Invoice total 42",
		ChunkType: string(types.ChunkTypeImageOCR),
		ImageInfo: `[{"url":"u","ocr_text":"Invoice total 42","caption":"a scanned invoice"}]`,
	}
	got := EnrichedPassage(context.Background(), r)
	if strings.Count(got, "Invoice total 42") != 1 || !strings.Contains(got, "a scanned invoice") {
		t.Fatalf("passage = %q", got)
	}
}

// MaxCandidates sends only the best-scored rows to the model, and indices
// still point into the caller's slice.
func TestRerank_maxCandidatesKeepsBestRetrievalScores(t *testing.T) {
	t.Parallel()
	in := rows("a", "b", "c", "d")
	for i, s := range []float64{0.2, 0.9, 0.1, 0.8} {
		in[i].Score = s
	}
	model := &stubReranker{scores: []float64{0.7, 0.6}}
	res := Rerank(context.Background(), model, "q", in, Options{Threshold: 0.3, MaxCandidates: 2})
	if strings.Join(model.documents, ",") != "b,d" {
		t.Fatalf("documents sent = %v, want the two best-scored rows in input order", model.documents)
	}
	if len(res.Indices) != 2 || res.Indices[0] != 1 || res.Indices[1] != 3 {
		t.Fatalf("indices = %v, want [1 3]", res.Indices)
	}
}

type contextLimitedReranker struct {
	maxTokens int
	calls     int
	queries   []string
	docsSeen  [][]string
	handler   func(call int, query string, docs []string) ([]rerank.RankResult, error)
}

func (c *contextLimitedReranker) GetModelName() string { return "bge-reranker-base" }
func (c *contextLimitedReranker) GetModelID() string   { return "rerank-512" }

func (c *contextLimitedReranker) MaxQueryRunes() int {
	return rerank.MaxQueryRunesForTokens(c.maxTokens)
}

func (c *contextLimitedReranker) MaxPassageRunes(query string) int {
	return rerank.MaxPassageRunesForTokens(c.maxTokens, query)
}

func (c *contextLimitedReranker) Rerank(
	_ context.Context, query string, documents []string,
) ([]rerank.RankResult, error) {
	c.calls++
	c.queries = append(c.queries, query)
	c.docsSeen = append(c.docsSeen, append([]string(nil), documents...))
	if c.handler != nil {
		return c.handler(c.calls, query, documents)
	}
	out := make([]rerank.RankResult, len(documents))
	for i := range documents {
		out[i] = rerank.RankResult{Index: i, RelevanceScore: 0.9 - float64(i)*0.01}
	}
	return out, nil
}

func TestRerank_trimsLongQueryAndPassagesForShortContextModel(t *testing.T) {
	t.Parallel()
	model := &contextLimitedReranker{maxTokens: 512}
	longQuery := strings.Repeat("查", 500)
	longDoc := strings.Repeat("文", 900)
	in := rows(longDoc, "短文档")

	res := Rerank(context.Background(), model, longQuery, in, Options{Threshold: 0.3})
	if model.calls != 1 {
		t.Fatalf("calls = %d, want 1", model.calls)
	}
	if !res.Diagnostics.Applied || res.Diagnostics.Outcome != types.RerankOutcomeOK {
		t.Fatalf("diagnostics = %+v", res.Diagnostics)
	}
	sentQueryRunes := utf8.RuneCountInString(model.queries[0])
	wantQueryLimit := rerank.MaxQueryRunesForTokens(512)
	if sentQueryRunes != wantQueryLimit {
		t.Fatalf("sent query runes = %d, want %d", sentQueryRunes, wantQueryLimit)
	}
	sentPassageRunes := utf8.RuneCountInString(model.docsSeen[0][0])
	wantPassageLimit := rerank.MaxPassageRunesForTokens(512, model.queries[0])
	if sentPassageRunes != wantPassageLimit {
		t.Fatalf("sent long passage runes = %d, want %d", sentPassageRunes, wantPassageLimit)
	}
	if model.docsSeen[0][1] != "短文档" {
		t.Fatalf("short passage mutated: %q", model.docsSeen[0][1])
	}
	// Original search result content must stay intact for downstream LLM prompting.
	if utf8.RuneCountInString(in[0].Content) != 900 {
		t.Fatalf("input row content was truncated: %d", utf8.RuneCountInString(in[0].Content))
	}
}

func TestRerank_retriesOnceOnContextLength400ForUnknownModel(t *testing.T) {
	t.Parallel()
	prodErr := &api.HTTPError{
		StatusCode: http.StatusBadRequest,
		Body:       `{"error":{"message":"{\"object\":\"error\",\"message\":\"This model's maximum context length is 512 tokens. However, you requested 572 tokens in the input for embedding generation. Please reduce the length of the input.\",\"type\":\"BadRequestError\",\"param\":null,\"code\":400}","type":"invalid_request_error"}}`,
	}
	model := &contextLimitedReranker{
		maxTokens: 0, // simulates an uncatalogued model with no pre-trim limit
		handler: func(call int, query string, docs []string) ([]rerank.RankResult, error) {
			if call == 1 {
				return nil, prodErr
			}
			maxAllowed := rerank.MaxPassageRunesForTokens(512, query)
			for i, d := range docs {
				if utf8.RuneCountInString(d) > maxAllowed {
					return nil, fmt.Errorf("doc %d still too long: %d > %d", i, utf8.RuneCountInString(d), maxAllowed)
				}
			}
			out := make([]rerank.RankResult, len(docs))
			for i := range docs {
				out[i] = rerank.RankResult{Index: i, RelevanceScore: 0.85}
			}
			return out, nil
		},
	}

	in := make([]*types.SearchResult, 200)
	for i := range in {
		content := fmt.Sprintf("普通候选文档 %d", i)
		if i == 137 {
			content = strings.Repeat("超长表格数据单元格，", 150)
		}
		in[i] = &types.SearchResult{ID: fmt.Sprintf("c%d", i), Content: content, Score: 0.5}
	}

	res := Rerank(context.Background(), model, "业务查询问题", in, Options{Threshold: 0.3, TopK: 5, MaxCandidates: 200})
	if model.calls != 2 {
		t.Fatalf("calls = %d, want 2 (initial + 1 retry)", model.calls)
	}
	if !res.Diagnostics.Applied || res.Diagnostics.Outcome != types.RerankOutcomeOK {
		t.Fatalf("diagnostics = %+v", res.Diagnostics)
	}
	if len(res.Results) != 5 {
		t.Fatalf("results = %d, want 5", len(res.Results))
	}
	if utf8.RuneCountInString(model.docsSeen[1][137]) >= utf8.RuneCountInString(model.docsSeen[0][137]) {
		t.Fatalf("oversized doc was not tightened on retry: before=%d after=%d",
			utf8.RuneCountInString(model.docsSeen[0][137]), utf8.RuneCountInString(model.docsSeen[1][137]))
	}
}

func TestRerank_retriesOnceWithProportionalShrinkWhenPreTrimmedStillExceeds512(t *testing.T) {
	t.Parallel()
	prodErr := &api.HTTPError{
		StatusCode: http.StatusBadRequest,
		Body:       `{"error":{"message":"This model's maximum context length is 512 tokens. However, you requested 572 tokens in the input."}}`,
	}
	model := &contextLimitedReranker{
		maxTokens: 512,
		handler: func(call int, _ string, docs []string) ([]rerank.RankResult, error) {
			if call == 1 {
				return nil, prodErr
			}
			out := make([]rerank.RankResult, len(docs))
			for i := range docs {
				out[i] = rerank.RankResult{Index: i, RelevanceScore: 0.8}
			}
			return out, nil
		},
	}

	denseSymbols := strings.Repeat("|1,2,3;4|", 80)
	res := Rerank(context.Background(), model, "查询", rows(denseSymbols, "普通文本"), Options{Threshold: 0.3})
	if model.calls != 2 {
		t.Fatalf("calls = %d, want 2", model.calls)
	}
	if !res.Diagnostics.Applied || res.Diagnostics.Outcome != types.RerankOutcomeOK {
		t.Fatalf("diagnostics = %+v", res.Diagnostics)
	}
	firstLen := utf8.RuneCountInString(model.docsSeen[0][0])
	retryLen := utf8.RuneCountInString(model.docsSeen[1][0])
	if retryLen >= firstLen {
		t.Fatalf("expected proportional shrink on retry: first=%d retry=%d", firstLen, retryLen)
	}
}

func TestRerank_degradesAfterSingleContextRetryFails(t *testing.T) {
	t.Parallel()
	prodErr := &api.HTTPError{
		StatusCode: http.StatusBadRequest,
		Body:       `{"error":{"message":"This model's maximum context length is 512 tokens. However, you requested 600 tokens."}}`,
	}
	model := &contextLimitedReranker{
		maxTokens: 0,
		handler: func(_ int, _ string, _ []string) ([]rerank.RankResult, error) {
			return nil, prodErr
		},
	}

	in := rows(strings.Repeat("超长内容", 300), "短内容")
	res := Rerank(context.Background(), model, "问题", in, Options{Threshold: 0.3})
	if model.calls != 2 {
		t.Fatalf("calls = %d, want at most 2 (initial + 1 retry)", model.calls)
	}
	if res.Diagnostics.Outcome != types.RerankOutcomeModelError || res.Diagnostics.Applied {
		t.Fatalf("diagnostics = %+v, want model_error fallback", res.Diagnostics)
	}
	if len(res.Results) != 2 || res.Results[0] != in[0] || res.Results[1] != in[1] {
		t.Fatalf("expected retrieval order fallback, got %#v", res.Results)
	}
}

func TestRerank_doesNotRetryOnNonContext400(t *testing.T) {
	t.Parallel()
	other400 := &api.HTTPError{
		StatusCode: http.StatusBadRequest,
		Body:       `{"error":{"message":"invalid model name"}}`,
	}
	model := &contextLimitedReranker{
		maxTokens: 0,
		handler: func(_ int, _ string, _ []string) ([]rerank.RankResult, error) {
			return nil, other400
		},
	}

	res := Rerank(context.Background(), model, "问题", rows(strings.Repeat("内容", 300)), Options{Threshold: 0.3})
	if model.calls != 1 {
		t.Fatalf("calls = %d, want 1 (must not retry non-context 400)", model.calls)
	}
	if res.Diagnostics.Outcome != types.RerankOutcomeModelError {
		t.Fatalf("diagnostics = %+v", res.Diagnostics)
	}
}
