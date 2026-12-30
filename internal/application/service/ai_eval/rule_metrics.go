package ai_eval

import (
	"math"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service/metric"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
)

// ComputeRuleMetrics computes deterministic, zero-cost evaluation metrics from
// normalized steps, raw spans, and optional ground-truth annotations.
func ComputeRuleMetrics(
	steps []types.EvalStep,
	rawSpans []langfuse.RecordedSpan,
	totalDurationMs int64,
	expectedSources []string,
	expectedTools []string,
	expectedAnswer string,
	actualAnswer string,
) *types.EvalRuleMetrics {
	m := &types.EvalRuleMetrics{
		TotalDurationMs:     totalDurationMs,
		StageDurationRatios: make(map[string]float64),
	}

	var scoreSum float64
	var scoreCount int
	var retrieveHits []types.EvalRagHit
	var rerankHits []types.EvalRagHit
	usedTools := make([]string, 0)
	seenTools := make(map[string]bool)

	var visit func(list []types.EvalStep)
	visit = func(list []types.EvalStep) {
		for _, s := range list {
			switch s.StepType {
			case "rag_retrieve":
				m.RetrievalDurationMs += s.DurationMs
				if s.RagDetail != nil {
					m.VectorHits += s.RagDetail.VectorHits
					m.KeywordHits += s.RagDetail.KeywordHits
					m.InitialRagHits += s.RagDetail.TotalInitialHits
					m.FilteredOutCount += s.RagDetail.FilteredOutCount
					if s.RagDetail.TopScore > m.TopRagScore {
						m.TopRagScore = s.RagDetail.TopScore
					}
					if s.RagDetail.AvgScore > 0 {
						scoreSum += s.RagDetail.AvgScore
						scoreCount++
					}
					if len(s.RagDetail.FinalHits) > 0 {
						retrieveHits = append(retrieveHits, s.RagDetail.FinalHits...)
					} else if len(s.RagDetail.InitialHits) > 0 {
						retrieveHits = append(retrieveHits, s.RagDetail.InitialHits...)
					}
				}
			case "rag_rerank":
				m.RerankDurationMs += s.DurationMs
				if s.RagDetail != nil {
					m.RerankKeptCount += s.RagDetail.RerankKeptCount
					m.RerankDroppedCount += s.RagDetail.RerankDroppedCount
					if s.RagDetail.TopScore > m.TopRagScore {
						m.TopRagScore = s.RagDetail.TopScore
					}
					if s.RagDetail.AvgScore > 0 {
						scoreSum += s.RagDetail.AvgScore
						scoreCount++
					}
					if len(s.RagDetail.FinalHits) > 0 {
						rerankHits = append(rerankHits, s.RagDetail.FinalHits...)
					}
				}
			case "agent_think", "query_rewrite":
				m.LLMDurationMs += s.DurationMs
				if s.TokenUsage != nil {
					m.PromptTokens += s.TokenUsage.PromptTokens
					m.CompletionTokens += s.TokenUsage.CompletionTokens
					m.TotalTokens += s.TokenUsage.TotalTokens
					m.CachedTokens += s.TokenUsage.CacheReadTokens
				}
			case "tool_call":
				m.ToolDurationMs += s.DurationMs
				m.ToolCallCount++
				if s.Status == "error" || (s.ToolDetail != nil && !s.ToolDetail.Success) {
					m.ToolErrorCount++
				}
				if s.ToolDetail != nil && s.ToolDetail.ToolName != "" && !seenTools[s.ToolDetail.ToolName] {
					seenTools[s.ToolDetail.ToolName] = true
					usedTools = append(usedTools, s.ToolDetail.ToolName)
				}
			}
			if len(s.Children) > 0 {
				visit(s.Children)
			}
		}
	}
	visit(steps)

	// Fall back to summing raw generation spans if steps did not carry usage.
	if m.TotalTokens == 0 && len(rawSpans) > 0 {
		for _, sp := range rawSpans {
			if sp.ObsType == "generation" && sp.Usage != nil {
				m.PromptTokens += sp.Usage.Input
				m.CompletionTokens += sp.Usage.Output
				total := sp.Usage.Total
				if total == 0 {
					total = sp.Usage.Input + sp.Usage.Output
				}
				m.TotalTokens += total
				m.CachedTokens += sp.Usage.CacheRead
			}
		}
	}

	if m.TotalTokens == 0 {
		m.TotalTokens = m.PromptTokens + m.CompletionTokens
	}
	if m.PromptTokens > 0 && m.CachedTokens > 0 {
		m.CacheHitRate = round4(float64(m.CachedTokens) / float64(m.PromptTokens))
	}
	if m.InitialRagHits > 0 {
		m.FilterDropRate = round4(float64(m.FilteredOutCount) / float64(m.InitialRagHits))
	}
	rerankTotal := m.RerankKeptCount + m.RerankDroppedCount
	if rerankTotal > 0 {
		m.RerankKeepRate = round4(float64(m.RerankKeptCount) / float64(rerankTotal))
	}
	if scoreCount > 0 {
		m.AvgRagScore = round4(scoreSum / float64(scoreCount))
	}
	if m.TopRagScore > 0 {
		m.TopRagScore = round4(m.TopRagScore)
	}

	if m.TotalDurationMs > 0 {
		denom := float64(m.TotalDurationMs)
		m.StageDurationRatios["retrieval"] = round4(minFloat(1, float64(m.RetrievalDurationMs)/denom))
		m.StageDurationRatios["rerank"] = round4(minFloat(1, float64(m.RerankDurationMs)/denom))
		m.StageDurationRatios["llm"] = round4(minFloat(1, float64(m.LLMDurationMs)/denom))
		m.StageDurationRatios["tool"] = round4(minFloat(1, float64(m.ToolDurationMs)/denom))
	}

	// Prefer reranked hits when available and deduplicate so retrieval+rerank stages never double-count.
	rawFinalHits := rerankHits
	if len(rawFinalHits) == 0 {
		rawFinalHits = retrieveHits
	}
	allHits := dedupeRagHits(rawFinalHits)

	// Ground-truth source matching: Hit@K, Precision, Recall, MRR.
	if cleanedSources := nonEmptyTrimmed(expectedSources); len(cleanedSources) > 0 {
		matchedExpected := make(map[int]bool)
		matchedPredCount := 0
		mrr := 0.0
		for i, hit := range allHits {
			hitMatched := false
			haystack := strings.ToLower(hit.KnowledgeID + " " + hit.KnowledgeTitle + " " + hit.Preview)
			for idx, target := range cleanedSources {
				if strings.Contains(haystack, strings.ToLower(target)) {
					matchedExpected[idx] = true
					hitMatched = true
				}
			}
			if hitMatched {
				matchedPredCount++
				if mrr == 0 {
					mrr = 1.0 / float64(i+1)
				}
			}
		}
		hitVal := 0.0
		if len(matchedExpected) > 0 {
			hitVal = 1.0
		}
		recall := float64(len(matchedExpected)) / float64(len(cleanedSources))
		precision := 0.0
		if len(allHits) > 0 {
			precision = float64(matchedPredCount) / float64(len(allHits))
		}
		hitR := round4(hitVal)
		recR := round4(recall)
		precR := round4(precision)
		mrrR := round4(mrr)
		m.HitAtK = &hitR
		m.SourceRecall = &recR
		m.SourcePrecision = &precR
		m.SourceMRR = &mrrR
	}

	// Ground-truth tool hit rate.
	if cleanedTools := nonEmptyTrimmed(expectedTools); len(cleanedTools) > 0 {
		hit := 0
		for _, expect := range cleanedTools {
			expectLower := strings.ToLower(expect)
			for _, actual := range usedTools {
				if strings.Contains(strings.ToLower(actual), expectLower) {
					hit++
					break
				}
			}
		}
		rate := round4(float64(hit) / float64(len(cleanedTools)))
		m.ToolHitRate = &rate
	}

	// Reuse existing metric package for ROUGE-L and BLEU-1 when expected answer is supplied.
	if strings.TrimSpace(expectedAnswer) != "" && strings.TrimSpace(actualAnswer) != "" {
		in := &types.MetricInput{
			GeneratedTexts: actualAnswer,
			GeneratedGT:    expectedAnswer,
		}
		rougeL := round4(metric.NewRougeMetric(false, "rouge-l", "f").Compute(in))
		bleu1 := round4(metric.NewBLEUMetric(true, metric.BLEU1Gram).Compute(in))
		m.RougeL = &rougeL
		m.Bleu1 = &bleu1
	}

	return m
}

// ComputeRunSummary aggregates per-case results into a run-level summary.
func ComputeRunSummary(results []*types.AIEvalResult) *types.EvalRunSummary {
	summary := &types.EvalRunSummary{
		TotalCases:         len(results),
		DimensionAvgScores: make(map[string]float64),
		AttributionCounts:  make(map[string]int),
	}
	if len(results) == 0 {
		return summary
	}

	var (
		judgeSum, durSum, ttftSum, tokSum float64
		judgeCnt, durCnt, ttftCnt, tokCnt int
		hitSum, recSum, rougeSum          float64
		hitCnt, recCnt, rougeCnt          int
		dimSum                            = make(map[string]float64)
		dimCnt                            = make(map[string]int)
	)

	for _, r := range results {
		switch r.Status {
		case types.EvalRunStatusCompleted:
			summary.CompletedCases++
		case types.EvalRunStatusFailed:
			summary.FailedCases++
		}
		if r.DurationMs > 0 {
			durSum += float64(r.DurationMs)
			durCnt++
		}
		if r.TTFTMs > 0 {
			ttftSum += float64(r.TTFTMs)
			ttftCnt++
		}
		if r.TokenUsage != nil && r.TokenUsage.TotalTokens > 0 {
			tokSum += float64(r.TokenUsage.TotalTokens)
			tokCnt++
		}
		if r.RuleMetrics != nil {
			if r.RuleMetrics.HitAtK != nil {
				hitSum += *r.RuleMetrics.HitAtK
				hitCnt++
			}
			if r.RuleMetrics.SourceRecall != nil {
				recSum += *r.RuleMetrics.SourceRecall
				recCnt++
			}
			if r.RuleMetrics.RougeL != nil {
				rougeSum += *r.RuleMetrics.RougeL
				rougeCnt++
			}
		}
		if r.JudgeResult != nil && r.JudgeResult.OverallScore > 0 {
			judgeSum += r.JudgeResult.OverallScore
			judgeCnt++
			for _, se := range r.JudgeResult.StepEvaluations {
				dimSum[se.Dimension] += se.Score
				dimCnt[se.Dimension]++
			}
		}
		switch r.HumanVerdict {
		case types.EvalHumanVerdictPass:
			summary.HumanPassCount++
		case types.EvalHumanVerdictFail:
			summary.HumanFailCount++
		case types.EvalHumanVerdictNeedsReview:
			summary.HumanReviewCount++
		}
		for _, tag := range r.HumanAttributionTags {
			if t := strings.TrimSpace(tag); t != "" {
				summary.AttributionCounts[t]++
			}
		}
	}

	if judgeCnt > 0 {
		v := round2(judgeSum / float64(judgeCnt))
		summary.AvgJudgeScore = &v
	}
	if durCnt > 0 {
		summary.AvgDurationMs = round2(durSum / float64(durCnt))
	}
	if ttftCnt > 0 {
		summary.AvgTTFTMs = round2(ttftSum / float64(ttftCnt))
	}
	if tokCnt > 0 {
		summary.AvgTokens = round2(tokSum / float64(tokCnt))
	}
	if hitCnt > 0 {
		v := round4(hitSum / float64(hitCnt))
		summary.AvgHitAtK = &v
	}
	if recCnt > 0 {
		v := round4(recSum / float64(recCnt))
		summary.AvgSourceRecall = &v
	}
	if rougeCnt > 0 {
		v := round4(rougeSum / float64(rougeCnt))
		summary.AvgRougeL = &v
	}
	for dim, s := range dimSum {
		summary.DimensionAvgScores[dim] = round2(s / float64(dimCnt[dim]))
	}
	reviewed := summary.HumanPassCount + summary.HumanFailCount
	if reviewed > 0 {
		v := round4(float64(summary.HumanPassCount) / float64(reviewed))
		summary.HumanPassRate = &v
	}
	return summary
}

// CompareRunResults aligns two evaluation runs by case_id (falling back to query text) and returns diffs.
func CompareRunResults(
	baseRun *types.AIEvalRun,
	baseResults []*types.AIEvalResult,
	targetRun *types.AIEvalRun,
	targetResults []*types.AIEvalResult,
) *types.EvalRunCompareResult {
	res := &types.EvalRunCompareResult{
		BaseRun:   baseRun,
		TargetRun: targetRun,
		Items:     make([]types.EvalCaseCompareItem, 0),
	}
	if baseRun != nil && baseRun.SummaryMetrics != nil && targetRun != nil && targetRun.SummaryMetrics != nil {
		if baseRun.SummaryMetrics.AvgJudgeScore != nil && targetRun.SummaryMetrics.AvgJudgeScore != nil {
			d := round2(*targetRun.SummaryMetrics.AvgJudgeScore - *baseRun.SummaryMetrics.AvgJudgeScore)
			res.ScoreDelta = &d
		}
		res.DurationDelta = round2(targetRun.SummaryMetrics.AvgDurationMs - baseRun.SummaryMetrics.AvgDurationMs)
		res.TokensDelta = round2(targetRun.SummaryMetrics.AvgTokens - baseRun.SummaryMetrics.AvgTokens)
	}

	keyFor := func(r *types.AIEvalResult) string {
		if r.CaseID != "" {
			return "case:" + r.CaseID
		}
		return "q:" + strings.TrimSpace(r.Query)
	}

	baseMap := make(map[string]*types.AIEvalResult, len(baseResults))
	orderedKeys := make([]string, 0, len(baseResults)+len(targetResults))
	seen := make(map[string]bool)
	for _, r := range baseResults {
		k := keyFor(r)
		baseMap[k] = r
		if !seen[k] {
			seen[k] = true
			orderedKeys = append(orderedKeys, k)
		}
	}
	targetMap := make(map[string]*types.AIEvalResult, len(targetResults))
	for _, r := range targetResults {
		k := keyFor(r)
		targetMap[k] = r
		if !seen[k] {
			seen[k] = true
			orderedKeys = append(orderedKeys, k)
		}
	}

	for _, k := range orderedKeys {
		b := baseMap[k]
		t := targetMap[k]
		item := types.EvalCaseCompareItem{Key: k}
		if b != nil {
			item.CaseID = b.CaseID
			item.Query = b.Query
			item.BaseResultID = b.ID
			item.BaseDurationMs = b.DurationMs
			item.BaseAnswer = b.ActualAnswer
			item.BaseVerdict = b.HumanVerdict
			if b.TokenUsage != nil {
				item.BaseTokens = b.TokenUsage.TotalTokens
			}
			if b.JudgeResult != nil && b.JudgeResult.OverallScore > 0 {
				v := b.JudgeResult.OverallScore
				item.BaseScore = &v
			}
		}
		if t != nil {
			if item.CaseID == "" {
				item.CaseID = t.CaseID
			}
			if item.Query == "" {
				item.Query = t.Query
			}
			item.TargetResultID = t.ID
			item.TargetDurationMs = t.DurationMs
			item.TargetAnswer = t.ActualAnswer
			item.TargetVerdict = t.HumanVerdict
			if t.TokenUsage != nil {
				item.TargetTokens = t.TokenUsage.TotalTokens
			}
			if t.JudgeResult != nil && t.JudgeResult.OverallScore > 0 {
				v := t.JudgeResult.OverallScore
				item.TargetScore = &v
			}
		}
		item.DurationDeltaMs = item.TargetDurationMs - item.BaseDurationMs
		if item.BaseScore != nil && item.TargetScore != nil {
			d := round2(*item.TargetScore - *item.BaseScore)
			item.ScoreDelta = &d
		}
		res.Items = append(res.Items, item)
	}
	return res
}

func dedupeRagHits(hits []types.EvalRagHit) []types.EvalRagHit {
	if len(hits) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(hits))
	out := make([]types.EvalRagHit, 0, len(hits))
	for _, h := range hits {
		key := strings.TrimSpace(h.ChunkID)
		if key == "" {
			key = strings.TrimSpace(h.KnowledgeID) + "\x00" +
				strings.TrimSpace(h.KnowledgeTitle) + "\x00" +
				strings.TrimSpace(h.Preview)
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, h)
	}
	return out
}

func nonEmptyTrimmed(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
