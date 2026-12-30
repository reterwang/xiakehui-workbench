package ai_eval

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/tracing/langfuse"
	"github.com/Tencent/WeKnora/internal/types"
)

// JudgeInput supplies the normalized execution trace and optional ground truth to the LLM judge.
type JudgeInput struct {
	Query           string
	ActualAnswer    string
	ExpectedAnswer  string
	ExpectedSources []string
	ExpectedTools   []string
	Steps           []types.EvalStep
	RuleMetrics     *types.EvalRuleMetrics
	JudgeModelID    string
	JudgeModelName  string
}

const judgeSystemPrompt = `你是一名专业的 AI Agent 与 RAG 系统测评专家。
请根据用户提问、系统执行的每一步过程（含查询改写、RAG 检索初筛/过滤、重排前后对比、工具调用、最终回答）` +
	`以及可选的参考答案/期望来源/期望工具，给出客观、具体、可执行的分步中文诊断。

评分标准（1–5 分）：
- 5 分：优秀，准确高效无明显问题
- 4 分：良好，核心目标达成，有轻微改进空间
- 3 分：及格，存在明显不足（如噪声较多、部分漏召、表达不够完整）
- 2 分：较差，关键步骤出错导致回答质量明显受损
- 1 分：严重失败，召回为空/工具完全错误/严重幻觉或答非所问

输出要求：只返回一个合法 JSON 对象，不要附加任何多余解释或 Markdown 前言，格式如下：
{
  "overall_score": 4.0,
  "summary": "一句话总结本次执行的整体表现与最关键瓶颈",
  "suggestions": ["具体改进建议1", "具体改进建议2"],
  "step_evaluations": [
    {
      "step_id": "对应步骤的 step_id（无则留空）",
      "dimension": "query_understanding|rag_retrieval|rag_rerank|tool_use|answer_faithfulness|answer_correctness",
      "label": "中文维度名称",
      "score": 4.0,
      "verdict": "good|warning|poor",
      "reason": "结合实际召回片段、工具参数或回答内容给出的具体诊断理由",
      "suggestion": "针对该步骤的可落地优化建议"
    }
  ]
}

注意：
1. 只评实际出现的步骤维度（例如没有 query_rewrite 就不必硬评 query_understanding；没有工具调用就不必评 tool_use）。
2. answer_faithfulness（回答忠实度/幻觉检测）和 answer_correctness（回答正确性与完整度）必须给出。
3. verdict 规则：>=4.0 为 "good"，>=2.5 且 <4.0 为 "warning"，<2.5 为 "poor"。`

// EvaluateWithLLMJudge invokes the configured judge chat model and parses structured step evaluations.
func EvaluateWithLLMJudge(ctx context.Context, model chat.Chat, input JudgeInput) (*types.EvalJudgeResult, error) {
	if model == nil {
		return nil, fmt.Errorf("judge model is nil")
	}

	userContent := buildJudgeUserPrompt(input)
	resp, err := model.Chat(ctx, []chat.Message{
		{Role: "system", Content: judgeSystemPrompt},
		{Role: "user", Content: userContent},
	}, &chat.ChatOptions{
		Temperature: 0.1,
		MaxTokens:   2048,
	})
	if err != nil {
		return nil, fmt.Errorf("judge model call failed: %w", err)
	}
	if resp == nil || strings.TrimSpace(resp.Content) == "" {
		return nil, fmt.Errorf("judge model returned empty content")
	}

	parsed, err := parseJudgeJSON(resp.Content)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	parsed.JudgeModelID = input.JudgeModelID
	parsed.JudgeModelName = input.JudgeModelName
	parsed.EvaluatedAt = &now
	return parsed, nil
}

func buildJudgeUserPrompt(input JudgeInput) string {
	var b strings.Builder
	b.WriteString("## 用户提问\n")
	b.WriteString(langfuse.TruncateRunes(input.Query, 1500))
	b.WriteString("\n\n")

	if strings.TrimSpace(input.ExpectedAnswer) != "" {
		b.WriteString("## 参考答案（Ground Truth）\n")
		b.WriteString(langfuse.TruncateRunes(input.ExpectedAnswer, 1500))
		b.WriteString("\n\n")
	}
	if len(input.ExpectedSources) > 0 {
		b.WriteString("## 期望命中的来源\n- ")
		b.WriteString(strings.Join(input.ExpectedSources, "\n- "))
		b.WriteString("\n\n")
	}
	if len(input.ExpectedTools) > 0 {
		b.WriteString("## 期望调用的工具\n- ")
		b.WriteString(strings.Join(input.ExpectedTools, "\n- "))
		b.WriteString("\n\n")
	}

	b.WriteString("## 执行过程步骤\n")
	writeStepsSummary(&b, input.Steps, 0)

	if input.RuleMetrics != nil {
		b.WriteString("\n## 规则硬指标摘要\n")
		raw, _ := json.Marshal(input.RuleMetrics)
		b.WriteString(langfuse.TruncateRunes(string(raw), 1500))
		b.WriteString("\n")
	}

	b.WriteString("\n## 最终回答\n")
	b.WriteString(langfuse.TruncateRunes(input.ActualAnswer, 2500))
	b.WriteString("\n")
	return b.String()
}

func writeStepsSummary(b *strings.Builder, steps []types.EvalStep, depth int) {
	indent := strings.Repeat("  ", depth)
	for _, s := range steps {
		if s.StepType == "input" || s.StepType == "final_answer" {
			continue
		}
		fmt.Fprintf(
			b,
			"%s- [%s] step_id=%s | %s (耗时=%dms, 状态=%s",
			indent, s.StepType, s.StepID, s.Title, s.DurationMs, s.Status,
		)
		if s.Model != "" {
			fmt.Fprintf(b, ", 模型=%s", s.Model)
		}
		if s.TokenUsage != nil && s.TokenUsage.TotalTokens > 0 {
			fmt.Fprintf(b, ", tokens=%d", s.TokenUsage.TotalTokens)
		}
		b.WriteString(")\n")

		if s.RagDetail != nil {
			fmt.Fprintf(b, "%s  RAG统计: 初筛=%d(向量=%d,关键词=%d), 过滤后=%d, 淘汰=%d, 重排保留=%d, 重排淘汰=%d, 最高分=%.4f\n",
				indent, s.RagDetail.TotalInitialHits, s.RagDetail.VectorHits, s.RagDetail.KeywordHits,
				s.RagDetail.KeptAfterFilter, s.RagDetail.FilteredOutCount,
				s.RagDetail.RerankKeptCount, s.RagDetail.RerankDroppedCount, s.RagDetail.TopScore)
			hits := s.RagDetail.FinalHits
			if len(hits) == 0 {
				hits = s.RagDetail.InitialHits
			}
			for i, h := range hits {
				if i >= 6 {
					fmt.Fprintf(b, "%s  ... 其余 %d 条片段略\n", indent, len(hits)-6)
					break
				}
				fmt.Fprintf(
					b,
					"%s  片段#%d(score=%.4f, %s): %s\n",
					indent, h.Rank, h.Score, h.KnowledgeTitle, langfuse.TruncateRunes(h.Preview, 180),
				)
			}
			for i, drop := range s.RagDetail.FilteredOutHits {
				if i >= 3 {
					break
				}
				fmt.Fprintf(
					b,
					"%s  [淘汰] chunk=%s(score=%.4f, reason=%s)\n",
					indent, drop.ChunkID, drop.Score, drop.Reason,
				)
			}
		} else if s.ToolDetail != nil {
			argsStr := compactPreview(s.ToolDetail.Args, 300)
			outStr := compactPreview(s.ToolDetail.Output, 500)
			fmt.Fprintf(b, "%s  入参: %s\n%s  出参: %s\n", indent, argsStr, indent, outStr)
		} else if s.Output != nil {
			fmt.Fprintf(b, "%s  输出: %s\n", indent, compactPreview(s.Output, 450))
		}
		if s.Error != "" {
			fmt.Fprintf(b, "%s  错误: %s\n", indent, langfuse.TruncateRunes(s.Error, 300))
		}
		if len(s.Children) > 0 {
			writeStepsSummary(b, s.Children, depth+1)
		}
	}
}

func compactPreview(v interface{}, maxRunes int) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return langfuse.TruncateRunes(s, maxRunes)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return langfuse.TruncateRunes(fmt.Sprint(v), maxRunes)
	}
	return langfuse.TruncateRunes(string(b), maxRunes)
}

func parseJudgeJSON(raw string) (*types.EvalJudgeResult, error) {
	cleaned := strings.TrimSpace(raw)
	candidates := extractJudgeJSONCandidates(cleaned)

	var (
		result  types.EvalJudgeResult
		lastErr error
		parsed  bool
	)
	for _, candidate := range candidates {
		var tmp types.EvalJudgeResult
		if err := json.Unmarshal([]byte(candidate), &tmp); err == nil {
			result = tmp
			parsed = true
			break
		} else {
			lastErr = err
		}
	}
	if !parsed {
		if lastErr == nil {
			lastErr = fmt.Errorf("no JSON object found in judge response")
		}
		return nil, fmt.Errorf("failed to parse judge JSON output: %w", lastErr)
	}

	result.OverallScore = clampScore(result.OverallScore)
	for i := range result.StepEvaluations {
		se := &result.StepEvaluations[i]
		se.Score = clampScore(se.Score)
		if se.Verdict == "" {
			switch {
			case se.Score >= 4.0:
				se.Verdict = "good"
			case se.Score >= 2.5:
				se.Verdict = "warning"
			default:
				se.Verdict = "poor"
			}
		}
		if se.Label == "" {
			se.Label = dimensionLabel(se.Dimension)
		}
	}
	if result.OverallScore == 0 && len(result.StepEvaluations) > 0 {
		var sum float64
		for _, se := range result.StepEvaluations {
			sum += se.Score
		}
		result.OverallScore = round2(sum / float64(len(result.StepEvaluations)))
	}
	return &result, nil
}

func clampScore(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 5 {
		return 5
	}
	return round2(v)
}

func dimensionLabel(dim string) string {
	switch dim {
	case "query_understanding":
		return "查询理解与改写"
	case "rag_retrieval":
		return "RAG 检索召回质量"
	case "rag_rerank":
		return "Rerank 重排效果"
	case "tool_use":
		return "Agent 工具调用"
	case "answer_faithfulness":
		return "回答忠实度（幻觉检测）"
	case "answer_correctness":
		return "回答正确性与完整度"
	default:
		return dim
	}
}

func extractJudgeJSONCandidates(raw string) []string {
	var (
		jsonFenced  []string
		otherFenced []string
		candidates  []string
	)
	if strings.HasPrefix(raw, "{") && strings.HasSuffix(raw, "}") {
		candidates = append(candidates, raw)
	}

	// Scan markdown code fences line-by-line so multiple fences or inline ``` inside JSON
	// strings do not truncate the JSON payload prematurely.
	lines := strings.Split(raw, "\n")
	inFence := false
	isJSONFence := false
	var buf []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inFence {
			if strings.HasPrefix(trimmed, "```") {
				inFence = true
				lang := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(trimmed, "```")))
				isJSONFence = lang == "json"
				buf = buf[:0]
			}
			continue
		}
		if trimmed == "```" {
			block := strings.TrimSpace(strings.Join(buf, "\n"))
			if block != "" {
				if isJSONFence {
					jsonFenced = append(jsonFenced, block)
				} else {
					otherFenced = append(otherFenced, block)
				}
			}
			inFence = false
			isJSONFence = false
			buf = buf[:0]
			continue
		}
		buf = append(buf, line)
	}

	candidates = append(candidates, jsonFenced...)
	candidates = append(candidates, otherFenced...)
	candidates = append(candidates, extractBalancedJSONObjects(raw)...)
	return candidates
}

func extractBalancedJSONObjects(s string) []string {
	var objects []string
	inString := false
	escaped := false
	depth := 0
	start := -1

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
		case '{':
			if depth == 0 {
				start = i
			}
			depth++
		case '}':
			if depth > 0 {
				depth--
				if depth == 0 && start >= 0 {
					objects = append(objects, s[start:i+1])
					start = -1
				}
			}
		}
	}
	return objects
}
