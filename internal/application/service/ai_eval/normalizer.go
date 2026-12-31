package ai_eval

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
)

// NormalizeTraceSpans converts raw recorded OTel/Langfuse spans into a clean,
// human-readable step timeline suitable for visualization and LLM judging.
func NormalizeTraceSpans(
	spans []langfuse.RecordedSpan,
	query string,
	answer string,
	snapshot *types.EvalAgentSnapshot,
) []types.EvalStep {
	if len(spans) == 0 {
		return buildMinimalSteps(query, answer, snapshot)
	}

	var rootStart time.Time
	for _, s := range spans {
		if !s.StartTime.IsZero() && (rootStart.IsZero() || s.StartTime.Before(rootStart)) {
			rootStart = s.StartTime
		}
	}

	childrenByParent := make(map[string][]langfuse.RecordedSpan)
	for _, s := range spans {
		if s.ParentSpanID != "" {
			childrenByParent[s.ParentSpanID] = append(childrenByParent[s.ParentSpanID], s)
		}
	}
	for pid := range childrenByParent {
		sort.SliceStable(childrenByParent[pid], func(i, j int) bool {
			return childrenByParent[pid][i].StartTime.Before(childrenByParent[pid][j].StartTime)
		})
	}

	steps := make([]types.EvalStep, 0, 10)
	steps = append(steps, types.EvalStep{
		StepID:        "step-input",
		StepType:      "input",
		Title:         "用户输入与配置快照",
		Status:        "ok",
		StartOffsetMs: 0,
		DurationMs:    0,
		Input: map[string]interface{}{
			"query": query,
			"agent": snapshot,
		},
	})

	sorted := make([]langfuse.RecordedSpan, len(spans))
	copy(sorted, spans)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].StartTime.Before(sorted[j].StartTime)
	})

	consumed := make(map[string]bool)
	seq := 0
	nextID := func(prefix string) string {
		seq++
		return fmt.Sprintf("step-%s-%d", prefix, seq)
	}
	offsetMs := func(t time.Time) int64 {
		if rootStart.IsZero() || t.IsZero() || t.Before(rootStart) {
			return 0
		}
		return t.Sub(rootStart).Milliseconds()
	}

	for _, s := range sorted {
		if consumed[s.SpanID] || s.ObsType == "trace" {
			continue
		}
		// Skip standalone diagnostic spans when they can be folded into retrieve/rerank.
		if strings.HasPrefix(s.Name, "diagnostics.") {
			continue
		}

		lower := strings.ToLower(s.Name)

		switch {
		case isQueryRewriteSpan(lower, s):
			consumed[s.SpanID] = true
			steps = append(steps, types.EvalStep{
				StepID:         nextID("rewrite"),
				StepType:       "query_rewrite",
				Title:          "查询理解 / 改写",
				Status:         spanStatus(s),
				StartOffsetMs:  offsetMs(s.StartTime),
				DurationMs:     s.DurationMs,
				Model:          s.Model,
				Input:          s.Input,
				Output:         s.Output,
				TokenUsage:     toTypesUsage(s.Usage),
				RelatedSpanIDs: []string{s.SpanID},
				Error:          s.Error,
			})

		case strings.Contains(lower, "memory.recall") || strings.Contains(lower, "memory_recall"):
			consumed[s.SpanID] = true
			steps = append(steps, types.EvalStep{
				StepID:         nextID("memory"),
				StepType:       "memory_recall",
				Title:          "长期记忆召回",
				Status:         spanStatus(s),
				StartOffsetMs:  offsetMs(s.StartTime),
				DurationMs:     s.DurationMs,
				Input:          s.Input,
				Output:         s.Output,
				RelatedSpanIDs: []string{s.SpanID},
				Error:          s.Error,
			})

		case isToolSpan(lower):
			consumed[s.SpanID] = true
			descendants := collectDescendants(s.SpanID, childrenByParent)
			for _, d := range descendants {
				consumed[d.SpanID] = true
			}
			toolName := stripToolSpanPrefix(s.Name)
			childSteps := extractRagSteps(descendants, rootStart, nextID)
			related := []string{s.SpanID}
			for _, d := range descendants {
				related = append(related, d.SpanID)
			}
			steps = append(steps, types.EvalStep{
				StepID:        nextID("tool"),
				StepType:      "tool_call",
				Title:         "工具调用：" + toolName,
				Status:        spanStatus(s),
				StartOffsetMs: offsetMs(s.StartTime),
				DurationMs:    s.DurationMs,
				Input:         s.Input,
				Output:        s.Output,
				ToolDetail: &types.EvalToolDetail{
					ToolName: toolName,
					Args:     s.Input,
					Output:   s.Output,
					Success:  s.Error == "",
					Error:    s.Error,
				},
				Children:       childSteps,
				RelatedSpanIDs: related,
				Error:          s.Error,
			})

		case lower == "retrieve" || strings.HasPrefix(lower, "retrieve."):
			consumed[s.SpanID] = true
			diag := findDiagnosticSpans(
				sorted, "diagnostics.retrieval.", s.ParentSpanID, s.StartTime, s.EndTime, consumed,
			)
			detail := buildRetrieveDetail(s, diag)
			related := []string{s.SpanID}
			for _, d := range diag {
				consumed[d.SpanID] = true
				related = append(related, d.SpanID)
			}
			steps = append(steps, types.EvalStep{
				StepID:         nextID("retrieve"),
				StepType:       "rag_retrieve",
				Title:          "RAG 检索召回",
				Status:         ragStatus(detail, s.Error),
				StartOffsetMs:  offsetMs(s.StartTime),
				DurationMs:     s.DurationMs,
				Input:          s.Input,
				Output:         s.Output,
				RagDetail:      detail,
				RelatedSpanIDs: related,
				Error:          s.Error,
			})

		case lower == "rerank" || strings.HasPrefix(lower, "rerank."):
			consumed[s.SpanID] = true
			modelName := s.Model
			// Fold inner rerank generation (from langfuseReranker) into outer rerank span to prevent duplicate steps.
			if s.ObsType != "generation" {
				for _, ch := range childrenByParent[s.SpanID] {
					chLower := strings.ToLower(ch.Name)
					if ch.ObsType == "generation" && (chLower == "rerank" || strings.HasPrefix(chLower, "rerank.")) {
						consumed[ch.SpanID] = true
						if modelName == "" {
							modelName = ch.Model
						}
					}
				}
			}
			diag := findDiagnosticSpans(sorted, "diagnostics.rerank.", s.ParentSpanID, s.StartTime, s.EndTime, consumed)
			detail := buildRerankDetail(s, diag)
			related := []string{s.SpanID}
			for _, d := range diag {
				consumed[d.SpanID] = true
				related = append(related, d.SpanID)
			}
			steps = append(steps, types.EvalStep{
				StepID:         nextID("rerank"),
				StepType:       "rag_rerank",
				Title:          "Rerank 重排",
				Status:         ragStatus(detail, s.Error),
				StartOffsetMs:  offsetMs(s.StartTime),
				DurationMs:     s.DurationMs,
				Model:          modelName,
				Input:          s.Input,
				Output:         s.Output,
				RagDetail:      detail,
				RelatedSpanIDs: related,
				Error:          s.Error,
			})

		case strings.Contains(lower, "agent.round") || (s.ObsType == "generation" && isChatGeneration(lower, s)):
			consumed[s.SpanID] = true
			title := "模型思考与生成"
			if strings.Contains(lower, "agent.round") {
				title = "Agent 推理轮次"
				round := extractMetaString(s.Metadata, "round")
				if round == "" {
					if idx := strings.Index(lower, "agent.round."); idx >= 0 {
						round = strings.TrimSpace(s.Name[idx+len("agent.round."):])
					}
				}
				if round != "" {
					title = "Agent 第 " + round + " 轮推理"
				}
			} else if s.Model != "" {
				title = "LLM 调用：" + s.Model
			}
			// If this is an agent.round span, merge child chat generation usage if present.
			var usage *types.TokenUsage
			var modelName string
			modelName = s.Model
			usage = toTypesUsage(s.Usage)
			related := []string{s.SpanID}
			if strings.Contains(lower, "agent.round") {
				for _, ch := range childrenByParent[s.SpanID] {
					if ch.ObsType == "generation" && !consumed[ch.SpanID] {
						consumed[ch.SpanID] = true
						related = append(related, ch.SpanID)
						if modelName == "" {
							modelName = ch.Model
						}
						usage = mergeUsage(usage, toTypesUsage(ch.Usage))
					}
				}
			}
			steps = append(steps, types.EvalStep{
				StepID:         nextID("think"),
				StepType:       "agent_think",
				Title:          title,
				Status:         spanStatus(s),
				StartOffsetMs:  offsetMs(s.StartTime),
				DurationMs:     s.DurationMs,
				Model:          modelName,
				Input:          s.Input,
				Output:         s.Output,
				TokenUsage:     usage,
				RelatedSpanIDs: related,
				Error:          s.Error,
			})
		}
	}

	// Ensure standalone diagnostic spans aren't completely lost when retrieve/rerank wrapper wasn't recorded.
	orphanRetrieveDiag := make([]langfuse.RecordedSpan, 0)
	orphanRerankDiag := make([]langfuse.RecordedSpan, 0)
	for _, s := range sorted {
		if consumed[s.SpanID] {
			continue
		}
		if strings.HasPrefix(s.Name, "diagnostics.retrieval.") {
			orphanRetrieveDiag = append(orphanRetrieveDiag, s)
		} else if strings.HasPrefix(s.Name, "diagnostics.rerank.") {
			orphanRerankDiag = append(orphanRerankDiag, s)
		}
	}
	if len(orphanRetrieveDiag) > 0 {
		detail := buildRetrieveDetail(orphanRetrieveDiag[0], orphanRetrieveDiag)
		related := make([]string, 0, len(orphanRetrieveDiag))
		for _, d := range orphanRetrieveDiag {
			related = append(related, d.SpanID)
		}
		steps = append(steps, types.EvalStep{
			StepID:         nextID("retrieve"),
			StepType:       "rag_retrieve",
			Title:          "RAG 检索诊断",
			Status:         ragStatus(detail, ""),
			StartOffsetMs:  offsetMs(orphanRetrieveDiag[0].StartTime),
			RagDetail:      detail,
			RelatedSpanIDs: related,
		})
	}
	if len(orphanRerankDiag) > 0 {
		detail := buildRerankDetail(orphanRerankDiag[0], orphanRerankDiag)
		related := make([]string, 0, len(orphanRerankDiag))
		for _, d := range orphanRerankDiag {
			related = append(related, d.SpanID)
		}
		steps = append(steps, types.EvalStep{
			StepID:         nextID("rerank"),
			StepType:       "rag_rerank",
			Title:          "Rerank 重排诊断",
			Status:         ragStatus(detail, ""),
			StartOffsetMs:  offsetMs(orphanRerankDiag[0].StartTime),
			RagDetail:      detail,
			RelatedSpanIDs: related,
		})
	}

	steps = append(steps, types.EvalStep{
		StepID:   "step-final-answer",
		StepType: "final_answer",
		Title:    "最终回答输出",
		Status:   "ok",
		Output:   answer,
	})
	return steps
}

// NormalizeMessageSteps converts persisted historical chat message fields into EvalSteps.
// Used for zero-overhead replay of ordinary chat turns (trace_completeness = "message_summary").
func NormalizeMessageSteps(userMsg, assistantMsg *types.Message) []types.EvalStep {
	query := ""
	if userMsg != nil {
		query = userMsg.Content
	}
	answer := ""
	if assistantMsg != nil {
		answer = assistantMsg.Content
	}
	steps := []types.EvalStep{
		{
			StepID:   "step-input",
			StepType: "input",
			Title:    "历史用户提问",
			Status:   "ok",
			Input:    map[string]interface{}{"query": query},
		},
	}
	if assistantMsg == nil {
		return steps
	}

	if len(assistantMsg.UsedMemories) > 0 {
		steps = append(steps, types.EvalStep{
			StepID:   "step-memory-1",
			StepType: "memory_recall",
			Title:    fmt.Sprintf("长期记忆注入（%d 条）", len(assistantMsg.UsedMemories)),
			Status:   "ok",
			Output:   assistantMsg.UsedMemories,
		})
	}

	seq := 0
	for _, agentStep := range assistantMsg.AgentSteps {
		if strings.TrimSpace(agentStep.Thought) != "" || strings.TrimSpace(agentStep.ReasoningContent) != "" {
			seq++
			thought := agentStep.Thought
			if thought == "" {
				thought = agentStep.ReasoningContent
			}
			steps = append(steps, types.EvalStep{
				StepID:   fmt.Sprintf("step-think-%d", seq),
				StepType: "agent_think",
				Title:    fmt.Sprintf("第 %d 轮思考", agentStep.Iteration+1),
				Status:   "ok",
				Output:   thought,
			})
		}
		for _, tc := range agentStep.ToolCalls {
			seq++
			ok := tc.Result == nil || tc.Result.Success
			status := "ok"
			errMsg := ""
			var out interface{}
			if tc.Result != nil {
				out = tc.Result.Output
				errMsg = tc.Result.Error
				if !tc.Result.Success {
					status = "error"
				}
			}
			steps = append(steps, types.EvalStep{
				StepID:     fmt.Sprintf("step-tool-%d", seq),
				StepType:   "tool_call",
				Title:      "工具调用：" + tc.ExecutionName(),
				Status:     status,
				DurationMs: tc.Duration,
				Input:      tc.ExecutionArgs(),
				Output:     out,
				ToolDetail: &types.EvalToolDetail{
					ToolName: tc.ExecutionName(),
					Args:     tc.ExecutionArgs(),
					Output:   out,
					Success:  ok,
					Error:    errMsg,
				},
				Error: errMsg,
			})
		}
	}

	if len(assistantMsg.KnowledgeReferences) > 0 {
		hits := make([]types.EvalRagHit, 0, len(assistantMsg.KnowledgeReferences))
		var sumScore float64
		var topScore float64
		for i, ref := range assistantMsg.KnowledgeReferences {
			if ref == nil {
				continue
			}
			if ref.Score > topScore {
				topScore = ref.Score
			}
			sumScore += ref.Score
			hits = append(hits, types.EvalRagHit{
				Rank:           i + 1,
				ChunkID:        ref.ID,
				KnowledgeID:    ref.KnowledgeID,
				KnowledgeTitle: ref.KnowledgeTitle,
				Score:          ref.Score,
				MatchType:      strconv.Itoa(int(ref.MatchType)),
				Decision:       "kept",
				Preview:        langfuse.TruncateRunes(ref.Content, 240),
			})
		}
		avgScore := 0.0
		if len(hits) > 0 {
			avgScore = sumScore / float64(len(hits))
		}
		steps = append(steps, types.EvalStep{
			StepID:   "step-retrieve-summary",
			StepType: "rag_retrieve",
			Title:    fmt.Sprintf("最终引用知识片段（%d 条，历史摘要）", len(hits)),
			Status:   "ok",
			RagDetail: &types.EvalRagDetail{
				TotalInitialHits: len(hits),
				KeptAfterFilter:  len(hits),
				TopScore:         topScore,
				AvgScore:         avgScore,
				FinalHits:        hits,
				Notes:            []string{"来自历史对话摘要，不包含底层向量/关键词初筛池与淘汰明细。点击「在测评台重跑」可获取完整诊断。"},
			},
		})
	}

	steps = append(steps, types.EvalStep{
		StepID:     "step-final-answer",
		StepType:   "final_answer",
		Title:      "历史回答输出",
		Status:     "ok",
		DurationMs: assistantMsg.AgentDurationMs,
		TokenUsage: assistantMsg.Usage,
		Output:     answer,
	})
	return steps
}

func buildMinimalSteps(query, answer string, snapshot *types.EvalAgentSnapshot) []types.EvalStep {
	return []types.EvalStep{
		{
			StepID:   "step-input",
			StepType: "input",
			Title:    "用户输入与配置快照",
			Status:   "ok",
			Input: map[string]interface{}{
				"query": query,
				"agent": snapshot,
			},
		},
		{
			StepID:   "step-final-answer",
			StepType: "final_answer",
			Title:    "最终回答输出",
			Status:   "ok",
			Output:   answer,
		},
	}
}

func collectDescendants(parentID string, childrenByParent map[string][]langfuse.RecordedSpan) []langfuse.RecordedSpan {
	var out []langfuse.RecordedSpan
	for _, ch := range childrenByParent[parentID] {
		out = append(out, ch)
		out = append(out, collectDescendants(ch.SpanID, childrenByParent)...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].StartTime.Before(out[j].StartTime)
	})
	return out
}

func extractRagSteps(
	descendants []langfuse.RecordedSpan,
	rootStart time.Time,
	nextID func(string) string,
) []types.EvalStep {
	var steps []types.EvalStep
	consumed := make(map[string]bool)
	offsetMs := func(t time.Time) int64 {
		if rootStart.IsZero() || t.IsZero() || t.Before(rootStart) {
			return 0
		}
		return t.Sub(rootStart).Milliseconds()
	}

	for _, s := range descendants {
		if consumed[s.SpanID] || strings.HasPrefix(s.Name, "diagnostics.") {
			continue
		}
		lower := strings.ToLower(s.Name)
		if lower == "retrieve" || strings.HasPrefix(lower, "retrieve.") {
			consumed[s.SpanID] = true
			diag := findDiagnosticSpans(
				descendants, "diagnostics.retrieval.", s.ParentSpanID, s.StartTime, s.EndTime, consumed,
			)
			detail := buildRetrieveDetail(s, diag)
			related := []string{s.SpanID}
			for _, d := range diag {
				consumed[d.SpanID] = true
				related = append(related, d.SpanID)
			}
			steps = append(steps, types.EvalStep{
				StepID:         nextID("retrieve"),
				StepType:       "rag_retrieve",
				Title:          "RAG 检索召回",
				Status:         ragStatus(detail, s.Error),
				StartOffsetMs:  offsetMs(s.StartTime),
				DurationMs:     s.DurationMs,
				Input:          s.Input,
				Output:         s.Output,
				RagDetail:      detail,
				RelatedSpanIDs: related,
				Error:          s.Error,
			})
		} else if lower == "rerank" || strings.HasPrefix(lower, "rerank.") {
			consumed[s.SpanID] = true
			modelName := s.Model
			related := []string{s.SpanID}
			if s.ObsType != "generation" {
				for _, ch := range descendants {
					chLower := strings.ToLower(ch.Name)
					isRerankGen := ch.ParentSpanID == s.SpanID && ch.ObsType == "generation" &&
						(chLower == "rerank" || strings.HasPrefix(chLower, "rerank."))
					if isRerankGen {
						consumed[ch.SpanID] = true
						related = append(related, ch.SpanID)
						if modelName == "" {
							modelName = ch.Model
						}
					}
				}
			}
			diag := findDiagnosticSpans(
				descendants, "diagnostics.rerank.", s.ParentSpanID, s.StartTime, s.EndTime, consumed,
			)
			detail := buildRerankDetail(s, diag)
			for _, d := range diag {
				consumed[d.SpanID] = true
				related = append(related, d.SpanID)
			}
			steps = append(steps, types.EvalStep{
				StepID:         nextID("rerank"),
				StepType:       "rag_rerank",
				Title:          "Rerank 重排",
				Status:         ragStatus(detail, s.Error),
				StartOffsetMs:  offsetMs(s.StartTime),
				DurationMs:     s.DurationMs,
				Model:          modelName,
				Input:          s.Input,
				Output:         s.Output,
				RagDetail:      detail,
				RelatedSpanIDs: related,
				Error:          s.Error,
			})
		}
	}

	// Capture orphan diagnostics inside this tool span (e.g., SearchKnowledgeTool calls reranking directly).
	var diagRet, diagRer []langfuse.RecordedSpan
	for _, s := range descendants {
		if consumed[s.SpanID] {
			continue
		}
		if strings.HasPrefix(s.Name, "diagnostics.retrieval.") {
			diagRet = append(diagRet, s)
		} else if strings.HasPrefix(s.Name, "diagnostics.rerank.") {
			diagRer = append(diagRer, s)
		}
	}
	if len(diagRet) > 0 {
		detail := buildRetrieveDetail(diagRet[0], diagRet)
		related := make([]string, 0, len(diagRet))
		for _, d := range diagRet {
			related = append(related, d.SpanID)
		}
		steps = append(steps, types.EvalStep{
			StepID:         nextID("retrieve"),
			StepType:       "rag_retrieve",
			Title:          "RAG 检索诊断明细",
			Status:         ragStatus(detail, ""),
			StartOffsetMs:  offsetMs(diagRet[0].StartTime),
			RagDetail:      detail,
			RelatedSpanIDs: related,
		})
	}
	if len(diagRer) > 0 {
		detail := buildRerankDetail(diagRer[0], diagRer)
		related := make([]string, 0, len(diagRer))
		for _, d := range diagRer {
			related = append(related, d.SpanID)
		}
		steps = append(steps, types.EvalStep{
			StepID:         nextID("rerank"),
			StepType:       "rag_rerank",
			Title:          "Rerank 重排诊断明细",
			Status:         ragStatus(detail, ""),
			StartOffsetMs:  offsetMs(diagRer[0].StartTime),
			RagDetail:      detail,
			RelatedSpanIDs: related,
		})
	}
	return steps
}

func findDiagnosticSpans(
	candidates []langfuse.RecordedSpan,
	prefix string,
	parentID string,
	start, end time.Time,
	consumed map[string]bool,
) []langfuse.RecordedSpan {
	var out []langfuse.RecordedSpan
	windowStart := start.Add(-200 * time.Millisecond)
	windowEnd := end
	if windowEnd.IsZero() {
		windowEnd = start.Add(30 * time.Second)
	} else {
		windowEnd = windowEnd.Add(2 * time.Second)
	}
	for _, s := range candidates {
		if consumed[s.SpanID] || !strings.HasPrefix(s.Name, prefix) {
			continue
		}
		if parentID != "" && s.ParentSpanID == parentID {
			out = append(out, s)
			continue
		}
		if !start.IsZero() && !s.StartTime.IsZero() &&
			!s.StartTime.Before(windowStart) && !s.StartTime.After(windowEnd) {
			out = append(out, s)
		}
	}
	return out
}

func buildRetrieveDetail(span langfuse.RecordedSpan, diagnostics []langfuse.RecordedSpan) *types.EvalRagDetail {
	detail := &types.EvalRagDetail{}
	if outMap, ok := asMap(span.Output); ok {
		detail.TotalInitialHits = asInt(outMap["total_hits"])
		detail.VectorHits = asInt(outMap["vector_hits"])
		detail.KeywordHits = asInt(outMap["keyword_hits"])
		if hits := parseRagHits(outMap["top_hits"], "kept"); len(hits) > 0 {
			detail.InitialHits = hits
			detail.FinalHits = hits
			detail.KeptAfterFilter = len(hits)
		}
	}

	for _, d := range diagnostics {
		dMap, ok := asMap(d.Output)
		if !ok {
			continue
		}
		if strings.Contains(d.Name, "filter_decision") || strings.Contains(d.Name, "result_pool") {
			returned := asInt(dMap["returned_count"])
			if detail.TotalInitialHits == 0 && returned > 0 {
				detail.TotalInitialHits = returned
			}
			if counts, ok := asMap(dMap["filter_decision_counts"]); ok {
				kept := asInt(counts["kept"])
				dropped := 0
				for reason, cnt := range counts {
					if reason != "kept" {
						dropped += asInt(cnt)
					}
				}
				if kept > 0 {
					detail.KeptAfterFilter = kept
				}
				if dropped > detail.FilteredOutCount {
					detail.FilteredOutCount = dropped
				}
			}
			if samples, ok := dMap["image_samples"].([]interface{}); ok {
				for _, raw := range samples {
					sm, ok := asMap(raw)
					if !ok {
						continue
					}
					decision := asString(sm["filter_decision"])
					if decision != "" && decision != "kept" {
						detail.FilteredOutHits = append(detail.FilteredOutHits, types.EvalRagHit{
							Rank:        asInt(sm["pool_rank"]),
							ChunkID:     asString(sm["chunk_id"]),
							KnowledgeID: asString(sm["knowledge_id"]),
							Score:       asFloat(sm["raw_score"]),
							SourceType:  "image",
							Decision:    decision,
							Reason:      decision,
						})
					}
				}
			}
		}
		if strings.Contains(d.Name, "candidate_selection") {
			inCnt := asInt(dMap["input_count"])
			outCnt := asInt(dMap["output_count"])
			if inCnt > detail.TotalInitialHits {
				detail.TotalInitialHits = inCnt
			}
			if outCnt > 0 {
				detail.KeptAfterFilter = outCnt
			}
			if inCnt > outCnt {
				detail.Notes = append(detail.Notes, fmt.Sprintf("融合截断：从 %d 条候选中保留前 %d 条", inCnt, outCnt))
			}
		}
	}

	if detail.KeptAfterFilter == 0 && detail.TotalInitialHits > detail.FilteredOutCount {
		detail.KeptAfterFilter = detail.TotalInitialHits - detail.FilteredOutCount
	}
	updateScoreStats(detail)
	return detail
}

func buildRerankDetail(span langfuse.RecordedSpan, diagnostics []langfuse.RecordedSpan) *types.EvalRagDetail {
	detail := &types.EvalRagDetail{}
	outMap, _ := asMap(span.Output)
	inMap, _ := asMap(span.Input)

	beforeByID := make(map[string]types.EvalRagHit)
	loadBefore := func(raw interface{}) bool {
		hits := parseRagHits(raw, "candidate")
		if len(hits) == 0 {
			return false
		}
		detail.InitialHits = hits
		if detail.RerankInputCount == 0 {
			detail.RerankInputCount = len(hits)
		}
		for i, h := range hits {
			if h.Rank == 0 {
				h.Rank = i + 1
			}
			if h.ChunkID != "" {
				beforeByID[h.ChunkID] = h
			}
		}
		return true
	}

	if outMap != nil {
		if cnt := asInt(outMap["candidate_count"]); cnt > 0 {
			detail.RerankInputCount = cnt
		}
		// Real BuildRerankSpanOutput stores pre-rerank candidates in Output["passages_preview"].
		loadBefore(outMap["passages_preview"])
	}
	if len(detail.InitialHits) == 0 && inMap != nil {
		if detail.RerankInputCount == 0 {
			detail.RerankInputCount = asInt(inMap["candidate_count"])
		}
		for _, k := range []string{"candidates", "passages", "top_hits", "documents_preview"} {
			if loadBefore(inMap[k]) {
				break
			}
		}
	}

	// Map rerank model scores by chunk_id so dropped items also show their model score.
	modelScoreByID := make(map[string]float64)
	if outMap != nil {
		if rows, ok := outMap["model_scores"].([]interface{}); ok {
			for _, raw := range rows {
				if m, ok := asMap(raw); ok {
					if cid := asString(m["chunk_id"]); cid != "" {
						modelScoreByID[cid] = asFloat(m["model_score"])
					}
				}
			}
		}
	}

	keptIDs := make(map[string]bool)
	if outMap != nil {
		var hits []types.EvalRagHit
		var keptCount int
		// Real BuildRerankSpanOutput nests final hits under Output["final_results"]["top_hits"].
		if finalObj, ok := asMap(outMap["final_results"]); ok {
			hits = parseRagHits(finalObj["top_hits"], "kept")
			keptCount = asInt(finalObj["count"])
		}
		if len(hits) == 0 {
			hits = parseRagHits(outMap["top_hits"], "kept")
		}
		if len(hits) == 0 {
			hits = parseRagHits(outMap["results"], "kept")
		}
		if keptCount == 0 {
			keptCount = asInt(outMap["final_count"])
		}
		if keptCount == 0 {
			keptCount = asInt(outMap["count"])
		}
		if keptCount == 0 {
			keptCount = len(hits)
		}
		detail.FinalHits = hits
		detail.RerankKeptCount = keptCount

		for i, h := range hits {
			rank := h.Rank
			if rank == 0 {
				rank = i + 1
			}
			if h.ChunkID != "" {
				keptIDs[h.ChunkID] = true
			}
			before, hadBefore := beforeByID[h.ChunkID]
			beforeRank := before.Rank
			if !hadBefore {
				beforeRank = rank
			}
			rerankScore := h.Score
			if ms, ok := modelScoreByID[h.ChunkID]; ok && ms != 0 {
				rerankScore = ms
			}
			detail.RerankComparisons = append(detail.RerankComparisons, types.EvalRerankItem{
				ChunkID:        h.ChunkID,
				KnowledgeID:    h.KnowledgeID,
				KnowledgeTitle: h.KnowledgeTitle,
				BeforeRank:     beforeRank,
				AfterRank:      rank,
				RankDelta:      beforeRank - rank,
				RetrievalScore: before.Score,
				RerankScore:    rerankScore,
				Decision:       "kept",
				Preview:        h.Preview,
			})
		}
	}

	for id, before := range beforeByID {
		if keptIDs[id] {
			continue
		}
		detail.RerankComparisons = append(detail.RerankComparisons, types.EvalRerankItem{
			ChunkID:        before.ChunkID,
			KnowledgeID:    before.KnowledgeID,
			KnowledgeTitle: before.KnowledgeTitle,
			BeforeRank:     before.Rank,
			AfterRank:      0,
			RetrievalScore: before.Score,
			RerankScore:    modelScoreByID[id],
			Decision:       "dropped",
			Reason:         "低于重排阈值或超出 TopK 截断",
			Preview:        before.Preview,
		})
	}
	sort.SliceStable(detail.RerankComparisons, func(i, j int) bool {
		if detail.RerankComparisons[i].AfterRank == 0 && detail.RerankComparisons[j].AfterRank != 0 {
			return false
		}
		if detail.RerankComparisons[i].AfterRank != 0 && detail.RerankComparisons[j].AfterRank == 0 {
			return true
		}
		if detail.RerankComparisons[i].AfterRank != detail.RerankComparisons[j].AfterRank {
			return detail.RerankComparisons[i].AfterRank < detail.RerankComparisons[j].AfterRank
		}
		return detail.RerankComparisons[i].BeforeRank < detail.RerankComparisons[j].BeforeRank
	})

	for _, d := range diagnostics {
		dMap, ok := asMap(d.Output)
		if !ok {
			continue
		}
		if samples, ok := dMap["image_samples"].([]interface{}); ok {
			for _, raw := range samples {
				sm, ok := asMap(raw)
				if !ok {
					continue
				}
				decision := asString(sm["decision"])
				if decision != "" && decision != "kept" {
					detail.FilteredOutHits = append(detail.FilteredOutHits, types.EvalRagHit{
						Rank:        asInt(sm["input_rank"]),
						ChunkID:     asString(sm["chunk_id"]),
						KnowledgeID: asString(sm["knowledge_id"]),
						Score:       asFloat(sm["retrieval_score"]),
						SourceType:  "image",
						Decision:    decision,
						Reason:      decision,
					})
				}
			}
		}
	}

	if detail.RerankInputCount > detail.RerankKeptCount {
		detail.RerankDroppedCount = detail.RerankInputCount - detail.RerankKeptCount
	} else {
		detail.RerankDroppedCount = len(detail.FilteredOutHits)
	}
	detail.TotalInitialHits = detail.RerankInputCount
	detail.KeptAfterFilter = detail.RerankKeptCount
	detail.FilteredOutCount = detail.RerankDroppedCount
	updateScoreStats(detail)
	return detail
}

func updateScoreStats(detail *types.EvalRagDetail) {
	hits := detail.FinalHits
	if len(hits) == 0 {
		hits = detail.InitialHits
	}
	if len(hits) == 0 {
		return
	}
	var sum, top float64
	for _, h := range hits {
		sum += h.Score
		if h.Score > top {
			top = h.Score
		}
	}
	detail.TopScore = top
	detail.AvgScore = sum / float64(len(hits))
}

func parseRagHits(raw interface{}, defaultDecision string) []types.EvalRagHit {
	items, ok := raw.([]interface{})
	if !ok || len(items) == 0 {
		return nil
	}
	hits := make([]types.EvalRagHit, 0, len(items))
	for i, item := range items {
		m, ok := asMap(item)
		if !ok {
			continue
		}
		score := asFloat(m["composite_score"])
		if score == 0 {
			score = asFloat(m["model_score"])
		}
		if score == 0 {
			score = asFloat(m["score"])
		}
		if score == 0 {
			score = asFloat(m["retrieval_score"])
		}
		rank := asInt(m["rank"])
		if rank == 0 {
			if idx, hasIdx := m["index"]; hasIdx {
				rank = asInt(idx) + 1
			} else {
				rank = i + 1
			}
		}
		hits = append(hits, types.EvalRagHit{
			Rank:           rank,
			ChunkID:        asString(m["chunk_id"]),
			KnowledgeID:    asString(m["knowledge_id"]),
			KnowledgeTitle: asString(m["knowledge_title"]),
			Engine:         asString(m["engine"]),
			Retriever:      asString(m["retriever"]),
			Score:          score,
			VectorScore:    asFloat(m["vector_score"]),
			MatchType:      asString(m["match_type"]),
			SourceType:     asString(m["source_type"]),
			Decision:       defaultDecision,
			Preview:        asString(m["preview"]),
		})
	}
	return hits
}

func isQueryRewriteSpan(lower string, s langfuse.RecordedSpan) bool {
	if strings.Contains(lower, "query_understand") || strings.Contains(lower, "rewrite") {
		return true
	}
	return strings.Contains(strings.ToLower(extractMetaString(s.Metadata, "call_purpose")), "rewrite")
}

func isToolSpan(lower string) bool {
	return strings.HasPrefix(lower, "agent.tool.") ||
		strings.HasPrefix(lower, "mcp.tool.") ||
		strings.HasPrefix(lower, "tool.") ||
		strings.HasPrefix(lower, "tool:")
}

func stripToolSpanPrefix(name string) string {
	lower := strings.ToLower(name)
	for _, prefix := range []string{"agent.tool.", "mcp.tool.", "tool.", "tool:"} {
		if strings.HasPrefix(lower, prefix) {
			trimmed := name[len(prefix):]
			if trimmed != "" {
				return trimmed
			}
		}
	}
	return name
}

func isChatGeneration(lower string, s langfuse.RecordedSpan) bool {
	if strings.Contains(lower, "embedding") || strings.Contains(lower, "rerank") {
		return false
	}
	return strings.Contains(lower, "chat") ||
		strings.Contains(lower, "completion") ||
		strings.Contains(lower, "summary") ||
		s.Model != ""
}

func spanStatus(s langfuse.RecordedSpan) string {
	if s.Error != "" {
		return "error"
	}
	return "ok"
}

func ragStatus(d *types.EvalRagDetail, errMsg string) string {
	if errMsg != "" {
		return "error"
	}
	if d != nil && d.TotalInitialHits == 0 && len(d.FinalHits) == 0 {
		return "warning"
	}
	return "ok"
}

func toTypesUsage(u *langfuse.TokenUsage) *types.TokenUsage {
	if u == nil {
		return nil
	}
	out := &types.TokenUsage{
		PromptTokens:     u.Input,
		CompletionTokens: u.Output,
		TotalTokens:      u.Total,
		CachedTokens:     u.CacheRead,
		CacheReadTokens:  u.CacheRead,
		CacheWriteTokens: u.CacheWrite,
		CacheMissTokens:  u.CacheMiss,
		CacheReported:    u.CacheRead > 0 || u.CacheWrite > 0 || u.CacheMiss > 0,
	}
	if out.TotalTokens == 0 {
		out.TotalTokens = out.PromptTokens + out.CompletionTokens
	}
	return out
}

func mergeUsage(a, b *types.TokenUsage) *types.TokenUsage {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	return &types.TokenUsage{
		PromptTokens:     a.PromptTokens + b.PromptTokens,
		CompletionTokens: a.CompletionTokens + b.CompletionTokens,
		TotalTokens:      a.TotalTokens + b.TotalTokens,
		CachedTokens:     a.CachedTokens + b.CachedTokens,
		CacheReadTokens:  a.CacheReadTokens + b.CacheReadTokens,
		CacheWriteTokens: a.CacheWriteTokens + b.CacheWriteTokens,
		CacheMissTokens:  a.CacheMissTokens + b.CacheMissTokens,
		CacheReported:    a.CacheReported || b.CacheReported,
	}
}

func extractMetaString(meta map[string]interface{}, key string) string {
	if len(meta) == 0 {
		return ""
	}
	return asString(meta[key])
}

func asMap(v interface{}) (map[string]interface{}, bool) {
	if v == nil {
		return nil, false
	}
	if m, ok := v.(map[string]interface{}); ok {
		return m, true
	}
	if b, ok := v.([]byte); ok {
		var m map[string]interface{}
		if json.Unmarshal(b, &m) == nil {
			return m, true
		}
	}
	return nil, false
}

func asString(v interface{}) string {
	switch x := v.(type) {
	case string:
		return x
	case fmt.Stringer:
		return x.String()
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	default:
		return ""
	}
}

func asInt(v interface{}) int {
	switch x := v.(type) {
	case int:
		return x
	case int32:
		return int(x)
	case int64:
		return int(x)
	case float64:
		return int(x)
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	default:
		return 0
	}
}

func asFloat(v interface{}) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case json.Number:
		f, _ := x.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f
	default:
		return 0
	}
}
